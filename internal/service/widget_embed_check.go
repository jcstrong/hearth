package service

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
)

// The reasons an embed check gives. embeddable is true for ok alone.
const (
	EmbedCheckOK             = "ok"
	EmbedCheckXFrameOptions  = "x_frame_options"
	EmbedCheckFrameAncestors = "frame_ancestors"
	EmbedCheckUnreachable    = "unreachable"
	EmbedCheckInvalidURL     = "invalid_url"
)

// maxEmbedRedirects bounds the redirects an embed probe follows inside one
// origin.
const maxEmbedRedirects = 5

// EmbedCheckResult is what GET /api/apps/{id}/widgets/{name}/embed-check
// answers: what the server saw when it asked the embed target for its response
// headers. status, x_frame_options and frame_ancestors are what came back and
// are null when there was no response or no such header.
type EmbedCheckResult struct {
	URL            string  `json:"url"`
	Reachable      bool    `json:"reachable"`
	Status         *int    `json:"status"`
	XFrameOptions  *string `json:"x_frame_options"`
	FrameAncestors *string `json:"frame_ancestors"`
	Embeddable     bool    `json:"embeddable"`
	Reason         string  `json:"reason"`
	CheckedAt      int64   `json:"checked_at"` // ms
}

func (d Deps) embedCheckTimeout() time.Duration {
	if d.EmbedCheckTimeout <= 0 {
		return 6 * time.Second
	}
	return d.EmbedCheckTimeout
}

// notAnEmbed is the error of a crop or an embed check asked of a widget that
// is not an embed widget.
func notAnEmbed(name string, w WidgetDecl) error {
	return herr.New("invalid_widget",
		fmt.Sprintf("widget %q is a %s widget; only an embed widget has a page to frame", name, w.EffectiveSource()),
		"register it with source=embed first")
}

// EmbedCheck asks the page an embed widget shows for its response headers and
// says whether a page on one of the ancestors may frame it. ancestors are
// origins ("http://192.168.1.20:7700"); empty means the framing page's origin
// is not known. The answer is a hint seen from the machine Hearth runs on, not
// a verdict for the browser: a target this machine cannot reach is reported
// unreachable, and so is a redirect that leaves the target's origin, which the
// probe does not follow.
func (s *UIService) EmbedCheck(ctx context.Context, appID, name string, ancestors []string) (EmbedCheckResult, error) {
	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return EmbedCheckResult{}, err
	}
	res := EmbedCheckResult{Reason: EmbedCheckInvalidURL, CheckedAt: s.d.Now().UnixMilli()}
	for _, w := range parseWidgets(app.Widgets) {
		if w.Name != name {
			continue
		}
		if w.EffectiveSource() != WidgetSourceEmbed || w.Embed == nil {
			return EmbedCheckResult{}, notAnEmbed(name, w)
		}
		res.URL = w.Embed.URL
		if app.Kind == "builtin" && isBuiltinOwnPage(res.URL, app.ID) {
			// Builtin full pages (/apps/<id>/) live on Hearth's own origin and ship
			// with frame-ancestors 'self'. Even if the saved embed URL recorded another
			// host or port, the front end loads it from Hearth's current origin.
			status := http.StatusOK
			res.Reachable = true
			res.Status = &status
			res.Embeddable = true
			res.Reason = EmbedCheckOK
			return res, nil
		}
		return s.probeEmbed(ctx, res, ancestors), nil
	}
	return EmbedCheckResult{}, widgetNotFound(appID, name)
}

func isBuiltinOwnPage(rawURL, appID string) bool {
	if appID == "" {
		return false
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return false
	}
	want := "/apps/" + url.PathEscape(appID) + "/"
	return u.Path == want || strings.HasPrefix(u.Path, want)
}

// probeEmbed makes the request behind an embed check and reads nothing of the
// answer but the status line and the headers.
func (s *UIService) probeEmbed(ctx context.Context, res EmbedCheckResult, ancestors []string) EmbedCheckResult {
	return s.d.probeEmbed(ctx, res, ancestors)
}

