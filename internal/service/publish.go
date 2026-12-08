package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/netprobe"
	"github.com/jcstrong/hearth/internal/store"
	"github.com/jcstrong/hearth/internal/tailscale"
)

// PublishRequest is what an agent gives Hearth after writing a web page.
type PublishRequest struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Port        int    `json:"port"`
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
	Workdir     string `json:"workdir,omitempty"`
	Owner       string `json:"owner,omitempty"`
	// Source records which entry point made the call: cli | api | mcp.
	Source string `json:"source,omitempty"`
	// RemotePort forces the tailnet port; 0 means "same as Port, else pool".
	RemotePort int `json:"remote_port,omitempty"`
	// NoExpose registers the app without touching tailscale serve.
	NoExpose bool `json:"no_expose,omitempty"`
	// StaticPath switches Publish to static hosting: the source
	// is installed and served by hearth itself instead of an external port.
	StaticPath string `json:"static_path,omitempty"`
	// Entry is the static app's entry file; "" means index.html.
	Entry        string        `json:"entry,omitempty"`
	Widgets      []WidgetDecl  `json:"widgets,omitempty"`
	Integrations []Integration `json:"integrations,omitempty"`
	NotifyNote   string        `json:"notify_note,omitempty"`
	ServiceUnit  string        `json:"service_unit,omitempty"`
	// DryRun validates and plans but writes nothing.
	DryRun bool `json:"dry_run,omitempty"`
}

// PublishResult is returned once; NotifyKey is not retrievable later.
type PublishResult struct {
	App       App       `json:"app"`
	Exposure  *Exposure `json:"exposure,omitempty"`
	NotifyKey string    `json:"notify_key,omitempty"`
	// Notify tells the app how to send notifications; present only after a
	// real publish, because it embeds the one-time key.
	Notify *NotifyHint `json:"notify,omitempty"`
	DryRun bool        `json:"dry_run,omitempty"`
	// Plan describes what was (or would be) written to tailscale serve.
	Plan string `json:"plan,omitempty"`
	// LanPort is the app's LAN access port, and LanURL the address devices
	// on the LAN open it at. A dry run shows the port the app would get.
	LanPort int    `json:"lan_port,omitempty"`
	LanURL  string `json:"lan_url,omitempty"`
	// Notes say what did not happen and why: no tailnet entry because
	// Tailscale is not set up, a key shown only once, ...
	Notes []string `json:"notes,omitempty"`
}

// NotifyHint tells the published app how to send notifications. It never
// embeds the key (工程红线 6): notify_key in PublishResult is the only field
// that carries it in full, so the rest of the result is safe to log verbatim
// and to redact field-by-field. Example uses the env-var form (same as
// `hearth agent-docs`); BarkBase is a template with a <notify_key> placeholder.
type NotifyHint struct {
	Endpoint string `json:"endpoint"`
	BarkBase string `json:"bark_base"`
	Example  string `json:"example"`
}

// newNotifyHint builds the hint shared by both publish paths (port and static).
func newNotifyHint(base string) *NotifyHint {
	return &NotifyHint{
		Endpoint: base + "/api/notify",
		BarkBase: base + "/bark/<notify_key>",
		Example:  notifyExample(base),
	}
}

