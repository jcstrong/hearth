package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// pullFixture is a puller over a fresh store, with a clock the test moves by
// hand and one data source that counts what it is asked and answers what the
// test tells it to.
type pullFixture struct {
	t    *testing.T
	svc  *UIService
	st   *store.Store
	p    *WidgetDataPuller
	srv  *httptest.Server
	hits atomic.Int32

	mu      sync.Mutex
	now     time.Time
	reply   func(w http.ResponseWriter) // what the source answers
	gotUA   string
	gotHead http.Header
}

func newPullFixture(t *testing.T) *pullFixture {
	t.Helper()
	f := &pullFixture{t: t, now: time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)}
	f.reply = func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"value":"1"}`) }
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	f.st = st
	f.svc = New(Deps{Store: st, Now: f.clock}).UI
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		f.gotUA, f.gotHead = r.Header.Get("User-Agent"), r.Header.Clone()
		f.mu.Lock()
		reply := f.reply
		f.mu.Unlock()
		reply(w)
	}))
	t.Cleanup(f.srv.Close)
	f.p = NewWidgetDataPuller(f.svc, 0)
	f.p.timeout = 150 * time.Millisecond
	return f
}

func (f *pullFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *pullFixture) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

// answer makes the source answer with a status and a body from now on.
func (f *pullFixture) answer(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reply = func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

// widget declares a template widget on an app of id, with every kind of
// widget beside it that the puller must leave alone.
func (f *pullFixture) widget(id, name, kind, dataURL string, refresh int) {
	f.t.Helper()
	decl := `{"name":"` + name + `","source":"template","sizes":["m"],"refresh":` + strconv.Itoa(refresh) + `,"template":{"kind":"` + kind + `"`
	if dataURL != "" {
		decl += `,"data_url":"` + dataURL + `"`
	}
	decl += `}}`
	err := f.st.InsertApp(bg, store.App{
		ID: id, HostID: "local", Name: "App " + id, Kind: "service", Port: 18080, Owner: "tester", Source: "manual", Status: "active",
		Widgets:   `[{"name":"page","sizes":["s"],"refresh":60},{"name":"frame","source":"embed","sizes":["l"],"refresh":60,"embed":{"url":"http://192.168.1.10:8080/"}},` + decl + `]`,
		CreatedAt: 1, UpdatedAt: 1,
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *pullFixture) check() {
	f.t.Helper()
	if err := f.p.check(bg, nil); err != nil {
		f.t.Fatal(err)
	}
}

func (f *pullFixture) row(name string) store.WidgetDataRow {
	f.t.Helper()
	row, err := f.st.Reads().GetWidgetData(bg, "app", name)
	if err != nil {
		f.t.Fatalf("data of %s: %v", name, err)
	}
	return row
}

// waitHits waits until the source was asked n times.
func (f *pullFixture) waitHits(n int32) {
	f.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for f.hits.Load() < n {
		if time.Now().After(deadline) {
			f.t.Fatalf("the source was asked %d times, want %d", f.hits.Load(), n)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// waitTried waits until the puller has recorded its last try of the widget
// and is no longer fetching it. Being asked is only the start of a fetch: on
// a slow machine the try is still stamped with the clock after the test
// moved it, and the next look finds the widget not due.
func (f *pullFixture) waitTried(id, name string) {
	f.t.Helper()
	k := widgetKey{id, name}
	deadline := time.Now().Add(3 * time.Second)
	for {
		f.p.mu.Lock()
		_, tried := f.p.tried[k]
		busy := f.p.busy[k]
		f.p.mu.Unlock()
		if tried && !busy {
			return
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("the fetch of %s/%s was never recorded", id, name)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (f *pullFixture) hitsAre(n int32) {
	f.t.Helper()
	if got := f.hits.Load(); got != n {
		f.t.Errorf("the source was asked %d times, want %d", got, n)
	}
}

func TestWidgetDataPullerFetchesAtOnceThenPerPeriod(t *testing.T) {
	f := newPullFixture(t)
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/api", 60)

	// Never tried: fetched at once.
	f.check()
	f.hitsAre(1)
	row := f.row("now")
	now := f.clock()
	if row.Payload != `{"value":"1"}` || row.SourceMode != "pull" || row.FetchedAt != now.UnixMilli() ||
		row.ExpiresAt != now.Add(time.Minute).UnixMilli() || row.LastError != "" || row.ErrorAt != 0 {
		t.Errorf("after the first fetch the row is %+v", row)
	}
	if !strings.HasPrefix(f.gotUA, "Hearth/") || f.gotHead.Get("Accept") != "application/json" {
		t.Errorf("the fetch goes as %q with Accept %q", f.gotUA, f.gotHead.Get("Accept"))
	}

	// Halfway through its period nothing is fetched.
	f.advance(30 * time.Second)
	f.check()
	f.hitsAre(1)

	// Once the period is over, it is.
	f.advance(30 * time.Second)
	f.check()
	f.hitsAre(2)
	if got := f.row("now").FetchedAt; got != f.clock().UnixMilli() {
		t.Errorf("fetched_at = %d, want %d", got, f.clock().UnixMilli())
	}
}

func TestWidgetDataPullerFetchesOnceWhenRefreshIsZero(t *testing.T) {
	f := newPullFixture(t)
	f.widget("app", "now", TemplateList, f.srv.URL+"/api", 0)
	f.check()
	f.hitsAre(1)
	if row := f.row("now"); row.ExpiresAt != 0 {
		t.Errorf("data that is never refreshed has no expiry: %+v", row)
	}
	f.advance(48 * time.Hour)
	f.check()
	f.hitsAre(1)
}

func TestWidgetDataPullerKeepsDataWhenAFetchFails(t *testing.T) {
	f := newPullFixture(t)
	f.widget("app", "now", TemplateStatus, f.srv.URL+"/api", 60)
	f.check()
	before := f.row("now")

	f.answer(http.StatusServiceUnavailable, "later")
	f.advance(time.Minute)
	f.check()
	f.hitsAre(2)
	after := f.row("now")
	if after.Payload != before.Payload || after.FetchedAt != before.FetchedAt || after.ExpiresAt != before.ExpiresAt || after.SourceMode != "pull" {
		t.Errorf("a failed fetch must leave the data as it was: before %+v, after %+v", before, after)
	}
	if after.LastError != "http 503" || after.ErrorAt != f.clock().UnixMilli() {
		t.Errorf("a failed fetch is written down: %+v", after)
	}

	// The source is back: the next try replaces the data and clears the error.
	f.answer(http.StatusOK, `{"value":"2"}`)
	f.advance(time.Minute)
	f.check()
	f.hitsAre(3)
	if got := f.row("now"); got.Payload != `{"value":"2"}` || got.LastError != "" || got.ErrorAt != 0 {
		t.Errorf("a good fetch clears the error: %+v", got)
	}
}

func TestWidgetDataPullerRecordsAFirstFetchThatFails(t *testing.T) {
	f := newPullFixture(t)
	f.answer(http.StatusGatewayTimeout, "")
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/api", 60)
	f.check()
	row := f.row("now")
	if row.Payload != "" || row.SourceMode != "pull" || row.FetchedAt != 0 || row.ExpiresAt != 0 || row.LastError != "http 504" || row.ErrorAt != f.clock().UnixMilli() {
		t.Errorf("a first fetch that fails is a row with an empty payload and the error: %+v", row)
	}
}

func TestWidgetDataPullerWaitsAfterAFailure(t *testing.T) {
	f := newPullFixture(t)
	f.answer(http.StatusInternalServerError, "")
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/api", 60)
	at := func(d time.Duration, want int32) {
		f.advance(d)
		f.check()
		f.hitsAre(want)
	}
	// 15 seconds, then 30, then the widget's own period of 60.
	at(0, 1)
	at(14*time.Second, 1)
	at(time.Second, 2)
	at(29*time.Second, 2)
	at(time.Second, 3)
	at(59*time.Second, 3)
	at(time.Second, 4)
	at(time.Minute, 5)
}

func TestWidgetDataBackoff(t *testing.T) {
	cases := []struct {
		failures int
		refresh  time.Duration
		want     time.Duration
	}{
		{1, 0, 15 * time.Second},
		{2, 0, 30 * time.Second},
		{3, 0, time.Minute},
		{4, 0, 2 * time.Minute},
		{5, 0, 4 * time.Minute},
		{6, 0, 5 * time.Minute},
		{9, 0, 5 * time.Minute},
		{3, time.Minute, time.Minute},
		{3, 20 * time.Second, 20 * time.Second},
		{1, 20 * time.Second, 15 * time.Second},
	}
	for _, tc := range cases {
		if got := widgetDataBackoff(tc.failures, tc.refresh); got != tc.want {
			t.Errorf("after %d failures with refresh %v: wait %v, want %v", tc.failures, tc.refresh, got, tc.want)
		}
	}
}

func TestWidgetDataPullerFetchesAChangedDataURLOnceAtOnce(t *testing.T) {
	f := newPullFixture(t)
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/old", 6*3600)
	f.check()
	f.hitsAre(1)

	// The declaration moves to another address: fetched now, not in six hours.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"value":"new"}`)
	}))
	t.Cleanup(other.Close)
	if _, err := f.svc.UpsertWidget(bg, ActorUser, "app", WidgetUpsertRequest{
		Name: "now", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM}, Refresh: 6 * 3600,
		Template: &WidgetTemplate{Kind: TemplateMetric, DataURL: other.URL + "/new"},
	}, false); err != nil {
		t.Fatal(err)
	}
	f.check()
	if got := f.row("now").Payload; got != `{"value":"new"}` {
		t.Errorf("payload = %s, want the new source's", got)
	}
}

