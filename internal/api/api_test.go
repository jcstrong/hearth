package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		FixHint string `json:"fix_hint"`
	} `json:"error"`
}

// memTailnet is a minimal in-memory tailscaled for handler tests.
type memTailnet struct{ raw string }

func (m *memTailnet) Status(context.Context) (tailscale.Status, error) {
	st := tailscale.Status{BackendState: "Running", CertDomains: []string{"box.ts.net"}}
	st.Self.DNSName = "box.ts.net."
	return st, nil
}
func (m *memTailnet) GetServeConfig(context.Context) ([]byte, string, error) {
	return []byte(m.raw), "1", nil
}
func (m *memTailnet) SetServeConfig(_ context.Context, raw []byte, _ string) error {
	m.raw = string(raw)
	return nil
}
func (m *memTailnet) Refused(context.Context) (bool, error) { return false, nil }

type prober map[int]netprobe.Binding

func (p prober) Probe(_ context.Context, port int) (netprobe.Binding, error) {
	if b, ok := p[port]; ok {
		return b, nil
	}
	return netprobe.NotListening, nil
}

type sentMsg struct {
	Device string
	Msg    outlet.Message
}

type fakeOutlet struct {
	mu   sync.Mutex
	sent []sentMsg
}

func (f *fakeOutlet) Send(_ context.Context, d outlet.Device, m outlet.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, sentMsg{d.Name, m})
	return nil
}

func (f *fakeOutlet) last() sentMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent[len(f.sent)-1]
}

func newServer(t *testing.T) (*httptest.Server, *store.Store) {
	srv, st, _ := newNotifyServer(t, false)
	return srv, st
}

// newNotifyServer also returns the fake outlet; withApp publishes app "demo"
// (notify key "testkey") and adds a Bark device.
func newNotifyServer(t *testing.T, withApp bool) (*httptest.Server, *store.Store, *fakeOutlet) {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	fo := &fakeOutlet{}
	svc := service.New(service.Deps{
		Store: st, Tailnet: &memTailnet{raw: "{}"}, Outlet: fo,
		Prober: prober{5199: netprobe.Loopback, 6000: netprobe.AllInterfaces},
		NewKey: func() string { return "testkey" },
		// fixed at local noon so default quiet hours (00:30-07:30) never apply
		Now: func() time.Time { return time.Date(2026, 11, 9, 12, 0, 0, 0, time.Local) },
	})
	if withApp {
		if _, err := svc.Apps.Publish(context.Background(), service.PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Notify.AddDevice(context.Background(), "iphone", "DEVICEKEY123456", ""); err != nil {
			t.Fatal(err)
		}
	}
	h := NewHandler(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, st, fo
}

func do(t *testing.T, method, url, body string) (int, []byte) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		// Writes with a body have to be JSON; tests send it like the front end does.
		req.Header.Set("Content-Type", "application/json")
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
	return resp.StatusCode, b
}

func get(t *testing.T, url string) (int, []byte) { return do(t, http.MethodGet, url, "") }

func TestHealthz(t *testing.T) {
	srv, _ := newServer(t)
	code, body := get(t, srv.URL+"/healthz")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil || got["status"] != "ok" {
		t.Fatalf("body = %s (err %v)", body, err)
	}
}

func TestVersion(t *testing.T) {
	srv, _ := newServer(t)
	code, body := get(t, srv.URL+"/api/version")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var got map[string]string
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"version", "commit", "go"} {
		if got[k] == "" {
			t.Errorf("missing %q in %s", k, body)
		}
	}
}

