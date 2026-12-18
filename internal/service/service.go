// Package service holds Hearth's business logic. CLI, REST and MCP are thin
// wrappers over these functions and must not contain logic of their own.
package service

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/outlet"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// App is the public shape of an app.
type App = store.App

// Exposure is the public shape of an exposure.
type Exposure = store.Exposure

// Tailnet is the slice of the LocalAPI client the services use.
type Tailnet interface {
	Status(ctx context.Context) (tailscale.Status, error)
	GetServeConfig(ctx context.Context) (raw []byte, etag string, err error)
	SetServeConfig(ctx context.Context, raw []byte, etag string) error
	// Refused says whether tailscaled is known in advance to refuse a change
	// from this process. False where that cannot be told; a refused write is
	// then how Hearth finds out.
	Refused(ctx context.Context) (bool, error)
}

// Deps are the external capabilities injected into the services.
type Deps struct {
	Store   *store.Store
	Prober  netprobe.Prober
	Tailnet Tailnet
	// Outlet delivers notifications to Bark devices; nil means the real Bark outlet.
	Outlet outlet.Outlet
	// Push delivers Web Push; nil means the real outlet.
	Push outlet.Pusher
	// PushBudget bounds the first push attempts of one notification and of a
	// test push. Subscriptions not reached in time wait for the retry queue
	// instead. Zero means 10s.
	PushBudget time.Duration
	// NotifyBase is where apps on this machine reach `hearth serve`, used to
	// print ready-to-paste snippets. Empty means http://127.0.0.1:7700.
	NotifyBase string
	// RetryDelay is the pause before the single retry of a failed delivery.
	// Zero means 500ms.
	RetryDelay time.Duration
	// EmbedCheckTimeout is how long the server-side embed check waits for the
	// target's response headers. Zero means 6s.
	EmbedCheckTimeout time.Duration
	// DiscoverProxies, when set, finds local proxy URLs for outbound probes
	// (such as embed checks on public URLs) when direct connection fails and
	// no explicit proxy is configured in the environment.
	DiscoverProxies func(context.Context) []string
	// PortPool is the inclusive range used when the local port is taken on the
	// tailnet side. Zero value means 8443–8499.
	PortPool [2]int
	// ProxyPorts is the inclusive pool of LAN access ports, the listeners
	// that forward to apps. Zero value means 8500–8599. It shares no port
	// with PortPool or StaticPorts.
	ProxyPorts [2]int
	// Icons resolves app icons for the home screen; nil means the default
	// resolver (emoji or first letter, no image files).
	Icons IconResolver
	// Now and NewKey exist so tests are deterministic.
	Now    func() time.Time
	NewKey func() string

	// Discovery, static hosting, health & diagnostics.
	Discover    discover.Source // nil → discover.System{}
	StaticPorts [2]int          // zero → 17800–17899
	SelfListen  string          // "" → 127.0.0.1:7700
	// SelfExe is the absolute path of the Hearth binary. Ports whose listener
	// process runs this binary are Hearth's own; together with SelfListen they
	// stay off the candidate list and identify self-proxies in diagnostics,
	// even when the looking process (cli, mcp) is not the serve instance.
	// Zero value resolves to os.Executable() at New time.
	SelfExe string
	DataDir string // static files under <DataDir>/static
	// Sysd is the systemd user manager and loginctl, for the two diagnostics
	// checks about the service. The CLI wires the real one; nil means there
	// is none to ask, and both checks say "不适用".
	Sysd Sysd
	// LANIPv4 returns this machine's address on its LAN, "" when there is
	// none; nil means discover.System's. Hostname returns the machine's name;
	// nil means os.Hostname. Both say how other devices reach Hearth.
	LANIPv4  func() string
	Hostname func() string
	HTTP     *http.Client                                 // nil → 10s timeout; callers add ctx deadlines
	Dial     func(ctx context.Context, addr string) error // nil → 1s TCP dial, close at once
	// HostMetrics keeps the frames of the machine the official apps read;
	// nil means a source nobody runs until the server does.
	HostMetrics HostMetrics
}

// Services bundles every service for the entry points.
type Services struct {
	Apps      *AppService
	Notify    *NotifyService
	UI        *UIService
	Discovery *DiscoveryService
	Diag      *DiagService
	Network   *NetworkService
	// HostMetrics is Deps.HostMetrics, or a source of the real machine that
	// nobody runs until HostMetrics.Run is called.
	HostMetrics HostMetrics
}

