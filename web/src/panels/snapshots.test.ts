import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// The snapshot fixtures are shared with Go's contract shape test
// (internal/api/snapshots_test.go), and so is their rules file.
import restoreFixture from '../../../internal/api/testdata/contract/snapshot.restore.json'
import snapshotFixture from '../../../internal/api/testdata/contract/snapshot.json'
import rulesFile from '../../../internal/api/testdata/contract/snapshots.rules.json'
import snapshotsFixture from '../../../internal/api/testdata/contract/snapshots.json'
import { mockRequest, reset } from '../lib/mock'
import { stateHash } from '../lib/mock-snapshots'
import { compareShape, type ShapeRules } from '../lib/shape'
import {
  SERVER_EVENT_TYPES,
  type Change,
  type HomeApp,
  type LayoutItem,
  type Settings,
  type Snapshot,
  type SnapshotDetail,
  type SnapshotRestore,
  type SnapshotState,
  type Theme,
  type WriteResult,
} from '../lib/types'
import { getState, handleServerEvent, resetState, setUI } from '../state/store'
import {
  LAYOUT_NAMES,
  SNAPSHOT_GRIDS,
  SNAPSHOT_LAYOUT_IDS,
  layoutLabel,
  miniCell,
  miniGap,
  miniSize,
  miniTiles,
  originLabel,
  paletteName,
  snapshotFacts,
  tokenVars,
} from './snapshots'

const RULES = rulesFile as Record<string, ShapeRules>

const app = (id: string, size: LayoutItem['size']): LayoutItem => ({ key: `app:${id}`, kind: 'app', app_id: id, size })
const spacer = (key: string): LayoutItem => ({ key: `spacer:${key}`, kind: 'spacer', size: 's' })

