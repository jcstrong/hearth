package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// ---- test doubles ----

// discSelfExe is the fake Hearth binary path newDiscSvc runs as.
const discSelfExe = "/opt/hearth/bin/hearth"

// fakeSource is an in-memory discover.Source; probeFn answers the probes.
type fakeSource struct {
	mu         sync.Mutex
	listeners  []discover.Listen
	procs      map[uint64]discover.Proc
	containers []discover.Container
	probeFn    func(ctx context.Context, rawURL string) (discover.Probe, error)
	lan        string
	noProc     bool
	calls      int // Listeners calls
	procCalls  int // Processes calls: exactly one per scan
	onCall     func()
}

func (f *fakeSource) Listeners(context.Context) ([]discover.Listen, error) {
	f.mu.Lock()
	f.calls++
	f.mu.Unlock()
	if f.onCall != nil {
		f.onCall()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.noProc {
		return nil, discover.ErrNoProc
	}
	return append([]discover.Listen(nil), f.listeners...), nil
}

func (f *fakeSource) Processes(context.Context) (map[uint64]discover.Proc, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.procCalls++
	return f.procs, nil
}

func (f *fakeSource) Containers(context.Context) ([]discover.Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]discover.Container(nil), f.containers...), nil
}

func (f *fakeSource) Probe(ctx context.Context, rawURL string) (discover.Probe, error) {
	f.mu.Lock()
	fn := f.probeFn
	f.mu.Unlock()
	if fn == nil {
		return discover.Probe{}, errors.New("no probe configured")
	}
	return fn(ctx, rawURL)
}

func (f *fakeSource) LANIPv4() string { return f.lan }

func (f *fakeSource) listenerCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

// scans reports how many full scans ran: each reads the process table once.
func (f *fakeSource) scans() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.procCalls
}

func (f *fakeSource) setListeners(ls []discover.Listen) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listeners = ls
}

func (f *fakeSource) setProbes(p map[int]discover.Probe) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return discover.Probe{}, err
		}
		port, _ := strconv.Atoi(u.Port())
		if pr, ok := p[port]; ok {
			return pr, nil
		}
		return discover.Probe{}, errors.New("connection refused")
	}
}

// fakeDiscIcons mimics how the real resolver treats lib: references: Meta
// answers through /api/apps/<id>/icon, File serves the SVG bytes.
type fakeDiscIcons struct{}

func (fakeDiscIcons) Meta(_ context.Context, app App) (IconMeta, error) {
	meta := IconMeta{Type: "glyph", Glyph: glyphFor(app.Name)}
	if slug, ok := strings.CutPrefix(app.Icon, "lib:"); ok {
		meta.Type, meta.Src = "image", "/api/apps/"+app.ID+"/icon?v="+slug
	}
	return meta, nil
}

func (fakeDiscIcons) File(_ context.Context, app App, _ string) (IconFile, error) {
	if slug, ok := strings.CutPrefix(app.Icon, "lib:"); ok {
		return IconFile{ContentType: "image/svg+xml", Data: []byte("<svg>" + slug + "</svg>"), ETag: slug}, nil
	}
	return IconFile{}, herr.New("icon_not_found", "app "+app.ID+" has no icon image", "")
}

func newDiscSvc(t *testing.T, src discover.Source, tn *fakeTailnet, icons IconResolver, now *int64) (*Services, *store.Store) {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if icons == nil {
		icons = fakeDiscIcons{}
	}
	svc := New(Deps{
		Store: st, Tailnet: tn, Icons: icons, Discover: src,
		StaticPorts: [2]int{17800, 17899}, SelfListen: "127.0.0.1:7700", SelfExe: discSelfExe,
		Now:    func() time.Time { return time.UnixMilli(atomic.LoadInt64(now)) },
		NewKey: func() string { return "testkey" },
	})
	return svc, st
}

// ---- fixtures（M4 批次计划 §3.5）----

const p1TCP = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:4965 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41001 1 0000000000000000 100 0 0 10 0
   1: 00000000:08EB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 41002 1 0000000000000000 100 0 0 10 0
   2: 0A01A8C0:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41003 1 0000000000000000 100 0 0 10 0
   3: 0100007F:1E14 0100007F:C350 01 00000000:00000000 00:00000000 00000000  1000        0 41004 1 0000000000000000 100 0 0 10 0
   4: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 41005 1 0000000000000000 100 0 0 10 0
   5: 0100007F:0BB8 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 41006 1 0000000000000000 100 0 0 10 0
`

const p2TCP6 = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:1FA0 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 51001 1 0000000000000000 100 0 0 10 0
   1: 00000000000000000000000001000000:4965 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51002 1 0000000000000000 100 0 0 10 0
   2: 0000000000000000FFFF00000100007F:2382 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51003 1 0000000000000000 100 0 0 10 0
   3: 5C117AFD0000E0A10000000005000000:1F40 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51004 1 0000000000000000 100 0 0 10 0
   4: 00000000000000000000000000000000:0BB8 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 51005 1 0000000000000000 100 0 0 10 0
`

const p4Containers = `[
 {"Id":"a1","Names":["/jellyfin"],"Image":"jellyfin/jellyfin:latest","State":"running","Ports":[{"IP":"0.0.0.0","PrivatePort":8096,"PublicPort":8096,"Type":"tcp"},{"IP":"::","PrivatePort":8096,"PublicPort":8096,"Type":"tcp"},{"PrivatePort":1900,"Type":"udp"}],"Labels":{}},
 {"Id":"b2","Names":["/immich_server"],"Image":"ghcr.io/immich-app/immich-server:release","State":"running","Ports":[{"IP":"0.0.0.0","PrivatePort":2283,"PublicPort":2283,"Type":"tcp"}],"Labels":{"com.docker.compose.project":"immich"}},
 {"Id":"c3","Names":["/redis"],"Image":"redis:7","State":"running","Ports":[{"PrivatePort":6379,"Type":"tcp"}],"Labels":{}},
 {"Id":"d4","Names":["/admin"],"Image":"adminer:latest","State":"running","Ports":[{"IP":"127.0.0.1","PrivatePort":8080,"PublicPort":8081,"Type":"tcp"}],"Labels":{}},
 {"Id":"e5","Names":["/old"],"Image":"nginx:latest","State":"exited","Ports":[],"Labels":{}}
]`

const p6Serve = `{"TCP":{"443":{"HTTPS":true},"5111":{"HTTPS":true},"18789":{"HTTPS":true}},
 "Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:7700"}}},
        "box.tailnet-name.ts.net:5111":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:5111"}}},
        "box.tailnet-name.ts.net:18789":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:18789/"}}}},
 "Foreground":{}}`

func fakeTailnetP6() *fakeTailnet {
	return &fakeTailnet{state: "Running", dns: "box.tailnet-name.ts.net.", raw: p6Serve, etag: 1}
}

// scanFixture is the TestBuildCandidates input: P1+P2 merged, plus Hearth's
// own port and a static port, P4 containers, the probes the plan prescribes.
func scanFixture(t *testing.T) scanInput {
	t.Helper()
	v4, err := discover.ParseProcNet(strings.NewReader(p1TCP), false)
	if err != nil {
		t.Fatal(err)
	}
	v6, err := discover.ParseProcNet(strings.NewReader(p2TCP6), true)
	if err != nil {
		t.Fatal(err)
	}
	listeners := discover.MergeListens(append(v4, v6...))
	listeners = append(listeners,
		discover.Listen{Port: 7700, Bind: discover.BindLoopback, Inodes: []uint64{42001}},
		discover.Listen{Port: 17800, Bind: discover.BindLoopback, Inodes: []uint64{42002}},
	)
	containers, err := discover.ParseContainers([]byte(p4Containers))
	if err != nil {
		t.Fatal(err)
	}
	return scanInput{
		listeners:  listeners,
		processes:  map[uint64]discover.Proc{41001: {Name: "node"}, 41005: {Name: "sshd"}},
		containers: containers,
		probes: map[int]discover.Probe{
			18789: {HTML: true, Status: 200, Title: "OpenClaw Gateway"},
			2283:  {HTML: true, Status: 200, Title: "Immich"},
			8096:  {HTML: true, Status: 200, Title: "Jellyfin"},
			8080:  {HTML: false, Status: 200}, // H3: json
		},
		remote:      remoteFromServe([]byte(p6Serve), testLocalHost),
		dnsName:     "box.tailnet-name.ts.net.",
		apps:        []App{{ID: "jellyfin", Name: "Jellyfin", Kind: "link", LocalURL: "http://127.0.0.1:8096/"}},
		scanAt:      1763200000000,
		selfPorts:   map[int]bool{7700: true},
		staticPorts: [2]int{17800, 17899},
	}
}

