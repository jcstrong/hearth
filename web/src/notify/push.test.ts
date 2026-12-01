import { test } from 'node:test'
import assert from 'node:assert/strict'
// Web Push logic (P5.4): which state the settings page shows for a browser,
// the names devices get, and the lines of the subscription list.
import type { PushSubscriptionInfo } from '../lib/types'
import {
  FOLDED,
  ago,
  appleDevice,
  base64UrlToBytes,
  browserName,
  clientLabel,
  deepLinkId,
  deviceName,
  deviceState,
  endpointHint,
  formatPushError,
  homeScreenDevice,
  isTapMessage,
  maskProxy,
  osName,
  otherDevices,
  ownSubscription,
  permissionStep,
  pushBlocker,
  pushFootnote,
  subscriptionMeta,
  subscriptionStatus,
  staleSubscription,
  validName,
  validPushProxy,
  withoutDeepLink,
  type PushEnv,
} from './push'

// User agents as the browsers really send them.
const UA = {
  iPhoneSafari: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1',
  iPadSafari:
    'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15',
  iPadMobileUA:
    'Mozilla/5.0 (iPad; CPU OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1',
  MacSafari: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Safari/605.1.15',
  MacChrome: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  WindowsEdge:
    'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0',
  AndroidChrome: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.6778.135 Mobile Safari/537.36',
  WindowsFirefox: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0',
  ChromeOnIOS: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0.6778.73 Mobile/15E148 Safari/604.1',
  WeChatIOS: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.51(0x18003132) NetType/WIFI Language/zh_CN',
  HarmonyOS:
    'Mozilla/5.0 (Phone; OpenHarmony 5.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/114.0.0.0 Safari/537.36 ArkWeb/4.1.6.1 Mobile HuaweiBrowser/5.0.300',
  ChromeOS: 'Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
  LinuxFirefox: 'Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0',
  AndroidFirefox: 'Mozilla/5.0 (Android 14; Mobile; rv:133.0) Gecko/133.0 Firefox/133.0',
  Unknown: 'SomethingElse/1.0',
} as const

const env = (over: Partial<PushEnv> = {}): PushEnv => ({
  secure: true,
  pushManager: true,
  notification: true,
  permission: 'default',
  userAgent: UA.MacChrome,
  touchPoints: 0,
  ...over,
})

// ---- appleDevice ----

test('appleDevice: an iPad that calls itself a Macintosh is told by its touch points', () => {
  assert.equal(appleDevice(UA.iPhoneSafari, 0), 'iphone')
  assert.equal(appleDevice(UA.ChromeOnIOS, 5), 'iphone')
  assert.equal(appleDevice(UA.iPadSafari, 5), 'ipad')
  assert.equal(appleDevice(UA.iPadMobileUA, 0), 'ipad')
  assert.equal(appleDevice(UA.MacSafari, 0), null, 'a Mac with no touch points')
  assert.equal(appleDevice(UA.MacChrome, 0), null)
  assert.equal(appleDevice(UA.AndroidChrome, 5), null, 'an Android tablet is not an iPad')
})

// ---- browserName / osName / deviceName / clientLabel ----

test('browserName: the real browser behind Chrome-flavoured user agents, and in-app browsers by their host', () => {
  const cases: [string, string][] = [
    [UA.MacChrome, 'Chrome'],
    [UA.WindowsEdge, 'Edge'],
    [UA.ChromeOnIOS, 'Chrome'],
    [UA.WindowsFirefox, 'Firefox'],
    [UA.AndroidFirefox, 'Firefox'],
    [UA.iPhoneSafari, 'Safari'],
    [UA.MacSafari, 'Safari'],
    [UA.WeChatIOS, '微信'],
    [UA.HarmonyOS, '华为浏览器'],
    [UA.Unknown, '浏览器'],
  ]
  for (const [ua, want] of cases) assert.equal(browserName(ua), want, ua.slice(0, 60))
  assert.equal(browserName('Mozilla/5.0 (Linux; Android 10) Chrome/80 OPR/70.0.3728.149'), 'Opera')
  assert.equal(browserName('Mozilla/5.0 (Linux; Android 13) Chrome/120 SamsungBrowser/25.0'), 'Samsung Internet')
})

