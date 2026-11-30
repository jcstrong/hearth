import { afterEach, beforeEach, describe, test } from 'node:test'
import assert from 'node:assert/strict'
import { appKey } from '../grid/order'
import { api } from '../lib/api'
import { mockRequest, reset as resetMock } from '../lib/mock'
import type { Candidate, HomeApp, IconMeta, LayoutItem } from '../lib/types'
import { enterEdit, getState, resetState, setState } from '../state/store'
import { addFromLibrary, removeBlock } from './session'
import {
  FRESH_MS,
  LIBRARY_COLLAPSED_KEY,
  buildSections,
  candidateAddress,
  candidateMeta,
  candidateTag,
  forgetAdoptions,
  freshAdoptions,
  markAdopted,
  newFoundCount,
  readCollapsedSections,
  toggleCollapsedSection,
  writeCollapsedSections,
  type LibrarySectionId,
} from './add'

// Tests of the「添加应用」panel (batch plan §3.9). The pure helpers run
// directly; addFromLibrary runs against the real store and the mock.

const icon: IconMeta = { type: 'glyph', glyph: { char: 'A', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } }

const app = (id: string, name: string, kind: HomeApp['kind'] = 'service'): HomeApp => ({
  id,
  name,
  icon,
  kind,
  source: 'cli',
  widgets: [],
})

const cand = (c: Partial<Candidate> & Pick<Candidate, 'id' | 'source' | 'port' | 'name' | 'local_url'>): Candidate => ({
  bind: 'loopback',
  icon,
  first_seen: 1,
  last_seen: 2,
  ...c,
})

// ---- pure helpers ----

test('buildSections: builtins under 官方, the rest under 我的应用, adopted candidates out of both discovery sections', () => {
  const apps = [
    app('system', '机器状态', 'builtin'),
    app('containers', '容器', 'builtin'),
    app('immich', 'Immich', 'link'),
    app('jjz', '进京证管家'),
  ]
  const cands = [
    cand({ id: 'port:5199', source: 'port', port: 5199, name: 'Demo', local_url: 'http://127.0.0.1:5199/' }),
    cand({
      id: 'port:18789',
      source: 'port',
      port: 18789,
      name: 'OpenClaw Gateway',
      local_url: 'http://127.0.0.1:18789/',
      app_id: 'openclaw',
    }),
    cand({ id: 'docker:plex:32400', source: 'docker', port: 32400, name: 'Plex', container: 'plex', local_url: 'http://127.0.0.1:32400/' }),
    cand({
      id: 'docker:jellyfin:8096',
      source: 'docker',
      port: 8096,
      name: 'Jellyfin',
      container: 'jellyfin',
      local_url: 'http://127.0.0.1:8096/',
      app_id: 'jellyfin',
    }),
  ]
  const s = buildSections(apps, cands)
  assert.deepEqual(new Set(s.official.map((a) => a.id)), new Set(['system', 'containers']))
  assert.deepEqual(new Set(s.mine.map((e) => e.app.id)), new Set(['immich', 'jjz']))
  assert.ok(s.mine.every((e) => !e.fresh), 'nothing was adopted just now')
  assert.deepEqual(s.ports.map((c) => c.id), ['port:5199'], 'the adopted port candidate is gone')
  assert.deepEqual(s.docker.map((c) => c.id), ['docker:plex:32400'], 'the adopted docker candidate is gone')
  assert.equal(newFoundCount(cands), 2)
})

test('buildSections sorts every section by name', () => {
  const s = buildSections(
    [app('ocgw', 'OpenClaw Gateway'), app('demo', 'Demo'), app('cw', 'Calibre-Web')],
    [
      cand({ id: 'docker:plex:32400', source: 'docker', port: 32400, name: 'Plex', container: 'plex', local_url: 'x' }),
      cand({ id: 'docker:calibre-web:8083', source: 'docker', port: 8083, name: 'Calibre-Web', container: 'calibre-web', local_url: 'x' }),
    ],
  )
  assert.deepEqual(
    s.mine.map((e) => e.app.name),
    ['Calibre-Web', 'Demo', 'OpenClaw Gateway'],
  )
  assert.deepEqual(s.docker.map((c) => c.name), ['Calibre-Web', 'Plex'])
})

