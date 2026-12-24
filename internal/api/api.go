// Package api exposes the service layer over HTTP (REST). Handlers stay thin.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/version"
)

type handler struct {
	svc       *service.Services
	log       *slog.Logger
	bus       *service.EventBus
	static    fs.FS
	heartbeat time.Duration
}

// Options are the optional parts of the router.
type Options struct {
	// Events feeds GET /api/events; nil means a bus nobody publishes on.
	Events *service.EventBus
	// Static is the front end file tree (index.html at its root); nil means the
	// embedded web/dist/app.
	Static fs.FS
}

// NewHandler builds the REST router with default options. A nil logger falls
// back to slog.Default().
func NewHandler(svc *service.Services, logger *slog.Logger) http.Handler {
	return NewHandlerWith(svc, logger, Options{})
}

// NewHandlerWith builds the REST router, SSE endpoint and static front end.
func NewHandlerWith(svc *service.Services, logger *slog.Logger, opts Options) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	if opts.Events == nil {
		opts.Events = service.NewEventBus()
	}
	h := &handler{svc: svc, log: logger, bus: opts.Events, static: opts.Static, heartbeat: 25 * time.Second}
	if h.static == nil {
		h.static = embeddedStatic()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", h.healthz)
	mux.HandleFunc("GET /api/version", h.version)
	mux.HandleFunc("GET /api/apps", h.listApps)
	mux.HandleFunc("POST /api/apps", h.publish)
	mux.HandleFunc("GET /api/apps/{id}", h.getApp)
	mux.HandleFunc("DELETE /api/apps/{id}", h.unpublish)
	mux.HandleFunc("POST /api/notify", h.notify)
	mux.HandleFunc("GET /api/notifications", h.listNotifications)
	// Bark-compatible endpoints: point a script's Bark server at <hearth>/bark
	// and use the app's notify key as the device key.
	mux.HandleFunc("POST /bark/push", h.barkPush)
	for _, m := range []string{"GET", "POST"} {
		mux.HandleFunc(m+" /bark/{key}", h.barkPath)
		mux.HandleFunc(m+" /bark/{key}/{rest...}", h.barkPath)
	}
	// Known paths with the wrong method get 405 instead of 404.
	mux.HandleFunc("/api/apps", h.methodNotAllowed)
	mux.HandleFunc("/api/apps/{id}", h.methodNotAllowed)
	h.registerUI(mux)
	h.registerV1(mux)
	h.registerBuiltin(mux)
	// Everything else: API/Bark/healthz leftovers get a JSON 404, the rest is
	// the front end (unknown paths fall back to index.html).
	mux.HandleFunc("/", h.fallback)
	return guard(withLocale(mux))
}

func withLocale(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := i18n.WithRequestLocale(
			r.Context(),
			r.URL.Query().Get("lang"),
			r.Header.Get("X-Hearth-Locale"),
			r.Header.Get("Accept-Language"),
		)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *handler) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *handler) version(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"version": version.Version,
		"commit":  version.Commit,
		"go":      version.GoVersion(),
	})
}

func (h *handler) listApps(w http.ResponseWriter, r *http.Request) {
	apps, err := h.svc.Apps.List(r.Context())
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": apps})
}

func (h *handler) getApp(w http.ResponseWriter, r *http.Request) {
	app, err := h.svc.Apps.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"app": app})
}

func (h *handler) publish(w http.ResponseWriter, r *http.Request) {
	var req service.PublishRequest
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		h.writeError(w, herr.Wrap(err, "invalid_argument", "could not read request body", "send a JSON object under 64KB"))
		return
	}
	if err := json.Unmarshal(body, &req); err != nil {
		h.writeError(w, herr.Wrap(err, "invalid_argument", "request body is not valid JSON", `example: {"name":"Demo","port":5199}`))
		return
	}
	req.Source = "api"
	res, err := h.svc.Apps.Publish(r.Context(), req)
	if err != nil {
		h.writeError(w, err)
		return
	}
	status := http.StatusCreated
	if res.DryRun {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}

