import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// The notification routes of the mock for what the server gained: what each
// Bark device and each app was sent, a test push to one device, the way and
// the device a failed delivery went by, and what reset() clears.
import devicesFixture from '../../../internal/api/testdata/contract/bark_devices.json'
import optional from '../../../internal/api/testdata/contract/optional.json'
import { mockRequest, reset } from './mock'
import { compareShape, type ShapeRules } from './shape'
import type { BarkDevice, HomeApp, NetworkState, PushInfo, RecentNotifications } from './types'

const RULES = optional as Record<string, ShapeRules>
// A subscription the mock takes as the browser's; the keys need only be there.
const KEYS = { p256dh: 'BExampleKeyThatIsLongEnoughToLookLikeAPointOnTheCurve-0123456789abcdef', auth: 'example-auth-secret' }
const ENDPOINT = 'https://push.example.com/sub/abc123'

beforeEach(() => reset())

async function ok<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await mockRequest(method, path, body)
  assert.ok(r.status >= 200 && r.status < 300, `${method} ${path}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  return r.body as T
}

const devices = async (): Promise<BarkDevice[]> => ok<BarkDevice[]>('GET', '/api/notify/devices')
const recent = async (): Promise<RecentNotifications> => ok<RecentNotifications>('GET', '/api/notifications/recent')
const apps = async (): Promise<HomeApp[]> => ok<HomeApp[]>('GET', '/api/ui/apps')
const network = async (): Promise<NetworkState> => ok<NetworkState>('GET', '/api/network')

test('mock devices: each Bark device with how much it was sent in the last seven days and when, in the shape of bark_devices.json', async () => {
  const list = await devices()
  assert.deepEqual(compareShape(devicesFixture, list, RULES['bark_devices.json']), [])
  assert.equal(list[0].name, 'iphone')
  assert.equal(list[0].sent_7d, 4, 'four of the seed reached a device in the last seven days')
  const r = await recent()
  const newest = r.items.find((n) => n.title === '磁盘空间不足')
  assert.equal(list[0].last_at, newest?.created_at, 'the moment of the newest one that was delivered')
})

test('mock apps: each app with its count of the last seven days and its newest moment; neither for one that never notified', async () => {
  const byId = new Map((await apps()).map((a) => [a.id, a]))
  assert.equal(byId.get('qbittorrent')?.notify_7d, 2)
  assert.equal(byId.get('uptime-kuma')?.notify_7d, 1)
  const r = await recent()
  const newestOf = (id: string): number => Math.max(...r.items.filter((n) => n.app_id === id).map((n) => n.created_at))
  assert.equal(byId.get('qbittorrent')?.notify_last_at, newestOf('qbittorrent'))
  assert.equal('notify_7d' in (byId.get('github') ?? {}), false, 'an app without notifications carries neither field')
  assert.equal('notify_last_at' in (byId.get('github') ?? {}), false)
})

test('mock recent: the last failure names the way and the device', async () => {
  const r = await recent()
  assert.deepEqual(r.outlet.last_failure, { at: r.items[0].created_at, error: 'bark: HTTP 500', outlet: 'bark', device: 'iphone' })
})

test('mock: a test push goes to one Bark device on its own, or to every outlet there is', async () => {
  await ok('POST', '/api/notify/devices', { name: 'tablet', key: 'TABLETKEY123456' })
  assert.deepEqual(await ok('POST', '/api/notify/devices/tablet/test'), [{ device: 'tablet', status: 'ok', attempts: 1 }])
  assert.deepEqual(await ok('POST', '/api/notify/devices/test'), [
    { device: 'iphone', status: 'ok', attempts: 1 },
    { device: 'tablet', status: 'ok', attempts: 1 },
  ])
  const unknown = await mockRequest('POST', '/api/notify/devices/watch/test')
  assert.equal(unknown.status, 404)
  assert.equal((unknown.body as { code: string }).code, 'not_found')
  // Nothing of it counts as sent, and nothing of it is in the history.
  assert.deepEqual((await devices()).map((d) => d.sent_7d), [4, 0])
  assert.equal((await recent()).items.length, 6)
})

test('mock: with only a Web Push subscription, a test notification is delivered and not marked as not pushed', async () => {
  await ok('DELETE', '/api/notify/devices/iphone')
  await ok('POST', '/api/notify/push', { endpoint: ENDPOINT, keys: KEYS, name: 'tablet browser' })
  const res = await ok<{ deliveries: { device: string; status: string }[] }>('POST', '/api/apps/qbittorrent/notify-test')
  assert.deepEqual(res.deliveries, [{ device: 'tablet browser', status: 'ok', attempts: 1 }])
  const r = await recent()
  assert.equal(r.items[0].title, '测试通知')
  assert.equal(r.items[0].delivery, 'delivered', "the bell reads this as pushed, not as 「未推送」")
  assert.equal(r.outlet.configured, true)
})

test('mock: with nothing to deliver to, a test notification says so', async () => {
  await ok('DELETE', '/api/notify/devices/iphone')
  const r = await mockRequest('POST', '/api/apps/qbittorrent/notify-test')
  assert.equal(r.status, 503)
  assert.equal((r.body as { code: string }).code, 'no_outlet_configured')
})

test('mock: reset() clears the Web Push subscriptions and the push proxy with the rest', async () => {
  await ok('POST', '/api/notify/push', { endpoint: ENDPOINT, keys: KEYS, name: 'tablet browser' })
  await ok('POST', '/api/notify/push', { proxy: 'http://192.168.1.2:8080' })
  reset()
  const info = await ok<PushInfo>('GET', '/api/notify/push')
  assert.deepEqual(info.subscriptions, [])
  assert.deepEqual(info.proxy, { configured: false })
})

test('mock: taking an app off the tailnet forgets its address, shows it as left out, and it can be put back', async () => {
  const stateOf = async (id: string): Promise<string | undefined> => (await network()).apps.find((a) => a.id === id)?.remote.state
  assert.equal(await stateOf('daily'), 'exposed')
  assert.ok((await apps()).find((a) => a.id === 'daily')?.remote_url, 'the seed puts the static page on the tailnet')
  const app = await ok<HomeApp>('DELETE', '/api/apps/daily/expose')
  assert.equal('remote_url' in app, false, 'no tailnet address any more')
  assert.equal(await stateOf('daily'), 'no_expose')
  // Nothing left to take away, and nothing that is Hearth's to take.
  const again = await mockRequest('DELETE', '/api/apps/daily/expose')
  assert.equal(again.status, 404)
  assert.equal((again.body as { code: string }).code, 'not_exposed')
  const builtin = await mockRequest('DELETE', '/api/apps/system/expose')
  assert.equal(builtin.status, 409)
  assert.equal((builtin.body as { code: string }).code, 'not_exposable')
  // Put back on request, on the port the app has.
  const back = await ok<HomeApp>('POST', '/api/apps/daily/expose')
  assert.match(back.remote_url ?? '', /^https:\/\/[a-z0-9.-]+:17800\/$/)
  assert.equal(await stateOf('daily'), 'exposed')
})

test('mock: quiet hours count what waits for the summary, and the one the seed lowered was summarised already', async () => {
  const d = await ok<{ enabled: boolean; silenced_count?: number; windows: { start: string; end: string }[] }>('GET', '/api/notify/dnd')
  assert.deepEqual(d.windows, [{ start: '00:30', end: '07:30' }])
  assert.equal(d.silenced_count, 0)
})
