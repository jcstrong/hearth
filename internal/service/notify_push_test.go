package service

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
)

// ---- fakes ----

type pushed struct {
	Sub outlet.PushSubscription
	Msg outlet.Message
	Opt outlet.PushOptions
	ctx context.Context
}

// fakePusher stands in for the Web Push outlet: it records every push and
// answers each one as its hook says; without a hook everything is accepted.
type fakePusher struct {
	mu   sync.Mutex
	sent []pushed
	hook func(p pushed) error
}

func (f *fakePusher) Push(ctx context.Context, s outlet.PushSubscription, m outlet.Message, o outlet.PushOptions) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := pushed{Sub: s, Msg: m, Opt: o, ctx: ctx}
	f.sent = append(f.sent, p)
	if f.hook != nil {
		return f.hook(p)
	}
	return nil
}

// to is every push made so far to one endpoint.
func (f *fakePusher) to(endpoint string) []pushed {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []pushed
	for _, p := range f.sent {
		if p.Sub.Endpoint == endpoint {
			out = append(out, p)
		}
	}
	return out
}

func (f *fakePusher) forget() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = nil
}

// spyOutlet is a Bark outlet that looks at the store on every send before accepting.
type spyOutlet struct{ onSend func() error }

func (s *spyOutlet) Send(context.Context, outlet.Device, outlet.Message) error { return s.onSend() }

// ---- environment ----

// pushEnv is a service set with a controllable clock, a fake Bark outlet and
// a fake pusher; withDevice also adds the Bark device "iphone". tune changes
// Deps before the services are wired.
type pushEnv struct {
	*notifyEnv
	fp *fakePusher
	// mu guards the clock for the tests whose subject runs on a goroutine of
	// its own (the retry loop) and reads it there.
	mu sync.Mutex
}

