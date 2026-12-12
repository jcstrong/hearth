package uikit

import (
	"crypto/rand"
	"encoding/hex"
	"sort"

	"github.com/jcstrong/hearth/internal/herr"
)

// Item kinds.
const (
	KindApp    = "app"
	KindSpacer = "spacer"
)

// Arrange modes.
const (
	ArrangeWidgetsFirst = "widgets_first"
	ArrangeByName       = "by_name"
)

// AppKey is the Item key of an app.
func AppKey(appID string) string { return "app:" + appID }

// NewSpacerKey returns a fresh "spacer:<8 hex chars>" key.
func NewSpacerKey() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand does not fail on supported platforms; a fixed key would
		// collide, so make that failure loud instead of silent.
		panic("uikit: crypto/rand: " + err.Error())
	}
	return "spacer:" + hex.EncodeToString(b[:])
}

func clone(items []Item) []Item {
	out := make([]Item, len(items))
	copy(out, items)
	return out
}

func indexOf(items []Item, key string) int {
	for i, it := range items {
		if it.Key == key {
			return i
		}
	}
	return -1
}

func without(items []Item, key string) []Item {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		if it.Key != key {
			out = append(out, it)
		}
	}
	return out
}

// insertAt returns a copy of items with it inserted at index. An index outside
// [0, len(items)] appends.
func insertAt(items []Item, it Item, index int) []Item {
	if index < 0 || index > len(items) {
		index = len(items)
	}
	out := make([]Item, 0, len(items)+1)
	out = append(out, items[:index]...)
	out = append(out, it)
	out = append(out, items[index:]...)
	return out
}

// InsertIndexAt returns where a block being dragged (key moving, which may be
// absent from items) should be inserted when dropped at screen cell (x, y). The
// index is into the list with the moving block removed, which is exactly what
// Move expects. If the drop cell is covered by a block the result is that
// block's index (insert in front of it); otherwise it is one past the last block
// that starts before the cell in (band, row, column) order.
func InsertIndexAt(items []Item, g Grid, phone bool, moving string, x, y int) int {
	rest := without(items, moving)
	placements := Pack(rest, g, phone)
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	for i, p := range placements {
		if x >= p.X && x < p.X+p.W && y >= p.Y && y < p.Y+p.H {
			return i
		}
	}
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	band, bx := x/cols, x%cols
	best := -1
	for i, p := range placements {
		pb, px := p.X/cols, p.X%cols
		if startsBefore(pb, p.Y, px, band, y, bx) {
			best = i
		}
	}
	return best + 1
}

// startsBefore compares (band, y, x) tuples lexicographically.
func startsBefore(b1, y1, x1, b2, y2, x2 int) bool {
	if b1 != b2 {
		return b1 < b2
	}
	if y1 != y2 {
		return y1 < y2
	}
	return x1 < x2
}

// Move returns items with the block key moved so that it ends up at index to of
// the list that remains after removing it (clamped to the valid range). An
// unknown key returns an unchanged copy.
func Move(items []Item, key string, to int) []Item {
	i := indexOf(items, key)
	if i < 0 {
		return clone(items)
	}
	moved := items[i]
	rest := without(items, key)
	if to < 0 {
		to = 0
	}
	if to > len(rest) {
		to = len(rest)
	}
	return insertAt(rest, moved, to)
}

// Resize returns items with the block key set to size s. An unknown key or an
// invalid size returns an unchanged copy.
func Resize(items []Item, key string, s Size) []Item {
	out := clone(items)
	if !s.Valid() {
		return out
	}
	if i := indexOf(out, key); i >= 0 {
		out[i].Size = s
	}
	return out
}

// Remove returns items without the block key.
func Remove(items []Item, key string) []Item { return without(items, key) }

// Restore puts a hidden app back as an icon at index (out of range appends).
// If the app is already in items the result is an unchanged copy.
func Restore(items []Item, appID string, index int) []Item {
	key := AppKey(appID)
	if indexOf(items, key) >= 0 {
		return clone(items)
	}
	return insertAt(items, Item{Key: key, Kind: KindApp, AppID: appID, Size: SizeIcon}, index)
}

