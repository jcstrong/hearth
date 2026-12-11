package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// newContractServer opens a store and an HTTP server on top of it for the
// S2 contract shape tests.
func newContractServer(t *testing.T) (*store.Store, *service.Services, *httptest.Server) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	clock := time.Date(2026, 11, 16, 9, 0, 0, 0, time.Local)
	svc := service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: &fakeOutlet{},
		Prober: prober{5111: netprobe.Loopback},
		NewKey: func() string { return "k7f2examplekeyexamplekeyexample" },
		Now:    func() time.Time { return clock },
		// The agent prompt spells this out verbatim; pinned so the fixture
		// and the mock's copy of the template stay comparable.
		SelfExe:  "/usr/local/bin/hearth",
		Hostname: func() string { return "home-server" },
	})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return st, svc, srv
}

// TestContractLayout seeds a saved layout with two instances of one app plus a
// spacer and checks GET /api/layouts/desktop-horizontal against the fixture.
func TestContractLayout(t *testing.T) {
	st, svc, srv := newContractServer(t)
	ctx := context.Background()
	for _, a := range []store.App{
		{ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Owner: "openclaw", Source: "mcp", Status: "active", CreatedAt: 1, UpdatedAt: 1},
		{ID: "immich", HostID: "local", Name: "Immich", Kind: "link", Source: "discovered", Owner: "user", Status: "active", CreatedAt: 2, UpdatedAt: 2},
	} {
		if err := st.InsertApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.UI.SaveLayout(ctx, service.ActorUser, service.LayoutDesktopHorizontal, service.SaveLayoutReq{
		BaseVersion: 0,
		Items: []uikit.Item{
			{Key: "app:jjz", Kind: uikit.KindApp, AppID: "jjz", Size: uikit.SizeM},
			{Key: "spacer:ab12cd34", Kind: uikit.KindSpacer, Size: uikit.SizeS},
			{Key: "app:jjz#k3m9q2x7", Kind: uikit.KindApp, AppID: "jjz", Size: uikit.SizeIcon},
			{Key: "app:immich", Kind: uikit.KindApp, AppID: "immich", Size: uikit.SizeIcon},
		},
		Hidden: []string{},
	}); err != nil {
		t.Fatal(err)
	}

	code, body := get(t, srv.URL+"/api/layouts/desktop-horizontal")
	if code != 200 {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var l service.Layout
	if err := json.Unmarshal(body, &l); err != nil {
		t.Fatalf("body = %s (%v)", body, err)
	}
	if len(l.Items) != 4 || len(l.Placements) != 4 {
		t.Fatalf("layout = %s", body)
	}
	checkShape(t, "layout.multi.json", body)
}

// TestContractAppContext publishes jjz with declarations, a mute and an
// exposure, then checks GET /api/apps/jjz/context against the fixture.
func TestContractAppContext(t *testing.T) {
	_, svc, srv := newContractServer(t)
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, service.PublishRequest{
		Name: "进京证管家", ID: "jjz", Port: 5111, Description: "证件到期提醒",
		Workdir: "/home/user/apps/jjz", Owner: "openclaw", Source: "mcp",
	}); err != nil {
		t.Fatal(err)
	}
	ws := []service.WidgetDecl{{Name: "status", Sizes: []uikit.Size{"s", "m"}, Refresh: 600}}
	if _, err := svc.UI.SetMeta(ctx, service.ActorUser, "jjz", service.AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}
	ins := []service.Integration{{Name: "高德地图 API", URL: "https://restapi.amap.com/v3", Note: "查路线"}}
	if _, err := svc.UI.SetMeta(ctx, service.ActorUser, "jjz", service.AppMetaPatch{Integrations: &ins}, false); err != nil {
		t.Fatal(err)
	}
	until := time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local).UnixMilli()
	if _, err := svc.Apps.Mute(ctx, "jjz", &until); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.SaveLayout(ctx, service.ActorUser, service.LayoutDesktopHorizontal, service.SaveLayoutReq{
		BaseVersion: 0,
		Items: []uikit.Item{
			{Key: "app:jjz", Kind: uikit.KindApp, AppID: "jjz", Size: uikit.SizeM},
			{Key: "app:jjz#k3m9q2x7", Kind: uikit.KindApp, AppID: "jjz", Size: uikit.SizeIcon},
		},
		Hidden: []string{},
	}); err != nil {
		t.Fatal(err)
	}

	code, body := get(t, srv.URL+"/api/apps/jjz/context")
	if code != 200 {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var c service.AppContext
	if err := json.Unmarshal(body, &c); err != nil {
		t.Fatalf("body = %s (%v)", body, err)
	}
	if c.Exposure == nil || c.Notify.KeyHint == "" || c.CreatedAt == 0 {
		t.Fatalf("context = %s", body)
	}
	checkShape(t, "app_context.json", body)
}

// TestContractSystemInfo sets a display name and checks GET /api/system/info.
func TestContractSystemInfo(t *testing.T) {
	st, _, srv := newContractServer(t)
	ctx := context.Background()
	if err := st.WithTx(ctx, func(tx *store.Tx) error {
		return tx.PutSetting(ctx, "ui.display_name", "家里的服务器")
	}); err != nil {
		t.Fatal(err)
	}

	code, body := get(t, srv.URL+"/api/system/info")
	if code != 200 {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var info service.SystemInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatalf("body = %s (%v)", body, err)
	}
	if info.DisplayName != "家里的服务器" || info.Hostname == "" {
		t.Fatalf("info = %s", body)
	}
	checkShape(t, "system_info.json", body)
}
