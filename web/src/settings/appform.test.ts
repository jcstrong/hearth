import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { AppContext, AppKind, HomeApp, Integration, WidgetDecl } from '../lib/types'
import { previewStateOf } from '../lib/widget'
import {
  DELETE_CONFIRM_TITLE,
  MUTED_FOREVER,
  ROTATE_CONFIRM,
  ROTATE_CONFIRM_TITLE,
  addressMeta,
  buildNewLinkRequest,
  configuredCount,
  dateTimeText,
  deleteConfirmBody,
  healthLabel,
  heroMeta,
  infoRows,
  integrationAuthLabel,
  integrationKindLabel,
  integrationKindOf,
  keyHintText,
  kindLabel,
  lanRow,
  layoutSummary,
  muteChoice,
  muteStatus,
  muteText,
  muteUntil,
  mutedUntilOf,
  removeIntegration,
  refreshText,
  replaceIntegration,
  sizeRows,
  sizesText,
  sourceLabel,
  validIntegration,
  validLinkName,
  validLinkUrl,
} from './appform'

// A fixed "now" so the time texts are deterministic in the local time zone.
const NOW = new Date(2026, 10, 17, 12, 0).getTime()

const decl = (sizes: WidgetDecl['sizes'], refresh: number): WidgetDecl => ({ name: 'w', sizes, refresh })
const integ = (name: string, url?: string, note?: string): Integration => (url === undefined && note === undefined ? { name } : { name, ...(url !== undefined ? { url } : {}), ...(note !== undefined ? { note } : {}) })

// An app and its context for the tests of what the page shows.
const wdecl = (name: string, sizes: WidgetDecl['sizes'], refresh: number, source?: WidgetDecl['source']): WidgetDecl => ({
  name,
  sizes,
  refresh,
  ...(source !== undefined ? { source } : {}),
})
const app = (more: Partial<HomeApp> = {}): HomeApp => ({
  id: 'jjz',
  name: '进京证管家',
  icon: { type: 'glyph', glyph: { char: '进', light: { bg: 'bg-light', fg: 'fg-light' }, dark: { bg: 'bg-dark', fg: 'fg-dark' } } },
  kind: 'static',
  source: 'cli',
  widgets: [],
  ...more,
})
const ctx = (more: Partial<AppContext> = {}): AppContext => ({
  app: app(),
  owner: 'chen',
  layouts: [],
  widgets: [],
  prompt: '',
  created_at: 0,
  integrations: [],
  notify: {},
  exposure: null,
  can_expose: false,
  preview: previewStateOf(more.app ?? app()),
  ...more,
})

test('kindLabel (batch plan §3.5 item 1)', () => {
  assert.equal(kindLabel('service'), '本机服务')
  assert.equal(kindLabel('link'), '链接')
  assert.equal(kindLabel('static'), '静态页面')
  assert.equal(kindLabel('builtin'), '官方')
})

test('sourceLabel (batch plan §3.5 item 7)', () => {
  const table: { source: Parameters<typeof sourceLabel>[0]; want: string }[] = [
    { source: 'cli', want: '发布' },
    { source: 'api', want: '发布' },
    // An agent's app is named as one everywhere, the app page included.
    { source: 'mcp', want: 'Agent 添加' },
    { source: 'discovered', want: '发现' },
    { source: 'manual', want: '手动添加' },
    { source: 'builtin', want: '预装' },
  ]
  for (const t of table) assert.equal(sourceLabel(t.source), t.want, t.source)
})

test('healthLabel (batch plan §3.5 item 7)', () => {
  assert.equal(healthLabel('up'), '运行中')
  assert.equal(healthLabel('down'), '已停止')
  assert.equal(healthLabel('unknown'), '未知')
})

