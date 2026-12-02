package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

func TestIntegrationProxyOriginAndRouting(t *testing.T) {
	env := newV1Env(t)
	ctx := context.Background()

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"auth":"` + r.Header.Get("Authorization") + `","path":"` + r.URL.Path + `"}`))
	}))
	defer upstream.Close()

	if _, err := env.svc.Apps.AddLink(ctx, service.ActorUser, service.NewLinkApp{
		Name: "Plex",
		URL:  upstream.URL,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.svc.UI.SetMeta(ctx, service.ActorUser, "plex", service.AppMetaPatch{
		Integrations: &[]service.Integration{{
			Name:     "plex-api",
			URL:      upstream.URL + "/api",
			AuthKind: "bearer",
			Key:      "token-secret-xyz",
		}},
	}, false); err != nil {
		t.Fatal(err)
	}

	proxyURL := env.srv.URL + "/api/apps/plex/integrations/plex-api/proxy/status/sessions"

	// 1. Sandboxed widget iframe (Origin: null) is allowed and echoes ACAO: null.
	reqNull, _ := http.NewRequest(http.MethodGet, proxyURL, nil)
	reqNull.Header.Set("Origin", "null")
	respNull, err := http.DefaultClient.Do(reqNull)
	if err != nil {
		t.Fatal(err)
	}
	bodyNull, _ := io.ReadAll(respNull.Body)
	respNull.Body.Close()
	if respNull.StatusCode != http.StatusOK || respNull.Header.Get("Access-Control-Allow-Origin") != "null" || respNull.Header.Get("X-Hearth-Key-State") != "set" {
		t.Fatalf("Origin:null = %d ACAO=%q key_state=%q body=%s", respNull.StatusCode, respNull.Header.Get("Access-Control-Allow-Origin"), respNull.Header.Get("X-Hearth-Key-State"), bodyNull)
	}
	if !strings.Contains(string(bodyNull), "Bearer token-secret-xyz") || !strings.Contains(string(bodyNull), "/api/status/sessions") {
		t.Fatalf("unexpected proxy body: %s", bodyNull)
	}

	// 2. Foreign cross-origin request is blocked with 403.
	reqEvil, _ := http.NewRequest(http.MethodGet, proxyURL, nil)
	reqEvil.Header.Set("Origin", "https://evil.example")
	respEvil, err := http.DefaultClient.Do(reqEvil)
	if err != nil {
		t.Fatal(err)
	}
	respEvil.Body.Close()
	if respEvil.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", respEvil.StatusCode)
	}
}
