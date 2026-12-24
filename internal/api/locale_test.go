package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/jcstrong/hearth/internal/service"
)

func TestAPILocaleNegotiationAndSettingOverride(t *testing.T) {
	env := newV1Env(t)
	base := env.srv.URL

	doWithHeaders := func(method, url, body string, headers map[string]string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := env.srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var raw []byte
		raw = make([]byte, 0, 1024)
		buf := make([]byte, 1024)
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				raw = append(raw, buf[:n]...)
			}
			if rerr != nil {
				break
			}
		}
		return resp.StatusCode, raw
	}

	// 1. Accept-Language: en-US -> English theme palette & diagnostics
	code, body := doWithHeaders(http.MethodGet, base+"/api/theme", "", map[string]string{"Accept-Language": "en-US,en;q=0.9"})
	if code != 200 {
		t.Fatalf("theme status = %d body = %s", code, body)
	}
	var th service.Theme
	if err := json.Unmarshal(body, &th); err != nil {
		t.Fatal(err)
	}
	if th.Palettes[0].Name != "Ink" {
		t.Fatalf("palette[0] with Accept-Language=en-US = %q, want Ink", th.Palettes[0].Name)
	}

	// 2. Unmatched language (fr-FR) falls back to English
	code, body = doWithHeaders(http.MethodGet, base+"/api/diagnostics", "", map[string]string{"Accept-Language": "fr-FR,fr;q=0.9"})
	if code != 200 {
		t.Fatalf("diag status = %d body = %s", code, body)
	}
	var diag service.Diagnostics
	if err := json.Unmarshal(body, &diag); err != nil {
		t.Fatal(err)
	}
	if diag.Checks[0].Title != "Notification Outlets" {
		t.Fatalf("diag check[0] with fr-FR = %q, want Notification Outlets", diag.Checks[0].Title)
	}

	// 3. Explicit setting locale="en" overrides Accept-Language: zh-CN
	code, body = doWithHeaders(http.MethodPut, base+"/api/settings", `{"locale":"en"}`, map[string]string{"Accept-Language": "zh-CN"})
	if code != 200 {
		t.Fatalf("put settings status = %d body = %s", code, body)
	}
	code, body = doWithHeaders(http.MethodGet, base+"/api/agent/connect", "", map[string]string{"Accept-Language": "zh-CN"})
	if code != 200 {
		t.Fatalf("agent connect status = %d body = %s", code, body)
	}
	var conn service.AgentConnectInfo
	if err := json.Unmarshal(body, &conn); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(conn.ConnectPrompt, "[Hearth Connect]") {
		t.Fatalf("expected English connect prompt when settings.locale=en, got: %s", conn.ConnectPrompt)
	}
}
