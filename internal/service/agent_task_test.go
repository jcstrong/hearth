package service

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// The briefings are fixtures: renderTaskOpen is a pure function of its input,
// so the golden files pin the exact wording. The package-wide -update flag
// (declared in widget_template_test.go) rewrites them after a deliberate
// wording change.

// goldenTaskInput is what differs between the golden scenarios.
type goldenTaskInput struct {
	appID   string
	kind    string
	task    string
	size    uikit.Size
	via     string
	workdir string
	widgets string // stored widgets JSON
	integr  string // stored integrations JSON
	secrets map[string]string
	checks  map[string]WidgetCheck
}

func renderGolden(t *testing.T, g goldenTaskInput, preview PreviewState) string {
	t.Helper()
	widgets := parseWidgets(g.widgets)
	integr := parseIntegrations(g.integr)
	for i := range integr {
		if sec := g.secrets[integr[i].Name]; sec != "" {
			integr[i].KeyHint = hintOfSecret(sec)
		}
	}
	app := App{
		ID: g.appID, Kind: g.kind, Name: g.appID, Health: "up",
		URL: "http://192.168.1.10:8080/", LocalURL: "http://127.0.0.1:8080/",
		Workdir: g.workdir, Widgets: g.widgets, Integrations: g.integr, PreviewURL: preview.URL,
	}
	via := g.via
	if via == "" {
		via = "cli"
	}
	in := taskOpenInput{
		appID: g.appID, app: &app, task: g.task, size: g.size,
		widgets: widgets, widgetChecks: g.checks, integrations: integr, preview: preview,
		base: "http://127.0.0.1:7700", serveUp: true,
		exe: "/usr/local/bin/hearth", via: via,
	}
	in.canvasW, in.canvasH = taskCanvas(g.task, g.size, preview)
	return renderTaskOpen(in)
}

func TestAgentTaskOpenGolden(t *testing.T) {
	secret := "plex-token-secret-value"
	cases := []struct {
		name    string
		input   goldenTaskInput
		preview PreviewState
	}{
		{
			name: "link_widget_m_no_integration",
			input: goldenTaskInput{
				appID: "weather", kind: "link", task: TaskWidget, size: uikit.SizeM,
			},
		},
		{
			name: "link_widget_l_integration_no_key",
			input: goldenTaskInput{
				appID: "nas", kind: "link", task: TaskWidget, size: uikit.SizeL,
				integr: `[{"name":"控制接口","url":"http://127.0.0.1:9090","note":"外部控制","auth_kind":"bearer"}]`,
			},
		},
		{
			name: "link_widget_l_integration_key_held",
			input: goldenTaskInput{
				appID: "plex", kind: "link", task: TaskWidget, size: uikit.SizeL,
				widgets: `[{"name":"status","source":"page","sizes":["m"],"refresh":60,"page":{"hosting":"hearth","version":1}}]`,
				integr:  `[{"name":"媒体服务器","url":"http://192.168.1.10:32400","auth_kind":"header","auth_name":"X-Token"}]`,
				secrets: map[string]string{"媒体服务器": secret},
			},
		},
		{
			name: "service_widget_m_with_workdir",
			input: goldenTaskInput{
				appID: "nas-files", kind: "service", task: TaskWidget, size: uikit.SizeM,
				workdir: "/home/user/apps/nas-files",
			},
		},
		{
			name: "builtin_widget_m",
			input: goldenTaskInput{
				appID: "system", kind: "builtin", task: TaskWidget, size: uikit.SizeM,
			},
		},
		{
			name: "link_preview",
			input: goldenTaskInput{
				appID: "weather", kind: "link", task: TaskPreview, size: uikit.SizeM,
			},
		},
		{
			name: "link_adapt",
			input: goldenTaskInput{
				appID: "weather", kind: "link", task: TaskAdapt, size: uikit.SizeM,
			},
		},
		{
			name: "link_widget_m_mcp",
			input: goldenTaskInput{
				appID: "weather", kind: "link", task: TaskWidget, size: uikit.SizeM, via: "mcp",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := renderGolden(t, tc.input, tc.preview)
			path := filepath.Join("testdata", "agent_task", tc.name+".txt")
			if *updateGolden {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("golden file: %v (run with -update to write it)", err)
			}
			if got != string(want) {
				t.Fatalf("briefing changed:\n--- want (%s) ---\n%s\n--- got ---\n%s", path, want, got)
			}
		})
	}
}

