package api

import (
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
)

// guard is the minimal CSRF / Origin baseline in front of the whole router.
// Hearth has no login, so a write is trusted by where it comes from: a page
// on another origin cannot make the browser send the headers a same-origin
// request carries.
//
//  1. A write (POST, PUT, PATCH, DELETE) passes when the browser reports the
//     request as same-origin or as not made from a page at all
//     (Sec-Fetch-Site). Where that header is absent, Origin has to name the
//     host the request was sent to. With neither header the caller is curl or
//     a CLI, which has no browser to be protected from. Anything else is 403.
//  2. A write that carries a body has to send it as JSON: the front end only
//     ever does, while a cross-site HTML form can only produce form or plain
//     text bodies. Anything else is 415.
//
// /bark/*, POST /api/notify with a Bearer key and POST /api/apps/{id}/widgets/refresh
// with a Bearer key are exempt from both: they are authenticated by the key,
// and scripts on pages Hearth hosts for other origins have to be able to
// call them. They get a permissive CORS answer instead.
//
// Deliberately not here: an allow-list of Host values (DNS rebinding).
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if keyed(r) {
			allowCrossOrigin(w.Header())
			if isPreflight(r) {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			next.ServeHTTP(w, r)
			return
		}
		if err := originAllowed(r); err != nil {
			guardError(w, err)
			return
		}
		if err := bodyAllowed(r); err != nil {
			guardError(w, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// keyed reports whether the request authenticates itself with a notify key
// and so does not depend on where it was sent from. The preflight in front
// of such a request carries no key itself; it only asks what would be allowed.
func keyed(r *http.Request) bool {
	p := r.URL.Path
	if p == "/bark" || strings.HasPrefix(p, "/bark/") {
		return true
	}
	if p == "/api/notify" || isWidgetRefreshPath(p) {
		return isPreflight(r) || (r.Method == http.MethodPost && bearer(r) != "")
	}
	return false
}

func isWidgetRefreshPath(p string) bool {
	if !strings.HasPrefix(p, "/api/apps/") || !strings.HasSuffix(p, "/widgets/refresh") {
		return false
	}
	mid := strings.TrimSuffix(strings.TrimPrefix(p, "/api/apps/"), "/widgets/refresh")
	return mid != "" && !strings.Contains(mid, "/")
}

func isPreflight(r *http.Request) bool {
	return r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != ""
}

// allowCrossOrigin lets a script on any origin call the keyed routes. The
// headers are what a JSON POST with a Bearer key needs to pass a preflight.
func allowCrossOrigin(h http.Header) {
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	h.Set("Access-Control-Max-Age", "86400")
}

func forbiddenOrigin() *herr.Error {
	return herr.New("forbidden_origin", "requests from another origin may not write here",
		"send the request from the Hearth page itself, or without browser headers (curl or a CLI)")
}

func unsupportedBody() *herr.Error {
	return herr.New("unsupported_media_type", "a write request with a body must send application/json",
		`send "Content-Type: application/json"`)
}

// originAllowed implements rule 1. Sec-Fetch-Site decides whenever it is
// present: the browser sets it and a page script cannot, which matters when a
// proxy in front of Hearth rewrites Host.
func originAllowed(r *http.Request) *herr.Error {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		switch strings.ToLower(site) {
		case "same-origin", "none":
			return nil
		}
		return forbiddenOrigin()
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return nil
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || !strings.EqualFold(u.Host, requestHost(r)) {
		return forbiddenOrigin()
	}
	return nil
}

// requestHost is the host:port the client addressed, behind a proxy included.
func requestHost(r *http.Request) string {
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		return strings.TrimSpace(strings.Split(fwd, ",")[0])
	}
	return r.Host
}

// bodyAllowed implements rule 2.
func bodyAllowed(r *http.Request) *herr.Error {
	if r.ContentLength == 0 {
		return nil
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return unsupportedBody()
	}
	mt = strings.ToLower(mt)
	if mt == "application/json" || strings.HasSuffix(mt, "+json") {
		return nil
	}
	return unsupportedBody()
}

func guardError(w http.ResponseWriter, err *herr.Error) {
	writeJSON(w, statusFor(err), map[string]any{"error": err})
}
