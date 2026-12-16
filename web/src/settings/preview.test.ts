import { test } from 'node:test'
import assert from 'node:assert/strict'
import { ApiError } from '../lib/api'
import type { HomeApp } from '../lib/types'
import {
  PREVIEW_MIXED_TEXT,
  PREVIEW_MIXED_UPGRADE_TEXT,
  PREVIEW_ORIENTATIONS,
  PREVIEW_REFUSED_CODE,
  PREVIEW_REFUSED_TEXT,
  isAppOwnHttpUrl,
  orientationOf,
  pickerDeclaredUrl,
  previewAddress,
  previewPatch,
  previewRefused,
  previewUrlOf,
  previewUrlProblem,
  previewUrlSave,
  regionAddress,
  supportsPreview,
  upgradePreviewUrl,
} from './preview'

const REMOTE = 'https://box.tailnet-name.ts.net:8443/'
const LAN = '192.168.1.20'
const TAILNET = 'box.tailnet-name.ts.net'

const service: HomeApp = {
  id: 'weather',
  name: '天气助手',
  icon: { type: 'glyph', glyph: { char: '天', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
  kind: 'service',
  source: 'mcp',
  widgets: [],
  local_url: 'http://127.0.0.1:5111',
  remote_url: REMOTE,
  lan_port: 8501,
}

test('the three orientations', () => {
  assert.deepEqual(
    PREVIEW_ORIENTATIONS.map((o) => o.value),
    ['auto', 'portrait', 'landscape'],
  )
  assert.deepEqual(
    PREVIEW_ORIENTATIONS.map((o) => o.label),
    ['自动', '竖屏', '横屏'],
  )
})

test('supportsPreview: the server says so by sending the orientation, always', () => {
  assert.equal(supportsPreview(service), false, 'a server from before the settings sends neither field')
  const onlyAddress: HomeApp = { ...service, preview_url: 'http://a/' }
  assert.equal(supportsPreview(onlyAddress), false, 'an address alone does not count: it is left out while it is empty')
  assert.equal(supportsPreview({ preview_orientation: 'auto' }), true, 'sent even while nothing is stored')
  assert.equal(supportsPreview({ preview_orientation: 'landscape' }), true)
})

test('orientationOf: a missing field means auto; the server sends auto itself for nothing stored', () => {
  assert.equal(orientationOf({}), 'auto')
  assert.equal(orientationOf({ preview_orientation: 'auto' }), 'auto')
  assert.equal(orientationOf({ preview_orientation: 'landscape' }), 'landscape')
})

test('the address field: trimmed, empty means the app own page, anything else has to be http(s)', () => {
  assert.equal(previewUrlOf('  http://a/b  '), 'http://a/b')
  assert.equal(previewUrlProblem(''), null)
  assert.equal(previewUrlProblem('http://192.168.1.10:8096/'), null)
  assert.equal(previewUrlProblem('https://a/b?c=d'), null)
  for (const bad of ['a', '192.168.1.10:8096', 'ftp://a/', 'http://u:p@x/', 'javascript:alert(1)']) {
    assert.equal(typeof previewUrlProblem(bad), 'string', bad)
  }
  assert.deepEqual(previewPatch('http://a/', 'portrait'), { preview_url: 'http://a/', preview_orientation: 'portrait' })
})

test('previewAddress: the app own address first, else the one a click opens', () => {
  assert.equal(previewAddress({ ...service, preview_url: 'http://127.0.0.1:5111/player' }, LAN, false), 'http://127.0.0.1:5111/player')
  assert.equal(previewAddress(service, LAN, false), `http://${LAN}:8501/`)
  assert.equal(previewAddress(service, TAILNET, true), REMOTE)
  assert.equal(previewAddress({ ...service, preview_url: '  ' }, LAN, false), `http://${LAN}:8501/`, 'blank counts as empty')
  assert.equal(previewAddress({ ...service, lan_port: undefined, local_url: undefined, remote_url: undefined }, LAN, false), null)
  const builtin: HomeApp = { ...service, id: 'system', kind: 'builtin', source: 'builtin', local_url: undefined, remote_url: undefined, lan_port: undefined }
  assert.equal(previewAddress(builtin, LAN, false, `http://${LAN}:7700`), `http://${LAN}:7700/apps/system/`)
})

test('regionAddress: a region is declared on the address the app lives at on its machine', () => {
  assert.equal(regionAddress({ ...service, preview_url: 'http://127.0.0.1:5111/player' }, TAILNET, true), 'http://127.0.0.1:5111/player', 'the preview address comes first')
  assert.equal(regionAddress(service, LAN, false), 'http://127.0.0.1:5111', 'not the address of one network: every device recognises this one')
  assert.equal(regionAddress(service, TAILNET, true), 'http://127.0.0.1:5111')
  // An app known only by where a click opens it.
  const link: HomeApp = { ...service, kind: 'link', source: 'manual', local_url: undefined, lan_port: undefined, remote_url: undefined, url: 'https://github.com/' }
  assert.equal(regionAddress(link, LAN, false), 'https://github.com/')
  const nowhere: HomeApp = { ...link, url: undefined }
  assert.equal(regionAddress(nowhere, LAN, false), null, 'nothing to frame')
})

test('regionAddress: the machine address carries the path of the link own address', () => {
  // A link the server recognised as this machine's address: it has an access port, and its
  // machine address may be only an origin — the path lives in the link's own address.
  const localLink: HomeApp = {
    ...service,
    kind: 'link',
    source: 'manual',
    local_url: 'http://127.0.0.1:7799/',
    url: 'http://127.0.0.1:7799/plain/?tab=now#today',
  }
  assert.equal(regionAddress(localLink, LAN, false), 'http://127.0.0.1:7799/plain/?tab=now#today')
  assert.equal(regionAddress(localLink, TAILNET, true), 'http://127.0.0.1:7799/plain/?tab=now#today', 'the same on every screen: it does not depend on how this page is reached')
  // A link whose own address is the root: nothing to carry over.
  assert.equal(regionAddress({ ...localLink, url: 'http://127.0.0.1:7799/' }, LAN, false), 'http://127.0.0.1:7799/')
  // An address that names a page of its own is used as it is.
  assert.equal(regionAddress({ ...service, local_url: 'http://127.0.0.1:5111/uptime/' }, LAN, false), 'http://127.0.0.1:5111/uptime/')
  // A machine address that is not an address falls back to the open target, which still carries the link's path.
  assert.equal(regionAddress({ ...localLink, local_url: 'not an address' }, LAN, false), `http://${LAN}:8501/plain/?tab=now#today`)
})

test('previewRefused: the server saying the page will not be framed, and nothing else', () => {
  const refusal = new ApiError(400, {
    code: PREVIEW_REFUSED_CODE,
    message: 'the page at https://nas.example/ sets X-Frame-Options: DENY, so it cannot be shown in a preview',
    fix_hint: 'use a page that allows being framed',
  })
  assert.equal(PREVIEW_REFUSED_CODE, 'preview_not_embeddable')
  assert.equal(previewRefused(refusal), true)
  // Another refusal of the write is not this one.
  assert.equal(previewRefused(new ApiError(400, { code: 'invalid_url', message: 'preview_url is not an address' })), false)
  assert.equal(previewRefused(new ApiError(0, { code: 'network_error', message: '网络错误' })), false)
  // A look-alike that did not come from the server.
  assert.equal(previewRefused({ code: PREVIEW_REFUSED_CODE, message: 'a plain object' }), false)
  assert.equal(previewRefused(new Error('preview_not_embeddable')), false)
  assert.equal(previewRefused(undefined), false)
  assert.equal(PREVIEW_REFUSED_TEXT, '该页面不允许被嵌入，无法配置为预览')
})

test('previewUrlSave: an HTTP page inside an HTTPS page is not kept; everything else is stored, or left alone when it is what the app has', () => {
  const HTTPS = 'https://example.test/mobile/'
  const HTTP = 'http://192.168.1.10:8096/'
  const plain: HomeApp = { ...service, remote_url: undefined, preview_url: undefined }
  const stored: HomeApp = { ...plain, preview_url: HTTP }
  const table: { name: string; app: HomeApp; url: string; secure?: boolean; want: unknown }[] = [
    { name: 'nothing typed, nothing stored', app: plain, url: '', want: { kind: 'unchanged' } },
    { name: 'an address that can be shown is stored, over HTTP or HTTPS', app: plain, url: HTTPS, secure: true, want: { kind: 'store', url: HTTPS } },
    { name: 'an HTTP address on an HTTP page is stored', app: plain, url: HTTP, want: { kind: 'store', url: HTTP } },
    { name: 'the address the app has is left alone', app: { ...plain, preview_url: HTTPS }, url: HTTPS, secure: true, want: { kind: 'unchanged' } },
    { name: 'clearing the address is stored', app: stored, url: '', secure: true, want: { kind: 'store', url: '' } },
    { name: 'an HTTP address on an HTTPS page is not kept, and the app keeps what it had (nothing)', app: plain, url: HTTP, secure: true, want: { kind: 'mixed', clear: false } },
    { name: '…and the app keeps the other address it had', app: { ...plain, preview_url: HTTPS }, url: HTTP, secure: true, want: { kind: 'mixed', clear: false } },
    { name: 'the address the app has, an HTTP one on an HTTPS page, is deleted', app: stored, url: HTTP, secure: true, want: { kind: 'mixed', clear: true } },
    { name: 'an address on the app own machine goes to the tailnet address on an HTTPS page: it can be shown, so it is stored', app: service, url: 'http://127.0.0.1:5111/player', secure: true, want: { kind: 'store', url: 'http://127.0.0.1:5111/player' } },
    { name: 'a page Hearth hosts is on the page own origin: stored on an HTTPS page', app: plain, url: '/w/weather/preview', secure: true, want: { kind: 'store', url: '/w/weather/preview' } },
    { name: 'a page Hearth hosts and stored as such is left alone', app: { ...plain, preview_url: '/w/weather/preview' }, url: '/w/weather/preview', secure: true, want: { kind: 'unchanged' } },
  ]
  for (const t of table) assert.deepEqual(previewUrlSave(t.app, t.url, TAILNET, t.secure ?? false), t.want, t.name)
  assert.equal(PREVIEW_MIXED_TEXT, '主屏通过 HTTPS 打开，HTTP 页面会被浏览器拦截；这个地址没有保存，请填 HTTPS 地址')
  assert.match(PREVIEW_MIXED_UPGRADE_TEXT, /改用 https/)
})

test('isAppOwnHttpUrl and upgradePreviewUrl: identify own HTTP URLs and preserve path/query/hash on HTTPS upgrade', () => {
  const discovered: HomeApp = {
    ...service,
    id: 'ssnm',
    kind: 'link',
    source: 'discovered',
    url: 'http://192.168.1.10:8333/',
    local_url: 'http://127.0.0.1:8333/',
    remote_url: 'http://100.64.0.2:8333/',
    lan_port: 8505,
  }
  assert.equal(isAppOwnHttpUrl(discovered, 'http://127.0.0.1:8333/nodes?tab=1#top', TAILNET), true, 'matches local_url')
  assert.equal(isAppOwnHttpUrl(discovered, 'http://100.64.0.2:8333/nodes', TAILNET), true, 'matches HTTP remote_url')
  assert.equal(isAppOwnHttpUrl(discovered, 'http://192.168.1.10:8333/status', TAILNET), true, 'matches url')
  assert.equal(isAppOwnHttpUrl(discovered, `http://${TAILNET}:8505/dash`, TAILNET), true, 'matches lanAddress')
  assert.equal(isAppOwnHttpUrl(discovered, 'http://example.com:8333/', TAILNET), false, 'external HTTP does not match')
  assert.equal(isAppOwnHttpUrl(discovered, 'https://100.64.0.2:8333/', TAILNET), false, 'HTTPS is not HTTP')
  assert.equal(isAppOwnHttpUrl(discovered, 'not-a-url', TAILNET), false)

  assert.equal(
    upgradePreviewUrl('http://100.64.0.2:8333/nodes?tab=1#top', 'https://ubuntu.tailnet-name.ts.net:8443/'),
    'https://ubuntu.tailnet-name.ts.net:8443/nodes?tab=1#top',
  )
  assert.equal(
    upgradePreviewUrl('http://192.168.1.10:8333', 'https://ubuntu.tailnet-name.ts.net:8443/'),
    'https://ubuntu.tailnet-name.ts.net:8443/',
  )
  assert.equal(upgradePreviewUrl('http://100.64.0.2:8333/', 'http://100.64.0.2:8333/'), null, 'must be https')
})

test('pickerDeclaredUrl: region-* widgets follow current http(s) URL while custom widgets keep theirs', () => {
  assert.equal(pickerDeclaredUrl(null, 'http://192.168.1.20:8080/'), 'http://192.168.1.20:8080/')
  assert.equal(
    pickerDeclaredUrl({ name: 'region-m', embed: { url: 'http://192.168.1.10:8080/' } }, 'http://192.168.1.20:9090/'),
    'http://192.168.1.20:9090/',
    'region-* updates stale stored URL to current regionAddress',
  )
  assert.equal(
    pickerDeclaredUrl({ name: 'region-m', embed: { url: 'http://192.168.1.10:8080/' } }, '/w/app/preview'),
    'http://192.168.1.10:8080/',
    'hosted /w/... preview path does not replace stored http(s) URL',
  )
  assert.equal(
    pickerDeclaredUrl({ name: 'custom-card', embed: { url: 'https://example.org/custom' } }, 'http://192.168.1.20:9090/'),
    'https://example.org/custom',
    'custom-named embed widget keeps its explicit URL',
  )
})
