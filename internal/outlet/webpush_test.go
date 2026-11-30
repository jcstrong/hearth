package outlet

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// The tests stand in for both ends: they hold the subscription's private key,
// as a browser does, and open what the outlet encrypted for it.

const (
	vapidSubject = "https://github.com/jcstrong/hearth"
	testTTL      = 86400
)

// browser is a subscription together with its private half.
type browser struct {
	sub  PushSubscription
	priv *ecdsa.PrivateKey
	auth []byte
}

func newBrowser(t *testing.T, endpoint string) *browser {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		t.Fatal(err)
	}
	pub := elliptic.Marshal(elliptic.P256(), priv.X, priv.Y)
	return &browser{
		sub: PushSubscription{
			Endpoint: endpoint,
			P256dh:   base64.RawURLEncoding.EncodeToString(pub),
			Auth:     base64.RawURLEncoding.EncodeToString(auth),
		},
		priv: priv,
		auth: auth,
	}
}

// open decrypts an aes128gcm record the way the browser's push stack would
// (RFC 8291) and returns the plaintext without its padding.
func (b *browser) open(t *testing.T, record []byte) []byte {
	t.Helper()
	if len(record) < pushHeader+17 || record[20] != 65 {
		t.Fatalf("not an aes128gcm record: %d bytes, key length %d", len(record), record[20])
	}
	salt, sender, ciphertext := record[:16], record[21:86], record[86:]
	x, _ := elliptic.P256().ScalarMult(new(big.Int).SetBytes(sender[1:33]), new(big.Int).SetBytes(sender[33:]), b.priv.D.Bytes())
	shared := make([]byte, 32)
	x.FillBytes(shared)
	derive := func(secret, salt []byte, info string, n int) []byte {
		prk, err := hkdf.Extract(sha256.New, secret, salt)
		if err != nil {
			t.Fatal(err)
		}
		key, err := hkdf.Expand(sha256.New, prk, info, n)
		if err != nil {
			t.Fatal(err)
		}
		return key
	}
	uaPublic, _ := base64.RawURLEncoding.DecodeString(b.sub.P256dh)
	ikm := derive(shared, b.auth, "WebPush: info\x00"+string(uaPublic)+string(sender), 32)
	block, err := aes.NewCipher(derive(ikm, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := gcm.Open(nil, derive(ikm, salt, "Content-Encoding: nonce\x00", 12), ciphertext, nil)
	if err != nil {
		t.Fatal("the record does not open with the subscription's key")
	}
	// content || 0x02 || zero padding
	end := len(plain) - 1
	for end >= 0 && plain[end] == 0 {
		end--
	}
	if end < 0 || plain[end] != 0x02 {
		t.Fatalf("padding delimiter missing: %q", plain)
	}
	return plain[:end]
}

// ---- a fake push service ----

type pushReq struct {
	Method, Path, ContentType, Encoding, TTL, Urgency, Authorization string
	Body                                                             []byte
}

// fakePush records every request and answers with the handler of the moment;
// the default answer is 201.
type fakePush struct {
	mu      sync.Mutex
	srv     *httptest.Server
	log     []pushReq
	respond func(w http.ResponseWriter, r *http.Request, body []byte)
}

func newFakePush(t *testing.T) *fakePush {
	t.Helper()
	p := &fakePush{}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p.mu.Lock()
		p.log = append(p.log, pushReq{
			Method: r.Method, Path: r.URL.Path, ContentType: r.Header.Get("Content-Type"), Encoding: r.Header.Get("Content-Encoding"),
			TTL: r.Header.Get("TTL"), Urgency: r.Header.Get("Urgency"), Authorization: r.Header.Get("Authorization"), Body: body,
		})
		respond := p.respond
		p.mu.Unlock()
		if respond == nil {
			w.WriteHeader(http.StatusCreated)
			return
		}
		respond(w, r, body)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// answer makes the service reply with the same status, headers and body every time.
func (p *fakePush) answer(status int, header map[string]string, body string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.respond = func(w http.ResponseWriter, _ *http.Request, _ []byte) {
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// requests is a copy of what the service has been sent so far.
func (p *fakePush) requests() []pushReq {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]pushReq(nil), p.log...)
}

func keys(t *testing.T) PushOptions {
	t.Helper()
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return PushOptions{VAPIDPublicKey: pub, VAPIDPrivateKey: priv, Subscriber: vapidSubject, TTL: testTTL}
}

func payloadOf(t *testing.T, plain []byte) pushPayload {
	t.Helper()
	var p pushPayload
	if err := json.Unmarshal(plain, &p); err != nil {
		t.Fatalf("payload is not the expected JSON: %v in %q", err, plain)
	}
	return p
}

func TestPushSendsEncryptedRecordWithVAPIDAndHeaders(t *testing.T) {
	svc := newFakePush(t)
	b := newBrowser(t, svc.srv.URL+"/push/QH4hGTestWaaUJT2Q6xt-98765")
	o := keys(t)
	o.Urgency = webpush.UrgencyHigh
	if err := (&WebPush{}).Push(context.Background(), b.sub, Message{ID: 43, Title: "备份完成", Body: "耗时 3 分钟", Level: "timeSensitive"}, o); err != nil {
		t.Fatal(err)
	}
	all := svc.requests()
	if len(all) != 1 {
		t.Fatalf("requests = %d, want 1", len(all))
	}
	got := all[0]
	if got.Method != http.MethodPost || got.Path != "/push/QH4hGTestWaaUJT2Q6xt-98765" {
		t.Errorf("request = %s %s", got.Method, got.Path)
	}
	if got.ContentType != "application/octet-stream" || got.Encoding != "aes128gcm" {
		t.Errorf("content-type = %q, content-encoding = %q", got.ContentType, got.Encoding)
	}
	if got.TTL != "86400" {
		t.Errorf("TTL = %q, want 86400 (24 hours)", got.TTL)
	}
	if got.Urgency != "high" {
		t.Errorf("Urgency = %q, want high", got.Urgency)
	}
	// One record of the standard size, and nothing on the wire in clear.
	if len(got.Body) != int(webpush.MaxRecordSize) {
		t.Errorf("record is %d bytes, want %d", len(got.Body), webpush.MaxRecordSize)
	}
	if strings.Contains(string(got.Body), "备份完成") || strings.Contains(string(got.Body), b.sub.Auth) {
		t.Error("the record carries plaintext or the auth secret")
	}
	if p := payloadOf(t, b.open(t, got.Body)); p.ID != 43 || p.Title != "备份完成" || p.Body != "耗时 3 分钟" {
		t.Errorf("payload = %+v", p)
	}

	// VAPID: "vapid t=<JWT>, k=<application server key>". The token is signed
	// by the private half of k, names the push service as audience and the
	// public address as subject, and does not expire within the hour.
	auth := got.Authorization
	scheme := "vapid t="
	if !strings.HasPrefix(auth, scheme) || !strings.HasSuffix(auth, ", k="+o.VAPIDPublicKey) {
		t.Fatalf("Authorization = %q (public key %q)", auth, o.VAPIDPublicKey)
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(auth, scheme), ", k="+o.VAPIDPublicKey), ".")
	if len(parts) != 3 {
		t.Fatalf("VAPID token is not a JWT: %q", auth)
	}
	decode := func(s string) []byte {
		raw, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("VAPID token: %v", err)
		}
		return raw
	}
	var head struct {
		Alg string `json:"alg"`
	}
	if raw := decode(parts[0]); json.Unmarshal(raw, &head) != nil || head.Alg != "ES256" {
		t.Errorf("JWT header = %s", raw)
	}
	var claims map[string]any
	if raw := decode(parts[1]); json.Unmarshal(raw, &claims) != nil {
		t.Fatalf("JWT claims = %s", raw)
	}
	if claims["aud"] != svc.srv.URL || claims["sub"] != vapidSubject {
		t.Errorf("claims = %v, want aud %q and sub %q", claims, svc.srv.URL, vapidSubject)
	}
	if exp, ok := claims["exp"].(float64); !ok || time.Unix(int64(exp), 0).Before(time.Now().Add(time.Hour)) {
		t.Errorf("exp = %v, want at least an hour ahead", claims["exp"])
	}
	if sig := decode(parts[2]); len(sig) != 64 || !signedBy(o.VAPIDPublicKey, []byte(parts[0]+"."+parts[1]), sig) {
		t.Error("VAPID token is not signed by the application server key")
	}
	if strings.Contains(auth, o.VAPIDPrivateKey) {
		t.Error("the Authorization header carries the private key")
	}
}

func signedBy(publicKey string, signingInput, sig []byte) bool {
	point, err := base64.RawURLEncoding.DecodeString(publicKey)
	if err != nil {
		return false
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), point)
	if x == nil {
		return false
	}
	digest := sha256.Sum256(signingInput)
	return ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:]))
}