// AddSpacer inserts a spacer with the given key and size at index (out of range
// appends). Use NewSpacerKey for the key. A duplicate key or a size other than
// icon / s returns an unchanged copy.
func AddSpacer(items []Item, key string, s Size, index int) []Item {
	if (s != SizeIcon && s != SizeS) || indexOf(items, key) >= 0 {
		return clone(items)
	}
	return insertAt(items, Item{Key: key, Kind: KindSpacer, Size: s}, index)
}

// PlaceFree places items[moveIdx] at (targetX, targetY) and materializes
// explicit (X, Y) coordinates for all items. In horizontal mode (BandRows > 0),
// any neighbor colliding with the moved block (or an already-shifted block) is
// pushed rightward along its existing rows rather than jumping to another row.
// In vertical mode (BandRows == 0), colliding neighbors shift downward along
// their existing columns.
func PlaceFree(items []Item, g Grid, moveIdx, targetX, targetY int, phone bool) []Item {
	out := clone(items)
	if moveIdx < 0 || moveIdx >= len(out) {
		return out
	}
	cur := Pack(out, g, phone)
	type rect struct{ x, y, w, h int }
	rects := make([]rect, len(out))
	for i, p := range cur {
		rects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
	}

	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	mv := &rects[moveIdx]
	mx := max(0, targetX)
	my := max(0, targetY)
	if g.BandRows > 0 {
		if maxY := max(0, g.BandRows-mv.h); my > maxY {
			my = maxY
		}
	} else {
		if maxX := max(0, cols-mv.w); mx > maxX {
			mx = maxX
		}
	}
	mv.x, mv.y = mx, my

	overlaps := func(a, b rect) bool {
		return a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y
	}

	others := make([]int, 0, len(out)-1)
	for i := range out {
		if i != moveIdx {
			others = append(others, i)
		}
	}
	if g.BandRows > 0 {
		sort.SliceStable(others, func(a, b int) bool {
			ra, rb := rects[others[a]], rects[others[b]]
			if ra.x != rb.x {
				return ra.x < rb.x
			}
			if ra.y != rb.y {
				return ra.y < rb.y
			}
			return others[a] < others[b]
		})
	} else {
		sort.SliceStable(others, func(a, b int) bool {
			ra, rb := rects[others[a]], rects[others[b]]
			if ra.y != rb.y {
				return ra.y < rb.y
			}
			if ra.x != rb.x {
				return ra.x < rb.x
			}
			return others[a] < others[b]
		})
	}

	settled := make([]int, 0, len(out))
	settled = append(settled, moveIdx)
	for _, idx := range others {
		r := rects[idx]
		for {
			shifted := false
			for _, si := range settled {
				s := rects[si]
				if overlaps(r, s) {
					if g.BandRows > 0 {
						if nx := s.x + s.w; nx > r.x {
							r.x = nx
							shifted = true
						}
					} else {
						if ny := s.y + s.h; ny > r.y {
							r.y = ny
							shifted = true
						}
					}
				}
			}
			if !shifted {
				break
			}
		}
		rects[idx] = r
		settled = append(settled, idx)
	}

	for i := range out {
		out[i].X = IntPtr(rects[i].x)
		out[i].Y = IntPtr(rects[i].y)
	}
	return out
}

type rect struct{ x, y, w, h int }

func rectsOverlap(a, b rect) bool {
	return a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y
}

func yOverlaps(a, b rect) bool {
	return a.y < b.y+b.h && a.y+a.h > b.y
}

// HasPinnedCoords reports whether at least one item carries explicit (X, Y) coordinates.
func HasPinnedCoords(items []Item) bool {
	for _, it := range items {
		if it.X != nil && it.Y != nil {
			return true
		}
	}
	return false
}

