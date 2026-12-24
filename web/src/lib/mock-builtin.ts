// The official apps in the mock: what their rows declare, what their data
// endpoints answer, and the pages that stand in for the ones the real binary
// ships. The shapes are the server's, so a page written against the mock is
// written against the server.
//
// Nothing here reads the DOM or the window, so the tests can call all of it.
import { getLocale } from '../i18n'
import type { DiagnosticCheck, HomeApp, IconMeta, Mode, Size, TokenSet, WidgetDecl } from './types'
import { containersPageMockHtml, containersWidgetMockHtml } from './mock-containers'

export type BuiltinId = 'system' | 'containers'

export const BUILTIN_IDS: readonly BuiltinId[] = ['system', 'containers']

/** What each official app's row says, as the server registers it at start. */
export const BUILTIN_APPS: Record<BuiltinId, { name: string; description: string; widgets: WidgetDecl[] }> = {
  system: {
    get name() { return getLocale() === 'en' ? 'System' : '机器状态' },
    get description() { return getLocale() === 'en' ? 'CPU, memory, disk, and network of this host' : '这台机器的处理器、内存、磁盘与网络' },
    // One page for every size: the icon size has none, the home screen draws it.
    widgets: [{ name: 'overview', source: 'page', sizes: ['s', 'm', 'l', 'xl'], refresh: 0, page: { hosting: 'builtin' } }],
  },
  containers: {
    get name() { return getLocale() === 'en' ? 'Containers' : '容器' },
    get description() { return getLocale() === 'en' ? 'Docker containers on this host (read-only)' : '这台机器上的 Docker 容器，只读' },
    widgets: [{ name: 'summary', source: 'page', sizes: ['m', 'l'], refresh: 0, page: { hosting: 'builtin' } }],
  },
}

export function isBuiltin(id: string): id is BuiltinId {
  return (BUILTIN_IDS as readonly string[]).includes(id)
}

/** The HomeApp fields of an official app that the mock fills in; the rest comes from the seed. */
export function builtinApp(id: BuiltinId): Pick<HomeApp, 'kind' | 'source' | 'description' | 'widgets' | 'lan_port'> {
  const a = BUILTIN_APPS[id]
  return { kind: 'builtin', source: 'builtin', description: a.description, widgets: a.widgets.map((w) => ({ ...w })), lan_port: 0 }
}

/** The icon of an official app: drawn by the front end, so the mock only names it. */
export function builtinIcon(id: BuiltinId, glyph: IconMeta['glyph']): IconMeta {
  return { type: 'builtin', builtin: id, glyph }
}

/** The size pages the binary ships, by app and widget name. */
export function isBuiltinWidget(id: string, name: string): boolean {
  return isBuiltin(id) && BUILTIN_APPS[id].widgets.some((w) => w.name === name)
}

/** A wire shape of one error, as the server sends it: the herr envelope. */
export type HerrEnvelope = { error: { code: string; message: string; fix_hint?: string } }

export type MetricsScenario = 'ok' | 'unsupported' | 'nodocker' | 'down'

let scenario: MetricsScenario = 'ok'

/** `__hearthMock.metrics(s)`: what the data endpoints answer next. */
export function setMetricsScenario(s: MetricsScenario): void {
  scenario = s
}

export function metricsScenario(): MetricsScenario {
  return scenario
}

/**
 * GET /apps/<id>/api/metrics: the part of the machine that app shows, or an
 * error where there is none to show. `now` is milliseconds; the numbers move
 * with it, so a curve drawn from them is a curve.
 */
export function builtinMetrics(id: string, now: number): unknown | HerrEnvelope {
  if (!isBuiltin(id)) {
    return { error: { code: 'not_found', message: `no official app ${id}`, fix_hint: 'the data endpoints are /apps/system/api/metrics and /apps/containers/api/metrics' } }
  }
  if (scenario === 'unsupported') {
    return { error: { code: 'metrics_unsupported', message: 'host metrics are not available: needs Linux: host metrics are read from /proc and cgroup v2', fix_hint: 'host metrics need a Linux host: Hearth reads them from /proc and cgroup v2' } }
  }
  if (scenario === 'down') {
    return { error: { code: 'metrics_unavailable', message: 'the machine has not been read yet', fix_hint: 'ask again in a few seconds' } }
  }
  return id === 'system' ? systemMetrics(now) : containerMetrics(now)
}

/** The status the data endpoint answers with for what builtinMetrics returned. */
export function metricsStatus(body: unknown): number {
  if (body && typeof body === 'object' && 'error' in body) {
    const code = (body as HerrEnvelope).error.code
    return code === 'metrics_unsupported' ? 501 : code === 'metrics_unavailable' ? 503 : 404
  }
  return 200
}

