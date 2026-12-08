package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Notification is one accepted notification and how it was delivered.
type Notification struct {
	ID             int64      `json:"id"`
	AppID          string     `json:"app_id,omitempty"`
	Title          string     `json:"title"`
	Body           string     `json:"body,omitempty"`
	URL            string     `json:"url,omitempty"`
	Group          string     `json:"group,omitempty"`
	RequestedLevel string     `json:"requested_level"`
	Level          string     `json:"level"`
	DNDApplied     bool       `json:"dnd_applied"`
	Muted          bool       `json:"muted"`
	Ingress        string     `json:"ingress"`
	CreatedAt      int64      `json:"created_at"`
	DedupeKey      string     `json:"dedupe_key,omitempty"`
	Deliveries     []Delivery `json:"deliveries"`
}

// Delivery is the outcome of sending one notification to one device. Status is
// ok, failed, or pending while a Web Push waits for another attempt.
type Delivery struct {
	Outlet      string `json:"outlet"`
	Device      string `json:"device"`
	Status      string `json:"status"`
	Attempts    int    `json:"attempts"`
	Error       string `json:"error,omitempty"`
	DeliveredAt int64  `json:"delivered_at,omitempty"`
	// SubscriptionID is set for Web Push deliveries and ties the row to its
	// subscription; it stays out of the history the API shows.
	SubscriptionID string `json:"-"`
}

// DigestCount is how many downgraded notifications an app has waiting for the
// end-of-quiet-hours summary. AppID is "" for system notifications.
type DigestCount struct {
	AppID string
	Count int
}

// InsertNotification stores a notification and its deliveries atomically and
// returns the new id.
func (s *Store) InsertNotification(ctx context.Context, n Notification) (int64, error) {
	id, _, err := s.InsertNotificationRows(ctx, n)
	return id, err
}

// InsertNotificationRows is InsertNotification that also returns the id of
// every delivery row, in the order the deliveries were given. The caller
// writes each outcome back to its row with SetDeliveryResult.
func (s *Store) InsertNotificationRows(ctx context.Context, n Notification) (int64, []int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO notifications (app_id, title, body, url, group_name, requested_level, level, dnd_applied, muted, ingress, created_at, dedupe_key)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		nullString(n.AppID), n.Title, n.Body, nullString(n.URL), nullString(n.Group),
		n.RequestedLevel, n.Level, boolToInt(n.DNDApplied), boolToInt(n.Muted), n.Ingress, n.CreatedAt, nullString(n.DedupeKey))
	if err != nil {
		return 0, nil, fmt.Errorf("insert notification: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, nil, fmt.Errorf("insert notification: %w", err)
	}
	ids := make([]int64, 0, len(n.Deliveries))
	for _, d := range n.Deliveries {
		var delivered sql.NullInt64
		if d.DeliveredAt != 0 {
			delivered = sql.NullInt64{Int64: d.DeliveredAt, Valid: true}
		}
		r, err := tx.ExecContext(ctx,
			`INSERT INTO deliveries (notification_id, outlet, device, status, attempts, error, delivered_at, subscription_id) VALUES (?,?,?,?,?,?,?,?)`,
			id, d.Outlet, d.Device, d.Status, d.Attempts, nullString(d.Error), delivered, nullString(d.SubscriptionID))
		if err != nil {
			return 0, nil, fmt.Errorf("insert delivery: %w", err)
		}
		did, err := r.LastInsertId()
		if err != nil {
			return 0, nil, fmt.Errorf("insert delivery: %w", err)
		}
		ids = append(ids, did)
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, fmt.Errorf("commit: %w", err)
	}
	return id, ids, nil
}