func TestPushPassesUrgencyThrough(t *testing.T) {
	svc := newFakePush(t)
	b := newBrowser(t, svc.srv.URL+"/x")
	for _, u := range []webpush.Urgency{webpush.UrgencyNormal, webpush.UrgencyHigh, ""} {
		o := keys(t)
		o.Urgency = u
		if err := (&WebPush{}).Push(context.Background(), b.sub, Message{Title: "t"}, o); err != nil {
			t.Fatal(err)
		}
		reqs := svc.requests()
		if got := reqs[len(reqs)-1].Urgency; got != string(u) {
			t.Errorf("Urgency option %q came through as %q", u, got)
		}
	}
}

func TestPushCutsALongBodyAtCharacterBoundaries(t *testing.T) {
	svc := newFakePush(t)
	b := newBrowser(t, svc.srv.URL+"/x")
	room := int(webpush.MaxRecordSize) - pushOver
	for _, tc := range []struct {
		name, body string
		width      int // bytes per character
	}{
		{"CJK", strings.Repeat("字", 3000), 3},
		{"emoji", strings.Repeat("📘", 3000), 4},
		{"ASCII", strings.Repeat("a", 5000), 1},
	} {
		m := Message{ID: 7, Title: "标题", Body: tc.body}
		if err := (&WebPush{}).Push(context.Background(), b.sub, m, keys(t)); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		reqs := svc.requests()
		plain := b.open(t, reqs[len(reqs)-1].Body)
		if len(plain) > room {
			t.Errorf("%s: payload is %d bytes, over the %d of room", tc.name, len(plain), room)
		}
		p := payloadOf(t, plain)
		if p.ID != 7 || p.Title != "标题" || !utf8.ValidString(p.Body) || !strings.HasSuffix(p.Body, ellipsis) {
			t.Errorf("%s: payload = %+v", tc.name, p)
			continue
		}
		kept := len([]rune(p.Body)) - 1
		if p.Body != string([]rune(tc.body)[:kept])+ellipsis {
			t.Errorf("%s: the body kept is not the start of the original", tc.name)
		}
		// The longest start that fits: one more character would not have.
		if oneMore, _ := encode(m, kept+1); len(oneMore) <= room {
			t.Errorf("%s: kept %d characters although %d fit (%d bytes of %d)", tc.name, kept, kept+1, len(plain), room)
		}
		if kept*tc.width < room-64 {
			t.Errorf("%s: kept only %d characters, %d bytes of %d", tc.name, kept, kept*tc.width, room)
		}
	}

	// A short body is sent whole, and without the ellipsis.
	if err := (&WebPush{}).Push(context.Background(), b.sub, Message{Title: "t", Body: "short"}, keys(t)); err != nil {
		t.Fatal(err)
	}
	last := svc.requests()
	if p := payloadOf(t, b.open(t, last[len(last)-1].Body)); p.Body != "short" || p.ID != 0 {
		t.Errorf("short payload = %+v", p)
	}
}