test('osName: Android and ChromeOS are not Linux, iOS is not macOS', () => {
  const cases: [string, string][] = [
    [UA.iPhoneSafari, 'iOS'],
    [UA.iPadMobileUA, 'iPadOS'],
    [UA.MacSafari, 'macOS'],
    [UA.WindowsEdge, 'Windows'],
    [UA.WindowsFirefox, 'Windows'],
    [UA.AndroidChrome, 'Android'],
    [UA.ChromeOS, 'ChromeOS'],
    [UA.LinuxFirefox, 'Linux'],
    [UA.HarmonyOS, 'HarmonyOS'],
    [UA.Unknown, '未知系统'],
  ]
  for (const [ua, want] of cases) assert.equal(osName(ua), want, ua.slice(0, 60))
})

test('deviceName and clientLabel: browser · system, and how an Apple device subscribed', () => {
  const cases: { name: string; ua: string; touch: number; device: string; client: string }[] = [
    { name: 'Chrome on a Mac', ua: UA.MacChrome, touch: 0, device: 'Chrome · macOS', client: 'Chrome · macOS' },
    { name: 'Safari on an iPad', ua: UA.iPadSafari, touch: 5, device: 'Safari · iPadOS', client: 'iPad · 添加到主屏幕' },
    { name: 'Safari on an iPhone', ua: UA.iPhoneSafari, touch: 5, device: 'Safari · iOS', client: 'iPhone · 添加到主屏幕' },
    { name: 'Edge on Windows', ua: UA.WindowsEdge, touch: 0, device: 'Edge · Windows', client: 'Edge · Windows' },
    { name: 'Chrome on Android', ua: UA.AndroidChrome, touch: 5, device: 'Chrome · Android', client: 'Chrome · Android' },
    { name: 'Firefox on Linux', ua: UA.LinuxFirefox, touch: 0, device: 'Firefox · Linux', client: 'Firefox · Linux' },
    { name: 'the same Safari string on a Mac', ua: UA.iPadSafari, touch: 0, device: 'Safari · macOS', client: 'Safari · macOS' },
  ]
  for (const c of cases) {
    const hints = { userAgent: c.ua, touchPoints: c.touch }
    assert.equal(deviceName(hints), c.device, c.name)
    assert.equal(clientLabel(hints), c.client, c.name)
  }
  assert.equal(homeScreenDevice({ userAgent: UA.iPadSafari, touchPoints: 5 }), 'iPad')
  assert.equal(homeScreenDevice({ userAgent: UA.iPhoneSafari, touchPoints: 5 }), 'iPhone')
})

// ---- pushBlocker / deviceState ----

test('pushBlocker: the first thing that keeps a browser from subscribing', () => {
  assert.equal(pushBlocker(env({ pushManager: false })), 'unsupported')
  assert.equal(pushBlocker(env({ pushManager: false, userAgent: UA.iPhoneSafari, notification: false })), 'unsupported', 'no Push API comes first')
  assert.equal(pushBlocker(env({ notification: false })), 'unsupported', 'no Notification API outside Apple devices')
  assert.equal(pushBlocker(env({ secure: false })), 'http')
  assert.equal(pushBlocker(env({ userAgent: UA.iPhoneSafari, notification: false })), 'ios')
  assert.equal(pushBlocker(env({ userAgent: UA.iPadSafari, touchPoints: 5, notification: false })), 'ios')
  assert.equal(pushBlocker(env({ permission: 'denied' })), 'denied')
  assert.equal(pushBlocker(env()), null)
  assert.equal(pushBlocker(env({ userAgent: UA.iPhoneSafari, permission: 'granted' })), null, 'an app on the home screen can')
  assert.equal(pushBlocker(env({ userAgent: UA.MacSafari, permission: 'unavailable' })), null, 'no answer yet is no refusal')
})

test('deviceState: what the row of this device shows, and pushFootnote the line under the card', () => {
  const own = { id: 'sub_a' } as PushSubscriptionInfo
  assert.equal(deviceState('denied', own, true), 'denied', 'a refusal is shown even with a subscription left over')
  assert.equal(deviceState(null, own, true), 'on')
  assert.equal(deviceState(null, null, true), 'off')
  assert.equal(deviceState(null, null, false), 'first', 'no device anywhere yet')
  assert.equal(pushFootnote('first'), '打开「此设备」后，浏览器会询问是否允许通知；允许后这台设备就能收到推送。')
  assert.equal(pushFootnote('off'), pushFootnote('first'))
  for (const state of ['on', 'ios', 'denied', 'http', 'unsupported'] as const) {
    assert.equal(pushFootnote(state), '每台设备各自开启：在那台设备上打开「设置 › 通知」，打开 Web Push。', state)
  }
  assert.deepEqual(FOLDED.ios, { label: '需添加到主屏幕', why: '要先「添加到主屏幕」，才能开启' })
  assert.deepEqual(FOLDED.denied, { label: '需允许通知', why: '要先在浏览器设置里允许通知，才能开启' })
  assert.equal(FOLDED.http, undefined, 'the http and unsupported guides are shown straight away')
})

