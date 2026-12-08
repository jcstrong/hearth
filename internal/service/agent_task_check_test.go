package service

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// cleanPage passes lint: colours from the kit's variables, nothing external.
const cleanPage = `<!doctype html><html><head><style>.w{display:flex;color:var(--t1);min-width:0}</style></head><body><div class="w">hi</div></body></html>`

// dirtyPage collects two findings: a hardcoded colour and a scrollbar.
const dirtyPage = `<!doctype html><html><head><style>.w{color:#ff0000;overflow:auto}</style></head><body><div class="w">hi</div></body></html>`

// newTaskCheckServer stands in for `hearth serve` with a given status for
// hosted widget pages; /api/version always answers.
func newTaskCheckServer(t *testing.T, pageStatus int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/w/") {
			w.WriteHeader(pageStatus)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func upsertTaskWidget(t *testing.T, ui *UIService, appID, name, html string, sizes ...uikit.Size) {
	t.Helper()
	_, err := ui.UpsertWidget(context.Background(), AgentActor("openclaw"), appID, WidgetUpsertRequest{
		Name: name, Source: WidgetSourcePage, Sizes: sizes, Refresh: 60, HTML: html,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
}

// A fully passing check: clean lint, the hosted page answers, the key is
// held, a browser measured no overflow.
func TestAgentTaskCheckPass(t *testing.T) {
	ctx := context.Background()
	srv := newTaskCheckServer(t, http.StatusOK)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := newTaskTestSvc(t, "127.0.0.1:"+port, func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "plex", HostID: "local", Name: "Plex", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:32400/", CreatedAt: 1, UpdatedAt: 1,
			Integrations: `[{"name":"媒体服务器","url":"http://192.168.1.10:32400","auth_kind":"header","auth_name":"X-Token"}]`,
		}, "held-key-value")
	})
	upsertTaskWidget(t, ui, "plex", "status", cleanPage, uikit.SizeM)
	if _, err := ui.SaveWidgetReports(ctx, "plex", "status", []WidgetReportIn{{
		Size: "m", Device: "desktop", OverflowX: ptrInt(0), OverflowY: ptrInt(0), Empty: ptrBool(false),
	}}); err != nil {
		t.Fatal(err)
	}
	res, err := ui.AgentTaskCheck(ctx, "plex", "status")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fail || res.Summary != CheckStatePass || len(res.Waiting) != 0 {
		t.Fatalf("res = %+v", res)
	}
	for _, line := range res.Lines {
		if line.State == CheckStateFail || line.State == CheckStatePending {
			t.Fatalf("unexpected line %+v in %+v", line, res.Lines)
		}
	}
}

// Failures stack: lint findings, a dead hosted page and an overflowing
// measurement make three FAIL lines and a FAIL summary.
func TestAgentTaskCheckFail(t *testing.T) {
	ctx := context.Background()
	srv := newTaskCheckServer(t, http.StatusInternalServerError)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := newTaskTestSvc(t, "127.0.0.1:"+port, func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "nas", HostID: "local", Name: "NAS", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:5000/", CreatedAt: 1, UpdatedAt: 1,
		}, "")
	})
	upsertTaskWidget(t, ui, "nas", "status", dirtyPage, uikit.SizeM)
	if _, err := ui.SaveWidgetReports(ctx, "nas", "status", []WidgetReportIn{{
		Size: "m", Device: "desktop", OverflowX: ptrInt(12), OverflowY: ptrInt(0), Empty: ptrBool(false),
	}}); err != nil {
		t.Fatal(err)
	}
	res, err := ui.AgentTaskCheck(ctx, "nas", "status")
	if err != nil {
		t.Fatal(err)
	}
	if !res.Fail || res.Summary != CheckStateFail {
		t.Fatalf("res = %+v", res)
	}
	fails := 0
	for _, line := range res.Lines {
		if line.State != CheckStateFail {
			continue
		}
		fails++
	}
	// lint line + 2 findings + hosted page + measured = 5
	if fails != 5 {
		t.Fatalf("fail lines = %d in %+v", fails, res.Lines)
	}
	measured := ""
	for _, line := range res.Lines {
		if strings.HasPrefix(line.Text, "实测 m：") {
			measured = line.Text
		}
	}
	if !strings.Contains(measured, "横向溢出 12px") {
		t.Fatalf("measured line = %q in %+v", measured, res.Lines)
	}
}

