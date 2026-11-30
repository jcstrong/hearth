package icons

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// The first-letter fallback. Kept byte-for-byte in sync with
// internal/service/icons_default.go (batch plan §3.7): the hue is the FNV-1a
// 32-bit hash of the name's UTF-8 bytes mod 360, and a chroma that would
// leave sRGB is lowered to the largest chroma that fits — the same gamut
// mapping a browser does.

func glyphFor(name string) service.Glyph {
	hue := float64(fnv1a32(name) % 360)
	return service.Glyph{
		Char:  firstChar(name),
		Light: service.GlyphColors{BG: oklchHex(0.93, 0.045, hue), FG: oklchHex(0.46, 0.11, hue)},
		Dark:  service.GlyphColors{BG: oklchHex(0.32, 0.045, hue), FG: oklchHex(0.86, 0.11, hue)},
	}
}

func fnv1a32(s string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(s); i++ {
		h ^= uint32(s[i])
		h *= 16777619
	}
	return h
}

// firstChar is the first non-space character of name, upper-cased when ASCII.
func firstChar(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsSpace(r) {
			continue
		}
		if r >= 'a' && r <= 'z' {
			r -= 'a' - 'A'
		}
		return string(r)
	}
	return "?"
}

func oklchHex(l, c, h float64) string {
	if m := uikit.MaxChroma(l, h); c > m {
		c = m
	}
	rgb, _ := uikit.OKLCH(l, c, h)
	return fmt.Sprintf("#%02X%02X%02X", rgb[0], rgb[1], rgb[2])
}