test('muteChoice (batch plan §3.5 item 6)', () => {
  const table: { name: string; mutedUntil: number | undefined; want: ReturnType<typeof muteChoice> }[] = [
    { name: 'absent', mutedUntil: undefined, want: 'off' },
    { name: 'expired', mutedUntil: NOW - 1, want: 'off' },
    { name: 'exactly now', mutedUntil: NOW, want: 'off' },
    { name: 'forever', mutedUntil: MUTED_FOREVER, want: 'forever' },
    { name: 'one hour left exactly', mutedUntil: NOW + 3_600_000, want: '1h' },
    { name: 'under an hour left', mutedUntil: NOW + 3_000_000, want: '1h' },
    { name: 'eight hours left exactly', mutedUntil: NOW + 28_800_000, want: '8h' },
    { name: 'between one and eight hours', mutedUntil: NOW + 7_200_000, want: '8h' },
    { name: 'past eight hours', mutedUntil: NOW + 86_400_000, want: 'custom' },
  ]
  for (const t of table) assert.equal(muteChoice(t.mutedUntil, NOW), t.want, t.name)
})

test('muteUntil is the inverse of muteChoice for the four segments (batch plan §3.5 item 6)', () => {
  assert.equal(muteUntil('off', NOW), null)
  assert.equal(muteUntil('1h', NOW), NOW + 3_600_000)
  assert.equal(muteUntil('8h', NOW), NOW + 28_800_000)
  assert.equal(muteUntil('forever', NOW), MUTED_FOREVER)
  const choices = ['1h', '8h'] as const
  for (const c of choices) {
    const until = muteUntil(c, NOW) as number
    assert.equal(muteChoice(until, NOW), c, `${c} round-trips through muteChoice`)
  }
  assert.equal(muteChoice(muteUntil('forever', NOW) as number, NOW), 'forever')
})

test('muteText (batch plan §3.5 item 6)', () => {
  assert.equal(muteText(undefined, NOW), '未静音')
  assert.equal(muteText(NOW - 1, NOW), '未静音', 'an expired mute reads as off')
  assert.equal(muteText(MUTED_FOREVER, NOW), '已静音，直到取消')
  // One hour ahead is later the same day: formatTime gives just the clock time.
  assert.equal(muteText(NOW + 3_600_000, NOW), `静音到 13:00`)
})

test('sizesText (batch plan §3.5 item 4)', () => {
  assert.equal(sizesText(decl(['s', 'm'], 0)), 'S、M · 不自动刷新')
  assert.equal(sizesText(decl(['m', 'l', 'xl'], 600)), 'M、L、XL · 每 10 分钟刷新')
  assert.equal(sizesText(decl(['s'], 60)), 'S · 每 1 分钟刷新')
  assert.equal(sizesText(decl(['l'], 90)), 'L · 每 1.5 分钟刷新')
  assert.equal(sizesText(decl(['xl'], 30)), 'XL · 每 30 秒刷新', 'under a minute counts in seconds')
})

test('refreshText', () => {
  assert.equal(refreshText({ refresh: 0 }), '不自动刷新')
  assert.equal(refreshText({ refresh: 30 }), '每 30 秒刷新', 'under a minute counts in seconds')
  assert.equal(refreshText({ refresh: 59 }), '每 59 秒刷新')
  assert.equal(refreshText({ refresh: 60 }), '每 1 分钟刷新')
  assert.equal(refreshText({ refresh: 600 }), '每 10 分钟刷新')
  assert.equal(refreshText({ refresh: 90 }), '每 1.5 分钟刷新')
  assert.equal(refreshText({ refresh: 3600 }), '每 60 分钟刷新')
})

test('validLinkName', () => {
  const table: { name: string; s: string; want: boolean }[] = [
    { name: 'plain', s: '家庭 NAS', want: true },
    { name: 'one character', s: 'a', want: true },
    { name: 'exactly 40', s: '四'.repeat(40), want: true },
    { name: 'trimmed', s: '  Immich  ', want: true },
    { name: 'empty', s: '', want: false },
    { name: 'only spaces', s: '   ', want: false },
    { name: '41 characters', s: '四'.repeat(41), want: false },
  ]
  for (const t of table) assert.equal(validLinkName(t.s), t.want, t.name)
})

