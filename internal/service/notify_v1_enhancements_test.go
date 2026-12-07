package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

func TestNotifyNoOutletRecordsBellCenter(t *testing.T) {
	ctx := context.Background()
	e := newNotifyEnv(t, false) // no Bark or Web Push configured

	res, err := e.svc.Notify.SendForKey(ctx, "testkey", NotifyRequest{
		Title: "进京证明日到期",
		Body:  "请及时续办",
		URL:   "/?renew=1",
	})
	if err != nil {
		t.Fatalf("SendForKey with no outlet err = %v", err)
	}
	if !res.NoOutlet || res.ID <= 0 || res.Warning == "" {
		t.Fatalf("unexpected NoOutlet result: %+v", res)
	}
	if res.URL != "/?renew=1" {
		t.Fatalf("res.URL = %q, want /?renew=1", res.URL)
	}

	recent, err := e.svc.Notify.Recent(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent.Items) != 1 || recent.Items[0].Title != "进京证明日到期" || recent.Items[0].Delivery != "none" {
		t.Fatalf("recent items = %+v", recent.Items)
	}

	// Explicit test push still requires an outlet.
	if _, err := e.svc.Notify.SendTest(ctx, "demo"); code(err) != "no_outlet_configured" {
		t.Fatalf("SendTest err = %v, want no_outlet_configured", err)
	}
}

func TestNotifyDedupeKeyAndWindow(t *testing.T) {
	ctx := context.Background()
	e := newNotifyEnv(t, false)

	r1, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{
		Title:     "到期提醒",
		DedupeKey: "jjz-2026-12-14-d1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if r1.Deduplicated {
		t.Fatalf("first send should not be deduplicated")
	}

	// Second send within default 24h window returns the first record idempotently.
	r2, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{
		Title:     "到期提醒",
		DedupeKey: "jjz-2026-12-14-d1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Deduplicated || r2.ID != r1.ID {
		t.Fatalf("second send = %+v, want Deduplicated=true ID=%d", r2, r1.ID)
	}

	// Different key still creates a new notification.
	r3, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{
		Title:     "当天到期提醒",
		DedupeKey: "jjz-2026-12-14-d0",
	})
	if err != nil || r3.Deduplicated || r3.ID == r1.ID {
		t.Fatalf("different key send = %+v, err = %v", r3, err)
	}

	// Advance clock past 120s custom window: same key is accepted again.
	*e.now = e.now.Add(121 * time.Second)
	r4, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{
		Title:        "到期提醒",
		DedupeKey:    "jjz-2026-12-14-d1",
		DedupeWindow: 120,
	})
	if err != nil || r4.Deduplicated || r4.ID == r1.ID {
		t.Fatalf("expired window send = %+v, err = %v", r4, err)
	}
}

func TestNotifyLoopbackURLRewrittenToRelative(t *testing.T) {
	ctx := context.Background()
	e := newNotifyEnv(t, true)

	res, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{
		Title: "续期提醒",
		URL:   "http://127.0.0.1:5199/?renew=1#top",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.URL != "/?renew=1#top" {
		t.Fatalf("stored res.URL = %q, want /?renew=1#top", res.URL)
	}
	if got := e.fo.last().Msg.URL; got != "https://box.tail1.ts.net:5199/?renew=1#top" {
		t.Fatalf("bark push URL = %q, want https://box.tail1.ts.net:5199/?renew=1#top", got)
	}
}

func TestNotifyNoteAndEnsureNotifyKey(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Prober: fakeProber{}})

	link, err := svc.Apps.AddLink(ctx, AgentActor("openclaw"), NewLinkApp{
		Name: "进京证",
		URL:  "http://192.168.1.10:5111/",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Link app starts without a notify key; EnsureNotifyKey issues one.
	key1, err := svc.Apps.EnsureNotifyKey(ctx, link.ID, false)
	if err != nil || key1 == "" {
		t.Fatalf("EnsureNotifyKey first = %q, err = %v", key1, err)
	}
	// Calling again without rotate=true fails with notify_key_exists.
	if _, err := svc.Apps.EnsureNotifyKey(ctx, link.ID, false); code(err) != "notify_key_exists" {
		t.Fatalf("EnsureNotifyKey second err = %v, want notify_key_exists", err)
	}
	// Calling with rotate=true replaces the key.
	key2, err := svc.Apps.EnsureNotifyKey(ctx, link.ID, true)
	if err != nil || key2 == "" || key2 == key1 {
		t.Fatalf("EnsureNotifyKey rotate = %q, err = %v", key2, err)
	}

	// Set notify_note via SetMeta and verify HomeApps + AppContext.
	note := "到期前 1 天 20:00 及当天 09:00 未续期时提醒"
	if _, err := svc.UI.SetMeta(ctx, AgentActor("openclaw"), link.ID, AppMetaPatch{NotifyNote: &note}, false); err != nil {
		t.Fatal(err)
	}
	ha, err := svc.UI.HomeApp(ctx, link.ID)
	if err != nil || ha.NotifyNote != note {
		t.Fatalf("HomeApp.NotifyNote = %q, err = %v", ha.NotifyNote, err)
	}
	ac, err := svc.UI.AppContext(ctx, link.ID)
	if err != nil || ac.Notify.Note != note {
		t.Fatalf("AppContext.Notify.Note = %q, err = %v", ac.Notify.Note, err)
	}

	// >120 runes rejected.
	tooLong := strings.Repeat("提醒", 61)
	if _, err := svc.UI.SetMeta(ctx, AgentActor("openclaw"), link.ID, AppMetaPatch{NotifyNote: &tooLong}, false); code(err) != "invalid_argument" {
		t.Fatalf("tooLong notify_note err = %v, want invalid_argument", err)
	}
}
