import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { HomeApp, PreviewOrientation, Size, WidgetCrop, WidgetDecl, WidgetEmbed, WidgetSize } from './types'
import {
  PREVIEW_BAR,
  PREVIEW_BAR_NARROW,
  appMark,
  blockContent,
  frameReloadKey,
  frameSrc,
  isPreviewPage,
  largestWidget,
  pageSecure,
  popupShape,
  previewAspect,
  previewMixed,
  previewOf,
  previewStateOf,
  previewTarget,
  previewWidget,
  readPreviewDynamicAspect,
  readPreviewExpanded,
  resolveMode,
  servesSize,
  stripTime,
  widgetFor,
  writePreviewDynamicAspect,
  writePreviewExpanded,
} from './widget'

const status: WidgetDecl = { name: 'status', sizes: ['s', 'm'], refresh: 600 }
const big: WidgetDecl = { name: 'big', sizes: ['m', 'l', 'xl'], refresh: 0 }
const overview: WidgetDecl = { name: 'overview', sizes: ['xl'], refresh: 0 }

test('widgetFor', () => {
  const table: { name: string; widgets: WidgetDecl[]; size: Size; want: WidgetDecl | null }[] = [
    { name: 'icon never has a page', widgets: [status], size: 'icon', want: null },
    { name: 'hit', widgets: [status], size: 's', want: status },
    { name: 'miss', widgets: [status], size: 'l', want: null },
    { name: 'no declarations', widgets: [], size: 'm', want: null },
    { name: 'several declarations: the first that has the size', widgets: [status, big], size: 'm', want: status },
    { name: 'several declarations: a later one', widgets: [status, big], size: 'l', want: big },
  ]
  for (const t of table) assert.equal(widgetFor({ widgets: t.widgets }, t.size), t.want, t.name)
})

test('largestWidget', () => {
  const table: { name: string; widgets: WidgetDecl[]; phone: boolean; want: { decl: WidgetDecl; size: string } | null }[] = [
    { name: 'desktop takes xl', widgets: [status, big], phone: false, want: { decl: big, size: 'xl' } },
    { name: 'phone skips xl', widgets: [status, big], phone: true, want: { decl: big, size: 'l' } },
    { name: 'phone with only xl: none', widgets: [overview], phone: true, want: null },
    { name: 'small only', widgets: [status], phone: false, want: { decl: status, size: 'm' } },
    { name: 'none', widgets: [], phone: false, want: null },
  ]
  for (const t of table) assert.deepEqual(largestWidget({ widgets: t.widgets }, t.phone), t.want, t.name)
})

test('resolveMode (night passes through, system stays between light and dark)', () => {
  assert.equal(resolveMode('night', false), 'night')
  assert.equal(resolveMode('night', true), 'night')
  assert.equal(resolveMode('system', true), 'dark')
})

test('resolveMode', () => {
  const table: { param: 'light' | 'dark' | 'system'; dark: boolean; want: 'light' | 'dark' }[] = [
    { param: 'light', dark: true, want: 'light' },
    { param: 'dark', dark: false, want: 'dark' },
    { param: 'system', dark: true, want: 'dark' },
    { param: 'system', dark: false, want: 'light' },
  ]
  for (const t of table) assert.equal(resolveMode(t.param, t.dark), t.want, `${t.param}/${t.dark}`)
})

test('frameSrc', () => {
  const table: { name: string; args: Parameters<typeof frameSrc>; want: string }[] = [
    {
      name: 'no refresh yet: no r',
      args: ['jjz', 'status', 'm', 'desktop', 'light', 7, 0],
      want: '/w/jjz/status?size=m&device=desktop&mode=light&v=7',
    },
    {
      name: 'after refreshes: r',
      args: ['jjz', 'status', 's', 'phone', 'dark', 7, 3],
      want: '/w/jjz/status?size=s&device=phone&mode=dark&v=7&r=3',
    },
    {
      name: 'path parts are encoded',
      args: ['a b/c', 'x?y', 'xl', 'desktop', 'dark', 0, 0],
      want: '/w/a%20b%2Fc/x%3Fy?size=xl&device=desktop&mode=dark&v=0',
    },
    {
      name: 'interactive preview appends ctx=preview',
      args: ['jjz', 'status', 'm', 'desktop', 'light', 7, 0, 'preview'],
      want: '/w/jjz/status?size=m&device=desktop&mode=light&v=7&ctx=preview',
    },
  ]
  for (const t of table) assert.equal(frameSrc(...t.args), t.want, t.name)
})

test('frameReloadKey: a mock tick must not reset the skeleton', () => {
  const addr = (tick: number) => frameSrc('qbittorrent', 'speed', 's', 'desktop', 'light', 3, tick)
  const srcDoc = '<!doctype html><html><body>mock</body></html>'
  // Mock mode: the srcdoc is deterministic, so the key ignores the tick.
  assert.equal(frameReloadKey(srcDoc, addr(0)), frameReloadKey(srcDoc, addr(1)), 'mock mode: tick changes nothing')
  // Real mode: the tick reaches the address, so the key changes with it.
  assert.notEqual(frameReloadKey(undefined, addr(0)), frameReloadKey(undefined, addr(1)), 'real mode: tick changes the address')
})


