package store

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func strp(s string) *string { return &s }

func seedApp(t *testing.T, st *Store, id string, created int64) {
	t.Helper()
	err := st.InsertApp(context.Background(), App{
		ID: id, HostID: "local", Name: id, Kind: "app", Owner: "t", Source: "cli", Status: "active",
		CreatedAt: created, UpdatedAt: created,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestUIMigrationCreatesTables(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	for _, table := range []string{"layouts", "theme", "palettes", "changes"} {
		var n int
		if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
			t.Fatalf("table %s: %v", table, err)
		}
	}
	// icon_def exists on apps and is empty for a fresh app.
	seedApp(t, st, "a", 1)
	def, err := st.Reads().AppIconDef(ctx, "a")
	if err != nil || def != "" {
		t.Fatalf("icon def = %q, %v", def, err)
	}
}

func TestLayoutRoundTripAndUpsert(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	if _, err := st.Reads().GetLayout(ctx, "desktop-horizontal"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.PutLayout(ctx, LayoutRow{ID: "desktop-horizontal", Version: 1, Items: `[]`, Hidden: `[]`, UpdatedBy: "user", UpdatedAt: 5}); err != nil {
			return err
		}
		// A read inside the transaction sees the write.
		l, err := tx.GetLayout(ctx, "desktop-horizontal")
		if err != nil || l.Version != 1 {
			return fmt.Errorf("in-tx read: %+v %v", l, err)
		}
		return tx.PutLayout(ctx, LayoutRow{ID: "desktop-horizontal", Version: 2, Items: `[{"key":"app:a"}]`, Hidden: `["b"]`, UpdatedBy: "cli", UpdatedAt: 6})
	})
	if err != nil {
		t.Fatal(err)
	}
	l, err := st.Reads().GetLayout(ctx, "desktop-horizontal")
	if err != nil {
		t.Fatal(err)
	}
	if l.Version != 2 || l.Items != `[{"key":"app:a"}]` || l.Hidden != `["b"]` || l.UpdatedBy != "cli" || l.UpdatedAt != 6 {
		t.Fatalf("got %+v", l)
	}
}

func TestWithTxRollsBackOnError(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	boom := errors.New("boom")
	err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.PutTheme(ctx, ThemeRow{Params: `{}`, Version: 1, UpdatedBy: "user", UpdatedAt: 1}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if _, err := st.Reads().GetTheme(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("theme should not exist after rollback, got %v", err)
	}
	// The single connection is released: the pool still works.
	if err := st.WithTx(ctx, func(tx *Tx) error {
		return tx.PutTheme(ctx, ThemeRow{Params: `{"a":1}`, Version: 1, UpdatedBy: "user", UpdatedAt: 2})
	}); err != nil {
		t.Fatal(err)
	}
	th, err := st.Reads().GetTheme(ctx)
	if err != nil || th.Params != `{"a":1}` {
		t.Fatalf("theme = %+v, %v", th, err)
	}
}

func TestPalettesCRUD(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	err := st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.PutPalette(ctx, PaletteRow{ID: "teal", Kind: "scheme", Name: "青", Def: `{"v":1}`, CreatedBy: "user", CreatedAt: 1, UpdatedAt: 1}); err != nil {
			return err
		}
		// Upsert keeps created_by / created_at.
		return tx.PutPalette(ctx, PaletteRow{ID: "teal", Kind: "scheme", Name: "青2", Def: `{"v":2}`, CreatedBy: "other", CreatedAt: 9, UpdatedAt: 2})
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := st.Reads().GetPalette(ctx, "teal")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "青2" || p.Def != `{"v":2}` || p.CreatedBy != "user" || p.CreatedAt != 1 || p.UpdatedAt != 2 {
		t.Fatalf("got %+v", p)
	}
	list, err := st.Reads().ListPalettes(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	err = st.WithTx(ctx, func(tx *Tx) error { return tx.DeletePalette(ctx, "teal") })
	if err != nil {
		t.Fatal(err)
	}
	err = st.WithTx(ctx, func(tx *Tx) error { return tx.DeletePalette(ctx, "teal") })
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
	if list, _ := st.Reads().ListPalettes(ctx); list == nil || len(list) != 0 {
		t.Fatalf("want empty non-nil, got %#v", list)
	}
}

func TestSetAppAppearance(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	seedApp(t, st, "a", 1)
	seedApp(t, st, "b", 2)
	err := st.WithTx(ctx, func(tx *Tx) error {
		return tx.SetAppAppearance(ctx, "a", "Alpha", `{"src":"x"}`, 50)
	})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := st.GetApp(ctx, "a")
	if a.Name != "Alpha" || a.UpdatedAt != 50 {
		t.Fatalf("app = %+v", a)
	}
	defs, err := st.Reads().AppIconDefs(ctx)
	if err != nil || len(defs) != 1 || defs["a"] != `{"src":"x"}` {
		t.Fatalf("defs = %v, %v", defs, err)
	}
	// Empty icon_def clears it.
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.SetAppAppearance(ctx, "a", "Alpha", "", 51) }); err != nil {
		t.Fatal(err)
	}
	if defs, _ := st.Reads().AppIconDefs(ctx); len(defs) != 0 {
		t.Fatalf("defs = %v", defs)
	}
	err = st.WithTx(ctx, func(tx *Tx) error { return tx.SetAppAppearance(ctx, "zzz", "x", "", 1) })
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown app: %v", err)
	}
}

