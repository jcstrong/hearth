package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jcstrong/hearth/internal/herr"
	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
)

// The starting pages `hearth widget scaffold` prints. Each size (s, m, l, xl)
// has its own golden skeleton that passes every lint check and shows the
// intended hierarchy: single focus on S, split KPIs on M, cockpit list on L,
// and two-column dashboard on XL, with the read-only proxy as the only data
// channel and a「待配置」state instead of an error when the key is not in yet.
const widgetScaffoldHead = `<!doctype html>
<html lang="zh-CN" data-size="__SIZE__">
<head>
<meta charset="utf-8">
<title>组件</title>
<style>
/* Hearth 组件页骨架（__SIZE__，逻辑画布 __W__×__H__）。画布按 width:100%/flex 填满，不写固定宽高；颜色只用 kit 变量。
   常用 kit 变量：文字 --t1/--t2/--t3 ｜ 强调 --accent ｜ 状态 --ok/--warn/--bad ｜ 面与线 --card-2/--line-2/--track ｜ 半透明 color-mix(in oklch, var(--accent) 18%, transparent) */
*{box-sizing:border-box;margin:0;padding:0}
html,body{height:100%}
.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1);font-family:var(--font);font-variant-numeric:tabular-nums;min-width:0}
.wh{display:flex;align-items:center;gap:8px;font-size:12px;font-weight:500;color:var(--t2);height:18px;flex:none;min-width:0}
.wh .ttl{min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.wh .meta{margin-left:auto;font-weight:400;color:var(--t3);white-space:nowrap;flex:none}
.body{flex:1;min-height:0;display:flex;flex-direction:column;justify-content:center;gap:8px;margin-top:8px}
.hero{font-size:var(--hero);font-weight:600;letter-spacing:-.03em;line-height:1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}
.hero small{font-size:.4em;font-weight:500;letter-spacing:0;color:var(--t2);margin-left:4px}
/* .hero 仅放纯数字/比值；节点名、容器名、状态词等文本主焦点改用 .lead */
.lead{font-size:20px;font-weight:600;letter-spacing:-.02em;line-height:1.2;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}
.capn{font-size:12.5px;color:var(--t2);margin-top:4px;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.split{flex:1;min-height:0;display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr);gap:12px;align-items:center;margin-top:8px}
.split.m-split{grid-template-columns:minmax(0,.95fr) minmax(0,1.25fr);align-items:stretch}
.split>.col{min-width:0;min-height:0;display:flex;flex-direction:column;gap:8px}
.kpis{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;min-width:0;align-content:center}
.kpis.stack{grid-template-columns:1fr;gap:6px}
.kpi{background:var(--card-2);border-radius:9px;padding:6px 9px;display:flex;flex-direction:column;gap:2px;min-width:0}
.kpi span{font-size:11px;color:var(--t3);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.kpi strong{font-size:17px;font-weight:600;letter-spacing:-.02em;line-height:1.15;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.kpi strong.ok{color:var(--ok)}
.kpi strong.warn{color:var(--warn)}
.kpi strong.bad{color:var(--bad)}
.panel{background:var(--card-2);border-radius:10px;padding:8px 10px;display:flex;flex-direction:column;min-width:0;min-height:0;overflow:hidden}
.sect{font-size:11px;color:var(--t3);flex:none;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.list{flex:1;min-height:0;overflow:hidden;display:flex;flex-direction:column;margin-top:4px}
.row{display:flex;align-items:center;gap:8px;min-height:26px;flex:1 1 0;font-size:12.5px;color:var(--t1);border-top:1px solid var(--line-2);min-width:0}
.row:first-child{border-top:0}
.row .x{flex:1;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.row .m{margin-left:auto;font-size:11px;color:var(--t3);white-space:nowrap;flex:none}
.foot{margin-top:auto;padding-top:6px;font-size:11px;color:var(--t3);flex:none;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.dot{width:7px;height:7px;border-radius:50%;background:var(--t3);flex:none}
.dot.ok{background:var(--ok)}
.dot.warn{background:var(--warn)}
.dot.bad{background:var(--bad)}
</style>
</head>`

const widgetScaffoldScript = `<script>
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
function setText(id, v){ var el = $(id); if (el) el.textContent = v; }
function setDot(kind){ $('dot').className = 'dot' + (kind ? ' ' + kind : ''); }
function clock(d){ function two(n){ return (n < 10 ? '0' : '') + n; } return two(d.getHours()) + ':' + two(d.getMinutes()); }
function load(){
  getJSON('').then(function(d){
    // TODO: 按真实字段填下面几项
    setText('hero', '—'); setText('unit', ''); setText('capn', '已连接');
    setText('kpi1', '—'); setText('kpi2', '—'); setText('kpi3', '—'); setText('kpi4', '—');
    setText('row1', '—'); setText('row2', '—'); setText('row3', '—'); setText('row4', '—');
    setText('meta', clock(new Date())); setDot('ok');
  }).catch(function(e){
    setText('capn', e.status === 401 ? '待配置密钥：设置 › 应用详情 › 数据来源与集成' : ('取数失败：HTTP ' + (e.status || '?')));
    setDot('warn');
  });
}
load();
</script>
</body>
</html>
`

