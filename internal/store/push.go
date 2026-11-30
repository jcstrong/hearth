package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// The outlets a delivery row belongs to.
const (
	OutletBark    = "bark"
	OutletWebPush = "webpush"
)

// PushSubscription is one browser or installed PWA that asked for Web Push.
// Endpoint is a capability URL and P256dh and Auth are keys: none of the three
// may reach a log or the front end. Times are seconds; LastOkAt is 0 until the
// first accepted push and LastError is the text of the last failed one.
type PushSubscription struct {
	ID       string
	Endpoint string
	P256dh   string
	Auth     string
	Name     string
	// Client is how the device described itself when it subscribed, such as
	// "iPad · 添加到主屏幕"; the name can be renamed, this cannot.
	Client    string
	UserAgent string
	CreatedAt int64
	LastOkAt  int64
	LastError string
}

const pushColumns = `id, endpoint, p256dh, auth, name, client, user_agent, created_at, last_ok_at, last_error`

func scanPush(r rowScanner) (PushSubscription, error) {
	var s PushSubscription
	var lastOK sql.NullInt64
	var lastErr sql.NullString
	err := r.Scan(&s.ID, &s.Endpoint, &s.P256dh, &s.Auth, &s.Name, &s.Client, &s.UserAgent, &s.CreatedAt, &lastOK, &lastErr)
	s.LastOkAt, s.LastError = lastOK.Int64, lastErr.String
	return s, err
}

// GetPushSubscription returns one subscription or ErrNotFound. The secrets in
// it are for the outlet only.
func (r Reads) GetPushSubscription(ctx context.Context, id string) (PushSubscription, error) {
	s, err := scanPush(r.q.QueryRowContext(ctx, `SELECT `+pushColumns+` FROM push_subscriptions WHERE id = ?`, id))
	if isNoRows(err) {
		return PushSubscription{}, ErrNotFound
	}
	if err != nil {
		return PushSubscription{}, fmt.Errorf("get push subscription: %w", err)
	}
	return s, nil
}

func (r Reads) pushByEndpoint(ctx context.Context, endpoint string) (PushSubscription, error) {
	s, err := scanPush(r.q.QueryRowContext(ctx, `SELECT `+pushColumns+` FROM push_subscriptions WHERE endpoint = ?`, endpoint))
	if isNoRows(err) {
		return PushSubscription{}, ErrNotFound
	}
	if err != nil {
		return PushSubscription{}, fmt.Errorf("get push subscription by endpoint: %w", err)
	}
	return s, nil
}

