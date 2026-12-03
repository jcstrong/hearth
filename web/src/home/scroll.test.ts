import { test } from 'node:test'
import assert from 'node:assert/strict'
import { TOP_BLEED, boardSize, canvasSize } from './geometry'
import {
  FADE_EPS,
  OVERSCROLL_MAX_PX,
  OVERSCROLL_OMEGA_BACK,
  POS_MIN_THUMB,
  POS_TRACK,
  WHEEL_LINE_PX,
  canScroll,
  clampScroll,
  fadeState,
  horizontalIntent,
  initialOverscrollState,
  isDiscreteWheel,
  rubberBandOffset,
  scrollLeftForTrackX,
  scrollOvershoot,
  snapAnchors,
  stepBounceSpring,
  stepOverscrollInput,
  stepSmoothScroll,
  thumbMetrics,
  wheelHorizontalDelta,
  wheelToScrollDelta,
  wouldNavigateHistory,
  type ScrollSpan,
  type WheelLike,
} from './scroll'

const wheel = (o: Partial<WheelLike>): WheelLike => ({
  deltaX: 0,
  deltaY: 0,
  deltaMode: 0,
  shiftKey: false,
  ctrlKey: false,
  ...o,
})
const near = (a: number, b: number, eps = 1e-6) => assert.ok(Math.abs(a - b) < eps, `${a} != ${b}`)

test('wheelToScrollDelta: vertical turns become horizontal distance', () => {
  const table: { name: string; e: Partial<WheelLike>; page: number; want: number | null }[] = [
    { name: 'pixel notch', e: { deltaY: 100 }, page: 1000, want: 100 },
    { name: 'pixel up', e: { deltaY: -53 }, page: 1000, want: -53 },
    { name: 'lines (Firefox)', e: { deltaY: 3, deltaMode: 1 }, page: 1000, want: 3 * WHEEL_LINE_PX },
    { name: 'pages', e: { deltaY: 1, deltaMode: 2 }, page: 900, want: 900 },
    { name: 'mostly horizontal is native', e: { deltaX: 80, deltaY: 20 }, page: 1000, want: null },
    { name: 'equal axes is native', e: { deltaX: 30, deltaY: 30 }, page: 1000, want: null },
    { name: 'slightly diagonal still maps', e: { deltaX: 5, deltaY: 60 }, page: 1000, want: 60 },
    { name: 'shift is native', e: { deltaY: 100, shiftKey: true }, page: 1000, want: null },
    { name: 'ctrl (pinch) is native', e: { deltaY: 100, ctrlKey: true }, page: 1000, want: null },
    { name: 'no vertical movement', e: { deltaX: 0, deltaY: 0 }, page: 1000, want: null },
  ]
  for (const c of table) assert.equal(wheelToScrollDelta(wheel(c.e), c.page), c.want, c.name)
})

test('isDiscreteWheel: distinguishes discrete mouse notches from continuous trackpad streams', () => {
  assert.equal(isDiscreteWheel(wheel({ deltaY: 3, deltaMode: 1 }), 8, false), true, 'line mode')
  assert.equal(isDiscreteWheel(wheel({ deltaY: 1, deltaMode: 2 }), 8, false), true, 'page mode')
  assert.equal(isDiscreteWheel(wheel({ deltaY: 100 }), 16, false), true, 'pixel notch >= 40')
  assert.equal(isDiscreteWheel(wheel({ deltaY: -120 }), 10, false), true, 'negative pixel notch >= 40')
  assert.equal(isDiscreteWheel(wheel({ deltaY: 24 }), 40, false), true, 'slow mouse wheel step')
  assert.equal(isDiscreteWheel(wheel({ deltaY: 12 }), 16, false), false, 'continuous trackpad small delta')
  assert.equal(isDiscreteWheel(wheel({ deltaY: 14.5 }), 40, false), false, 'fractional trackpad delta')
  assert.equal(isDiscreteWheel(wheel({ deltaX: 2, deltaY: 20 }), 40, false), false, 'trackpad with slight horizontal jitter')
  assert.equal(isDiscreteWheel(wheel({ deltaY: 60 }), 8, true), false, 'fast trackpad flick in active continuous stream')
})