func newPushEnv(t *testing.T, withDevice bool, tune func(*Deps)) *pushEnv {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &pushEnv{notifyEnv: &notifyEnv{fo: &fakeOutlet{}}, fp: &fakePusher{}}
	clock := at(12, 0)
	e.now, e.st = &clock, st
	d := Deps{
		Store: st, Outlet: e.fo, Push: e.fp, Tailnet: newFakeTailnet(existing),
		Prober: fakeProber{5199: netprobe.Loopback}, RetryDelay: time.Nanosecond,
		Now: e.clock(), NewKey: func() string { return "testkey" },
	}
	if tune != nil {
		tune(&d)
	}
	e.svc = New(d)
	ctx := context.Background()
	if _, err := e.svc.Apps.Publish(ctx, PublishRequest{Name: "Demo", ID: "demo", Port: 5199}); err != nil {
		t.Fatal(err)
	}
	if withDevice {
		if _, err := e.svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY123456", ""); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// validKeys makes the keys of a subscription the way a browser does.
func validKeys(t *testing.T) *PushKeys {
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
	return &PushKeys{P256dh: base64.RawURLEncoding.EncodeToString(pub), Auth: base64.RawURLEncoding.EncodeToString(auth)}
}

const (
	appleEP = "https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765"
	fcmEP   = "https://fcm.googleapis.com/fcm/send/e3MDsXYZ-abcdefghijklmnop"
)

// subscribe adds one subscription and returns it as the list shows it.
func (e *pushEnv) subscribe(t *testing.T, name, endpoint string) PushSubscriptionInfo {
	t.Helper()
	info, created, err := e.svc.Notify.SavePush(context.Background(), PushSaveRequest{
		Endpoint: endpoint, Keys: validKeys(t), Name: name, Client: "iPhone · 添加到主屏幕", UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X)",
	})
	if err != nil || !created {
		t.Fatalf("subscribe %s: created = %v, err = %v", name, created, err)
	}
	for _, s := range info.Subscriptions {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("%s is not in the list after subscribing: %+v", name, info.Subscriptions)
	return PushSubscriptionInfo{}
}

func (e *pushEnv) send(t *testing.T, title, level string) (*NotifyResult, error) {
	t.Helper()
	return e.svc.Notify.SendForApp(context.Background(), "demo", NotifyRequest{Title: title, Level: level})
}

// listed is the history, newest first.
func (e *pushEnv) listed(t *testing.T) []Notification {
	t.Helper()
	list, err := e.st.ListNotifications(context.Background(), "", 20)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func (e *pushEnv) subscriptions(t *testing.T) []PushSubscriptionInfo {
	t.Helper()
	info, err := e.svc.Notify.PushInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return info.Subscriptions
}

func (e *pushEnv) item(t *testing.T) NotificationItem {
	t.Helper()
	recent, err := e.svc.Notify.Recent(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	return recent.Items[0]
}

// clock is the clock the services read, taken under the lock: advance may
// move it while they do.
func (e *pushEnv) clock() func() time.Time {
	return func() time.Time {
		e.mu.Lock()
		defer e.mu.Unlock()
		return *e.now
	}
}

func (e *pushEnv) advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	*e.now = e.now.Add(d)
}

// retry runs one turn of the queue and says how many pushes it made.
func (e *pushEnv) retry(t *testing.T) (int, int) {
	t.Helper()
	e.fp.forget()
	ended, err := e.svc.Notify.RetryDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return ended, len(e.fp.sent)
}

// ---- keys, subscriptions and the proxy ----

func TestVAPIDKeysAreMadeOnceAndThePrivateOneStaysInStore(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	first, err := e.svc.Notify.PushInfo(ctx)
	if err != nil || first.PublicKey == "" {
		t.Fatalf("first info: %v %+v", err, first)
	}
	// Many first requests at once still end with one pair.
	var wg sync.WaitGroup
	keysFound := make(chan string, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			info, err := New(Deps{Store: e.st}).Notify.PushInfo(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			keysFound <- info.PublicKey
		}()
	}
	wg.Wait()
	close(keysFound)
	for k := range keysFound {
		if k != first.PublicKey {
			t.Fatalf("a browser would have subscribed to another key: %s != %s", k, first.PublicKey)
		}
	}
	priv, okP, err := e.st.GetSetting(ctx, "webpush.vapid_priv")
	pub, okK, err2 := e.st.GetSetting(ctx, "webpush.vapid_pub")
	if err != nil || err2 != nil || !okP || !okK || pub != first.PublicKey || priv == "" {
		t.Fatalf("stored keys: pub ok %v (%q), priv ok %v, err %v %v", okK, pub, okP, err, err2)
	}
	raw, _ := json.Marshal(first)
	if strings.Contains(string(raw), priv) {
		t.Error("PushInfo carries the private key")
	}
}

func TestSavePushValidatesWhatItIsGiven(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	bad := PushKeys{P256dh: "not-a-key", Auth: "x"}
	for _, tc := range []struct {
		name string
		req  PushSaveRequest
	}{
		{"no scheme", PushSaveRequest{Endpoint: "web.push.apple.com/x", Keys: validKeys(t)}},
		{"not http(s)", PushSaveRequest{Endpoint: "ftp://push.example/x", Keys: validKeys(t)}},
		{"no host", PushSaveRequest{Endpoint: "https:///x", Keys: validKeys(t)}},
		{"no keys", PushSaveRequest{Endpoint: appleEP}},
		{"keys that cannot be used", PushSaveRequest{Endpoint: appleEP, Keys: &bad}},
		{"name too long", PushSaveRequest{Endpoint: appleEP, Keys: validKeys(t), Name: strings.Repeat("名", 65)}},
		{"rename without a name", PushSaveRequest{ID: "sub_x"}},
		{"proxy that is not an address", PushSaveRequest{Proxy: ptr("ftp://x:1")}},
		{"proxy with a path", PushSaveRequest{Proxy: ptr("http://127.0.0.1:7890/path")}},
		{"two things at once", PushSaveRequest{Endpoint: appleEP, Keys: validKeys(t), Proxy: ptr("http://127.0.0.1:7890")}},
		{"nothing", PushSaveRequest{}},
	} {
		if _, _, err := e.svc.Notify.SavePush(ctx, tc.req); code(err) != "invalid_argument" {
			t.Errorf("%s: err = %v, want invalid_argument", tc.name, err)
		}
	}
	if subs := e.subscriptions(t); len(subs) != 0 {
		t.Errorf("rejected requests left subscriptions: %+v", subs)
	}
	// An unknown subscription is a not_found, renamed or removed.
	if _, _, err := e.svc.Notify.SavePush(ctx, PushSaveRequest{ID: "sub_nope", Name: "x"}); code(err) != "subscription_not_found" {
		t.Errorf("rename of an unknown subscription: err = %v", err)
	}
	if err := e.svc.Notify.RemovePush(ctx, "sub_nope"); code(err) != "subscription_not_found" {
		t.Errorf("remove of an unknown subscription: err = %v", err)
	}
}

func ptr(s string) *string { return &s }

func TestSubscriptionsAreRefreshedReplacedRenamedAndNeverShownAsTheyAre(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	keys := validKeys(t)
	save := func(req PushSaveRequest) (PushInfo, bool) {
		t.Helper()
		info, created, err := e.svc.Notify.SavePush(ctx, req)
		if err != nil {
			t.Fatalf("save %+v: %v", req, err)
		}
		return info, created
	}
	info, created := save(PushSaveRequest{Endpoint: appleEP, Keys: keys, Name: "Safari · iOS", Client: "iPhone · 添加到主屏幕"})
	if !created || len(info.Subscriptions) != 1 {
		t.Fatalf("first subscription: created %v, list %+v", created, info.Subscriptions)
	}
	a := info.Subscriptions[0]
	if a.EndpointHint != "web.push.apple.com/…8765" || a.Client != "iPhone · 添加到主屏幕" || a.LastOkAt != 0 || a.LastError != "" || a.CreatedAt != at(12, 0).UnixMilli() {
		t.Errorf("as listed: %+v", a)
	}
	raw, _ := json.Marshal(info)
	for _, secret := range []string{appleEP, "QH4hGTestWaaUJT2Q6xt", keys.P256dh, keys.Auth} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the list carries the subscription's %q", secret)
		}
	}

	// The same endpoint again is a refresh: the same row with a new name.
	e.advance(time.Minute)
	info, created = save(PushSaveRequest{Endpoint: appleEP, Keys: validKeys(t), Name: "My iPhone", Client: "iPhone · 添加到主屏幕"})
	if created || info.Subscriptions[0].ID != a.ID || info.Subscriptions[0].Name != "My iPhone" || info.Subscriptions[0].CreatedAt != a.CreatedAt {
		t.Fatalf("refresh: created %v, list %+v", created, info.Subscriptions)
	}

	// The same device with a new subscription (pushsubscriptionchange) is
	// still the same row: it moves to the new endpoint and keeps its name.
	info, created = save(PushSaveRequest{Endpoint: fcmEP, Keys: validKeys(t), Name: "Chrome · macOS", ReplaceEndpoint: appleEP, UserAgent: "Mozilla/5.0 (New)"})
	if created || len(info.Subscriptions) != 1 || info.Subscriptions[0].ID != a.ID || info.Subscriptions[0].Name != "My iPhone" ||
		info.Subscriptions[0].EndpointHint != "fcm.googleapis.com/…mnop" || info.Subscriptions[0].UserAgent != "Mozilla/5.0 (New)" || info.Subscriptions[0].Client != a.Client {
		t.Fatalf("pushsubscriptionchange: created %v, list %+v", created, info.Subscriptions)
	}
	if raw, _ := json.Marshal(info); strings.Contains(string(raw), fcmEP) || strings.Contains(string(raw), "e3MDsXYZ") {
		t.Errorf("the list carries the new endpoint: %s", raw)
	}
	id := info.Subscriptions[0].ID

	// A rename changes the name and nothing else.
	info, created = save(PushSaveRequest{ID: id, Name: "  客厅 iPad  "})
	if created || info.Subscriptions[0].Name != "客厅 iPad" || info.Subscriptions[0].ID != id || info.Subscriptions[0].CreatedAt != a.CreatedAt {
		t.Fatalf("rename: created %v, list %+v", created, info.Subscriptions)
	}
	if _, _, err := e.svc.Notify.SavePush(ctx, PushSaveRequest{ID: id, Name: "   "}); code(err) != "invalid_argument" {
		t.Errorf("blank name: err = %v", err)
	}

	if err := e.svc.Notify.RemovePush(ctx, id); err != nil {
		t.Fatal(err)
	}
	// An empty list, not null.
	if raw, _ := json.Marshal(mustInfo(t, e)); !strings.Contains(string(raw), `"subscriptions":[]`) {
		t.Errorf("after removing the last one: %s", raw)
	}
}

func mustInfo(t *testing.T, e *pushEnv) PushInfo {
	t.Helper()
	info, err := e.svc.Notify.PushInfo(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func TestPushProxyIsSetShownMaskedAndCleared(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	if info := mustInfo(t, e); info.Proxy.Configured || info.Proxy.Masked != "" {
		t.Errorf("no proxy at first: %+v", info.Proxy)
	}
	for _, tc := range []struct{ raw, shown string }{
		{"http://user:s3cret@192.168.1.2:7890", "http://***@192.168.1.2:7890"},
		{"socks5://127.0.0.1:1080", "socks5://127.0.0.1:1080"},
		{"https://proxy.lan", "https://proxy.lan"},
	} {
		info, _, err := e.svc.Notify.SavePush(ctx, PushSaveRequest{Proxy: ptr(tc.raw)})
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if !info.Proxy.Configured || info.Proxy.Masked != tc.shown {
			t.Errorf("%s: shown as %+v, want %q", tc.raw, info.Proxy, tc.shown)
		}
		if raw, _ := json.Marshal(info); strings.Contains(string(raw), "s3cret") || strings.Contains(string(raw), "user:") {
			t.Errorf("%s: the API shows the proxy's credentials: %s", tc.raw, raw)
		}
	}
	info, _, err := e.svc.Notify.SavePush(ctx, PushSaveRequest{Proxy: ptr("")})
	if err != nil || info.Proxy.Configured || info.Proxy.Masked != "" {
		t.Fatalf("clear: %+v err = %v", info.Proxy, err)
	}
}

func TestPushHelpers(t *testing.T) {
	for _, tc := range []struct{ endpoint, want string }{
		{"https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765", "web.push.apple.com/…8765"},
		{"https://fcm.googleapis.com/fcm/send/abc:APA91bH", "fcm.googleapis.com/…91bH"},
		{"https://updates.push.services.mozilla.com/wpush/v2/", "updates.push.services.mozilla.com/…h/v2"},
		{"not a url", "…/… url"},
	} {
		if got := endpointHint(tc.endpoint); got != tc.want {
			t.Errorf("endpointHint(%q) = %q, want %q", tc.endpoint, got, tc.want)
		}
	}
	for _, tc := range []struct{ masked, raw string }{
		{"http://***@h:1", "http://u:p@h:1"},
		{"http://***@h:1", "http://u@h:1"},
		{"socks5://h:1080", "socks5://h:1080"},
		{"***", "nonsense"},
	} {
		if got := maskProxy(tc.raw); got != tc.masked {
			t.Errorf("maskProxy(%q) = %q, want %q", tc.raw, got, tc.masked)
		}
	}
	for _, tc := range []struct {
		raw string
		ok  bool
	}{
		{"http://127.0.0.1:7890", true}, {"http://127.0.0.1:7890/", true}, {"https://u:p@proxy.lan:3128", true}, {"socks5://127.0.0.1:1080", true},
		{"", false}, {"127.0.0.1:7890", false}, {"ftp://h:1", false}, {"http://h:1?x=1", false}, {"http://h:1/#f", false}, {"http://h:1/path", false}, {"http://", false},
	} {
		if got := validPushProxy(tc.raw); got != tc.ok {
			t.Errorf("validPushProxy(%q) = %v, want %v", tc.raw, got, tc.ok)
		}
	}
	// 30 seconds, doubling, and no later than 15 minutes.
	for n, want := range map[int]time.Duration{0: 30 * time.Second, 1: 30 * time.Second, 2: 60 * time.Second, 3: 120 * time.Second, 5: 480 * time.Second, 6: 15 * time.Minute, 40: 15 * time.Minute, 200: 15 * time.Minute} {
		if got := backoff(n); got != want {
			t.Errorf("backoff(%d) = %v, want %v", n, got, want)
		}
	}
	for level, want := range map[string]webpush.Urgency{"timeSensitive": webpush.UrgencyHigh, "critical": webpush.UrgencyHigh, "active": webpush.UrgencyNormal, "passive": webpush.UrgencyNormal, "": webpush.UrgencyNormal} {
		if got := urgency(level); got != want {
			t.Errorf("urgency(%q) = %q, want %q", level, got, want)
		}
	}
	if got := cut("字字字字字字", 3); got != "字字字" || cut("short", 10) != "short" {
		t.Errorf("cut = %q", got)
	}
}

// ---- fan-out ----

func TestSendFansOutToBarkAndEverySubscription(t *testing.T) {
	e := newPushEnv(t, true, nil)
	ctx := context.Background()
	e.subscribe(t, "My iPhone", appleEP)
	e.subscribe(t, "Chrome · macOS", fcmEP)
	res, err := e.svc.Notify.SendForKey(ctx, "testkey", NotifyRequest{Title: "备份完成", Body: "3 分钟", Level: "timeSensitive"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Deliveries) != 3 {
		t.Fatalf("deliveries = %+v", res.Deliveries)
	}
	for i, want := range []string{"iphone", "Chrome · macOS", "My iPhone"} {
		if d := res.Deliveries[i]; d.Device != want || d.Status != "ok" || d.Attempts != 1 {
			t.Errorf("delivery %d = %+v, want %s ok", i, d, want)
		}
	}
	if m := e.fo.last().Msg; m.Title != "备份完成" || m.Level != "timeSensitive" || m.Group != "demo" {
		t.Errorf("Bark message = %+v", m)
	}
	info := mustInfo(t, e)
	for _, ep := range []string{appleEP, fcmEP} {
		pushes := e.fp.to(ep)
		if len(pushes) != 1 {
			t.Fatalf("%s: %d pushes", ep, len(pushes))
		}
		p := pushes[0]
		if p.Msg.ID != res.ID || p.Msg.Title != "备份完成" || p.Msg.Body != "3 分钟" || p.Msg.Level != "timeSensitive" {
			t.Errorf("%s: message = %+v", ep, p.Msg)
		}
		if o := p.Opt; o.VAPIDPublicKey != info.PublicKey || o.VAPIDPrivateKey == "" || o.Subscriber != PushSubject || o.TTL != 86400 || o.Urgency != webpush.UrgencyHigh || o.Proxy != "" {
			t.Errorf("%s: options = %+v", ep, p.Opt)
		}
	}
	// The history has all three, delivered.
	if list := e.listed(t); len(list) != 1 || len(list[0].Deliveries) != 3 || list[0].Deliveries[1].Outlet != "webpush" || list[0].Deliveries[1].Status != "ok" {
		t.Errorf("history = %+v", list)
	}
	// Each subscription shows when it was last reached.
	for _, s := range mustInfo(t, e).Subscriptions {
		if s.LastOkAt != at(12, 0).UnixMilli() || s.LastError != "" {
			t.Errorf("%s after a push: last ok %d, last error %q", s.Name, s.LastOkAt, s.LastError)
		}
	}
}

func TestUrgencyAndTTLOfEveryKindOfNotification(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	e.subscribe(t, "My iPhone", appleEP)
	// Inside quiet hours a critical notification goes out as passive: normal urgency.
	*e.now = at(3, 0)
	if _, err := e.send(t, "at night", "critical"); err != nil {
		t.Fatal(err)
	}
	if p := e.fp.to(appleEP)[0]; p.Msg.Level != "passive" || p.Opt.Urgency != webpush.UrgencyNormal || p.Opt.TTL != 86400 {
		t.Errorf("downgraded notification: level %q, urgency %q, TTL %d", p.Msg.Level, p.Opt.Urgency, p.Opt.TTL)
	}
	// The app's test notification reaches the subscriptions too, whatever the clock says.
	res, err := e.svc.Notify.SendTest(ctx, "demo")
	if err != nil || len(res.Deliveries) != 1 || res.Deliveries[0].Status != "ok" {
		t.Fatalf("send test: %+v %v", res, err)
	}
	if p := e.fp.to(appleEP)[1]; p.Msg.ID != res.ID || p.Msg.Title != "测试通知" || p.Msg.Level != "active" || p.Opt.Urgency != webpush.UrgencyNormal {
		t.Errorf("test notification push = %+v", p)
	}
}

func TestSubscriptionsAloneAreAnOutlet(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	e.subscribe(t, "My iPhone", appleEP)
	if res, err := e.send(t, "only push", "active"); err != nil || len(res.Deliveries) != 1 || res.Deliveries[0].Device != "My iPhone" {
		t.Fatalf("send with only a subscription: %+v %v", res, err)
	}
	if r := recent(t, e); !r.Outlet.Configured || r.Items[0].Delivery != "delivered" {
		t.Errorf("recent: outlet %+v, item %q", r.Outlet, r.Items[0].Delivery)
	}
	// A muted app reaches neither outlet: the notification is recorded and that is all.
	muteApp(t, e.notifyEnv)
	e.fp.forget()
	res, err := e.send(t, "quiet", "active")
	if err != nil || !res.Muted || len(e.fp.sent) != 0 || len(e.fo.sent) != 0 {
		t.Fatalf("muted: muted = %v, pushes = %d, bark = %d, err %v", res.Muted, len(e.fp.sent), len(e.fo.sent), err)
	}
	// Nothing at all records in the bell center with NoOutlet=true (explicit test still fails).
	bare := newPushEnv(t, false, nil)
	if res, err := bare.send(t, "x", "active"); err != nil || !res.NoOutlet || res.Warning == "" {
		t.Errorf("without any outlet: res = %+v, err = %v", res, err)
	}
	// The Bark test push stays about Bark devices.
	if _, err := e.svc.Notify.TestDevices(ctx); code(err) != "no_outlet_configured" {
		t.Errorf("Bark test push without a Bark device: err = %v", err)
	}
}

func recent(t *testing.T, e *pushEnv) RecentNotifications {
	t.Helper()
	r, err := e.svc.Notify.Recent(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSendIsRecordedBeforeAnythingIsDelivered(t *testing.T) {
	ctx := context.Background()
	// look is what an outlet sees in the store while it is being sent to.
	look := func(t *testing.T, st *store.Store, device string) {
		t.Helper()
		list, err := st.ListNotifications(ctx, "", 5)
		if err != nil || len(list) != 1 || list[0].Title != "x" {
			t.Fatalf("at send time the notification is not recorded: %+v %v", list, err)
		}
		for _, d := range list[0].Deliveries {
			if d.Device == device && d.Status != "pending" {
				t.Errorf("at send time the delivery to %s is %s, not pending", device, d.Status)
			}
		}
	}
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(pushed) error { look(t, e.st, "My iPhone"); return nil }
	if _, err := e.send(t, "x", "active"); err != nil {
		t.Fatal(err)
	}

	var b *pushEnv
	b = newPushEnv(t, true, func(d *Deps) {
		spy := &spyOutlet{}
		spy.onSend = func() error { look(t, b.st, "iphone"); return nil }
		d.Outlet = spy
	})
	if _, err := b.send(t, "x", "active"); err != nil {
		t.Fatal(err)
	}
}

func TestEveryOutletRefusingIsRecordedAsFailed(t *testing.T) {
	e := newPushEnv(t, true, nil)
	e.subscribe(t, "My iPhone", appleEP)
	e.fo.fail = map[string]error{"iphone": errors.New("bark server answered HTTP 400: bad key")}
	e.fp.hook = func(pushed) error { return outlet.PushRefused(400, 0, "BadDeviceToken") }
	_, err := e.send(t, "x", "active")
	if code(err) != "delivery_failed" || !strings.Contains(err.Error(), "iphone: bark server answered HTTP 400") || !strings.Contains(err.Error(), "My iPhone: push service answered HTTP 400") {
		t.Fatalf("err = %v", err)
	}
	list := e.listed(t)
	if len(list) != 1 || len(list[0].Deliveries) != 2 || list[0].Deliveries[0].Status != "failed" || list[0].Deliveries[1].Status != "failed" || list[0].Deliveries[1].Attempts != 1 {
		t.Errorf("the failed attempt is not in the history as it happened: %+v", list)
	}
	if subs := e.subscriptions(t); subs[0].LastError != "push service answered HTTP 400: BadDeviceToken" || subs[0].LastOkAt != 0 {
		t.Errorf("subscription after a 400: %+v", subs[0])
	}
	if r := recent(t, e); r.Items[0].Delivery != "failed" || r.Outlet.LastFailure == nil {
		t.Errorf("recent = %+v", r)
	}
}

// ---- the retry queue ----

func TestAPushNotAcceptedNowIsPendingAndTriedAgainLater(t *testing.T) {
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(503, 0, "") }
	res, err := e.send(t, "down", "active")
	if err != nil {
		t.Fatalf("a push service that is down is not the notification's failure: %v", err)
	}
	if len(res.Deliveries) != 1 || res.Deliveries[0].Status != "pending" || res.Deliveries[0].Attempts != 1 || !strings.Contains(res.Deliveries[0].Error, "HTTP 503") {
		t.Fatalf("deliveries = %+v", res.Deliveries)
	}
	if got := e.item(t).Delivery; got != "pending" {
		t.Errorf("a waiting push shows as %q", got)
	}
	if subs := e.subscriptions(t); subs[0].LastError == "" || subs[0].LastOkAt != 0 {
		t.Errorf("subscription while waiting: %+v", subs[0])
	}

	// Not its turn yet.
	if ended, pushes := e.retry(t); ended != 0 || pushes != 0 {
		t.Fatalf("right away: ended %d, pushes %d", ended, pushes)
	}
	e.fp.hook = nil
	e.advance(29 * time.Second)
	if ended, pushes := e.retry(t); ended != 0 || pushes != 0 {
		t.Fatalf("at 29s: ended %d, pushes %d", ended, pushes)
	}
	// Its turn: one more attempt, with what is left of the day as TTL.
	e.advance(time.Second)
	if ended, pushes := e.retry(t); ended != 1 || pushes != 1 {
		t.Fatalf("at 30s: ended %d, pushes %d", ended, pushes)
	}
	if p := e.fp.sent[0]; p.Msg.Title != "down" || p.Opt.TTL != 86400-30 || p.Opt.Urgency != webpush.UrgencyNormal {
		t.Errorf("the replayed push = %+v", p)
	}
	if got := e.item(t).Delivery; got != "delivered" {
		t.Errorf("after the replay: %q", got)
	}
	if subs := e.subscriptions(t); subs[0].LastError != "" || subs[0].LastOkAt != at(12, 0).Add(30*time.Second).UnixMilli() {
		t.Errorf("subscription after the replay: %+v", subs[0])
	}
}

func TestRetryWaitsLongerEveryTimeAndGivesUpAfterADay(t *testing.T) {
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(500, 0, "") }
	if _, err := e.send(t, "down", "active"); err != nil {
		t.Fatal(err)
	}
	delays := []time.Duration{30 * time.Second, 60 * time.Second, 120 * time.Second, 240 * time.Second, 480 * time.Second, 15 * time.Minute, 15 * time.Minute}
	for i, wait := range delays {
		e.advance(wait - time.Second)
		if ended, pushes := e.retry(t); ended != 0 || pushes != 0 {
			t.Fatalf("attempt %d: a second too early it was tried (pushes %d, ended %d)", i+2, pushes, ended)
		}
		e.advance(time.Second)
		if ended, pushes := e.retry(t); ended != 0 || pushes != 1 {
			t.Fatalf("attempt %d: pushes %d, ended %d (a push that is still not accepted has not ended)", i+2, pushes, ended)
		}
	}
	// A day after it was made (the retries above took 45½ minutes), the
	// notification is no news any more.
	e.advance(23*time.Hour + 15*time.Minute)
	if ended, pushes := e.retry(t); ended != 1 || pushes != 0 {
		t.Fatalf("after 24h: pushes %d, ended %d", pushes, ended)
	}
	if r := recent(t, e); r.Items[0].Delivery != "failed" || r.Outlet.LastFailure == nil || !strings.Contains(r.Outlet.LastFailure.Error, "24 hours") {
		t.Errorf("after 24h: item %q, failure %+v", r.Items[0].Delivery, r.Outlet.LastFailure)
	}
	if list := e.listed(t); list[0].Deliveries[0].Status != "failed" || !strings.Contains(list[0].Deliveries[0].Error, "24 hours") {
		t.Errorf("history = %+v", list)
	}
	e.advance(time.Hour)
	if ended, pushes := e.retry(t); ended != 0 || pushes != 0 {
		t.Errorf("a failed delivery is tried no more: pushes %d", pushes)
	}
}

func TestRetryAfterOfA429IsHonoured(t *testing.T) {
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(429, 5*time.Minute, "") }
	if _, err := e.send(t, "burst", "active"); err != nil {
		t.Fatal(err)
	}
	e.fp.hook = nil
	e.advance(4*time.Minute + 59*time.Second)
	if ended, pushes := e.retry(t); ended != 0 || pushes != 0 {
		t.Fatalf("Retry-After of 5 minutes was not kept: pushes %d", pushes)
	}
	e.advance(time.Second)
	if ended, pushes := e.retry(t); ended != 1 || pushes != 1 {
		t.Fatalf("after Retry-After: pushes %d, ended %d", pushes, ended)
	}
}

func TestRetryQueueCarriesOverARestartAndAnInterruptedSend(t *testing.T) {
	ctx := context.Background()
	e := newPushEnv(t, false, nil)
	s := e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(503, 0, "") }
	if _, err := e.send(t, "first", "active"); err != nil {
		t.Fatal(err)
	}
	// A process that stopped between recording and delivering leaves a row with no next turn.
	if _, err := e.st.InsertNotification(ctx, Notification{Title: "interrupted", RequestedLevel: "critical", Level: "critical", Ingress: "api", CreatedAt: e.now.Unix(),
		Deliveries: []Delivery{{Outlet: "webpush", Device: s.Name, Status: "pending", SubscriptionID: s.ID}}}); err != nil {
		t.Fatal(err)
	}
	// The next process, on the same store.
	next := &fakePusher{}
	restarted := New(Deps{Store: e.st, Push: next, Now: func() time.Time { return *e.now }})
	retry := func(wantEnded, wantPushes int, when string) {
		t.Helper()
		next.forget()
		ended, err := restarted.Notify.RetryDue(ctx)
		if err != nil || ended != wantEnded || len(next.sent) != wantPushes {
			t.Fatalf("%s: ended %d, pushes %d, err %v; want %d and %d", when, ended, len(next.sent), err, wantEnded, wantPushes)
		}
	}
	// A minute in, the interrupted row is left alone: its sender may still be at work. The other one has its turn.
	e.advance(time.Minute)
	retry(1, 1, "at 1 minute")
	if next.sent[0].Msg.Title != "first" {
		t.Errorf("replayed %q at 1 minute", next.sent[0].Msg.Title)
	}
	// Two and a half minutes in, the interrupted one is taken as abandoned.
	e.advance(90 * time.Second)
	retry(1, 1, "at 2.5 minutes")
	if p := next.sent[0]; p.Msg.Title != "interrupted" || p.Msg.Level != "critical" || p.Opt.Urgency != webpush.UrgencyHigh || p.Opt.TTL != 86400-150 {
		t.Errorf("the interrupted push = %+v", p)
	}
	if r, err := restarted.Notify.Recent(ctx, 10); err != nil || len(r.Items) != 2 || r.Items[0].Delivery != "delivered" || r.Items[1].Delivery != "delivered" {
		t.Errorf("after the replay: %+v %v", r.Items, err)
	}
}

func TestAGoneSubscriptionIsRemovedNotCountedAsAFailure(t *testing.T) {
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "gone phone", appleEP)
	e.subscribe(t, "still here", fcmEP)
	e.fp.hook = func(p pushed) error {
		if p.Sub.Endpoint == appleEP {
			return outlet.PushRefused(410, 0, "Unregistered")
		}
		return nil
	}
	res, err := e.send(t, "x", "active")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]DeliveryResult{}
	for _, d := range res.Deliveries {
		byName[d.Device] = d
	}
	if len(byName) != 2 || byName["gone phone"].Status != "failed" || !strings.Contains(byName["gone phone"].Error, "HTTP 410") || byName["still here"].Status != "ok" {
		t.Errorf("deliveries = %+v", res.Deliveries)
	}
	if subs := e.subscriptions(t); len(subs) != 1 || subs[0].Name != "still here" {
		t.Errorf("subscriptions after a 410: %+v", subs)
	}
	// The delivery that found out is gone with it: the history shows what really happened.
	if list := e.listed(t); len(list) != 1 || len(list[0].Deliveries) != 1 || list[0].Deliveries[0].Device != "still here" {
		t.Errorf("history = %+v", list)
	}
	if r := recent(t, e); r.Items[0].Delivery != "delivered" || r.Outlet.LastFailure != nil {
		t.Errorf("an unsubscribed device is no outlet failure: %+v", r)
	}

	// When it was the only one, the notification went nowhere, which is no outage either.
	e.fp.hook = func(pushed) error { return outlet.PushRefused(404, 0, "") }
	if _, err := e.send(t, "last", "active"); code(err) != "delivery_failed" {
		t.Errorf("err = %v", err)
	}
	if subs := e.subscriptions(t); len(subs) != 0 {
		t.Errorf("subscriptions: %+v", subs)
	}
	if r := recent(t, e); r.Items[0].Delivery != "none" || r.Outlet.Configured || r.Outlet.LastFailure != nil {
		t.Errorf("recent: item %q, outlet %+v", r.Items[0].Delivery, r.Outlet)
	}
}