// notifyExample is the curl an app copies to send its first notification. The
// key only appears as an environment variable, never in the text.
func notifyExample(base string) string {
	return `curl -s -X POST ` + base + `/api/notify -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" -H "Content-Type: application/json" -d '{"title":"标题","body":"内容","level":"active"}'`
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// slugify derives an id from a name; non-ASCII names yield "".
func slugify(name string) string {
	var b strings.Builder
	lastDash := true
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case !lastDash:
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

const maxNotifyNote = 120

func validateNotifyNote(raw string) (string, error) {
	note := strings.TrimSpace(raw)
	if utf8.RuneCountInString(note) > maxNotifyNote {
		return "", herr.New("invalid_argument",
			fmt.Sprintf("notify_note is limited to %d characters", maxNotifyNote),
			"keep the notification summary concise (e.g. 到期前 1 天 20:00 及当天 09:00 未续期时提醒)")
	}
	return note, nil
}

var serviceUnitRe = regexp.MustCompile(`^[A-Za-z0-9_.@:/-]{1,120}$`)

func validateServiceUnit(raw string) (string, error) {
	unit := strings.TrimSpace(raw)
	if unit == "" {
		return "", nil
	}
	if !serviceUnitRe.MatchString(unit) {
		return "", herr.New("invalid_argument",
			fmt.Sprintf("service_unit %q is not a valid systemd unit name", unit),
			"pass a systemd unit name like video-dl.service or hearth-watch-app.timer")
	}
	return unit, nil
}

func (s *AppService) validate(req *PublishRequest) error {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		return herr.New("invalid_argument", "name is required", "pass --name, e.g. --name 进京证管家")
	}
	if req.Port < 1 || req.Port > 65535 {
		return herr.New("invalid_argument", fmt.Sprintf("port %d is out of range", req.Port), "pass the TCP port your web app listens on, e.g. --port 5111")
	}
	if err := s.checkRemotePort(req.RemotePort); err != nil {
		return err
	}
	// The code directory is stored as an absolute path, the one app_set_meta
	// takes afterwards (workdir.go).
	workdir, err := normalizeWorkdir(req.Workdir)
	if err != nil {
		return err
	}
	req.Workdir = workdir
	if req.ID == "" {
		req.ID = slugify(req.Name)
		if req.ID == "" {
			req.ID = "app-" + strconv.Itoa(req.Port)
		}
	}
	if !idRe.MatchString(req.ID) {
		return herr.New("invalid_argument", "id must match [a-z0-9][a-z0-9-]*", "pass --id with lowercase letters, digits and dashes, e.g. --id jingjingzheng")
	}
	// The ids of the official apps are theirs alone, on a store that does not
	// hold them yet too.
	if isBuiltinApp(req.ID) {
		return herr.New("invalid_argument", "id "+req.ID+" is kept for an official app", "pass another --id")
	}
	if req.Owner == "" {
		req.Owner = "unknown"
	}
	if req.Source == "" {
		req.Source = "cli"
	}
	note, err := validateNotifyNote(req.NotifyNote)
	if err != nil {
		return err
	}
	req.NotifyNote = note
	unit, err := validateServiceUnit(req.ServiceUnit)
	if err != nil {
		return err
	}
	req.ServiceUnit = unit
	return nil
}

func (s *AppService) checkLocalPort(ctx context.Context, port int) error {
	b, err := s.d.Prober.Probe(ctx, port)
	if err != nil {
		return herr.Wrap(err, "probe_failed", "could not inspect local port", "")
	}
	switch b {
	case netprobe.NotListening:
		return herr.New("port_not_listening", fmt.Sprintf("nothing is listening on 127.0.0.1:%d", port),
			"start your web app first (it must bind 127.0.0.1), then publish")
	case netprobe.AllInterfaces:
		return herr.New("port_bound_to_all_interfaces", fmt.Sprintf("port %d is bound to 0.0.0.0 / [::]", port),
			"bind the app to 127.0.0.1 only; tailscale serve cannot share a port bound to all interfaces and the app would also be open to the LAN")
	}
	return nil
}

// checkRemotePort refuses an explicit tailnet port that is not a port at all
// or that lies in the pool of LAN access ports: those are Hearth's own
// listeners, and a serve entry there would shadow one.
func (s *AppService) checkRemotePort(port int) error {
	if port == 0 {
		return nil
	}
	if port < 1 || port > 65535 {
		return herr.New("invalid_argument", fmt.Sprintf("remote port %d is out of range", port), "omit --remote-port to let Hearth choose")
	}
	if pool := s.d.proxyPorts(); inRange(port, pool) {
		return herr.New("invalid_argument",
			fmt.Sprintf("remote port %d is inside the LAN access ports %d–%d, which Hearth uses for its own listeners", port, pool[0], pool[1]),
			"pass --remote-port outside that range, or omit it to let Hearth choose")
	}
	return nil
}

// pickRemotePort prefers the port asked for, then the app's own port, then
// the first free pool port.
func (s *AppService) pickRemotePort(sc *tailscale.ServeConfig, req PublishRequest) (int, error) {
	if req.RemotePort != 0 {
		if sc.HasPort(req.RemotePort) {
			return 0, herr.New("remote_port_taken", fmt.Sprintf("tailnet port %d is already served", req.RemotePort), "omit --remote-port or choose another")
		}
		return req.RemotePort, nil
	}
	if req.Port != 0 && !sc.HasPort(req.Port) {
		return req.Port, nil
	}
	return s.pickPoolPort(sc)
}

// pickPoolPort returns the lowest tailnet port of the pool that is free.
func (s *AppService) pickPoolPort(sc *tailscale.ServeConfig) (int, error) {
	for p := s.d.PortPool[0]; p <= s.d.PortPool[1]; p++ {
		if !sc.HasPort(p) {
			return p, nil
		}
	}
	return 0, herr.New("no_free_remote_port", fmt.Sprintf("tailnet ports %d–%d are all in use", s.d.PortPool[0], s.d.PortPool[1]),
		"unpublish an app you no longer use, or pass --remote-port")
}

// writeServe applies mutate to the live serve config with optimistic locking,
// retrying once on a 412 conflict.
func (s *AppService) writeServe(ctx context.Context, mutate func(*tailscale.ServeConfig) error) error {
	for attempt := 0; attempt < 2; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, tailnetLookTimeout)
		raw, etag, err := s.d.Tailnet.GetServeConfig(cctx)
		cancel()
		if errors.Is(err, tailscale.ErrDenied) {
			s.noteDenied()
		}
		if err != nil {
			return herr.Wrap(err, "serve_read_failed", "could not read tailscale serve config", "")
		}
		sc, err := tailscale.ParseServeConfig(raw)
		if err != nil {
			return herr.Wrap(err, "serve_parse_failed", "tailscale serve config has an unexpected shape", "report this with your tailscale version")
		}
		if err := mutate(sc); err != nil {
			return err
		}
		out, err := sc.Marshal()
		if err != nil {
			return herr.Wrap(err, "serve_encode_failed", "could not encode serve config", "")
		}
		cctx, cancel = context.WithTimeout(ctx, tailnetLookTimeout)
		err = s.d.Tailnet.SetServeConfig(cctx, out, etag)
		cancel()
		if errors.Is(err, tailscale.ErrDenied) {
			s.noteDenied()
		}
		var se *tailscale.StatusError
		if errors.As(err, &se) && se.Code == http.StatusPreconditionFailed && attempt == 0 {
			continue // someone else changed it; re-read and retry once
		}
		if err != nil {
			message, hint := serveWriteFailure(err)
			return herr.Wrap(err, "serve_write_failed", message, hint)
		}
		s.clearDenied()
		return nil
	}
	return herr.New("serve_conflict", "tailscale serve config kept changing underneath us", "retry in a moment")
}

