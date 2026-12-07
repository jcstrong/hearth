import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  HANDLES,
  PICKER_PAGE_HEIGHT,
  REF_HEIGHTS,
  REF_HEIGHT_RANGE,
  REF_WIDTHS,
  TIME_STRIP,
  agoText,
  cardBox,
  cardRatio,
  clampRefHeight,
  clientToPage,
  constrainRect,
  cropContain,
  cropFit,
  cropFor,
  cropProblem,
  displayScale,
  drawRect,
  expandRefHeight,
  fitWidth,
  frameStyle,
  fromCrop,
  initialRect,
  isFreeCrop,
  moveRect,
  pageToClient,
  resizeRect,
  scaleLevel,
  scaleText,
  sizeText,
  toCrop,
  toRatio,
  trimRefHeight,
  type Handle,
  type Rect,
} from './crop'
import { applyManualEdge, computeBands, edgeCss, swatchBg } from './cropColor'
import type { WidgetCrop } from './types'

const PAGE = { width: 390, height: PICKER_PAGE_HEIGHT }
const M = cardRatio(cardBox('m', 100, 12, false))
const near = (a: number, b: number, eps = 1e-9): boolean => Math.abs(a - b) <= eps

test('cardBox: a card without its border, from the cells it takes', () => {
  assert.deepEqual(cardBox('s', 100, 12, false), { width: 210, height: 210 })
  assert.deepEqual(cardBox('m', 100, 12, false), { width: 434, height: 210 })
  assert.deepEqual(cardBox('l', 100, 12, false), { width: 434, height: 434 })
  assert.deepEqual(cardBox('xl', 100, 12, false), { width: 882, height: 434 })
  assert.deepEqual(cardBox('xl', 82.75, 9, true), { width: 356, height: 356 }, 'xl is an l card on a phone')
  assert.equal(TIME_STRIP, 16)
})

test('cardRatio: the page area without the time strip', () => {
  assert.ok(near(cardRatio({ width: 434, height: 210 }), 194 / 434))
  assert.ok(near(M, 194 / 434))
})

test('cropFit: the larger of the two scales, so the selection fills the card', () => {
  // A selection at the card's own ratio: both scales agree.
  const fit = cropFit({ width: 434, height: 194 }, { x: 20, y: 300, w: 217, h: 97 })
  assert.deepEqual(fit, { k: 2, tx: -40, ty: -600 })
  // A selection that is too wide for the card is scaled by its height; what runs past the right edge is lost.
  assert.deepEqual(cropFit({ width: 100, height: 100 }, { x: 10, y: 5, w: 200, h: 50 }), { k: 2, tx: -20, ty: -10 })
  // Too tall: scaled by its width.
  assert.deepEqual(cropFit({ width: 100, height: 100 }, { x: 10, y: 10, w: 50, h: 200 }), { k: 2, tx: -20, ty: -20 })
  // The scale of a page on a card counts the card without its time strip.
  assert.equal(displayScale({ width: 434, height: 210 }, { x: 0, y: 0, w: 217, h: 97 }), 2)
})

test('frameStyle: laid out at the reference viewport, moved and scaled from its corner', () => {
  const crop = { ref_width: 390, ref_height: 844, x: 20, y: 300, w: 350, h: 139.5 }
  const s = frameStyle(crop, cropFit({ width: 424, height: 196 }, crop))
  assert.equal(s.width, 390)
  assert.equal(s.height, 844)
  assert.equal(s.transformOrigin, '0 0')
  // k = max(424 / 350, 196 / 139.5) = 1.405018…; translate(-20k, -300k), to a thousandth of a pixel
  assert.equal(s.transform, 'translate(-28.1px, -421.505px) scale(1.405)')
})

test('scaleLevel: the thresholds of the samples, only a hint', () => {
  const table: [number, string, string][] = [
    [0.3, 'tiny', '内容过小'],
    [0.649, 'tiny', '内容过小'],
    [0.65, 'small', '偏小'],
    [0.799, 'small', '偏小'],
    [0.8, 'fine', '清晰可读'],
    [1, 'fine', '清晰可读'],
    [1.3, 'fine', '清晰可读'],
    [1.301, 'large', '放大过多会发虚'],
    [3, 'large', '放大过多会发虚'],
  ]
  for (const [k, level, text] of table) {
    assert.equal(scaleLevel(k), level, `k=${k}`)
    assert.equal(scaleText(scaleLevel(k)), text, `k=${k}`)
  }
})