test('validLinkUrl', () => {
  const table: { name: string; s: string; want: boolean }[] = [
    { name: 'http with host and port', s: 'http://192.168.1.10:8096/', want: true },
    { name: 'https', s: 'https://immich.tailnet-name.ts.net/', want: true },
    { name: 'trimmed', s: '  http://a/  ', want: true },
    { name: 'user info', s: 'http://user:pass@192.168.1.10/', want: false },
    { name: 'no scheme', s: '192.168.1.10:8096/', want: false },
    { name: 'other scheme', s: 'ftp://example.com/', want: false },
    { name: 'javascript', s: 'javascript:alert(1)', want: false },
    { name: 'empty', s: '', want: false },
    { name: 'over 2048 characters', s: 'http://a/' + 'x'.repeat(2050), want: false },
  ]
  for (const t of table) assert.equal(validLinkUrl(t.s), t.want, t.name)
})

test('validIntegration', () => {
  const table: { name: string; i: Integration; want: string | null }[] = [
    { name: 'normal with url and note', i: integ('高德地图 API', 'https://restapi.amap.com/v3', '查路线'), want: null },
    { name: 'name only', i: integ('本地 API'), want: null },
    { name: 'empty url is omitted', i: integ('x', ''), want: null },
    { name: 'url with a query string', i: integ('x', 'https://api.example.com/v3?key=abc'), want: '地址里不要放 key 或 token，请填到下方密钥栏' },
    { name: 'url with user info', i: integ('x', 'https://key:secret@api.example.com/v3'), want: '地址里不要放 key 或 token，请填到下方密钥栏' },
    { name: 'not http(s)', i: integ('x', 'ftp://example.com/data'), want: '地址需要是 http(s) 地址' },
    { name: 'relative url', i: integ('x', '/api/v3'), want: '地址需要是 http(s) 地址' },
    { name: 'name too long', i: integ('四'.repeat(41)), want: '名称需要 1–40 个字' },
    { name: 'name blank after trim', i: integ('  '), want: '名称需要 1–40 个字' },
    { name: 'note too long', i: integ('x', undefined, '字'.repeat(201)), want: '说明最多 200 个字' },
    { name: 'note at the limit', i: integ('x', undefined, '字'.repeat(200)), want: null },
    { name: 'api rejects target', i: { kind: 'api', name: 'x', target: 'yt-dlp' }, want: 'HTTP API 类型请使用地址栏，不要填写命令/路径' },
    { name: 'cli valid', i: { kind: 'cli', name: '下载器', target: 'yt-dlp -f best', note: '视频下载' }, want: null },
    { name: 'local valid', i: { kind: 'local', name: '状态库', target: '/var/lib/app/state.db' }, want: null },
    { name: 'cli rejects url', i: { kind: 'cli', name: 'x', url: 'https://example.com' }, want: 'CLI 或本地数据来源不需要填写 HTTP 地址，请填到命令/路径栏' },
    { name: 'local rejects auth', i: { kind: 'local', name: 'x', target: '/tmp/a', auth_kind: 'bearer' }, want: 'CLI 或本地数据来源不保存 API 鉴权或密钥' },
    { name: 'cli rejects key', i: { kind: 'cli', name: 'x', target: 'ls', key: 'sec' }, want: 'CLI 或本地数据来源不保存 API 鉴权或密钥' },
    { name: 'cli rejects multiline target', i: { kind: 'cli', name: 'x', target: 'ls\nrm' }, want: '命令或路径需为单行且最多 500 个字' },
  ]
  for (const t of table) assert.equal(validIntegration(t.i), t.want, t.name)
})

test('integrationKindOf / integrationKindLabel / integrationAuthLabel', () => {
  assert.equal(integrationKindOf({}), 'api')
  assert.equal(integrationKindOf({ kind: 'api' }), 'api')
  assert.equal(integrationKindOf({ kind: 'cli' }), 'cli')
  assert.equal(integrationKindOf({ kind: 'local' }), 'local')
  assert.equal(integrationKindLabel('api'), 'HTTP API')
  assert.equal(integrationKindLabel('cli'), '本机 CLI')
  assert.equal(integrationKindLabel('local'), '本地数据')
  assert.equal(integrationAuthLabel({ kind: 'cli', auth_kind: 'bearer', key_hint: 'ab…' }), '')
})

