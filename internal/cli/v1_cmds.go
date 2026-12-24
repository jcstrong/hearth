package cli

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/uikit"
)

// V1 commands: link apps, meta, exposure, muting, discovery,
// notifications, settings, diagnostics, and layout place --new. They only
// parse flags, call the service layer and print; --json prints the same body
// as the corresponding REST route.

// foreverMute is the mute timestamp of 9999-12-31.
const foreverMute = int64(253402300799000)

// ---- flag parsing ----

// parseWidgetFlag parses <name>:<s,m,l,xl>[:<refresh>], e.g. "today:m,l:600".
// What is printed of a declaration (`app list --json`) is this syntax, so a
// declaration parses into the text it was printed as. Space around the parts
// and empty sizes are of no account, as with --sizes. Deeper validation
// (name pattern, size values, refresh range) lives in the service layer.
func parseWidgetFlag(s string) (service.WidgetDecl, error) {
	// Bytes that are not UTF-8 become U+FFFD, as they would on the wire: the
	// declaration parses into text that parses back into the same declaration.
	s = strings.ToValidUTF8(s, "\uFFFD")
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return service.WidgetDecl{}, herr.New("invalid_argument", "--widget must be <name>:<s,m,l,xl>[:<refresh>]",
			`example: --widget today:m,l:600`)
	}
	// The sizes start as an empty list: a declaration whose sizes part is
	// empty ("preview::300") must not carry a nil one, which would be stored
	// and sent as null.
	decl := service.WidgetDecl{Name: strings.TrimSpace(parts[0]), Sizes: []uikit.Size{}}
	for _, sz := range strings.Split(parts[1], ",") {
		if sz = strings.TrimSpace(sz); sz != "" {
			decl.Sizes = append(decl.Sizes, uikit.Size(sz))
		}
	}
	if len(parts) == 3 {
		n, err := strconv.Atoi(strings.TrimSpace(parts[2]))
		if err != nil {
			return service.WidgetDecl{}, herr.New("invalid_argument", "the refresh part of --widget must be seconds", `example: --widget today:m,l:600`)
		}
		decl.Refresh = n
	}
	return decl, nil
}

