import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { HomeApp, WidgetCheckResponse, WidgetDecl, WidgetLintFinding } from '../lib/types'
import {
  agentWidgetRequest,
  kindOf,
  pageAddressBadge,
  pageCheckBadge,
  previewPageBadge,
  previewRowMeta,
  previewRows,
  refreshLabel,
  refreshOptions,
  regionDecl,
  regionName,
  removeWidgetBody,
  removedWidgetText,
  rowMeta,
  sizeList,
  sourceText,
  templateMeasuredBadge,
  templateText,
  widgetRows,
  withRefresh,
} from './widgetrows'

const M: WidgetDecl = {
  name: 'region-wide',
  source: 'embed',
  sizes: ['m', 'l'],
  refresh: 21_600,
  embed: {
    url: 'http://127.0.0.1:3001/',
    crop: { ref_width: 390, ref_height: 860, x: 0, y: 0, w: 390, h: 174 },
    crops: { l: { ref_width: 390, ref_height: 860, x: 12, y: 40, w: 366, h: 352.5 } },
  },
}
const TPL: WidgetDecl = { name: 'state', source: 'template', sizes: ['s'], refresh: 0, template: { kind: 'status', data_url: 'http://127.0.0.1:1/api/state' } }
const PAGE: WidgetDecl = { name: 'overview', source: 'page', sizes: ['xl'], refresh: 60, page: { hosting: 'hearth', version: 2, entry: 'index.html' } }
/** From before declarations had a source: a page the app serves itself. */
const LEGACY: WidgetDecl = { name: 'today', sizes: ['s'], refresh: 600 }

const app: Pick<HomeApp, 'widgets'> = { widgets: [M, TPL, PAGE] }

test('widgetRows: one row per size; a declaration over several sizes gets a row for each', () => {
  const rows = widgetRows(app)
  assert.deepEqual(
    rows.map((r) => r.size),
    ['s', 'm', 'l', 'xl'],
  )
  assert.deepEqual(
    rows.map((r) => r.decl?.name ?? null),
    ['state', 'region-wide', 'region-wide', 'overview'],
  )
  assert.deepEqual(
    rows.map((r) => r.kind),
    ['template', 'embed', 'embed', 'page'],
  )
  assert.deepEqual(
    rows.map((r) => r.source),
    ['结构化模板', '页面区域', '页面区域', '自由组件页'],
  )
  assert.deepEqual(
    rows.map((r) => r.grid),
    ['2 × 2', '4 × 2', '4 × 4', '8 × 4'],
  )
  // m has no crop of its own and shows the default; l shows the one drawn for it; the others show none.
  assert.equal(rows[1].crop, M.embed!.crop)
  assert.equal(rows[2].crop, M.embed!.crops!.l)
  assert.deepEqual(
    rows.filter((r) => r.kind !== 'embed').map((r) => r.crop),
    [null, null],
  )
  const empty = widgetRows({ widgets: [] })
  assert.deepEqual(
    empty.map((r) => [r.decl, r.kind, r.source, r.crop]),
    Array.from({ length: 4 }, () => [null, null, null, null]),
  )
})

test('a declaration from before sources is a page; a legacy crop is the default', () => {
  assert.equal(kindOf(LEGACY), 'page')
  assert.equal(kindOf({ source: 'embed' }), 'embed')
  assert.equal(sourceText('page'), '自由组件页')
  assert.deepEqual([templateText('metric'), templateText('list'), templateText('status'), templateText(undefined)], ['数值卡', '列表', '状态', '数值卡'])
  assert.equal(sizeList(['m', 'l']), 'M、L')
})

test('refreshLabel: the five levels, not at all, and whatever else an agent stored', () => {
  const table: [number, string][] = [
    [0, '不自动刷新'],
    [60, '实时刷新'],
    [300, '每 5 分钟刷新'],
    [3600, '每 1 小时刷新'],
    [21600, '每 6 小时刷新'],
    [86400, '每天刷新'],
    [600, '每 10 分钟刷新'],
    [7200, '每 2 小时刷新'],
    [172800, '每 2 天刷新'],
  ]
  for (const [seconds, label] of table) assert.equal(refreshLabel(seconds), label, String(seconds))
})

