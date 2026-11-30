// Mock stand-in HTML for the official `containers` app: its size page
// (/w/containers/summary, loaded via srcdoc on the home screen) and its full
// page (/apps/containers/). Colours use semantic CSS variables only.
import type { Mode, Size, TokenSet } from './types'

const WIDGET_STYLE = `
.w{min-width:0}
.w>*{flex-shrink:0}
.wh{min-width:0}
.wh-t{min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.wh .meta{white-space:nowrap;padding-left:8px;flex:none}
.dotline{width:7px;height:7px;border-radius:50%;background:var(--ok);flex:none}
.dotline.warn{background:var(--warn-dot)}
.dotline.bad{background:var(--bad)}
.dotline.off{background:var(--t3)}
.foot{display:flex;align-items:center;gap:8px;white-space:nowrap;min-width:0}
.foot>span:first-child{min-width:0;overflow:hidden;text-overflow:ellipsis}
.foot .r{margin-left:auto;flex:none}
.foot.errfoot{white-space:normal;line-height:1.4;display:block}
.na{font-style:normal;color:var(--t3)}
.warnt{color:var(--warn)}
.sep{opacity:.7;padding:0 3px}
.sx{background:var(--ok);opacity:.82;flex:none}
.sx.paused,.sx.created,.sx.removing,.sx.unknown{background:var(--t3);opacity:.55}
.sx.exited{background:var(--exited);opacity:1}
.sx.restarting{background:var(--warn-dot);opacity:1}
.sx.dead{background:var(--bad);opacity:1}
.sd{width:7px;height:7px;border-radius:50%}
.sl-pill{font-size:10.5px;font-weight:500;padding:1px 6px;border-radius:5px;background:var(--card);color:var(--t3);white-space:nowrap;flex:none}
.sl-pill.exited{color:var(--exited);background:color-mix(in srgb,var(--exited) 14%,transparent)}
.sl-pill.restarting{color:var(--warn);background:color-mix(in srgb,var(--warn-dot) 18%,transparent)}
.sl-pill.dead{color:var(--bad);background:color-mix(in srgb,var(--bad) 14%,transparent)}
.comp-bar{display:flex;height:5px;border-radius:999px;background:var(--track);overflow:hidden;gap:2px;flex:none}
.comp-bar i{display:block;height:100%;border-radius:999px;min-width:4px}
.comp-bar i.run{background:var(--ok)}
.comp-bar i.rs{background:var(--warn-dot)}
.comp-bar i.ex{background:var(--exited)}
.comp-bar i.dead{background:var(--bad)}
.comp-bar i.off{background:var(--t3)}
.mbody{display:flex;gap:10px;align-items:stretch;margin-top:8px;flex:1;min-height:0;min-width:0}
.msum{width:128px;flex:none;background:var(--card-2);border-radius:10px;padding:9px 10px;display:flex;flex-direction:column;justify-content:space-between;gap:6px;min-width:0}
.msum-top{display:flex;align-items:center;justify-content:space-between;gap:4px;font-size:11px;color:var(--t3)}
.msum-tag{font-size:10px;font-weight:600;color:var(--warn);white-space:nowrap}
.msum-num{font-size:24px;font-weight:600;letter-spacing:-.035em;line-height:1;color:var(--t1);white-space:nowrap}
.msum-num small{font-size:12px;font-weight:500;color:var(--t3);margin-left:2px;letter-spacing:0}
.msum-sub{font-size:11px;color:var(--t3);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.mlist{flex:1;min-width:0;background:var(--card-2);border-radius:10px;padding:4px 10px;display:flex;flex-direction:column;justify-content:center;overflow:hidden}
.trow{display:flex;align-items:center;gap:7px;flex:1 1 0;min-height:0;font-size:12px;min-width:0}
.trow+.trow{border-top:1px solid var(--line-2)}
.trow .x{flex:1;min-width:0;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.trow .m{font-size:11.5px;font-weight:500;color:var(--t2);white-space:nowrap;flex:none}
.lkpis{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px;margin-top:8px;flex:none}
.lkpi{background:var(--card-2);border-radius:9px;padding:7px 9px;display:flex;flex-direction:column;gap:4px;min-width:0}
.lkpi>span{font-size:10.5px;color:var(--t3);white-space:nowrap}
.lkpi strong{font-size:19px;font-weight:600;letter-spacing:-.03em;line-height:1.05;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.lkpi strong.ok{color:var(--ok)}
.lkpi strong.warn{color:var(--warn)}
.lkpi strong small{font-size:11px;font-weight:500;color:var(--t3);margin-left:1px;letter-spacing:0}
.l-bar{margin-top:6px}
.sect{display:flex;align-items:center;gap:8px;font-size:11px;color:var(--t3);height:16px;margin-top:8px;white-space:nowrap;min-width:0}
.sect .r{margin-left:auto;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}
.list{display:flex;flex-direction:column;min-width:0;margin-top:2px;flex:1;min-height:0;overflow:hidden}
.crow{display:flex;align-items:center;gap:8px;font-size:12.5px;flex:none}
.crow+.crow{border-top:1px solid var(--line-2)}
.cname{flex:1;min-width:0;color:var(--t1);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.mbar{width:44px;height:4px;border-radius:2px;background:var(--track);overflow:hidden;flex:none}
.mbar i{display:block;height:100%;border-radius:2px;background:var(--accent)}
.cmem{font-size:11.5px;font-weight:500;color:var(--t2);white-space:nowrap;flex:none;min-width:48px;text-align:right}
.errline{font-size:13px;color:var(--t2);margin-top:10px}
.errsub{font-size:11px;color:var(--t3);margin-top:2px;line-height:1.4}
.w[data-v=nano] .errline{margin-top:3px;font-size:12px;line-height:1.3}
.w[data-v=nano] .errsub{font-size:10px;line-height:1.35}
.w[data-v=nano] .errline,.w[data-v=nano] .errsub{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden}
.w[data-v=nano] .foot{font-size:10px;line-height:1.35}
.w[data-v=nano] .foot.errfoot{margin-top:1px}
`

