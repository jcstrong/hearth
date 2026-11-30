package api

import (
	"io/fs"
	"net/http"

	"github.com/jcstrong/hearth/internal/herr"
)

// builtinPageCSP is the policy of an official app's full page. The page is
// of Hearth's own origin and reads its data from it, so scripts, styles and
// requests stay on 'self'; the page's own inline script and style run; and
// nothing is loaded from anywhere else. A frame of the same origin may show
// it; no other page may.
const builtinPageCSP = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; " +
	"script-src 'self' 'unsafe-inline'; connect-src 'self'; frame-ancestors 'self'; base-uri 'self'; form-action 'self'"

// registerBuiltin adds the routes of the official apps: the data endpoint
// each one has and its full page. Both are more specific than the front
// end's fallback, which is registered after them. The catch keeps every
// other /apps/ path — another method, another file — away from the front end.
func (h *handler) registerBuiltin(mux *http.ServeMux) {
	mux.HandleFunc("GET /apps/{id}/api/metrics", h.builtinMetrics)
	mux.HandleFunc("GET /apps/{id}/", h.builtinPage)
	mux.HandleFunc("/apps/", h.notFound)
}

// builtinMetrics answers GET /apps/{id}/api/metrics with the part of the
// machine the official app id shows. A card of an official app is a sandboxed
// page, which is of no origin, so its request is a cross-origin one: the
// answer has to be readable from anywhere, an error included. Nothing in it
// is secret, and it is never cached.
func (h *handler) builtinMetrics(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("Access-Control-Allow-Origin", "*")
	hd.Set("Cache-Control", "no-store")
	out, err := h.svc.UI.Metrics(r.Context(), r.PathValue("id"))
	if err != nil {
		he := herr.From(err)
		switch he.Code {
		case "metrics_unsupported", "metrics_unavailable":
			// The machine, not a fault: a page asks every few seconds, and on
			// a machine that is not Linux every one of them would be logged.
			writeJSON(w, statusFor(he), map[string]any{"error": he})
		default:
			h.writeError(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// builtinPage answers GET /apps/{id}/ with the full page of an official app,
// as the binary ships it. The route's pattern also covers what lies under
// the page's address; only the address itself is the page, so the rest is
// not found rather than the page under another name.
func (h *handler) builtinPage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if r.URL.Path != "/apps/"+id+"/" {
		h.notFound(w, r)
		return
	}
	pageFS, name, ok := h.svc.UI.BuiltinPage(id)
	if !ok {
		h.notFound(w, r)
		return
	}
	body, err := fs.ReadFile(pageFS, name)
	if err != nil {
		h.writeError(w, herr.Wrap(err, "internal", "the full page of "+id+" could not be read", "re-run with --log-level debug and report the issue"))
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Cache-Control", "no-cache")
	hd.Set("Content-Security-Policy", builtinPageCSP)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	_, _ = w.Write(body)
}
