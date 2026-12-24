package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// serveRecordedPorts lists the tailnet ports Hearth keeps a record of an
// entry on, whoever's app it is for and one a deleted app left behind
// included: what is served there is not an entry the user made.
func serveRecordedPorts(ctx context.Context, st *store.Store) (map[int]bool, error) {
	rows, err := st.ListManagedExposures(ctx, store.KindTailscaleServe)
	if err != nil {
		return nil, err
	}
	ports := make(map[int]bool, len(rows))
	for _, r := range rows {
		ports[r.RemotePort] = true
	}
	return ports, nil
}

func isHTTPURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "http://")
}

func isHTTPSURL(raw string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(raw)), "https://")
}

func mergeAltURLs(base []string, add ...string) []string {
	out := make([]string, 0, len(base)+len(add))
	seen := make(map[string]bool, len(base)+len(add))
	for _, u := range base {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	for _, u := range add {
		u = strings.TrimSpace(u)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func filterAltURLs(urls []string, exclude ...string) []string {
	skip := make(map[string]bool, len(exclude))
	for _, u := range exclude {
		u = strings.TrimSpace(u)
		if u != "" {
			skip[u] = true
		}
	}
	var out []string
	seen := make(map[string]bool, len(urls))
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" || skip[u] || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

func preserveHTTPRemote(altURLs []string, oldRemote, newRemote string) []string {
	oldTrim := strings.TrimSpace(oldRemote)
	newTrim := strings.TrimSpace(newRemote)
	if isHTTPURL(oldTrim) && oldTrim != newTrim {
		altURLs = mergeAltURLs(altURLs, oldTrim)
	}
	return filterAltURLs(altURLs, newTrim)
}

func candidateRowURLs(r store.CandidateRow) []string {
	return mergeAltURLs(nil, r.URL, r.LocalURL, r.RemoteURL)
}

// exposable checks whether an app could get a tailnet entry right now:
//
//   - service / static: no entry of Hearth's yet, and no HTTPS tailnet address
//     it already has from an entry of the user's (a plain HTTP directTailnet
//     address can be upgraded to a managed tailscale serve HTTPS entry);
//   - link: an http address on this machine whose port answers, and no
//     HTTPS tailnet address yet;
//   - builtin: never.
func exposable(ctx context.Context, d Deps, a App) error {
	kind := appKind(a)
	if kind == "builtin" {
		return herr.New("not_exposable", "official apps are served from Hearth's own address",
			"official apps follow Hearth's own address")
	}
	exps, err := d.Store.ListExposuresOf(ctx, a.ID, store.KindTailscaleServe)
	if err != nil {
		return storeErr(err, "failed to read exposures")
	}
	if len(exps) > 0 || (a.RemoteURL != "" && !isHTTPURL(a.RemoteURL)) {
		at := a.RemoteURL
		if at == "" {
			at = exps[0].URL
		}
		return herr.New("not_exposable", "this app is already exposed on the tailnet", "already exposed at "+at)
	}
	if kind == "service" || kind == "static" {
		return nil
	}
	origin, ok := d.linkOrigin(a.LocalURL)
	if !ok {
		return herr.New("not_exposable", "this link has no address on this machine",
			"a link is exposed only when it names a service of this machine, over http")
	}
	if err := d.Dial(ctx, targetHost(origin)); err != nil {
		return herr.New("not_exposable", "nothing answers at "+origin, "start the service behind the link first")
	}
	return nil
}

// Expose gives an app its tailnet entry: it runs the Tailscale status check,
// picks the port, writes the entry and records it. A link to a service of
// this machine becomes a service app with a notify key; nothing is returned
// that must be kept secret (the key is only ever shown by rotate-key /
// publish). An app whose entry was removed by hand gets it back, on the port
// it had. Unlike Publish this needs a usable Tailscale: the user asked for
// a tailnet address here and now.
func (s *AppService) Expose(ctx context.Context, appID string) (App, error) {
	app, err := s.d.Store.GetApp(ctx, appID)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, appNotFound(appID)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read app")
	}
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()

	rows, err := s.d.Store.ListExposuresOf(ctx, appID, store.KindTailscaleServe)
	if err != nil {
		return App{}, storeErr(err, "failed to read exposures")
	}
	var recorded *store.Exposure
	for i := range rows {
		if rows[i].Managed {
			recorded = &rows[i]
		}
	}
	look := s.lookTailnet(ctx)
	if recorded != nil && look.Err == nil {
		// The entry is on record; what matters is whether it is still there.
		sc, err := s.readServe(ctx)
		if err != nil {
			return App{}, err
		}
		proxies := sc.ProxiesOnPort(recorded.RemotePort)
		switch {
		case slices.ContainsFunc(proxies, func(t string) bool { return sameTarget(t, recorded.Target) }):
			return App{}, herr.New("not_exposable", "this app is already exposed on the tailnet", "already exposed at "+recorded.URL)
		case len(proxies) > 0:
			return App{}, herr.New("serve_entry_changed",
				fmt.Sprintf("tailnet port %d now proxies to %s, not %s", recorded.RemotePort, proxies[0], recorded.Target),
				"someone changed this entry by hand, so it is no longer Hearth's; remove it yourself with `tailscale serve --https="+strconv.Itoa(recorded.RemotePort)+" off` if you want Hearth's entry back")
		}
		if err := s.restoreServeEntry(ctx, app, *recorded, look); err != nil {
			return App{}, err
		}
		_, _ = s.d.ensureLan(ctx)
		return s.Get(ctx, appID)
	}
	if err := exposable(ctx, s.d, app); err != nil {
		return App{}, err
	}
	// The entry serves the whole service: the app's address is the entry's,
	// at the path of its page.
	path := s.d.appPagePath(app)
	// An entry the user made for this service is the app's tailnet address,
	// as a scan records it: nothing is written to tailscale serve, and no
	// second entry is put beside it.
	url, err := s.followManualEntry(ctx, app)
	if err != nil {
		return App{}, err
	}
	if url != "" {
		return App{}, herr.New("not_exposable", "this app is already exposed on the tailnet", "already exposed at "+url)
	}
	if look.Err != nil {
		return App{}, look.Err
	}
	exp, err := s.addServeEntry(ctx, app, 0, look)
	if err != nil {
		return App{}, err
	}
	if err := s.verifyServeProxy(ctx, exp, path); err != nil {
		s.undoServeEntry(ctx, exp)
		return App{}, err
	}
	port := app.Port
	if appKind(app) == "link" {
		port = targetPort(exp.Target)
	}
	newKey := ""
	if app.NotifyKey == "" {
		newKey = s.d.NewKey()
	}
	newRemote := withPath(exp.URL, path)
	altURLs := preserveHTTPRemote(app.AltURLs, app.RemoteURL, newRemote)
	if err := s.d.Store.ExposeTx(ctx, appID, *exp, port, newRemote, newKey, altURLs, s.d.Now().Unix()); err != nil {
		// roll back the serve entry we just added so nothing dangles
		s.undoServeEntry(ctx, exp)
		if errors.Is(err, store.ErrNotFound) {
			return App{}, appNotFound(appID)
		}
		return App{}, storeErr(err, "failed to save the exposure")
	}
	_, _ = s.d.ensureLan(ctx)
	return s.Get(ctx, appID)
}

// Unexpose takes an app off the tailnet. The entry on record goes from
// tailscale serve, the app forgets its tailnet address, and a published app
// is left out of the automatic exposure from then on, as one published with
// --no-expose is; it keeps its access port and can be exposed again on
// request. An entry someone repointed by hand is no longer Hearth's: it
// stays where it is and is only forgotten. An address that did not come from
// an entry of Hearth's is not taken away at all. Like Expose, this needs a
// usable Tailscale: the address may still be served while Hearth cannot
// reach tailscaled, and the page would then say it is gone.
func (s *AppService) Unexpose(ctx context.Context, appID string) (App, error) {
	app, err := s.d.Store.GetApp(ctx, appID)
	if errors.Is(err, store.ErrNotFound) {
		return App{}, appNotFound(appID)
	}
	if err != nil {
		return App{}, storeErr(err, "failed to read app")
	}
	kind := appKind(app)
	if kind == "builtin" {
		return App{}, herr.New("not_exposable", "official apps are served from Hearth's own address",
			"official apps follow Hearth's own address")
	}
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()

	rows, err := s.d.Store.ListExposuresOf(ctx, appID, store.KindTailscaleServe)
	if err != nil {
		return App{}, storeErr(err, "failed to read exposures")
	}
	recorded, ids := []store.Exposure{}, []string{}
	for _, r := range rows {
		if r.Managed {
			recorded, ids = append(recorded, r), append(ids, r.ID)
		}
	}
	switch {
	case len(recorded) == 0 && app.RemoteURL == "":
		return App{}, herr.New("not_exposed", "this app has no tailnet address to take away",
			"an app gets one when it is published without --no-expose, or on request: hearth app expose "+appID)
	case len(recorded) == 0:
		return App{}, herr.New("serve_entry_manual", "this app's tailnet address does not come from an entry Hearth made",
			"Hearth takes away only its own entries; remove yours with `tailscale serve --https=<port> off`")
	}
	look := s.lookTailnet(ctx)
	if look.Err != nil {
		return App{}, look.Err
	}
	if err := s.takeAway(ctx, look.Status.Self.DNSName, recorded); err != nil {
		return App{}, err
	}
	fallbackURL := s.directTailnetForPort(ctx, s.d.appLocalPort(app), look.Status.TailscaleIPv4(), s.d.appPagePath(app))
	published := kind == "service" || kind == "static"
	if err := s.d.Store.UnexposeTx(ctx, appID, ids, published, fallbackURL, filterAltURLs(app.AltURLs, fallbackURL), s.d.Now().Unix()); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return App{}, appNotFound(appID)
		}
		return App{}, storeErr(err, "failed to save the exposure")
	}
	return s.Get(ctx, appID)
}

// verifyServeProxy probes the newly created tailscale serve HTTPS entry against
// the service's own answer. If the reverse proxy clearly fails (connection
// refused, TLS failure, 5xx, or a 4xx like Home Assistant's 400 that the
// service itself does not return), it returns serve_proxy_rejected so Expose
// can roll back the serve entry and leave the app unchanged. Inconclusive
// probes (timeouts, DNS failures, resets, or missing Discover) are allowed.
// Both are asked for the service's page, at path.
func (s *AppService) verifyServeProxy(ctx context.Context, exp *store.Exposure, path string) error {
	if s.d.Discover == nil || exp == nil || exp.URL == "" || exp.Target == "" {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	page := pagePath(path)
	targetURL := strings.TrimSuffix(exp.Target, "/") + page
	own, err := s.d.Discover.Probe(cctx, targetURL)
	if err != nil {
		return nil
	}
	got, err := s.d.Discover.Probe(cctx, withPath(exp.URL, page))
	if entryAnswers(got, err, own) {
		return nil
	}
	detail := fmt.Sprint(err)
	if err == nil {
		detail = "HTTP " + strconv.Itoa(got.Status)
	}
	loc := resolveLocale(ctx, s.d.Store.Reads())
	return herr.New("serve_proxy_rejected",
		i18n.T(loc, "network.expose.proxyRejected", detail),
		i18n.T(loc, "network.expose.proxyRejectedHint"))
}

// directTailnetForPort checks whether the service on port can be reached
// directly over the node's Tailscale IP without tailscale serve (bound to all
// interfaces or to the Tailscale CGNAT IP). Returns "" otherwise. path is
// the service's page path.
func (s *AppService) directTailnetForPort(ctx context.Context, port int, tailscaleIP, path string) string {
	if port <= 0 || s.d.Discover == nil {
		return ""
	}
	cctx, cancel := context.WithTimeout(ctx, tailnetLookTimeout)
	defer cancel()
	listeners, err := s.d.Discover.Listeners(cctx)
	if err != nil {
		return ""
	}
	var last discover.Listen
	found := false
	for _, l := range listeners {
		if l.Port == port {
			last = l
			found = true
		}
	}
	if !found {
		return ""
	}
	return directTailnet(last.Bind, last.IP, false, tailscaleIP, port, path)
}

// takeAway removes recorded tailnet entries from tailscale serve, each while
// it still forwards where Hearth left it: one that someone repointed by hand
// is no longer Hearth's and stays. The records stay; the caller drops them
// once the entry is away, so that a stop in between leaves the state the
// page shows for an entry removed by hand, with the way back open.
func (s *AppService) takeAway(ctx context.Context, dns string, entries []store.Exposure) error {
	for _, e := range entries {
		sc, err := s.readServe(ctx)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(sc.ProxiesOnPort(e.RemotePort), func(t string) bool { return sameTarget(t, e.Target) }) {
			continue
		}
		port := e.RemotePort
		if err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
			sc.RemovePort(dns, port)
			return nil
		}); err != nil {
			return err
		}
		slog.Info("remote: an app was taken off the tailnet", "app", e.AppID, "port", port)
	}
	return nil
}

