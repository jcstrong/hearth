package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/iconlib"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/version"
	"github.com/jcstrong/hearth/internal/widgetproxy"
)

// The V1 entry routes: registry writes, discovery, notifications,
// settings, diagnostics, the icon library and the /w/ widget proxy. Writes made
// through REST are attributed to the user, like the M3 UI routes.

func (h *handler) registerV1(mux *http.ServeMux) {
	// registry
	mux.HandleFunc("POST /api/apps/link", h.addLink)
	mux.HandleFunc("POST /api/apps/quick-link", h.quickAddLink)
	mux.HandleFunc("PUT /api/apps/{id}/meta", h.putMeta)
	mux.HandleFunc("PUT /api/apps/{id}/widgets/{name}", h.putWidget)
	// The crop of one size, drawn by the user in the settings page, and the
	// server-side look at the page an embed widget frames. Neither has a CLI
	// or MCP counterpart: both are the user's, not an agent's.
	mux.HandleFunc("PUT /api/apps/{id}/widgets/{name}/crop", h.putWidgetCrop)
	mux.HandleFunc("GET /api/apps/{id}/widgets/{name}/embed-check", h.embedCheck)
	// What browsers measured for a widget, and what its page's lint and
	// those measurements say: the settings page's marks come from here.
	mux.HandleFunc("POST /api/apps/{id}/widgets/{name}/reports", h.postWidgetReports)
	mux.HandleFunc("GET /api/apps/{id}/widgets/{name}/check", h.widgetCheck)
	mux.HandleFunc("POST /api/apps/{id}/widgets/refresh", h.refreshWidgets)
	mux.HandleFunc("DELETE /api/apps/{id}/widgets/{name}", h.deleteWidget)
	mux.HandleFunc("POST /api/apps/{id}/expose", h.exposeApp)
	// Taking an app off the tailnet is the user's: an agent cannot undo it
	// for them, and the entry may be what they reach the page through.
	mux.HandleFunc("DELETE /api/apps/{id}/expose", h.unexposeApp)
	mux.HandleFunc("POST /api/apps/{id}/mute", h.muteApp)
	mux.HandleFunc("POST /api/apps/{id}/notify-key", h.rotateNotifyKey)
	mux.HandleFunc("POST /api/apps/{id}/notify-test", h.notifyTest)
	// The apps a delete left under「添加应用 › 已删除」, and the way back.
	mux.HandleFunc("GET /api/deleted-apps", h.listDeletedApps)
	mux.HandleFunc("POST /api/apps/{id}/restore", h.restoreApp)
	// Same-origin / sandboxed-widget read-only API proxy for custodian integrations.
	mux.HandleFunc("GET /api/apps/{id}/integrations/{name}/proxy", h.proxyIntegration)
	mux.HandleFunc("GET /api/apps/{id}/integrations/{name}/proxy/{rest...}", h.proxyIntegration)
	mux.HandleFunc("OPTIONS /api/apps/{id}/integrations/{name}/proxy", h.proxyIntegrationOptions)
	mux.HandleFunc("OPTIONS /api/apps/{id}/integrations/{name}/proxy/{rest...}", h.proxyIntegrationOptions)
	// discovery
	mux.HandleFunc("GET /api/candidates", h.listCandidates)
	mux.HandleFunc("POST /api/discovery/scan", h.scan)
	mux.HandleFunc("POST /api/candidates/{id}/adopt", h.adoptCandidate)
	mux.HandleFunc("POST /api/candidates/{id}/restore", h.restoreCandidate)
	mux.HandleFunc("GET /api/candidates/{id}/icon", h.candidateIcon)
	mux.HandleFunc("DELETE /api/candidates/{id}", h.deleteCandidate)
	// notifications
	mux.HandleFunc("GET /api/notifications/recent", h.recentNotifications)
	mux.HandleFunc("POST /api/notifications/seen", h.markSeen)
	mux.HandleFunc("GET /api/notify/devices", h.listDevices)
	mux.HandleFunc("POST /api/notify/devices", h.addDevice)
	mux.HandleFunc("DELETE /api/notify/devices/{name}", h.removeDevice)
	mux.HandleFunc("POST /api/notify/devices/test", h.testDevices)
	mux.HandleFunc("POST /api/notify/devices/{name}/test", h.testDevice)
	mux.HandleFunc("GET /api/notify/dnd", h.getDND)
	mux.HandleFunc("PUT /api/notify/dnd", h.putDND)
	// Web Push: the key to subscribe with and the subscriptions; writes go
	// through the origin guard like every other write here.
	mux.HandleFunc("GET /api/notify/push", h.pushInfo)
	mux.HandleFunc("POST /api/notify/push", h.savePush)
	mux.HandleFunc("DELETE /api/notify/push/{id}", h.removePush)
	mux.HandleFunc("POST /api/notify/push/test", h.testPush)
	// settings, diagnostics, icon library
	mux.HandleFunc("GET /api/settings", h.getSettings)
	mux.HandleFunc("PUT /api/settings", h.putSettings)
	mux.HandleFunc("GET /api/diagnostics", h.diagnostics)
	mux.HandleFunc("POST /api/diagnostics/push-probe", h.diagnosticsPushProbe)
	mux.HandleFunc("POST /api/diagnostics/health-probe", h.diagnosticsHealthProbe)
	// Network settings: how Tailscale is doing and what is exposed, and the
	// way to put Hearth itself back on the tailnet.
	mux.HandleFunc("GET /api/network", h.network)
	mux.HandleFunc("POST /api/network/expose-self", h.exposeSelf)
	mux.HandleFunc("GET /api/iconlib", h.searchIconlib)
	mux.HandleFunc("GET /api/iconlib/{slug}", h.iconlibIcon)
	// Widget proxy. The subtree catch below keeps unmatched /w/
	// paths (wrong method, missing name) away from the front-end fallback.
	mux.Handle("GET /w/_kit/kit.css", widgetproxy.NewKitHandler(h.svc.UI))
	mux.Handle("GET /w/_kit/kit.js", widgetproxy.NewKitJSHandler())
	mux.Handle("GET /w/{app_id}/{name}", widgetproxy.NewHandler(h.svc.UI, version.Version, nil))
	mux.Handle("GET /w/{app_id}/{name}/{path...}", widgetproxy.NewFileHandler(h.svc.UI))
	mux.HandleFunc("/w/", h.notFound)
}