func (h *handler) unpublish(w http.ResponseWriter, r *http.Request) {
	keep := r.URL.Query().Get("keep_serve") == "true"
	id := r.PathValue("id")
	if keep {
		app, err := h.svc.Apps.Unpublish(r.Context(), id, true)
		if err != nil {
			h.writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"app": app})
		return
	}
	// DELETE applies to every kind. Delete also removes the serve
	// entries Hearth created for service and static apps, and leaves the
	// app under「已删除」.
	app, err := h.svc.Apps.Delete(r.Context(), id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"app": app})
}

func bearer(r *http.Request) string {
	v := r.Header.Get("Authorization")
	if len(v) > 7 && strings.EqualFold(v[:7], "bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return ""
}

func (h *handler) notify(w http.ResponseWriter, r *http.Request) {
	key := bearer(r)
	if key == "" {
		h.writeError(w, herr.New("unauthorized", "missing notify key", "send the app's notify_key as `Authorization: Bearer <key>`"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		h.writeError(w, herr.Wrap(err, "invalid_argument", "could not read request body", "send a JSON object under 64KB"))
		return
	}
	var req service.NotifyRequest
	if err := json.Unmarshal(body, &req); err != nil {
		h.writeError(w, herr.Wrap(err, "invalid_argument", "request body is not valid JSON", `example: {"title":"备份完成","body":"耗时 3 分钟","level":"active"}`))
		return
	}
	req.Ingress = "api"
	res, err := h.svc.Notify.SendForKey(r.Context(), key, req)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) listNotifications(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := h.svc.Notify.List(r.Context(), r.URL.Query().Get("app"), limit)
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"notifications": list})
}

// barkParams reads title/body/level/url/group/subtitle from the query string
// and from a POST body (JSON or form). Unknown Bark options are ignored.
func barkParams(r *http.Request) map[string]string {
	out := map[string]string{}
	for k, v := range r.URL.Query() {
		if len(v) > 0 {
			out[k] = v[0]
		}
	}
	if r.Method != http.MethodPost {
		return out
	}
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, 64<<10))
	if err != nil || len(body) == 0 {
		return out
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var m map[string]any
		if json.Unmarshal(body, &m) == nil {
			for k, v := range m {
				switch t := v.(type) {
				case string:
					out[k] = t
				case float64:
					out[k] = strconv.FormatFloat(t, 'f', -1, 64)
				}
			}
		}
		return out
	}
	if vals, err := url.ParseQuery(string(body)); err == nil {
		for k, v := range vals {
			if len(v) > 0 {
				out[k] = v[0]
			}
		}
	}
	return out
}

func applyBarkParams(req *service.NotifyRequest, p map[string]string) {
	if req.Title == "" {
		req.Title = p["title"]
	}
	if req.Body == "" {
		req.Body = p["body"]
	}
	if sub := p["subtitle"]; sub != "" {
		req.Body = strings.TrimSpace(sub + "\n" + req.Body)
	}
	req.Level, req.URL, req.Group, req.DedupeKey = p["level"], p["url"], p["group"], p["dedupe_key"]
}

// barkPath handles GET|POST /bark/{key}[/{body}|/{title}/{body}|/{title}/{subtitle}/{body}].
func (h *handler) barkPath(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.EscapedPath(), "/bark/")
	segs := strings.Split(rest, "/")
	for i, sg := range segs {
		if u, err := url.PathUnescape(sg); err == nil {
			segs[i] = u
		}
	}
	for len(segs) > 1 && segs[len(segs)-1] == "" {
		segs = segs[:len(segs)-1]
	}
	key, parts := segs[0], segs[1:]
	req := service.NotifyRequest{Ingress: "bark-compat"}
	switch len(parts) {
	case 0:
	case 1:
		req.Body = parts[0]
	case 2:
		req.Title, req.Body = parts[0], parts[1]
	default:
		req.Title, req.Body = parts[0], strings.Join(parts[2:], "/")
		req.Body = strings.TrimSpace(parts[1] + "\n" + req.Body)
	}
	applyBarkParams(&req, barkParams(r))
	h.sendBark(w, r, key, req)
}

// barkPush handles POST /bark/push {"device_key": "<notify key>", ...}.
func (h *handler) barkPush(w http.ResponseWriter, r *http.Request) {
	p := barkParams(r)
	req := service.NotifyRequest{Ingress: "bark-compat"}
	applyBarkParams(&req, p)
	h.sendBark(w, r, p["device_key"], req)
}

