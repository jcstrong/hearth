import { cropProblem } from './crop'
import { MOCK_KIT_CSS, validLinkUrl, widgetsError, type MockApp } from './mock-v1'
import type {
  Change,
  Device,
  DeviceClass,
  EmbedCheck,
  HomeApp,
  Mode,
  TokenSet,
  WidgetCheckResponse,
  WidgetCrop,
  WidgetDecl,
  WidgetEmbed,
  WidgetLintRecord,
  WidgetReport,
  WidgetSize,
  WidgetSizeCheck,
  WidgetSource,
  WidgetTemplateKind,
} from './types'

// The widget routes of the mock (P6): putting, removing and cropping a
// declaration, and the server's look at an embedded page; plus the pages that
// an embedded frame shows in place of a real one — the demo page for the
// cropped card, the picker and the interactive preview, and the one that
// never arrives for a service that does not answer. mock.ts owns the db and
// the route table and calls into this file; nothing here imports mock.ts, so
// the two never form an import cycle.

type Body = Record<string, unknown>

/** What a mock write answers with; the same shape as mock.ts's. */
export interface WriteOut<T> {
  status: 'applied' | 'dry_run'
  change_id?: string
  warnings?: string[]
  result: T
}

/** What the widget routes lend from mock.ts. */
export interface WidgetHost {
  /** The apps as they are stored. */
  apps: () => MockApp[]
  /** The app as its routes answer with it; fails when there is none. */
  view: (id: string) => HomeApp
  /** Runs a write; with dryRun nothing is kept or announced. */
  transact: <T>(dryRun: boolean, fn: () => Omit<WriteOut<T>, 'status'>) => WriteOut<T>
  /** Persists a write without creating a change record. */
  apply: <T>(fn: () => T) => T
  /** What a change of kind app keeps of an app, before and after. */
  snapshot: (target: string) => unknown
  record: (actor: string, kind: Change['kind'], target: string, summary: string, before: unknown, after: unknown) => Change
  announce: (kind: Change['kind'], target: string, actor: string) => void
  fail: (status: number, code: string, message: string, fixHint: string) => never
}

export interface WidgetRoute {
  method: string
  re: RegExp
  run: (m: RegExpMatchArray, url: URL, body: Body) => unknown
}

const ACTOR = 'user'
const SIZES: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']
const DEVICES: readonly DeviceClass[] = ['desktop', 'tablet', 'phone']
const VIEWPORT_RE = /^[0-9]{1,5}x[0-9]{1,5}$/
const REPORT_MAX = 16
const TEMPLATE_KINDS: readonly string[] = ['metric', 'list', 'status']
const NAME_RE = /^[a-z0-9][a-z0-9-]{0,31}$/
const HINT = 'name like "region-m", sizes from s,m,l,xl, refresh 0 or 60–86400'
const URL_HINT = 'use a full http(s) URL like http://192.168.1.10:8096/'

const sourceOf = (w: WidgetDecl): WidgetSource => w.source ?? 'page'

function requireApp(h: WidgetHost, id: string): MockApp {
  return h.apps().find((a) => a.id === id) ?? h.fail(404, 'app_not_found', `应用 ${id} 不存在`, '用 hearth app list 查看已登记的应用')
}

/**
 * Changes the widgets of `app` the way the server records it: one change of
 * kind app with the whole list before and after, so the change log undoes it.
 */
function changeWidgets(h: WidgetHost, app: MockApp, summary: string, edit: (widgets: WidgetDecl[]) => void): Omit<WriteOut<HomeApp>, 'status'> {
  const target = `app:${app.id}`
  const before = h.snapshot(target)
  edit(app.widgets)
  const after = h.snapshot(target)
  if (JSON.stringify(before) === JSON.stringify(after)) return { warnings: ['没有变化，未记录变更'], result: h.view(app.id) }
  const change = h.record(ACTOR, 'app', target, summary, before, after)
  h.announce('app', target, ACTOR)
  return { change_id: change.id, result: h.view(app.id) }
}

// ---- the declaration a request asks for ----

function sizesOf(h: WidgetHost, name: string, raw: unknown, allowEmpty = false): WidgetSize[] {
  if (!Array.isArray(raw) || raw.length === 0) {
    if (allowEmpty) return []
    h.fail(400, 'invalid_widget', `widget "${name}" declares no sizes`, HINT)
  }
  const sizes: WidgetSize[] = []
  for (const s of raw as string[]) {
    if (!SIZES.includes(s as WidgetSize)) h.fail(400, 'invalid_widget', `widget "${name}" uses size "${String(s)}"; only s, m, l, xl are allowed`, HINT)
    if (sizes.includes(s as WidgetSize)) h.fail(400, 'invalid_widget', `widget "${name}" declares size ${s} twice`, HINT)
    sizes.push(s as WidgetSize)
  }
  return sizes
}

