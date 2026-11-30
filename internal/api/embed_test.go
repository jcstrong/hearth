package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

const embedRules = "embed.rules.json"

// framedPage is a server standing in for the page a widget frames.
func framedPage(t *testing.T, headers map[string]string) *httptest.Server {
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

// newEmbedEnv is a V1 environment with one link app whose widget "now"
// frames a page of the app, with a tailnet address of its own and a default
// crop from before crops were drawn per size. It returns the environment and
// the app id.
func newEmbedEnv(t *testing.T) (*v1Env, string) {
	t.Helper()
	env := newV1Env(t)
	app, err := env.svc.Apps.AddLink(context.Background(), service.ActorUser, service.NewLinkApp{
		Name: "Weather", URL: "https://box.tailnet-name.ts.net:8080/",
	})
	if err != nil {
		t.Fatal(err)
	}
	code, body := do(t, http.MethodPut, env.srv.URL+"/api/apps/"+app.ID+"/widgets/now",
		`{"source":"embed","sizes":["m","l"],"refresh":21600,"embed":{"url":"https://box.tailnet-name.ts.net:8080/weather/now/",
		"remote_url":"https://box.tailnet-name.ts.net:8443/weather/now/","crop":`+cropDefault+`}}`)
	if code != 200 {
		t.Fatalf("put widget: %d %s", code, body)
	}
	return env, app.ID
}

// pointWidget makes the app's widget frame url.
func pointWidget(t *testing.T, base, id, url string) {
	t.Helper()
	code, body := do(t, http.MethodPut, base+"/api/apps/"+id+"/widgets/now",
		`{"source":"embed","sizes":["m","l"],"refresh":21600,"embed":{"url":"`+url+`"}}`)
	if code != 200 {
		t.Fatalf("put widget: %d %s", code, body)
	}
}

const (
	cropM       = `{"ref_width":390,"ref_height":844,"x":20,"y":300,"w":350,"h":139.5}`
	cropL       = `{"ref_width":820,"ref_height":1180,"x":40,"y":80,"w":740,"h":740}`
	cropDefault = `{"ref_width":1280,"ref_height":800,"x":0,"y":80,"w":1280,"h":620}`
)

// jsonCrop decodes a crop the way the wire carries it.
func jsonCrop(raw string) service.WidgetCrop {
	var c service.WidgetCrop
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		panic(err)
	}
	return c
}

