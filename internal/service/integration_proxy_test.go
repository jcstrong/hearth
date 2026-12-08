package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
)

func TestIntegrationSecretCustodyAndProxy(t *testing.T) {
	ctx := context.Background()
	svc, st := newV1Svc(t)

	var seenAuth, seenHeader, seenQuery string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/libraries":
			seenAuth = r.Header.Get("Authorization")
			seenHeader = r.Header.Get("X-Plex-Token")
			seenQuery = r.URL.Query().Get("api_key")
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Set-Cookie", "secret=dropme")
			w.Header().Set("X-Frame-Options", "DENY")
			_, _ = w.Write([]byte(`{"ok":true,"path":"/v1/libraries"}`))
		case "/redirect-evil":
			http.Redirect(w, r, "http://evil.example.com/steal", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{
		Name: "Plex",
		URL:  upstream.URL,
	}); err != nil {
		t.Fatal(err)
	}

	rawSecret := "plex-secret-987654"
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "plex", AppMetaPatch{
		Integrations: &[]Integration{
			{Name: "plex-api", URL: upstream.URL + "/v1", AuthKind: "bearer", Key: rawSecret},
			{Name: "hdr-api", URL: upstream.URL + "/v1", AuthKind: "header", AuthName: "X-Plex-Token", Key: "hdr-123456789"},
			{Name: "qry-api", URL: upstream.URL + "/v1", AuthKind: "query", AuthName: "api_key", Key: "qry-abcdefghi"},
		},
	}, false); err != nil {
		t.Fatal(err)
	}

	// Secret must never appear in stored apps.integrations or change logs.
	stored, err := st.GetApp(ctx, "plex")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.Integrations, rawSecret) {
		t.Fatalf("raw secret leaked into apps.integrations: %s", stored.Integrations)
	}
	changes, err := svc.UI.Changes(ctx, ChangeQuery{Limit: 10, Target: "app:plex"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(changes)
	if strings.Contains(string(b), rawSecret) {
		t.Fatalf("raw secret leaked into changes: %s", b)
	}

	// AppContext exposes key_hint on the integrations, never the raw secret,
	// and its prompt (which carries neither) is no exception.
	ac, err := svc.UI.AppContext(ctx, "plex")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(ac)
	if strings.Contains(string(raw), rawSecret) || strings.Contains(ac.Prompt, rawSecret) {
		t.Fatalf("the raw secret leaked into the context: %s", raw)
	}
	if len(ac.Integrations) != 3 || ac.Integrations[0].KeyHint != "pl…7654 (18)" {
		t.Fatalf("ac integrations = %+v", ac.Integrations)
	}

	// Agents CAN write/update API secrets (write-only, still isolated from snapshots/context),
	// and CANNOT clear existing saved secrets.
	agentSecret := "agent-secret-987654"
	if _, err := svc.UI.SetMeta(ctx, "agent:claude-code", "plex", AppMetaPatch{
		Integrations: &[]Integration{
			{Name: "plex-api", URL: upstream.URL + "/v1", AuthKind: "bearer", Key: agentSecret},
			{Name: "hdr-api", URL: upstream.URL + "/v1", AuthKind: "header", AuthName: "X-Plex-Token"},
			{Name: "qry-api", URL: upstream.URL + "/v1", AuthKind: "query", AuthName: "api_key"},
		},
	}, false); err != nil {
		t.Fatalf("agent secret write err = %v", err)
	}
	if ac2, err := svc.UI.AppContext(ctx, "plex"); err != nil {
		t.Fatal(err)
	} else if raw2, _ := json.Marshal(ac2); strings.Contains(string(raw2), agentSecret) || strings.Contains(ac2.Prompt, agentSecret) {
		t.Fatalf("agent secret leaked into context: %s", raw2)
	}
	var he *herr.Error
	for _, tc := range []struct {
		name  string
		patch []Integration
	}{
		{"clear_key", []Integration{
			{Name: "plex-api", URL: upstream.URL + "/v1", AuthKind: "bearer", ClearKey: true},
			{Name: "hdr-api", URL: upstream.URL + "/v1", AuthKind: "header", AuthName: "X-Plex-Token"},
			{Name: "qry-api", URL: upstream.URL + "/v1", AuthKind: "query", AuthName: "api_key"},
		}},
		{"auth_none", []Integration{
			{Name: "plex-api", URL: upstream.URL + "/v1", AuthKind: "none"},
			{Name: "hdr-api", URL: upstream.URL + "/v1", AuthKind: "header", AuthName: "X-Plex-Token"},
			{Name: "qry-api", URL: upstream.URL + "/v1", AuthKind: "query", AuthName: "api_key"},
		}},
		{"drop_saved", []Integration{
			{Name: "plex-api", URL: upstream.URL + "/v1", AuthKind: "bearer"},
		}},
	} {
		_, err = svc.UI.SetMeta(ctx, "agent:claude-code", "plex", AppMetaPatch{Integrations: &tc.patch}, false)
		if !errors.As(err, &he) || he.Code != "param_not_agent_writable" {
			t.Fatalf("%s: agent clear secret err = %v, want param_not_agent_writable", tc.name, err)
		}
	}
	// Restore rawSecret for the proxy assertions below.
	if _, err := svc.UI.SetMeta(ctx, "agent:claude-code", "plex", AppMetaPatch{
		Integrations: &[]Integration{
			{Name: "plex-api", URL: upstream.URL + "/v1", AuthKind: "bearer", Key: rawSecret},
			{Name: "hdr-api", URL: upstream.URL + "/v1", AuthKind: "header", AuthName: "X-Plex-Token"},
			{Name: "qry-api", URL: upstream.URL + "/v1", AuthKind: "query", AuthName: "api_key"},
		},
	}, false); err != nil {
		t.Fatal(err)
	}

	// Proxy forwards GET with injected auth and strips hop/security headers.
	resp, err := svc.UI.ProxyIntegration(ctx, "plex", "plex-api", "libraries", http.MethodGet, url.Values{}, http.Header{})
	if err != nil || resp.Status != http.StatusOK || seenAuth != "Bearer "+rawSecret || resp.KeyState != "set" {
		t.Fatalf("bearer proxy: err=%v resp=%+v seenAuth=%q", err, resp, seenAuth)
	}
	if resp.Headers.Get("Set-Cookie") != "" || resp.Headers.Get("X-Frame-Options") != "" {
		t.Fatalf("sensitive upstream headers not stripped: %+v", resp.Headers)
	}

	if _, err := svc.UI.ProxyIntegration(ctx, "plex", "hdr-api", "libraries", http.MethodGet, url.Values{}, http.Header{}); err != nil || seenHeader != "hdr-123456789" {
		t.Fatalf("header proxy: err=%v seenHeader=%q", err, seenHeader)
	}
	if _, err := svc.UI.ProxyIntegration(ctx, "plex", "qry-api", "libraries", http.MethodGet, url.Values{}, http.Header{}); err != nil || seenQuery != "qry-abcdefghi" {
		t.Fatalf("query proxy: err=%v seenQuery=%q", err, seenQuery)
	}

	// Cross-host redirect is halted before leaking auth headers.
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "plex", AppMetaPatch{
		Integrations: &[]Integration{{Name: "redir", URL: upstream.URL, AuthKind: "bearer", Key: rawSecret}},
	}, false); err != nil {
		t.Fatal(err)
	}
	redirResp, err := svc.UI.ProxyIntegration(ctx, "plex", "redir", "redirect-evil", http.MethodGet, url.Values{}, http.Header{})
	if err != nil || redirResp.Status != http.StatusFound {
		t.Fatalf("redirect proxy = %+v, err = %v (want 302 stopped at initial host)", redirResp, err)
	}
}

