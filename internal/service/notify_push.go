package service

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
)

// Web Push: browsers subscribe through their push service and Hearth posts
// each notification to every subscription, encrypted for it.

// Well-known settings keys of Web Push. The private key stays in the store.
const (
	settingVapidPriv = "webpush.vapid_priv"
	settingVapidPub  = "webpush.vapid_pub"
	settingPushProxy = "webpush.proxy"
)

// PushSubject is the contact named in every VAPID token: the project's public address.
const PushSubject = "https://github.com/jcstrong/hearth"

// PushTTL is how long after it was made that a notification is still worth
// showing. It is the TTL of a first push; a retried one asks the push service
// to keep it for what is left, so nothing arrives later than that.
const PushTTL = 24 * time.Hour

// How the retry queue is timed. A push that could not be delivered now is
// tried again after PushRetryFirst, doubling up to PushRetryMax, until the
// notification is PushTTL old.
const (
	// PushRetryEvery is how often the running server replays the queue.
	PushRetryEvery = 30 * time.Second
	pushRetryFirst = 30 * time.Second
	pushRetryMax   = 15 * time.Minute
	// pushRetryGrace: a delivery left pending without a next turn is replayed
	// once its notification is this old. Until then the process that meant to
	// deliver it may still be at work.
	pushRetryGrace = 2 * time.Minute
	// barkStaleAfter: a Bark delivery still pending this long after its
	// notification was made never got its result written (the process that
	// sent it is gone) and is recorded as failed.
	barkStaleAfter = 10 * time.Minute
	pushBatch      = 200
	// pushBudget bounds the first push attempts of one notification: each
	// subscription that is not reached in time is left to the retry queue, so
	// that a push service that does not answer never holds the sender long.
	pushBudget = 10 * time.Second
)

var (
	errPushExpired = errors.New("push: not delivered within 24 hours")
	errBarkStale   = errors.New("bark: the process that sent it stopped before recording the result")
)

// ---- what the API shows ----

// PushInfo answers GET /api/notify/push: the key a browser subscribes with,
// the subscriptions, and the push-only proxy.
type PushInfo struct {
	PublicKey     string                 `json:"public_key"`
	Subscriptions []PushSubscriptionInfo `json:"subscriptions"`
	Proxy         PushProxyInfo          `json:"proxy"`
}

// PushSubscriptionInfo is a subscription as the settings page shows it. The
// endpoint is a capability URL, so only its host and its last four characters
// are given out.
type PushSubscriptionInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Client       string `json:"client,omitempty"`
	UserAgent    string `json:"user_agent,omitempty"`
	EndpointHint string `json:"endpoint_hint"`
	CreatedAt    int64  `json:"created_at"`           // milliseconds
	LastOkAt     int64  `json:"last_ok_at,omitempty"` // milliseconds; 0 until the first accepted push
	LastError    string `json:"last_error,omitempty"`
}

// PushProxyInfo is the push-only proxy as it may be shown.
type PushProxyInfo struct {
	Configured bool   `json:"configured"`
	Masked     string `json:"masked,omitempty"` // the address, any user name and password hidden
}

