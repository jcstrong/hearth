import { afterEach, beforeEach, describe, test } from 'node:test'
import assert from 'node:assert/strict'
import { appKey, removeFromDraft, resize } from '../grid/order'
import { pack } from '../grid/pack'
import type { Grid, Layout, LayoutDraft, LayoutId, LayoutItem, Size } from '../lib/types'
import { restoreSnapshotAndRefresh } from '../panels/revert'
import { enterEdit, getState, handleServerEvent, resetState, setState, updateDraft } from '../state/store'
import {
  EMPTY_HISTORY,
  HISTORY_LIMIT,
  closeDialog,
  commitEdit,
  compactBoard,
  conflictActor,
  confirmDiscard,
  editGeneration,
  firstFreeAfter,
  getSession,
  insertIntoBoard,
  insertionIndexAfter,
  installSession,
  isDirty,
  keepMine,
  rebaseEdit,
  record,
  recordStep,
  redo,
  redoStep,
  reinsert,
  removeBlock,
  requestExit,
  resizeBlock,
  sameDraft,
  saveRequest,
  shiftIndex,
  spotAfter,
  suspendHistory,
  switchLayoutWhileEditing,
  undo,
  undoStep,
} from './session'

const app = (id: string, size: Size = 'icon'): LayoutItem => ({ key: appKey(id), kind: 'app', app_id: id, size })
const spacer = (key: string, size: Size = 'icon'): LayoutItem => ({ key, kind: 'spacer', size })
const draft = (ids: string[], hidden: string[] = []): LayoutDraft => ({ items: ids.map((id) => app(id)), hidden })
const keys = (d: LayoutDraft): string[] => d.items.map((i) => i.key.replace('app:', ''))

// ---- pure ----

test('record / undoStep / redoStep walk the history', () => {
  const d0 = draft(['a'])
  const d1 = draft(['a', 'b'])
  const d2 = draft(['b', 'a'])
  let h = record(EMPTY_HISTORY, d0)
  h = record(h, d1)
  assert.equal(h.past.length, 2)
  const u1 = undoStep(h, d2)
  assert.ok(u1)
  assert.equal(u1.draft, d1)
  const u2 = undoStep(u1.history, u1.draft)
  assert.ok(u2)
  assert.equal(u2.draft, d0)
  assert.equal(undoStep(u2.history, u2.draft), null, 'nothing left to undo')
  const r1 = redoStep(u2.history, u2.draft)
  assert.ok(r1)
  assert.equal(r1.draft, d1)
  const r2 = redoStep(r1.history, r1.draft)
  assert.ok(r2)
  assert.equal(r2.draft, d2)
  assert.equal(redoStep(r2.history, r2.draft), null)
})

test('record clears redo and keeps at most the limit', () => {
  const u = undoStep(record(EMPTY_HISTORY, draft(['a'])), draft(['b']))
  assert.ok(u)
  assert.equal(u.history.future.length, 1)
  assert.equal(record(u.history, draft(['c'])).future.length, 0)

  let h = EMPTY_HISTORY
  for (let i = 0; i < HISTORY_LIMIT + 5; i++) h = record(h, draft([`x${i}`]))
  assert.equal(h.past.length, HISTORY_LIMIT)
  assert.deepEqual(keys(h.past[0]), ['x5'], 'the oldest steps are dropped')
  assert.equal(record(EMPTY_HISTORY, draft(['a']), 1).past.length, 1)
})

test('sameDraft compares order, sizes and the hidden set', () => {
  const a = draft(['a', 'b'], ['h', 'i'])
  assert.equal(sameDraft(a, draft(['a', 'b'], ['i', 'h'])), true, 'hidden order does not matter')
  assert.equal(sameDraft(a, draft(['b', 'a'], ['h', 'i'])), false)
  assert.equal(sameDraft(a, { ...a, items: resize(a.items, appKey('a'), 'm') }), false)
  assert.equal(sameDraft(a, draft(['a', 'b'], ['h'])), false)
  assert.equal(sameDraft(a, draft(['a', 'b'], ['h', 'j'])), false)
})

test('saveRequest: base version, drops apps that no longer exist, cleans hidden', () => {
  const d: LayoutDraft = {
    items: [app('a', 'm'), spacer('spacer:1', 's'), app('gone'), app('b')],
    hidden: ['h', 'h', 'b', 'gone2'],
  }
  const req = saveRequest(d, 7, new Set(['a', 'b', 'h']))
  assert.equal(req.base_version, 7)
  assert.deepEqual(
    req.items.map((i) => [i.key, i.size]),
    [
      ['app:a', 'm'],
      ['spacer:1', 's'],
      ['app:b', 'icon'],
    ],
  )
  assert.deepEqual(req.hidden, ['h'], 'deduplicated; not on the board; known apps only')
  assert.notEqual(req.items[0], d.items[0], 'items are copies')
})