// ---- what a block shows, and the interactive preview (P6 C5) ----
const CROP: WidgetCrop = { ref_width: 390, ref_height: 860, x: 16, y: 96, w: 358, h: 160 }
const WIDE: WidgetCrop = { ref_width: 1024, ref_height: 860, x: 0, y: 80, w: 1024, h: 500 }

const region = (sizes: WidgetDecl['sizes'], embed: WidgetEmbed, extra: Partial<WidgetDecl> = {}): WidgetDecl => ({
  name: `region-${sizes[0]}`,
  source: 'embed',
  sizes,
  refresh: 21_600,
  embed,
  ...extra,
})
const page = (sizes: WidgetDecl['sizes'], name = 'overview'): WidgetDecl => ({ name, source: 'page', sizes, refresh: 0 })
const template = (sizes: WidgetDecl['sizes']): WidgetDecl => ({
  name: 'numbers',
  source: 'template',
  sizes,
  refresh: 300,
  template: { kind: 'metric', data_url: 'http://192.168.1.10:8080/api/stats' },
})

test('blockContent: a page region is shown where it has a crop, and nowhere else', () => {
  const table: { name: string; widgets: WidgetDecl[]; size: Parameters<typeof blockContent>[1]; phone?: boolean; want: unknown }[] = [
    { name: 'icon never', widgets: [region(['m'], { url: 'http://192.168.1.10:8080/', crops: { m: CROP } })], size: 'icon', want: null },
    {
      name: 'a crop of its own',
      widgets: [region(['m'], { url: 'http://192.168.1.10:8080/', crops: { m: CROP } })],
      size: 'm',
      want: { kind: 'embed', decl: region(['m'], { url: 'http://192.168.1.10:8080/', crops: { m: CROP } }), size: 'm', crop: CROP },
    },
    { name: 'no crop yet: the logo, like a size without a widget', widgets: [region(['s'], { url: 'http://192.168.1.10:8080/' })], size: 's', want: null },
    { name: "another size's crop does not do", widgets: [region(['m'], { url: 'http://192.168.1.10:8080/', crops: { m: CROP } })], size: 's', want: null },
    { name: 'the default crop stands in for a size', widgets: [region(['m', 'l'], { url: 'http://192.168.1.10:8080/', crop: CROP })], size: 'l', want: { kind: 'embed', decl: region(['m', 'l'], { url: 'http://192.168.1.10:8080/', crop: CROP }), size: 'l', crop: CROP } },
    { name: 'for the preview alone: never on the board', widgets: [region(['m'], { url: 'http://192.168.1.10:8080/', crops: { m: CROP }, preview_only: true })], size: 'm', want: null },
    { name: 'an xl block on a phone is an l block and shows the l selection', widgets: [region(['l', 'xl'], { url: 'http://192.168.1.10:8080/', crops: { l: CROP, xl: WIDE } })], size: 'xl', phone: true, want: { kind: 'embed', decl: region(['l', 'xl'], { url: 'http://192.168.1.10:8080/', crops: { l: CROP, xl: WIDE } }), size: 'l', crop: CROP } },
    { name: 'the same block on a desktop shows the xl selection', widgets: [region(['l', 'xl'], { url: 'http://192.168.1.10:8080/', crops: { l: CROP, xl: WIDE } })], size: 'xl', phone: false, want: { kind: 'embed', decl: region(['l', 'xl'], { url: 'http://192.168.1.10:8080/', crops: { l: CROP, xl: WIDE } }), size: 'xl', crop: WIDE } },
    { name: 'an xl selection alone is nothing for an l block', widgets: [region(['xl'], { url: 'http://192.168.1.10:8080/', crops: { xl: WIDE } })], size: 'xl', phone: true, want: null },
    { name: 'a page of the app own', widgets: [page(['m'])], size: 'm', want: { kind: 'page', decl: page(['m']), size: 'm' } },
    { name: 'a template', widgets: [template(['m'])], size: 'm', want: { kind: 'page', decl: template(['m']), size: 'm' } },
    { name: 'one from before sources: a page', widgets: [{ name: 'old', sizes: ['m'], refresh: 0 }], size: 'm', want: { kind: 'page', decl: { name: 'old', sizes: ['m'], refresh: 0 }, size: 'm' } },
    { name: 'no widget', widgets: [], size: 'm', want: null },
  ]
  for (const t of table) assert.deepEqual(blockContent({ widgets: t.widgets }, t.size, t.phone ?? false), t.want, t.name)
})

const URL_OWN = 'http://192.168.1.10:8080/now/'