func compactRectsLeft(rects []rect, indices []int) {
	order := make([]int, len(indices))
	copy(order, indices)
	sort.SliceStable(order, func(a, b int) bool {
		ra, rb := rects[order[a]], rects[order[b]]
		if ra.x != rb.x {
			return ra.x < rb.x
		}
		if ra.y != rb.y {
			return ra.y < rb.y
		}
		return order[a] < order[b]
	})
	placed := make([]rect, 0, len(order))
	for _, idx := range order {
		r := rects[idx]
		minX := 0
		for _, p := range placed {
			if yOverlaps(p, r) && p.x+p.w > minX {
				minX = p.x + p.w
			}
		}
		r.x = minX
		rects[idx] = r
		placed = append(placed, r)
	}
}

func pushRightHorizontal(rects []rect, anchors, others []int) {
	ordered := make([]int, len(others))
	copy(ordered, others)
	sort.SliceStable(ordered, func(a, b int) bool {
		ra, rb := rects[ordered[a]], rects[ordered[b]]
		if ra.x != rb.x {
			return ra.x < rb.x
		}
		if ra.y != rb.y {
			return ra.y < rb.y
		}
		return ordered[a] < ordered[b]
	})
	settled := make([]int, 0, len(anchors)+len(ordered))
	settled = append(settled, anchors...)
	for _, idx := range ordered {
		r := rects[idx]
		for {
			shifted := false
			for _, si := range settled {
				s := rects[si]
				if rectsOverlap(r, s) {
					if nx := s.x + s.w; nx > r.x {
						r.x = nx
						shifted = true
					}
				}
			}
			if !shifted {
				break
			}
		}
		rects[idx] = r
		settled = append(settled, idx)
	}
}

// NormalizeVerticalFlow converts a legacy vertical layout that carries pinned
// (X, Y) coordinates into a reading-order flow sorted by current on-screen
// (Y, X). Already unpinned layouts are returned as a copy in their existing order.
func NormalizeVerticalFlow(items []Item, g Grid, phone bool) []Item {
	if !HasPinnedCoords(items) {
		return clone(items)
	}
	cur := Pack(items, g, phone)
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		pa, pb := cur[order[a]], cur[order[b]]
		if pa.Y != pb.Y {
			return pa.Y < pb.Y
		}
		if pa.X != pb.X {
			return pa.X < pb.X
		}
		return order[a] < order[b]
	})
	out := make([]Item, len(items))
	for i, idx := range order {
		it := items[idx]
		it.X, it.Y = nil, nil
		out[i] = it
	}
	return out
}

// CompactLeft materializes left-compacted (X, Y) coordinates for every item
// while keeping each item on its current row Y (preserving blank rows).
func CompactLeft(items []Item, g Grid, phone bool) []Item {
	if len(items) == 0 {
		return nil
	}
	out := clone(items)
	cur := Pack(out, g, phone)
	rects := make([]rect, len(out))
	indices := make([]int, len(out))
	for i, p := range cur {
		rects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
		indices[i] = i
	}
	compactRectsLeft(rects, indices)
	for i := range out {
		out[i].X = IntPtr(rects[i].x)
		out[i].Y = IntPtr(rects[i].y)
	}
	return out
}

// PlaceCompactHorizontal places items[moveIdx] in horizontal flow with
// row-preserving left compaction: lifts the block, compacts remaining blocks
// left along their rows, snaps horizontally around midpoints of vertically
// overlapping neighbors, pushes colliding right neighbors rightward, and runs
// a final left compaction pass.
func PlaceCompactHorizontal(items []Item, g Grid, moveIdx, targetX, targetY int, phone bool) []Item {
	out := clone(items)
	if moveIdx < 0 || moveIdx >= len(out) {
		return out
	}
	cur := Pack(out, g, phone)
	rects := make([]rect, len(out))
	others := make([]int, 0, len(out)-1)
	all := make([]int, len(out))
	for i, p := range cur {
		rects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
		all[i] = i
		if i != moveIdx {
			others = append(others, i)
		}
	}
	compactRectsLeft(rects, others)

	mv := &rects[moveIdx]
	mx := max(0, targetX)
	my := max(0, targetY)
	if g.BandRows > 0 {
		if maxY := max(0, g.BandRows-mv.h); my > maxY {
			my = maxY
		}
	}
	mv.y = my

	leftLimit := 0
	for _, idx := range others {
		r := rects[idx]
		if yOverlaps(r, *mv) && 2*mx >= 2*r.x+r.w {
			if r.x+r.w > leftLimit {
				leftLimit = r.x + r.w
			}
		}
	}
	mv.x = leftLimit

	pushRightHorizontal(rects, []int{moveIdx}, others)
	compactRectsLeft(rects, all)

	for i := range out {
		out[i].X = IntPtr(rects[i].x)
		out[i].Y = IntPtr(rects[i].y)
	}
	return out
}