test('buildSections: what was adopted just now leads 我的应用, newest first, and is the only thing marked fresh', () => {
  const apps = [app('adguard', 'AdGuard Home'), app('plex', 'Plex'), app('demo', 'Demo'), app('zeta', 'Zeta')]
  const s = buildSections(apps, [], ['plex', 'adguard'])
  assert.deepEqual(
    s.mine.map((e) => `${e.app.name}${e.fresh ? '*' : ''}`),
    ['Plex*', 'AdGuard Home*', 'Demo', 'Zeta'],
    'fresh in the order given (newest first), the rest by name after them'
  )
  // An id that is not an app changes nothing.
  assert.deepEqual(
    buildSections(apps, [], ['gone']).mine.map((e) => e.app.name),
    ['AdGuard Home', 'Demo', 'Plex', 'Zeta'],
  )
  // The input array is not reordered.
  assert.deepEqual(apps.map((a) => a.id), ['adguard', 'plex', 'demo', 'zeta'])
})

test('freshAdoptions: newest first, and only for a while', () => {
  forgetAdoptions()
  assert.deepEqual(freshAdoptions(1000), [])
  markAdopted('a', 1000)
  markAdopted('b', 1500)
  assert.deepEqual(freshAdoptions(1600), ['b', 'a'])
  // Half an hour later the first one is no longer "just adopted".
  assert.equal(FRESH_MS, 30 * 60_000)
  assert.deepEqual(freshAdoptions(1000 + FRESH_MS - 1), ['b', 'a'], 'just short of the limit it still is')
  assert.deepEqual(freshAdoptions(1000 + FRESH_MS), ['b'], 'at the limit it is not')
  assert.deepEqual(freshAdoptions(1500 + FRESH_MS - 1), ['b'])
  assert.deepEqual(freshAdoptions(1500 + FRESH_MS), [])
  // The same app adopted again moves back to the top.
  markAdopted('a', 5000)
  assert.deepEqual(freshAdoptions(5000), ['a', 'b'])
  // Every test starts from a clean list.
  markAdopted('x', 5000)
  forgetAdoptions()
  assert.deepEqual(freshAdoptions(5000), [])
})

test('candidateTag and candidateAddress', () => {
  assert.equal(candidateTag(cand({ id: 'p', source: 'port', port: 1, name: 'P', local_url: 'x' })), '端口')
  assert.equal(candidateTag(cand({ id: 'd', source: 'docker', port: 1, name: 'D', local_url: 'x' })), 'Docker')
  assert.equal(candidateAddress({ local_url: 'http://127.0.0.1:1/', url: 'http://box:1/' }), 'http://127.0.0.1:1/')
  assert.equal(candidateAddress({ local_url: '', url: 'http://box:1/' }), 'http://box:1/', 'no local address: the one discovery found')
  assert.equal(candidateAddress({ local_url: '', url: undefined }), '')
})

test('candidateMeta: port without process, port with process, docker container', () => {
  assert.equal(candidateMeta(cand({ id: 'port:5199', source: 'port', port: 5199, name: 'Demo', local_url: 'x' })), ':5199')
  assert.equal(
    candidateMeta(cand({ id: 'port:18789', source: 'port', port: 18789, name: 'OpenClaw Gateway', local_url: 'x', process: 'node' })),
    'node :18789',
  )
  assert.equal(candidateMeta(cand({ id: 'docker:plex:32400', source: 'docker', port: 32400, name: 'Plex', container: 'plex', local_url: 'x' })), 'plex')
})

test('newFoundCount counts only candidates without app_id', () => {
  assert.equal(newFoundCount([]), 0)
  assert.equal(
    newFoundCount([
      cand({ id: 'a', source: 'port', port: 1, name: 'A', local_url: 'x' }),
      cand({ id: 'b', source: 'port', port: 2, name: 'B', local_url: 'x', app_id: 'b-app' }),
      cand({ id: 'c', source: 'docker', port: 3, name: 'C', container: 'c', local_url: 'x' }),
    ]),
    2,
  )
})

// ---- addFromLibrary against the real store and the mock ----

