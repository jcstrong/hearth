package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/barkscan"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
)

// Notification and Delivery are the public shapes of stored records.
type (
	Notification = store.Notification
	Delivery     = store.Delivery
	BarkRef      = store.BarkRef
)

const (
	maxTitle         = 256
	maxBody          = 3000
	maxDedupeKey     = 128
	defaultDedupeWin = 86400
	minDedupeWin     = 60
	maxDedupeWin     = 7 * 86400
	rateLimit        = 60 // notifications per app per minute
	settingDevs      = "bark.devices"
)

var levelNames = map[string]string{
	"passive": "passive", "active": "active", "timesensitive": "timeSensitive", "critical": "critical",
}

func normLevel(l string) (string, error) {
	if strings.TrimSpace(l) == "" {
		return "active", nil
	}
	if v, ok := levelNames[strings.ToLower(strings.TrimSpace(l))]; ok {
		return v, nil
	}
	return "", herr.New("invalid_argument", "unknown level "+strconv.Quote(l), "use one of: passive, active, timeSensitive, critical")
}

// NotifyRequest is one notification an app or script wants delivered.
type NotifyRequest struct {
	Title        string `json:"title"`
	Body         string `json:"body"`
	Level        string `json:"level"`
	URL          string `json:"url"`
	Group        string `json:"group"`
	DedupeKey    string `json:"dedupe_key,omitempty"`
	DedupeWindow int    `json:"dedupe_window,omitempty"`
	// Ingress records the entry point: api | bark-compat | cli | mcp.
	Ingress string `json:"-"`
}

// DeliveryResult is the outcome for one device.
type DeliveryResult struct {
	Device   string `json:"device"`
	Status   string `json:"status"` // ok | failed
	Attempts int    `json:"attempts"`
	Error    string `json:"error,omitempty"`
}

// NotifyResult describes what Hearth did with a notification.
type NotifyResult struct {
	ID             int64            `json:"id"`
	AppID          string           `json:"app_id,omitempty"`
	RequestedLevel string           `json:"requested_level"`
	Level          string           `json:"level"`
	DNDApplied     bool             `json:"dnd_applied"`
	URL            string           `json:"url,omitempty"`
	Deliveries     []DeliveryResult `json:"deliveries"`
	// Muted is true when the app is muted: the notification was only recorded,
	// nothing was delivered.
	Muted bool `json:"muted,omitempty"`
	// NoOutlet is true when no Web Push or Bark outlet is configured: the
	// notification was recorded in the bell center without pushing.
	NoOutlet bool `json:"no_outlet,omitempty"`
	// Deduplicated is true when a notification with the same app_id and
	// dedupe_key was already delivered, or is still waiting to be, within the
	// dedupe window. One that reached nobody (every delivery failed, muted,
	// or recorded for lack of an outlet) does not count, so a retry goes
	// through.
	Deduplicated bool   `json:"deduplicated,omitempty"`
	Warning      string `json:"warning,omitempty"`
}

// DeviceInfo is a Bark device as shown to users: the key is only a hint, and
// the two counts are of the notifications Hearth sent it.
type DeviceInfo struct {
	Name    string `json:"name"`
	Server  string `json:"server"`
	KeyHint string `json:"key_hint"`
	// Sent7d is how many notifications this device took in the last seven
	// days; LastAt is when the last one did, in milliseconds, 0 until then.
	Sent7d int   `json:"sent_7d"`
	LastAt int64 `json:"last_at,omitempty"`
}

// NotifyService is the notification centre.
type NotifyService struct {
	d    Deps
	mu   sync.Mutex
	hits map[string][]time.Time
}

func newNotifyService(d Deps) *NotifyService {
	return &NotifyService{d: d, hits: map[string][]time.Time{}}
}

// ---- Bark devices ----------------------------------------------------------

func (s *NotifyService) devices(ctx context.Context) ([]outlet.Device, error) {
	raw, ok, err := s.d.Store.GetSetting(ctx, settingDevs)
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to read Bark devices", "")
	}
	if !ok || raw == "" {
		return nil, nil
	}
	var devs []outlet.Device
	if err := json.Unmarshal([]byte(raw), &devs); err != nil {
		return nil, herr.Wrap(err, "store_error", "stored Bark devices are corrupted", "remove them with `hearth bark remove <name>` and add again")
	}
	return devs, nil
}

