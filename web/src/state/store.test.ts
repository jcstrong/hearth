import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
import type { Layout, LayoutItem, Theme } from '../lib/types'
import {
  LOAD_RETRY,
  closeBoardMenu,
  closeLibraryMenu,
  closeSearch,
  closeSettings,
  DEFAULT_DEVICE,
  dismissToast,
  enterEdit,
  exitEdit,
  getState,
  handleServerEvent,
  loadAll,
  openBoardMenu,
  openLibraryMenu,
  openSearch,
  openSettings,
  onServerEvent,
  resetState,
  retryDelayMs,
  setConnection,
  setDevice,
  setLayout,
  setState,
  setTheme,
  setUI,
  showToast,
  subscribe,
  toHerr,
  updateDraft,
} from './store'
import { ApiError } from '../lib/api'

const item = (id: string): LayoutItem => ({ key: 'app:' + id, kind: 'app', app_id: id, size: 'icon' })
const layout = (version: number, ids: string[] = ['a', 'b']): Layout => ({
  id: 'desktop-horizontal',
  device: 'desktop',
  flow: 'horizontal',
  version,
  grid: { cols: 12, band_rows: 6 },
  items: ids.map(item),
  hidden: ['h'],
  placements: [],
})

beforeEach(() => resetState())

test('setState merges, notifies, and ignores an empty patch', () => {
  let calls = 0
  const off = subscribe(() => calls++)
  setState({ boot: 'ready' })
  assert.equal(getState().boot, 'ready')
  setState({})
  setState((s) => ({ boot: s.boot === 'ready' ? 'error' : 'ready' }))
  assert.equal(getState().boot, 'error')
  assert.equal(calls, 2)
  off()
  setState({ boot: 'ready' })
  assert.equal(calls, 2, 'unsubscribed')
})

test('setUI patches only the ui slice', () => {
  setState({ boot: 'ready' })
  setUI({ focusKey: 'app:a' })
  setUI({ panel: 'appearance' })
  assert.equal(getState().ui.focusKey, 'app:a')
  assert.equal(getState().ui.panel, 'appearance')
  assert.equal(getState().boot, 'ready')
})

test('toast: show replaces, dismiss respects the id', () => {
  const a = showToast('first')
  const b = showToast('second', { actionLabel: '撤销', timeout: 10000 })
  assert.notEqual(a, b)
  assert.equal(getState().ui.toast?.message, 'second')
  assert.equal(getState().ui.toast?.timeout, 10000)
  dismissToast(a) // a is gone already: must not close b
  assert.equal(getState().ui.toast?.message, 'second')
  dismissToast(b)
  assert.equal(getState().ui.toast, null)
  assert.equal(showToast('x') > b, true)
  assert.equal(getState().ui.toast?.timeout, 4000)
  const c = showToast('err', { copyable: true, copyText: 'full err' })
  assert.equal(c > b, true)
  assert.equal(getState().ui.toast?.copyable, true)
  assert.equal(getState().ui.toast?.copyText, 'full err')
  assert.equal(getState().ui.toast?.timeout, 8000)
  dismissToast()
  assert.equal(getState().ui.toast, null)
})

test('enterEdit copies the layout into a draft; exitEdit drops it', () => {
  assert.equal(enterEdit(), false, 'no layout yet')
  setState({ layout: layout(7) })
  setUI({ menu: { key: 'app:a', x: 1, y: 2 }, preview: { key: 'app:a' } })
  assert.equal(enterEdit(), true)
  const e = getState().edit
  assert.ok(e)
  assert.equal(e.baseVersion, 7)
  assert.equal(e.stale, false)
  assert.deepEqual(e.draft.items.map((i) => i.key), ['app:a', 'app:b'])
  assert.deepEqual(e.draft.hidden, ['h'])
  assert.notEqual(e.draft.items, getState().layout?.items, 'draft is a copy')
  assert.equal(getState().ui.menu, null)
  assert.equal(getState().ui.preview, null)
  assert.equal(enterEdit(), false, 'already editing')
  exitEdit()
  assert.equal(getState().edit, null)
})