func TestWidgetCropRoute(t *testing.T) {
	env, id := newEmbedEnv(t)
	base := env.srv.URL
	widget := base + "/api/apps/" + id + "/widgets/now"

	// The app's preview settings go through the meta write and come back on
	// the HomeApp, where the contract now lists them as optional.
	code, body := do(t, http.MethodPut, base+"/api/apps/"+id+"/meta",
		`{"preview_url":"https://box.tailnet-name.ts.net:8080/weather/mobile/","preview_orientation":"portrait","dry_run":false}`)
	if code != 200 {
		t.Fatalf("meta: %d %s", code, body)
	}
	checkShape(t, "write_result.home_app.json", body)

	// Write a crop for m, then one for l: the answer is the HomeApp.
	code, body = do(t, http.MethodPut, widget+"/crop", `{"size":"m","crop":`+cropM+`,"dry_run":false}`)
	if code != 200 {
		t.Fatalf("put crop: %d %s", code, body)
	}
	var res service.WriteResult[service.HomeApp]
	if err := json.Unmarshal(body, &res); err != nil || res.Status != "applied" || res.ChangeID == "" {
		t.Fatalf("crop answer = %s (%v)", body, err)
	}
	if e := res.Result.Widgets[0].Embed; e.Crops["m"] != jsonCrop(cropM) || len(e.Crops) != 1 || e.Crop == nil {
		t.Fatalf("crops in the answer = %+v", e)
	}
	if res.Result.PreviewURL != "https://box.tailnet-name.ts.net:8080/weather/mobile/" || res.Result.PreviewOrientation != "portrait" {
		t.Fatalf("preview settings in the answer = %q / %q", res.Result.PreviewURL, res.Result.PreviewOrientation)
	}
	setM := res.ChangeID

	// With both sizes drawn, the answer shows every shape an embed can carry.
	code, body = do(t, http.MethodPut, widget+"/crop", `{"size":"l","crop":`+cropL+`,"dry_run":false}`)
	if code != 200 {
		t.Fatalf("put crop l: %d %s", code, body)
	}
	checkShapeWith(t, "widget_crop.json", embedRules, body)

	// The home screen sees both, under the default crop that is still there
	// for a size drawn later.
	code, body = get(t, base+"/api/ui/apps")
	if code != 200 {
		t.Fatalf("ui apps: %d %s", code, body)
	}
	var apps []json.RawMessage
	if err := json.Unmarshal(body, &apps); err != nil || len(apps) != 1 {
		t.Fatalf("ui apps = %s (%v)", body, err)
	}
	checkShape(t, "home_app.link.json", apps[0])
	var app service.HomeApp
	if err := json.Unmarshal(apps[0], &app); err != nil {
		t.Fatal(err)
	}
	if e := app.Widgets[0].Embed; e.Crops["m"] != jsonCrop(cropM) || e.Crops["l"] != jsonCrop(cropL) ||
		e.Crop == nil || *e.Crop != jsonCrop(cropDefault) {
		t.Fatalf("crops on the home app = %+v", e)
	}
	code, body = get(t, base+"/api/apps/"+id+"/context")
	if code != 200 {
		t.Fatalf("context: %d %s", code, body)
	}
	checkShape(t, "app_context.json", body)

	// The change log says a region was framed, newest first (the preview
	// settings written above are the third of the four).
	code, body = get(t, base+"/api/changes")
	if code != 200 {
		t.Fatalf("changes: %d %s", code, body)
	}
	var changes []service.Change
	if err := json.Unmarshal(body, &changes); err != nil {
		t.Fatalf("changes = %s (%v)", body, err)
	}
	if len(changes) != 4 || changes[0].Summary != "框选 Weather 的组件 now（L）" || changes[1].Summary != "框选 Weather 的组件 now（M）" ||
		changes[0].Kind != "app" || changes[0].Target != "app:"+id {
		t.Fatalf("changes = %+v", changes)
	}

	// A dry run of clearing l answers with l gone and m kept, and stores nothing.
	// The plan says what would be recorded: l as it is now before, gone after.
	code, body = do(t, http.MethodPut, widget+"/crop", `{"size":"l","dry_run":true}`)
	var dry struct {
		Status string             `json:"status"`
		Result service.HomeApp    `json:"result"`
		Plan   *service.WritePlan `json:"plan"`
	}
	if code != 200 || json.Unmarshal(body, &dry) != nil || dry.Status != "dry_run" || strings.Contains(string(body), `"change_id"`) {
		t.Fatalf("dry run: %d %s", code, body)
	}
	result, _ := json.Marshal(dry.Result)
	if !strings.Contains(string(result), `"m":`+cropM) || strings.Contains(string(result), `"l":`+cropL) {
		t.Fatalf("dry run result = %s", result)
	}
	if dry.Plan == nil || dry.Plan.NoChange || !strings.Contains(string(dry.Plan.After), `"m":`+cropM) || strings.Contains(string(dry.Plan.After), `"l":`+cropL) ||
		!strings.Contains(string(dry.Plan.Before), `"l":`+cropL) {
		t.Fatalf("dry run plan = %+v", dry.Plan)
	}
	if code, body = get(t, base+"/api/ui/apps"); code != 200 || !strings.Contains(string(body), `"l":`+cropL) {
		t.Fatalf("dry run touched the stored crops: %d %s", code, body)
	}

	// Undoing the first crop also undoes the one after it, and both are gone.
	code, body = do(t, http.MethodPost, base+"/api/changes/"+setM+"/revert", `{"cascade":true}`)
	if code != 200 || !strings.Contains(string(body), `"status":"applied"`) {
		t.Fatalf("revert: %d %s", code, body)
	}
	if code, body = get(t, base+"/api/ui/apps"); code != 200 || strings.Contains(string(body), `"crops"`) {
		t.Fatalf("crops after the revert: %d %s", code, body)
	}

	// Clearing: the crop is left out of the request, or sent as null.
	for _, req := range []string{`{"size":"m","crop":` + cropM + `}`, `{"size":"l","crop":` + cropL + `}`} {
		if code, body = do(t, http.MethodPut, widget+"/crop", req); code != 200 {
			t.Fatalf("put crop: %d %s", code, body)
		}
	}
	code, body = do(t, http.MethodPut, widget+"/crop", `{"size":"m"}`)
	if code != 200 || !strings.Contains(string(body), `"l":`+cropL) || strings.Contains(string(body), `"m":`+cropM) {
		t.Fatalf("clear: %d %s", code, body)
	}
	if !strings.Contains(string(body), `"change_id":"`) {
		t.Fatalf("clearing must be recorded: %s", body)
	}
	code, body = do(t, http.MethodPut, widget+"/crop", `{"size":"l","crop":null}`)
	if code != 200 || strings.Contains(string(body), `"crops"`) {
		t.Fatalf("clear with null: %d %s", code, body)
	}
}

