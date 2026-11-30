package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
)

func TestHomeAppsDefaultIcons(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	// An app whose icon field is an emoji shows the emoji.
	if err := st.InsertApp(bg, store.App{ID: "d", HostID: "local", Name: "Delta", Icon: "🙂", Kind: "app", Owner: "t", Source: "cli", Status: "active", CreatedAt: 4, UpdatedAt: 4}); err != nil {
		t.Fatal(err)
	}
	apps, err := svc.HomeApps(bg)
	if err != nil || len(apps) != 4 {
		t.Fatalf("apps = %+v, %v", apps, err)
	}
	a := apps[0]
	if a.ID != "a" || a.Name != "Alpha" || a.LocalURL != "http://127.0.0.1:8000" || a.Icon.Type != "glyph" || a.Icon.Glyph.Char != "A" {
		t.Fatalf("app a = %+v", a)
	}
	if apps[3].Icon.Type != "emoji" || apps[3].Icon.Emoji != "🙂" {
		t.Fatalf("emoji app = %+v", apps[3].Icon)
	}
	raw, _ := json.Marshal(apps)
	if strings.Contains(string(raw), "SECRETKEYVALUE") {
		t.Fatal("notify key leaked into HomeApps")
	}
}

func TestSetAppearance(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	r, err := svc.SetAppearance(bg, AgentActor("bot"), "a", AppearancePatch{
		Name: strp("  Alpha Prime  "),
		Icon: &IconPatch{Src: strp("https://example.test/a.svg"), Dark: strp("data:image/png;base64,AAAA"), Mono: strp("https://example.test/m.svg"), Glyph: strp("Ω")},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "applied" || r.ChangeID == "" {
		t.Fatalf("result = %+v", r)
	}
	ic := r.Result.Icon
	if r.Result.Name != "Alpha Prime" || ic.Type != "image" || ic.Src != "https://example.test/a.svg" || ic.Dark != "data:image/png;base64,AAAA" || ic.Mono != "https://example.test/m.svg" || ic.Glyph.Char != "Ω" {
		t.Fatalf("home app = %+v", r.Result)
	}
	apps, _ := svc.HomeApps(bg)
	if apps[0].Name != "Alpha Prime" || apps[0].Icon.Src != "https://example.test/a.svg" || apps[1].Name != "Bravo" {
		t.Fatalf("persisted = %+v", apps[0])
	}
	app, _ := st.GetApp(bg, "a")
	if app.Name != "Alpha Prime" {
		t.Fatalf("apps.name = %q", app.Name)
	}
	row, _ := st.Reads().GetChange(bg, r.ChangeID)
	if row.Kind != "appearance" || row.Target != "app:a" || row.Actor != "agent:bot" || row.Before == nil || row.After == nil {
		t.Fatalf("change = %+v", row)
	}
	if s := mustChangeSummary(t, svc, r.ChangeID); !strings.Contains(s, "Alpha 改名为 Alpha Prime") {
		t.Fatalf("summary = %q", s)
	}

	// Partial patches keep the other fields; "" clears a field.
	r, err = svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Icon: &IconPatch{Dark: strp("")}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Result.Icon.Dark != "" || r.Result.Icon.Src != "https://example.test/a.svg" || r.Result.Icon.Mono == "" || r.Result.Name != "Alpha Prime" {
		t.Fatalf("partial patch = %+v", r.Result)
	}
	// An emoji is allowed as src and turns the icon into an emoji.
	r, err = svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Icon: &IconPatch{Src: strp("🚀")}}, false)
	if err != nil || r.Result.Icon.Type != "emoji" || r.Result.Icon.Emoji != "🚀" || r.Result.Icon.Src != "" {
		t.Fatalf("emoji src = %+v, %v", r.Result.Icon, err)
	}
	// Clearing everything returns to the resolver's own icon.
	r, err = svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Icon: &IconPatch{Src: strp(""), Mono: strp(""), Glyph: strp("")}}, false)
	if err != nil || r.Result.Icon.Type != "glyph" || r.Result.Icon.Glyph.Char != "A" {
		t.Fatalf("cleared = %+v, %v", r.Result.Icon, err)
	}
	if defs, _ := st.Reads().AppIconDefs(bg); len(defs) != 0 {
		t.Fatalf("icon_def should be NULL again: %v", defs)
	}
}

