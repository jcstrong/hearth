// In-memory stand-in for hearth serve, used by `npm run dev:mock`. It patches
// window.fetch and window.EventSource, so the real api.ts / sse.ts / store run
// unchanged against it. Never imported in production builds (see main.tsx).
//
// It implements every route of batch plan §3.4, including change records,
// revert with cascade and version conflicts, so the whole UI can be exercised
// without Go. Colours come from the Go test vectors (real browser output for
// every scheme / neutral / card / mode); custom palettes are approximated.
//
// Also implements the V1 REST routes: app meta, links, expose and unexpose,
// mute, notify key and test, delete, candidates and scan, recent
// notifications and seen, Bark devices (a test push to all of them or to
// one), DND with several windows, settings, diagnostics and the icon library.
// Seed data, validators and the pure views live in mock-v1.ts; the snapshot
// routes in mock-snapshots.ts; the Web Push routes in mock-push-routes.ts.
//
// Console helpers:
//   __hearthMock.agentChange()        an agent writes something (banner, revert)
//   __hearthMock.reset({apps: []})    reset all data, Web Push subscriptions included; [] shows the empty state
//   __hearthMock.notify('jjz')        a new notification (app optional)
//   __hearthMock.diag('bad')          diagnostics summary: 'ok' | 'warn' | 'bad'
//   __hearthMock.dndShape('single')   /api/notify/dnd answers like an older server with one window
//   __hearthMock.https(true)          act as if the page were served over HTTPS: an HTTP page region becomes mixed content
//
// window.__hearthMockWidget(appId, name, size, device, mode) returns the HTML
// of a region page; RegionFrame uses it as srcdoc (batch plan E6).
//
// The widget routes (putting, removing and cropping a declaration, the embed
// check), the check of the preview settings and the page a crop is chosen on
// are in mock-widgets.ts; this file lends them the db and spreads their routes
// into the table. window.__hearthMockEmbed(appId, name, refWidth) is that page
// (embedPage here: the demo page, or one that never arrives).
//
// mockRequest() runs one request without window, for contract.test.ts.
//
// The db is kept in localStorage, so a reload keeps what was written (T2
// checks 刷新后保持 against the mock too); a stored copy that fails to parse
// or has an unexpected shape is dropped for a fresh one.
import { getLocale } from '../i18n'
import tokenFile from '../../../internal/uikit/testdata/tokens.json'
import {
  addSpacer,
  appKey,
  arrange,
  copyForDevice,
  instanceKey,
  move,
  newSpacerKey,
  placeFree,
  removeCompact,
  resize,
  resizeSafe,
  restore,
} from '../grid/order'
import { pack } from '../grid/pack'
import { isSize } from '../grid/sizes'
import { libIconUrl, mockFaviconHref } from './favicon'
import { builtinIcon, builtinMetrics, builtinPageHtml, builtinWidgetHtml, isBuiltin, metricsStatus, setMetricsScenario, type MetricsScenario } from './mock-builtin'
import {
  BUILTIN_IDS,
  HOSTNAME,
  ICONLIB_EXTRA,
  MOCK_KIT_CSS,
  REMOTE_HOST,
  agentConnectView,
  agentPromptText,
  canExpose,
  devicesWithStats,
  diagnosticsView,
  freshV1,
  homeAppView,
  iconLibView,
  iconRefKnown,
  integrationsError,
  mockWidgetHtml,
  newAppId,
  newNotifyKey,
  notifyStats,
  randomLinkId,
  recentView,
  scanExtra,
  settingsView,
  silencedCount,
  unreadCount,
  validAppName,
  validLinkUrl,
  widgetsError,
  withV1,
  type MockApp,
  type StoredNotification,
  type StoredOrientation,
  type V1Data,
} from './mock-v1'
import type {
  AppContext,
  AppearancePatch,
  AppMetaPatch,
  AppPosition,
  Candidate,
  Change,
  DeletedApp,
  Device,
  DND,
  Grid,
  HomeApp,
  IconMeta,
  Integration,
  Layout,
  LayoutId,
  LayoutItem,
  LayoutOp,
  Mode,
  DndState,
  DndWindow,
  NewBarkDevice,
  NewLinkApp,
  NotifyResult,
  Palette,
  PaletteInfo,
  PushSave,
  SaveLayoutReq,
  SettingsPatch,
  Size,
  Theme,
  ThemeParams,
  ThemePatch,
  TokenSet,
  UISpec,
  WidgetDecl,
  WidgetSize,
  WritePlan,
} from './types'
import { networkApi, type NetworkHost, type ScenarioPatch } from './mock-network'
import { pushConfigured, pushInfo, removePush, resetPush, savePush, testPush } from './mock-push-routes'
import { snapshotsApi, type SnapshotHost, type StoredSnapshot } from './mock-snapshots'
import {
  appWidgetReports,
  embedDemoHtml,
  embedHangHtml,
  embedUnreachable,
  mockTemplateHtml,
  previewPatch,
  widgetRoutes,
  type PreviewPatch,
} from './mock-widgets'
import { previewStateOf, widgetFor } from './widget'
import { dndShape, DND_MAX_WINDOWS, multiDnd, toWindows, windowsProblem } from '../settings/dnd'

// ---------------------------------------------------------------- colours

type Rgb = [number, number, number]

/** OKLCH to sRGB with Bjorn Ottosson's matrices (batch plan §3.7); out-of-gamut colours lose chroma. */
function oklchToRgb(L: number, C: number, hDeg: number): Rgb {
  const convert = (c: number): { rgb: Rgb; inGamut: boolean } => {
    const a = c * Math.cos((hDeg * Math.PI) / 180)
    const b = c * Math.sin((hDeg * Math.PI) / 180)
    const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
    const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
    const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
    const lin = [
      4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
      -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
      -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
    ]
    const eps = 1e-5
    const inGamut = lin.every((x) => x >= -eps && x <= 1 + eps)
    const enc = (x: number) => {
      const v = x <= 0.0031308 ? 12.92 * x : 1.055 * Math.max(x, 0) ** (1 / 2.4) - 0.055
      return Math.round(Math.min(1, Math.max(0, v)) * 255)
    }
    return { rgb: [enc(lin[0]), enc(lin[1]), enc(lin[2])], inGamut }
  }
  let r = convert(C)
  if (!r.inGamut) {
    let lo = 0
    let hi = C
    for (let i = 0; i < 20; i++) {
      const mid = (lo + hi) / 2
      if (convert(mid).inGamut) lo = mid
      else hi = mid
    }
    r = convert(lo)
  }
  return r.rgb
}

const hex = (c: Rgb): string => '#' + c.map((v) => v.toString(16).padStart(2, '0')).join('').toUpperCase()

/** FNV-1a (32 bit) of the UTF-8 bytes, mod 360: the first-letter icon hue. */
function nameHue(name: string): number {
  let h = 0x811c9dc5
  for (const byte of new TextEncoder().encode(name)) {
    h ^= byte
    h = Math.imul(h, 0x01000193) >>> 0
  }
  return h % 360
}

function glyphFor(name: string, char: string): IconMeta['glyph'] {
  const h = nameHue(name)
  return {
    char,
    light: { bg: hex(oklchToRgb(0.93, 0.045, h)), fg: hex(oklchToRgb(0.46, 0.11, h)) },
    dark: { bg: hex(oklchToRgb(0.32, 0.045, h)), fg: hex(oklchToRgb(0.86, 0.11, h)) },
  }
}

// ----------------------------------------------------------------- tokens

interface Vector {
  scheme: string
  neutral: string
  card: string
  mode: string
  tokens: TokenSet
}

const VECTORS = new Map<string, TokenSet>()
for (const c of (tokenFile as unknown as { cases: Vector[] }).cases) {
  VECTORS.set(`${c.scheme}/${c.neutral}/${c.card}/${c.mode}`, c.tokens)
}

const BUILTIN_SCHEMES = [
  { id: 'ink', get name() { return getLocale() === 'en' ? 'Ink' : '纸墨' } },
  { id: 'celadon', get name() { return getLocale() === 'en' ? 'Celadon' : '青瓷' } },
  { id: 'ultramarine', get name() { return getLocale() === 'en' ? 'Ultramarine' : '群青' } },
  { id: 'dusk', get name() { return getLocale() === 'en' ? 'Dusk' : '暮紫' } },
]
const BUILTIN_NEUTRALS = [
  { id: 'warm', get name() { return getLocale() === 'en' ? 'Warm' : '暖' } },
  { id: 'pure', get name() { return getLocale() === 'en' ? 'Neutral' : '中' } },
  { id: 'cool', get name() { return getLocale() === 'en' ? 'Cool' : '冷' } },
]

function vector(scheme: string, neutral: string, card: string, mode: Mode): TokenSet {
  const found = VECTORS.get(`${scheme}/${neutral}/${card}/${mode}`)
  if (found) return found
  return VECTORS.get(`ink/auto/${card}/${mode}`) ?? VECTORS.get(`ink/auto/raised/${mode}`) ?? {}
}

function tokensFor(p: ThemeParams, mode: Mode, palettes: Palette[]): TokenSet {
  const t: TokenSet = { ...vector(p.scheme, p.neutral, p.card, mode) }
  t.scrim = mode === 'night' ? 'rgba(0, 0, 0, 0.70)' : 'rgba(0, 0, 0, 0.45)' // allow-color: the constants the Go side emits
  t.r = `${p.radius}px`
  t.gap = `${p.gap}px`
  const custom = palettes.find((x) => x.id === p.scheme && x.kind === 'scheme' && x.accent)
  if (custom?.accent) {
    const a = custom.accent
    const [L, C] = mode === 'light' ? [a.light_l, a.chroma] : [a.dark_l, a.chroma_dark || a.chroma]
    const rgb = oklchToRgb(L, C, a.hue)
    t.accent = hex(rgb)
    t['accent-soft'] = `rgba(${rgb.join(', ')}, ${mode === 'light' ? '0.12' : '0.16'})` // allow-color: derived accent
  }
  return t
}

function paletteInfos(palettes: Palette[]): PaletteInfo[] {
  const out: PaletteInfo[] = []
  for (const s of BUILTIN_SCHEMES) {
    out.push({
      id: s.id,
      name: s.name,
      kind: 'scheme',
      builtin: true,
      swatch: {
        light: vector(s.id, 'auto', 'raised', 'light').accent,
        dark: vector(s.id, 'auto', 'raised', 'dark').accent,
      },
    })
  }
  for (const n of BUILTIN_NEUTRALS) {
    out.push({
      id: n.id,
      name: n.name,
      kind: 'neutral',
      builtin: true,
      swatch: { light: vector('ink', n.id, 'raised', 'light').t3, dark: vector('ink', n.id, 'raised', 'dark').t3 },
    })
  }
  for (const p of palettes) {
    const swatch =
      p.kind === 'scheme' && p.accent
        ? {
            light: hex(oklchToRgb(p.accent.light_l, p.accent.chroma, p.accent.hue)),
            dark: hex(oklchToRgb(p.accent.dark_l, p.accent.chroma_dark || p.accent.chroma, p.accent.hue)),
          }
        : {
            light: hex(oklchToRgb(0.6, p.neutral.chroma, p.neutral.hue)),
            dark: hex(oklchToRgb(0.6, p.neutral.chroma, p.neutral.hue)),
          }
    out.push({ id: p.id, name: p.name, kind: p.kind, builtin: false, swatch })
  }
  return out
}

// --------------------------------------------------------------- fixtures

const CDN = libIconUrl

interface Fixture {
  id: string
  name: string
  desc: string
  icon?: string // dashboard-icons name; absent means a first-letter icon
  emoji?: string
  char?: string
  stopped?: boolean
  noRemote?: boolean
  builtin?: boolean // an official app: its icon is drawn by the front end
}

// The sandbox's twenty apps, then a few first-letter apps.
const FIXTURES: Fixture[] = [
  { id: 'jellyfin', name: 'Jellyfin', desc: '媒体库', icon: 'jellyfin' },
  { id: 'immich', name: 'Immich', desc: '照片备份', icon: 'immich' },
  { id: 'qbittorrent', name: 'qBittorrent', desc: '下载', icon: 'qbittorrent' },
  { id: 'home-assistant', name: 'Home Assistant', desc: '智能家居', icon: 'home-assistant' },
  { id: 'portainer', name: 'Portainer', desc: '容器管理', icon: 'portainer' },
  { id: 'adguard', name: 'AdGuard', desc: 'DNS 过滤', icon: 'adguard-home' },
  { id: 'syncthing', name: 'Syncthing', desc: '文件同步', icon: 'syncthing' },
  { id: 'vaultwarden', name: 'Vaultwarden', desc: '密码库', icon: 'vaultwarden' },
  { id: 'github', name: 'GitHub', desc: '代码托管', icon: 'github' },
  { id: 'ollama', name: 'Ollama', desc: '本地模型', icon: 'ollama' },
  { id: 'navidrome', name: 'Navidrome', desc: '音乐', icon: 'navidrome' },
  { id: 'uptime-kuma', name: 'Uptime Kuma', desc: '可用性监控', icon: 'uptime-kuma' },
  { id: 'nextcloud', name: 'Nextcloud', desc: '网盘', icon: 'nextcloud', stopped: true },
  { id: 'md-drop', name: 'md-drop', desc: 'Markdown 分享', char: 'M', noRemote: true },
  { id: 'ledger', name: '记账本', desc: '家庭记账', char: '记', noRemote: true },
  { id: 'tailscale', name: 'Tailscale', desc: '组网', icon: 'tailscale' },
  { id: 'gitea', name: 'Gitea', desc: '代码托管', icon: 'gitea' },
  { id: 'proxmox', name: 'Proxmox', desc: '虚拟化', icon: 'proxmox' },
  { id: 'openwrt', name: 'OpenWrt', desc: '路由器', icon: 'openwrt' },
  { id: 'alist', name: 'AList', desc: '网盘聚合', icon: 'alist' },
  { id: 'jjz', name: '进京证管家', desc: '证件到期提醒', char: '进' },
  { id: 'notepad', name: '便签', desc: '随手记', char: '便' },
  { id: 'wol', name: 'Wake-on-LAN', desc: '远程开机', char: 'W', noRemote: true },
  { id: 'readlater', name: '稍后读', desc: '文章收集', char: '稍' },
  // V1 (batch plan §4.5 item 2): a static page and the two built-in apps.
  { id: 'daily', name: '家庭日报', desc: '每天 8 点生成', emoji: '📰', char: '家' },
  { id: 'system', name: '机器状态', desc: '', char: '机', noRemote: true, builtin: true },
  { id: 'containers', name: '容器', desc: '', char: '容', noRemote: true, builtin: true },
  // Page regions on the board in each of their states (P6 C5); what each shows is in APP_V1.
  { id: 'radio', name: '网络电台', desc: '正在播放', char: '台', noRemote: true },
  { id: 'homedash', name: '家庭看板', desc: '家里的统计', char: '板', noRemote: true },
  { id: 'cameras', name: '摄像头', desc: '门口与院子', char: '摄', noRemote: true },
  { id: 'wiki', name: '知识库', desc: '笔记与文档', char: '知', noRemote: true },
]