// The key never appears in a briefing: not the secret value, not in the JSON.
func TestAgentTaskOpenNeverShowsKey(t *testing.T) {
	secret := "super-secret-token-value"
	res := renderGolden(t, goldenTaskInput{
		appID: "plex", kind: "link", task: TaskWidget, size: uikit.SizeM,
		integr:  `[{"name":"媒体服务器","url":"http://192.168.1.10:32400","auth_kind":"header","auth_name":"X-Token"}]`,
		secrets: map[string]string{"媒体服务器": secret},
	}, PreviewState{})
	if strings.Contains(res, secret) {
		t.Fatal("the briefing contains the secret")
	}
	if !strings.Contains(res, "密钥已由 Hearth 代持") {
		t.Fatal("the briefing should say the key is held by Hearth")
	}
}

// newTaskTestSvc pins everything the briefing reads: the binary path, the
// listen address and a store seeded with one app.
func newTaskTestSvc(t *testing.T, listen string, seed func(ctx context.Context, st *store.Store)) (*UIService, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{
		Store: st, DataDir: dir,
		// The CLI passes the listen address as both: NotifyBase is what
		// addresses() falls back to, SelfListen what self checks use.
		NotifyBase: "http://" + listen, SelfListen: listen, SelfExe: "/usr/local/bin/hearth",
		Now: func() time.Time { return time.Unix(1000, 0) },
	})
	if seed != nil {
		seed(context.Background(), st)
	}
	return svc.UI, st
}

func seedTaskApp(t *testing.T, st *store.Store, app store.App, secret string) {
	t.Helper()
	ctx := context.Background()
	if err := st.InsertApp(ctx, app); err != nil {
		t.Fatal(err)
	}
	if secret != "" {
		if err := st.WithTx(ctx, func(tx *store.Tx) error {
			return tx.PutIntegrationSecret(ctx, app.ID, "媒体服务器", secret, 1)
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// AgentTaskOpen wiring: the live probe decides the first line, the facts come
// from the store, and a missing app is an error.
func TestAgentTaskOpenWiring(t *testing.T) {
	ctx := context.Background()
	seed := func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
		}, "")
	}

	// Serve up: an httptest server standing in for `hearth serve`.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	up, _ := newTaskTestSvc(t, "127.0.0.1:"+port, seed)
	res, err := up.AgentTaskOpen(ctx, "weather", TaskWidget, uikit.SizeM, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if !res.ServeUp {
		t.Fatalf("serve should be up at %s", res.ServeAddr)
	}
	if !strings.HasPrefix(res.Text, "# Hearth 任务") {
		t.Fatalf("first line should be the title, got %q", res.Text[:40])
	}

	// Serve down: nothing listens on the pinned address.
	down, _ := newTaskTestSvc(t, "127.0.0.1:7700", seed)
	res, err = down.AgentTaskOpen(ctx, "weather", TaskWidget, uikit.SizeM, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if res.ServeUp {
		t.Fatal("serve should be down")
	}
	if !strings.HasPrefix(res.Text, "hearth serve 没有在 http://127.0.0.1:7700 运行") {
		t.Fatalf("first line should name the dead server, got %q", res.Text[:60])
	}

	// Facts from the store: the integration and its held key show up.
	plexSeed := func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "plex", HostID: "local", Name: "Plex", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:32400/", CreatedAt: 1, UpdatedAt: 1,
			Integrations: `[{"name":"媒体服务器","url":"http://192.168.1.10:32400","auth_kind":"header","auth_name":"X-Token"}]`,
		}, "plex-secret-1234")
	}
	plex, _ := newTaskTestSvc(t, "127.0.0.1:7700", plexSeed)
	res, err = plex.AgentTaskOpen(ctx, "plex", TaskWidget, uikit.SizeM, "cli")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Text, "密钥已由 Hearth 代持") || strings.Contains(res.Text, "plex-secret-1234") {
		t.Fatal("the briefing should show the hint, never the key")
	}

	// A missing app stays an error.
	if _, err := up.AgentTaskOpen(ctx, "nope", TaskWidget, uikit.SizeM, "cli"); err == nil {
		t.Fatal("expected not_found")
	}
}

