package store

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	st, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestMigrationsIdempotent(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		st, err := Open(ctx, dir)
		if err != nil {
			t.Fatalf("open #%d: %v", i+1, err)
		}
		got, err := st.AppliedMigrations(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 17 || got[0] != "0001" || got[1] != "0002" || got[2] != "0003" || got[3] != "0004" || got[4] != "0005" || got[5] != "0006" || got[6] != "0007" || got[7] != "0008" || got[8] != "0009" || got[9] != "0010" || got[10] != "0011" || got[11] != "0012" || got[12] != "0013" || got[13] != "0014" || got[14] != "0015" || got[15] != "0016" || got[16] != "0017" {
			t.Fatalf("open #%d: applied = %v, want [0001 … 0017]", i+1, got)
		}
		_ = st.Close()
	}
}

// A database that still keeps the one quiet-hours window becomes one that
// keeps a list of windows: the old pair turns into a list of one, and nothing
// else is left of it.
func TestMigrationTurnsTheSingleQuietWindowIntoAList(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	u := url.URL{Scheme: "file", Path: filepath.Join(dir, "hearth.db"), RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// The database as the migration before this one left it, holding what an
	// earlier version saved for quiet hours.
	if _, err := db.ExecContext(ctx, `CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		v := migrationVersion(e.Name())
		if v >= "0012" {
			continue
		}
		body, err := migrationsFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, string(body)); err != nil {
			t.Fatalf("%s: %v", e.Name(), err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (version, applied_at) VALUES (?, 0)`, v); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{"dnd.enabled": "false", "dnd.start": "23:15", "dnd.end": "06:45"} {
		if _, err := db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	want := `[{"start":"23:15","end":"06:45"}]`
	if got, ok, err := st.GetSetting(ctx, "dnd.windows"); err != nil || !ok || got != want {
		t.Fatalf("dnd.windows = %q (%v, found %v), want %s", got, err, ok, want)
	}
	for _, old := range []string{"dnd.start", "dnd.end"} {
		if _, ok, err := st.GetSetting(ctx, old); err != nil || ok {
			t.Errorf("%s survived the migration (found %v, err %v)", old, ok, err)
		}
	}
	// The switch is where it was; only the windows moved.
	if v, ok, err := st.GetSetting(ctx, "dnd.enabled"); err != nil || !ok || v != "false" {
		t.Errorf("dnd.enabled = %q (found %v, err %v)", v, ok, err)
	}
	// A database that never had quiet hours set gets no list: the default applies.
	st2, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	if _, ok, err := st2.GetSetting(ctx, "dnd.windows"); err != nil || ok {
		t.Errorf("a fresh database has dnd.windows (found %v, err %v)", ok, err)
	}
}

func TestAppSourceColumns(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	a := App{ID: "jellyfin", HostID: "local", Name: "Jellyfin", Kind: "link", Owner: "user", Source: "discovered",
		Status: "active", Port: 8096, Container: "jellyfin", Image: "jellyfin/jellyfin:latest",
		Process: "docker-proxy", IconSlug: "jellyfin", CreatedAt: 1, UpdatedAt: 1}
	if err := st.InsertApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetApp(ctx, "jellyfin")
	if err != nil {
		t.Fatal(err)
	}
	if got.Container != "jellyfin" || got.Image != "jellyfin/jellyfin:latest" || got.Process != "docker-proxy" || got.IconSlug != "jellyfin" {
		t.Fatalf("source columns = %+v", got)
	}
	// An app without a source reads back empty, not NULL-scans.
	if err := st.InsertApp(ctx, App{ID: "plain", HostID: "local", Name: "Plain", Kind: "service", Owner: "t", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if got, _ = st.GetApp(ctx, "plain"); got.Container != "" || got.Image != "" || got.Process != "" || got.IconSlug != "" {
		t.Fatalf("plain app = %+v", got)
	}
}

func TestAppsCRUD(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()

	apps, err := st.ListApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if apps == nil || len(apps) != 0 {
		t.Fatalf("want empty non-nil slice, got %#v", apps)
	}

	a := App{
		ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "app",
		LocalURL: "http://127.0.0.1:5111", Owner: "openclaw", Source: "cli",
		Status: "active", Managed: true, CreatedAt: 100, UpdatedAt: 100,
	}
	if err := st.InsertApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(ctx, a); err == nil {
		t.Fatal("duplicate id should fail")
	}

	apps, err = st.ListApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Since 0005, insertApp normalizes widgets / integrations to '[]' and
	// health to 'unknown'.
	want := a
	want.Widgets, want.Integrations, want.Health = "[]", "[]", "unknown"
	if len(apps) != 1 || !reflect.DeepEqual(apps[0], want) {
		t.Fatalf("got %#v, want [%#v]", apps, want)
	}

	if err := st.SoftDeleteApp(ctx, "jjz", 200); err != nil {
		t.Fatal(err)
	}
	apps, err = st.ListApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 0 {
		t.Fatalf("deleted app still listed: %#v", apps)
	}
	if err := st.SoftDeleteApp(ctx, "jjz", 300); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v, want ErrNotFound", err)
	}
}

func TestPublishTxAndExposures(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	a := App{ID: "demo", HostID: "local", Name: "Demo", Kind: "app", Port: 5199,
		LocalURL: "http://127.0.0.1:5199", RemoteURL: "https://box.ts.net:5199/",
		Owner: "test", Source: "cli", Status: "active", Managed: true, NotifyKey: "k1", CreatedAt: 1, UpdatedAt: 1}
	exp := &Exposure{ID: "ts:5199", AppID: "demo", Kind: "tailscale-serve", RemotePort: 5199,
		Target: "http://127.0.0.1:5199", URL: a.RemoteURL, Managed: true, CreatedAt: 1}
	if err := st.PublishTx(ctx, a, exp); err != nil {
		t.Fatal(err)
	}
	// duplicate app id must roll back and leave no exposure behind
	if err := st.PublishTx(ctx, a, &Exposure{ID: "ts:9999", AppID: "demo", Kind: "x", RemotePort: 9999, Target: "t", URL: "u", Managed: true, CreatedAt: 2}); err == nil {
		t.Fatal("duplicate id should fail")
	}
	got, err := st.GetApp(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if got.NotifyKey != "k1" || got.Port != 5199 {
		t.Fatalf("got %#v", got)
	}
	exps, err := st.ListExposures(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if len(exps) != 1 || exps[0] != *exp {
		t.Fatalf("exposures = %#v", exps)
	}
	n, err := st.SoftDeleteExposures(ctx, "demo", 5)
	if err != nil || n != 1 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	exps, _ = st.ListExposures(ctx, "demo")
	if len(exps) != 0 {
		t.Fatalf("exposures after delete = %#v", exps)
	}
	// a second app may not reuse the notify key
	b := a
	b.ID = "other"
	if err := st.InsertApp(ctx, b); err == nil {
		t.Fatal("duplicate notify_key should fail")
	}
}

func TestRepublishAfterUnpublishReusesID(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	mk := func(key string, ts int64) (App, *Exposure) {
		a := App{ID: "demo", HostID: "local", Name: "Demo", Kind: "app", Port: 5199, Owner: "t", Source: "cli",
			Status: "active", Managed: true, NotifyKey: key, CreatedAt: ts, UpdatedAt: ts}
		e := &Exposure{ID: "ts:5199", AppID: "demo", Kind: "tailscale-serve", RemotePort: 5199,
			Target: "http://127.0.0.1:5199", URL: "u", Managed: true, CreatedAt: ts}
		return a, e
	}
	a, e := mk("key-one", 1)
	if err := st.PublishTx(ctx, a, e); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SoftDeleteExposures(ctx, "demo", 2); err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteApp(ctx, "demo", 2); err != nil {
		t.Fatal(err)
	}
	a2, e2 := mk("key-two", 3)
	if err := st.PublishTx(ctx, a2, e2); err != nil {
		t.Fatalf("republish with the same id must work: %v", err)
	}
	got, err := st.GetApp(ctx, "demo")
	if err != nil || got.NotifyKey != "key-two" || got.CreatedAt != 3 {
		t.Fatalf("got %#v err=%v", got, err)
	}
	exps, _ := st.ListExposures(ctx, "demo")
	if len(exps) != 1 || exps[0].CreatedAt != 3 {
		t.Fatalf("exposures = %#v", exps)
	}
	// a live app must still block a duplicate id
	if err := st.PublishTx(ctx, a2, nil); err == nil {
		t.Fatal("publishing over a live app must fail")
	}
	live, _ := st.GetApp(ctx, "demo")
	if live.NotifyKey != "key-two" {
		t.Fatal("failed duplicate publish must not clobber the live app")
	}
}

func TestNotificationsAndDigest(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	mk := func(app, title string, dnd bool, ts int64) Notification {
		return Notification{AppID: app, Title: title, RequestedLevel: "critical", Level: "passive", DNDApplied: dnd,
			Ingress: "api", CreatedAt: ts,
			Deliveries: []Delivery{{Outlet: "bark", Device: "iphone", Status: "ok", Attempts: 1, DeliveredAt: ts}}}
	}
	for i, n := range []Notification{mk("a", "one", true, 1), mk("a", "two", true, 2), mk("b", "three", true, 3), mk("a", "four", false, 4)} {
		if _, err := st.InsertNotification(ctx, n); err != nil {
			t.Fatalf("insert #%d: %v", i, err)
		}
	}
	all, err := st.ListNotifications(ctx, "", 10)
	if err != nil || len(all) != 4 || all[0].Title != "four" || len(all[0].Deliveries) != 1 || all[0].Deliveries[0].Device != "iphone" {
		t.Fatalf("all = %+v err=%v", all, err)
	}
	onlyB, _ := st.ListNotifications(ctx, "b", 10)
	if len(onlyB) != 1 || onlyB[0].Title != "three" {
		t.Fatalf("only b = %+v", onlyB)
	}
	pending, err := st.PendingDigest(ctx)
	if err != nil || len(pending) != 2 || pending[0] != (DigestCount{AppID: "a", Count: 2}) || pending[1] != (DigestCount{AppID: "b", Count: 1}) {
		t.Fatalf("pending = %+v err=%v", pending, err)
	}
	if n, err := st.MarkDigested(ctx, 9); err != nil || n != 3 {
		t.Fatalf("marked %d err=%v, want 3", n, err)
	}
	if pending, _ = st.PendingDigest(ctx); len(pending) != 0 {
		t.Fatalf("pending after mark = %+v", pending)
	}
}

func TestSettingsAndAppByNotifyKey(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if _, ok, err := st.GetSetting(ctx, "x"); err != nil || ok {
		t.Fatalf("unset setting: ok=%v err=%v", ok, err)
	}
	for _, v := range []string{"1", "2"} {
		if err := st.SetSetting(ctx, "x", v); err != nil {
			t.Fatal(err)
		}
	}
	if v, ok, _ := st.GetSetting(ctx, "x"); !ok || v != "2" {
		t.Fatalf("setting = %q ok=%v, want upsert to 2", v, ok)
	}

	a := App{ID: "demo", HostID: "local", Name: "Demo", Kind: "app", Owner: "t", Source: "cli", Status: "active", NotifyKey: "key-abc", CreatedAt: 1, UpdatedAt: 1}
	if err := st.InsertApp(ctx, a); err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetAppByNotifyKey(ctx, "key-abc"); err != nil || got.ID != "demo" {
		t.Fatalf("got %+v err=%v", got, err)
	}
	if _, err := st.GetAppByNotifyKey(ctx, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty key err = %v", err)
	}
	if err := st.SoftDeleteApp(ctx, "demo", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetAppByNotifyKey(ctx, "key-abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted app's key must stop working, err = %v", err)
	}
}

func TestBarkRefsReplaceOnlyScannedRoots(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	r := func(file string, line int) BarkRef {
		return BarkRef{File: file, Line: line, Kind: "api-url", Snippet: "s", Status: "discovered", ScannedAt: 1}
	}
	if err := st.ReplaceBarkRefs(ctx, []string{"/a", "/b"}, []BarkRef{r("/a/x.sh", 1), r("/b/y.sh", 2), r("/b/sub/z.sh", 3)}); err != nil {
		t.Fatal(err)
	}
	// rescan only /b: /a stays, old /b entries are replaced, "/bb" is not under /b
	if err := st.ReplaceBarkRefs(ctx, []string{"/b"}, []BarkRef{r("/b/new.sh", 9), r("/bb/keep.sh", 1)}); err != nil {
		t.Fatal(err)
	}
	got, err := st.ListBarkRefs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, g := range got {
		files = append(files, g.File)
	}
	want := "/a/x.sh /b/new.sh /bb/keep.sh"
	if strings.Join(files, " ") != want {
		t.Fatalf("files = %v, want %s", files, want)
	}
}

// Access ports and tailnet entries share the exposures table and are told
// apart by kind; only a row flagged at deletion time counts as an entry left
// behind.
func TestLanProxyRowsAndOrphans(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	a := App{ID: "demo", HostID: "local", Name: "Demo", Kind: "service", Port: 5199, NoExpose: true,
		LocalURL: "http://127.0.0.1:5199", Owner: "test", Source: "cli", Status: "active", Managed: true, NotifyKey: "k1", CreatedAt: 1, UpdatedAt: 1}
	ts := &Exposure{ID: "ts:5199", AppID: "demo", Kind: KindTailscaleServe, RemotePort: 5199,
		Target: "http://127.0.0.1:5199", URL: "https://box.ts.net:5199/", Managed: true, CreatedAt: 1}
	lan := &Exposure{ID: "lan:8500", AppID: "demo", Kind: KindLanProxy, RemotePort: 8500,
		Target: "http://127.0.0.1:5199", URL: "http://127.0.0.1:5199", Managed: true, CreatedAt: 1}
	if err := st.PublishTx(ctx, a, ts, lan); err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetApp(ctx, "demo"); err != nil || !got.NoExpose {
		t.Fatalf("no_expose did not round-trip: %+v %v", got, err)
	}
	if all, _ := st.ListExposures(ctx, "demo"); len(all) != 2 {
		t.Fatalf("exposures = %+v", all)
	}
	if only, _ := st.ListExposuresOf(ctx, "demo", KindTailscaleServe); len(only) != 1 || only[0] != *ts {
		t.Fatalf("tailnet rows = %+v", only)
	}
	if only, _ := st.ListExposuresOf(ctx, "demo", KindLanProxy); len(only) != 1 || only[0] != *lan {
		t.Fatalf("access port rows = %+v", only)
	}
	if ports, _ := st.Reads().LanPorts(ctx); len(ports) != 1 || ports["demo"] != 8500 {
		t.Fatalf("lan ports = %v", ports)
	}
	if p, _ := st.LanPort(ctx, "demo"); p != 8500 {
		t.Fatalf("LanPort = %d", p)
	}
	if p, _ := st.LanPort(ctx, "nope"); p != 0 {
		t.Fatalf("an app without a port must give 0, got %d", p)
	}
	// Repointing keeps the port.
	if err := st.SetLanProxyTarget(ctx, "demo", "http://127.0.0.1:5200"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := st.LiveLanProxies(ctx); len(rows) != 1 || rows[0].RemotePort != 8500 || rows[0].Target != "http://127.0.0.1:5200" {
		t.Fatalf("access port rows = %+v", rows)
	}
	// A release (--keep-serve) ends ownership without flagging anything.
	if err := st.ReleaseExposures(ctx, "demo", 5); err != nil {
		t.Fatal(err)
	}
	if orphans, _ := st.OrphanExposures(ctx); len(orphans) != 0 {
		t.Fatalf("released rows are not orphans: %+v", orphans)
	}
	if rows, _ := st.ListManagedExposures(ctx, KindTailscaleServe); len(rows) != 0 {
		t.Fatalf("released rows are no longer managed: %+v", rows)
	}
	if live, _ := st.ListExposures(ctx, "demo"); len(live) != 0 {
		t.Fatalf("released rows = %+v", live)
	}

	// Left behind on purpose: flagged, then found, then dropped once dealt with.
	b := App{ID: "two", HostID: "local", Name: "Two", Kind: "service", Port: 5200, Owner: "test", Source: "cli", Status: "active", CreatedAt: 2, UpdatedAt: 2}
	bts := &Exposure{ID: "ts:5200", AppID: "two", Kind: KindTailscaleServe, RemotePort: 5200, Target: "http://127.0.0.1:5200", URL: "https://box.ts.net:5200/", Managed: true, CreatedAt: 2}
	blan := &Exposure{ID: "lan:8501", AppID: "two", Kind: KindLanProxy, RemotePort: 8501, Target: "http://127.0.0.1:5200", URL: "http://127.0.0.1:5200", Managed: true, CreatedAt: 2}
	if err := st.PublishTx(ctx, b, bts, blan); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkOrphanExposures(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SoftDeleteExposures(ctx, "two", 6); err != nil {
		t.Fatal(err)
	}
	orphans, err := st.OrphanExposures(ctx)
	if err != nil || len(orphans) != 1 || orphans[0].ID != "ts:5200" || !orphans[0].Managed {
		t.Fatalf("orphans = %+v %v: only the tailnet entry is flagged, not the access port", orphans, err)
	}
	if err := st.DeleteExposure(ctx, "ts:5200"); err != nil {
		t.Fatal(err)
	}
	if orphans, _ = st.OrphanExposures(ctx); len(orphans) != 0 {
		t.Fatalf("orphans after the cleanup = %+v", orphans)
	}
	// An access port row is dropped for good when its app leaves this machine.
	if err := st.DeleteLanProxy(ctx, "two"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := st.ListExposuresOf(ctx, "two", KindLanProxy); len(rows) != 0 {
		t.Fatalf("access port rows = %+v", rows)
	}
}

// A row's id is its port. After an app is deleted its rows only get a
// deleted_at, so the next app that gets the same ports must still be stored.
func TestAPortFreedByADeletedAppCanBeUsedAgain(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	publish := func(id string, port int) {
		t.Helper()
		a := App{ID: id, HostID: "local", Name: id, Kind: "service", Port: port, Owner: "test", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}
		ts := &Exposure{ID: "ts:8443", AppID: id, Kind: KindTailscaleServe, RemotePort: 8443, Target: "http://127.0.0.1:5999", URL: "https://box.ts.net:8443/", Managed: true, CreatedAt: 1}
		lan := &Exposure{ID: "lan:8500", AppID: id, Kind: KindLanProxy, RemotePort: 8500, Target: "http://127.0.0.1:5999", URL: "http://127.0.0.1:5999", Managed: true, CreatedAt: 1}
		if err := st.PublishTx(ctx, a, ts, lan); err != nil {
			t.Fatal(err)
		}
	}
	publish("first", 5999)
	if n, err := st.SoftDeleteExposures(ctx, "first", 5); err != nil || n != 2 {
		t.Fatalf("delete exposures: n=%d err=%v", n, err)
	}
	if err := st.SoftDeleteApp(ctx, "first", 5); err != nil {
		t.Fatal(err)
	}
	publish("second", 5999)
	exps, err := st.ListExposures(ctx, "second")
	if err != nil || len(exps) != 2 {
		t.Fatalf("second app's exposures = %+v err = %v", exps, err)
	}
	// The history of the first app gave way to the second: one row per id.
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM exposures`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows = %d err = %v", n, err)
	}
	// A live row is never replaced: the same id for another live app still fails.
	if err := st.InsertExposure(ctx, Exposure{ID: "lan:8500", AppID: "second", Kind: KindLanProxy, RemotePort: 8500, Target: "t", URL: "u", Managed: true, CreatedAt: 2}); err == nil {
		t.Fatal("a live row must not be replaced")
	}
}
