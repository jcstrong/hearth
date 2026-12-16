import { test } from 'node:test'
import assert from 'node:assert/strict'
import { EMBED_SANDBOX, OWN_SANDBOX, embedCheckKind, embedCheckText, embedSandbox, previewSandbox, resolveEmbed } from './embed'

const REMOTE = 'https://box.tailnet-name.ts.net:8443/'
const LOCAL = 'http://127.0.0.1:8137'
const LAN = '192.168.1.20'
const TAILNET = 'box.tailnet-name.ts.net'

const service = { kind: 'service', source: 'mcp', local_url: LOCAL, remote_url: REMOTE, lan_port: 8501 } as const
const serviceOffTailnet = { kind: 'service', source: 'mcp', local_url: LOCAL, lan_port: 8501 } as const
const legacy = { kind: 'service', source: 'mcp', local_url: LOCAL, remote_url: REMOTE } as const
const external = { kind: 'link', source: 'manual', url: 'https://github.com/' } as const
const discovered = { kind: 'link', source: 'discovered', url: 'http://192.168.1.10:8096/', local_url: LOCAL, lan_port: 8504 } as const

const PLAYER = `${LOCAL}/player/?queue=1#now`

test('resolveEmbed: an address on the app own machine follows the rule that opens the app', () => {
  const http = (app: Parameters<typeof resolveEmbed>[0], url: string) => resolveEmbed(app, url, LAN, false)
  const https = (app: Parameters<typeof resolveEmbed>[0], url: string) => resolveEmbed(app, url, TAILNET, true)
  const url = (u: string, via: 'declared' | 'lan' | 'remote') => ({ kind: 'url', url: u, via })

  // An HTTP page: the access port, under the name the page was opened through; the path, query and fragment stay.
  assert.deepEqual(http(service, PLAYER), url(`http://${LAN}:8501/player/?queue=1#now`, 'lan'))
  assert.deepEqual(resolveEmbed(service, PLAYER, 'localhost', false), url('http://localhost:8501/player/?queue=1#now', 'lan'))
  assert.deepEqual(resolveEmbed(service, PLAYER, '[::1]', false), url('http://[::1]:8501/player/?queue=1#now', 'lan'))
  assert.deepEqual(http(serviceOffTailnet, PLAYER), url(`http://${LAN}:8501/player/?queue=1#now`, 'lan'))

  // An HTTPS page: the app's tailnet address comes first.
  assert.deepEqual(https(service, PLAYER), url('https://box.tailnet-name.ts.net:8443/player/?queue=1#now', 'remote'))

  // An address that already names the access port, or the tailnet address, is recognised too.
  assert.deepEqual(http(service, `http://${LAN}:8501/player`), url(`http://${LAN}:8501/player`, 'declared'), 'already where it is going')
  assert.deepEqual(https(service, `http://${TAILNET}:8501/player`), url('https://box.tailnet-name.ts.net:8443/player', 'remote'))
  assert.deepEqual(http(service, 'https://box.tailnet-name.ts.net:8443/player'), url(`http://${LAN}:8501/player`, 'lan'), 'on the network the page is HTTP')

  // An app without access ports keeps the old order: the tailnet address, else its own.
  assert.deepEqual(resolveEmbed(legacy, PLAYER, 'localhost', false), url('https://box.tailnet-name.ts.net:8443/player/?queue=1#now', 'remote'))
  assert.deepEqual(
    resolveEmbed({ ...legacy, remote_url: undefined }, PLAYER, 'localhost', false),
    url('http://127.0.0.1:8137/player/?queue=1#now', 'declared'),
    'reached where it is',
  )
  assert.deepEqual(http({ ...legacy, remote_url: undefined }, PLAYER), url(PLAYER, 'declared'), 'nothing to take it to')

  // A link elsewhere opens, and loads, its own address.
  assert.deepEqual(http(external, 'https://github.com/hearth'), url('https://github.com/hearth', 'declared'))
  assert.deepEqual(https(external, 'https://github.com/hearth'), url('https://github.com/hearth', 'declared'))
  // A link whose app.url shares origin with a widget URL upgrades to remote_url on HTTPS.
  assert.deepEqual(
    https({ kind: 'link', source: 'manual', url: 'http://192.168.1.10:8096/', remote_url: REMOTE }, 'http://192.168.1.10:8096/status'),
    url('https://box.tailnet-name.ts.net:8443/status', 'remote'),
  )
  // A link found by discovery opens as it did before; so does the page it embeds.
  assert.deepEqual(http(discovered, `${LOCAL}/status`), url('http://192.168.1.10:8096/status', 'declared'))
})

