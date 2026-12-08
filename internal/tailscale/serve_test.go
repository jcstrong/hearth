package tailscale

import (
	"encoding/json"
	"reflect"
	"testing"
)

// sample mirrors the shape seen on home-server (two entries plus a Foreground
// section Hearth must leave alone).
const sample = `{
  "TCP": {"5111": {"HTTPS": true}, "7575": {"HTTPS": true}},
  "Web": {
    "ubuntu.tailnet-name.ts.net:5111": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:5111"}}},
    "ubuntu.tailnet-name.ts.net:7575": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:7575"}}}
  },
  "Foreground": {"61bc": {"TCP": {"443": {"HTTPS": true}}}}
}`

func TestParseAndRoundTripKeepsUnknownSections(t *testing.T) {
	sc, err := ParseServeConfig([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	if got := sc.UsedPorts(); len(got) != 2 || got[0] != 5111 || got[1] != 7575 {
		t.Fatalf("used ports = %v", got)
	}
	if sc.ProxyTarget("ubuntu.tailnet-name.ts.net.", 5111) != "http://127.0.0.1:5111" {
		t.Fatal("proxy target lookup failed (trailing dot should be tolerated)")
	}
	out, err := sc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["Foreground"]; !ok {
		t.Fatalf("Foreground dropped: %s", out)
	}
}

func TestAddAndRemove(t *testing.T) {
	sc, _ := ParseServeConfig([]byte(sample))
	if err := sc.AddHTTPSProxy("ubuntu.tailnet-name.ts.net.", 5199, "http://127.0.0.1:5199"); err != nil {
		t.Fatal(err)
	}
	if err := sc.AddHTTPSProxy("ubuntu.tailnet-name.ts.net.", 5111, "http://127.0.0.1:1"); err == nil {
		t.Fatal("must refuse to overwrite an existing port")
	}
	if !sc.HasPort(5199) || sc.ProxyTarget("ubuntu.tailnet-name.ts.net", 5199) != "http://127.0.0.1:5199" {
		t.Fatal("entry not added")
	}
	if !sc.RemovePort("ubuntu.tailnet-name.ts.net", 5199) {
		t.Fatal("remove should report true")
	}
	if sc.RemovePort("ubuntu.tailnet-name.ts.net", 5199) {
		t.Fatal("second remove should report false")
	}
	// the pre-existing entries are untouched
	if got := sc.UsedPorts(); len(got) != 2 {
		t.Fatalf("used ports after remove = %v", got)
	}
}

func TestEmptyConfig(t *testing.T) {
	for _, raw := range []string{"", "null", "{}"} {
		sc, err := ParseServeConfig([]byte(raw))
		if err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
		if err := sc.AddHTTPSProxy("box.ts.net", 8443, "http://127.0.0.1:80"); err != nil {
			t.Fatal(err)
		}
		out, _ := sc.Marshal()
		want := `{"TCP":{"8443":{"HTTPS":true}},"Web":{"box.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:80"}}}}}`
		if string(out) != want {
			t.Fatalf("%q: got %s", raw, out)
		}
	}
}

func TestURL(t *testing.T) {
	if URL("box.ts.net.", 443) != "https://box.ts.net/" {
		t.Fatal("443 should omit the port")
	}
	if URL("box.ts.net", 5111) != "https://box.ts.net:5111/" {
		t.Fatal("non-443 should include the port")
	}
}

// funnelSample is the home-server shape with Funnel open on 8443 and on a port
// of another name, and the sections spelled the other way round in one place.
const funnelSample = `{
  "tcp": {"5111": {"HTTPS": true}},
  "Web": {"ubuntu.tailnet-name.ts.net:5111": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:5111"}}}},
  "AllowFunnel": {"ubuntu.tailnet-name.ts.net:8443": {"AllowFunnel": true}, "ubuntu.tailnet-name.ts.net:443": {"AllowFunnel": false}, "other.ts.net:9443": true, "bad": true},
  "Foreground": {"61bc": {"TCP": {"443": {"HTTPS": true}}, "Web": {"ubuntu.tailnet-name.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:7700"}}}}}, "broken": "nope"},
  "Future": {"keep": 1}
}`

func TestFunnelAndForegroundAreReadOnly(t *testing.T) {
	sc, err := ParseServeConfig([]byte(funnelSample))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []int{8443, 9443} {
		if !sc.FunnelAllowed(p) {
			t.Errorf("FunnelAllowed(%d) = false, want true", p)
		}
	}
	for _, p := range []int{443, 5111, 8444} {
		if sc.FunnelAllowed(p) {
			t.Errorf("FunnelAllowed(%d) = true, want false", p)
		}
	}
	// a foreground entry holds its port
	if !sc.HasPort(443) || !sc.HasPort(5111) {
		t.Fatal("HasPort must see the background and the foreground port")
	}
	if sc.HasPort(7443) {
		t.Fatal("HasPort(7443) = true for a free port")
	}
	got := sc.ProxiesOnPort(443)
	if len(got) != 1 || got[0] != "http://127.0.0.1:7700" {
		t.Fatalf("ProxiesOnPort(443) = %v", got)
	}
	if got := sc.ProxiesOnPort(5111); len(got) != 1 || got[0] != "http://127.0.0.1:5111" {
		t.Fatalf("ProxiesOnPort(5111) = %v", got)
	}
	if got := sc.ProxiesOnPort(9999); got == nil || len(got) != 0 {
		t.Fatalf("ProxiesOnPort(9999) = %v, want an empty list", got)
	}

	// Nothing is written on a foreground port, Funnel or not.
	if err := sc.AddHTTPSProxy("ubuntu.tailnet-name.ts.net", 443, "http://127.0.0.1:7700"); err == nil {
		t.Fatal("must refuse the port a foreground serve holds")
	}

	// Funnel and Foreground survive a write unchanged, and the section that
	// came in lowercase goes back that way.
	if err := sc.AddHTTPSProxy("ubuntu.tailnet-name.ts.net", 8444, "http://127.0.0.1:8444"); err != nil {
		t.Fatal(err)
	}
	out, err := sc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(out, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["tcp"]; !ok {
		t.Fatalf("the lowercase tcp section was renamed: %s", out)
	}
	if _, ok := top["TCP"]; ok {
		t.Fatalf("a second TCP section appeared: %s", out)
	}
	if string(top["AllowFunnel"]) != `{"ubuntu.tailnet-name.ts.net:8443":{"AllowFunnel":true},"ubuntu.tailnet-name.ts.net:443":{"AllowFunnel":false},"other.ts.net:9443":true,"bad":true}` {
		t.Errorf("AllowFunnel changed: %s", top["AllowFunnel"])
	}
	if string(top["Foreground"]) != `{"61bc":{"TCP":{"443":{"HTTPS":true}},"Web":{"ubuntu.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700"}}}}},"broken":"nope"}` {
		t.Errorf("Foreground changed: %s", top["Foreground"])
	}
	if string(top["Future"]) != `{"keep":1}` {
		t.Errorf("Future changed: %s", top["Future"])
	}
	if len(sc.TCP) != 2 {
		t.Errorf("TCP = %v; the foreground port must not have been added to the background section", sc.TCP)
	}
}

func TestProxiesListsBackgroundAndForeground(t *testing.T) {
	sc, err := ParseServeConfig([]byte(funnelSample))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ubuntu.tailnet-name.ts.net:443":  "http://127.0.0.1:7700",
		"ubuntu.tailnet-name.ts.net:5111": "http://127.0.0.1:5111",
	}
	if got := sc.Proxies(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Proxies() = %v, want %v", got, want)
	}
	// Where both serve one host and port, the foreground handler is the one that counts.
	sc, _ = ParseServeConfig([]byte(`{"Web":{"box.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:1"}}}},` +
		`"Foreground":{"a":{"Web":{"box.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:2"}}}}}}}`))
	if got := sc.Proxies()["box.ts.net:443"]; got != "http://127.0.0.1:2" {
		t.Fatalf("Proxies()[443] = %q, want the foreground target", got)
	}
	// A web host without a "/" handler is no proxy of a service.
	sc, _ = ParseServeConfig([]byte(`{"Web":{"box.ts.net:8443":{"Handlers":{"/api":{"Proxy":"http://127.0.0.1:1"}}}}}`))
	if got := sc.Proxies(); len(got) != 0 {
		t.Fatalf("Proxies() = %v, want none", got)
	}
}

func TestHasPortSeesALoneWebHandler(t *testing.T) {
	sc, err := ParseServeConfig([]byte(`{"TCP":{},"Web":{"box.ts.net:8443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:1"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !sc.HasPort(8443) {
		t.Fatal("a port with a web handler is not free")
	}
	if err := sc.AddHTTPSProxy("box.ts.net", 8443, "http://127.0.0.1:2"); err == nil {
		t.Fatal("must not overwrite a web handler someone left on the port")
	}
}

func TestUnparseableSectionsDoNotFailTheRead(t *testing.T) {
	sc, err := ParseServeConfig([]byte(`{"AllowFunnel":42,"Foreground":"odd","TCP":{"1":"x"}}`))
	if err != nil {
		t.Fatalf("AllowFunnel and Foreground of an unknown shape must be ignored: %v", err)
	}
	if sc.FunnelAllowed(1) || sc.HasPort(2) || !sc.HasPort(1) {
		t.Fatalf("funnel = %v", sc.funnel)
	}
}
