package uikit

import "testing"

func TestDims(t *testing.T) {
	tests := []struct {
		size  Size
		phone bool
		w, h  int
	}{
		{SizeIcon, false, 1, 1},
		{SizeIcon, true, 1, 1},
		{SizeS, false, 2, 2},
		{SizeS, true, 2, 2},
		{SizeM, false, 4, 2},
		{SizeM, true, 4, 2},
		{SizeL, false, 4, 4},
		{SizeL, true, 4, 4},
		{SizeXL, false, 8, 4},
		{SizeXL, true, 4, 4},
		{Size("bogus"), false, 1, 1},
		{Size(""), true, 1, 1},
	}
	for _, tt := range tests {
		w, h := Dims(tt.size, tt.phone)
		if w != tt.w || h != tt.h {
			t.Errorf("Dims(%q, phone=%v) = %d×%d, want %d×%d", tt.size, tt.phone, w, h, tt.w, tt.h)
		}
	}
}

func TestSizeValid(t *testing.T) {
	for _, s := range Sizes() {
		if !s.Valid() {
			t.Errorf("%q should be valid", s)
		}
	}
	if len(Sizes()) != 5 {
		t.Errorf("want 5 sizes, got %d", len(Sizes()))
	}
	for _, s := range []Size{"", "xxl", "XL", "Icon", "2x2"} {
		if s.Valid() {
			t.Errorf("%q should be invalid", s)
		}
	}
}

func TestSizeForDevice(t *testing.T) {
	tests := []struct {
		in    Size
		phone bool
		want  Size
	}{
		{SizeXL, true, SizeL},
		{SizeXL, false, SizeXL},
		{SizeL, true, SizeL},
		{SizeIcon, true, SizeIcon},
		{SizeM, false, SizeM},
	}
	for _, tt := range tests {
		if got := tt.in.ForDevice(tt.phone); got != tt.want {
			t.Errorf("%q.ForDevice(%v) = %q, want %q", tt.in, tt.phone, got, tt.want)
		}
	}
}

func TestGridPresets(t *testing.T) {
	if GridDesktopHorizontal != (Grid{Cols: 12, BandRows: 6}) ||
		GridDesktopVertical != (Grid{Cols: 12, BandRows: 0}) ||
		GridPhone != (Grid{Cols: 4, BandRows: 0}) {
		t.Errorf("grid presets changed: %+v %+v %+v", GridDesktopHorizontal, GridDesktopVertical, GridPhone)
	}
}