// New wires the services. Only Store is mandatory; missing Prober / Tailnet
// are replaced by the real system implementations.
func New(d Deps) *Services {
	if d.Prober == nil {
		d.Prober = netprobe.System{}
	}
	if d.Tailnet == nil {
		d.Tailnet = tailscale.NewClient("")
	}
	if d.Outlet == nil {
		d.Outlet = &outlet.Bark{}
	}
	if d.Push == nil {
		d.Push = &outlet.WebPush{}
	}
	if d.NotifyBase == "" {
		d.NotifyBase = "http://127.0.0.1:7700"
	}
	if d.PortPool == [2]int{} {
		d.PortPool = [2]int{8443, 8499}
	}
	if d.ProxyPorts == [2]int{} {
		d.ProxyPorts = DefaultProxyPorts
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.NewKey == nil {
		d.NewKey = newKey
	}
	if d.Icons == nil {
		d.Icons = defaultIcons{}
	}
	if d.Discover == nil {
		d.Discover = discover.System{}
	}
	if d.StaticPorts == [2]int{} {
		d.StaticPorts = [2]int{17800, 17899}
	}
	if d.SelfListen == "" {
		d.SelfListen = "127.0.0.1:7700"
	}
	if d.SelfExe == "" {
		if exe, err := os.Executable(); err == nil {
			d.SelfExe = exe
		}
	}
	if d.HTTP == nil {
		d.HTTP = &http.Client{Timeout: 10 * time.Second}
	}
	if d.HostMetrics == nil {
		d.HostMetrics = &hostSource{}
	}
	if d.Dial == nil {
		d.Dial = func(ctx context.Context, addr string) error {
			c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", addr)
			if err != nil {
				return err
			}
			return c.Close()
		}
	}
	// One AppService for everything: the network page and the reconcile go
	// through the same lock as an explicit Expose.
	apps := &AppService{d: d}
	return &Services{
		Apps: apps, Notify: newNotifyService(d), UI: newUIService(d),
		Discovery: newDiscoveryService(d), Diag: newDiagService(d, apps), Network: &NetworkService{apps: apps},
		HostMetrics: d.HostMetrics,
	}
}

// newKey returns 32 random bytes as unpadded lowercase base32 (52 chars).
func newKey() string {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("crypto/rand unavailable: " + err.Error())
	}
	enc := base32.StdEncoding.WithPadding(base32.NoPadding)
	out := make([]byte, enc.EncodedLen(len(b)))
	enc.Encode(out, b[:])
	for i := range out {
		if out[i] >= 'A' && out[i] <= 'Z' {
			out[i] += 'a' - 'A'
		}
	}
	return string(out)
}

// notifyBase is where an app's own scripts post notifications: Hearth's
// address as seen from outside this process, so that a page served over the
// LAN names an address the browser can reach. Loopback only while Hearth
// listens on loopback only.
func (d Deps) notifyBase(ctx context.Context) string {
	return d.addresses(ctx).Base()
}

// NotifyBase is the base URL of `hearth serve` as it was started with, without
// a trailing slash: the address the running serve recorded when it started
// and, until there is one, the configured one. A wildcard host is narrowed to
// loopback; Addresses keeps the original for the network page.
func NotifyBase(ctx context.Context, st *store.Store, configured string) string {
	if listen, ok, err := st.GetSetting(ctx, SettingServerListen); err == nil && ok && listen != "" {
		return "http://" + listen
	}
	return strings.TrimRight(configured, "/")
}

// ValidateActor reports whether an entry point may attribute a write to a.
func ValidateActor(a Actor) error { return a.validate() }

// AppService manages apps.
type AppService struct {
	d Deps

	// remoteMu lines up what writes tailscale serve for an app: an explicit
	// Expose, an Unpublish taking entries away, and the reconcile that fills
	// in the rest. Without it two of them could give one app two entries.
	remoteMu sync.Mutex
	// deniedAt is when tailscaled last refused a write from this process
	// (ms), 0 if it never did. Reading the serve config may be allowed where
	// changing it is not, so a refused write is how Hearth finds out that
	// this user is not the operator where its rule cannot be read in advance.
	deniedAt atomic.Int64
	// wrote is set once tailscaled has taken a change from this process, and
	// cleared when it refuses one. While it is set its rule is not read: the
	// change it took settles the question, whatever the rule looks like from
	// here.
	wrote atomic.Bool
}

// List returns all non-deleted apps. The result is never nil.
func (s *AppService) List(ctx context.Context) ([]App, error) {
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to list apps", "check that the data directory is writable and hearth.db is not corrupted")
	}
	if apps == nil {
		apps = []App{}
	}
	return apps, nil
}

// Get returns one app.
func (s *AppService) Get(ctx context.Context, id string) (App, error) {
	a, err := s.d.Store.GetApp(ctx, id)
	if err == store.ErrNotFound {
		return App{}, herr.New("not_found", "no app with id "+id, "run `hearth app list` to see known ids")
	}
	if err != nil {
		return App{}, herr.Wrap(err, "store_error", "failed to read app", "")
	}
	return a, nil
}