const FIXTURE_BY_ID = new Map(FIXTURES.map((f) => [f.id, f]))

function fixtureApp(f: Fixture, index: number, now: number): MockApp {
  const glyph = glyphFor(f.name, f.char ?? [...f.name][0])
  const icon: IconMeta = f.builtin && isBuiltin(f.id)
    ? builtinIcon(f.id, glyph)
    : f.icon
      ? { type: 'image', src: CDN(f.icon), glyph: glyphFor(f.name, [...f.name][0]) }
    : f.emoji
      ? { type: 'emoji', emoji: f.emoji, glyph }
      : { type: 'glyph', glyph }
  return withV1(
    {
      id: f.id,
      name: f.name,
      description: f.desc,
      local_url: `http://127.0.0.1:${8100 + index * 7}`,
      remote_url: f.noRemote ? undefined : `https://${f.id}.${REMOTE_HOST}`,
      icon,
      health: f.stopped ? 'down' : undefined,
      owner: 'openclaw',
    },
    index,
    now,
  )
}

/** A candidate's icon: the library SVG when discovery knows the app, else a first-letter icon. */
function candidateIcon(name: string, slug?: string): IconMeta {
  const glyph = glyphFor(name, [...name][0])
  return slug ? { type: 'image', src: CDN(slug), glyph } : { type: 'glyph', glyph }
}

/** Every slug of the mock icon library (batch plan §4.5 item 8). */
function iconSlugs(): string[] {
  return [...FIXTURES.flatMap((f) => (f.icon ? [f.icon] : [])), ...ICONLIB_EXTRA]
}

/** IconMeta for an icon reference written by meta / appearance / add link. */
function iconFromRef(icon: IconMeta, src: string): IconMeta {
  if (src.startsWith('lib:')) return { ...icon, type: 'image', src: CDN(src.slice(4)), emoji: undefined }
  const isEmoji = !src.includes('/') && !src.includes(':')
  return isEmoji ? { ...icon, type: 'emoji', src: undefined, emoji: src } : { ...icon, type: 'image', src, emoji: undefined }
}

/** The sandbox's board: a few bigger blocks first so the horizontal flow has something to scroll. */
const SEED_SIZES: Record<string, Size> = {
  jellyfin: 'xl',
  immich: 'm',
  qbittorrent: 'm',
  'home-assistant': 'l',
  gitea: 'l',
  proxmox: 's',
  openwrt: 's',
  alist: 'l',
  daily: 'm',
  // The page regions: each on the size it was framed for (wiki's is for the preview alone, so its block shows the logo).
  navidrome: 'm',
  'uptime-kuma': 's',
  radio: 'm',
  homedash: 'l',
  cameras: 's',
  wiki: 's',
}

// ------------------------------------------------------------------ state

const DEFAULT_PARAMS: ThemeParams = {
  scheme: 'ink',
  neutral: 'auto',
  card: 'tonal',
  radius: 12,
  gap: 12,
  icons: 'color',
  mode: 'system',
  flow: 'horizontal',
}

const GRIDS: Record<LayoutId, Grid> = {
  'desktop-horizontal': { cols: 12, band_rows: 6 },
  'desktop-vertical': { cols: 12, band_rows: 0 },
  'phone-vertical': { cols: 4, band_rows: 0 },
  'phone-horizontal': { cols: 8, band_rows: 4 },
}
const LAYOUT_IDS = Object.keys(GRIDS) as LayoutId[]
/** The layouts drawn with the phone sizes (an xl counts as l). */
const isPhoneLayout = (id: LayoutId): boolean => id === 'phone-vertical' || id === 'phone-horizontal'

interface StoredLayout {
  version: number
  items: LayoutItem[]
  hidden: string[]
}
interface LayoutState {
  items: LayoutItem[]
  hidden: string[]
}
interface AppearanceOverride {
  name?: string
  icon?: { src?: string; dark?: string; mono?: string; glyph?: string }
}
interface ChangeRecord {
  change: Change
  seq: number
  before: unknown
  after: unknown
}
interface DB extends V1Data {
  apps: MockApp[]
  appearance: Record<string, AppearanceOverride>
  layouts: Partial<Record<LayoutId, StoredLayout>>
  theme: { version: number; params: ThemeParams }
  palettes: Palette[]
  changes: ChangeRecord[]
  seq: number
  /** Snapshots of the home screen, oldest first; empty until they are first asked for. */
  snapshots: StoredSnapshot[]
}

function freshDB(apps?: MockApp[]): DB {
  const now = Date.now()
  const list = apps ?? FIXTURES.map((f, i) => fixtureApp(f, i, now))
  const byId = new Map(list.map((a) => [a.id, a]))
  const db: DB = {
    apps: list,
    appearance: {},
    layouts: {},
    theme: { version: 0, params: { ...DEFAULT_PARAMS } },
    palettes: [],
    changes: [],
    seq: 0,
    snapshots: [],
    // Notifications and candidates refer to the fixture apps, so a custom app list starts without them.
    ...freshV1(now, candidateIcon, (id) => byId.get(id)?.name ?? id, (id) => openUrlOf(byId.get(id)), !apps),
  }
  if (!apps) {
    const seededBuiltins: LayoutItem[] = [
      ...(byId.has('system') ? [{ key: appKey('system'), kind: 'app' as const, app_id: 'system', size: 'l' as const }] : []),
      ...(byId.has('containers') ? [{ key: appKey('containers'), kind: 'app' as const, app_id: 'containers', size: 'm' as const }] : []),
    ]
    db.layouts['desktop-horizontal'] = {
      version: 1,
      items: [
        ...seededBuiltins,
        ...list
          .filter((a) => !BUILTIN_IDS.includes(a.id))
          .map((a) => ({ key: appKey(a.id), kind: 'app' as const, app_id: a.id, size: SEED_SIZES[a.id] ?? ('icon' as const) })),
      ],
      hidden: [],
    }
  }
  return db
}

/** Where a click on the app goes (without the localhost case). */
function openUrlOf(a: Pick<HomeApp, 'kind' | 'url' | 'remote_url'> | undefined): string | undefined {
  return (a?.kind === 'link' ? a.url : undefined) ?? a?.remote_url
}

// ---------------------------------------------------------------- persistence

const DB_KEY = 'hearth.mock.db'
/** Bump when the stored shape changes; older copies then load as fresh data. */
const DB_VERSION = 7

/** The stored db of an earlier page load, or a fresh one when there is none usable. */
function loadDB(): DB {
  try {
    // No window (node --test): fresh data, never persisted.
    const raw = typeof window === 'undefined' || typeof localStorage === 'undefined' ? null : localStorage.getItem(DB_KEY)
    if (raw) {
      const d = JSON.parse(raw) as { v?: number; db?: DB }
      const stored = d.db
      if (
        d.v === DB_VERSION &&
        stored &&
        Array.isArray(stored.apps) &&
        stored.theme &&
        Array.isArray(stored.changes) &&
        Array.isArray(stored.palettes) &&
        Array.isArray(stored.notifications) &&
        Array.isArray(stored.candidates) &&
        Array.isArray(stored.devices) &&
        Array.isArray(stored.deleted_ids) &&
        Array.isArray(stored.snapshots) &&
        stored.settings &&
        stored.dnd
      ) {
        return stored
      }
    }
  } catch {
    // unreadable (corrupted JSON, private mode): start fresh
  }
  return freshDB()
}

/** Best effort; quota or private mode just leaves the db in memory. */
function saveDB(): void {
  if (typeof window === 'undefined' || typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(DB_KEY, JSON.stringify({ v: DB_VERSION, db }))
  } catch {
    // ignore
  }
}

let db: DB = loadDB()
let lastLayoutId: LayoutId = 'desktop-horizontal'
let step = 0

// ------------------------------------------------------------------ errors

class MockHttpError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly fixHint: string,
  ) {
    super(message)
  }
}
// A function declaration, so that what follows a `fail(...)` is known to be reached only when nothing failed.
function fail(status: number, code: string, message: string, fixHint: string): never {
  throw new MockHttpError(status, code, message, fixHint)
}

// ------------------------------------------------------------------ events

type Pending = [string, unknown]
let pending: Pending[] = []
const sources = new Set<MockEventSource>()

/** The server sends a ping event every 25 s; sse.ts's watchdog relies on it. */
const PING_MS = 25_000

class MockEventSource extends EventTarget {
  onopen: ((ev: Event) => void) | null = null
  onerror: ((ev: Event) => void) | null = null
  readyState = 1
  private readonly ping: ReturnType<typeof setInterval>
  constructor(readonly url: string) {
    super()
    sources.add(this)
    setTimeout(() => this.onopen?.(new Event('open')), 0)
    this.ping = setInterval(() => this.dispatchEvent(new MessageEvent('ping', { data: '{}' })), PING_MS)
  }
  close(): void {
    this.readyState = 2
    clearInterval(this.ping)
    sources.delete(this)
  }
}

function broadcast(type: string, data: unknown): void {
  // The real server polls once a second; a short delay is enough to feel the same.
  setTimeout(() => {
    for (const s of sources) s.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }))
  }, 100)
}

function queue(type: string, data: unknown): void {
  pending.push([type, data])
}

// ------------------------------------------------------------- app helpers

function appName(id: string): string {
  return homeApp(id)?.name ?? id
}

/** The HomeApp view: stored fields, the appearance override, the per-app unread count and what the app notified. */
function homeApp(id: string): HomeApp | undefined {
  const base = db.apps.find((a) => a.id === id)
  if (!base) return undefined
  const o = db.appearance[id]
  let name = base.name
  let icon: IconMeta = base.icon
  if (o) {
    name = o.name ?? base.name
    icon = { ...base.icon }
    if (o.icon?.src) icon = iconFromRef(icon, o.icon.src)
    if (o.icon?.dark) icon.dark = o.icon.dark
    if (o.icon?.mono) icon.mono = o.icon.mono
    icon.glyph = glyphFor(name, o.icon?.glyph ?? icon.glyph.char)
  }
  const now = Date.now()
  return homeAppView(base, unreadCount(db, id), icon, name, notifyStats(db, id, now))
}

const appNotFound = (id: string): never => fail(404, 'app_not_found', `应用 ${id} 不存在`, '用 hearth app list 查看已登记的应用')

function requireApp(id: string): HomeApp {
  return homeApp(id) ?? appNotFound(id)
}

function requireMockApp(id: string): MockApp {
  return db.apps.find((a) => a.id === id) ?? appNotFound(id)
}

// ------------------------------------------------------------------ layouts

const alive = (id: string): boolean => db.apps.some((a) => a.id === id)

function effective(id: LayoutId): { version: number } & LayoutState {
  const stored = db.layouts[id]
  let items: LayoutItem[]
  let hidden: string[]
  let version = 0
  if (stored) {
    items = stored.items.filter((it) => it.kind === 'spacer' || (it.app_id !== undefined && alive(it.app_id)))
    hidden = stored.hidden.filter(alive)
    version = stored.version
  } else if (id === 'desktop-horizontal') {
    items = []
    hidden = []
  } else if (id === 'desktop-vertical') {
    const h = effective('desktop-horizontal')
    items = h.items
    hidden = h.hidden
  } else {
    const h = effective(db.theme.params.flow === 'vertical' ? 'desktop-vertical' : 'desktop-horizontal')
    items = copyForDevice(h.items, true)
    hidden = h.hidden
  }
  const known = new Set(items.filter((i) => i.app_id).map((i) => i.app_id))
  const extra: LayoutItem[] = db.apps
    .filter((a) => !known.has(a.id) && !hidden.includes(a.id))
    .map((a) => ({ key: appKey(a.id), kind: 'app', app_id: a.id, size: 'icon' }))
  return { version, items: [...items, ...extra], hidden }
}

function layoutView(id: LayoutId): Layout {
  const e = effective(id)
  const phone = isPhoneLayout(id)
  let grid = GRIDS[id]
  if (id === 'desktop-horizontal') {
    const br = db.theme.params.band_rows
    if (br !== undefined && br >= 4 && br <= 8) grid = { ...grid, band_rows: br }
  }
  return {
    id,
    device: phone ? 'phone' : 'desktop',
    flow: id === 'desktop-horizontal' || id === 'phone-horizontal' ? 'horizontal' : 'vertical',
    version: e.version,
    grid,
    items: e.items,
    hidden: e.hidden,
    placements: pack(e.items, grid, phone),
  }
}

function layoutId(raw: string): LayoutId {
  return (LAYOUT_IDS as string[]).includes(raw)
    ? (raw as LayoutId)
    : fail(404, 'layout_not_found', `没有名为 ${raw} 的布局`, `use one of ${LAYOUT_IDS.join(', ')}`)
}

function newChangeId(): string {
  const alphabet = 'abcdefghijklmnopqrstuvwxyz234567'
  let s = 'chg_'
  for (let i = 0; i < 10; i++) s += alphabet[Math.floor(Math.random() * 32)]
  return s
}

function record(actor: string, kind: Change['kind'], target: string, summary: string, before: unknown, after: unknown, revertOf?: string): Change {
  const change: Change = { id: newChangeId(), actor, kind, target, summary, created_at: Date.now(), revert_of: revertOf }
  db.changes.push({ change, seq: ++db.seq, before, after })
  if (db.changes.length > 500) db.changes.splice(0, db.changes.length - 500)
  queue('change.recorded', change)
  return change
}

function announce(kind: Change['kind'], target: string, actor: string): void {
  if (kind === 'layout') {
    const id = target.slice('layout:'.length) as LayoutId
    queue('layout.changed', { layout_id: id, version: db.layouts[id]?.version ?? 0, actor })
  } else if (kind === 'appearance' || kind === 'app') {
    queue('apps.changed', {})
  } else if (kind === 'settings') {
    // change.recorded (queued by record) is the announcement; the store refetches settings on it.
  } else {
    queue('theme.changed', { version: db.theme.version, actor })
  }
}

function snapshotOf(target: string): unknown {
  if (target.startsWith('layout:')) {
    const e = effective(layoutId(target.slice(7)))
    return { items: e.items, hidden: e.hidden }
  }
  if (target === 'theme') return { params: { ...db.theme.params } }
  if (target.startsWith('palette:')) return db.palettes.find((p) => p.id === target.slice(8)) ?? null
  if (target === 'settings') return { display_name: db.settings.display_name, favicon: db.settings.favicon }
  return appSnapshot(target.slice(4))
}

