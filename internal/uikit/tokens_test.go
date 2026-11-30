package uikit

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
)

type tokenVectorFile struct {
	Cases []struct {
		Scheme  string            `json:"scheme"`
		Neutral string            `json:"neutral"`
		Card    Card              `json:"card"`
		Mode    Mode              `json:"mode"`
		Tokens  map[string]string `json:"tokens"`
	} `json:"cases"`
}

var colorRe = regexp.MustCompile(`#[0-9A-F]{6}|rgba\(\d+, \d+, \d+, [0-9.]+\)`)

// splitColors replaces every colour in s by "@" and returns the template, the
// RGB triples and the alpha values (1 for #RRGGBB).
func splitColors(t *testing.T, s string) (tmpl string, rgbs [][3]uint8, alphas []float64) {
	t.Helper()
	tmpl = colorRe.ReplaceAllStringFunc(s, func(c string) string {
		if c[0] == '#' {
			rgbs = append(rgbs, parseHex(c))
			alphas = append(alphas, 1)
			return "@"
		}
		var r, g, b int
		var a float64
		if _, err := fmt.Sscanf(c, "rgba(%d, %d, %d, %f)", &r, &g, &b, &a); err != nil {
			t.Fatalf("cannot parse colour %q: %v", c, err)
		}
		rgbs = append(rgbs, [3]uint8{uint8(r), uint8(g), uint8(b)})
		alphas = append(alphas, a)
		return "@"
	})
	return tmpl, rgbs, alphas
}

// sameTokenValue compares two token values: same structure, every channel within
// ±1, alpha equal.
func sameTokenValue(t *testing.T, got, want string) bool {
	t.Helper()
	gt, grgb, ga := splitColors(t, got)
	wt, wrgb, wa := splitColors(t, want)
	if gt != wt || len(grgb) != len(wrgb) {
		return false
	}
	for i := range grgb {
		if !near(grgb[i], wrgb[i], 1) || math.Abs(ga[i]-wa[i]) > 1e-9 {
			return false
		}
	}
	return true
}

func themeFor(scheme, neutral string, card Card) ThemeParams {
	return ThemeParams{Scheme: scheme, Neutral: neutral, Card: card, Radius: 12, Gap: 12,
		Icons: "color", Mode: "system", Flow: "horizontal"}
}

// TestTokensMatchSandbox compares every token against what the sandbox renders
// in a real browser: 4 schemes × 4 neutrals × 3 cards × 3 modes.
func TestTokensMatchSandbox(t *testing.T) {
	var f tokenVectorFile
	readVector(t, "testdata/tokens.json", &f)
	if len(f.Cases) != 4*4*3*3 {
		t.Fatalf("want 144 vector cases, got %d", len(f.Cases))
	}
	for _, c := range f.Cases {
		name := fmt.Sprintf("%s/%s/%s/%s", c.Scheme, c.Neutral, c.Card, c.Mode)
		t.Run(name, func(t *testing.T) {
			got, err := Tokens(themeFor(c.Scheme, c.Neutral, c.Card), nil, c.Mode)
			if err != nil {
				t.Fatal(err)
			}
			for tok, want := range c.Tokens {
				g, ok := got[tok]
				if !ok {
					t.Errorf("token %s missing", tok)
					continue
				}
				if !sameTokenValue(t, g, want) {
					t.Errorf("token %s = %q, sandbox gives %q", tok, g, want)
				}
			}
			// The sandbox probe cannot see scrim, r and gap; Tokens adds those three.
			if len(got) != len(c.Tokens)+3 {
				t.Errorf("Tokens returned %d entries, want the vector's %d plus scrim, r, gap", len(got), len(c.Tokens))
			}
		})
	}
}

