package mcpserver

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// previewServer is a server standing in for a page a preview leads to.
func previewServer(t *testing.T, headers map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		_, _ = io.WriteString(w, "<!doctype html><title>page</title>")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// previewOrigin stands for the page the home screen is opened at.
const previewOrigin = "http://192.168.1.20:7700"

// TestMCPPreview: an agent reads an app's preview in app_context, sets it
// with app_set_meta and looks at the page with app_preview_check.
func TestMCPPreview(t *testing.T) {
	cs, st := connectV1(t)
	open := previewServer(t, nil)
	deny := previewServer(t, map[string]string{"X-Frame-Options": "DENY"})
	if err := st.InsertApp(context.Background(), store.App{ID: "plex", HostID: "local", Name: "Plex", Kind: "link", Source: "manual", Owner: "user", Status: "active",
		URL: open.URL + "/web/", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	context := func() map[string]any {
		return structuredOf(t, call(t, cs, "app_context", map[string]any{"app_id": "plex"}))
	}
	previewOf := func(c map[string]any) map[string]any {
		t.Helper()
		p, ok := c["preview"].(map[string]any)
		if !ok {
			t.Fatalf("app_context has no preview: %v", c)
		}
		return p
	}

	// Read: nothing set, and the prompt says it.
	c := context()
	if p := previewOf(c); p["source"] != "default" || p["orientation"] != "auto" || p["shows"] != "card" || p["hosted_pages"] == nil {
		t.Fatalf("preview = %v", p)
	}
	if prompt := c["prompt"].(string); !strings.Contains(prompt, "- 预览: 未设置预览地址，") || !strings.Contains(prompt, "MCP app_preview_check") || !strings.Contains(prompt, "MCP app_set_meta") {
		t.Fatalf("prompt = %s", prompt)
	}

	// Look at the page: a read tool, no agent needed; with nothing set it is
	// the app's own page.
	chk := structuredOf(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "plex"}))
	if chk["source"] != "default" || chk["url"] != open.URL+"/web/" || chk["embeddable"] != true || chk["reason"] != "ok" {
		t.Fatalf("app_preview_check = %v", chk)
	}
	if _, has := chk["fix_hint"]; has {
		t.Fatalf("a page that can be shown carries no fix hint: %v", chk)
	}

	// Set: a page that refuses to be framed is refused with the code and a hint.
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": deny.URL + "/"}), "preview_not_embeddable")
	// The address and the orientation in one call.
	structured(t, call(t, cs, "app_set_meta", map[string]any{
		"agent": "helper", "app_id": "plex", "preview_url": open.URL + "/tv/", "preview_orientation": "landscape",
	}), new(service.WriteResult[service.HomeApp]))
	if p := previewOf(context()); p["source"] != "external" || p["url"] != open.URL+"/tv/" || p["orientation"] != "landscape" || p["shows"] != "page" {
		t.Fatalf("preview after the set = %v", p)
	}
	chk = structuredOf(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "plex"}))
	if chk["source"] != "external" || chk["url"] != open.URL+"/tv/" || chk["embeddable"] != true {
		t.Fatalf("app_preview_check of the set page = %v", chk)
	}

	// An address the server cannot reach is kept, as the settings page keeps
	// it; the check says it was not reached, which is no verdict.
	closed := previewServer(t, nil)
	closed.Close()
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": closed.URL + "/"}), new(service.WriteResult[service.HomeApp]))
	chk = structuredOf(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "plex"}))
	if chk["reason"] != "unreachable" || chk["embeddable"] != false {
		t.Fatalf("an unreachable page = %v", chk)
	}

	// A hosted page: set by its path, and gone it is said to be gone.
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": "/w/other/preview"}), "invalid_url")
	var dry service.WriteResult[service.HomeApp]
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": "/w/plex/preview", "dry_run": true}), &dry)
	if dry.Status != service.StatusDryRun || dry.Plan == nil || !strings.Contains(string(dry.Plan.After), `"preview_url":"/w/plex/preview"`) {
		t.Fatalf("dry run = %+v", dry)
	}
	if p := previewOf(context()); p["source"] != "external" {
		t.Fatalf("the dry run stored the address: %v", p)
	}
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": "/w/plex/preview"}), new(service.WriteResult[service.HomeApp]))
	if p := previewOf(context()); p["source"] != "hosted" || p["widget"] != "preview" || p["missing"] != true {
		t.Fatalf("a hosted page that is gone = %v", p)
	}
	chk = structuredOf(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "plex"}))
	if chk["source"] != "hosted" || chk["reason"] != "missing" || !strings.Contains(chk["fix_hint"].(string), "widget_set") {
		t.Fatalf("app_preview_check of a hosted page that is gone = %v", chk)
	}

	// A page that names hosts in frame-ancestors: refused for want of the home
	// screen's address (the hint says so), kept with preview_from.
	listed := previewServer(t, map[string]string{"Content-Security-Policy": "frame-ancestors " + previewOrigin})
	res := call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": listed.URL + "/"})
	wantToolErr(t, res, "preview_not_embeddable")
	if e := text(t, res); !strings.Contains(e, "preview_from") {
		t.Fatalf("the refusal does not say how to pass the origin: %s", e)
	}
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": listed.URL + "/", "preview_from": []string{previewOrigin}}), new(service.WriteResult[service.HomeApp]))
	if p := previewOf(context()); p["source"] != "external" || p["url"] != listed.URL+"/" {
		t.Fatalf("preview asked from %s = %v", previewOrigin, p)
	}

	// Clearing puts the default preview back.
	structured(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_url": ""}), new(service.WriteResult[service.HomeApp]))
	if p := previewOf(context()); p["source"] != "default" || p["shows"] != "card" {
		t.Fatalf("preview after the clear = %v", p)
	}

	// What is refused, by code; an unknown app on both tools.
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "plex", "preview_orientation": "square"}), "invalid_orientation")
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"app_id": "plex", "preview_url": open.URL + "/"}), "agent_required")
	wantToolErr(t, call(t, cs, "app_set_meta", map[string]any{"agent": "helper", "app_id": "no-such-app", "preview_url": open.URL + "/"}), "app_not_found")
	wantToolErr(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "no-such-app"}), "app_not_found")
}

