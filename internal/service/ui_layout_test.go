package service

import (
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

func TestLayoutStartsEmptyAndAppendsNewApps(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)

	l := mustLayout(t, svc, LayoutDesktopHorizontal)
	if l.Version != 0 || l.Device != "desktop" || l.Flow != "horizontal" || l.Grid != (uikit.Grid{Cols: 12, BandRows: 6}) {
		t.Fatalf("layout meta = %+v", l)
	}
	if !sameStrings(keys(l.Items), []string{"app:a", "app:b"}) || sizeOf(l.Items, "app:a") != uikit.SizeIcon {
		t.Fatalf("items = %+v", l.Items)
	}
	if len(l.Placements) != 2 || l.Hidden == nil || len(l.Hidden) != 0 {
		t.Fatalf("placements / hidden = %+v / %#v", l.Placements, l.Hidden)
	}

	// A newly published app lands at the end; a deleted one disappears.
	seedApp(t, st, "c", "Charlie", 3)
	if err := st.SoftDeleteApp(bg, "a", 9); err != nil {
		t.Fatal(err)
	}
	l = mustLayout(t, svc, LayoutDesktopHorizontal)
	if !sameStrings(keys(l.Items), []string{"app:b", "app:c"}) {
		t.Fatalf("items = %v", keys(l.Items))
	}
}

func TestLayoutUnknownID(t *testing.T) {
	svc, _ := newUITest(t)
	if _, err := svc.Layout(bg, "nope"); errCode(err) != "layout_not_found" {
		t.Fatalf("err = %v", err)
	}
}

func TestEffectiveLayoutAppendsAfterSavedItems(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "a", "Alpha", 1)
	seedApp(t, st, "b", "Bravo", 2)
	if _, err := svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{
		Items: []uikit.Item{appItem("b", uikit.SizeM)}, Hidden: []string{"a"},
	}); err != nil {
		t.Fatal(err)
	}
	seedApp(t, st, "c", "Charlie", 3)
	l := mustLayout(t, svc, LayoutDesktopHorizontal)
	if !sameStrings(keys(l.Items), []string{"app:b", "app:c"}) || !sameStrings(l.Hidden, []string{"a"}) {
		t.Fatalf("items = %v hidden = %v", keys(l.Items), l.Hidden)
	}
	if sizeOf(l.Items, "app:b") != uikit.SizeM || sizeOf(l.Items, "app:c") != uikit.SizeIcon {
		t.Fatalf("sizes wrong: %+v", l.Items)
	}
}

func TestGeneratedLayoutsCopyDesktopHorizontal(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	if _, err := svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{
		Items:  []uikit.Item{appItem("b", uikit.SizeXL), appItem("a", uikit.SizeIcon)},
		Hidden: []string{"c"},
	}); err != nil {
		t.Fatal(err)
	}
	v := mustLayout(t, svc, LayoutDesktopVertical)
	if v.Version != 0 || !sameStrings(keys(v.Items), []string{"app:b", "app:a"}) || sizeOf(v.Items, "app:b") != uikit.SizeXL || !sameStrings(v.Hidden, []string{"c"}) {
		t.Fatalf("vertical = %+v", v)
	}
	p := mustLayout(t, svc, LayoutPhoneVertical)
	if !sameStrings(keys(p.Items), []string{"app:b", "app:a"}) || sizeOf(p.Items, "app:b") != uikit.SizeL {
		t.Fatalf("phone should copy horizontal with xl→l: %+v", p.Items)
	}
	if p.Grid.Cols != 4 || p.Device != "phone" {
		t.Fatalf("phone meta = %+v", p)
	}
	// Generating never writes a change.
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 1 {
		t.Fatalf("only the explicit save should be recorded, got %d changes", len(ch))
	}
}

func TestPhoneCopiesTheVerticalDesktopWhenFlowIsVertical(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "place", AppID: "a", Index: intp(2)}) // horizontal: b c a
	mustOp(t, svc, LayoutDesktopVertical, LayoutOp{Op: "place", AppID: "c", Index: intp(0)})   // vertical (copied from horizontal, then edited): c b a
	mustTheme(t, svc, ThemePatch{Flow: strp("vertical")})
	p := mustLayout(t, svc, LayoutPhoneVertical)
	if !sameStrings(keys(p.Items), []string{"app:c", "app:b", "app:a"}) {
		t.Fatalf("phone = %v", keys(p.Items))
	}
}