const sec = 5
/** Eight logical processors, 32 GB, a few mounts: a machine nobody owns. */
const CORES = 8
const MEMORY = 32 * 1024 ** 3
const MOUNTS = [
  { mount: '/', device: '/dev/mapper/vg0-root', fstype: 'ext4', used: 0.41 },
  { mount: '/boot', device: '/dev/vda2', fstype: 'ext4', used: 0.28 },
  { mount: '/data', device: '/dev/vdb1', fstype: 'ext4', used: 0.63 },
]
/** The containers of the machine, as `docker ps -a` would list them, by name. */
const CONTAINERS = [
  { id: '1a'.repeat(32), name: 'db', image: 'db:16', state: 'running', status: 'Up 12 days', memory: 700 * 1024 ** 2, limit: 2 * 1024 ** 3 },
  { id: '2b'.repeat(32), name: 'nas', image: 'nas:2', state: 'exited', status: 'Exited (0) 3 hours ago', memory: 0, limit: 0 },
  { id: '3c'.repeat(32), name: 'notes', image: 'notes:1', state: 'running', status: 'Up 2 days', memory: 90 * 1024 ** 2, limit: 0 },
  { id: '4d'.repeat(32), name: 'photos', image: 'photos:5', state: 'running', status: 'Up 12 days', memory: 420 * 1024 ** 2, limit: 1024 ** 3 },
  { id: '5e'.repeat(32), name: 'weather', image: 'weather:1.4', state: 'restarting', status: 'Restarting (1) 20 seconds ago', memory: 0, limit: 0 },
]

/** usage is how full a capacity is, in the shape of the frame. */
function usage(total: number, share: number) {
  const used = Math.round(total * share)
  const free = total - used
  return { total, used, free, percent: share * 100 }
}

/** A smooth number between lo and hi that moves with the clock. */
function wave(now: number, lo: number, hi: number, periodSec: number, phase = 0): number {
  return lo + ((hi - lo) * (1 + Math.sin(((now / 1000 + phase) / periodSec) * Math.PI * 2))) / 2
}

/** The last `count` samples, `stepSec` apart, ending at now, of f at that time. */
function series<T>(now: number, count: number, stepSec: number, f: (at: number) => T): T[] {
  const out: T[] = []
  const end = Math.floor(now / 1000)
  for (let i = count - 1; i >= 0; i--) out.push(f(end - i * stepSec))
  return out
}

const at = (unixSec: number) => new Date(unixSec * 1000).toISOString()

function systemMetrics(now: number) {
  const end = Math.floor(now / 1000)
  const cpu = wave(now, 6, 34, 90)
  const mem = wave(now, 0.38, 0.55, 240)
  const rx = wave(now, 40_000, 900_000, 50)
  const tx = wave(now, 10_000, 220_000, 70)
  const docker = scenario === 'nodocker' ? { state: 'missing', detail: 'the Docker socket was not found' } : { state: 'ok' }
  return {
    at: at(end),
    hostname: 'home-server',
    cpu: {
      cores: CORES,
      model: 'Example 8-Core CPU @ 3.20GHz',
      percent: cpu,
      // Each processor is the machine's share with a wobble of its own.
      core_percent: Array.from({ length: CORES }, (_, i) => Math.min(100, Math.max(0, cpu * (0.6 + 0.9 * ((i * 37 % 11) / 10)) + 4))),
    },
    memory: usage(MEMORY, mem),
    load: { load1: cpu / 12, load5: cpu / 14, load15: cpu / 18 },
    uptime_sec: 12 * 86400 + 3 * 3600 + Math.floor(end % 3600),
    system: { os: 'Example Linux 12 (stable)', kernel: '6.0.0-00-example', arch: 'x86_64' },
    disks: {
      mounts: MOUNTS.map((m) => ({ mount: m.mount, device: m.device, fstype: m.fstype, usage: usage(4 * 1024 ** 4, m.used) })),
      read_bps: wave(now, 20_000, 900_000, 45, 9),
      write_bps: wave(now, 40_000, 1_800_000, 60, 4),
    },
    net: {
      interfaces: ['enp1s0', 'wlan0'],
      rx_bps: rx,
      tx_bps: tx,
      // An hour in one point a minute; the last one is the minute in progress.
      history: series(now, 60, 60, (t) => ({ at: at(t), rx_bps: wave(t * 1000, 40_000, 900_000, 50), tx_bps: wave(t * 1000, 10_000, 220_000, 70) })),
    },
    processes: {
      // Most processor time first; 100 is one processor busy.
      top: [
        { pid: 842, name: 'db', cpu_percent: 96, memory_bytes: 1.9 * 1024 ** 3 },
        { pid: 421, name: 'hearth', cpu_percent: 3, memory_bytes: 168 * 1024 ** 2 },
        { pid: 1201, name: 'photos', cpu_percent: 22, memory_bytes: 610 * 1024 ** 2 },
        { pid: 977, name: 'node', cpu_percent: 140, memory_bytes: 512 * 1024 ** 2 },
        { pid: 3110, name: 'tail', cpu_percent: 0.4, memory_bytes: 18 * 1024 ** 2 },
      ].sort((a, b) => b.cpu_percent - a.cpu_percent),
    },
    containers: scenario === 'nodocker' ? undefined : {
      total: CONTAINERS.length,
      running: CONTAINERS.filter((c) => c.state === 'running').length,
      stopped: CONTAINERS.filter((c) => c.state === 'exited' || c.state === 'paused').length,
      restarting: CONTAINERS.filter((c) => c.state === 'restarting').length,
      list: CONTAINERS.map((c) => ({ name: c.name, state: c.state, memory_bytes: c.memory || undefined })),
    },
    docker,
    // Five minutes in one point every five seconds.
    history: series(now, 60, sec, (t) => ({ at: at(t), cpu: wave(t * 1000, 6, 34, 90), mem: usage(MEMORY, wave(t * 1000, 0.38, 0.55, 240)).percent })),
    unavailable: scenario === 'nodocker' ? ['containers: the Docker socket was not found'] : [],
  }
}