func TestSetAppearanceValidation(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	bigData := "data:image/png;base64," + strings.Repeat("A", 64*1024)
	tests := []struct {
		name  string
		patch AppearancePatch
		want  string
	}{
		{"empty patch", AppearancePatch{}, "empty_patch"},
		{"blank name", AppearancePatch{Name: strp("   ")}, "invalid_name"},
		{"long name", AppearancePatch{Name: strp(strings.Repeat("名", 41))}, "invalid_name"},
		{"ftp src", AppearancePatch{Icon: &IconPatch{Src: strp("ftp://x.test/a.png")}}, "invalid_icon"},
		{"url without host", AppearancePatch{Icon: &IconPatch{Src: strp("https://")}}, "invalid_icon"},
		{"plain text src", AppearancePatch{Icon: &IconPatch{Src: strp("hello")}}, "invalid_icon"},
		{"two emoji", AppearancePatch{Icon: &IconPatch{Src: strp("🙂🙂")}}, "invalid_icon"},
		{"emoji in dark", AppearancePatch{Icon: &IconPatch{Dark: strp("🙂")}}, "invalid_icon"},
		{"emoji in mono", AppearancePatch{Icon: &IconPatch{Mono: strp("🙂")}}, "invalid_icon"},
		{"oversized data", AppearancePatch{Icon: &IconPatch{Src: strp(bigData)}}, "invalid_icon"},
		{"data not image", AppearancePatch{Icon: &IconPatch{Src: strp("data:text/html;base64,AAAA")}}, "invalid_icon"},
		{"two-char glyph", AppearancePatch{Icon: &IconPatch{Glyph: strp("AB")}}, "invalid_icon"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.SetAppearance(bg, ActorUser, "a", tc.patch, false); errCode(err) != tc.want {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
		})
	}
	if _, err := svc.SetAppearance(bg, ActorUser, "zzz", AppearancePatch{Name: strp("x")}, false); errCode(err) != "app_not_found" {
		t.Fatalf("unknown app: %v", err)
	}
	if _, err := svc.SetAppearance(bg, "nobody", "a", AppearancePatch{Name: strp("x")}, false); errCode(err) != "invalid_actor" {
		t.Fatalf("actor: %v", err)
	}
	// The limits themselves are accepted: exactly 64KB of data, 40 characters, one-character glyph.
	okData := "data:image/png;base64," + strings.Repeat("A", 64*1024-len("data:image/png;base64,"))
	if _, err := svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Name: strp(strings.Repeat("名", 40)), Icon: &IconPatch{Src: strp(okData), Glyph: strp("名")}}, false); err != nil {
		t.Fatalf("limits: %v", err)
	}
	// Only the last, valid call was recorded.
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 1 {
		t.Fatalf("changes = %d", len(ch))
	}
}

func TestSetAppearanceDryRun(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	r, err := svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Name: strp("Renamed"), Icon: &IconPatch{Src: strp("🚀")}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "dry_run" || r.ChangeID != "" || r.Result.Name != "Renamed" || r.Result.Icon.Type != "emoji" {
		t.Fatalf("dry run = %+v", r)
	}
	apps, _ := svc.HomeApps(bg)
	if apps[0].Name != "Alpha" || apps[0].Icon.Type != "glyph" {
		t.Fatalf("dry run wrote: %+v", apps[0])
	}
	if ch, _ := svc.Changes(bg, ChangeQuery{}); len(ch) != 0 {
		t.Fatalf("dry run recorded %d changes", len(ch))
	}
	// Same values again: nothing to record.
	r, err = svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Name: strp("Alpha")}, false)
	if err != nil || r.ChangeID != "" || len(r.Warnings) == 0 {
		t.Fatalf("no-op = %+v, %v", r, err)
	}
}

