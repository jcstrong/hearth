// Package icons is the icon pipeline behind service.IconResolver (batch plan
// B8). It resolves each app's icon from, in order: the stored icon definition
// (icon_def.src), the app's own icon field, the embedded curated library, the
// app's home page (link tags, manifest, /favicon.ico — loopback only), and
// finally the first-letter fallback. Images are cached on disk under
// {data_dir}/icons/{app_id}/ and served from /api/apps/{id}/icon with an
// ETag derived from the content.
//
// Meta never blocks on a slow external URL: uncached external references are
// returned as-is and warmed in the background (the next listing serves them
// locally). Loopback discovery is bounded (2 s for the home page) and misses
// are cached.
package icons

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/iconlib"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// iconLib is the slice of the embedded library the resolver uses; an
// interface so tests can supply a fake.
type iconLib interface {
	Match(id, name string) string
	Icon(slug string) (svg []byte, etag string, ok bool)
}

type embedLib struct{}

func (embedLib) Match(id, name string) string { return iconlib.Match(id, name) }

func (embedLib) Icon(slug string) ([]byte, string, bool) { return iconlib.Icon(slug) }

// Resolver implements service.IconResolver.
type Resolver struct {
	dir    string // {data_dir}/icons
	client *http.Client
	defOf  func(ctx context.Context, appID string) (string, error)
	lib    iconLib
	now    func() time.Time

	mu      sync.Mutex // guards meta.json + data files (via putEntry)
	refMu   sync.Mutex // guards busy / lastTry
	busy    map[string]bool
	lastTry map[string]time.Time
}

// newHTTPClient builds the shared client: redirects are followed at most
// maxRedirects times (fetch.go enforces the loopback rule for local URLs).
func newHTTPClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errTooManyRedirects
			}
			return nil
		},
	}
}

// New builds the resolver over the store (for icon definitions) with its
// cache under dataDir. This is the constructor wired into cli.go:
// deps.Icons = icons.New(st, cfg.DataDir).
func New(st *store.Store, dataDir string) *Resolver {
	r := newResolver(filepath.Join(dataDir, "icons"))
	if st != nil {
		r.defOf = func(ctx context.Context, appID string) (string, error) {
			return st.Reads().AppIconDefAny(ctx, appID)
		}
	}
	return r
}

func newResolver(dir string) *Resolver {
	return &Resolver{
		dir:     dir,
		client:  newHTTPClient(),
		lib:     embedLib{},
		now:     time.Now,
		busy:    map[string]bool{},
		lastTry: map[string]time.Time{},
	}
}

// iconDef reads the stored icon definition; any failure degrades to "unset"
// rather than failing the whole listing.
func (r *Resolver) iconDef(ctx context.Context, appID string) service.IconDef {
	if r.defOf == nil {
		return service.IconDef{}
	}
	raw, err := r.defOf(ctx, appID)
	if err != nil || raw == "" {
		return service.IconDef{}
	}
	var def service.IconDef
	if json.Unmarshal([]byte(raw), &def) != nil {
		return service.IconDef{}
	}
	return def
}

func apiIconURL(appID, etag string) string {
	return fmt.Sprintf("/api/apps/%s/icon?v=%s", url.PathEscape(appID), etag)
}

// Meta describes how the front end should draw the icon. It never returns an
// error: the glyph fallback always applies.
func (r *Resolver) Meta(ctx context.Context, app service.App) (service.IconMeta, error) {
	meta := service.IconMeta{Type: "glyph", Glyph: glyphFor(app.Name)}
	def := r.iconDef(ctx, app.ID)
	switch {
	case def.Src != "":
		r.applyRef(&meta, app, def.Src)
	case app.Icon != "":
		r.applyRef(&meta, app, app.Icon)
	default:
		r.applyDiscovered(ctx, &meta, app)
	}
	if def.Dark != "" {
		meta.Dark = def.Dark
	}
	if def.Mono != "" {
		meta.Mono = def.Mono
	}
	if def.Glyph != "" {
		meta.Glyph.Char = def.Glyph
	}
	return meta, nil
}

