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
		title: "## 在本机发布网页应用（Hearth）",
		body: `
本机运行着 Hearth（个人主屏与应用运行底座）。在本机开发个人网页或小型服务时，请统一托管到 Hearth：

1. 带后端的服务只绑定回环地址 127.0.0.1 的空闲端口（严禁监听 0.0.0.0）。
2. 注册为宿主机 systemd 服务，确保重启后自动恢复运行。
3. 执行一次发布命令登记应用：

       hearth app publish --name "<显示名称>" --id <slug> --port <port> --agent <agent名> --workdir <代码目录> [--service-unit <单元名>] [--notify-note "<通知说明>"]

   Hearth 会校验回环监听状态，并为应用分配专属局域网访问端口（8500–8599，反向代理到该回环端口），输出：
   - lan_url：同局域网手机与电脑可直接访问的 HTTP 地址（http://<主机>:8500-8599/）
   - remote_url：经 Tailscale 分配的远程 HTTPS 地址（仅在已配置 Tailscale 时出现；未配置时局域网照常可用）
   - notify_key：该应用专属的通知发送密钥（仅显示一次，请写入应用环境变量）
   若应用是无后端的纯静态页面（单个 .html、目录或 .zip），直接交由 Hearth 托管：
   hearth app publish --name "<显示名称>" --static <宿主机路径> [--entry index.html] --agent <agent名>
   使用相同 --id 再次发布会自动生成新版本（保留最近 3 个版本）。
   --workdir 为应用在本机的源码或运行绝对路径（支持 ~ 展开）：service 填源码目录；static 填发布源所在目录（非 Hearth 托管副本）；link（含发现采纳服务）填进程工作目录或 Docker Compose 项目目录（勿填容器内路径，外部主机或公网站点不填）。也可事后通过 hearth app meta <id> --workdir <dir>（MCP app_set_meta 的 workdir）补登。
4. 向用户汇报 lan_url（及 remote_url，若有）。切勿自行执行 tailscale serve。
5. 自建应用的交互预览地址：通过 app_set_meta 或 hearth app meta <id> --preview-url http://127.0.0.1:<port>/ 将 preview_url 设为本机回环地址 local_url（严禁写死 lan_url 或 remote_url，Hearth 会按局域网 HTTP 与 Tailscale HTTPS 动态重写）。若发布时加了 --no-expose，改用 widget_set（as_preview=true）托管同源预览页（/w/<app_id>/preview）。
6. 下线应用：hearth app unpublish <slug>（加 --dry-run 可预览将移除的条目而不实际执行）。

应用发布不依赖 Tailscale。当宿主机已连接 Tailscale 且运行 Hearth 的用户已设为 operator（sudo tailscale set --operator=$USER）时，hearth serve 会在 1 分钟内自动将 Hearth 自身及已发布应用同步到 tailnet（带 --no-expose 的应用除外）。<hearth-remote-note>

`,
	},
	{
		topic: "notify",
		title: "## 发送通知与有状态提醒（Hearth）",
		body: `
切勿直接请求 Bark 官方服务器（api.day.app）。所有通知统一发往 Hearth，由 Hearth 统一执行夜间免打扰降级、历史留档、幂等去重与点击深链跳转。

在 Hearth 宿主机本机上优先使用 CLI（无需手动拼接密钥，自动转发给本机运行中的 hearth serve）：

    hearth notify send --app <slug> --title "<简短标题>" --body "<正文详情>" --url "/?renew=1" --dedupe-key "<幂等键>"

在容器、脚本或任意 HTTP 客户端中使用应用的 notify_key 发送：

    curl -s -X POST <hearth>/api/notify \
      -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" -H "Content-Type: application/json" \
      -d '{"title":"<简短标题>","body":"<正文详情>","level":"active","url":"/?renew=1","dedupe_key":"<幂等键>"}'

- 地址说明：<hearth> 为 Hearth 的可访问基地址；在宿主机本机内部也可直接请求 <hearth-local>。运行在用户浏览器端的代码必须使用 <hearth>（当 Hearth 监听局域网时即为局域网地址，其他设备才能访问）。
- HEARTH_NOTIFY_KEY：由 hearth app publish 输出；发现采纳或手动添加的链接应用尚未签发密钥时，可通过 MCP app_notify_key 或 hearth app rotate-key <slug> 签发。
- level（通知级别）：passive、active（默认）、timeSensitive、critical。请勿在应用内重复实现免打扰时间窗，Hearth 会在免打扰时段自动将非静默通知降级并在时段结束后汇总。
- dedupe_key（幂等去重）：可选幂等键（≤ 128 字符），配合 dedupe_window（秒，默认 86400）防止定时巡检重复刷屏。仅成功送达或等待重试的通知占用该键；投递全部失败、应用静音或尚未配置推送设备时不会锁死该键，修复后可同键重发。
- url（点击跳转路径）：优先传相对路径（如 "/?renew=1"），Hearth 会按访问端自动拼接为局域网或 Tailscale 地址；切勿写死 127.0.0.1。
- notify_note（通知说明）：在发布或修改元信息时通过 --notify-note 登记一句 ≤ 120 字的触发规则说明，方便用户在「设置 › 通知」中查看。
- 有状态提醒微应用范式：严禁用浏览器 localStorage 保存跨设备提醒状态。带提醒功能的小工具统一做成本机 127.0.0.1 轻量守护服务（共享本地 JSON/SQLite 文件 + /api/hearth/summary 模板接口 + 同进程定时检查）；仅对无自建后端的第三方服务使用宿主机 systemd --user 的 hearth-watch-<app_id>.timer（严禁在远程客户端电脑上创建定时任务）。状态更新后调用 POST <hearth-local>/api/apps/<slug>/widgets/refresh（或 hearth app widget refresh <slug>）立即刷新主屏卡片。
- 无推送设备兜底：若用户尚未配置 Web Push 或 Bark 设备，通知仍会记入主屏右上角铃铛并返回 no_outlet=true（可提示用户前往「设置 › 通知」绑定设备）。
- 存量 Bark 脚本兼容迁移：仅用于旧脚本迁移——保留原请求格式不变，将推送服务器改为 <hearth>/bark，设备 key 替换为应用的 notify_key 即可。

`,
	},
	{
		topic: "layout",
		title: "## 主屏布局、外观与工具总览（Hearth）",
		body: `
每个应用都可以放置在 Hearth 主屏上并切换显示尺寸。可通过 MCP 工具或同名 CLI 命令管理（CLI 加 --json 输出结构化 JSON，写操作加 --dry-run 预览变更计划）：

- ui_spec                  hearth ui spec                       读取卡片尺寸、网格规格、主题参数范围与内置配色（修改外观或布局前先读）
- app_list                 hearth app list [--json]             列出全部应用及其已声明的组件与集成
- app_context              hearth app context <id> [--prompt]   读取单个应用的组件、各布局落位、预览状态、实测报告与提示词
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
- app_set_meta             hearth app meta <id> --name --description --url --local-url --remote-url --workdir --service-unit --notify-note --integration '<name>|<url>|<note>|<auth_kind>|<auth_name>' [--integration-key '<name>=<secret>' | --integration-key-env '<name>=<ENV>'] --preview-url <url|""> [--preview-orientation auto|portrait|landscape] [--preview-from <origin>]   （不再用于声明组件；Agent 仅在已知密钥时可只写式传入或更新密钥，严禁清除已有密钥）
- app_add_link             hearth app add --name <n> (--url <u> | --local-url <u> | --remote-url <u>) [--preview-url <u>] [--preview-orientation auto|portrait|landscape] [--integration ...] [--integration-key ...]
- app_expose               hearth app expose <id>
- widget_set / _remove     hearth app widget set <id> <name> --source embed|template|page --sizes s,m [--refresh 300] [--file ./w.html] [--hosting hearth|app] [--place-size m] [--as-preview] --agent <name> [--dry-run] [--json] / rm <id> <name>
- widget_clear_crop        hearth app widget clear-crop <id> <name> --size s|m|l|xl
- app_preview_check        hearth app preview-check <id> [--from <origin>] [--json]   检查交互预览目标页是否允许被嵌入
- candidates_list / discover_scan / candidate_adopt   hearth discover list / scan / adopt <candidate-id>
- doctor                   hearth doctor
- settings_get / settings_set   hearth settings get / set --display-name <n> --favicon <ref>

核心约定：
- 严禁为挂载组件而通过 app_publish 或 app_add_link 新建重复应用（重复端口或 URL 会被服务端拦截）；请直接在已有 app_id 上调用 widget_set（支持全部应用类型，含发现采纳与手动链接应用）。
- 四套独立布局：desktop-horizontal（默认）、desktop-vertical、phone-vertical、phone-horizontal。支持顺序排布（index / before / after）与 2D 网格坐标定位（--at x,y）；平板竖屏复用 desktop-vertical 并按 8 列装箱，手机横屏为 8 列 × 4 行，尺寸为 icon、s、m、l、xl（手机端 xl 自动降为 l），具体网格参数以 hearth ui spec 为准。
- 主题权限边界：参数范围见 hearth ui spec（如圆角 8–32、间距 8–24）。Agent 可修改 scheme、neutral、card、radius、gap 与 mode（light / dark / night / system；其中 night 为手动纯黑模式，仅在用户明确要求时切换）；icons、flow 与 band_rows 仅限用户本人修改。
- 写入即时生效与审计回滚：每次装修类写入均立即生效并生成变更记录，请将返回的 change_id 告知用户以便随时撤销（hearth change revert <change_id>）。所有 MCP 写工具须传 agent 参数，所有 CLI 写命令须传 --agent 参数（格式 [a-z0-9._-]{1,32}；app_publish 中记录为应用 owner，旧旗标 --owner 为同义兼容）。
- 错误处理：所有错误均携带 code、message 与 fix_hint；请按 fix_hint 修正参数或停下询问用户，切勿盲目循环重试。

`,
	},
	{
		topic: "widgets",
		title: "## 主屏多尺寸组件规范（Hearth）",
		body: `
任何类型的应用（service、link、发现采纳服务、static、builtin）均可挂载 S、M、L、XL 四档尺寸组件。登记或更新统一使用 widget_set（CLI：hearth app widget set <app_id> <name> ...），移除使用 widget_remove（hearth app widget rm <app_id> <name>），查看状态使用 app_context；传入 --place-size / place_size 可在同一调用中同步调整主屏卡片尺寸。app_set_meta 与 hearth app meta 已不再接受组件声明（传入 widgets 会直接报错）。

通用声明规则：
- 组件名匹配 [a-z0-9][a-z0-9-]{0,31}；尺寸取自 s, m, l, xl，同一应用的每个尺寸最多归属一个组件，单个应用最多声明 8 个组件。
- refresh（刷新周期，秒）：0（不自动重载）或 60–86400（按天刷新为 86400）。
- 整份声明替换：每次调用 widget_set 都会完整替换该组件声明，请完整重传需保留的 source、sizes、refresh 及对应来源字段。Hearth 仅自动保留两项状态：embed 地址未变时用户已框选的裁剪区，以及未重传 html / static_path 时已安装的 Hearth 托管页面文件。

组件共有三种来源（B 结构化模板与 C 自由组件页由 Agent 按需求选用；A 页面区域裁剪由用户在界面框选）：

1. source=embed（已有网页区域裁剪）：Agent 仅负责登记目标地址（url）与尺寸（sizes），裁剪坐标不由 Agent 设定：
   - 裁剪区由用户在 Hearth 界面内框选（交互预览底栏「为主屏卡片框选区域」，或设置 › 应用详情 ›「框选已有页面区域」/「重新框选」），每个尺寸独立保存一份裁剪区。
   - 用户首次在无组件尺寸上保存框选时，Hearth 自动创建名为 region-<size>（重名时顺延如 region-m-2）的组件。
   - 已框选尺寸在主屏卡片上展示对应区域，未框选尺寸回退为放大图标。卡片整体不可点击（包含底部 16px 更新时间条，点击卡片任意位置均直接打开应用）。
   - 若目标页设置 X-Frame-Options 或 frame-ancestors 禁止嵌入、在 HTTPS 主屏下加载 HTTP 页面触发混合内容拦截，或超过 15 秒未加载完成，卡片会显示提示与「打开应用」入口。若同时登记了 HTTPS 的 embed.remote_url，通过 HTTPS 打开主屏时会自动优先加载 embed.remote_url 以规避混合内容拦截；被禁嵌的服务请改用 template 或 page 组件。
   - Agent 严禁猜测或传入裁剪坐标；如需清除错误框选，调用 widget_clear_crop（hearth app widget clear-crop <app_id> <name> --size <size>）。
   - 修改 sizes 或 refresh 会保留原裁剪区；修改 url（或置空 url 且与应用自身地址不同）会清空已有裁剪并返回告警「嵌入地址变了，已有的框选不再保留」。
   - preview_only: true 表示仅在预览中使用，不在主屏卡片展示；指向 Hearth 自身监听端口的地址会被拒绝（embed_self_forbidden）。
   - 已框选尺寸可在 app_context 中读取（提示词「显示尺寸」行末尾标注如「已框选 s、m」，结构化数据位于 app.widgets[].embed.crops）。

2. source=template（结构化模板，服务端拉取渲染，零 HTML）：选择 template_kind（metric | list | status）并配置无鉴权 JSON 接口 data_url。
   - hearth serve 启动时立即拉取一次 data_url，之后按 refresh 秒定时拉取（refresh 为 0 时仅启动拉取一次）。请求由宿主机发起（支持 127.0.0.1），须为 http(s) 绝对地址、响应 ≤ 256 KiB 的合法 JSON、URL 不得携带密钥且不跟随 3xx 重定向。拉取失败后按 15 秒起指数退避至最多 5 分钟（不超过 refresh）重试。
   - 缺数据或异常时的卡片降级表现：
       未配置 data_url             显示「暂无数据」并说明未配置数据接口
       首次尚未拉取或到期拉取中    显示骨架屏，12 秒后自动重载
       首次拉取失败（无历史缓存）  显示「暂时取不到数据」与原因，60 秒后自动重载
       已有缓存但后续刷新失败      保留旧数据，表头标注「更新失败 · <time>」
       JSON 缺少该模板必填字段     显示「暂无数据」并指出缺失项
   - 渲染路径同样位于 /w/<app_id>/<name>?size=&device=&mode=。桌面与平板端 xl 卡片采用宽屏双栏版式（metric 双栏、list 双栏、status 左主条右列表），仅手机端 xl 按 l 版式渲染。
   - JSON 数据格式契约（字段只增不删改，多余字段自动忽略）：
       metric {"label":"…","value":"12","unit":"天","caption":"…","progress":0.8}
         必填 value（字符串或数值）；可选 progress（0–1）、badge {"text","state"}、stats [{"label","value","unit"}]（M 最多 2 项、L 最多 4 项）及 note。
       list   {"items":[{"title":"…","meta":"…","image":"https://…"}]}
         必填 items；image 仅在 L 尺寸展示且须为绝对 http(s) 地址；单条还支持 tag 与 state，超出卡片高度的条目自动折叠计数。
       status {"title":"…","states":[{"label":"…","state":"ok|warn|bad"}]}
         必填 states；同时提供 value 与 max 时渲染为进度条，另支持 unit 与 detail。
       三种模板均支持顶层 title（缺省取应用名）、note（底栏说明）与状态值 ok / warn / bad。

3. source=page（自由 HTML 组件页），支持两种托管方式：
   - hosting=hearth（传入 html 或 static_path 时的默认方式）：传入内联 HTML，或宿主机上的 .html 文件、目录、.zip 绝对路径，由 Hearth 托管并保留最近 3 个版本。
   - hosting=app：由应用自身服务在 /hearth/widget/<name> 提供（仅限 service 与 static 应用，link 应用不支持）。
   页面通过 /w/<app_id>/<name>?size=&device=&mode= 在沙箱 iframe（sandbox="allow-scripts"，无同源权限）中渲染：
   - 主屏只读限制：主屏卡片 iframe 外层带有 pointer-events: none，点击卡片任意位置均直接打开应用，卡内按钮、表单与链接永远收不到点击；需要交互请使用 as_preview: true（--as-preview）登记交互预览页。
   - 多文件资源包：GET /w/{app_id}/{name}/{path...} 安全提供当前版本包内的常规静态文件（拦截路径穿越），Hearth 会自动向入口 HTML 注入 <base href="/w/{app_id}/{name}/">，包内本地样式、脚本、字体与图片可直接用相对路径引用（对应 /w/{app_id}/{name}/<path>）。
   - 样式套件注入（Kit class quick reference）：Hearth 自动注入 /w/_kit/kit.css，提供主题颜色变量（文字 --t1, --t2, --t3；强调 --accent, --accent-soft, --on-accent；状态 --ok / --warn / --bad；面与线 --card-2 / --line / --line-2 / --track；图片遮罩 --scrim / --plate）、排版变量 --font, --pad and --hero 与圆角变量 --r，以及预置类 .w .wh .mini .meta .hero .capn .foot .bar .stats .spark .list .row .x .m .ai .chip .cnt .cells（及扩展类 .lead .kpis .kpi .panel .split .dot .skel）。以上均为可选原语（可用、可改、可不用），自定义类名与样式只需使用 kit 变量；html 与 body 默认占满画框且 overflow: hidden：
       .w              占满高度的纵向 flex 容器（padding: var(--pad)）
       .wh             12px 顶栏（flex 居中，--t2），右侧副信息放 .meta（--t3）
       .hero           主数值焦点（font-size: var(--hero)），单位放 <small>
       .capn           主焦点下方说明行（--t2）
       .bar + <b>      进度条轨道与强调色填充条
       .list + .row    紧凑列表行，右侧对齐值放 .m
       .foot           贴底页脚（margin-top: auto）
       .chip / .stats  状态胶囊与次级指标网格
       .spark          走势区（高度 44%，内放 viewBox 自适应的 SVG）
       .cells          状态格阵（换行小方块，.cb 红 / .cw 黄）
       .cnt            小计数胶囊
   - 动态重绘与懒加载：mode 取 light / dark / night，device 取 desktop / tablet / phone；主题或设备档位切换时重新加载，卡片在视口内按 refresh 秒定时刷新，离开视口或后台隐藏时不加载。
   - 逻辑画布与等比缩放：source=page 组件按固定逻辑画布排版——s 212x212, m 436x212, l 436x436, xl 660x436（手机端 xl 降为 l 436x436）。当实际卡片小于逻辑画布时，主屏与预览容器按
     k = min(1, cardWidth / canvasWidth, cardHeight / canvasHeight)
     做等比缩放（transform: scale(k), transform-origin: 0 0），并将内部布局盒扩展为 cardWidth / k × cardHeight / k，确保完整铺满卡片且零裁切；卡片大于等于逻辑画布时按 1:1 原生铺满（width: 100%; height: 100%）。页面须使用响应式布局（width: 100% or flex，纵向弹性区设 flex: 1; min-height: 0）配合 var(--pad) 内边距，切勿写死外框像素尺寸。

试写预览（Dry Run）：
所有 UI 写接口均支持试写（CLI --dry-run、MCP dry_run、REST "dry_run": true），执行与正式写入完全一致的校验与临时安装，仅跳过最终落库。应答中的 plan 字段包含即将记录的变更摘要以及写入前后的完整状态快照（plan.after 含集成 key_hint 与 preview_url 等全部落库字段；CLI 模式下位于 --json 输出中）。

`,
	},
	{
		topic: "checks",
		title: "## 托管页静态检查与浏览器实测（Hearth）",
		body: `托管页静态检查（Static Lint）
每次安装 Hearth 托管组件页（html 或 static_path，含 dry_run 试写）时，服务端均会执行静态检查。静态检查只告警不拦截（体积超限除外：整包 ≤ 1 MiB、≤ 50 个文件、单文件 ≤ 256 KiB），每条问题作为返回结果 warnings 中的一行（最多返回 50 行）：
  lint <code> @ <file>:<line>：<message>。怎么改：<fix_hint>
规则码清单：
- hardcoded_color   硬编码颜色（#fff、#ff6600、rgb()、rgba()、hsl()、oklch()，含样式表、内联 style、自定义属性与 SVG 颜色属性）。var() 引用、transparent / currentColor 等关键字及 color-mix(in oklch, var(--accent) 18%, transparent) 合法放行。
- oversize_width    width 或 min-width 写了超出逻辑画布宽度的固定 px 值。
- oversize_height   height 或 min-height 写了超出逻辑画布高度的固定 px 值。
- scrollbar         卡片设置了 overflow / overflow-x / overflow-y 为 auto 或 scroll（主屏卡片禁止滚动条；仅预览页豁免）。
- external_font     从外部源加载字体文件（@font-face src、link as="font"）。
- external_resource 从外部源加载样式、脚本或资源（@import、link href、script src、CSS url()，含 //host/…）；多文件目录或 .zip 包内资源请用相对路径引用（由 /w/{app_id}/{name}/<path> 同源提供）或直接内联。
- idle_animation    存在 infinite 无限循环 CSS 动画。
- card_interactive  主屏卡片内包含 button、input、select、textarea 或 form（主屏外层为 pointer-events: none，无法接收点击；预览页允许只读交互控件，写操作用链接打开原应用）。
注：结构化模板（template）、页面裁剪（embed）与应用自托管页（hosting=app）不跑静态检查；仅修改 sizes 或 refresh 不重传页面文件时也不重复检查。

浏览器与无头渲染实测（Browser Measurement）
Hearth 会自动向 /w/ 下的 HTML 响应（Hearth 托管页、应用自托管页与结构化模板；embed 页面区域不注入也不测量）注入 /w/_kit/kit.js。页面加载完成及尺寸变化时，脚本测量 documentElement / body 的 scrollWidth - clientWidth (overflow_x)、scrollHeight - clientHeight (overflow_y) 以及是否空白（empty），经 postMessage (type: "hearth:widget-report") 发送给宿主窗口；宿主校验来源后附带尺寸、三档设备（desktop / tablet / phone）与外框视口写入 POST /api/apps/{id}/widgets/{name}/reports（首次加载立即上报，后续变更每组件每分钟最多节流上报一次）。最新结果展示在 app_context 的 widget_reports 及 task_check 的实测行中；早于当前页面版本安装时间的旧报告会标记为 stale。

交付验收清单（Completion Checklist，适用于 page 与 template 组件）
1. widget_set 返回 status: "applied" 且 warnings 中无 lint 告警（若有，按 fix_hint 修正后重新提交）。
2. 运行 widget_shoot（MCP）或 hearth widget shoot（CLI），通过本机无头 Chrome 真实渲染截图并自动写入实测报告。
3. 运行 hearth task check <app_id> <name>（MCP task_check）核验最终闸门：逐行检查 lint、托管页回环可达性、集成密钥状态与各尺寸实测结果。当汇总行为 PASS，或仅剩「等待密钥」「等待实测」（密钥需用户填写，无 Chrome 时实测需用户打开一次主屏）时任务即告完成；无需自行 curl 预览地址。
4. 向用户汇报 change_id（供随时回滚）、组件名与预览地址。

`,
	},
	{
		topic: "preview",
		title: "## 交互预览页规范（Hearth）",
		body: `
在主屏选中卡片按空格键（或右键「预览」、触屏浏览态长按）可呼出交互预览弹窗，对应「设置 › 应用详情 › 预览」中的 app.preview_url。

- 读取状态：查看 app_context.preview（hearth app context <id> --json）。preview.source 表示预览来源：
    default   未设置预览地址（不嵌入外部网页，空格预览默认放大展示应用卡片，或该应用最大尺寸的非 embed 组件页，由 preview.shows 标示 card | widget）；preview.hosted_pages 列出仅用于预览的托管页。
    external  外部 http(s) 地址（preview.url）。
    hosted    Hearth 为该应用托管的同源预览页 /w/<app_id>/<name>（preview.widget；该组件被移除时 preview.missing 为 true）。
  preview.orientation 取 auto | portrait | landscape。注意区分两个同名字段：widget_set 返回结果里的 preview_url 是刚安装的组件页路径（由 task_check 自动核验）；应用级交互预览地址是 app.preview_url（即 app_context.preview）。
- 嵌入可行性预检：调用 app_preview_check（hearth app preview-check <id> [--from <origin>] [--json]）请求目标页响应头判断能否嵌入（未设预览地址时默认检测应用自身页面，用于决定是直接指向原页面还是托管同源预览页）。返回 reason 取 ok | x_frame_options | frame_ancestors | unreachable | invalid_url | missing | no_address；其中 unreachable 不代表禁止嵌入（仅表示宿主机当前未连上或发生跨主机跳转）。若目标页 frame-ancestors 指定了白名单域名，可通过 --from / from 传入主屏实际打开的源地址（如 http://<host>:<port>，可重复；可从 settings_get 查看）。注意：通过 HTTPS 打开主屏时，浏览器会拦截任何 HTTP 预览页（混合内容），此时须使用 HTTPS 地址或同源托管预览页。
- 配置预览：通过 app_set_meta 的 preview_url 与 preview_orientation（hearth app meta <id> --preview-url <url> --preview-orientation auto|portrait|landscape）设置；传空串 "" 恢复默认预览。对于 Hearth 托管的本机服务或静态应用，preview_url 必须填本机回环地址 local_url（http://127.0.0.1:<port>/ 或子路径），严禁写死 lan_url 或 remote_url（Hearth 会动态重写适配局域网 HTTP 与 Tailscale HTTPS）；若应用启用了 --no-expose，请改用 widget_set 传入 as_preview=true 一步完成同源预览页托管与绑定（/w/<app_id>/preview）。若服务端探测确认目标页拒绝被嵌入，写入会被拦截并返回 preview_not_embeddable（附 fix_hint；带 frame-ancestors 白名单时同样支持传入 preview_from / --preview-from <origin>）。
- 宿主底栏扩展区（按需克制使用）：不要每次做预览页都使用，默认留空。仅当页面主体为全幅沉浸式内容（如相册/图库、视频/监控画面、地图、全幅图表或画布）且页内另加底栏会明显压缩展示面积或产生黑边时，才通过 kit.js 提供的 window.hearth.previewBar.set([{ id, label, active?, disabled?, title? }])、clear()、onAction(id => ...) 将少量全局操作放到宿主底栏（普通列表/看板放页面内，勿重复放「打开应用」「放大/还原」「关闭」）。最多 4 个按钮、纯文本文案 ≤ 12 字（固定高度 32px、宽度受限，启用该区域时宿主自动将系统按钮折叠为 ⋯ 菜单）。
- 动态画幅比例（按需克制使用）：不要每次都调用，默认保持自适应画幅。仅在全幅媒体/视频/监控/相册单图/画布等场景需要消除黑边时，调用 kit.js 提供的 window.hearth.preview.setAspect(w, h)（支持 (16, 9)、('16:9') 或 (naturalWidth, naturalHeight)），返回列表/网格时调用 window.hearth.preview.resetAspect() 恢复。宿主自动钳制比例在 0.5–2.4 并在桌面默认/放大视口内计算最大贴合尺寸（手机全屏下忽略）；普通列表/看板无需设置。

`,
	},
	{
		topic: "official",
		title: "## 内置官方应用（Hearth）",
		body: `
Hearth 二进制内置两个 kind=builtin 的官方应用：system（机器状态）与 containers（容器）。两者均为只读监控视图，不提供启停容器等宿主机写操作，不分配局域网代理端口，也不支持暴露到 tailnet（not_exposable）。
- 默认上屏与生命周期：未保存过布局的全新实例首次打开主屏时，默认放置「机器状态（L）」与「容器（M）」。官方应用与普通应用同构：可修改名称、说明、图标，可从主屏移除（留在「添加应用 › 官方」），也可删除（软删进入「添加应用 › 发现 · 未采纳」，可恢复；删除后重启 hearth serve 不会自动重建）。
- 组件扩展边界：官方应用出厂自带的组件页标记为 hosting=builtin，支持像普通组件一样修改或移除，也可通过 widget_set 为其挂载新组件；但非二进制出厂的外部页面冒用 hosting=builtin 会被拒绝（widget_builtin）。
- 数据与全页端点：单击官方应用卡片在同源新标签页打开全页 /apps/<id>/；实时指标来自只读无鉴权端点 GET /apps/<id>/api/metrics（带 Access-Control-Allow-Origin: *，自定义卡片也可直接读取，渲染时须作为纯文本处理）。在非 Linux 系统上该端点返回 501 metrics_unsupported，属正常平台边界而非故障。

`,
	},
	{
		topic: "tasks",
		title: "## Agent 任务闭环工具（Hearth）",
		body: `
当用户要求从零发布新应用，或为应用制作或修改主屏组件、交互预览页时，请勿从通读本文档开始，直接运行：
  hearth task open <ticket|app_id> [--task widget|preview|adapt|publish] [--size s|m|l|xl]（MCP：task_open）
并严格按返回的任务单步骤执行。界面复制的提示词携带 HT1-... 无状态任务票据（编码了任务类型、尺寸、实例指纹与 app_id），task open <ticket> 会自动校验实例并返回实时应用/宿主机事实、只读数据通道规则与可直接执行的命令清单；精简速查手册同步于 <DataDir>/docs/agent.md（hearth agent-docs --sync）。

- hearth widget scaffold [--task widget|preview] [--size <s>] [--app <id>]（MCP：widget_scaffold）：输出对应尺寸或预览画幅的 0 告警起步 HTML——仅含数据通道、占位态与空 <main>，不含预设版式，依真实数据在 <main> 内自行设计。
- hearth widget shoot <app_id> <name>（MCP：widget_shoot）：调用宿主机无头 Chrome/Chromium 真实渲染页面、保存亮/暗模式 PNG 截图，并将溢出与空白实测数据写回服务端（使 task_check 的实测项转为 PASS；无 Chrome 时返回 pending_browser）。
- hearth task check <app_id> <name>（MCP：task_check）：交付验收闸门，逐行输出静态检查（lint）、托管页回环响应、集成密钥状态与浏览器实测的 PASS / FAIL / PENDING 结论（CLI 在存在 FAIL 时返回非零退出码）。

当 task_check 汇总输出 PASS，或仅剩「等待密钥」「等待实测」时任务即完成（未知的密钥由用户填写；有 Chrome 时 Agent 须自行运行 widget_shoot 完成实测，仅在宿主机无 Chrome 时交由用户打开主屏完成测量）。严禁为挂组件新建应用；API 密钥一律只写不读（已知密钥经 app_set_meta / app_add_link / app_publish 或 CLI --integration-key / --integration-key-env 写入，严禁写入 HTML、URL 或对话回复，已存密钥不可读取也不可清除）。
`,
	},
	{
		topic: "integrations",
		title: "## 数据来源与只读代理集成（Hearth）",
		body: `
当应用需要读取外部服务接口、宿主机 CLI/脚本或本地数据文件时，通过 app_set_meta / app_add_link / app_publish 登记在 integrations 中：
- kind="api"（缺省默认值）：HTTP 接口，可选配置 auth_kind（none | bearer | header | query）及 auth_name（当 auth_kind 为 header 或 query 时指定请求头或查询参数名，如 X-Api-Key 或 token）。
- kind="cli"：宿主机命令行工具或脚本（填写 target="yt-dlp" 或 "~/scripts/backup.sh"，不可设 url、鉴权或密钥）。
- kind="local"：宿主机本地文件、SQLite 数据库、unix socket 或定时器路径（填写 target="/var/lib/app/state.db"，不可设 url、鉴权或密钥）。
CLI 登记语法：
  hearth app meta <id> / hearth app add / hearth app publish --integration '<name>|<url>|<用途说明>[|<auth_kind>|<auth_name>]'
  或 '<name>|cli:<命令>[|<用途说明>]' 或 '<name>|local:<路径>[|<用途说明>]'
（也可由用户在「设置 › 应用详情 › 数据来源与集成」中配置）；若有宿主机 systemd 服务单元，一并通过 service_unit（--service-unit）登记。

密钥与只读代理规范：
- 只写 API 密钥（仅限 kind="api"）：若用户已提供密钥或本机配置中可读到密钥，可通过 MCP 的 integration.key（app_add_link / app_set_meta / app_publish）或 CLI 的 --integration-key / --integration-key-env 只写式存入 Hearth。密钥独立保存在服务端（日常仅显示掩码 key_hint），不落日志、不进变更快照与提示词，全接口不可读回明文，且 Agent 不可清除或删除已存密钥（触发 param_not_agent_writable）。严禁将密钥硬编码进 HTML 或 URL。
- 接口结构探查：开发组件或预览页时，调用只读工具 app_api_get（或 hearth app api <app_id> <name> [path] [--query k=v]）经服务端代持凭据查看上游返回结构。
- 同源只读代理与沙箱跨域（仅限 kind="api"）：GET /api/apps/<app_id>/integrations/<name>/proxy 与 GET /api/apps/<app_id>/integrations/<name>/proxy/<path>（仅放行只读 GET / HEAD / OPTIONS，自动透传查询参数；<name> 含中文或空格时做 URL 编码；cli 与 local 类型不支持代理）。代理同时放行同源请求与沙箱 iframe 的 Origin: null（返回 Access-Control-Allow-Origin: null），因此在任何 Hearth 托管组件或预览页（/w/<app_id>/<name>）内直接用相对路径 fetch() 请求该代理即可，无需携带任何凭据或鉴权头，服务端会自动注入密钥。
- 登录墙应用的交互预览：对受登录墙或 X-Frame-Options 限制无法直接嵌入的应用，使用 widget_set 登记 source=page 且 as_preview: true（仅作预览时 sizes 可省略），一步托管至 /w/<app_id>/<name> 并自动设为 app.preview_url。
`,
	},
}

// agentDocsFooter closes every output, one topic's or the whole document.
const agentDocsFooter = `
提示：任意 CLI 命令均可加 --json 获取机器可读输出；所有错误均包含 fix_hint 字段指明修正方式。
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
	remoteNote := "当前 Hearth 尚未接入 tailnet（本机未配置 Tailscale，或当前用户尚未设为 operator），局域网内全部功能正常可用。"
	if remote != "" {
		remoteNote = "当前 Hearth 的 Tailscale 远程 HTTPS 地址：" + remote
	}
	r := strings.NewReplacer(
		"<hearth>", a.Base(),
		"<hearth-local>", "http://"+a.Host,
		"<hearth-remote-note>", remoteNote,
	)
	return r.Replace(text), nil
}
