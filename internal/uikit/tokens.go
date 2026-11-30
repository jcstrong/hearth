package uikit

import (
	"fmt"
	"strconv"

	"github.com/jcstrong/hearth/internal/herr"
)

// Mode is a concrete colour mode. The user-facing "system" mode is resolved by
// the browser between light and dark only, so Tokens is called once per Mode.
type Mode string

const (
	ModeLight Mode = "light"
	ModeDark  Mode = "dark"
	// ModeNight is a pure black canvas for OLED screens. It is chosen by hand:
	// "system" never resolves to it.
	ModeNight Mode = "night"
)

// Modes lists every concrete mode, in the order the theme ships its tokens.
func Modes() []Mode { return []Mode{ModeLight, ModeDark, ModeNight} }

// Dark reports whether the mode is one of the two dark looks (scrollbars,
// form controls and iframes should be drawn dark).
func (m Mode) Dark() bool { return m != ModeLight }

// Card is the card style.
type Card string

const (
	CardRaised  Card = "raised"
	CardOutline Card = "outline"
	CardTonal   Card = "tonal"
)

// Theme parameter ranges (visual direction §4.2).
const (
	RadiusMin, RadiusMax = 8, 32
	GapMin, GapMax       = 8, 24
)

// Neutral is the tint of the greys: hue in degrees, OKLCH chroma.
type Neutral struct {
	Hue    float64 `json:"hue"`
	Chroma float64 `json:"chroma"`
}

// Accent is the interactive colour. ChromaDark is the chroma used in dark mode;
// 0 means "same as Chroma".
type Accent struct {
	Hue        float64 `json:"hue"`
	Chroma     float64 `json:"chroma"`
	ChromaDark float64 `json:"chroma_dark,omitempty"`
	LightL     float64 `json:"light_l"`
	DarkL      float64 `json:"dark_l"`
}

func (a Accent) chromaDark() float64 {
	if a.ChromaDark == 0 {
		return a.Chroma
	}
	return a.ChromaDark
}

// Palette is a colour scheme (neutral + accent) or a neutral on its own.
type Palette struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"` // "scheme" | "neutral"
	Builtin bool    `json:"builtin"`
	Neutral Neutral `json:"neutral"`
	Accent  *Accent `json:"accent,omitempty"` // schemes only
}

// Palette kinds.
const (
	KindScheme  = "scheme"
	KindNeutral = "neutral"
)

// ThemeParams is the set of knobs the user and agents can turn.
type ThemeParams struct {
	Scheme   string `json:"scheme"`
	Neutral  string `json:"neutral"` // "auto" or a neutral palette id
	Card     Card   `json:"card"`
	Radius   int    `json:"radius"`
	Gap      int    `json:"gap"`
	Icons    string `json:"icons"`               // "color" | "mono"
	Mode     string `json:"mode"`                // "light" | "dark" | "night" | "system"
	Flow     string `json:"flow"`                // "horizontal" | "vertical"
	BandRows int    `json:"band_rows,omitempty"` // 0 = adaptive (4..8), or fixed 4..8
}

// NeutralAuto makes the neutral follow the scheme.
const NeutralAuto = "auto"

// TokenSet maps a CSS variable name (without the leading "--") to its value.
type TokenSet map[string]string

// PaletteSource looks palettes up by id. Tokens also consults the built-in
// palettes, so a source only needs to know the custom ones.
type PaletteSource interface {
	Palette(id string) (Palette, bool)
}

func lookupPalette(src PaletteSource, id string) (Palette, bool) {
	if src != nil {
		if p, ok := src.Palette(id); ok {
			return p, true
		}
	}
	for _, p := range BuiltinPalettes() {
		if p.ID == id {
			return p, true
		}
	}
	return Palette{}, false
}

// ValidateTheme checks every field of p against its allowed values. Mode may be
// "system" here. The error is a *herr.Error with code theme_out_of_range.
func ValidateTheme(p ThemeParams) error {
	if err := validateLook(p); err != nil {
		return err
	}
	switch p.Icons {
	case "color", "mono":
	default:
		return herr.New("theme_out_of_range", "icons must be color or mono", "use icons=color or icons=mono")
	}
	switch p.Mode {
	case "light", "dark", "night", "system":
	default:
		return herr.New("theme_out_of_range", "mode must be light, dark, night or system",
			"use mode=light, dark, night or system")
	}
	switch p.Flow {
	case "horizontal", "vertical":
	default:
		return herr.New("theme_out_of_range", "flow must be horizontal or vertical", "use flow=horizontal or vertical")
	}
	if p.BandRows != 0 && (p.BandRows < 4 || p.BandRows > 8) {
		return herr.New("theme_out_of_range", fmt.Sprintf("band_rows %d is out of range", p.BandRows), "band_rows must be 0 (adaptive) or 4–8")
	}
	return nil
}

