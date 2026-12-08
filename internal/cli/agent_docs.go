package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jcstrong/hearth/internal/config"
	"github.com/jcstrong/hearth/internal/discover"
	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/service"
	"github.com/jcstrong/hearth/internal/store"
)

// The agent documentation, one topic per section: `hearth agent-docs` prints
// all of it, `hearth agent-docs --topic <name>` one section. The completion
// checklist defers to `hearth task check`, the acceptance gate; the tasks
// section describes the agent task commands themselves.

type agentDocSection struct {
	topic string // the --topic value
	title string // the ## heading line
	body  string // the text under the heading, heading excluded
}

var agentDocSections = []agentDocSection{
	{
		topic: "publish",
		title: "## Publishing web apps on this machine (Hearth)",
		body: `
This machine runs Hearth. When you build a web page or small service here:

1. Bind it to 127.0.0.1 only, on a free port (never 0.0.0.0).
2. Run it as a systemd user service so it survives reboots.
3. Publish it once:

       hearth app publish --name "<display name>" --id <slug> --port <port> --agent <your-agent-name> --workdir <code dir> [--notify-note "<summary>"]

   Hearth checks the port and gives the app an access port of Hearth's own that
   forwards to it. It prints:
   - lan_url: the HTTP address that works from phones and computers on the same
     network (http://<machine>:8500-8599/, a port of Hearth that forwards to the app)
   - remote_url: the HTTPS address that works from the user's phone over Tailscale.
     It is there only when Tailscale is set up; when it is not, the notes say so
     and the app is on the LAN all the same
   - notify_key: this app's key for sending notifications (shown once; put it in the app's env)
   For a page without a server (HTML, a folder or a .zip), Hearth hosts it for you: hearth app publish --name "<name>" --static <path> [--entry index.html]. Publishing again with the same --id makes a new version (the last 3 are kept).
   --workdir is the app's code directory on this machine (an absolute path; ~ is expanded). An app
   published without one, or an app added later as a link to a service of this machine, gets it
   afterwards: hearth app meta <id> --workdir <dir> (MCP app_set_meta, workdir). For a static app it is
   the directory the page's source is in, not Hearth's copy; for a link it is where the service runs
   from on this machine (its working directory, its compose project directory), never a path inside a
   container. An app whose code is on another machine has none.
4. Tell the user the lan_url, and the remote_url when there is one. Do not run "tailscale serve" yourself.
5. Interactive preview for self-hosted apps: set preview_url to local_url (http://127.0.0.1:<port>/ or a subpath) via app_set_meta / "hearth app meta <id> --preview-url http://127.0.0.1:<port>/" — never hardcode lan_url or remote_url (Hearth rewrites local_url dynamically for both LAN HTTP and Tailscale HTTPS). If published with --no-expose, create a same-origin hosted preview via widget_set as_preview=true (/w/<app_id>/preview) instead.
6. To take the app down: hearth app unpublish <slug> (add --dry-run to see what it would remove)

Publishing does not depend on Tailscale. While hearth serve runs on a machine
with Tailscale, and the user running it is Tailscale's operator (sudo tailscale
set --operator=$USER), it puts Hearth itself and every published app on the
tailnet by itself, within a minute of a change; an app published with
--no-expose is left out. <hearth-remote-note>

`,
	},
	{
		topic: "notify",
		title: "## Sending notifications (Hearth)",
		body: `
Never call Bark (api.day.app) directly. Hearth applies quiet hours, keeps the
history, deduplicates alerts and makes a tap open the app.

Preferred on the Hearth host (zero key-juggling; auto-forwards to local hearth serve):

    hearth notify send --app <slug> --title "<short title>" --body "<detail>" --url "/?renew=1" --dedupe-key "<key>"

From any HTTP client or container using the app's notify_key:

    curl -s -X POST <hearth>/api/notify \
      -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" -H "Content-Type: application/json" \
      -d '{"title":"<short title>","body":"<detail>","level":"active","url":"/?renew=1","dedupe_key":"<key>"}'

- <hearth> is Hearth's address; from the machine itself <hearth-local> works
  too. Code that runs in the user's browser (a script inside the app's page)
  must use <hearth> exactly as printed: when Hearth listens on the LAN it is
  the LAN address, the only one another device can reach.
- HEARTH_NOTIFY_KEY is the notify_key printed by "hearth app publish" (for
  adopted or link apps without a key yet, issue one via MCP app_notify_key or
  'hearth app rotate-key <slug>').
- level: passive, active (default), timeSensitive, critical. Do not implement
  your own quiet hours; Hearth lowers everything to passive at night.
- dedupe_key: optional idempotency key (<=128 chars) + dedupe_window (seconds,
  default 86400). Use it so periodic pollers never spam the user. Only a delivered
  notification holds the key: one that reached nobody (every delivery failed, or no
  outlet was configured yet) does not, so the same key can be sent again.
- url: prefer relative paths (e.g. "/?renew=1") so Hearth merges them with
  LAN or Tailscale origin dynamically; never hardcode 127.0.0.1.
- notify_note: record a <=120-char summary via --notify-note on publish/meta so
  users see why this app notifies in Settings -> Notifications.
- Stateful reminder paradigm: never use browser localStorage for cross-device
  reminder state. Run a lightweight 127.0.0.1 host service sharing local JSON/
  SQLite + /api/hearth/summary + in-process ticker (or host systemd --user
  hearth-watch-<app_id>.timer for third-party apps; never schedule on a client
  laptop). After state changes, call POST <hearth-local>/api/apps/<slug>/widgets/refresh
  (or 'hearth app widget refresh <slug>') to update the home-screen card immediately.
- If no Web Push or Bark outlet is configured yet, Hearth records the alert in
  the bell center and returns no_outlet=true (guide the user to Settings > Notifications).
- Migration only: code that already talks to a Bark server can keep its format: set the server to <hearth>/bark and use the notify_key as the device key.

`,
	},
	{
		topic: "layout",
		title: "## Decorating the home screen (Hearth)",
		body: `
Every published app is an icon on the user's Hearth home screen. You can change
how it looks and where it sits. Use the MCP tools or the same-named CLI commands
(add --json for machine-readable output, --dry-run to preview):

- ui_spec                  hearth ui spec                       sizes, grids, parameter ranges, palettes. Read this first.
- app_list                 hearth app list [--json]             the apps, with their widgets
- app_context              hearth app context <id> [--prompt]   an app's widgets, where it sits in each layout, its prompt
- app_set_appearance       hearth app appearance <id> --name --icon --icon-dark --icon-mono --glyph
- layout_get               hearth layout get [layout_id]
- layout_place             hearth layout place <id> [--size s] [--index N | --before X | --after X | --at x,y]
- layout_remove / _restore hearth layout remove <id|key> / restore <id>
- layout_add_spacer        hearth layout spacer --size icon|s
- layout_arrange           hearth layout arrange widgets_first|by_name
- layout_copy              hearth layout copy <from> <to>
- theme_get / theme_set    hearth theme get / set --scheme --neutral --card --radius --gap --mode
- palette_upsert / _remove hearth palette upsert -f p.json / remove <id>
- change_list / _revert    hearth change list / revert <change_id> [--cascade]
- app_set_meta             hearth app meta <id> --name --description --url --local-url --remote-url --workdir --integration '<name>|<url>|<note>|<auth_kind>|<auth_name>' [--integration-key '<name>=<secret>' | --integration-key-env '<name>=<ENV>'] --preview-url <url|""> [--preview-orientation auto|portrait|landscape] [--preview-from <origin>]   (no widgets; the integration's last two parts are optional: auth_kind none|bearer|header|query, auth_name for header|query; agents may write/update write-only keys when already known, never clear existing keys; the preview flags set the interactive preview, see "The interactive preview")
- app_add_link             hearth app add --name <n> (--url <u> | --local-url <u> | --remote-url <u>) [--preview-url <u>] [--preview-orientation auto|portrait|landscape] [--integration ...] [--integration-key ...]
- app_expose               hearth app expose <id>
- widget_set / _remove     hearth app widget set <id> <name> --source embed|template|page --sizes s,m [--refresh 300] [--file ./w.html] [--hosting hearth|app] [--place-size m] [--as-preview] --agent <name> [--dry-run] [--json] / rm <id> <name>
- widget_clear_crop        hearth app widget clear-crop <id> <name> --size s|m|l|xl
- app_preview_check        hearth app preview-check <id> [--from <origin>] [--json]   whether the page the interactive preview loads can be embedded
- candidates_list / discover_scan / candidate_adopt   hearth discover list / scan / adopt <candidate-id>
- doctor                   hearth doctor
- settings_get / settings_set   hearth settings get / set --display-name <n> --favicon <ref>

Rules:
- NEVER create a new app (via app_publish or app_add_link) just to attach a widget to an
  existing or discovered app: duplicate ports/URLs are rejected. Use widget_set directly
  on the existing app_id (works for every app kind, including link and discovered apps).
- A layout is an ordered list; positions are derived by packing, not stored. Place
  things with index / before / after, never by counting columns. Layouts:
  desktop-horizontal (default), desktop-vertical, phone-vertical, phone-horizontal.
  Sizes: icon, s, m, l, xl (xl becomes l on a phone layout).
- The same layout is packed on different grids on different screens: a tablet
  held upright shows desktop-vertical on 8 columns (a desktop shows 12), and
  phone-horizontal is 8 columns by 4 rows. "hearth ui spec" grids and layout_model
  say which; do not assume 12 columns.
- Parameter ranges come from "hearth ui spec" (radius 8–32, gap 8–24, ...). You may
  change scheme, neutral, card, radius, gap and mode (light, dark, night or system;
  night is a pure black canvas the user picks by hand, so set it only when asked);
  icons and flow are the user's.
- Writes take effect immediately and are recorded; tell the user the change_id so
  they can undo it (hearth change revert <change_id>). Every write identifies you:
  MCP write tools take an "agent" argument and CLI write commands take --agent, both
  your name, [a-z0-9._-]. On app_publish it becomes the app's owner (--owner is the
  older spelling of the same flag).
- Do not retry in a loop. Errors carry code, message and fix_hint: change the
  input as the hint says, or stop and ask the user.

`,
	},
	{
		topic: "widgets",
		title: "## Size pages on the home screen (Hearth)",
		body: `
Any app (service, link, discovered third-party service, static, builtin) can carry widgets
for the sizes S, M, L and XL. Register or update one with widget_set (CLI: hearth app
widget set <app_id> <name> ...), take one away with widget_remove (hearth app widget rm
<app_id> <name>), and read an app back with app_context. Pass --place-size / place_size to
resize the tile on the home screen in the same call. Widgets are no longer declared through
app_set_meta or "hearth app meta": neither takes them any more, and a call that passes
widgets fails.

Rules for every declaration:
- name matches [a-z0-9][a-z0-9-]{0,31}. sizes are s, m, l, xl; each size belongs to at most
  one widget of an app, and an app has at most 8 widgets.
- refresh is in seconds: 0 (never reload) or 60–86400; a day is 86400.
- A call replaces the whole declaration: send source, sizes, refresh and the fields of that
  source again, everything it should keep. Hearth keeps two things by itself: the regions a
  user framed on an embed page (while embed.url stays the same), and the installed page of a
  Hearth-hosted widget when a call sends neither html nor static_path.

Three sources exist. Template or page is your choice by what the user needs; a region of an
existing page is for a page that already shows what they want.

1. source=embed (a region of an existing web page). You register the address (url) and the
   sizes. The region is not yours to set:
   - The user frames it in Hearth: in the interactive preview (the bar's「为主屏卡片框选区域」,
     not shown on a phone) or on the app's page in Settings (「框选已有页面区域」, or「重新框选」on a
     size that has one). There is one region per size.
   - The first frame on a size that has no widget yet makes Hearth register one named
     region-<size> (region-m-2 when that name is taken); every later frame only changes it.
   - A size shows its region on the home card once it has one. A size without one shows the
     enlarged icon, like a size without a widget.
   - The home card shows only the framed region. A click anywhere on the card, the 16px strip
     below the region included, opens the app; nothing inside the region takes a click. The
     strip says when the page last loaded, and the page reloads every refresh seconds while
     the card is on screen.
   - A page that forbids embedding (X-Frame-Options or frame-ancestors), an HTTP page on an
     HTTPS home screen, or a page that has not loaded 15 seconds after it was asked for
     shows a notice instead of the page, with a way to open the app. When a widget declaration
     includes embed.remote_url (HTTPS) and Hearth is opened over HTTPS, Hearth loads
     embed.remote_url instead to avoid mixed-content blocking. Make a template or a page
     widget when the user wants such a page on the home screen.
   - Never pass or guess a region. To take a framed one away, for instance when a size shows
     the wrong part of the page: widget_clear_crop (hearth app widget clear-crop <app_id>
     <name> --size <size>). That size shows the enlarged icon until the user frames it again.
   - Changing sizes or refresh keeps the regions. Another url drops them, and leaving url
     out drops them too unless the app's own address is the same one; the warning
     「嵌入地址变了，已有的框选不再保留」says so.
   - preview_only: true keeps a page region off the home screen; it is for the preview only.
   - An address that points at Hearth itself is rejected (embed_self_forbidden).
   - Which sizes are framed is in app_context: on the prompt's「显示尺寸」line a widget ends
     with「已框选 s、m」, and app.widgets[].embed.crops holds the regions.
2. source=template (a card Hearth renders, no HTML of yours): choose template_kind
   (metric | list | status) and data_url, a JSON API.
   - hearth serve fetches data_url when it starts and then every refresh seconds (refresh 0:
     only at start). The fetch comes from the machine Hearth runs on, so the address may be
     127.0.0.1. It must be http(s), answer JSON of at most 256 KiB and carry no key or token;
     redirects are not followed. A failed fetch is tried again after 15 seconds, doubling up
     to 5 minutes, never later than the refresh period.
   - What the card shows while data is missing:
       no data url                     「暂无数据」; a line says the template has no data interface
       not fetched, or expired and due  a skeleton; the page reloads after 12 seconds
       first fetch failed              「暂时取不到数据」and the reason; reloads after 60 seconds
       old data, failing since expiry  the old data stays; the header says「更新失败 · <time>」
       data lacks what the kind needs  「暂无数据」and what is missing
     A missing or wrongly typed field is left out, never an error; unknown fields are ignored.
   - The card is served at /w/<app_id>/<name>?size=&device=&mode= like any page widget. On
     desktop and tablet, an xl card uses the widescreen xl layout (two columns for metric,
     two columns for list, left bar and right column for status); only on phone is xl drawn
     with the l layout.
   - Data shape. Fields may be added, never renamed or removed.
       metric {"label":"…","value":"12","unit":"天","caption":"…","progress":0.8}
         value is required (a string or a number); progress is a share from 0 to 1.
         Optional besides: badge {"text","state"} (a chip beside the number), stats
         [{"label","value","unit"}] (up to two smaller numbers on M, four on L) and note.
       list   {"items":[{"title":"…","meta":"…","image":"https://…"}]}
         items is required; image shows on L only and must be an absolute http(s) address.
         An item also takes tag (a small label) and state.
       status {"title":"…","states":[{"label":"…","state":"ok|warn|bad"}]}
         states is required. An item with value and max is drawn as a bar; it also takes unit
         and detail (a note on its row).
       Every kind takes title (the app's name is shown otherwise), note (a line at the bottom)
       and the states ok, warn and bad.
     A list shows as many items as the card holds and counts the rest.
3. source=page (your own HTML page), hosted one of two ways:
   - hosting=hearth, the default for html and static_path: pass inline html, or static_path
     (an .html file, a directory or a .zip), and Hearth hosts it under the existing app. The
     last 3 versions are kept.
   - hosting=app: the app's own service serves /hearth/widget/<name>. Service and static
     apps only; a link app cannot.
   Either way Hearth shows the page at /w/<app_id>/<name>?size=&device=&mode=, in a sandboxed
   iframe (sandbox="allow-scripts", no same-origin access).
   - Non-interactive on home screen: home card iframes have outer pointer-events: none, so
     clicking anywhere on the card opens the app and buttons/links/forms inside the card
     NEVER receive click events. Home widgets are display-only; for interactive pages,
     register a preview page with as_preview: true (--as-preview).
   - Multi-file packages: GET /w/{app_id}/{name}/{path...} serves regular files inside the
     active version directory (blocking path traversal), and Hearth injects
     <base href="/w/{app_id}/{name}/"> into hosted HTML entries automatically. Local
     stylesheets, scripts, fonts and images in a multi-file directory or .zip package can be
     referenced directly by relative paths (served from /w/{app_id}/{name}/<path> for the
     current version).
   - Hearth injects /w/_kit/kit.css: the theme's colour tokens as CSS variables (--t1, --t2
     and --t3 for text, --accent, --ok / --warn / --bad for states, --card-2 / --line-2 /
     --track for surfaces and lines, --scrim / --plate over images), --font, --pad and --hero,
     and the classes .w .wh .mini .meta .hero .capn .foot .bar .stats .spark .list .row .x .m
     .ai .chip .cnt .cells. html and body fill the frame and are set to overflow: hidden.
     Kit class quick reference (no need to inspect kit.css):
       .w              full-height flex column container with padding: var(--pad)
       .wh             header row (flex centered, 12px, --t2); put right-aligned subtext in .meta (--t3)
       .hero           large primary metric (font-size: var(--hero)); put unit in <small>
       .capn           caption line below hero (--t2)
       .bar + <b>      progress bar track and accent fill
       .list + .row    compact list rows; right-aligned row value in .m
       .foot           bottom footer (margin-top: auto, sticks to bottom)
       .chip / .stats  status badge chip and secondary stat grid
   - mode is light, dark or night (the theme's system setting, resolved) and device is
     desktop, tablet or phone. The page loads again whenever either changes and every refresh
     seconds while it is on screen; it is not loaded while it is off screen.
   - The canvas and scaling. source=page widgets (both Hearth-hosted and app-hosted) are laid
     out on a fixed logical canvas: s 212x212, m 436x212, l 436x436, xl 884x436 (and 436x436
     when xl degrades to l on a phone). Hearth's static check also judges a page against this
     logical canvas, taking the largest size the widget declares. When a card is smaller than
     its logical canvas, the home screen and preview frame shrink the iframe uniformly by
     k = min(1, cardWidth / canvasWidth, cardHeight / canvasHeight)
     (transform: scale(k), transform-origin: 0 0) with an expanded internal layout box
     (cardWidth / k × cardHeight / k) so it fills the card with zero clipping; cards at or above the logical canvas render
     natively at 1:1 (width: 100%; height: 100%). Lay the page out to fill the logical canvas
     responsively (width: 100% or flex, and flex: 1; min-height: 0 for height) rather than
     fixed pixel dimensions, and keep key text padded with var(--pad).

Dry runs
Every write takes a dry run (CLI --dry-run, MCP dry_run, REST "dry_run": true) and goes the
same way as the write: the same checks, on the same inputs, a Hearth-hosted page installed
and taken away again. What would stop the write stops the dry run with the same error. The
answer carries plan: the change it would record — kind, target, summary, no_change, and the
target before and after. plan.after is every field the write would store, the integrations
(with their key_hint, never a key) and the preview address included; the result alone does
not carry all of it. Read plan.after to see exactly what you are about to write. With the
CLI, plan is in the --json output.

`,
	},
	{
		topic: "checks",
		title: "## Checks on a page Hearth hosts (Hearth)",
		body: `Checks on a page Hearth hosts
When a Hearth-hosted page (html or static_path) is installed, on a dry run too, Hearth reads
it and warns. A warning never blocks: the page is registered all the same, and each finding
is one line of the result's warnings:
  lint <code> @ <file>:<line>：<message>。怎么改：<fix_hint>
message and fix_hint are Chinese, written for whoever made the page: do what fix_hint says
and register the page again. A clean page adds no line; at most 50 lines come back and a
last line says how many more there are.
- hardcoded_color   a colour written out: #fff, #ff6600, rgb(), rgba(), hsl(), oklch(), in a
                    stylesheet, a style attribute, a custom property or an SVG colour
                    attribute. Not reported: anything inside var(), named colours like white,
                    transparent, currentColor, or color-mix(in oklch, var(--accent) 18%, transparent).
                    Use var(--card-2), var(--line-2) or color-mix() for translucent tints.
- oversize_width    width or min-width is a fixed px value past the canvas width.
- oversize_height   height or min-height is a fixed px value past the canvas height.
- scrollbar         overflow, overflow-x or overflow-y is auto or scroll: a card does not
                    scroll.
- external_font     a font file loaded from another origin (@font-face src, link as="font").
- external_resource a stylesheet, script or file loaded from another origin: @import, a link
                    href, a script src, url() in CSS. //host/… counts as another origin.
- idle_animation    an animation with infinite, or animation-iteration-count: infinite.
- card_interactive  a button, input, select, textarea or form inside a home-screen card,
                    which takes no clicks (the card sits behind pointer-events: none). A
                    preview page may have read-only controls; a write action is a link that
                    opens the app.
What fix_hint asks for: colours from the kit's tokens (the list is above), the width
following the card, the height given to flex or content cut, no external-origin files (use
the kit's font stack, inline styles/scripts, or relative paths to files in the package),
an animation played a finite number of times, and no interactive control on a card. For external_font and external_resource, local
stylesheets, scripts, fonts and images in a multi-file directory or .zip package can be
placed next to the entry page and referenced by relative paths (served from
/w/{app_id}/{name}/<path> for the active version), or kept inline.
Templates, page regions and pages the app hosts itself are not checked. A call that only
changes sizes or refresh sends no page, so it does not check again.

What browsers measure
Hearth automatically injects /w/_kit/kit.js into HTML responses under /w/ (Hearth-hosted
pages, app-hosted pages, and structured templates); embed page regions are neither injected
nor measured. When the page finishes loading and whenever its size changes, the script
measures scrollWidth - clientWidth (overflow_x) and scrollHeight - clientHeight (overflow_y)
on documentElement / body as well as whether the page is blank (empty), and sends them to
the host frame via postMessage (type: "hearth:widget-report"). After verifying the origin,
the host attaches the rendered size, three-tier device (desktop / tablet / phone) and outer
viewport dimensions, and posts to POST /api/apps/{id}/widgets/{name}/reports (reported
immediately on first load, then throttled to at most once per minute per widget on later
changes). Results appear in app_context under widget_reports (the latest report per size and
device) and in task_check's measurement lines. While a measurement is still "none", run
hearth widget shoot or ask the user to look at the home screen; a report marked stale is of a
page version that is gone.

Completion checklist (for page and template widgets)
1. widget_set returns status: "applied" with zero lint warnings (if any appear, follow fix_hint and re-submit).
2. Run hearth task check <app_id> <name> (MCP task_check) and read its verdict: one PASS / FAIL / PENDING line each for the page's lint,
   the hosted page, the integration key state and what browsers measured. The task is done when the summary is PASS, or when only
   「等待密钥」「等待实测」are left - a key and a browser measurement are the user's to supply. Do not curl the preview address yourself;
   task check has already asked the hosted page for you.
3. For a real rendering with overflow numbers and a screenshot, run widget_shoot (MCP) or hearth widget shoot (CLI); its measurement counts for the check.
4. Reply to the user with the change_id (for rollback), widget name and preview_url.

`,
	},
	{
		topic: "preview",
		title: "## The interactive preview (Hearth)",
		body: `
Space on an app's block opens its interactive preview, and Settings › 应用 has a
「预览」section for it. What it loads is the app's preview address (app.preview_url).
You can read it, look at whether its page can be embedded, and set it.

- Read: app_context.preview (hearth app context <id> --json) and the prompt's
  「预览」line. preview.source says where the page comes from:
      default   no address. Nothing is framed: the space bar shows the app card, or
                the page of the app's largest widget that is not a page region
                (preview.shows card | widget). preview.hosted_pages lists the pages
                hosted for the preview alone that are not the preview address.
      external  an http(s) address outside Hearth, preview.url.
      hosted    a page Hearth hosts for the app, /w/<app_id>/<name> (preview.widget;
                preview.missing is true when that page is no longer registered).
  preview.orientation is auto | portrait | landscape.
  Two fields are called preview_url: widget_set's result carries the address of the
  page it just installed, which task_check verifies for you; the app's preview
  address is app.preview_url, app_context.preview.
- Can it be embedded? Only a look at the page says: app_preview_check (hearth app
  preview-check <id> [--from <origin>] [--json]) asks the page for its response
  headers, as the embed check of a page region does. With no preview address it looks
  at the app's own page, which is what decides between pointing the preview at it
  and hosting a page. reason is ok | x_frame_options | frame_ancestors | unreachable
  | invalid_url | missing | no_address; unreachable is no verdict (the page was not
  reached from this machine, or went on to another address). A page whose
  frame-ancestors names hosts admits the preview only from one of them: pass where
  the home screen is opened with from (http://<host>:<port>, repeatable; settings_get
  says where it is served). An HTTP address never shows on an HTTPS-opened home
  screen, the browser blocks it: use HTTPS.
- Set: app_set_meta preview_url and preview_orientation (hearth app meta <id>
  --preview-url <url> --preview-orientation auto|portrait|landscape); preview_url ""
  puts the default preview back. For Hearth-managed local services or static apps, always set
  preview_url to local_url (http://127.0.0.1:<port>/ or a subpath) — never hardcode lan_url or
  remote_url, because Hearth rewrites local_url dynamically for LAN HTTP and Tailscale HTTPS.
  If the app uses --no-expose, register a same-origin preview with widget_set as_preview=true
  (/w/<app_id>/preview) instead. A page the server saw refuse to be framed is not
  kept (preview_not_embeddable, with a fix_hint). A page whose frame-ancestors names
  hosts is kept only when asked from one of them: pass the origin the home screen is
  opened at with preview_from (hearth app meta --preview-from <origin>, repeatable),
  as app_preview_check takes from; the settings page knows its own address. widget_set
  with as_preview registers a hosted page and points the preview at it in one call.

`,
	},
	{
		topic: "official",
		title: "## Official apps (Hearth)",
		body: `
Hearth ships two apps of its own, of kind builtin: system (机器状态, the state of this
machine) and containers (容器, its Docker containers). Both are read-only: they cannot be
deleted, exposed on the tailnet or given an access port, and their cards show nothing to
start or stop a container with.
- Their own size pages ship inside Hearth (hosting=builtin) and cannot be replaced or
  removed; another widget may be attached next to them with widget_set, under its own
  name and in a size they leave free.
- Their data is read from GET /apps/<id>/api/metrics: read-only, no key, a fresh answer
  every time. A card may read it too: the answer is allowed from any origin. The values
  are this machine's; a page shows them as text and never as markup.
- Each opens in its own full page at /apps/<id>/, of Hearth's own origin.
- On a machine that is not Linux both say metrics_unsupported: that is the machine, not
  a fault to fix.

`,
	},
	{
		topic: "tasks",
		title: "## Agent tasks (Hearth)",
		body: `
When the user asks for a widget or an interactive preview on an app, do not
start from this document: run hearth task open <app_id> --task widget|preview|adapt
[--size s|m|l|xl] (MCP task_open) and follow the steps it returns. The briefing
carries the app's live facts, the data-channel rules and paste-ready commands
for exactly this task.

- hearth widget scaffold --size <s> (MCP widget_scaffold) prints a starting page
  that passes every lint check of that size; edit structure and fields on it.
- hearth task check <app_id> <name> (MCP task_check) is the acceptance gate:
  lint, the hosted page, the key state and the measurements, one PASS / FAIL /
  PENDING line each; the CLI exits non-zero on FAIL.
- hearth widget shoot <app_id> <name> (MCP widget_shoot) renders the page in this
  machine's Chrome/Chromium, saves PNG screenshots, and stores the measurement,
  which turns the check's measurement line into PASS.
A task is finished when task_check says PASS, or when only「等待密钥」「等待实测」
are left: a key you do not have is the user's to fill in, and a measurement is yours to
take with widget_shoot (the user's only when the machine has no Chrome). Never create a
new app to host a widget. Keys are write-only: a key the user already gave you goes in
through app_set_meta / app_add_link / app_publish (CLI --integration-key /
--integration-key-env), never into a page, a URL or your reply; you can neither read nor
clear a saved key.
`,
	},
	{
		topic: "integrations",
		title: "## Integrations (Hearth)",
		body: `
When an app reads data from another service, host CLI/script, or local file, declare it via
app_set_meta / app_add_link / app_publish:
- kind="api" (default when omitted): HTTP API with optional auth_kind (none|bearer|header|query)
  and auth_name for header|query (e.g. X-Api-Key or t).
- kind="cli": host CLI tool or script (set target="yt-dlp" or "~/scripts/backup.sh"; no url/auth/key).
- kind="local": local file, SQLite DB, socket, or timer path (set target="/var/lib/app/state.db"; no url/auth/key).
CLI syntax: hearth app meta <id> / hearth app add / hearth app publish --integration
'<name>|<url>|<what it reads>|<auth_kind>|<auth_name>' (last two optional) or
'<name>|cli:<command>[|<note>]' or '<name>|local:<path>[|<note>]',
or let the user configure entries in Hearth Settings › 应用详情 › 数据来源与集成.
Register the systemd unit name (if any) via service_unit (--service-unit).
- Write-only API keys (kind="api" only): if you already know the API key (e.g. from the user or a local config),
  you may pass it directly via integration.key in MCP (app_add_link / app_set_meta) or
  --integration-key / --integration-key-env in CLI. Secrets are stored server-side only (masked
  as key_hint), never logged, never stored in snapshots/prompts, and never readable in plaintext.
  Agents cannot clear or delete existing saved keys (param_not_agent_writable).
- Never embed API keys into HTML or URLs.
- To inspect response schemas while building a widget or interactive preview, call MCP tool
  app_api_get (or hearth app api <app_id> <name> <path>).
- Proxy routes & sandbox CORS (kind="api" only): GET /api/apps/<app_id>/integrations/<name>/proxy and
  GET /api/apps/<app_id>/integrations/<name>/proxy/<path> (read-only GET/HEAD/OPTIONS, query
  params forwarded; URL-encode <name> if needed; cli and local sources cannot be proxied). The proxy allows both same-origin and
  sandboxed iframe Origin: null (returning Access-Control-Allow-Origin: null), so inside any
  Hearth-hosted widget or preview HTML page (/w/<app_id>/<name>), call
  GET /api/apps/<app_id>/integrations/<name>/proxy/<path> directly via fetch() with no
  credentials or custom auth headers; Hearth injects the stored secret server-side.
- To host a custom interactive preview page for an app that cannot be embedded directly due to
  login walls, register a Hearth-hosted source=page widget (e.g. name="preview") with
  as_preview: true (sizes may be empty for preview-only pages), which serves it at
  /w/<app_id>/<name> and sets app.preview_url automatically.

Add --json to any command for machine-readable output. Errors include a
fix_hint field telling you what to change.
`,
	},
}