func (s *NotifyService) saveDevices(ctx context.Context, devs []outlet.Device) error {
	raw, err := json.Marshal(devs)
	if err != nil {
		return herr.Wrap(err, "internal", "failed to encode Bark devices", "")
	}
	if err := s.d.Store.SetSetting(ctx, settingDevs, string(raw)); err != nil {
		return herr.Wrap(err, "store_error", "failed to save Bark devices", "")
	}
	return nil
}

func keyHint(key string) string {
	return key[:min(4, len(key))]
}

func info(d outlet.Device) DeviceInfo {
	srv := d.Server
	if srv == "" {
		srv = outlet.DefaultServer
	}
	return DeviceInfo{Name: d.Name, Server: srv, KeyHint: keyHint(d.Key)}
}

// AddDevice stores (or replaces, by name) a Bark device. server may be empty
// for the official Bark server.
func (s *NotifyService) AddDevice(ctx context.Context, name, key, server string) (DeviceInfo, error) {
	name, key, server = strings.TrimSpace(name), strings.TrimSpace(key), strings.TrimSpace(server)
	if !idRe.MatchString(name) {
		return DeviceInfo{}, herr.New("invalid_argument", "device name must match [a-z0-9][a-z0-9-]*", "e.g. --name iphone")
	}
	if len(key) < 6 || strings.ContainsAny(key, " \t\r\n/:") {
		return DeviceInfo{}, herr.New("invalid_argument", "that does not look like a Bark device key",
			"pass only the key, i.e. the part after api.day.app/ in the URL shown by the Bark app (no slashes)")
	}
	if server != "" {
		u, err := url.Parse(server)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return DeviceInfo{}, herr.New("invalid_argument", "server must be an http(s) URL", "e.g. https://api.day.app or http://192.168.1.2:9193")
		}
		server = strings.TrimRight(server, "/")
	}
	devs, err := s.devices(ctx)
	if err != nil {
		return DeviceInfo{}, err
	}
	nd := outlet.Device{Name: name, Key: key, Server: server}
	replaced := false
	for i := range devs {
		if devs[i].Name == name {
			devs[i], replaced = nd, true
		}
	}
	if !replaced {
		devs = append(devs, nd)
	}
	if err := s.saveDevices(ctx, devs); err != nil {
		return DeviceInfo{}, err
	}
	return info(nd), nil
}

// statsWindow is how far back the per-device and per-app counts of the
// settings page go.
const statsWindow = 7 * 24 * time.Hour

// ListDevices returns the configured Bark devices without their keys, each
// with how many notifications it took in the last seven days and when it
// took its last one.
func (s *NotifyService) ListDevices(ctx context.Context) ([]DeviceInfo, error) {
	devs, err := s.devices(ctx)
	if err != nil {
		return nil, err
	}
	stats, err := s.d.Store.Reads().BarkDeviceStats(ctx, s.d.Now().Add(-statsWindow).Unix())
	if err != nil {
		return nil, storeErr(err, "failed to read the Bark sending history")
	}
	out := make([]DeviceInfo, 0, len(devs))
	for _, d := range devs {
		di := info(d)
		di.Sent7d, di.LastAt = stats[d.Name].Recent, stats[d.Name].LastAt*1000
		out = append(out, di)
	}
	return out, nil
}

// RemoveDevice deletes a Bark device by name.
func (s *NotifyService) RemoveDevice(ctx context.Context, name string) error {
	devs, err := s.devices(ctx)
	if err != nil {
		return err
	}
	kept := devs[:0]
	found := false
	for _, d := range devs {
		if d.Name == name {
			found = true
			continue
		}
		kept = append(kept, d)
	}
	if !found {
		return herr.New("not_found", "no Bark device named "+name, "run `hearth bark list`")
	}
	return s.saveDevices(ctx, kept)
}

// barkTestMessage builds the push a Bark test sends in the resolved locale.
func (s *NotifyService) barkTestMessage(ctx context.Context) outlet.Message {
	loc := resolveLocale(ctx, s.d.Store.Reads())
	return outlet.Message{
		Title: i18n.T(loc, "notify.bark.testTitle"),
		Body:  i18n.T(loc, "notify.bark.testBody"),
		Level: "active",
		Group: "hearth",
	}
}

