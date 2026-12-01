import type {
  AppNetwork,
  AppRemoteState,
  HearthNetwork,
  HearthRemoteState,
  NetworkState,
  TailnetInfo,
  TailnetStateName,
} from '../lib/types'

// Pure logic of 设置 › 网络与远程访问: from the state the server sends to
// what each card and row shows. Nothing here touches the DOM or the store.

/** Where the page itself was opened: the hostname and host:port in the address bar, and whether it is HTTPS. */
export interface PageOrigin {
  hostname: string
  host: string
  secure: boolean
}

export type Tone = 'ok' | 'warn' | 'bad' | 'off'

export interface Pill {
  label: string
  tone: Tone
  /** The sentence behind the badge, shown on hover. */
  title?: string
}

const LOOPBACK = new Set(['localhost', '127.0.0.1', '::1', '[::1]'])

/** Whether the page is open through an address of the LAN (not loopback, not the tailnet). */
export function openedViaLan(origin: PageOrigin): boolean {
  return !origin.secure && origin.hostname !== '' && !LOOPBACK.has(origin.hostname)
}

export interface LanView {
  reachable: boolean
  listen: string
  /** The port of Hearth's own address. */
  port: string
  /** The address to show: the one this page is open through when it is a LAN one, else the server's best. */
  url: string
  /** Every address there is, `url` first. */
  addresses: string[]
  /** The start command that makes Hearth reachable from the LAN. */
  command: string
  /** This page is already open through the LAN. */
  viaLan: boolean
}

/**
 * The LAN card. The address this page was opened through comes first: it is
 * the one known to work from where the user is. A page over the tailnet
 * (HTTPS) is not on the LAN, so there the server's candidates stand.
 */
export function lanView(net: NetworkState, origin: PageOrigin, hostname: string): LanView {
  const hearth = net.hearth
  const port = hearth.listen.slice(hearth.listen.lastIndexOf(':') + 1)
  const viaLan = openedViaLan(origin)
  const own = viaLan && origin.host ? `http://${origin.host}/` : ''
  const server = hearth.lan_addresses.filter((a) => a !== own)
  const addresses = (own ? [own, ...server] : server).slice()
  const url = addresses[0] ?? (hostname && port ? `http://${hostname}:${port}/` : '')
  return {
    reachable: hearth.lan_reachable,
    listen: hearth.listen,
    port,
    url,
    addresses,
    command: `hearth serve --listen 0.0.0.0:${port}`,
    viaLan,
  }
}

/** The host (no port) the app rows write their addresses with: the one of the LAN card. */
export function lanHostOf(view: LanView): string {
  if (!view.url) return ''
  try {
    return new URL(view.url).hostname
  } catch {
    return ''
  }
}