// sendBark replies in Bark's own JSON shape so existing scripts keep working.
func (h *handler) sendBark(w http.ResponseWriter, r *http.Request, key string, req service.NotifyRequest) {
	res, err := h.svc.Notify.SendForKey(r.Context(), key, req)
	if err != nil {
		he := herr.From(err)
		status := statusFor(he)
		if status >= 500 {
			h.log.Error("bark-compat request failed", "code", he.Code)
		}
		writeJSON(w, status, map[string]any{"code": status, "message": he.Message, "fix_hint": he.FixHint, "timestamp": time.Now().Unix()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "success", "timestamp": time.Now().Unix(), "id": res.ID})
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request) {
	h.writeError(w, herr.New("not_found", "no such route: "+r.URL.Path, "see GET /api/apps, POST /api/apps, DELETE /api/apps/{id}, GET /api/version, GET /healthz"))
}

func (h *handler) methodNotAllowed(w http.ResponseWriter, r *http.Request) {
	h.writeError(w, herr.New("method_not_allowed", r.Method+" is not allowed on "+r.URL.Path, "see GET /api/apps, POST /api/apps, DELETE /api/apps/{id}"))
}

func statusFor(e *herr.Error) int {
	switch e.Code {
	case "not_found":
		return http.StatusNotFound
	case "layout_conflict", "revert_conflict", "already_reverted", "palette_in_use":
		return http.StatusConflict
	case "app_not_found", "layout_not_found", "layout_item_not_found", "palette_not_found", "icon_not_found", "change_not_found",
		"snapshot_not_found", "subscription_not_found", "not_exposed":
		return http.StatusNotFound
	case "param_not_agent_writable", "forbidden_origin":
		return http.StatusForbidden
	case "unsupported_media_type":
		return http.StatusUnsupportedMediaType
	case "icon_error":
		return http.StatusBadGateway
	case "empty_patch", "theme_out_of_range", "palette_out_of_range", "color_out_of_gamut", "contrast_too_low",
		"palette_builtin", "agent_required":
		return http.StatusBadRequest
	case "method_not_allowed":
		return http.StatusMethodNotAllowed
	case "already_exists", "remote_port_taken", "serve_entry_changed", "serve_conflict", "serve_entry_manual", "serve_proxy_rejected":
		return http.StatusConflict
	case "unauthorized":
		return http.StatusUnauthorized
	case "rate_limited":
		return http.StatusTooManyRequests
	case "delivery_failed":
		return http.StatusBadGateway
	case "no_outlet_configured":
		return http.StatusServiceUnavailable
	case "invalid_argument", "port_not_listening", "port_bound_to_all_interfaces", "no_free_remote_port":
		return http.StatusBadRequest
	case "invalid_url", "invalid_widget", "invalid_integration", "invalid_settings",
		"static_path_invalid", "static_entry_missing", "static_symlink", "embed_self_forbidden",
		"preview_not_embeddable":
		return http.StatusBadRequest
	case "candidate_not_found", "widget_not_found", "iconlib_not_found":
		return http.StatusNotFound
	case "app_kind_mismatch", "widget_size_taken", "not_exposable", "candidate_adopted",
		"app_builtin", "widget_builtin", "static_ports_exhausted", "lan_ports_exhausted", "funnel_port",
		"app_already_exists_for_port", "candidate_exists_for_port",
		"app_already_exists_for_url", "candidate_exists_for_url":
		return http.StatusConflict
	case "static_too_large":
		return http.StatusRequestEntityTooLarge
	case "not_implemented":
		return http.StatusNotImplemented
	case "tailscale_unavailable", "tailscale_denied", "tailscale_not_running", "tailscale_no_https",
		"metrics_unavailable":
		return http.StatusServiceUnavailable
	case "metrics_unsupported":
		return http.StatusNotImplemented
	default:
		if strings.HasPrefix(e.Code, "invalid_") {
			return http.StatusBadRequest
		}
		return http.StatusInternalServerError
	}
}

func (h *handler) writeError(w http.ResponseWriter, err error) {
	he := herr.From(err)
	status := statusFor(he)
	if status >= 500 {
		var cause error = he.Err
		if cause == nil {
			cause = errors.New(he.Message)
		}
		h.log.Error("request failed", "code", he.Code, "err", cause)
	}
	writeJSON(w, status, map[string]any{"error": he})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
