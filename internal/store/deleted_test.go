package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDeletedApps(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	seed := func(id string, at int64) {
		t.Helper()
		a := App{ID: id, HostID: "local", Name: id, Kind: "link", Owner: "user", Source: "manual", Status: "active",
			URL: "http://example.com/", Widgets: `[{"name":"a","sizes":["s"],"refresh":0}]`, CreatedAt: at, UpdatedAt: at}
		if err := st.InsertApp(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	seed("first", 1)
	seed("second", 2)
	if err := st.WithTx(ctx, func(tx *Tx) error {
		return tx.SetAppAppearance(ctx, "first", "First", `{"src":"lib:immich"}`, 3)
	}); err != nil {
		t.Fatal(err)
	}

	// ① nothing deleted: an empty list, not nil
	if out, err := st.Reads().ListDeletedApps(ctx); err != nil || out == nil || len(out) != 0 {
		t.Fatalf("① deleted = %+v err = %v", out, err)
	}

	// ② the most recently deleted first, each with its icon definition and time
	if err := st.SoftDeleteApp(ctx, "first", 10); err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteApp(ctx, "second", 20); err != nil {
		t.Fatal(err)
	}
	out, err := st.Reads().ListDeletedApps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 2 || out[0].ID != "second" || out[1].ID != "first" {
		t.Fatalf("② deleted = %+v", out)
	}
	if out[1].IconDef != `{"src":"lib:immich"}` || out[1].DeletedAt != 10 || out[1].Name != "First" {
		t.Fatalf("② first = %+v", out[1])
	}
	if out[1].URL != "http://example.com/" || !strings.Contains(out[1].Widgets, `"name":"a"`) {
		t.Fatalf("② first kept = %+v", out[1].App)
	}
	got, err := st.Reads().GetDeletedApp(ctx, "first")
	if err != nil || got.ID != "first" || got.DeletedAt != 10 {
		t.Fatalf("② get = %+v err = %v", got, err)
	}
	if _, err := st.Reads().GetDeletedApp(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("② get nope err = %v", err)
	}
	// a live app is not a deleted one; only the resolver's read sees a tombstone's icon
	seed("live", 3)
	if _, err := st.Reads().GetDeletedApp(ctx, "live"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("② get live err = %v", err)
	}
	if raw, err := st.Reads().AppIconDefAny(ctx, "first"); err != nil || raw != `{"src":"lib:immich"}` {
		t.Fatalf("② icon def of the tombstone = %q err = %v", raw, err)
	}
	if _, err := st.Reads().AppIconDef(ctx, "first"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("② AppIconDef of the tombstone err = %v", err)
	}
	if _, err := st.Reads().AppIconDefAny(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("② icon def of nope err = %v", err)
	}

	// ③ a candidate linked to a deleted app is not listed; restoring the app lists it again
	rows := []CandidateRow{
		{ID: "port:1", Source: "port", Port: 1, Bind: "all", Name: "First", LocalURL: "http://127.0.0.1:1/", AppID: "first"},
		{ID: "port:3", Source: "port", Port: 3, Bind: "all", Name: "Live", LocalURL: "http://127.0.0.1:3/", AppID: "live"},
		{ID: "port:9", Source: "port", Port: 9, Bind: "all", Name: "New", LocalURL: "http://127.0.0.1:9/"},
	}
	if err := st.UpsertCandidates(ctx, 100, rows); err != nil {
		t.Fatal(err)
	}
	listed := func() string {
		t.Helper()
		cs, err := st.Reads().ListCandidates(ctx)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(cs))
		for _, c := range cs {
			ids = append(ids, c.ID)
		}
		return strings.Join(ids, " ")
	}
	if got := listed(); got != "port:3 port:9" {
		t.Fatalf("③ candidates = %q", got)
	}
	// the link itself is kept: a scan that matches no live app to the port leaves it on the tombstone
	rows[0].AppID = ""
	if err := st.UpsertCandidates(ctx, 200, rows[:1]); err != nil {
		t.Fatal(err)
	}
	if c, err := st.Reads().GetCandidate(ctx, "port:1"); err != nil || c.AppID != "first" {
		t.Fatalf("③ candidate = %+v err = %v", c, err)
	}
	// the other two were not seen in that scan and are gone; the linked one is still left out
	if got := listed(); got != "" {
		t.Fatalf("③ candidates after a scan = %q", got)
	}
	// and the day's purge takes only the one nobody adopted
	if n, err := st.DeleteStaleCandidates(ctx, 300); err != nil || n != 1 {
		t.Fatalf("③ purged %d err = %v", n, err)
	}

	// ④ restore: back live, the widgets replaced, the closed access port dropped
	// (a new one is created after), and the tailnet address forgotten
	for _, e := range []Exposure{
		{ID: "lan:8500", AppID: "second", Kind: KindLanProxy, RemotePort: 8500, Target: "t", URL: "u", Managed: true, CreatedAt: 2},
		{ID: "serve:8443", AppID: "second", Kind: KindTailscaleServe, RemotePort: 8443, Target: "t", URL: "https://box.ts.net:8443/", Managed: true, CreatedAt: 2},
	} {
		if err := st.InsertExposure(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetAppRemoteURL(ctx, "second", "https://box.ts.net:8443/", 4); err != nil {
		t.Fatal(err)
	}
	if had, err := st.Reads().HadServeEntry(ctx, "second"); err != nil || !had {
		t.Fatalf("④ had serve = %v err = %v", had, err)
	}
	if _, err := st.SoftDeleteExposures(ctx, "second", 20); err != nil {
		t.Fatal(err)
	}
	err = st.WithTx(ctx, func(tx *Tx) error {
		return tx.RestoreApp(ctx, "second", `[]`, true, false, 30)
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := st.GetApp(ctx, "second")
	if err != nil || a.UpdatedAt != 30 || a.Widgets != "[]" || a.RemoteURL != "" {
		t.Fatalf("④ restored = %+v err = %v", a, err)
	}
	if _, err := st.Reads().GetDeletedApp(ctx, "second"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("④ still deleted, err = %v", err)
	}
	if exps, err := st.ListExposures(ctx, "second"); err != nil || len(exps) != 0 {
		t.Fatalf("④ exposures = %+v err = %v", exps, err)
	}
	// the access port is free again
	if err := st.InsertExposure(ctx, Exposure{ID: "lan:8500", AppID: "second", Kind: KindLanProxy, RemotePort: 8500, Target: "t", URL: "u", Managed: true, CreatedAt: 30}); err != nil {
		t.Fatalf("④ access port again: %v", err)
	}
	if got := listed(); got != "" {
		t.Fatalf("④ candidates = %q", got)
	}
	// restoring what is not deleted is refused, and changes nothing
	if err := st.WithTx(ctx, func(tx *Tx) error {
		return tx.RestoreApp(ctx, "second", "", false, false, 40)
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("④ restore live err = %v", err)
	}
	if a, err := st.GetApp(ctx, "second"); err != nil || a.UpdatedAt != 30 {
		t.Fatalf("④ changed = %+v err = %v", a, err)
	}

	// ⑤ restore with keepServe: the record of a link's entry comes back, widgets kept
	if err := st.InsertExposure(ctx, Exposure{ID: "serve:8444", AppID: "first", Kind: KindTailscaleServe, RemotePort: 8444, Target: "t", URL: "https://box.ts.net:8444/", Managed: true, CreatedAt: 2}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertExposure(ctx, Exposure{ID: "serve:8445", AppID: "first", Kind: KindTailscaleServe, RemotePort: 8445, Target: "t", URL: "u", Managed: false, CreatedAt: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SoftDeleteExposures(ctx, "first", 10); err != nil {
		t.Fatal(err)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error {
		return tx.RestoreApp(ctx, "first", "", true, true, 50)
	}); err != nil {
		t.Fatal(err)
	}
	exps, err := st.ListExposures(ctx, "first")
	if err != nil || len(exps) != 1 || exps[0].ID != "serve:8444" {
		t.Fatalf("⑤ exposures = %+v err = %v", exps, err)
	}
	if a, err := st.GetApp(ctx, "first"); err != nil || !strings.Contains(a.Widgets, `"name":"a"`) {
		t.Fatalf("⑤ widgets = %q err = %v", a.Widgets, err)
	}
	if got := listed(); got != "port:1" {
		t.Fatalf("⑤ candidates = %q", got)
	}
}
