package service

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
)

// Agent task entry points: `hearth task open` (MCP task_open) and
// `hearth task check` (MCP task_check). Both are reads: the facts come from
// the store this process opens directly, the live probes go to Hearth's own
// loopback address, and nothing here writes or creates a data directory.

// The tasks an agent can open.
const (
	TaskWidget  = "widget"
	TaskPreview = "preview"
	TaskAdapt   = "adapt"
)

// taskHTTPClient talks to Hearth's own server on the loopback. Proxy is nil
// on purpose: a shell that exports HTTP(S)_PROXY would otherwise send even a
// 127.0.0.1 request through the proxy, where it fails.
var taskHTTPClient = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &http.Transport{Proxy: nil},
}

// loopbackBase is Hearth's own server as this machine reaches it: the listen
// address with a wildcard host narrowed to 127.0.0.1. Empty when there is no
// store to ask (never in practice).
func (s *UIService) loopbackBase(ctx context.Context) string {
	return "http://" + s.d.addresses(ctx).Host
}

// LoopbackBase is loopbackBase for the entries outside the service package:
// the address a browser on this machine loads Hearth's own pages from.
func (s *UIService) LoopbackBase(ctx context.Context) string { return s.loopbackBase(ctx) }

// serveUp probes whether `hearth serve` answers on the loopback address this
// process knows. A one-shot command may have a data-dir of its own while the
// user's serve runs on another; the pages and the proxy only exist behind the
// running server.
func (s *UIService) serveUp(ctx context.Context, base string) bool {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/version", nil)
	if err != nil {
		return false
	}
	resp, err := taskHTTPClient.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	return resp.StatusCode == http.StatusOK
}

// TaskOpenResult is what `hearth task open` hands back: the facts of the
// request and the rendered briefing. Text is what the CLI prints; --json and
// the MCP tool carry the whole struct.
type TaskOpenResult struct {
	Ticket  string `json:"ticket,omitempty"`
	App     string `json:"app"`
	Task    string `json:"task"`
	Size    string `json:"size,omitempty"`
	CanvasW int    `json:"canvas_w"`
	CanvasH int    `json:"canvas_h"`
	ServeUp bool   `json:"serve_up"`
	// ServeAddr is the loopback address the probe went to.
	ServeAddr string `json:"serve_addr"`
	Text      string `json:"text"`
}

// AgentTaskOpenTicket decodes a stateless HT1-... ticket, verifies that it
// belongs to this Hearth instance, and opens the corresponding task briefing.
func (s *UIService) AgentTaskOpenTicket(ctx context.Context, rawTicket, via string) (TaskOpenResult, error) {
	tk, err := ParseTicket(rawTicket)
	if err != nil {
		return TaskOpenResult{}, err
	}
	wantInst := TicketInstanceCode(s.instanceSeed(ctx))
	if tk.Instance != wantInst {
		return TaskOpenResult{}, herr.New("ticket_wrong_instance",
			fmt.Sprintf("ticket %s belongs to another Hearth instance (this host is %s, instance code %s)", rawTicket, s.d.hostname(), wantInst),
			"check your SSH target or copy a fresh ticket from this Hearth instance")
	}
	canonical, err := EncodeTicket(tk)
	if err != nil {
		return TaskOpenResult{}, err
	}
	res, err := s.AgentTaskOpen(ctx, tk.AppID, tk.Task, tk.Size, via)
	if err != nil {
		return TaskOpenResult{}, err
	}
	res.Ticket = canonical
	return res, nil
}

// AgentTaskOpen renders the briefing for one task on one app. via says which
// entry point the agent came in by ("cli" or "mcp"): the second header line
// differs, everything else is the same.
func (s *UIService) AgentTaskOpen(ctx context.Context, appID, task string, size uikit.Size, via string) (TaskOpenResult, error) {
	if IsTicket(appID) {
		return s.AgentTaskOpenTicket(ctx, appID, via)
	}
	if task == "" {
		task = TaskWidget
	}
	switch task {
	case TaskWidget, TaskPreview, TaskAdapt, TaskPublish, TaskIcon:
	default:
		return TaskOpenResult{}, herrNewInvalidTask(task)
	}
	if task == TaskPublish {
		return s.agentTaskOpenPublish(ctx, via)
	}
	if task == TaskIcon {
		app, err := getApp(ctx, s.d.Store.Reads(), appID)
		if err != nil {
			return TaskOpenResult{}, err
		}
		return s.agentTaskOpenIcon(ctx, app, via)
	}
	if size == "" || size == uikit.SizeIcon {
		size = uikit.SizeM
	}
	if !size.Valid() {
		return TaskOpenResult{}, herrNewInvalidSize(size)
	}
	base := s.loopbackBase(ctx)
	up := s.serveUp(ctx, base)

	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return TaskOpenResult{}, err
	}
	res := TaskOpenResult{App: appID, Task: task, ServeUp: up, ServeAddr: base}
	w, h := taskCanvas(task, size, previewStateOf(app))
	res.Size, res.CanvasW, res.CanvasH = sizeLabel(task, size), w, h
	widgets := parseWidgets(app.Widgets)
	widgetChecks := make(map[string]WidgetCheck, len(widgets))
	for _, w := range widgets {
		if wc, werr := s.WidgetCheck(ctx, appID, w.Name); werr == nil {
			widgetChecks[w.Name] = wc
		}
	}
	integrations := s.integrationsWithHints(ctx, appID, app.Integrations)
	preview := previewStateOf(app)
	exe := s.d.SelfExe
	res.Text = renderTaskOpen(taskOpenInput{
		appID: appID, app: &app, task: task, size: size,
		widgets: widgets, widgetChecks: widgetChecks, integrations: integrations, preview: preview,
		base: base, serveUp: up, exe: exe, via: via, canvasW: w, canvasH: h,
	})
	return res, nil
}

// integrationsWithHints reads an app's integration list and fills the
// key_hint fingerprint of every stored secret. The key itself never leaves
// the store.
func (s *UIService) integrationsWithHints(ctx context.Context, appID, raw string) []Integration {
	xs := parseIntegrations(raw)
	secrets, err := s.d.Store.Reads().IntegrationSecrets(ctx, appID)
	if err != nil {
		return xs
	}
	for i := range xs {
		if sec := secrets[xs[i].Name]; sec != "" {
			xs[i].KeyHint = hintOfSecret(sec)
		}
	}
	return xs
}

// herrNewInvalidTask / herrNewInvalidSize keep the error shapes local.
func herrNewInvalidTask(task string) error {
	return herr.New("invalid_argument", "unknown task "+task, "use one of widget, preview, adapt, publish, icon")
}

func herrNewInvalidSize(size uikit.Size) error {
	return herr.New("invalid_size", fmt.Sprintf("size %q is invalid", size), "use one of s, m, l, xl")
}

// taskCanvas is the canvas a task is drawn on: the logical card of the size,
// or the preview frame's portrait shape for a preview task.
func taskCanvas(task string, size uikit.Size, preview PreviewState) (int, int) {
	if task == TaskPreview {
		if preview.Orientation == "landscape" {
			return 1160, 720
		}
		return 420, 712
	}
	w, h := uikit.Dims(size, false)
	return w*100 + (w-1)*12, h*100 + (h-1)*12
}

// sizeLabel names the size in the header: an xl card on a phone degrades to l.
func sizeLabel(task string, size uikit.Size) string {
	if task == TaskPreview {
		return ""
	}
	return string(size)
}

// taskKindLabel is an app kind as the briefing writes it.
func taskKindLabel(kind string) string { return kindLabel(kind) }

// taskHealthLabel is a health value in Chinese.
func taskHealthLabel(health string) string {
	switch health {
	case "up":
		return "运行中"
	case "down":
		return "已停止"
	}
	return "未知"
}

// taskOpenInput gathers everything the renderer needs; a plain struct so the
// tests can call the renderer directly.
type taskOpenInput struct {
	appID        string
	app          *App
	task         string
	size         uikit.Size
	widgets      []WidgetDecl
	widgetChecks map[string]WidgetCheck
	integrations []Integration
	preview      PreviewState
	base         string // loopback base, "http://127.0.0.1:7700"
	serveUp      bool
	exe          string // absolute path of this hearth binary
	via          string // cli | mcp
	canvasW      int
	canvasH      int
}

