package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func putPush(t *testing.T, st *Store, s PushSubscription, replace string) (PushSubscription, bool) {
	t.Helper()
	var row PushSubscription
	var created bool
	if err := st.WithTx(context.Background(), func(tx *Tx) error {
		var err error
		if row, created, err = tx.PutPushSubscription(context.Background(), s, replace); err != nil {
			t.Fatal(err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return row, created
}

func sub(id, endpoint string, at int64) PushSubscription {
	return PushSubscription{ID: id, Endpoint: endpoint, P256dh: "p256-" + id, Auth: "auth-" + id, Name: "name-" + id, CreatedAt: at}
}

// notificationWith stores a notification with its deliveries and returns its
// id and the ids of the delivery rows.
func notificationWith(t *testing.T, st *Store, title string, at int64, deliveries ...Delivery) (int64, []int64) {
	t.Helper()
	id, ids, err := st.InsertNotificationRows(context.Background(), Notification{
		Title: title, RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: at, Deliveries: deliveries,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id, ids
}

// deliveryRow is one delivery row as stored, for the assertions below.
type deliveryRow struct {
	status, errMsg, sub string
	attempts            int
	delivered, next     sqlNull
}

func readDelivery(t *testing.T, st *Store, id int64) deliveryRow {
	t.Helper()
	var r deliveryRow
	err := st.db.QueryRow(`SELECT status, attempts, COALESCE(error, ''), delivered_at, next_attempt_at, COALESCE(subscription_id, '')
		FROM deliveries WHERE id = ?`, id).Scan(&r.status, &r.attempts, &r.errMsg, &r.delivered, &r.next, &r.sub)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func setResult(t *testing.T, st *Store, u DeliveryUpdate) {
	t.Helper()
	if err := st.WithTx(context.Background(), func(tx *Tx) error { return tx.SetDeliveryResult(context.Background(), u) }); err != nil {
		t.Fatal(err)
	}
}

// sqlNull reads an INTEGER column that may be NULL.
type sqlNull struct {
	i     int64
	valid bool
}

func (n *sqlNull) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*n = sqlNull{}
	case int64:
		*n = sqlNull{i: x, valid: true}
	default:
		return errors.New("not an integer or NULL")
	}
	return nil
}

func at(i int64, valid bool) sqlNull { return sqlNull{i: i, valid: valid} }

func TestPushSubscriptionsAreStoredRefreshedListedAndRemoved(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()

	created, wasCreated := putPush(t, st, sub("sub_a", "https://push.example/a", 100), "")
	if !wasCreated || created.ID != "sub_a" {
		t.Fatalf("first put: %+v created %v", created, wasCreated)
	}
	if got, err := st.Reads().GetPushSubscription(ctx, "sub_a"); err != nil || got.Endpoint != "https://push.example/a" || got.P256dh != "p256-sub_a" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := st.Reads().GetPushSubscription(ctx, "sub_nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown subscription: err = %v", err)
	}
	// The outcome of the last push is kept on the row.
	if err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.SetPushOutcome(ctx, "sub_a", 150, "push service answered HTTP 503"); err != nil {
			return err
		}
		return tx.SetPushOutcome(ctx, "sub_a", 0, "")
	}); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Reads().GetPushSubscription(ctx, "sub_a"); got.LastOkAt != 150 || got.LastError != "" {
		t.Errorf("outcome: last ok %d, last error %q", got.LastOkAt, got.LastError)
	}

	// The same endpoint is a refresh of the same row.
	fresh := sub("sub_ignored", "https://push.example/a", 999)
	fresh.Name, fresh.P256dh, fresh.Client = "refreshed", "p256-new", "iPad · 添加到主屏幕"
	if row, wasCreated := putPush(t, st, fresh, ""); wasCreated || row.ID != "sub_a" || row.CreatedAt != 100 || row.LastOkAt != 150 ||
		row.Name != "refreshed" || row.P256dh != "p256-new" || row.Client != "iPad · 添加到主屏幕" {
		t.Errorf("refresh: %+v created %v", row, wasCreated)
	}
	putPush(t, st, sub("sub_b", "https://push.example/b", 300), "")
	putPush(t, st, sub("sub_c", "https://push.example/c", 200), "")
	if list, err := st.Reads().ListPushSubscriptions(ctx); err != nil || len(list) != 3 || list[0].ID != "sub_b" || list[1].ID != "sub_c" || list[2].ID != "sub_a" {
		t.Errorf("list, newest first = %+v err %v", list, err)
	}

	// Renaming.
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.RenamePushSubscription(ctx, "sub_b", "客厅 iPad") }); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Reads().GetPushSubscription(ctx, "sub_b"); got.Name != "客厅 iPad" {
		t.Errorf("renamed to %q", got.Name)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.RenamePushSubscription(ctx, "sub_nope", "x") }); !errors.Is(err, ErrNotFound) {
		t.Errorf("rename unknown: err = %v", err)
	}

	// Removing: what was delivered stays in the history, what waits goes.
	pendingID, _ := notificationWith(t, st, "waiting", 400, Delivery{Outlet: OutletWebPush, Device: "客厅 iPad", Status: "pending", SubscriptionID: "sub_b"})
	deliveredID, _ := notificationWith(t, st, "delivered", 300, Delivery{Outlet: OutletWebPush, Device: "客厅 iPad", Status: "ok", Attempts: 1, SubscriptionID: "sub_b"})
	if err := st.RemovePushSubscription(ctx, "sub_b"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Reads().GetPushSubscription(ctx, "sub_b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("removed subscription: err = %v", err)
	}
	if err := st.RemovePushSubscription(ctx, "sub_b"); !errors.Is(err, ErrNotFound) {
		t.Errorf("removing twice: err = %v", err)
	}
	rows, _, err := st.Reads().RecentNotifications(ctx, 10)
	if err != nil || len(rows) != 2 {
		t.Fatalf("notifications = %+v err %v", rows, err)
	}
	if waiting, done := rows[1], rows[0]; waiting.ID != pendingID || len(waiting.Deliveries) != 0 || done.ID != deliveredID || len(done.Deliveries) != 1 {
		t.Errorf("waiting = %+v, delivered = %+v", waiting, done)
	}
	// The history the API shows never names the subscription or its secrets.
	raw, _ := json.Marshal(rows)
	if strings.Contains(string(raw), "sub_b") || strings.Contains(string(raw), "subscription") {
		t.Errorf("the history carries the subscription: %s", raw)
	}
}