// ResizeSafe resizes block key safely: unpinned layouts keep unpinned flow,
// legacy pinned vertical layouts normalize to reading order, and pinned
// horizontal layouts clamp Y inside BandRows, push colliding neighbors right
// along their rows when growing, and compact left when shrinking or settling.
func ResizeSafe(items []Item, key string, s Size, g Grid, phone bool) []Item {
	idx := indexOf(items, key)
	if idx < 0 || !s.Valid() {
		return clone(items)
	}
	if !HasPinnedCoords(items) {
		return Resize(items, key, s)
	}
	if g.BandRows == 0 {
		return Resize(NormalizeVerticalFlow(items, g, phone), key, s)
	}
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	out := clone(items)
	cur := Pack(out, g, phone)
	rects := make([]rect, len(out))
	others := make([]int, 0, len(out)-1)
	all := make([]int, len(out))
	for i, p := range cur {
		rects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
		all[i] = i
		if i != idx {
			others = append(others, i)
		}
	}
	out[idx].Size = s
	nw, nh := Dims(s, phone)
	if nw > cols {
		nw = cols
	}
	if nh > g.BandRows {
		nh = g.BandRows
	}
	target := &rects[idx]
	target.w, target.h = nw, nh
	if maxY := max(0, g.BandRows-nh); target.y > maxY {
		target.y = maxY
	}
	pushRightHorizontal(rects, []int{idx}, others)
	compactRectsLeft(rects, all)
	for i := range out {
		out[i].X = IntPtr(rects[i].x)
		out[i].Y = IntPtr(rects[i].y)
	}
	return out
}

// RemoveCompact removes block key and closes the vacated space: unpinned
// layouts remove directly, legacy pinned vertical layouts normalize remaining
// items to reading order, and pinned horizontal layouts compact remaining
// items leftward along their rows.
func RemoveCompact(items []Item, key string, g Grid, phone bool) []Item {
	idx := indexOf(items, key)
	if idx < 0 {
		return clone(items)
	}
	if !HasPinnedCoords(items) {
		return Remove(items, key)
	}
	cur := Pack(items, g, phone)
	if g.BandRows == 0 {
		rest := make([]int, 0, len(items)-1)
		for i := range items {
			if i != idx {
				rest = append(rest, i)
			}
		}
		sort.SliceStable(rest, func(a, b int) bool {
			pa, pb := cur[rest[a]], cur[rest[b]]
			if pa.Y != pb.Y {
				return pa.Y < pb.Y
			}
			if pa.X != pb.X {
				return pa.X < pb.X
			}
			return rest[a] < rest[b]
		})
		out := make([]Item, len(rest))
		for i, ri := range rest {
			it := items[ri]
			it.X, it.Y = nil, nil
			out[i] = it
		}
		return out
	}
	out := make([]Item, 0, len(items)-1)
	rects := make([]rect, 0, len(items)-1)
	indices := make([]int, 0, len(items)-1)
	for i, it := range items {
		if i == idx {
			continue
		}
		p := cur[i]
		indices = append(indices, len(out))
		out = append(out, it)
		rects = append(rects, rect{x: p.X, y: p.Y, w: p.W, h: p.H})
	}
	compactRectsLeft(rects, indices)
	for i := range out {
		out[i].X = IntPtr(rects[i].x)
		out[i].Y = IntPtr(rects[i].y)
	}
	return out
}