test('previewOf: only a preview address makes the preview the whole page', () => {
  const table: { name: string; app: Pick<HomeApp, 'widgets' | 'preview_url'>; phone?: boolean; want: unknown }[] = [
    { name: 'a page region without preview_url shows the card', app: { widgets: [region(['m'], { url: URL_OWN, crops: { m: CROP } })] }, want: { kind: 'card' } },
    { name: 'a page region for the preview alone without preview_url shows the card', app: { widgets: [region(['m'], { url: URL_OWN, preview_only: true })] }, want: { kind: 'card' } },
    {
      name: 'a page region plus an app page without preview_url skips the embed and previews the page widget',
      app: { widgets: [region(['l'], { url: URL_OWN, crops: { l: CROP } }), page(['m'])] },
      want: { kind: 'widget', decl: page(['m']), size: 'm' },
    },
    { name: 'a preview address of its own', app: { widgets: [], preview_url: 'http://192.168.1.10:8080/mobile/' }, want: { kind: 'embed' } },
    { name: 'a blank preview address is none', app: { widgets: [page(['m'])], preview_url: '  ' }, want: { kind: 'widget', decl: page(['m']), size: 'm' } },
    { name: 'the largest page of the app own', app: { widgets: [page(['m']), page(['xl'], 'wide')] }, want: { kind: 'widget', decl: page(['xl'], 'wide'), size: 'xl' } },
    { name: 'on a phone xl is left out', app: { widgets: [page(['m']), page(['xl'], 'wide')] }, phone: true, want: { kind: 'widget', decl: page(['m']), size: 'm' } },
    { name: 'a template is a widget too', app: { widgets: [template(['s'])] }, want: { kind: 'widget', decl: template(['s']), size: 's' } },
    { name: 'no widget: the app card', app: { widgets: [] }, want: { kind: 'card' } },
  ]
  for (const t of table) assert.deepEqual(previewOf(t.app, t.phone ?? false), t.want, t.name)
})

test('previewStateOf: what an agent reads of the preview, by the rule of previewOf (the server says the same)', () => {
  const base = { id: 'plex', widgets: [] as WidgetDecl[] }
  const alone: WidgetDecl = { name: 'preview', source: 'page', sizes: [], refresh: 300, page: { hosting: 'hearth', version: 1 } }
  const table: { name: string; app: Parameters<typeof previewStateOf>[0]; want: unknown }[] = [
    { name: 'nothing', app: base, want: { source: 'default', orientation: 'auto', shows: 'card', hosted_pages: [] } },
    { name: 'only a framed region', app: { ...base, widgets: [region(['m'], { url: URL_OWN, crops: { m: CROP } })] }, want: { source: 'default', orientation: 'auto', shows: 'card', hosted_pages: [] } },
    { name: 'the largest page, by the desktop sizes', app: { ...base, widgets: [page(['m']), page(['xl'], 'wide')] }, want: { source: 'default', orientation: 'auto', shows: 'widget', shown_widget: 'wide', hosted_pages: [] } },
    { name: 'a page hosted for the preview alone is listed, not shown', app: { ...base, widgets: [alone, template(['s'])] }, want: { source: 'default', orientation: 'auto', shows: 'widget', shown_widget: template(['s']).name, hosted_pages: ['preview'] } },
    { name: 'an external address', app: { ...base, preview_url: 'http://192.168.1.10:32400/web/', preview_orientation: 'landscape' }, want: { source: 'external', url: 'http://192.168.1.10:32400/web/', orientation: 'landscape', shows: 'page', hosted_pages: [] } },
    { name: 'the hosted page, set as the preview', app: { ...base, preview_url: '/w/plex/preview', widgets: [alone] }, want: { source: 'hosted', url: '/w/plex/preview', orientation: 'auto', widget: 'preview', shows: 'page', hosted_pages: ['preview'] } },
    { name: 'the hosted page, gone', app: { ...base, preview_url: '/w/plex/preview' }, want: { source: 'hosted', url: '/w/plex/preview', orientation: 'auto', widget: 'preview', missing: true, shows: 'page', hosted_pages: [] } },
    { name: "another app's hosted page", app: { ...base, preview_url: '/w/other/preview', widgets: [alone] }, want: { source: 'hosted', url: '/w/other/preview', orientation: 'auto', missing: true, shows: 'page', hosted_pages: ['preview'] } },
    { name: 'a blank address is none', app: { ...base, preview_url: '  ' }, want: { source: 'default', orientation: 'auto', shows: 'card', hosted_pages: [] } },
  ]
  for (const t of table) assert.deepEqual(previewStateOf(t.app), t.want, t.name)
})

// ---- a page hosted for the preview alone, and the null an older server sends for its sizes ----

/**
 * What `hearth app widget set <app> preview --source page --file … --as-preview`
 * leaves: a page Hearth hosts with no size. `sizes` is what the server sends
 * for them: an empty list, or — from a binary that kept a nil slice — null.
 * On 2026-11-28 the board read that null as a list, threw, and every app
 * disappeared from the home screen.
 */
const previewPage = (sizes: WidgetDecl['sizes'] | null = []): WidgetDecl =>
  ({ name: 'preview', source: 'page', sizes, refresh: 300, page: { hosting: 'hearth', version: 1 } }) as WidgetDecl
const CARD_SIZES: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']

test('servesSize: a declaration serves a size only where its list of sizes says so; without a list it serves none', () => {
  const table: { name: string; decl: Pick<WidgetDecl, 'sizes'>; size: WidgetSize; want: boolean }[] = [
    { name: 'a size it declares', decl: status, size: 's', want: true },
    { name: 'a size it does not declare', decl: status, size: 'xl', want: false },
    { name: 'a page for the preview alone', decl: previewPage(), size: 'm', want: false },
    { name: 'the null an older server sends for no sizes', decl: previewPage(null), size: 'm', want: false },
    { name: 'no sizes at all', decl: { sizes: undefined as unknown as WidgetSize[] }, size: 'm', want: false },
  ]
  for (const t of table) assert.equal(servesSize(t.decl, t.size), t.want, t.name)
})

