package outlet

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	webpush "github.com/SherClockHolmes/webpush-go"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testSubAndOpts(t *testing.T, endpoint string) (PushSubscription, PushOptions) {
	t.Helper()
	priv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p256dh := base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef"))
	vapidPriv, vapidPub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return PushSubscription{
			Endpoint: endpoint,
			P256dh:   p256dh,
			Auth:     auth,
		}, PushOptions{
			VAPIDPublicKey:  vapidPub,
			VAPIDPrivateKey: vapidPriv,
			Subscriber:      "mailto:test@example.com",
		}
}

func TestWebPushAutoHealsLocalProxyWhenDirectFails(t *testing.T) {
	const autoProxy = "http://127.0.0.1:7890"
	var seenRoutes []string

	wp := &WebPush{
		EnvProxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		DiscoverProxies: func(context.Context) []string {
			return []string{"http://127.0.0.1:7897", autoProxy}
		},
		HTTP: func(route string) *http.Client {
			return &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					seenRoutes = append(seenRoutes, route)
					if route == autoProxy {
						return &http.Response{
							StatusCode: http.StatusCreated,
							Body:       io.NopCloser(strings.NewReader("")),
							Header:     make(http.Header),
						}, nil
					}
					return nil, errors.New("dial tcp timeout")
				}),
			}
		},
	}

	sub, opts := testSubAndOpts(t, "https://fcm.googleapis.com/fcm/send/abc")
	if err := wp.Push(context.Background(), sub, Message{ID: 1, Title: "hi", Body: "ok"}, opts); err != nil {
		t.Fatalf("Push failed: %v", err)
	}
	if wp.HealedProxy() != autoProxy {
		t.Fatalf("HealedProxy() = %q, want %q", wp.HealedProxy(), autoProxy)
	}
	if len(seenRoutes) != 3 || seenRoutes[0] != routeEnv {
		t.Fatalf("routes = %v, want direct env then discovered proxies", seenRoutes)
	}

	// Second delivery reuses cached healed proxy immediately without re-probing direct.
	seenRoutes = nil
	if err := wp.Push(context.Background(), sub, Message{ID: 2, Title: "hi", Body: "again"}, opts); err != nil {
		t.Fatalf("second Push failed: %v", err)
	}
	if len(seenRoutes) != 1 || seenRoutes[0] != autoProxy {
		t.Fatalf("second Push routes = %v, want [%s] immediately", seenRoutes, autoProxy)
	}
}

func TestWebPushProbeRecommendsWorkingProxy(t *testing.T) {
	const autoProxy = "http://127.0.0.1:7890"
	wp := &WebPush{
		EnvProxy:        func(*http.Request) (*url.URL, error) { return nil, nil },
		DiscoverProxies: func(context.Context) []string { return []string{autoProxy} },
		HTTP: func(route string) *http.Client {
			return &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if route == "" && strings.Contains(r.URL.Host, "fcm.googleapis.com") {
						return nil, errors.New("i/o timeout")
					}
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(strings.NewReader("")),
						Header:     make(http.Header),
					}, nil
				}),
			}
		},
	}

	rep := wp.Probe(context.Background(), "")
	if rep.RecommendedProxy != autoProxy {
		t.Fatalf("RecommendedProxy = %q, want %q (routes=%+v)", rep.RecommendedProxy, autoProxy, rep.Routes)
	}
	if len(rep.Routes) != 2 || rep.Routes[0].Kind != "direct" || rep.Routes[0].Targets[0].OK {
		t.Fatalf("direct route = %+v", rep.Routes)
	}
	if rep.Routes[1].Kind != "auto" || !rep.Routes[1].OK || !rep.Routes[1].Targets[0].OK {
		t.Fatalf("auto route = %+v", rep.Routes[1])
	}
}