const widgetScaffoldS = widgetScaffoldHead + `
<body>
<div class="w">
  <div class="wh"><span class="dot" id="dot"></span><span class="ttl" id="title">应用名</span><span class="meta" id="meta"></span></div>
  <div class="body">
    <div class="hero"><span id="hero">—</span><small id="unit"></small></div>
    <div class="capn" id="capn">加载中</div>
  </div>
  <div class="kpis" style="flex:none;margin-top:auto">
    <div class="kpi"><span>指标一</span><strong id="kpi1">—</strong></div>
    <div class="kpi"><span>指标二</span><strong id="kpi2">—</strong></div>
  </div>
</div>
` + widgetScaffoldScript

const widgetScaffoldM = widgetScaffoldHead + `
<body>
<div class="w">
  <div class="wh"><span class="dot" id="dot"></span><span class="ttl" id="title">应用名</span><span class="meta" id="meta"></span></div>
  <div class="split m-split">
    <div class="col">
      <div>
        <div class="hero"><span id="hero">—</span><small id="unit"></small></div>
        <div class="capn" id="capn">加载中</div>
      </div>
      <div class="foot" id="foot"></div>
    </div>
    <div class="kpis">
      <div class="kpi"><span>指标一</span><strong id="kpi1">—</strong></div>
      <div class="kpi"><span>指标二</span><strong id="kpi2">—</strong></div>
      <div class="kpi"><span>指标三</span><strong id="kpi3">—</strong></div>
      <div class="kpi"><span>指标四</span><strong id="kpi4">—</strong></div>
    </div>
  </div>
</div>
` + widgetScaffoldScript

const widgetScaffoldL = widgetScaffoldHead + `
<body>
<div class="w">
  <div class="wh"><span class="dot" id="dot"></span><span class="ttl" id="title">应用名</span><span class="meta" id="meta"></span></div>
  <div class="kpis" style="margin-top:8px;flex:none">
    <div class="kpi"><span>指标一</span><strong id="kpi1">—</strong></div>
    <div class="kpi"><span>指标二</span><strong id="kpi2">—</strong></div>
    <div class="kpi"><span>指标三</span><strong id="kpi3">—</strong></div>
    <div class="kpi"><span>指标四</span><strong id="kpi4">—</strong></div>
  </div>
  <div class="panel" style="flex:1;margin-top:8px">
    <div class="sect" id="capn">加载中</div>
    <div class="list">
      <div class="row"><span class="x">项目一</span><span class="m" id="row1">—</span></div>
      <div class="row"><span class="x">项目二</span><span class="m" id="row2">—</span></div>
      <div class="row"><span class="x">项目三</span><span class="m" id="row3">—</span></div>
    </div>
  </div>
  <div class="foot" id="foot"></div>
</div>
` + widgetScaffoldScript

const widgetScaffoldXL = widgetScaffoldHead + `
<body>
<div class="w">
  <div class="wh"><span class="dot" id="dot"></span><span class="ttl" id="title">应用名</span><span class="meta" id="meta"></span></div>
  <div class="split" style="align-items:stretch">
    <div class="col">
      <div>
        <div class="hero"><span id="hero">—</span><small id="unit"></small></div>
        <div class="capn" id="capn">加载中</div>
      </div>
      <div class="kpis">
        <div class="kpi"><span>指标一</span><strong id="kpi1">—</strong></div>
        <div class="kpi"><span>指标二</span><strong id="kpi2">—</strong></div>
        <div class="kpi"><span>指标三</span><strong id="kpi3">—</strong></div>
        <div class="kpi"><span>指标四</span><strong id="kpi4">—</strong></div>
      </div>
      <div class="foot" id="foot"></div>
    </div>
    <div class="col panel">
      <div class="sect">明细列表</div>
      <div class="list">
        <div class="row"><span class="x">项目一</span><span class="m" id="row1">—</span></div>
        <div class="row"><span class="x">项目二</span><span class="m" id="row2">—</span></div>
        <div class="row"><span class="x">项目三</span><span class="m" id="row3">—</span></div>
        <div class="row"><span class="x">项目四</span><span class="m" id="row4">—</span></div>
      </div>
    </div>
  </div>
</div>
` + widgetScaffoldScript

func scaffoldTemplateForSize(size uikit.Size) string {
	switch size {
	case uikit.SizeS:
		return widgetScaffoldS
	case uikit.SizeL:
		return widgetScaffoldL
	case uikit.SizeXL:
		return widgetScaffoldXL
	default:
		return widgetScaffoldM
	}
}