test('the board finds no page in a declaration without sizes, and does not throw on a null', () => {
  for (const decl of [previewPage([]), previewPage(null)]) {
    for (const size of CARD_SIZES) {
      assert.equal(widgetFor({ widgets: [decl] }, size), null, `${JSON.stringify(decl.sizes)} serves ${size}`)
      assert.equal(blockContent({ widgets: [decl] }, size, false), null, `${JSON.stringify(decl.sizes)} is not drawn on a desktop`)
      assert.equal(blockContent({ widgets: [decl] }, size, true), null, `${JSON.stringify(decl.sizes)} is not drawn on a phone`)
    }
    assert.equal(largestWidget({ widgets: [decl] }, false), null)
    assert.equal(largestWidget({ widgets: [decl] }, true), null)
    // Beside a page with sizes, that one is found and the preview page is passed over.
    assert.equal(widgetFor({ widgets: [decl, big] }, 'l'), big)
    assert.equal(largestWidget({ widgets: [decl, status] }, false)?.decl, status)
    assert.deepEqual(blockContent({ widgets: [decl, page(['m'])] }, 'm', false), { kind: 'page', decl: page(['m']), size: 'm' })
  }
})

test('isPreviewPage: a page with no size, and nothing else', () => {
  assert.equal(isPreviewPage(previewPage()), true)
  assert.equal(isPreviewPage(previewPage(null)), true)
  assert.equal(isPreviewPage({ sizes: [] }), true, 'a page from before declarations had a source')
  assert.equal(isPreviewPage(page(['m'])), false)
  assert.equal(isPreviewPage(status), false)
  assert.equal(isPreviewPage(template(['m'])), false)
  assert.equal(isPreviewPage(region([], { url: URL_OWN })), false, 'a region is never a preview page')
})

test('previewOf: a page for the preview alone is shown through the preview address alone', () => {
  // It has no size, so there is no block to magnify: without the address the preview shows the card.
  assert.deepEqual(previewOf({ widgets: [previewPage()] }, false), { kind: 'card' })
  assert.deepEqual(previewOf({ widgets: [previewPage(null)] }, false), { kind: 'card' }, 'a null does not throw')
  // With the address as_preview writes, the preview is the whole page, loaded from it.
  assert.deepEqual(previewOf({ widgets: [previewPage()], preview_url: '/w/photos/preview' }, false), { kind: 'embed' })
  // Which is where the popup loads the page from: Hearth's own origin.
  const app = { ...OWN, preview_url: '/w/photos/preview', widgets: [previewPage()] }
  assert.deepEqual(previewTarget(app, NAS, false, 'http://hearth.test'), { kind: 'url', url: 'http://hearth.test/w/photos/preview', via: 'declared' })
  assert.equal(previewWidget(app, previewTarget(app, NAS, false, 'http://hearth.test'), NAS, false), null, 'it says nothing of a page region')
})

const REMOTE = 'https://weather.box.tailnet-name.ts.net/'
const OWN: Pick<HomeApp, 'kind' | 'source' | 'url' | 'local_url' | 'remote_url' | 'lan_port'> = {
  kind: 'service',
  source: 'cli',
  local_url: 'http://192.168.1.10:8080/',
  lan_port: 8500,
}
const ELSEWHERE: Pick<HomeApp, 'kind' | 'source' | 'url' | 'local_url' | 'remote_url' | 'lan_port'> = {
  kind: 'link',
  source: 'discovered',
  url: 'https://example.test/dash/',
  local_url: undefined,
  remote_url: undefined,
  lan_port: undefined,
}
/** A link recognised as this machine's address: where it lives is kept as an origin only, the link itself with its path. */
const LINK_HERE = { kind: 'link', source: 'manual', url: 'http://192.168.1.10:8080/now/?v=1', local_url: 'http://192.168.1.10:8080/', remote_url: undefined, lan_port: 8500 } as const
const NAS = 'nas'
const TAILNET_HOST = 'weather.box.tailnet-name.ts.net'

