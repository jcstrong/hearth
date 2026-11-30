package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

// Event types published on the EventBus and pushed over SSE.
const (
	EventChangeRecorded       = "change.recorded"
	EventLayoutChanged        = "layout.changed"
	EventThemeChanged         = "theme.changed"
	EventAppsChanged          = "apps.changed"
	EventNotificationsChanged = "notifications.changed"
	EventCandidatesChanged    = "candidates.changed"
	// EventSnapshotsChanged: a snapshot was taken, touched or restored.
	EventSnapshotsChanged = "snapshots.changed"
	// EventPing's payload is defined here; the SSE layer sends it as the heartbeat.
	EventPing = "ping"
)

// Event is one notification for the front end. Data is JSON-encodable.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// LayoutChangedData is the payload of layout.changed.
type LayoutChangedData struct {
	LayoutID string `json:"layout_id"`
	Version  int    `json:"version"`
	Actor    string `json:"actor"`
}

// ThemeChangedData is the payload of theme.changed.
type ThemeChangedData struct {
	Version int    `json:"version"`
	Actor   string `json:"actor"`
}

// NotificationsChangedData is the payload of notifications.changed: the newest
// notification id and how many are unread.
type NotificationsChangedData struct {
	LatestID int64 `json:"latest_id"`
	Unread   int   `json:"unread"`
}

// CandidatesChangedData is the payload of candidates.changed: how many live
// candidates there are.
type CandidatesChangedData struct {
	Count int `json:"count"`
}

// SnapshotsChangedData is the payload of snapshots.changed: how many snapshots
// there are now.
type SnapshotsChangedData struct {
	Count int `json:"count"`
}

const subscriberBuffer = 64

// EventBus fans events out to subscribers. A subscriber that falls more than
// subscriberBuffer events behind loses the overflow instead of blocking the
// publisher; the front end reloads on reconnect anyway.
type EventBus struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// NewEventBus returns an empty bus.
func NewEventBus() *EventBus { return &EventBus{subs: map[chan Event]struct{}{}} }

// Subscribe returns a channel that receives every event published from now on.
// It is closed when ctx ends.
func (b *EventBus) Subscribe(ctx context.Context) <-chan Event {
	ch := make(chan Event, subscriberBuffer)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	go func() {
		<-ctx.Done()
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}()
	return ch
}

// Publish delivers e to every subscriber without blocking.
func (b *EventBus) Publish(e Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// Watcher polls the database for changes made by any process (this one, the CLI,
// `hearth mcp`) and publishes them on the bus (batch plan D3).
type Watcher struct {
	st       *store.Store
	bus      *EventBus
	interval time.Duration

	primed     bool
	seq        int64
	appsCount  int
	appsUpdate int64
	// Baselines for notifications and candidates: newest notification id, notify.seen_id and the
	// live-candidates stamp (count, max last_seen, adopted).
	notifMax int64
	seen     int64
	cand     [3]int64
	// The snapshots table's stamp: how many rows and the newest updated_at.
	snaps [2]int64
}

// NewWatcher builds a watcher; interval 0 means one second.
func NewWatcher(st *store.Store, bus *EventBus, interval time.Duration) *Watcher {
	if interval <= 0 {
		interval = time.Second
	}
	return &Watcher{st: st, bus: bus, interval: interval}
}

// Run polls until ctx ends. What already exists when the first poll succeeds is
// the baseline; only later changes produce events. Poll errors are logged and
// retried on the next tick.
func (w *Watcher) Run(ctx context.Context) error {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		if err := w.poll(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("ui watcher poll failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}

const pollBatch = 200

// poll publishes everything new since the previous poll.
func (w *Watcher) poll(ctx context.Context) error {
	r := w.st.Reads()
	if !w.primed {
		seq, err := r.MaxChangeSeq(ctx)
		if err != nil {
			return err
		}
		n, upd, err := r.AppsStamp(ctx)
		if err != nil {
			return err
		}
		maxN, err := r.MaxNotificationID(ctx)
		if err != nil {
			return err
		}
		seen, err := seenID(ctx, r)
		if err != nil {
			return err
		}
		c, ms, ad, err := r.CandidatesStamp(ctx)
		if err != nil {
			return err
		}
		w.seq, w.appsCount, w.appsUpdate = seq, n, upd
		w.notifMax, w.seen = maxN, seen
		w.cand = [3]int64{int64(c), ms, int64(ad)}
		if sc, sm, err := r.SnapshotsStamp(ctx); err != nil {
			return err
		} else {
			w.snaps = [2]int64{int64(sc), sm}
		}
		w.primed = true
		return nil
	}
	appsChanged := false
	for {
		rows, err := r.ChangesAfter(ctx, w.seq, pollBatch)
		if err != nil {
			return err
		}
		for _, c := range rows {
			w.seq = c.Seq
			w.bus.Publish(Event{Type: EventChangeRecorded, Data: publicChange(c)})
			switch c.Kind {
			case "layout":
				_, id := splitTarget(c.Target)
				version := 0
				if row, err := r.GetLayout(ctx, id); err == nil {
					version = row.Version
				}
				w.bus.Publish(Event{Type: EventLayoutChanged, Data: LayoutChangedData{LayoutID: id, Version: version, Actor: c.Actor}})
			case "theme", "palette":
				version := 0
				if row, err := r.GetTheme(ctx); err == nil {
					version = row.Version
				}
				w.bus.Publish(Event{Type: EventThemeChanged, Data: ThemeChangedData{Version: version, Actor: c.Actor}})
			case "appearance", "app":
				appsChanged = true
			}
		}
		if len(rows) < pollBatch {
			break
		}
	}
	n, upd, err := r.AppsStamp(ctx)
	if err != nil {
		return err
	}
	if n != w.appsCount || upd != w.appsUpdate {
		w.appsCount, w.appsUpdate = n, upd
		appsChanged = true
	}
	if appsChanged {
		w.bus.Publish(Event{Type: EventAppsChanged, Data: struct{}{}})
	}
	// New notifications or a moved read watermark.
	if maxN, err := r.MaxNotificationID(ctx); err != nil {
		return err
	} else if seen, err := seenID(ctx, r); err != nil {
		return err
	} else if maxN != w.notifMax || seen != w.seen {
		unread, err := r.CountNotificationsAfter(ctx, seen)
		if err != nil {
			return err
		}
		w.notifMax, w.seen = maxN, seen
		w.bus.Publish(Event{Type: EventNotificationsChanged,
			Data: NotificationsChangedData{LatestID: maxN, Unread: unread}})
	}
	// Live candidates changed.
	if c, ms, ad, err := r.CandidatesStamp(ctx); err != nil {
		return err
	} else if cur := [3]int64{int64(c), ms, int64(ad)}; cur != w.cand {
		w.cand = cur
		w.bus.Publish(Event{Type: EventCandidatesChanged, Data: CandidatesChangedData{Count: c}})
	}
	// A snapshot taken, restored or touched.
	if sc, sm, err := r.SnapshotsStamp(ctx); err != nil {
		return err
	} else if cur := [2]int64{int64(sc), sm}; cur != w.snaps {
		w.snaps = cur
		w.bus.Publish(Event{Type: EventSnapshotsChanged, Data: SnapshotsChangedData{Count: sc}})
	}
	return nil
}