func parseWidgetFlags(flags []string) ([]service.WidgetDecl, error) {
	var out []service.WidgetDecl
	for _, f := range flags {
		d, err := parseWidgetFlag(f)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// integrationFlagUsage is the syntax of --integration, for the flag help and
// the parse error alike.
const integrationFlagUsage = "<name>|<url|cli:<cmd>|local:<path>>|<note>[|<auth_kind>[|<auth_name>]]"

// integrationFlagHelp is the one-line help of --integration on the commands
// that take it.
const integrationFlagHelp = "data source or integrated API '" + integrationFlagUsage + "', repeatable; url/note may be empty; prefix cli: or local: for host CLI/local data (no auth/key); " +
	"for API: auth_kind is none|bearer|header|query and auth_name the header or parameter name for header|query (use --integration-key / --integration-key-env or Hearth Settings for the secret)"

// parseIntegrationFlag parses <name>|<url|cli:<cmd>|local:<path>>|<note>[|<auth_kind>[|<auth_name>]];
// url and note may be empty ("名称||说明"). With only two segments the second
// is the note, so "名称|说明" works without the empty url field. Prefixing the
// second segment with cli: or local: registers a host CLI/script or local
// file/socket data source (which cannot carry auth_kind or auth_name).
func parseIntegrationFlag(s string) (service.Integration, error) {
	parts := strings.Split(s, "|")
	if len(parts) >= 2 {
		second := strings.TrimSpace(parts[1])
		for _, pfx := range []string{"cli:", "local:"} {
			if strings.HasPrefix(strings.ToLower(second), pfx) {
				kind := strings.TrimSuffix(pfx, ":")
				target := strings.TrimSpace(second[len(pfx):])
				if len(parts) > 3 {
					return service.Integration{}, herr.New("invalid_integration",
						fmt.Sprintf("%s integration cannot take auth_kind or auth_name", kind),
						"use '<name>|"+kind+":<target>[|<note>]'")
				}
				x := service.Integration{Kind: kind, Name: parts[0], Target: target}
				if len(parts) == 3 {
					x.Note = parts[2]
				}
				return x, nil
			}
		}
	}
	switch len(parts) {
	case 2:
		return service.Integration{Name: parts[0], Note: parts[1]}, nil
	case 3:
		return service.Integration{Name: parts[0], URL: parts[1], Note: parts[2]}, nil
	case 4, 5:
		x := service.Integration{Name: parts[0], URL: parts[1], Note: parts[2], AuthKind: parts[3]}
		if len(parts) == 5 {
			x.AuthName = parts[4]
		}
		return x, nil
	}
	return service.Integration{}, herr.New("invalid_argument", "--integration must be "+integrationFlagUsage,
		`examples: --integration '高德地图 API|https://restapi.amap.com/v3|查路线', --integration 'Plex API|http://192.168.1.10:32400|电影库|header|X-Plex-Token', --integration '下载器|cli:yt-dlp|视频下载'`)
}

// integrationAuthNote is how `app publish` shows an integration's auth mode:
// " (header X-Plex-Token)", " (bearer)" or nothing when there is none.
func integrationAuthNote(x service.Integration) string {
	switch x.AuthKind {
	case "":
		return ""
	case "bearer":
		return "  (bearer)"
	}
	if x.AuthName == "" {
		return "  (" + x.AuthKind + ")"
	}
	return "  (" + x.AuthKind + " " + x.AuthName + ")"
}

func parseIntegrationFlags(flags []string) ([]service.Integration, error) {
	var out []service.Integration
	for _, f := range flags {
		x, err := parseIntegrationFlag(f)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}

// applyIntegrationKeyFlags attaches write-only secrets from --integration-key
// (<name>=<secret>) and --integration-key-env (<name>=<ENV_VAR>) to matching
// entries in xs.
func applyIntegrationKeyFlags(xs []service.Integration, keyFlags, keyEnvFlags []string) ([]service.Integration, error) {
	if len(keyFlags) == 0 && len(keyEnvFlags) == 0 {
		return xs, nil
	}
	if len(xs) == 0 {
		return nil, herr.New("invalid_argument", "--integration-key and --integration-key-env require --integration",
			"pass --integration '<name>|<url>|<note>|<auth_kind>' alongside the key flag")
	}
	assign := func(name, secret string) error {
		target := strings.TrimSpace(name)
		for i := range xs {
			if strings.EqualFold(strings.TrimSpace(xs[i].Name), target) {
				if xs[i].EffectiveKind() != service.IntegrationKindAPI {
					return herr.New("invalid_integration",
						fmt.Sprintf("integration %q (%s) cannot carry API keys", xs[i].Name, xs[i].EffectiveKind()),
						"cli and local data sources do not store keys; use an HTTP API integration for --integration-key")
				}
				xs[i].Key = secret
				return nil
			}
		}
		return herr.New("invalid_argument", fmt.Sprintf("integration key target %q does not match any --integration", target),
			"match the integration name passed to --integration")
	}
	for _, raw := range keyFlags {
		name, secret, ok := strings.Cut(raw, "=")
		if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(secret) == "" {
			return nil, herr.New("invalid_argument", "--integration-key must be <name>=<secret>",
				"example: --integration-key 'Plex API=my-secret'")
		}
		if err := assign(name, secret); err != nil {
			return nil, err
		}
	}
	for _, raw := range keyEnvFlags {
		name, envName, ok := strings.Cut(raw, "=")
		envName = strings.TrimSpace(envName)
		if !ok || strings.TrimSpace(name) == "" || envName == "" {
			return nil, herr.New("invalid_argument", "--integration-key-env must be <name>=<ENV_VAR>",
				"example: --integration-key-env 'Plex API=PLEX_TOKEN'")
		}
		secret := os.Getenv(envName)
		if strings.TrimSpace(secret) == "" {
			return nil, herr.New("invalid_argument", fmt.Sprintf("environment variable %s is unset or empty", envName),
				"export the variable or pass --integration-key")
		}
		if err := assign(name, secret); err != nil {
			return nil, err
		}
	}
	return xs, nil
}

// parseMuteFor turns --for 1h|8h|forever into the muted_until timestamp.
func parseMuteFor(v string, now time.Time) (int64, error) {
	switch v {
	case "1h":
		return now.Add(time.Hour).UnixMilli(), nil
	case "8h":
		return now.Add(8 * time.Hour).UnixMilli(), nil
	case "forever":
		return foreverMute, nil
	}
	return 0, herr.New("invalid_argument", "--for must be 1h, 8h or forever", "example: hearth app mute demo --for 8h")
}

// openURL is the address a user opens: the link's own url, else the local one.
func openURL(a service.App) string {
	if a.URL != "" {
		return a.URL
	}
	return a.LocalURL
}

// ---- app subcommands ----

// newV1AppCmds returns the `hearth app` subcommands added in V1.
func newV1AppCmds(cfg *config.Config) []*cobra.Command {
	return []*cobra.Command{
		newAppAddCmd(cfg), newAppMetaCmd(cfg), newAppWidgetCmd(cfg), newAppAPICmd(cfg), newAppExposeCmd(cfg), newAppUnexposeCmd(cfg),
		newAppMuteCmd(cfg), newAppRotateKeyCmd(cfg), newAppDeleteCmd(cfg), newAppPreviewCheckCmd(cfg),
	}
}

func newAppWidgetCmd(cfg *config.Config) *cobra.Command {
	w := &cobra.Command{
		Use:   "widget",
		Short: "Attach, update or remove widgets on any existing app (including link / discovered services)",
	}
	w.AddCommand(newAppWidgetSetCmd(cfg), newAppWidgetRmCmd(cfg), newAppWidgetClearCropCmd(cfg), newAppWidgetRefreshCmd(cfg))
	return w
}

func newAppWidgetSetCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var source, sizesStr, targetURL, remoteURL, tplKind, dataURL, hosting, filePath, entry, placeSize, placeLayout string
	var refresh int
	var previewOnly, asPreview bool
	cmd := &cobra.Command{
		Use:   "set <app_id> <name>",
		Short: "Attach or update a widget directly on an existing app",
		Long: `Attach or update a widget directly on ANY existing app (including link and
discovered third-party services). Never create a fake app to host a widget.
A call replaces the whole declaration: pass everything it should keep.

Sources:
  embed     A region of an existing web page. You register the address and the
            sizes; the user frames the region in Hearth (preview or Settings).
            A size shows it on its home card once framed. Take a framed region
            away with: hearth app widget clear-crop <app_id> <name> --size <s>
  template  A card Hearth renders from a JSON API (metric | list | status);
            Hearth fetches --data-url every --refresh seconds
  page      Hearth-hosted HTML (--file <path>) or self-hosted
            /hearth/widget/<name>

A page Hearth hosts is checked when it is registered, on --dry-run too: each
finding is one "warning: lint <code> @ <file>:<line>" line and never blocks.
Pass --as-preview (with source=page, --file <path>) to host an interactive
preview page at /w/<app_id>/<name> and point app.preview_url at it.

Start from hearth task open <app_id> (MCP task_open): it hands you the facts,
the rules and the steps of this task. When the write is in, hearth task check
<app_id> <name> (MCP task_check) is the acceptance gate. See hearth agent-docs
for the data shapes, the checks and the canvas.`,
		Example: `  hearth app widget set weather now --source embed --sizes m --url https://box.tailnet-name.ts.net:8080/now/ --place-size m
  hearth app widget set nas disks --source template --template-kind status --data-url http://127.0.0.1:8080/api/disks --sizes s,m --refresh 3600
  hearth app widget set photos stats --source page --file ./stats.html --sizes m --place-size m
  hearth app widget set plex preview --source page --file ./preview.html --as-preview`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			req := service.WidgetUpsertRequest{
				Name:        args[1],
				Source:      source,
				Refresh:     refresh,
				Hosting:     hosting,
				Entry:       entry,
				PlaceSize:   uikit.Size(placeSize),
				PlaceLayout: service.LayoutID(placeLayout),
				AsPreview:   asPreview,
			}
			for _, sz := range strings.Split(sizesStr, ",") {
				if sz = strings.TrimSpace(sz); sz != "" {
					req.Sizes = append(req.Sizes, uikit.Size(sz))
				}
			}
			if len(req.Sizes) == 0 && !asPreview {
				return herr.New("invalid_argument", "--sizes is required unless --as-preview is set", "pass --sizes s,m or --as-preview")
			}
			if targetURL != "" || remoteURL != "" || previewOnly {
				req.Embed = &service.WidgetEmbed{URL: targetURL, RemoteURL: remoteURL, PreviewOnly: previewOnly}
			}
			if tplKind != "" || dataURL != "" {
				req.Template = &service.WidgetTemplate{Kind: tplKind, DataURL: dataURL}
			}
			if filePath != "" {
				abs, err := filepath.Abs(filePath)
				if err != nil {
					return herr.Wrap(err, "static_path_invalid", "cannot resolve "+filePath, "pass a readable .html file, directory or .zip")
				}
				req.StaticPath = abs
			}
			ctx := cliCtx(cmd)
			svc, st, err := openServices(ctx, *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			res, err := svc.UI.UpsertWidget(ctx, f.actor(), args[0], req, f.dryRun)
			if err != nil {
				return err
			}
			return printWriteV1Loc(cmd.OutOrStdout(), res, f.asJSON, i18n.T(cliLocale(cmd), "cli.v1.widgetConfig", args[0], args[1]), cliLocale(cmd))
		},
	}
	f.addWrite(cmd, true)
	fl := cmd.Flags()
	fl.StringVar(&source, "source", "", "widget source: embed, template or page")
	fl.StringVar(&sizesStr, "sizes", "", "comma-separated sizes: s,m,l,xl (optional when --as-preview is set)")
	fl.IntVar(&refresh, "refresh", 0, "refresh interval in seconds (0 or 60–86400)")
	fl.StringVar(&targetURL, "url", "", "for embed: target page http(s) URL (defaults to app URL)")
	fl.StringVar(&remoteURL, "remote-url", "", "for embed: optional HTTPS remote URL")
	fl.BoolVar(&previewOnly, "preview-only", false, "for embed: only display in preview modal")
	fl.StringVar(&tplKind, "template-kind", "", "for template: metric, list or status")
	fl.StringVar(&dataURL, "data-url", "", "for template: read-only JSON API URL for periodic refresh")
	fl.StringVar(&hosting, "hosting", "", "for page: hearth or app")
	fl.StringVar(&filePath, "file", "", "for page: .html file, directory or .zip hosted by Hearth")
	fl.StringVar(&entry, "entry", "", "for page with --file: entry HTML file (default index.html)")
	fl.StringVar(&placeSize, "place-size", "", "optional: also place/resize app on home screen (icon|s|m|l|xl)")
	fl.StringVar(&placeLayout, "place-layout", "", "optional layout id for --place-size")
	fl.BoolVar(&asPreview, "as-preview", false, "for page with hosting=hearth: set app.preview_url to /w/<app_id>/<name>")
	return cmd
}

func newAppAPICmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	var queryFlags []string
	var accept string
	cmd := &cobra.Command{
		Use:   "api <app_id> <integration_name> [path]",
		Short: "Send a read-only GET through Hearth's integration proxy (uses server-held API secrets)",
		Long: `Send one read-only GET through Hearth's integration proxy and print the body,
with any API secret the server holds injected for you. Query parameters go to
the --query flag (key=value, repeatable), never into the path argument: the
path is appended to the integration's base URL as it is.

  hearth app api plex Plex library/sections --query X-Plex-Container-Size=10`,
		Example: `  hearth app api plex Plex library/sections --accept application/json
  hearth app api immich Immich api/server/statistics --json
  hearth app api weather 观测接口 metrics --query day=today`,
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			subPath := ""
			if len(args) == 3 {
				subPath = strings.TrimPrefix(args[2], "/")
			}
			q := url.Values{}
			for _, kv := range queryFlags {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || strings.TrimSpace(k) == "" {
					return herr.New("invalid_argument", "--query must be key=value", "example: --query X-Plex-Container-Size=10")
				}
				q.Add(strings.TrimSpace(k), v)
			}
			hdr := http.Header{}
			if accept != "" {
				hdr.Set("Accept", accept)
			} else {
				hdr.Set("Accept", "application/json, text/plain;q=0.8, */*;q=0.5")
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			resp, err := svc.UI.ProxyIntegration(cmd.Context(), args[0], args[1], subPath, http.MethodGet, q, hdr)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), struct {
					Status      int    `json:"status"`
					ContentType string `json:"content_type"`
					KeyState    string `json:"key_state"`
					Bytes       int    `json:"bytes"`
					Body        string `json:"body"`
				}{
					Status:      resp.Status,
					ContentType: resp.ContentType,
					KeyState:    resp.KeyState,
					Bytes:       len(resp.Body),
					Body:        string(resp.Body),
				})
			}
			if resp.Status == http.StatusUnauthorized {
				fmt.Fprintf(cmd.ErrOrStderr(), "hearth app api: HTTP 401 (key_state=%s)\n", resp.KeyState)
			}
			if len(resp.Body) > 512*1024 {
				fmt.Fprintf(cmd.ErrOrStderr(), "hearth app api: response is %d bytes (>512 KiB); for images/media prefer a thumbnail or transcode endpoint\n", len(resp.Body))
			}
			_, err = cmd.OutOrStdout().Write(resp.Body)
			if err == nil && len(resp.Body) > 0 && resp.Body[len(resp.Body)-1] != '\n' {
				_, err = fmt.Fprintln(cmd.OutOrStdout())
			}
			return err
		},
	}
	cmd.Flags().StringArrayVar(&queryFlags, "query", nil, "query parameter as key=value (repeatable)")
	cmd.Flags().StringVar(&accept, "accept", "", "Accept header (defaults to application/json)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "wrap status, content_type and body as JSON")
	return cmd
}

func newAppWidgetRmCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:     "rm <app_id> <name>",
		Short:   "Remove a widget from an app",
		Example: `  hearth app widget rm app-58090 player`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cliCtx(cmd)
			svc, st, err := openServices(ctx, *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			res, err := svc.UI.RemoveWidget(ctx, f.actor(), args[0], args[1], f.dryRun)
			if err != nil {
				return err
			}
			return printWriteV1Loc(cmd.OutOrStdout(), res, f.asJSON, i18n.T(cliLocale(cmd), "cli.v1.widgetRemove", args[0], args[1]), cliLocale(cmd))
		},
	}
	f.addWrite(cmd, true)
	return cmd
}

// newAppWidgetClearCropCmd takes the region the user framed for one size of an
// embed widget away. It is the only change to a framed region an agent can
// make: a region is drawn by eye, so setting one stays with the user in Hearth.
func newAppWidgetClearCropCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var size string
	cmd := &cobra.Command{
		Use:   "clear-crop <app_id> <name> --size <size>",
		Short: "Clear the region the user framed for one size of an embed widget",
		Long: `Take the framed region of one size away from an embed widget, for instance
when it shows the wrong part of the page. The size shows no region until the
user frames one again in Hearth. Agents cannot frame a region; this is the
only change to one they can make. Applies immediately and is recorded as a
change; revert with hearth change revert <change_id>.`,
		Example: `  hearth app widget clear-crop weather region-m --size m`,
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			sz := uikit.Size(strings.TrimSpace(size))
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			res, err := svc.UI.SetWidgetCrop(cmd.Context(), f.actor(), args[0], args[1], service.WidgetCropRequest{Size: sz}, f.dryRun)
			if err != nil {
				return err
			}
			return printWriteV1(cmd.OutOrStdout(), res, f.asJSON, cropDrySummary(args[0], args[1], sz, res))
		},
	}
	f.addWrite(cmd, true)
	cmd.Flags().StringVar(&size, "size", "", "the size whose region to clear: s, m, l or xl, one the widget covers (required)")
	_ = cmd.MarkFlagRequired("size")
	return cmd
}

func newAppWidgetRefreshCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "refresh <app_id>",
		Short: "Ask the running Hearth server to refresh an app's template widget data immediately",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			appID := args[0]
			if _, err := svc.Apps.Get(cmd.Context(), appID); err != nil {
				return err
			}
			base := svc.UI.LoopbackBase(cmd.Context())
			req, err := http.NewRequestWithContext(cmd.Context(), http.MethodPost, base+"/api/apps/"+url.PathEscape(appID)+"/widgets/refresh", nil)
			if err != nil {
				return err
			}
			resp, err := localNotifyClient.Do(req)
			if err != nil {
				return herr.Wrap(err, "serve_unreachable", "could not reach hearth serve on "+base, "start hearth serve first")
			}
			defer func() { _ = resp.Body.Close() }()
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			if resp.StatusCode != http.StatusOK {
				return herr.New("refresh_failed", fmt.Sprintf("hearth serve answered HTTP %d", resp.StatusCode), "")
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"ok": true, "app_id": appID})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "requested widget refresh for %s\n", appID)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newAppAddCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var req service.NewLinkApp
	var previewFrom []string
	var integrationFlags []string
	var keyFlags, keyEnvFlags []string
	cmd := &cobra.Command{
		Use:   "add --name <n> (--url <u> | --local-url <u> | --remote-url <u>)",
		Short: "Add a link app (any http(s) address) to the home screen",
		Example: `  hearth app add --name Immich --url http://192.168.1.10:2283/
  hearth app add --name Plex --local-url http://192.168.1.10:32400/ --remote-url https://plex.example/ --preview-url http://192.168.1.10:32400/
  hearth app add --name 路由器 --url http://192.168.1.1/ --icon 📶`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(req.URL) == "" && strings.TrimSpace(req.LocalURL) == "" && strings.TrimSpace(req.RemoteURL) == "" {
				return herr.New("invalid_argument", "at least one of --url, --local-url, or --remote-url is required",
					"pass --url, --local-url, and/or --remote-url")
			}
			for _, o := range previewFrom {
				if !isOrigin(o) {
					return herr.New("invalid_argument", "--preview-from must be an origin like http://192.168.1.20:7700", "pass the address the home screen is opened at; repeat the flag for several")
				}
			}
			if len(integrationFlags) > 0 || len(keyFlags) > 0 || len(keyEnvFlags) > 0 {
				xs, err := parseIntegrationFlags(integrationFlags)
				if err != nil {
					return err
				}
				xs, err = applyIntegrationKeyFlags(xs, keyFlags, keyEnvFlags)
				if err != nil {
					return err
				}
				req.Integrations = xs
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			app, err := svc.Apps.AddLinkAskedFrom(cmd.Context(), f.actor(), req, previewFrom)
			if err != nil {
				return err
			}
			return printAdded(cmd, svc, app, f.asJSON)
		},
	}
	f.addWrite(cmd, false)
	fl := cmd.Flags()
	fl.StringVar(&req.Name, "name", "", "display name (required)")
	fl.StringVar(&req.URL, "url", "", "primary http(s) address (optional if --local-url or --remote-url is set)")
	fl.StringVar(&req.LocalURL, "local-url", "", "LAN http(s) address")
	fl.StringVar(&req.RemoteURL, "remote-url", "", "remote http(s) address")
	fl.StringVar(&req.Icon, "icon", "", "icon reference: URL, data:image/, emoji or lib:<slug>")
	fl.StringVar(&req.Description, "description", "", "one-line description")
	fl.StringVar(&req.ServiceUnit, "service-unit", "", "systemd unit name on this host (e.g. video-dl.service)")
	fl.StringVar(&req.PreviewURL, "preview-url", "", "page the interactive preview loads: an http(s) address")
	fl.StringVar(&req.PreviewOrientation, "preview-orientation", "", "how the preview frames its page: auto, portrait or landscape")
	fl.StringArrayVar(&previewFrom, "preview-from", nil, "with --preview-url: origin the home screen is opened at, e.g. http://192.168.1.20:7700 (repeatable)")
	fl.StringArrayVar(&integrationFlags, "integration", nil, integrationFlagHelp)
	fl.StringArrayVar(&keyFlags, "integration-key", nil, "integration API secret as <name>=<secret>, repeatable (write-only)")
	fl.StringArrayVar(&keyEnvFlags, "integration-key-env", nil, "integration API secret from env var as <name>=<ENV_VAR>, repeatable (write-only)")
	_ = cmd.MarkFlagRequired("name")
	return cmd
}

// printAdded prints the "added" line, or the HomeApp JSON like POST /api/apps/link.
func printAdded(cmd *cobra.Command, svc *service.Services, app service.App, asJSON bool) error {
	if asJSON {
		return homeAppJSON(cmd, svc, app.ID)
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "added %s  %s\n", app.ID, openURL(app))
	return err
}

// homeAppJSON writes the HomeApp of id, the shared --json body of the V1
// write commands (link, expose, mute, adopt).
func homeAppJSON(cmd *cobra.Command, svc *service.Services, id string) error {
	ha, err := svc.UI.HomeApp(cmd.Context(), id)
	if err != nil {
		return err
	}
	return writeJSON(cmd.OutOrStdout(), ha)
}

func newAppMetaCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var name, description, url, localURL, remoteURL, icon, workdir, serviceUnit, previewURL, previewOrientation, notifyNote string
	var previewFrom []string
	var integrationFlags []string
	var keyFlags, keyEnvFlags []string
	var clearIntegrations bool
	cmd := &cobra.Command{
		Use:   "meta <id>",
		Short: "Change an app's info and the APIs it integrates",
		Long: `Change an app's metadata: name, description, url (links only), local-url / remote-url
(links or discovered apps), workdir, icon, and the APIs it integrates. Applies
immediately and is recorded as a change; revert with hearth change revert
<change_id>. --clear-integrations removes every integration declaration. An
integration may preset its auth mode in two more parts, auth_kind (none, bearer,
header or query) and, for header and query, the header or parameter name; pass
--integration-key or --integration-key-env for a write-only secret when already
known (or enter it in Hearth Settings); agents cannot clear existing saved keys.
Widgets are not declared here: use hearth app widget set / rm / clear-crop.

--workdir registers the code directory, the directory on this machine that
holds what the app is made of; --workdir "" clears it. A relative path is
taken from the current directory and ~ from the home directory. By kind:
  service   the app's code directory
  static    the directory the page's source was published from (not Hearth's copy)
  link      where a service of this machine runs from: a process's working
            directory, a container's compose project directory, never a path
            inside the container; a service on another machine has none
An official app has none. A directory that is not on this machine's disk is
stored with a warning.

The interactive preview is set here too: --preview-url is the page it loads,
an http(s) address or a page Hearth hosts for the app (/w/<app_id>/<name>,
see "hearth app widget set --as-preview"); empty puts the default preview
back (the app card, or a widget page). A page the server saw refuse to be
framed is not kept (preview_not_embeddable): look at one first with
"hearth app preview-check". --preview-orientation frames it auto | portrait |
landscape. From here Hearth does not know the address the browser opens it
at, so a page that names hosts in frame-ancestors is kept only with
--preview-from <origin>, the address the home screen is opened at
(repeatable; settings_get says where it is served).`,
		Example: `  hearth app meta demo --integration '高德地图 API|https://restapi.amap.com/v3|查路线'
  hearth app meta demo --integration 'Plex API|http://192.168.1.10:32400|电影库|header|X-Plex-Token'
  hearth app meta demo --integration '天气 API|https://weather.example/v3|天气|bearer'
  hearth app meta demo --name 演示 --clear-integrations
  hearth app meta demo --workdir ~/apps/demo
  hearth app meta demo --preview-url /w/demo/preview --preview-orientation landscape
  hearth app meta demo --preview-url ""
  hearth app meta demo --preview-url https://example.com/tv/ --preview-from http://192.168.1.20:7700`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			fl := cmd.Flags()
			var p service.AppMetaPatch
			if fl.Changed("name") {
				p.Name = &name
			}
			if fl.Changed("description") {
				p.Description = &description
			}
			if fl.Changed("url") {
				p.URL = &url
			}
			if fl.Changed("local-url") {
				p.LocalURL = &localURL
			}
			if fl.Changed("remote-url") {
				p.RemoteURL = &remoteURL
			}
			if fl.Changed("workdir") {
				abs, err := resolveWorkdir(workdir)
				if err != nil {
					return err
				}
				p.Workdir = &abs
			}
			if fl.Changed("icon") {
				p.Icon = &service.IconPatch{Src: &icon}
			}
			if fl.Changed("preview-url") {
				p.PreviewURL = &previewURL
			}
			if fl.Changed("preview-orientation") {
				p.PreviewOrientation = &previewOrientation
			}
			if fl.Changed("notify-note") {
				p.NotifyNote = &notifyNote
			}
			if fl.Changed("service-unit") {
				p.ServiceUnit = &serviceUnit
			}
			if len(integrationFlags) > 0 || clearIntegrations || len(keyFlags) > 0 || len(keyEnvFlags) > 0 {
				xs, err := parseIntegrationFlags(integrationFlags)
				if err != nil {
					return err
				}
				xs, err = applyIntegrationKeyFlags(xs, keyFlags, keyEnvFlags)
				if err != nil {
					return err
				}
				p.Integrations = &xs
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			for _, o := range previewFrom {
				if !isOrigin(o) {
					return herr.New("invalid_argument", "--preview-from must be an origin like http://192.168.1.20:7700", "pass the address the home screen is opened at; repeat the flag for several")
				}
			}
			res, err := svc.UI.SetMetaAskedFrom(cmd.Context(), f.actor(), args[0], p, f.dryRun, previewFrom)
			if err != nil {
				return err
			}
			return printWriteV1(cmd.OutOrStdout(), res, f.asJSON, metaDrySummary(res))
		},
	}
	f.addWrite(cmd, true)
	fl := cmd.Flags()
	fl.StringVar(&name, "name", "", "display name (1–40 characters)")
	fl.StringVar(&description, "description", "", "one-line description")
	fl.StringVar(&notifyNote, "notify-note", "", "human-readable summary of when this app sends notifications (<=120 chars)")
	fl.StringVar(&serviceUnit, "service-unit", "", "systemd unit name on this host (e.g. video-dl.service); \"\" clears")
	fl.StringVar(&url, "url", "", "open address (link apps only)")
	fl.StringVar(&localURL, "local-url", "", "LAN address (link or discovered apps)")
	fl.StringVar(&remoteURL, "remote-url", "", "remote address (link or discovered apps)")
	fl.StringVar(&workdir, "workdir", "", "code directory on this machine (a relative path is taken from the current directory); empty clears")
	fl.StringVar(&icon, "icon", "", "icon reference: URL, data:image/, emoji or lib:<slug>")
	fl.StringArrayVar(&integrationFlags, "integration", nil, integrationFlagHelp)
	fl.StringArrayVar(&keyFlags, "integration-key", nil, "integration API secret as <name>=<secret>, repeatable (write-only)")
	fl.StringArrayVar(&keyEnvFlags, "integration-key-env", nil, "integration API secret from env var as <name>=<ENV_VAR>, repeatable (write-only)")
	fl.BoolVar(&clearIntegrations, "clear-integrations", false, "remove every integration declaration")
	fl.StringVar(&previewURL, "preview-url", "", "page the interactive preview loads: an http(s) address or /w/<app_id>/<widget>; \"\" restores the default preview")
	fl.StringVar(&previewOrientation, "preview-orientation", "", "how the preview frames its page: auto, portrait or landscape")
	fl.StringArrayVar(&previewFrom, "preview-from", nil, "with --preview-url: origin the home screen is opened at, e.g. http://192.168.1.20:7700, for a page whose frame-ancestors names hosts (repeatable)")
	return cmd
}