// WidgetScaffold renders the starting page for one size. appID and
// integration fill the proxy path; empty ones stay as the placeholders
// <app_id> and <integration>, and the note above it says where to look them
// up. The page passes the lint of every size, with and without placeholders.
func WidgetScaffold(size uikit.Size, appID, integration string) string {
	if !size.Valid() || size == uikit.SizeIcon {
		size = uikit.SizeM
	}
	w, h := uikit.Dims(size, false)
	note := "// 路径已按这个应用和它的集成填好；换集成时只改 <name> 一段。"
	if appID == "" || integration == "" {
		note = "// 占位符 <app_id>、<integration> 要换成真实值：app_id 见 `hearth app list`，集成名见 `hearth app context <app_id> --json` 的「数据来源与集成」；" +
			"还没有集成时先 `hearth app meta <app_id> --integration '<name>|<url>|<说明>' --agent <agent名>` 登记。"
	}
	r := strings.NewReplacer(
		"__SIZE__", string(size),
		"__W__", fmt.Sprint(w*100+(w-1)*12),
		"__H__", fmt.Sprint(h*100+(h-1)*12),
		"__PROXY_NOTE__", note,
		// Filled values go out percent-encoded, as the home screen prompt
		// writes the same path: a name with a space or a slash must survive
		// the fetch.
		"__APP__", orPlaceholder(url.PathEscape(appID), "<app_id>"),
		"__INTEGRATION__", orPlaceholder(url.PathEscape(integration), "<integration>"),
	)
	return r.Replace(scaffoldTemplateForSize(size))
}

func orPlaceholder(v, ph string) string {
	if v == "" {
		return ph
	}
	return v
}

// AgentScaffold is the entry the CLI and the MCP tool call: it validates the
// size, fills the first registered integration when none is named, and
// renders the page. Read-only; an app that does not exist stays an error.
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
	return WidgetScaffold(size, appID, integration), nil
}

// ScaffoldLintFindings runs the widget lint of one size over the scaffold.
// It is exported so the tests of the CLI and MCP entries can share the
// promise with the service's own test.
func ScaffoldLintFindings(size uikit.Size, appID, integration string) []widgetlint.Finding {
	return widgetlint.HTML("index.html", []byte(WidgetScaffold(size, appID, integration)),
		widgetlint.Options{Sizes: []uikit.Size{size}})
}