// Names go into the briefing's URLs percent-encoded and the curl line comes
// out quoted, so a paste into a shell survives a space or a Chinese name.
func TestAgentTaskOpenEscapesNames(t *testing.T) {
	res := renderGolden(t, goldenTaskInput{
		appID: "weather pro", kind: "link", task: TaskWidget, size: uikit.SizeM,
		integr: `[{"name":"Weather API","url":"http://192.168.1.10:8080/api"}]`,
	}, PreviewState{})
	if !strings.Contains(res, `curl -s 'http://127.0.0.1:7700/api/apps/weather%20pro/integrations/Weather%20API/proxy/<path>'`) {
		t.Fatalf("step 2 not escaped and quoted:\n%.400s", res)
	}
	res = renderGolden(t, goldenTaskInput{
		appID: "weather", kind: "link", task: TaskWidget, size: uikit.SizeM,
		integr: `[{"name":"天气接口","url":"http://192.168.1.10:8080/api"}]`,
	}, PreviewState{})
	if !strings.Contains(res, "integrations/%E5%A4%A9%E6%B0%94%E6%8E%A5%E5%8F%A3/proxy/") {
		t.Fatalf("Chinese integration name not escaped:\n%.400s", res)
	}
}

func TestAgentTaskOpenInjectsLintAndOverflowStatus(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTaskTestSvc(t, "127.0.0.1:7700", func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", CreatedAt: 1, UpdatedAt: 1,
		}, "")
	})
	if _, err := svc.UpsertWidget(ctx, AgentActor("openclaw"), "weather", WidgetUpsertRequest{
		Name: "status-m", Source: "page", Sizes: []uikit.Size{uikit.SizeM}, Refresh: 60,
		HTML: `<!doctype html><html><head><style>.a{color:#ff0000}</style></head><body><div class="a">x</div></body></html>`,
	}, false); err != nil {
		t.Fatal(err)
	}
	ox, oy, empty := 0, 14, false
	if _, err := svc.SaveWidgetReports(ctx, "weather", "status-m", []WidgetReportIn{{
		Size: "m", Device: "desktop", Viewport: "436x212",
		OverflowX: &ox, OverflowY: &oy, Empty: &empty,
	}}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.AgentTaskOpen(ctx, "weather", TaskWidget, uikit.SizeM, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"lint 1 条", "纵向溢出 14px", "widget_shoot(", "task_check("} {
		if !strings.Contains(res.Text, want) {
			t.Fatalf("task_open missing %q:\n%s", want, res.Text)
		}
	}

	// CLI path orders data discovery (step 1) -> scaffold (step 2) -> design note
	// (step 3) -> widget shoot (step 5) -> task check (step 6).
	cliRes, err := svc.AgentTaskOpen(ctx, "weather", TaskWidget, uikit.SizeM, "cli")
	if err != nil {
		t.Fatal(err)
	}
	dataIdx := strings.Index(cliRes.Text, "1. 探查并登记数据来源：")
	scaffoldIdx := strings.Index(cliRes.Text, "2. 起步页（")
	designIdx := strings.Index(cliRes.Text, "3. 设计定稿（")
	shootIdx := strings.Index(cliRes.Text, "5. 真实渲染与视觉自检（推荐）：")
	checkIdx := strings.Index(cliRes.Text, "6. 校验收口：")
	if dataIdx < 0 || scaffoldIdx <= dataIdx || designIdx <= scaffoldIdx || shootIdx <= designIdx || checkIdx <= shootIdx {
		t.Fatalf("CLI steps out of expected order:\n%s", cliRes.Text)
	}

	// Preview task omits the card-only button prohibition, includes its own design
	// note after data inspection, and keeps preview scroll/layout guidance.
	prevRes, err := svc.AgentTaskOpen(ctx, "weather", TaskPreview, uikit.SizeM, "cli")
	if err != nil {
		t.Fatal(err)
	}
	for _, unwanted := range []string{"克制与可读底线", "严禁放 `<button>"} {
		if strings.Contains(prevRes.Text, unwanted) {
			t.Fatalf("preview task_open should not contain %q:\n%s", unwanted, prevRes.Text)
		}
	}
	for _, want := range []string{"3. 设计定稿（", "设计与滚动分区"} {
		if !strings.Contains(prevRes.Text, want) {
			t.Fatalf("preview task_open missing %q:\n%s", want, prevRes.Text)
		}
	}
}

