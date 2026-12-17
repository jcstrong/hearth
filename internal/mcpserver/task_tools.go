package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Agent task tools: task_open briefs one widget/preview/adapt task, task_check
// accepts the result, widget_scaffold prints a starting page. All three are
// thin wrappers over the same service methods the CLI calls.

type taskOpenIn struct {
	Ticket string `json:"ticket,omitempty" jsonschema:"Hearth task ticket (HT1-...); when provided, overrides app_id/task/size"`
	AppID  string `json:"app_id,omitempty" jsonschema:"the app id from app_list (optional when ticket is provided or task=publish)"`
	Task   string `json:"task,omitempty" jsonschema:"widget (a home-screen card, default), preview (an interactive page), adapt (read-only assessment), publish (new app guide) or icon (app icon design)"`
	Size   string `json:"size,omitempty" jsonschema:"card size s, m (default), l or xl; a preview page frames by orientation instead"`
}

type taskOpenOut = service.TaskOpenResult

func taskOpenTool(get Provider) func(context.Context, *mcp.CallToolRequest, taskOpenIn) (*mcp.CallToolResult, taskOpenOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskOpenIn) (*mcp.CallToolResult, taskOpenOut, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), taskOpenOut{}, nil
		}
		if in.Ticket != "" {
			res, err := svc.UI.AgentTaskOpenTicket(ctx, in.Ticket, "mcp")
			if err != nil {
				return toolError(err), taskOpenOut{}, nil
			}
			return nil, res, nil
		}
		if in.AppID == "" && in.Task != service.TaskPublish {
			return toolError(herr.New("invalid_argument", "ticket or app_id is required", "pass ticket (HT1-...), app_id, or task=\"publish\"")), taskOpenOut{}, nil
		}
		res, err := svc.UI.AgentTaskOpen(ctx, in.AppID, in.Task, uikit.Size(in.Size), "mcp")
		if err != nil {
			return toolError(err), taskOpenOut{}, nil
		}
		return nil, res, nil
	}
}

type taskCheckIn struct {
	AppID string `json:"app_id" jsonschema:"the app id or HT1-... ticket the widget is on"`
	Name  string `json:"name" jsonschema:"the widget name"`
}

func taskCheckTool(get Provider) func(context.Context, *mcp.CallToolRequest, taskCheckIn) (*mcp.CallToolResult, service.TaskCheckResult, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskCheckIn) (*mcp.CallToolResult, service.TaskCheckResult, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), service.TaskCheckResult{}, nil
		}
		res, err := svc.UI.AgentTaskCheck(ctx, in.AppID, in.Name)
		if err != nil {
			return toolError(err), service.TaskCheckResult{}, nil
		}
		return nil, res, nil
	}
}

type widgetScaffoldIn struct {
	Task        string `json:"task,omitempty" jsonschema:"target kind: widget (default) or preview"`
	Size        string `json:"size,omitempty" jsonschema:"card size s, m (default), l or xl (for task=widget)"`
	Orientation string `json:"orientation,omitempty" jsonschema:"preview orientation: portrait (default) or landscape (for task=preview)"`
	AppID       string `json:"app_id,omitempty" jsonschema:"fill the proxy path for this app (its first registered integration, unless integration names one)"`
	Integration string `json:"integration,omitempty" jsonschema:"which registered integration to fill in"`
}

func widgetScaffoldTool(get Provider) func(context.Context, *mcp.CallToolRequest, widgetScaffoldIn) (*mcp.CallToolResult, string, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in widgetScaffoldIn) (*mcp.CallToolResult, string, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), "", nil
		}
		task := in.Task
		if task == "" {
			task = service.TaskWidget
		}
		var page string
		switch task {
		case service.TaskWidget:
			page, err = svc.UI.AgentScaffold(ctx, uikit.Size(in.Size), in.AppID, in.Integration)
		case service.TaskPreview:
			page, err = svc.UI.AgentPreviewScaffold(ctx, in.Orientation, in.AppID, in.Integration)
		default:
			err = herr.New("invalid_argument", "unknown scaffold task "+task, "use widget or preview")
		}
		if err != nil {
			return toolError(err), "", nil
		}
		return nil, page, nil
	}
}

