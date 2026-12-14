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

// Compaction modes.
const (
	CompactGentle = "gentle"
	CompactTight  = "tight"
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

func xOverlaps(a, b rect) bool {
	return a.x < b.x+b.w && a.x+a.w > b.x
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

const compactLookahead = 8

func compactRectsUp(rects []rect, indices []int) {
	order := make([]int, len(indices))
	copy(order, indices)
	sort.SliceStable(order, func(a, b int) bool {
		ra, rb := rects[order[a]], rects[order[b]]
		if ra.y != rb.y {
			return ra.y < rb.y
		}
		if ra.x != rb.x {
			return ra.x < rb.x
		}
		return order[a] < order[b]
	})
	placed := make([]rect, 0, len(order))
	for _, idx := range order {
		r := rects[idx]
		minY := 0
		for _, p := range placed {
			if xOverlaps(p, r) && p.y+p.h > minY {
				minY = p.y + p.h
			}
		}
		r.y = minY
		rects[idx] = r
		placed = append(placed, r)
	}
}

func compact2DGravity(rects []rect) {
	all := make([]int, len(rects))
	for i := range all {
		all[i] = i
	}
	prevX := make([]int, len(rects))
	prevY := make([]int, len(rects))
	maxRounds := len(rects)*2 + 4
	for round := 0; round < maxRounds; round++ {
		for i, r := range rects {
			prevX[i], prevY[i] = r.x, r.y
		}
		compactRectsLeft(rects, all)
		compactRectsUp(rects, all)
		changed := false
		for i, r := range rects {
			if r.x != prevX[i] || r.y != prevY[i] {
				changed = true
				break
			}
		}
		if !changed {
			break
		}
	}
}

func scoreRects(rects []rect, cols, bandRows int) int {
	if len(rects) == 0 {
		return 0
	}
	maxX, maxY := 0, 0
	for _, r := range rects {
		if r.x+r.w > maxX {
			maxX = r.x + r.w
		}
		if r.y+r.h > maxY {
			maxY = r.y + r.h
		}
	}
	horizontal := bandRows > 0
	span := maxY
	boxW, boxH := cols, maxY
	if horizontal {
		span = maxX
		boxW, boxH = maxX, bandRows
	}
	if boxW <= 0 || boxH <= 0 {
		return 0
	}

	occ := make([]bool, boxW*boxH)
	rowEnd := make([]int, boxH)
	colEnd := make([]int, boxW)
	for _, r := range rects {
		x0 := max(0, r.x)
		y0 := max(0, r.y)
		x1 := min(boxW, r.x+r.w)
		y1 := min(boxH, r.y+r.h)
		for y := y0; y < y1; y++ {
			if x1 > rowEnd[y] {
				rowEnd[y] = x1
			}
			for x := x0; x < x1; x++ {
				occ[y*boxW+x] = true
				if y1 > colEnd[x] {
					colEnd[x] = y1
				}
			}
		}
	}

	isEmpty := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < boxW && y < boxH && !occ[y*boxW+x]
	}

	interiorHoles := 0
	oddSliverHoles := 0
	for y := 0; y < boxH; y++ {
		for x := 0; x < boxW; x++ {
			if occ[y*boxW+x] {
				continue
			}
			isInterior := x < rowEnd[y]
			if !horizontal {
				isInterior = y < colEnd[x] || x < rowEnd[y]
			}
			if !isInterior {
				continue
			}
			interiorHoles++
			fits2x2 := false
			for sy := y - 1; sy <= y && !fits2x2; sy++ {
				for sx := x - 1; sx <= x && !fits2x2; sx++ {
					if isEmpty(sx, sy) && isEmpty(sx+1, sy) && isEmpty(sx, sy+1) && isEmpty(sx+1, sy+1) {
						fits2x2 = true
					}
				}
			}
			if !fits2x2 {
				oddSliverHoles++
			}
		}
	}

	raggedEdge := 0
	if horizontal {
		for y := 0; y < boxH; y++ {
			raggedEdge += maxX - rowEnd[y]
		}
	} else {
		for x := 0; x < boxW; x++ {
			raggedEdge += maxY - colEnd[x]
		}
	}

	return span*1000 + interiorHoles*80 + oddSliverHoles*120 + raggedEdge*10
}

// LayoutCompactScore returns the pure geometric compactness score of the packed
// layout (lower is better).
func LayoutCompactScore(items []Item, g Grid, phone bool) int {
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	cur := Pack(items, g, phone)
	rects := make([]rect, len(cur))
	for i, p := range cur {
		rects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
	}
	return scoreRects(rects, cols, g.BandRows)
}

func itemDims(it Item, cols, bandRows int, phone bool) (int, int) {
	w, h := Dims(it.Size, phone)
	if w > cols {
		w = cols
	}
	if bandRows > 0 && h > bandRows {
		h = bandRows
	}
	return w, h
}

func buildEvenIconCandidate(visualOrder []int, items []Item, cols, bandRows int, phone bool) []int {
	n := len(visualOrder)
	used := make([]bool, n)
	out := make([]int, 0, n)
	isIcon := func(pos int) bool {
		it := items[visualOrder[pos]]
		if it.Kind == KindSpacer {
			return false
		}
		w, h := itemDims(it, cols, bandRows, phone)
		return w == 1 && h == 1
	}

	p := 0
	for p < n {
		if used[p] {
			p++
			continue
		}
		if !isIcon(p) {
			used[p] = true
			out = append(out, visualOrder[p])
			p++
			continue
		}

		iconPositions := []int{p}
		scanned := 0
		for q := p + 1; q < n && scanned < compactLookahead && len(iconPositions) < 4; q++ {
			if used[q] {
				continue
			}
			scanned++
			if isIcon(q) {
				iconPositions = append(iconPositions, q)
			}
		}

		if len(iconPositions) >= 2 {
			takeCount := 2
			if len(iconPositions) >= 4 {
				takeCount = 4
			}
			for k := 0; k < takeCount; k++ {
				idx := iconPositions[k]
				used[idx] = true
				out = append(out, visualOrder[idx])
			}
			continue
		}

		nextPos := -1
		for q := p + 1; q < n; q++ {
			if !used[q] {
				nextPos = q
				break
			}
		}
		if nextPos >= 0 && items[visualOrder[nextPos]].Kind != KindSpacer && !isIcon(nextPos) {
			used[nextPos] = true
			out = append(out, visualOrder[nextPos])
			continue
		}

		used[p] = true
		out = append(out, visualOrder[p])
		p++
	}
	return out
}

func buildLocalAreaCandidate(visualOrder []int, items []Item, cols, bandRows int, phone bool) []int {
	out := make([]int, 0, len(visualOrder))
	for start := 0; start < len(visualOrder); start += compactLookahead {
		end := min(start+compactLookahead, len(visualOrder))
		chunk := make([]int, end-start)
		copy(chunk, visualOrder[start:end])
		sort.SliceStable(chunk, func(a, b int) bool {
			wa, ha := itemDims(items[chunk[a]], cols, bandRows, phone)
			wb, hb := itemDims(items[chunk[b]], cols, bandRows, phone)
			if wa*ha != wb*hb {
				return wa*ha > wb*hb
			}
			return ha > hb
		})
		out = append(out, chunk...)
	}
	return out
}

func packBestFitCandidate(orderIndices []int, items []Item, g Grid, phone bool) ([]Item, []rect) {
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	bandRows := g.BandRows
	horizontal := bandRows > 0

	type remEntry struct {
		origIdx int
		w, h    int
	}
	rem := make([]remEntry, len(orderIndices))
	for i, origIdx := range orderIndices {
		w, h := itemDims(items[origIdx], cols, bandRows, phone)
		rem[i] = remEntry{origIdx: origIdx, w: w, h: h}
	}

	type cell struct{ x, y int }
	occupied := make(map[cell]bool, len(items)*4)
	type placedEntry struct {
		origIdx int
		r       rect
	}
	placed := make([]placedEntry, 0, len(items))

	fits := func(x, y, w, h int) bool {
		if horizontal {
			if y+h > bandRows {
				return false
			}
		} else {
			if x+w > cols {
				return false
			}
		}
		for dy := 0; dy < h; dy++ {
			for dx := 0; dx < w; dx++ {
				if occupied[cell{x + dx, y + dy}] {
					return false
				}
			}
		}
		return true
	}

	for len(rem) > 0 {
		winLen := min(compactLookahead, len(rem))
		cx, cy := 0, 0
		foundCell := false
		if horizontal {
			for x := 0; !foundCell; x++ {
				for y := 0; y < bandRows; y++ {
					if occupied[cell{x, y}] {
						continue
					}
					for i := 0; i < winLen; i++ {
						if fits(x, y, rem[i].w, rem[i].h) {
							cx, cy = x, y
							foundCell = true
							break
						}
					}
					if foundCell {
						break
					}
				}
			}
		} else {
			for y := 0; !foundCell; y++ {
				for x := 0; x < cols; x++ {
					if occupied[cell{x, y}] {
						continue
					}
					for i := 0; i < winLen; i++ {
						if fits(x, y, rem[i].w, rem[i].h) {
							cx, cy = x, y
							foundCell = true
							break
						}
					}
					if foundCell {
						break
					}
				}
			}
		}

		maxAvailW := cols - cx
		if horizontal {
			maxAvailW = 6
		}
		maxAvailH := 4
		if horizontal {
			maxAvailH = bandRows - cy
		}
		availW := 0
		for availW < maxAvailW && !occupied[cell{cx + availW, cy}] {
			availW++
		}
		availH := 0
		for availH < maxAvailH && !occupied[cell{cx, cy + availH}] {
			availH++
		}

		bestI := -1
		bestFitScore := -1 << 30
		for i := 0; i < winLen; i++ {
			w, h := rem[i].w, rem[i].h
			if !fits(cx, cy, w, h) {
				continue
			}
			s := 0
			crossExact := w == availW
			if horizontal {
				crossExact = h == availH
			}
			if crossExact {
				s += 40
			}
			if w == availW && h == availH {
				s += 30
			}
			if w > 1 || h > 1 {
				if cx%2 == 0 && cy%2 == 0 {
					s += 20
				}
			} else {
				if cx%2 == 1 || cy%2 == 1 || availW == 1 || availH == 1 {
					s += 25
				}
			}
			crossRemEven := (availW-w)%2 == 0
			if horizontal {
				crossRemEven = (availH-h)%2 == 0
			}
			if crossRemEven {
				s += 15
			}
			s += w*h*2 - i*3
			if s > bestFitScore {
				bestFitScore = s
				bestI = i
			}
		}

		chosen := rem[bestI]
		rem = append(rem[:bestI], rem[bestI+1:]...)
		for dy := 0; dy < chosen.h; dy++ {
			for dx := 0; dx < chosen.w; dx++ {
				occupied[cell{cx + dx, cy + dy}] = true
			}
		}
		placed = append(placed, placedEntry{
			origIdx: chosen.origIdx,
			r:       rect{x: cx, y: cy, w: chosen.w, h: chosen.h},
		})
	}

	if horizontal {
		rects := make([]rect, len(placed))
		order := make([]int, len(placed))
		for i, p := range placed {
			rects[i] = p.r
			order[i] = i
		}
		compact2DGravity(rects)
		sort.SliceStable(order, func(a, b int) bool {
			ra, rb := rects[order[a]], rects[order[b]]
			if ra.y != rb.y {
				return ra.y < rb.y
			}
			if ra.x != rb.x {
				return ra.x < rb.x
			}
			return placed[order[a]].origIdx < placed[order[b]].origIdx
		})
		outItems := make([]Item, len(placed))
		outRects := make([]rect, len(placed))
		for i, idx := range order {
			it := items[placed[idx].origIdx]
			it.X = IntPtr(rects[idx].x)
			it.Y = IntPtr(rects[idx].y)
			outItems[i] = it
			outRects[i] = rects[idx]
		}
		return outItems, outRects
	}

	sort.SliceStable(placed, func(a, b int) bool {
		ra, rb := placed[a].r, placed[b].r
		if ra.y != rb.y {
			return ra.y < rb.y
		}
		if ra.x != rb.x {
			return ra.x < rb.x
		}
		return placed[a].origIdx < placed[b].origIdx
	})
	outItems := make([]Item, len(placed))
	for i, p := range placed {
		it := items[p.origIdx]
		it.X, it.Y = nil, nil
		outItems[i] = it
	}
	verifiedPack := Pack(outItems, g, phone)
	outRects := make([]rect, len(verifiedPack))
	for i, p := range verifiedPack {
		outRects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
	}
	return outItems, outRects
}

// CompactFill runs conservative shape-preserving compaction (CompactGentle).
// The boolean reports whether any block moved visually.
func CompactFill(items []Item, g Grid, phone bool) ([]Item, bool) {
	return CompactFillMode(items, g, phone, CompactGentle)
}

// CompactFillMode runs one-click compaction in CompactGentle or CompactTight
// mode. The boolean reports whether any block moved (and in tight mode,
// strictly improved the geometric compactness score).
func CompactFillMode(items []Item, g Grid, phone bool, mode string) ([]Item, bool) {
	if len(items) == 0 {
		return clone(items), false
	}
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	bandRows := g.BandRows
	cur := Pack(items, g, phone)

	if mode != CompactTight {
		if bandRows == 0 {
			if !HasPinnedCoords(items) {
				return clone(items), false
			}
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

		rects := make([]rect, len(cur))
		order := make([]int, len(cur))
		for i, p := range cur {
			rects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
			order[i] = i
		}
		compact2DGravity(rects)
		moved := false
		for i, r := range rects {
			if r.x != cur[i].X || r.y != cur[i].Y {
				moved = true
				break
			}
		}
		if !moved {
			return clone(items), false
		}
		sort.SliceStable(order, func(a, b int) bool {
			ra, rb := rects[order[a]], rects[order[b]]
			if ra.y != rb.y {
				return ra.y < rb.y
			}
			if ra.x != rb.x {
				return ra.x < rb.x
			}
			return order[a] < order[b]
		})
		out := make([]Item, len(items))
		for i, idx := range order {
			it := items[idx]
			it.X = IntPtr(rects[idx].x)
			it.Y = IntPtr(rects[idx].y)
			out[i] = it
		}
		return out, true
	}

	// CompactTight
	origByKey := make(map[string]Placement, len(cur))
	curRects := make([]rect, len(cur))
	visualOrder := make([]int, len(cur))
	for i, p := range cur {
		origByKey[p.Key] = p
		curRects[i] = rect{x: p.X, y: p.Y, w: p.W, h: p.H}
		visualOrder[i] = i
	}
	baseGeo := scoreRects(curRects, cols, bandRows)

	sort.SliceStable(visualOrder, func(a, b int) bool {
		pa, pb := cur[visualOrder[a]], cur[visualOrder[b]]
		if bandRows > 0 {
			if pa.X != pb.X {
				return pa.X < pb.X
			}
			if pa.Y != pb.Y {
				return pa.Y < pb.Y
			}
			return visualOrder[a] < visualOrder[b]
		}
		if pa.Y != pb.Y {
			return pa.Y < pb.Y
		}
		if pa.X != pb.X {
			return pa.X < pb.X
		}
		return visualOrder[a] < visualOrder[b]
	})

	candidatesOrder := [][]int{
		visualOrder,
		buildEvenIconCandidate(visualOrder, items, cols, bandRows, phone),
		buildLocalAreaCandidate(visualOrder, items, cols, bandRows, phone),
	}

	var bestItems []Item
	bestGeo := baseGeo
	bestDisp := 1 << 30

	for _, candOrder := range candidatesOrder {
		candItems, candRects := packBestFitCandidate(candOrder, items, g, phone)
		candGeo := scoreRects(candRects, cols, bandRows)
		if candGeo >= baseGeo {
			continue
		}
		disp := 0
		for i, it := range candItems {
			if prev, ok := origByKey[it.Key]; ok {
				dx := candRects[i].x - prev.X
				if dx < 0 {
					dx = -dx
				}
				dy := candRects[i].y - prev.Y
				if dy < 0 {
					dy = -dy
				}
				disp += dx + dy
			}
		}
		if candGeo < bestGeo || (candGeo == bestGeo && disp < bestDisp) {
			bestGeo = candGeo
			bestDisp = disp
			bestItems = candItems
		}
	}

	if bestItems == nil {
		return clone(items), false
	}
	return bestItems, true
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
