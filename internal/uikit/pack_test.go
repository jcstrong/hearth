package uikit

import (
	"io/fs"
	"strings"
	"testing"
)

type packCase struct {
	Name        string      `json:"name"`
	Grid        Grid        `json:"grid"`
	Phone       bool        `json:"phone"`
	Items       []Item      `json:"items"`
	Expect      []Placement `json:"expect"`
	Moving      string      `json:"moving"`
	X           int         `json:"x"`
	Y           int         `json:"y"`
	ExpectIndex int         `json:"expect_index"`
}

type packFile struct {
	Type  string     `json:"type"` // "pack" | "insert"
	Cases []packCase `json:"cases"`
}

func samePlacements(a, b []Placement) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestPackVectors runs every vector file under testdata/pack: the hand-computed
// V1–V4 cases from the batch plan §3.6 and the random vertical layouts that the
// browser's `grid-auto-flow: row dense` produced.
func TestPackVectors(t *testing.T) {
	files, err := fs.Glob(vectorFS, "testdata/pack/*.json")
	if err != nil || len(files) < 3 {
		t.Fatalf("want at least 3 vector files, got %v (err %v)", files, err)
	}
	var packCases, insertCases, random int
	names := map[string]bool{}
	for _, path := range files {
		var f packFile
		readVector(t, path, &f)
		if len(f.Cases) == 0 {
			t.Errorf("%s has no cases", path)
		}
		for _, c := range f.Cases {
			names[c.Name] = true
			switch f.Type {
			case "pack":
				packCases++
				if strings.HasPrefix(c.Name, "random-") {
					random++
				}
				got := Pack(c.Items, c.Grid, c.Phone)
				if !samePlacements(got, c.Expect) {
					t.Errorf("%s: %s: Pack mismatch\n got  %+v\n want %+v", path, c.Name, got, c.Expect)
				}
			case "insert":
				insertCases++
				got := InsertIndexAt(c.Items, c.Grid, c.Phone, c.Moving, c.X, c.Y)
				if got != c.ExpectIndex {
					t.Errorf("%s: %s: InsertIndexAt(%d, %d) = %d, want %d", path, c.Name, c.X, c.Y, got, c.ExpectIndex)
				}
			default:
				t.Errorf("%s: unknown vector type %q", path, f.Type)
			}
		}
	}
	// Guard against a vector file silently losing its cases.
	for _, want := range []string{
		"V1-desktop-horizontal-bands", "V2-desktop-vertical", "V3-phone",
		"V4-on-B", "V4-gap-right-of-B", "V4-below-all", "V4-below-all-2", "V4-on-A",
	} {
		if !names[want] {
			t.Errorf("vector case %q is missing", want)
		}
	}
	if random < 40 {
		t.Errorf("want 40 random layouts (20 at 12 columns, 20 at 4), got %d", random)
	}
	if packCases == 0 || insertCases == 0 {
		t.Errorf("pack cases %d, insert cases %d", packCases, insertCases)
	}
}

func app(id string, s Size) Item { return Item{Key: AppKey(id), Kind: KindApp, AppID: id, Size: s} }

func spacer(key string, s Size) Item { return Item{Key: key, Kind: KindSpacer, Size: s} }