// renderTaskOpen writes the briefing. The wording follows the field-tested
// prototype: five sections, every command ready to run, no rule the agent
// would otherwise have to look up in agent-docs.
func renderTaskOpen(in taskOpenInput) string {
	var b strings.Builder
	// First line: what went wrong with the server, or the task's title.
	if !in.serveUp {
		b.WriteString("hearth serve 没有在 " + in.base + " 运行，或者 --data-dir 与运行实例不一致。\n")
	} else if in.task == TaskPreview {
		b.WriteString(fmt.Sprintf("# Hearth 任务 · 为 %s 制作交互预览页（画幅 %d×%d，高度自适应）\n", in.appID, in.canvasW, in.canvasH))
	} else if in.task == TaskAdapt {
		b.WriteString(fmt.Sprintf("# Hearth 任务 · 为 %s 做适配评估（只读，不执行写入）\n", in.appID))
	} else {
		b.WriteString(fmt.Sprintf("# Hearth 任务 · 为 %s 制作 %s 尺寸组件（逻辑画布 %d×%d）\n", in.appID, strings.ToUpper(string(in.size)), in.canvasW, in.canvasH))
	}
	var agentNote string
	switch in.via {
	case "mcp":
		b.WriteString("当前通道：你走的是 MCP，请直接按本文步骤调用对应工具，无需切换到其他入口。\n")
		agentNote = "Agent 标识：自选固定短名（[a-z0-9._-]{1,32}，如 claude-code、openclaw），后续所有写工具的 agent 参数保持一致；本文已包含本任务全部规则，无需额外查阅外部文档。"
	default:
		b.WriteString("当前通道：你走的是 CLI（命令路径：" + in.exe + "），本会话未挂载 Hearth MCP，请直接执行下方命令。\n")
		agentNote = "Agent 标识：自选固定短名（[a-z0-9._-]{1,32}，如 claude-code、openclaw），后续所有写命令的 --agent 参数保持一致；" +
			"本文已包含本任务全部规则，无需通读 `hearth agent-docs` 全文（确需查阅特定章节时运行 `" + in.exe + " agent-docs --topic <主题>`，可选：publish, notify, layout, widgets, checks, preview, official, tasks, integrations）。"
	}
	b.WriteString(agentNote + "\n\n")

	b.WriteString("## 1. 应用事实（实时）\n")
	b.WriteString(fmt.Sprintf("- app_id: %s ｜ 类型：%s ｜ 健康：%s\n",
		in.appID, taskKindLabel(appKind(*in.app)), taskHealthLabel(in.app.Health)))
	previewAddr := in.app.PreviewURL
	if previewAddr == "" {
		previewAddr = "应用自身页面"
	}
	b.WriteString(fmt.Sprintf("- 应用地址：本机 %s ｜ 打开地址：%s ｜ 预览地址：%s\n",
		orFallback(in.app.LocalURL, "无"), orFallback(in.app.URL, "无"), previewAddr))
	if in.app.RemoteURL != "" {
		b.WriteString("- 远程地址：" + in.app.RemoteURL + "\n")
	}
	b.WriteString("- 外链基地址：主屏可能经 HTTPS（如 Tailscale）访问，页面内跳转外链优先使用远程 HTTPS 地址（无远程地址时使用打开地址）。\n")
	if in.app.Workdir != "" {
		b.WriteString("- 代码目录：" + in.app.Workdir + "\n")
	}
	if in.app.ServiceUnit != "" {
		b.WriteString("- 守护服务：" + in.app.ServiceUnit + "\n")
	}
	if carrier := taskCarrierLine(*in.app); carrier != "" {
		b.WriteString("- 运行载体：" + carrier + "\n")
	}
	if in.app.NotifyNote != "" {
		b.WriteString("- 通知说明：" + in.app.NotifyNote + "\n")
	}
	b.WriteString(taskWidgetLines(in))
	b.WriteString(taskIntegrationLines(in.integrations))
	if missing := missingProfileFields(*in.app, in.integrations); len(missing) > 0 {
		b.WriteString("- 待补全档案：" + strings.Join(missing, "、") + "（探查过程中顺手通过 `app_set_meta` / `hearth app meta` 补齐）\n")
	}
	b.WriteString("- 预览状态：" + taskPreviewLine(in.preview, in.appID) + "\n")
	switch in.task {
	case TaskPreview:
		b.WriteString("- 能力边界：只读 GET/HEAD ｜ 允许新窗口外链跳转 ｜ 允许内部滚动\n")
		b.WriteString("- 预览画幅：桌面竖向 420×712、横向 1160×720（另带标题栏）；默认按竖向 420×712 设计，高度自适应\n")
	case TaskWidget:
		b.WriteString("- 能力边界：只读 GET/HEAD ｜ 卡片不可点击 ｜ 禁止滚动条\n")
	}
	if in.via == "mcp" {
		b.WriteString("- 上游接口探查：Hearth 不预置第三方应用接口定义，请先确认上游接口是 GET 还是 POST；已登记的 API 集成可直接用 `app_api_get` 探查返回结构。\n\n")
	} else {
		b.WriteString("- 上游接口探查：Hearth 不预置第三方应用接口定义，请先通过 `curl` 或应用页面请求确认上游接口是 GET 还是 POST。\n\n")
	}

	b.WriteString("## 2. 数据通道与安全边界\n")
	b.WriteString(taskChannelRules(in.appID))
	b.WriteString("\n")

	b.WriteString("## 3. 执行步骤（按顺序执行）\n")
	b.WriteString(taskSteps(in))
	b.WriteString("\n")

	b.WriteString(fmt.Sprintf("## 4. 画布、令牌与平台规范（%s）\n", taskRuleHeader(in)))
	b.WriteString(taskRules(in))
	b.WriteString("\n")
	b.WriteString("## 5. 完成标准\n")
	b.WriteString("`task check`（或 `task_check`）输出 `PASS`，或仅剩「等待实测」「等待密钥」两类等待项时即可交付；同一错误重复出现两次请停下询问用户。\n")
	if in.task == TaskAdapt {
		b.WriteString("若用户尚未指明具体目标，请先确认是制作组件、制作交互预览页还是完善应用配置，再按对应任务流程执行。\n")
	}
	return b.String()
}

// taskRuleHeader names the canvas the rules section talks about.
func taskRuleHeader(in taskOpenInput) string {
	if in.task == TaskPreview {
		return fmt.Sprintf("画幅 %d×%d", in.canvasW, in.canvasH)
	}
	if in.task == TaskAdapt {
		return "只读评估"
	}
	return strings.ToUpper(string(in.size))
}

// taskWidgetLines lists the declared widgets with their source address, and
// says whether the target size is free.
func taskWidgetLines(in taskOpenInput) string {
	var b strings.Builder
	b.WriteString("- 已有组件：")
	if len(in.widgets) == 0 {
		b.WriteString("无\n")
	} else {
		b.WriteString("\n")
	}
	taken := ""
	for _, w := range in.widgets {
		line := fmt.Sprintf("  - %s：%s", w.Name, taskSourceLabel(w))
		sizes := sizeList(w.Sizes)
		if sizes == "" {
			sizes = "仅预览"
		}
		line += " ｜ " + sizes
		if addr := taskPageAddress(in, w); addr != "" {
			line += " ｜ 源码/页面地址：" + addr
		}
		if wc, ok := in.widgetChecks[w.Name]; ok {
			if status := taskWidgetStatus(w, wc); status != "" {
				line += " ｜ 状态：" + status
			}
		}
		b.WriteString(line + "\n")
		if in.task != TaskAdapt && declaresSize(w.Sizes, in.size) {
			taken = fmt.Sprintf("%s 尺寸已被 %s 占用，本次为修改：组件名保持不变", in.size, w.Name)
		}
	}
	if taken == "" && in.task == TaskWidget {
		taken = fmt.Sprintf("%s 尺寸空闲", in.size)
	}
	if taken != "" {
		b.WriteString("- 目标尺寸：" + taken + "\n")
	}
	if in.task == TaskWidget {
		name := "status-" + string(in.size)
		note := ""
		for _, w := range in.widgets {
			if w.Name == name {
				note = "（已存在，在其基础上修改）"
			}
		}
		b.WriteString("- 建议组件名：" + name + note + "\n")
	} else if in.task == TaskPreview {
		name := "preview"
		note := ""
		for _, w := range in.widgets {
			if w.Name == name {
				note = "（已存在，在其基础上修改）"
			}
		}
		b.WriteString("- 建议组件名：" + name + note + "\n")
	}
	return b.String()
}

// taskWidgetStatus summarizes the widget's live lint and browser measurement state.
func taskWidgetStatus(w WidgetDecl, wc WidgetCheck) string {
	var parts []string
	if wc.Lint != nil {
		if len(wc.Lint.Findings) == 0 {
			parts = append(parts, "lint 0 条")
		} else {
			parts = append(parts, fmt.Sprintf("lint %d 条", len(wc.Lint.Findings)))
		}
	}
	if len(w.Sizes) > 0 && len(wc.Sizes) > 0 {
		var failParts []string
		passCount, staleCount := 0, 0
		for _, sz := range wc.Sizes {
			switch sz.Measured {
			case checkPass:
				passCount++
			case checkFail:
				failParts = append(failParts, fmt.Sprintf("%s %s", sz.Size, overflowText(wc.Reports, sz.Size)))
			case checkStale:
				staleCount++
			}
		}
		switch {
		case len(failParts) > 0:
			parts = append(parts, "实测失败（"+strings.Join(failParts, "；")+"）")
		case passCount == len(wc.Sizes):
			parts = append(parts, "实测通过（无溢出）")
		case staleCount > 0:
			parts = append(parts, "实测已过期")
		default:
			parts = append(parts, "待实测")
		}
	}
	return strings.Join(parts, "，")
}

