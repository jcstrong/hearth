package api

import (
	"net/http"
	"strings"
	"testing"
)

// A preview address whose page refuses to be framed is refused by the meta
// write, a dry run as well: 400, preview_not_embeddable, and the app keeps
// no preview address. The page that asks is where the preview would be
// shown, so a page that lists it in a frame-ancestors list of its own lets
// the address in.
func TestMetaRefusesPreviewPageThatRefusesFraming(t *testing.T) {
	env, id := newEmbedEnv(t)
	base := env.srv.URL
	page := framedPage(t, map[string]string{"X-Frame-Options": "sameorigin"})
	meta := base + "/api/apps/" + id + "/meta"

	for _, dry := range []string{`"dry_run":false`, `"dry_run":true`} {
		code, body := do(t, http.MethodPut, meta, `{"preview_url":"`+page.URL+`/",`+dry+`}`)
		if code != http.StatusBadRequest {
			t.Fatalf("%s: the meta write answered %d %s", dry, code, body)
		}
		if !strings.Contains(string(body), `"preview_not_embeddable"`) || !strings.Contains(string(body), page.URL) {
			t.Fatalf("%s: answer = %s, want preview_not_embeddable naming the page", dry, body)
		}
	}

	// Nothing was kept: the address is left out while it is empty.
	code, body := get(t, base+"/api/ui/apps")
	if code != 200 {
		t.Fatalf("ui apps: %d %s", code, body)
	}
	if strings.Contains(string(body), `"preview_url"`) {
		t.Fatalf("the refused address was kept: %s", body)
	}

	// A page that lists where Hearth is served admits the address.
	listed := framedPage(t, map[string]string{"Content-Security-Policy": "frame-ancestors " + base})
	code, body = do(t, http.MethodPut, meta, `{"preview_url":"`+listed.URL+`/"}`)
	if code != 200 || !strings.Contains(string(body), `"status":"applied"`) || !strings.Contains(string(body), listed.URL+"/") {
		t.Fatalf("a page that lists the asking page: %d %s", code, body)
	}
}
