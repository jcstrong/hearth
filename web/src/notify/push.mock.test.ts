import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// The Web Push routes of the mock against the fixtures Go's contract test
// checks the real handlers with; the rules file is shared too.
import pushFixture from '../../../internal/api/testdata/contract/push.json'
import pushTestFixture from '../../../internal/api/testdata/contract/push.test.json'
import rulesFile from '../../../internal/api/testdata/contract/push.rules.json'
import { mockRequest, reset } from '../lib/mock'
import { resetPush } from '../lib/mock-push-routes'
import { compareShape, type ShapeRules } from '../lib/shape'
import type { PushInfo, PushSave } from '../lib/types'

const RULES = rulesFile as Record<string, ShapeRules>
const KEYS = { p256dh: 'BLL1uYIemBaxLNRZ07l9LPCB_VfDdpCVpBYvgVbWrp0xbfHTHPZOrCWKCdxXpwHqcfO9zwIFgsrLPyi7AH7_8I', auth: 'x3nGKoRrbnuP7TfKVbACJA' }
const APPLE = 'https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765'
const FCM = 'https://fcm.googleapis.com/fcm/send/e3MDsXYZ-abcdefghijklmnop'

beforeEach(() => {
  reset()
  resetPush()
})

async function post(body: PushSave): Promise<{ status: number; info: PushInfo }> {
  const r = await mockRequest('POST', '/api/notify/push', body)
  assert.ok(r.status < 300, `${JSON.stringify(body)}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  return { status: r.status, info: r.body as PushInfo }
}

const subscribe = (endpoint: string, extra: Partial<PushSave> = {}) => post({ endpoint, keys: KEYS, name: '设备', ...extra })

test('contract: mock matches push.json for the list and for every write', async () => {
  await subscribe(APPLE, { name: 'My iPhone', client: 'iPhone · 添加到主屏幕', user_agent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X)' })
  await subscribe(FCM, { name: 'Chrome · macOS' })
  await post({ proxy: 'http://user:secret@192.168.1.2:7890' })
  const got = await mockRequest('GET', '/api/notify/push')
  assert.equal(got.status, 200)
  assert.deepEqual(compareShape(pushFixture, got.body, RULES['push.json']), [], 'GET')
  const renamed = await post({ id: (got.body as PushInfo).subscriptions[1].id, name: '客厅 iPad' })
  assert.deepEqual(compareShape(pushFixture, renamed.info, RULES['push.json']), [], 'rename')
  const refreshed = await subscribe(APPLE)
  assert.deepEqual(compareShape(pushFixture, refreshed.info, RULES['push.json']), [], 'refresh')
  const proxy = await post({ proxy: '' })
  assert.deepEqual(compareShape(pushFixture, proxy.info, RULES['push.json']), [], 'proxy cleared')
})

test('contract: mock matches push.test.json', async () => {
  await subscribe(APPLE)
  await subscribe(FCM)
  const got = await mockRequest('POST', '/api/notify/push/test')
  assert.equal(got.status, 200)
  assert.deepEqual(compareShape(pushTestFixture, got.body, RULES['push.test.json']), [])
})

test('mock push: an empty state is a key to subscribe with, no subscriptions and no proxy', async () => {
  const got = await mockRequest('GET', '/api/notify/push')
  assert.equal(got.status, 200)
  const info = got.body as PushInfo
  assert.equal(info.public_key.length, 87)
  assert.deepEqual(info.subscriptions, [])
  assert.deepEqual(info.proxy, { configured: false })
})

test('mock push: a subscription is added, refreshed, moved and renamed as on the server, and its endpoint never shows', async () => {
  const first = await subscribe(APPLE, { name: 'My iPhone', client: 'iPhone · 添加到主屏幕' })
  assert.equal(first.status, 201, 'added')
  const [a] = first.info.subscriptions
  assert.equal(a.name, 'My iPhone')
  assert.equal(a.endpoint_hint, 'web.push.apple.com/…8765')
  assert.equal(a.client, 'iPhone · 添加到主屏幕')
  assert.ok(a.created_at > 0 && a.last_ok_at === undefined && a.last_error === undefined)
  for (const secret of [APPLE, 'QH4hGTestWaaUJT2Q6xt-98765', KEYS.p256dh, KEYS.auth]) {
    assert.ok(!JSON.stringify(first.info).includes(secret), `the response carries ${secret}`)
  }

  const again = await subscribe(APPLE, { name: 'jun 的 iPhone', client: 'iPhone · 添加到主屏幕' })
  assert.equal(again.status, 200, 'the same endpoint is a refresh')
  assert.equal(again.info.subscriptions.length, 1)
  assert.equal(again.info.subscriptions[0].id, a.id)
  assert.equal(again.info.subscriptions[0].name, 'jun 的 iPhone')

  // The same device with a new subscription keeps its row and its name.
  const moved = await subscribe(FCM, { name: 'nothing to see', replace_endpoint: APPLE, user_agent: 'Mozilla/5.0 (New)' })
  assert.equal(moved.status, 200)
  const [m] = moved.info.subscriptions
  assert.equal(m.id, a.id)
  assert.equal(m.name, 'jun 的 iPhone', 'the name of the row is kept')
  assert.equal(m.endpoint_hint, 'fcm.googleapis.com/…mnop')
  assert.equal(m.user_agent, 'Mozilla/5.0 (New)')
  assert.equal(m.client, 'iPhone · 添加到主屏幕', 'and how the device subscribed')
  assert.ok(!JSON.stringify(moved.info).includes(FCM))

  const renamed = await post({ id: a.id, name: '  客厅 iPad  ' })
  assert.equal(renamed.status, 200)
  assert.equal(renamed.info.subscriptions[0].name, '客厅 iPad')

  // The newest comes first.
  await subscribe(APPLE, { name: 'another phone' })
  const list = (await mockRequest('GET', '/api/notify/push')).body as PushInfo
  assert.deepEqual(
    list.subscriptions.map((s) => s.name),
    ['another phone', '客厅 iPad'],
  )
})

test('mock push: removing, and what is refused', async () => {
  const { info } = await subscribe(APPLE)
  const id = info.subscriptions[0].id
  const cases: { name: string; body: PushSave; status: number; code: string }[] = [
    { name: 'no scheme', body: { endpoint: 'push.example/x', keys: KEYS }, status: 400, code: 'invalid_argument' },
    { name: 'not http(s)', body: { endpoint: 'ftp://push.example/x', keys: KEYS }, status: 400, code: 'invalid_argument' },
    { name: 'no keys', body: { endpoint: APPLE }, status: 400, code: 'invalid_argument' },
    { name: 'name too long', body: { endpoint: FCM, keys: KEYS, name: '名'.repeat(65) }, status: 400, code: 'invalid_argument' },
    { name: 'rename of nobody', body: { id: 'sub_nope', name: 'x' }, status: 404, code: 'subscription_not_found' },
    { name: 'rename without a name', body: { id }, status: 400, code: 'invalid_argument' },
    { name: 'proxy that is not an address', body: { proxy: 'ftp://x:1' }, status: 400, code: 'invalid_argument' },
    { name: 'proxy with a path', body: { proxy: 'http://127.0.0.1:7890/path' }, status: 400, code: 'invalid_argument' },
    { name: 'two things at once', body: { endpoint: FCM, keys: KEYS, proxy: 'http://127.0.0.1:7890' }, status: 400, code: 'invalid_argument' },
    { name: 'nothing', body: {}, status: 400, code: 'invalid_argument' },
  ]
  for (const c of cases) {
    const r = await mockRequest('POST', '/api/notify/push', c.body)
    assert.equal(r.status, c.status, c.name)
    assert.equal((r.body as { code?: string }).code, c.code, c.name)
    assert.ok(typeof (r.body as { fix_hint?: string }).fix_hint === 'string' && (r.body as { fix_hint: string }).fix_hint.length > 0, `${c.name}: a fix hint`)
  }
  const removed = await mockRequest('DELETE', `/api/notify/push/${id}`)
  assert.equal(removed.status, 200)
  assert.deepEqual(removed.body, {})
  const twice = await mockRequest('DELETE', `/api/notify/push/${id}`)
  assert.equal(twice.status, 404)
  assert.equal((twice.body as { code: string }).code, 'subscription_not_found')
})

test('mock push: the proxy is shown masked and can be cleared', async () => {
  const set = await post({ proxy: 'http://user:s3cret@192.168.1.2:7890' })
  assert.deepEqual(set.info.proxy, { configured: true, masked: 'http://***@192.168.1.2:7890' })
  assert.ok(!JSON.stringify(set.info).includes('s3cret'))
  assert.deepEqual((await post({ proxy: 'socks5://127.0.0.1:1080' })).info.proxy, { configured: true, masked: 'socks5://127.0.0.1:1080' })
  assert.deepEqual((await post({ proxy: '' })).info.proxy, { configured: false })
})

test('mock push: test pushes go to one subscription or to all, and are recorded on the subscription only', async () => {
  const none = await mockRequest('POST', '/api/notify/push/test')
  assert.equal(none.status, 503)
  assert.equal((none.body as { code: string }).code, 'no_outlet_configured')
  await subscribe(APPLE, { name: 'My iPhone' })
  const chrome = await subscribe(FCM, { name: 'Chrome · macOS' })
  const chromeID = chrome.info.subscriptions[0].id

  const all = await mockRequest('POST', '/api/notify/push/test')
  assert.equal(all.status, 200)
  assert.deepEqual(
    (all.body as { device: string; status: string }[]).map((d) => d.device),
    ['Chrome · macOS', 'My iPhone'],
  )
  const one = await mockRequest('POST', '/api/notify/push/test', { id: chromeID })
  assert.deepEqual(one.body, [{ device: 'Chrome · macOS', status: 'ok', attempts: 1 }])
  const unknown = await mockRequest('POST', '/api/notify/push/test', { id: 'sub_nope' })
  assert.equal(unknown.status, 404)

  const list = (await mockRequest('GET', '/api/notify/push')).body as PushInfo
  for (const s of list.subscriptions) {
    assert.ok(s.last_ok_at && s.last_ok_at > 0 && !s.last_error, `${s.name} shows when it was last reached`)
  }
  const history = await mockRequest('GET', '/api/notifications/recent')
  assert.deepEqual((history.body as { items: unknown[] }).items.length, 6, 'a test push is not a notification (the six seeded ones are all there are)')
})

test('mock push: with only a Web Push subscription an outlet is configured', async () => {
  reset({ apps: [] })
  // The mock always starts with the Bark device "iphone"; without it and without a subscription there is no outlet.
  await mockRequest('DELETE', '/api/notify/devices/iphone')
  const outlet = async (): Promise<boolean> => ((await mockRequest('GET', '/api/notifications/recent')).body as { outlet: { configured: boolean } }).outlet.configured
  assert.equal(await outlet(), false)
  const { info } = await subscribe(APPLE)
  assert.equal(await outlet(), true)
  await mockRequest('DELETE', `/api/notify/push/${info.subscriptions[0].id}`)
  assert.equal(await outlet(), false)
})