// TestDevices sends a test push to every device, bypassing quiet hours, and
// does not record it in the history.
func (s *NotifyService) TestDevices(ctx context.Context) ([]DeliveryResult, error) {
	devs, err := s.devices(ctx)
	if err != nil {
		return nil, err
	}
	if len(devs) == 0 {
		return nil, herr.New("no_outlet_configured", "no Bark device is configured, so there is nowhere to deliver",
			"add one: echo -n <key> | hearth bark add --name iphone --key-stdin   (key = the part after api.day.app/ in the Bark app)")
	}
	return s.deliver(ctx, devs, s.barkTestMessage(ctx)), nil
}

// TestDevice sends a test push to one Bark device, the way TestDevices sends
// to all of them: quiet hours do not apply and the history stays as it is.
func (s *NotifyService) TestDevice(ctx context.Context, name string) (DeliveryResult, error) {
	devs, err := s.devices(ctx)
	if err != nil {
		return DeliveryResult{}, err
	}
	i := slices.IndexFunc(devs, func(d outlet.Device) bool { return d.Name == name })
	if i < 0 {
		return DeliveryResult{}, herr.New("not_found", "no Bark device named "+name, "run `hearth bark list`")
	}
	return s.sendBark(ctx, devs[i], s.barkTestMessage(ctx)), nil
}

// outlets are the places a notification goes to: the Bark devices and the
// Web Push subscriptions.
type outlets struct {
	devs []outlet.Device
	subs []store.PushSubscription
}

func (o outlets) empty() bool { return len(o.devs) == 0 && len(o.subs) == 0 }

func (s *NotifyService) outlets(ctx context.Context) (outlets, error) {
	devs, err := s.devices(ctx)
	if err != nil {
		return outlets{}, err
	}
	subs, err := s.subscriptions(ctx)
	if err != nil {
		return outlets{}, err
	}
	return outlets{devs: devs, subs: subs}, nil
}

func noOutlet() error {
	return herr.New("no_outlet_configured", "no Web Push subscription and no Bark device is configured, so there is nowhere to deliver",
		"open Web Push in the notification settings (HTTPS only), or add a Bark device: echo -n <key> | hearth bark add --name iphone --key-stdin")
}

// ---- sending ---------------------------------------------------------------

// sendBark makes up to two attempts on one Bark device and says how it went.
func (s *NotifyService) sendBark(ctx context.Context, dev outlet.Device, m outlet.Message) DeliveryResult {
	delay := s.d.RetryDelay
	if delay == 0 {
		delay = 500 * time.Millisecond
	}
	r := DeliveryResult{Device: dev.Name}
	var err error
	for r.Attempts < 2 {
		r.Attempts++
		if err = s.d.Outlet.Send(ctx, dev, m); err == nil || !outlet.Retryable(err) {
			break
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
		}
	}
	if err != nil {
		r.Status, r.Error = "failed", strings.ReplaceAll(err.Error(), dev.Key, "***")
	} else {
		r.Status = "ok"
	}
	return r
}

// deliver sends to the Bark devices only, without recording anything: the
// Bark test push, which is not in the history.
func (s *NotifyService) deliver(ctx context.Context, devs []outlet.Device, m outlet.Message) []DeliveryResult {
	res := make([]DeliveryResult, 0, len(devs))
	for _, dev := range devs {
		res = append(res, s.sendBark(ctx, dev, m))
	}
	return res
}

