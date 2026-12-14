import { beforeEach, describe, test } from 'node:test'
import assert from 'node:assert/strict'
import {
  frameKey,
  getFrameState,
  recordFrameLoaded,
  reloadAppWidgets,
  reloadWidget,
  resetFrameState,
  subscribeFrames,
} from './frameState'

describe('frameState', () => {
  beforeEach(() => {
    resetFrameState()
  })

  test('returns a stable empty snapshot before any load or reload', () => {
    const key = frameKey('weather', 'region-m', 'm')
    const a = getFrameState(key)
    const b = getFrameState(key)
    assert.strictEqual(a, b)
    assert.deepEqual(a, { reloads: 0 })
  })

  test('recordFrameLoaded updates loadedAt and preserves snapshot reference until changed', () => {
    const key = frameKey('weather', 'region-m', 'm')
    recordFrameLoaded('weather', 'region-m', 'm', 1_000)
    const first = getFrameState(key)
    assert.deepEqual(first, { loadedAt: 1_000, reloads: 0 })
    assert.strictEqual(getFrameState(key), first)

    recordFrameLoaded('weather', 'region-m', 'm', 2_500)
    const second = getFrameState(key)
    assert.notStrictEqual(second, first)
    assert.deepEqual(second, { loadedAt: 2_500, reloads: 0 })
  })

  test('reloadWidget increments reloads even before first load and only for matching widget', () => {
    const kM = frameKey('weather', 'region-m', 'm')
    const kL = frameKey('weather', 'region-m', 'l')
    const kOther = frameKey('weather', 'region-xl', 'xl')
    const kAnotherApp = frameKey('nas', 'region-m', 'm')

    reloadWidget('weather', 'region-m')
    assert.equal(getFrameState(kM).reloads, 1)
    assert.equal(getFrameState(kL).reloads, 1)
    assert.equal(getFrameState(kOther).reloads, 0)
    assert.equal(getFrameState(kAnotherApp).reloads, 0)
  })

  test('reloadAppWidgets increments reloads across all widgets and sizes of that app only', () => {
    const kM = frameKey('weather', 'region-m', 'm')
    const kXL = frameKey('weather', 'region-xl', 'xl')
    const kPage = frameKey('weather', 'status', 'l')
    const kOtherApp = frameKey('nas', 'status', 'm')

    recordFrameLoaded('weather', 'region-m', 'm', 5_000)
    recordFrameLoaded('nas', 'status', 'm', 6_000)
    const otherBefore = getFrameState(kOtherApp)

    let calls = 0
    const unsub = subscribeFrames(() => calls++)
    reloadAppWidgets('weather')
    unsub()

    assert.equal(calls, 1)
    assert.deepEqual(getFrameState(kM), { loadedAt: 5_000, reloads: 1 })
    assert.deepEqual(getFrameState(kXL), { loadedAt: undefined, reloads: 1 })
    assert.deepEqual(getFrameState(kPage), { loadedAt: undefined, reloads: 1 })
    assert.strictEqual(getFrameState(kOtherApp), otherBefore)
    assert.equal(getFrameState(kOtherApp).reloads, 0)
  })

  test('reloadWidget and reloadAppWidgets accumulate monotonically', () => {
    const key = frameKey('weather', 'region-m', 'm')
    reloadWidget('weather', 'region-m')
    reloadAppWidgets('weather')
    reloadWidget('weather', 'region-m')
    assert.equal(getFrameState(key).reloads, 3)
  })
})