test('resolveEmbed: any other address is used as it is', () => {
  for (const secure of [false, true]) {
    assert.deepEqual(resolveEmbed(service, 'https://example.org/embed?a=1', LAN, secure), { kind: 'url', url: 'https://example.org/embed?a=1', via: 'declared' })
  }
  assert.deepEqual(resolveEmbed(service, 'http://example.org/embed', LAN, false), { kind: 'url', url: 'http://example.org/embed', via: 'declared' })
})

test('resolveEmbed: an HTTP page inside an HTTPS one is mixed content', () => {
  // The app has no tailnet address to go to.
  assert.deepEqual(resolveEmbed(serviceOffTailnet, PLAYER, TAILNET, true), { kind: 'mixed', url: `http://${TAILNET}:8501/player/?queue=1#now` })
  assert.deepEqual(resolveEmbed(serviceOffTailnet, `http://${TAILNET}:8501/player`, TAILNET, true), { kind: 'mixed', url: `http://${TAILNET}:8501/player` })
  // Someone else's HTTP page, with or without a tailnet address of the app's.
  assert.deepEqual(resolveEmbed(service, 'http://example.org/embed', TAILNET, true), { kind: 'mixed', url: 'http://example.org/embed' })
  // The same addresses load from an HTTP page.
  assert.equal(resolveEmbed(serviceOffTailnet, PLAYER, TAILNET, false).kind, 'url')
  assert.equal(resolveEmbed(service, 'http://example.org/embed', TAILNET, false).kind, 'url')
})

test('resolveEmbed: only http(s) addresses are embedded', () => {
  for (const bad of ['not an address', 'ftp://example.org/x/', 'javascript:alert(1)', '']) {
    assert.deepEqual(resolveEmbed(service, bad, LAN, false), { kind: 'invalid' }, bad)
  }
})

test('resolveEmbed: widget embed.remote_url overrides app remote_url on HTTPS when valid https:', () => {
  const widgetRemote = 'https://box.tailnet-name.ts.net:8443/weather/now/'
  // On HTTPS, widget-level remote_url wins even for a link without app.remote_url.
  assert.deepEqual(
    resolveEmbed(external, 'http://192.168.1.10:8096/weather/now/', TAILNET, true, widgetRemote),
    { kind: 'url', url: widgetRemote, via: 'remote' },
  )
  // On HTTPS, widget-level remote_url takes priority over app.remote_url.
  assert.deepEqual(
    resolveEmbed(service, PLAYER, TAILNET, true, widgetRemote),
    { kind: 'url', url: widgetRemote, via: 'remote' },
  )
  // On HTTP, the declared/LAN address is kept; widget-level remote_url is not used.
  assert.deepEqual(
    resolveEmbed(service, PLAYER, LAN, false, widgetRemote),
    { kind: 'url', url: `http://${LAN}:8501/player/?queue=1#now`, via: 'lan' },
  )
  // Invalid or non-https widget remote_url is ignored, falling back to app-level resolution.
  assert.deepEqual(
    resolveEmbed(service, PLAYER, TAILNET, true, 'http://box.tailnet-name.ts.net:8443/now/'),
    { kind: 'url', url: 'https://box.tailnet-name.ts.net:8443/player/?queue=1#now', via: 'remote' },
  )
  assert.deepEqual(
    resolveEmbed(serviceOffTailnet, PLAYER, TAILNET, true, 'not-a-url'),
    { kind: 'mixed', url: `http://${TAILNET}:8501/player/?queue=1#now` },
  )
})

