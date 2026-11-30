package uikit

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

func TestBuiltinPalettes(t *testing.T) {
	ps := BuiltinPalettes()
	var ids []string
	for _, p := range ps {
		ids = append(ids, p.ID)
		if !p.Builtin || p.Name == "" {
			t.Errorf("%s: builtin=%v name=%q", p.ID, p.Builtin, p.Name)
		}
		switch p.Kind {
		case KindScheme:
			if p.Accent == nil {
				t.Errorf("%s: scheme without accent", p.ID)
			}
		case KindNeutral:
			if p.Accent != nil {
				t.Errorf("%s: neutral with accent", p.ID)
			}
		default:
			t.Errorf("%s: kind %q", p.ID, p.Kind)
		}
	}
	if got := strings.Join(ids, ","); got != "ink,celadon,ultramarine,dusk,warm,pure,cool" {
		t.Errorf("ids = %s", got)
	}
	byID := map[string]Palette{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	// Parameters of visual direction §4.4.
	if a := byID["ultramarine"].Accent; a.Hue != 266 || a.Chroma != 0.19 || a.ChromaDark != 0.12 || a.LightL != 0.47 || a.DarkL != 0.75 {
		t.Errorf("ultramarine accent = %+v", *a)
	}
	if n := byID["dusk"].Neutral; n.Hue != 300 || n.Chroma != 0.004 {
		t.Errorf("dusk neutral = %+v", n)
	}
	if byID["warm"].Neutral != (Neutral{Hue: 75, Chroma: 0.006}) ||
		byID["pure"].Neutral != (Neutral{}) ||
		byID["cool"].Neutral != (Neutral{Hue: 250, Chroma: 0.008}) {
		t.Errorf("neutral parameters changed: %+v %+v %+v", byID["warm"].Neutral, byID["pure"].Neutral, byID["cool"].Neutral)
	}
	// Mutating the returned slice must not leak into later calls.
	ps[0].Accent.LightL = 0.99
	if BuiltinPalettes()[0].Accent.LightL != 0.25 {
		t.Errorf("BuiltinPalettes shares state between calls")
	}
}

func TestBuiltinPalettesAreValid(t *testing.T) {
	for _, p := range BuiltinPalettes() {
		t.Run(p.ID, func(t *testing.T) {
			warnings, err := ValidatePalette(p)
			if err != nil {
				t.Fatalf("builtin palette must validate: %v", err)
			}
			if len(warnings) != 0 {
				t.Errorf("unexpected warnings: %v", warnings)
			}
		})
	}
}

func inkNeutral() Neutral { return Neutral{Hue: 75, Chroma: 0.006} }

func scheme(a Accent) Palette {
	return Palette{ID: "custom", Name: "custom", Kind: KindScheme, Neutral: inkNeutral(), Accent: &a}
}

func codeOf(t *testing.T, err error) *herr.Error {
	t.Helper()
	var he *herr.Error
	if !errors.As(err, &he) {
		t.Fatalf("want *herr.Error, got %v", err)
	}
	if he.Message == "" || he.FixHint == "" {
		t.Errorf("error %q needs a message and a fix_hint, got %+v", he.Code, he)
	}
	return he
}

func TestValidatePaletteRanges(t *testing.T) {
	good := Accent{Hue: 250, Chroma: 0.1, LightL: 0.45, DarkL: 0.8}
	tests := []struct {
		name string
		p    Palette
		hint string // substring of fix_hint
	}{
		{"unknown kind", Palette{Kind: "theme", Neutral: inkNeutral()}, "scheme or neutral"},
		{"neutral chroma above 0.02", Palette{Kind: KindNeutral, Neutral: Neutral{Hue: 75, Chroma: 0.021}}, "0.02"},
		{"negative neutral chroma", Palette{Kind: KindNeutral, Neutral: Neutral{Hue: 75, Chroma: -0.001}}, "0.02"},
		{"neutral hue 360", Palette{Kind: KindNeutral, Neutral: Neutral{Hue: 360, Chroma: 0.005}}, "360"},
		{"negative neutral hue", Palette{Kind: KindNeutral, Neutral: Neutral{Hue: -1, Chroma: 0.005}}, "360"},
		{"NaN neutral hue", Palette{Kind: KindNeutral, Neutral: Neutral{Hue: math.NaN(), Chroma: 0.005}}, "360"},
		{"scheme without accent", Palette{Kind: KindScheme, Neutral: inkNeutral()}, "accent"},
		{"accent chroma above 0.2", scheme(Accent{Hue: 250, Chroma: 0.21, LightL: 0.45, DarkL: 0.8}), "0.2"},
		{"accent chroma_dark above 0.2", scheme(Accent{Hue: 250, Chroma: 0.1, ChromaDark: 0.25, LightL: 0.45, DarkL: 0.8}), "chroma_dark"},
		{"accent light_l above 1", scheme(Accent{Hue: 250, Chroma: 0.1, LightL: 1.1, DarkL: 0.8}), "light_l"},
		{"accent dark_l below 0", scheme(Accent{Hue: 250, Chroma: 0.1, LightL: 0.45, DarkL: -0.1}), "dark_l"},
		{"accent hue 360", scheme(Accent{Hue: 360, Chroma: 0.1, LightL: 0.45, DarkL: 0.8}), "360"},
		{"accent hue negative", scheme(Accent{Hue: -10, Chroma: 0.1, LightL: 0.45, DarkL: 0.8}), "360"},
		{"accent NaN lightness", scheme(Accent{Hue: 250, Chroma: 0.1, LightL: math.NaN(), DarkL: 0.8}), "light_l"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ValidatePalette(tt.p)
			he := codeOf(t, err)
			if he.Code != "palette_out_of_range" {
				t.Errorf("code = %q, want palette_out_of_range", he.Code)
			}
			if !strings.Contains(he.FixHint, tt.hint) {
				t.Errorf("fix_hint %q should mention %q", he.FixHint, tt.hint)
			}
		})
	}
	// The same accent without the defect passes, so the cases above fail for the stated reason.
	if _, err := ValidatePalette(scheme(good)); err != nil {
		t.Errorf("baseline accent should be valid: %v", err)
	}
	if _, err := ValidatePalette(Palette{Kind: KindNeutral, Neutral: Neutral{Hue: 75, Chroma: 0.01}}); err != nil {
		t.Errorf("neutral 75/0.01 should be valid: %v", err)
	}
	// The limits themselves are allowed (chroma 0.02 only where it fits in sRGB; hue 140 does).
	if _, err := ValidatePalette(Palette{Kind: KindNeutral, Neutral: Neutral{Hue: 140, Chroma: MaxNeutralChroma}}); err != nil {
		t.Errorf("neutral 140/0.02 should be valid: %v", err)
	}
}