func TestSaveLayoutVersioning(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	items := []uikit.Item{appItem("c", uikit.SizeIcon), appItem("a", uikit.SizeS), appItem("b", uikit.SizeIcon)}

	r, err := svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{BaseVersion: 0, Items: items})
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "applied" || r.ChangeID == "" || r.Result.Version != 1 {
		t.Fatalf("first save = %+v", r)
	}
	if got := mustLayout(t, svc, LayoutDesktopHorizontal); got.Version != 1 || !sameStrings(keys(got.Items), []string{"app:c", "app:a", "app:b"}) {
		t.Fatalf("stored = %+v", got)
	}

	_, err = svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{BaseVersion: 0, Items: items[:2]})
	if errCode(err) != "layout_conflict" || !strings.Contains(fixHint(err), "GET the layout again") {
		t.Fatalf("stale save: %v", err)
	}

	r, err = svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{
		BaseVersion: 1, Items: []uikit.Item{appItem("a", uikit.SizeS), appItem("c", uikit.SizeIcon)}, Hidden: []string{"b"},
	})
	if err != nil || r.Result.Version != 2 {
		t.Fatalf("second save = %+v, %v", r, err)
	}
	if !strings.Contains(r.Result.Hidden[0], "b") {
		t.Fatalf("hidden = %v", r.Result.Hidden)
	}
}

func TestSaveLayoutSameContentIsNotAChange(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	cur := mustLayout(t, svc, LayoutDesktopHorizontal)
	r, err := svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{BaseVersion: 0, Items: cur.Items, Hidden: cur.Hidden})
	if err != nil {
		t.Fatal(err)
	}
	if r.ChangeID != "" || r.Result.Version != 0 || len(r.Warnings) == 0 {
		t.Fatalf("unchanged save = %+v", r)
	}
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 0 {
		t.Fatalf("got %d changes", len(ch))
	}
}

func TestSaveLayoutValidation(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	spacer := uikit.Item{Key: "spacer:abcd1234", Kind: uikit.KindSpacer, Size: uikit.SizeS}
	tests := []struct {
		name  string
		items []uikit.Item
		want  string
	}{
		{"bad size", []uikit.Item{appItem("a", "huge")}, "invalid_size"},
		{"duplicate key", []uikit.Item{appItem("a", uikit.SizeIcon), appItem("a", uikit.SizeS)}, "invalid_layout"},
		{"unknown app", []uikit.Item{appItem("zzz", uikit.SizeIcon)}, "app_not_found"},
		{"key mismatch", []uikit.Item{{Key: "app:b", Kind: uikit.KindApp, AppID: "a", Size: uikit.SizeIcon}}, "invalid_layout"},
		{"bad kind", []uikit.Item{{Key: "x:1", Kind: "widget", Size: uikit.SizeIcon}}, "invalid_layout"},
		{"spacer too big", []uikit.Item{{Key: "spacer:abcd1234", Kind: uikit.KindSpacer, Size: uikit.SizeM}}, "invalid_size"},
		{"spacer bad key", []uikit.Item{{Key: "spacer:", Kind: uikit.KindSpacer, Size: uikit.SizeS}}, "invalid_layout"},
		{"ok with spacer", []uikit.Item{appItem("a", uikit.SizeM), spacer}, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.SaveLayout(bg, ActorUser, LayoutDesktopVertical, SaveLayoutReq{Items: tc.items})
			if tc.want == "" {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			if got := errCode(err); got != tc.want {
				t.Fatalf("err = %v, want code %s", err, tc.want)
			}
		})
	}
	// Nothing invalid was stored: only the one valid save is on record.
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 1 {
		t.Fatalf("changes = %d", len(ch))
	}
}

func TestSaveLayoutPhoneDowngradesXL(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	r, err := svc.SaveLayout(bg, ActorUser, LayoutPhoneVertical, SaveLayoutReq{Items: []uikit.Item{appItem("a", uikit.SizeXL)}})
	if err != nil {
		t.Fatal(err)
	}
	if sizeOf(r.Result.Items, "app:a") != uikit.SizeL || len(r.Warnings) == 0 {
		t.Fatalf("result = %+v", r)
	}
	if got := mustLayout(t, svc, LayoutPhoneVertical); sizeOf(got.Items, "app:a") != uikit.SizeL {
		t.Fatalf("stored size = %s", sizeOf(got.Items, "app:a"))
	}
}

