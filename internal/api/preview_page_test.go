package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

// wantOnlyPreview fails unless app has the one declaration, the preview page,
// with an empty list of sizes — and unless raw, the JSON it came in, carries
// a null for any declaration's sizes.
func wantOnlyPreview(t *testing.T, what string, app service.HomeApp, raw string) {
	t.Helper()
	if len(app.Widgets) != 1 || app.Widgets[0].Name != "preview" || app.Widgets[0].Sizes == nil || len(app.Widgets[0].Sizes) != 0 {
		t.Errorf("%s: widgets = %+v, want only preview, with an empty list of sizes", what, app.Widgets)
	}
	if strings.Contains(raw, `"sizes":null`) {
		t.Errorf("%s: a declaration's sizes are null on the wire: %s", what, raw)
	}
}

// TestPreviewPageWithoutSizes: a preview page registered over REST with
// as_preview and no sizes at all — the write that blanked the home screen on
// 2026-11-28 — is applied, goes out with an empty list of sizes on every
// route that carries the declaration, and is served where the preview popup
// loads it from.
func TestPreviewPageWithoutSizes(t *testing.T) {
	env := newV1Env(t)
	app, err := env.svc.Apps.AddLink(context.Background(), service.ActorUser, service.NewLinkApp{
		Name: "Photos", URL: "http://192.168.1.10:2283/",
	})
	if err != nil {
		t.Fatal(err)
	}
	id, base := app.ID, env.srv.URL
	at := "/api/apps/" + id

	code, body := do(t, http.MethodPut, base+at+"/widgets/preview",
		`{"source":"page","refresh":300,"html":"<!doctype html><html><body><p>Photos preview</p></body></html>","as_preview":true}`)
	if code != 200 {
		t.Fatalf("put widget: %d %s", code, body)
	}
	var res struct {
		Status     string          `json:"status"`
		PreviewURL string          `json:"preview_url"`
		Result     service.HomeApp `json:"result"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("answer = %s (%v)", body, err)
	}
	if res.Status != "applied" || res.Result.PreviewURL != "/w/"+id+"/preview" {
		t.Fatalf("answer = status %q, preview address %q; want applied and /w/%s/preview", res.Status, res.Result.PreviewURL, id)
	}
	wantOnlyPreview(t, "PUT /api/apps/"+id+"/widgets/preview", res.Result, string(body))

	// What is kept, which every later read starts from.
	row, err := env.st.GetApp(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(row.Widgets, "null") || !strings.Contains(row.Widgets, `"sizes":[]`) {
		t.Fatalf("stored widgets = %s, want the sizes as an empty list", row.Widgets)
	}

	// The home screen's list.
	code, body = get(t, base+"/api/ui/apps")
	if code != 200 {
		t.Fatalf("apps: %d %s", code, body)
	}
	var apps []service.HomeApp
	if err := json.Unmarshal(body, &apps); err != nil {
		t.Fatalf("apps = %s (%v)", body, err)
	}
	for _, a := range apps {
		if a.ID == id {
			wantOnlyPreview(t, "GET /api/ui/apps", a, string(body))
		}
	}

	// The app page's context.
	code, body = get(t, base+at+"/context")
	if code != 200 {
		t.Fatalf("context: %d %s", code, body)
	}
	var ctx service.AppContext
	if err := json.Unmarshal(body, &ctx); err != nil {
		t.Fatalf("context = %s (%v)", body, err)
	}
	wantOnlyPreview(t, "GET "+at+"/context", ctx.App, string(body))

	// The page's check.
	code, body = get(t, base+at+"/widgets/preview/check")
	if code != 200 {
		t.Fatalf("check: %d %s", code, body)
	}
	var check service.WidgetCheck
	if err := json.Unmarshal(body, &check); err != nil {
		t.Fatalf("check = %s (%v)", body, err)
	}
	if check.Lint == nil || check.Lint.Sizes == nil || check.Sizes == nil || check.Reports == nil || strings.Contains(string(body), `"sizes":null`) {
		t.Fatalf("check = %s, want the lint's sizes, the sizes and the reports as lists", body)
	}

	// The page itself, where the preview popup loads it from.
	code, body = get(t, base+"/w/"+id+"/preview")
	if code != 200 || !strings.Contains(string(body), "Photos preview") {
		t.Fatalf("GET /w/%s/preview: %d %s", id, code, body)
	}
}

// TestWriteAnswersCarryThePlanOnADryRunOnly: a dry run answers with the
// change it would record — every field the write would store, the
// integrations with their key_hint among them, and never a key — while a
// write answers as before.
func TestWriteAnswersCarryThePlanOnADryRunOnly(t *testing.T) {
	env := newV1Env(t)
	app, err := env.svc.Apps.AddLink(context.Background(), service.ActorUser, service.NewLinkApp{
		Name: "Photos", URL: "http://192.168.1.10:2283/",
	})
	if err != nil {
		t.Fatal(err)
	}
	at := env.srv.URL + "/api/apps/" + app.ID

	code, body := do(t, http.MethodPut, at+"/meta",
		`{"description":"相册","integrations":[{"name":"photos-api","url":"http://192.168.1.10:2283/api","auth_kind":"bearer","key":"s3cret-value"}],"dry_run":true}`)
	var dry struct {
		Status string             `json:"status"`
		Plan   *service.WritePlan `json:"plan"`
		Result service.HomeApp    `json:"result"`
	}
	if code != 200 || json.Unmarshal(body, &dry) != nil || dry.Status != "dry_run" {
		t.Fatalf("dry run: %d %s", code, body)
	}
	if dry.Plan == nil || dry.Plan.Kind != "app" || dry.Plan.Target != "app:"+app.ID || dry.Plan.NoChange || len(dry.Plan.After) == 0 || len(dry.Plan.Before) == 0 {
		t.Fatalf("plan = %+v", dry.Plan)
	}
	if !strings.Contains(string(dry.Plan.After), `"description":"相册"`) || !strings.Contains(string(dry.Plan.After), `"integrations":[{"name":"photos-api","url":"http://192.168.1.10:2283/api","auth_kind":"bearer","key_hint":"s3…alue (12)"}`) {
		t.Fatalf("plan.after = %s", dry.Plan.After)
	}
	if strings.Contains(string(body), "s3cret-value") || strings.Contains(string(body), `"change_id"`) {
		t.Fatalf("the dry run carries a secret or a change id: %s", body)
	}
	// Nothing was stored.
	if meta, _ := env.st.Reads().AppMeta(context.Background(), app.ID); meta.Description != "" || meta.Integrations != "" && meta.Integrations != "[]" {
		t.Fatalf("the dry run stored the meta: %+v", meta)
	}

	code, body = do(t, http.MethodPut, at+"/meta", `{"description":"相册"}`)
	if code != 200 || !strings.Contains(string(body), `"status":"applied"`) || strings.Contains(string(body), `"plan"`) {
		t.Fatalf("the write: %d %s", code, body)
	}
}
