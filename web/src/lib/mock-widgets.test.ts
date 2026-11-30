import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
import { embedDemoHtml, embedHangHtml, embedUnreachable, mockTemplateHtml, previewPatch } from './mock-widgets'
import { mockRequest, reset } from './mock'
import { buildPrompt } from './mock-v1'
import type { AppContext, Change, EmbedCheck, HomeApp, WidgetCheckResponse, WidgetCrop, WidgetDecl, WidgetSize, WidgetTemplateKind, WriteResult } from './types'

async function ok<T = unknown>(method: string, path: string, body?: unknown): Promise<T> {
  const r = await mockRequest(method, path, body)
  assert.ok(r.status >= 200 && r.status < 300, `${method} ${path}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  return r.body as T
}
const changes = () => ok<Change[]>('GET', '/api/changes?limit=5')
const widget = async (id: string, name: string): Promise<WidgetDecl | undefined> =>
  (await ok<AppContext>('GET', `/api/apps/${id}/context`)).app.widgets.find((w) => w.name === name)
const appOf = async (id: string): Promise<HomeApp> => (await ok<AppContext>('GET', `/api/apps/${id}/context`)).app
const put = (path: string, body: unknown) => ok<WriteResult<HomeApp>>('PUT', path, body)
const region = (id: string, extra: Record<string, unknown> = {}) =>
  put(`/api/apps/${id}/widgets/region-m`, { source: 'embed', sizes: ['m'], refresh: 21600, embed: { url: PAGE }, ...extra })

const CROP: WidgetCrop = { ref_width: 390, ref_height: 860, x: 20, y: 118, w: 351, h: 157 }
const PAGE = 'http://127.0.0.1:3001/'

beforeEach(() => reset())

test('the seed shows the three kinds of widget', async () => {
  const navidrome = (await widget('navidrome', 'region-m'))!
  assert.equal(navidrome.source, 'embed')
  assert.deepEqual(navidrome.embed?.crops?.m, navidrome.embed?.crop, 'a crop drawn for the size')
  const ctx = await ok<AppContext>('GET', '/api/apps/navidrome/context')
  assert.equal(ctx.app.preview_url, 'http://127.0.0.1:4533/now-playing')
  assert.equal(ctx.app.preview_orientation, 'landscape')

  const kuma = (await widget('uptime-kuma', 'status-public'))!
  assert.equal(kuma.source, 'embed')
  assert.equal(kuma.embed?.crop, undefined)
  assert.equal(kuma.embed?.crops, undefined, 'no crop yet')

  const wide = (await widget('alist', 'region-wide'))!
  assert.deepEqual(wide.sizes, ['m', 'l'], 'one declaration for two sizes')
  assert.deepEqual(Object.keys(wide.embed?.crops ?? {}).sort(), ['l', 'm'])

  const tpl = (await widget('syncthing', 'sync-state'))!
  assert.deepEqual([tpl.source, tpl.template?.kind], ['template', 'metric'])
  const page = (await widget('proxmox', 'overview'))!
  assert.deepEqual([page.source, page.page?.hosting], ['page', 'hearth'])

  // The mock speaks for a server that keeps the preview settings: every app says its orientation,
  // auto while nothing is stored; the address is sent only while it is set.
  const every = await ok<HomeApp[]>('GET', '/api/ui/apps')
  assert.ok(every.length > 10)
  for (const a of every) assert.ok(['auto', 'portrait', 'landscape'].includes(a.preview_orientation ?? ''), `${a.id}: ${String(a.preview_orientation)}`)
  for (const id of ['gitea', 'immich', 'daily']) {
    const { preview_url, preview_orientation } = await appOf(id)
    assert.deepEqual([preview_url, preview_orientation], [undefined, 'auto'], id)
  }
})

test('a region is registered for a size that had no widget, then cropped; the change log undoes both', async () => {
  assert.equal(await widget('gitea', 'region-m'), undefined)
  const registered = await region('gitea')
  assert.equal(registered.status, 'applied')
  assert.ok(registered.change_id)
  const decl = (await widget('gitea', 'region-m'))!
  assert.deepEqual([decl.source, decl.sizes, decl.refresh, decl.embed?.url], ['embed', ['m'], 21600, PAGE])
  assert.equal((await changes())[0].summary, '配置 Gitea 的组件 region-m（embed）')

  const cropped = await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })
  assert.deepEqual(cropped.result.widgets.find((w) => w.name === 'region-m')?.embed?.crops?.m, CROP)
  assert.equal((await changes())[0].summary, '框选 Gitea 的组件 region-m（M）')
  assert.equal((await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })).change_id, undefined, 'the same crop again is no change')

  // Undoing a crop on a widget that was there already: that one change, alone.
  await ok('POST', `/api/changes/${cropped.change_id}/revert`, { cascade: false })
  assert.equal((await widget('gitea', 'region-m'))?.embed?.crops, undefined)
  assert.ok(await widget('gitea', 'region-m'), 'the widget stays')
  // Undoing the registration after that is refused without the cascade: a
  // revert is a change of its own, and two now follow it on the same app.
  const refused = await mockRequest('POST', `/api/changes/${registered.change_id}/revert`, { cascade: false })
  assert.equal(refused.status, 409)
  assert.equal((refused.body as { code: string }).code, 'revert_conflict')
  // With it, everything that followed on the app goes: the size is unconfigured again.
  await ok('POST', `/api/changes/${registered.change_id}/revert`, { cascade: true })
  assert.equal(await widget('gitea', 'region-m'), undefined)
})

test('one undo takes a fresh region and its crop together', async () => {
  const registered = await region('gitea')
  await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })
  // This is what 撤销 after a save does: the registration's change, with the cascade.
  await ok('POST', `/api/changes/${registered.change_id}/revert`, { cascade: true })
  assert.equal(await widget('gitea', 'region-m'), undefined)
  const list = await changes()
  assert.ok(list[0].summary.startsWith('还原：配置 Gitea 的组件 region-m'))
})

test('changing refresh or sizes keeps the crops; another address leaves them behind', async () => {
  await region('gitea')
  await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })
  await region('gitea', { sizes: ['m', 'l'], refresh: 3600 })
  const kept = (await widget('gitea', 'region-m'))!
  assert.deepEqual([kept.refresh, kept.sizes], [3600, ['m', 'l']])
  assert.deepEqual(kept.embed?.crops?.m, CROP, 'framed for this address: kept')
  assert.equal(kept.embed?.crops?.l, undefined, 'the new size has none yet')

  await region('gitea', { sizes: ['m', 'l'], refresh: 3600, embed: { url: 'http://127.0.0.1:3002/' } })
  assert.deepEqual((await widget('gitea', 'region-m'))?.embed, { url: 'http://127.0.0.1:3002/' }, 'framed on the old page: not kept')
})

test('clearing a size takes the default crop out of its way for the others', async () => {
  const wide: WidgetCrop = { ref_width: 390, ref_height: 860, x: 0, y: 0, w: 390, h: 174 }
  await put('/api/apps/gitea/widgets/two', { source: 'embed', sizes: ['m', 'l'], embed: { url: PAGE, crop: wide } })
  await put('/api/apps/gitea/widgets/two/crop', { size: 'm', crop: null })
  const embed = (await widget('gitea', 'two'))!.embed!
  assert.equal(embed.crop, undefined, 'the default is gone')
  assert.equal(embed.crops?.m, undefined, 'm shows the whole page')
  assert.deepEqual(embed.crops?.l, wide, 'l keeps what it showed')
  assert.equal((await changes())[0].summary, '清除 Gitea 的组件 two 在 M 上的框选')
})

test('a crop is refused for another kind of widget, a size it does not cover, or outside its page', async () => {
  const table: { name: string; path: string; body: unknown; status: number; code: string }[] = [
    { name: 'no such widget', path: '/api/apps/gitea/widgets/nope/crop', body: { size: 'm', crop: CROP }, status: 404, code: 'widget_not_found' },
    { name: 'no such app', path: '/api/apps/nobody/widgets/region-m/crop', body: { size: 'm', crop: CROP }, status: 404, code: 'app_not_found' },
    { name: 'a template', path: '/api/apps/syncthing/widgets/sync-state/crop', body: { size: 's', crop: CROP }, status: 400, code: 'invalid_widget' },
    { name: 'a page', path: '/api/apps/proxmox/widgets/overview/crop', body: { size: 'm', crop: CROP }, status: 400, code: 'invalid_widget' },
    { name: 'a size it does not cover', path: '/api/apps/navidrome/widgets/region-m/crop', body: { size: 'l', crop: CROP }, status: 400, code: 'invalid_size' },
    { name: 'not a size', path: '/api/apps/navidrome/widgets/region-m/crop', body: { size: 'icon', crop: CROP }, status: 400, code: 'invalid_size' },
    { name: 'too small', path: '/api/apps/navidrome/widgets/region-m/crop', body: { size: 'm', crop: { ...CROP, w: 10, h: 5 } }, status: 400, code: 'invalid_widget' },
    { name: 'past the page', path: '/api/apps/navidrome/widgets/region-m/crop', body: { size: 'm', crop: { ...CROP, x: 100 } }, status: 400, code: 'invalid_widget' },
  ]
  const before = (await ok<AppContext>('GET', '/api/apps/navidrome/context')).app.widgets
  for (const t of table) {
    const r = await mockRequest('PUT', t.path, t.body)
    assert.equal(r.status, t.status, `${t.name}: ${JSON.stringify(r.body)}`)
    assert.equal((r.body as { code: string }).code, t.code, t.name)
  }
  assert.deepEqual((await ok<AppContext>('GET', '/api/apps/navidrome/context')).app.widgets, before, 'a refused crop changes nothing')
})

test('clearing the only crop leaves no `crops` key, as on the server; the region itself stays', async () => {
  await region('gitea')
  await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })
  const only = await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm' })
  assert.equal(only.status, 'applied')
  const after = only.result.widgets.find((w) => w.name === 'region-m')!
  assert.equal('crops' in after.embed!, false, 'an empty map is not sent')
  assert.equal((await changes())[0].summary, '清除 Gitea 的组件 region-m 在 M 上的框选')
  assert.equal(after.source, 'embed', 'the region itself stays')
  // A crop written again brings the key back.
  await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })
  assert.deepEqual((await widget('gitea', 'region-m'))?.embed?.crops, { m: CROP })
})

test('putting a declaration checks it the way the server does', async () => {
  const table: { name: string; path: string; body: unknown; status: number; code: string }[] = [
    { name: 'bad name', path: '/api/apps/gitea/widgets/Region%20M', body: { source: 'embed', sizes: ['m'] }, status: 400, code: 'invalid_widget' },
    { name: 'no sizes', path: '/api/apps/gitea/widgets/region-m', body: { source: 'embed', sizes: [] }, status: 400, code: 'invalid_widget' },
    { name: 'unknown source', path: '/api/apps/gitea/widgets/region-m', body: { source: 'magic', sizes: ['m'] }, status: 400, code: 'invalid_widget' },
    { name: 'refresh out of range', path: '/api/apps/gitea/widgets/region-m', body: { source: 'embed', sizes: ['m'], refresh: 30 }, status: 400, code: 'invalid_widget' },
    { name: 'embed without an address', path: '/api/apps/system/widgets/region-m', body: { source: 'embed', sizes: ['m'] }, status: 400, code: 'invalid_widget' },
    { name: 'embed with a bad address', path: '/api/apps/gitea/widgets/region-m', body: { source: 'embed', sizes: ['m'], embed: { url: 'ftp://x/' } }, status: 400, code: 'invalid_widget' },
    { name: 'embed with a bad crop', path: '/api/apps/gitea/widgets/region-m', body: { source: 'embed', sizes: ['m'], embed: { url: PAGE, crop: { ...CROP, ref_width: 100 } } }, status: 400, code: 'invalid_widget' },
    { name: 'template without a kind', path: '/api/apps/gitea/widgets/t', body: { source: 'template', sizes: ['m'] }, status: 400, code: 'invalid_widget' },
    { name: 'template with an unknown kind', path: '/api/apps/gitea/widgets/t', body: { source: 'template', sizes: ['m'], template: { kind: 'chart' } }, status: 400, code: 'invalid_widget' },
    { name: 'app-hosted page on a link', path: '/api/apps/github/widgets/p', body: { source: 'page', sizes: ['m'], hosting: 'app' }, status: 409, code: 'app_kind_mismatch' },
    { name: 'a link page Hearth would have to host, with no page', path: '/api/apps/github/widgets/p', body: { source: 'page', sizes: ['m'] }, status: 400, code: 'invalid_widget' },
    { name: 'hosted page without a page', path: '/api/apps/gitea/widgets/p', body: { source: 'page', sizes: ['m'], hosting: 'hearth' }, status: 400, code: 'invalid_widget' },
    { name: 'a size another widget serves', path: '/api/apps/gitea/widgets/other', body: { source: 'page', sizes: ['m'] }, status: 409, code: 'widget_size_taken' },
  ]
  await region('gitea', { refresh: 0 })
  for (const t of table) {
    const r = await mockRequest('PUT', t.path, t.body)
    assert.equal(r.status, t.status, `${t.name}: ${JSON.stringify(r.body)}`)
    assert.equal((r.body as { code: string }).code, t.code, t.name)
    assert.equal(typeof (r.body as { fix_hint?: string }).fix_hint, 'string', `${t.name}: a hint`)
  }
  // A page hosted by Hearth can have its sizes and refresh changed without uploading it again.
  const again = await put('/api/apps/proxmox/widgets/overview', { source: 'page', sizes: ['m', 'l'], refresh: 300 })
  assert.deepEqual(again.result.widgets.find((w) => w.name === 'overview')?.page, { hosting: 'hearth', version: 1 })
  // A source left out is read off what the request carries.
  const inferred = await put('/api/apps/openwrt/widgets/w', { sizes: ['s'], embed: { url: PAGE } })
  assert.equal(inferred.result.widgets.find((w) => w.name === 'w')?.source, 'embed')
  // A dry run says what would be, and leaves everything.
  const dry = await put('/api/apps/openwrt/widgets/w', { sizes: ['s'], template: { kind: 'list' }, dry_run: true })
  assert.equal(dry.status, 'dry_run')
  // As the server's does, its answer carries the plan: the change it would record, with the target before and after.
  assert.equal(dry.plan?.kind, 'app')
  assert.equal(dry.plan?.target, 'app:openwrt')
  assert.equal(dry.plan?.no_change, false)
  const planned = (dry.plan?.after as { widgets: { name: string; source: string }[] }).widgets.find((w) => w.name === 'w')
  assert.equal(planned?.source, 'template')
  assert.equal(((dry.plan?.before as { widgets: { name: string; source: string }[] }).widgets.find((w) => w.name === 'w'))?.source, 'embed')
  assert.equal((await widget('openwrt', 'w'))?.source, 'embed')
})

test('a widget is removed, once asked for real', async () => {
  await region('gitea', { refresh: 0 })
  const dry = await ok<WriteResult<HomeApp>>('DELETE', '/api/apps/gitea/widgets/region-m?dry_run=true')
  assert.equal(dry.status, 'dry_run')
  assert.ok(await widget('gitea', 'region-m'))
  assert.equal((await ok<WriteResult<HomeApp>>('DELETE', '/api/apps/gitea/widgets/region-m')).status, 'applied')
  assert.equal(await widget('gitea', 'region-m'), undefined)
  assert.equal((await changes())[0].summary, '移除 Gitea 的组件 region-m')
  const again = await mockRequest('DELETE', '/api/apps/gitea/widgets/region-m')
  assert.equal(again.status, 404)
  assert.equal((again.body as { code: string }).code, 'widget_not_found')
})

test('the embed check reads what the page would say off its address', async () => {
  const cases: { url: string; check: Partial<EmbedCheck> }[] = [
    { url: PAGE, check: { reachable: true, status: 200, x_frame_options: null, frame_ancestors: null, embeddable: true, reason: 'ok' } },
    { url: PAGE + 'deny', check: { reachable: true, status: 200, x_frame_options: 'DENY', frame_ancestors: null, embeddable: false, reason: 'x_frame_options' } },
    { url: PAGE + 'status/xfo', check: { x_frame_options: 'DENY', reason: 'x_frame_options' } },
    { url: PAGE + 'csp', check: { frame_ancestors: "'self'", embeddable: false, reason: 'frame_ancestors' } },
    { url: PAGE + 'ancestors', check: { reason: 'frame_ancestors' } },
    { url: PAGE + 'down', check: { reachable: false, status: null, embeddable: false, reason: 'unreachable' } },
    { url: PAGE + 'offline', check: { reason: 'unreachable' } },
  ]
  for (const c of cases) {
    await region('gitea', { embed: { url: c.url } })
    const check = await ok<EmbedCheck>('GET', '/api/apps/gitea/widgets/region-m/embed-check')
    assert.equal(check.url, c.url)
    for (const [k, v] of Object.entries(c.check)) assert.deepEqual(check[k as keyof EmbedCheck], v, `${c.url}: ${k}`)
    assert.equal(typeof check.checked_at, 'number')
  }
  const notEmbed = await mockRequest('GET', '/api/apps/syncthing/widgets/sync-state/embed-check')
  assert.equal(notEmbed.status, 400)
  const missing = await mockRequest('GET', '/api/apps/syncthing/widgets/nope/embed-check')
  assert.equal(missing.status, 404)
})

test('the preview settings are written through meta, checked, and undone with the change', async () => {
  const first = await put('/api/apps/gitea/meta', { preview_url: 'http://127.0.0.1:5111/player', preview_orientation: 'portrait' })
  assert.deepEqual([first.result.preview_url, first.result.preview_orientation], ['http://127.0.0.1:5111/player', 'portrait'])
  assert.equal((await changes())[0].summary, '修改 Gitea 的信息')
  // "auto" is the default, kept as nothing and sent back as auto.
  assert.equal((await put('/api/apps/gitea/meta', { preview_orientation: 'auto' })).result.preview_orientation, 'auto')
  assert.deepEqual((await put('/api/apps/gitea/meta', { preview_orientation: '' })).warnings, ['没有变化，未记录变更'], 'auto over auto is not a change')
  // Cleared: the preview shows the app's own page again. The address is left out; the orientation
  // is still sent, as auto, so the sign that the server keeps the settings stays whatever was stored.
  const emptied = (await put('/api/apps/gitea/meta', { preview_url: '' })).result
  assert.equal('preview_url' in emptied, false)
  assert.equal(emptied.preview_orientation, 'auto')

  // Undoing the first write takes the later ones on the same app with it.
  await ok('POST', `/api/changes/${first.change_id}/revert`, { cascade: true })
  const undone = await appOf('gitea')
  assert.equal('preview_url' in undone, false, 'back to no preview address')
  assert.equal(undone.preview_orientation, 'auto')

  const table: { name: string; body: unknown; status: number; code: string }[] = [
    { name: 'not http(s)', body: { preview_url: 'ftp://x/' }, status: 400, code: 'invalid_url' },
    { name: 'relative', body: { preview_url: '/player' }, status: 400, code: 'invalid_url' },
    { name: 'not a string', body: { preview_url: 7 }, status: 400, code: 'invalid_url' },
    { name: 'unknown orientation', body: { preview_orientation: 'square' }, status: 400, code: 'invalid_orientation' },
    { name: 'nothing at all', body: {}, status: 400, code: 'empty_patch' },
  ]
  for (const t of table) {
    const r = await mockRequest('PUT', '/api/apps/gitea/meta', t.body)
    assert.equal(r.status, t.status, t.name)
    assert.equal((r.body as { code: string }).code, t.code, t.name)
  }
})

test('previewPatch: what is kept of the two fields', () => {
  assert.deepEqual(previewPatch({}), {})
  assert.deepEqual(previewPatch({ preview_url: ' http://a/b ' }), { preview_url: 'http://a/b' })
  assert.deepEqual(previewPatch({ preview_url: '' }), { preview_url: '' })
  assert.deepEqual(previewPatch({ preview_orientation: 'auto' }), { preview_orientation: '' })
  assert.deepEqual(previewPatch({ preview_orientation: ' landscape ' }), { preview_orientation: 'landscape' })
  const refused = previewPatch({ preview_url: 'javascript:alert(1)' })
  assert.ok('code' in refused && refused.code === 'invalid_url')
})

test('the prompt names the sizes a region was framed for, as the server does', async () => {
  const line = (app: unknown) => buildPrompt({ app: app as HomeApp, owner: 'user', integrations: [], desktop: 'D', phone: 'P' }).split('\n').find((l) => l.startsWith('- 显示尺寸: '))
  const crop = { ref_width: 390, ref_height: 844, x: 0, y: 0, w: 300, h: 134 }
  const base = { name: 'player', source: 'embed', sizes: ['m', 'l'], refresh: 0, embed: { url: 'https://a.test/' } }
  const app = (widgets: unknown) => ({ id: 'weather', name: '天气助手', kind: 'service', source: 'mcp', widgets })
  const table: { name: string; widgets: unknown; want: string }[] = [
    { name: 'no widget', widgets: [], want: '- 显示尺寸: 只有图标' },
    { name: 'a widget without crops', widgets: [base], want: '- 显示尺寸: player（m、l）' },
    { name: 'one size framed', widgets: [{ ...base, embed: { ...base.embed, crops: { m: crop } } }], want: '- 显示尺寸: player（m、l；已框选 m）' },
    { name: 'the default crop serves every size', widgets: [{ ...base, embed: { ...base.embed, crop } }], want: '- 显示尺寸: player（m、l；已框选 m、l）' },
    {
      name: 'listed in declaration order',
      widgets: [{ ...base, sizes: ['l', 'm'], embed: { ...base.embed, crops: { m: crop, l: crop } } }],
      want: '- 显示尺寸: player（l、m；已框选 l、m）',
    },
    { name: 'a page widget is left alone', widgets: [{ name: 'panel', sizes: ['s'], refresh: 0, page: { hosting: 'hearth', version: 1 } }], want: '- 显示尺寸: panel（s）' },
  ]
  for (const t of table) assert.equal(line(app(t.widgets)), t.want, t.name)
  // And on the seeded app, which comes from what is stored.
  await region('gitea', { refresh: 0 })
  await put('/api/apps/gitea/widgets/region-m/crop', { size: 'm', crop: CROP })
  const prompt = (await ok<AppContext>('GET', '/api/apps/gitea/context')).prompt
  assert.ok(prompt.split('\n').includes('- 显示尺寸: region-m（m；已框选 m）'), prompt)
})

test('the demo page is a whole document that says how wide it is laid out', () => {
  const html = embedDemoHtml('gitea', 'region-m', 768)
  assert.ok(html.startsWith('<!doctype html>'))
  assert.ok(html.includes('参考宽度 768px'))
  assert.ok(html.includes('<b>gitea</b>'))
  assert.ok(embedDemoHtml('<b>x', 'y', 390).includes('<b>&#60;b&#62;x</b>'), 'a name is escaped')
})

test('the demo page can be tried in the interactive preview: a button that counts, a field to type in', () => {
  const html = embedDemoHtml('weather', 'region-m', 390)
  assert.ok(html.includes('id="try-tap"') && html.includes('id="try-count"') && html.includes('id="try-text"'))
  assert.ok(html.includes("document.getElementById('try-tap').onclick"), 'the button counts its presses')
})

test('the page of a service that does not answer never finishes loading', () => {
  const html = embedHangHtml('<b>x', 'y')
  assert.ok(html.startsWith('<!doctype html>'))
  assert.ok(html.includes('window.stop()'), 'the page stops its own loading before the load event')
  assert.ok(html.includes('<title>&#60;b&#62;x'), 'a name is escaped')
})

test('which addresses are of a service that does not answer', () => {
  for (const url of ['http://192.168.1.10:8081/offline/front-door', 'http://192.168.1.10/down/']) assert.equal(embedUnreachable(url), true, url)
  for (const url of ['http://192.168.1.10:3000/deny/main', 'http://192.168.1.10/', '']) assert.equal(embedUnreachable(url), false, url)
})

test('mockTemplateHtml renders all three template kinds across s/m/l/xl without hex literals', () => {
  const tokens = { t1: 'var(--x)', t2: 'var(--y)', t3: 'var(--z)', 'card-2': 'var(--c)', ok: 'var(--o)', warn: 'var(--w)', accent: 'var(--a)', track: 'var(--tr)', line: 'var(--l)' }
  const kinds: WidgetTemplateKind[] = ['metric', 'list', 'status']
  const sizes: WidgetSize[] = ['s', 'm', 'l', 'xl']
  for (const kind of kinds) {
    const decl: WidgetDecl = { name: `tpl-${kind}`, source: 'template', sizes, refresh: 300, template: { kind } }
    for (const size of sizes) {
      const html = mockTemplateHtml('nas', 'NAS', decl, size, 'desktop', 'dark', tokens)
      assert.ok(html.startsWith('<!doctype html>'), `${kind}/${size}`)
      assert.ok(!/#[0-9a-fA-F]{3,8}\b/.test(html), `${kind}/${size} has no hardcoded hex`)
    }
  }
})

test('widget reports POST and check GET validation, sorting, stale tracking and prompt line', async () => {
  // Missing app or widget -> 404.
  assert.equal((await mockRequest('GET', '/api/apps/nobody/widgets/x/check')).status, 404)
  assert.equal((await mockRequest('GET', '/api/apps/proxmox/widgets/nope/check')).status, 404)

  // Validation errors on POST reports.
  const badCases: { name: string; body: unknown; status: number; code: string }[] = [
    { name: 'not an array', body: { size: 'm' }, status: 400, code: 'invalid_argument' },
    { name: 'too many reports', body: Array.from({ length: 17 }, () => ({ size: 'm', device: 'desktop', overflow_x: 0, overflow_y: 0, empty: false })), status: 400, code: 'invalid_argument' },
    { name: 'undeclared size', body: [{ size: 'xl', device: 'desktop', overflow_x: 0, overflow_y: 0, empty: false }], status: 400, code: 'invalid_size' },
    { name: 'bad device', body: [{ size: 'm', device: 'watch', overflow_x: 0, overflow_y: 0, empty: false }], status: 400, code: 'invalid_device' },
    { name: 'bad viewport', body: [{ size: 'm', device: 'desktop', viewport: 'wide', overflow_x: 0, overflow_y: 0, empty: false }], status: 400, code: 'invalid_argument' },
    { name: 'negative overflow', body: [{ size: 'm', device: 'desktop', overflow_x: -1, overflow_y: 0, empty: false }], status: 400, code: 'invalid_argument' },
    { name: 'missing empty', body: [{ size: 'm', device: 'desktop', overflow_x: 0, overflow_y: 0 }], status: 400, code: 'invalid_argument' },
  ]
  for (const c of badCases) {
    const r = await mockRequest('POST', '/api/apps/proxmox/widgets/overview/reports', c.body)
    assert.equal(r.status, c.status, c.name)
    assert.equal((r.body as { code: string }).code, c.code, c.name)
  }

  // Save measurements and verify check + app_context + buildPrompt.
  const saved = await ok<{ saved: number }>('POST', '/api/apps/proxmox/widgets/overview/reports', [
    { size: 'm', device: 'phone', viewport: '390x844', overflow_x: 0, overflow_y: 0, empty: false },
    { size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 12, empty: false },
  ])
  assert.equal(saved.saved, 2)

  // Re-posting same size × device replaces the previous entry.
  await ok('POST', '/api/apps/proxmox/widgets/overview/reports', [
    { size: 'm', device: 'desktop', viewport: '1440x900', overflow_x: 0, overflow_y: 0, empty: false },
  ])

  const check = await ok<WidgetCheckResponse>('GET', '/api/apps/proxmox/widgets/overview/check')
  assert.equal(check.reports.length, 2)
  assert.deepEqual(check.reports.map((r) => `${r.size}/${r.device}`), ['m/desktop', 'm/phone'])
  assert.deepEqual(check.sizes, [{ size: 'm', lint: 'none', measured: 'pass' }])

  const ctx = await ok<AppContext>('GET', '/api/apps/proxmox/context')
  assert.equal(ctx.widget_reports?.length, 2)
  assert.ok(ctx.prompt.includes('- 实测反馈: overview（m · 桌面）无溢出，刚刚；overview（m · 手机）无溢出，刚刚。'))

  // Prompt formatting with overflow, empty, stale, and >20 entries.
  const now = 1_764_153_700_000
  const manyReports = Array.from({ length: 21 }, (_, i) => ({
    widget: 'overview',
    size: 'm' as const,
    device: 'desktop' as const,
    viewport: '1440x900',
    overflow_x: i === 0 ? 4 : 0,
    overflow_y: i === 0 ? 12 : 0,
    empty: i === 1,
    reported_at: now - 180_000,
    stale: i === 2,
  }))
  const promptText = buildPrompt({
    app: ctx.app,
    owner: 'openclaw',
    integrations: [],
    desktop: 'D',
    phone: 'P',
    widgetReports: manyReports,
    now,
  })
  const feedbackLine = promptText.split('\n').find((l) => l.startsWith('- 实测反馈:')) ?? ''
  assert.ok(feedbackLine.includes('overview（m · 桌面）横向溢出 4px、纵向溢出 12px，3分钟前'))
  assert.ok(feedbackLine.includes('overview（m · 桌面）页面空白，3分钟前'))
  assert.ok(feedbackLine.includes('无溢出，3分钟前（早于当前版本，要重新打开主屏才有新的）'))
  assert.ok(feedbackLine.includes('另有 1 条，见 widget_reports'))
})
