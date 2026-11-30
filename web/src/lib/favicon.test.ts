import { test } from 'node:test'
import assert from 'node:assert/strict'
import { applyHead, displayName, isSingleEmoji, libIconUrl, mockFaviconHref } from './favicon'

const FIRE =
  'data:image/svg+xml,%3Csvg%20xmlns%3D%22http%3A%2F%2Fwww.w3.org%2F2000%2Fsvg%22%20viewBox%3D%220%200%20100%20100%22%3E%3Ctext%20x%3D%2250%22%20y%3D%2254%22%20font-size%3D%2284%22%20text-anchor%3D%22middle%22%20dominant-baseline%3D%22middle%22%3E%F0%9F%94%A5%3C%2Ftext%3E%3C%2Fsvg%3E'

test('mockFaviconHref', () => {
  const table: { name: string; ref: string; want: string }[] = [
    { name: 'empty', ref: '', want: '/logo.svg' },
    { name: 'lib slug', ref: 'lib:immich', want: 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/svg/immich.svg' },
    { name: 'data URI as is', ref: 'data:image/png;base64,AAAA', want: 'data:image/png;base64,AAAA' },
    { name: 'https as is', ref: 'https://example.com/a.svg', want: 'https://example.com/a.svg' },
    { name: 'http as is', ref: 'http://192.168.1.10/i.png', want: 'http://192.168.1.10/i.png' },
    { name: 'emoji, encoded like encodeURIComponent', ref: '🔥', want: FIRE },
    { name: 'two emoji: not an emoji ref', ref: '🔥🔥', want: '/logo.svg' },
    { name: 'plain text', ref: 'ab', want: '/logo.svg' },
    { name: 'bare lib:', ref: 'lib:', want: '/logo.svg' },
  ]
  for (const t of table) assert.equal(mockFaviconHref(t.ref), t.want, t.name)
  assert.equal(libIconUrl('plex'), 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/svg/plex.svg')
})

test('isSingleEmoji', () => {
  const table: { s: string; want: boolean }[] = [
    { s: '🔥', want: true },
    { s: '📰', want: true },
    { s: '👨‍👩‍👧', want: true }, // ZWJ sequence is one grapheme
    { s: '🇨🇳', want: false }, // flags are regional indicators, not Extended_Pictographic
    { s: '', want: false },
    { s: 'a', want: false },
    { s: '🔥a', want: false },
    { s: '🔥🔥', want: false },
  ]
  for (const t of table) assert.equal(isSingleEmoji(t.s), t.want, JSON.stringify(t.s))
})

test('displayName (batch plan §3.1)', () => {
  const table: { name: string; settings: { display_name: string } | null; system: { display_name?: string; hostname?: string } | null; want: string }[] = [
    { name: 'settings first', settings: { display_name: '家里的服务器' }, system: { display_name: 'x', hostname: 'h' }, want: '家里的服务器' },
    { name: 'then system.display_name', settings: { display_name: '' }, system: { display_name: 'box', hostname: 'h' }, want: 'box' },
    { name: 'then hostname (M3 backend has no display_name)', settings: null, system: { hostname: 'home-server' }, want: 'home-server' },
    { name: 'blank counts as empty', settings: { display_name: '  ' }, system: { display_name: '', hostname: 'h' }, want: 'h' },
    { name: 'nothing', settings: null, system: null, want: 'Hearth' },
  ]
  for (const t of table) assert.equal(displayName(t.settings, t.system), t.want, t.name)
})

interface FakeEl {
  tag: string
  attrs: Record<string, string>
  getAttribute(k: string): string | null
  setAttribute(k: string, v: string): void
}

function fakeDoc(withIcon: boolean) {
  const el = (tag: string): FakeEl => ({
    tag,
    attrs: {},
    getAttribute(k) {
      return this.attrs[k] ?? null
    },
    setAttribute(k, v) {
      this.attrs[k] = v
    },
  })
  const head: FakeEl[] = []
  if (withIcon) {
    const l = el('link')
    l.setAttribute('rel', 'icon')
    l.setAttribute('href', '/logo.svg')
    head.push(l)
  }
  const doc = {
    title: 'Hearth',
    head: { appendChild: (n: FakeEl) => head.push(n) },
    querySelector: (sel: string) => (sel === 'link[rel="icon"]' ? (head.find((n) => n.attrs.rel === 'icon') ?? null) : null),
    createElement: (tag: string) => el(tag),
  }
  return { doc: doc as unknown as Document, head }
}

test('applyHead updates or creates link[rel=icon] and sets the title', () => {
  const a = fakeDoc(true)
  applyHead(a.doc, FIRE, '家里的服务器')
  assert.equal(a.head.length, 1)
  assert.equal(a.head[0].attrs.href, FIRE)
  assert.equal(a.doc.title, '家里的服务器')

  const b = fakeDoc(false)
  applyHead(b.doc, '/logo.svg', 'home-server')
  assert.equal(b.head.length, 1, 'created')
  assert.deepEqual(b.head[0].attrs, { rel: 'icon', href: '/logo.svg' })
  assert.equal(b.doc.title, 'home-server')
  applyHead(b.doc, '/logo.svg', 'home-server')
  assert.equal(b.head.length, 1, 'not created twice')
})