test('refreshOptions: the levels and not-at-all, plus the stored interval when it is none of them', () => {
  const values = (seconds: number) => refreshOptions(seconds).map((o) => o.value)
  assert.deepEqual(values(0), [60, 300, 3600, 21600, 86400, 0])
  assert.deepEqual(values(21_600), [60, 300, 3600, 21600, 86400, 0])
  assert.deepEqual(values(600), [60, 300, 3600, 21600, 86400, 0, 600], 'so the select can say what is stored')
  assert.equal(refreshOptions(600).at(-1)?.label, '每 10 分钟刷新')
})

test('rowMeta: what the line under a title says', () => {
  const [s, m, l, xl] = widgetRows(app)
  assert.equal(rowMeta(s), '状态 · 不自动刷新')
  assert.equal(rowMeta(m), '每 6 小时刷新 · 选区 390 × 174')
  assert.equal(rowMeta(l), '每 6 小时刷新 · 选区 366 × 353')
  assert.equal(rowMeta(xl), '实时刷新')
  assert.equal(rowMeta(widgetRows({ widgets: [] })[3]), '一般配置 1–3 个尺寸即可；手机上 XL 自动降为 L')
  const bare = widgetRows({ widgets: [{ ...M, embed: { url: 'x' } }] })[1]
  assert.equal(rowMeta(bare), '尚未框选区域')
})

test('a new region is named region-<size>, numbered only when the name is taken', () => {
  assert.equal(regionName({ widgets: [] }, 'm'), 'region-m')
  assert.equal(regionName({ widgets: [M, TPL] }, 'm'), 'region-m')
  assert.equal(regionName({ widgets: [{ ...M, name: 'region-m' }] }, 'm'), 'region-m-2')
  assert.equal(regionName({ widgets: [{ ...M, name: 'region-m' }, { ...TPL, name: 'region-m-2' }] }, 'm'), 'region-m-3')
  assert.deepEqual(regionDecl({ widgets: [] }, 'l', 'http://127.0.0.1:1/'), {
    name: 'region-l',
    source: 'embed',
    sizes: ['l'],
    refresh: 21_600,
    embed: { url: 'http://127.0.0.1:1/' },
  })
})

test('withRefresh: only the refresh changes; what the server would not keep is left out', () => {
  // A region: no crop in the request, so the ones that were drawn stay.
  assert.deepEqual(withRefresh(M, 3600), { source: 'embed', sizes: ['m', 'l'], refresh: 3600, embed: { url: 'http://127.0.0.1:3001/' } })
  assert.deepEqual(withRefresh({ ...M, embed: { ...M.embed!, remote_url: 'https://box.ts.net:1/' } }, 0), {
    source: 'embed',
    sizes: ['m', 'l'],
    refresh: 0,
    embed: { url: 'http://127.0.0.1:3001/', remote_url: 'https://box.ts.net:1/' },
  })
  // The address, and anything else the server fills in with a default when it is left out.
  assert.deepEqual(withRefresh({ ...M, embed: { ...M.embed!, preview_only: true } }, 300), {
    source: 'embed',
    sizes: ['m', 'l'],
    refresh: 300,
    embed: { url: 'http://127.0.0.1:3001/', preview_only: true },
  })
  assert.equal('preview_only' in withRefresh(M, 300).embed!, false, 'and not sent when the widget does not have it')
  // A template needs its kind.
  assert.deepEqual(withRefresh(TPL, 300), { source: 'template', sizes: ['s'], refresh: 300, template: { kind: 'status', data_url: 'http://127.0.0.1:1/api/state' } })
  assert.deepEqual(withRefresh({ ...TPL, template: { kind: 'list' } }, 300), { source: 'template', sizes: ['s'], refresh: 300, template: { kind: 'list' } })
  // A page: where it is hosted is all the server needs to keep it.
  assert.deepEqual(withRefresh(PAGE, 0), { source: 'page', sizes: ['xl'], refresh: 0, hosting: 'hearth' })
  assert.deepEqual(withRefresh(LEGACY, 300), { source: 'page', sizes: ['s'], refresh: 300 })
})