func TestInvalidActorIsRejected(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	for _, a := range []Actor{"", "root", "agent:", "agent:Bad Name", "agent:" + Actor(strings.Repeat("x", 33))} {
		_, err := svc.LayoutOp(bg, a, LayoutDesktopHorizontal, LayoutOp{Op: "arrange", Mode: "by_name"}, false)
		if errCode(err) != "invalid_actor" {
			t.Fatalf("actor %q: %v", a, err)
		}
	}
	if _, err := svc.LayoutOp(bg, AgentActor("open-claw_1.x"), LayoutDesktopHorizontal, LayoutOp{Op: "arrange", Mode: "by_name"}, false); err != nil {
		t.Fatal(err)
	}
}

func TestOpPlace(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal

	// Existing app, moved to the front with a new size.
	r := mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "c", Index: intp(0), Size: uikit.SizeM})
	if !sameStrings(keys(r.Result.Items), []string{"app:c", "app:a", "app:b"}) || sizeOf(r.Result.Items, "app:c") != uikit.SizeM {
		t.Fatalf("index place = %v", keys(r.Result.Items))
	}
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0], "m 尺寸") {
		t.Fatalf("warnings = %v", r.Warnings)
	}
	if !strings.Contains(mustChangeSummary(t, svc, r.ChangeID), "把 Charlie 改为 m") {
		t.Fatalf("summary = %q", mustChangeSummary(t, svc, r.ChangeID))
	}

	// Without a size the existing size is kept.
	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "c", After: "b"})
	if !sameStrings(keys(r.Result.Items), []string{"app:a", "app:b", "app:c"}) || sizeOf(r.Result.Items, "app:c") != uikit.SizeM {
		t.Fatalf("after place = %+v", r.Result.Items)
	}

	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "b", Before: "app:a"})
	if !sameStrings(keys(r.Result.Items), []string{"app:b", "app:a", "app:c"}) {
		t.Fatalf("before place = %v", keys(r.Result.Items))
	}

	// Priority: index beats before.
	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "a", Index: intp(2), Before: "b"})
	if !sameStrings(keys(r.Result.Items), []string{"app:b", "app:c", "app:a"}) {
		t.Fatalf("index should win over before: %v", keys(r.Result.Items))
	}
	// Priority: before beats at.
	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "a", Before: "b", At: &[2]int{11, 5}})
	if !sameStrings(keys(r.Result.Items), []string{"app:a", "app:b", "app:c"}) {
		t.Fatalf("before should win over at: %v", keys(r.Result.Items))
	}
	// An out-of-range index appends.
	r = mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "a", Index: intp(99)})
	if !sameStrings(keys(r.Result.Items), []string{"app:b", "app:c", "app:a"}) {
		t.Fatalf("big index = %v", keys(r.Result.Items))
	}
}

func TestOpPlaceAtUsesInsertIndexAt(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	v := LayoutDesktopVertical
	if _, err := svc.SaveLayout(bg, ActorUser, v, SaveLayoutReq{
		Items: []uikit.Item{appItem("a", uikit.SizeM), appItem("b", uikit.SizeIcon)}, Hidden: []string{"c"},
	}); err != nil {
		t.Fatal(err)
	}
	// Placing c at explicit grid coordinates via at=[x,y] pins c at (x, y)
	// and shifts any collided neighbor without reordering items unless needed.
	tests := []struct {
		at    [2]int
		wantX int
		wantY int
	}{
		{[2]int{4, 0}, 4, 0},
		{[2]int{10, 3}, 10, 3},
		{[2]int{0, 1}, 0, 1},
	}
	for _, tc := range tests {
		at := tc.at
		r, err := svc.LayoutOp(bg, ActorUser, v, LayoutOp{Op: "place", AppID: "c", At: &at}, true)
		if err != nil {
			t.Fatal(err)
		}
		var gotC *uikit.Placement
		for i := range r.Result.Placements {
			if r.Result.Placements[i].Key == "app:c" {
				gotC = &r.Result.Placements[i]
				break
			}
		}
		if gotC == nil || gotC.X != tc.wantX || gotC.Y != tc.wantY {
			t.Fatalf("at %v → placement %+v, want (%d,%d)", tc.at, gotC, tc.wantX, tc.wantY)
		}
	}
}

