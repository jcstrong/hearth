import { dims } from '../grid/sizes'
import { cropFor as cropOfSize } from '../lib/crop'
import type {
  HomeApp,
  Integration,
  WidgetCheckResponse,
  WidgetCrop,
  WidgetDecl,
  WidgetSize,
  WidgetSource,
  WidgetTemplateKind,
  WidgetUpsertRequest,
} from '../lib/types'
import { isPreviewPage as isPreviewPageOf, widgetFor } from '../lib/widget'
import { formatAgentIntegrationsHint } from './preview'

// What the app page shows of an app's widgets: one row per size, and the
// words and the requests that go with them. Pure; the page does the rest.

/** Which of the three kinds of widget a declaration is; one from before they had a source is a page. */
export type WidgetKind = WidgetSource
export const kindOf = (decl: Pick<WidgetDecl, 'source'>): WidgetKind => decl.source ?? 'page'

const SIZE_ORDER: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']
const SOURCE_TEXT: Record<WidgetKind, string> = { embed: '页面区域', template: '结构化模板', page: '自由组件页' }
const TEMPLATE_TEXT: Record<WidgetTemplateKind, string> = { metric: '数值卡', list: '列表', status: '状态' }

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
  return SIZE_ORDER.map((size) => {
    const decl = widgetFor(app, size)
    const kind = decl ? kindOf(decl) : null
    const [w, h] = dims(size, false)
    return { size, decl, kind, grid: `${w} × ${h}`, source: kind ? SOURCE_TEXT[kind] : null, crop: decl && kind === 'embed' ? cropFor(decl.embed, size) : null }
  })
}

export const sourceText = (kind: WidgetKind): string => SOURCE_TEXT[kind]
export const templateText = (kind: WidgetTemplateKind | undefined): string => TEMPLATE_TEXT[kind ?? 'metric']

/** "S、M" for the sizes a declaration covers. */
export const sizeList = (sizes: readonly WidgetSize[]): string => sizes.map((s) => s.toUpperCase()).join('、')

/** What is said when a declaration is removed: the sizes that lose their page, or the page that was for the preview alone. */
export const removedWidgetText = (decl: Pick<WidgetDecl, 'name' | 'sizes'>): string =>
  decl.sizes.length > 0 ? `已移除 ${sizeList(decl.sizes)} 组件` : `已移除预览页「${decl.name}」`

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
  row.used ? '仅用于交互预览，不出现在主屏卡片' : '预览地址没有指向它，空格预览不会显示它'

/**
 * The badge beside the address of a page hosted for the preview alone: what
 * the lint found when it was registered. Nothing measures it in a browser,
 * as it has no card.
 */
export function previewPageBadge(check: WidgetCheckResponse | null): CheckBadge {
  const findings = check?.lint?.findings
  if (findings === undefined || findings === null) return { tone: 'wait', label: '尚无 lint 结果', hint: '登记页面时静态检查的结果会显示在这里' }
  if (findings.length === 0) return { tone: 'ok', label: '静态 lint 通过' }
  return { tone: 'bad', label: `lint 有 ${findings.length} 处发现`, hint: '下方列出了静态检查发现与修改建议' }
}

// ---- how often a widget refreshes ----

export interface RefreshOption {
  value: number
  label: string
}

/** The levels the page offers (待拍板 W11): real-time, then every 5 minutes, hour, 6 hours, day. */
export const REFRESH_LEVELS: readonly RefreshOption[] = [
  { value: 60, label: '实时' },
  { value: 300, label: '每 5 分钟' },
  { value: 3600, label: '每 1 小时' },
  { value: 21600, label: '每 6 小时' },
  { value: 86400, label: '每天' },
]
export const NO_REFRESH = 0

/** "每 6 小时刷新" for a level; "不自动刷新" for 0; the interval spelled out when it is none of them. */
export function refreshLabel(seconds: number): string {
  if (seconds === 0) return '不自动刷新'
  const level = REFRESH_LEVELS.find((l) => l.value === seconds)
  if (level) return `${level.label}刷新`
  if (seconds % 86_400 === 0) return `每 ${seconds / 86_400} 天刷新`
  if (seconds % 3_600 === 0) return `每 ${seconds / 3_600} 小时刷新`
  return `每 ${Math.round(seconds / 60)} 分钟刷新`
}

