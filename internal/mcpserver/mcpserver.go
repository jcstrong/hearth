// Package mcpserver exposes the service layer to agents over MCP (stdio).
// Tools are thin wrappers: they decode arguments, call the service and encode
// the result. All validation and side effects live in the service layer.
package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/version"
)

// Provider returns the services a tool call needs. It is invoked lazily, on
// the first tool call, so the MCP handshake (initialize, tools/list) never
// waits on opening the database; an error here becomes a normal tool error.
type Provider func(ctx context.Context) (*service.Services, error)

// Static adapts an already-built service set to a Provider.
func Static(svc *service.Services) Provider {
	return func(context.Context) (*service.Services, error) { return svc, nil }
}

// New builds an MCP server with Hearth's tools registered. Calls it receives
// are not ordered; Run adds that for the stdio server.
func New(get Provider) *mcp.Server { return newServer(get, nil) }

// serverInstructions is the initialize-response instructions: what Hearth
// is and the order of work, so an agent that has never seen Hearth starts
// with task_open instead of reading the whole agent-docs.
const serverInstructions = `Hearth is the home screen for the user's machine: the apps on it, and the widgets and previews on their cards.
Before making or changing a widget or preview page, call task_open with the app_id, the task (widget | preview | adapt) and the size (s|m|l|xl): it returns the app's live facts, the data-channel rules and the steps as ready-to-run commands. Follow them.
Start every page from widget_scaffold - it passes every lint check of the size.
Measure rendered cards in real Chrome with widget_shoot before finishing with task_check.
A task is finished only when task_check reports PASS, or only「等待密钥」「等待实测」are left: a key you do not have is the user's to fill in, and so is a measurement when widget_shoot found no Chrome.
Never create a new app just to attach a widget; use widget_set on the existing app_id.
API keys are write-only: pass a key the user already gave you through app_publish, app_add_link or app_set_meta (CLI --integration-key / --integration-key-env), never into a page, a URL or your reply; you can neither read nor clear a saved key.
When publishing or adapting an app, record full metadata (description, workdir, service_unit if any, and api/cli/local integrations) so Hearth keeps a complete app profile.
For personal tools with expiry, renewal, thresholds, or slow async jobs, proactively suggest Hearth notifications once with a concrete default schedule, and record notify_note. Never use browser localStorage for cross-device reminder state or create scheduled jobs on a remote client laptop.
On error, do what fix_hint says; do not retry in a loop.`

// newServer builds the server. A gate makes its calls run one at a time, in
// wire order; the transport has to be wrapped with the same gate.
func newServer(get Provider, gate *callGate) *mcp.Server {
	srv := mcp.NewServer(&mcp.Implementation{Name: "hearth", Version: version.Version},
		&mcp.ServerOptions{Instructions: serverInstructions})
	if gate != nil {
		srv.AddReceivingMiddleware(gate.middleware)
	}

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_list",
		Description: "List the web apps Hearth knows about on this machine, with their local address, LAN access port and tailnet URL. " +
			"Call this before publishing to avoid creating a duplicate.",
	}, listTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_publish",
		Description: "Register a brand-new local web app and give it a LAN access port in one step; with Tailscale set up, a tailnet address as well. " +
			"DO NOT call this to attach a widget to an existing or discovered app (ports/URLs already owned by an app or candidate are rejected): use widget_set directly on the existing app_id instead. " +
			"PRECONDITIONS: the app is already running and bound to 127.0.0.1:<port> (never 0.0.0.0). " +
			"Hearth verifies the port, hands out the access port and manages the tailscale serve entry itself (do NOT run `tailscale serve` yourself), " +
			"and returns lan_url (works from devices on the same network), remote_url (works from the user's phone over Tailscale; absent when Tailscale is not set up) and notify_key (shown once; store it in the app's env). " +
			"If setting preview_url afterwards via app_set_meta, always use local_url (http://127.0.0.1:<port>/), never hardcode lan_url or remote_url; for no_expose=true, use widget_set as_preview=true instead. " +
			"Pass agent, as on every write tool; it is recorded as the app's owner. " +
			"Use dry_run=true to see the plan first. Errors carry a fix_hint saying what to change.",
	}, publishTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_unpublish",
		Description: "Remove an app published through Hearth and the tailscale serve entry Hearth created for it. " +
			"Entries Hearth did not create are never touched. The app then sits under「添加应用 › 已删除」until the user restores it, " +
			"and a discovery candidate of its service stays with it rather than being found again. " +
			"Set keep_serve=true to only delete the record, " +
			"or dry_run=true to report what would be removed without changing anything. Takes agent like every write tool.",
	}, unpublishTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "notify",
		Description: "Send a notification to the user's phone (Web Push and Bark) and bell center through Hearth on behalf of an app (use the id from app_publish or app_list). " +
			"Hearth applies quiet hours (levels above passive are lowered at night), records history (falling back to bell-center only when no push outlet is configured) and makes a tap open the app. " +
			"Pass dedupe_key (optional, e.g. jjz-2026-12-14-d1) to prevent duplicate alerts within dedupe_window (default 86400s), and relative url paths like /?renew=1 for one-tap deep-links. " +
			"For notifications your app sends at runtime, use `hearth notify send --app <id>` on the host or the notify_key with POST /api/notify.",
	}, notifyTool(get))

	registerUITools(srv, get)
	registerV1Tools(srv, get)
	registerTaskTools(srv, get)

	return srv
}

