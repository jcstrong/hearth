// Package widgetproxy serves the home screen's size pages: it fetches an
// app's /hearth/widget/<name> page from its local upstream, serves a page
// Hearth hosts or one that ships inside its binary, renders a template
// itself, strips unsafe response headers, adds a strict security set and
// injects the kit stylesheet link into HTML.
package widgetproxy

import (
	"context"
	"html"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Upstream resolves an app's widget base URL, "http://127.0.0.1:<port>".
type Upstream interface {
	WidgetUpstream(ctx context.Context, appID, name string) (string, error)
}

// Target describes where a declared page widget is loaded from: a local
// upstream HTTP base URL, a Hearth-hosted HTML entry file on disk (when Hearth
// hosts a multi-file package, RootDir is the active version directory and Entry
// is the package-relative entry path), or a page that ships inside the Hearth
// binary (then FS and Name name the file).
type Target struct {
	UpstreamURL string
	FilePath    string
	RootDir     string
	Entry       string
	FS          fs.FS
	Name        string
	AllowPopups bool
}

// Resolver is an optional richer interface implemented alongside Upstream to
// serve Hearth-hosted widget pages directly without a per-widget listener.
type Resolver interface {
	ResolveWidget(ctx context.Context, appID, name string) (Target, error)
}

// TemplateParams is what a request for a template names: the size the card is
// shown at (s, m, l, xl or ""), whether that is on a phone, and the mode.
type TemplateParams struct {
	Size  string
	Phone bool
	Mode  uikit.Mode
}

// TemplateRenderer is an optional interface implemented alongside Resolver for
// templates, the widgets Hearth renders itself. ResolveTemplate answers with
// the page and true for one; false when the widget is none, and the proxy
// serves it as any other.
type TemplateRenderer interface {
	ResolveTemplate(ctx context.Context, appID, name string, p TemplateParams) (page []byte, isTemplate bool, err error)
}

// Kit renders the widget kit stylesheet for one mode and device.
type Kit interface {
	KitCSS(ctx context.Context, mode uikit.Mode, phone bool) (string, error)
}

// maxWidgetBody caps an upstream page or hosted asset at 1 MiB.
const maxWidgetBody = 1 << 20

// kitJSHref is the self-measurement script injected alongside kit.css.
const kitJSHref = "/w/_kit/kit.js?v=1"

// headOpenRe matches the first <head> open tag: "<head" then either ">" or
// whitespace, so <header> never matches.
var headOpenRe = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)

// baseOpenRe detects an existing <base> tag so we do not inject a duplicate.
var baseOpenRe = regexp.MustCompile(`(?i)<base(\s|>)`)

// NewHandler serves GET /w/{app_id}/{name}. client nil → a 5-second client
// that never follows redirects.
func NewHandler(up Upstream, version string, client *http.Client) http.Handler {
	if client == nil {
		client = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveWidget(w, r, up, version, client)
	})
}