/**
 * What the refresh select offers for a declaration: the levels and
 * 不自动刷新, and — selected — the interval it has when that is none of them,
 * so what is on screen always says what is stored.
 */
export function refreshOptions(seconds: number): RefreshOption[] {
  const known = seconds === NO_REFRESH || REFRESH_LEVELS.some((l) => l.value === seconds)
  return [...REFRESH_LEVELS, { value: NO_REFRESH, label: '不自动刷新' }, ...(known ? [] : [{ value: seconds, label: refreshLabel(seconds) }])]
}

/** The line under a row's title. */
export function rowMeta(row: SizeRow): string {
  if (row.decl === null) return '一般配置 1–3 个尺寸即可；手机上 XL 自动降为 L'
  const refresh = refreshLabel(row.decl.refresh)
  if (row.kind === 'embed') return row.crop ? `${refresh} · 选区 ${Math.round(row.crop.w)} × ${Math.round(row.crop.h)}` : '尚未框选区域'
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

const CANVAS_TEXT: Record<WidgetSize, string> = { s: '212×212', m: '436×212', l: '436×436', xl: '884×436' }

/** What is copied for an agent (the wording of the settings sample). */
export function agentWidgetRequest(
  appId: string,
  size: WidgetSize,
  integrations: readonly Integration[] = [],
  appContextPrompt?: string,
): string {
  const sz = size.toUpperCase()
  const lines = [
    `请为本机 Hearth 应用 ${appId} 制作或修改 ${sz} 尺寸组件（逻辑画布 ${CANVAS_TEXT[size]}），按需求选择结构化模板（source=template）或自由组件页（source=page，Hearth 托管）。`,
    '',
    '执行步骤（Hearth 是本机已安装的本地服务与 CLI/MCP 工具，请勿联网搜索，也勿查阅 Hearth 源码）：',
    '1. 先运行 `hearth agent-docs` 阅读组件约定、kit 变量/类名与 lint 规则（如需最新状态可运行 `hearth app context ' + appId + ' --prompt` 或调用 MCP 工具 `app_context`）。',
    '2. 如需读取外部 API 且涉及密钥，用 MCP `app_set_meta` 或 CLI `hearth app meta ' + appId + ' --integration \'<name>|<url>|<note>|<auth_kind>|<auth_name>\'`（后两段可省）登记集成代理，都可预设 auth_kind/auth_name；页面内免密请求 `/api/apps/' + appId + '/integrations/<name>/proxy/<path>`，切勿将密钥写入 HTML。',
    '3. 调用 MCP 工具 `widget_set`（或 CLI `hearth app widget set ' + appId + ' <name> --source page|template --sizes ' + size + ' --file <path> --agent <你的名字>`）直接落库；严禁为挂组件新建假 App。',
    '4. 完成标准：写入返回 `applied` 且 `warnings` 中 lint 警告清零（如有警告按 `fix_hint` 修复后重提）；对返回的预览地址（`preview_url`）验证 HTTP 200（如有集成代理同时确认接口连通）；确认页面按画布自适应、无溢出、无硬编码颜色。',
    '5. 完成后回复用户：`change_id`（便于 `hearth change revert <change_id>` 回滚）、组件名与预览地址；如集成 API 需用户在「设置 › 应用详情 › 集成的 API」补填密钥请一并说明。',
  ]
  const body = lines.join('\n')
  const ctx = appContextPrompt?.trim()
  if (ctx) return `${body}\n\n---\n${ctx}`
  return body + formatAgentIntegrationsHint(appId, integrations)
}

/** The one paragraph of the confirm before a declaration that covers several sizes is removed. */
export function removeWidgetBody(decl: Pick<WidgetDecl, 'name' | 'sizes'>): string {
  return `「${decl.name}」同时用于 ${sizeList(decl.sizes)}，移除后这几个尺寸都不再显示组件。主屏上的位置不变。`
}

// ---- lint & measured check badges ----

export type BadgeTone = 'ok' | 'warn' | 'bad' | 'neutral' | 'wait'

export interface CheckBadge {
  tone: BadgeTone
  label: string
  hint?: string
}

const DEVICE_NAME: Record<string, string> = { desktop: '桌面', tablet: '平板', phone: '手机' }

function measuredFailHint(check: WidgetCheckResponse, size: WidgetSize): string | undefined {
  const failing = check.reports.filter((r) => r.size === size && !r.stale && (r.empty || r.overflow_x > 0 || r.overflow_y > 0))
  if (failing.length === 0) return undefined
  return failing
    .map((r) => {
      const dev = DEVICE_NAME[r.device] ?? r.device
      if (r.empty) return `${dev}页面空白`
      const parts: string[] = []
      if (r.overflow_x > 0) parts.push(`横向 ${r.overflow_x}px`)
      if (r.overflow_y > 0) parts.push(`纵向 ${r.overflow_y}px`)
      return `${dev}溢出 ${parts.join('、')}`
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
    return { tone: 'wait', label: noneLabel, hint: '浏览器实测的结果会显示在这里' }
  }
  if (s.measured === 'pass') return { tone: 'ok', label: passLabel }
  if (s.measured === 'stale') {
    return { tone: 'neutral', label: '实测结果早于当前版本', hint: '页面更新后还没有在浏览器里重新打开' }
  }
  const current = check.reports.filter((r) => r.size === size && !r.stale)
  const hasOverflow = current.some((r) => r.overflow_x > 0 || r.overflow_y > 0)
  const hasEmpty = current.some((r) => r.empty)
  return {
    tone: 'warn',
    label: hasOverflow ? '实测有溢出' : hasEmpty ? '实测空白' : '实测未通过',
    hint: measuredFailHint(check, size),
  }
}

/** Status badge shown on a template widget row. */
export function templateMeasuredBadge(check: WidgetCheckResponse | null, size: WidgetSize): CheckBadge {
  return measuredBadge(check, size, '尚无实测结果', '已通过实测')
}

/** Status badge shown beside the `/w/...` address on a free-form page widget row. */
export function pageAddressBadge(check: WidgetCheckResponse | null, size: WidgetSize): CheckBadge {
  return measuredBadge(check, size, '尚无实测结果', '无溢出')
}

/** Combined lint + measured badge shown beside the refresh selector on a free-form page widget row. */
export function pageCheckBadge(check: WidgetCheckResponse | null, size: WidgetSize): CheckBadge {
  const s = check?.sizes.find((x) => x.size === size)
  if (!check || !s) {
    return { tone: 'wait', label: '尚无 lint 与实测结果', hint: '静态检查与浏览器实测的结果会显示在这里' }
  }
  if (s.lint === 'pass' && s.measured === 'pass') {
    return { tone: 'ok', label: '静态 lint 与浏览器实测均通过' }
  }
  if (s.lint === 'fail') {
    const count = check.lint?.findings.length ?? 0
    return { tone: 'bad', label: `lint 有 ${count} 处发现`, hint: '下方列出了静态检查发现与修改建议' }
  }
  if (s.lint === 'none' && s.measured === 'pass') {
    return { tone: 'ok', label: '浏览器实测通过' }
  }
  if (s.lint === 'pass') {
    if (s.measured === 'stale') return { tone: 'neutral', label: '静态 lint 通过 · 实测结果早于当前版本' }
    if (s.measured === 'fail') return { tone: 'warn', label: '静态 lint 通过 · 浏览器实测未通过' }
    return { tone: 'neutral', label: '静态 lint 通过 · 尚无实测结果' }
  }
  if (s.measured === 'stale') return { tone: 'neutral', label: '实测结果早于当前版本' }
  if (s.measured === 'fail') return { tone: 'warn', label: '浏览器实测未通过' }
  return { tone: 'wait', label: '尚无 lint 与实测结果', hint: '静态检查与浏览器实测的结果会显示在这里' }
}
