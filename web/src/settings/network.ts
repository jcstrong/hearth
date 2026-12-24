import { intlLocale, t } from '../i18n'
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
      return { label: t('net.ts.connected'), tone: 'ok' }
    case 'no_https':
      return { label: t('net.ts.connected'), tone: 'ok' }
    case 'not_running':
      return { label: t('net.ts.notRunning'), tone: 'warn', title: t('net.ts.notRunningTitle') }
    case 'denied':
      return { label: t('net.ts.denied'), tone: 'bad', title: t('net.ts.deniedTitle') }
    default:
      // Not a problem: a machine without Tailscale is the normal case.
      return { label: t('net.ts.unconfigured'), tone: 'off' }
  }
}

/** The title row of the Tailscale card. */
export function tailnetLead(net: NetworkState, dnsName: string): { title: string; desc: string } {
  const ts = net.tailscale
  if (ts.state === 'connected') return { title: 'Tailscale', desc: t('net.ts.leadConnected', { dnsName }) }
  // What the server says about it, in its words; the fallbacks only cover an old server.
  const fallback: Record<TailnetStateName, string> = {
    connected: t('net.ts.connected'),
    no_https: t('net.ts.noHttps'),
    not_running: t('net.ts.notRunningTitle'),
    denied: t('net.ts.deniedDesc'),
    unconfigured: t('net.ts.unconfiguredDesc'),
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
        warn: t('net.ts.guideDeniedWarn'),
        text: t('net.ts.guideDeniedText'),
        fix: ts.fix || OPERATOR_FIX,
        footnote: t('net.ts.guideDeniedFoot'),
      }
    case 'not_running':
      return {
        warn: t('net.ts.notRunningTitle'),
        text: t('net.ts.guideNotRunningText'),
        fix: ts.fix || 'tailscale up',
        footnote: t('net.ts.guideNotRunningFoot'),
      }
    case 'unconfigured':
      return {
        warn: '',
        text: t('net.ts.guideUnconfText'),
        fix: ts.fix || OPERATOR_FIX,
        footnote: t('net.ts.guideUnconfFoot'),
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
  const funnel = net.warnings?.find((w) => w.includes('Funnel') || w.includes('Hearth 的远程地址没有写入'))
  switch (hearth.remote_state) {
    case 'ok':
      return { ...none, url }
    case 'manual':
      return {
        ...none,
        url,
        manual: true,
        note: t('net.self.manualNote'),
      }
    case 'broken':
      if (!hearth.managed) {
        return {
          ...none,
          url,
          manual: true,
          pill: { label: t('net.self.brokenLabel'), tone: 'warn', title: t('net.self.brokenTitle') },
          note: t('net.self.brokenManualNote'),
        }
      }
      return {
        ...none,
        url,
        pill: { label: t('net.self.brokenLabel'), tone: 'warn', title: t('net.self.brokenTitle') },
        note: t('net.self.brokenNote'),
        action: 'reexpose',
      }
    case 'removed':
      return {
        ...none,
        pill: { label: t('net.self.removedLabel'), tone: 'warn', title: t('net.self.removedTitle') },
        note: t('net.self.removedNote'),
        action: 'reexpose',
      }
    case 'changed':
      return {
        ...none,
        pill: { label: t('net.self.changedLabel'), tone: 'warn' },
        note: t('net.self.changedNote'),
      }
    case 'funnel':
      return {
        ...none,
        pill: { label: t('net.self.funnelLabel'), tone: 'bad' },
        note: funnel ?? t('net.self.funnelNote'),
        fix: hearth.remote_port ? `tailscale funnel --https=${hearth.remote_port} off` : '',
      }
    default:
      return { ...none, pill: { label: t('net.self.pendingLabel'), tone: 'off', title: t('net.self.pendingTitle') } }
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
        note: isHttpDirect ? t('net.app.httpDirectNote') : t('net.app.manualNote'),
        action: isHttpDirect && isLocalApp ? 'upgrade' : null,
        unexpose: false,
      }
    }
    case 'broken':
      return { kind: 'address', pill, port, url: r.url, note: t('net.app.brokenNote'), action: null, unexpose: true }
    case 'changed':
      return { kind: 'pill', pill, port, note: t('net.app.changedNote'), action: null, unexpose: true }
    case 'removed':
      return { kind: 'button', pill, note: t('net.self.removedNote'), action: 'reexpose', unexpose: true }
    case 'manual_pending':
    case 'no_expose':
      return { kind: 'button', pill, action: 'expose', unexpose: false }
    case 'funnel':
      return { kind: 'pill', pill, port, note: t('net.app.funnelNote', { port: port ?? '' }), action: null, unexpose: false }
    case 'auto_pending':
      return { kind: 'pill', pill, note: t('net.app.autoPendingNote'), action: null, unexpose: false }
    default:
      return { kind: 'pill', pill, action: null, unexpose: false }
  }
}