/**
 * The state behind an app:<id> change, shared by kinds appearance and app
 * snapshots: the name / icon override plus the meta fields.
 */
interface AppSnapshot {
  appearance: AppearanceOverride | null
  description: string | null
  url: string | null
  widgets: WidgetDecl[]
  integrations: Integration[]
  preview_url: string | null
  preview_orientation: string | null
}

function appSnapshot(id: string): AppSnapshot {
  const a = db.apps.find((x) => x.id === id)
  const o = db.appearance[id]
  return structuredClone({
    appearance: o ?? null,
    description: a?.description ?? null,
    url: a?.url ?? null,
    widgets: a?.widgets ?? [],
    integrations: a?.integrations ?? [],
    preview_url: a?.preview_url ?? null,
    preview_orientation: a?.preview_orientation ?? null,
  })
}

function restoreState(target: string, state: unknown): void {
  if (target.startsWith('layout:')) {
    const id = layoutId(target.slice(7))
    const s = state as LayoutState
    db.layouts[id] = { version: (db.layouts[id]?.version ?? 0) + 1, items: s.items, hidden: s.hidden }
  } else if (target === 'theme') {
    db.theme = { version: db.theme.version + 1, params: (state as { params: ThemeParams }).params }
  } else if (target.startsWith('palette:')) {
    const id = target.slice(8)
    db.palettes = db.palettes.filter((p) => p.id !== id)
    if (state) db.palettes.push(state as Palette)
  } else if (target === 'settings') {
    const st = state as { display_name: string; favicon: string }
    db.settings = { display_name: st.display_name, favicon: st.favicon, version: db.settings.version + 1 }
  } else {
    const id = target.slice(4)
    const st = state as AppSnapshot
    if (st.appearance) db.appearance[id] = st.appearance
    else delete db.appearance[id]
    const a = db.apps.find((x) => x.id === id)
    if (a) {
      a.description = st.description ?? undefined
      a.url = st.url ?? undefined
      a.widgets = st.widgets
      a.integrations = st.integrations
      a.preview_url = st.preview_url ?? undefined
      a.preview_orientation = (st.preview_orientation ?? undefined) as StoredOrientation
    }
  }
}

interface WriteOut<T> {
  status: 'applied' | 'dry_run'
  change_id?: string
  warnings?: string[]
  plan?: WritePlan
  result: T
}

/**
 * Runs a write; with dryRun the data is rolled back and nothing is announced.
 * A dry run answers with the plan, as the server does: the change the write
 * pushed before the rollback, with its before and after.
 */
function transact<T>(dryRun: boolean, fn: () => Omit<WriteOut<T>, 'status'>): WriteOut<T> {
  const saved = dryRun ? structuredClone(db) : null
  const savedPending = pending
  pending = []
  try {
    const out = fn()
    if (dryRun) {
      const last = db.changes.length > saved!.changes.length ? db.changes[db.changes.length - 1] : undefined
      return {
        status: 'dry_run',
        warnings: out.warnings,
        result: out.result,
        ...(last
          ? { plan: { kind: last.change.kind, target: last.change.target, summary: last.change.summary, no_change: false, before: last.before ?? null, after: last.after ?? null } }
          : null),
      }
    }
    saveDB()
    return { status: 'applied', ...out }
  } finally {
    if (saved) {
      db = saved
      pending = savedPending
    } else {
      for (const [type, data] of pending) broadcast(type, data)
      pending = savedPending
    }
  }
}

function writeLayout(id: LayoutId, actor: string, next: LayoutState, summary: string, warnings: string[] = []): Omit<WriteOut<Layout>, 'status'> {
  const before = snapshotOf(`layout:${id}`)
  const cur = effective(id)
  if (JSON.stringify(before) === JSON.stringify(next)) {
    return { warnings: [...warnings, '没有变化，未记录变更'], result: layoutView(id) }
  }
  db.layouts[id] = { version: cur.version + 1, items: next.items, hidden: next.hidden }
  const change = record(actor, 'layout', `layout:${id}`, summary, before, snapshotOf(`layout:${id}`))
  announce('layout', `layout:${id}`, actor)
  return { change_id: change.id, warnings: warnings.length ? warnings : undefined, result: layoutView(id) }
}

function saveLayout(id: LayoutId, actor: string, req: SaveLayoutReq): WriteOut<Layout> {
  return transact(false, () => {
    const cur = effective(id)
    if (req.base_version !== cur.version) {
      fail(409, 'layout_conflict', `布局版本已是 ${cur.version}，而提交基于 ${req.base_version}`, '重新 GET 布局后再提交')
    }
    const seen = new Set<string>()
    const warnings: string[] = []
    const items = req.items.map((it) => {
      if (!isSize(it.size)) fail(400, 'invalid_size', `未知尺寸 ${String(it.size)}`, 'use one of icon, s, m, l, xl')
      if (seen.has(it.key)) fail(400, 'invalid_layout', `重复的块 ${it.key}`, '每个块的 key 必须唯一')
      seen.add(it.key)
      if (it.kind === 'app' && (!it.app_id || !alive(it.app_id))) {
        fail(400, 'invalid_layout', `应用 ${it.app_id ?? ''} 不存在`, '从 items 中移除该应用')
      }
      if (it.kind === 'app' && !validAppKey(it.key, it.app_id as string)) {
        fail(400, 'invalid_layout', `块 ${it.key} 的 key 不合法`, 'an app item key is "app:<app_id>" or "app:<app_id>#<8 of a-z0-9>"')
      }
      if (isPhoneLayout(id) && it.size === 'xl') {
        warnings.push(`${it.app_id ?? it.key} 的 xl 在手机上降为 l`)
        return { ...it, size: 'l' as Size }
      }
      return it
    })
    return writeLayout(id, actor, { items, hidden: req.hidden }, '调整布局', warnings)
  })
}

/** A block named by key, or by app_id (the first block of that app). */
function resolveKey(items: LayoutItem[], op: { key?: string; app_id?: string }): string | undefined {
  if (op.key) return op.key
  if (op.app_id) return items.find((i) => i.app_id === op.app_id)?.key
  return undefined
}

const quoteRe = (s: string): string => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')

/** Item key format: "app:<app_id>" or "app:<app_id>#<8 of a-z0-9>". */
function validAppKey(key: string, appId: string): boolean {
  return new RegExp(`^app:${quoteRe(appId)}(#[a-z0-9]{8})?$`).test(key)
}

function layoutOp(id: LayoutId, actor: string, op: LayoutOp & { dry_run?: boolean }): WriteOut<Layout> {
  return transact(op.dry_run === true, () => {
    const phone = isPhoneLayout(id)
    const grid = GRIDS[id]
    const cur = effective(id)
    let items = [...cur.items]
    let hidden = [...cur.hidden]
    const warnings: string[] = []
    let summary = ''
    const missing = (what: string) => fail(404, 'layout_item_not_found', `布局里没有 ${what}`, '先 GET 布局确认 key 或 app_id')

    switch (op.op) {
      case 'place': {
        const app = requireApp(op.app_id)
        // new_instance always adds a block; otherwise the first block moves or resizes.
        const fresh = op.new_instance === true
        const first = fresh ? undefined : items.find((i) => i.app_id === op.app_id)
        const wasThere = first !== undefined
        const key = first?.key ?? instanceKey(op.app_id, items)
        hidden = hidden.filter((h) => h !== op.app_id)
        if (!wasThere) items = [...items, { key, kind: 'app', app_id: op.app_id, size: 'icon' }]
        if (op.size) {
          if (!isSize(op.size)) fail(400, 'invalid_size', `未知尺寸 ${String(op.size)}`, 'use one of icon, s, m, l, xl')
          const size = phone && op.size === 'xl' ? 'l' : op.size
          if (size !== op.size) warnings.push('手机布局不支持 xl，已降为 l')
          items = resize(items, key, size)
          if (size !== 'icon' && !widgetFor(app, size)) warnings.push(`该应用没有 ${size} 尺寸组件，显示为放大图标`)
        }
        if (op.at) {
          if (op.at[0] < 0 || op.at[1] < 0) fail(400, 'invalid_position', 'at must be non-negative', 'pass [x, y] >= 0')
          let g = grid
          if (id === 'desktop-horizontal') {
            if (op.band_rows && op.band_rows >= 4 && op.band_rows <= 8) g = { ...grid, band_rows: op.band_rows }
            else if (db.theme.params.band_rows && db.theme.params.band_rows >= 4 && db.theme.params.band_rows <= 8) {
              g = { ...grid, band_rows: db.theme.params.band_rows }
            }
          }
          const moveIdx = items.findIndex((i) => i.key === key)
          items = placeFree(items, g, moveIdx, op.at[0], op.at[1], phone)
          summary = fresh ? `再放置一个 ${app.name}` : `移动 ${app.name}`
          break
        }
        const rest = items.filter((i) => i.key !== key)
        const find = (ref: string) => {
          const i = rest.findIndex((x) => x.key === ref || x.app_id === ref)
          return i < 0 ? missing(ref) : i
        }
        let to: number | undefined
        if (op.index !== undefined) to = op.index
        else if (op.before) to = find(op.before)
        else if (op.after) to = find(op.after) + 1
        else if (!wasThere) to = rest.length
        if (to !== undefined) items = move(items, key, to)
        const pos = items.findIndex((i) => i.key === key) + 1
        if (fresh) summary = `再放置一个 ${app.name}`
        else summary = op.size && wasThere && to === undefined ? `把 ${app.name} 改为 ${op.size}` : `把 ${app.name} 放到第 ${pos} 位`
        break
      }
      case 'resize': {
        if (!isSize(op.size)) fail(400, 'invalid_size', `未知尺寸 ${String(op.size)}`, 'use one of icon, s, m, l, xl')
        const key = resolveKey(items, op) ?? missing('目标')
        const it = items.find((i) => i.key === key) ?? missing(key)
        const size = phone && op.size === 'xl' ? 'l' : op.size
        if (size !== op.size) warnings.push('手机布局不支持 xl，已降为 l')
        let g = grid
        if (id === 'desktop-horizontal') {
          if (op.band_rows && op.band_rows >= 4 && op.band_rows <= 8) g = { ...grid, band_rows: op.band_rows }
          else if (db.theme.params.band_rows && db.theme.params.band_rows >= 4 && db.theme.params.band_rows <= 8) {
            g = { ...grid, band_rows: db.theme.params.band_rows }
          }
        }
        items = resizeSafe(items, key, size, g, phone)
        summary = `把 ${it.app_id ? appName(it.app_id) : '留白块'} 改为 ${size}`
        break
      }
      case 'remove': {
        const key = resolveKey(items, op) ?? missing('目标')
        const it = items.find((i) => i.key === key) ?? missing(key)
        let g = grid
        if (id === 'desktop-horizontal') {
          if (op.band_rows && op.band_rows >= 4 && op.band_rows <= 8) g = { ...grid, band_rows: op.band_rows }
          else if (db.theme.params.band_rows && db.theme.params.band_rows >= 4 && db.theme.params.band_rows <= 8) {
            g = { ...grid, band_rows: db.theme.params.band_rows }
          }
        }
        items = removeCompact(items, key, g, phone)
        if (it.kind === 'app' && it.app_id) {
          // Hidden only when the last block of the app goes.
          const appId = it.app_id
          if (!items.some((i) => i.app_id === appId) && !hidden.includes(appId)) hidden = [...hidden, appId]
          summary = `移除 ${appName(appId)}`
        } else summary = '移除留白块'
        break
      }
      case 'restore': {
        const app = requireApp(op.app_id)
        hidden = hidden.filter((h) => h !== op.app_id)
        items = restore(items, op.app_id, op.index ?? items.length)
        summary = `恢复 ${app.name}`
        break
      }
      case 'add_spacer': {
        if (op.size !== 'icon' && op.size !== 's') fail(400, 'invalid_layout_op', '留白块只能是 icon 或 s', 'use size icon or s')
        items = addSpacer(items, newSpacerKey(), op.size, op.index ?? items.length)
        summary = '添加留白块'
        break
      }
      case 'arrange': {
        const names = Object.fromEntries(db.apps.map((a) => [a.id, appName(a.id)]))
        items = arrange(items, op.mode, names)
        summary = op.mode === 'by_name' ? '按名称整理布局' : '把组件排到前面'
        break
      }
      case 'copy_from': {
        const from = layoutId(op.from)
        const src = effective(from)
        items = phone ? copyForDevice(src.items, true) : [...src.items]
        hidden = [...src.hidden]
        summary = `从 ${op.from} 复制布局`
        break
      }
      default:
        fail(400, 'invalid_layout_op', '未知的布局操作', 'op 取 place / resize / remove / restore / add_spacer / arrange / copy_from')
    }
    return writeLayout(id, actor, { items, hidden }, summary, warnings)
  })
}

// -------------------------------------------------------------------- theme

const AGENT_PARAMS = new Set(['scheme', 'neutral', 'card', 'radius', 'gap', 'mode'])
const PARAM_LABEL: Record<string, string> = {
  scheme: '配色', neutral: '中性色', card: '卡片', radius: '圆角', gap: '间距', icons: '图标风格', mode: '模式', flow: '桌面流向', band_rows: '横向行数',
}

function themeView(): Theme {
  const p = db.theme.params
  return {
    version: db.theme.version,
    params: { ...p },
    tokens: {
      light: tokensFor(p, 'light', db.palettes),
      dark: tokensFor(p, 'dark', db.palettes),
      night: tokensFor(p, 'night', db.palettes),
    },
    palettes: paletteInfos(db.palettes),
  }
}

function paletteName(id: string): string {
  return paletteInfos(db.palettes).find((p) => p.id === id)?.name ?? id
}

