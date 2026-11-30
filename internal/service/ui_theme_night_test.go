package service

import (
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/uikit"
)

// TestThemeShipsNightTokens: the theme carries three token sets whatever the
// mode, and mode=night is a value of its own that never comes from "system".
func TestThemeShipsNightTokens(t *testing.T) {
	svc, _ := newUITest(t)
	th, err := svc.Theme(bg)
	if err != nil {
		t.Fatal(err)
	}
	if th.Params.Mode != "system" || th.Tokens.Night["canvas"] != "#000000" || th.Tokens.Night["scrim"] != "rgba(0, 0, 0, 0.70)" {
		t.Fatalf("default theme = %+v", th.Tokens)
	}
	if th.Tokens.TokensFor(uikit.ModeNight)["canvas"] != "#000000" {
		t.Fatalf("TokensFor(night) = %v", th.Tokens.TokensFor(uikit.ModeNight))
	}

	r := mustTheme(t, svc, ThemePatch{Mode: strp("night")})
	if r.Result.Params.Mode != "night" || r.Result.Tokens.Night["card"] == "" || r.Result.Tokens.Light["card"] == "" {
		t.Fatalf("night theme = %+v", r.Result)
	}
	if s := mustChangeSummary(t, svc, r.ChangeID); s != "模式改为夜间" {
		t.Fatalf("summary = %q", s)
	}
	// Back to following the system: light and dark are both still there for the browser to pick.
	r = mustTheme(t, svc, ThemePatch{Mode: strp("system")})
	if s := mustChangeSummary(t, svc, r.ChangeID); s != "模式改为跟随系统" {
		t.Fatalf("summary = %q", s)
	}
	if r.Result.Tokens.Light["canvas"] == "" || r.Result.Tokens.Dark["canvas"] == "" {
		t.Fatalf("system theme = %+v", r.Result.Tokens)
	}
	if _, err := svc.SetTheme(bg, ActorUser, ThemePatch{Mode: strp("auto")}, false); errCode(err) != "theme_out_of_range" {
		t.Fatalf("an unknown mode must be refused: %v", err)
	}
}

// TokensFor without a night set (a caller that only built two) falls back to
// dark rather than leaving the page unthemed.
func TestThemeTokensForFallsBackToDark(t *testing.T) {
	tok := ThemeTokens{Dark: uikit.TokenSet{"canvas": "dark"}}
	if tok.TokensFor(uikit.ModeNight)["canvas"] != "dark" || tok.TokensFor(uikit.ModeLight) != nil {
		t.Fatalf("fallback = %v", tok.TokensFor(uikit.ModeNight))
	}
	if tok.TokensFor(uikit.ModeDark)["canvas"] != "dark" {
		t.Fatalf("dark = %v", tok.TokensFor(uikit.ModeDark))
	}
}

// TestSpecNamesTheNewLayoutAndMode: agents read the grids, the layout model and
// the mode list from ui_spec.
func TestSpecNamesTheNewLayoutAndMode(t *testing.T) {
	svc, _ := newUITest(t)
	spec, err := svc.Spec(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Grids) != 4 || spec.Grids[LayoutPhoneHorizontal] != (uikit.Grid{Cols: 8, BandRows: 4}) {
		t.Fatalf("grids = %+v", spec.Grids)
	}
	if strings.Join(spec.Theme.Mode, ",") != "light,dark,night,system" {
		t.Fatalf("modes = %v", spec.Theme.Mode)
	}
	// The spec is what tells an agent that desktop-vertical is 8 columns wide on a tablet.
	for _, want := range []string{"desktop-vertical", "8 列", "竖屏", "phone-horizontal"} {
		if !strings.Contains(spec.LayoutModel, want) {
			t.Errorf("layout_model lacks %q: %q", want, spec.LayoutModel)
		}
	}
}