func TestOpPlaceErrors(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal
	tests := []struct {
		name string
		op   LayoutOp
		want string
	}{
		{"no app id", LayoutOp{Op: "place"}, "invalid_layout_op"},
		{"unknown app", LayoutOp{Op: "place", AppID: "zzz"}, "app_not_found"},
		{"bad size", LayoutOp{Op: "place", AppID: "a", Size: "xxl"}, "invalid_size"},
		{"negative index", LayoutOp{Op: "place", AppID: "a", Index: intp(-1)}, "invalid_position"},
		{"relative to itself", LayoutOp{Op: "place", AppID: "a", Before: "a"}, "invalid_position"},
		{"unknown reference", LayoutOp{Op: "place", AppID: "a", After: "zzz"}, "layout_item_not_found"},
		{"negative at", LayoutOp{Op: "place", AppID: "a", At: &[2]int{-1, 0}}, "invalid_position"},
		{"unknown op", LayoutOp{Op: "explode"}, "invalid_layout_op"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.LayoutOp(bg, ActorUser, h, tc.op, false); errCode(err) != tc.want {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
		})
	}
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 0 {
		t.Fatalf("failed ops must not be recorded, got %d", len(ch))
	}
}

func TestOpResize(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal
	r := mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:b", Size: uikit.SizeL})
	if sizeOf(r.Result.Items, "app:b") != uikit.SizeL || len(r.Warnings) == 0 {
		t.Fatalf("resize = %+v", r)
	}
	// A bare app id is accepted as the key.
	r = mustOp(t, svc, h, LayoutOp{Op: "resize", AppID: "a", Size: uikit.SizeS})
	if sizeOf(r.Result.Items, "app:a") != uikit.SizeS {
		t.Fatalf("resize by app id = %+v", r.Result.Items)
	}
	// icon gets no placeholder warning.
	r = mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:b", Size: uikit.SizeIcon})
	if len(r.Warnings) != 0 {
		t.Fatalf("warnings = %v", r.Warnings)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "resize", Key: "app:zzz", Size: uikit.SizeS}, false); errCode(err) != "layout_item_not_found" {
		t.Fatalf("unknown key: %v", err)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "resize", Key: "app:a", Size: "big"}, false); errCode(err) != "invalid_size" {
		t.Fatalf("bad size: %v", err)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "resize"}, false); errCode(err) != "invalid_layout_op" {
		t.Fatalf("no key: %v", err)
	}
}

func TestOpRemoveAndRestore(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal

	r := mustOp(t, svc, h, LayoutOp{Op: "remove", AppID: "b"})
	if !sameStrings(keys(r.Result.Items), []string{"app:a", "app:c"}) || !sameStrings(r.Result.Hidden, []string{"b"}) {
		t.Fatalf("remove = %+v", r.Result)
	}
	if !strings.Contains(mustChangeSummary(t, svc, r.ChangeID), "移除 Bravo") {
		t.Fatalf("summary = %q", mustChangeSummary(t, svc, r.ChangeID))
	}
	// Still hidden after a re-read: removal is soft, the app is not re-appended.
	if l := mustLayout(t, svc, h); !sameStrings(l.Hidden, []string{"b"}) || len(l.Items) != 2 {
		t.Fatalf("re-read = %+v", l)
	}
	// Removing again is not an error and records nothing.
	r = mustOp(t, svc, h, LayoutOp{Op: "remove", Key: "app:b"})
	if r.ChangeID != "" || len(r.Warnings) == 0 {
		t.Fatalf("second remove = %+v", r)
	}

	r = mustOp(t, svc, h, LayoutOp{Op: "restore", AppID: "b", Index: intp(0)})
	if !sameStrings(keys(r.Result.Items), []string{"app:b", "app:a", "app:c"}) || len(r.Result.Hidden) != 0 || sizeOf(r.Result.Items, "app:b") != uikit.SizeIcon {
		t.Fatalf("restore = %+v", r.Result)
	}
	// Restoring a visible app changes nothing.
	r = mustOp(t, svc, h, LayoutOp{Op: "restore", AppID: "b"})
	if r.ChangeID != "" {
		t.Fatalf("restore of a visible app = %+v", r)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "restore", AppID: "zzz"}, false); errCode(err) != "app_not_found" {
		t.Fatalf("restore unknown: %v", err)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "remove", Key: "spacer:nothere1"}, false); errCode(err) != "layout_item_not_found" {
		t.Fatalf("remove unknown: %v", err)
	}
}