func TestTokensDefaultTheme(t *testing.T) {
	// Default theme (ink · auto · tonal) with the check values of batch plan §3.7.
	light, err := Tokens(themeFor("ink", "auto", CardTonal), nil, ModeLight)
	if err != nil {
		t.Fatal(err)
	}
	dark, err := Tokens(themeFor("ink", "auto", CardTonal), nil, ModeDark)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		set  TokenSet
		name string
		want string
	}{
		{light, "canvas", "#ECE9E5"}, {light, "card", "#FDFBFA"}, {light, "card-2", "#F7F4F0"},
		{light, "t1", "#211F1C"}, {light, "t2", "#605D5A"}, {light, "t3", "#82807C"},
		{light, "accent", "#23211E"}, {light, "on-accent", "#FCFCFC"},
		{dark, "canvas", "#12100E"}, {dark, "card", "#211F1C"}, {dark, "t1", "#F1EEEA"},
		{dark, "t2", "#ADAAA7"}, {dark, "accent", "#EAE7E3"}, {dark, "on-accent", "#13110F"},
	}
	for _, tt := range tests {
		got := tt.set[tt.name]
		if !near(parseHex(got), parseHex(tt.want), 1) || len(got) != 7 {
			t.Errorf("%s = %s, want %s ±1", tt.name, got, tt.want)
		}
	}
}

func TestTokensNightDefaultTheme(t *testing.T) {
	// ink · auto · tonal in night: a pure black canvas, cards below dark's, text a little lower.
	night, err := Tokens(themeFor("ink", "auto", CardTonal), nil, ModeNight)
	if err != nil {
		t.Fatal(err)
	}
	dark, err := Tokens(themeFor("ink", "auto", CardTonal), nil, ModeDark)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct{ name, want string }{
		{"canvas", "#000000"}, {"card", "#110F0D"}, {"card-2", "#1A1815"}, {"menu", "#1C1A18"},
		{"t1", "#E7E4E0"}, {"t2", "#A7A4A0"}, {"t3", "#82807C"},
		{"accent", "#EAE7E3"}, {"on-accent", "#13110F"},
	}
	for _, tt := range tests {
		got := night[tt.name]
		if !near(parseHex(got), parseHex(tt.want), 1) || len(got) != 7 {
			t.Errorf("%s = %s, want %s ±1", tt.name, got, tt.want)
		}
	}
	if night["scrim"] != "rgba(0, 0, 0, 0.70)" {
		t.Errorf("night scrim = %q, want the deeper 0.70", night["scrim"])
	}
	if dark["scrim"] != "rgba(0, 0, 0, 0.45)" {
		t.Errorf("dark scrim = %q, must stay 0.45", dark["scrim"])
	}
	// Everything the night look shares with dark is the same value.
	for _, k := range []string{"line", "line-2", "t3", "accent", "accent-soft", "on-accent", "plate", "shadow", "shadow-lift", "ok", "warn", "warn-dot", "bad", "r", "gap"} {
		if night[k] != dark[k] {
			t.Errorf("%s differs from dark in night: %q vs %q", k, night[k], dark[k])
		}
	}
	// ... and what it lowers is lower.
	for _, k := range []string{"card", "card-2", "menu", "t1", "t2"} {
		if lum(parseHex(night[k])) >= lum(parseHex(dark[k])) {
			t.Errorf("night %s should be darker than dark's: %s vs %s", k, night[k], dark[k])
		}
	}
	// Canvas contrast of the three text tones: 16.6 / 8.5 / 5.3 by the design notes.
	black := [3]uint8{}
	for k, min := range map[string]float64{"t1": 16, "t2": 8, "t3": 5} {
		if r := Contrast(parseHex(night[k]), black); r < min {
			t.Errorf("%s on the night canvas has contrast %.2f, want ≥ %.0f", k, r, min)
		}
	}
	if night["track"] != night["card-2"] {
		t.Errorf("night track %q should equal card-2 %q", night["track"], night["card-2"])
	}
}

// lum is relative luminance from a hex colour, for "darker than" comparisons.
func lum(rgb [3]uint8) float64 {
	var sum float64
	for _, c := range rgb {
		v := float64(c) / 255
		if v <= 0.03928 {
			v /= 12.92
		} else {
			v = math.Pow((v+0.055)/1.055, 2.4)
		}
		sum += v
	}
	return sum / 3
}