func TestAPushSubscriptionChangeMovesTheDeviceRow(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	old := sub("sub_old", "https://push.example/old", 100)
	old.Name, old.Client = "客厅 iPad", "iPad · 添加到主屏幕"
	putPush(t, st, old, "")
	_, waiting := notificationWith(t, st, "waiting", 100, Delivery{Outlet: OutletWebPush, Device: "客厅 iPad", Status: "pending", SubscriptionID: "sub_old"})
	setResult(t, st, DeliveryUpdate{ID: waiting[0], Status: "pending", Attempts: 1, NextAttemptAt: 530})
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.SetPushOutcome(ctx, "sub_old", 150, "") }); err != nil {
		t.Fatal(err)
	}

	// replaceEndpoint naming the row itself is no change at all.
	if _, created := putPush(t, st, old, "https://push.example/old"); created {
		t.Error("naming the row itself created a row")
	}
	// The same device with a new subscription: the row is moved, not replaced.
	moved, created := putPush(t, st, sub("sub_ignored", "https://push.example/new", 999), "https://push.example/old")
	if created || moved.ID != "sub_old" || moved.Endpoint != "https://push.example/new" || moved.P256dh != "p256-sub_ignored" ||
		moved.Name != "客厅 iPad" || moved.Client != "iPad · 添加到主屏幕" || moved.CreatedAt != 100 || moved.LastOkAt != 150 {
		t.Errorf("moved row = %+v, created %v", moved, created)
	}
	// What was waiting for it is still waiting.
	if got := readDelivery(t, st, waiting[0]); got.status != "pending" || got.sub != "sub_old" || got.next != at(530, true) {
		t.Errorf("the waiting delivery = %+v", got)
	}
	// An empty description of the browser keeps the old one; a new one replaces it.
	withAgent := sub("sub_ignored", "https://push.example/newest", 999)
	withAgent.UserAgent = "Mozilla/5.0 (New)"
	if moved, created = putPush(t, st, withAgent, "https://push.example/new"); created || moved.ID != "sub_old" || moved.UserAgent != "Mozilla/5.0 (New)" || moved.Endpoint != "https://push.example/newest" {
		t.Errorf("moved again = %+v created %v", moved, created)
	}
	if moved, _ = putPush(t, st, sub("sub_ignored", "https://push.example/newest-2", 999), "https://push.example/newest"); moved.ID != "sub_old" || moved.UserAgent != "Mozilla/5.0 (New)" {
		t.Errorf("moved without a new user agent = %+v", moved)
	}
	if list, _ := st.Reads().ListPushSubscriptions(ctx); len(list) != 1 || list[0].ID != "sub_old" {
		t.Errorf("list = %+v", list)
	}

	// A replaceEndpoint nothing has is ignored: the subscription is simply stored.
	putPush(t, st, sub("sub_other", "https://push.example/other", 300), "")
	if row, created := putPush(t, st, sub("sub_new", "https://push.example/fresh", 400), "https://push.example/never-existed"); !created || row.ID != "sub_new" {
		t.Errorf("put: %+v created %v", row, created)
	}
	// A known endpoint that also takes over another row: that other row goes.
	if row, created := putPush(t, st, sub("sub_ignored", "https://push.example/fresh", 400), "https://push.example/other"); created || row.ID != "sub_new" {
		t.Errorf("refresh with a takeover: %+v created %v", row, created)
	}
	if list, _ := st.Reads().ListPushSubscriptions(ctx); len(list) != 2 {
		t.Errorf("list after the takeover = %+v", list)
	}
}

