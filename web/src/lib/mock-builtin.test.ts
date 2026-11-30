import { beforeEach, test } from 'node:test'
import assert from 'node:assert/strict'
import { mockRequest, reset } from './mock'
import { BUILTIN_APPS, HOSTSTAT_CHECK, builtinMetrics, builtinPageHtml, builtinWidgetHtml, isBuiltinWidget, metricsStatus, setMetricsScenario } from './mock-builtin'
import { MOCK_KIT_CSS } from './mock-v1'
import type { Diagnostics, HomeApp } from './types'

// The parts of the two answers the tests read.
type Container = Record<string, unknown>
type SystemFrame = {
  at: string
  hostname: string
  cpu: { cores: number; percent: number; core_percent: number[] }
  memory: { used: number; free: number; total: number }
  disks: { mounts: unknown[] }
  net: { history: unknown[] }
  history: unknown[]
  processes: { top: { cpu_percent: number }[] }
  containers?: { total: number; running: number; stopped: number; restarting: number; list: Container[] }
  docker: { state: string; detail?: string }
  unavailable: string[]
}
type ContainerInfo = { id: string; name: string; image: string; state: string; status: string; memory_bytes?: number; memory_limit_bytes?: number; memory_unavailable?: string }
type ContainersFrame = { containers?: { list: ContainerInfo[] }; docker: { state: string; detail?: string } }
type Envelope = { error: { code: string; message: string; fix_hint?: string } }
type Err<T> = T | Envelope

const get = async <T>(path: string): Promise<{ status: number; body: T }> => {
  const r = await mockRequest('GET', path)
  return { status: r.status, body: r.body as T }
}
const metrics = (id: string) => get<Err<SystemFrame> & Err<ContainersFrame>>(`/apps/${id}/api/metrics`)
const app = async (id: string): Promise<HomeApp> => (await get<{ app: HomeApp }>(`/api/apps/${id}/context`)).body.app
const errorOf = (body: unknown): Envelope['error'] => (body as Envelope).error

beforeEach(() => reset())

// The mock's two official apps stand in for rows the server writes when it
// starts; the shapes here are the server's, so a page written against the
// mock is written against the server.
test('the official apps are declared as the server registers them', async () => {
  for (const id of ['system', 'containers'] as const) {
    const a = await app(id)
    assert.equal(a.kind, 'builtin')
    assert.equal(a.source, 'builtin')
    assert.deepEqual(a.widgets, BUILTIN_APPS[id].widgets, `${id}: its own size pages, as shipped`)
    assert.equal(a.lan_port, undefined, 'no access port')
    assert.equal(a.local_url, undefined)
    assert.equal(a.remote_url, undefined)
    assert.equal(a.icon.type, 'builtin')
    assert.equal(a.icon.builtin, id)
  }
  assert.deepEqual((await app('system')).widgets[0].sizes, ['s', 'm', 'l', 'xl'])
  assert.deepEqual((await app('containers')).widgets[0].sizes, ['m', 'l'])
  // First-time open places system (XL) and containers (L) on the home screen.
  const layout = await get<{ items: { app_id?: string; size: string }[]; hidden: string[] }>('/api/layouts/desktop-horizontal')
  assert.deepEqual(
    layout.body.items.slice(0, 2).map((i) => [i.app_id, i.size]),
    [
      ['system', 'xl'],
      ['containers', 'l'],
    ],
  )
  assert.deepEqual(layout.body.hidden, [])
})

