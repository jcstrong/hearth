package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// write is a request with full control over the headers a browser adds.
type write struct {
	method, path, body string
	headers            map[string]string
}

func (q write) send(t *testing.T, srv *httptest.Server) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(q.method, srv.URL+q.path, strings.NewReader(q.body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range q.headers {
		req.Header.Set(k, v)
	}
	if _, given := q.headers["Content-Type"]; q.body != "" && !given {
		req.Header.Set("Content-Type", "application/json") // what the front end sends
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, b
}

const dndBody = `{"enabled":true,"start":"00:30","end":"07:30"}`

// TestGuardWrites pins the two rules every write passes: where it comes from
// and, when it has a body, what the body is declared as.
func TestGuardWrites(t *testing.T) {
	srv, _ := newServer(t)
	self := "http://" + strings.TrimPrefix(srv.URL, "http://")
	cases := []struct {
		name     string
		q        write
		status   int
		wantCode string // "" when the request should reach the router
	}{
		{"curl or a CLI: no origin headers at all", write{http.MethodPut, "/api/notify/dnd", dndBody, nil}, http.StatusOK, ""},
		{"browser, same-origin page", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": self}}, http.StatusOK, ""},
		{"browser, address typed by the user", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Sec-Fetch-Site": "none", "Origin": self}}, http.StatusOK, ""},
		{"browser without Sec-Fetch-Site, Origin names the host", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Origin": self}}, http.StatusOK, ""},
		{"Origin is compared without regard to case", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Origin": "HTTP://127.0.0.1:" + self[strings.LastIndex(self, ":")+1:]}}, http.StatusOK, ""},

		{"a page on another site", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}}, http.StatusForbidden, "forbidden_origin"},
		{"the same site on another port", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "http://127.0.0.1:1"}}, http.StatusForbidden, "forbidden_origin"},
		{"browser without Sec-Fetch-Site, another Origin", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Origin": "https://evil.example"}}, http.StatusForbidden, "forbidden_origin"},
		{"a sandboxed or file page (Origin: null)", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Origin": "null"}}, http.StatusForbidden, "forbidden_origin"},
		{"Sec-Fetch-Site decides even when Origin seems right", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": self}}, http.StatusForbidden, "forbidden_origin"},
		{"behind a proxy, Origin is compared with X-Forwarded-Host", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"X-Forwarded-Host": "box.ts.net", "Origin": "https://box.ts.net"}}, http.StatusOK, ""},
		{"behind a proxy, the bare Host does not count", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"X-Forwarded-Host": "box.ts.net", "Origin": self}}, http.StatusForbidden, "forbidden_origin"},

		{"a form body", write{http.MethodPut, "/api/notify/dnd", "enabled=true",
			map[string]string{"Content-Type": "application/x-www-form-urlencoded"}}, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"a plain text body", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Content-Type": "text/plain"}}, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"a body with no content type", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Content-Type": ""}}, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"JSON with a charset", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Content-Type": "application/json; charset=utf-8"}}, http.StatusOK, ""},
		{"a JSON media type with a suffix", write{http.MethodPut, "/api/notify/dnd", dndBody,
			map[string]string{"Content-Type": "application/merge-patch+json"}}, http.StatusOK, ""},
		{"a content type without a body is harmless", write{http.MethodDelete, "/api/apps/ghost", "",
			map[string]string{"Content-Type": "text/plain"}}, http.StatusNotFound, ""},

		{"the origin is checked before the body", write{http.MethodPut, "/api/notify/dnd", "x=1",
			map[string]string{"Sec-Fetch-Site": "cross-site", "Content-Type": "text/plain"}}, http.StatusForbidden, "forbidden_origin"},
		{"PATCH is a write too", write{http.MethodPatch, "/api/notify/dnd", dndBody,
			map[string]string{"Sec-Fetch-Site": "cross-site"}}, http.StatusForbidden, "forbidden_origin"},
		{"DELETE is a write too", write{http.MethodDelete, "/api/apps/ghost", "",
			map[string]string{"Sec-Fetch-Site": "cross-site"}}, http.StatusForbidden, "forbidden_origin"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _, body := tc.q.send(t, srv)
			var e errorBody
			_ = json.Unmarshal(body, &e)
			if status != tc.status {
				t.Fatalf("status = %d, want %d: %s", status, tc.status, body)
			}
			if tc.wantCode != "" && (e.Error.Code != tc.wantCode || e.Error.FixHint == "") {
				t.Fatalf("body = %s, want code %s with a fix_hint", body, tc.wantCode)
			}
			// A request that should reach the router must not have been stopped by the guard.
			if tc.wantCode == "" && (e.Error.Code == "forbidden_origin" || e.Error.Code == "unsupported_media_type") {
				t.Fatalf("the guard answered a request it should have let through: %s", body)
			}
		})
	}

	// Reads are not guarded: nothing can be changed by reading.
	status, _, _ := write{http.MethodGet, "/healthz", "", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}}.send(t, srv)
	if status != http.StatusOK {
		t.Fatalf("a cross-site read: status = %d, want 200", status)
	}
}