// serveWriteFailure says why tailscaled did not take the serve config Hearth
// sent, in the words of its answer, and what to do about it. The cause itself
// stays in the log (herr keeps it off the wire), so what tailscaled said goes
// into the message. Only a 403 is about the operator: it is the one sentence
// that says where to see about it, without tailscaled's words or the command
// (both are on that page). For every other refusal the words matter, and a
// config tailscaled would not validate would read like a missing permission if
// it came with the operator hint.
func serveWriteFailure(err error) (message, hint string) {
	const unchanged = "nothing was changed"
	code, body, answered := tailscale.StatusOf(err)
	switch {
	case errors.Is(err, tailscale.ErrDenied):
		// tailscaled lets anyone read, and only the operator write.
		return deniedMessage, ""
	case errors.Is(err, tailscale.ErrNotInstalled):
		return "could not reach tailscaled (" + oneLine(err.Error()) + ")", "is Tailscale installed and running? " + unchanged
	case answered && code >= http.StatusInternalServerError:
		return "tailscaled failed to apply the new serve config (" + answerText(code, body) + ")",
			"retry in a moment; if it stays, look at what tailscaled logged"
	case answered:
		return "tailscaled rejected the new serve config (" + answerText(code, body) + ")",
			"tailscaled did not accept the config as Hearth wrote it; " + unchanged +
				". Report this with the text above and your tailscale version (tailscale version)"
	default:
		// Cut off before an answer came back: it may or may not have been applied.
		return "tailscaled gave no answer to the new serve config (" + oneLine(err.Error()) + ")",
			"it may or may not have been applied: look at `tailscale serve status`, then retry"
	}
}

// answerText is LocalAPI's answer in one line: the status, its usual name
// and the body, cut to a length a message can hold.
func answerText(code int, body string) string {
	s := "HTTP " + strconv.Itoa(code)
	if name := http.StatusText(code); name != "" {
		s += " " + name
	}
	if body = oneLine(body); body != "" {
		s += ": " + body
	}
	return s
}

// oneLine folds the whitespace of s and cuts it at 200 runes.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}

