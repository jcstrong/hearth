package icons

import (
	"unicode/utf8"
)

// isSingleEmoji reports whether s is exactly one emoji. Copied from
// internal/service/icons_default.go so this package classifies icon
// references (icon_def.src, app.icon) exactly like the service layer does;
// keep the two in sync.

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