test('the data endpoints answer with the part that is the app’s own', async () => {
  const system = await metrics('system')
  assert.equal(system.status, 200)
  const s = system.body as SystemFrame
  assert.equal(typeof s.at, 'string')
  assert.equal(typeof s.hostname, 'string')
  assert.equal(s.cpu.cores, 8)
  assert.equal(s.cpu.core_percent.length, s.cpu.cores, 'one share per logical processor')
  assert.ok(s.cpu.percent >= 0 && s.cpu.percent <= 100)
  assert.equal(typeof s.memory.used, 'number')
  assert.equal(s.memory.used + s.memory.free, s.memory.total)
  assert.equal(s.disks.mounts.length, 3)
  assert.ok(Array.isArray(s.disks.mounts), 'lists are arrays')
  assert.equal(s.net.history.length, 60, 'an hour, a point a minute')
  assert.equal(s.history.length, 60, 'five minutes, a point every five seconds')
  assert.deepEqual(
    s.processes.top.map((p: { cpu_percent: number }) => p.cpu_percent),
    [...s.processes.top].map((p: { cpu_percent: number }) => p.cpu_percent).sort((x, y) => y - x),
    'most processor time first',
  )
  assert.ok(s.processes.top.some((p: { cpu_percent: number }) => p.cpu_percent > 100), '100 is one processor busy')
  // The machine status shows the containers as a summary: counts, and per container its name, state and memory.
  assert.deepEqual(
    { total: s.containers!.total, running: s.containers!.running, stopped: s.containers!.stopped, restarting: s.containers!.restarting },
    { total: 5, running: 3, stopped: 1, restarting: 1 },
  )
  assert.deepEqual(Object.keys(s.containers!.list[0]!).sort(), ['memory_bytes', 'name', 'state'])
  assert.equal(s.docker.state, 'ok')
  assert.deepEqual(s.unavailable, [])

  const containers = await metrics('containers')
  assert.equal(containers.status, 200)
  const c = containers.body as ContainersFrame
  assert.equal('cpu' in c, false, 'nothing of the machine but the containers')
  assert.equal(c.containers!.list.length, 5)
  const db = c.containers!.list.find((x) => x.name === 'db')!
  assert.deepEqual(
    { id: db.id, image: db.image, state: db.state, status: db.status, memory_bytes: db.memory_bytes, memory_limit_bytes: db.memory_limit_bytes },
    { id: '1a'.repeat(32), image: 'db:16', state: 'running', status: 'Up 12 days', memory_bytes: 700 * 1024 ** 2, memory_limit_bytes: 2 * 1024 ** 3 },
  )
  const stopped = c.containers!.list.find((x) => x.name === 'nas')!
  assert.equal(stopped.memory_bytes, undefined, 'a container that is not running has no memory')
  assert.equal(stopped.memory_unavailable, 'the container is not running')
  assert.equal(c.containers!.list.find((x) => x.name === 'notes')!.memory_limit_bytes, undefined, 'no limit, no key')
  assert.ok(!JSON.stringify(c).includes('cpu_percent'), 'the containers app shows no container CPU')
})

test('an app that is not official, and the states a machine can be in', async () => {
  for (const id of ['weather', 'nope']) {
    const r = await metrics(id)
    assert.equal(r.status, 404)
    assert.equal(errorOf(r.body).code, 'not_found')
  }
  setMetricsScenario('unsupported')
  let r = await metrics('system')
  assert.equal(r.status, 501)
  assert.equal(errorOf(r.body).code, 'metrics_unsupported')
  setMetricsScenario('down')
  r = await metrics('containers')
  assert.equal(r.status, 503)
  assert.equal(errorOf(r.body).code, 'metrics_unavailable')
  setMetricsScenario('nodocker')
  r = await metrics('containers')
  assert.equal(r.status, 200, 'no Docker is a state, not an error')
  const withoutDocker = r.body as ContainersFrame
  assert.equal(withoutDocker.containers, undefined)
  assert.equal(withoutDocker.docker.state, 'missing')
  assert.equal(withoutDocker.docker.detail, 'the Docker socket was not found')
  assert.equal(((await metrics('system')).body as SystemFrame).containers, undefined, 'the machine status has no container block either')
  reset()
  assert.equal(((await metrics('containers')).body as ContainersFrame).docker.state, 'ok', 'reset() puts the machine back')
  assert.equal(metricsStatus({ error: { code: 'x', message: '' } }), 404)
})

