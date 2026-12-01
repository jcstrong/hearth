// V1 half of the mock (M3.1 batch plan §4.5, §4.6): stored shapes, seed data,
// validators and the pure views of the V1 routes. mock.ts owns the db and the
// route table and calls into this file; nothing here imports mock.ts, so the
// two never form an import cycle.
import { dims } from '../grid/sizes'
import { cropFor } from './crop'
import { BUILTIN_APPS, HOSTSTAT_CHECK } from './mock-builtin'
import { libIconUrl } from './favicon'
import { MOCK_HOSTNAME, MOCK_LAN_IP, networkScenario } from './mock-network'
import { pushConfigured } from './mock-push-routes'
import { previewStateOf } from './widget'
import type {
  AppKind,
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
  LayoutId,
  LayoutItem,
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
export const REMOTE_HOST = 'tail8e2c.ts.net'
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
  settings: { display_name: string; favicon: string; version: number }
  diag: 'ok' | 'warn' | 'bad'
  /** Ids of deleted apps: a new id must not reuse them. */
  deleted_ids: string[]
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
    settings: { display_name: '', favicon: '', version: 0 },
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
    if (it.url !== undefined && it.url !== '') {
      if (!validLinkUrl(it.url) || it.url.includes('?')) return `integration url ${String(it.url)} is not allowed`
    }
    if (it.note !== undefined && (typeof it.note !== 'string' || chars(it.note) > 200)) return 'integration note must be at most 200 characters'
    const kind = it.auth_kind ?? 'none'
    if (kind !== 'none' && kind !== 'bearer' && kind !== 'header' && kind !== 'query') {
      return `integration "${it.name}" has unknown auth_kind "${String(kind)}"`
    }
    if (kind === 'header' && (typeof it.auth_name !== 'string' || !headerRe.test(it.auth_name.trim()))) {
      return `integration "${it.name}" needs a valid auth_name for auth_kind header`
    }
    if (kind === 'query' && (typeof it.auth_name !== 'string' || !queryRe.test(it.auth_name.trim()))) {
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

/** The mock's rule for the 「暴露到 tailnet」 button, as the server's: a published app, or a link with an address on this machine, that has no tailnet address. One whose entry was removed by hand has none either, and gets it back on request. */
export function canExpose(app: Pick<HomeApp, 'id' | 'kind' | 'local_url' | 'remote_url'>): boolean {
  // Not written because the port allows Funnel, and not to be written on request either.
  if (networkScenario().funnel.includes(app.id)) return false
  if (app.remote_url) return false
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
  return { display_name: d.settings.display_name, favicon: d.settings.favicon, favicon_href: faviconHref, hostname: HOSTNAME, version: d.settings.version }
}

/** The diagnostic checks, matching diagnostics.json; `level` switches the summary. Tailscale is not among them: it is on the network page, where not having it is not a problem. The two about the systemd service exist only on the server. */
export function diagnosticsView(level: V1Data['diag'], now: number): Diagnostics {
  const checks: DiagnosticCheck[] = [
    { id: 'bark', title: '通知出口', status: 'ok', detail: '1 个推送订阅、1 台 Bark 设备' },
    { id: 'docker', title: 'Docker', status: 'ok', detail: '12 个运行中的容器' },
    { id: 'ports', title: '端口扫描', status: 'ok', detail: '上次扫描 2026-11-16 09:30，6 个候选' },
    { id: 'static', title: '静态页面托管', status: 'ok', detail: '1 个静态页面' },
    { id: 'apps', title: '应用健康', status: 'ok', detail: '8 个应用' },
    { id: 'widgets', title: '组件与预览', status: 'ok', detail: '5 个组件正常' },
    HOSTSTAT_CHECK,
  ]
  const set = (id: string, c: Partial<DiagnosticCheck>) => {
    const i = checks.findIndex((x) => x.id === id)
    checks[i] = { ...checks[i], ...c }
  }
  if (level === 'warn') {
    set('bark', {
      status: 'warn',
      detail: '最近一次投递失败：bark: HTTP 500',
      fix_hint: '在 设置 › 通知 给对应设备发送测试',
      action: { kind: 'settings', page: 'notify', label: '打开通知设置' },
    })
  }
  if (level === 'bad') {
    set('static', {
      status: 'bad',
      detail: '1 个没有在托管：家庭日报',
      fix_hint: '确认 hearth serve 正在运行，静态页面由它托管',
      action: { kind: 'settings', page: 'apps', label: '前往应用管理' },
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

// -------------------------------------------------------------- prompt

const KIND_NAME: Record<AppKind, string> = { service: '本机服务', link: '链接', static: '静态页面', builtin: '官方' }
const HEALTH_NAME = { up: '运行中', down: '已停止', unknown: '未知' } as const
const LAYOUT_NAME: Record<LayoutId, string> = {
  'desktop-horizontal': '桌面横向',
  'desktop-vertical': '桌面纵向',
  'phone-vertical': '手机',
  'phone-horizontal': '手机横屏',
}
/** The layouts drawn with the phone sizes. */
const PHONE_LAYOUTS: readonly LayoutId[] = ['phone-vertical', 'phone-horizontal']

/**
 * 「主屏位置」 for one layout: every block of the app, or
 * 「<布局名>已隐藏」 (in an effective layout an app that is not hidden always has a block).
 */
export function positionText(layoutId: LayoutId, items: readonly LayoutItem[], appId: string): string {
  const name = LAYOUT_NAME[layoutId]
  const phone = PHONE_LAYOUTS.includes(layoutId)
  const parts: string[] = []
  items.forEach((it, i) => {
    if (it.app_id !== appId) return
    const prefix = parts.length === 0 ? name : ''
    const [w, h] = dims(it.size, phone)
    parts.push(`${prefix}第 ${i + 1} 个（${it.size}${phone ? '' : ` ${w}×${h}`}）`)
  })
  return parts.length > 0 ? parts.join('、') : `${name}已隐藏`
}

export interface PromptInput {
  app: HomeApp
  workdir?: string
  owner: string
  integrations: Integration[]
  desktop: string
  phone: string
  /** Where the app sits on the sideways phone layout; left out for a server that has no such layout. */
  phoneSideways?: string
  /** The host devices on the LAN reach this machine by; the mock's LAN address when left out. */
  lanHost?: string
  /** Browser measurements of non-embed widgets, as returned in AppContext.widget_reports. */
  widgetReports?: WidgetReport[]
  /** Override current timestamp (ms) for deterministic relative times in tests. */
  now?: number
}

const REPORTS_NOTE = '实测反馈来自用户打开过主屏或预览的浏览器，没有打开过就没有'
const REPORTS_MOST = 20
const DEVICE_LABEL: Record<string, string> = { desktop: '桌面', tablet: '平板', phone: '手机' }

function promptRelativeTime(atMs: number, nowMs: number): string {
  const diff = nowMs - atMs
  if (diff < 60_000) return '刚刚'
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)}分钟前`
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)}小时前`
  if (diff < 7 * 86_400_000) return `${Math.floor(diff / 86_400_000)}天前`
  const d = new Date(atMs)
  return `${d.getMonth() + 1}月${d.getDate()}日`
}

function reportPromptText(rep: WidgetReport, nowMs: number): string {
  const over: string[] = []
  if (rep.overflow_x > 0) over.push(`横向溢出 ${rep.overflow_x}px`)
  if (rep.overflow_y > 0) over.push(`纵向溢出 ${rep.overflow_y}px`)
  const state = rep.empty ? '页面空白' : over.length > 0 ? over.join('、') : '无溢出'
  const device = DEVICE_LABEL[rep.device] ?? rep.device
  const stale = rep.stale ? '（早于当前版本，要重新打开主屏才有新的）' : ''
  return `${rep.widget}（${rep.size} · ${device}）${state}，${promptRelativeTime(rep.reported_at, nowMs)}${stale}`
}

function reportsPromptLine(reports: readonly WidgetReport[], nowMs: number): string {
  if (reports.length === 0) return `- 实测反馈: 暂无。${REPORTS_NOTE}`
  const shown = reports.slice(0, REPORTS_MOST)
  const parts = shown.map((r) => reportPromptText(r, nowMs))
  const rest = reports.length > shown.length ? `；另有 ${reports.length - shown.length} 条，见 widget_reports` : ''
  return `- 实测反馈: ${parts.join('；')}${rest}。${REPORTS_NOTE}`
}

const PREVIEW_ASPECT_NAME: Record<PreviewOrientation, string> = { auto: '自动', portrait: '竖屏', landscape: '横屏' }

/**
 * The prompt's「预览」line: where the interactive preview loads its page from,
 * what the space bar shows, how it is framed, and how to look at the page and
 * change it — what is stored only, as the server's previewLine says it.
 */
export function previewPromptLine(app: Pick<HomeApp, 'id' | 'widgets' | 'preview_url' | 'preview_orientation'>): string {
  const s = previewStateOf(app)
  let text: string
  if (s.source === 'hosted') {
    text = `Hearth 托管的预览页 ${s.url}`
    if (!s.missing) text += `（widget_set as_preview 登记的 ${s.widget}），可以嵌入`
    else if (s.widget) text += ' 已被移除，预览会打不开'
    else text += ' 指向的托管页不存在，预览会打不开'
  } else if (s.source === 'external') {
    text = `外部地址 ${s.url}，能否被嵌入未检查（主屏经 HTTPS 打开时只有 HTTPS 地址能显示）`
  } else {
    text = `未设置预览地址，空格预览显示${s.shows === 'widget' ? `组件 ${s.shown_widget} 的页面` : '应用卡片'}，不加载应用自己的页面；应用自己的页面能否被嵌入未检查`
    if (s.hosted_pages.length > 0) text += `；已有托管预览页 ${s.hosted_pages.join('、')}，未设为预览地址`
  }
  return (
    `- 预览: ${text}；画幅 ${PREVIEW_ASPECT_NAME[s.orientation]}。` +
    `查看能否嵌入：hearth app preview-check ${app.id}（MCP app_preview_check）；` +
    `改地址或画幅：hearth app meta ${app.id} --preview-url <地址|/w/<app_id>/<name>，留空恢复默认> [--preview-orientation auto|portrait|landscape]（MCP app_set_meta 的 preview_url / preview_orientation）。`
  )
}

/** AppContext.prompt template. Never contains the notify key. */
export function buildPrompt(p: PromptInput): string {
  const a = p.app
  // An embed widget the user has framed says which sizes show a region, as the server's prompt does.
  const widgets = a.widgets.length
    ? a.widgets
        .map((w) => {
          const framed = w.sizes.filter((s) => cropFor(w.embed, s) !== null)
          return `${w.name}（${w.sizes.join('、')}${framed.length > 0 ? `；已框选 ${framed.join('、')}` : ''}）`
        })
        .join('；')
    : '只有图标'
  const hasMeasurable = a.widgets.some((w) => (w.source ?? 'page') !== 'embed')
  // 「无」 on the same line; otherwise one indented line per integration.
  const integrations = p.integrations.length
    ? p.integrations
        .map((i) => {
          let line = `\n  - ${i.name}${i.url ? `：${i.url}` : ''}${i.note ? ` — ${i.note}` : ''}`
          if (i.url && (i.auth_kind || i.key_hint)) {
            const custody = i.key_hint ? `密钥已由 Hearth 代持（${i.key_hint}）` : '由 Hearth 代理转发'
            const proxyPrefix = `/api/apps/${encodeURIComponent(p.app.id)}/integrations/${encodeURIComponent(i.name)}/proxy/`
            line += `（${custody}；组件/预览页免密调用 GET ${proxyPrefix}<path>，探查接口用 app_api_get）`
          }
          return line
        })
        .join('')
    : ' 无'
  return [
    'Hearth 应用上下文（由 Hearth 生成，可直接交给 agent）',
    `- app_id: ${a.id}`,
    `- 名称: ${a.name}`,
    `- 类型: ${KIND_NAME[a.kind]}`,
    `- 说明: ${a.description || '无'}`,
    `- 打开地址: ${a.url || '无'}`,
    `- 本地地址: ${a.local_url || '无'}`,
    ...(a.lan_port
      ? [`- 局域网访问: http://${p.lanHost ?? MOCK_LAN_IP}:${a.lan_port}/（手机和同一网络里的设备打开这个；应用自己的地址只在本机可用）`]
      : []),
    `- 远程地址: ${a.remote_url || '未暴露'}`,
    `- 代码目录: ${p.workdir || '未登记'}`,
    `- 归属: ${p.owner}`,
    `- 主屏位置: ${p.desktop}；${p.phone}${p.phoneSideways ? `；${p.phoneSideways}` : ''}`,
    `- 显示尺寸: ${widgets}`,
    previewPromptLine(a),
    ...(hasMeasurable ? [reportsPromptLine(p.widgetReports ?? [], p.now ?? Date.now())] : []),
    `- 集成的 API:${integrations}`,
    `- 健康: ${HEALTH_NAME[a.health ?? 'unknown']}`,
    '先运行 `hearth agent-docs` 阅读约定；修改外观或位置前调用 MCP 工具 `ui_spec`。给本应用登记或更新组件请直接调用 MCP 工具 `widget_set`（或 CLI `hearth app widget set ' + a.id + ' ...`），严禁为挂组件新建假 App；接入外部数据后用 `app_set_meta` 登记集成的 API。写入会直接生效并留下记录，请确保 lint 警告清零且预览地址返回 HTTP 200，完成后把 change_id 和预览地址告诉用户。',
  ].join('\n')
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
