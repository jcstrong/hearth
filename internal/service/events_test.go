package service

import (
	"context"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

// drain returns everything currently buffered on ch without blocking.
func drain(ch <-chan Event) []Event {
	var out []Event
	for {
		select {
		case e, ok := <-ch:
			if !ok {
				return out
			}
			out = append(out, e)
		default:
			return out
		}
	}
}

func types(evs []Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Type
	}
	return out
}

func TestEventBusDeliversToEverySubscriber(t *testing.T) {
	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	a, b := bus.Subscribe(ctx), bus.Subscribe(ctx)
	bus.Publish(Event{Type: "x", Data: 1})
	for _, ch := range []<-chan Event{a, b} {
		select {
		case e := <-ch:
			if e.Type != "x" || e.Data != 1 {
				t.Fatalf("event = %+v", e)
			}
		case <-time.After(time.Second):
			t.Fatal("event not delivered")
		}
	}
}

func TestEventBusClosesChannelWhenContextEnds(t *testing.T) {
	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	ch := bus.Subscribe(ctx)
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("expected the channel to be closed")
		}
	case <-time.After(time.Second):
		t.Fatal("channel not closed after cancel")
	}
	bus.Publish(Event{Type: "after"}) // must not panic or block
}

func TestEventBusDoesNotBlockOnASlowSubscriber(t *testing.T) {
	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	ch := bus.Subscribe(ctx)
	done := make(chan struct{})
	go func() {
		for i := 0; i < subscriberBuffer*3; i++ {
			bus.Publish(Event{Type: "n", Data: i})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Publish blocked on a full subscriber")
	}
	if got := len(drain(ch)); got != subscriberBuffer {
		t.Fatalf("buffered %d events, want %d", got, subscriberBuffer)
	}
}

// openSecond opens another connection to the same database file, like the CLI
// or `hearth mcp` would.
func openSecond(t *testing.T, st *store.Store, dir string) *UIService {
	t.Helper()
	st2, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	return New(Deps{Store: st2, Now: func() time.Time { return time.Unix(3000, 0) }}).UI
}

func TestWatcherSeesWritesFromAnotherConnection(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedABC(t, st)
	other := openSecond(t, st, dir)

	// Changes that exist before the first poll are the baseline, not events.
	if _, err := other.SetTheme(bg, ActorCLI, ThemePatch{Radius: intp(14)}, false); err != nil {
		t.Fatal(err)
	}
	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	sub := bus.Subscribe(ctx)
	w := NewWatcher(st, bus, 0)
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if evs := drain(sub); len(evs) != 0 {
		t.Fatalf("baseline produced events: %v", types(evs))
	}
	if err := w.poll(bg); err != nil || len(drain(sub)) != 0 {
		t.Fatalf("idle poll produced events: %v", err)
	}

	// Theme: change.recorded first, then theme.changed.
	r, err := other.SetTheme(bg, AgentActor("bot"), ThemePatch{Scheme: strp("dusk")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs := drain(sub)
	if got := types(evs); len(got) != 2 || got[0] != EventChangeRecorded || got[1] != EventThemeChanged {
		t.Fatalf("theme events = %v", got)
	}
	if c, ok := evs[0].Data.(Change); !ok || c.ID != r.ChangeID || c.Actor != "agent:bot" {
		t.Fatalf("change.recorded data = %#v", evs[0].Data)
	}
	if d, ok := evs[1].Data.(ThemeChangedData); !ok || d.Version != 2 || d.Actor != "agent:bot" {
		t.Fatalf("theme.changed data = %#v", evs[1].Data)
	}

	// Layout.
	if _, err := other.LayoutOp(bg, ActorCLI, LayoutDesktopHorizontal, LayoutOp{Op: "remove", AppID: "a"}, false); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	evs = drain(sub)
	if got := types(evs); len(got) != 2 || got[0] != EventChangeRecorded || got[1] != EventLayoutChanged {
		t.Fatalf("layout events = %v", got)
	}
	if d, ok := evs[1].Data.(LayoutChangedData); !ok || d.LayoutID != "desktop-horizontal" || d.Version != 1 || d.Actor != "cli" {
		t.Fatalf("layout.changed data = %#v", evs[1].Data)
	}

	// Palette changes are theme changes.
	if _, err := other.UpsertPalette(bg, ActorUser, goodPalette("mine"), false); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if got := types(drain(sub)); len(got) != 2 || got[1] != EventThemeChanged {
		t.Fatalf("palette events = %v", got)
	}

	// Several changes in one interval: one event pair each, in order.
	for _, s := range []string{"celadon", "ink"} {
		if _, err := other.SetTheme(bg, ActorUser, ThemePatch{Scheme: strp(s)}, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if got := types(drain(sub)); len(got) != 4 {
		t.Fatalf("two changes → %v", got)
	}
}

func TestWatcherReportsAppChanges(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedApp(t, st, "a", "Alpha", 1)
	other := openSecond(t, st, dir)
	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	sub := bus.Subscribe(ctx)
	w := NewWatcher(st, bus, 0)
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}

	// A new app (published by another process).
	seedApp(t, st, "b", "Bravo", 5)
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if got := types(drain(sub)); len(got) != 1 || got[0] != EventAppsChanged {
		t.Fatalf("new app events = %v", got)
	}
	if err := w.poll(bg); err != nil || len(drain(sub)) != 0 {
		t.Fatalf("second poll should be quiet: %v", err)
	}

	// An appearance change: change.recorded plus exactly one apps.changed,
	// even though updated_at and the change both signal it.
	if _, err := other.SetAppearance(bg, ActorCLI, "a", AppearancePatch{Name: strp("Alpha 2")}, false); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if got := types(drain(sub)); len(got) != 2 || got[0] != EventChangeRecorded || got[1] != EventAppsChanged {
		t.Fatalf("appearance events = %v", got)
	}

	// A removed app.
	if err := other.d.Store.SoftDeleteApp(bg, "b", 6); err != nil {
		t.Fatal(err)
	}
	if err := w.poll(bg); err != nil {
		t.Fatal(err)
	}
	if got := types(drain(sub)); len(got) != 1 || got[0] != EventAppsChanged {
		t.Fatalf("removed app events = %v", got)
	}
}

func TestWatcherRunPublishesAndStops(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(bg, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	other := openSecond(t, st, dir)
	bus := NewEventBus()
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	sub := bus.Subscribe(ctx)
	w := NewWatcher(st, bus, 10*time.Millisecond)
	if err := w.poll(bg); err != nil { // prime the baseline so the write below is a change
		t.Fatal(err)
	}
	done := make(chan error, 1)
	runCtx, stop := context.WithCancel(bg)
	go func() { done <- w.Run(runCtx) }()

	if _, err := other.SetTheme(bg, ActorCLI, ThemePatch{Gap: intp(20)}, false); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(3 * time.Second)
	seen := map[string]bool{}
	for !seen[EventChangeRecorded] || !seen[EventThemeChanged] {
		select {
		case e := <-sub:
			seen[e.Type] = true
		case <-deadline:
			t.Fatalf("events not seen within 3s, got %v", seen)
		}
	}
	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after its context was cancelled")
	}
}