// restoreServeEntry writes again the tailnet entry of an app that has one on
// record: it was removed by hand, and the user asked for it back. The port
// stays the one the entry had, so the app's address stays the same, unless
// something else took it in the meantime.
func (s *AppService) restoreServeEntry(ctx context.Context, app App, recorded store.Exposure, look tailnetLook) error {
	exp, err := s.addServeEntry(ctx, app, recorded.RemotePort, look)
	if err != nil {
		return err
	}
	if exp.ID != recorded.ID || exp.Target != recorded.Target {
		if err := s.d.Store.UpdateServeExposure(ctx, recorded.ID, *exp); err != nil {
			s.undoServeEntry(ctx, exp)
			return storeErr(err, "failed to save the exposure")
		}
	}
	// The entry serves the whole service: the address is its own, at the
	// path of the app's page.
	remote := withPath(exp.URL, s.d.appPagePath(app))
	if app.RemoteURL != remote {
		now := s.d.Now().Unix()
		if err := s.d.Store.SetAppRemoteURL(ctx, app.ID, remote, now); err != nil {
			return storeErr(err, "failed to save the remote address")
		}
		if isHTTPURL(app.RemoteURL) {
			altURLs := preserveHTTPRemote(app.AltURLs, app.RemoteURL, remote)
			if err := s.d.Store.SetAppAltURLs(ctx, app.ID, altURLs, now); err != nil {
				return storeErr(err, "failed to save the alt addresses")
			}
		}
	}
	return nil
}