// dispatch is how a notification reaches its targets. The notification is
// recorded first with one pending delivery per target, then every target is
// tried and the outcome written back to its row: a process that stops in
// between leaves no delivered-but-unrecorded notification, and a Web Push that
// is still pending is the retry queue's to replay. Bark keeps its two
// synchronous attempts; a push that is not accepted now waits for its next
// turn. The results come in the order Bark devices, then subscriptions.
func (s *NotifyService) dispatch(ctx context.Context, n *store.Notification, o outlets, m outlet.Message) ([]DeliveryResult, error) {
	for _, dev := range o.devs {
		n.Deliveries = append(n.Deliveries, store.Delivery{Outlet: store.OutletBark, Device: dev.Name, Status: "pending"})
	}
	for _, sub := range o.subs {
		n.Deliveries = append(n.Deliveries, store.Delivery{Outlet: store.OutletWebPush, Device: sub.Name, SubscriptionID: sub.ID, Status: "pending"})
	}
	id, ids, err := s.d.Store.InsertNotificationRows(ctx, *n)
	if err != nil {
		return nil, err
	}
	n.ID = id
	m.ID = id // a push carries it, so that a tap opens the bell on this notification

	// The rows exist now: their results are written even if the sender's
	// connection goes away meanwhile.
	bg := context.WithoutCancel(ctx)
	results := make([]DeliveryResult, 0, len(ids))
	var firstErr error
	for i, dev := range o.devs {
		r := s.sendBark(ctx, dev, m)
		results = append(results, r)
		u := store.DeliveryUpdate{ID: ids[i], Status: r.Status, Attempts: r.Attempts, Error: r.Error}
		if r.Status == "ok" {
			u.DeliveredAt = s.d.Now().Unix()
		}
		if err := s.d.Store.WithTx(bg, func(tx *store.Tx) error { return tx.SetDeliveryResult(bg, u) }); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if len(o.subs) > 0 {
		opts, err := s.pushOptions(bg)
		if err != nil {
			return results, err
		}
		pushed, err := s.pushRows(bg, opts, o.subs, ids[len(o.devs):], m, n.CreatedAt)
		results = append(results, pushed...)
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return results, firstErr
}

func (s *NotifyService) allow(appID string) bool {
	now := s.d.Now()
	cut := now.Add(-time.Minute)
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.hits[appID][:0]
	for _, t := range s.hits[appID] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= rateLimit {
		s.hits[appID] = kept
		return false
	}
	s.hits[appID] = append(kept, now)
	return true
}

// SendForKey authenticates by an app's notify key and sends.
func (s *NotifyService) SendForKey(ctx context.Context, key string, req NotifyRequest) (*NotifyResult, error) {
	app, err := s.d.Store.GetAppByNotifyKey(ctx, key)
	if err == store.ErrNotFound {
		return nil, herr.New("unauthorized", "unknown or missing notify key",
			"use the notify_key printed by `hearth app publish` (shown once); republish the app if it was lost")
	}
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to look up the notify key", "")
	}
	return s.send(ctx, app, req, false)
}

// SendForApp sends on behalf of an app identified by id (local, trusted callers).
func (s *NotifyService) SendForApp(ctx context.Context, appID string, req NotifyRequest) (*NotifyResult, error) {
	app, err := s.d.Store.GetApp(ctx, appID)
	if err == store.ErrNotFound {
		return nil, herr.New("not_found", "no app with id "+appID, "run `hearth app list` to see known ids")
	}
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to read app", "")
	}
	return s.send(ctx, app, req, false)
}

// SendTest sends one test notification on behalf of an app: it
// bypasses quiet hours and a mute — rate limiting still applies — and is
// recorded with ingress "test".
func (s *NotifyService) SendTest(ctx context.Context, appID string) (*NotifyResult, error) {
	app, err := s.d.Store.GetApp(ctx, appID)
	if err == store.ErrNotFound {
		return nil, herr.New("not_found", "no app with id "+appID, "run `hearth app list` to see known ids")
	}
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to read app", "")
	}
	loc := resolveLocale(ctx, s.d.Store.Reads())
	return s.send(ctx, app, NotifyRequest{
		Title: i18n.T(loc, "notify.app.testTitle"), Body: i18n.T(loc, "notify.app.testBody", app.Name),
		Level: "active", Ingress: "test",
	}, true)
}

// resolveNotifyLinks normalizes a notification URL for storage (BellPanel) and
// external push (Bark). Relative paths stay relative in storedURL so BellPanel
// merges them with the active LAN/Tailscale origin, while pushURL joins them
// onto the app's reachable base URL. Loopback URLs matching the app's own
// local port are rewritten to relative paths so phones never receive 127.0.0.1.
func (s *NotifyService) resolveNotifyLinks(ctx context.Context, app App, rawURL string) (storedURL, pushURL string) {
	base := app.RemoteURL
	if base == "" {
		base = s.d.appLanURL(ctx, app.ID, s.d.appPagePath(app))
	}
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return base, base
	}
	rel := ""
	if strings.HasPrefix(raw, "/") {
		rel = raw
	} else if u, err := url.Parse(raw); err == nil && (u.Scheme == "http" || u.Scheme == "https") && isLoopbackHost(strings.ToLower(u.Hostname())) {
		if app.Port > 0 && u.Port() == strconv.Itoa(app.Port) {
			rel = u.RequestURI()
			if u.Fragment != "" {
				rel += "#" + u.Fragment
			}
		}
	}
	if rel == "" {
		return raw, raw
	}
	if base == "" {
		return rel, rel
	}
	bu, err := url.Parse(base)
	ru, rerr := url.Parse(rel)
	if err != nil || rerr != nil {
		return rel, base
	}
	return rel, bu.ResolveReference(ru).String()
}