test('stepSmoothScroll: approaches target monotonically and snaps within 0.5px', () => {
  const s1 = stepSmoothScroll(0, 100, 16)
  assert.ok(s1 > 0 && s1 < 100, `expected 0 < ${s1} < 100`)

  // Two 8ms steps equal one 16ms step (frame-rate independent exponential decay).
  const half = stepSmoothScroll(0, 100, 8)
  const twoHalves = stepSmoothScroll(half, 100, 8)
  near(twoHalves, s1)

  assert.equal(stepSmoothScroll(99.6, 100, 16), 100, 'snaps when already within 0.5px')
  assert.equal(stepSmoothScroll(0, 100, 0), 0, 'zero dt makes no step')
  assert.equal(stepSmoothScroll(0, 100, 500), stepSmoothScroll(0, 100, 64), 'clamps large dtMs at 64ms')
})

test('horizontalIntent: the horizontal part of a wheel gesture', () => {
  const table: { name: string; e: Partial<WheelLike>; want: number }[] = [
    { name: 'trackpad swipe', e: { deltaX: 84 }, want: 84 },
    { name: 'swipe back with jitter', e: { deltaX: -60, deltaY: 4 }, want: -60 },
    { name: 'plain vertical has none', e: { deltaY: 100 }, want: 0 },
    { name: 'Shift+wheel turns horizontal', e: { deltaY: 100, shiftKey: true }, want: 100 },
    { name: 'a real deltaX wins over Shift', e: { deltaX: 7, deltaY: 100, shiftKey: true }, want: 7 },
    { name: 'nothing at all', e: {}, want: 0 },
  ]
  for (const c of table) assert.equal(horizontalIntent(wheel(c.e)), c.want, c.name)
})

test('wouldNavigateHistory: a horizontal swipe is swallowed only when nothing can scroll', () => {
  const start = { left: 0, client: 1000, total: 3000 }
  const end = { left: 2000, client: 1000, total: 3000 }
  const mid: ScrollSpan = { left: 1000, client: 1000, total: 3000 }
  const fits = { left: 0, client: 1000, total: 1000 }
  const table: { name: string; e: Partial<WheelLike>; span: ScrollSpan; inner?: boolean; want: boolean }[] = [
    { name: 'swipe back at the left edge', e: { deltaX: -80 }, span: start, want: true },
    { name: 'swipe forward at the left edge still scrolls', e: { deltaX: 80 }, span: start, want: false },
    { name: 'swipe forward at the right edge', e: { deltaX: 80 }, span: end, want: true },
    { name: 'swipe back in the middle still scrolls', e: { deltaX: -80 }, span: mid, want: false },
    { name: 'Shift+wheel at the right edge', e: { deltaY: 90, shiftKey: true }, span: end, want: true },
    { name: 'pinch zoom is never blocked', e: { deltaX: -80, ctrlKey: true }, span: start, want: false },
    { name: 'vertical only is not a swipe', e: { deltaY: 80 }, span: start, want: false },
    { name: 'vertical-dominant diagonal is left to the mapping', e: { deltaX: 10, deltaY: 80 }, span: start, want: false },
    { name: 'equal axes counts as horizontal', e: { deltaX: -30, deltaY: 30 }, span: start, want: true },
    { name: 'an inner scrollable takes it', e: { deltaX: -80 }, span: start, inner: true, want: false },
    { name: 'board that does not overflow, back', e: { deltaX: -80 }, span: fits, want: true },
    { name: 'board that does not overflow, forward', e: { deltaX: 80 }, span: { left: 0, client: 1000, total: 900 }, want: true },
  ]
  for (const c of table) assert.equal(wouldNavigateHistory(wheel(c.e), c.span, c.inner ?? false), c.want, c.name)
})