func TestPushAnswersAreClassified(t *testing.T) {
	inAnHour := time.Now().UTC().Add(time.Hour).Format(http.TimeFormat)
	cases := []struct {
		name       string
		status     int
		header     map[string]string
		wantAction PushAction
		wantWait   time.Duration
		wantCalls  int
	}{
		{"gone", http.StatusGone, nil, PushGone, 0, 1},
		{"not found", http.StatusNotFound, nil, PushGone, 0, 1},
		{"bad request", http.StatusBadRequest, nil, PushReject, 0, 1},
		{"too large, and still too large when cut", http.StatusRequestEntityTooLarge, nil, PushReject, 0, 2},
		{"throttled, Retry-After in seconds", http.StatusTooManyRequests, map[string]string{"Retry-After": "120"}, PushThrottle, 120 * time.Second, 1},
		{"throttled, Retry-After as a date", http.StatusTooManyRequests, map[string]string{"Retry-After": inAnHour}, PushThrottle, 59 * time.Minute, 1},
		{"throttled without Retry-After", http.StatusTooManyRequests, nil, PushThrottle, 0, 1},
		{"server error", http.StatusServiceUnavailable, nil, PushRetry, 0, 1},
		{"forbidden", http.StatusForbidden, nil, PushRetry, 0, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newFakePush(t)
			svc.answer(tc.status, tc.header, "{\"statusCode\":410,\n \"reason\": \"Unregistered\"}")
			b := newBrowser(t, svc.srv.URL+"/QH4hGTestWaaUJT2Q6xt-98765")
			err := (&WebPush{}).Push(context.Background(), b.sub, Message{Title: "t"}, keys(t))
			var pe *PushError
			if !errors.As(err, &pe) {
				t.Fatalf("err = %v, want a *PushError", err)
			}
			if pe.Action != tc.wantAction || pe.Status != tc.status {
				t.Errorf("action/status = %v/%d, want %v/%d (%s)", pe.Action, pe.Status, tc.wantAction, tc.status, err)
			}
			if pe.RetryAfter < tc.wantWait {
				t.Errorf("wait = %v, want at least %v", pe.RetryAfter, tc.wantWait)
			}
			if text := err.Error(); !strings.Contains(text, "HTTP "+strconv.Itoa(tc.status)) || !strings.Contains(text, "Unregistered") || strings.Contains(text, "\n") {
				t.Errorf("error = %q, want the status and the service's reason on one line", text)
			}
			if strings.Contains(err.Error(), "QH4hGTestWaaUJT2Q6xt") || strings.Contains(err.Error(), b.sub.Endpoint) {
				t.Errorf("error leaks the endpoint: %q", err.Error())
			}
			if n := len(svc.requests()); n != tc.wantCalls {
				t.Errorf("requests = %d, want %d", n, tc.wantCalls)
			}
		})
	}
}

