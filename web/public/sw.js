// Hearth's service worker. It does one thing: show pushes, and bring a tap on
// one back to Hearth. Plain JavaScript on purpose: the file is copied into the
// build as it is, and the page's TypeScript setup has no worker environment.
//
// What comes over the wire is the payload internal/outlet/webpush.go encrypts:
// { id, title, body }, with id the notification's (0 for a test push).

// One notification on screen per Hearth notification: a push that is sent
// again after a retry replaces the earlier one instead of stacking up.
const TAG = 'hearth:notification:'

self.addEventListener('install', () => {
  // A new version takes over at once, so it is showing from the first push on.
  self.skipWaiting()
})

self.addEventListener('activate', (event) => {
  event.waitUntil(self.clients.claim())
})

self.addEventListener('push', (event) => {
  // Always shown: a push whose payload cannot be read is still news.
  const data = readPayload(event.data)
  event.waitUntil(
    self.registration.showNotification(data.title, {
      body: data.body,
      icon: '/icon-192.png',
      tag: TAG + data.id,
      data: { id: data.id },
    }),
  )
})

self.addEventListener('notificationclick', (event) => {
  event.notification.close()
  event.waitUntil(openHearth(notificationId(event.notification)))
})

// The push service dropped the subscription (it expired, or the browser made
// a new one): subscribe again and tell Hearth, naming the old endpoint so that
// the device keeps its row and its name.
self.addEventListener('pushsubscriptionchange', (event) => {
  event.waitUntil(resubscribe(event.oldSubscription))
})

// Brings a tap back to Hearth itself: a window that is already open is
// focused and told to open its bell, otherwise one is opened on the deep link.
// The target is always this origin: on iOS only that brings the home-screen
// app to the front, any other address would open Safari.
async function openHearth(id) {
  const windows = await self.clients.matchAll({ type: 'window', includeUncontrolled: true })
  const open = windows.find((w) => isOwnUrl(w.url))
  if (open) {
    try {
      await open.focus()
      open.postMessage({ type: 'hearth:notification', id })
      return
    } catch {
      // Could not focus (the browser may refuse): open a window instead.
    }
  }
  await self.clients.openWindow('/?n=' + id)
}

async function resubscribe(oldSubscription) {
  const oldEndpoint = oldSubscription ? oldSubscription.endpoint : ''
  let subscription = await self.registration.pushManager.getSubscription()
  if (!subscription || subscription.endpoint === oldEndpoint) {
    const info = await fetch('/api/notify/push', { cache: 'no-store', headers: { Accept: 'application/json' } })
    if (!info.ok) throw new Error('push info: HTTP ' + info.status)
    const { public_key } = await info.json()
    subscription = await self.registration.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: base64UrlToBytes(public_key),
    })
  }
  const saved = await fetch('/api/notify/push', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      endpoint: subscription.endpoint,
      keys: subscription.toJSON().keys,
      user_agent: navigator.userAgent,
      replace_endpoint: oldEndpoint || undefined,
    }),
  })
  if (!saved.ok) throw new Error('push subscription: HTTP ' + saved.status)
}

// The payload of a push, with defaults for what is missing or unreadable.
function readPayload(source) {
  let raw = {}
  try {
    raw = source ? source.json() : {}
  } catch {
    raw = {}
  }
  const data = raw && typeof raw === 'object' ? raw : {}
  return {
    id: Number.isSafeInteger(data.id) && data.id > 0 ? data.id : 0,
    title: typeof data.title === 'string' && data.title.trim() ? data.title : 'Hearth',
    body: typeof data.body === 'string' ? data.body : '',
  }
}

function notificationId(notification) {
  const data = notification && notification.data
  return data && Number.isSafeInteger(data.id) && data.id > 0 ? data.id : 0
}

function isOwnUrl(url) {
  try {
    return new URL(url).origin === self.location.origin
  } catch {
    return false
  }
}

// The application server key comes base64url-encoded; the browser wants bytes.
function base64UrlToBytes(text) {
  if (typeof text !== 'string' || text === '') throw new Error('the application server key is missing')
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_'
  let bits = ''
  for (const c of text) {
    const value = alphabet.indexOf(c)
    if (value < 0) throw new Error('the application server key is not base64url')
    bits += value.toString(2).padStart(6, '0')
  }
  const bytes = new Uint8Array(bits.length >> 3)
  for (let i = 0; i < bytes.length; i++) bytes[i] = parseInt(bits.slice(i * 8, i * 8 + 8), 2)
  return bytes
}
