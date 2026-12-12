package uikit

// Size is a block size on the home screen grid.
type Size string

const (
	SizeIcon Size = "icon" // 1×1
	SizeS    Size = "s"    // 2×2
	SizeM    Size = "m"    // 4×2
	SizeL    Size = "l"    // 4×4
	SizeXL   Size = "xl"   // 6×4, phones treat it as l
)

// Grid describes the board. BandRows is 0 for a vertical flow (no bands).
type Grid struct {
	Cols     int `json:"cols"`
	BandRows int `json:"band_rows"`
}

// The four boards Hearth lays out. A tablet in portrait shows
// desktop-vertical on 8 columns instead of its 12; the packing is the same,
// only the grid differs, so the front end passes an 8-column Grid there.
var (
	GridDesktopHorizontal = Grid{Cols: 12, BandRows: 6}
	GridDesktopVertical   = Grid{Cols: 12, BandRows: 0}
	GridPhone             = Grid{Cols: 4, BandRows: 0}
	GridPhoneHorizontal   = Grid{Cols: 8, BandRows: 4}
)

// TabletCols is the number of columns desktop-vertical is packed on when a
// tablet holds it upright. 8 divides icon/s/m/l (1, 2, 4) and fits xl
// (6 columns, leaving 2 columns for s/icons), keeping the cell near the phone's.
const TabletCols = 8

// GridOnTabletPortrait is the grid a layout is packed with on a tablet held
// upright: desktop-vertical narrows to TabletCols, every other layout keeps
// its own grid.
func GridOnTabletPortrait(g Grid) Grid {
	if g.BandRows == 0 && g.Cols == GridDesktopVertical.Cols {
		return Grid{Cols: TabletCols, BandRows: 0}
	}
	return g
}

// Sizes lists every valid size from smallest to largest.
func Sizes() []Size { return []Size{SizeIcon, SizeS, SizeM, SizeL, SizeXL} }

// Valid reports whether s is one of the five sizes.
func (s Size) Valid() bool {
	switch s {
	case SizeIcon, SizeS, SizeM, SizeL, SizeXL:
		return true
	}
	return false
}

// Dims returns the width and height of a size in grid cells. On a phone xl
// counts as l. An unknown size is treated as icon.
func Dims(s Size, phone bool) (w, h int) {
	switch s {
	case SizeS:
		return 2, 2
	case SizeM:
		return 4, 2
	case SizeL:
		return 4, 4
	case SizeXL:
		if phone {
			return 4, 4
		}
		return 6, 4
	}
	return 1, 1
}

// ForDevice returns the size actually shown on the device: xl becomes l on a phone.
func (s Size) ForDevice(phone bool) Size {
	if phone && s == SizeXL {
		return SizeL
	}
	return s
}