// PushKeys are the encryption keys of a subscription, as the browser gave them.
type PushKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// PushSaveRequest is the body of POST /api/notify/push. It does one of three
// things: add or refresh a subscription (Endpoint and Keys), rename one (ID
// and Name), or set the push-only proxy (Proxy).
type PushSaveRequest struct {
	Endpoint string    `json:"endpoint,omitempty"`
	Keys     *PushKeys `json:"keys,omitempty"`
	// Name is what the lists call the device; Client and UserAgent describe
	// the browser that subscribed.
	Name      string `json:"name,omitempty"`
	Client    string `json:"client,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	// ReplaceEndpoint is the subscription this one takes over, as after a
	// pushsubscriptionchange; it is removed.
	ReplaceEndpoint string `json:"replace_endpoint,omitempty"`
	// ID with Name renames that subscription.
	ID string `json:"id,omitempty"`
	// Proxy sets the push-only proxy; "" clears it.
	Proxy *string `json:"proxy,omitempty"`
}

const (
	maxPushName    = 64
	maxPushClient  = 80
	maxPushAgent   = 512
	maxPushDefault = "未命名设备"
)

// endpointHint names a subscription's endpoint without giving it away: the
// host, and the last four characters of the rest.
func endpointHint(endpoint string) string {
	host := "…"
	if u, err := url.Parse(endpoint); err == nil && u.Host != "" {
		host = u.Host
	}
	tail := strings.TrimRight(endpoint, "/")
	return host + "/…" + tail[max(0, len(tail)-4):]
}

// maskProxy is a proxy's address with the user name and password, if any,
// replaced by "***".
func maskProxy(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "***"
	}
	if u.User != nil {
		return u.Scheme + "://***@" + u.Host
	}
	return u.Scheme + "://" + u.Host
}

// validPushProxy accepts an http, https or socks5 proxy given as a bare address.
func validPushProxy(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return false
	}
	return (u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == ""
}

// cut keeps at most max characters of s, whole characters only.
func cut(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func pushInfoOf(row store.PushSubscription) PushSubscriptionInfo {
	return PushSubscriptionInfo{
		ID: row.ID, Name: row.Name, Client: row.Client, UserAgent: row.UserAgent,
		EndpointHint: endpointHint(row.Endpoint), CreatedAt: row.CreatedAt * 1000,
		LastOkAt: row.LastOkAt * 1000, LastError: row.LastError,
	}
}

// vapid returns the application server key pair, making and storing it the
// first time it is needed. The pair is made inside one write transaction, so
// two first requests cannot each make a pair and leave a browser subscribed to
// the one that was not kept.
func (s *NotifyService) vapid(ctx context.Context) (priv, pub string, err error) {
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		p, okP, err := tx.Setting(ctx, settingVapidPriv)
		if err != nil {
			return storeErr(err, "failed to read the Web Push keys")
		}
		k, okK, err := tx.Setting(ctx, settingVapidPub)
		if err != nil {
			return storeErr(err, "failed to read the Web Push keys")
		}
		if okP && okK && p != "" && k != "" {
			priv, pub = p, k
			return nil
		}
		generated, public, err := webpush.GenerateVAPIDKeys()
		if err != nil {
			return herr.Wrap(err, "internal", "could not make the Web Push key pair", "")
		}
		for k, v := range map[string]string{settingVapidPriv: generated, settingVapidPub: public} {
			if err := tx.PutSetting(ctx, k, v); err != nil {
				return storeErr(err, "failed to store the Web Push keys")
			}
		}
		priv, pub = generated, public
		return nil
	})
	return priv, pub, err
}

// pushProxy is the push-only proxy as the user entered it; "" when there is none.
func (s *NotifyService) pushProxy(ctx context.Context) (string, error) {
	raw, _, err := s.d.Store.GetSetting(ctx, settingPushProxy)
	if err != nil {
		return "", storeErr(err, "failed to read the push proxy")
	}
	return strings.TrimSpace(raw), nil
}

// pushOptions is what every push of one send needs from the settings.
func (s *NotifyService) pushOptions(ctx context.Context) (outlet.PushOptions, error) {
	priv, pub, err := s.vapid(ctx)
	if err != nil {
		return outlet.PushOptions{}, err
	}
	proxy, err := s.pushProxy(ctx)
	if err != nil {
		return outlet.PushOptions{}, err
	}
	return outlet.PushOptions{VAPIDPublicKey: pub, VAPIDPrivateKey: priv, Subscriber: PushSubject, Proxy: proxy}, nil
}

// subscriptions lists every subscription, newest first.
func (s *NotifyService) subscriptions(ctx context.Context) ([]store.PushSubscription, error) {
	subs, err := s.d.Store.Reads().ListPushSubscriptions(ctx)
	if err != nil {
		return nil, storeErr(err, "failed to read the Web Push subscriptions")
	}
	return subs, nil
}

// PushInfo returns the key to subscribe with, the subscriptions and the proxy
// setting. The private key and the endpoints are left out.
func (s *NotifyService) PushInfo(ctx context.Context) (PushInfo, error) {
	_, pub, err := s.vapid(ctx)
	if err != nil {
		return PushInfo{}, err
	}
	subs, err := s.subscriptions(ctx)
	if err != nil {
		return PushInfo{}, err
	}
	proxy, err := s.pushProxy(ctx)
	if err != nil {
		return PushInfo{}, err
	}
	info := PushInfo{
		PublicKey:     pub,
		Subscriptions: make([]PushSubscriptionInfo, 0, len(subs)),
		Proxy:         PushProxyInfo{Configured: proxy != "", Masked: maskProxy(proxy)},
	}
	if !info.Proxy.Configured {
		info.Proxy.Masked = ""
	}
	for _, sub := range subs {
		info.Subscriptions = append(info.Subscriptions, pushInfoOf(sub))
	}
	return info, nil
}

// SavePush handles POST /api/notify/push. created is true when a subscription
// was added rather than changed, which the caller answers with 201.
func (s *NotifyService) SavePush(ctx context.Context, req PushSaveRequest) (info PushInfo, created bool, err error) {
	endpoint := strings.TrimSpace(req.Endpoint)
	switch {
	case req.Proxy != nil && endpoint == "" && req.ID == "":
		err = s.setPushProxy(ctx, *req.Proxy)
	case endpoint != "" && req.ID == "" && req.Proxy == nil:
		created, err = s.saveSubscription(ctx, req)
	case req.ID != "" && endpoint == "" && req.Proxy == nil && req.Keys == nil:
		err = s.renamePush(ctx, req.ID, req.Name)
	default:
		err = herr.New("invalid_argument", "send a subscription (endpoint and keys), a rename (id and name) or the proxy (proxy), one at a time",
			`example: {"endpoint":"https://push.example/…","keys":{"p256dh":"…","auth":"…"},"name":"Chrome · macOS"}`)
	}
	if err != nil {
		return PushInfo{}, false, err
	}
	info, err = s.PushInfo(ctx)
	return info, created, err
}

// saveSubscription stores a new subscription, or refreshes the one with the
// same endpoint keeping its id and history.
func (s *NotifyService) saveSubscription(ctx context.Context, req PushSaveRequest) (created bool, err error) {
	endpoint := strings.TrimSpace(req.Endpoint)
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(endpoint) > 2048 {
		return false, herr.New("invalid_argument", "endpoint must be the URL of a push service", "pass the subscription's endpoint exactly as the browser gave it")
	}
	if req.Keys == nil {
		return false, herr.New("invalid_argument", "keys are required with an endpoint", `send keys.p256dh and keys.auth as the browser's PushSubscription gave them`)
	}
	if err := outlet.ValidPushKeys(req.Keys.P256dh, req.Keys.Auth); err != nil {
		return false, herr.New("invalid_argument", err.Error(), "send keys.p256dh and keys.auth as the browser's PushSubscription gave them")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = i18n.T(resolveLocale(ctx, s.d.Store.Reads()), "notify.push.unnamed")
	}
	if utf8.RuneCountInString(name) > maxPushName {
		return false, herr.New("invalid_argument", fmt.Sprintf("a device name is limited to %d characters", maxPushName), "shorten the name")
	}
	row := store.PushSubscription{
		ID: newPushID(), Endpoint: endpoint, P256dh: req.Keys.P256dh, Auth: req.Keys.Auth,
		Name: name, Client: cut(strings.TrimSpace(req.Client), maxPushClient), UserAgent: cut(strings.TrimSpace(req.UserAgent), maxPushAgent),
		CreatedAt: s.d.Now().Unix(),
	}
	err = s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		_, inserted, err := tx.PutPushSubscription(ctx, row, strings.TrimSpace(req.ReplaceEndpoint))
		if err != nil {
			return storeErr(err, "failed to store the subscription")
		}
		created = inserted
		return nil
	})
	return created, err
}

