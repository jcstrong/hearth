package service

import (
	"context"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// The promise the scaffold lives on: it passes the lint of every size, with
// the proxy path filled and with the placeholders left in. When the kit or
// the lint changes, this test goes red first.
func TestWidgetScaffoldPassesLint(t *testing.T) {
	sizes := []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL}
	variants := []struct {
		name        string
		appID       string
		integration string
	}{
		{name: "filled", appID: "weather", integration: "观测接口"},
		{name: "placeholders"},
	}
	for _, v := range variants {
		for _, sz := range sizes {
			findings := ScaffoldLintFindings(sz, v.appID, v.integration)
			if len(findings) != 0 {
				t.Fatalf("%s %s: %d lint findings: %+v", v.name, sz, len(findings), findings)
			}
		}
	}
}

// The starting page is the platform plumbing and nothing else: a box to
// design in, the data channel and a placeholder state — none of the kit's
// layout classes. A layout class in here is a layout every agent would start
// from, which is the sameness the page exists to end.
func TestWidgetScaffoldHasNoLayout(t *testing.T) {
	for _, sz := range []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL} {
		page := WidgetScaffold(sz, "weather", "api")
		for _, layout := range []string{`class="wh"`, `class="hero"`, `class="lead"`, `class="capn"`, `class="kpis`, `class="kpi"`, `class="panel"`, `class="split`, `class="list"`, `class="row"`, `class="foot"`, `class="stats"`, `class="chip"`} {
			if strings.Contains(page, layout) {
				t.Fatalf("%s starting page carries a layout class %q:\n%s", sz, layout, page)
			}
		}
		for _, want := range []string{`<main id="app">`, `id="state"`, `/api/apps/weather/integrations/api/proxy/`} {
			if !strings.Contains(page, want) {
				t.Fatalf("%s starting page missing %q", sz, want)
			}
		}
	}
}

// The filled variant carries the app's proxy path; the placeholder variant
// keeps <app_id> / <integration> and says where to look them up.
func TestWidgetScaffoldPlaceholders(t *testing.T) {
	filled := WidgetScaffold(uikit.SizeM, "weather", "观测接口")
	if !strings.Contains(filled, "/api/apps/weather/integrations/%E8%A7%82%E6%B5%8B%E6%8E%A5%E5%8F%A3/proxy/") {
		t.Fatal("the filled scaffold should carry the proxy path with the name percent-encoded")
	}
	if strings.Contains(filled, "<app_id>") {
		t.Fatal("the filled scaffold should have no placeholder")
	}
	ph := WidgetScaffold(uikit.SizeL, "", "")
	if !strings.Contains(ph, "/api/apps/<app_id>/integrations/<integration>/proxy/") {
		t.Fatal("the placeholder scaffold should keep the placeholders")
	}
	if !strings.Contains(ph, "`hearth app list`") {
		t.Fatal("the placeholder scaffold should say where to look the values up")
	}
	// The canvas comment names the size.
	if !strings.Contains(ph, "逻辑画布 436×436") {
		t.Fatalf("canvas comment missing:\n%s", ph[:400])
	}
}

// An unknown size stays an error through the service entry.
func TestAgentScaffoldValidatesSize(t *testing.T) {
	ui, _ := newTaskTestSvc(t, "127.0.0.1:7700", nil)
	if _, err := ui.AgentScaffold(context.Background(), "huge", "", ""); err == nil {
		t.Fatal("expected an invalid size error")
	}
	if _, err := ui.AgentScaffold(context.Background(), "", "", ""); err != nil {
		t.Fatalf("empty size defaults to m: %v", err)
	}
}

