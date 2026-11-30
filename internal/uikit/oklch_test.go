package uikit

import (
	"math"
	"testing"
)

func near(a, b [3]uint8, tol int) bool {
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < -tol || d > tol {
			return false
		}
	}
	return true
}

func TestOKLCH(t *testing.T) {
	tests := []struct {
		name    string
		l, c, h float64
		want    [3]uint8
		inGamut bool
	}{
		{"white", 1, 0, 0, [3]uint8{255, 255, 255}, true},
		{"black", 0, 0, 0, [3]uint8{0, 0, 0}, true},
		{"mid grey", 0.5, 0, 0, [3]uint8{99, 99, 99}, true},
		{"hue is ignored without chroma", 0.5, 0, 200, [3]uint8{99, 99, 99}, true},
		{"ink tonal canvas (spec §3.7)", 0.935, 0.006, 75, [3]uint8{0xEC, 0xE9, 0xE5}, true},
		{"ink text t1 (spec §3.7)", 0.24, 0.0072, 75, [3]uint8{0x21, 0x1F, 0x1C}, true},
		{"celadon light accent (visual direction §4.4)", 0.50, 0.075, 172, [3]uint8{0x2E, 0x71, 0x5E}, true},
		{"ultramarine light accent", 0.47, 0.19, 266, [3]uint8{0x28, 0x4C, 0xC3}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := OKLCH(tt.l, tt.c, tt.h)
			if ok != tt.inGamut {
				t.Errorf("inGamut = %v, want %v", ok, tt.inGamut)
			}
			if !near(got, tt.want, 1) {
				t.Errorf("OKLCH(%v %v %v) = %v, want %v ±1", tt.l, tt.c, tt.h, got, tt.want)
			}
		})
	}
}

func TestOKLCHOutOfGamut(t *testing.T) {
	tests := []struct {
		name    string
		l, c, h float64
	}{
		{"far too much chroma", 0.5, 0.4, 150},
		{"near white with chroma", 0.95, 0.15, 60},
		{"near black with chroma", 0.05, 0.2, 100},
		{"NaN lightness", math.NaN(), 0, 0},
		{"infinite chroma", 0.5, math.Inf(1), 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, ok := OKLCH(tt.l, tt.c, tt.h); ok {
				t.Errorf("OKLCH(%v %v %v) reported in gamut", tt.l, tt.c, tt.h)
			}
		})
	}
}

func TestMaxChroma(t *testing.T) {
	tests := []struct {
		name string
		l, h float64
	}{
		{"mid blue", 0.5, 262},
		{"mid red", 0.6, 27},
		{"light yellow", 0.9, 100},
		{"dark green", 0.3, 150},
		{"near white", 0.99, 75},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := MaxChroma(tt.l, tt.h)
			if c <= 0 {
				t.Fatalf("MaxChroma(%v, %v) = %v, want > 0", tt.l, tt.h, c)
			}
			if _, ok := OKLCH(tt.l, c, tt.h); !ok {
				t.Errorf("chroma %v should be inside the gamut", c)
			}
			if _, ok := OKLCH(tt.l, c+0.01, tt.h); ok {
				t.Errorf("chroma %v should be outside the gamut", c+0.01)
			}
		})
	}
	if c := MaxChroma(0.5, 262); c < 0.1 {
		t.Errorf("a mid blue should allow a strong chroma, got %v", c)
	}
	if c := MaxChroma(0.95, 60); c >= 0.15 {
		t.Errorf("near white must allow far less than 0.15, got %v", c)
	}
	for _, l := range []float64{0, 1, -0.5, 1.5, math.NaN()} {
		if c := MaxChroma(l, 100); c != 0 {
			t.Errorf("MaxChroma(%v, 100) = %v, want 0", l, c)
		}
	}
}
