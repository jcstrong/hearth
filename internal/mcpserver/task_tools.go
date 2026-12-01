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
}