func TestOpRemoveAndResizeCompactPinnedHorizontal(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal

	// Pin a(m) at (0,0), b(m) at (4,0), c(icon) at (0,4) via explicit place --at.
	mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "a", Size: uikit.SizeM, At: &[2]int{0, 0}})
	mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "b", Size: uikit.SizeM, At: &[2]int{4, 0}})
	mustOp(t, svc, h, LayoutOp{Op: "place", AppID: "c", Size: uikit.SizeIcon, At: &[2]int{0, 4}})

	// Shrinking a pulls b left to x=1 while preserving c's blank rows.
	r := mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:a", Size: uikit.SizeIcon})
	var bItem, cItem uikit.Item
	for _, it := range r.Result.Items {
		if it.Key == "app:b" {
			bItem = it
		}
		if it.Key == "app:c" {
			cItem = it
		}
	}
	if bItem.X == nil || *bItem.X != 1 || *bItem.Y != 0 || cItem.Y == nil || *cItem.Y != 4 {
		t.Fatalf("after shrink = %+v", r.Result.Items)
	}

	// Removing a pulls b to x=0 while preserving c on row 4.
	r = mustOp(t, svc, h, LayoutOp{Op: "remove", Key: "app:a"})
	if len(r.Result.Items) != 2 || *r.Result.Items[0].X != 0 || *r.Result.Items[0].Y != 0 || *r.Result.Items[1].Y != 4 {
		t.Fatalf("after remove = %+v", r.Result.Items)
	}
}

func TestOpSpacers(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal

	r := mustOp(t, svc, h, LayoutOp{Op: "add_spacer", Size: uikit.SizeS, Index: intp(1)})
	if len(r.Result.Items) != 4 || r.Result.Items[1].Kind != uikit.KindSpacer || r.Result.Items[1].Size != uikit.SizeS {
		t.Fatalf("add_spacer = %+v", r.Result.Items)
	}
	key := r.Result.Items[1].Key
	if !strings.HasPrefix(key, "spacer:") {
		t.Fatalf("spacer key = %q", key)
	}
	for _, bad := range []uikit.Size{uikit.SizeM, "", "nope"} {
		if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "add_spacer", Size: bad}, false); errCode(err) != "invalid_size" {
			t.Fatalf("spacer size %q: %v", bad, err)
		}
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "resize", Key: key, Size: uikit.SizeL}, false); errCode(err) != "invalid_size" {
		t.Fatalf("spacer resize: %v", err)
	}
	r = mustOp(t, svc, h, LayoutOp{Op: "resize", Key: key, Size: uikit.SizeIcon})
	if sizeOf(r.Result.Items, key) != uikit.SizeIcon {
		t.Fatalf("spacer resize = %+v", r.Result.Items)
	}
	// Removing a spacer deletes it; it does not go into hidden.
	r = mustOp(t, svc, h, LayoutOp{Op: "remove", Key: key})
	if len(r.Result.Items) != 3 || len(r.Result.Hidden) != 0 {
		t.Fatalf("remove spacer = %+v", r.Result)
	}
}

