package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// TestWidgetTemplateRoute serves a template widget through /w/ on the real
// router: the page that waits while there is no data, then what the puller
// cached, with the kit stylesheet of the mode and device that were asked for.
func TestWidgetTemplateRoute(t *testing.T) {
	const data = `{"label":"室外温度","value":"12","unit":"℃"}`
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, data)
	}))
	t.Cleanup(source.Close)

	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: &fakeOutlet{}})
	ctx := context.Background()
	if _, err := svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{Name: "Weather", URL: "http://192.168.1.10:8080/"}); err != nil {
		t.Fatal(err)
	}
	for _, w := range []service.WidgetUpsertRequest{
		{Name: "now", Source: service.WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS, uikit.SizeM}, Refresh: 300,
			Template: &service.WidgetTemplate{Kind: service.TemplateMetric, DataURL: source.URL + "/api"}},
		{Name: "frame", Source: service.WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeL},
			Embed: &service.WidgetEmbed{URL: "http://192.168.1.10:8080/"}},
	} {
		if _, err := svc.UI.UpsertWidget(ctx, service.ActorUser, "weather", w, false); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil))))
	t.Cleanup(srv.Close)

	// No data yet: the page waits and says nothing else.
	code, body := get(t, srv.URL+"/w/weather/now?size=m&mode=dark&v=4")
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	for _, want := range []string{
		`<link rel="stylesheet" href="/w/_kit/kit.css?mode=dark&device=desktop&v=4">`,
		`<script src="/w/_kit/kit.js?v=1"></script>`,
		`data-mode="dark" data-device="desktop" data-size="m"`, `data-state="loading"`, `location.reload()},12000)`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the waiting page lacks %q:\n%s", want, body)
		}
	}
	resp, err := http.Get(srv.URL + "/w/weather/now?size=s")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Security-Policy") != "sandbox allow-scripts" ||
		resp.Header.Get("Content-Type") != "text/html; charset=utf-8" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("status %d, headers %v", resp.StatusCode, resp.Header)
	}

	// The puller of a running server caches the data, and the page shows it.
	puller := service.NewWidgetDataPuller(svc.UI, 0)
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = puller.Run(runCtx)
	}()
	t.Cleanup(func() { cancel(); <-done })
	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(string(body), `data-state="data"`) {
		if time.Now().After(deadline) {
			t.Fatalf("the page never showed the data:\n%s", body)
		}
		time.Sleep(10 * time.Millisecond)
		code, body = get(t, srv.URL+"/w/weather/now?size=m&mode=dark&v=4")
	}
	for _, want := range []string{`data-state="data"`, `<span class="ttl">Weather</span>`, `<div class="tp-k">室外温度</div><div class="hero-row"><div class="hero">12<small>℃</small></div></div>`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the page lacks %q:\n%s", want, body)
		}
	}
	if strings.Contains(string(body), "<script>") {
		t.Errorf("a page with data does not reload itself:\n%s", body)
	}

	// Night on a phone at xl is the l layout, with the phone kit of night.
	_, body = get(t, srv.URL+"/w/weather/now?size=xl&mode=night&device=phone&v=4")
	for _, want := range []string{
		`href="/w/_kit/kit.css?mode=night&device=phone&v=4">`,
		`data-mode="night" data-device="phone" data-size="l"`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the page lacks %q:\n%s", want, body)
		}
	}

	// Desktop at xl uses the xl layout.
	_, body = get(t, srv.URL+"/w/weather/now?size=xl&mode=dark&device=desktop&v=4")
	for _, want := range []string{
		`href="/w/_kit/kit.css?mode=dark&device=desktop&v=4">`,
		`data-mode="dark" data-device="desktop" data-size="xl"`,
		`class="w tp tp-xl tp-metric"`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("the desktop xl page lacks %q:\n%s", want, body)
		}
	}

	// The stylesheet the page links is the kit of that mode and device.
	resp, err = http.Get(srv.URL + "/w/_kit/kit.css?mode=night&device=phone&v=4")
	if err != nil {
		t.Fatal(err)
	}
	css, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/css") ||
		!strings.Contains(string(css), ":root{color-scheme:dark;") || !strings.Contains(string(css), "--pad:12px;--hero:32px}") {
		t.Errorf("kit.css: status %d, type %q\n%s", resp.StatusCode, resp.Header.Get("Content-Type"), css)
	}

	// What the puller wrote down is what the source answered.
	row, err := st.Reads().GetWidgetData(ctx, "weather", "now")
	if err != nil || row.Payload != data || row.SourceMode != "pull" || row.LastError != "" || row.ExpiresAt-row.FetchedAt != 300000 {
		t.Errorf("cached data = %+v, %v", row, err)
	}

	// The other widgets are served as before: neither an embed widget nor an
	// unknown one is a template, and both are not found. An app that is not
	// there says so since templates are resolved first.
	for path, want := range map[string]string{
		"/w/weather/frame": "widget_not_found",
		"/w/weather/nope":  "widget_not_found",
		"/w/ghost/now":     "app_not_found",
	} {
		if got, body := get(t, srv.URL+path); got != http.StatusNotFound || !strings.Contains(string(body), ">"+want+"</div>") {
			t.Errorf("%s: status %d, body %s; want 404 and %s", path, got, body, want)
		}
	}
	// A write is not found, as on every route that only reads.
	if got, _ := post(t, srv.URL+"/w/weather/now"); got != http.StatusNotFound {
		t.Errorf("POST /w/weather/now: status %d, want 404", got)
	}
}

// TestWidgetTemplateContract checks that an app with a template widget still
// answers in the HomeApp shape the fixtures pin down.
func TestWidgetTemplateContract(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(service.Deps{Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: &fakeOutlet{}})
	ctx := context.Background()
	app, err := svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{Name: "Weather", URL: "http://192.168.1.10:8080/"})
	if err != nil {
		t.Fatal(err)
	}
	out, err := svc.UI.UpsertWidget(ctx, service.ActorUser, app.ID, service.WidgetUpsertRequest{
		Name: "now", Source: service.WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM}, Refresh: 300,
		Template: &service.WidgetTemplate{Kind: service.TemplateMetric, DataURL: "http://127.0.0.1:7799/api"},
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if w := out.Result.Widgets[0]; w.Template == nil || w.Template.Kind != service.TemplateMetric || w.Template.DataURL != "http://127.0.0.1:7799/api" || w.Refresh != 300 {
		t.Errorf("the declaration on the wire = %+v", w)
	}
}
