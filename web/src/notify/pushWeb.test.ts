import { test } from 'node:test'
import type { TestContext } from 'node:test'
import assert from 'node:assert/strict'
// The browser side of Web Push, against stand-ins for the service worker
// container, the permission and the subscription.
import { pushClient, rememberOwnId, savedOwnId } from './pushWeb'
import { base64UrlToBytes } from './push'

interface FakeSub {
  endpoint: string
  toJSON: () => { endpoint: string; keys: { p256dh: string; auth: string } }
  unsubscribe: () => Promise<void>
  /** What the browser says about the key the subscription was made with. */
  options?: { applicationServerKey?: BufferSource }
}

interface State {
  secure: boolean
  serviceWorker: boolean
  notification: boolean
  pushManager: boolean
  permission: NotificationPermission
  /** What a request for the permission is answered with. */
  answer: NotificationPermission
  asked: number
  registrations: { url: string; scope: string }[]
  subscriptions: SubscribeOptions[]
  held: FakeSub | null
}

/** What the browser is asked to subscribe with. */
interface SubscribeOptions {
  userVisibleOnly?: boolean
  applicationServerKey?: BufferSource | string | null
}

const sub = (endpoint: string, key?: string): FakeSub => ({
  endpoint,
  toJSON: () => ({ endpoint, keys: { p256dh: 'p256-' + endpoint, auth: 'auth-' + endpoint } }),
  unsubscribe: async () => {
    state.held = null
  },
  ...(key ? { options: { applicationServerKey: base64UrlToBytes(key) } } : {}),
})

let state: State

// What the globals were before a test put stand-ins in their place, put back once the test is over.
const originals = new Map<string, PropertyDescriptor | undefined>()

function define(name: string, value: unknown): void {
  if (!originals.has(name)) originals.set(name, Object.getOwnPropertyDescriptor(globalThis, name))
  Object.defineProperty(globalThis, name, { value, configurable: true, writable: true })
}

/** Puts stand-ins for the browser's pieces on globalThis; they come down when the test ends. */
function browser(t: TestContext, over: Partial<State> = {}): State {
  state = {
    secure: true,
    serviceWorker: true,
    notification: true,
    pushManager: true,
    permission: 'granted',
    answer: 'granted',
    asked: 0,
    registrations: [],
    subscriptions: [],
    held: null,
    ...over,
  }
  const reg = {
    pushManager: {
      getSubscription: async () => state.held,
      subscribe: async (init: SubscribeOptions) => {
        state.subscriptions.push(init)
        state.held = sub('https://web.push.apple.com/new-1234')
        return state.held
      },
    },
  }
  const navigatorLike = {
    userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/131.0.0.0 Safari/537.36',
    maxTouchPoints: 0,
  } as object
  if (state.serviceWorker) {
    Object.assign(navigatorLike, {
      serviceWorker: {
        register: async (url: string | URL, opts?: RegistrationOptions) => {
          state.registrations.push({ url: String(url), scope: opts?.scope ?? '/' })
          return reg
        },
        ready: Promise.resolve(reg),
        getRegistration: async () => reg,
      },
    })
  }
  class NotificationLike {
    static get permission(): NotificationPermission {
      return state.permission
    }
    static async requestPermission(): Promise<NotificationPermission> {
      state.asked++
      state.permission = state.answer
      return state.answer
    }
  }
  const globals: Record<string, unknown> = {
    navigator: navigatorLike,
    window: { get isSecureContext() {
      return state.secure
    } },
  }
  if (state.notification) globals.Notification = NotificationLike
  if (state.pushManager) globals.PushManager = class {}
  for (const [name, value] of Object.entries(globals)) define(name, value)
  // A stand-in an earlier call put up and this one has no piece for comes down.
  for (const name of ['Notification', 'PushManager', 'localStorage']) {
    if (!(name in globals)) {
      define(name, undefined)
      Reflect.deleteProperty(globalThis, name)
    }
  }
  t.after(() => {
    for (const name of [...originals.keys(), 'localStorage']) {
      const original = originals.get(name)
      if (original) Object.defineProperty(globalThis, name, original)
      else Reflect.deleteProperty(globalThis, name)
    }
    originals.clear()
  })
  return state
}

test('env: what the page can see of the browser', (t) => {
  browser(t)
  assert.deepEqual(pushClient().env(), {
    secure: true,
    pushManager: true,
    notification: true,
    permission: 'granted',
    userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) Chrome/131.0.0.0 Safari/537.36',
    touchPoints: 0,
  })
  browser(t, { secure: false, serviceWorker: false, notification: false })
  const env = pushClient().env()
  assert.equal(env.secure, false)
  assert.equal(env.pushManager, false, 'no service worker container is no Push API')
  assert.equal(env.notification, false)
  assert.equal(env.permission, 'unavailable', 'no Notification API is no permission')
  browser(t, { pushManager: false })
  assert.equal(pushClient().env().pushManager, false, 'the PushManager interface is what counts')
})

