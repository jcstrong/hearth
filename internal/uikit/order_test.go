package uikit

import (
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

func keysOf(items []Item) string {
	ks := make([]string, len(items))
	for i, it := range items {
		ks[i] = strings.TrimPrefix(it.Key, "app:")
	}
	return strings.Join(ks, ",")
}

func icons(ids ...string) []Item {
	var out []Item
	for _, id := range ids {
		out = append(out, app(id, SizeIcon))
	}
	return out
}

func TestMove(t *testing.T) {
	tests := []struct {
		name string
		key  string
		to   int
		want string
	}{
		{"forward", "app:a", 2, "b,c,a,d"},
		{"to the front", "app:d", 0, "d,a,b,c"},
		{"past the end clamps", "app:b", 99, "a,c,d,b"},
		{"negative clamps to the front", "app:b", -5, "b,a,c,d"},
		{"to its own place", "app:a", 0, "a,b,c,d"},
		{"unknown key", "app:zzz", 1, "a,b,c,d"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := icons("a", "b", "c", "d")
			orig := clone(in)
			if got := keysOf(Move(in, tt.key, tt.to)); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
			if !reflect.DeepEqual(in, orig) {
				t.Errorf("Move modified its input")
			}
		})
	}
}

func TestMoveFollowsInsertIndexAt(t *testing.T) {
	// Twelve columns, icons a b c d at x = 0 1 2 3. Dragging b onto cell (2, 0):
	// with b removed that cell holds d, so b lands in front of d.
	items := icons("a", "b", "c", "d")
	to := InsertIndexAt(items, GridDesktopVertical, false, "app:b", 2, 0)
	if got := keysOf(Move(items, "app:b", to)); got != "a,c,b,d" {
		t.Errorf("drop on d's cell: got %s, want a,c,b,d", got)
	}
	// Dragging a onto cell (1, 0): without a, that cell holds c.
	to = InsertIndexAt(items, GridDesktopVertical, false, "app:a", 1, 0)
	if got := keysOf(Move(items, "app:a", to)); got != "b,a,c,d" {
		t.Errorf("drop on c's cell: got %s, want b,a,c,d", got)
	}
}

func TestResize(t *testing.T) {
	in := icons("a", "b")
	orig := clone(in)
	out := Resize(in, "app:b", SizeL)
	if out[1].Size != SizeL || out[0].Size != SizeIcon {
		t.Errorf("got %+v", out)
	}
	if !reflect.DeepEqual(in, orig) {
		t.Errorf("Resize modified its input")
	}
	for name, got := range map[string][]Item{
		"invalid size": Resize(in, "app:b", Size("xxl")),
		"unknown key":  Resize(in, "app:nope", SizeXL),
	} {
		if !reflect.DeepEqual(got, in) {
			t.Errorf("%s: want unchanged, got %+v", name, got)
		}
	}
}

func TestRemove(t *testing.T) {
	in := icons("a", "b", "c")
	if got := keysOf(Remove(in, "app:b")); got != "a,c" {
		t.Errorf("got %s", got)
	}
	if got := keysOf(Remove(in, "app:zzz")); got != "a,b,c" {
		t.Errorf("unknown key: got %s", got)
	}
	if keysOf(in) != "a,b,c" {
		t.Errorf("Remove modified its input")
	}
}

func TestRestore(t *testing.T) {
	tests := []struct {
		name  string
		app   string
		index int
		want  string
	}{
		{"in the middle", "c", 1, "a,c,b"},
		{"at the front", "c", 0, "c,a,b"},
		{"index past the end appends", "c", 99, "a,b,c"},
		{"negative index appends", "c", -1, "a,b,c"},
		{"already present is a no-op", "a", 1, "a,b"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Restore(icons("a", "b"), tt.app, tt.index)
			if keysOf(got) != tt.want {
				t.Errorf("got %s, want %s", keysOf(got), tt.want)
			}
		})
	}
	got := Restore(nil, "c", 0)
	if len(got) != 1 || got[0] != (Item{Key: "app:c", Kind: KindApp, AppID: "c", Size: SizeIcon}) {
		t.Errorf("restored item should be an icon app item, got %+v", got)
	}
}