func TestPush413CutsAgainAndResends(t *testing.T) {
	svc := newFakePush(t)
	b := newBrowser(t, svc.srv.URL+"/x")
	// A service that takes no record over 2048 bytes.
	svc.mu.Lock()
	svc.respond = func(w http.ResponseWriter, _ *http.Request, body []byte) {
		if len(body) > pushSmallRecord {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}
	svc.mu.Unlock()
	if err := (&WebPush{}).Push(context.Background(), b.sub, Message{Title: "t", Body: strings.Repeat("字", 3000)}, keys(t)); err != nil {
		t.Fatalf("the second, smaller record should be accepted: %v", err)
	}
	reqs := svc.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %d, want 2: the record, then the cut one", len(reqs))
	}
	if len(reqs[0].Body) != int(webpush.MaxRecordSize) || len(reqs[1].Body) != pushSmallRecord {
		t.Errorf("records = %d and %d bytes, want %d and %d", len(reqs[0].Body), len(reqs[1].Body), webpush.MaxRecordSize, pushSmallRecord)
	}
	p := payloadOf(t, b.open(t, reqs[1].Body))
	if len(p.Body) > pushSmallRecord-pushOver || !strings.HasSuffix(p.Body, ellipsis) || !utf8.ValidString(p.Body) {
		t.Errorf("resent body = %q", p.Body)
	}
	if reqs[1].TTL != "86400" || reqs[1].Authorization == "" || reqs[1].Encoding != "aes128gcm" {
		t.Errorf("the resend lacks TTL, VAPID or the encoding: %+v", pushReq{TTL: reqs[1].TTL, Encoding: reqs[1].Encoding, Authorization: reqs[1].Authorization})
	}
}

