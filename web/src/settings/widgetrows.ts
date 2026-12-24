import { t } from '../i18n'
import { dims } from '../grid/sizes'
import { cropFor as cropOfSize, detectCropEngine, resolveCropForEngine } from '../lib/crop'
import type {
  HomeApp,
  WidgetCheckResponse,
  WidgetCrop,
  WidgetDecl,
  WidgetSize,
  WidgetSource,
  WidgetTemplateKind,
  WidgetUpsertRequest,
} from '../lib/types'
import { isPreviewPage as isPreviewPageOf, widgetFor } from '../lib/widget'

// What the app page shows of an app's widgets: one row per size, and the
// words and the requests that go with them. Pure; the page does the rest.

/** Which of the three kinds of widget a declaration is; one from before they had a source is a page. */
export type WidgetKind = WidgetSource
export const kindOf = (decl: Pick<WidgetDecl, 'source'>): WidgetKind => decl.source ?? 'page'

const SIZE_ORDER: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']
const SOURCE_TEXT: Record<WidgetKind, string> = {
  get embed() { return t('appform.widget.embed') },
  get template() { return t('appform.widget.template') },
  get page() { return t('appform.widget.page') },
}
const TEMPLATE_TEXT: Record<WidgetTemplateKind, string> = {
  get metric() { return t('wrows.tpl.metric') },
  get list() { return t('wrows.tpl.list') },
  get status() { return t('wrows.tpl.status') },
}

/** The crop a size shows (lib/crop.ts). */
export const cropFor = cropOfSize

export interface SizeRow {
  size: WidgetSize
  /** The declaration that serves the size; null when the size is not configured. */
  decl: WidgetDecl | null
  /** What serves the size; null when nothing does. */
  kind: WidgetKind | null
  /** The cells the size takes on a board, "4 × 2". */
  grid: string
  /** What the row's source badge says; null for an unconfigured size. */
  source: string | null
  /** The region this size shows; null for another kind of widget, or before one was framed. */
  crop: WidgetCrop | null
}

/** One row per size, smallest first. A declaration that covers several sizes gets a row for each. */
export function widgetRows(app: Pick<HomeApp, 'widgets'>): SizeRow[] {
  const engine = detectCropEngine()
  return SIZE_ORDER.map((size) => {
    const decl = widgetFor(app, size)
    const kind = decl ? kindOf(decl) : null
    const [w, h] = dims(size, false)
    const crop = decl && kind === 'embed' ? resolveCropForEngine(cropFor(decl.embed, size), engine) : null
    return { size, decl, kind, grid: `${w} × ${h}`, source: kind ? SOURCE_TEXT[kind] : null, crop }
  })
}

export const sourceText = (kind: WidgetKind): string => SOURCE_TEXT[kind]
export const templateText = (kind: WidgetTemplateKind | undefined): string => TEMPLATE_TEXT[kind ?? 'metric']

/** "S、M" for the sizes a declaration covers. */
export const sizeList = (sizes: readonly WidgetSize[]): string => sizes.map((s) => s.toUpperCase()).join('、')

/** What is said when a declaration is removed: the sizes that lose their page, or the page that was for the preview alone. */
export const removedWidgetText = (decl: Pick<WidgetDecl, 'name' | 'sizes'>): string =>
  decl.sizes.length > 0 ? t('wrows.removedSizes', { sizes: sizeList(decl.sizes) }) : t('wrows.removedPreview', { name: decl.name })

// ---- pages hosted for the preview alone ----

/** A page an agent hosted for the preview alone (widget_set with as_preview): it has no size, so no card shows it. */
export const isPreviewPage: (decl: Pick<WidgetDecl, 'source' | 'sizes'>) => boolean = isPreviewPageOf

export interface PreviewRow {
  decl: WidgetDecl
  /** Where the page is served. */
  path: string
  /** Whether the app's preview address leads to this page, which is what the preview popup loads. */
  used: boolean
}

/**
 * One row per page hosted for the preview alone, in the order they were
 * declared. The sizes have a row each; these have none, and are listed after
 * them, so that a page no card shows is still seen and can be taken away.
 */
export function previewRows(app: Pick<HomeApp, 'id' | 'widgets' | 'preview_url'>): PreviewRow[] {
  return app.widgets.filter(isPreviewPage).map((decl) => {
    const path = `/w/${app.id}/${decl.name}`
    // The address as as_preview writes it, or the same page written out in full.
    const address = (app.preview_url ?? '').trim()
    return { decl, path, used: address === path || address.endsWith(path) }
  })
}

/** The line under the title of such a page. */
export const previewRowMeta = (row: Pick<PreviewRow, 'used'>): string =>
  row.used ? t('wrows.previewUsed') : t('wrows.previewUnused')

/**
 * The badge beside the address of a page hosted for the preview alone: what
 * the lint found when it was registered. Nothing measures it in a browser,
 * as it has no card.
 */
