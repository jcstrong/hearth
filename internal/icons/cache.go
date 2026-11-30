package icons

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/jcstrong/hearth/internal/service"
)

// The disk cache lives in {data_dir}/icons/{app_id}/{variant}.{ext} with a
// meta.json next to the files (batch plan B8). An entry is valid for 24 h and
// is invalidated when the app's updated_at moves. Misses of the home-page
// probe are cached too, so a listing does not re-probe dead ports.
const (
	cacheVersion = 1
	cacheTTL     = 24 * time.Hour
	// retryEvery throttles background refresh attempts of a failing source.
	retryEvery = 5 * time.Minute
)

// Entry kinds.
const (
	kindURL        = "url"        // icon_def.src / app.icon http(s) reference
	kindData       = "data"       // data:image URI (bytes stay in the DB, not cached)
	kindDiscovered = "discovered" // found on the app's own home page / favicon
)

// entry is one variant's cache record inside meta.json.
type entry struct {
	Source       string `json:"source"`
	Kind         string `json:"kind"`
	File         string `json:"file,omitempty"`
	ContentType  string `json:"content_type,omitempty"`
	ETag         string `json:"etag,omitempty"`
	FetchedAt    int64  `json:"fetched_at"`
	AppUpdatedAt int64  `json:"app_updated_at"`
	Miss         bool   `json:"miss,omitempty"`
}

type diskMeta struct {
	Version  int               `json:"version"`
	Variants map[string]*entry `json:"variants"`
}

// safeID keeps app ids out of path traversal territory; anything unusual
// becomes a hash (both Meta and File derive it the same way).
var safeID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

func (r *Resolver) cacheDir(appID string) string {
	if !safeID.MatchString(appID) {
		sum := sha256.Sum256([]byte(appID))
		appID = "x-" + hex.EncodeToString(sum[:8])
	}
	return filepath.Join(r.dir, appID)
}

func variantName(variant string) string {
	if variant == "" {
		return "src"
	}
	return variant
}

// probeSource is the pseudo-source recorded for "the home page has no icon".
func probeSource(port int) string {
	return fmt.Sprintf("probe:http://127.0.0.1:%d/", port)
}

func etagOf(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:16]
}

func (r *Resolver) isFresh(e *entry, appUpdatedAt int64) bool {
	return r.now().Unix()-e.FetchedAt < int64(cacheTTL/time.Second) && e.AppUpdatedAt == appUpdatedAt
}

// loadMetaUnlocked reads meta.json; a missing or corrupted file starts over.
// Callers hold r.mu (or accept a benign read race: json.Unmarshal on garbage
// returns an error which we ignore, giving an empty meta).
func (r *Resolver) loadMetaUnlocked(appID string) diskMeta {
	m := diskMeta{Version: cacheVersion, Variants: map[string]*entry{}}
	b, err := os.ReadFile(filepath.Join(r.cacheDir(appID), "meta.json"))
	if err != nil {
		return m
	}
	if json.Unmarshal(b, &m) != nil {
		return diskMeta{Version: cacheVersion, Variants: map[string]*entry{}}
	}
	if m.Variants == nil {
		m.Variants = map[string]*entry{}
	}
	return m
}

// entry reads the variant's cache record, nil when there is none.
func (r *Resolver) entry(app service.App, variant string) *entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.loadMetaUnlocked(app.ID).Variants[variantName(variant)]
}

// putEntry writes the variant's data file (when e.File is set) and meta.json,
// both via temp file + rename.
func (r *Resolver) putEntry(appID string, variant string, e *entry, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	dir := r.cacheDir(appID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	if e.File != "" && data != nil {
		tmp := filepath.Join(dir, e.File+".tmp")
		if os.WriteFile(tmp, data, 0o644) == nil {
			_ = os.Rename(tmp, filepath.Join(dir, e.File))
		} else {
			e.File = ""
		}
	}
	m := r.loadMetaUnlocked(appID)
	m.Version = cacheVersion
	m.Variants[variantName(variant)] = e
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	tmp := filepath.Join(dir, "meta.json.tmp")
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, "meta.json"))
	}
}

// storeImage saves a fetched image under its variant and returns the entry.
func (r *Resolver) storeImage(app service.App, variant, kind, source string, img fetchedImage) *entry {
	info := kindInfo[img.kind]
	e := &entry{
		Kind:         kind,
		Source:       source,
		File:         variantName(variant) + "." + info.ext,
		ContentType:  info.ctype,
		ETag:         etagOf(img.data),
		FetchedAt:    r.now().Unix(),
		AppUpdatedAt: app.UpdatedAt,
	}
	r.putEntry(app.ID, variant, e, img.data)
	return e
}

// saveMiss records that a source had no usable icon, so it is not retried
// until the entry expires or the app changes.
func (r *Resolver) saveMiss(app service.App, variant, source string) {
	r.putEntry(app.ID, variant, &entry{
		Kind:         kindDiscovered,
		Source:       source,
		Miss:         true,
		FetchedAt:    r.now().Unix(),
		AppUpdatedAt: app.UpdatedAt,
	}, nil)
}

// readImage serves a cached entry's file.
func (r *Resolver) readImage(app service.App, e *entry) (service.IconFile, error) {
	if e.File == "" {
		return service.IconFile{}, fmt.Errorf("app %s: cache entry has no file", app.ID)
	}
	b, err := os.ReadFile(filepath.Join(r.cacheDir(app.ID), e.File))
	if err != nil {
		return service.IconFile{}, err
	}
	return entryFile(e, b), nil
}

func entryFile(e *entry, data []byte) service.IconFile {
	ct := e.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	return service.IconFile{ContentType: ct, Data: data, ETag: e.ETag}
}

// cachedEntry returns the entry when it holds this exact source (stale
// entries are returned too — they are refreshed in the background while the
// old bytes keep being served).
func (r *Resolver) cachedEntry(app service.App, variant, source string) *entry {
	e := r.entry(app, variant)
	if e == nil || e.Miss || e.Source != source {
		return nil
	}
	if !r.isFresh(e, app.UpdatedAt) {
		r.refreshAsync(app, variant, source)
	}
	return e
}

// cachedDiscovery returns a fresh discovery outcome (icon or recorded miss),
// nil when the probe has to run again.
func (r *Resolver) cachedDiscovery(app service.App, port int) *entry {
	e := r.entry(app, "")
	if e == nil || e.Kind != kindDiscovered || !r.isFresh(e, app.UpdatedAt) {
		return nil
	}
	if e.Miss {
		if e.Source != probeSource(port) {
			return nil
		}
		return e
	}
	if e.File == "" {
		return nil
	}
	return e
}