// send validates, applies dedupe, mute and quiet-hours rules and delivers.
// bypass (the test notification) skips the dedupe check, the mute check, the
// quiet-hours downgrade and the no-outlet bell fallback.
func (s *NotifyService) send(ctx context.Context, app App, req NotifyRequest, bypass bool) (*NotifyResult, error) {
	req.Title, req.Body = strings.TrimSpace(req.Title), strings.TrimSpace(req.Body)
	if req.Title == "" && req.Body == "" {
		return nil, herr.New("invalid_argument", "title or body is required", `example: {"title":"备份完成","body":"耗时 3 分钟"}`)
	}
	if req.Title == "" {
		req.Title = app.Name
	}
	if utf8.RuneCountInString(req.Title) > maxTitle || utf8.RuneCountInString(req.Body) > maxBody {
		return nil, herr.New("invalid_argument", fmt.Sprintf("title is limited to %d and body to %d characters", maxTitle, maxBody), "shorten the text and put the details behind url")
	}
	dedupeKey := strings.TrimSpace(req.DedupeKey)
	if utf8.RuneCountInString(dedupeKey) > maxDedupeKey {
		return nil, herr.New("invalid_argument", fmt.Sprintf("dedupe_key is limited to %d characters", maxDedupeKey), "use a short key such as jjz-2026-12-14-d1")
	}
	if req.DedupeWindow < 0 {
		return nil, herr.New("invalid_argument", "dedupe_window must be non-negative", "pass seconds (60-604800) or omit for 86400")
	}
	requested, err := normLevel(req.Level)
	if err != nil {
		return nil, err
	}
	now := s.d.Now()
	// Only a notification that was delivered, or is still waiting to be,
	// holds the key; a resend after a failed, muted or outlet-less one is a
	// new notification and is tried again.
	if !bypass && dedupeKey != "" {
		win := req.DedupeWindow
		if win == 0 {
			win = defaultDedupeWin
		} else if win < minDedupeWin {
			win = minDedupeWin
		} else if win > maxDedupeWin {
			win = maxDedupeWin
		}
		if ex, ok, err := s.d.Store.FindRecentDedupe(ctx, app.ID, dedupeKey, now.Unix()-int64(win)); err != nil {
			return nil, herr.Wrap(err, "store_error", "failed to check dedupe key", "")
		} else if ok {
			return &NotifyResult{
				ID: ex.ID, AppID: app.ID, RequestedLevel: ex.RequestedLevel, Level: ex.Level,
				DNDApplied: ex.DNDApplied, URL: ex.URL, Deliveries: []DeliveryResult{},
				Muted: ex.Muted, Deduplicated: true,
			}, nil
		}
	}
	if !s.allow(app.ID) {
		return nil, herr.New("rate_limited", fmt.Sprintf("app %s sent more than %d notifications in a minute", app.ID, rateLimit),
			"batch the events into one notification, or check for a loop in the app")
	}
	storedURL, pushURL := s.resolveNotifyLinks(ctx, app, req.URL)
	group := strings.TrimSpace(req.Group)
	if group == "" {
		group = app.ID
	}
	ingress := req.Ingress
	if ingress == "" {
		ingress = "api"
	}
	// A muted app only gets a record: no delivery, no outlet check and no
	// quiet-hours judgement, so muted notifications never join the digest.
	if !bypass && app.MutedUntil > now.UnixMilli() {
		return s.recordMuted(ctx, app, req, requested, storedURL, group, ingress, dedupeKey, now)
	}
	o, err := s.outlets(ctx)
	if err != nil {
		return nil, err
	}
	if o.empty() {
		if bypass {
			return nil, noOutlet()
		}
		level, dnd := requested, false
		quiet, err := s.quiet(ctx, now)
		if err != nil {
			return nil, err
		}
		if quiet && requested != "passive" {
			level, dnd = "passive", true
		}
		n := store.Notification{
			AppID: app.ID, Title: req.Title, Body: req.Body, URL: storedURL, Group: group,
			RequestedLevel: requested, Level: level, DNDApplied: dnd, Ingress: ingress,
			CreatedAt: now.Unix(), DedupeKey: dedupeKey,
		}
		id, err := s.d.Store.InsertNotification(ctx, n)
		if err != nil {
			return nil, herr.Wrap(err, "store_error", "the notification could not be recorded", "check that the data directory is writable")
		}
		loc := resolveLocale(ctx, s.d.Store.Reads())
		return &NotifyResult{
			ID: id, AppID: app.ID, RequestedLevel: requested, Level: level, DNDApplied: dnd,
			URL: storedURL, Deliveries: []DeliveryResult{}, NoOutlet: true,
			Warning: i18n.T(loc, "notify.noOutletWarning"),
		}, nil
	}

	level, dnd := requested, false
	if !bypass {
		quiet, err := s.quiet(ctx, now)
		if err != nil {
			return nil, err
		}
		if quiet && requested != "passive" {
			level, dnd = "passive", true
		}
	}

	n := store.Notification{
		AppID: app.ID, Title: req.Title, Body: req.Body, URL: storedURL, Group: group,
		RequestedLevel: requested, Level: level, DNDApplied: dnd, Ingress: ingress,
		CreatedAt: now.Unix(), DedupeKey: dedupeKey,
	}
	results, err := s.dispatch(ctx, &n, o, outlet.Message{Title: req.Title, Body: req.Body, Level: level, URL: pushURL, Group: group})
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "the notification could not be recorded", "check that the data directory is writable")
	}
	// Nothing accepted it, and nothing is waiting to: a push still pending
	// is on its way and not a failure.
	allFailed := true
	for _, r := range results {
		if r.Status != "failed" {
			allFailed = false
		}
	}
	if allFailed {
		parts := make([]string, 0, len(results))
		for _, r := range results {
			parts = append(parts, r.Device+": "+r.Error)
		}
		return nil, herr.New("delivery_failed", "no device accepted the notification ("+strings.Join(parts, "; ")+")",
			"check the Bark devices with `hearth bark test` and the Web Push subscriptions on the notification settings page; the attempt is recorded as notification #"+strconv.FormatInt(n.ID, 10))
	}
	return &NotifyResult{ID: n.ID, AppID: app.ID, RequestedLevel: requested, Level: level, DNDApplied: dnd, URL: storedURL, Deliveries: results}, nil
}

