package uikit

import "math"

// linearize decodes one 8-bit sRGB channel to linear light.
func linearize(v uint8) float64 {
	x := float64(v) / 255
	if x <= 0.04045 {
		return x / 12.92
	}
	return math.Pow((x+0.055)/1.055, 2.4)
}

// luminance is the WCAG 2 relative luminance.
func luminance(c [3]uint8) float64 {
	return 0.2126*linearize(c[0]) + 0.7152*linearize(c[1]) + 0.0722*linearize(c[2])
}

// Contrast returns the WCAG 2 contrast ratio (1 to 21) between two colours.
// The order of the arguments does not matter.
func Contrast(a, b [3]uint8) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