test('permissionStep: one line, for the browser at hand', () => {
  assert.deepEqual(permissionStep({ userAgent: UA.iPhoneSafari, touchPoints: 0 }), { where: 'iPhone / iPad', how: '系统设置 › 通知 › Hearth' })
  assert.deepEqual(permissionStep({ userAgent: UA.iPadSafari, touchPoints: 5 }), { where: 'iPhone / iPad', how: '系统设置 › 通知 › Hearth' })
  assert.deepEqual(permissionStep({ userAgent: UA.MacSafari, touchPoints: 0 }), { where: 'Safari', how: '设置 › 网站 › 通知 › Hearth → 允许' })
  assert.deepEqual(permissionStep({ userAgent: UA.MacChrome, touchPoints: 0 }), { where: 'Chrome', how: '点地址栏左侧的锁图标 → 通知 → 允许' })
  assert.deepEqual(permissionStep({ userAgent: UA.WindowsEdge, touchPoints: 0 }), { where: 'Edge', how: '点地址栏左侧的锁图标 → 通知 → 允许' })
  assert.deepEqual(permissionStep({ userAgent: UA.WindowsFirefox, touchPoints: 0 }), { where: 'Firefox', how: '点地址栏左侧的锁图标 → 清除「屏蔽通知」→ 刷新页面' })
  assert.equal(permissionStep({ userAgent: UA.WeChatIOS, touchPoints: 0 }).where, 'iPhone / iPad')
  assert.match(permissionStep({ userAgent: UA.Unknown, touchPoints: 0 }).how, /网站设置/)
})

// ---- the list ----

const NOW = 1_760_000_000_000

const device = (over: Partial<PushSubscriptionInfo> = {}): PushSubscriptionInfo => ({
  id: 'sub_w-iphone',
  name: 'My iPhone',
  client: 'iPhone · 添加到主屏幕',
  user_agent: UA.iPhoneSafari,
  endpoint_hint: 'web.push.apple.com/…8765',
  created_at: NOW - 86_400_000,
  ...over,
})

test('endpointHint is what the server answers, so the page can find its own row', () => {
  assert.equal(endpointHint('https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765'), 'web.push.apple.com/…8765')
  assert.equal(endpointHint('https://fcm.googleapis.com/fcm/send/abc:APA91bH/'), 'fcm.googleapis.com/…91bH')
  assert.equal(endpointHint('http://127.0.0.1:7700/push/abcd'), '127.0.0.1:7700/…abcd')
  assert.equal(endpointHint('nonsense'), '…/…ense')
  const row = device()
  const endpoint = 'https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765'
  assert.equal(ownSubscription([row], { id: null, endpoint })?.id, 'sub_w-iphone', 'found by the hint')
  assert.equal(ownSubscription([row], { id: null, endpoint: 'https://web.push.apple.com/other-4321' }), null, 'the last four characters differ')
  assert.equal(ownSubscription([row], { id: null, endpoint: null }), null)
  assert.equal(ownSubscription([row], { id: null, endpoint: '' }), null)
  assert.equal(ownSubscription([], { id: 'sub_w-iphone', endpoint }), null, 'the server forgot it: a new row is due')

  // Two endpoints of one push service can end alike: the row saved when this
  // browser subscribed tells them apart, as long as it still ends the same way.
  const twin = device({ id: 'sub_other', name: 'another phone' })
  assert.equal(ownSubscription([twin, row], { id: null, endpoint })?.id, 'sub_other', 'by the hint alone the first alike row is taken')
  assert.equal(ownSubscription([twin, row], { id: 'sub_w-iphone', endpoint })?.id, 'sub_w-iphone')
  assert.equal(ownSubscription([twin], { id: 'sub_gone', endpoint })?.id, 'sub_other', 'a saved id whose row is gone falls back to the hint')
})

test('ownSubscription prefers the saved row even where the hint alone would pick another', () => {
  const row = device()
  const twin = device({ id: 'sub_other', name: 'another phone' })
  assert.equal(ownSubscription([twin, row], { id: 'sub_w-iphone', endpoint: 'https://web.push.apple.com/QH4hGTestWaaUJT2Q6xt-98765' })?.id, 'sub_w-iphone')
})

