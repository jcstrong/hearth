import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// Fixtures shared with Go's internal/api contract shape tests.
import appContext from '../../../internal/api/testdata/contract/app_context.json'
import barkDevices from '../../../internal/api/testdata/contract/bark_devices.json'
import candidates from '../../../internal/api/testdata/contract/candidates.json'
import diagnostics from '../../../internal/api/testdata/contract/diagnostics.json'
import dnd from '../../../internal/api/testdata/contract/dnd.json'
import embedCheck from '../../../internal/api/testdata/contract/embed_check.json'
import embedCheckBlocked from '../../../internal/api/testdata/contract/embed_check.blocked.json'
import embedCheckFrameAncestors from '../../../internal/api/testdata/contract/embed_check.frame_ancestors.json'
import embedCheckInvalidUrl from '../../../internal/api/testdata/contract/embed_check.invalid_url.json'
import embedCheckUnreachable from '../../../internal/api/testdata/contract/embed_check.unreachable.json'
import embedRules from '../../../internal/api/testdata/contract/embed.rules.json'
import homeAppFresh from '../../../internal/api/testdata/contract/home_app.fresh.json'
import homeAppLink from '../../../internal/api/testdata/contract/home_app.link.json'
import homeAppService from '../../../internal/api/testdata/contract/home_app.service.json'
import homeAppStatic from '../../../internal/api/testdata/contract/home_app.static.json'
import iconlib from '../../../internal/api/testdata/contract/iconlib.json'
import layoutMulti from '../../../internal/api/testdata/contract/layout.multi.json'
import lintRules from '../../../internal/api/testdata/contract/lint.rules.json'
import notificationsRecent from '../../../internal/api/testdata/contract/notifications_recent.json'
import notifyKey from '../../../internal/api/testdata/contract/notify_key.json'
import notifyResult from '../../../internal/api/testdata/contract/notify_result.json'
import optional from '../../../internal/api/testdata/contract/optional.json'
import scanResult from '../../../internal/api/testdata/contract/scan_result.json'
import seenResult from '../../../internal/api/testdata/contract/seen_result.json'
import settings from '../../../internal/api/testdata/contract/settings.json'
import systemInfo from '../../../internal/api/testdata/contract/system_info.json'
import widgetCheck from '../../../internal/api/testdata/contract/widget_check.json'
import widgetCheckFresh from '../../../internal/api/testdata/contract/widget_check.fresh.json'
import widgetCrop from '../../../internal/api/testdata/contract/widget_crop.json'
import widgetReports from '../../../internal/api/testdata/contract/widget_reports.json'
import writeResultHomeApp from '../../../internal/api/testdata/contract/write_result.home_app.json'
import writeResultSettings from '../../../internal/api/testdata/contract/write_result.settings.json'
import { normalizeHomeApp } from './api'
import { mockRequest, reset } from './mock'
import { buildPrompt, mockWidgetHtml, positionText } from './mock-v1'
import { compareShape, type ShapeRules } from './shape'
import type { HomeApp } from './types'

const FIXTURES: Record<string, unknown> = {
  'system_info.json': systemInfo,
  'home_app.service.json': homeAppService,
  'home_app.link.json': homeAppLink,
  'home_app.static.json': homeAppStatic,
  'home_app.fresh.json': homeAppFresh,
  'widget_crop.json': widgetCrop,
  'embed_check.json': embedCheck,
  'embed_check.blocked.json': embedCheckBlocked,
  'embed_check.frame_ancestors.json': embedCheckFrameAncestors,
  'embed_check.unreachable.json': embedCheckUnreachable,
  'embed_check.invalid_url.json': embedCheckInvalidUrl,
  'app_context.json': appContext,
  'layout.multi.json': layoutMulti,
  'candidates.json': candidates,
  'scan_result.json': scanResult,
  'notifications_recent.json': notificationsRecent,
  'seen_result.json': seenResult,
  'bark_devices.json': barkDevices,
  'dnd.json': dnd,
  'notify_result.json': notifyResult,
  'settings.json': settings,
  'diagnostics.json': diagnostics,
  'iconlib.json': iconlib,
  'write_result.home_app.json': writeResultHomeApp,
  'write_result.settings.json': writeResultSettings,
  'notify_key.json': notifyKey,
  'widget_check.json': widgetCheck,
  'widget_check.fresh.json': widgetCheckFresh,
  'widget_reports.json': widgetReports,
}
// The rules of the P6 fixtures live in their own files next to optional.json; all three are read as one table.
const RULES = {
  ...(optional as Record<string, ShapeRules>),
  ...(embedRules as Record<string, ShapeRules>),
  ...(lintRules as Record<string, ShapeRules>),
}

