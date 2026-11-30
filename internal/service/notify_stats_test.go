package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/outlet"
)

// The device list says per device how much it was sent in the last seven
// days and when it took its last one; what was sent before then is no longer
// counted but its moment stays.
func TestDevicesSayHowMuchTheyWereSent(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	if _, err := e.svc.Notify.AddDevice(ctx, "tablet", "TABLETKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	e.fo.fail = map[string]error{"tablet": errors.New("tablet is offline")}
	*e.now = at(12, 0)
	for i := 0; i < 3; i++ {
		if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "n"}); err != nil {
			t.Fatal(err)
		}
	}
	devs, err := e.svc.Notify.ListDevices(ctx)
	if err != nil || len(devs) != 2 {
		t.Fatalf("devices = %+v (%v)", devs, err)
	}
	if devs[0] != (DeviceInfo{Name: "iphone", Server: outlet.DefaultServer, KeyHint: "DEVI", Sent7d: 3, LastAt: at(12, 0).UnixMilli()}) {
		t.Errorf("iphone = %+v", devs[0])
	}
	if devs[1] != (DeviceInfo{Name: "tablet", Server: outlet.DefaultServer, KeyHint: "TABL"}) {
		t.Errorf("tablet (nothing accepted) = %+v", devs[1])
	}
	*e.now = at(12, 0).AddDate(0, 0, 8)
	if devs, err = e.svc.Notify.ListDevices(ctx); err != nil || devs[0].Sent7d != 0 || devs[0].LastAt != at(12, 0).UnixMilli() {
		t.Errorf("iphone eight days later = %+v (%v), want no count and the same last moment", devs[0], err)
	}
}

// One Bark device gets its test push on its own: the others are not asked,
// quiet hours do not apply, and the history does not change.
func TestOneBarkDeviceCanBeTestedOnItsOwn(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	if _, err := e.svc.Notify.AddDevice(ctx, "tablet", "TABLETKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	*e.now = at(3, 0)
	before := len(e.fo.sent)
	res, err := e.svc.Notify.TestDevice(ctx, "tablet")
	if err != nil || res != (DeliveryResult{Device: "tablet", Status: "ok", Attempts: 1}) {
		t.Fatalf("test push to tablet = %+v (%v)", res, err)
	}
	if len(e.fo.sent) != before+1 || e.fo.last().Device != "tablet" || e.fo.last().Msg.Level != "active" || e.fo.last().Msg.Title != "Hearth 测试通知" {
		t.Errorf("outlet got %+v, want one active test push to tablet only", e.fo.sent[before:])
	}
	if e.fo.calls["iphone"] != 0 {
		t.Errorf("iphone was asked %d times", e.fo.calls["iphone"])
	}
	if list, _ := e.svc.Notify.List(ctx, "", 10); len(list) != 0 {
		t.Errorf("the test push is in the history: %+v", list)
	}
	if devs, _ := e.svc.Notify.ListDevices(ctx); devs[0].Sent7d != 0 || devs[0].LastAt != 0 {
		t.Errorf("a test push counts as sent: %+v", devs[0])
	}
	if _, err := e.svc.Notify.TestDevice(ctx, "watch"); code(err) != "not_found" {
		t.Errorf("unknown device: err = %v, want not_found", err)
	}
	// A device that refuses says so. This refusal is not one worth a second
	// try, so it is tried once.
	e.fo.fail = map[string]error{"tablet": errors.New("tablet is offline")}
	if res, err := e.svc.Notify.TestDevice(ctx, "tablet"); err != nil || res.Status != "failed" || res.Attempts != 1 || !strings.Contains(res.Error, "tablet is offline") {
		t.Errorf("refused test push = %+v (%v)", res, err)
	}
}

// The reminder at the top of the notification settings names the way and the
// device that failed.
func TestRecentNamesTheWayAndTheDeviceThatFailed(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	if _, err := e.svc.Notify.AddDevice(ctx, "tablet", "TABLETKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	e.fo.fail = map[string]error{"tablet": errors.New("tablet is offline")}
	*e.now = at(12, 0)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"}); err != nil {
		t.Fatal(err)
	}
	recent, err := e.svc.Notify.Recent(ctx, 10)
	if err != nil || !recent.Outlet.Configured {
		t.Fatalf("recent = %+v (%v)", recent, err)
	}
	if want := (OutletFailure{At: at(12, 0).UnixMilli(), Error: "tablet is offline", Outlet: "bark", Device: "tablet"}); recent.Outlet.LastFailure == nil || *recent.Outlet.LastFailure != want {
		t.Errorf("last failure = %+v, want %+v", recent.Outlet.LastFailure, want)
	}
	// The key never is in what is shown.
	raw, _ := json.Marshal(recent)
	if strings.Contains(string(raw), "TABLETKEY") {
		t.Error("a device key is in the recent notifications")
	}
}

// An app says how many of its notifications are in the history of the last
// seven days and when its newest one came, in the list and on its own.
func TestAppsSayHowMuchTheyNotified(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	*e.now = at(12, 0)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "one"}); err != nil {
		t.Fatal(err)
	}
	*e.now = at(12, 0).Add(3 * time.Hour)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "two"}); err != nil {
		t.Fatal(err)
	}
	homeApp := func() HomeApp {
		t.Helper()
		apps, err := e.svc.UI.HomeApps(ctx)
		if err != nil || len(apps) != 1 {
			t.Fatalf("apps = %+v (%v)", apps, err)
		}
		one, err := e.svc.UI.HomeApp(ctx, "demo")
		if err != nil || one.Notify7d != apps[0].Notify7d || one.NotifyLastAt != apps[0].NotifyLastAt {
			t.Fatalf("the list and the single app disagree: %+v vs %+v (%v)", apps[0], one, err)
		}
		return one
	}
	if a := homeApp(); a.Notify7d != 2 || a.NotifyLastAt != e.now.UnixMilli() {
		t.Errorf("after two: 7d = %d, last = %d, want 2 and %d", a.Notify7d, a.NotifyLastAt, e.now.UnixMilli())
	}
	// Eight days later only what is newer than seven days counts.
	*e.now = at(12, 0).AddDate(0, 0, 8)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "three"}); err != nil {
		t.Fatal(err)
	}
	if a := homeApp(); a.Notify7d != 1 || a.NotifyLastAt != e.now.UnixMilli() {
		t.Errorf("eight days later: 7d = %d, last = %d, want 1 and %d", a.Notify7d, a.NotifyLastAt, e.now.UnixMilli())
	}
}

// An app that never sent a notification carries neither field, so a page
// that does not know them sees nothing new.
func TestAnAppWithoutNotificationsCarriesNoNotifyStats(t *testing.T) {
	e := newEnv(t, true)
	apps, err := e.svc.UI.HomeApps(context.Background())
	if err != nil || len(apps) != 1 || apps[0].Notify7d != 0 || apps[0].NotifyLastAt != 0 {
		t.Fatalf("apps = %+v (%v)", apps, err)
	}
	raw, err := json.Marshal(apps[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "notify_7d") || strings.Contains(string(raw), "notify_last_at") {
		t.Errorf("an app without notifications says: %s", raw)
	}
}
