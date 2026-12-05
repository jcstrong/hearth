package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// The home-screen routes (batch plan §3.4). Writes made through REST are always
// attributed to the user. Error bodies here are flat {code,message,fix_hint}.

func (h *handler) registerUI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/system/info", h.systemInfo)
	mux.HandleFunc("GET /api/agent/connect", h.agentConnect)
	mux.HandleFunc("GET /api/ui/spec", h.uiSpec)
	mux.HandleFunc("GET /api/ui/apps", h.uiApps)
	mux.HandleFunc("GET /api/apps/{id}/context", h.appContext)
	mux.HandleFunc("GET /api/apps/{id}/agent-prompt", h.agentPrompt)
	mux.HandleFunc("PUT /api/apps/{id}/appearance", h.putAppearance)
	mux.HandleFunc("GET /api/apps/{id}/icon", h.appIcon)
	mux.HandleFunc("GET /api/layouts/{layout_id}", h.getLayout)
	mux.HandleFunc("PUT /api/layouts/{layout_id}", h.putLayout)
	mux.HandleFunc("POST /api/layouts/{layout_id}/ops", h.layoutOp)
	mux.HandleFunc("GET /api/theme", h.getTheme)
	mux.HandleFunc("PUT /api/theme", h.putTheme)
	mux.HandleFunc("PUT /api/palettes/{id}", h.putPalette)
	mux.HandleFunc("DELETE /api/palettes/{id}", h.deletePalette)
	mux.HandleFunc("GET /api/changes", h.listChanges)
	mux.HandleFunc("POST /api/changes/{id}/revert", h.revertChange)
	mux.HandleFunc("GET /api/snapshots", h.listSnapshots)
	mux.HandleFunc("GET /api/snapshots/{id}", h.getSnapshot)
	mux.HandleFunc("POST /api/snapshots/{id}/restore", h.restoreSnapshot)
	mux.HandleFunc("GET /api/events", h.events)
}

// writeUIError renders err as a flat {code,message,fix_hint} body.
func (h *handler) writeUIError(w http.ResponseWriter, err error) {
	he := herr.From(err)
	status := statusFor(he)
	if status >= 500 {
		var cause error = he.Err
		if cause == nil {
			cause = errors.New(he.Message)
		}
		h.log.Error("request failed", "code", he.Code, "err", cause)
	}
	writeJSON(w, status, he)
}

// decode reads a JSON body of at most 256KB into v. An empty body is accepted
// when optional is true.
func decode(w http.ResponseWriter, r *http.Request, v any, optional bool) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 256<<10))
	if err != nil {
		return herr.Wrap(err, "invalid_argument", "could not read request body", "send a JSON object under 256KB")
	}
	if len(body) == 0 && optional {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return herr.Wrap(err, "invalid_argument", "request body is not valid JSON", "send a JSON object as described in the API contract")
	}
	return nil
}

func (h *handler) systemInfo(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.SystemInfo(r.Context())
	h.reply(w, out, err)
}

func (h *handler) agentConnect(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.AgentConnect(r.Context())
	h.reply(w, out, err)
}

func (h *handler) uiSpec(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.Spec(r.Context())
	h.reply(w, out, err)
}

func (h *handler) uiApps(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.HomeApps(r.Context())
	if out == nil && err == nil {
		out = []service.HomeApp{}
	}
	h.reply(w, out, err)
}

func (h *handler) appContext(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.AppContext(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	if r.URL.Query().Get("format") == "prompt" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, out.Prompt)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// agentPrompt answers with the text one entry point copies, as plain text
// the same way context?format=prompt is: task defaults to adapt, size only
// matters to the widget task. The client copies it; it never builds one.
func (h *handler) agentPrompt(w http.ResponseWriter, r *http.Request) {
	var size uikit.Size
	if v := r.URL.Query().Get("size"); v != "" {
		size = uikit.Size(v)
	}
	out, err := h.svc.UI.AgentPrompt(r.Context(), r.PathValue("id"), r.URL.Query().Get("task"), size)
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, out)
}

