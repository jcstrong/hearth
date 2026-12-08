import { dims } from '../grid/sizes'
import { lanAddress } from '../lib/open'
import { appSource } from '../lib/source'
import type {
  AppContext,
  AppKind,
  AppPosition,
  AppSource,
  HomeApp,
  Integration,
  IntegrationKind,
  LayoutId,
  NewLinkApp,
  PreviewOrientation,
  Size,
  WidgetDecl,
  WidgetSize,
} from '../lib/types'
import { isPreviewPage, widgetFor } from '../lib/widget'
import { formatTime } from '../panels/format'

// Pure helpers and validators for the app settings page and the spacer-to-app
// form: what its rows say and what they reject. Error texts the UI pins
// are literal; the others reuse the mock's wording. Nothing here touches the
// DOM or the store. (It is one file and not a module of the page's own because
// appPage.ts would be the page file's name in another casing, which the
// importer cannot tell apart on a case-insensitive disk.)

/** muted_until timestamp representing 「直到取消」 (9999-12-31). */
export const MUTED_FOREVER = 253402300799000

/** The hero tag and the 信息 block (batch plan §3.5 item 1, 7). */
const KIND_TEXT: Record<AppKind, string> = { service: '本机服务', link: '链接', static: '静态页面', builtin: '官方' }
export function kindLabel(kind: AppKind): string {
  return KIND_TEXT[kind]
}

/**
 * The 来源 row and the hero pill of the app page. A discovered app is named
 * as a whole here (the panel and the preview tell Docker from a port); every
 * other source goes by the words they all share.
 */
export function sourceLabel(source: AppSource): string {
  return source === 'discovered' ? '发现' : appSource({ source }).tag
}

const HEALTH_TEXT = { up: '运行中', down: '已停止', unknown: '未知' } as const
export function healthLabel(h: 'up' | 'down' | 'unknown'): string {
  return HEALTH_TEXT[h]
}

export type MuteChoice = 'off' | '1h' | '8h' | 'forever' | 'custom'

/**
 * Which segment of the mute control fits the current state (batch plan §3.5
 * item 6). An absent or expired mute is off; the 1h / 8h segments hold as long
 * as the remaining time still falls inside them, so the chosen segment stays
 * highlighted while the clock runs; anything past 8h (set from the CLI) is
 * custom and highlights nothing.
 */
export function muteChoice(mutedUntil: number | undefined, now: number): MuteChoice {
  if (mutedUntil === undefined || mutedUntil <= now) return 'off'
  if (mutedUntil === MUTED_FOREVER) return 'forever'
  const left = mutedUntil - now
  if (left <= 3_600_000) return '1h'
  if (left <= 28_800_000) return '8h'
  return 'custom'
}

/** The `until` each mute segment writes (batch plan §3.5 item 6). */
export function muteUntil(choice: Exclude<MuteChoice, 'custom'>, now: number): number | null {
  switch (choice) {
    case 'off':
      return null
    case '1h':
      return now + 3_600_000
    case '8h':
      return now + 28_800_000
    default:
      return MUTED_FOREVER
  }
}

/** The 静音 row of the 通知 block (batch plan §3.5 item 6). */
export function muteText(mutedUntil: number | undefined, now: number): string {
  if (mutedUntil === undefined || mutedUntil <= now) return '未静音'
  if (mutedUntil === MUTED_FOREVER) return '已静音，直到取消'
  return `静音到 ${formatTime(mutedUntil, now)}`
}

/** How often a widget refreshes: not at all, or every N seconds (under a minute) or minutes. */
export function refreshText(decl: Pick<WidgetDecl, 'refresh'>): string {
  if (decl.refresh === 0) return '不自动刷新'
  if (decl.refresh < 60) return `每 ${decl.refresh} 秒刷新`
  const minutes = decl.refresh / 60
  return `每 ${Number.isInteger(minutes) ? minutes : minutes.toFixed(1)} 分钟刷新`
}