func TestRemovingASubscriptionEndsItsWaitingDeliveries(t *testing.T) {
	ctx := context.Background()
	e := newPushEnv(t, false, nil)
	s := e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(503, 0, "") }
	if _, err := e.send(t, "x", "active"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Notify.RemovePush(ctx, s.ID); err != nil {
		t.Fatal(err)
	}
	if list := e.listed(t); len(list[0].Deliveries) != 0 {
		t.Errorf("the delivery still waiting for a removed subscription was kept: %+v", list[0])
	}
	// A row left dangling (removed by another process meanwhile) is dropped by the queue.
	if _, err := e.st.InsertNotification(ctx, Notification{Title: "dangling", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: e.now.Unix(),
		Deliveries: []Delivery{{Outlet: "webpush", Device: "x", Status: "pending", SubscriptionID: s.ID}}}); err != nil {
		t.Fatal(err)
	}
	e.advance(time.Hour)
	if ended, pushes := e.retry(t); ended != 1 || pushes != 0 {
		t.Fatalf("ended %d, pushes %d", ended, pushes)
	}
	if list := e.listed(t); len(list[0].Deliveries) != 0 {
		t.Errorf("history = %+v", list)
	}
}

func TestABarkDeliveryLeftPendingIsFailedOnceItsSenderIsGone(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx := context.Background()
	now := e.now.Unix()
	for _, n := range []Notification{
		{Title: "old", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: now - 601, Deliveries: []Delivery{{Outlet: "bark", Device: "iphone", Status: "pending"}}},
		{Title: "fresh", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: now - 60, Deliveries: []Delivery{{Outlet: "bark", Device: "iphone", Status: "pending"}}},
	} {
		if _, err := e.st.InsertNotification(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if ended, pushes := e.retry(t); ended != 1 || pushes != 0 {
		t.Fatalf("ended %d, pushes %d", ended, pushes)
	}
	list := e.listed(t) // newest first: fresh, old
	if list[1].Deliveries[0].Status != "failed" || !strings.Contains(list[1].Deliveries[0].Error, "stopped before recording") {
		t.Errorf("the stale Bark delivery = %+v", list[1].Deliveries[0])
	}
	if list[0].Deliveries[0].Status != "pending" {
		t.Errorf("a fresh Bark delivery was touched: %+v", list[0].Deliveries[0])
	}
}

func TestPushBudgetQueuesWhatItCannotReachInTime(t *testing.T) {
	e := newPushEnv(t, false, func(d *Deps) { d.PushBudget = 40 * time.Millisecond })
	// Subscriptions are pushed newest first: the slow one has to come first.
	e.subscribe(t, "not reached", fcmEP)
	e.subscribe(t, "slow", appleEP)
	e.fp.hook = func(p pushed) error {
		if p.Sub.Endpoint == appleEP {
			<-p.ctx.Done() // the push service does not answer
			return p.ctx.Err()
		}
		return nil
	}
	res, err := e.send(t, "x", "active")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]DeliveryResult{}
	for _, d := range res.Deliveries {
		byName[d.Device] = d
	}
	if d := byName["slow"]; len(byName) != 2 || d.Status != "pending" || d.Attempts != 1 || !strings.Contains(d.Error, "deadline exceeded") {
		t.Errorf("the one that could not be reached in time = %+v (of %+v)", d, res.Deliveries)
	}
	if d := byName["not reached"]; d.Status != "pending" || d.Attempts != 0 || !strings.Contains(d.Error, "queued") {
		t.Errorf("the one past the budget = %+v", d)
	}
	if n := len(e.fp.to(fcmEP)); n != 0 {
		t.Errorf("past the budget %d pushes were still made", n)
	}
	e.fp.hook = nil
	e.advance(30 * time.Second)
	if ended, pushes := e.retry(t); ended != 2 || pushes != 2 {
		t.Fatalf("the queue: ended %d, pushes %d", ended, pushes)
	}
	if got := e.item(t).Delivery; got != "delivered" {
		t.Errorf("after the queue: %q", got)
	}
}

func TestAPushOutlivesTheSendersConnection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "My iPhone", appleEP)
	e.fp.hook = func(p pushed) error {
		cancel() // the app that sent the notification hangs up mid-push
		if err := p.ctx.Err(); err != nil {
			t.Errorf("the push was cut off with the sender's connection: %v", err)
		}
		return nil
	}
	res, err := e.svc.Notify.SendForKey(ctx, "testkey", NotifyRequest{Title: "x"})
	if err != nil || len(res.Deliveries) != 1 || res.Deliveries[0].Status != "ok" {
		t.Fatalf("send: %+v %v", res, err)
	}
	if list := e.listed(t); list[0].Deliveries[0].Status != "ok" {
		t.Errorf("the result was not written back: %+v", list[0].Deliveries)
	}
}