func TestDeliveryResultsAreWrittenBackToTheirRows(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	id, ids, err := st.InsertNotificationRows(ctx, Notification{Title: "n", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 500,
		Deliveries: []Delivery{
			{Outlet: OutletBark, Device: "iphone", Status: "pending"},
			{Outlet: OutletWebPush, Device: "My iPhone", Status: "pending", SubscriptionID: "sub_a"},
		}})
	if err != nil || len(ids) != 2 {
		t.Fatalf("insert: ids %v err %v", ids, err)
	}
	bark, push := deliveryRow{status: "pending"}, deliveryRow{status: "pending", sub: "sub_a"}
	if got := readDelivery(t, st, ids[0]); got != bark {
		t.Errorf("the Bark row starts as %+v", got)
	}
	if got := readDelivery(t, st, ids[1]); got != push {
		t.Errorf("the push row starts as %+v", got)
	}

	// Bark: the outcome of the two attempts.
	setResult(t, st, DeliveryUpdate{ID: ids[0], Status: "ok", Attempts: 2, DeliveredAt: 509})
	// Push: waiting for another turn.
	setResult(t, st, DeliveryUpdate{ID: ids[1], Status: "pending", Attempts: 1, Error: "push service answered HTTP 503", NextAttemptAt: 530})
	if got := readDelivery(t, st, ids[0]); got != (deliveryRow{status: "ok", attempts: 2, delivered: at(509, true)}) {
		t.Errorf("bark row = %+v", got)
	}
	if got := readDelivery(t, st, ids[1]); got != (deliveryRow{status: "pending", attempts: 1, sub: "sub_a", errMsg: "push service answered HTTP 503", next: at(530, true)}) {
		t.Errorf("push row = %+v", got)
	}
	// A result that ends the wait clears the next turn and the error.
	setResult(t, st, DeliveryUpdate{ID: ids[1], Status: "ok", Attempts: 2, DeliveredAt: 530})
	if got := readDelivery(t, st, ids[1]); got != (deliveryRow{status: "ok", attempts: 2, sub: "sub_a", delivered: at(530, true)}) {
		t.Errorf("push row after success = %+v", got)
	}

	// Plain InsertNotification behaves as before and leaves the new columns empty.
	if _, err := st.InsertNotification(ctx, Notification{Title: "m", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: 600,
		Deliveries: []Delivery{{Outlet: OutletBark, Device: "iphone", Status: "ok", Attempts: 1}}}); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.ListNotifications(ctx, "", 5); len(list) != 2 || list[0].Title != "m" || list[1].ID != id || len(list[1].Deliveries) != 2 {
		t.Errorf("list = %+v", list)
	}
	if recent, _, _ := st.Reads().RecentNotifications(ctx, 5); recent[1].Deliveries[0].Status != "ok" || recent[1].Deliveries[1].Attempts != 2 {
		t.Errorf("recent = %+v", recent[1].Deliveries)
	}
}