test('what is copied for an agent, and what the confirm of a removal says', () => {
  const req = agentWidgetRequest('weather', 'xl')
  assert.ok(req.startsWith('请为本机 Hearth 应用 weather 制作或修改 XL 尺寸组件（逻辑画布 884×436）'))
  assert.ok(req.includes('`hearth agent-docs`'))
  assert.ok(req.includes('请勿联网搜索'))
  assert.ok(req.includes('完成标准：'))
  assert.ok(req.includes('`preview_url`'))

  const withIntegrations = agentWidgetRequest('plex', 's', [
    { name: 'plex-api', url: 'http://127.0.0.1:32400', auth_kind: 'query', auth_name: 'X-Plex-Token', key_hint: '****abcd' },
  ])
  assert.ok(withIntegrations.includes('已配置集成 API'))
  assert.ok(withIntegrations.includes('/api/apps/plex/integrations/plex-api/proxy/'))

  const withCtx = agentWidgetRequest(
    'plex',
    's',
    [{ name: 'plex-api', url: 'http://127.0.0.1:32400', auth_kind: 'query', auth_name: 'X-Plex-Token', key_hint: '****abcd' }],
    'Hearth 应用上下文（由 Hearth 生成，可直接交给 agent）\n- app_id: plex',
  )
  assert.ok(withCtx.includes('\n\n---\nHearth 应用上下文'))
  assert.ok(!withCtx.includes('已配置集成 API'), 'appContextPrompt already carries integrations so do not duplicate')

  assert.equal(
    removeWidgetBody(M),
    '「region-wide」同时用于 M、L，移除后这几个尺寸都不再显示组件。主屏上的位置不变。',
  )
})

// ---- pages hosted for the preview alone ----

/** What widget_set with as_preview leaves: a page Hearth hosts that no card shows. */
const PREVIEW: WidgetDecl = { name: 'preview', source: 'page', sizes: [], refresh: 300, page: { hosting: 'hearth', version: 1 } }
const PHOTO_APP = { id: 'photos', widgets: [...app.widgets, PREVIEW] }

test('a page hosted for the preview alone has no row among the sizes, and one of its own after them', () => {
  assert.deepEqual(
    widgetRows(PHOTO_APP).map((r) => r.decl?.name ?? null),
    ['state', 'region-wide', 'region-wide', 'overview'],
    'the four sizes are served as before',
  )
  // The address as_preview writes leads to it.
  assert.deepEqual(previewRows({ ...PHOTO_APP, preview_url: '/w/photos/preview' }), [{ decl: PREVIEW, path: '/w/photos/preview', used: true }])
  // So does the same page written out in full.
  assert.equal(previewRows({ ...PHOTO_APP, preview_url: ' http://192.168.1.10:7700/w/photos/preview ' })[0].used, true)
  // Without the address, or with another page's, the preview does not show it.
  assert.equal(previewRows(PHOTO_APP)[0].used, false)
  assert.equal(previewRows({ ...PHOTO_APP, preview_url: '/w/photos/other' })[0].used, false)
  // An app without such a page lists none; the null an older server sends for no sizes is one too.
  assert.deepEqual(previewRows({ id: 'photos', widgets: app.widgets }), [])
  assert.equal(previewRows({ id: 'photos', widgets: [{ ...PREVIEW, sizes: null as unknown as WidgetDecl['sizes'] }] }).length, 1)
})

test('what the page says of a page hosted for the preview alone', () => {
  assert.equal(previewRowMeta({ used: true }), '仅用于交互预览，不出现在主屏卡片')
  assert.equal(previewRowMeta({ used: false }), '预览地址没有指向它，空格预览不会显示它')
})

test('previewPageBadge: what the lint found; nothing measures a page that has no card', () => {
  const check = (findings: WidgetLintFinding[]): WidgetCheckResponse => ({
    widget: 'preview',
    lint: { app: 'photos', widget: 'preview', version: 1, sizes: [], checked_at: 1, findings },
    reports: [],
    sizes: [],
  })
  const none = { tone: 'wait', label: '尚无 lint 结果', hint: '登记页面时静态检查的结果会显示在这里' }
  assert.deepEqual(previewPageBadge(null), none)
  assert.deepEqual(previewPageBadge({ widget: 'preview', lint: null, reports: [], sizes: [] }), none)
  assert.deepEqual(previewPageBadge(check([])), { tone: 'ok', label: '静态 lint 通过' })
  assert.deepEqual(previewPageBadge(check([{ code: 'hardcoded-color', file: 'index.html', line: 3, message: 'x', fix_hint: 'y' }])), {
    tone: 'bad',
    label: 'lint 有 1 处发现',
    hint: '下方列出了静态检查发现与修改建议',
  })
})

