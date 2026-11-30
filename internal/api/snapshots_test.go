package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

// newSnapshotServer is newContractServer with a clock that runs: the debounce
// loop keeps a home screen only once its last change is a while ago, which
// never happens on the frozen clock the other fixtures are taken on.
func newSnapshotServer(t *testing.T) (*store.Store, *service.Services, *httptest.Server) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: &fakeOutlet{}, Now: time.Now})
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return st, svc, srv
}

// captureSoon is what the server does once the home screen is left alone: it
// runs the debounce loop with a quiet period of a millisecond until a snapshot
// exists, stops it, and returns that snapshot.
func captureSoon(t *testing.T, svc *service.Services) service.Snapshot {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = service.NewSnapshotter(svc.UI, 2*time.Millisecond, time.Millisecond).Run(ctx)
	}()
	defer func() {
		stop()
		<-done
	}()
	deadline := time.Now().Add(3 * time.Second)
	for {
		list, err := svc.UI.Snapshots(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(list) > 0 {
			return list[0]
		}
		if time.Now().After(deadline) {
			t.Fatal("the debounce loop took no snapshot within 3s")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// seedSnapshotDeck writes the home screen the snapshot fixtures show: two
// apps, a saved desktop layout with a spacer, a name and a favicon, and a
// custom palette the theme uses. It ends with a snapshot of all that and one
// theme change since, so that restoring has something to do.
func seedSnapshotDeck(t *testing.T, st *store.Store, svc *service.Services) service.Snapshot {
	t.Helper()
	ctx := context.Background()
	for _, a := range []store.App{
		{ID: "jjz", HostID: "local", Name: "进京证管家", Kind: "service", Owner: "openclaw", Source: "mcp", Status: "active", CreatedAt: 1, UpdatedAt: 1},
		{ID: "immich", HostID: "local", Name: "Immich", Kind: "link", Source: "discovered", Owner: "user", Status: "active", CreatedAt: 2, UpdatedAt: 2},
	} {
		if err := st.InsertApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.UI.SaveLayout(ctx, service.ActorUser, service.LayoutDesktopHorizontal, service.SaveLayoutReq{
		BaseVersion: 0,
		Items: []uikit.Item{
			{Key: "app:jjz", Kind: uikit.KindApp, AppID: "jjz", Size: uikit.SizeM},
			{Key: "spacer:ab12cd34", Kind: uikit.KindSpacer, Size: uikit.SizeS},
			{Key: "app:immich", Kind: uikit.KindApp, AppID: "immich", Size: uikit.SizeIcon},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.SetSettings(ctx, service.ActorUser, service.SettingsPatch{DisplayName: strPtr("家里的服务器"), Favicon: strPtr("lib:immich")}, false); err != nil {
		t.Fatal(err)
	}
	pal := uikit.Palette{ID: "haiyan", Name: "海盐", Kind: uikit.KindScheme,
		Neutral: uikit.Neutral{Hue: 200, Chroma: 0.005}, Accent: &uikit.Accent{Hue: 200, Chroma: 0.07, LightL: 0.47, DarkL: 0.82}}
	if _, err := svc.UI.UpsertPalette(ctx, service.ActorUser, pal, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.SetTheme(ctx, service.ActorUser, service.ThemePatch{Scheme: strPtr("haiyan"), Radius: intPtr(16)}, false); err != nil {
		t.Fatal(err)
	}
	snap := captureSoon(t, svc)
	if _, err := svc.UI.SetTheme(ctx, service.ActorUser, service.ThemePatch{Radius: intPtr(20)}, false); err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestSnapshotRoutes(t *testing.T) {
	st, svc, srv := newSnapshotServer(t)
	base := srv.URL

	// No snapshot yet: an empty array, not null.
	code, body := get(t, base+"/api/snapshots")
	wantOK(t, code, body)
	var list []service.Snapshot
	if err := json.Unmarshal(body, &list); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty list = %s (%v)", body, err)
	}
	code, body = get(t, base+"/api/snapshots/snp_nothere00")
	wantFlatErr(t, code, body, 404, "snapshot_not_found")
	code, body = post(t, base+"/api/snapshots/snp_nothere00/restore")
	wantFlatErr(t, code, body, 404, "snapshot_not_found")

	snap := seedSnapshotDeck(t, st, svc)

	code, body = get(t, base+"/api/snapshots")
	wantOK(t, code, body)
	if err := json.Unmarshal(body, &list); err != nil || len(list) != 1 {
		t.Fatalf("list = %s (%v)", body, err)
	}
	if got := list[0]; got.ID != snap.ID || got.Current || got.Origin != service.SnapshotOriginAuto || got.Summary != "海盐 · 3 块 · 2 个应用" {
		t.Fatalf("list entry = %+v", got)
	}

	code, body = get(t, base+"/api/snapshots/"+snap.ID)
	wantOK(t, code, body)
	var d service.SnapshotDetail
	if err := json.Unmarshal(body, &d); err != nil {
		t.Fatalf("detail = %s (%v)", body, err)
	}
	if d.ID != snap.ID || d.Current || d.State.Theme.Radius != 16 || len(d.State.Layouts) != 4 || d.Tokens.Light["accent"] == "" || d.Tokens.Night["canvas"] == "" {
		t.Fatalf("detail = %s", body)
	}

	// A body that is not JSON is refused; none at all is fine.
	code, body = do(t, "POST", base+"/api/snapshots/"+snap.ID+"/restore", `not json`)
	wantFlatErr(t, code, body, 400, "invalid_argument")
	code, body = post(t, base+"/api/snapshots/"+snap.ID+"/restore")
	wantOK(t, code, body)
	var res service.WriteResult[service.SnapshotRestore]
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatalf("restore = %s (%v)", body, err)
	}
	r := res.Result
	if res.Status != "applied" || res.ChangeID != "" || r.Snapshot.ID != snap.ID || !r.Snapshot.Current ||
		r.PreRestore.Origin != service.SnapshotOriginPreRestore || r.PreRestore.Current || len(r.Changes) != 1 || r.Changes[0].Kind != "theme" {
		t.Fatalf("restore = %s", body)
	}
	// The theme is back, and the list shows both snapshots with the restored one current.
	if th, _ := svc.UI.Theme(context.Background()); th.Params.Radius != 16 {
		t.Fatalf("theme after restore = %+v", th.Params)
	}
	code, body = get(t, base+"/api/snapshots")
	wantOK(t, code, body)
	if err := json.Unmarshal(body, &list); err != nil || len(list) != 2 {
		t.Fatalf("list after restore = %s (%v)", body, err)
	}
	seen := 0
	for _, s := range list {
		if s.Current != (s.ID == snap.ID) {
			t.Fatalf("current flag = %+v", s)
		}
		seen++
	}
	if seen != 2 {
		t.Fatalf("list after restore = %+v", list)
	}
}

// TestContractSnapshots checks the snapshot fixtures against the real
// handlers, with a snapshot the debounce loop took. Their rules live in
// snapshots.rules.json.
func TestContractSnapshots(t *testing.T) {
	st, svc, srv := newSnapshotServer(t)
	snap := seedSnapshotDeck(t, st, svc)

	code, body := get(t, srv.URL+"/api/snapshots")
	wantOK(t, code, body)
	checkSnapshotShape(t, "snapshots.json", body)

	code, body = get(t, srv.URL+"/api/snapshots/"+snap.ID)
	wantOK(t, code, body)
	checkSnapshotShape(t, "snapshot.json", body)

	code, body = post(t, srv.URL+"/api/snapshots/"+snap.ID+"/restore")
	wantOK(t, code, body)
	checkSnapshotShape(t, "snapshot.restore.json", body)
}

// checkSnapshotShape is checkShape with the rules of the snapshot fixtures,
// which live in a file of their own.
func checkSnapshotShape(t *testing.T, name string, actual []byte) {
	t.Helper()
	rulesRaw, err := contractFS.ReadFile("testdata/contract/snapshots.rules.json")
	if err != nil {
		t.Fatalf("read snapshots.rules.json: %v", err)
	}
	var rules map[string]shapeOpts
	if err := json.Unmarshal(rulesRaw, &rules); err != nil {
		t.Fatalf("parse snapshots.rules.json: %v", err)
	}
	rule, ok := rules[name]
	if !ok {
		t.Fatalf("snapshots.rules.json has no entry for %s", name)
	}
	fixtureRaw, err := contractFS.ReadFile("testdata/contract/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	fixture, err := jsonValue(fixtureRaw)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	actualV, err := jsonValue(actual)
	if err != nil {
		t.Fatalf("parse actual response for %s: %v\n%s", name, err, actual)
	}
	var probs []string
	shapeCompare("", fixture, actualV, rule, &probs)
	for _, p := range probs {
		t.Errorf("%s: %s", name, p)
	}
}