func TestPushWithUnusableKeysIsRejectedWithoutARequest(t *testing.T) {
	svc := newFakePush(t)
	b := newBrowser(t, svc.srv.URL+"/x")
	b.sub.P256dh = base64.RawURLEncoding.EncodeToString(make([]byte, 65)) // 65 zero bytes: not a point on the curve
	err := (&WebPush{}).Push(context.Background(), b.sub, Message{Title: "t"}, keys(t))
	var pe *PushError
	if !errors.As(err, &pe) || pe.Action != PushReject {
		t.Fatalf("err = %+v, want PushReject", err)
	}
	if n := len(svc.requests()); n != 0 {
		t.Errorf("keys that cannot be used still made %d requests", n)
	}
}

func TestPushNetworkErrorIsRetryableAndNamesNoEndpoint(t *testing.T) {
	// Nothing listens on this port, and the path carries a token that must
	// not come back in the error text.
	b := newBrowser(t, "http://127.0.0.1:1/push/TOKEN-that-must-not-leak")
	err := (&WebPush{}).Push(context.Background(), b.sub, Message{Title: "t"}, keys(t))
	var pe *PushError
	if !errors.As(err, &pe) || pe.Action != PushRetry || pe.Status != 0 {
		t.Fatalf("err = %+v, want a retryable PushError with no status", err)
	}
	if strings.Contains(err.Error(), "TOKEN-that-must-not-leak") {
		t.Errorf("error leaks the endpoint: %q", err.Error())
	}
}

// ---- routing ----

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// to makes a client that sends every request to srv, whatever URL it was given.
func to(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		u, _ := url.Parse(srv.URL)
		r2 := r.Clone(r.Context())
		r2.URL.Scheme, r2.URL.Host, r2.Host = u.Scheme, u.Host, u.Host
		return http.DefaultTransport.RoundTrip(r2)
	})}
}

// dead is a connection that gets nowhere, the way a proxy that is down does.
func dead() *http.Client {
	return &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("proxyconnect tcp: dial tcp 127.0.0.1:7890: connect: connection refused")
	})}
}

const testProxy = "http://127.0.0.1:7890"

func TestPushRoutes(t *testing.T) {
	for _, tc := range []struct {
		endpoint, proxy string
		want            []string
	}{
		{"https://web.push.apple.com/abc", "", []string{routeEnv}},
		{"https://fcm.googleapis.com/fcm/send/xyz", "", []string{routeEnv}},
		{"https://fcm.googleapis.com/fcm/send/xyz", testProxy, []string{testProxy, ""}},
		{"https://FCM.googleapis.com/wp/xyz", testProxy, []string{testProxy, ""}},
		{"https://web.push.apple.com/abc", testProxy, []string{"", testProxy}},
		{"https://updates.push.services.mozilla.com/wpush/v2/abc", testProxy, []string{"", testProxy}},
		{"https://fcm.googleapis.com.other.example/x", testProxy, []string{"", testProxy}},
	} {
		got := pushRoutes(tc.endpoint, tc.proxy)
		if strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("routes(%q, %q) = %q, want %q", tc.endpoint, tc.proxy, got, tc.want)
		}
	}
}

// routed wires the outlet to one fake service per route and notes the routes
// it is asked for.
type routed struct {
	mu      sync.Mutex
	asked   []string
	servers map[string]*fakePush // by route
	dead    map[string]bool      // routes whose connection fails
}

func (r *routed) client(route string) *http.Client {
	r.mu.Lock()
	r.asked = append(r.asked, route)
	r.mu.Unlock()
	if r.dead[route] {
		return dead()
	}
	return to(r.servers[route].srv)
}

func (r *routed) routesAsked() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.asked...)
}

