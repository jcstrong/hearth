import { test } from 'node:test'
import assert from 'node:assert/strict'
import { connectEvents, parseServerEvent, retryDelayMs, RETRY_BASE_MS, RETRY_MAX_MS, WATCHDOG_MS, type EventsDeps } from './sse'
import type { ServerEvent } from './types'

test('parseServerEvent', () => {
  assert.deepEqual(parseServerEvent('layout.changed', '{"layout_id":"phone-vertical","version":3,"actor":"user"}'), {
    type: 'layout.changed',
    data: { layout_id: 'phone-vertical', version: 3, actor: 'user' },
  })
  assert.deepEqual(parseServerEvent('apps.changed', '{}'), { type: 'apps.changed', data: {} })
  assert.deepEqual(parseServerEvent('ping', '{}'), { type: 'ping', data: {} })
  assert.deepEqual(parseServerEvent('notifications.changed', '{"latest_id":42,"unread":3}'), {
    type: 'notifications.changed',
    data: { latest_id: 42, unread: 3 },
  })
  assert.equal(parseServerEvent('theme.changed', 'not json'), null)
  assert.equal(parseServerEvent('theme.changed', ''), null)
})

test('retryDelayMs: doubles from the base up to the cap', () => {
  assert.equal(RETRY_BASE_MS, 1000)
  assert.equal(RETRY_MAX_MS, 30_000)
  assert.deepEqual([0, 1, 2, 3, 4, 5, 6, 20].map((n) => retryDelayMs(n)), [1000, 2000, 4000, 8000, 16_000, 30_000, 30_000, 30_000])
  assert.equal(retryDelayMs(-3), 1000, 'a negative attempt counts as the first')
  assert.deepEqual([0, 1, 2, 3].map((n) => retryDelayMs(n, 5, 20)), [5, 10, 20, 20])
})

// ---- a fake page: clock, timers, EventSource, document and window ----

type Fn = (ev: Event) => void

class FakeTarget {
  listeners = new Map<string, Set<Fn>>()
  addEventListener(type: string, fn: Fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set())
    this.listeners.get(type)?.add(fn)
  }
  removeEventListener(type: string, fn: Fn) {
    this.listeners.get(type)?.delete(fn)
  }
  emit(type: string, ev: Event) {
    for (const fn of [...(this.listeners.get(type) ?? [])]) fn(ev)
  }
  count(): number {
    let n = 0
    for (const s of this.listeners.values()) n += s.size
    return n
  }
}

function fakePage() {
  let clock = 0
  let seq = 0
  const timers = new Map<number, { at: number; fn: () => void }>()
  const sources: FakeSource[] = []
  class FakeSource extends FakeTarget {
    onopen: ((ev: Event) => void) | null = null
    onerror: ((ev: Event) => void) | null = null
    /** 0 until told otherwise, like a browser that keeps retrying by itself. */
    readyState = 0
    closed = false
    constructor(readonly url: string) {
      super()
      sources.push(this)
    }
    close() {
      this.closed = true
    }
    send(type: string, data: string) {
      this.emit(type, { data } as unknown as Event)
    }
  }
  const doc = Object.assign(new FakeTarget(), { visibilityState: 'visible' })
  const win = Object.assign(new FakeTarget(), { EventSource: FakeSource })
  const deps: EventsDeps = {
    now: () => clock,
    setTimeout: (fn, ms) => {
      timers.set(++seq, { at: clock + ms, fn })
      return seq
    },
    clearTimeout: (id) => {
      timers.delete(id as number)
    },
    doc,
    win,
  }
  /** Moves the clock forward, firing due timers in order. */
  const advance = (ms: number) => {
    const end = clock + ms
    for (;;) {
      const due = [...timers.entries()].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0]
      if (!due) break
      timers.delete(due[0])
      clock = due[1].at
      due[1].fn()
    }
    clock = end
  }
  return { deps, sources, doc, win, timers, advance, live: () => sources.filter((s) => !s.closed) }
}

