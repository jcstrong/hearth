// V1 half of the mock (M3.1 batch plan §4.5, §4.6): stored shapes, seed data,
// validators and the pure views of the V1 routes. mock.ts owns the db and the
// route table and calls into this file; nothing here imports mock.ts, so the
// two never form an import cycle.
import { getLocale } from '../i18n'
import { BUILTIN_APPS, HOSTSTAT_CHECK } from './mock-builtin'
import { libIconUrl } from './favicon'
import { MOCK_HOSTNAME, MOCK_LAN_IP, networkScenario } from './mock-network'
import { pushConfigured } from './mock-push-routes'
import type {
  AgentConnectInfo,
  BarkDevice,
  Candidate,
  DiagnosticCheck,
  Diagnostics,
  DND,
  DndWindow,
  HomeApp,
  Mode,
  IconLibEntry,
  IconMeta,
  Integration,
  NotificationItem,
  PreviewOrientation,
  RecentNotifications,
  Settings,
  Size,
  TokenSet,
  WidgetDecl,
  WidgetLintRecord,
  WidgetReport,
} from './types'

export const HOSTNAME = 'home-server'
export const REMOTE_HOST = 'tailnet-name.ts.net'
/** muted_until timestamp representing 「直到取消」 (9999-12-31). */
export const MUTED_FOREVER = 253402300799000

// ------------------------------------------------------------ stored shapes

/** How the mock keeps a preview orientation, as the server does: auto is kept as an empty string, and sent as auto. */
export type StoredOrientation = PreviewOrientation | ''

/** An app as the mock stores it: the HomeApp fields plus what only AppContext shows. */
export interface MockApp extends Omit<HomeApp, 'preview_orientation'> {
  preview_orientation?: StoredOrientation
  workdir?: string
  owner: string
  integrations: Integration[]
  /** Milliseconds. */
  created_at: number
  /** First 4 characters of the notify key; absent when the app has none. */
  notify_hint?: string
  health_checked_at?: number
  static_version?: number
  /** Left out of the tailnet on purpose: published that way, or taken off it since. */
  no_expose?: boolean
  managed_expose?: boolean
  widget_reports?: WidgetReport[]
  widget_lints?: Record<string, WidgetLintRecord>
  page_installed_at?: Record<string, number>
}

export interface StoredNotification extends NotificationItem {
  /** The Bark error of a failed delivery. */
  error?: string
  /** Which way and to which device the failed delivery went, as the server says with it. */
  failed_via?: { outlet: string; device: string }
  /** True while quiet hours lowered it and the summary has not gone out for it. */
  awaiting_summary?: boolean
  /** The devices and subscriptions it was delivered to, by name; absent when it was not. */
  via?: string[]
}

export interface V1Data {
  candidates: Candidate[]
  /** How many scans ran; the first one finds Calibre-Web. */
  scans: number
  notifications: StoredNotification[]
  seen_id: number
  devices: { name: string; server: string; key_hint: string; sent_7d?: number; last_at?: number }[]
  dnd: DND
  /** The quiet hours as a list; db.dnd keeps the first window and the switch. */
  dnd_windows?: DndWindow[]
  /** False while /api/notify/dnd is to answer with the single shape of an older server (__hearthMock.dndShape). */
  dnd_multi?: boolean
  settings: { display_name: string; favicon: string; locale?: string; version: number }
  diag: 'ok' | 'warn' | 'bad'
  /** Ids of deleted apps: a new id must not reuse them. */
  deleted_ids: string[]
  /** The apps under「添加应用 › 已删除」, the most recent first; absent in a db saved before the trash existed. */
  deleted_apps?: { app: MockApp; deleted_at: number }[]
}

// ------------------------------------------------------------- app seeds

