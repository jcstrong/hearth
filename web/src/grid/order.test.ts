import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Grid, LayoutDraft, LayoutItem, Size } from '../lib/types'
import {
  addInstanceToDraft,
  addSpacer,
  appKey,
  arrange,
  compactFill,
  compactLeft,
  copyForDevice,
  insertIndexAt,
  insertRightHorizontal,
  instanceKey,
  layoutCompactScore,
  move,
  newSpacerKey,
  normalizeVerticalFlow,
  nudge,
  placeCompactHorizontal,
  placeFree,
  remove,
  removeCompact,
  removeFromDraft,
  replaceSpacerWithApp,
  resize,
  resizeSafe,
  restore,
  restoreToDraft,
} from './order'

const app = (id: string, size: Size = 'icon'): LayoutItem => ({ key: appKey(id), kind: 'app', app_id: id, size })
const spacer = (key: string, size: Size = 'icon'): LayoutItem => ({ key, kind: 'spacer', size })
const keys = (items: LayoutItem[]): string[] => items.map((i) => i.key)

test('appKey and newSpacerKey', () => {
  assert.equal(appKey('immich'), 'app:immich')
  const k = newSpacerKey()
  assert.match(k, /^spacer:[0-9a-f]{8}$/)
  assert.notEqual(k, newSpacerKey())
})

test('move: index is into the list without the moved block', () => {
  const items = [app('a'), app('b'), app('c'), app('d')]
  const table: { name: string; key: string; to: number; want: string[] }[] = [
    { name: 'to front', key: 'app:c', to: 0, want: ['app:c', 'app:a', 'app:b', 'app:d'] },
    { name: 'to middle', key: 'app:a', to: 2, want: ['app:b', 'app:c', 'app:a', 'app:d'] },
    { name: 'to end', key: 'app:a', to: 3, want: ['app:b', 'app:c', 'app:d', 'app:a'] },
    { name: 'clamped high', key: 'app:a', to: 99, want: ['app:b', 'app:c', 'app:d', 'app:a'] },
    { name: 'clamped low', key: 'app:d', to: -5, want: ['app:d', 'app:a', 'app:b', 'app:c'] },
    { name: 'unknown key', key: 'app:zzz', to: 1, want: ['app:a', 'app:b', 'app:c', 'app:d'] },
  ]
  for (const t of table) assert.deepEqual(keys(move(items, t.key, t.to)), t.want, t.name)
  assert.deepEqual(keys(items), ['app:a', 'app:b', 'app:c', 'app:d'], 'input untouched')
})

test('resize', () => {
  const items = [app('a'), app('b')]
  const out = resize(items, 'app:b', 'm')
  assert.deepEqual(out.map((i) => i.size), ['icon', 'm'])
  assert.deepEqual(resize(items, 'app:nope', 'l').map((i) => i.size), ['icon', 'icon'])
  assert.equal(items[1].size, 'icon', 'input untouched')
})

test('remove', () => {
  const items = [app('a'), app('b')]
  assert.deepEqual(keys(remove(items, 'app:a')), ['app:b'])
  assert.deepEqual(keys(remove(items, 'app:x')), ['app:a', 'app:b'])
})

test('restore', () => {
  const items = [app('a'), app('b')]
  const table: { name: string; id: string; index: number; want: string[] }[] = [
    { name: 'at front', id: 'c', index: 0, want: ['app:c', 'app:a', 'app:b'] },
    { name: 'in middle', id: 'c', index: 1, want: ['app:a', 'app:c', 'app:b'] },
    { name: 'out of range appends', id: 'c', index: 50, want: ['app:a', 'app:b', 'app:c'] },
    { name: 'negative appends', id: 'c', index: -1, want: ['app:a', 'app:b', 'app:c'] },
    { name: 'already there', id: 'a', index: 1, want: ['app:a', 'app:b'] },
  ]
  for (const t of table) assert.deepEqual(keys(restore(items, t.id, t.index)), t.want, t.name)
  assert.equal(restore(items, 'c', 0)[0].size, 'icon')
})

test('addSpacer: only icon and s, no duplicate keys', () => {
  const items = [app('a')]
  assert.deepEqual(keys(addSpacer(items, 'spacer:1', 's', 0)), ['spacer:1', 'app:a'])
  assert.deepEqual(keys(addSpacer(items, 'spacer:1', 'icon', 5)), ['app:a', 'spacer:1'])
  assert.deepEqual(keys(addSpacer(items, 'spacer:1', 'm', 0)), ['app:a'])
  const withSpacer = addSpacer(items, 'spacer:1', 'icon', 1)
  assert.deepEqual(keys(addSpacer(withSpacer, 'spacer:1', 'icon', 0)), ['app:a', 'spacer:1'])
  assert.equal(withSpacer[1].kind, 'spacer')
})