func (d *Deps) probeEmbed(ctx context.Context, res EmbedCheckResult, ancestors []string) EmbedCheckResult {
	u, err := url.Parse(strings.TrimSpace(res.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		res.Reason = EmbedCheckInvalidURL
		return res
	}
	isLAN := IsLANHost(u.Hostname(), d.isLocalHost)
	resp, err := d.probeEmbedOnce(ctx, u, d.embedClient(isLAN))
	if err != nil && d.canTryEmbedFallbackProxy(u, isLAN) {
		for _, proxyRaw := range d.embedFallbackProxies(ctx) {
			client, ok := d.embedClientWithProxy(proxyRaw)
			if !ok {
				continue
			}
			if r2, err2 := d.probeEmbedOnce(ctx, u, client); err2 == nil {
				resp, err = r2, nil
				break
			}
		}
	}
	if err != nil {
		res.Reason = EmbedCheckUnreachable
		return res
	}
	defer resp.Body.Close()
	// A redirect was not followed because it leaves the origin: what it leads
	// to was never seen.
	if loc := resp.Header.Get("Location"); loc != "" && resp.StatusCode >= 300 && resp.StatusCode < 400 {
		res.Reason = EmbedCheckUnreachable
		return res
	}
	res.Reachable = true
	res.Status = &resp.StatusCode
	if xfo := strings.Join(resp.Header.Values("X-Frame-Options"), ", "); xfo != "" {
		res.XFrameOptions = &xfo
	}
	lists := frameAncestorLists(resp.Header.Values("Content-Security-Policy"))
	if len(lists) > 0 {
		fa := strings.Join(lists, ", ")
		res.FrameAncestors = &fa
	}
	framers := originsOf(ancestors)
	finalURL := u
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL
	}
	self, _ := originOf(finalURL)
	switch {
	case xfoBlocks(resp.Header, framers, self):
		res.Reason = EmbedCheckXFrameOptions
	case frameAncestorsBlocks(lists, framers, self):
		res.Reason = EmbedCheckFrameAncestors
	default:
		res.Reason, res.Embeddable = EmbedCheckOK, true
	}
	return res
}

func (d *Deps) probeEmbedOnce(ctx context.Context, u *url.URL, client *http.Client) (*http.Response, error) {
	pctx, cancel := context.WithTimeout(ctx, d.embedCheckTimeout())
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	// What a browser asks for when it loads a page into a frame.
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("User-Agent", "hearth-embed-check")
	return client.Do(req)
}

func (d *Deps) usesDefaultHTTPTransport() bool {
	return d.HTTP == nil || d.HTTP.Transport == nil
}

func (d *Deps) canTryEmbedFallbackProxy(u *url.URL, isLAN bool) bool {
	if !d.usesDefaultHTTPTransport() || isLAN {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if strings.HasSuffix(host, ".ts.net") {
		return false
	}
	if p, err := http.ProxyFromEnvironment(&http.Request{URL: u}); err == nil && p != nil {
		return false
	}
	return true
}

func (d *Deps) embedFallbackProxies(ctx context.Context) []string {
	var out []string
	seen := map[string]bool{}
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		out = append(out, s)
	}
	if d.Store != nil {
		if raw, ok, err := d.Store.GetSetting(ctx, settingPushProxy); err == nil && ok {
			add(raw)
		}
	}
	if d.DiscoverProxies != nil {
		dctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		for _, p := range d.DiscoverProxies(dctx) {
			add(p)
		}
	}
	return out
}

// EmbedRefused is the code a preview address is refused with: the server saw
// the page it leads to refuse to be framed.
const EmbedRefused = "preview_not_embeddable"

const embedRefusedHint = "use a page that allows being framed, host a preview page of the app's own (widget_set with as_preview), or leave preview_url empty"