// tailnetNote is the line a publish result gets when the app's tailnet entry
// was not written. Tailscale is optional: the app is on the LAN either way,
// and hearth serve writes the entry once it can.
func tailnetNote(err error) string {
	he := herr.From(err)
	switch he.Code {
	case "tailscale_unavailable":
		return "Tailscale was not detected: the app is reachable on the LAN, and hearth serve adds its tailnet entry once Tailscale is set up"
	case "tailscale_denied":
		return "Tailscale did not let Hearth change its serve config (" + operatorFix + "): the app is reachable on the LAN, and its tailnet entry is added once Hearth is allowed to"
	case "tailscale_not_running":
		return "Tailscale is not connected (run `tailscale up`): the app is reachable on the LAN, and its tailnet entry is added once it is"
	case "tailscale_no_https":
		return "Tailscale has no HTTPS certificate enabled: the app is reachable on the LAN, and its tailnet entry is added once HTTPS is on"
	case "funnel_port", "no_free_remote_port":
		return he.Message + "; the app is reachable on the LAN"
	}
	return he.Code + ": the tailnet entry was not written (" + he.Message + "); the app is reachable on the LAN, and hearth serve writes the entry when it can"
}

// tailnetForPublish is the tailnet half of a publish: the app's serve entry,
// planned on a dry run. It never fails on Tailscale's account. What it cannot
// do comes back as a note instead of an entry.
func (s *AppService) tailnetForPublish(ctx context.Context, appID string, port, remotePort int, target string, dryRun bool, now int64) (exp *store.Exposure, plan string, notes []string) {
	notes = []string{}
	look := s.tailnetLookForUse(ctx)
	if look.Err != nil {
		return nil, "", append(notes, tailnetNote(look.Err))
	}
	sc, err := s.readServe(ctx)
	if err != nil {
		return nil, "", append(notes, tailnetNote(err))
	}
	dns := look.Status.Self.DNSName
	// pick is evaluated on the config as read, and again on the one the
	// write is based on: it may have changed in between.
	pick := func(sc *tailscale.ServeConfig) (int, error) {
		p, err := s.pickRemotePort(sc, PublishRequest{Port: port, RemotePort: remotePort})
		if err != nil {
			return 0, err
		}
		if sc.FunnelAllowed(p) {
			return 0, funnelErr(p)
		}
		return p, nil
	}
	p, err := pick(sc)
	if err != nil {
		return nil, "", append(notes, tailnetNote(err))
	}
	plan = fmt.Sprintf("+ tailscale serve https://%s:%d/ -> %s", strings.TrimSuffix(dns, "."), p, target)
	if dryRun {
		// The entry as it would be written, so the caller can tell what the app would get.
		return &store.Exposure{
			ID: "ts:" + strconv.Itoa(p), AppID: appID, Kind: store.KindTailscaleServe,
			RemotePort: p, Target: target, URL: tailscale.URL(dns, p), Managed: true, CreatedAt: now,
		}, plan, notes
	}
	var chosen int
	if err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
		q, err := pick(sc)
		if err != nil {
			return err
		}
		if err := sc.AddHTTPSProxy(dns, q, target); err != nil {
			return herr.Wrap(err, "remote_port_taken", err.Error(), "")
		}
		chosen = q
		return nil
	}); err != nil {
		return nil, "", append(notes, tailnetNote(err))
	}
	plan = fmt.Sprintf("+ tailscale serve https://%s:%d/ -> %s", strings.TrimSuffix(dns, "."), chosen, target)
	return &store.Exposure{
		ID: "ts:" + strconv.Itoa(chosen), AppID: appID, Kind: store.KindTailscaleServe,
		RemotePort: chosen, Target: target, URL: tailscale.URL(dns, chosen), Managed: true, CreatedAt: now,
	}, plan, notes
}

// lanForNewApp picks the access port a new app gets, and the address it is
// opened at from the LAN. It writes nothing: the caller stores the row with
// the app.
func (s *AppService) lanForNewApp(ctx context.Context, appID, target string, now int64) (int, string, error) {
	rows, err := s.d.Store.LiveLanProxies(ctx)
	if err != nil {
		return 0, "", storeErr(err, "failed to read the access ports")
	}
	exp, err := s.d.newLanExposure(ctx, appID, target, now, rows)
	if err != nil {
		return 0, "", err
	}
	return exp.RemotePort, s.d.lanURL(ctx, exp.RemotePort), nil
}