// ListNotifications returns the newest notifications first, optionally for one
// app, with their deliveries. limit is clamped to 1..200. Never nil.
func (s *Store) ListNotifications(ctx context.Context, appID string, limit int) ([]Notification, error) {
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	q := `SELECT id, app_id, title, body, url, group_name, requested_level, level, dnd_applied, muted, ingress, created_at, dedupe_key FROM notifications`
	args := []any{}
	if appID != "" {
		q += ` WHERE app_id = ?`
		args = append(args, appID)
	}
	q += ` ORDER BY id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	out := []Notification{}
	for rows.Next() {
		var n Notification
		var app, url, group, dedupeKey sql.NullString
		var dnd, muted int
		if err := rows.Scan(&n.ID, &app, &n.Title, &n.Body, &url, &group, &n.RequestedLevel, &n.Level, &dnd, &muted, &n.Ingress, &n.CreatedAt, &dedupeKey); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("scan notification: %w", err)
		}
		n.AppID, n.URL, n.Group, n.DNDApplied, n.Muted, n.DedupeKey = app.String, url.String, group.String, dnd != 0, muted != 0, dedupeKey.String
		n.Deliveries = []Delivery{}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("list notifications: %w", err)
	}
	// The pool has one connection, so the rows must be closed before the
	// per-notification delivery queries below.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for i := range out {
		ds, err := s.listDeliveries(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].Deliveries = ds
	}
	return out, nil
}

func (s *Store) listDeliveries(ctx context.Context, notificationID int64) ([]Delivery, error) {
	rows, err := s.db.QueryContext(ctx,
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

// PendingDigest counts downgraded notifications not yet summarised, per app.
func (s *Store) PendingDigest(ctx context.Context) ([]DigestCount, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT COALESCE(app_id, ''), COUNT(*) FROM notifications WHERE dnd_applied = 1 AND digested_at IS NULL GROUP BY app_id ORDER BY COUNT(*) DESC, app_id`)
	if err != nil {
		return nil, fmt.Errorf("pending digest: %w", err)
	}
	defer rows.Close()
	out := []DigestCount{}
	for rows.Next() {
		var c DigestCount
		if err := rows.Scan(&c.AppID, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// MarkDigested stamps every pending downgraded notification as summarised.
func (s *Store) MarkDigested(ctx context.Context, now int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE notifications SET digested_at = ? WHERE dnd_applied = 1 AND digested_at IS NULL`, now)
	if err != nil {
		return 0, fmt.Errorf("mark digested: %w", err)
	}
	return res.RowsAffected()
}

// GetAppByNotifyKey resolves the app a notify key belongs to. Deleted apps do
// not match.
func (s *Store) GetAppByNotifyKey(ctx context.Context, key string) (App, error) {
	if key == "" {
		return App{}, ErrNotFound
	}
	a, err := scanApp(s.db.QueryRowContext(ctx, `SELECT `+appColumns+` FROM apps WHERE notify_key = ? AND deleted_at IS NULL`, key))
	if err == sql.ErrNoRows {
		return App{}, ErrNotFound
	}
	if err != nil {
		return App{}, fmt.Errorf("get app by key: %w", err)
	}
	return a, nil
}

// FindRecentDedupe returns the newest notification for appID with dedupeKey
// created at or after since (unix seconds) that stands in the way of a resend:
// one with a delivery that succeeded or is still waiting for its turn. A
// notification that reached nobody does not hold the key — every delivery
// failed, it was muted, or it was only recorded because no outlet was
// configured — so the next send with the same key is tried again. ok is false
// when there is none.
func (s *Store) FindRecentDedupe(ctx context.Context, appID, dedupeKey string, since int64) (Notification, bool, error) {
	if appID == "" || dedupeKey == "" {
		return Notification{}, false, nil
	}
	var n Notification
	var app, url, group, dk sql.NullString
	var dnd, muted int
	err := s.db.QueryRowContext(ctx,
		`SELECT n.id, n.app_id, n.title, n.body, n.url, n.group_name, n.requested_level, n.level, n.dnd_applied, n.muted, n.ingress, n.created_at, n.dedupe_key
		 FROM notifications n
		 WHERE n.app_id = ? AND n.dedupe_key = ? AND n.created_at >= ?
		   AND EXISTS (SELECT 1 FROM deliveries d
		               WHERE d.notification_id = n.id AND d.status IN ('ok', 'pending'))
		 ORDER BY n.id DESC LIMIT 1`,
		appID, dedupeKey, since).
		Scan(&n.ID, &app, &n.Title, &n.Body, &url, &group, &n.RequestedLevel, &n.Level, &dnd, &muted, &n.Ingress, &n.CreatedAt, &dk)
	if err == sql.ErrNoRows {
		return Notification{}, false, nil
	}
	if err != nil {
		return Notification{}, false, fmt.Errorf("find recent dedupe: %w", err)
	}
	n.AppID, n.URL, n.Group, n.DNDApplied, n.Muted, n.DedupeKey = app.String, url.String, group.String, dnd != 0, muted != 0, dk.String
	n.Deliveries = []Delivery{}
	return n, true, nil
}