test('previewTarget: the preview address, else the link own address with its path, else where a click opens the app; taken where this device reaches it', () => {
  const table: { name: string; app: Parameters<typeof previewTarget>[0]; secure?: boolean; want: unknown }[] = [
    { name: 'its own preview address is used as it is', app: { ...OWN, remote_url: REMOTE, preview_url: 'https://example.test/mobile/' }, secure: true, want: { kind: 'url', url: 'https://example.test/mobile/', via: 'declared' } },
    { name: 'an address on the app own machine: the access port on an HTTP page', app: { ...OWN, preview_url: 'http://192.168.1.10:8080/now/?v=1#top' }, want: { kind: 'url', url: 'http://nas:8500/now/?v=1#top', via: 'lan' } },
    { name: '…and the tailnet address on an HTTPS page', app: { ...OWN, remote_url: REMOTE, preview_url: 'http://192.168.1.10:8080/now/?v=1' }, secure: true, want: { kind: 'url', url: 'https://weather.box.tailnet-name.ts.net/now/?v=1', via: 'remote' } },
    { name: 'an HTTP page on the app own machine inside an HTTPS one, with no tailnet address: mixed content', app: { ...OWN, preview_url: 'http://192.168.1.10:8080/now/' }, secure: true, want: { kind: 'mixed', url: 'http://nas:8500/now/' } },
    { name: 'without a preview address: where a click opens it', app: OWN, want: { kind: 'url', url: 'http://nas:8500/', via: 'declared' } },
    { name: 'without a preview address on an HTTPS page: the tailnet address', app: { ...OWN, remote_url: REMOTE }, secure: true, want: { kind: 'url', url: REMOTE, via: 'declared' } },
    { name: 'without a preview address on an HTTPS page and without a tailnet address: mixed content', app: OWN, secure: true, want: { kind: 'mixed', url: 'http://nas:8500/' } },
    // A link on this machine: the server keeps only the origin of where it lives, so where a click opens it is the root of the access port. The preview keeps the link's own path.
    { name: 'a link on this machine without a preview address: its own page through the access port, path kept', app: LINK_HERE, want: { kind: 'url', url: 'http://nas:8500/now/?v=1', via: 'lan' } },
    { name: '…the tailnet address on an HTTPS page, path kept', app: { ...LINK_HERE, remote_url: REMOTE }, secure: true, want: { kind: 'url', url: 'https://weather.box.tailnet-name.ts.net/now/?v=1', via: 'remote' } },
    { name: '…an HTTP page on this machine inside an HTTPS one, with no tailnet address: mixed content', app: LINK_HERE, secure: true, want: { kind: 'mixed', url: 'http://nas:8500/now/?v=1' } },
    { name: 'a link to somewhere else without a preview address: its own address as it is', app: ELSEWHERE, want: { kind: 'url', url: 'https://example.test/dash/', via: 'declared' } },
    { name: 'a link to somewhere else without a preview address, an HTTP one inside an HTTPS page: mixed content', app: { ...ELSEWHERE, url: 'http://example.test/dash/' }, secure: true, want: { kind: 'mixed', url: 'http://example.test/dash/' } },
    { name: 'a link to somewhere else', app: { ...ELSEWHERE, preview_url: 'https://example.test/mobile/' }, want: { kind: 'url', url: 'https://example.test/mobile/', via: 'declared' } },
    { name: 'a link to somewhere else, an HTTP one inside an HTTPS page: mixed content', app: { ...ELSEWHERE, preview_url: 'http://example.test/mobile/' }, secure: true, want: { kind: 'mixed', url: 'http://example.test/mobile/' } },
    { name: 'no address this page can open', app: { kind: 'service', source: 'cli', local_url: 'http://127.0.0.1:8080/', remote_url: undefined, lan_port: undefined }, want: null },
    { name: 'an address that is not http(s)', app: { ...OWN, preview_url: 'ftp://192.168.1.10/files/' }, want: { kind: 'invalid' } },
    { name: 'a preview address that is no address', app: { ...OWN, preview_url: 'notaurl' }, want: { kind: 'invalid' } },
  ]
  for (const t of table) assert.deepEqual(previewTarget(t.app, NAS, t.secure ?? false), t.want, t.name)
  // Without an access port the app is reached by its own address, and only from the machine itself.
  const own = { kind: 'service', source: 'cli', local_url: 'http://127.0.0.1:8080/', remote_url: undefined, lan_port: undefined } as const
  assert.deepEqual(previewTarget(own, 'localhost', false), { kind: 'url', url: 'http://127.0.0.1:8080/', via: 'declared' })
})

test('previewMixed: only the app own preview address, an HTTP page inside an HTTPS one, is one the browser blocks', () => {
  const HTTP = 'http://192.168.1.10:8080/now/'
  const table: { name: string; app: Parameters<typeof previewMixed>[0]; secure?: boolean; want: boolean }[] = [
    { name: 'no address: the default preview is not a framed page', app: { ...OWN, remote_url: undefined }, secure: true, want: false },
    { name: 'a blank address counts as none', app: { ...OWN, remote_url: undefined, preview_url: '  ' }, secure: true, want: false },
    { name: 'an HTTP address on an HTTPS page', app: { ...OWN, remote_url: undefined, preview_url: HTTP }, secure: true, want: true },
    { name: 'the same address on an HTTP page loads', app: { ...OWN, remote_url: undefined, preview_url: HTTP }, want: false },
    { name: 'an address on the app own machine goes to its tailnet address on an HTTPS page: it loads', app: { ...OWN, remote_url: REMOTE, preview_url: HTTP }, secure: true, want: false },
    { name: 'an HTTPS address anywhere', app: { ...OWN, remote_url: undefined, preview_url: 'https://example.test/mobile/' }, secure: true, want: false },
    { name: 'a page Hearth hosts is on the page own origin', app: { ...OWN, remote_url: undefined, preview_url: '/w/photos/preview' }, secure: true, want: false },
    { name: 'a link that would be blocked by default is not mixed while its own address can be shown', app: { ...ELSEWHERE, url: 'http://example.test/dash/', preview_url: 'https://example.test/mobile/' }, secure: true, want: false },
  ]
  for (const t of table) assert.equal(previewMixed(t.app, NAS, t.secure ?? false), t.want, t.name)
})