const STATE_PILL: Record<AppRemoteState, Pill> = {
  get exposed(): Pill { return { label: t('net.pill.exposed'), tone: 'ok' } },
  // A user-made entry is exposed all the same; the word beside it says whose it is.
  get manual(): Pill { return { label: t('net.pill.exposed'), tone: 'ok', title: t('net.pill.manualTitle') } },
  get broken(): Pill { return { label: t('net.pill.broken'), tone: 'warn', title: t('net.pill.brokenTitle') } },
  get changed(): Pill { return { label: t('net.pill.changed'), tone: 'warn', title: t('net.pill.changedTitle') } },
  get removed(): Pill { return { label: t('net.pill.removed'), tone: 'warn', title: t('net.self.removedTitle') } },
  get funnel(): Pill { return { label: t('net.pill.funnel'), tone: 'bad', title: t('net.pill.funnelTitle') } },
  get no_expose(): Pill { return { label: t('net.pill.noExpose'), tone: 'off', title: t('net.pill.noExposeTitle') } },
  get self(): Pill { return { label: t('appform.lan.sameHearth'), tone: 'off', title: t('net.pill.selfTitle') } },
  get external(): Pill { return { label: t('net.pill.external'), tone: 'off', title: t('net.pill.externalTitle') } },
  get auto_pending(): Pill { return { label: t('net.pill.autoPending'), tone: 'off', title: t('net.app.autoPendingNote') } },
  get manual_pending(): Pill { return { label: t('addr.unexposed'), tone: 'off', title: t('net.pill.manualPendingTitle') } },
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
      : { kind: 'text', text: t('net.lan.port', { port: app.lan_port }) }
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
  if (app.remote.state === 'external') return { kind: 'text', text: t('appform.lan.noHearth') }
  return { kind: 'text', text: t('net.lan.sameHearth') }
}

/** What stands at the right of the table, by name. */
export function sortApps(apps: AppNetwork[]): AppNetwork[] {
  return [...apps].sort((a, b) => a.name.localeCompare(b.name, intlLocale()))
}

/** The sentence beside the table's title. */
export function appsMeta(apps: AppNetwork[], usable: boolean): string {
  const exposed = apps.filter((a) => a.remote.state === 'exposed' || a.remote.state === 'manual').length
  return usable && exposed > 0
    ? t('net.appsMetaExposed', { total: apps.length, exposed })
    : t('net.appsMetaTotal', { total: apps.length })
}

/** The footnote under the table. */
export function appsFootnote(usable: boolean, state: TailnetStateName): string {
  if (usable) return t('net.appsFootUsable')
  const lan = t('net.appsFootLan')
  if (state === 'no_https') return t('net.appsFootNoHttps', { lan })
  if (state === 'denied') return t('net.appsFootDenied', { lan })
  return t('net.appsFootUnconf', { lan })
}

/** The line under the LAN card. */
export const LAN_FOOTNOTE = '每个应用有自己的访问端口（8500–8599），由 Hearth 转发到应用；下面就是手机上要打开的地址。'
export const lanFootnote = (): string => t('net.lanFootnote')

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
    return { tone: 'bad', title: t('net.banner.deniedTitle'), desc: t('net.banner.deniedDesc'), action: 'recheck' }
  }
  if (!lan.reachable) {
    return { tone: 'warn', title: t('net.banner.lanTitle'), desc: t('net.banner.lanDesc', { listen: lan.listen }), action: 'copy-command' }
  }
  if (tailnetUsable(ts)) {
    const self = net.hearth.remote_state
    if (self === 'funnel') {
      const funnel = net.warnings?.find((w) => w.includes('Funnel') || w.includes('Hearth 的远程地址没有写入'))
      return { tone: 'bad', title: t('net.banner.funnelTitle'), desc: funnel ?? t('net.banner.funnelDesc'), action: null }
    }
    // A user-made entry is not Hearth's to rewrite, so nothing urges the
    // user to; the Tailscale card says what is wrong with it.
    if ((self === 'removed' || self === 'broken') && net.hearth.managed) {
      return {
        tone: 'warn',
        title: self === 'removed' ? t('net.banner.removedTitle') : t('net.banner.brokenTitle'),
        desc: self === 'removed' ? t('net.self.removedNote') : t('net.self.brokenTitle'),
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
      return t('appform.kind.link')
    case 'static':
      return t('appform.kind.static')
    case 'builtin':
      return t('appform.kind.builtin')
    default:
      return t('appform.kind.service')
  }
}

/** hearth for the banner's "what is listened on" line, in the sample's wording. */
export function listenText(hearth: HearthNetwork): string {
  return hearth.lan_reachable
    ? t('net.listenReachable', { listen: hearth.listen })
    : t('net.listenLocalOnly', { listen: hearth.listen })
}