test('resolveEmbed: builtin app own page rewrites to the current Hearth pageOrigin', () => {
  const builtin = { id: 'containers', kind: 'builtin', source: 'builtin' } as const
  assert.deepEqual(
    resolveEmbed(builtin, 'http://127.0.0.1:7700/apps/containers/', LAN, false, undefined, `http://${LAN}:7700`),
    { kind: 'url', url: `http://${LAN}:7700/apps/containers/`, via: 'lan' },
  )
  assert.deepEqual(
    resolveEmbed(builtin, 'http://192.168.1.20:7700/apps/containers/', TAILNET, true, undefined, `https://${TAILNET}`),
    { kind: 'url', url: `https://${TAILNET}/apps/containers/`, via: 'remote' },
  )
  assert.deepEqual(
    resolveEmbed(builtin, `http://${LAN}:7700/apps/containers/`, LAN, false, undefined, `http://${LAN}:7700`),
    { kind: 'url', url: `http://${LAN}:7700/apps/containers/`, via: 'declared' },
  )
  assert.deepEqual(
    resolveEmbed(builtin, `https://${TAILNET}:8445/apps/containers`, LAN, false, undefined, `http://${LAN}:7700`),
    { kind: 'url', url: `http://${LAN}:7700/apps/containers/`, via: 'lan' },
  )
})