function containerMetrics(now: number) {
  const docker = scenario === 'nodocker' ? { state: 'missing', detail: 'the Docker socket was not found' } : { state: 'ok' }
  return {
    at: at(Math.floor(now / 1000)),
    hostname: 'home-server',
    containers: scenario === 'nodocker' ? undefined : {
      total: CONTAINERS.length,
      running: CONTAINERS.filter((c) => c.state === 'running').length,
      stopped: CONTAINERS.filter((c) => c.state === 'exited' || c.state === 'paused').length,
      restarting: CONTAINERS.filter((c) => c.state === 'restarting').length,
      list: CONTAINERS.map((c) => ({
        id: c.id,
        name: c.name,
        image: c.image,
        state: c.state,
        status: c.status,
        // docker stats 的口径；读不到内存的容器没有这个键。
        memory_bytes: c.memory || undefined,
        memory_limit_bytes: c.limit || undefined,
        ...(c.memory ? {} : { memory_unavailable: 'the container is not running' }),
      })),
    },
    docker,
    unavailable: scenario === 'nodocker' ? ['containers: the Docker socket was not found'] : [],
  }
}

const safeJson = (v: unknown): string => JSON.stringify(v).replace(/</g, '\\u003c')

const SYSTEM_WIDGET_CSS = `.ms{color:var(--t1);font-variant-numeric:tabular-nums}
.ms .wh{display:flex;align-items:center;gap:7px;font-size:12px;font-weight:500;color:var(--t2);height:18px;min-width:0}
.ms .wh-t{min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.ms .wh .meta{margin-left:auto;font-weight:400;color:var(--t3);font-size:11px;white-space:nowrap;padding-left:8px;flex:none}
.dotline{width:7px;height:7px;border-radius:50%;background:var(--ok);flex:none}
.dotline.warn{background:var(--warn-dot)}
.dotline.bad{background:var(--bad)}
.bar{height:5px;border-radius:3px;background:var(--track);overflow:hidden;flex:none;margin:4px 0}
.bar.thin{height:3px;margin:0}
.bar b{display:block;height:100%;border-radius:3px;background:var(--accent)}
.bar b.warn{background:var(--warn-dot)}
.kv{display:flex;flex-direction:column;gap:2px;min-width:0}
.kv>span{font-size:11px;color:var(--t3);white-space:nowrap}
.kv strong{font-size:22px;font-weight:600;letter-spacing:-.02em;line-height:1;white-space:nowrap}
.kv strong small,.ringc strong small,.hero small{font-weight:500;color:var(--t2);margin-left:1px}
.kv strong small{font-size:12px}
.kv .sub{font-size:11px;color:var(--t3);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.netline{display:flex;flex-direction:column;gap:1px;min-width:0}
.netline b{font-size:12px;font-weight:600;white-space:nowrap;line-height:1.25}
.netline b u,.mg>b u{font-size:10px;text-decoration:none;color:var(--t2);font-weight:500;margin-right:3px}
.srow,.trow{display:flex;gap:12px;margin-top:auto}
.srow .kv,.trow .kv{flex:1;min-width:0}
.srow .kv.rates{flex:1.45}
.mgrid{flex:1;min-height:0;display:grid;grid-template-columns:repeat(2,minmax(0,1fr));grid-template-rows:repeat(2,minmax(0,1fr));gap:8px;margin-top:8px}
.mcard{background:var(--card-2);border-radius:9px;padding:7px 10px;display:flex;flex-direction:column;justify-content:space-between;gap:2px;min-width:0;min-height:0;overflow:hidden}
.mc-h{display:flex;align-items:baseline;justify-content:space-between;gap:6px;min-width:0}
.mc-h>span:first-child{font-size:11px;font-weight:500;color:var(--t3);white-space:nowrap;flex:none}
.mc-sub{font-size:10.5px;color:var(--t3);white-space:nowrap;overflow:hidden;text-overflow:ellipsis;min-width:0}
.mc-v{display:flex;flex-direction:column;gap:4px;min-width:0}
.mc-v strong{font-size:20px;font-weight:600;letter-spacing:-.025em;line-height:1;color:var(--t1);white-space:nowrap}
.mc-v strong small{font-size:11.5px;font-weight:500;color:var(--t2);margin-left:1px}
.lkpis{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin-top:8px}
.lkpi{background:var(--card-2);border-radius:10px;padding:8px 10px;display:flex;flex-direction:column;gap:4px;min-width:0}
.lkpi .mc-v strong{font-size:22px}
.lio{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin-top:6px}
.lioc{background:var(--card-2);border-radius:9px;padding:6px 9px;display:flex;flex-direction:column;gap:2px;min-width:0}
.lioc>span{font-size:10.5px;color:var(--t3);white-space:nowrap}
.lchart{background:var(--card-2);border-radius:10px;padding:8px 10px;margin-top:6px;display:flex;flex-direction:column;flex:1 1 0;min-height:58px;overflow:hidden}
.lchart .sect{margin-top:0;height:14px}
.lchart .sparkbox{margin-top:4px;flex:1 1 0;min-height:38px}
.ldisks{margin-top:6px;display:flex;flex-direction:column;min-width:0}
.ldisks .sect{margin-top:0;margin-bottom:2px}
.ldisks .drow+.drow{border-top:1px solid var(--line-2)}
.statrow{display:flex;gap:10px;margin-top:10px}
.statrow .kv{flex:1}
.sect{display:flex;align-items:center;gap:8px;font-size:11px;color:var(--t3);height:16px;margin-top:10px;white-space:nowrap}
.sect .r{margin-left:auto;overflow:hidden;text-overflow:ellipsis}
.drow{display:flex;align-items:center;gap:8px;height:24px;font-size:12px}
.dn{flex:none;width:clamp(56px,26%,96px);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.db{flex:1;min-width:24px;height:4px;border-radius:2px;background:var(--track);overflow:hidden}
.db b{display:block;height:100%;background:var(--accent)}
.db b.warn{background:var(--warn-dot)}
.dp{width:34px;flex:none;text-align:right;font-size:11px}
.du{width:90px;flex:none;text-align:right;font-size:11px;color:var(--t3)}
.sparkbox{position:relative;flex:1 1 0;min-height:44px;margin-top:6px}
.spark{display:block;width:100%;height:100%}
.cwrap{margin-top:auto;padding-top:8px}
.cells{display:flex;flex-wrap:nowrap;gap:2px;margin-top:6px}
.cells i{width:9px;height:9px;border-radius:3px;background:var(--ok);opacity:.55;flex:none}
.cells i.warn{background:var(--warn-dot);opacity:1}
.cells i.bad{background:var(--bad);opacity:1}
.cells i.exited{background:var(--exited,var(--bad));opacity:1}
.cells i.off{background:var(--t3);opacity:.55}
.cols{display:flex;gap:18px;margin-top:10px}
.cols .c1{flex:1.15;min-width:0}
.cols .c2{flex:1;min-width:0}
.crow{display:flex;align-items:center;gap:8px;height:24px;font-size:12px}
.cd{width:7px;height:7px;border-radius:50%;background:var(--ok);flex:none}
.cd.warn{background:var(--warn-dot)}
.cd.bad{background:var(--bad)}
.cd.exited{background:var(--exited,var(--bad))}
.cd.off{background:var(--t3)}
.cn{flex:1;min-width:0;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.cm{font-size:11px;color:var(--t3);white-space:nowrap}
.xrow{display:flex;gap:18px;align-items:flex-start;margin-top:10px}
.xrow .sys{margin-left:auto;text-align:right;max-width:38%}
.errline{font-size:13px;color:var(--t2);margin-top:10px}
.errsub{font-size:11px;color:var(--t3);margin-top:2px;line-height:1.4}`

