import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { HomeApp, Size, WidgetDecl, WidgetSize, WidgetSource } from './types'
import { normalizeHomeApp, normalizeWidget, type DeclNote } from './decl'
import { blockContent, largestWidget, previewOf, widgetFor } from './widget'

// Widget declarations as the page keeps them: for any input at all there is
// an output, it is always of one shape, and reading it again changes nothing.

/** The shapes `hearth app list --json` prints, as the wire carries them: summary:m,l · overview:s,m,l,xl · region-m:m:21600 · preview::300 */
const SUMMARY = { name: 'summary', sizes: ['m', 'l'], refresh: 0 }
const OVERVIEW = { name: 'overview', sizes: ['s', 'm', 'l', 'xl'], refresh: 0 }
const REGION_M = { name: 'region-m', source: 'embed', sizes: ['m'], refresh: 21_600, embed: { url: 'http://192.168.1.10:8080/' } }
const PREVIEW_PAGE = { name: 'preview', source: 'page', refresh: 300, page: { hosting: 'hearth', version: 1 } }

const NAME = /^[a-z0-9][a-z0-9-]{0,31}$/
const SIZES: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']
const SOURCES: readonly WidgetSource[] = ['embed', 'template', 'page']

/** What normalizeWidget keeps of a declaration, and what it says of it, without writing to the console. */
function kept(decl: unknown): { decl: WidgetDecl | null; notes: DeclNote[] } {
  const notes: DeclNote[] = []
  return { decl: normalizeWidget(decl, 'test[0]', (n) => notes.push(n)), notes }
}

