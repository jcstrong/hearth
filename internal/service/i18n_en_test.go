package service

import (
	"context"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
	"github.com/jcstrong/hearth/internal/widgetproxy"
)

func TestSettingsLocaleAndRevert(t *testing.T) {
	svc, _ := newUITest(t)
	ctx := bg

	s, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Locale != i18n.LocaleAuto {
		t.Fatalf("default locale = %q, want %q", s.Locale, i18n.LocaleAuto)
	}

	bad := "fr"
	if _, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{Locale: &bad}, false); code(err) != "invalid_settings" {
		t.Fatalf("invalid locale err = %v", err)
	}

	en := "en-US"
	res, err := svc.SetSettings(ctx, ActorUser, SettingsPatch{Locale: &en}, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Result.Locale != "en" {
		t.Fatalf("normalized locale = %q, want %q", res.Result.Locale, "en")
	}

	cs, err := svc.Changes(ctx, ChangeQuery{})
	if err != nil || len(cs) == 0 {
		t.Fatalf("changes = %+v err=%v", cs, err)
	}
	if cs[0].Summary != "Changed language to English" {
		t.Fatalf("summary = %q", cs[0].Summary)
	}

	if _, err := svc.Revert(ctx, ActorUser, res.ChangeID, false); err != nil {
		t.Fatal(err)
	}
	after, err := svc.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Locale != i18n.LocaleAuto {
		t.Fatalf("reverted locale = %q, want %q", after.Locale, i18n.LocaleAuto)
	}
}

func TestEnglishThemeBuiltinAndTemplate(t *testing.T) {
	svc, st := newUITest(t)
	svcs := New(svc.d)
	if err := svcs.Apps.EnsureBuiltinApps(bg); err != nil {
		t.Fatal(err)
	}
	enCtx := i18n.WithLocale(bg, i18n.LocaleEN)

	th, err := svc.Theme(enCtx)
	if err != nil {
		t.Fatal(err)
	}
	if th.Palettes[0].ID != "ink" || th.Palettes[0].Name != "Ink" {
		t.Fatalf("palette[0] = %+v, want Ink", th.Palettes[0])
	}

	apps, err := svc.HomeApps(enCtx)
	if err != nil {
		t.Fatal(err)
	}
	var sysApp *HomeApp
	for i := range apps {
		if apps[i].ID == "system" {
			sysApp = &apps[i]
			break
		}
	}
	if sysApp == nil || sysApp.Name != "System" || !strings.Contains(sysApp.Description, "CPU") {
		t.Fatalf("system app in en = %+v", sysApp)
	}

	// Custom name on builtin app is preserved.
	custom := "My NAS Box"
	if _, err := svc.SetAppearance(enCtx, ActorUser, "system", AppearancePatch{Name: &custom}, false); err != nil {
		t.Fatal(err)
	}
	renamed, err := svc.HomeApp(enCtx, "system")
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Name != custom {
		t.Fatalf("custom name = %q, want %q", renamed.Name, custom)
	}

	// Template widget in English.
	seedV1App(t, st, store.App{
		ID: "tpl", HostID: "local", Name: "Metrics", Kind: "link", Owner: "user",
		Source: "manual", Status: "active", URL: "http://127.0.0.1:8080/",
		Widgets:   `[{"name":"now","source":"template","sizes":["m"],"refresh":0,"template":{"kind":"metric"}}]`,
		CreatedAt: 1, UpdatedAt: 1,
	})
	page, isTpl, err := svc.ResolveTemplate(enCtx, "tpl", "now", widgetproxy.TemplateParams{Size: "m", Mode: uikit.ModeLight})
	if err != nil || !isTpl {
		t.Fatalf("ResolveTemplate err=%v isTpl=%v", err, isTpl)
	}
	html := string(page)
	if !strings.Contains(html, `<html lang="en"`) || !strings.Contains(html, "No data") {
		t.Fatalf("unexpected English template HTML: %s", html)
	}
}

func TestEnglishAgentPromptsAndDiag(t *testing.T) {
	svc, _ := goldenPromptSvc(t)
	enCtx := i18n.WithLocale(context.Background(), i18n.LocaleEN)

	conn, err := svc.AgentConnect(enCtx)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(conn.ConnectPrompt, "[Hearth Connect]") || !strings.Contains(conn.PublishPrompt, "[Hearth Task]") {
		t.Fatalf("unexpected English connect/publish prompts: %+v", conn)
	}

	for _, tc := range []struct {
		task string
		size uikit.Size
		want string
	}{
		{TaskWidget, uikit.SizeM, "Create M widget for"},
		{TaskPreview, "", "Create interactive preview page for"},
		{TaskAdapt, "", "Review or enhance"},
		{TaskIcon, "", "Create an app icon for"},
	} {
		p, err := svc.AgentPrompt(enCtx, "ss-node-manager", tc.task, tc.size)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p, tc.want) {
			t.Errorf("task %s prompt = %q, want %q", tc.task, p, tc.want)
		}
	}

	rep, err := New(svc.d).Diag.Run(enCtx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Checks) == 0 || rep.Checks[0].Title != "Notification Outlets" {
		t.Fatalf("diag check[0] = %+v", rep.Checks[0])
	}
}

func TestEnglishWarningsAndSysd(t *testing.T) {
	w := lintWarning(i18n.LocaleEN, widgetlint.Finding{
		Code: "hardcoded_color", File: "index.html", Line: 2,
		Message: "color is hardcoded", FixHint: "use CSS variable",
	})
	if !strings.Contains(w, "Fix: use CSS variable") || strings.Contains(w, "怎么改") {
		t.Fatalf("lintWarning(en) = %q", w)
	}
	if got := NoLoginWarningLoc(i18n.LocaleEN); !strings.Contains(got, "no authentication") {
		t.Fatalf("NoLoginWarningLoc(en) = %q", got)
	}
	if got := LingerNoteLoc(i18n.LocaleEN, false, ""); !strings.Contains(got, "linger is disabled") {
		t.Fatalf("LingerNoteLoc(en) = %q", got)
	}
	if got := i18n.T(i18n.LocaleEN, "static.note.vN", 2); !strings.Contains(got, "Static site version 2") {
		t.Fatalf("static.note.vN(en) = %q", got)
	}
}