/** V1 fields of the seeded apps (batch plan §4.5 item 2); the rest default to service / mcp / []. */
export const APP_V1: Record<string, Partial<MockApp>> = {
  jellyfin: {
    widgets: [{ name: 'library', sizes: ['m', 'l', 'xl'], refresh: 0 }],
    // Where a discovered app came from (container, image, process) and the icon library knows it.
    container: 'jellyfin',
    image: 'jellyfin/jellyfin:latest',
    process: 'docker-proxy',
    icon_slug: 'jellyfin',
  },
  qbittorrent: { widgets: [{ name: 'speed', sizes: ['s', 'm'], refresh: 60 }] },
  'home-assistant': { widgets: [{ name: 'rooms', sizes: ['l'], refresh: 0 }] },
  jjz: {
    widgets: [{ name: 'status', sizes: ['s', 'm'], refresh: 600 }],
    integrations: [{ name: '高德地图 API', url: 'https://restapi.amap.com/v3', note: '查路线；key 在应用自己的 .env' }],
  },
  immich: {
    kind: 'link',
    source: 'discovered',
    url: `https://immich.${REMOTE_HOST}/`,
    container: 'immich_server',
    image: 'ghcr.io/immich-app/immich-server:release',
    process: 'docker-proxy',
    icon_slug: 'immich',
  },
  github: { kind: 'link', source: 'manual', url: 'https://github.com/' },
  tailscale: { kind: 'link', source: 'manual', url: 'https://login.tailscale.com/admin' },
  daily: {
    kind: 'static',
    source: 'cli',
    widgets: [{ name: 'today', sizes: ['m', 'l'], refresh: 0 }],
    static_version: 3,
    local_url: 'http://127.0.0.1:17800/',
    remote_url: `https://daily.${REMOTE_HOST}/`,
  },
  // The two official apps, as the server registers them when it starts: their own size pages ship with Hearth (BUILTIN_APPS in mock-builtin.ts).
  system: {
    kind: 'builtin',
    source: 'builtin',
    description: BUILTIN_APPS.system.description,
    widgets: BUILTIN_APPS.system.widgets.map((w) => ({ ...w })),
    local_url: undefined,
    remote_url: undefined,
    workdir: undefined,
    owner: 'hearth',
  },
  containers: {
    kind: 'builtin',
    source: 'builtin',
    description: BUILTIN_APPS.containers.description,
    widgets: BUILTIN_APPS.containers.widgets.map((w) => ({ ...w })),
    local_url: undefined,
    remote_url: undefined,
    workdir: undefined,
    owner: 'hearth',
  },
  // The three kinds of widget, each on an app of its own. A crop is drawn on
  // a page 390 wide and 860 tall, at the proportion of its card on a board of
  // 100px cells.
  navidrome: {
    local_url: 'http://127.0.0.1:4533',
    widgets: [
      {
        name: 'region-m',
        source: 'embed',
        sizes: ['m'],
        refresh: 21600,
        embed: {
          url: 'http://127.0.0.1:4533/now-playing',
          crop: { ref_width: 390, ref_height: 860, x: 16, y: 96, w: 358, h: 160 },
          crops: { m: { ref_width: 390, ref_height: 860, x: 16, y: 96, w: 358, h: 160 } },
        },
      },
    ],
    preview_url: 'http://127.0.0.1:4533/now-playing',
    preview_orientation: 'landscape',
  },
  // A page region without a crop yet.
  'uptime-kuma': { widgets: [{ name: 'status-public', source: 'embed', sizes: ['s'], refresh: 300, embed: { url: 'http://127.0.0.1:3001/status/public' } }] },
  // One declaration for two sizes, each with a crop of its own proportion.
  alist: {
    widgets: [
      {
        name: 'region-wide',
        source: 'embed',
        sizes: ['m', 'l'],
        refresh: 21600,
        embed: {
          url: 'http://127.0.0.1:5244/',
          crops: {
            m: { ref_width: 390, ref_height: 860, x: 0, y: 60, w: 390, h: 174.3 },
            l: { ref_width: 390, ref_height: 860, x: 12, y: 40, w: 366, h: 352.5 },
          },
        },
      },
    ],
  },
  syncthing: {
    widgets: [{ name: 'sync-state', source: 'template', sizes: ['s'], refresh: 300, template: { kind: 'metric', data_url: 'http://127.0.0.1:8384/rest/system/connections' } }],
  },
  proxmox: { widgets: [{ name: 'overview', source: 'page', sizes: ['m'], refresh: 0, page: { hosting: 'hearth', version: 1 } }] },
  // The states of a page region on the board, each on an app of its own.
  // A service of this machine with no tailnet address: its page is HTTP, so
  // inside an HTTPS page it is mixed content (shown once __hearthMock.https(true) says so).
  radio: {
    local_url: 'http://127.0.0.1:8000',
    widgets: [
      {
        name: 'now-playing',
        source: 'embed',
        sizes: ['m'],
        refresh: 21600,
        embed: {
          url: 'http://127.0.0.1:8000/nowplaying',
          crops: { m: { ref_width: 390, ref_height: 860, x: 16, y: 96, w: 358, h: 160 } },
        },
      },
    ],
  },
  // A page that refuses to be framed — its path says so to the mock's look at it.
  homedash: {
    kind: 'link',
    source: 'manual',
    url: 'http://192.168.1.10:3000/',
    widgets: [
      {
        name: 'main',
        source: 'embed',
        sizes: ['l'],
        refresh: 21600,
        embed: {
          url: 'http://192.168.1.10:3000/deny/main',
          crops: { l: { ref_width: 390, ref_height: 860, x: 16, y: 120, w: 358, h: 345 } },
        },
      },
    ],
  },
  // A service that does not answer: the page never arrives, and the card says so once its wait runs out.
  cameras: {
    kind: 'link',
    source: 'manual',
    url: 'http://192.168.1.10:8081/',
    widgets: [
      {
        name: 'front-door',
        source: 'embed',
        sizes: ['s'],
        refresh: 21600,
        embed: {
          url: 'http://192.168.1.10:8081/offline/front-door',
          crops: { s: { ref_width: 390, ref_height: 860, x: 16, y: 230, w: 358, h: 331 } },
        },
      },
    ],
  },
  // A region for the preview alone: the block keeps the enlarged logo, the preview shows the page.
  wiki: {
    kind: 'link',
    source: 'manual',
    url: 'http://192.168.1.10:8090/',
    preview_url: 'http://192.168.1.10:8090/mobile/',
    widgets: [
      {
        name: 'toc',
        source: 'embed',
        sizes: ['s'],
        refresh: 21600,
        embed: {
          url: 'http://192.168.1.10:8090/',
          preview_only: true,
          crops: { s: { ref_width: 390, ref_height: 860, x: 16, y: 230, w: 358, h: 331 } },
        },
      },
    ],
  },
}

/** Built-in apps start hidden in every layout, so they only show under 「添加应用 › 官方」. */
export const BUILTIN_IDS = ['system', 'containers']

const KEY_CHARS = 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789'

/** A random notify key (32 characters). */
export function newNotifyKey(): string {
  const b = new Uint8Array(32)
  crypto.getRandomValues(b)
  return Array.from(b, (v) => KEY_CHARS[v % KEY_CHARS.length]).join('')
}

/** Fills in the V1 fields of a seeded app. */
export function withV1(base: Omit<MockApp, 'kind' | 'source' | 'widgets' | 'integrations' | 'created_at'>, index: number, now: number): MockApp {
  const v1 = APP_V1[base.id] ?? {}
  const app: MockApp = {
    ...base,
    workdir: `/home/user/apps/${base.id}`,
    kind: 'service',
    source: 'mcp',
    created_at: now - (index + 1) * 86_400_000,
    ...v1,
    widgets: structuredClone(v1.widgets ?? []),
    integrations: structuredClone(v1.integrations ?? []),
  }
  if (app.kind === 'service' || app.kind === 'static') app.notify_hint = newNotifyKey().slice(0, 4)
  // Where a link lives on this machine is either the candidate's address (an
  // adopted link) or recognised from its url (`app add`); the seed's
  // loopback placeholder is neither, so a link starts without one.
  if (app.kind === 'link' && v1.local_url === undefined) app.local_url = undefined
  if (app.health === 'down') app.health_checked_at = now - 60_000
  return app
}

// ----------------------------------------------------------- other seeds

type IconFor = (name: string, slug?: string) => IconMeta

function candidate(c: Omit<Candidate, 'icon' | 'first_seen' | 'last_seen'>, icon: IconMeta, now: number): Candidate {
  return { ...c, icon, first_seen: now - 3 * 86_400_000, last_seen: now - 600_000 }
}

