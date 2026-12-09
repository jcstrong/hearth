package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

type flatErr struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	FixHint string `json:"fix_hint"`
}

// uiEnv is a test server with apps a and b seeded and a controllable bus.
type uiEnv struct {
	srv *httptest.Server
	bus *service.EventBus
	st  *store.Store
}

func newUIEnv(t *testing.T, static fstest.MapFS) *uiEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	for i, id := range []string{"a", "b"} {
		err := st.InsertApp(ctx, store.App{
			ID: id, HostID: "local", Name: strings.ToUpper(id) + "pp", Kind: "app", Owner: "tester", Source: "cli", Status: "active",
			LocalURL: "http://127.0.0.1:8000", NotifyKey: "SECRETKEYVALUE-" + id, CreatedAt: int64(i + 1), UpdatedAt: int64(i + 1),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	svc := service.New(service.Deps{Store: st})
	bus := service.NewEventBus()
	opts := Options{Events: bus}
	if static != nil {
		opts.Static = static
	} else {
		opts.Static = fstest.MapFS{} // nothing built
	}
	h := NewHandlerWith(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), opts)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &uiEnv{srv: srv, bus: bus, st: st}
}

func (e *uiEnv) url(p string) string { return e.srv.URL + p }

func wantFlatErr(t *testing.T, code int, body []byte, wantStatus int, wantCode string) {
	t.Helper()
	if code != wantStatus {
		t.Fatalf("status = %d, want %d; body %s", code, wantStatus, body)
	}
	var fe flatErr
	if err := json.Unmarshal(body, &fe); err != nil || fe.Code != wantCode || fe.Message == "" {
		t.Fatalf("body = %s (err %v), want code %s", body, err, wantCode)
	}
}

func wantOK(t *testing.T, code int, body []byte) {
	t.Helper()
	if code != http.StatusOK {
		t.Fatalf("status = %d; body %s", code, body)
	}
}

func TestSystemInfoAndSpec(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/api/system/info"))
	wantOK(t, code, body)
	var info service.SystemInfo
	if err := json.Unmarshal(body, &info); err != nil || info.Hostname == "" {
		t.Fatalf("info = %s", body)
	}
	code, body = get(t, e.url("/api/ui/spec"))
	wantOK(t, code, body)
	var spec service.UISpec
	if err := json.Unmarshal(body, &spec); err != nil || spec.Version != service.SpecVersion {
		t.Fatalf("spec = %s", body)
	}
	// wrong method on a UI route is not served by it
	code, _ = do(t, http.MethodDelete, e.url("/api/ui/spec"), "")
	if code == http.StatusOK {
		t.Fatalf("DELETE /api/ui/spec returned 200")
	}

	code, body = get(t, e.url("/api/agent/connect"))
	wantOK(t, code, body)
	var conn service.AgentConnectInfo
	if err := json.Unmarshal(body, &conn); err != nil {
		t.Fatalf("agent/connect unmarshal: %v; body = %s", err, body)
	}
	if conn.Hostname == "" || conn.DisplayName == "" || conn.Exe == "" || conn.LanURL == "" {
		t.Fatalf("agent/connect missing host fields: %+v", conn)
	}
	if !strings.Contains(conn.MCPCommandLocal, " mcp") || !strings.Contains(conn.MCPCommandSSH, "ssh hearth") || !strings.Contains(conn.SkillCommand, " skill") {
		t.Fatalf("agent/connect commands unexpected: %+v", conn)
	}
	if !strings.Contains(conn.ConnectPrompt, "严禁在对话中索要服务器密码") || !strings.Contains(conn.ConnectPrompt, "ssh-copy-id") {
		t.Fatalf("connect_prompt missing SSH zero-password self-heal: %s", conn.ConnectPrompt)
	}
	if !strings.Contains(conn.PublishPrompt, "preview_url") || !strings.Contains(conn.PublishPrompt, "service_unit") || !strings.Contains(conn.PublishPrompt, "我想做的应用：") || !strings.Contains(conn.PublishPrompt, "先简短确认需求和方案再动手，不要联网搜 Hearth 或翻 Hearth 源码") {
		t.Fatalf("publish_prompt unexpected: %s", conn.PublishPrompt)
	}
	code, _ = do(t, http.MethodPost, e.url("/api/agent/connect"), "")
	if code == http.StatusOK {
		t.Fatalf("POST /api/agent/connect returned 200")
	}
}

func TestUIAppsAndContext(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/api/ui/apps"))
	wantOK(t, code, body)
	var apps []service.HomeApp
	if err := json.Unmarshal(body, &apps); err != nil || len(apps) != 2 {
		t.Fatalf("apps = %s", body)
	}
	if strings.Contains(string(body), "SECRETKEY") {
		t.Fatal("notify key leaked")
	}

	code, body = get(t, e.url("/api/apps/a/context"))
	wantOK(t, code, body)
	var c service.AppContext
	if err := json.Unmarshal(body, &c); err != nil || c.App.ID != "a" || c.Prompt == "" {
		t.Fatalf("context = %s", body)
	}
	if strings.Contains(string(body), "SECRETKEY") {
		t.Fatal("notify key leaked in context")
	}

	resp, err := http.Get(e.url("/api/apps/a/context?format=prompt"))
	if err != nil {
		t.Fatal(err)
	}
	text, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || string(text) != c.Prompt {
		t.Fatalf("prompt response: %q %q", resp.Header.Get("Content-Type"), text)
	}

	code, body = get(t, e.url("/api/apps/nope/context"))
	wantFlatErr(t, code, body, http.StatusNotFound, "app_not_found")
}

func TestAppearance(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := do(t, http.MethodPut, e.url("/api/apps/a/appearance"), `{"name":"Renamed"}`)
	wantOK(t, code, body)
	var res service.WriteResult[service.HomeApp]
	if err := json.Unmarshal(body, &res); err != nil || res.Status != "applied" || res.ChangeID == "" || res.Result.Name != "Renamed" {
		t.Fatalf("result = %s", body)
	}
	code, body = do(t, http.MethodPut, e.url("/api/apps/a/appearance"), `{"name":"Dry","dry_run":true}`)
	wantOK(t, code, body)
	if err := json.Unmarshal(body, &res); err != nil || res.Status != "dry_run" {
		t.Fatalf("dry run = %s", body)
	}
	code, body = do(t, http.MethodPut, e.url("/api/apps/a/appearance"), `{"name":""}`)
	wantFlatErr(t, code, body, http.StatusBadRequest, "invalid_name")
	code, body = do(t, http.MethodPut, e.url("/api/apps/a/appearance"), `not json`)
	wantFlatErr(t, code, body, http.StatusBadRequest, "invalid_argument")
	code, body = do(t, http.MethodPut, e.url("/api/apps/zzz/appearance"), `{"name":"X"}`)
	wantFlatErr(t, code, body, http.StatusNotFound, "app_not_found")
}

func TestLayoutRoutes(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/api/layouts/desktop-horizontal"))
	wantOK(t, code, body)
	var l service.Layout
	if err := json.Unmarshal(body, &l); err != nil || len(l.Items) != 2 || len(l.Placements) != 2 {
		t.Fatalf("layout = %s", body)
	}

	code, body = do(t, http.MethodPost, e.url("/api/layouts/desktop-horizontal/ops"), `{"op":"resize","key":"app:a","size":"m"}`)
	wantOK(t, code, body)
	var res service.WriteResult[service.Layout]
	if err := json.Unmarshal(body, &res); err != nil || res.ChangeID == "" || res.Result.Items[0].Size != "m" {
		t.Fatalf("op = %s", body)
	}
	version := res.Result.Version

	// a save on a stale version conflicts; on the current one it applies
	save := func(v int) (int, []byte) {
		items, _ := json.Marshal(res.Result.Items)
		return do(t, http.MethodPut, e.url("/api/layouts/desktop-horizontal"),
			`{"base_version":`+itoa(v)+`,"items":`+string(items)+`,"hidden":[]}`)
	}
	code, body = save(version - 1)
	wantFlatErr(t, code, body, http.StatusConflict, "layout_conflict")
	code, body = save(version)
	wantOK(t, code, body)

	code, body = do(t, http.MethodPost, e.url("/api/layouts/desktop-horizontal/ops"), `{"op":"resize","key":"app:a","size":"huge"}`)
	wantFlatErr(t, code, body, http.StatusBadRequest, "invalid_size")
	code, body = get(t, e.url("/api/layouts/sideways"))
	wantFlatErr(t, code, body, http.StatusNotFound, "layout_not_found")
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestThemeAndPalettes(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/api/theme"))
	wantOK(t, code, body)
	var th service.Theme
	if err := json.Unmarshal(body, &th); err != nil || th.Params.Scheme != "ink" || th.Tokens.Light["canvas"] == "" {
		t.Fatalf("theme = %s", body)
	}

	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"scheme":"celadon","icons":"mono"}`)
	wantOK(t, code, body) // the user may change icons
	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"radius":99}`)
	wantFlatErr(t, code, body, http.StatusBadRequest, "theme_out_of_range")

	pal := `{"name":"海盐","kind":"scheme","neutral":{"hue":200,"chroma":0.005},"accent":{"hue":200,"chroma":0.07,"light_l":0.47,"dark_l":0.82}}`
	code, body = do(t, http.MethodPut, e.url("/api/palettes/haiyan"), pal)
	wantOK(t, code, body)
	code, body = do(t, http.MethodPut, e.url("/api/palettes/haiyan"), `{"id":"other","name":"x","kind":"neutral"}`)
	wantFlatErr(t, code, body, http.StatusBadRequest, "invalid_argument")
	code, body = do(t, http.MethodPut, e.url("/api/palettes/ink"), pal)
	wantFlatErr(t, code, body, http.StatusBadRequest, "palette_builtin")

	// in use → 409, after switching away → deleted
	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"scheme":"haiyan"}`)
	wantOK(t, code, body)
	code, body = do(t, http.MethodDelete, e.url("/api/palettes/haiyan"), "")
	wantFlatErr(t, code, body, http.StatusConflict, "palette_in_use")
	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"scheme":"ink"}`)
	wantOK(t, code, body)
	code, body = do(t, http.MethodDelete, e.url("/api/palettes/haiyan"), "")
	wantOK(t, code, body)
	code, body = do(t, http.MethodDelete, e.url("/api/palettes/haiyan"), "")
	wantFlatErr(t, code, body, http.StatusNotFound, "palette_not_found")
}