// taskSourceLabel is a declaration's source as the briefing writes it.
func taskSourceLabel(w WidgetDecl) string {
	switch w.EffectiveSource() {
	case WidgetSourceEmbed:
		return "embed（用户框选已有页面区域）"
	case WidgetSourceTemplate:
		return "template"
	case WidgetSourcePage:
		return "page（hosting " + w.EffectiveHosting() + "）"
	}
	return w.EffectiveSource()
}

// taskPageAddress is where the page of a widget lives on Hearth's loopback:
// the fetch pattern of the app's other components is right there in its
// source. Embed regions frame the app's own page and have none.
func taskPageAddress(in taskOpenInput, w WidgetDecl) string {
	if w.EffectiveSource() != WidgetSourcePage && w.EffectiveSource() != WidgetSourceTemplate {
		return ""
	}
	return in.base + "/w/" + url.PathEscape(in.appID) + "/" + w.Name
}

// taskCarrierLine summarizes container / image / process facts when present.
func taskCarrierLine(app App) string {
	switch {
	case app.Container != "" && app.Image != "":
		return fmt.Sprintf("容器 %s（%s）", app.Container, app.Image)
	case app.Container != "":
		return "容器 " + app.Container
	case app.Image != "":
		return "镜像 " + app.Image
	case app.Process != "":
		return "宿主机进程 " + app.Process
	}
	return ""
}

// missingProfileFields lists non-secret app profile fields still unset on a
// non-builtin app so agents can fill them opportunistically.
func missingProfileFields(app App, integrations []Integration) []string {
	kind := appKind(app)
	if kind == "builtin" {
		return nil
	}
	var missing []string
	if strings.TrimSpace(app.Description) == "" {
		missing = append(missing, "说明")
	}
	if strings.TrimSpace(app.Workdir) == "" {
		missing = append(missing, "代码/Compose 目录")
	}
	if kind == "service" && strings.TrimSpace(app.ServiceUnit) == "" {
		missing = append(missing, "守护服务")
	}
	if len(integrations) == 0 {
		missing = append(missing, "数据来源")
	}
	return missing
}

// firstAPIIntegration returns the first HTTP API integration with a URL, if any.
func firstAPIIntegration(xs []Integration) (Integration, bool) {
	for _, x := range xs {
		if x.EffectiveKind() == IntegrationKindAPI && strings.TrimSpace(x.URL) != "" {
			return x, true
		}
	}
	return Integration{}, false
}