test('updateDraft replaces the draft, skips no-ops and does nothing outside edit mode', () => {
  updateDraft((d) => ({ ...d, hidden: ['x'] })) // not editing: ignored
  assert.equal(getState().edit, null)
  setState({ layout: layout(1) })
  enterEdit()
  let calls = 0
  subscribe(() => calls++)
  updateDraft((d) => d)
  assert.equal(calls, 0)
  updateDraft((d) => ({ ...d, items: d.items.slice(1) }))
  assert.deepEqual(getState().edit?.draft.items.map((i) => i.key), ['app:b'])
  assert.equal(calls, 1)
  assert.equal(getState().layout?.items.length, 2, 'the shown layout is untouched')
})

test('setLayout ignores an older version of the same layout', () => {
  setLayout(layout(5, ['a']))
  setLayout(layout(4, ['b']))
  assert.deepEqual(getState().layout?.items.map((i) => i.key), ['app:a'])
  setLayout(layout(6, ['c']))
  assert.deepEqual(getState().layout?.items.map((i) => i.key), ['app:c'])
  setLayout({ ...layout(1, ['z']), id: 'phone-vertical' }) // another layout always wins
  assert.equal(getState().layout?.id, 'phone-vertical')
})

test('setTheme ignores an older version', () => {
  const t = (version: number): Theme => ({
    version,
    params: { scheme: 'ink', neutral: 'auto', card: 'tonal', radius: 12, gap: 12, icons: 'color', mode: 'system', flow: 'horizontal' },
    tokens: { light: {}, dark: {} },
    palettes: [],
  })
  setTheme(t(3))
  setTheme(t(2))
  assert.equal(getState().theme?.version, 3)
  setTheme(t(4))
  assert.equal(getState().theme?.version, 4)
})

test('layout.changed during an edit marks the draft stale only when the version is newer', () => {
  setState({ layout: layout(3) })
  enterEdit()
  const off = onServerEvent(() => {})
  // Not the layout on screen: ignored.
  handleServerEvent({ type: 'layout.changed', data: { layout_id: 'phone-vertical', version: 9, actor: 'agent:x' } })
  assert.equal(getState().edit?.stale, false)
  // Same or older version than the draft's base: not stale.
  handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 3, actor: 'user' } })
  assert.equal(getState().edit?.stale, false)
  handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 4, actor: 'agent:x' } })
  assert.equal(getState().edit?.stale, true)
  off()
})

test('server events reach onServerEvent listeners until they unsubscribe', () => {
  const seen: string[] = []
  const off = onServerEvent((e) => seen.push(e.type))
  handleServerEvent({ type: 'theme.changed', data: { version: 1, actor: 'user' } })
  off()
  handleServerEvent({ type: 'theme.changed', data: { version: 2, actor: 'user' } })
  assert.deepEqual(seen, ['theme.changed'])
})

test('toHerr', () => {
  assert.deepEqual(toHerr(new ApiError(409, { code: 'c', message: 'm', fix_hint: 'h' })), { code: 'c', message: 'm', fix_hint: 'h' })
  assert.deepEqual(toHerr(new Error('boom')), { code: 'unknown', message: 'boom' })
  assert.deepEqual(toHerr('text'), { code: 'unknown', message: 'text' })
})

// ---- V1 (batch plan §4.3) ----

type Reply = { status: number; body: unknown }

/** Replaces fetch for one test: answers from routes ("GET /api/x") and records every call. */
function stubFetch(routes: Record<string, Reply>): { calls: string[]; restore: () => void } {
  const real = globalThis.fetch
  const realWarn = console.warn
  const calls: string[] = []
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://test.local')
    const key = `${(init?.method ?? 'GET').toUpperCase()} ${url.pathname}`
    calls.push(key)
    const r = routes[key] ?? { status: 404, body: { code: 'not_found', message: 'no route' } }
    return new Response(JSON.stringify(r.body), { status: r.status })
  }) as typeof fetch
  console.warn = () => {}
  return {
    calls,
    restore: () => {
      globalThis.fetch = real
      console.warn = realWarn
    },
  }
}

