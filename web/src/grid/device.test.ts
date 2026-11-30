import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  COMPACT_MAX_WIDTH,
  PHONE_MAX_SHORT_EDGE,
  TABLET_COLS,
  classifyDevice,
  gridFor,
  notchSide,
  orientationOf,
  panelMode,
  panelSide,
  tierFor,
  type DeviceSignals,
} from './device'

const screen = (s: Partial<DeviceSignals> & Pick<DeviceSignals, 'width' | 'height'>): DeviceSignals => ({
  pointer: false,
  touchPoints: 0,
  macPlatform: false,
  ...s,
})

test('classifyDevice: a mouse or trackpad makes it a desktop, whatever the size', () => {
  assert.equal(classifyDevice(screen({ width: 1440, height: 900, pointer: true, macPlatform: true })), 'desktop', 'a Mac')
  assert.equal(classifyDevice(screen({ width: 1024, height: 768, pointer: true, touchPoints: 10 })), 'desktop', 'a touch laptop with a trackpad')
  assert.equal(classifyDevice(screen({ width: 820, height: 1180, pointer: true, touchPoints: 5 })), 'desktop', 'a touch screen whose primary input is a mouse')
  assert.equal(classifyDevice(screen({ width: 500, height: 900, pointer: true })), 'desktop', 'a narrow desktop window is still a desktop')
})

test('classifyDevice: iPadOS passes for a Mac; touch points on a "Mac" give it away', () => {
  assert.equal(PHONE_MAX_SHORT_EDGE, 600)
  // Safari on an iPad asks for the desktop site by default: Mac platform, and it even reports a fine pointer.
  assert.equal(classifyDevice(screen({ width: 1180, height: 820, pointer: true, touchPoints: 5, macPlatform: true })), 'tablet')
  assert.equal(classifyDevice(screen({ width: 820, height: 1180, pointer: false, touchPoints: 5, macPlatform: true })), 'tablet')
  // A Mac has no touch points, so the rule above never catches a real one.
  assert.equal(classifyDevice(screen({ width: 1180, height: 820, pointer: true, touchPoints: 0, macPlatform: true })), 'desktop')
})

test('classifyDevice: a pure touch screen is a phone below 600 on its short edge, else a tablet', () => {
  assert.equal(classifyDevice(screen({ width: 844, height: 390, touchPoints: 5 })), 'phone', 'a phone on its side')
  assert.equal(classifyDevice(screen({ width: 390, height: 844, touchPoints: 5 })), 'phone', 'a phone upright')
  assert.equal(classifyDevice(screen({ width: 1180, height: 820, touchPoints: 5 })), 'tablet')
  assert.equal(classifyDevice(screen({ width: 820, height: 1180, touchPoints: 5 })), 'tablet')
  assert.equal(classifyDevice(screen({ width: 600, height: 960, touchPoints: 5 })), 'tablet', '600 is not below 600')
  assert.equal(classifyDevice(screen({ width: 599, height: 960, touchPoints: 5 })), 'phone')
})

test('orientationOf, tierFor', () => {
  assert.equal(orientationOf(844, 390), 'landscape')
  assert.equal(orientationOf(390, 844), 'portrait')
  assert.equal(orientationOf(600, 600), 'portrait', 'a square counts as upright')
  assert.deepEqual((['desktop', 'tablet', 'phone'] as const).map(tierFor), ['desktop', 'desktop', 'phone'], 'a tablet is drawn like a desktop')
})

test('notchSide: the wider safe-area inset; left when there is no cut-out', () => {
  assert.equal(notchSide(0, 0), 'left')
  assert.equal(notchSide(47, 0), 'left')
  assert.equal(notchSide(0, 47), 'right')
  assert.equal(notchSide(47, 47), 'left')
  assert.equal(notchSide(59, 47), 'left', 'the Dynamic Island side')
})

test('gridFor: only desktop-vertical on a tablet changes', () => {
  const h = { id: 'desktop-horizontal', grid: { cols: 12, band_rows: 6 } } as const
  const v = { id: 'desktop-vertical', grid: { cols: 12, band_rows: 0 } } as const
  const pv = { id: 'phone-vertical', grid: { cols: 4, band_rows: 0 } } as const
  const ph = { id: 'phone-horizontal', grid: { cols: 8, band_rows: 4 } } as const
  assert.deepEqual(gridFor(v, 'tablet'), { cols: TABLET_COLS, band_rows: 0 })
  assert.equal(TABLET_COLS, 8)
  for (const cls of ['desktop', 'phone'] as const) assert.deepEqual(gridFor(v, cls), v.grid, `${cls} keeps 12 columns`)
  for (const cls of ['desktop', 'tablet', 'phone'] as const) {
    assert.deepEqual(gridFor(h, cls), h.grid)
    assert.deepEqual(gridFor(pv, cls), pv.grid)
    assert.deepEqual(gridFor(ph, cls), ph.grid)
  }
})

test('panelMode: beside the home screen when there is room, in place of it otherwise', () => {
  assert.equal(COMPACT_MAX_WIDTH, 640)
  assert.equal(panelMode('phone', 'portrait', 390), 'full', 'a phone held upright has no room for both')
  assert.equal(panelMode('phone', 'landscape', 844), 'side')
  assert.equal(panelMode('phone', 'landscape', 600), 'full', 'too narrow even on its side')
  assert.equal(panelMode('tablet', 'portrait', 820), 'side')
  assert.equal(panelMode('tablet', 'landscape', 1180), 'side')
  assert.equal(panelMode('desktop', 'portrait', 1280), 'side')
  assert.equal(panelMode('desktop', 'landscape', 500), 'full', 'a narrow desktop window')
})

test('panelSide: the panel docks away from the cut-out, on the right when there is none', () => {
  assert.equal(panelSide(null), 'right')
  assert.equal(panelSide('left'), 'right')
  assert.equal(panelSide('right'), 'left')
})