// taskIntegrationLines lists the registered data sources & APIs and, for APIs,
// how a page authenticates against them. Never a key: the hint is a fingerprint.
func taskIntegrationLines(xs []Integration) string {
	if len(xs) == 0 {
		return "- 数据来源与集成：无\n"
	}
	var b strings.Builder
	b.WriteString("- 数据来源与集成：\n")
	for _, x := range xs {
		var line string
		switch x.EffectiveKind() {
		case IntegrationKindCLI:
			line = "  - [CLI] " + x.Name
			if x.Target != "" {
				line += " → " + x.Target
			}
			if x.Note != "" {
				line += " — " + x.Note
			}
		case IntegrationKindLocal:
			line = "  - [本地数据] " + x.Name
			if x.Target != "" {
				line += " → " + x.Target
			}
			if x.Note != "" {
				line += " — " + x.Note
			}
		default:
			line = "  - [API] " + x.Name
			if x.URL != "" {
				line += " → " + x.URL
			}
			if x.Note != "" {
				line += " — " + x.Note
			}
			line += "；" + taskAuthLabel(x)
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// taskAuthLabel says how a page authenticates against one integration.
func taskAuthLabel(x Integration) string {
	switch {
	case x.AuthKind == "" || x.AuthKind == "none":
		return "无鉴权直连"
	case x.KeyHint != "":
		return fmt.Sprintf("鉴权 %s，密钥已由 Hearth 代持", x.AuthKind)
	default:
		return fmt.Sprintf("鉴权方式 %s 已配置、密钥未填，请求将返回 401", x.AuthKind)
	}
}

// taskPreviewLine is the preview state in one line.
func taskPreviewLine(st PreviewState, appID string) string {
	var what string
	switch st.Source {
	case PreviewHosted:
		what = "托管页 /w/" + appID + "/" + st.Widget
		if st.Missing {
			what += "（该页已不在，预览将退回放大组件）"
		}
	case PreviewExternal:
		what = "外部地址 " + st.URL
	default:
		what = "未设置（空格预览放大" + previewShowsLabel(st) + "）"
	}
	orient := st.Orientation
	if orient == "" {
		orient = "auto"
	}
	return what + "，方向 " + orient
}

func previewShowsLabel(st PreviewState) string {
	switch st.Shows {
	case PreviewShowsWidget:
		return "组件 " + st.ShownWidget + " 的页面"
	default:
		return "应用卡片"
	}
}

// taskChannelRules is the data-channel paragraph: the same for every task,
// one rule per line, everything the agent would otherwise have to find in
// the agent docs or by trial.
func taskChannelRules(appID string) string {
	var b strings.Builder
	b.WriteString("- 沙箱隔离：组件页运行在沙箱 iframe 内（独立不透明源，无 Cookie 与 localStorage），无法直接跨域请求应用自身接口。\n")
	b.WriteString(fmt.Sprintf("- 唯一数据通道：页面内通过相对路径 `fetch('/api/apps/%s/integrations/<name>/proxy/<path>')` 请求 Hearth 只读代理（仅限 `kind=api` 的 HTTP 接口，密钥由服务端注入）。"+
		"代理仅放行 GET/HEAD（OPTIONS 仅作预检），10 秒超时、8 MiB 上限；纯 POST 接口无法接入只读代理，请勿在页面内发起 POST；`kind=cli/local` 仅作应用档案登记与跨会话上下文，不走代理。\n", url.PathEscape(appID)))
	b.WriteString("- 交互边界：主屏卡片为纯只读展示（外层 `pointer-events: none`，卡内按钮无法接收点击），请勿放置交互控件；筛选、滚动与详情展示放入预览页（同样仅限 GET），写操作统一做成「打开应用」跳转链接。\n")
	b.WriteString("- 密钥红线：严禁在 HTML、URL 或回复中写入或打印明文密钥。若已知 API 密钥，可通过 `app_add_link` / `app_set_meta`（或 CLI `--integration-key-env` / `--integration-key`）只写式存入 Hearth（服务端隔离保存、仅露掩码）；拿不到密钥时实现「待配置」占位态，提示用户前往「设置 › 应用详情 › 数据来源与集成」填写。\n")
	b.WriteString("- 集成更新保护：传入 `--integration`（或 `app_set_meta` 传入 `integrations`）为整份替换；若遗漏已有密钥的集成或清空其鉴权方式，服务端会以 `param_not_agent_writable` 拦截（Agent 禁止清除已存密钥），请保留原有条目（留空 `key` 即沿用原密钥）。仅修改其他字段时不传 `integrations` 不会改动已有集成与密钥。\n")
	b.WriteString("- 媒体优化：图片与海报优先请求上游缩略图或转码端点，避免加载原图拖慢渲染或超出 8 MiB 上限。\n")
	b.WriteString("- 模板拉取：`source=template` 的 `data_url` 由服务端抓取（支持 `127.0.0.1`，仅 GET、不带密钥、≤ 256 KiB、不跟随重定向）。\n")
	return b.String()
}

func hasExistingHostedWidget(xs []WidgetDecl, name string, size uikit.Size, asPreview bool) bool {
	for _, w := range xs {
		if w.Name == name {
			return true
		}
		if !asPreview && declaresSize(w.Sizes, size) {
			return true
		}
	}
	return false
}

// taskSteps is the executable checklist. Every command uses the real binary
// path or a relative ./name.html file, so each line runs as it is.
func taskSteps(in taskOpenInput) string {
	var b strings.Builder
	agentRef := "<agent名>"
	exe := in.exe
	if in.task == TaskAdapt {
		b.WriteString("1. 阅读第 1 节的应用实时事实，本阶段不执行任何写入。\n")
		if in.via == "mcp" {
			b.WriteString("2. 梳理当前阻塞项：目标尺寸占用情况、集成密钥是否就绪、页面能否直接嵌入（调用 `app_preview_check(app_id=\"" + in.appID + "\")`）。\n")
		} else {
			b.WriteString("2. 梳理当前阻塞项：目标尺寸占用情况、集成密钥是否就绪、页面能否直接嵌入（`" + exe + " app preview-check " + in.appID + "`）。\n")
		}
		b.WriteString("3. 向用户汇报阻塞项与可行方案，待用户确认后再进入实施。\n")
		return b.String()
	}
	name := "status-" + string(in.size)
	asPreview := in.task == TaskPreview
	if asPreview {
		name = "preview"
	}
	modifying := hasExistingHostedWidget(in.widgets, name, in.size, asPreview)

	if in.via == "mcp" {
		if !asPreview {
			b.WriteString("0. 选型：`widget_set(source=\"template\", template_kind=\"metric|list|status\", data_url=...)` 仅在上游已有 Hearth 格式 JSON 接口，或用户明确要求零 HTML、稳定优先时选用；其余情况用 `source=\"page\"`。\n")
		}
		if apiInt, ok := firstAPIIntegration(in.integrations); ok {
			b.WriteString(fmt.Sprintf("1. 确认接口字段：调用 `app_api_get(app_id=%q, name=%q, path=\"\")` 查看真实数据形态（返回 401 表示等待用户填写密钥，按占位态处理）。\n",
				in.appID, apiInt.Name))
		} else {
			b.WriteString(fmt.Sprintf("1. 探查并登记数据来源：确认为 GET 接口后调用 `app_set_meta(app_id=%q, agent=%q, integrations=[...])` 登记 `api`/`cli`/`local` 来源（顺手补全缺失的 `description` / `workdir` / `service_unit`），再用 `app_api_get` 核对真实字段结构。\n",
				in.appID, agentRef))
		}
		if asPreview {
			b.WriteString(fmt.Sprintf("2. 起步页（仅含数据通道、占位态与空 `<main>`，不含版式）：调用 `widget_scaffold(task=\"preview\", app_id=%q)`。\n", in.appID))
			b.WriteString("   将 `<main>` 内的 `#state` 替换为你的交互界面，保留 `getJSON` 与 401/错误兜底逻辑。\n")
			if len(in.widgets) > 0 {
				b.WriteString("   已有组件源码见第 1 节「源码/页面地址」，可复用数据接口逻辑，预览版式按交互内容自行设计。\n")
			}
		} else {
			b.WriteString(fmt.Sprintf("2. 起步页（仅含数据通道、占位态与空 `<main>`，不含版式）：调用 `widget_scaffold(size=%q, app_id=%q)`。\n", string(in.size), in.appID))
			b.WriteString("   将 `<main>` 内的 `#state` 替换为你的组件布局，保留 `getJSON` 与 401/错误兜底逻辑。\n")
			if modifying {
				b.WriteString("   注：目标组件已存在，修改前可先查阅第 1 节线上页面源码，避免丢失既有字段逻辑。\n")
			}
		}
		b.WriteString("   样式套件变量与原语见第 4 节。\n")
		b.WriteString(taskDesignNoteStep(3, asPreview))
		if asPreview {
			b.WriteString(fmt.Sprintf("4. 试写与正式安装：先调用 `widget_set(agent=%q, app_id=%q, name=%q, source=\"page\", refresh=60, html=..., as_preview=true, dry_run=true)`。\n",
				agentRef, in.appID, name))
			b.WriteString(fmt.Sprintf("   如需切换竖/横向画幅，可单独调用 `app_set_meta(agent=%q, app_id=%q, preview_orientation=\"portrait|landscape\")`（不传 `integrations` 不会影响已有集成）。\n",
				agentRef, in.appID))
		} else {
			b.WriteString(fmt.Sprintf("4. 试写与正式安装：先调用 `widget_set(agent=%q, app_id=%q, name=%q, source=\"page\", sizes=[%q], refresh=60, html=..., place_size=%q, dry_run=true)`。\n",
				agentRef, in.appID, name, string(in.size), string(in.size)))
		}
		b.WriteString("   检查返回 `warnings` 中的 `lint` 项，按 `fix_hint` 修正至清零后，将 `dry_run=false` 正式写入（`widget_set` 为整份声明替换，更新时需一并传入 `source`/`sizes`/`refresh`）。\n")
		if asPreview {
			b.WriteString(fmt.Sprintf("5. 真实渲染与视觉自检：调用 `widget_shoot(app_id=%q, name=%q, preview=true)`（在宿主机 Chrome 中渲染亮/暗截图并校验；无 Chrome 时返回 `pending_browser`）。若支持读图，请查看截图自检布局层次、控件间距与亮暗对比度；请勿自行搭建 Playwright 或外部浏览器环境。\n",
				in.appID, name))
		} else {
			b.WriteString(fmt.Sprintf("5. 真实渲染与视觉自检：调用 `widget_shoot(app_id=%q, name=%q, sizes=[%q])`（在宿主机 Chrome 中渲染亮/暗截图并回写实测报告；若 `overflow_x/y > 0` 或 `empty=true` 须修复后重测；无 Chrome 时返回 `pending_browser`）。若支持读图，请查看截图自检主信息是否一眼可读、留白与亮暗对比度是否均衡；请勿自行搭建 Playwright 或外部浏览器环境。\n",
				in.appID, name, string(in.size)))
		}
		b.WriteString(fmt.Sprintf("6. 校验收口：调用 `task_check(app_id=%q, name=%q)`。\n", in.appID, name))
		b.WriteString("7. 向用户汇报：`change_id`、组件名、预览地址、实测与校验结果，以及需用户配合的事项。\n")
		return b.String()
	}

	if !asPreview {
		b.WriteString("0. 选型：`--source template --template-kind metric|list|status --data-url ...` 仅在上游已有 Hearth 格式 JSON 接口，或用户明确要求零 HTML、稳定优先时选用；其余情况用 `--source page`。\n")
	}
	if apiInt, ok := firstAPIIntegration(in.integrations); ok {
		b.WriteString(fmt.Sprintf("1. 确认接口字段：curl -s '%s/api/apps/%s/integrations/%s/proxy/<path>' 查看真实数据形态（返回 401 表示等待用户填写密钥，按占位态处理）\n",
			in.base, url.PathEscape(in.appID), url.PathEscape(apiInt.Name)))
	} else {
		b.WriteString(fmt.Sprintf("1. 探查并登记数据来源：确认为 GET 接口后登记集成（`%s app meta %s --integration '<name>|<url>|<说明>[|<auth_kind>|<auth_name>]' --agent %s`，CLI/本地数据可用 `cli:<命令>` 或 `local:<路径>`，顺手补全 `--description` / `--workdir` / `--service-unit`），再 `curl` 代理路径核对真实字段结构。\n",
			exe, in.appID, agentRef))
	}
	if asPreview {
		b.WriteString(fmt.Sprintf("2. 起步页（仅含数据通道、占位态与空 `<main>`，不含版式）：\n   %s widget scaffold --task preview --app %s > ./%s.html\n",
			exe, in.appID, name))
		b.WriteString("   将 `<main>` 内的 `#state` 替换为你的交互界面，保留 `getJSON` 与 401/错误兜底逻辑。\n")
		if len(in.widgets) > 0 {
			b.WriteString("   已有组件源码见第 1 节「源码/页面地址」，可 `curl` 复用数据接口逻辑，预览版式按交互内容自行设计。\n")
		}
	} else {
		b.WriteString(fmt.Sprintf("2. 起步页（仅含数据通道、占位态与空 `<main>`，不含版式）：\n   %s widget scaffold --size %s --app %s > ./%s.html\n",
			exe, in.size, in.appID, name))
		b.WriteString("   将 `<main>` 内的 `#state` 替换为你的组件布局，保留 `getJSON` 与 401/错误兜底逻辑。\n")
		if modifying {
			b.WriteString("   注：目标组件已存在，重定向前可先 `curl` 第 1 节「源码/页面地址」查看线上现存 HTML，避免覆盖丢失既有逻辑。\n")
		}
	}
	b.WriteString("   样式套件变量与原语见第 4 节；如需查看完整样式表：`curl -s " + in.base + "/w/_kit/kit.css`\n")
	b.WriteString(taskDesignNoteStep(3, asPreview))
	if asPreview {
		b.WriteString(fmt.Sprintf("4. 试写与正式安装：%s app widget set %s %s --source page --refresh 60 --file ./%s.html --as-preview --agent %s --dry-run --json\n",
			exe, in.appID, name, name, agentRef))
		b.WriteString(fmt.Sprintf("   如需切换竖/横向画幅，可单独执行：%s app meta %s --preview-orientation portrait|landscape --agent %s（不传 `--integration` 不会影响已有集成）。\n",
			exe, in.appID, agentRef))
	} else {
		b.WriteString(fmt.Sprintf("4. 试写与正式安装：%s app widget set %s %s --source page --sizes %s --refresh 60 --file ./%s.html --place-size %s --agent %s --dry-run --json\n",
			exe, in.appID, name, in.size, name, in.size, agentRef))
	}
	b.WriteString("   检查返回 `warnings` 中的 `lint` 项，按 `fix_hint` 修正至清零后，去掉 `--dry-run` 正式写入（`widget set` 为整份声明替换，更新时需一并传入 `source`/`sizes`/`refresh`）。\n")
	if asPreview {
		b.WriteString(fmt.Sprintf("5. 真实渲染与视觉自检（推荐）：%s widget shoot %s %s（亮/暗截图保存在 `./hearth-shots/`；写入前也可用 `--file ./%s.html --preview` 本地预检）。若支持读图，请查看截图自检布局层次、控件间距与亮暗对比度；请勿自行搭建 Playwright 或外部浏览器环境。\n",
			exe, in.appID, name, name))
	} else {
		b.WriteString(fmt.Sprintf("5. 真实渲染与视觉自检（推荐）：%s widget shoot %s %s --size %s（亮/暗截图保存在 `./hearth-shots/`，测量结果自动回写为实测报告；写入前也可用 `--file ./%s.html` 本地预检）。若支持读图，请查看截图自检主信息是否一眼可读、留白与亮暗对比度是否均衡；请勿自行搭建 Playwright 或外部浏览器环境。\n",
			exe, in.appID, name, in.size, name))
	}
	b.WriteString(fmt.Sprintf("6. 校验收口：%s task check %s %s\n", exe, in.appID, name))
	b.WriteString("7. 向用户汇报：`change_id`、组件名、预览地址、校验结果，以及需用户配合的事项。\n")
	return b.String()
}

// taskDesignNoteStep asks the agent to commit to a data-driven design decision
// after inspecting real upstream fields and before writing HTML, without
// pausing the autonomous tool loop for user confirmation.
func taskDesignNoteStep(n int, asPreview bool) string {
	if asPreview {
		return fmt.Sprintf("%d. 设计定稿（写 HTML 前在工作过程或 HTML 顶部注释用 3–4 行写明，无需停下等用户确认）：① 预览页要解决的核心查看/筛选任务；② 依内容形态选定的交互与布局结构（如画廊/看板/时间轴/对比/筛选列表，而非固定套用顶栏+KPI+列表）；③ 画幅方向与滚动分区安排；④ 若用户给了参照物，按其意图写明仅参考信息还是沿用版式。\n", n)
	}
	return fmt.Sprintf("%d. 设计定稿（写 HTML 前在工作过程或 HTML 顶部注释用 3–4 行写明，无需停下等用户确认）：① 这张卡最重要的 1 条信息；② 依真实数据形态选定的视觉表达与层次（说明为何贴合本应用，而非套用通用 KPI 格）；③ 舍弃哪些次要字段；④ 若用户给了参照物，按其意图写明仅参考信息还是沿用版式。\n", n)
}

// taskRules is the canvas / colour / class rulebook, ending in the name rule.
func taskRules(in taskOpenInput) string {
	var b strings.Builder
	if in.task == TaskAdapt {
		b.WriteString("- 本任务为只读评估：不写组件、不改布局、不改集成。\n")
	} else {
		b.WriteString(fmt.Sprintf("- 画布与弹性尺寸：基准画布 %d×%d，页面用 `width: 100%%` 与 flex 填满容器，不写超出画布的固定像素宽高；`html, body` 默认 `overflow: hidden`；flex 单行文本容器须加 `min-width: 0`。\n",
			in.canvasW, in.canvasH))
	}
	b.WriteString("- 语义颜色变量：仅使用样式套件变量 `--t1` `--t2` `--t3`（文字）、`--accent` `--accent-soft` `--on-accent`（强调与反色字）、`--ok` `--warn` `--bad`（状态）、`--card-2` `--line` `--line-2` `--track`（底面与线条）、`--scrim` `--plate`（图片压暗遮罩与浅字）。禁止 `#hex` / `rgb()` / `hsl()` 硬编码色值；半透明底色用 `color-mix(in oklch, var(--accent) 18%, transparent)`。\n")
	b.WriteString("- kit 原语（可选菜单，不是骨架）：`.w` `.wh` `.meta` `.hero` `.lead` `.capn` `.bar` `.list` `.row` `.m` `.foot` `.chip` `.stats` `.spark` `.cells` `.cnt` `.dot` `.kpis` `.kpi` `.panel` `.split` `.skel`；" +
		"尺寸与圆角变量 `--font` `--pad` `--hero` `--r`。全部可选（可用、可改、可不用；全出血封面卡可覆写 `.w{padding:0}`）；自定义类名与样式只需使用 kit 变量。推荐内联 SVG（`viewBox` 自适应，直接用 `var(--...)` 着色）；若用 `<canvas>`，须在运行时通过 `getComputedStyle(document.documentElement).getPropertyValue('--...')` 读取颜色，禁止在脚本中硬编码色值。\n")
	if in.task == TaskPreview {
		b.WriteString("- 资源与动效限制：禁止外链 CDN、外部字体、外部样式或脚本；`<img src>` 仅限同源代理路径、托管包相对路径或公开 `https://` 媒体图（禁止 `http://` 与内网 IP）；预览页允许内部纵向滚动（`overflow-y: auto`）；禁止无限循环动画。\n")
	} else {
		b.WriteString("- 资源与动效限制：禁止外链 CDN、外部字体、外部样式或脚本；`<img src>` 仅限同源代理路径、托管包相对路径或公开 `https://` 媒体图（禁止 `http://` 与内网 IP）；卡片禁止 `overflow: auto/scroll`；禁止无限循环动画。\n")
	}
	switch in.task {
	case TaskPreview:
		b.WriteString("- 设计与滚动分区：按内容形态自行设计交互与布局（如媒体画廊、多维看板、时间轴、对比视图、详情面板或筛选列表），不套用固定模板；可滚动区域放在独立 `overflow-y: auto` 容器（`flex: 1; min-height: 0`）内，避免整页嵌套滚动。默认将参照物（已有裁片、截图、网页）视为信息参考而非版式模板，仅在用户明确要求时沿用其版式。\n")
		b.WriteString("- 防横向溢出与等宽数字：单行标题与 flex 子项配齐 `min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap`，数字与时间加 `font-variant-numeric: tabular-nums`。\n")
		b.WriteString("- 兜底态与交互边界：加载中、空数据与 401 待填密钥均需提供简洁占位态；可使用筛选、切换或新窗口外链等只读交互控件，写操作做成 `target=\"_blank\"` 的「打开应用」链接。\n")
		b.WriteString("- 宿主底栏扩展区（按需克制使用）：**不要每次做预览页都使用，默认留空。** 仅当页面主体为全幅沉浸式内容（如相册/图库、视频/监控画面、地图、全幅图表或画布）且页内另加底栏会明显压缩展示面积或产生黑边时，才把少量全局高频操作（如「上一张 / 下一张 / 幻灯片 / 信息」）放到宿主底栏；普通列表、摘要、看板或详情页请把筛选/刷新控件放在页面内部，勿占宿主底栏，也不要重复放置「打开应用」「放大/还原」「关闭」。数量与尺寸限制：最多 4 个按钮、纯文本文案 ≤ 12 字（建议 2–4 字或 `‹`/`›` 短符号，固定高度 32px、宽度受限；启用该区域时宿主自动将系统按钮折叠为 `⋯` 菜单）。通过 `kit.js` 提供的 `window.hearth.previewBar.set([{ id, label, active?, disabled?, title? }])`、`clear()`、`onAction(id => ...)` 通信。\n")
		b.WriteString("- 动态画幅比例（按需克制使用）：**不要每次都调用，默认保持自适应画幅。** 普通列表、摘要、看板、日志或工具页无需锁定比例；仅在全幅媒体/视频/监控/相册单图/画布等场景需要消除两侧或上下黑边时，调用 `kit.js` 提供的 `window.hearth.preview.setAspect(w, h)`（支持 `(16, 9)`、`('16:9')` 或 `(img.naturalWidth, img.naturalHeight)`），返回列表/网格视图时调用 `window.hearth.preview.resetAspect()`（或 `setAspect(null)`）恢复默认画幅。宿主会自动将比例钳制在 `0.5–2.4` 并在当前桌面视口（含「放大/还原」）内计算最大贴合尺寸，手机全屏下自动忽略；若相册频繁用鼠标连点底栏翻页且不希望窗口跳动，可固定为单一常用比例（如 `16:9` / `3:2`）。\n")
	case TaskWidget:
		b.WriteString("- 设计与视觉表达：版式、层次与视觉手段依数据形态自行设计，无固定尺寸模板——例如数值/倒计时（主焦点+进度/标尺）、趋势/负载（SVG 折线/柱图）、多节点/容器（状态格阵 `.cells`/色条）、媒体/相册（全出血封面+`--scrim`/`--plate`）、日程/动态（时间轴或紧凑列表）。默认将参照物（已有裁片、截图、网页）视为信息参考而非版式模板，仅在用户明确要求时沿用其版式。\n")
		b.WriteString("- 克制与可读底线：聚焦 1 条最核心信息，一瞥可读，放不下就精简内容而非滚动；延续主屏中性基调，避免高饱和色铺满整卡，`--warn`/`--bad` 仅作状态点、胶囊或异常项点缀；`--hero` 超大字号用于短数值/比值，长名称或英文状态词使用适中字号防截断。\n")
		b.WriteString("- 防裁切与等宽数字：单行文本与 flex/grid 子项配齐 `min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap`，纵向弹性区设 `flex: 1; min-height: 0`，数字与时间加 `font-variant-numeric: tabular-nums`。\n")
		b.WriteString("- 兜底态与只读边界：加载中、空数据与 401 待填密钥均需提供简洁占位态，主屏卡片严禁放 `<button>` / `<input>` / `<form>` 等交互控件。\n")
	}
	b.WriteString("- 组件命名规范：`[a-z0-9][a-z0-9-]{0,31}`。\n")
	return b.String()
}

// The verdicts of a task check line.
const (
	CheckStatePass    = "PASS"
	CheckStateFail    = "FAIL"
	CheckStatePending = "PENDING"
)

// The two waits a check may leave to the user: a key to fill in, and a
// browser measurement nobody has produced yet.
var checkWaitingKeys = map[string]string{"key": "密钥", "measure": "实测"}

// TaskCheckLine is one verdict of a task check.
type TaskCheckLine struct {
	State string `json:"state"` // PASS | FAIL | PENDING
	Text  string `json:"text"`
}

// TaskCheckResult is what `hearth task check` hands back. Summary is the last
// line: PASS, PASS with what is waited on, or FAIL.
type TaskCheckResult struct {
	App     string          `json:"app"`
	Widget  string          `json:"widget"`
	Fail    bool            `json:"fail"`
	Waiting []string        `json:"waiting"` // 密钥, 实测 — what only the user can supply
	Lines   []TaskCheckLine `json:"lines"`
	Summary string          `json:"summary"`
}

// AgentTaskCheck gathers what one widget's page needs to pass: its lint, the
// hosted page answering on the loopback, the integration key state and what
// browsers measured. The verdict is tri-state per line; a result without a
// FAIL line passes even while keys or measurements are still waited for.
func (s *UIService) AgentTaskCheck(ctx context.Context, appID, name string) (TaskCheckResult, error) {
	if IsTicket(appID) {
		tk, err := ParseTicket(appID)
		if err != nil {
			return TaskCheckResult{}, err
		}
		wantInst := TicketInstanceCode(s.instanceSeed(ctx))
		if tk.Instance != wantInst {
			return TaskCheckResult{}, herr.New("ticket_wrong_instance",
				fmt.Sprintf("ticket %s belongs to another Hearth instance (this host is %s, instance code %s)", appID, s.d.hostname(), wantInst),
				"check your SSH target or copy a fresh ticket from this Hearth instance")
		}
		if tk.Task == TaskPublish {
			return TaskCheckResult{}, herr.New("invalid_argument", "publish ticket cannot be passed to task check", "pass the published app_id and widget name instead")
		}
		appID = tk.AppID
	}
	res := TaskCheckResult{App: appID, Widget: name, Waiting: []string{}}
	r := s.d.Store.Reads()
	app, err := getApp(ctx, r, appID)
	if err != nil {
		return TaskCheckResult{}, err
	}
	widgets := parseWidgets(app.Widgets)
	var decl *WidgetDecl
	for i := range widgets {
		if widgets[i].Name == name {
			decl = &widgets[i]
		}
	}
	if decl == nil {
		return TaskCheckResult{}, widgetNotFound(appID, name)
	}
	fail := func() { res.Fail = true }
	wait := func(kind string) {
		for _, w := range res.Waiting {
			if w == checkWaitingKeys[kind] {
				return
			}
		}
		res.Waiting = append(res.Waiting, checkWaitingKeys[kind])
	}

	// Lint: the record the write kept. A page Hearth does not host (embed
	// region, app-hosted, template) has none and says nothing.
	wc, err := s.WidgetCheck(ctx, appID, name)
	if err != nil {
		return TaskCheckResult{}, err
	}
	if wc.Lint != nil {
		if len(wc.Lint.Findings) == 0 {
			res.Lines = append(res.Lines, TaskCheckLine{State: CheckStatePass, Text: "lint：0 条"})
		} else {
			fail()
			res.Lines = append(res.Lines, TaskCheckLine{State: CheckStateFail,
				Text: fmt.Sprintf("lint：%d 条", len(wc.Lint.Findings))})
			for _, f := range wc.Lint.Findings {
				res.Lines = append(res.Lines, TaskCheckLine{State: CheckStateFail,
					Text: fmt.Sprintf("%s @ %s:%d：%s。怎么改：%s", f.Code, f.File, f.Line, f.Message, f.FixHint)})
			}
		}
	}

	// Hosted page: Hearth answers on the loopback; a proxy from the shell
	// must not be involved, and a wildcard listen is narrowed to 127.0.0.1.
	if decl.EffectiveSource() == WidgetSourcePage || decl.EffectiveSource() == WidgetSourceTemplate {
		base := s.loopbackBase(ctx)
		q := "device=desktop&mode=light"
		if len(decl.Sizes) > 0 {
			q = "size=" + string(decl.Sizes[0]) + "&" + q
		}
		pageURL := base + "/w/" + url.PathEscape(appID) + "/" + name + "?" + q
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			fail()
			res.Lines = append(res.Lines, TaskCheckLine{State: CheckStateFail,
				Text: "托管页请求构造失败 " + pageURL + "：" + err.Error()})
		} else if resp, err := taskHTTPClient.Do(req); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				res.Lines = append(res.Lines, TaskCheckLine{State: CheckStatePass,
					Text: "托管页 HTTP 200 " + pageURL})
			} else {
				fail()
				res.Lines = append(res.Lines, TaskCheckLine{State: CheckStateFail,
					Text: fmt.Sprintf("托管页 HTTP %d %s", resp.StatusCode, pageURL)})
			}
		} else {
			fail()
			res.Lines = append(res.Lines, TaskCheckLine{State: CheckStateFail,
				Text: "托管页不可达 " + pageURL + "（hearth serve 在跑吗？）"})
		}
	}

	// Integration keys: a declared HTTP API auth without a stored key is the
	// user's to fill; it is a wait, not a failure. cli/local sources have no keys.
	integrations := s.integrationsWithHints(ctx, appID, app.Integrations)
	for _, x := range integrations {
		if x.EffectiveKind() != IntegrationKindAPI || x.AuthKind == "" || x.AuthKind == "none" {
			continue
		}
		if x.KeyHint != "" {
			res.Lines = append(res.Lines, TaskCheckLine{State: CheckStatePass,
				Text: "集成 " + x.Name + "：密钥已由 Hearth 代持"})
		} else {
			wait("key")
			res.Lines = append(res.Lines, TaskCheckLine{State: CheckStatePending,
				Text: "集成 " + x.Name + "：等待密钥——用户要在「设置 › 应用详情 › 数据来源与集成」里填写"})
		}
	}
	if missing := missingProfileFields(app, integrations); len(missing) > 0 {
		res.Lines = append(res.Lines, TaskCheckLine{State: CheckStatePass,
			Text: "档案提醒：尚有未登记项（" + strings.Join(missing, "、") + "）；如已探明建议用 app_set_meta 顺手补全"})
	}

	// Measurements: one line per declared size; a preview-only page has no
	// card, so nothing measures it and that is not a wait.
	if len(decl.Sizes) == 0 {
		res.Lines = append(res.Lines, TaskCheckLine{State: CheckStatePass,
			Text: "预览页不做卡片实测（CSP 允许弹窗，允许滚动）"})
	} else {
		for _, sz := range wc.Sizes {
			line := TaskCheckLine{State: measuredLineState(sz.Measured)}
			switch sz.Measured {
			case checkPass:
				line.Text = fmt.Sprintf("实测 %s：无溢出", sz.Size)
			case checkFail:
				fail()
				line.Text = fmt.Sprintf("实测 %s：%s", sz.Size, overflowText(wc.Reports, sz.Size))
			case checkStale:
				wait("measure")
				line.Text = fmt.Sprintf("实测 %s：早于当前版本，重新打开主屏或跑 `hearth widget shoot`", sz.Size)
			default:
				wait("measure")
				line.Text = fmt.Sprintf("实测 %s：没有浏览器打开过就没有；跑 `hearth widget shoot` 或请用户打开一次主屏", sz.Size)
			}
			res.Lines = append(res.Lines, line)
		}
	}

	switch {
	case res.Fail:
		res.Summary = CheckStateFail
	case len(res.Waiting) == 0:
		res.Summary = CheckStatePass
	default:
		res.Summary = CheckStatePass + "（等待用户：" + strings.Join(res.Waiting, "、") + "）"
	}
	return res, nil
}

