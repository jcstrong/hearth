import { test } from 'node:test'
import assert from 'node:assert/strict'
import { NO_ADDRESS_MESSAGE, lanAddress, mergeAppSubpath, resolveOpenTarget } from './open'
import type { HomeApp } from './types'

const REMOTE = 'https://box.tailnet-name.ts.net:8443/'
const LOCAL = 'http://127.0.0.1:8137'
const LINK = 'http://192.168.1.10:8096/'
const LAN = '192.168.1.20'
const TAILNET = 'box.tailnet-name.ts.net'

type Input = Pick<HomeApp, 'kind' | 'source' | 'url' | 'remote_url' | 'local_url' | 'lan_port'> & Partial<Pick<HomeApp, 'id'>>

const service: Input = { kind: 'service', source: 'mcp', local_url: LOCAL, remote_url: REMOTE, lan_port: 8501 }
const serviceOffTailnet: Input = { kind: 'service', source: 'mcp', local_url: LOCAL, lan_port: 8501 }
const staticPage: Input = { kind: 'static', source: 'cli', local_url: 'http://127.0.0.1:17800/', lan_port: 8502 }
// A link recognised as this machine's own address (留白转链接 to a local service).
const localLink: Input = { kind: 'link', source: 'manual', url: LINK, local_url: LINK, lan_port: 8503 }
// A link found by discovery on 0.0.0.0: direct LAN and Tailscale IP addresses, no lan_port.
const discoveredDirect: Input = {
  kind: 'link',
  source: 'discovered',
  url: 'http://192.168.31.162:8123/',
  local_url: 'http://192.168.31.162:8123/',
  remote_url: 'http://100.90.80.9:8123/',
}
// A loopback-only discovered link still uses lan_port.
const discoveredLoopback: Input = { kind: 'link', source: 'discovered', url: LOCAL, local_url: LOCAL, lan_port: 8504 }
const external: Input = { kind: 'link', source: 'manual', url: 'https://github.com/' }
const legacy: Input = { kind: 'service', source: 'mcp', local_url: LOCAL, remote_url: REMOTE }