// serveWidget proxies one declared size page (or serves a Hearth-hosted file,
// or a template Hearth renders) and injects the widget kit stylesheet.
func serveWidget(w http.ResponseWriter, r *http.Request, up Upstream, version string, client *http.Client) {
	appID, name := r.PathValue("app_id"), r.PathValue("name")
	mode, device, size, v := normParams(r)
	viewCtx := normViewCtx(r)

	// A template is rendered by Hearth itself; any other widget is resolved
	// to where its page comes from.
	if tr, ok := up.(TemplateRenderer); ok {
		p := TemplateParams{Size: size, Phone: device == "phone", Mode: mode}
		page, isTemplate, err := tr.ResolveTemplate(r.Context(), appID, name, p)
		if err != nil {
			writeErrorPage(w, templateErrorStatus(err), herr.From(err).Code, mode, device, v)
			return
		}
		if isTemplate {
			writeRendered(w, InjectKit(page, kitHref(mode, device, v)))
			return
		}
	}

	var tgt Target
	var err error
	if res, ok := up.(Resolver); ok {
		tgt, err = res.ResolveWidget(r.Context(), appID, name)
	} else {
		tgt.UpstreamURL, err = up.WidgetUpstream(r.Context(), appID, name)
	}
	if err != nil {
		writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
		return
	}
	if tgt.FilePath != "" {
		serveHostedFile(w, tgt, appID, name, mode, device, v, viewCtx)
		return
	}
	if tgt.FS != nil {
		serveEmbedded(w, tgt.FS, tgt.Name, mode, device, v)
		return
	}

	// Query string in the fixed order size, device, mode (plus ctx=preview when
	// requested); only normalised values reach the upstream.
	var q strings.Builder
	if size != "" {
		q.WriteString("size=" + size + "&")
	}
	q.WriteString("device=" + device)
	q.WriteString("&mode=" + string(mode))
	if viewCtx == "preview" {
		q.WriteString("&ctx=preview")
	}
	target := tgt.UpstreamURL + "/hearth/widget/" + url.PathEscape(name) + "?" + q.String()

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target, nil)
	if err != nil {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}
	// Only Accept and Accept-Language pass through; never Cookie or
	// Authorization.
	for _, h := range []string{"Accept", "Accept-Language"} {
		if val := r.Header.Get(h); val != "" {
			req.Header.Set(h, val)
		}
	}
	req.Header.Set("User-Agent", "Hearth/"+version)

	resp, err := client.Do(req)
	if err != nil {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}
	defer resp.Body.Close()
	// 3xx (redirects are not followed) and 5xx are failures (待确认 #9).
	if resp.StatusCode >= 300 && resp.StatusCode < 400 || resp.StatusCode >= 500 {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWidgetBody+1))
	if err != nil {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}
	if len(body) > maxWidgetBody {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}

	contentType := resp.Header.Get("Content-Type")
	if isHTMLContentType(contentType) {
		body = InjectKit(body, kitHref(mode, device, v))
	}
	copyHeader(w.Header(), FilterHeaders(resp.Header))
	if tgt.AllowPopups || viewCtx == "preview" {
		w.Header().Set("Content-Security-Policy", previewSandboxCSP)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(body)
}

// writeErrorPage answers with a minimal themed HTML error page; its
// headers get the same security treatment as a normal response.
func writeErrorPage(w http.ResponseWriter, status int, code string, mode uikit.Mode, device, v string) {
	copyHeader(w.Header(), FilterHeaders(nil))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(ErrorPage(code, string(mode), device, v))
}

// writeRendered answers with a page Hearth rendered itself, under the same
// security headers as a proxied page.
func writeRendered(w http.ResponseWriter, body []byte) {
	copyHeader(w.Header(), FilterHeaders(nil))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// templateErrorStatus is the status of a template that could not be rendered:
// what is not there is not found, anything else is the server's fault.
func templateErrorStatus(err error) int {
	switch herr.From(err).Code {
	case "widget_not_found", "app_not_found":
		return http.StatusNotFound
	}
	return http.StatusInternalServerError
}

func copyHeader(dst, src http.Header) {
	for k, vs := range src {
		dst[k] = append([]string(nil), vs...)
	}
}

// normParams normalises the proxy's query parameters (D14): mode accepts
// light / dark / night (else light), device desktop / phone (else desktop),
// size s / m / l / xl (else dropped), v only digits (else 0).
func normParams(r *http.Request) (mode uikit.Mode, device, size, v string) {
	switch r.URL.Query().Get("mode") {
	case "dark":
		mode = uikit.ModeDark
	case "night":
		mode = uikit.ModeNight
	default:
		mode = uikit.ModeLight
	}
	if r.URL.Query().Get("device") == "phone" {
		device = "phone"
	} else {
		device = "desktop"
	}
	switch s := r.URL.Query().Get("size"); s {
	case "s", "m", "l", "xl":
		size = s
	}
	v = "0"
	if n := r.URL.Query().Get("v"); isDigits(n) {
		v = n
	}
	return mode, device, size, v
}

// normViewCtx accepts "preview" and collapses everything else to "home".
func normViewCtx(r *http.Request) string {
	if r.URL.Query().Get("ctx") == "preview" {
		return "preview"
	}
	return "home"
}

// NewFileHandler serves GET /w/{app_id}/{name}/{path...}: subfiles inside the
// active version directory of a Hearth-hosted page widget. Templates and
// app-hosted widgets return 404, path escapes and symlinks are rejected, and
// only GET and HEAD are allowed.
func NewFileHandler(up Upstream) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode, device, _, v := normParams(r)
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeErrorPage(w, http.StatusMethodNotAllowed, "method_not_allowed", mode, device, v)
			return
		}
		appID, name := r.PathValue("app_id"), r.PathValue("name")
		if tr, ok := up.(TemplateRenderer); ok {
			_, isTemplate, err := tr.ResolveTemplate(r.Context(), appID, name, TemplateParams{Phone: device == "phone", Mode: mode})
			if err != nil || isTemplate {
				writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
				return
			}
		}
		res, ok := up.(Resolver)
		if !ok {
			writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
			return
		}
		tgt, err := res.ResolveWidget(r.Context(), appID, name)
		if err != nil || tgt.FilePath == "" {
			writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
			return
		}
		rootDir := tgt.RootDir
		if rootDir == "" {
			rootDir = filepath.Dir(tgt.FilePath)
		}
		if hasUnsafeEscapedPath(r.URL.EscapedPath()) {
			writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
			return
		}
		rel, ok := cleanSubfilePath(r.PathValue("path"))
		if !ok {
			writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
			return
		}
		fullPath, ok := resolvePackageSubfile(rootDir, rel)
		if !ok {
			writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
			return
		}
		f, err := os.Open(fullPath)
		if err != nil {
			writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
			return
		}
		defer f.Close()
		body, err := io.ReadAll(io.LimitReader(f, maxWidgetBody+1))
		if err != nil || len(body) > maxWidgetBody {
			writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
			return
		}
		ct := subfileContentType(rel)
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		if isHTMLContentType(ct) {
			csp := widgetSandboxCSP
			if tgt.AllowPopups || normViewCtx(r) == "preview" {
				csp = previewSandboxCSP
			}
			h.Set("Content-Security-Policy", csp)
		}
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(body)
		}
	})
}