function text(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

/** Where a page app's own address is, when the request gives none. */
function fallbackEmbedUrl(app: Pick<MockApp, 'url' | 'remote_url' | 'local_url'>): string {
  return text(app.url) || text(app.remote_url) || text(app.local_url)
}

/** The crops of the declaration replaced, unless the request brings its own or the address changed under them. */
function carryCrops(next: WidgetEmbed, prev: WidgetEmbed | undefined): WidgetEmbed {
  if (!prev) return next
  if (next.url !== prev.url) return next
  if (next.crop === undefined) next.crop = prev.crop
  if (next.crops === undefined) next.crops = prev.crops
  return next
}

function checkCrops(h: WidgetHost, name: string, embed: WidgetEmbed): void {
  const bad = (message: string, hint: string): never => h.fail(400, 'invalid_widget', message, hint)
  if (embed.crop !== undefined && cropProblem(embed.crop)) bad(`embed widget "${name}" has an invalid crop`, 'draw the crop again')
  for (const size of Object.keys(embed.crops ?? {})) {
    if (!SIZES.includes(size as WidgetSize)) bad(`embed widget "${name}" has a crop for size "${size}"; only s, m, l, xl are allowed`, HINT)
  }
  for (const size of SIZES) {
    const c = embed.crops?.[size]
    if (c !== undefined && cropProblem(c)) bad(`embed widget "${name}" has an invalid crop for size ${size}`, 'draw the crop again')
  }
}

/** The declaration a put asks for, checked the way the server checks one. `prev` is the declaration of the same name, if there is one. */
function declaration(h: WidgetHost, app: MockApp, name: string, prev: WidgetDecl | undefined, req: Body): WidgetDecl {
  const bad = (message: string, hint: string): never => h.fail(400, 'invalid_widget', message, hint)
  if (!NAME_RE.test(name)) bad(`widget name "${name}" must match [a-z0-9][a-z0-9-]{0,31}`, HINT)
  const asPreview = req.as_preview === true
  let source = text(req.source)
  if (source === '') source = req.embed !== undefined ? 'embed' : req.template !== undefined ? 'template' : 'page'
  let hostingHint = text(req.hosting)
  if (hostingHint === '' && (text(req.html) || text(req.static_path))) hostingHint = 'hearth'
  if (hostingHint === '' && source === 'page') {
    const wasPage = prev !== undefined && (prev.source ?? 'page') === 'page'
    hostingHint = wasPage ? (prev?.page?.hosting ?? 'app') : app.kind === 'service' || app.kind === 'static' ? 'app' : 'hearth'
  }
  if (asPreview && (source !== 'page' || hostingHint !== 'hearth')) {
    bad('as_preview is only supported for Hearth-hosted page widgets (source=page, hosting=hearth)', 'pass html or static_path and omit source or set source=page')
  }
  const refresh = req.refresh ?? 0
  const decl: WidgetDecl = { name, source: source as WidgetSource, sizes: sizesOf(h, name, req.sizes, asPreview), refresh: refresh as number }

  switch (source) {
    case 'embed': {
      const e = (req.embed ?? {}) as Partial<WidgetEmbed>
      const embed: WidgetEmbed = { url: text(e.url) }
      const remote = text(e.remote_url)
      if (remote) embed.remote_url = remote
      if (!embed.url) embed.url = fallbackEmbedUrl(app)
      if (!embed.url) bad('embed widget requires embed.url', 'pass embed.url pointing to the target http(s) page')
      if (!validLinkUrl(embed.url)) bad(`embed widget "${name}" has invalid url: ${embed.url}`, URL_HINT)
      if (embed.remote_url && !validLinkUrl(embed.remote_url)) bad(`embed widget "${name}" has invalid remote_url: ${embed.remote_url}`, URL_HINT)
      if (e.crop != null) embed.crop = structuredClone(e.crop) as WidgetCrop
      if (e.crops != null) embed.crops = structuredClone(e.crops) as WidgetEmbed['crops']
      if (e.preview_only === true) embed.preview_only = true
      checkCrops(h, name, embed)
      decl.embed = carryCrops(embed, prev?.embed)
      break
    }
    case 'template': {
      const t = (req.template ?? {}) as Record<string, unknown>
      if (req.template === undefined) bad('template widget requires template.kind', 'pass template.kind: metric, list or status')
      const kind = text(t.kind)
      if (!TEMPLATE_KINDS.includes(kind)) bad(`template widget "${name}" has unknown kind "${kind}"`, 'use template.kind: metric, list or status')
      const dataUrl = text(t.data_url)
      if (dataUrl && !validLinkUrl(dataUrl)) bad(`template widget "${name}" has invalid data_url: ${dataUrl}`, URL_HINT)
      decl.template = dataUrl ? { kind: kind as WidgetTemplateKind, data_url: dataUrl } : { kind: kind as WidgetTemplateKind }
      break
    }
    case 'page': {
      let hosting = text(req.hosting)
      if (text(req.html) || text(req.static_path)) {
        if (hosting !== '' && hosting !== 'hearth') bad('html/static_path cannot be combined with hosting=app', 'omit hosting or use hosting=hearth')
        hosting = 'hearth'
      }
      if (hosting === '') {
        const wasPage = prev !== undefined && (prev.source ?? 'page') === 'page'
        hosting = wasPage ? (prev?.page?.hosting ?? 'app') : app.kind === 'service' || app.kind === 'static' ? 'app' : 'hearth'
      }
      if (hosting === 'app') {
        if (app.kind !== 'service' && app.kind !== 'static') {
          h.fail(409, 'app_kind_mismatch', `widget "${name}" uses app-hosted pages, which only service and static apps provide`, 'use widget_set with source=embed, source=template, or source=page (Hearth-hosted html/static_path) on link apps')
        }
        decl.page = { hosting: 'app' }
      } else if (hosting === 'hearth') {
        if (!text(req.html) && !text(req.static_path)) {
          // Sizes and refresh can be changed without uploading the page again, once a version is hosted.
          if (prev?.page?.hosting === 'hearth' && (prev.page.version ?? 0) > 0) decl.page = { ...prev.page }
          else bad('hearth-hosted page widget requires html or static_path', 'pass inline html or an absolute static_path to host the widget page in Hearth')
        } else {
          decl.page = { hosting: 'hearth', version: (prev?.page?.version ?? 0) + 1, entry: text(req.entry) || 'index.html' }
        }
      } else bad(`unknown page hosting "${hosting}"`, 'use hosting hearth or app')
      break
    }
    default:
      bad(`unknown widget source "${source}"`, HINT)
  }
  const problem = widgetsError([decl])
  if (problem) bad(problem.message, problem.hint)
  return decl
}

// ---- the routes ----

/** PUT /api/apps/{id}/widgets/{name}: registers a declaration or replaces the one of that name. */
function putWidget(h: WidgetHost, id: string, rawName: string, body: Body): WriteOut<HomeApp> {
  const { dry_run, ...req } = body
  return h.transact(dry_run === true, () => {
    const name = text(rawName)
    const app = requireApp(h, id)
    const prev = app.widgets.find((w) => w.name === name)
    const decl = declaration(h, app, name, prev, req)
    const taken = app.widgets.find((w) => w.name !== name && w.sizes.some((s) => decl.sizes.includes(s)))
    if (taken) {
      const size = taken.sizes.find((s) => decl.sizes.includes(s)) as string
      h.fail(409, 'widget_size_taken', `size ${size} is declared by both "${taken.name}" and "${name}"`, `size ${size} is already declared by "${taken.name}"`)
    }
    return changeWidgets(h, app, `配置 ${app.name} 的组件 ${name}（${decl.source ?? 'page'}）`, (list) => {
      const i = list.findIndex((w) => w.name === name)
      if (i >= 0) list[i] = decl
      else list.push(decl)
      if (decl.source === 'page' && decl.page?.hosting === 'hearth' && (text(req.html) || text(req.static_path))) {
        app.page_installed_at = { ...app.page_installed_at, [name]: Date.now() }
        if (app.widget_lints) delete app.widget_lints[name]
      }
      if (req.as_preview === true) {
        app.preview_url = `/w/${app.id}/${name}`
      }
    })
  })
}

/** DELETE /api/apps/{id}/widgets/{name}; ?dry_run=true only says what it would do. */
function removeWidget(h: WidgetHost, id: string, rawName: string, dryRun: boolean): WriteOut<HomeApp> {
  return h.transact(dryRun, () => {
    const name = text(rawName)
    const app = requireApp(h, id)
    if (!app.widgets.some((w) => w.name === name)) h.fail(404, 'widget_not_found', `app "${id}" has no size page "${name}"`, '')
    return changeWidgets(h, app, `移除 ${app.name} 的组件 ${name}`, (list) => {
      list.splice(
        list.findIndex((w) => w.name === name),
        1,
      )
    })
  })
}

/**
 * PUT /api/apps/{id}/widgets/{name}/crop: {"size":"m","crop":{…}}. A crop
 * left out or null clears the size's. Taking it away also takes the default
 * crop out of its way: the default is first written into every other declared
 * size that still relied on it.
 */
function putCrop(h: WidgetHost, id: string, rawName: string, body: Body): WriteOut<HomeApp> {
  const { dry_run, ...req } = body
  return h.transact(dry_run === true, () => {
    const name = text(rawName)
    const app = requireApp(h, id)
    const size = text(req.size) as WidgetSize
    if (!SIZES.includes(size)) h.fail(400, 'invalid_size', `size "${text(req.size)}" is invalid`, 'use one of s, m, l, xl')
    const raw = req.crop
    if (raw != null && cropProblem(raw as WidgetCrop)) h.fail(400, 'invalid_widget', `widget "${name}" has an invalid crop for size ${size}`, 'draw the crop again')

    const decl = app.widgets.find((w) => w.name === name) ?? h.fail(404, 'widget_not_found', `app "${id}" has no size page "${name}"`, '')
    if (sourceOf(decl) !== 'embed' || !decl.embed) {
      h.fail(400, 'invalid_widget', `widget "${name}" is a ${sourceOf(decl)} widget; only an embed widget has a page to frame`, 'register it with source=embed first')
    }
    if (!decl.sizes.includes(size)) {
      h.fail(400, 'invalid_size', `widget "${name}" does not cover size ${size} (it covers ${decl.sizes.join(', ')})`, `add size ${size} to the widget first, or frame one of: ${decl.sizes.join(', ')}`)
    }
    const upper = size.toUpperCase()
    const summary = raw == null ? `清除 ${app.name} 的组件 ${name} 在 ${upper} 上的框选` : `框选 ${app.name} 的组件 ${name}（${upper}）`
    return changeWidgets(h, app, summary, () => {
      const embed = decl.embed as WidgetEmbed
      const crops = { ...(embed.crops ?? {}) }
      if (raw != null) {
        crops[size] = structuredClone(raw) as WidgetCrop
      } else {
        delete crops[size]
        if (embed.crop !== undefined) {
          for (const other of decl.sizes) {
            if (other !== size && crops[other] === undefined) crops[other] = embed.crop
          }
          delete embed.crop
        }
      }
      // As the server sends it: no crop on any size is no `crops` key at all.
      if (Object.keys(crops).length === 0) delete embed.crops
      else embed.crops = crops
    })
  })
}

/** Whether an address is of a service that does not answer: its path has "down" or "offline" in it. The embed check cannot reach it, and the page shown for it never arrives. */
export const embedUnreachable = (url: string): boolean => /down|offline/i.test(url)

/**
 * GET /api/apps/{id}/widgets/{name}/embed-check. The mock has no network to
 * ask, so what the page would say is read off its address: a path with
 * "deny" or "xfo" in it refuses by X-Frame-Options, "csp" or "ancestors" by
 * frame-ancestors, "down" or "offline" cannot be reached (embedUnreachable);
 * anything else allows.
 */
function embedCheck(h: WidgetHost, id: string, rawName: string): EmbedCheck {
  const name = text(rawName)
  const app = requireApp(h, id)
  const decl = app.widgets.find((w) => w.name === name) ?? h.fail(404, 'widget_not_found', `app "${id}" has no size page "${name}"`, '')
  if (sourceOf(decl) !== 'embed' || !decl.embed) {
    h.fail(400, 'invalid_widget', `widget "${name}" is a ${sourceOf(decl)} widget; only an embed widget has a page to frame`, 'register it with source=embed first')
  }
  const url = (decl.embed as WidgetEmbed).url
  const res: EmbedCheck = { url, reachable: false, status: null, x_frame_options: null, frame_ancestors: null, embeddable: false, reason: 'invalid_url', checked_at: Date.now() }
  if (!validLinkUrl(url)) return res
  if (/deny|xfo/i.test(url)) return { ...res, reachable: true, status: 200, x_frame_options: 'DENY', reason: 'x_frame_options' }
  if (/csp|ancestors/i.test(url)) return { ...res, reachable: true, status: 200, frame_ancestors: "'self'", reason: 'frame_ancestors' }
  if (embedUnreachable(url)) return { ...res, reason: 'unreachable' }
  return { ...res, reachable: true, status: 200, embeddable: true, reason: 'ok' }
}

function lintVerdict(lint: WidgetLintRecord | null): WidgetSizeCheck['lint'] {
  if (lint === null) return 'none'
  return lint.findings.length > 0 ? 'fail' : 'pass'
}

function measuredVerdict(reports: readonly WidgetReport[], size: WidgetSize): WidgetSizeCheck['measured'] {
  const forSize = reports.filter((r) => r.size === size)
  if (forSize.length === 0) return 'none'
  const current = forSize.filter((r) => !r.stale)
  if (current.length === 0) return 'stale'
  if (current.some((r) => r.overflow_x > 0 || r.overflow_y > 0 || r.empty)) return 'fail'
  return 'pass'
}

/**
 * Reports stored on `app` for `decls`, sorted by declaration order, then
 * size (s -> xl), then device (desktop -> tablet -> phone).
 */
export function appWidgetReports(app: MockApp, decls: readonly WidgetDecl[] = app.widgets): WidgetReport[] {
  const raw = app.widget_reports ?? []
  if (raw.length === 0 || decls.length === 0) return []
  const byName = new Map(decls.map((w, i) => [w.name, { decl: w, idx: i }]))
  const out: WidgetReport[] = []
  for (const r of raw) {
    const entry = byName.get(r.widget)
    if (!entry || !entry.decl.sizes.includes(r.size)) continue
    const installedAt = entry.decl.source === 'page' && entry.decl.page?.hosting === 'hearth' ? (app.page_installed_at?.[r.widget] ?? 0) : 0
    out.push({
      ...r,
      stale: r.stale || (installedAt > 0 && r.reported_at < installedAt),
    })
  }
  out.sort((a, b) => {
    if (a.widget !== b.widget) return (byName.get(a.widget)?.idx ?? 0) - (byName.get(b.widget)?.idx ?? 0)
    if (a.size !== b.size) return SIZES.indexOf(a.size) - SIZES.indexOf(b.size)
    return DEVICES.indexOf(a.device) - DEVICES.indexOf(b.device)
  })
  return out
}

/** GET /api/apps/{id}/widgets/{name}/check. */
function getWidgetCheck(h: WidgetHost, id: string, rawName: string): WidgetCheckResponse {
  const name = text(rawName)
  const app = requireApp(h, id)
  const decl = app.widgets.find((w) => w.name === name) ?? h.fail(404, 'widget_not_found', `app "${id}" has no size page "${name}"`, '')
  let lint: WidgetLintRecord | null = null
  if ((decl.source ?? 'page') === 'page' && decl.page?.hosting === 'hearth') {
    const stored = app.widget_lints?.[name]
    if (stored && stored.version === (decl.page?.version ?? 0)) {
      lint = { ...stored, findings: stored.findings ?? [] }
    }
  }
  const reports = appWidgetReports(app, [decl])
  const sizes: WidgetSizeCheck[] = decl.sizes.map((sz) => ({
    size: sz,
    lint: lintVerdict(lint),
    measured: measuredVerdict(reports, sz),
  }))
  return { widget: name, lint, reports, sizes }
}

/** POST /api/apps/{id}/widgets/{name}/reports. */
function postWidgetReports(h: WidgetHost, id: string, rawName: string, body: unknown): { saved: number } {
  if (!Array.isArray(body)) {
    h.fail(400, 'invalid_argument', 'reports must be a JSON array', 'send an array of measurements')
  }
  if (body.length > REPORT_MAX) {
    h.fail(400, 'invalid_argument', `${body.length} reports in one request, at most ${REPORT_MAX}`, `send at most ${REPORT_MAX} size × device pairs`)
  }
  const name = text(rawName)
  const app = requireApp(h, id)
  const decl = app.widgets.find((w) => w.name === name) ?? h.fail(404, 'widget_not_found', `app "${id}" has no size page "${name}"`, '')

  const now = Date.now()
  const validated: WidgetReport[] = body.map((raw, i) => {
    if (typeof raw !== 'object' || raw === null) {
      h.fail(400, 'invalid_argument', `reports[${i}]: must be an object`, 'pass measurement object')
    }
    const r = raw as Record<string, unknown>
    const sz = typeof r.size === 'string' ? r.size : ''
    if (!SIZES.includes(sz as WidgetSize) || !decl.sizes.includes(sz as WidgetSize)) {
      h.fail(400, 'invalid_size', `reports[${i}]: size "${sz}" is not one the widget is declared for`, `report a size the widget declares: ${decl.sizes.join(', ')}`)
    }
    const dev = typeof r.device === 'string' ? r.device : ''
    if (!DEVICES.includes(dev as DeviceClass)) {
      h.fail(400, 'invalid_device', `reports[${i}]: device "${dev}" is not one of desktop, tablet, phone`, 'send desktop, tablet or phone')
    }
    const vp = r.viewport === undefined ? '' : typeof r.viewport === 'string' ? r.viewport : null
    if (vp === null || (vp !== '' && !VIEWPORT_RE.test(vp))) {
      h.fail(400, 'invalid_argument', `reports[${i}]: viewport is not <width>x<height> in px`, 'send "<width>x<height>" or leave it out')
    }
    if (typeof r.overflow_x !== 'number' || !Number.isInteger(r.overflow_x) || r.overflow_x < 0 ||
        typeof r.overflow_y !== 'number' || !Number.isInteger(r.overflow_y) || r.overflow_y < 0) {
      h.fail(400, 'invalid_argument', `reports[${i}]: overflow_x and overflow_y must be non-negative integers`, 'send pixels, 0 when not overflowing')
    }
    if (typeof r.empty !== 'boolean') {
      h.fail(400, 'invalid_argument', `reports[${i}]: empty must be boolean`, 'send true or false')
    }
    return {
      widget: name,
      size: sz as WidgetSize,
      device: dev as DeviceClass,
      viewport: vp,
      overflow_x: r.overflow_x,
      overflow_y: r.overflow_y,
      empty: r.empty,
      reported_at: now,
      stale: false,
    }
  })

  return h.apply(() => {
    const existing = [...(app.widget_reports ?? [])]
    for (const rep of validated) {
      const idx = existing.findIndex((x) => x.widget === rep.widget && x.size === rep.size && x.device === rep.device)
      if (idx >= 0) existing[idx] = rep
      else existing.push(rep)
    }
    app.widget_reports = existing
    return { saved: validated.length }
  })
}

/** The widget routes, to spread into the route table of mock.ts. */
export function widgetRoutes(h: WidgetHost): WidgetRoute[] {
  const id = (m: RegExpMatchArray): string => decodeURIComponent(m[1])
  const name = (m: RegExpMatchArray): string => decodeURIComponent(m[2])
  return [
    { method: 'PUT', re: /^\/api\/apps\/([^/]+)\/widgets\/([^/]+)$/, run: (m, _u, body) => putWidget(h, id(m), name(m), body) },
    { method: 'DELETE', re: /^\/api\/apps\/([^/]+)\/widgets\/([^/]+)$/, run: (m, url) => removeWidget(h, id(m), name(m), url.searchParams.get('dry_run') === 'true') },
    { method: 'PUT', re: /^\/api\/apps\/([^/]+)\/widgets\/([^/]+)\/crop$/, run: (m, _u, body) => putCrop(h, id(m), name(m), body) },
    { method: 'GET', re: /^\/api\/apps\/([^/]+)\/widgets\/([^/]+)\/embed-check$/, run: (m) => embedCheck(h, id(m), name(m)) },
    { method: 'GET', re: /^\/api\/apps\/([^/]+)\/widgets\/([^/]+)\/check$/, run: (m) => getWidgetCheck(h, id(m), name(m)) },
    { method: 'POST', re: /^\/api\/apps\/([^/]+)\/widgets\/([^/]+)\/reports$/, run: (m, _u, body) => postWidgetReports(h, id(m), name(m), body) },
  ]
}

// ---- the preview settings of a meta patch ----

export interface PreviewPatch {
  preview_url?: string
  preview_orientation?: string
}

/**
 * The preview settings of a PUT /meta body as they are stored: an http(s)
 * address or "" (the preview shows the app's own page), and "auto" kept as ""
 * so that choosing it over nothing is not a change. A string is why they are
 * not acceptable, with the server's code for each case.
 */
export function isMockHostedPreviewPath(v: string, appId?: string): boolean {
  const m = /^\/w\/([a-z0-9][a-z0-9-]{0,31})\/([a-z0-9][a-z0-9-]{0,31})(?:[/?].*)?$/.exec(v.trim())
  if (m === null) return false
  return appId === undefined || m[1] === appId
}

export function previewPatch(patch: Record<string, unknown>, appId?: string): PreviewPatch | { code: string; message: string; hint: string } {
  const out: PreviewPatch = {}
  if (patch.preview_url !== undefined) {
    const v = typeof patch.preview_url === 'string' ? patch.preview_url.trim() : ''
    if (typeof patch.preview_url !== 'string' || (v !== '' && !validLinkUrl(v) && !isMockHostedPreviewPath(v, appId))) {
      return { code: 'invalid_url', message: `preview_url "${String(patch.preview_url)}" is not an absolute http(s) address`, hint: URL_HINT }
    }
    out.preview_url = v
  }
  if (patch.preview_orientation !== undefined) {
    const v = typeof patch.preview_orientation === 'string' ? patch.preview_orientation.trim() : ''
    if (v === 'auto') out.preview_orientation = ''
    else if (v === '' || v === 'portrait' || v === 'landscape') out.preview_orientation = v
    else {
      return {
        code: 'invalid_orientation',
        message: `preview_orientation "${String(patch.preview_orientation)}" is not one of auto, portrait, landscape`,
        hint: 'use auto, portrait or landscape, or an empty string for auto',
      }
    }
  }
  return out
}

// ---- the page CropFrame and the picker show ----

// The demo page stands in for someone else's site, which does not use Hearth's tokens.
const DEMO = { bg: '#f3f5f9', panel: '#ffffff', ink: '#182338', dim: '#66748c', line: '#e3e8f0', brand: '#245fd6', brandSoft: '#eaf0fd', okBg: '#e2f5e8', ok: '#1d8a48', white: '#ffffff' } /* allow-color */

const esc = (s: string): string => s.replace(/[&<>"']/g, (c) => `&#${c.charCodeAt(0)};`)

/**
 * A page that is not Hearth's: what an embedded target looks like while the
 * mock runs, for the cropped card, the picker and the interactive preview. It
 * fills the width it is laid out at and is taller than one screen, so there is
 * something to crop everywhere. The time in its footer is the moment it was
 * written, so a reload shows. Near the top it has a button that counts its
 * presses and a field to type in: the preview can be tried on it — the page
 * answers a click, takes input, and scrolls.
 */
export function embedDemoHtml(appId: string, name: string, refWidth: number): string {
  const c = DEMO
  const rows = ['今日', '本周', '本月', '累计'].map((label, i) => `<div class="row"><span>${label}</span><span>${[12, 48, 203, 1876][i]}</span></div>`).join('')
  return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>${esc(appId)} · ${esc(name)}</title><style>
*{box-sizing:border-box}html,body{margin:0}
body{min-height:100vh;background:${c.bg};color:${c.ink};font:14px/1.5 -apple-system,"PingFang SC","Noto Sans SC",system-ui,sans-serif}
.top{background:${c.panel};border-bottom:1px solid ${c.line};padding:14px 18px;display:flex;align-items:center;gap:10px}
.top b{font-size:16px}.top span{margin-left:auto;color:${c.dim};font-size:12px;white-space:nowrap}
.wrap{padding:18px;max-width:100%}
.card{background:${c.panel};border:1px solid ${c.line};border-radius:12px;padding:16px;margin-bottom:14px}
.tag{display:inline-block;padding:2px 10px;border-radius:999px;background:${c.okBg};color:${c.ok};font-size:12px;font-weight:600}
.big{font-size:34px;font-weight:700;letter-spacing:.02em;margin-top:8px;line-height:1.1}
.lbl{font-size:12px;color:${c.dim};margin-top:6px}
.bar{height:6px;border-radius:3px;background:${c.bg};margin-top:12px;overflow:hidden}.bar i{display:block;height:100%;width:68%;border-radius:3px;background:${c.brand}}
.grid{display:grid;grid-template-columns:1fr 1fr;gap:10px}
.cell{background:${c.brandSoft};border-radius:9px;padding:10px}.cell b{font-size:20px;display:block}
.row{display:flex;justify-content:space-between;padding:9px 0;border-top:1px solid ${c.line};font-size:13px}.row:nth-of-type(1){border-top:0}.row span:last-child{color:${c.dim}}}
.btn{display:block;width:100%;padding:12px;border-radius:12px;background:${c.brand};color:${c.white};font-weight:600;text-align:center;margin-top:12px}
h3{margin:0 0 8px;font-size:14px}
.try{display:flex;align-items:center;gap:10px;flex-wrap:wrap;padding:12px 16px;background:${c.panel};border-bottom:1px solid ${c.line};font-size:13px}
.try button{padding:6px 12px;border:0;border-radius:8px;background:${c.brand};color:${c.white};font:inherit;font-weight:600;cursor:pointer}
.try input{flex:1;min-width:120px;max-width:260px;padding:6px 10px;border:1px solid ${c.line};border-radius:8px;font:inherit;background:${c.bg};color:${c.ink}}
.foot{color:${c.dim};font-size:12px;text-align:center;padding:8px 0 48px}
</style></head><body>
<div class="top"><b>${esc(appId)}</b><span>${esc(name)} · 示例页面 · 参考宽度 ${refWidth}px</span></div>
<div class="try"><button type="button" id="try-tap">点一下</button><b id="try-count">0</b><input id="try-text" placeholder="在这里输入"><span>按钮会计数，输入框能打字，页面能滚动</span></div>
<script>
var taps = 0
document.getElementById('try-tap').onclick = function () { document.getElementById('try-count').textContent = String(++taps) }
</script>
<div class="wrap">
<div class="card"><span class="tag">● 运行中</span><div class="big">68%</div><div class="lbl">当前进度</div><div class="bar"><i></i></div></div>
<div class="card"><h3>概况</h3><div class="grid"><div class="cell"><b>24</b><span class="lbl">在线</span></div><div class="cell"><b>3</b><span class="lbl">待处理</span></div><div class="cell"><b>1.2 GB</b><span class="lbl">今日</span></div><div class="cell"><b>18 ms</b><span class="lbl">延迟</span></div></div></div>
<div class="card"><h3>统计</h3>${rows}<div class="btn">查看全部</div></div>
</div>
<div class="foot">加载于 ${new Date().toLocaleTimeString('zh-CN', { hour12: false })} · 由 Hearth 的 mock 生成</div>
</body></html>`
}

/**
 * The page of a service that does not answer, as the mock shows it: one that
 * never finishes loading. It stops its own loading before the load event, so
 * the frame's load never comes and the card's (or the preview's) wait runs
 * out. It stands in for a connection that hangs; a connection that is refused
 * is the browser's own error page, which a frame cannot tell from a page.
 */
export function embedHangHtml(appId: string, name: string): string {
  return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8"><title>${esc(appId)} · ${esc(name)}</title>
<script>addEventListener('DOMContentLoaded', function () { window.stop() })</script></head>
<body><p>（这个页面在演示「服务没有应答」：它永远不会加载完。）</p></body></html>`
}

declare global {
  interface Window {
    /** Set by the mock only: the HTML of the page a crop is chosen on, used as srcdoc in place of a real one. */
    __hearthMockEmbed?: (appId: string, name: string, refWidth: number) => string
  }
}

const TEMPLATE_CSS = `${MOCK_KIT_CSS}
.tpl-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin-top:10px}
.tpl-cell{background:var(--card-2);border-radius:8px;padding:8px 10px}
.tpl-cell b{display:block;font-size:15px;font-weight:600;color:var(--t1)}
.tpl-cell span{display:block;font-size:11px;color:var(--t2);margin-top:2px}
.tpl-badge{display:inline-flex;align-items:center;gap:6px;padding:3px 9px;border-radius:999px;background:var(--card-2);font-size:12px;font-weight:500;color:var(--t1)}
.tpl-dot{width:7px;height:7px;border-radius:50%;flex:none;background:var(--ok)}
.tpl-dot.warn{background:var(--warn)}
.tpl-dot.bad{background:var(--bad)}
.tpl-split{display:grid;grid-template-columns:1fr 1.25fr;gap:14px;align-items:center;flex:1;min-height:0;margin-top:8px}
.tpl-kpis{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px;margin-top:8px}`

/**
 * Stand-in HTML for `source === 'template'` widgets (`metric`, `list`, `status`)
 * across `s`, `m`, `l`, `xl`, using only kit CSS variables (no literal colors).
 */
export function mockTemplateHtml(
  appId: string,
  appName: string,
  decl: WidgetDecl,
  size: WidgetSize,
  device: Device,
  mode: Mode,
  tokens: TokenSet,
): string {
  const vars = Object.keys(tokens)
    .sort()
    .map((k) => `--${k}:${tokens[k]};`)
    .join('')
  const pad = device === 'phone' ? '--pad:12px;--hero:32px' : '--pad:16px;--hero:40px'
  const root = `:root{color-scheme:${mode === 'light' ? 'light' : 'dark'};${vars}${pad}}`
  const kind: WidgetTemplateKind = decl.template?.kind ?? 'metric'
  const seed = [...(appId + decl.name)].reduce((n, c) => n + c.charCodeAt(0), 0)
  const val = (seed % 70) + 25
  const head = `<div class="wh">${esc(appName)}<span class="meta">刚刚</span></div>`

  let body: string
  if (kind === 'list') {
    const items = (count: number, withDot = false) =>
      `<div class="list">${Array.from({ length: count }, (_, i) => {
        const dot = withDot ? `<i class="tpl-dot${i === 2 ? ' warn' : ''}"></i>` : ''
        return `<div class="row">${dot}<span>${esc(decl.name)} · 项目 ${i + 1}</span><span class="m">${i + 1} 分钟前</span></div>`
      }).join('')}</div>`
    switch (size) {
      case 's':
        body = `<div class="wh">${esc(decl.name)}</div>${items(2)}`
        break
      case 'm':
        body = `${head}${items(3)}`
        break
      case 'l':
        body = `${head}${items(5, true)}<div class="foot">共 5 项</div>`
        break
      default:
        body = `${head}<div class="tpl-split"><div><div class="hero">${val}<small>条</small></div><div class="capn">${esc(decl.name)}</div><div class="foot">最近更新</div></div>${items(4, true)}</div>`
    }
  } else if (kind === 'status') {
    const statusRows = (count: number) =>
      `<div class="list">${Array.from({ length: count }, (_, i) => {
        const warn = i === count - 1 && count >= 4
        return `<div class="row"><i class="tpl-dot${warn ? ' warn' : ''}"></i><span>节点 ${i + 1}</span><span class="m">${warn ? '延迟偏高' : '正常'}</span></div>`
      }).join('')}</div>`
    switch (size) {
      case 's':
        body = `<div class="tpl-badge"><i class="tpl-dot"></i>正常</div><div class="hero">${val}<small>ms</small></div><div class="capn">${esc(decl.name)}</div>`
        break
      case 'm':
        body = `${head}<div style="margin-top:10px"><span class="tpl-badge"><i class="tpl-dot"></i>全部正常</span></div><div class="capn">${esc(decl.name)} · 可用率 99.9%</div><div class="foot">mock 模板</div>`
        break
      case 'l':
        body = `${head}<div style="margin-top:8px"><span class="tpl-badge"><i class="tpl-dot"></i>运行正常</span></div>${statusRows(4)}`
        break
      default:
        body = `${head}<div class="tpl-kpis"><div class="tpl-cell"><b>在线</b><span>主服务</span></div><div class="tpl-cell"><b>${val} ms</b><span>平均响应</span></div><div class="tpl-cell"><b>99.9%</b><span>30 天可用</span></div></div>${statusRows(3)}`
    }
  } else {
    // metric
    const hero = `<div class="hero">${val}<small>%</small></div>`
    switch (size) {
      case 's':
        body = `${hero}<div class="capn">${esc(decl.name)}</div>`
        break
      case 'm':
        body = `${head}${hero}<div class="capn">${esc(decl.name)}</div><div class="bar"><b style="width:${val}%"></b></div><div class="foot">mock 模板</div>`
        break
      case 'l':
        body = `${head}${hero}<div class="capn">${esc(decl.name)}</div><div class="tpl-grid"><div class="tpl-cell"><b>${val + 4}</b><span>今日峰值</span></div><div class="tpl-cell"><b>${Math.max(10, val - 12)}</b><span>均值</span></div><div class="tpl-cell"><b>1.2k</b><span>请求</span></div><div class="tpl-cell"><b>0</b><span>错误</span></div></div><div class="foot">mock 模板</div>`
        break
      default:
        body = `${head}<div class="tpl-split"><div>${hero}<div class="capn">${esc(decl.name)}</div><div class="bar"><b style="width:${val}%"></b></div><div class="foot">mock 模板</div></div><div class="tpl-grid"><div class="tpl-cell"><b>${val + 4}%</b><span>峰值</span></div><div class="tpl-cell"><b>${Math.max(10, val - 12)}%</b><span>均值</span></div><div class="tpl-cell"><b>1.2k</b><span>今日</span></div><div class="tpl-cell"><b>18ms</b><span>延迟</span></div></div></div>`
    }
  }

  return `<!doctype html><html><head><meta charset="utf-8"><style>${root}\n${TEMPLATE_CSS}</style></head><body><div class="w">${body}</div></body></html>`
}
