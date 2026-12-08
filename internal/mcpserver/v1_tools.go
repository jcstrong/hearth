package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// V1 MCP tools: link apps, metadata, exposure, discovery,
// diagnostics and settings. New write tools require `agent` (D11: the M1–M3
// tools keep their signatures; app_publish only gained optional parameters).
// The one signature that did break is app_set_meta: it no longer registers
// widgets, widget_set and widget_remove do. Its schema has no widgets
// property, and the SDK refuses an argument the schema does not have, so a
// client following older instructions gets an error rather than a write that
// registered nothing.

// writeV1 wraps a V1 write handler: it validates `agent` the same way
// uiWrite does, but hands the handler the whole service set (several V1
// tools live outside UIService).
func writeV1[In any](get Provider, agent func(In) string, fn func(ctx context.Context, svc *service.Services, a service.Actor, in In) (any, error)) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		name := agent(in)
		if !agentRe.MatchString(name) {
			return toolError(herr.New("agent_required", "this tool needs the agent argument: your agent name, matching [a-z0-9._-]{1,32}",
				`pass agent, e.g. "openclaw"`)), nil, nil
		}
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), nil, nil
		}
		out, err := fn(ctx, svc, service.AgentActor(name), in)
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, out, nil
	}
}

// readV1 wraps a read-only V1 handler with the full service set.
func readV1[In any](get Provider, fn func(ctx context.Context, svc *service.Services, in In) (any, error)) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), nil, nil
		}
		out, err := fn(ctx, svc, in)
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, out, nil
	}
}

// homeApp answers with the HomeApp shape the V1 writes share with REST.
func homeApp(ctx context.Context, svc *service.Services, id string) (any, error) {
	return svc.UI.HomeApp(ctx, id)
}