test('the page the picker shows: four widths to choose from, 860 default height, expandable to 8192', () => {
  assert.deepEqual(REF_WIDTHS, [390, 430, 768, 1024])
  assert.deepEqual(REF_HEIGHTS, [860, 1600, 3200, 6400])
  assert.deepEqual(REF_HEIGHT_RANGE, { min: 200, max: 8192 })
  assert.equal(PICKER_PAGE_HEIGHT, 860)
  assert.equal(clampRefHeight(120), 200)
  assert.equal(clampRefHeight(1840.4), 1840)
  assert.equal(clampRefHeight(9999), 8192)
  assert.equal(expandRefHeight(860), 1720)
  assert.equal(expandRefHeight(8000, 860), 8192)
  assert.equal(trimRefHeight({ y: 120, h: 200 }), 860, 'keeps at least the 860 floor for top selections')
  assert.equal(trimRefHeight({ y: 1420.2, h: 310.3 }), 1731, 'keeps enough height to contain a below-the-fold selection')
})

test('initialRect: nine tenths of the page, centred, at the ratio', () => {
  const r = initialRect(M, PAGE)
  assert.equal(r.w, 351)
  assert.ok(near(r.h, 351 * M))
  assert.ok(near(r.x, 19.5))
  assert.equal(r.y, 118)
  // A square card on a page that is too short for nine tenths of its width: as wide as the page is tall.
  const tall = initialRect(3, PAGE)
  assert.ok(near(tall.w, 860 / 3))
  assert.ok(near(tall.h, 860))
})

test('drawRect: the smaller dragged span decides at a ratio; the start stays a corner', () => {
  assert.deepEqual(drawRect({ x: 20, y: 100 }, { x: 200, y: 400 }, 0.5, PAGE), { x: 20, y: 100, w: 180, h: 90 })
  assert.deepEqual(drawRect({ x: 0, y: 0 }, { x: 400, y: 50 }, 0.5, PAGE), { x: 0, y: 0, w: 100, h: 50 }, 'the height limits the width')
  assert.deepEqual(drawRect({ x: 200, y: 300 }, { x: 50, y: 100 }, 0.5, PAGE), { x: 50, y: 300 - 75, w: 150, h: 75 }, 'dragged up and left')
  assert.deepEqual(drawRect({ x: 20, y: 100 }, { x: 220, y: 400 }, 0, PAGE), { x: 20, y: 100, w: 200, h: 300 }, 'no ratio: both spans')
  // A tiny drag is still a selection, and one that runs off the page is pulled back onto it.
  assert.deepEqual(drawRect({ x: 380, y: 0 }, { x: 381, y: 500 }, 0.5, PAGE), { x: 330, y: 0, w: 60, h: 30 })
})

test('moveRect: stopped at the edges of the page', () => {
  const r = { x: 20, y: 100, w: 200, h: 100 }
  assert.deepEqual(moveRect(r, 30, -50, PAGE), { x: 50, y: 50, w: 200, h: 100 })
  assert.deepEqual(moveRect(r, 1000, -1000, PAGE), { x: 190, y: 0, w: 200, h: 100 })
  assert.deepEqual(moveRect(r, -1000, 1000, PAGE), { x: 0, y: 760, w: 200, h: 100 })
})