// TestMCPPreviewCheckFrom: a page whose frame-ancestors names hosts admits
// the preview only when asked from one of them.
func TestMCPPreviewCheckFrom(t *testing.T) {
	cs, st := connectV1(t)
	origin := previewOrigin
	listed := previewServer(t, map[string]string{"Content-Security-Policy": "frame-ancestors " + origin})
	if err := st.InsertApp(context.Background(), store.App{ID: "listed", HostID: "local", Name: "Listed", Kind: "link", Source: "manual", Owner: "user", Status: "active",
		URL: listed.URL, PreviewURL: listed.URL + "/", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	chk := structuredOf(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "listed"}))
	if chk["reason"] != "frame_ancestors" || chk["embeddable"] != false || !strings.Contains(chk["fix_hint"].(string), "as_preview") {
		t.Fatalf("asked from nowhere = %v", chk)
	}
	chk = structuredOf(t, call(t, cs, "app_preview_check", map[string]any{"app_id": "listed", "from": []string{origin}}))
	if chk["reason"] != "ok" || chk["embeddable"] != true {
		t.Fatalf("asked from %s = %v", origin, chk)
	}
	// The tool's schema says what from is for.
	tools, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name == "app_preview_check" {
			raw, _ := json.Marshal(tl.InputSchema)
			if !strings.Contains(string(raw), `"from"`) || !strings.Contains(tl.Description, "Read-only.") || !strings.Contains(tl.Description, "app_set_meta preview_url") {
				t.Fatalf("app_preview_check = %s\n%s", raw, tl.Description)
			}
		}
	}
}
