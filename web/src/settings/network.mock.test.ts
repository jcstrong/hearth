import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
// The network routes of the mock against the fixtures Go's contract test
// checks the real handlers with; the rules file is shared too.
import networkFixture from '../../../internal/api/testdata/contract/network.json'
import networkOffFixture from '../../../internal/api/testdata/contract/network.off.json'
import rulesFile from '../../../internal/api/testdata/contract/network.rules.json'
import { mockRequest, reset } from '../lib/mock'
import { MOCK_LAN_IP, appRemote, resetNetworkScenario, type NetworkScenario } from '../lib/mock-network'
import type { AppNetwork, AppRemoteState, HearthRemoteState, HomeApp, NetworkState, TailnetStateName } from '../lib/types'
import { compareShape, type ShapeRules } from '../lib/shape'

const RULES = rulesFile as Record<string, ShapeRules>
const SELF = 'https://home-server.tailnet-name.ts.net/'

beforeEach(() => {
  reset()
  resetNetworkScenario()
})

async function network(): Promise<NetworkState> {
  const r = await mockRequest('GET', '/api/network')
  assert.equal(r.status, 200, JSON.stringify(r.body))
  return r.body as NetworkState
}

async function stage(patch: Record<string, unknown>): Promise<NetworkState> {
  const r = await mockRequest('POST', '/api/network/mock', patch)
  assert.ok(r.status < 300, `${JSON.stringify(patch)}: HTTP ${r.status} ${JSON.stringify(r.body)}`)
  return r.body as NetworkState
}

const row = (ns: NetworkState, id: string): AppNetwork => {
  const a = ns.apps.find((x) => x.id === id)
  assert.ok(a, `${id} is on the page: ${ns.apps.map((x) => x.id).join(', ')}`)
  return a
}

const homeApps = async (): Promise<HomeApp[]> => (await mockRequest('GET', '/api/ui/apps')).body as HomeApp[]

const code = (body: unknown): string => (body as { code?: string }).code ?? ''

test('contract: the mock matches network.json while connected, and network.off.json without Tailscale', async () => {
  const on = await network()
  assert.deepEqual(compareShape(networkFixture, on, RULES['network.json']), [], 'GET /api/network')
  for (const ts of ['unconfigured', 'denied', 'not_running'] as TailnetStateName[]) {
    const off = await stage({ ts })
    assert.deepEqual(compareShape(networkOffFixture, off, RULES['network.off.json']), [], `GET /api/network, ${ts}`)
    assert.equal(off.serve, null)
  }
})

test('mock network: the default scenario is on the tailnet, with Hearth on 443', async () => {
  const ns = await network()
  assert.equal(ns.tailscale.state, 'connected')
  assert.equal(ns.tailscale.https, true)
  assert.equal(ns.tailscale.dns_name, 'home-server.tailnet-name.ts.net')
  assert.deepEqual(ns.hearth, {
    listen: '0.0.0.0:7700',
    lan_reachable: true,
    lan_addresses: [`http://${MOCK_LAN_IP}:7700/`, 'http://home-server:7700/'],
    remote_url: SELF,
    remote_port: 443,
    remote_state: 'ok',
    managed: true,
  })
  assert.equal(ns.warnings, undefined)
  assert.equal(ns.serve?.managed, 1 + ns.apps.filter((a) => a.remote.managed).length, "Hearth's own entry counts as one Hearth made")
  assert.deepEqual(ns.serve?.broken, [])
})

test('mock network: every state Tailscale can be in, in the server wording', async () => {
  const OPERATOR = 'sudo tailscale set --operator=$USER'
  const want: [TailnetStateName, boolean, string | undefined][] = [
    ['unconfigured', false, OPERATOR],
    ['denied', false, OPERATOR],
    ['not_running', true, 'tailscale up'],
    ['no_https', false, '在 Tailscale 管理后台开启 MagicDNS 与 HTTPS 证书'],
    ['connected', true, undefined],
  ]
  for (const [ts, https, fix] of want) {
    const ns = await stage({ ts })
    assert.equal(ns.tailscale.state, ts)
    assert.equal(ns.tailscale.https, https, ts)
    assert.equal(ns.tailscale.fix, fix, ts)
    if (ts !== 'connected') {
      assert.ok(ns.tailscale.detail, `${ts} says what is missing`)
      assert.equal(ns.hearth.remote_state, 'none', ts)
      assert.equal(ns.hearth.remote_url, undefined, ts)
    }
  }
  // Connected without a certificate: the node is known, there is just no https address to serve.
  const noHttps = await stage({ ts: 'no_https' })
  assert.equal(noHttps.tailscale.dns_name, 'home-server.tailnet-name.ts.net')
  assert.equal(noHttps.serve, null)
})