func TestDuePushDeliveriesAreWhatTheQueueReplays(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	const now = 10_000
	pending := func(subID string) Delivery {
		return Delivery{Outlet: OutletWebPush, Device: subID, Status: "pending", SubscriptionID: subID}
	}
	// due: its next turn has come.
	dueID, due := notificationWith(t, st, "due", now-100, pending("sub_due"))
	setResult(t, st, DeliveryUpdate{ID: due[0], Status: "pending", Attempts: 1, NextAttemptAt: now - 1})
	// early: its next turn is a second ahead (a turn that has come exactly now is due).
	_, early := notificationWith(t, st, "early", now-100, pending("sub_early"))
	setResult(t, st, DeliveryUpdate{ID: early[0], Status: "pending", Attempts: 1, NextAttemptAt: now + 1})
	// abandoned: no next turn, and older than the grace period.
	abandonedID, abandoned := notificationWith(t, st, "abandoned", now-120, pending("sub_abandoned"))
	// fresh: no next turn, inside the grace period.
	notificationWith(t, st, "fresh", now-119, pending("sub_fresh"))
	// Finished rows are never replayed, nor is a Bark row, whatever its age.
	notificationWith(t, st, "done", now-500, Delivery{Outlet: OutletWebPush, Device: "x", Status: "failed", SubscriptionID: "sub_x"})
	notificationWith(t, st, "bark", now-500, Delivery{Outlet: OutletBark, Device: "iphone", Status: "pending"})

	got, err := st.Reads().DuePushDeliveries(ctx, now, 120, 100)
	if err != nil || len(got) != 2 {
		t.Fatalf("due = %+v err %v", got, err)
	}
	// In the order they were recorded.
	if got[0] != (PendingPush{DeliveryID: due[0], NotificationID: dueID, SubscriptionID: "sub_due", Attempts: 1, Title: "due", Level: "active", CreatedAt: now - 100}) {
		t.Errorf("first = %+v", got[0])
	}
	if got[1] != (PendingPush{DeliveryID: abandoned[0], NotificationID: abandonedID, SubscriptionID: "sub_abandoned", Attempts: 0, Title: "abandoned", Level: "active", CreatedAt: now - 120}) {
		t.Errorf("second = %+v", got[1])
	}
	if got, _ := st.Reads().DuePushDeliveries(ctx, now, 120, 1); len(got) != 1 || got[0].SubscriptionID != "sub_due" {
		t.Errorf("limit 1 = %+v", got)
	}
	// Nothing without a subscription is ever due, and nothing is nil.
	if got, _ := st.Reads().DuePushDeliveries(ctx, now-1000, 120, 100); got == nil || len(got) != 0 {
		t.Errorf("an hour earlier = %+v", got)
	}
}

