package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
)

type sentMsg struct {
	Device string
	Msg    outlet.Message
}

// fakeOutlet records every send; fail[device] makes that device error.
type fakeOutlet struct {
	mu    sync.Mutex
	sent  []sentMsg
	calls map[string]int
	fail  map[string]error
}

func (f *fakeOutlet) Send(_ context.Context, d outlet.Device, m outlet.Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[d.Name]++
	if err := f.fail[d.Name]; err != nil {
		return err
	}
	f.sent = append(f.sent, sentMsg{d.Name, m})
	return nil
}

func (f *fakeOutlet) last() sentMsg { return f.sent[len(f.sent)-1] }

// tries is how many times the outlet was asked to send to device.
func (f *fakeOutlet) tries(device string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[device]
}

// env is a service set with a controllable clock, a fake outlet and one
// published app ("demo") whose notify key is "testkey".
type env struct {
	svc *Services
	fo  *fakeOutlet
	now *time.Time
}

func at(h, m int) time.Time { return time.Date(2026, 11, 9, h, m, 0, 0, time.Local) }

func newEnv(t *testing.T, withDevice bool) *env {
	t.Helper()
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &env{fo: &fakeOutlet{}}
	clock := at(12, 0)
	e.now = &clock
	e.svc = New(Deps{
		Store: st, Outlet: e.fo, Tailnet: newFakeTailnet(existing),
		Prober:     fakeProber{5199: netprobe.Loopback},
		RetryDelay: time.Nanosecond,
		Now:        func() time.Time { return *e.now },
		NewKey:     func() string { return "testkey" },
	})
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

func TestSendAppliesDefaults(t *testing.T) {
	e := newEnv(t, true)
	res, err := e.svc.Notify.SendForKey(context.Background(), "testkey", NotifyRequest{Title: "hi", Body: "there"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Level != "active" || res.DNDApplied || res.AppID != "demo" || len(res.Deliveries) != 1 || res.Deliveries[0].Status != "ok" {
		t.Fatalf("res = %+v", res)
	}
	m := e.fo.last().Msg
	if m.URL != "https://box.tail1.ts.net:5199/" || m.Group != "demo" || m.Level != "active" {
		t.Fatalf("outlet msg = %+v (url should default to the app's tailnet address, group to the app id)", m)
	}
	if e.fo.last().Device != "iphone" {
		t.Fatalf("device = %s", e.fo.last().Device)
	}
}

func TestExplicitURLGroupAndTitleFallback(t *testing.T) {
	e := newEnv(t, true)
	if _, err := e.svc.Notify.SendForApp(context.Background(), "demo", NotifyRequest{Body: "only body", URL: "https://x/", Group: "g", Level: "TimeSensitive"}); err != nil {
		t.Fatal(err)
	}
	m := e.fo.last().Msg
	if m.Title != "Demo" || m.URL != "https://x/" || m.Group != "g" || m.Level != "timeSensitive" {
		t.Fatalf("msg = %+v", m)
	}
}

func TestValidation(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	long := strings.Repeat("字", 257)
	cases := []struct {
		req  NotifyRequest
		want string
	}{
		{NotifyRequest{}, "invalid_argument"},
		{NotifyRequest{Title: "x", Level: "loud"}, "invalid_argument"},
		{NotifyRequest{Title: long}, "invalid_argument"},
		{NotifyRequest{Title: "x", Body: strings.Repeat("a", 3001)}, "invalid_argument"},
	}
	for _, tc := range cases {
		if _, err := e.svc.Notify.SendForApp(ctx, "demo", tc.req); code(err) != tc.want {
			t.Errorf("%+v: err = %v, want %s", tc.req, err, tc.want)
		}
	}
	if len(e.fo.sent) != 0 {
		t.Fatal("rejected requests must not reach the outlet")
	}
}

func TestAuthAndMissingOutlet(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	if _, err := e.svc.Notify.SendForKey(ctx, "wrong", NotifyRequest{Title: "x"}); code(err) != "unauthorized" {
		t.Fatalf("wrong key err = %v", err)
	}
	if _, err := e.svc.Notify.SendForKey(ctx, "", NotifyRequest{Title: "x"}); code(err) != "unauthorized" {
		t.Fatalf("empty key err = %v", err)
	}
	if _, err := e.svc.Notify.SendForApp(ctx, "ghost", NotifyRequest{Title: "x"}); code(err) != "not_found" {
		t.Fatalf("unknown app err = %v", err)
	}
	if res, err := e.svc.Notify.SendForKey(ctx, "testkey", NotifyRequest{Title: "x"}); err != nil || !res.NoOutlet || res.Warning == "" {
		t.Fatalf("no device res = %+v, err = %v", res, err)
	}
	if _, err := e.svc.Notify.TestDevices(ctx); code(err) != "no_outlet_configured" {
		t.Fatalf("TestDevices without device err = %v", err)
	}
	// after unpublish the key stops working
	if _, err := e.svc.Notify.AddDevice(ctx, "iphone", "DEVICEKEY123456", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Apps.Unpublish(ctx, "demo", false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Notify.SendForKey(ctx, "testkey", NotifyRequest{Title: "x"}); code(err) != "unauthorized" {
		t.Fatalf("key of an unpublished app err = %v", err)
	}
}

func TestQuietHoursWindow(t *testing.T) {
	cases := []struct {
		h, m  int
		quiet bool
	}{
		{0, 29, false}, {0, 30, true}, {3, 0, true}, {7, 29, true}, {7, 30, false}, {12, 0, false}, {23, 59, false},
	}
	for _, tc := range cases {
		e := newEnv(t, true)
		*e.now = at(tc.h, tc.m)
		res, err := e.svc.Notify.SendForApp(context.Background(), "demo", NotifyRequest{Title: "x", Level: "critical"})
		if err != nil {
			t.Fatal(err)
		}
		if res.DNDApplied != tc.quiet {
			t.Errorf("%02d:%02d: dnd_applied = %v, want %v", tc.h, tc.m, res.DNDApplied, tc.quiet)
		}
		wantLevel := "critical"
		if tc.quiet {
			wantLevel = "passive"
		}
		if res.Level != wantLevel || e.fo.last().Msg.Level != wantLevel || res.RequestedLevel != "critical" {
			t.Errorf("%02d:%02d: level = %s (outlet %s) requested %s, want %s", tc.h, tc.m, res.Level, e.fo.last().Msg.Level, res.RequestedLevel, wantLevel)
		}
	}
}

func TestQuietHoursPassiveStaysUnflaggedAndWrapsMidnight(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	*e.now = at(3, 0)
	res, _ := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x", Level: "passive"})
	if res.DNDApplied {
		t.Fatal("a notification that was already passive was not downgraded")
	}
	if _, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: []DNDWindow{{Start: "22:00", End: "06:00"}}}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		h, m  int
		quiet bool
	}{{21, 59, false}, {22, 0, true}, {23, 30, true}, {0, 10, true}, {5, 59, true}, {6, 0, false}} {
		*e.now = at(tc.h, tc.m)
		res, _ := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"})
		if res.DNDApplied != tc.quiet {
			t.Errorf("%02d:%02d: dnd_applied = %v, want %v", tc.h, tc.m, res.DNDApplied, tc.quiet)
		}
	}
}

func TestDNDSettings(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	d, err := e.svc.Notify.GetDND(ctx)
	if err != nil || !reflect.DeepEqual(d, DND{Enabled: true, Windows: []DNDWindow{{Start: "00:30", End: "07:30"}}}) {
		t.Fatalf("default = %+v err=%v", d, err)
	}
	if _, err := e.svc.Notify.SetDND(ctx, DND{Enabled: true, Windows: []DNDWindow{{Start: "25:00", End: "07:30"}}}); code(err) != "invalid_argument" {
		t.Fatalf("bad time err = %v", err)
	}
	if _, err := e.svc.Notify.SetDND(ctx, DND{Enabled: false, Windows: []DNDWindow{{Start: "01:00", End: "02:00"}}}); err != nil {
		t.Fatal(err)
	}
	*e.now = at(1, 30)
	res, _ := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x", Level: "critical"})
	if res.DNDApplied || res.Level != "critical" {
		t.Fatalf("disabled quiet hours must not downgrade: %+v", res)
	}
}

func TestDigestSentOnceAfterWindow(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	*e.now = at(2, 0)
	for _, lvl := range []string{"critical", "active", "passive"} {
		if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "n-" + lvl, Level: lvl}); err != nil {
			t.Fatal(err)
		}
	}
	before := len(e.fo.sent)
	if sent, err := e.svc.Notify.RunDigest(ctx); sent || err != nil {
		t.Fatalf("digest inside the window: sent=%v err=%v", sent, err)
	}
	*e.now = at(7, 30)
	sent, err := e.svc.Notify.RunDigest(ctx)
	if err != nil || !sent {
		t.Fatalf("digest after the window: sent=%v err=%v", sent, err)
	}
	if len(e.fo.sent) != before+1 {
		t.Fatalf("outlet got %d messages, want exactly one summary", len(e.fo.sent)-before)
	}
	m := e.fo.last().Msg
	if !strings.Contains(m.Title, "2") || !strings.Contains(m.Body, "Demo ×2") || m.Level != "active" {
		t.Fatalf("summary = %+v (2 notifications were silenced: critical and active; passive was not)", m)
	}
	if sent, _ := e.svc.Notify.RunDigest(ctx); sent {
		t.Fatal("the summary must be sent only once")
	}
}

func TestDigestRetriesAfterFailureWithoutLosingCount(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	*e.now = at(2, 0)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x", Level: "critical"}); err != nil {
		t.Fatal(err)
	}
	*e.now = at(8, 0)
	e.fo.fail = map[string]error{"iphone": &outlet.SendError{Err: errors.New("down"), Retryable: true}}
	if sent, err := e.svc.Notify.RunDigest(ctx); sent || code(err) != "delivery_failed" {
		t.Fatalf("sent=%v err=%v", sent, err)
	}
	e.fo.fail = nil
	if sent, err := e.svc.Notify.RunDigest(ctx); !sent || err != nil {
		t.Fatalf("retry: sent=%v err=%v", sent, err)
	}
	list, _ := e.svc.Notify.List(ctx, "", 50)
	digests := 0
	for _, n := range list {
		if n.Ingress == "digest" {
			digests++
		}
	}
	if digests != 1 {
		t.Fatalf("%d digest rows recorded, want 1 (failed attempts are not recorded)", digests)
	}
}

