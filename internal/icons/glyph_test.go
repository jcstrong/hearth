package icons

import (
	"regexp"
	"testing"
)

var hexColor = regexp.MustCompile(`^#[0-9A-F]{6}$`)

func TestGlyphFirstChar(t *testing.T) {
	cases := []struct{ name, want string }{
		{"hearth", "H"},
		{"  spaced name", "S"},
		{"进京证管家", "进"},
		{"", "?"},
		{"123", "1"},
	}
	for _, c := range cases {
		if got := glyphFor(c.name).Char; got != c.want {
			t.Errorf("glyphFor(%q).Char = %q want %q", c.name, got, c.want)
		}
	}
}

func TestGlyphColors(t *testing.T) {
	g := glyphFor("Demo App")
	for _, c := range []string{g.Light.BG, g.Light.FG, g.Dark.BG, g.Dark.FG} {
		if !hexColor.MatchString(c) {
			t.Errorf("color %q is not #RRGGBB", c)
		}
	}
	if g.Light.BG == g.Light.FG {
		t.Error("light bg and fg must differ")
	}
	if g.Dark.BG == g.Dark.FG {
		t.Error("dark bg and fg must differ")
	}
	// deterministic
	if glyphFor("Demo App") != g {
		t.Error("glyph must be deterministic")
	}
	// hue comes from the name: different names usually give different colours
	a, b := glyphFor("Alpha"), glyphFor("Beta")
	if a.Light.BG == b.Light.BG && a.Light.FG == b.Light.FG {
		t.Error("two names produced identical colours")
	}
}

func TestIsSingleEmoji(t *testing.T) {
	yes := []string{"🔥", "🙂", "🇨🇳", "👨‍👩‍👧", "1️⃣", "❤️"}
	no := []string{"", "abc", "🔥🔥", "ok 🔥", " "}
	for _, s := range yes {
		if !isSingleEmoji(s) {
			t.Errorf("isSingleEmoji(%q) = false", s)
		}
	}
	for _, s := range no {
		if isSingleEmoji(s) {
			t.Errorf("isSingleEmoji(%q) = true", s)
		}
	}
}
