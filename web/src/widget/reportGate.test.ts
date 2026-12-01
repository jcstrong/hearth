import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { WidgetReportInput } from '../lib/types'
import {
  REPORT_THROTTLE_MS,
  decideReport,
  initialGateState,
  parseWidgetReportMessage,
  resolveReportDevice,
  sameReportValues,
  widgetReportKey,
} from './reportGate'

const sample = (overrides: Partial<WidgetReportInput> = {}): WidgetReportInput => ({
  size: 'm',
  device: 'desktop',
  viewport: '1440x900',
  overflow_x: 0,
  overflow_y: 0,
  empty: false,
  ...overrides,
})

test('decideReport: first report of a round sends immediately even inside throttle window', () => {
  const s0 = initialGateState()
  const r0 = sample({ overflow_y: 12 })
  const d0 = decideReport(s0, r0, 10_000, 10_500)
  assert.equal(d0.action, 'send')
  if (d0.action !== 'send') return
  assert.equal(d0.next.roundFirstSent, true)
  assert.deepEqual(d0.next.lastSent, r0)
})

test('decideReport: identical values in the same round are dropped', () => {
  const first = sample({ overflow_y: 12 })
  const d1 = decideReport(initialGateState(), first, undefined, 1_000)
  assert.equal(d1.action, 'send')
  if (d1.action !== 'send') return

  // Viewport change alone does not constitute a different measurement.
  const same = sample({ overflow_y: 12, viewport: '1280x800' })
  assert.equal(sameReportValues(d1.next.lastSent, same), true)
  assert.deepEqual(decideReport(d1.next, same, 1_000, 100_000), { action: 'drop' })
})

test('decideReport: changed values within 60s are deferred, and sent once 60s elapsed', () => {
  const first = sample({ overflow_y: 0 })
  const d1 = decideReport(initialGateState(), first, undefined, 10_000)
  assert.equal(d1.action, 'send')
  if (d1.action !== 'send') return

  const changed = sample({ overflow_y: 24 })
  const d2 = decideReport(d1.next, changed, 10_000, 25_000)
  assert.deepEqual(d2, { action: 'defer', delayMs: REPORT_THROTTLE_MS - 15_000 })

  const d3 = decideReport(d1.next, changed, 10_000, 70_000)
  assert.equal(d3.action, 'send')
  if (d3.action !== 'send') return
  assert.deepEqual(d3.next.lastSent, changed)
})

test('parseWidgetReportMessage: validates type, declared size, and numeric/boolean fields', () => {
  const okMsg = { type: 'hearth:widget-report', size: 'm', device: 'desktop', viewport: '436x212', overflow_x: 0, overflow_y: 12, empty: false }
  assert.deepEqual(parseWidgetReportMessage(okMsg, 'm', ['s', 'm'], 'tablet', '820x1180'), {
    size: 'm',
    device: 'tablet',
    viewport: '820x1180',
    overflow_x: 0,
    overflow_y: 12,
    empty: false,
  })
  // Undeclared size (e.g. phone xl degraded to l when decl only declares xl): skip!
  assert.equal(parseWidgetReportMessage(okMsg, 'l', ['xl'], 'phone', '390x844'), null)
  // Wrong message type or missing/negative fields: ignore.
  assert.equal(parseWidgetReportMessage({ type: 'other' }, 'm', ['m'], 'desktop', '1440x900'), null)
  assert.equal(parseWidgetReportMessage({ ...okMsg, overflow_x: -1 }, 'm', ['m'], 'desktop', '1440x900'), null)
  assert.equal(parseWidgetReportMessage({ ...okMsg, empty: 'false' }, 'm', ['m'], 'desktop', '1440x900'), null)
})

test('resolveReportDevice: preserves 3-tier device class', () => {
  assert.equal(resolveReportDevice('tablet'), 'tablet')
  assert.equal(resolveReportDevice('phone'), 'phone')
  assert.equal(resolveReportDevice(undefined, 'tablet'), 'tablet')
  assert.equal(resolveReportDevice(undefined, 'unknown'), 'desktop')
})

test('decideReport: recovery from empty or overflow bypasses 60s throttle immediately', () => {
  const emptyFirst = sample({ empty: true })
  const d1 = decideReport(initialGateState(), emptyFirst, undefined, 10_000)
  assert.equal(d1.action, 'send')
  if (d1.action !== 'send') return

  const recovered = sample({ empty: false })
  const d2 = decideReport(d1.next, recovered, 10_000, 10_150)
  assert.equal(d2.action, 'send')
  if (d2.action !== 'send') return
  assert.deepEqual(d2.next.lastSent, recovered)

  const overflowFirst = sample({ overflow_y: 16 })
  const d3 = decideReport(initialGateState(), overflowFirst, undefined, 20_000)
  assert.equal(d3.action, 'send')
  if (d3.action !== 'send') return

  const cleared = sample({ overflow_y: 0 })
  const d4 = decideReport(d3.next, cleared, 20_000, 20_500)
  assert.equal(d4.action, 'send')
})

test('widgetReportKey: separates sizes so preview/resize does not clobber another size throttle', () => {
  assert.notEqual(widgetReportKey('system', 'overview', 'l'), widgetReportKey('system', 'overview', 'xl'))
})