const v1App = (widgets: unknown, more: Record<string, unknown> = {}): HomeApp =>
  ({
    id: 'photos',
    name: 'Photos',
    kind: 'link',
    source: 'manual',
    widgets,
    icon: { type: 'emoji', emoji: '📷', glyph: { char: 'P', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
    ...more,
  }) as HomeApp

test('normalizeWidget: the shapes a declaration comes in, and the sizes each ends with', () => {
  // Whole ones are the same objects: the board finds the page of a size by identity.
  for (const decl of [SUMMARY, OVERVIEW, REGION_M, { ...PREVIEW_PAGE, sizes: [] }]) {
    const { decl: out, notes } = kept(decl)
    assert.equal(out, decl)
    assert.deepEqual(notes, [])
  }
  // A page for the preview alone whose sizes are missing, or null — what a server that kept an empty list as null sends: no sizes, and nothing to say.
  for (const sizes of [null, undefined]) {
    const { decl, notes } = kept({ ...PREVIEW_PAGE, sizes })
    assert.deepEqual(decl, { ...PREVIEW_PAGE, sizes: [] }, `sizes ${String(sizes)}`)
    assert.deepEqual(notes, [], `sizes ${String(sizes)}`)
  }
  // Sizes that are not a list at all: not a declaration the server could have decoded, so dropped, and it says so.
  for (const sizes of ['m,l', 7, { m: true }, true]) {
    const { decl, notes } = kept({ ...PREVIEW_PAGE, sizes })
    assert.equal(decl, null, `sizes ${JSON.stringify(sizes)}`)
    assert.equal(notes.length, 1, `sizes ${JSON.stringify(sizes)}`)
    assert.match(notes[0].reason, /^dropped, its sizes .* are not a list$/)
  }
  // A list with anything in it that is not a size, or a size twice: the declaration is dropped, as the server drops it.
  const { decl, notes } = kept({ ...SUMMARY, sizes: ['m', '2x', 1, null, 'l', 'm', 'xl'] })
  assert.equal(decl, null)
  assert.equal(notes.length, 1)
  assert.match(notes[0].reason, /^dropped, its sizes .* are not sizes, each once/)
  // The refresh: missing or null is none, as the server decodes it; a number stands.
  for (const refresh of [null, undefined]) {
    const { decl, notes } = kept({ ...SUMMARY, refresh })
    assert.deepEqual(decl, { ...SUMMARY, refresh: 0 }, `refresh ${String(refresh)}`)
    assert.deepEqual(notes, [], `refresh ${String(refresh)}`)
  }
  assert.equal(kept({ ...SUMMARY, refresh: 600 }).decl?.refresh, 600)
  // A refresh that is anything else: dropped, as the server's decoding drops it.
  for (const refresh of ['600', 'x', NaN, Infinity, true, { seconds: 600 }]) {
    const { decl, notes } = kept({ ...SUMMARY, refresh })
    assert.equal(decl, null, `refresh ${String(refresh)}`)
    assert.equal(notes.length, 1, `refresh ${String(refresh)}`)
    assert.match(notes[0].reason, /^dropped, its refresh .* is not a number$/)
  }
})

test('normalizeWidget: what is not a declaration is dropped, and said so', () => {
  const broken: { why: string; decl: unknown }[] = [
    { why: 'not an object', decl: 42 },
    { why: 'null', decl: null },
    { why: 'a string', decl: 'today' },
    { why: 'a list', decl: ['today'] },
    { why: 'no name', decl: { sizes: ['m'] } },
    { why: 'an empty name', decl: { name: '', sizes: ['m'] } },
    { why: 'a name that is not text', decl: { name: ['a'], sizes: ['m'] } },
    { why: 'a name with a space', decl: { name: 'Bad Name', sizes: ['m'] } },
    { why: 'a name with an illegal character', decl: { name: 'today!', sizes: ['m'] } },
    { why: 'a name over the limit', decl: { name: 'a'.repeat(33), sizes: ['m'] } },
    { why: 'a name that does not start right', decl: { name: '-today', sizes: ['m'] } },
    { why: 'a source Hearth does not know', decl: { name: 'today', source: 'iframe', sizes: ['m'] } },
    { why: 'a source that is not text', decl: { name: 'today', source: 3, sizes: ['m'] } },
    { why: 'a size that is no size', decl: { name: 'today', sizes: ['m', '2x'] } },
    { why: 'an empty size: an empty segment', decl: { name: 'today', sizes: ['m', ''] } },
    { why: 'a size that is not text', decl: { name: 'today', sizes: [1] } },
    { why: 'a size twice', decl: { name: 'today', sizes: ['m', 'm'] } },
    { why: 'no size on an embed', decl: { name: 'today', source: 'embed', sizes: null, embed: { url: 'http://192.168.1.10:8080/' } } },
    { why: 'no size on a template', decl: { name: 'today', source: 'template', sizes: [], template: { kind: 'metric' } } },
  ]
  for (const b of broken) {
    const { decl, notes } = kept(b.decl)
    assert.equal(decl, null, b.why)
    assert.equal(notes.length, 1, b.why)
    assert.match(notes[0].reason, /^dropped, /, b.why)
    assert.equal(notes[0].where, 'test[0]', b.why)
  }
})

test('normalizeHomeApp: a declaration that is dropped is said so in the console, once', () => {
  const real = console.warn
  const lines: string[] = []
  console.warn = (line: string) => {
    lines.push(line)
  }
  try {
    const out = normalizeHomeApp(v1App([SUMMARY, null, { name: 'Bad Name', sizes: ['m'] }, PREVIEW_PAGE]))
    assert.deepEqual(out.widgets, [SUMMARY, { ...PREVIEW_PAGE, sizes: [] }])
  } finally {
    console.warn = real
  }
  assert.equal(lines.length, 2)
  for (const line of lines) assert.match(line, /^hearth: widget declaration of photos \[\d\]: dropped, /)
})

test('normalizeHomeApp: round trip — what comes out is already as it comes out', () => {
  const inputs: unknown[] = [
    v1App([SUMMARY, OVERVIEW, REGION_M, PREVIEW_PAGE]),
    v1App([{ ...PREVIEW_PAGE, sizes: null }]),
    v1App([null, 'x', { name: 'a', sizes: ['m', '2x'] }, 42]),
    v1App('not a list'),
    v1App(null),
    { ...v1App([]), widgets: undefined },
    { id: 'x', name: 'X' },
    null,
    undefined,
    42,
    'app',
    [],
    [{ name: 'a', sizes: ['m'] }],
  ]
  for (const input of inputs) {
    const out = normalizeHomeApp(input)
    // Reading the output again gives the same object: nothing is left to change.
    assert.equal(normalizeHomeApp(out), out)
    // And so does reading it back from JSON.
    assert.deepEqual(normalizeHomeApp(JSON.parse(JSON.stringify(out))), out)
  }
})

test('normalizeHomeApp: what it gives, every path that looks for the page of a size can read', () => {
  // The board, on a size and on a phone, for anything the page may hold.
  const inputs = [
    v1App([{ ...PREVIEW_PAGE, sizes: null }, SUMMARY]),
    v1App([{ name: 'odd', source: 'weird', sizes: ['m'] }]),
    v1App([{ name: 'a', sizes: ['m', 'm'] }, { name: 'b', sizes: 'm,l', refresh: 'x' }]),
    v1App([{ ...SUMMARY, sizes: [null, undefined, ['m']] }]),
  ]
  for (const input of inputs) {
    const app = normalizeHomeApp(input)
    for (const size of ['s', 'm', 'l', 'xl', 'icon'] as const) {
      const hit = widgetFor(app, size as Size)
      if (hit !== null) assert.ok(app.widgets.includes(hit), `${size}: a declaration the page keeps`)
      assert.doesNotThrow(() => blockContent(app, size as Size, size === 'm'))
    }
    assert.doesNotThrow(() => largestWidget(app, false))
    assert.doesNotThrow(() => previewOf(app, true))
  }
})

// ---- any input at all: a seeded random walk over values of every shape ----

/** mulberry32: a small seeded generator, so a run can be repeated. */
function rng(seed: number): () => number {
  let a = seed >>> 0
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

const ATOMS: unknown[] = [
  null, undefined, true, false, 0, 1, -1, 600, NaN, Infinity, '', 'm', 'l', 's', 'xl', 'icon', '2x', 'page', 'embed', 'template', 'iframe', 'today',
  'Bad Name', 'a'.repeat(33), 'preview', ':', ',', 'hearth', 'app', 'builtin', 'metric', '[]', 'null', '\u0000', '长', 'm,l',
]
const KEYS = ['name', 'sizes', 'source', 'refresh', 'embed', 'template', 'page', 'hosting', 'kind', 'url', 'id', 'widgets', 'crops', 'version', '']

/** A value of any shape JSON can carry, and a few it cannot (undefined, NaN, a loop). */
function anyValue(r: () => number, depth: number, loop?: Record<string, unknown>): unknown {
  switch (Math.floor(r() * (depth > 0 ? 8 : 5))) {
    case 0:
      return ATOMS[Math.floor(r() * ATOMS.length)]
    case 1:
      return r() * 2000 - 1000
    case 2:
      return Array.from({ length: Math.floor(r() * 8) }, () => String.fromCharCode(32 + Math.floor(r() * 40))).join('')
    case 3:
      return Math.floor(r() * 1e6) - 5e5
    case 4:
      return null
    case 5:
      return Array.from({ length: Math.floor(r() * 6) }, () => anyValue(r, depth - 1, loop))
    case 6: {
      const o: Record<string, unknown> = {}
      for (let i = Math.floor(r() * 6); i > 0; i--) o[String(KEYS[Math.floor(r() * KEYS.length)]) + (r() < 0.2 ? i : '')] = anyValue(r, depth - 1, loop)
      return o
    }
    default: {
      const o: Record<string, unknown> = {}
      for (let i = Math.floor(r() * 6); i > 0; i--) o[String(KEYS[Math.floor(r() * KEYS.length)])] = anyValue(r, depth - 1, loop)
      if (loop && r() < 0.1) o.self = loop
      return o
    }
  }
}

test('normalizeHomeApp: never throws on anything, and what it gives is of one shape', () => {
  const real = console.warn
  let warned = 0
  console.warn = () => {
    warned++
  }
  try {
    for (const seed of [1, 2, 3, 5, 8, 13, 21, 34, 55, 89]) {
      const r = rng(seed)
      for (let i = 0; i < 600; i++) {
        // An app whose declarations are anything, or anything at all in place of the app.
        const roll = r()
        const input =
          roll < 0.5 ? v1App(anyValue(r, 3)) : roll < 0.7 ? { ...v1App([]), widgets: anyValue(r, 3), kind: anyValue(r, 1) } : anyValue(r, 3, {})
        const out = normalizeHomeApp(input)
        const at = `seed ${seed}, round ${i}, input ${JSON.stringify(input)?.slice(0, 120)}`
        assert.ok(Array.isArray(out.widgets), `${at}: widgets are a list`)
        const saidText = (v: unknown): boolean => typeof v === 'string' && v !== ''
        assert.ok(saidText(out.kind) && saidText(out.source), `${at}: kind and source are words`)
        for (const w of out.widgets) {
          assert.ok(typeof w === 'object' && w !== null, `${at}: a declaration is an object`)
          assert.match(w.name, NAME, `${at}: the name is a name`)
          assert.ok(Array.isArray(w.sizes), `${at}: sizes are a list`)
          for (const s of w.sizes) assert.ok(SIZES.includes(s), `${at}: ${String(s)} is a size`)
          assert.equal(new Set(w.sizes).size, w.sizes.length, `${at}: a size once`)
          assert.ok(w.source === undefined || SOURCES.includes(w.source), `${at}: the source is one Hearth knows`)
          assert.ok(typeof w.refresh === 'number' && Number.isFinite(w.refresh), `${at}: the refresh is a number`)
          if (w.sizes.length === 0) assert.ok(w.source === undefined || w.source === 'page', `${at}: only a page has no size`)
        }
        // Reading it again changes nothing, and the board can read it.
        assert.equal(normalizeHomeApp(out), out, `${at}: fixed`)
        for (const size of ['s', 'm', 'l', 'xl', 'icon'] as const) {
          widgetFor(out, size as Size)
          blockContent(out, size as Size, size === 'm')
        }
        largestWidget(out, false)
        previewOf(out, true)
      }
    }
    assert.ok(warned > 0, 'the walk met declarations that were dropped, and said so')
  } finally {
    console.warn = real
  }
})