// newAppPreviewCheckCmd says whether the page the interactive preview loads
// can be embedded, as the server sees it from the machine Hearth runs on. It
// is a look at the page, so it is its own command and not part of app context.
func newAppPreviewCheckCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	var from []string
	cmd := &cobra.Command{
		Use:   "preview-check <id> [--from <origin>]",
		Short: "Check whether the page the interactive preview loads can be embedded",
		Long: `Ask the page the interactive preview loads whether a page may frame it, the
way Hearth checks a page region: the server makes one GET and reads the
response headers. With no preview address the page looked at is the app's
own, which is what decides between pointing the preview at it (hearth app
meta --preview-url) and hosting a preview page (hearth app widget set
--as-preview). A page Hearth hosts needs no request.

The answer is a look from the machine Hearth runs on, not a verdict for the
browser: unreachable means the page was not reached from here, which says
nothing. A page whose frame-ancestors names hosts admits the preview only
from one of them, so pass where Hearth is opened with --from
(http://<host>:<port>, repeatable); without it, only a page that admits every
host is known to admit it. An HTTP page inside an HTTPS-opened home screen is
blocked by the browser, which only the browser knows.`,
		Example: `  hearth app preview-check plex
  hearth app preview-check plex --from http://192.168.1.20:7700 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			for _, o := range from {
				if !isOrigin(o) {
					return herr.New("invalid_argument", "--from must be an origin like http://192.168.1.20:7700", "pass the address Hearth is opened at; repeat the flag for several")
				}
			}
			return withUI(cmd, cfg, func(ctx context.Context, ui *service.UIService) error {
				out, err := ui.PreviewCheck(ctx, args[0], from)
				if err != nil {
					return err
				}
				if asJSON {
					return writeJSON(cmd.OutOrStdout(), out)
				}
				return printPreviewCheck(cmd.OutOrStdout(), args[0], out)
			})
		},
	}
	cmd.Flags().StringArrayVar(&from, "from", nil, "origin the home screen is opened at, e.g. http://192.168.1.20:7700 (repeatable)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// isOrigin says whether s is an http(s) origin with a host: what --from takes.
func isOrigin(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// printPreviewCheck is the text of a preview check: the page looked at, what
// came of it, and what to do when it cannot be shown.
func printPreviewCheck(w io.Writer, id string, out service.PreviewCheck) error {
	text := id + ": " + out.Source
	if out.URL != "" {
		text += " " + out.URL
	}
	switch out.Reason {
	case service.EmbedCheckOK:
		text += " — can be embedded"
	case service.EmbedCheckXFrameOptions:
		text += " — cannot be embedded (X-Frame-Options: " + *out.XFrameOptions + ")"
	case service.EmbedCheckFrameAncestors:
		text += " — cannot be embedded (Content-Security-Policy: frame-ancestors " + *out.FrameAncestors + ")"
	case service.EmbedCheckUnreachable:
		// Not reached from here, or it went on to another address: what it
		// leads to was never seen.
		text += " — not reached from this machine, or it went on to another address; not a verdict"
	case service.EmbedCheckInvalidURL:
		text += " — not an http(s) address"
	case service.EmbedCheckMissing:
		text += " — the page is no longer registered"
	case service.EmbedCheckNoAddress:
		text += " — the app has no page to look at"
	default:
		text += " — " + out.Reason
	}
	if _, err := fmt.Fprintln(w, text); err != nil {
		return err
	}
	if out.FixHint == "" {
		return nil
	}
	_, err := fmt.Fprintln(w, "fix: "+out.FixHint)
	return err
}

func newAppExposeCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "expose <id>",
		Short: "Expose an app on the tailnet through tailscale serve",
		Long: `Create a tailscale serve entry for the app and record its remote address.
The entry is created and owned by Hearth; do not run "tailscale serve"
yourself. Links to a service of this machine become full apps. An entry that
was removed by hand is written again, on the port it had. Tailscale has to be
set up for this; publishing does not.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			app, err := svc.Apps.Expose(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if f.asJSON {
				return homeAppJSON(cmd, svc, app.ID)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "exposed %s  %s\n", app.ID, app.RemoteURL)
			return err
		},
	}
	f.addWrite(cmd, false)
	return cmd
}

func newAppUnexposeCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "unexpose <id>",
		Short: "Take an app off the tailnet: its tailscale serve entry goes and it is no longer exposed automatically",
		Long: `Take an app off the tailnet. The tailscale serve entry Hearth made for it
is removed and the app forgets its tailnet address; the app stays, with its
access port. A published app is left out of the automatic exposure from then
on, as one published with --no-expose: "hearth app expose" puts it back. An
entry someone changed by hand is not Hearth's and stays where it is. Tailscale
has to be reachable for this, so that the address is really gone.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			app, err := svc.Apps.Unexpose(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if f.asJSON {
				return homeAppJSON(cmd, svc, app.ID)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "unexposed %s (%s)\n", app.ID, app.Name)
			return err
		},
	}
	f.addWrite(cmd, false)
	return cmd
}

func newAppMuteCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	var forDur string
	var off bool
	cmd := &cobra.Command{
		Use:   "mute <id> (--for 1h|8h|forever | --off)",
		Short: "Mute an app's notifications for a while, or cancel the mute",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if (off && forDur != "") || (!off && forDur == "") {
				return herr.New("invalid_argument", "pass exactly one of --for <1h|8h|forever> or --off",
					"example: hearth app mute demo --for 8h")
			}
			var until *int64
			if !off {
				v, err := parseMuteFor(forDur, time.Now())
				if err != nil {
					return err
				}
				until = &v
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			app, err := svc.Apps.Mute(cmd.Context(), args[0], until)
			if err != nil {
				return err
			}
			if f.asJSON {
				return homeAppJSON(cmd, svc, app.ID)
			}
			w := cmd.OutOrStdout()
			if app.MutedUntil > time.Now().UnixMilli() {
				_, err = fmt.Fprintf(w, "muted %s until %s\n", app.ID, time.UnixMilli(app.MutedUntil).Format("2006-01-02 15:04"))
			} else {
				_, err = fmt.Fprintf(w, "unmuted %s\n", app.ID)
			}
			return err
		},
	}
	f.addWrite(cmd, false)
	cmd.Flags().StringVar(&forDur, "for", "", "1h, 8h or forever")
	cmd.Flags().BoolVar(&off, "off", false, "cancel the mute")
	return cmd
}

func newAppRotateKeyCmd(cfg *config.Config) *cobra.Command {
	var f uiFlags
	cmd := &cobra.Command{
		Use:   "rotate-key <id>",
		Short: "Regenerate an app's notify key (the old one stops working at once)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			key, err := svc.Apps.RotateNotifyKey(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if f.asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]string{"notify_key": key})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), i18n.T(cliLocale(cmd), "cli.v1.notifyKeyOnce", key))
			return err
		},
	}
	f.addWrite(cmd, false)
	return cmd
}

func newAppDeleteCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "delete <id>",
		Short: "Delete an app and the tailscale serve entry Hearth created for it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			app, err := svc.Apps.Delete(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"app": app})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "deleted %s\n", app.ID)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// ---- discover ----

// newV1RootCmds returns the new top-level commands: discover, settings, doctor.
func newV1RootCmds(cfg *config.Config) []*cobra.Command {
	return []*cobra.Command{newDiscoverCmd(cfg), newSettingsCmd(cfg), newDoctorCmd(cfg)}
}

func newDiscoverCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{Use: "discover", Short: "Scan this machine for web services and add them as apps"}
	runScan := func(cmd *cobra.Command, _ []string) error {
		svc, st, err := openServices(cmd.Context(), *cfg)
		if err != nil {
			return err
		}
		defer func() { _ = st.Close() }()
		res, err := svc.Discovery.Scan(cmd.Context())
		if err != nil {
			return err
		}
		if jsonFlag(cmd) {
			return writeJSON(cmd.OutOrStdout(), res)
		}
		return printCandidates(cmd.OutOrStdout(), res.Candidates)
	}
	cmd.RunE = runScan
	cmd.Args = cobra.NoArgs
	var asJSON bool
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")

	scan := &cobra.Command{
		Use: "scan", Short: "Scan now and list the candidates", Args: cobra.NoArgs,
		RunE: runScan,
	}
	scan.Flags().BoolVar(&asJSON, "json", false, "output JSON")

	list := &cobra.Command{
		Use: "list", Short: "List the known candidates", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			cs, err := svc.Discovery.Candidates(cmd.Context())
			if err != nil {
				return err
			}
			if jsonFlag(cmd) {
				return writeJSON(cmd.OutOrStdout(), cs)
			}
			return printCandidates(cmd.OutOrStdout(), cs)
		},
	}
	list.Flags().BoolVar(&asJSON, "json", false, "output JSON")

	adopt := &cobra.Command{
		Use:   "adopt <candidate-id>",
		Short: "Add a discovered candidate as a link app",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			app, err := svc.Discovery.Adopt(cmd.Context(), service.ActorCLI, args[0])
			if err != nil {
				return err
			}
			return printAdded(cmd, svc, app, jsonFlag(cmd))
		},
	}
	adopt.Flags().BoolVar(&asJSON, "json", false, "output JSON")

	cmd.AddCommand(scan, list, adopt)
	return cmd
}

// jsonFlag reports whether --json was given on cmd.
func jsonFlag(cmd *cobra.Command) bool {
	v, _ := cmd.Flags().GetBool("json")
	return v
}

func printCandidates(w io.Writer, cs []service.Candidate) error {
	if len(cs) == 0 {
		_, err := fmt.Fprintln(w, "no candidates")
		return err
	}
	for _, c := range cs {
		u := c.URL
		if u == "" {
			u = c.LocalURL
		}
		added := "-"
		if c.AppID != "" {
			added = i18n.T(i18n.DefaultLocale, "cli.v1.addedAs", c.AppID)
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", c.ID, c.Name, u, added); err != nil {
			return err
		}
	}
	return nil
}

// ---- notifications ----

func newNotifyRecentCmd(cfg *config.Config) *cobra.Command {
	var limit int
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "recent [--limit N]",
		Short: "Show recent notifications and the unread count",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			rec, err := svc.Notify.Recent(cmd.Context(), limit)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), rec)
			}
			w := cmd.OutOrStdout()
			for _, it := range rec.Items {
				if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
					time.UnixMilli(it.CreatedAt).Format("2006-01-02 15:04"), it.AppName, it.Title, it.Delivery); err != nil {
					return err
				}
			}
			_, err = fmt.Fprintf(w, "unread %d\n", rec.Unread)
			return err
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 0, "how many to show (default 20, max 50)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

func newNotifySeenCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "seen",
		Short: "Mark every notification as read",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			// "标到最新": MarkSeen clamps to the newest notification id.
			res, err := svc.Notify.MarkSeen(cmd.Context(), math.MaxInt64)
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), res)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "seen %d\n", res.SeenID)
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// ---- settings ----

func newSettingsCmd(cfg *config.Config) *cobra.Command {
	cmd := &cobra.Command{Use: "settings", Short: "Read and change the home screen settings (name, favicon)"}

	get := &cobra.Command{
		Use:   "get",
		Short: "Show the home screen settings",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			s, err := svc.UI.Settings(cmd.Context())
			if err != nil {
				return err
			}
			if jsonFlag(cmd) {
				return writeJSON(cmd.OutOrStdout(), s)
			}
			w := cmd.OutOrStdout()
			for _, e := range []struct {
				k string
				v string
			}{
				{"display_name", s.DisplayName},
				{"favicon", s.Favicon},
				{"favicon_href", s.FaviconHref},
				{"hostname", s.Hostname},
				{"version", strconv.Itoa(s.Version)},
			} {
				if _, err := fmt.Fprintf(w, "%s: %s\n", e.k, e.v); err != nil {
					return err
				}
			}
			return nil
		},
	}
	get.Flags().Bool("json", false, "output JSON")

	var f uiFlags
	var displayName, favicon string
	set := &cobra.Command{
		Use:   "set [--display-name <n>] [--favicon <ref>]",
		Short: "Change the home screen settings; applies immediately and can be reverted",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			fl := cmd.Flags()
			var p service.SettingsPatch
			if fl.Changed("display-name") {
				p.DisplayName = &displayName
			}
			if fl.Changed("favicon") {
				p.Favicon = &favicon
			}
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			var before service.Settings
			if f.dryRun && !f.asJSON {
				if before, err = svc.UI.Settings(cmd.Context()); err != nil {
					return err
				}
			}
			res, err := svc.UI.SetSettings(cmd.Context(), f.actor(), p, f.dryRun)
			if err != nil {
				return err
			}
			return printWriteV1(cmd.OutOrStdout(), res, f.asJSON, settingsDrySummary(before, p, res))
		},
	}
	f.addWrite(set, true)
	set.Flags().StringVar(&displayName, "display-name", "", "home screen name shown in the top bar (at most 40 characters)")
	set.Flags().StringVar(&favicon, "favicon", "", "icon reference: URL, data:image/, emoji or lib:<slug>; empty resets to the Hearth logo")

	cmd.AddCommand(get, set)
	return cmd
}

// ---- doctor ----

func newDoctorCmd(cfg *config.Config) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check notification outlets, Tailscale, Docker, port scanning, static hosting, app health, host metrics, the systemd service and linger",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc, st, err := openServices(cmd.Context(), *cfg)
			if err != nil {
				return err
			}
			defer func() { _ = st.Close() }()
			d, err := svc.Diag.Run(cmd.Context())
			if err != nil {
				return err
			}
			if asJSON {
				return writeJSON(cmd.OutOrStdout(), d)
			}
			w := cmd.OutOrStdout()
			for _, c := range d.Checks {
				if _, err := fmt.Fprintf(w, "[%s] %s  %s\n", c.Status, c.Title, c.Detail); err != nil {
					return err
				}
				if c.FixHint != "" {
					if _, err := fmt.Fprintf(w, "    → %s\n", c.FixHint); err != nil {
						return err
					}
				}
			}
			if d.Summary == "bad" {
				// The report is already on stdout; the error only sets the
				// exit code (doctor exits 1 when the summary is bad).
				return herr.New("doctor_bad", "diagnostics summary is bad; see the report above",
					"follow each fix_hint, then run hearth doctor again")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "output JSON")
	return cmd
}

// ---- layout place --new ----

// replaceLayoutPlace swaps the layout `place` command for one that also
// accepts --new (for new_instance). ui_cmds.go belongs to an
// earlier batch, so the V1 variant re-uses its builder and mirrors its flags.
func replaceLayoutPlace(layout *cobra.Command, cfg *config.Config) {
	for _, c := range layout.Commands() {
		if c.Name() == "place" {
			layout.RemoveCommand(c)
			break
		}
	}
	layout.AddCommand(newLayoutPlaceV1Cmd(cfg))
}

func newLayoutPlaceV1Cmd(cfg *config.Config) *cobra.Command {
	var size, before, after, at string
	var index int
	var anew bool
	return layoutWriteCmd(cfg, "place <app_id>", "Add an app to a layout or move it (--new adds another instance)", cobra.ExactArgs(1),
		func(cmd *cobra.Command) {
			f := cmd.Flags()
			f.StringVar(&size, "size", "", "icon, s, m, l or xl")
			f.IntVar(&index, "index", 0, "0-based position in the list without this app")
			f.StringVar(&before, "before", "", "place before this app id or item key")
			f.StringVar(&after, "after", "", "place after this app id or item key")
			f.StringVar(&at, "at", "", "grid cell x,y to drop onto")
			f.BoolVar(&anew, "new", false, "add another instance of the app instead of moving the first one")
		},
		func(cmd *cobra.Command, args []string) (service.LayoutOp, error) {
			op := service.LayoutOp{Op: "place", AppID: args[0], Size: uikit.Size(size), Before: before, After: after, NewInstance: anew}
			if cmd.Flags().Changed("index") {
				op.Index = &index
			}
			if at != "" {
				xs, ys, ok := strings.Cut(at, ",")
				x, errX := strconv.Atoi(strings.TrimSpace(xs))
				y, errY := strconv.Atoi(strings.TrimSpace(ys))
				if !ok || errX != nil || errY != nil {
					return op, herr.New("invalid_position", "--at is not x,y", "example: --at 4,2")
				}
				op.At = &[2]int{x, y}
			}
			return op, nil
		})
}

// ---- shared printers ----

// printWriteV1 prints a V1 write result: `applied <change_id>`, or
// `dry run: <summary>` on a dry run.
func printWriteV1[T any](w io.Writer, res service.WriteResult[T], asJSON bool, drySummary string) error {
	return printWriteV1Loc(w, res, asJSON, drySummary, i18n.DefaultLocale)
}

func printWriteV1Loc[T any](w io.Writer, res service.WriteResult[T], asJSON bool, drySummary string, loc i18n.Locale) error {
	if asJSON {
		return writeJSON(w, res)
	}
	if res.Status == service.StatusDryRun {
		if drySummary == "" {
			drySummary = i18n.T(loc, "cli.v1.noChange")
		}
		if _, err := fmt.Fprintf(w, "dry run: %s\n", drySummary); err != nil {
			return err
		}
	} else if res.ChangeID != "" {
		if _, err := fmt.Fprintf(w, "applied %s\n", res.ChangeID); err != nil {
			return err
		}
	} else if _, err := fmt.Fprintln(w, "applied"); err != nil {
		return err
	}
	if res.PreviewURL != "" {
		if _, err := fmt.Fprintf(w, "preview: %s\n", res.PreviewURL); err != nil {
			return err
		}
	}
	for _, warn := range res.Warnings {
		if _, err := fmt.Fprintln(w, "warning: "+warn); err != nil {
			return err
		}
	}
	return nil
}

// metaDrySummary is the dry-run line of `app meta`: the summary of the change
// the service would record — the plan carries it, the rename and the code
// directory ones included — or, when nothing would change, the service's
// warning saying so.
func metaDrySummary(res service.WriteResult[service.HomeApp]) string {
	if res.Plan != nil && !res.Plan.NoChange {
		return res.Plan.Summary
	}
	if len(res.Warnings) > 0 {
		return res.Warnings[0]
	}
	return ""
}

// cropDrySummary mirrors the summary of SetWidgetCrop for the dry-run line,
// the same way: a clear that changes nothing reports the service's warning.
func cropDrySummary(appID, name string, size uikit.Size, res service.WriteResult[service.HomeApp], loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	if len(res.Warnings) > 0 {
		return res.Warnings[0]
	}
	return i18n.T(l, "cli.v1.clearCrop", appID, name, strings.ToUpper(string(size)))
}

// settingsDrySummary mirrors SetSettings' summary the same way.
func settingsDrySummary(before service.Settings, p service.SettingsPatch, res service.WriteResult[service.Settings], loc ...i18n.Locale) string {
	l := i18n.DefaultLocale
	if len(loc) > 0 && loc[0] != "" {
		l = loc[0]
	}
	if len(res.Warnings) > 0 {
		return res.Warnings[0]
	}
	nameChanged := p.DisplayName != nil && strings.TrimSpace(*p.DisplayName) != before.DisplayName
	faviconChanged := p.Favicon != nil && *p.Favicon != before.Favicon
	switch {
	case nameChanged && faviconChanged:
		return i18n.T(l, "settings.summary.update")
	case nameChanged:
		shown := strings.TrimSpace(*p.DisplayName)
		if shown == "" {
			shown = before.Hostname
		}
		return i18n.T(l, "settings.summary.name", shown)
	case faviconChanged:
		return i18n.T(l, "settings.summary.favicon")
	}
	return ""
}