func TestAgentTaskOpenAndCheckWithTickets(t *testing.T) {
	svc, st := newUITest(t)
	svc.d.DataDir = t.TempDir()
	svc.d.SelfExe = "/usr/local/bin/hearth"
	svc.d.Hostname = func() string { return "box" }
	ctx := context.Background()

	seedV1App(t, st, store.App{
		ID: "weather", HostID: "local", Name: "天气", Kind: "link", Source: "link",
		Owner: "user", Status: "active", URL: "http://192.168.1.10:8080/", LocalURL: "http://127.0.0.1:8080/",
		CreatedAt: 1, UpdatedAt: 1,
	})
	if _, err := svc.UpsertWidget(ctx, AgentActor("openclaw"), "weather", WidgetUpsertRequest{
		Name: "status-m", Source: "page", Sizes: []uikit.Size{uikit.SizeM}, Refresh: 60,
		HTML: "<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class=\"w\">ok</div></body></html>",
	}, false); err != nil {
		t.Fatal(err)
	}

	inst := TicketInstanceCode("box")
	wt, err := EncodeTicket(Ticket{Task: TaskWidget, Size: uikit.SizeM, Instance: inst, AppID: "weather"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.AgentTaskOpenTicket(ctx, wt, "mcp")
	if err != nil {
		t.Fatal(err)
	}
	if res.Ticket != wt || res.App != "weather" || res.Task != TaskWidget || res.Size != "m" {
		t.Fatalf("ticket open result = %+v", res)
	}
	if !strings.Contains(res.Text, "app_id: weather") {
		t.Fatalf("ticket open text missing app_id:\n%s", res.Text)
	}

	// Wrong instance code -> ticket_wrong_instance
	otherInst := TicketInstanceCode("other-host")
	wrongTicket, err := EncodeTicket(Ticket{Task: TaskWidget, Size: uikit.SizeM, Instance: otherInst, AppID: "weather"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AgentTaskOpenTicket(ctx, wrongTicket, "cli"); errCode(err) != "ticket_wrong_instance" {
		t.Fatalf("wrong instance err = %v", err)
	}

	// Corrupt ticket -> invalid_ticket
	if _, err := svc.AgentTaskOpen(ctx, "HT1-WM-0000-0000-0000", "", "", "cli"); errCode(err) != "invalid_ticket" {
		t.Fatalf("corrupt ticket err = %v", err)
	}

	// Publish ticket -> host facts + existing app/port list + publish rules
	pt, err := EncodeTicket(Ticket{Task: TaskPublish, Instance: inst})
	if err != nil {
		t.Fatal(err)
	}
	pubRes, err := svc.AgentTaskOpen(ctx, pt, "", "", "cli")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"新建并发布网页应用", "已有应用 ID（勿重名）：weather", "已登记本机端口（请避开）：8080", "127.0.0.1:<port>"} {
		if !strings.Contains(pubRes.Text, want) {
			t.Fatalf("publish briefing missing %q:\n%s", want, pubRes.Text)
		}
	}

	// TaskCheck accepts widget ticket and rejects publish ticket
	if _, err := svc.AgentTaskCheck(ctx, wt, "status-m"); err != nil {
		t.Fatalf("AgentTaskCheck with ticket: %v", err)
	}
	if _, err := svc.AgentTaskCheck(ctx, pt, "status-m"); errCode(err) != "invalid_argument" {
		t.Fatalf("AgentTaskCheck with publish ticket err = %v", err)
	}

	// Icon ticket -> current icon/theme facts + SVG/appearance instructions
	it, err := EncodeTicket(Ticket{Task: TaskIcon, Instance: inst, AppID: "weather"})
	if err != nil {
		t.Fatal(err)
	}
	iconRes, err := svc.AgentTaskOpen(ctx, it, "", "", "mcp")
	if err != nil {
		t.Fatal(err)
	}
	if iconRes.Task != TaskIcon || iconRes.App != "weather" || iconRes.Ticket != it {
		t.Fatalf("icon ticket open result = %+v", iconRes)
	}
	for _, want := range []string{"制作并设置应用图标", "当前图标：", "当前主屏主题：", "64 KB", "app_set_appearance("} {
		if !strings.Contains(iconRes.Text, want) {
			t.Fatalf("icon briefing missing %q:\n%s", want, iconRes.Text)
		}
	}
}