// applyRef handles an explicit reference (icon_def.src or app.icon): emoji as
// is, data URIs directly (the bytes live in the DB), curated library icons
// from the embedded SVGs, http(s) URLs through the local cache — served from
// the raw URL until the cache is warm.
func (r *Resolver) applyRef(meta *service.IconMeta, app service.App, ref string) {
	switch {
	case isSingleEmoji(ref):
		meta.Type, meta.Emoji, meta.Src = "emoji", ref, ""
	case strings.HasPrefix(ref, "data:image/"):
		meta.Type, meta.Src = "image", ref
	case strings.HasPrefix(ref, "lib:"):
		r.applyLibRef(meta, app, ref)
	default:
		if _, ok := parseHTTPURL(ref); !ok {
			return // not a usable reference: keep the glyph
		}
		meta.Type = "image"
		if e := r.cachedEntry(app, "", ref); e != nil {
			meta.Src = apiIconURL(app.ID, e.ETag)
		} else {
			meta.Src = ref
			r.refreshAsync(app, "", ref)
		}
	}
}

// applyLibRef resolves a curated-library reference (M4 S4): the SVG is served
// from the app icon endpoint with the library etag; an unknown slug keeps the
// glyph fallback.
func (r *Resolver) applyLibRef(meta *service.IconMeta, app service.App, ref string) {
	if _, etag, ok := r.lib.Icon(strings.TrimPrefix(ref, "lib:")); ok {
		meta.Type, meta.Src = "image", apiIconURL(app.ID, etag)
	}
}

// applyDiscovered fills meta from the embedded library or the app's own home
// page. Discovery runs synchronously (bounded, loopback only) so a freshly
// published app shows its icon on the first listing; misses are cached.
func (r *Resolver) applyDiscovered(ctx context.Context, meta *service.IconMeta, app service.App) {
	if slug := r.lib.Match(app.ID, app.Name); slug != "" {
		if _, etag, ok := r.lib.Icon(slug); ok {
			meta.Type, meta.Src = "image", apiIconURL(app.ID, etag)
			return
		}
	}
	port := appPort(app)
	if port == 0 {
		return // nowhere to probe
	}
	if e := r.cachedDiscovery(app, port); e != nil {
		if !e.Miss {
			meta.Type, meta.Src = "image", apiIconURL(app.ID, e.ETag)
		}
		return
	}
	if img, src, ok := r.probe(ctx, app, port); ok {
		e := r.storeImage(app, "", kindDiscovered, src, img)
		meta.Type, meta.Src = "image", apiIconURL(app.ID, e.ETag)
	} else {
		r.saveMiss(app, "", probeSource(port))
	}
}

// File returns the image bytes for a variant; "", "dark" and "mono".
func (r *Resolver) File(ctx context.Context, app service.App, variant string) (service.IconFile, error) {
	notFound := func() (service.IconFile, error) {
		return service.IconFile{}, herr.New("icon_not_found", "app "+app.ID+" has no icon image",
			"set icon.src with app_set_appearance, or give the app a favicon or manifest icon")
	}
	def := r.iconDef(ctx, app.ID)
	ref := ""
	switch variant {
	case "":
		if def.Src != "" {
			ref = def.Src
		} else {
			ref = app.Icon
		}
	case "dark":
		ref = def.Dark
	case "mono":
		ref = def.Mono
	default:
		return service.IconFile{}, herr.New("invalid_variant",
			fmt.Sprintf("icon variant %q is invalid", variant), "use dark or mono, or omit it")
	}
	if ref == "" {
		if variant != "" {
			return notFound()
		}
		return r.serveDiscovered(ctx, app)
	}
	if strings.HasPrefix(ref, "data:image/") {
		return r.serveDataURI(app, ref)
	}
	if slug, ok := strings.CutPrefix(ref, "lib:"); ok {
		return r.serveLib(app, slug)
	}
	if _, ok := parseHTTPURL(ref); ok {
		return r.serveRef(ctx, app, variant, ref)
	}
	return notFound()
}