test('replaceIntegration (batch plan §3.5 item 5)', () => {
  const list = [integ('a'), integ('b'), integ('c')]
  const replaced = replaceIntegration(list, 1, integ('B'))
  assert.deepEqual(replaced.map((i) => i.name), ['a', 'B', 'c'])
  assert.notEqual(replaced, list, 'returns a new array')
  assert.deepEqual(list.map((i) => i.name), ['a', 'b', 'c'], 'does not mutate the input')
  assert.deepEqual(replaceIntegration(list, list.length, integ('d')).map((i) => i.name), ['a', 'b', 'c', 'd'], 'appending at list.length')
  assert.deepEqual(replaceIntegration(list, -1, integ('x')).map((i) => i.name), ['a', 'b', 'c'], 'below range is a no-op copy')
  assert.deepEqual(replaceIntegration(list, 9, integ('x')).map((i) => i.name), ['a', 'b', 'c'], 'above range is a no-op copy')
})

test('removeIntegration (batch plan §3.5 item 5)', () => {
  const list = [integ('a'), integ('b'), integ('c')]
  const removed = removeIntegration(list, 0)
  assert.deepEqual(removed.map((i) => i.name), ['b', 'c'])
  assert.notEqual(removed, list, 'returns a new array')
  assert.deepEqual(removeIntegration(list, 3).map((i) => i.name), ['a', 'b', 'c'], 'outside the list is a no-op copy')
  assert.deepEqual(removeIntegration(list, -1).map((i) => i.name), ['a', 'b', 'c'])
})

// ---- what the app page shows ----

test('sizeRows: one row per size, smallest first, with the cells it takes on a board', () => {
  const rows = sizeRows(app())
  assert.deepEqual(
    rows.map((r) => r.size),
    ['s', 'm', 'l', 'xl'],
  )
  assert.deepEqual(
    rows.map((r) => r.grid),
    ['2 × 2', '4 × 2', '4 × 4', '8 × 4'],
  )
  assert.deepEqual(
    rows.map((r) => r.decl),
    [null, null, null, null],
    'nothing is configured',
  )
  assert.deepEqual(
    rows.map((r) => r.source),
    [null, null, null, null],
    'an unconfigured size has no source to show',
  )
})

test('sizeRows: each size finds the first declaration whose sizes include it', () => {
  const rows = sizeRows(
    app({
      widgets: [wdecl('概览', ['m', 'l'], 600, 'page'), wdecl('宽屏', ['xl'], 3600), wdecl('小卡', ['s'], 0, 'template'), wdecl('状态', ['l'], 60, 'embed')],
    }),
  )
  assert.deepEqual(
    rows.map((r) => r.decl?.name ?? null),
    ['小卡', '概览', '概览', '宽屏'],
  )
  assert.deepEqual(
    rows.map((r) => r.source),
    ['结构化模板', '自由组件页', '自由组件页', null],
    'a declaration without a source shows no badge',
  )
  assert.deepEqual(
    rows.map((r) => r.grid),
    ['2 × 2', '4 × 2', '4 × 4', '8 × 4'],
  )
})

test('configuredCount counts the sizes that have a declaration', () => {
  assert.equal(configuredCount(app()), 0)
  assert.equal(configuredCount(app({ widgets: [wdecl('a', ['m'], 0)] })), 1)
  assert.equal(configuredCount(app({ widgets: [wdecl('a', ['m', 'l'], 0), wdecl('b', ['l', 'xl'], 0)] })), 3, 'a size two declarations cover counts once')
  assert.equal(configuredCount(app({ widgets: [wdecl('a', ['s', 'm', 'l', 'xl'], 0)] })), 4)
})

test('mutedUntilOf: the app\'s own mute comes first, else the one its context reports', () => {
  assert.equal(mutedUntilOf(ctx()), undefined)
  assert.equal(mutedUntilOf(ctx({ notify: { muted_until: NOW + 1000 } })), NOW + 1000)
  assert.equal(mutedUntilOf(ctx({ app: app({ muted_until: NOW + 2000 }) })), NOW + 2000)
  assert.equal(mutedUntilOf(ctx({ app: app({ muted_until: NOW + 2000 }), notify: { muted_until: NOW + 1000 } })), NOW + 2000)
})

