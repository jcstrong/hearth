package api

import (
	"bytes"
	"context"
	"html"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/web"
)

const (
	tokensMarker  = "<!--hearth:tokens-->"
	faviconMarker = "<!--hearth:favicon-->"
	// indexCSP is the policy of the home screen page. frame-src lets it frame
	// any http(s) page: a widget may show a region of an existing web page,
	// on the LAN over http as on the tailnet over https. Scripts, styles and
	// requests stay on 'self'; what runs in a frame is the framed page's own.
	indexCSP = "default-src 'self'; img-src 'self' data: https:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-src 'self' http: https:"
)

// embeddedStatic is the front end build embedded in the binary (web/dist/app).
func embeddedStatic() fs.FS {
	sub, err := fs.Sub(web.Dist, "dist/app")
	if err != nil {
		return nil
	}
	return sub
}

// fallback serves everything no other route claimed. API, Bark and health paths
// that matched nothing get a JSON 404; the rest belongs to the front end.
func (h *handler) fallback(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if p == "/api" || strings.HasPrefix(p, "/api/") || p == "/bark" || strings.HasPrefix(p, "/bark/") || p == "/healthz" ||
		(r.Method != http.MethodGet && r.Method != http.MethodHead) {
		h.notFound(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+p), "/")
	if name != "" && name != "index.html" {
		if h.serveFile(w, r, name) {
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r) // a missing hashed asset must not turn into HTML
			return
		}
	}
	h.serveIndex(w, r)
}

// serveFile serves one regular file from the static tree; false if there is none.
func (h *handler) serveFile(w http.ResponseWriter, r *http.Request, name string) bool {
	if h.static == nil {
		return false
	}
	data, err := fs.ReadFile(h.static, name)
	if err != nil {
		return false
	}
	if strings.HasPrefix(name, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	ext := path.Ext(name)
	ct := mime.TypeByExtension(ext)
	if strings.EqualFold(ext, ".webmanifest") {
		// The web app manifest has a type of its own that not every system table knows.
		ct = "application/manifest+json"
	}
	if ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	return true
}

// serveIndex serves index.html with the current theme tokens inlined, so the
// first paint already has the right colours.
func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	var raw []byte
	if h.static != nil {
		raw, _ = fs.ReadFile(h.static, "index.html")
	}
	hd := w.Header()
	loc := h.svc.UI.Locale(r.Context())
	if raw == nil {
		hd.Set("Content-Type", "text/html; charset=utf-8")
		hd.Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(renderPlaceholderPage(loc)))
		return
	}
	page := string(raw)
	page = strings.Replace(page, `<html lang="zh-CN">`, `<html lang="`+html.EscapeString(string(loc))+`">`, 1)
	if strings.Contains(page, tokensMarker) {
		page = strings.Replace(page, tokensMarker, h.tokensStyle(r), 1)
	}
	if strings.Contains(page, faviconMarker) {
		page = strings.Replace(page, faviconMarker, h.faviconLink(r.Context()), 1)
	}
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("Content-Security-Policy", indexCSP)
	_, _ = w.Write([]byte(page))
}

// faviconLink renders the <link rel="icon"> tag for the stored favicon
// setting. Falls back to the Hearth logo when there is no setting or the
// store cannot be read.
func (h *handler) faviconLink(ctx context.Context) string {
	href := "/logo.svg"
	if s, err := h.svc.UI.Settings(ctx); err == nil && s.FaviconHref != "" {
		href = s.FaviconHref
	} else if err != nil {
		h.log.Warn("cannot read the favicon setting", "err", herr.From(err).Code)
	}
	return `<link rel="icon" href="` + html.EscapeString(href) + `">`
}

// tokensStyle renders the <style id="hearth-tokens"> block for the stored theme.
// light / dark / night emit one set; system emits light plus a dark media
// override (it never turns into night).
func (h *handler) tokensStyle(r *http.Request) string {
	th, err := h.svc.UI.Theme(r.Context())
	if err != nil {
		h.log.Warn("cannot inline theme tokens", "err", herr.From(err).Code)
		return ""
	}
	var b strings.Builder
	b.WriteString(`<style id="hearth-tokens">`)
	if th.Params.Mode == "system" {
		writeRoot(&b, th.Tokens.Light)
		b.WriteString("@media (prefers-color-scheme: dark){")
		writeRoot(&b, th.Tokens.Dark)
		b.WriteString("}")
	} else {
		writeRoot(&b, th.Tokens.TokensFor(uikit.Mode(th.Params.Mode)))
	}
	b.WriteString("</style>")
	return b.String()
}

func writeRoot(b *strings.Builder, ts uikit.TokenSet) {
	keys := make([]string, 0, len(ts))
	for k := range ts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	b.WriteString(":root{")
	for _, k := range keys {
		b.WriteString("--" + k + ":" + ts[k] + ";")
	}
	b.WriteString("}")
}

func renderPlaceholderPage(loc i18n.Locale) string {
	return `<!doctype html>
<html lang="` + html.EscapeString(string(loc)) + `"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Hearth</title>
<style>body{font:16px/1.6 system-ui,sans-serif;max-width:32rem;margin:15vh auto;padding:0 1.5rem;color:#222}code{background:#eee;padding:.1em .4em;border-radius:4px}</style>
</head><body>
<h1>Hearth</h1>
<p>` + i18n.T(loc, "static.placeholder.notBuilt") + `</p>
<p>` + i18n.T(loc, "static.placeholder.apiReady") + `</p>
</body></html>
`
}