func TestWidgetDataPullerFetchesAWidgetDeclaredLater(t *testing.T) {
	f := newPullFixture(t)
	f.check()
	f.hitsAre(0)
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/api", 60)
	f.check()
	f.hitsAre(1)
}

func TestWidgetDataPullerLeavesAloneWhatHasNoDataURL(t *testing.T) {
	f := newPullFixture(t)
	f.widget("app", "now", TemplateMetric, "", 60)
	f.check()
	f.hitsAre(0)
	if _, err := f.st.Reads().GetWidgetData(bg, "app", "now"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a template without a data URL gets no row: %v", err)
	}
	if _, err := f.st.Reads().GetWidgetData(bg, "app", "page"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a page widget gets no row: %v", err)
	}
	if _, err := f.st.Reads().GetWidgetData(bg, "app", "frame"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an embed widget gets no row: %v", err)
	}
}

func TestWidgetDataPullerNeverAsksAnAddressThatIsNoHTTP(t *testing.T) {
	f := newPullFixture(t)
	// Such a declaration cannot be made through the service; a row from before
	// the rule, or written by hand, is what this guards.
	mustInsertRaw(t, f.st, "app", `[{"name":"now","source":"template","sizes":["m"],"refresh":60,"template":{"kind":"metric","data_url":"file:///etc/passwd"}}]`)
	f.check()
	f.hitsAre(0)
	if row := f.row("now"); row.LastError != fetchBadURL || row.Payload != "" {
		t.Errorf("the refusal is written down and nothing else: %+v", row)
	}
}