func findByID(rows []store.CandidateRow, id string) store.CandidateRow {
	for _, r := range rows {
		if r.ID == id {
			return r
		}
	}
	return store.CandidateRow{}
}

func TestBuildCandidates(t *testing.T) {
	rows := buildCandidates(scanFixture(t))
	if len(rows) != 4 {
		t.Fatalf("rows = %+v, want exactly 4 (3 web pages + 1 non-HTML HTTP in other)", rows)
	}
	gotIDs := map[string]bool{}
	for _, r := range rows {
		gotIDs[r.ID] = true
	}
	for _, id := range []string{"port:18789", "port:8080", "docker:immich_server:2283", "docker:jellyfin:8096"} {
		if !gotIDs[id] {
			t.Fatalf("rows = %+v, missing %s", rows, id)
		}
	}
	if api8080 := findByID(rows, "port:8080"); !api8080.NonHTML {
		t.Fatalf("port:8080 should be marked NonHTML: %+v", api8080)
	}
	oc := findByID(rows, "port:18789")
	if oc.Source != "port" || oc.Bind != "loopback" || oc.Name != "OpenClaw Gateway" || oc.Process != "node" ||
		oc.Title != "OpenClaw Gateway" || oc.LocalURL != "http://127.0.0.1:18789/" || oc.AltPorts != nil ||
		oc.RemoteURL != "https://box.tailnet-name.ts.net:18789/" || oc.URL != "https://box.tailnet-name.ts.net:18789/" {
		t.Fatalf("port:18789 = %+v", oc)
	}
	im := findByID(rows, "docker:immich_server:2283")
	if im.Source != "docker" || im.Name != "Immich" || im.IconSlug != "immich" || im.Container != "immich_server" ||
		im.RemoteURL != "" || im.URL != "http://box.tailnet-name.ts.net:2283/" || im.Bind != "all" {
		t.Fatalf("docker:immich_server:2283 = %+v", im)
	}
	jf := findByID(rows, "docker:jellyfin:8096")
	if jf.Source != "docker" || jf.Name != "Jellyfin" || jf.AppID != "jellyfin" {
		t.Fatalf("docker:jellyfin:8096 = %+v", jf)
	}
}

func TestBuildCandidatesLAN(t *testing.T) {
	in := scanFixture(t)
	in.dnsName = "" // tailscale status failed
	in.remote = map[int]string{}
	in.lanIPv4 = "192.168.1.10"
	rows := buildCandidates(in)
	im := findByID(rows, "docker:immich_server:2283")
	if im.ID == "" {
		t.Fatalf("rows = %+v", rows)
	}
	if im.URL != "http://192.168.1.10:2283/" || im.RemoteURL != "" {
		t.Fatalf("immich url = %q remote = %q", im.URL, im.RemoteURL)
	}
	// loopback-only services have no url at all
	if oc := findByID(rows, "port:18789"); oc.URL != "" {
		t.Fatalf("loopback url = %q, want empty", oc.URL)
	}
}

func TestScanUpsert(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{procs: map[uint64]discover.Proc{41001: {Name: "node"}, 41005: {Name: "sshd"}}}
	containers, err := discover.ParseContainers([]byte(p4Containers))
	if err != nil {
		t.Fatal(err)
	}
	src.containers = containers
	in := scanFixture(t)
	src.listeners = in.listeners
	src.setProbes(in.probes)

	svc, st := newDiscSvc(t, src, fakeTailnetP6(), nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if res.ScannedAt != now || len(res.Candidates) != 4 {
		t.Fatalf("scan 1 = %+v", res)
	}
	rows, err := st.Reads().ListCandidates(bg)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.FirstSeen != now || r.LastSeen != now {
			t.Fatalf("scan 1 stamps = %+v", r)
		}
	}
	if v, ok, _ := st.Reads().Setting(bg, settingLastScan); !ok || v != "1763100000000" {
		t.Fatalf("last_scan_at = %q ok=%v", v, ok)
	}

	// second scan 18789 is gone; the rest keep their first_seen
	now += 60_000
	next := scanFixture(t)
	next.listeners = nil
	for _, l := range in.listeners {
		if l.Port != 18789 {
			next.listeners = append(next.listeners, l)
		}
	}
	src.setListeners(next.listeners)
	delete(next.probes, 18789)
	src.setProbes(next.probes)
	res2, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Candidates) != 3 || res2.ScannedAt != now {
		t.Fatalf("scan 2 = %+v", res2.Candidates)
	}
	if r, err := st.Reads().GetCandidate(bg, "port:18789"); err != nil || !r.Gone {
		t.Fatalf("18789 after scan 2 = %+v err = %v", r, err)
	}
	if r, _ := st.Reads().GetCandidate(bg, "docker:jellyfin:8096"); r.FirstSeen != 1763100000000 || r.LastSeen != now {
		t.Fatalf("jellyfin stamps = %+v", r)
	}
	if v, _, _ := st.Reads().Setting(bg, settingLastScan); v != "1763100060000" {
		t.Fatalf("last_scan_at = %q", v)
	}
}

func TestScanNoProc(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{noProc: true}
	svc, st := newDiscSvc(t, src, fakeTailnetP6(), nil, &now)
	seed := store.CandidateRow{ID: "port:5555", Source: "port", Port: 5555, Bind: "loopback",
		Name: "Seeded", LocalURL: "http://127.0.0.1:5555/"}
	if err := st.UpsertCandidates(bg, now-1000, []store.CandidateRow{seed}); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if res.ScannedAt != now || len(res.Candidates) != 1 || res.Candidates[0].ID != "port:5555" {
		t.Fatalf("res = %+v", res)
	}
	if rows, _ := st.Reads().ListCandidates(bg); len(rows) != 1 || rows[0].LastSeen != now-1000 {
		t.Fatalf("table changed: %+v", rows)
	}
	if _, ok, _ := st.Reads().Setting(bg, settingLastScan); ok {
		t.Fatal("no-proc scan must not record a scan time")
	}
}

func TestScanSingleFlight(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 18789, Bind: discover.BindLoopback, Inodes: []uint64{41001}}},
		procs:     map[uint64]discover.Proc{41001: {Name: "node"}},
	}
	src.setProbes(map[int]discover.Probe{18789: {HTML: true, Status: 200, Title: "OpenClaw Gateway"}})
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	src.onCall = func() {
		once.Do(func() { close(started) })
		<-release
	}
	svc, _ := newDiscSvc(t, src, fakeTailnetP6(), nil, &now)

	var (
		res [3]DiscoveryScanResult
		err [3]error
		wg  sync.WaitGroup
	)
	wg.Add(3)
	go func() { defer wg.Done(); res[0], err[0] = svc.Discovery.Scan(bg) }()
	<-started
	go func() { defer wg.Done(); res[1], err[1] = svc.Discovery.Scan(bg) }()
	go func() { defer wg.Done(); res[2], err[2] = svc.Discovery.Scan(bg) }()
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	for i := range err {
		if err[i] != nil {
			t.Fatalf("scan %d: %v", i, err[i])
		}
	}
	if n := src.listenerCalls(); n != 1 {
		t.Fatalf("Listeners called %d times, want 1", n)
	}
	if !reflect.DeepEqual(res[0], res[1]) || !reflect.DeepEqual(res[0], res[2]) {
		t.Fatalf("results differ:\n%+v\n%+v\n%+v", res[0], res[1], res[2])
	}
}

