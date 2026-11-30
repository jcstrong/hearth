package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
)

// notifyEnv is a service set with a controllable clock, a fake outlet and one
// published app ("demo"); the store is exposed for direct seeding.
type notifyEnv struct {
	svc *Services
	st  *store.Store
	fo  *fakeOutlet
	now *time.Time
}

func newNotifyEnv(t *testing.T, withDevice bool) *notifyEnv {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &notifyEnv{fo: &fakeOutlet{}}
	clock := at(12, 0)
	e.now = &clock
	e.st = st
	e.svc = New(Deps{
		Store: st, Outlet: e.fo, Tailnet: newFakeTailnet(existing),
		Prober:     fakeProber{5199: netprobe.Loopback},
		RetryDelay: time.Nanosecond,
		Now:        func() time.Time { return *e.now },
		NewKey:     func() string { return "testkey" },
	})
	ctx := context.Background()
	if _, err := e.svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if withDevice {
		if _, err := e.svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY123456", ""); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func muteApp(t *testing.T, e *notifyEnv) {
	t.Helper()
	until := e.now.Add(time.Hour).UnixMilli()
	if _, err := e.svc.Apps.Mute(context.Background(), "demo", &until); err != nil {
		t.Fatal(err)
	}
}

func TestMutedPipeline(t *testing.T) {
	e := newNotifyEnv(t, true)
	ctx := context.Background()
	muteApp(t, e)

	// ① recorded, not delivered
	res, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "muted!"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Muted || len(res.Deliveries) != 0 || res.Level != "active" || res.RequestedLevel != "active" || res.DNDApplied {
		t.Fatalf("res = %+v", res)
	}
	if len(e.fo.sent) != 0 {
		t.Fatal("a muted app must not reach the outlet")
	}

	// ③ the record: muted=1, dnd_applied=0
	recent, err := e.svc.Notify.Recent(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent.Items) != 1 {
		t.Fatalf("items = %+v", recent.Items)
	}
	it := recent.Items[0]
	if !it.Muted || it.DNDApplied || it.Delivery != "muted" || it.AppName != "Demo" || it.AppID != "demo" {
		t.Fatalf("item = %+v", it)
	}

	// ② no configured outlet is fine while muted
	e2 := newNotifyEnv(t, false)
	muteApp(t, e2)
	res2, err := e2.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "muted, no device"})
	if err != nil || !res2.Muted {
		t.Fatalf("res = %+v err = %v", res2, err)
	}

	// ④ a muted notification inside quiet hours never joins the digest
	*e.now = at(3, 0)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "at night", Level: "critical"}); err != nil {
		t.Fatal(err)
	}
	*e.now = at(8, 0)
	if sent, err := e.svc.Notify.RunDigest(ctx); sent || err != nil {
		t.Fatalf("digest must not summarise muted notifications: sent=%v err=%v", sent, err)
	}
	if recent, _ = e.svc.Notify.Recent(ctx, 20); len(recent.Items) != 2 || !recent.Items[0].Muted {
		t.Fatalf("items = %+v", recent.Items)
	}
}

func TestRecentDelivery(t *testing.T) {
	e := newNotifyEnv(t, true)
	ctx := context.Background()
	// none: a bare record without deliveries
	if _, err := e.st.InsertNotification(ctx, Notification{Title: "bare",
		RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 100}); err != nil {
		t.Fatal(err)
	}
	// delivered: [ok]
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "ok one"}); err != nil {
		t.Fatal(err)
	}
	// failed: two devices, both fail
	if _, err := e.svc.Notify.AddDevice(ctx, "ipad", "IPADKEY1234567", ""); err != nil {
		t.Fatal(err)
	}
	e.fo.fail = map[string]error{
		"iphone": &outlet.SendError{Err: errors.New("down")},
		"ipad":   &outlet.SendError{Err: errors.New("down")},
	}
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "all fail"}); code(err) != "delivery_failed" {
		t.Fatalf("err = %v", err)
	}
	// delivered: [failed, ok] — one device recovers
	e.fo.fail = map[string]error{"ipad": &outlet.SendError{Err: errors.New("still down")}}
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "half ok"}); err != nil {
		t.Fatal(err)
	}
	// muted
	muteApp(t, e)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "muted"}); err != nil {
		t.Fatal(err)
	}

	res, err := e.svc.Notify.Recent(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"muted", "delivered", "failed", "delivered", "none"} // newest first
	if len(res.Items) != len(want) {
		t.Fatalf("items = %+v", res.Items)
	}
	for i, w := range want {
		if got := res.Items[i].Delivery; got != w {
			t.Errorf("item %d (%s): delivery = %s, want %s", i, res.Items[i].Title, got, w)
		}
	}
	if res.SeenID != 0 || res.Unread != 5 {
		t.Fatalf("seen=%d unread=%d, want 0 and 5", res.SeenID, res.Unread)
	}
}

