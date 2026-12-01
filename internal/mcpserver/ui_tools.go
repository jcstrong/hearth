package mcpserver

import (
	"context"
	"regexp"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Home-screen MCP tools. Write tools take an `agent`
// argument, checked here (not by the JSON schema) so that a missing one yields
// the usual {code,message,fix_hint} error.

const writeNote = " Takes effect immediately and is recorded as a change: tell the user the returned change_id so they can undo it. " +
	"Check parameter ranges with ui_spec first; on error follow fix_hint instead of retrying blindly. Supports dry_run."

var agentRe = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)

// uiRead wraps a read-only handler. The result is returned as unstructured-schema
// JSON (Out is any), so tool schemas stay small and cannot fail to infer.
func uiRead[In any](get Provider, fn func(ctx context.Context, ui *service.UIService, in In) (any, error)) mcp.ToolHandlerFor[In, any] {
	return func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		svc, err := get(ctx)
		if err != nil {
			return toolError(err), nil, nil
		}
		out, err := fn(ctx, svc.UI, in)
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, out, nil
	}
}

// uiWrite wraps a write handler: it validates `agent` and derives the actor.
func uiWrite[In any](get Provider, agent func(In) string, fn func(ctx context.Context, ui *service.UIService, a service.Actor, in In) (any, error)) mcp.ToolHandlerFor[In, any] {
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
		out, err := fn(ctx, svc.UI, service.AgentActor(name), in)
		if err != nil {
			return toolError(err), nil, nil
		}
		return nil, out, nil
	}
}