func TestValidatePaletteGamut(t *testing.T) {
	// At L=0.95 no hue-60 colour has chroma 0.15; the range check passes, the gamut check does not.
	_, err := ValidatePalette(scheme(Accent{Hue: 60, Chroma: 0.15, LightL: 0.95, DarkL: 0.5}))
	he := codeOf(t, err)
	if he.Code != "color_out_of_gamut" {
		t.Fatalf("code = %q, want color_out_of_gamut", he.Code)
	}
	const prefix = "at L=0.95 h=60 the max chroma is "
	if !strings.HasPrefix(he.FixHint, prefix) {
		t.Fatalf("fix_hint = %q, want prefix %q", he.FixHint, prefix)
	}
	c, perr := strconv.ParseFloat(strings.TrimPrefix(he.FixHint, prefix), 64)
	if perr != nil {
		t.Fatalf("cannot read the max chroma from %q: %v", he.FixHint, perr)
	}
	if c <= 0 || c >= 0.15 {
		t.Errorf("max chroma %v should be between 0 and 0.15", c)
	}
	if _, ok := OKLCH(0.95, c, 60); !ok {
		t.Errorf("the suggested chroma %v must be inside the gamut", c)
	}

	// A neutral with the largest allowed chroma does not fit near white at some hues.
	_, err = ValidatePalette(Palette{Kind: KindNeutral, Neutral: Neutral{Hue: 0, Chroma: MaxNeutralChroma}})
	if he := codeOf(t, err); he.Code != "color_out_of_gamut" {
		t.Errorf("neutral 0/0.02: code = %q, want color_out_of_gamut", he.Code)
	}
}

var (
	lightHint = regexp.MustCompile(`accent\.light_l to ([0-9.]+) or lower`)
	darkHint  = regexp.MustCompile(`accent\.dark_l to ([0-9.]+) or higher`)
)