func TestTokensFormat(t *testing.T) {
	rgba := regexp.MustCompile(`^rgba\(\d+, \d+, \d+, (0\.\d+)\)$`)
	hexRe := regexp.MustCompile(`^#[0-9A-F]{6}$`)

	raised, err := Tokens(themeFor("celadon", "auto", CardRaised), nil, ModeLight)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"canvas", "card", "card-2", "menu", "track", "t1", "t2", "t3", "accent", "on-accent", "plate", "ok", "warn", "warn-dot", "bad"} {
		if !hexRe.MatchString(raised[k]) {
			t.Errorf("%s = %q, want #RRGGBB in upper case", k, raised[k])
		}
	}
	for k, alpha := range map[string]string{"line": "0.08", "line-2": "0.15", "accent-soft": "0.12"} {
		m := rgba.FindStringSubmatch(raised[k])
		if m == nil || m[1] != alpha {
			t.Errorf("%s = %q, want rgba(…, %s)", k, raised[k], alpha)
		}
	}
	shadow := regexp.MustCompile(`^0 1px 2px rgba\(\d+, \d+, \d+, 0\.05\), 0 8px 24px -12px rgba\(\d+, \d+, \d+, 0\.14\)$`)
	if !shadow.MatchString(raised["shadow"]) {
		t.Errorf("light raised shadow = %q", raised["shadow"])
	}
	lift := regexp.MustCompile(`^0 2px 4px rgba\(\d+, \d+, \d+, 0\.06\), 0 24px 48px -16px rgba\(\d+, \d+, \d+, 0\.30\)$`)
	if !lift.MatchString(raised["shadow-lift"]) {
		t.Errorf("light shadow-lift = %q", raised["shadow-lift"])
	}
	if raised["scrim"] != "rgba(0, 0, 0, 0.45)" || raised["r"] != "12px" || raised["gap"] != "12px" {
		t.Errorf("scrim/r/gap = %q %q %q", raised["scrim"], raised["r"], raised["gap"])
	}

	dark, err := Tokens(themeFor("celadon", "auto", CardRaised), nil, ModeDark)
	if err != nil {
		t.Fatal(err)
	}
	if dark["shadow"] != "none" || dark["shadow-lift"] != "0 24px 48px -12px rgba(0, 0, 0, 0.6)" {
		t.Errorf("dark shadows = %q / %q", dark["shadow"], dark["shadow-lift"])
	}
	if dark["line"] != "rgba(255, 255, 255, 0.07)" || dark["line-2"] != "rgba(255, 255, 255, 0.13)" {
		t.Errorf("dark lines = %q / %q", dark["line"], dark["line-2"])
	}
	if dark["track"] != dark["card-2"] {
		t.Errorf("dark track %q should equal card-2 %q", dark["track"], dark["card-2"])
	}
	if dark["ok"] != "#65C281" || dark["warn"] != "#EFB146" || dark["warn-dot"] != "#EFB146" || dark["bad"] != "#F26A5F" {
		t.Errorf("dark status colours are fixed, got %q %q %q %q", dark["ok"], dark["warn"], dark["warn-dot"], dark["bad"])
	}
}

func TestTokensCardStyles(t *testing.T) {
	get := func(card Card, m Mode) TokenSet {
		ts, err := Tokens(themeFor("ink", "auto", card), nil, m)
		if err != nil {
			t.Fatal(err)
		}
		return ts
	}
	rl, ol, tl := get(CardRaised, ModeLight), get(CardOutline, ModeLight), get(CardTonal, ModeLight)
	if rl["shadow"] == "none" {
		t.Errorf("raised light keeps its shadow")
	}
	if ol["shadow"] != "none" || tl["shadow"] != "none" {
		t.Errorf("outline and tonal have no shadow, got %q %q", ol["shadow"], tl["shadow"])
	}
	if ol["line"] != ol["line-2"] {
		t.Errorf("outline light line %q should equal line-2 %q", ol["line"], ol["line-2"])
	}
	if tl["line"] != "transparent" {
		t.Errorf("tonal light line = %q, want transparent", tl["line"])
	}
	if ol["card"] == rl["card"] || tl["card"] == rl["card"] || tl["canvas"] == rl["canvas"] {
		t.Errorf("outline and tonal must override card (and tonal canvas) in light mode")
	}
	rd, od, td := get(CardRaised, ModeDark), get(CardOutline, ModeDark), get(CardTonal, ModeDark)
	if od["card"] != rd["card"] || od["line"] != rd["line"] {
		t.Errorf("outline dark only drops the shadow")
	}
	if td["line"] != "transparent" || td["card"] == rd["card"] || td["canvas"] != rd["canvas"] {
		t.Errorf("tonal dark: line %q, card %q (raised %q), canvas %q", td["line"], td["card"], rd["card"], td["canvas"])
	}
	// Night keeps the canvas black under every card style; tonal lifts the card a little.
	rn, on, tn := get(CardRaised, ModeNight), get(CardOutline, ModeNight), get(CardTonal, ModeNight)
	for name, set := range map[string]TokenSet{"raised": rn, "outline": on, "tonal": tn} {
		if set["canvas"] != "#000000" || set["shadow"] != "none" {
			t.Errorf("night %s: canvas %q shadow %q", name, set["canvas"], set["shadow"])
		}
	}
	if on["card"] != rn["card"] || on["line"] != rn["line"] {
		t.Errorf("outline night only drops the shadow: card %q vs %q", on["card"], rn["card"])
	}
	if tn["line"] != "transparent" || tn["card"] == rn["card"] || tn["card"] == rd["card"] {
		t.Errorf("tonal night: line %q, card %q (raised night %q, raised dark %q)", tn["line"], tn["card"], rn["card"], rd["card"])
	}
}