test('resolveOpenTarget: the rule table of the network design', () => {
  const http = (app: Input, host: string) => resolveOpenTarget(app, host, false)
  const https = (app: Input, host: string) => resolveOpenTarget(app, host, true)
  const url = (u: string) => ({ url: u })

  // An app of this machine on an HTTP page: the access port, under the hostname the page was opened through.
  assert.deepEqual(http(service, LAN), url(`http://${LAN}:8501/`), 'service via the LAN address')
  assert.deepEqual(http(service, 'localhost'), url('http://localhost:8501/'), 'service via localhost')
  assert.deepEqual(http(service, '[::1]'), url('http://[::1]:8501/'), 'IPv6 literal keeps its brackets')
  assert.deepEqual(http(serviceOffTailnet, LAN), url(`http://${LAN}:8501/`))
  assert.deepEqual(http(staticPage, TAILNET), url(`http://${TAILNET}:8502/`), 'a static page has an access port too')
  assert.deepEqual(http(localLink, LAN), url(`http://${LAN}:8503/`), 'a link to this machine goes through the access port, not its own address')

  // On an HTTPS page (Hearth over the tailnet) the tailnet address comes first; without one, the access port under the page hostname.
  assert.deepEqual(https(service, TAILNET), url(REMOTE), 'remote wins on an HTTPS page')
  assert.deepEqual(https(serviceOffTailnet, TAILNET), url(`http://${TAILNET}:8501/`))
  assert.deepEqual(https(localLink, TAILNET), url(`http://${TAILNET}:8503/`))

  // A link recognised as this machine's own address keeps its path, query and fragment across the access port and tailnet address.
  const deepLocalLink: Input = {
    kind: 'link',
    source: 'manual',
    url: 'http://127.0.0.1:7799/plain/?tab=1#sec',
    local_url: 'http://127.0.0.1:7799/plain/?tab=1#sec',
    lan_port: 8500,
  }
  assert.deepEqual(http(deepLocalLink, '127.0.0.1'), url('http://127.0.0.1:8500/plain/?tab=1#sec'))
  assert.deepEqual(http(deepLocalLink, LAN), url(`http://${LAN}:8500/plain/?tab=1#sec`))
  assert.deepEqual(https(deepLocalLink, TAILNET), url(`http://${TAILNET}:8500/plain/?tab=1#sec`))
  assert.deepEqual(https({ ...deepLocalLink, remote_url: REMOTE }, TAILNET), url('https://box.tailnet-name.ts.net:8443/plain/?tab=1#sec'))
  assert.deepEqual(http({ ...deepLocalLink, url: 'http://127.0.0.1:7799' }, LAN), url(`http://${LAN}:8500/`))

  // Links elsewhere open their own address, wherever the page is.
  assert.deepEqual(http(external, LAN), url('https://github.com/'))
  assert.deepEqual(https(external, TAILNET), url('https://github.com/'))

  // Direct-port discovered apps pick local_url on LAN/localhost and remote_url on Tailscale IP or *.ts.net.
  assert.deepEqual(http(discoveredDirect, '192.168.31.162'), url('http://192.168.31.162:8123/'))
  assert.deepEqual(http(discoveredDirect, 'localhost'), url('http://192.168.31.162:8123/'))
  assert.deepEqual(http(discoveredDirect, '100.90.80.9'), url('http://100.90.80.9:8123/'))
  assert.deepEqual(https(discoveredDirect, TAILNET), url('http://100.90.80.9:8123/'))
  assert.deepEqual(http(discoveredLoopback, LAN), url(LOCAL), 'a loopback discovered link keeps opening its own address')
  // A discovered link with lan_port that has been upgraded to HTTPS tailnet opens its HTTPS remote_url remotely (keeping path).
  const discoveredUpgraded: Input = {
    kind: 'link',
    source: 'discovered',
    url: 'http://127.0.0.1:8137/nodes?tab=1#top',
    local_url: 'http://127.0.0.1:8137/',
    remote_url: REMOTE,
    lan_port: 8504,
  }
  assert.deepEqual(https(discoveredUpgraded, TAILNET), url('https://box.tailnet-name.ts.net:8443/nodes?tab=1#top'))
  assert.deepEqual(http(discoveredUpgraded, LAN), url('http://127.0.0.1:8137/nodes?tab=1#top'))

  // A server without access ports: the old order.
  assert.deepEqual(http(legacy, 'localhost'), url(REMOTE), 'remote wins over local')
  assert.deepEqual(http(legacy, '127.0.0.1'), url(REMOTE))
  assert.deepEqual(http({ ...legacy, remote_url: undefined }, 'localhost'), url(LOCAL), 'local via localhost')
  assert.deepEqual(http({ ...legacy, remote_url: undefined }, '[::1]'), url(LOCAL))
  assert.deepEqual(http({ ...legacy, remote_url: undefined }, LAN), { reason: NO_ADDRESS_MESSAGE }, 'the app address is not reachable from the LAN')
  assert.deepEqual(http(legacy, LAN), url(REMOTE))
  assert.deepEqual(http({ ...external, url: '', remote_url: REMOTE }, 'localhost'), url(REMOTE), 'an empty url falls through')

  // Builtin official apps default to their same-origin full page /apps/<id>/,
  // and respect custom local_url / remote_url when configured.
  const systemApp: Input = { id: 'system', kind: 'builtin', source: 'builtin' }
  const containersApp: Input = { id: 'containers', kind: 'builtin', source: 'builtin', lan_port: 8599, remote_url: REMOTE }
  const customBuiltin: Input = { id: 'system', kind: 'builtin', source: 'builtin', local_url: LINK, remote_url: REMOTE }
  assert.deepEqual(http(systemApp, LAN), url(`http://${LAN}/apps/system/`))
  assert.deepEqual(https(systemApp, TAILNET), url(`https://${TAILNET}/apps/system/`))
  assert.deepEqual(http(systemApp, '::1'), url('http://[::1]/apps/system/'))
  assert.deepEqual(http(containersApp, LAN), url(`http://${LAN}:8599/`), 'builtin with remote_url uses lan_port on HTTP when lan_port is set')
  assert.deepEqual(http(customBuiltin, LAN), url(LINK), 'builtin respects custom local_url on HTTP')
  assert.deepEqual(https(customBuiltin, TAILNET), url(REMOTE), 'builtin respects custom remote_url on HTTPS')
  assert.deepEqual(
    resolveOpenTarget(systemApp, LAN, false, `http://${LAN}:7700`),
    url(`http://${LAN}:7700/apps/system/`),
    'pageOrigin keeps Hearth port on HTTP',
  )
  assert.deepEqual(
    resolveOpenTarget({ id: 'containers', kind: 'builtin', source: 'builtin' }, TAILNET, true, `https://${TAILNET}:8443`),
    url(`https://${TAILNET}:8443/apps/containers/`),
    'pageOrigin keeps Hearth port on HTTPS',
  )
  assert.deepEqual(
    resolveOpenTarget(systemApp, LAN, false, 'null'),
    url(`http://${LAN}/apps/system/`),
    'opaque origin falls back to hostname and scheme',
  )

  // Nothing to open.
  assert.deepEqual(http({ kind: 'builtin', source: 'builtin' }, 'localhost'), { reason: NO_ADDRESS_MESSAGE })
  assert.deepEqual(http({ kind: 'link', source: 'manual' }, LAN), { reason: NO_ADDRESS_MESSAGE })
})

test('lanAddress', () => {
  assert.equal(lanAddress({ lan_port: 8501 }, LAN), `http://${LAN}:8501/`)
  assert.equal(lanAddress({ lan_port: 8501 }, '::1'), 'http://[::1]:8501/')
  assert.equal(lanAddress({ lan_port: 8501 }, '[fe80::1]'), 'http://[fe80::1]:8501/')
  assert.equal(lanAddress({ lan_port: 8501 }, 'mybox.local'), 'http://mybox.local:8501/')
  assert.equal(lanAddress({}, LAN), undefined, 'no access port')
  assert.equal(lanAddress({ lan_port: 0 }, LAN), undefined)
})

test('mergeAppSubpath merges relative paths and loopback URLs onto resolved app origin', () => {
  const lanBase = `http://${LAN}:8501/`
  const tsBase = 'https://box.tailnet-name.ts.net:8443/'
  assert.equal(mergeAppSubpath(lanBase), lanBase)
  assert.equal(mergeAppSubpath(lanBase, '/?renew=1#top'), `http://${LAN}:8501/?renew=1#top`)
  assert.equal(mergeAppSubpath(tsBase, '/?renew=1'), 'https://box.tailnet-name.ts.net:8443/?renew=1')
  assert.equal(mergeAppSubpath(tsBase, 'http://127.0.0.1:5111/renew?id=3'), 'https://box.tailnet-name.ts.net:8443/renew?id=3')
  assert.equal(mergeAppSubpath(lanBase, 'https://example.com/external'), 'https://example.com/external')
})