const settle = () => new Promise((r) => setTimeout(r, 0))

const M3_BACKEND: Record<string, Reply> = {
  'GET /api/system/info': { status: 200, body: { hostname: 'home-server', version: 'v0.3.0' } },
  'GET /api/ui/apps': { status: 200, body: [{ id: 'a', name: 'A', icon: { type: 'glyph', glyph: { char: 'A', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } } }] },
  'GET /api/theme': {
    status: 200,
    body: { version: 1, params: { scheme: 'ink', neutral: 'auto', card: 'tonal', radius: 12, gap: 12, icons: 'color', mode: 'system', flow: 'horizontal' }, tokens: { light: {}, dark: {} }, palettes: [] },
  },
  'GET /api/changes': { status: 200, body: [] },
}

test('loadAll on an M3 backend: boot is ready, V1 data stays null, apps get V1 defaults', async () => {
  const f = stubFetch(M3_BACKEND)
  try {
    await loadAll()
    await settle()
    const s = getState()
    assert.equal(s.boot, 'ready')
    assert.equal(s.settings, null)
    assert.equal(s.recent, null)
    assert.equal(s.diagnostics, null)
    assert.equal(s.unread, 0)
    assert.equal(s.apps[0].kind, 'service')
    assert.equal(s.apps[0].source, 'cli')
    assert.deepEqual(s.apps[0].widgets, [])
    for (const route of ['GET /api/settings', 'GET /api/notifications/recent', 'GET /api/diagnostics']) {
      assert.ok(f.calls.includes(route), `${route} attempted`)
    }
  } finally {
    f.restore()
  }
})

test('loadAll on a V1 backend fills settings, recent (and unread) and diagnostics', async () => {
  const recent = { items: [], unread: 3, seen_id: 39, outlet: { configured: true } }
  const settings = { display_name: '', favicon: '', favicon_href: '/logo.svg', hostname: 'home-server', version: 0 }
  const diagnostics = { checked_at: 1, summary: 'ok', checks: [] }
  const f = stubFetch({
    ...M3_BACKEND,
    'GET /api/settings': { status: 200, body: settings },
    'GET /api/notifications/recent': { status: 200, body: recent },
    'GET /api/diagnostics': { status: 200, body: diagnostics },
  })
  try {
    await loadAll()
    await settle()
    assert.deepEqual(getState().settings, settings)
    assert.deepEqual(getState().recent, recent)
    assert.equal(getState().unread, 3)
    assert.deepEqual(getState().diagnostics, diagnostics)
  } finally {
    f.restore()
  }
})