func TestListAppsEmpty(t *testing.T) {
	srv, _ := newServer(t)
	code, body := get(t, srv.URL+"/api/apps")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var got struct {
		Apps []json.RawMessage `json:"apps"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Apps == nil || len(got.Apps) != 0 {
		t.Fatalf("apps should be an empty array, body = %s", body)
	}
}

func TestPublishLifecycle(t *testing.T) {
	srv, _ := newServer(t)
	code, body := do(t, http.MethodPost, srv.URL+"/api/apps", `{"name":"Demo","port":5199,"owner":"openclaw"}`)
	if code != http.StatusCreated {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var res struct {
		App       map[string]any `json:"app"`
		NotifyKey string         `json:"notify_key"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.App["id"] != "demo" || res.App["remote_url"] != "https://box.ts.net:5199/" || res.App["source"] != "api" || res.NotifyKey == "" {
		t.Fatalf("body = %s", body)
	}
	if _, leaked := res.App["notify_key"]; leaked {
		t.Fatal("notify_key must not be inside app")
	}

	code, body = get(t, srv.URL+"/api/apps/demo")
	if code != http.StatusOK || strings.Contains(string(body), res.NotifyKey) {
		t.Fatalf("status = %d body = %s", code, body)
	}

	code, body = do(t, http.MethodPost, srv.URL+"/api/apps", `{"name":"Demo","port":5199}`)
	if code != http.StatusConflict {
		t.Fatalf("duplicate: status = %d body = %s", code, body)
	}

	code, _ = do(t, http.MethodDelete, srv.URL+"/api/apps/demo", "")
	if code != http.StatusOK {
		t.Fatalf("delete status = %d", code)
	}
	code, _ = get(t, srv.URL+"/api/apps/demo")
	if code != http.StatusNotFound {
		t.Fatalf("after delete status = %d", code)
	}
}

func TestPublishErrorsMapToStatus(t *testing.T) {
	srv, _ := newServer(t)
	cases := []struct {
		body string
		want int
		code string
	}{
		{`{"name":"x","port":6000}`, http.StatusBadRequest, "port_bound_to_all_interfaces"},
		{`{"name":"x","port":7000}`, http.StatusBadRequest, "port_not_listening"},
		{`{"name":"","port":5199}`, http.StatusBadRequest, "invalid_argument"},
		{`not json`, http.StatusBadRequest, "invalid_argument"},
	}
	for _, tc := range cases {
		status, body := do(t, http.MethodPost, srv.URL+"/api/apps", tc.body)
		var e errorBody
		_ = json.Unmarshal(body, &e)
		if status != tc.want || e.Error.Code != tc.code || e.Error.FixHint == "" {
			t.Errorf("%s: status=%d body=%s", tc.body, status, body)
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	srv, _ := newServer(t)
	code, body := do(t, http.MethodPut, srv.URL+"/api/apps", "")
	var e errorBody
	_ = json.Unmarshal(body, &e)
	if code != http.StatusMethodNotAllowed || e.Error.Code != "method_not_allowed" {
		t.Fatalf("status = %d body = %s", code, body)
	}
}

func TestNotFoundUsesErrorFormat(t *testing.T) {
	srv, _ := newServer(t)
	code, body := get(t, srv.URL+"/api/nope")
	if code != http.StatusNotFound {
		t.Fatalf("status = %d", code)
	}
	var e errorBody
	if err := json.Unmarshal(body, &e); err != nil || e.Error.Code != "not_found" {
		t.Fatalf("body = %s (err %v)", body, err)
	}
}

func TestStoreFailureUsesErrorFormat(t *testing.T) {
	srv, st := newServer(t)
	_ = st.Close()
	code, body := get(t, srv.URL+"/api/apps")
	if code != http.StatusInternalServerError {
		t.Fatalf("status = %d", code)
	}
	var e errorBody
	if err := json.Unmarshal(body, &e); err != nil {
		t.Fatal(err)
	}
	if e.Error.Code != "store_error" || e.Error.FixHint == "" {
		t.Fatalf("body = %s", body)
	}
}

func postJSON(t *testing.T, url, bearerKey, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearerKey != "" {
		req.Header.Set("Authorization", "Bearer "+bearerKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func TestNotifyRequiresValidKey(t *testing.T) {
	srv, _, fo := newNotifyServer(t, true)
	for _, key := range []string{"", "wrong"} {
		code, body := postJSON(t, srv.URL+"/api/notify", key, `{"title":"x"}`)
		var e errorBody
		_ = json.Unmarshal(body, &e)
		if code != http.StatusUnauthorized || e.Error.Code != "unauthorized" || e.Error.FixHint == "" {
			t.Errorf("key %q: status=%d body=%s", key, code, body)
		}
	}
	if len(fo.sent) != 0 {
		t.Fatal("unauthorized requests must not reach the outlet")
	}
}

func TestNotifySends(t *testing.T) {
	srv, _, fo := newNotifyServer(t, true)
	code, body := postJSON(t, srv.URL+"/api/notify", "testkey", `{"title":"备份完成","body":"3 分钟","level":"timeSensitive"}`)
	if code != http.StatusOK {
		t.Fatalf("status = %d body = %s", code, body)
	}
	var res struct {
		ID         int64  `json:"id"`
		AppID      string `json:"app_id"`
		Level      string `json:"level"`
		Deliveries []struct {
			Device, Status string
		} `json:"deliveries"`
	}
	if err := json.Unmarshal(body, &res); err != nil {
		t.Fatal(err)
	}
	if res.AppID != "demo" || res.Level != "timeSensitive" || len(res.Deliveries) != 1 || res.Deliveries[0].Status != "ok" {
		t.Fatalf("body = %s", body)
	}
	if m := fo.last().Msg; m.Title != "备份完成" || m.Body != "3 分钟" || m.URL != "https://box.ts.net:5199/" {
		t.Fatalf("outlet msg = %+v", m)
	}
	if strings.Contains(string(body), "testkey") || strings.Contains(string(body), "DEVICEKEY") {
		t.Fatalf("response leaks a key: %s", body)
	}
}

func TestNotifyErrorsMapToStatus(t *testing.T) {
	srv, _, _ := newNotifyServer(t, true)
	cases := []struct {
		body string
		want int
		code string
	}{
		{`{"body":""}`, http.StatusBadRequest, "invalid_argument"},
		{`{"title":"x","level":"loud"}`, http.StatusBadRequest, "invalid_argument"},
		{`not json`, http.StatusBadRequest, "invalid_argument"},
	}
	for _, tc := range cases {
		status, body := postJSON(t, srv.URL+"/api/notify", "testkey", tc.body)
		var e errorBody
		_ = json.Unmarshal(body, &e)
		if status != tc.want || e.Error.Code != tc.code {
			t.Errorf("%s: status=%d body=%s", tc.body, status, body)
		}
	}
	// no device configured -> 503 no_outlet_configured
	srv2, _, _ := newNotifyServer(t, false)
	code, body := postJSON(t, srv2.URL+"/api/notify", "whatever", `{"title":"x"}`)
	if code != http.StatusUnauthorized {
		t.Fatalf("unknown key status = %d body = %s", code, body)
	}
}

func TestBarkCompatPathForms(t *testing.T) {
	srv, _, fo := newNotifyServer(t, true)
	cases := []struct {
		path               string
		title, body, level string
		wantTitleIsAppName bool
	}{
		{"/bark/testkey/just-a-body", "", "just-a-body", "active", true},
		{"/bark/testkey/My%20Title/the%20body", "My Title", "the body", "active", false},
		{"/bark/testkey/T/Sub/B?level=passive&group=g1", "T", "Sub\nB", "passive", false},
		{"/bark/testkey/%E6%A0%87%E9%A2%98/%E5%86%85%E5%AE%B9?level=critical&url=https%3A%2F%2Fx.example%2F", "标题", "内容", "critical", false},
	}
	for _, tc := range cases {
		code, body := get(t, srv.URL+tc.path)
		if code != http.StatusOK {
			t.Fatalf("%s: status = %d body = %s", tc.path, code, body)
		}
		var r struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(body, &r); err != nil || r.Code != 200 || r.Message != "success" {
			t.Fatalf("%s: bark-style body = %s", tc.path, body)
		}
		m := fo.last().Msg
		title := tc.title
		if tc.wantTitleIsAppName {
			title = "Demo"
		}
		if m.Title != title || m.Body != tc.body || m.Level != tc.level {
			t.Errorf("%s: outlet msg = %+v, want title=%q body=%q level=%s", tc.path, m, title, tc.body, tc.level)
		}
	}
	if m := fo.last().Msg; m.URL != "https://x.example/" {
		t.Errorf("url param not forwarded: %+v", m)
	}
}

func TestBarkCompatPostForms(t *testing.T) {
	srv, _, fo := newNotifyServer(t, true)
	code, body := postJSON(t, srv.URL+"/bark/push", "", `{"device_key":"testkey","title":"t","body":"b","level":"passive","group":"gg","sound":"alarm","icon":"x"}`)
	if code != http.StatusOK {
		t.Fatalf("push status = %d body = %s", code, body)
	}
	if m := fo.last().Msg; m.Title != "t" || m.Body != "b" || m.Level != "passive" || m.Group != "gg" {
		t.Fatalf("msg = %+v (unknown Bark options such as sound/icon must be ignored, not rejected)", m)
	}
	resp, err := http.Post(srv.URL+"/bark/testkey", "application/x-www-form-urlencoded", strings.NewReader("title=ft&body=fb"))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("form post status = %d", resp.StatusCode)
	}
	if m := fo.last().Msg; m.Title != "ft" || m.Body != "fb" {
		t.Fatalf("form msg = %+v", m)
	}
}

func TestBarkCompatErrorsUseBarkShape(t *testing.T) {
	srv, _, _ := newNotifyServer(t, true)
	code, body := get(t, srv.URL+"/bark/nokey/hello")
	var r struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		FixHint string `json:"fix_hint"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	if code != http.StatusUnauthorized || r.Code != 401 || r.Message == "" || r.FixHint == "" {
		t.Fatalf("status=%d body=%s", code, body)
	}
	code, body = postJSON(t, srv.URL+"/bark/push", "", `{"title":"no key"}`)
	if code != http.StatusUnauthorized {
		t.Fatalf("push without device_key: status=%d body=%s", code, body)
	}
}

func TestNotificationsHistory(t *testing.T) {
	srv, _, _ := newNotifyServer(t, true)
	for _, title := range []string{"one", "two", "three"} {
		if code, body := postJSON(t, srv.URL+"/api/notify", "testkey", `{"title":"`+title+`"}`); code != http.StatusOK {
			t.Fatalf("%d %s", code, body)
		}
	}
	code, body := get(t, srv.URL+"/api/notifications?limit=2")
	if code != http.StatusOK {
		t.Fatalf("status = %d", code)
	}
	var got struct {
		Notifications []struct {
			Title      string `json:"title"`
			Ingress    string `json:"ingress"`
			Deliveries []struct {
				Device, Status string
			} `json:"deliveries"`
		} `json:"notifications"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Notifications) != 2 || got.Notifications[0].Title != "three" || got.Notifications[0].Ingress != "api" ||
		len(got.Notifications[0].Deliveries) != 1 || got.Notifications[0].Deliveries[0].Device != "iphone" {
		t.Fatalf("body = %s", body)
	}
	if strings.Contains(string(body), "DEVICEKEY") || strings.Contains(string(body), "testkey") {
		t.Fatalf("history leaks a key: %s", body)
	}
}