test('previewWidget: the page region the preview page is loaded from, if any', () => {
  const throughPort = { ...OWN, preview_url: 'http://192.168.1.10:8080/now/' }
  const now = region(['m'], { url: 'http://192.168.1.10:8080/now/', crops: { m: CROP } })
  const elsewhere = region(['s'], { url: 'http://192.168.1.20:9000/other/', crops: { s: CROP } })
  const at = (app: Parameters<typeof previewWidget>[0]) => previewWidget(app, previewTarget(app, NAS, false), NAS, false)
  // Both come through the same access port: the region is the preview's.
  assert.equal(at({ ...throughPort, widgets: [now] }), now)
  // Another region on another machine says nothing about the preview's page.
  assert.equal(at({ ...throughPort, widgets: [elsewhere] }), null)
  assert.equal(at({ ...throughPort, widgets: [elsewhere, now] }), now)
  // A preview address somewhere else is nobody's page region.
  assert.equal(at({ ...throughPort, preview_url: 'https://example.test/mobile/', widgets: [now] }), null)
  // A page region that is for the preview alone still says what its page does.
  assert.equal(at({ ...throughPort, widgets: [{ ...now, embed: { ...now.embed!, preview_only: true } }] })?.name, now.name)
  // On HTTPS, a widget's own remote_url resolves to the preview's remote origin.
  const remoteNow = region(['m'], { url: 'http://192.168.1.10:8080/now/', remote_url: `${REMOTE}now/` })
  const httpsApp = { ...OWN, remote_url: REMOTE, widgets: [remoteNow] }
  assert.equal(previewWidget(httpsApp, previewTarget(httpsApp, TAILNET_HOST, true), TAILNET_HOST, true), remoteNow)
  // No page to show: nothing to say.
  const none: Parameters<typeof previewWidget>[0] = { kind: 'service', source: 'cli', local_url: 'http://127.0.0.1:8080/', remote_url: undefined, lan_port: undefined, widgets: [now] }
  assert.deepEqual(previewWidget(none, previewTarget(none, NAS, false), NAS, false), null)
})

test('previewAspect: the setting, else the way the screen is held', () => {
  const table: { setting: PreviewOrientation | undefined; screen: 'portrait' | 'landscape'; want: string }[] = [
    { setting: 'portrait', screen: 'landscape', want: 'portrait' },
    { setting: 'landscape', screen: 'portrait', want: 'landscape' },
    { setting: 'auto', screen: 'portrait', want: 'portrait' },
    { setting: 'auto', screen: 'landscape', want: 'landscape' },
    { setting: undefined, screen: 'landscape', want: 'landscape' },
  ]
  for (const t of table) assert.equal(previewAspect(t.setting, t.screen), t.want, `${t.setting}/${t.screen}`)
})

test('popupShape: in the middle of a desktop viewport, tall or wide by the aspect', () => {
  // A portrait page is 420 wide: too narrow for the bar on one row, so the name goes above the buttons.
  const portrait = popupShape('portrait', { width: 1440, height: 900 }, null)
  assert.deepEqual(portrait.box, { left: 510, top: 58, width: 420, height: 784 })
  assert.deepEqual(portrait.scrim, { left: 0, top: 0, width: 1440, height: 900 })
  assert.equal(portrait.bar, PREVIEW_BAR_NARROW)
  assert.equal(portrait.narrow, true)
  assert.equal(portrait.full, false)
  // The page takes the whole height it is given: 712 of page.
  assert.equal(portrait.box.height - portrait.bar, 712)

  const landscape = popupShape('landscape', { width: 1440, height: 900 }, null)
  assert.deepEqual(landscape.box, { left: 140, top: 66, width: 1160, height: 768 })
  assert.equal(landscape.narrow, false)

  // An iPad held upright: 820 wide leaves 420, the page is cut to what the height has room for.
  const tablet = popupShape('portrait', { width: 820, height: 1180 }, null)
  assert.deepEqual(tablet.box, { left: 200, top: 198, width: 420, height: 784 })
  assert.equal(tablet.bar, PREVIEW_BAR_NARROW)
})

test('popupShape: a viewport with no room makes the preview smaller and its bar wrap', () => {
  // Narrower than 520: the bar goes onto two rows.
  const narrow = popupShape('landscape', { width: 500, height: 800 }, null)
  assert.equal(narrow.box.width, 436)
  assert.equal(narrow.narrow, true)
  assert.equal(narrow.bar, PREVIEW_BAR_NARROW)
  // The page fills what room is left under the landscape cap (720).
  assert.equal(narrow.box.height - narrow.bar, 656)
  // Shorter than the page wants: the page gives way, and never under 120.
  const short = popupShape('portrait', { width: 1440, height: 240 }, null)
  assert.equal(short.bar, PREVIEW_BAR_NARROW)
  assert.equal(short.box.height - short.bar, 120)
  assert.equal(short.box.top, 24)
  // The margin gives way first: what is left of the height goes to the page, down to 120.
  const lower = popupShape('landscape', { width: 1440, height: 520 }, null)
  assert.equal(lower.bar, PREVIEW_BAR)
  assert.equal(lower.box.height - lower.bar, 376)
  assert.equal(lower.box.top, 48)
  // A portrait page on a wide, short screen is left narrow: it is the page's own shape.
  assert.equal(short.box.width, 420)
})