func TestTokensNeutralAndScheme(t *testing.T) {
	ink, err := Tokens(themeFor("ink", "auto", CardRaised), nil, ModeLight)
	if err != nil {
		t.Fatal(err)
	}
	warm, err := Tokens(themeFor("ink", "warm", CardRaised), nil, ModeLight)
	if err != nil {
		t.Fatal(err)
	}
	// ink's own neutral is warm, so "auto" and "warm" agree.
	for k, v := range ink {
		if warm[k] != v {
			t.Errorf("auto and warm differ on %s: %q vs %q", k, v, warm[k])
		}
	}
	cool, _ := Tokens(themeFor("ink", "cool", CardRaised), nil, ModeLight)
	pure, _ := Tokens(themeFor("ink", "pure", CardRaised), nil, ModeLight)
	if cool["canvas"] == warm["canvas"] || pure["canvas"] == warm["canvas"] || pure["canvas"] == cool["canvas"] {
		t.Errorf("neutrals must change the canvas: warm %s cool %s pure %s", warm["canvas"], cool["canvas"], pure["canvas"])
	}
	if parseHex(pure["canvas"])[0] != parseHex(pure["canvas"])[1] || parseHex(pure["canvas"])[1] != parseHex(pure["canvas"])[2] {
		t.Errorf("pure neutral should be grey, got %s", pure["canvas"])
	}
	// The accent changes with the scheme but the neutral stays when it is fixed.
	ultra, _ := Tokens(themeFor("ultramarine", "warm", CardRaised), nil, ModeLight)
	if ultra["accent"] == warm["accent"] || ultra["canvas"] != warm["canvas"] {
		t.Errorf("scheme changes accent only: accent %s vs %s, canvas %s vs %s", ultra["accent"], warm["accent"], ultra["canvas"], warm["canvas"])
	}
}

type mapSource map[string]Palette

func (m mapSource) Palette(id string) (Palette, bool) { p, ok := m[id]; return p, ok }

func TestTokensCustomPalettes(t *testing.T) {
	inkP := BuiltinPalettes()[0]
	src := mapSource{
		"my-ink":    {ID: "my-ink", Kind: KindScheme, Neutral: inkP.Neutral, Accent: inkP.Accent},
		"my-warm":   {ID: "my-warm", Kind: KindNeutral, Neutral: Neutral{Hue: 75, Chroma: 0.006}},
		"no-accent": {ID: "no-accent", Kind: KindScheme, Neutral: inkP.Neutral},
	}
	for _, m := range Modes() {
		want, err := Tokens(themeFor("ink", "auto", CardTonal), nil, m)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Tokens(themeFor("my-ink", "auto", CardTonal), src, m)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: custom copy of ink differs on %s: %q vs %q", m, k, got[k], v)
			}
		}
		got, err = Tokens(themeFor("ink", "my-warm", CardTonal), src, m)
		if err != nil {
			t.Fatal(err)
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: custom neutral differs on %s: %q vs %q", m, k, got[k], v)
			}
		}
	}
	if _, err := Tokens(themeFor("no-accent", "auto", CardTonal), src, ModeLight); err == nil {
		t.Errorf("a scheme without accent must be rejected")
	}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var he *herr.Error
	if !errors.As(err, &he) {
		t.Fatalf("want *herr.Error %q, got %v", code, err)
	}
	if he.Code != code || he.Message == "" || he.FixHint == "" {
		t.Errorf("got code=%q message=%q fix_hint=%q, want code %q with message and hint", he.Code, he.Message, he.FixHint, code)
	}
}

