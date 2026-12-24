// Web Push logic that needs neither the browser nor the store: what the
// settings page shows for this browser, the names devices get, and the lines
// of the subscription list. The browser itself is talked to in pushWeb.ts.
import { t } from '../i18n'
import type { PushSubscriptionInfo } from '../lib/types'

/** Why this browser cannot get Web Push here. */
export type PushBlocker = 'unsupported' | 'http' | 'ios' | 'denied'

/** What a page can see of the browser's push abilities. */
export interface PushEnv {
  /** window.isSecureContext */
  secure: boolean
  /** The service worker and PushManager interfaces both exist */
  pushManager: boolean
  /** Notification exists at all: in an iPhone or iPad tab it does not, only in an app on the home screen */
  notification: boolean
  /** Notification.permission, or 'unavailable' where there is no Notification */
  permission: NotificationPermission | 'unavailable'
  userAgent: string
  /** navigator.maxTouchPoints */
  touchPoints: number
}

export type AppleDevice = 'iphone' | 'ipad'

/**
 * Which Apple device this is, when it is one. An iPad calls itself a
 * Macintosh; only its touch points give it away.
 */
export function appleDevice(userAgent: string, touchPoints: number): AppleDevice | null {
  if (/iPhone|iPod/.test(userAgent)) return 'iphone'
  if (/iPad/.test(userAgent) || (/Macintosh/.test(userAgent) && touchPoints > 1)) return 'ipad'
  return null
}

/**
 * What keeps this browser from subscribing, the first that applies. Nothing
 * returned means the switch on "此设备" can be turned on.
 */
export function pushBlocker(env: PushEnv): PushBlocker | null {
  if (!env.pushManager || (!env.notification && !appleDevice(env.userAgent, env.touchPoints))) return 'unsupported'
  if (!env.secure) return 'http'
  // Only an app on the home screen gets pushes on iPhone and iPad.
  if (!env.notification) return 'ios'
  if (env.permission === 'denied') return 'denied'
  return null
}

export interface ClientHints {
  userAgent: string
  touchPoints: number
}

