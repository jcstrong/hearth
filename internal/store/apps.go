package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// App is one entry on the home screen.
type App struct {
	ID          string `json:"id"`
	HostID      string `json:"host_id"`
	Name        string `json:"name"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	Kind        string `json:"kind"`
	LocalURL    string `json:"local_url,omitempty"`
	RemoteURL   string `json:"remote_url,omitempty"`
	Port        int    `json:"port,omitempty"`
	Workdir     string `json:"workdir,omitempty"`
	Owner       string `json:"owner"`
	Source      string `json:"source"`
	Status      string `json:"status"`
	Managed     bool   `json:"managed"`
	// NotifyKey is secret: it is never included in list output, only returned
	// once by publish. The JSON tag keeps it out of every default encoding.
	NotifyKey string `json:"-"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`

	// V1 (M4): link target, declarations, static version, mute and health.
	URL             string `json:"url,omitempty"` // only link apps use it
	Widgets         string `json:"-"`             // raw JSON WidgetDecl[]
	Integrations    string `json:"-"`             // raw JSON Integration[]
	StaticVersion   int    `json:"static_version,omitempty"`
	MutedUntil      int64  `json:"muted_until,omitempty"`       // ms; 0 = not muted
	Health          string `json:"health,omitempty"`            // up | down | unknown
	HealthCheckedAt int64  `json:"health_checked_at,omitempty"` // ms

	// Where a discovered app came from, kept so the port / Docker marks
	// survive the service going offline. Empty for every other app.
	Container string `json:"container,omitempty"`
	Image     string `json:"image,omitempty"`
	Process   string `json:"process,omitempty"`
	IconSlug  string `json:"icon_slug,omitempty"` // icon library slug of the fingerprinted service

	// Where the interactive preview loads from ("" = the app's own page) and
	// how it is framed (auto | portrait | landscape; "" = auto). Kept off the
	// M1 wire shapes; the home-screen shape carries them.
	PreviewURL         string `json:"-"`
	PreviewOrientation string `json:"-"`

	// NoExpose is set by a publish that asked not to be put on the tailnet:
	// the remote reconcile leaves the app alone.
	NoExpose bool `json:"no_expose,omitempty"`

	// AltURLs holds extra addresses associated with the app (e.g. a previous
	// HTTP remote_url preserved when upgrading to HTTPS, or addresses from
	// deduplicated discovery ports).
	AltURLs []string `json:"alt_urls,omitempty"`

	// NotifyNote is a short human-readable description of when this app sends notifications.
	NotifyNote string `json:"notify_note,omitempty"`

	// ServiceUnit is the systemd unit name (e.g. video-dl.service or hearth-watch-app.timer)
	// associated with this app on the host, if any.
	ServiceUnit string `json:"service_unit,omitempty"`
}

const appColumns = `id, host_id, name, icon, description, kind, local_url, remote_url, port, workdir, owner, source, status, managed, notify_key, created_at, updated_at, url, widgets, integrations, static_version, muted_until, health, health_checked_at, container, image, process, icon_slug, no_expose, preview_url, preview_orientation, alt_urls, notify_note, service_unit`

func nullString(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func nullInt(i int) sql.NullInt64 { return sql.NullInt64{Int64: int64(i), Valid: i != 0} }

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type rowScanner interface {
	Scan(dest ...any) error
}

// scanApp reads the appColumns of one row, then whatever extra destinations
// the query put after them.
func scanApp(r rowScanner, extra ...any) (App, error) {
	var a App
	var icon, desc, local, remote, workdir, nkey sql.NullString
	var u, widgets, integrations, health sql.NullString
	var container, image, process, iconSlug, altURLs sql.NullString
	var port, staticVersion, mutedUntil, healthCheckedAt sql.NullInt64
	var managed, noExpose int
	err := r.Scan(append([]any{&a.ID, &a.HostID, &a.Name, &icon, &desc, &a.Kind, &local, &remote, &port, &workdir,
		&a.Owner, &a.Source, &a.Status, &managed, &nkey, &a.CreatedAt, &a.UpdatedAt,
		&u, &widgets, &integrations, &staticVersion, &mutedUntil, &health, &healthCheckedAt,
		&container, &image, &process, &iconSlug, &noExpose, &a.PreviewURL, &a.PreviewOrientation, &altURLs, &a.NotifyNote, &a.ServiceUnit}, extra...)...)
	if err != nil {
		return a, err
	}
	a.Icon, a.Description, a.LocalURL, a.RemoteURL, a.Workdir, a.NotifyKey = icon.String, desc.String, local.String, remote.String, workdir.String, nkey.String
	a.Port = int(port.Int64)
	a.Managed = managed != 0
	a.URL, a.Widgets, a.Integrations, a.Health = u.String, widgets.String, integrations.String, health.String
	a.StaticVersion = int(staticVersion.Int64)
	a.MutedUntil, a.HealthCheckedAt = mutedUntil.Int64, healthCheckedAt.Int64
	a.Container, a.Image, a.Process, a.IconSlug = container.String, image.String, process.String, iconSlug.String
	a.NoExpose = noExpose != 0
	a.AltURLs = decodeStrings(altURLs.String)
	return a, nil
}

// InsertApp stores a new app. The id must be unused (soft-deleted ids count as used).
func (s *Store) InsertApp(ctx context.Context, a App) error {
	return insertApp(ctx, s.db, a)
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// insertApp is kept as a Store method for the existing PublishTx call site.
func (s *Store) insertApp(ctx context.Context, db execer, a App) error {
	return insertApp(ctx, db, a)
}

func insertApp(ctx context.Context, db execer, a App) error {
	widgets := a.Widgets
	if widgets == "" {
		widgets = "[]"
	}
	integrations := a.Integrations
	if integrations == "" {
		integrations = "[]"
	}
	health := a.Health
	if health == "" {
		health = "unknown"
	}
	_, err := db.ExecContext(ctx,
		`INSERT INTO apps (`+appColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.ID, a.HostID, a.Name, nullString(a.Icon), nullString(a.Description), a.Kind, nullString(a.LocalURL), nullString(a.RemoteURL),
		nullInt(a.Port), nullString(a.Workdir), a.Owner, a.Source, a.Status, boolToInt(a.Managed), nullString(a.NotifyKey), a.CreatedAt, a.UpdatedAt,
		nullString(a.URL), widgets, integrations, nullInt(a.StaticVersion),
		sql.NullInt64{Int64: a.MutedUntil, Valid: a.MutedUntil != 0}, health,
		sql.NullInt64{Int64: a.HealthCheckedAt, Valid: a.HealthCheckedAt != 0},
		nullString(a.Container), nullString(a.Image), nullString(a.Process), nullString(a.IconSlug), boolToInt(a.NoExpose),
		a.PreviewURL, a.PreviewOrientation, encodeStrings(a.AltURLs), a.NotifyNote, a.ServiceUnit)
	if err != nil {
		return fmt.Errorf("insert app %q: %w", a.ID, err)
	}
	return nil
}

// GetApp returns one non-deleted app or ErrNotFound.
func (s *Store) GetApp(ctx context.Context, id string) (App, error) {
	a, err := scanApp(s.db.QueryRowContext(ctx, `SELECT `+appColumns+` FROM apps WHERE id = ? AND deleted_at IS NULL`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return App{}, ErrNotFound
	}
	if err != nil {
		return App{}, fmt.Errorf("get app %q: %w", id, err)
	}
	return a, nil
}

// ListApps returns non-deleted apps, oldest first. The result is never nil.
func (s *Store) ListApps(ctx context.Context) ([]App, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+appColumns+` FROM apps WHERE deleted_at IS NULL ORDER BY created_at, id`)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	defer rows.Close()
	apps := []App{}
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			return nil, fmt.Errorf("scan app: %w", err)
		}
		apps = append(apps, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	return apps, nil
}

// SoftDeleteApp marks an app deleted. It returns ErrNotFound if the id does not
// exist or is already deleted.
func (s *Store) SoftDeleteApp(ctx context.Context, id string, now int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE apps SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL`, now, now, id)
	if err != nil {
		return fmt.Errorf("delete app %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete app %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
