import { test } from 'node:test'
import assert from 'node:assert/strict'
import { PHONE_EYEDROP_HINT, SHOT_MAX_AREA, eyedropTier, fitImage, imageFileFrom, imagePoint, loupePosition, pixelAtIndex, unreadableHint } from './eyedrop'

test('PHONE_EYEDROP_HINT: why the eyedropper does nothing on a phone, and the two ways to a colour anyway', () => {
  // The reason is the browser's, not Hearth's, and it is the phone's alone.
  assert.match(PHONE_EYEDROP_HINT, /浏览器限制/)
  assert.match(PHONE_EYEDROP_HINT, /手机端不支持吸管取色/)
  // A desktop with Chrome is the way to the eyedropper; the swatch works where the phone is.
  assert.match(PHONE_EYEDROP_HINT, /桌面端用 Chrome 浏览器设置/)
  assert.match(PHONE_EYEDROP_HINT, /点色块/)
})

test('eyedropTier: the page where it can be read, else the browser own eyedropper, else a screenshot', () => {
  // A page the browser lets Hearth into always comes first: it is the page itself, at its own pixels.
  assert.equal(eyedropTier(true, false), 'page')
  assert.equal(eyedropTier(true, true), 'page')
  // Chromium on HTTPS has an eyedropper of its own, which reads any pixel of the screen.
  assert.equal(eyedropTier(false, true), 'system')
  // HTTP, Safari, Firefox: nothing to read the screen with, so the user brings a screenshot.
  assert.equal(eyedropTier(false, false), 'shot')
})

test('unreadableHint: names the way in for the tier, and the swatch either way', () => {
  assert.match(unreadableHint('system'), /系统吸管/)
  assert.match(unreadableHint('shot'), /截图/)
  for (const tier of ['system', 'shot'] as const) {
    assert.match(unreadableHint(tier), /浏览器不允许直接读取/)
    assert.match(unreadableHint(tier), /点色块指定/)
  }
})

test('fitImage: keeps a screenshot as it is, and scales a larger one down to the limit', () => {
  assert.deepEqual(fitImage(800, 500), { width: 800, height: 500 })
  assert.deepEqual(fitImage(5120, 2880, 20_000_000), { width: 5120, height: 2880 }, 'under the limit')
  // A 5K display is 14.7 MP: scaled to the limit, in proportion, whole pixels.
  const big = fitImage(5120, 2880)
  assert.ok(big.width * big.height <= SHOT_MAX_AREA, `${big.width}×${big.height}`)
  assert.ok(Math.abs(big.width / big.height - 16 / 9) < 0.002, `proportion kept: ${big.width}×${big.height}`)
  // Nothing comes out empty, and fractions are floored.
  assert.deepEqual(fitImage(0, 0), { width: 1, height: 1 })
  assert.deepEqual(fitImage(-4, 9.9), { width: 1, height: 9 })
  assert.deepEqual(fitImage(10, 10, 25), { width: 5, height: 5 })
  assert.deepEqual(fitImage(1, 1_000_000, 100), { width: 1, height: 100 })
})

test('imagePoint: the pixel under the pointer, for an image shown scaled and moved', () => {
  // 800×500 shown at half size, 100 px from the left and 80 from the top.
  const natural = { width: 800, height: 500 }
  const shown = { left: 100, top: 80, width: 400, height: 250 }
  assert.deepEqual(imagePoint(natural, shown, { x: 100, y: 80 }), { x: 0, y: 0 })
  assert.deepEqual(imagePoint(natural, shown, { x: 499.9, y: 329.9 }), { x: 799, y: 499 }, 'the last pixel before the edge')
  assert.deepEqual(imagePoint(natural, shown, { x: 300, y: 205 }), { x: 400, y: 250 }, 'the middle')
  // Just outside on every side, and on the far edge, which is the next element's.
  for (const p of [
    { x: 99.9, y: 80 },
    { x: 100, y: 79.9 },
    { x: 500, y: 330 },
    { x: 500, y: 205 },
    { x: 300, y: 330 },
  ]) {
    assert.equal(imagePoint(natural, shown, p), null, JSON.stringify(p))
  }
  // Shown one to one.
  assert.deepEqual(imagePoint({ width: 4, height: 2 }, { left: 0, top: 0, width: 4, height: 2 }, { x: 3, y: 1 }), { x: 3, y: 1 })
  // Not laid out yet.
  assert.equal(imagePoint(natural, { left: 0, top: 0, width: 0, height: 0 }, { x: 0, y: 0 }), null)
})