/** Discovery candidates (batch plan §4.5 item 3). */
export function seedCandidates(now: number, icon: IconFor): Candidate[] {
  const host = `${HOSTNAME}.${REMOTE_HOST}`
  return [
    candidate(
      {
        id: 'port:18789',
        source: 'port',
        port: 18789,
        bind: 'loopback',
        name: 'OpenClaw Gateway',
        title: 'OpenClaw Gateway',
        process: 'node',
        local_url: 'http://127.0.0.1:18789/',
        remote_url: `https://${host}:18789/`,
        url: `https://${host}:18789/`,
      },
      icon('OpenClaw Gateway'),
      now,
    ),
    candidate(
      { id: 'port:5199', source: 'port', port: 5199, bind: 'loopback', name: 'Demo', title: 'Demo', process: 'python3', local_url: 'http://127.0.0.1:5199/' },
      icon('Demo'),
      now,
    ),
    candidate(
      {
        id: 'docker:plex:32400',
        source: 'docker',
        port: 32400,
        bind: 'all',
        name: 'Plex',
        title: 'Plex',
        alt_ports: [32469],
        container: 'plex',
        image: 'plexinc/pms-docker:latest',
        local_url: 'http://127.0.0.1:32400/',
        url: `http://${host}:32400/`,
      },
      icon('Plex', 'plex'),
      now,
    ),
    candidate(
      {
        id: 'docker:paperless:8000',
        source: 'docker',
        port: 8000,
        bind: 'all',
        name: 'Paperless-ngx',
        title: 'Paperless-ngx',
        container: 'paperless',
        image: 'ghcr.io/paperless-ngx/paperless-ngx:latest',
        local_url: 'http://127.0.0.1:8000/',
        url: `http://${host}:8000/`,
      },
      icon('Paperless-ngx', 'paperless-ngx'),
      now,
    ),
    candidate(
      {
        id: 'docker:jellyfin:8096',
        source: 'docker',
        port: 8096,
        alt_ports: [8920],
        bind: 'all',
        name: 'Jellyfin',
        title: 'Jellyfin',
        container: 'jellyfin',
        image: 'jellyfin/jellyfin:latest',
        local_url: 'http://127.0.0.1:8096/',
        url: `http://${host}:8096/`,
        app_id: 'jellyfin',
      },
      icon('Jellyfin', 'jellyfin'),
      now,
    ),
  ]
}

/** What the first scan finds in addition. */
export function scanExtra(now: number, icon: IconFor): Candidate {
  const c = candidate(
    {
      id: 'docker:calibre-web:8083',
      source: 'docker',
      port: 8083,
      bind: 'all',
      name: 'Calibre-Web',
      title: 'Calibre-Web',
      container: 'calibre-web',
      image: 'lscr.io/linuxserver/calibre-web:latest',
      local_url: 'http://127.0.0.1:8083/',
      url: `http://${HOSTNAME}.${REMOTE_HOST}:8083/`,
    },
    icon('Calibre-Web', 'calibre-web'),
    now,
  )
  return { ...c, first_seen: now, last_seen: now }
}

/**
 * Six notifications on jjz, qbittorrent, jellyfin and uptime-kuma (batch plan
 * §4.5 item 4): one muted, one lowered by DND, the newest failed. seen_id is
 * the third one's id, so three are unread.
 */
export function seedNotifications(now: number, appName: (id: string) => string, appUrl: (id: string) => string | undefined): { items: StoredNotification[]; seen_id: number } {
  const n = (
    id: number,
    appId: string,
    title: string,
    body: string,
    minutesAgo: number,
    extra: Partial<StoredNotification> = {},
  ): StoredNotification => ({
    id,
    app_id: appId,
    app_name: appName(appId),
    title,
    body,
    url: appUrl(appId),
    level: 'active',
    requested_level: 'active',
    dnd_applied: false,
    muted: false,
    delivery: 'delivered',
    created_at: now - minutesAgo * 60_000,
    ...extra,
  })
  const items = [
    n(37, 'qbittorrent', '下载完成', 'ubuntu-24.04.iso 已下载完成', 26 * 60),
    n(38, 'uptime-kuma', 'Nextcloud 无法访问', '连续 3 次检查失败', 20 * 60, { level: 'timeSensitive', requested_level: 'timeSensitive' }),
    n(39, 'jellyfin', '媒体库扫描完成', '新增 4 部电影', 9 * 60, { muted: true, delivery: 'muted', level: 'passive', requested_level: 'passive' }),
    n(40, 'jjz', '进京证 3 天后到期', '记得续办', 6 * 60, { requested_level: 'timeSensitive', dnd_applied: true }),
    n(41, 'qbittorrent', '磁盘空间不足', '下载目录剩余 8%', 2 * 60),
    n(42, 'jjz', '进京证续办提醒', '今天可以续办下一期', 12, { delivery: 'failed', error: 'bark: HTTP 500' }),
  ]
  // The failed one of the seed did not reach the Bark device, and the delivered ones reached it.
  items[5].failed_via = { outlet: 'bark', device: 'iphone' }
  for (const n of items) if (n.delivery === 'delivered') n.via = ['iphone']
  return { items, seen_id: 39 }
}

/** How far back the per-device and per-app counts of the notification page go. */
export const NOTIFY_STATS_WINDOW = 7 * 86_400_000

export function freshV1(now: number, icon: IconFor, appName: (id: string) => string, appUrl: (id: string) => string | undefined, seed: boolean): V1Data {
  resetAccessPorts()
  const notes = seed ? seedNotifications(now, appName, appUrl) : { items: [], seen_id: 0 }
  return {
    candidates: seed ? seedCandidates(now, icon) : [],
    scans: 0,
    notifications: notes.items,
    seen_id: notes.seen_id,
    devices: [{ name: 'iphone', server: 'https://api.day.app', key_hint: 'AbCd' }],
    dnd: { enabled: true, start: '00:30', end: '07:30' },
    // As the server does: one window, answered as a list of one.
    dnd_windows: [{ start: '00:30', end: '07:30' }],
    dnd_multi: true,
    settings: { display_name: '', favicon: '', locale: 'auto', version: 0 },
    diag: 'warn',
    deleted_ids: [],
  }
}

// ------------------------------------------------------------ validators

const chars = (s: string): number => [...s].length

/** Name of an app or a link: 1–40 characters after trimming. */
export function validAppName(name: unknown): name is string {
  return typeof name === 'string' && chars(name.trim()) >= 1 && chars(name.trim()) <= 40
}

/** An absolute http(s) URL without user info, at most 2048 characters. */
export function validLinkUrl(url: unknown): url is string {
  if (typeof url !== 'string' || url.length > 2048) return false
  let u: URL
  try {
    u = new URL(url)
  } catch {
    return false
  }
  return (u.protocol === 'http:' || u.protocol === 'https:') && u.username === '' && u.password === '' && u.hostname !== ''
}