test('insertionIndexAfter', () => {
  const items = draft(['a', 'b', 'c']).items
  assert.equal(insertionIndexAfter(items, appKey('a')), 1)
  assert.equal(insertionIndexAfter(items, appKey('c')), 3)
  assert.equal(insertionIndexAfter(items, appKey('zz')), 3)
  assert.equal(insertionIndexAfter(items, null), 3)
  assert.equal(insertionIndexAfter([], undefined), 0)
})

// ---- where a block added after the selected one is shown ----

const BANDS: Grid = { cols: 12, band_rows: 6 }
const COLUMNS: Grid = { cols: 4, band_rows: 0 }
/** A block with a stored position, as a drag leaves every block. */
const at = (id: string, x: number, y: number, size: Size = 'icon'): LayoutItem => ({ ...app(id, size), x, y })
const cell = (p: { x: number; y: number }): [number, number] => [p.x, p.y]
/** `before` with a block inserted right after `after`. */
const added = (before: LayoutItem[], after: string, it: LayoutItem): LayoutItem[] => {
  const i = before.findIndex((x) => x.key === after)
  return [...before.slice(0, i + 1), it, ...before.slice(i + 1)]
}
/** `items` with the block `key` stored at (x, y), as addFromLibrary stores a spot. */
const placed = (items: LayoutItem[], key: string, x: number, y: number): LayoutItem[] =>
  items.map((it) => (it.key === key ? { ...it, x, y } : it))

test('spotAfter: on a board with stored positions the new block goes right after the selected one', () => {
  // Six blocks dragged into place, three flowing behind them (the 162 board of 2026-12-01).
  const before = [
    at('system', 0, 0, 'l'),
    at('containers', 4, 0, 'm'),
    at('gd', 3, 4, 'm'),
    at('immich', 0, 4),
    at('alist', 4, 2),
    at('plex', 5, 2),
    app('x'),
    app('y'),
    app('z'),
  ]
  const next = added(before, appKey('plex'), app('new'))
  // The order alone drops it into the first hole of the board, above Plex.
  assert.deepEqual(cell(pack(next, BANDS, false)[6]), [8, 0])
  assert.deepEqual(spotAfter(before, appKey('plex'), next, appKey('new'), BANDS, false), { x: 6, y: 2 })

  // Several adds line up: the block added after the new one follows it.
  const first = placed(next, appKey('new'), 6, 2)
  const next2 = added(first, appKey('new'), app('new2'))
  assert.deepEqual(spotAfter(first, appKey('new'), next2, appKey('new2'), BANDS, false), { x: 7, y: 2 })

  // A bigger block takes the first spot after it that holds it: beside a 4 × 2 Plex.
  const wide = before.map((it) => (it.key === appKey('plex') ? at('plex', 5, 2, 'm') : it))
  assert.deepEqual(spotAfter(wide, appKey('plex'), added(wide, appKey('plex'), spacer('spacer:1', 's')), 'spacer:1', BANDS, false), {
    x: 9,
    y: 2,
  })

  // A hole before the selected block is not "after" it.
  const holed = [at('a', 4, 0), at('b', 9, 0), app('c')]
  const into = added(holed, appKey('b'), app('new'))
  assert.deepEqual(cell(pack(into, BANDS, false)[2]), [0, 0], 'the flow fills the hole first')
  assert.deepEqual(spotAfter(holed, appKey('b'), into, appKey('new'), BANDS, false), { x: 10, y: 0 })
})

test('spotAfter: a board that flows needs no position, and neither does an add without a selected block', () => {
  const flow = [app('a'), app('b'), app('c')]
  const into = added(flow, appKey('b'), app('new'))
  assert.equal(spotAfter(flow, appKey('b'), into, appKey('new'), BANDS, false), null, 'the flow shows it right behind b')
  assert.deepEqual(pack(into, BANDS, false).map(cell), [
    [0, 0],
    [1, 0],
    [2, 0],
    [3, 0],
  ])
  assert.equal(spotAfter(flow, null, into, appKey('new'), BANDS, false), null)
  assert.equal(spotAfter(flow, appKey('zz'), into, appKey('new'), BANDS, false), null)
  assert.equal(spotAfter(flow, appKey('b'), flow, appKey('new'), BANDS, false), null, 'the block is not in the new list')

  // One stored block among flowing ones: the new block is shown behind it, the rest flows on.
  const mixed = [at('a', 2, 2), app('b'), app('c')]
  const behind = added(mixed, appKey('a'), app('new'))
  assert.deepEqual(spotAfter(mixed, appKey('a'), behind, appKey('new'), BANDS, false), { x: 3, y: 2 })
  assert.deepEqual(pack(placed(behind, appKey('new'), 3, 2), BANDS, false).map(cell), [
    [2, 2],
    [3, 2],
    [0, 0],
    [1, 0],
  ])

  // A hole too small for the selected block but big enough for the new one is skipped as well.
  const holed = [at('a', 1, 0), app('anchor', 'm')]
  const beside = added(holed, appKey('anchor'), app('new'))
  assert.deepEqual(cell(pack(beside, BANDS, false)[2]), [0, 0], 'the flow fills the hole first')
  assert.deepEqual(spotAfter(holed, appKey('anchor'), beside, appKey('new'), BANDS, false), { x: 6, y: 0 })
})

