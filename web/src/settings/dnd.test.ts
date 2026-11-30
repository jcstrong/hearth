import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { DndWindow } from '../lib/types'
import {
  DND_MAX_WINDOWS,
  activeWindow,
  crossesMidnight,
  dndShape,
  findIdentical,
  minutesOfDay,
  multiDnd,
  sameWindow,
  singleDnd,
  toWindows,
  validWindow,
  windowsProblem,
} from './dnd'

const w = (start: string, end: string): DndWindow => ({ start, end })

test('dndShape: the single shape has start and end, the multi shape a windows array', () => {
  assert.equal(dndShape({ enabled: true, start: '00:30', end: '07:30' }), 'single')
  assert.equal(dndShape({ enabled: false, start: '', end: '' }), 'single', 'even an empty one: it is the single shape')
  assert.equal(dndShape({ enabled: true, windows: [w('00:30', '07:30')] }), 'multi')
  assert.equal(dndShape({ enabled: true, windows: [] }), 'multi', 'an empty list is still the multi shape')
  // Both: a server that keeps several windows answers with them; start / end are then leftovers.
  assert.equal(dndShape({ enabled: true, start: '00:30', end: '07:30', windows: [w('01:00', '02:00')] }), 'multi')
  assert.equal(dndShape({ enabled: true }), null)
  assert.equal(dndShape({ enabled: true, start: '00:30' }), null)
  assert.equal(dndShape({ windows: 'nope' }), null)
  assert.equal(dndShape(null), null)
  assert.equal(dndShape([]), null)
  assert.equal(dndShape('x'), null)
})

test('toWindows: one window out of the single shape, the list out of the multi shape', () => {
  assert.deepEqual(toWindows({ enabled: true, start: '00:30', end: '07:30' }), [w('00:30', '07:30')])
  assert.deepEqual(toWindows({ enabled: true, windows: [w('00:30', '07:30'), w('22:00', '23:00')] }), [
    w('00:30', '07:30'),
    w('22:00', '23:00'),
  ])
})

test('singleDnd and multiDnd build the two shapes', () => {
  assert.deepEqual(singleDnd(true, w('01:00', '02:00')), { enabled: true, start: '01:00', end: '02:00' })
  assert.deepEqual(multiDnd(false, [w('01:00', '02:00')]), { enabled: false, windows: [w('01:00', '02:00')] })
  // Copies, so that editing the list afterwards does not change what was built.
  const list = [w('01:00', '02:00')]
  const built = multiDnd(true, list)
  list[0].start = '09:00'
  assert.deepEqual(built.windows, [w('01:00', '02:00')])
})

test('validWindow: both times have to be HH:MM', () => {
  assert.ok(validWindow(w('00:00', '23:59')))
  assert.ok(validWindow(w('22:00', '05:00')), 'past midnight is a valid window')
  assert.ok(!validWindow(w('', '07:00')))
  assert.ok(!validWindow(w('7:00', '07:30')))
  assert.ok(!validWindow(w('24:00', '07:30')))
  assert.ok(!validWindow({ start: '07:00' }))
  assert.ok(!validWindow(null))
  assert.ok(!validWindow(undefined))
})

test('crossesMidnight and minutesOfDay', () => {
  assert.equal(crossesMidnight(w('22:30', '05:00')), true)
  assert.equal(crossesMidnight(w('00:30', '07:30')), false)
  assert.equal(crossesMidnight(w('08:00', '08:00')), true, 'start equals end counts as past midnight')
  assert.equal(minutesOfDay('00:00'), 0)
  assert.equal(minutesOfDay('09:05'), 545)
  assert.equal(minutesOfDay('23:59'), 1439)
})

test('activeWindow: the window that covers the moment, past midnight included', () => {
  const night = w('22:30', '05:00')
  assert.equal(activeWindow([night], minutesOfDay('23:00')), night)
  assert.equal(activeWindow([night], minutesOfDay('03:00')), night)
  assert.equal(activeWindow([night], minutesOfDay('22:30')), night, 'from its start')
  assert.equal(activeWindow([night], minutesOfDay('05:00')), null, 'not any more at its end')
  assert.equal(activeWindow([night], minutesOfDay('12:00')), null)
  const day = w('09:00', '17:00')
  assert.equal(activeWindow([day], minutesOfDay('09:00')), day)
  assert.equal(activeWindow([day], minutesOfDay('16:59')), day)
  assert.equal(activeWindow([day], minutesOfDay('17:00')), null)
  // Several: the first one that covers the moment; a window that is not filled in is skipped.
  const list = [w('', ''), day, night]
  assert.equal(activeWindow(list, minutesOfDay('13:00')), day)
  assert.equal(activeWindow(list, minutesOfDay('02:00')), night)
  // A window whose start equals its end never applies, as on the server.
  assert.equal(activeWindow([w('08:00', '08:00')], minutesOfDay('03:00')), null)
  assert.equal(activeWindow([w('08:00', '08:00')], minutesOfDay('08:00')), null)
  assert.equal(activeWindow([w('08:00', '08:00')], minutesOfDay('07:59')), null)
  assert.equal(activeWindow([], 0), null)
})

test('sameWindow and findIdentical: exactly the same start and end, overlaps are fine', () => {
  assert.ok(sameWindow(w('01:00', '02:00'), w('01:00', '02:00')))
  assert.ok(!sameWindow(w('01:00', '02:00'), w('01:00', '03:00')))
  assert.ok(!sameWindow(w('01:00', '02:00'), w('01:30', '02:00')))
  assert.deepEqual(findIdentical([w('01:00', '03:00'), w('02:00', '04:00')]), null, 'overlapping is allowed')
  assert.deepEqual(findIdentical([w('01:00', '03:00'), w('02:00', '04:00'), w('03:00', '04:00')]), null, 'one inside another is allowed')
  assert.deepEqual(findIdentical([w('01:00', '02:00'), w('05:00', '06:00'), w('01:00', '02:00')]), [0, 2])
  assert.deepEqual(findIdentical([w('22:00', '05:00'), w('22:00', '05:00')]), [0, 1])
  assert.deepEqual(findIdentical([w('', ''), w('', '')]), null, 'two blank ones are not "the same", they are unfinished')
  assert.deepEqual(findIdentical([]), null)
})

test('windowsProblem: what keeps a list from being saved', () => {
  assert.equal(windowsProblem([w('00:30', '07:30')]), null)
  assert.equal(windowsProblem([w('00:30', '07:30'), w('06:00', '08:00'), w('22:00', '05:00')]), null, 'overlaps and a past-midnight one are fine')
  assert.equal(windowsProblem([]), '至少留一个时段，或者关掉免打扰')
  assert.equal(windowsProblem([w('00:30', ''), w('09:00', '10:00')]), '第 1 个时段还缺开始或结束时间')
  assert.equal(windowsProblem([w('00:30', '07:30'), { start: '', end: '' }]), '第 2 个时段还缺开始或结束时间')
  assert.equal(windowsProblem([w('00:30', '07:30'), w('09:00', '10:00'), w('00:30', '07:30')]), '有两个时段完全相同，请改掉其中一个或者删掉它')
  assert.equal(DND_MAX_WINDOWS, 12)
})
