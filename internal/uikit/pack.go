package uikit

// Item is one entry of a layout: an app or a spacer, in display order.
// When X and Y are non-nil the block is pinned at those cell coordinates
// (falling back cleanly to auto-flow if a temporary viewport shrink puts it
// out of bounds without overwriting the saved coordinates).
type Item struct {
	Key   string `json:"key"`              // "app:<id>" or "spacer:<8 random chars>"
	Kind  string `json:"kind"`             // "app" | "spacer"
	AppID string `json:"app_id,omitempty"` // empty for spacers
	Size  Size   `json:"size"`
	X     *int   `json:"x,omitempty"`
	Y     *int   `json:"y,omitempty"`
}

// IntPtr returns a newly allocated pointer to v.
func IntPtr(v int) *int { return &v }

// EqualItems compares two item slices by value (including dereferenced X/Y).
func EqualItems(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	eqIntPtr := func(p, q *int) bool {
		if p == nil || q == nil {
			return p == q
		}
		return *p == *q
	}
	for i := range a {
		if a[i].Key != b[i].Key || a[i].Kind != b[i].Kind || a[i].AppID != b[i].AppID || a[i].Size != b[i].Size {
			return false
		}
		if !eqIntPtr(a[i].X, b[i].X) || !eqIntPtr(a[i].Y, b[i].Y) {
			return false
		}
	}
	return true
}

// Placement is where Pack puts an item, in screen grid coordinates.
type Placement struct {
	Key string `json:"key"`
	X   int    `json:"x"`
	Y   int    `json:"y"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

type cell struct{ x, y int }

// Pack places items in two phases: pinned items with valid non-overlapping
// (X, Y) coordinates inside the current grid are placed first; unpinned items
// and any pinned items pushed out of bounds by a narrower viewport or fewer
// rows then take the first free rectangle from the start (CSS dense flow). The
// result has one Placement per item, in input order. The TypeScript twin in
// web/src/grid/pack.ts must stay line-for-line equal.
func Pack(items []Item, g Grid, phone bool) []Placement {
	cols := g.Cols
	if cols < 1 {
		cols = 1
	}
	out := make([]Placement, len(items))
	pinned := make([]bool, len(items))
	occupied := make(map[cell]struct{}, len(items)*2)

	placeAt := func(idx int, key string, x, y, w, h int) {
		for dy := 0; dy < h; dy++ {
			for dx := 0; dx < w; dx++ {
				occupied[cell{x + dx, y + dy}] = struct{}{}
			}
		}
		out[idx] = Placement{Key: key, X: x, Y: y, W: w, H: h}
	}

	// Phase 1: pinned coordinates that fit inside the current grid without overlap.
	for i, it := range items {
		if it.X == nil || it.Y == nil || *it.X < 0 || *it.Y < 0 {
			continue
		}
		w, h := Dims(it.Size, phone)
		if w > cols {
			w = cols
		}
		if g.BandRows > 0 && h > g.BandRows {
			h = g.BandRows
		}
		x, y := *it.X, *it.Y
		inBounds := (g.BandRows == 0 && x+w <= cols) || (g.BandRows > 0 && y+h <= g.BandRows)
		if inBounds && fits(occupied, x, y, w, h) {
			placeAt(i, it.Key, x, y, w, h)
			pinned[i] = true
		}
	}

	// Phase 2: unpinned (and overflow) items in original order.
	for i, it := range items {
		if pinned[i] {
			continue
		}
		w, h := Dims(it.Size, phone)
		if w > cols {
			w = cols
		}
		if g.BandRows > 0 && h > g.BandRows {
			h = g.BandRows // cannot happen with the V1 sizes; keeps the loop finite
		}
		placed := false
		if g.BandRows == 0 {
			for y := 0; !placed; y++ {
				for x := 0; x+w <= cols; x++ {
					if !fits(occupied, x, y, w, h) {
						continue
					}
					placeAt(i, it.Key, x, y, w, h)
					placed = true
					break
				}
			}
			continue
		}
		for band := 0; !placed; band++ {
			base := band * cols
			for y := 0; !placed && y+h <= g.BandRows; y++ {
				for x := base; x+w <= base+cols; x++ {
					if !fits(occupied, x, y, w, h) {
						continue
					}
					placeAt(i, it.Key, x, y, w, h)
					placed = true
					break
				}
			}
			for y := 0; !placed && y+h <= g.BandRows; y++ {
				for x := base + cols - w + 1; x < base+cols; x++ {
					if !fits(occupied, x, y, w, h) {
						continue
					}
					placeAt(i, it.Key, x, y, w, h)
					placed = true
					break
				}
			}
		}
	}
	return out
}

func fits(occupied map[cell]struct{}, x, y, w, h int) bool {
	for dy := 0; dy < h; dy++ {
		for dx := 0; dx < w; dx++ {
			if _, taken := occupied[cell{x + dx, y + dy}]; taken {
				return false
			}
		}
	}
	return true
}