export function previewPageBadge(check: WidgetCheckResponse | null): CheckBadge {
  const findings = check?.lint?.findings
  if (findings === undefined || findings === null) return { tone: 'wait', label: t('wrows.lintNone'), hint: t('wrows.lintNoneHint') }
  if (findings.length === 0) return { tone: 'ok', label: t('wrows.lintOk') }
  return { tone: 'bad', label: t('wrows.lintBad', { count: findings.length }), hint: t('wrows.lintBadHint') }
}

// ---- how often a widget refreshes ----

export interface RefreshOption {
  value: number
  label: string
}

/** The levels the page offers (待拍板 W11): real-time, then every 5 minutes, hour, 6 hours, day. */
export const REFRESH_LEVELS: readonly RefreshOption[] = [
  { value: 60, get label() { return t('wrows.refresh.60') } },
  { value: 300, get label() { return t('wrows.refresh.300') } },
  { value: 3600, get label() { return t('wrows.refresh.3600') } },
  { value: 21600, get label() { return t('wrows.refresh.21600') } },
  { value: 86400, get label() { return t('wrows.refresh.86400') } },
]
export const NO_REFRESH = 0

/** "每 6 小时刷新" for a level; "不自动刷新" for 0; the interval spelled out when it is none of them. */
export function refreshLabel(seconds: number): string {
  if (seconds === 0) return t('appform.refresh.none')
  const level = REFRESH_LEVELS.find((l) => l.value === seconds)
  if (level) return t('appform.refresh.level', { label: level.label })
  if (seconds % 86_400 === 0) return t('appform.refresh.day', { count: seconds / 86_400 })
  if (seconds % 3_600 === 0) return t('appform.refresh.hour', { count: seconds / 3_600 })
  return t('appform.refresh.min', { count: Math.round(seconds / 60) })
}

/**
 * What the refresh select offers for a declaration: the levels and
 * 不自动刷新, and — selected — the interval it has when that is none of them,
 * so what is on screen always says what is stored.
 */
export function refreshOptions(seconds: number): RefreshOption[] {
  const known = seconds === NO_REFRESH || REFRESH_LEVELS.some((l) => l.value === seconds)
  return [...REFRESH_LEVELS, { value: NO_REFRESH, label: t('appform.refresh.none') }, ...(known ? [] : [{ value: seconds, label: refreshLabel(seconds) }])]
}

/** The line under a row's title. */
export function rowMeta(row: SizeRow): string {
  if (row.decl === null) return t('wrows.rowMetaEmpty')
  const refresh = refreshLabel(row.decl.refresh)
  if (row.kind === 'embed') return row.crop ? t('wrows.rowMetaCrop', { refresh, w: Math.round(row.crop.w), h: Math.round(row.crop.h) }) : t('wrows.rowMetaNoCrop')
  if (row.kind === 'template') return `${templateText(row.decl.template?.kind)} · ${refresh}`
  return refresh
}

// ---- the requests the page makes ----

/** A name for a region framed from the page: region-<size>, numbered when an app already has one so called. */
export function regionName(app: Pick<HomeApp, 'widgets'>, size: WidgetSize): string {
  const taken = new Set(app.widgets.map((w) => w.name))
  const base = `region-${size}`
  if (!taken.has(base)) return base
  for (let n = 2; ; n++) {
    if (!taken.has(`${base}-${n}`)) return `${base}-${n}`
  }
}

/** The declaration a region framed from the page starts as, before its crop is written. */
export function regionDecl(app: Pick<HomeApp, 'widgets'>, size: WidgetSize, url: string): WidgetDecl {
  return { name: regionName(app, size), source: 'embed', sizes: [size], refresh: 21_600, embed: { url } }
}

/**
 * The request that changes how often a declaration refreshes. Everything
 * else about it is left out on purpose, so the server keeps what it had: the
 * crops of a region, a page Hearth hosts, the kind of a template. What the
 * server does not keep when it is left out is sent along: the address of a
 * region (without it the crops would count as framed on another page).
 */
/** A size page that ships with Hearth, an official app's own: it cannot be removed, replaced or given a refresh period, so the page offers none of these. */
export const isShippedPage = (decl: Pick<WidgetDecl, 'page'>): boolean => decl.page?.hosting === 'builtin'

export function withRefresh(decl: WidgetDecl, refresh: number): WidgetUpsertRequest {
  const sizes = [...decl.sizes]
  switch (kindOf(decl)) {
    case 'embed': {
      const remote = decl.embed?.remote_url
      const previewOnly = decl.embed?.preview_only === true
      return {
        source: 'embed',
        sizes,
        refresh,
        embed: { url: decl.embed?.url ?? '', ...(remote ? { remote_url: remote } : null), ...(previewOnly ? { preview_only: true } : null) },
      }
    }
    case 'template': {
      const data = decl.template?.data_url
      return { source: 'template', sizes, refresh, template: { kind: decl.template?.kind ?? 'metric', ...(data ? { data_url: data } : null) } }
    }
    default:
      return { source: 'page', sizes, refresh, ...(decl.page?.hosting ? { hosting: decl.page.hosting } : null) }
  }
}

