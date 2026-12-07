package discover

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/version"
)

// probeBodyLimit caps how many bytes of a page the probe reads (64 KiB).
const probeBodyLimit = 64 << 10

// probeRedirects is how many redirects the probe follows at most.
const probeRedirects = 2

// Probe fetches rawURL and reports whether it answers with a web page. It
// sends Accept: text/html and User-Agent Hearth-Discovery/<version>, follows
// at most 2 redirects and only redirects that stay on the original host;
// anything else stops at the 3xx. The body read is capped at 64 KiB. A client
// without a transport of its own sends nothing to the proxy environment.
func (s System) Probe(ctx context.Context, rawURL string) (Probe, error) {
	base := s.Client
	if base == nil {
		base = &http.Client{Timeout: 2 * time.Second}
	}
	client := *base
	if client.Transport == nil {
		client.Transport = probeTransport
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > probeRedirects {
			return http.ErrUseLastResponse
		}
		if req.URL.Hostname() != via[0].URL.Hostname() {
			return http.ErrUseLastResponse
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return Probe{}, err
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", "Hearth-Discovery/"+version.Version)
	resp, err := client.Do(req)
	if err != nil {
		return Probe{}, err
	}
	defer resp.Body.Close()
	head := make([]byte, probeBodyLimit)
	n, rerr := io.ReadFull(resp.Body, head)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return Probe{}, fmt.Errorf("discover: probe %s: read body: %w", rawURL, rerr)
	}
	head = head[:n]
	p := Probe{HTML: IsHTML(resp.Header.Get("Content-Type"), head), Status: resp.StatusCode}
	if p.HTML {
		p.Title = ParseTitle(string(head))
	}
	if resp.Header.Get("X-Plex-Protocol") != "" {
		p.Hint = "plex"
	} else if isCockpitProbe(resp.Header, head) {
		p.Hint = "cockpit"
	}
	return p, nil
}

func isCockpitProbe(h http.Header, head []byte) bool {
	for _, c := range h.Values("Set-Cookie") {
		if hasFoldPrefix([]byte(strings.TrimSpace(c)), "cockpit=") {
			return true
		}
	}
	return bytes.Contains(head, []byte("cockpit/static/login.js")) ||
		bytes.Contains(head, []byte(`"is_cockpit_client"`))
}

// IsHTML decides whether an answer looks like a web page:
// a Content-Type containing text/html, or a body that (ignoring leading
// whitespace) starts with <!doctype html or <html, case-insensitively.
func IsHTML(contentType string, head []byte) bool {
	if strings.Contains(strings.ToLower(contentType), "text/html") {
		return true
	}
	b := bytes.TrimLeft(head, " \t\r\n\v\f")
	return hasFoldPrefix(b, "<!doctype html") || hasFoldPrefix(b, "<html")
}

func hasFoldPrefix(b []byte, s string) bool {
	return len(b) >= len(s) && strings.EqualFold(string(b[:len(s)]), s)
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// statusTitleRe matches a word that is a 4xx / 5xx status code. A title that
// opens with one is the stock page of nginx, Apache or IIS ("404 Not Found",
// "503 Service Temporarily Unavailable", "403 - Forbidden").
var statusTitleRe = regexp.MustCompile(`^(4[0-9]{2}|5[0-9]{2})$`)

// genericTitles are status-page titles spelled out without the code. They
// name the HTTP status, not the service behind the port.
var genericTitles = map[string]bool{
	"not found": true, "page not found": true, "file not found": true,
	"unauthorized": true, "authorization required": true, "authentication required": true,
	"forbidden": true, "access denied": true, "access is denied": true,
	"bad request": true, "invalid request": true,
	"error": true, "server error": true, "internal server error": true,
	"service unavailable": true, "service temporarily unavailable": true,
	"bad gateway": true, "gateway timeout": true, "request timeout": true,
	"too many requests": true, "method not allowed": true,
}

// genericTitle reports whether a page title is the stock text of an HTTP
// status page rather than the name of the service.
func genericTitle(t string) bool {
	words := strings.Fields(strings.ToLower(strings.Trim(t, " \t-–—|:·.")))
	if len(words) == 0 {
		return true // separators only: there is no name here either
	}
	if statusTitleRe.MatchString(words[0]) {
		return true
	}
	return genericTitles[strings.Join(words, " ")]
}

var placeholderTitles = map[string]bool{
	"loading": true, "login": true, "log in": true, "sign in": true, "signin": true,
	"index": true, "index of": true, "index of /": true, "home": true, "welcome": true,
	"dashboard": true, "untitled": true, "document": true, "app": true, "web": true,
	"admin": true, "react app": true, "vite app": true, "vue app": true, "next.js": true,
	"登录": true, "加载中": true, "首页": true, "主页": true,
}

// IsUsableTitle reports whether t is a meaningful service title rather than an
// empty string, HTTP status text, or generic loading/login/SPA placeholder.
func IsUsableTitle(t string) bool {
	norm := strings.Join(strings.Fields(strings.ToLower(strings.Trim(t, " \t-–—|:·."))), " ")
	if norm == "" || genericTitle(t) {
		return false
	}
	return !placeholderTitles[norm]
}

// ParseTitle extracts the <title> text: HTML-unescaped, whitespace collapsed,
// at most 40 runes. The stock title of a status page ("404 Not Found",
// "Unauthorized") comes back empty: it says nothing about the service.
func ParseTitle(doc string) string {
	m := titleRe.FindStringSubmatch(doc)
	if m == nil {
		return ""
	}
	t := strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
	if genericTitle(t) {
		return ""
	}
	r := []rune(t)
	if len(r) > 40 {
		r = r[:40]
	}
	return string(r)
}