// recordMuted stores a notification of a muted app without delivering it. The
// level keeps the requested one and no quiet-hours judgement is made, so the
// row never joins the digest.
func (s *NotifyService) recordMuted(ctx context.Context, app App, req NotifyRequest, requested, link, group, ingress, dedupeKey string, now time.Time) (*NotifyResult, error) {
	n := store.Notification{
		AppID: app.ID, Title: req.Title, Body: req.Body, URL: link, Group: group,
		RequestedLevel: requested, Level: requested, DNDApplied: false, Muted: true,
		Ingress: ingress, CreatedAt: now.Unix(), DedupeKey: dedupeKey,
	}
	id, err := s.d.Store.InsertNotification(ctx, n)
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "the notification could not be recorded", "check that the data directory is writable")
	}
	return &NotifyResult{ID: id, AppID: app.ID, RequestedLevel: requested, Level: requested,
		DNDApplied: false, URL: link, Deliveries: []DeliveryResult{}, Muted: true}, nil
}

// List returns recent notifications, newest first, optionally for one app.
func (s *NotifyService) List(ctx context.Context, appID string, limit int) ([]Notification, error) {
	out, err := s.d.Store.ListNotifications(ctx, appID, limit)
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to list notifications", "")
	}
	return out, nil
}

// ---- end-of-quiet-hours digest ---------------------------------------------

