import { t } from '../i18n'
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
const KIND_TEXT: Record<AppKind, string> = {
  get service() { return t('appform.kind.service') },
  get link() { return t('appform.kind.link') },
  get static() { return t('appform.kind.static') },
  get builtin() { return t('appform.kind.builtin') },
}
export function kindLabel(kind: AppKind): string {
  return KIND_TEXT[kind]
}

/**
 * The 来源 row and the hero pill of the app page. A discovered app is named
 * as a whole here (the panel and the preview tell Docker from a port); every
 * other source goes by the words they all share.
 */
export function sourceLabel(source: AppSource): string {
  return source === 'discovered' ? t('appform.source.discovered') : appSource({ source }).tag
}

const HEALTH_TEXT = {
  get up() { return t('status.up') },
  get down() { return t('status.down') },
  get unknown() { return t('appform.health.unknown') },
} as const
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
  if (mutedUntil === undefined || mutedUntil <= now) return t('appform.mute.none')
  if (mutedUntil === MUTED_FOREVER) return t('appform.mute.forever')
  return t('appform.mute.until', { time: formatTime(mutedUntil, now) })
}

/** How often a widget refreshes: not at all, or every N seconds (under a minute) or minutes. */
export function refreshText(decl: Pick<WidgetDecl, 'refresh'>): string {
  if (decl.refresh === 0) return t('appform.refresh.none')
  if (decl.refresh < 60) return t('appform.refresh.sec', { count: decl.refresh })
  const minutes = decl.refresh / 60
  return t('appform.refresh.min', { count: Number.isInteger(minutes) ? minutes : minutes.toFixed(1) })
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
  get page() { return t('appform.widget.page') },
  get template() { return t('appform.widget.template') },
  get embed() { return t('appform.widget.embed') },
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
    n > 0 ? t('appform.hero.widgets', { count: n }) : t('appform.hero.iconOnly'),
    previews > 0 ? t('appform.hero.previews', { count: previews }) : '',
    mutedUntil !== undefined && mutedUntil > now ? muteText(mutedUntil, now) : '',
    ctx.app.kind === 'static' && ctx.static_version !== undefined ? `v${ctx.static_version}` : '',
  ]
  return parts.filter((p) => p !== '').join(' · ')
}

/** The word at the right of the 通知与静音 row. A mute past 8 hours, set from the CLI, says until when. */
export function muteStatus(mutedUntil: number | undefined, now: number): string {
  switch (muteChoice(mutedUntil, now)) {
    case '1h':
      return t('appform.muteStatus.1h')
    case '8h':
      return t('appform.muteStatus.8h')
    case 'forever':
      return t('appform.muteStatus.forever')
    case 'custom':
      return muteText(mutedUntil, now)
    default:
      return t('appform.muteStatus.normal')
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
  if (app.kind === 'builtin') return { kind: 'text', text: t('appform.lan.sameHearth') }
  return { kind: 'text', text: t('appform.lan.noHearth') }
}

/** What stands at the right of the 地址 title: the app's kind, and who hosts a static page. */
export function addressMeta(app: Pick<HomeApp, 'kind'>): string {
  return app.kind === 'static' ? t('appform.addressMeta.static', { kind: kindLabel(app.kind) }) : kindLabel(app.kind)
}

/** The 通知 key row: the first four characters and an ellipsis, or 「无」 without a key. */
export function keyHintText(hint: string | undefined): string {
  return hint ? `${hint}…` : t('appform.keyHintNone')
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
  get 'desktop-horizontal'() { return t('appform.layout.desktopH') },
  get 'desktop-vertical'() { return t('appform.layout.desktopV') },
  get 'phone-vertical'() { return t('appform.layout.phoneV') },
  get 'phone-horizontal'() { return t('appform.layout.phoneH') },
}

const POSITION_SIZE_LABEL: Record<Size, string> = {
  get icon() { return t('menu.size.icon') },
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
    { label: t('appform.info.kind'), text: kindLabel(app.kind) },
    { label: t('appform.info.source'), text: sourceLabel(app.source) },
    { label: t('appform.info.owner'), text: ctx.owner },
    { label: t('appform.info.workdir'), text: ctx.workdir || t('appform.info.workdirNone') },
  ]
  if (app.service_unit) rows.push({ label: t('appform.info.serviceUnit'), text: app.service_unit })
  if (app.container) rows.push({ label: t('appform.info.container'), text: app.container })
  if (app.image) rows.push({ label: t('appform.info.image'), text: app.image })
  if (app.process) rows.push({ label: t('appform.info.process'), text: app.process })
  const placed = layoutSummary(ctx.layouts)
  if (placed !== '') rows.push({ label: t('appform.info.placed'), text: placed })
  rows.push({ label: t('appform.info.createdAt'), text: ctx.created_at ? dateTimeText(ctx.created_at) : '' })
  if (app.kind === 'static' && ctx.static_version !== undefined) rows.push({ label: t('appform.info.version'), text: `v${ctx.static_version}` })
  rows.push({ label: t('appform.info.health'), text: healthText(ctx, now) })
  return rows
}