test('firstFreeAfter: reads on from the cell given, down the vertical flow and sideways through the bands', () => {
  const vertical = pack(
    [at('a', 0, 0), at('b', 1, 0), at('c', 2, 0), at('d', 3, 0), at('e', 0, 1), at('f', 1, 1), at('g', 2, 1), at('h', 3, 1)],
    COLUMNS,
    false,
  )
  assert.deepEqual(firstFreeAfter(vertical, COLUMNS, 3, 1, 1, 1), { x: 0, y: 2 }, 'a full board grows a row')
  assert.deepEqual(firstFreeAfter(vertical, COLUMNS, 2, 0, 2, 2), { x: 0, y: 2 }, 'nothing after the cell holds 2 × 2')
  assert.deepEqual(firstFreeAfter(vertical, COLUMNS, -5, -5, 1, 1), { x: 0, y: 2 }, 'negative cells count as the origin')
  assert.deepEqual(firstFreeAfter([], COLUMNS, 0, 0, 1, 1), { x: 0, y: 0 }, 'nothing placed: the first cell')

  const corner = pack([at('p', 10, 5), at('q', 11, 5)], BANDS, false)
  assert.deepEqual(firstFreeAfter(corner, BANDS, 11, 4, 1, 1), { x: 11, y: 4 }, 'the next free cell of the row')
  assert.deepEqual(firstFreeAfter(corner, BANDS, 11, 4, 2, 2), { x: 12, y: 0 }, 'the next band when this one has no room left')
  assert.deepEqual(firstFreeAfter(corner, BANDS, 11, 5, 1, 1), { x: 12, y: 0 }, 'below the last row is the next band')
  assert.deepEqual(firstFreeAfter(corner, BANDS, 0, 0, 1, 1), { x: 0, y: 0 }, 'from the origin it is pack\'s own scan')

  // The strip at the band's right edge: from there a block may reach into the next band.
  const block = [{ key: 'k', x: 8, y: 3, w: 3, h: 3 }]
  assert.deepEqual(firstFreeAfter(block, BANDS, 8, 3, 1, 1), { x: 11, y: 3 })
  assert.deepEqual(firstFreeAfter(block, BANDS, 8, 3, 2, 2), { x: 0, y: 4 }, 'the row below reads before the edge of this one')
  assert.deepEqual(firstFreeAfter(block, BANDS, 8, 4, 2, 2), { x: 11, y: 4 }, 'straddling into the next band')
  assert.deepEqual(firstFreeAfter(block, BANDS, 8, 5, 2, 2), { x: 12, y: 0 }, 'rows above the cell given are left out')
  assert.deepEqual(firstFreeAfter([], BANDS, 11, 5, 2, 2), { x: 12, y: 0 })

  // A block wide enough (w >= 3) that its right-edge strip starts before x0 must not read before x0 on the starting row.
  assert.deepEqual(firstFreeAfter([], BANDS, 11, 4, 4, 2), { x: 11, y: 4 }, 'starts at x0=11, not edgeStart=9')
  const blockedAt11 = [{ key: 'b', x: 11, y: 4, w: 1, h: 2 }]
  assert.deepEqual(firstFreeAfter(blockedAt11, BANDS, 11, 4, 4, 2), { x: 12, y: 0 }, 'does not fall back to x=9 or x=10 on row 4')
})