async function ok(method: string, path: string, body?: unknown): Promise<unknown> {
  const r = await mockRequest(method, path, body)
  assert.ok(r.status >= 200 && r.status < 300, `${method} ${path}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  return r.body
}
const snapshots = async (): Promise<Snapshot[]> => (await ok('GET', '/api/snapshots')) as Snapshot[]
const settle = () => new Promise((r) => setTimeout(r, 0))

// ---- pure logic ----

test('originLabel: only where a snapshot came from by a restore is worth a mark', () => {
  assert.equal(originLabel('pre-restore'), '还原前')
  assert.equal(originLabel('auto'), null)
})

test('paletteName: built-in, then one the snapshot holds, else the id', () => {
  const own = [{ id: 'haiyan', name: '海盐' }]
  assert.equal(paletteName('ink', own), '纸墨')
  assert.equal(paletteName('haiyan', own), '海盐')
  assert.equal(paletteName('warm', own), 'warm')
  assert.equal(paletteName('gone', own), 'gone')
})

test('snapshotFacts: label / value pairs for the preview', () => {
  const blocks = [app('a', 'l'), spacer('ab12cd34')]
  const state: SnapshotState = {
    layouts: [
      { id: 'desktop-horizontal', stored: true, items: blocks, hidden: ['b'] },
      { id: 'desktop-vertical', stored: false, items: blocks, hidden: [] },
      { id: 'phone-vertical', stored: false, items: blocks, hidden: [] },
    ],
    theme: { scheme: 'dusk', neutral: 'auto', card: 'outline', radius: 20, gap: 16, icons: 'mono', mode: 'dark', flow: 'vertical' },
    palettes: [
      {
        id: 'haiyan',
        name: '海盐',
        kind: 'scheme',
        builtin: false,
        neutral: { hue: 200, chroma: 0.005 },
        accent: { hue: 200, chroma: 0.07, light_l: 0.47, dark_l: 0.82 },
      },
    ],
    settings: { display_name: '家里的服务器', favicon: '' },
    apps: [
      { id: 'a', name: 'A', icon: {}, description: '' },
      { id: 'b', name: 'B', icon: { glyph: 'B' }, description: 'd' },
      { id: 'c', name: 'C', icon: {}, description: '' },
    ],
  }
  assert.deepEqual(snapshotFacts(state), [
    ['主题', '配色 暮紫 · 深色'],
    ['样式', '卡片 描边 · 圆角 20 · 间距 16 · 图标 单色 · 桌面流向 纵向'],
    ['内容', '横向 2 块 · 纵向 2 块 · 手机 2 块 · 3 个应用 · 1 个自定义配色 · 1 个已隐藏'],
    ['名称', '家里的服务器 · Favicon 默认'],
  ])
  // Nothing optional is mentioned when it is not there.
  const bare: SnapshotState = { ...state, palettes: [], layouts: state.layouts.map((l) => ({ ...l, hidden: [] })), settings: { display_name: '', favicon: 'lib:x' } }
  const facts = snapshotFacts(bare)
  assert.equal(facts[2][1], '横向 2 块 · 纵向 2 块 · 手机 2 块 · 3 个应用')
  assert.equal(facts[3][1], '未设置 · Favicon 已自定义')
})

test('layoutLabel: a layout that was never saved says whether it is the default or follows it', () => {
  assert.equal(layoutLabel({ id: 'desktop-horizontal', stored: true }), '桌面横向')
  assert.equal(layoutLabel({ id: 'desktop-horizontal', stored: false }), '桌面横向（默认）')
  assert.equal(layoutLabel({ id: 'desktop-vertical', stored: false }), '桌面纵向（跟随）')
  assert.equal(layoutLabel({ id: 'phone-vertical', stored: false }), '手机（跟随）')
  assert.equal(layoutLabel({ id: 'phone-vertical', stored: true }), '手机')
  assert.equal(layoutLabel({ id: 'phone-horizontal', stored: false }), '手机横屏（跟随）')
  assert.equal(layoutLabel({ id: 'phone-horizontal', stored: true }), '手机横屏')
})

test('the four boards are offered in display order and named', () => {
  assert.deepEqual(SNAPSHOT_LAYOUT_IDS, ['desktop-horizontal', 'desktop-vertical', 'phone-vertical', 'phone-horizontal'])
  assert.deepEqual(SNAPSHOT_GRIDS, {
    'desktop-horizontal': { cols: 12, band_rows: 6 },
    'desktop-vertical': { cols: 12, band_rows: 0 },
    'phone-vertical': { cols: 4, band_rows: 0 },
    'phone-horizontal': { cols: 8, band_rows: 4 },
  })
  assert.deepEqual(
    SNAPSHOT_LAYOUT_IDS.map((id) => LAYOUT_NAMES[id]),
    ['桌面横向', '桌面纵向', '手机', '手机横屏'],
  )
})

test('miniCell: the whole layout fits and a small one is not blown up', () => {
  const board = SNAPSHOT_GRIDS['desktop-horizontal']
  const few = [app('a', 'm'), spacer('x'), app('b', 'icon')]
  assert.equal(miniCell(few, board, false, 520, 190), 18, 'a small board stops at the largest cell')
  assert.equal(miniCell([], board, false, 520, 190), 18, 'nothing to place')

  // Consecutive xl blocks pack flush (8 columns each, bridging band seams): 16 blocks (128 cols) still fit the width at cell 3.
  const bands = (n: number): LayoutItem[] => Array.from({ length: n }, (_, i) => app(`a${i}`, 'xl'))
  const sixteen = miniCell(bands(16), board, false, 520, 190)
  assert.equal(sixteen, 3)
  const size = miniSize(bands(16), board, false, sixteen, miniGap(sixteen))
  assert.ok(size.width <= 520 && size.height <= 190, `${size.width}×${size.height}`)
  // Beyond that the board is drawn at the smallest cell and outgrows the stage, which then scrolls.
  const eighteen = miniCell(bands(18), board, false, 520, 190)
  assert.equal(eighteen, 3)
  assert.ok(miniSize(bands(18), board, false, eighteen, miniGap(eighteen)).width > 520)
  // The tallest board (six rows) fits the height as well: two big blocks, a
  // wide one, a spacer, and a wide one that only finds room in the last two rows.
  const tall = [app('a', 'l'), app('b', 'l'), app('c', 'm'), spacer('x'), app('d', 'm')]
  const tallSize = miniSize(tall, board, false, 18, miniGap(18))
  assert.deepEqual(tallSize, { width: 12 * 18 + 11 * 2, height: 6 * 18 + 5 * 2 })
})

test('miniTiles: where each block goes, packed like the board', () => {
  const board = SNAPSHOT_GRIDS['desktop-horizontal']
  const items = [app('a', 'm'), spacer('x'), app('b', 'icon')]
  assert.deepEqual(miniTiles(items, board, false, 10, 1), [
    { key: 'app:a', kind: 'app', left: 0, top: 0, width: 43, height: 21 },
    { key: 'spacer:x', kind: 'spacer', left: 44, top: 0, width: 21, height: 21 },
    { key: 'app:b', kind: 'app', left: 66, top: 0, width: 10, height: 10 },
  ])
  // Three l blocks fill a band (twelve columns); the fourth starts the next one to the right.
  const ls = ['a', 'b', 'c', 'd', 'e'].map((id) => app(id, 'l'))
  assert.deepEqual(
    miniTiles(ls, board, false, 10, 0).map((t) => [t.left, t.top]),
    [
      [0, 0],
      [40, 0],
      [80, 0],
      [120, 0],
      [160, 0],
    ],
  )
  // On a phone xl counts as l.
  const phone = SNAPSHOT_GRIDS['phone-vertical']
  assert.deepEqual(miniTiles([app('a', 'xl')], phone, true, 10, 1)[0], { key: 'app:a', kind: 'app', left: 0, top: 0, width: 43, height: 43 })
  assert.equal(miniGap(5), 1)
  assert.equal(miniGap(18), 2)
})

test('tokenVars: every token as a custom property', () => {
  assert.deepEqual(tokenVars({ canvas: 'x', r: '12px', 'card-2': 'y' }), { '--canvas': 'x', '--r': '12px', '--card-2': 'y' })
})

// ---- the mock against the contract fixtures ----

beforeEach(() => {
  reset()
  resetState()
})

test('contract: mock matches the snapshot fixtures', async () => {
  const list = await snapshots()
  assert.deepEqual(compareShape(snapshotsFixture, list, RULES['snapshots.json']), [])
  const older = list.find((s) => !s.current)
  assert.ok(older, 'the seed has a snapshot to restore')
  const detail = await ok('GET', `/api/snapshots/${older.id}`)
  assert.deepEqual(compareShape(snapshotFixture, detail, RULES['snapshot.json']), [])
  const restored = await ok('POST', `/api/snapshots/${older.id}/restore`)
  assert.deepEqual(compareShape(restoreFixture, restored, RULES['snapshot.restore.json']), [])
})

// ---- the mock's behaviour ----

test('mock snapshots: the list starts with the current state and an earlier one', async () => {
  const list = await snapshots()
  assert.equal(list.length, 2)
  assert.equal(list[0].current, true, 'newest first, and that is the home screen')
  assert.equal(list[0].origin, 'auto')
  assert.equal(list[1].current, false)
  assert.ok(list.every((s) => /^\S+ · \d+ 块 · \d+ 个应用$/.test(s.summary)), JSON.stringify(list))
  const detail = (await ok('GET', `/api/snapshots/${list[0].id}`)) as SnapshotDetail
  assert.equal(detail.current, true)
  assert.deepEqual(
    detail.state.layouts.map((l) => [l.id, l.stored]),
    SNAPSHOT_LAYOUT_IDS.map((id, i) => [id, i === 0]),
  )
  assert.equal(detail.state.theme.scheme, 'ink')
  // The tokens are the ones the theme route gives for the same parameters.
  assert.deepEqual(detail.tokens, ((await ok('GET', '/api/theme')) as Theme).tokens)
  assert.notEqual(detail.tokens.light.canvas, detail.tokens.dark.canvas, 'two modes, two canvases')
  // A change makes the home screen differ from every snapshot.
  await ok('PUT', '/api/theme', { radius: 14 })
  assert.equal((await snapshots()).some((s) => s.current), false)
})

test('mock restore: brings the state back, keeps what it replaced, records a change per target', async () => {
  const seeded = await snapshots()
  const older = seeded[1]
  // A change that is no snapshot yet, as after an edit inside the quiet period.
  await ok('PUT', '/api/theme', { radius: 14 })
  const before = {
    theme: ((await ok('GET', '/api/theme')) as Theme).params,
    apps: (await ok('GET', '/api/ui/apps')) as HomeApp[],
  }
  const res = (await ok('POST', `/api/snapshots/${older.id}/restore`)) as WriteResult<SnapshotRestore>
  assert.equal(res.status, 'applied')
  assert.equal(res.result.snapshot.id, older.id)
  assert.equal(res.result.snapshot.current, true)
  assert.equal(res.result.pre_restore.origin, 'pre-restore')
  assert.equal(res.result.pre_restore.current, false)
  assert.equal(res.result.pre_restore.id !== seeded[0].id, true, 'the state that was replaced is a snapshot of its own')

  const targets = res.result.changes.map((c) => c.target)
  assert.deepEqual(targets.slice(0, 2), ['theme', 'layout:desktop-horizontal'])
  assert.ok(targets.includes('layout:desktop-vertical') && targets.includes('layout:phone-vertical'), targets.join(' '))
  assert.ok(targets.includes('app:ollama') && targets.includes('settings'), targets.join(' '))
  assert.ok(res.result.changes.every((c) => c.actor === 'user' && c.summary.startsWith('还原快照：')))

  const theme = ((await ok('GET', '/api/theme')) as Theme).params
  assert.deepEqual(
    { scheme: theme.scheme, radius: theme.radius, gap: theme.gap },
    { scheme: 'dusk', radius: 20, gap: 16 },
  )
  const apps = (await ok('GET', '/api/ui/apps')) as HomeApp[]
  assert.equal(apps.find((a) => a.id === 'ollama')?.name, 'Ollama · 本地模型')
  assert.equal(((await ok('GET', '/api/settings')) as Settings).display_name, '家里的服务器')
  // Declarations are not part of a snapshot and stay as they are.
  assert.deepEqual(
    apps.map((a) => a.widgets),
    before.apps.map((a) => a.widgets),
  )
  // The change log holds them, newest first.
  const changes = (await ok('GET', '/api/changes')) as Change[]
  assert.deepEqual(
    changes.slice(0, targets.length).map((c) => c.target),
    targets.slice().reverse(),
  )
  // Three snapshots now: the restored one leads, the one it replaced follows.
  const after = await snapshots()
  assert.equal(after.length, 3)
  assert.equal(after[0].id, older.id)
  assert.equal(after[1].id, res.result.pre_restore.id)
  assert.equal(after[1].origin, 'pre-restore')
  assert.ok(after[0].updated_at >= after[1].updated_at)

  // Going back: the state kept before the restore is a snapshot of its own,
  // and the layouts that only followed their source follow it again.
  const back = (await ok('POST', `/api/snapshots/${res.result.pre_restore.id}/restore`)) as WriteResult<SnapshotRestore>
  assert.equal(back.result.snapshot.current, true)
  assert.equal(((await ok('GET', '/api/theme')) as Theme).params.radius, before.theme.radius)
  assert.equal(((await ok('GET', '/api/theme')) as Theme).params.scheme, before.theme.scheme)
  assert.ok(back.result.changes.some((c) => c.summary.includes('恢复跟随来源')), JSON.stringify(back.result.changes))
  for (const id of ['desktop-vertical', 'phone-vertical']) {
    const layout = (await ok('GET', `/api/layouts/${id}`)) as { version: number }
    assert.equal(layout.version, 0, `${id} follows its source again`)
  }
})

test('mock snapshots: an unknown id, the current snapshot, and the limit of ten', async () => {
  const missing = await mockRequest('GET', '/api/snapshots/snp_nothere00')
  assert.equal(missing.status, 404)
  assert.equal((missing.body as { code: string }).code, 'snapshot_not_found')
  assert.equal((await mockRequest('POST', '/api/snapshots/snp_nothere00/restore')).status, 404)

  const list = await snapshots()
  const same = (await ok('POST', `/api/snapshots/${list[0].id}/restore`)) as WriteResult<SnapshotRestore>
  assert.deepEqual(same.result.changes, [], 'restoring the current state writes nothing')
  // The state it would have replaced is that very snapshot; nothing is kept twice.
  assert.equal(same.result.pre_restore.id, list[0].id)
  assert.equal(same.result.pre_restore.origin, 'auto')
  assert.equal((await snapshots()).length, 2)

  // Every restore keeps the state it replaces; the oldest give way beyond ten.
  const older = list[1]
  for (const radius of [8, 9, 10, 11, 13, 14, 15, 16, 17, 18, 19, 21]) {
    await ok('PUT', '/api/theme', { radius })
    await ok('POST', `/api/snapshots/${older.id}/restore`)
  }
  const kept = await snapshots()
  assert.equal(kept.length, 10)
  assert.equal(kept[0].hash, older.hash, 'the one restored last is the newest')
})

test('mock snapshot state: the hash follows the look, not the declarations', async () => {
  const list = await snapshots()
  const detail = (await ok('GET', `/api/snapshots/${list[0].id}`)) as SnapshotDetail
  assert.equal(stateHash(detail.state), list[0].hash, 'a stored state hashes to its snapshot')
  assert.equal(stateHash(structuredClone(detail.state)), list[0].hash)
  assert.notEqual(stateHash({ ...detail.state, apps: [] }), list[0].hash)
  const renamed = detail.state.apps.map((a, i) => (i === 0 ? { ...a, name: `${a.name}!` } : a))
  assert.notEqual(stateHash({ ...detail.state, apps: renamed }), list[0].hash)

  // A declaration leaves the home screen equal to its snapshot; a name does not.
  const widgets = ((await ok('GET', '/api/ui/apps')) as HomeApp[]).find((a) => a.id === 'vaultwarden')?.widgets ?? []
  await ok('PUT', '/api/apps/vaultwarden/meta', { widgets: [...widgets, { name: 'extra', sizes: ['s'], refresh: 0 }] })
  assert.equal((await snapshots())[0].current, true, 'a widget declaration is not part of the state')
  await ok('PUT', '/api/apps/vaultwarden/meta', { name: 'Vaultwarden 2' })
  assert.equal((await snapshots()).some((s) => s.current), false, 'a name is')
})

// ---- the store ----

test("snapshots.changed refetches the snapshots only while the snapshots panel is open", async () => {
  assert.ok(SERVER_EVENT_TYPES.includes('snapshots.changed'))
  const real = globalThis.fetch
  const calls: string[] = []
  globalThis.fetch = (async (input: RequestInfo | URL) => {
    calls.push(new URL(String(input), 'http://test.local').pathname)
    return new Response('[]', { status: 200 })
  }) as typeof fetch
  try {
    handleServerEvent({ type: 'snapshots.changed', data: { count: 2 } })
    await settle()
    assert.deepEqual(calls, [], 'drawer closed: nothing')

    setUI({ panel: 'snapshots' })
    handleServerEvent({ type: 'snapshots.changed', data: { count: 2 } })
    await settle()
    assert.deepEqual(calls, ['/api/snapshots'])
    assert.deepEqual(getState().snapshots, [])
  } finally {
    globalThis.fetch = real
  }
})