func TestWidgetCropRouteErrors(t *testing.T) {
	env, id := newEmbedEnv(t)
	base := env.srv.URL
	widget := base + "/api/apps/" + id + "/widgets"
	code, body := do(t, http.MethodPut, widget+"/panel",
		`{"source":"page","sizes":["s"],"html":"<!doctype html><html><body><div class=\"w\">x</div></body></html>"}`)
	if code != 200 {
		t.Fatalf("put page widget: %d %s", code, body)
	}

	cases := []struct {
		name string
		path string
		body string
		want int
		code string
	}{
		{"no size", widget + "/now/crop", `{}`, 400, "invalid_size"},
		{"a size a card does not have", widget + "/now/crop", `{"size":"icon","crop":` + cropM + `}`, 400, "invalid_size"},
		{"a size the widget does not cover", widget + "/now/crop", `{"size":"xl","crop":` + cropM + `}`, 400, "invalid_size"},
		{"a crop out of range", widget + "/now/crop", `{"size":"m","crop":{"ref_width":100,"ref_height":844,"x":0,"y":0,"w":100,"h":100}}`, 400, "invalid_widget"},
		{"a page widget", widget + "/panel/crop", `{"size":"s","crop":` + cropM + `}`, 400, "invalid_widget"},
		{"no such widget", widget + "/nope/crop", `{"size":"m","crop":` + cropM + `}`, 404, "widget_not_found"},
		{"no such app", base + "/api/apps/no-app/widgets/now/crop", `{"size":"m","crop":` + cropM + `}`, 404, "app_not_found"},
		{"empty body", widget + "/now/crop", ``, 400, "invalid_argument"},
		{"not JSON", widget + "/now/crop", `size=m`, 400, "invalid_argument"},
		{"a crop that is not a crop", widget + "/now/crop", `{"size":"m","crop":true}`, 400, "invalid_argument"},
	}
	for _, tc := range cases {
		code, body := do(t, http.MethodPut, tc.path, tc.body)
		if code != tc.want || errCode(t, body) != tc.code {
			t.Errorf("%s: %d %s, want %d %s", tc.name, code, body, tc.want, tc.code)
		}
	}
	// The error says what to do, like every error here.
	_, body = do(t, http.MethodPut, widget+"/now/crop", `{"size":"xl"}`)
	var fe flatErr
	if err := json.Unmarshal(body, &fe); err != nil || !strings.Contains(fe.FixHint, "frame one of: m, l") || fe.Message == "" {
		t.Fatalf("size error = %s", body)
	}

	// The write goes through the same-origin guard as every other write: a
	// page on another origin is refused, and so is a body that is not JSON.
	send := func(origin, contentType, payload string) (int, []byte) {
		req, _ := http.NewRequest(http.MethodPut, widget+"/now/crop", strings.NewReader(payload))
		req.Header.Set("Content-Type", contentType)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	code, body = send("http://another-site.test", "application/json", `{"size":"m","crop":`+cropM+`}`)
	if code != http.StatusForbidden || errCode(t, body) != "forbidden_origin" {
		t.Fatalf("a write from another origin: %d %s", code, body)
	}
	code, body = send("", "application/x-www-form-urlencoded", `size=m`)
	if code != http.StatusUnsupportedMediaType || errCode(t, body) != "unsupported_media_type" {
		t.Fatalf("a write sent as a form: %d %s", code, body)
	}
}

func TestEmbedCheckRoute(t *testing.T) {
	env, id := newEmbedEnv(t)
	base := env.srv.URL
	check := base + "/api/apps/" + id + "/widgets/now/embed-check"

	allow := framedPage(t, nil)
	deny := framedPage(t, map[string]string{"X-Frame-Options": "DENY"})
	own := framedPage(t, map[string]string{"Content-Security-Policy": "default-src 'self'; frame-ancestors 'self'"})
	// A page that names, as the one allowed to frame it, the address this
	// Hearth is asked by over http, and another one over https.
	plain := framedPage(t, map[string]string{"Content-Security-Policy": "frame-ancestors " + env.srv.URL})
	proxied := framedPage(t, map[string]string{"Content-Security-Policy": "frame-ancestors https://hearth.example.com"})
	gone := framedPage(t, nil)
	goneURL := gone.URL + "/"
	gone.Close()

	cases := []struct {
		name       string
		url        string
		fixture    string
		reason     string
		embeddable bool
	}{
		{"a page anyone may frame", allow.URL + "/", "embed_check.json", service.EmbedCheckOK, true},
		{"X-Frame-Options: DENY", deny.URL + "/", "embed_check.blocked.json", service.EmbedCheckXFrameOptions, false},
		{"frame-ancestors 'self'", own.URL + "/", "embed_check.frame_ancestors.json", service.EmbedCheckFrameAncestors, false},
		{"nothing listens there", goneURL, "embed_check.unreachable.json", service.EmbedCheckUnreachable, false},
	}
	for _, tc := range cases {
		pointWidget(t, base, id, tc.url)
		code, body := get(t, check)
		if code != 200 {
			t.Fatalf("%s: %d %s", tc.name, code, body)
		}
		checkShapeWith(t, tc.fixture, embedRules, body)
		var got service.EmbedCheckResult
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("%s: %s (%v)", tc.name, body, err)
		}
		if got.URL != tc.url || got.Reason != tc.reason || got.Embeddable != tc.embeddable || got.CheckedAt == 0 ||
			(got.Reachable != (tc.reason != service.EmbedCheckUnreachable)) {
			t.Errorf("%s = %+v", tc.name, got)
		}
	}

	// The framing page is the one asking: a list naming the address the
	// request was sent to admits it.
	pointWidget(t, base, id, plain.URL+"/")
	var got service.EmbedCheckResult
	_, body := get(t, check)
	if err := json.Unmarshal(body, &got); err != nil || !got.Embeddable || got.Reason != service.EmbedCheckOK {
		t.Fatalf("asked by %s: %s", env.srv.URL, body)
	}
	// Behind a proxy the browser's address is the forwarded one; the check
	// goes by that, with either scheme since the proxy may have terminated TLS.
	pointWidget(t, base, id, proxied.URL+"/")
	askedAs := func(host string) service.EmbedCheckResult {
		req, _ := http.NewRequest(http.MethodGet, check, nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		var out service.EmbedCheckResult
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("asked as %s: %s", host, b)
		}
		return out
	}
	if got = askedAs("hearth.example.com"); !got.Embeddable || got.Reason != service.EmbedCheckOK {
		t.Fatalf("asked as hearth.example.com = %+v", got)
	}
	if got = askedAs("other.example.com"); got.Embeddable || got.Reason != service.EmbedCheckFrameAncestors {
		t.Fatalf("asked as other.example.com = %+v", got)
	}

	// A stored address that is no page at all.
	if err := env.st.InsertApp(context.Background(), store.App{
		ID: "bad", HostID: "local", Name: "坏地址", Kind: "link", Owner: "user", Source: "manual", Status: "active",
		Widgets:   `[{"name":"now","source":"embed","sizes":["m"],"refresh":0,"embed":{"url":"ftp://192.168.1.10/"}}]`,
		CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	code, body := get(t, base+"/api/apps/bad/widgets/now/embed-check")
	if code != 200 {
		t.Fatalf("invalid url: %d %s", code, body)
	}
	checkShapeWith(t, "embed_check.invalid_url.json", embedRules, body)

	// Errors are the flat {code,message,fix_hint}. The route only answers GET:
	// another method falls through to the front end's catch-all, which answers
	// with a JSON 404 and never with the page.
	code, body = get(t, base+"/api/apps/"+id+"/widgets/nope/embed-check")
	wantFlatErr(t, code, body, http.StatusNotFound, "widget_not_found")
	code, body = get(t, base+"/api/apps/no-app/widgets/now/embed-check")
	wantFlatErr(t, code, body, http.StatusNotFound, "app_not_found")
	if code, body = post(t, check); code != http.StatusNotFound || strings.Contains(string(body), "<!doctype html") {
		t.Fatalf("POST embed-check = %d %s", code, body)
	}
}

// The home screen page may frame any http(s) page: a widget shows a region of
// an existing one. Nothing else in the policy moved.
func TestIndexCSPFramesHTTPPages(t *testing.T) {
	e := newUIEnv(t, fstest.MapFS{"index.html": {Data: []byte(testIndex)}})
	want := "default-src 'self'; img-src 'self' data: https:; style-src 'self' 'unsafe-inline'; connect-src 'self'; frame-src 'self' http: https:"
	for _, path := range []string{"/", "/settings/app/a"} {
		resp, err := http.Get(e.url(path))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if csp := resp.Header.Get("Content-Security-Policy"); csp != want || csp != indexCSP {
			t.Fatalf("index CSP on %s = %q", path, csp)
		}
	}
	sources := map[string][]string{}
	for _, d := range strings.Split(want, ";") {
		fields := strings.Fields(d)
		if len(fields) > 0 {
			sources[fields[0]] = fields[1:]
		}
	}
	if len(sources) != 5 || strings.Join(sources["frame-src"], " ") != "'self' http: https:" ||
		strings.Join(sources["connect-src"], " ") != "'self'" || strings.Join(sources["script-src"], " ") != "" {
		t.Fatalf("directives = %v", sources)
	}
}

// The preview orientation is on every HomeApp, unset included: a page shows
// the preview settings once it sees the key, so the key has to be there for an
// app that never had any. The preview address is left out while it is empty.
func TestHomeAppAlwaysCarriesPreviewOrientation(t *testing.T) {
	env, id := newEmbedEnv(t)
	base := env.srv.URL
	meta := base + "/api/apps/" + id + "/meta"

	// A fresh app, everywhere a HomeApp is answered.
	code, body := get(t, base+"/api/ui/apps")
	if code != 200 {
		t.Fatalf("ui apps: %d %s", code, body)
	}
	var apps []json.RawMessage
	if err := json.Unmarshal(body, &apps); err != nil || len(apps) != 1 {
		t.Fatalf("ui apps = %s (%v)", body, err)
	}
	checkShapeWith(t, "home_app.fresh.json", embedRules, apps[0])
	code, body = get(t, base+"/api/apps/"+id+"/context")
	if code != 200 {
		t.Fatalf("context: %d %s", code, body)
	}
	for _, got := range []string{string(apps[0]), string(body)} {
		if !strings.Contains(got, `"preview_orientation":"auto"`) || strings.Contains(got, `"preview_url"`) {
			t.Fatalf("a fresh app should read as auto with no preview address: %s", got)
		}
	}
	code, body = do(t, http.MethodPut, base+"/api/apps/"+id+"/widgets/now/crop", `{"size":"m","crop":`+cropM+`}`)
	if code != 200 || !strings.Contains(string(body), `"result":{"id":"`+id+`"`) || !strings.Contains(string(body), `"preview_orientation":"auto"`) {
		t.Fatalf("a write that is not about the preview = %d %s", code, body)
	}

	// Only portrait and landscape are stored. Clearing the setting and asking
	// for auto both store nothing, and both read as auto.
	for _, tc := range []struct{ req, want string }{
		{`{"preview_orientation":"landscape"}`, `"preview_orientation":"landscape"`},
		{`{"preview_orientation":""}`, `"preview_orientation":"auto"`},
		{`{"preview_orientation":"auto"}`, `"preview_orientation":"auto"`},
	} {
		code, body = do(t, http.MethodPut, meta, tc.req)
		if code != 200 || !strings.Contains(string(body), tc.want) || strings.Contains(string(body), `"preview_url"`) {
			t.Fatalf("meta %s = %d %s", tc.req, code, body)
		}
	}
}