// embedRefusedHintUnasked is the hint when no page said where it shows the
// preview — the CLI and MCP: a page that names hosts in frame-ancestors is
// then refused for want of that address alone, so the hint says to pass it.
const embedRefusedHintUnasked = embedRefusedHint +
	"; a page that names hosts in frame-ancestors is kept only when asked from one of them: pass the origin the home screen is opened at (--preview-from, MCP preview_from)"

// refusedHint is what to do about a page that cannot be framed, by whether
// the page that shows the preview is known.
func refusedHint(framers []string) string {
	if len(framers) == 0 {
		return embedRefusedHintUnasked
	}
	return embedRefusedHint
}

// previewRefused is the error to refuse a preview address with, or nil. The
// page the address leads to is asked whether a page at one of framers may
// show it, the way the embed check of a widget asks; framers empty means the
// page that shows the preview is not known. Only what the server saw refuse
// refuses: a page it could not reach, or one that went on to another
// address, is kept as before, since what a browser can reach and frame is
// not the server's to say. Not asked: an empty address (the app's own page),
// a Hearth-hosted page (/w/…), the official page of an official app, and
// the address the app keeps already, so that a write which passes it along
// with another field does not fail on it.
func (s *UIService) previewRefused(ctx context.Context, appID, v string, framers []string) error {
	if v == "" || strings.HasPrefix(v, "/w/") {
		return nil
	}
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, appID)
	if err != nil {
		return nil // the write itself says what is wrong with the app
	}
	if app.Kind == "builtin" && isBuiltinOwnPage(v, appID) {
		return nil
	}
	if cur, err := r.AppMeta(ctx, appID); err == nil && cur.PreviewURL == v {
		return nil
	}
	return s.d.probeEmbedRefused(ctx, v, framers)
}

func (d *Deps) probeEmbedRefused(ctx context.Context, v string, framers []string) error {
	if v == "" || strings.HasPrefix(v, "/w/") {
		return nil
	}
	res := d.probeEmbed(ctx, EmbedCheckResult{URL: v, Reason: EmbedCheckInvalidURL, CheckedAt: d.Now().UnixMilli()}, framers)
	switch res.Reason {
	case EmbedCheckXFrameOptions:
		return herr.New(EmbedRefused,
			fmt.Sprintf("the page at %s sets X-Frame-Options: %s, so it cannot be shown in a preview", v, *res.XFrameOptions),
			refusedHint(framers))
	case EmbedCheckFrameAncestors:
		return herr.New(EmbedRefused,
			fmt.Sprintf("the page at %s lets only %s frame it (Content-Security-Policy: frame-ancestors), so it cannot be shown in a preview", v, *res.FrameAncestors),
			refusedHint(framers))
	}
	return nil
}

// embedClient is the client of embed probes: the transport of the process's
// client, so the machine's proxy settings apply, the probe's own timeout, and
// no redirect to another site. LAN HTTPS targets allow self-signed certificates
// when using the default transport so self-hosted services can still be probed.
func (d *Deps) embedClient(isLAN bool) *http.Client {
	rt := localBypassTransport(d.HTTP)
	if isLAN && d.usesDefaultHTTPTransport() {
		if tr, ok := rt.(*http.Transport); ok {
			tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // LAN self-signed certs
		}
	}
	return &http.Client{
		Timeout:       d.embedCheckTimeout(),
		Transport:     rt,
		CheckRedirect: sameOriginRedirect,
	}
}

func (d *Deps) embedClientWithProxy(proxyRaw string) (*http.Client, bool) {
	pu, err := url.Parse(strings.TrimSpace(proxyRaw))
	if err != nil || pu.Host == "" {
		return nil, false
	}
	switch strings.ToLower(pu.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, false
	}
	var tr *http.Transport
	if def, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = def.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.Proxy = http.ProxyURL(pu)
	return &http.Client{
		Timeout:       d.embedCheckTimeout(),
		Transport:     tr,
		CheckRedirect: sameOriginRedirect,
	}, true
}

