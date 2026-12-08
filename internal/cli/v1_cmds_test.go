package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// V1 command tests (批次计划 S7): flag parsing, output formats, doctor's exit
// code, the static path resolution and layout place --new.

func TestCLIWidgetFlag(t *testing.T) {
	cases := []struct {
		in      string
		want    service.WidgetDecl
		wantErr bool
	}{
		{"today:m,l:600", service.WidgetDecl{Name: "today", Sizes: []uikit.Size{"m", "l"}, Refresh: 600}, false},
		{"today:m", service.WidgetDecl{Name: "today", Sizes: []uikit.Size{"m"}, Refresh: 0}, false},
		// The shapes an app's list prints, which paste back into a command.
		{"summary:m,l", service.WidgetDecl{Name: "summary", Sizes: []uikit.Size{"m", "l"}}, false},
		{"overview:s,m,l,xl", service.WidgetDecl{Name: "overview", Sizes: []uikit.Size{"s", "m", "l", "xl"}}, false},
		{"region-m:m:21600", service.WidgetDecl{Name: "region-m", Sizes: []uikit.Size{"m"}, Refresh: 21600}, false},
		{"today", service.WidgetDecl{}, true},   // no sizes
		{"a:b:c:d", service.WidgetDecl{}, true}, // too many parts
	}
	for _, tc := range cases {
		got, err := parseWidgetFlag(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseWidgetFlag(%q) = %+v, want error", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseWidgetFlag(%q): %v", tc.in, err)
			continue
		}
		if got.Sizes == nil {
			t.Errorf("parseWidgetFlag(%q): sizes are nil, want a list", tc.in)
			continue
		}
		if got.Name != tc.want.Name || got.Refresh != tc.want.Refresh ||
			strings.Join(sizesOf(got.Sizes), ",") != strings.Join(sizesOf(tc.want.Sizes), ",") {
			t.Errorf("parseWidgetFlag(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

// TestCLIWidgetFlagWithoutSizes: the sizes part may be left empty. The
// declaration then carries an empty list, never a nil one — which the service
// would keep and send as null, and the home screen reads the sizes of every
// declaration.
func TestCLIWidgetFlagWithoutSizes(t *testing.T) {
	for _, in := range []string{"preview::300", "preview:"} {
		decl, err := parseWidgetFlag(in)
		if err != nil {
			t.Fatalf("parseWidgetFlag(%q): %v", in, err)
		}
		if decl.Name != "preview" || decl.Sizes == nil || len(decl.Sizes) != 0 {
			t.Errorf("parseWidgetFlag(%q) = %+v, want name preview and an empty list of sizes", in, decl)
		}
		b, err := json.Marshal(decl)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), ":null") {
			t.Errorf("parseWidgetFlag(%q) goes over the wire with a null: %s", in, b)
		}
	}
	// The refresh is the third part, as with any other declaration.
	if decl, err := parseWidgetFlag("preview::300"); err != nil || decl.Refresh != 300 {
		t.Errorf("parseWidgetFlag(\"preview::300\") = %+v, %v; want refresh 300", decl, err)
	}
}

// TestCLIWidgetSetAsPreviewWithoutSizes is the write that blanked the home
// screen on 2026-11-28: a preview page registered with --as-preview and no
// --sizes, as the help says is allowed. It is applied, and the declaration's
// sizes are an empty list in what the command answers and in what is stored —
// not the null the board read as a list.
func TestCLIWidgetSetAsPreviewWithoutSizes(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(t.TempDir(), "preview.html")
	if err := os.WriteFile(page, []byte(`<!doctype html><html><body><p>Photos preview</p></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "app", "add", "--name", "Photos", "--url", "http://192.168.1.10:2283/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "app", "widget", "set", "photos", "preview", "--source", "page", "--file", page,
		"--as-preview", "--refresh", "300", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatalf("widget set: %v\n%s", err, out)
	}
	var res struct {
		Status     string `json:"status"`
		PreviewURL string `json:"preview_url"`
		Result     struct {
			PreviewURL string               `json:"preview_url"`
			Widgets    []service.WidgetDecl `json:"widgets"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json = %q (%v)", out, err)
	}
	if res.Status != "applied" {
		t.Fatalf("status = %q, want applied:\n%s", res.Status, out)
	}
	// The answer carries the page twice: the absolute address to open it at
	// (without a size, as the page has none) and the app's preview address.
	if !strings.Contains(res.PreviewURL, "/w/photos/preview?") || strings.Contains(res.PreviewURL, "size=") || res.Result.PreviewURL != "/w/photos/preview" {
		t.Fatalf("preview addresses = %q and %q, want …/w/photos/preview?… and /w/photos/preview", res.PreviewURL, res.Result.PreviewURL)
	}
	if len(res.Result.Widgets) != 1 {
		t.Fatalf("widgets = %+v, want the one registered", res.Result.Widgets)
	}
	w := res.Result.Widgets[0]
	if w.Name != "preview" || w.Sizes == nil || len(w.Sizes) != 0 || w.Refresh != 300 || w.Page == nil || w.Page.Hosting != "hearth" {
		t.Fatalf("widget = %+v, want preview with an empty list of sizes, refresh 300, hosted by Hearth", w)
	}
	// The command's answer is what the CLI prints of the app; the row is what
	// every later read starts from, the home screen's included.
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	app, err := st.GetApp(context.Background(), "photos")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(app.Widgets, "null") || !strings.Contains(app.Widgets, `"sizes":[]`) {
		t.Fatalf("stored widgets = %s, want the sizes as an empty list", app.Widgets)
	}
	// The list prints the declaration in the flag syntax, and it parses back.
	if out, err := run(t, "app", "list", "--json", "--data-dir", dir); err != nil || !strings.Contains(out, `"preview::300"`) {
		t.Fatalf("app list --json = %q (%v), want the widget as \"preview::300\"", out, err)
	}
}

func sizesOf(xs []uikit.Size) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = string(x)
	}
	return out
}