func TestPushTriesTheOtherRouteOnlyWhenTheRouteMayBeToBlame(t *testing.T) {
	const (
		fcm   = "https://fcm.googleapis.com/fcm/send/xyz"
		apple = "https://web.push.apple.com/abc"
	)
	created := func(p *fakePush) { p.answer(http.StatusCreated, nil, "") }
	refused := func(p *fakePush, status int) {
		p.answer(status, nil, "")
	}

	cases := []struct {
		name      string
		endpoint  string
		proxy     string
		proxyDown bool
		// prepare gets the service of the first route and, when there is
		// one, of the second.
		prepare   func(first, second *fakePush)
		wantOK    bool
		wantAsk   []string
		wantCalls map[string]int // route -> requests
		wantText  string         // in the error
	}{
		{
			name: "FCM: the proxy delivers", endpoint: fcm, proxy: testProxy,
			prepare: func(first, _ *fakePush) { created(first) },
			wantOK:  true, wantAsk: []string{testProxy}, wantCalls: map[string]int{testProxy: 1, "": 0},
		},
		{
			name: "FCM: the proxy is down, a direct connection delivers", endpoint: fcm, proxy: testProxy, proxyDown: true,
			prepare: func(_, second *fakePush) { created(second) },
			wantOK:  true, wantAsk: []string{testProxy, ""}, wantCalls: map[string]int{"": 1},
		},
		{
			name: "FCM: the proxy answers 503, a direct connection delivers", endpoint: fcm, proxy: testProxy,
			prepare: func(first, second *fakePush) { refused(first, http.StatusServiceUnavailable); created(second) },
			wantOK:  true, wantAsk: []string{testProxy, ""}, wantCalls: map[string]int{testProxy: 1, "": 1},
		},
		{
			name: "FCM: the proxy refuses the request itself, no second route", endpoint: fcm, proxy: testProxy,
			prepare: func(first, _ *fakePush) { refused(first, http.StatusBadRequest) },
			wantAsk: []string{testProxy}, wantCalls: map[string]int{testProxy: 1, "": 0}, wantText: "HTTP 400",
		},
		{
			name: "Apple: a direct connection delivers, the proxy is not asked", endpoint: apple, proxy: testProxy,
			prepare: func(first, _ *fakePush) { created(first) },
			wantOK:  true, wantAsk: []string{""}, wantCalls: map[string]int{"": 1, testProxy: 0},
		},
		{
			name: "Apple: a direct connection is refused, the proxy delivers", endpoint: apple, proxy: testProxy,
			prepare: func(first, second *fakePush) { refused(first, http.StatusForbidden); created(second) },
			wantOK:  true, wantAsk: []string{"", testProxy}, wantCalls: map[string]int{"": 1, testProxy: 1},
		},
		{
			name: "both routes fail: the last answer is reported", endpoint: fcm, proxy: testProxy,
			prepare: func(first, second *fakePush) {
				refused(first, http.StatusBadGateway)
				refused(second, http.StatusServiceUnavailable)
			},
			wantAsk: []string{testProxy, ""}, wantCalls: map[string]int{testProxy: 1, "": 1}, wantText: "HTTP 503",
		},
		{
			name: "a gone subscription is gone on every route", endpoint: apple, proxy: testProxy,
			prepare: func(first, _ *fakePush) { refused(first, http.StatusGone) },
			wantAsk: []string{""}, wantCalls: map[string]int{"": 1, testProxy: 0}, wantText: "HTTP 410",
		},
		{
			name: "no push proxy: one route, which follows the environment", endpoint: fcm, proxy: "",
			prepare: func(first, _ *fakePush) { refused(first, http.StatusServiceUnavailable) },
			wantAsk: []string{routeEnv}, wantCalls: map[string]int{routeEnv: 1}, wantText: "HTTP 503",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rr := &routed{servers: map[string]*fakePush{}, dead: map[string]bool{}}
			routes := pushRoutes(tc.endpoint, tc.proxy)
			for _, route := range routes {
				rr.servers[route] = newFakePush(t)
			}
			rr.dead[testProxy] = tc.proxyDown
			var second *fakePush
			if len(routes) > 1 {
				second = rr.servers[routes[1]]
			}
			tc.prepare(rr.servers[routes[0]], second)

			w := &WebPush{HTTP: rr.client}
			o := keys(t)
			o.Proxy = tc.proxy
			err := w.Push(context.Background(), newBrowser(t, tc.endpoint).sub, Message{Title: "t"}, o)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, want ok = %v", err, tc.wantOK)
			}
			if err != nil && tc.wantText != "" && !strings.Contains(err.Error(), tc.wantText) {
				t.Errorf("error = %q, want it to say %q", err.Error(), tc.wantText)
			}
			if asked := rr.routesAsked(); strings.Join(asked, "|") != strings.Join(tc.wantAsk, "|") {
				t.Errorf("routes asked = %v, want %v", asked, tc.wantAsk)
			}
			for route, want := range tc.wantCalls {
				if n := len(rr.servers[route].requests()); n != want {
					t.Errorf("route %q got %d requests, want %d", route, n, want)
				}
			}
		})
	}
}