const previewScaffoldHTML = `<!doctype html>
<html lang="zh-CN" data-orient="__ORIENT__">
<head>
<meta charset="utf-8">
<title>交互预览</title>
<style>
/* Hearth 交互预览页骨架（__ORIENT__，画幅 __W__×__H__）。允许内部滚动（overflow-y:auto）和 target="_blank" 弹窗；颜色只用 kit 变量。
   常用 kit 变量：文字 --t1/--t2/--t3 ｜ 强调 --accent ｜ 状态 --ok/--warn/--bad ｜ 面与线 --card-2/--line-2/--track ｜ 半透明 color-mix(in oklch, var(--accent) 18%, transparent) */
*{box-sizing:border-box;margin:0;padding:0}
html,body{height:100%}
.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1);font-family:var(--font);font-variant-numeric:tabular-nums;min-width:0;gap:10px}
.hd{display:flex;align-items:center;gap:8px;font-size:13px;font-weight:600;color:var(--t1);flex:none;min-width:0}
.hd .ttl{min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.hd .meta{margin-left:auto;font-size:11px;font-weight:400;color:var(--t3);white-space:nowrap;flex:none}
.kpis{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;flex:none;min-width:0}
.kpi{background:var(--card-2);border-radius:9px;padding:8px 10px;display:flex;flex-direction:column;gap:2px;min-width:0}
.kpi span{font-size:11px;color:var(--t3);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.kpi strong{font-size:18px;font-weight:600;letter-spacing:-.02em;line-height:1.1;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.scroller{flex:1;min-height:0;overflow-y:auto;display:flex;flex-direction:column;gap:8px}
[data-orient=landscape] .scroller{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));align-content:start}
.item{display:flex;align-items:center;gap:10px;padding:10px 12px;border-radius:10px;background:var(--card-2);border:1px solid var(--line-2);color:inherit;text-decoration:none;min-width:0}
.item:hover{border-color:var(--accent)}
.item .main{flex:1;min-width:0}
.item .t{font-size:13px;font-weight:500;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.item .sub{font-size:11px;color:var(--t2);margin-top:2px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.item .m{font-size:11px;color:var(--t3);white-space:nowrap;flex:none}
.actions{display:flex;align-items:center;gap:8px;flex:none;padding-top:4px;border-top:1px solid var(--line-2)}
.act{height:30px;padding:0 12px;border-radius:8px;border:1px solid var(--line-2);background:var(--card-2);color:var(--t1);font-family:inherit;font-size:12px;font-weight:500;cursor:pointer;display:inline-flex;align-items:center;gap:6px;text-decoration:none;white-space:nowrap}
.act:hover{border-color:var(--accent)}
.act.pri{margin-left:auto;background:var(--accent);border-color:var(--accent);color:var(--canvas)}
.dot{width:7px;height:7px;border-radius:50%;background:var(--t3);flex:none}
.dot.ok{background:var(--ok)}
.dot.warn{background:var(--warn)}
.state{font-size:12px;color:var(--t2);padding:12px 0}
</style>
</head>
<body>
<div class="w">
  <div class="hd"><span class="dot" id="dot"></span><span class="ttl" id="title">交互预览</span><span class="meta" id="meta"></span></div>
  <div class="kpis">
    <div class="kpi"><span>概览一</span><strong id="kpi1">—</strong></div>
    <div class="kpi"><span>概览二</span><strong id="kpi2">—</strong></div>
  </div>
  <div class="scroller" id="list"><div class="state" id="state">加载中</div></div>
  <div class="actions">
    <button type="button" class="act" id="refreshBtn">刷新</button>
    <a class="act pri" id="openApp" href="#" target="_blank" rel="noopener">打开应用 ↗</a>
  </div>
</div>
<script>
// 数据只经 Hearth 只读代理（相对路径，页面内免密，密钥由服务端注入）；只能 GET。
// 预览页外链优先使用应用的外网 HTTPS 地址（主屏可能经 Tailscale HTTPS 打开）。
// 仅全幅媒体/画布等不宜在页内放底栏或需贴合比例的预览页，才按需使用 window.hearth.previewBar 与 window.hearth.preview.setAspect/resetAspect（普通列表/看板留空）。
__PROXY_NOTE__
var PROXY = '/api/apps/__APP__/integrations/__INTEGRATION__/proxy/';
function getJSON(path){
  return fetch(PROXY + path, {cache:'no-store'}).then(function(r){
    if (!r.ok){ var e = new Error('HTTP ' + r.status); e.status = r.status; throw e; }
    return r.json();
  });
}
function $(id){ return document.getElementById(id); }
function setDot(kind){ $('dot').className = 'dot' + (kind ? ' ' + kind : ''); }
function load(){
  getJSON('').then(function(d){
    // TODO: 按真实字段填摘要并渲染列表项，每项可用 <a class="item" href="..." target="_blank" rel="noopener">
    $('kpi1').textContent = '—'; $('kpi2').textContent = '—';
    $('state').textContent = '已连接（待填充字段）';
    setDot('ok');
  }).catch(function(e){
    $('state').textContent = e.status === 401 ? '待配置密钥：设置 › 应用详情 › 数据来源与集成' : ('取数失败：HTTP ' + (e.status || '?'));
    setDot('warn');
  });
}
$('refreshBtn').addEventListener('click', load);
load();
</script>
</body>
</html>
`

// PreviewScaffold renders a starting interactive preview page for portrait or
// landscape orientation. It passes widgetlint with Options{Preview: true}.
func PreviewScaffold(orientation, appID, integration string) string {
	w, h, orient := 420, 712, "portrait"
	if orientation == "landscape" {
		w, h, orient = 1160, 720, "landscape"
	}
	note := "// 路径已按这个应用和它的集成填好；换集成时只改 <name> 一段。"
	if appID == "" || integration == "" {
		note = "// 占位符 <app_id>、<integration> 要换成真实值：app_id 见 `hearth app list`，集成名见 `hearth app context <app_id> --json` 的「数据来源与集成」；" +
			"还没有集成时先 `hearth app meta <app_id> --integration '<name>|<url>|<说明>[|<auth_kind>|<auth_name>]' --agent <agent名>` 登记。"
	}
	r := strings.NewReplacer(
		"__ORIENT__", orient,
		"__W__", fmt.Sprint(w),
		"__H__", fmt.Sprint(h),
		"__PROXY_NOTE__", note,
		"__APP__", orPlaceholder(url.PathEscape(appID), "<app_id>"),
		"__INTEGRATION__", orPlaceholder(url.PathEscape(integration), "<integration>"),
	)
	return r.Replace(previewScaffoldHTML)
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
	return PreviewScaffold(orientation, appID, integration), nil
}

// PreviewScaffoldLintFindings runs preview-mode widget lint over PreviewScaffold.
func PreviewScaffoldLintFindings(orientation, appID, integration string) []widgetlint.Finding {
	return widgetlint.HTML("index.html", []byte(PreviewScaffold(orientation, appID, integration)),
		widgetlint.Options{Preview: true, PreviewOrientation: orientation})
}