function healthText(ctx: AppContext, now: number): string {
  const checked = ctx.health_checked_at
  return healthLabel(ctx.app.health ?? 'unknown') + (checked != null ? t('appform.info.checkedAt', { time: formatTime(checked, now) }) : '')
}

export const ROTATE_CONFIRM_TITLE = '重新生成通知 key？'
export const rotateConfirmTitle = (): string => t('appform.rotate.title')
export const DELETE_CONFIRM_TITLE = '删除应用'
export const deleteConfirmTitle = (): string => t('appform.delete.title')

/** The paragraphs of the rotate confirm: the words set in bold, then the rest of the sentence. */
export const ROTATE_CONFIRM: readonly { lead: string; rest: string }[] = [
  { get lead() { return t('appform.rotate.p1Lead') }, get rest() { return t('appform.rotate.p1Rest') } },
  {
    get lead() { return t('appform.rotate.p2Lead') },
    get rest() { return t('appform.rotate.p2Rest') },
  },
  { get lead() { return t('appform.rotate.p3Lead') }, get rest() { return t('appform.rotate.p3Rest') } },
]

/** The one paragraph of the delete confirm. */
export function deleteConfirmBody(name: string): string {
  return t('appform.delete.body', { name })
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
  get cli() { return t('appform.int.cli') },
  get local() { return t('appform.int.local') },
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
      return i.key_hint ? t('appform.int.heldKey', { hint }) : ''
  }
}

/**
 * Why an integration cannot be saved, or null. An address with a query string
 * or user info is rejected so credentials never leak into stored declarations.
 */
export function validIntegration(i: Integration): string | null {
  const trimmedName = i.name.trim()
  const name = [...trimmedName]
  if (name.length < 1 || name.length > 40) return t('appform.int.errNameLen')
  if (/[/?#\\]/.test(trimmedName)) return t('appform.int.errNameChars')
  if (i.note !== undefined && [...i.note].length > 200) return t('appform.int.errNoteLen')
  const rawKind = i.kind?.trim().toLowerCase() ?? ''
  if (rawKind !== '' && rawKind !== 'api' && rawKind !== 'cli' && rawKind !== 'local') {
    return t('appform.int.errKind')
  }
  const kind = integrationKindOf(i)
  if (kind !== 'api') {
    if (i.url !== undefined && i.url.trim() !== '') return t('appform.int.errCliUrl')
    const ak = i.auth_kind ?? 'none'
    if ((ak !== 'none' && ak !== '') || (i.auth_name ?? '').trim() !== '' || (i.key ?? '').trim() !== '' || i.clear_key) {
      return t('appform.int.errCliAuth')
    }
    const tr = (i.target ?? '').trim()
    if ([...tr].length > 500 || /[\r\n\0]/.test(tr)) return t('appform.int.errTarget')
    return null
  }
  if (i.target !== undefined && i.target.trim() !== '') return t('appform.int.errApiTarget')
  if (i.url !== undefined && i.url !== '') {
    const u = i.url.trim()
    if (u.includes('?') || hasUserInfo(u)) return t('appform.int.errUrlSecret')
    if (!validLinkUrl(u)) return t('appform.int.errUrlInvalid')
  }
  const authKind = i.auth_kind && i.auth_kind !== 'none' ? i.auth_kind : ''
  if ((authKind === 'header' || authKind === 'query') && !AUTH_NAME_RE.test((i.auth_name ?? '').trim())) {
    return authKind === 'header' ? t('appform.int.errAuthHeader') : t('appform.int.errAuthQuery')
  }
  if (i.key !== undefined && i.key.length > 2048) return t('appform.int.errKeyLen')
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
