package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func putSnapshot(t *testing.T, tx *Tx, id, hash string, createdAt, updatedAt int64) (SnapshotRow, bool) {
	t.Helper()
	row, inserted, err := tx.PutSnapshot(context.Background(), SnapshotRow{
		ID: id, Hash: hash, State: `{"v":"` + hash + `"}`, Summary: "s " + id, Origin: "auto", CreatedAt: createdAt, UpdatedAt: updatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	return row, inserted
}

func TestSnapshotMigrationCreatesTable(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	list, err := st.Reads().ListSnapshots(ctx)
	if err != nil || list == nil || len(list) != 0 {
		t.Fatalf("fresh list = %#v, %v", list, err)
	}
	if n, m, err := st.Reads().SnapshotsStamp(ctx); err != nil || n != 0 || m != 0 {
		t.Fatalf("fresh stamp = %d %d %v", n, m, err)
	}
}

func TestSnapshotsPutTouchAndList(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	put := func(id, hash string, createdAt, updatedAt int64) (SnapshotRow, bool) {
		t.Helper()
		var row SnapshotRow
		var inserted bool
		err := st.WithTx(ctx, func(tx *Tx) error {
			var err error
			row, inserted, err = tx.PutSnapshot(context.Background(), SnapshotRow{
				ID: id, Hash: hash, State: `{"v":"` + hash + `"}`, Summary: "s " + id, Origin: "auto", CreatedAt: createdAt, UpdatedAt: updatedAt,
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return row, inserted
	}

	if row, inserted := put("snp_a", "h-a", 10, 10); !inserted || row.ID != "snp_a" {
		t.Fatalf("first put = %+v inserted %v", row, inserted)
	}
	if row, inserted := put("snp_b", "h-b", 20, 12); !inserted || row.ID != "snp_b" {
		t.Fatalf("second put = %+v inserted %v", row, inserted)
	}
	// The same content again only moves updated_at: the first row keeps its id and origin.
	row, inserted := put("snp_c", "h-a", 30, 30)
	if inserted || row.ID != "snp_a" || row.UpdatedAt != 30 {
		t.Fatalf("same hash put = %+v inserted %v", row, inserted)
	}
	list, err := st.Reads().ListSnapshots(ctx)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	// Newest updated_at first; a is back on top after being touched.
	if list[0].ID != "snp_a" || list[0].CreatedAt != 10 || list[0].UpdatedAt != 30 || list[1].ID != "snp_b" {
		t.Fatalf("order = %+v", list)
	}
	if got, err := st.Reads().GetSnapshot(ctx, "snp_a"); err != nil || got.State != `{"v":"h-a"}` || got.Summary != "s snp_a" || got.Origin != "auto" {
		t.Fatalf("get = %+v, %v", got, err)
	}
	if got, err := st.Reads().GetSnapshotByHash(ctx, "h-b"); err != nil || got.ID != "snp_b" {
		t.Fatalf("get by hash = %+v, %v", got, err)
	}
	if _, err := st.Reads().GetSnapshot(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := st.Reads().GetSnapshotByHash(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown hash: %v", err)
	}
	if n, m, err := st.Reads().SnapshotsStamp(ctx); err != nil || n != 2 || m != 30 {
		t.Fatalf("stamp = %d %d %v", n, m, err)
	}

	// Touching a snapshot that is gone says so.
	err = st.WithTx(ctx, func(tx *Tx) error { return tx.TouchSnapshot(ctx, "snp_b", 40) })
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := st.Reads().ListSnapshots(ctx); list[0].ID != "snp_b" || list[0].UpdatedAt != 40 {
		t.Fatalf("after touch = %+v", list)
	}
	err = st.WithTx(ctx, func(tx *Tx) error { return tx.TouchSnapshot(ctx, "gone", 50) })
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("touch unknown: %v", err)
	}
}

func TestSnapshotsTrimKeepsTheNewest(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	// Equal times fall back to insertion order, so the outcome does not depend on the clock.
	err := st.WithTx(ctx, func(tx *Tx) error {
		for i := 1; i <= 12; i++ {
			putSnapshot(t, tx, fmt.Sprintf("snp_%02d", i), fmt.Sprintf("h-%02d", i), int64(i), int64(i))
		}
		return tx.TrimSnapshots(ctx, 10)
	})
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.Reads().ListSnapshots(ctx)
	if err != nil || len(list) != 10 {
		t.Fatalf("kept %d, %v", len(list), err)
	}
	if list[0].ID != "snp_12" || list[9].ID != "snp_03" {
		t.Fatalf("kept range wrong: first %s last %s", list[0].ID, list[9].ID)
	}
	for _, s := range list {
		if s.ID == "snp_01" || s.ID == "snp_02" {
			t.Fatalf("%s should have been trimmed", s.ID)
		}
	}
}

func TestDecorationChangeStamp(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if seq, at, err := st.Reads().DecorationChangeStamp(ctx); err != nil || seq != 0 || at != 0 {
		t.Fatalf("empty stamp = %d %d %v", seq, at, err)
	}
	// insertChange writes kind "theme" at created_at 1.
	s1 := insertChange(t, st, "chg_1", "theme", nil, strp(`{}`))
	err := st.WithTx(ctx, func(tx *Tx) error {
		_, err := tx.InsertChange(ctx, ChangeRow{ID: "chg_2", Actor: "user", Kind: "layout", Target: "layout:phone-vertical",
			Summary: "s", After: strp(`{}`), CreatedAt: 9})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	seq, at, err := st.Reads().DecorationChangeStamp(ctx)
	if err != nil || seq != s1+1 || at != 9 {
		t.Fatalf("stamp = %d %d %v, want seq %d at 9", seq, at, err, s1+1)
	}
}

func TestDeleteLayout(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.DeleteLayout(ctx, "desktop-vertical"); !errors.Is(err, ErrNotFound) {
			return fmt.Errorf("deleting a layout that was never stored: %v", err)
		}
		return tx.PutLayout(ctx, LayoutRow{ID: "desktop-vertical", Version: 3, Items: `[]`, Hidden: `[]`, UpdatedBy: "user", UpdatedAt: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.DeleteLayout(ctx, "desktop-vertical") }); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Reads().GetLayout(ctx, "desktop-vertical"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("layout should be gone, got %v", err)
	}
}