test('arrange widgets_first keeps relative order', () => {
  const items = [app('a'), app('b', 'm'), app('c'), app('d', 's'), spacer('spacer:1', 's')]
  assert.deepEqual(keys(arrange(items, 'widgets_first')), ['app:b', 'app:d', 'spacer:1', 'app:a', 'app:c'])
})

test('arrange by_name: widgets, icons by name (A-Z folded, code point order), spacers last', () => {
  const items = [
    app('x'),
    spacer('spacer:1'),
    app('w', 'l'),
    app('y'),
    app('z'),
    app('q'),
    app('v', 'm'),
    spacer('spacer:2', 's'),
    app('u'),
  ]
  const names = { x: 'banana', y: 'Apple', z: 'apple2', q: '记账本', u: 'Zed', w: 'W', v: 'V' }
  assert.deepEqual(keys(arrange(items, 'by_name', names)), [
    'app:w',
    'app:v',
    'app:y',
    'app:z',
    'app:x',
    'app:u',
    'app:q', // CJK sorts after ASCII by code point
    'spacer:1',
    'spacer:2',
  ])
  // an app missing from names sorts by its id
  assert.deepEqual(keys(arrange([app('b'), app('a')], 'by_name', {})), ['app:a', 'app:b'])
})

test('copyForDevice', () => {
  const items = [app('a', 'xl'), app('b', 'l'), app('c')]
  assert.deepEqual(copyForDevice(items, true).map((i) => i.size), ['l', 'l', 'icon'])
  assert.deepEqual(copyForDevice(items, false).map((i) => i.size), ['xl', 'l', 'icon'])
})

test('insertIndexAt: drop on a block inserts before it; moving block is ignored', () => {
  const items = [app('a', 'm'), app('b'), app('c')]
  const grid = { cols: 12, band_rows: 0 }
  // without c: a(m) at x 0-3, b at x 4. Dropping on b -> index 1.
  assert.equal(insertIndexAt(items, grid, false, 'app:c', 4, 0), 1)
  // dropping where c currently is: c is out of the way, so the cell is free -> end
  assert.equal(insertIndexAt(items, grid, false, 'app:c', 5, 0), 2)
  assert.equal(insertIndexAt(items, grid, false, 'app:c', -3, -3), 0)
})

const inst = (id: string, suffix: string, size: Size = 'icon'): LayoutItem => ({ key: `app:${id}#${suffix}`, kind: 'app', app_id: id, size })