/** Why a list of integrations is not acceptable, or null. */
export function integrationsError(list: unknown): string | null {
  if (!Array.isArray(list)) return 'integrations must be a list'
  if (list.length > 10) return 'at most 10 integrations'
  const headerRe = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/
  const queryRe = /^[A-Za-z0-9_.\-~]+$/
  for (const it of list as Partial<Integration>[]) {
    if (!it || typeof it !== 'object') return 'an integration is an object'
    if (!validAppName(it.name)) return 'integration name must be 1–40 characters'
    const kindRaw = typeof it.kind === 'string' ? it.kind.trim().toLowerCase() : ''
    const kind = kindRaw === '' || kindRaw === 'api' ? 'api' : kindRaw
    if (kind !== 'api' && kind !== 'cli' && kind !== 'local') {
      return `integration "${it.name}" has unknown kind "${String(it.kind)}"`
    }
    if (it.note !== undefined && (typeof it.note !== 'string' || chars(it.note) > 200)) return 'integration note must be at most 200 characters'
    if (kind === 'cli' || kind === 'local') {
      if (it.url !== undefined && it.url !== '') return `integration "${it.name}" (${kind}) cannot set url`
      const ak = it.auth_kind ?? 'none'
      if ((ak !== 'none' && ak !== '') || (it.auth_name && it.auth_name.trim() !== '') || (it.key && it.key.trim() !== '') || it.clear_key) {
        return `integration "${it.name}" (${kind}) cannot carry API auth or secrets`
      }
      if (it.target !== undefined && (typeof it.target !== 'string' || chars(it.target.trim()) > 500 || /[\r\n\0]/.test(it.target))) {
        return `integration "${it.name}" has an invalid target`
      }
      continue
    }
    if (it.target !== undefined && it.target.trim() !== '') return `integration "${it.name}" (api) cannot set target`
    if (it.url !== undefined && it.url !== '') {
      if (!validLinkUrl(it.url) || it.url.includes('?')) return `integration url ${String(it.url)} is not allowed`
    }
    const authKind = it.auth_kind ?? 'none'
    if (authKind !== 'none' && authKind !== '' && authKind !== 'bearer' && authKind !== 'header' && authKind !== 'query') {
      return `integration "${it.name}" has unknown auth_kind "${String(authKind)}"`
    }
    if (authKind === 'header' && (typeof it.auth_name !== 'string' || !headerRe.test(it.auth_name.trim()))) {
      return `integration "${it.name}" needs a valid auth_name for auth_kind header`
    }
    if (authKind === 'query' && (typeof it.auth_name !== 'string' || !queryRe.test(it.auth_name.trim()))) {
      return `integration "${it.name}" needs a valid auth_name for auth_kind query`
    }
  }
  return null
}

/** Why a list of widget declarations is not acceptable, or null. */
export function widgetsError(list: unknown): { code: 'invalid_widget' | 'widget_size_taken'; message: string; hint: string } | null {
  const bad = (message: string) => ({ code: 'invalid_widget' as const, message, hint: 'name like "today", sizes from s,m,l,xl, refresh 0 or 60–86400' })
  if (!Array.isArray(list)) return bad('widgets must be a list')
  if (list.length > 8) return bad('at most 8 widgets')
  const owner = new Map<string, string>()
  const names = new Set<string>()
  for (const w of list as Partial<WidgetDecl>[]) {
    if (!w || typeof w.name !== 'string' || !/^[a-z0-9][a-z0-9-]{0,31}$/.test(w.name)) return bad(`bad widget name ${String(w?.name)}`)
    if (names.has(w.name)) return bad(`widget ${w.name} is declared twice`)
    names.add(w.name)
    const isHearthPage = (w.source ?? 'page') === 'page' && w.page?.hosting === 'hearth'
    if (!Array.isArray(w.sizes) || (w.sizes.length === 0 && !isHearthPage)) return bad(`widget ${w.name} needs sizes`)
    if (new Set(w.sizes).size !== w.sizes.length) return bad(`widget ${w.name} repeats a size`)
    for (const s of w.sizes) {
      if (!['s', 'm', 'l', 'xl'].includes(s)) return bad(`unknown size ${String(s)}`)
      const taken = owner.get(s)
      if (taken) return { code: 'widget_size_taken', message: `size ${s} is declared twice`, hint: `size ${s} is already declared by "${taken}"` }
      owner.set(s, w.name)
    }
    const r = w.refresh
    if (typeof r !== 'number' || !Number.isInteger(r) || (r !== 0 && (r < 60 || r > 86400))) return bad(`widget ${w.name} has a bad refresh`)
  }
  return null
}

/** True when a lib:<slug> icon reference names a known slug; other references are not checked by the mock. */
export function iconRefKnown(ref: string, slugs: readonly string[]): boolean {
  return !ref.startsWith('lib:') || slugs.includes(ref.slice(4))
}

/** The mock's rule for the 「暴露到 tailnet」 / 「改用 https」 button, as the server's: a published app, or a link with an address on this machine, that has no HTTPS tailnet address (an HTTP directTailnet address can be upgraded). One whose entry was removed by hand has none either, and gets it back on request. */
export function canExpose(app: Pick<HomeApp, 'id' | 'kind' | 'local_url' | 'remote_url'>): boolean {
  // Not written because the port allows Funnel, and not to be written on request either.
  if (networkScenario().funnel.includes(app.id)) return false
  if (app.remote_url && !app.remote_url.trim().toLowerCase().startsWith('http://')) return false
  if (app.kind === 'service' || app.kind === 'static') return true
  return app.kind === 'link' && !!app.local_url
}

/** Derive a unique app id by slugifying or using link-xxxxxx; clashes (deleted ids included) get -2, -3, … */
export function newAppId(name: string, taken: (id: string) => boolean, fallback: () => string): string {
  const slug = name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
  const base = slug || fallback()
  if (!taken(base)) return base
  for (let i = 2; ; i++) if (!taken(`${base}-${i}`)) return `${base}-${i}`
}

export function randomLinkId(): string {
  const b = new Uint8Array(6)
  crypto.getRandomValues(b)
  return 'link-' + Array.from(b, (v) => 'abcdefghijklmnopqrstuvwxyz0123456789'[v % 36]).join('')
}

// -------------------------------------------------------------- views

/** Unread count overall, or of one app: notifications newer than seen_id. */
export function unreadCount(d: Pick<V1Data, 'notifications' | 'seen_id'>, appId?: string): number {
  return d.notifications.filter((n) => n.id > d.seen_id && (appId === undefined || n.app_id === appId)).length
}

/** GET /api/notifications/recent view. */
export function recentView(d: V1Data, limit: number): RecentNotifications {
  const sorted = [...d.notifications].sort((a, b) => b.id - a.id)
  const items: NotificationItem[] = sorted.slice(0, limit).map((n) => {
    const { error: _e, failed_via: _v, awaiting_summary: _s, via: _t, ...item } = n
    void _e
    void _v
    void _s
    void _t
    return item
  })
  const lastDelivery = sorted.find((n) => n.delivery === 'delivered' || n.delivery === 'failed')
  return {
    items,
    unread: unreadCount(d),
    seen_id: d.seen_id,
    outlet: {
      configured: d.devices.length > 0 || pushConfigured(),
      last_failure:
        lastDelivery?.delivery === 'failed'
          ? { at: lastDelivery.created_at, error: lastDelivery.error ?? 'bark: delivery failed', ...lastDelivery.failed_via }
          : undefined,
    },
  }
}

