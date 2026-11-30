import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// The do-not-disturb routes of the mock against the fixture Go's contract
// test checks the real handler with; the rules file is shared too. The
// server keeps one shape, the list, takes the single window of an older
// client as a list of one, and checks a list before it stores it; the mock
// does the same, and can be staged to answer like the older server with one
// window, for the page's sake.
import dndFixture from '../../../internal/api/testdata/contract/dnd.json'
import optional from '../../../internal/api/testdata/contract/optional.json'
import { mockRequest, reset, stageDndShape } from '../lib/mock'
import { compareShape, type ShapeRules } from '../lib/shape'
import type { DndState, DndWindow } from '../lib/types'
import { DND_MAX_WINDOWS, dndShape } from './dnd'

const RULES = optional as Record<string, ShapeRules>
const w = (start: string, end: string): DndWindow => ({ start, end })
const NIGHT = w('22:30', '05:00')
const NOON = w('12:00', '13:00')
const MULTI: DndState = { enabled: true, windows: [NIGHT, NOON], silenced_count: 0 }

beforeEach(() => reset())

async function get(): Promise<DndState> {
  const r = await mockRequest('GET', '/api/notify/dnd')
  assert.equal(r.status, 200, `GET /api/notify/dnd: ${JSON.stringify(r.body)}`)
  return r.body as DndState
}

const put = (body: unknown): Promise<{ status: number; body: unknown }> => mockRequest('PUT', '/api/notify/dnd', body)

/** PUTs `body`, which is refused as an invalid argument; what was saved before is still what GET answers. */
async function refused(name: string, body: unknown, keep: unknown): Promise<void> {
  const r = await put(body)
  assert.equal(r.status, 400, `${name}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  assert.equal((r.body as { code?: string }).code, 'invalid_argument', name)
  assert.deepEqual(await get(), keep, `${name}: what was saved before is unchanged`)
}

test('dnd mock: the default answer is the list, as the server answers, and it has the shape of dnd.json', async () => {
  const d = await get()
  assert.equal(dndShape(d), 'multi')
  assert.deepEqual(d, dndFixture)
  assert.deepEqual(compareShape(dndFixture, d, RULES['dnd.json']), [])
})

test('dnd mock: several windows are stored as sent and read back in their order, one of them past midnight', async () => {
  const r = await put(MULTI)
  assert.ok(r.status >= 200 && r.status < 300, JSON.stringify(r.body))
  assert.deepEqual(r.body, MULTI)
  assert.deepEqual(await get(), MULTI)
  assert.deepEqual(compareShape(dndFixture, await get(), RULES['dnd.json']), [])
})

test('dnd mock: the single window of an older client is taken, and answered, as a list of one', async () => {
  const r = await put({ enabled: false, start: '01:15', end: '02:45' })
  assert.ok(r.status >= 200 && r.status < 300, JSON.stringify(r.body))
  const one: DndState = { enabled: false, windows: [w('01:15', '02:45')], silenced_count: 0 }
  assert.deepEqual(r.body, one)
  assert.equal(dndShape(await get()), 'multi', 'still the list after a GET')
  assert.deepEqual(await get(), one, 'what was just saved')
})

test('dnd mock: staged as the older server, the single shape is answered, and stored, as the single shape with what was sent', async () => {
  stageDndShape('single')
  assert.deepEqual(await get(), { enabled: true, start: '00:30', end: '07:30' })
  const sent: DndState = { enabled: false, start: '01:15', end: '02:45' }
  const r = await put(sent)
  assert.ok(r.status >= 200 && r.status < 300, JSON.stringify(r.body))
  assert.equal(dndShape(r.body as DndState), 'single')
  assert.deepEqual(r.body, sent)
  assert.deepEqual(await get(), sent, 'what was just saved')
  // Back to the server's shape: what was stored is the list it always was.
  stageDndShape('multi')
  assert.deepEqual(await get(), { enabled: false, windows: [w('01:15', '02:45')], silenced_count: 0 })
})

test('dnd mock: two windows that are exactly the same are refused, and what was saved stays', async () => {
  await put(MULTI)
  await refused('a third window repeats the first', { enabled: true, windows: [NIGHT, NOON, NIGHT] }, MULTI)
  await refused('two windows alike, switched off', { enabled: false, windows: [NIGHT, NIGHT] }, MULTI)
})

test('dnd mock: more windows than the server keeps are refused', async () => {
  await put(MULTI)
  const tooMany = Array.from({ length: DND_MAX_WINDOWS + 1 }, (_, i) => w(`${String(i).padStart(2, '0')}:00`, '23:00'))
  await refused(`${DND_MAX_WINDOWS + 1} windows`, { enabled: true, windows: tooMany }, MULTI)
  const r = await put({ enabled: true, windows: tooMany.slice(0, DND_MAX_WINDOWS) })
  assert.ok(r.status >= 200 && r.status < 300, `${DND_MAX_WINDOWS} windows are kept: ${JSON.stringify(r.body)}`)
})

test('dnd mock: a window without a time is refused', async () => {
  await put(MULTI)
  await refused('no end', { enabled: true, windows: [NIGHT, { start: '12:00', end: '' }] }, MULTI)
  await refused('no start', { enabled: true, windows: [{ start: '', end: '05:00' }] }, MULTI)
  await refused('a time that is not HH:MM', { enabled: true, windows: [{ start: '7:00', end: '08:00' }] }, MULTI)
  await refused('the single shape without an end', { enabled: true, start: '22:30', end: '' }, MULTI)
})

test('dnd mock: an empty list is refused, switched on or off', async () => {
  await put(MULTI)
  await refused('empty list', { enabled: true, windows: [] }, MULTI)
  await refused('empty list, switched off', { enabled: false, windows: [] }, MULTI)
})

test('dnd mock: a body that is neither shape is refused', async () => {
  const start = await get()
  await refused('only the switch', { enabled: true }, start)
  await refused('an empty body', {}, start)
  await refused('windows that are not a list', { enabled: true, windows: '09:00-17:00' }, start)
  await refused('a switch that is not a boolean', { enabled: 'yes', start: '09:00', end: '17:00' }, start)
  await refused('both spellings at once', { enabled: true, windows: [NIGHT], start: '09:00', end: '17:00' }, start)
})
