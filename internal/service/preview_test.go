package service

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
)

// previewPageOf is a server standing in for a page a preview leads to,
// answering every request with these headers and counting the requests.
func previewPageOf(t *testing.T, headers map[string]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		_, _ = io.WriteString(w, "<!doctype html><title>page</title>")
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// Declarations a preview state is read with.
const (
	declRegion = `{"name":"region-m","source":"embed","sizes":["m"],"refresh":0,"embed":{"url":"http://192.168.1.10:8080/","crop":{"ref_width":800,"ref_height":600,"x":0,"y":0,"w":400,"h":300}}}`
	declNow    = `{"name":"now","source":"template","sizes":["m"],"refresh":600,"template":{"kind":"metric"}}`
	declPanel  = `{"name":"panel","source":"page","sizes":["l"],"refresh":0,"page":{"hosting":"hearth","version":1}}`
	declAlone  = `{"name":"preview","source":"page","sizes":[],"refresh":0,"page":{"hosting":"hearth","version":1}}`
)

// What an app's preview state says, read off what is stored.
func TestPreviewStateOf(t *testing.T) {
	list := func(ws ...string) string { return `[` + strings.Join(ws, ",") + `]` }
	for _, tc := range []struct {
		name string
		app  store.App
		want PreviewState
	}{
		{"nothing", store.App{},
			PreviewState{Source: PreviewDefault, Orientation: previewAuto, Shows: PreviewShowsCard, HostedPages: []string{}}},
		{"only a framed region", store.App{Widgets: list(declRegion)},
			PreviewState{Source: PreviewDefault, Orientation: previewAuto, Shows: PreviewShowsCard, HostedPages: []string{}}},
		{"a template and a page", store.App{Widgets: list(declNow, declPanel)},
			PreviewState{Source: PreviewDefault, Orientation: previewAuto, Shows: PreviewShowsWidget, ShownWidget: "panel", HostedPages: []string{}}},
		{"a template and a region", store.App{Widgets: list(declNow, declRegion)},
			PreviewState{Source: PreviewDefault, Orientation: previewAuto, Shows: PreviewShowsWidget, ShownWidget: "now", HostedPages: []string{}}},
		{"a page for the preview alone", store.App{Widgets: list(declAlone, declNow)},
			PreviewState{Source: PreviewDefault, Orientation: previewAuto, Shows: PreviewShowsWidget, ShownWidget: "now", HostedPages: []string{"preview"}}},
		{"an external address", store.App{PreviewURL: "http://192.168.1.10:32400/web/", PreviewOrientation: "landscape"},
			PreviewState{Source: PreviewExternal, URL: "http://192.168.1.10:32400/web/", Orientation: "landscape", Shows: PreviewShowsPage, HostedPages: []string{}}},
		{"a hosted page", store.App{ID: "plex", PreviewURL: "/w/plex/preview", Widgets: list(declAlone)},
			PreviewState{Source: PreviewHosted, URL: "/w/plex/preview", Orientation: previewAuto, Widget: "preview", Shows: PreviewShowsPage, HostedPages: []string{"preview"}}},
		{"a hosted page with a size", store.App{ID: "plex", PreviewURL: "/w/plex/panel", Widgets: list(declPanel)},
			PreviewState{Source: PreviewHosted, URL: "/w/plex/panel", Orientation: previewAuto, Widget: "panel", Shows: PreviewShowsPage, HostedPages: []string{}}},
		{"a hosted page that is gone", store.App{ID: "plex", PreviewURL: "/w/plex/preview"},
			PreviewState{Source: PreviewHosted, URL: "/w/plex/preview", Orientation: previewAuto, Widget: "preview", Missing: true, Shows: PreviewShowsPage, HostedPages: []string{}}},
		{"another app's hosted page", store.App{ID: "plex", PreviewURL: "/w/other/preview", Widgets: list(declAlone)},
			PreviewState{Source: PreviewHosted, URL: "/w/other/preview", Orientation: previewAuto, Missing: true, Shows: PreviewShowsPage, HostedPages: []string{"preview"}}},
		{"a hosted page with a query, never stored by a write", store.App{ID: "plex", PreviewURL: "/w/plex/preview?x=1", Widgets: list(declAlone)},
			PreviewState{Source: PreviewHosted, URL: "/w/plex/preview?x=1", Orientation: previewAuto, Missing: true, Shows: PreviewShowsPage, HostedPages: []string{"preview"}}},
	} {
		tc.app.HostID, tc.app.Kind, tc.app.Status = "local", "service", "active"
		if got := previewStateOf(tc.app); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", tc.name, got, tc.want)
		}
	}
}