function systemMockWidgetHtml(
  size: Exclude<Size, 'icon'>,
  device: 'desktop' | 'phone',
  mode: Mode,
  rootCss: string,
  kitCSS: string,
): string {
  const payload = builtinMetrics('system', Date.now())
  const status = metricsStatus(payload)
  const data = safeJson({ size, device, mode, status, body: payload })
  return `<!doctype html><html lang="zh-CN" data-builtin="system" data-widget="overview" data-size="${size}" data-tier="${device}"><head><meta charset="utf-8"><title>机器状态</title><style>${rootCss}\n${kitCSS}\n${SYSTEM_WIDGET_CSS}</style></head><body><div class="w ms ${size}"></div><script>
'use strict';
const P = ${data};
const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
const KiB = 1024, MiB = 1048576, GiB = 1073741824, TiB = 1099511627776;
const fmtRate = b => b == null ? '—' : b >= GiB ? (b / GiB).toFixed(2).replace(/\\.?0+$/, '') + ' GB/s' : b >= MiB ? (b / MiB).toFixed(2).replace(/\\.?0+$/, '') + ' MB/s' : Math.round(b / KiB) + ' KB/s';
const fmtBytes = b => b == null ? '—' : b >= TiB ? (b / TiB).toFixed(1) + ' TB' : b >= GiB ? (b / GiB).toFixed(1) + ' GB' : b >= MiB ? (b / MiB).toFixed(1) + ' MB' : Math.round(b / KiB) + ' KB';
const fmtUp = s => { if(s == null) return '—'; const d = Math.floor(s / 86400), hr = Math.floor(s % 86400 / 3600), m = Math.floor(s % 3600 / 60); return d ? d + ' 天 ' + hr + ' 时' : hr ? hr + ' 时 ' + m + ' 分' : m + ' 分钟'; };
function h(t, p, ...kids){ const e = document.createElement(t); if(p) for(const k of Object.keys(p)){ const v = p[k]; if(v == null || v === false) continue; if(k === 'class') e.className = v; else if(k === 'style') Object.assign(e.style, v); else e.setAttribute(k, String(v)); } for(const c of kids) add(e, c); return e; }
function add(e, c){ if(c == null || c === false || c === '') return; if(Array.isArray(c)){ for(const x of c) add(e, x); return; } e.appendChild(typeof c === 'object' && c.nodeType ? c : document.createTextNode(String(c))); }
function sEl(t, a, ...kids){ const e = document.createElementNS('http://www.w3.org/2000/svg', t); if(a) for(const k of Object.keys(a)) if(a[k] != null) e.setAttribute(k, String(a[k])); for(const c of kids) if(c) e.appendChild(c); return e; }
const ccls = s => s === 'running' ? '' : s === 'restarting' ? 'warn' : s === 'exited' ? 'exited' : s === 'dead' ? 'bad' : 'off';
const bar = (p, thin) => h('div', {class: 'bar' + (thin ? ' thin' : '')}, p == null ? null : h('b', {class: p >= 85 ? 'warn' : '', style: {width: clamp(p, 0, 100) + '%'}}));
const ring = (p, sz, lb) => { const sw = 5, r = (sz - sw) / 2, C = 2 * Math.PI * r, off = p == null ? C : C * (1 - clamp(p, 0, 100) / 100), c = sz / 2; return h('div', {class: 'ringbox', style: {width: sz + 'px', height: sz + 'px'}}, sEl('svg', {viewBox: '0 0 ' + sz + ' ' + sz, width: sz, height: sz}, sEl('circle', {cx: c, cy: c, r, fill: 'none', stroke: 'var(--track)', 'stroke-width': sw}), sEl('circle', {cx: c, cy: c, r, fill: 'none', stroke: p >= 85 ? 'var(--warn)' : 'var(--accent)', 'stroke-width': sw, 'stroke-linecap': 'round', 'stroke-dasharray': C.toFixed(2), 'stroke-dashoffset': off.toFixed(2), transform: 'rotate(-90 ' + c + ' ' + c + ')'})), h('div', {class: 'ringc'}, h('strong', {style: {fontSize: Math.round(sz * 0.36) + 'px'}}, p == null ? '—' : [Math.round(p), h('small', {style: {fontSize: Math.round(sz * 0.14) + 'px'}}, '%')]), h('span', null, lb))); };
const root = document.querySelector('.w');
const f = P.body;
if(P.status !== 200 || !f || f.error){
  const linux = f && f.error && f.error.code === 'metrics_unsupported';
  root.replaceChildren(
    h('div', {class: 'wh'}, h('span', {class: 'dotline bad'}), h('span', {class: 'wh-t'}, '机器状态'), h('span', {class: 'meta'}, '读取失败')),
    h('div', {class: 'errline'}, linux ? '读不到 /proc' : '暂时读不到数据'),
    h('div', {class: 'errsub'}, linux ? '系统指标只能在 Linux 主机上读取' : '还没有拿到过数据'),
    h('div', {class: 'foot'}, linux ? 'Hearth 需要在 Linux 主机上运行' : '正在重试 · 每隔 5 秒'),
  );
} else {
  const cpu = f.cpu && f.cpu.percent, mem = f.memory && f.memory.percent, mounts = (f.disks && f.disks.mounts) || [];
  const rootM = mounts.find(m => m.mount === '/') || mounts[0], rp = rootM && rootM.usage ? rootM.usage.percent : null;
  const cons = f.containers && f.containers.list && f.containers.list.length ? f.containers : null;
  const sz = P.size === 'xl' && P.device === 'phone' ? 'l' : P.size;
  const hdr = (t, m) => h('div', {class: 'wh'}, h('span', {class: 'dotline' + (cpu >= 85 ? ' warn' : '')}), h('span', {class: 'wh-t'}, t), m ? h('span', {class: 'meta'}, m) : null);
  const drow = m => h('div', {class: 'drow'}, h('span', {class: 'dn'}, m.mount), h('span', {class: 'db'}, m.usage ? h('b', {class: m.usage.percent >= 85 ? 'warn' : '', style: {width: clamp(m.usage.percent, 0, 100) + '%'}}) : null), h('span', {class: 'dp'}, m.usage ? Math.round(m.usage.percent) + '%' : '—'), h('span', {class: 'du'}, m.usage ? fmtBytes(m.usage.used) + ' / ' + fmtBytes(m.usage.total) : '读不到'));
  const rate = (u, v) => h('b', null, h('u', null, u), fmtRate(v));
  if(sz === 's'){
    root.replaceChildren(hdr(f.hostname || '机器状态', String(f.at || '').slice(11, 16)), h('div', {class: 'hero'}, cpu == null ? '—' : [Math.round(cpu), h('small', null, '%')]), h('div', {class: 'capn'}, 'CPU · ' + ((f.cpu && f.cpu.cores) || '—') + ' 核'), bar(cpu, false), h('div', {class: 'srow'}, h('div', {class: 'kv'}, h('span', null, '内存'), h('strong', null, mem == null ? '—' : [Math.round(mem), h('small', null, '%')]), bar(mem, true)), h('div', {class: 'kv rates'}, h('span', null, '磁盘'), h('div', {class: 'netline'}, rate('读', f.disks && f.disks.read_bps), rate('写', f.disks && f.disks.write_bps)))));
  } else if(sz === 'm'){
    const mcard = (lb, sub, body) => h('div', {class: 'mcard'}, h('div', {class: 'mc-h'}, h('span', null, lb), sub ? h('span', {class: 'mc-sub'}, sub) : null), body);
    const netIf = (f.net && f.net.interfaces && f.net.interfaces[0]) || '';
    root.replaceChildren(
      hdr('机器状态 · ' + (f.hostname || ''), '已运行 ' + fmtUp(f.uptime_sec)),
      h('div', {class: 'mgrid'},
        mcard('CPU', ((f.cpu && f.cpu.cores) || '—') + ' 核', h('div', {class: 'mc-v'}, h('strong', null, cpu == null ? '—' : [Math.round(cpu), h('small', null, '%')]), bar(cpu, true))),
        mcard('内存', fmtBytes(f.memory && f.memory.used) + ' / ' + fmtBytes(f.memory && f.memory.total), h('div', {class: 'mc-v'}, h('strong', null, mem == null ? '—' : [Math.round(mem), h('small', null, '%')]), bar(mem, true))),
        mcard('磁盘', rp == null ? '' : '/ ' + Math.round(rp) + '%', h('div', {class: 'netline'}, rate('读', f.disks && f.disks.read_bps), rate('写', f.disks && f.disks.write_bps))),
        mcard('网络', netIf, h('div', {class: 'netline'}, rate('↓', f.net && f.net.rx_bps), rate('↑', f.net && f.net.tx_bps))),
      ),
    );
  } else if(sz === 'l'){
    const hist = f.history || [], d = k => hist.map((p, i) => (i ? 'L' : 'M') + (i / Math.max(1, hist.length - 1) * 100).toFixed(1) + ' ' + (40 - p[k] * 0.36).toFixed(1)).join(' ');
    const netIf = (f.net && f.net.interfaces && f.net.interfaces[0]) || '';
    root.replaceChildren(
      hdr('机器状态 · ' + (f.hostname || ''), String(f.at || '').slice(11, 19)),
      h('div', {class: 'lkpis'},
        h('div', {class: 'lkpi'}, h('div', {class: 'mc-h'}, h('span', null, 'CPU'), h('span', {class: 'mc-sub'}, ((f.cpu && f.cpu.cores) || '—') + ' 核')), h('div', {class: 'mc-v'}, h('strong', null, Math.round(cpu) + '%'), bar(cpu, true))),
        h('div', {class: 'lkpi'}, h('div', {class: 'mc-h'}, h('span', null, '内存'), h('span', {class: 'mc-sub'}, fmtBytes(f.memory && f.memory.used) + ' / ' + fmtBytes(f.memory && f.memory.total))), h('div', {class: 'mc-v'}, h('strong', null, Math.round(mem) + '%'), bar(mem, true))),
      ),
      h('div', {class: 'lio'},
        h('div', {class: 'lioc'}, h('span', null, '磁盘 I/O'), h('div', {class: 'netline'}, rate('读', f.disks && f.disks.read_bps), rate('写', f.disks && f.disks.write_bps))),
        h('div', {class: 'lioc'}, h('span', null, netIf ? '网络 · ' + netIf : '网络吞吐'), h('div', {class: 'netline'}, rate('↓', f.net && f.net.rx_bps), rate('↑', f.net && f.net.tx_bps))),
      ),
      hist.length >= 2 ? h('div', {class: 'lchart'}, h('div', {class: 'sect'}, '最近 5 分钟 · ' + hist.length + ' 帧'), h('div', {class: 'sparkbox'}, sEl('svg', {class: 'spark', viewBox: '0 0 100 40', preserveAspectRatio: 'none'}, sEl('path', {d: d('mem'), fill: 'none', stroke: 'var(--t2)', 'stroke-width': '1.4', 'vector-effect': 'non-scaling-stroke'}), sEl('path', {d: d('cpu'), fill: 'none', stroke: 'var(--accent)', 'stroke-width': '1.6', 'vector-effect': 'non-scaling-stroke'})))) : null,
      mounts.length ? h('div', {class: 'ldisks'}, h('div', {class: 'sect'}, '磁盘', h('span', {class: 'r'}, mounts.length + ' 个挂载点')), mounts.slice(0, 2).map(drow)) : null,
      h('div', {class: 'foot'}, '已运行 ' + fmtUp(f.uptime_sec) + ' · 更新于 ' + String(f.at || '').slice(11, 19)),
    );
  } else {
    const hist = f.history || [], d = k => hist.map((p, i) => (i ? 'L' : 'M') + (i / Math.max(1, hist.length - 1) * 100).toFixed(1) + ' ' + (40 - p[k] * 0.36).toFixed(1)).join(' ');
    const tops = cons ? cons.list.filter(c => c.state === 'running').sort((a, b) => (b.memory_bytes || 0) - (a.memory_bytes || 0)).slice(0, 3) : [];
    root.replaceChildren(hdr('机器状态 · ' + (f.hostname || '') + ' · ' + ((f.system && f.system.kernel) || ''), '系统'), h('div', {class: 'xrow'}, h('div', {class: 'kv'}, h('span', null, 'CPU'), h('strong', null, Math.round(cpu) + '%'), h('span', {class: 'sub'}, f.cpu.cores + ' 核')), h('div', {class: 'kv'}, h('span', null, '内存'), h('strong', null, Math.round(mem) + '%'), h('span', {class: 'sub'}, fmtBytes(f.memory.used) + ' / ' + fmtBytes(f.memory.total))), h('div', {class: 'kv'}, h('span', null, '磁盘'), h('div', {class: 'netline'}, rate('读', f.disks.read_bps), rate('写', f.disks.write_bps))), h('div', {class: 'kv'}, h('span', null, '网络'), h('div', {class: 'netline'}, rate('↓', f.net.rx_bps), rate('↑', f.net.tx_bps))), h('div', {class: 'kv sys'}, h('span', {class: 'sub'}, f.system && f.system.os), h('span', {class: 'sub'}, f.cpu && f.cpu.model))), hist.length >= 2 ? h('div', {class: 'sparkbox'}, sEl('svg', {class: 'spark', viewBox: '0 0 100 40', preserveAspectRatio: 'none'}, sEl('path', {d: d('mem'), fill: 'none', stroke: 'var(--t2)', 'stroke-width': '1.4', 'vector-effect': 'non-scaling-stroke'}), sEl('path', {d: d('cpu'), fill: 'none', stroke: 'var(--accent)', 'stroke-width': '1.6', 'vector-effect': 'non-scaling-stroke'}))) : null, h('div', {class: 'cols'}, h('div', {class: 'c1'}, h('div', {class: 'sect', style: {marginTop: '0'}}, '磁盘详情'), mounts.slice(0, 3).map(drow)), cons ? h('div', {class: 'c2'}, h('div', {class: 'sect', style: {marginTop: '0'}}, '容器', h('span', {class: 'r'}, cons.running + ' / ' + cons.total + ' 运行中 ›')), tops.map(c => h('div', {class: 'crow'}, h('span', {class: 'cd ' + ccls(c.state)}), h('span', {class: 'cn'}, c.name), h('span', {class: 'cm'}, fmtBytes(c.memory_bytes))))) : null), h('div', {class: 'foot'}, '更新于 ' + String(f.at || '').slice(11, 19) + ' · size=' + size + ' · device=' + device + ' · mode=' + mode));
  }
}
</script></body></html>`
}

