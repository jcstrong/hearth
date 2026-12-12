import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pack } from '../grid/pack'
import type { LayoutItem, Placement, Size } from '../lib/types'
import { anchorMotion, navigate, placeMenu, placeNearAnchor, previewScale, wrapIndex, type Direction } from './nav'

const item = (key: string, size: Size): LayoutItem => ({ key, kind: 'app', app_id: key, size })

// Batch plan §3.6, V1: the horizontal flow of 14 blocks in 12 x 6 bands.
//   A xl (0,0)  B m (6,0)  C m (6,2)
//   D..K icons on cols 10..11, rows 0..3: D(10,0) E(11,0) F(10,1) G(11,1) H(10,2) I(11,2) J(10,3) K(11,3)
//   L l (12,0)  M icon (0,4)  N icon (1,4)
const V1: LayoutItem[] = [
  item('A', 'xl'),
  item('B', 'm'),
  item('C', 'm'),
  ...['D', 'E', 'F', 'G', 'H', 'I', 'J', 'K'].map((k) => item(k, 'icon')),
  item('L', 'l'),
  item('M', 'icon'),
  item('N', 'icon'),
]
const placements: Placement[] = pack(V1, { cols: 12, band_rows: 6 }, false)

test('navigate: table of moves on the V1 layout', () => {
  const cases: [string, string, Direction, string | null][] = [
    ['right along a row', 'D', 'right', 'E'],
    ['left along a row', 'E', 'left', 'D'],
    ['left at the left edge', 'M', 'left', null],
    ['up under a wide block', 'M', 'up', 'A'],
    ['right from the big block takes the first of the tied overlaps', 'A', 'right', 'B'],
    ['down from the big block picks the closest centre, earlier on ties', 'A', 'down', 'N'],
    ['down between stacked blocks', 'B', 'down', 'C'],
    ['up between stacked blocks', 'C', 'up', 'B'],
    ['right across the band border from a block on row 0', 'E', 'right', 'L'],
    ['right with nothing in the row falls back to the nearest block', 'N', 'right', 'C'],
    ['left across the band border', 'L', 'left', 'G'],
    ['down at the bottom of a band', 'M', 'down', null],
  ]
  for (const [name, from, dir, want] of cases) {
    assert.equal(navigate(placements, from, dir), want, name)
  }
})

test('navigate: no current block, or an unknown one, starts at the first block', () => {
  assert.equal(navigate(placements, null, 'right'), 'A')
  assert.equal(navigate(placements, 'gone', 'down'), 'A')
})

test('navigate: empty list and a single block', () => {
  assert.equal(navigate([], null, 'right'), null)
  assert.equal(navigate([], 'A', 'left'), null)
  const one = pack([item('A', 'icon')], { cols: 12, band_rows: 0 }, false)
  for (const d of ['left', 'right', 'up', 'down'] as Direction[]) assert.equal(navigate(one, 'A', d), null)
})

test('navigate: only the blocks passed in are candidates', () => {
  const subset = placements.filter((p) => p.key !== 'E')
  assert.equal(navigate(subset, 'D', 'right'), 'L')
})

test('navigate: vertical flow wraps rows by going down, not right', () => {
  const items = ['a', 'b', 'c'].map((k) => item(k, 'm'))
  const ps = pack(items, { cols: 12, band_rows: 0 }, false) // a (0,0) b (4,0) c (8,0)
  assert.equal(navigate(ps, 'a', 'right'), 'b')
  assert.equal(navigate(ps, 'c', 'right'), null)
  const more = pack([...items, item('d', 'm')], { cols: 12, band_rows: 0 }, false) // d (0,2)
  assert.equal(navigate(more, 'a', 'down'), 'd')
  assert.equal(navigate(more, 'c', 'down'), 'd') // no block straight below: the nearest one that is below
})

test('wrapIndex', () => {
  const cases: [number, number, number, number][] = [
    [0, 1, 4, 1],
    [3, 1, 4, 0],
    [0, -1, 4, 3],
    [2, -1, 4, 1],
    [0, 1, 1, 0],
    [0, 1, 0, -1],
    [-1, 1, 3, 0], // nothing focused yet: forward lands on the first entry
  ]
  for (const [cur, d, n, want] of cases) assert.equal(wrapIndex(cur, d, n), want, `${cur}+${d} of ${n}`)
})

