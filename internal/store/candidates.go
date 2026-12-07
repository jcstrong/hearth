package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// CandidateRow is one row of the candidates table. The nullable
// columns (bind_ip, title, process, container, image, icon_slug, url,
// remote_url, app_id) come back as "" when NULL. AltPorts lists the other
// ports merged into this candidate; it is empty for a single-port candidate.
type CandidateRow struct {
	ID, Source string
	Port       int
	AltPorts   []int
	AltURLs    []string
	Bind, BindIP, Name, Title, Process, Container, Image,
	IconSlug, URL, LocalURL, RemoteURL, AppID string
	FirstSeen, LastSeen int64
	Gone                bool
	NonHTML             bool
	Visibility          string // "", "other", "normal"
}

const candidateColumns = `id, source, port, bind, bind_ip, name, title, process, container, image, icon_slug, url, local_url, remote_url, app_id, first_seen, last_seen, gone, alt_ports, non_html, visibility, alt_urls`

func scanCandidate(r rowScanner) (CandidateRow, error) {
	var c CandidateRow
	var bindIP, title, process, container, image, iconSlug, u, remote, appID sql.NullString
	var altPorts, altURLs sql.NullString
	var gone, nonHTML int
	err := r.Scan(&c.ID, &c.Source, &c.Port, &c.Bind, &bindIP, &c.Name, &title, &process, &container, &image,
		&iconSlug, &u, &c.LocalURL, &remote, &appID, &c.FirstSeen, &c.LastSeen, &gone, &altPorts, &nonHTML, &c.Visibility, &altURLs)
	if err != nil {
		return c, err
	}
	c.BindIP, c.Title, c.Process, c.Container, c.Image = bindIP.String, title.String, process.String, container.String, image.String
	c.IconSlug, c.URL, c.RemoteURL, c.AppID = iconSlug.String, u.String, remote.String, appID.String
	c.Gone = gone != 0
	c.NonHTML = nonHTML != 0
	c.AltPorts = decodePorts(altPorts.String)
	c.AltURLs = decodeStrings(altURLs.String)
	return c, nil
}

// encodePorts stores a port list as a JSON array; nil and empty both give "[]".
func encodePorts(ports []int) string {
	if len(ports) == 0 {
		return "[]"
	}
	b, err := json.Marshal(ports)
	if err != nil {
		panic("store: port list is not JSON-encodable: " + err.Error())
	}
	return string(b)
}

// decodePorts reads a stored port list; missing or corrupted text gives nil.
func decodePorts(raw string) []int {
	if raw == "" {
		return nil
	}
	var ports []int
	if err := json.Unmarshal([]byte(raw), &ports); err != nil || len(ports) == 0 {
		return nil
	}
	return ports
}

// encodeStrings stores a string list as a JSON array; nil and empty both give "[]".
func encodeStrings(xs []string) string {
	if len(xs) == 0 {
		return "[]"
	}
	b, err := json.Marshal(xs)
	if err != nil {
		panic("store: string list is not JSON-encodable: " + err.Error())
	}
	return string(b)
}

// decodeStrings reads a stored string list; missing or corrupted text gives nil.
func decodeStrings(raw string) []string {
	if raw == "" {
		return nil
	}
	var xs []string
	if err := json.Unmarshal([]byte(raw), &xs); err != nil || len(xs) == 0 {
		return nil
	}
	return xs
}

// UpsertCandidates stores one scan's rows in a single transaction:
// existing rows keep first_seen and app_id (when the new row has
// none), take the new fields with last_seen = scanAt and gone = 0; rows absent
// from this scan are marked gone = 1 and keep their app_id.
func (s *Store) UpsertCandidates(ctx context.Context, scanAt int64, rows []CandidateRow) error {
	return s.WithTx(ctx, func(tx *Tx) error {
		for _, c := range rows {
			nonHTML := 0
			if c.NonHTML {
				nonHTML = 1
			}
			if _, err := tx.q.ExecContext(ctx, `
				INSERT INTO candidates (id, source, port, bind, bind_ip, name, title, process, container, image,
				                        icon_slug, url, local_url, remote_url, app_id, first_seen, last_seen, gone, alt_ports, non_html, alt_urls)
				VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,?,?,?)
				ON CONFLICT(id) DO UPDATE SET
					source = excluded.source, port = excluded.port, bind = excluded.bind,
					bind_ip = excluded.bind_ip, name = excluded.name, title = excluded.title,
					process = excluded.process, container = excluded.container, image = excluded.image,
					icon_slug = excluded.icon_slug, url = excluded.url, local_url = excluded.local_url,
					remote_url = excluded.remote_url, alt_ports = excluded.alt_ports,
					non_html = excluded.non_html, alt_urls = excluded.alt_urls,
					app_id = COALESCE(excluded.app_id, candidates.app_id),
					last_seen = excluded.last_seen, gone = 0`,
				c.ID, c.Source, c.Port, c.Bind, nullString(c.BindIP), c.Name, nullString(c.Title),
				nullString(c.Process), nullString(c.Container), nullString(c.Image), nullString(c.IconSlug),
				nullString(c.URL), c.LocalURL, nullString(c.RemoteURL), nullString(c.AppID), scanAt, scanAt,
				encodePorts(c.AltPorts), nonHTML, encodeStrings(c.AltURLs)); err != nil {
				return fmt.Errorf("upsert candidate %q: %w", c.ID, err)
			}
		}
		q := `UPDATE candidates SET gone = 1 WHERE gone = 0`
		args := []any{}
		if len(rows) > 0 {
			ph := make([]string, len(rows))
			for i, c := range rows {
				ph[i] = "?"
				args = append(args, c.ID)
			}
			q += ` AND id NOT IN (` + strings.Join(ph, ",") + `)`
		}
		if _, err := tx.q.ExecContext(ctx, q, args...); err != nil {
			return fmt.Errorf("mark candidates gone: %w", err)
		}
		return nil
	})
}