test('instanceKey', () => {
  const table: { name: string; items: LayoutItem[]; want: RegExp }[] = [
    { name: 'no block yet', items: [], want: /^app:x$/ },
    { name: 'another app only', items: [app('y')], want: /^app:x$/ },
    { name: 'only a suffixed block: the plain key is free', items: [inst('x', 'k3m9q2x7')], want: /^app:x$/ },
    { name: 'app:x taken', items: [app('x')], want: /^app:x#[a-z0-9]{8}$/ },
  ]
  for (const t of table) assert.match(instanceKey('x', t.items), t.want, t.name)
  const items = [app('x'), inst('x', 'k3m9q2x7')]
  const seen = new Set<string>()
  for (let i = 0; i < 50; i++) {
    const k = instanceKey('x', items)
    assert.ok(!items.some((it) => it.key === k), 'never an existing key')
    seen.add(k)
  }
  assert.ok(seen.size > 1, 'random suffix')
})

test('addInstanceToDraft', () => {
  const d: LayoutDraft = { items: [app('a'), app('b')], hidden: ['b', 'c'] }
  const table: { name: string; appId: string; index: number; size?: Size; at: number; hidden: string[]; size2: Size }[] = [
    { name: 'hidden app comes back, removed from hidden', appId: 'c', index: 1, at: 1, hidden: ['b'], size2: 'icon' },
    { name: 'index out of range appends', appId: 'c', index: 99, at: 2, hidden: ['b'], size2: 'icon' },
    { name: 'negative index appends', appId: 'c', index: -1, at: 2, hidden: ['b'], size2: 'icon' },
    { name: 'second block of a placed app, with size', appId: 'a', index: 0, size: 'm', at: 0, hidden: ['b', 'c'], size2: 'm' },
  ]
  for (const t of table) {
    const { draft, key } = addInstanceToDraft(d, t.appId, t.index, t.size)
    assert.equal(draft.items.length, 3, t.name)
    assert.equal(draft.items[t.at].key, key, t.name)
    assert.equal(draft.items[t.at].app_id, t.appId, t.name)
    assert.equal(draft.items[t.at].kind, 'app', t.name)
    assert.equal(draft.items[t.at].size, t.size2, t.name)
    assert.deepEqual(draft.hidden, t.hidden, t.name)
  }
  const again = addInstanceToDraft(d, 'a', 0)
  assert.match(again.key, /^app:a#[a-z0-9]{8}$/, 'app:a is taken')
  assert.deepEqual(keys(d.items), ['app:a', 'app:b'], 'input untouched')
  assert.deepEqual(d.hidden, ['b', 'c'], 'input untouched')
})

test('removeFromDraft with several blocks of one app', () => {
  const d: LayoutDraft = { items: [app('a'), inst('a', 'k3m9q2x7', 'm'), app('b')], hidden: [] }
  const one = removeFromDraft(d, 'app:a')
  assert.deepEqual(keys(one.items), ['app:a#k3m9q2x7', 'app:b'])
  assert.deepEqual(one.hidden, [], 'another block is left: not hidden')
  const two = removeFromDraft(one, 'app:a#k3m9q2x7')
  assert.deepEqual(keys(two.items), ['app:b'])
  assert.deepEqual(two.hidden, ['a'], 'last block gone: hidden')
  const already: LayoutDraft = { items: [app('a')], hidden: ['a'] }
  assert.deepEqual(removeFromDraft(already, 'app:a').hidden, ['a'], 'no duplicate in hidden')
})

test('replaceSpacerWithApp', () => {
  const d: LayoutDraft = { items: [app('a'), spacer('spacer:1', 's'), spacer('spacer:2')], hidden: ['n'] }
  const table: { name: string; spacer: string; appId: string; at: number; size: Size; key: RegExp; hidden: string[] }[] = [
    { name: 'in place, keeps 2×2', spacer: 'spacer:1', appId: 'n', at: 1, size: 's', key: /^app:n$/, hidden: [] },
    { name: 'in place, keeps 1×1', spacer: 'spacer:2', appId: 'z', at: 2, size: 'icon', key: /^app:z$/, hidden: ['n'] },
    { name: 'app already placed gets a suffixed key', spacer: 'spacer:2', appId: 'a', at: 2, size: 'icon', key: /^app:a#[a-z0-9]{8}$/, hidden: ['n'] },
  ]
  for (const t of table) {
    const r = replaceSpacerWithApp(d, t.spacer, t.appId)
    assert.ok(r, t.name)
    assert.equal(r.draft.items.length, 3, t.name)
    assert.match(r.key, t.key, t.name)
    assert.deepEqual(r.draft.items[t.at], { key: r.key, kind: 'app', app_id: t.appId, size: t.size }, t.name)
    assert.deepEqual(r.draft.hidden, t.hidden, t.name)
  }
  assert.equal(replaceSpacerWithApp(d, 'spacer:none', 'n'), null, 'unknown spacer')
  assert.equal(replaceSpacerWithApp(d, 'app:a', 'n'), null, 'not a spacer')
  assert.equal(d.items[1].kind, 'spacer', 'input untouched')
})

test('removeFromDraft: apps are hidden, spacers deleted, unknown keys ignored', () => {
  const d: LayoutDraft = { items: [app('a'), spacer('spacer:1'), app('b')], hidden: ['z'] }
  const a = removeFromDraft(d, 'app:a')
  assert.deepEqual(keys(a.items), ['spacer:1', 'app:b'])
  assert.deepEqual(a.hidden, ['z', 'a'])
  const s = removeFromDraft(d, 'spacer:1')
  assert.deepEqual(keys(s.items), ['app:a', 'app:b'])
  assert.deepEqual(s.hidden, ['z'])
  assert.equal(removeFromDraft(d, 'app:none'), d)
  assert.deepEqual(d.hidden, ['z'], 'input untouched')
})

test('restoreToDraft: hidden app comes back as an icon', () => {
  const d: LayoutDraft = { items: [app('a')], hidden: ['b', 'c'] }
  const r = restoreToDraft(d, 'b', 0)
  assert.deepEqual(keys(r.items), ['app:b', 'app:a'])
  assert.deepEqual(r.hidden, ['c'])
})

test('placeFree: horizontal drag pushes overlapped items right along their rows; arrange clears coordinates', () => {
  const grid: Grid = { cols: 12, band_rows: 6 }
  const items: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 0, y: 0 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'm', x: 4, y: 0 },
    { key: 'app:c', kind: 'app', app_id: 'c', size: 'm', x: 0, y: 2 },
  ]
  const next = placeFree(items, grid, 2, 2, 0, false)
  assert.equal(next[2].x, 2)
  assert.equal(next[2].y, 0)
  assert.equal(next[0].x, 6)
  assert.equal(next[0].y, 0)
  assert.equal(next[1].x, 10)
  assert.equal(next[1].y, 0)

  const arranged = arrange(next, 'widgets_first')
  assert.ok(arranged.every((it) => it.x === undefined && it.y === undefined))
})

test('replaceSpacerWithApp preserves pinned (x, y) coordinates', () => {
  const d: LayoutDraft = {
    items: [
      { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 0, y: 0 },
      { key: 'spacer:1', kind: 'spacer', size: 's', x: 4, y: 2 },
    ],
    hidden: ['n'],
  }
  const r = replaceSpacerWithApp(d, 'spacer:1', 'n')
  assert.ok(r)
  assert.deepEqual(r.draft.items[1], { key: 'app:n', kind: 'app', app_id: 'n', size: 's', x: 4, y: 2 })
})

test('placeCompactHorizontal: swap across midpoint, move to end/other row without leaving holes, snap half-overlap', () => {
  const grid: Grid = { cols: 12, band_rows: 6 }
  const row: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 0, y: 0 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'm', x: 4, y: 0 },
    { key: 'app:c', kind: 'app', app_id: 'c', size: 'm', x: 8, y: 0 },
  ]
  const coords = (list: LayoutItem[]) => list.map((it) => [it.key.replace('app:', ''), it.x, it.y])

  // Drag A past B's midpoint -> [B][A][C] seamlessly.
  assert.deepEqual(coords(placeCompactHorizontal(row, grid, 0, 2, 0, false)), [
    ['a', 4, 0],
    ['b', 0, 0],
    ['c', 8, 0],
  ])

  // Drag A to row 4 -> row 0 closes gap to [B][C], blank rows 2..3 preserved.
  assert.deepEqual(coords(placeCompactHorizontal(row, grid, 0, 0, 4, false)), [
    ['a', 0, 4],
    ['b', 0, 0],
    ['c', 4, 0],
  ])

  // Drag C onto A's right half (2, 0) -> snaps cleanly to [A][C][B] with zero gap.
  assert.deepEqual(coords(placeCompactHorizontal(row, grid, 2, 2, 0, false)), [
    ['a', 0, 0],
    ['b', 8, 0],
    ['c', 4, 0],
  ])
})