test('popupShape: on a phone the preview fills the home screen and the scrim leaves the shortcut column alone', () => {
  const room = {
    scrim: { left: 97, top: 0, width: 700, height: 390 },
    box: { left: 97, top: 21, width: 700, height: 369 },
  }
  const sideways = popupShape('portrait', { width: 844, height: 390 }, room)
  assert.deepEqual(sideways.box, room.box)
  assert.deepEqual(sideways.scrim, room.scrim)
  assert.equal(sideways.full, true)
  // 700 is wide enough for the bar on one row.
  assert.equal(sideways.narrow, false)
  assert.equal(sideways.bar, PREVIEW_BAR)

  // Held upright the screen is narrow: the bar wraps.
  const upright = popupShape('landscape', { width: 390, height: 844 }, {
    scrim: { left: 0, top: 0, width: 390, height: 844 },
    box: { left: 0, top: 47, width: 390, height: 763 },
  })
  assert.equal(upright.narrow, true)
  assert.equal(upright.bar, PREVIEW_BAR_NARROW)
  assert.deepEqual(upright.box, { left: 0, top: 47, width: 390, height: 763 })
})

test('popupShape: expanded mode enlarges desktop previews near-fullscreen and is ignored on a phone', () => {
  for (const aspect of ['portrait', 'landscape'] as const) {
    const expanded = popupShape(aspect, { width: 1440, height: 900 }, null, true)
    assert.deepEqual(expanded.box, { left: 24, top: 24, width: 1392, height: 852 })
    assert.deepEqual(expanded.scrim, { left: 0, top: 0, width: 1440, height: 900 })
    assert.equal(expanded.bar, PREVIEW_BAR)
    assert.equal(expanded.narrow, false)
    assert.equal(expanded.full, false)
  }

  const narrowExpanded = popupShape('landscape', { width: 500, height: 800 }, null, true)
  assert.deepEqual(narrowExpanded.box, { left: 24, top: 24, width: 452, height: 752 })
  assert.equal(narrowExpanded.narrow, true)
  assert.equal(narrowExpanded.bar, PREVIEW_BAR_NARROW)

  const room = {
    scrim: { left: 97, top: 0, width: 700, height: 390 },
    box: { left: 97, top: 21, width: 700, height: 369 },
  }
  const phoneExpanded = popupShape('landscape', { width: 844, height: 390 }, room, true)
  assert.deepEqual(phoneExpanded.box, room.box)
  assert.equal(phoneExpanded.full, true)
})

test('popupShape: contentAspect fits exact ratio in normal and expanded desktop modes and is ignored on phone', () => {
  // 16:9 on 1440x900 normal: width capped at 1160 -> page = round(1160 / (16/9)) = 653.
  const desktop169 = popupShape('landscape', { width: 1440, height: 900 }, null, false, 16 / 9)
  assert.equal(desktop169.box.width, 1160)
  assert.equal(desktop169.bar, PREVIEW_BAR)
  assert.equal(desktop169.box.height - desktop169.bar, 653)
  assert.equal(desktop169.narrow, false)

  // 16:9 on shorter laptop 1440x720 normal: maxPage = 720 - 96 - 48 = 576 -> width = 1024 (zero black bars).
  const laptop169 = popupShape('landscape', { width: 1440, height: 720 }, null, false, 16 / 9)
  assert.equal(laptop169.box.width, 1024)
  assert.equal(laptop169.box.height - laptop169.bar, 576)
  assert.equal(laptop169.narrow, false)

  // 16:9 expanded on 1920x960: maxPage = 960 - 48 - 48 = 864 -> width = 1536.
  const expanded169 = popupShape('landscape', { width: 1920, height: 960 }, null, true, 16 / 9)
  assert.equal(expanded169.box.width, 1536)
  assert.equal(expanded169.box.height - expanded169.bar, 864)
  assert.equal(expanded169.narrow, false)

  // 3:4 portrait on 1440x900 normal: maxPage = 720 -> width = 540, wide enough for single-row bar.
  const portrait34 = popupShape('landscape', { width: 1440, height: 900 }, null, false, 3 / 4)
  assert.equal(portrait34.box.width, 540)
  assert.equal(portrait34.box.height - portrait34.bar, 720)
  assert.equal(portrait34.narrow, false)

  // 9:16 portrait on 1440x800 normal: narrow (<520) -> bar = 72, maxPage = 800 - 96 - 72 = 632 -> width = 356.
  const portrait916 = popupShape('landscape', { width: 1440, height: 800 }, null, false, 9 / 16)
  assert.equal(portrait916.narrow, true)
  assert.equal(portrait916.bar, PREVIEW_BAR_NARROW)
  assert.equal(portrait916.box.height - portrait916.bar, 632)
  assert.equal(portrait916.box.width, 356)

  // Extreme ratios clamp to [0.5, 2.4] and tiny viewports keep safe minimum width.
  const ultraNarrow = popupShape('landscape', { width: 1440, height: 900 }, null, false, 0.1)
  assert.equal(ultraNarrow.box.width, 360)
  assert.equal(ultraNarrow.box.height - ultraNarrow.bar, 720)
  const ultraWide = popupShape('landscape', { width: 1440, height: 900 }, null, false, 10)
  assert.equal(ultraWide.box.width, 1160)
  assert.equal(ultraWide.box.height - ultraWide.bar, 483)
  const tiny = popupShape('landscape', { width: 500, height: 300 }, null, false, 0.5)
  assert.equal(tiny.box.width, 280)

  // Phone ignores contentAspect.
  const room = {
    scrim: { left: 97, top: 0, width: 700, height: 390 },
    box: { left: 97, top: 21, width: 700, height: 369 },
  }
  const phone = popupShape('landscape', { width: 844, height: 390 }, room, false, 16 / 9)
  assert.deepEqual(phone.box, room.box)
  assert.equal(phone.full, true)

  // Invalid contentAspect falls back to default popupShape.
  const base = popupShape('landscape', { width: 1440, height: 900 }, null, false)
  assert.deepEqual(popupShape('landscape', { width: 1440, height: 900 }, null, false, 0), base)
  assert.deepEqual(popupShape('landscape', { width: 1440, height: 900 }, null, false, -1), base)
  assert.deepEqual(popupShape('landscape', { width: 1440, height: 900 }, null, false, Number.NaN), base)
})