// ListPushSubscriptions returns every subscription, the newest first. Never nil.
func (r Reads) ListPushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+pushColumns+` FROM push_subscriptions ORDER BY created_at DESC, rowid DESC`)
	if err != nil {
		return nil, fmt.Errorf("list push subscriptions: %w", err)
	}
	defer rows.Close()
	out := []PushSubscription{}
	for rows.Next() {
		s, err := scanPush(rows)
		if err != nil {
			return nil, fmt.Errorf("scan push subscription: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// PutPushSubscription stores s in one of three ways. An endpoint that is
// known already is refreshed in place: new keys, name and description, the
// same id and history. replaceEndpoint, when it names another subscription,
// says that s is that device with a new subscription (pushsubscriptionchange):
// that row keeps its id, its name and what is still waiting for it, and only
// its endpoint and keys change. Otherwise a row is added, and created says so.
func (t *Tx) PutPushSubscription(ctx context.Context, s PushSubscription, replaceEndpoint string) (row PushSubscription, created bool, err error) {
	same, err := t.pushByEndpoint(ctx, s.Endpoint)
	switch {
	case err == nil:
		// The endpoint is known: the subscription is refreshed.
		if _, err := t.q.ExecContext(ctx, `UPDATE push_subscriptions SET p256dh = ?, auth = ?, name = ?, client = ?, user_agent = ? WHERE id = ?`,
			s.P256dh, s.Auth, s.Name, s.Client, s.UserAgent, same.ID); err != nil {
			return PushSubscription{}, false, fmt.Errorf("update push subscription: %w", err)
		}
		same.P256dh, same.Auth, same.Name, same.Client, same.UserAgent = s.P256dh, s.Auth, s.Name, s.Client, s.UserAgent
		// Should it also have taken over another row, that one is the same device and goes.
		if replaceEndpoint != "" && replaceEndpoint != s.Endpoint {
			if old, err := t.pushByEndpoint(ctx, replaceEndpoint); err == nil && old.ID != same.ID {
				if err := t.DeletePushSubscription(ctx, old.ID); err != nil {
					return PushSubscription{}, false, err
				}
			} else if err != nil && !errors.Is(err, ErrNotFound) {
				return PushSubscription{}, false, err
			}
		}
		return same, false, nil
	case !errors.Is(err, ErrNotFound):
		return PushSubscription{}, false, err
	}
	if replaceEndpoint != "" {
		// The same device with a new subscription: the old row is kept and moved.
		old, err := t.pushByEndpoint(ctx, replaceEndpoint)
		switch {
		case err == nil:
			if _, err := t.q.ExecContext(ctx, `UPDATE push_subscriptions SET endpoint = ?, p256dh = ?, auth = ?, user_agent = ? WHERE id = ?`,
				s.Endpoint, s.P256dh, s.Auth, nonEmpty(s.UserAgent, old.UserAgent), old.ID); err != nil {
				return PushSubscription{}, false, fmt.Errorf("move push subscription: %w", err)
			}
			old.Endpoint, old.P256dh, old.Auth, old.UserAgent = s.Endpoint, s.P256dh, s.Auth, nonEmpty(s.UserAgent, old.UserAgent)
			return old, false, nil
		case !errors.Is(err, ErrNotFound):
			return PushSubscription{}, false, err
		}
		// Nothing to move: a subscription nobody has is stored as a new one.
	}
	if _, err := t.q.ExecContext(ctx, `INSERT INTO push_subscriptions (`+pushColumns+`) VALUES (?,?,?,?,?,?,?,?,NULL,NULL)`,
		s.ID, s.Endpoint, s.P256dh, s.Auth, s.Name, s.Client, s.UserAgent, s.CreatedAt); err != nil {
		return PushSubscription{}, false, fmt.Errorf("insert push subscription: %w", err)
	}
	return s, true, nil
}

// nonEmpty is fallback when s is "".
func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// RenamePushSubscription gives a subscription a new name; ErrNotFound if it is gone.
func (t *Tx) RenamePushSubscription(ctx context.Context, id, name string) error {
	res, err := t.q.ExecContext(ctx, `UPDATE push_subscriptions SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		return fmt.Errorf("rename push subscription: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePushSubscription removes a subscription and the deliveries still
// waiting for it; what was already delivered stays in the history. ErrNotFound
// if it is already gone.
func (t *Tx) DeletePushSubscription(ctx context.Context, id string) error {
	if _, err := t.q.ExecContext(ctx, `DELETE FROM deliveries WHERE subscription_id = ? AND status = 'pending'`, id); err != nil {
		return fmt.Errorf("delete pending push deliveries: %w", err)
	}
	res, err := t.q.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// RemovePushSubscription is DeletePushSubscription on the pool.
func (s *Store) RemovePushSubscription(ctx context.Context, id string) error {
	return s.WithTx(ctx, func(tx *Tx) error { return tx.DeletePushSubscription(ctx, id) })
}

// SetPushOutcome records how the last push to a subscription ended: at is
// when it was accepted (0 leaves that as it is) and lastErr is the text of
// the last failure ("" clears it).
func (t *Tx) SetPushOutcome(ctx context.Context, id string, at int64, lastErr string) error {
	var lastOK sql.NullInt64
	if at != 0 {
		lastOK = sql.NullInt64{Int64: at, Valid: true}
	}
	if _, err := t.q.ExecContext(ctx, `UPDATE push_subscriptions SET last_ok_at = COALESCE(?, last_ok_at), last_error = ? WHERE id = ?`,
		lastOK, nullString(lastErr), id); err != nil {
		return fmt.Errorf("set push outcome: %w", err)
	}
	return nil
}

// ---- deliveries: results and the retry queue ----

// DeliveryUpdate is the outcome of one delivery attempt, written back to its
// row. Times are seconds; 0 leaves delivered_at and next_attempt_at empty.
type DeliveryUpdate struct {
	ID            int64
	Status        string
	Attempts      int
	Error         string
	DeliveredAt   int64
	NextAttemptAt int64
}

const setDeliveryResult = `UPDATE deliveries SET status = ?, attempts = ?, error = ?, delivered_at = ?, next_attempt_at = ? WHERE id = ?`

func setDelivery(q dbtx, ctx context.Context, u DeliveryUpdate) error {
	var delivered, next sql.NullInt64
	if u.DeliveredAt != 0 {
		delivered = sql.NullInt64{Int64: u.DeliveredAt, Valid: true}
	}
	if u.NextAttemptAt != 0 {
		next = sql.NullInt64{Int64: u.NextAttemptAt, Valid: true}
	}
	if _, err := q.ExecContext(ctx, setDeliveryResult, u.Status, u.Attempts, nullString(u.Error), delivered, next, u.ID); err != nil {
		return fmt.Errorf("set delivery result: %w", err)
	}
	return nil
}

// SetDeliveryResult records what became of one delivery.
func (t *Tx) SetDeliveryResult(ctx context.Context, u DeliveryUpdate) error {
	return setDelivery(t.q, ctx, u)
}

// dropDelivery removes one delivery row.
func (t *Tx) dropDelivery(ctx context.Context, id int64) error {
	if _, err := t.q.ExecContext(ctx, `DELETE FROM deliveries WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete delivery: %w", err)
	}
	return nil
}

// DropDelivery removes one delivery row from the pool: one whose subscription
// turned out to be gone, so there is nothing left to deliver to.
func (s *Store) DropDelivery(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(tx *Tx) error { return tx.dropDelivery(ctx, id) })
}

// DeleteNotification removes a notification and every delivery of it.
func (s *Store) DeleteNotification(ctx context.Context, id int64) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM deliveries WHERE notification_id = ?`, id); err != nil {
			return fmt.Errorf("delete deliveries: %w", err)
		}
		if _, err := tx.q.ExecContext(ctx, `DELETE FROM notifications WHERE id = ?`, id); err != nil {
			return fmt.Errorf("delete notification: %w", err)
		}
		return nil
	})
}

// ForgetPushSubscription removes a subscription whose push service reports it
// gone: the row, the delivery that found out (dropID, 0 for none) and its
// other deliveries still waiting. A subscription that is gone already is fine.
func (s *Store) ForgetPushSubscription(ctx context.Context, subID string, dropID int64) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		if dropID != 0 {
			if err := tx.dropDelivery(ctx, dropID); err != nil {
				return err
			}
		}
		err := tx.DeletePushSubscription(ctx, subID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		return err
	})
}

// PendingPush is one Web Push delivery waiting for another attempt, with what
// it has to send.
type PendingPush struct {
	DeliveryID     int64
	NotificationID int64
	SubscriptionID string
	Attempts       int
	Title          string
	Body           string
	URL            string
	Level          string
	// CreatedAt is the notification's, in seconds.
	CreatedAt int64
}

// DuePushDeliveries lists up to limit push deliveries to try now, oldest
// first: those whose next attempt is due at now, and those left pending
// without a next attempt once their notification is at least grace seconds
// old (until then the process that meant to deliver may still be at work).
// Never nil.
func (r Reads) DuePushDeliveries(ctx context.Context, now, grace int64, limit int) ([]PendingPush, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT d.id, d.notification_id, d.subscription_id, d.attempts, n.title, n.body, n.url, n.level, n.created_at
		 FROM deliveries d JOIN notifications n ON n.id = d.notification_id
		 WHERE d.outlet = ? AND d.status = 'pending' AND d.subscription_id IS NOT NULL
		   AND (d.next_attempt_at <= ? OR (d.next_attempt_at IS NULL AND n.created_at <= ?))
		 ORDER BY d.id LIMIT ?`, OutletWebPush, now, now-grace, limit)
	if err != nil {
		return nil, fmt.Errorf("list due push deliveries: %w", err)
	}
	defer rows.Close()
	out := []PendingPush{}
	for rows.Next() {
		var p PendingPush
		var url sql.NullString
		if err := rows.Scan(&p.DeliveryID, &p.NotificationID, &p.SubscriptionID, &p.Attempts, &p.Title, &p.Body, &url, &p.Level, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan due push delivery: %w", err)
		}
		p.URL = url.String
		out = append(out, p)
	}
	return out, rows.Err()
}

// ExpirePending ends the deliveries that have waited long enough and returns
// how many rows changed: a push delivery of a notification older than
// pushBefore, and a Bark delivery of a notification older than barkBefore
// (the process that meant to deliver it is gone by then), is recorded as
// failed with the matching reason.
func (s *Store) ExpirePending(ctx context.Context, pushBefore, barkBefore int64, pushReason, barkReason string) (int64, error) {
	var total int64
	for _, e := range []struct {
		outlet string
		before int64
		reason string
	}{{OutletWebPush, pushBefore, pushReason}, {OutletBark, barkBefore, barkReason}} {
		res, err := s.db.ExecContext(ctx, `UPDATE deliveries SET status = 'failed', error = ?, next_attempt_at = NULL
			WHERE status = 'pending' AND outlet = ? AND notification_id IN (SELECT id FROM notifications WHERE created_at < ?)`, e.reason, e.outlet, e.before)
		if err != nil {
			return total, fmt.Errorf("expire pending %s deliveries: %w", e.outlet, err)
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, nil
}