// serveLib serves a curated-library SVG ("lib:<slug>" in icon_def or app.icon,
// M4 S4): the embedded bytes with the library etag, never cached on disk.
func (r *Resolver) serveLib(app service.App, slug string) (service.IconFile, error) {
	svg, etag, ok := r.lib.Icon(slug)
	if !ok {
		return service.IconFile{}, herr.New("icon_not_found", "app "+app.ID+" has no icon image",
			"search slugs with GET /api/iconlib?q=")
	}
	return service.IconFile{ContentType: kindInfo["svg"].ctype, Data: svg, ETag: etag}, nil
}

// serveRef serves a URL-referenced icon from the cache, fetching (and
// caching) it on demand when the cache is cold.
func (r *Resolver) serveRef(ctx context.Context, app service.App, variant, ref string) (service.IconFile, error) {
	if e := r.cachedEntry(app, variant, ref); e != nil {
		if f, err := r.readImage(app, e); err == nil {
			return f, nil
		}
		// unreadable cache: fall through and fetch again
	}
	img, err := r.fetch(ctx, ref, fetchTimeout)
	if err != nil {
		return service.IconFile{}, herr.Wrap(err, "icon_error",
			"cannot fetch the icon of "+app.ID,
			"check that the URL serves a PNG / JPEG / WebP / GIF / ICO / SVG under 512 KB")
	}
	e := r.storeImage(app, variant, kindURL, ref, img)
	return entryFile(e, img.data), nil
}

// serveDataURI decodes a stored data URI and serves its bytes.
func (r *Resolver) serveDataURI(app service.App, ref string) (service.IconFile, error) {
	data, err := decodeDataURI(ref)
	if err != nil {
		return service.IconFile{}, herr.Wrap(err, "icon_error",
			"the stored data URI of "+app.ID+" cannot be decoded",
			"set icon.src again with a valid data:image/ URI")
	}
	kind, ok := sniffKind(data)
	if !ok {
		return service.IconFile{}, herr.New("icon_error",
			"the stored data URI of "+app.ID+" is not a supported image",
			"use a PNG / JPEG / WebP / GIF / ICO / SVG data URI")
	}
	return service.IconFile{ContentType: kindInfo[kind].ctype, Data: data, ETag: etagOf(data)}, nil
}

// serveDiscovered serves the library or home-page icon of an app without an
// explicit reference.
func (r *Resolver) serveDiscovered(ctx context.Context, app service.App) (service.IconFile, error) {
	if slug := r.lib.Match(app.ID, app.Name); slug != "" {
		if svg, etag, ok := r.lib.Icon(slug); ok {
			return service.IconFile{ContentType: kindInfo["svg"].ctype, Data: svg, ETag: etag}, nil
		}
	}
	port := appPort(app)
	if port == 0 {
		return r.noIcon(app)
	}
	if e := r.cachedDiscovery(app, port); e != nil && !e.Miss {
		if f, err := r.readImage(app, e); err == nil {
			return f, nil
		}
	}
	if img, src, ok := r.probe(ctx, app, port); ok {
		e := r.storeImage(app, "", kindDiscovered, src, img)
		return entryFile(e, img.data), nil
	}
	r.saveMiss(app, "", probeSource(port))
	return r.noIcon(app)
}

func (r *Resolver) noIcon(app service.App) (service.IconFile, error) {
	return service.IconFile{}, herr.New("icon_not_found", "app "+app.ID+" has no icon image",
		"set icon.src with app_set_appearance, or give the app a favicon or manifest icon")
}

// refreshAsync warms the cache for an external URL in the background, at most
// one attempt per source every retryEvery.
func (r *Resolver) refreshAsync(app service.App, variant, ref string) {
	key := app.ID + "\x00" + variantName(variant) + "\x00" + ref
	r.refMu.Lock()
	if r.busy[key] || time.Since(r.lastTry[key]) < retryEvery {
		r.refMu.Unlock()
		return
	}
	r.busy[key] = true
	r.lastTry[key] = r.now()
	r.refMu.Unlock()
	go func() {
		defer func() {
			r.refMu.Lock()
			delete(r.busy, key)
			r.refMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := r.serveRef(ctx, app, variant, ref); err != nil {
			slog.Warn("icon refresh failed", "app", app.ID, "variant", variant, "err", err)
		}
	}()
}