func TestAppsStamp(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	n, m, err := st.Reads().AppsStamp(ctx)
	if err != nil || n != 0 || m != 0 {
		t.Fatalf("empty stamp = %d %d %v", n, m, err)
	}
	seedApp(t, st, "a", 10)
	seedApp(t, st, "b", 20)
	n, m, _ = st.Reads().AppsStamp(ctx)
	if n != 2 || m != 20 {
		t.Fatalf("stamp = %d %d", n, m)
	}
	if err := st.SoftDeleteApp(ctx, "a", 30); err != nil {
		t.Fatal(err)
	}
	n, m, _ = st.Reads().AppsStamp(ctx)
	if n != 1 || m != 30 {
		t.Fatalf("after delete stamp = %d %d", n, m)
	}
}

func insertChange(t *testing.T, st *Store, id, target string, before, after *string) int64 {
	t.Helper()
	var seq int64
	err := st.WithTx(context.Background(), func(tx *Tx) error {
		var err error
		seq, err = tx.InsertChange(context.Background(), ChangeRow{
			ID: id, Actor: "user", Kind: "theme", Target: target, Summary: "s " + id,
			Before: before, After: after, CreatedAt: 1,
		})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

func TestChangesQueries(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	r := st.Reads()
	if seq, err := r.MaxChangeSeq(ctx); err != nil || seq != 0 {
		t.Fatalf("empty max seq = %d %v", seq, err)
	}
	s1 := insertChange(t, st, "chg_1", "theme", nil, strp(`{"a":1}`))
	s2 := insertChange(t, st, "chg_2", "layout:x", strp(`{}`), nil)
	s3 := insertChange(t, st, "chg_3", "theme", strp(`{"a":1}`), strp(`{"a":2}`))
	if !(s1 < s2 && s2 < s3) {
		t.Fatalf("seq not increasing: %d %d %d", s1, s2, s3)
	}

	c, err := r.GetChange(ctx, "chg_1")
	if err != nil {
		t.Fatal(err)
	}
	if c.Before != nil || c.After == nil || *c.After != `{"a":1}` {
		t.Fatalf("nil before / non-nil after not preserved: %+v", c)
	}
	c2, _ := r.GetChange(ctx, "chg_2")
	if c2.Before == nil || c2.After != nil {
		t.Fatalf("non-nil before / nil after not preserved: %+v", c2)
	}
	if _, err := r.GetChange(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown change: %v", err)
	}

	all, _ := r.ListChanges(ctx, 10, "")
	if len(all) != 3 || all[0].ID != "chg_3" || all[2].ID != "chg_1" {
		t.Fatalf("newest-first order wrong: %+v", all)
	}
	themeOnly, _ := r.ListChanges(ctx, 10, "theme")
	if len(themeOnly) != 2 {
		t.Fatalf("target filter: %+v", themeOnly)
	}
	if one, _ := r.ListChanges(ctx, 1, ""); len(one) != 1 || one[0].ID != "chg_3" {
		t.Fatalf("limit: %+v", one)
	}
	after, _ := r.ChangesAfter(ctx, s1, 10)
	if len(after) != 2 || after[0].ID != "chg_2" {
		t.Fatalf("ChangesAfter: %+v", after)
	}
	later, _ := r.TargetChangesAfter(ctx, "theme", s1)
	if len(later) != 1 || later[0].ID != "chg_3" {
		t.Fatalf("TargetChangesAfter: %+v", later)
	}

	// Reverted marks: the first mark wins; ClearReverted removes it.
	err = st.WithTx(ctx, func(tx *Tx) error {
		if err := tx.SetReverted(ctx, "chg_9", "chg_1"); err != nil {
			return err
		}
		return tx.SetReverted(ctx, "chg_10", "chg_1", "chg_2")
	})
	if err != nil {
		t.Fatal(err)
	}
	c, _ = r.GetChange(ctx, "chg_1")
	c2, _ = r.GetChange(ctx, "chg_2")
	if c.RevertedBy != "chg_9" || c2.RevertedBy != "chg_10" {
		t.Fatalf("reverted_by: %q %q", c.RevertedBy, c2.RevertedBy)
	}
	if err := st.WithTx(ctx, func(tx *Tx) error { return tx.ClearReverted(ctx, "chg_1") }); err != nil {
		t.Fatal(err)
	}
	if c, _ = r.GetChange(ctx, "chg_1"); c.RevertedBy != "" {
		t.Fatalf("not cleared: %+v", c)
	}
}

func TestChangesAreTrimmedToMax(t *testing.T) {
	st := openTest(t)
	ctx := context.Background()
	err := st.WithTx(ctx, func(tx *Tx) error {
		for i := 1; i <= MaxChanges+7; i++ {
			if _, err := tx.InsertChange(ctx, ChangeRow{
				ID: fmt.Sprintf("chg_%d", i), Actor: "user", Kind: "theme", Target: "theme", Summary: "s", CreatedAt: int64(i),
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err := st.Reads().ListChanges(ctx, 10000, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != MaxChanges {
		t.Fatalf("kept %d, want %d", len(all), MaxChanges)
	}
	if all[0].ID != fmt.Sprintf("chg_%d", MaxChanges+7) || all[len(all)-1].ID != "chg_8" {
		t.Fatalf("kept range wrong: newest %s oldest %s", all[0].ID, all[len(all)-1].ID)
	}
}

func TestSecondConnectionSeesWrites(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	a, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	insertChange(t, a, "chg_x", "theme", nil, strp(`{}`))
	seq, err := b.Reads().MaxChangeSeq(ctx)
	if err != nil || seq == 0 {
		t.Fatalf("second connection max seq = %d, %v", seq, err)
	}
}