test('the pages that stand in for the ones the binary ships', async () => {
  const page = await mockRequest('GET', '/apps/system/')
  assert.equal(page.status, 200)
  assert.ok(String(page.body).includes('data-builtin="system"'))
  assert.ok(String(page.body).includes('/apps/system/api/metrics'))
  const containersPage = await mockRequest('GET', '/apps/containers/')
  assert.equal(containersPage.status, 200)
  assert.ok(String(containersPage.body).includes('data-builtin="containers"'))
  assert.ok(String(containersPage.body).includes('/apps/containers/api/metrics'))
  assert.equal((await mockRequest('GET', '/apps/nope/')).status, 404)
  assert.equal((await mockRequest('GET', '/apps/system/other.html')).status, 404, 'only the page’s own address')
  assert.equal(builtinPageHtml('weather'), null)

  // Stand-in token values: only the inlining is under test, no colour is ever drawn from them.
  const tokens = { t1: 'AAA', accent: 'BBB', ok: 'CCC', exited: 'DDD' }
  const card = builtinWidgetHtml('system', 'overview', 'l', 'phone', 'night', tokens, MOCK_KIT_CSS)
  assert.ok(card)
  for (const want of ['data-builtin="system"', 'data-widget="overview"', '--t1:AAA;', '--exited:DDD;', '--accent:', '--ok:', '.hero', '机器状态', 'home-server']) {
    assert.ok(card.includes(want), `the size page lacks ${want}`)
  }
  assert.ok(!card.includes('组件页面还没有做'), 'system overview uses the real mock widget stand-in')
  setMetricsScenario('unsupported')
  const unsup = builtinWidgetHtml('system', 'overview', 'm', 'desktop', 'light', tokens, MOCK_KIT_CSS)
  assert.ok(unsup && unsup.includes('metrics_unsupported'))
  reset()
  const containersCard = builtinWidgetHtml('containers', 'summary', 'm', 'desktop', 'light', tokens, MOCK_KIT_CSS)
  assert.ok(containersCard)
  for (const want of ['data-builtin="containers"', 'data-widget="summary"', '--exited:DDD;', 'var(--exited)', 'home-server', 'photos']) {
    assert.ok(containersCard.includes(want), `the containers size page lacks ${want}`)
  }
  setMetricsScenario('nodocker')
  assert.ok(builtinWidgetHtml('containers', 'summary', 'l', 'phone', 'dark', tokens, MOCK_KIT_CSS)?.includes('"state":"missing"'))
  setMetricsScenario('unsupported')
  assert.ok(builtinWidgetHtml('containers', 'summary', 'm', 'desktop', 'light', tokens, MOCK_KIT_CSS)?.includes('metrics_unsupported'))
  reset()
  assert.equal(builtinWidgetHtml('system', 'summary', 'm', 'desktop', 'light', tokens, MOCK_KIT_CSS), null, 'not a page the machine status ships')
  assert.equal(builtinWidgetHtml('weather', 'overview', 'm', 'desktop', 'light', tokens, MOCK_KIT_CSS), null)
  assert.ok(isBuiltinWidget('containers', 'summary') && !isBuiltinWidget('containers', 'overview'))
})

test('the diagnostics carry the check for the machine the official apps read', async () => {
  const d = (await mockRequest('GET', '/api/diagnostics')).body as Diagnostics
  const check = d.checks.find((c) => c.id === 'hoststat')
  assert.deepEqual(check, HOSTSTAT_CHECK)
  assert.ok(d.checks.findIndex((c) => c.id === 'hoststat') > d.checks.findIndex((c) => c.id === 'apps'), 'after the app health, as the server has it')
})

test('the numbers move with the clock, and the shapes hold at any time', () => {
  const a = builtinMetrics('system', 1_700_000_000_000) as SystemFrame
  const b = builtinMetrics('system', 1_700_000_030_000) as SystemFrame
  assert.notEqual(a.cpu.percent, b.cpu.percent)
  assert.ok((b.net.history.at(-1) as { rx_bps: number }).rx_bps > 0)
  assert.equal(a.net.history.length, 60)
  assert.equal('error' in (builtinMetrics('nope', 0) as object), true)
})
