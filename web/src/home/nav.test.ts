import { test } from 'node:test'
import assert from 'node:assert/strict'
import { pack } from '../grid/pack'
import { appSource } from '../lib/source'
import type { Candidate, IconMeta, LayoutItem, Placement, Size } from '../lib/types'
import { anchorMotion, candidateAsApp, navigate, placeMenu, placeNearAnchor, previewScale, wrapIndex, type Direction } from './nav'

const item = (key: string, size: Size): LayoutItem => ({ key, kind: 'app', app_id: key, size })

// Batch plan §3.6, V1: the horizontal flow of 14 blocks in 12 x 6 bands.
//   A xl (0,0)  B m (8,0)  C m (8,2)  D..K icons on row 4 (x 0..7)
//   L l (12,0)  M icon (8,4)  N icon (9,4)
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
    ['left at the left edge', 'D', 'left', null],
    ['up under a wide block', 'D', 'up', 'A'],
    ['right from the big block takes the first of the tied overlaps', 'A', 'right', 'B'],
    ['down from the big block picks the closest centre, earlier on ties', 'A', 'down', 'G'],
    ['down between stacked blocks', 'B', 'down', 'C'],
    ['up between stacked blocks', 'C', 'up', 'B'],
    ['right across the end of a row stays in the row', 'K', 'right', 'M'],
    ['right with nothing in the row falls back to the nearest block', 'N', 'right', 'L'],
    ['left across the band border', 'L', 'left', 'B'],
    ['down at the bottom of a band', 'D', 'down', null],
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
  assert.equal(navigate(subset, 'D', 'right'), 'F')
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

test('candidateAsApp: the card of a candidate, saying where it was found', () => {
  const icon: IconMeta = { type: 'glyph', glyph: { char: 'P', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } }
  const base = { bind: 'loopback' as const, icon, first_seen: 1, last_seen: 2 }
  const docker: Candidate = {
    ...base,
    id: 'docker:plex:32400',
    source: 'docker',
    port: 32400,
    name: 'Plex',
    container: 'plex',
    process: 'docker-proxy',
    local_url: 'http://127.0.0.1:32400/',
    url: 'http://nas.example:32400/',
    remote_url: 'https://nas.tailnet.example:32400/',
  }
  const port: Candidate = {
    ...base,
    id: 'port:18789',
    source: 'port',
    port: 18789,
    name: 'Gateway',
    process: 'node',
    local_url: 'http://127.0.0.1:18789/',
  }

  const d = candidateAsApp(docker)
  assert.deepEqual(
    { id: d.id, name: d.name, icon: d.icon, kind: d.kind, source: d.source, widgets: d.widgets, url: d.url, local_url: d.local_url, remote_url: d.remote_url },
    {
      id: 'docker:plex:32400',
      name: 'Plex',
      icon,
      kind: 'link',
      source: 'discovered',
      widgets: [],
      url: 'http://nas.example:32400/',
      local_url: 'http://127.0.0.1:32400/',
      remote_url: 'https://nas.tailnet.example:32400/',
    },
  )
  // It has no widgets and no health, so the preview falls back to the app card.
  assert.equal(d.widgets.length, 0)
  assert.equal(d.health, undefined)
  assert.equal(d.description, undefined)
  // What Docker runs reads as Docker whatever answered the port; the rest keeps its process and port.
  assert.deepEqual(appSource(d), { tag: 'Docker', meta: 'plex' })
  assert.deepEqual(appSource(candidateAsApp(port)), { tag: '端口', meta: 'node :18789' })
  // A candidate without the address of the LAN still opens, and reads the same, through its local address.
  const p = candidateAsApp(port)
  assert.equal(p.url, 'http://127.0.0.1:18789/')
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

test('anchorMotion: returns centre-to-centre deltas and clamped start scale', () => {
  assert.deepEqual(anchorMotion({ left: 100, top: 100, width: 400, height: 200 }, null, 2), {
    dx: 0,
    dy: 0,
    startScale: 1.88,
  })
  const m = anchorMotion(
    { left: 200, top: 100, width: 400, height: 200 },
    { left: 50, top: 100, width: 100, height: 100 },
    2,
  )
  assert.equal(m.dx, 100 - 400)
  assert.equal(m.dy, 150 - 200)
  assert.ok(Math.abs(m.startScale - 0.7) < 1e-9, 'min(100/400=0.25 -> clamped to 0.35) * 2 = 0.7')
})