test('canScroll: only when the move changes something', () => {
  const table: { name: string; pos: number; client: number; total: number; d: number; want: boolean }[] = [
    { name: 'middle, forward', pos: 500, client: 1000, total: 3000, d: 100, want: true },
    { name: 'middle, back', pos: 500, client: 1000, total: 3000, d: -100, want: true },
    { name: 'at start, back', pos: 0, client: 1000, total: 3000, d: -100, want: false },
    { name: 'at start, forward', pos: 0, client: 1000, total: 3000, d: 100, want: true },
    { name: 'at end, forward', pos: 2000, client: 1000, total: 3000, d: 100, want: false },
    { name: 'at end, back', pos: 2000, client: 1000, total: 3000, d: -100, want: true },
    { name: 'half pixel from the end counts as the end', pos: 1999.8, client: 1000, total: 3000, d: 10, want: false },
    { name: 'content fits', pos: 0, client: 1000, total: 1000, d: 100, want: false },
    { name: 'zero delta', pos: 500, client: 1000, total: 3000, d: 0, want: false },
  ]
  for (const c of table) assert.equal(canScroll(c.pos, c.client, c.total, c.d), c.want, c.name)
})

test('clampScroll keeps the offset inside the content', () => {
  assert.equal(clampScroll(-20, 1000, 3000), 0)
  assert.equal(clampScroll(1500, 1000, 3000), 1500)
  assert.equal(clampScroll(2500, 1000, 3000), 2000)
  assert.equal(clampScroll(50, 1000, 800), 0)
})

test('scrollOvershoot computes signed overshoot past either edge', () => {
  assert.equal(scrollOvershoot(500, 100, 1000, 3000), 0)
  assert.equal(scrollOvershoot(0, -80, 1000, 3000), -80)
  assert.equal(scrollOvershoot(2000, 80, 1000, 3000), 80)
  assert.equal(scrollOvershoot(30, -80, 1000, 3000), -50)
  assert.equal(scrollOvershoot(1960, 100, 1000, 3000), 60)
  assert.equal(scrollOvershoot(0, 120, 1000, 900), 120)
  assert.equal(scrollOvershoot(0, -120, 1000, 900), -120)
})

test('rubberBandOffset applies monotonic diminishing displacement bounded by maxPx', () => {
  assert.equal(rubberBandOffset(0), 0)
  const right1 = rubberBandOffset(100)
  const right2 = rubberBandOffset(300)
  const right3 = rubberBandOffset(2000)
  assert.ok(right1 < 0 && right2 < right1 && right3 < right2)
  assert.ok(Math.abs(right3) < OVERSCROLL_MAX_PX)

  const left1 = rubberBandOffset(-100)
  near(left1, -right1)
  assert.ok(left1 > 0 && left1 < OVERSCROLL_MAX_PX)
})

test('stepBounceSpring: critically-damped return is frame-rate independent, has no overshoot, and snaps', () => {
  const s16 = stepBounceSpring(-36, 0, 0, 16, OVERSCROLL_OMEGA_BACK)
  const s8a = stepBounceSpring(-36, 0, 0, 8, OVERSCROLL_OMEGA_BACK)
  const s8b = stepBounceSpring(s8a.pos, s8a.vel, 0, 8, OVERSCROLL_OMEGA_BACK)
  near(s8b.pos, s16.pos)
  near(s8b.vel, s16.vel)

  // Critically damped from rest never overshoots past 0.
  let pos = -36
  let vel = 0
  for (let i = 0; i < 40; i++) {
    const next = stepBounceSpring(pos, vel, 0, 16, OVERSCROLL_OMEGA_BACK)
    pos = next.pos
    vel = next.vel
    assert.ok(pos <= 0, `overshot past 0: ${pos}`)
  }
  assert.equal(pos, 0)
  assert.equal(vel, 0)

  // Outward velocity is preserved smoothly when target drops to 0.
  const carry = stepBounceSpring(-20, -120, 0, 8, OVERSCROLL_OMEGA_BACK)
  assert.ok(carry.pos < -20, 'carries outward momentum briefly before reversing')
})

