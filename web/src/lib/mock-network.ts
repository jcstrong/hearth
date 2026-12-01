// Network state for the mock (网络与远程访问): the two /api/network routes and
// a mock-only third one that stages a scenario. mock.ts owns the db and the
// route table and hands this file what it needs through NetworkHost; nothing
// here imports mock.ts or mock-v1.ts, so the three never form an import
// cycle. There is no reconciliation loop: whatever the scenario says is what
// the page shows.
//
// The scenario starts from the address the page was opened with, and the
// console can change it. In the mock dev server (npm run dev:mock), open
// 设置 › 网络与远程访问 in a page loaded from, for instance:
//   ?ts=connected&remote=removed&listen=loopback
//     ts: unconfigured | connected (the default) | denied | not_running | no_https
//     remote: ok (the default) | manual | removed | broken | funnel | changed | none
//     listen: lan (the default) | loopback     remove, funnel, broken: comma-separated app ids
//   __hearthMockNetwork.set({ ts: 'denied' })     the same switches at run time
//   __hearthMockNetwork.set({ remove: ['jjz'] })  someone removed jjz's serve entry by hand
//   __hearthMockNetwork.set({ remove: [] })       it is back
import type {
  AppNetwork,
  AppRemote,
  HearthRemoteState,
  HomeApp,
  NetworkState,
  TailnetStateName,
} from './types'

export const MOCK_HOSTNAME = 'home-server'
export const MOCK_LAN_IP = '192.168.1.20'
export const MOCK_PORT = 7700
const DNS = `${MOCK_HOSTNAME}.tail8e2c.ts.net`
const SELF_URL = `https://${DNS}/`
const OPERATOR_FIX = 'sudo tailscale set --operator=$USER'

export type ListenScope = 'lan' | 'loopback'

/** What the mock's Tailscale is doing, and what became of the entries. */
export interface NetworkScenario {
  ts: TailnetStateName
  /** Hearth's own entry. */
  remote: HearthRemoteState
  listen: ListenScope
  /** Apps whose serve entry someone removed by hand: id → the entry that was there. */
  removed: Record<string, { port: number; url: string }>
  /** Apps Hearth did not put on the tailnet because their port allows Funnel. */
  funnel: string[]
  /** Apps whose service does not answer behind their entry. */
  broken: string[]
}

/** What the console and the staging route may change. */
export interface ScenarioPatch {
  ts?: TailnetStateName
  remote?: HearthRemoteState
  listen?: ListenScope
  /** The apps whose entry is removed by hand, all of them: one missing from the list gets its entry back. */
  remove?: string[]
  funnel?: string[]
  broken?: string[]
}

/** What mock.ts lends this file. */
export interface NetworkHost {
  /** Every app as the home screen sees it, with noExpose / managedExpose flags. */
  apps: () => (HomeApp & { noExpose?: boolean; managedExpose?: boolean })[]
  /** The stored app, to take its entry away and put it back. */
  rawApp: (id: string) => { remote_url?: string } | undefined
  fail: (status: number, code: string, message: string, fixHint: string) => never
}

export interface NetworkApi {
  /** GET /api/network */
  state(now: number): NetworkState
  /** POST /api/network/expose-self */
  exposeSelf(now: number): NetworkState
  /** POST /api/network/mock: a mock-only route that stages a scenario. */
  stage(patch: ScenarioPatch, now: number): NetworkState
}

const TS_STATES: TailnetStateName[] = ['unconfigured', 'denied', 'not_running', 'no_https', 'connected']
const SELF_STATES: HearthRemoteState[] = ['ok', 'manual', 'removed', 'broken', 'funnel', 'changed', 'none']

function defaultScenario(): NetworkScenario {
  return { ts: 'connected', remote: 'ok', listen: 'lan', removed: {}, funnel: [], broken: [] }
}

let scenario: NetworkScenario | null = null
let staged = false

export function networkScenario(): NetworkScenario {
  scenario ??= defaultScenario()
  return scenario
}

/** Starts over (the default scenario, read from the address again on the next request). For tests. */
export function resetNetworkScenario(): void {
  scenario = null
  staged = false
}

// ---- the view ----

function portOf(u: string | undefined): number | undefined {
  if (!u) return undefined
  try {
    const p = new URL(u).port
    return p ? Number(p) : undefined
  } catch {
    return undefined
  }
}

/** The tailnet port of an app: its own port, as the server prefers, else the one in its tailnet address. */
function tailnetPort(app: Pick<HomeApp, 'local_url' | 'remote_url'>): number | undefined {
  return portOf(app.local_url) ?? portOf(app.remote_url)
}

type TailnetText = Pick<NetworkState['tailscale'], 'state' | 'https' | 'detail' | 'fix'>