test('resizeRect: the corner or edge across from the handle stays; the ratio holds', () => {
  const r: Rect = { x: 10, y: 20, w: 200, h: 100 }
  // A corner: the axis the pointer moved further decides.
  assert.deepEqual(resizeRect(r, 'se', { x: 110, y: 170 }, 0.5, PAGE), { x: 10, y: 20, w: 100, h: 50 }, 'moved further left than up: the width decides')
  assert.deepEqual(resizeRect(r, 'se', { x: 310, y: 20 }, 0.5, PAGE), { x: 10, y: 20, w: 300, h: 150 }, 'the other corner stays put')
  assert.deepEqual(resizeRect(r, 'se', { x: 60, y: -80 }, 0.5, PAGE), { x: 10, y: 20, w: 60, h: 30 }, 'past the corner: the smallest selection')
  // A top or bottom handle moves vertically; the width follows, the bottom edge stays.
  assert.deepEqual(resizeRect(r, 'n', { x: 999, y: 0 }, 0.5, PAGE), { x: 10, y: 0, w: 240, h: 120 })
  // A side handle moves horizontally; the height follows, the right edge stays.
  assert.deepEqual(resizeRect(r, 'w', { x: 60, y: 999 }, 0.5, PAGE), { x: 60, y: 20, w: 150, h: 75 })
  // The opposite corners and edges.
  assert.deepEqual(resizeRect(r, 'nw', { x: -10, y: 10 }, 0.5, PAGE), { x: 0, y: 10, w: 220, h: 110 })
  assert.deepEqual(resizeRect(r, 'ne', { x: 310, y: -10 }, 0.5, PAGE), { x: 10, y: 0, w: 300, h: 150 })
  assert.deepEqual(resizeRect(r, 's', { x: 0, y: 220 }, 0.5, PAGE), { x: 0, y: 20, w: 390, h: 195 }, 'twice as tall needs twice the width: the page edge stops it')
  assert.deepEqual(resizeRect(r, 'e', { x: 110, y: 0 }, 0.5, PAGE), { x: 10, y: 20, w: 100, h: 50 })
  // Never wider than the page: the width stops at the page's edge, the height follows, and the corner is on the page.
  assert.deepEqual(resizeRect(r, 'nw', { x: -500, y: -500 }, 0.5, PAGE), { x: 0, y: 0, w: 390, h: 195 })
  // Without a ratio both axes are free.
  assert.deepEqual(resizeRect(r, 'se', { x: 110, y: 70 }, 0, PAGE), { x: 10, y: 20, w: 100, h: 50 })
  assert.deepEqual(resizeRect(r, 'n', { x: 0, y: -5 }, 0, PAGE), { x: 10, y: 0, w: 200, h: 125 }, 'the height grows, the bottom edge stays')
  assert.equal(HANDLES.length, 8)
})

test('every handle, any pointer: the selection stays at the ratio and on the page', () => {
  let seed = 7
  const next = (): number => {
    seed = (seed * 1103515245 + 12345) % 2147483648
    return seed / 2147483648
  }
  for (const ratio of [M, 1, 0.9, 2.5]) {
    const start = constrainRect({ x: 40, y: 60, w: 200, h: 100 }, ratio, PAGE)
    for (let i = 0; i < 400; i++) {
      const handle = HANDLES[Math.floor(next() * HANDLES.length)] as Handle
      const pointer = { x: (next() - 0.5) * 1200, y: (next() - 0.5) * 2000 }
      for (const r of [drawRect({ x: 100, y: 100 }, pointer, ratio, PAGE), resizeRect(start, handle, pointer, ratio, PAGE)]) {
        assert.ok(near(r.h, r.w * ratio, 1e-6), `ratio ${ratio}, ${handle}: ${JSON.stringify(r)}`)
        assert.ok(r.w >= 60 - 1e-6, `wide enough: ${JSON.stringify(r)}`)
        assert.ok(r.x >= -1e-6 && r.x + r.w <= PAGE.width + 1e-6, `across: ${JSON.stringify(r)}`)
        assert.ok(r.y >= -1e-6 && r.y + r.h <= PAGE.height + 1e-6, `down: ${JSON.stringify(r)}`)
        assert.equal(cropProblem(toCrop(r, PAGE.width)), null, `storable: ${JSON.stringify(r)}`)
      }
    }
  }
})

test('fitWidth: the full width of the page, about the middle of the selection', () => {
  assert.deepEqual(fitWidth({ x: 20, y: 100, w: 100, h: 50 }, 0.5, PAGE), { x: 0, y: 27.5, w: 390, h: 195 })
  assert.deepEqual(fitWidth({ x: 20, y: 100, w: 100, h: 50 }, 0, PAGE), { x: 0, y: 100, w: 390, h: 50 })
  // A tall card cannot take the full width on a short page: as wide as the height allows.
  const tall = fitWidth({ x: 20, y: 100, w: 100, h: 50 }, 3, PAGE)
  assert.ok(near(tall.w, 860 / 3))
  assert.ok(near(tall.h, 860))
  assert.equal(tall.y, 0)
})