// ListCandidates returns the live candidates, by name then id (GET
// /api/candidates). One linked to a deleted app is left out: the app is
// under「已删除」, and the service goes back to being found once it is
// restored.
func (r Reads) ListCandidates(ctx context.Context) ([]CandidateRow, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+candidateColumns+` FROM candidates
		WHERE gone = 0 AND NOT (app_id IS NOT NULL AND EXISTS (SELECT 1 FROM apps a WHERE a.id = candidates.app_id AND a.deleted_at IS NOT NULL))
		ORDER BY name, id`)
	if err != nil {
		return nil, fmt.Errorf("list candidates: %w", err)
	}
	defer rows.Close()
	out := []CandidateRow{}
	for rows.Next() {
		c, err := scanCandidate(rows)
		if err != nil {
			return nil, fmt.Errorf("scan candidate: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCandidate returns one candidate including gone rows; ErrNotFound when the
// id does not exist.
func (r Reads) GetCandidate(ctx context.Context, id string) (CandidateRow, error) {
	c, err := scanCandidate(r.q.QueryRowContext(ctx, `SELECT `+candidateColumns+` FROM candidates WHERE id = ?`, id))
	if isNoRows(err) {
		return CandidateRow{}, ErrNotFound
	}
	if err != nil {
		return CandidateRow{}, fmt.Errorf("get candidate %q: %w", id, err)
	}
	return c, nil
}

// DeleteStaleCandidates physically removes candidates that have been gone
// since before the given time (ms), were never adopted, and carry no explicit
// visibility override ("other" / "normal"). It returns how many rows went away.
func (s *Store) DeleteStaleCandidates(ctx context.Context, before int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM candidates WHERE gone = 1 AND app_id IS NULL AND visibility = '' AND last_seen < ?`, before)
	if err != nil {
		return 0, fmt.Errorf("delete stale candidates: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("delete stale candidates: %w", err)
	}
	return n, nil
}

// SetCandidateVisibility updates the user's discovery override for a candidate
// ("normal" when adopted into 发现 · 端口 / Docker, or "" for auto).
func (s *Store) SetCandidateVisibility(ctx context.Context, id, visibility string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE candidates SET visibility = ? WHERE id = ?`, visibility, id)
	if err != nil {
		return fmt.Errorf("set candidate visibility %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set candidate visibility %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetCandidateApp links a candidate to the app an adopt created, promoting any
// non-HTML / suppressed candidate to normal visibility so it returns to
// 发现 · 端口 / Docker if later taken off the board.
func (t *Tx) SetCandidateApp(ctx context.Context, id, appID string) error {
	res, err := t.q.ExecContext(ctx, `UPDATE candidates SET app_id = ?, visibility = CASE WHEN visibility = 'other' OR non_html != 0 THEN 'normal' ELSE visibility END WHERE id = ?`, appID, id)
	if err != nil {
		return fmt.Errorf("set candidate app %q: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("set candidate app %q: %w", id, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// CandidatesStamp is the Watcher's change signal over the live rows: their
// count, max last_seen and how many link to an app.
func (r Reads) CandidatesStamp(ctx context.Context) (count int, maxSeen int64, adopted int, err error) {
	var max, adoptedN sql.NullInt64
	if err := r.q.QueryRowContext(ctx,
		`SELECT COUNT(*), MAX(last_seen), SUM(app_id IS NOT NULL) FROM candidates WHERE gone = 0`).
		Scan(&count, &max, &adoptedN); err != nil {
		return 0, 0, 0, fmt.Errorf("candidates stamp: %w", err)
	}
	return count, max.Int64, int(adoptedN.Int64), nil
}