test('pixelAtIndex: reads the pixels of an image width by width, and nothing outside', () => {
  // Two pixels: opaque red, then half-transparent green.
  const data = [255, 0, 0, 255, 0, 255, 0, 128]
  assert.deepEqual(pixelAtIndex(data, 2, 0, 0), [255, 0, 0, 255])
  assert.deepEqual(pixelAtIndex(data, 2, 1, 0), [0, 255, 0, 128])
  // A second row of two pixels.
  const rows = [...data, 1, 2, 3, 4, 5, 6, 7, 8]
  assert.deepEqual(pixelAtIndex(rows, 2, 0, 1), [1, 2, 3, 4])
  assert.deepEqual(pixelAtIndex(rows, 2, 1, 1), [5, 6, 7, 8])
  // Outside: past the row, past the data, before the start, an empty read.
  assert.equal(pixelAtIndex(data, 2, 2, 0), null)
  assert.equal(pixelAtIndex(data, 2, 0, 1), null)
  assert.equal(pixelAtIndex(rows, 2, 0, 2), null)
  assert.equal(pixelAtIndex(data, 2, -1, 0), null)
  assert.equal(pixelAtIndex(data, 2, 0, -1), null)
  assert.equal(pixelAtIndex([], 1, 0, 0), null)
})

test('imageFileFrom: the first picture of what was pasted or dropped', () => {
  const png = { type: 'image/png' } as File
  const jpg = { type: 'image/jpeg' } as File
  const txt = { type: 'text/plain' } as File
  const unnamed = { type: '', name: 'shot.PNG' } as File
  const notImage = { type: '', name: 'notes.txt' } as File
  const item = (kind: string, type: string, file: File | null = { type } as File) => ({ kind, type, getAsFile: () => file })

  // Pasted: the items first, strings skipped, a picture that cannot be had skipped.
  assert.equal(imageFileFrom({ items: [item('string', 'text/plain'), item('file', 'image/png', png)] }), png)
  assert.equal(imageFileFrom({ items: [item('file', 'image/png', null), item('file', 'image/jpeg', jpg)] }), jpg)
  assert.equal(imageFileFrom({ items: [item('string', 'text/plain')] }), null, 'only text was pasted')
  assert.equal(imageFileFrom({ items: [item('file', 'text/plain', txt)] }), null, 'a file that is not a picture')
  assert.equal(imageFileFrom({ items: [item('file', '', null)] }), null, 'a typeless item that cannot be had')
  // An older browser: only the files.
  assert.equal(imageFileFrom({ items: null, files: [txt, jpg] }), jpg)
  assert.equal(imageFileFrom({ files: [png] }), png)
  assert.equal(imageFileFrom({ files: [txt] }), null)
  // A picture without a type goes by its name.
  assert.equal(imageFileFrom({ items: [item('file', '', unnamed)] }), unnamed)
  assert.equal(imageFileFrom({ files: [unnamed] }), unnamed)
  assert.equal(imageFileFrom({ files: [notImage] }), null)
  // The items are tried before the files, and nothing is nothing.
  assert.equal(imageFileFrom({ items: [item('file', 'image/png', png)], files: [jpg] }), png)
  assert.equal(imageFileFrom({}), null)
  assert.equal(imageFileFrom(null), null)
  assert.equal(imageFileFrom(undefined), null)
})

test('loupePosition: follows the pointer and clamps within the viewport', () => {
  const size = { width: 190, height: 44 }
  const viewport = { width: 1280, height: 800 }
  assert.deepEqual(loupePosition({ x: 300, y: 200 }, size, viewport), { x: 316, y: 220 })
  assert.deepEqual(loupePosition({ x: 1250, y: 780 }, size, viewport), { x: 1080, y: 746 })
  assert.deepEqual(loupePosition({ x: 50, y: 50 }, size, { width: 150, height: 40 }), { x: 10, y: 10 })
})
