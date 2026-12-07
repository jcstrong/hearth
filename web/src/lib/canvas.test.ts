import { test } from 'node:test'
import assert from 'node:assert/strict'
import { LOGICAL_CANVAS, canvasFrameStyle, canvasScale, usesLogicalCanvas } from './canvas'
import type { WidgetSize } from './types'

test('LOGICAL_CANVAS has the exact dimensions for s/m/l/xl', () => {
  assert.deepEqual(LOGICAL_CANVAS, {
    s: { w: 212, h: 212 },
    m: { w: 436, h: 212 },
    l: { w: 436, h: 436 },
    xl: { w: 884, h: 436 },
  })
})

test('usesLogicalCanvas: only non-builtin page widgets scale', () => {
  assert.equal(usesLogicalCanvas({ source: 'page', page: { hosting: 'hearth', version: 1 } }), true)
  assert.equal(usesLogicalCanvas({ source: 'page', page: { hosting: 'app' } }), true)
  assert.equal(usesLogicalCanvas({ source: 'page' }), true)
  assert.equal(usesLogicalCanvas({ source: 'page', page: { hosting: 'builtin' as 'hearth' } }), false)
  assert.equal(usesLogicalCanvas({ source: 'template' }), false)
  assert.equal(usesLogicalCanvas({ source: 'embed' }), false)
  assert.equal(usesLogicalCanvas({}), false)
})

test('canvasScale & canvasFrameStyle: unmeasured or >= logical boxes render 1:1; smaller boxes shrink without clipping', () => {
  for (const box of [
    { width: 0, height: 0 },
    { width: 200, height: 0 },
    { width: 0, height: 200 },
    { width: -10, height: 100 },
    { width: Number.NaN, height: 100 },
  ]) {
    assert.equal(canvasScale('m', box), null)
    assert.equal(canvasFrameStyle('m', box), null)
  }

  // Exact match or larger than logical canvas: k = 1, native 100% fill (null).
  for (const [size, box] of [
    ['s', { width: 212, height: 212 }],
    ['m', { width: 436, height: 212 }],
    ['s', { width: 318, height: 212 }],
    ['m', { width: 486, height: 237 }],
  ] as const) {
    assert.equal(canvasScale(size, box), 1)
    assert.equal(canvasFrameStyle(size, box), null)
  }

  // Smaller than logical canvas: shrink uniformly by min(1, w/cw, h/ch) and expand internal box to box/k.
  const sizes: { size: WidgetSize; box: { width: number; height: number }; k: number }[] = [
    { size: 'l', box: { width: 218, height: 327 }, k: 0.5 },
    { size: 'm', box: { width: 376, height: 176 }, k: 176 / 212 },
    { size: 'xl', box: { width: 442, height: 218 }, k: 0.5 },
  ]
  for (const t of sizes) {
    assert.equal(canvasScale(t.size, t.box), t.k)
    const style = canvasFrameStyle(t.size, t.box)
    assert.ok(style !== null)
    const c = LOGICAL_CANVAS[t.size]
    const w = Number.parseFloat(String(style.width))
    const h = Number.parseFloat(String(style.height))
    assert.ok(w >= c.w - 1e-9, `internal width ${w} >= logical ${c.w}`)
    assert.ok(h >= c.h - 1e-9, `internal height ${h} >= logical ${c.h}`)
    assert.ok(Math.abs(w * t.k - t.box.width) < 1e-9, `scaled width matches ${t.box.width}`)
    assert.ok(Math.abs(h * t.k - t.box.height) < 1e-9, `scaled height matches ${t.box.height}`)
    assert.equal(style.right, 'auto')
    assert.equal(style.bottom, 'auto')
    assert.equal(style.transform, `scale(${t.k})`)
    assert.equal(style.transformOrigin, '0 0')
  }
})
