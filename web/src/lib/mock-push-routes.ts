// The four Web Push routes of the mock (P5.4): GET / POST /api/notify/push,
// DELETE /api/notify/push/{id} and POST /api/notify/push/test. mock.ts owns
// the route table; the subscriptions live in a store of their own, so that
// the mock's db keeps its shape. The rules are the server's: an endpoint and
// its keys are stored but never returned, only the host and the last four
// characters.
import { endpointHint, maskProxy, validPushProxy } from '../notify/push'
import type { DeliveryResult, PushInfo, PushSave, PushSubscriptionInfo } from './types'

interface Stored {
  id: string
  endpoint: string
  keys: { p256dh: string; auth: string }
  name: string
  client: string
  user_agent: string
  created_at: number
  last_ok_at?: number
  last_error?: string
}

interface Store {
  proxy: string
  /** Oldest first. */
  subs: Stored[]
}

// ---------------------------------------------------------------- persistence

const KEY = 'hearth.mock.push'
const VERSION = 1

function load(): Store {
  try {
    if (typeof localStorage === 'undefined') return { proxy: '', subs: [] }
    const parsed = JSON.parse(localStorage.getItem(KEY) ?? 'null') as { v?: number; store?: Store } | null
    const s = parsed?.store
    if (parsed?.v === VERSION && s && typeof s.proxy === 'string' && Array.isArray(s.subs)) return s
  } catch {
    // unreadable: start empty
  }
  return { proxy: '', subs: [] }
}

function save(): void {
  if (typeof window === 'undefined' || typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(KEY, JSON.stringify({ v: VERSION, store }))
  } catch {
    // quota or private mode: the store stays in memory
  }
}

let store: Store = load()

/** Back to no subscription and no proxy, for tests. The mock's own reset keeps them: they are the devices' state, not the home screen's. */
export function resetPush(): void {
  store = { proxy: '', subs: [] }
  save()
}

/** Whether any device receives Web Push: the bell's "an outlet is configured" follows it, as on the server. */
export function pushConfigured(): boolean {
  return store.subs.length > 0
}

// ------------------------------------------------------------------ helpers

const reply = (status: number, body: unknown): Response =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

const refuse = (status: number, code: string, message: string, fixHint: string): Response =>
  reply(status, { code, message, fix_hint: fixHint })

const INVALID = 'use one of: a subscription (endpoint and keys), a rename (id and name), the proxy (proxy)'

function newId(): string {
  const alphabet = 'abcdefghijklmnopqrstuvwxyz234567'
  let s = 'sub_'
  for (let i = 0; i < 10; i++) s += alphabet[Math.floor(Math.random() * 32)]
  return s
}

const text = (v: unknown): string => (typeof v === 'string' ? v : '')

function view(s: Stored): PushSubscriptionInfo {
  const info: PushSubscriptionInfo = { id: s.id, name: s.name, endpoint_hint: endpointHint(s.endpoint), created_at: s.created_at }
  if (s.client) info.client = s.client
  if (s.user_agent) info.user_agent = s.user_agent
  if (s.last_ok_at) info.last_ok_at = s.last_ok_at
  if (s.last_error) info.last_error = s.last_error
  return info
}

function info(): PushInfo {
  const proxy: { configured: boolean; masked?: string } = { configured: store.proxy !== '' }
  if (store.proxy) proxy.masked = maskProxy(store.proxy)
  return {
    // A public key has 65 bytes: 87 base64url characters.
    public_key: 'BPLltGXkTJdVRq9foHFgGCSPmulzf4rtGlGhP0rLEOJtTAbxBhTPOTPhUZbkkViWbYnoaCfpRWLDT7xYuizQ8QA',
    subscriptions: store.subs.slice().reverse().map(view),
    proxy,
  }
}

