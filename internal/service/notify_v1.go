package service

import (
	"context"
	"strconv"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
)

// NotificationItem is one entry of the recent notifications list.
type NotificationItem struct {
	ID             int64  `json:"id"`
	AppID          string `json:"app_id,omitempty"`
	AppName        string `json:"app_name,omitempty"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	URL            string `json:"url,omitempty"`
	Level          string `json:"level"`
	RequestedLevel string `json:"requested_level"`
	DNDApplied     bool   `json:"dnd_applied"`
	Muted          bool   `json:"muted"`
	Delivery       string `json:"delivery"`   // delivered | failed | pending | muted | none
	CreatedAt      int64  `json:"created_at"` // milliseconds
}

// OutletFailure is the most recent failed delivery: which way it went, to
// which device, when, and why in a sentence the settings page can show.
type OutletFailure struct {
	At    int64  `json:"at"`
	Error string `json:"error"`
	// Outlet is bark or webpush; Device is the name the lists show it by.
	Outlet string `json:"outlet"`
	Device string `json:"device"`
}

// OutletState summarises the notification outlet's health.
type OutletState struct {
	Configured  bool           `json:"configured"`
	LastFailure *OutletFailure `json:"last_failure,omitempty"`
}

// RecentNotifications answers GET /api/notifications/recent.
type RecentNotifications struct {
	Items  []NotificationItem `json:"items"`
	Unread int                `json:"unread"`
	SeenID int64              `json:"seen_id"`
	Outlet OutletState        `json:"outlet"`
}

// SeenResult answers POST /api/notifications/seen.
type SeenResult struct {
	SeenID int64 `json:"seen_id"`
	Unread int   `json:"unread"`
}

const (
	recentDefaultLimit = 20
	recentMaxLimit     = 50
)

// Recent lists the newest notifications with the read watermark and the
// outlet's health. limit 0 means 20; anything over 50 is capped at 50.
func (s *NotifyService) Recent(ctx context.Context, limit int) (RecentNotifications, error) {
	switch {
	case limit <= 0:
		limit = recentDefaultLimit
	case limit > recentMaxLimit:
		limit = recentMaxLimit
	}
	r := s.d.Store.Reads()
	rows, names, err := r.RecentNotifications(ctx, limit)
	if err != nil {
		return RecentNotifications{}, herr.Wrap(err, "store_error", "failed to list notifications", "")
	}
	seen, err := seenID(ctx, r)
	if err != nil {
		return RecentNotifications{}, err
	}
	unread, err := r.CountNotificationsAfter(ctx, seen)
	if err != nil {
		return RecentNotifications{}, herr.Wrap(err, "store_error", "failed to count unread notifications", "")
	}
	items := make([]NotificationItem, 0, len(rows))
	for _, n := range rows {
		items = append(items, notificationItem(n, names))
	}
	o, err := s.outlets(ctx)
	if err != nil {
		return RecentNotifications{}, err
	}
	out := RecentNotifications{Items: items, Unread: unread, SeenID: seen,
		Outlet: OutletState{Configured: !o.empty()}}
	if d, at, ok, err := r.LatestDelivery(ctx); err != nil {
		return RecentNotifications{}, herr.Wrap(err, "store_error", "failed to read the last delivery", "")
	} else if ok && d.Status == "failed" {
		out.Outlet.LastFailure = &OutletFailure{At: at * 1000, Error: d.Error, Outlet: d.Outlet, Device: d.Device}
	}
	return out, nil
}

// notificationItem maps a stored notification to the public shape, classifying
// the delivery status: muted → muted, any success → delivered, a Web Push
// still waiting for another attempt → pending, records with only failed
// attempts → failed, no attempts → none.
func notificationItem(n store.Notification, names map[string]string) NotificationItem {
	it := NotificationItem{
		ID: n.ID, AppID: n.AppID, Title: n.Title, Body: n.Body, URL: n.URL,
		Level: n.Level, RequestedLevel: n.RequestedLevel, DNDApplied: n.DNDApplied,
		Muted: n.Muted, Delivery: "none", CreatedAt: n.CreatedAt * 1000,
	}
	if n.AppID != "" {
		it.AppName = names[n.AppID]
	}
	if n.Muted {
		it.Delivery = "muted"
		return it
	}
	delivered, queued := false, false
	for _, d := range n.Deliveries {
		switch d.Status {
		case "ok":
			delivered = true
		case "pending":
			queued = true
		}
	}
	switch {
	case len(n.Deliveries) == 0:
		it.Delivery = "none"
	case delivered:
		it.Delivery = "delivered"
	case queued:
		it.Delivery = "pending"
	default:
		it.Delivery = "failed"
	}
	return it
}

// MarkSeen advances the read watermark: seen = max(current, min(upTo, newest
// id)) — it never moves backwards.
func (s *NotifyService) MarkSeen(ctx context.Context, upTo int64) (SeenResult, error) {
	r := s.d.Store.Reads()
	maxID, err := r.MaxNotificationID(ctx)
	if err != nil {
		return SeenResult{}, herr.Wrap(err, "store_error", "failed to read the newest notification", "")
	}
	seen, err := seenID(ctx, r)
	if err != nil {
		return SeenResult{}, err
	}
	if next := min(upTo, maxID); next > seen {
		seen = next
	}
	if err := s.d.Store.SetSetting(ctx, settingSeenID, strconv.FormatInt(seen, 10)); err != nil {
		return SeenResult{}, herr.Wrap(err, "store_error", "failed to save the seen id", "")
	}
	unread, err := r.CountNotificationsAfter(ctx, seen)
	if err != nil {
		return SeenResult{}, herr.Wrap(err, "store_error", "failed to count unread notifications", "")
	}
	return SeenResult{SeenID: seen, Unread: unread}, nil
}