test('mock network: Hearth own entry, state by state, and what the button does about it', async () => {
  const remote = async (state: HearthRemoteState): Promise<NetworkState['hearth']> => (await stage({ ts: 'connected', remote: state })).hearth
  assert.equal((await remote('ok')).remote_url, SELF)
  const manual = await remote('manual')
  assert.equal(manual.remote_url, SELF)
  assert.equal(manual.managed, false, "a user-made entry is not Hearth's")
  const removed = await remote('removed')
  assert.equal(removed.remote_url, undefined, 'a removed entry is not an address')
  assert.equal(removed.remote_port, 443)
  assert.equal(removed.managed, true)
  assert.equal((await remote('broken')).remote_state, 'broken')
  const funnel = await stage({ ts: 'connected', remote: 'funnel' })
  assert.equal(funnel.hearth.remote_state, 'funnel')
  assert.match(funnel.warnings?.[0] ?? '', /Hearth 的远程地址没有写入/)
  assert.equal((await remote('changed')).managed, false)

  // The button writes Hearth's entry again, and says why when it cannot.
  await stage({ ts: 'connected', remote: 'removed' })
  const back = await mockRequest('POST', '/api/network/expose-self')
  assert.equal(back.status, 200, JSON.stringify(back.body))
  assert.equal((back.body as NetworkState).hearth.remote_state, 'ok')
  assert.deepEqual(compareShape(networkFixture, back.body, RULES['network.json']), [], 'POST /api/network/expose-self')
  await stage({ remote: 'funnel' })
  const refused = await mockRequest('POST', '/api/network/expose-self')
  assert.equal(refused.status, 409)
  assert.equal(code(refused.body), 'funnel_port')
  await stage({ remote: 'changed' })
  assert.equal((await mockRequest('POST', '/api/network/expose-self')).status, 409)
  const off: [TailnetStateName, string][] = [
    ['unconfigured', 'tailscale_unavailable'],
    ['denied', 'tailscale_denied'],
    ['not_running', 'tailscale_not_running'],
    ['no_https', 'tailscale_no_https'],
  ]
  for (const [ts, c] of off) {
    await stage({ ts })
    const res = await mockRequest('POST', '/api/network/expose-self')
    assert.equal(res.status, 503, ts)
    assert.equal(code(res.body), c, ts)
  }
})

test('mock network: an app whose entry was removed by hand gets it back on request', async () => {
  const before = row(await network(), 'jjz').remote
  assert.equal(before.state, 'exposed')
  assert.ok(before.url)

  const r = row(await stage({ remove: ['jjz'] }), 'jjz').remote
  assert.deepEqual([r.state, r.managed, r.url, r.port], ['removed', true, undefined, before.port])
  // As far as the app is concerned it is no longer on the tailnet, which is what makes「暴露」possible again.
  assert.equal((await homeApps()).find((a) => a.id === 'jjz')?.remote_url, undefined)
  assert.equal(((await mockRequest('GET', '/api/apps/jjz/context')).body as { can_expose: boolean }).can_expose, true)

  const again = await mockRequest('POST', '/api/apps/jjz/expose')
  assert.equal(again.status, 200, JSON.stringify(again.body))
  assert.equal(row(await network(), 'jjz').remote.state, 'exposed')

  // Staged again, then listed no longer: the address it had at that moment is back.
  const atRemoval = (await homeApps()).find((a) => a.id === 'jjz')?.remote_url
  assert.ok(atRemoval)
  assert.equal(row(await stage({ remove: ['jjz'] }), 'jjz').remote.state, 'removed')
  await stage({ remove: [] })
  assert.equal((await homeApps()).find((a) => a.id === 'jjz')?.remote_url, atRemoval)
})

test('mock network: an app on a Funnel port is never written, not on request either', async () => {
  const ns = await stage({ funnel: ['daily'] })
  const r = row(ns, 'daily').remote
  assert.deepEqual([r.state, r.managed, r.url], ['funnel', false, undefined])
  assert.ok(ns.warnings?.some((w) => w.includes('「家庭日报」') && w.includes('Funnel')), ns.warnings?.join('\n') ?? 'no warnings')
  assert.equal(((await mockRequest('GET', '/api/apps/daily/context')).body as { can_expose: boolean }).can_expose, false)
})

test('mock network: the apps of the table, state by state', async () => {
  const ns = await network()
  const state = (id: string): AppRemoteState => row(ns, id).remote.state
  assert.equal(state('system'), 'self', 'an official app follows Hearth address')
  assert.equal(state('github'), 'external', 'a link elsewhere')
  assert.equal(state('immich'), 'external', 'a link to somewhere else, found by discovery or not')
  assert.equal(state('jjz'), 'exposed')
  assert.equal(state('daily'), 'exposed')
  assert.equal(state('md-drop'), 'auto_pending', 'published, never exposed: the server does it')
  assert.equal(row(ns, 'jjz').remote.managed, true)
  assert.equal(row(ns, 'github').remote.managed, false)

  const broken = await stage({ broken: ['jjz'] })
  assert.equal(row(broken, 'jjz').remote.state, 'broken')
  assert.deepEqual(broken.serve?.broken, ['进京证管家'])
})