/** The Bark devices with how much each was sent in the last seven days and when it took its last one; test pushes do not count. */
export function devicesWithStats(d: Pick<V1Data, 'devices' | 'notifications'>, now: number): BarkDevice[] {
  return d.devices.map((device) => {
    const mine = d.notifications.filter((n) => n.via?.includes(device.name))
    const recent = mine.filter((n) => n.created_at >= now - NOTIFY_STATS_WINDOW)
    const out: BarkDevice = { ...device, sent_7d: recent.length }
    if (mine.length > 0) out.last_at = Math.max(...mine.map((n) => n.created_at))
    return out
  })
}

/** What an app's row in the notification page says about its notifications of the last seven days. */
export interface AppNotifyStats {
  notify_7d?: number
  notify_last_at?: number
}

/** notify_7d and notify_last_at of one app, as the server sends them: neither while it has no notification. */
export function notifyStats(d: Pick<V1Data, 'notifications'>, appId: string, now: number): AppNotifyStats {
  const mine = d.notifications.filter((n) => n.app_id === appId)
  if (mine.length === 0) return {}
  const last = Math.max(...mine.map((n) => n.created_at))
  return { notify_7d: mine.filter((n) => n.created_at >= now - NOTIFY_STATS_WINDOW).length, notify_last_at: last }
}

/** How many notifications quiet hours lowered that the summary has not gone out for yet. */
export function silencedCount(d: Pick<V1Data, 'notifications'>): number {
  return d.notifications.filter((n) => n.dnd_applied && n.awaiting_summary).length
}

export function settingsView(d: V1Data, faviconHref: string): Settings {
  return {
    display_name: d.settings.display_name,
    favicon: d.settings.favicon,
    favicon_href: faviconHref,
    hostname: HOSTNAME,
    locale: d.settings.locale || 'auto',
    version: d.settings.version,
  }
}

/** The Tailscale row of the diagnostics, second under the outlets, as the server takes it from a look at tailscaled: never more than off, so it never moves the summary. It follows the network scenario, as on the server it follows the network page. */
function tailnetCheck(): DiagnosticCheck {
  const en = getLocale() === 'en'
  const off: DiagnosticCheck = {
    id: 'tailscale',
    title: 'Tailscale',
    status: 'off',
    detail: en ? 'Tailscale is recommended for remote access and previews' : '远程访问、预览 等功能可能需要Tailscale推荐安装',
    action: { kind: 'settings', page: 'network', label: en ? 'Configure' : '去配置' },
  }
  switch (networkScenario().ts) {
    case 'connected':
      return { id: 'tailscale', title: 'Tailscale', status: 'ok', detail: '已连接，Hearth 可以修改 serve 配置' }
    case 'denied':
      return {
        ...off,
        detail: '已连接，但 Hearth 没有 Tailscale 权限：不能暴露应用，也不能改用 https',
        fix_hint: '在 设置 › 网络与远程访问 把运行 Hearth 的用户设为 operator',
      }
    case 'no_https':
      return { ...off, detail: '已连接，但没有开启 HTTPS 证书' }
    default:
      return off
  }
}

/** The diagnostic checks, matching diagnostics.json; `level` switches the summary. Tailscale is the second and never more than off: a machine without it, or without the permission to change its serve config, is not broken. The two about the systemd service exist only on the server. */
export function diagnosticsView(level: V1Data['diag'], now: number): Diagnostics {
  const en = getLocale() === 'en'
  const checks: DiagnosticCheck[] = [
    { id: 'bark', title: en ? 'Notification Outlet' : '通知出口', status: 'ok', detail: en ? '1 push subscription, 1 Bark device' : '1 个推送订阅、1 台 Bark 设备' },
    tailnetCheck(),
    { id: 'docker', title: 'Docker', status: 'ok', detail: en ? '12 running containers' : '12 个运行中的容器' },
    { id: 'ports', title: en ? 'Port Scan' : '端口扫描', status: 'ok', detail: en ? 'Last scan 2026-11-16 09:30, 6 candidates' : '上次扫描 2026-11-16 09:30，6 个候选' },
    { id: 'static', title: en ? 'Static Hosting' : '静态页面托管', status: 'ok', detail: en ? '1 static page' : '1 个静态页面' },
    { id: 'apps', title: en ? 'App Health' : '应用健康', status: 'ok', detail: en ? '8 apps' : '8 个应用' },
    { id: 'widgets', title: en ? 'Widgets & Previews' : '组件与预览', status: 'ok', detail: en ? '5 widgets healthy' : '5 个组件正常' },
    HOSTSTAT_CHECK,
  ]
  const set = (id: string, c: Partial<DiagnosticCheck>) => {
    const i = checks.findIndex((x) => x.id === id)
    checks[i] = { ...checks[i], ...c }
  }
  if (level === 'warn') {
    set('bark', {
      status: 'warn',
      detail: en ? 'Last delivery failed: bark: HTTP 500' : '最近一次投递失败：bark: HTTP 500',
      fix_hint: en ? 'Send a test notification to this device in Settings › Notifications' : '在 设置 › 通知 给对应设备发送测试',
      action: { kind: 'settings', page: 'notify', label: en ? 'Notification Settings' : '打开通知设置' },
    })
  }
  if (level === 'bad') {
    set('static', {
      status: 'bad',
      detail: en ? '1 unhosted static app: Family Daily' : '1 个没有在托管：家庭日报',
      fix_hint: en ? 'Ensure hearth serve is running to host static pages' : '确认 hearth serve 正在运行，静态页面由它托管',
      action: { kind: 'settings', page: 'apps', label: en ? 'Manage Apps' : '前往应用管理' },
    })
  }
  return {
    checked_at: now,
    summary: level,
    checks,
    runtime: {
      version: 'mock',
      os: 'linux',
      arch: 'amd64',
      listen: '127.0.0.1:7700',
      db_bytes: 196608,
      app_count: 8,
      widget_count: 5,
      push_count: 1,
      bark_count: 1,
    },
  }
}

/** GET /api/iconlib: slug order, substring filter, at most limit. */
export function iconLibView(slugs: readonly string[], q: string, limit: number): IconLibEntry[] {
  const needle = q.trim().toLowerCase()
  return [...new Set(slugs)]
    .sort()
    .filter((s) => s.includes(needle))
    .slice(0, limit)
    .map((slug) => ({ slug, url: libIconUrl(slug) }))
}