func mustInsertRaw(t *testing.T, st *store.Store, id, widgets string) {
	t.Helper()
	err := st.InsertApp(bg, store.App{ID: id, HostID: "local", Name: "App " + id, Kind: "link", Owner: "tester", Source: "manual",
		Status: "active", Widgets: widgets, CreatedAt: 1, UpdatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWidgetDataPullerRecordsATimeout(t *testing.T) {
	f := newPullFixture(t)
	f.mu.Lock()
	f.reply = func(w http.ResponseWriter) { time.Sleep(600 * time.Millisecond) }
	f.mu.Unlock()
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/slow", 60)
	f.check()
	if row := f.row("now"); row.LastError != fetchTimeout || row.Payload != "" {
		t.Errorf("a source that does not answer in time is a timeout: %+v", row)
	}
}

func TestWidgetDataPullerRunAnswersAPage(t *testing.T) {
	f := newPullFixture(t)
	f.widget("app", "now", TemplateMetric, f.srv.URL+"/api", 60)
	f.p.every = time.Hour // no tick inside the life of a test
	ctx, cancel := context.WithCancel(bg)
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := f.p.Run(ctx); err != nil {
			t.Errorf("run: %v", err)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })

	// Started: fetched at once, and recorded as tried.
	f.waitHits(1)
	f.waitTried("app", "now")

	// The period is over and no tick is coming: a page asking is a look.
	f.advance(time.Minute)
	f.svc.RequestWidgetData("app", "now")
	f.waitHits(2)
	f.waitTried("app", "now")

	// So is asking for every widget, as the server does when apps change.
	f.advance(time.Minute)
	f.svc.RequestWidgetData("", "")
	f.waitHits(3)
	f.waitTried("app", "now")

	// Asking before the period is over changes nothing.
	f.svc.RequestWidgetData("app", "now")
	time.Sleep(50 * time.Millisecond)
	f.hitsAre(3)
}

func TestFetchWidgetData(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked[r.URL.Path]++
		mu.Unlock()
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
			return
		case "/html":
			_, _ = io.WriteString(w, "<html>"+strings.Repeat("x", 1024)+"</html>")
			return
		case "/limit":
			_, _ = io.WriteString(w, `{"pad":"`+strings.Repeat("x", WidgetDataMaxBytes-len(`{"pad":""}`))+`"}`)
			return
		case "/big":
			_, _ = io.WriteString(w, `{"pad":"`+strings.Repeat("x", WidgetDataMaxBytes)+`"}`)
			return
		case "/status":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"nope"}`)
			return
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, "  {\"value\": 1}\n")
	}))
	t.Cleanup(srv.Close)
	client := &http.Client{
		Timeout:       150 * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	limit := `{"pad":"` + strings.Repeat("x", WidgetDataMaxBytes-len(`{"pad":""}`)) + `"}`
	cases := []struct {
		name, path, payload, err string
	}{
		{"json as it came", "/ok", "  {\"value\": 1}\n", ""},
		{"the largest payload there is", "/limit", limit, ""},
		{"a redirect is not followed", "/redirect", "", fetchHTTPPrefix + "302"},
		{"a status that is no success", "/status", "", fetchHTTPPrefix + "404"},
		{"no content", "/empty", "", fetchNotJSON},
		{"a page", "/html", "", fetchNotJSON},
		{"over the limit", "/big", "", fetchTooLarge},
	}
	for _, tc := range cases {
		body, err := fetchWidgetData(bg, client, "Hearth/test", srv.URL+tc.path)
		if tc.err == "" {
			if err != nil || string(body) != tc.payload {
				t.Errorf("%s: body %d bytes, err %v; want the payload, no error", tc.name, len(body), err)
			}
			continue
		}
		if err == nil || err.Error() != tc.err || body != nil {
			t.Errorf("%s: body %d bytes, err %v; want %q", tc.name, len(body), err, tc.err)
		}
	}

	// Only an absolute http(s) address is asked at all, and the redirect led nowhere.
	for _, bad := range []string{"ftp://192.168.1.10/api", "file:///etc/passwd", "/relative", "//host/path", "http://user:pw@192.168.1.10/", "not a url", "http://", ""} {
		if _, err := fetchWidgetData(bg, client, "Hearth/test", bad); err == nil || err.Error() != fetchBadURL {
			t.Errorf("%q: err %v, want %q", bad, err, fetchBadURL)
		}
	}
	// A source that does not answer in time is a timeout; one that is not
	// there is unreachable.
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		time.Sleep(600 * time.Millisecond)
	}))
	_, err := fetchWidgetData(bg, client, "Hearth/test", slow.URL)
	slow.Close()
	if err == nil || err.Error() != fetchTimeout {
		t.Errorf("a slow source: err %v, want %q", err, fetchTimeout)
	}
	if _, err := fetchWidgetData(bg, client, "Hearth/test", slow.URL); err == nil || err.Error() != fetchUnreachable {
		t.Errorf("a closed source: err %v, want %q", err, fetchUnreachable)
	}

	// Nothing was asked twice, and the redirect led nowhere.
	mu.Lock()
	defer mu.Unlock()
	for path, want := range map[string]int{"/ok": 1, "/redirect": 1, "/limit": 1, "/big": 1, "/status": 1, "/empty": 1, "/html": 1} {
		if asked[path] != want {
			t.Errorf("the source was asked for %s %d times, want %d", path, asked[path], want)
		}
	}
}