// sameOriginRedirect is the redirect policy of an embed probe: follow inside
// the origin it started from (a login page on the same host is where a browser
// would go too), as well as standard http->https upgrades and apex<->www
// canonicalization on the same site, never away to an unrelated host.
func sameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxEmbedRedirects || (!sameOrigin(via[0].URL, req.URL) && !sameHostStandardRedirect(via[0].URL, req.URL)) {
		return http.ErrUseLastResponse
	}
	return nil
}

// sameHostStandardRedirect reports whether b is a standard-port HTTP->HTTPS
// upgrade or apex<->www canonical redirect of a on the same site.
func sameHostStandardRedirect(a, b *url.URL) bool {
	ao, okA := originOf(a)
	bo, okB := originOf(b)
	if !okA || !okB {
		return false
	}
	if ao.port != defaultPort(ao.scheme) || bo.port != defaultPort(bo.scheme) {
		return false
	}
	if ao.scheme != bo.scheme && !(ao.scheme == "http" && bo.scheme == "https") {
		return false
	}
	return sameHostOrWWW(ao.host, bo.host)
}

func sameHostOrWWW(a, b string) bool {
	if a == b {
		return true
	}
	if strings.Contains(a, ".") && "www."+a == b {
		return true
	}
	if strings.Contains(b, ".") && a == "www."+b {
		return true
	}
	return false
}

// xfoBlocks reads X-Frame-Options: DENY never may be framed, SAMEORIGIN only by
// the page's own origin. ALLOW-FROM is not read by current browsers and is not
// read here.
func xfoBlocks(h http.Header, framers []origin, self origin) bool {
	for _, v := range h.Values("X-Frame-Options") {
		for _, tok := range strings.Split(v, ",") {
			switch strings.ToUpper(strings.TrimSpace(tok)) {
			case "DENY":
				return true
			case "SAMEORIGIN":
				if !containsOrigin(framers, self) {
					return true
				}
			}
		}
	}
	return false
}

// frameAncestorLists returns the frame-ancestors source list of every Content
// Security Policy that has one: a response may carry several policies, in
// several headers or comma-separated in one, and each has to admit the framing
// page. Report-Only policies enforce nothing and are not read.
func frameAncestorLists(cspHeaders []string) []string {
	var lists []string
	for _, h := range cspHeaders {
		for _, policy := range strings.Split(h, ",") {
			for _, directive := range strings.Split(policy, ";") {
				fields := strings.Fields(directive)
				// Of a directive given twice the first one counts.
				if len(fields) >= 2 && strings.EqualFold(fields[0], "frame-ancestors") {
					lists = append(lists, strings.Join(fields[1:], " "))
					break
				}
			}
		}
	}
	return lists
}

// frameAncestorsBlocks reports whether the frame-ancestors lists keep every
// one of the framing origins out. self is the origin of the framed page
// itself: 'self' in a list names it, not the page that frames it.
func frameAncestorsBlocks(lists []string, framers []origin, self origin) bool {
	for _, list := range lists {
		// With no framing origin known, only a source not tied to one host
		// surely admits the framing page.
		allowed := len(framers) == 0 && sourceListHas(list, untiedSource)
		for _, f := range framers {
			if sourceListAllows(list, f, self) {
				allowed = true
				break
			}
		}
		if !allowed {
			return true
		}
	}
	return false
}

func sourceListHas(list string, does func(string) bool) bool {
	for _, src := range strings.Fields(list) {
		if does(src) {
			return true
		}
	}
	return false
}

func sourceListAllows(list string, framer, self origin) bool {
	for _, src := range strings.Fields(list) {
		if sourceMatches(src, framer, self) {
			return true
		}
	}
	return false
}