func TestValidPushKeys(t *testing.T) {
	b := newBrowser(t, "https://x/y")
	point, _ := base64.RawURLEncoding.DecodeString(b.sub.P256dh)
	zeros := base64.RawURLEncoding.EncodeToString(make([]byte, 65))
	for _, tc := range []struct {
		name         string
		p256dh, auth string
		ok           bool
	}{
		{"URL alphabet, unpadded", b.sub.P256dh, b.sub.Auth, true},
		{"URL alphabet, padded", base64.URLEncoding.EncodeToString(point), b.sub.Auth, true},
		{"standard alphabet", base64.StdEncoding.EncodeToString(point), base64.StdEncoding.EncodeToString(b.auth), true},
		{"65 bytes that are not a point", zeros, b.sub.Auth, false},
		{"wrong length", base64.RawURLEncoding.EncodeToString(point[:64]), b.sub.Auth, false},
		{"not base64", "***", b.sub.Auth, false},
		{"empty", "", b.sub.Auth, false},
		{"empty auth", b.sub.P256dh, "", false},
		{"auth not base64", b.sub.P256dh, "***", false},
	} {
		if err := ValidPushKeys(tc.p256dh, tc.auth); (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok = %v", tc.name, err, tc.ok)
		}
	}
}

func TestClientsAreBuiltPerRouteAndKept(t *testing.T) {
	w := &WebPush{}
	env, err := w.client(routeEnv)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := w.client("")
	if err != nil {
		t.Fatal(err)
	}
	via, err := w.client("http://user:secret@127.0.0.1:7890")
	if err != nil {
		t.Fatal(err)
	}
	proxyOf := func(c *http.Client) func(*http.Request) (*url.URL, error) {
		return c.Transport.(*http.Transport).Proxy
	}
	if env == direct || direct == via || env.Timeout != PushHTTPTimeout {
		t.Errorf("each route has its own client with the push timeout (same: %v %v, timeout %v)", env == direct, direct == via, env.Timeout)
	}
	if proxyOf(env) == nil || proxyOf(via) == nil {
		t.Error("the environment route and the proxy route go through a proxy function")
	}
	if proxyOf(direct) != nil {
		t.Error("a direct connection uses no proxy, the environment's included")
	}
	req, _ := http.NewRequest(http.MethodPost, "https://web.push.apple.com/x", nil)
	if u, err := proxyOf(via)(req); err != nil || u == nil || u.Host != "127.0.0.1:7890" || u.User == nil {
		t.Errorf("the proxy route points at %v (%v)", u, err)
	}
	if again, _ := w.client("http://user:secret@127.0.0.1:7890"); again != via {
		t.Error("a route's client is built once and kept")
	}
	if _, err := w.client("::not a url"); err == nil {
		t.Error("an unusable proxy URL is refused")
	}
}