test('heroMeta', () => {
  assert.equal(heroMeta(ctx(), NOW), '只有图标')
  assert.equal(heroMeta(ctx({ app: app({ widgets: [wdecl('a', ['m'], 0)] }) }), NOW), '1 个组件')
  assert.equal(heroMeta(ctx({ app: app({ widgets: [wdecl('a', ['m', 'xl'], 0), wdecl('b', ['l'], 0)] }) }), NOW), '3 个组件')
  assert.equal(heroMeta(ctx({ static_version: 3 }), NOW), '只有图标 · v3', 'a static page shows its version')
  assert.equal(heroMeta(ctx({ static_version: 3, app: app({ kind: 'service' }) }), NOW), '只有图标', 'the version is a static page\'s')
  assert.equal(heroMeta(ctx({ static_version: undefined }), NOW), '只有图标')
  assert.equal(heroMeta(ctx({ app: app({ muted_until: NOW + 3_600_000 }) }), NOW), '只有图标 · 静音到 13:00')
  assert.equal(heroMeta(ctx({ app: app({ muted_until: MUTED_FOREVER }) }), NOW), '只有图标 · 已静音，直到取消')
  assert.equal(heroMeta(ctx({ app: app({ muted_until: NOW - 1 }) }), NOW), '只有图标', 'an expired mute is not mentioned')
  assert.equal(heroMeta(ctx({ app: app({ muted_until: NOW, widgets: [wdecl('a', ['s'], 0)] }) }), NOW), '1 个组件', 'a mute that ends now is not mentioned')
  // A page hosted for the preview alone serves no size, so it is counted apart from the components.
  const preview = wdecl('preview', [], 300, 'page')
  assert.equal(heroMeta(ctx({ app: app({ widgets: [preview] }) }), NOW), '只有图标 · 1 个预览页')
  assert.equal(heroMeta(ctx({ app: app({ widgets: [wdecl('a', ['m'], 0), preview] }) }), NOW), '1 个组件 · 1 个预览页')
  assert.equal(heroMeta(ctx({ app: app({ widgets: [preview, { ...preview, name: 'gallery' }] }) }), NOW), '只有图标 · 2 个预览页')
  assert.equal(
    heroMeta(ctx({ app: app({ muted_until: NOW + 3_600_000 }), notify: { muted_until: NOW + 3_600_000 }, static_version: 3 }), NOW),
    '只有图标 · 静音到 13:00 · v3',
    'every part, in its order',
  )
})

test('muteStatus', () => {
  const table: { name: string; mutedUntil: number | undefined; want: string }[] = [
    { name: 'not muted', mutedUntil: undefined, want: '正常接收' },
    { name: 'expired', mutedUntil: NOW - 1, want: '正常接收' },
    { name: 'one hour', mutedUntil: NOW + 3_600_000, want: '静音 1 小时' },
    { name: 'eight hours', mutedUntil: NOW + 28_800_000, want: '静音 8 小时' },
    { name: 'forever', mutedUntil: MUTED_FOREVER, want: '一直静音' },
    { name: 'past eight hours says until when', mutedUntil: NOW + 86_400_000, want: '静音到 11-18 12:00' },
  ]
  for (const t of table) assert.equal(muteStatus(t.mutedUntil, NOW), t.want, t.name)
})

test('lanRow', () => {
  assert.deepEqual(lanRow(app({ lan_port: 8501 }), 'home-server'), { kind: 'address', address: 'http://home-server:8501/' })
  assert.deepEqual(lanRow(app({ lan_port: 8501, kind: 'link', source: 'manual' }), '192.168.1.10'), {
    kind: 'address',
    address: 'http://192.168.1.10:8501/',
  })
  assert.deepEqual(lanRow(app({ kind: 'builtin' }), 'home-server'), { kind: 'text', text: '随 Hearth 地址' })
  assert.deepEqual(lanRow(app({ kind: 'link' }), 'home-server'), { kind: 'text', text: '不经 Hearth' })
  assert.deepEqual(lanRow(app({ kind: 'service' }), 'home-server'), { kind: 'text', text: '不经 Hearth' })
  assert.deepEqual(lanRow(app({ kind: 'static' }), 'home-server'), { kind: 'text', text: '不经 Hearth' })
})