describe('addFromLibrary against the mock', () => {
  const realFetch = globalThis.fetch
  const realRaf = globalThis.requestAnimationFrame

  beforeEach(() => {
    resetMock()
    resetState()
    globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const raw = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url
      if (!raw.startsWith('/api/')) return realFetch(input, init)
      const res = await mockRequest(init?.method ?? 'GET', raw, init?.body ? JSON.parse(String(init.body)) : undefined)
      return new Response(JSON.stringify(res.body), { status: res.status })
    }) as typeof fetch
    // addFromLibrary scrolls the new block into view on the next frame; Node
    // has no rAF and the callback would touch document, so it never runs.
    globalThis.requestAnimationFrame = (() => 0) as typeof requestAnimationFrame
  })

  afterEach(() => {
    globalThis.fetch = realFetch
    if (realRaf === undefined) delete (globalThis as { requestAnimationFrame?: unknown }).requestAnimationFrame
    else globalThis.requestAnimationFrame = realRaf
    resetState()
  })

  test('adding one app twice places two blocks with different keys', async () => {
    setState({ boot: 'ready', layout: await api.layout('desktop-horizontal'), apps: await api.homeApps() })
    assert.ok(enterEdit())
    const start = getState().edit!.draft

    // jjz is already on the seeded board, so every add gets a #suffix key.
    const jjzBefore = start.items.filter((i) => i.app_id === 'jjz').length
    addFromLibrary({ kind: 'app', appId: 'jjz' })
    addFromLibrary({ kind: 'app', appId: 'jjz' })
    let draft = getState().edit!.draft
    const jjz = draft.items.filter((i): i is LayoutItem => i.kind === 'app' && i.app_id === 'jjz')
    assert.equal(jjz.length, jjzBefore + 2, 'two new blocks of the same app')
    const added = jjz.filter((b) => b.key !== appKey('jjz'))
    assert.equal(added.length, 2)
    assert.notEqual(added[0].key, added[1].key)
    for (const b of added) assert.match(b.key, /^app:jjz#[a-z0-9]{8}$/)
    assert.equal(draft.items.length, start.items.length + 2)
    assert.equal(draft.items.at(-1)?.size, 'icon', 'a new instance starts as an icon')

    // Once hidden, the first instance added back takes the plain key first,
    // and leaves hidden.
    removeBlock(appKey('system'))
    removeBlock(appKey('containers'))
    addFromLibrary({ kind: 'app', appId: 'system' })
    addFromLibrary({ kind: 'app', appId: 'system' })
    draft = getState().edit!.draft
    const system = draft.items.filter((i): i is LayoutItem => i.kind === 'app' && i.app_id === 'system')
    assert.equal(system.length, 2)
    assert.equal(system[0].key, appKey('system'), 'the first instance takes the plain key')
    assert.match(system[1].key, /^app:system#[a-z0-9]{8}$/)
    assert.equal(draft.hidden.includes('system'), false, 'adding an instance takes the app out of hidden')
    assert.deepEqual(draft.hidden, ['containers'], 'other hidden apps stay')
  })
})

test('collapsed sections: read, write, toggle, and malformed storage', () => {
  const mem = new Map<string, string>()
  const storage = {
    getItem: (k: string) => mem.get(k) ?? null,
    setItem: (k: string, v: string) => void mem.set(k, v),
  }

  assert.deepEqual([...readCollapsedSections(storage)], [])

  let cur = toggleCollapsedSection(readCollapsedSections(storage), 'ports')
  cur = toggleCollapsedSection(cur, 'mine')
  writeCollapsedSections(cur, storage)
  assert.deepEqual([...readCollapsedSections(storage)].sort(), ['mine', 'ports'])

  cur = toggleCollapsedSection(readCollapsedSections(storage), 'ports')
  writeCollapsedSections(cur, storage)
  assert.deepEqual([...readCollapsedSections(storage)], ['mine'])

  // Malformed JSON and unknown section IDs are safely ignored.
  mem.set(LIBRARY_COLLAPSED_KEY, '{not-json')
  assert.deepEqual([...readCollapsedSections(storage)], [])
  mem.set(LIBRARY_COLLAPSED_KEY, JSON.stringify(['official', 'bogus', 123, 'docker']))
  assert.deepEqual([...readCollapsedSections(storage)].sort(), ['docker', 'official'] as LibrarySectionId[])
})
