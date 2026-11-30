package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// WidgetVersionRow records one installed version of a Hearth-hosted widget page.
type WidgetVersionRow struct {
	AppID      string
	WidgetName string
	Version    int
	Entry      string
	Files      int
	Bytes      int64
	CreatedAt  int64 // ms
}

// WidgetDataRow holds cached or pushed JSON payload for one template widget.
type WidgetDataRow struct {
	AppID      string
	WidgetName string
	Payload    string
	SourceMode string // "pull" | "push"
	FetchedAt  int64  // ms
	ExpiresAt  int64  // ms; 0 means no automatic expiry
	LastError  string
	ErrorAt    int64 // ms
}

// WidgetReportRow holds the latest browser-measured overflow telemetry for one
// widget at one size and device class.
type WidgetReportRow struct {
	AppID      string
	WidgetName string
	Size       string // s | m | l | xl
	Device     string // desktop | phone
	OverflowX  int
	OverflowY  int
	Empty      bool
	Viewport   string
	ReportedAt int64 // ms
}

// WidgetVersions returns installed versions of a widget, newest first.
func (r Reads) WidgetVersions(ctx context.Context, appID, widgetName string) ([]WidgetVersionRow, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT app_id, widget_name, version, entry, files, bytes, created_at
		 FROM widget_versions WHERE app_id = ? AND widget_name = ? ORDER BY version DESC`, appID, widgetName)
	if err != nil {
		return nil, fmt.Errorf("list widget versions %q/%q: %w", appID, widgetName, err)
	}
	defer rows.Close()
	out := []WidgetVersionRow{}
	for rows.Next() {
		var v WidgetVersionRow
		if err := rows.Scan(&v.AppID, &v.WidgetName, &v.Version, &v.Entry, &v.Files, &v.Bytes, &v.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan widget version: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// AddWidgetVersion inserts a hosted widget version record inside a transaction.
func (t *Tx) AddWidgetVersion(ctx context.Context, v WidgetVersionRow) error {
	_, err := t.q.ExecContext(ctx,
		`INSERT INTO widget_versions (app_id, widget_name, version, entry, files, bytes, created_at)
		 VALUES (?,?,?,?,?,?,?)`,
		v.AppID, v.WidgetName, v.Version, v.Entry, v.Files, v.Bytes, v.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert widget version %q/%q v%d: %w", v.AppID, v.WidgetName, v.Version, err)
	}
	return nil
}

// DeleteWidgetVersion removes one hosted widget version row.
func (s *Store) DeleteWidgetVersion(ctx context.Context, appID, widgetName string, version int) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM widget_versions WHERE app_id = ? AND widget_name = ? AND version = ?`,
		appID, widgetName, version)
	if err != nil {
		return fmt.Errorf("delete widget version %q/%q v%d: %w", appID, widgetName, version, err)
	}
	return nil
}

// GetWidgetData returns the stored data row for one template widget, or ErrNotFound.
func (r Reads) GetWidgetData(ctx context.Context, appID, widgetName string) (WidgetDataRow, error) {
	var d WidgetDataRow
	var lastErr sql.NullString
	var errAt sql.NullInt64
	err := r.q.QueryRowContext(ctx,
		`SELECT app_id, widget_name, payload, source_mode, fetched_at, expires_at, last_error, error_at
		 FROM widget_data WHERE app_id = ? AND widget_name = ?`, appID, widgetName).
		Scan(&d.AppID, &d.WidgetName, &d.Payload, &d.SourceMode, &d.FetchedAt, &d.ExpiresAt, &lastErr, &errAt)
	if errors.Is(err, sql.ErrNoRows) {
		return WidgetDataRow{}, ErrNotFound
	}
	if err != nil {
		return WidgetDataRow{}, fmt.Errorf("get widget data %q/%q: %w", appID, widgetName, err)
	}
	d.LastError, d.ErrorAt = lastErr.String, errAt.Int64
	return d, nil
}