// Waits are not failures: a key nobody filled and a page nobody measured
// leave PENDING lines and a summary that names them.
func TestAgentTaskCheckWaiting(t *testing.T) {
	ctx := context.Background()
	srv := newTaskCheckServer(t, http.StatusOK)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := newTaskTestSvc(t, "127.0.0.1:"+port, func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "nas", HostID: "local", Name: "NAS", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:5000/", CreatedAt: 1, UpdatedAt: 1,
			Integrations: `[{"name":"磁盘接口","url":"http://127.0.0.1:5001","auth_kind":"bearer"}]`,
		}, "")
	})
	upsertTaskWidget(t, ui, "nas", "status", cleanPage, uikit.SizeM)
	res, err := ui.AgentTaskCheck(ctx, "nas", "status")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fail {
		t.Fatalf("waits must not fail: %+v", res)
	}
	if res.Summary != "PASS（等待用户：密钥、实测）" {
		t.Fatalf("summary = %q", res.Summary)
	}
}

// A preview-only page has no card, so nothing measures it and that is not a
// wait; without an auth'd integration there is no key line at all.
func TestAgentTaskCheckPreviewOnly(t *testing.T) {
	ctx := context.Background()
	srv := newTaskCheckServer(t, http.StatusOK)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := newTaskTestSvc(t, "127.0.0.1:"+port, func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "nas", HostID: "local", Name: "NAS", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:5000/", CreatedAt: 1, UpdatedAt: 1,
		}, "")
	})
	upsertTaskWidget(t, ui, "nas", "preview", cleanPage)
	res, err := ui.AgentTaskCheck(ctx, "nas", "preview")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fail || res.Summary != CheckStatePass {
		t.Fatalf("res = %+v", res)
	}
	found := false
	for _, line := range res.Lines {
		found = found || strings.Contains(line.Text, "预览页不做卡片实测（CSP 允许弹窗，允许滚动）")
	}
	if !found {
		t.Fatalf("preview note missing in %+v", res.Lines)
	}
}

// A widget that does not exist stays an error.
func TestAgentTaskCheckUnknownWidget(t *testing.T) {
	ui, _ := newTaskTestSvc(t, "127.0.0.1:7700", func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "nas", HostID: "local", Name: "NAS", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:5000/", CreatedAt: 1, UpdatedAt: 1,
		}, "")
	})
	if _, err := ui.AgentTaskCheck(context.Background(), "nas", "nope"); err == nil {
		t.Fatal("expected not_found")
	}
}

func ptrInt(v int) *int    { return &v }
func ptrBool(v bool) *bool { return &v }

func TestAgentTaskCheckCLIIntegrationAndProfileReminder(t *testing.T) {
	ctx := context.Background()
	srv := newTaskCheckServer(t, http.StatusOK)
	_, port, err := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := newTaskTestSvc(t, "127.0.0.1:"+port, func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "dl", HostID: "local", Name: "DL", Kind: "service", Source: "cli",
			Owner: "user", Status: "active", URL: "http://127.0.0.1:5000/",
			Integrations: `[{"kind":"cli","name":"yt-dlp","target":"yt-dlp"}]`,
			CreatedAt:    1, UpdatedAt: 1,
		}, "")
	})
	upsertTaskWidget(t, ui, "dl", "preview", cleanPage)
	res, err := ui.AgentTaskCheck(ctx, "dl", "preview")
	if err != nil {
		t.Fatal(err)
	}
	if res.Fail || res.Summary != CheckStatePass || len(res.Waiting) != 0 {
		t.Fatalf("expected PASS without waiting on cli key, got %+v", res)
	}
	hasReminder := false
	for _, line := range res.Lines {
		if line.State == CheckStatePass && strings.Contains(line.Text, "档案提醒") && strings.Contains(line.Text, "守护服务") {
			hasReminder = true
		}
	}
	if !hasReminder {
		t.Fatalf("expected non-blocking profile reminder in %+v", res.Lines)
	}
}
