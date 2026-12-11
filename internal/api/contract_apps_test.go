package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// TestContractHomeApps seeds one service, one link and one static app and
// checks each element of GET /api/ui/apps against its contract fixture
// (M4 批次计划 S1 第 16 条).
func TestContractHomeApps(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := time.Date(2026, 11, 16, 9, 0, 0, 0, time.Local)
	tick := func() { clock = clock.Add(time.Second) }
	fo := &fakeOutlet{}
	svc := service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: fo,
		Prober: prober{5111: netprobe.Loopback},
		NewKey: func() string { return "testkey" },
		Now:    func() time.Time { return clock },
	})
	ctx := context.Background()

	// service app (publish still writes kind 'app'; appKind maps it)
	if _, err := svc.Apps.Publish(ctx, service.PublishRequest{
		Name: "进京证管家", ID: "jjz", Port: 5111, Description: "证件到期提醒", Source: "mcp",
	}); err != nil {
		t.Fatal(err)
	}
	ws := []service.WidgetDecl{{Name: "status", Sizes: []uikit.Size{"s", "m"}, Refresh: 600}}
	if _, err := svc.UI.SetMeta(ctx, service.ActorUser, "jjz", service.AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}
	until := clock.Add(time.Hour).UnixMilli()
	if _, err := svc.Apps.Mute(ctx, "jjz", &until); err != nil {
		t.Fatal(err)
	}
	tick()

	// link app
	if _, err := svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{
		Name: "Immich", URL: "http://box.tailnet-name.ts.net:2283/",
	}); err != nil {
		t.Fatal(err)
	}
	tick()

	// static app (raw row: static publishing arrives in S3)
	if err := st.InsertApp(ctx, store.App{
		ID: "daily", HostID: "local", Name: "家庭日报", Description: "每天 8 点生成", Kind: "static",
		LocalURL: "http://127.0.0.1:17800/", RemoteURL: "https://box.tailnet-name.ts.net:17800/",
		Owner: "openclaw", Source: "cli", Status: "active",
		Widgets:   `[{"name":"today","sizes":["m","l"],"refresh":0}]`,
		CreatedAt: clock.Unix(), UpdatedAt: clock.Unix(),
	}); err != nil {
		t.Fatal(err)
	}

	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	code, body := get(t, srv.URL+"/api/ui/apps")
	if code != 200 {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var apps []json.RawMessage
	if err := json.Unmarshal(body, &apps); err != nil {
		t.Fatalf("body = %s (%v)", body, err)
	}
	if len(apps) != 3 {
		t.Fatalf("want 3 apps, got %d: %s", len(apps), body)
	}
	fixtures := []string{"home_app.service.json", "home_app.link.json", "home_app.static.json"}
	for i, fx := range fixtures {
		checkShape(t, fx, apps[i])
	}
}

// TestContractAgentPrompt checks GET /api/apps/jjz/agent-prompt against the
// fixture word for word: the text is the whole hand-off to the agent, and
// the mock's copy of the template is compared with the same fixture on the
// web side.
func TestContractAgentPrompt(t *testing.T) {
	_, svc, srv := newContractServer(t)
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, service.PublishRequest{Name: "进京证管家", ID: "jjz", Port: 5111}); err != nil {
		t.Fatal(err)
	}
	raw, err := contractFS.ReadFile("testdata/contract/agent_prompt.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var want struct {
		WidgetM string `json:"widget_m"`
		Adapt   string `json:"adapt"`
		Icon    string `json:"icon"`
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ query, wantText string }{
		{"?task=widget&size=m", want.WidgetM},
		{"?task=widget", want.WidgetM}, // the size defaults to m
		{"?task=adapt", want.Adapt},
		{"?task=icon", want.Icon},
		{"", want.Adapt}, // no task is the adapt one
	} {
		code, body := get(t, srv.URL+"/api/apps/jjz/agent-prompt"+tc.query)
		if code != 200 || string(body) != tc.wantText {
			t.Errorf("%s: status %d, body %q", tc.query, code, body)
		}
	}

	// An unknown task, an unknown size and an unknown app are flat errors.
	for _, tc := range []struct{ query, code string }{
		{"?task=other", "invalid_argument"},
		{"?task=widget&size=xxl", "invalid_size"},
	} {
		code, body := get(t, srv.URL+"/api/apps/jjz/agent-prompt"+tc.query)
		if code == 200 || !strings.Contains(string(body), tc.code) {
			t.Errorf("%s: status %d, body %s", tc.query, code, body)
		}
	}
	code, body := get(t, srv.URL+"/api/apps/nope/agent-prompt")
	if code == 200 || !strings.Contains(string(body), "app_not_found") {
		t.Errorf("unknown app: status %d, body %s", code, body)
	}
}