/** The one paragraph of the confirm before a declaration that covers several sizes is removed. */
export function removeWidgetBody(decl: Pick<WidgetDecl, 'name' | 'sizes'>): string {
  return t('wrows.removeBody', { name: decl.name, sizes: sizeList(decl.sizes) })
}

// ---- lint & measured check badges ----

export type BadgeTone = 'ok' | 'warn' | 'bad' | 'neutral' | 'wait'

export interface CheckBadge {
  tone: BadgeTone
  label: string
  hint?: string
}

const DEVICE_NAME: Record<string, string> = {
  get desktop() { return t('wrows.dev.desktop') },
  get tablet() { return t('wrows.dev.tablet') },
  get phone() { return t('wrows.dev.phone') },
}

function measuredFailHint(check: WidgetCheckResponse, size: WidgetSize): string | undefined {
  const failing = check.reports.filter((r) => r.size === size && !r.stale && (r.empty || r.overflow_x > 0 || r.overflow_y > 0))
  if (failing.length === 0) return undefined
  return failing
    .map((r) => {
      const dev = DEVICE_NAME[r.device] ?? r.device
      if (r.empty) return t('wrows.failEmpty', { dev })
      const parts: string[] = []
      if (r.overflow_x > 0) parts.push(t('wrows.failOverflowX', { px: r.overflow_x }))
      if (r.overflow_y > 0) parts.push(t('wrows.failOverflowY', { px: r.overflow_y }))
      return t('wrows.failOverflow', { dev, parts: parts.join('、') })
    })
    .join('；')
}

function measuredBadge(
  check: WidgetCheckResponse | null,
  size: WidgetSize,
  noneLabel: string,
  passLabel: string,
): CheckBadge {
  const s = check?.sizes.find((x) => x.size === size)
  if (!check || !s || s.measured === 'none') {
    return { tone: 'wait', label: noneLabel, hint: t('wrows.measuredNoneHint') }
  }
  if (s.measured === 'pass') return { tone: 'ok', label: passLabel }
  if (s.measured === 'stale') {
    return { tone: 'neutral', label: t('wrows.measuredStale'), hint: t('wrows.measuredStaleHint') }
  }
  const current = check.reports.filter((r) => r.size === size && !r.stale)
  const hasOverflow = current.some((r) => r.overflow_x > 0 || r.overflow_y > 0)
  const hasEmpty = current.some((r) => r.empty)
  return {
    tone: 'warn',
    label: hasOverflow ? t('wrows.measuredOverflow') : hasEmpty ? t('wrows.measuredEmpty') : t('wrows.measuredFail'),
    hint: measuredFailHint(check, size),
  }
}

/** Status badge shown on a template widget row. */
export function templateMeasuredBadge(check: WidgetCheckResponse | null, size: WidgetSize): CheckBadge {
  return measuredBadge(check, size, t('wrows.measuredNone'), t('wrows.measuredPass'))
}

/** Status badge shown beside the `/w/...` address on a free-form page widget row. */
export function pageAddressBadge(check: WidgetCheckResponse | null, size: WidgetSize): CheckBadge {
  return measuredBadge(check, size, t('wrows.measuredNone'), t('wrows.measuredNoOverflow'))
}

/** Combined lint + measured badge shown beside the refresh selector on a free-form page widget row. */
export function pageCheckBadge(check: WidgetCheckResponse | null, size: WidgetSize): CheckBadge {
  const s = check?.sizes.find((x) => x.size === size)
  if (!check || !s) {
    return { tone: 'wait', label: t('wrows.checkNone'), hint: t('wrows.checkNoneHint') }
  }
  if (s.lint === 'pass' && s.measured === 'pass') {
    return { tone: 'ok', label: t('wrows.checkAllPass') }
  }
  if (s.lint === 'fail') {
    const count = check.lint?.findings.length ?? 0
    return { tone: 'bad', label: t('wrows.lintBad', { count }), hint: t('wrows.lintBadHint') }
  }
  if (s.lint === 'none' && s.measured === 'pass') {
    return { tone: 'ok', label: t('wrows.checkMeasuredPass') }
  }
  if (s.lint === 'pass') {
    if (s.measured === 'stale') return { tone: 'neutral', label: t('wrows.checkLintPassMeasuredStale') }
    if (s.measured === 'fail') return { tone: 'warn', label: t('wrows.checkLintPassMeasuredFail') }
    return { tone: 'neutral', label: t('wrows.checkLintPassMeasuredNone') }
  }
  if (s.measured === 'stale') return { tone: 'neutral', label: t('wrows.measuredStale') }
  if (s.measured === 'fail') return { tone: 'warn', label: t('wrows.checkMeasuredFail') }
  return { tone: 'wait', label: t('wrows.checkNone'), hint: t('wrows.checkNoneHint') }
}