// measuredLineState maps a size verdict to the check line's state; the two
// missing-measurement verdicts are waits, not failures.
func measuredLineState(measured string) string {
	switch measured {
	case checkPass:
		return CheckStatePass
	case checkFail:
		return CheckStateFail
	}
	return CheckStatePending
}

// overflowText describes what a size's current failing reports measured:
// one clause per report, the device named when it is not the desktop.
func overflowText(reports []WidgetReport, size string) string {
	var parts []string
	for _, rep := range reports {
		if rep.Size != size || rep.Stale || !(rep.OverflowX > 0 || rep.OverflowY > 0 || rep.Empty) {
			continue
		}
		var over []string
		if rep.OverflowX > 0 {
			over = append(over, fmt.Sprintf("横向溢出 %dpx", rep.OverflowX))
		}
		if rep.OverflowY > 0 {
			over = append(over, fmt.Sprintf("纵向溢出 %dpx", rep.OverflowY))
		}
		if rep.Empty {
			over = append(over, "页面空白")
		}
		text := strings.Join(over, "、")
		if rep.Device != "desktop" {
			text = deviceNameOf(rep.Device) + "：" + text
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return "有浏览器报了问题"
	}
	return strings.Join(parts, "；")
}

// agentTaskOpenPublish renders the briefing for creating and publishing a new
// web app (`task=publish` or `HT1-N0-...`). It never looks up an app row.
func (s *UIService) agentTaskOpenPublish(ctx context.Context, via string) (TaskOpenResult, error) {
	base := s.loopbackBase(ctx)
	up := s.serveUp(ctx, base)
	host := strings.TrimSpace(s.d.hostname())
	if host == "" {
		host = "unknown"
	}
	displayName := host
	if info, err := s.SystemInfo(ctx); err == nil {
		if info.Hostname != "" {
			host = info.Hostname
		}
		if info.DisplayName != "" {
			displayName = info.DisplayName
		}
	}
	exe := strings.TrimSpace(s.d.SelfExe)
	if exe == "" {
		exe = "hearth"
	}
	lanURL := strings.TrimRight(s.d.addresses(ctx).Base(), "/") + "/"
	var remoteURL string
	var existingApps []string
	var usedPorts []string
	if s.d.Store != nil {
		remoteURL = RemoteSelfURL(ctx, s.d.Store)
		if apps, err := s.d.Store.Reads().ListApps(ctx); err == nil {
			for _, a := range apps {
				existingApps = append(existingApps, a.ID)
				if u, err := url.Parse(a.LocalURL); err == nil && u.Port() != "" {
					usedPorts = append(usedPorts, u.Port())
				}
			}
		}
	}

	var b strings.Builder
	b.WriteString("# Hearth 任务 · 新建并发布网页应用\n")
	if !up {
		b.WriteString("注意：hearth serve 没有在 " + base + " 运行，或者 --data-dir 与运行实例不一致。\n")
	}
	if via == "mcp" {
		b.WriteString("当前通道：你走的是 MCP，请直接按本文步骤调用对应工具，无需切换到其他入口。\n")
	} else {
		b.WriteString("当前通道：你走的是 CLI（命令路径：" + exe + "），本会话未挂载 Hearth MCP，请直接执行下方命令。\n")
	}
	b.WriteString("Agent 标识：自选固定短名（[a-z0-9._-]{1,32}，如 claude-code、openclaw），后续所有写工具/命令保持一致；请勿联网搜索 Hearth 或翻读源码。\n\n")

	b.WriteString("## 1. 宿主机实时事实\n")
	b.WriteString(fmt.Sprintf("- 宿主机：%s（%s）\n", displayName, host))
	b.WriteString("- 局域网地址：" + lanURL + "\n")
	if remoteURL != "" {
		b.WriteString("- 远程 HTTPS 地址（Tailscale）：" + remoteURL + "\n")
	}
	b.WriteString("- Hearth 二进制路径：" + exe + "\n")
	if len(existingApps) > 0 {
		b.WriteString("- 已有应用 ID（勿重名）：" + strings.Join(existingApps, ", ") + "\n")
	} else {
		b.WriteString("- 已有应用 ID：无\n")
	}
	if len(usedPorts) > 0 {
		b.WriteString("- 已登记本机端口（请避开）：" + strings.Join(usedPorts, ", ") + "\n")
	}
	b.WriteString("\n")

	b.WriteString("## 2. 构建与托管规范\n")
	b.WriteString("- 先简短确认：先和用户简短确认需求与技术方案再动手编码。\n")
	b.WriteString("- 静态站点：在宿主机生成含 `index.html` 的目录后，托管发布即可（`static_path` 须为宿主机绝对路径）。\n")
	b.WriteString("- 带后端服务：仅绑定回环地址 `127.0.0.1:<port>`（严禁监听 `0.0.0.0`），配置宿主机 `systemd --user` 常驻后发布；切勿自行执行 `tailscale serve`。\n")
	b.WriteString("- 完整建档：发布时一并填齐 `description`、`workdir`（宿主机绝对路径）、`service_unit`（若有 systemd 单元）、`icon` 及 `integrations`（支持 `api` / `cli` / `local` 三类数据来源）。\n")
	b.WriteString("- 双网自适应预览：`preview_url` 统一填本机 `local_url`（`http://127.0.0.1:<port>/`），严禁写死 `lan_url` 或 `remote_url`；若启用 `--no-expose`，改用 `widget_set`（`as_preview=true`）制作同源预览页。\n")
	b.WriteString("- 伴生主屏卡片：顺手为新应用配一张主屏组件（若应用已提供 Hearth 标准 `/api/hearth/summary` 可用 `source=template`；其余情况走 `task_open → widget_scaffold → widget_set → widget_shoot → task_check` 闭环定制自由页面）。\n")
	b.WriteString("- 通知与有状态提醒：若应用涉及**到期续期、阈值告警或慢任务**，主动用具体默认方案询问一次是否接入 Hearth 通知（纯计算/静态工具免问）；严禁用浏览器 `localStorage` 存跨端提醒状态，统一做成本机 `127.0.0.1` 轻量守护服务（共享本地状态文件 + `/api/hearth/summary` + 同进程定时检查），严禁在客户端电脑建定时任务；发信优先用宿主机 `" + exe + " notify send --app <id> --dedupe-key <key>`，传入相对 `url`（如 `/?renew=1`），并在 `notify_note` 写明触发规则。\n\n")

	b.WriteString("## 3. 执行步骤（按顺序执行）\n")
	if via == "mcp" {
		b.WriteString("1. 与用户简短确认需求、界面与是否需要提醒后，在宿主机完成应用代码与（若有后端）`127.0.0.1:<port>` systemd 服务。\n")
		b.WriteString("2. 调用 `app_publish` 完成登记与建档（静态站点传 `static_path`，后端服务传 `port` + `service_unit`，并填齐 `description` / `workdir` / `icon` / `integrations` / `notify_note`）。\n")
		b.WriteString("3. 若需设置预览地址，调用 `app_set_meta(app_id=..., agent=..., preview_url=\"http://127.0.0.1:<port>/\")`（`--no-expose` 时改用 `widget_set(..., as_preview=true)`）。\n")
		b.WriteString("4. 为新应用挂载主屏卡片：模板卡直接调用 `widget_set(source=\"template\", ...)`；自由 HTML 卡片请先调用 `task_open(app_id=..., task=\"widget\", size=...)` 按闭环完成并用 `task_check` 验收。\n")
	} else {
		b.WriteString("1. 与用户简短确认需求、界面与是否需要提醒后，在宿主机完成应用代码与（若有后端）`127.0.0.1:<port>` systemd 服务。\n")
		b.WriteString("2. 执行发布命令登记建档：\n")
		b.WriteString("   - 静态站点：`" + exe + " app publish --static <宿主机目录> --name \"<名称>\" --workdir <代码目录> --description \"<说明>\" --agent <agent名> --json`\n")
		b.WriteString("   - 后端服务：`" + exe + " app publish --port <port> --name \"<名称>\" --service-unit <单元名> --workdir <代码目录> --description \"<说明>\" --agent <agent名> --json`\n")
		b.WriteString("3. 如需设置空格预览地址：`" + exe + " app meta <app_id> --preview-url http://127.0.0.1:<port>/ --agent <agent名>`（`--no-expose` 时改用 `app widget set ... --as-preview`）。\n")
		b.WriteString("4. 为新应用挂载主屏卡片：模板卡直接用 `app widget set --source template ...`；自由 HTML 卡片请先执行 `" + exe + " task open <app_id> --task widget --size <s|m|l|xl>` 按闭环完成并用 `task check` 验收。\n")
	}
	b.WriteString("\n## 4. 完成标准\n")
	b.WriteString("应用已成功发布（返回 `lan_url` 及可选 `remote_url`）、档案完整，且伴生组件通过 `task check`（`PASS` 或仅剩「等待实测」）。向用户汇报 `app_id`、访问地址、`notify_key` 配置状态（若有通知）与伴生卡片情况。\n")

	return TaskOpenResult{
		Task:      TaskPublish,
		ServeUp:   up,
		ServeAddr: base,
		Text:      b.String(),
	}, nil
}

// agentTaskOpenIcon renders the briefing for designing and applying an icon to
// one app (`task=icon` or `HT1-I0-...`).
func (s *UIService) agentTaskOpenIcon(ctx context.Context, app App, via string) (TaskOpenResult, error) {
	base := s.loopbackBase(ctx)
	up := s.serveUp(ctx, base)
	exe := strings.TrimSpace(s.d.SelfExe)
	if exe == "" {
		exe = "hearth"
	}

	var def IconDef
	if s.d.Store != nil {
		if raw, err := s.d.Store.Reads().AppIconDef(ctx, app.ID); err == nil {
			def, _ = parseIconDef(raw)
		}
	}
	meta, err := s.iconMeta(ctx, app, def)
	if err != nil {
		meta = IconMeta{Type: "glyph", Glyph: glyphFor(app.Name)}
	}

	scheme, mode, iconStyle := "ink", "system", "color"
	if th, err := s.Theme(ctx); err == nil {
		if th.Params.Scheme != "" {
			scheme = th.Params.Scheme
		}
		if th.Params.Mode != "" {
			mode = th.Params.Mode
		}
		if th.Params.Icons != "" {
			iconStyle = th.Params.Icons
		}
	}

	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Hearth 任务 · 为 %s 制作并设置应用图标\n", app.ID))
	if !up {
		b.WriteString("注意：hearth serve 没有在 " + base + " 运行，或者 --data-dir 与运行实例不一致。\n")
	}
	if via == "mcp" {
		b.WriteString("当前通道：你走的是 MCP，请直接按本文步骤调用对应工具，无需切换到其他入口。\n")
	} else {
		b.WriteString("当前通道：你走的是 CLI（命令路径：" + exe + "），本会话未挂载 Hearth MCP，请直接执行下方命令。\n")
	}
	b.WriteString("Agent 标识：自选固定短名（[a-z0-9._-]{1,32}，如 claude-code、openclaw），后续写工具/命令保持一致；请勿联网搜索 Hearth 或翻读源码。\n\n")

	b.WriteString("## 1. 应用与当前图标事实（实时）\n")
	b.WriteString(fmt.Sprintf("- app_id: %s ｜ 名称：%s ｜ 类型：%s\n", app.ID, app.Name, taskKindLabel(appKind(app))))
	if desc := strings.TrimSpace(app.Description); desc != "" {
		b.WriteString("- 说明：" + desc + "\n")
	}
	b.WriteString(fmt.Sprintf("- 应用地址：本机 %s ｜ 打开地址：%s\n", orFallback(app.LocalURL, "无"), orFallback(app.URL, "无")))
	if carrier := taskCarrierLine(app); carrier != "" {
		b.WriteString("- 运行载体：" + carrier + "\n")
	}
	if app.Workdir != "" {
		b.WriteString("- 代码目录：" + app.Workdir + "\n")
	}
	if app.IconSlug != "" {
		b.WriteString("- 指纹匹配图标库 slug：" + app.IconSlug + "\n")
	}
	b.WriteString(fmt.Sprintf("- 当前图标：%s（type=%s）\n", iconSummaryForPrompt(def, meta), meta.Type))
	if meta.Glyph.Char != "" {
		b.WriteString(fmt.Sprintf("- 首字兜底配色：字「%s」，亮色（bg=%s, fg=%s），暗色（bg=%s, fg=%s）\n",
			meta.Glyph.Char, meta.Glyph.Light.BG, meta.Glyph.Light.FG, meta.Glyph.Dark.BG, meta.Glyph.Dark.FG))
	}
	if def.Src != "" && !strings.HasPrefix(def.Src, "data:image/") {
		b.WriteString("- 已存 icon.src：" + def.Src + "\n")
	}
	if def.Dark != "" && !strings.HasPrefix(def.Dark, "data:image/") {
		b.WriteString("- 已存 icon.dark：" + def.Dark + "\n")
	}
	if def.Mono != "" && !strings.HasPrefix(def.Mono, "data:image/") {
		b.WriteString("- 已存 icon.mono：" + def.Mono + "\n")
	}
	b.WriteString(fmt.Sprintf("- 当前主屏主题：scheme=%s ｜ mode=%s ｜ 图标风格=%s\n\n", scheme, mode, iconStyle))

	b.WriteString("## 2. 图标视觉与和谐规范\n")
	b.WriteString(fmt.Sprintf("- **优先查内置图标库**：若应用是常见开源/自建服务，先查询 `%s/api/iconlib?q=<关键词>`；命中时直接设 `src=\"lib:<slug>\"`。\n", base))
	b.WriteString("- **自建应用手写矢量 SVG**：优先编写干净的 **1:1 正方形 SVG**（`viewBox=\"0 0 64 64\"` 或 `0 0 128 128`，编码为 `data:image/svg+xml;base64,...`，通常 1–4 KB，严禁超过 64 KB）。\n")
	b.WriteString("- **构图与主屏协调**：主体占画布 72%–80%（Hearth 会自动测量边界并归一化到 80%）；选用 1–2 个克制耐看的主色与当前主题协调，避免荧光高饱和、复杂多层渐变、细碎描边或小字号文字；圆角底板推荐 `rx=\"14\"`（64×64），线条推荐 `stroke-linecap=\"round\" stroke-linejoin=\"round\"`。\n")
	b.WriteString("- **亮/暗/单色适配**：避免深墨图形在暗色或纯黑夜间档沉底，亮色图标在暗底对比度不足时同步提供 `dark` 变体；建议附带纯单色剪影 SVG 作为 `mono` 变体（单色模式下由 Hearth 以 `mask-image` 着色为 `--t1`）。\n")
	b.WriteString("- **格式红线**：仅接受 `lib:<slug>`、`data:image/svg+xml;base64,...`、`data:image/png;base64,...`（≤ 64 KB）、`https://...`（< 2048 字符）或单个 Emoji（仅 `src`），严禁传本地文件路径。\n\n")

	b.WriteString("## 3. 执行步骤（按顺序执行）\n")
	if via == "mcp" {
		b.WriteString("1. 确定图标方案：查询图标库或生成 1:1 矢量 SVG 并编码为 `data:image/svg+xml;base64,...`（确认长度 ≤ 65536 字节）。\n")
		b.WriteString(fmt.Sprintf("2. 写入应用图标：调用 `app_set_appearance(agent=%q, app_id=%q, icon={src: \"...\", dark: \"...\", mono: \"...\"})`（可先传 `dry_run=true` 预检，确认无误后 `dry_run=false` 正式写入；仅需主图标时可省略 `dark`/`mono`）。\n",
			"<agent名>", app.ID))
		b.WriteString("3. 向用户汇报：返回 `change_id`（可用于一键撤销）、图标设计说明与已设置的变体。\n")
	} else {
		b.WriteString("1. 确定图标方案：查询图标库或生成 1:1 矢量 SVG 并编码为 `data:image/svg+xml;base64,...`（确认长度 ≤ 65536 字节）。\n")
		b.WriteString(fmt.Sprintf("2. 写入应用图标：运行 `%s app appearance %s --icon '<ref>' [--icon-dark '<darkRef>'] [--icon-mono '<monoRef>'] --agent %s --json`。\n",
			exe, app.ID, "<agent名>"))
		b.WriteString("3. 向用户汇报：返回 `change_id`（可用于一键撤销）、图标设计说明与已设置的变体。\n")
	}
	b.WriteString("\n## 4. 完成标准\n")
	b.WriteString("写入返回 `status: \"applied\"` 与 `change_id` 即完成；遇到 `invalid_icon` 报错时按 `fix_hint` 修正后重试，同一错误重复两次即停下询问用户。\n")

	return TaskOpenResult{
		App:       app.ID,
		Task:      TaskIcon,
		ServeUp:   up,
		ServeAddr: base,
		Text:      b.String(),
	}, nil
}