const WIDGET_SCRIPT = `
(() => {
  'use strict';
  const root = document.documentElement;
  const card = document.querySelector('.w');
  const seed = JSON.parse(document.querySelector('script[type="application/json"]').textContent);
  const size = seed.size === 'l' ? 'l' : 'm';
  const phone = seed.device === 'phone';
  root.dataset.device = phone ? 'phone' : 'desktop';

  function el(tag, cls, text) {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    if (text != null) node.textContent = String(text);
    return node;
  }

  const WHY = {
    missing: {t: '这台机器上没有找到 Docker', s: '装好 Docker 之后会自动列出容器。'},
    denied: {t: 'Hearth 没有权限读取 Docker', s: '要把 Hearth 的用户加进 docker 组。'},
    down: {t: 'Docker 没有在运行', s: 'Docker 启动之后会自动列出容器。'},
    any: {t: '这台机器上读不到 Docker', s: '装好 Docker 并让 Hearth 能读取之后，会自动列出容器。'},
  };
  const SL = {running: '运行中', paused: '已暂停', restarting: '重启中', exited: '已退出', created: '已创建', removing: '移除中', dead: '已失效'};
  const has = (o, k) => Object.prototype.hasOwnProperty.call(o, k);
  const stateLabel = s => has(SL, s) ? SL[s] : '未知';
  const tone = c => has(SL, c.state) ? c.state : 'unknown';
  const live = c => c.state === 'running' || c.state === 'paused';
  const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
  const trim1 = v => String(+(+v).toFixed(1));
  const KiB = 1024, MiB = 1048576, GiB = 1073741824, TiB = 1099511627776;
  function fmtBytes(b) {
    if (b == null || !isFinite(b)) return null;
    if (b >= TiB) return trim1(b / TiB) + ' TB';
    if (b >= GiB) return (b / GiB >= 100 ? String(Math.round(b / GiB)) : trim1(b / GiB)) + ' GB';
    if (b >= MiB) return trim1(b / MiB) + ' MB';
    return Math.round(b / KiB) + ' KB';
  }
  const clock = at => (/\\dT(\\d\\d:\\d\\d:\\d\\d)/.exec(String(at || '')) || [])[1] || '';

  function parseSeed(status, body) {
    if (status !== 200) {
      return body && body.error && body.error.code === 'metrics_unsupported' ? {kind: 'linux'} : {kind: 'retry'};
    }
    const at = String(body.at || ''), host = typeof body.hostname === 'string' ? body.hostname : '';
    if (body.containers && Array.isArray(body.containers.list)) {
      const list = body.containers.list.map(c => ({
        name: String(c.name || ''),
        state: String(c.state || ''),
        mem: typeof c.memory_bytes === 'number' && isFinite(c.memory_bytes) ? Math.max(0, c.memory_bytes) : null,
      }));
      return {
        kind: 'list', at, host, list,
        counts: {total: body.containers.total, run: body.containers.running, stopped: body.containers.stopped, rs: body.containers.restarting},
      };
    }
    const st = body.docker && body.docker.state;
    return st === 'error' ? {kind: 'fail', at} : {kind: 'nodocker', why: has(WHY, st) ? st : 'any', at};
  }

  const v = parseSeed(seed.status, seed.body);
  const rank = c => c.state === 'restarting' ? 0 : c.state === 'dead' ? 1 : c.state === 'exited' ? 2 : c.state === 'running' ? 4 : 3;
  const sortCons = cons => cons.slice().sort((x, y) => rank(x) - rank(y) || (x.state === 'running' ? (y.mem ?? -1) - (x.mem ?? -1) : 0) || x.name.localeCompare(y.name));
  const topList = (cons, n) => {
    const t = cons.filter(c => live(c) && c.mem != null).sort((x, y) => y.mem - x.mem || x.name.localeCompare(y.name)).slice(0, n);
    return t.length ? t : cons.filter(live).sort((x, y) => x.name.localeCompare(y.name)).slice(0, n);
  };
  const ordered = cons => {
    const o = c => c.state === 'running' ? 2 : c.state === 'restarting' ? 0 : 1;
    return cons.slice().sort((x, y) => o(x) - o(y) || x.name.localeCompare(y.name));
  };
  function cellStrip(cons, iw, base, gap) {
    let sz = base;
    while (sz > 6 && cons.length * sz + (cons.length - 1) * gap > iw) sz--;
    return {size: sz, gap, cells: ordered(cons).slice(0, Math.max(0, Math.floor((iw + gap) / (sz + gap))))};
  }
  function appendCells(box, cells, sz) {
    for (const c of cells) {
      const cell = el('i', 'st sx ' + tone(c));
      cell.style.width = sz + 'px'; cell.style.height = sz + 'px'; cell.title = c.name;
      box.appendChild(cell);
    }
  }
  const totalMem = cons => {
    let sum = 0, any = false, max = 0;
    for (const c of cons) { if (c.state === 'running' && c.mem != null) { sum += c.mem; if (c.mem > max) max = c.mem; any = true; } }
    return {sum: any ? sum : null, max};
  };
  function compBar(cons, cls) {
    const bar = el('div', 'comp-bar' + (cls ? ' ' + cls : '')), total = cons.length || 1;
    let run = 0, rs = 0, ex = 0, dead = 0, off = 0;
    for (const c of cons) { if (c.state === 'running') run++; else if (c.state === 'restarting') rs++; else if (c.state === 'exited') ex++; else if (c.state === 'dead') dead++; else off++; }
    for (const [cnt, k] of [[run, 'run'], [rs, 'rs'], [ex, 'ex'], [dead, 'dead'], [off, 'off']]) {
      if (!cnt) continue;
      const seg = el('i', k); seg.style.width = ((cnt / total) * 100).toFixed(2) + '%'; bar.appendChild(seg);
    }
    return bar;
  }
  function appendCap(parent, c, short) {
    parent.append(c.run + ' / ' + c.total + ' 运行中');
    if (c.stopped) parent.append(el('span', 'sep', '·'), c.stopped + (short ? ' 停止' : ' 个已停止'));
    if (c.rs) parent.append(el('span', 'sep', '·'), el('span', 'warnt', c.rs + (short ? ' 重启' : ' 个重启中')));
  }
  function appendMem(target, c) {
    const f = fmtBytes(c.mem);
    if (f == null) target.appendChild(el('i', 'na', '—'));
    else target.textContent = f;
  }
  function buildHdr(title, meta) {
    let dot = '';
    if (v.kind === 'linux' || v.kind === 'retry' || v.kind === 'fail') { dot = ' bad'; meta = '读取失败'; }
    else if (v.kind === 'nodocker') { dot = ' off'; meta = '未配置'; }
    else if (v.kind === 'list' && v.list.some(c => c.state === 'restarting')) dot = ' warn';
    const wh = el('div', 'wh');
    wh.append(el('span', 'dotline' + dot), el('span', 'wh-t', title));
    if (meta) wh.appendChild(el('span', 'meta', meta));
    return wh;
  }
  function buildMsg() {
    let line, sub, foot;
    if (v.kind === 'linux') { line = '读不到容器列表'; sub = '系统指标只能在 Linux 主机上读取'; foot = 'Hearth 需要在 Linux 主机上运行'; }
    else if (v.kind === 'retry') { line = '暂时读不到容器列表'; sub = '还没有拿到过数据'; foot = '正在重试 · 每隔 5 秒'; }
    else if (v.kind === 'fail') { line = '暂时读不到容器列表'; sub = 'Docker 没有给出容器清单'; foot = '正在重试 · 每隔 5 秒'; }
    else if (v.kind === 'nodocker') { line = WHY[v.why].t; sub = WHY[v.why].s; foot = '每 5 秒自动检查'; }
    else { line = '还没有容器'; sub = 'Docker 在运行，里面没有任何容器'; foot = '每 5 秒'; }
    return [buildHdr('容器', ''), el('div', 'errline', line), el('div', 'errsub', sub), el('div', 'foot errfoot', foot)];
  }

  function render() {
    const pad = parseFloat(getComputedStyle(root).getPropertyValue('--pad')) || 16;
    const ih = root.clientHeight - 2 * pad, iw = root.clientWidth - 2 * pad;
    card.className = 'w';
    card.style.cssText = '';
    card.dataset.size = size;
    if (v.kind !== 'list' || !v.list.length) {
      card.dataset.v = size === 'm' ? (ih < 126 ? 'nano' : ih < (phone ? 148 : 158) ? 'compact' : 'full') : (ih < 300 ? 'compact' : 'full');
      card.replaceChildren(...buildMsg());
      if (root.scrollHeight > root.clientHeight) {
        const foot = card.querySelector('.foot'); if (foot) foot.remove();
        if (root.scrollHeight > root.clientHeight) { const sub = card.querySelector('.errsub'); if (sub) sub.remove(); }
      }
      return;
    }
    const cons = v.list, memStat = totalMem(cons), c = v.counts;
    if (size === 'm') {
      const V = ih < 126 ? 'nano' : ih < (phone ? 148 : 158) ? 'compact' : 'full';
      const showFoot = V === 'full', rows = V === 'nano' ? 2 : 3;
      card.dataset.v = V;
      const sum = el('div', 'msum'), sumTop = el('div', 'msum-top');
      sumTop.appendChild(el('span', '', '运行中'));
      if (c.rs > 0) sumTop.appendChild(el('span', 'msum-tag', c.rs + ' 重启'));
      const num = el('div', 'msum-num'); num.append(String(c.run), el('small', '', '/ ' + c.total));
      const subText = c.rs || c.stopped ? [c.rs ? c.rs + ' 重启' : '', c.stopped ? c.stopped + ' 停止' : ''].filter(Boolean).join(' · ') : '内存 ' + (fmtBytes(memStat.sum) ?? '—');
      sum.append(sumTop, num, compBar(cons), el('div', 'msum-sub', subText));
      const mlist = el('div', 'mlist');
      for (const x of sortCons(cons).slice(0, rows)) {
        const row = el('div', 'trow'), name = el('span', 'x', x.name); name.title = x.name;
        row.append(el('span', 'sd sx ' + tone(x)), name);
        if (x.state !== 'running') row.appendChild(el('span', 'sl-pill ' + tone(x), stateLabel(x.state)));
        else { const mem = el('span', 'm'); appendMem(mem, x); row.appendChild(mem); }
        mlist.appendChild(row);
      }
      const mbody = el('div', 'mbody'); mbody.append(sum, mlist);
      const out = [buildHdr(v.host ? '容器 · ' + v.host : '容器', showFoot ? '' : '共 ' + c.total + ' 个'), mbody];
      if (showFoot) {
        const foot = el('div', 'foot'), cap = el('span'); appendCap(cap, c, false);
        foot.append(cap, el('span', 'r', '每 5 秒')); out.push(foot);
      }
      card.replaceChildren(...out);
    } else {
      const V = ih < 300 ? 'compact' : 'full', small = V === 'compact' || phone;
      const rowH = V === 'compact' ? 25 : phone ? 28 : 30;
      const topFixed = 18 + (small ? 8 : 10) + (V === 'compact' ? 54 : 62) + (small ? 6 : 8) + 5 + (small ? 8 : 10) + (small ? 14 : 16) + 24;
      const nRows = clamp(Math.floor((ih - topFixed) / rowH), 1, cons.length);
      card.dataset.v = V;
      const out = [buildHdr(v.host ? '容器 · ' + v.host : '容器', clock(v.at))];
      const kpis = el('div', 'lkpis');
      const k1 = el('div', 'lkpi'), k1v = el('strong', c.rs === 0 && c.stopped === 0 ? 'ok' : '');
      k1v.append(String(c.run), el('small', '', '/ ' + c.total)); k1.append(el('span', '', '运行中'), k1v);
      const k2 = el('div', 'lkpi'), k2v = el('strong', c.rs > 0 ? 'warn' : '', String(c.rs > 0 ? c.rs : c.stopped));
      k2.append(el('span', '', c.rs > 0 ? '重启中' : '已停止'), k2v);
      const k3 = el('div', 'lkpi'); k3.append(el('span', '', '占用内存'), el('strong', '', fmtBytes(memStat.sum) ?? '—'));
      kpis.append(k1, k2, k3);
      out.push(kpis, compBar(cons, 'l-bar'));
      const sect = el('div', 'sect', '容器明细'), cap = el('span', 'r'); appendCap(cap, c, small); sect.appendChild(cap);
      out.push(sect);
      const list = el('div', 'list'), rows = sortCons(cons).slice(0, nRows);
      for (const x of rows) {
        const row = el('div', 'crow'); row.style.height = rowH + 'px';
        const name = el('span', 'cname', x.name); name.title = x.name;
        row.append(el('span', 'sd sx ' + tone(x)), name);
        if (x.state !== 'running') row.appendChild(el('span', 'sl-pill ' + tone(x), stateLabel(x.state)));
        else if (iw >= 250 && x.mem != null && memStat.max > 0) {
          const mbar = el('span', 'mbar'), fill = el('i'); fill.style.width = clamp(Math.round((x.mem / memStat.max) * 100), 6, 100) + '%'; mbar.appendChild(fill); row.appendChild(mbar);
        }
        const mem = el('span', 'cmem'); appendMem(mem, x); row.appendChild(mem);
        list.appendChild(row);
      }
      out.push(list);
      const foot = el('div', 'foot');
      const prefix = rows.length < cons.length ? '显示 ' + rows.length + ' / ' + cons.length + ' 个 · ' : '共 ' + cons.length + ' 个 · ';
      foot.append(el('span', '', prefix + '更新于 ' + clock(v.at)), el('span', 'r', '每 5 秒'));
      out.push(foot);
      card.replaceChildren(...out);
    }
  }

  addEventListener('resize', render);
  render();
})();
`