// Run serves over stdio until ctx is cancelled or the client disconnects.
// Calls run one at a time in the order the client wrote them, so a batched
// script sees every earlier write by the time its next call starts.
func Run(ctx context.Context, get Provider) error {
	gate := newCallGate()
	return newServer(get, gate).Run(ctx, gate.transport(&mcp.StdioTransport{}))
}

type empty struct{}

type listOut struct {
	Apps []service.App `json:"apps"`
}

func listTool(get Provider) func(context.Context, *mcp.CallToolRequest, empty) (*mcp.CallToolResult, listOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, _ empty) (*mcp.CallToolResult, listOut, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), listOut{}, nil
		}
		apps, err := svc.Apps.List(ctx)
		if err != nil {
			return toolError(err), listOut{}, nil
		}
		return nil, listOut{Apps: apps}, nil
	}
}

type publishIn struct {
	Name string `json:"name" jsonschema:"display name shown on the home screen"`
	// Port is optional when static_path is set. The service rejects a publish with neither.
	Port        int    `json:"port,omitempty" jsonschema:"local TCP port the app listens on; must be bound to 127.0.0.1 (omit with static_path)"`
	ID          string `json:"id,omitempty" jsonschema:"stable id [a-z0-9-]; derived from name when omitted (required for non-ASCII names if you want a readable id)"`
	Icon        string `json:"icon,omitempty" jsonschema:"emoji or image URL"`
	Description string `json:"description,omitempty" jsonschema:"one-line description"`
	Workdir     string `json:"workdir,omitempty" jsonschema:"directory holding the app's code on this machine, an absolute path (~ expanded); see app_set_meta for what each kind of app fills"`
	// Agent and Owner are two spellings of who creates the app. Agent is
	// checked like on every other write tool; Owner is the older, free-form one.
	Agent      string `json:"agent,omitempty" jsonschema:"your agent name, [a-z0-9._-]{1,32}; recorded as the owner"`
	Owner      string `json:"owner,omitempty" jsonschema:"same as agent, any text; kept for older callers"`
	RemotePort int    `json:"remote_port,omitempty" jsonschema:"force a specific tailnet port; default is the local port, else 8443-8499"`
	NoExpose   bool   `json:"no_expose,omitempty" jsonschema:"register only, do not expose on the tailnet (for interactive preview under HTTPS, pair with widget_set as_preview=true)"`
	// Static hosting and widget/integration declarations. static_path must be
	// absolute; omit port when hosting a static page.
	StaticPath   string          `json:"static_path,omitempty" jsonschema:"absolute path of a page without a server (directory, .html file or .zip) that Hearth hosts itself; replaces port"`
	Entry        string          `json:"entry,omitempty" jsonschema:"static page entry file; default index.html"`
	Widgets      []widgetIn      `json:"widgets,omitempty" jsonschema:"size pages the app serves at /hearth/widget/<name>"`
	Integrations []integrationIn `json:"integrations,omitempty" jsonschema:"data sources & APIs the app reads/depends on (api/cli/local; supports optional write-only key when already known for api)"`
	NotifyNote   string          `json:"notify_note,omitempty" jsonschema:"short human-readable summary of when this app sends notifications (<=120 chars)"`
	ServiceUnit  string          `json:"service_unit,omitempty" jsonschema:"systemd unit name on this host (e.g. video-dl.service)"`
	DryRun       bool            `json:"dry_run,omitempty" jsonschema:"validate and return the plan without changing anything"`
}

// ownerOf settles who creates an app: the agent name, the older free-form
// owner, or nothing. Two different names are a mistake worth stopping for.
func ownerOf(agent, owner string) (string, error) {
	if agent == "" {
		return owner, nil
	}
	if !agentRe.MatchString(agent) {
		return "", errAgentRequired()
	}
	if owner != "" && owner != agent {
		return "", herr.New("invalid_argument", "agent and owner name different creators",
			"pass only one of them; owner is the older spelling of agent")
	}
	return agent, nil
}

func errAgentRequired() error {
	return herr.New("agent_required", "this tool needs the agent argument: your agent name, matching [a-z0-9._-]{1,32}",
		`pass agent, e.g. "openclaw"`)
}