func TestAdopt(t *testing.T) {
	var now int64 = 1763100000000
	svc, st := newDiscSvc(t, &fakeSource{}, newFakeTailnet(""), nil, &now)
	t1 := int64(1763000000000)
	immich := store.CandidateRow{
		ID: "docker:immich_server:2283", Source: "docker", Port: 2283, Bind: "all",
		Name: "Immich", Title: "Immich", Container: "immich_server",
		Image: "ghcr.io/immich-app/immich-server:release", IconSlug: "immich",
		URL: "http://box.tailnet-name.ts.net:2283/", LocalURL: "http://127.0.0.1:2283/",
	}
	lost := store.CandidateRow{ID: "port:9999", Source: "port", Port: 9999, Bind: "loopback",
		Name: "Gone Service", LocalURL: "http://127.0.0.1:9999/"}
	if err := st.UpsertCandidates(bg, t1, []store.CandidateRow{immich, lost}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCandidates(bg, t1+1000, []store.CandidateRow{immich}); err != nil {
		t.Fatal(err) // port:9999 is gone now
	}

	app, err := svc.Discovery.Adopt(bg, ActorUser, "docker:immich_server:2283")
	if err != nil {
		t.Fatal(err)
	}
	if app.ID != "immich" || app.Kind != "link" || app.Source != "discovered" || app.Managed ||
		app.Owner != "user" || app.URL != "http://box.tailnet-name.ts.net:2283/" ||
		app.LocalURL != "http://127.0.0.1:2283/" || app.Port != 2283 {
		t.Fatalf("app = %+v", app)
	}
	if raw, err := st.Reads().AppIconDef(bg, "immich"); err != nil || !strings.Contains(raw, `"lib:immich"`) {
		t.Fatalf("icon def = %q err = %v", raw, err)
	}
	if row, _ := st.Reads().GetCandidate(bg, "docker:immich_server:2283"); row.AppID != "immich" {
		t.Fatalf("candidate = %+v", row)
	}

	// ② adopting again refuses with the app id in the hint
	if _, err := svc.Discovery.Adopt(bg, ActorUser, "docker:immich_server:2283"); errCode(err) != "candidate_adopted" {
		t.Fatalf("err = %v", err)
	} else if !strings.Contains(fixHint(err), `"immich"`) {
		t.Fatalf("fix_hint = %q", fixHint(err))
	}

	// ③ a gone candidate is gone
	if _, err := svc.Discovery.Adopt(bg, ActorUser, "port:9999"); errCode(err) != "candidate_not_found" {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Discovery.Adopt(bg, ActorUser, "nope"); errCode(err) != "candidate_not_found" {
		t.Fatalf("err = %v", err)
	}

	// ④ delete and adopt again: the deleted app comes back as it was
	if _, err := svc.Apps.Delete(bg, "immich"); err != nil {
		t.Fatal(err)
	}
	if gone, err := svc.UI.DeletedApps(bg); err != nil || len(gone) != 1 || gone[0].ID != "immich" {
		t.Fatalf("④ deleted = %+v err = %v", gone, err)
	}
	if cands, err := svc.Discovery.Candidates(bg); err != nil || len(cands) != 0 {
		t.Fatalf("④ the deleted service is found under 发现: %+v err = %v", cands, err)
	}
	app2, err := svc.Discovery.Adopt(bg, ActorUser, "docker:immich_server:2283")
	if err != nil {
		t.Fatal(err)
	}
	if app2.ID != "immich" {
		t.Fatalf("④ the app came back as %q, want immich", app2.ID)
	}
	if gone, err := svc.UI.DeletedApps(bg); err != nil || len(gone) != 0 {
		t.Fatalf("④ still deleted: %+v err = %v", gone, err)
	}
	if cands, err := svc.Discovery.Candidates(bg); err != nil || len(cands) != 1 || cands[0].AppID != "immich" {
		t.Fatalf("④ candidates = %+v err = %v", cands, err)
	}
}

func TestCandidateIcon(t *testing.T) {
	var now int64 = 1763100000000
	svc, st := newDiscSvc(t, &fakeSource{}, newFakeTailnet(""), fakeDiscIcons{}, &now)
	rows := []store.CandidateRow{
		{ID: "docker:immich_server:2283", Source: "docker", Port: 2283, Bind: "all", Name: "Immich",
			Container: "immich_server", IconSlug: "immich", LocalURL: "http://127.0.0.1:2283/"},
		{ID: "port:5555", Source: "port", Port: 5555, Bind: "loopback", Name: "Plain",
			LocalURL: "http://127.0.0.1:5555/"},
	}
	if err := st.UpsertCandidates(bg, now, rows); err != nil {
		t.Fatal(err)
	}

	cands, err := svc.Discovery.Candidates(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 2 {
		t.Fatalf("candidates = %+v", cands)
	}
	for _, c := range cands {
		if c.ID == "docker:immich_server:2283" {
			if c.Icon.Type != "image" || c.Icon.Src != "/api/candidates/docker%3Aimmich_server%3A2283/icon" {
				t.Fatalf("icon = %+v", c.Icon)
			}
		}
	}

	f, err := svc.Discovery.Icon(bg, "docker:immich_server:2283")
	if err != nil {
		t.Fatal(err)
	}
	if f.ContentType != "image/svg+xml" || string(f.Data) != "<svg>immich</svg>" {
		t.Fatalf("icon file = %+v", f)
	}

	// a candidate without any icon: 404 icon_not_found; unknown id: candidate_not_found
	if _, err := svc.Discovery.Icon(bg, "port:5555"); errCode(err) != "icon_not_found" {
		t.Fatalf("err = %v", err)
	}
	if _, err := svc.Discovery.Icon(bg, "nope"); errCode(err) != "candidate_not_found" {
		t.Fatalf("err = %v", err)
	}
}

func TestRunScheduler(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{listeners: []discover.Listen{}}
	svc, _ := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)
	ctx, cancel := context.WithCancel(bg)
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Discovery.RunScheduler(ctx, 10*time.Millisecond, 20*time.Millisecond, 0)
	}()
	time.Sleep(120 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not stop within 2s of cancel")
	}
	if n := src.listenerCalls(); n < 2 {
		t.Fatalf("scans = %d, want at least 2", n)
	}
}

// testLocalHost stands in for Deps.isLocalHost where the machine is the one
// the fixtures describe: 127.0.0.1, ::1, the name "box", 192.168.1.162.
func testLocalHost(host string) bool {
	switch host {
	case "127.0.0.1", "::1", "localhost", "box", "192.168.1.162":
		return true
	}
	return false
}

func TestRemoteFromServe(t *testing.T) {
	remote := remoteFromServe([]byte(p6Serve), testLocalHost)
	if remote[18789] != "https://box.tailnet-name.ts.net:18789/" {
		t.Fatalf("18789 = %q", remote[18789])
	}
	if remote[7700] != "https://box.tailnet-name.ts.net/" { // 443 drops the port
		t.Fatalf("7700 = %q", remote[7700])
	}
	if _, ok := remote[5111]; !ok {
		t.Fatalf("5111 missing: %v", remote)
	}
	// broken config, empty config: no panic, no mappings
	if m := remoteFromServe([]byte(`not json`), testLocalHost); len(m) != 0 {
		t.Fatalf("broken = %v", m)
	}
	if m := remoteFromServe(nil, testLocalHost); len(m) != 0 {
		t.Fatalf("empty = %v", m)
	}

	// An entry the user made by hand, by whatever address: the entry's own
	// address is the service's. What is not a proxy to a service of this
	// machine gives nothing.
	const bg = `{"TCP":{"3000":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:3000":{"Handlers":{"/":{"Proxy":%s}}}}}`
	const fg = `{"Foreground":{"a1":{"TCP":{"443":{"HTTPS":true}},"Web":{"box.tailnet-name.ts.net:443":{"Handlers":{"/":{"Proxy":%s}}}}}}}`
	for _, tc := range []struct {
		name, proxy, want string
		foreground        bool
	}{
		{"the LAN address", `http://192.168.1.162:3000`, "https://box.tailnet-name.ts.net:3000/", false},
		{"IPv6 loopback", `http://[::1]:3000`, "https://box.tailnet-name.ts.net:3000/", false},
		{"the machine's own name", `http://box:3000/`, "https://box.tailnet-name.ts.net:3000/", false},
		{"no scheme, as older versions wrote it", `192.168.1.162:3000`, "https://box.tailnet-name.ts.net:3000/", false},
		{"no port, so 80", `http://127.0.0.1`, "https://box.tailnet-name.ts.net:3000/", false},
		{"a foreground tailscale serve", `http://192.168.1.162:3000`, "https://box.tailnet-name.ts.net/", true},
		{"https behind it", `https://127.0.0.1:3000`, "", false},
		{"a path of its own", `http://127.0.0.1:3000/api`, "", false},
		{"a query of its own", `http://127.0.0.1:3000?x=1`, "", false},
		{"another machine", `http://192.168.1.50:3000`, "", false},
		{"no target at all", ``, "", false},
	} {
		raw := fmt.Sprintf(bg, strconv.Quote(tc.proxy))
		if tc.foreground {
			raw = fmt.Sprintf(fg, strconv.Quote(tc.proxy))
		}
		local := 3000
		if tc.proxy == `http://127.0.0.1` {
			local = 80
		}
		m := remoteFromServe([]byte(raw), testLocalHost)
		wantN := 1
		if tc.want == "" {
			wantN = 0
		}
		if m[local] != tc.want || len(m) != wantN {
			t.Errorf("%s: %v, want only %d = %q", tc.name, m, local, tc.want)
		}
	}

	// Only the "/" handler is the service; one under a path serves part of it.
	part := `{"Web":{"box.tailnet-name.ts.net:3000":{"Handlers":{"/api":{"Proxy":"http://127.0.0.1:3000"}}}}}`
	if m := remoteFromServe([]byte(part), testLocalHost); len(m) != 0 {
		t.Fatalf("a handler under a path gave %v", m)
	}

	// Two entries for one service: the one on the lowest tailnet port, whichever way round they are written.
	two := `{"Web":{"box.tailnet-name.ts.net:8446":{"Handlers":{"/":{"Proxy":"http://192.168.1.162:3000"}}},
	               "box.tailnet-name.ts.net:3001":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000/"}}}}}`
	flipped := `{"Web":{"box.tailnet-name.ts.net:3001":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:3000/"}}},
	                "box.tailnet-name.ts.net:8446":{"Handlers":{"/":{"Proxy":"http://192.168.1.162:3000"}}}}}`
	for _, raw := range []string{two, flipped} {
		m := remoteFromServe([]byte(raw), testLocalHost)
		if len(m) != 1 || m[3000] != "https://box.tailnet-name.ts.net:3001/" {
			t.Fatalf("%s: %v", raw, m)
		}
	}
}

// flakyServe is fakeTailnet whose serve config can be made unreadable, as
// when tailscaled is out of reach.
type flakyServe struct {
	*fakeTailnet
	unreachable bool
}

func (f *flakyServe) GetServeConfig(context.Context) ([]byte, string, error) {
	if f.unreachable {
		return nil, "", errors.New("localapi GET /localapi/v0/serve-config: dial: connect: no such file or directory")
	}
	return f.fakeTailnet.GetServeConfig(bg)
}

func TestScanFollowsTheUsersServeEntry(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{procs: map[uint64]discover.Proc{41001: {Name: "node"}}}
	src.listeners = []discover.Listen{{Port: 2283, Bind: discover.BindAll, Inodes: []uint64{41001}}}
	src.setProbes(map[int]discover.Probe{2283: {HTML: true, Status: 200, Title: "Immich"}})
	tn := newFakeTailnet(`{}`)
	svc, st := newDiscSvc(t, src, tn, nil, &now)
	ts := &flakyServe{fakeTailnet: tn}
	svc.Discovery.d.Tailnet = ts

	// An app adopted by a scan that saw no entry; an app of Hearth's own on
	// another port with its entry; and a link to that same other port.
	apps := []store.App{
		{ID: "immich", HostID: "local", Name: "Immich", Kind: "link", Owner: "user", Source: "discovered",
			Status: "active", URL: "http://box.tail1.ts.net:2283/", LocalURL: "http://127.0.0.1:2283/", Port: 2283, CreatedAt: 1, UpdatedAt: 1},
		{ID: "own", HostID: "local", Name: "Own", Kind: "service", Source: "cli", Status: "active", Managed: true,
			LocalURL: "http://127.0.0.1:5199/", Port: 5199, RemoteURL: "https://box.tail1.ts.net:3001/", CreatedAt: 1, UpdatedAt: 1},
		{ID: "twin", HostID: "local", Name: "Twin", Kind: "link", Owner: "user", Source: "discovered",
			Status: "active", URL: "http://box.tail1.ts.net:5199/", LocalURL: "http://127.0.0.1:5199/", Port: 5199, CreatedAt: 1, UpdatedAt: 1},
	}
	for _, a := range apps {
		if err := st.InsertApp(bg, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.InsertExposure(bg, store.Exposure{ID: "ts:3001", AppID: "own", Kind: store.KindTailscaleServe, RemotePort: 3001,
		Target: "http://127.0.0.1:5199", URL: "https://box.tail1.ts.net:3001/", Managed: true, CreatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	scan := func() {
		t.Helper()
		now += 60_000
		if _, err := svc.Discovery.Scan(bg); err != nil {
			t.Fatal(err)
		}
	}
	app := func(id string) store.App {
		t.Helper()
		a, err := st.GetApp(bg, id)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	// The user exposes Immich by hand, in the foreground: the next scan gives
	// the app the address, as adopting it after the entry would have. The
	// entry Hearth made for "own" is not the user's, so "twin", on the same
	// port, gets nothing from it.
	ts.raw = `{"TCP":{"3001":{"HTTPS":true},"8446":{"HTTPS":true}},
	  "Web":{"box.tail1.ts.net:3001":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:5199"}}},
	         "box.tail1.ts.net:8446":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:5199"}}}},
	  "Foreground":{"a1":{"TCP":{"3000":{"HTTPS":true}},"Web":{"box.tail1.ts.net:3000":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:2283"}}}}}}}`
	const want = "https://box.tail1.ts.net:3000/"
	scan()
	if a := app("immich"); a.RemoteURL != want || a.Kind != "link" || a.Managed {
		t.Fatalf("immich = %+v", a)
	}
	if c, err := st.Reads().GetCandidate(bg, "port:2283"); err != nil || c.RemoteURL != want || c.URL != want {
		t.Fatalf("candidate = %+v err = %v", c, err)
	}
	// The network page, which writes nothing, shows what the scan recorded.
	ns, err := svc.Network.State(bg)
	if err != nil {
		t.Fatal(err)
	}
	if r := remoteOf(t, ns, "immich"); r.State != RemoteManual || r.Managed || r.Port != 3000 || r.URL != want {
		t.Fatalf("the network page: %+v", r)
	}
	if a := app("own"); a.RemoteURL != "https://box.tail1.ts.net:3001/" || a.UpdatedAt != 1 {
		t.Fatalf("an app of Hearth's own was touched: %+v", a)
	}
	if a := app("twin"); a.RemoteURL != "https://box.tail1.ts.net:8446/" {
		t.Fatalf("twin takes the user's entry, not Hearth's: %+v", a)
	}

	// Nothing moved: the next scan writes nothing.
	stamp := app("immich").UpdatedAt
	scan()
	if a := app("immich"); a.RemoteURL != want || a.UpdatedAt != stamp {
		t.Fatalf("written again: %+v", a)
	}

	// Tailscale out of reach: what is recorded stays.
	ts.unreachable = true
	scan()
	if a := app("immich"); a.RemoteURL != want || a.UpdatedAt != stamp {
		t.Fatalf("the address was dropped while tailscaled was out of reach: %+v", a)
	}

	// The entry is gone: the next scan forgets the address.
	ts.unreachable = false
	ts.raw = `{}`
	scan()
	if a := app("immich"); a.RemoteURL != "" || a.UpdatedAt <= stamp {
		t.Fatalf("the address outlived its entry: %+v", a)
	}
	if ns, err := svc.Network.State(bg); err != nil {
		t.Fatal(err)
	} else if r := remoteOf(t, ns, "immich"); r.State != RemoteManualPending {
		t.Fatalf("the network page after: %+v", r)
	}
}

type statusFlakyServe struct {
	*fakeTailnet
	statusErr bool
}

func (s *statusFlakyServe) Status(ctx context.Context) (tailscale.Status, error) {
	if s.statusErr {
		return tailscale.Status{}, errors.New("status unavailable")
	}
	return s.fakeTailnet.Status(ctx)
}

func TestScanKeepsNonSelfServeRemoteURL(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{procs: map[uint64]discover.Proc{41001: {Name: "node"}}}
	src.listeners = []discover.Listen{{Port: 2283, Bind: discover.BindAll, Inodes: []uint64{41001}}}
	src.setProbes(map[int]discover.Probe{2283: {HTML: true, Status: 200, Title: "Immich"}})
	tn := newFakeTailnet(`{}`)
	svc, st := newDiscSvc(t, src, tn, nil, &now)
	ts := &statusFlakyServe{fakeTailnet: tn}
	svc.Discovery.d.Tailnet = ts

	const (
		remoteHostURL   = "https://other.tail1.ts.net:8096/"
		customProxyURL  = "https://immich.example.com/"
		selfTailnetURL  = "https://box.tail1.ts.net:3000/"
	)
	apps := []store.App{
		// Link app pointing to a service on another machine (appLocalPort == 0).
		{ID: "remote-jf", HostID: "local", Name: "Remote Jellyfin", Kind: "link", Owner: "user", Source: "manual",
			Status: "active", URL: "http://192.168.1.50:8096/", LocalURL: "http://192.168.1.50:8096/", RemoteURL: remoteHostURL, CreatedAt: 1, UpdatedAt: 1},
		// Link app on this machine with a custom HTTPS reverse-proxy domain.
		{ID: "custom-immich", HostID: "local", Name: "Immich Custom", Kind: "link", Owner: "user", Source: "discovered",
			Status: "active", URL: "http://127.0.0.1:2283/", LocalURL: "http://127.0.0.1:2283/", Port: 2283, RemoteURL: customProxyURL, CreatedAt: 1, UpdatedAt: 1},
		// Link app on this machine with a self-tailnet HTTPS address.
		{ID: "self-immich", HostID: "local", Name: "Immich Self", Kind: "link", Owner: "user", Source: "discovered",
			Status: "active", URL: "http://127.0.0.1:2283/", LocalURL: "http://127.0.0.1:2283/", Port: 2283, RemoteURL: selfTailnetURL, CreatedAt: 1, UpdatedAt: 1},
	}
	for _, a := range apps {
		if err := st.InsertApp(bg, a); err != nil {
			t.Fatal(err)
		}
	}
	scan := func() {
		t.Helper()
		now += 60_000
		if _, err := svc.Discovery.Scan(bg); err != nil {
			t.Fatal(err)
		}
	}
	app := func(id string) store.App {
		t.Helper()
		a, err := st.GetApp(bg, id)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}

	// 1. Status fails (dnsName == "") while GetServeConfig returns {}: even the
	// self-tailnet URL must not be cleared when we cannot tell who we are.
	ts.statusErr = true
	scan()
	if a := app("remote-jf"); a.RemoteURL != remoteHostURL || a.UpdatedAt != 1 {
		t.Fatalf("remote-jf changed: %+v", a)
	}
	if a := app("custom-immich"); a.RemoteURL != customProxyURL || a.UpdatedAt != 1 {
		t.Fatalf("custom-immich changed: %+v", a)
	}
	if a := app("self-immich"); a.RemoteURL != selfTailnetURL || a.UpdatedAt != 1 {
		t.Fatalf("self-immich cleared while status failed: %+v", a)
	}

	// 2. Status succeeds with empty serve config: remote-jf and custom-immich
	// still keep their remote_url; self-immich forgets its gone serve entry.
	ts.statusErr = false
	scan()
	if a := app("remote-jf"); a.RemoteURL != remoteHostURL || a.UpdatedAt != 1 {
		t.Fatalf("remote-jf cleared on empty serve: %+v", a)
	}
	if a := app("custom-immich"); a.RemoteURL != customProxyURL || a.UpdatedAt != 1 {
		t.Fatalf("custom-immich cleared on empty serve: %+v", a)
	}
	if a := app("self-immich"); a.RemoteURL != "" {
		t.Fatalf("self-immich should forget gone serve entry: %+v", a)
	}

	// 3. A manual serve entry appears for local port 2283: remote-jf and
	// custom-immich still keep their own remote_url without being overwritten.
	ts.raw = `{"TCP":{"3000":{"HTTPS":true}},
	  "Web":{"box.tail1.ts.net:3000":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:2283"}}}}}`
	scan()
	if a := app("remote-jf"); a.RemoteURL != remoteHostURL || a.UpdatedAt != 1 {
		t.Fatalf("remote-jf overwritten by local serve entry: %+v", a)
	}
	if a := app("custom-immich"); a.RemoteURL != customProxyURL || a.UpdatedAt != 1 {
		t.Fatalf("custom-immich overwritten by local serve entry: %+v", a)
	}
	if a := app("self-immich"); a.RemoteURL != selfTailnetURL {
		t.Fatalf("self-immich did not follow manual serve entry: %+v", a)
	}
}

func TestScanFoldsServeOnlyProxyPortIntoPrimaryApp(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		// Empty procs simulates /proc/<pid>/fd being unreadable across user namespaces.
		procs: map[uint64]discover.Proc{},
		listeners: []discover.Listen{
			{Port: 18789, Bind: discover.BindLoopback, Loopback: true},
			{Port: 40039, Bind: discover.BindLoopback, Loopback: true},
		},
		probeFn: func(_ context.Context, rawURL string) (discover.Probe, error) {
			switch rawURL {
			case "http://127.0.0.1:18789/":
				return discover.Probe{HTML: true, Status: 200, Title: "OpenClaw Control"}, nil
			case "http://127.0.0.1:40039/":
				return discover.Probe{HTML: false, Status: 403}, nil
			case "https://omarchy.tailb07d66.ts.net/":
				return discover.Probe{HTML: true, Status: 200, Title: "OpenClaw Control"}, nil
			default:
				return discover.Probe{}, errors.New("unexpected probe: " + rawURL)
			}
		},
	}
	const serveJSON = `{
		"Foreground": {
			"76db2d8be6401bdf": {
				"TCP": {"443": {"HTTPS": true}},
				"Web": {"omarchy.tailb07d66.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:40039"}}}}
			}
		}
	}`
	tn := newFakeTailnet(serveJSON)
	tn.dns = "omarchy.tailb07d66.ts.net."
	svc, st := newDiscSvc(t, src, tn, nil, &now)

	scan := func() []Candidate {
		t.Helper()
		now += 60_000
		res, err := svc.Discovery.Scan(bg)
		if err != nil {
			t.Fatal(err)
		}
		return res.Candidates
	}

	// 1. First scan folds serve-only port 40039 into primary port 18789.
	cands := scan()
	if len(cands) != 1 {
		t.Fatalf("candidates = %d, want 1: %+v", len(cands), cands)
	}
	c := cands[0]
	const wantRemote = "https://omarchy.tailb07d66.ts.net/"
	if c.ID != "port:18789" || c.LocalURL != "http://127.0.0.1:18789/" ||
		c.RemoteURL != wantRemote || c.URL != wantRemote || !reflect.DeepEqual(c.AltPorts, []int{40039}) {
		t.Fatalf("folded candidate = %+v", c)
	}

	// 2. An already-adopted app on port 18789 with empty remote_url gets
	// the folded port's tailscale serve URL via followServeEntries.
	if err := st.InsertApp(bg, store.App{
		ID: "openclaw-control", HostID: "local", Name: "OpenClaw Control", Kind: "link",
		Owner: "user", Source: "discovered", Status: "active",
		LocalURL: "http://127.0.0.1:18789/", Port: 18789, CreatedAt: 1, UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}
	scan()
	app, err := st.GetApp(bg, "openclaw-control")
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != wantRemote {
		t.Fatalf("adopted app remote_url = %q, want %q", app.RemoteURL, wantRemote)
	}
	stamp := app.UpdatedAt

	// Subsequent scan with no change keeps remote_url and UpdatedAt.
	scan()
	app, err = st.GetApp(bg, "openclaw-control")
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != wantRemote || app.UpdatedAt != stamp {
		t.Fatalf("subsequent scan altered app: %+v", app)
	}

	// 3. Removing the foreground serve entry clears openclaw-control.RemoteURL.
	tn.raw = `{}`
	scan()
	app, err = st.GetApp(bg, "openclaw-control")
	if err != nil {
		t.Fatal(err)
	}
	if app.RemoteURL != "" {
		t.Fatalf("app remote_url after serve entry removed = %q, want empty", app.RemoteURL)
	}
}

func TestScanExcludesHearthItself(t *testing.T) {
	// M4 TS2 FAIL1: the scan runs in another process than serve, so the
	// configured listen (7700, the default) points nowhere while serve listens
	// on 7794; the /proc exe match must still keep it off the list.
	var now int64 = 1000
	src := &fakeSource{
		listeners: []discover.Listen{
			{Port: 5291, Bind: discover.BindLoopback, Inodes: []uint64{11}},
			{Port: 7794, Bind: discover.BindLoopback, Inodes: []uint64{12}},
		},
		procs: map[uint64]discover.Proc{
			11: {Name: "python"},
			12: {Name: "hearth", Exe: discSelfExe},
		},
	}
	src.setProbes(map[int]discover.Probe{5291: {HTML: true, Status: 200, Title: "Demo W"}})
	svc, _ := newDiscSvc(t, src, newFakeTailnet("{}"), nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, c := range res.Candidates {
		seen[c.Port] = true
	}
	if seen[7794] {
		t.Fatalf("candidates contain Hearth itself: %+v", res.Candidates)
	}
	if !seen[5291] {
		t.Fatalf("5291 missing from candidates: %+v", res.Candidates)
	}
}

// waitFor polls cond every 2ms until it holds or the timeout passes.
func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// TestBuildCandidateNames pins the name rule: fingerprint, container, usable
// 2xx/3xx page title, process, then the port.
func TestBuildCandidateNames(t *testing.T) {
	page := func(status int, title string) discover.Probe {
		return discover.Probe{HTML: true, Status: status, Title: title}
	}
	const day = 24 * 60 * 60 * 1000
	in := scanInput{
		// the stock 404 page of a service nobody knows, process unknown
		listeners: []discover.Listen{
			{Port: 3001, Bind: discover.BindLoopback, Inodes: []uint64{1}},
			{Port: 3002, Bind: discover.BindLoopback, Inodes: []uint64{2}},
			{Port: 3003, Bind: discover.BindLoopback, Inodes: []uint64{3}},
			{Port: 3004, Bind: discover.BindLoopback, Inodes: []uint64{4}},
			{Port: 3005, Bind: discover.BindLoopback, Inodes: []uint64{5}},
			{Port: 3006, Bind: discover.BindLoopback, Inodes: []uint64{6}},
			{Port: 3007, Bind: discover.BindLoopback, Inodes: []uint64{7}},
		},
		processes: map[uint64]discover.Proc{
			2: {Name: "caddy"}, 3: {Name: "python3"}, 4: {Name: "python3"}, 5: {Name: "node"},
		},
		probes: map[int]discover.Probe{
			3001: page(404, ""),                        // nothing to go on
			3002: page(401, "Sign in · Gitea"),         // the title still fingerprints
			3003: page(401, "Welcome to my dashboard"), // a 4xx title is not a name
			3004: page(200, "My Tool"),                 // usable 2xx title wins over generic process
			3005: page(200, "Loading..."),              // placeholder 2xx title falls back to process
			3006: page(200, "Home Assistant"),          // space-separated title fingerprints
			3007: {HTML: true, Status: 401, Hint: "plex"},
		},
		scanAt: day,
	}
	rows := buildCandidates(in)
	want := map[string]string{
		"port:3001": "端口 3001", "port:3002": "Gitea", "port:3003": "python3",
		"port:3004": "My Tool", "port:3005": "node", "port:3006": "Home Assistant", "port:3007": "Plex",
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v", rows)
	}
	for _, r := range rows {
		if r.Name != want[r.ID] {
			t.Errorf("%s name = %q, want %q", r.ID, r.Name, want[r.ID])
		}
	}
	if r := findByID(rows, "port:3002"); r.IconSlug != "gitea" {
		t.Errorf("a fingerprint found through the page title must still pick the icon: %+v", r)
	}
	if r := findByID(rows, "port:3006"); r.IconSlug != "home-assistant" {
		t.Errorf("home-assistant icon slug = %+v", r)
	}
	if r := findByID(rows, "port:3007"); r.IconSlug != "plex" {
		t.Errorf("plex icon slug = %+v", r)
	}
	// The title is kept for display; only the name ignores it.
	if r := findByID(rows, "port:3003"); r.Title != "Welcome to my dashboard" {
		t.Errorf("title = %q, want it kept", r.Title)
	}

	// A container outranks its process; the fingerprint outranks the container.
	in.containers = []discover.Container{
		{Name: "immich_server", Image: "ghcr.io/immich-app/immich-server:release", Ports: []discover.ContainerPort{{Public: 3003, Bind: discover.BindAll}}},
		{Name: "adminer", Image: "adminer:latest", Ports: []discover.ContainerPort{{Public: 3004, Bind: discover.BindAll}}},
	}
	in.listeners, in.processes = nil, nil // the same two ports, now published by containers
	rows = buildCandidates(in)
	if r := findByID(rows, "docker:immich_server:3003"); r.Name != "Immich" {
		t.Errorf("fingerprinted container = %+v", r)
	}
	if r := findByID(rows, "docker:adminer:3004"); r.Name != "adminer" || r.Process != "" {
		t.Errorf("plain container = %+v, want named after the container", r)
	}
}

// TestScanFallsBackToLoopback is the discovery blind spot: tailscale serve
// holds <tailnet-ip>:<port> while the real service listens on 127.0.0.1 with
// the same port. The bound address is probed first; when it is not a web
// page the loopback socket is, and the candidate is the loopback service.
func TestScanFallsBackToLoopback(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{
			// merged v4/v6-style row: loopback socket + tailnet socket, widened to BindIP
			{Port: 8096, Bind: discover.BindIP, IP: "100.64.0.1", Inodes: []uint64{20, 21}, Loopback: true},
			// bound to one LAN address only: there is no loopback socket to fall back to
			{Port: 8081, Bind: discover.BindIP, IP: "192.168.1.10", Inodes: []uint64{22}},
		},
		procs: map[uint64]discover.Proc{
			20: {Name: "jellyfin", Exe: "/usr/bin/jellyfin"}, 21: {Name: "tailscaled"}, 22: {Name: "docker-proxy"},
		},
	}
	probes := map[string]int{}
	src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		u, err := url.Parse(rawURL)
		if err != nil {
			return discover.Probe{}, err
		}
		src.mu.Lock()
		probes[u.Host]++
		src.mu.Unlock()
		switch u.Host {
		case "100.64.0.1:8096":
			return discover.Probe{}, errors.New("tls: first record does not look like a TLS handshake") // what serve answers to plain HTTP
		case "127.0.0.1:8096":
			return discover.Probe{HTML: true, Status: 200, Title: "Media Server"}, nil
		case "192.168.1.10:8081":
			return discover.Probe{HTML: false, Status: 200}, nil // JSON API
		}
		return discover.Probe{}, errors.New("connection refused")
	}
	svc, st := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 2 {
		t.Fatalf("candidates = %+v, want port:8096 (normal) and port:8081 (other)", res.Candidates)
	}
	byID := map[string]Candidate{}
	for _, c := range res.Candidates {
		byID[c.ID] = c
	}
	if byID["port:8096"].Other || !byID["port:8081"].Other {
		t.Fatalf("other flags: 8096=%v 8081=%v", byID["port:8096"].Other, byID["port:8081"].Other)
	}
	row, err := st.Reads().GetCandidate(bg, "port:8096")
	if err != nil {
		t.Fatal(err)
	}
	if row.Bind != "loopback" || row.BindIP != "" || row.LocalURL != "http://127.0.0.1:8096/" || row.URL != "" || row.Process != "jellyfin" || row.Name != "Media Server" {
		t.Fatalf("the candidate must be the loopback service (loopback-only, so no outside url): %+v", row)
	}
	// The LAN-bound JSON API is probed once at root (and lands in 发现 · 未采纳);
	// never through loopback, where it has no socket.
	for host, n := range map[string]int{"100.64.0.1:8096": 1, "127.0.0.1:8096": 1, "192.168.1.10:8081": 1, "127.0.0.1:8081": 0} {
		if probes[host] != n {
			t.Errorf("probed %s %d times, want %d", host, probes[host], n)
		}
	}
}

// TestScanKeepsBoundAddressWhenItAnswers: the fallback only kicks in when the
// bound address does not answer with a page; an IP-bound web service keeps
// its own address and LAN url.
func TestScanKeepsBoundAddressWhenItAnswers(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		listeners: []discover.Listen{{Port: 8096, Bind: discover.BindIP, IP: "100.64.0.1", Inodes: []uint64{21}, Loopback: true}},
		procs:     map[uint64]discover.Proc{21: {Name: "tailscaled"}},
	}
	src.probeFn = func(_ context.Context, rawURL string) (discover.Probe, error) {
		if strings.Contains(rawURL, "100.64.0.1") {
			return discover.Probe{HTML: true, Status: 200, Title: "Served over Tailscale"}, nil
		}
		return discover.Probe{HTML: true, Status: 200, Title: "Loopback copy"}, nil
	}
	svc, st := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)
	if _, err := svc.Discovery.Scan(bg); err != nil {
		t.Fatal(err)
	}
	row, err := st.Reads().GetCandidate(bg, "port:8096")
	if err != nil {
		t.Fatal(err)
	}
	if row.Bind != "ip" || row.BindIP != "100.64.0.1" || row.Title != "Served over Tailscale" ||
		row.LocalURL != "http://100.64.0.1:8096/" || row.URL != row.LocalURL {
		t.Fatalf("row = %+v, want the service on the bound address", row)
	}
}

// TestBuildCandidatesMergesPorts: the ports of one container, and the ports
// of one process running a fingerprinted service, become one candidate. The
// lowest port stands for the service and the rest go into alt_ports. A bare
// process name never merges anything.
func TestBuildCandidatesMergesPorts(t *testing.T) {
	page := func(title string) discover.Probe { return discover.Probe{HTML: true, Status: 200, Title: title} }
	ln := func(port int, ino uint64) discover.Listen {
		return discover.Listen{Port: port, Bind: discover.BindLoopback, Inodes: []uint64{ino}, Loopback: true}
	}
	in := scanInput{
		listeners: []discover.Listen{
			ln(3001, 1), ln(3002, 2), // one node process, fingerprinted both
			ln(3003, 3), ln(3004, 4), // two python3 processes, unknown service
			ln(3005, 5), ln(3006, 6), // same fingerprint, other binaries
		},
		processes: map[uint64]discover.Proc{
			1: {Name: "node", Exe: "/usr/bin/node"}, 2: {Name: "node", Exe: "/usr/bin/node"},
			3: {Name: "python3", Exe: "/usr/bin/python3"}, 4: {Name: "python3", Exe: "/usr/bin/python3"},
			5: {Name: "node", Exe: "/opt/grafana/bin/node"}, 6: {Name: "python3", Exe: "/usr/bin/python3"},
		},
		// Plex lists its https port first; jellyfin's second port is not a web page.
		containers: []discover.Container{
			{Name: "plex", Image: "plexinc/p-docker:latest", Ports: []discover.ContainerPort{{Public: 32469}, {Public: 32400}}},
			{Name: "jellyfin", Image: "jellyfin/jellyfin:latest", Ports: []discover.ContainerPort{{Public: 8096}, {Public: 8920}}},
		},
		probes: map[int]discover.Probe{
			3001: page("Grafana"), 3002: page("Grafana - Home"),
			3003: page("App One"), 3004: page("App Two"),
			3005: page("Grafana"), 3006: page("Grafana"),
			32400: page("Plex"), 32469: page("Plex"), 8096: page("Jellyfin"),
			// 8920 speaks TLS: it does not answer as a page, so it is not a port of the candidate at all
			8920: {HTML: false, Status: 200},
		},
		apps:      []App{{ID: "plex-alt", Kind: "service", Port: 32469}, App{ID: "kuma", Kind: "link", LocalURL: "http://127.0.0.1:3002/"}},
		scanAt:    7,
		selfPorts: map[int]bool{},
	}
	rows := buildCandidates(in)

	var got []string
	for _, r := range rows {
		got = append(got, fmt.Sprintf("%s name=%s alt=%v app=%s", r.ID, r.Name, r.AltPorts, r.AppID))
	}
	want := []string{
		"port:3001 name=Grafana alt=[3002] app=kuma",
		"port:3003 name=App One alt=[] app=",
		"port:3004 name=App Two alt=[] app=",
		"port:3005 name=Grafana alt=[] app=",
		"port:3006 name=Grafana alt=[] app=",
		"docker:jellyfin:8096 name=Jellyfin alt=[8920] app=",
		"docker:plex:32400 name=Plex alt=[32469] app=plex-alt",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The primary carries its own page and address; the folded port only shows in alt_ports.
	if r := findByID(rows, "docker:plex:32400"); r.Title != "Plex" || r.Port != 32400 {
		t.Fatalf("plex = %+v", r)
	}
}

// TestBuildCandidatesMergesFingerprintedWithoutProc: when /proc/<pid>/fd is
// unreadable (so process info is empty), multiple ports answering with the same
// service fingerprint (such as Plex 32400 and 32401) still merge into the lowest port.
func TestBuildCandidatesMergesFingerprintedWithoutProc(t *testing.T) {
	in := scanInput{
		listeners: []discover.Listen{
			{Port: 32400, Bind: discover.BindAll, Inodes: []uint64{101}},
			{Port: 32401, Bind: discover.BindLoopback, Inodes: []uint64{102}, Loopback: true},
		},
		processes: map[uint64]discover.Proc{},
		probes: map[int]discover.Probe{
			32400: {HTML: true, Status: 401, Hint: "plex"},
			32401: {HTML: true, Status: 401, Hint: "plex"},
		},
		lanIPv4:   "192.168.1.10",
		scanAt:    7,
		selfPorts: map[int]bool{},
	}
	rows := buildCandidates(in)
	if len(rows) != 1 {
		t.Fatalf("len(rows) = %d, want 1: %+v", len(rows), rows)
	}
	r := rows[0]
	if r.ID != "port:32400" || r.Name != "Plex" || r.IconSlug != "plex" || r.Port != 32400 ||
		len(r.AltPorts) != 1 || r.AltPorts[0] != 32401 {
		t.Fatalf("plex row = %+v", r)
	}
}

// TestScanMergesAndListsAltPorts runs the merge through a real scan: the
// candidate list carries alt_ports and a rescan replaces the list.
func TestScanMergesAndListsAltPorts(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		containers: []discover.Container{{Name: "plex", Image: "plexinc/p-docker:latest",
			Ports: []discover.ContainerPort{{Public: 32400}, {Public: 32469}}}},
	}
	src.probeFn = func(_ context.Context, _ string) (discover.Probe, error) {
		return discover.Probe{HTML: true, Status: 200, Title: "Plex"}, nil
	}
	svc, _ := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].ID != "docker:plex:32400" ||
		len(res.Candidates[0].AltPorts) != 1 || res.Candidates[0].AltPorts[0] != 32469 {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	// the second port stops answering pages: the candidate stays, without the alt port
	src.mu.Lock()
	src.containers[0].Ports = src.containers[0].Ports[:1]
	src.mu.Unlock()
	now += 60_000
	res, err = svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 || res.Candidates[0].AltPorts != nil || res.Candidates[0].FirstSeen != 1763100000000 {
		t.Fatalf("after the port went away = %+v", res.Candidates)
	}
}

func TestScanMergesAltURLsAndSyncsToAdoptedApp(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{
		lan: "192.168.1.10",
		containers: []discover.Container{{
			Name:  "plex",
			Image: "plexinc/p-docker:latest",
			Ports: []discover.ContainerPort{
				{Public: 32400, Bind: discover.BindAll},
				{Public: 32469, Bind: discover.BindAll},
			},
		}},
	}
	src.probeFn = func(_ context.Context, _ string) (discover.Probe, error) {
		return discover.Probe{HTML: true, Status: 200, Title: "Plex"}, nil
	}
	svc, st := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)
	res, err := svc.Discovery.Scan(bg)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Candidates) != 1 {
		t.Fatalf("candidates = %+v", res.Candidates)
	}
	if len(res.Candidates[0].AltURLs) != 1 || res.Candidates[0].AltURLs[0] != "http://192.168.1.10:32469/" {
		t.Fatalf("candidate alt_urls = %v, want [http://192.168.1.10:32469/]", res.Candidates[0].AltURLs)
	}

	app, err := svc.Discovery.Adopt(bg, ActorUser, res.Candidates[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(app.AltURLs) != 1 || app.AltURLs[0] != "http://192.168.1.10:32469/" {
		t.Fatalf("adopted app alt_urls = %v", app.AltURLs)
	}

	// Rescanning with a third port adds its address to the adopted app's alt_urls.
	src.mu.Lock()
	src.containers[0].Ports = append(src.containers[0].Ports, discover.ContainerPort{Public: 32470, Bind: discover.BindAll})
	src.mu.Unlock()
	now += 60_000
	if _, err := svc.Discovery.Scan(bg); err != nil {
		t.Fatal(err)
	}
	gotApp, err := st.GetApp(bg, app.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotApp.AltURLs) != 2 || gotApp.AltURLs[0] != "http://192.168.1.10:32469/" || gotApp.AltURLs[1] != "http://192.168.1.10:32470/" {
		t.Fatalf("synced app alt_urls = %v", gotApp.AltURLs)
	}
}

// TestSchedulerRescansWhenPortsMove: between the scheduled scans the
// scheduler reads the listening ports; a change triggers a scan, but not
// more often than once a minute. Each pass also purges candidates that went
// away more than a day ago.
func TestSchedulerRescansWhenPortsMove(t *testing.T) {
	var now int64 = 1763100000000
	one := []discover.Listen{{Port: 5291, Bind: discover.BindLoopback, Inodes: []uint64{11}, Loopback: true}}
	two := append(append([]discover.Listen(nil), one...),
		discover.Listen{Port: 5292, Bind: discover.BindLoopback, Inodes: []uint64{12}, Loopback: true})
	src := &fakeSource{listeners: one}
	src.setProbes(map[int]discover.Probe{
		5291: {HTML: true, Status: 200, Title: "Demo W"}, 5292: {HTML: true, Status: 200, Title: "Demo X"},
	})
	svc, st := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)

	// a candidate that went away two days ago and was never adopted
	stale := store.CandidateRow{ID: "port:9", Source: "port", Port: 9, Bind: "loopback", Name: "Stale", LocalURL: "http://127.0.0.1:9/"}
	if err := st.UpsertCandidates(bg, now-2*staleAge.Milliseconds(), []store.CandidateRow{stale}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCandidates(bg, now-staleAge.Milliseconds(), nil); err != nil {
		t.Fatal(err) // gone; last_seen stays two days back
	}

	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Discovery.RunScheduler(ctx, 5*time.Millisecond, time.Hour, 5*time.Millisecond)
	}()
	defer func() {
		cancel()
		<-done
	}()
	waitFor(t, "the first scan", 2*time.Second, func() bool { return src.scans() == 1 })
	waitFor(t, "the stale candidate to be purged", 2*time.Second, func() bool {
		_, err := st.Reads().GetCandidate(bg, "port:9")
		return errors.Is(err, store.ErrNotFound)
	})

	// A port appears. The set differs from the last scan, but that ran less
	// than a minute ago: several sweeps pass without a scan.
	src.setListeners(two)
	time.Sleep(60 * time.Millisecond)
	if n := src.scans(); n != 1 {
		t.Fatalf("scans = %d right after a change, want the rescan to wait for the minimum gap", n)
	}
	// A minute after the last scan the next sweep picks the change up.
	atomic.StoreInt64(&now, 1763100000000+rescanMinGap.Milliseconds())
	waitFor(t, "the rescan after the port change", 2*time.Second, func() bool { return src.scans() == 2 })
	waitFor(t, "the new candidate", 2*time.Second, func() bool {
		cs, err := svc.Discovery.Candidates(bg)
		return err == nil && len(cs) == 2
	})

	// The same changed set does not trigger anything more.
	atomic.StoreInt64(&now, 1763100000000+5*rescanMinGap.Milliseconds())
	time.Sleep(60 * time.Millisecond)
	if n := src.scans(); n != 2 {
		t.Fatalf("scans = %d with the ports unchanged since the last scan, want 2", n)
	}

	// The port goes away again: one more scan, once the gap has passed.
	src.setListeners(one)
	atomic.StoreInt64(&now, 1763100000000+6*rescanMinGap.Milliseconds())
	waitFor(t, "the rescan after the port left", 2*time.Second, func() bool { return src.scans() == 3 })
	waitFor(t, "the candidate to be marked gone", 2*time.Second, func() bool {
		r, err := st.Reads().GetCandidate(bg, "port:5292")
		return err == nil && r.Gone
	})
}

// TestSchedulerWithoutProc: where there are no proc tables (macOS, the
// development machine) the periodic sweep neither scans nor purges.
func TestSchedulerWithoutProc(t *testing.T) {
	var now int64 = 1763100000000
	src := &fakeSource{noProc: true}
	svc, st := newDiscSvc(t, src, newFakeTailnet(""), nil, &now)
	stale := store.CandidateRow{ID: "port:9", Source: "port", Port: 9, Bind: "loopback", Name: "Stale", LocalURL: "http://127.0.0.1:9/"}
	if err := st.UpsertCandidates(bg, now-3*staleAge.Milliseconds(), []store.CandidateRow{stale}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCandidates(bg, now-staleAge.Milliseconds(), nil); err != nil {
		t.Fatal(err) // gone and well past the purge age
	}
	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		svc.Discovery.RunScheduler(ctx, time.Millisecond, time.Hour, 5*time.Millisecond)
	}()
	time.Sleep(80 * time.Millisecond)
	cancel()
	<-done
	if _, err := st.Reads().GetCandidate(bg, "port:9"); err != nil {
		t.Fatalf("without proc tables nothing may be purged: %v", err)
	}
}

// TestPortSignatureIgnoresWhatDiscoverySkips: Hearth's own port, the static
// hosting pool, the LAN access ports and the well-known system ports never
// count as a change.
func TestPortSignature(t *testing.T) {
	self := map[int]bool{7700: true}
	static, proxy := [2]int{17800, 17899}, [2]int{8500, 8599}
	base := []discover.Listen{
		{Port: 22, Bind: discover.BindAll}, {Port: 7700, Bind: discover.BindLoopback, Loopback: true},
		{Port: 17800, Bind: discover.BindLoopback, Loopback: true}, {Port: 8080, Bind: discover.BindAll},
	}
	sig := portSignature(base, self, static, proxy)
	if sig != "8080:all" {
		t.Fatalf("signature = %q, want only 8080", sig)
	}
	// a rebinding of the same port is a change too
	rebound := append([]discover.Listen(nil), base...)
	rebound[3].Bind = discover.BindLoopback
	if portSignature(rebound, self, static, proxy) == sig {
		t.Fatal("a port that changes its bind class must change the signature")
	}
	// static hosting and access ports coming and going under Hearth are not
	busy := append([]discover.Listen(nil), base...)
	busy = append(busy,
		discover.Listen{Port: 17801, Bind: discover.BindLoopback, Loopback: true},
		discover.Listen{Port: 8500, Bind: discover.BindAll}, discover.Listen{Port: 8599, Bind: discover.BindLoopback, Loopback: true},
		discover.Listen{Port: 3306, Bind: discover.BindAll})
	if portSignature(busy, self, static, proxy) != sig {
		t.Fatalf("signature = %q, want it unchanged by Hearth's own and skipped ports", portSignature(busy, self, static, proxy))
	}
	// the same ports through the scan's own filter
	in := scanInput{listeners: busy, selfPorts: self, staticPorts: static, proxyPorts: proxy}
	for _, l := range buildCandidates(in) {
		if l.Port == 8500 || l.Port == 8599 || l.Port == 17801 {
			t.Fatalf("an access port or static port became a candidate: %+v", l)
		}
	}
	if in.proxyPorts != proxy {
		t.Fatal("the access port pool must reach the scan")
	}
}

func TestBuildCandidatesDirectIPs(t *testing.T) {
	in := scanFixture(t)
	in.remote = map[int]string{}
	in.lanIPv4 = "192.168.1.162"
	in.tailscaleIP = "100.64.0.2"
	rows := buildCandidates(in)
	im := findByID(rows, "docker:immich_server:2283")
	if im.LocalURL != "http://192.168.1.162:2283/" || im.RemoteURL != "http://100.64.0.2:2283/" || im.URL != "http://192.168.1.162:2283/" {
		t.Fatalf("immich = %+v, want direct LAN & Tailscale IP URLs", im)
	}
	oc := findByID(rows, "port:18789")
	if oc.LocalURL != "http://127.0.0.1:18789/" || oc.RemoteURL != "" || oc.URL != "" {
		t.Fatalf("loopback port:18789 = %+v, want loopback local_url only", oc)
	}
	// matchApp matches adopted app with non-loopback local_url
	in.apps = []App{{ID: "immich", Name: "Immich", Kind: "link", Source: "discovered", LocalURL: "http://192.168.1.162:2283/"}}
	rows = buildCandidates(in)
	if im = findByID(rows, "docker:immich_server:2283"); im.AppID != "immich" {
		t.Fatalf("matchApp did not match non-loopback local_url: AppID = %q", im.AppID)
	}
}

func TestBuildCandidatesCockpitAndCustomImmichTitle(t *testing.T) {
	in := scanInput{
		listeners: []discover.Listen{
			{Port: 9095, Bind: discover.BindAll},
			{Port: 9201, Bind: discover.BindAll},
		},
		probes: map[int]discover.Probe{
			9095: {HTML: true, Status: 200, Title: "Loading...", Hint: "cockpit"},
			9201: {HTML: true, Status: 200, Title: "迁移进度 · immich"},
		},
		lanIPv4: "192.168.1.162",
		scanAt:  1000,
	}
	rows := buildCandidates(in)

	cockpit := findByID(rows, "port:9095")
	if cockpit.Name != "Cockpit" || cockpit.IconSlug != "cockpit" || cockpit.NonHTML {
		t.Fatalf("cockpit = %+v, want Name=Cockpit, IconSlug=cockpit, NonHTML=false", cockpit)
	}

	custom := findByID(rows, "port:9201")
	if custom.Name != "迁移进度 · immich" || custom.IconSlug != "" || custom.NonHTML {
		t.Fatalf("custom = %+v, want Name='迁移进度 · immich', IconSlug='', NonHTML=false", custom)
	}
}
