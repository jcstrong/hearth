package service

import (
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

func TestKitCSS(t *testing.T) {
	svc, _ := newUITest(t)

	// Desktop keeps the desktop-only values and drops every phone branch.
	desktop, err := svc.KitCSS(bg, uikit.ModeLight, false)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(desktop, "\n")
	if lines[0] != "/* Hearth widget kit v1 */" {
		t.Fatalf("first line = %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], ":root{color-scheme:light;--") {
		t.Fatalf("root line = %q", lines[1])
	}
	if !strings.HasSuffix(lines[1], `--font:`+widgetFont+`;--pad:16px;--hero:40px}`) {
		t.Fatalf("root line tail = %q", lines[1])
	}
	if i, j := strings.Index(desktop, "--accent:"), strings.Index(desktop, "--bad:"); i < 0 || j < 0 || i > j {
		t.Fatalf("tokens must be sorted by name: accent at %d, bad at %d", i, j)
	}
	for _, base := range kitBaseLines {
		if !strings.Contains(desktop, base) {
			t.Errorf("missing base rule %q", base)
		}
	}
	if !strings.Contains(desktop, "font-variant-numeric:tabular-nums") {
		t.Error("kit base must enable tabular-nums")
	}
	for _, want := range []string{
		":root[data-size=s]{--pad:14px;--hero:34px}",
		":root[data-size=xl]{--pad:20px;--hero:44px}",
		".kpis{", ".kpi{", ".split{", ".skel{", ".dot.warn{",
	} {
		if !strings.Contains(desktop, want) {
			t.Errorf("desktop output missing %q", want)
		}
	}
	if strings.Contains(desktop, ".stats strong{font-size:18px}") {
		t.Error("desktop must drop the phone-only .stats rule")
	}
	for _, line := range strings.Split(desktop, "\n") {
		if strings.Contains(line, ":root[data-device=phone]") {
			t.Fatalf("desktop output still has a phone branch: %q", line)
		}
	}

	// Phone inlines the phone branches.
	phone, err := svc.KitCSS(bg, uikit.ModeDark, true)
	if err != nil {
		t.Fatal(err)
	}
	lines = strings.Split(phone, "\n")
	if !strings.HasPrefix(lines[1], ":root{color-scheme:dark;--") {
		t.Fatalf("root line = %q", lines[1])
	}
	if !strings.HasSuffix(lines[1], `--pad:12px;--hero:32px}`) {
		t.Fatalf("root line tail = %q", lines[1])
	}
	for _, want := range []string{
		".stats strong{font-size:18px}",
		".spark{height:38%}",
		".kpi strong{font-size:17px}",
		":root[data-size=s]{--pad:12px;--hero:28px}",
		":root[data-size=l],:root[data-size=xl]{--pad:14px;--hero:34px}",
	} {
		if !strings.Contains(phone, want) {
			t.Errorf("phone output missing %q", want)
		}
	}
	if strings.Contains(phone, ":root[data-device=phone] .") {
		t.Error("phone output must inline the phone branches")
	}

	// Night keeps dark's color-scheme and brings its own, deeper tokens.
	night, err := svc.KitCSS(bg, uikit.ModeNight, false)
	if err != nil {
		t.Fatal(err)
	}
	lines = strings.Split(night, "\n")
	if !strings.HasPrefix(lines[1], ":root{color-scheme:dark;--") {
		t.Fatalf("night root line = %q", lines[1])
	}
	if !strings.Contains(night, "--canvas:#000000;") || !strings.Contains(night, "--scrim:rgba(0, 0, 0, 0.70);") {
		t.Fatalf("night tokens missing: %s", lines[1])
	}
	if strings.Contains(night, "night") {
		t.Errorf("color-scheme has no night value: %q", lines[1])
	}
	for _, base := range kitBaseLines {
		if !strings.Contains(phone, base) {
			t.Errorf("missing base rule %q", base)
		}
	}
}

func TestWidgetUpstream(t *testing.T) {
	svc, st := newUITest(t)
	mustInsert := func(a store.App) {
		t.Helper()
		if err := st.InsertApp(bg, a); err != nil {
			t.Fatal(err)
		}
	}
	widgets := `[{"name":"status","sizes":["s","m"],"refresh":600}]`
	mustInsert(store.App{ID: "svc", HostID: "local", Name: "Svc", Kind: "service", Owner: "t", Source: "cli",
		Status: "active", Port: 5111, Widgets: widgets, CreatedAt: 1, UpdatedAt: 1})
	mustInsert(store.App{ID: "site", HostID: "local", Name: "Site", Kind: "static", Owner: "t", Source: "cli",
		Status: "active", Port: 17800, Widgets: `[{"name":"today","sizes":["m","l"],"refresh":0}]`, CreatedAt: 2, UpdatedAt: 2})
	mustInsert(store.App{ID: "lnk", HostID: "local", Name: "Lnk", Kind: "link", Owner: "t", Source: "manual",
		Status: "active", URL: "http://192.168.1.10:2283/", Widgets: widgets, CreatedAt: 3, UpdatedAt: 3})

	cases := []struct {
		appID, name, want, code string
	}{
		{"svc", "status", "http://127.0.0.1:5111", ""},
		{"site", "today", "http://127.0.0.1:17800", ""},
		{"svc", "nope", "", "widget_not_found"},
		{"lnk", "status", "", "widget_not_found"}, // links never serve size pages
		{"ghost", "x", "", "widget_not_found"},
	}
	for _, tc := range cases {
		got, err := svc.WidgetUpstream(bg, tc.appID, tc.name)
		if tc.code != "" {
			if errCode(err) != tc.code {
				t.Errorf("%s/%s: err = %v, want %s", tc.appID, tc.name, err, tc.code)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s/%s: %v", tc.appID, tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s/%s = %q, want %q", tc.appID, tc.name, got, tc.want)
		}
	}
}
