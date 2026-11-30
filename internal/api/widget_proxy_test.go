package api

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// TestKitJSAndHostedSubfileRoutes verifies end-to-end through api.Handler that
// GET /w/_kit/kit.js and GET /w/{app_id}/{name}/{path...} are wired up,
// enforce method/traversal/version isolation, and reject non-hosted widgets.
func TestKitJSAndHostedSubfileRoutes(t *testing.T) {
	env, id := newLintEnv(t)
	base := env.srv.URL
	ctx := context.Background()

	// 1. /w/_kit/kit.js serves the measurement script with expected headers.
	resp, err := http.Get(base + "/w/_kit/kit.js?v=1")
	if err != nil {
		t.Fatal(err)
	}
	jsBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK ||
		resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" ||
		resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("GET /w/_kit/kit.js = %d, headers %v", resp.StatusCode, resp.Header)
	}
	if !strings.Contains(string(jsBody), "hearth:widget-report") {
		t.Fatalf("kit.js missing report marker: %s", jsBody)
	}
	if code, _ := post(t, base+"/w/_kit/kit.js"); code != http.StatusNotFound {
		t.Errorf("POST /w/_kit/kit.js = %d, want 404", code)
	}

	// 2. Install v1 then v2 of a multi-file hosted page widget.
	pkg1 := filepath.Join(t.TempDir(), "v1")
	if err := os.MkdirAll(pkg1, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg1, "index.html"), []byte(`<html><head></head><body>v1</body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg1, "only-v1.css"), []byte(`/* v1 */`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.UI.UpsertWidget(ctx, service.ActorUser, id, service.WidgetUpsertRequest{
		Name: "card", Source: service.WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM}, StaticPath: pkg1,
	}, false); err != nil {
		t.Fatal(err)
	}

	pkg2 := filepath.Join(t.TempDir(), "v2")
	if err := os.MkdirAll(filepath.Join(pkg2, "img"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range map[string]string{
		"index.html": `<!doctype html><html><head><link rel="stylesheet" href="style.css"></head><body><img src="img/a.svg"><script src="app.js"></script></body></html>`,
		"style.css":  `.w{color:var(--t1)}`,
		"app.js":     `window.__ok=1;`,
		"img/a.svg":  `<svg xmlns="http://www.w3.org/2000/svg"></svg>`,
	} {
		if err := os.WriteFile(filepath.Join(pkg2, filepath.FromSlash(rel)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := env.svc.UI.UpsertWidget(ctx, service.ActorUser, id, service.WidgetUpsertRequest{
		Name: "card", Source: service.WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeM}, StaticPath: pkg2,
	}, false); err != nil {
		t.Fatal(err)
	}

	// Also register a template widget on the same app to confirm subfiles 404 for templates.
	if _, err := env.svc.UI.UpsertWidget(ctx, service.ActorUser, id, service.WidgetUpsertRequest{
		Name: "tpl", Source: service.WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS},
		Template: &service.WidgetTemplate{Kind: service.TemplateMetric},
	}, false); err != nil {
		t.Fatal(err)
	}

	// Entry page injects base, kit.css, and kit.js.
	code, entry := get(t, base+"/w/"+id+"/card?size=m&mode=dark&device=desktop&v=2")
	if code != http.StatusOK {
		t.Fatalf("GET entry = %d %s", code, entry)
	}
	for _, want := range []string{
		`<base href="/w/` + id + `/card/">`,
		`<link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=desktop&v=2">`,
		`<script src="/w/_kit/kit.js?v=1"></script>`,
	} {
		if !strings.Contains(string(entry), want) {
			t.Errorf("entry lacks %q:\n%s", want, entry)
		}
	}

	// Active version subfiles succeed with proper headers.
	for _, tc := range []struct {
		sub, ct, want string
	}{
		{"style.css", "text/css; charset=utf-8", ".w{color:var(--t1)}"},
		{"app.js", "text/javascript; charset=utf-8", "window.__ok=1;"},
		{"img/a.svg", "image/svg+xml", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`},
	} {
		r, err := http.Get(base + "/w/" + id + "/card/" + tc.sub)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != tc.ct ||
			r.Header.Get("X-Content-Type-Options") != "nosniff" || string(b) != tc.want {
			t.Errorf("%s: status=%d ct=%q body=%q", tc.sub, r.StatusCode, r.Header.Get("Content-Type"), b)
		}
	}

	// Old version file, traversal, missing file, template subfile, and POST all fail.
	for _, bad := range []string{
		"/w/" + id + "/card/only-v1.css",
		"/w/" + id + "/card/%2e%2e/1/only-v1.css",
		"/w/" + id + "/card/missing.css",
		"/w/" + id + "/tpl/style.css",
	} {
		if code, _ := get(t, base+bad); code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", bad, code)
		}
	}
	if code, _ := post(t, base+"/w/"+id+"/card/style.css"); code != http.StatusNotFound {
		t.Errorf("POST subfile = %d, want 404", code)
	}
}