function connect(page: ReturnType<typeof fakePage>) {
  const events: ServerEvent[] = []
  let reconnects = 0
  const states: string[] = []
  const close = connectEvents(
    {
      onEvent: (e) => events.push(e),
      onReconnect: () => reconnects++,
      onState: (s) => states.push(s),
    },
    '/api/events',
    page.deps,
  )
  return { events, reconnects: () => reconnects, states, close }
}

/** Opens the newest stream, as the browser would once the server answers. */
const opened = (page: ReturnType<typeof fakePage>) => page.sources.at(-1)?.onopen?.(new Event('open'))

test('connectEvents: events are delivered; the first open is not a reconnect', () => {
  const page = fakePage()
  const c = connect(page)
  assert.equal(page.sources.length, 1)
  assert.equal(page.sources[0].url, '/api/events')
  opened(page)
  assert.equal(c.reconnects(), 0)
  assert.deepEqual(c.states, [], 'the page starts out as connected, so the first open is no change to report')
  page.sources[0].send('apps.changed', '{}')
  assert.deepEqual(c.events, [{ type: 'apps.changed', data: {} }])
  c.close()
})

test('connectEvents: after a drop the refetch waits for the stream to be really open', () => {
  const page = fakePage()
  const c = connect(page)
  opened(page)
  // The stream drops. The browser retries by itself (readyState stays 0); nothing is refetched yet.
  page.sources[0].onerror?.(new Event('error'))
  assert.equal(c.reconnects(), 0, 'a dropped stream is not "back"')
  assert.deepEqual(c.states, ['down'])
  // The same stream opens again: now the gap is refetched, and the page learns it is back.
  page.sources[0].onopen?.(new Event('open'))
  assert.equal(c.reconnects(), 1)
  assert.deepEqual(c.states, ['down', 'open'])
  c.close()
})

test('connectEvents: the watchdog reconnects after 60 s without any event, and counts it once the new stream is open', () => {
  const page = fakePage()
  const c = connect(page)
  opened(page)
  page.advance(WATCHDOG_MS - 1)
  assert.equal(page.sources.length, 1, 'not yet')
  page.advance(1)
  assert.equal(page.sources.length, 2, 'new connection')
  assert.equal(page.sources[0].closed, true, 'old one closed')
  assert.equal(c.reconnects(), 0, 'the new stream has not opened yet')
  assert.deepEqual(c.states, ['down'])
  opened(page)
  assert.equal(c.reconnects(), 1)
  assert.deepEqual(c.states, ['down', 'open'])
  c.close()
})

test('connectEvents: pings keep the watchdog quiet', () => {
  const page = fakePage()
  const c = connect(page)
  opened(page)
  for (let i = 0; i < 10; i++) {
    page.advance(25_000)
    page.live()[0].send('ping', '{}')
  }
  assert.equal(page.sources.length, 1)
  assert.equal(c.reconnects(), 0)
  assert.deepEqual(c.events[0], { type: 'ping', data: {} })
  page.advance(WATCHDOG_MS)
  assert.equal(page.sources.length, 2, 'silence after the pings')
  c.close()
})

test('connectEvents: becoming visible, pageshow (persisted) and online replace the stream; each counts when it opens', () => {
  const page = fakePage()
  const c = connect(page)
  opened(page)
  page.doc.visibilityState = 'hidden'
  page.doc.emit('visibilitychange', new Event('visibilitychange'))
  assert.equal(page.sources.length, 1, 'hidden: nothing')
  page.doc.visibilityState = 'visible'
  page.doc.emit('visibilitychange', new Event('visibilitychange'))
  assert.equal(page.sources.length, 2)
  assert.equal(page.sources[0].closed, true)
  assert.equal(c.reconnects(), 0, 'replaced, not yet open')
  opened(page)
  assert.equal(c.reconnects(), 1)

  page.win.emit('pageshow', { persisted: false } as unknown as Event)
  assert.equal(page.sources.length, 2, 'a normal pageshow is the first load')
  page.win.emit('pageshow', { persisted: true } as unknown as Event)
  assert.equal(page.sources.length, 3)
  opened(page)
  page.win.emit('online', new Event('online'))
  assert.equal(page.sources.length, 4)
  opened(page)
  assert.equal(c.reconnects(), 3)
  assert.equal(page.live().length, 1, 'only one stream open')

  // An event from a replaced stream is ignored, and so is its opening.
  page.sources[0].send('apps.changed', '{}')
  page.sources[0].onopen?.(new Event('open'))
  assert.equal(c.events.length, 0)
  assert.equal(c.reconnects(), 3)
  c.close()
})

