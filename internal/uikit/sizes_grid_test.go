package uikit

import "testing"

// TestGridOnTabletPortrait: a tablet held upright packs desktop-vertical on 8
// columns; every other layout keeps the grid it was given.
func TestGridOnTabletPortrait(t *testing.T) {
	cases := []struct {
		name string
		in   Grid
		want Grid
	}{
		{"desktop-vertical narrows", GridDesktopVertical, Grid{Cols: TabletCols, BandRows: 0}},
		{"horizontal keeps its bands", GridDesktopHorizontal, GridDesktopHorizontal},
		{"phone keeps 4", GridPhone, GridPhone},
		{"sideways phone keeps 8x4", GridPhoneHorizontal, GridPhoneHorizontal},
	}
	for _, c := range cases {
		if got := GridOnTabletPortrait(c.in); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// 8 columns fit every block width on a tablet, xl included, and divide icon/s/m/l.
	for _, s := range Sizes() {
		w, _ := Dims(s, false)
		if w > TabletCols {
			t.Errorf("a %s block (%d columns) exceeds %d columns", s, w, TabletCols)
		}
		if s != SizeXL && TabletCols%w != 0 {
			t.Errorf("a %s block (%d columns) does not divide %d columns", s, w, TabletCols)
		}
	}
}

// TestModes: night is one of the concrete modes and is drawn dark.
func TestModes(t *testing.T) {
	if len(Modes()) != 3 || Modes()[2] != ModeNight {
		t.Fatalf("modes = %v", Modes())
	}
	if ModeLight.Dark() || !ModeDark.Dark() || !ModeNight.Dark() {
		t.Error("light is light; dark and night are dark")
	}
}