func TestChangesAndRevert(t *testing.T) {
	e := newUIEnv(t, nil)
	var first service.WriteResult[service.Theme]
	code, body := do(t, http.MethodPut, e.url("/api/theme"), `{"radius":16}`)
	wantOK(t, code, body)
	_ = json.Unmarshal(body, &first)
	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"gap":16}`)
	wantOK(t, code, body)

	code, body = get(t, e.url("/api/changes?limit=10&target=theme"))
	wantOK(t, code, body)
	var list []service.Change
	if err := json.Unmarshal(body, &list); err != nil || len(list) != 2 || list[0].Actor != "user" {
		t.Fatalf("changes = %s", body)
	}
	code, body = get(t, e.url("/api/changes?limit=abc"))
	wantFlatErr(t, code, body, http.StatusBadRequest, "invalid_limit")

	// an older change with a later one on the same target needs cascade
	code, body = do(t, http.MethodPost, e.url("/api/changes/"+first.ChangeID+"/revert"), "")
	wantFlatErr(t, code, body, http.StatusConflict, "revert_conflict")
	code, body = do(t, http.MethodPost, e.url("/api/changes/"+first.ChangeID+"/revert"), `{"cascade":true}`)
	wantOK(t, code, body)
	var rv service.WriteResult[service.Change]
	if err := json.Unmarshal(body, &rv); err != nil || rv.Result.RevertOf != first.ChangeID {
		t.Fatalf("revert = %s", body)
	}
	code, body = do(t, http.MethodPost, e.url("/api/changes/"+first.ChangeID+"/revert"), "")
	wantFlatErr(t, code, body, http.StatusConflict, "already_reverted")
	code, body = do(t, http.MethodPost, e.url("/api/changes/chg_nope/revert"), "")
	wantFlatErr(t, code, body, http.StatusNotFound, "change_not_found")
}

func TestIconNotFoundAndHeaders(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/api/apps/a/icon"))
	wantFlatErr(t, code, body, http.StatusNotFound, "icon_not_found")
	code, body = get(t, e.url("/api/apps/a/icon?variant=neon"))
	wantFlatErr(t, code, body, http.StatusBadRequest, "invalid_variant")
	code, body = get(t, e.url("/api/apps/zzz/icon"))
	wantFlatErr(t, code, body, http.StatusNotFound, "app_not_found")
}

func TestIconServedWithSafeHeaders(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.InsertApp(ctx, store.App{ID: "a", HostID: "local", Name: "A", Kind: "app", Owner: "t", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	svc := service.New(service.Deps{Store: st, Icons: fileIcons{svg}})
	srv := httptest.NewServer(NewHandlerWith(svc, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Static: fstest.MapFS{}}))
	t.Cleanup(srv.Close)

	resp, err := http.Get(srv.URL + "/api/apps/a/icon")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(b) != string(svg) || resp.Header.Get("Content-Type") != "image/svg+xml" {
		t.Fatalf("status %d type %q body %q", resp.StatusCode, resp.Header.Get("Content-Type"), b)
	}
	if !strings.Contains(resp.Header.Get("Content-Security-Policy"), "sandbox") || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("unsafe headers: %v", resp.Header)
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/apps/a/icon", nil)
	req.Header.Set("If-None-Match", etag)
	resp2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotModified {
		t.Fatalf("conditional status = %d", resp2.StatusCode)
	}
}

// fileIcons is an IconResolver that always has one SVG.
type fileIcons struct{ data []byte }

func (f fileIcons) Meta(ctx context.Context, app service.App) (service.IconMeta, error) {
	return service.IconMeta{Type: "image", Src: "/api/apps/" + app.ID + "/icon"}, nil
}
func (f fileIcons) File(context.Context, service.App, string) (service.IconFile, error) {
	return service.IconFile{ContentType: "image/svg+xml", Data: f.data, ETag: "abc123"}, nil
}

func TestEventsStream(t *testing.T) {
	e := newUIEnv(t, nil)
	resp, err := http.Get(e.url("/api/events"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" || resp.Header.Get("X-Accel-Buffering") != "no" || resp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("headers = %v", resp.Header)
	}
	e.bus.Publish(service.Event{Type: service.EventThemeChanged, Data: service.ThemeChangedData{Version: 3, Actor: "user"}})

	lines := make(chan string, 8)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	var gotEvent, gotData string
	timeout := time.After(5 * time.Second)
	for gotData == "" {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("stream closed")
			}
			if v, ok := strings.CutPrefix(l, "event: "); ok {
				gotEvent = v
			}
			if v, ok := strings.CutPrefix(l, "data: "); ok {
				gotData = v
			}
		case <-timeout:
			t.Fatal("no event received")
		}
	}
	if gotEvent != "theme.changed" || !strings.Contains(gotData, `"version":3`) {
		t.Fatalf("event %q data %q", gotEvent, gotData)
	}
}

func TestEventsHeartbeatAndUnsubscribe(t *testing.T) {
	h := &handler{bus: service.NewEventBus(), log: slog.New(slog.NewTextHandler(io.Discard, nil)), heartbeat: 20 * time.Millisecond}
	srv := httptest.NewServer(http.HandlerFunc(h.events))
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	deadline := time.After(5 * time.Second)
	found := make(chan bool, 1)
	go func() {
		for sc.Scan() {
			// The SSE heartbeat is a real `ping` event.
			if sc.Text() == "event: ping" {
				found <- true
				return
			}
		}
		found <- false
	}()
	select {
	case ok := <-found:
		if !ok {
			t.Fatal("stream ended without a heartbeat")
		}
	case <-deadline:
		t.Fatal("no heartbeat")
	}
	resp.Body.Close()
}

const testIndex = `<!doctype html><html><head>` + tokensMarker + `</head><body><div id="root"></div></body></html>`

func TestStaticServing(t *testing.T) {
	static := fstest.MapFS{
		"index.html":      {Data: []byte(testIndex)},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
		"logo.svg":        {Data: []byte("<svg/>")},
	}
	e := newUIEnv(t, static)

	resp, err := http.Get(e.url("/"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	page := string(b)
	if resp.StatusCode != 200 || strings.Contains(page, tokensMarker) || !strings.Contains(page, `<style id="hearth-tokens">`) {
		t.Fatalf("index: %d %s", resp.StatusCode, page)
	}
	// default theme is mode=system: light set, then a dark media override
	if !strings.Contains(page, "--canvas:") || !strings.Contains(page, "@media (prefers-color-scheme: dark){:root{") {
		t.Fatalf("tokens not inlined as expected: %s", page)
	}
	if resp.Header.Get("Cache-Control") != "no-cache" || !strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'self'") {
		t.Fatalf("index headers = %v", resp.Header)
	}

	// unknown front-end route falls back to index.html
	resp, err = http.Get(e.url("/some/route"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(b), `id="root"`) {
		t.Fatalf("fallback: %d %s", resp.StatusCode, b)
	}

	resp, err = http.Get(e.url("/assets/app-1.js"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset: %d %v", resp.StatusCode, resp.Header)
	}
	if code, _ := get(t, e.url("/assets/missing.js")); code != http.StatusNotFound {
		t.Fatalf("missing asset status = %d", code)
	}
	if code, _ := get(t, e.url("/logo.svg")); code != 200 {
		t.Fatalf("logo status = %d", code)
	}

	// API, Bark and healthz are never shadowed by the front end
	code, body := get(t, e.url("/api/nothing"))
	if code != http.StatusNotFound || !strings.Contains(string(body), `"not_found"`) {
		t.Fatalf("api 404 = %d %s", code, body)
	}
	if code, _ := get(t, e.url("/healthz")); code != 200 {
		t.Fatalf("healthz = %d", code)
	}
}

func TestStaticTokensFollowMode(t *testing.T) {
	static := fstest.MapFS{"index.html": {Data: []byte(testIndex)}}
	e := newUIEnv(t, static)
	code, body := do(t, http.MethodPut, e.url("/api/theme"), `{"mode":"dark"}`)
	wantOK(t, code, body)
	_, b := get(t, e.url("/"))
	if strings.Contains(string(b), "prefers-color-scheme") || !strings.Contains(string(b), "--canvas:") {
		t.Fatalf("dark mode should inline one set: %s", b)
	}
}

// Night is a mode of its own: the page inlines the black set once, with no
// media query, and system never turns into it.
func TestStaticTokensNight(t *testing.T) {
	static := fstest.MapFS{"index.html": {Data: []byte(testIndex)}}
	e := newUIEnv(t, static)
	code, body := do(t, http.MethodPut, e.url("/api/theme"), `{"mode":"night"}`)
	wantOK(t, code, body)
	_, b := get(t, e.url("/"))
	page := string(b)
	if strings.Contains(page, "prefers-color-scheme") || !strings.Contains(page, "--canvas:#000000;") || !strings.Contains(page, "--scrim:rgba(0, 0, 0, 0.70);") {
		t.Fatalf("night should inline the black set: %s", page)
	}
	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"mode":"auto"}`)
	wantFlatErr(t, code, body, http.StatusBadRequest, "theme_out_of_range")
	code, body = do(t, http.MethodPut, e.url("/api/theme"), `{"mode":"system"}`)
	wantOK(t, code, body)
	_, b = get(t, e.url("/"))
	if !strings.Contains(string(b), "prefers-color-scheme") || strings.Contains(string(b), "--canvas:#000000;") {
		t.Fatalf("system must stay between light and dark: %s", b)
	}
}