test('current: the subscription this browser holds, and nothing when there is none', async (t) => {
  const s = browser(t)
  assert.equal(await pushClient().current(), null)
  s.held = sub('https://fcm.googleapis.com/fcm/send/abc-9876')
  assert.deepEqual(await pushClient().current(), {
    endpoint: 'https://fcm.googleapis.com/fcm/send/abc-9876',
    keys: { p256dh: 'p256-https://fcm.googleapis.com/fcm/send/abc-9876', auth: 'auth-https://fcm.googleapis.com/fcm/send/abc-9876' },
  })
  browser(t, { serviceWorker: false, held: sub('https://web.push.apple.com/x-1') })
  assert.equal(await pushClient().current(), null)
})

test('subscribe: registers the service worker, then subscribes with the key as bytes', async (t) => {
  const s = browser(t)
  const sub = await pushClient().subscribe('BAll1uYIemBaxLNRZ')
  assert.equal(sub?.endpoint, 'https://web.push.apple.com/new-1234')
  assert.equal(sub?.keys.p256dh, 'p256-https://web.push.apple.com/new-1234')
  assert.deepEqual(s.registrations, [{ url: '/sw.js', scope: '/' }])
  assert.equal(s.subscriptions.length, 1)
  assert.equal(s.subscriptions[0].userVisibleOnly, true)
  // 16 characters are 12 bytes; the key is handed over decoded.
  assert.equal((s.subscriptions[0].applicationServerKey as Uint8Array).length, 12)
  assert.equal(s.asked, 0, 'a permission already given is not asked for again')
})

test('subscribe: asks for the permission first, and stops when it is not given', async (t) => {
  const s = browser(t, { permission: 'default', answer: 'denied' })
  assert.equal(await pushClient().subscribe('BAll1uYIemBaxLNRZ'), null)
  assert.equal(s.asked, 1)
  assert.deepEqual(s.registrations, [], 'no service worker for a browser that said no')
  assert.deepEqual(s.subscriptions, [])

  browser(t, { permission: 'default', answer: 'granted' })
  assert.ok(await pushClient().subscribe('BAll1uYIemBaxLNRZ'))
  browser(t, { notification: false })
  assert.equal(await pushClient().subscribe('BAll1uYIemBaxLNRZ'), null)
})

test('subscribe: a subscription the browser holds already is used, not made again', async (t) => {
  const s = browser(t, { held: sub('https://web.push.apple.com/kept-4321') })
  const kept = await pushClient().subscribe('BAll1uYemBaxLNRZ')
  assert.equal(kept?.endpoint, 'https://web.push.apple.com/kept-4321')
  assert.deepEqual(s.subscriptions, [])
  assert.deepEqual(s.registrations, [{ url: '/sw.js', scope: '/' }], 'the service worker is still there to show pushes')
})

test('subscribe: a subscription made with another key is dropped and made again', async (t) => {
  // The server signs with the key it holds now; the push service refuses a
  // subscription that was made with another one.
  const s = browser(t, { held: sub('https://web.push.apple.com/stale-1', 'AAAAAAAAAAAAAAAA') })
  const made = await pushClient().subscribe('BAll1uYemBaxLNRZ')
  assert.equal(made?.endpoint, 'https://web.push.apple.com/new-1234', 'a subscription with the key at hand is made')
  assert.equal(s.subscriptions.length, 1, 'the browser was asked to subscribe again')
  assert.deepEqual(s.registrations, [{ url: '/sw.js', scope: '/' }])
})

test('subscribe: a subscription made with the key at hand is kept', async (t) => {
  const s = browser(t, { held: sub('https://web.push.apple.com/kept-4321', 'BAll1uYemBaxLNRZ') })
  const kept = await pushClient().subscribe('BAll1uYemBaxLNRZ')
  assert.equal(kept?.endpoint, 'https://web.push.apple.com/kept-4321')
  assert.deepEqual(s.subscriptions, [], 'nothing is subscribed again')
})

test('unsubscribe: only the subscription this browser holds', async (t) => {
  const held = sub('https://web.push.apple.com/mine-1')
  const s = browser(t, { held })
  await pushClient().unsubscribe({ endpoint: 'https://web.push.apple.com/other-2', keys: { p256dh: 'a', auth: 'b' } })
  assert.equal(s.held, held, 'another device’s subscription is not touched')
  await pushClient().unsubscribe({ endpoint: held.endpoint, keys: { p256dh: 'a', auth: 'b' } })
  assert.equal(s.held, null)
  browser(t, { serviceWorker: false })
  await pushClient().unsubscribe({ endpoint: 'https://web.push.apple.com/x', keys: { p256dh: 'a', auth: 'b' } })
})

test('the id of this browser’s row is kept where there is a storage, and missed where there is none', (t) => {
  browser(t)
  assert.equal(savedOwnId(), null, 'no storage: nothing to read, and no error')
  rememberOwnId('sub_abc')
  assert.equal(savedOwnId(), null)

  const store = new Map<string, string>()
  define('localStorage', {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  })
  rememberOwnId('sub_abc')
  assert.equal(savedOwnId(), 'sub_abc')
  rememberOwnId('sub_def')
  assert.equal(savedOwnId(), 'sub_def', 'one id, not a list')
  rememberOwnId(null)
  assert.equal(savedOwnId(), null)
  define('localStorage', undefined)
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    get() {
      throw new Error('SecurityError')
    },
  })
  rememberOwnId('sub_abc')
  assert.equal(savedOwnId(), null, 'a storage that refuses is no error either')
})