test('toRatio and constrainRect: a free selection brought back to the ratio', () => {
  assert.deepEqual(toRatio({ x: 10, y: 700, w: 300, h: 120 }, 0.5, PAGE), { x: 10, y: 700, w: 300, h: 150 })
  // Too tall for where it sits: it moves up, not off the page.
  assert.deepEqual(toRatio({ x: 10, y: 780, w: 300, h: 50 }, 0.5, PAGE), { x: 10, y: 710, w: 300, h: 150 })
  // Too wide for the page at that ratio: the width gives.
  const tall = constrainRect({ x: 0, y: 0, w: 390, h: 100 }, 3, PAGE)
  assert.ok(near(tall.w, 860 / 3))
  assert.ok(near(tall.h, 860))
  assert.deepEqual(constrainRect({ x: -50, y: -50, w: 10, h: 10 }, 0, PAGE), { x: 0, y: 0, w: 60, h: 40 }, 'at least the minimum')
})

test('toCrop: integers, each edge rounded once, so one on the page edge stays on it', () => {
  assert.deepEqual(toCrop({ x: 19.6, y: 118.4, w: 351.3, h: 162.4 }, 390), {
    ref_width: 390,
    ref_height: 860,
    x: 20,
    y: 118,
    w: 351,
    h: 163,
  })
  const edge = toCrop({ x: 20.5, y: 0, w: 369.5, h: 100 }, 390)
  assert.deepEqual([edge.x, edge.w, edge.x + edge.w], [21, 369, 390])
  assert.deepEqual(fromCrop(edge), { x: 21, y: 0, w: 369, h: 100 })
  const belowFold = toCrop({ x: 16, y: 1820.4, w: 358, h: 180.2 }, 390, 'cover', undefined, 2400)
  assert.deepEqual(belowFold, {
    ref_width: 390,
    ref_height: 2400,
    x: 16,
    y: 1820,
    w: 358,
    h: 181,
  })
  assert.equal(cropProblem(belowFold), null)
})

test('cropFor: the crop drawn for the size, else the default, else none', () => {
  const own: WidgetCrop = { ref_width: 390, ref_height: 860, x: 1, y: 2, w: 300, h: 134 }
  const fallback: WidgetCrop = { ref_width: 430, ref_height: 860, x: 0, y: 0, w: 400, h: 179 }
  assert.equal(cropFor({ crop: fallback, crops: { m: own } }, 'm'), own)
  assert.equal(cropFor({ crop: fallback, crops: { m: own } }, 'l'), fallback)
  assert.equal(cropFor({ crop: fallback }, 'xl'), fallback)
  assert.equal(cropFor({}, 'm'), null)
  assert.equal(cropFor(undefined, 'm'), null)
})

test('cropProblem: the server refuses a viewport out of range, too small a selection, or one past the viewport', () => {
  const good = { ref_width: 390, ref_height: 844, x: 0, y: 0, w: 390, h: 844 }
  assert.equal(cropProblem(good), null)
  assert.equal(cropProblem({ ...good, ref_width: 199 }), 'viewport')
  assert.equal(cropProblem({ ...good, ref_width: 4097 }), 'viewport')
  assert.equal(cropProblem({ ...good, ref_height: 8193 }), 'viewport')
  assert.equal(cropProblem({ ...good, w: 19.9 }), 'small')
  assert.equal(cropProblem({ ...good, y: -0.5 }), 'small')
  assert.equal(cropProblem({ ...good, x: 2 }), 'outside')
  assert.equal(cropProblem({ ...good, x: 1, w: 389 }), null, 'within the one pixel the server allows')
})

test('clientToPage and pageToClient: one to one, and through a scale if the canvas is drawn smaller', () => {
  const canvas = { left: 100, top: 50, width: 390 }
  assert.deepEqual(clientToPage({ x: 130, y: 80 }, canvas, 390), { x: 30, y: 30 })
  assert.deepEqual(pageToClient({ x: 30, y: 30 }, canvas, 390), { x: 130, y: 80 })
  const half = { left: 100, top: 50, width: 195 }
  assert.deepEqual(clientToPage({ x: 130, y: 80 }, half, 390), { x: 60, y: 60 })
  assert.deepEqual(pageToClient({ x: 60, y: 60 }, half, 390), { x: 130, y: 80 })
})

test('what the picker and the frame say', () => {
  assert.equal(sizeText(350.4, 162.6), '350 × 163')
  const now = 1_000_000_000
  assert.equal(agoText(undefined, now), '还没加载过')
  assert.equal(agoText(now, now), '刚刚')
  assert.equal(agoText(now - 59_000, now), '刚刚')
  assert.equal(agoText(now - 5 * 60_000, now), '5 分钟前')
  assert.equal(agoText(now - 3 * 3_600_000, now), '3 小时前')
  assert.equal(agoText(now - 2 * 86_400_000, now), '2 天前')
})