test('a page hosted for the preview alone: its refresh changes without giving it sizes, and its removal is said its own way', () => {
  assert.deepEqual(withRefresh(PREVIEW, 3600), { source: 'page', sizes: [], refresh: 3600, hosting: 'hearth' })
  assert.equal(removedWidgetText(M), '已移除 M、L 组件')
  assert.equal(removedWidgetText(TPL), '已移除 S 组件')
  assert.equal(removedWidgetText(PREVIEW), '已移除预览页「preview」')
})

test('widget check badges for template and page rows', () => {
  const baseCheck = (overrides: Partial<WidgetCheckResponse> = {}): WidgetCheckResponse => ({
    widget: 'overview',
    lint: null,
    reports: [],
    sizes: [{ size: 'm', lint: 'none', measured: 'none' }],
    ...overrides,
  })

  // Template row badges.
  assert.equal(templateMeasuredBadge(null, 'm').label, '尚无实测结果')
  assert.deepEqual(templateMeasuredBadge(baseCheck({ sizes: [{ size: 'm', lint: 'none', measured: 'pass' }] }), 'm'), {
    tone: 'ok',
    label: '已通过实测',
  })
  assert.equal(
    templateMeasuredBadge(baseCheck({ sizes: [{ size: 'm', lint: 'none', measured: 'stale' }] }), 'm').label,
    '实测结果早于当前版本',
  )
  const overflowBadge = templateMeasuredBadge(
    baseCheck({
      sizes: [{ size: 'm', lint: 'none', measured: 'fail' }],
      reports: [{ widget: 'overview', size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 12, empty: false, reported_at: 1, stale: false }],
    }),
    'm',
  )
  assert.equal(overflowBadge.tone, 'warn')
  assert.equal(overflowBadge.label, '实测有溢出')
  const emptyBadge = templateMeasuredBadge(
    baseCheck({
      sizes: [{ size: 'm', lint: 'none', measured: 'fail' }],
      reports: [{ widget: 'overview', size: 'm', device: 'phone', viewport: '390x844', overflow_x: 0, overflow_y: 0, empty: true, reported_at: 1, stale: false }],
    }),
    'm',
  )
  assert.equal(emptyBadge.label, '实测空白')

  // Page row address & refresh badges.
  assert.equal(pageAddressBadge(baseCheck({ sizes: [{ size: 'm', lint: 'pass', measured: 'pass' }] }), 'm').label, '无溢出')
  assert.equal(pageAddressBadge(overflowBadge.tone ? baseCheck({ sizes: [{ size: 'm', lint: 'pass', measured: 'fail' }], reports: [{ widget: 'overview', size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 4, overflow_y: 0, empty: false, reported_at: 1, stale: false }] }) : null, 'm').label, '实测有溢出')

  assert.equal(pageCheckBadge(null, 'm').label, '尚无 lint 与实测结果')
  assert.deepEqual(pageCheckBadge(baseCheck({ sizes: [{ size: 'm', lint: 'pass', measured: 'pass' }] }), 'm'), {
    tone: 'ok',
    label: '静态 lint 与浏览器实测均通过',
  })
  assert.deepEqual(pageCheckBadge(baseCheck({ sizes: [{ size: 'm', lint: 'none', measured: 'pass' }] }), 'm'), {
    tone: 'ok',
    label: '浏览器实测通过',
  })
  const lintFail = pageCheckBadge(
    baseCheck({
      lint: {
        app: 'weather',
        widget: 'overview',
        version: 1,
        sizes: ['m'],
        checked_at: 1,
        findings: [{ code: 'hardcoded_color', file: 'index.html', line: 2, message: 'bad', fix_hint: 'use var' }],
      },
      sizes: [{ size: 'm', lint: 'fail', measured: 'pass' }],
    }),
    'm',
  )
  assert.equal(lintFail.tone, 'bad')
  assert.equal(lintFail.label, 'lint 有 1 处发现')
})
