import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ARM_DISTANCE, EDGE_MAX_SPEED, EDGE_ZONE, armed, edgeSpeed, scrollStep } from './autoscroll'

test('edgeSpeed: zero in the middle, grows with depth, full speed at and past the edge', () => {
  const max = EDGE_MAX_SPEED
  const cases: [number, number][] = [
    // pos on a 0..1000 span, expected speed
    [500, 0],
    [EDGE_ZONE, 0], // exactly at the inner border of the left band
    [EDGE_ZONE / 2, -max / 4], // half way in: quadratic
    [0, -max],
    [-30, -max], // past the edge: still full speed
    [1000 - EDGE_ZONE, 0],
    [1000 - EDGE_ZONE / 2, max / 4],
    [1000, max],
    [1200, max],
  ]
  for (const [pos, want] of cases) {
    assert.ok(Math.abs(edgeSpeed(pos, 0, 1000) - want) < 1e-9, `pos ${pos}: ${edgeSpeed(pos, 0, 1000)} != ${want}`)
  }
})

test('edgeSpeed: deeper is faster', () => {
  let last = 0
  for (let depth = 1; depth <= EDGE_ZONE; depth += 4) {
    const v = edgeSpeed(1000 - EDGE_ZONE + depth, 0, 1000)
    assert.ok(v > last, `depth ${depth}`)
    last = v
  }
})

test('edgeSpeed: offset spans, tiny spans, bad input', () => {
  assert.equal(edgeSpeed(100, 100, 900), -EDGE_MAX_SPEED)
  assert.equal(edgeSpeed(500, 100, 900), 0)
  // A 60px span: the bands shrink to 30px each.
  assert.equal(edgeSpeed(30, 0, 60), 0)
  assert.equal(edgeSpeed(0, 0, 60), -EDGE_MAX_SPEED)
  assert.equal(edgeSpeed(10, 0, 0), 0)
  assert.equal(edgeSpeed(10, 0, 100, 0), 0)
})

test('scrollStep: speed x time, at least a pixel, clamped to the scroll range', () => {
  const cases: [number, number, number, number, number, number][] = [
    // speed, dt, pos, client, total, step
    [0, 16, 100, 500, 2000, 0],
    [1, 16, 100, 500, 2000, 16],
    [-1, 16, 100, 500, 2000, -16],
    [0.01, 16, 100, 500, 2000, 1], // slow still moves
    [-0.01, 16, 100, 500, 2000, -1],
    [1, 16, 1495, 500, 2000, 5], // stops at the end (max 1500)
    [-1, 16, 5, 500, 2000, -5], // stops at 0
    [1, 16, 0, 500, 400, 0], // nothing to scroll
    [1, 1000, 0, 500, 2000, 50], // a long frame counts as 50ms
    [1, 0, 0, 500, 2000, 0],
  ]
  for (const [speed, dt, pos, client, total, want] of cases) {
    assert.equal(scrollStep(speed, dt, pos, client, total), want, `${speed} ${dt} ${pos}`)
  }
})

test('armed: after the arm distance', () => {
  assert.equal(armed(0, 0), false)
  assert.equal(armed(ARM_DISTANCE - 1, 0), false)
  assert.equal(armed(0, -ARM_DISTANCE), true)
  assert.equal(armed(20, 20), true)
})