// renamePush gives a subscription the name the lists show.
func (s *NotifyService) renamePush(ctx context.Context, id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxPushName {
		return herr.New("invalid_argument", fmt.Sprintf("a device name of 1 to %d characters is required", maxPushName), `send {"id":"sub_…","name":"客厅 iPad"}`)
	}
	err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		return tx.RenamePushSubscription(ctx, id, name)
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return herr.New("subscription_not_found", "no Web Push subscription with id "+id, "GET /api/notify/push lists the subscriptions")
	}
	return storeErr(err, "failed to rename the subscription")
}

// setPushProxy stores the push-only proxy; "" clears it.
func (s *NotifyService) setPushProxy(ctx context.Context, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw != "" && !validPushProxy(raw) {
		return herr.New("invalid_argument", "the proxy must be an http, https or socks5 address",
			"e.g. http://192.168.1.2:7890 or socks5://127.0.0.1:1080; an empty string clears it")
	}
	if err := s.d.Store.SetSetting(ctx, settingPushProxy, raw); err != nil {
		return storeErr(err, "failed to save the push proxy")
	}
	return nil
}

// RemovePush deletes a subscription by id; the deliveries still waiting for it go with it.
func (s *NotifyService) RemovePush(ctx context.Context, id string) error {
	err := s.d.Store.RemovePushSubscription(ctx, id)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return herr.New("subscription_not_found", "no Web Push subscription with id "+id, "GET /api/notify/push lists the subscriptions")
	}
	return storeErr(err, "failed to remove the subscription")
}