// validateLook checks the fields Tokens depends on.
func validateLook(p ThemeParams) error {
	switch p.Card {
	case CardRaised, CardOutline, CardTonal:
	default:
		return herr.New("theme_out_of_range", fmt.Sprintf("unknown card style %q", p.Card),
			"use one of raised, outline, tonal")
	}
	if p.Radius < RadiusMin || p.Radius > RadiusMax {
		return herr.New("theme_out_of_range", fmt.Sprintf("radius %d is out of range", p.Radius),
			fmt.Sprintf("radius must be %d–%d", RadiusMin, RadiusMax))
	}
	if p.Gap < GapMin || p.Gap > GapMax {
		return herr.New("theme_out_of_range", fmt.Sprintf("gap %d is out of range", p.Gap),
			fmt.Sprintf("gap must be %d–%d", GapMin, GapMax))
	}
	return nil
}

// Tokens builds the semantic CSS tokens for one mode. Opaque colours are
// "#RRGGBB" (upper case), translucent ones "rgba(r, g, b, a)"; the browser
// never does colour maths (batch plan D4, formulas in §3.7).
func Tokens(p ThemeParams, src PaletteSource, m Mode) (TokenSet, error) {
	if m != ModeLight && m != ModeDark && m != ModeNight {
		return nil, herr.New("theme_out_of_range", fmt.Sprintf("mode %q is not a concrete mode", m),
			"call Tokens once each with light, dark and night; the browser resolves system")
	}
	if err := validateLook(p); err != nil {
		return nil, err
	}
	scheme, ok := lookupPalette(src, p.Scheme)
	if !ok || scheme.Kind != KindScheme || scheme.Accent == nil {
		return nil, herr.New("palette_not_found", fmt.Sprintf("scheme %q does not exist", p.Scheme),
			"pick a scheme from ui_spec palettes, or add it with palette_upsert first")
	}
	neutral := scheme.Neutral
	if p.Neutral != "" && p.Neutral != NeutralAuto {
		np, ok := lookupPalette(src, p.Neutral)
		if !ok || np.Kind != KindNeutral {
			return nil, herr.New("palette_not_found", fmt.Sprintf("neutral %q does not exist", p.Neutral),
				"use auto, or a neutral palette id from ui_spec palettes")
		}
		neutral = np.Neutral
	}
	b := &tokenBuilder{n: neutral, acc: *scheme.Accent, card: p.Card, mode: m}
	ts := b.build()
	ts["r"] = strconv.Itoa(p.Radius) + "px"
	ts["gap"] = strconv.Itoa(p.Gap) + "px"
	return ts, nil
}

// oogColor is a colour that fell outside sRGB while tokens were built.
type oogColor struct{ l, c, h float64 }

type tokenBuilder struct {
	n    Neutral
	acc  Accent
	card Card
	mode Mode
	oog  []oogColor
}

func hexColor(rgb [3]uint8) string { return fmt.Sprintf("#%02X%02X%02X", rgb[0], rgb[1], rgb[2]) }

func rgbaStr(rgb [3]uint8, a string) string {
	return fmt.Sprintf("rgba(%d, %d, %d, %s)", rgb[0], rgb[1], rgb[2], a)
}

func (b *tokenBuilder) rgb(l, c, h float64) [3]uint8 {
	rgb, ok := OKLCH(l, c, h)
	if !ok {
		b.oog = append(b.oog, oogColor{l, c, h})
	}
	return rgb
}

// solid renders oklch(l c h) as #RRGGBB.
func (b *tokenBuilder) solid(l, c, h float64) string { return hexColor(b.rgb(l, c, h)) }

// alpha renders oklch(l c h / a) as rgba(...); a is kept as written in the formula.
func (b *tokenBuilder) alpha(l, c, h float64, a string) string { return rgbaStr(b.rgb(l, c, h), a) }

