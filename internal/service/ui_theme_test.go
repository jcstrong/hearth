package service

import (
	"regexp"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

var hexRe = regexp.MustCompile(`^#[0-9A-F]{6}$`)

func TestThemeDefault(t *testing.T) {
	svc, _ := newUITest(t)
	th, err := svc.Theme(bg)
	if err != nil {
		t.Fatal(err)
	}
	if th.Version != 0 || th.Params != DefaultThemeParams {
		t.Fatalf("theme = %+v", th)
	}
	for _, mode := range []uikit.TokenSet{th.Tokens.Light, th.Tokens.Dark} {
		if !hexRe.MatchString(mode["canvas"]) || !hexRe.MatchString(mode["accent"]) || mode["r"] != "12px" || mode["gap"] != "12px" {
			t.Fatalf("tokens = %v", mode)
		}
	}
	// Batch plan §3.7 check values for the default theme.
	if th.Tokens.Light["canvas"] != "#ECE9E5" || th.Tokens.Dark["canvas"] != "#12100E" {
		t.Fatalf("canvas = %s / %s", th.Tokens.Light["canvas"], th.Tokens.Dark["canvas"])
	}
	if len(th.Palettes) != 7 {
		t.Fatalf("palettes = %+v", th.Palettes)
	}
	for _, p := range th.Palettes {
		if !p.Builtin || !hexRe.MatchString(p.Swatch.Light) || !hexRe.MatchString(p.Swatch.Dark) {
			t.Fatalf("palette %s = %+v", p.ID, p)
		}
	}
}

func TestSetThemeAppliesAndRecords(t *testing.T) {
	svc, st := newUITest(t)
	r := mustTheme(t, svc, ThemePatch{Scheme: strp("celadon"), Radius: intp(20)})
	if r.Status != "applied" || r.ChangeID == "" || r.Result.Version != 1 || r.Result.Params.Scheme != "celadon" || r.Result.Params.Radius != 20 {
		t.Fatalf("result = %+v", r)
	}
	if r.Result.Params.Card != uikit.CardTonal || r.Result.Params.Gap != 12 {
		t.Fatalf("untouched params changed: %+v", r.Result.Params)
	}
	if r.Result.Tokens.Light["r"] != "20px" {
		t.Fatalf("tokens not rebuilt: %v", r.Result.Tokens.Light["r"])
	}
	if got, _ := svc.Theme(bg); got.Version != 1 || got.Params.Scheme != "celadon" {
		t.Fatalf("persisted = %+v", got)
	}
	s := mustChangeSummary(t, svc, r.ChangeID)
	if !strings.Contains(s, "配色改为青瓷") || !strings.Contains(s, "圆角改为 20") {
		t.Fatalf("summary = %q", s)
	}
	row, _ := st.Reads().GetChange(bg, r.ChangeID)
	if row.Kind != "theme" || row.Target != "theme" || row.Actor != "user" || row.Before == nil || row.After == nil {
		t.Fatalf("change row = %+v", row)
	}
	if !strings.Contains(*row.Before, `"scheme":"ink"`) || !strings.Contains(*row.After, `"scheme":"celadon"`) {
		t.Fatalf("snapshots: %s → %s", *row.Before, *row.After)
	}
}

func TestSetThemeAllParametersForUser(t *testing.T) {
	svc, _ := newUITest(t)
	r := mustTheme(t, svc, ThemePatch{
		Scheme: strp("dusk"), Neutral: strp("cool"), Card: strp("raised"), Radius: intp(8), Gap: intp(24),
		Icons: strp("mono"), Mode: strp("dark"), Flow: strp("vertical"),
	})
	want := uikit.ThemeParams{Scheme: "dusk", Neutral: "cool", Card: uikit.CardRaised, Radius: 8, Gap: 24, Icons: "mono", Mode: "dark", Flow: "vertical"}
	if r.Result.Params != want {
		t.Fatalf("params = %+v", r.Result.Params)
	}
}

func TestSetThemeAgentPermissions(t *testing.T) {
	svc, _ := newUITest(t)
	bot := AgentActor("bot")
	for _, patch := range []ThemePatch{{Icons: strp("mono")}, {Flow: strp("vertical")}, {Scheme: strp("dusk"), Icons: strp("mono")}} {
		_, err := svc.SetTheme(bg, bot, patch, false)
		if errCode(err) != "param_not_agent_writable" || !strings.Contains(fixHint(err), "only the user can change icons and flow") {
			t.Fatalf("patch %+v: %v", patch, err)
		}
	}
	// Refused patches left no trace, not even the allowed part.
	if th, _ := svc.Theme(bg); th.Version != 0 || th.Params != DefaultThemeParams {
		t.Fatalf("theme changed: %+v", th)
	}
	r, err := svc.SetTheme(bg, bot, ThemePatch{Scheme: strp("ultramarine"), Neutral: strp("pure"), Card: strp("outline"), Radius: intp(16), Gap: intp(16), Mode: strp("light")}, false)
	if err != nil || r.Result.Params.Scheme != "ultramarine" {
		t.Fatalf("agent writable params: %+v, %v", r, err)
	}
	list, _ := svc.Changes(bg, ChangeQuery{})
	if len(list) != 1 || list[0].Actor != "agent:bot" {
		t.Fatalf("changes = %+v", list)
	}
}

func TestSetThemeValidation(t *testing.T) {
	svc, _ := newUITest(t)
	tests := []struct {
		name  string
		patch ThemePatch
		want  string
	}{
		{"radius low", ThemePatch{Radius: intp(7)}, "theme_out_of_range"},
		{"radius high", ThemePatch{Radius: intp(33)}, "theme_out_of_range"},
		{"gap low", ThemePatch{Gap: intp(7)}, "theme_out_of_range"},
		{"gap high", ThemePatch{Gap: intp(25)}, "theme_out_of_range"},
		{"bad card", ThemePatch{Card: strp("glass")}, "theme_out_of_range"},
		{"bad mode", ThemePatch{Mode: strp("auto")}, "theme_out_of_range"},
		{"bad flow", ThemePatch{Flow: strp("diagonal")}, "theme_out_of_range"},
		{"bad icons", ThemePatch{Icons: strp("neon")}, "theme_out_of_range"},
		{"unknown scheme", ThemePatch{Scheme: strp("nope")}, "palette_not_found"},
		{"neutral that is a scheme", ThemePatch{Neutral: strp("celadon")}, "palette_not_found"},
		{"unknown neutral", ThemePatch{Neutral: strp("nope")}, "palette_not_found"},
		{"scheme that is a neutral", ThemePatch{Scheme: strp("warm")}, "palette_not_found"},
		{"empty", ThemePatch{}, "empty_patch"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.SetTheme(bg, ActorUser, tc.patch, false); errCode(err) != tc.want {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
		})
	}
	if th, _ := svc.Theme(bg); th.Version != 0 {
		t.Fatalf("rejected patches changed the theme: %+v", th)
	}
	// Range edges are accepted.
	mustTheme(t, svc, ThemePatch{Radius: intp(8), Gap: intp(8)})
	mustTheme(t, svc, ThemePatch{Radius: intp(32), Gap: intp(24)})
}

func TestSetThemeDryRunAndNoChange(t *testing.T) {
	svc, _ := newUITest(t)
	r, err := svc.SetTheme(bg, ActorUser, ThemePatch{Mode: strp("dark")}, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "dry_run" || r.ChangeID != "" || r.Result.Params.Mode != "dark" || r.Result.Version != 1 {
		t.Fatalf("dry run = %+v", r)
	}
	if th, _ := svc.Theme(bg); th.Params.Mode != "system" || th.Version != 0 {
		t.Fatalf("dry run wrote: %+v", th)
	}
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 0 {
		t.Fatalf("dry run recorded %d changes", len(ch))
	}
	// Setting a value that is already in effect records nothing.
	r = mustTheme(t, svc, ThemePatch{Mode: strp("system")})
	if r.ChangeID != "" || len(r.Warnings) == 0 || r.Result.Version != 0 {
		t.Fatalf("no-op = %+v", r)
	}
}

func TestUpsertPaletteAndUseIt(t *testing.T) {
	svc, _ := newUITest(t)
	p := goodPalette("teal-ink")
	r, err := svc.UpsertPalette(bg, ActorUser, p, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "applied" || r.ChangeID == "" || r.Result.ID != "teal-ink" || r.Result.Builtin {
		t.Fatalf("upsert = %+v", r)
	}
	if s := mustChangeSummary(t, svc, r.ChangeID); s != "新增配色 测试色" {
		t.Fatalf("summary = %q", s)
	}
	th := mustTheme(t, svc, ThemePatch{Scheme: strp("teal-ink")})
	if th.Result.Params.Scheme != "teal-ink" || len(th.Result.Palettes) != 8 {
		t.Fatalf("theme = %+v", th.Result)
	}
	last := th.Result.Palettes[7]
	if last.ID != "teal-ink" || last.Builtin || !hexRe.MatchString(last.Swatch.Light) {
		t.Fatalf("custom palette info = %+v", last)
	}
	if th.Result.Tokens.Light["accent"] != last.Swatch.Light {
		t.Fatalf("accent %s != swatch %s", th.Result.Tokens.Light["accent"], last.Swatch.Light)
	}

	// The same definition again is not a change; an edit is an update.
	r, err = svc.UpsertPalette(bg, ActorUser, p, false)
	if err != nil || r.ChangeID != "" || len(r.Warnings) == 0 {
		t.Fatalf("repeat upsert = %+v, %v", r, err)
	}
	p.Name = "测试色二"
	r, err = svc.UpsertPalette(bg, ActorUser, p, false)
	if err != nil || r.ChangeID == "" || mustChangeSummary(t, svc, r.ChangeID) != "更新配色 测试色二" {
		t.Fatalf("update = %+v, %v", r, err)
	}

	// A neutral palette needs no accent.
	n := uikit.Palette{ID: "slate", Name: "石板", Kind: uikit.KindNeutral, Neutral: uikit.Neutral{Hue: 240, Chroma: 0.004}, Accent: p.Accent}
	r2, err := svc.UpsertPalette(bg, ActorUser, n, false)
	if err != nil || r2.Result.Accent != nil {
		t.Fatalf("neutral upsert = %+v, %v", r2, err)
	}
	mustTheme(t, svc, ThemePatch{Neutral: strp("slate")})

	// A palette in use cannot change kind.
	n.Kind, n.Accent = uikit.KindScheme, p.Accent
	if _, err := svc.UpsertPalette(bg, ActorUser, n, false); errCode(err) != "palette_in_use" {
		t.Fatalf("kind change while in use: %v", err)
	}
}

func TestUpsertPaletteErrors(t *testing.T) {
	svc, _ := newUITest(t)
	mk := func(mut func(p *uikit.Palette)) uikit.Palette {
		p := goodPalette("custom-1")
		mut(&p)
		return p
	}
	tests := []struct {
		name string
		p    uikit.Palette
		want string
	}{
		{"builtin id", mk(func(p *uikit.Palette) { p.ID = "ink" }), "palette_builtin"},
		{"builtin neutral id", mk(func(p *uikit.Palette) { p.ID = "warm" }), "palette_builtin"},
		{"id too short", mk(func(p *uikit.Palette) { p.ID = "a" }), "invalid_palette_id"},
		{"id upper case", mk(func(p *uikit.Palette) { p.ID = "Custom" }), "invalid_palette_id"},
		{"id too long", mk(func(p *uikit.Palette) { p.ID = strings.Repeat("a", 33) }), "invalid_palette_id"},
		{"empty name", mk(func(p *uikit.Palette) { p.Name = "  " }), "invalid_palette_name"},
		{"neutral chroma", mk(func(p *uikit.Palette) { p.Neutral.Chroma = 0.05 }), "palette_out_of_range"},
		{"accent chroma", mk(func(p *uikit.Palette) { p.Accent.Chroma = 0.3 }), "palette_out_of_range"},
		{"bad kind", mk(func(p *uikit.Palette) { p.Kind = "weird" }), "palette_out_of_range"},
		{"scheme without accent", mk(func(p *uikit.Palette) { p.Accent = nil }), "palette_out_of_range"},
		{"out of gamut", mk(func(p *uikit.Palette) { p.Accent = &uikit.Accent{Hue: 200, Chroma: 0.2, LightL: 0.47, DarkL: 0.82} }), "color_out_of_gamut"},
		{"low contrast", mk(func(p *uikit.Palette) { p.Accent = &uikit.Accent{Hue: 200, Chroma: 0.02, LightL: 0.9, DarkL: 0.82} }), "contrast_too_low"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.UpsertPalette(bg, ActorUser, tc.p, false)
			if errCode(err) != tc.want {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
			if tc.want == "color_out_of_gamut" && !strings.Contains(fixHint(err), "max chroma") {
				t.Fatalf("hint = %q", fixHint(err))
			}
		})
	}
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 0 {
		t.Fatalf("rejected palettes were recorded: %d", len(ch))
	}
}

func TestUpsertPaletteDryRun(t *testing.T) {
	svc, _ := newUITest(t)
	r, err := svc.UpsertPalette(bg, ActorUser, goodPalette("dry-one"), true)
	if err != nil || r.Status != "dry_run" || r.ChangeID != "" {
		t.Fatalf("dry run = %+v, %v", r, err)
	}
	if th, _ := svc.Theme(bg); len(th.Palettes) != 7 {
		t.Fatalf("dry run stored the palette: %d palettes", len(th.Palettes))
	}
	if err := func() error {
		_, err := svc.SetTheme(bg, ActorUser, ThemePatch{Scheme: strp("dry-one")}, false)
		return err
	}(); errCode(err) != "palette_not_found" {
		t.Fatalf("dry-run palette is usable: %v", err)
	}
}

func TestRemovePalette(t *testing.T) {
	svc, _ := newUITest(t)
	if _, err := svc.UpsertPalette(bg, ActorUser, goodPalette("mine"), false); err != nil {
		t.Fatal(err)
	}
	mustTheme(t, svc, ThemePatch{Scheme: strp("mine")})

	if _, err := svc.RemovePalette(bg, ActorUser, "mine"); errCode(err) != "palette_in_use" || !strings.Contains(fixHint(err), "switch the theme") {
		t.Fatalf("in use: %v", err)
	}
	if _, err := svc.RemovePalette(bg, ActorUser, "ink"); errCode(err) != "palette_builtin" {
		t.Fatalf("builtin: %v", err)
	}
	if _, err := svc.RemovePalette(bg, ActorUser, "ghost"); errCode(err) != "palette_not_found" {
		t.Fatalf("unknown: %v", err)
	}

	mustTheme(t, svc, ThemePatch{Scheme: strp("ink")})
	r, err := svc.RemovePalette(bg, AgentActor("bot"), "mine")
	if err != nil || r.Status != "applied" || r.ChangeID == "" {
		t.Fatalf("remove = %+v, %v", r, err)
	}
	if s := mustChangeSummary(t, svc, r.ChangeID); s != "删除配色 测试色" {
		t.Fatalf("summary = %q", s)
	}
	if th, _ := svc.Theme(bg); len(th.Palettes) != 7 {
		t.Fatalf("palettes = %d", len(th.Palettes))
	}
}

func TestSpecDescribesTheContract(t *testing.T) {
	svc, _ := newUITest(t)
	spec, err := svc.Spec(bg)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Version != "v1" || spec.Sizes["xl"] != [2]int{8, 4} || spec.Sizes["icon"] != [2]int{1, 1} || spec.PhoneDegrade["xl"] != "l" {
		t.Fatalf("spec = %+v", spec)
	}
	if spec.Grids[LayoutDesktopHorizontal] != (uikit.Grid{Cols: 12, BandRows: 6}) || spec.Grids[LayoutPhoneVertical] != (uikit.Grid{Cols: 4}) {
		t.Fatalf("grids = %+v", spec.Grids)
	}
	if spec.Theme.Radius != [2]int{8, 32} || spec.Theme.Gap != [2]int{8, 24} {
		t.Fatalf("theme ranges = %+v", spec.Theme)
	}
	if strings.Join(spec.AgentWritable, ",") != "scheme,neutral,card,radius,gap,mode" || len(spec.Palettes) != 7 {
		t.Fatalf("agent writable / palettes = %v / %d", spec.AgentWritable, len(spec.Palettes))
	}
	if spec.Limits.NeutralChromaMax != 0.02 || spec.Limits.AccentChromaMax != 0.2 || spec.Limits.ContrastTextMin != 4.5 {
		t.Fatalf("limits = %+v", spec.Limits)
	}
	if len(spec.Tools["v1"]) != 39 || spec.Docs != "hearth agent-docs" {
		t.Fatalf("tools / docs = %v / %s", spec.Tools, spec.Docs)
	}
}

func TestBandRowsValidationAndAgentGuard(t *testing.T) {
	svc, _ := newUITest(t)

	br4 := 4
	if _, err := svc.SetTheme(bg, ActorUser, ThemePatch{BandRows: &br4}, false); err != nil {
		t.Fatalf("user set band_rows=4 failed: %v", err)
	}
	l, err := svc.Layout(bg, LayoutDesktopHorizontal)
	if err != nil || l.Grid.BandRows != 4 {
		t.Fatalf("Layout horizontal Grid = %+v, err = %v", l.Grid, err)
	}

	brBad := 3
	if _, err := svc.SetTheme(bg, ActorUser, ThemePatch{BandRows: &brBad}, false); errCode(err) != "theme_out_of_range" {
		t.Fatalf("band_rows=3 err = %v, want theme_out_of_range", err)
	}
	br8 := 8
	if _, err := svc.SetTheme(bg, AgentActor("bot"), ThemePatch{BandRows: &br8}, false); errCode(err) != "param_not_agent_writable" {
		t.Fatalf("agent set band_rows err = %v, want param_not_agent_writable", err)
	}
}
