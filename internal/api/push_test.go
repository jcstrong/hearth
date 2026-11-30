package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// Web Push routes: GET / POST /api/notify/push, DELETE /api/notify/push/{id}
// and POST /api/notify/push/test.

// fakePusher stands in for the Web Push outlet: it accepts everything unless
// an endpoint is in failing, which it refuses as told.
type fakePusher struct {
	mu      sync.Mutex
	sent    []outlet.PushSubscription
	failing map[string]error
}

func (f *fakePusher) Push(_ context.Context, s outlet.PushSubscription, _ outlet.Message, _ outlet.PushOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, s)
	return f.failing[s.Endpoint]
}

type pushEnv struct {
	srv *httptest.Server
	svc *service.Services
	st  *store.Store
	fp  *fakePusher
}

func newPushEnv(t *testing.T) *pushEnv {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &pushEnv{st: st, fp: &fakePusher{failing: map[string]error{}}}
	e.svc = service.New(service.Deps{Store: st, Outlet: &fakeOutlet{}, Push: e.fp, Tailnet: &memTailnet{raw: "{}"}})
	h := NewHandler(e.svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.srv = httptest.NewServer(h)
	t.Cleanup(e.srv.Close)
	return e
}

const (
	appleEP = "https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765"
	fcmEP   = "https://fcm.googleapis.com/fcm/send/e3MDsXYZ-abcdefghijklmnop"
)

type subKeys struct{ p256dh, auth string }

func keys(t *testing.T) subKeys {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	return subKeys{
		base64.RawURLEncoding.EncodeToString(elliptic.Marshal(elliptic.P256(), priv.X, priv.Y)),
		base64.RawURLEncoding.EncodeToString(auth),
	}
}

// subscribeBody is the POST body of a new subscription.
func subscribeBody(t *testing.T, endpoint, name, extra string) string {
	t.Helper()
	k := keys(t)
	b, err := json.Marshal(map[string]any{"endpoint": endpoint, "keys": map[string]string{"p256dh": k.p256dh, "auth": k.auth}, "name": name})
	if err != nil {
		t.Fatal(err)
	}
	if extra == "" {
		return string(b)
	}
	return strings.TrimSuffix(string(b), "}") + "," + extra + "}"
}

func asInfo(t *testing.T, body []byte) service.PushInfo {
	t.Helper()
	var info service.PushInfo
	if err := json.Unmarshal(body, &info); err != nil {
		t.Fatalf("body is not PushInfo: %v in %s", err, body)
	}
	return info
}

func TestPushRoutes(t *testing.T) {
	env := newPushEnv(t)
	base := env.srv.URL

	// Nothing yet: a key to subscribe with, an empty list, no proxy.
	code, body := get(t, base+"/api/notify/push")
	info := asInfo(t, body)
	if code != http.StatusOK || info.PublicKey == "" || len(info.Subscriptions) != 0 || info.Proxy.Configured || info.Proxy.Masked != "" {
		t.Fatalf("status %d body %s", code, body)
	}
	if !strings.Contains(string(body), `"subscriptions":[]`) || !strings.Contains(string(body), `"proxy":{"configured":false}`) {
		t.Errorf("an empty state is written with empty values: %s", body)
	}

	// A subscription is added (201); what comes back never says where it leads or how to reach it.
	k := keys(t)
	code, body = do(t, http.MethodPost, base+"/api/notify/push",
		subscribeBody(t, appleEP, "My iPhone", `"client":"iPhone · 添加到主屏幕","user_agent":"Mozilla/5.0 (iPhone)"`))
	if code != http.StatusCreated {
		t.Fatalf("status %d body %s", code, body)
	}
	for _, secret := range []string{appleEP, "QH4hGTestWaaUJT2Q6xt-98765", k.p256dh, k.auth} {
		if strings.Contains(string(body), secret) {
			t.Errorf("the response carries %q: %s", secret, body)
		}
	}
	info = asInfo(t, body)
	if len(info.Subscriptions) != 1 || info.Subscriptions[0].EndpointHint != "web.push.apple.com/…8765" || info.Subscriptions[0].Name != "My iPhone" || info.Subscriptions[0].Client != "iPhone · 添加到主屏幕" {
		t.Fatalf("subscriptions = %+v", info.Subscriptions)
	}
	id := info.Subscriptions[0].ID
	if priv, _, _ := env.st.GetSetting(context.Background(), "webpush.vapid_priv"); priv == "" || strings.Contains(string(body), priv) {
		t.Error("the private key is missing from the store, or in the response")
	}
	code, body = do(t, http.MethodPost, base+"/api/notify/push", subscribeBody(t, fcmEP, "Chrome · macOS", ""))
	if code != http.StatusCreated {
		t.Fatalf("status %d body %s", code, body)
	}
	// The same endpoint again is a refresh of the same row: 200.
	fcmID := asInfo(t, body).Subscriptions[0].ID
	code, body = do(t, http.MethodPost, base+"/api/notify/push", subscribeBody(t, fcmEP, "书房 Chrome", ""))
	if info = asInfo(t, body); code != http.StatusOK || len(info.Subscriptions) != 2 || info.Subscriptions[0].ID != fcmID || info.Subscriptions[0].Name != "书房 Chrome" {
		t.Fatalf("refresh: status %d body %s", code, body)
	}

	// A rename and the proxy are writes of the same route; each answers with the whole state.
	code, body = do(t, http.MethodPost, base+"/api/notify/push", `{"id":"`+id+`","name":"客厅 iPad"}`)
	if info = asInfo(t, body); code != http.StatusOK || info.Subscriptions[1].Name != "客厅 iPad" || len(info.Subscriptions) != 2 {
		t.Fatalf("rename: status %d body %s", code, body)
	}
	code, body = do(t, http.MethodPost, base+"/api/notify/push", `{"proxy":"socks5://user:secret@192.168.1.2:1080"}`)
	if info = asInfo(t, body); code != http.StatusOK || !info.Proxy.Configured || info.Proxy.Masked != "socks5://***@192.168.1.2:1080" || strings.Contains(string(body), "secret") {
		t.Fatalf("proxy: status %d body %s", code, body)
	}
	// GET says the same.
	if _, body = get(t, base+"/api/notify/push"); asInfo(t, body).Proxy.Masked != "socks5://***@192.168.1.2:1080" {
		t.Errorf("GET after setting the proxy: %s", body)
	}

	// What cannot be done is an invalid_argument with a flat body, an unknown subscription a not_found.
	for _, tc := range []struct {
		name, body, code string
		want             int
	}{
		{"no keys", `{"endpoint":"https://push.example/x"}`, "invalid_argument", 400},
		{"not json", `not json`, "invalid_argument", 400},
		{"rename of nobody", `{"id":"sub_nope","name":"x"}`, "subscription_not_found", 404},
		{"proxy with a path", `{"proxy":"http://127.0.0.1:7890/path"}`, "invalid_argument", 400},
	} {
		code, body = do(t, http.MethodPost, base+"/api/notify/push", tc.body)
		if code != tc.want || errCode(t, body) != tc.code {
			t.Errorf("%s: status %d code %s body %s", tc.name, code, errCode(t, body), body)
		}
	}

	// Test pushes: every subscription, one of them, an unknown one.
	code, body = post(t, base+"/api/notify/push/test")
	var results []service.DeliveryResult
	if err := json.Unmarshal(body, &results); code != http.StatusOK || err != nil || len(results) != 2 || results[0].Status != "ok" || results[1].Status != "ok" {
		t.Fatalf("test all: status %d body %s (%v)", code, body, err)
	}
	env.fp.mu.Lock()
	env.fp.failing[appleEP] = outlet.PushRefused(http.StatusServiceUnavailable, 0, "")
	n := len(env.fp.sent)
	env.fp.mu.Unlock()
	code, body = do(t, http.MethodPost, base+"/api/notify/push/test", `{"id":"`+id+`"}`)
	if err := json.Unmarshal(body, &results); code != http.StatusOK || err != nil || len(results) != 1 || results[0].Device != "客厅 iPad" || results[0].Status != "failed" || results[0].Attempts != 1 || !strings.Contains(results[0].Error, "HTTP 503") {
		t.Fatalf("test one: status %d body %s (%v)", code, body, err)
	}
	env.fp.mu.Lock()
	made := len(env.fp.sent) - n
	env.fp.mu.Unlock()
	if made != 1 {
		t.Errorf("testing one subscription made %d pushes", made)
	}
	code, body = do(t, http.MethodPost, base+"/api/notify/push/test", `{"id":"sub_nope"}`)
	if code != http.StatusNotFound || errCode(t, body) != "subscription_not_found" {
		t.Errorf("test unknown: status %d body %s", code, body)
	}
	code, body = do(t, http.MethodPost, base+"/api/notify/push/test", `not json`)
	if code != http.StatusBadRequest || errCode(t, body) != "invalid_argument" {
		t.Errorf("test not json: status %d body %s", code, body)
	}
	// The failed test push shows on the subscription, and nothing went into the history.
	_, body = get(t, base+"/api/notify/push")
	info = asInfo(t, body)
	if info.Subscriptions[1].LastError == "" || info.Subscriptions[1].LastOkAt == 0 {
		t.Errorf("after the failed test push: %+v", info.Subscriptions[1])
	}
	if code, body = get(t, base+"/api/notifications?limit=10"); code != http.StatusOK || !strings.Contains(string(body), `"notifications":[]`) {
		t.Errorf("a test push is not a notification: %d %s", code, body)
	}

	// Removing, twice.
	code, body = do(t, http.MethodDelete, base+"/api/notify/push/"+fcmID, "")
	if info = asInfo(t, body); code != http.StatusOK || strings.Contains(string(body), "subscriptions") {
		t.Errorf("remove: status %d body %s", code, body)
	}
	if _, body = get(t, base+"/api/notify/push"); len(asInfo(t, body).Subscriptions) != 1 {
		t.Errorf("after removing: %s", body)
	}
	code, body = do(t, http.MethodDelete, base+"/api/notify/push/"+fcmID, "")
	if code != http.StatusNotFound || errCode(t, body) != "subscription_not_found" {
		t.Errorf("remove twice: status %d body %s", code, body)
	}
}

func TestPushTestNeedsASubscription(t *testing.T) {
	env := newPushEnv(t)
	code, body := post(t, env.srv.URL+"/api/notify/push/test")
	if code != http.StatusServiceUnavailable || errCode(t, body) != "no_outlet_configured" {
		t.Fatalf("status %d body %s", code, body)
	}
}

// raw sends a request exactly as given, without the JSON content type do() adds.
func raw(t *testing.T, method, url, body string, headers map[string]string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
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

func TestPushWritesAreBehindTheOriginGuard(t *testing.T) {
	env := newPushEnv(t)
	base := env.srv.URL
	sub := subscribeBody(t, appleEP, "My iPhone", "")
	for _, tc := range []struct {
		name    string
		method  string
		path    string
		body    string
		headers map[string]string
		want    int
		code    string
	}{
		{"subscription from another origin", http.MethodPost, "/api/notify/push", sub, map[string]string{"Content-Type": "application/json", "Sec-Fetch-Site": "cross-site"}, 403, "forbidden_origin"},
		{"proxy from another origin", http.MethodPost, "/api/notify/push", `{"proxy":"http://127.0.0.1:7890"}`, map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, 403, "forbidden_origin"},
		{"subscription as a form", http.MethodPost, "/api/notify/push", "endpoint=x", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 415, "unsupported_media_type"},
		{"removal from another origin", http.MethodDelete, "/api/notify/push/sub_x", "", map[string]string{"Sec-Fetch-Site": "same-site"}, 403, "forbidden_origin"},
	} {
		code, body := raw(t, tc.method, base+tc.path, tc.body, tc.headers)
		if code != tc.want || errCode(t, body) != tc.code {
			t.Errorf("%s: status %d code %s body %s", tc.name, code, errCode(t, body), body)
		}
	}
	// Same origin, or no browser headers at all (curl): allowed. The second
	// post of the one subscription refreshes it, which is no creation.
	for i, headers := range []map[string]string{{"Content-Type": "application/json", "Sec-Fetch-Site": "same-origin"}, {"Content-Type": "application/json"}} {
		want := http.StatusCreated
		if i > 0 {
			want = http.StatusOK
		}
		if code, body := raw(t, http.MethodPost, base+"/api/notify/push", sub, headers); code != want {
			t.Errorf("with headers %v: status %d, want %d; body %s", headers, code, want, body)
		}
	}
	if code, body := raw(t, http.MethodDelete, base+"/api/notify/push/sub_x", "", map[string]string{"Sec-Fetch-Site": "same-origin"}); code != http.StatusNotFound || errCode(t, body) != "subscription_not_found" {
		t.Errorf("same-origin removal: status %d body %s", code, body)
	}
	// A read is never guarded.
	if code, _ := raw(t, http.MethodGet, base+"/api/notify/push", "", map[string]string{"Sec-Fetch-Site": "cross-site"}); code != http.StatusOK {
		t.Errorf("GET from another origin: status %d", code)
	}
}

// TestContractPush checks the Web Push fixtures against the real handlers.
// Their rules live in push.rules.json.
func TestContractPush(t *testing.T) {
	env := newPushEnv(t)
	base := env.srv.URL
	code, body := do(t, http.MethodPost, base+"/api/notify/push", subscribeBody(t, appleEP, "My iPhone", `"client":"iPhone · 添加到主屏幕","user_agent":"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X)"`))
	if code != http.StatusCreated {
		t.Fatalf("status %d body %s", code, body)
	}
	// A newer subscription whose push service is down.
	code, body = do(t, http.MethodPost, base+"/api/notify/push", subscribeBody(t, fcmEP, "Chrome · macOS", ""))
	if code != http.StatusCreated {
		t.Fatalf("status %d body %s", code, body)
	}
	if code, body = do(t, http.MethodPost, base+"/api/notify/push", `{"proxy":"http://user:secret@192.168.1.2:7890"}`); code != http.StatusOK {
		t.Fatalf("status %d body %s", code, body)
	}
	env.fp.mu.Lock()
	env.fp.failing[fcmEP] = outlet.PushRefused(http.StatusServiceUnavailable, 0, "")
	env.fp.mu.Unlock()
	code, body = post(t, base+"/api/notify/push/test")
	if code != http.StatusOK {
		t.Fatalf("test: status %d body %s", code, body)
	}
	checkPushShape(t, "push.test.json", body)

	code, body = get(t, base+"/api/notify/push")
	wantOK(t, code, body)
	checkPushShape(t, "push.json", body)
	// A write answers with the same state.
	code, body = do(t, http.MethodPost, base+"/api/notify/push", subscribeBody(t, appleEP, "My iPhone", ""))
	if code != http.StatusOK {
		t.Fatalf("refresh: status %d body %s", code, body)
	}
	checkPushShape(t, "push.json", body)
}

// checkPushShape is checkShape with the rules of the Web Push fixtures, which
// live in a file of their own.
func checkPushShape(t *testing.T, name string, actual []byte) {
	t.Helper()
	rulesRaw, err := contractFS.ReadFile("testdata/contract/push.rules.json")
	if err != nil {
		t.Fatalf("read push.rules.json: %v", err)
	}
	var rules map[string]shapeOpts
	if err := json.Unmarshal(rulesRaw, &rules); err != nil {
		t.Fatalf("parse push.rules.json: %v", err)
	}
	rule, ok := rules[name]
	if !ok {
		t.Fatalf("push.rules.json has no entry for %s", name)
	}
	fixtureRaw, err := contractFS.ReadFile("testdata/contract/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	fixture, err := jsonValue(fixtureRaw)
	if err != nil {
		t.Fatalf("parse fixture %s: %v", name, err)
	}
	actualV, err := jsonValue(actual)
	if err != nil {
		t.Fatalf("parse actual response for %s: %v\n%s", name, err, actual)
	}
	var probs []string
	shapeCompare("", fixture, actualV, rule, &probs)
	for _, p := range probs {
		t.Errorf("%s: %s", name, p)
	}
}

// TestServiceWorkerAndManifestAreServedForBrowsers is what a browser needs
// to install the front end and register its service worker: both files with
// a content type that is accepted, and a page CSP that lets a same-origin
// worker run.
func TestServiceWorkerAndManifestAreServedForBrowsers(t *testing.T) {
	files := fstest.MapFS{
		"index.html":           &fstest.MapFile{Data: []byte("<!doctype html><html><head></head><body>hi</body></html>")},
		"sw.js":                &fstest.MapFile{Data: []byte("self.addEventListener('push', () => {})")},
		"manifest.webmanifest": &fstest.MapFile{Data: []byte(`{"name":"Hearth"}`)},
	}
	env := newPushEnv(t)
	srv := httptest.NewServer(NewHandlerWith(env.svc, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Static: files}))
	t.Cleanup(srv.Close)

	// A service worker is refused unless its script is a JavaScript type.
	for path, wantType := range map[string]string{
		"/sw.js":                "text/javascript",
		"/manifest.webmanifest": "application/manifest+json",
	} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); resp.StatusCode != http.StatusOK || !strings.Contains(ct, wantType) {
			t.Errorf("%s: status %d, content type %q, want one containing %q", path, resp.StatusCode, resp.Header.Get("Content-Type"), wantType)
		}
		if len(body) == 0 {
			t.Errorf("%s: empty", path)
		}
	}

	resp, err := http.Get(srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("index.html is served without a CSP")
	}
	allowed := map[string]bool{}
	for _, directive := range strings.Split(csp, ";") {
		fields := strings.Fields(directive)
		if len(fields) == 0 {
			continue
		}
		allowed[strings.ToLower(fields[0])] = slices.Contains(fields, "'self'")
	}
	// A worker falls back from worker-src to child-src to script-src, and
	// where none of them is set, to default-src.
	for _, directive := range []string{"worker-src", "child-src", "script-src"} {
		if set, ok := allowed[directive]; ok && !set {
			t.Errorf("%s in the page CSP does not allow the origin itself: %q", directive, csp)
		}
	}
	if !allowed["worker-src"] && !allowed["child-src"] && !allowed["script-src"] && !allowed["default-src"] {
		t.Errorf("the page CSP keeps a same-origin service worker out: %q", csp)
	}
}
