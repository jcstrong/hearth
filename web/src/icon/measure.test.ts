import { test } from 'node:test'
import assert from 'node:assert/strict'

import {
  boundingBox,
  measureIcon,
  meanLuminance,
  metricsTransform,
  opaqueCoverage,
  relativeLuminance,
  type BBox,
} from './measure'

const W = 64
const H = 64

/** Builds an RGBA pixel array; draw returns [r, g, b, a] or null for transparent. */
function px(draw: (x: number, y: number) => [number, number, number, number] | null): Uint8ClampedArray {
  const a = new Uint8ClampedArray(W * H * 4)
  for (let y = 0; y < H; y++) {
    for (let x = 0; x < W; x++) {
      const c = draw(x, y)
      if (c) {
        const i = (y * W + x) * 4
        a[i] = c[0]
        a[i + 1] = c[1]
        a[i + 2] = c[2]
        a[i + 3] = c[3]
      }
    }
  }
  return a
}

const opaque = (r: number, g: number, b: number) => (): [number, number, number, number] => [r, g, b, 255]
const rect = (
  x0: number,
  y0: number,
  x1: number,
  y1: number,
  color: [number, number, number, number] = [64, 64, 64, 255],
) => (x: number, y: number) => (x >= x0 && x <= x1 && y >= y0 && y <= y1 ? color : null)

function box(x0: number, y0: number, x1: number, y1: number): BBox {
  return { x0, y0, x1, y1 }
}

test('boundingBox finds the content frame and ignores faint alpha', () => {
  assert.equal(boundingBox(px(() => null), W, H), null)
  // alpha 25 counts, alpha 24 does not (threshold is > 24)
  const faint = px((x, y) => {
    if (x === 0 && y === 0) return [0, 0, 0, 24]
    if (x === 63 && y === 63) return [0, 0, 0, 25]
    return null
  })
  assert.deepEqual(boundingBox(faint, W, H), box(63, 63, 63, 63))
  assert.deepEqual(boundingBox(px(rect(16, 16, 47, 47)), W, H), box(16, 16, 47, 47))
})

test('relativeLuminance matches WCAG anchors', () => {
  assert.ok(Math.abs(relativeLuminance(255, 255, 255) - 1) < 1e-9)
  assert.equal(relativeLuminance(0, 0, 0), 0)
  assert.ok(Math.abs(relativeLuminance(255, 0, 0) - 0.2126) < 1e-9)
  assert.ok(Math.abs(relativeLuminance(0, 255, 0) - 0.7152) < 1e-9)
})

test('meanLuminance only averages sufficiently opaque pixels', () => {
  // alpha 100 ≤ 128: not counted
  const faint = px(() => [0, 0, 0, 100])
  assert.equal(meanLuminance(faint, W, H), null)
  // opaque black: fully dark
  const black = px(opaque(0, 0, 0))
  assert.equal(meanLuminance(black, W, H), 0)
  const white = px(opaque(255, 255, 255))
  assert.ok(Math.abs((meanLuminance(white, W, H) ?? 0) - 1) < 1e-9)
  // mix: half black, half transparent → luminance of the opaque part only
  const mixed = px((x) => (x < W / 2 ? [0, 0, 0, 255] : null))
  assert.equal(meanLuminance(mixed, W, H), 0)
})

test('measureIcon scales content to 80% of the box, clamped', () => {
  const cases: Array<{ draw: ReturnType<typeof rect>; fill: number; cx: number; cy: number }> = [
    { draw: rect(0, 0, 63, 63), fill: 1, cx: 0.5, cy: 0.5 }, // full frame → 0.8
    { draw: rect(16, 16, 47, 47), fill: 0.5, cx: 0.5, cy: 0.5 }, // half → 1.6 (max)
    { draw: rect(0, 0, 31, 15), fill: 0.5, cx: 0.25, cy: 0.125 }, // wide, off-centre
    { draw: rect(30, 30, 33, 33), fill: 4 / 64, cx: 0.5, cy: 0.5 }, // tiny → clamped to 1.6
  ]
  for (const c of cases) {
    const m = measureIcon(px(c.draw), W, H)
    const want = Math.min(1.6, Math.max(0.6, 0.8 / c.fill))
    assert.ok(m.scale > want - 1e-9 && m.scale < want + 1e-9, `scale ${m.scale} want ${want}`)
    assert.ok(Math.abs(m.cx - c.cx) < 1e-9)
    assert.ok(Math.abs(m.cy - c.cy) < 1e-9)
    assert.equal(m.empty, false)
  }
})