test('insertRightHorizontal: inserts directly right of anchor, pushes colliding right neighbors, clamps bottom row', () => {
  const grid: Grid = { cols: 12, band_rows: 6 }
  const row: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 0, y: 0 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'm', x: 4, y: 0 },
    { key: 'app:c', kind: 'app', app_id: 'c', size: 'm', x: 8, y: 0 },
  ]
  const first = insertRightHorizontal(row, grid, 0, app('n1'), false)
  assert.deepEqual(
    first.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 0],
      ['app:n1', 4, 0],
      ['app:b', 5, 0],
      ['app:c', 9, 0],
    ],
  )
  const second = insertRightHorizontal(first, grid, 1, app('n2'), false)
  assert.deepEqual(
    second.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 0],
      ['app:n1', 4, 0],
      ['app:n2', 5, 0],
      ['app:b', 6, 0],
      ['app:c', 10, 0],
    ],
  )

  // Bottom row 1x1 + 2x2 spacer clamps y up to 4.
  const bottom: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'icon', x: 0, y: 5 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'icon', x: 1, y: 5 },
  ]
  const sp = insertRightHorizontal(bottom, grid, 0, spacer('spacer:1', 's'), false)
  assert.deepEqual(
    sp.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 5],
      ['spacer:1', 1, 4],
      ['app:b', 3, 5],
    ],
  )
})

