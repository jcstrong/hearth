import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  CELL_MAX,
  CELL_MIN_DESKTOP,
  LANDSCAPE_COLS,
  LANDSCAPE_ROWS,
  MARGIN,
  PHONE_MARGIN,
  TOOLBAR_BLOCK,
  TOPBAR_BLOCK,
  boardMetrics,
  chooseLayout,
  effectiveGap,
  gridExtent,
  horizontalMinHeight,
  maxPinnedRow,
  placementRect,
  resolveBandRows,
} from './metrics'

const close = (a: number, b: number, msg: string) => assert.ok(Math.abs(a - b) < 1e-9, `${msg}: ${a} != ${b}`)
const metrics = (cls: Parameters<typeof boardMetrics>[0]['cls'], id: Parameters<typeof boardMetrics>[0]['id'], w: number, h: number, gap = 12, top = TOPBAR_BLOCK) =>
  boardMetrics({ cls, id, vp: { width: w, height: h }, gap, frame: { top, bottom: 0 } })

test('the home box is what is left of the viewport after the safe areas; the frame is what sits above the board', () => {
  // 844 x 390 without the 47px safe areas on both sides and the 21px home indicator: 750 x 369.
  const m = metrics('phone', 'phone-horizontal', 750, 369, 12, 0)
  close(m.cell, Math.min((369 - 28 - 27) / 4, (750 - 32 - 63) / 8), 'cell')
  assert.equal(m.flow, 'horizontal')
  assert.equal(m.cols, LANDSCAPE_COLS)
  assert.equal(m.bandRows, LANDSCAPE_ROWS)
})

test('boardMetrics: desktop horizontal fixes the cell by the height', () => {
  const table: { w: number; h: number; gap: number; cell: number; lead: number }[] = [
    { w: 1440, h: 900, gap: 12, cell: 112, lead: 19 }, // (900-60-20-40-60)/6 = 120, capped at 112
    { w: 1280, h: 720, gap: 12, cell: 90, lead: 0 }, // (720-60-20-40-60)/6
    { w: 1920, h: 1080, gap: 12, cell: 112, lead: 91 }, // capped, optically centred
    { w: 2560, h: 1300, gap: 12, cell: 112, lead: 179 }, // capped, optically centred
    { w: 1280, h: 720, gap: 24, cell: 80, lead: 0 }, // (720-60-20-40-120)/6
    { w: 1280, h: 600, gap: 24, cell: 76, lead: 0 }, // floored
  ]
  for (const t of table) {
    const m = metrics('desktop', 'desktop-horizontal', t.w, t.h, t.gap)
    close(m.cell, t.cell, `${t.w}x${t.h} gap ${t.gap}`)
    assert.equal(m.cols, 12)
    assert.equal(m.bandRows, 6)
    assert.equal(m.gap, t.gap)
    assert.equal(m.padLeft, 32, 'starts at the left margin')
    assert.equal(m.padTop, 20)
    assert.equal(m.padBottom, 40)
    assert.equal(m.boardLead, t.lead, `boardLead at ${t.w}x${t.h}`)
  }
  // A narrow window does not shrink the cell: the board scrolls sideways.
  assert.equal(metrics('desktop', 'desktop-horizontal', 700, 900).cell, 112)
})

test('horizontalMinHeight: six rows of the smallest cell under the top bar', () => {
  close(horizontalMinHeight(12), MARGIN.top + TOPBAR_BLOCK + MARGIN.bottom + 6 * CELL_MIN_DESKTOP + 5 * 12, 'gap 12')
  assert.equal(horizontalMinHeight(12), 636)
  assert.equal(horizontalMinHeight(8), 616)
  assert.equal(horizontalMinHeight(24), 696)
})