test('subscriptionStatus and ago: delivered how long ago, failed, or never', () => {
  assert.equal(ago(NOW, NOW), '刚刚')
  assert.equal(ago(NOW - 59_000, NOW), '刚刚')
  assert.equal(ago(NOW - 120_000, NOW), '2 分钟前')
  assert.equal(ago(NOW - 3 * 3_600_000, NOW), '3 小时前')
  assert.equal(ago(NOW - 2 * 86_400_000, NOW), '2 天前')
  assert.equal(ago(NOW + 60_000, NOW), '刚刚', 'a clock that runs ahead is no reason to say otherwise')
  assert.deepEqual(subscriptionStatus(device({ last_ok_at: NOW - 120_000 }), NOW), { text: '2 分钟前送达', bad: false })
  assert.deepEqual(subscriptionStatus(device({ last_ok_at: NOW - 5_000 }), NOW), { text: '刚刚送达', bad: false })
  assert.deepEqual(subscriptionStatus(device({ last_error: 'push service answered HTTP 410' }), NOW), { text: '最近投递失败', bad: true })
  assert.deepEqual(subscriptionStatus(device(), NOW), { text: '还没推送过', bad: false })
})

test('subscriptionMeta: how the device subscribed, unless that only repeats its name', () => {
  assert.equal(subscriptionMeta(device({ name: 'iPad 客厅' })), 'iPhone · 添加到主屏幕')
  assert.equal(subscriptionMeta(device({ name: 'iPhone · 添加到主屏幕' })), '', 'the name says it already')
  // Without a client label, the user agent names the browser; the endpoint stays out of it.
  const desktop = device({ name: '书房', client: '', user_agent: UA.MacChrome })
  assert.equal(subscriptionMeta(desktop), 'Chrome · macOS')
  assert.equal(subscriptionMeta({ ...desktop, name: 'Chrome · macOS' }), '')
  assert.equal(subscriptionMeta({ ...desktop, user_agent: UA.Unknown }), '', 'nothing to say')
  assert.equal(subscriptionMeta({ ...desktop, user_agent: undefined, client: undefined }), '')
})

test('otherDevices: this browser is left out of the rows below it', () => {
  const own = device()
  const other = device({ id: 'sub_w-ipad', name: 'iPad 客厅' })
  assert.deepEqual(otherDevices([own, other], own), [other])
  assert.deepEqual(otherDevices([own, other], null), [own, other])
  assert.deepEqual(otherDevices([], null), [])
})

// ---- coming back from a notification ----

test('deepLinkId: only a positive integer counts, and the link is cleaned off the address', () => {
  assert.equal(deepLinkId('?n=43'), 43)
  assert.equal(deepLinkId('?n=0'), null)
  assert.equal(deepLinkId('?n=-3'), null)
  assert.equal(deepLinkId('?n=abc'), null)
  assert.equal(deepLinkId('?n=1.5'), null)
  assert.equal(deepLinkId('?n=99999999999999999999'), null)
  assert.equal(deepLinkId('?x=1'), null)
  assert.equal(deepLinkId(''), null)
  assert.equal(withoutDeepLink('?n=43'), '')
  assert.equal(withoutDeepLink('?a=1&n=43&b=2'), '?a=1&b=2')
  assert.equal(withoutDeepLink(''), '')
})

test('isTapMessage: what the service worker posts when a notification is tapped', () => {
  assert.equal(isTapMessage({ type: 'hearth:notification', id: 43 }), true)
  assert.equal(isTapMessage({ type: 'hearth:notification', id: 0 }), true)
  assert.equal(isTapMessage({ type: 'other', id: 43 }), false)
  assert.equal(isTapMessage({ type: 'hearth:notification', id: '43' }), false)
  assert.equal(isTapMessage(null), false)
  assert.equal(isTapMessage('hearth:notification'), false)
})

test('validName: 1 to 64 characters once trimmed', () => {
  assert.equal(validName('  客厅 iPad  '), '客厅 iPad')
  assert.equal(validName('   '), null)
  assert.equal(validName('名'.repeat(64)), '名'.repeat(64))
  assert.equal(validName('名'.repeat(65)), null)
  assert.equal(validName('📘'.repeat(64)), '📘'.repeat(64), 'characters, not bytes')
})

// ---- the push-only proxy ----