test('connectEvents: a stream the browser gave up on is retried here with a growing delay', () => {
  const page = fakePage()
  const c = connect(page)
  // The server is down and answers with an error status: the browser closes the stream for good.
  page.sources[0].readyState = 2
  page.sources[0].onerror?.(new Event('error'))
  assert.equal(page.sources.length, 1, 'not retried at once')
  assert.equal(c.reconnects(), 0)
  assert.deepEqual(c.states, ['down'], 'never open: reported as down all the same')

  // Still down: 1 s, 2 s, 4 s …
  for (const [i, wait] of [1000, 2000, 4000].entries()) {
    page.advance(wait - 1)
    assert.equal(page.sources.length, i + 1, `retry ${i + 1} not before ${wait} ms`)
    page.advance(1)
    assert.equal(page.sources.length, i + 2, `retry ${i + 1}`)
    page.sources.at(-1)!.readyState = 2
    page.sources.at(-1)!.onerror?.(new Event('error'))
  }
  assert.equal(c.reconnects(), 0, 'a stream that never opens is never "back"')

  // The fourth retry waits 8 s, and that one gets through.
  page.advance(7999)
  assert.equal(page.sources.length, 4)
  page.advance(1)
  assert.equal(page.sources.length, 5, 'the fourth retry')
  page.sources.at(-1)!.readyState = 1
  opened(page)
  assert.equal(c.reconnects(), 1)
  assert.deepEqual(c.states, ['down', 'open'])

  // The next drop starts the delays over from 1 s.
  page.sources.at(-1)!.readyState = 2
  page.sources.at(-1)!.onerror?.(new Event('error'))
  page.advance(999)
  assert.equal(page.sources.length, 5, 'nothing before 1 s')
  page.advance(1)
  assert.equal(page.sources.length, 6, 'retried after 1 s')
  c.close()
})

test('connectEvents: a second error on a closed stream does not stack retries', () => {
  const page = fakePage()
  const c = connect(page)
  opened(page)
  page.sources[0].readyState = 2
  page.sources[0].onerror?.(new Event('error'))
  page.sources[0].onerror?.(new Event('error'))
  page.sources[0].onerror?.(new Event('error'))
  assert.equal(page.timers.size, 1, 'one retry timer, and no watchdog while down')
  page.advance(1000)
  assert.equal(page.sources.length, 2, 'one new stream')
  assert.equal(page.timers.size, 1, 'the watchdog of the new stream')
  c.close()
})

test('connectEvents: after close nothing reconnects and nothing is left behind', () => {
  const page = fakePage()
  const c = connect(page)
  opened(page)
  c.close()
  assert.equal(page.sources[0].closed, true)
  assert.equal(page.doc.count(), 0, 'document listeners removed')
  assert.equal(page.win.count(), 0, 'window listeners removed')
  assert.equal(page.timers.size, 0, 'watchdog cleared')
  page.advance(10 * WATCHDOG_MS)
  page.doc.emit('visibilitychange', new Event('visibilitychange'))
  page.win.emit('online', new Event('online'))
  assert.equal(page.sources.length, 1)
  assert.equal(c.reconnects(), 0)

  // A stream that fails for good just before close leaves no retry behind either.
  const again = fakePage()
  const d = connect(again)
  again.sources[0].readyState = 2
  again.sources[0].onerror?.(new Event('error'))
  assert.equal(again.timers.size, 1)
  d.close()
  assert.equal(again.timers.size, 0, 'retry cleared')
  again.advance(60_000)
  assert.equal(again.sources.length, 1)
})