// TestGuardKeyedRoutes: /bark/* and POST /api/notify with a Bearer key are
// authenticated by the key, so they skip the origin rule and answer CORS
// instead: a script on a page Hearth hosts on another port must be able to
// send a notification.
func TestGuardKeyedRoutes(t *testing.T) {
	srv, _, _ := newNotifyServer(t, true)
	evil := map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}

	status, h, body := write{http.MethodPost, "/api/notify", `{"title":"from a page"}`,
		map[string]string{"Authorization": "Bearer testkey", "Content-Type": "application/json", "Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"}}.send(t, srv)
	if status != http.StatusOK || h.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("notify with a key from another origin: status = %d headers = %v body = %s", status, h, body)
	}
	// The key still has to be right; the guard does not replace it.
	if status, _, _ := (write{http.MethodPost, "/api/notify", `{"title":"x"}`,
		map[string]string{"Authorization": "Bearer wrong", "Origin": "https://evil.example"}}).send(t, srv); status != http.StatusUnauthorized {
		t.Fatalf("a wrong key: status = %d, want 401", status)
	}
	// Without the key the route is an ordinary write: the origin rule applies.
	status, _, body = write{http.MethodPost, "/api/notify", `{"title":"x"}`,
		map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}}.send(t, srv)
	var e errorBody
	_ = json.Unmarshal(body, &e)
	if status != http.StatusForbidden || e.Error.Code != "forbidden_origin" {
		t.Fatalf("notify without a key from another origin: status = %d body = %s", status, body)
	}

	// Bark keeps its formats: a form post and a GET, from any origin.
	if status, h, _ := (write{http.MethodPost, "/bark/testkey", "title=ft&body=fb",
		map[string]string{"Content-Type": "application/x-www-form-urlencoded", "Origin": "https://evil.example"}}).send(t, srv); status != http.StatusOK || h.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("bark form post: status = %d headers = %v", status, h)
	}
	if status, h, _ := (write{http.MethodGet, "/bark/testkey/hello", "", evil}).send(t, srv); status != http.StatusOK || h.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("bark GET: status = %d headers = %v", status, h)
	}

	// The preflight a page script triggers first.
	for _, q := range []write{
		{http.MethodOptions, "/api/notify", "", map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "POST",
			"Access-Control-Request-Headers": "authorization, content-type"}},
		{http.MethodOptions, "/bark/push", "", map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "POST",
			"Access-Control-Request-Headers": "content-type"}},
	} {
		status, h, body := q.send(t, srv)
		if status != http.StatusNoContent || h.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("preflight %s: status = %d headers = %v body = %s", q.path, status, h, body)
		}
		for _, want := range []string{"POST", "GET"} {
			if !strings.Contains(h.Get("Access-Control-Allow-Methods"), want) {
				t.Errorf("preflight %s: methods = %q, want it to include %s", q.path, h.Get("Access-Control-Allow-Methods"), want)
			}
		}
		for _, want := range []string{"Authorization", "Content-Type"} {
			if !strings.Contains(h.Get("Access-Control-Allow-Headers"), want) {
				t.Errorf("preflight %s: headers = %q, want it to include %s (the browser refuses the real request otherwise)", q.path, h.Get("Access-Control-Allow-Headers"), want)
			}
		}
	}

	// Every other route is left as it was: no CORS answer, whatever the router
	// makes of an OPTIONS (a known path answers 405).
	if status, h, _ := (write{http.MethodOptions, "/api/apps", "", map[string]string{"Origin": "https://evil.example", "Access-Control-Request-Method": "POST"}}).send(t, srv); status != http.StatusMethodNotAllowed || h.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("preflight on an ordinary route: status = %d headers = %v, want 405 and no CORS", status, h)
	}
	if _, h, _ := (write{http.MethodPut, "/api/notify/dnd", dndBody, nil}).send(t, srv); h.Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("an ordinary route must not advertise CORS")
	}
}