/** Slugs the mock's icon library knows besides the fixture icons (batch plan §4.5 item 8). */
export const ICONLIB_EXTRA = ['plex', 'paperless-ngx', 'calibre-web', 'grafana', 'frigate']

// -------------------------------------------------------------- agent prompt

/**
 * The mock's copy of the server's prompt template (internal/service/
 * agent_prompt.go): the mock cannot run Go, so the wording is mirrored here
 * and pinned against the contract fixture in contract.test.ts.
 */
export const MOCK_AGENT_EXE = '/usr/local/bin/hearth'
const AGENT_DOC_LOCAL_PATH = '~/.local/share/hearth/docs/agent.md'
const AGENT_DOC_SITE_URL = 'https://gethearth.pages.dev/docs/agent.md'
const CROCKFORD_ALPHABET = '0123456789ABCDEFGHJKMNPQRSTVWXYZ'

const crcTable = (() => {
  const table = new Uint32Array(256)
  for (let i = 0; i < 256; i++) {
    let c = i
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    }
    table[i] = c >>> 0
  }
  return table
})()

function crc32IEEE(text: string): number {
  const bytes = new TextEncoder().encode(text)
  let crc = 0xffffffff
  for (let i = 0; i < bytes.length; i++) {
    crc = crcTable[(crc ^ bytes[i]) & 0xff] ^ (crc >>> 8)
  }
  return (crc ^ 0xffffffff) >>> 0
}

function crc20Base32(text: string): string {
  const v = crc32IEEE(text) & 0xfffff
  return (
    CROCKFORD_ALPHABET[(v >>> 15) & 31] +
    CROCKFORD_ALPHABET[(v >>> 10) & 31] +
    CROCKFORD_ALPHABET[(v >>> 5) & 31] +
    CROCKFORD_ALPHABET[v & 31]
  )
}

function encodeCrockfordBase32(text: string): string {
  const bytes = new TextEncoder().encode(text)
  let bits = 0
  let value = 0
  let out = ''
  for (let i = 0; i < bytes.length; i++) {
    value = (value << 8) | bytes[i]
    bits += 8
    while (bits >= 5) {
      out += CROCKFORD_ALPHABET[(value >>> (bits - 5)) & 31]
      bits -= 5
    }
  }
  if (bits > 0) {
    out += CROCKFORD_ALPHABET[(value << (5 - bits)) & 31]
  }
  return out
}

export type AgentPromptTask = 'widget' | 'preview' | 'adapt' | 'icon'

export interface AgentIconPromptContext {
  kind?: string
  iconSummary?: string
  description?: string
}

export function encodeMockTicket(task: AgentPromptTask | 'publish', appId: string, size?: string): string {
  const inst = crc20Base32(HOSTNAME)
  let ks: string
  if (task === 'widget') {
    const sz = size === undefined || size === '' || size === 'icon' ? 'm' : size.toLowerCase()
    const sChar = sz === 's' ? 'S' : sz === 'l' ? 'L' : sz === 'xl' ? 'X' : 'M'
    ks = `W${sChar}`
  } else if (task === 'preview') {
    ks = 'P0'
  } else if (task === 'icon') {
    ks = 'I0'
  } else if (task === 'publish') {
    ks = 'N0'
  } else {
    ks = 'A0'
  }
  const payload =
    task === 'publish' ? `HT1-${ks}-${inst}` : `HT1-${ks}-${inst}-${encodeCrockfordBase32(appId)}`
  return `${payload}-${crc20Base32(payload)}`
}

function mockKindLabel(kind?: string): string {
  if (kind === 'service') return '本机服务'
  if (kind === 'static') return '静态站点'
  if (kind === 'builtin') return '官方应用'
  return '链接应用'
}

function truncatePromptDesc(s: string | undefined, maxRunes: number): string {
  const clean = (s ?? '').trim().replace(/\s+/g, ' ')
  if (!clean) return ''
  const chars = Array.from(clean)
  return chars.length <= maxRunes ? clean : `${chars.slice(0, maxRunes).join('')}…`
}

