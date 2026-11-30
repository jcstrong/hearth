import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ApiError, api, iconUrl, normalizeHomeApp, parseErrorBody } from './api'
import type { HomeApp } from './types'

test('parseErrorBody: flat error body (M3 routes)', () => {
  const body = JSON.stringify({ code: 'layout_conflict', message: '布局已被修改', fix_hint: '重新 GET' })
  assert.deepEqual(parseErrorBody(409, body), { code: 'layout_conflict', message: '布局已被修改', fix_hint: '重新 GET' })
})

test('parseErrorBody: wrapped error body (M1/M2 routes)', () => {
  const body = JSON.stringify({ error: { code: 'app_not_found', message: 'no such app', fix_hint: 'list apps' } })
  assert.deepEqual(parseErrorBody(404, body), { code: 'app_not_found', message: 'no such app', fix_hint: 'list apps' })
})

test('parseErrorBody: anything else becomes a generic error with the status', () => {
  const table: { name: string; status: number; text: string; code: string; hint: boolean }[] = [
    { name: 'html from a proxy', status: 502, text: '<html>Bad Gateway</html>', code: 'http_502', hint: true },
    { name: 'empty body', status: 404, text: '', code: 'http_404', hint: false },
    { name: 'json without code', status: 400, text: '{"message":"x"}', code: 'http_400', hint: false },
    { name: 'numeric code (legacy shape)', status: 400, text: '{"code":400,"message":"x"}', code: 'http_400', hint: false },
  ]
  for (const t of table) {
    const e = parseErrorBody(t.status, t.text)
    assert.equal(e.code, t.code, t.name)
    assert.ok(e.message.length > 0, t.name)
    assert.equal(e.fix_hint !== undefined, t.hint, t.name)
  }
  assert.equal(parseErrorBody(0, '').code, 'network_error')
})

test('ApiError carries code, hint and status', () => {
  const e = new ApiError(409, { code: 'revert_conflict', message: 'm', fix_hint: 'h' })
  assert.equal(e.code, 'revert_conflict')
  assert.equal(e.fix_hint, 'h')
  assert.equal(e.status, 409)
  assert.equal(e.message, 'm')
  assert.ok(e instanceof Error)
})

test('iconUrl', () => {
  assert.equal(iconUrl('immich'), '/api/apps/immich/icon')
  assert.equal(iconUrl('immich', 'dark'), '/api/apps/immich/icon?variant=dark')
  assert.equal(iconUrl('a b', 'mono'), '/api/apps/a%20b/icon?variant=mono')
})

// ---- the sizes of a declaration, as the page keeps them ----

/** A page an agent hosted for the preview alone (widget_set with as_preview); `sizes` is what the wire makes of none. */
const PREVIEW_PAGE = { name: 'preview', source: 'page', refresh: 300, page: { hosting: 'hearth', version: 1 } }
/** The other three shapes `hearth app list --json` prints, parsed back: summary:m,l · overview:s,m,l,xl · region-m:m:21600 */
const SUMMARY = { name: 'summary', sizes: ['m', 'l'], refresh: 0 }
const OVERVIEW = { name: 'overview', sizes: ['s', 'm', 'l', 'xl'], refresh: 0 }
const REGION_M = { name: 'region-m', source: 'embed', sizes: ['m'], refresh: 21_600, embed: { url: 'http://192.168.1.10:8080/' } }