func (h *handler) putAppearance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.AppearancePatch
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.SetAppearance(r.Context(), service.ActorUser, r.PathValue("id"), req.AppearancePatch, req.DryRun)
	h.reply(w, out, err)
}

func (h *handler) getLayout(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.Layout(r.Context(), service.LayoutID(r.PathValue("layout_id")))
	h.reply(w, out, err)
}

func (h *handler) putLayout(w http.ResponseWriter, r *http.Request) {
	var req service.SaveLayoutReq
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.SaveLayout(r.Context(), service.ActorUser, service.LayoutID(r.PathValue("layout_id")), req)
	h.reply(w, out, err)
}

func (h *handler) layoutOp(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.LayoutOp
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.LayoutOp(r.Context(), service.ActorUser, service.LayoutID(r.PathValue("layout_id")), req.LayoutOp, req.DryRun)
	h.reply(w, out, err)
}

func (h *handler) getTheme(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.Theme(r.Context())
	h.reply(w, out, err)
}

func (h *handler) putTheme(w http.ResponseWriter, r *http.Request) {
	var req struct {
		service.ThemePatch
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.SetTheme(r.Context(), service.ActorUser, req.ThemePatch, req.DryRun)
	h.reply(w, out, err)
}

func (h *handler) putPalette(w http.ResponseWriter, r *http.Request) {
	var req struct {
		uikit.Palette
		DryRun bool `json:"dry_run"`
	}
	if err := decode(w, r, &req, false); err != nil {
		h.writeUIError(w, err)
		return
	}
	id := r.PathValue("id")
	if req.ID != "" && req.ID != id {
		h.writeUIError(w, herr.New("invalid_argument", "palette id in the body differs from the one in the path", "omit id from the body or make it equal to "+id))
		return
	}
	req.Palette.ID = id
	req.Palette.Builtin = false
	out, err := h.svc.UI.UpsertPalette(r.Context(), service.ActorUser, req.Palette, req.DryRun)
	h.reply(w, out, err)
}

func (h *handler) deletePalette(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.RemovePalette(r.Context(), service.ActorUser, r.PathValue("id"))
	h.reply(w, out, err)
}

func (h *handler) listChanges(w http.ResponseWriter, r *http.Request) {
	q := service.ChangeQuery{Target: r.URL.Query().Get("target")}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			h.writeUIError(w, herr.New("invalid_limit", "limit is not a number", "pass a limit between 1 and 500"))
			return
		}
		q.Limit = n
	}
	out, err := h.svc.UI.Changes(r.Context(), q)
	if out == nil && err == nil {
		out = []service.Change{}
	}
	h.reply(w, out, err)
}

func (h *handler) revertChange(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Cascade bool `json:"cascade"`
	}
	if err := decode(w, r, &req, true); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.Revert(r.Context(), service.ActorUser, r.PathValue("id"), req.Cascade)
	h.reply(w, out, err)
}

func (h *handler) listSnapshots(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.Snapshots(r.Context())
	if out == nil && err == nil {
		out = []service.Snapshot{}
	}
	h.reply(w, out, err)
}

func (h *handler) getSnapshot(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.UI.Snapshot(r.Context(), r.PathValue("id"))
	h.reply(w, out, err)
}

// The body is optional; the preview the front end shows is what asks the user.
func (h *handler) restoreSnapshot(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if err := decode(w, r, &req, true); err != nil {
		h.writeUIError(w, err)
		return
	}
	out, err := h.svc.UI.RestoreSnapshot(r.Context(), service.ActorUser, r.PathValue("id"))
	h.reply(w, out, err)
}

// reply writes v as JSON, or err as a flat error body.
func (h *handler) reply(w http.ResponseWriter, v any, err error) {
	if err != nil {
		h.writeUIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