test('embedSandbox: another origin keeps its own, the same origin loses it except official builtin full pages', () => {
  // The rule, written out once: these two strings are what every embedded page runs under.
  assert.equal(EMBED_SANDBOX, 'allow-scripts allow-same-origin allow-forms allow-popups')
  assert.equal(OWN_SANDBOX, 'allow-scripts allow-forms allow-popups')
  assert.ok(EMBED_SANDBOX.split(' ').includes('allow-same-origin'))
  assert.ok(!OWN_SANDBOX.split(' ').includes('allow-same-origin'), 'untrusted pages on Hearth origin never keep allow-same-origin')
  assert.deepEqual(EMBED_SANDBOX.split(' ').filter((f) => f !== 'allow-same-origin'), OWN_SANDBOX.split(' '))

  const PAGE = 'http://192.168.1.20:7700'
  // Another port, another scheme, another host: another origin.
  assert.equal(embedSandbox('http://192.168.1.20:8501/', PAGE), EMBED_SANDBOX)
  assert.equal(embedSandbox('https://192.168.1.20:7700/', PAGE), EMBED_SANDBOX)
  assert.equal(embedSandbox('https://example.org/', PAGE), EMBED_SANDBOX)
  assert.equal(embedSandbox('https://box.tailnet-name.ts.net:8443/', `https://${TAILNET}:7700`), EMBED_SANDBOX)
  // Official builtin full pages on Hearth's own origin omit sandbox so Safari's CSP 'self' matches without warnings.
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/system/', PAGE), undefined)
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/containers/', PAGE), undefined)
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/system', PAGE), undefined)
  assert.equal(embedSandbox(`https://${TAILNET}:8445/apps/system/?v=1`, `https://${TAILNET}:8445`), undefined)
  // Other paths on the page's own origin — hosted widgets, the SPA, traversal, deeper /apps/ paths — still lose it.
  assert.equal(embedSandbox('http://192.168.1.20:7700/w/weather/overview', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('http://192.168.1.20:7700/w/system/overview', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('http://192.168.1.20:7700/', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/system/api/metrics', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/../w/weather/overview', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('http://192.168.1.20:7700/apps/%2e%2e/w/weather/overview', PAGE), OWN_SANDBOX)
  // Not an address at all: a page written straight into the frame, which would otherwise be the page itself.
  assert.equal(embedSandbox('/w/weather/overview', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('/apps/system/', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox(null, PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox(undefined, PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('about:blank', PAGE), OWN_SANDBOX)
  assert.equal(embedSandbox('data:text/html,hi', PAGE), OWN_SANDBOX)
})

test('previewSandbox: the interactive preview shows the page\'s own dialogs and allows external app handoff, nothing else does', () => {
  const PAGE = 'http://192.168.1.20:7700'
  const EXTRAS = 'allow-modals allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation'
  // Either rule of embedSandbox, plus dialogs and external app/link handoff; builtin full pages omit sandbox.
  assert.equal(previewSandbox('https://example.org/', PAGE), `${EMBED_SANDBOX} ${EXTRAS}`)
  assert.equal(previewSandbox('http://192.168.1.20:7700/apps/system/', PAGE), undefined)
  assert.equal(previewSandbox('http://192.168.1.20:7700/w/weather/overview', PAGE), `${OWN_SANDBOX} ${EXTRAS}`)
  assert.equal(previewSandbox(null, PAGE), `${OWN_SANDBOX} ${EXTRAS}`)
  // Untrusted hosted pages on Hearth's own origin still lose allow-same-origin.
  assert.ok(!previewSandbox('http://192.168.1.20:7700/w/weather/overview', PAGE)!.split(' ').includes('allow-same-origin'))
  // A card on the board and the picker's view stay without: a page asking on every refresh would hold the home screen up.
  for (const target of ['https://example.org/', 'http://192.168.1.20:7700/w/weather/overview', null]) {
    const sb = embedSandbox(target, PAGE)!
    assert.ok(!sb.includes('allow-modals'))
    assert.ok(!sb.includes('allow-popups-to-escape-sandbox'))
    assert.ok(!sb.includes('allow-top-navigation-by-user-activation'))
  }
})

test('embedCheck: what the server saw, as one sentence', () => {
  const at = 1764000000000
  const table: { name: string; check: { embeddable: boolean; reason: 'ok' | 'x_frame_options' | 'frame_ancestors' | 'unreachable' | 'invalid_url' }; kind: string; text: string }[] = [
    { name: 'allowed', check: { embeddable: true, reason: 'ok' }, kind: 'ok', text: '已检查：这个页面允许被嵌入。' },
    {
      name: 'X-Frame-Options',
      check: { embeddable: false, reason: 'x_frame_options' },
      kind: 'blocked',
      text: '这个页面设置了 X-Frame-Options，不允许被嵌入，卡片会显示提示并保留「打开应用」。',
    },
    {
      name: 'CSP frame-ancestors',
      check: { embeddable: false, reason: 'frame_ancestors' },
      kind: 'blocked',
      text: '这个页面的安全策略（frame-ancestors）不允许被嵌入，卡片会显示提示并保留「打开应用」。',
    },
    {
      name: 'not seen from the server is a hint, not a verdict (it also covers a redirect to another address)',
      check: { embeddable: false, reason: 'unreachable' },
      kind: 'unreachable',
      text: 'Hearth 所在的机器没能看到这个页面（连不上、超时，或者它跳到了别的地址）；这只是提示，先照常显示。',
    },
    { name: 'bad address', check: { embeddable: false, reason: 'invalid_url' }, kind: 'invalid', text: '嵌入地址不是有效的 http(s) 地址。' },
  ]
  for (const t of table) {
    const check = { ...t.check, url: 'http://x/', reachable: t.check.embeddable, status: 200, x_frame_options: null, frame_ancestors: null, checked_at: at }
    assert.equal(embedCheckKind(check), t.kind, t.name)
    assert.equal(embedCheckText(check), t.text, t.name)
    assert.ok(!t.text.includes('\n'), 'one sentence')
  }
})
