package mcpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/service"
)

func TestMCPAppAPIGetAndAsPreview(t *testing.T) {
	ctx := context.Background()
	cs, svc := connectFramed(t)

	var seenToken string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenToken = r.Header.Get("X-Api-Key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"albums":4,"q":"` + r.URL.Query().Get("take") + `"}`))
	}))
	defer upstream.Close()

	if _, err := svc.UI.SetMeta(ctx, service.ActorUser, "weather", service.AppMetaPatch{
		Integrations: &[]service.Integration{{
			Name:     "immich",
			URL:      upstream.URL + "/api",
			AuthKind: "header",
			AuthName: "X-Api-Key",
			Key:      "super-secret-immich-key",
		}},
	}, false); err != nil {
		t.Fatal(err)
	}

	res, err := cs.CallTool(ctx, &mcp.CallToolParams{
		Name: "app_api_get",
		Arguments: map[string]any{
			"app_id": "weather",
			"name":   "immich",
			"path":   "albums",
			"query":  map[string]string{"take": "5"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	out := text(t, res)
	if res.IsError || seenToken != "super-secret-immich-key" {
		t.Fatalf("app_api_get failed: isErr=%v seenToken=%q out=%s", res.IsError, seenToken, out)
	}
	if !strings.Contains(out, `"albums":4`) && !strings.Contains(out, `\"albums\":4`) {
		t.Fatalf("missing albums in %s", out)
	}
	if !strings.Contains(out, `"q":"5"`) && !strings.Contains(out, `\"q\":\"5\"`) {
		t.Fatalf("missing query echo in %s", out)
	}
	if strings.Contains(out, "super-secret-immich-key") {
		t.Fatalf("app_api_get echoed raw secret in %s", out)
	}
}
