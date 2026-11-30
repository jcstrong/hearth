import { SERVER_EVENT_TYPES, type ServerEvent } from './types'

/** Parses one SSE message; returns null for a payload that is not JSON. */
export function parseServerEvent(type: ServerEvent['type'], data: string): ServerEvent | null {
  try {
    return { type, data: JSON.parse(data) } as ServerEvent
  } catch {
    return null
  }
}

/** Whether the event stream is open. While it is not, the page shows that it may be out of date. */
export type ConnState = 'open' | 'down'

export interface EventsHandlers {
  onEvent: (e: ServerEvent) => void
  /**
   * Called once the stream is open again after it was dropped or replaced:
   * events in the gap are lost, so refetch. Never called before the new
   * stream has actually opened, so a server that is still down does not
   * look like it is back.
   */
  onReconnect?: () => void
  /** The stream opened, or was open and dropped. */
  onState?: (state: ConnState) => void
}

/** No event at all (ping included) for this long while open means the stream is dead. */
export const WATCHDOG_MS = 60_000
/** After the browser itself gives up on the stream, the first retry waits this long; each further one twice as long. */
export const RETRY_BASE_MS = 1_000
export const RETRY_MAX_MS = 30_000
/** EventSource.readyState of a stream the browser will not retry by itself. */
const CLOSED = 2

/** How long to wait before retry number `attempt` (counted from 0). */
export function retryDelayMs(attempt: number, base = RETRY_BASE_MS, max = RETRY_MAX_MS): number {
  return Math.min(max, base * 2 ** Math.max(0, Math.floor(attempt)))
}

type Listener = (ev: Event) => void
interface Listenable {
  addEventListener(type: string, fn: Listener): void
  removeEventListener(type: string, fn: Listener): void
}
interface SourceLike {
  onopen: ((ev: Event) => void) | null
  onerror: ((ev: Event) => void) | null
  /** 0 connecting, 1 open, 2 closed for good; absent on a source that cannot say. */
  readonly readyState?: number
  addEventListener(type: string, fn: Listener): void
  close(): void
}

/** What connectEvents touches in the page; injectable for tests. */
export interface EventsDeps {
  now: () => number
  setTimeout: (fn: () => void, ms: number) => unknown
  clearTimeout: (id: unknown) => void
  doc: Listenable & { visibilityState: string }
  win: Listenable & { EventSource: new (url: string) => SourceLike }
}

function browserDeps(): EventsDeps {
  return {
    now: () => Date.now(),
    setTimeout: (fn, ms) => window.setTimeout(fn, ms),
    clearTimeout: (id) => window.clearTimeout(id as number),
    doc: document,
    win: window as unknown as EventsDeps['win'],
  }
}

/**
 * Subscribes to GET /api/events and keeps the subscription alive:
 *  - After a drop the browser reconnects by itself; when it gives up
 *    (the server answered with an error) the stream is reopened here with a
 *    growing delay. In both cases onReconnect runs once the new stream has
 *    opened, and onState says "down" from the drop until then.
 *  - The page becoming visible, a pageshow from the back/forward cache and
 *    `online` replace the stream; onReconnect runs when the replacement has
 *    opened.
 *  - A watchdog does the same when nothing (ping included) arrived for 60 s
 *    while the stream was open.
 * Returns a function that closes the stream and removes every listener and timer.
 */
export function connectEvents(h: EventsHandlers, url = '/api/events', deps: EventsDeps = browserDeps()): () => void {
  const { now, doc, win } = deps
  let es: SourceLike | null = null
  let watchdog: unknown = null
  let retry: unknown = null
  let retries = 0
  let lastSeen = now()
  let closed = false
  /** Set whenever events may have been lost; the next open then refetches. */
  let resync = false
  /** The state last reported, so each change is reported once. */
  let reported: ConnState = 'open'
  const report = (s: ConnState) => {
    if (reported === s) return
    reported = s
    h.onState?.(s)
  }

  const clearWatchdog = () => {
    if (watchdog !== null) deps.clearTimeout(watchdog)
    watchdog = null
  }
  const clearRetry = () => {
    if (retry !== null) deps.clearTimeout(retry)
    retry = null
  }
  const arm = (ms: number) => {
    watchdog = deps.setTimeout(check, ms)
  }
  // One timer; an event only moves lastSeen, and the timer re-arms for what is left.
  function check() {
    watchdog = null
    if (closed) return
    const idle = now() - lastSeen
    if (idle >= WATCHDOG_MS) reopen()
    else arm(WATCHDOG_MS - idle)
  }

  /** The stream is gone: say so, stop the watchdog and remember that a refetch is due. */
  const drop = () => {
    resync = true
    clearWatchdog()
    report('down')
  }

  function start() {
    const source = new win.EventSource(url)
    es = source
    source.onopen = () => {
      if (es !== source) return
      lastSeen = now()
      retries = 0
      report('open')
      // The first open of the page has nothing to catch up on.
      if (resync) {
        resync = false
        h.onReconnect?.()
      }
      clearWatchdog()
      arm(WATCHDOG_MS)
    }
    source.onerror = () => {
      if (es !== source) return
      drop()
      // After a network error the browser reconnects by itself; after a
      // refused response it closes the stream for good, and the retry is ours.
      if (source.readyState === CLOSED && retry === null && !closed) {
        const delay = retryDelayMs(retries++)
        retry = deps.setTimeout(() => {
          retry = null
          reopen()
        }, delay)
      }
    }
    for (const type of SERVER_EVENT_TYPES) {
      source.addEventListener(type, (ev) => {
        if (es !== source) return
        lastSeen = now()
        const parsed = parseServerEvent(type, (ev as MessageEvent<string>).data)
        if (parsed) h.onEvent(parsed)
      })
    }
  }

  /** Closes the stream and drops every timer of this connection. */
  function stop() {
    es?.close()
    es = null
    clearWatchdog()
    clearRetry()
  }

  function reopen() {
    if (closed) return
    stop()
    drop()
    lastSeen = now()
    start()
    arm(WATCHDOG_MS)
  }

  const onVisibility: Listener = () => {
    if (doc.visibilityState === 'visible') reopen()
  }
  const onPageShow: Listener = (ev) => {
    if ((ev as PageTransitionEvent).persisted) reopen()
  }
  const onOnline: Listener = () => reopen()

  start()
  arm(WATCHDOG_MS)
  doc.addEventListener('visibilitychange', onVisibility)
  win.addEventListener('pageshow', onPageShow)
  win.addEventListener('online', onOnline)

  return () => {
    closed = true
    stop()
    doc.removeEventListener('visibilitychange', onVisibility)
    win.removeEventListener('pageshow', onPageShow)
    win.removeEventListener('online', onOnline)
  }
}