function setTheme(actor: string, patch: ThemePatch & { dry_run?: boolean }): WriteOut<Theme> {
  const { dry_run, ...fields } = patch
  return transact(dry_run === true, () => {
    const keys = Object.keys(fields).filter((k) => (fields as Record<string, unknown>)[k] !== undefined)
    if (keys.length === 0) fail(400, 'empty_patch', '没有要修改的参数', '至少给出一个参数')
    if (actor.startsWith('agent:')) {
      const bad = keys.find((k) => !AGENT_PARAMS.has(k))
      if (bad) fail(403, 'param_not_agent_writable', `参数 ${bad} 只能由用户修改`, `agent 可改：${[...AGENT_PARAMS].join(', ')}`)
    }
    const next: ThemeParams = { ...db.theme.params, ...(fields as Partial<ThemeParams>) }
    if (next.radius < 8 || next.radius > 32) fail(400, 'theme_out_of_range', `radius ${next.radius} 超出范围`, 'radius 取 8–32')
    if (next.gap < 8 || next.gap > 24) fail(400, 'theme_out_of_range', `gap ${next.gap} 超出范围`, 'gap 取 8–24')
    if (next.band_rows !== undefined && next.band_rows !== 0 && (next.band_rows < 4 || next.band_rows > 8)) {
      fail(400, 'theme_out_of_range', `band_rows ${next.band_rows} 超出范围`, 'band_rows 取 0 或 4–8')
    }
    if (next.band_rows === 0) delete next.band_rows
    const infos = paletteInfos(db.palettes)
    if (!infos.some((p) => p.id === next.scheme && p.kind === 'scheme')) fail(404, 'palette_not_found', `没有配色 ${next.scheme}`, '先 GET /api/theme 查看可用配色')
    if (next.neutral !== 'auto' && !infos.some((p) => p.id === next.neutral && p.kind === 'neutral')) {
      fail(404, 'palette_not_found', `没有中性色 ${next.neutral}`, '用 auto 或已有的中性色 id')
    }
    const before = snapshotOf('theme')
    if (JSON.stringify(before) === JSON.stringify({ params: next })) {
      return { warnings: ['没有变化，未记录变更'], result: themeView() }
    }
    const parts = keys
      .filter((k) => (fields as Record<string, unknown>)[k] !== (db.theme.params as unknown as Record<string, unknown>)[k])
      .map((k) => {
        const v = (next as unknown as Record<string, unknown>)[k]
        return `${PARAM_LABEL[k]}改为 ${k === 'scheme' || k === 'neutral' ? paletteName(String(v)) : String(v)}`
      })
    db.theme = { version: db.theme.version + 1, params: next }
    const change = record(actor, 'theme', 'theme', parts.join('，') || '修改主题', before, snapshotOf('theme'))
    announce('theme', 'theme', actor)
    return { change_id: change.id, result: themeView() }
  })
}

function putPalette(actor: string, id: string, body: Palette & { dry_run?: boolean }): WriteOut<Palette> {
  const { dry_run, ...p } = body
  return transact(dry_run === true, () => {
    if (!/^[a-z0-9-]{2,32}$/.test(id)) fail(400, 'invalid_palette_id', `配色 id ${id} 不合法`, 'id 匹配 [a-z0-9-]{2,32}')
    if ([...BUILTIN_SCHEMES, ...BUILTIN_NEUTRALS].some((b) => b.id === id)) fail(409, 'palette_builtin', `${id} 是内置配色`, '换一个 id')
    if (p.neutral.chroma > 0.02) fail(400, 'palette_out_of_range', '中性色彩度超过 0.02', 'neutral.chroma 取 0–0.02')
    if (p.accent && p.accent.chroma > 0.2) fail(400, 'palette_out_of_range', '强调色彩度超过 0.2', 'accent.chroma 取 0–0.2')
    if (p.kind === 'scheme' && !p.accent) fail(400, 'palette_out_of_range', 'scheme 需要 accent', '补上 accent')
    const palette: Palette = { ...p, id, builtin: false }
    const before = snapshotOf(`palette:${id}`)
    db.palettes = [...db.palettes.filter((x) => x.id !== id), palette]
    const change = record(actor, 'palette', `palette:${id}`, `${before ? '更新' : '新增'}配色 ${palette.name}`, before, palette)
    announce('palette', `palette:${id}`, actor)
    return { change_id: change.id, result: palette }
  })
}

function deletePalette(actor: string, id: string): WriteOut<Record<string, never>> {
  return transact(false, () => {
    const p = db.palettes.find((x) => x.id === id) ?? fail(404, 'palette_not_found', `没有配色 ${id}`, '内置配色不能删除')
    if (db.theme.params.scheme === id || db.theme.params.neutral === id) fail(409, 'palette_in_use', `${p.name} 正在使用`, '先切换到别的配色')
    db.palettes = db.palettes.filter((x) => x.id !== id)
    const change = record(actor, 'palette', `palette:${id}`, `删除配色 ${p.name}`, p, null)
    announce('palette', `palette:${id}`, actor)
    return { change_id: change.id, result: {} }
  })
}

function setAppearance(actor: string, id: string, body: AppearancePatch & { dry_run?: boolean }): WriteOut<HomeApp> {
  const { dry_run, ...patch } = body
  return transact(dry_run === true, () => {
    requireApp(id)
    if (patch.name === undefined && patch.icon === undefined) fail(400, 'empty_patch', '没有要修改的内容', '给出 name 或 icon')
    if (patch.name !== undefined && ([...patch.name].length < 1 || [...patch.name].length > 40)) {
      fail(400, 'invalid_name', '名称需要 1–40 个字', '缩短或补全名称')
    }
    checkIcon(patch.icon)
    const before = snapshotOf(`app:${id}`)
    applyAppearance(id, patch.name, patch.icon)
    const change = record(actor, 'appearance', `app:${id}`, `修改 ${appName(id)} 的外观`, before, snapshotOf(`app:${id}`))
    announce('appearance', `app:${id}`, actor)
    return { change_id: change.id, result: requireApp(id) }
  })
}

function checkIcon(icon: AppearancePatch['icon']): void {
  if (icon?.glyph !== undefined && icon.glyph !== '' && [...icon.glyph].length !== 1) {
    fail(400, 'invalid_icon', 'glyph 只能是 1 个字符', 'glyph 取一个字或字母')
  }
  if (icon?.src && !iconRefKnown(icon.src, iconSlugs())) {
    fail(400, 'invalid_icon', `图标库里没有 ${icon.src.slice(4)}`, 'search with GET /api/iconlib?q=')
  }
}

/** Writes name / icon into the appearance override; an icon field set to "" clears it. */
function applyAppearance(id: string, name: string | undefined, icon: AppearancePatch['icon']): void {
  const o: AppearanceOverride = structuredClone(db.appearance[id] ?? {})
  if (name !== undefined) o.name = name
  if (icon) {
    o.icon = { ...o.icon }
    for (const k of ['src', 'dark', 'mono', 'glyph'] as const) {
      const v = icon[k]
      if (v === undefined) continue
      if (v === '') delete o.icon[k]
      else o.icon[k] = v
    }
  }
  db.appearance[id] = o
}

// ------------------------------------------------------------- V1 writes

const URL_HINT = 'use a full http(s) URL like http://192.168.1.10:8096/'
const INTEGRATION_HINT = 'do not put keys or tokens in the URL; keep them inside the app'

/** A write that does not create a change record: applied, saved, its events sent. */
function apply<T>(fn: () => T): T {
  return transact(false, () => ({ result: fn() })).result
}

const created = (data: unknown): Response =>
  new Response(JSON.stringify(data), { status: 201, headers: { 'Content-Type': 'application/json' } })

const integrationSecrets = new Map<string, string>()

const secretKey = (appId: string, name: string): string => `${appId}\x00${name}`

function hintOfSecret(raw: string): string {
  const r = Array.from(raw)
  if (r.length >= 6) return r.slice(0, 4).join('') + '…'
  return '••••'
}

/** Integrations as stored: empty url / note / none auth / secrets dropped. */
function cleanIntegrations(list: Integration[]): Integration[] {
  return list.map((i) => {
    const rawKind = i.kind?.trim().toLowerCase() ?? ''
    const kind = rawKind === '' || rawKind === 'api' ? '' : rawKind
    const out: Integration = { name: i.name.trim() }
    if (kind === 'cli' || kind === 'local') {
      out.kind = kind
      if (i.target?.trim()) out.target = i.target.trim()
      if (i.note) out.note = i.note
      return out
    }
    if (i.url) out.url = i.url
    if (i.note) out.note = i.note
    if (i.auth_kind && i.auth_kind !== 'none') {
      out.auth_kind = i.auth_kind
      if ((i.auth_kind === 'header' || i.auth_kind === 'query') && i.auth_name?.trim()) {
        out.auth_name = i.auth_name.trim()
      }
    }
    return out
  })
}

/** PUT /api/apps/{id}/meta. */
function setMeta(actor: string, id: string, body: AppMetaPatch & { dry_run?: boolean }): WriteOut<HomeApp> {
  const { dry_run, ...patch } = body
  return transact(dry_run === true, () => {
    const base = requireMockApp(id)
    const keys = (['name', 'description', 'url', 'local_url', 'remote_url', 'icon', 'widgets', 'integrations', 'preview_url', 'preview_orientation', 'service_unit'] as const).filter(
      (k) => patch[k] !== undefined,
    )
    if (keys.length === 0) fail(400, 'empty_patch', '没有要修改的内容', '至少给出一个字段')
    if (patch.name !== undefined && !validAppName(patch.name)) fail(400, 'invalid_argument', '名称需要 1–40 个字', '缩短或补全名称')
    if (patch.url !== undefined) {
      if (base.kind !== 'link') fail(409, 'app_kind_mismatch', `${id} 不是链接，不能设置打开地址`, 'url only applies to link apps')
      if (!validLinkUrl(patch.url)) fail(400, 'invalid_url', `地址 ${patch.url} 不合法`, URL_HINT)
    }
    if (patch.local_url !== undefined) {
      if (base.kind !== 'link' && base.kind !== 'builtin' && base.source !== 'discovered') fail(409, 'app_kind_mismatch', `${id} 不能修改局域网地址`, 'local_url only applies to link or discovered apps')
      const lu = patch.local_url.trim()
      if (lu !== '' && !validLinkUrl(lu)) fail(400, 'invalid_url', `地址 ${patch.local_url} 不合法`, URL_HINT)
    }
    if (patch.remote_url !== undefined) {
      if (base.kind !== 'link' && base.kind !== 'builtin' && base.source !== 'discovered') fail(409, 'app_kind_mismatch', `${id} 不能修改远程地址`, 'remote_url only applies to link or discovered apps')
      const ru = patch.remote_url.trim()
      if (ru !== '' && !validLinkUrl(ru)) fail(400, 'invalid_url', `地址 ${patch.remote_url} 不合法`, URL_HINT)
    }
    // The preview settings have their own rules (mock-widgets.ts).
    const preview = previewPatch(patch as unknown as Record<string, unknown>, id)
    if ('code' in preview) fail(400, preview.code, preview.message, preview.hint)
    const settings = preview as PreviewPatch
    if (patch.widgets !== undefined) {
      if (base.kind !== 'service' && base.kind !== 'static') {
        fail(409, 'app_kind_mismatch', `${id} 不能声明尺寸页面`, 'widgets only apply to service and static apps')
      }
      const we = widgetsError(patch.widgets)
      if (we) fail(we.code === 'widget_size_taken' ? 409 : 400, we.code, we.message, we.hint)
    }
    if (patch.integrations !== undefined) {
      if (actor.startsWith('agent:') && patch.integrations.some((it) => (it.key && it.key.trim() !== '') || it.clear_key)) {
        fail(403, 'param_not_agent_writable', 'agents cannot write or clear API secrets', 'ask the user to configure the API key in Hearth app settings')
      }
      const ie = integrationsError(patch.integrations)
      if (ie) fail(400, 'invalid_integration', ie, INTEGRATION_HINT)
    }
    checkIcon(patch.icon)
    const prevAddr = {
      url: base.url ?? '',
      local_url: base.local_url ?? '',
      remote_url: base.remote_url ?? '',
      preview_url: base.preview_url ?? '',
    }
    const before = snapshotOf(`app:${id}`)
    const oldName = appName(id)
    if (patch.name !== undefined || patch.icon) applyAppearance(id, patch.name?.trim(), patch.icon)
    if (patch.description !== undefined) base.description = patch.description || undefined
    if (patch.url !== undefined) base.url = patch.url
    if (patch.local_url !== undefined) base.local_url = patch.local_url.trim() || undefined
    if (patch.remote_url !== undefined) base.remote_url = patch.remote_url.trim() || undefined
    if (patch.widgets !== undefined) base.widgets = structuredClone(patch.widgets)
    if (patch.service_unit !== undefined) base.service_unit = patch.service_unit.trim() || undefined
    let secretsChanged = false
    if (patch.integrations !== undefined) {
      const cleaned = cleanIntegrations(patch.integrations)
      base.integrations = cleaned
      if (!dry_run) {
        const keepNames = new Set(cleaned.map((x) => x.name))
        for (const k of [...integrationSecrets.keys()]) {
          if (k.startsWith(`${id}\x00`) && !keepNames.has(k.slice(id.length + 1))) {
            integrationSecrets.delete(k)
            secretsChanged = true
          }
        }
        patch.integrations.forEach((raw, idx) => {
          const item = cleaned[idx]
          if (!item) return
          const sk = secretKey(id, item.name)
          const kind = item.auth_kind ?? 'none'
          if (raw.clear_key || kind === 'none') {
            if (integrationSecrets.delete(sk)) secretsChanged = true
          } else if (typeof raw.key === 'string' && raw.key.trim() !== '') {
            const nextVal = raw.key.trim()
            if (integrationSecrets.get(sk) !== nextVal) {
              integrationSecrets.set(sk, nextVal)
              secretsChanged = true
            }
          }
        })
      }
    }
    if (settings.preview_url !== undefined) base.preview_url = settings.preview_url
    if (settings.preview_orientation !== undefined) base.preview_orientation = settings.preview_orientation as StoredOrientation
    if (patch.widgets === undefined) {
      const nextAddr = {
        url: base.url ?? '',
        local_url: base.local_url ?? '',
        remote_url: base.remote_url ?? '',
        preview_url: base.preview_url ?? '',
      }
      syncMockEmbedWidgetsOnAddressChange(prevAddr, nextAddr, base.widgets)
    }
    const after = snapshotOf(`app:${id}`)
    if (JSON.stringify(before) === JSON.stringify(after)) {
      if (secretsChanged) {
        announce('app', `app:${id}`, actor)
        return { warnings: ['密钥已更新（不记入变更记录）'], result: requireApp(id) }
      }
      return { warnings: ['没有变化，未记录变更'], result: requireApp(id) }
    }
    const newName = appName(id)
    const summary = keys.length === 1 && keys[0] === 'name' ? `把 ${oldName} 改名为 ${newName}` : `修改 ${newName} 的信息`
    const change = record(actor, 'app', `app:${id}`, summary, before, after)
    announce('app', `app:${id}`, actor)
    return { change_id: change.id, result: requireApp(id) }
  })
}

const idTaken = (id: string): boolean => db.apps.some((a) => a.id === id) || db.deleted_ids.includes(id)

type MockAddrFields = { url: string; local_url: string; remote_url: string; preview_url: string }

