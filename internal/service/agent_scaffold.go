package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/jcstrong/hearth/internal/uikit"
	"github.com/jcstrong/hearth/internal/widgetlint"
)

// The starting page `hearth widget scaffold` prints. It passes every lint
// check of every size — a test keeps that true — and shows the shape a card
// needs: header row, hero, two rows, footer, the read-only proxy as the only
// data channel, and a「待配置」state instead of an error when the key is not
// in yet.
const widgetScaffoldHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>组件</title>
<style>
/* Hearth 组件页骨架（__SIZE__，逻辑画布 __W__×__H__）。画布按 width:100%/flex 填满，不写固定宽高；颜色只用 kit 变量。 */
*{box-sizing:border-box;margin:0;padding:0}
html,body{height:100%}
.w{display:flex;flex-direction:column;height:100%;padding:var(--pad);color:var(--t1);font-family:var(--font);min-width:0}
.wh{display:flex;align-items:center;gap:8px;font-size:12px;font-weight:500;color:var(--t2);min-width:0}
.wh .meta{margin-left:auto;font-weight:400;color:var(--t3);white-space:nowrap}
.body{flex:1;min-height:0;display:flex;flex-direction:column;justify-content:center;gap:10px}
.hero{font-size:var(--hero);font-weight:600;letter-spacing:-.03em;line-height:1;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}
.hero small{font-size:.4em;font-weight:500;letter-spacing:0;color:var(--t2);margin-left:4px}
.capn{font-size:13px;color:var(--t2);margin-top:6px;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.row{display:flex;align-items:center;min-height:20px;font-size:12px;color:var(--t2);min-width:0}
.row .m{margin-left:auto;color:var(--t3);white-space:nowrap;min-width:0;overflow:hidden;text-overflow:ellipsis}
.foot{margin-top:8px;font-size:11px;color:var(--t3);min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.dot{width:7px;height:7px;border-radius:50%;background:var(--t3);flex:none}
.dot.ok{background:var(--ok)}
.dot.warn{background:var(--warn)}
.dot.bad{background:var(--bad)}
</style>
</head>
<body>
<div class="w">
  <div class="wh"><span class="dot" id="dot"></span><span id="title">应用名</span><span class="meta" id="meta"></span></div>
  <div class="body">
    <div>
      <div class="hero"><span id="hero">—</span><small id="unit"></small></div>
      <div class="capn" id="capn">加载中</div>
    </div>
    <div class="row"><span>一项</span><span class="m" id="row1">—</span></div>
    <div class="row"><span>另一项</span><span class="m" id="row2">—</span></div>
  </div>
  <div class="foot" id="foot"></div>
</div>
<script>
// 数据只经 Hearth 只读代理（相对路径，页面内免密，密钥由服务端注入）；只能 GET。
// 拿不到数据时显示「待配置」，不报错、不重试风暴。
// __PROXY_NOTE__
var PROXY = '/api/apps/__APP__/integrations/__INTEGRATION__/proxy/';
function getJSON(path){
  return fetch(PROXY + path, {cache:'no-store'}).then(function(r){
    if (!r.ok){ var e = new Error('HTTP ' + r.status); e.status = r.status; throw e; }
    return r.json();
  });
}
function $(id){ return document.getElementById(id); }
function setDot(kind){ $('dot').className = 'dot' + (kind ? ' ' + kind : ''); }
function clock(d){ function two(n){ return (n < 10 ? '0' : '') + n; } return two(d.getHours()) + ':' + two(d.getMinutes()); }
function load(){
  getJSON('').then(function(d){
    // TODO: 按真实字段填下面几项
    $('hero').textContent = '—'; $('unit').textContent = ''; $('capn').textContent = '';
    $('row1').textContent = '—'; $('row2').textContent = '—';
    $('meta').textContent = clock(new Date()); setDot('ok');
  }).catch(function(e){
    $('capn').textContent = e.status === 401 ? '待配置密钥：设置 › 应用详情 › 集成的 API' : ('取数失败：HTTP ' + (e.status || '?'));
    setDot('warn');
  });
}
load();
</script>
</body>
</html>
`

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
		note = "// 占位符 <app_id>、<integration> 要换成真实值：app_id 见 `hearth app list`，集成名见 `hearth app context <app_id> --json` 的「集成的 API」；" +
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
	return r.Replace(widgetScaffoldHTML)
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
	if appID != "" && integration == "" {
		integration = s.firstIntegrationName(ctx, appID)
	}
	return WidgetScaffold(size, appID, integration), nil
}

// firstIntegrationName is the first integration an app declares, by stored
// order; "" when it has none or the list does not parse.
func (s *UIService) firstIntegrationName(ctx context.Context, appID string) string {
	app, err := getApp(ctx, s.d.Store.Reads(), appID)
	if err != nil {
		return ""
	}
	xs := parseIntegrations(app.Integrations)
	if len(xs) == 0 {
		return ""
	}
	return xs[0].Name
}

// ScaffoldLintFindings runs the widget lint of one size over the scaffold.
// It is exported so the tests of the CLI and MCP entries can share the
// promise with the service's own test.
func ScaffoldLintFindings(size uikit.Size, appID, integration string) []widgetlint.Finding {
	return widgetlint.HTML("index.html", []byte(WidgetScaffold(size, appID, integration)),
		widgetlint.Options{Sizes: []uikit.Size{size}})
}
