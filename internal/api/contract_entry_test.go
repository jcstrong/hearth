package api

import (
	"context"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// TestContractEntry checks the remaining V1 fixtures against the
// real handlers: candidates, scan, notifications, devices, DND, settings,
// diagnostics, icon library, write results, notify_key and the link/adopt
// HomeApp bodies (批次计划 S7 第 8 条).
func TestContractEntry(t *testing.T) {
	env := newV1Env(t)
	env.out.failOn("bad") // one failing device: notify-test still returns its result
	base := env.srv.URL
	ctx := context.Background()
	ms := time.Date(2026, 11, 16, 9, 30, 0, 0, time.Local).UnixMilli()

	// A service app with an exposure and a widget declaration.
	if _, err := env.svc.Apps.Publish(ctx, service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	ws := []service.WidgetDecl{{Name: "status", Sizes: []uikit.Size{"s", "m"}, Refresh: 600}}
	if _, err := env.svc.UI.SetMeta(ctx, service.ActorUser, "demo", service.AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}

	// bark_devices.json
	if _, err := env.svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY1234567890", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.Notify.AddDevice(ctx, "bad", "BADKEY0000000000000", ""); err != nil {
		t.Fatal(err)
	}
	code, body := get(t, base+"/api/notify/devices")
	if code != 200 {
		t.Fatalf("devices status = %d body = %s", code, body)
	}
	checkShape(t, "bark_devices.json", body)

	// dnd.json
	code, body = do(t, "PUT", base+"/api/notify/dnd", `{"enabled":true,"start":"00:30","end":"07:30"}`)
	if code != 200 {
		t.Fatalf("dnd put status = %d body = %s", code, body)
	}
	code, body = get(t, base+"/api/notify/dnd")
	if code != 200 {
		t.Fatalf("dnd status = %d body = %s", code, body)
	}
	checkShape(t, "dnd.json", body)

	// write_result.settings.json and settings.json
	code, body = do(t, "PUT", base+"/api/settings", `{"display_name":"家里的服务器","favicon":"lib:immich"}`)
	if code != 200 {
		t.Fatalf("settings put status = %d body = %s", code, body)
	}
	checkShape(t, "write_result.settings.json", body)
	code, body = get(t, base+"/api/settings")
	if code != 200 {
		t.Fatalf("settings status = %d body = %s", code, body)
	}
	checkShape(t, "settings.json", body)

	// notify_result.json: the test notification returns its result while one
	// device fails (mixed outlet delivery).
	code, body = post(t, base+"/api/apps/demo/notify-test")
	if code != 200 {
		t.Fatalf("notify-test status = %d body = %s", code, body)
	}
	checkShape(t, "notify_result.json", body)

	// notifications_recent.json (one delivered, one failed delivery)
	code, body = get(t, base+"/api/notifications/recent")
	if code != 200 {
		t.Fatalf("recent status = %d body = %s", code, body)
	}
	checkShape(t, "notifications_recent.json", body)

	// seen_result.json
	code, body = do(t, "POST", base+"/api/notifications/seen", `{"up_to_id":9999}`)
	if code != 200 {
		t.Fatalf("seen status = %d body = %s", code, body)
	}
	checkShape(t, "seen_result.json", body)

	// candidates.json (rows written straight to the table)
	rows := []store.CandidateRow{
		{ID: "port:18789", Source: "port", Port: 18789, Bind: "loopback",
			Name: "OpenClaw Gateway", Title: "OpenClaw Gateway", Process: "node",
			LocalURL: "http://127.0.0.1:18789/", RemoteURL: "https://box.ts.net:18789/", URL: "https://box.ts.net:18789/",
			FirstSeen: ms, LastSeen: ms},
		{ID: "docker:jellyfin:8096", Source: "docker", Port: 8096, Bind: "all",
			Name: "Jellyfin", Title: "Jellyfin", Container: "jellyfin", Image: "jellyfin/jellyfin:latest",
			IconSlug: "jellyfin", LocalURL: "http://127.0.0.1:8096/", URL: "http://box.ts.net:8096/",
			AppID: "jellyfin", FirstSeen: ms, LastSeen: ms},
	}
	if err := env.st.UpsertCandidates(ctx, ms, rows); err != nil {
		t.Fatal(err)
	}
	code, body = get(t, base+"/api/candidates")
	if code != 200 {
		t.Fatalf("candidates status = %d body = %s", code, body)
	}
	checkShape(t, "candidates.json", body)

	// scan_result.json (the fake discover source)
	code, body = post(t, base+"/api/discovery/scan")
	if code != 200 {
		t.Fatalf("scan status = %d body = %s", code, body)
	}
	checkShape(t, "scan_result.json", body)

	// home_app.link.json: the link creation and the adoption answers
	code, body = do(t, "POST", base+"/api/apps/link", `{"name":"Immich","url":"http://192.168.1.10:2283/"}`)
	if code != 201 {
		t.Fatalf("link status = %d body = %s", code, body)
	}
	checkShape(t, "home_app.link.json", body)
	code, body = post(t, base+"/api/candidates/port:18789/adopt")
	if code != 201 {
		t.Fatalf("adopt status = %d body = %s", code, body)
	}
	checkShape(t, "home_app.link.json", body)

	// write_result.home_app.json
	code, body = do(t, "PUT", base+"/api/apps/demo/meta", `{"description":"demo"}`)
	if code != 200 {
		t.Fatalf("meta status = %d body = %s", code, body)
	}
	checkShape(t, "write_result.home_app.json", body)

	// notify_key.json
	code, body = post(t, base+"/api/apps/demo/notify-key")
	if code != 200 {
		t.Fatalf("notify-key status = %d body = %s", code, body)
	}
	checkShape(t, "notify_key.json", body)

	// diagnostics.json (tailscale, discovery and the outlet are all faked)
	code, body = get(t, base+"/api/diagnostics")
	if code != 200 {
		t.Fatalf("diagnostics status = %d body = %s", code, body)
	}
	checkShape(t, "diagnostics.json", body)

	// iconlib.json
	code, body = get(t, base+"/api/iconlib?q=imm")
	if code != 200 {
		t.Fatalf("iconlib status = %d body = %s", code, body)
	}
	checkShape(t, "iconlib.json", body)
}