// lanURL is the address an access port is opened at from outside this
// process: the LAN when Hearth can be reached from there, else this machine.
func (d Deps) lanURL(ctx context.Context, port int) string {
	host, _, err := net.SplitHostPort(strings.TrimPrefix(d.notifyBase(ctx), "http://"))
	if err != nil {
		return ""
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/"
}

// sanitizePublishIntegrations validates integration declarations, extracts any
// write-only secrets into toPut, and strips plaintext keys from the stored list.
func sanitizePublishIntegrations(xs []Integration) (sanitized []Integration, toPut map[string]string, err error) {
	if xs == nil {
		return nil, nil, nil
	}
	norm, err := normalizeIntegrations(xs)
	if err != nil {
		return nil, nil, err
	}
	toPut = map[string]string{}
	sanitized = make([]Integration, 0, len(norm))
	for _, x := range norm {
		if x.AuthKind != "" && strings.TrimSpace(x.Key) != "" {
			sec := strings.TrimSpace(x.Key)
			toPut[x.Name] = sec
			x.KeyHint = hintOfSecret(sec)
		}
		x.Key = ""
		x.ClearKey = false
		sanitized = append(sanitized, x)
	}
	return sanitized, toPut, nil
}

// storePublishIntegrationSecrets persists write-only integration secrets
// extracted by sanitizePublishIntegrations.
func (s *AppService) storePublishIntegrationSecrets(ctx context.Context, appID string, toPut map[string]string, now int64) error {
	if len(toPut) == 0 {
		return nil
	}
	return s.d.Store.WithTx(ctx, func(tx *store.Tx) error {
		for name, sec := range toPut {
			if err := tx.PutIntegrationSecret(ctx, appID, name, sec, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// Publish registers an app, gives it a LAN access port and, unless NoExpose,
// a tailnet entry. Tailscale is optional here: when it cannot be used the
// app is registered all the same and the result says so in its notes.
func (s *AppService) Publish(ctx context.Context, req PublishRequest) (*PublishResult, error) {
	if req.StaticPath != "" {
		return s.publishStatic(ctx, req)
	}
	if err := s.validate(&req); err != nil {
		return nil, err
	}
	if err := validateWidgets("service", req.Widgets); err != nil {
		return nil, err
	}
	sanitizedIntegrations, toPut, err := sanitizePublishIntegrations(req.Integrations)
	if err != nil {
		return nil, err
	}
	if _, err := s.d.Store.GetApp(ctx, req.ID); err == nil {
		return nil, herr.New("already_exists", "an app with id "+req.ID+" already exists", "pick another --id, or `hearth app unpublish "+req.ID+"` first")
	}
	takeoverCand, err := s.checkDuplicatePort(ctx, req.Port)
	if err != nil {
		return nil, err
	}
	if err := s.checkLocalPort(ctx, req.Port); err != nil {
		return nil, err
	}
	s.forgetOrphansOf(ctx, req.ID)

	now := s.d.Now().Unix()
	target := "http://127.0.0.1:" + strconv.Itoa(req.Port)
	app := App{
		ID: req.ID, HostID: "local", Name: req.Name, Icon: req.Icon, Description: req.Description,
		Kind: "service", LocalURL: target, Port: req.Port, Workdir: req.Workdir, Owner: req.Owner,
		Source: req.Source, Status: "active", Managed: true, NotifyKey: s.d.NewKey(), NoExpose: req.NoExpose,
		Widgets: marshalDecls(req.Widgets), Integrations: marshalDecls(sanitizedIntegrations),
		NotifyNote: req.NotifyNote, ServiceUnit: req.ServiceUnit, CreatedAt: now, UpdatedAt: now,
	}
	res := &PublishResult{DryRun: req.DryRun}
	if w := workdirWarning(app.Workdir); w != "" {
		res.Notes = append(res.Notes, w)
	}

	lanPort, lanURL, err := s.lanForNewApp(ctx, app.ID, target, now)
	if err != nil {
		return nil, err
	}
	res.LanPort, res.LanURL = lanPort, lanURL

	var exp *store.Exposure
	if req.NoExpose {
		res.Notes = append(res.Notes, "registered without tailnet exposure (--no-expose)")
	} else {
		var notes []string
		exp, res.Plan, notes = s.tailnetForPublish(ctx, app.ID, req.Port, req.RemotePort, target, req.DryRun, now)
		res.Notes = append(res.Notes, notes...)
		if exp != nil {
			app.RemoteURL = exp.URL
		}
	}

	if req.DryRun {
		res.App = app
		res.Exposure = exp // planned, not written
		res.App.NotifyKey = ""
		return res, nil
	}
	if err := s.d.Store.PublishTx(ctx, app, exp, lanExposure(app.ID, lanPort, target, now)); err != nil {
		// roll back the serve entry we just added so nothing dangles
		s.undoServeEntry(ctx, exp)
		return nil, herr.Wrap(err, "store_error", "failed to save the app", "check that the data directory is writable")
	}
	if err := s.storePublishIntegrationSecrets(ctx, app.ID, toPut, now); err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to save integration secret", "check that the data directory is writable")
	}
	if takeoverCand != "" {
		if err := s.d.Store.WithTx(ctx, func(tx *store.Tx) error { return tx.SetCandidateApp(ctx, takeoverCand, app.ID) }); err != nil {
			slog.Warn("publish: failed to link taken-over candidate", "candidate", takeoverCand, "app", app.ID, "err", err.Error())
		}
	}
	res.App = app
	res.Exposure = exp
	res.NotifyKey = app.NotifyKey
	res.Notify = newNotifyHint(s.d.notifyBase(ctx))
	res.App.NotifyKey = ""
	res.Notes = append(res.Notes, "notify_key is shown only once; store it in your app's environment")
	return res, nil
}

// Unpublish removes an app and every tailscale serve entry Hearth created for
// it. Entries Hearth did not create are never touched. Without Tailscale the
// app is still removed; its entries are then flagged as left behind, and the
// remote reconcile takes them away once Tailscale can be reached.
func (s *AppService) Unpublish(ctx context.Context, id string, keepServe bool) (*App, error) {
	app, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	now := s.d.Now().Unix()
	if keepServe {
		// The entries stay, so they stop being Hearth's: the reconcile must
		// neither maintain nor remove them.
		if err := s.d.Store.ReleaseExposures(ctx, id, now); err != nil {
			return nil, herr.Wrap(err, "store_error", "failed to release exposures", "")
		}
	} else {
		leftBehind, err := s.removeServeEntries(ctx, id)
		if err != nil {
			return nil, err
		}
		if leftBehind {
			if err := s.d.Store.MarkOrphanExposures(ctx, id); err != nil {
				return nil, herr.Wrap(err, "store_error", "failed to mark exposures left behind", "")
			}
		}
	}
	if _, err := s.d.Store.SoftDeleteExposures(ctx, id, now); err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to delete exposures", "")
	}
	if err := s.d.Store.SoftDeleteApp(ctx, id, now); err != nil && err != store.ErrNotFound {
		return nil, herr.Wrap(err, "store_error", "failed to delete app", "")
	}
	app.NotifyKey = ""
	return &app, nil
}

// removeServeEntries takes away the tailnet entries Hearth created for an
// app. An entry someone repointed by hand stops the removal with
// serve_entry_changed: it is not Hearth's to delete. When Tailscale cannot be
// used nothing is removed and leftBehind says so.
func (s *AppService) removeServeEntries(ctx context.Context, id string) (leftBehind bool, err error) {
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	exps, err := s.d.Store.ListExposuresOf(ctx, id, store.KindTailscaleServe)
	if err != nil {
		return false, herr.Wrap(err, "store_error", "failed to read exposures", "")
	}
	managed := make([]store.Exposure, 0, len(exps))
	for _, e := range exps {
		if e.Managed {
			managed = append(managed, e)
		}
	}
	if len(managed) == 0 {
		return false, nil
	}
	st, err := s.tailnetStatus(ctx)
	if err != nil {
		return true, nil
	}
	for _, e := range managed {
		e := e
		err := s.writeServe(ctx, func(sc *tailscale.ServeConfig) error {
			// only remove it if it still points where we left it
			if got := sc.ProxiesOnPort(e.RemotePort); len(got) > 0 && !sameTarget(got[0], e.Target) {
				return herr.New("serve_entry_changed",
					fmt.Sprintf("tailnet port %d now proxies to %s, not %s", e.RemotePort, got[0], e.Target),
					"someone changed this entry by hand; remove it yourself with `tailscale serve --https="+strconv.Itoa(e.RemotePort)+" off`, or rerun with --keep-serve")
			}
			sc.RemovePort(st.Self.DNSName, e.RemotePort)
			return nil
		})
		if he := herr.From(err); he.Code == "serve_entry_changed" {
			return false, err
		}
		if err != nil {
			// Refused or failed: the entry stays where it is for now.
			slog.Warn("publish: a serve entry could not be removed; the remote reconcile retries", "app", id, "port", e.RemotePort, "err", err.Error())
			return true, nil
		}
	}
	return false, nil
}

// forgetOrphansOf takes away what a previous app of this id left in tailscale
// serve, just before the id is used again: the records of those entries go
// with the tombstone, and nothing would remember to remove them afterwards.
// Best effort: when Tailscale cannot be used the entries stay.
func (s *AppService) forgetOrphansOf(ctx context.Context, id string) {
	s.remoteMu.Lock()
	defer s.remoteMu.Unlock()
	// Only rows flagged when their app was removed count, so a new id costs
	// one read of the table and nothing else.
	rows, err := s.d.Store.OrphanExposures(ctx)
	if err != nil {
		return
	}
	mine := make([]store.Exposure, 0, len(rows))
	for _, r := range rows {
		if r.AppID == id {
			mine = append(mine, r)
		}
	}
	if len(mine) == 0 {
		return
	}
	if look := s.tailnetLookForUse(ctx); look.Err == nil {
		_ = s.removeOrphans(ctx, look.Status.Self.DNSName, mine)
	}
}

// UnpublishPlan is what an unpublish would do to an app, worked out without
// changing anything.
type UnpublishPlan struct {
	App          App        `json:"app"`
	Kind         string     `json:"kind"` // service | link | static | builtin
	KeepServe    bool       `json:"keep_serve"`
	ServeEntries []Exposure `json:"serve_entries"` // Hearth-created entries that would be removed
	// ListedAsDeleted: the app would be left under「添加应用 › 已删除」,
	// its discovery candidate staying with it instead of being found again.
	ListedAsDeleted bool `json:"listed_as_deleted"`
	DeletesWidgets  bool `json:"deletes_widgets"`
	// Warnings say why the real run may still stop before it is done.
	Warnings []string `json:"warnings,omitempty"`
}

// PlanUnpublish describes what Unpublish (keepServe) or Delete (the default)
// would do. It writes nothing; the only call beyond the store is a read of
// the live serve config, to tell whether an entry Hearth created still points
// where it was left.
func (s *AppService) PlanUnpublish(ctx context.Context, id string, keepServe bool) (*UnpublishPlan, error) {
	app, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	app.NotifyKey = ""
	plan := &UnpublishPlan{App: app, Kind: appKind(app), KeepServe: keepServe, ServeEntries: []Exposure{}}
	exps, err := s.d.Store.ListExposuresOf(ctx, id, store.KindTailscaleServe)
	if err != nil {
		return nil, herr.Wrap(err, "store_error", "failed to read exposures", "")
	}
	if keepServe {
		return plan, nil
	}
	plan.ListedAsDeleted, plan.DeletesWidgets = true, true
	for _, e := range exps {
		if e.Managed {
			plan.ServeEntries = append(plan.ServeEntries, e)
		}
	}
	plan.Warnings = s.unpublishWarnings(ctx, plan.ServeEntries)
	return plan, nil
}

// unpublishWarnings names what the real Unpublish will not be able to do
// with these entries: remove them now (Tailscale out of reach: they are left
// behind and removed by hearth serve later), or remove them at all (someone
// repointed one by hand).
func (s *AppService) unpublishWarnings(ctx context.Context, entries []Exposure) []string {
	if len(entries) == 0 {
		return nil
	}
	_, err := s.tailnetStatus(ctx)
	if err != nil {
		he := herr.From(err)
		return []string{he.Code + ": " + he.Message + " (the entries stay in tailscale serve for now; hearth serve removes them once Tailscale can be reached)"}
	}
	sc, err := s.readServe(ctx)
	if err != nil {
		return []string{"serve_read_failed: could not read tailscale serve config (the entries stay in tailscale serve for now; hearth serve removes them once it can be read)"}
	}
	var warns []string
	for _, e := range entries {
		// only remove it if it still points where we left it
		if got := sc.ProxiesOnPort(e.RemotePort); len(got) > 0 && !sameTarget(got[0], e.Target) {
			warns = append(warns, fmt.Sprintf("serve_entry_changed: tailnet port %d now proxies to %s, not %s", e.RemotePort, got[0], e.Target))
		}
	}
	return warns
}