/**
 * The sizes a declaration covers, with how often it refreshes: "S、M · 每 10
 * 分钟刷新".
 */
export function sizesText(decl: WidgetDecl): string {
  return `${decl.sizes.map((s) => s.toUpperCase()).join('、')} · ${refreshText(decl)}`
}

// ---- what the app page shows: the summary under the name, the size rows,
// ---- the address rows, the 应用信息 rows and the words of its two confirms

/** The sizes the page lists, smallest first; the icon is not a size to configure. */
const SIZE_ORDER: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']

const WIDGET_SOURCE_TEXT: Record<NonNullable<WidgetDecl['source']>, string> = {
  page: '自由组件页',
  template: '结构化模板',
  embed: '页面区域',
}

export interface SizeRow {
  size: WidgetSize
  /** The declaration that serves the size; null when the size is not configured. */
  decl: WidgetDecl | null
  /** The cells the size takes on a board, "4 × 2". */
  grid: string
  /** What the row's source badge says; null when the declaration tells no source. */
  source: string | null
}

/** One row per size, in the order the page lists them. */
export function sizeRows(app: Pick<HomeApp, 'widgets'>): SizeRow[] {
  return SIZE_ORDER.map((size) => {
    const decl = widgetFor(app, size)
    const [w, h] = dims(size, false)
    return { size, decl, grid: `${w} × ${h}`, source: decl?.source ? WIDGET_SOURCE_TEXT[decl.source] : null }
  })
}

/** How many of the sizes have a declaration. */
export function configuredCount(app: Pick<HomeApp, 'widgets'>): number {
  return SIZE_ORDER.filter((size) => widgetFor(app, size) !== null).length
}

/** How many pages the app has that are for the preview alone; no size shows them, so they are counted apart. */
export const previewPageCount = (app: Pick<HomeApp, 'widgets'>): number => app.widgets.filter(isPreviewPage).length

/** The mute that counts for the app: its own, else the one its context reports. */
export function mutedUntilOf(ctx: Pick<AppContext, 'app' | 'notify'>): number | undefined {
  return ctx.app.muted_until ?? ctx.notify?.muted_until
}

/** The line under the app's name: how many sizes are configured, how many pages are for the preview alone, whether it is muted, its version. */
export function heroMeta(ctx: AppContext, now: number): string {
  const n = configuredCount(ctx.app)
  const previews = previewPageCount(ctx.app)
  const mutedUntil = mutedUntilOf(ctx)
  const parts = [
    n > 0 ? `${n} 个组件` : '只有图标',
    previews > 0 ? `${previews} 个预览页` : '',
    mutedUntil !== undefined && mutedUntil > now ? muteText(mutedUntil, now) : '',
    ctx.app.kind === 'static' && ctx.static_version !== undefined ? `v${ctx.static_version}` : '',
  ]
  return parts.filter((p) => p !== '').join(' · ')
}

/** The word at the right of the 通知与静音 row. A mute past 8 hours, set from the CLI, says until when. */
export function muteStatus(mutedUntil: number | undefined, now: number): string {
  switch (muteChoice(mutedUntil, now)) {
    case '1h':
      return '静音 1 小时'
    case '8h':
      return '静音 8 小时'
    case 'forever':
      return '一直静音'
    case 'custom':
      return muteText(mutedUntil, now)
    default:
      return '正常接收'
  }
}

export type LanRow = { kind: 'address'; address: string } | { kind: 'text'; text: string }

/**
 * The 局域网地址 row: where the app answers on the LAN through its access
 * port, `pageHostname` being the name this page was opened through. An
 * official app is served under Hearth's own address; anything else without an
 * access port does not go through Hearth.
 */
export function lanRow(app: Pick<HomeApp, 'kind' | 'lan_port'>, pageHostname: string): LanRow {
  if (app.lan_port) {
    const address = lanAddress(app, pageHostname)
    if (address !== undefined) return { kind: 'address', address }
  }
  if (app.kind === 'builtin') return { kind: 'text', text: '随 Hearth 地址' }
  return { kind: 'text', text: '不经 Hearth' }
}