func hasUnsafeEscapedPath(escaped string) bool {
	lower := strings.ToLower(escaped)
	if strings.Contains(lower, "%5c") || strings.Contains(lower, "%00") {
		return true
	}
	for _, seg := range strings.Split(lower, "/") {
		if seg == ".." || seg == "%2e%2e" || seg == ".%2e" || seg == "%2e." {
			return true
		}
	}
	return false
}

func cleanSubfilePath(raw string) (string, bool) {
	if raw == "" || strings.Contains(raw, "\\") || strings.ContainsRune(raw, 0) {
		return "", false
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", false
		}
	}
	clean := strings.TrimPrefix(path.Clean("/"+raw), "/")
	if clean == "" || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

func resolvePackageSubfile(rootDir, rel string) (string, bool) {
	rootReal, err := filepath.EvalSymlinks(rootDir)
	if err != nil {
		return "", false
	}
	cur := rootDir
	for _, seg := range strings.Split(rel, "/") {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
			return "", false
		}
	}
	fi, err := os.Lstat(cur)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", false
	}
	fileReal, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", false
	}
	relReal, err := filepath.Rel(rootReal, fileReal)
	if err != nil || relReal == "." || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) || filepath.IsAbs(relReal) {
		return "", false
	}
	return cur, true
}

func subfileContentType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".ico":
		return "image/x-icon"
	case ".woff":
		return "font/woff"
	case ".woff2":
		return "font/woff2"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return "text/plain; charset=utf-8"
}

// serveHostedFile serves a Hearth-hosted widget HTML file through the same kit
// injection and strict sandbox response headers as proxied pages, adding a base
// tag so relative asset URLs resolve under /w/{app_id}/{name}/.
func serveHostedFile(w http.ResponseWriter, tgt Target, appID, name string, mode uikit.Mode, device, v, viewCtx string) {
	f, err := os.Open(tgt.FilePath)
	if err != nil {
		writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
		return
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, maxWidgetBody+1))
	if err != nil || len(body) > maxWidgetBody {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}
	ct := mime.TypeByExtension(filepath.Ext(tgt.FilePath))
	if ct == "" {
		ct = "text/html; charset=utf-8"
	}
	if isHTMLContentType(ct) {
		body = InjectKit(body, kitHref(mode, device, v))
		body = injectBase(body, hostedBaseHref(appID, name, tgt.Entry))
	}
	hdr := http.Header{}
	hdr.Set("Content-Type", ct)
	copyHeader(w.Header(), FilterHeaders(hdr))
	if tgt.AllowPopups || viewCtx == "preview" {
		w.Header().Set("Content-Security-Policy", previewSandboxCSP)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

// serveEmbedded serves a page that ships inside the Hearth binary, through
// the same kit injection and sandbox headers as every other page. Nothing
// else is done to it: it is Hearth's own, not a page that came from outside.
func serveEmbedded(w http.ResponseWriter, pageFS fs.FS, name string, mode uikit.Mode, device, v string) {
	body, err := fs.ReadFile(pageFS, name)
	if err != nil {
		writeErrorPage(w, http.StatusNotFound, "widget_not_found", mode, device, v)
		return
	}
	if len(body) > maxWidgetBody {
		writeErrorPage(w, http.StatusBadGateway, "widget_upstream_failed", mode, device, v)
		return
	}
	writeRendered(w, InjectKit(body, kitHref(mode, device, v)))
}

func hostedBaseHref(appID, name, entry string) string {
	base := "/w/" + url.PathEscape(appID) + "/" + url.PathEscape(name) + "/"
	clean := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(entry, "\\", "/")), "/")
	if dir := path.Dir(clean); dir != "" && dir != "." {
		segs := strings.Split(dir, "/")
		for i, s := range segs {
			segs[i] = url.PathEscape(s)
		}
		base += strings.Join(segs, "/") + "/"
	}
	return base
}