/** The text an entry point copies for one task on one app, as the server writes it. */
export function agentPromptText(
  appId: string,
  name: string,
  task: AgentPromptTask,
  size?: string,
  iconCtx?: AgentIconPromptContext,
): string {
  const en = getLocale() === 'en'
  const sz = size === undefined || size === '' || size === 'icon' ? 'm' : size
  const ticket = encodeMockTicket(task, appId, sz)
  if (en) {
    if (task === 'icon') {
      const kind = iconCtx?.kind ?? 'service'
      const iconSummary = iconCtx?.iconSummary || `Default monogram "${Array.from(name.trim())[0] ?? 'A'}"`
      const desc = truncatePromptDesc(iconCtx?.description, 60)
      const info =
        `App info: app_id=${appId} | kind=${kind} | current_icon=${iconSummary}` + (desc ? ` | desc=${desc}` : '')
      return [
        `[Hearth Task] ${ticket} (Create an app icon for "${name}"). See \`${AGENT_DOC_LOCAL_PATH}\` or ${AGENT_DOC_SITE_URL} if not connected or for specs.`,
        info,
        '',
        'Icon requirements (edit or remove as needed):',
        '- Style preference (minimal geometric / brand emblem / soft flat / line icon):',
        '- Primary color or motif:',
        '- Dark & monochrome variants (provided alongside by default):',
      ].join('\n')
    }
    let header: string
    let template: string[]
    if (task === 'widget') {
      header = `[Hearth Task] ${ticket} (Build a ${sz.toUpperCase()} home widget for "${name}"). See \`${AGENT_DOC_LOCAL_PATH}\` or ${AGENT_DOC_SITE_URL} if not connected or for specs.`
      template = [
        'Requirements (edit or remove as needed):',
        '- The 1 piece of info I want at a glance:',
        '- Style preference or reference (content only by default; specify if keeping layout):',
        '- Data source / refresh interval:',
      ]
    } else if (task === 'preview') {
      header = `[Hearth Task] ${ticket} (Build an interactive preview page for "${name}"). See \`${AGENT_DOC_LOCAL_PATH}\` or ${AGENT_DOC_SITE_URL} if not connected or for specs.`
      template = [
        'Requirements (edit or remove as needed):',
        '- Content and read-only interactions (filter / tabs / external links):',
        '- Style preference & aspect (portrait / landscape):',
      ]
    } else {
      header = `[Hearth Task] ${ticket} (Review or enhance "${name}"). See \`${AGENT_DOC_LOCAL_PATH}\` or ${AGENT_DOC_SITE_URL} if not connected or for specs.`
      template = [
        'Requirements (edit or remove as needed):',
        '- Widget / interactive preview / data source / notification needs:',
        '- Most important 1 piece of info (if building a widget):',
        '- Style preference or reference (content only by default; specify if keeping layout):',
      ]
    }
    return [header, '', ...template].join('\n')
  }
  if (task === 'icon') {
    const kind = mockKindLabel(iconCtx?.kind)
    const iconSummary = iconCtx?.iconSummary || `默认首字「${Array.from(name.trim())[0] ?? 'A'}」`
    const desc = truncatePromptDesc(iconCtx?.description, 60)
    const info =
      `应用信息：app_id=${appId} ｜ 类型=${kind} ｜ 当前图标=${iconSummary}` + (desc ? ` ｜ 说明=${desc}` : '')
    return [
      `【Hearth 任务】${ticket}（为「${name}」制作应用图标）。未接入或需查规范见 \`${AGENT_DOC_LOCAL_PATH}\` 或 ${AGENT_DOC_SITE_URL}`,
      info,
      '',
      '图标需求（可按需填写或删去）：',
      '- 风格偏好（极简几何 / 品牌徽标 / 扁平微质感 / 线条图标）：',
      '- 主色调或元素联想：',
      '- 暗色与单色适配（默认同步提供暗色/单色变体）：',
    ].join('\n')
  }
  let header: string
  let template: string[]
  if (task === 'widget') {
    header = `【Hearth 任务】${ticket}（为「${name}」制作 ${sz.toUpperCase()} 尺寸主屏组件）。未接入或需查规范见 \`${AGENT_DOC_LOCAL_PATH}\` 或 ${AGENT_DOC_SITE_URL}`
    template = [
      '我的需求（可按需填写或删去）：',
      '- 最想一眼看到的 1 条信息：',
      '- 风格偏好或参照（默认只参考信息，如需沿用版式请注明）：',
      '- 数据来源 / 刷新频率：',
    ]
  } else if (task === 'preview') {
    header = `【Hearth 任务】${ticket}（为「${name}」制作交互预览页）。未接入或需查规范见 \`${AGENT_DOC_LOCAL_PATH}\` 或 ${AGENT_DOC_SITE_URL}`
    template = [
      '我的需求（可按需填写或删去）：',
      '- 展示内容与只读交互（筛选 / 切换 / 外链）：',
      '- 风格偏好与画幅（竖向 / 横向）：',
    ]
  } else {
    header = `【Hearth 任务】${ticket}（评估或完善「${name}」）。未接入或需查规范见 \`${AGENT_DOC_LOCAL_PATH}\` 或 ${AGENT_DOC_SITE_URL}`
    template = [
      '我的需求（可按需填写或删去）：',
      '- 组件 / 交互预览 / 数据来源 / 通知 的要求：',
      '- 最重要的 1 条信息（做组件时填写）：',
      '- 风格偏好或参照（默认只参考信息，如需沿用版式请注明）：',
    ]
  }
  return [header, '', ...template].join('\n')
}

/** The mock's copy of GET /api/agent/connect (internal/service/agent_connect.go). */
export function agentConnectView(displayName?: string): AgentConnectInfo {
  const en = getLocale() === 'en'
  const host = HOSTNAME
  const name = displayName || host
  const exe = MOCK_AGENT_EXE
  const lanUrl = `http://${MOCK_LAN_IP}:7700/`
  const remoteUrl = `https://${HOSTNAME}.${REMOTE_HOST}/`
  const mcpLocal = `${exe} mcp`
  const mcpSSH = `ssh hearth ${exe} mcp`
  const skillCmd = `${exe} skill`
  const publishTicket = encodeMockTicket('publish', '')

  return {
    hostname: host,
    display_name: name,
    exe,
    lan_url: lanUrl,
    remote_url: remoteUrl,
    mcp_command_local: mcpLocal,
    mcp_command_ssh: mcpSSH,
    skill_command: skillCmd,
    connect_prompt: en
      ? [
          `[Hearth Connect] Connect to my Hearth (${name} / ${host})`,
          `- Host URL: ${lanUrl} | Remote: ${remoteUrl}`,
          `- Binary path: ${exe}`,
          `- Guide: local \`${AGENT_DOC_LOCAL_PATH}\` or ${AGENT_DOC_SITE_URL}`,
          '',
          'Follow the guide above to set up passwordless SSH (never ask for passwords), attach Hearth MCP, and persist the Skill, then call `app_list` to confirm ready.',
        ].join('\n')
      : [
          `【Hearth 接入】连接我的 Hearth（${name} / ${host}）`,
          `- 宿主机地址：${lanUrl} ｜ 远程：${remoteUrl}`,
          `- 二进制路径：${exe}`,
          `- 接入规范：本地 \`${AGENT_DOC_LOCAL_PATH}\` 或 ${AGENT_DOC_SITE_URL}`,
          '',
          '请按上述文档完成免密连接（跨机走 SSH 免密自愈，严禁索要密码）、挂载 Hearth MCP 并持久化 Skill，完成后调用 `app_list` 向我确认就绪。',
        ].join('\n'),
    publish_prompt: en
      ? [
          `[Hearth Task] ${publishTicket} (Create and publish a web app). See \`${AGENT_DOC_LOCAL_PATH}\` or ${AGENT_DOC_SITE_URL} if not connected or for specs.`,
          `Host: ${name} (${host}) | URL: ${lanUrl} | Remote: ${remoteUrl}`,
          '',
          'App I want to build (edit or remove as needed):',
          '- Name & purpose:',
          '- Core features:',
          '- UI style & home widget (style, S/M/L/XL card sizes):',
          '- Data source (API / CLI / local file, or leave blank):',
          '- Mobile alerts needed (trigger condition, or leave blank):',
        ].join('\n')
      : [
          `【Hearth 任务】${publishTicket}（新建并发布网页应用）。未接入或需查规范见 \`${AGENT_DOC_LOCAL_PATH}\` 或 ${AGENT_DOC_SITE_URL}`,
          `宿主机：${name}（${host}）｜ 地址：${lanUrl} ｜ 远程：${remoteUrl}`,
          '',
          '我想做的应用（可按需填写或删去）：',
          '- 名称与用途：',
          '- 核心功能：',
          '- 界面样式与主屏卡片（风格、是否要 S/M/L/XL 卡片）：',
          '- 数据来源（API / CLI / 本地文件，无则留空）：',
          '- 是否需要手机提醒（触发条件，不需要可留空）：',
        ].join('\n'),
  }
}