// RunDigest sends one summary of the notifications that quiet hours silenced,
// once the window has ended. It is safe to call every minute: it does nothing
// while the window is open or when there is nothing pending, and it marks the
// pending notifications as summarised only after a device accepted the summary.
func (s *NotifyService) RunDigest(ctx context.Context) (sent bool, err error) {
	now := s.d.Now()
	quiet, err := s.quiet(ctx, now)
	if err != nil || quiet {
		return false, err
	}
	pending, err := s.d.Store.PendingDigest(ctx)
	if err != nil {
		return false, herr.Wrap(err, "store_error", "failed to read pending digest", "")
	}
	total := 0
	for _, p := range pending {
		total += p.Count
	}
	if total == 0 {
		return false, nil
	}
	o, err := s.outlets(ctx)
	if err != nil {
		return false, err
	}
	if o.empty() {
		return false, nil
	}
	parts := make([]string, 0, len(pending))
	for _, p := range pending {
		name := p.AppID
		if app, gerr := s.d.Store.GetApp(ctx, p.AppID); gerr == nil {
			name = app.Name
		}
		if name == "" {
			name = "Hearth"
		}
		parts = append(parts, fmt.Sprintf("%s ×%d", name, p.Count))
	}
	loc := resolveLocale(ctx, s.d.Store.Reads())
	title := i18n.T(loc, "notify.digest.title", total)
	body := strings.Join(parts, i18n.T(loc, "notify.digest.sep"))
	n := store.Notification{
		Title: title, Body: body, RequestedLevel: "active", Level: "active", Ingress: "digest", CreatedAt: now.Unix(),
	}
	results, err := s.dispatch(ctx, &n, o, outlet.Message{Title: title, Body: body, Level: "active", Group: "hearth"})
	if err != nil {
		return false, herr.Wrap(err, "store_error", "failed to record the summary", "check that the data directory is writable")
	}
	accepted := false
	for _, r := range results {
		if r.Status != "failed" {
			accepted = true
		}
	}
	if !accepted {
		// Nothing took it and nothing is waiting to: the row goes again and
		// nothing is marked, so the next tick makes the summary anew.
		if err := s.d.Store.DeleteNotification(context.WithoutCancel(ctx), n.ID); err != nil {
			return false, herr.Wrap(err, "store_error", "failed to remove the undelivered summary", "check that the data directory is writable")
		}
		return false, herr.New("delivery_failed", "the quiet-hours summary could not be delivered",
			"check the Bark devices with `hearth bark test` and the Web Push subscriptions on the notification settings page")
	}
	if _, err := s.d.Store.MarkDigested(ctx, now.Unix()); err != nil {
		return true, herr.Wrap(err, "store_error", "failed to mark notifications as summarised", "")
	}
	return true, nil
}

// ---- finding direct Bark calls ---------------------------------------------

// ScanResult is what a Bark scan found.
type ScanResult struct {
	Refs         []BarkRef `json:"refs"`
	FilesScanned int       `json:"files_scanned"`
	FilesSkipped int       `json:"files_skipped"`
}

// ScanBark looks for direct Bark call sites under the given directories and
// stores them. Roots must be named explicitly; nothing is scanned by default.
func (s *NotifyService) ScanBark(ctx context.Context, roots []string) (*ScanResult, error) {
	if len(roots) == 0 {
		return nil, herr.New("invalid_argument", "no directory to scan was given",
			"name the directories explicitly, e.g. --path ~/bin --path ~/scripts; Hearth never scans on its own")
	}
	abs := make([]string, 0, len(roots))
	for _, r := range roots {
		a, err := filepath.Abs(r)
		if err != nil {
			return nil, herr.Wrap(err, "invalid_argument", "bad path "+r, "")
		}
		a = filepath.Clean(a)
		if a == string(filepath.Separator) {
			return nil, herr.New("invalid_argument", "refusing to scan the whole filesystem", "name the directories that hold your scripts, e.g. ~/bin")
		}
		abs = append(abs, a)
	}
	found, st, err := barkscan.Scan(abs)
	if err != nil {
		return nil, herr.Wrap(err, "scan_failed", "could not scan: "+err.Error(), "check that every --path exists and is readable")
	}
	now := s.d.Now().Unix()
	refs := make([]BarkRef, 0, len(found))
	for _, f := range found {
		refs = append(refs, BarkRef{File: f.File, Line: f.Line, Kind: f.Kind, Snippet: f.Snippet, KeyHint: f.KeyHint, Status: "discovered", ScannedAt: now})
	}
	if err := s.d.Store.ReplaceBarkRefs(ctx, abs, refs); err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to save scan results", "")
	}
	return &ScanResult{Refs: refs, FilesScanned: st.FilesScanned, FilesSkipped: st.FilesSkipped}, nil
}

// BarkRefs lists the stored direct-call findings.
func (s *NotifyService) BarkRefs(ctx context.Context) ([]BarkRef, error) {
	refs, err := s.d.Store.ListBarkRefs(ctx)
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to list scan results", "")
	}
	return refs, nil
}