test('chooseLayout: a desktop follows the flow setting, a tablet how it is held, a phone how it is held', () => {
  const c = (cls: 'desktop' | 'tablet' | 'phone', o: 'portrait' | 'landscape', flow: 'horizontal' | 'vertical', h = 900, gap = 12) =>
    chooseLayout(cls, o, flow, h, gap)
  assert.deepEqual(c('desktop', 'landscape', 'horizontal'), { id: 'desktop-horizontal', forced: false })
  assert.deepEqual(c('desktop', 'portrait', 'horizontal'), { id: 'desktop-horizontal', forced: false }, 'orientation does not matter on a desktop')
  assert.deepEqual(c('desktop', 'landscape', 'vertical'), { id: 'desktop-vertical', forced: false })
  // Too short for six rows: the vertical flow stands in, and the caller is told it was not asked for.
  assert.deepEqual(c('desktop', 'landscape', 'horizontal', 635), { id: 'desktop-vertical', forced: true })
  assert.deepEqual(c('desktop', 'landscape', 'horizontal', 636), { id: 'desktop-horizontal', forced: false })
  assert.deepEqual(c('desktop', 'landscape', 'horizontal', 695, 24), { id: 'desktop-vertical', forced: true })
  assert.deepEqual(c('desktop', 'landscape', 'horizontal', 696, 24), { id: 'desktop-horizontal', forced: false })
  assert.deepEqual(c('desktop', 'landscape', 'vertical', 400), { id: 'desktop-vertical', forced: false }, 'asked for vertical: nothing forced')

  assert.deepEqual(c('tablet', 'landscape', 'vertical', 820), { id: 'desktop-horizontal', forced: false }, 'the flow setting is not a tablet’s to follow')
  assert.deepEqual(c('tablet', 'portrait', 'horizontal', 1180), { id: 'desktop-vertical', forced: false })
  assert.deepEqual(c('tablet', 'landscape', 'horizontal', 500), { id: 'desktop-horizontal', forced: false }, 'height does not matter on a tablet')

  assert.deepEqual(c('phone', 'portrait', 'horizontal'), { id: 'phone-vertical', forced: false })
  assert.deepEqual(c('phone', 'landscape', 'vertical', 390), { id: 'phone-horizontal', forced: false })
})

test('boardMetrics: desktop vertical sizes the cell by the width and centres at the cap', () => {
  const m = metrics('desktop', 'desktop-vertical', 1280, 900)
  close(m.cell, (1280 - 64 - 11 * 12) / 12, 'cell at 1280')
  assert.equal(m.bandRows, 0)
  close(m.padLeft, 32, 'no centring below the cap')
  const wide = metrics('desktop', 'desktop-vertical', 2560, 1300)
  assert.equal(wide.cell, 112)
  close(wide.padLeft, (2560 - (12 * 112 + 11 * 12)) / 2, 'centred at the cap')
  assert.equal(wide.padLeft, wide.padRight)
  assert.equal(wide.boardLead, 0)
})

test('boardMetrics: a vertical board is never wider than the screen', () => {
  // Below its floor the cell keeps shrinking instead of letting the board stick out.
  const narrow = metrics('desktop', 'desktop-vertical', 1024, 900, 24)
  close(narrow.cell, (1024 - 64 - 11 * 24) / 12, 'cell at 1024 with gap 24')
  assert.ok(narrow.cell < CELL_MIN_DESKTOP)
  close(narrow.padLeft + narrow.bandWidth + narrow.padRight, 1024, 'the board fills the width exactly')
  const tiny = metrics('desktop', 'desktop-vertical', 200, 900, 24)
  assert.equal(tiny.cell, 40, 'but never smaller than the hard floor')
})

test('boardMetrics: a tablet held upright shows desktop-vertical on 8 columns', () => {
  const m = metrics('tablet', 'desktop-vertical', 820, 1180)
  assert.equal(m.cols, 8)
  assert.equal(m.bandRows, 0)
  close(m.cell, (820 - 64 - 7 * 12) / 8, 'cell at 820')
  close(m.cell, 84, 'about 84px')
  assert.equal(m.gap, 12, 'a tablet has the desktop gap, not the phone’s 0.75')
  assert.equal(m.padTop, 20)
  assert.equal(m.padBottom, 40)
  close(m.padLeft + m.bandWidth + m.padRight, 820, 'fills the width')
  // The same layout on a desktop stays at 12.
  assert.equal(metrics('desktop', 'desktop-vertical', 820, 1180).cols, 12)
  // A tablet on its side has the horizontal desktop board.
  const side = metrics('tablet', 'desktop-horizontal', 1180, 820)
  assert.equal(side.cols, 12)
  assert.equal(side.bandRows, 6)
  close(side.cell, (820 - 60 - 20 - 40 - 60) / 6, 'cell on a tablet on its side')
})