// agentDocsFooter closes every output, one topic's or the whole document.
const agentDocsFooter = `
Add --json to any command for machine-readable output. Errors include a
fix_hint field telling you what to change.
`

// agentDocsAll is the whole documentation, sections in order.
func agentDocsAll() string {
	var b strings.Builder
	for _, s := range agentDocSections {
		b.WriteString(s.title + "\n" + s.body)
	}
	b.WriteString(agentDocsFooter)
	return b.String()
}

// agentDocsTopic prints one section by its --topic name; false when there is
// no such topic.
func agentDocsTopic(topic string) (string, bool) {
	for _, s := range agentDocSections {
		if s.topic == topic {
			var b strings.Builder
			b.WriteString(s.title + "\n" + s.body)
			b.WriteString(agentDocsFooter)
			return b.String(), true
		}
	}
	return "", false
}

// agentDocTopics lists all valid --topic names in section order.
func agentDocTopics() []string {
	out := make([]string, len(agentDocSections))
	for i, s := range agentDocSections {
		out[i] = s.topic
	}
	return out
}

// agentDocsFor fills the docs with what this machine's hearth serve is: the
// addresses it recorded when it started, else the ones this process is
// configured with, and the tailnet address it wrote for itself, if any. A
// data directory that does not exist yet is not created just to print
// documentation. An unknown non-empty topic returns an invalid_argument error.
func agentDocsFor(ctx context.Context, cfg config.Config, topic string) (string, error) {
	var text string
	if topic == "" {
		text = agentDocsAll()
	} else {
		var ok bool
		text, ok = agentDocsTopic(topic)
		if !ok {
			valid := strings.Join(agentDocTopics(), ", ")
			return "", herr.New("invalid_argument", fmt.Sprintf("unknown topic %q (valid: %s)", topic, valid),
				"use one of: "+valid)
		}
	}
	listen, remote := cfg.Listen, ""
	if _, err := os.Stat(cfg.DBPath()); err == nil {
		if st, err := store.Open(ctx, cfg.DataDir); err == nil {
			if v, ok, err := st.GetSetting(ctx, service.SettingServerListen); err == nil && ok && v != "" {
				listen = v
			}
			remote = service.RemoteSelfURL(ctx, st)
			_ = st.Close()
		}
	}
	// The real lookups: the docs name the address devices on the LAN use.
	sys := discover.System{}
	a := service.AddressesOf(listen, sys.LANIPv4, func() string {
		host, _ := os.Hostname()
		return host
	})
	remoteNote := "Hearth is not on the tailnet: Tailscale is not set up on this machine, or this user is not its operator. Everything works on the LAN."
	if remote != "" {
		remoteNote = "Hearth's own remote address, over Tailscale: " + remote
	}
	r := strings.NewReplacer(
		"<hearth>", a.Base(),
		"<hearth-local>", "http://"+a.Host,
		"<hearth-remote-note>", remoteNote,
	)
	return r.Replace(text), nil
}
