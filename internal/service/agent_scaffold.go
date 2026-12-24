package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/i18n"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
)

// widgetStarter is the page `hearth widget scaffold` prints for every card
// size: the platform plumbing and nothing else. It passes every lint check and
// carries the read-only proxy as the only data channel, a「待配置」state
// instead of an error when the key is not in yet, and the sizing rules of the
// canvas — and no layout: the box is the agent's to design, as task open says.
// Hearth constrains safety, theme tokens, the canvas and the data channel;
// where every card starts, every card ends up looking the same.
const widgetStarter = `<!doctype html>
<html lang="zh-CN" data-size="__SIZE__">
<head>
<meta charset="utf-8">
<title>组件</title>
<style>
/* Hearth 组件页起步页（__SIZE__，逻辑画布 __W__×__H__）。仅含平台管线：数据通道、占位态与防裁切。
   版式在 <main> 内按数据形态自行设计（全出血封面卡可覆写 .w{padding:0}）；kit 变量与原语见任务单第 4 节；颜色仅用 kit 变量，不写超出画布的固定宽高。 */
main{flex:1;min-height:0;min-width:0;display:flex;flex-direction:column}
.state{flex:1;min-height:0;display:grid;place-items:center;font-size:12.5px;color:var(--t2);text-align:center}
</style>
</head>
<body>
<div class="w"><main id="app"><div class="state" id="state">加载中</div></main></div>
<script>
// 数据只经 Hearth 只读代理（相对路径，页面内免密，密钥由服务端注入）；只能 GET。
// 拿不到数据时显示「待配置」，不报错、不重试风暴。
__PROXY_NOTE__
var PROXY = '/api/apps/__APP__/integrations/__INTEGRATION__/proxy/';
function getJSON(path){
  return fetch(PROXY + path, {cache:'no-store'}).then(function(r){
    if (!r.ok){ var e = new Error('HTTP ' + r.status); e.status = r.status; throw e; }
    return r.json();
  });
}
function $(id){ return document.getElementById(id); }
function showState(msg){
  var app = $('app');
  if (!app) return;
  app.innerHTML = '';
  var el = document.createElement('div');
  el.className = 'state';
  el.id = 'state';
  el.textContent = msg;
  app.appendChild(el);
}
function render(d){
  // TODO: 按你的设计渲染 #app 内容，保留 getJSON 与 401/错误兜底逻辑。
}
getJSON('').then(render).catch(function(e){
  showState(e.status === 401 ? '待配置密钥：设置 › 应用详情 › 数据来源与集成' : ('取数失败：HTTP ' + (e.status || '?')));
});
</script>
</body>
</html>
`

// previewStarter is the page `hearth widget scaffold --task preview` prints for
// portrait or landscape orientation: the platform plumbing without a preset
// layout, so preview pages do not all collapse into the same header+KPIs+list.
const previewStarter = `<!doctype html>
<html lang="zh-CN" data-orient="__ORIENT__">
<head>
<meta charset="utf-8">
<title>交互预览</title>
<style>
/* Hearth 交互预览页起步页（__ORIENT__，画幅 __W__×__H__）。仅含平台管线：数据通道、占位态与基础容器。
   允许内部纵向滚动（overflow-y:auto）与只读交互（筛选/切换/target="_blank" 外链）；版式在 <main> 内按内容形态自行设计，颜色仅用 kit 变量。 */
main{flex:1;min-height:0;min-width:0;display:flex;flex-direction:column}
.state{flex:1;min-height:0;display:grid;place-items:center;font-size:12.5px;color:var(--t2);text-align:center}
</style>
</head>
<body>
<div class="w"><main id="app"><div class="state" id="state">加载中</div></main></div>
<script>
// 数据只经 Hearth 只读代理（相对路径，页面内免密，密钥由服务端注入）；只能 GET。
// 预览页外链优先使用应用的外网 HTTPS 地址（主屏可能经 Tailscale HTTPS 打开），写操作用 target="_blank" rel="noopener" 打开原应用。
// 仅全幅媒体/画布等不宜在页内放底栏或需贴合比例的预览页，才按需使用 window.hearth.previewBar 与 window.hearth.preview.setAspect/resetAspect（普通页面留空）。
__PROXY_NOTE__
var PROXY = '/api/apps/__APP__/integrations/__INTEGRATION__/proxy/';
function getJSON(path){
  return fetch(PROXY + path, {cache:'no-store'}).then(function(r){
    if (!r.ok){ var e = new Error('HTTP ' + r.status); e.status = r.status; throw e; }
    return r.json();
  });
}
function $(id){ return document.getElementById(id); }
function showState(msg){
  var app = $('app');
  if (!app) return;
  app.innerHTML = '';
  var el = document.createElement('div');
  el.className = 'state';
  el.id = 'state';
  el.textContent = msg;
  app.appendChild(el);
}
function render(d){
  // TODO: 按你的设计渲染 #app 交互界面，保留 getJSON 与 401/错误兜底逻辑。
}
getJSON('').then(render).catch(function(e){
  showState(e.status === 401 ? '待配置密钥：设置 › 应用详情 › 数据来源与集成' : ('取数失败：HTTP ' + (e.status || '?')));
});
</script>
</body>
</html>
`

func scaffoldProxyNote(appID, integration string) string {
	if appID == "" || integration == "" {
		return "// 占位符 <app_id>、<integration> 要换成真实值：app_id 见 `hearth app list`，集成名见 `hearth app context <app_id> --json` 的「数据来源与集成」；" +
			"还没有集成时先 `hearth app meta <app_id> --integration '<name>|<url>|<说明>' --agent <agent名>` 登记。"
	}
	return "// 路径已按这个应用和它的集成填好；换集成时只改 <name> 一段。"
}

