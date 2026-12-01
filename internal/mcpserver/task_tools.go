package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Agent task tools: task_open briefs one widget/preview/adapt task, task_check
// accepts the result, widget_scaffold prints a starting page. All three are
// thin wrappers over the same service methods the CLI calls.

type taskOpenIn struct {
	AppID string `json:"app_id" jsonschema:"the app id from app_list"`
	Task  string `json:"task,omitempty" jsonschema:"widget (a home-screen card, default), preview (an interactive page) or adapt (read-only assessment)"`
	Size  string `json:"size,omitempty" jsonschema:"card size s, m (default), l or xl; a preview page frames by orientation instead"`
}

type taskOpenOut = service.TaskOpenResult

func taskOpenTool(get Provider) func(context.Context, *mcp.CallToolRequest, taskOpenIn) (*mcp.CallToolResult, taskOpenOut, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in taskOpenIn) (*mcp.CallToolResult, taskOpenOut, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), taskOpenOut{}, nil
		}
		res, err := svc.UI.AgentTaskOpen(ctx, in.AppID, in.Task, uikit.Size(in.Size), "mcp")
		if err != nil {
			return toolError(err), taskOpenOut{}, nil
		}
		return nil, res, nil
	}
}

type taskCheckIn struct {
	AppID string `json:"app_id" jsonschema:"the app id the widget is on"`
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
	Size        string `json:"size,omitempty" jsonschema:"card size s, m (default), l or xl"`
	AppID       string `json:"app_id,omitempty" jsonschema:"fill the proxy path for this app (its first registered integration, unless integration names one)"`
	Integration string `json:"integration,omitempty" jsonschema:"which registered integration to fill in"`
}

func widgetScaffoldTool(get Provider) func(context.Context, *mcp.CallToolRequest, widgetScaffoldIn) (*mcp.CallToolResult, string, error) {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in widgetScaffoldIn) (*mcp.CallToolResult, string, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), "", nil
		}
		page, err := svc.UI.AgentScaffold(ctx, uikit.Size(in.Size), in.AppID, in.Integration)
		if err != nil {
			return toolError(err), "", nil
		}
		return nil, page, nil
	}
}

// registerTaskTools adds the agent task tools. Each description tells the
// agent when the tool is the right first call, so an agent that has never
// seen Hearth lands on task_open before it starts building.
func registerTaskTools(srv *mcp.Server, get Provider) {
	mcp.AddTool(srv, &mcp.Tool{
		Name: "task_open",
		Description: "Read-only briefing for one widget task: call this BEFORE making or changing a widget or preview page on any app. " +
			"Pass app_id, task (widget = a home-screen card, preview = an interactive page, adapt = assessment only) and size (s|m|l|xl). " +
			"The answer carries the app's live facts (components, integrations and their key state, preview), the data-channel rules, and the steps of this task as ready-to-run commands — follow them instead of re-deriving them from the docs. " +
			"The task is finished when task_check reports PASS.",
	}, taskOpenTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "task_check",
		Description: "Acceptance gate for one widget: call this after writing it. " +
			"One PASS / FAIL / PENDING line each for the page's lint, the hosted page answering on the loopback, the integration key state and what browsers measured, ending with a summary line. " +
			"The task is done when the summary is PASS, also when only「等待密钥」「等待实测」are left — a key and a browser measurement are the user's to supply, never retry those yourself.",
	}, taskCheckTool(get))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "widget_scaffold",
		Description: "Print a widget page skeleton that passes every lint check of the size: kit variables and classes only, flex layout on the logical canvas, " +
			"data through the read-only proxy, a「待配置」state for a missing key. Pass size (s|m|l|xl) and, when known, app_id and integration to fill the proxy path; " +
			"without them the placeholders <app_id> / <integration> stay in the page with a comment on where to look them up. Edit structure and fields on it, then widget_set.",
	}, widgetScaffoldTool(get))
}
