package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/version"
)

// How the data of template widgets is fetched and cached.
const (
	// WidgetDataTimeout bounds one fetch, connect and body together.
	WidgetDataTimeout = 5 * time.Second
	// WidgetDataMaxBytes is the largest payload that is kept.
	WidgetDataMaxBytes = 256 << 10
	// WidgetDataEvery is how often the puller looks what is due, between the
	// requests that pages make.
	WidgetDataEvery = 15 * time.Second
	// widgetDataFirstRetry is how long after a first failed fetch the next
	// one is due; each further failure doubles it up to widgetDataRetry.
	widgetDataFirstRetry = 15 * time.Second
	widgetDataRetry      = 5 * time.Minute
	// widgetDataGrace is how long past its expiry data still counts as good.
	// The puller's clock and a card's own timer are not in step: without it a
	// card would flash a skeleton for the few seconds between them.
	widgetDataGrace = 30 * time.Second
	// widgetDataRetryPage is how long a page that waits for data loads
	// itself again.
	widgetDataRetryPage = 12 * time.Second
	// widgetDataRetryPageSlow is that of a page whose data source has
	// failed: it asks again now and then instead of every few seconds.
	widgetDataRetryPageSlow = time.Minute
	// widgetDataConcurrency is how many data sources are read at once, so
	// one that hangs delays no other for long.
	widgetDataConcurrency = 4
)

// What is written to widget_data.last_error when a fetch fails; fetchHTTPPrefix
// is followed by the status code.
const (
	fetchTimeout     = "timeout"
	fetchUnreachable = "unreachable"
	fetchTooLarge    = "too large"
	fetchNotJSON     = "not json"
	fetchBadURL      = "bad url"
	fetchHTTPPrefix  = "http "
)

// widgetKey names one widget of one app.
type widgetKey struct{ app, name string }

// widgetAttempt is what the puller remembers of its last try for one widget.
type widgetAttempt struct {
	at       time.Time
	url      string // the data URL that was tried
	ok       bool
	failures int // failures in a row
}

// WidgetDataPuller keeps the data of every template widget that has a data
// URL cached in widget_data. It fetches each once when the server starts and
// again after every refresh period of the widget, from the machine Hearth
// runs on, so an address that only that machine reaches works on every
// screen. A failed fetch is written down and leaves the data that is there;
// the next try follows a backoff. Pages ask for a fetch out of turn through
// UIService.RequestWidgetData.
type WidgetDataPuller struct {
	ui      *UIService
	every   time.Duration
	timeout time.Duration
	client  *http.Client

	// mu guards tried and busy. tried is what the last try of each widget
	// was; busy names the widgets being fetched right now.
	mu    sync.Mutex
	tried map[widgetKey]widgetAttempt
	busy  map[widgetKey]bool
}

// NewWidgetDataPuller builds one; every 0 means WidgetDataEvery.
func NewWidgetDataPuller(ui *UIService, every time.Duration) *WidgetDataPuller {
	if every <= 0 {
		every = WidgetDataEvery
	}
	timeout := WidgetDataTimeout
	// The process client's transport, so the machine's proxy settings apply;
	// the puller's own timeout; a redirect is not followed, because where it
	// leads is another address than the one declared.
	var transport http.RoundTripper
	if ui.d.HTTP != nil {
		transport = ui.d.HTTP.Transport
	}
	return &WidgetDataPuller{
		ui: ui, every: every, timeout: timeout,
		client: &http.Client{
			Timeout:       timeout,
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		tried: map[widgetKey]widgetAttempt{}, busy: map[widgetKey]bool{},
	}
}

// Run fetches what is due at once and then on every tick, until ctx ends. A
// request from a page is a tick for that widget alone. A failed tick is
// logged and retried on the next one.
func (p *WidgetDataPuller) Run(ctx context.Context) error {
	p.tick(ctx, nil)
	t := time.NewTicker(p.every)
	defer t.Stop()
	for {
		var only map[widgetKey]bool
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		case k := <-p.ui.widgetData:
			// Pages that asked meanwhile are settled by the same look.
			only = kicks(p.ui.widgetData)
			if k.app == "" {
				only = nil
			} else if only != nil {
				only[k] = true
			}
		}
		p.tick(ctx, only)
	}
}

// kicks drains the queue of requests into the set of widgets asked for; nil
// means every widget was.
func kicks(ch <-chan widgetKey) map[widgetKey]bool {
	set := map[widgetKey]bool{}
	for {
		select {
		case k := <-ch:
			if k.app == "" {
				return nil
			}
			set[k] = true
		default:
			return set
		}
	}
}

// tick fetches what is due. only narrows it to the widgets named in it; nil
// means every one.
func (p *WidgetDataPuller) tick(ctx context.Context, only map[widgetKey]bool) {
	if err := p.check(ctx, only); err != nil && ctx.Err() == nil {
		slog.Warn("widget data: a look at what is due failed", "err", err.Error())
	}
}

