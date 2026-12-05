package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/store"
)

func TestShouldBypassProxy(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"http://127.0.0.1:8080/", true},
		{"http://[::1]:8080/", true},
		{"http://localhost:3000/", true},
		{"http://app.localhost:3000/", true},
		{"http://10.0.0.5:8080/", true},
		{"http://172.16.12.3:8080/", true},
		{"http://192.168.1.20:8500/", true},
		{"http://100.90.80.9:8080/", true},
		{"https://box.tail1.ts.net:8443/", true},
		{"https://example.com/poster.jpg", false},
		{"https://8.8.8.8/", false},
	}
	for _, tc := range cases {
		u, err := url.Parse(tc.raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := shouldBypassProxy(u); got != tc.want {
			t.Errorf("shouldBypassProxy(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestLocalBypassProxyForWidgetDataAndEmbedCheck(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer target.Close()

	deadProxy, _ := url.Parse("http://127.0.0.1:1")
	st, err := store.Open(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	svcDeadProxy := New(Deps{
		Store: st,
		Now:   func() time.Time { return time.Unix(1000, 0) },
		HTTP: &http.Client{
			Transport: &http.Transport{
				Proxy: func(*http.Request) (*url.URL, error) { return deadProxy, nil },
			},
		},
	})

	puller := NewWidgetDataPuller(svcDeadProxy.UI, 0)
	body, err := fetchWidgetData(context.Background(), puller.client, "Hearth/test", target.URL+"/summary")
	if err != nil {
		t.Fatalf("fetchWidgetData should bypass proxy for 127.0.0.1: %v", err)
	}
	if string(body) != `{"ok":true}` {
		t.Fatalf("body = %q", body)
	}

	res := svcDeadProxy.UI.d.probeEmbed(context.Background(), EmbedCheckResult{URL: target.URL + "/", Reason: EmbedCheckInvalidURL, CheckedAt: 1}, nil)
	if !res.Reachable || !res.Embeddable || res.Reason != EmbedCheckOK {
		t.Fatalf("probeEmbed should bypass proxy for 127.0.0.1, got %+v", res)
	}

	// Verify public URLs still go through the configured proxy while 127.0.0.1 bypasses it.
	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer proxySrv.Close()
	recProxy, _ := url.Parse(proxySrv.URL)

	svcRecProxy := New(Deps{
		Store: st,
		Now:   func() time.Time { return time.Unix(1000, 0) },
		HTTP: &http.Client{
			Transport: &http.Transport{
				Proxy: func(*http.Request) (*url.URL, error) { return recProxy, nil },
			},
		},
	})

	resPub := svcRecProxy.UI.d.probeEmbed(context.Background(), EmbedCheckResult{URL: "http://example.invalid/", Reason: EmbedCheckInvalidURL, CheckedAt: 1}, nil)
	if !resPub.Reachable || proxyHits.Load() == 0 {
		t.Fatalf("public URL should still use configured proxy (hits=%d, res=%+v)", proxyHits.Load(), resPub)
	}
	hitsBeforeLocal := proxyHits.Load()
	resLocal := svcRecProxy.UI.d.probeEmbed(context.Background(), EmbedCheckResult{URL: target.URL + "/", Reason: EmbedCheckInvalidURL, CheckedAt: 1}, nil)
	if !resLocal.Reachable || proxyHits.Load() != hitsBeforeLocal {
		t.Fatalf("local URL should bypass configured proxy (hits before=%d after=%d, res=%+v)", hitsBeforeLocal, proxyHits.Load(), resLocal)
	}
}