func TestDigestFansOutToSubscriptionsAndWaitsForNone(t *testing.T) {
	ctx := context.Background()
	e := newPushEnv(t, false, nil)
	e.subscribe(t, "My iPhone", appleEP)
	*e.now = at(2, 0)
	if _, err := e.send(t, "critical", "critical"); err != nil {
		t.Fatal(err)
	}
	*e.now = at(8, 0)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(400, 0, "BadDeviceToken") }
	if sent, err := e.svc.Notify.RunDigest(ctx); sent || code(err) != "delivery_failed" {
		t.Fatalf("digest nobody takes: sent %v err %v", sent, err)
	}
	if list := e.listed(t); len(list) != 1 {
		t.Fatalf("an undelivered summary was left in the history: %+v", list)
	}
	e.fp.hook = nil
	if sent, err := e.svc.Notify.RunDigest(ctx); !sent || err != nil {
		t.Fatalf("digest: sent %v err %v", sent, err)
	}
	if p := e.fp.sent[len(e.fp.sent)-1]; !strings.Contains(p.Msg.Title, "静默期间有 1 条通知") || p.Msg.ID == 0 || p.Opt.Urgency != webpush.UrgencyNormal {
		t.Errorf("digest push = %+v", p)
	}
	if pending, _ := e.st.PendingDigest(ctx); len(pending) != 0 {
		t.Errorf("the silenced notifications still wait for a summary: %+v", pending)
	}

	// A push still waiting counts as taken: one summary, not one per tick.
	*e.now = at(2, 0)
	if _, err := e.send(t, "again", "critical"); err != nil {
		t.Fatal(err)
	}
	*e.now = at(8, 0)
	e.fp.hook = func(pushed) error { return outlet.PushRefused(503, 0, "") }
	if sent, err := e.svc.Notify.RunDigest(ctx); !sent || err != nil {
		t.Fatalf("digest with a push waiting: sent %v err %v", sent, err)
	}
	e.fp.hook = nil
	if sent, _ := e.svc.Notify.RunDigest(ctx); sent {
		t.Error("a second summary was made while the first is on its way")
	}
}

