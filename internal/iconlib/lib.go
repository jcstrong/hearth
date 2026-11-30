// Package iconlib embeds the curated icon library used when an app has no
// explicit icon: the "dashboard-icons" collection from homarr-labs
// (Apache-2.0, see NOTICE and LICENSE in this directory). The curation lives
// in list.txt; scripts/iconlib-update.sh downloads the SVGs from
// cdn.jsdelivr.net into svg/ and writes index.json. Until the script has been
// run the library is empty and icon matching falls through to the app's own
// home page and the first-letter fallback.
package iconlib

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
)

//go:embed list.txt index.json NOTICE LICENSE
var metaFS embed.FS

//go:embed svg
var svgFS embed.FS

// indexEntry records one downloaded icon in index.json.
type indexEntry struct {
	File   string `json:"file"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type libIndex struct {
	Version int                   `json:"version"`
	Source  string                `json:"source"`
	License string                `json:"license"`
	Icons   map[string]indexEntry `json:"icons"`
}

// Lib is a loaded icon library. The zero value (and an empty index.json)
// matches nothing, which is the "no download yet" state.
type Lib struct {
	// aliases maps normalized names (lower case, whitespace stripped) and
	// slugs to slugs. Only slugs that were actually downloaded appear.
	aliases map[string]string
	svgs    map[string][]byte
	etags   map[string]string
}

// Normalize lowercases a name and strips all whitespace; the form in which
// app ids, app names and aliases are matched.
func Normalize(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), ""))
}

// New loads a library. meta must hold list.txt and index.json, svg the svg/
// directory. Icons listed in index.json but missing under svg/ are skipped,
// so a partial download degrades to a smaller library instead of an error.
func New(meta, svg fs.FS) (*Lib, error) {
	l := &Lib{aliases: map[string]string{}, svgs: map[string][]byte{}, etags: map[string]string{}}
	raw, err := fs.ReadFile(meta, "index.json")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return l, nil
		}
		return l, err
	}
	var idx libIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return l, fmt.Errorf("iconlib index.json: %w", err)
	}
	for slug, e := range idx.Icons {
		data, err := fs.ReadFile(svg, path.Join("svg", e.File))
		if err != nil {
			continue
		}
		etag := e.SHA256
		if len(etag) > 16 {
			etag = etag[:16]
		}
		l.svgs[slug] = data
		l.etags[slug] = etag
	}
	lines, err := fs.ReadFile(meta, "list.txt")
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			return l, err
		}
		lines = nil
	}
	// list.txt order decides alias conflicts: the first line claiming a name
	// keeps it.
	for _, raw := range strings.Split(string(lines), "\n") {
		line := raw
		if i := strings.Index(line, "#"); i >= 0 {
			line = line[:i]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		slug := strings.ToLower(strings.TrimSpace(fields[0]))
		if _, ok := l.svgs[slug]; !ok {
			continue
		}
		for _, f := range fields {
			k := Normalize(f)
			if k == "" {
				continue
			}
			if _, exists := l.aliases[k]; !exists {
				l.aliases[k] = slug
			}
		}
	}
	return l, nil
}

// Match returns the slug for an app, by id first, then by name; "" when the
// library has no icon for it.
func (l *Lib) Match(id, name string) string {
	if k := Normalize(id); k != "" {
		if slug, ok := l.aliases[k]; ok {
			return slug
		}
	}
	if k := Normalize(name); k != "" {
		if slug, ok := l.aliases[k]; ok {
			return slug
		}
	}
	return ""
}

// Icon returns the SVG bytes and the short etag of a slug.
func (l *Lib) Icon(slug string) ([]byte, string, bool) {
	s := strings.ToLower(strings.TrimSpace(slug))
	data, ok := l.svgs[s]
	if !ok {
		return nil, "", false
	}
	return data, l.etags[s], true
}

// Search returns the slugs containing q (normalized), ascending, at most
// limit of them; an empty q matches every slug (used by GET /api/iconlib).
func (l *Lib) Search(q string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	key := Normalize(q)
	slugs := make([]string, 0, len(l.svgs))
	for slug := range l.svgs {
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	out := []string{}
	for _, s := range slugs {
		if key == "" || strings.Contains(s, key) {
			out = append(out, s)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

// Count is how many icons the library holds.
func (l *Lib) Count() int { return len(l.svgs) }

var builtIn = mustLoad()

func mustLoad() *Lib {
	l, err := New(metaFS, svgFS)
	if err != nil {
		// A broken embed is a build problem; run with an empty library
		// rather than panicking at init.
		return &Lib{aliases: map[string]string{}, svgs: map[string][]byte{}, etags: map[string]string{}}
	}
	return l
}

// Default is the library embedded in the binary.
func Default() *Lib { return builtIn }

// Match matches against the embedded library.
func Match(id, name string) string { return builtIn.Match(id, name) }

// Icon returns an icon of the embedded library.
func Icon(slug string) ([]byte, string, bool) { return builtIn.Icon(slug) }

// Search runs against the embedded library.
func Search(q string, limit int) []string { return builtIn.Search(q, limit) }

// Count is the size of the embedded library.
func Count() int { return builtIn.Count() }