func TestAddSpacer(t *testing.T) {
	in := icons("a", "b")
	got := AddSpacer(in, "spacer:abcd1234", SizeS, 1)
	if len(got) != 3 || got[1] != (Item{Key: "spacer:abcd1234", Kind: KindSpacer, Size: SizeS}) {
		t.Errorf("got %+v", got)
	}
	if got := AddSpacer(in, "spacer:abcd1234", SizeIcon, 99); len(got) != 3 || got[2].Key != "spacer:abcd1234" {
		t.Errorf("out of range index should append, got %+v", got)
	}
	for name, bad := range map[string][]Item{
		"size m":        AddSpacer(in, "spacer:1", SizeM, 0),
		"size xl":       AddSpacer(in, "spacer:1", SizeXL, 0),
		"duplicate key": AddSpacer(AddSpacer(in, "spacer:1", SizeS, 0), "spacer:1", SizeS, 0),
	} {
		wantLen := 2
		if name == "duplicate key" {
			wantLen = 3
		}
		if len(bad) != wantLen {
			t.Errorf("%s: want %d items, got %d", name, wantLen, len(bad))
		}
	}
	if len(in) != 2 {
		t.Errorf("AddSpacer modified its input")
	}
}

func TestNewSpacerKey(t *testing.T) {
	re := regexp.MustCompile(`^spacer:[0-9a-f]{8}$`)
	seen := map[string]bool{}
	for i := 0; i < 50; i++ {
		k := NewSpacerKey()
		if !re.MatchString(k) {
			t.Fatalf("bad spacer key %q", k)
		}
		seen[k] = true
	}
	if len(seen) < 49 {
		t.Errorf("spacer keys collide: only %d unique of 50", len(seen))
	}
	if AppKey("immich") != "app:immich" {
		t.Errorf("AppKey = %q", AppKey("immich"))
	}
}

