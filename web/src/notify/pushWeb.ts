// The browser side of Web Push: the service worker, the permission and the
// subscription. What can be decided without the browser is in push.ts; this
// is the thin layer that talks to it. The mock dev server swaps it out.
import { base64UrlToBytes, type PushEnv } from './push'

/** A subscription as the browser holds it. The endpoint is a capability URL: it goes to Hearth and nowhere else. */
export interface BrowserSubscription {
  endpoint: string
  keys: { p256dh: string; auth: string }
}

export interface PushClient {
  /** What the page can see of the browser's push abilities right now. */
  env(): PushEnv
  /** The subscription this browser holds, or null. */
  current(): Promise<BrowserSubscription | null>
  /**
   * Registers the service worker, asks for the permission while it is still
   * undecided (which is why this is the first thing a click does), and
   * subscribes with the application server key. Null when the user did not allow.
   */
  subscribe(publicKey: string): Promise<BrowserSubscription | null>
  /** Lets the browser forget a subscription it holds. */
  unsubscribe(sub: BrowserSubscription): Promise<void>
}

const real: PushClient = {
  env: () => ({
    secure: window.isSecureContext,
    pushManager: 'serviceWorker' in navigator && typeof PushManager !== 'undefined',
    notification: typeof Notification !== 'undefined',
    permission: typeof Notification !== 'undefined' ? Notification.permission : 'unavailable',
    userAgent: navigator.userAgent,
    touchPoints: navigator.maxTouchPoints,
  }),

  async current() {
    const reg = await registration()
    return of(reg ? await reg.pushManager.getSubscription() : null)
  },

  async subscribe(publicKey) {
    if (typeof Notification === 'undefined') return null
    if (Notification.permission !== 'granted' && (await Notification.requestPermission()) !== 'granted') return null
    // Registered here, when it is first needed: a visitor who never turns Web
    // on gets no service worker. Its scope is the whole site.
    const reg = await navigator.serviceWorker.register('/sw.js', { scope: '/' })
    await navigator.serviceWorker.ready
    const held = await reg.pushManager.getSubscription()
    return of(held ?? (await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: base64UrlToBytes(publicKey) })))
  },

  async unsubscribe(sub) {
    const reg = await registration()
    const held = reg ? await reg.pushManager.getSubscription() : null
    if (held && held.endpoint === sub.endpoint) await held.unsubscribe()
  },
}

async function registration(): Promise<ServiceWorkerRegistration | null> {
  if (!('serviceWorker' in navigator)) return null
  return (await navigator.serviceWorker.getRegistration('/')) ?? null
}

function of(sub: PushSubscription | null | undefined): BrowserSubscription | null {
  if (!sub) return null
  const keys = sub.toJSON().keys
  return { endpoint: sub.endpoint, keys: { p256dh: keys?.p256dh ?? '', auth: keys?.auth ?? '' } }
}

let client: PushClient = real

/** The browser client: the real one, unless the mock dev server put a stand-in in its place. */
export function pushClient(): PushClient {
  return client
}

export function setPushClient(replacement: PushClient): void {
  client = replacement
}

// ---- the row of this browser ----
//
// When it subscribes, the page writes down the id of its row, which tells the
// row apart from another device's on the same push service. It is a
// convenience: where the storage is gone, the endpoint's hint finds the row.

const OWN_ID = 'hearth.push.own'

export function savedOwnId(): string | null {
  try {
    return localStorage.getItem(OWN_ID)
  } catch {
    return null
  }
}

export function rememberOwnId(id: string | null): void {
  try {
    if (id) localStorage.setItem(OWN_ID, id)
    else localStorage.removeItem(OWN_ID)
  } catch {
    // No storage to keep it in (private mode): the endpoint's hint will do.
  }
}