// The app's own page, as the server names it: where a region of it is
// declared from.
func TestAppPageAddress(t *testing.T) {
	for _, tc := range []struct{ name, local, link, want string }{
		{"a link elsewhere", "", "https://example.com/web/", "https://example.com/web/"},
		{"a link on this machine", "http://192.168.1.10:32400/", "http://192.168.1.10:32400/web/index.html", "http://192.168.1.10:32400/web/index.html"},
		{"the link's query and fragment", "http://192.168.1.10:32400/", "http://192.168.1.10:32400/?library=1#top", "http://192.168.1.10:32400/?library=1#top"},
		{"the link is the root", "http://192.168.1.10:32400/", "http://192.168.1.10:32400/", "http://192.168.1.10:32400/"},
		{"a local address with a path", "http://127.0.0.1:8080/app/", "http://192.168.1.10:8080/app/", "http://127.0.0.1:8080/app/"},
		{"a service by its local address", "http://127.0.0.1:8080", "", "http://127.0.0.1:8080"},
		{"nothing", "", "", ""},
		{"a local address that is not http", "ftp://192.168.1.10/", "http://192.168.1.10/web/", "http://192.168.1.10/web/"},
		{"a link that is not http", "http://192.168.1.10:32400/", "javascript:alert(1)", "http://192.168.1.10:32400/"},
	} {
		if got := appPageAddress(store.App{LocalURL: tc.local, URL: tc.link}); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// previewLineOf is the prompt's preview line of an app, and the state the
// context carries next to it.
func previewLineOf(t *testing.T, svc *Services, id string) (string, PreviewState) {
	t.Helper()
	c, err := svc.UI.AppContext(bg, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(c.Prompt, "\n") {
		if strings.HasPrefix(line, "- 预览: ") {
			return line, c.Preview
		}
	}
	t.Fatalf("the prompt has no preview line:\n%s", c.Prompt)
	return "", PreviewState{}
}

// app_context carries the preview state, and the prompt says it in one line
// that also tells how to look at the page and to change it.
func TestAppContextPreviewLine(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	howTo := func(id string) string {
		return "查看能否嵌入：hearth app preview-check " + id + "（MCP app_preview_check）；" +
			"改地址或画幅：hearth app meta " + id + " --preview-url <地址|/w/<app_id>/<name>，留空恢复默认> [--preview-orientation auto|portrait|landscape]（MCP app_set_meta 的 preview_url / preview_orientation）。"
	}
	for _, tc := range []struct{ id, widgets, url, orientation, text, aspect string }{
		{"bare", "", "", "", "未设置预览地址，空格预览显示应用卡片，不加载应用自己的页面；应用自己的页面能否被嵌入未检查", "自动"},
		{"card-page", `[` + declAlone + `]`, "", "", "未设置预览地址，空格预览显示应用卡片，不加载应用自己的页面；应用自己的页面能否被嵌入未检查；已有托管预览页 preview，未设为预览地址", "自动"},
		{"widget", `[` + declNow + `,` + declAlone + `]`, "", "", "未设置预览地址，空格预览显示组件 now 的页面，不加载应用自己的页面；应用自己的页面能否被嵌入未检查；已有托管预览页 preview，未设为预览地址", "自动"},
		{"hosted", `[` + declAlone + `]`, "/w/hosted/preview", "portrait", "Hearth 托管的预览页 /w/hosted/preview（widget_set as_preview 登记的 preview），可以嵌入", "竖屏"},
		{"gone", `[]`, "/w/gone/preview", "", "Hearth 托管的预览页 /w/gone/preview 已被移除，预览会打不开", "自动"},
		{"foreign", `[` + declAlone + `]`, "/w/other/preview", "", "Hearth 托管的预览页 /w/other/preview 指向的托管页不存在，预览会打不开", "自动"},
		{"external", "", "https://example.com/tv/", "landscape", "外部地址 https://example.com/tv/，能否被嵌入未检查（主屏经 HTTPS 打开时只有 HTTPS 地址能显示）", "横屏"},
	} {
		seedV1App(t, st, store.App{ID: tc.id, HostID: "local", Name: tc.id, Kind: "link", Source: "manual", Owner: "user", Status: "active",
			URL: "http://192.168.1.10:32400/web/", Widgets: tc.widgets, PreviewURL: tc.url, PreviewOrientation: tc.orientation, CreatedAt: 1, UpdatedAt: 1})
		line, state := previewLineOf(t, svc, tc.id)
		if want := "- 预览: " + tc.text + "；画幅 " + tc.aspect + "。" + howTo(tc.id); line != want {
			t.Errorf("%s:\n got %s\nwant %s", tc.id, line, want)
		}
		app, err := st.GetApp(bg, tc.id)
		if err != nil || !reflect.DeepEqual(state, previewStateOf(app)) {
			t.Errorf("%s: context preview = %+v, want %+v (err %v)", tc.id, state, previewStateOf(app), err)
		}
	}
	// The line sits after the app's sizes, before what browsers measured.
	seedV1App(t, st, store.App{ID: "sized", HostID: "local", Name: "sized", Kind: "service", Owner: "o", Source: "cli", Status: "active",
		Widgets: `[` + declNow + `]`, CreatedAt: 2, UpdatedAt: 2})
	c, err := svc.UI.AppContext(bg, "sized")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(c.Prompt, "\n")
	i := -1
	for j, line := range lines {
		if strings.HasPrefix(line, "- 预览: ") {
			i = j
		}
	}
	if i < 1 || !strings.HasPrefix(lines[i-1], "- 显示尺寸: now（m）") || !strings.HasPrefix(lines[i+1], "- 实测反馈: ") {
		t.Fatalf("the preview line is not between 显示尺寸 and 实测反馈:\n%s", c.Prompt)
	}
}

// What a preview check comes to, per source: a page Hearth hosts needs no
// request, one outside is asked, and with nothing set the app's own page is.
func TestPreviewCheck(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	deny, denyHits := previewPageOf(t, map[string]string{"X-Frame-Options": "DENY"})
	open, openHits := previewPageOf(t, nil)
	listed, listedHits := previewPageOf(t, map[string]string{"Content-Security-Policy": "frame-ancestors " + framingOrigin})
	seed := func(id, kind, url, local, preview, widgets string) {
		t.Helper()
		seedV1App(t, st, store.App{ID: id, HostID: "local", Name: id, Kind: kind, Source: "manual", Owner: "user", Status: "active",
			URL: url, LocalURL: local, PreviewURL: preview, Widgets: widgets, CreatedAt: 1, UpdatedAt: 1})
	}
	seed("system", "builtin", "", "", "", "")
	seed("nowhere", "service", "", "", "", "")
	seed("local-link", "link", open.URL+"/web/index.html", open.URL+"/", "", "")
	seed("elsewhere", "link", deny.URL+"/web/", "", "", "")
	seed("listed", "link", "http://192.168.1.10:32400/", "", listed.URL+"/", "")
	seed("hosted", "service", "", "http://127.0.0.1:32400", "/w/hosted/preview", `[`+declAlone+`]`)
	seed("gone", "service", "", "http://127.0.0.1:32400", "/w/gone/preview", `[]`)

	if _, err := svc.UI.PreviewCheck(bg, "no-such-app", nil); errCode(err) != "app_not_found" {
		t.Errorf("an unknown app: %v", err)
	}
	ok := func() *int {
		s := http.StatusOK
		return &s
	}
	for _, tc := range []struct {
		id, source, url, reason, hint string
		embeddable, reachable         bool
		status                        *int
	}{
		{"system", PreviewDefault, "/apps/system/", EmbedCheckOK, "", true, true, ok()},
		{"nowhere", PreviewDefault, "", EmbedCheckNoAddress, "host one with widget_set as_preview", false, false, nil},
		{"hosted", PreviewHosted, "/w/hosted/preview", EmbedCheckOK, "", true, true, ok()},
		{"gone", PreviewHosted, "/w/gone/preview", EmbedCheckMissing, "widget_set as_preview", false, false, nil},
		{"elsewhere", PreviewDefault, deny.URL + "/web/", EmbedCheckXFrameOptions, embedRefusedHint, false, true, ok()},
		{"local-link", PreviewDefault, open.URL + "/web/index.html", EmbedCheckOK, "", true, true, ok()},
	} {
		got, err := svc.UI.PreviewCheck(bg, tc.id, nil)
		if err != nil || got.Source != tc.source || got.URL != tc.url || got.Reason != tc.reason || got.Embeddable != tc.embeddable ||
			got.Reachable != tc.reachable || (got.Status == nil) != (tc.status == nil) || !strings.Contains(got.FixHint, tc.hint) || got.CheckedAt != 1000000 {
			t.Errorf("%s: %+v (err %v), want %s %s %s hint %q", tc.id, got, err, tc.source, tc.url, tc.reason, tc.hint)
		}
	}
	// With no framers only a page that admits every host is known to admit
	// one; asked from the origin it lists, the page is admitted.
	if got, _ := svc.UI.PreviewCheck(bg, "listed", nil); got.Reason != EmbedCheckFrameAncestors || got.Embeddable || got.FrameAncestors == nil {
		t.Errorf("listed page, asked from nowhere: %+v", got)
	}
	if got, _ := svc.UI.PreviewCheck(bg, "listed", []string{framingOrigin}); got.Reason != EmbedCheckOK || !got.Embeddable {
		t.Errorf("listed page, asked from %s: %+v", framingOrigin, got)
	}
	// One request per look, each at the page looked at.
	if denyHits.Load() != 1 || openHits.Load() != 1 || listedHits.Load() != 2 {
		t.Errorf("requests: deny %d, open %d, listed %d; want 1, 1, 2", denyHits.Load(), openHits.Load(), listedHits.Load())
	}
	// The JSON carries the check's fields flat, next to the source.
	b, _ := json.Marshal(mustPreviewCheck(t, svc, "hosted"))
	var flat map[string]any
	if err := json.Unmarshal(b, &flat); err != nil || flat["source"] != PreviewHosted || flat["embeddable"] != true || flat["url"] != "/w/hosted/preview" {
		t.Errorf("json = %s (err %v)", b, err)
	}
	if _, has := flat["fix_hint"]; has {
		t.Errorf("a page that can be shown carries no fix hint: %s", b)
	}
}

func mustPreviewCheck(t *testing.T, svc *Services, id string) PreviewCheck {
	t.Helper()
	out, err := svc.UI.PreviewCheck(bg, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// An agent sets the preview address and the orientation the way the settings
// page does, through the same checks: a page seen refusing is not kept, a dry
// run stores nothing, and clearing puts the default preview back.
func TestSetMetaPreviewForAnAgent(t *testing.T) {
	svc, st := newEmbedTestSvc(t)
	seedV1App(t, st, store.App{ID: "plex", HostID: "local", Name: "Plex", Kind: "link", Source: "manual", Owner: "user", Status: "active",
		URL: "http://192.168.1.10:32400/web/", CreatedAt: 1, UpdatedAt: 1})
	open, _ := previewPageOf(t, nil)
	deny, _ := previewPageOf(t, map[string]string{"X-Frame-Options": "DENY"})
	helper := AgentActor("helper")

	// The address and the orientation in one write, recorded as the agent's.
	openURL, landscape := open.URL+"/", "landscape"
	res, err := svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewURL: &openURL, PreviewOrientation: &landscape}, false)
	if err != nil || res.Status != StatusApplied || res.ChangeID == "" || res.Result.PreviewURL != openURL || res.Result.PreviewOrientation != landscape {
		t.Fatalf("set: %+v, %v", res, err)
	}
	changes, err := svc.UI.Changes(bg, ChangeQuery{Limit: 1})
	if err != nil || len(changes) != 1 || changes[0].ID != res.ChangeID || changes[0].Actor != "agent:helper" {
		t.Fatalf("changes = %+v (err %v)", changes, err)
	}
	if line, state := previewLineOf(t, svc, "plex"); state.Source != PreviewExternal || state.URL != openURL || state.Orientation != landscape ||
		!strings.Contains(line, "外部地址 "+openURL) || !strings.Contains(line, "画幅 横屏") {
		t.Fatalf("after the set: %+v\n%s", state, line)
	}

	// A page the server saw refuse is not kept, and the app keeps what it had.
	denyURL := deny.URL + "/"
	if _, err := svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewURL: &denyURL}, false); errCode(err) != EmbedRefused || fixHint(err) == "" {
		t.Fatalf("a refusing page: %v", err)
	}
	if a, _ := st.GetApp(bg, "plex"); a.PreviewURL != openURL {
		t.Fatalf("the refusing page was kept: %q", a.PreviewURL)
	}

	// A dry run says what it would store and stores nothing.
	hosted := "/w/plex/preview"
	res, err = svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewURL: &hosted}, true)
	if err != nil || res.Status != StatusDryRun || res.ChangeID != "" || res.Plan == nil || !strings.Contains(string(res.Plan.After), `"preview_url":"/w/plex/preview"`) {
		t.Fatalf("dry run: %+v, %v", res, err)
	}
	if a, _ := st.GetApp(bg, "plex"); a.PreviewURL != openURL {
		t.Fatalf("the dry run stored %q", a.PreviewURL)
	}

	// What is wrong is said by its code.
	bad, other := "square", "/w/other/preview"
	if _, err := svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewOrientation: &bad}, false); errCode(err) != "invalid_orientation" {
		t.Errorf("a bad orientation: %v", err)
	}
	if _, err := svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewURL: &other}, false); errCode(err) != "invalid_url" {
		t.Errorf("another app's hosted page: %v", err)
	}
	if _, err := svc.UI.SetMeta(bg, helper, "no-such-app", AppMetaPatch{PreviewURL: &openURL}, false); errCode(err) != "app_not_found" {
		t.Errorf("an unknown app: %v", err)
	}

	// A page that names hosts in frame-ancestors is refused for want of the
	// home screen's address — the hint says so — and kept when asked from
	// one of them, with the same actor.
	listed, _ := previewPageOf(t, map[string]string{"Content-Security-Policy": "frame-ancestors " + framingOrigin})
	listedURL := listed.URL + "/"
	_, err = svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewURL: &listedURL}, false)
	if errCode(err) != EmbedRefused || !strings.Contains(fixHint(err), "--preview-from") {
		t.Fatalf("asked from nowhere: %v", err)
	}
	if _, err = svc.UI.SetMetaAskedFrom(bg, helper, "plex", AppMetaPatch{PreviewURL: &listedURL}, false, []string{"http://192.168.1.21:7700"}); errCode(err) != EmbedRefused {
		t.Fatalf("asked from an origin the page leaves out: %v", err)
	}
	if res, err := svc.UI.SetMetaAskedFrom(bg, helper, "plex", AppMetaPatch{PreviewURL: &listedURL}, false, []string{framingOrigin}); err != nil || res.Status != StatusApplied {
		t.Fatalf("asked from the listed origin: %+v, %v", res, err)
	}
	if out, err := svc.UI.PreviewCheck(bg, "plex", nil); err != nil || out.Reason != EmbedCheckFrameAncestors || !strings.Contains(out.FixHint, "preview_from") {
		t.Fatalf("the check from nowhere: %+v, %v", out, err)
	}
	if out, err := svc.UI.PreviewCheck(bg, "plex", []string{framingOrigin}); err != nil || out.Reason != EmbedCheckOK || out.FixHint != "" {
		t.Fatalf("the check from the listed origin: %+v, %v", out, err)
	}
	// Asked from a page, the hint is the plain one.
	deny2, _ := previewPageOf(t, map[string]string{"X-Frame-Options": "DENY"})
	denyURL2 := deny2.URL + "/"
	if _, err := svc.UI.SetMetaAskedFrom(bg, helper, "plex", AppMetaPatch{PreviewURL: &denyURL2}, false, []string{framingOrigin}); errCode(err) != EmbedRefused || fixHint(err) != embedRefusedHint {
		t.Fatalf("asked from a page: %v", err)
	}

	// Clearing the address puts the default preview back.
	empty := ""
	if res, err = svc.UI.SetMeta(bg, helper, "plex", AppMetaPatch{PreviewURL: &empty}, false); err != nil || res.Status != StatusApplied {
		t.Fatalf("clear: %+v, %v", res, err)
	}
	if _, state := previewLineOf(t, svc, "plex"); state.Source != PreviewDefault || state.URL != "" || state.Shows != PreviewShowsCard {
		t.Fatalf("after the clear: %+v", state)
	}
}