test('mock network: an adopted link with a local address waits to be asked', async () => {
  assert.equal((await mockRequest('POST', '/api/discovery/scan')).status, 200)
  const list = (await mockRequest('GET', '/api/candidates')).body as { id: string; app_id?: string; local_url: string }[]
  const free = list.find((c) => !c.app_id && c.local_url)
  assert.ok(free, 'a candidate that is not an app yet')
  const res = await mockRequest('POST', `/api/candidates/${encodeURIComponent(free.id)}/adopt`)
  assert.equal(res.status, 201, JSON.stringify(res.body))
  const app = res.body as HomeApp
  assert.equal(app.kind, 'link')
  assert.ok(app.lan_port, 'an adopted app of this machine has an access port')
  assert.equal(row(await network(), app.id).remote.state, 'manual_pending')
})

test('mock network: every app of this machine has its own access port', async () => {
  const apps = await homeApps()
  const elsewhere = (a: HomeApp): boolean => a.kind === 'builtin' || (a.kind === 'link' && !a.local_url)
  const ports = new Set<number>()
  for (const a of apps) {
    if (elsewhere(a)) {
      assert.equal(a.lan_port, undefined, `${a.id} is not of this machine`)
      continue
    }
    assert.ok(a.lan_port !== undefined && a.lan_port >= 8500 && a.lan_port <= 8599, `${a.id}: lan_port ${a.lan_port}`)
    assert.ok(!ports.has(a.lan_port), `${a.lan_port} is handed out twice`)
    ports.add(a.lan_port)
  }
  assert.equal(ports.size, apps.filter((a) => !elsewhere(a)).length, 'one port per app of this machine')
  // Ports stay the same between reads, and start over from 8500 with a new database.
  assert.deepEqual((await homeApps()).map((a) => a.lan_port), apps.map((a) => a.lan_port))
  reset()
  resetNetworkScenario()
  const fresh = (await homeApps()).filter((a) => !elsewhere(a))
  assert.deepEqual(
    fresh.map((a) => a.lan_port),
    Array.from({ length: fresh.length }, (_, i) => 8500 + i),
  )
})

test('mock network: a link to an address of this machine records where it lives; a link elsewhere does not', async () => {
  const local = await mockRequest('POST', '/api/apps/link', { name: '本机演示', url: 'http://127.0.0.1:5999/' })
  assert.equal(local.status, 201, JSON.stringify(local.body))
  const app = local.body as HomeApp
  assert.equal(app.local_url, 'http://127.0.0.1:5999/')
  assert.ok(app.lan_port)
  assert.equal(app.kind, 'link', 'still a link until it is exposed')
  const ctx = (await mockRequest('GET', `/api/apps/${app.id}/context`)).body as { can_expose: boolean }
  assert.equal(ctx.can_expose, true)

  for (const url of ['https://example.org/', 'http://192.0.2.10:8096/', 'https://127.0.0.1:5998/']) {
    const res = await mockRequest('POST', '/api/apps/link', { name: `链接 ${url.length}`, url })
    assert.equal(res.status, 201, url)
    const other = res.body as HomeApp
    assert.equal(other.local_url, undefined, url)
    assert.equal(other.lan_port, undefined, url)
    assert.equal(((await mockRequest('GET', `/api/apps/${other.id}/context`)).body as { can_expose: boolean }).can_expose, false, url)
  }
})