// homeAppBody answers with the HomeApp shape every V1 write returns (批次计划
// S7 第 1 条: link, expose and mute all assemble the response via UI.HomeApp).
func (h *handler) homeAppBody(w http.ResponseWriter, r *http.Request, id string, status int) {
	ha, err := h.svc.UI.HomeApp(r.Context(), id)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, status, ha)
}

func (h *handler) addLink(w http.ResponseWriter, r *http.Request) {
	var req service.NewLinkApp
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	app, err := h.svc.Apps.AddLinkAskedFrom(r.Context(), service.ActorUser, req, framingOrigins(r))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusCreated)
}

func (h *handler) quickAddLink(w http.ResponseWriter, r *http.Request) {
	var req service.QuickLinkRequest
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	app, err := h.svc.Apps.QuickAddLink(r.Context(), service.ActorUser, req, framingOrigins(r))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusCreated)
}

func (h *handler) putMeta(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.AppMetaPatch
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	// The page that asks is the one that would show the app's preview, so
	// where it lives is what a new preview address is checked against.
	out, err := h.svc.UI.SetMetaAskedFrom(r.Context(), service.ActorUser, r.PathValue("id"), req.AppMetaPatch, req.DryRun, framingOrigins(r))
	h.reply(w, out, err)
}

func (h *handler) putWidget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.WidgetUpsertRequest
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	req.Name = r.PathValue("name")
	out, err := h.svc.UI.UpsertWidget(r.Context(), service.ActorUser, r.PathValue("id"), req.WidgetUpsertRequest, req.DryRun)
	h.reply(w, out, err)
}

func (h *handler) deleteWidget(w http.ResponseWriter, r *http.Request) {
	dry := r.URL.Query().Get("dry_run") == "true"
	out, err := h.svc.UI.RemoveWidget(r.Context(), service.ActorUser, r.PathValue("id"), r.PathValue("name"), dry)
	h.reply(w, out, err)
}

