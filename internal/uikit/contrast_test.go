package uikit

import (
	"math"
	"testing"
)

func TestContrast(t *testing.T) {
	white := [3]uint8{255, 255, 255}
	black := [3]uint8{0, 0, 0}
	tests := []struct {
		name string
		a, b [3]uint8
		want float64
		tol  float64
	}{
		{"black on white", black, white, 21, 0.001},
		{"white on black (order does not matter)", white, black, 21, 0.001},
		{"same colour", [3]uint8{120, 30, 200}, [3]uint8{120, 30, 200}, 1, 1e-9},
		{"#777777 on white is just under AA", [3]uint8{0x77, 0x77, 0x77}, white, 4.48, 0.02},
		{"#767676 on white just passes AA", [3]uint8{0x76, 0x76, 0x76}, white, 4.54, 0.02},
		{"ink accent on white (visual direction §4.4: 16.1)", [3]uint8{0x23, 0x21, 0x1E}, white, 16.1, 0.2},
		{"celadon accent on white (5.8)", [3]uint8{0x2E, 0x71, 0x5E}, white, 5.8, 0.1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Contrast(tt.a, tt.b); math.Abs(got-tt.want) > tt.tol {
				t.Errorf("Contrast = %v, want %v ±%v", got, tt.want, tt.tol)
			}
		})
	}
}
