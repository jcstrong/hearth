package outlet

import (
	"context"
	"crypto/elliptic"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// Web Push (RFC 8030): the browser's push service is where a notification is
// posted to, encrypted for that one subscription (RFC 8291) and signed with the
// server's VAPID key.

// PushSubscription is what a browser handed Hearth to reach it. All three
// values are secrets: the endpoint must not be logged or handed out, and the
// keys never leave the outlet.
type PushSubscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// PushOptions is what one push needs besides the subscription.
type PushOptions struct {
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	// Subscriber is the contact in the VAPID token, an HTTPS address.
	Subscriber string
	// Proxy is the push-only proxy as the user entered it; "" means only what
	// the proxy environment variables ask for.
	Proxy string
	// TTL is how many seconds the push service keeps the message for a device
	// that is offline.
	TTL int
	// Urgency is the Urgency header: webpush.UrgencyHigh or UrgencyNormal.
	Urgency webpush.Urgency
}

// Pusher sends one message to one Web Push subscription. The error is a
// *PushError.
type Pusher interface {
	Push(ctx context.Context, s PushSubscription, m Message, o PushOptions) error
}

// PushAction is what a failed push means for the caller.
type PushAction int

const (
	// PushRetry: the push service was down or could not be reached, so another
	// attempt later may well succeed.
	PushRetry PushAction = iota
	// PushGone: the push service no longer knows the subscription (404, 410).
	PushGone
	// PushThrottle: the push service is rate limiting (429) and said when to
	// come back.
	PushThrottle
	// PushReject: the same request would be refused again.
	PushReject
)

// PushError is a push that was not accepted. Status is the push service's
// answer, 0 when the request could not be made or encrypted. The text never
// contains the endpoint.
type PushError struct {
	Action     PushAction
	Status     int
	RetryAfter time.Duration
	err        error
}

func (e *PushError) Error() string { return e.err.Error() }
func (e *PushError) Unwrap() error { return e.err }

// AsPushError reads err as a *PushError. Anything else, from a Pusher that
// does not say, counts as a failure to reach the push service.
func AsPushError(err error) *PushError {
	var pe *PushError
	if errors.As(err, &pe) {
		return pe
	}
	return &PushError{Action: PushRetry, err: err}
}

// answer classifies what a push service answered.
func answer(status int, retryAfter time.Duration, reason string) *PushError {
	text := fmt.Sprintf("push service answered HTTP %d", status)
	if reason != "" {
		text += ": " + reason
	}
	e := &PushError{Status: status, RetryAfter: retryAfter, err: errors.New(text)}
	switch {
	case status == http.StatusNotFound || status == http.StatusGone:
		e.Action = PushGone
	case status == http.StatusTooManyRequests:
		e.Action = PushThrottle
	case status == http.StatusForbidden || status >= 500:
		e.Action = PushRetry
	default:
		e.Action = PushReject
	}
	return e
}

// PushRefused is the error of a push service's answer with that status,
// classified as Push classifies it; a Pusher standing in for the outlet uses it.
func PushRefused(status int, retryAfter time.Duration, reason string) *PushError {
	return answer(status, retryAfter, reason)
}

// fallsBack says whether a refusal may be the connection's doing, so that the
// other route is worth a try: the service was not reached properly, refuses
// the caller's network (403, as FCM does from where it is not available) or
// is busy. A 404, 410 or malformed request is the same on every route.
func fallsBack(status int) bool {
	return status == http.StatusForbidden || status == http.StatusTooManyRequests || status >= 500
}

// PushHTTPTimeout bounds one request to a push service.
const PushHTTPTimeout = 10 * time.Second

// A push record is at most webpush.MaxRecordSize bytes: an 86-byte header
// (salt, record size, key length, the sender's public key) around a
// ciphertext of the plaintext, one delimiter byte and the 16-byte tag. What is
// left is the room the payload proper may take.
const (
	pushHeader = 16 + 4 + 1 + 65
	pushOver   = pushHeader + 16 + 1

	// fcmHost is where Chrome and Android deliver; from mainland China it is
	// only reachable through a proxy.
	fcmHost = "fcm.googleapis.com"
	// pushSmallRecord is the second try after a 413: well under every limit a
	// push service is known to apply.
	pushSmallRecord = 2048
)

// routeEnv is the route that follows HTTPS_PROXY and the like. The empty route
// is a direct connection; any other route is the URL of the push-only proxy.
const routeEnv = "env"

// How a route connects, for the error text when no connection got an answer.
const (
	routeDirect    = "direct"
	routeEnvProxy  = "env-proxy"
	routeProxy     = "proxy"
	routeAutoProxy = "auto-proxy"
	autoRoutePref  = "auto:"
)

const directProbeWhenAutoCap = 3500 * time.Millisecond

// pushRoutes lists the connections to try for an endpoint, the preferred one
// first. Without a push proxy there is one route and the environment decides.
// With one, FCM goes through the proxy first and falls back to a direct
// connection; every other service connects directly first and falls back to
// the proxy.
func pushRoutes(endpoint, proxy string) []string {
	if proxy == "" {
		return []string{routeEnv}
	}
	if u, err := url.Parse(endpoint); err == nil && strings.EqualFold(u.Hostname(), fcmHost) {
		return []string{proxy, ""}
	}
	return []string{"", proxy}
}

// routeKind is what a route connects through, and the proxy's scheme://host
// when one is in use: never its user name or password.
func (w *WebPush) routeKind(route, endpoint string) (kind, proxy string) {
	if strings.HasPrefix(route, autoRoutePref) {
		raw := strings.TrimPrefix(route, autoRoutePref)
		if u, err := url.Parse(raw); err == nil {
			return routeAutoProxy, u.Scheme + "://" + u.Host
		}
		return routeAutoProxy, ""
	}
	if route != routeEnv {
		if route == "" {
			return routeDirect, ""
		}
		if u, err := url.Parse(route); err == nil {
			return routeProxy, u.Scheme + "://" + u.Host
		}
		return routeProxy, ""
	}
	if p := w.envProxyFor(endpoint); p != nil {
		return routeEnvProxy, p.Scheme + "://" + p.Host
	}
	return routeDirect, ""
}

// envProxyFor is the proxy the environment gives for endpoint, nil for none.
func (w *WebPush) envProxyFor(endpoint string) *url.URL {
	req := &http.Request{URL: &url.URL{}}
	if u, err := url.Parse(endpoint); err == nil {
		req.URL, req.Host = u, u.Host
	}
	p, err := w.envProxy()(req)
	if err != nil {
		return nil
	}
	return p
}

func (w *WebPush) envProxy() func(*http.Request) (*url.URL, error) {
	if w.EnvProxy != nil {
		return w.EnvProxy
	}
	return http.ProxyFromEnvironment
}

// routeOutcome is how one connection ended when no connection got the push
// through: what it went through, and either the error that stopped it or
// what the push service answered on it.
type routeOutcome struct {
	route    string
	cause    string // set when nothing came back
	answered string // set when the push service refused
}

// unreached is the error of a push that got no answer on the last connection
// tried. It says how each connection went and what to do about it: a push
// that gets nowhere is nearly always a proxy that is down or a push service
// this machine cannot reach, and the transport's own error names neither the
// proxy nor whether a push proxy or the environment provided it.
func (w *WebPush) unreached(outcomes []routeOutcome, endpoint string) *PushError {
	parts := make([]string, 0, len(outcomes))
	seen := map[string]bool{}
	for _, o := range outcomes {
		kind, proxy := w.routeKind(o.route, endpoint)
		seen[kind] = true
		var via string
		switch kind {
		case routeProxy:
			via = "through the push proxy " + proxy
		case routeAutoProxy:
			via = "through the auto-discovered local proxy " + proxy
		case routeEnvProxy:
			via = "through the proxy given by HTTPS_PROXY (" + proxy + ")"
		default:
			via = "directly, without a proxy"
		}
		what := o.answered
		if o.cause != "" {
			what = strings.TrimPrefix(o.cause, "push could not be sent: ")
		}
		parts = append(parts, via+": "+what)
	}
	var hint string
	switch {
	case len(seen) == 1 && seen[routeDirect]:
		hint = "Check that this machine can reach the push service; where it is blocked, give hearth serve an HTTPS_PROXY or set a push proxy via POST /api/notify/push."
	case len(seen) == 1 && seen[routeEnvProxy]:
		hint = "Check that this proxy is running and that this machine can reach it; to connect directly instead, take HTTPS_PROXY from hearth serve's environment (NO_PROXY works as well)."
	case seen[routeProxy]:
		hint = "Check that this machine can reach the push proxy and the push service itself; to clear the push proxy and connect directly, POST {\"proxy\":\"\"} to /api/notify/push."
	case seen[routeAutoProxy]:
		hint = "Hearth tried auto-discovered local proxies after direct delivery failed, but none reached the push service; open Settings > Diagnostics to probe proxies or set a fixed push proxy."
	default:
		hint = "Check that this machine can reach the push proxy and the push service itself."
	}
	return &PushError{Action: PushRetry, err: errors.New("the push service did not take the push: " + strings.Join(parts, "; then ") + ". " + hint)}
}

func newTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	return &http.Transport{
		Proxy:                 proxy,
		DialContext:           (&net.Dialer{Timeout: PushHTTPTimeout, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   PushHTTPTimeout,
		ExpectContinueTimeout: time.Second,
	}
}

// WebPush is the Web Push outlet. The zero value is ready to use.
type WebPush struct {
	// HTTP returns the client for a route (tests); nil uses clients with
	// PushHTTPTimeout.
	HTTP func(route string) *http.Client
	// EnvProxy says which proxy the environment gives for a request (tests);
	// nil is http.ProxyFromEnvironment.
	EnvProxy func(*http.Request) (*url.URL, error)
	// DiscoverProxies discovers local proxy URLs when direct push delivery
	// fails and no explicit/env proxy is configured. Left nil in zero-value
	// instances so unit tests never scan host ports unless wired explicitly.
	DiscoverProxies func(context.Context) []string
	// ProbeTimeout bounds each connectivity check in Probe (defaults to 4s).
	ProbeTimeout time.Duration

	mu          sync.Mutex
	clients     map[string]*http.Client
	healedProxy string
}

// HealedProxy returns the last local proxy URL that delivered a Web Push
// automatically after direct connection failed, or "" if none is cached.
func (w *WebPush) HealedProxy() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.healedProxy
}

func (w *WebPush) setHealedProxy(proxy string) {
	w.mu.Lock()
	w.healedProxy = proxy
	w.mu.Unlock()
}

func (w *WebPush) clearHealedProxy(proxy string) {
	w.mu.Lock()
	if w.healedProxy == proxy {
		w.healedProxy = ""
	}
	w.mu.Unlock()
}

func (w *WebPush) client(route string) (*http.Client, error) {
	rawRoute := strings.TrimPrefix(route, autoRoutePref)
	if w.HTTP != nil {
		return w.HTTP(rawRoute), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if c, ok := w.clients[rawRoute]; ok {
		return c, nil
	}
	tr := newTransport(nil)
	switch rawRoute {
	case routeEnv:
		tr.Proxy = w.envProxy()
	case "":
	default:
		u, err := url.Parse(rawRoute)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("the push proxy is not a usable URL")
		}
		tr.Proxy = http.ProxyURL(u)
	}
	c := &http.Client{Timeout: PushHTTPTimeout, Transport: tr}
	if w.clients == nil {
		w.clients = map[string]*http.Client{}
	}
	w.clients[rawRoute] = c
	return c, nil
}

// Push posts one message to one subscription. On a 413 the message is cut
// again and sent once more; on the way, see pushRoutes, a second connection is
// tried when the first one could not get the push service to take the request.
func (w *WebPush) Push(ctx context.Context, s PushSubscription, m Message, o PushOptions) error {
	full, err := fitPush(m, int(webpush.MaxRecordSize)-pushOver)
	if err != nil {
		return &PushError{Action: PushReject, err: err}
	}
	small, err := fitPush(m, pushSmallRecord-pushOver)
	if err != nil {
		return &PushError{Action: PushReject, err: err}
	}
	sub := &webpush.Subscription{Endpoint: s.Endpoint, Keys: webpush.Keys{Auth: s.Auth, P256dh: s.P256dh}}

	var last *PushError
	var outcomes []routeOutcome // how each connection ended, for the error when none got through
	shrunk := false             // a 413 was had: later routes start with the small record
	tryRoute := func(tryCtx context.Context, route string) (done bool, fatal *PushError) {
		record, payload := webpush.MaxRecordSize, full
		if shrunk {
			record, payload = pushSmallRecord, small
		}
		status, retryAfter, reason, perr := w.attempt(tryCtx, route, sub, payload, record, o, s.Endpoint)
		if perr != nil {
			last = perr
			outcomes = append(outcomes, routeOutcome{route: route, cause: perr.Error()})
			return false, nil
		}
		if status == http.StatusRequestEntityTooLarge && !shrunk {
			shrunk = true
			record, payload = pushSmallRecord, small
			status, retryAfter, reason, perr = w.attempt(tryCtx, route, sub, payload, record, o, s.Endpoint)
			if perr != nil {
				last = perr
				outcomes = append(outcomes, routeOutcome{route: route, cause: perr.Error()})
				return false, nil
			}
		}
		if status >= 200 && status < 300 {
			if strings.HasPrefix(route, autoRoutePref) {
				w.setHealedProxy(strings.TrimPrefix(route, autoRoutePref))
			}
			return true, nil
		}
		last = answer(status, retryAfter, reason)
		outcomes = append(outcomes, routeOutcome{route: route, answered: last.Error()})
		if !fallsBack(status) {
			return false, last
		}
		return false, nil
	}

	autoEligible := o.Proxy == "" && w.DiscoverProxies != nil && w.envProxyFor(s.Endpoint) == nil
	if !autoEligible {
		for _, route := range pushRoutes(s.Endpoint, o.Proxy) {
			done, fatal := tryRoute(ctx, route)
			if done {
				return nil
			}
			if fatal != nil {
				return fatal
			}
		}
	} else {
		tried := map[string]bool{}
		if healed := w.HealedProxy(); healed != "" {
			tried[healed] = true
			done, fatal := tryRoute(ctx, autoRoutePref+healed)
			if done {
				return nil
			}
			if fatal != nil {
				return fatal
			}
			w.clearHealedProxy(healed)
		}
		// Cap direct connection time so a blocked endpoint still leaves budget for
		// auto-discovered local proxies within pushBudget.
		directCtx, cancelDirect := context.WithTimeout(ctx, directProbeWhenAutoCap)
		done, fatal := tryRoute(directCtx, routeEnv)
		cancelDirect()
		if done {
			return nil
		}
		if fatal != nil {
			return fatal
		}
		if ctx.Err() == nil {
			cands := w.DiscoverProxies(ctx)
			triedNew := 0
			for _, p := range cands {
				if p == "" || tried[p] {
					continue
				}
				tried[p] = true
				triedNew++
				done, fatal := tryRoute(ctx, autoRoutePref+p)
				if done {
					return nil
				}
				if fatal != nil {
					return fatal
				}
				if triedNew >= 3 || ctx.Err() != nil {
					break
				}
			}
		}
	}
	// Nothing was answered on the last connection: say what was tried and
	// what to do, instead of the transport's own words.
	if last != nil && last.Action == PushRetry && last.Status == 0 && len(outcomes) > 0 && outcomes[len(outcomes)-1].cause != "" {
		return w.unreached(outcomes, s.Endpoint)
	}
	return last
}

// PushProbeTarget is one push service reachability result over one route.
type PushProbeTarget struct {
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	OK        bool   `json:"ok"`
	Status    int    `json:"status,omitempty"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
	Error     string `json:"error,omitempty"`
}

// PushProbeRoute summarizes push service reachability through one route.
type PushProbeRoute struct {
	Kind    string            `json:"kind"` // direct | env | configured | auto
	Proxy   string            `json:"proxy,omitempty"`
	Label   string            `json:"label"`
	OK      bool              `json:"ok"`
	Targets []PushProbeTarget `json:"targets"`
}

// PushProbeReport is the active connectivity probe result returned by Probe.
type PushProbeReport struct {
	CheckedAt        int64            `json:"checked_at"`
	ConfiguredProxy  string           `json:"configured_proxy,omitempty"`
	HealedProxy      string           `json:"healed_proxy,omitempty"`
	RecommendedProxy string           `json:"recommended_proxy,omitempty"`
	Discovered       []string         `json:"discovered,omitempty"`
	Routes           []PushProbeRoute `json:"routes"`
}

var defaultProbeEndpoints = []struct {
	Name     string
	Endpoint string
}{
	{Name: "FCM (Chrome / Android)", Endpoint: "https://fcm.googleapis.com"},
	{Name: "Apple (Safari / iOS)", Endpoint: "https://web.push.apple.com"},
	{Name: "Mozilla (Firefox)", Endpoint: "https://updates.push.services.mozilla.com"},
}

// Probe tests TLS/HTTP reachability to major Web Push endpoints over direct,
// environment, configured, and auto-discovered local proxy routes.
func (w *WebPush) Probe(ctx context.Context, configuredProxy string) PushProbeReport {
	timeout := w.ProbeTimeout
	if timeout <= 0 {
		timeout = 4 * time.Second
	}
	rep := PushProbeReport{
		CheckedAt:       time.Now().UnixMilli(),
		ConfiguredProxy: sanitizeProxyDisplay(configuredProxy),
		HealedProxy:     sanitizeProxyDisplay(w.HealedProxy()),
	}

	type routePlan struct {
		kind  string
		route string
		proxy string
		label string
	}
	plans := []routePlan{
		{kind: "direct", route: "", label: "服务器直连（无代理）"},
	}
	seenProxy := map[string]bool{}
	if envURL := w.envProxyFor(defaultProbeEndpoints[0].Endpoint); envURL != nil {
		disp := envURL.Scheme + "://" + envURL.Host
		seenProxy[disp] = true
		plans = append(plans, routePlan{kind: "env", route: routeEnv, proxy: disp, label: "环境变量代理 (" + disp + ")"})
	}
	if configuredProxy != "" {
		disp := sanitizeProxyDisplay(configuredProxy)
		if disp != "" {
			seenProxy[disp] = true
		}
		plans = append(plans, routePlan{kind: "configured", route: configuredProxy, proxy: disp, label: "固定推送代理 (" + disp + ")"})
	}
	if w.DiscoverProxies != nil {
		disc := w.DiscoverProxies(ctx)
		for _, p := range disc {
			disp := sanitizeProxyDisplay(p)
			if disp == "" {
				continue
			}
			rep.Discovered = append(rep.Discovered, disp)
			if seenProxy[disp] {
				continue
			}
			seenProxy[disp] = true
			plans = append(plans, routePlan{kind: "auto", route: p, proxy: disp, label: "自动探测本地代理 (" + disp + ")"})
			if len(rep.Discovered) >= 4 {
				break
			}
		}
	}

	rep.Routes = make([]PushProbeRoute, len(plans))
	for i, pl := range plans {
		r := PushProbeRoute{
			Kind:    pl.kind,
			Proxy:   pl.proxy,
			Label:   pl.label,
			Targets: make([]PushProbeTarget, len(defaultProbeEndpoints)),
		}
		allOK := true
		fcmOK := false
		for j, ep := range defaultProbeEndpoints {
			tctx, cancel := context.WithTimeout(ctx, timeout)
			res := w.probeEndpoint(tctx, pl.route, ep.Name, ep.Endpoint)
			cancel()
			r.Targets[j] = res
			if !res.OK {
				allOK = false
			} else if j == 0 {
				fcmOK = true
			}
		}
		r.OK = allOK || fcmOK
		rep.Routes[i] = r
	}

	directFCMOK := len(rep.Routes) > 0 && len(rep.Routes[0].Targets) > 0 && rep.Routes[0].Targets[0].OK
	if !directFCMOK {
		for _, r := range rep.Routes[1:] {
			if len(r.Targets) > 0 && r.Targets[0].OK && r.Proxy != "" {
				if r.Kind == "auto" {
					rep.RecommendedProxy = r.Proxy
					break
				}
				if rep.RecommendedProxy == "" {
					rep.RecommendedProxy = r.Proxy
				}
			}
		}
	}
	return rep
}

func sanitizeProxyDisplay(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (w *WebPush) probeEndpoint(ctx context.Context, route, name, endpoint string) PushProbeTarget {
	start := time.Now()
	client, err := w.client(route)
	if err != nil {
		return PushProbeTarget{Name: name, Endpoint: endpoint, Error: err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, endpoint, nil)
	if err != nil {
		return PushProbeTarget{Name: name, Endpoint: endpoint, Error: err.Error()}
	}
	resp, err := client.Do(req)
	elapsed := time.Since(start).Milliseconds()
	if err != nil {
		return PushProbeTarget{Name: name, Endpoint: endpoint, LatencyMs: elapsed, Error: transportText(err, endpoint)}
	}
	_ = resp.Body.Close()
	ok := resp.StatusCode >= 100 && resp.StatusCode < 600
	return PushProbeTarget{Name: name, Endpoint: endpoint, OK: ok, Status: resp.StatusCode, LatencyMs: elapsed}
}

// attempt makes one request and reads the answer. perr is set when no answer
// came back; reason is the start of an error body, for the error text.
func (w *WebPush) attempt(ctx context.Context, route string, sub *webpush.Subscription, payload []byte, record uint32, o PushOptions, endpoint string) (
	status int, retryAfter time.Duration, reason string, perr *PushError) {
	client, err := w.client(route)
	if err != nil {
		return 0, 0, "", &PushError{Action: PushReject, err: err}
	}
	resp, err := webpush.SendNotificationWithContext(ctx, payload, sub, &webpush.Options{
		HTTPClient:      client,
		RecordSize:      record,
		Subscriber:      o.Subscriber,
		TTL:             o.TTL,
		Urgency:         o.Urgency,
		VAPIDPublicKey:  o.VAPIDPublicKey,
		VAPIDPrivateKey: o.VAPIDPrivateKey,
	})
	if err != nil {
		// Only a request that was made and failed is worth another try. An
		// error before that means the subscription's keys or the VAPID pair
		// cannot be used, and a malformed endpoint is a "parse" url.Error.
		var ue *url.Error
		switch {
		case errors.As(err, &ue) && ue.Op != "parse":
			return 0, 0, "", &PushError{Action: PushRetry, err: errors.New(transportText(err, endpoint))}
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return 0, 0, "", &PushError{Action: PushRetry, err: errors.New(transportText(err, endpoint))}
		}
		return 0, 0, "", &PushError{Action: PushReject, err: errors.New("push could not be prepared: " + scrub(err.Error(), endpoint))}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		return resp.StatusCode, 0, "", nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
	return resp.StatusCode, parseRetryAfter(resp.Header.Get("Retry-After")), scrub(strings.Join(strings.Fields(string(body)), " "), endpoint), nil
}

// transportText describes a failed request without the endpoint, which Go's
// error repeats in full.
func transportText(err error, endpoint string) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return "push could not be sent: " + scrub(err.Error(), endpoint)
}

// parseRetryAfter reads a Retry-After header, a number of seconds or an HTTP
// date; 0 when there is none or it cannot be read.
func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if secs, err := strconv.Atoi(v); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if at, err := http.ParseTime(v); err == nil {
		if d := time.Until(at); d > 0 {
			return d
		}
	}
	return 0
}

// ---- payload ----

// pushPayload is the JSON the service worker receives. ID is the
// notification's, so that a tap can open the bell on it; a test push that is
// not in the history carries 0.
type pushPayload struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

const ellipsis = "…"

// encode renders the payload with at most bodyRunes characters of the body; a
// body cut short ends in an ellipsis.
func encode(m Message, bodyRunes int) ([]byte, error) {
	p := pushPayload{ID: m.ID, Title: m.Title, Body: m.Body}
	if bodyRunes < utf8.RuneCountInString(m.Body) {
		p.Body = string([]rune(m.Body)[:bodyRunes]) + ellipsis
	}
	return json.Marshal(p)
}

// fitPush encodes the message in at most limit bytes. The body is cut at a
// character boundary, never in the middle of one; the whole text stays in the
// bell. Only a title too long to leave room for any body loses characters too.
func fitPush(m Message, limit int) ([]byte, error) {
	if limit < 64 {
		return nil, fmt.Errorf("push payload limit of %d bytes is too small", limit)
	}
	raw, err := encode(m, utf8.RuneCountInString(m.Body))
	if err != nil {
		return nil, err
	}
	if len(raw) <= limit {
		return raw, nil
	}
	// The longest prefix that fits: the encoding only grows with the prefix.
	lo, hi := 0, utf8.RuneCountInString(m.Body)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if b, err := encode(m, mid); err == nil && len(b) <= limit {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	raw, err = encode(m, lo)
	if err != nil || len(raw) <= limit {
		return raw, err
	}
	// Not even an empty body fits: shorten the title the same way.
	short := m
	title := func(n int) string {
		if n < utf8.RuneCountInString(m.Title) {
			return string([]rune(m.Title)[:n]) + ellipsis
		}
		return m.Title
	}
	lo, hi = 0, utf8.RuneCountInString(m.Title)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		short.Title = title(mid)
		if b, err := encode(short, 0); err == nil && len(b) <= limit {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	short.Title = title(lo)
	return encode(short, 0)
}

// ValidPushKeys checks the keys of a new subscription the way the outlet will
// use them: p256dh has to be a point on the P-256 curve and auth a key of
// reasonable size. Both may be base64 in either alphabet, with or without padding.
func ValidPushKeys(p256dh, auth string) error {
	point, err := decodeKey(p256dh)
	x, _ := elliptic.Unmarshal(elliptic.P256(), point)
	if err != nil || len(point) != 65 || x == nil {
		return errors.New("keys.p256dh is not the P-256 public key of the subscription")
	}
	key, err := decodeKey(auth)
	if err != nil || len(key) < 1 || len(key) > 256 {
		return errors.New("keys.auth is not a valid authentication secret")
	}
	return nil
}

// decodeKey is the library's reading of a subscription key: standard base64
// with padding added when missing, else the URL alphabet.
func decodeKey(key string) ([]byte, error) {
	if key == "" {
		return nil, errors.New("empty key")
	}
	if rem := len(key) % 4; rem != 0 {
		key += strings.Repeat("=", 4-rem)
	}
	b, err := base64.StdEncoding.DecodeString(key)
	if err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(key)
}