async function ok(method: string, path: string, body?: unknown): Promise<unknown> {
  const r = await mockRequest(method, path, body)
  assert.ok(r.status >= 200 && r.status < 300, `${method} ${path}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}

async function homeApp(id: string): Promise<unknown> {
  const apps = (await ok('GET', '/api/ui/apps')) as { id: string }[]
  const app = apps.find((a) => a.id === id)
  assert.ok(app, `mock has app ${id}`)
  return app
}

const placeJjzAgain = () => ok('POST', '/api/layouts/desktop-horizontal/ops', { op: 'place', app_id: 'jjz', new_instance: true })

/** The app of the P6 embed fixtures: a link with one page region over two sizes, the default crop framing both. */
function weatherApp(regionUrl: string, extra: Partial<HomeApp> = {}): HomeApp {
  return {
    id: 'weather',
    name: 'Weather',
    icon: { type: 'glyph', glyph: { char: 'W', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
    kind: 'link',
    source: 'manual',
    url: 'https://box.tailnet-name.ts.net:8080/',
    widgets: [
      {
        name: 'now',
        source: 'embed',
        sizes: ['m', 'l'],
        refresh: 21_600,
        embed: { url: regionUrl, remote_url: 'https://box.tailnet-name.ts.net:8443/weather/now/', crop: { ref_width: 1280, ref_height: 800, x: 0, y: 80, w: 1280, h: 620 } },
      },
    ],
    preview_orientation: 'auto',
    ...extra,
  }
}

/** GET …/embed-check with the region stored as pointing at `url` (stored as given: an address the write routes refuse is the point of one fixture). */
async function embedCheckOf(url: string): Promise<unknown> {
  reset({ apps: [weatherApp(url)] })
  return ok('GET', '/api/apps/weather/widgets/now/embed-check')
}

/** Batch plan §5 A1 item 5: the request that produces each fixture's shape. */
const CASES: { fixture: string; run: () => Promise<unknown> }[] = [
  { fixture: 'system_info.json', run: () => ok('GET', '/api/system/info') },
  { fixture: 'home_app.service.json', run: () => homeApp('jjz') },
  { fixture: 'home_app.link.json', run: () => homeApp('immich') },
  { fixture: 'home_app.static.json', run: () => homeApp('daily') },
  {
    fixture: 'app_context.json',
    run: async () => {
      await placeJjzAgain()
      return ok('GET', '/api/apps/jjz/context')
    },
  },
  {
    fixture: 'layout.multi.json',
    run: async () => {
      await placeJjzAgain()
      return ok('GET', '/api/layouts/desktop-horizontal')
    },
  },
  { fixture: 'candidates.json', run: () => ok('GET', '/api/candidates') },
  { fixture: 'scan_result.json', run: () => ok('POST', '/api/discovery/scan') },
  { fixture: 'notifications_recent.json', run: () => ok('GET', '/api/notifications/recent') },
  { fixture: 'seen_result.json', run: () => ok('POST', '/api/notifications/seen', { up_to_id: 999 }) },
  { fixture: 'bark_devices.json', run: () => ok('GET', '/api/notify/devices') },
  { fixture: 'dnd.json', run: () => ok('GET', '/api/notify/dnd') },
  { fixture: 'notify_result.json', run: () => ok('POST', '/api/apps/jjz/notify-test') },
  { fixture: 'settings.json', run: () => ok('GET', '/api/settings') },
  { fixture: 'diagnostics.json', run: () => ok('GET', '/api/diagnostics') },
  { fixture: 'iconlib.json', run: () => ok('GET', '/api/iconlib?q=imm') },
  { fixture: 'write_result.home_app.json', run: () => ok('PUT', '/api/apps/jjz/meta', { description: 'x' }) },
  { fixture: 'write_result.settings.json', run: () => ok('PUT', '/api/settings', { display_name: '测试' }) },
  { fixture: 'notify_key.json', run: () => ok('POST', '/api/apps/jjz/notify-key') },
  // ---- P6: embed and crop (C2's fixtures; the mock is asked the same requests) ----
  {
    fixture: 'home_app.fresh.json',
    run: async () => {
      reset({ apps: [weatherApp('https://box.tailnet-name.ts.net:8080/weather/now/')] })
      return homeApp('weather')
    },
  },
  {
    fixture: 'widget_crop.json',
    run: async () => {
      reset({
        apps: [
          weatherApp('https://box.tailnet-name.ts.net:8080/weather/now/', {
            preview_url: 'https://box.tailnet-name.ts.net:8080/weather/mobile/',
            preview_orientation: 'portrait',
          }),
        ],
      })
      return ok('PUT', '/api/apps/weather/widgets/now/crop', {
        size: 'l',
        crop: { ref_width: 820, ref_height: 1180, x: 40, y: 80, w: 740, h: 740 },
      })
    },
  },
  { fixture: 'embed_check.json', run: () => embedCheckOf('http://192.168.1.10:8096/web/') },
  { fixture: 'embed_check.blocked.json', run: () => embedCheckOf('http://192.168.1.10:8096/deny/') },
  { fixture: 'embed_check.frame_ancestors.json', run: () => embedCheckOf('http://192.168.1.10:8096/csp/') },
  { fixture: 'embed_check.unreachable.json', run: () => embedCheckOf('http://192.168.1.10:8096/down/') },
  { fixture: 'embed_check.invalid_url.json', run: () => embedCheckOf('ftp://192.168.1.10/web/') },
  // ---- P6: lint and widget measurement reports (C4/C7 fixtures) ----
  {
    fixture: 'widget_check.json',
    run: async () => {
      reset({
        apps: [
          {
            ...weatherApp('https://box.tailnet-name.ts.net:8080/'),
            widgets: [{ name: 'overview', source: 'page', sizes: ['m', 'l'], refresh: 0, page: { hosting: 'hearth', version: 2, entry: 'index.html' } }],
            page_installed_at: { overview: 1764153650000 },
            widget_lints: {
              overview: {
                app: 'weather',
                widget: 'overview',
                version: 2,
                sizes: ['m', 'l'],
                checked_at: 1764153600000,
                findings: [{ code: 'hardcoded_color', file: 'index.html', line: 2, message: 'hardcoded color', fix_hint: 'use var(--t1)' }],
              },
            },
            widget_reports: [
              { widget: 'overview', size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 12, empty: false, reported_at: 1764153700000, stale: false },
              { widget: 'overview', size: 'l', device: 'tablet', viewport: '820x1180', overflow_x: 0, overflow_y: 0, empty: false, reported_at: 1764153600000, stale: false },
            ],
          },
        ],
      })
      return ok('GET', '/api/apps/weather/widgets/overview/check')
    },
  },
  {
    fixture: 'widget_check.fresh.json',
    run: async () => {
      reset({
        apps: [
          {
            ...weatherApp('https://box.tailnet-name.ts.net:8080/'),
            widgets: [{ name: 'now', source: 'page', sizes: ['s'], refresh: 0, page: { hosting: 'app' } }],
          },
        ],
      })
      return ok('GET', '/api/apps/weather/widgets/now/check')
    },
  },
  {
    fixture: 'widget_reports.json',
    run: async () => {
      reset({
        apps: [
          {
            ...weatherApp('https://box.tailnet-name.ts.net:8080/'),
            widgets: [{ name: 'overview', source: 'page', sizes: ['m', 'l'], refresh: 0, page: { hosting: 'hearth', version: 1 } }],
          },
        ],
      })
      return ok('POST', '/api/apps/weather/widgets/overview/reports', [
        { size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 12, empty: false },
        { size: 'l', device: 'phone', overflow_x: 0, overflow_y: 0, empty: false },
      ])
    },
  },
]

beforeEach(() => reset())

test('contract: every fixture has a case and a rule entry', () => {
  assert.deepEqual(Object.keys(RULES).sort(), Object.keys(FIXTURES).sort())
  assert.deepEqual(CASES.map((c) => c.fixture).sort(), Object.keys(FIXTURES).sort())
})

for (const c of CASES) {
  test(`contract: mock matches ${c.fixture}`, async () => {
    const actual = await c.run()
    assert.deepEqual(compareShape(FIXTURES[c.fixture], actual, RULES[c.fixture]), [])
  })
}

test('contract: the multi-instance fixtures really show two blocks of jjz', async () => {
  await placeJjzAgain()
  const layout = (await ok('GET', '/api/layouts/desktop-horizontal')) as { items: { key: string; app_id?: string }[] }
  const keys = layout.items.filter((i) => i.app_id === 'jjz').map((i) => i.key)
  assert.equal(keys.length, 2)
  assert.equal(keys[0], 'app:jjz')
  assert.match(keys[1], /^app:jjz#[a-z0-9]{8}$/)
  const ctx = (await ok('GET', '/api/apps/jjz/context')) as { layouts: { layout_id: string; key?: string }[] }
  assert.deepEqual(
    ctx.layouts.filter((p) => p.layout_id === 'desktop-horizontal').map((p) => p.key),
    keys,
  )
})

test('contract: notifications fixture conditions hold in the seed (batch plan §4.5 item 4)', async () => {
  const recent = (await ok('GET', '/api/notifications/recent')) as {
    items: { delivery: string; muted: boolean; dnd_applied: boolean }[]
    unread: number
    outlet: { last_failure?: unknown }
  }
  assert.equal(recent.items.length, 6)
  assert.equal(recent.unread, 3)
  assert.equal(recent.items[0].delivery, 'failed')
  assert.ok(recent.outlet.last_failure)
  assert.ok(recent.items.some((i) => i.muted))
  assert.ok(recent.items.some((i) => i.dnd_applied))
  const seen = (await ok('POST', '/api/notifications/seen', { up_to_id: 999 })) as { unread: number }
  assert.equal(seen.unread, 0)
})

test('contract: normalizeHomeApp turns an M3 app into the V1 shape and keeps V1 fields', () => {
  const m3 = {
    id: 'jjz',
    name: '进京证管家',
    local_url: 'http://127.0.0.1:5111/',
    icon: { type: 'glyph', glyph: { char: '进', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
  } as unknown as HomeApp
  const n = normalizeHomeApp(m3)
  assert.deepEqual(compareShape(homeAppService, n, RULES['home_app.service.json']), [])
  const table: { name: string; in: Partial<HomeApp>; kind: string; source: string; widgets: unknown[] }[] = [
    { name: 'M3 app gets defaults', in: {}, kind: 'service', source: 'cli', widgets: [] },
    { name: 'V1 fields are kept', in: { kind: 'link', source: 'manual', widgets: [] }, kind: 'link', source: 'manual', widgets: [] },
    {
      name: 'only the missing ones are filled',
      in: { kind: 'static', widgets: [{ name: 'today', sizes: ['m'], refresh: 0 }] },
      kind: 'static',
      source: 'cli',
      widgets: [{ name: 'today', sizes: ['m'], refresh: 0 }],
    },
  ]
  for (const t of table) {
    const out = normalizeHomeApp({ ...m3, ...t.in } as HomeApp)
    assert.equal(out.kind, t.kind, t.name)
    assert.equal(out.source, t.source, t.name)
    assert.deepEqual(out.widgets, t.widgets, t.name)
    assert.equal(out.id, 'jjz', t.name)
  }
})

test('contract: mock write validation (batch plan §4.5 item 9)', async () => {
  const table: { name: string; method: string; path: string; body?: unknown; status: number; code: string }[] = [
    { name: 'name too long', method: 'PUT', path: '/api/apps/jjz/meta', body: { name: 'x'.repeat(41) }, status: 400, code: 'invalid_argument' },
    { name: 'empty name', method: 'POST', path: '/api/apps/link', body: { name: ' ', url: 'http://a/' }, status: 400, code: 'invalid_argument' },
    { name: 'bad url', method: 'POST', path: '/api/apps/link', body: { name: 'x', url: 'ftp://a/' }, status: 400, code: 'invalid_url' },
    { name: 'url with user info', method: 'POST', path: '/api/apps/link', body: { name: 'x', url: 'http://u:p@a/' }, status: 400, code: 'invalid_url' },
    {
      name: 'integration url with a query',
      method: 'PUT',
      path: '/api/apps/jjz/meta',
      body: { integrations: [{ name: 'a', url: 'https://a/?key=1' }] },
      status: 400,
      code: 'invalid_integration',
    },
    {
      name: 'integration url with user info',
      method: 'PUT',
      path: '/api/apps/jjz/meta',
      body: { integrations: [{ name: 'a', url: 'https://k@a/' }] },
      status: 400,
      code: 'invalid_integration',
    },
    { name: 'url on a service', method: 'PUT', path: '/api/apps/jjz/meta', body: { url: 'http://a/' }, status: 409, code: 'app_kind_mismatch' },
    {
      name: 'widgets on a link',
      method: 'PUT',
      path: '/api/apps/immich/meta',
      body: { widgets: [{ name: 'x', sizes: ['s'], refresh: 0 }] },
      status: 409,
      code: 'app_kind_mismatch',
    },
    {
      name: 'size declared twice',
      method: 'PUT',
      path: '/api/apps/jjz/meta',
      body: { widgets: [{ name: 'a', sizes: ['s'], refresh: 0 }, { name: 'b', sizes: ['s', 'm'], refresh: 0 }] },
      status: 409,
      code: 'widget_size_taken',
    },
    { name: 'delete builtin', method: 'DELETE', path: '/api/apps/system', status: 409, code: 'app_builtin' },
    { name: 'expose a remote app', method: 'POST', path: '/api/apps/jjz/expose', status: 409, code: 'not_exposable' },
    { name: 'display name too long', method: 'PUT', path: '/api/settings', body: { display_name: 'x'.repeat(41) }, status: 400, code: 'invalid_settings' },
    { name: 'unknown lib icon', method: 'PUT', path: '/api/settings', body: { favicon: 'lib:nope' }, status: 400, code: 'invalid_icon' },
  ]
  for (const t of table) {
    const r = await mockRequest(t.method, t.path, t.body)
    assert.equal(r.status, t.status, t.name)
    assert.equal((r.body as { code?: string }).code, t.code, t.name)
  }
})

test('contract: mock layout keys and the hidden rule', async () => {
  const layout = (await ok('GET', '/api/layouts/desktop-horizontal')) as { version: number; items: { key: string; kind: string; app_id?: string; size: string }[]; hidden: string[] }
  assert.deepEqual(
    layout.items.slice(0, 2).map((i) => [i.app_id, i.size]),
    [
      ['system', 'xl'],
      ['containers', 'l'],
    ],
    'built-in apps start on the home screen at XL and L',
  )
  const bad = await mockRequest('PUT', '/api/layouts/desktop-horizontal', {
    base_version: layout.version,
    items: [...layout.items, { key: 'app:jjz#UPPER123', kind: 'app', app_id: 'jjz', size: 'icon' }],
    hidden: layout.hidden,
  })
  assert.equal(bad.status, 400)
  assert.equal((bad.body as { code: string }).code, 'invalid_layout')

  await placeJjzAgain()
  const one = (await ok('POST', '/api/layouts/desktop-horizontal/ops', { op: 'remove', app_id: 'jjz' })) as {
    result: { items: { app_id?: string }[]; hidden: string[] }
  }
  assert.equal(one.result.items.filter((i) => i.app_id === 'jjz').length, 1, 'one block left')
  assert.ok(!one.result.hidden.includes('jjz'), 'not hidden while a block is left')
  const two = (await ok('POST', '/api/layouts/desktop-horizontal/ops', { op: 'remove', app_id: 'jjz' })) as {
    result: { hidden: string[] }
  }
  assert.ok(two.result.hidden.includes('jjz'), 'hidden after the last block')
})

// ---- mock-v1 pure views ----

const it = (key: string, app_id: string | undefined, size: 'icon' | 's' | 'm' | 'l' | 'xl') =>
  ({ key, kind: app_id ? 'app' : 'spacer', app_id, size }) as const

test('mock positionText', () => {
  const items = [it('app:a', 'a', 'icon'), it('app:x', 'x', 'm'), it('spacer:1', undefined, 's'), it('app:x#k3m9q2x7', 'x', 'icon')]
  const table: { name: string; layout: 'desktop-horizontal' | 'desktop-vertical' | 'phone-vertical'; appId: string; want: string }[] = [
    { name: 'several blocks: layout name once', layout: 'desktop-horizontal', appId: 'x', want: '桌面横向第 2 个（m 4×2）、第 4 个（icon 1×1）' },
    { name: 'vertical desktop', layout: 'desktop-vertical', appId: 'a', want: '桌面纵向第 1 个（icon 1×1）' },
    { name: 'phone: size only', layout: 'phone-vertical', appId: 'x', want: '手机第 2 个（m）、第 4 个（icon）' },
    { name: 'not placed: hidden', layout: 'phone-vertical', appId: 'z', want: '手机已隐藏' },
  ]
  for (const t of table) assert.equal(positionText(t.layout, items, t.appId), t.want, t.name)
})

test('mock buildPrompt', () => {
  const app = {
    id: 'jjz',
    name: '进京证管家',
    icon: homeAppService.icon,
    kind: 'service',
    source: 'mcp',
    widgets: [{ name: 'status', sizes: ['s', 'm'], refresh: 600 }],
  } as unknown as HomeApp
  const lines = (p: string) => p.split('\n')
  const full = lines(
    buildPrompt({
      app: { ...app, local_url: 'http://127.0.0.1:5111/', health: 'up' },
      workdir: '/w',
      owner: 'openclaw',
      integrations: [{ name: '高德', url: 'https://a/v3', note: 'n' }, { name: '只有名字' }],
      desktop: 'D',
      phone: 'P',
    }),
  )
  assert.equal(full[0], 'Hearth 应用上下文（由 Hearth 生成，可直接交给 agent）')
  assert.deepEqual(full.slice(1, 18), [
    '- app_id: jjz',
    '- 名称: 进京证管家',
    '- 类型: 本机服务',
    '- 说明: 无',
    '- 打开地址: 无',
    '- 本地地址: http://127.0.0.1:5111/',
    '- 远程地址: 未暴露',
    '- 代码目录: /w',
    '- 归属: openclaw',
    '- 主屏位置: D；P',
    '- 显示尺寸: status（s、m）',
    // The preview line, as the server's (ui_context.go / preview.go previewLine).
    '- 预览: 未设置预览地址，空格预览显示组件 status 的页面，不加载应用自己的页面；应用自己的页面能否被嵌入未检查；画幅 自动。' +
      '查看能否嵌入：hearth app preview-check jjz（MCP app_preview_check）；' +
      '改地址或画幅：hearth app meta jjz --preview-url <地址|/w/<app_id>/<name>，留空恢复默认> [--preview-orientation auto|portrait|landscape]（MCP app_set_meta 的 preview_url / preview_orientation）。',
    '- 实测反馈: 暂无。实测反馈来自用户打开过主屏或预览的浏览器，没有打开过就没有',
    '- 集成的 API:',
    '  - 高德：https://a/v3 — n',
    '  - 只有名字',
    '- 健康: 运行中',
  ])
  assert.match(full[18], /^先运行 `hearth agent-docs`/)
  const bare = lines(buildPrompt({ app: { ...app, kind: 'link', widgets: [] }, owner: 'user', integrations: [], desktop: 'D', phone: 'P' }))
  assert.ok(bare.includes('- 类型: 链接'))
  assert.ok(bare.includes('- 代码目录: 未登记'))
  assert.ok(bare.includes('- 显示尺寸: 只有图标'))
  assert.ok(!bare.some((l) => l.startsWith('- 实测反馈:')))
  assert.ok(bare.includes('- 集成的 API: 无'))
  assert.ok(bare.includes('- 健康: 未知'))
  assert.ok(!full.join('\n').includes('notify'), 'no key in the prompt')
})

test('mock region page HTML (batch plan §4.6)', () => {
  const tokens = { t1: 'x', accent: 'y' }
  const html = (size: 's' | 'm' | 'l' | 'xl', device: 'desktop' | 'phone' = 'desktop') => mockWidgetHtml('jjz', '进京证 <管家>', 'status', size, device, 'dark', tokens)
  assert.equal(html('m'), html('m'), 'deterministic')
  // N = (char codes of "jjz" + "status") % 90 + 10
  const sum = [...'jjzstatus'].reduce((n, c) => n + c.charCodeAt(0), 0)
  assert.ok(html('s').includes(`<div class="hero">${(sum % 90) + 10}<small>%</small></div>`))
  assert.ok(html('s').includes(':root{color-scheme:dark;--accent:y;--t1:x;--pad:16px;--hero:40px}'))
  assert.ok(html('s', 'phone').includes('--pad:12px;--hero:32px}'))
  const table: { size: 's' | 'm' | 'l' | 'xl'; rows: number; head: boolean; bar: boolean }[] = [
    { size: 's', rows: 0, head: false, bar: false },
    { size: 'm', rows: 0, head: true, bar: true },
    { size: 'l', rows: 5, head: true, bar: false },
    { size: 'xl', rows: 3, head: true, bar: false },
  ]
  for (const t of table) {
    const h = html(t.size)
    assert.equal((h.match(/class="row"/g) ?? []).length, t.rows, t.size)
    assert.equal(h.includes('<div class="wh">进京证 &#60;管家&#62;<span class="meta">刚刚</span></div>'), t.head, t.size)
    assert.equal(h.includes('<b style="width:62%"></b>'), t.bar, t.size)
  }
})