func TestOpArrange(t *testing.T) {
	svc, st := newUITest(t)
	seedApp(t, st, "z1", "Zeta", 1)
	seedApp(t, st, "a1", "alpha", 2)
	seedApp(t, st, "m1", "Mid", 3)
	h := LayoutDesktopHorizontal
	mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:m1", Size: uikit.SizeM})
	mustOp(t, svc, h, LayoutOp{Op: "add_spacer", Size: uikit.SizeIcon, Index: intp(0)})

	r := mustOp(t, svc, h, LayoutOp{Op: "arrange", Mode: "widgets_first"})
	got := keys(r.Result.Items)
	// The m block moves to the front; the rest keep their order (spacer, z1, a1).
	if got[0] != "app:m1" || !strings.HasPrefix(got[1], "spacer:") || got[2] != "app:z1" || got[3] != "app:a1" {
		t.Fatalf("widgets_first = %v", got)
	}

	r = mustOp(t, svc, h, LayoutOp{Op: "arrange", Mode: "by_name"})
	got = keys(r.Result.Items)
	// widget first, icons by name (alpha < zeta, compared case-insensitively), spacer last.
	if got[0] != "app:m1" || got[1] != "app:a1" || got[2] != "app:z1" || !strings.HasPrefix(got[3], "spacer:") {
		t.Fatalf("by_name = %v", got)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "arrange", Mode: "random"}, false); errCode(err) != "invalid_arrange_mode" {
		t.Fatalf("bad mode: %v", err)
	}
}

func TestOpCopyFrom(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "resize", Key: "app:a", Size: uikit.SizeXL})
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "remove", Key: "app:c"})
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "place", AppID: "b", Index: intp(0)})

	// Make the phone layout diverge first, then overwrite it.
	mustOp(t, svc, LayoutPhoneVertical, LayoutOp{Op: "remove", Key: "app:a"})
	r := mustOp(t, svc, LayoutPhoneVertical, LayoutOp{Op: "copy_from", From: LayoutDesktopHorizontal})
	if !sameStrings(keys(r.Result.Items), []string{"app:b", "app:a"}) || sizeOf(r.Result.Items, "app:a") != uikit.SizeL {
		t.Fatalf("copy to phone = %+v", r.Result.Items)
	}
	if !sameStrings(r.Result.Hidden, []string{"c"}) {
		t.Fatalf("hidden should be copied too: %v", r.Result.Hidden)
	}
	if len(r.Warnings) == 0 {
		t.Fatalf("xl→l should warn")
	}
	// Source is untouched.
	if h := mustLayout(t, svc, LayoutDesktopHorizontal); sizeOf(h.Items, "app:a") != uikit.SizeXL {
		t.Fatalf("source changed: %+v", h.Items)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, LayoutPhoneVertical, LayoutOp{Op: "copy_from", From: LayoutPhoneVertical}, false); errCode(err) != "invalid_layout_op" {
		t.Fatalf("self copy: %v", err)
	}
	if _, err := svc.LayoutOp(bg, ActorUser, LayoutPhoneVertical, LayoutOp{Op: "copy_from", From: "nope"}, false); errCode(err) != "layout_not_found" {
		t.Fatalf("unknown source: %v", err)
	}
}

// TestOpCopyFromAlreadyMirrors (D4): copying a source onto a layout that was
// never written finds nothing to do, because such a layout still mirrors its
// source. The warning says so instead of a bare "nothing changed".
func TestOpCopyFromAlreadyMirrors(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "resize", Key: "app:b", Size: uikit.SizeM})

	// desktop-vertical was never saved: it already shows horizontal's order and sizes.
	r := mustOp(t, svc, LayoutDesktopVertical, LayoutOp{Op: "copy_from", From: LayoutDesktopHorizontal})
	if r.ChangeID != "" || r.Status != StatusApplied || r.Result.Version != 0 {
		t.Fatalf("a mirrored target must not record a change or bump the version: %+v", r)
	}
	if len(r.Warnings) != 1 || r.Warnings[0] != copyNoChangeWarning {
		t.Fatalf("warnings = %q, want the copy_from wording", r.Warnings)
	}
	if !sameStrings(keys(r.Result.Items), []string{"app:a", "app:b", "app:c"}) || sizeOf(r.Result.Items, "app:b") != uikit.SizeM {
		t.Fatalf("the mirrored layout must keep following its source: %+v", r.Result.Items)
	}
	if changes, _ := svc.Changes(bg, ChangeQuery{}); len(changes) != 1 {
		t.Fatalf("only the resize may be recorded, got %+v", changes)
	}
	// The same answer on a dry run.
	r, err := svc.LayoutOp(bg, ActorUser, LayoutDesktopVertical, LayoutOp{Op: "copy_from", From: LayoutDesktopHorizontal}, true)
	if err != nil || r.Status != StatusDryRun || len(r.Warnings) != 1 || r.Warnings[0] != copyNoChangeWarning {
		t.Fatalf("dry run = %+v err = %v", r, err)
	}

	// Once the layouts differ the copy applies, with no such warning.
	mustOp(t, svc, LayoutDesktopVertical, LayoutOp{Op: "remove", Key: "app:c"})
	r = mustOp(t, svc, LayoutDesktopVertical, LayoutOp{Op: "copy_from", From: LayoutDesktopHorizontal})
	if r.ChangeID == "" || len(r.Warnings) != 0 || !sameStrings(keys(r.Result.Items), []string{"app:a", "app:b", "app:c"}) {
		t.Fatalf("a real copy = %+v", r)
	}

	// Other no-change edits keep the generic wording (after their own hints).
	r = mustOp(t, svc, LayoutDesktopHorizontal, LayoutOp{Op: "resize", Key: "app:b", Size: uikit.SizeM})
	if len(r.Warnings) == 0 || r.Warnings[len(r.Warnings)-1] != noChangeWarning {
		t.Fatalf("a plain no-change resize must keep the generic warning: %q", r.Warnings)
	}
	for _, w := range r.Warnings {
		if w == copyNoChangeWarning {
			t.Fatalf("the copy_from wording must not leak into other edits: %q", r.Warnings)
		}
	}
}

