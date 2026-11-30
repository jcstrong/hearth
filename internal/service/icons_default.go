package service

import (
	"context"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

// defaultIcons is the resolver used until the icon pipeline (B8) replaces it:
// an emoji in app.Icon is shown as is, everything else becomes a first letter.
type defaultIcons struct{}

func (defaultIcons) Meta(_ context.Context, app App) (IconMeta, error) {
	meta := IconMeta{Type: "glyph", Glyph: glyphFor(app.Name)}
	if isSingleEmoji(app.Icon) {
		meta.Type, meta.Emoji = "emoji", app.Icon
	}
	return meta, nil
}

func (defaultIcons) File(_ context.Context, app App, _ string) (IconFile, error) {
	return IconFile{}, herr.New("icon_not_found", "app "+app.ID+" has no icon image",
		"the app shows an emoji or its first letter; set icon.src with app_set_appearance")
}

// glyphFor builds the first-letter icon (batch plan §3.7): the hue is the
// FNV-1a 32-bit hash of the name's UTF-8 bytes mod 360. Where the formula's
// chroma would leave sRGB it is lowered to the largest chroma that fits, which
// is what a browser's gamut mapping would do.
func glyphFor(name string) Glyph {
	hue := float64(fnv1a32(name) % 360)
	return Glyph{
		Char:  firstChar(name),
		Light: GlyphColors{BG: oklchHex(0.93, 0.045, hue), FG: oklchHex(0.46, 0.11, hue)},
		Dark:  GlyphColors{BG: oklchHex(0.32, 0.045, hue), FG: oklchHex(0.86, 0.11, hue)},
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

// isSingleEmoji reports whether s is exactly one emoji (a grapheme cluster:
// base, variation selector, skin tone, ZWJ sequence, flag or keycap). It is a
// range-based approximation: it rejects text and several emoji in a row, and may
// accept an unassigned code point inside an emoji block.
func isSingleEmoji(s string) bool {
	if s == "" || len(s) > 64 || !utf8.ValidString(s) {
		return false
	}
	runes := []rune(s)
	clusters, regional := 0, 0
	afterZWJ, sawBase := false, false
	for i, r := range runes {
		switch {
		case r == 0x200D:
			if i == 0 || i == len(runes)-1 {
				return false
			}
			afterZWJ = true
			continue
		case r == 0xFE0F || r == 0x20E3 || (r >= 0x1F3FB && r <= 0x1F3FF) || (r >= 0xE0020 && r <= 0xE007F):
			if i == 0 {
				return false
			}
			continue
		case r >= 0x1F1E6 && r <= 0x1F1FF:
			regional++
			if regional%2 == 1 && !afterZWJ {
				clusters++
			}
		case isEmojiBase(r) || isKeycapBase(runes, i):
			regional = 0
			if !afterZWJ {
				clusters++
			}
		default:
			return false
		}
		sawBase = true
		afterZWJ = false
	}
	return sawBase && clusters == 1
}

func isKeycapBase(runes []rune, i int) bool {
	r := runes[i]
	if !(r >= '0' && r <= '9' || r == '#' || r == '*') {
		return false
	}
	rest := runes[i+1:]
	return len(rest) >= 1 && rest[0] == 0x20E3 || len(rest) >= 2 && rest[0] == 0xFE0F && rest[1] == 0x20E3
}

func isEmojiBase(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r == 0x00A9, r == 0x00AE, r == 0x203C, r == 0x2049, r == 0x2122, r == 0x2139,
		r >= 0x2194 && r <= 0x21AA, r >= 0x231A && r <= 0x23FF, r == 0x24C2, r >= 0x25AA && r <= 0x25FE,
		r >= 0x2600 && r <= 0x27BF, r == 0x2934, r == 0x2935, r >= 0x2B05 && r <= 0x2B55,
		r == 0x3030, r == 0x303D, r == 0x3297, r == 0x3299:
		return true
	}
	return false
}