// followManualEntry records, as the app's tailnet address, an entry the user
// made for its service that no scan has recorded yet; "" when there is none,
// or when the serve config cannot be read (what is wrong with Tailscale is
// said by the checks that follow). An entry that does not answer like its
// service gives the app the direct tailnet address instead, as a scan would
// (Deps.entryAddress). Only the store is written: the entry is the user's
// and stays theirs.
func (s *AppService) followManualEntry(ctx context.Context, app App) (string, error) {
	sc, err := s.readServe(ctx)
	if err != nil {
		return "", nil
	}
	hearth, err := serveRecordedPorts(ctx, s.d.Store)
	if err != nil {
		return "", storeErr(err, "failed to read exposures")
	}
	port := s.d.appLocalPort(app)
	served := servedLocalPorts(sc, s.d.isLocalHost, hearth)[port]
	if served == "" {
		return "", nil
	}
	url := s.d.entryAddress(ctx, port, served, s.d.appPagePath(app))
	if !isHTTPSURL(url) {
		return "", nil
	}
	now := s.d.Now().Unix()
	changed, err := s.d.Store.FollowServeEntry(ctx, app.ID, url, now)
	if err != nil {
		return "", storeErr(err, "failed to save the remote address")
	}
	if changed {
		if isHTTPURL(app.RemoteURL) {
			altURLs := preserveHTTPRemote(app.AltURLs, app.RemoteURL, url)
			if err := s.d.Store.SetAppAltURLs(ctx, app.ID, altURLs, now); err != nil {
				return "", storeErr(err, "failed to save the alt addresses")
			}
		}
		slog.Info("remote: an app takes the tailnet address of an entry the user made", "app", app.ID, "url", url)
	}
	return url, nil
}