test('insertIntoBoard: horizontal occupied right pushes row, band right-edge wraps inside band, no selection appends after visual end', () => {
  // Occupied right: [A][B][C] with A selected -> [A][new][B][C].
  const row = [at('a', 0, 0, 'm'), at('b', 4, 0, 'm'), at('c', 8, 0, 'm')]
  const ins = insertIntoBoard(row, appKey('a'), app('n'), BANDS, false)
  assert.deepEqual(
    ins.map((it) => [it.key.replace('app:', ''), it.x, it.y]),
    [
      ['a', 0, 0],
      ['n', 4, 0],
      ['b', 5, 0],
      ['c', 9, 0],
    ],
  )

  // Band right edge (11, 0) wraps to (8, 1) when nothing extends into band 1.
  const edge = [
    at('sys', 0, 0, 'l'),
    at('con', 4, 0, 'm'),
    at('i1', 8, 0),
    at('i2', 9, 0),
    at('i3', 10, 0),
    at('i4', 11, 0),
  ]
  const wrapped = insertIntoBoard(edge, appKey('i4'), app('i5'), BANDS, false)
  const i5 = wrapped.find((it) => it.key === appKey('i5'))!
  assert.deepEqual([i5.x, i5.y], [8, 1])

  // Bottom row 1x1 + 2x2 spacer clamps y upward to 4.
  const bottom = [at('a', 0, 5)]
  const sp = insertIntoBoard(bottom, appKey('a'), spacer('spacer:1', 's'), BANDS, false)
  const spItem = sp.find((it) => it.key === 'spacer:1')!
  assert.deepEqual([spItem.x, spItem.y], [1, 4])

  // No selection on a board with blank top rows appends after visual end instead of (0, 0).
  const blankTop = [at('a', 0, 2), at('b', 1, 2)]
  const tail = insertIntoBoard(blankTop, null, app('c'), BANDS, false)
  const cItem = tail.find((it) => it.key === appKey('c'))!
  assert.deepEqual([cItem.x, cItem.y], [2, 2])

  // Vertical flow normalizes legacy pinned coordinates and inserts right after anchor.
  const legacyV = [at('b', 1, 1), at('a', 0, 0)]
  const vNext = insertIntoBoard(legacyV, appKey('a'), app('n'), COLUMNS, true)
  assert.deepEqual(
    vNext.map((it) => it.key.replace('app:', '')),
    ['a', 'n', 'b'],
  )
  assert.ok(vNext.every((it) => it.x === undefined && it.y === undefined))
})

test('reinsert puts a removed block back with its size', () => {
  const start: LayoutDraft = { items: [app('a'), app('b', 'l'), app('c')], hidden: [] }
  const removed = removeFromDraft(start, appKey('b'))
  assert.deepEqual(removed.hidden, ['b'])
  const back = reinsert(removed, app('b', 'l'), 1)
  assert.ok(sameDraft(back, start))
  assert.equal(reinsert(back, app('b', 'l'), 0), back, 'already there: unchanged')
  assert.deepEqual(keys(reinsert(removed, app('b'), 99)), ['a', 'c', 'b'], 'index clamped')
  const sp = reinsert({ items: [app('a')], hidden: ['x'] }, spacer('spacer:9'), 0)
  assert.deepEqual(sp.hidden, ['x'], 'a spacer leaves hidden alone')
})

test('shiftIndex: one place earlier / later, null at the ends', () => {
  const items = draft(['a', 'b', 'c']).items
  const cases: [string, number, number | null][] = [
    ['b', -1, 0],
    ['b', 1, 2],
    ['a', -1, null],
    ['c', 1, null],
    ['c', -1, 1],
    ['zz', 1, null],
  ]
  for (const [id, delta, want] of cases) assert.equal(shiftIndex(items, appKey(id), delta), want, `${id} ${delta}`)
})

test('conflictActor', () => {
  assert.equal(conflictActor('agent:openclaw'), 'openclaw')
  assert.equal(conflictActor('cli'), '命令行')
  assert.equal(conflictActor('user'), '另一个窗口')
  assert.equal(conflictActor(null), '其他人')
})