// CompactFill sorts items by their current on-screen visual reading order and
// strips pinned coordinates so Pack fills every hole, blank row, and cross-row
// pocket densely. The boolean reports whether any block moved visually.
func CompactFill(items []Item, g Grid, phone bool) ([]Item, bool) {
	if len(items) == 0 {
		return clone(items), false
	}
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	cur := Pack(items, g, phone)
	order := make([]int, len(items))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		pa, pb := cur[order[a]], cur[order[b]]
		if g.BandRows > 0 {
			ba, bb := pa.X/cols, pb.X/cols
			if ba != bb {
				return ba < bb
			}
			if pa.Y != pb.Y {
				return pa.Y < pb.Y
			}
			xa, xb := pa.X%cols, pb.X%cols
			if xa != xb {
				return xa < xb
			}
			return order[a] < order[b]
		}
		if pa.Y != pb.Y {
			return pa.Y < pb.Y
		}
		if pa.X != pb.X {
			return pa.X < pb.X
		}
		return order[a] < order[b]
	})
	next := make([]Item, len(items))
	for i, idx := range order {
		it := items[idx]
		it.X, it.Y = nil, nil
		next[i] = it
	}
	nextPack := Pack(next, g, phone)
	beforeByKey := make(map[string]Placement, len(cur))
	for _, p := range cur {
		beforeByKey[p.Key] = p
	}
	moved := false
	for _, p := range nextPack {
		prev, ok := beforeByKey[p.Key]
		if !ok || prev.X != p.X || prev.Y != p.Y {
			moved = true
			break
		}
	}
	if !moved {
		return clone(items), false
	}
	return next, true
}

// Arrange reorders a layout. names maps app id to display name and is only read
// for by_name; an app missing from it sorts by its id. Clearing saved (X, Y)
// coordinates lets Pack reflow everything densely according to the new order.
//
//   - widgets_first: blocks that are not icon size move to the front, keeping
//     their relative order; the rest follow in their original order.
//   - by_name: non-icon apps first (original order), then icon apps sorted by
//     name, then all spacers (original order). Names are compared after
//     lowercasing only A–Z, by Unicode code point.
func Arrange(items []Item, mode string, names map[string]string) ([]Item, error) {
	switch mode {
	case ArrangeWidgetsFirst:
		out := make([]Item, 0, len(items))
		for _, it := range items {
			if it.Size != SizeIcon {
				it.X, it.Y = nil, nil
				out = append(out, it)
			}
		}
		for _, it := range items {
			if it.Size == SizeIcon {
				it.X, it.Y = nil, nil
				out = append(out, it)
			}
		}
		return out, nil
	case ArrangeByName:
		var widgets, icons, spacers []Item
		for _, it := range items {
			it.X, it.Y = nil, nil
			switch {
			case it.Kind == KindSpacer:
				spacers = append(spacers, it)
			case it.Size != SizeIcon:
				widgets = append(widgets, it)
			default:
				icons = append(icons, it)
			}
		}
		sortKey := func(it Item) []rune {
			name, ok := names[it.AppID]
			if !ok {
				name = it.AppID
			}
			return asciiLower(name)
		}
		sort.SliceStable(icons, func(i, j int) bool {
			return runesLess(sortKey(icons[i]), sortKey(icons[j]))
		})
		out := make([]Item, 0, len(items))
		out = append(out, widgets...)
		out = append(out, icons...)
		out = append(out, spacers...)
		return out, nil
	}
	return nil, herr.New("invalid_arrange_mode", "unknown arrange mode "+mode,
		"use widgets_first or by_name")
}

func asciiLower(s string) []rune {
	r := []rune(s)
	for i, c := range r {
		if c >= 'A' && c <= 'Z' {
			r[i] = c + ('a' - 'A')
		}
	}
	return r
}

func runesLess(a, b []rune) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// CopyForDevice returns a copy of items fit for the target device: on a phone
// xl becomes l and pinned desktop coordinates are cleared so Pack reflows
// into the 4-column phone grid; otherwise the copy keeps coordinates.
func CopyForDevice(items []Item, phone bool) []Item {
	out := clone(items)
	for i := range out {
		out[i].Size = out[i].Size.ForDevice(phone)
		if phone {
			out[i].X, out[i].Y = nil, nil
		}
	}
	return out
}