func publishTool(get Provider) func(context.Context, *mcp.CallToolRequest, publishIn) (*mcp.CallToolResult, *service.PublishResult, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in publishIn) (*mcp.CallToolResult, *service.PublishResult, error) {
		owner, err := ownerOf(in.Agent, in.Owner)
		if err != nil {
			return toolError(err), nil, nil
		}
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), nil, nil
		}
		res, err := svc.Apps.Publish(ctx, service.PublishRequest{
			ID: in.ID, Name: in.Name, Port: in.Port, Icon: in.Icon, Description: in.Description,
			Workdir: in.Workdir, Owner: owner, Source: "mcp", RemotePort: in.RemotePort,
			NoExpose: in.NoExpose, DryRun: in.DryRun,
			StaticPath:   in.StaticPath,
			Entry:        in.Entry,
			Widgets:      widgetDecls(in.Widgets),
			Integrations: integrationDecls(in.Integrations),
			NotifyNote:   in.NotifyNote,
			ServiceUnit:  in.ServiceUnit,
		})
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, res, nil
	}
}

type unpublishIn struct {
	ID        string `json:"id" jsonschema:"the app id returned by app_publish or app_list"`
	KeepServe bool   `json:"keep_serve,omitempty" jsonschema:"delete only Hearth's record, leave tailscale serve as is"`
	DryRun    bool   `json:"dry_run,omitempty" jsonschema:"report what would be removed without changing anything"`
	Agent     string `json:"agent,omitempty" jsonschema:"your agent name, [a-z0-9._-]{1,32}; the same argument every write tool takes"`
}

type unpublishOut struct {
	App *service.App `json:"app,omitempty"`
	// Plan is set instead of App for a dry run.
	Plan *service.UnpublishPlan `json:"plan,omitempty"`
}

func unpublishTool(get Provider) func(context.Context, *mcp.CallToolRequest, unpublishIn) (*mcp.CallToolResult, unpublishOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in unpublishIn) (*mcp.CallToolResult, unpublishOut, error) {
		// Accepted for uniformity with the other write tools: a removal
		// leaves no change record to attribute.
		if in.Agent != "" && !agentRe.MatchString(in.Agent) {
			return toolError(errAgentRequired()), unpublishOut{}, nil
		}
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), unpublishOut{}, nil
		}
		if in.DryRun {
			plan, err := svc.Apps.PlanUnpublish(ctx, in.ID, in.KeepServe)
			if err != nil {
				return toolError(err), unpublishOut{}, nil
			}
			return nil, unpublishOut{Plan: plan}, nil
		}
		// V1 (D11): without keep_serve the deletion goes through Delete, so it
		// works for every kind and also clears the candidate link.
		if in.KeepServe {
			app, err := svc.Apps.Unpublish(ctx, in.ID, true)
			if err != nil {
				return toolError(err), unpublishOut{}, nil
			}
			return nil, unpublishOut{App: app}, nil
		}
		app, err := svc.Apps.Delete(ctx, in.ID)
		if err != nil {
			return toolError(err), unpublishOut{}, nil
		}
		return nil, unpublishOut{App: &app}, nil
	}
}

// toolError turns a Hearth error into an MCP tool error whose text is the
// JSON {code,message,fix_hint} object, so agents can parse and self-correct.
func toolError(err error) *mcp.CallToolResult {
	he := herr.From(err)
	b, jerr := json.Marshal(he)
	text := string(b)
	if jerr != nil {
		text = fmt.Sprintf(`{"code":%q,"message":%q}`, he.Code, he.Message)
	}
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: text}},
	}
}

type notifyIn struct {
	AppID        string `json:"app_id" jsonschema:"the id of the app this notification is from"`
	Title        string `json:"title" jsonschema:"short title"`
	Body         string `json:"body,omitempty" jsonschema:"detail text"`
	Level        string `json:"level,omitempty" jsonschema:"passive, active (default), timeSensitive or critical"`
	URL          string `json:"url,omitempty" jsonschema:"link opened on tap (relative path like /?renew=1 preferred); defaults to the app's reachable address"`
	Group        string `json:"group,omitempty" jsonschema:"grouping label; defaults to the app id"`
	DedupeKey    string `json:"dedupe_key,omitempty" jsonschema:"optional idempotency key to prevent duplicate alerts within dedupe_window"`
	DedupeWindow int    `json:"dedupe_window,omitempty" jsonschema:"dedupe window in seconds (default 86400)"`
}

func notifyTool(get Provider) func(context.Context, *mcp.CallToolRequest, notifyIn) (*mcp.CallToolResult, *service.NotifyResult, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in notifyIn) (*mcp.CallToolResult, *service.NotifyResult, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), nil, nil
		}
		res, err := svc.Notify.SendForApp(ctx, in.AppID, service.NotifyRequest{
			Title: in.Title, Body: in.Body, Level: in.Level, URL: in.URL, Group: in.Group,
			DedupeKey: in.DedupeKey, DedupeWindow: in.DedupeWindow, Ingress: "mcp",
		})
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, res, nil
	}
}