func registerV1Tools(srv *mcp.Server, get Provider) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_add_link",
		Description: "Add a brand-new link app (any http(s) address) to Hearth; it appears on the home screen as an icon. " +
			"Supply at least one of url, local_url or remote_url; optionally configure service_unit, preview_url, preview_orientation and integrations (api/cli/local data sources, with write-only API key if already known for api). " +
			"DO NOT call this to attach a widget to an existing or discovered app (duplicate URLs/ports are rejected): use widget_set on the existing app_id instead. Applies immediately.",
	}, writeV1(get, func(in addLinkIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in addLinkIn) (any, error) {
			req := service.NewLinkApp{
				Name:               in.Name,
				URL:                in.URL,
				LocalURL:           in.LocalURL,
				RemoteURL:          in.RemoteURL,
				Description:        in.Description,
				Icon:               in.Icon,
				PreviewURL:         in.PreviewURL,
				PreviewOrientation: in.PreviewOrientation,
				ServiceUnit:        in.ServiceUnit,
			}
			if in.Integrations != nil {
				req.Integrations = integrationDecls(*in.Integrations)
			}
			app, err := svc.Apps.AddLinkAskedFrom(ctx, a, req, in.PreviewFrom)
			if err != nil {
				return nil, err
			}
			return homeApp(ctx, svc, app.ID)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_set_meta",
		Description: "Change an app's name, description, url (links only), local_url / remote_url (links or discovered apps), workdir, service_unit, icon, the data sources & APIs it integrates (api/cli/local; including write-only API key when already known for api; never clearing existing saved keys) and its interactive preview (preview_url, preview_orientation). " +
			"workdir is where what the app is made of lives on this machine, as an absolute path (~ allowed); \"\" clears it. " +
			"By kind: service — the app's code directory; static — the directory the page's source was published from, not Hearth's copy; " +
			"link and discovered — the directory the service runs from on this machine (a process's working directory, a container's compose project directory, never a path inside the container), " +
			"and none for a service on another machine or a public site; official apps have none and are refused. " +
			"A directory that is not on this machine's disk is stored with a warning. " +
			"It does not register widgets any more: a call with a widgets argument fails. " +
			"Register or update a widget with widget_set, take one away with widget_remove. Recorded; revert with change_revert.",
	}, writeV1(get, func(in setMetaIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in setMetaIn) (any, error) {
			p := service.AppMetaPatch{Name: in.Name, Description: in.Description, URL: in.URL, LocalURL: in.LocalURL, RemoteURL: in.RemoteURL, Workdir: in.Workdir,
				PreviewURL: in.PreviewURL, PreviewOrientation: in.PreviewOrientation, NotifyNote: in.NotifyNote, ServiceUnit: in.ServiceUnit}
			if in.Icon != nil {
				p.Icon = &service.IconPatch{Src: in.Icon.Src, Dark: in.Icon.Dark, Mono: in.Icon.Mono, Glyph: in.Icon.Glyph}
			}
			if in.Integrations != nil {
				xs := integrationDecls(*in.Integrations)
				p.Integrations = &xs
			}
			return svc.UI.SetMetaAskedFrom(ctx, a, in.AppID, p, in.DryRun, in.PreviewFrom)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_preview_check",
		Description: "Check whether the page the interactive preview of an app loads can be embedded in the home screen, as Hearth checks a page region: the server asks the page for its response headers and reads nothing else. " +
			"With no preview address (app_context preview.source \"default\") the page looked at is the app's own, which is what decides between pointing the preview at it (app_set_meta preview_url) and hosting a preview page (widget_set as_preview). " +
			"A page Hearth hosts needs no request. The answer is a hint seen from the machine Hearth runs on, not a verdict for the browser: unreachable means the page was not reached, which says nothing; " +
			"pass from (the origins the home screen is opened at) for a page whose frame-ancestors names hosts, since without it only a page that admits every host is known to admit one. Read-only.",
	}, readV1(get, func(ctx context.Context, svc *service.Services, in previewCheckIn) (any, error) {
		return svc.UI.PreviewCheck(ctx, in.AppID, in.From)
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "widget_set",
		Description: "Attach or update a widget directly on ANY existing app (including link and discovered third-party services) in one call — never create a fake app to host a widget. " +
			"Choose source: \"embed\" (a region of an existing web page: you register the address and the sizes, the user frames the region in Hearth and widget_clear_crop takes a framed one away; a size shows its region on the card once framed), " +
			"\"template\" (a metric/list/status card Hearth renders from a JSON API), or \"page\" (Hearth-hosted html/static_path or self-hosted /hearth/widget/<name>). " +
			"A call replaces the whole declaration: pass everything it should keep. For an embed widget that is embed.url: another address drops the regions the user framed, and so does leaving it out unless the app's own address is the same; a warning says so. " +
			"A Hearth-hosted page (html or static_path) is checked when it is installed, on dry_run too: hardcoded colours, sizes past the logical canvas, scrollbars, external fonts and files, endless animations. " +
			"Each finding comes back as one line in warnings (\"lint <code> @ <file>:<line>：<message>。怎么改：<fix_hint>\") and never blocks the write; fix them and register the page again. " +
			"Optionally pass place_size (s|m|l|xl) to place/resize the app on the home screen in the same step. " +
			"For page/template widgets, finish with task_check (hearth task check): it asks the hosted page for you, so you never curl the preview_url to verify it." + writeNote,
	}, writeV1(get, func(in widgetSetIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in widgetSetIn) (any, error) {
			sizes := make([]uikit.Size, 0, len(in.Sizes))
			for _, s := range in.Sizes {
				sizes = append(sizes, uikit.Size(s))
			}
			req := service.WidgetUpsertRequest{
				Name:        in.Name,
				Source:      in.Source,
				Sizes:       sizes,
				Refresh:     in.Refresh,
				Hosting:     in.Hosting,
				HTML:        in.HTML,
				StaticPath:  in.StaticPath,
				Entry:       in.Entry,
				PlaceSize:   uikit.Size(in.PlaceSize),
				PlaceLayout: service.LayoutID(in.PlaceLayout),
				AsPreview:   in.AsPreview,
			}
			if in.URL != "" || in.RemoteURL != "" || in.PreviewOnly {
				req.Embed = &service.WidgetEmbed{
					URL:         in.URL,
					RemoteURL:   in.RemoteURL,
					PreviewOnly: in.PreviewOnly,
				}
			}
			if in.TemplateKind != "" || in.DataURL != "" {
				req.Template = &service.WidgetTemplate{
					Kind:    in.TemplateKind,
					DataURL: in.DataURL,
				}
			}
			return svc.UI.UpsertWidget(ctx, a, in.AppID, req, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "widget_remove",
		Description: "Remove a named widget declaration from an existing app." + writeNote,
	}, writeV1(get, func(in widgetRemoveIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in widgetRemoveIn) (any, error) {
			return svc.UI.RemoveWidget(ctx, a, in.AppID, in.Name, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "widget_clear_crop",
		Description: "Clear the region a user framed for one size of an embed widget, for instance when it shows the wrong part of the page; the size shows no region until the user frames one again in Hearth. " +
			"An agent cannot frame or set a region, only clear one. Recorded; revert with change_revert." + writeNote,
	}, writeV1(get, func(in widgetClearCropIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in widgetClearCropIn) (any, error) {
			return svc.UI.SetWidgetCrop(ctx, a, in.AppID, in.Name, service.WidgetCropRequest{Size: uikit.Size(in.Size)}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "app_expose",
		Description: "Expose an app on the user's tailnet through tailscale serve (the entry is created and owned by Hearth); also puts back an entry that was removed by hand, on the port it had.",
	}, writeV1(get, func(in exposeIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in exposeIn) (any, error) {
			app, err := svc.Apps.Expose(ctx, in.AppID)
			if err != nil {
				return nil, err
			}
			return homeApp(ctx, svc, app.ID)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_notify_key",
		Description: "Issue a notify key for an existing app that does not have one yet (such as adopted or link apps), or rotate an existing key when rotate=true. " +
			"The key is returned once and the old key stops working immediately on rotation.",
	}, writeV1(get, func(in notifyKeyIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in notifyKeyIn) (any, error) {
			key, err := svc.Apps.EnsureNotifyKey(ctx, in.AppID, in.Rotate)
			if err != nil {
				return nil, err
			}
			return map[string]string{
				"app_id":     in.AppID,
				"notify_key": key,
				"endpoint":   svc.UI.LoopbackBase(ctx) + "/api/notify",
			}, nil
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "candidates_list",
		Description: "List services Hearth discovered on this machine (ports and Docker) that can be added as apps. Read-only.",
	}, readV1(get, func(ctx context.Context, svc *service.Services, _ empty) (any, error) {
		cs, err := svc.Discovery.Candidates(ctx)
		if err != nil {
			return nil, err
		}
		return struct {
			Candidates []service.Candidate `json:"candidates"`
		}{cs}, nil
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "discover_scan",
		Description: "Scan this machine for web services now and return the candidates. Read-only.",
	}, readV1(get, func(ctx context.Context, svc *service.Services, _ empty) (any, error) {
		return svc.Discovery.Scan(ctx)
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "candidate_adopt",
		Description: "Add a discovered candidate as a link app. Applies immediately.",
	}, writeV1(get, func(in adoptIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in adoptIn) (any, error) {
			app, err := svc.Discovery.Adopt(ctx, a, in.CandidateID)
			if err != nil {
				return nil, err
			}
			return homeApp(ctx, svc, app.ID)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "doctor",
		Description: "Check notification outlets, Tailscale, Docker, port scanning, static hosting, app health, the systemd service and linger; every problem carries a fix_hint. Tailscale is only listed: off there means not set up or no permission to change it, which breaks nothing on the LAN.",
	}, readV1(get, func(ctx context.Context, svc *service.Services, _ empty) (any, error) {
		return svc.Diag.Run(ctx)
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "settings_get",
		Description: "Read the home screen's settings: the display name shown in the top bar, the favicon and the address it is served at, the hostname and the settings version. Read-only.",
	}, readV1(get, func(ctx context.Context, svc *service.Services, _ empty) (any, error) {
		return svc.UI.Settings(ctx)
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "settings_set",
		Description: "Change the home screen's display name (shown in the top bar) and favicon (an icon reference: URL, data:image/, emoji or lib:<slug>; an empty favicon puts the Hearth logo back)." + writeNote,
	}, writeV1(get, func(in settingsSetIn) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in settingsSetIn) (any, error) {
			return svc.UI.SetSettings(ctx, a, service.SettingsPatch{DisplayName: in.DisplayName, Favicon: in.Favicon}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_api_get",
		Description: "Send a read-only GET request through Hearth's integration proxy for an app, using any API secret held in Hearth on the server side so you can inspect response schemas without ever seeing the secret. " +
			"For widgets or hosted preview HTML running in Hearth, fetch GET /api/apps/<app_id>/integrations/<name>/proxy/<path> directly without embedding credentials.",
	}, readV1(get, func(ctx context.Context, svc *service.Services, in appAPIGetIn) (any, error) {
		q := url.Values{}
		for k, v := range in.Query {
			q.Set(k, v)
		}
		hdr := http.Header{}
		if in.Accept != "" {
			hdr.Set("Accept", in.Accept)
		} else {
			hdr.Set("Accept", "application/json, text/plain;q=0.8, */*;q=0.5")
		}
		resp, err := svc.UI.ProxyIntegration(ctx, in.AppID, in.Name, strings.TrimPrefix(in.Path, "/"), http.MethodGet, q, hdr)
		if err != nil {
			return nil, err
		}
		const maxInspectBytes = 64 << 10
		out := struct {
			Status      int    `json:"status"`
			ContentType string `json:"content_type"`
			Body        string `json:"body"`
			Truncated   bool   `json:"truncated,omitempty"`
		}{
			Status:      resp.Status,
			ContentType: resp.ContentType,
		}
		ct := strings.ToLower(resp.ContentType)
		isText := strings.Contains(ct, "json") || strings.HasPrefix(ct, "text/") || strings.Contains(ct, "xml") || strings.Contains(ct, "javascript")
		if !isText && !utf8.Valid(resp.Body) {
			out.Body = fmt.Sprintf("[binary %d bytes]", len(resp.Body))
			return out, nil
		}
		b := resp.Body
		if len(b) > maxInspectBytes {
			b = b[:maxInspectBytes]
			for len(b) > 0 && !utf8.Valid(b) {
				b = b[:len(b)-1]
			}
			out.Truncated = true
		}
		out.Body = string(b)
		return out, nil
	}))

	// layout_place supports placing/moving an app in a layout and adding new instances (new_instance=true).
	mcp.AddTool(srv, &mcp.Tool{
		Name: "layout_place",
		Description: "Put an app in a layout, or move it if it is already there; optionally set its size. new_instance=true adds another copy instead of moving the first one. " +
			"Position, first given wins: index (0-based in the list without this app), before / after (an app id or item key), at ([x,y] grid cell), else the end. " +
			"Sizes other than icon show the app's size page when it declares one." + writeNote,
	}, writeV1(get, func(in placeV1In) string { return in.Agent },
		func(ctx context.Context, svc *service.Services, a service.Actor, in placeV1In) (any, error) {
			op := service.LayoutOp{Op: "place", AppID: in.AppID, Size: uikit.Size(in.Size), Index: in.Index,
				Before: in.Before, After: in.After, NewInstance: in.NewInstance}
			if len(in.At) == 2 {
				op.At = &[2]int{in.At[0], in.At[1]}
			} else if len(in.At) != 0 {
				return nil, herr.New("invalid_position", "at must be [x, y]", "pass two integers, e.g. [4, 2]")
			}
			return svc.UI.LayoutOp(ctx, a, layoutID(in.LayoutID), op, in.DryRun)
		}))
}

// ---- input shapes ----

type widgetIn struct {
	Name    string   `json:"name" jsonschema:"page name matching [a-z0-9][a-z0-9-]{0,31}"`
	Sizes   []string `json:"sizes" jsonschema:"one or more of s, m, l, xl; each size may only be declared once per app"`
	Refresh int      `json:"refresh,omitempty" jsonschema:"reload interval in seconds; 0 never reloads, else 60–86400"`
}

type integrationIn struct {
	Kind     string `json:"kind,omitempty" jsonschema:"data source kind: api (default, HTTP API), cli (host CLI/script), or local (local file/socket/timer)"`
	Name     string `json:"name" jsonschema:"what the app reads, e.g. 高德地图 API or yt-dlp"`
	URL      string `json:"url,omitempty" jsonschema:"HTTP API base URL (kind=api only; no keys or tokens in the URL)"`
	Target   string `json:"target,omitempty" jsonschema:"command/script or local path (kind=cli or local only)"`
	Note     string `json:"note,omitempty" jsonschema:"what it is used for"`
	AuthKind string `json:"auth_kind,omitempty" jsonschema:"optional auth mode (kind=api only): none, bearer, header or query"`
	AuthName string `json:"auth_name,omitempty" jsonschema:"header or query parameter name when auth_kind is header or query"`
	Key      string `json:"key,omitempty" jsonschema:"optional write-only API secret when already known (kind=api only); stored server-side only (masked as key_hint), never readable in plaintext and cannot be cleared by agents"`
}

type appAPIGetIn struct {
	AppID  string            `json:"app_id" jsonschema:"the app id"`
	Name   string            `json:"name" jsonschema:"registered integration name"`
	Path   string            `json:"path,omitempty" jsonschema:"relative path appended to the integration base URL"`
	Query  map[string]string `json:"query,omitempty" jsonschema:"optional query parameters"`
	Accept string            `json:"accept,omitempty" jsonschema:"optional Accept header, defaults to application/json"`
}

// widgetDecls converts the tool input into the service declarations.
func widgetDecls(ws []widgetIn) []service.WidgetDecl {
	if ws == nil {
		return nil
	}
	out := make([]service.WidgetDecl, 0, len(ws))
	for _, w := range ws {
		d := service.WidgetDecl{Name: w.Name, Refresh: w.Refresh, Sizes: []uikit.Size{}}
		for _, s := range w.Sizes {
			d.Sizes = append(d.Sizes, uikit.Size(s))
		}
		out = append(out, d)
	}
	return out
}

// integrationDecls converts the tool input into the service declarations.
func integrationDecls(xs []integrationIn) []service.Integration {
	if xs == nil {
		return nil
	}
	out := make([]service.Integration, 0, len(xs))
	for _, x := range xs {
		out = append(out, service.Integration{Kind: x.Kind, Name: x.Name, URL: x.URL, Target: x.Target, Note: x.Note, AuthKind: x.AuthKind, AuthName: x.AuthName, Key: x.Key})
	}
	return out
}

type addLinkIn struct {
	Agent              string           `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	Name               string           `json:"name" jsonschema:"display name, 1–40 characters"`
	URL                string           `json:"url,omitempty" jsonschema:"primary http(s) address, no user:password (optional if local_url or remote_url is set)"`
	LocalURL           string           `json:"local_url,omitempty" jsonschema:"LAN http(s) address, no user:password"`
	RemoteURL          string           `json:"remote_url,omitempty" jsonschema:"remote http(s) address, no user:password"`
	Icon               string           `json:"icon,omitempty" jsonschema:"icon reference: URL, data:image/, emoji or lib:<slug>"`
	Description        string           `json:"description,omitempty" jsonschema:"one-line description"`
	PreviewURL         string           `json:"preview_url,omitempty" jsonschema:"page the interactive preview loads: a full http(s) address (for Hearth-managed local services/static apps use local_url http://127.0.0.1:<port>/, never hardcode lan_url or remote_url); a page seen refusing to be framed is rejected (preview_not_embeddable)"`
	PreviewOrientation string           `json:"preview_orientation,omitempty" jsonschema:"how the preview frames its page: auto (default), portrait or landscape"`
	PreviewFrom        []string         `json:"preview_from,omitempty" jsonschema:"with preview_url: origins the home screen is opened at, e.g. http://192.168.1.20:7700"`
	ServiceUnit        string           `json:"service_unit,omitempty" jsonschema:"optional systemd unit name on this host (e.g. video-dl.service)"`
	Integrations       *[]integrationIn `json:"integrations,omitempty" jsonschema:"optional data sources & integrated APIs (api/cli/local; including write-only key if already known)"`
}

type setMetaIn struct {
	Agent              string           `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID              string           `json:"app_id" jsonschema:"the app id"`
	Name               *string          `json:"name,omitempty" jsonschema:"display name, 1–40 characters"`
	Description        *string          `json:"description,omitempty" jsonschema:"one-line description"`
	URL                *string          `json:"url,omitempty" jsonschema:"open address; links only"`
	LocalURL           *string          `json:"local_url,omitempty" jsonschema:"LAN address; links or discovered apps"`
	RemoteURL          *string          `json:"remote_url,omitempty" jsonschema:"remote address; links or discovered apps"`
	Workdir            *string          `json:"workdir,omitempty" jsonschema:"code directory on this machine, an absolute path (~ expanded): service — the app's code; static — where the page's source is; link — where a service of this machine runs from; \"\" clears; none for official apps or services on other machines"`
	Icon               *iconIn          `json:"icon,omitempty"`
	Integrations       *[]integrationIn `json:"integrations,omitempty" jsonschema:"replace all integration declarations"`
	PreviewURL         *string          `json:"preview_url,omitempty" jsonschema:"page the interactive preview loads: a full http(s) address (for Hearth-managed local services/static apps always use local_url http://127.0.0.1:<port>/ — Hearth rewrites it dynamically for LAN HTTP and Tailscale HTTPS; never hardcode lan_url or remote_url), a Hearth-hosted page /w/<app_id>/<widget> (widget_set as_preview, recommended for --no-expose), or \"\" for the default preview. A page seen refusing to be framed is not kept: preview_not_embeddable, look first with app_preview_check"`
	PreviewOrientation *string          `json:"preview_orientation,omitempty" jsonschema:"how the preview frames its page: auto (default), portrait or landscape"`
	PreviewFrom        []string         `json:"preview_from,omitempty" jsonschema:"with preview_url: origins the home screen is opened at, e.g. http://192.168.1.20:7700, for a page whose frame-ancestors names hosts (as app_preview_check takes from)"`
	NotifyNote         *string          `json:"notify_note,omitempty" jsonschema:"human-readable summary of when this app sends notifications (<=120 chars; empty clears)"`
	ServiceUnit        *string          `json:"service_unit,omitempty" jsonschema:"systemd unit name on this host (e.g. video-dl.service); empty clears"`
	DryRun             bool             `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

// previewCheckIn is the input of app_preview_check.
type previewCheckIn struct {
	AppID string   `json:"app_id" jsonschema:"the app id"`
	From  []string `json:"from,omitempty" jsonschema:"optional: origins the home screen is opened at, e.g. http://192.168.1.20:7700, for a page whose frame-ancestors names hosts"`
}

type exposeIn struct {
	Agent string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID string `json:"app_id" jsonschema:"the app id"`
}

type notifyKeyIn struct {
	Agent  string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID  string `json:"app_id" jsonschema:"the app id"`
	Rotate bool   `json:"rotate,omitempty" jsonschema:"true to regenerate a new key when the app already has one (invalidates the old key immediately)"`
}

type adoptIn struct {
	Agent       string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	CandidateID string `json:"candidate_id" jsonschema:"the candidate id from candidates_list"`
}

type settingsSetIn struct {
	Agent       string  `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	DisplayName *string `json:"display_name,omitempty" jsonschema:"home screen name shown in the top bar, at most 40 characters"`
	Favicon     *string `json:"favicon,omitempty" jsonschema:"icon reference: URL, data:image/, emoji or lib:<slug>; empty resets to the Hearth logo"`
	DryRun      bool    `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type widgetSetIn struct {
	Agent  string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID  string `json:"app_id" jsonschema:"existing app id to attach this widget to"`
	Name   string `json:"name" jsonschema:"widget name matching [a-z0-9][a-z0-9-]{0,31}"`
	Source string `json:"source" jsonschema:"embed (existing web page), template (metric|list|status) or page (HTML)"`
	// Sizes is optional for a page hosted for the preview alone (as_preview):
	// without omitempty the schema makes it required, and the SDK then refuses
	// the call the description allows.
	Sizes        []string `json:"sizes,omitempty" jsonschema:"one or more of s, m, l, xl; each size may only be covered by one widget per app. Leave it out for a preview-only page (as_preview)"`
	Refresh      int      `json:"refresh,omitempty" jsonschema:"refresh interval in seconds; 0 never auto-reloads, else 60–86400 (daily=86400)"`
	URL          string   `json:"url,omitempty" jsonschema:"for source=embed: full http(s) URL of the page to embed (defaults to the app's open URL)"`
	RemoteURL    string   `json:"remote_url,omitempty" jsonschema:"for source=embed: optional HTTPS remote URL preferred when Hearth is opened over HTTPS"`
	PreviewOnly  bool     `json:"preview_only,omitempty" jsonschema:"for source=embed: true to show only in preview modal, not on home tiles"`
	TemplateKind string   `json:"template_kind,omitempty" jsonschema:"for source=template: metric, list or status"`
	DataURL      string   `json:"data_url,omitempty" jsonschema:"for source=template: optional local/LAN unauthenticated read-only JSON API URL"`
	Hosting      string   `json:"hosting,omitempty" jsonschema:"for source=page: hearth (Hearth-hosted, works on any app) or app (/hearth/widget/<name>)"`
	HTML         string   `json:"html,omitempty" jsonschema:"for source=page: inline self-contained HTML hosted by Hearth (<=256KiB)"`
	StaticPath   string   `json:"static_path,omitempty" jsonschema:"for source=page: absolute path to .html file, directory or .zip hosted by Hearth"`
	Entry        string   `json:"entry,omitempty" jsonschema:"for source=page with static_path: entry HTML file, default index.html"`
	PlaceSize    string   `json:"place_size,omitempty" jsonschema:"optional: immediately place/resize the app on the home screen (icon|s|m|l|xl) in the same call"`
	PlaceLayout  string   `json:"place_layout,omitempty" jsonschema:"optional layout for place_size; defaults to the active desktop layout"`
	AsPreview    bool     `json:"as_preview,omitempty" jsonschema:"optional: for source=page with hosting=hearth, point app.preview_url at /w/<app_id>/<name>; sizes may be omitted for a preview-only page"`
	DryRun       bool     `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type widgetRemoveIn struct {
	Agent  string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID  string `json:"app_id" jsonschema:"the app id"`
	Name   string `json:"name" jsonschema:"the widget name to remove"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type widgetClearCropIn struct {
	Agent  string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID  string `json:"app_id" jsonschema:"the app id"`
	Name   string `json:"name" jsonschema:"the embed widget whose region to clear"`
	Size   string `json:"size" jsonschema:"the size whose region to clear: s, m, l or xl, one the widget covers"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

// placeV1In is placeIn plus new_instance.
type placeV1In struct {
	Agent       string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID       string `json:"app_id" jsonschema:"the app id"`
	LayoutID    string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
	Size        string `json:"size,omitempty" jsonschema:"icon, s, m, l or xl"`
	NewInstance bool   `json:"new_instance,omitempty" jsonschema:"add another instance of the app instead of moving the first one"`
	Index       *int   `json:"index,omitempty" jsonschema:"0-based position in the list without this app"`
	Before      string `json:"before,omitempty" jsonschema:"place before this app id or item key"`
	After       string `json:"after,omitempty" jsonschema:"place after this app id or item key"`
	At          []int  `json:"at,omitempty" jsonschema:"[x, y] grid cell to drop onto"`
	DryRun      bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}