// A push that gets no answer on the last connection tried says how each
// connection went, through which proxy, and what to do about it, in place of
// the transport's own error: that one names neither the proxy nor where it
// came from.
func TestAPushThatGetsNowhereSaysHowItTriedAndWhatToDo(t *testing.T) {
	const (
		fcm   = "https://fcm.googleapis.com/fcm/send/xyz"
		apple = "https://web.push.apple.com/abc"
		// The push proxy of the notification settings.
		pushProxy = "http://192.168.1.2:8080"
	)
	withProxy := func(*http.Request) (*url.URL, error) { return url.Parse("http://user:secret@192.168.1.3:3128") }
	without := func(*http.Request) (*url.URL, error) { return nil, nil }
	// nowhere is a connection that fails with the given words, the way a
	// transport reports it.
	nowhere := func(text string) *http.Client {
		return &http.Client{Transport: roundTripper(func(*http.Request) (*http.Response, error) {
			return nil, errors.New(text)
		})}
	}
	viaProxy := nowhere("proxyconnect tcp: dial tcp 192.168.1.2:8080: connect: connection refused")
	direct := nowhere("dial tcp 192.168.1.10:443: connect: i/o timeout")
	for _, tc := range []struct {
		name     string
		endpoint string
		proxy    string
		envProxy func(*http.Request) (*url.URL, error)
		dead     map[string]*http.Client // routes whose connection gets nowhere
		refuses  map[string]int          // routes whose push service answers with that status
		want     []string                // all in the error, in this order
	}{
		{
			name: "no proxy anywhere", endpoint: apple, envProxy: without, dead: map[string]*http.Client{routeEnv: direct},
			want: []string{"directly, without a proxy: dial tcp 192.168.1.10:443", "give hearth serve an HTTPS_PROXY", "POST /api/notify/push"},
		},
		{
			name: "the proxy of the environment", endpoint: apple, envProxy: withProxy, dead: map[string]*http.Client{routeEnv: viaProxy},
			want: []string{"through the proxy given by HTTPS_PROXY (http://192.168.1.3:3128): proxyconnect tcp", "take HTTPS_PROXY from hearth serve's environment"},
		},
		{
			name: "the push proxy, then directly", endpoint: fcm, proxy: pushProxy, envProxy: without,
			dead: map[string]*http.Client{pushProxy: viaProxy, "": direct},
			want: []string{"through the push proxy http://192.168.1.2:8080: proxyconnect tcp", "; then directly, without a proxy: dial tcp", "POST {\"proxy\":\"\"} to /api/notify/push"},
		},
		{
			name: "directly, then the push proxy", endpoint: apple, proxy: pushProxy, envProxy: without,
			dead: map[string]*http.Client{"": direct, pushProxy: viaProxy},
			want: []string{"directly, without a proxy: dial tcp", "; then through the push proxy http://192.168.1.2:8080: proxyconnect tcp"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			servers := map[string]*fakePush{}
			w := &WebPush{EnvProxy: tc.envProxy, HTTP: func(route string) *http.Client {
				if c := tc.dead[route]; c != nil {
					return c
				}
				srv, ok := servers[route]
				if !ok {
					srv = newFakePush(t)
					servers[route] = srv
				}
				return to(srv.srv)
			}}
			o := keys(t)
			o.Proxy = tc.proxy
			err := w.Push(context.Background(), newBrowser(t, tc.endpoint).sub, Message{Title: "t"}, o)
			var pe *PushError
			if !errors.As(err, &pe) || pe.Action != PushRetry || pe.Status != 0 {
				t.Fatalf("err = %v, want a retryable PushError with no status", err)
			}
			text := err.Error()
			last := 0
			for _, want := range tc.want {
				i := strings.Index(text[last:], want)
				if i < 0 {
					t.Fatalf("error %q does not say %q after what came before", text, want)
				}
				last += i
			}
			for _, secret := range []string{"secret", "user:", tc.endpoint, "web.push.apple.com", "fcm.googleapis.com"} {
				if strings.Contains(text, secret) {
					t.Errorf("error %q contains %q", text, secret)
				}
			}
			if strings.Contains(text, "\n") || !strings.HasSuffix(text, ".") {
				t.Errorf("error %q is not one sentence group on one line", text)
			}
		})
	}

	// What a push service answered on a connection that was not the last one
	// is part of the account: the proxy got through and was refused, and a
	// direct connection got nowhere.
	refusing := newFakePush(t)
	refusing.answer(http.StatusForbidden, nil, "")
	w := &WebPush{EnvProxy: without, HTTP: func(route string) *http.Client {
		if route == pushProxy {
			return to(refusing.srv)
		}
		return direct
	}}
	o := keys(t)
	o.Proxy = pushProxy
	err := w.Push(context.Background(), newBrowser(t, fcm).sub, Message{Title: "t"}, o)
	if err == nil || !strings.Contains(err.Error(), "through the push proxy "+pushProxy+": push service answered HTTP 403; then directly, without a proxy: dial tcp") {
		t.Errorf("err = %v", err)
	}
}
