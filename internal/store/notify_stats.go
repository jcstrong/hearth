package store

import (
	"context"
	"fmt"
)

// What became of the notifications Hearth sent, for the settings page:
// per Bark device, per app, and of the ones quiet hours silenced.

// BarkDeviceStat is the sending history of one Bark device.
type BarkDeviceStat struct {
	// Recent is how many notifications the device took since the given moment.
	Recent int
	// LastAt is when it took its newest one, in seconds; 0 when there was none.
	LastAt int64
}

// BarkDeviceStats says per Bark device how many notifications it took since
// since (seconds) and when it took its newest one. Test pushes are not in
// the history and do not count.
func (r Reads) BarkDeviceStats(ctx context.Context, since int64) (map[string]BarkDeviceStat, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT device, COALESCE(SUM(delivered_at >= ?), 0), COALESCE(MAX(delivered_at), 0)
		 FROM deliveries WHERE outlet = ? AND status = 'ok' AND delivered_at IS NOT NULL
		 GROUP BY device`, since, OutletBark)
	if err != nil {
		return nil, fmt.Errorf("bark device stats: %w", err)
	}
	defer rows.Close()
	out := map[string]BarkDeviceStat{}
	for rows.Next() {
		var name string
		var st BarkDeviceStat
		if err := rows.Scan(&name, &st.Recent, &st.LastAt); err != nil {
			return nil, fmt.Errorf("scan bark device stat: %w", err)
		}
		out[name] = st
	}
	return out, rows.Err()
}

// AppNotifyStat is the notification history of one app.
type AppNotifyStat struct {
	// Recent is how many notifications of the app are in the history since the
	// given moment.
	Recent int
	// LastAt is when its newest one came, in seconds; 0 when there is none.
	LastAt int64
}

// AppNotifyStats says per app how many of its notifications are in the
// history since since (seconds) and when its newest one came.
func (r Reads) AppNotifyStats(ctx context.Context, since int64) (map[string]AppNotifyStat, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT app_id, COALESCE(SUM(created_at >= ?), 0), COALESCE(MAX(created_at), 0)
		 FROM notifications WHERE app_id IS NOT NULL
		 GROUP BY app_id`, since)
	if err != nil {
		return nil, fmt.Errorf("app notify stats: %w", err)
	}
	defer rows.Close()
	out := map[string]AppNotifyStat{}
	for rows.Next() {
		var id string
		var st AppNotifyStat
		if err := rows.Scan(&id, &st.Recent, &st.LastAt); err != nil {
			return nil, fmt.Errorf("scan app notify stat: %w", err)
		}
		out[id] = st
	}
	return out, rows.Err()
}

// CountPendingDigest is how many notifications quiet hours lowered that the
// summary has not gone out for yet.
func (r Reads) CountPendingDigest(ctx context.Context) (int, error) {
	var n int
	if err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM notifications WHERE dnd_applied = 1 AND digested_at IS NULL`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count pending digest: %w", err)
	}
	return n, nil
}