function parseHttpUrl(raw: string): URL | null {
  const s = raw.trim()
  if (!s || !validLinkUrl(s)) return null
  try {
    const u = new URL(s)
    return u.protocol === 'http:' || u.protocol === 'https:' ? u : null
  } catch {
    return null
  }
}

function sameHttpUrl(a: string, b: string): boolean {
  const ua = parseHttpUrl(a)
  const ub = parseHttpUrl(b)
  return (
    ua !== null &&
    ub !== null &&
    ua.origin === ub.origin &&
    (ua.pathname || '/') === (ub.pathname || '/') &&
    ua.search === ub.search &&
    ua.hash === ub.hash
  )
}

function sameHttpOrigin(a: string, b: string): boolean {
  const ua = parseHttpUrl(a)
  const ub = parseHttpUrl(b)
  return ua !== null && ub !== null && ua.origin === ub.origin
}

function rewriteHttpOrigin(raw: string, targetOriginUrl: string): string | null {
  const u = parseHttpUrl(raw)
  const t = parseHttpUrl(targetOriginUrl)
  if (!u || !t) return null
  return `${t.origin}${u.pathname}${u.search}${u.hash}`
}

function mockDefaultEmbedUrl(a: MockAddrFields): string {
  const pv = parseHttpUrl(a.preview_url)
  if (pv) return pv.href
  const lu = parseHttpUrl(a.local_url)
  if (lu) {
    if ((lu.pathname === '' || lu.pathname === '/') && lu.search === '' && lu.hash === '') {
      const mu = parseHttpUrl(a.url)
      if (mu && ((mu.pathname !== '' && mu.pathname !== '/') || mu.search !== '' || mu.hash !== '')) {
        return `${lu.origin}${mu.pathname}${mu.search}${mu.hash}`
      }
    }
    return lu.href
  }
  return parseHttpUrl(a.url)?.href ?? parseHttpUrl(a.remote_url)?.href ?? ''
}

function syncMockEmbedWidgetsOnAddressChange(prev: MockAddrFields, next: MockAddrFields, widgets: WidgetDecl[]): void {
  const urlChanged = prev.url !== next.url
  const localChanged = prev.local_url !== next.local_url
  const remoteChanged = prev.remote_url !== next.remote_url
  const previewChanged = prev.preview_url !== next.preview_url
  if (!urlChanged && !localChanged && !remoteChanged && !previewChanged) return

  const oldDefault = mockDefaultEmbedUrl(prev)
  const newDefault = mockDefaultEmbedUrl(next)
  const firstHttp = (...cs: string[]): string => cs.find((c) => parseHttpUrl(c) !== null)?.trim() ?? ''
  const pairs: Array<{ oldAddr: string; target: string }> = []
  if (previewChanged && parseHttpUrl(prev.preview_url) && !next.preview_url.trim().startsWith('/w/')) {
    const t = next.preview_url.trim() || newDefault
    if (parseHttpUrl(t)) pairs.push({ oldAddr: prev.preview_url, target: t })
  }
  if (localChanged && parseHttpUrl(prev.local_url)) {
    const t = firstHttp(next.local_url, newDefault)
    if (t) pairs.push({ oldAddr: prev.local_url, target: t })
  }
  if (urlChanged && parseHttpUrl(prev.url)) {
    const t = firstHttp(next.url, newDefault)
    if (t) pairs.push({ oldAddr: prev.url, target: t })
  }
  if (remoteChanged && parseHttpUrl(prev.remote_url)) {
    const t = firstHttp(next.remote_url, newDefault)
    if (t) pairs.push({ oldAddr: prev.remote_url, target: t })
  }
  const appAddrChanged = urlChanged || localChanged || remoteChanged
  for (const w of widgets) {
    if ((w.source ?? 'page') !== 'embed' || !w.embed) continue
    let nextUrl = w.embed.url
    let nextRemote = w.embed.remote_url ?? ''
    if (appAddrChanged && oldDefault && newDefault && !sameHttpUrl(oldDefault, newDefault) && sameHttpUrl(w.embed.url, oldDefault)) {
      nextUrl = newDefault
    } else {
      for (const p of pairs) {
        if (sameHttpUrl(w.embed.url, p.oldAddr)) {
          nextUrl = p.target
          break
        }
        if (sameHttpOrigin(w.embed.url, p.oldAddr)) {
          const rewritten = rewriteHttpOrigin(w.embed.url, p.target)
          if (rewritten) {
            nextUrl = rewritten
            break
          }
        }
      }
    }
    if (nextRemote && remoteChanged && parseHttpUrl(prev.remote_url)) {
      if (sameHttpUrl(nextRemote, prev.remote_url)) {
        nextRemote = next.remote_url.trim()
      } else if (sameHttpOrigin(nextRemote, prev.remote_url)) {
        nextRemote = rewriteHttpOrigin(nextRemote, next.remote_url) ?? ''
      }
    }
    if (parseHttpUrl(nextUrl) && (nextRemote === '' || parseHttpUrl(nextRemote))) {
      w.embed.url = nextUrl
      if (nextRemote) w.embed.remote_url = nextRemote
      else delete w.embed.remote_url
    }
  }
}