// check lists the template widgets with a data URL, fetches those that are
// due, and forgets what it knew of widgets that are gone.
func (p *WidgetDataPuller) check(ctx context.Context, only map[widgetKey]bool) error {
	apps, err := p.ui.d.Store.Reads().ListApps(ctx)
	if err != nil {
		return storeErr(err, "failed to list apps")
	}
	now := p.ui.d.Now()
	seen := map[widgetKey]bool{}
	var wg sync.WaitGroup
	sem := make(chan struct{}, widgetDataConcurrency)
	for _, app := range apps {
		for _, w := range parseWidgets(app.Widgets) {
			if w.EffectiveSource() != WidgetSourceTemplate || w.Template == nil || w.Template.DataURL == "" {
				continue
			}
			k := widgetKey{app.ID, w.Name}
			seen[k] = true
			if (only != nil && !only[k]) || !p.start(k, w.Template.DataURL, time.Duration(w.Refresh)*time.Second, now) {
				continue
			}
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer func() { <-sem }()
				defer wg.Done()
				p.fetch(ctx, k, w.Template.DataURL, time.Duration(w.Refresh)*time.Second)
			}()
		}
	}
	wg.Wait()
	p.mu.Lock()
	for k := range p.tried {
		if !seen[k] {
			delete(p.tried, k)
		}
	}
	p.mu.Unlock()
	return nil
}

// start reports whether the widget's data is to be fetched now and, if so,
// marks it as being fetched. It is when it was never tried, when its data
// URL changed since, or when the wait after the last try is over.
func (p *WidgetDataPuller) start(k widgetKey, dataURL string, refresh time.Duration, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy[k] {
		return false
	}
	att, tried := p.tried[k]
	if tried && att.url == dataURL {
		// A good fetch is repeated after the widget's refresh period, 0
		// meaning never; a failed one after a backoff.
		wait := widgetDataBackoff(att.failures, refresh)
		if att.ok {
			wait = refresh
		}
		if wait <= 0 || now.Sub(att.at) < wait {
			return false
		}
	}
	p.busy[k] = true
	return true
}

// widgetDataBackoff is how long after a failed fetch the next one is due: it
// doubles from widgetDataFirstRetry up to widgetDataRetry, and never exceeds
// the widget's own refresh period.
func widgetDataBackoff(failures int, refresh time.Duration) time.Duration {
	wait := widgetDataFirstRetry << min(max(failures-1, 0), 5)
	if wait > widgetDataRetry {
		wait = widgetDataRetry
	}
	if refresh > 0 && refresh < wait {
		wait = refresh
	}
	return wait
}

// fetch reads the data URL once and records how it went. A fetch cut short by
// the server shutting down is recorded as no try at all.
func (p *WidgetDataPuller) fetch(ctx context.Context, k widgetKey, dataURL string, refresh time.Duration) {
	fctx, cancel := context.WithTimeout(ctx, p.timeout)
	body, err := fetchWidgetData(fctx, p.client, p.userAgent(), dataURL)
	cancel()
	if ctx.Err() != nil {
		p.mu.Lock()
		delete(p.busy, k)
		p.mu.Unlock()
		return
	}
	p.save(ctx, k, body, err, refresh)

	p.mu.Lock()
	defer p.mu.Unlock()
	att := p.tried[k]
	if att.url != dataURL {
		// Another data URL is another set of failures.
		att = widgetAttempt{}
	}
	att.at, att.url, att.ok = p.ui.d.Now(), dataURL, err == nil
	if err == nil {
		att.failures = 0
	} else {
		att.failures++
	}
	p.tried[k] = att
	delete(p.busy, k)
}

func (p *WidgetDataPuller) userAgent() string { return "Hearth/" + version.Version }

// save writes the outcome of a fetch to widget_data: a payload with its
// expiry, or the error beside the data that is already there.
func (p *WidgetDataPuller) save(ctx context.Context, k widgetKey, body []byte, fetchErr error, refresh time.Duration) {
	now := p.ui.d.Now().UnixMilli()
	var err error
	if fetchErr != nil {
		err = p.ui.d.Store.FailWidgetData(ctx, k.app, k.name, fetchErr.Error(), now)
	} else {
		expires := int64(0)
		if refresh > 0 {
			expires = now + refresh.Milliseconds()
		}
		err = p.ui.d.Store.PutWidgetData(ctx, store.WidgetDataRow{
			AppID: k.app, WidgetName: k.name, Payload: string(body), SourceMode: "pull", FetchedAt: now, ExpiresAt: expires,
		})
	}
	if err != nil {
		slog.Warn("widget data: a fetch could not be recorded", "app", k.app, "widget", k.name, "err", err.Error())
	}
}

// fetchWidgetData GETs a data URL once and returns its payload. Only an
// absolute http(s) address is asked, the answer has to be a 2xx of valid JSON
// no larger than WidgetDataMaxBytes, and what came back is returned as it
// was. The error is one of the fetch… texts.
func fetchWidgetData(ctx context.Context, c *http.Client, userAgent, dataURL string) ([]byte, error) {
	u, err := url.Parse(strings.TrimSpace(dataURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New(fetchBadURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New(fetchBadURL)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New(fetchTimeout)
		}
		return nil, errors.New(fetchUnreachable)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errors.New(fetchHTTPPrefix + strconv.Itoa(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, WidgetDataMaxBytes+1))
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New(fetchTimeout)
		}
		return nil, errors.New(fetchUnreachable)
	}
	if len(body) > WidgetDataMaxBytes {
		return nil, errors.New(fetchTooLarge)
	}
	if !json.Valid(body) {
		return nil, errors.New(fetchNotJSON)
	}
	return body, nil
}
