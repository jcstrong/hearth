package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/iconlib"
)

// QuickLinkRequest is the input to QuickAddLink: just a URL. Name, icon, and
// whether the address belongs to LAN (local_url) or remote (remote_url) are
// inferred automatically.
type QuickLinkRequest struct {
	URL string `json:"url"`
}

const (
	quickLinkProbeBudget  = 5 * time.Second
	quickLinkPageTimeout  = 3500 * time.Millisecond
	quickLinkAssetTimeout = 2500 * time.Millisecond
	quickLinkMaxHTMLBytes = 256 << 10
	quickLinkMaxIconBytes = 512 << 10
	quickLinkMaxDataBytes = 44 << 10 // base64 expands ~4/3, staying safely under 64KB
	quickLinkMaxRedirects = 5
	quickLinkAnySize      = 1 << 24
	quickLinkUA           = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

var (
	qlTitleRe = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	qlMetaRe  = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	qlLinkRe  = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	qlAttrRe  = regexp.MustCompile(`(?is)([a-zA-Z:-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	qlSizesRe = regexp.MustCompile(`(\d+)[xX×](\d+)`)
	qlSpaceRe = regexp.MustCompile(`\s+`)

	// Overridable in tests so unit tests never rely on external network access.
	quickLinkHTTPClientFn     = defaultQuickLinkHTTPClient
	quickLinkPublicFaviconsFn = defaultQuickLinkPublicFavicons
)

func defaultQuickLinkPublicFavicons(host string) []string {
	q := url.QueryEscape(host)
	return []string{
		"https://www.google.com/s2/favicons?domain=" + q + "&sz=128",
		"https://icons.duckduckgo.com/ip3/" + q + ".ico",
	}
}

func defaultQuickLinkHTTPClient(insecureTLS bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if insecureTLS {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // LAN self-signed certs
	}
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) >= quickLinkMaxRedirects {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

var lanHostSuffixes = []string{
	".local",
	".lan",
	".home",
	".home.arpa",
	".internal",
	".localdomain",
	".intranet",
	".corp",
	".localhost",
}

// IsLANHost reports whether host (hostname or IP literal without port) is a
// LAN / loopback address as opposed to a remote / Tailscale / public address.
func IsLANHost(host string, isLocalHost func(string) bool) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), "."))
	if h == "" {
		return false
	}
	// Tailscale MagicDNS and CGNAT IPs are always remote.
	if strings.HasSuffix(h, ".ts.net") || isTailscaleCGNAT(h) {
		return false
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast()
	}
	if h == "localhost" {
		return true
	}
	for _, suf := range lanHostSuffixes {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	// Single-label hostnames (e.g. "nas", "router", "macmini") are local.
	if !strings.Contains(h, ".") {
		return true
	}
	if isLocalHost != nil && isLocalHost(h) {
		return true
	}
	return false
}

// IsLANURL reports whether rawURL points at a LAN / loopback host.
func IsLANURL(rawURL string, isLocalHost func(string) bool) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return IsLANHost(u.Hostname(), isLocalHost)
}

// NormalizeLinkURL trims raw, adds http:// (for LAN/IP hosts) or https:// (for
// remote domains) when no scheme is provided, and validates the result.
func NormalizeLinkURL(raw string, isLocalHost func(string) bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", validateLinkURL("")
	}
	if !strings.Contains(s, "://") {
		authority := s
		if i := strings.IndexAny(authority, "/?#"); i >= 0 {
			authority = authority[:i]
		}
		host := authority
		if h, _, err := net.SplitHostPort(authority); err == nil {
			host = h
		} else {
			host = strings.Trim(authority, "[]")
		}
		scheme := "https://"
		if IsLANHost(host, isLocalHost) || net.ParseIP(host) != nil {
			scheme = "http://"
		}
		s = scheme + s
	}
	if err := validateLinkURL(s); err != nil {
		return "", err
	}
	return s, nil
}

// QuickAddLink normalizes rawURL, classifies it as LAN or remote, probes the
// target page for its title and favicon, and creates the link app.
func (s *AppService) QuickAddLink(ctx context.Context, a Actor, req QuickLinkRequest, framers []string) (App, error) {
	if err := a.validate(); err != nil {
		return App{}, err
	}
	normURL, err := NormalizeLinkURL(req.URL, s.d.isLocalHost)
	if err != nil {
		return App{}, err
	}
	if err := s.checkDuplicateURL(ctx, normURL); err != nil {
		return App{}, err
	}
	isLAN := IsLANURL(normURL, s.d.isLocalHost)
	meta := probeLinkMetadata(ctx, normURL, isLAN)

	newReq := NewLinkApp{
		Name: meta.Name,
		Icon: meta.Icon,
	}
	if isLAN {
		newReq.LocalURL = normURL
	} else {
		newReq.RemoteURL = normURL
	}
	return s.AddLinkAskedFrom(ctx, a, newReq, framers)
}

type quickLinkMeta struct {
	Name string
	Icon string
}

type quickIconCand struct {
	url  string
	area int
}

func probeLinkMetadata(ctx context.Context, rawURL string, isLAN bool) quickLinkMeta {
	pctx, cancel := context.WithTimeout(ctx, quickLinkProbeBudget)
	defer cancel()

	client := quickLinkHTTPClientFn(isLAN)
	parsed, _ := url.Parse(rawURL)
	isSubpage := parsed != nil && parsed.Path != "" && parsed.Path != "/"

	var (
		pageHTML string
		finalURL = rawURL
		iconCand []quickIconCand
		manifest string
		metaName string
	)

	if body, final, status, ok := qlFetchPage(pctx, client, rawURL, quickLinkPageTimeout, quickLinkMaxHTMLBytes); ok {
		pageHTML = body
		if final != "" {
			finalURL = final
		}
		if status >= 200 && status < 300 {
			metaName = extractPageName(pageHTML, isSubpage)
			iconCand, manifest = extractLinkIcons(pageHTML, finalURL)
		} else {
			// 401/403 pages (login walls, Cloudflare challenges) often have
			// generic titles ("Just a moment..."), so ignore the title, but
			// still salvage any <link rel="icon"> they embed (e.g. linux.do).
			iconCand, _ = extractLinkIcons(pageHTML, finalURL)
		}
	}

	if manifest != "" && (metaName == "" || !hasGoodIconCandidate(iconCand)) {
		if mBody, _, ok := qlFetchText(pctx, client, manifest, quickLinkAssetTimeout, 64<<10); ok {
			mName, mIcons := parseManifestMeta(mBody, manifest)
			if metaName == "" && mName != "" {
				metaName = mName
			}
			iconCand = append(iconCand, mIcons...)
		}
	}

	name := cleanLinkName(metaName)
	if name == "" {
		name = fallbackLinkName(rawURL)
	}

	// Pick best working icon from discovered candidates, then /favicon.ico.
	sort.SliceStable(iconCand, func(i, j int) bool { return iconCand[i].area > iconCand[j].area })
	if base, err := url.Parse(finalURL); err == nil && base.Scheme != "" && base.Host != "" {
		fav := base.Scheme + "://" + base.Host + "/favicon.ico"
		iconCand = append(iconCand, quickIconCand{url: fav, area: -1})
	}

	icon := pickWorkingIcon(pctx, client, iconCand, isLAN)
	if icon == "" {
		if slug := matchIconLibForLink(name, rawURL); slug != "" {
			icon = "lib:" + slug
		}
	}
	if icon == "" && !isLAN && parsed != nil {
		if host := publicFaviconHost(parsed.Hostname()); host != "" {
			var fallback []quickIconCand
			for i, u := range quickLinkPublicFaviconsFn(host) {
				fallback = append(fallback, quickIconCand{url: u, area: -10 - i})
			}
			icon = pickWorkingIcon(pctx, client, fallback, false)
		}
	}

	return quickLinkMeta{Name: name, Icon: icon}
}

func publicFaviconHost(raw string) string {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if h == "" || !strings.Contains(h, ".") || net.ParseIP(h) != nil {
		return ""
	}
	for _, suf := range []string{".ts.net", ".invalid", ".test", ".example", ".localhost"} {
		if strings.HasSuffix(h, suf) {
			return ""
		}
	}
	return h
}

func hasGoodIconCandidate(cands []quickIconCand) bool {
	for _, c := range cands {
		if c.area >= 64*64 {
			return true
		}
	}
	return false
}

func pickWorkingIcon(ctx context.Context, client *http.Client, cands []quickIconCand, isLAN bool) string {
	seen := make(map[string]bool, len(cands))
	tried := 0
	for _, c := range cands {
		if c.url == "" || seen[c.url] {
			continue
		}
		seen[c.url] = true
		if strings.HasPrefix(c.url, "data:image/") {
			if len(c.url) <= maxDataURI {
				return c.url
			}
			continue
		}
		if tried >= 4 {
			break
		}
		tried++
		data, mime, ok := qlFetchImage(ctx, client, c.url, quickLinkAssetTimeout)
		if !ok {
			continue
		}
		// Self-signed LAN HTTPS images may fail standard TLS in the browser /
		// icon cache; inline small ones as data URIs so they always render.
		if isLAN && strings.HasPrefix(strings.ToLower(c.url), "https://") && len(data) <= quickLinkMaxDataBytes {
			uri := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
			if len(uri) <= maxDataURI {
				return uri
			}
		}
		if len(c.url) <= 2048 {
			return c.url
		}
	}
	return ""
}

func matchIconLibForLink(name, rawURL string) string {
	if slug := iconlib.Match("", name); slug != "" {
		return slug
	}
	if u, err := url.Parse(rawURL); err == nil {
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		stem := host
		if i := strings.Index(stem, "."); i > 0 {
			stem = stem[:i]
		}
		if slug := iconlib.Match("", stem); slug != "" {
			return slug
		}
	}
	return ""
}

func qlFetchPage(ctx context.Context, client *http.Client, rawURL string, timeout time.Duration, limit int64) (string, string, int, bool) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", 0, false
	}
	req.Header.Set("User-Agent", quickLinkUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return "", "", 0, false
	}
	defer resp.Body.Close()
	okStatus := (resp.StatusCode >= 200 && resp.StatusCode < 300) ||
		resp.StatusCode == http.StatusUnauthorized ||
		resp.StatusCode == http.StatusForbidden
	if !okStatus {
		return "", "", resp.StatusCode, false
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil || len(b) == 0 {
		return "", "", resp.StatusCode, false
	}
	final := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return string(b), final, resp.StatusCode, true
}

func qlFetchText(ctx context.Context, client *http.Client, rawURL string, timeout time.Duration, limit int64) (string, string, bool) {
	body, final, status, ok := qlFetchPage(ctx, client, rawURL, timeout, limit)
	if !ok || status < 200 || status >= 300 {
		return "", "", false
	}
	return body, final, true
}

func qlFetchImage(ctx context.Context, client *http.Client, rawURL string, timeout time.Duration) ([]byte, string, bool) {
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", false
	}
	req.Header.Set("User-Agent", quickLinkUA)
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/svg+xml,image/*,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", false
	}
	if resp.ContentLength > quickLinkMaxIconBytes {
		return nil, "", false
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, quickLinkMaxIconBytes+1))
	if err != nil || len(b) == 0 || len(b) > quickLinkMaxIconBytes {
		return nil, "", false
	}
	mime, ok := qlSniffImageMIME(b)
	if !ok {
		return nil, "", false
	}
	return b, mime, true
}

func qlSniffImageMIME(b []byte) (string, bool) {
	switch {
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "image/png", true
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg", true
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "image/gif", true
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp", true
	case len(b) >= 4 && b[0] == 0 && b[1] == 0 && (b[2] == 1 || b[2] == 2) && b[3] == 0:
		return "image/x-icon", true
	}
	t := bytes.TrimLeft(b, " \t\r\n\xef\xbb\xbf")
	if len(t) > 0 && t[0] == '<' {
		head := t
		if len(head) > 2048 {
			head = head[:2048]
		}
		if bytes.HasPrefix(head, []byte("<svg")) ||
			(bytes.HasPrefix(head, []byte("<?xml")) && bytes.Contains(head, []byte("<svg"))) {
			return "image/svg+xml", true
		}
	}
	return "", false
}

func qlParseAttrs(tag string) map[string]string {
	m := map[string]string{}
	for _, match := range qlAttrRe.FindAllStringSubmatch(tag, -1) {
		v := match[2]
		if match[3] != "" {
			v = match[3]
		} else if v == "" && match[4] != "" {
			v = match[4]
		}
		m[strings.ToLower(match[1])] = html.UnescapeString(v)
	}
	return m
}

func qlSizeArea(sizes string) int {
	s := strings.TrimSpace(sizes)
	if s == "" {
		return 0
	}
	if strings.EqualFold(s, "any") {
		return quickLinkAnySize
	}
	if m := qlSizesRe.FindStringSubmatch(s); m != nil {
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

func qlResolveURL(ref, base string) (string, bool) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", false
	}
	if strings.HasPrefix(trimmed, "data:image/") {
		return trimmed, true
	}
	b, err := url.Parse(base)
	if err != nil {
		return "", false
	}
	u, err := b.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	return u.String(), true
}

func extractLinkIcons(pageHTML, base string) (cands []quickIconCand, manifest string) {
	for _, tag := range qlLinkRe.FindAllString(pageHTML, -1) {
		attrs := qlParseAttrs(tag)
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
			case "apple-touch-icon", "apple-touch-icon-precomposed":
				isIcon, apple = true, true
			}
		}
		if isManifest {
			if u, ok := qlResolveURL(href, base); ok && !strings.HasPrefix(u, "data:") && manifest == "" {
				manifest = u
			}
			continue
		}
		if !isIcon {
			continue
		}
		area := qlSizeArea(attrs["sizes"])
		if area == 0 {
			if apple {
				area = 180 * 180
			} else if strings.HasSuffix(strings.ToLower(strings.Split(href, "?")[0]), ".svg") ||
				strings.Contains(strings.ToLower(attrs["type"]), "svg") ||
				strings.HasPrefix(href, "data:image/svg+xml") {
				area = quickLinkAnySize
			}
		}
		if u, ok := qlResolveURL(href, base); ok {
			cands = append(cands, quickIconCand{url: u, area: area})
		}
	}
	return cands, manifest
}

func parseManifestMeta(body, manifestURL string) (string, []quickIconCand) {
	var m struct {
		ShortName string `json:"short_name"`
		Name      string `json:"name"`
		Icons     []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	}
	if json.Unmarshal([]byte(body), &m) != nil {
		return "", nil
	}
	name := strings.TrimSpace(m.ShortName)
	if name == "" {
		name = strings.TrimSpace(m.Name)
	}
	var out []quickIconCand
	for _, ic := range m.Icons {
		if ic.Src == "" {
			continue
		}
		area := qlSizeArea(ic.Sizes)
		svg := strings.Contains(strings.ToLower(ic.Type), "svg") ||
			strings.HasSuffix(strings.ToLower(ic.Src), ".svg")
		if area == 0 && svg {
			area = quickLinkAnySize
		}
		if u, ok := qlResolveURL(ic.Src, manifestURL); ok {
			out = append(out, quickIconCand{url: u, area: area})
		}
	}
	return name, out
}

var genericPageNames = map[string]bool{
	"home":               true,
	"index":              true,
	"login":              true,
	"sign in":            true,
	"signin":             true,
	"loading":            true,
	"loading...":         true,
	"untitled":           true,
	"document":           true,
	"dashboard":          true,
	"just a moment":      true,
	"just a moment...":   true,
	"attention required": true,
	"404":                true,
	"403":                true,
	"500":                true,
	"error":              true,
	"首页":                 true,
	"登录":                 true,
	"加载中":                true,
}

func isGenericPageName(s string) bool {
	return genericPageNames[strings.ToLower(strings.TrimSpace(s))]
}

func extractPageName(pageHTML string, isSubpage bool) string {
	var appName, ogSite, ogTitle, title string
	if m := qlTitleRe.FindStringSubmatch(pageHTML); m != nil {
		title = normalizeSpace(html.UnescapeString(m[1]))
	}
	for _, tag := range qlMetaRe.FindAllString(pageHTML, -1) {
		attrs := qlParseAttrs(tag)
		content := normalizeSpace(attrs["content"])
		if content == "" {
			continue
		}
		nameAttr := strings.ToLower(attrs["name"])
		propAttr := strings.ToLower(attrs["property"])
		switch {
		case nameAttr == "application-name" && appName == "":
			appName = content
		case propAttr == "og:site_name" && ogSite == "":
			ogSite = content
		case propAttr == "og:title" && ogTitle == "":
			ogTitle = content
		}
	}

	shortTitle := shortenTitle(title)
	shortOGTitle := shortenTitle(ogTitle)

	var order []string
	if isSubpage {
		order = []string{shortTitle, shortOGTitle, appName, ogSite}
	} else {
		order = []string{appName, shortTitle, ogSite, shortOGTitle}
	}
	for _, cand := range order {
		if cand != "" && !isGenericPageName(cand) {
			return cand
		}
	}
	return ""
}

func shortenTitle(t string) string {
	t = normalizeSpace(t)
	if t == "" {
		return ""
	}
	if utf8.RuneCountInString(t) <= 20 {
		return t
	}
	for _, sep := range []string{" - ", " — ", " – ", " | ", " · ", " : ", " :: "} {
		if idx := strings.Index(t, sep); idx > 0 {
			first := strings.TrimSpace(t[:idx])
			if n := utf8.RuneCountInString(first); n >= 2 && n <= 30 {
				return first
			}
		}
	}
	return t
}

func normalizeSpace(s string) string {
	return strings.TrimSpace(qlSpaceRe.ReplaceAllString(s, " "))
}

func cleanLinkName(s string) string {
	s = normalizeSpace(s)
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) > 40 {
		s = strings.TrimSpace(string(runes[:40]))
	}
	return s
}

func fallbackLinkName(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return "链接"
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	port := u.Port()
	if net.ParseIP(host) != nil || host == "localhost" {
		if port != "" && port != "80" && port != "443" {
			return cleanLinkName(host + ":" + port)
		}
		return cleanLinkName(host)
	}
	if strings.HasSuffix(host, ".ts.net") {
		if stem, _, ok := strings.Cut(host, "."); ok && stem != "" {
			if port != "" && port != "80" && port != "443" {
				return cleanLinkName(stem + ":" + port)
			}
			return cleanLinkName(stem)
		}
	}
	// Strip common TLD for clean 2-label domains like github.com -> GitHub / github.
	parts := strings.Split(host, ".")
	if len(parts) == 2 && len(parts[0]) >= 2 {
		stem := parts[0]
		if port != "" && port != "80" && port != "443" {
			return cleanLinkName(stem + ":" + port)
		}
		return cleanLinkName(strings.ToUpper(stem[:1]) + stem[1:])
	}
	if port != "" && port != "80" && port != "443" {
		return cleanLinkName(host + ":" + port)
	}
	return cleanLinkName(host)
}
