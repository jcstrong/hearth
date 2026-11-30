// Web Push for the mock dev server: a stand-in for the browser's push that
// needs neither a service worker nor a push service, so that the Web Push
// block of the notification settings can be tried end to end on the mock. The
// subscriptions themselves are the routes' business (mock-push-routes.ts).
import type { PushEnv } from '../notify/push'
import { setPushClient, type BrowserSubscription, type PushClient } from '../notify/pushWeb'

// The browser keeps a subscription across reloads; so does the stand-in.
const OWN = 'hearth.mock.push.browser'

function loadHeld(): BrowserSubscription | null {
  try {
    return JSON.parse(localStorage.getItem(OWN) ?? 'null') as BrowserSubscription | null
  } catch {
    return null
  }
}

function keepHeld(sub: BrowserSubscription | null): void {
  try {
    if (sub) localStorage.setItem(OWN, JSON.stringify(sub))
    else localStorage.removeItem(OWN)
  } catch {
    // no storage to keep it in
  }
}

let held: BrowserSubscription | null = typeof localStorage === 'undefined' ? null : loadHeld()

const mockPush: PushClient = {
  env: (): PushEnv => ({
    secure: true,
    pushManager: true,
    notification: true,
    permission: 'granted',
    userAgent: navigator.userAgent,
    touchPoints: navigator.maxTouchPoints,
  }),
  current: async () => held,
  subscribe: async () => {
    held ??= {
      endpoint: `https://web.push.apple.com/mock-${Math.random().toString(36).slice(2, 10)}`,
      keys: { p256dh: 'mock-p256dh-key-of-this-browser', auth: 'mock-auth-secret-of-this-browser' },
    }
    keepHeld(held)
    return held
  },
  unsubscribe: async (sub) => {
    if (held?.endpoint === sub.endpoint) {
      held = null
      keepHeld(null)
    }
  },
}

/** Puts the stand-in in place of the browser's push; called where the mock is installed. */
export function installMockPush(): void {
  setPushClient(mockPush)
}