func TestRecentLimitsAndUnread(t *testing.T) {
	e := newNotifyEnv(t, false)
	ctx := context.Background()
	for i := 0; i < 60; i++ {
		if _, err := e.st.InsertNotification(ctx, Notification{Title: "n",
			RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: int64(100 + i)}); err != nil {
			t.Fatal(err)
		}
	}
	if res, err := e.svc.Notify.Recent(ctx, 0); err != nil || len(res.Items) != 20 {
		t.Fatalf("limit 0: %d items err=%v, want 20", len(res.Items), err)
	}
	if res, err := e.svc.Notify.Recent(ctx, 99); err != nil || len(res.Items) != 50 {
		t.Fatalf("limit 99: %d items err=%v, want 50", len(res.Items), err)
	}
	if res, err := e.svc.Notify.Recent(ctx, 5); err != nil || len(res.Items) != 5 || res.Items[0].ID != 60 {
		t.Fatalf("limit 5: %+v err=%v", res.Items, err)
	}

	// unread: seen=39, newest id 42 → 3
	e2 := newNotifyEnv(t, false)
	for i := 0; i < 42; i++ {
		if _, err := e2.st.InsertNotification(ctx, Notification{Title: "n",
			RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 100}); err != nil {
			t.Fatal(err)
		}
	}
	if err := e2.st.SetSetting(ctx, settingSeenID, "39"); err != nil {
		t.Fatal(err)
	}
	res, err := e2.svc.Notify.Recent(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Unread != 3 || res.SeenID != 39 {
		t.Fatalf("unread = %d seen = %d, want 3 and 39", res.Unread, res.SeenID)
	}
}

func TestLastFailure(t *testing.T) {
	e := newNotifyEnv(t, true)
	ctx := context.Background()
	// the newest delivery failed
	e.fo.fail = map[string]error{"iphone": &outlet.SendError{Err: errors.New("bark: HTTP 500")}}
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "fails"}); code(err) != "delivery_failed" {
		t.Fatalf("err = %v", err)
	}
	res, err := e.svc.Notify.Recent(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Outlet.Configured {
		t.Fatal("outlet must be configured with one device")
	}
	if res.Outlet.LastFailure == nil || res.Outlet.LastFailure.Error != "bark: HTTP 500" ||
		res.Outlet.LastFailure.At != at(12, 0).Unix()*1000 {
		t.Fatalf("last_failure = %+v", res.Outlet.LastFailure)
	}
	// a later successful delivery clears it
	e.fo.fail = nil
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "recovers"}); err != nil {
		t.Fatal(err)
	}
	if res, err = e.svc.Notify.Recent(ctx, 20); err != nil || res.Outlet.LastFailure != nil {
		t.Fatalf("last_failure after recovery = %+v err=%v", res.Outlet.LastFailure, err)
	}
	// no devices at all
	e2 := newNotifyEnv(t, false)
	if res, err := e2.svc.Notify.Recent(ctx, 20); err != nil || res.Outlet.Configured || res.Outlet.LastFailure != nil {
		t.Fatalf("outlet = %+v err=%v", res.Outlet, err)
	}
}

func TestMarkSeen(t *testing.T) {
	e := newNotifyEnv(t, false)
	ctx := context.Background()
	for i := 0; i < 42; i++ {
		if _, err := e.st.InsertNotification(ctx, Notification{Title: "n",
			RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 100}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.svc.Notify.MarkSeen(ctx, 99)
	if err != nil {
		t.Fatal(err)
	}
	if res.SeenID != 42 || res.Unread != 0 {
		t.Fatalf("MarkSeen(99) = %+v, want seen 42 unread 0", res)
	}
	// the watermark never moves backwards
	res, err = e.svc.Notify.MarkSeen(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.SeenID != 42 || res.Unread != 0 {
		t.Fatalf("MarkSeen(10) = %+v, want seen to stay 42", res)
	}
	// it is stored
	if v, ok, err := e.st.GetSetting(ctx, settingSeenID); err != nil || !ok || v != "42" {
		t.Fatalf("stored seen id = %q ok=%v err=%v", v, ok, err)
	}
}

func TestSendTest(t *testing.T) {
	e := newNotifyEnv(t, true)
	ctx := context.Background()
	muteApp(t, e)
	*e.now = at(3, 0) // inside the default quiet-hours window and muted

	res, err := e.svc.Notify.SendTest(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if res.Muted || res.DNDApplied || res.Level != "active" || res.RequestedLevel != "active" || len(res.Deliveries) != 1 || res.Deliveries[0].Status != "ok" {
		t.Fatalf("res = %+v", res)
	}
	m := e.fo.last().Msg
	if m.Title != "测试通知" || m.Body != "来自 Hearth 的测试通知 · Demo" || m.Level != "active" {
		t.Fatalf("outlet msg = %+v", m)
	}
	list, err := e.st.ListNotifications(ctx, "", 5)
	if err != nil || len(list) != 1 || list[0].Ingress != "test" || list[0].Muted {
		t.Fatalf("record = %+v err=%v", list, err)
	}

	// no outlet configured
	e2 := newNotifyEnv(t, false)
	if _, err := e2.svc.Notify.SendTest(ctx, "demo"); code(err) != "no_outlet_configured" {
		t.Fatalf("err = %v", err)
	}
	// unknown app
	if _, err := e.svc.Notify.SendTest(ctx, "ghost"); code(err) != "not_found" {
		t.Fatalf("err = %v", err)
	}
}
