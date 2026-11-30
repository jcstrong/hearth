package service

import (
	"context"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

// TestWatcherV1 covers the notifications, settings and candidates watcher signals and change
// kind "app" joining apps.changed.
func TestWatcherV1(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedApp(t, st, "a", "Alpha", 1)
	svc := New(Deps{Store: st, Now: func() time.Time { return time.Unix(3000, 0) }})

	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	sub := bus.Subscribe(ctx)
	w := NewWatcher(st, bus, 0)
	if err := w.poll(bg); err != nil { // baseline
		t.Fatal(err)
	}
	if evs := drain(sub); len(evs) != 0 {
		t.Fatalf("baseline produced events: %v", types(evs))
	}

	// ① a new notification → notifications.changed with the newest id
	id, err := st.InsertNotification(bg, store.Notification{Title: "x",
		RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 3000})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs := drain(sub)
	if got := types(evs); len(got) != 1 || got[0] != EventNotificationsChanged {
		t.Fatalf("events = %v", got)
	}
	if d, ok := evs[0].Data.(NotificationsChangedData); !ok || d.LatestID != id || d.Unread != 1 {
		t.Fatalf("notifications.changed data = %#v", evs[0].Data)
	}
	if err := w.poll(bg); err != nil || len(drain(sub)) != 0 {
		t.Fatalf("idle poll should be quiet: %v", err)
	}

	// ② a moved read watermark fires the event again, now with unread 0
	seen, err := svc.Notify.MarkSeen(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	if seen.SeenID != id || seen.Unread != 0 {
		t.Fatalf("MarkSeen = %+v", seen)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs = drain(sub)
	if got := types(evs); len(got) != 1 || got[0] != EventNotificationsChanged {
		t.Fatalf("events = %v", got)
	}
	if d, ok := evs[0].Data.(NotificationsChangedData); !ok || d.LatestID != id || d.Unread != 0 {
		t.Fatalf("notifications.changed data = %#v", evs[0].Data)
	}

	// ③ candidates appear → candidates.changed with the live count
	scanAt := int64(1763200000000)
	if err := st.UpsertCandidates(bg, scanAt, []store.CandidateRow{{
		ID: "port:18789", Source: "port", Port: 18789, Bind: "loopback", Name: "OpenClaw Gateway",
		LocalURL: "http://127.0.0.1:18789/", FirstSeen: scanAt, LastSeen: scanAt,
	}}); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs = drain(sub)
	if got := types(evs); len(got) != 1 || got[0] != EventCandidatesChanged {
		t.Fatalf("events = %v", got)
	}
	if d, ok := evs[0].Data.(CandidatesChangedData); !ok || d.Count != 1 {
		t.Fatalf("candidates.changed data = %#v", evs[0].Data)
	}
	// an adoption (adopted count moves) fires it again without a new row
	if err := st.WithTx(bg, func(tx *store.Tx) error { return tx.SetCandidateApp(bg, "port:18789", "a") }); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs = drain(sub)
	if got := types(evs); len(got) != 1 || got[0] != EventCandidatesChanged {
		t.Fatalf("events after adoption = %v", got)
	}
	if err := w.poll(bg); err != nil || len(drain(sub)) != 0 {
		t.Fatalf("idle poll should be quiet: %v", err)
	}

	// ④ SetMeta records a change of kind "app": change.recorded then apps.changed
	if _, err := svc.UI.SetMeta(bg, ActorCLI, "a", AppMetaPatch{Description: strp("新说明")}, false); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs = drain(sub)
	if got := types(evs); len(got) != 2 || got[0] != EventChangeRecorded || got[1] != EventAppsChanged {
		t.Fatalf("events after SetMeta = %v", got)
	}
	if c, ok := evs[0].Data.(Change); !ok || c.Kind != "app" || c.Target != "app:a" {
		t.Fatalf("change.recorded data = %#v", evs[0].Data)
	}
}