test('maskProxy and validPushProxy: a bare proxy address, shown without its credentials', () => {
  assert.equal(maskProxy('http://user:s3cret@192.168.1.2:7890'), 'http://***@192.168.1.2:7890')
  assert.equal(maskProxy('http://user@h:1'), 'http://***@h:1')
  assert.equal(maskProxy('  socks5://127.0.0.1:1080 '), 'socks5://127.0.0.1:1080')
  assert.equal(maskProxy('https://proxy.lan'), 'https://proxy.lan')
  assert.equal(maskProxy('nonsense'), '***')
  assert.equal(maskProxy(''), '***')

  for (const raw of ['http://127.0.0.1:7890', 'http://127.0.0.1:7890/', 'https://u:p@proxy.lan:3128', 'socks5://127.0.0.1:1080']) {
    assert.equal(validPushProxy(raw), true, raw)
  }
  for (const raw of ['', '127.0.0.1:7890', 'ftp://h:1', 'http://h:1?x=1', 'http://h:1/#f', 'http://h:1/path', 'http://', 'nonsense']) {
    assert.equal(validPushProxy(raw), false, raw)
  }
})

// ---- keys ----

test('base64UrlToBytes: the application server key as the browser wants it', () => {
  // Six bits a character; what does not fill a byte is left off (18 bits make 2 bytes).
  assert.deepEqual([...base64UrlToBytes('AAECAwQ')], [0, 1, 2, 3, 4])
  assert.deepEqual([...base64UrlToBytes('__8')], [255, 255], '- and _ are 63 and 62')
  assert.throws(() => base64UrlToBytes('AB CD'), /not base64url/)
  assert.throws(() => base64UrlToBytes('A+B/C'), /not base64url/)
  // The Go side hands out the 65 bytes of a P-256 point as 87 characters: an
  // uncompressed point starts with 4, which is a 'B' followed by a character
  // of the first sixthteenths.
  const key = 'BA' + 'A'.repeat(85)
  const bytes = base64UrlToBytes(key)
  assert.equal(key.length, 87)
  assert.equal(bytes.length, 65)
  assert.equal(bytes[0], 4, 'an uncompressed point')
  assert.equal(bytes[64], 0)
})

test('formatPushError: translates unreached routes and HTTP answers while keeping the cause', () => {
  assert.equal(formatPushError('  '), '未知错误')
  assert.equal(
    formatPushError(
      'the push service did not take the push: directly, without a proxy: context deadline exceeded. Check that this machine can reach the push service; where it is blocked, give hearth serve an HTTPS_PROXY or set a push proxy via POST /api/notify/push.',
    ),
    '直连推送服务失败（未走代理：context deadline exceeded）。请检查服务器网络，或在启动 hearth serve 时配置 HTTPS_PROXY',
  )
  assert.equal(
    formatPushError(
      'the push service did not take the push: through the proxy given by HTTPS_PROXY (http://127.0.0.1:7890): proxyconnect tcp: connection refused. Check that this proxy is running.',
    ),
    '经环境变量代理 http://127.0.0.1:7890 连接失败（proxyconnect tcp: connection refused）。请检查 HTTPS_PROXY 指向的代理是否可用',
  )
  assert.equal(
    formatPushError(
      'the push service did not take the push: through the push proxy http://192.168.1.2:8080: proxyconnect tcp; then directly, without a proxy: dial tcp: i/o timeout. Check that this machine can reach the push proxy.',
    ),
    '经推送代理 http://192.168.1.2:8080 连接失败（proxyconnect tcp）；随后直连推送服务失败（未走代理：dial tcp: i/o timeout）。请检查推送代理及服务器网络是否可达',
  )
  assert.equal(formatPushError('push service answered HTTP 403: forbidden'), '推送服务返回 HTTP 403: forbidden')
  assert.equal(
    formatPushError('push service answered HTTP 400: {"reason":"VapidPkHashMismatch"}'),
    '这个浏览器拿的是旧的推送密钥，请把「此设备接收推送」关掉再打开，让它用现在的密钥重新订阅',
  )
  assert.equal(formatPushError('something else'), 'something else')
})

test('staleSubscription: the subscription of a page whose key the server no longer has', () => {
  const held = { endpoint: 'https://web.push.apple.com/old-1' }
  assert.equal(staleSubscription(held, 'same-key', 'same-key'), false, 'the key is the one the server has')
  assert.equal(staleSubscription(held, 'old-key', 'new-key'), true, 'the server made a new key since the page was loaded')
  assert.equal(staleSubscription(null, 'old-key', 'new-key'), false, 'a browser that holds nothing has nothing stale')
})