test('V1 events: what each one refetches', async () => {
  const f = stubFetch({
    'GET /api/settings': { status: 200, body: { display_name: 'x', favicon: '', favicon_href: '/logo.svg', hostname: 'h', version: 1 } },
    'GET /api/notifications/recent': { status: 200, body: { items: [], unread: 5, seen_id: 0, outlet: { configured: false } } },
    'GET /api/candidates': { status: 200, body: [] },
    'GET /api/deleted-apps': { status: 200, body: [] },
    'GET /api/changes': { status: 200, body: [] },
  })
  const change = (kind: 'settings' | 'theme') => ({
    type: 'change.recorded' as const,
    data: { id: 'chg_1', actor: 'user', kind, target: kind, summary: 's', created_at: 1 },
  })
  try {
    handleServerEvent({ type: 'ping', data: {} })
    await settle()
    assert.deepEqual(f.calls, [], 'ping: nothing')

    handleServerEvent(change('theme'))
    await settle()
    assert.deepEqual(f.calls, ['GET /api/changes'], 'other kinds: changes only')
    f.calls.length = 0
    handleServerEvent(change('settings'))
    await settle()
    // The name falls back to system.display_name when it is cleared, so that follows a settings change too.
    assert.deepEqual(f.calls.sort(), ['GET /api/changes', 'GET /api/settings', 'GET /api/system/info'])
    assert.equal(getState().settings?.display_name, 'x')
    f.calls.length = 0

    handleServerEvent({ type: 'notifications.changed', data: { latest_id: 9, unread: 2 } })
    assert.equal(getState().unread, 2, 'unread set at once')
    await settle()
    assert.deepEqual(f.calls, ['GET /api/ui/apps'], 'bell closed: only the app list follows, for the badge on the block')
    f.calls.length = 0
    setUI({ bell: true })
    handleServerEvent({ type: 'notifications.changed', data: { latest_id: 10, unread: 3 } })
    await settle()
    assert.deepEqual(f.calls.sort(), ['GET /api/notifications/recent', 'GET /api/ui/apps'], 'bell open: both')
    assert.equal(getState().unread, 5, 'then follows recent.unread')
    f.calls.length = 0

    handleServerEvent({ type: 'candidates.changed', data: { count: 4 } })
    await settle()
    assert.deepEqual(f.calls, [], 'library closed: nothing')
    setUI({ panel: 'library' })
    handleServerEvent({ type: 'candidates.changed', data: { count: 4 } })
    await settle()
    // A candidate put under 已删除 is a change of both lists.
    assert.deepEqual(f.calls, ['GET /api/candidates', 'GET /api/deleted-apps'])
    assert.deepEqual(getState().candidates, [])
    assert.deepEqual(getState().deleted, [])
    f.calls.length = 0
    handleServerEvent({ type: 'apps.changed', data: {} })
    await settle()
    assert.deepEqual(f.calls.sort(), ['GET /api/changes', 'GET /api/deleted-apps', 'GET /api/ui/apps'], 'library open: the deleted list follows the apps')
  } finally {
    f.restore()
  }
})

test('a failing refresh keeps the old value', async () => {
  const f = stubFetch({})
  try {
    const recent = { items: [], unread: 1, seen_id: 0, outlet: { configured: true } }
    setState({ recent, unread: 1 })
    setUI({ bell: true })
    handleServerEvent({ type: 'notifications.changed', data: { latest_id: 3, unread: 2 } })
    await settle()
    assert.equal(getState().recent, recent)
    assert.equal(getState().unread, 2)
  } finally {
    f.restore()
  }
})

test('openSettings closes menu, preview and bell; closeSettings', () => {
  setUI({ menu: { key: 'app:a', x: 0, y: 0 }, preview: { key: 'app:a' }, bell: true, panel: 'snapshots' })
  openSettings({ page: 'app', appId: 'a' })
  const ui = getState().ui
  assert.deepEqual(ui.settings, { page: 'app', appId: 'a' })
  assert.equal(ui.menu, null)
  assert.equal(ui.preview, null)
  assert.equal(ui.bell, false)
  assert.equal(ui.panel, 'snapshots', 'panels are left alone')
  closeSettings()
  assert.equal(getState().ui.settings, null)
})

test('openSettings remembers where the focus goes back to; closeSettings forgets it', () => {
  openSettings({ page: 'app', appId: 'a' })
  assert.equal(getState().ui.settingsReturn, null, 'no target: the element with the focus')
  closeSettings()
  openSettings({ page: 'app', appId: 'a' }, { key: 'app:a' })
  assert.deepEqual(getState().ui.settingsReturn, { key: 'app:a' })
  assert.equal(getState().ui.settings?.page, 'app')
  closeSettings()
  assert.equal(getState().ui.settings, null)
  assert.equal(getState().ui.settingsReturn, null)
})

