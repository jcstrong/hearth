package service

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jcstrong/hearth/internal/builtin"
	"github.com/jcstrong/hearth/internal/hoststat"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/uikit"
)

// builtinEnv is a fresh database with the services on top of it. The clock
// moves a second on every call, so that updated_at tells a write from none.
type builtinEnv struct {
	t    *testing.T
	svc  *Services
	st   *store.Store
	host *fakeHost
	sec  int64
}

func newBuiltinEnv(t *testing.T) *builtinEnv {
	t.Helper()
	st, err := store.Open(bg, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	e := &builtinEnv{t: t, st: st, host: &fakeHost{}}
	e.svc = New(Deps{
		Store: st, Tailnet: newFakeTailnet("{}"), Outlet: &fakeOutlet{},
		Now:         func() time.Time { e.sec++; return time.Unix(e.sec, 0) },
		NewKey:      func() string { return "testkey" },
		HostMetrics: e.host,
	})
	return e
}

func (e *builtinEnv) ensure() {
	e.t.Helper()
	if err := e.svc.Apps.EnsureBuiltinApps(bg); err != nil {
		e.t.Fatal(err)
	}
}

func (e *builtinEnv) app(id string) store.App {
	e.t.Helper()
	a, err := e.st.GetApp(bg, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *builtinEnv) widgets(id string) []string {
	e.t.Helper()
	var names []string
	for _, w := range parseWidgets(e.app(id).Widgets) {
		names = append(names, w.Name)
	}
	return names
}

// storeWidgets writes an app's declarations straight into the store, past
// the checks every write goes through: the state a damaged or older store
// can be in.
func (e *builtinEnv) storeWidgets(id string, ws []WidgetDecl) {
	e.t.Helper()
	err := e.st.WithTx(bg, func(tx *store.Tx) error {
		m, err := tx.Reads.AppMeta(bg, id)
		if err != nil {
			return err
		}
		m.Widgets = widgetsRaw(ws)
		return tx.PutAppMeta(bg, id, m, e.sec+100)
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

// TestEnsureBuiltinApps: a fresh store gets both official apps whole; a
// second start writes nothing; what the user changed stays theirs; a size
// page that went missing is put back, next to whatever was attached since.
func TestEnsureBuiltinApps(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	for _, a := range builtin.Apps() {
		row := e.app(a.ID)
		if row.Kind != "builtin" || row.Source != "builtin" || row.Owner != "hearth" || row.Name != a.Name || row.Description != a.Description {
			t.Errorf("%s: kind %q, source %q, owner %q, name %q", a.ID, row.Kind, row.Source, row.Owner, row.Name)
		}
		if row.Port != 0 || row.LocalURL != "" || row.RemoteURL != "" || row.NotifyKey != "" || row.Status != "active" {
			t.Errorf("%s: an official app has an address, a port or a key: %+v", a.ID, row)
		}
		if got := parseWidgets(row.Widgets); !reflect.DeepEqual(got, shippedWidgets(a.ID)) {
			t.Errorf("%s: widgets %+v, want %+v", a.ID, got, shippedWidgets(a.ID))
		}
		for _, w := range parseWidgets(row.Widgets) {
			if w.EffectiveHosting() != WidgetHostingBuiltin || w.Source != WidgetSourcePage {
				t.Errorf("%s/%s: %+v is not a page that ships with Hearth", a.ID, w.Name, w)
			}
		}
		def, _ := e.st.Reads().AppIconDef(bg, a.ID)
		if def != `{"src":"`+builtin.IconRef(a.ID)+`"}` {
			t.Errorf("%s: icon definition %q", a.ID, def)
		}
		home, err := e.svc.UI.HomeApp(bg, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if home.Kind != "builtin" || home.Source != "builtin" || home.LanPort != 0 || home.Icon.Type != "builtin" || home.Icon.Builtin != a.ID {
			t.Errorf("%s on the home screen: kind %s, source %s, port %d, icon %+v", a.ID, home.Kind, home.Source, home.LanPort, home.Icon)
		}
	}
	if n := len(shippedWidgets(builtin.SystemID)[0].Sizes); n != 4 {
		t.Errorf("the machine status declares %d sizes, want s, m, l and xl", n)
	}
	if got := shippedWidgets(builtin.ContainersID)[0].Sizes; !reflect.DeepEqual(got, []uikit.Size{uikit.SizeM, uikit.SizeL}) {
		t.Errorf("the containers app declares %v, want m and l only", got)
	}

	// A never-saved home screen starts with「机器状态（XL）」and「容器（L）」
	// on desktop, degraded to L on phone, and hidden empty.
	wantSizes := map[LayoutID]uikit.Size{
		LayoutDesktopHorizontal: uikit.SizeXL,
		LayoutDesktopVertical:   uikit.SizeXL,
		LayoutPhoneVertical:     uikit.SizeL,
		LayoutPhoneHorizontal:   uikit.SizeL,
	}
	for _, id := range layoutIDs {
		l, err := e.svc.UI.Layout(bg, id)
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Items) != 2 || l.Items[0].AppID != builtin.SystemID || l.Items[0].Size != wantSizes[id] ||
			l.Items[1].AppID != builtin.ContainersID || l.Items[1].Size != uikit.SizeL || len(l.Hidden) != 0 {
			t.Errorf("layout %s initial = items %+v hidden %v", id, l.Items, l.Hidden)
		}
	}
	// Once the layout is saved without an official app, it goes into hidden
	// and subsequent starts do not put it back on the screen.
	if _, err := e.svc.UI.LayoutOp(bg, ActorUser, LayoutDesktopHorizontal, LayoutOp{Op: "remove", AppID: builtin.SystemID}, false); err != nil {
		t.Fatal(err)
	}
	e.ensure()
	if l, err := e.svc.UI.Layout(bg, LayoutDesktopHorizontal); err != nil || len(l.Items) != 1 || l.Items[0].AppID != builtin.ContainersID ||
		!reflect.DeepEqual(l.Hidden, []string{builtin.SystemID}) {
		t.Errorf("layout after removing system = items %+v hidden %v, err=%v", l.Items, l.Hidden, err)
	}

	// Starting again writes nothing.
	e.ensure()
	e.ensure()
	first := e.app(builtin.SystemID)
	e.ensure()
	if second := e.app(builtin.SystemID); second.UpdatedAt != first.UpdatedAt {
		t.Errorf("a start that changed nothing moved updated_at from %d to %d", first.UpdatedAt, second.UpdatedAt)
	}

	// The name and the icon are the user's once they changed them.
	name, icon := "楼下的主机", "🌡"
	if _, err := e.svc.UI.SetAppearance(bg, ActorUser, builtin.SystemID, AppearancePatch{Name: &name, Icon: &IconPatch{Src: &icon}}, false); err != nil {
		t.Fatal(err)
	}
	e.ensure()
	if row := e.app(builtin.SystemID); row.Name != name {
		t.Errorf("the name was put back: %q", row.Name)
	}
	if home, err := e.svc.UI.HomeApp(bg, builtin.SystemID); err != nil || home.Icon.Type != "emoji" || home.Icon.Emoji != icon {
		t.Errorf("the icon was put back: %+v, %v", home.Icon, err)
	}

	// A size page that went missing from the store is put back, next to a
	// widget the user attached.
	if _, err := e.svc.UI.UpsertWidget(bg, ActorUser, builtin.ContainersID, WidgetUpsertRequest{
		Name: "notes", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS},
		Template: &WidgetTemplate{Kind: TemplateStatus},
	}, false); err != nil {
		t.Fatal(err)
	}
	notes := []WidgetDecl{parseWidgets(e.app(builtin.ContainersID).Widgets)[1]}
	e.storeWidgets(builtin.ContainersID, notes)
	if got := e.widgets(builtin.ContainersID); strings.Join(got, ",") != "notes" {
		t.Fatalf("the setup left %q", got)
	}
	e.ensure()
	if got := e.widgets(builtin.ContainersID); strings.Join(got, ",") != "notes,summary" {
		t.Errorf("widgets after the start: %q, want notes then the shipped page", got)
	}

	// Where an attached widget holds a size the shipped page needs, the
	// shipped page waits and nothing is dropped.
	e.storeWidgets(builtin.ContainersID, []WidgetDecl{
		{Name: "wide", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM, uikit.SizeL}, Template: &WidgetTemplate{Kind: TemplateMetric}},
	})
	e.ensure()
	if got := e.widgets(builtin.ContainersID); strings.Join(got, ",") != "wide" {
		t.Errorf("widgets after the start: %q, want the user's wide and nothing dropped", got)
	}
}

// TestEnsureBuiltinAppsLeavesOtherAppsAlone: an id of an official app that
// an app of the user's has, or that a deleted app keeps, is not written over.
func TestEnsureBuiltinAppsLeavesOtherAppsAlone(t *testing.T) {
	e := newBuiltinEnv(t)
	mine := store.App{ID: builtin.SystemID, HostID: "local", Name: "Weather", Kind: "service", Owner: "cli", Source: "cli",
		Status: "active", Port: 5199, CreatedAt: 1, UpdatedAt: 1}
	if err := e.st.InsertApp(bg, mine); err != nil {
		t.Fatal(err)
	}
	gone := store.App{ID: builtin.ContainersID, HostID: "local", Name: "Old", Kind: "link", Owner: "cli", Source: "manual",
		Status: "active", CreatedAt: 1, UpdatedAt: 1}
	if err := e.st.InsertApp(bg, gone); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SoftDeleteApp(bg, builtin.ContainersID, 2); err != nil {
		t.Fatal(err)
	}
	e.ensure()
	if row := e.app(builtin.SystemID); row.Kind != "service" || row.Name != "Weather" || row.Widgets != "[]" || row.UpdatedAt != 1 {
		t.Errorf("the user's app was touched: %+v", row)
	}
	if _, err := e.st.GetApp(bg, builtin.ContainersID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a deleted app's id was written over: %v", err)
	}
}

// TestBuiltinWidgetHostingIsForBuiltinApps: only an official app may declare
// a page that ships inside Hearth.
func TestBuiltinWidgetHostingIsForBuiltinApps(t *testing.T) {
	decl := WidgetDecl{Name: "card", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, Page: &WidgetPage{Hosting: WidgetHostingBuiltin}}
	for _, kind := range []string{"service", "static", "link"} {
		err := validateWidgets(kind, []WidgetDecl{decl})
		if code(err) != "invalid_widget" || !strings.Contains(err.Error(), "only official apps") {
			t.Errorf("kind %s: %v", kind, err)
		}
	}
	if err := validateWidgets("builtin", []WidgetDecl{decl}); err != nil {
		t.Errorf("an official app may declare it: %v", err)
	}
	if err := validateWidgets("builtin", []WidgetDecl{
		{Name: "card", Source: WidgetSourcePage, Sizes: []uikit.Size{uikit.SizeS}, Page: &WidgetPage{Hosting: "nowhere"}},
	}); code(err) != "invalid_widget" {
		t.Errorf("an unknown hosting: %v", err)
	}
}

// TestBuiltinWidgetsStayAsShipped: the size pages the binary ships are part
// of their official app. No write replaces or removes them; a widget may be
// attached next to them, in a size they leave free.
func TestBuiltinWidgetsStayAsShipped(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	const sys, ctr = builtin.SystemID, builtin.ContainersID
	other := WidgetDecl{Name: "other", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS}, Template: &WidgetTemplate{Kind: TemplateStatus}}

	cases := []struct {
		name string
		run  func() error
	}{
		{"a list without the shipped page", func() error {
			_, err := e.svc.UI.SetMeta(bg, ActorUser, sys, AppMetaPatch{Widgets: &[]WidgetDecl{other}}, false)
			return err
		}},
		{"a list where the shipped page is another widget", func() error {
			ws := append([]WidgetDecl(nil), shippedWidgets(sys)...)
			ws[0].Page.Hosting = WidgetHostingHearth
			ws[0].Page.Version = 1
			_, err := e.svc.UI.SetMeta(bg, ActorUser, sys, AppMetaPatch{Widgets: &ws}, false)
			return err
		}},
		{"an embed widget under the shipped page's name", func() error {
			_, err := e.svc.UI.UpsertWidget(bg, ActorUser, sys, WidgetUpsertRequest{
				Name: "overview", Source: WidgetSourceEmbed, Sizes: []uikit.Size{uikit.SizeS}, Embed: &WidgetEmbed{URL: "http://192.168.1.10:8080/"},
			}, false)
			return err
		}},
		{"the shipped page with other sizes", func() error {
			_, err := e.svc.UI.UpsertWidget(bg, ActorUser, sys, WidgetUpsertRequest{
				Name: "overview", Source: WidgetSourcePage, Hosting: WidgetHostingBuiltin, Sizes: []uikit.Size{uikit.SizeS, uikit.SizeM},
			}, false)
			return err
		}},
		{"another page said to ship with Hearth", func() error {
			_, err := e.svc.UI.UpsertWidget(bg, ActorUser, sys, WidgetUpsertRequest{
				Name: "extra", Source: WidgetSourcePage, Hosting: WidgetHostingBuiltin, Sizes: []uikit.Size{uikit.SizeS},
			}, false)
			return err
		}},
		{"removing the shipped page", func() error {
			_, err := e.svc.UI.RemoveWidget(bg, ActorUser, sys, "overview", false)
			return err
		}},
	}
	for _, c := range cases {
		if err := c.run(); code(err) != "widget_builtin" {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	// Asking for the shipped page as it is changes nothing.
	res, err := e.svc.UI.UpsertWidget(bg, ActorUser, sys, WidgetUpsertRequest{
		Name: "overview", Source: WidgetSourcePage, Hosting: WidgetHostingBuiltin, Sizes: []uikit.Size{uikit.SizeS, uikit.SizeM, uikit.SizeL, uikit.SizeXL},
	}, false)
	if err != nil || res.ChangeID != "" {
		t.Errorf("the shipped page asked for as it is: %+v, %v", res, err)
	}

	// Another widget goes next to it, in a size it leaves free.
	if _, err := e.svc.UI.UpsertWidget(bg, ActorUser, ctr, WidgetUpsertRequest{
		Name: "notes", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeS}, Template: &WidgetTemplate{Kind: TemplateStatus},
	}, false); err != nil {
		t.Fatalf("a widget in a free size: %v", err)
	}
	if got := e.widgets(ctr); strings.Join(got, ",") != "summary,notes" {
		t.Errorf("widgets: %q", got)
	}
	_, err = e.svc.UI.UpsertWidget(bg, ActorUser, ctr, WidgetUpsertRequest{
		Name: "wide", Source: WidgetSourceTemplate, Sizes: []uikit.Size{uikit.SizeM}, Template: &WidgetTemplate{Kind: TemplateMetric},
	}, false)
	if code(err) != "widget_size_taken" {
		t.Errorf("a widget in a size the shipped page has: %v", err)
	}
	if got := e.widgets(ctr); strings.Join(got, ",") != "summary,notes" {
		t.Errorf("widgets after the refused write: %q", got)
	}
}

// TestResolveBuiltinWidget: a size page that ships with Hearth is resolved
// to its file; anything else about it is not found.
func TestResolveBuiltinWidget(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	tgt, err := e.svc.UI.ResolveWidget(bg, builtin.SystemID, "overview")
	if err != nil || tgt.FS == nil || tgt.Name != "pages/system/w/overview.html" || tgt.FilePath != "" || tgt.UpstreamURL != "" {
		t.Fatalf("target %+v, %v", tgt, err)
	}
	if _, err := e.svc.UI.ResolveWidget(bg, builtin.SystemID, "summary"); code(err) != "widget_not_found" {
		t.Errorf("a page the machine status does not ship: %v", err)
	}
	if _, err := e.svc.UI.ResolveWidget(bg, "weather", "overview"); code(err) != "widget_not_found" {
		t.Errorf("an app that is not there: %v", err)
	}
	// An app of another kind with such a declaration in the store, which no
	// write can produce, gets no page.
	if _, err := e.svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "Weather", URL: "http://192.168.1.10:8080/"}); err != nil {
		t.Fatal(err)
	}
	e.storeWidgets("weather", shippedWidgets(builtin.SystemID))
	if _, err := e.svc.UI.ResolveWidget(bg, "weather", "overview"); code(err) != "widget_not_found" {
		t.Errorf("a page of the binary served for another app: %v", err)
	}
}

// TestBuiltinIcon: the icon reference of an official app is one of the
// accepted references, names the app, and the user may replace it.
func TestBuiltinIcon(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	if err := validateIconRef("src", "builtin:system", true); err != nil {
		t.Errorf("a reference to an official app's icon: %v", err)
	}
	if err := validateIconRef("dark", "builtin:system", false); err != nil {
		t.Errorf("a reference to an official app's icon: %v", err)
	}
	if err := validateIconRef("src", "builtin:weather", true); code(err) != "invalid_icon" {
		t.Errorf("a reference to no official app: %v", err)
	}
	emoji := "🌡"
	res, err := e.svc.UI.SetAppearance(bg, ActorUser, builtin.SystemID, AppearancePatch{Icon: &IconPatch{Src: &emoji}}, false)
	if err != nil || res.Result.Icon.Type != "emoji" || res.Result.Icon.Builtin != "" {
		t.Errorf("the user's icon: %+v, %v", res, err)
	}
	ref := "builtin:containers"
	res, err = e.svc.UI.SetAppearance(bg, ActorUser, builtin.SystemID, AppearancePatch{Icon: &IconPatch{Src: &ref}}, false)
	if err != nil || res.Result.Icon != (IconMeta{Type: "builtin", Builtin: builtin.ContainersID, Glyph: res.Result.Icon.Glyph}) {
		t.Errorf("the icon of an official app, set by hand: %+v, %v", res, err)
	}
}

// TestBuiltinIDsAreKept: no app of the user's is published or added under
// the id of an official app, on a store that does not hold them yet.
func TestBuiltinIDsAreKept(t *testing.T) {
	e := newBuiltinEnv(t)
	_, err := e.svc.Apps.Publish(bg, PublishRequest{Name: "Weather", ID: builtin.SystemID, Port: 5199})
	if code(err) != "invalid_argument" || !strings.Contains(err.Error(), "kept for an official app") {
		t.Errorf("publish under a kept id: %v", err)
	}
	app, err := e.svc.Apps.AddLink(bg, ActorUser, NewLinkApp{Name: "System", URL: "http://192.168.1.10:8080/"})
	if err != nil || app.ID != "system-2" {
		t.Errorf("a link named like an official app got the id %q, %v", app.ID, err)
	}
}

// TestBuiltinAppsAreReadOnly: an official app cannot be deleted or exposed,
// has nothing to forward or to probe, on top of what was already so.
func TestBuiltinAppsAreReadOnly(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	for _, id := range []string{builtin.SystemID, builtin.ContainersID} {
		if _, err := e.svc.Apps.Delete(bg, id); code(err) != "app_builtin" {
			t.Errorf("%s: delete: %v", id, err)
		}
		for _, keep := range []bool{false, true} {
			if _, err := e.svc.Apps.Unpublish(bg, id, keep); code(err) != "app_builtin" {
				t.Errorf("%s: unpublish, keep serve %v: %v", id, keep, err)
			}
			if _, err := e.svc.Apps.PlanUnpublish(bg, id, keep); code(err) != "app_builtin" {
				t.Errorf("%s: the plan of an unpublish, keep serve %v: %v", id, keep, err)
			}
		}
		if _, err := e.svc.Apps.Expose(bg, id); code(err) != "not_exposable" {
			t.Errorf("%s: expose: %v", id, err)
		}
		if _, err := e.svc.Apps.Unexpose(bg, id); code(err) != "not_exposable" {
			t.Errorf("%s: unexpose: %v", id, err)
		}
		if _, err := e.st.GetApp(bg, id); err != nil {
			t.Errorf("%s did not survive the attempts: %v", id, err)
		}
		a := e.app(id)
		if _, probed := probeApp(bg, e.svc.Apps.d, a); probed {
			t.Errorf("%s is probed for its health", id)
		}
		if target := e.svc.Apps.d.lanTarget(a); target != "" {
			t.Errorf("%s has something to forward to: %q", id, target)
		}
	}
}

// TestBuiltinAppContext: what an agent is told about an official app.
func TestBuiltinAppContext(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	c, err := e.svc.UI.AppContext(bg, builtin.SystemID)
	if err != nil {
		t.Fatal(err)
	}
	if c.Owner != "hearth" || c.CanExpose || c.Notify.Endpoint != "" || c.Exposure != nil {
		t.Errorf("context: owner %q, can expose %v, notify %+v, exposure %+v", c.Owner, c.CanExpose, c.Notify, c.Exposure)
	}
	for _, want := range []string{"- 类型: 官方", "官方应用: 只读", "/apps/system/api/metrics", "/apps/system/", "不能替换或删除"} {
		if !strings.Contains(c.Prompt, want) {
			t.Errorf("the prompt lacks %q:\n%s", want, c.Prompt)
		}
	}
}

// frameForTest is a complete frame of an example machine, in the shape the
// pages read.
func frameForTest() *hoststat.Frame {
	busy, idle, rx, tx, read, write := 25.0, 0.0, 1100000.0, 250000.0, 314572.8, 629145.6
	up := uint64(2015045)
	at := time.Date(2026, 11, 25, 12, 0, 10, 0, time.UTC)
	return &hoststat.Frame{
		At: at, Supported: true, Hostname: "box",
		CPU:       hoststat.CPU{Cores: 2, Model: "Example CPU", Percent: &busy, CorePercent: []*float64{&busy, &idle}},
		Memory:    &hoststat.Usage{Total: 8 << 30, Used: 4 << 30, Free: 4 << 30, Percent: 50},
		Load:      &hoststat.Load{Load1: 0.5, Load5: 0.4, Load15: 0.3},
		Uptime:    &up,
		System:    hoststat.System{OS: "Example Linux 12", Kernel: "6.0.0-00-example", Arch: "x86_64"},
		Disks:     hoststat.Disks{Mounts: []hoststat.Disk{{Mount: "/", Device: "/dev/sda1", FSType: "ext4"}}, Read: &read, Write: &write},
		Net:       hoststat.Net{Interfaces: []string{"eth0"}, Rx: &rx, Tx: &tx, History: []hoststat.NetPoint{{At: at, RxBps: rx, TxBps: tx}}},
		Processes: &hoststat.Processes{Top: []hoststat.Process{{PID: 421, Name: "hearth", CPUPercent: 3, MemoryBytes: 1 << 20}}},
		Docker:    &hoststat.Docker{State: hoststat.DockerOK},
		Containers: &hoststat.Containers{List: []hoststat.Container{
			{ID: "a1", Name: "weather", Image: "weather:1", State: "running", Status: "Up 3 days", Memory: &hoststat.ContainerMemory{Current: 100, InactiveFile: 30}},
			{ID: "b2", Name: "nas", Image: "nas:2", State: "exited", Status: "Exited (0) 2 hours ago"},
			{ID: "c3", Name: "db", Image: "db:3", State: "running", Status: "Up 2 days", Memory: &hoststat.ContainerMemory{Current: 200, InactiveFile: 50, Limit: 1000}},
			{ID: "d4", Name: "worker", Image: "worker:4", State: "restarting", Status: "Restarting (1) 10 seconds ago"},
		}},
		History:     []hoststat.Point{{At: at, CPU: 25, Mem: 50}},
		Unavailable: []string{"cpu.model: read /proc/cpuinfo: permission denied", "containers: nothing"},
	}
}

// TestBuiltinMetrics: the data endpoint of each official app is its own part
// of the frame, in the shape the pages are written against.
func TestBuiltinMetrics(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	e.host.frame, e.host.running = frameForTest(), true

	const systemWant = `{
	  "at": "2026-11-25T12:00:10Z", "hostname": "box",
	  "cpu": {"cores": 2, "model": "Example CPU", "percent": 25, "core_percent": [25, 0]},
	  "memory": {"total": 8589934592, "used": 4294967296, "free": 4294967296, "percent": 50},
	  "load": {"load1": 0.5, "load5": 0.4, "load15": 0.3},
	  "uptime_sec": 2015045,
	  "system": {"os": "Example Linux 12", "kernel": "6.0.0-00-example", "arch": "x86_64"},
	  "disks": {"mounts": [{"mount": "/", "device": "/dev/sda1", "fstype": "ext4"}], "read_bps": 314572.8, "write_bps": 629145.6},
	  "net": {"interfaces": ["eth0"], "rx_bps": 1100000, "tx_bps": 250000,
	          "history": [{"at": "2026-11-25T12:00:10Z", "rx_bps": 1100000, "tx_bps": 250000}]},
	  "processes": {"top": [{"pid": 421, "name": "hearth", "cpu_percent": 3, "memory_bytes": 1048576}]},
	  "containers": {"total": 4, "running": 2, "stopped": 1, "restarting": 1, "list": [
	    {"name": "weather", "state": "running", "memory_bytes": 70},
	    {"name": "nas", "state": "exited"},
	    {"name": "db", "state": "running", "memory_bytes": 150},
	    {"name": "worker", "state": "restarting"}]},
	  "docker": {"state": "ok"},
	  "history": [{"at": "2026-11-25T12:00:10Z", "cpu": 25, "mem": 50}],
	  "unavailable": ["cpu.model: read /proc/cpuinfo: permission denied"]
	}`
	const containersWant = `{
	  "at": "2026-11-25T12:00:10Z", "hostname": "box",
	  "containers": {"total": 4, "running": 2, "stopped": 1, "restarting": 1, "list": [
	    {"id": "a1", "name": "weather", "image": "weather:1", "state": "running", "status": "Up 3 days", "memory_bytes": 70},
	    {"id": "b2", "name": "nas", "image": "nas:2", "state": "exited", "status": "Exited (0) 2 hours ago"},
	    {"id": "c3", "name": "db", "image": "db:3", "state": "running", "status": "Up 2 days", "memory_bytes": 150, "memory_limit_bytes": 1000},
	    {"id": "d4", "name": "worker", "image": "worker:4", "state": "restarting", "status": "Restarting (1) 10 seconds ago"}]},
	  "docker": {"state": "ok"},
	  "unavailable": ["containers: nothing"]
	}`
	for _, c := range []struct{ id, want string }{{builtin.SystemID, systemWant}, {builtin.ContainersID, containersWant}} {
		got, err := e.svc.UI.Metrics(bg, c.id)
		if err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		assertJSON(t, c.id, got, c.want)
	}

	// Without Docker the containers are absent and the frame says why, with
	// a code a page can branch on and the reason in words.
	f := frameForTest()
	f.Containers, f.Docker = nil, &hoststat.Docker{State: hoststat.DockerDown, Detail: "nothing answers on the Docker socket"}
	e.host.frame = f
	got, _ := e.svc.UI.Metrics(bg, builtin.ContainersID)
	assertJSON(t, "containers without docker", got, `{
	  "at": "2026-11-25T12:00:10Z", "hostname": "box",
	  "docker": {"state": "down", "detail": "nothing answers on the Docker socket"},
	  "unavailable": ["containers: nothing"]}`)
	got, _ = e.svc.UI.Metrics(bg, builtin.SystemID)
	if m := got.(*SystemMetrics); m.Containers != nil || m.Docker.State != hoststat.DockerDown {
		t.Errorf("the machine status without docker: %+v", m)
	}
}

// TestBuiltinMetricsStates: what the endpoint says when it has nothing.
func TestBuiltinMetricsStates(t *testing.T) {
	e := newBuiltinEnv(t)
	e.ensure()
	if _, err := e.svc.UI.Metrics(bg, "weather"); code(err) != "not_found" {
		t.Errorf("an app that is not official: %v", err)
	}
	if _, err := e.svc.UI.Metrics(bg, "nope"); code(err) != "not_found" {
		t.Errorf("an app that is not there: %v", err)
	}
	// Running, and no frame yet: it waits for the first one, not past the
	// request's end.
	e.host.running = true
	ctx, cancel := context.WithCancel(bg)
	cancel()
	if _, err := e.svc.UI.Metrics(ctx, builtin.SystemID); code(err) != "metrics_unavailable" {
		t.Errorf("no frame: %v", err)
	}
	e.host.frame = &hoststat.Frame{Supported: false, Reason: "needs Linux: host metrics are read from /proc (this machine runs darwin)"}
	if _, err := e.svc.UI.Metrics(bg, builtin.SystemID); code(err) != "metrics_unsupported" {
		t.Errorf("not Linux: %v", err)
	}
	// Where nobody collects, a command takes a frame of its own: off Linux
	// that frame says the machine is not supported.
	e.host.frame, e.host.running = nil, false
	if runtime.GOOS != "linux" {
		_, err := e.svc.UI.Metrics(bg, builtin.ContainersID)
		if code(err) != "metrics_unsupported" || !strings.Contains(err.Error(), runtime.GOOS) {
			t.Errorf("a frame of this machine: %v", err)
		}
	}
}

// TestBuiltinPageIsServed: the full page of an official app is where its
// route looks for it.
func TestBuiltinPageIsServed(t *testing.T) {
	e := newBuiltinEnv(t)
	pageFS, name, ok := e.svc.UI.BuiltinPage(builtin.ContainersID)
	if !ok || name != "pages/containers/index.html" {
		t.Fatalf("full page: %v, %q", ok, name)
	}
	page, err := fs.ReadFile(pageFS, name)
	if err != nil || !strings.Contains(string(page), `data-builtin="containers"`) {
		t.Errorf("the page of the containers app: %v", err)
	}
	if _, _, ok := e.svc.UI.BuiltinPage("weather"); ok {
		t.Error("an app that is not official has a full page")
	}
}

// assertJSON fails when got, as JSON, differs from want.
func assertJSON(t *testing.T, what string, got any, want string) {
	t.Helper()
	g, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	var gv, wv any
	if err := json.Unmarshal(g, &gv); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if err := json.Unmarshal([]byte(want), &wv); err != nil {
		t.Fatalf("%s: the wanted JSON: %v", what, err)
	}
	if !reflect.DeepEqual(gv, wv) {
		t.Errorf("%s:\n got %s\nwant %s", what, g, want)
	}
}
