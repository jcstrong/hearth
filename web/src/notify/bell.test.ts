import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// Bell panel helpers (batch plan §5 A2): the line builders as table-driven
// cases, and the open action against the mock, through the real api.ts.
import { mockRequest, reset } from '../lib/mock'
import type { NotificationItem, RecentNotifications } from '../lib/types'
import { getState, resetState, setUI } from '../state/store'
import { bellWarning, closeBell, isNew, maxId, metaParts, openBell, seenAtOpen } from './bell'

beforeEach(() => {
  resetState()
  reset()
})

const NOW = 1_760_000_000_000
const AGO = NOW - 30_000 // inside a minute: formatTime says 刚刚 regardless of the time zone

const item = (over: Partial<NotificationItem> = {}): NotificationItem => ({
  id: 40,
  app_id: 'jjz',
  app_name: '进京证管家',
  title: '进京证 3 天后到期',
  body: '记得续办',
  level: 'active',
  requested_level: 'active',
  dnd_applied: false,
  muted: false,
  delivery: 'delivered',
  created_at: AGO,
  ...over,
})

// ---- bellWarning ----

const recent = (outlet: RecentNotifications['outlet']): RecentNotifications => ({ items: [], unread: 0, seen_id: 0, outlet })

test('bellWarning: fine, no outlet, last failure — in that order', () => {
  assert.equal(bellWarning(null), null)
  assert.equal(bellWarning(recent({ configured: true })), null)
  // An unconfigured outlet wins over a failure.
  assert.equal(
    bellWarning(recent({ configured: false, last_failure: { at: 1, error: 'x' } })),
    '还没有配置通知出口，通知不会推送到手机',
  )
  assert.equal(
    bellWarning(recent({ configured: true, last_failure: { at: 1, error: 'bark: HTTP 500' } })),
    '最近一次投递失败：bark: HTTP 500',
  )
})

test('bellWarning: a failure the server names the way and the device of says them', async () => {
  assert.equal(
    bellWarning(recent({ configured: true, last_failure: { at: 1, error: 'bark: HTTP 500', outlet: 'bark', device: 'phone' } })),
    '最近一次投递失败（Bark · phone）：bark: HTTP 500',
  )
  assert.equal(
    bellWarning(recent({ configured: true, last_failure: { at: 1, error: 'the push service did not take the push', outlet: 'webpush', device: 'tablet' } })),
    '最近一次投递失败（Web Push · tablet）：the push service did not take the push',
  )
  // What the mock answers for its seed, through the real route.
  const r = await mockRequest('GET', '/api/notifications/recent')
  assert.equal(r.status, 200, JSON.stringify(r.body))
  assert.equal(bellWarning(r.body as RecentNotifications), '最近一次投递失败（Bark · iphone）：bark: HTTP 500')
})

// ---- metaParts ----

test('metaParts: the five marker combinations of §3.2', () => {
  const cases: { name: string; over: Partial<NotificationItem>; text: string; failed: boolean }[] = [
    { name: '送达', over: {}, text: '进京证管家 · 刚刚', failed: false },
    { name: '投递失败', over: { delivery: 'failed' }, text: '进京证管家 · 刚刚 · 投递失败', failed: true },
    { name: '已静音', over: { muted: true, delivery: 'muted' }, text: '进京证管家 · 刚刚 · 已静音', failed: false },
    { name: '免打扰降级', over: { dnd_applied: true }, text: '进京证管家 · 刚刚 · 免打扰降级', failed: false },
    { name: '未推送', over: { delivery: 'none' }, text: '进京证管家 · 刚刚 · 未推送', failed: false },
  ]
  for (const c of cases) {
    const r = metaParts(item(c.over), NOW)
    assert.equal(r.text, c.text, c.name)
    assert.equal(r.failed, c.failed, c.name)
  }
})

test('metaParts: a push waiting for another attempt is marked 重试中, in the place of 投递失败', () => {
  const waiting = item({ delivery: 'pending' })
  assert.equal(metaParts(waiting, NOW).text, '进京证管家 · 刚刚 · 重试中')
  assert.equal(metaParts(waiting, NOW).failed, false, 'nothing is lost yet, so it is not shown as a failure')
  assert.equal(metaParts(item({ delivery: 'pending', dnd_applied: true }), NOW).text, '进京证管家 · 刚刚 · 重试中 · 免打扰降级')
})

test('metaParts: without an app the name is Hearth; a muted row is not 未推送', () => {
  const bare = item({ app_id: undefined, app_name: undefined })
  assert.equal(metaParts(bare, NOW).text, 'Hearth · 刚刚')
  const quiet = item({ muted: true, delivery: 'muted' })
  assert.ok(!metaParts(quiet, NOW).text.includes('未推送'), 'muted rows are not marked 未推送')
  // Failed comes before the other markers, so the coloured span sits after the time.
  const both = item({ delivery: 'failed', dnd_applied: true })
  assert.equal(metaParts(both, NOW).text, '进京证管家 · 刚刚 · 投递失败 · 免打扰降级')
})

// ---- maxId / isNew ----

test('maxId: 0 for an empty list, the largest otherwise', () => {
  assert.equal(maxId([]), 0)
  assert.equal(maxId([item({ id: 42 }), item({ id: 7 }), item({ id: 39 })]), 42)
})

test('isNew: strictly above the seen_id captured at open', () => {
  assert.equal(isNew(40, 39), true)
  assert.equal(isNew(39, 39), false)
  assert.equal(isNew(38, 39), false)
})

// ---- openBell / closeBell against the mock ----

/** Points the real api.ts (global fetch) at the mock's handler, recording the call order. */
function fetchViaMock(): { calls: string[]; restore: () => void } {
  const real = globalThis.fetch
  const calls: string[] = []
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://mock.local')
    const method = (init?.method ?? 'GET').toUpperCase()
    calls.push(`${method} ${url.pathname}`)
    const body = typeof init?.body === 'string' ? (JSON.parse(init.body) as unknown) : undefined
    const r = await mockRequest(method, url.pathname + url.search, body)
    return new Response(JSON.stringify(r.body), { status: r.status, headers: { 'Content-Type': 'application/json' } })
  }) as typeof fetch
  return { calls, restore: () => void (globalThis.fetch = real) }
}

test('openBell: fetches the list first, then marks it seen; unread goes to zero', async () => {
  const f = fetchViaMock()
  try {
    setUI({ menu: { key: 'app:jjz', x: 1, y: 2 } })
    await openBell()
    assert.deepEqual(f.calls, ['GET /api/notifications/recent', 'POST /api/notifications/seen'])
    const s = getState()
    assert.equal(s.ui.bell, true, 'panel open')
    assert.equal(s.ui.menu, null, 'menu closed')
    assert.equal(s.recent?.seen_id, 42, 'seen_id updated from the reply')
    assert.equal(s.unread, 0, 'unread updated from the reply')
    assert.equal(seenAtOpen(), 39, 'the old seen_id was captured for the new markers')
    assert.equal(isNew(42, seenAtOpen()), true, 'the newest row keeps its marker')
    closeBell()
    assert.equal(getState().ui.bell, false)
  } finally {
    f.restore()
  }
})

test('openBell with an empty list shows the panel but never calls markSeen', async () => {
  reset({ apps: [] })
  const f = fetchViaMock()
  try {
    await openBell()
    assert.deepEqual(f.calls, ['GET /api/notifications/recent'])
    assert.equal(getState().ui.bell, true)
    assert.equal(getState().unread, 0)
  } finally {
    f.restore()
  }
})