func TestValidatePaletteContrastLight(t *testing.T) {
	// A light accent at L=0.7 cannot carry white text.
	acc := Accent{Hue: 250, Chroma: 0.06, LightL: 0.7, DarkL: 0.8}
	_, err := ValidatePalette(scheme(acc))
	he := codeOf(t, err)
	if he.Code != "contrast_too_low" {
		t.Fatalf("code = %q, want contrast_too_low", he.Code)
	}
	m := lightHint.FindStringSubmatch(he.FixHint)
	if m == nil {
		t.Fatalf("fix_hint %q should say how to change accent.light_l", he.FixHint)
	}
	l, _ := strconv.ParseFloat(m[1], 64)
	if l <= 0 || l >= 0.7 {
		t.Fatalf("suggested light_l %v should be below 0.7", l)
	}
	acc.LightL = l
	if _, err := ValidatePalette(scheme(acc)); err != nil {
		t.Errorf("following the hint (light_l=%v) should give a valid palette, got %v", l, err)
	}
	// The hint is the nearest value: a step above it still fails.
	acc.LightL = l + 0.02
	if _, err := ValidatePalette(scheme(acc)); err == nil {
		t.Errorf("light_l=%v should still fail; the hint %v is supposed to be close to the limit", l+0.02, l)
	}
}

func TestValidatePaletteContrastDark(t *testing.T) {
	// A dark accent at L=0.3 disappears on the dark card.
	acc := Accent{Hue: 250, Chroma: 0.06, LightL: 0.4, DarkL: 0.3}
	_, err := ValidatePalette(scheme(acc))
	he := codeOf(t, err)
	if he.Code != "contrast_too_low" {
		t.Fatalf("code = %q, want contrast_too_low", he.Code)
	}
	if lightHint.MatchString(he.FixHint) {
		t.Errorf("light mode passes, the hint should only talk about dark_l: %q", he.FixHint)
	}
	m := darkHint.FindStringSubmatch(he.FixHint)
	if m == nil {
		t.Fatalf("fix_hint %q should say how to change accent.dark_l", he.FixHint)
	}
	l, _ := strconv.ParseFloat(m[1], 64)
	if l <= 0.3 || l > 1 {
		t.Fatalf("suggested dark_l %v should be above 0.3", l)
	}
	acc.DarkL = l
	if _, err := ValidatePalette(scheme(acc)); err != nil {
		t.Errorf("following the hint (dark_l=%v) should give a valid palette, got %v", l, err)
	}
}

func TestValidatePaletteContrastBoth(t *testing.T) {
	_, err := ValidatePalette(scheme(Accent{Hue: 250, Chroma: 0.06, LightL: 0.7, DarkL: 0.3}))
	he := codeOf(t, err)
	if he.Code != "contrast_too_low" || !lightHint.MatchString(he.FixHint) || !darkHint.MatchString(he.FixHint) {
		t.Errorf("both modes fail: want one error with both hints, got %q / %q", he.Code, he.FixHint)
	}
}

func TestValidatePaletteStatusWarning(t *testing.T) {
	// Hue 150 is 2° from the ok green and chroma 0.1 > 0.08: allowed, with a warning.
	warnings, err := ValidatePalette(scheme(Accent{Hue: 150, Chroma: 0.1, LightL: 0.45, DarkL: 0.8}))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !strings.HasPrefix(warnings[0], "accent_near_status") || !strings.Contains(warnings[0], "ok") {
		t.Errorf("warnings = %v", warnings)
	}

	tests := []struct {
		name string
		acc  Accent
		want bool
	}{
		{"near bad red, strong chroma", Accent{Hue: 30, Chroma: 0.09, LightL: 0.45, DarkL: 0.8}, true},
		{"near warn amber, strong chroma", Accent{Hue: 85, Chroma: 0.09, LightL: 0.45, DarkL: 0.8}, true},
		{"17° from bad red", Accent{Hue: 10, Chroma: 0.09, LightL: 0.45, DarkL: 0.8}, true},
		{"near ok green but weak chroma", Accent{Hue: 150, Chroma: 0.05, LightL: 0.45, DarkL: 0.8}, false},
		{"exactly 20° away does not warn", Accent{Hue: 172, Chroma: 0.09, LightL: 0.5, DarkL: 0.8}, false},
		{"blue is far from every status colour", Accent{Hue: 250, Chroma: 0.09, LightL: 0.45, DarkL: 0.8}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, err := ValidatePalette(scheme(tt.acc))
			if err != nil {
				t.Fatalf("the palette itself must be valid: %v", err)
			}
			if got := len(w) > 0; got != tt.want {
				t.Errorf("warnings = %v, want warning=%v", w, tt.want)
			}
		})
	}
}

func TestHueDistance(t *testing.T) {
	tests := []struct{ a, b, want float64 }{
		{0, 0, 0}, {10, 350, 20}, {350, 10, 20}, {90, 270, 180}, {152, 172, 20}, {27, 78, 51},
	}
	for _, tt := range tests {
		if got := hueDistance(tt.a, tt.b); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("hueDistance(%v, %v) = %v, want %v", tt.a, tt.b, got, tt.want)
		}
	}
}
