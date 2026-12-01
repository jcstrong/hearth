package icons

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/service"
)

// Discovery probes the app's own home page for an icon (source 4 in the
// batch plan's priority list), then /favicon.ico (source 5). Everything is
// fetched from http://127.0.0.1:{port} only: links that point elsewhere are
// skipped, and so are redirects that leave the loopback address.
const (
	homeTimeout = 2 * time.Second
	probeBudget = 8 * time.Second
	// how many of the largest candidates to try before giving up
	maxCandidates = 3
	// anySize ranks above every declared WxH (scalable / "any" icons)
	anySize = 1 << 24
)

var (
	linkTagRe = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRe    = regexp.MustCompile(`(?is)([a-zA-Z:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	sizesRe   = regexp.MustCompile(`(\d+)[xX×](\d+)`)
)

type iconCandidate struct {
	url  string
	area int
}

// sortByAreaDesc ranks candidates largest-first; ties keep document order.
func sortByAreaDesc(cands []iconCandidate) {
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].area > cands[j].area })
}

// parseLinkAttrs extracts the attributes of one <link …> tag, keys lowercased.
func parseLinkAttrs(tag string) map[string]string {
	m := map[string]string{}
	for _, match := range attrRe.FindAllStringSubmatch(tag, -1) {
		v := match[2]
		if match[3] != "" {
			v = match[3]
		} else if v == "" && match[4] != "" {
			v = match[4]
		}
		m[strings.ToLower(match[1])] = v
	}
	return m
}

// sizeArea parses a sizes="WxH" attribute (or "any"); 0 when unknown.
func sizeArea(sizes string) int {
	s := strings.TrimSpace(sizes)
	if s == "" {
		return 0
	}
	if strings.EqualFold(s, "any") {
		return anySize
	}
	if m := sizesRe.FindStringSubmatch(s); m != nil {
		w, err1 := strconv.Atoi(m[1])
		h, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil && w > 0 && h > 0 {
			if w > 4096 {
				w = 4096
			}
			if h > 4096 {
				h = 4096
			}
			return w * h
		}
	}
	return 0
}

// resolveLoopback resolves ref against base and keeps it only when it stays
// on plain http on this machine.
func resolveLoopback(ref, base string) (string, bool) {
	b, err := url.Parse(base)
	if err != nil {
		return "", false
	}
	u, err := b.Parse(strings.TrimSpace(ref))
	if err != nil {
		return "", false
	}
	if u.Scheme != "http" || !loopbackHost(u) || u.Host == "" {
		return "", false
	}
	return u.String(), true
}

// linkIcons scans home page HTML for rel=icon / shortcut icon /
// apple-touch-icon links and the manifest reference. Candidates come back
// ranked by declared area, largest first.
func linkIcons(html, base string) (candidates []iconCandidate, manifest string) {
	for _, tag := range linkTagRe.FindAllString(html, -1) {
		attrs := parseLinkAttrs(tag)
		href := attrs["href"]
		if href == "" {
			continue
		}
		rels := strings.Fields(strings.ToLower(attrs["rel"]))
		isManifest, isIcon, apple := false, false, false
		for _, rel := range rels {
			switch rel {
			case "manifest":
				isManifest = true
			case "icon":
				isIcon = true
			case "apple-touch-icon":
				isIcon, apple = true, true
			}
		}
		if isManifest {
			if u, ok := resolveLoopback(href, base); ok && manifest == "" {
				manifest = u
			}
			continue
		}
		if !isIcon {
			continue
		}
		area := sizeArea(attrs["sizes"])
		if area == 0 {
			if apple {
				area = 180 * 180 // the usual size of an apple-touch-icon
			}
			if area == 0 && strings.HasSuffix(strings.ToLower(href), ".svg") {
				area = anySize // unsized svg scales
			}
		}
		if u, ok := resolveLoopback(href, base); ok {
			candidates = append(candidates, iconCandidate{url: u, area: area})
		}
	}
	sortByAreaDesc(candidates)
	return candidates, manifest
}

// manifestIcons parses a web app manifest and returns its icons, resolved
// against the manifest's own URL and ranked by declared area, largest first.
func manifestIcons(body, manifestURL string) []iconCandidate {
	var m struct {
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	}
	if json.Unmarshal([]byte(body), &m) != nil {
		return nil
	}
	var out []iconCandidate
	for _, ic := range m.Icons {
		if ic.Src == "" {
			continue
		}
		area := sizeArea(ic.Sizes)
		svg := strings.Contains(strings.ToLower(ic.Type), "svg") ||
			strings.HasSuffix(strings.ToLower(ic.Src), ".svg")
		if area == 0 && svg {
			area = anySize
		}
		if u, ok := resolveLoopback(ic.Src, manifestURL); ok {
			out = append(out, iconCandidate{url: u, area: area})
		}
	}
	sortByAreaDesc(out)
	return out
}

// appPort is where the app's own home page is: the recorded port, or the
// port inside the local URL.
func appPort(app service.App) int {
	if app.Port > 0 && app.Port < 65536 {
		return app.Port
	}
	if u, err := url.Parse(app.LocalURL); err == nil {
		if s := u.Port(); s != "" {
			if n, err := strconv.Atoi(s); err == nil && n > 0 && n < 65536 {
				return n
			}
		}
	}
	return 0
}

// pageURL is the app's home page on base: the service's root, or the path
// its local address names (a mihomo controller serves its dashboard under
// /ui/, and only that page advertises its icon).
func pageURL(base string, app service.App) string {
	if u, err := url.Parse(app.LocalURL); err == nil && strings.HasPrefix(u.Path, "/") && u.Path != "/" {
		return base + u.Path
	}
	return base + "/"
}

// probe fetches the app's home page, picks the largest icon it advertises
// (link tags and manifest icons together), and falls back to /favicon.ico.
func (r *Resolver) probe(ctx context.Context, app service.App, port int) (fetchedImage, string, bool) {
	dctx, cancel := context.WithTimeout(ctx, probeBudget)
	defer cancel()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	page := pageURL(base, app)

	var candidates []iconCandidate
	if html, ok := r.fetchText(dctx, page, homeTimeout); ok {
		var manifest string
		candidates, manifest = linkIcons(html, page)
		if manifest != "" {
			if body, ok := r.fetchText(dctx, manifest, fetchTimeout); ok {
				candidates = append(candidates, manifestIcons(body, manifest)...)
			}
		}
	}
	// link and manifest candidates are each pre-ranked; this merges the two
	// lists so the largest declared icon is tried first.
	sortByAreaDesc(candidates)
	for i, c := range candidates {
		if i >= maxCandidates {
			break
		}
		if img, err := r.fetch(dctx, c.url, fetchTimeout); err == nil {
			return img, c.url, true
		}
	}
	if img, err := r.fetch(dctx, base+"/favicon.ico", fetchTimeout); err == nil {
		return img, base + "/favicon.ico", true
	}
	return fetchedImage{}, "", false
}