// WidgetScaffold renders the starting page of one size: the platform plumbing
// without a layout. appID and integration fill the proxy path; empty ones stay
// as the placeholders <app_id> and <integration>, and the note above it says
// where to look them up. The page passes the lint of every size, with and
// without placeholders.
func WidgetScaffold(size uikit.Size, appID, integration string) string {
	if !size.Valid() || size == uikit.SizeIcon {
		size = uikit.SizeM
	}
	w, h := uikit.Dims(size, false)
	r := strings.NewReplacer(
		"__SIZE__", string(size),
		"__W__", fmt.Sprint(w*100+(w-1)*12),
		"__H__", fmt.Sprint(h*100+(h-1)*12),
		"__PROXY_NOTE__", scaffoldProxyNote(appID, integration),
		// Filled values go out percent-encoded, as the home screen prompt
		// writes the same path: a name with a space or a slash must survive
		// the fetch.
		"__APP__", orPlaceholder(url.PathEscape(appID), "<app_id>"),
		"__INTEGRATION__", orPlaceholder(url.PathEscape(integration), "<integration>"),
	)
	return r.Replace(widgetStarter)
}

func orPlaceholder(v, ph string) string {
	if v == "" {
		return ph
	}
	return v
}

// AgentScaffold is the entry the CLI and the MCP tool call for the starting
// page: it validates the size, fills the first registered integration when
// none is named, and renders the page. Read-only; an app that does not exist
// stays an error.
func (s *UIService) AgentScaffold(ctx context.Context, size uikit.Size, appID, integration string) (string, error) {
	if size == "" {
		size = uikit.SizeM
	}
	if !size.Valid() || size == uikit.SizeIcon {
		return "", herrNewInvalidSize(size)
	}
	if appID != "" {
		app, err := getApp(ctx, s.d.Store.Reads(), appID)
		if err != nil {
			return "", err
		}
		if integration == "" {
			if xs := parseIntegrations(app.Integrations); len(xs) > 0 {
				integration = xs[0].Name
			}
		}
	}
	html := WidgetScaffold(size, appID, integration)
	if s.locale(ctx) == i18n.LocaleEN {
		html = localizeScaffoldEN(html)
	}
	return html, nil
}

func localizeScaffoldEN(html string) string {
	return strings.NewReplacer(
		`lang="zh-CN"`, `lang="en"`,
		`<title>组件</title>`, `<title>Widget</title>`,
		`<title>交互预览</title>`, `<title>Interactive Preview</title>`,
		`>加载中<`, `>Loading<`,
		`'待配置密钥：设置 › 应用详情 › 数据来源与集成'`, `'API key not configured: Settings › App › Data Sources & Integrations'`,
		`'取数失败：HTTP '`, `'Fetch failed: HTTP '`,
	).Replace(html)
}

// ScaffoldLintFindings runs the widget lint of one size over the starting page.
// It is exported so the tests of the CLI and MCP entries can share the
// promise with the service's own test.
func ScaffoldLintFindings(size uikit.Size, appID, integration string) []widgetlint.Finding {
	return widgetlint.HTML("index.html", []byte(WidgetScaffold(size, appID, integration)),
		widgetlint.Options{Sizes: []uikit.Size{size}})
}

// PreviewScaffold renders a layout-free starting interactive preview page for
// portrait or landscape orientation. It passes widgetlint with Options{Preview: true}.
func PreviewScaffold(orientation, appID, integration string) string {
	w, h, orient := 420, 712, "portrait"
	if orientation == "landscape" {
		w, h, orient = 1160, 720, "landscape"
	}
	r := strings.NewReplacer(
		"__ORIENT__", orient,
		"__W__", fmt.Sprint(w),
		"__H__", fmt.Sprint(h),
		"__PROXY_NOTE__", scaffoldProxyNote(appID, integration),
		"__APP__", orPlaceholder(url.PathEscape(appID), "<app_id>"),
		"__INTEGRATION__", orPlaceholder(url.PathEscape(integration), "<integration>"),
	)
	return r.Replace(previewStarter)
}

// AgentPreviewScaffold resolves the app's first integration (when none is
// named) and orientation (when empty) and renders the preview scaffold.
func (s *UIService) AgentPreviewScaffold(ctx context.Context, orientation, appID, integration string) (string, error) {
	if orientation != "" && orientation != "portrait" && orientation != "landscape" && orientation != "auto" {
		return "", herr.New("invalid_argument", fmt.Sprintf("orientation %q is invalid", orientation), "use portrait or landscape")
	}
	if appID != "" {
		app, err := getApp(ctx, s.d.Store.Reads(), appID)
		if err != nil {
			return "", err
		}
		if orientation == "" {
			orientation = previewStateOf(app).Orientation
		}
		if integration == "" {
			if xs := parseIntegrations(app.Integrations); len(xs) > 0 {
				integration = xs[0].Name
			}
		}
	}
	html := PreviewScaffold(orientation, appID, integration)
	if s.locale(ctx) == i18n.LocaleEN {
		html = localizeScaffoldEN(html)
	}
	return html, nil
}

// PreviewScaffoldLintFindings runs preview-mode widget lint over PreviewScaffold.
func PreviewScaffoldLintFindings(orientation, appID, integration string) []widgetlint.Finding {
	return widgetlint.HTML("index.html", []byte(PreviewScaffold(orientation, appID, integration)),
		widgetlint.Options{Preview: true, PreviewOrientation: orientation})
}
