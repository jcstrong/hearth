package static

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// staticHandler serves one installed version of a static app.
type staticHandler struct {
	dir   string
	entry string
}

// Handler serves GET and HEAD from dir: "/" resolves to
// entry, "/hearth/widget/<name>" to hearth/widget/<name>.html, directories to
// their index.html. Only GET and HEAD are accepted, nothing outside dir is
// ever read and symbolic links are refused.
func Handler(dir, entry string) http.Handler {
	return newHandler(dir, entry)
}

func newHandler(dir, entry string) *staticHandler {
	return &staticHandler{dir: dir, entry: entry}
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	h.serve(w, r, h.resolve(r.URL.Path))
}

// resolve maps a URL path to a package-relative name. The path is cleaned in
// its rooted form, so ".." can never survive into the result.
func (h *staticHandler) resolve(urlPath string) string {
	name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(urlPath, "\\", "/")), "/")
	if rest, ok := strings.CutPrefix(name, "hearth/widget/"); ok && rest != "" && !strings.Contains(rest, "/") {
		return "hearth/widget/" + rest + ".html"
	}
	if name == "" {
		return h.entry
	}
	return name
}

func (h *staticHandler) serve(w http.ResponseWriter, r *http.Request, name string) {
	full, name, ok := h.file(name)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	f, err := os.Open(full)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ctype)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, f)
	}
}

// file resolves a package-relative name to a real file, following the
// "/" → entry and directory → index.html rules; it returns the final path and
// package-relative name, and ok is false when the name does not resolve to a
// regular file.
func (h *staticHandler) file(name string) (full, finalName string, ok bool) {
	if name == "" {
		name = h.entry
	}
	full = filepath.Join(h.dir, filepath.FromSlash(name))
	fi, err := os.Lstat(full)
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 {
		return "", "", false
	}
	if fi.IsDir() {
		name = path.Join(name, "index.html")
		full = filepath.Join(h.dir, filepath.FromSlash(name))
		fi, err = os.Lstat(full)
	}
	if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return "", "", false
	}
	return full, name, true
}