/** POST /api/apps/quick-link. */
function quickAddLink(owner: string, req: { url?: string }): HomeApp {
  const raw = (req.url ?? '').trim()
  let norm = raw
  if (norm !== '' && !norm.includes('://')) {
    const cut = norm.search(/[/?#]/)
    const auth = cut >= 0 ? norm.slice(0, cut) : norm
    const host = auth.startsWith('[') ? auth.slice(1, auth.indexOf(']')) : auth.split(':')[0]
    const isLan =
      host === 'localhost' ||
      host === '127.0.0.1' ||
      host.startsWith('192.168.') ||
      host.startsWith('10.') ||
      host.endsWith('.local') ||
      host.endsWith('.lan') ||
      !host.includes('.')
    norm = (isLan ? 'http://' : 'https://') + norm
  }
  if (!validLinkUrl(norm)) fail(400, 'invalid_url', `地址 ${raw} 不合法`, URL_HINT)
  const u = new URL(norm)
  const host = u.hostname.replace(/^www\./i, '')
  const isLan =
    !host.endsWith('.ts.net') &&
    !/^100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\./.test(host) &&
    (host === 'localhost' ||
      host === '127.0.0.1' ||
      host.startsWith('192.168.') ||
      host.startsWith('10.') ||
      /^172\.(1[6-9]|2\d|3[01])\./.test(host) ||
      host.endsWith('.local') ||
      host.endsWith('.lan') ||
      !host.includes('.'))
  const parts = host.split('.')
  const stem = parts.length === 2 && parts[0].length >= 2 ? parts[0][0].toUpperCase() + parts[0].slice(1) : host
  const name = u.port && !['80', '443'].includes(u.port) ? `${stem}:${u.port}` : stem
  return addLink(owner, {
    name,
    url: norm,
    ...(isLan ? { local_url: norm } : { remote_url: norm }),
  })
}

/** POST /api/apps/link. */
function addLink(owner: string, req: Partial<NewLinkApp>): HomeApp {
  return apply(() => {
    if (!validAppName(req.name)) fail(400, 'invalid_argument', '名称需要 1–40 个字', 'pass a name of 1–40 characters')
    if (!validLinkUrl(req.url)) fail(400, 'invalid_url', `地址 ${String(req.url ?? '')} 不合法`, URL_HINT)
    if (req.icon && !iconRefKnown(req.icon, iconSlugs())) fail(400, 'invalid_icon', `图标库里没有 ${req.icon.slice(4)}`, 'search with GET /api/iconlib?q=')
    const name = (req.name as string).trim()
    const id = newAppId(name, idTaken, randomLinkId)
    const glyph = glyphFor(name, [...name][0])
    const base: IconMeta = { type: 'glyph', glyph }
    db.apps.push({
      id,
      name,
      description: req.description || undefined,
      url: req.url,
      icon: req.icon ? iconFromRef(base, req.icon) : base,
      kind: 'link',
      source: 'manual',
      widgets: [],
      integrations: [],
      service_unit: req.service_unit?.trim() || undefined,
      owner,
      created_at: Date.now(),
    })
    queue('apps.changed', {})
    return requireApp(id)
  })
}

function portOf(url: string | undefined): number | undefined {
  if (!url) return undefined
  try {
    const u = new URL(url)
    return u.port ? Number(u.port) : u.protocol === 'https:' ? 443 : 80
  } catch {
    return undefined
  }
}

/** POST /api/apps/{id}/expose (mock exposure handler). */
function exposeApp(id: string): HomeApp {
  return apply(() => {
    const a = requireMockApp(id)
    if (!canExpose(a)) {
      const why = a.remote_url ? `already exposed at ${a.remote_url}` : a.kind === 'link' ? 'this link has no local 127.0.0.1 target' : `${a.kind} apps cannot be exposed here`
      fail(409, 'not_exposable', `${a.name} 不能暴露到 tailnet`, why)
    }
    const port = portOf(a.local_url) ?? 8443
    const nextRemote = `https://${HOSTNAME}.${REMOTE_HOST}:${port}/`
    const prevRemote = (a.remote_url ?? '').trim()
    if (prevRemote.toLowerCase().startsWith('http://') && prevRemote !== nextRemote) {
      const alts = [...(a.alt_urls ?? [])]
      if (!alts.includes(prevRemote)) alts.push(prevRemote)
      a.alt_urls = alts
    }
    a.remote_url = nextRemote
    // Asked for a tailnet address here and now: no longer one that is left out.
    a.no_expose = undefined
    a.managed_expose = true
    if (!a.notify_hint) {
      a.notify_hint = newNotifyKey().slice(0, 4)
    }
    queue('apps.changed', {})
    return requireApp(id)
  })
}

/** DELETE /api/apps/{id}/expose: Hearth's entry goes and the app forgets its tailnet address; from then on it is left out. */
function unexposeApp(id: string): HomeApp {
  return apply(() => {
    const a = requireMockApp(id)
    if (a.kind === 'builtin') fail(409, 'not_exposable', `${a.name} 是官方应用，由 Hearth 自己的地址提供`, 'official apps follow Hearth\'s own address')
    if (!a.remote_url) fail(404, 'not_exposed', `${a.name} 没有 tailnet 地址`, 'nothing to take away')
    a.remote_url = undefined
    a.managed_expose = undefined
    a.no_expose = a.kind === 'service' || a.kind === 'static' ? true : undefined
    queue('apps.changed', {})
    return requireApp(id)
  })
}

function muteApp(id: string, until: unknown): HomeApp {
  return apply(() => {
    const a = requireMockApp(id)
    if (until !== null && (typeof until !== 'number' || !Number.isFinite(until))) {
      fail(400, 'invalid_argument', 'until 必须是毫秒时间戳或 null', 'pass {"until": <ms>} or {"until": null}')
    }
    a.muted_until = until === null ? undefined : (until as number)
    queue('apps.changed', {})
    return requireApp(id)
  })
}

function rotateKey(id: string): { notify_key: string } {
  return apply(() => {
    const a = requireMockApp(id)
    const key = newNotifyKey()
    a.notify_hint = key.slice(0, 4)
    queue('apps.changed', {})
    return { notify_key: key }
  })
}

const latestId = (): number => db.notifications.reduce((m, n) => Math.max(m, n.id), 0)

function announceNotifications(): void {
  queue('notifications.changed', { latest_id: latestId(), unread: unreadCount(db) })
}

/** Adds a notification the way the server pipeline would: muted apps are not delivered, failures are not simulated. Any outlet configured counts as delivered, a Bark device or a Web Push subscription alike. */
function pushNotification(appId: string | undefined, title: string, body: string, bypass = false): StoredNotification {
  const a = appId ? db.apps.find((x) => x.id === appId) : undefined
  const muted = !bypass && a?.muted_until !== undefined && a.muted_until > Date.now()
  const n: StoredNotification = {
    id: latestId() + 1,
    app_id: a?.id,
    app_name: a ? appName(a.id) : undefined,
    title,
    body,
    url: openUrlOf(a),
    level: 'active',
    requested_level: 'active',
    dnd_applied: false,
    muted,
    delivery: muted ? 'muted' : outletConfigured() ? 'delivered' : 'none',
    created_at: Date.now(),
  }
  if (n.delivery === 'delivered') n.via = outletNames()
  db.notifications.push(n)
  if (db.notifications.length > 200) db.notifications.splice(0, db.notifications.length - 200)
  announceNotifications()
  return n
}

const outletConfigured = (): boolean => db.devices.length > 0 || pushConfigured()

/** The names of every outlet, Bark devices first, as a result lists its deliveries. */
const outletNames = (): string[] => [...db.devices.map((d) => d.name), ...pushInfo().subscriptions.map((s) => s.name)]

const noOutlet = (): never =>
  fail(503, 'no_outlet_configured', 'no Web Push subscription and no Bark device is configured, so there is nowhere to deliver', '在 设置 › 通知 打开 Web Push 或添加 Bark 设备')

/** POST /api/apps/{id}/notify-test: bypasses DND and mute, to every outlet there is. */
function notifyTest(id: string): NotifyResult {
  return apply(() => {
    requireMockApp(id)
    if (!outletConfigured()) noOutlet()
    const n = pushNotification(id, '测试通知', `来自 Hearth 的测试通知 · ${appName(id)}`, true)
    return {
      id: n.id,
      app_id: id,
      requested_level: n.requested_level,
      level: n.level,
      dnd_applied: false,
      url: n.url,
      deliveries: outletNames().map((device) => ({ device, status: 'ok' as const, attempts: 1 })),
      muted: false,
    }
  })
}

/** The apps under「已删除」, the most recent first. */
function trash(): NonNullable<V1Data['deleted_apps']> {
  if (!db.deleted_apps) db.deleted_apps = []
  return db.deleted_apps
}

/** A deleted app as「已删除」lists it: the home-screen shape without an access port, and when it was deleted. */
function deletedView(t: NonNullable<V1Data['deleted_apps']>[number]): DeletedApp {
  const view = homeAppView(t.app, 0, t.app.icon, t.app.name)
  const { lan_port: _port, ...rest } = view
  return { ...rest, deleted_at: t.deleted_at }
}

/** An app leaves the live list for 已删除; its candidates stay linked, so they leave 发现 with it. */
function moveToTrash(a: MockApp): void {
  db.apps = db.apps.filter((x) => x.id !== a.id)
  db.deleted_ids.push(a.id)
  trash().unshift({ app: a, deleted_at: Date.now() })
  queue('apps.changed', {})
  if (db.candidates.some((c) => c.app_id === a.id)) queue('candidates.changed', { count: db.candidates.length })
}

/** Takes an app out of 已删除, where it was; undefined when it is not there. */
function takeFromTrash(id: string): MockApp | undefined {
  const t = trash().find((x) => x.app.id === id)
  if (!t) return undefined
  db.deleted_apps = trash().filter((x) => x !== t)
  return t.app
}

/** An app comes back from 已删除 exactly as it was. */
function restoreApp(id: string): HomeApp {
  return apply(() => {
    const a = takeFromTrash(id) ?? appNotFound(id)
    db.apps.push(a)
    queue('apps.changed', {})
    queue('candidates.changed', { count: db.candidates.length })
    return requireApp(id)
  })
}

/** DELETE /api/apps/{id}: moves the app under 已删除 and keeps its candidates. */
function deleteApp(id: string): { app: HomeApp } {
  return apply(() => {
    const a = requireMockApp(id)
    const view = requireApp(id)
    for (const k of [...integrationSecrets.keys()]) {
      if (k.startsWith(`${id}\x00`)) integrationSecrets.delete(k)
    }
    moveToTrash(a)
    return { app: view }
  })
}

// ----------------------------------------------------------- discovery

/** GET /api/candidates: a candidate linked to a deleted app is under 已删除 with it. */
function candidateList() {
  return db.candidates.filter((c) => !c.app_id || alive(c.app_id)).sort((a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0))
}

/** The link app a candidate becomes, adopted or deleted. */
function appFromCandidate(c: Candidate, owner: string): MockApp {
  const id = newAppId(c.name, idTaken, () => `app-${c.port}`)
  return {
    id,
    name: c.name,
    url: c.url,
    local_url: c.local_url,
    remote_url: c.remote_url,
    alt_urls: c.alt_urls ? [...c.alt_urls] : undefined,
    icon: c.icon,
    kind: 'link',
    source: 'discovered',
    widgets: [],
    integrations: [],
    container: c.container,
    image: c.image,
    process: c.process,
    owner,
    created_at: Date.now(),
  }
}

function adopt(owner: string, cid: string): HomeApp {
  return apply(() => {
    const c = db.candidates.find((x) => x.id === cid) ?? fail(404, 'candidate_not_found', `没有候选 ${cid}`, 'call candidates_list (or hearth discover list)')
    if (c.app_id && alive(c.app_id)) fail(409, 'candidate_adopted', `${c.name} 已经添加过`, `already added as app "${c.app_id}"`)
    // The app was deleted: adopting the service again brings it back as it was.
    const back = c.app_id ? takeFromTrash(c.app_id) : undefined
    const a = back ?? appFromCandidate(c, owner)
    db.apps.push(a)
    c.app_id = a.id
    c.other = undefined
    queue('apps.changed', {})
    queue('candidates.changed', { count: db.candidates.length })
    return requireApp(a.id)
  })
}

function setCandidateOther(cid: string, other: boolean): Candidate {
  return apply(() => {
    const c = db.candidates.find((x) => x.id === cid) ?? fail(404, 'candidate_not_found', `没有候选 ${cid}`, 'call candidates_list (or hearth discover list)')
    c.other = other || undefined
    queue('candidates.changed', { count: db.candidates.length })
    return { ...c }
  })
}

/** DELETE /api/candidates/{id}: the app it would have become is stored under 已删除 and linked to it. */
function deleteCandidate(cid: string): DeletedApp {
  return apply(() => {
    const c = db.candidates.find((x) => x.id === cid) ?? fail(404, 'candidate_not_found', `没有候选 ${cid}`, 'call candidates_list (or hearth discover list)')
    if (c.app_id && alive(c.app_id)) fail(409, 'candidate_adopted', `${c.name} 已经添加过`, `delete the app "${c.app_id}" instead`)
    if (c.app_id) fail(409, 'candidate_deleted', `${c.name} 已删除`, `restore the app "${c.app_id}" to find it again`)
    const a = appFromCandidate(c, 'user')
    c.app_id = a.id
    db.deleted_ids.push(a.id)
    const t = { app: a, deleted_at: Date.now() }
    trash().unshift(t)
    queue('apps.changed', {})
    queue('candidates.changed', { count: db.candidates.length })
    return deletedView(t)
  })
}

const SCAN_MS = 1200

async function scan(): Promise<{ scanned_at: number; candidates: ReturnType<typeof candidateList> }> {
  await new Promise((r) => setTimeout(r, SCAN_MS))
  return apply(() => {
    const now = Date.now()
    if (db.scans++ === 0 && !db.candidates.some((c) => c.id === 'docker:calibre-web:8083')) db.candidates.push(scanExtra(now, candidateIcon))
    for (const c of db.candidates) c.last_seen = now
    queue('candidates.changed', { count: db.candidates.length })
    return { scanned_at: now, candidates: candidateList() }
  })
}

// ------------------------------------------------------ notify settings

function markSeen(upTo: unknown) {
  return apply(() => {
    if (typeof upTo !== 'number') fail(400, 'invalid_argument', 'up_to_id 必须是数字', 'pass {"up_to_id": <id>}')
    const next = Math.max(db.seen_id, Math.min(upTo as number, latestId()))
    if (next !== db.seen_id) {
      db.seen_id = next
      announceNotifications()
    }
    return { seen_id: db.seen_id, unread: unreadCount(db) }
  })
}

function addDevice(d: Partial<NewBarkDevice>) {
  return apply(() => {
    if (typeof d.name !== 'string' || !/^[a-z0-9][a-z0-9-]{0,62}$/.test(d.name)) {
      fail(400, 'invalid_argument', `设备名 ${String(d.name ?? '')} 不合法`, 'use lowercase letters, digits and -, e.g. iphone')
    }
    const key = typeof d.key === 'string' ? d.key.trim() : ''
    if (key.length < 6 || /[\s/:]/.test(key)) fail(400, 'invalid_argument', '设备 key 不合法', 'pass only the part after api.day.app/ in the Bark app')
    const server = d.server?.trim() || 'https://api.day.app'
    if (!validLinkUrl(server)) fail(400, 'invalid_argument', `服务器 ${server} 不合法`, 'pass a full http(s) URL')
    const device = { name: d.name as string, server: server.replace(/\/+$/, ''), key_hint: key.slice(0, 4) }
    db.devices = [...db.devices.filter((x) => x.name !== device.name), device]
    return device
  })
}

function removeDevice(name: string) {
  return apply(() => {
    if (!db.devices.some((d) => d.name === name)) fail(404, 'not_found', `没有设备 ${name}`, 'list devices with GET /api/notify/devices')
    db.devices = db.devices.filter((d) => d.name !== name)
    return {}
  })
}

/** The Bark device of that name, or the error the server answers for a name it does not know. */
function requireDevice(name: string): { name: string } {
  const device = db.devices.find((d) => d.name === name)
  if (!device) return fail(404, 'not_found', `没有设备 ${name}`, 'list devices with GET /api/notify/devices')
  return device
}

/** GET /api/notify/dnd: a list of windows with what waits for the summary, as the server answers; stageDndShape('single') makes it the one window of an older server. */
function dndView(): DndState {
  const first = db.dnd
  const windows = db.dnd_windows ?? [{ start: first.start, end: first.end }]
  if (db.dnd_multi === false) return { enabled: first.enabled, start: windows[0].start, end: windows[0].end }
  return { ...multiDnd(first.enabled, windows), silenced_count: silencedCount(db) }
}

/**
 * PUT /api/notify/dnd. Either shape is taken, as the server takes both, and
 * it is checked the way the server checks: one to twelve windows, each with
 * both times, none exactly the same as another. The single one is a list of
 * one window.
 */
function setDnd(d: unknown): DndState {
  return apply(() => {
    const multi = dndShape(d) === 'multi'
    const record = (d ?? {}) as Partial<DND> & { windows?: unknown }
    if (multi && (record.start !== undefined || record.end !== undefined)) {
      fail(400, 'invalid_argument', '免打扰设置不合法：时段列表与单个时段的写法不能同时给', 'send windows, or start and end for one window, not both')
    }
    if (typeof record.enabled !== 'boolean') {
      fail(400, 'invalid_argument', '免打扰设置不合法', 'pass {"enabled": true, "windows": [{"start": "HH:MM", "end": "HH:MM"}]}')
    }
    const enabled: boolean = record.enabled
    const given: { start?: unknown; end?: unknown }[] = multi ? (toWindows(d as DndState) as { start?: unknown; end?: unknown }[]) : [{ start: record.start, end: record.end }]
    const problem = given.length > DND_MAX_WINDOWS ? `最多 ${DND_MAX_WINDOWS} 个时段` : windowsProblem(given as DndWindow[])
    if (problem) fail(400, 'invalid_argument', `免打扰时段不合法：${problem}`, 'fix the windows and send the list again')
    const windows = (given as DndWindow[]).map((w) => ({ start: w.start, end: w.end }))
    db.dnd_windows = windows
    db.dnd = { enabled, start: windows[0].start, end: windows[0].end }
    // The server keeps one shape, the list, and answers in it; only the older server that stageDndShape('single') stages answers with the single one.
    if (db.dnd_multi === false) return { ...db.dnd }
    return { ...multiDnd(enabled, windows), silenced_count: silencedCount(db) }
  })
}

/** Makes /api/notify/dnd answer with one window (single), as an older server does, or with the list (multi), which is the server's shape and the default. Also __hearthMock.dndShape. */
export function stageDndShape(kind: 'single' | 'multi'): void {
  db.dnd_multi = kind === 'multi'
  if (!db.dnd_windows) db.dnd_windows = [{ start: db.dnd.start, end: db.dnd.end }]
  saveDB()
}

// ------------------------------------------------------------- settings

function settingsNow() {
  return settingsView(db, mockFaviconHref(db.settings.favicon))
}

/** PUT /api/settings. */
function setSettings(actor: string, body: SettingsPatch & { dry_run?: boolean }) {
  const { dry_run, ...patch } = body
  return transact(dry_run === true, () => {
    if (patch.display_name === undefined && patch.favicon === undefined && patch.locale === undefined) {
      fail(400, 'empty_patch', '没有要修改的设置', '给出 display_name、favicon 或 locale')
    }
    if (patch.display_name !== undefined && (typeof patch.display_name !== 'string' || [...patch.display_name.trim()].length > 40)) {
      fail(400, 'invalid_settings', '主屏名称最多 40 个字', 'display name must be at most 40 characters')
    }
    if (patch.favicon !== undefined && (typeof patch.favicon !== 'string' || !iconRefKnown(patch.favicon, iconSlugs()))) {
      fail(400, 'invalid_icon', `图标库里没有 ${String(patch.favicon).slice(4)}`, 'search with GET /api/iconlib?q=')
    }
    if (patch.locale !== undefined && !['auto', 'zh-CN', 'en', 'ja'].includes(patch.locale)) {
      fail(400, 'invalid_locale', '不支持的语言设置', 'use auto, zh-CN, or en')
    }
    const before = snapshotOf('settings') as { display_name: string; favicon: string; locale?: string }
    const next = {
      display_name: patch.display_name !== undefined ? patch.display_name.trim() : before.display_name,
      favicon: patch.favicon !== undefined ? patch.favicon : before.favicon,
      locale: patch.locale !== undefined ? patch.locale : (before.locale ?? 'auto'),
    }
    if (JSON.stringify(before) === JSON.stringify(next)) return { warnings: ['没有变化，未记录变更'], result: settingsNow() }
    const nameChanged = next.display_name !== before.display_name
    const iconChanged = next.favicon !== before.favicon
    const localeChanged = next.locale !== (before.locale ?? 'auto')
    db.settings = { ...next, version: db.settings.version + 1 }
    const en = getLocale() === 'en'
    const summary =
      nameChanged && !iconChanged && !localeChanged
        ? (en ? `Renamed home to ${next.display_name || HOSTNAME}` : `主屏名称改为 ${next.display_name || HOSTNAME}`)
        : iconChanged && !nameChanged && !localeChanged
          ? (en ? 'Changed Favicon' : '更换 Favicon')
          : localeChanged && !nameChanged && !iconChanged
            ? (en ? `Language set to ${next.locale}` : `语言设为 ${next.locale}`)
            : (en ? 'Updated home settings' : '修改主屏设置')
    const change = record(actor, 'settings', 'settings', summary, before, snapshotOf('settings'))
    announce('settings', 'settings', actor)
    return { change_id: change.id, result: settingsNow() }
  })
}

// ------------------------------------------------------------------ changes

function changeList(limit: number, target: string | null): Change[] {
  const recs = db.changes.filter((r) => !target || r.change.target === target)
  return recs
    .slice()
    .reverse()
    .slice(0, limit)
    .map((r) => ({ ...r.change }))
}

function revert(actor: string, changeId: string, cascade: boolean): WriteOut<Change> {
  return transact(false, () => {
    const rec = db.changes.find((r) => r.change.id === changeId) ?? fail(404, 'change_not_found', `没有变更 ${changeId}`, '用 change list 查看')
    if (rec.change.reverted_by) fail(409, 'already_reverted', '该变更已被还原', '不需要再还原')
    const target = rec.change.target
    const later = db.changes.filter((r) => r.change.target === target && r.seq > rec.seq)
    if (later.length > 0 && !cascade) {
      fail(409, 'revert_conflict', `之后还有 ${later.length} 条变更`, `最近一条：${later[later.length - 1].change.summary}。带 cascade 同时撤销之后的全部变更`)
    }
    const current = snapshotOf(target)
    restoreState(target, rec.before)
    const summary = `还原：${rec.change.summary}`
    const change = record(actor, rec.change.kind, target, summary, current, snapshotOf(target), rec.change.id)
    const marked = [rec, ...later]
    for (const r of marked) if (!r.change.reverted_by) r.change.reverted_by = change.id
    if (rec.change.revert_of) {
      // Reverting a revert is a redo: the original change is live again.
      const orig = db.changes.find((r) => r.change.id === rec.change.revert_of)
      if (orig) delete orig.change.reverted_by
    }
    announce(rec.change.kind, target, actor)
    return { change_id: change.id, result: { ...change } }
  })
}

// ------------------------------------------------------------------ context

/** Where the running hearth serve takes notifications: the CLI's default listen address. */
const NOTIFY_ENDPOINT = 'http://127.0.0.1:7700/api/notify'
/** The curl an app copies to send its first notification (the server's template). */
const notifyExample = (endpoint: string): string =>
  `curl -s -X POST ${endpoint} -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" -H "Content-Type: application/json" -d '{"title":"标题","body":"内容","level":"active"}'`

/** GET /api/apps/{id}/context: one position per block plus the agent prompt. */
function appContext(id: string): AppContext {
  const base = requireMockApp(id)
  const app = requireApp(id)
  const layouts: AppPosition[] = []
  for (const lid of LAYOUT_IDS) {
    const e = effective(lid)
    let placed = false
    e.items.forEach((it, index) => {
      if (it.app_id !== id) return
      layouts.push({ layout_id: lid, key: it.key, hidden: false, index, size: it.size })
      placed = true
    })
    if (!placed) layouts.push({ layout_id: lid, hidden: true, index: -1 })
  }
  const widgetReports = appWidgetReports(base)
  const integrations = base.integrations.map((it) => {
    const sec = integrationSecrets.get(secretKey(id, it.name))
    return sec ? { ...it, key_hint: hintOfSecret(sec) } : { ...it }
  })
  // The prompt is the server's short adapt text, mirrored in mock-v1.ts and
  // pinned against its contract fixture.
  const prompt = agentPromptText(id, app.name, 'adapt')
  const remotePort = portOf(app.remote_url)
  return {
    app,
    workdir: base.workdir,
    owner: base.owner,
    layouts,
    widgets: app.widgets.map((w) => w.name),
    prompt,
    created_at: base.created_at,
    integrations,
    // Where the running hearth serve takes notifications; only an app with a notify key gets it.
    notify: {
      key_hint: base.notify_hint,
      muted_until: base.muted_until,
      endpoint: base.notify_hint ? NOTIFY_ENDPOINT : undefined,
      example: base.notify_hint ? notifyExample(NOTIFY_ENDPOINT) : undefined,
    },
    exposure: app.kind !== 'link' && app.remote_url && remotePort ? { remote_url: app.remote_url, remote_port: remotePort, managed: true } : null,
    static_version: base.static_version,
    health_checked_at: base.health_checked_at,
    can_expose: canExpose(base),
    widget_reports: widgetReports,
    preview: previewStateOf(app),
  }
}

function uiSpec(): UISpec {
  return {
    version: 'm3.1',
    sizes: { icon: [1, 1], s: [2, 2], m: [4, 2], l: [4, 4], xl: [6, 4] },
    phone_degrade: { xl: 'l' },
    grids: GRIDS,
    layout_model:
      '有序列表；位置由装箱推导，不存储。各屏幕的网格：桌面横向 12 列 × 6 行分带（桌面纵向 12 列）；' +
      '平板横屏用 desktop-horizontal，竖屏用 desktop-vertical 但按 8 列装箱；' +
      '手机竖屏 phone-vertical 4 列，手机横屏 phone-horizontal 8 列 × 4 行分带。' +
      '同一份布局在不同屏幕上列数不同，给位置时用 index / before / after，不要依赖列数。',
    theme: {
      card: ['raised', 'outline', 'tonal'],
      radius: [8, 32],
      gap: [8, 24],
      mode: ['light', 'dark', 'night', 'system'],
      icons: ['color', 'mono'],
      flow: ['horizontal', 'vertical'],
    },
    agent_writable: [...AGENT_PARAMS],
    palettes: paletteInfos(db.palettes),
    limits: { neutral_chroma_max: 0.02, accent_chroma_max: 0.2, contrast_text_min: 4.5, contrast_ui_min: 3 },
    tools: { m3: ['ui_spec', 'app_context', 'layout_get', 'theme_get'], m5: ['widget_define', 'ui_audit'] },
    docs: 'hearth agent-docs',
  }
}

// ------------------------------------------------------------------- routes

type Handler = (m: RegExpMatchArray, url: URL, body: Record<string, unknown>) => unknown

const param = (m: RegExpMatchArray): string => decodeURIComponent(m[1])

/** An integer query parameter, clamped to [1, max]; absent or bad gives def. */
function limitParam(url: URL, def: number, max: number): number {
  const n = Number(url.searchParams.get('limit'))
  return Number.isInteger(n) && n > 0 ? Math.min(n, max) : def
}

/** What the snapshot routes lend mock-snapshots.ts: the db and this file's readers and writers. */
const snapshotHost = (): SnapshotHost => ({ db, effective, appName, tokens: tokensFor, snapshotOf, record, announce, queue, fail })

/** What the network routes lend mock-network.ts: the apps and this file's error. */
const networkHost = (): NetworkHost => ({
  apps: () => db.apps.map((a) => ({ ...requireApp(a.id), noExpose: a.no_expose === true, managedExpose: a.managed_expose === true })),
  rawApp: (id) => db.apps.find((a) => a.id === id),
  fail,
})

const ROUTES: { method: string; re: RegExp; run: Handler }[] = [
  {
    method: 'GET',
    re: /^\/api\/system\/info$/,
    run: () => ({ hostname: HOSTNAME, version: 'mock', display_name: db.settings.display_name || HOSTNAME }),
  },
  {
    method: 'GET',
    re: /^\/api\/agent\/connect$/,
    run: () => agentConnectView(db.settings.display_name || HOSTNAME),
  },
  { method: 'GET', re: /^\/api\/ui\/spec$/, run: () => uiSpec() },
  { method: 'GET', re: /^\/api\/ui\/apps$/, run: () => db.apps.map((a) => requireApp(a.id)) },
  {
    method: 'GET',
    re: /^\/api\/apps\/([^/]+)\/context$/,
    run: (m, url) => {
      const ctx = appContext(decodeURIComponent(m[1]))
      return url.searchParams.get('format') === 'prompt' ? new Response(ctx.prompt, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } }) : ctx
    },
  },
  {
    method: 'GET',
    re: /^\/api\/apps\/([^/]+)\/agent-prompt$/,
    run: (m, url) => {
      const app = requireApp(decodeURIComponent(m[1]))
      const task = (url.searchParams.get('task') ?? 'adapt') as 'widget' | 'preview' | 'adapt' | 'icon'
      if (task !== 'widget' && task !== 'preview' && task !== 'adapt' && task !== 'icon') {
        fail(400, 'invalid_argument', `unknown task ${task}`, 'use one of widget, preview, adapt, icon')
      }
      const iconSummary =
        app.icon.type === 'emoji' && app.icon.emoji
          ? `Emoji ${app.icon.emoji}`
          : app.icon.type === 'builtin'
            ? '官方内置'
            : app.icon.type === 'image' && app.icon.src
              ? app.icon.src.startsWith('data:image/')
                ? '已上传自定义图片'
                : app.icon.src.startsWith('/api/iconlib/')
                  ? `图标库 lib:${app.icon.src.slice('/api/iconlib/'.length)}`
                  : `图片地址 ${app.icon.src}`
              : `默认首字「${app.icon.glyph.char}」`
      const text = agentPromptText(app.id, app.name, task, url.searchParams.get('size') ?? undefined, {
        kind: app.kind,
        iconSummary,
        description: app.description,
      })
      return new Response(text, { headers: { 'Content-Type': 'text/plain; charset=utf-8' } })
    },
  },
  {
    method: 'PUT',
    re: /^\/api\/apps\/([^/]+)\/appearance$/,
    run: (m, _u, body) => setAppearance('user', decodeURIComponent(m[1]), body as AppearancePatch),
  },
  {
    method: 'GET',
    re: /^\/api\/apps\/([^/]+)\/icon$/,
    run: () => fail(404, 'icon_not_found', '该应用没有图片图标', '使用首字图标，或用 app appearance 设置 icon'),
  },
  {
    method: 'GET',
    re: /^\/api\/layouts\/([^/]+)$/,
    run: (m) => {
      lastLayoutId = layoutId(m[1])
      return layoutView(lastLayoutId)
    },
  },
  { method: 'PUT', re: /^\/api\/layouts\/([^/]+)$/, run: (m, _u, body) => saveLayout(layoutId(m[1]), 'user', body as unknown as SaveLayoutReq) },
  { method: 'POST', re: /^\/api\/layouts\/([^/]+)\/ops$/, run: (m, _u, body) => layoutOp(layoutId(m[1]), 'user', body as unknown as LayoutOp) },
  { method: 'GET', re: /^\/api\/theme$/, run: () => themeView() },
  { method: 'PUT', re: /^\/api\/theme$/, run: (_m, _u, body) => setTheme('user', body as ThemePatch) },
  { method: 'PUT', re: /^\/api\/palettes\/([^/]+)$/, run: (m, _u, body) => putPalette('user', decodeURIComponent(m[1]), body as unknown as Palette) },
  { method: 'DELETE', re: /^\/api\/palettes\/([^/]+)$/, run: (m) => deletePalette('user', decodeURIComponent(m[1])) },
  // ---- V1 routes ----
  { method: 'PUT', re: /^\/api\/apps\/([^/]+)\/meta$/, run: (m, _u, body) => setMeta('user', param(m), body as AppMetaPatch) },
  { method: 'POST', re: /^\/api\/apps\/link$/, run: (_m, _u, body) => created(addLink('user', body as Partial<NewLinkApp>)) },
  {
    method: 'POST',
    re: /^\/api\/apps\/quick-link$/,
    run: (_m, _u, body) => created(quickAddLink('user', (body ?? {}) as { url?: string })),
  },
  { method: 'POST', re: /^\/api\/apps\/([^/]+)\/expose$/, run: (m) => exposeApp(param(m)) },
  { method: 'DELETE', re: /^\/api\/apps\/([^/]+)\/expose$/, run: (m) => unexposeApp(param(m)) },
  { method: 'POST', re: /^\/api\/apps\/([^/]+)\/mute$/, run: (m, _u, body) => muteApp(param(m), body.until ?? null) },
  { method: 'POST', re: /^\/api\/apps\/([^/]+)\/notify-key$/, run: (m) => rotateKey(param(m)) },
  { method: 'POST', re: /^\/api\/apps\/([^/]+)\/notify-test$/, run: (m) => notifyTest(param(m)) },
  { method: 'DELETE', re: /^\/api\/apps\/([^/]+)$/, run: (m) => deleteApp(param(m)) },
  { method: 'GET', re: /^\/api\/deleted-apps$/, run: () => trash().map(deletedView) },
  { method: 'POST', re: /^\/api\/apps\/([^/]+)\/restore$/, run: (m) => restoreApp(param(m)) },
  { method: 'GET', re: /^\/api\/candidates$/, run: () => candidateList() },
  { method: 'POST', re: /^\/api\/candidates\/([^/]+)\/adopt$/, run: (m) => created(adopt('user', param(m))) },
  { method: 'POST', re: /^\/api\/candidates\/([^/]+)\/restore$/, run: (m) => setCandidateOther(param(m), false) },
  { method: 'DELETE', re: /^\/api\/candidates\/([^/]+)$/, run: (m) => deleteCandidate(param(m)) },
  {
    method: 'GET',
    re: /^\/api\/candidates\/([^/]+)\/icon$/,
    run: () => fail(404, 'icon_not_found', '该候选没有图片图标', 'the mock serves candidate icons from the icon library'),
  },
  { method: 'POST', re: /^\/api\/discovery\/scan$/, run: () => scan() },
  { method: 'GET', re: /^\/api\/notifications\/recent$/, run: (_m, url) => recentView(db, limitParam(url, 20, 50)) },
  { method: 'POST', re: /^\/api\/notifications\/seen$/, run: (_m, _u, body) => markSeen(body.up_to_id) },
  { method: 'GET', re: /^\/api\/notify\/devices$/, run: () => devicesWithStats(db, Date.now()) },
  { method: 'POST', re: /^\/api\/notify\/devices\/test$/, run: () => (outletConfigured() ? outletNames().map((device) => ({ device, status: 'ok', attempts: 1 })) : noOutlet()) },
  { method: 'POST', re: /^\/api\/notify\/devices\/([^/]+)\/test$/, run: (m) => [{ device: requireDevice(param(m)).name, status: 'ok', attempts: 1 }] },
  { method: 'POST', re: /^\/api\/notify\/devices$/, run: (_m, _u, body) => created(addDevice(body as Partial<NewBarkDevice>)) },
  { method: 'DELETE', re: /^\/api\/notify\/devices\/([^/]+)$/, run: (m) => removeDevice(param(m)) },
  { method: 'GET', re: /^\/api\/notify\/dnd$/, run: () => dndView() },
  { method: 'PUT', re: /^\/api\/notify\/dnd$/, run: (_m, _u, body) => setDnd(body) },
  { method: 'GET', re: /^\/api\/settings$/, run: () => settingsNow() },
  { method: 'PUT', re: /^\/api\/settings$/, run: (_m, _u, body) => setSettings('user', body as SettingsPatch) },
  { method: 'GET', re: /^\/api\/diagnostics$/, run: () => diagnosticsView(db.diag, Date.now()) },
  {
    method: 'POST',
    re: /^\/api\/diagnostics\/push-probe$/,
    run: () => {
      const pinfo = pushInfo()
      const configured = pinfo.proxy.configured ? pinfo.proxy.masked : ''
      const autoProxy = 'http://127.0.0.1:7890'
      const routes: {
        kind: 'direct' | 'env' | 'configured' | 'auto'
        proxy?: string
        label: string
        ok: boolean
        targets: { name: string; endpoint: string; ok: boolean; status?: number; latency_ms?: number; error?: string }[]
      }[] = [
        {
          kind: 'direct',
          label: getLocale() === 'en' ? 'Direct (no proxy)' : '服务器直连（无代理）',
          ok: false,
          targets: [
            { name: 'FCM (Chrome / Android)', endpoint: 'https://fcm.googleapis.com', ok: false, latency_ms: 1200, error: 'dial tcp timeout' },
            { name: 'Apple (Safari / iOS)', endpoint: 'https://web.push.apple.com', ok: true, status: 200, latency_ms: 88 },
            { name: 'Mozilla (Firefox)', endpoint: 'https://updates.push.services.mozilla.com', ok: true, status: 200, latency_ms: 95 },
          ],
        },
        ...(configured
          ? [
              {
                kind: 'configured' as const,
                proxy: configured,
                label: getLocale() === 'en' ? `Configured proxy (${configured})` : `固定推送代理 (${configured})`,
                ok: true,
                targets: [
                  { name: 'FCM (Chrome / Android)', endpoint: 'https://fcm.googleapis.com', ok: true, status: 200, latency_ms: 110 },
                  { name: 'Apple (Safari / iOS)', endpoint: 'https://web.push.apple.com', ok: true, status: 200, latency_ms: 92 },
                  { name: 'Mozilla (Firefox)', endpoint: 'https://updates.push.services.mozilla.com', ok: true, status: 200, latency_ms: 105 },
                ],
              },
            ]
          : []),
        {
          kind: 'auto',
          proxy: autoProxy,
          label: getLocale() === 'en' ? `Auto-discovered proxy (${autoProxy})` : `自动探测本地代理 (${autoProxy})`,
          ok: true,
          targets: [
            { name: 'FCM (Chrome / Android)', endpoint: 'https://fcm.googleapis.com', ok: true, status: 200, latency_ms: 104 },
            { name: 'Apple (Safari / iOS)', endpoint: 'https://web.push.apple.com', ok: true, status: 200, latency_ms: 90 },
            { name: 'Mozilla (Firefox)', endpoint: 'https://updates.push.services.mozilla.com', ok: true, status: 200, latency_ms: 101 },
          ],
        },
      ]
      return {
        checked_at: Date.now(),
        configured_proxy: configured || undefined,
        recommended_proxy: autoProxy,
        discovered: [autoProxy],
        routes,
      }
    },
  },
  {
    method: 'POST',
    re: /^\/api\/diagnostics\/health-probe$/,
    run: () => {
      const items = db.apps
        .filter((a) => a.kind !== 'builtin')
        .map((a) => {
          const health = a.health ?? 'up'
          a.health = health
          a.health_checked_at = Date.now()
          return { app_id: a.id, name: a.name, health, probed: true }
        })
      return {
        checked_at: Date.now(),
        probed: items.length,
        up: items.filter((x) => x.health === 'up').length,
        down: items.filter((x) => x.health === 'down').length,
        items,
      }
    },
  },
  {
    method: 'GET',
    re: /^\/api\/iconlib$/,
    run: (_m, url) => iconLibView(iconSlugs(), url.searchParams.get('q') ?? '', limitParam(url, 24, 60)),
  },
  {
    method: 'GET',
    re: /^\/api\/changes$/,
    run: (_m, url) => changeList(Number(url.searchParams.get('limit')) || 50, url.searchParams.get('target')),
  },
  {
    method: 'POST',
    re: /^\/api\/changes\/([^/]+)\/revert$/,
    run: (m, _u, body) => revert('user', decodeURIComponent(m[1]), body.cascade === true),
  },
  // ---- snapshots ----
  { method: 'GET', re: /^\/api\/snapshots$/, run: () => snapshotsApi(snapshotHost()).list() },
  { method: 'GET', re: /^\/api\/snapshots\/([^/]+)$/, run: (m) => snapshotsApi(snapshotHost()).get(decodeURIComponent(m[1])) },
  {
    method: 'POST',
    re: /^\/api\/snapshots\/([^/]+)\/restore$/,
    run: (m) => transact(false, () => ({ result: snapshotsApi(snapshotHost()).restore(decodeURIComponent(m[1])) })),
  },
  // ---- Web Push ----
  { method: 'GET', re: /^\/api\/notify\/push$/, run: () => pushInfo() },
  { method: 'POST', re: /^\/api\/notify\/push$/, run: (_m, _u, body) => savePush(body as PushSave) },
  { method: 'DELETE', re: /^\/api\/notify\/push\/([^/]+)$/, run: (m) => removePush(param(m)) },
  { method: 'POST', re: /^\/api\/notify\/push\/test$/, run: (_m, _u, body) => testPush(body.id) },
  // ---- 网络与远程访问 ----
  { method: 'GET', re: /^\/api\/network$/, run: () => networkApi(networkHost()).state(Date.now()) },
  { method: 'POST', re: /^\/api\/network\/expose-self$/, run: () => networkApi(networkHost()).exposeSelf(Date.now()) },
  { method: 'POST', re: /^\/api\/network\/mock$/, run: (_m, _u, body) => networkApi(networkHost()).stage(body as ScenarioPatch, Date.now()) },
  // ---- API 代持与只读代理 ----
  {
    method: 'GET',
    re: /^\/api\/apps\/([^/]+)\/integrations\/([^/]+)\/proxy(?:\/(.*))?$/,
    run: (m, url) => {
      const app = requireMockApp(param(m))
      const name = decodeURIComponent(m[2])
      const found = app.integrations.find((it) => it.name === name || it.name.toLowerCase() === name.toLowerCase())
      if (!found) fail(404, 'not_found', `integration "${name}" not found on app ${app.id}`, 'declare the integration first')
      if (found.kind === 'cli' || found.kind === 'local') fail(400, 'invalid_integration', `integration "${found.name}" has kind "${found.kind}" and cannot be proxied`, 'only HTTP API integrations (kind=api) can be accessed through the read-only proxy')
      if (!found.url) fail(400, 'invalid_integration', `integration "${found.name}" has no upstream URL`, 'set URL first')
      const hasSecret = integrationSecrets.has(secretKey(app.id, found.name))
      return {
        ok: true,
        proxied: true,
        app_id: app.id,
        integration: found.name,
        upstream: found.url,
        path: m[3] ?? '',
        query: Object.fromEntries(url.searchParams.entries()),
        auth_kind: found.auth_kind ?? 'none',
        has_secret: hasSecret,
      }
    },
  },
  // ---- 组件与预览（逻辑在 mock-widgets.ts）----
  ...widgetRoutes({ apps: () => db.apps, view: requireApp, transact, apply, snapshot: snapshotOf, record, announce, fail }),
  // ---- 官方 App（逻辑在 mock-builtin.ts）：数据端点与全页，与真实后端同一个地址 ----
  {
    method: 'GET',
    re: /^\/apps\/([^/]+)\/api\/metrics$/,
    run: (m) => {
      const body = builtinMetrics(param(m), Date.now())
      // A card of an official app is a sandboxed page, which is of no origin: the answer is readable from anywhere, and never cached.
      return new Response(JSON.stringify(body), {
        status: metricsStatus(body),
        headers: { 'Content-Type': 'application/json', 'Access-Control-Allow-Origin': '*', 'Cache-Control': 'no-store' },
      })
    },
  },
  {
    method: 'GET',
    re: /^\/apps\/([^/]+)\/$/,
    run: (m) =>
      builtinPageHtml(param(m)) === null
        ? new Response(JSON.stringify({ error: { code: 'not_found', message: `没有这个官方应用：${param(m)}` } }), {
            status: 404,
            headers: { 'Content-Type': 'application/json' },
          })
        : new Response(builtinPageHtml(param(m)) as string, {
            status: 200,
            headers: { 'Content-Type': 'text/html; charset=utf-8', 'Cache-Control': 'no-cache' },
          }),
  },
]