// With an app but no integration named, the first registered one is filled.
func TestAgentScaffoldFillsFirstIntegration(t *testing.T) {
	ui, _ := newTaskTestSvc(t, "127.0.0.1:7700", func(ctx context.Context, st *store.Store) {
		seedTaskApp(t, st, store.App{
			ID: "plex", HostID: "local", Name: "Plex", Kind: "link", Source: "link",
			Owner: "user", Status: "active", URL: "http://192.168.1.10:32400/", CreatedAt: 1, UpdatedAt: 1,
			Integrations: `[{"name":"媒体服务器","url":"http://192.168.1.10:32400"}]`,
		}, "")
	})
	page, err := ui.AgentScaffold(context.Background(), uikit.SizeM, "plex", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, "/api/apps/plex/integrations/%E5%AA%92%E4%BD%93%E6%9C%8D%E5%8A%A1%E5%99%A8/proxy/") {
		t.Fatalf("first integration should be filled, percent-encoded:\n%.200s", page)
	}
}

// A name with a space or Chinese survives the fetch: it goes into the
// proxy path percent-encoded, the way the home screen prompt writes it.
func TestWidgetScaffoldEscapesNames(t *testing.T) {
	page := WidgetScaffold(uikit.SizeM, "weather pro", "Weather API")
	if !strings.Contains(page, "/api/apps/weather%20pro/integrations/Weather%20API/proxy/") {
		t.Fatalf("space name not escaped:\n%.200s", page)
	}
	page = WidgetScaffold(uikit.SizeL, "weather", "天气接口")
	if !strings.Contains(page, "/api/apps/weather/integrations/%E5%A4%A9%E6%B0%94%E6%8E%A5%E5%8F%A3/proxy/") {
		t.Fatalf("Chinese name not escaped:\n%.200s", page)
	}
}

func TestAgentScaffoldErrorsOnMissingAppAndNoDoubleComment(t *testing.T) {
	ui, _ := newTaskTestSvc(t, "127.0.0.1:7700", nil)
	if _, err := ui.AgentScaffold(context.Background(), uikit.SizeM, "no-such-app", ""); err == nil {
		t.Fatal("expected error for nonexistent app")
	}
	for _, page := range []string{
		WidgetScaffold(uikit.SizeM, "weather", "api"),
		WidgetScaffold(uikit.SizeM, "", ""),
		PreviewScaffold("portrait", "weather", "api"),
		PreviewScaffold("landscape", "", ""),
	} {
		if strings.Contains(page, "// //") {
			t.Fatalf("scaffold contains double comment prefix:\n%s", page)
		}
	}
}

func TestPreviewScaffoldPassesLint(t *testing.T) {
	for _, orient := range []string{"portrait", "landscape"} {
		for _, tc := range []struct{ appID, integration string }{
			{"plex", "媒体服务器"},
			{"", ""},
		} {
			if got := PreviewScaffoldLintFindings(orient, tc.appID, tc.integration); len(got) != 0 {
				t.Fatalf("%s (%q,%q): %d lint findings: %+v", orient, tc.appID, tc.integration, len(got), got)
			}
		}
	}
	if !strings.Contains(PreviewScaffold("landscape", "", ""), "画幅 1160×720") {
		t.Fatal("landscape preview scaffold should note 1160×720")
	}
}

// PreviewScaffold is also layout-free: only the proxy plumbing, a placeholder
// state, and an empty <main> container, so preview pages do not all collapse
// into the same header+KPIs+list skeleton.
func TestPreviewScaffoldHasNoLayout(t *testing.T) {
	for _, orient := range []string{"portrait", "landscape"} {
		p := PreviewScaffold(orient, "weather", "api")
		for _, layout := range []string{`class="hd"`, `class="kpis"`, `class="kpi"`, `class="scroller"`, `class="item"`, `class="actions"`, `id="refreshBtn"`, `id="openApp"`} {
			if strings.Contains(p, layout) {
				t.Fatalf("%s preview starting page carries a layout class/id %q:\n%s", orient, layout, p)
			}
		}
		for _, want := range []string{`<main id="app">`, `id="state"`, `/api/apps/weather/integrations/api/proxy/`, `window.hearth.previewBar`} {
			if !strings.Contains(p, want) {
				t.Fatalf("%s preview starting page missing %q", orient, want)
			}
		}
	}
}