test('addressMeta', () => {
  assert.equal(addressMeta(app({ kind: 'static' })), '静态页面 · 由 Hearth 托管')
  const kinds: AppKind[] = ['service', 'link', 'builtin']
  const want = ['本机服务', '链接', '官方']
  kinds.forEach((kind, i) => assert.equal(addressMeta(app({ kind })), want[i], kind))
})

test('keyHintText', () => {
  assert.equal(keyHintText('a3f2'), 'a3f2…')
  assert.equal(keyHintText(undefined), '无')
  assert.equal(keyHintText(''), '无')
})

test('dateTimeText, in local time', () => {
  assert.equal(dateTimeText(new Date(2026, 10, 17, 9, 5).getTime()), '2026-11-17 09:05')
  assert.equal(dateTimeText(new Date(2026, 0, 2, 23, 59).getTime()), '2026-01-02 23:59')
})

test('infoRows', () => {
  const created = new Date(2026, 10, 12, 20, 18).getTime()
  const base = ctx({ owner: 'chen', workdir: '~/hearth/apps/jjz', created_at: created })
  assert.deepEqual(infoRows(base, NOW), [
    { label: '类型', text: '静态页面' },
    { label: '来源', text: '发布' },
    { label: '归属', text: 'chen' },
    { label: '代码目录', text: '~/hearth/apps/jjz' },
    { label: '创建时间', text: '2026-11-12 20:18' },
    { label: '健康', text: '未知' },
  ])
  assert.deepEqual(
    infoRows({ ...base, static_version: 3 }, NOW).map((r) => r.label),
    ['类型', '来源', '归属', '代码目录', '创建时间', '版本', '健康'],
    'a static page has its version before 健康',
  )
  assert.equal(infoRows({ ...base, static_version: 3 }, NOW)[5]?.text, 'v3')
  assert.deepEqual(
    infoRows({ ...base, static_version: 3, app: app({ kind: 'service' }) }, NOW).map((r) => r.label),
    ['类型', '来源', '归属', '代码目录', '创建时间', '健康'],
    'another kind has no version row',
  )
  assert.equal(infoRows(ctx({ workdir: undefined }), NOW)[3]?.text, '未登记')
  assert.equal(infoRows(ctx({ workdir: '' }), NOW)[3]?.text, '未登记')
  assert.equal(infoRows(ctx({ created_at: 0 }), NOW)[4]?.text, '')

  const rich = ctx({
    owner: 'openclaw',
    workdir: '/opt/video-dl',
    created_at: created,
    layouts: [
      { layout_id: 'desktop-horizontal', hidden: false, index: 0, size: 'm' },
      { layout_id: 'phone-vertical', hidden: false, index: 1, size: 'icon' },
      { layout_id: 'phone-horizontal', hidden: true, index: -1 },
    ],
    app: app({
      kind: 'service',
      service_unit: 'video-dl.service',
      container: 'video_dl',
      image: 'ghcr.io/demo/video-dl:latest',
      process: 'python3',
    }),
  })
  assert.deepEqual(
    infoRows(rich, NOW).map((r) => [r.label, r.text]),
    [
      ['类型', '本机服务'],
      ['来源', '发布'],
      ['归属', 'openclaw'],
      ['代码目录', '/opt/video-dl'],
      ['守护服务', 'video-dl.service'],
      ['容器', 'video_dl'],
      ['镜像', 'ghcr.io/demo/video-dl:latest'],
      ['进程', 'python3'],
      ['主屏位置', '桌面横屏 (M) · 手机竖屏 (图标)'],
      ['创建时间', '2026-11-12 20:18'],
      ['健康', '未知'],
    ],
  )
  assert.equal(layoutSummary([]), '')
})