/** The browser, read off its user agent; in-app browsers by their host app. */
export function browserName(userAgent: string): string {
  if (/MicroMessenger/i.test(userAgent)) return t('push.browser.wechat')
  if (/HuaweiBrowser\//.test(userAgent)) return t('push.browser.huawei')
  if (/QQBrowser\//.test(userAgent)) return t('push.browser.qq')
  if (/UCBrowser\//.test(userAgent)) return t('push.browser.uc')
  if (/Edg(e|A|iOS)?\//.test(userAgent)) return 'Edge'
  if (/OPR\/|Opera/.test(userAgent)) return 'Opera'
  if (/SamsungBrowser\//.test(userAgent)) return 'Samsung Internet'
  if (/Firefox\/|FxiOS/.test(userAgent)) return 'Firefox'
  if (/CriOS/.test(userAgent)) return 'Chrome'
  if (/Chrome\//.test(userAgent)) return 'Chrome'
  if (/Safari\//.test(userAgent)) return 'Safari'
  return t('push.browser.generic')
}

/** The system, read off the user agent. */
export function osName(userAgent: string): string {
  if (/iPhone|iPod/.test(userAgent)) return 'iOS'
  if (/iPad/.test(userAgent)) return 'iPadOS'
  if (/HarmonyOS|OpenHarmony/.test(userAgent)) return 'HarmonyOS'
  if (/Windows Phone/.test(userAgent)) return 'Windows Phone'
  if (/Windows/.test(userAgent)) return 'Windows'
  if (/Mac OS X|Macintosh/.test(userAgent)) return 'macOS'
  if (/Android/.test(userAgent)) return 'Android'
  if (/CrOS/.test(userAgent)) return 'ChromeOS'
  if (/Linux/.test(userAgent)) return 'Linux'
  return t('push.os.unknown')
}

/** What the lists call a device by default: the browser and the system, "Chrome · macOS". */
export function deviceName(h: ClientHints): string {
  const os = appleDevice(h.userAgent, h.touchPoints) === 'ipad' ? 'iPadOS' : osName(h.userAgent)
  return `${browserName(h.userAgent)} · ${os}`
}

/**
 * How a device subscribed, for the line under a device that was renamed. An
 * Apple device only gets pushes from an app on its home screen; anywhere else
 * it is the browser itself, which is the default name already.
 */
export function clientLabel(h: ClientHints): string {
  const apple = appleDevice(h.userAgent, h.touchPoints)
  if (apple === 'iphone') return t('push.client.iphone')
  if (apple === 'ipad') return t('push.client.ipad')
  return deviceName(h)
}

/**
 * The server's endpoint_hint of an endpoint: its host and the last four
 * characters. The page compares it with the list to find its own row, since
 * the list never carries the endpoint itself.
 */
export function endpointHint(endpoint: string): string {
  let host = '…'
  try {
    host = new URL(endpoint).host || '…'
  } catch {
    host = '…'
  }
  return `${host}/…${endpoint.replace(/\/+$/, '').slice(-4)}`
}

/** What this browser knows about its own subscription: the row written down when it subscribed, and the endpoint it holds now. */
export interface OwnKey {
  /** The id of its row, as saved at the time; null when that was not saved or is gone */
  id: string | null
  endpoint: string | null
}

/**
 * This browser's row in the list, when it has one. The row saved when it
 * subscribed counts as long as it still points at this endpoint; otherwise
 * the endpoint's hint has to find it (two endpoints of one push service can
 * end alike, which is why the saved id is preferred).
 */
export function ownSubscription(list: readonly PushSubscriptionInfo[], key: OwnKey): PushSubscriptionInfo | null {
  if (!key.endpoint) return null
  const saved = key.id ? list.find((s) => s.id === key.id) : undefined
  if (saved && saved.endpoint_hint === endpointHint(key.endpoint)) return saved
  const hint = endpointHint(key.endpoint)
  return list.find((s) => s.endpoint_hint === hint) ?? null
}

/** The push-only proxy as it may be shown: its address with any user name and password hidden. */
export function maskProxy(raw: string): string {
  try {
    const u = new URL(raw.trim())
    if (!u.host) return '***'
    return `${u.protocol}//${u.username !== '' || u.password !== '' ? '***@' : ''}${u.host}`
  } catch {
    return '***'
  }
}

/** Whether a push proxy was given as a bare http, https or socks5 address. */
export function validPushProxy(raw: string): boolean {
  try {
    const u = new URL(raw)
    return u.host !== '' && ['http:', 'https:', 'socks5:'].includes(u.protocol) && (u.pathname === '' || u.pathname === '/') && !u.search && !u.hash
  } catch {
    return false
  }
}

/** The state of the "此设备" row; "first" is "off" on a server that has no subscription at all. */
export type DeviceState = PushBlocker | 'on' | 'off' | 'first'

export function deviceState(blocker: PushBlocker | null, own: PushSubscriptionInfo | null, anyDevice: boolean): DeviceState {
  if (blocker) return blocker
  if (own) return 'on'
  return anyDevice ? 'off' : 'first'
}

/** The line under the Web Push card: what to do from here. */
export function pushFootnote(state: DeviceState): string {
  if (state === 'off' || state === 'first') return t('push.footnote.thisDevice')
  return t('push.footnote.perDevice')
}

/** The two guides that start folded behind the question mark of the "此设备" row, with what the row says meanwhile. */
export const FOLDED: Partial<Record<PushBlocker, { label: string; why: string }>> = {
  ios: {
    get label() {
      return t('push.folded.iosLabel')
    },
    get why() {
      return t('push.folded.iosWhy')
    },
  },
  denied: {
    get label() {
      return t('push.folded.deniedLabel')
    },
    get why() {
      return t('push.folded.deniedWhy')
    },
  },
}

/** The word for the Apple device in the add-to-home-screen guide. */
export function homeScreenDevice(h: ClientHints): 'iPhone' | 'iPad' {
  return appleDevice(h.userAgent, h.touchPoints) === 'ipad' ? 'iPad' : 'iPhone'
}

/**
 * The one step of the permission guide that applies to this browser, as
 * "where: how". On iPhone and iPad the permission is the app's own, in the
 * system settings; everywhere else it is the site's, in the browser.
 */
export function permissionStep(h: ClientHints): { where: string; how: string } {
  if (appleDevice(h.userAgent, h.touchPoints)) return { where: 'iPhone / iPad', how: t('push.perm.iosHow') }
  const browser = browserName(h.userAgent)
  switch (browser) {
    case 'Safari':
      return { where: 'Safari', how: t('push.perm.safariHow') }
    case 'Firefox':
      return { where: 'Firefox', how: t('push.perm.firefoxHow') }
    case 'Chrome':
    case 'Edge':
      return { where: browser, how: t('push.perm.chromeHow') }
    default:
      return { where: browser, how: t('push.perm.defaultHow') }
  }
}

// ---- the subscription list ----

/** "刚刚", "2 分钟前", "3 小时前" or "2 天前". */
export function ago(ms: number, now: number): string {
  const diff = Math.max(0, now - ms)
  const minute = 60_000
  if (diff < minute) return t('crop.ago.justNow')
  if (diff < 60 * minute) return t('crop.ago.minutes', { count: Math.floor(diff / minute) })
  if (diff < 24 * 60 * minute) return t('crop.ago.hours', { count: Math.floor(diff / (60 * minute)) })
  return t('crop.ago.days', { count: Math.floor(diff / (24 * 60 * minute)) })
}

/** The status at the right of a subscription row. */
export function subscriptionStatus(s: PushSubscriptionInfo, now: number): { text: string; bad: boolean } {
  if (s.last_error) return { text: t('push.status.failed'), bad: true }
  if (!s.last_ok_at) return { text: t('push.status.never'), bad: false }
  return { text: t('push.status.delivered', { ago: ago(s.last_ok_at, now) }), bad: false }
}

/** Translates a backend Web Push delivery error into concise localized text while keeping the underlying cause. */
export function formatPushError(raw: string): string {
  const s = raw.trim()
  if (!s) return t('push.err.unknown')
  const unreachedPrefix = 'the push service did not take the push: '
  if (s.startsWith(unreachedPrefix)) {
    const rest = s.slice(unreachedPrefix.length)
    const hintIdx = rest.indexOf('. Check that ')
    const outcomesRaw = hintIdx >= 0 ? rest.slice(0, hintIdx) : rest
    const outcomes = outcomesRaw.split('; then ')
    let onlyDirect = outcomes.length > 0
    let hasEnvProxy = false
    const translated = outcomes.map((part) => {
      if (part.startsWith('directly, without a proxy: ')) {
        return t('push.err.direct', { detail: part.slice('directly, without a proxy: '.length) })
      }
      onlyDirect = false
      const envPrefix = 'through the proxy given by HTTPS_PROXY ('
      if (part.startsWith(envPrefix)) {
        const close = part.indexOf('): ', envPrefix.length)
        if (close >= 0) {
          hasEnvProxy = true
          return t('push.err.envProxy', { proxy: part.slice(envPrefix.length, close), detail: part.slice(close + 3) })
        }
      }
      const pushPrefix = 'through the push proxy '
      if (part.startsWith(pushPrefix)) {
        const sep = part.indexOf(': ', pushPrefix.length)
        if (sep >= 0) {
          const proxy = part.slice(pushPrefix.length, sep)
          const detail = part.slice(sep + 2)
          return proxy ? t('push.err.pushProxy', { proxy, detail }) : t('push.err.pushProxyNoAddr', { detail })
        }
      }
      const autoPrefix = 'through the auto-discovered local proxy '
      if (part.startsWith(autoPrefix)) {
        const sep = part.indexOf(': ', autoPrefix.length)
        if (sep >= 0) {
          const proxy = part.slice(autoPrefix.length, sep)
          const detail = part.slice(sep + 2)
          return proxy ? t('push.err.autoProxy', { proxy, detail }) : t('push.err.autoProxyNoAddr', { detail })
        }
      }
      return part
    })
    let hint = t('push.err.hintDefault')
    if (onlyDirect) {
      hint = t('push.err.hintDirect')
    } else if (hasEnvProxy) {
      hint = t('push.err.hintEnv')
    }
    return translated.join(t('push.err.joiner')) + hint
  }
  const answeredPrefix = 'push service answered HTTP '
  if (s.startsWith(answeredPrefix)) {
    // The browser subscribed with another key: the server signs with the key
    // it holds now, and the push service refuses the two that do not match.
    if (s.includes('VapidPkHashMismatch')) {
      return t('push.err.vapidMismatch')
    }
    return t('push.err.httpStatus', { status: s.slice(answeredPrefix.length) })
  }
  return s
}

/**
 * Whether the subscription this browser holds was made with a key the server
 * does not have now. The server makes a new key when its data directory is
 * wiped, and the push service refuses a subscription whose key does not match
 * the one the server signs with, so such a subscription can never deliver
 * anything and has to be made again.
 */
export function staleSubscription(held: { endpoint: string } | null, pageKey: string, serverKey: string): boolean {
  return held !== null && pageKey !== serverKey
}

/** The line under a device's name: how it subscribed, unless that only repeats the name. */
export function subscriptionMeta(s: PushSubscriptionInfo): string {
  const client = s.client?.trim()
  if (client && client !== s.name) return client
  if (!s.client && s.user_agent) {
    const fromAgent = deviceName({ userAgent: s.user_agent, touchPoints: 0 })
    if (fromAgent !== s.name && !fromAgent.endsWith(t('push.os.unknown'))) return fromAgent
  }
  return ''
}

/** The order of the list: this browser's own row first (it is not shown among the others), then as the server lists them. */
export function otherDevices(list: readonly PushSubscriptionInfo[], own: PushSubscriptionInfo | null): PushSubscriptionInfo[] {
  return list.filter((s) => s.id !== own?.id)
}

// ---- coming back from a notification ----

/** The notification a deep link (/?n=<id>) asks to show; null when there is none. */
export function deepLinkId(search: string): number | null {
  const raw = new URLSearchParams(search).get('n')
  if (raw === null || !/^\d+$/.test(raw)) return null
  const id = Number(raw)
  return Number.isSafeInteger(id) && id > 0 ? id : null
}

/** The search string without the "n" a deep link carried, so that a reload does not open the bell again. */
export function withoutDeepLink(search: string): string {
  const params = new URLSearchParams(search)
  params.delete('n')
  const rest = params.toString()
  return rest ? `?${rest}` : ''
}

/** Whether a message from the service worker is "a notification was tapped". */
export function isTapMessage(data: unknown): data is { type: 'hearth:notification'; id: number } {
  if (typeof data !== 'object' || data === null) return false
  const d = data as { type?: unknown; id?: unknown }
  return d.type === 'hearth:notification' && typeof d.id === 'number'
}

/** A valid new name for a device, or null: 1 to 64 characters once trimmed. */
export function validName(name: string): string | null {
  const trimmed = name.trim()
  const length = [...trimmed].length
  return length >= 1 && length <= 64 ? trimmed : null
}

// ---- keys ----

/** The application server key comes base64url-encoded; the browser wants bytes. */
export function base64UrlToBytes(text: string): Uint8Array<ArrayBuffer> {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'
  let bits = ''
  for (const c of text) {
    const value = alphabet.indexOf(c)
    if (value < 0) throw new Error('the application server key is not base64url')
    bits += value.toString(2).padStart(6, '0')
  }
  const bytes = new Uint8Array(Math.floor(bits.length / 8))
  for (let i = 0; i < bytes.length; i++) bytes[i] = Number.parseInt(bits.slice(i * 8, i * 8 + 8), 2)
  return bytes
}