const v1App = (widgets: unknown): HomeApp =>
  ({
    id: 'photos',
    name: 'Photos',
    kind: 'link',
    source: 'manual',
    widgets,
    icon: { type: 'emoji', emoji: '📷', glyph: { char: 'P', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
  }) as unknown as HomeApp

test('normalizeHomeApp: every shape a declaration comes in ends with a list of sizes', () => {
  const table: { name: string; sizes: unknown }[] = [
    { name: 'an empty list, as the MCP tool and REST send it', sizes: [] },
    { name: 'null, as a binary that kept a nil slice sends it — the home screen read it as a list and went blank', sizes: null },
    { name: 'no sizes at all', sizes: undefined },
  ]
  for (const t of table) {
    const out = normalizeHomeApp(v1App([SUMMARY, OVERVIEW, REGION_M, { ...PREVIEW_PAGE, sizes: t.sizes }]))
    assert.deepEqual(out.widgets.slice(0, 3), [SUMMARY, OVERVIEW, REGION_M], t.name)
    assert.deepEqual(out.widgets[3], { ...PREVIEW_PAGE, sizes: [] }, t.name)
    assert.equal(out.kind, 'link', t.name)
    assert.equal(out.source, 'manual', t.name)
    assert.equal(out.id, 'photos', t.name)
  }
  // Sizes that are not a list at all are no declaration the server could have sent: dropped, and the rest stand.
  const out = normalizeHomeApp(v1App([SUMMARY, OVERVIEW, REGION_M, { ...PREVIEW_PAGE, sizes: 'm,l' }]))
  assert.deepEqual(out.widgets, [SUMMARY, OVERVIEW, REGION_M], 'the flag syntax, which is not a list')
})

test('normalizeHomeApp: an app that needs nothing is the same object, and so are its declarations', () => {
  const sized = v1App([SUMMARY, OVERVIEW, REGION_M, { ...PREVIEW_PAGE, sizes: [] }])
  assert.equal(normalizeHomeApp(sized), sized)
  const withNull = v1App([SUMMARY, { ...PREVIEW_PAGE, sizes: null }])
  const out = normalizeHomeApp(withNull)
  assert.notEqual(out, withNull, 'the app is rebuilt')
  assert.equal(out.widgets[0], withNull.widgets[0], 'a declaration that needs nothing is kept as it is: the board finds it by identity')
  assert.deepEqual(out.widgets[1].sizes, [])
})

test('a write’s answer carries the app as the page keeps it', async () => {
  const real = globalThis.fetch
  const app = v1App([{ ...PREVIEW_PAGE, sizes: null }])
  globalThis.fetch = (async (input: RequestInfo | URL): Promise<Response> => {
    // A write to the app itself answers with the app; a write to one of its parts wraps it in a result.
    const body = String(input).endsWith('/mute') ? app : { status: 'applied', change_id: 'chg_1', warnings: [], result: app }
    return new Response(JSON.stringify(body), { status: 200 })
  }) as typeof fetch
  try {
    const res = await api.putWidget('photos', 'preview', { source: 'page', sizes: [], as_preview: true })
    assert.equal(res.status, 'applied')
    assert.deepEqual(res.result.widgets[0].sizes, [], 'the app page shows this app straight from the answer')
    const muted = await api.muteApp('photos', null)
    assert.deepEqual(muted.widgets[0].sizes, [])
    assert.equal(muted.id, 'photos')
  } finally {
    globalThis.fetch = real
  }
})

test('the widget routes: what each call sends', async () => {
  const crop = { ref_width: 390, ref_height: 860, x: 20, y: 118, w: 351, h: 157 }
  const calls: { method: string; url: string; body: unknown }[] = []
  const real = globalThis.fetch
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    calls.push({ method: init?.method ?? 'GET', url: String(input), body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined })
    return new Response(JSON.stringify({ status: 'applied', result: { id: 'weather' } }), { status: 200 })
  }) as typeof fetch
  try {
    await api.putWidget('weather', 'region m', { source: 'embed', sizes: ['m'], refresh: 21_600, embed: { url: 'http://127.0.0.1:1/' } })
    await api.putWidget('weather', 'region-m', { source: 'embed', sizes: ['m'] }, true)
    await api.removeWidget('weather', 'region-m')
    await api.putCrop('weather', 'region-m', { size: 'm', crop })
    await api.putCrop('weather', 'region-m', { size: 'l', crop: null }, true)
    await api.embedCheck('weather', 'region-m')
    await api.getWidgetCheck('weather', 'overview')
    await api.postWidgetReports('weather', 'overview', [
      { size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 12, empty: false },
    ])
  } finally {
    globalThis.fetch = real
  }
  assert.deepEqual(calls, [
    {
      method: 'PUT',
      url: '/api/apps/weather/widgets/region%20m',
      body: { source: 'embed', sizes: ['m'], refresh: 21_600, embed: { url: 'http://127.0.0.1:1/' } },
    },
    { method: 'PUT', url: '/api/apps/weather/widgets/region-m', body: { source: 'embed', sizes: ['m'], dry_run: true } },
    { method: 'DELETE', url: '/api/apps/weather/widgets/region-m', body: undefined },
    { method: 'PUT', url: '/api/apps/weather/widgets/region-m/crop', body: { size: 'm', crop } },
    { method: 'PUT', url: '/api/apps/weather/widgets/region-m/crop', body: { size: 'l', crop: null, dry_run: true } },
    { method: 'GET', url: '/api/apps/weather/widgets/region-m/embed-check', body: undefined },
    { method: 'GET', url: '/api/apps/weather/widgets/overview/check', body: undefined },
    {
      method: 'POST',
      url: '/api/apps/weather/widgets/overview/reports',
      body: [{ size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 12, empty: false }],
    },
  ])
})
