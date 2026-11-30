package service

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
)

// newLanSvc is a service over a fresh database with an empty serve config.
func newLanSvc(t *testing.T, tune func(*Deps)) *Services {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	keys := 0
	d := Deps{
		Store: st, Tailnet: newFakeTailnet("{}"), Prober: fakeProber{},
		Now: func() time.Time { return time.Unix(1000, 0) },
		NewKey: func() string {
			keys++
			return "key" + string(rune('a'+keys))
		},
		SelfListen: "127.0.0.1:7700", SelfExe: discSelfExe,
		Hostname: func() string { return "Box.Lan" }, LANIPv4: func() string { return "" },
	}
	if tune != nil {
		tune(&d)
	}
	return New(d)
}

func TestIsLocalHost(t *testing.T) {
	d := Deps{Hostname: func() string { return "Box.Lan" }}
	cases := []struct {
		host string
		want bool
	}{
		{"127.0.0.1", true}, {"127.9.9.9", true}, {"::1", true}, {"0.0.0.0", false},
		{"localhost", true}, {"LOCALHOST", true}, {"localhost.", true},
		{"Box.Lan", true}, {"box.lan", true}, {"box.lan.", true}, {"BOX", true},
		{"box.other.example", false}, {"example.com", false}, {"192.0.2.1", false}, {"203.0.113.10", false}, {"", false},
	}
	for _, tc := range cases {
		if got := d.isLocalHost(tc.host); got != tc.want {
			t.Errorf("isLocalHost(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
	// Every address of every network card is this machine.
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		seen++
		if !d.isLocalHost(ipnet.IP.String()) {
			t.Errorf("interface address %s is not recognised as this machine", ipnet.IP)
		}
	}
	if seen == 0 {
		t.Fatal("no interface addresses to check")
	}
}

func TestLocalOrigin(t *testing.T) {
	d := Deps{SelfListen: "127.0.0.1:7700", StaticPorts: [2]int{17800, 17899}, ProxyPorts: [2]int{8500, 8599},
		Hostname: func() string { return "Box.Lan" }}
	cases := []struct{ raw, want string }{
		{"http://127.0.0.1:8096/", "http://127.0.0.1:8096"},
		{"http://localhost:8096/some/path?q=1", "http://localhost:8096"},
		{"http://[::1]:8096/", "http://[::1]:8096"},
		{"http://127.0.0.1", "http://127.0.0.1:80"},
		{"https://127.0.0.1:8096/", ""},        // a certificate of its own: not something to forward to
		{"http://user:pw@127.0.0.1:8096/", ""}, // user info never
		{"ftp://127.0.0.1:21/", ""},            // only http
		{"http://192.0.2.1:8096/", ""},         // another machine
		{"http://box.lan:8096/", "http://box.lan:8096"},
		{"::not a url", ""},
	}
	for _, tc := range cases {
		got, ok := d.localOrigin(tc.raw)
		if ok != (tc.want != "") || got != tc.want {
			t.Errorf("localOrigin(%q) = %q, %v; want %q", tc.raw, got, ok, tc.want)
		}
	}
	// A link to a port of Hearth itself would only loop.
	for _, raw := range []string{"http://127.0.0.1:7700/notify", "http://127.0.0.1:17800/", "http://127.0.0.1:8500/", "http://127.0.0.1:8599/x"} {
		if origin, ok := d.linkOrigin(raw); ok {
			t.Errorf("linkOrigin(%q) = %q: a port of Hearth's own is not an app", raw, origin)
		}
	}
}

func TestAddressesOf(t *testing.T) {
	lan := func() string { return "192.168.1.20" }
	host := func() string { return "home-server" }
	cases := []struct {
		listen   string
		want     Addresses
		wantBase string
	}{
		{"127.0.0.1:7700", Addresses{Listen: "127.0.0.1:7700", Host: "127.0.0.1:7700", LanReachable: false,
			LanAddresses: []string{"http://192.168.1.20:7700/", "http://home-server:7700/"}}, "http://127.0.0.1:7700"},
		{"localhost:7700", Addresses{Listen: "localhost:7700", Host: "127.0.0.1:7700", LanReachable: false,
			LanAddresses: []string{"http://192.168.1.20:7700/", "http://home-server:7700/"}}, "http://127.0.0.1:7700"},
		{"0.0.0.0:7700", Addresses{Listen: "0.0.0.0:7700", Host: "127.0.0.1:7700", LanReachable: true,
			LanAddresses: []string{"http://192.168.1.20:7700/", "http://home-server:7700/"}}, "http://192.168.1.20:7700"},
		{"[::]:7700", Addresses{Listen: "[::]:7700", Host: "127.0.0.1:7700", LanReachable: true,
			LanAddresses: []string{"http://192.168.1.20:7700/", "http://home-server:7700/"}}, "http://192.168.1.20:7700"},
		{":7700", Addresses{Listen: ":7700", Host: "127.0.0.1:7700", LanReachable: true,
			LanAddresses: []string{"http://192.168.1.20:7700/", "http://home-server:7700/"}}, "http://192.168.1.20:7700"},
		// Bound to one card: that address is the only one to hand out.
		{"192.168.1.20:7700", Addresses{Listen: "192.168.1.20:7700", Host: "192.168.1.20:7700", LanReachable: true,
			LanAddresses: []string{"http://192.168.1.20:7700/"}}, "http://192.168.1.20:7700"},
		{"[::1]:7700", Addresses{Listen: "[::1]:7700", Host: "[::1]:7700", LanReachable: false,
			LanAddresses: []string{"http://192.168.1.20:7700/", "http://home-server:7700/"}}, "http://[::1]:7700"},
	}
	for _, tc := range cases {
		got := AddressesOf(tc.listen, lan, host)
		if got.Listen != tc.want.Listen || got.Host != tc.want.Host || got.LanReachable != tc.want.LanReachable ||
			!sameStrings(got.LanAddresses, tc.want.LanAddresses) || got.Base() != tc.wantBase {
			t.Errorf("AddressesOf(%q) = %+v base %q, want %+v base %q", tc.listen, got, got.Base(), tc.want, tc.wantBase)
		}
	}
	// Nothing to look the addresses up with: still the loopback ones.
	got := AddressesOf("0.0.0.0:7700", nil, nil)
	if !got.LanReachable || len(got.LanAddresses) != 0 || got.Base() != "http://127.0.0.1:7700" || got.Host != "127.0.0.1:7700" {
		t.Errorf("without lookups = %+v", got)
	}
	if got := AddressesOf("garbage", lan, host); got.Listen != "127.0.0.1:7700" {
		t.Errorf("a malformed listen = %+v", got)
	}
	if got := AddressesOf("0.0.0.0:7700", func() string { return "" }, host); len(got.LanAddresses) != 1 || got.LanAddresses[0] != "http://home-server:7700/" {
		t.Errorf("without a LAN address = %+v", got)
	}
}

func TestNotifyBaseFollowsTheListenScope(t *testing.T) {
	// Loopback only: the address is the loopback one, as before.
	svc := newLanSvc(t, func(d *Deps) { d.LANIPv4 = func() string { return "192.168.1.20" } })
	if got := svc.Apps.d.notifyBase(bg); got != "http://127.0.0.1:7700" {
		t.Fatalf("notifyBase = %q", got)
	}

	// Every interface: scripts and pages are handed the LAN address, never
	// 0.0.0.0 and not 127.0.0.1 either.
	lanIP := "192.168.1.20"
	svc = newLanSvc(t, func(d *Deps) {
		d.SelfListen = "0.0.0.0:7700"
		d.NotifyBase = "http://0.0.0.0:7700"
		d.Prober = fakeProber{5199: netprobe.Loopback}
		d.LANIPv4 = func() string { return lanIP }
		d.Hostname = func() string { return "home-server" }
	})
	if got := svc.Apps.d.notifyBase(bg); got != "http://192.168.1.20:7700" {
		t.Fatalf("notifyBase = %q", got)
	}
	res, err := svc.Apps.Publish(bg, PublishRequest{Name: "d", ID: "d", Port: 5199})
	if err != nil {
		t.Fatal(err)
	}
	if res.LanURL != "http://192.168.1.20:8500/" || res.Notify.Endpoint != "http://192.168.1.20:7700/api/notify" ||
		!strings.HasPrefix(res.Notify.Example, "curl -s -X POST http://192.168.1.20:7700/api/notify") {
		t.Fatalf("publish result = lan %q notify %+v", res.LanURL, res.Notify)
	}
	c, err := svc.UI.AppContext(bg, "d")
	if err != nil {
		t.Fatal(err)
	}
	if c.Notify.Endpoint != "http://192.168.1.20:7700/api/notify" || !strings.Contains(c.Prompt, "- 局域网访问: http://192.168.1.20:8500/") {
		t.Fatalf("app context notify = %+v, prompt:\n%s", c.Notify, c.Prompt)
	}

	// The address the running serve recorded wins over the configured one,
	// and the machine's name stands in when there is no LAN address.
	if err := svc.Apps.d.Store.SetSetting(bg, SettingServerListen, "[::]:7794"); err != nil {
		t.Fatal(err)
	}
	lanIP = ""
	if got := svc.Apps.d.notifyBase(bg); got != "http://home-server:7794" {
		t.Fatalf("notifyBase = %q, want the host name and the recorded port", got)
	}
	if a := svc.Apps.d.addresses(bg); a.Host != "127.0.0.1:7794" || !a.LanReachable || !sameStrings(a.LanAddresses, []string{"http://home-server:7794/"}) {
		t.Fatalf("addresses = %+v", a)
	}
}

func TestHomeAppHasNoLanLineWithoutAPort(t *testing.T) {
	svc := newLanSvc(t, nil)
	if err := svc.Apps.d.Store.InsertApp(bg, store.App{ID: "old", HostID: "local", Name: "Old", Kind: "link", Owner: "user", Source: "manual",
		Status: "active", URL: "https://example.com/", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	c, err := svc.UI.AppContext(bg, "old")
	if err != nil {
		t.Fatal(err)
	}
	if c.App.LanPort != 0 || strings.Contains(c.Prompt, "局域网访问") || !strings.Contains(c.Prompt, "- 远程地址: 未暴露") {
		t.Fatalf("a link elsewhere has no access port: %+v\n%s", c.App, c.Prompt)
	}
}

func TestPoolsDoNotOverlap(t *testing.T) {
	svc := New(Deps{Store: nil, Tailnet: newFakeTailnet("{}")})
	a, b, c := svc.Apps.d.PortPool, svc.Apps.d.proxyPorts(), svc.Apps.d.StaticPorts
	for _, p := range []struct {
		what      string
		got, want [2]int
	}{
		{"tailnet", a, [2]int{8443, 8499}}, {"lan", b, DefaultProxyPorts}, {"static", c, [2]int{17800, 17899}},
	} {
		if p.got != p.want {
			t.Errorf("%s pool = %v, want %v", p.what, p.got, p.want)
		}
	}
	for _, x := range [][2][2]int{{a, b}, {a, c}, {b, c}} {
		if inRange(x[0][0], x[1]) || inRange(x[1][0], x[0]) {
			t.Errorf("pools %v and %v overlap", x[0], x[1])
		}
	}
	if DefaultProxyPorts != [2]int{8500, 8599} {
		t.Errorf("the access port pool moved: %v", DefaultProxyPorts)
	}
}

func lanRows(t *testing.T, st *store.Store) []store.Exposure {
	t.Helper()
	rows, err := st.LiveLanProxies(bg)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestAddLinkRecognizesThisMachine(t *testing.T) {
	svc := newLanSvc(t, nil)
	add := func(url string) store.App {
		t.Helper()
		app, err := svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "L" + url, URL: url})
		if err != nil {
			t.Fatalf("add %s: %v", url, err)
		}
		return app
	}

	// A service of this machine on loopback: where it lives is remembered,
	// and it gets an access port that forwards there. Pick a guaranteed-free
	// ephemeral port so nothing listening on a fixed port can flip CanExpose.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	freeAddr := ln.Addr().String()
	_ = ln.Close()
	freeURL := "http://" + freeAddr + "/"
	freeTarget := "http://" + freeAddr

	app := add(freeURL)
	if app.LocalURL != freeURL {
		t.Fatalf("local_url = %q", app.LocalURL)
	}
	rows := lanRows(t, svc.Apps.d.Store)
	if len(rows) != 1 || rows[0].AppID != app.ID || rows[0].Kind != store.KindLanProxy || rows[0].RemotePort != 8500 ||
		rows[0].Target != freeTarget || !rows[0].Managed {
		t.Fatalf("rows = %+v", rows)
	}
	home, err := svc.UI.HomeApp(bg, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if home.LanPort != 8500 || home.LocalURL != freeURL || home.Kind != "link" || home.URL != freeURL {
		t.Fatalf("home app = %+v", home)
	}

	// Under this machine's own name, in either form, and as localhost.
	for _, host := range []string{"box.lan", "BOX", "localhost"} {
		app = add("http://" + host + ":5200/")
		if app.LocalURL != "http://"+host+":5200/" {
			t.Errorf("link via %q: local_url = %q", host, app.LocalURL)
		}
	}

	// Under the address of one of its network cards, when it has one.
	if ip := lanAddressOfThisMachine(); ip != "" {
		app = add("http://" + ip + ":5201/")
		if app.LocalURL != "http://"+ip+":5201/" {
			t.Errorf("link via the LAN address: local_url = %q", app.LocalURL)
		}
	}

	// Anything else stays a plain link: another machine, another scheme, or
	// a port of Hearth itself.
	for _, url := range []string{
		"https://example.com/", "http://203.0.113.10:8096/", "https://127.0.0.1:5299/",
		"http://127.0.0.1:7700/notify", "http://127.0.0.1:17800/", "http://127.0.0.1:8500/",
	} {
		app = add(url)
		if app.LocalURL != "" {
			t.Errorf("%s: local_url = %q, want none", url, app.LocalURL)
		}
		home, err = svc.UI.HomeApp(bg, app.ID)
		if err != nil {
			t.Fatal(err)
		}
		if home.LanPort != 0 {
			t.Errorf("%s: lan_port = %d, want none", url, home.LanPort)
		}
	}

	// Only a link with an address on this machine can be exposed, and only
	// while something answers there.
	first := lanRows(t, svc.Apps.d.Store)[0].AppID
	if c, err := svc.UI.AppContext(bg, first); err != nil || c.CanExpose {
		t.Fatalf("nothing listens on %s yet: can_expose must be false (%+v, %v)", freeAddr, c, err)
	}
	svc.UI.d.Dial = mapDialer{freeAddr: true}.dial
	if c, err := svc.UI.AppContext(bg, first); err != nil || !c.CanExpose {
		t.Fatalf("the service is up: can_expose must be true (%+v, %v)", c, err)
	}
	public := lanRows(t, svc.Apps.d.Store)
	_ = public
	web, err := svc.Apps.List(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range web {
		if a.LocalURL == "" {
			if c, err := svc.UI.AppContext(bg, a.ID); err != nil || c.CanExpose {
				t.Errorf("a link elsewhere must never be exposable: %s (%+v, %v)", a.URL, c, err)
			}
		}
	}
}

// lanAddressOfThisMachine is the first non-loopback IP of a network card, ""
// when the machine has none.
func lanAddressOfThisMachine() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
			return ipnet.IP.String()
		}
	}
	return ""
}

func TestEnsureLanGivesEveryAppOfThisMachineAPort(t *testing.T) {
	svc := newLanSvc(t, nil)
	st := svc.Apps.d.Store
	created := int64(0)
	seed := func(a store.App) {
		t.Helper()
		created++
		a.HostID, a.Status, a.Owner, a.CreatedAt, a.UpdatedAt = "local", "active", "user", created, created
		if err := st.InsertApp(bg, a); err != nil {
			t.Fatal(err)
		}
	}
	// Oldest first: the order ports are handed out in.
	seed(store.App{ID: "svc", Name: "Service", Kind: "service", Source: "cli", Port: 5199, LocalURL: "http://127.0.0.1:5199/"})
	seed(store.App{ID: "site", Name: "Site", Kind: "static", Source: "cli", Port: 17800, LocalURL: "http://127.0.0.1:17800/"})
	seed(store.App{ID: "adopted", Name: "Adopted", Kind: "link", Source: "discovered", Port: 8096,
		LocalURL: "http://127.0.0.1:8096/", URL: "https://box.tailnet-name.ts.net:8096/"})
	// A manual link from before addresses were recognised kept only its url.
	seed(store.App{ID: "old", Name: "Old", Kind: "link", Source: "manual", URL: "http://127.0.0.1:8443/"})
	seed(store.App{ID: "sys", Name: "System", Kind: "builtin", Source: "builtin"})
	seed(store.App{ID: "web", Name: "Web", Kind: "link", Source: "manual", URL: "https://example.com/"})

	targets, err := svc.Apps.LanTargets(bg)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		id     string
		port   int
		target string
	}{
		{"svc", 8500, "http://127.0.0.1:5199"}, {"site", 8501, "http://127.0.0.1:17800"},
		{"adopted", 8502, "http://127.0.0.1:8096"}, {"old", 8503, "http://127.0.0.1:8443"},
	}
	if len(targets) != len(want) {
		t.Fatalf("targets = %+v", targets)
	}
	for i, w := range want {
		if targets[i].AppID != w.id || targets[i].Port != w.port || targets[i].Target != w.target {
			t.Errorf("target %d = %+v, want %s on %d -> %s", i, targets[i], w.id, w.port, w.target)
		}
	}
	if old, _ := svc.Apps.Get(bg, "old"); old.LocalURL != "http://127.0.0.1:8443/" {
		t.Errorf("a link that only kept its address must record where it lives: %q", old.LocalURL)
	}

	// Again: nothing moves.
	again, err := svc.Apps.LanTargets(bg)
	if err != nil {
		t.Fatal(err)
	}
	for i := range want {
		if again[i] != targets[i] {
			t.Fatalf("the second pass moved something: %+v -> %+v", targets, again)
		}
	}

	// The home screen sees the ports.
	homes, err := svc.UI.HomeApps(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range homes {
		wantPort := 0
		for _, w := range want {
			if w.id == h.ID {
				wantPort = w.port
			}
		}
		if h.LanPort != wantPort {
			t.Errorf("%s: lan_port = %d, want %d", h.ID, h.LanPort, wantPort)
		}
	}

	// A link that is edited to point elsewhere loses its port; one that comes
	// back to this machine gets the lowest free one and the new target.
	if _, err := svc.UI.SetMeta(bg, ActorUser, "old", AppMetaPatch{URL: strp("https://example.com/")}, false); err != nil {
		t.Fatal(err)
	}
	if old, _ := svc.Apps.Get(bg, "old"); old.LocalURL != "" {
		t.Errorf("local_url = %q, want cleared", old.LocalURL)
	}
	if targets, _ = svc.Apps.LanTargets(bg); len(targets) != 3 {
		t.Fatalf("targets = %+v", targets)
	}
	if _, err := svc.UI.SetMeta(bg, ActorUser, "old", AppMetaPatch{URL: strp("http://127.0.0.1:8444/")}, false); err != nil {
		t.Fatal(err)
	}
	targets, _ = svc.Apps.LanTargets(bg)
	last := targets[len(targets)-1]
	if old, _ := svc.Apps.Get(bg, "old"); old.LocalURL != "http://127.0.0.1:8444/" || last.AppID != "old" || last.Port != 8503 || last.Target != "http://127.0.0.1:8444" {
		t.Fatalf("the link came back: local_url %q, %+v", old.LocalURL, last)
	}

	// An adopted link keeps the address the candidate gave it, whatever its
	// url says.
	if _, err := svc.UI.SetMeta(bg, ActorUser, "adopted", AppMetaPatch{URL: strp("https://example.com/")}, false); err != nil {
		t.Fatal(err)
	}
	if a, _ := svc.Apps.Get(bg, "adopted"); a.LocalURL != "http://127.0.0.1:8096/" {
		t.Errorf("an adopted link's local address = %q", a.LocalURL)
	}

	// Editing local_url of a link to a non-loopback LAN IP drops its lanproxy port;
	// switching it back to loopback assigns one again.
	if _, err := svc.UI.SetMeta(bg, ActorUser, "adopted", AppMetaPatch{LocalURL: strp("http://192.168.1.20:8096/")}, false); err != nil {
		t.Fatal(err)
	}
	targets, _ = svc.Apps.LanTargets(bg)
	for _, tg := range targets {
		if tg.AppID == "adopted" {
			t.Fatalf("non-loopback link must not have a lanproxy target: %+v", tg)
		}
	}
	if _, err := svc.UI.SetMeta(bg, ActorUser, "adopted", AppMetaPatch{LocalURL: strp("http://127.0.0.1:8096/")}, false); err != nil {
		t.Fatal(err)
	}
	targets, _ = svc.Apps.LanTargets(bg)
	foundAdopted := false
	for _, tg := range targets {
		if tg.AppID == "adopted" && tg.Target == "http://127.0.0.1:8096" {
			foundAdopted = true
		}
	}
	if !foundAdopted {
		t.Fatalf("loopback link must regain a lanproxy target: %+v", targets)
	}
}

func TestLanPortsRunOut(t *testing.T) {
	svc := newLanSvc(t, func(d *Deps) {
		d.Prober = fakeProber{5199: netprobe.Loopback, 5200: netprobe.Loopback, 5201: netprobe.Loopback}
		d.ProxyPorts = [2]int{8500, 8501}
	})
	tn := svc.Apps.d.Tailnet.(*fakeTailnet)
	for i, port := range []int{5199, 5200} {
		res, err := svc.Apps.Publish(bg, PublishRequest{Name: "a" + string(rune('a'+i)), ID: "a" + string(rune('a'+i)), Port: port})
		if err != nil || res.LanPort != 8500+i {
			t.Fatalf("publish %d = %+v, %v", port, res, err)
		}
	}
	writes := tn.writes
	if _, err := svc.Apps.Publish(bg, PublishRequest{Name: "acc", ID: "acc", Port: 5201}); code(err) != "lan_ports_exhausted" {
		t.Fatalf("err = %v, want lan_ports_exhausted", err)
	}
	if apps, _ := svc.Apps.List(bg); len(apps) != 2 {
		t.Fatalf("the app must not be registered: %+v", apps)
	}
	if _, err := svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Link", URL: "http://127.0.0.1:5299/"}); code(err) != "lan_ports_exhausted" {
		t.Fatalf("add link: %v", err)
	}
	if apps, _ := svc.Apps.List(bg); len(apps) != 2 || tn.writes != writes {
		t.Fatalf("a publish that cannot get a port writes nothing, serve included: apps %+v, writes %d", apps, tn.writes-writes)
	}

	// A port of the pool that something else already listens on is skipped.
	skip := newLanSvc(t, func(d *Deps) {
		d.Prober = fakeProber{5199: netprobe.Loopback, 8500: netprobe.Loopback}
		d.ProxyPorts = [2]int{8500, 8501}
	})
	res, err := skip.Apps.Publish(bg, PublishRequest{Name: "b", ID: "b", Port: 5199})
	if err != nil || res.LanPort != 8501 {
		t.Fatalf("publish = %+v, %v; 8500 is taken by someone else", res, err)
	}
}

func TestAdoptGetsAnAccessPort(t *testing.T) {
	svc := newLanSvc(t, nil)
	tn := svc.Apps.d.Tailnet.(*fakeTailnet)
	if err := svc.Apps.d.Store.UpsertCandidates(bg, 1, []store.CandidateRow{{
		ID: "port:8096", Source: "port", Port: 8096, Bind: "loopback", Name: "Jellyfin",
		LocalURL: "http://127.0.0.1:8096/", URL: "http://box.tailnet-name.ts.net:8096/", FirstSeen: 1, LastSeen: 1,
	}}); err != nil {
		t.Fatal(err)
	}
	app, err := svc.Discovery.Adopt(bg, ActorUser, "port:8096")
	if err != nil {
		t.Fatal(err)
	}
	home, err := svc.UI.HomeApp(bg, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if home.Kind != "link" || home.LanPort != 8500 || home.URL != "http://box.tailnet-name.ts.net:8096/" || home.RemoteURL != "" {
		t.Fatalf("adopted app = %+v", home)
	}
	rows := lanRows(t, svc.Apps.d.Store)
	if len(rows) != 1 || rows[0].Target != "http://127.0.0.1:8096" {
		t.Fatalf("rows = %+v", rows)
	}
	if tn.writes != 0 {
		t.Fatalf("adopting writes nothing to tailscale serve: %d writes", tn.writes)
	}
	c, err := svc.UI.AppContext(bg, app.ID)
	if err != nil || c.Exposure != nil {
		t.Fatalf("context = %+v, %v: no tailnet entry from adopting", c, err)
	}
}

// A link that got an access port gives it back when it is deleted, and a row
// left behind by any road frees its port: one stale row must never keep a
// port of the pool closed for good.
func TestADeletedAppFreesItsAccessPort(t *testing.T) {
	svc := newLanSvc(t, nil)
	svc.Apps.d.Prober = fakeProber{5200: netprobe.Loopback}
	link, err := svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Local", URL: "http://127.0.0.1:5199/"})
	if err != nil {
		t.Fatal(err)
	}
	if rows := lanRows(t, svc.Apps.d.Store); len(rows) != 1 || rows[0].RemotePort != 8500 {
		t.Fatalf("rows = %+v", rows)
	}
	if _, err := svc.Apps.Delete(bg, link.ID); err != nil {
		t.Fatal(err)
	}
	if rows := lanRows(t, svc.Apps.d.Store); len(rows) != 0 {
		t.Fatalf("the deleted link still holds a port: %+v", rows)
	}

	// A row still live while its app is gone (a road that did not clean up).
	// The foreign key needs the app row, so the app is a tombstone.
	if err := svc.Apps.d.Store.InsertApp(bg, store.App{ID: "ghost", HostID: "local", Name: "Ghost", Kind: "service", Owner: "o", Source: "cli", Status: "active", CreatedAt: 9, UpdatedAt: 9}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Apps.d.Store.InsertExposure(bg, *lanExposure("ghost", 8501, "http://127.0.0.1:5999", 1)); err != nil {
		t.Fatal(err)
	}
	if err := svc.Apps.d.Store.SoftDeleteApp(bg, "ghost", 10); err != nil {
		t.Fatal(err)
	}
	if targets, err := svc.Apps.LanTargets(bg); err != nil || len(targets) != 0 {
		t.Fatalf("targets = %+v err = %v", targets, err)
	}
	if rows := lanRows(t, svc.Apps.d.Store); len(rows) != 0 {
		t.Fatalf("a row without an app must be dropped: %+v", rows)
	}

	// Both ports are free for the next apps.
	first, err := svc.Apps.Publish(bg, PublishRequest{Name: "a", ID: "a", Port: 5200})
	if err != nil || first.LanPort != 8500 {
		t.Fatalf("first publish = %+v, %v", first, err)
	}
}
