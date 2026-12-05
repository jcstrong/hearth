package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	_ "modernc.org/sqlite"
)

// newV1Svc is newSvc but also returns the store, for raw seeding.
func newV1Svc(t *testing.T) (*Services, *store.Store) {
	t.Helper()
	svc, st := newV1SvcAt(t, t.TempDir())
	return svc, st
}

func newV1SvcAt(t *testing.T, dir string) (*Services, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{
		Store: st, Prober: fakeProber{5199: netprobe.Loopback}, Tailnet: newFakeTailnet("{}"),
		PortPool: [2]int{8443, 8445},
		Now:      func() time.Time { return time.Unix(1000, 0) },
		NewKey:   func() string { return "testkey" },
	})
	return svc, st
}

func TestAddLink(t *testing.T) {
	svc, st := newV1Svc(t)
	ctx := context.Background()

	bad := []struct {
		name string
		req  NewLinkApp
		code string
	}{
		{"empty name", NewLinkApp{URL: "http://h/"}, "invalid_argument"},
		{"name over 40", NewLinkApp{Name: strings.Repeat("长", 41), URL: "http://h/"}, "invalid_argument"},
		{"ftp scheme", NewLinkApp{Name: "X", URL: "ftp://h/"}, "invalid_url"},
		{"user info", NewLinkApp{Name: "X", URL: "http://u:p@h/"}, "invalid_url"},
		{"relative", NewLinkApp{Name: "X", URL: "/relative"}, "invalid_url"},
		{"over 2048", NewLinkApp{Name: "X", URL: "http://h/" + strings.Repeat("a", 2100)}, "invalid_url"},
		{"unknown lib icon", NewLinkApp{Name: "Immich", URL: "http://192.168.1.10:2283/", Icon: "lib:nope"}, "invalid_icon"},
	}
	for _, tc := range bad {
		_, err := svc.Apps.AddLink(ctx, ActorUser, tc.req)
		if errCode(err) != tc.code {
			t.Errorf("%s: code = %s, want %s", tc.name, errCode(err), tc.code)
		}
	}

	app, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Immich", URL: "http://192.168.1.10:2283/", Icon: "lib:immich"})
	if err != nil {
		t.Fatal(err)
	}
	if app.ID != "immich" || app.Kind != "link" || app.Source != "manual" || app.Owner != "user" || app.Managed {
		t.Fatalf("app = %+v", app)
	}
	for i, want := range []string{"immich-2", "immich-3"} {
		a, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Immich", URL: "http://192.168.1.10:228" + string(rune('4'+i)) + "/"})
		if err != nil {
			t.Fatal(err)
		}
		if a.ID != want {
			t.Fatalf("same name #%d: id = %q, want %q", i+2, a.ID, want)
		}
	}

	// duplicate URL or subpath on same non-standard service port is rejected
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Dup", URL: "http://192.168.1.10:2283/"}); errCode(err) != "app_already_exists_for_url" {
		t.Fatalf("duplicate url code = %s, want app_already_exists_for_url", errCode(err))
	}
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "DupSub", URL: "http://192.168.1.10:2283/photos"}); errCode(err) != "app_already_exists_for_url" {
		t.Fatalf("subpath on existing service port code = %s, want app_already_exists_for_url", errCode(err))
	}

	a, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "家里", URL: "http://192.168.1.10:2299/"})
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^link-[a-z0-9]{6}$`).MatchString(a.ID) {
		t.Fatalf("non-ASCII name id = %q", a.ID)
	}

	// a soft-deleted plex still holds the id; a new "Plex" becomes plex-2
	if err := st.InsertApp(ctx, store.App{ID: "plex", HostID: "local", Name: "Plex", Kind: "service", Owner: "t", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteApp(ctx, "plex", 2); err != nil {
		t.Fatal(err)
	}
	a, err = svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Plex", URL: "http://192.168.1.10:32400/"})
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != "plex-2" {
		t.Fatalf("id = %q, want plex-2", a.ID)
	}
}

func TestValidateWidgets(t *testing.T) {
	d := func(name string, sizes ...uikit.Size) WidgetDecl { return WidgetDecl{Name: name, Sizes: sizes} }
	cases := []struct {
		name string
		kind string
		ws   []WidgetDecl
		code string
		hint string
	}{
		{"link cannot declare app-hosted page", "link", []WidgetDecl{d("today", "m")}, "app_kind_mismatch", ""},
		{"link embed ok", "link", []WidgetDecl{{Name: "player", Source: WidgetSourceEmbed, Sizes: []uikit.Size{"m"}, Embed: &WidgetEmbed{URL: "https://box.ts.net:58090/"}}}, "", ""},
		{"link template ok", "link", []WidgetDecl{{Name: "stats", Source: WidgetSourceTemplate, Sizes: []uikit.Size{"s", "m"}, Refresh: 300, Template: &WidgetTemplate{Kind: "metric", DataURL: "http://127.0.0.1:5111/api/widget"}}}, "", ""},
		{"link hearth-hosted page ok", "link", []WidgetDecl{{Name: "custom", Source: WidgetSourcePage, Sizes: []uikit.Size{"m"}, Page: &WidgetPage{Hosting: WidgetHostingHearth, Version: 1, Entry: "index.html"}}}, "", ""},
		{"uppercase name", "service", []WidgetDecl{d("Today", "m")}, "invalid_widget", ""},
		{"no sizes", "service", []WidgetDecl{d("today")}, "invalid_widget", ""},
		{"icon size", "service", []WidgetDecl{d("today", "icon")}, "invalid_widget", ""},
		{"dup size in one decl", "service", []WidgetDecl{d("today", "m", "m")}, "invalid_widget", ""},
		{"refresh too small", "service", []WidgetDecl{{Name: "today", Sizes: []uikit.Size{"m"}, Refresh: 30}}, "invalid_widget", ""},
		{"refresh too large", "service", []WidgetDecl{{Name: "today", Sizes: []uikit.Size{"m"}, Refresh: 86401}}, "invalid_widget", ""},
		{"size taken", "service", []WidgetDecl{d("a", "m"), d("b", "m", "l")}, "widget_size_taken", `size m is already declared by "a"`},
		{"nine decls", "static", []WidgetDecl{
			d("a", "s"), d("b", "m"), d("c", "l"), d("d", "xl"), {Name: "e1"}, {Name: "e2"}, {Name: "e3"}, {Name: "e4"}, {Name: "e5"},
		}, "invalid_widget", ""},
		{"static ok", "static", []WidgetDecl{d("today", "m", "l"), {Name: "s1", Sizes: []uikit.Size{"s"}, Refresh: 600}}, "", ""},
		{"xl max refresh ok", "service", []WidgetDecl{{Name: "x", Sizes: []uikit.Size{"xl"}, Refresh: 86400}}, "", ""},
	}
	for _, tc := range cases {
		err := validateWidgets(tc.kind, tc.ws)
		if tc.code == "" {
			if err != nil {
				t.Errorf("%s: unexpected error %v", tc.name, err)
			}
			continue
		}
		if errCode(err) != tc.code {
			t.Errorf("%s: code = %s, want %s", tc.name, errCode(err), tc.code)
		}
		if tc.hint != "" && fixHint(err) != tc.hint {
			t.Errorf("%s: fix_hint = %q, want %q", tc.name, fixHint(err), tc.hint)
		}
	}
}

func TestValidateIntegrations(t *testing.T) {
	cases := []struct {
		name string
		xs   []Integration
	}{
		{"empty name", []Integration{{Name: "", URL: "http://h/"}}},
		{"name over 40", []Integration{{Name: strings.Repeat("n", 41)}}},
		{"url with query", []Integration{{Name: "n", URL: "http://h/?key=1"}}},
		{"url with user info", []Integration{{Name: "n", URL: "http://u@h/"}}},
		{"url wrong scheme", []Integration{{Name: "n", URL: "ftp://h"}}},
		{"note over 200", []Integration{{Name: "n", Note: strings.Repeat("x", 201)}}},
		{"eleven", func() []Integration {
			xs := make([]Integration, 11)
			for i := range xs {
				xs[i] = Integration{Name: "n"}
			}
			return xs
		}()},
	}
	for _, tc := range cases {
		if err := validateIntegrations(tc.xs); errCode(err) != "invalid_integration" {
			t.Errorf("%s: code = %s", tc.name, errCode(err))
		}
	}
	good := [][]Integration{
		{{Name: "高德地图 API", URL: "https://restapi.amap.com/v3", Note: "查路线"}},
		{{Name: "only name"}},
	}
	for _, xs := range good {
		if err := validateIntegrations(xs); err != nil {
			t.Errorf("%+v: unexpected error %v", xs, err)
		}
	}
}

func TestSetMeta(t *testing.T) {
	svc, _ := newV1Svc(t)
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "A", URL: "http://192.168.1.10:8096/"}); err != nil {
		t.Fatal(err)
	}

	// ① url on a service app
	_, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{URL: strp("http://h/")}, false)
	if errCode(err) != "app_kind_mismatch" {
		t.Fatalf("① code = %s", errCode(err))
	}

	// ② link url change: applied, change kind=app, target app:a, summary
	url := "http://192.168.1.10:9096/"
	res, err := svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{URL: &url}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "applied" || res.ChangeID == "" || res.Result.URL != url {
		t.Fatalf("② res = %+v", res)
	}
	changes, err := svc.UI.Changes(ctx, ChangeQuery{})
	if err != nil {
		t.Fatal(err)
	}
	c := changes[0]
	if c.Kind != "app" || c.Target != "app:a" || c.Summary != "修改 A 的信息" {
		t.Fatalf("② change = %+v", c)
	}

	// ③ rename only
	name := "B"
	res, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{Name: &name}, false)
	if err != nil {
		t.Fatal(err)
	}
	changes, _ = svc.UI.Changes(ctx, ChangeQuery{})
	if changes[0].Summary != "把 A 改名为 B" {
		t.Fatalf("③ summary = %q", changes[0].Summary)
	}

	// ④ dry run writes nothing
	one := []WidgetDecl{{Name: "today", Sizes: []uikit.Size{"m"}}}
	res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Widgets: &one}, true)
	if err != nil || res.Status != "dry_run" {
		t.Fatalf("④ res = %+v err = %v", res, err)
	}
	app, err := svc.Apps.Get(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if app.Widgets != "[]" {
		t.Fatalf("④ dry run wrote widgets %q", app.Widgets)
	}

	// ⑤ empty patch
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{}, false); errCode(err) != "empty_patch" {
		t.Fatalf("⑤ code = %s", errCode(err))
	}

	// ⑥ local_url / remote_url edit on link / discovered app, and rejected on service app
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{LocalURL: strp("http://192.168.1.10:5199/")}, false); errCode(err) != "app_kind_mismatch" {
		t.Fatalf("⑥ service local_url code = %s", errCode(err))
	}
	lu := "http://192.168.31.162:8123/"
	ru := "http://100.90.80.9:8123/"
	res, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{LocalURL: &lu, RemoteURL: &ru}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Result.LocalURL != lu || res.Result.RemoteURL != ru {
		t.Fatalf("⑥ res = %+v", res.Result)
	}
	gotA, err := svc.Apps.Get(ctx, "a")
	if err != nil || gotA.LocalURL != lu || gotA.RemoteURL != ru {
		t.Fatalf("⑥ stored = %+v err = %v", gotA, err)
	}
	// Editing local_url when url tracked local_url keeps url in sync; clearing local_url falls back to remote_url.
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{URL: &lu}, false); err != nil {
		t.Fatal(err)
	}
	lu2 := "http://192.168.31.200:8123/"
	res, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{LocalURL: &lu2}, false)
	if err != nil || res.Result.URL != lu2 || res.Result.LocalURL != lu2 {
		t.Fatalf("⑥ sync url on local_url edit: %+v err=%v", res.Result, err)
	}
	empty := ""
	res, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{LocalURL: &empty}, false)
	if err != nil || res.Result.LocalURL != "" || res.Result.URL != ru {
		t.Fatalf("⑥ fallback url on local_url clear: %+v err=%v", res.Result, err)
	}
	// Clearing url is allowed while remote_url remains, but rejected when no address remains.
	if res, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{URL: &empty}, false); err != nil || res.Result.URL != "" {
		t.Fatalf("⑥ clear url with remote_url present: %+v err=%v", res.Result, err)
	}
	if _, err = svc.UI.SetMeta(ctx, ActorUser, "a", AppMetaPatch{URL: &empty, RemoteURL: &empty}, false); errCode(err) != "invalid_url" {
		t.Fatalf("⑥ clear last url code = %s", errCode(err))
	}

	// ⑥ revert restores widgets
	res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Widgets: &one}, false)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := svc.UI.Revert(ctx, ActorUser, res.ChangeID, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = rev
	app, err = svc.Apps.Get(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if app.Widgets != "[]" {
		t.Fatalf("⑥ widgets after revert = %q", app.Widgets)
	}
}

func TestRevertMixedKinds(t *testing.T) {
	svc, _ := newV1Svc(t)
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	ws := []WidgetDecl{{Name: "today", Sizes: []uikit.Size{"m"}}}
	// rename via the M3 appearance endpoint first; its snapshot only has
	// name+icon. Then SetMeta writes widgets (a later change on the same target).
	name := "New Name"
	appRes, err := svc.UI.SetAppearance(ctx, ActorUser, "demo", AppearancePatch{Name: &name}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}

	// ① cascade revert of the appearance change also undoes the later widgets change
	if _, err := svc.UI.Revert(ctx, ActorUser, appRes.ChangeID, true); err != nil {
		t.Fatal(err)
	}
	app, err := svc.Apps.Get(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if app.Name != "Demo" || app.Widgets != "[]" {
		t.Fatalf("① name = %q widgets = %q, want Demo / []", app.Name, app.Widgets)
	}

	// ② appearance change as the latest: revert leaves widgets alone
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Widgets: &ws}, false); err != nil {
		t.Fatal(err)
	}
	appRes, err = svc.UI.SetAppearance(ctx, ActorUser, "demo", AppearancePatch{Name: &name}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.Revert(ctx, ActorUser, appRes.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	app, err = svc.Apps.Get(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if app.Name != "Demo" {
		t.Fatalf("② name = %q", app.Name)
	}
	wantWidgets := `[{"name":"today","sizes":["m"],"refresh":0}]`
	if app.Widgets != wantWidgets {
		t.Fatalf("② widgets = %q, want %q", app.Widgets, wantWidgets)
	}
}

func TestMute(t *testing.T) {
	svc, _ := newV1Svc(t)
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	nowMs := svc.UI.d.Now().UnixMilli()

	until := nowMs + int64(time.Hour/time.Millisecond)
	app, err := svc.Apps.Mute(ctx, "demo", &until)
	if err != nil {
		t.Fatal(err)
	}
	if app.MutedUntil != until {
		t.Fatalf("muted_until = %d, want %d", app.MutedUntil, until)
	}
	h, err := svc.UI.HomeApp(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if h.MutedUntil == nil || *h.MutedUntil != until {
		t.Fatalf("HomeApp.muted_until = %v", h.MutedUntil)
	}

	app, err = svc.Apps.Mute(ctx, "demo", nil)
	if err != nil {
		t.Fatal(err)
	}
	if app.MutedUntil != 0 {
		t.Fatalf("unmute left muted_until = %d", app.MutedUntil)
	}
	past := nowMs - 1
	app, err = svc.Apps.Mute(ctx, "demo", &past)
	if err != nil {
		t.Fatal(err)
	}
	if app.MutedUntil != 0 {
		t.Fatalf("past until left muted_until = %d", app.MutedUntil)
	}
}

func TestRotateNotifyKey(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	n := 0
	svc := New(Deps{
		Store: st, Prober: fakeProber{5199: netprobe.Loopback}, Tailnet: newFakeTailnet("{}"),
		Now:    func() time.Time { return time.Unix(1000, 0) },
		NewKey: func() string { n++; return "key" + string(rune('0'+n)) },
	})
	ctx := context.Background()
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	old, _ := svc.Apps.Get(ctx, "demo")
	if old.NotifyKey != "key1" {
		t.Fatalf("initial key = %q", old.NotifyKey)
	}
	got, err := svc.Apps.RotateNotifyKey(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if got != "key2" || got == old.NotifyKey {
		t.Fatalf("rotated key = %q, old %q", got, old.NotifyKey)
	}
	if _, err := st.GetAppByNotifyKey(ctx, old.NotifyKey); err != store.ErrNotFound {
		t.Fatalf("old key still resolves: %v", err)
	}
	if _, err := st.GetAppByNotifyKey(ctx, got); err != nil {
		t.Fatalf("new key does not resolve: %v", err)
	}
}

func TestDelete(t *testing.T) {
	ctx := context.Background()

	// ① deleting a link leaves it under 已删除 with its candidate still
	// linked: the service is not found under 发现 again until it is restored
	dir := t.TempDir()
	svc, _ := newV1SvcAt(t, dir)
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Immich", URL: "http://192.168.1.10:2283/"}); err != nil {
		t.Fatal(err)
	}
	// a second connection seeds and checks the raw candidates row
	db, err := sql.Open("sqlite", "file:"+dir+"/hearth.db?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(ctx, `INSERT INTO candidates (id, source, port, bind, name, local_url, first_seen, last_seen, app_id)
		VALUES ('port:2283', 'port', 2283, 'all', 'Immich', 'http://127.0.0.1:2283/', 1, 1, 'immich')`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apps.Delete(ctx, "immich"); err != nil {
		t.Fatal(err)
	}
	if apps, err := svc.Apps.List(ctx); err != nil || len(apps) != 0 {
		t.Fatalf("① apps = %+v err = %v", apps, err)
	}
	var linked int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM candidates WHERE app_id = 'immich'`).Scan(&linked); err != nil {
		t.Fatal(err)
	}
	if linked != 1 {
		t.Fatal("① the candidate was unlinked from the deleted app")
	}
	if cands, err := svc.Discovery.Candidates(ctx); err != nil || len(cands) != 0 {
		t.Fatalf("① the service is found under 发现 again: %+v err = %v", cands, err)
	}
	if gone, err := svc.UI.DeletedApps(ctx); err != nil || len(gone) != 1 || gone[0].ID != "immich" || gone[0].Name != "Immich" {
		t.Fatalf("① deleted = %+v err = %v", gone, err)
	}

	// ② deleting a service removes the Hearth-created serve entry
	tn := newFakeTailnet("{}")
	st2, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st2.Close() })
	svc2 := New(Deps{Store: st2, Prober: fakeProber{5199: netprobe.Loopback}, Tailnet: tn,
		Now: func() time.Time { return time.Unix(1000, 0) }, NewKey: func() string { return "k" }})
	if _, err := svc2.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if len(tn.ports()) != 1 {
		t.Fatalf("② serve ports before delete = %v", tn.ports())
	}
	if _, err := svc2.Apps.Delete(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	if len(tn.ports()) != 0 {
		t.Fatalf("② serve ports after delete = %v", tn.ports())
	}

	// ③ builtin can be edited (local_url/remote_url) and deleted like normal apps; ④ unknown id
	svc3, st3 := newV1Svc(t)
	if err := st3.InsertApp(ctx, store.App{ID: "sys", HostID: "local", Name: "机器状态", Kind: "builtin", Owner: "hearth", Source: "builtin", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc3.UI.SetMeta(ctx, ActorUser, "sys", AppMetaPatch{
		LocalURL:  strp("http://192.168.1.10:7700/apps/sys/"),
		RemoteURL: strp("https://box.ts.net/apps/sys/"),
	}, false); err != nil {
		t.Fatalf("③ SetMeta local/remote on builtin: %v", err)
	}
	if _, err := svc3.Apps.Delete(ctx, "sys"); err != nil {
		t.Fatalf("③ Delete builtin: %v", err)
	}
	if _, err := svc3.Apps.Delete(ctx, "nope"); errCode(err) != "app_not_found" {
		t.Fatalf("④ code = %s", errCode(err))
	}
}

func TestHomeAppsV1(t *testing.T) {
	svc, st := newV1Svc(t)
	ctx := context.Background()
	// ① kind='app' row (as the pre-V1 tests seed)
	if err := st.InsertApp(ctx, store.App{ID: "old", HostID: "local", Name: "Old", Kind: "app", Owner: "t", Source: "cli", Status: "active", LocalURL: "http://127.0.0.1:1", CreatedAt: 1, UpdatedAt: 1, MutedUntil: 1}); err != nil {
		t.Fatal(err)
	}
	// ④ unread: two notifications, seen watermark at the first
	if _, err := st.InsertNotification(ctx, store.Notification{AppID: "old", Title: "a", RequestedLevel: "active", Level: "active", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertNotification(ctx, store.Notification{AppID: "old", Title: "b", RequestedLevel: "active", Level: "active", CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, settingSeenID, "1"); err != nil {
		t.Fatal(err)
	}

	apps, err := svc.UI.HomeApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(apps) != 1 {
		t.Fatalf("apps = %+v", apps)
	}
	h := apps[0]
	if h.Kind != "service" { // ①
		t.Errorf("kind = %q, want service", h.Kind)
	}
	raw, _ := json.Marshal(h)
	if !strings.Contains(string(raw), `"widgets":[]`) { // ②
		t.Errorf("widgets not an empty array: %s", raw)
	}
	if h.Health != "unknown" { // ③
		t.Errorf("health = %q, want unknown", h.Health)
	}
	if h.Unread != 1 { // ④
		t.Errorf("unread = %d, want 1", h.Unread)
	}
	if h.MutedUntil != nil { // ⑤ muted_until of 1ms is long past
		t.Errorf("expired mute still shown: %v", h.MutedUntil)
	}
}

func TestRestoreSettings(t *testing.T) {
	svc, st := newV1Svc(t)
	ctx := context.Background()
	before := `{"display_name":"A","favicon":""}`
	var id string
	err := st.WithTx(ctx, func(tx *store.Tx) error {
		id = newChangeID()
		_, err := tx.InsertChange(ctx, store.ChangeRow{
			ID: id, Actor: "user", Kind: "settings", Target: "settings", Summary: "修改主屏设置",
			Before: &before, After: strp(`{"display_name":"B","favicon":"lib:immich"}`), CreatedAt: 1,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, settingDisplayName, "B"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, settingFavicon, "lib:immich"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(ctx, settingSettingsVersion, "3"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.Revert(ctx, ActorUser, id, false); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{settingDisplayName: "A", settingFavicon: "", settingSettingsVersion: "4"} {
		got, ok, err := st.GetSetting(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			t.Errorf("%s unset, want %q", key, want)
			continue
		}
		if got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestValidateIconRefLib(t *testing.T) {
	cases := []struct {
		v    string
		want string // "" means no error
	}{
		{"lib:immich", ""},
		{"lib:", "invalid_icon"},
		{"lib:nope", "invalid_icon"},
	}
	for _, tc := range cases {
		err := validateIconRef("src", tc.v, true)
		if tc.want == "" && err != nil {
			t.Errorf("%q: unexpected error %v", tc.v, err)
		}
		if tc.want != "" && errCode(err) != tc.want {
			t.Errorf("%q: code = %s, want %s", tc.v, errCode(err), tc.want)
		}
	}
}

// TestIntegrationsRoundTrip (D1): integrations written by publish and by the
// meta update, which `hearth app meta` and MCP app_set_meta both call, read
// back unchanged through Get, List and app_context.
func TestIntegrationsRoundTrip(t *testing.T) {
	svc, st := newV1Svc(t)
	ctx := context.Background()
	igs := []Integration{{Name: "高德地图 API", URL: "https://restapi.amap.com/v3", Note: "查路线"}, {Name: "天气", Note: "只记名字"}}
	want := `[{"name":"高德地图 API","url":"https://restapi.amap.com/v3","note":"查路线"},{"name":"天气","note":"只记名字"}]`

	// ① publish
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199, Integrations: igs}); err != nil {
		t.Fatal(err)
	}
	assertStored := func(id, want string) {
		t.Helper()
		one, err := svc.Apps.Get(ctx, id)
		if err != nil || one.Integrations != want {
			t.Fatalf("Get(%s).Integrations = %q, want %q (err %v)", id, one.Integrations, want, err)
		}
		all, err := svc.Apps.List(ctx) // the list `app list` and app_list print
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range all {
			if a.ID == id && a.Integrations != want {
				t.Fatalf("List(%s).Integrations = %q, want %q", id, a.Integrations, want)
			}
		}
	}
	assertStored("demo", want)

	// ② an app created without integrations stores an empty list
	if err := st.InsertApp(ctx, store.App{ID: "bare", HostID: "local", Name: "Bare", Kind: "service", Owner: "t", Source: "cli", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	assertStored("bare", "[]")

	// ③ the meta update replaces the whole list
	one := []Integration{{Name: "Bark"}}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Integrations: &one}, false); err != nil {
		t.Fatal(err)
	}
	assertStored("demo", `[{"name":"Bark"}]`)

	// ④ a dry run writes nothing
	two := []Integration{{Name: "A"}, {Name: "B"}}
	res, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Integrations: &two}, true)
	if err != nil || res.Status != StatusDryRun {
		t.Fatalf("dry run = %+v err = %v", res, err)
	}
	assertStored("demo", `[{"name":"Bark"}]`)

	// ⑤ a rejected list changes nothing
	bad := []Integration{{Name: "n", URL: "ftp://h"}}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Integrations: &bad}, false); errCode(err) != "invalid_integration" {
		t.Fatalf("rejected list: %v", err)
	}
	assertStored("demo", `[{"name":"Bark"}]`)

	// ⑥ clearing records a change, and reverting it brings the list back
	res, err = svc.UI.SetMeta(ctx, ActorUser, "demo", AppMetaPatch{Integrations: &[]Integration{}}, false)
	if err != nil || res.ChangeID == "" {
		t.Fatalf("clear = %+v err = %v", res, err)
	}
	assertStored("demo", "[]")
	if _, err := svc.UI.Revert(ctx, ActorUser, res.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	assertStored("demo", `[{"name":"Bark"}]`)

	// ⑦ app_context hands the agent what was stored
	cx, err := svc.UI.AppContext(ctx, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(cx.Integrations); string(raw) != `[{"name":"Bark"}]` {
		t.Fatalf("app_context integrations = %s", raw)
	}
}

// TestPlanUnpublish: the dry run of an unpublish describes what the real run
// would do, reports what would stop it, and writes nothing.
func TestPlanUnpublish(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	tn := newFakeTailnet("{}")
	svc := New(Deps{Store: st, Prober: fakeProber{5199: netprobe.Loopback}, Tailnet: tn,
		Now: func() time.Time { return time.Unix(1000, 0) }, NewKey: func() string { return "testkey" }})
	if _, err := svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	writes := tn.writes // the publish above; the plans below must add none
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{Name: "Immich", URL: "http://192.168.1.10:2283/"}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertApp(ctx, store.App{ID: "sys", HostID: "local", Name: "机器状态", Kind: "builtin", Owner: "hearth", Source: "builtin", Status: "active", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.Apps.PlanUnpublish(ctx, "nope", false); errCode(err) != "not_found" {
		t.Fatalf("unknown id: %v", err)
	}

	// A service app loses the serve entry Hearth created for it.
	plan, err := svc.Apps.PlanUnpublish(ctx, "demo", false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Kind != "service" || plan.KeepServe || !plan.ListedAsDeleted || !plan.DeletesWidgets ||
		len(plan.ServeEntries) != 1 || plan.ServeEntries[0].RemotePort != 5199 || plan.ServeEntries[0].Target != "http://127.0.0.1:5199" ||
		len(plan.Warnings) != 0 {
		t.Fatalf("service plan = %+v", plan)
	}
	if plan.App.ID != "demo" || plan.App.NotifyKey != "" {
		t.Fatalf("the plan shows the app but never its notify key: %+v", plan.App)
	}

	// A link app only loses its record.
	if plan, err = svc.Apps.PlanUnpublish(ctx, "immich", false); err != nil ||
		plan.Kind != "link" || len(plan.ServeEntries) != 0 || !plan.ListedAsDeleted || !plan.DeletesWidgets {
		t.Fatalf("link plan = %+v err = %v", plan, err)
	}

	// An official app plans like a link app.
	if plan, err = svc.Apps.PlanUnpublish(ctx, "sys", false); err != nil ||
		plan.Kind != "builtin" || len(plan.ServeEntries) != 0 || !plan.ListedAsDeleted || !plan.DeletesWidgets {
		t.Fatalf("builtin plan = %+v err = %v", plan, err)
	}
	if plan, err = svc.Apps.PlanUnpublish(ctx, "sys", true); err != nil ||
		!plan.KeepServe || len(plan.ServeEntries) != 0 || plan.ListedAsDeleted || plan.DeletesWidgets {
		t.Fatalf("builtin keep-serve plan = %+v err = %v", plan, err)
	}

	// keep_serve leaves the entry alone, so there is nothing that could fail.
	if plan, err = svc.Apps.PlanUnpublish(ctx, "demo", true); err != nil ||
		!plan.KeepServe || len(plan.ServeEntries) != 0 || plan.ListedAsDeleted || plan.DeletesWidgets || len(plan.Warnings) != 0 {
		t.Fatalf("keep-serve plan = %+v err = %v", plan, err)
	}

	// An entry someone repointed by hand would stop the real run.
	tn.raw = `{"TCP":{"5199":{"HTTPS":true}},"Web":{"box.tail1.ts.net:5199":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:6000/"}}}}}`
	if plan, err = svc.Apps.PlanUnpublish(ctx, "demo", false); err != nil || len(plan.Warnings) != 1 ||
		!strings.HasPrefix(plan.Warnings[0], "serve_entry_changed:") || !strings.Contains(plan.Warnings[0], "http://127.0.0.1:6000/") {
		t.Fatalf("repointed entry: %+v err = %v", plan.Warnings, err)
	}
	// So would a tailscaled that cannot be reached.
	tn.down = true
	if plan, err = svc.Apps.PlanUnpublish(ctx, "demo", false); err != nil || len(plan.Warnings) != 1 ||
		!strings.HasPrefix(plan.Warnings[0], "tailscale_unavailable:") {
		t.Fatalf("tailscale down: %+v err = %v", plan.Warnings, err)
	}
	tn.down = false

	// Nothing was written: the app, its exposure and the serve config are as they were.
	if tn.writes != writes {
		t.Fatalf("the dry runs wrote tailscale serve %d times", tn.writes-writes)
	}
	if app, err := svc.Apps.Get(ctx, "demo"); err != nil || app.NotifyKey != "testkey" {
		t.Fatalf("app after the dry runs = %+v err = %v", app, err)
	}
	if exps, err := st.ListExposuresOf(ctx, "demo", store.KindTailscaleServe); err != nil || len(exps) != 1 {
		t.Fatalf("exposures after the dry runs = %+v err = %v", exps, err)
	}
}

func TestAddLinkExtendedFieldsAndAgentKeyPolicy(t *testing.T) {
	svc, st := newV1Svc(t)
	ctx := context.Background()

	// Creating with local_url + remote_url + preview_url + preview_orientation + integrations (with key)
	app, err := svc.Apps.AddLinkAskedFrom(ctx, "agent:bot", NewLinkApp{
		Name:               "Plex",
		LocalURL:           "http://192.168.1.10:32400/",
		RemoteURL:          "https://plex.example.ts.net/",
		PreviewURL:         "http://192.168.1.10:32400/web",
		PreviewOrientation: "landscape",
		Integrations: []Integration{
			{Name: "plex-api", URL: "http://192.168.1.10:32400", AuthKind: "header", AuthName: "X-Plex-Token", Key: "plex-secret-1234"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("AddLinkAskedFrom: %v", err)
	}
	if app.URL != "http://192.168.1.10:32400/" || app.LocalURL != "http://192.168.1.10:32400/" || app.RemoteURL != "https://plex.example.ts.net/" {
		t.Fatalf("urls = %+v", app)
	}
	if app.PreviewURL != "http://192.168.1.10:32400/web" || app.PreviewOrientation != "landscape" {
		t.Fatalf("preview = %q %q", app.PreviewURL, app.PreviewOrientation)
	}
	if strings.Contains(app.Integrations, "plex-secret-1234") {
		t.Fatalf("raw secret leaked into apps.integrations: %s", app.Integrations)
	}
	secs, err := st.Reads().IntegrationSecrets(ctx, app.ID)
	if err != nil || secs["plex-api"] != "plex-secret-1234" {
		t.Fatalf("stored secret = %+v err = %v", secs, err)
	}
	ac, err := svc.UI.AppContext(ctx, app.ID)
	if err != nil || len(ac.Integrations) != 1 || ac.Integrations[0].KeyHint == "" {
		t.Fatalf("context integrations = %+v err = %v", ac.Integrations, err)
	}

	// Agent cannot pass clear_key on AddLink.
	if _, err := svc.Apps.AddLinkAskedFrom(ctx, "agent:bot", NewLinkApp{
		Name: "Other",
		URL:  "http://192.168.1.11:8080/",
		Integrations: []Integration{
			{Name: "api", AuthKind: "bearer", ClearKey: true},
		},
	}, nil); errCode(err) != "param_not_agent_writable" {
		t.Fatalf("agent clear_key on AddLink code = %s, want param_not_agent_writable", errCode(err))
	}
}