function subscription(body: PushSave): Response | 'created' | 'refreshed' {
  const endpoint = text(body.endpoint).trim()
  const keys = body.keys
  let host = ''
  try {
    const u = new URL(endpoint)
    if (u.protocol === 'http:' || u.protocol === 'https:') host = u.host
  } catch {
    host = ''
  }
  if (!host) return refuse(400, 'invalid_argument', 'endpoint must be the URL of a push service', 'pass the subscription endpoint as the browser gave it')
  if (!keys || !keys.p256dh || !keys.auth) return refuse(400, 'invalid_argument', 'keys are required with an endpoint', 'send keys.p256dh and keys.auth as the browser gave them')
  const name = text(body.name).trim() || '未命名设备'
  if ([...name].length > 64) return refuse(400, 'invalid_argument', 'a device name is limited to 64 characters', 'shorten the name')
  const replace = text(body.replace_endpoint).trim()
  const same = store.subs.find((s) => s.endpoint === endpoint)
  if (same) {
    Object.assign(same, { keys, name, client: text(body.client).trim().slice(0, 80), user_agent: text(body.user_agent).trim().slice(0, 512) })
    const old = store.subs.find((s) => s.endpoint === replace && s !== same)
    if (old) store.subs = store.subs.filter((s) => s !== old)
    save()
    return 'refreshed'
  }
  const moved = replace ? store.subs.find((s) => s.endpoint === replace) : undefined
  if (moved) {
    // The same device with a new subscription: the row is moved, not replaced.
    Object.assign(moved, { endpoint, keys })
    const agent = text(body.user_agent).trim().slice(0, 512)
    if (agent) moved.user_agent = agent
    save()
    return 'refreshed'
  }
  store.subs.push({
    id: newId(),
    endpoint,
    keys: { p256dh: keys.p256dh, auth: keys.auth },
    name,
    client: text(body.client).trim().slice(0, 80),
    user_agent: text(body.user_agent).trim().slice(0, 512),
    created_at: Date.now(),
  })
  save()
  return 'created'
}

function rename(id: string, rawName: unknown): Response {
  const name = text(rawName).trim()
  if (!name || [...name].length > 64) return refuse(400, 'invalid_argument', 'a device name of 1 to 64 characters is required', 'send {"id":"sub_…","name":"客厅 iPad"}')
  const row = store.subs.find((s) => s.id === id)
  if (!row) return refuse(404, 'subscription_not_found', `no Web Push subscription with id ${id}`, 'GET /api/notify/push lists the subscriptions')
  row.name = name
  save()
  return reply(200, info())
}

// ------------------------------------------------------------------- routes

/** GET /api/notify/push */
export function pushInfo(): PushInfo {
  return info()
}

/** Whether a push proxy was accepted; shared with the validation of the save route. */
export { validPushProxy }

/** POST /api/notify/push: a subscription (201 when added, 200 when refreshed), a rename, or the proxy; each answers with the whole state. */
export function savePush(body: PushSave): Response {
  const endpoint = text(body.endpoint).trim()
  const id = text(body.id).trim()
  const hasKeys = body.keys !== undefined
  if (body.proxy !== undefined && !endpoint && !id) {
    const raw = text(body.proxy).trim()
    if (raw && !validPushProxy(raw)) return refuse(400, 'invalid_argument', 'the proxy must be an http, https or socks5 address', 'e.g. http://192.168.1.2:7890 or socks5://127.0.0.1:1080; an empty string clears it')
    store.proxy = raw
    save()
    return reply(200, info())
  }
  if (endpoint && !id && body.proxy === undefined) {
    const done = subscription(body)
    return done === 'created' ? reply(201, info()) : done === 'refreshed' ? reply(200, info()) : done
  }
  if (id && !endpoint && body.proxy === undefined && !hasKeys) return rename(id, body.name)
  return refuse(400, 'invalid_argument', 'send a subscription (endpoint and keys), a rename (id and name) or the proxy (proxy), one at a time', INVALID)
}

/** DELETE /api/notify/push/{id} */
export function removePush(id: string): Response {
  const row = store.subs.find((s) => s.id === id)
  if (!row) return refuse(404, 'subscription_not_found', `no Web Push subscription with id ${id}`, 'GET /api/notify/push lists the subscriptions')
  store.subs = store.subs.filter((s) => s !== row)
  save()
  return reply(200, {})
}

/** POST /api/notify/push/test: one subscription by id, or every one. Nothing is recorded. */
export function testPush(id: unknown): Response | DeliveryResult[] {
  const one = typeof id === 'string' ? id : ''
  let targets = store.subs.slice().reverse()
  if (one) {
    targets = targets.filter((s) => s.id === one)
    if (targets.length === 0) return refuse(404, 'subscription_not_found', `no Web Push subscription with id ${one}`, 'GET /api/notify/push lists the subscriptions')
  }
  if (targets.length === 0) return refuse(503, 'no_outlet_configured', 'no Web Push subscription is configured, so there is nowhere to deliver', 'open Web Push in the notification settings')
  const now = Date.now()
  const out = targets.map((s): DeliveryResult => {
    s.last_ok_at = now
    delete s.last_error
    return { device: s.name, status: 'ok', attempts: 1 }
  })
  save()
  return out
}