// newPushID returns "sub_" plus 10 base32 characters.
func newPushID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	return "sub_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:]))
}

// ---- sending ----

// backoff is how long the queue waits after the given number of failed attempts.
func backoff(attempts int) time.Duration {
	if attempts < 1 {
		attempts = 1
	}
	// Six attempts reach the maximum; a shift that kept growing would overflow.
	if attempts >= 12 {
		return pushRetryMax
	}
	return min(pushRetryFirst<<(attempts-1), pushRetryMax)
}

// urgency is the Urgency header for a level. Only what the user asked to be
// urgent is high; everything else, a quiet-hours downgrade included, is
// normal, which no power saving defers for long.
func urgency(level string) webpush.Urgency {
	if level == "timeSensitive" || level == "critical" {
		return webpush.UrgencyHigh
	}
	return webpush.UrgencyNormal
}

// pushOutcome is how one attempt on one subscription ended.
type pushOutcome struct {
	// status is ok, failed, or pending while the queue will try again.
	status string
	// gone: the push service no longer knows the subscription.
	gone bool
	// wait is how long the next attempt is to wait, for pending.
	wait time.Duration
	err  error
}

// tryPush makes one attempt on one subscription. attempt is its number;
// createdAt is the notification's, in seconds, and bounds the TTL (0 for a
// test push that is not in the history).
func (s *NotifyService) tryPush(ctx context.Context, o outlet.PushOptions, sub outlet.PushSubscription, m outlet.Message, attempt int, createdAt int64) pushOutcome {
	ttl := int(PushTTL / time.Second)
	if createdAt != 0 {
		ttl -= int(s.d.Now().Unix() - createdAt)
	}
	if ttl <= 0 {
		return pushOutcome{status: "failed", err: errPushExpired}
	}
	o.TTL, o.Urgency = ttl, urgency(m.Level)
	err := s.d.Push.Push(ctx, sub, m, o)
	if err == nil {
		return pushOutcome{status: "ok"}
	}
	out := pushOutcome{status: "failed", err: outlet.AsPushError(err)}
	pe := out.err.(*outlet.PushError)
	switch pe.Action {
	case outlet.PushGone:
		out.gone = true
	case outlet.PushThrottle, outlet.PushRetry:
		out.status, out.wait = "pending", pe.RetryAfter
		if out.wait <= 0 {
			out.wait = backoff(attempt)
		}
	}
	return out
}

func (out pushOutcome) result(name string, attempts int) DeliveryResult {
	r := DeliveryResult{Device: name, Status: out.status, Attempts: attempts}
	if out.err != nil {
		r.Error = out.err.Error()
	}
	return r
}