// PutWidgetData inserts or replaces one template widget's data cache row.
func (s *Store) PutWidgetData(ctx context.Context, d WidgetDataRow) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO widget_data (app_id, widget_name, payload, source_mode, fetched_at, expires_at, last_error, error_at)
		 VALUES (?,?,?,?,?,?,?,?)
		 ON CONFLICT(app_id, widget_name) DO UPDATE SET
		   payload = excluded.payload, source_mode = excluded.source_mode,
		   fetched_at = excluded.fetched_at, expires_at = excluded.expires_at,
		   last_error = excluded.last_error, error_at = excluded.error_at`,
		d.AppID, d.WidgetName, d.Payload, d.SourceMode, d.FetchedAt, d.ExpiresAt,
		nullString(d.LastError), sql.NullInt64{Int64: d.ErrorAt, Valid: d.ErrorAt != 0})
	if err != nil {
		return fmt.Errorf("put widget data %q/%q: %w", d.AppID, d.WidgetName, err)
	}
	return nil
}

// FailWidgetData records a failed fetch of one template widget's data: the
// error is written down and the data the row already holds stays as it is. A
// widget that never had data gets a row with an empty payload, which is what
// tells "no data yet" from "no fetch yet".
func (s *Store) FailWidgetData(ctx context.Context, appID, widgetName, lastError string, errorAt int64) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO widget_data (app_id, widget_name, payload, source_mode, fetched_at, expires_at, last_error, error_at)
		 VALUES (?,?,?,?,?,?,?,?)
		 ON CONFLICT(app_id, widget_name) DO UPDATE SET
		   last_error = excluded.last_error, error_at = excluded.error_at`,
		appID, widgetName, "", "pull", 0, 0, nullString(lastError), sql.NullInt64{Int64: errorAt, Valid: errorAt != 0})
	if err != nil {
		return fmt.Errorf("fail widget data %q/%q: %w", appID, widgetName, err)
	}
	return nil
}

// PutWidgetReport inserts or replaces the latest browser overflow report for one widget slot.
func (s *Store) PutWidgetReport(ctx context.Context, rep WidgetReportRow) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO widget_reports (app_id, widget_name, size, device, overflow_x, overflow_y, empty, viewport, reported_at)
		 VALUES (?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(app_id, widget_name, size, device) DO UPDATE SET
		   overflow_x = excluded.overflow_x, overflow_y = excluded.overflow_y,
		   empty = excluded.empty, viewport = excluded.viewport, reported_at = excluded.reported_at`,
		rep.AppID, rep.WidgetName, rep.Size, rep.Device, rep.OverflowX, rep.OverflowY,
		boolToInt(rep.Empty), nullString(rep.Viewport), rep.ReportedAt)
	if err != nil {
		return fmt.Errorf("put widget report %q/%q: %w", rep.AppID, rep.WidgetName, err)
	}
	return nil
}

// ListWidgetReports returns all latest browser telemetry rows for one app.
func (r Reads) ListWidgetReports(ctx context.Context, appID string) ([]WidgetReportRow, error) {
	rows, err := r.q.QueryContext(ctx,
		`SELECT app_id, widget_name, size, device, overflow_x, overflow_y, empty, viewport, reported_at
		 FROM widget_reports WHERE app_id = ? ORDER BY widget_name, device, size`, appID)
	if err != nil {
		return nil, fmt.Errorf("list widget reports %q: %w", appID, err)
	}
	defer rows.Close()
	out := []WidgetReportRow{}
	for rows.Next() {
		var rep WidgetReportRow
		var empty int
		var vp sql.NullString
		if err := rows.Scan(&rep.AppID, &rep.WidgetName, &rep.Size, &rep.Device,
			&rep.OverflowX, &rep.OverflowY, &empty, &vp, &rep.ReportedAt); err != nil {
			return nil, fmt.Errorf("scan widget report: %w", err)
		}
		rep.Empty = empty != 0
		rep.Viewport = vp.String
		out = append(out, rep)
	}
	return out, rows.Err()
}

// DeleteAppWidgets removes all widget versions, cached data and telemetry rows for an app.
func (s *Store) DeleteAppWidgets(ctx context.Context, appID string) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		for _, q := range []string{
			`DELETE FROM widget_versions WHERE app_id = ?`,
			`DELETE FROM widget_data WHERE app_id = ?`,
			`DELETE FROM widget_reports WHERE app_id = ?`,
		} {
			if _, err := tx.q.ExecContext(ctx, q, appID); err != nil {
				return fmt.Errorf("delete app widgets %q: %w", appID, err)
			}
		}
		return nil
	})
}