test('cropContain, toCrop fit, and isFreeCrop: free-ratio crops scale to fit centred without clipping', () => {
  const c = cropContain({ width: 400, height: 200 }, { x: 20, y: 40, w: 100, h: 100 })
  assert.deepEqual(c, { k: 2, left: 100, top: 0, width: 200, height: 200, tx: -40, ty: -80 })
  assert.equal(displayScale({ width: 400, height: 200 + TIME_STRIP }, { x: 20, y: 40, w: 100, h: 100 }, 'contain'), 2)

  assert.equal(toCrop({ x: 10, y: 20, w: 150, h: 120 }, 390).fit, undefined)
  assert.equal(toCrop({ x: 10, y: 20, w: 150, h: 120 }, 390, 'contain').fit, 'contain')

  assert.equal(isFreeCrop({ w: 200, h: 100, fit: 'contain' }, 0.5), true)
  assert.equal(isFreeCrop({ w: 200, h: 200, fit: 'cover' }, 0.5), false)
  assert.equal(isFreeCrop({ w: 200, h: 200 }, 0.5), true)
  assert.equal(isFreeCrop({ w: 200, h: 100 }, 0.5), false)

  const filled = toCrop({ x: 10, y: 20, w: 150, h: 120 }, 390, 'contain', {
    fill: 'edge',
    edges: { n: { kind: 'flat', c: '#112233' } }, // allow-color
    corners: { nw: '#112233' }, // allow-color
  })
  assert.equal(filled.fill, 'edge')
  assert.equal(filled.edges?.n?.kind, 'flat')
  assert.equal(filled.corners?.nw, '#112233') // allow-color

  const cardFill = toCrop({ x: 10, y: 20, w: 150, h: 120 }, 390, 'contain', {
    fill: 'card',
    edges: { n: { kind: 'flat', c: '#112233' } }, // allow-color
  })
  assert.equal(cardFill.fill, 'card')
  assert.equal(cardFill.edges, undefined, 'card fill drops edge swatches on save')
})

test('cropColor helpers: edgeCss, swatchBg, applyManualEdge, and computeBands', () => {
  assert.equal(edgeCss(undefined, 'x'), 'var(--card-2)')
  assert.equal(edgeCss({ kind: 'flat', c: '#112233' }, 'x'), '#112233') // allow-color
  const gradCss = edgeCss(
    { kind: 'grad', stops: [{ p: 0.1, c: '#112233' }, { p: 0.9, c: '#445566' }] }, // allow-color
    'y',
    '#000000', // allow-color
    '#FFFFFF', // allow-color
  )
  assert.ok(gradCss.startsWith('linear-gradient(to bottom, #000000 0.0%, #112233 10.0%, #445566 90.0%, #FFFFFF 100.0%)')) // allow-color
  assert.equal(swatchBg({ kind: 'flat', c: '#ABCDEF' }), '#ABCDEF') // allow-color

  const contain = cropContain({ width: 400, height: 200 }, { x: 0, y: 0, w: 100, h: 100 })
  const bands = computeBands(
    { width: 400, height: 200 },
    contain,
    { w: { kind: 'flat', c: '#111111' }, e: { kind: 'flat', c: '#222222' } }, // allow-color
    { nw: '#111111', ne: '#222222' }, // allow-color
    'edge',
  )
  assert.deepEqual(
    bands.map((b) => b.key),
    ['w', 'e'],
    'only horizontal side bands exist when top and bottom touch the card',
  )
  assert.equal(bands[0]?.width, '100.5px')
  assert.equal(bands[0]?.background, '#111111') // allow-color
  assert.deepEqual(computeBands({ width: 400, height: 200 }, contain, { w: { kind: 'flat', c: '#111111' } }, undefined, 'card'), []) // allow-color

  const manual = applyManualEdge(
    { n: { kind: 'flat', c: '#111111' }, w: { kind: 'flat', c: '#222222' } }, // allow-color
    { nw: '#222222', ne: '#111111', sw: '#222222', se: '#333333' }, // allow-color
    { w: '#222222' }, // allow-color
    'n',
    '#abcdef', // allow-color
  )
  assert.equal(manual.edges.n?.kind, 'flat')
  assert.equal(manual.corners?.nw, '#222222', 'corner adjacent to manual west edge keeps west color') // allow-color
  assert.equal(manual.corners?.ne, '#ABCDEF', 'unpinned northeast corner updates to new north color') // allow-color
})