func TestPack(t *testing.T) {
	tests := []struct {
		name  string
		items []Item
		grid  Grid
		phone bool
		want  []Placement
	}{
		{"no items", nil, GridDesktopVertical, false, []Placement{}},
		{"icons fill the row left to right",
			[]Item{app("a", SizeIcon), app("b", SizeIcon), app("c", SizeIcon)}, GridPhone, true,
			[]Placement{{"app:a", 0, 0, 1, 1}, {"app:b", 1, 0, 1, 1}, {"app:c", 2, 0, 1, 1}}},
		{"fifth icon wraps on a 4 column phone",
			[]Item{app("a", SizeIcon), app("b", SizeIcon), app("c", SizeIcon), app("d", SizeIcon), app("e", SizeIcon)}, GridPhone, true,
			[]Placement{{"app:a", 0, 0, 1, 1}, {"app:b", 1, 0, 1, 1}, {"app:c", 2, 0, 1, 1}, {"app:d", 3, 0, 1, 1}, {"app:e", 0, 1, 1, 1}}},
		{"spacers take space like any block",
			[]Item{spacer("spacer:11111111", SizeS), app("a", SizeIcon)}, GridDesktopVertical, false,
			[]Placement{{"spacer:11111111", 0, 0, 2, 2}, {"app:a", 2, 0, 1, 1}}},
		{"xl on a phone is l",
			[]Item{app("a", SizeXL)}, GridPhone, true,
			[]Placement{{"app:a", 0, 0, 4, 4}}},
		{"unknown size is an icon",
			[]Item{app("a", Size("???"))}, GridDesktopVertical, false,
			[]Placement{{"app:a", 0, 0, 1, 1}}},
		{"zero columns is treated as one",
			[]Item{app("a", SizeIcon), app("b", SizeIcon)}, Grid{Cols: 0}, false,
			[]Placement{{"app:a", 0, 0, 1, 1}, {"app:b", 0, 1, 1, 1}}},
		{"duplicate keys are placed independently",
			[]Item{app("a", SizeIcon), app("a", SizeIcon)}, GridDesktopVertical, false,
			[]Placement{{"app:a", 0, 0, 1, 1}, {"app:a", 1, 0, 1, 1}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Pack(tt.items, tt.grid, tt.phone)
			if !samePlacements(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

// Placements must never overlap and must stay inside their band.
func TestPackNeverOverlaps(t *testing.T) {
	sizes := []Size{SizeIcon, SizeS, SizeM, SizeL, SizeXL, SizeIcon, SizeIcon, SizeS}
	var items []Item
	for i := 0; i < 40; i++ {
		items = append(items, app(string(rune('a'+i%26))+string(rune('a'+i/26)), sizes[i%len(sizes)]))
	}
	for _, g := range []Grid{GridDesktopHorizontal, GridDesktopVertical, GridPhone} {
		got := Pack(items, g, g.Cols == 4)
		if len(got) != len(items) {
			t.Fatalf("%+v: got %d placements for %d items", g, len(got), len(items))
		}
		taken := map[[2]int]string{}
		for _, p := range got {
			if g.BandRows == 0 && p.X+p.W > g.Cols {
				t.Errorf("%+v: %s crosses the grid edge: %+v", g, p.Key, p)
			}
			if g.BandRows > 0 && p.Y+p.H > g.BandRows {
				t.Errorf("%+v: %s leaves the band: %+v", g, p.Key, p)
			}
			for dx := 0; dx < p.W; dx++ {
				for dy := 0; dy < p.H; dy++ {
					c := [2]int{p.X + dx, p.Y + dy}
					if other, dup := taken[c]; dup {
						t.Fatalf("%+v: %s overlaps %s at %v", g, p.Key, other, c)
					}
					taken[c] = p.Key
				}
			}
		}
	}
}

func TestInsertIndexAt(t *testing.T) {
	items := []Item{app("a", SizeM), app("b", SizeIcon)}
	tests := []struct {
		name   string
		moving string
		x, y   int
		want   int
	}{
		{"drop on B inserts before B", "app:x", 4, 0, 1},
		{"drop in the gap after B appends", "app:x", 5, 0, 2},
		{"drop far below appends", "app:x", 10, 3, 2},
		{"drop on A inserts before A", "app:x", 1, 1, 0},
		{"negative coordinates clamp to the origin", "app:x", -5, -5, 0},
		{"moving block is ignored when it is in the list", "app:a", 0, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := InsertIndexAt(items, GridDesktopVertical, false, tt.moving, tt.x, tt.y); got != tt.want {
				t.Errorf("InsertIndexAt(%d, %d) = %d, want %d", tt.x, tt.y, got, tt.want)
			}
		})
	}
	if got := InsertIndexAt(nil, GridDesktopVertical, false, "app:x", 3, 3); got != 0 {
		t.Errorf("empty layout: got %d, want 0", got)
	}
}

func TestPackPinnedAndPlaceFree(t *testing.T) {
	// Pinned items in bottom rows stay at (x, y) while unpinned items fill earlier holes.
	pinned := []Item{
		{Key: "app:a", Kind: KindApp, AppID: "a", Size: SizeM, X: IntPtr(4), Y: IntPtr(4)},
		{Key: "app:b", Kind: KindApp, AppID: "b", Size: SizeIcon},
	}
	pls := Pack(pinned, Grid{Cols: 12, BandRows: 6}, false)
	if pls[0].X != 4 || pls[0].Y != 4 {
		t.Fatalf("pinned a = %+v, want (4,4)", pls[0])
	}
	if pls[1].X != 0 || pls[1].Y != 0 {
		t.Fatalf("unpinned b = %+v, want (0,0)", pls[1])
	}

	// Temporary shrink to 4 rows reflows out-of-bounds pinned item without mutating input (x, y).
	shrunk := Pack(pinned, Grid{Cols: 12, BandRows: 4}, false)
	if shrunk[0].Y+shrunk[0].H > 4 {
		t.Fatalf("shrunk a out of bounds: %+v", shrunk[0])
	}
	if *pinned[0].X != 4 || *pinned[0].Y != 4 {
		t.Fatalf("Pack mutated pinned coordinates: (%d,%d)", *pinned[0].X, *pinned[0].Y)
	}

	// PlaceFree in horizontal mode pushes colliding neighbors rightward without jumping rows.
	rowItems := []Item{
		{Key: "app:a", Kind: KindApp, AppID: "a", Size: SizeM, X: IntPtr(0), Y: IntPtr(0)},
		{Key: "app:b", Kind: KindApp, AppID: "b", Size: SizeM, X: IntPtr(4), Y: IntPtr(0)},
		{Key: "app:c", Kind: KindApp, AppID: "c", Size: SizeM, X: IntPtr(0), Y: IntPtr(2)},
	}
	moved := PlaceFree(rowItems, Grid{Cols: 12, BandRows: 6}, 2, 2, 0, false)
	if *moved[2].X != 2 || *moved[2].Y != 0 {
		t.Fatalf("moved c = (%d,%d), want (2,0)", *moved[2].X, *moved[2].Y)
	}
	if *moved[0].X != 6 || *moved[0].Y != 0 || *moved[1].X != 10 || *moved[1].Y != 0 {
		t.Fatalf("cascade push = a(%d,%d) b(%d,%d), want a(6,0) b(10,0)", *moved[0].X, *moved[0].Y, *moved[1].X, *moved[1].Y)
	}
}
