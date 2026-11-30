package store

import (
	"context"
	"testing"
)

func seedAppRow(t *testing.T, st *Store, id, name string) {
	t.Helper()
	if err := st.InsertApp(context.Background(), App{
		ID: id, HostID: "local", Name: name, Kind: "service", Owner: "tester", Source: "cli", Status: "active",
		CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
}

func insertNotif(t *testing.T, st *Store, n Notification) int64 {
	t.Helper()
	id, err := st.InsertNotification(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestInsertAndListMuted(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	insertNotif(t, st, Notification{AppID: "a", Title: "quiet", RequestedLevel: "active", Level: "active",
		Muted: true, Ingress: "api", CreatedAt: 100})
	insertNotif(t, st, Notification{AppID: "a", Title: "loud", RequestedLevel: "active", Level: "active",
		Ingress: "api", CreatedAt: 101})
	got, err := st.ListNotifications(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("list = %+v", got)
	}
	if !got[1].Muted || got[0].Muted {
		t.Fatalf("muted flags = %+v (newest first: loud false, quiet true)", got)
	}
}

func TestRecentNotificationsWithNames(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	seedAppRow(t, st, "demo", "Demo")
	seedAppRow(t, st, "gone", "Gone")
	if err := st.SoftDeleteApp(ctx, "gone", 9); err != nil {
		t.Fatal(err)
	}
	id1 := insertNotif(t, st, Notification{AppID: "demo", Title: "one", Body: "b", URL: "https://x/",
		RequestedLevel: "active", Level: "passive", DNDApplied: true, Ingress: "api", CreatedAt: 100,
		Deliveries: []Delivery{{Outlet: "bark", Device: "iphone", Status: "ok", Attempts: 1}}})
	id2 := insertNotif(t, st, Notification{AppID: "gone", Title: "two",
		RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 101,
		Deliveries: []Delivery{
			{Outlet: "bark", Device: "iphone", Status: "failed", Attempts: 2, Error: "bark: HTTP 500"},
			{Outlet: "bark", Device: "ipad", Status: "ok", Attempts: 1},
		}})
	id3 := insertNotif(t, st, Notification{AppID: "demo", Title: "muted one",
		RequestedLevel: "timeSensitive", Level: "timeSensitive", Muted: true, Ingress: "api", CreatedAt: 102})
	id4 := insertNotif(t, st, Notification{Title: "digest", RequestedLevel: "active", Level: "active",
		Ingress: "digest", CreatedAt: 103})

	rows, names, err := st.Reads().RecentNotifications(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].ID != id4 || rows[0].AppID != "" || len(rows[0].Deliveries) != 0 {
		t.Fatalf("newest = %+v (a digest row has no app and no deliveries)", rows[0])
	}
	if rows[1].ID != id3 || !rows[1].Muted || len(rows[1].Deliveries) != 0 {
		t.Fatalf("muted row = %+v", rows[1])
	}
	if rows[2].ID != id2 || len(rows[2].Deliveries) != 2 || rows[2].Deliveries[0].Status != "failed" {
		t.Fatalf("two-delivery row = %+v", rows[2])
	}
	if rows[3].ID != id1 || rows[3].URL != "https://x/" || !rows[3].DNDApplied || len(rows[3].Deliveries) != 1 {
		t.Fatalf("oldest = %+v", rows[3])
	}
	// names cover deleted apps too
	if names["demo"] != "Demo" || names["gone"] != "Gone" {
		t.Fatalf("names = %v (deleted apps must still be named)", names)
	}

	// limit truncates from the newest end
	few, _, err := st.Reads().RecentNotifications(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(few) != 2 || few[0].ID != id4 || few[1].ID != id3 {
		t.Fatalf("limited = %+v", few)
	}
}

func TestMaxNotificationIDAndCountAfter(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	r := st.Reads()
	if max, err := r.MaxNotificationID(ctx); err != nil || max != 0 {
		t.Fatalf("empty max = %d err=%v", max, err)
	}
	if n, err := r.CountNotificationsAfter(ctx, 0); err != nil || n != 0 {
		t.Fatalf("empty count = %d err=%v", n, err)
	}
	for i := 0; i < 3; i++ {
		insertNotif(t, st, Notification{Title: "n", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 100})
	}
	if max, err := r.MaxNotificationID(ctx); err != nil || max != 3 {
		t.Fatalf("max = %d err=%v", max, err)
	}
	for _, tc := range []struct {
		after int64
		want  int
	}{{0, 3}, {1, 2}, {2, 1}, {3, 0}, {9, 0}} {
		if n, err := r.CountNotificationsAfter(ctx, tc.after); err != nil || n != tc.want {
			t.Errorf("count after %d = %d err=%v, want %d", tc.after, n, err, tc.want)
		}
	}
}

func TestLatestDelivery(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	r := st.Reads()
	if _, _, ok, err := r.LatestDelivery(ctx); err != nil || ok {
		t.Fatalf("empty latest: ok=%v err=%v", ok, err)
	}
	insertNotif(t, st, Notification{Title: "failed one", RequestedLevel: "active", Level: "active",
		Ingress: "api", CreatedAt: 100,
		Deliveries: []Delivery{{Outlet: "bark", Device: "iphone", Status: "failed", Attempts: 2, Error: "bark: HTTP 500"}}})
	d, at, ok, err := r.LatestDelivery(ctx)
	if err != nil || !ok {
		t.Fatalf("latest: ok=%v err=%v", ok, err)
	}
	if d.Status != "failed" || d.Error != "bark: HTTP 500" || at != 100 {
		t.Fatalf("latest = %+v at=%d", d, at)
	}
	// a newer notification with a successful delivery takes over
	insertNotif(t, st, Notification{Title: "ok one", RequestedLevel: "active", Level: "active",
		Ingress: "api", CreatedAt: 200,
		Deliveries: []Delivery{{Outlet: "bark", Device: "iphone", Status: "ok", Attempts: 1}}})
	d, at, ok, err = r.LatestDelivery(ctx)
	if err != nil || !ok || d.Status != "ok" || at != 200 {
		t.Fatalf("latest after ok = %+v at=%d ok=%v err=%v", d, at, ok, err)
	}
}
