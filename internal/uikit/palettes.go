package uikit

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
)

// Limits enforced by ValidatePalette.
const (
	MaxNeutralChroma = 0.02
	MaxAccentChroma  = 0.2

	minTextContrast   = 4.5 // t1 / t2 on card, on-accent on accent
	minAccentContrast = 3.0 // accent on card
	statusHueGap      = 20.0
	statusMinChroma   = 0.08
)

// Status colour hues (ok / warn / bad) an accent should stay away from.
var statusHues = []struct {
	name string
	hue  float64
}{{"ok", 152}, {"warn", 78}, {"bad", 27}}

// BuiltinPalettes returns the four built-in schemes (ink, celadon, ultramarine,
// dusk) followed by the three built-in neutrals (warm, pure, cool). Parameters
// match docs/design/sandbox.html and docs/design/uikit-spec.md §3.7.
func BuiltinPalettes() []Palette {
	return []Palette{
		{ID: "ink", Name: "纸墨", Kind: KindScheme, Builtin: true,
			Neutral: Neutral{Hue: 75, Chroma: 0.006},
			Accent:  &Accent{Hue: 75, Chroma: 0.006, LightL: 0.25, DarkL: 0.93}},
		{ID: "celadon", Name: "青瓷", Kind: KindScheme, Builtin: true,
			Neutral: Neutral{Hue: 170, Chroma: 0.005},
			Accent:  &Accent{Hue: 172, Chroma: 0.075, LightL: 0.50, DarkL: 0.82}},
		{ID: "ultramarine", Name: "群青", Kind: KindScheme, Builtin: true,
			Neutral: Neutral{Hue: 262, Chroma: 0.006},
			Accent:  &Accent{Hue: 266, Chroma: 0.19, ChromaDark: 0.12, LightL: 0.47, DarkL: 0.75}},
		{ID: "dusk", Name: "暮紫", Kind: KindScheme, Builtin: true,
			Neutral: Neutral{Hue: 300, Chroma: 0.004},
			Accent:  &Accent{Hue: 300, Chroma: 0.12, ChromaDark: 0.09, LightL: 0.49, DarkL: 0.77}},
		{ID: "warm", Name: "暖", Kind: KindNeutral, Builtin: true, Neutral: Neutral{Hue: 75, Chroma: 0.006}},
		{ID: "pure", Name: "中", Kind: KindNeutral, Builtin: true, Neutral: Neutral{Hue: 0, Chroma: 0}},
		{ID: "cool", Name: "冷", Kind: KindNeutral, Builtin: true, Neutral: Neutral{Hue: 250, Chroma: 0.008}},
	}
}

func inRange(x, lo, hi float64) bool { return x >= lo && x <= hi } // false for NaN

func rangeErr(msg, hint string) error {
	return herr.New("palette_out_of_range", msg, hint)
}