async function handle(method: string, url: URL, rawBody: string | undefined): Promise<Response> {
  const json = (status: number, data: unknown) =>
    new Response(JSON.stringify(data), { status, headers: { 'Content-Type': 'application/json' } })
  try {
    for (const r of ROUTES) {
      if (r.method !== method) continue
      const m = url.pathname.match(r.re)
      if (!m) continue
      const out = await r.run(m, url, rawBody ? (JSON.parse(rawBody) as Record<string, unknown>) : {})
      return out instanceof Response ? out : json(200, out)
    }
    return json(404, { error: { code: 'not_found', message: `没有这个接口：${method} ${url.pathname}`, fix_hint: '检查 mock.ts 的路由表' } })
  } catch (e) {
    if (e instanceof MockHttpError) return json(e.status, { code: e.code, message: e.message, fix_hint: e.fixHint })
    throw e
  }
}

// -------------------------------------------------------------- console API

const AGENT = 'agent:claude-code'
const nextOf = <T,>(list: readonly T[], cur: T): T => list[(list.indexOf(cur) + 1) % list.length]

/** Makes the next scripted agent edit: theme, size, order, name, card, in turn. */
function agentChange(): WriteOut<unknown> {
  const n = step++ % 5
  switch (n) {
    case 0:
      return setTheme(AGENT, { scheme: nextOf(['ink', 'celadon', 'ultramarine', 'dusk'], db.theme.params.scheme) })
    case 1: {
      const cur = effective(lastLayoutId).items.find((i) => i.app_id === 'immich')?.size ?? 'icon'
      const size = nextOf(['m', 'l', 's'] as Size[], cur as Size)
      return layoutOp(lastLayoutId, AGENT, { op: 'place', app_id: 'immich', size })
    }
    case 2:
      return layoutOp(lastLayoutId, AGENT, { op: 'place', app_id: 'github', index: 0 })
    case 3:
      return setAppearance(AGENT, 'ollama', { name: appName('ollama') === 'Ollama' ? 'Ollama · 本地模型' : 'Ollama' })
    default:
      return setTheme(AGENT, { card: nextOf(['raised', 'outline', 'tonal'] as const, db.theme.params.card) })
  }
}