/** "检查于 HH:MM", local time. */
export function clockText(ms: number): string {
  const d = new Date(ms)
  const pad = (n: number): string => String(n).padStart(2, '0')
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export const OPERATOR_FIX = 'sudo tailscale set --operator=$USER'

export function tailnetPill(state: TailnetStateName): Pill {
  switch (state) {
    case 'connected':
      return { label: '已连接', tone: 'ok' }
    case 'no_https':
      return { label: '已连接', tone: 'ok' }
    case 'not_running':
      return { label: '未连接', tone: 'warn', title: '已安装，但还没有登录，或已经停止' }
    case 'denied':
      return { label: '无权限', tone: 'bad', title: '已安装，但当前用户不是 operator' }
    default:
      // Not a problem: a machine without Tailscale is the normal case.
      return { label: '未配置', tone: 'off' }
  }
}

/** The title row of the Tailscale card. */
export function tailnetLead(net: NetworkState, dnsName: string): { title: string; desc: string } {
  const ts = net.tailscale
  if (ts.state === 'connected') return { title: 'Tailscale', desc: `已连接 · ${dnsName}` }
  // What the server says about it, in its words; the fallbacks only cover an old server.
  const fallback: Record<TailnetStateName, string> = {
    connected: '已连接',
    no_https: '已连接，但没有开启 HTTPS 证书',
    not_running: '已安装，但还没有登录，或已经停止',
    denied: '已安装，但 Hearth 没有权限读写它的 serve 配置',
    unconfigured: '连不上 Tailscale 的本地接口：没有安装，或没有在运行',
  }
  return { title: 'Tailscale', desc: ts.detail || fallback[ts.state] }
}

/** What the Tailscale card says below its title when Tailscale cannot be used. */
export interface TailnetGuide {
  /** The first line, with the warning sign. Empty for a machine without Tailscale. */
  warn: string
  text: string
  /** The command that makes it work, when there is one to copy. */
  fix: string
  footnote: string
}

export function tailnetGuide(ts: TailnetInfo): TailnetGuide | null {
  switch (ts.state) {
    case 'denied':
      return {
        warn: 'Hearth 通过 Tailscale 的本地接口读写 serve 配置，当前用户需要是 operator',
        text: '局域网访问不受影响；已经写入的条目继续有效，但 Hearth 不会再维护它们。',
        fix: ts.fix || OPERATOR_FIX,
        footnote: '把运行 Hearth 的用户设为 operator 后点「重新检查」。',
      }
    case 'not_running':
      return {
        warn: '已安装，但还没有登录，或已经停止',
        text: '登录后，Hearth 会把它自己和已发布的应用一并暴露到你的 tailnet。',
        fix: ts.fix || 'tailscale up',
        footnote: '运行上面的命令登录，再点「重新检查」。',
      }
    case 'unconfigured':
      return {
        warn: '',
        text: '不配置也能在局域网里正常使用。配置后，Hearth 会把它自己和已发布的应用一并暴露到你的 tailnet。',
        fix: ts.fix || OPERATOR_FIX,
        footnote: '装好并登录 Tailscale 后，把运行 Hearth 的用户设为 operator，再回来重新检查。',
      }
    default:
      return null
  }
}

/** Hearth's own entry, for the 远程地址 row of the Tailscale card. */
export interface SelfView {
  state: HearthRemoteState
  url: string
  /** A user-made entry: recognized, never touched. */
  manual: boolean
  pill: Pill | null
  note: string
  /** The button the row offers, and the toast after it. */
  action: 'reexpose' | null
  /** A command that gets past what is wrong, when there is one. */
  fix: string
}

/** The tailnet column is only shown while Tailscale is connected with HTTPS. */
export function tailnetUsable(ts: TailnetInfo): boolean {
  return ts.state === 'connected'
}

export function selfView(net: NetworkState): SelfView {
  const hearth = net.hearth
  const none: SelfView = { state: hearth.remote_state, url: '', manual: false, pill: null, note: '', action: null, fix: '' }
  if (!tailnetUsable(net.tailscale)) return none
  const url = hearth.remote_url ?? ''
  const funnel = net.warnings?.find((w) => w.includes('Hearth 的远程地址没有写入'))
  switch (hearth.remote_state) {
    case 'ok':
      return { ...none, url }
    case 'manual':
      return {
        ...none,
        url,
        manual: true,
        note: '这条 serve 条目是你手动添加的，Hearth 只读识别，不会改动它。',
      }
    case 'broken':
      if (!hearth.managed) {
        return {
          ...none,
          url,
          manual: true,
          pill: { label: '指向的端口没有服务', tone: 'warn', title: '条目在，但它转发到的本机端口上没有服务在监听' },
          note: '这条是你手动添加的 serve 条目，Hearth 只读识别，不会改动它；请确认它指向的端口上有服务在监听。',
        }
      }
      return {
        ...none,
        url,
        pill: { label: '指向的端口没有服务', tone: 'warn', title: '条目在，但它转发到的本机端口上没有服务在监听' },
        note: '确认 Hearth 正在运行后重新写入。',
        action: 'reexpose',
      }
    case 'removed':
      return {
        ...none,
        pill: { label: '条目已被移除', tone: 'warn', title: '这条 serve 条目被手动移除，Hearth 不会自动补回' },
        note: '手动移除的条目不会自动补回。',
        action: 'reexpose',
      }
    case 'changed':
      return {
        ...none,
        pill: { label: '条目被手动改了指向', tone: 'warn' },
        note: 'Hearth 不再维护它；下一次对账时会在另一个端口新建一条。',
      }
    case 'funnel':
      return {
        ...none,
        pill: { label: '端口开着 Funnel', tone: 'bad' },
        note: funnel ?? '这个端口允许 Funnel（对公网开放）。Hearth 没有登录，不会把自己写到这个端口。',
        fix: hearth.remote_port ? `tailscale funnel --https=${hearth.remote_port} off` : '',
      }
    default:
      return { ...none, pill: { label: '等待写入', tone: 'off', title: '下一次对账时写入，最多一分钟' } }
  }
}

/** One app's tailnet cell. */
export interface RemoteCell {
  kind: 'blank' | 'pill' | 'address' | 'button'
  pill: Pill
  /** A tailnet port, shown as `:8443` next to the badge. */
  port?: number
  /** The address to copy. */
  url?: string
  /** A sentence under the badge, for the states that need one. */
  note?: string
  action: 'expose' | 'reexpose' | 'upgrade' | null
  unexpose: boolean
}

export function remoteCell(app: AppNetwork, usable: boolean): RemoteCell {
  const blank: RemoteCell = { kind: 'blank', pill: STATE_PILL.exposed, action: null, unexpose: false }
  if (!usable) return blank
  const r = app.remote
  const pill = STATE_PILL[r.state]
  const port = r.port ?? portOf(r.url)
  switch (r.state) {
    case 'exposed':
      return { kind: 'address', pill, port, url: r.url, action: null, unexpose: true }
    case 'manual': {
      // Exposed through an entry of the user's or direct Tailscale IP: no badge of its own, one line says how it's reached.
      const isHttpDirect = r.url?.startsWith('http://') === true
      const isLocalApp = Boolean(app.local_url || app.lan_port)
      return {
        kind: 'address',
        pill,
        port,
        url: r.url,
        note: isHttpDirect ? '经 Tailscale IP 直连，不经 tailscale serve。' : '经你手动添加的 serve 条目暴露，Hearth 不改动它。',
        action: isHttpDirect && isLocalApp ? 'upgrade' : null,
        unexpose: false,
      }
    }
    case 'broken':
      return { kind: 'address', pill, port, url: r.url, note: '条目在，但应用没有在运行。', action: null, unexpose: true }
    case 'changed':
      return { kind: 'pill', pill, port, note: 'Hearth 不再维护这条条目。', action: null, unexpose: true }
    case 'removed':
      return { kind: 'button', pill, note: '手动移除的条目不会自动补回。', action: 'reexpose', unexpose: true }
    case 'manual_pending':
    case 'no_expose':
      return { kind: 'button', pill, action: 'expose', unexpose: false }
    case 'funnel':
      return { kind: 'pill', pill, port, note: `端口 ${port ?? ''} 上开着 Funnel（对公网开放），Hearth 没有把应用写到上面。`, action: null, unexpose: false }
    case 'auto_pending':
      return { kind: 'pill', pill, note: 'Tailscale 可用后由 hearth serve 自动暴露，无需操作。', action: null, unexpose: false }
    default:
      return { kind: 'pill', pill, action: null, unexpose: false }
  }
}

const STATE_PILL: Record<AppRemoteState, Pill> = {
  exposed: { label: '已暴露', tone: 'ok' },
  // A user-made entry is exposed all the same; the word beside it says whose it is.
  manual: { label: '已暴露', tone: 'ok', title: '经一条不是 Hearth 创建的 serve 条目暴露' },
  broken: { label: '打不开', tone: 'warn', title: '条目在，但应用没有在运行' },
  changed: { label: '被手动改过', tone: 'warn', title: '这条条目被手动改了指向，Hearth 不再维护它' },
  removed: { label: '已移除', tone: 'warn', title: '这条 serve 条目被手动移除，Hearth 不会自动补回' },
  funnel: { label: '未写入', tone: 'bad', title: '这个端口允许 Funnel（对公网开放），Hearth 没有把应用写到上面' },
  no_expose: { label: '不暴露', tone: 'off', title: '不自动暴露到 tailnet，需要时可手动暴露' },
  self: { label: '随 Hearth 地址', tone: 'off', title: '官方应用由 Hearth 自己的地址提供' },
  external: { label: '外部链接', tone: 'off', title: '外部链接直接打开原地址' },
  auto_pending: { label: '等待暴露', tone: 'off', title: 'Tailscale 可用后由 hearth serve 自动暴露' },
  manual_pending: { label: '未暴露', tone: 'off', title: '链接应用要点「暴露」才暴露' },
}

/** The tailnet port of a remote address, for an old server that sends no port. */
export function portOf(url: string | undefined): number | undefined {
  if (!url) return undefined
  try {
    const p = Number(new URL(url).port)
    return p > 0 ? p : undefined
  } catch {
    return undefined
  }
}

/** One app's LAN cell: `host:8501` for an app of this machine, a word for the others. */
export interface LanCell {
  kind: 'address' | 'text'
  text: string
  url?: string
}

export function lanCell(app: AppNetwork, host: string): LanCell {
  if (app.lan_port) {
    // Without a host to write it with (no address of this machine is known), the port alone still tells where it is.
    return host
      ? { kind: 'address', text: `${host}:${app.lan_port}`, url: `http://${host}:${app.lan_port}/` }
      : { kind: 'text', text: `端口 ${app.lan_port}` }
  }
  if (app.local_url) {
    try {
      const u = new URL(app.local_url)
      if (u.hostname !== '127.0.0.1' && u.hostname !== 'localhost' && u.hostname !== '::1') {
        return { kind: 'address', text: u.host, url: app.local_url }
      }
    } catch {
      // ignore invalid URL
    }
  }
  if (app.remote.state === 'external') return { kind: 'text', text: '不经 Hearth' }
  return { kind: 'text', text: '同 Hearth' }
}

/** The apps of the table, by name. */
export function sortApps(apps: AppNetwork[]): AppNetwork[] {
  return [...apps].sort((a, b) => a.name.localeCompare(b.name, 'zh-Hans-CN'))
}

/** The sentence beside the table's title. */
export function appsMeta(apps: AppNetwork[], usable: boolean): string {
  const exposed = apps.filter((a) => a.remote.state === 'exposed' || a.remote.state === 'manual').length
  return usable && exposed > 0 ? `${apps.length} 个应用 · ${exposed} 个已暴露到 tailnet` : `${apps.length} 个应用`
}

/** The footnote under the table. */
export function appsFootnote(usable: boolean, state: TailnetStateName): string {
  if (usable) return '局域网端口由 Hearth 分配并转发到应用。tailnet 一列只有 Hearth 自己创建的条目会被改动。'
  const lan = '局域网端口由 Hearth 分配并转发到应用。'
  if (state === 'no_https') return `${lan}开启 HTTPS 证书后，已发布的应用才会暴露到 tailnet。`
  if (state === 'denied') return `${lan}Hearth 现在读不到 Tailscale 的配置，远程一列暂时无法显示。`
  return `${lan}配置 Tailscale 后，这里会出现每个应用的远程地址。`
}

/** The line under the LAN card. */
export const LAN_FOOTNOTE = '每个应用有自己的访问端口（8500–8599），由 Hearth 转发到应用；下面就是手机上要打开的地址。'

/** The warning at the top of the page: only one thing at a time, the most pressing. */
export interface Banner {
  tone: Tone
  title: string
  desc: string
  action: 'recheck' | 'copy-command' | 'reexpose' | null
}

export function bannerOf(net: NetworkState, lan: LanView): Banner | null {
  const ts = net.tailscale
  if (ts.state === 'denied') {
    return { tone: 'bad', title: 'Hearth 没有 Tailscale 权限', desc: '远程地址和应用条目不会再自动维护', action: 'recheck' }
  }
  if (!lan.reachable) {
    return { tone: 'warn', title: '局域网设备访问不到 Hearth', desc: `现在只监听 ${lan.listen}`, action: 'copy-command' }
  }
  if (tailnetUsable(ts)) {
    const self = net.hearth.remote_state
    if (self === 'funnel') {
      const funnel = net.warnings?.find((w) => w.includes('Hearth 的远程地址没有写入'))
      return { tone: 'bad', title: 'Hearth 的远程地址没有写入', desc: funnel ?? '端口上开着 Funnel（对公网开放）', action: null }
    }
    // A user-made entry is not Hearth's to rewrite, so nothing urges the
    // user to; the Tailscale card says what is wrong with it.
    if ((self === 'removed' || self === 'broken') && net.hearth.managed) {
      return {
        tone: 'warn',
        title: self === 'removed' ? 'Hearth 还没有远程地址' : 'Hearth 的远程地址打不开',
        desc: self === 'removed' ? '条目被手动移除后，Hearth 不会自动补回' : '条目指向的本机端口没有服务在监听',
        action: 'reexpose',
      }
    }
  }
  return null
}

/** The label of the kind under an app's name, as the table shows it. */
export function kindLabel(app: Pick<AppNetwork, 'kind'>): string {
  switch (app.kind) {
    case 'link':
      return '链接'
    case 'static':
      return '静态页面'
    case 'builtin':
      return '官方'
    default:
      return '本机服务'
  }
}

/** hearth for the banner's "what is listened on" line, in the sample's wording. */
export function listenText(hearth: HearthNetwork): string {
  return hearth.lan_reachable
    ? `监听 ${hearth.listen} · 同一网络里的手机和电脑直接打开`
    : `只监听 ${hearth.listen} · 局域网里的设备访问不到`
}