// ValidatePalette checks a palette in this order: kind and ranges
// (palette_out_of_range), sRGB gamut (color_out_of_gamut), contrast
// (contrast_too_low). It builds the tokens for every card style in all three
// modes, so the contrast it checks is the worst case: t1 and t2 against card ≥ 4.5,
// on-accent against accent ≥ 4.5, accent against card ≥ 3. A neutral-only
// palette is checked together with the ink accent. An accent whose hue is within
// 20° of a status colour and whose chroma exceeds 0.08 only produces the warning
// accent_near_status. err is a *herr.Error.
func ValidatePalette(p Palette) (warnings []string, err error) {
	if p.Kind != KindScheme && p.Kind != KindNeutral {
		return nil, rangeErr(fmt.Sprintf("palette kind %q is invalid", p.Kind), "kind must be scheme or neutral")
	}
	if !inRange(p.Neutral.Hue, 0, 360) || p.Neutral.Hue >= 360 {
		return nil, rangeErr(fmt.Sprintf("neutral hue %v is out of range", p.Neutral.Hue), "neutral hue must be in [0, 360)")
	}
	if !inRange(p.Neutral.Chroma, 0, MaxNeutralChroma) {
		return nil, rangeErr(fmt.Sprintf("neutral chroma %v is out of range", p.Neutral.Chroma),
			fmt.Sprintf("neutral chroma must be ≤ %v", MaxNeutralChroma))
	}

	var acc Accent
	if p.Kind == KindScheme {
		if p.Accent == nil {
			return nil, rangeErr("a scheme palette needs an accent", "pass accent{hue, chroma, light_l, dark_l}")
		}
		acc = *p.Accent
		if !inRange(acc.Hue, 0, 360) || acc.Hue >= 360 {
			return nil, rangeErr(fmt.Sprintf("accent hue %v is out of range", acc.Hue), "accent hue must be in [0, 360)")
		}
		if !inRange(acc.Chroma, 0, MaxAccentChroma) {
			return nil, rangeErr(fmt.Sprintf("accent chroma %v is out of range", acc.Chroma),
				fmt.Sprintf("accent chroma must be ≤ %v", MaxAccentChroma))
		}
		if !inRange(acc.ChromaDark, 0, MaxAccentChroma) {
			return nil, rangeErr(fmt.Sprintf("accent chroma_dark %v is out of range", acc.ChromaDark),
				fmt.Sprintf("accent chroma_dark must be ≤ %v", MaxAccentChroma))
		}
		if !inRange(acc.LightL, 0, 1) {
			return nil, rangeErr(fmt.Sprintf("accent light_l %v is out of range", acc.LightL), "accent light_l must be in [0, 1]")
		}
		if !inRange(acc.DarkL, 0, 1) {
			return nil, rangeErr(fmt.Sprintf("accent dark_l %v is out of range", acc.DarkL), "accent dark_l must be in [0, 1]")
		}
	} else {
		acc = *BuiltinPalettes()[0].Accent
	}

	// Gamut: every colour any card style or mode would use.
	for _, card := range []Card{CardRaised, CardOutline, CardTonal} {
		for _, mode := range Modes() {
			b := &tokenBuilder{n: p.Neutral, acc: acc, card: card, mode: mode}
			b.build()
			if len(b.oog) > 0 {
				c := b.oog[0]
				maxC := math.Floor(MaxChroma(c.l, c.h)*1000) / 1000
				return nil, herr.New("color_out_of_gamut",
					fmt.Sprintf("oklch(%s %s %s) is outside sRGB", fnum(c.l, 3), fnum(c.c, 3), fnum(c.h, 1)),
					fmt.Sprintf("at L=%s h=%s the max chroma is %s", fnum(c.l, 3), fnum(c.h, 1), fnum(maxC, 3)))
			}
		}
	}

	// Contrast.
	var msgs, hints []string
	for _, mode := range Modes() {
		text, accentFails := contrastFails(p.Neutral, acc, mode)
		if len(text) > 0 {
			msgs = append(msgs, text...)
			hints = append(hints, "lower neutral.chroma; text contrast depends on the neutral only")
		}
		if p.Kind == KindScheme && len(accentFails) > 0 {
			msgs = append(msgs, accentFails...)
			hints = append(hints, accentHint(p.Neutral, acc, mode))
		}
	}
	if len(msgs) > 0 {
		return nil, herr.New("contrast_too_low", "contrast too low: "+strings.Join(msgs, "; "), strings.Join(hints, "; "))
	}

	if p.Kind == KindScheme {
		maxChroma := math.Max(acc.Chroma, acc.chromaDark())
		if maxChroma > statusMinChroma {
			for _, s := range statusHues {
				if hueDistance(acc.Hue, s.hue) < statusHueGap {
					warnings = append(warnings, fmt.Sprintf(
						"accent_near_status: accent hue %s° is within %v° of the %s status colour (%v°) and may be mistaken for it",
						fnum(acc.Hue, 1), statusHueGap, s.name, s.hue))
				}
			}
		}
	}
	return warnings, nil
}