func TestPhoneHorizontalRoute(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/api/layouts/phone-horizontal"))
	wantOK(t, code, body)
	var l service.Layout
	if err := json.Unmarshal(body, &l); err != nil || l.Device != "phone" || l.Flow != "horizontal" ||
		l.Grid != (uikit.Grid{Cols: 8, BandRows: 4}) || len(l.Items) != 2 {
		t.Fatalf("layout = %s", body)
	}
	// An xl saved here comes back as l.
	code, body = do(t, http.MethodPost, e.url("/api/layouts/phone-horizontal/ops"), `{"op":"resize","key":"app:a","size":"xl"}`)
	wantOK(t, code, body)
	var res service.WriteResult[service.Layout]
	if err := json.Unmarshal(body, &res); err != nil || res.Result.Items[0].Size != "l" || res.Result.Placements[0].H != 4 {
		t.Fatalf("op = %s", body)
	}
}

func TestStaticPlaceholderWhenNotBuilt(t *testing.T) {
	e := newUIEnv(t, nil)
	code, body := get(t, e.url("/"))
	if !strings.Contains(string(body), "make web") || code == http.StatusInternalServerError {
		t.Fatalf("placeholder: %d %s", code, body)
	}
	code, body = get(t, e.url("/anything"))
	if !strings.Contains(string(body), "make web") {
		t.Fatalf("placeholder on unknown path: %d %s", code, body)
	}
}
