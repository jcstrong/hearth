import { test, type TestContext } from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
// public/sw.js at work: the service worker is loaded with a stand-in for the
// browser, and its handlers are run the way the browser would run them.

/** Where sw.js is, seen from the bundled tests and from the directories they are run in. */
const SOURCES = [
  fileURLToPath(new URL('../../web/public/sw.js', import.meta.url)),
  fileURLToPath(new URL('../web/public/sw.js', import.meta.url)),
  'web/public/sw.js',
  'public/sw.js',
]

interface Shown {
  title: string
  options: Record<string, unknown>
}

/** Hearth as it is served; the origin is what tells its windows from anyone else's. */
const ORIGIN = 'https://box.ts.net:8443'

/** A window the worker can see: it records being focused and what it is told. */
function windowAt(url: string, focusFails = false): { client: WindowLike; focused: () => number; messages: unknown[] } {
  let focused = 0
  const messages: unknown[] = []
  return {
    client: {
      url,
      focus: async () => {
        if (focusFails) throw new Error('not allowed')
        focused++
      },
      postMessage: (message) => void messages.push(message),
    },
    focused: () => focused,
    messages,
  }
}

interface WindowLike {
  url: string
  focus: () => Promise<void>
  postMessage: (message: unknown) => void
}

interface Request {
  url: string
  method: string
  contentType?: string
  body: unknown
}

interface Worker {
  /** Runs one event the way the browser would: waitUntil is awaited before it returns. */
  run: (type: string, event: Record<string, unknown>) => Promise<void>
  shown: Shown[]
  /** The notifications that are on screen, the way the browser keeps them. */
  onScreen: () => { tag: string }[]
  opened: string[]
  requests: Request[]
  skippedWaiting: () => boolean
  claimed: () => boolean
  subscribedWith: () => unknown
}

type Browser = {
  windows?: WindowLike[]
  subscription?: { endpoint: string; toJSON: () => { keys: { p256dh: string; auth: string } } } | null
  publicKey?: string
  api?: (url: string, init?: RequestInit) => Response
}

/** Loads the worker with a stand-in browser and runs fn with it. */
async function withWorker(t: TestContext, browser: Browser, fn: (w: Worker) => Promise<void>): Promise<void> {
  const path = SOURCES.find((p) => existsSync(p))
  if (!path) {
    t.skip('public/sw.js is not next to the bundled tests')
    return
  }

  const handlers: Record<string, (event: Record<string, unknown>) => void> = {}
  const shown: Shown[] = []
  // The notifications that are on screen, the way the browser keeps them: a
  // notification that is closed is gone from the list.
  const onScreen: { tag: string; close: () => void }[] = []
  const opened: string[] = []
  const requests: Request[] = []
  let skipWaiting = false
  let claim = false
  let subscribedWith: unknown = null

  const self = {
    location: { origin: ORIGIN },
    addEventListener: (type: string, fn: (event: Record<string, unknown>) => void) => {
      handlers[type] = fn
    },
    skipWaiting: () => {
      skipWaiting = true
    },
    clients: {
      claim: () => {
        claim = true
        return Promise.resolve()
      },
      matchAll: async () => browser.windows ?? [],
      openWindow: async (url: string) => void opened.push(url),
    },
    registration: {
      showNotification: async (title: string, options: Record<string, unknown>) => {
        shown.push({ title, options })
        const notification = {
          tag: typeof options.tag === 'string' ? options.tag : '',
          close: () => {
            const at = onScreen.indexOf(notification)
            if (at >= 0) onScreen.splice(at, 1)
          },
        }
        onScreen.push(notification)
      },
      getNotifications: async () => onScreen.slice(),
      pushManager: {
        getSubscription: async () => browser.subscription ?? null,
        subscribe: async (init: unknown) => {
          subscribedWith = init
          return { endpoint: 'https://web.push.apple.com/fresh-4321', toJSON: () => ({ keys: { p256dh: 'new-p256', auth: 'new-auth' } }) }
        },
      },
    },
  }
  const fetch = async (url: string, init?: RequestInit): Promise<Response> => {
    requests.push({
      url,
      method: init?.method ?? 'GET',
      contentType: (init?.headers as Record<string, string> | undefined)?.['Content-Type'],
      body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
    })
    return browser.api ? browser.api(url, init) : new Response(JSON.stringify({ public_key: browser.publicKey ?? '' }), { status: 200 })
  }
  // The worker is a plain script that is copied into the build as it is, so it
  // is read and run here rather than imported.
  new Function('self', 'fetch', 'navigator', 'URL', readFileSync(path, 'utf8'))(
    self,
    fetch,
    { userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X)' },
    URL,
  )

  await fn({
    shown,
    onScreen: () => onScreen.map((n) => ({ tag: n.tag })),
    opened,
    requests,
    skippedWaiting: () => skipWaiting,
    claimed: () => claim,
    subscribedWith: () => subscribedWith,
    run: async (type, event) => {
      const waiting: Promise<unknown>[] = []
      handlers[type]({ waitUntil: (p: Promise<unknown>) => void waiting.push(p), ...event })
      await Promise.all(waiting)
    },
  })
}