func hueDistance(a, b float64) float64 {
	d := math.Abs(math.Mod(a-b, 360))
	if d > 180 {
		d = 360 - d
	}
	return d
}

func fnum(x float64, decimals int) string {
	p := math.Pow10(decimals)
	return strconv.FormatFloat(math.Round(x*p)/p, 'f', -1, 64)
}

func parseHex(s string) [3]uint8 {
	var rgb [3]uint8
	if len(s) == 7 && s[0] == '#' {
		for i := 0; i < 3; i++ {
			v, _ := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
			rgb[i] = uint8(v)
		}
	}
	return rgb
}

// contrastFails evaluates the contrast rules over all card styles for one mode
// and returns what failed: text (t1, t2 on card) and accent (on-accent on accent,
// accent on card) separately, because only the latter can be fixed by moving the
// accent lightness.
func contrastFails(n Neutral, acc Accent, mode Mode) (text, accent []string) {
	for _, card := range []Card{CardRaised, CardOutline, CardTonal} {
		b := &tokenBuilder{n: n, acc: acc, card: card, mode: mode}
		ts := b.build()
		cardC := parseHex(ts["card"])
		where := fmt.Sprintf("(%s, %s card)", mode, card)
		for _, k := range []string{"t1", "t2"} {
			if r := Contrast(parseHex(ts[k]), cardC); r < minTextContrast {
				text = append(text, fmt.Sprintf("%s on card %.2f < %.1f %s", k, r, minTextContrast, where))
			}
		}
		acc3 := parseHex(ts["accent"])
		if r := Contrast(parseHex(ts["on-accent"]), acc3); r < minTextContrast {
			accent = append(accent, fmt.Sprintf("on-accent on accent %.2f < %.1f %s", r, minTextContrast, where))
		}
		if r := Contrast(acc3, cardC); r < minAccentContrast {
			accent = append(accent, fmt.Sprintf("accent on card %.2f < %.1f %s", r, minAccentContrast, where))
		}
	}
	return text, accent
}

// accentHint bisects for the nearest accent lightness that satisfies the accent
// contrast rules: light mode needs a darker accent, the dark modes a lighter one.
func accentHint(n Neutral, acc Accent, mode Mode) string {
	light := mode == ModeLight
	field, dir := "accent.light_l", "lower"
	if !light {
		field, dir = "accent.dark_l", "higher"
	}
	ok := func(l float64) bool {
		a := acc
		if light {
			a.LightL = l
		} else {
			a.DarkL = l
		}
		_, fails := contrastFails(n, a, mode)
		return len(fails) == 0
	}
	var found float64
	if light {
		if !ok(0) {
			return "contrast cannot be met by changing " + field
		}
		lo, hi := 0.0, acc.LightL // lo passes, hi fails
		for i := 0; i < 30; i++ {
			mid := (lo + hi) / 2
			if ok(mid) {
				lo = mid
			} else {
				hi = mid
			}
		}
		found = math.Floor(lo*100) / 100
		for found > 0 && !ok(found) {
			found -= 0.01
		}
	} else {
		if !ok(1) {
			return "contrast cannot be met by changing " + field
		}
		lo, hi := acc.DarkL, 1.0 // lo fails, hi passes
		for i := 0; i < 30; i++ {
			mid := (lo + hi) / 2
			if ok(mid) {
				hi = mid
			} else {
				lo = mid
			}
		}
		found = math.Ceil(hi*100) / 100
		for found < 1 && !ok(found) {
			found += 0.01
		}
	}
	hint := fmt.Sprintf("set %s to %s or %s", field, fnum(found, 2), dir)
	chroma := acc.Chroma
	if !light {
		chroma = acc.chromaDark()
	}
	if _, inGamut := OKLCH(found, chroma, acc.Hue); !inGamut {
		hint += fmt.Sprintf(" and lower the chroma to ≤ %s (max at L=%s)",
			fnum(math.Floor(MaxChroma(found, acc.Hue)*1000)/1000, 3), fnum(found, 2))
	}
	return hint
}