// ---- runtime, against the real store and a fake fetch ----
// Hooks are scoped to this describe: all test files are bundled into one, and
// root-level hooks would run around every other file's tests too.
describe('edit session runtime', () => {

  const layout = (version: number, ids: string[] = ['a', 'b', 'c']): Layout => ({
    id: 'desktop-horizontal',
    device: 'desktop',
    flow: 'horizontal',
    version,
    grid: { cols: 12, band_rows: 6 },
    items: ids.map((id) => app(id)),
    hidden: [],
    placements: [],
  })

  const vlayout = (version: number, ids: string[] = ['a', 'b']): Layout => ({
    id: 'desktop-vertical',
    device: 'desktop',
    flow: 'vertical',
    version,
    grid: { cols: 12, band_rows: 0 },
    items: ids.map((id) => app(id)),
    hidden: [],
    placements: [],
  })

  interface Call {
    method: string
    url: string
    body: unknown
  }
  let calls: Call[] = []
  let routes: (c: Call) => { status: number; body: unknown }
  let stop: () => void = () => {}
  const realFetch = globalThis.fetch

  beforeEach(() => {
    resetState()
    calls = []
    routes = () => ({ status: 404, body: { code: 'not_found', message: 'no route' } })
    globalThis.fetch = (async (url: string, init?: RequestInit) => {
      const c: Call = { method: init?.method ?? 'GET', url, body: init?.body ? JSON.parse(String(init.body)) : undefined }
      calls.push(c)
      const r = routes(c)
      return new Response(JSON.stringify(r.body), { status: r.status })
    }) as typeof fetch
    stop = installSession()
    setState({
      boot: 'ready',
      layout: layout(3),
      apps: ['a', 'b', 'c'].map((id) => ({
        id,
        name: id.toUpperCase(),
        icon: { type: 'glyph', glyph: { char: id, light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
        kind: 'service' as const,
        source: 'cli' as const,
        widgets: [],
      })),
    })
  })

  afterEach(() => {
    stop()
    resetState()
    globalThis.fetch = realFetch
  })

  const tick = () => new Promise((r) => setTimeout(r, 0))
  const saves = () => calls.filter((c) => c.method === 'PUT')

  test('session: draft changes become undo steps; undo / redo restore them', () => {
    assert.ok(enterEdit())
    assert.equal(getSession().canUndo, false)
    updateDraft((d) => ({ ...d, items: resize(d.items, appKey('a'), 'm') }))
    updateDraft((d) => removeFromDraft(d, appKey('b')))
    assert.equal(getSession().canUndo, true)
    assert.ok(isDirty())

    undo()
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'b', 'c'])
    assert.equal(getSession().canRedo, true)
    undo()
    assert.equal(getState().edit!.draft.items[0].size, 'icon')
    assert.equal(getSession().canUndo, false)
    assert.equal(isDirty(), false)
    redo()
    redo()
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'c'])
    assert.equal(getSession().canRedo, false)
  })

  test('session: a suspended stretch (a drag) is one explicit step', () => {
    enterEdit()
    const before = getState().edit!.draft
    const resume = suspendHistory()
    updateDraft((d) => ({ ...d, items: [d.items[1], d.items[0], d.items[2]] }))
    updateDraft((d) => ({ ...d, items: [d.items[1], d.items[2], d.items[0]] }))
    resume()
    assert.equal(getSession().canUndo, false, 'nothing recorded while suspended')
    recordStep(before)
    assert.equal(getSession().canUndo, true)
    undo()
    assert.equal(getState().edit!.draft, before)
    recordStep(getState().edit!.draft)
    assert.equal(getSession().canUndo, false, 'an unchanged draft records nothing')
  })

  test('session: leaving edit mode resets the history', () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    confirmDiscard()
    assert.equal(getState().edit, null)
    enterEdit()
    assert.equal(getSession().canUndo, false)
    assert.equal(getSession().canRedo, false)
  })

  test('removeBlock: soft delete with an undo toast that restores place and size', () => {
    enterEdit()
    updateDraft((d) => ({ ...d, items: resize(d.items, appKey('b'), 'l') }))
    removeBlock(appKey('b'))
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'c'])
    assert.deepEqual(getState().edit!.draft.hidden, ['b'])
    const toast = getState().ui.toast
    assert.ok(toast)
    assert.equal(toast.message, '已移除「B」')
    assert.equal(toast.timeout, 10000)
    toast.onAction?.()
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'b', 'c'])
    assert.equal(getState().edit!.draft.items[1].size, 'l')
    assert.deepEqual(getState().edit!.draft.hidden, [])
  })

  test('commit: an unchanged draft leaves without a request', async () => {
    enterEdit()
    await commitEdit()
    assert.equal(getState().edit, null)
    assert.equal(calls.length, 0)
  })

  test('commit: PUT with base_version, then the saved layout is shown', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    routes = (c) =>
      c.method === 'PUT'
        ? { status: 200, body: { status: 'applied', change_id: 'c1', result: { ...layout(4, ['b', 'c']), hidden: ['a'] } } }
        : { status: 404, body: { code: 'x', message: 'x' } }
    await commitEdit()
    const put = saves()
    assert.equal(put.length, 1)
    assert.equal(put[0].url, '/api/layouts/desktop-horizontal')
    assert.deepEqual(put[0].body, { base_version: 3, items: [app('b'), app('c')], hidden: ['a'] })
    assert.equal(getState().edit, null)
    assert.equal(getState().layout?.version, 4)
  })

  test('commit: 409 asks; 以我的为准 resubmits the same draft on the newest version', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    const version = 5
    routes = (c) => {
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-horizontal') return { status: 200, body: layout(version) }
      if (c.method === 'PUT') {
        const base = (c.body as { base_version: number }).base_version
        if (base !== version) return { status: 409, body: { code: 'layout_conflict', message: 'conflict', fix_hint: 'GET again' } }
        return { status: 200, body: { status: 'applied', result: layout(version + 1, ['a', 'b']) } }
      }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    // The agent's write arrives over SSE while editing.
    handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 5, actor: 'agent:openclaw' } })
    await tick()
    assert.equal(getState().edit?.stale, true)
    assert.equal(getSession().staleActor, 'agent:openclaw')

    await commitEdit()
    assert.deepEqual(getSession().dialog, { kind: 'conflict', actor: 'openclaw' })
    assert.ok(getState().edit, 'still editing')

    await keepMine()
    const put = saves()
    assert.equal(put.length, 2)
    assert.equal((put[1].body as { base_version: number }).base_version, 5)
    assert.deepEqual((put[1].body as LayoutDraft).items, [app('a'), app('b')])
    assert.equal(getState().edit, null)
    assert.equal(getState().layout?.version, 6)
  })

  test('commit: 409 without an event names the last layout writer', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    routes = (c) => {
      if (c.method === 'PUT') return { status: 409, body: { code: 'layout_conflict', message: 'conflict' } }
      if (c.url.startsWith('/api/changes')) return { status: 200, body: [{ id: 'x', actor: 'cli', kind: 'layout', target: 'layout:desktop-horizontal', summary: '', created_at: 0 }] }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    await commitEdit()
    assert.ok(calls.some((c) => c.url.includes('target=layout%3Adesktop-horizontal')))
    assert.deepEqual(getSession().dialog, { kind: 'conflict', actor: '命令行' })
    closeDialog()
    assert.equal(getSession().dialog, null)
    assert.ok(getState().edit)
  })

  test('commit: another error keeps editing and shows a toast', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    routes = () => ({ status: 400, body: { code: 'invalid_layout', message: '坏布局', fix_hint: '修一下' } })
    await commitEdit()
    assert.ok(getState().edit)
    assert.equal(getSession().saving, false)
    assert.equal(getState().ui.toast?.message, '保存失败：坏布局（修一下）')
  })

  test('flow switch while editing: a dirty draft is saved to its layout, then the session moves to the wanted one', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    assert.equal(getSession().canUndo, true)
    routes = (c) => {
      if (c.method === 'PUT' && c.url === '/api/layouts/desktop-horizontal')
        return { status: 200, body: { status: 'applied', change_id: 'c1', result: { ...layout(4, ['b', 'c']), hidden: ['a'] } } }
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-vertical') return { status: 200, body: vlayout(7) }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    await switchLayoutWhileEditing(() => 'desktop-vertical')
    const put = saves()
    assert.equal(put.length, 1, 'the draft is committed once, to the layout it belongs to')
    assert.equal((put[0].body as { base_version: number }).base_version, 3)
    assert.equal(getState().layout?.id, 'desktop-vertical')
    const edit = getState().edit
    assert.ok(edit, 'edit mode continues')
    assert.deepEqual(keys(edit.draft), ['a', 'b'], 'the draft restarts from the wanted layout')
    assert.equal(edit.baseVersion, 7)
    assert.equal(edit.stale, false)
    assert.equal(isDirty(), false)
    assert.equal(getSession().canUndo, false, 'the history of the old layout is dropped')
  })

  test('flow switch while editing: a clean draft switches without saving', async () => {
    enterEdit()
    routes = (c) =>
      c.method === 'GET' && c.url === '/api/layouts/desktop-vertical'
        ? { status: 200, body: vlayout(2) }
        : { status: 404, body: { code: 'x', message: 'x' } }
    await switchLayoutWhileEditing(() => 'desktop-vertical')
    assert.equal(saves().length, 0)
    assert.equal(getState().layout?.id, 'desktop-vertical')
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'b'])
    assert.equal(getState().edit!.baseVersion, 2)
  })

  test('flow switch while editing: a conflict stops the switch and asks', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    routes = (c) =>
      c.method === 'PUT'
        ? { status: 409, body: { code: 'layout_conflict', message: 'conflict' } }
        : { status: 404, body: { code: 'x', message: 'x' } }
    await switchLayoutWhileEditing(() => 'desktop-vertical')
    assert.deepEqual(getSession().dialog, { kind: 'conflict', actor: '其他人' })
    assert.equal(getState().layout?.id, 'desktop-horizontal', 'the board stays')
    assert.ok(getState().edit)
    assert.equal(getState().edit!.draft.items.length, 2)
  })

  test('flow switch while editing: flipping back during the save keeps everything consistent', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    let wanted: LayoutId = 'desktop-vertical'
    routes = (c) => {
      if (c.method === 'PUT' && c.url === '/api/layouts/desktop-horizontal') {
        wanted = 'desktop-horizontal' // the user flips back while the save is out
        return { status: 200, body: { status: 'applied', change_id: 'c1', result: { ...layout(4, ['b', 'c']), hidden: ['a'] } } }
      }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    await switchLayoutWhileEditing(() => wanted)
    assert.equal(getState().layout?.id, 'desktop-horizontal')
    assert.equal(getState().layout?.version, 4)
    const edit = getState().edit
    assert.ok(edit)
    assert.equal(edit.baseVersion, 4, 'the session continues from the saved state')
    assert.equal(isDirty(), false)
    assert.equal(calls.filter((c) => c.method === 'GET').length, 0, 'the other layout is never loaded')
  })

  test('requestExit: leaves when clean, asks when dirty', () => {
    enterEdit()
    requestExit()
    assert.equal(getState().edit, null)
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    requestExit()
    assert.deepEqual(getSession().dialog, { kind: 'discard' })
    assert.ok(getState().edit)
    confirmDiscard()
    assert.equal(getState().edit, null)
    assert.equal(getSession().dialog, null)
  })

  test('rebaseEdit: updates draft, baseVersion (including version 0), clears history and stale, and increments generation', () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    updateDraft((d) => removeFromDraft(d, appKey('b')))
    undo()
    handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 4, actor: 'cli' } })
    assert.equal(getSession().canUndo, true)
    assert.equal(getSession().canRedo, true)
    assert.equal(getSession().staleActor, 'cli')
    assert.equal(getState().edit?.stale, true)
    assert.equal(isDirty(), true)
    const genBefore = editGeneration()

    const restored = { ...layout(0, ['c', 'a']), hidden: ['b'] }
    rebaseEdit(restored)

    const edit = getState().edit
    assert.ok(edit, 'edit mode stays open')
    assert.deepEqual(keys(edit.draft), ['c', 'a'])
    assert.deepEqual(edit.draft.hidden, ['b'])
    assert.equal(edit.baseVersion, 0)
    assert.equal(edit.stale, false)
    assert.equal(isDirty(), false)
    assert.equal(getSession().canUndo, false)
    assert.equal(getSession().canRedo, false)
    assert.equal(getSession().staleActor, null)
    assert.equal(editGeneration(), genBefore + 1)
  })

  test('rebaseEdit: no-op when not editing', () => {
    assert.equal(getState().edit, null)
    const genBefore = editGeneration()
    rebaseEdit(layout(5, ['a']))
    assert.equal(getState().edit, null)
    assert.equal(editGeneration(), genBefore)
  })

  test('restoreSnapshotAndRefresh: while editing, rebases draft immediately without leaving edit mode', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 4, actor: 'cli' } })
    assert.equal(isDirty(), true)
    assert.equal(getSession().canUndo, true)

    const restoredLayout = { ...layout(2, ['c', 'b']), hidden: ['a'] }
    routes = (c) => {
      if (c.method === 'POST' && c.url === '/api/snapshots/snp_1/restore')
        return {
          status: 200,
          body: {
            status: 'applied',
            change_id: 'ch_1',
            result: { snapshot: { id: 'snp_1' }, pre_restore: { id: 'snp_pre' }, changes: [{ id: 'ch_1' }] },
          },
        }
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-horizontal') return { status: 200, body: restoredLayout }
      if (c.method === 'GET' && c.url.startsWith('/api/changes')) return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/theme') return { status: 200, body: { version: 1, preset: 'default', palette: 'warm', params: { flow: 'horizontal', gap: 12, band_rows: 0 } } }
      if (c.method === 'GET' && c.url === '/api/apps') return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/settings') return { status: 200, body: { display_name: '' } }
      if (c.method === 'GET' && c.url === '/api/system/info') return { status: 200, body: { version: '1', display_name: 'Hearth' } }
      if (c.method === 'GET' && c.url === '/api/snapshots') return { status: 200, body: [] }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }

    await restoreSnapshotAndRefresh('snp_1')

    assert.deepEqual(keys({ items: getState().layout!.items, hidden: getState().layout!.hidden }), ['c', 'b'])
    const edit = getState().edit
    assert.ok(edit, 'edit mode remains open')
    assert.deepEqual(keys(edit.draft), ['c', 'b'])
    assert.deepEqual(edit.draft.hidden, ['a'])
    assert.equal(edit.baseVersion, 2)
    assert.equal(edit.stale, false)
    assert.equal(isDirty(), false)
    assert.equal(getSession().canUndo, false)
    assert.equal(getSession().staleActor, null)
  })

  test('restoreSnapshotAndRefresh: when not editing, refreshes layout and stays out of edit mode', async () => {
    const restoredLayout = layout(1, ['b', 'a'])
    routes = (c) => {
      if (c.method === 'POST' && c.url === '/api/snapshots/snp_1/restore')
        return {
          status: 200,
          body: {
            status: 'applied',
            change_id: 'ch_1',
            result: { snapshot: { id: 'snp_1' }, pre_restore: { id: 'snp_pre' }, changes: [{ id: 'ch_1' }] },
          },
        }
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-horizontal') return { status: 200, body: restoredLayout }
      if (c.method === 'GET' && c.url.startsWith('/api/changes')) return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/theme') return { status: 200, body: { version: 1, preset: 'default', palette: 'warm', params: { flow: 'horizontal', gap: 12, band_rows: 0 } } }
      if (c.method === 'GET' && c.url === '/api/apps') return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/settings') return { status: 200, body: { display_name: '' } }
      if (c.method === 'GET' && c.url === '/api/system/info') return { status: 200, body: { version: '1', display_name: 'Hearth' } }
      if (c.method === 'GET' && c.url === '/api/snapshots') return { status: 200, body: [] }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }

    await restoreSnapshotAndRefresh('snp_1')
    assert.equal(getState().edit, null)
    assert.deepEqual(keys({ items: getState().layout!.items, hidden: getState().layout!.hidden }), ['b', 'a'])
  })

  test('removeBlock / resizeBlock / compactBoard: auto-compact with full undo and no-op toast when already compact', () => {
    setState({
      layout: {
        ...layout(3),
        items: [at('a', 0, 0, 'm'), at('b', 4, 0, 'm'), at('c', 0, 4)],
      },
    })
    enterEdit()

    // Removing a pulls b left to x=0 while keeping c on row 4; undo toast restores original coordinates.
    removeBlock(appKey('a'))
    assert.deepEqual(
      getState().edit!.draft.items.map((it) => [it.key.replace('app:', ''), it.x, it.y]),
      [
        ['b', 0, 0],
        ['c', 0, 4],
      ],
    )
    getState().ui.toast?.onAction?.()
    assert.deepEqual(
      getState().edit!.draft.items.map((it) => [it.key.replace('app:', ''), it.x, it.y]),
      [
        ['a', 0, 0],
        ['b', 4, 0],
        ['c', 0, 4],
      ],
    )

    // Shrinking a pulls b left; undo restores both size and coordinates.
    resizeBlock(appKey('a'), 'icon')
    assert.deepEqual(
      getState().edit!.draft.items.map((it) => [it.key.replace('app:', ''), it.size, it.x, it.y]),
      [
        ['a', 'icon', 0, 0],
        ['b', 'm', 1, 0],
        ['c', 'icon', 0, 4],
      ],
    )

    // compactBoard closes blank rows with explicit (x, y) and offers 深度拼紧 when tighter packing exists;
    // once tight-packed, calling compactBoard again toasts without pushing undo.
    compactBoard()
    assert.deepEqual(
      getState().edit!.draft.items.map((it) => [it.key.replace('app:', ''), it.x, it.y]),
      [
        ['a', 0, 0],
        ['b', 1, 0],
        ['c', 0, 1],
      ],
    )
    assert.equal(getState().ui.toast?.actionLabel, '深度拼紧')
    getState().ui.toast?.onAction?.()
    assert.equal(getState().ui.toast?.message, '已深度拼紧布局')
    const canUndoBeforeNoop = getSession().canUndo
    const draftAfterCompact = getState().edit!.draft
    compactBoard()
    assert.equal(getState().ui.toast?.message, '布局已经很紧凑了')
    assert.equal(getState().edit!.draft, draftAfterCompact)
    assert.equal(getSession().canUndo, canUndoBeforeNoop)
    undo()
    undo()
    assert.equal(getState().edit!.draft.items[2].y, 4)
  })

  test('compactBoard offers 深度拼紧 toast action when tight mode improves compactness', () => {
    setState({
      layout: {
        ...layout(1),
        items: [at('xl', 0, 0, 'xl'), at('l1', 6, 0, 'l'), at('m1', 10, 0, 'm'), at('s1', 14, 0, 's')],
      },
    })
    enterEdit()

    compactBoard()
    const toast = getState().ui.toast
    assert.equal(toast?.message, '已无空隙可收')
    assert.equal(toast?.actionLabel, '深度拼紧')
    toast?.onAction?.()
    assert.equal(getState().ui.toast?.message, '已深度拼紧布局')
    assert.equal(getSession().canUndo, true)
    undo()
    assert.equal(getState().edit!.draft.items[2].x, 10)
  })
})
