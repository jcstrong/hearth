package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// RecentNotifications returns the newest limit notifications, id descending,
// with their deliveries, plus a map of app id → name over every app row,
// deleted apps included (the recent list still names apps that
// were deleted after notifying).
func (r Reads) RecentNotifications(ctx context.Context, limit int) ([]Notification, map[string]string, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT id, app_id, title, body, url, group_name, requested_level, level, dnd_applied, muted, ingress, created_at
		 FROM notifications ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, nil, fmt.Errorf("recent notifications: %w", err)
	}
	out := []Notification{}
	for rows.Next() {
		var n Notification
		var app, u, group sql.NullString
		var dnd, muted int
		if err := rows.Scan(&n.ID, &app, &n.Title, &n.Body, &u, &group, &n.RequestedLevel, &n.Level, &dnd, &muted, &n.Ingress, &n.CreatedAt); err != nil {
			_ = rows.Close()
			return nil, nil, fmt.Errorf("scan recent notification: %w", err)
		}
		n.AppID, n.URL, n.Group, n.DNDApplied, n.Muted = app.String, u.String, group.String, dnd != 0, muted != 0
		n.Deliveries = []Delivery{}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, fmt.Errorf("recent notifications: %w", err)
	}
	// The pool has one connection, so the rows must be closed before the
	// per-notification delivery and the name queries below.
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	for i := range out {
		ds, err := r.deliveriesOf(ctx, out[i].ID)
		if err != nil {
			return nil, nil, err
		}
		out[i].Deliveries = ds
	}
	names, err := r.appNamesAll(ctx)
	if err != nil {
		return nil, nil, err
	}
	return out, names, nil
}

// deliveriesOf lists one notification's deliveries on the read side.
func (r Reads) deliveriesOf(ctx context.Context, notificationID int64) ([]Delivery, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT outlet, device, status, attempts, error, delivered_at FROM deliveries WHERE notification_id = ? ORDER BY id`, notificationID)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		var d Delivery
		var errText sql.NullString
		var delivered sql.NullInt64
		if err := rows.Scan(&d.Outlet, &d.Device, &d.Status, &d.Attempts, &errText, &delivered); err != nil {
			return nil, fmt.Errorf("scan delivery: %w", err)
		}
		d.Error, d.DeliveredAt = errText.String, delivered.Int64
		out = append(out, d)
	}
	return out, rows.Err()
}

// appNamesAll maps app id → name over every row, soft-deleted ones included.
func (r Reads) appNamesAll(ctx context.Context) (map[string]string, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT id, name FROM apps`)
	if err != nil {
		return nil, fmt.Errorf("app names: %w", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("scan app name: %w", err)
		}
		out[id] = name
	}
	return out, rows.Err()
}

// MaxNotificationID returns the newest notification id, 0 when there is none.
func (r Reads) MaxNotificationID(ctx context.Context) (int64, error) {
	var maxID int64
	if err := r.q.QueryRowContext(ctx, `SELECT COALESCE(MAX(id), 0) FROM notifications`).Scan(&maxID); err != nil {
		return 0, fmt.Errorf("max notification id: %w", err)
	}
	return maxID, nil
}

// CountNotificationsAfter counts notifications with an id greater than the read
// watermark.
func (r Reads) CountNotificationsAfter(ctx context.Context, id int64) (int, error) {
	var n int
	if err := r.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE id > ?`, id).Scan(&n); err != nil {
		return 0, fmt.Errorf("count notifications after %d: %w", id, err)
	}
	return n, nil
}

// LatestDelivery returns the deliveries table's newest row together with the
// created_at (seconds) of its notification; ok is false when there are none.
func (r Reads) LatestDelivery(ctx context.Context) (d Delivery, notifCreatedAt int64, ok bool, err error) {
	var errText sql.NullString
	var delivered sql.NullInt64
	err = r.q.QueryRowContext(ctx,
		`SELECT d.outlet, d.device, d.status, d.attempts, d.error, d.delivered_at, n.created_at
		 FROM deliveries d JOIN notifications n ON n.id = d.notification_id
		 ORDER BY d.id DESC LIMIT 1`).
		Scan(&d.Outlet, &d.Device, &d.Status, &d.Attempts, &errText, &delivered, &notifCreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Delivery{}, 0, false, nil
	}
	if err != nil {
		return Delivery{}, 0, false, fmt.Errorf("latest delivery: %w", err)
	}
	d.Error, d.DeliveredAt = errText.String, delivered.Int64
	return d, notifCreatedAt, true, nil
}