test('the panel menu, the board menu and the search', () => {
  setUI({ menu: { key: 'app:a', x: 1, y: 2 }, bell: true, preview: { key: 'app:a' } })
  openLibraryMenu({ id: 'p-ha', x: 10, y: 20 })
  assert.deepEqual(getState().ui.libraryMenu, { id: 'p-ha', x: 10, y: 20 })
  assert.deepEqual(getState().ui.menu, { key: 'app:a', x: 1, y: 2 }, 'opening it closes nothing by itself')
  closeLibraryMenu()
  assert.equal(getState().ui.libraryMenu, null)

  openBoardMenu({ x: 3, y: 4 })
  assert.deepEqual(getState().ui.boardMenu, { x: 3, y: 4 })
  openLibraryMenu({ id: 'x', x: 0, y: 0 })
  assert.equal(getState().ui.boardMenu, null, 'the panel menu replaces the board menu')
  closeBoardMenu()

  openSearch()
  const ui = getState().ui
  assert.equal(ui.search, true)
  assert.equal(ui.menu, null, 'the search closes what was open over the board')
  assert.equal(ui.preview, null)
  assert.equal(ui.bell, false)
  closeSearch()
  assert.equal(getState().ui.search, false)
})

test('setDevice and setConnection only notify on a change', () => {
  assert.deepEqual(getState().device, DEFAULT_DEVICE)
  assert.equal(getState().connection, 'open')
  let calls = 0
  const off = subscribe(() => calls++)
  setDevice({ ...DEFAULT_DEVICE })
  setConnection('open')
  assert.equal(calls, 0, 'the same values are not a change')
  setDevice({ cls: 'phone', orientation: 'landscape', rail: 'right' })
  assert.deepEqual(getState().device, { cls: 'phone', orientation: 'landscape', rail: 'right' })
  setConnection('down')
  assert.equal(getState().connection, 'down')
  assert.equal(calls, 2)
  off()
})

test('retryDelayMs: doubles from the base up to the cap', () => {
  assert.deepEqual([0, 1, 2, 3, 4, 9].map((n) => retryDelayMs(n)), [1000, 2000, 4000, 8000, 16_000, 30_000])
  assert.deepEqual([0, 1, 2].map((n) => retryDelayMs(n, 5, 20)), [5, 10, 20])
})

test('loadAll: a failed first load is retried with a growing delay until it succeeds', async () => {
  const saved = { ...LOAD_RETRY }
  LOAD_RETRY.baseMs = 5
  LOAD_RETRY.maxMs = 20
  const realFetch = globalThis.fetch
  const realWarn = console.warn
  let downs = 2
  const calls: string[] = []
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const key = `${(init?.method ?? 'GET').toUpperCase()} ${new URL(String(input), 'http://test.local').pathname}`
    calls.push(key)
    // The first two rounds find the server down; then it answers like an M3 backend.
    if (downs > 0) {
      if (key === 'GET /api/system/info') downs--
      return new Response(JSON.stringify({ code: 'network_error', message: 'server is down' }), { status: 503 })
    }
    const r: Reply = M3_BACKEND[key as keyof typeof M3_BACKEND] ?? { status: 404, body: { code: 'not_found', message: 'no route' } }
    return new Response(JSON.stringify(r.body), { status: r.status })
  }) as typeof fetch
  console.warn = () => {}
  try {
    await loadAll()
    assert.equal(getState().boot, 'error', 'the error card is up after the first failure')
    assert.equal(calls.filter((c) => c === 'GET /api/system/info').length, 1)
    await settle()
    assert.equal(getState().boot, 'error', 'and stays up between retries')
    // Retries after 5 ms and 10 ms; the third round succeeds.
    const until = Date.now() + 2000
    while (getState().boot !== 'ready' && Date.now() < until) await new Promise((r) => setTimeout(r, 5))
    assert.equal(getState().boot, 'ready')
    assert.equal(getState().bootError, null)
    assert.equal(calls.filter((c) => c === 'GET /api/system/info').length, 3)
    assert.deepEqual(getState().apps.map((a) => a.id), ['a'])
    // Once up, a reload that fails is only logged: nothing keeps retrying.
    downs = 5
    await loadAll()
    assert.equal(getState().boot, 'ready', 'the last good data stays on screen')
    await new Promise((r) => setTimeout(r, 40))
    assert.equal(calls.filter((c) => c === 'GET /api/system/info').length, 4)
  } finally {
    LOAD_RETRY.baseMs = saved.baseMs
    LOAD_RETRY.maxMs = saved.maxMs
    globalThis.fetch = realFetch
    console.warn = realWarn
  }
})