func TestLayoutDryRunWritesNothing(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h := LayoutDesktopHorizontal
	r, err := svc.LayoutOp(bg, AgentActor("bot"), h, LayoutOp{Op: "place", AppID: "c", Index: intp(0), Size: uikit.SizeL}, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "dry_run" || r.ChangeID != "" || r.Result.Version != 1 || r.Result.Items[0].Key != "app:c" || r.Result.Items[0].Size != uikit.SizeL {
		t.Fatalf("dry run = %+v", r)
	}
	l := mustLayout(t, svc, h)
	if l.Version != 0 || l.Items[0].Key != "app:a" || sizeOf(l.Items, "app:c") != uikit.SizeIcon {
		t.Fatalf("dry run changed the layout: %+v", l)
	}
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 0 {
		t.Fatalf("dry run recorded %d changes", len(ch))
	}
	// Validation still runs.
	if _, err := svc.LayoutOp(bg, ActorUser, h, LayoutOp{Op: "place", AppID: "zzz"}, true); errCode(err) != "app_not_found" {
		t.Fatalf("dry run validation: %v", err)
	}
}

func TestLayoutWriteRecordsActorAndSnapshots(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	r, err := svc.LayoutOp(bg, AgentActor("openclaw"), LayoutDesktopHorizontal, LayoutOp{Op: "remove", AppID: "a"}, false)
	if err != nil {
		t.Fatal(err)
	}
	row, err := st.Reads().GetChange(bg, r.ChangeID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Actor != "agent:openclaw" || row.Kind != "layout" || row.Target != "layout:desktop-horizontal" {
		t.Fatalf("change = %+v", row)
	}
	if row.Before == nil || row.After == nil || !strings.Contains(*row.Before, `"app:a"`) || strings.Contains(*row.After, `"app:a"`) {
		t.Fatalf("snapshots: before=%v after=%v", row.Before, row.After)
	}
	if !strings.Contains(*row.After, `"hidden":["a"]`) {
		t.Fatalf("after = %s", *row.After)
	}
}

func TestLayoutSaveSummaryDescribesTheDiff(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	r, err := svc.SaveLayout(bg, ActorUser, LayoutDesktopHorizontal, SaveLayoutReq{
		Items: []uikit.Item{appItem("a", uikit.SizeM), appItem("b", uikit.SizeIcon)}, Hidden: []string{"c"},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := mustChangeSummary(t, svc, r.ChangeID)
	if !strings.Contains(s, "移除 Charlie") || !strings.Contains(s, "把 Alpha 改为 m") {
		t.Fatalf("summary = %q", s)
	}
}

func mustChangeSummary(t *testing.T, svc *UIService, id string) string {
	t.Helper()
	list, err := svc.Changes(bg, ChangeQuery{Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.ID == id {
			return c.Summary
		}
	}
	t.Fatalf("change %s not found", id)
	return ""
}
