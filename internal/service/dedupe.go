package service

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/store"
)

type parsedTarget struct {
	host     string
	port     int
	path     string
	rawQuery string
	loopback bool
}

func parseTargetURL(raw string) (parsedTarget, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return parsedTarget{}, false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	port := 0
	if ps := u.Port(); ps != "" {
		p, err := strconv.Atoi(ps)
		if err != nil || p < 1 || p > 65535 {
			return parsedTarget{}, false
		}
		port = p
	} else if u.Scheme == "https" {
		port = 443
	} else {
		port = 80
	}
	p := u.Path
	if p == "" {
		p = "/"
	} else if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return parsedTarget{
		host:     host,
		port:     port,
		path:     p,
		rawQuery: u.RawQuery,
		loopback: isLoopbackHost(host),
	}, true
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (t parsedTarget) exactMatch(other parsedTarget) bool {
	return t.host == other.host && t.port == other.port && t.path == other.path && t.rawQuery == other.rawQuery
}

// sameServiceOrigin reports whether target targets the same non-standard-port
// service registered at root path (e.g. an app at http://host:58090/ blocks
// creating a second app for http://host:58090/static/default/index.html, while
// distinct paths on port 80/443 remain allowed).
func (t parsedTarget) sameServiceOrigin(existing parsedTarget) bool {
	if t.host != existing.host || t.port != existing.port {
		return false
	}
	if existing.port == 80 || existing.port == 443 {
		return false
	}
	return existing.path == "/" && existing.rawQuery == ""
}

func targetMatchesApp(target parsedTarget, a App) bool {
	if target.loopback && a.Port > 0 && target.port == a.Port {
		return true
	}
	for _, raw := range []string{a.URL, a.LocalURL, a.RemoteURL} {
		if raw == "" {
			continue
		}
		ex, ok := parseTargetURL(raw)
		if !ok {
			continue
		}
		if target.exactMatch(ex) || target.sameServiceOrigin(ex) {
			return true
		}
	}
	return false
}

// checkDuplicatePort refuses publishing a new service app on a port already
// owned by an existing live app or an unadopted discovery candidate. A
// freshly-started loopback port candidate discovered by background scanning is
// returned for smooth takeover instead of blocking publish.
func (s *AppService) checkDuplicatePort(ctx context.Context, port int) (string, error) {
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return "", storeErr(err, "failed to list apps")
	}
	for _, a := range apps {
		if a.Port == port {
			return "", herr.New("app_already_exists_for_port",
				fmt.Sprintf("port %d is already used by existing app %s (%s)", port, a.ID, a.Name),
				fmt.Sprintf("do not create a new app; attach a widget directly to app_id=%s with widget_set (hearth app widget set %s ...)", a.ID, a.ID))
		}
		for _, raw := range []string{a.URL, a.LocalURL} {
			if t, ok := parseTargetURL(raw); ok && t.loopback && t.port == port {
				return "", herr.New("app_already_exists_for_port",
					fmt.Sprintf("port %d is already used by existing app %s (%s)", port, a.ID, a.Name),
					fmt.Sprintf("do not create a new app; attach a widget directly to app_id=%s with widget_set (hearth app widget set %s ...)", a.ID, a.ID))
			}
		}
	}
	cands, err := s.d.Store.Reads().ListCandidates(ctx)
	if err != nil {
		return "", storeErr(err, "failed to list candidates")
	}
	for _, c := range cands {
		if c.AppID == "" && candidateHasPort(c, port) {
			if c.Source == "port" && c.Bind == "loopback" && c.Port == port {
				return c.ID, nil
			}
			return "", herr.New("candidate_exists_for_port",
				fmt.Sprintf("port %d is already discovered as candidate %s (%s)", port, c.ID, c.Name),
				fmt.Sprintf("adopt candidate_id=%s with candidate_adopt first, then attach a widget with widget_set instead of publishing a duplicate app", c.ID))
		}
	}
	return "", nil
}

// candidateHasPort reports whether a candidate covers the port: as its own
// port or among the ports merged into it. Both block a duplicate app.
func candidateHasPort(c store.CandidateRow, port int) bool {
	return c.Port == port || slices.Contains(c.AltPorts, port)
}

// checkDuplicateURL refuses adding a link app whose address matches an existing
// live app or unadopted discovery candidate.
func (s *AppService) checkDuplicateURL(ctx context.Context, rawURL string) error {
	target, ok := parseTargetURL(rawURL)
	if !ok {
		return nil
	}
	apps, err := s.d.Store.ListApps(ctx)
	if err != nil {
		return storeErr(err, "failed to list apps")
	}
	for _, a := range apps {
		if targetMatchesApp(target, a) {
			return herr.New("app_already_exists_for_url",
				fmt.Sprintf("url %s matches existing app %s (%s)", rawURL, a.ID, a.Name),
				fmt.Sprintf("do not create a new app; attach a widget directly to app_id=%s with widget_set (hearth app widget set %s ...)", a.ID, a.ID))
		}
	}
	cands, err := s.d.Store.Reads().ListCandidates(ctx)
	if err != nil {
		return storeErr(err, "failed to list candidates")
	}
	for _, c := range cands {
		if c.AppID != "" {
			continue
		}
		if target.loopback && candidateHasPort(c, target.port) {
			return herr.New("candidate_exists_for_url",
				fmt.Sprintf("url %s matches discovered candidate %s (%s)", rawURL, c.ID, c.Name),
				fmt.Sprintf("adopt candidate_id=%s with candidate_adopt first, then attach a widget with widget_set", c.ID))
		}
		for _, raw := range []string{c.URL, c.LocalURL, c.RemoteURL} {
			if raw == "" {
				continue
			}
			ex, ok := parseTargetURL(raw)
			if ok && (target.exactMatch(ex) || target.sameServiceOrigin(ex)) {
				return herr.New("candidate_exists_for_url",
					fmt.Sprintf("url %s matches discovered candidate %s (%s)", rawURL, c.ID, c.Name),
					fmt.Sprintf("adopt candidate_id=%s with candidate_adopt first, then attach a widget with widget_set", c.ID))
			}
		}
	}
	return nil
}