// putWidgetCrop answers PUT /api/apps/{id}/widgets/{name}/crop with
// {"size":"m","crop":{…},"dry_run":false}; a crop left out or null clears the
// size's crop. The answer is the HomeApp, like every widget write.
func (h *handler) putWidgetCrop(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.WidgetCropRequest
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.SetWidgetCrop(r.Context(), service.ActorUser, r.PathValue("id"), r.PathValue("name"), req.WidgetCropRequest, req.DryRun)
	h.reply(w, out, err)
}

// embedCheck answers GET /api/apps/{id}/widgets/{name}/embed-check. The page
// that will frame the widget is the one asking, so its own address is where
// the framing page lives.
func (h *handler) embedCheck(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.EmbedCheck(r.Context(), r.PathValue("id"), r.PathValue("name"), framingOrigins(r))
	h.reply(w, out, err)
}

// framingOrigins is where the asking page may live: the address the browser
// used for this request, as http and as https, since a proxy in front of
// Hearth may have terminated TLS. nil when the request names no host.
func framingOrigins(r *http.Request) []string {
	host := requestHost(r)
	if host == "" {
		return nil
	}
	return []string{"http://" + host, "https://" + host}
}

// postWidgetReports answers POST /api/apps/{id}/widgets/{name}/reports with
// {"saved": n}. The body is what the browser that showed the widget measured:
// a JSON array of reports, at most 16.
func (h *handler) postWidgetReports(w http.ResponseWriter, r *http.Request) {
	var req []service.WidgetReportIn
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	saved, err := h.svc.UI.SaveWidgetReports(r.Context(), r.PathValue("id"), r.PathValue("name"), req)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, widgetReportsSaved{saved})
}

type widgetReportsSaved struct {
	Saved int `json:"saved"`
}

// widgetCheck answers GET /api/apps/{id}/widgets/{name}/check: the lint of
// the page Hearth hosts for the widget, what browsers measured, and how each
// declared size stands.
func (h *handler) widgetCheck(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.WidgetCheck(r.Context(), r.PathValue("id"), r.PathValue("name"))
	h.reply(w, out, err)
}

func (h *handler) refreshWidgets(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	app, err := h.svc.Apps.Get(r.Context(), id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	if key := bearer(r); key != "" && key != app.NotifyKey {
		h.writeError(w, herr.New("unauthorized", "unknown or invalid notify key",
			"send the app's notify_key as `Authorization: Bearer <key>`"))
		return
	}
	h.svc.UI.RequestWidgetData(id, "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "app_id": id})
}

func (h *handler) exposeApp(w http.ResponseWriter, r *http.Request) {
	app, err := h.svc.Apps.Expose(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusOK)
}

// unexposeApp answers DELETE /api/apps/{id}/expose with the app as it is
// off the tailnet.
func (h *handler) unexposeApp(w http.ResponseWriter, r *http.Request) {
	app, err := h.svc.Apps.Unexpose(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusOK)
}

func (h *handler) muteApp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Until *int64 `json:"until"`
	}
	if err := decode(w, r, &req, true); err != nil {
		h.writeUIError(w, err)
		return
	}
	app, err := h.svc.Apps.Mute(r.Context(), r.PathValue("id"), req.Until)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusOK)
}

func (h *handler) rotateNotifyKey(w http.ResponseWriter, r *http.Request) {
	key, err := h.svc.Apps.RotateNotifyKey(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"notify_key": key})
}

func (h *handler) notifyTest(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.Notify.SendTest(r.Context(), r.PathValue("id"))
	h.reply(w, res, err)
}