/** What stands at the right of the 地址 title: the app's kind, and who hosts a static page. */
export function addressMeta(app: Pick<HomeApp, 'kind'>): string {
  return app.kind === 'static' ? `${kindLabel(app.kind)} · 由 Hearth 托管` : kindLabel(app.kind)
}

/** The 通知 key row: the first four characters and an ellipsis, or 「无」 without a key. */
export function keyHintText(hint: string | undefined): string {
  return hint ? `${hint}…` : '无'
}

const pad2 = (n: number): string => String(n).padStart(2, '0')

/** "2026-11-17 12:00" for the 创建时间 row, local time. */
export function dateTimeText(ms: number): string {
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`
}

export interface InfoRow {
  label: string
  text: string
}

const LAYOUT_LABEL: Record<LayoutId, string> = {
  'desktop-horizontal': '桌面横屏',
  'desktop-vertical': '桌面竖屏',
  'phone-vertical': '手机竖屏',
  'phone-horizontal': '手机横屏',
}

const POSITION_SIZE_LABEL: Record<Size, string> = {
  icon: '图标',
  s: 'S',
  m: 'M',
  l: 'L',
  xl: 'XL',
}

/** Human-readable summary of where this app is placed across layouts, or '' if hidden everywhere. */
export function layoutSummary(layouts: readonly AppPosition[]): string {
  const parts: string[] = []
  for (const pos of layouts) {
    if (pos.hidden) continue
    const screen = LAYOUT_LABEL[pos.layout_id] ?? pos.layout_id
    const sz = pos.size ? POSITION_SIZE_LABEL[pos.size] ?? pos.size.toUpperCase() : ''
    parts.push(sz ? `${screen} (${sz})` : screen)
  }
  return parts.join(' · ')
}

/** The 应用信息 rows after the App ID: kind, source, owner, and so on. Optional runtime fields appear when present. */
export function infoRows(ctx: AppContext, now: number): InfoRow[] {
  const { app } = ctx
  const rows: InfoRow[] = [
    { label: '类型', text: kindLabel(app.kind) },
    { label: '来源', text: sourceLabel(app.source) },
    { label: '归属', text: ctx.owner },
    { label: '代码目录', text: ctx.workdir || '未登记' },
  ]
  if (app.service_unit) rows.push({ label: '守护服务', text: app.service_unit })
  if (app.container) rows.push({ label: '容器', text: app.container })
  if (app.image) rows.push({ label: '镜像', text: app.image })
  if (app.process) rows.push({ label: '进程', text: app.process })
  const placed = layoutSummary(ctx.layouts)
  if (placed !== '') rows.push({ label: '主屏位置', text: placed })
  rows.push({ label: '创建时间', text: ctx.created_at ? dateTimeText(ctx.created_at) : '' })
  if (app.kind === 'static' && ctx.static_version !== undefined) rows.push({ label: '版本', text: `v${ctx.static_version}` })
  rows.push({ label: '健康', text: healthText(ctx, now) })
  return rows
}

function healthText(ctx: AppContext, now: number): string {
  const checked = ctx.health_checked_at
  return healthLabel(ctx.app.health ?? 'unknown') + (checked != null ? ` · 检查于 ${formatTime(checked, now)}` : '')
}

export const ROTATE_CONFIRM_TITLE = '重新生成通知 key？'
export const DELETE_CONFIRM_TITLE = '删除应用'

/** The paragraphs of the rotate confirm: the words set in bold, then the rest of the sentence. */
export const ROTATE_CONFIRM: readonly { lead: string; rest: string }[] = [
  { lead: '立即生效。', rest: '旧 key 从这一刻起失效，不用重启 Hearth。' },
  {
    lead: '还在用旧 key 的地方会开始收到 401',
    rest: '：网页里的脚本、定时任务、Agent，以及按 Bark 兼容路径填写的地方，直到换成新 key。',
  },
  { lead: '完整的新 key 只显示这一次。', rest: '请马上复制并交给它们。' },
]

/** The one paragraph of the delete confirm. */
export function deleteConfirmBody(name: string): string {
  return `删除「${name}」？主屏上它的所有位置都会移除；Hearth 为它创建的远程访问配置也会删除，应用自己的程序和文件不受影响。之后可在「添加应用 › 发现 · 未采纳」里恢复，组件与集成的密钥不会一起恢复。`
}

/** A name for a link app: 1–40 characters once trimmed. */
export function validLinkName(name: string): boolean {
  const t = name.trim()
  return [...t].length >= 1 && [...t].length <= 40
}

/** An absolute http(s) address without user info, at most 2048 characters. */
export function validLinkUrl(url: string): boolean {
  const t = url.trim()
  if (t === '' || t.length > 2048) return false
  let u: URL
  try {
    u = new URL(t)
  } catch {
    return false
  }
  return (u.protocol === 'http:' || u.protocol === 'https:') && u.username === '' && u.password === '' && u.hostname !== ''
}

function hasUserInfo(url: string): boolean {
  try {
    const u = new URL(url)
    return u.username !== '' || u.password !== ''
  } catch {
    return false
  }
}

const AUTH_NAME_RE = /^[A-Za-z0-9_-]{1,64}$/

const INTEGRATION_KIND_LABEL: Record<IntegrationKind, string> = {
  api: 'HTTP API',
  cli: '本机 CLI',
  local: '本地数据',
}

/** Effective kind of an integration entry; empty/absent defaults to 'api'. */
export function integrationKindOf(i: Pick<Integration, 'kind'>): IntegrationKind {
  const raw = i.kind?.trim().toLowerCase()
  if (raw === 'cli' || raw === 'local') return raw
  return 'api'
}

/** Human-readable badge label for an integration kind. */
export function integrationKindLabel(kind: IntegrationKind): string {
  return INTEGRATION_KIND_LABEL[kind]
}

/** Human-readable auth badge label for an Integration row. */
export function integrationAuthLabel(i: Pick<Integration, 'kind' | 'auth_kind' | 'auth_name' | 'key_hint'>): string {
  if (integrationKindOf(i) !== 'api') return ''
  const kind = i.auth_kind && i.auth_kind !== 'none' ? i.auth_kind : ''
  const hint = i.key_hint ? ` · ${i.key_hint}` : ''
  switch (kind) {
    case 'bearer':
      return `Bearer${hint}`
    case 'header':
      return `Header ${i.auth_name || ''}${hint}`.trim()
    case 'query':
      return `Query ${i.auth_name || ''}${hint}`.trim()
    default:
      return i.key_hint ? `已代持密钥${hint}` : ''
  }
}

/**
 * Why an integration cannot be saved, or null. An address with a query string
 * or user info is rejected so credentials never leak into stored declarations.
 */
export function validIntegration(i: Integration): string | null {
  const trimmedName = i.name.trim()
  const name = [...trimmedName]
  if (name.length < 1 || name.length > 40) return '名称需要 1–40 个字'
  if (/[/?#\\]/.test(trimmedName)) return '名称里不能包含 / ? # \\'
  if (i.note !== undefined && [...i.note].length > 200) return '说明最多 200 个字'
  const rawKind = i.kind?.trim().toLowerCase() ?? ''
  if (rawKind !== '' && rawKind !== 'api' && rawKind !== 'cli' && rawKind !== 'local') {
    return '类型需要是 api、cli 或 local'
  }
  const kind = integrationKindOf(i)
  if (kind !== 'api') {
    if (i.url !== undefined && i.url.trim() !== '') return 'CLI 或本地数据来源不需要填写 HTTP 地址，请填到命令/路径栏'
    const ak = i.auth_kind ?? 'none'
    if ((ak !== 'none' && ak !== '') || (i.auth_name ?? '').trim() !== '' || (i.key ?? '').trim() !== '' || i.clear_key) {
      return 'CLI 或本地数据来源不保存 API 鉴权或密钥'
    }
    const t = (i.target ?? '').trim()
    if ([...t].length > 500 || /[\r\n\0]/.test(t)) return '命令或路径需为单行且最多 500 个字'
    return null
  }
  if (i.target !== undefined && i.target.trim() !== '') return 'HTTP API 类型请使用地址栏，不要填写命令/路径'
  if (i.url !== undefined && i.url !== '') {
    const t = i.url.trim()
    if (t.includes('?') || hasUserInfo(t)) return '地址里不要放 key 或 token，请填到下方密钥栏'
    if (!validLinkUrl(t)) return '地址需要是 http(s) 地址'
  }
  const authKind = i.auth_kind && i.auth_kind !== 'none' ? i.auth_kind : ''
  if ((authKind === 'header' || authKind === 'query') && !AUTH_NAME_RE.test((i.auth_name ?? '').trim())) {
    return authKind === 'header' ? '请填写请求头字段名（字母、数字、- 或 _）' : '请填写 URL 参数名（字母、数字、- 或 _）'
  }
  if (i.key !== undefined && i.key.length > 2048) return '密钥过长（最多 2048 字节）'
  return null
}

/** Replaces the entry at index; index === list.length appends. Any other index
 * outside the list returns an unchanged copy. */
export function replaceIntegration(list: readonly Integration[], index: number, item: Integration): Integration[] {
  if (index === list.length) return [...list, item]
  if (index < 0 || index > list.length) return [...list]
  return list.map((it, i) => (i === index ? item : it))
}

/** The list without the entry at index; an index outside returns an unchanged copy. */
export function removeIntegration(list: readonly Integration[], index: number): Integration[] {
  if (index < 0 || index >= list.length) return [...list]
  return list.filter((_, i) => i !== index)
}

export interface NewLinkFormInput {
  name: string
  localUrl: string
  remoteUrl: string
  icon: string
  description: string
  previewUrl: string
  previewOrientation: PreviewOrientation
  integrations: readonly Integration[]
}

export interface NewLinkFormErrors {
  name: boolean
  localUrl: boolean
  remoteUrl: boolean
  needOneUrl: boolean
  previewUrl: boolean
}

export type NewLinkBuildResult =
  | { ok: true; req: NewLinkApp }
  | { ok: false; errors: NewLinkFormErrors }

/**
 * Validates the manual-add / spacer-to-app form and builds NewLinkApp.
 * Requires a valid name and at least one valid LAN or remote http(s) address;
 * optional preview_url must also be a valid http(s) address when non-empty.
 */
export function buildNewLinkRequest(input: NewLinkFormInput): NewLinkBuildResult {
  const name = input.name.trim()
  const localUrl = input.localUrl.trim()
  const remoteUrl = input.remoteUrl.trim()
  const previewUrl = input.previewUrl.trim()
  const desc = input.description.trim()

  const badName = !validLinkName(name)
  const needOneUrl = localUrl === '' && remoteUrl === ''
  const badLocal = localUrl !== '' && !validLinkUrl(localUrl)
  const badRemote = remoteUrl !== '' && !validLinkUrl(remoteUrl)
  const badPreview = previewUrl !== '' && !validLinkUrl(previewUrl)

  if (badName || needOneUrl || badLocal || badRemote || badPreview) {
    return {
      ok: false,
      errors: {
        name: badName,
        localUrl: badLocal,
        remoteUrl: badRemote,
        needOneUrl,
        previewUrl: badPreview,
      },
    }
  }

  const req: NewLinkApp = { name }
  if (localUrl !== '') req.local_url = localUrl
  if (remoteUrl !== '') req.remote_url = remoteUrl
  if (input.icon !== '') req.icon = input.icon
  if (desc !== '') req.description = desc
  if (previewUrl !== '') req.preview_url = previewUrl
  if (input.previewOrientation !== 'auto') req.preview_orientation = input.previewOrientation
  if (input.integrations.length > 0) req.integrations = [...input.integrations]

  return { ok: true, req }
}
