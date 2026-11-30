import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Change, HomeApp } from '../lib/types'
import { changeToRollBack, drawableApp, tileResetKey } from './tileFallback'

// What a block of the board does when its card cannot be drawn.

const glyph = { type: 'glyph', glyph: { char: '进', light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } } as const

const app = (more: Partial<HomeApp> = {}): HomeApp =>
  ({
    id: 'jjz',
    name: '进京证管家',
    icon: glyph,
    kind: 'link',
    source: 'manual',
    widgets: [],
    ...more,
  }) as HomeApp

test('drawableApp: an app that is fine is kept as it is', () => {
  const good = app({ widgets: [{ name: 'today', sizes: ['m'], refresh: 0 }] })
  const out = drawableApp(good, 'fallback')
  assert.equal(out.name, '进京证管家')
  assert.equal(out.icon, glyph, 'the same icon: nothing is rebuilt that does not need it')
  assert.deepEqual(out.widgets, good.widgets)
  assert.equal(out.id, 'jjz')
})

test('drawableApp: whatever is wrong with the name or the icon, the placeholder gets a name that is text and an icon of a shape it can draw', () => {
  const table: { name: string; app: unknown; wantName: string; wantChar: string }[] = [
    { name: 'no icon', app: { id: 'x', name: '相册' }, wantName: '相册', wantChar: '相' },
    { name: 'a null icon', app: { id: 'x', name: '相册', icon: null }, wantName: '相册', wantChar: '相' },
    { name: 'an icon that is a string', app: { id: 'x', name: '相册', icon: 'photo.png' }, wantName: '相册', wantChar: '相' },
    { name: 'an icon of a type nothing knows', app: { id: 'x', name: '相册', icon: { type: 'vector' } }, wantName: '相册', wantChar: '相' },
    { name: 'a glyph without its colours', app: { id: 'x', name: '相册', icon: { type: 'glyph', glyph: { char: '相' } } }, wantName: '相册', wantChar: '相' },
    { name: 'an image icon without an address', app: { id: 'x', name: '相册', icon: { type: 'image' } }, wantName: '相册', wantChar: '相' },
    // A name that is no name is replaced; an icon that is whole stays as it is.
    { name: 'an empty name', app: { id: 'x', name: '   ', icon: glyph }, wantName: 'fallback', wantChar: '进' },
    { name: 'a name that is not text', app: { id: 'x', name: 42, icon: glyph }, wantName: 'fallback', wantChar: '进' },
    { name: 'no app at all', app: null, wantName: 'fallback', wantChar: 'f' },
    { name: 'not an object', app: 'jjz', wantName: 'fallback', wantChar: 'f' },
  ]
  for (const t of table) {
    const out = drawableApp(t.app, 'fallback')
    assert.equal(out.name, t.wantName, t.name)
    // What the icon component reads of a glyph.
    assert.equal(out.icon.type, 'glyph', t.name)
    assert.equal(out.icon.glyph.char, t.wantChar, t.name)
    assert.deepEqual([out.icon.glyph.light.bg, out.icon.glyph.light.fg, out.icon.glyph.dark.bg, out.icon.glyph.dark.fg], ['', '', '', ''], t.name)
    // Nothing else is thrown away.
    assert.equal(out.id, typeof t.app === 'object' && t.app !== null ? 'x' : '', t.name)
  }
  assert.equal(drawableApp({ id: 'x', name: '   ', icon: glyph }, 'fallback').icon, glyph, 'an icon that is whole is the same object')
  // An emoji or an image icon that is whole stays.
  assert.deepEqual(drawableApp({ id: 'x', name: 'a', icon: { type: 'emoji', emoji: '📷', glyph: glyph.glyph } }, 'f').icon, { type: 'emoji', emoji: '📷', glyph: glyph.glyph })
})

test('tileResetKey: what the card reads of the app; not what changes on its own all day', () => {
  const base = app({ widgets: [{ name: 'today', sizes: ['m'], refresh: 0 }] })
  const same = tileResetKey(app({ widgets: [{ name: 'today', sizes: ['m'], refresh: 0 }] }))
  assert.equal(tileResetKey(base), same, 'the same content is the same key, whatever the objects')
  const key = tileResetKey(base)
  // The same app with one thing changed.
  const plus = (changed: Partial<HomeApp>): HomeApp => ({ ...base, ...changed })
  for (const [what, changed] of [
    ['a declaration', plus({ widgets: [{ name: 'today', sizes: [], refresh: 0 }] })],
    ['the icon', plus({ icon: { ...glyph, glyph: { ...glyph.glyph, char: '证' } } })],
    ['the name', plus({ name: '管家' })],
    ['the preview address', plus({ preview_url: '/w/jjz/preview' })],
    ['the kind', plus({ kind: 'service' })],
  ] as const) {
    assert.notEqual(tileResetKey(changed), key, what)
  }
  for (const [what, changed] of [
    ['health', plus({ health: 'down' })],
    ['the unread count', plus({ unread: 3 })],
    ['notification times', plus({ notify_7d: 5, notify_last_at: 1 })],
    ['a mute', plus({ muted_until: 1 })],
  ] as const) {
    assert.equal(tileResetKey(changed), key, what)
  }
  // Never throws: no app, a loop.
  assert.equal(typeof tileResetKey(undefined), 'string')
  const loop = { id: 'x' } as Record<string, unknown>
  loop.self = loop
  assert.equal(typeof tileResetKey(loop), 'string')
})

test('changeToRollBack: the newest change of the app that is still in force', () => {
  const change = (id: string, target: string, extra: Partial<Change> = {}): Change => ({ id, actor: 'user', kind: 'app', target, summary: id, created_at: 0, ...extra })
  const log = [
    change('chg_5', 'app:other'),
    change('chg_4', 'app:jjz', { reverted_by: 'chg_9' }),
    change('chg_3', 'theme'),
    change('chg_2', 'app:jjz'),
    change('chg_1', 'app:jjz'),
  ]
  assert.equal(changeToRollBack(log, 'jjz')?.id, 'chg_2', 'the newest that was not reverted; a change of another app or of the theme is not it')
  assert.equal(changeToRollBack(log, 'photos'), undefined, 'nothing to take back')
  assert.equal(changeToRollBack([], 'jjz'), undefined)
})
