package store

import (
	"context"
	"errors"
	"testing"
)

func TestWidgetTables(t *testing.T) {
	st, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	if err := st.InsertApp(ctx, App{
		ID: "xiao", HostID: "local", Name: "小爱音箱", Kind: "link", URL: "http://192.168.1.5:58090/",
		Owner: "user", Source: "discovered", Status: "active", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// versions
	if err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.AddWidgetVersion(ctx, WidgetVersionRow{AppID: "xiao", WidgetName: "player", Version: 1, Entry: "index.html", Files: 1, Bytes: 512, CreatedAt: 100}); err != nil {
			return err
		}
		return tx.AddWidgetVersion(ctx, WidgetVersionRow{AppID: "xiao", WidgetName: "player", Version: 2, Entry: "index.html", Files: 1, Bytes: 600, CreatedAt: 200})
	}); err != nil {
		t.Fatal(err)
	}
	vs, err := st.Reads().WidgetVersions(ctx, "xiao", "player")
	if err != nil || len(vs) != 2 || vs[0].Version != 2 || vs[1].Version != 1 {
		t.Fatalf("versions = %+v, err = %v", vs, err)
	}
	if err := st.DeleteWidgetVersion(ctx, "xiao", "player", 1); err != nil {
		t.Fatal(err)
	}
	vs, _ = st.Reads().WidgetVersions(ctx, "xiao", "player")
	if len(vs) != 1 || vs[0].Version != 2 {
		t.Fatalf("after delete versions = %+v", vs)
	}

	// widget_data
	if _, err := st.Reads().GetWidgetData(ctx, "xiao", "stats"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing data err = %v, want ErrNotFound", err)
	}
	row := WidgetDataRow{
		AppID: "xiao", WidgetName: "stats", Payload: `{"value":"3"}`,
		SourceMode: "pull", FetchedAt: 1000, ExpiresAt: 2000,
	}
	if err := st.PutWidgetData(ctx, row); err != nil {
		t.Fatal(err)
	}
	got, err := st.Reads().GetWidgetData(ctx, "xiao", "stats")
	if err != nil || got != row {
		t.Fatalf("data = %+v, want %+v, err = %v", got, row, err)
	}
	row.LastError = "timeout"
	row.ErrorAt = 2100
	if err := st.PutWidgetData(ctx, row); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Reads().GetWidgetData(ctx, "xiao", "stats")
	if got.LastError != "timeout" || got.ErrorAt != 2100 {
		t.Fatalf("updated data = %+v", got)
	}

	// widget_reports
	rep := WidgetReportRow{
		AppID: "xiao", WidgetName: "player", Size: "m", Device: "desktop",
		OverflowX: 0, OverflowY: 40, Empty: false, Viewport: "1440x900", ReportedAt: 3000,
	}
	if err := st.PutWidgetReport(ctx, rep); err != nil {
		t.Fatal(err)
	}
	reps, err := st.Reads().ListWidgetReports(ctx, "xiao")
	if err != nil || len(reps) != 1 || reps[0] != rep {
		t.Fatalf("reports = %+v, err = %v", reps, err)
	}

	// cascade cleanup
	if err := st.DeleteAppWidgets(ctx, "xiao"); err != nil {
		t.Fatal(err)
	}
	vs, _ = st.Reads().WidgetVersions(ctx, "xiao", "player")
	reps, _ = st.Reads().ListWidgetReports(ctx, "xiao")
	_, derr := st.Reads().GetWidgetData(ctx, "xiao", "stats")
	if len(vs) != 0 || len(reps) != 0 || !errors.Is(derr, ErrNotFound) {
		t.Fatalf("after DeleteAppWidgets: vs=%d reps=%d derr=%v", len(vs), len(reps), derr)
	}
}

// TestFailWidgetData checks the write of a failed fetch: the error is written
// and the payload stays as it was; a widget that never had data gets a row
// with an empty payload.
func TestFailWidgetData(t *testing.T) {
	st, err := Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	if err := st.InsertApp(ctx, App{
		ID: "nas", HostID: "local", Name: "NAS", Kind: "link", URL: "http://192.168.1.10:5000/",
		Owner: "user", Source: "manual", Status: "active", CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	// Never had data: a row that says so.
	if err := st.FailWidgetData(ctx, "nas", "disk", "timeout", 1000); err != nil {
		t.Fatal(err)
	}
	want := WidgetDataRow{AppID: "nas", WidgetName: "disk", Payload: "", SourceMode: "pull", FetchedAt: 0, ExpiresAt: 0, LastError: "timeout", ErrorAt: 1000}
	if got, err := st.Reads().GetWidgetData(ctx, "nas", "disk"); err != nil || got != want {
		t.Fatalf("after a first failure: %+v, %v; want %+v", got, err, want)
	}

	// A good fetch replaces it.
	if err := st.PutWidgetData(ctx, WidgetDataRow{
		AppID: "nas", WidgetName: "disk", Payload: `{"value":"1"}`, SourceMode: "pull", FetchedAt: 2000, ExpiresAt: 3000,
	}); err != nil {
		t.Fatal(err)
	}

	// A failure keeps the data and only writes the error.
	if err := st.FailWidgetData(ctx, "nas", "disk", "http 503", 3100); err != nil {
		t.Fatal(err)
	}
	want = WidgetDataRow{AppID: "nas", WidgetName: "disk", Payload: `{"value":"1"}`, SourceMode: "pull", FetchedAt: 2000, ExpiresAt: 3000, LastError: "http 503", ErrorAt: 3100}
	if got, err := st.Reads().GetWidgetData(ctx, "nas", "disk"); err != nil || got != want {
		t.Fatalf("after a failure: %+v, %v; want %+v", got, err, want)
	}
}
