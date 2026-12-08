package store

import (
	"context"
	"testing"
)

func staticApp(id string) App {
	return App{
		ID: id, HostID: "local", Name: "家庭日报", Kind: "static", Owner: "o", Source: "cli",
		Status: "active", LocalURL: "http://127.0.0.1:17800/", Port: 17800, StaticVersion: 1,
		Managed: true, CreatedAt: 1, UpdatedAt: 1,
	}
}

func TestPublishStaticTxAndVersions(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()

	app := staticApp("daily")
	exp := &Exposure{
		ID: "ts:17800", AppID: "daily", Kind: "tailscale-serve", RemotePort: 17800,
		Target: "http://127.0.0.1:17800", URL: "https://box.ts.net:17800/", Managed: true, CreatedAt: 1,
	}
	v1 := StaticVersionRow{AppID: "daily", Version: 1, Entry: "index.html", Files: 3, Bytes: 100, CreatedAt: 1763000000000}
	if err := st.PublishStaticTx(ctx, app, v1, exp); err != nil {
		t.Fatal(err)
	}

	got, err := st.GetApp(ctx, "daily")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "static" || got.Port != 17800 || got.StaticVersion != 1 || got.LocalURL != "http://127.0.0.1:17800/" {
		t.Fatalf("app = %+v", got)
	}
	exps, err := st.ListExposures(ctx, "daily")
	if err != nil || len(exps) != 1 || !exps[0].Managed || exps[0].RemotePort != 17800 {
		t.Fatalf("exposures = %+v err = %v", exps, err)
	}
	rows, err := st.Reads().StaticVersions(ctx, "daily")
	if err != nil || len(rows) != 1 || rows[0] != v1 {
		t.Fatalf("versions = %+v err = %v", rows, err)
	}

	// a second version without touching declarations
	v2 := v1
	v2.Version, v2.Entry, v2.Files, v2.Bytes, v2.CreatedAt = 2, "sub/b.html", 5, 200, 1763000001000
	if err := st.AddStaticVersion(ctx, "daily", v2, nil, nil, nil, nil, 7); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetApp(ctx, "daily")
	if err != nil {
		t.Fatal(err)
	}
	if got.StaticVersion != 2 || got.UpdatedAt != 7 {
		t.Fatalf("app after v2 = %+v", got)
	}

	// a third version that also replaces the declarations
	v3 := v1
	v3.Version, v3.CreatedAt = 3, 1763000002000
	ws := `[{"name":"today","sizes":["m"],"refresh":0}]`
	is := `[{"name":"API"}]`
	if err := st.AddStaticVersion(ctx, "daily", v3, &ws, &is, nil, nil, 8); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetApp(ctx, "daily")
	if err != nil {
		t.Fatal(err)
	}
	if got.StaticVersion != 3 || got.Widgets != ws || got.Integrations != is {
		t.Fatalf("app after v3 = %+v", got)
	}

	// a fourth version that also sets the code directory, left alone by a
	// fifth that names no declarations
	v4 := v1
	v4.Version, v4.CreatedAt = 4, 1763000003000
	dir := "/home/user/apps/daily"
	if err := st.AddStaticVersion(ctx, "daily", v4, nil, nil, &dir, nil, 9); err != nil {
		t.Fatal(err)
	}
	if got, err = st.GetApp(ctx, "daily"); err != nil || got.Workdir != dir || got.Widgets != ws {
		t.Fatalf("app after v4 = %+v, err = %v", got, err)
	}
	v5 := v1
	v5.Version, v5.CreatedAt = 5, 1763000004000
	if err := st.AddStaticVersion(ctx, "daily", v5, nil, nil, nil, nil, 10); err != nil {
		t.Fatal(err)
	}
	if got, err = st.GetApp(ctx, "daily"); err != nil || got.Workdir != dir {
		t.Fatalf("app after v5 = %+v, err = %v", got, err)
	}

	// newest first, then deletions
	rows, err = st.Reads().StaticVersions(ctx, "daily")
	if err != nil || len(rows) != 5 || rows[0].Version != 5 || rows[4].Version != 1 {
		t.Fatalf("versions = %+v err = %v", rows, err)
	}
	if err := st.DeleteStaticVersion(ctx, "daily", 2); err != nil {
		t.Fatal(err)
	}
	rows, _ = st.Reads().StaticVersions(ctx, "daily")
	if len(rows) != 4 || rows[0].Version != 5 || rows[3].Version != 1 {
		t.Fatalf("versions after delete = %+v", rows)
	}
}

func TestPublishStaticTxNoExposure(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	v := StaticVersionRow{AppID: "x", Version: 1, Entry: "index.html", Files: 1, Bytes: 1, CreatedAt: 1}
	if err := st.PublishStaticTx(ctx, staticApp("x"), v); err != nil {
		t.Fatal(err)
	}
	if rows, _ := st.Reads().StaticVersions(ctx, "x"); len(rows) != 1 {
		t.Fatalf("versions = %+v", rows)
	}
}

func TestPublishStaticTxClearsTombstone(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	v1 := StaticVersionRow{AppID: "x", Version: 1, Entry: "index.html", Files: 1, Bytes: 1, CreatedAt: 1}
	if err := st.PublishStaticTx(ctx, staticApp("x"), v1); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SoftDeleteExposures(ctx, "x", 9); err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteApp(ctx, "x", 9); err != nil {
		t.Fatal(err)
	}
	// the tombstone's version rows must not block a republish of the same id
	v2 := StaticVersionRow{AppID: "x", Version: 1, Entry: "a.html", Files: 2, Bytes: 2, CreatedAt: 1763000000000}
	if err := st.PublishStaticTx(ctx, staticApp("x"), v2); err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetApp(ctx, "x"); err != nil || got.StaticVersion != 1 {
		t.Fatalf("app = %+v err = %v", got, err)
	}
	rows, _ := st.Reads().StaticVersions(ctx, "x")
	if len(rows) != 1 || rows[0].Entry != "a.html" {
		t.Fatalf("versions = %+v, want only the fresh v1", rows)
	}
}

func TestAddStaticVersionNotFound(t *testing.T) {
	st := openTest(t)
	v := StaticVersionRow{AppID: "ghost", Version: 1, Entry: "index.html", Files: 1, Bytes: 1, CreatedAt: 1}
	if err := st.AddStaticVersion(context.Background(), "ghost", v, nil, nil, nil, nil, 1); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	// a deleted app is not writable either
	vy := StaticVersionRow{AppID: "y", Version: 1, Entry: "index.html", Files: 1, Bytes: 1, CreatedAt: 1}
	if err := st.PublishStaticTx(context.Background(), staticApp("y"), vy); err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteApp(context.Background(), "y", 9); err != nil {
		t.Fatal(err)
	}
	if err := st.AddStaticVersion(context.Background(), "y", v, nil, nil, nil, nil, 1); err != ErrNotFound {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestAddStaticVersionEmptyJSONNormalizes(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	v1 := StaticVersionRow{AppID: "z", Version: 1, Entry: "index.html", Files: 1, Bytes: 1, CreatedAt: 1}
	if err := st.PublishStaticTx(ctx, staticApp("z"), v1); err != nil {
		t.Fatal(err)
	}
	empty := ""
	if err := st.AddStaticVersion(ctx, "z", StaticVersionRow{AppID: "z", Version: 2, Entry: "i.html"}, &empty, &empty, nil, nil, 2); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetApp(ctx, "z")
	if got.Widgets != "[]" || got.Integrations != "[]" {
		t.Fatalf("empty declarations must store [], got %q / %q", got.Widgets, got.Integrations)
	}
}