func TestWidgetUpsertAsPreviewAllowsEmptySizes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Tailnet: newFakeTailnet("{}"), DataDir: t.TempDir()})
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{
		Name: "Immich",
		URL:  "http://127.0.0.1:2283",
	}); err != nil {
		t.Fatal(err)
	}
	out, err := svc.UI.UpsertWidget(ctx, "agent:claude-code", "immich", WidgetUpsertRequest{
		Name:      "preview",
		Source:    WidgetSourcePage,
		AsPreview: true,
		HTML:      `<!doctype html><html><body><div>Immich Preview</div></body></html>`,
	}, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Result.PreviewURL != "/w/immich/preview" {
		t.Fatalf("PreviewURL = %q, want /w/immich/preview", out.Result.PreviewURL)
	}
	if len(out.Result.Widgets) != 1 || len(out.Result.Widgets[0].Sizes) != 0 || out.Result.Widgets[0].Page == nil || out.Result.Widgets[0].Page.Hosting != "hearth" {
		t.Fatalf("widgets = %+v", out.Result.Widgets)
	}
}

func TestSetMetaWarnsWhenDroppingStoredSecret(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Tailnet: newFakeTailnet("{}"), DataDir: t.TempDir()})
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{
		Name: "Plex",
		URL:  "http://127.0.0.1:32400",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UI.SetMeta(ctx, ActorUser, "plex", AppMetaPatch{
		Integrations: &[]Integration{
			{Name: "plex-api", URL: "http://127.0.0.1:32400", AuthKind: "header", AuthName: "X-Plex-Token", Key: "secret-token-1234"},
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	// Replacing without auth_kind triggers a key-drop warning for the user even on dry-run.
	dry, err := svc.UI.SetMeta(ctx, ActorUser, "plex", AppMetaPatch{
		Integrations: &[]Integration{
			{Name: "plex-api", URL: "http://127.0.0.1:32400"},
		},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range dry.Warnings {
		if strings.Contains(w, "plex-api") && strings.Contains(w, "密钥") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected key-drop warning, got %v", dry.Warnings)
	}
}

func TestIntegrationKindsAndServiceUnitRevert(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Tailnet: newFakeTailnet("{}"), DataDir: t.TempDir()})
	if _, err := svc.Apps.AddLink(ctx, ActorUser, NewLinkApp{
		Name:        "VideoDL",
		URL:         "http://127.0.0.1:5199",
		ServiceUnit: "video-dl.service",
		Integrations: []Integration{
			{Name: "api-src", URL: "http://127.0.0.1:5199/api", AuthKind: "bearer", Key: "secret-123456"},
			{Kind: IntegrationKindCLI, Name: "yt-dlp", Target: "yt-dlp --version", Note: "视频下载"},
			{Kind: IntegrationKindLocal, Name: "state-db", Target: "/var/lib/video-dl/state.db"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// ProxyIntegration strictly rejects cli and local kinds.
	for _, name := range []string{"yt-dlp", "state-db"} {
		_, err := svc.UI.ProxyIntegration(ctx, "videodl", name, "", http.MethodGet, url.Values{}, http.Header{})
		var he *herr.Error
		if !errors.As(err, &he) || he.Code != "invalid_integration" {
			t.Fatalf("ProxyIntegration(%s) err = %v, want invalid_integration", name, err)
		}
	}

	// cli/local reject url, auth_kind, and key.
	for _, bad := range []Integration{
		{Kind: IntegrationKindCLI, Name: "x", URL: "http://127.0.0.1:1234"},
		{Kind: IntegrationKindLocal, Name: "x", Target: "/tmp/a", AuthKind: "bearer"},
		{Kind: IntegrationKindCLI, Name: "x", Target: "ls", Key: "sec"},
	} {
		_, err := svc.UI.SetMeta(ctx, ActorUser, "videodl", AppMetaPatch{Integrations: &[]Integration{bad}}, false)
		var he *herr.Error
		if !errors.As(err, &he) || he.Code != "invalid_integration" {
			t.Fatalf("SetMeta(%+v) err = %v, want invalid_integration", bad, err)
		}
	}

	// Agent cannot turn a keyed api integration into cli (would drop the saved key).
	_, err = svc.UI.SetMeta(ctx, AgentActor("openclaw"), "videodl", AppMetaPatch{
		Integrations: &[]Integration{
			{Kind: IntegrationKindCLI, Name: "api-src", Target: "echo hi"},
		},
	}, false)
	var he *herr.Error
	if !errors.As(err, &he) || he.Code != "param_not_agent_writable" {
		t.Fatalf("agent converting keyed api to cli err = %v, want param_not_agent_writable", err)
	}

	// service_unit updates and reverts cleanly through change_revert.
	nextUnit := "video-dl-v2.service"
	res, err := svc.UI.SetMeta(ctx, AgentActor("openclaw"), "videodl", AppMetaPatch{ServiceUnit: &nextUnit}, false)
	if err != nil || res.Result.ServiceUnit != nextUnit {
		t.Fatalf("SetMeta service_unit = %+v, err = %v", res.Result.ServiceUnit, err)
	}
	if _, err := svc.UI.Revert(ctx, ActorUser, res.ChangeID, false); err != nil {
		t.Fatalf("Revert service_unit: %v", err)
	}
	reverted, err := svc.UI.HomeApp(ctx, "videodl")
	if err != nil || reverted.ServiceUnit != "video-dl.service" {
		t.Fatalf("reverted ServiceUnit = %q, err = %v", reverted.ServiceUnit, err)
	}
}