func (h *handler) integrationProxyCORS(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	if origin == "null" {
		// Sandboxed /w/ widget and hosted preview iframes send Origin: null.
		w.Header().Set("Access-Control-Allow-Origin", "null")
		w.Header().Add("Vary", "Origin")
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || !strings.EqualFold(u.Host, requestHost(r)) {
		h.writeUIError(w, forbiddenOrigin())
		return false
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
	return true
}

func (h *handler) proxyIntegrationOptions(w http.ResponseWriter, r *http.Request) {
	if !h.integrationProxyCORS(w, r) {
		return
	}
	hd := w.Header()
	hd.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	hd.Set("Access-Control-Allow-Headers", "Accept, Accept-Language, Range, If-None-Match, If-Modified-Since")
	hd.Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) proxyIntegration(w http.ResponseWriter, r *http.Request) {
	if !h.integrationProxyCORS(w, r) {
		return
	}
	resp, err := h.svc.UI.ProxyIntegration(
		r.Context(),
		r.PathValue("id"),
		r.PathValue("name"),
		r.PathValue("rest"),
		r.Method,
		r.URL.Query(),
		r.Header,
	)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	hd := w.Header()
	for k, vs := range resp.Headers {
		hd[k] = append([]string(nil), vs...)
	}
	hd.Set("Content-Type", resp.ContentType)
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "no-store")
	if resp.KeyState != "" {
		hd.Set("X-Hearth-Key-State", resp.KeyState)
		hd.Set("Access-Control-Expose-Headers", "X-Hearth-Key-State")
	}
	w.WriteHeader(resp.Status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(resp.Body)
	}
}

func (h *handler) listCandidates(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Discovery.Candidates(r.Context())
	if out == nil && err == nil {
		out = []service.Candidate{}
	}
	h.reply(w, out, err)
}

func (h *handler) scan(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Discovery.Scan(r.Context())
	h.reply(w, out, err)
}

func (h *handler) adoptCandidate(w http.ResponseWriter, r *http.Request) {
	app, err := h.svc.Discovery.Adopt(r.Context(), service.ActorUser, r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusCreated)
}

func (h *handler) restoreCandidate(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Discovery.RestoreCandidate(r.Context(), r.PathValue("id"))
	h.reply(w, out, err)
}

func (h *handler) candidateIcon(w http.ResponseWriter, r *http.Request) {
	f, err := h.svc.Discovery.Icon(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	serveIconFile(w, r, f)
}

// deleteCandidate moves a discovered service under「发现 · 未采纳」and answers with
// its entry there.
func (h *handler) deleteCandidate(w http.ResponseWriter, r *http.Request) {
	app, err := h.svc.Discovery.DeleteCandidate(r.Context(), service.ActorUser, r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.DeletedApp(r.Context(), app.ID)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) listDeletedApps(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.DeletedApps(r.Context())
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	if out == nil {
		out = []service.DeletedApp{}
	}
	writeJSON(w, http.StatusOK, out)
}

// restoreApp brings an app back from「发现 · 未采纳」and answers with it as the home
// screen has it.
func (h *handler) restoreApp(w http.ResponseWriter, r *http.Request) {
	app, err := h.svc.Apps.Restore(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.homeAppBody(w, r, app.ID, http.StatusOK)
}

func (h *handler) recentNotifications(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit")) // clamped by the service
	out, err := h.svc.Notify.Recent(r.Context(), limit)
	h.reply(w, out, err)
}

func (h *handler) markSeen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UpToID int64 `json:"up_to_id"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.Notify.MarkSeen(r.Context(), req.UpToID)
	h.reply(w, out, err)
}

func (h *handler) listDevices(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Notify.ListDevices(r.Context())
	if out == nil && err == nil {
		out = []service.DeviceInfo{}
	}
	h.reply(w, out, err)
}

func (h *handler) addDevice(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Key    string `json:"key"`
		Server string `json:"server,omitempty"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	di, err := h.svc.Notify.AddDevice(r.Context(), req.Name, req.Key, req.Server)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, di)
}

func (h *handler) removeDevice(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Notify.RemoveDevice(r.Context(), r.PathValue("name")); err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

func (h *handler) testDevices(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Notify.TestDevices(r.Context())
	if out == nil && err == nil {
		out = []service.DeliveryResult{}
	}
	h.reply(w, out, err)
}

// testDevice answers POST /api/notify/devices/{name}/test with the outcome
// for that one device, in the shape the route for every device answers in.
func (h *handler) testDevice(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Notify.TestDevice(r.Context(), r.PathValue("name"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	h.reply(w, []service.DeliveryResult{out}, nil)
}

func (h *handler) getDND(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Notify.GetDND(r.Context())
	h.reply(w, out, err)
}

// putDND answers PUT /api/notify/dnd with the setting as it is afterwards.
func (h *handler) putDND(w http.ResponseWriter, r *http.Request) {
	var u service.DNDUpdate
	if err := decode(w, r, &u, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	d, err := u.Dnd()
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.Notify.SetDND(r.Context(), d)
	h.reply(w, out, err)
}

// pushInfo answers GET /api/notify/push: the application server key, the
// subscriptions without their endpoints, and the push-only proxy masked.
func (h *handler) pushInfo(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Notify.PushInfo(r.Context())
	h.reply(w, out, err)
}

// savePush answers POST /api/notify/push with the same state as GET: 201 when
// a subscription was added, 200 when one was refreshed or renamed or the proxy
// was set.
func (h *handler) savePush(w http.ResponseWriter, r *http.Request) {
	var req service.PushSaveRequest
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, created, err := h.svc.Notify.SavePush(r.Context(), req)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, out)
}

func (h *handler) removePush(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Notify.RemovePush(r.Context(), r.PathValue("id")); err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

// testPush answers POST /api/notify/push/test. The body is optional: {"id":
// "<subscription>"} tests that one, anything else tests every subscription.
func (h *handler) testPush(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := decode(w, r, &req, true); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.Notify.TestPush(r.Context(), req.ID)
	if out == nil && err == nil {
		out = []service.DeliveryResult{}
	}
	h.reply(w, out, err)
}

func (h *handler) getSettings(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.Settings(r.Context())
	h.reply(w, out, err)
}

func (h *handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.SettingsPatch
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.SetSettings(r.Context(), service.ActorUser, req.SettingsPatch, req.DryRun)
	h.reply(w, out, err)
}

func (h *handler) network(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Network.State(r.Context())
	h.reply(w, out, err)
}

// exposeSelf answers POST /api/network/expose-self with the network state as
// it is afterwards.
func (h *handler) exposeSelf(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Apps.ExposeSelf(r.Context()); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.Network.State(r.Context())
	h.reply(w, out, err)
}

func (h *handler) diagnostics(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Diag.Run(r.Context())
	h.reply(w, out, err)
}

func (h *handler) diagnosticsPushProbe(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Diag.ProbePush(r.Context())
	h.reply(w, out, err)
}

func (h *handler) diagnosticsHealthProbe(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Diag.ProbeHealth(r.Context())
	h.reply(w, out, err)
}

// iconLibEntry is one row of GET /api/iconlib.
type iconLibEntry struct {
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

func (h *handler) searchIconlib(w http.ResponseWriter, r *http.Request) {
	limit := 24
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			h.writeUIError(w, herr.New("invalid_limit", "limit must be a number between 1 and 60", "pass ?limit=24 or omit it"))
			return
		}
		limit = n
	}
	if limit > 60 {
		limit = 60
	}
	slugs := iconlib.Search(r.URL.Query().Get("q"), limit)
	out := make([]iconLibEntry, 0, len(slugs))
	for _, s := range slugs {
		out = append(out, iconLibEntry{Slug: s, URL: "/api/iconlib/" + s})
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *handler) iconlibIcon(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	data, etag, ok := iconlib.Icon(slug)
	if !ok {
		h.writeUIError(w, herr.New("iconlib_not_found", "the icon library has no icon named "+slug, "search with GET /api/iconlib?q="))
		return
	}
	serveIconFile(w, r, service.IconFile{Data: data, ETag: etag, ContentType: "image/svg+xml"})
}

// serveIconFile writes an icon image with the same safety headers as the M3
// app icon route: the SVG cannot run scripts and must not be sniffed.
func serveIconFile(w http.ResponseWriter, r *http.Request, f service.IconFile) {
	hd := w.Header()
	hd.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "no-cache")
	if f.ETag != "" {
		etag := `"` + strings.Trim(f.ETag, `"`) + `"`
		hd.Set("ETag", etag)
		if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	ct := f.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	hd.Set("Content-Type", ct)
	_, _ = w.Write(f.Data)
}