const tap = (id?: number): Record<string, unknown> => ({ notification: { close: () => void 0, ...(id === undefined ? {} : { data: { id } }) } })

test('sw: a push is shown with what its payload says', (t) =>
  withWorker(t, {}, async (w) => {
    await w.run('push', { data: { json: () => ({ id: 43, title: '备份完成', body: '耗时 3 分钟' }) } })
    assert.deepEqual(w.shown, [{ title: '备份完成', options: { body: '耗时 3 分钟', icon: '/icon-192.png', tag: 'hearth:notification:43', data: { id: 43 }, renotify: true } }])
  }))

test('sw: a push whose payload is missing or unreadable is still shown, as from Hearth', (t) =>
  withWorker(t, {}, async (w) => {
    const payloads = [null, { json: () => { throw new Error('not json') } }, { json: () => ({}) }, { json: () => ({ id: '43', title: '  ' }) }, { json: () => ({ id: -1, title: 7, body: 9 }) }]
    for (const data of payloads) await w.run('push', { data })
    const plain = ['Hearth', '', { id: 0 }]
    assert.deepEqual(
      w.shown.map((s) => [s.title, s.options.body, s.options.data]),
      payloads.map(() => plain),
      'five pushes, five notifications: none is dropped for being unreadable',
    )
    // None of them carries an id, so none of them is a notification of its own:
    // each gets a tag of its own, or it would replace an earlier one in place
    // and be shown without a sound and without a banner.
    const tags = w.shown.map((s) => s.options.tag as string)
    for (const tag of tags) assert.match(tag, /^hearth:notification:test:\d+-\d+$/)
    assert.equal(new Set(tags).size, 5, 'no two of them share a tag')
  }))

test('sw: a test push is a notification of its own and closes the earlier test notifications', (t) =>
  withWorker(t, {}, async (w) => {
    await w.run('push', { data: { json: () => ({ id: 43, title: '备份完成' }) } })
    await w.run('push', { data: { json: () => ({ id: 0, title: 'Hearth 测试通知' }) } })
    await w.run('push', { data: { json: () => ({ id: 0, title: 'Hearth 测试通知' }) } })
    const tags = w.shown.map((s) => s.options.tag as string)
    assert.equal(tags[0], 'hearth:notification:43', 'a notification of its own keeps its tag')
    assert.notEqual(tags[1], tags[2], 'two test pushes do not share a tag')
    assert.deepEqual(
      w.shown.map((s) => s.options.renotify),
      [true, true, true],
      'every push asks to be announced again, even one that replaces an earlier one',
    )
    assert.deepEqual(
      w.onScreen().map((n) => n.tag),
      ['hearth:notification:43', tags[2]],
      'the earlier test notification is closed, the notification of its own stays',
    )
  }))

test('sw: a tap with an open window focuses it and opens none', (t) => {
  const stranger = windowAt('https://other.example/')
  const own = windowAt(ORIGIN + '/')
  return withWorker(t, { windows: [stranger.client, own.client] }, async (w) => {
    let closed = 0
    await w.run('notificationclick', { notification: { close: () => void closed++, data: { id: 43 } } })
    assert.equal(closed, 1, 'the notification is dismissed')
    assert.equal(own.focused(), 1)
    assert.equal(stranger.focused(), 0, 'a window of another site is left alone')
    assert.deepEqual(own.messages, [{ type: 'hearth:notification', id: 43 }])
    assert.deepEqual(w.opened, [])
  })
})