func TestCLIIntegrationFlag(t *testing.T) {
	cases := []struct {
		in   string
		want service.Integration
	}{
		{"a|b", service.Integration{Name: "a", Note: "b"}},
		{"名称||说明", service.Integration{Name: "名称", Note: "说明"}},
		{"高德|https://x.example|查路线", service.Integration{Name: "高德", URL: "https://x.example", Note: "查路线"}},
		// the optional auth parts
		{"A|http://h/|n|bearer", service.Integration{Name: "A", URL: "http://h/", Note: "n", AuthKind: "bearer"}},
		{"A|http://h/|n|header|X-Api-Key", service.Integration{Name: "A", URL: "http://h/", Note: "n", AuthKind: "header", AuthName: "X-Api-Key"}},
		{"A|http://h/||query|t", service.Integration{Name: "A", URL: "http://h/", AuthKind: "query", AuthName: "t"}},
	}
	for _, tc := range cases {
		got, err := parseIntegrationFlag(tc.in)
		if err != nil {
			t.Errorf("parseIntegrationFlag(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseIntegrationFlag(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{"only-a-name", "a|b|c|d|e|f"} {
		if _, err := parseIntegrationFlag(in); err == nil {
			t.Errorf("parseIntegrationFlag(%q): want an error", in)
		}
	}
}

// TestCLIIntegrationAuthParts: the last two parts of --integration preset the
// auth mode on `app meta` (also on a dry run) and `app publish`; the key is
// not part of the flag; bad values are refused by the service layer.
func TestCLIIntegrationAuthParts(t *testing.T) {
	dir := t.TempDir()
	if out, err := run(t, "app", "add", "--name", "Plex", "--url", "http://192.168.1.10:32400/", "--data-dir", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	integrationsOf := func(appID string) []service.Integration {
		t.Helper()
		out, err := run(t, "app", "list", "--json", "--data-dir", dir)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Apps []struct {
				ID           string                `json:"id"`
				Integrations []service.Integration `json:"integrations"`
			} `json:"apps"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("app list --json = %q (err %v)", out, err)
		}
		for _, a := range got.Apps {
			if a.ID == appID {
				return a.Integrations
			}
		}
		t.Fatalf("app %s not listed:\n%s", appID, out)
		return nil
	}

	// A dry run goes through the same validation and echoes the auth parts.
	out, err := run(t, "app", "meta", "plex", "--integration", "Plex API|http://192.168.1.10:32400|电影库|header|X-Plex-Token",
		"--integration", "天气 API|https://weather.example/v3|天气|bearer|ignored", "--dry-run", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{`"status": "dry_run"`, `"auth_kind": "header"`, `"auth_name": "X-Plex-Token"`, `"auth_kind": "bearer"`} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run lacks %s:\n%s", want, out)
		}
	}
	if len(integrationsOf("plex")) != 0 {
		t.Errorf("a dry run stored the integrations: %+v", integrationsOf("plex"))
	}

	// The write stores both; a bearer's stray auth_name is dropped by the
	// service layer, as it is for the MCP tool.
	if out, err = run(t, "app", "meta", "plex", "--integration", "Plex API|http://192.168.1.10:32400|电影库|header|X-Plex-Token",
		"--integration", "天气 API|https://weather.example/v3|天气|bearer|ignored", "--json", "--data-dir", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// An applied write's body is the app record, which hides the integrations;
	// the list carries them.
	if !strings.Contains(out, `"status": "applied"`) {
		t.Errorf("meta --json = %s", out)
	}
	got := integrationsOf("plex")
	want := []service.Integration{
		{Name: "Plex API", URL: "http://192.168.1.10:32400", Note: "电影库", AuthKind: "header", AuthName: "X-Plex-Token"},
		{Name: "天气 API", URL: "https://weather.example/v3", Note: "天气", AuthKind: "bearer"},
	}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("stored = %+v, want %+v", got, want)
	}
	// A later declaration without the auth parts takes the mode away again.
	if out, err = run(t, "app", "meta", "plex", "--integration", "Plex API|http://192.168.1.10:32400|电影库", "--data-dir", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got = integrationsOf("plex"); len(got) != 1 || got[0].AuthKind != "" || got[0].AuthName != "" {
		t.Errorf("stored = %+v, want the integration without auth", got)
	}

	// What is refused: header or query without a name, an unknown kind, and a
	// sixth part (the flag's own error).
	for _, tc := range []struct{ in, want string }{
		{"Plex API|http://192.168.1.10:32400|电影库|header", "requires auth_name"},
		{"Plex API|http://192.168.1.10:32400|电影库|query", "requires auth_name"},
		{"Plex API|http://192.168.1.10:32400|电影库|Bearer", "unknown auth_kind"},
		{"Plex API|http://192.168.1.10:32400|电影库|header|X-Plex-Token|extra", "--integration must be <name>|<url|cli:<cmd>|local:<path>>|<note>[|<auth_kind>[|<auth_name>]]"},
		{"下载器|cli:yt-dlp|视频下载|bearer", "cli integration cannot take auth_kind or auth_name"},
	} {
		_, err := run(t, "app", "meta", "plex", "--integration", tc.in, "--data-dir", dir)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("meta --integration %q: err = %v, want it to mention %q", tc.in, err, tc.want)
		}
	}

	// cli:/local: data sources and --service-unit are accepted; --integration-key is rejected for non-api.
	if out, err = run(t, "app", "meta", "plex",
		"--service-unit", "plex-watch.timer",
		"--integration", "下载器|cli:yt-dlp|视频下载",
		"--integration", "状态库|local:/var/lib/plex/state.db|本地记录",
		"--data-dir", dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got = integrationsOf("plex"); len(got) != 2 || got[0].Kind != "cli" || got[0].Target != "yt-dlp" || got[1].Kind != "local" || got[1].Target != "/var/lib/plex/state.db" {
		t.Errorf("cli/local stored = %+v", got)
	}
	if _, err := run(t, "app", "meta", "plex", "--integration", "下载器|cli:yt-dlp|视频下载", "--integration-key", "下载器=sec", "--data-dir", dir); err == nil || !strings.Contains(err.Error(), "cannot carry API keys") {
		t.Errorf("integration-key on cli err = %v, want cannot carry API keys", err)
	}

	// `app publish` takes the same parts and shows the mode in its output.
	out, err = run(t, "app", "publish", "--name", "Demo auth", "--id", "demoauth", "--static", staticSite(t), "--no-expose",
		"--integration", "Plex API|http://192.168.1.10:32400|电影库|header|X-Plex-Token",
		"--integration", "天气 API|https://weather.example/v3|天气|bearer",
		"--integration", "高德地图 API|https://restapi.amap.com/v3|查路线", "--data-dir", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"integration: Plex API  http://192.168.1.10:32400  — 电影库  (header X-Plex-Token)\n",
		"integration: 天气 API  https://weather.example/v3  — 天气  (bearer)\n",
		"integration: 高德地图 API  https://restapi.amap.com/v3  — 查路线\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("publish output lacks %q:\n%s", want, out)
		}
	}
	if got = integrationsOf("demoauth"); len(got) != 3 || got[0].AuthKind != "header" || got[0].AuthName != "X-Plex-Token" || got[1].AuthKind != "bearer" || got[2].AuthKind != "" {
		t.Errorf("published = %+v", got)
	}
}

func TestCLIMuteFor(t *testing.T) {
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	if v, err := parseMuteFor("1h", now); err != nil || v != now.Add(time.Hour).UnixMilli() {
		t.Errorf("1h = %d err=%v", v, err)
	}
	if v, err := parseMuteFor("8h", now); err != nil || v != now.Add(8*time.Hour).UnixMilli() {
		t.Errorf("8h = %d err=%v", v, err)
	}
	if v, err := parseMuteFor("forever", now); err != nil || v != foreverMute {
		t.Errorf("forever = %d err=%v", v, err)
	}
	if _, err := parseMuteFor("2h", now); err == nil {
		t.Error("2h must be rejected")
	}
}

func TestCLIAddLinkAndMeta(t *testing.T) {
	dir := t.TempDir()
	out, err := run(t, "app", "add", "--name", "Immich", "--url", "http://192.168.1.10:2283/", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if out != "added immich  http://192.168.1.10:2283/\n" {
		t.Fatalf("out = %q", out)
	}

	out, err = run(t, "app", "meta", "immich", "--description", "相册", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("out = %q", out)
	}

	// dry run: rename only, so the summary is the rename one
	out, err = run(t, "app", "meta", "immich", "--name", "Immich 相册", "--dry-run", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if out != "dry run: 把 Immich 改名为 Immich 相册\n" {
		t.Fatalf("out = %q", out)
	}

	// url change on a link app records a change; on a service app it is a
	// kind mismatch (checked against a raw service row below)
	out, err = run(t, "app", "meta", "immich", "--url", "http://192.168.1.10:2284/", "--data-dir", dir)
	if err != nil || !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("out = %q err = %v", out, err)
	}

	// --json prints the REST body
	out, err = run(t, "app", "add", "--name", "Plex", "--url", "http://192.168.1.10:32400/", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var ha struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal([]byte(out), &ha); err != nil || ha.ID != "plex" || ha.Kind != "link" {
		t.Fatalf("json = %q (%v)", out, err)
	}
}

func TestCLIMute(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Immich", "--url", "http://192.168.1.10:2283/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "app", "mute", "immich", "--for", "1h", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^muted immich until \d{4}-\d{2}-\d{2} \d{2}:\d{2}\n$`).MatchString(out) {
		t.Fatalf("out = %q", out)
	}
	out, err = run(t, "app", "mute", "immich", "--off", "--data-dir", dir)
	if err != nil || out != "unmuted immich\n" {
		t.Fatalf("out = %q err = %v", out, err)
	}
	if _, err := run(t, "app", "mute", "immich", "--data-dir", dir); err == nil {
		t.Fatal("mute without --for or --off must fail")
	}
	if _, err := run(t, "app", "mute", "immich", "--for", "1h", "--off", "--data-dir", dir); err == nil {
		t.Fatal("mute with both --for and --off must fail")
	}
}

func TestCLIRotateKeyAndDelete(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Immich", "--url", "http://192.168.1.10:2283/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "app", "rotate-key", "immich", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "notify_key: ") || !strings.Contains(out, "（只显示这一次）") {
		t.Fatalf("out = %q", out)
	}
	out, err = run(t, "app", "delete", "immich", "--data-dir", dir)
	if err != nil || out != "deleted immich\n" {
		t.Fatalf("out = %q err = %v", out, err)
	}
	out, err = run(t, "app", "list", "--data-dir", dir)
	if err != nil || out != "no apps\n" {
		t.Fatalf("list after delete = %q err = %v", out, err)
	}
}

func TestCLIUnpublishDeletesLinks(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Immich", "--url", "http://192.168.1.10:2283/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	// V1: unpublish without --keep-serve goes through Delete, so links work too.
	out, err := run(t, "app", "unpublish", "immich", "--data-dir", dir)
	if err != nil || !strings.HasPrefix(out, "unpublished immich (Immich)") {
		t.Fatalf("out = %q err = %v", out, err)
	}
	out, _ = run(t, "app", "list", "--data-dir", dir)
	if out != "no apps\n" {
		t.Fatalf("list = %q", out)
	}
}

func TestCLIPublishRequiresPort(t *testing.T) {
	// port is no longer a hard flag; the runtime check still rejects a
	// publish without --port and without --static
	_, err := run(t, "app", "publish", "--name", "x", "--data-dir", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "required") {
		t.Fatalf("err = %v, want a required-flag error", err)
	}
}

func TestCLIPublishStaticAbs(t *testing.T) {
	work := t.TempDir()
	t.Chdir(work) // --static ./site is resolved against the working directory
	if err := os.MkdirAll(filepath.Join(work, "site"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "site", "index.html"), []byte("<html><body>hi</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	out, err := run(t, "app", "publish", "--name", "Demo", "--id", "d1", "--static", "./site", "--no-expose", "--data-dir", dir)
	if err != nil {
		t.Fatalf("publish --static ./site failed (relative path not resolved?): %v\n%s", err, out)
	}
	if !strings.Contains(out, "local_url:  http://127.0.0.1:17800/") {
		t.Fatalf("out = %q", out)
	}
	if !strings.Contains(out, "静态页面版本 1") {
		t.Fatalf("out = %q", out)
	}
}

func TestCLIDoctorExit(t *testing.T) {
	dir := t.TempDir()
	site := filepath.Join(dir, "site")
	if err := os.MkdirAll(site, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A static app nobody hosts: its port is not listening, so the static
	// check is bad whatever the machine's Tailscale state is.
	if _, err := run(t, "app", "publish", "--name", "无人托管", "--id", "ghost", "--static", site, "--no-expose", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	out, err := run(t, "doctor", "--data-dir", dir)
	if err == nil {
		t.Fatalf("doctor must exit 1 on a bad summary: %s", out)
	}
	if !strings.Contains(out, "[bad]") {
		t.Fatalf("out = %q", out)
	}
	if !strings.Contains(out, "    → ") {
		t.Fatalf("fix_hint line missing: %q", out)
	}
}

func TestCLIDiscoverListAndAdopt(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	ms := time.Date(2026, 11, 16, 9, 30, 0, 0, time.Local).UnixMilli()
	if err := st.UpsertCandidates(ctx, ms, []store.CandidateRow{
		{ID: "port:18789", Source: "port", Port: 18789, Bind: "loopback", Name: "OpenClaw Gateway",
			LocalURL: "http://127.0.0.1:18789/", URL: "https://box.ts.net:18789/", FirstSeen: ms, LastSeen: ms},
		{ID: "docker:jellyfin:8096", Source: "docker", Port: 8096, Bind: "all", Name: "Jellyfin",
			LocalURL: "http://127.0.0.1:8096/", URL: "http://box.ts.net:8096/", AppID: "jellyfin", FirstSeen: ms, LastSeen: ms},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, "discover", "list", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	// ListCandidates orders by name, id.
	want := "docker:jellyfin:8096\tJellyfin\thttp://box.ts.net:8096/\t已添加为 jellyfin\n" +
		"port:18789\tOpenClaw Gateway\thttps://box.ts.net:18789/\t-\n"
	if out != want {
		t.Fatalf("out = %q want %q", out, want)
	}

	out, err = run(t, "discover", "adopt", "port:18789", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if out != "added openclaw-gateway  https://box.ts.net:18789/\n" {
		t.Fatalf("out = %q", out)
	}
	out, err = run(t, "discover", "adopt", "port:18789", "--data-dir", dir)
	if err == nil || !strings.Contains(err.Error(), "candidate_adopted") {
		t.Fatalf("second adopt err = %v", err)
	}
}

func TestCLINotifyRecentAndSeen(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(ctx, store.App{ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service",
		Status: "active", CreatedAt: 1762900000, UpdatedAt: 1762900000}); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 16, 9, 30, 0, 0, time.Local)
	for i, title := range []string{"第一条", "第二条"} {
		n := store.Notification{AppID: "jjz", Title: title, Body: "b", Level: "active", RequestedLevel: "active",
			Ingress: "cli", CreatedAt: at.Add(time.Duration(i) * time.Minute).Unix(),
			Deliveries: []store.Delivery{{Outlet: "bark", Device: "iphone", Status: "ok"}}}
		if _, err := st.InsertNotification(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	out, err := run(t, "notify", "recent", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("out = %q", out)
	}
	// newest first (id descending)
	if !strings.HasPrefix(lines[0], at.Add(time.Minute).Format("2006-01-02 15:04")+"\t进京证管家\t第二条\tdelivered") {
		t.Fatalf("line0 = %q", lines[0])
	}
	if !strings.Contains(lines[1], "\t第一条\t") {
		t.Fatalf("line1 = %q", lines[1])
	}
	if lines[2] != "unread 2" {
		t.Fatalf("line2 = %q", lines[2])
	}

	out, err = run(t, "notify", "seen", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if out != "seen 2\n" {
		t.Fatalf("out = %q", out)
	}
	out, err = run(t, "notify", "recent", "--data-dir", dir)
	if err != nil || !strings.HasSuffix(out, "unread 0\n") {
		t.Fatalf("recent after seen = %q err = %v", out, err)
	}
}

func TestCLISettings(t *testing.T) {
	dir := t.TempDir()
	out, err := run(t, "settings", "get", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "display_name: \n") || !strings.Contains(out, "favicon_href: /logo.svg\n") ||
		!strings.Contains(out, "version: 0\n") {
		t.Fatalf("out = %q", out)
	}

	out, err = run(t, "settings", "set", "--display-name", "家里的服务器", "--data-dir", dir)
	if err != nil || !strings.HasPrefix(out, "applied chg_") {
		t.Fatalf("out = %q err = %v", out, err)
	}
	out, err = run(t, "settings", "set", "--display-name", "书房", "--dry-run", "--data-dir", dir)
	if err != nil || out != "dry run: 主屏名称改为 书房\n" {
		t.Fatalf("out = %q err = %v", out, err)
	}
	out, err = run(t, "settings", "get", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "display_name: 家里的服务器\n") {
		t.Fatalf("out = %q err = %v", out, err)
	}
}

func TestCLILayoutPlaceNew(t *testing.T) {
	dir := t.TempDir()
	if _, err := run(t, "app", "add", "--name", "Immich", "--url", "http://192.168.1.10:2283/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	// first place: the bare key
	if out, err := run(t, "layout", "place", "immich", "--size", "s", "--data-dir", dir); err != nil || !strings.HasPrefix(out, "applied") {
		t.Fatalf("place = %q err = %v", out, err)
	}
	// --new: a second instance with the # suffix
	out, err := run(t, "layout", "place", "immich", "--new", "--size", "m", "--index", "0", "--json", "--data-dir", dir)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Result struct {
			Items []struct {
				Key string `json:"key"`
			} `json:"items"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("json = %q (%v)", out, err)
	}
	if len(res.Result.Items) != 2 {
		t.Fatalf("items = %+v", res.Result.Items)
	}
	// --index 0 puts the new instance first; assert by key, not position.
	keys := map[string]bool{}
	for _, it := range res.Result.Items {
		keys[it.Key] = true
	}
	if !keys["app:immich"] {
		t.Fatalf("bare key missing: %+v", res.Result.Items)
	}
	suffixed := false
	for k := range keys {
		if regexp.MustCompile(`^app:immich#[a-z0-9]{8}$`).MatchString(k) {
			suffixed = true
		}
	}
	if !suffixed {
		t.Fatalf("no # instance key: %+v", res.Result.Items)
	}
	// the change carries the new-instance summary
	out, err = run(t, "change", "list", "--limit", "3", "--json", "--data-dir", dir)
	if err != nil || !strings.Contains(out, "再放置一个 Immich") {
		t.Fatalf("change list = %q err = %v", out, err)
	}
}

func TestCLIAgentDocsV1Sections(t *testing.T) {
	out, err := run(t, "agent-docs", "--data-dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"--static <path>", "the last 3 are kept",
		"Migration only:", "http://127.0.0.1:7700/bark",
		"app_set_meta", "app_add_link", "hearth app widget clear-crop <id> <name> --size s|m|l|xl",
		"## Size pages on the home screen (Hearth)",
		"## Integrations (Hearth)",
		"/w/_kit/kit.css",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	if strings.Contains(out, "Existing code that talks to a Bark server") {
		t.Error("the old migration bullet must be replaced")
	}
	// Nothing is promised ahead of the build: the old text spoke of a
	// cropping screen and a clickable preview that did not exist, of a draft
	// data shape, of a ctx=preview parameter no page sends, and of the canvas
	// as if a page were drawn to it as it is.
	for _, gone := range []string{
		"The user can crop a", "preview supports clicking and scrolling", "still being built",
		"a first draft, to be confirmed by the user", "low-frequency / daily refresh",
		"[&ctx=preview]", "no scrollbars or idle animations",
	} {
		if strings.Contains(out, gone) {
			t.Errorf("agent-docs still says %q", gone)
		}
	}
	// Widgets come from widget_set alone, on any app, and a call replaces the
	// whole declaration.
	for _, want := range []string{
		"Widgets are no longer declared through", "neither takes them any more",
		"A call replaces the whole declaration", "at most 8 widgets", "60–86400",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	// A page region: the agent registers the address, the user frames the
	// region, and the agent may only take one away.
	for _, want := range []string{
		"You register the address (url) and the", "The region is not yours to set", "region-<size>",
		"A size without one shows the", "the 16px strip", "X-Frame-Options or frame-ancestors",
		"15 seconds after it was asked for", "Never pass or guess a region",
		"widget_clear_crop (hearth app widget clear-crop <app_id>", "「嵌入地址变了，已有的框选不再保留」",
		"preview_only: true", "embed_self_forbidden", "已框选 s、m",
		"embed.remote_url (HTTPS)", "mixed-content blocking",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	// A template: fetched by Hearth, what the card shows without data, and
	// the shape as fixed.
	for _, want := range []string{
		"hearth serve fetches data_url when it starts", "carry no key or token", "redirects are not followed",
		"tried again after 15 seconds", "reloads after 12 seconds", "reloads after 60 seconds",
		"更新失败 · <time>", "widescreen xl layout", "two columns for metric", "two columns for list", "left bar and right column for status",
		"only on phone is xl drawn", "Data shape. Fields may be added, never renamed or removed.",
		`metric {"label":"…","value":"12","unit":"天","caption":"…","progress":0.8}`,
		`list   {"items":[{"title":"…","meta":"…","image":"https://…"}]}`,
		`status {"title":"…","states":[{"label":"…","state":"ok|warn|bad"}]}`,
		"/w/<app_id>/<name>?size=&device=&mode=",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	// A page: both ways of hosting, multi-file static serving, the kit,
	// and the logical canvas scaling.
	for _, want := range []string{
		"hosting=hearth", "hosting=app", "/hearth/widget/<name>", "last 3 versions are kept",
		`sandbox="allow-scripts"`, "GET /w/{app_id}/{name}/{path...}", `<base href="/w/{app_id}/{name}/">`,
		"relative paths (served from /w/{app_id}/{name}/<path>",
		"--t1, --t2", "--scrim / --plate", "--font, --pad and --hero",
		".w .wh .mini .meta .hero .capn .foot .bar .stats .spark .list .row .x .m",
		"m 436x212, l 436x436, xl 884x436", "436x436", "width: 100% or flex",
		"k = min(1, cardWidth / canvasWidth", "transform: scale(k), transform-origin: 0 0", "var(--pad)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	// The interactive preview: read in app_context.preview, looked at with
	// app_preview_check, set through app_set_meta.
	for _, want := range []string{
		"## The interactive preview (Hearth)", "app_context.preview", "preview.source",
		"default   no address", "external  an http(s) address outside Hearth", "hosted    a page Hearth hosts for the app",
		"app_preview_check (hearth app", "preview-check <id> [--from <origin>] [--json]) asks the page", "unreachable is no verdict",
		"app_set_meta preview_url and preview_orientation", "--preview-url <url> --preview-orientation auto|portrait|landscape",
		"preview_not_embeddable", "hearth app preview-check <id> [--from <origin>] [--json]   whether the page",
		"pass the origin the home screen is", "hearth app meta --preview-from <origin>, repeatable",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	// The checks on a hosted page, and what browsers measure.
	for _, want := range []string{
		"Checks on a page Hearth hosts", "on a dry run too",
		"lint <code> @ <file>:<line>：<message>。怎么改：<fix_hint>", "at most 50 lines",
		"hardcoded_color", "oversize_width", "oversize_height", "scrollbar",
		"external_font", "external_resource", "idle_animation",
		"are not checked", "it does not check again",
		"What browsers measure", "/w/_kit/kit.js", "embed page regions are neither injected",
		"scrollWidth - clientWidth (overflow_x)", "scrollHeight - clientHeight (overflow_y)",
		`postMessage (type: "hearth:widget-report")`, "POST /api/apps/{id}/widgets/{name}/reports",
		"desktop / tablet / phone", "throttled to at most once per minute per widget",
		"widget_reports (the latest report per size and", "task_check's measurement lines", "marked stale",
		"pointer-events: none", "Kit class quick reference", "Access-Control-Allow-Origin: null",
		"Completion checklist", "auth_kind",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("agent-docs lacks %q", want)
		}
	}
	// No leftover TODOs or stale single-file / template-xl claims remain.
	for _, gone := range []string{
		"TODO",
		"Hearth serves the entry page alone",
		"that does not work yet",
		"An xl\n     card is drawn with the l layout",
	} {
		if strings.Contains(out, gone) {
			t.Errorf("agent-docs still contains %q", gone)
		}
	}
}

func TestCLICommandsRegistered(t *testing.T) {
	paths := [][]string{
		{"app", "add"}, {"app", "meta"}, {"app", "widget", "set"}, {"app", "widget", "rm"}, {"app", "widget", "clear-crop"},
		{"app", "expose"}, {"app", "mute"},
		{"app", "rotate-key"}, {"app", "delete"}, {"app", "preview-check"},
		{"discover"}, {"discover", "scan"}, {"discover", "list"}, {"discover", "adopt"},
		{"notify", "recent"}, {"notify", "seen"},
		{"settings", "get"}, {"settings", "set"},
		{"service", "install"}, {"service", "uninstall"}, {"service", "status"},
		{"doctor"},
	}
	for _, p := range paths {
		out, err := run(t, append(p, "--help")...)
		if err != nil {
			t.Errorf("%s --help: %v", strings.Join(p, " "), err)
			continue
		}
		if !strings.Contains(out, "Usage:") {
			t.Errorf("%s --help = %q", strings.Join(p, " "), out)
		}
	}
	// layout place still exists and knows --new
	out, err := run(t, "layout", "place", "--help")
	if err != nil || !strings.Contains(out, "--new") {
		t.Fatalf("layout place --help = %q err = %v", out, err)
	}
}

// TestCLIWidgetSetDryRunCarriesThePlan: --dry-run goes the way the write
// goes and answers with what it would have recorded — the plan, in the
// --json output — while nothing is written.
func TestCLIWidgetSetDryRunCarriesThePlan(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(t.TempDir(), "preview.html")
	if err := os.WriteFile(page, []byte(`<!doctype html><html><body><p>Photos preview</p></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(t, "app", "add", "--name", "Photos", "--url", "http://192.168.1.10:2283/", "--data-dir", dir); err != nil {
		t.Fatal(err)
	}
	set := []string{"app", "widget", "set", "photos", "preview", "--source", "page", "--file", page, "--as-preview", "--data-dir", dir}

	out, err := run(t, append(append([]string{}, set...), "--dry-run")...)
	if err != nil || !strings.HasPrefix(out, "dry run: 配置 photos 的组件 preview\n") || strings.Count(out, "\n") != 2 {
		t.Fatalf("dry run = %q (%v)", out, err)
	}
	out, err = run(t, append(append([]string{}, set...), "--dry-run", "--json")...)
	var res struct {
		Status     string             `json:"status"`
		ChangeID   string             `json:"change_id"`
		PreviewURL string             `json:"preview_url"`
		Plan       *service.WritePlan `json:"plan"`
		Result     service.HomeApp    `json:"result"`
	}
	if err != nil || json.Unmarshal([]byte(out), &res) != nil {
		t.Fatalf("dry run --json = %q (%v)", out, err)
	}
	if res.Status != "dry_run" || res.ChangeID != "" || res.Plan == nil || res.Plan.NoChange || res.Plan.Kind != "app" || res.Plan.Target != "app:photos" {
		t.Fatalf("dry run --json: status %q, change %q, plan %+v", res.Status, res.ChangeID, res.Plan)
	}
	type snap struct {
		PreviewURL string               `json:"preview_url"`
		Widgets    []service.WidgetDecl `json:"widgets"`
	}
	var before, after snap
	if json.Unmarshal(res.Plan.Before, &before) != nil || json.Unmarshal(res.Plan.After, &after) != nil || len(after.Widgets) != 1 || after.Widgets[0].Name != "preview" || after.PreviewURL != "/w/photos/preview" || len(before.Widgets) != 0 || before.PreviewURL != "" {
		t.Fatalf("plan before %s\nplan after  %s", res.Plan.Before, res.Plan.After)
	}
	if res.Result.PreviewURL != "/w/photos/preview" {
		t.Fatalf("result.preview_url = %q, want the address the write would set", res.Result.PreviewURL)
	}
	// Nothing was written.
	if out, err := run(t, "app", "list", "--json", "--data-dir", dir); err != nil || strings.Contains(out, "preview") {
		t.Fatalf("the dry run stored something: %q (%v)", out, err)
	}

	// The write answers as before: applied, a change id, and no plan.
	out, err = run(t, append(append([]string{}, set...), "--json")...)
	if err != nil || !strings.Contains(out, `"status": "applied"`) || !strings.Contains(out, `"change_id"`) || strings.Contains(out, `"plan"`) {
		t.Fatalf("the write = %q (%v)", out, err)
	}
}

func TestCLIAppAddAndMetaExtended(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TEST_PLEX_TOKEN", "env-secret-5678")

	out, err := run(t, "app", "add",
		"--name", "Plex",
		"--local-url", "http://192.168.1.10:32400/",
		"--remote-url", "https://plex.example.ts.net/",
		"--preview-url", "http://192.168.1.10:32400/web",
		"--preview-orientation", "landscape",
		"--integration", "plex-api|http://192.168.1.10:32400|电影库|header|X-Plex-Token",
		"--integration-key-env", "plex-api=TEST_PLEX_TOKEN",
		"--agent", "openclaw",
		"--json",
		"--data-dir", dir,
	)
	if err != nil {
		t.Fatalf("app add: %v (%s)", err, out)
	}
	if strings.Contains(out, "env-secret-5678") {
		t.Fatalf("raw secret leaked in CLI output: %s", out)
	}
	var added service.HomeApp
	if err := json.Unmarshal([]byte(out), &added); err != nil {
		t.Fatalf("unmarshal added: %v (%s)", err, out)
	}
	if added.LocalURL != "http://192.168.1.10:32400/" || added.RemoteURL != "https://plex.example.ts.net/" ||
		added.PreviewURL != "http://192.168.1.10:32400/web" || added.PreviewOrientation != "landscape" {
		t.Fatalf("added = %+v", added)
	}

	// Update local-url, remote-url, and integration key via app meta.
	out, err = run(t, "app", "meta", "plex",
		"--local-url", "http://192.168.1.11:32400/",
		"--remote-url", "https://plex2.example.ts.net/",
		"--integration", "plex-api|http://192.168.1.11:32400|电影库|header|X-Plex-Token",
		"--integration-key", "plex-api=direct-secret-9999",
		"--agent", "openclaw",
		"--json",
		"--data-dir", dir,
	)
	if err != nil {
		t.Fatalf("app meta: %v (%s)", err, out)
	}
	if strings.Contains(out, "direct-secret-9999") {
		t.Fatalf("raw secret leaked in app meta output: %s", out)
	}
	if !strings.Contains(out, "http://192.168.1.11:32400/") || !strings.Contains(out, "https://plex2.example.ts.net/") {
		t.Fatalf("app meta did not update urls: %s", out)
	}
}
