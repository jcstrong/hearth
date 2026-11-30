import { test } from 'node:test'
import assert from 'node:assert/strict'
import { appSource, sourceLine } from './source'

// appSource says where an app came from, in the words the panel, the menus
// and the preview share. It must never throw: whatever an agent or an older
// server hands the front end has an answer.

test('appSource: a discovered app reads as Docker or as a port by what its service was', () => {
  assert.deepEqual(appSource({ source: 'discovered', container: 'plex' }), { tag: 'Docker', meta: 'plex' })
  // What Docker runs is Docker's, whatever process answered the port.
  assert.deepEqual(
    appSource({ source: 'discovered', container: 'jellyfin', process: 'docker-proxy', local_url: 'http://127.0.0.1:8096/' }),
    { tag: 'Docker', meta: 'jellyfin' },
  )
  assert.deepEqual(appSource({ source: 'discovered', process: 'node', local_url: 'http://127.0.0.1:18789/' }), {
    tag: '端口',
    meta: 'node :18789',
  })
  // No process known: the port alone. An address bound to one interface names the same port.
  assert.deepEqual(appSource({ source: 'discovered', local_url: 'http://127.0.0.1:8083/' }), { tag: '端口', meta: ':8083' })
  assert.deepEqual(appSource({ source: 'discovered', process: 'python3', local_url: 'http://192.168.1.10:8000/' }), {
    tag: '端口',
    meta: 'python3 :8000',
  })
  // A default port is dropped by the parser, so it is read off the protocol.
  assert.deepEqual(appSource({ source: 'discovered', local_url: 'http://127.0.0.1/' }), { tag: '端口', meta: ':80' })
  assert.deepEqual(appSource({ source: 'discovered', local_url: 'https://nas.example/' }), { tag: '端口', meta: ':443' })
})

test('appSource: every other source by its name, without a detail', () => {
  const table = [
    ['manual', '手动添加'],
    ['mcp', 'Agent 添加'],
    ['cli', '发布'],
    ['api', '发布'],
    ['builtin', '预装'],
  ] as const
  for (const [source, tag] of table) {
    assert.deepEqual(appSource({ source, container: 'plex', process: 'node' }), { tag, meta: '' }, source)
  }
})

test('appSource never throws, and leaves out what is missing or malformed', () => {
  assert.deepEqual(appSource({ source: 'discovered' }), { tag: '端口', meta: '' })
  assert.deepEqual(appSource({ source: 'discovered', local_url: 'not an address', process: 'node' }), { tag: '端口', meta: 'node' })
  // The port is only read off http(s); any other address counts as none.
  assert.deepEqual(appSource({ source: 'discovered', local_url: 'ftp://127.0.0.1:2121/' }), { tag: '端口', meta: '' })
  const malformed = { source: 'discovered', container: 42, process: {} } as unknown as Parameters<typeof appSource>[0]
  assert.deepEqual(appSource(malformed), { tag: '端口', meta: '' })
  // A source this front end does not know (an older or a newer server) has no tag; a key that
  // only exists up a prototype gives none either.
  const unknown: unknown[] = ['agent', '', 'constructor', 'toString', '__proto__', 7, null, undefined]
  for (const source of unknown) {
    assert.deepEqual(appSource({ source: source as never }), { tag: '', meta: '' }, String(source))
  }
})

test('sourceLine: the tag, and the detail after a dot', () => {
  assert.equal(sourceLine({ tag: 'Docker', meta: 'plex' }), 'Docker · plex')
  assert.equal(sourceLine({ tag: '端口', meta: 'node :18789' }), '端口 · node :18789')
  assert.equal(sourceLine({ tag: '手动添加', meta: '' }), '手动添加')
  assert.equal(sourceLine({ tag: '', meta: '' }), '')
})
