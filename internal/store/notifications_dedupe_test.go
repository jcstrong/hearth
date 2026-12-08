package store

import (
	"context"
	"testing"
)

// Only a notification that was delivered, or whose delivery is still waiting,
// holds its dedupe key. One where every delivery failed, one that was muted
// and one only recorded (no outlet) leave the way free for a resend.
func TestFindRecentDedupeNeedsADeliveryThatStands(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	const key = "cert-due"
	failed := Delivery{Outlet: "bark", Device: "iphone", Status: "failed", Attempts: 2, Error: "timeout"}
	ok := Delivery{Outlet: "bark", Device: "iphone", Status: "ok", Attempts: 1, DeliveredAt: 1}
	pending := Delivery{Outlet: "webpush", Device: "chrome", Status: "pending"}

	ins := func(app string, at int64, muted bool, ds ...Delivery) (int64, []int64) {
		t.Helper()
		id, ids, err := st.InsertNotificationRows(ctx, Notification{
			AppID: app, Title: "x", RequestedLevel: "active", Level: "active",
			Muted: muted, Ingress: "api", CreatedAt: at, DedupeKey: key, Deliveries: ds,
		})
		if err != nil {
			t.Fatal(err)
		}
		return id, ids
	}
	find := func(app, k string, since int64) (int64, bool) {
		t.Helper()
		got, ok, err := st.FindRecentDedupe(ctx, app, k, since)
		if err != nil {
			t.Fatal(err)
		}
		return got.ID, ok
	}

	// Nobody reached, muted, or only recorded: none of them holds the key.
	ins("demo", 100, false, failed, failed)
	ins("demo", 101, true)
	ins("demo", 102, false)
	if id, ok := find("demo", key, 0); ok {
		t.Fatalf("found notification %d among the failed, muted and outlet-less records", id)
	}

	// A delivery still waiting for its turn holds the key.
	waiting, waitingIDs := ins("demo", 103, false, failed, pending)
	if id, ok := find("demo", key, 0); !ok || id != waiting {
		t.Fatalf("waiting delivery: got %d, %v; want %d", id, ok, waiting)
	}

	// A delivered one is newer: it is the one reported.
	delivered, deliveredIDs := ins("demo", 104, false, ok)
	if id, ok := find("demo", key, 0); !ok || id != delivered {
		t.Fatalf("delivered: got %d, %v; want %d", id, ok, delivered)
	}
	// Another app, another key, or a window that starts after it: not found.
	ins("other", 105, false, ok)
	if id, ok := find("other", key, 0); !ok || id == 0 {
		t.Fatalf("the other app's record: got %d, %v; want its own", id, ok)
	}
	if id, ok := find("demo", "cert-other", 0); ok {
		t.Fatalf("another key found notification %d", id)
	}
	if id, ok := find("demo", key, 105); ok {
		t.Fatalf("older than the window: found notification %d", id)
	}
	if id, ok := find("demo", key, 104); !ok || id != delivered {
		t.Fatalf("window from its own second: got %d, %v; want %d", id, ok, delivered)
	}

	// Once the delivered one and the waiting one have failed too, nothing holds the key.
	set := func(id int64) {
		t.Helper()
		if err := st.WithTx(ctx, func(tx *Tx) error {
			return tx.SetDeliveryResult(ctx, DeliveryUpdate{ID: id, Status: "failed", Attempts: 3, Error: "gone"})
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(deliveredIDs[0])
	if id, ok := find("demo", key, 0); !ok || id != waiting {
		t.Fatalf("after the delivered one failed: got %d, %v; want the waiting one %d", id, ok, waiting)
	}
	set(waitingIDs[1])
	if id, ok := find("demo", key, 0); ok {
		t.Fatalf("after every delivery failed: found notification %d", id)
	}
}