test('compactLeft, removeCompact, resizeSafe, normalizeVerticalFlow, compactFill, and nudge', () => {
  const hGrid: Grid = { cols: 12, band_rows: 6 }
  const vGrid: Grid = { cols: 4, band_rows: 0 }

  // compactLeft preserves rows and closes horizontal holes.
  const gapped: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 2, y: 0 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'm', x: 9, y: 0 },
    { key: 'app:c', kind: 'app', app_id: 'c', size: 'icon', x: 5, y: 4 },
  ]
  assert.deepEqual(
    compactLeft(gapped, hGrid, false).map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 0],
      ['app:b', 4, 0],
      ['app:c', 0, 4],
    ],
  )

  // removeCompact closes horizontal gap on row without moving other rows.
  const removed = removeCompact(compactLeft(gapped, hGrid, false), 'app:a', hGrid, false)
  assert.deepEqual(
    removed.map((it) => [it.key, it.x, it.y]),
    [
      ['app:b', 0, 0],
      ['app:c', 0, 4],
    ],
  )

  // resizeSafe: shrinking pulls right neighbor left; growing pushes right neighbor right and clamps bottom y.
  const pair: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 0, y: 0 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'm', x: 4, y: 0 },
  ]
  const shrunk = resizeSafe(pair, 'app:a', 'icon', hGrid, false)
  assert.deepEqual(
    shrunk.map((it) => [it.key, it.size, it.x, it.y]),
    [
      ['app:a', 'icon', 0, 0],
      ['app:b', 'm', 1, 0],
    ],
  )
  const grown = resizeSafe(shrunk, 'app:a', 'm', hGrid, false)
  assert.deepEqual(
    grown.map((it) => [it.key, it.size, it.x, it.y]),
    [
      ['app:a', 'm', 0, 0],
      ['app:b', 'm', 4, 0],
    ],
  )
  const bottomGrow = resizeSafe(
    [
      { key: 'app:a', kind: 'app', app_id: 'a', size: 'icon', x: 0, y: 5 },
      { key: 'app:b', kind: 'app', app_id: 'b', size: 'icon', x: 1, y: 4 },
    ],
    'app:a',
    's',
    hGrid,
    false,
  )
  assert.deepEqual(
    bottomGrow.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 4],
      ['app:b', 2, 4],
    ],
  )

  // normalizeVerticalFlow converts legacy pinned vertical layouts in visual (y, x) order.
  const legacyV: LayoutItem[] = [
    { key: 'app:bottom', kind: 'app', app_id: 'bottom', size: 'icon', x: 2, y: 3 },
    { key: 'app:top', kind: 'app', app_id: 'top', size: 'icon', x: 0, y: 0 },
    { key: 'app:mid', kind: 'app', app_id: 'mid', size: 'icon', x: 1, y: 1 },
  ]
  const norm = normalizeVerticalFlow(legacyV, vGrid, true)
  assert.deepEqual(keys(norm), ['app:top', 'app:mid', 'app:bottom'])
  assert.ok(norm.every((it) => it.x === undefined && it.y === undefined))

  // compactFill closes blank rows with explicit (x, y) in horizontal mode and returns null once already compact.
  const filled = compactFill(gapped, hGrid, false)
  assert.ok(filled)
  assert.deepEqual(
    filled.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 0],
      ['app:b', 4, 0],
      ['app:c', 0, 2],
    ],
  )
  assert.equal(compactFill(filled, hGrid, false), null)

  // nudge in horizontal flow: right/left swap with neighbor, down/up change row.
  const nRight = nudge(pair, 'app:a', 'right', hGrid, false)
  assert.ok(nRight)
  assert.deepEqual(
    nRight.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 4, 0],
      ['app:b', 0, 0],
    ],
  )
  const nLeft = nudge(nRight, 'app:a', 'left', hGrid, false)
  assert.ok(nLeft)
  assert.deepEqual(
    nLeft.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 0],
      ['app:b', 4, 0],
    ],
  )
  const nDown = nudge(pair, 'app:a', 'down', hGrid, false)
  assert.ok(nDown)
  assert.deepEqual(
    nDown.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 1],
      ['app:b', 4, 0],
    ],
  )
  assert.equal(nudge(pair, 'app:a', 'up', hGrid, false), null)
  assert.equal(nudge(pair, 'app:a', 'left', hGrid, false), null)
  assert.equal(nudge(pair, 'app:b', 'right', hGrid, false), null)

  // nudge in vertical flow normalizes legacy pinned coordinates first.
  const nV = nudge(legacyV, 'app:mid', 'left', vGrid, true)
  assert.ok(nV)
  assert.deepEqual(keys(nV), ['app:mid', 'app:top', 'app:bottom'])
})