test('boardMetrics: phone vertical', () => {
  const m = metrics('phone', 'phone-vertical', 390, 844, 12, 0)
  close(m.cell, (390 - 32 - 3 * 9) / 4, 'cell at 390') // 82.75
  assert.equal(m.gap, 9)
  assert.equal(m.cols, 4)
  assert.equal(m.bandRows, 0)
  assert.equal(m.padTop, 14)
  assert.equal(m.padLeft, 16)
  const wide = metrics('phone', 'phone-vertical', 820, 1180, 12, 0)
  assert.equal(wide.cell, 112)
  assert.equal(wide.boardLead, 0)
  close(wide.padLeft, (820 - (4 * 112 + 3 * 9)) / 2, 'centred at the cap')
  // Narrower than four cells of the usual floor: the cells shrink to fit.
  const tiny = metrics('phone', 'phone-vertical', 280, 600, 12, 0)
  close(tiny.cell, (280 - 32 - 27) / 4, 'cell at 280')
  assert.ok(tiny.cell < 60)
  close(tiny.padLeft + tiny.bandWidth + tiny.padRight, 280, 'fills the width')
})

test('boardMetrics: phone horizontal takes the smaller of what the height and the width allow', () => {
  // iPhone 13 on its side: 750 x 369 between the safe areas. The height allows 78.5, the width 81.9.
  const m = metrics('phone', 'phone-horizontal', 750, 369, 12, 0)
  close(m.cell, (369 - PHONE_MARGIN.top * 2 - 3 * 9) / 4, 'fixed by the height')
  assert.equal(m.gap, 9)
  assert.equal(m.device, 'phone')
  assert.equal(m.flow, 'horizontal')
  // The first band is centred in what is left of the width.
  close(m.padLeft, Math.max(16, (750 - m.bandWidth) / 2), 'centred first band')
  assert.equal(m.padLeft, m.padRight)
  close(m.padTop, m.padBottom, 'equal vertical spacing')
  // With the edit strip above, four rows have less height.
  const editing = metrics('phone', 'phone-horizontal', 750, 369, 12, TOOLBAR_BLOCK)
  close(editing.cell, (369 - TOOLBAR_BLOCK - 28 - 27) / 4, 'cell with the edit strip')
  // A narrow phone: the width decides, and the 4 rows are vertically centred.
  const narrow = metrics('phone', 'phone-horizontal', 667, 375, 12, 0)
  close(narrow.cell, (667 - 32 - 63) / 8, 'fixed by the width')
  assert.equal(narrow.padLeft, 16)
  close(narrow.padTop, narrow.padBottom, 'narrow phone keeps equal top/bottom spacing')
  assert.ok(narrow.padTop > PHONE_MARGIN.top, 'extra vertical space is split evenly top and bottom')
  // Wider than eight cells of the cap: capped and centred.
  const big = metrics('phone', 'phone-horizontal', 930, 369, 12, 0)
  assert.equal(big.cell, Math.min(CELL_MAX, (369 - 55) / 4))
  assert.equal(big.boardLead, 0)
  close(big.padLeft, (930 - big.bandWidth) / 2, 'centred')
  // Too narrow for the floor: the cell stays at the floor and the board scrolls.
  assert.equal(metrics('phone', 'phone-horizontal', 400, 369, 12, 0).cell, 60)
})