function safeJSON(value: unknown): string {
  return JSON.stringify(value).replace(/</g, '\\u003c')
}

export function containersWidgetMockHtml(
  size: Exclude<Size, 'icon'>,
  device: 'desktop' | 'phone',
  mode: Mode,
  tokens: TokenSet,
  kitCSS: string,
  status: number,
  body: unknown,
): string {
  const vars = Object.keys(tokens)
    .sort()
    .map((k) => `--${k}:${tokens[k]};`)
    .join('')
  const pad = device === 'phone' ? '--pad:12px;--hero:32px' : '--pad:16px;--hero:40px'
  const root = `:root{color-scheme:${mode === 'light' ? 'light' : 'dark'};${vars}${pad}}`
  const seed = safeJSON({ size, device, mode, status, body })
  return `<!doctype html><html lang="zh-CN" data-builtin="containers" data-widget="summary"><head><meta charset="utf-8"><title>容器</title><style>${root}\n${kitCSS}\n${WIDGET_STYLE}</style></head><body><div class="w"></div><script type="application/json">${seed}</script><script>${WIDGET_SCRIPT}</script></body></html>`
}

export function containersPageMockHtml(status: number, body: unknown): string {
  const seed = safeJSON({ status, body })
  return `<!doctype html><html lang="zh-CN" data-builtin="containers"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><title>容器 · Hearth</title><style>
:root{color-scheme:light dark;font-family:"Inter",-apple-system,BlinkMacSystemFont,"PingFang SC",system-ui,sans-serif}
*{box-sizing:border-box;margin:0;padding:0}
html,body{height:100%;height:100dvh;overflow:hidden;background:var(--canvas,Canvas);color:var(--t1,CanvasText)}
body{font-size:13px;line-height:1.4;font-variant-numeric:tabular-nums}
.pg-in{display:flex;flex-direction:column;height:100%;max-width:1520px;margin:0 auto;padding:12px 14px;gap:12px;min-height:0}
.pg-head{display:flex;align-items:center;gap:10px;min-height:34px;flex:none}
.pg-title{font-size:16px;font-weight:600}
.pg-host,.pg-meta{font-size:11px;color:var(--t3,GrayText)}
.pg-meta{margin-left:auto}
.ribbon{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;flex:none}
.pc{background:var(--card,Canvas);border:1px solid var(--line-2,GrayText);border-radius:14px;padding:12px 14px;min-width:0;min-height:0;display:flex;flex-direction:column;overflow:hidden}
.pc .lb{font-size:11px;color:var(--t3,GrayText)}
.pc .val{font-size:26px;font-weight:600;margin-top:4px}
.plot{flex:1;min-height:46px;margin-top:4px}.plot svg{display:block;width:100%;height:100%}
.stage{flex:1;min-height:0;gap:8px}
.matrix{flex:1;min-height:0;display:grid;grid-template-columns:repeat(auto-fill,minmax(240px,1fr));gap:8px;align-content:start;overflow:hidden}
.tile{display:flex;flex-direction:column;gap:4px;padding:10px 12px;border-radius:10px;border:1px solid var(--line-2,GrayText);background:var(--card-2,Canvas)}
.t-top{display:flex;align-items:center;gap:8px;font-weight:600}
.t-mem{margin-left:auto;font-size:12px}
.t-sub{font-size:11px;color:var(--t3,GrayText);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
@media (max-width:680px){.ribbon{grid-template-columns:1fr}}
</style></head><body><main class="pg-in"></main><script type="application/json">${seed}</script><script>
(() => {
  'use strict';
  const METRICS = '/apps/containers/api/metrics';
  const page = document.querySelector('main.pg-in');
  const seed = JSON.parse(document.querySelector('script[type="application/json"]').textContent);
  fetch('/api/theme',{cache:'no-store'}).then(r=>r.ok?r.json():null).then(t=>{
    if(!t||!t.tokens)return;
    const dark=matchMedia('(prefers-color-scheme: dark)').matches;
    const m=(t.params&&t.params.mode!=='system')?t.params.mode:(dark?'dark':'light');
    const tk=t.tokens[m]||t.tokens.dark||{};
    for(const k of Object.keys(tk))document.documentElement.style.setProperty('--'+k,tk[k]);
  }).catch(()=>{});
  const el = (t, c, s) => { const n = document.createElement(t); if (c) n.className = c; if (s != null) n.textContent = String(s); return n; };
  function svgEl(t,a,...kids){const e=document.createElementNS('http://www.w3.org/2000/svg',t);if(a)for(const k of Object.keys(a))if(a[k]!=null)e.setAttribute(k,String(a[k]));for(const c of kids)if(c)e.appendChild(c);return e;}
  function monoPath(pts){
    const n=pts.length;if(n<2)return '';if(n===2)return 'M'+pts[0].x+' '+pts[0].y+' L'+pts[1].x+' '+pts[1].y;
    const dx=[],d=[],m=new Array(n);
    for(let i=0;i<n-1;i++){dx[i]=Math.max(1e-6,pts[i+1].x-pts[i].x);d[i]=(pts[i+1].y-pts[i].y)/dx[i];}
    m[0]=d[0];m[n-1]=d[n-2];
    for(let i=1;i<n-1;i++)m[i]=(d[i-1]*d[i]<=0)?0:(2*dx[i]+dx[i-1]+dx[i]+2*dx[i-1])/((2*dx[i]+dx[i-1])/d[i-1]+(dx[i]+2*dx[i-1])/d[i]);
    for(let i=0;i<n-1;i++){if(d[i]===0){m[i]=0;m[i+1]=0;continue;}const a=m[i]/d[i],b=m[i+1]/d[i],s=a*a+b*b;if(s>9){const t=3/Math.sqrt(s);m[i]=t*a*d[i];m[i+1]=t*b*d[i];}}
    let out='M'+pts[0].x.toFixed(1)+' '+pts[0].y.toFixed(1);
    for(let i=0;i<n-1;i++){const h3=dx[i]/3;out+=' C'+(pts[i].x+h3).toFixed(1)+' '+(pts[i].y+m[i]*h3).toFixed(1)+','+(pts[i+1].x-h3).toFixed(1)+' '+(pts[i+1].y-m[i+1]*h3).toFixed(1)+','+pts[i+1].x.toFixed(1)+' '+pts[i+1].y.toFixed(1);}
    return out;
  }
  function draw(status, body) {
    if (status !== 200) {
      page.replaceChildren(el('h1', '', body && body.error && body.error.code === 'metrics_unsupported' ? '读不到容器列表' : '暂时读不到容器列表'));
      return;
    }
    if (!body.containers || !Array.isArray(body.containers.list)) {
      page.replaceChildren(el('h1', '', '未配置 Docker'));
      return;
    }
    const c = body.containers;
    const head = el('div', 'pg-head');
    head.append(el('div', 'pg-title', '容器'), el('div', 'pg-host', body.hostname || ''), el('div', 'pg-meta', METRICS));
    const memVals = c.list.filter(x => x.state === 'running' && x.memory_bytes).map(x => x.memory_bytes);
    const maxV = Math.max(1, ...memVals);
    const plot = el('div', 'plot');
    if (memVals.length >= 2) {
      const W = 320, H = 56, pts = memVals.map((v, i) => ({x: i / (memVals.length - 1) * W, y: H - 4 - (v / maxV) * (H - 8)}));
      const d = monoPath(pts);
      plot.appendChild(svgEl('svg', {viewBox: '0 0 ' + W + ' ' + H},
        svgEl('path', {d: d + ' L' + W + ' ' + H + ' L0 ' + H + 'Z', fill: 'var(--accent-soft,Highlight)', opacity: '0.4'}),
        svgEl('path', {d, fill: 'none', stroke: 'var(--accent,Highlight)', 'stroke-width': '2', 'stroke-linecap': 'round'}),
      ));
    }
    const left = el('div', 'pc');
    left.append(el('div', 'lb', '运行态势'), el('div', 'val', c.running + ' / ' + c.total + ' 运行中'));
    const right = el('div', 'pc');
    right.append(el('div', 'lb', '运行内存分布平滑曲线'), plot);
    const ribbon = el('div', 'ribbon'); ribbon.append(left, right);
    const stage = el('div', 'pc stage'), mat = el('div', 'matrix');
    for (const x of c.list) {
      const tile = el('div', 'tile'), top = el('div', 't-top');
      top.append(el('span', '', x.name), el('span', 't-mem', x.memory_bytes ? Math.round(x.memory_bytes / 1048576) + ' MB' : x.state));
      tile.append(top, el('div', 't-sub', (x.image || '') + ' · ' + (x.status || '')));
      mat.appendChild(tile);
    }
    stage.append(el('div', 'lb', '容器矩阵'), mat);
    page.replaceChildren(head, ribbon, stage);
  }
  draw(seed.status, seed.body);
  fetch(METRICS, {cache: 'no-store'}).then(r => r.json().then(b => draw(r.status, b))).catch(() => {});
})();
</script></body></html>`
}