func TestRetryOnTransientError(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	e.fo.fail = map[string]error{"iphone": &outlet.SendError{Err: errors.New("timeout"), Retryable: true}}
	_, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"})
	if code(err) != "delivery_failed" {
		t.Fatalf("err = %v", err)
	}
	if e.fo.calls["iphone"] != 2 {
		t.Fatalf("attempts = %d, want 2 for a retryable error", e.fo.calls["iphone"])
	}
	e.fo.calls = nil
	e.fo.fail = map[string]error{"iphone": &outlet.SendError{Err: errors.New("bad key")}}
	_, _ = e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"})
	if e.fo.calls["iphone"] != 1 {
		t.Fatalf("attempts = %d, want 1 for a non-retryable error", e.fo.calls["iphone"])
	}
	// failures are recorded in the history
	list, _ := e.svc.Notify.List(ctx, "demo", 5)
	if len(list) != 2 || list[0].Deliveries[0].Status != "failed" || list[0].Deliveries[0].Error == "" {
		t.Fatalf("history = %+v", list)
	}
}

func TestPartialFailureStillSucceeds(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	if _, err := e.svc.Notify.AddDevice(ctx, "ipad", "IPADKEY1234567", ""); err != nil {
		t.Fatal(err)
	}
	e.fo.fail = map[string]error{"ipad": &outlet.SendError{Err: errors.New("nope")}}
	res, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"})
	if err != nil {
		t.Fatalf("one device accepting is enough: %v", err)
	}
	st := map[string]string{}
	for _, d := range res.Deliveries {
		st[d.Device] = d.Status
	}
	if st["iphone"] != "ok" || st["ipad"] != "failed" {
		t.Fatalf("deliveries = %+v", res.Deliveries)
	}
}

