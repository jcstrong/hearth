import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Grid, LayoutItem, Placement } from '../lib/types'
import { pack } from './pack'
import { insertIndexAt } from './order'
import packFile from '../../../internal/uikit/testdata/pack/pack.json'
import randomFile from '../../../internal/uikit/testdata/pack/vertical-random.json'
import insertFile from '../../../internal/uikit/testdata/pack/insert.json'

// The same vector files the Go tests read (internal/uikit/testdata/pack).

interface PackCase {
  name: string
  grid: Grid
  phone: boolean
  items: LayoutItem[]
  expect: Placement[]
}
interface InsertCase {
  name: string
  grid: Grid
  phone: boolean
  items: LayoutItem[]
  moving: string
  x: number
  y: number
  expect_index: number
}

const packCases = (packFile as unknown as { cases: PackCase[] }).cases
const randomCases = (randomFile as unknown as { cases: PackCase[] }).cases
const insertCases = (insertFile as unknown as { cases: InsertCase[] }).cases

test('vectors are present', () => {
  assert.ok(packCases.length > 0)
  assert.equal(randomCases.length, 40) // 20 x 12 columns + 20 x 4 columns
  assert.ok(insertCases.length > 0)
  for (const prefix of ['V1-', 'V2-', 'V3-']) {
    assert.ok(packCases.some((c) => c.name.startsWith(prefix)), `missing ${prefix} case`)
  }
  assert.ok(insertCases.some((c) => c.name.startsWith('V4-')), 'missing V4- case')
})

for (const c of [...packCases, ...randomCases]) {
  test(`pack: ${c.name}`, () => {
    assert.deepEqual(pack(c.items, c.grid, c.phone), c.expect)
  })
}

for (const c of insertCases) {
  test(`insertIndexAt: ${c.name}`, () => {
    assert.equal(insertIndexAt(c.items, c.grid, c.phone, c.moving, c.x, c.y), c.expect_index)
  })
}

test('pack: does not mutate its input and handles an empty list', () => {
  assert.deepEqual(pack([], { cols: 12, band_rows: 6 }, false), [])
  const items: LayoutItem[] = [{ key: 'app:a', kind: 'app', app_id: 'a', size: 'xl' }]
  const before = JSON.stringify(items)
  pack(items, { cols: 4, band_rows: 0 }, true)
  assert.equal(JSON.stringify(items), before)
})

test('pack: a block wider than the board is clamped to the board', () => {
  const items: LayoutItem[] = [{ key: 'app:a', kind: 'app', app_id: 'a', size: 'xl' }]
  assert.deepEqual(pack(items, { cols: 4, band_rows: 0 }, false), [{ key: 'app:a', x: 0, y: 0, w: 4, h: 4 }])
})

test('pack: 2-phase pinned items preserve bottom-row placement and reflow non-destructively when shrunk', () => {
  const items: LayoutItem[] = [
    { key: 'app:a', kind: 'app', app_id: 'a', size: 'm', x: 4, y: 4 },
    { key: 'app:b', kind: 'app', app_id: 'b', size: 'icon' },
  ]
  const p6 = pack(items, { cols: 12, band_rows: 6 }, false)
  assert.equal(p6[0].x, 4)
  assert.equal(p6[0].y, 4)
  assert.equal(p6[1].x, 0)
  assert.equal(p6[1].y, 0)

  const p4 = pack(items, { cols: 12, band_rows: 4 }, false)
  assert.ok(p4[0].y + p4[0].h <= 4)
  assert.equal(items[0].x, 4)
  assert.equal(items[0].y, 4)
})
