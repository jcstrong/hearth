package service

import (
	"context"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

// A snapshot taken by the debounce loop, and one a restore leaves behind from
// another connection, are each one snapshots.changed; a restore's change
// events come first.
func TestWatcherAnnouncesSnapshots(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedABC(t, st)
	now := time.Unix(2_000_000, 0)
	svc := New(Deps{Store: st, Now: func() time.Time { return now }}).UI
	other := openSecond(t, st, dir)
	mustTheme(t, svc, ThemePatch{Radius: intp(16)})

	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	sub := bus.Subscribe(ctx)
	w := NewWatcher(st, bus, 0)
	if err := w.poll(bg); err != nil { // the change above is the baseline
		t.Fatal(err)
	}
	if evs := drain(sub); len(evs) != 0 {
		t.Fatalf("baseline produced events: %v", types(evs))
	}

	// The debounce loop takes a snapshot.
	now = now.Add(SnapshotQuiet)
	if err := NewSnapshotter(svc, SnapshotEvery, SnapshotQuiet).check(bg); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs := drain(sub)
	if got := types(evs); len(got) != 1 || got[0] != EventSnapshotsChanged {
		t.Fatalf("events = %v", got)
	}
	if d, ok := evs[0].Data.(SnapshotsChangedData); !ok || d.Count != 1 {
		t.Fatalf("snapshots.changed data = %#v", evs[0].Data)
	}
	if err := w.poll(bg); err != nil || len(drain(sub)) != 0 {
		t.Fatalf("idle poll should be quiet: %v", err)
	}

	// Another process restores it: what it wrote, then the snapshots.
	if _, err := other.RestoreSnapshot(bg, ActorCLI, mustSnapshots(t, svc)[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if got := types(drain(sub)); len(got) != 1 || got[0] != EventSnapshotsChanged {
		t.Fatalf("a restore that changed nothing: %v", got)
	}
	mustTheme(t, other, ThemePatch{Scheme: strp("dusk")})
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	drain(sub)
	if _, err := other.RestoreSnapshot(bg, ActorCLI, mustSnapshots(t, svc)[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs = drain(sub)
	got := types(evs)
	if len(got) != 3 || got[0] != EventChangeRecorded || got[1] != EventThemeChanged || got[2] != EventSnapshotsChanged {
		t.Fatalf("events = %v", got)
	}
	if d, ok := evs[2].Data.(SnapshotsChangedData); !ok || d.Count != 2 {
		t.Fatalf("snapshots.changed data = %#v", evs[2].Data)
	}
}
