package service

import (
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

func changeByID(t *testing.T, svc *UIService, id string) Change {
	t.Helper()
	list, err := svc.Changes(bg, ChangeQuery{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("change %s not found", id)
	return Change{}
}

func TestChangesListIsNewestFirstAndFilters(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	c1 := mustTheme(t, svc, ThemePatch{Radius: intp(16)}).ChangeID
	c2 := mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "remove", AppID: "a"}).ChangeID
	c3 := mustTheme(t, svc, ThemePatch{Gap: intp(16)}).ChangeID

	all, err := svc.Changes(bg, ChangeQuery{})
	if err != nil || len(all) != 3 || all[0].ID != c3 || all[1].ID != c2 || all[2].ID != c1 {
		t.Fatalf("all = %+v, %v", all, err)
	}
	if all[0].CreatedAt == 0 || all[0].Kind != "theme" || all[0].Target != "theme" {
		t.Fatalf("fields = %+v", all[0])
	}
	theme, _ := svc.Changes(bg, ChangeQuery{Target: "theme"})
	if len(theme) != 2 {
		t.Fatalf("target filter = %+v", theme)
	}
	one, _ := svc.Changes(bg, ChangeQuery{Limit: 1})
	if len(one) != 1 || one[0].ID != c3 {
		t.Fatalf("limit = %+v", one)
	}
	if _, err := svc.Changes(bg, ChangeQuery{Limit: -1}); errCode(err) != "invalid_limit" {
		t.Fatalf("negative limit: %v", err)
	}
	empty, err := svc.Changes(bg, ChangeQuery{Target: "palette:none"})
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v, %v", empty, err)
	}
}