func registerUITools(srv *mcp.Server, get Provider) {
	// ---- read ----
	mcp.AddTool(srv, &mcp.Tool{
		Name: "ui_spec",
		Description: "Describe what the Hearth home screen accepts: block sizes, grids, theme parameter ranges, which parameters agents may change, " +
			"all palettes and limits. Call this before changing the theme or layout.",
	}, uiRead(get, func(ctx context.Context, ui *service.UIService, _ empty) (any, error) { return ui.Spec(ctx) }))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "app_context",
		Description: "Everything about one app on the home screen: its info, its widget declarations (app.widgets, the region framed for each size included), where it sits in each layout, " +
			"its interactive preview (preview: which page it loads — default, an external address or a Hearth-hosted page — what the space bar shows, and its orientation), " +
			"what browsers measured of its widget pages (widget_reports), and a ready-made prompt text. Contains no secrets.",
	}, uiRead(get, func(ctx context.Context, ui *service.UIService, in appIDIn) (any, error) {
		return ui.AppContext(ctx, in.AppID)
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "layout_get",
		Description: "Read a layout: the ordered items, hidden apps and the derived placements (x, y, w, h). Default layout is desktop-horizontal.",
	}, uiRead(get, func(ctx context.Context, ui *service.UIService, in layoutGetIn) (any, error) {
		return ui.Layout(ctx, layoutID(in.LayoutID))
	}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "theme_get",
		Description: "Read the current theme: parameters, generated light, dark and night tokens, and the palette list.",
	}, uiRead(get, func(ctx context.Context, ui *service.UIService, _ empty) (any, error) { return ui.Theme(ctx) }))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "change_list",
		Description: "List recent home screen changes (layout, theme, palette, appearance), newest first. Optional target: layout:<id>, theme, palette:<id>, app:<id>.",
	}, uiRead(get, func(ctx context.Context, ui *service.UIService, in changeListIn) (any, error) {
		list, err := ui.Changes(ctx, service.ChangeQuery{Limit: in.Limit, Target: in.Target})
		if err != nil {
			return nil, err
		}
		return struct {
			Changes []service.Change `json:"changes"`
		}{list}, nil
	}))

	// ---- write ----
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "app_set_appearance",
		Description: "Change an app's display name or icon on the home screen. Icons are stored, not fetched: an http(s) URL, a data:image/ URI up to 64KB, or one emoji (src only)." + writeNote,
	}, uiWrite(get, func(in appearanceIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in appearanceIn) (any, error) {
			patch := service.AppearancePatch{Name: in.Name}
			if in.Icon != nil {
				patch.Icon = &service.IconPatch{Src: in.Icon.Src, Dark: in.Icon.Dark, Mono: in.Icon.Mono, Glyph: in.Icon.Glyph}
			}
			return ui.SetAppearance(ctx, a, in.AppID, patch, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "layout_place",
		Description: "Put an app in a layout, or move it if it is already there; optionally set its size. Position, first given wins: index (0-based in the list without this app), before / after (an app id or item key), at ([x,y] grid cell), else the end. " +
			"Sizes other than icon show as an enlarged icon for now (no widgets yet)." + writeNote,
	}, uiWrite(get, func(in placeIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in placeIn) (any, error) {
			op := service.LayoutOp{Op: "place", AppID: in.AppID, Size: uikit.Size(in.Size), Index: in.Index, Before: in.Before, After: in.After}
			if len(in.At) == 2 {
				op.At = &[2]int{in.At[0], in.At[1]}
			} else if len(in.At) != 0 {
				return nil, herr.New("invalid_position", "at must be [x, y]", "pass two integers, e.g. [4, 2]")
			}
			return ui.LayoutOp(ctx, a, layoutID(in.LayoutID), op, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "layout_remove",
		Description: "Remove an app from a layout: it moves to hidden and can be restored; a spacer is deleted. Give app_id, or key for a spacer (spacer:<id>)." + writeNote,
	}, uiWrite(get, func(in removeIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in removeIn) (any, error) {
			return ui.LayoutOp(ctx, a, layoutID(in.LayoutID), service.LayoutOp{Op: "remove", AppID: in.AppID, Key: in.Key}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "layout_restore",
		Description: "Bring a hidden app back into a layout (as an icon), optionally at index." + writeNote,
	}, uiWrite(get, func(in restoreIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in restoreIn) (any, error) {
			return ui.LayoutOp(ctx, a, layoutID(in.LayoutID), service.LayoutOp{Op: "restore", AppID: in.AppID, Index: in.Index}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "layout_add_spacer",
		Description: "Insert an empty block (size icon or s) to leave a deliberate gap, at index or at the end." + writeNote,
	}, uiWrite(get, func(in spacerIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in spacerIn) (any, error) {
			return ui.LayoutOp(ctx, a, layoutID(in.LayoutID), service.LayoutOp{Op: "add_spacer", Size: uikit.Size(in.Size), Index: in.Index}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "layout_arrange",
		Description: "Reorder a layout: widgets_first moves larger blocks to the front; by_name also sorts the icons by name." + writeNote,
	}, uiWrite(get, func(in arrangeIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in arrangeIn) (any, error) {
			return ui.LayoutOp(ctx, a, layoutID(in.LayoutID), service.LayoutOp{Op: "arrange", Mode: in.Mode}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "layout_copy",
		Description: "Copy the order of layout `from` onto layout `to` (xl becomes l when copying to a phone layout)." + writeNote,
	}, uiWrite(get, func(in copyIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in copyIn) (any, error) {
			return ui.LayoutOp(ctx, a, service.LayoutID(in.To), service.LayoutOp{Op: "copy_from", From: service.LayoutID(in.From)}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "theme_set",
		Description: "Change theme parameters: scheme (accent palette id), neutral (\"auto\" or a neutral palette id), card (raised|outline|tonal), radius (8–32), gap (8–24), mode (light|dark|night|system). " +
			"icons and flow can only be changed by the user." + writeNote,
	}, uiWrite(get, func(in themeSetIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in themeSetIn) (any, error) {
			return ui.SetTheme(ctx, a, service.ThemePatch{Scheme: in.Scheme, Neutral: in.Neutral, Card: in.Card, Radius: in.Radius, Gap: in.Gap, Mode: in.Mode, Icons: in.Icons, Flow: in.Flow}, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "palette_upsert",
		Description: "Create or update a custom palette. id matches [a-z0-9-]{2,32} and may not be a built-in id. kind is scheme (needs accent) or neutral. " +
			"Colours are OKLCH: hue 0–360, neutral chroma ≤ 0.02, accent chroma ≤ 0.2, lightness 0–1; they are checked for sRGB gamut and contrast, and errors say how to fix them." + writeNote,
	}, uiWrite(get, func(in paletteIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in paletteIn) (any, error) {
			p := uikit.Palette{ID: in.ID, Name: in.Name, Kind: in.Kind, Neutral: uikit.Neutral{Hue: in.Neutral.Hue, Chroma: in.Neutral.Chroma}}
			if in.Accent != nil {
				p.Accent = &uikit.Accent{Hue: in.Accent.Hue, Chroma: in.Accent.Chroma, ChromaDark: in.Accent.ChromaDark, LightL: in.Accent.LightL, DarkL: in.Accent.DarkL}
			}
			return ui.UpsertPalette(ctx, a, p, in.DryRun)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name:        "palette_remove",
		Description: "Delete a custom palette. Fails with palette_in_use while the theme uses it." + writeNote,
	}, uiWrite(get, func(in paletteRemoveIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in paletteRemoveIn) (any, error) {
			return ui.RemovePalette(ctx, a, in.ID)
		}))

	mcp.AddTool(srv, &mcp.Tool{
		Name: "change_revert",
		Description: "Undo a recorded change (also works on other actors' changes). If later changes touch the same target it fails with revert_conflict; pass cascade=true to undo those too. " +
			"The revert is itself a change and can be reverted to redo." + writeNote,
	}, uiWrite(get, func(in revertIn) string { return in.Agent },
		func(ctx context.Context, ui *service.UIService, a service.Actor, in revertIn) (any, error) {
			return ui.Revert(ctx, a, in.ChangeID, in.Cascade)
		}))
}

func layoutID(s string) service.LayoutID {
	if s == "" {
		return service.LayoutDesktopHorizontal
	}
	return service.LayoutID(s)
}

type appIDIn struct {
	AppID string `json:"app_id" jsonschema:"the app id from app_list"`
}

type layoutGetIn struct {
	LayoutID string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
}

type changeListIn struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"how many changes, default 50, max 500"`
	Target string `json:"target,omitempty" jsonschema:"only this target: layout:<id>, theme, palette:<id> or app:<id>"`
}

type iconIn struct {
	Src   *string `json:"src,omitempty" jsonschema:"image URL, data:image/ URI or one emoji; empty string clears"`
	Dark  *string `json:"dark,omitempty" jsonschema:"image for dark mode; empty string clears"`
	Mono  *string `json:"mono,omitempty" jsonschema:"single-colour image for the mono icon style; empty string clears"`
	Glyph *string `json:"glyph,omitempty" jsonschema:"one character shown when there is no image; empty string clears"`
}

type appearanceIn struct {
	Agent  string  `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID  string  `json:"app_id" jsonschema:"the app id"`
	Name   *string `json:"name,omitempty" jsonschema:"display name, 1–40 characters"`
	Icon   *iconIn `json:"icon,omitempty"`
	DryRun bool    `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type placeIn struct {
	Agent    string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID    string `json:"app_id" jsonschema:"the app id"`
	LayoutID string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
	Size     string `json:"size,omitempty" jsonschema:"icon, s, m, l or xl"`
	Index    *int   `json:"index,omitempty" jsonschema:"0-based position in the list without this app"`
	Before   string `json:"before,omitempty" jsonschema:"place before this app id or item key"`
	After    string `json:"after,omitempty" jsonschema:"place after this app id or item key"`
	At       []int  `json:"at,omitempty" jsonschema:"[x, y] grid cell to drop onto"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type removeIn struct {
	Agent    string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID    string `json:"app_id,omitempty" jsonschema:"the app to hide"`
	Key      string `json:"key,omitempty" jsonschema:"item key, for a spacer: spacer:<id>"`
	LayoutID string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type restoreIn struct {
	Agent    string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	AppID    string `json:"app_id" jsonschema:"the hidden app"`
	LayoutID string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
	Index    *int   `json:"index,omitempty" jsonschema:"0-based position"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type spacerIn struct {
	Agent    string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	Size     string `json:"size" jsonschema:"icon or s"`
	LayoutID string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
	Index    *int   `json:"index,omitempty" jsonschema:"0-based position; default the end"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type arrangeIn struct {
	Agent    string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	Mode     string `json:"mode" jsonschema:"widgets_first or by_name"`
	LayoutID string `json:"layout_id,omitempty" jsonschema:"desktop-horizontal (default), desktop-vertical, phone-vertical or phone-horizontal"`
	DryRun   bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type copyIn struct {
	Agent  string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	From   string `json:"from" jsonschema:"source layout id"`
	To     string `json:"to" jsonschema:"target layout id"`
	DryRun bool   `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type themeSetIn struct {
	Agent   string  `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	Scheme  *string `json:"scheme,omitempty" jsonschema:"accent palette id, e.g. ink, celadon, ultramarine, dusk"`
	Neutral *string `json:"neutral,omitempty" jsonschema:"auto or a neutral palette id"`
	Card    *string `json:"card,omitempty" jsonschema:"raised, outline or tonal"`
	Radius  *int    `json:"radius,omitempty" jsonschema:"corner radius, 8–32"`
	Gap     *int    `json:"gap,omitempty" jsonschema:"gap between blocks, 8–24"`
	Mode    *string `json:"mode,omitempty" jsonschema:"light, dark, night or system (night is a pure black canvas, chosen by hand)"`
	Icons   *string `json:"icons,omitempty" jsonschema:"user only: agents get param_not_agent_writable"`
	Flow    *string `json:"flow,omitempty" jsonschema:"user only: agents get param_not_agent_writable"`
	DryRun  bool    `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type neutralIn struct {
	Hue    float64 `json:"hue" jsonschema:"0–360"`
	Chroma float64 `json:"chroma" jsonschema:"0–0.02"`
}

type accentIn struct {
	Hue        float64 `json:"hue" jsonschema:"0–360"`
	Chroma     float64 `json:"chroma" jsonschema:"0–0.2"`
	ChromaDark float64 `json:"chroma_dark,omitempty" jsonschema:"chroma in dark mode; default same as chroma"`
	LightL     float64 `json:"light_l" jsonschema:"OKLCH lightness in light mode, 0–1"`
	DarkL      float64 `json:"dark_l" jsonschema:"OKLCH lightness in dark mode, 0–1"`
}

type paletteIn struct {
	Agent   string    `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	ID      string    `json:"id" jsonschema:"[a-z0-9-]{2,32}"`
	Kind    string    `json:"kind" jsonschema:"scheme or neutral"`
	Name    string    `json:"name" jsonschema:"display name"`
	Neutral neutralIn `json:"neutral"`
	Accent  *accentIn `json:"accent,omitempty" jsonschema:"required for kind=scheme"`
	DryRun  bool      `json:"dry_run,omitempty" jsonschema:"validate and return the plan without writing: plan holds the change it would record (kind, target, summary, and the target before and after — every field it would store, integrations included)"`
}

type paletteRemoveIn struct {
	Agent string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	ID    string `json:"id" jsonschema:"custom palette id"`
}

type revertIn struct {
	Agent    string `json:"agent,omitempty" jsonschema:"required. your agent name, [a-z0-9._-]{1,32}; recorded as the author of the change"`
	ChangeID string `json:"change_id" jsonschema:"the change to undo, e.g. chg_7k2m9q4x1d"`
	Cascade  bool   `json:"cascade,omitempty" jsonschema:"also undo later changes to the same target"`
}