const TAILNET_TEXT: Record<TailnetStateName, TailnetText> = {
  unconfigured: { state: 'unconfigured', https: false, detail: '连不上 Tailscale 的本地接口：没有安装，或没有在运行', fix: OPERATOR_FIX },
  denied: { state: 'denied', https: false, detail: '已安装，但 Hearth 没有权限读写它的 serve 配置', fix: OPERATOR_FIX },
  not_running: { state: 'not_running', https: true, detail: '已安装，但还没有登录，或已经停止', fix: 'tailscale up' },
  no_https: { state: 'no_https', https: false, detail: '已连接，但没有开启 HTTPS 证书', fix: '在 Tailscale 管理后台开启 MagicDNS 与 HTTPS 证书' },
  connected: { state: 'connected', https: true, detail: '', fix: '' },
}

/** One app's tailnet column, from its record and the scenario. noExpose is set for an app the server keeps off the tailnet on purpose: published that way, or taken off it since. */
export function appRemote(app: HomeApp & { noExpose?: boolean; managedExpose?: boolean }, sc: NetworkScenario): AppRemote {
  const removed = sc.removed[app.id]
  const served: AppRemote = { state: 'exposed', managed: true, port: tailnetPort(app), url: app.remote_url }
  if (app.kind === 'builtin') return { state: 'self', managed: false }
  // A link elsewhere is never on the tailnet through Hearth.
  if (app.kind === 'link' && !app.local_url) return { state: 'external', managed: false }
  if (sc.funnel.includes(app.id)) return { state: 'funnel', managed: false, port: tailnetPort(app) }
  if (removed && !app.remote_url) return { state: 'removed', managed: true, port: removed.port }
  if (app.remote_url) {
    if (sc.broken.includes(app.id)) return { ...served, state: 'broken' }
    if (app.remote_url.startsWith('http://')) return { ...served, state: 'manual', managed: false }
    // A link that is on the tailnet without a Hearth-managed exposure got there through the user's own entry.
    return app.kind === 'link' && !app.managedExpose ? { ...served, state: 'manual', managed: false } : served
  }
  if (app.noExpose) return { state: 'no_expose', managed: false }
  return { state: app.kind === 'link' ? 'manual_pending' : 'auto_pending', managed: false }
}

/** GET /api/network, in the server's shape. */
export function networkView(apps: readonly (HomeApp & { noExpose?: boolean; managedExpose?: boolean })[], sc: NetworkScenario, now: number): NetworkState {
  const usable = sc.ts === 'connected'
  const lan = sc.listen === 'lan'
  const tailscale: NetworkState['tailscale'] = { ...TAILNET_TEXT[sc.ts] }
  if (tailscale.detail === '') {
    tailscale.detail = undefined
    tailscale.fix = undefined
  }
  if (sc.ts === 'connected' || sc.ts === 'no_https') tailscale.dns_name = DNS
  const self: NetworkState['hearth'] = {
    listen: `${lan ? '0.0.0.0' : '127.0.0.1'}:${MOCK_PORT}`,
    lan_reachable: lan,
    // The server gives the candidates while loopback-only too, next to the command that gets them.
    lan_addresses: [`http://${MOCK_LAN_IP}:${MOCK_PORT}/`, `http://${MOCK_HOSTNAME}:${MOCK_PORT}/`],
    remote_state: usable ? sc.remote : 'none',
    managed: false,
  }
  const warnings: string[] = []
  if (usable) {
    self.remote_port = 443
    if (sc.remote === 'ok' || sc.remote === 'broken') {
      self.remote_url = SELF_URL
      self.managed = true
    } else if (sc.remote === 'manual') {
      self.remote_url = SELF_URL
    } else if (sc.remote === 'removed') {
      self.managed = true
    } else if (sc.remote === 'funnel') {
      warnings.push('Hearth 的远程地址没有写入：端口 443 上开着 Funnel（对公网开放）。Hearth 没有登录，不会把自己写到这个端口。')
    } else if (sc.remote === 'changed') {
      warnings.push('Hearth 原来的 serve 条目（端口 443）被手动改了指向，Hearth 不再维护它。')
    }
  }
  const rows: AppNetwork[] = apps.map((app) => ({
    id: app.id,
    name: app.name,
    kind: app.kind,
    ...(app.local_url ? { local_url: app.local_url } : {}),
    lan_port: app.lan_port,
    remote: appRemote(app, sc),
  }))
  let managed = self.remote_state === 'ok' ? 1 : 0
  let others = self.remote_state === 'manual' || self.remote_state === 'changed' ? 1 : 0
  const broken: string[] = []
  for (const r of rows) {
    if (r.remote.managed) managed++
    if (r.remote.state === 'manual') others++
    if (r.remote.state === 'broken' || r.remote.state === 'changed') broken.push(r.name)
    if (r.remote.state === 'funnel') warnings.push(`「${r.name}」没有写入 tailnet 条目：端口 ${r.remote.port ?? ''} 上开着 Funnel（对公网开放）。`)
  }
  return {
    checked_at: now,
    tailscale,
    hearth: self,
    serve: usable ? { managed, others, broken } : null,
    apps: rows,
    ...(warnings.length > 0 ? { warnings } : {}),
  }
}

