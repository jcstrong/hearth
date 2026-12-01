package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// TestMigration0005 hand-builds a 0001–0004 database with one legacy app row
// (kind='app') and checks that opening it applies 0005 (M4 批次计划 S1).
func TestMigration0005(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hearth.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_init.sql", "0002_publish.sql", "0003_notify.sql", "0004_ui.sql"} {
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name[:4], time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO apps (id, host_id, name, kind, source, status, managed, created_at, updated_at)
		 VALUES ('old', 'local', 'Old App', 'app', 'cli', 'active', 1, 100, 100)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("open with 0005: %v", err)
	}
	defer st.Close()

	apps, err := st.ListApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 {
		t.Fatalf("apps = %#v", apps)
	}
	a := apps[0]
	if a.Kind != "service" {
		t.Errorf("kind = %q, want service", a.Kind)
	}
	if a.Widgets != "[]" || a.Integrations != "[]" {
		t.Errorf("widgets = %q, integrations = %q, want [] []", a.Widgets, a.Integrations)
	}
	if a.Health != "unknown" {
		t.Errorf("health = %q, want unknown", a.Health)
	}
	versions, err := st.AppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) < 5 || versions[4] != "0005" {
		t.Fatalf("applied = %v, want 0005 applied", versions)
	}
	// Opening again must be a no-op.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st2, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}
	defer st2.Close()
}