function systemMockPageHtml(): string {
  const payload = builtinMetrics('system', Date.now())
  const status = metricsStatus(payload)
  const fallback = safeJson({ status, body: payload })
  return `<!doctype html><html lang="zh-CN" data-builtin="system"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover"><title>机器状态 · Hearth</title><style>
*{box-sizing:border-box;margin:0;padding:0}
html,body{height:100%;height:100dvh;overflow:hidden;background:var(--canvas,Canvas);color:var(--t1,CanvasText);font:13px/1.4 -apple-system,BlinkMacSystemFont,"SF Pro Text","PingFang SC",system-ui,sans-serif;font-variant-numeric:tabular-nums}
.cockpit{display:flex;flex-direction:column;height:100%;max-width:1520px;margin:0 auto;padding:12px 14px;gap:12px;min-height:0}
.topbar{display:flex;align-items:center;gap:10px;min-height:34px;flex:none}
.topbar h1{font-size:16px;font-weight:600}
.pill{padding:2px 9px;border-radius:999px;background:var(--card,ButtonFace);border:1px solid var(--line-2,GrayText);font-size:11px;color:var(--t2,GrayText)}
.meta{margin-left:auto;font-size:11px;color:var(--t3,GrayText)}
.bento{flex:1;min-height:0;display:grid;gap:12px;grid-template-columns:repeat(12,minmax(0,1fr));grid-template-rows:auto minmax(0,1.15fr) minmax(0,1fr)}
.pc{background:var(--card,Canvas);border:1px solid var(--line-2,GrayText);border-radius:14px;padding:12px 14px;min-width:0;min-height:0;display:flex;flex-direction:column;overflow:hidden}
.k{grid-column:span 3}.c{grid-column:span 6}.d{grid-column:span 4}
.lb{font-size:11px;color:var(--t3,GrayText)}.val{font-size:28px;font-weight:600;line-height:1.1;margin-top:4px}.sub{font-size:11px;color:var(--t3,GrayText);margin-top:4px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.plot{flex:1;min-height:48px;margin-top:6px}.plot svg{display:block;width:100%;height:100%}
.row{display:flex;gap:10px;padding:6px 0;border-top:1px solid var(--line-2,GrayText);font-size:12px}.row:first-child{border-top:0}.row .r{margin-left:auto;color:var(--t3,GrayText)}
.cores{flex:1;display:grid;grid-template-columns:repeat(8,minmax(0,1fr));gap:6px;margin-top:6px;align-items:end}
.core{height:100%;display:flex;flex-direction:column;justify-content:flex-end;gap:3px;min-height:24px}
.core i{display:block;width:100%;background:var(--accent,Highlight);border-radius:3px}
@media (max-width:720px){.bento{grid-template-columns:repeat(2,minmax(0,1fr));grid-template-rows:auto minmax(0,1fr) minmax(0,1fr) minmax(0,1fr)}.k,.d{grid-column:span 1}.c{grid-column:span 2}}
</style></head><body><main class="cockpit" id="page"></main><script>
'use strict';
const FALLBACK = ${fallback};
const METRICS = '/apps/system/api/metrics';
fetch('/api/theme',{cache:'no-store'}).then(r=>r.ok?r.json():null).then(t=>{
  if(!t||!t.tokens)return;
  const dark=matchMedia('(prefers-color-scheme: dark)').matches;
  const m=(t.params&&t.params.mode!=='system')?t.params.mode:(dark?'dark':'light');
  const tk=t.tokens[m]||t.tokens.dark||{};
  for(const k of Object.keys(tk))document.documentElement.style.setProperty('--'+k,tk[k]);
}).catch(()=>{});
function h(t,c,...kids){const e=document.createElement(t);if(c)e.className=c;for(const k of kids)if(k!=null)e.appendChild(typeof k==='object'&&k.nodeType?k:document.createTextNode(String(k)));return e;}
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
function splinePlot(valsA,valsB,maxV){
  const box=h('div','plot');
  const W=360,H=120,n=valsA.length;
  if(n<2)return box;
  const x=i=>i/(n-1)*W,y=v=>H-6-Math.min(1,Math.max(0,v/(maxV||1)))*(H-12);
  const dA=monoPath(valsA.map((v,i)=>({x:x(i),y:y(v)}))),dB=monoPath(valsB.map((v,i)=>({x:x(i),y:y(v)})));
  box.appendChild(svgEl('svg',{viewBox:'0 0 '+W+' '+H},
    svgEl('path',{d:dA+' L'+W+' '+H+' L0 '+H+'Z',fill:'var(--accent-soft,Highlight)',opacity:'0.4'}),
    svgEl('path',{d:dB,fill:'none',stroke:'var(--t2,GrayText)','stroke-width':'1.6','stroke-linecap':'round'}),
    svgEl('path',{d:dA,fill:'none',stroke:'var(--accent,Highlight)','stroke-width':'2.2','stroke-linecap':'round'}),
  ));
  return box;
}
function show(status,f){
  const root=document.getElementById('page');
  if(status!==200||!f||f.error){root.replaceChildren(h('div','pc',h('h1',null,f&&f.error&&f.error.code==='metrics_unsupported'?'读不到系统指标':'暂时读不到数据'),h('p','sub',(f&&f.error&&f.error.message)||'请稍后重试')));return;}
  const mounts=(f.disks&&f.disks.mounts)||[],procs=(f.processes&&f.processes.top)||[],hist=f.history||[],nh=(f.net&&f.net.history)||[];
  const cons=f.containers?f.containers.running+' / '+f.containers.total+' 运行中':'未配置';
  const cores=(f.cpu&&f.cpu.core_percent)||[];
  const coreGrid=h('div','cores',...cores.slice(0,16).map(p=>{const b=document.createElement('i');b.style.height=Math.max(6,Math.round(p))+'%';return h('div','core',b);}));
  const netMax=Math.max(1024,...nh.map(p=>Math.max(p.rx_bps,p.tx_bps)));
  root.replaceChildren(
    h('div','topbar',h('h1',null,'机器状态'),h('span','pill',f.hostname||'—'),h('span','meta','更新于 '+String(f.at||'').slice(11,19))),
    h('div','bento',
      h('div','pc k',h('div','lb','CPU'),h('div','val',Math.round(f.cpu.percent)+'%'),h('div','sub',f.cpu.cores+' 核')),
      h('div','pc k',h('div','lb','内存'),h('div','val',Math.round(f.memory.percent)+'%'),h('div','sub',(f.memory.used/1073741824).toFixed(1)+' GB')),
      h('div','pc k',h('div','lb','磁盘'),h('div','val',mounts.length+' 个'),h('div','sub','查看挂载明细')),
      h('div','pc k',h('div','lb','容器'),h('div','val',f.containers?String(f.containers.running):'—'),h('div','sub',cons)),
      h('div','pc c',h('div','lb','最近 5 分钟 · CPU 与内存平滑曲线'),splinePlot(hist.map(p=>p.cpu),hist.map(p=>p.mem),100)),
      h('div','pc c',h('div','lb','最近 1 小时 · 网络速率平滑曲线'),splinePlot(nh.map(p=>p.rx_bps),nh.map(p=>p.tx_bps),netMax)),
      h('div','pc d',h('div','lb','CPU 逐核均衡器'),coreGrid),
      h('div','pc d',h('div','lb','挂载点'),...mounts.slice(0,4).map(m=>h('div','row',h('span',null,m.mount),h('span','r',m.usage?Math.round(m.usage.percent)+'%':'—')))),
      h('div','pc d',h('div','lb','进程 Top '+procs.length),...procs.slice(0,4).map(p=>h('div','row',h('span',null,p.name+' #'+p.pid),h('span','r',p.cpu_percent.toFixed(1)+'%'))))
    )
  );
}
if(location.protocol==='about:')show(FALLBACK.status,FALLBACK.body);
else fetch(METRICS,{cache:'no-store'}).then(r=>r.json().then(b=>show(r.status,b))).catch(()=>show(FALLBACK.status,FALLBACK.body));
</script></body></html>`
}