// ------------------------------------------------------- region pages

/** Styles of the mock's region pages (batch plan §4.6). */
export const MOCK_KIT_CSS = `*{box-sizing:border-box}html,body{margin:0;height:100%;background:transparent;color:var(--t1);font-family:-apple-system,BlinkMacSystemFont,"PingFang SC",system-ui,sans-serif;font-size:13px;overflow:hidden}
.w{height:100%;display:flex;flex-direction:column;padding:var(--pad)}
.wh{display:flex;align-items:center;gap:7px;font-size:12px;font-weight:500;color:var(--t2);height:18px}
.wh .meta{margin-left:auto;font-weight:400;color:var(--t3);font-size:11px}
.hero{font-size:var(--hero);font-weight:600;letter-spacing:-0.03em;line-height:1;margin-top:10px}
.hero small{font-size:.4em;font-weight:500;color:var(--t2);margin-left:3px}
.capn{font-size:13px;color:var(--t2);margin-top:6px}
.foot{margin-top:auto;font-size:11px;color:var(--t3)}
.bar{height:5px;border-radius:3px;background:var(--track);overflow:hidden;margin:6px 0 5px}
.bar b{display:block;height:100%;border-radius:3px;background:var(--accent)}
.list{margin-top:8px;display:flex;flex-direction:column}
.row{display:flex;align-items:center;gap:9px;height:34px;border-top:1px solid var(--line);font-size:13px}
.row:first-child{border-top:0}
.row .m{margin-left:auto;font-size:11px;color:var(--t3)}`

const esc = (s: string): string => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)

function charSum(s: string): number {
  let n = 0
  for (let i = 0; i < s.length; i++) n += s.charCodeAt(i)
  return n
}

/**
 * A whole HTML document for one region page (batch plan §4.6). Deterministic
 * in (appId, name, size): N = (char codes of appId and name) % 90 + 10.
 */
export function mockWidgetHtml(
  appId: string,
  appName: string,
  name: string,
  size: Exclude<Size, 'icon'>,
  device: 'desktop' | 'phone',
  mode: Mode,
  tokens: TokenSet,
): string {
  const vars = Object.keys(tokens)
    .sort()
    .map((k) => `--${k}:${tokens[k]};`)
    .join('')
  const pad = device === 'phone' ? '--pad:12px;--hero:32px' : '--pad:16px;--hero:40px'
  // Night is a dark look as far as the browser's own controls are concerned.
  const root = `:root{color-scheme:${mode === 'light' ? 'light' : 'dark'};${vars}${pad}}`
  const n = (charSum(appId) + charSum(name)) % 90 + 10
  const hero = `<div class="hero">${n}<small>%</small></div>`
  const head = `<div class="wh">${esc(appName)}<span class="meta">刚刚</span></div>`
  const rows = (count: number) =>
    `<div class="list">${Array.from({ length: count }, (_, i) => `<div class="row">第 ${i + 1} 项<span class="m">${i + 1} 分钟前</span></div>`).join('')}</div>`
  let body: string
  switch (size) {
    case 's':
      body = `${hero}<div class="capn">${esc(name)}</div>`
      break
    case 'm':
      body = `${head}${hero}<div class="capn">${esc(name)}</div><div class="bar"><b style="width:62%"></b></div><div class="foot">mock 数据</div>`
      break
    case 'l':
      body = `${head}${rows(5)}`
      break
    default:
      body = `${head}${hero}${rows(3)}`
  }
  return `<!doctype html><html><head><meta charset="utf-8"><style>${root}\n${MOCK_KIT_CSS}</style></head><body><div class="w">${body}</div></body></html>`
}

// ---- LAN access ports ----

/** The access ports handed out so far, app id → port. They belong to one database. */
const accessPorts = new Map<string, number>()
let accessNext = 8500

/** Forgets the ports handed out: a new database is starting. */
function resetAccessPorts(): void {
  accessPorts.clear()
  accessNext = 8500
}

const THIS_MACHINE = new Set(['127.0.0.1', 'localhost', '[::1]', '::1', MOCK_HOSTNAME, MOCK_LAN_IP])

/** Whether an address names this machine: its loopback, its LAN address or its name, over http. */
function onThisMachine(url: string | undefined): boolean {
  if (!url) return false
  try {
    const u = new URL(url)
    return u.protocol === 'http:' && THIS_MACHINE.has(u.hostname)
  } catch {
    return false
  }
}

/**
 * Gives an app of this machine its access port, the first time it is shown
 * (the server hands it out when the app is created): the lowest port of
 * 8500–8599 nobody holds. A link to an address of this machine records that
 * address as where it lives first, the way `app add` does, so that it is
 * reached through an access port and can be exposed like any other app.
 */
function withAccessPort(a: MockApp): void {
  if (a.kind === 'builtin') return
  if (a.kind === 'link' && !a.local_url) {
    if (!onThisMachine(a.url)) return
    a.local_url = a.url
  }
  const mine = accessPorts.get(a.id)
  if (mine !== undefined && mine === a.lan_port) return // handed out already
  const taken = new Set(accessPorts.values())
  if (a.lan_port && !taken.has(a.lan_port)) {
    accessPorts.set(a.id, a.lan_port) // kept from an earlier page load
    return
  }
  for (let i = 0; i < 100; i++) {
    const port = 8500 + ((accessNext + i - 8500) % 100)
    if (taken.has(port)) continue
    accessPorts.set(a.id, port)
    a.lan_port = port
    accessNext = port === 8599 ? 8500 : port + 1
    return
  }
  delete a.lan_port // the pool is used up
}

/** HomeApp fields only, in a fixed order; everything else of MockApp stays inside the mock. stats is what notifyStats says of the app. */
export function homeAppView(a: MockApp, unread: number, icon: IconMeta, name: string, stats: AppNotifyStats = {}): HomeApp {
  withAccessPort(a)
  const out: HomeApp = {
    id: a.id,
    name,
    description: a.description,
    local_url: a.local_url,
    remote_url: a.remote_url,
    lan_port: a.lan_port,
    icon,
    health: a.health,
    unread,
    ...stats,
    kind: a.kind,
    source: a.source,
    url: a.kind === 'link' ? a.url : undefined,
    widgets: a.widgets,
    muted_until: a.muted_until,
    container: a.container,
    image: a.image,
    process: a.process,
    icon_slug: a.icon_slug,
    // As the server sends them: the orientation always (auto while nothing is stored), the address only while it is set.
    preview_orientation: a.preview_orientation || 'auto',
    ...(a.preview_url ? { preview_url: a.preview_url } : null),
  }
  return out
}