func TestAppIDTaken(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if err := st.InsertApp(ctx, App{ID: "a", HostID: "local", Name: "A", Kind: "service", Owner: "t", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id   string
		want bool
	}{
		{"a", true},        // live row
		{"missing", false}, // no row
	}
	for _, tc := range cases {
		got, err := st.Reads().AppIDTaken(ctx, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("AppIDTaken(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
	if err := st.SoftDeleteApp(ctx, "a", 2); err != nil {
		t.Fatal(err)
	}
	got, err := st.Reads().AppIDTaken(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if !got {
		t.Error("soft-deleted rows must count as taken")
	}
}

func TestUnreadCounts(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	seed := func(appID string) {
		t.Helper()
		if _, err := st.InsertNotification(ctx, Notification{AppID: appID, Title: "t", RequestedLevel: "active", Level: "active", CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	for _, appID := range []string{"a", "a", "b", "a", "b"} {
		seed(appID)
	}
	got, err := st.Reads().UnreadCounts(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"a": 1, "b": 2}
	if len(got) != len(want) || got["a"] != want["a"] || got["b"] != want["b"] {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// TestMigration0011 builds a database as it was at 0010, with an app in it,
// and checks that opening it adds the two preview columns as empty strings.
func TestMigration0011(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	db, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "hearth.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"0001_init.sql", "0002_publish.sql", "0003_notify.sql", "0004_ui.sql",
		"0005_apps.sql", "0006_widgets.sql", "0007_app_source.sql", "0008_snapshots.sql", "0009_webpush.sql", "0010_network.sql"} {
		body, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`, name[:4], time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO apps (id, host_id, name, kind, source, status, managed, created_at, updated_at)
		 VALUES ('old', 'local', 'Old App', 'link', 'cli', 'active', 1, 100, 100)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(ctx, dir)
	if err != nil {
		t.Fatalf("open with 0011: %v", err)
	}
	defer st.Close()
	versions, err := st.AppliedMigrations(ctx)
	if err != nil || len(versions) != 13 || versions[10] != "0011" {
		t.Fatalf("applied = %v, err = %v, want 0001 … 0011 and the rest", versions, err)
	}
	a, err := st.GetApp(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	if a.PreviewURL != "" || a.PreviewOrientation != "" {
		t.Errorf("old app's preview settings = %q / %q, want empty", a.PreviewURL, a.PreviewOrientation)
	}
}

func TestAppMetaPut(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if err := st.InsertApp(ctx, App{ID: "a", HostID: "local", Name: "A", Kind: "link", Owner: "t", Source: "manual", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if m, err := st.Reads().AppMeta(ctx, "a"); err != nil {
		t.Fatalf("read meta of existing app: %v", err)
	} else if m.PreviewURL != "" || m.PreviewOrientation != "" {
		t.Fatalf("a new app's preview settings = %q / %q, want empty", m.PreviewURL, m.PreviewOrientation)
	}
	err := st.WithTx(ctx, func(tx *Tx) error {
		return tx.PutAppMeta(ctx, "a", AppMeta{
			Name: "A2", Description: "d", URL: "http://h/", Workdir: "/home/user/apps/a", IconDef: `{"src":"lib:immich"}`,
			Widgets: `[{"name":"today","sizes":["m"],"refresh":0}]`, Integrations: `[{"name":"api"}]`,
			PreviewURL: "http://h/mobile/", PreviewOrientation: "portrait",
		}, 9)
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := st.Reads().AppMeta(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	want := AppMeta{Name: "A2", Description: "d", URL: "http://h/", Workdir: "/home/user/apps/a", IconDef: `{"src":"lib:immich"}`,
		Widgets: `[{"name":"today","sizes":["m"],"refresh":0}]`, Integrations: `[{"name":"api"}]`,
		PreviewURL: "http://h/mobile/", PreviewOrientation: "portrait"}
	if m != want {
		t.Fatalf("got %+v, want %+v", m, want)
	}
	// The app row carries the same columns, for the home-screen shape and the agent context.
	if a, err := st.GetApp(ctx, "a"); err != nil || a.PreviewURL != "http://h/mobile/" || a.PreviewOrientation != "portrait" || a.Workdir != "/home/user/apps/a" {
		t.Fatalf("app preview settings / workdir = %q / %q / %q, err = %v", a.PreviewURL, a.PreviewOrientation, a.Workdir, err)
	}
	// empty widgets / integrations normalize to '[]'; the preview settings are
	// written back as given, "" included; an empty workdir is NULL again
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.PutAppMeta(ctx, "a", AppMeta{Name: "A"}, 10) }); err != nil {
		t.Fatal(err)
	}
	m, _ = st.Reads().AppMeta(ctx, "a")
	if m.Widgets != "[]" || m.Integrations != "[]" || m.IconDef != "" || m.Workdir != "" || m.PreviewURL != "" || m.PreviewOrientation != "" {
		t.Fatalf("normalized meta = %+v", m)
	}
	var nulls int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM apps WHERE id = 'a' AND (preview_url IS NULL OR preview_orientation IS NULL OR workdir IS NOT NULL)`).Scan(&nulls); err != nil || nulls != 0 {
		t.Fatalf("rows with NULL preview columns or a workdir = %d, err = %v", nulls, err)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.PutAppMeta(ctx, "missing", AppMeta{Name: "x"}, 1) }); err != ErrNotFound {
		t.Fatalf("missing app err = %v, want ErrNotFound", err)
	}
	// deleted rows are hidden
	if err := st.SoftDeleteApp(ctx, "a", 11); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Reads().AppMeta(ctx, "a"); err != ErrNotFound {
		t.Fatalf("deleted app err = %v, want ErrNotFound", err)
	}
}

func TestSetAppMuteAndKey(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if err := st.InsertApp(ctx, App{ID: "a", HostID: "local", Name: "A", Kind: "service", Owner: "t", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAppMute(ctx, "a", 1763300000000, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.SetAppNotifyKey(ctx, "a", "k2", 3); err != nil {
		t.Fatal(err)
	}
	a, err := st.GetApp(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if a.MutedUntil != 1763300000000 || a.NotifyKey != "k2" || a.UpdatedAt != 3 {
		t.Fatalf("app = %+v", a)
	}
	if err := st.SetAppMute(ctx, "a", 0, 4); err != nil {
		t.Fatal(err)
	}
	a, _ = st.GetApp(ctx, "a")
	if a.MutedUntil != 0 {
		t.Fatalf("mute not cleared: %d", a.MutedUntil)
	}
	if err := st.SetAppMute(ctx, "missing", 1, 1); err != ErrNotFound {
		t.Fatalf("missing app err = %v, want ErrNotFound", err)
	}
}

func TestClearCandidateApp(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	for _, id := range []string{"p1", "p2"} {
		if _, err := st.db.ExecContext(ctx,
			`INSERT INTO candidates (id, source, port, bind, name, local_url, first_seen, last_seen, app_id)
			 VALUES (?, 'port', 1, 'all', 'x', 'http://127.0.0.1:1/', 1, 1, ?)`, id, "a"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.ExecContext(ctx,
		`INSERT INTO candidates (id, source, port, bind, name, local_url, first_seen, last_seen)
		 VALUES ('p3', 'port', 2, 'all', 'y', 'http://127.0.0.1:2/', 1, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := st.ClearCandidateApp(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	var linked int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM candidates WHERE app_id = 'a'`).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if linked != 0 {
		t.Fatalf("%d candidates still linked", linked)
	}
	// clearing an unknown app is a no-op, not an error
	if err := st.ClearCandidateApp(ctx, "nope"); err != nil {
		t.Fatal(err)
	}
}

func TestSettingTx(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.PutSetting(ctx, "k", "v1"); err != nil {
			return err
		}
		return tx.PutSetting(ctx, "k", "v2") // upsert inside one tx
	})
	if err != nil {
		t.Fatal(err)
	}
	v, ok, err := st.Reads().Setting(ctx, "k")
	if err != nil || !ok || v != "v2" {
		t.Fatalf("v = %q ok = %v err = %v", v, ok, err)
	}
	if _, ok, err := st.Reads().Setting(ctx, "unset"); err != nil || ok {
		t.Fatalf("unset key: ok = %v err = %v", ok, err)
	}
}