test('placeMenu: opens right and down when it fits', () => {
  assert.deepEqual(placeMenu({ x: 100, y: 100 }, { width: 248, height: 300 }, { width: 1440, height: 900 }), {
    left: 100,
    top: 100,
  })
})

test('placeMenu: flips left and up at the right and bottom edges', () => {
  const vp = { width: 1440, height: 900 }
  const m = { width: 248, height: 300 }
  assert.deepEqual(placeMenu({ x: 1400, y: 100 }, m, vp), { left: 1152, top: 100 })
  assert.deepEqual(placeMenu({ x: 100, y: 850 }, m, vp), { left: 100, top: 550 })
  assert.deepEqual(placeMenu({ x: 1400, y: 850 }, m, vp), { left: 1152, top: 550 })
})

test('placeMenu: a menu taller than the room on both sides is pinned inside the margin', () => {
  const p = placeMenu({ x: 10, y: 250 }, { width: 248, height: 480 }, { width: 400, height: 500 })
  assert.deepEqual(p, { left: 10, top: 8 })
})

test('placeMenu: never starts outside the margin', () => {
  const p = placeMenu({ x: -50, y: -20 }, { width: 100, height: 100 }, { width: 300, height: 300 })
  assert.deepEqual(p, { left: 8, top: 8 })
  const q = placeMenu({ x: 5, y: 5 }, { width: 400, height: 400 }, { width: 300, height: 300 })
  assert.deepEqual(q, { left: 8, top: 8 })
})

test('previewScale: table', () => {
  const block = { width: 436, height: 212 } // m card at cell 100, gap 12
  const cases: [string, { width: number; height: number }, number][] = [
    ['big screen is capped at 2', { width: 2560, height: 1440 }, 2],
    ['1440 x 900: width allows 2.64, height 3.4: capped', { width: 1440, height: 900 }, 2],
    ['narrow phone is limited by width', { width: 390, height: 844 }, (0.8 * 390) / 436],
    ['short window is limited by height', { width: 1920, height: 300 }, (0.8 * 300) / 212],
  ]
  for (const [name, vp, want] of cases) assert.ok(Math.abs(previewScale(block, vp) - want) < 1e-9, name)
})

test('previewScale: degenerate block', () => {
  assert.equal(previewScale({ width: 0, height: 100 }, { width: 800, height: 600 }), 1)
})

test('placeNearAnchor: centres when no anchor, aligns near anchor, clamps inside margin', () => {
  const vp = { width: 1440, height: 900 }
  const box = { width: 420, height: 300 }
  assert.deepEqual(placeNearAnchor(box, vp, null), { left: 510, top: 300 })
  // Middle anchor: centred on anchor without resizing.
  assert.deepEqual(placeNearAnchor(box, vp, { left: 600, top: 360, width: 100, height: 100 }), { left: 440, top: 260 })
  // Top-left anchor: clamped to margin.
  assert.deepEqual(placeNearAnchor(box, vp, { left: 10, top: 10, width: 80, height: 80 }), { left: 24, top: 24 })
  // Bottom-right anchor: clamped to right/bottom margin.
  assert.deepEqual(placeNearAnchor(box, vp, { left: 1350, top: 820, width: 80, height: 80 }), { left: 996, top: 576 })
  // Box larger than viewport minus margins: falls back to centring.
  assert.deepEqual(placeNearAnchor({ width: 500, height: 400 }, { width: 480, height: 380 }, { left: 0, top: 0, width: 50, height: 50 }), {
    left: -10,
    top: -10,
  })
})

test('anchorMotion: returns centre-to-centre deltas and per-axis start scales', () => {
  assert.deepEqual(anchorMotion({ left: 100, top: 100, width: 400, height: 200 }, null, 2), {
    dx: 0,
    dy: 0,
    sx: 1.88,
    sy: 1.88,
    startScale: 1.88,
  })
  const m = anchorMotion(
    { left: 200, top: 100, width: 400, height: 200 },
    { left: 50, top: 100, width: 100, height: 100 },
    2,
  )
  assert.equal(m.dx, 100 - 400)
  assert.equal(m.dy, 150 - 200)
  assert.ok(Math.abs(m.sx - 0.5) < 1e-9, '(100/400) * 2 = 0.5')
  assert.ok(Math.abs(m.sy - 1.0) < 1e-9, '(100/200) * 2 = 1.0')
  assert.ok(Math.abs(m.startScale - 0.5) < 1e-9, 'min(sx, sy) = 0.5')
})
