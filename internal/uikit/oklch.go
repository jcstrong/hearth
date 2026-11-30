// Package uikit holds the pure functions behind the Hearth home screen:
// theme tokens (OKLCH → sRGB), palette validation, size table and the layout
// packing algorithm. It has no database or network dependency.
package uikit

import "math"

// gamutEps absorbs floating point noise at the edges of the sRGB cube, so that
// oklch(1 0 0) is not reported as out of gamut because R came out as
// 1.0000000000000002.
const gamutEps = 1e-5

// OKLCH converts an OKLCH colour (L in [0,1], chroma, hue in degrees) to 8-bit
// sRGB using Björn Ottosson's matrices. Channels outside [0,1] are clamped for
// the returned value and inGamut is false.
func OKLCH(l, c, h float64) (rgb [3]uint8, inGamut bool) {
	if math.IsNaN(l) || math.IsNaN(c) || math.IsNaN(h) || math.IsInf(l, 0) || math.IsInf(c, 0) || math.IsInf(h, 0) {
		return [3]uint8{}, false
	}
	hr := h * math.Pi / 180
	a := c * math.Cos(hr)
	b := c * math.Sin(hr)

	l_ := l + 0.3963377774*a + 0.2158037573*b
	m_ := l - 0.1055613458*a - 0.0638541728*b
	s_ := l - 0.0894841775*a - 1.2914855480*b
	lc, mc, sc := l_*l_*l_, m_*m_*m_, s_*s_*s_

	lin := [3]float64{
		4.0767416621*lc - 3.3077115913*mc + 0.2309699292*sc,
		-1.2684380046*lc + 2.6097574011*mc - 0.3413193965*sc,
		-0.0041960863*lc - 0.7034186147*mc + 1.7076147010*sc,
	}
	inGamut = true
	for i, x := range lin {
		if x < -gamutEps || x > 1+gamutEps {
			inGamut = false
		}
		rgb[i] = encode8(x)
	}
	return rgb, inGamut
}

// encode8 applies the sRGB transfer function and quantises to round(x×255).
func encode8(x float64) uint8 {
	var v float64
	if x <= 0.0031308 {
		v = 12.92 * x
	} else {
		v = 1.055*math.Pow(x, 1/2.4) - 0.055
	}
	if v < 0 {
		v = 0
	}
	if v > 1 {
		v = 1
	}
	return uint8(math.Round(v * 255))
}

// MaxChroma returns the largest chroma that stays inside sRGB at lightness l
// and hue h (degrees), found by bisection. It is 0 at l <= 0 or l >= 1.
func MaxChroma(l, h float64) float64 {
	if math.IsNaN(l) || math.IsNaN(h) || l <= 0 || l >= 1 {
		return 0
	}
	lo, hi := 0.0, 0.5
	if _, ok := OKLCH(l, hi, h); ok {
		return hi
	}
	for i := 0; i < 40; i++ {
		mid := (lo + hi) / 2
		if _, ok := OKLCH(l, mid, h); ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}