// writeBack records one attempt on its delivery row and its subscription. A
// subscription that is gone is removed, with the delivery and the others of
// it still waiting: there is nothing left to deliver to, so that is no
// failure of the outlet.
func (s *NotifyService) writeBack(ctx context.Context, deliveryID int64, subID string, out pushOutcome, attempts int) error {
	now := s.d.Now().Unix()
	if out.gone {
		return s.d.Store.ForgetPushSubscription(ctx, subID, deliveryID)
	}
	u := store.DeliveryUpdate{ID: deliveryID, Status: out.status, Attempts: attempts}
	switch out.status {
	case "ok":
		u.DeliveredAt = now
	case "pending":
		u.NextAttemptAt = now + int64(out.wait/time.Second)
	}
	if out.err != nil {
		u.Error = out.err.Error()
	}
	return s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		if err := tx.SetDeliveryResult(ctx, u); err != nil {
			return err
		}
		if out.status == "ok" {
			return tx.SetPushOutcome(ctx, subID, now, "")
		}
		return tx.SetPushOutcome(ctx, subID, 0, u.Error)
	})
}

// pushRows tries each subscription once and writes every outcome back. It
// stops trying once the budget is spent and leaves the rest for the retry
// queue, so that one notification's first attempts never hold its sender for
// long. ids are the delivery rows, in the order of subs.
func (s *NotifyService) pushRows(ctx context.Context, o outlet.PushOptions, subs []store.PushSubscription, ids []int64, m outlet.Message, createdAt int64) ([]DeliveryResult, error) {
	budget, cancel := context.WithTimeout(ctx, s.pushBudget())
	defer cancel()
	results := make([]DeliveryResult, 0, len(subs))
	var firstErr error
	for i, sub := range subs {
		// Past the budget nothing is tried: the row keeps waiting for the queue.
		out, attempt := pushOutcome{status: "pending", wait: backoff(0), err: errNotTried}, 0
		if budget.Err() == nil {
			out, attempt = s.tryPush(budget, o, outlet.PushSubscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, m, 1, createdAt), 1
		}
		results = append(results, out.result(sub.Name, attempt))
		if err := s.writeBack(context.WithoutCancel(budget), ids[i], sub.ID, out, attempt); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return results, firstErr
}

var errNotTried = errors.New("push: queued, the push service was not reached in time")

func (s *NotifyService) pushBudget() time.Duration {
	if s.d.PushBudget > 0 {
		return s.d.PushBudget
	}
	return pushBudget
}

// TestPush sends a test push to one subscription (id), or to every one when
// id is "". It bypasses quiet hours, is not recorded in the history and does
// not enter the retry queue; the subscription's last outcome is kept, so the
// list shows it.
func (s *NotifyService) TestPush(ctx context.Context, id string) ([]DeliveryResult, error) {
	subs, err := s.subscriptions(ctx)
	if err != nil {
		return nil, err
	}
	if id != "" {
		if subs = filterSub(subs, id); len(subs) == 0 {
			return nil, herr.New("subscription_not_found", "no Web Push subscription with id "+id, "GET /api/notify/push lists the subscriptions")
		}
	}
	if len(subs) == 0 {
		return nil, noOutlet()
	}
	o, err := s.pushOptions(ctx)
	if err != nil {
		return nil, err
	}
	budget, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.pushBudget())
	defer cancel()
	loc := resolveLocale(ctx, s.d.Store.Reads())
	m := outlet.Message{Title: i18n.T(loc, "notify.push.testTitle"), Body: i18n.T(loc, "notify.push.testBody"), Level: "active"}
	results := make([]DeliveryResult, 0, len(subs))
	for _, sub := range subs {
		out := pushOutcome{status: "failed", err: errNotTried}
		if budget.Err() == nil {
			if out = s.tryPush(budget, o, outlet.PushSubscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, m, 1, 0); out.status == "pending" {
				out.status = "failed" // nothing is queued for a test push
			}
		}
		results = append(results, out.result(sub.Name, 1))
		err := s.d.Store.WithTx(context.WithoutCancel(budget), func(tx *store.Tx) error {
			if out.gone {
				return tx.DeletePushSubscription(ctx, sub.ID)
			}
			if out.status == "ok" {
				return tx.SetPushOutcome(ctx, sub.ID, s.d.Now().Unix(), "")
			}
			return tx.SetPushOutcome(ctx, sub.ID, 0, out.result(sub.Name, 1).Error)
		})
		if err != nil {
			return nil, storeErr(err, "failed to record the test push")
		}
	}
	return results, nil
}

func filterSub(subs []store.PushSubscription, id string) []store.PushSubscription {
	for _, sub := range subs {
		if sub.ID == id {
			return []store.PushSubscription{sub}
		}
	}
	return nil
}

