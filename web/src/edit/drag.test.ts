import { test } from 'node:test'
import assert from 'node:assert/strict'
import { appKey } from '../grid/order'
import { pack } from '../grid/pack'
import type { Grid, LayoutItem, Size } from '../lib/types'
import {
  DRAG,
  dropIndex,
  ghostTransform,
  liftProgress,
  passedSlop,
  probeCell,
  sameCell,
  smooth,
  targetCell,
  tiltFor,
  withItemAt,
} from './drag'

const app = (id: string, size: Size = 'icon'): LayoutItem => ({ key: appKey(id), kind: 'app', app_id: id, size })
const keys = (items: LayoutItem[]): string[] => items.map((i) => i.key.replace('app:', ''))
const VERTICAL: Grid = { cols: 12, band_rows: 0 }

test('passedSlop: mouse drags start at 4px', () => {
  const cases: [number, number, boolean][] = [
    [0, 0, false],
    [3, 0, false],
    [2, 2, false], // 2.83px
    [4, 0, true],
    [0, -4, true],
    [3, 3, true], // 4.24px
  ]
  for (const [dx, dy, want] of cases) assert.equal(passedSlop(dx, dy, DRAG.mouseSlop), want, `${dx},${dy}`)
})

test('tiltFor: rests at -3°, leans right with rightward speed, stays within ±3°', () => {
  const cases: [number, boolean, number][] = [
    [0, false, -3],
    [0.5, false, -1],
    [0.75, false, 0],
    [1.5, false, 3],
    [10, false, 3],
    [-1, false, -3],
    [-10, false, -3],
    [1, true, 0], // reduced motion: no tilt
    [Number.NaN, false, 0],
  ]
  for (const [vx, reduced, want] of cases) assert.equal(tiltFor(vx, reduced), want, `vx=${vx} reduced=${reduced}`)
})

test('smooth: exponential step towards the sample', () => {
  assert.equal(smooth(0, 1, 0.25), 0.25)
  assert.equal(smooth(1, 1, 0.25), 1)
  assert.equal(smooth(-2, 2, 0.5), 0)
})

test('liftProgress: eases out over 120ms, instant with reduced motion', () => {
  assert.equal(liftProgress(0), 0)
  assert.equal(liftProgress(DRAG.liftMs), 1)
  assert.equal(liftProgress(500), 1)
  assert.equal(liftProgress(-5), 0)
  const half = liftProgress(DRAG.liftMs / 2)
  assert.ok(half > 0.5 && half < 1, `ease-out: ${half}`)
  assert.equal(liftProgress(0, true), 1)
})

test('ghostTransform: translate, rotate, scale with rounded numbers', () => {
  assert.equal(ghostTransform(10, 20.04, -3, 1.04), 'translate3d(10px, 20px, 0) rotate(-3deg) scale(1.04)')
  assert.equal(ghostTransform(1.26, 0, 0.123, 1), 'translate3d(1.3px, 0px, 0) rotate(0.12deg) scale(1)')
})

// cell 100, gap 20: step 120, half step 60. The gap is split between its
// neighbours, so the adjusted coordinate is px + 10.
test('probeCell: half columns and rows, gaps split between neighbours', () => {
  const cases: [number, number, number, number][] = [
    // px, py, hx, y
    [0, 0, 0, 0],
    [49, 0, 0, 0], // front half of column 0
    [50, 0, 1, 0], // midpoint of column 0
    [109, 0, 1, 0], // first half of the gap still belongs to column 0
    [110, 0, 2, 0], // second half of the gap: column 1
    [170, 230, 3, 2],
    [-40, -40, 0, 0], // clamped
  ]
  for (const [px, py, hx, y] of cases) assert.deepEqual(probeCell(null, px, py, 100, 20), { hx, y }, `${px},${py}`)
})

test('probeCell: hysteresis keeps the cell until the probe is clearly outside', () => {
  const prev = { hx: 1, y: 0 } // adjusted x in [60, 120), y in [0, 120)
  const m = DRAG.hysteresis * 120 // 14.4px
  // Just past the boundary: same cell.
  assert.equal(probeCell(prev, 110 - 10 + 5, 50, 100, 20), prev) // adjusted 115 < 120
  assert.equal(probeCell(prev, 120 - 10 + m - 1, 50, 100, 20), prev) // adjusted 133.4 < 134.4
  // Clearly past it: next half column.
  assert.deepEqual(probeCell(prev, 120 - 10 + m + 1, 50, 100, 20), { hx: 2, y: 0 })
  // Left side and rows behave the same.
  assert.equal(probeCell(prev, 60 - 10 - m + 1, 50, 100, 20), prev)
  assert.deepEqual(probeCell(prev, 60 - 10 - m - 1, 50, 100, 20), { hx: 0, y: 0 })
  assert.equal(probeCell(prev, 80, 120 - 10 + m - 1, 100, 20), prev)
  assert.deepEqual(probeCell(prev, 80, 120 - 10 + m + 1, 100, 20), { hx: 1, y: 1 })
  // Without a previous cell there is no hysteresis.
  assert.deepEqual(probeCell(null, 115, 50, 100, 20), { hx: 2, y: 0 })
})

