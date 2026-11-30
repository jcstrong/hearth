package icons

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Fetch limits (batch plan B8): http(s) only, one file at most 512 KB, a 3 s
// timeout, at most 2 redirects, and the bytes must sniff as a supported image
// kind (png, jpeg, webp, gif, ico, svg).
const (
	maxIconBytes = 512 << 10
	fetchTimeout = 3 * time.Second
	maxRedirects = 2
	textLimit    = 256 << 10
)

var (
	errTooManyRedirects = errors.New("stopped after too many redirects")
	errLeavesLoopback   = errors.New("redirect leaves 127.0.0.1")
)

// kindInfo maps a sniffed kind to its file extension and content type.
var kindInfo = map[string]struct {
	ext   string
	ctype string
}{
	"png":  {"png", "image/png"},
	"jpeg": {"jpg", "image/jpeg"},
	"webp": {"webp", "image/webp"},
	"gif":  {"gif", "image/gif"},
	"ico":  {"ico", "image/x-icon"},
	"svg":  {"svg", "image/svg+xml"},
}

// fetchedImage is a downloaded icon plus its sniffed kind.
type fetchedImage struct {
	data []byte
	kind string
}

// sniffKind reports which supported image kind the bytes are, going by
// content and not by any header the server sent.
func sniffKind(b []byte) (string, bool) {
	switch {
	case len(b) >= 8 && string(b[:8]) == "\x89PNG\r\n\x1a\n":
		return "png", true
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "jpeg", true
	case len(b) >= 6 && (string(b[:6]) == "GIF87a" || string(b[:6]) == "GIF89a"):
		return "gif", true
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp", true
	case len(b) >= 4 && b[0] == 0 && b[1] == 0 && (b[2] == 1 || b[2] == 2) && b[3] == 0:
		return "ico", true
	}
	t := bytes.TrimLeft(b, " \t\r\n\xef\xbb\xbf")
	if len(t) > 0 && t[0] == '<' {
		head := t
		if len(head) > 2048 {
			head = head[:2048]
		}
		if bytes.HasPrefix(head, []byte("<svg")) ||
			(bytes.HasPrefix(head, []byte("<?xml")) && bytes.Contains(head, []byte("<svg"))) {
			return "svg", true
		}
	}
	return "", false
}

// loopbackHost reports whether the URL points at the machine itself.
func loopbackHost(u *url.URL) bool {
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// parseHTTPURL returns the parsed URL when ref is an absolute http(s) URL.
func parseHTTPURL(ref string) (*url.URL, bool) {
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" {
		return nil, false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, false
	}
	return u, true
}

// getRaw downloads at most limit bytes. localOnly additionally requires the
// URL and every redirect hop to stay on http://127.0.0.1 (batch plan red
// line: only icon_def and app.icon may point at external hosts).
func (r *Resolver) getRaw(ctx context.Context, rawURL string, timeout time.Duration, localOnly bool, limit int64) ([]byte, error) {
	u, ok := parseHTTPURL(rawURL)
	if !ok {
		return nil, fmt.Errorf("%q is not an http(s) URL", shortRef(rawURL))
	}
	if localOnly && (u.Scheme != "http" || !loopbackHost(u)) {
		return nil, errors.New("only http://127.0.0.1 URLs are followed")
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "hearth-icon-fetch")
	client := r.client
	if localOnly {
		client = &http.Client{
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) > maxRedirects {
					return errTooManyRedirects
				}
				if req.URL.Scheme != "http" || !loopbackHost(req.URL) {
					return errLeavesLoopback
				}
				return nil
			},
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("larger than %d bytes", limit)
	}
	return b, nil
}

// fetch downloads an icon and sniffs it. External URLs are only reachable
// here for icon_def / app.icon references (see applyRef / serveRef).
func (r *Resolver) fetch(ctx context.Context, rawURL string, timeout time.Duration) (fetchedImage, error) {
	b, err := r.getRaw(ctx, rawURL, timeout, false, maxIconBytes)
	if err != nil {
		return fetchedImage{}, err
	}
	kind, ok := sniffKind(b)
	if !ok {
		return fetchedImage{}, fmt.Errorf("%s is not a PNG/JPEG/WebP/GIF/ICO/SVG image", shortRef(rawURL))
	}
	return fetchedImage{data: b, kind: kind}, nil
}

// fetchText downloads a small text document (an app's home page HTML or its
// manifest), from the app's own loopback server only.
func (r *Resolver) fetchText(ctx context.Context, rawURL string, timeout time.Duration) (string, bool) {
	b, err := r.getRaw(ctx, rawURL, timeout, true, textLimit)
	if err != nil {
		return "", false
	}
	return string(b), true
}

// decodeDataURI turns a data:image/...;base64,… reference into bytes.
func decodeDataURI(ref string) ([]byte, error) {
	comma := strings.Index(ref, ",")
	if comma < 0 || !strings.HasPrefix(ref, "data:") {
		return nil, errors.New("malformed data URI")
	}
	meta, payload := ref[:comma], ref[comma+1:]
	if strings.HasSuffix(meta, ";base64") || strings.Contains(meta, ";base64;") {
		return base64.StdEncoding.DecodeString(payload)
	}
	s, err := url.PathUnescape(payload)
	if err != nil {
		return nil, err
	}
	return []byte(s), nil
}

// shortRef keeps URLs short in error strings that may end up in logs.
func shortRef(ref string) string {
	if len(ref) <= 60 {
		return ref
	}
	return ref[:60] + "…"
}
