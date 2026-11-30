package api

import (
	"net/http"
	"strings"
)

// appIcon serves an app's icon image. The headers make an SVG safe to open
// directly: it cannot run scripts, and the browser must not sniff another type.
func (h *handler) appIcon(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.UI.IconFile(r.Context(), r.PathValue("id"), r.URL.Query().Get("variant"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	hd := w.Header()
	hd.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "no-cache")
	if f.ETag != "" {
		etag := `"` + strings.Trim(f.ETag, `"`) + `"`
		hd.Set("ETag", etag)
		if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	ct := f.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	hd.Set("Content-Type", ct)
	_, _ = w.Write(f.Data)
}