test('sw: a window of the same host on another port is another site', (t) => {
  const neighbour = windowAt('https://box.ts.net:9000/')
  return withWorker(t, { windows: [neighbour.client] }, async (w) => {
    await w.run('notificationclick', tap(5))
    assert.equal(neighbour.focused(), 0)
    assert.deepEqual(w.opened, ['/?n=5'])
  })
})

test('sw: a tap on a notification with nothing readable still comes home', (t) =>
  withWorker(t, {}, async (w) => {
    await w.run('notificationclick', tap())
    await w.run('notificationclick', tap(0))
    assert.deepEqual(w.opened, ['/?n=0', '/?n=0'])
  }))

test('sw: a window that cannot be focused is no use, one is opened instead', (t) =>
  withWorker(t, { windows: [windowAt(ORIGIN + '/', true).client] }, async (w) => {
    await w.run('notificationclick', tap(7))
    assert.deepEqual(w.opened, ['/?n=7'])
  }))

test('sw: install takes over at once, and activate claims the open windows', (t) =>
  withWorker(t, {}, async (w) => {
    assert.equal(w.skippedWaiting(), false)
    await w.run('install', {})
    assert.equal(w.skippedWaiting(), true)
    assert.equal(w.claimed(), false)
    await w.run('activate', {})
    assert.equal(w.claimed(), true)
  }))

test('sw: pushsubscriptionchange subscribes again with the key from Hearth and hands over the new subscription', (t) =>
  withWorker(t, { publicKey: 'AAECAwQ' }, async (w) => {
    await w.run('pushsubscriptionchange', { oldSubscription: { endpoint: 'https://web.push.apple.com/old-1234' } })
    assert.deepEqual(
      w.requests.map((r) => [r.method, r.url]),
      [
        ['GET', '/api/notify/push'],
        ['POST', '/api/notify/push'],
      ],
    )
    const options = w.subscribedWith() as { userVisibleOnly?: boolean; applicationServerKey: Uint8Array }
    assert.equal(options.userVisibleOnly, true)
    assert.deepEqual([...options.applicationServerKey], [0, 1, 2, 3, 4], 'the key as bytes')
    const post = w.requests[1]
    assert.equal(post.contentType, 'application/json')
    assert.deepEqual(post.body, {
      endpoint: 'https://web.push.apple.com/fresh-4321',
      keys: { p256dh: 'new-p256', auth: 'new-auth' },
      user_agent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X)',
      replace_endpoint: 'https://web.push.apple.com/old-1234',
    })
  }))

test('sw: pushsubscriptionchange with a new subscription the browser made already only hands it over', (t) => {
  const keys = { p256dh: 'made-p', auth: 'made-a' }
  const made = { endpoint: 'https://web.push.apple.com/made-7777', toJSON: () => ({ keys }) }
  return withWorker(t, { subscription: made }, async (w) => {
    await w.run('pushsubscriptionchange', { oldSubscription: { endpoint: 'https://web.push.apple.com/old-1234' } })
    assert.deepEqual(
      w.requests.map((r) => [r.method, r.url]),
      [['POST', '/api/notify/push']],
      'no key is needed and nothing is subscribed again',
    )
    assert.equal((w.requests[0].body as { endpoint: string }).endpoint, 'https://web.push.apple.com/made-7777')
    assert.equal((w.requests[0].body as { replace_endpoint: string }).replace_endpoint, 'https://web.push.apple.com/old-1234')
  })
})

test('sw: pushsubscriptionchange with Hearth out of reach hands nothing over and says so', (t) =>
  withWorker(t, { api: () => new Response('', { status: 503 }) }, async (w) => {
    await assert.rejects(w.run('pushsubscriptionchange', { oldSubscription: null }), /push info: HTTP 503/)
    assert.deepEqual(w.requests.map((r) => r.method), ['GET'])
  }))

test('sw: pushsubscriptionchange without an old subscription is a plain new subscription', (t) =>
  withWorker(t, { publicKey: 'AAECAwQ' }, async (w) => {
    await w.run('pushsubscriptionchange', { oldSubscription: null })
    assert.equal('replace_endpoint' in (w.requests[1].body as object), false)
  }))