test('infoRows: the health row and when it was checked', () => {
  const rows = (more: Partial<AppContext>): string => infoRows(ctx(more), NOW).at(-1)?.text ?? ''
  assert.equal(rows({}), '未知')
  assert.equal(rows({ app: app({ health: 'up' }) }), '运行中')
  assert.equal(rows({ app: app({ health: 'down' }) }), '已停止')
  assert.equal(rows({ app: app({ health: 'unknown' }) }), '未知')
  assert.equal(rows({ app: app({ health: 'up' }), health_checked_at: NOW - 120_000 }), '运行中 · 检查于 11:58')
  assert.equal(rows({ app: app({ health: 'down' }), health_checked_at: NOW - 30_000 }), '已停止 · 检查于 刚刚')
  assert.equal(rows({ app: app({ health: 'down' }), health_checked_at: NOW }), '已停止 · 检查于 刚刚')
  assert.equal(rows({ app: app({ health: 'up' }), health_checked_at: new Date(2026, 10, 16, 9, 30).getTime() }), '运行中 · 检查于 昨天 09:30')
})

test('the two confirms', () => {
  assert.equal(ROTATE_CONFIRM_TITLE, '重新生成通知 key？')
  assert.equal(DELETE_CONFIRM_TITLE, '删除应用')
  assert.deepEqual(
    ROTATE_CONFIRM.map((p) => p.lead + p.rest),
    [
      '立即生效。旧 key 从这一刻起失效，不用重启 Hearth。',
      '还在用旧 key 的地方会开始收到 401：网页里的脚本、定时任务、agent，以及按 Bark 兼容路径填写的地方，直到换成新 key。',
      '完整的新 key 只显示这一次。请马上复制并交给它们。',
    ],
  )
  for (const p of ROTATE_CONFIRM) assert.ok(p.lead !== '' && p.rest !== '', 'each paragraph has its bold lead and the rest')
  assert.equal(
    deleteConfirmBody('进京证管家'),
    '删除「进京证管家」？主屏上它的所有位置都会移除；Hearth 为它创建的远程访问配置也会删除，应用自己的程序和文件不受影响。之后可在「添加应用 › 发现 · 未采纳」里恢复，组件与集成的密钥不会一起恢复。',
  )
})

test('buildNewLinkRequest: requires name and at least one valid URL, keeps optional preview & integrations', () => {
  const empty = buildNewLinkRequest({
    name: ' ',
    localUrl: '',
    remoteUrl: '',
    icon: '',
    description: '',
    previewUrl: '',
    previewOrientation: 'auto',
    integrations: [],
  })
  assert.deepEqual(empty, {
    ok: false,
    errors: { name: true, localUrl: false, remoteUrl: false, needOneUrl: true, previewUrl: false },
  })

  const badUrls = buildNewLinkRequest({
    name: 'Plex',
    localUrl: 'not-a-url',
    remoteUrl: 'ftp://plex.example',
    icon: '',
    description: '',
    previewUrl: 'javascript:alert(1)',
    previewOrientation: 'portrait',
    integrations: [],
  })
  assert.deepEqual(badUrls, {
    ok: false,
    errors: { name: false, localUrl: true, remoteUrl: true, needOneUrl: false, previewUrl: true },
  })

  const full = buildNewLinkRequest({
    name: ' Plex ',
    localUrl: ' http://192.168.1.10:32400/ ',
    remoteUrl: ' https://plex.ts.net/ ',
    icon: 'lib:plex',
    description: ' 媒体库 ',
    previewUrl: ' http://192.168.1.10:32400/web ',
    previewOrientation: 'landscape',
    integrations: [{ name: 'plex-api', url: 'http://192.168.1.10:32400', auth_kind: 'header', auth_name: 'X-Plex-Token', key: 'sec' }],
  })
  assert.deepEqual(full, {
    ok: true,
    req: {
      name: 'Plex',
      local_url: 'http://192.168.1.10:32400/',
      remote_url: 'https://plex.ts.net/',
      icon: 'lib:plex',
      description: '媒体库',
      preview_url: 'http://192.168.1.10:32400/web',
      preview_orientation: 'landscape',
      integrations: [{ name: 'plex-api', url: 'http://192.168.1.10:32400', auth_kind: 'header', auth_name: 'X-Plex-Token', key: 'sec' }],
    },
  })
})