test('sameCell', () => {
  assert.equal(sameCell(null, null), true)
  assert.equal(sameCell({ hx: 1, y: 2 }, { hx: 1, y: 2 }), true)
  assert.equal(sameCell({ hx: 1, y: 2 }, { hx: 2, y: 2 }), false)
  assert.equal(sameCell(null, { hx: 0, y: 0 }), false)
})

test('withItemAt: inserts into the rest, clamped', () => {
  const rest = [app('a'), app('c')]
  assert.deepEqual(keys(withItemAt(rest, app('b'), 1)), ['a', 'b', 'c'])
  assert.deepEqual(keys(withItemAt(rest, app('b'), 0)), ['b', 'a', 'c'])
  assert.deepEqual(keys(withItemAt(rest, app('b'), 9)), ['a', 'c', 'b'])
  assert.deepEqual(keys(withItemAt(rest, app('b'), -1)), ['b', 'a', 'c'])
  assert.deepEqual(keys(rest), ['a', 'c'], 'input untouched')
})

/** Runs dropIndex against the order as shown, like the drag loop does. */
function drop(shown: LayoutItem[], moving: string, hx: number, y: number, current: number, grid = VERTICAL): number {
  return dropIndex(shown, pack(shown, grid, false), grid, false, appKey(moving), { hx, y }, current)
}

test('dropIndex: a block passes its neighbour when it crosses the neighbour midpoint, both ways', () => {
  const row = [app('a'), app('b'), app('c'), app('d')] // one row, columns 0..3
  // Dragging b (index 1) right over c (column 2 = half columns 4, 5).
  assert.equal(drop(row, 'b', 4, 0, 1), 1, 'front half of c: in front of c, no change')
  assert.equal(drop(row, 'b', 5, 0, 1), 2, 'back half of c: after c')
  // Dragging c (index 2) left over b (column 1 = half columns 2, 3).
  assert.equal(drop(row, 'c', 3, 0, 2), 2, 'back half of b: after b, no change')
  assert.equal(drop(row, 'c', 2, 0, 2), 1, 'front half of b: in front of b')
  // Over its own placeholder nothing changes.
  assert.equal(drop(row, 'b', 2, 0, 1), 1)
  assert.equal(drop(row, 'b', 3, 0, 1), 1)
})

test('dropIndex: after a swap the probe sits on the placeholder, so the result is stable', () => {
  // b moved after c: shown order a c b d; the probe is in c's old back half, now b's own cell.
  const shown = [app('a'), app('c'), app('b'), app('d')]
  assert.equal(drop(shown, 'b', 5, 0, 2), 2)
  assert.equal(drop(shown, 'b', 4, 0, 2), 2)
})

test('dropIndex: refinement uses the midpoint of wide blocks', () => {
  // b (icon) next to c (m, 4x2 at columns 2..5): c's midpoint is half column 2*2+4 = 8.
  const shown = [app('a'), app('b'), app('c', 'm')]
  assert.equal(drop(shown, 'b', 7, 0, 1), 1, 'front half of c')
  assert.equal(drop(shown, 'b', 8, 1, 1), 2, 'back half of c, second row')
  // Shown a c b: c covers columns 1..4, midpoint half column 6.
  const after = [app('a'), app('c', 'm'), app('b')]
  assert.equal(drop(after, 'b', 6, 0, 2), 2, 'still behind c')
  assert.equal(drop(after, 'b', 5, 0, 2), 1, 'front half of c again')
})

test('dropIndex: empty space falls back to insertIndexAt', () => {
  // V4 of the batch plan: A m (0..3 x 0..1), B icon at (4,0); moving X (not in the list yet).
  const items = [app('a', 'm'), app('b')]
  const at = (x: number, y: number) =>
    dropIndex(items, pack(items, VERTICAL, false), VERTICAL, false, appKey('x'), { hx: 2 * x, y }, -1)
  assert.equal(at(4, 0), 1, 'on B, front half: in front of B')
  assert.equal(at(5, 0), 2)
  assert.equal(at(10, 3), 2)
  assert.equal(at(2, 5), 2)
  assert.equal(at(0, 1), 0, 'on A, front half: in front of A')
})

test('dropIndex: banded horizontal flow, the next band', () => {
  const grid: Grid = { cols: 12, band_rows: 6 }
  const items = [app('a', 'xl'), app('b', 'm'), app('c', 'm'), app('d'), app('e')]
  // Probe in the second band (screen column 12), nothing there: after the last block.
  assert.equal(drop(items, 'd', 24, 0, 3, grid), 4)
})

test('targetCell: ghost top-left snaps to nearest grid cell and clamps to horizontal rows', () => {
  const grid: Grid = { cols: 12, band_rows: 6 }
  const s = targetCell(null, 224, 340, 100, 12, 4, 2, grid)
  assert.equal(s.col, 2)
  assert.equal(s.row, 3)

  const clamped = targetCell(null, 500, 999, 100, 12, 4, 2, grid)
  assert.equal(clamped.row, 4, 'm (h=2) in 6 rows clamps y <= 4')
})