func TestRateLimit(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	for i := 0; i < rateLimit; i++ {
		if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"}); err != nil {
			t.Fatalf("#%d: %v", i, err)
		}
	}
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"}); code(err) != "rate_limited" {
		t.Fatalf("err = %v", err)
	}
	*e.now = e.now.Add(61 * time.Second)
	if _, err := e.svc.Notify.SendForApp(ctx, "demo", NotifyRequest{Title: "x"}); err != nil {
		t.Fatalf("limit should reset after a minute: %v", err)
	}
}

func TestDeviceManagementNeverLeaksKey(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	const key = "SUPERSECRETKEY99"
	di, err := e.svc.Notify.AddDevice(ctx, "iphone", key, "http://192.168.1.2:9193/")
	if err != nil {
		t.Fatal(err)
	}
	if di.KeyHint != "SUPE" || di.Server != "http://192.168.1.2:9193" {
		t.Fatalf("info = %+v", di)
	}
	list, _ := e.svc.Notify.ListDevices(ctx)
	b, _ := json.Marshal(list)
	if strings.Contains(string(b), key) {
		t.Fatalf("device list leaks the key: %s", b)
	}
	for _, bad := range []struct{ name, key, server string }{
		{"Bad Name", key, ""},
		{"ok", "short", ""},
		{"ok", "https://api.day.app/" + key, ""},
		{"ok", key, "ftp://x"},
	} {
		if _, err := e.svc.Notify.AddDevice(ctx, bad.name, bad.key, bad.server); code(err) != "invalid_argument" {
			t.Errorf("%+v: err = %v", bad, err)
		}
	}
	// replacing by name keeps one entry
	if _, err := e.svc.Notify.AddDevice(ctx, "iphone", "ANOTHERKEY12345", ""); err != nil {
		t.Fatal(err)
	}
	if list, _ = e.svc.Notify.ListDevices(ctx); len(list) != 1 || list[0].KeyHint != "ANOT" {
		t.Fatalf("list = %+v", list)
	}
	if err := e.svc.Notify.RemoveDevice(ctx, "nope"); code(err) != "not_found" {
		t.Fatalf("remove unknown err = %v", err)
	}
	if err := e.svc.Notify.RemoveDevice(ctx, "iphone"); err != nil {
		t.Fatal(err)
	}
	if list, _ = e.svc.Notify.ListDevices(ctx); len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestTestDevicesBypassesQuietHoursAndIsNotRecorded(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	*e.now = at(3, 0)
	res, err := e.svc.Notify.TestDevices(ctx)
	if err != nil || len(res) != 1 || res[0].Status != "ok" {
		t.Fatalf("res = %+v err=%v", res, err)
	}
	if e.fo.last().Msg.Level != "active" {
		t.Fatalf("test push level = %s, want active even inside quiet hours", e.fo.last().Msg.Level)
	}
	if list, _ := e.svc.Notify.List(ctx, "", 10); len(list) != 0 {
		t.Fatalf("test pushes must not appear in history: %+v", list)
	}
	e2 := newEnv(t, false)
	if _, err := e2.svc.Notify.TestDevices(ctx); code(err) != "no_outlet_configured" {
		t.Fatalf("err = %v", err)
	}
}

func TestPublishResultCarriesNotifyHint(t *testing.T) {
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := New(Deps{Store: st, Outlet: &fakeOutlet{}, Tailnet: newFakeTailnet(existing),
		Prober: fakeProber{5199: netprobe.Loopback, 5198: netprobe.Loopback}, NotifyBase: "http://127.0.0.1:7791/",
		NewKey: func() string { return "k1" }})
	res, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "d", ID: "d", Port: 5199})
	if err != nil {
		t.Fatal(err)
	}
	h := res.Notify
	if h == nil || h.Endpoint != "http://127.0.0.1:7791/api/notify" || h.BarkBase != "http://127.0.0.1:7791/bark/<notify_key>" ||
		!strings.Contains(h.Example, "Bearer $HEARTH_NOTIFY_KEY") || !strings.Contains(h.Example, "/api/notify") {
		t.Fatalf("hint = %+v", h)
	}
	// 工程红线 6: the full key appears exactly once in whole result.
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), res.NotifyKey); n != 1 {
		t.Fatalf("full key must appear exactly once in the publish result, got %d", n)
	}
	dry, err := svc.Apps.Publish(context.Background(), PublishRequest{Name: "e", ID: "e", Port: 5198, DryRun: true})
	if err != nil || dry.Notify != nil {
		t.Fatalf("a dry run must not hand out a notify hint: %+v err=%v", dry, err)
	}
}