// Path 1: nothing came after the change, so reverting writes the target back.
func TestRevertLatestChange(t *testing.T) {
	svc, _ := newUITest(t)
	c1 := mustTheme(t, svc, ThemePatch{Scheme: strp("celadon")}).ChangeID

	r, err := svc.Revert(bg, AgentActor("bot"), c1, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "applied" || r.ChangeID == "" || r.ChangeID != r.Result.ID || r.Result.RevertOf != c1 || r.Result.Actor != "agent:bot" {
		t.Fatalf("revert = %+v", r)
	}
	if r.Result.Summary != "还原：配色改为青瓷" || r.Result.Kind != "theme" || r.Result.Target != "theme" {
		t.Fatalf("revert change = %+v", r.Result)
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "ink" || th.Version != 2 {
		t.Fatalf("theme after revert = %+v", th)
	}
	if got := changeByID(t, svc, c1); got.RevertedBy != r.ChangeID {
		t.Fatalf("original = %+v", got)
	}
}

// Path 2: a change that was already reverted cannot be reverted again; reverting
// the revert redoes it.
func TestRevertAlreadyRevertedAndRedo(t *testing.T) {
	svc, _ := newUITest(t)
	c1 := mustTheme(t, svc, ThemePatch{Scheme: strp("celadon")}).ChangeID
	rev, err := svc.Revert(bg, ActorUser, c1, false)
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.Revert(bg, ActorUser, c1, false)
	if errCode(err) != "already_reverted" || !strings.Contains(fixHint(err), rev.ChangeID) {
		t.Fatalf("second revert: %v / %q", err, fixHint(err))
	}

	redo, err := svc.Revert(bg, ActorUser, rev.ChangeID, false)
	if err != nil {
		t.Fatalf("redo: %v", err)
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "celadon" {
		t.Fatalf("after redo scheme = %s", th.Params.Scheme)
	}
	if redo.Result.RevertOf != rev.ChangeID {
		t.Fatalf("redo = %+v", redo.Result)
	}
	// The revert is now marked reverted; the original is open again.
	if got := changeByID(t, svc, rev.ChangeID); got.RevertedBy != redo.ChangeID {
		t.Fatalf("revert change = %+v", got)
	}
	if got := changeByID(t, svc, c1); got.RevertedBy != "" {
		t.Fatalf("original should be revertible again, got reverted_by %q", got.RevertedBy)
	}
	if _, err := svc.Revert(bg, ActorUser, rev.ChangeID, false); errCode(err) != "already_reverted" {
		t.Fatalf("revert of a reverted revert: %v", err)
	}
}

// Path 3: later changes on the same target need cascade.
func TestRevertConflictWithoutCascade(t *testing.T) {
	svc, _ := newUITest(t)
	c1 := mustTheme(t, svc, ThemePatch{Radius: intp(16)}).ChangeID
	mustTheme(t, svc, ThemePatch{Radius: intp(20)})
	mustTheme(t, svc, ThemePatch{Scheme: strp("dusk")})

	_, err := svc.Revert(bg, ActorUser, c1, false)
	if errCode(err) != "revert_conflict" {
		t.Fatalf("err = %v", err)
	}
	hint := fixHint(err)
	if !strings.Contains(hint, "2 later changes") || !strings.Contains(hint, "配色改为暮紫") || !strings.Contains(hint, "cascade=true") {
		t.Fatalf("hint = %q", hint)
	}
	if th, _ := svc.Theme(bg); th.Params.Radius != 20 || th.Params.Scheme != "dusk" {
		t.Fatalf("a refused revert changed the theme: %+v", th.Params)
	}
	list, _ := svc.Changes(bg, ChangeQuery{})
	if len(list) != 3 {
		t.Fatalf("refused revert recorded something: %d", len(list))
	}
}

// Path 4: cascade writes the change's "before", undoing it and everything after.
func TestRevertWithCascade(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	c1 := mustTheme(t, svc, ThemePatch{Radius: intp(16)}).ChangeID
	c2 := mustTheme(t, svc, ThemePatch{Radius: intp(20)}).ChangeID
	// A change of another target in between is left alone.
	other := mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "remove", AppID: "a"}).ChangeID
	c3 := mustTheme(t, svc, ThemePatch{Scheme: strp("dusk")}).ChangeID

	r, err := svc.Revert(bg, ActorUser, c1, true)
	if err != nil {
		t.Fatal(err)
	}
	if th, _ := svc.Theme(bg); th.Params.Radius != 12 || th.Params.Scheme != "ink" {
		t.Fatalf("cascade should restore the state before c1: %+v", th.Params)
	}
	if !strings.Contains(r.Result.Summary, "含之后 2 项") {
		t.Fatalf("summary = %q", r.Result.Summary)
	}
	for _, id := range []string{c1, c2, c3} {
		if got := changeByID(t, svc, id); got.RevertedBy != r.ChangeID {
			t.Fatalf("change %s reverted_by = %q, want %s", id, got.RevertedBy, r.ChangeID)
		}
	}
	if got := changeByID(t, svc, other); got.RevertedBy != "" {
		t.Fatalf("an unrelated target was marked: %+v", got)
	}
	if l := mustLayout(t, svc, LayoutDesktopHorizontal); len(l.Hidden) != 1 {
		t.Fatalf("layout changed by a theme revert: %+v", l)
	}
}

func TestRevertCascadeKeepsEarlierRevertMarks(t *testing.T) {
	svc, _ := newUITest(t)
	c1 := mustTheme(t, svc, ThemePatch{Radius: intp(16)}).ChangeID
	c2 := mustTheme(t, svc, ThemePatch{Gap: intp(16)}).ChangeID
	r2, err := svc.Revert(bg, ActorUser, c2, false)
	if err != nil {
		t.Fatal(err)
	}
	// c1 now has two later changes (c2 and its revert); one is already reverted.
	r1, err := svc.Revert(bg, ActorUser, c1, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := changeByID(t, svc, c2); got.RevertedBy != r2.ChangeID {
		t.Fatalf("c2 mark was overwritten: %+v", got)
	}
	if got := changeByID(t, svc, r2.ChangeID); got.RevertedBy != r1.ChangeID {
		t.Fatalf("r2 should be marked by the cascade: %+v", got)
	}
	if th, _ := svc.Theme(bg); th.Params.Radius != 12 || th.Params.Gap != 12 {
		t.Fatalf("params = %+v", th.Params)
	}
}

func TestRevertUnknownChange(t *testing.T) {
	svc, _ := newUITest(t)
	if _, err := svc.Revert(bg, ActorUser, "chg_nothere00", false); errCode(err) != "change_not_found" {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Revert(bg, "nobody", "chg_x", false); errCode(err) != "invalid_actor" {
		t.Fatalf("actor: %v", err)
	}
}

func TestRevertLayoutRestoresItemsHiddenAndBumpsVersion(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal
	before := mustLayout(t, svc, h)
	c := mustOp(t, svc, h, LayoutOp{Op: "remove", AppID: "b"}).ChangeID
	if got := mustLayout(t, svc, h); got.Version != 1 || len(got.Hidden) != 1 {
		t.Fatalf("after op = %+v", got)
	}
	r, err := svc.Revert(bg, ActorUser, c, false)
	if err != nil {
		t.Fatal(err)
	}
	got := mustLayout(t, svc, h)
	if !sameStrings(keys(got.Items), keys(before.Items)) || len(got.Hidden) != 0 || got.Version != 2 {
		t.Fatalf("after revert = %+v", got)
	}
	if r.Result.Target != "layout:desktop-horizontal" || r.Result.Kind != "layout" {
		t.Fatalf("revert change = %+v", r.Result)
	}
	// Redo puts the app back into hidden.
	if _, err := svc.Revert(bg, ActorUser, r.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	if got := mustLayout(t, svc, h); !sameStrings(got.Hidden, []string{"b"}) || got.Version != 3 {
		t.Fatalf("after redo = %+v", got)
	}
}

// The first write of a layout that was only generated records the generated
// content as "before", so reverting it keeps the layout stable.
func TestRevertFirstLayoutWrite(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	v := LayoutDesktopVertical
	c := mustOp(t, svc, v, LayoutOp{Op: "resize", Key: "app:a", Size: uikit.SizeL}).ChangeID
	if _, err := svc.Revert(bg, ActorUser, c, false); err != nil {
		t.Fatal(err)
	}
	got := mustLayout(t, svc, v)
	if sizeOf(got.Items, "app:a") != uikit.SizeIcon || !sameStrings(keys(got.Items), []string{"app:a", "app:b", "app:c"}) {
		t.Fatalf("after revert = %+v", got.Items)
	}
}

func TestRevertPaletteCreateAndDelete(t *testing.T) {
	svc, _ := newUITest(t)
	up, err := svc.UpsertPalette(bg, ActorUser, goodPalette("mine"), false)
	if err != nil {
		t.Fatal(err)
	}
	// Reverting a creation deletes the palette.
	rev, err := svc.Revert(bg, ActorUser, up.ChangeID, false)
	if err != nil {
		t.Fatal(err)
	}
	if th, _ := svc.Theme(bg); len(th.Palettes) != 7 {
		t.Fatalf("palette not removed: %d", len(th.Palettes))
	}
	// Reverting the revert creates it again, with the same definition.
	if _, err := svc.Revert(bg, ActorUser, rev.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	th, _ := svc.Theme(bg)
	if len(th.Palettes) != 8 || th.Palettes[7].ID != "mine" || th.Palettes[7].Name != "测试色" {
		t.Fatalf("palette not restored: %+v", th.Palettes)
	}
	// Reverting a deletion brings the palette back.
	del, err := svc.RemovePalette(bg, ActorUser, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Revert(bg, ActorUser, del.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	if th, _ := svc.Theme(bg); len(th.Palettes) != 8 {
		t.Fatalf("deleted palette not restored: %d", len(th.Palettes))
	}
	// A palette the theme now uses cannot be un-created.
	mustTheme(t, svc, ThemePatch{Scheme: strp("mine")})
	if _, err := svc.Revert(bg, ActorUser, up.ChangeID, true); errCode(err) != "palette_in_use" {
		t.Fatalf("revert of in-use palette creation: %v", err)
	}
}

func TestRevertThemeToAMissingPalette(t *testing.T) {
	svc, _ := newUITest(t)
	if _, err := svc.UpsertPalette(bg, ActorUser, goodPalette("mine"), false); err != nil {
		t.Fatal(err)
	}
	mustTheme(t, svc, ThemePatch{Scheme: strp("mine")})
	c2 := mustTheme(t, svc, ThemePatch{Scheme: strp("ink")}).ChangeID
	if _, err := svc.RemovePalette(bg, ActorUser, "mine"); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Revert(bg, ActorUser, c2, false)
	if errCode(err) != "palette_not_found" || !strings.Contains(fixHint(err), "revert that palette removal first") {
		t.Fatalf("err = %v / %q", err, fixHint(err))
	}
	if th, _ := svc.Theme(bg); th.Params.Scheme != "ink" {
		t.Fatalf("failed revert changed the theme: %+v", th.Params)
	}
}

func TestRevertAppearance(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	r, err := svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Name: strp("Alpha 2"), Icon: &IconPatch{Src: strp("https://x.test/a.png")}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Revert(bg, ActorUser, r.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	apps, _ := svc.HomeApps(bg)
	if apps[0].Name != "Alpha" || apps[0].Icon.Type != "glyph" || apps[0].Icon.Src != "" {
		t.Fatalf("after revert = %+v", apps[0])
	}
	// Reverting after the app is gone says so instead of failing obscurely.
	r2, err := svc.SetAppearance(bg, ActorUser, "b", AppearancePatch{Name: strp("Bravo 2")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SoftDeleteApp(bg, "b", 99); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Revert(bg, ActorUser, r2.ChangeID, false); errCode(err) != "app_not_found" {
		t.Fatalf("revert on a deleted app: %v", err)
	}
}

func TestChangeLogKeepsTheLast500(t *testing.T) {
	svc, _ := newUITest(t)
	var first string
	for i := 0; i < 503; i++ {
		radius := 16 // alternates 16, 8, 16, … so every write is a real change
		if i%2 == 1 {
			radius = 8
		}
		id := mustTheme(t, svc, ThemePatch{Radius: intp(radius)}).ChangeID
		if i == 0 {
			first = id
		}
	}
	all, err := svc.Changes(bg, ChangeQuery{Limit: 1000})
	if err != nil || len(all) != 500 {
		t.Fatalf("kept %d, %v", len(all), err)
	}
	for _, c := range all {
		if c.ID == first {
			t.Fatal("the oldest change should have been trimmed")
		}
	}
}