func (b *tokenBuilder) build() TokenSet {
	nh, nc := b.n.Hue, b.n.Chroma
	a := b.acc
	ts := TokenSet{}
	light := b.mode == ModeLight

	if light {
		ts["canvas"] = b.solid(0.955, nc, nh)
		ts["card"] = b.solid(1, 0, 0)
		ts["card-2"] = b.solid(0.968, nc, nh)
		ts["menu"] = b.solid(1, 0, 0)
		ts["line"] = b.alpha(0.25, 2*nc, nh, "0.08")
		ts["line-2"] = b.alpha(0.25, 2*nc, nh, "0.15")
		ts["track"] = b.solid(0.92, nc, nh)
		ts["t1"] = b.solid(0.24, 1.2*nc, nh)
		ts["t2"] = b.solid(0.48, nc, nh)
		ts["t3"] = b.solid(0.60, nc, nh)
		ts["accent"] = b.solid(a.LightL, a.Chroma, a.Hue)
		ts["accent-soft"] = b.alpha(a.LightL, a.Chroma, a.Hue, "0.12")
		ts["on-accent"] = b.solid(0.99, 0, 0)
		ts["plate"] = b.solid(0.955, nc, nh)
		sh := b.alpha(0.2, 0.02, nh, "0.05")
		sh2 := b.alpha(0.2, 0.02, nh, "0.14")
		ts["shadow"] = "0 1px 2px " + sh + ", 0 8px 24px -12px " + sh2
		l1 := b.alpha(0.2, 0.02, nh, "0.06")
		l2 := b.alpha(0.2, 0.02, nh, "0.30")
		ts["shadow-lift"] = "0 2px 4px " + l1 + ", 0 24px 48px -16px " + l2
		// exited is darker than bad: a container that stopped is not a fault,
		// but it has to be told from one that runs and from a warning.
		ts["ok"], ts["warn"], ts["warn-dot"], ts["bad"], ts["exited"] = "#21914E", "#9D6300", "#E5A323", "#D03833", "#9A2925"
	} else {
		// The two dark looks share everything but the canvas and the cards,
		// which sit lower on the pure black one, and the text.
		night := b.mode == ModeNight
		if night {
			ts["canvas"] = b.solid(0, 0, 0)
			ts["card"] = b.solid(0.16, nc, nh)
			ts["card-2"] = b.solid(0.21, nc, nh)
			ts["menu"] = b.solid(0.22, nc, nh)
		} else {
			ts["canvas"] = b.solid(0.175, nc, nh)
			ts["card"] = b.solid(0.228, nc, nh)
			ts["card-2"] = b.solid(0.265, nc, nh)
			ts["menu"] = b.solid(0.275, nc, nh)
		}
		ts["line"] = b.alpha(1, 0, 0, "0.07")
		ts["line-2"] = b.alpha(1, 0, 0, "0.13")
		ts["track"] = ts["card-2"]
		if night {
			ts["t1"] = b.solid(0.92, nc, nh)
			ts["t2"] = b.solid(0.72, nc, nh)
		} else {
			ts["t1"] = b.solid(0.95, nc, nh)
			ts["t2"] = b.solid(0.74, nc, nh)
		}
		ts["t3"] = b.solid(0.60, nc, nh)
		ts["accent"] = b.solid(a.DarkL, a.chromaDark(), a.Hue)
		ts["accent-soft"] = b.alpha(a.DarkL, a.chromaDark(), a.Hue, "0.16")
		ts["on-accent"] = b.solid(0.18, nc, nh)
		ts["plate"] = b.solid(0.93, nc, nh)
		ts["shadow"] = "none"
		ts["shadow-lift"] = "0 24px 48px -12px " + b.alpha(0, 0, 0, "0.6")
		ts["ok"], ts["warn"], ts["warn-dot"], ts["bad"], ts["exited"] = "#65C281", "#EFB146", "#EFB146", "#F26A5F", "#CE5249"
	}
	ts["scrim"] = "rgba(0, 0, 0, 0.45)"
	if b.mode == ModeNight {
		// Cards are darker too, so the scrim has to be deeper to still read as "behind".
		ts["scrim"] = "rgba(0, 0, 0, 0.70)"
	}

	// Card style overrides, applied on top of the table above.
	switch b.card {
	case CardOutline:
		ts["shadow"] = "none"
		if light {
			ts["card"] = b.solid(0.975, nc, nh)
			ts["line"] = ts["line-2"]
		}
	case CardTonal:
		ts["shadow"] = "none"
		ts["line"] = "transparent"
		switch b.mode {
		case ModeLight:
			ts["canvas"] = b.solid(0.935, nc, nh)
			ts["card"] = b.solid(0.99, 0.5*nc, nh)
		case ModeNight:
			ts["card"] = b.solid(0.17, nc, nh)
		default:
			ts["card"] = b.solid(0.24, nc, nh)
		}
	}
	return ts
}