test('measureIcon marks dark logos and empty content', () => {
  const black = measureIcon(px(opaque(0, 0, 0)), W, H)
  assert.equal(black.dark, true)
  const white = measureIcon(px(opaque(255, 255, 255)), W, H)
  assert.equal(white.dark, false)
  // dark text on white background (JPEG-style): mean luminance is high
  const darkOnWhite = px((x, y) => (x > 20 && x < 44 && y > 20 && y < 44 ? [0, 0, 0, 255] : [255, 255, 255, 255]))
  assert.equal(measureIcon(darkOnWhite, W, H).dark, false)
  const empty = measureIcon(px(() => null), W, H)
  assert.equal(empty.empty, true)
  assert.equal(empty.scale, 1)
  assert.equal(empty.dark, false)
})

test('measureIcon tells a tile from a dark logo', () => {
  // a dark rounded tile (Plex): opaque everywhere but the four corners
  const corner = 8
  const tile = px((x, y) => {
    const cx = x < W / 2 ? x : W - 1 - x
    const cy = y < H / 2 ? y : H - 1 - y
    return cx + cy >= corner ? [40, 42, 45, 255] : null
  })
  const m = measureIcon(tile, W, H)
  assert.equal(m.dark, true)
  assert.equal(m.tile, true)
  // a dark logo on transparency (GitHub, Ollama): a glyph well inside the frame
  const logo = px(rect(12, 12, 51, 51, [0, 0, 0, 255]))
  const l = measureIcon(logo, W, H)
  assert.equal(l.dark, true)
  assert.equal(l.tile, false)
  // a light tile is a tile too (the plate never applied to it anyway)
  assert.equal(measureIcon(px(opaque(255, 255, 255)), W, H).tile, true)
  assert.equal(measureIcon(px(() => null), W, H).tile, false)
})

test('opaqueCoverage counts the opaque share of the canvas', () => {
  assert.equal(opaqueCoverage(px(() => null), W, H), 0)
  assert.equal(opaqueCoverage(px(opaque(0, 0, 0)), W, H), 1)
  // alpha 129 counts, alpha 128 does not (threshold is > 128)
  const faint = px((x) => (x === 0 ? [0, 0, 0, 129] : [0, 0, 0, 128]))
  assert.ok(Math.abs(opaqueCoverage(faint, W, H) - H / (W * H)) < 1e-12)
  // 58×58 opaque pixels out of 64×64 stay below the 90% a tile needs
  const cover = opaqueCoverage(px(rect(3, 3, 60, 60)), W, H)
  assert.ok(cover > 0.82 && cover < 0.83)
  assert.ok(cover < 0.9)
})

test('metricsTransform builds the centering transform', () => {
  assert.equal(metricsTransform(null), undefined)
  assert.equal(metricsTransform({ empty: true, scale: 1, cx: 0.5, cy: 0.5, dark: false, tile: false }), undefined)
  assert.equal(metricsTransform({ empty: false, scale: 1, cx: 0.5, cy: 0.5, dark: false, tile: false }), undefined)
  const offCentre = { empty: false, scale: 1.6, cx: 0.25, cy: 0.125, dark: false, tile: false }
  assert.equal(metricsTransform(offCentre), 'translate(40.00%, 60.00%) scale(1.6000)')
  const centred = { empty: false, scale: 0.8, cx: 0.5, cy: 0.5, dark: true, tile: false }
  assert.equal(metricsTransform(centred), 'translate(0.00%, 0.00%) scale(0.8000)')
})
