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

test('canvasScale & canvasFrameStyle: unmeasured boxes return null, valid boxes cover via max ratio', () => {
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

  // Exact match: k = 1.
  assert.equal(canvasScale('s', { width: 212, height: 212 }), 1)
  assert.deepEqual(canvasFrameStyle('m', { width: 436, height: 212 }), {
    width: '436px',
    height: '212px',
    right: 'auto',
    bottom: 'auto',
    transform: 'scale(1)',
    transformOrigin: '0 0',
  })

  // Wider than logical aspect: width ratio dominates.
  const sizes: { size: WidgetSize; box: { width: number; height: number }; k: number }[] = [
    { size: 's', box: { width: 318, height: 212 }, k: 1.5 },
    { size: 'l', box: { width: 218, height: 327 }, k: 0.75 },
    { size: 'xl', box: { width: 442, height: 218 }, k: 0.5 },
  ]
  for (const t of sizes) {
    assert.equal(canvasScale(t.size, t.box), t.k)
    const style = canvasFrameStyle(t.size, t.box)
    assert.equal(style?.width, `${LOGICAL_CANVAS[t.size].w}px`)
    assert.equal(style?.height, `${LOGICAL_CANVAS[t.size].h}px`)
    assert.equal(style?.transform, `scale(${t.k})`)
    assert.equal(style?.transformOrigin, '0 0')
  }
})