test('effectiveGap: a phone uses 0.75 of the setting, a tablet the setting itself', () => {
  assert.equal(effectiveGap('desktop', 12), 12)
  assert.equal(effectiveGap('tablet', 12), 12)
  assert.equal(effectiveGap('phone', 12), 9)
  assert.equal(effectiveGap('phone', 20), 15)
})

test('placementRect', () => {
  const m = { cell: 100, gap: 12 }
  assert.deepEqual(placementRect({ key: 'a', x: 0, y: 0, w: 1, h: 1 }, m), { left: 0, top: 0, width: 100, height: 100 })
  assert.deepEqual(placementRect({ key: 'b', x: 8, y: 2, w: 4, h: 2 }, m), {
    left: 8 * 112,
    top: 2 * 112,
    width: 4 * 100 + 3 * 12,
    height: 2 * 100 + 12,
  })
})

test('gridExtent', () => {
  assert.deepEqual(gridExtent([]), { cols: 0, rows: 0 })
  assert.deepEqual(
    gridExtent([
      { key: 'a', x: 0, y: 0, w: 8, h: 4 },
      { key: 'b', x: 12, y: 0, w: 4, h: 4 },
      { key: 'c', x: 3, y: 4, w: 1, h: 1 },
    ]),
    { cols: 16, rows: 5 },
  )
})

test('resolveBandRows and configurable horizontal row counts (4-8 & adaptive)', () => {
  assert.equal(resolveBandRows(undefined, 900, 12), 6)
  assert.equal(resolveBandRows(4, 1200, 12), 4)
  assert.equal(resolveBandRows(5, 1200, 12), 5)
  assert.equal(resolveBandRows(7, 700, 12), 7)
  assert.equal(resolveBandRows(8, 700, 12), 8)
  // Adaptive (0) defaults to even rows (6/4) based on available height
  assert.equal(resolveBandRows(0, 480, 12), 4)
  assert.equal(resolveBandRows(0, 720 - TOPBAR_BLOCK, 12), 6)
  assert.equal(resolveBandRows(0, 731 - TOPBAR_BLOCK, 12), 6)
  assert.equal(resolveBandRows(0, 820 - TOPBAR_BLOCK, 12), 6)
  assert.equal(resolveBandRows(0, 860 - TOPBAR_BLOCK, 12), 6)
  assert.equal(resolveBandRows(0, 1100, 12), 6)
  // Adaptive (0) expands to 8 rows when existing pinned items reach rows 7-8 and height permits
  assert.equal(resolveBandRows(0, 860 - TOPBAR_BLOCK, 12, 7), 8)
  assert.equal(resolveBandRows(0, 1100, 12, 8), 8)
  assert.equal(resolveBandRows(0, 720 - TOPBAR_BLOCK, 12, 8), 6)
  assert.equal(boardMetrics({ cls: 'desktop', id: 'desktop-horizontal', vp: { width: 1280, height: 1080 }, gap: 12, bandRows: 0, frame: { top: TOPBAR_BLOCK, bottom: 0 } }).bandRows, 6)
  assert.equal(boardMetrics({ cls: 'desktop', id: 'desktop-horizontal', vp: { width: 1280, height: 1080 }, gap: 12, bandRows: 0, minBandRows: 7, frame: { top: TOPBAR_BLOCK, bottom: 0 } }).bandRows, 8)
})

test('maxPinnedRow', () => {
  assert.equal(maxPinnedRow(undefined, false), 0)
  assert.equal(maxPinnedRow([], false), 0)
  assert.equal(maxPinnedRow([{ key: 'a', kind: 'app', size: 'l' }], false), 0)
  assert.equal(
    maxPinnedRow(
      [
        { key: 'a', kind: 'app', size: 'icon', x: 0, y: 5 },
        { key: 'b', kind: 'app', size: 'm', x: 2, y: 4 },
      ],
      false,
    ),
    6,
  )
  assert.equal(maxPinnedRow([{ key: 'c', kind: 'app', size: 'l', x: 0, y: 4 }], false), 8)
  assert.equal(maxPinnedRow([{ key: 'd', kind: 'app', size: 'xl', x: 0, y: 2 }], true), 6)
})