func injectBase(body []byte, baseHref string) []byte {
	if baseHref == "" || baseOpenRe.Match(body) {
		return body
	}
	tag := `<base href="` + html.EscapeString(baseHref) + `">`
	return insertIntoHead(body, tag)
}

func insertIntoHead(body []byte, snippet string) []byte {
	loc := headOpenRe.FindIndex(body)
	if loc == nil {
		return append([]byte(snippet), body...)
	}
	out := make([]byte, 0, len(body)+len(snippet))
	out = append(out, body[:loc[1]]...)
	out = append(out, snippet...)
	out = append(out, body[loc[1]:]...)
	return out
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// kitHref is the stylesheet address injected into pages and error pages.
func kitHref(mode uikit.Mode, device, v string) string {
	return "/w/_kit/kit.css?mode=" + string(mode) + "&device=" + device + "&v=" + v
}

// InjectKit inserts the stylesheet link and measurement script right after the
// first <head> open tag (case-insensitive); a document without one gets them at
// the very front.
func InjectKit(body []byte, href string) []byte {
	inject := `<link rel="stylesheet" href="` + href + `"><script src="` + kitJSHref + `"></script>`
	return insertIntoHead(body, inject)
}

// errorPageTemplate is the themed error page returned when widget proxying fails. <mode>,
// <device> and <v> fill the kit address; {code} is replaced by the error code
// text, HTML-escaped.
const errorPageTemplate = `<!doctype html><html><head><link rel="stylesheet" href="/w/_kit/kit.css?mode=<mode>&device=<device>&v=<v>"></head><body><div class="w"><div class="capn">暂时无法显示</div><div class="foot">{code}</div></div></body></html>`

// ErrorPage renders the proxy's HTML error page.
func ErrorPage(code, mode, device, v string) []byte {
	page := strings.ReplaceAll(errorPageTemplate, "<mode>", mode)
	page = strings.ReplaceAll(page, "<device>", device)
	page = strings.ReplaceAll(page, "<v>", v)
	page = strings.ReplaceAll(page, "{code}", html.EscapeString(code))
	return []byte(page)
}

// droppedUpstreamHeaders are stripped so upstream cookies and framing headers never reach the browser.
var droppedUpstreamHeaders = []string{
	"Set-Cookie",
	"Content-Security-Policy",
	"Content-Security-Policy-Report-Only",
	"X-Frame-Options",
	"Strict-Transport-Security",
	"Content-Length",
}

const (
	widgetSandboxCSP  = "sandbox allow-scripts"
	previewSandboxCSP = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation"
)

// FilterHeaders copies the upstream headers minus the dropped ones and adds
// the security set of the widget proxy. The upstream Content-Type survives.
func FilterHeaders(src http.Header) http.Header {
	out := http.Header{}
	for k, vs := range src {
		drop := false
		for _, d := range droppedUpstreamHeaders {
			if strings.EqualFold(k, d) {
				drop = true
				break
			}
		}
		if !drop {
			out[k] = append([]string(nil), vs...)
		}
	}
	out.Set("Content-Security-Policy", widgetSandboxCSP)
	out.Set("X-Content-Type-Options", "nosniff")
	out.Set("Cache-Control", "no-store")
	out.Set("Referrer-Policy", "no-referrer")
	return out
}

func isHTMLContentType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "text/html"
}