// ---- the retry queue ----

// RetryDue is one turn of the retry queue. What has waited as long as it
// matters is given up on, then every Web Push delivery whose turn has come
// gets one more attempt, oldest first. It returns how many deliveries ended
// (delivered, failed or dropped), which is what can change what the bell shows.
func (s *NotifyService) RetryDue(ctx context.Context) (ended int, err error) {
	st := s.d.Store
	r := st.Reads()
	now := s.d.Now().Unix()
	expired, err := st.ExpirePending(ctx, now-int64(PushTTL/time.Second), now-int64(barkStaleAfter/time.Second), errPushExpired.Error(), errBarkStale.Error())
	ended = int(expired)
	if err != nil {
		return ended, storeErr(err, "failed to expire waiting deliveries")
	}
	rows, err := r.DuePushDeliveries(ctx, now, int64(pushRetryGrace/time.Second), pushBatch)
	if err != nil {
		return ended, storeErr(err, "failed to read the push retry queue")
	}
	if len(rows) == 0 {
		return ended, nil
	}
	o, err := s.pushOptions(ctx)
	if err != nil {
		return ended, err
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return ended, nil // stopping: the rest keeps its turn for the next start
		}
		sub, err := r.GetPushSubscription(ctx, row.SubscriptionID)
		if errors.Is(err, store.ErrNotFound) {
			// Removed meanwhile: nothing is left to deliver to.
			if err := st.DropDelivery(ctx, row.DeliveryID); err != nil {
				return ended, storeErr(err, "failed to drop a delivery")
			}
			ended++
			continue
		}
		if err != nil {
			return ended, storeErr(err, "failed to read a subscription")
		}
		m := outlet.Message{ID: row.NotificationID, Title: row.Title, Body: row.Body, Level: row.Level, URL: row.URL}
		attempt := row.Attempts + 1
		out := s.tryPush(ctx, o, outlet.PushSubscription{Endpoint: sub.Endpoint, P256dh: sub.P256dh, Auth: sub.Auth}, m, attempt, row.CreatedAt)
		if err := s.writeBack(context.WithoutCancel(ctx), row.DeliveryID, sub.ID, out, attempt); err != nil {
			return ended, storeErr(err, "failed to record a retried delivery")
		}
		if out.status != "pending" {
			ended++
		}
	}
	return ended, nil
}

// notificationEvent is what makes the bell refetch: the newest notification id and how many are unread.
func (s *NotifyService) notificationEvent(ctx context.Context) (Event, error) {
	r := s.d.Store.Reads()
	maxID, err := r.MaxNotificationID(ctx)
	if err != nil {
		return Event{}, storeErr(err, "failed to read the newest notification")
	}
	seen, err := seenID(ctx, r)
	if err != nil {
		return Event{}, err
	}
	unread, err := r.CountNotificationsAfter(ctx, seen)
	if err != nil {
		return Event{}, storeErr(err, "failed to count unread notifications")
	}
	return Event{Type: EventNotificationsChanged, Data: NotificationsChangedData{LatestID: maxID, Unread: unread}}, nil
}

// PushRetry replays the retry queue of the running server: once at start (a
// restart carries on where the last process stopped) and then every `every`.
// When a replay ended a delivery, the event is published so that an open bell
// shows it.
type PushRetry struct {
	n     *NotifyService
	every time.Duration
}

// NewPushRetry builds one; every 0 means PushRetryEvery.
func NewPushRetry(n *NotifyService, every time.Duration) *PushRetry {
	if every <= 0 {
		every = PushRetryEvery
	}
	return &PushRetry{n: n, every: every}
}

// Run replays until ctx ends. A failed turn is logged and tried again on the next.
func (q *PushRetry) Run(ctx context.Context, bus *EventBus) error {
	t := time.NewTicker(q.every)
	defer t.Stop()
	for {
		ended, err := q.n.RetryDue(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			slog.Warn("push retry turn failed", "err", err)
		case ended > 0 && bus != nil:
			if e, err := q.n.notificationEvent(context.WithoutCancel(ctx)); err == nil {
				bus.Publish(e)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