test('stepOverscrollInput: accumulates active push, releases on inertial decay tail, and re-engages on new push', () => {
  let st = initialOverscrollState()
  let r = stepOverscrollInput(st, 30, 0, 100)
  assert.equal(r.active, true)
  assert.equal(r.released, false)
  st = r.state

  r = stepOverscrollInput(st, 32, 0, 116)
  assert.equal(r.active, true)
  assert.equal(r.state.raw, 62)
  st = r.state

  // Decaying inertial tail after finger lift: 20 -> 14 -> immediately released.
  r = stepOverscrollInput(st, 20, 0, 132)
  assert.equal(r.active, true)
  st = r.state

  r = stepOverscrollInput(st, 14, 0, 148)
  assert.equal(r.active, false)
  assert.equal(r.released, true)
  assert.equal(r.state.raw, 0)
  st = r.state

  // Subsequent tail events are ignored.
  r = stepOverscrollInput(st, 9, 0, 164)
  assert.equal(r.active, false)
  assert.equal(r.released, false)
  st = r.state

  // Renewed strong push re-engages immediately.
  r = stepOverscrollInput(st, 28, 0, 180)
  assert.equal(r.active, true)
  assert.equal(r.state.raw, 28)
  st = r.state

  // Sign flip starts a fresh gesture.
  r = stepOverscrollInput(st, -24, 0, 196)
  assert.equal(r.active, true)
  assert.equal(r.state.raw, -24)
  st = r.state

  // Gap > 80ms starts a fresh gesture.
  r = stepOverscrollInput(st, -15, 0, 300)
  assert.equal(r.active, true)
  assert.equal(r.state.raw, -15)
})

test('wheelHorizontalDelta scales horizontal intent by deltaMode', () => {
  assert.equal(wheelHorizontalDelta(wheel({ deltaX: -60 }), 900), -60)
  assert.equal(wheelHorizontalDelta(wheel({ deltaX: 2, deltaMode: 1 }), 900), 2 * WHEEL_LINE_PX)
  assert.equal(wheelHorizontalDelta(wheel({ deltaX: 1, deltaMode: 2 }), 900), 900)
  assert.equal(wheelHorizontalDelta(wheel({ deltaY: 120, shiftKey: true }), 900), 120)
  assert.equal(wheelHorizontalDelta(wheel({ deltaY: 120 }), 900), 0)
})

test('fadeState: an edge fades only while there is more content that way', () => {
  const table: { name: string; left: number; client: number; total: number; want: { left: boolean; right: boolean } }[] = [
    { name: 'at start', left: 0, client: 1000, total: 3000, want: { left: false, right: true } },
    { name: 'middle', left: 800, client: 1000, total: 3000, want: { left: true, right: true } },
    { name: 'at end', left: 2000, client: 1000, total: 3000, want: { left: true, right: false } },
    { name: 'within the epsilon of the start', left: FADE_EPS, client: 1000, total: 3000, want: { left: false, right: true } },
    { name: 'just past the epsilon', left: FADE_EPS + 1, client: 1000, total: 3000, want: { left: true, right: true } },
    { name: 'everything fits', left: 0, client: 1000, total: 1000, want: { left: false, right: false } },
    { name: 'overflow of one pixel is not scrollable', left: 0, client: 1000, total: 1001, want: { left: false, right: false } },
  ]
  for (const c of table) assert.deepEqual(fadeState(c.left, c.client, c.total), c.want, c.name)
})