type widgetShootIn struct {
	AppID   string   `json:"app_id,omitempty" jsonschema:"app id of the registered widget (or to read preview orientation for draft)"`
	Name    string   `json:"name,omitempty" jsonschema:"registered widget name (omit when passing file or html)"`
	Sizes   []string `json:"sizes,omitempty" jsonschema:"card sizes to render: s, m, l or xl (defaults to all declared sizes for registered widgets, or [m] for drafts)"`
	Modes   []string `json:"modes,omitempty" jsonschema:"theme modes to render: light, dark or both (defaults to light and dark)"`
	File    string   `json:"file,omitempty" jsonschema:"render and lint a local HTML file without registering it"`
	HTML    string   `json:"html,omitempty" jsonschema:"render and lint inline draft HTML without registering it"`
	Preview bool     `json:"preview,omitempty" jsonschema:"with file/html: render as a preview page (420x712 or 1160x720, scrollbars allowed)"`
	OutDir  string   `json:"out_dir,omitempty" jsonschema:"optional directory for screenshots (defaults to <DataDir>/shots)"`
}

func widgetShootTool(get Provider) func(context.Context, *mcp.CallToolRequest, widgetShootIn) (*mcp.CallToolResult, *service.WidgetShootResult, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in widgetShootIn) (*mcp.CallToolResult, *service.WidgetShootResult, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), nil, nil
		}
		res, err := svc.UI.WidgetShoot(ctx, service.WidgetShootOptions{
			AppID:   in.AppID,
			Name:    in.Name,
			Sizes:   in.Sizes,
			Modes:   in.Modes,
			File:    in.File,
			HTML:    in.HTML,
			Preview: in.Preview,
			OutDir:  in.OutDir,
		})
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, res, nil
	}
}

// registerTaskTools adds the agent task tools. Each description tells the
// agent when the tool is the right first call, so an agent that has never
// seen Hearth lands on task_open before it starts building.
func registerTaskTools(srv *mcp.Server, get Provider) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "task_open",
		Description: "Read-only briefing for one Hearth task: call this BEFORE making or changing a widget/preview page, designing an app icon, or publishing a new app. " +
			"Pass ticket (HT1-...) OR app_id + task (widget|preview|adapt|publish|icon) + size (s|m|l|xl). " +
			"The answer carries the app's or host's live facts, the data-channel rules, and the steps of this task as ready-to-run commands — follow them instead of re-deriving them from the docs. " +
			"Widget/preview tasks are finished when task_check reports PASS.",
	}, taskOpenTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "task_check",
		Description: "Acceptance gate for one widget: call this after writing it. " +
			"One PASS / FAIL / PENDING line each for the page's lint, the hosted page answering on the loopback, the integration key state and what browsers measured, ending with a summary line. " +
			"The task is done when the summary is PASS, also when only「等待密钥」「等待实测」are left — a key you do not have is the user's to fill in, and so is a measurement when widget_shoot found no Chrome.",
	}, taskCheckTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "widget_scaffold",
		Description: "Print a layout-free widget or preview starting page that passes every lint check of the size/orientation: read-only proxy plumbing, a「待配置」state for a missing key, and an empty <main> container (no preset layout). " +
			"Pass task (widget|preview), size (s|m|l|xl) or orientation (portrait|landscape), and when known, app_id and integration to fill the proxy path; " +
			"without them the placeholders <app_id> / <integration> stay in the page with a comment on where to look them up. Design the layout inside <main> to fit the app's data, then widget_set.",
	}, widgetScaffoldTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "widget_shoot",
		Description: "Render a registered widget or draft HTML/file in this machine's headless Chrome: measures overflow_x, overflow_y, empty, runs widgetlint, saves PNG screenshots (default <DataDir>/shots), and stores browser reports for registered widgets. " +
			"If no Chrome/Chromium is installed, returns status=\"pending_browser\" without failing.",
	}, widgetShootTool(get))
}