func TestIconFile(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	if _, err := svc.IconFile(bg, "a", ""); errCode(err) != "icon_not_found" {
		t.Fatalf("default resolver has no files: %v", err)
	}
	if _, err := svc.IconFile(bg, "a", "dark"); errCode(err) != "icon_not_found" {
		t.Fatalf("dark: %v", err)
	}
	if _, err := svc.IconFile(bg, "a", "neon"); errCode(err) != "invalid_variant" {
		t.Fatalf("variant: %v", err)
	}
	if _, err := svc.IconFile(bg, "zzz", ""); errCode(err) != "app_not_found" {
		t.Fatalf("unknown app: %v", err)
	}
}

// A custom resolver (the B8 icon pipeline) is used for metadata and files, and
// the appearance overlay is applied on top of its metadata.
type stubIcons struct{}

func (stubIcons) Meta(_ context.Context, app App) (IconMeta, error) {
	return IconMeta{Type: "image", Src: "/api/apps/" + app.ID + "/icon", Glyph: glyphFor(app.Name)}, nil
}

func (stubIcons) File(_ context.Context, app App, variant string) (IconFile, error) {
	return IconFile{ContentType: "image/png", Data: []byte(app.ID + variant), ETag: `"x"`}, nil
}

func TestCustomIconResolver(t *testing.T) {
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := New(Deps{Store: st, Icons: stubIcons{}}).UI
	seedABC(t, st)
	apps, _ := svc.HomeApps(bg)
	if apps[0].Icon.Src != "/api/apps/a/icon" {
		t.Fatalf("meta = %+v", apps[0].Icon)
	}
	f, err := svc.IconFile(bg, "b", "mono")
	if err != nil || string(f.Data) != "bmono" || f.ContentType != "image/png" {
		t.Fatalf("file = %+v, %v", f, err)
	}
	if _, err := svc.SetAppearance(bg, ActorUser, "a", AppearancePatch{Icon: &IconPatch{Mono: strp("https://x.test/m.svg")}}, false); err != nil {
		t.Fatal(err)
	}
	apps, _ = svc.HomeApps(bg)
	if apps[0].Icon.Src != "/api/apps/a/icon" || apps[0].Icon.Mono != "https://x.test/m.svg" {
		t.Fatalf("overlay should only replace what was stored: %+v", apps[0].Icon)
	}
}

func TestAppContext(t *testing.T) {
	svc, st := newUITest(t)
	seedABC(t, st)
	h, v := LayoutDesktopHorizontal, LayoutDesktopVertical
	mustOp(t, svc, h, LayoutOp{Op: "resize", Key: "app:b", Size: "m"})
	mustOp(t, svc, h, LayoutOp{Op: "remove", AppID: "c"})
	mustOp(t, svc, LayoutPhoneVertical, LayoutOp{Op: "place", AppID: "b", Index: intp(0)})

	ctx, err := svc.AppContext(bg, "b")
	if err != nil {
		t.Fatal(err)
	}
	if ctx.App.ID != "b" || ctx.Owner != "tester" || len(ctx.Layouts) != 4 || ctx.Widgets == nil || len(ctx.Widgets) != 0 {
		t.Fatalf("context = %+v", ctx)
	}
	pos := map[LayoutID]AppPosition{}
	for _, p := range ctx.Layouts {
		pos[p.Layout] = p
	}
	if pos[h].Index != 1 || pos[h].Size != "m" || pos[h].Hidden {
		t.Fatalf("horizontal = %+v", pos[h])
	}
	if pos[v].Index != 1 || pos[v].Size != "m" {
		t.Fatalf("vertical (generated from horizontal) = %+v", pos[v])
	}
	if pos[LayoutPhoneVertical].Index != 0 {
		t.Fatalf("phone = %+v", pos[LayoutPhoneVertical])
	}
	for _, want := range []string{
		"Hearth 应用上下文", "- app_id: b", "- 名称: Bravo", "- 说明: 无", "- 本地地址: http://127.0.0.1:8000",
		"- 远程地址: 未暴露", "- 代码目录: 未登记", "- 归属: tester",
		"主屏位置: 桌面横向第 2 个（m 4×2）；手机第 1 个（m）；手机横屏第 2 个（m）", "hearth agent-docs", "`ui_spec`",
	} {
		if !strings.Contains(ctx.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, ctx.Prompt)
		}
	}
	raw, _ := json.Marshal(ctx)
	if strings.Contains(string(raw), "SECRETKEYVALUE") || strings.Contains(ctx.Prompt, "SECRETKEYVALUE") {
		t.Fatal("the notify key must not appear in the context")
	}
	// The prompt shows how to notify but names the key only as a variable.
	if strings.Contains(ctx.Prompt, "$HEARTH_NOTIFY_KEY") != (ctx.Notify.Endpoint != "") {
		t.Fatalf("the notify example and notify.endpoint must come together:\n%s\n%+v", ctx.Prompt, ctx.Notify)
	}

	// A hidden app says so; the flow decides which desktop layout is named.
	hidden, err := svc.AppContext(bg, "c")
	if err != nil || !strings.Contains(hidden.Prompt, "桌面横向已隐藏") {
		t.Fatalf("hidden prompt = %q, %v", hidden.Prompt, err)
	}
	mustTheme(t, svc, ThemePatch{Flow: strp("vertical")})
	ctx, _ = svc.AppContext(bg, "b")
	if !strings.Contains(ctx.Prompt, "桌面纵向第 2 个（m 4×2）") {
		t.Fatalf("vertical-flow prompt = %q", ctx.Prompt)
	}
	if _, err := svc.AppContext(bg, "zzz"); errCode(err) != "app_not_found" {
		t.Fatalf("unknown app: %v", err)
	}
}