func TestExpirePendingGivesUpOnWhatWaitedLongEnough(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	const now = 10_000
	_, oldPush := notificationWith(t, st, "old push", now-86_401, Delivery{Outlet: OutletWebPush, Device: "a", Status: "pending", SubscriptionID: "sub_a"})
	_, oldBark := notificationWith(t, st, "old bark", now-601, Delivery{Outlet: OutletBark, Device: "iphone", Status: "pending"})
	_, youngPush := notificationWith(t, st, "young push", now-86_399, Delivery{Outlet: OutletWebPush, Device: "b", Status: "pending", SubscriptionID: "sub_b", Error: "down"})
	_, youngBark := notificationWith(t, st, "young bark", now-599, Delivery{Outlet: OutletBark, Device: "iphone", Status: "pending"})
	_, finished := notificationWith(t, st, "finished", now-90_000, Delivery{Outlet: OutletWebPush, Device: "c", Status: "ok", SubscriptionID: "sub_c"})

	if changed, err := st.ExpirePending(ctx, now-86_400, now-600, "push: too late", "bark: interrupted"); err != nil || changed != 2 {
		t.Fatalf("changed %d err %v", changed, err)
	}
	for _, tc := range []struct {
		name string
		id   int64
		want deliveryRow
	}{
		{"a push past its day", oldPush[0], deliveryRow{status: "failed", errMsg: "push: too late", sub: "sub_a"}},
		{"a Bark row whose sender is gone", oldBark[0], deliveryRow{status: "failed", errMsg: "bark: interrupted"}},
		{"a push still inside its day", youngPush[0], deliveryRow{status: "pending", errMsg: "down", sub: "sub_b"}},
		{"a Bark row that may still be at work", youngBark[0], deliveryRow{status: "pending"}},
		{"a finished row", finished[0], deliveryRow{status: "ok", sub: "sub_c"}},
	} {
		if got := readDelivery(t, st, tc.id); got != tc.want {
			t.Errorf("%s = %+v, want %+v", tc.name, got, tc.want)
		}
	}
	if changed, _ := st.ExpirePending(ctx, now-86_400, now-600, "", ""); changed != 0 {
		t.Errorf("a second pass changed %d rows", changed)
	}
}

func TestForgettingASubscriptionRemovesItAndWhatWaitedForIt(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	putPush(t, st, sub("sub_gone", "https://push.example/gone", 100), "")
	first, a := notificationWith(t, st, "a", 100, Delivery{Outlet: OutletWebPush, Device: "x", Status: "pending", SubscriptionID: "sub_gone"})
	second, b := notificationWith(t, st, "b", 100, Delivery{Outlet: OutletWebPush, Device: "x", Status: "pending", SubscriptionID: "sub_gone"})
	third, c := notificationWith(t, st, "c", 100, Delivery{Outlet: OutletWebPush, Device: "x", Status: "ok", SubscriptionID: "sub_gone"})

	if err := st.ForgetPushSubscription(ctx, "sub_gone", a[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Reads().GetPushSubscription(ctx, "sub_gone"); !errors.Is(err, ErrNotFound) {
		t.Errorf("subscription: err = %v", err)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM deliveries WHERE id = ?`, a[0]); n != 0 {
		t.Errorf("the delivery that found out is still there (%d rows)", n)
	}
	if got := readDelivery(t, st, c[0]); got.status != "ok" {
		t.Errorf("the delivered row = %+v", got)
	}
	// Gone already: fine, with or without a delivery to drop.
	if err := st.ForgetPushSubscription(ctx, "sub_gone", b[0]); err != nil {
		t.Errorf("forgetting twice: err = %v", err)
	}
	// A notification goes with all of its deliveries.
	if err := st.DeleteNotification(ctx, second); err != nil {
		t.Fatal(err)
	}
	if list, err := st.ListNotifications(ctx, "", 5); err != nil || len(list) != 2 || list[0].ID != third || list[1].ID != first {
		t.Errorf("list, newest first = %+v err %v", list, err)
	}
	if n := countRows(t, st, `SELECT COUNT(*) FROM deliveries WHERE notification_id = ?`, second); n != 0 {
		t.Errorf("deliveries of the deleted notification left: %d", n)
	}
}

func countRows(t *testing.T, st *Store, q string, args ...any) int {
	t.Helper()
	var n int
	if err := st.db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