test('readPreviewExpanded / writePreviewExpanded: persists per-app expanded state in localStorage', () => {
  const prevDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const mem = new Map<string, string>()
  const fakeStorage = {
    getItem: (k: string) => mem.get(k) ?? null,
    setItem: (k: string, v: string) => {
      mem.set(k, v)
    },
    removeItem: (k: string) => {
      mem.delete(k)
    },
  }
  Object.defineProperty(globalThis, 'localStorage', { value: fakeStorage, configurable: true, writable: true })
  try {
    assert.equal(readPreviewExpanded('immich'), false)
    writePreviewExpanded('immich', true)
    assert.equal(readPreviewExpanded('immich'), true)
    assert.equal(readPreviewExpanded('grafana'), false)

    writePreviewExpanded('grafana', true)
    assert.equal(readPreviewExpanded('immich'), true)
    assert.equal(readPreviewExpanded('grafana'), true)

    writePreviewExpanded('immich', false)
    assert.equal(readPreviewExpanded('immich'), false)
    assert.equal(readPreviewExpanded('grafana'), true)

    writePreviewExpanded('grafana', false)
    assert.equal(mem.has('hearth.preview.expanded.v1'), false)

    // Invalid JSON never throws and falls back to false.
    mem.set('hearth.preview.expanded.v1', '{broken')
    assert.equal(readPreviewExpanded('immich'), false)

    // Missing localStorage never throws.
    Object.defineProperty(globalThis, 'localStorage', { value: undefined, configurable: true, writable: true })
    assert.equal(readPreviewExpanded('immich'), false)
    writePreviewExpanded('immich', true)
  } finally {
    if (prevDescriptor) Object.defineProperty(globalThis, 'localStorage', prevDescriptor)
    else delete (globalThis as { localStorage?: unknown }).localStorage
  }
})

test('readPreviewDynamicAspect / writePreviewDynamicAspect: persists per-app dynamic aspect flag in localStorage', () => {
  const prevDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const mem = new Map<string, string>()
  const fakeStorage = {
    getItem: (k: string) => mem.get(k) ?? null,
    setItem: (k: string, v: string) => {
      mem.set(k, v)
    },
    removeItem: (k: string) => {
      mem.delete(k)
    },
  }
  Object.defineProperty(globalThis, 'localStorage', { value: fakeStorage, configurable: true, writable: true })
  try {
    assert.equal(readPreviewDynamicAspect('immich'), false)
    writePreviewDynamicAspect('immich', true)
    assert.equal(readPreviewDynamicAspect('immich'), true)
    assert.equal(readPreviewDynamicAspect('grafana'), false)

    writePreviewDynamicAspect('immich', false)
    assert.equal(readPreviewDynamicAspect('immich'), false)
    assert.equal(mem.has('hearth.preview.dynamicAspect.v1'), false)
  } finally {
    if (prevDescriptor) Object.defineProperty(globalThis, 'localStorage', prevDescriptor)
    else delete (globalThis as { localStorage?: unknown }).localStorage
  }
})

test('stripTime: the time of the strip by how the page stands', () => {
  const now = 1_000_000_000
  assert.equal(stripTime('loading', undefined, now), '加载中…')
  assert.equal(stripTime('loading', now - 3_600_000, now), '加载中…', 'a page loading again says so, whatever it did before')
  assert.equal(stripTime('ok', undefined, now), '还没加载过')
  assert.equal(stripTime('ok', now - 5_000, now), '刚刚')
  assert.equal(stripTime('ok', now - 2 * 86_400_000, now), '2 天前')
  assert.equal(stripTime('failed', undefined, now), '无法显示')
  assert.equal(stripTime('failed', now - 2 * 86_400_000, now), '上次成功 2 天前')
})

test('appMark: the emoji, else the first letter', () => {
  const glyph = { type: 'glyph', glyph: { char: 'W', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } } as const
  assert.equal(appMark({ name: 'Weather', icon: glyph }), 'W')
  assert.equal(appMark({ name: 'Weather', icon: { type: 'emoji', emoji: '🌤', glyph: glyph.glyph } }), '🌤')
  // An emoji icon without one falls back to the letter.
  assert.equal(appMark({ name: '家庭日报', icon: { type: 'emoji', emoji: '', glyph: glyph.glyph } }), '家')
})

test('pageSecure: false without a page', () => {
  assert.equal(pageSecure(), false)
})
