import { afterEach, beforeEach, describe, test } from 'node:test'
import assert from 'node:assert/strict'
import { appKey } from '../grid/order'
import { pack } from '../grid/pack'
import { ApiError, api } from '../lib/api'
import { mockRequest, reset as resetMock } from '../lib/mock'
import type { Candidate, DeletedApp, HomeApp, IconMeta, LayoutItem } from '../lib/types'
import { enterEdit, getState, resetState, setState, setUI } from '../state/store'
import { addFromLibrary, getSession, installSession, purgeAppFromSession, removeBlock, undo } from './session'
import {
  FRESH_MS,
  LIBRARY_COLLAPSED_KEY,
  appsOnBoard,
  buildSections,
  candidateAddress,
  candidateMeta,
  candidateTag,
  forgetAdoptions,
  freshAdoptions,
  libraryAppAddress,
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

/** A discovered app as adoption stores it: a Docker one keeps its container, one found on a port its process and address. */
const found = (id: string, name: string, extra: Partial<HomeApp> = {}): HomeApp => ({
  id,
  name,
  icon,
  kind: 'link',
  source: 'discovered',
  widgets: [],
  ...extra,
})

/** A block of `appId` on the board. */
const block = (appId: string): LayoutItem => ({ key: appKey(appId), kind: 'app', app_id: appId, size: 'icon' })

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

test('buildSections: a discovered app that is not on the board is back in its discovery section and leaves 我的应用', () => {
  const apps = [
    found('app-32400', 'Plex', { container: 'plex' }),
    found('app-8096', 'Jellyfin', { container: 'jellyfin' }),
    found('app-18789', 'Gateway', { process: 'node', local_url: 'http://127.0.0.1:18789/' }),
    app('notes', 'Notes'),
    { ...app('wiki', 'Wiki', 'link'), source: 'manual' as const },
    app('system', '机器状态', 'builtin'),
  ]
  const cands = [
    cand({ id: 'docker:radarr:7878', source: 'docker', port: 7878, name: 'Radarr', container: 'radarr', local_url: 'x' }),
    cand({ id: 'port:8080', source: 'port', port: 8080, name: 'Demo', process: 'python3', local_url: 'x' }),
  ]
  const s = buildSections(apps, cands, [], appsOnBoard([block('notes')]))
  assert.deepEqual(
    s.docker.map((e) => [e.kind, e.id, e.tag, e.meta]),
    [
      ['app', 'app-8096', 'Docker', 'jellyfin'],
      ['app', 'app-32400', 'Docker', 'plex'],
      ['candidate', 'docker:radarr:7878', 'Docker', 'radarr'],
    ],
    'sorted by name among the candidates, with what the service was',
  )
  assert.deepEqual(
    s.ports.map((e) => [e.kind, e.id, e.tag, e.meta]),
    [
      ['candidate', 'port:8080', '端口', 'python3 :8080'],
      ['app', 'app-18789', '端口', 'node :18789'],
    ],
  )
  assert.deepEqual(s.mine.map((e) => e.app.id), ['notes', 'wiki'], 'the other sources stay, on the board or not')
  assert.deepEqual(s.official.map((a) => a.id), ['system'])
})

test('buildSections: a discovered app on the board is mine, and without the board every app is', () => {
  const apps = [found('app-32400', 'Plex', { container: 'plex' }), found('app-18789', 'Gateway', { process: 'node', local_url: 'http://127.0.0.1:18789/' })]
  const both = [block('app-32400'), { ...block('app-18789'), key: 'app:app-18789#abcdefgh' }, block('notes')]
  const on = buildSections(apps, [], [], appsOnBoard(both))
  assert.deepEqual(on.mine.map((e) => e.app.id), ['app-18789', 'app-32400'], 'both, by name as the section is')
  assert.deepEqual([...on.ports, ...on.docker], [])

  // One of them taken off: only that one goes back.
  const half = buildSections(apps, [], [], appsOnBoard([both[0]]))
  assert.deepEqual(half.mine.map((e) => e.app.id), ['app-32400'])
  assert.deepEqual(half.ports.map((e) => e.id), ['app-18789'])

  // No board given: nothing goes back.
  const none = buildSections(apps, [])
  assert.deepEqual(none.mine.map((e) => e.app.id), ['app-18789', 'app-32400'])
  assert.deepEqual([...none.ports, ...none.docker], [])
})

test('appsOnBoard: the apps that have a block, spacers left out', () => {
  assert.deepEqual(appsOnBoard([]), new Set())
  assert.deepEqual(
    appsOnBoard([block('plex'), { key: 'spacer:1', kind: 'spacer', size: 'icon' }, { ...block('plex'), key: 'app:plex#2' }, block('notes')]),
    new Set(['plex', 'notes']),
  )
})

test('buildSections: every entry of 我的应用 carries its source, in the words a discovery entry uses', () => {
  const apps = [
    found('app-32400', 'Plex', { container: 'plex' }),
    found('app-18789', 'Gateway', { process: 'node', local_url: 'http://127.0.0.1:18789/' }),
    { ...app('github', 'GitHub', 'link'), source: 'manual' as const },
    { ...app('notes', 'Notes'), source: 'mcp' as const },
    { ...app('daily', 'Daily'), source: 'cli' as const },
    app('system', '机器状态', 'builtin'),
  ]
  const s = buildSections(apps, [], [], appsOnBoard([block('app-32400'), block('app-18789')]))
  assert.deepEqual(
    s.mine.map((e) => [e.app.id, e.source.tag, e.source.meta]),
    [
      ['daily', '发布', ''],
      ['app-18789', '端口', 'node :18789'],
      ['github', '手动添加', ''],
      ['notes', 'Agent 添加', ''],
      ['app-32400', 'Docker', 'plex'],
    ],
    'what was found on this machine keeps its container, or its process and port; the rest only say how they were added'
  )
  // What was adopted just now is told the same way; it only moves to the top.
  const [top] = buildSections(apps, [], ['app-32400'], appsOnBoard([block('app-32400')])).mine
  assert.deepEqual([top.app.id, top.fresh, top.source.tag, top.source.meta], ['app-32400', true, 'Docker', 'plex'])
})

test('buildSections: what was adopted just now leads 我的应用, newest first', () => {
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

test('buildSections: the deleted apps sit under 发现 · 未采纳 by name, each with its source, and nowhere else', () => {
  const gone = (id: string, name: string, extra: Partial<HomeApp> = {}): DeletedApp => ({ ...found(id, name, extra), deleted_at: 5 })
  // Given out of order: the section sorts them by name like the discovery sections.
  const deleted: DeletedApp[] = [{ ...app('notes', 'Notes', 'link'), source: 'manual', deleted_at: 4 }, gone('immich', 'Immich', { container: 'immich_server' })]
  const s = buildSections([app('jjz', '进京证管家')], [], [], undefined, deleted)
  assert.deepEqual(
    s.unadopted.map((e) => (e.kind === 'deleted' ? [e.app.id, e.app.deleted_at, e.tag, e.meta] : ['candidate', e.id])),
    [
      ['immich', 5, 'Docker', 'immich_server'],
      ['notes', 4, '手动添加', null],
    ],
  )
  // And nowhere else: a deleted app is not on the board, whatever the draft says.
  assert.deepEqual(s.mine.map((e) => e.app.id), ['jjz'])
  assert.deepEqual(buildSections([], [], [], new Set(['immich']), deleted).ports, [])
  assert.deepEqual(buildSections([], []).unadopted, [], 'nothing deleted: empty, not missing')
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

  test('a discovered app taken off the board is under 发现 until it is put back', async () => {
    setState({
      boot: 'ready',
      layout: await api.layout('desktop-horizontal'),
      apps: await api.homeApps(),
      candidates: await api.candidates(),
    })
    assert.ok(enterEdit())
    // The undo history is what the app installs while editing; without it the removal could not be undone.
    const stop = installSession()
    try {
      const sections = () =>
        buildSections(getState().apps, getState().candidates ?? [], [], appsOnBoard(getState().edit!.draft.items))
      const returned = (s: ReturnType<typeof buildSections>) => [...s.ports, ...s.docker].filter((e) => e.kind === 'app')

      // immich is the seed's discovered link, a Docker service, and it starts on the board.
      assert.ok(getState().apps.some((a) => a.id === 'immich' && a.source === 'discovered' && a.container === 'immich_server'))
      assert.deepEqual(returned(sections()), [])

      removeBlock(appKey('immich'))
      let s = sections()
      assert.deepEqual(
        returned(s).map((e) => [e.id, e.tag, e.meta]),
        [['immich', 'Docker', 'immich_server']],
      )
      assert.ok(!s.mine.some((e) => e.app.id === 'immich'), 'and it is no longer under 我的应用')

      // The removal undone puts the block back, so the app is mine again.
      undo()
      s = sections()
      assert.ok(s.mine.some((e) => e.app.id === 'immich'))
      assert.deepEqual(returned(s), [])

      // Off again, then added from 发现: the same app goes back on the board, everything it has included.
      removeBlock(appKey('immich'))
      const entry = returned(sections())[0]
      assert.ok(entry && entry.kind === 'app')
      addFromLibrary({ kind: 'app', appId: entry.app.id })
      const draft = getState().edit!.draft
      assert.equal(draft.hidden.includes('immich'), false)
      assert.ok(draft.items.some((i) => i.app_id === 'immich'))
      assert.ok(sections().mine.some((e) => e.app.id === 'immich'))
      assert.deepEqual(returned(sections()), [])
    } finally {
      stop()
    }
  })

  test('a deleted app is under 发现 · 未采纳 with its service gone from 发现, and comes back on the board', async () => {
    setState({
      boot: 'ready',
      layout: await api.layout('desktop-horizontal'),
      apps: await api.homeApps(),
      candidates: await api.candidates(),
      deleted: await api.deletedApps(),
    })
    assert.ok(enterEdit())
    const stop = installSession()
    try {
      const sections = () =>
        buildSections(getState().apps, getState().candidates ?? [], [], appsOnBoard(getState().edit!.draft.items), getState().deleted ?? [])
      const reload = async (): Promise<void> =>
        setState({ apps: await api.homeApps(), candidates: await api.candidates(), deleted: await api.deletedApps() })

      // jellyfin is the seed's app with a candidate linked to it.
      assert.ok(getState().candidates!.some((c) => c.id === 'docker:jellyfin:8096' && c.app_id === 'jellyfin'))
      assert.deepEqual(sections().unadopted.filter((e) => e.kind === 'deleted'), [])

      await api.deleteApp('jellyfin')
      await reload()
      let s = sections()
      assert.deepEqual(
        s.unadopted.filter((e) => e.kind === 'deleted').map((e) => e.id),
        ['jellyfin'],
      )
      assert.ok(!getState().candidates!.some((c) => c.id === 'docker:jellyfin:8096'), 'the service is not found under 发现')
      assert.ok(!s.mine.some((e) => e.app.id === 'jellyfin'))

      // Left click under 发现 · 未采纳: the app comes back as it was and goes on the board.
      await api.restoreApp('jellyfin')
      await reload()
      addFromLibrary({ kind: 'app', appId: 'jellyfin' })
      s = sections()
      assert.deepEqual(s.unadopted.filter((e) => e.kind === 'deleted'), [])
      assert.ok(getState().edit!.draft.items.some((i) => i.app_id === 'jellyfin'), 'back on the board')
      assert.ok(getState().candidates!.some((c) => c.id === 'docker:jellyfin:8096' && c.app_id === 'jellyfin'))
      assert.ok(s.mine.some((e) => e.app.id === 'jellyfin'))
      // Restoring what is not deleted is refused.
      await assert.rejects(api.restoreApp('jellyfin'), (e: unknown) => e instanceof ApiError && e.code === 'app_not_found')
    } finally {
      stop()
    }
  })

  test('adopting from 发现 · 未采纳 moves candidates and deleted apps to their target group without placing on board', async () => {
    setState({
      boot: 'ready',
      layout: await api.layout('desktop-horizontal'),
      apps: await api.homeApps(),
      candidates: await api.candidates(),
      deleted: await api.deletedApps(),
    })
    // Installed before entering, as the app does: the session then starts clean instead of with the previous test's undo steps.
    const stop = installSession()
    try {
      assert.ok(enterEdit())
      const sections = () =>
        buildSections(getState().apps, getState().candidates ?? [], [], appsOnBoard(getState().edit!.draft.items), getState().deleted ?? [])
      const reload = async (): Promise<void> =>
        setState({ apps: await api.homeApps(), candidates: await api.candidates(), deleted: await api.deletedApps() })

      // A deleted discovered app restored without placing on board goes to 发现 · Docker (or 发现 · 端口).
      // The seed's jellyfin was added by the agent (a candidate is merely linked to it), so a service is adopted from discovery first.
      const plex = await api.adoptCandidate('docker:plex:32400')
      await api.deleteApp(plex.id)
      purgeAppFromSession(plex.id)
      await reload()
      assert.ok(sections().unadopted.some((e) => e.kind === 'deleted' && e.id === plex.id))
      await api.restoreApp(plex.id)
      await reload()
      assert.ok(!sections().unadopted.some((e) => e.id === plex.id))
      assert.ok(sections().docker.some((e) => e.kind === 'app' && e.id === plex.id))
      assert.ok(!getState().edit!.draft.items.some((i) => i.app_id === plex.id), 'not placed on the board')

      // A deleted manual/published app restored without placing on board goes back to 我的应用. Its block
      // was taken off first, an undo step that would put a deleted app back on the board: the purge strips it.
      removeBlock(appKey('github'))
      assert.equal(getSession().canUndo, true)
      await api.deleteApp('github')
      purgeAppFromSession('github')
      assert.equal(getSession().canUndo, false)
      await reload()
      assert.ok(sections().unadopted.some((e) => e.kind === 'deleted' && e.id === 'github'))
      await api.restoreApp('github')
      await reload()
      assert.ok(!sections().unadopted.some((e) => e.id === 'github'))
      assert.ok(sections().mine.some((e) => e.app.id === 'github'))
    } finally {
      stop()
    }
  })

  test('deleting a candidate moves it under 发现 · 未采纳, and adopting it again brings the stored app back', async () => {
    setState({
      boot: 'ready',
      layout: await api.layout('desktop-horizontal'),
      apps: await api.homeApps(),
      candidates: await api.candidates(),
      deleted: await api.deletedApps(),
    })
    const before = getState().apps.length
    assert.ok(getState().candidates!.some((c) => c.id === 'port:5199' && !c.app_id))

    const entry = await api.deleteCandidate('port:5199')
    assert.deepEqual([entry.id, entry.name, entry.source, entry.lan_port], ['demo', 'Demo', 'discovered', undefined])
    assert.ok(entry.deleted_at > 0)
    assert.equal((await api.homeApps()).length, before, 'no app was created')
    assert.ok(!(await api.candidates()).some((c) => c.id === 'port:5199'), 'gone from 发现')
    assert.deepEqual(
      (await api.deletedApps()).map((d) => d.id),
      ['demo'],
    )
    await assert.rejects(api.deleteCandidate('port:5199'), (e: unknown) => e instanceof ApiError && e.code === 'candidate_deleted')

    // The stored app, not a second one.
    const back = await api.adoptCandidate('port:5199')
    assert.equal(back.id, 'demo')
    assert.deepEqual(await api.deletedApps(), [])
    assert.equal((await api.candidates()).find((c) => c.id === 'port:5199')?.app_id, 'demo')
    await assert.rejects(api.deleteCandidate('port:5199'), (e: unknown) => e instanceof ApiError && e.code === 'candidate_adopted')
  })

  test('after a block with a stored position the new block is shown right behind it', async () => {
    const layout = await api.layout('desktop-horizontal')
    // A board that was dragged: every block keeps its place, so nothing makes room for a new one.
    const items: LayoutItem[] = [
      { key: appKey('system'), kind: 'app', app_id: 'system', size: 'l', x: 0, y: 0 },
      { key: appKey('containers'), kind: 'app', app_id: 'containers', size: 'm', x: 4, y: 0 },
      { key: appKey('alist'), kind: 'app', app_id: 'alist', size: 'icon', x: 4, y: 2 },
      { key: appKey('plex'), kind: 'app', app_id: 'plex', size: 'icon', x: 5, y: 2 },
    ]
    setState({ boot: 'ready', layout: { ...layout, items, hidden: [] }, apps: await api.homeApps() })
    assert.ok(enterEdit())
    const shown = (): string => {
      const { items: draft } = getState().edit!.draft
      return pack(draft, layout.grid, false)
        .slice()
        .sort((a, b) => a.y - b.y || a.x - b.x)
        .map((p) => p.key)
        .join(' ')
    }

    // The panel says「添加到「plex」之后」; the order alone would show it above Plex, at (8, 0).
    setUI({ focusKey: appKey('plex') })
    addFromLibrary({ kind: 'app', appId: 'jjz' })
    let draft = getState().edit!.draft
    const first = draft.items.find((i) => i.app_id === 'jjz' && i.x !== undefined)!
    assert.deepEqual([first.x, first.y], [6, 2])
    assert.equal(shown(), 'app:system app:containers app:alist app:plex ' + first.key)

    // The next add goes after the one just added, and so they line up.
    addFromLibrary({ kind: 'app', appId: 'jjz' })
    draft = getState().edit!.draft
    const second = draft.items.at(-1)!
    assert.deepEqual([second.x, second.y], [7, 2])
    assert.equal(getState().ui.focusKey, second.key)

    // A spacer added after alist when plex sits immediately beside it inserts directly at (5, 2) and shifts plex right.
    setUI({ focusKey: appKey('alist') })
    addFromLibrary({ kind: 'spacer', size: 's' })
    const block = getState().edit!.draft.items.find((i) => i.kind === 'spacer')!
    assert.deepEqual([block.x, block.y, block.size], [5, 2, 's'])
    assert.equal(getState().edit!.draft.items[3], block)
    const plexAfter = getState().edit!.draft.items.find((i) => i.key === appKey('plex'))!
    assert.deepEqual([plexAfter.x, plexAfter.y], [7, 2])

    // Without a selected block the new one appends after the visually last block instead of falling into an earlier hole.
    setUI({ focusKey: null })
    addFromLibrary({ kind: 'app', appId: 'immich' })
    const last = getState().edit!.draft.items.at(-1)!
    assert.deepEqual([last.x, last.y], [10, 2])
  })
})

test('collapsed sections: read, write, toggle, legacy migration, and malformed storage', () => {
  const mem = new Map<string, string>()
  const storage = {
    getItem: (k: string) => mem.get(k) ?? null,
    setItem: (k: string, v: string) => void mem.set(k, v),
  }

  // 「发现 · 未采纳」defaults to collapsed when storage is unset.
  assert.deepEqual([...readCollapsedSections(storage)], ['unadopted'])

  let cur = toggleCollapsedSection(readCollapsedSections(storage), 'ports')
  cur = toggleCollapsedSection(cur, 'mine')
  writeCollapsedSections(cur, storage)
  assert.deepEqual([...readCollapsedSections(storage)].sort(), ['mine', 'ports', 'unadopted'])

  cur = toggleCollapsedSection(readCollapsedSections(storage), 'ports')
  cur = toggleCollapsedSection(cur, 'unadopted')
  writeCollapsedSections(cur, storage)
  assert.deepEqual([...readCollapsedSections(storage)], ['mine'])

  // Malformed JSON falls back to the default; legacy 'other' maps to 'unadopted'; unknown IDs are ignored.
  mem.set(LIBRARY_COLLAPSED_KEY, '{not-json')
  assert.deepEqual([...readCollapsedSections(storage)], ['unadopted'])
  mem.set(LIBRARY_COLLAPSED_KEY, JSON.stringify(['official', 'other', 'deleted', 'bogus', 123, 'docker']))
  assert.deepEqual([...readCollapsedSections(storage)].sort(), ['docker', 'official', 'unadopted'] as LibrarySectionId[])
})

test('buildSections: other candidates and deleted apps merge into 发现 · 未采纳, while adopted apps stay in 发现 · 端口/Docker', () => {
  const apps = [
    found('mihomo', 'MetaCubeXD', { process: 'mihomo', local_url: 'http://192.168.1.10:9090/ui/' }),
    found('web', 'Web App', { process: 'nginx', local_url: 'http://192.168.1.10:8080/' }),
  ]
  const cands = [
    cand({ id: 'port:9090', source: 'port', port: 9090, name: 'mihomo', process: 'mihomo', local_url: 'http://192.168.1.10:9090/', app_id: 'mihomo', other: true }),
    cand({ id: 'port:9091', source: 'port', port: 9091, name: 'api', process: 'api', local_url: 'http://192.168.1.10:9091/', other: true }),
    cand({ id: 'port:8080', source: 'port', port: 8080, name: 'Web App', process: 'nginx', local_url: 'http://192.168.1.10:8080/', app_id: 'web' }),
    cand({ id: 'port:3000', source: 'port', port: 3000, name: 'Grafana', process: 'grafana', local_url: 'http://192.168.1.10:3000/' }),
  ]
  const deleted: DeletedApp[] = [{ ...app('old-app', 'Beta', 'link'), source: 'manual', deleted_at: 100 }]
  const s = buildSections(apps, cands, [], new Set(), deleted)
  assert.deepEqual(
    s.unadopted.map((e) => [e.kind, e.id, e.name]),
    [
      ['candidate', 'port:9091', 'api'],
      ['deleted', 'old-app', 'Beta'],
    ],
  )
  assert.deepEqual(
    s.ports.map((e) => [e.kind, e.id]),
    [
      ['candidate', 'port:3000'],
      ['app', 'mihomo'],
      ['app', 'web'],
    ],
  )
  assert.equal(newFoundCount(cands), 1, 'other candidates do not inflate the new-found count')
})

test('libraryAppAddress: resolves live, builtin, and deleted app addresses', () => {
  assert.equal(
    libraryAppAddress(app('system', '机器状态', 'builtin'), '192.168.1.10', false, 'http://192.168.1.10:7700'),
    'http://192.168.1.10:7700/apps/system/',
  )
  assert.equal(
    libraryAppAddress({ ...app('plex', 'Plex', 'link'), local_url: 'http://127.0.0.1:32400/', lan_port: 8501 }, '192.168.1.10', false),
    'http://192.168.1.10:8501/',
  )
  // A deleted app has no lan_port and may only have a loopback local_url; still falls back to it.
  assert.equal(
    libraryAppAddress({ ...app('demo', 'Demo', 'link'), local_url: 'http://127.0.0.1:5199/' }, '192.168.1.10', false),
    'http://127.0.0.1:5199/',
  )
})
