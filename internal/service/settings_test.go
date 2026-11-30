package service

import (
	"os"
	"strings"
	"testing"
)

func TestSettingsValidation(t *testing.T) {
	svc, _ := newUITest(t)
	ctx := bg

	long := strings.Repeat("名", 41)
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &long}, false); code(err) != "invalid_settings" {
		t.Fatalf("41-char name err = %v", err)
	}
	_, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &long}, false)
	if hint := fixHint(err); hint != "display name must be at most 40 characters" {
		t.Fatalf("fix_hint = %q", hint)
	}
	bad := "lib:nope"
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{Favicon: &bad}, false); code(err) != "invalid_icon" {
		t.Fatalf("unknown lib slug err = %v", err)
	}
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{}, false); code(err) != "empty_patch" {
		t.Fatalf("empty patch err = %v", err)
	}

	// dry run validates but writes nothing
	name := "家里的服务器"
	res, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &name}, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusDryRun || res.Result.DisplayName != name || res.Result.Version != 1 {
		t.Fatalf("dry run = %+v", res)
	}
	s, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.DisplayName != "" || s.Favicon != "" || s.FaviconHref != "/logo.svg" || s.Version != 0 {
		t.Fatalf("settings after dry run = %+v", s)
	}

	// 40 characters is the accepted maximum
	ok := strings.Repeat("名", 40)
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &ok}, false); err != nil {
		t.Fatalf("40-char name err = %v", err)
	}
}

func TestSettingsSummaryAndRevert(t *testing.T) {
	svc, _ := newUITest(t)
	ctx := bg
	summary := func() string {
		t.Helper()
		cs, err := svc.Changes(ctx, ChangeQuery{})
		if err != nil || len(cs) == 0 {
			t.Fatalf("changes = %+v err=%v", cs, err)
		}
		return cs[0].Summary
	}

	// only the name
	n1 := "家里的服务器"
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &n1}, false); err != nil {
		t.Fatal(err)
	}
	if s := summary(); s != "主屏名称改为 家里的服务器" {
		t.Fatalf("summary = %q", s)
	}
	// only the favicon
	f1 := "lib:immich"
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{Favicon: &f1}, false); err != nil {
		t.Fatal(err)
	}
	if s := summary(); s != "更换 Favicon" {
		t.Fatalf("summary = %q", s)
	}
	// both → the generic summary
	n2, f2 := "", "🔥"
	res, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &n2, Favicon: &f2}, false)
	if err != nil {
		t.Fatal(err)
	}
	if s := summary(); s != "修改主屏设置" {
		t.Fatalf("summary = %q", s)
	}
	if s, _ := svc.Settings(ctx); s.DisplayName != "" || s.Favicon != "🔥" || s.Version != 3 {
		t.Fatalf("settings = %+v", s)
	}

	// revert: both values return and the version bumps once more
	if _, err := svc.Revert(ctx, ActorUser, res.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	s, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.DisplayName != n1 || s.Favicon != f1 || s.FaviconHref != "/api/iconlib/immich" || s.Version != 4 {
		t.Fatalf("settings after revert = %+v", s)
	}
}

func TestSettingsClearNameSummary(t *testing.T) {
	svc, _ := newUITest(t)
	ctx := bg
	// clearing the name falls back to the machine hostname
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown"
	}
	n := "家里的服务器"
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &n}, false); err != nil {
		t.Fatal(err)
	}
	empty := ""
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{DisplayName: &empty}, false); err != nil {
		t.Fatal(err)
	}
	cs, err := svc.Changes(ctx, ChangeQuery{})
	if err != nil || len(cs) != 2 {
		t.Fatalf("changes = %+v err=%v", cs, err)
	}
	if cs[0].Summary != "主屏名称改为 "+host {
		t.Fatalf("summary = %q, want …%q", cs[0].Summary, host)
	}
	// an empty display name still yields the plain favicon default
	s, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.DisplayName != "" || s.FaviconHref != "/logo.svg" || s.Version != 2 {
		t.Fatalf("settings = %+v", s)
	}
}

func TestFaviconHref(t *testing.T) {
	cases := map[string]string{
		"":                               "/logo.svg",
		"lib:immich":                     "/api/iconlib/immich",
		"data:image/png;base64,AAAA":     "data:image/png;base64,AAAA",
		"https://x/i.png":                "https://x/i.png",
		"http://192.168.1.2/favicon.ico": "http://192.168.1.2/favicon.ico",
		"🔥":                              "data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%20viewBox%3D%220%200%20100%20100%22%3E%3Ctext%20x%3D%2250%22%20y%3D%2254%22%20font-size%3D%2284%22%20text-anchor%3D%22middle%22%20dominant-baseline%3D%22middle%22%3E%F0%9F%94%A5%3C%2Ftext%3E%3C%2Fsvg%3E",
	}
	for in, want := range cases {
		if got := faviconHref(in); got != want {
			t.Errorf("faviconHref(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEncodeURIComponent(t *testing.T) {
	cases := map[string]string{
		"a b/é":     "a%20b%2F%C3%A9",
		"!~*'()-_.": "!~*'()-_.",
		"AZaz09":    "AZaz09",
		"<svg>":     "%3Csvg%3E",
		"\"中文\"":    "%22%E4%B8%AD%E6%96%87%22",
	}
	for in, want := range cases {
		if got := encodeURIComponent(in); got != want {
			t.Errorf("encodeURIComponent(%q) = %q, want %q", in, got, want)
		}
	}
}