// ---- test pushes ----

func TestTestPushGoesToOneSubscriptionOrToAll(t *testing.T) {
	ctx := context.Background()
	e := newPushEnv(t, false, nil)
	if _, err := e.svc.Notify.TestPush(ctx, ""); code(err) != "no_outlet_configured" {
		t.Errorf("no subscription: err = %v", err)
	}
	a := e.subscribe(t, "My iPhone", appleEP)
	e.subscribe(t, "Chrome · macOS", fcmEP)
	res, err := e.svc.Notify.TestPush(ctx, "")
	if err != nil || len(res) != 2 || res[0].Status != "ok" || res[0].Device != "Chrome · macOS" || res[1].Device != "My iPhone" {
		t.Fatalf("test push to all: %+v %v", res, err)
	}
	for _, p := range e.fp.sent {
		if p.Msg.Title != "Hearth 测试通知" || p.Msg.ID != 0 || p.Opt.TTL != 86400 {
			t.Errorf("test push = %+v", p.Msg)
		}
	}
	// A test push is not a notification.
	if list := e.listed(t); len(list) != 0 {
		t.Errorf("test pushes in the history: %+v", list)
	}
	if subs := e.subscriptions(t); subs[1].ID != a.ID || subs[1].LastOkAt != at(12, 0).UnixMilli() {
		t.Errorf("after the test push: %+v", subs)
	}
	e.fp.forget()
	res, err = e.svc.Notify.TestPush(ctx, a.ID)
	if err != nil || len(res) != 1 || len(e.fp.sent) != 1 || e.fp.sent[0].Sub.Endpoint != appleEP {
		t.Fatalf("test push to one: %+v %v pushes %+v", res, err, e.fp.sent)
	}
	if _, err := e.svc.Notify.TestPush(ctx, "sub_nope"); code(err) != "subscription_not_found" {
		t.Errorf("unknown subscription: err = %v", err)
	}
	// What fails is reported and kept on the subscription; nothing is queued.
	e.fp.hook = func(pushed) error { return outlet.PushRefused(503, 0, "") }
	if res, err = e.svc.Notify.TestPush(ctx, a.ID); err != nil || res[0].Status != "failed" || res[0].Attempts != 1 {
		t.Errorf("failed test push: %+v %v", res, err)
	}
	if subs := e.subscriptions(t); subs[1].LastError == "" {
		t.Errorf("subscription after a failed test push: %+v", subs[1])
	}
	e.fp.hook = nil
	e.advance(time.Hour)
	if ended, pushes := e.retry(t); ended != 0 || pushes != 0 {
		t.Errorf("a test push was queued: ended %d, pushes %d", ended, pushes)
	}
	// A gone one is removed.
	e.fp.hook = func(pushed) error { return outlet.PushRefused(410, 0, "") }
	if _, err = e.svc.Notify.TestPush(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if subs := e.subscriptions(t); len(subs) != 1 {
		t.Errorf("subscriptions: %+v", subs)
	}
}

func TestTheRetryLoopAnnouncesWhatItEnds(t *testing.T) {
	e := newPushEnv(t, false, nil)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	s := e.subscribe(t, "My iPhone", appleEP)
	// Due now: recorded three minutes ago without a next turn.
	id, err := e.st.InsertNotification(ctx, Notification{Title: "waiting", RequestedLevel: "active", Level: "active", Ingress: "api", CreatedAt: e.now.Unix() - 180,
		Deliveries: []Delivery{{Outlet: "webpush", Device: s.Name, Status: "pending", SubscriptionID: s.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	bus := NewEventBus()
	events := bus.Subscribe(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = NewPushRetry(e.svc.Notify, 5*time.Millisecond).Run(ctx, bus)
	}()
	var got *Event
	deadline := time.After(3 * time.Second)
	for got == nil {
		select {
		case ev := <-events:
			if ev.Type == EventNotificationsChanged {
				got = &ev
			}
		case <-deadline:
			t.Fatal("nothing was announced within 3s")
		}
	}
	if d, ok := got.Data.(NotificationsChangedData); !ok || d.LatestID != id || d.Unread != 1 {
		t.Errorf("event = %+v", got.Data)
	}
	// Turn after turn with nothing to do: silence.
	e.advance(time.Hour)
	select {
	case ev := <-events:
		t.Errorf("an idle turn announced %+v", ev)
	case <-time.After(60 * time.Millisecond):
	}
	stop()
	<-done
}