/** A stand-in for a size page the binary ships: the parameters the card was asked with, in the kit's classes. */
export function builtinWidgetHtml(
  id: string,
  name: string,
  size: Exclude<Size, 'icon'>,
  device: 'desktop' | 'phone',
  mode: Mode,
  tokens: TokenSet,
  kitCSS: string,
): string | null {
  if (!isBuiltinWidget(id, name)) return null
  if (id === 'containers') {
    const body = builtinMetrics('containers', Date.now())
    return containersWidgetMockHtml(size, device, mode, tokens, kitCSS, metricsStatus(body), body)
  }
  const vars = Object.keys(tokens)
    .sort()
    .map((k) => `--${k}:${tokens[k]};`)
    .join('')
  const pad = device === 'phone' ? '--pad:12px;--hero:32px' : '--pad:16px;--hero:40px'
  const root = `:root{color-scheme:${mode === 'light' ? 'light' : 'dark'};${vars}${pad}}`
  if (id === 'system' && name === 'overview') return systemMockWidgetHtml(size, device, mode, root, kitCSS)
  const app = BUILTIN_APPS[id as BuiltinId]
  return `<!doctype html><html lang="zh-CN" data-builtin="${id}" data-widget="${name}"><head><meta charset="utf-8"><title>${app.name}</title><style>${root}\n${kitCSS}</style></head><body><div class="w"><div class="wh">${app.name}<span class="meta">mock</span></div><div class="capn">组件页面还没有做</div><div class="foot">size=${size} · device=${device} · mode=${mode}</div></div></body></html>`
}

/** A stand-in for the full page of an official app, /apps/<id>/. */
export function builtinPageHtml(id: string): string | null {
  if (!isBuiltin(id)) return null
  if (id === 'system') return systemMockPageHtml()
  const body = builtinMetrics('containers', Date.now())
  return containersPageMockHtml(metricsStatus(body), body)
}

/** The check the server adds for the machine the official apps read. */
export const HOSTSTAT_CHECK: DiagnosticCheck = { id: 'hoststat', title: '主机指标', status: 'ok', detail: `${CORES} 核 · 内存 44% · ${CONTAINERS.length} 个容器` }