func TestArrangeWidgetsFirst(t *testing.T) {
	in := []Item{
		app("a", SizeIcon), app("b", SizeM), app("c", SizeIcon), app("d", SizeS), app("e", SizeXL),
		spacer("spacer:00000001", SizeIcon), spacer("spacer:00000002", SizeS),
	}
	got, err := Arrange(in, ArrangeWidgetsFirst, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "b,d,e,spacer:00000002,a,c,spacer:00000001"
	if keysOf(got) != want {
		t.Errorf("got %s, want %s", keysOf(got), want)
	}
	if keysOf(in) != "a,b,c,d,e,spacer:00000001,spacer:00000002" {
		t.Errorf("Arrange modified its input")
	}
}

func TestArrangeByName(t *testing.T) {
	in := []Item{
		spacer("spacer:00000001", SizeS),
		app("a", SizeIcon), app("b", SizeM), app("c", SizeIcon), app("d", SizeIcon),
		app("e", SizeIcon), app("f", SizeIcon), app("g", SizeIcon),
		spacer("spacer:00000002", SizeIcon),
	}
	names := map[string]string{
		"a": "banana", "b": "Zeta widget", "c": "Apple", "d": "cherry", "e": "Éclair", "f": "apple",
		// g has no name: it sorts by its id "g".
	}
	got, err := Arrange(in, ArrangeByName, names)
	if err != nil {
		t.Fatal(err)
	}
	// widgets first; then apple(c), apple(f) in original order, banana, cherry,
	// g, Éclair (É is above z in code point order); spacers last.
	want := "b,c,f,a,d,g,e,spacer:00000001,spacer:00000002"
	if keysOf(got) != want {
		t.Errorf("got %s, want %s", keysOf(got), want)
	}
}

func TestArrangeEmptyAndErrors(t *testing.T) {
	for _, mode := range []string{ArrangeWidgetsFirst, ArrangeByName} {
		got, err := Arrange(nil, mode, nil)
		if err != nil || len(got) != 0 {
			t.Errorf("%s on empty: %v, %v", mode, got, err)
		}
	}
	_, err := Arrange(icons("a"), "shuffle", nil)
	var he *herr.Error
	if !errors.As(err, &he) || he.Code != "invalid_arrange_mode" || he.FixHint == "" {
		t.Errorf("want invalid_arrange_mode with a hint, got %v", err)
	}
}

func TestCopyForDevice(t *testing.T) {
	in := []Item{app("a", SizeXL), app("b", SizeL), app("c", SizeIcon), spacer("spacer:1", SizeS)}
	phone := CopyForDevice(in, true)
	wantPhone := []Size{SizeL, SizeL, SizeIcon, SizeS}
	for i, it := range phone {
		if it.Size != wantPhone[i] {
			t.Errorf("phone[%d] = %q, want %q", i, it.Size, wantPhone[i])
		}
	}
	desk := CopyForDevice(in, false)
	if !reflect.DeepEqual(desk, in) {
		t.Errorf("desktop copy should be unchanged, got %+v", desk)
	}
	if in[0].Size != SizeXL {
		t.Errorf("CopyForDevice modified its input")
	}
	if len(CopyForDevice(nil, true)) != 0 {
		t.Errorf("empty input should give an empty copy")
	}
}

func pinnedItem(id string, s Size, x, y int) Item {
	it := app(id, s)
	it.X = IntPtr(x)
	it.Y = IntPtr(y)
	return it
}

func TestPlaceCompactHorizontalAndCompaction(t *testing.T) {
	g := Grid{Cols: 12, BandRows: 6}
	row := []Item{
		pinnedItem("a", SizeM, 0, 0),
		pinnedItem("b", SizeM, 4, 0),
		pinnedItem("c", SizeM, 8, 0),
	}

	// Swap A past B's midpoint -> [B][A][C].
	swapped := PlaceCompactHorizontal(row, g, 0, 2, 0, false)
	if *swapped[0].X != 4 || *swapped[1].X != 0 || *swapped[2].X != 8 {
		t.Fatalf("swap = %+v", swapped)
	}

	// Move A to row 4 -> row 0 compacts to [B][C], blank rows preserved.
	movedRow := PlaceCompactHorizontal(row, g, 0, 0, 4, false)
	if *movedRow[0].X != 0 || *movedRow[0].Y != 4 || *movedRow[1].X != 0 || *movedRow[2].X != 4 {
		t.Fatalf("movedRow = %+v", movedRow)
	}

	// Drag C onto A's right half (2, 0) -> [A][C][B].
	snapped := PlaceCompactHorizontal(row, g, 2, 2, 0, false)
	if *snapped[0].X != 0 || *snapped[2].X != 4 || *snapped[1].X != 8 {
		t.Fatalf("snapped = %+v", snapped)
	}

	// RemoveCompact closes horizontal gap while keeping other rows.
	removed := RemoveCompact(movedRow, "app:b", g, false)
	if len(removed) != 2 || *removed[0].Y != 4 || *removed[1].X != 0 || *removed[1].Y != 0 {
		t.Fatalf("removed = %+v", removed)
	}

	// ResizeSafe: shrink pulls right neighbor left, grow pushes right and clamps bottom y.
	shrunk := ResizeSafe(row[:2], "app:a", SizeIcon, g, false)
	if *shrunk[0].X != 0 || *shrunk[1].X != 1 {
		t.Fatalf("shrunk = %+v", shrunk)
	}
	bottom := []Item{pinnedItem("a", SizeIcon, 0, 5), pinnedItem("b", SizeIcon, 1, 4)}
	grown := ResizeSafe(bottom, "app:a", SizeS, g, false)
	if *grown[0].Y != 4 || *grown[1].X != 2 || *grown[1].Y != 4 {
		t.Fatalf("grown = %+v", grown)
	}

	// CompactFill closes blank rows and reports false once compact.
	filled, changed := CompactFill(movedRow, g, false)
	if !changed || keysOf(filled) != "b,c,a" {
		t.Fatalf("CompactFill = %v, %s", changed, keysOf(filled))
	}
	if _, again := CompactFill(filled, g, false); again {
		t.Fatalf("second CompactFill should report unchanged")
	}

	// Vertical legacy normalization sorts by visual (Y, X) and clears pinned coords.
	vg := Grid{Cols: 4, BandRows: 0}
	legacyV := []Item{
		pinnedItem("bottom", SizeIcon, 2, 3),
		pinnedItem("top", SizeIcon, 0, 0),
		pinnedItem("mid", SizeIcon, 1, 1),
	}
	norm := NormalizeVerticalFlow(legacyV, vg, true)
	if keysOf(norm) != "top,mid,bottom" || HasPinnedCoords(norm) {
		t.Fatalf("NormalizeVerticalFlow = %+v", norm)
	}
}

func TestCompactFillGentleAndTight(t *testing.T) {
	hGrid := Grid{Cols: 12, BandRows: 6}
	vGrid := Grid{Cols: 12, BandRows: 0}

	// 1. Horizontal gentle 2D gravity: closes gaps without crossing 12-col virtual band cut, idempotent.
	hGapped := []Item{
		pinnedItem("a", SizeL, 1, 1),
		pinnedItem("b", SizeM, 10, 2),
		pinnedItem("c", SizeS, 15, 4),
	}
	hGentle, changed := CompactFillMode(hGapped, hGrid, false, CompactGentle)
	if !changed || *hGentle[0].X != 0 || *hGentle[0].Y != 0 || *hGentle[1].X != 4 || *hGentle[1].Y != 0 || *hGentle[2].X != 4 || *hGentle[2].Y != 2 {
		t.Fatalf("gentle = %v, %+v", changed, hGentle)
	}
	if _, again := CompactFillMode(hGentle, hGrid, false, CompactGentle); again {
		t.Fatalf("second gentle CompactFillMode should be unchanged")
	}

	// 2. Vertical tight Best-Fit: reorders [s, l, m, xl] so xl doesn't wrap to y=4 (maxY 8 -> 6).
	vGap := []Item{
		{Key: "app:s", Kind: KindApp, AppID: "s", Size: SizeS},
		{Key: "app:l", Kind: KindApp, AppID: "l", Size: SizeL},
		{Key: "app:m", Kind: KindApp, AppID: "m", Size: SizeM},
		{Key: "app:xl", Kind: KindApp, AppID: "xl", Size: SizeXL},
	}
	if _, ch := CompactFillMode(vGap, vGrid, false, CompactGentle); ch {
		t.Fatalf("unpinned vertical gentle should report unchanged")
	}
	vTight, ch := CompactFillMode(vGap, vGrid, false, CompactTight)
	if !ch || HasPinnedCoords(vTight) {
		t.Fatalf("vTight = %v, pinned=%v", ch, HasPinnedCoords(vTight))
	}
	if LayoutCompactScore(vTight, vGrid, false) >= LayoutCompactScore(vGap, vGrid, false) {
		t.Fatalf("vTight did not improve score: %d vs %d", LayoutCompactScore(vTight, vGrid, false), LayoutCompactScore(vGap, vGrid, false))
	}
	if _, again := CompactFillMode(vTight, vGrid, false, CompactTight); again {
		t.Fatalf("second tight CompactFillMode should be unchanged")
	}

	// 3. Lone 1x1 icon before widgets: tight mode defers lone icon so widgets stay even-aligned.
	loneIcon := []Item{
		{Key: "app:i1", Kind: KindApp, AppID: "i1", Size: SizeIcon},
		{Key: "app:w1", Kind: KindApp, AppID: "w1", Size: SizeXL},
		{Key: "app:w2", Kind: KindApp, AppID: "w2", Size: SizeXL},
		{Key: "app:i2", Kind: KindApp, AppID: "i2", Size: SizeIcon},
	}
	loneTight, ch := CompactFillMode(loneIcon, vGrid, false, CompactTight)
	if !ch || LayoutCompactScore(loneTight, vGrid, false) >= LayoutCompactScore(loneIcon, vGrid, false) {
		t.Fatalf("loneTight = %v, score %d vs %d", ch, LayoutCompactScore(loneTight, vGrid, false), LayoutCompactScore(loneIcon, vGrid, false))
	}
	if _, again := CompactFillMode(loneTight, vGrid, false, CompactTight); again {
		t.Fatalf("second loneTight should be unchanged")
	}

	// 4. Horizontal tight continuous canvas across column 12.
	hAcross12 := []Item{
		pinnedItem("xl", SizeXL, 0, 0),
		pinnedItem("l1", SizeL, 6, 0),
		pinnedItem("m1", SizeM, 10, 0),
		pinnedItem("s1", SizeS, 14, 0),
	}
	hTight, ch := CompactFillMode(hAcross12, hGrid, false, CompactTight)
	if !ch || LayoutCompactScore(hTight, hGrid, false) >= LayoutCompactScore(hAcross12, hGrid, false) {
		t.Fatalf("hTight = %v, score %d vs %d", ch, LayoutCompactScore(hTight, hGrid, false), LayoutCompactScore(hAcross12, hGrid, false))
	}
	if _, again := CompactFillMode(hTight, hGrid, false, CompactTight); again {
		t.Fatalf("second hTight should be unchanged")
	}

	// 5. Spacers preserved.
	withSpacer := []Item{
		pinnedItem("a", SizeM, 2, 0),
		{Key: "spacer:1", Kind: KindSpacer, Size: SizeS, X: IntPtr(8), Y: IntPtr(2)},
		pinnedItem("b", SizeL, 12, 0),
	}
	spGentle, ch := CompactFillMode(withSpacer, hGrid, false, CompactGentle)
	if !ch || indexOf(spGentle, "spacer:1") < 0 {
		t.Fatalf("spGentle lost spacer or did not change: %v", ch)
	}
	if spTight, chT := CompactFillMode(withSpacer, hGrid, false, CompactTight); chT && indexOf(spTight, "spacer:1") < 0 {
		t.Fatalf("spTight lost spacer")
	}
}