func TestScanBarkValidatesRootsAndStores(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	if _, err := e.svc.Notify.ScanBark(ctx, nil); code(err) != "invalid_argument" {
		t.Fatalf("no roots err = %v", err)
	}
	if _, err := e.svc.Notify.ScanBark(ctx, []string{"/"}); code(err) != "invalid_argument" {
		t.Fatalf("root / err = %v", err)
	}
	if _, err := e.svc.Notify.ScanBark(ctx, []string{filepath.Join(t.TempDir(), "missing")}); code(err) != "scan_failed" {
		t.Fatalf("missing dir err = %v", err)
	}
	dir := t.TempDir()
	const secret = "AbCdEfGhIjKlMnOpQrSt12"
	if err := os.WriteFile(filepath.Join(dir, "send.sh"), []byte("curl https://api.day.app/"+secret+"/hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := e.svc.Notify.ScanBark(ctx, []string{dir})
	if err != nil || len(res.Refs) != 1 || res.Refs[0].Status != "discovered" || res.Refs[0].KeyHint != "AbCd" {
		t.Fatalf("res = %+v err=%v", res, err)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), secret) {
		t.Fatalf("scan result leaks the key: %s", b)
	}
	stored, err := e.svc.Notify.BarkRefs(ctx)
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored = %+v err=%v", stored, err)
	}
	// fix the script, rescan: the finding disappears
	if err := os.WriteFile(filepath.Join(dir, "send.sh"), []byte("hearth notify send --app x --title hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, _ = e.svc.Notify.ScanBark(ctx, []string{dir}); len(res.Refs) != 0 {
		t.Fatalf("rescan = %+v", res)
	}
	if stored, _ = e.svc.Notify.BarkRefs(ctx); len(stored) != 0 {
		t.Fatalf("stored after rescan = %+v", stored)
	}
}