test('mock network: the diagnostics show Tailscale without counting it', async () => {
  type Read = { summary: string; checks: { id: string; status: string; detail: string }[] }
  const read = async (): Promise<Read> => {
    const d = (await mockRequest('GET', '/api/diagnostics')).body as Read
    return { summary: d.summary, checks: d.checks.map(({ id, status, detail }) => ({ id, status, detail })) }
  }
  const row = (d: Read, id: string) => d.checks.find((c) => c.id === id)
  const withoutTailscale = (d: Read) => d.checks.filter((c) => c.id !== 'tailscale')
  const on = await read()
  assert.deepEqual(
    on.checks.map((c) => c.id),
    ['bark', 'tailscale', 'docker', 'ports', 'static', 'apps', 'widgets', 'hoststat'],
  )
  assert.equal(on.summary, 'warn', 'the seed has a failed delivery')
  assert.deepEqual(row(on, 'tailscale'), { id: 'tailscale', status: 'ok', detail: '已连接，Hearth 可以修改 serve 配置' })
  // Every other state of Tailscale is「未启用」right under the outlets: nothing
  // else moves, and the summary does not count it.
  const notInstalled = '远程访问、预览 等功能可能需要Tailscale推荐安装'
  const noPermission = '已连接，但 Hearth 没有 Tailscale 权限：不能暴露应用，也不能改用 https'
  for (const [ts, detail] of [
    ['unconfigured', notInstalled],
    ['not_running', notInstalled],
    ['no_https', '已连接，但没有开启 HTTPS 证书'],
    ['denied', noPermission],
  ] as [TailnetStateName, string][]) {
    await stage({ ts })
    const d = await read()
    assert.deepEqual(row(d, 'tailscale'), { id: 'tailscale', status: 'off', detail }, ts)
    assert.deepEqual(withoutTailscale(d), withoutTailscale(on), ts)
    assert.equal(d.summary, on.summary, ts)
  }
  await stage({ ts: 'connected' })
  assert.deepEqual(await read(), on)
})

test('networkView: the rule for one row, without the routes', () => {
  const glyph = { char: 'A', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } }
  const base: HomeApp = {
    id: 'a', name: 'A', icon: { type: 'glyph', glyph }, kind: 'service', source: 'cli', widgets: [],
    local_url: 'http://127.0.0.1:5199/', remote_url: 'https://home-server.tailnet-name.ts.net:5199/',
  }
  const sc: NetworkScenario = { ts: 'connected', remote: 'ok', listen: 'lan', removed: {}, funnel: [], broken: [] }
  const link = { ...base, kind: 'link' as const, source: 'manual' as const }
  assert.deepEqual(appRemote(base, sc), { state: 'exposed', managed: true, port: 5199, url: base.remote_url })
  assert.equal(appRemote({ ...base, kind: 'builtin', source: 'builtin' }, sc).state, 'self')
  assert.equal(appRemote(link, sc).state, 'manual', "a served link got there through the user's entry")
  assert.equal(appRemote({ ...link, remote_url: undefined }, sc).state, 'manual_pending')
  assert.equal(appRemote({ ...link, remote_url: undefined, local_url: undefined }, sc).state, 'external')
  assert.equal(appRemote({ ...base, remote_url: undefined }, sc).state, 'auto_pending')
  assert.equal(appRemote(base, { ...sc, broken: ['a'] }).state, 'broken')
  assert.equal(appRemote(base, { ...sc, funnel: ['a'] }).state, 'funnel')
  const was = { a: { port: 5199, url: 'https://home-server.tailnet-name.ts.net:5199/' } }
  assert.equal(appRemote({ ...base, remote_url: undefined }, { ...sc, removed: was }).state, 'removed')
  // With the address back on the app, the entry is back too.
  assert.equal(appRemote(base, { ...sc, removed: was }).state, 'exposed')
  // An HTTP directTailnet address is manual (unmanaged); a link exposed by Hearth stays kind=link with managed=true.
  assert.deepEqual(
    appRemote({ ...link, remote_url: 'http://100.64.0.2:5199/' }, sc),
    { state: 'manual', managed: false, port: 5199, url: 'http://100.64.0.2:5199/' },
  )
  assert.deepEqual(
    appRemote({ ...link, managedExpose: true }, sc),
    { state: 'exposed', managed: true, port: 5199, url: base.remote_url },
  )
})

test('mock network: exposing a link preserves kind=link and upgrades http:// directTailnet', async () => {
  const created = await mockRequest('POST', '/api/apps/link', { name: 'SS Node', url: 'http://127.0.0.1:8333/' })
  assert.equal(created.status, 201)
  const app = created.body as HomeApp
  // Set an HTTP directTailnet remote_url and verify can_expose stays true.
  const patched = await mockRequest('PUT', `/api/apps/${app.id}/meta`, { remote_url: 'http://100.64.0.2:8333/' })
  assert.equal(patched.status, 200)
  assert.equal(((await mockRequest('GET', `/api/apps/${app.id}/context`)).body as { can_expose: boolean }).can_expose, true)

  const exposed = await mockRequest('POST', `/api/apps/${app.id}/expose`)
  assert.equal(exposed.status, 200, JSON.stringify(exposed.body))
  const after = exposed.body as HomeApp
  assert.equal(after.kind, 'link', 'exposing a link keeps kind=link')
  assert.ok(after.remote_url?.startsWith('https://'), `want https remote_url, got ${after.remote_url}`)
  assert.equal(row(await network(), app.id).remote.state, 'exposed')
  assert.equal(row(await network(), app.id).remote.managed, true)
  assert.equal(((await mockRequest('GET', `/api/apps/${app.id}/context`)).body as { can_expose: boolean }).can_expose, false)
})