test('compactFill gentle and tight modes', () => {
  const hGrid: Grid = { cols: 12, band_rows: 6 }
  const vGrid: Grid = { cols: 12, band_rows: 0 }

  // 1. Horizontal gentle 2D gravity: closes gaps without crossing 12-col virtual band cut, idempotent.
  const hGapped: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'l', x: 1, y: 1 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'm', x: 10, y: 2 },
    { key: 'app:c', kind: 'app', app_id: 'c', size: 's', x: 15, y: 4 },
  ]
  const hGentle = compactFill(hGapped, hGrid, false, 'gentle')
  assert.ok(hGentle)
  assert.deepEqual(
    hGentle.map((it) => [it.key, it.x, it.y]),
    [
      ['app:a', 0, 0],
      ['app:b', 4, 0],
      ['app:c', 4, 2],
    ],
  )
  assert.equal(compactFill(hGentle, hGrid, false, 'gentle'), null)

  // 2. Vertical tight Best-Fit: reorders [s, l, m, xl] so xl doesn't wrap to y=4 (maxY 8 -> 6),
  //    strictly lowers layoutCompactScore, keeps unpinned, and is idempotent.
  const vGap: LayoutItem[] = [
    { key: 'app:s', kind: 'app', app_id: 's', size: 's' },
    { key: 'app:l', kind: 'app', app_id: 'l', size: 'l' },
    { key: 'app:m', kind: 'app', app_id: 'm', size: 'm' },
    { key: 'app:xl', kind: 'app', app_id: 'xl', size: 'xl' },
  ]
  assert.equal(compactFill(vGap, vGrid, false, 'gentle'), null)
  const vTight = compactFill(vGap, vGrid, false, 'tight')
  assert.ok(vTight)
  assert.ok(vTight.every((it) => it.x === undefined && it.y === undefined))
  assert.ok(layoutCompactScore(vTight, vGrid, false) < layoutCompactScore(vGap, vGrid, false))
  assert.equal(compactFill(vTight, vGrid, false, 'tight'), null)

  // 3. Lone 1x1 icon before widgets: tight mode defers lone icon so widgets stay even-aligned.
  const loneIcon: LayoutItem[] = [
    { key: 'app:i1', kind: 'app', app_id: 'i1', size: 'icon' },
    { key: 'app:w1', kind: 'app', app_id: 'w1', size: 'xl' },
    { key: 'app:w2', kind: 'app', app_id: 'w2', size: 'xl' },
    { key: 'app:i2', kind: 'app', app_id: 'i2', size: 'icon' },
  ]
  const loneTight = compactFill(loneIcon, vGrid, false, 'tight')
  assert.ok(loneTight)
  assert.ok(layoutCompactScore(loneTight, vGrid, false) < layoutCompactScore(loneIcon, vGrid, false))
  assert.equal(compactFill(loneTight, vGrid, false, 'tight'), null)

  // 4. Horizontal tight continuous canvas: no 12-col band break; improves score across col 12.
  const hAcross12: LayoutItem[] = [
    { key: 'app:xl', kind: 'app', app_id: 'xl', size: 'xl', x: 0, y: 0 },
    { key: 'app:l1', kind: 'app', app_id: 'l1', size: 'l', x: 6, y: 0 },
    { key: 'app:m1', kind: 'app', app_id: 'm1', size: 'm', x: 10, y: 0 },
    { key: 'app:s1', kind: 'app', app_id: 's1', size: 's', x: 14, y: 0 },
  ]
  const hTight = compactFill(hAcross12, hGrid, false, 'tight')
  assert.ok(hTight)
  assert.ok(layoutCompactScore(hTight, hGrid, false) < layoutCompactScore(hAcross12, hGrid, false))
  assert.equal(compactFill(hTight, hGrid, false, 'tight'), null)

  // 5. Spacers are preserved in both gentle and tight modes.
  const withSpacer: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 2, y: 0 },
    { key: 'spacer:1', kind: 'spacer', size: 's', x: 8, y: 2 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'l', x: 12, y: 0 },
  ]
  const spGentle = compactFill(withSpacer, hGrid, false, 'gentle')
  assert.ok(spGentle)
  assert.ok(spGentle.some((it) => it.key === 'spacer:1'))
  const spTight = compactFill(withSpacer, hGrid, false, 'tight')
  if (spTight) {
    assert.ok(spTight.some((it) => it.key === 'spacer:1'))
  }
})