export type MockSeedApp = HomeApp & Partial<Pick<MockApp, 'widget_reports' | 'widget_lints' | 'page_installed_at'>>

/** Back to the seed data (or to the given apps) with no Web Push subscription and no push proxy; every client refetches. */
export function reset(opts: { apps?: MockSeedApp[] } = {}): void {
  const now = Date.now()
  const apps = opts.apps?.map((a, i) => ({ ...fixtureLike(a, i, now) }))
  integrationSecrets.clear()
  resetPush()
  setMetricsScenario('ok')
  db = freshDB(apps)
  step = 0
  saveDB()
  broadcast('apps.changed', {})
  broadcast('theme.changed', { version: db.theme.version, actor: 'user' })
  for (const id of LAYOUT_IDS) broadcast('layout.changed', { layout_id: id, version: db.layouts[id]?.version ?? 0, actor: 'user' })
  broadcast('notifications.changed', { latest_id: latestId(), unread: unreadCount(db) })
  broadcast('candidates.changed', { count: db.candidates.length })
  broadcast('snapshots.changed', { count: db.snapshots.length })
}

/** A HomeApp passed to reset() may be partial; fill in what the UI needs. */
function fixtureLike(a: Partial<MockSeedApp> & { id: string }, i: number, now: number): MockApp {
  const name = a.name ?? a.id
  const f = FIXTURE_BY_ID.get(a.id)
  const base = fixtureApp(f ?? { id: a.id, name, desc: '', char: [...name][0] }, i, now)
  return { ...base, ...a, name, icon: a.icon ?? base.icon, owner: 'openclaw' }
}

/** __hearthMock.notify(appId?): a new notification, announced like the real watcher would. */
function notify(appId?: string): number {
  return apply(() => {
    if (appId !== undefined) requireMockApp(appId)
    const n = pushNotification(appId, appId ? `${appName(appId)} 的新消息` : 'Hearth 的新消息', `mock 通知 · ${new Date().toLocaleTimeString()}`)
    return n.id
  })
}

/** __hearthMock.metrics(scenario): what the data endpoints of the official apps answer next. */
function stageMetrics(s: MetricsScenario): void {
  setMetricsScenario(s)
}

/** Whether the mock says the page is served over HTTPS; `__hearthMock.https` sets it. */
let secure = false

/** __hearthMock.https(on): act as if the page were served over HTTPS, which makes an HTTP page region mixed content. The boards are shown anew. */
function https(on: boolean): void {
  secure = on
  broadcast('apps.changed', {})
}

/** __hearthMock.diag(level): what the diagnostics report next. */
function diag(level: V1Data['diag']): void {
  if (level !== 'ok' && level !== 'warn' && level !== 'bad') throw new Error("diag takes 'ok', 'warn' or 'bad'")
  db.diag = level
  saveDB()
}

/** The HTML of a region page for srcdoc (batch plan E6, §4.6). */
function widgetHtml(appId: string, name: string, size: WidgetSize, device: Device, mode: Mode): string {
  const tokens = tokensFor(db.theme.params, mode, db.palettes)
  // A size page the binary ships has its own stand-in, not the generic mock card.
  const builtin = builtinWidgetHtml(appId, name, size, device, mode, tokens, MOCK_KIT_CSS)
  if (builtin !== null) return builtin
  const displayName = homeApp(appId)?.name ?? appId
  const decl = db.apps.find((a) => a.id === appId)?.widgets.find((w) => w.name === name)
  if (decl?.source === 'template') return mockTemplateHtml(appId, displayName, decl, size, device, mode, tokens)
  return mockWidgetHtml(appId, displayName, name, size, device, mode, tokens)
}

/**
 * The page an embedded frame shows in place of a real one (CropFrame, the
 * picker, the interactive preview). For a region of a service that does not
 * answer it is a page that never arrives; for any other it is the demo page.
 */
function embedPage(appId: string, name: string, refWidth: number): string {
  const url: string = db.apps.find((a) => a.id === appId)?.widgets.find((w) => w.name === name)?.embed?.url ?? ''
  return embedUnreachable(url) ? embedHangHtml(appId, name) : embedDemoHtml(appId, name, refWidth)
}

/** One request against the mock without window or fetch, for contract.test.ts. */
export async function mockRequest(method: string, path: string, body?: unknown): Promise<{ status: number; body: unknown }> {
  const res = await handle(method.toUpperCase(), new URL(path, 'http://mock.local'), body === undefined ? undefined : JSON.stringify(body))
  const text = await res.text()
  let parsed: unknown = text
  try {
    parsed = text ? JSON.parse(text) : undefined
  } catch {
    // plain text (the prompt format)
  }
  return { status: res.status, body: parsed }
}

export interface HearthMock {
  agentChange(): WriteOut<unknown>
  reset(opts?: { apps?: HomeApp[] }): void
  notify(appId?: string): number
  /** Makes the data endpoints of the official apps answer as on a machine that is not Linux, without Docker, or before the first frame. */
  metrics(scenario: MetricsScenario): void
  diag(level: 'ok' | 'warn' | 'bad'): void
  /** Makes the page act as served over HTTPS (`https(true)`); then an HTTP page region is mixed content. */
  https(on: boolean): void
  /** Whether the page is acting as served over HTTPS. */
  readonly secure: boolean
  /** Makes /api/notify/dnd answer with several time windows (multi) or with one (single). */
  dndShape(kind: 'single' | 'multi'): void
}

declare global {
  interface Window {
    __hearthMock?: HearthMock
    /** Set by the mock only: the HTML of a region page, used as srcdoc (batch plan E6). */
    __hearthMockWidget?: (appId: string, name: string, size: WidgetSize, device: Device, mode: Mode) => string
  }
}

export function installMock(): void {
  const realFetch = window.fetch.bind(window)
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
    const url = new URL(raw, window.location.href)
    if (!url.pathname.startsWith('/api/') && !url.pathname.startsWith('/apps/')) return realFetch(input, init)
    await new Promise((r) => setTimeout(r, 30))
    const method = (init?.method ?? (typeof input === 'object' && 'method' in input ? input.method : 'GET')).toUpperCase()
    return handle(method, url, typeof init?.body === 'string' ? init.body : undefined)
  }
  Object.defineProperty(window, 'EventSource', { value: MockEventSource, configurable: true, writable: true })
  window.__hearthMock = {
    agentChange,
    reset,
    notify,
    diag,
    https,
    get secure() {
      return secure
    },
    dndShape: stageDndShape,
    metrics: stageMetrics,
  }
  window.__hearthMockWidget = widgetHtml
  window.__hearthMockEmbed = embedPage
  console.info(
    "[hearth] mock mode: no backend. Try __hearthMock.agentChange(), __hearthMock.notify('jjz'), __hearthMock.diag('bad'), __hearthMock.https(true) and __hearthMock.reset({apps: []}).",
  )
}