test('thumbMetrics: share of the track is the share of content in view', () => {
  const start = thumbMetrics(0, 1000, 3000)
  assert.equal(start.visible, true)
  near(start.width, POS_TRACK / 3)
  near(start.left, 0)

  const end = thumbMetrics(2000, 1000, 3000)
  near(end.left, POS_TRACK - end.width)

  const mid = thumbMetrics(1000, 1000, 3000)
  near(mid.left, (POS_TRACK - mid.width) / 2)

  // a very long board: the thumb stops shrinking at the minimum
  assert.equal(thumbMetrics(0, 1000, 100000).width, POS_MIN_THUMB)

  // overshoot (rubber band) stays on the track
  near(thumbMetrics(-50, 1000, 3000).left, 0)
  near(thumbMetrics(2500, 1000, 3000).left, POS_TRACK - thumbMetrics(2500, 1000, 3000).width)

  // nothing to scroll: hidden
  assert.equal(thumbMetrics(0, 1000, 1000).visible, false)
  assert.equal(thumbMetrics(0, 1000, 1001).visible, false)
  assert.equal(thumbMetrics(0, 0, 3000).visible, false)
})

test('scrollLeftForTrackX: the click centres the thumb, clamped at the ends', () => {
  const client = 1000
  const total = 3000
  const w = thumbMetrics(0, client, total).width
  near(scrollLeftForTrackX(POS_TRACK / 2, client, total), 1000) // middle of the track, middle of the board
  near(scrollLeftForTrackX(0, client, total), 0)
  near(scrollLeftForTrackX(w / 2, client, total), 0) // thumb already flush left
  near(scrollLeftForTrackX(POS_TRACK, client, total), 2000)
  near(scrollLeftForTrackX(POS_TRACK + 50, client, total), 2000)
  near(scrollLeftForTrackX(-30, client, total), 0)
  assert.equal(scrollLeftForTrackX(80, 1000, 1000), 0)
  // clicking where the thumb sits is a fixed point
  const t = thumbMetrics(700, client, total)
  near(scrollLeftForTrackX(t.left + t.width / 2, client, total), 700)
})

test('snapAnchors: one anchor per column, starting at the margin', () => {
  assert.deepEqual(snapAnchors(3, 100, 12, 32), [32, 144, 256])
  assert.deepEqual(snapAnchors(0, 100, 12, 32), [])
  assert.equal(snapAnchors(24, 90, 12, 32).length, 24)
  assert.equal(snapAnchors(24, 90, 12, 32)[23], 32 + 23 * 102)
})

test('boardSize: horizontal is band_rows tall and at least one band wide; vertical is cols wide', () => {
  const h = { cell: 100, gap: 12, cols: 12, bandRows: 6 }
  const one = boardSize(h, { cols: 8, rows: 4 })
  assert.deepEqual(one, { cols: 12, rows: 6, width: 12 * 100 + 11 * 12, height: 6 * 100 + 5 * 12 })
  const two = boardSize(h, { cols: 20, rows: 6 })
  assert.equal(two.cols, 20)
  assert.equal(two.width, 20 * 100 + 19 * 12)
  assert.equal(two.rows, 6)

  const v = { cell: 90, gap: 12, cols: 12, bandRows: 0 }
  const tall = boardSize(v, { cols: 12, rows: 9 })
  assert.deepEqual(tall, { cols: 12, rows: 9, width: 12 * 90 + 11 * 12, height: 9 * 90 + 8 * 12 })
  assert.equal(boardSize(v, { cols: 0, rows: 0 }).rows, 1)

  const p = { cell: 80, gap: 9, cols: 4, bandRows: 0 }
  assert.equal(boardSize(p, { cols: 4, rows: 3 }).width, 4 * 80 + 3 * 9)
})

test('canvasSize adds the page margins and the top bleed', () => {
  const c = canvasSize({ padLeft: 32, padRight: 32, padBottom: 40 }, { width: 1000, height: 500 })
  assert.deepEqual(c, { width: 1064, height: TOP_BLEED + 500 + 40 })
})