// untiedSource says whether a source admits every host: *, a bare scheme, or a
// host wildcard.
func untiedSource(src string) bool {
	switch {
	case src == "*":
		return true
	case strings.HasPrefix(src, "'"):
		return false
	}
	if _, ok := strings.CutSuffix(src, ":"); ok && !strings.Contains(src, "/") {
		return true
	}
	if i := strings.Index(src, "://"); i >= 0 {
		src = src[i+3:]
	}
	return strings.HasPrefix(src, "*") || strings.HasPrefix(src, "[*")
}

// sourceMatches reports whether one source expression of a frame-ancestors
// list admits a page on framer. self is the framed page's own origin.
func sourceMatches(src string, framer, self origin) bool {
	switch {
	case src == "*":
		return true
	case src == "'self'":
		return framer == self
	case strings.HasPrefix(src, "'"):
		return false // a keyword frame-ancestors has no use for: 'unsafe-inline', a nonce, a hash
	}
	if scheme, ok := strings.CutSuffix(src, ":"); ok && !strings.Contains(scheme, "/") {
		return schemeAdmits(scheme, framer.scheme, self.scheme)
	}
	// A host source: [scheme://]host[:port][/path]. The path is not compared.
	rest, srcScheme := src, ""
	if i := strings.Index(rest, "://"); i >= 0 {
		srcScheme, rest = strings.ToLower(rest[:i]), rest[i+3:]
	}
	if i := strings.Index(rest, "/"); i >= 0 {
		rest = rest[:i]
	}
	host, port := rest, ""
	switch {
	case strings.HasPrefix(rest, "["):
		if end := strings.Index(rest, "]"); end >= 0 {
			host = rest[1:end]
			port = strings.TrimPrefix(rest[end+1:], ":")
		}
	default:
		host, port, _ = strings.Cut(rest, ":")
	}
	if !hostMatches(strings.ToLower(host), framer.host) {
		return false
	}
	if srcScheme != "" && srcScheme != "*" && !schemeAdmits(srcScheme, framer.scheme, self.scheme) {
		return false
	}
	switch port {
	case "", "*":
		// No port given: the default port of the framing page's scheme.
		return port == "*" || framer.port == defaultPort(framer.scheme)
	}
	return port == framer.port
}

// schemeAdmits: a source's scheme has to be the framing page's, or http, which
// also admits https. A source without a scheme goes by the framed page's own:
// a page served over http may be framed by its http and https peers.
func schemeAdmits(src, framer, self string) bool {
	switch strings.ToLower(src) {
	case framer:
		return true
	case "http":
		return framer == "https"
	case "":
		return framer == self || (self == "http" && framer == "https")
	}
	return false
}

func hostMatches(src, host string) bool {
	if src == "*" {
		return true
	}
	if base, ok := strings.CutPrefix(src, "*."); ok {
		return host == base || strings.HasSuffix(host, "."+base)
	}
	return src == host
}

// origin is scheme://host:port with the host in lower case and the port
// spelled out, so that "http://h" and "http://h:80" are the same.
type origin struct {
	scheme, host, port string
}

func originOf(u *url.URL) (origin, bool) {
	if u.Scheme == "" || u.Hostname() == "" {
		return origin{}, false
	}
	port := u.Port()
	if port == "" {
		port = defaultPort(u.Scheme)
	}
	return origin{scheme: strings.ToLower(u.Scheme), host: strings.ToLower(u.Hostname()), port: port}, true
}

// originsOf parses a list of origins; what is not an http(s) origin is left out.
func originsOf(raw []string) []origin {
	var out []origin
	for _, r := range raw {
		u, err := url.Parse(r)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		if o, ok := originOf(u); ok {
			out = append(out, o)
		}
	}
	return out
}

func sameOrigin(a, b *url.URL) bool {
	x, ok := originOf(a)
	if !ok {
		return false
	}
	y, ok := originOf(b)
	return ok && x == y
}

func containsOrigin(list []origin, o origin) bool {
	for _, x := range list {
		if x == o {
			return true
		}
	}
	return false
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	}
	return ""
}