// ---- the routes ----

const TAILNET_CODES: Record<Exclude<TailnetStateName, 'connected' | 'no_https'>, [string, string]> = {
  unconfigured: ['tailscale_unavailable', 'cannot reach tailscaled LocalAPI'],
  denied: ['tailscale_denied', 'Tailscale would not let Hearth change its serve configuration'],
  not_running: ['tailscale_not_running', 'tailscale backend state is Stopped'],
}

/** Applies a patch to the scenario. Taking an entry away also clears the app's tailnet address, as far as the app is concerned; listing it again puts that back. */
function applyPatch(host: NetworkHost, patch: ScenarioPatch): void {
  const sc = networkScenario()
  if (patch.ts !== undefined) sc.ts = patch.ts
  if (patch.remote !== undefined) sc.remote = patch.remote
  if (patch.listen !== undefined) sc.listen = patch.listen
  if (patch.funnel !== undefined) sc.funnel = patch.funnel
  if (patch.broken !== undefined) sc.broken = patch.broken
  // An app with a tailnet address again got it back some other way (through
  // the app's own「暴露」): it is no longer one whose entry is missing.
  for (const id of Object.keys(sc.removed)) {
    if (host.rawApp(id)?.remote_url) delete sc.removed[id]
  }
  if (patch.remove === undefined) return
  for (const id of Object.keys(sc.removed)) {
    if (!patch.remove.includes(id)) {
      const app = host.rawApp(id)
      if (app) app.remote_url = sc.removed[id].url
      delete sc.removed[id]
    }
  }
  for (const id of patch.remove) {
    const app = host.rawApp(id)
    if (!app || !app.remote_url || sc.removed[id]) continue
    sc.removed[id] = { port: tailnetPort(app) ?? 443, url: app.remote_url }
    app.remote_url = undefined
  }
}

/** The scenario the page was opened with. */
function initialScenario(): ScenarioPatch {
  const patch: ScenarioPatch = {}
  if (typeof window === 'undefined') return patch
  const q = new URLSearchParams(window.location.search)
  const ts = q.get('ts')
  if (ts && (TS_STATES as string[]).includes(ts)) patch.ts = ts as TailnetStateName
  const remote = q.get('remote')
  if (remote && (SELF_STATES as string[]).includes(remote)) patch.remote = remote as HearthRemoteState
  const listen = q.get('listen')
  if (listen === 'lan' || listen === 'loopback') patch.listen = listen
  const ids = (key: string): string[] | undefined => {
    const v = q.get(key)
    return v === null ? undefined : v.split(',').filter(Boolean)
  }
  patch.remove = ids('remove')
  patch.funnel = ids('funnel')
  patch.broken = ids('broken')
  return patch
}

export function networkApi(host: NetworkHost): NetworkApi {
  const state = (now: number): NetworkState => {
    if (!staged) {
      staged = true
      applyPatch(host, initialScenario())
    }
    return networkView(host.apps(), networkScenario(), now)
  }
  return {
    state,
    exposeSelf: (now) => {
      state(now)
      const sc = networkScenario()
      if (sc.ts !== 'connected') {
        const [code, message] = sc.ts === 'no_https' ? ['tailscale_no_https', 'this node has no HTTPS certificate domain'] : TAILNET_CODES[sc.ts]
        host.fail(503, code, message, TAILNET_TEXT[sc.ts].fix ?? '')
      }
      if (sc.remote === 'funnel') {
        host.fail(409, 'funnel_port', 'tailnet port 443 allows Funnel, which publishes it to the public internet', 'turn Funnel off first: tailscale funnel --https=443 off')
      }
      if (sc.remote === 'changed') {
        host.fail(409, 'serve_entry_changed', 'the serve entry on tailnet port 443 no longer forwards to Hearth', 'remove it yourself, then try again')
      }
      sc.remote = 'ok'
      return state(now)
    },
    stage: (patch, now) => {
      state(now)
      applyPatch(host, patch)
      return state(now)
    },
  }
}

/** The console helper of the mock: the settings sample's switches, at run time. */
export interface HearthMockNetwork {
  set(patch: ScenarioPatch): Promise<NetworkState>
}

declare global {
  interface Window {
    __hearthMockNetwork?: HearthMockNetwork
  }
}

if (typeof window !== 'undefined') {
  window.__hearthMockNetwork = {
    set: (patch) =>
      fetch('/api/network/mock', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(patch),
      }).then((r) => r.json() as Promise<NetworkState>),
  }
}