func TestAppContextWithRemoteURLAndWorkdir(t *testing.T) {
	svc, st := newUITest(t)
	err := st.InsertApp(bg, store.App{
		ID: "jjz", HostID: "local", Name: "进京证管家", Description: "证件到期提醒", Kind: "app", Owner: "openclaw", Source: "mcp", Status: "active",
		LocalURL: "http://127.0.0.1:8137", RemoteURL: "https://box.tail8e2c.ts.net:8443/", Workdir: "/home/jun/apps/jjz", CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := svc.AppContext(bg, "jjz")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"- 说明: 证件到期提醒", "- 远程地址: https://box.tail8e2c.ts.net:8443/", "- 代码目录: /home/jun/apps/jjz", "- 归属: openclaw"} {
		if !strings.Contains(ctx.Prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, ctx.Prompt)
		}
	}
	if ctx.Workdir != "/home/jun/apps/jjz" {
		t.Fatalf("workdir = %q", ctx.Workdir)
	}
}

func TestSystemInfo(t *testing.T) {
	svc, _ := newUITest(t)
	info, err := svc.SystemInfo(bg)
	if err != nil || info.Hostname == "" || info.Version == "" {
		t.Fatalf("info = %+v, %v", info, err)
	}
}

func TestGlyphAndEmojiHelpers(t *testing.T) {
	if got := fnv1a32("a"); got != 0xe40c292c {
		t.Fatalf("fnv1a32(a) = %#x", got)
	}
	if fnv1a32("") != 2166136261 {
		t.Fatal("fnv1a32 of the empty string must be the offset basis")
	}
	g := glyphFor("nextcloud")
	if g.Char != "N" {
		t.Fatalf("char = %q", g.Char)
	}
	for _, c := range []string{g.Light.BG, g.Light.FG, g.Dark.BG, g.Dark.FG} {
		if !hexRe.MatchString(c) {
			t.Fatalf("colour %q is not #RRGGBB", c)
		}
	}
	if g != glyphFor("nextcloud") || g == glyphFor("jellyfin") {
		t.Fatal("glyph must be deterministic and depend on the name")
	}
	for name, want := range map[string]string{"进京证": "进", "  hearth": "H", "": "?", "9lives": "9"} {
		if got := firstChar(name); got != want {
			t.Fatalf("firstChar(%q) = %q, want %q", name, got, want)
		}
	}

	emoji := map[string]bool{
		"🙂": true, "⚡": true, "☺️": true, "👍🏽": true, "👨‍👩‍👧": true, "🇨🇳": true, "1️⃣": true,
		"🙂🙂": false, "🇨🇳🇺🇸": false, "a": false, "2": false, "": false, "🙂a": false, "http://x": false, "\u200d": false,
		"\ufe0f": false, "🙂\u200d": false,
	}
	for s, want := range emoji {
		if got := isSingleEmoji(s); got != want {
			t.Fatalf("isSingleEmoji(%q) = %v, want %v", s, got, want)
		}
	}
}