func TestTokensErrors(t *testing.T) {
	tests := []struct {
		name string
		p    ThemeParams
		mode Mode
		code string
	}{
		{"unknown scheme", themeFor("nope", "auto", CardTonal), ModeLight, "palette_not_found"},
		{"neutral id that does not exist", themeFor("ink", "nope", CardTonal), ModeLight, "palette_not_found"},
		{"a scheme id used as neutral", themeFor("ink", "celadon", CardTonal), ModeLight, "palette_not_found"},
		{"a neutral id used as scheme", themeFor("warm", "auto", CardTonal), ModeLight, "palette_not_found"},
		{"system is not a concrete mode", themeFor("ink", "auto", CardTonal), Mode("system"), "theme_out_of_range"},
		{"auto is not a mode", themeFor("ink", "auto", CardTonal), Mode("auto"), "theme_out_of_range"},
		{"empty mode", themeFor("ink", "auto", CardTonal), Mode(""), "theme_out_of_range"},
		{"unknown card", themeFor("ink", "auto", Card("glass")), ModeLight, "theme_out_of_range"},
		{"radius too small", func() ThemeParams { p := themeFor("ink", "auto", CardTonal); p.Radius = 7; return p }(), ModeLight, "theme_out_of_range"},
		{"radius too large", func() ThemeParams { p := themeFor("ink", "auto", CardTonal); p.Radius = 33; return p }(), ModeLight, "theme_out_of_range"},
		{"gap too small", func() ThemeParams { p := themeFor("ink", "auto", CardTonal); p.Gap = 7; return p }(), ModeLight, "theme_out_of_range"},
		{"gap too large", func() ThemeParams { p := themeFor("ink", "auto", CardTonal); p.Gap = 25; return p }(), ModeLight, "theme_out_of_range"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ts, err := Tokens(tt.p, nil, tt.mode)
			if ts != nil {
				t.Errorf("want nil tokens on error, got %d entries", len(ts))
			}
			wantCode(t, err, tt.code)
		})
	}
}

func TestTokensRadiusAndGapBounds(t *testing.T) {
	for _, v := range []int{RadiusMin, 12, RadiusMax} {
		p := themeFor("ink", "auto", CardTonal)
		p.Radius = v
		ts, err := Tokens(p, nil, ModeLight)
		if err != nil || ts["r"] != strconv.Itoa(v)+"px" {
			t.Errorf("radius %d: %v %q", v, err, ts["r"])
		}
	}
	for _, v := range []int{GapMin, 16, GapMax} {
		p := themeFor("ink", "auto", CardTonal)
		p.Gap = v
		ts, err := Tokens(p, nil, ModeDark)
		if err != nil || ts["gap"] != strconv.Itoa(v)+"px" {
			t.Errorf("gap %d: %v %q", v, err, ts["gap"])
		}
	}
}

func TestValidateTheme(t *testing.T) {
	ok := themeFor("ink", "auto", CardTonal)
	if err := ValidateTheme(ok); err != nil {
		t.Fatalf("default theme should be valid: %v", err)
	}
	mut := func(f func(*ThemeParams)) ThemeParams { p := ok; f(&p); return p }
	bad := map[string]ThemeParams{
		"card":      mut(func(p *ThemeParams) { p.Card = "x" }),
		"radius":    mut(func(p *ThemeParams) { p.Radius = 40 }),
		"gap":       mut(func(p *ThemeParams) { p.Gap = 0 }),
		"icons":     mut(func(p *ThemeParams) { p.Icons = "neon" }),
		"mode":      mut(func(p *ThemeParams) { p.Mode = "auto" }),
		"flow":      mut(func(p *ThemeParams) { p.Flow = "diagonal" }),
		"empty all": {},
	}
	for name, p := range bad {
		t.Run(name, func(t *testing.T) { wantCode(t, ValidateTheme(p), "theme_out_of_range") })
	}
	for _, mode := range []string{"light", "dark", "night", "system"} {
		p := ok
		p.Mode = mode
		if err := ValidateTheme(p); err != nil {
			t.Errorf("mode %s: %v", mode, err)
		}
	}
}
