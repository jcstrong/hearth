import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Theme, ThemeParams } from '../lib/types'
import { applyTheme, resolveMode, tokensFor, type ThemeRoot } from './theme'

function fakeRoot() {
  const props = new Map<string, string>()
  const root: ThemeRoot = {
    style: {
      setProperty: (n, v) => void props.set(n, v),
      removeProperty: (n) => {
        const old = props.get(n) ?? ''
        props.delete(n)
        return old
      },
      colorScheme: '',
    },
    dataset: {},
  }
  return { root, props }
}

const params: ThemeParams = {
  scheme: 'ink',
  neutral: 'auto',
  card: 'tonal',
  radius: 12,
  gap: 12,
  icons: 'color',
  mode: 'system',
  flow: 'horizontal',
}
const theme = (p: Partial<ThemeParams> = {}, extraDark: Record<string, string> = {}): Theme => ({
  version: 1,
  params: { ...params, ...p },
  tokens: {
    light: { canvas: 'L-canvas', t1: 'L-t1' },
    dark: { canvas: 'D-canvas', t1: 'D-t1', ...extraDark },
  },
  palettes: [],
})
/** A current server's theme: three sets. */
const withNight = (t: Theme): Theme => ({ ...t, tokens: { ...t.tokens, night: { canvas: 'N-canvas', t1: 'N-t1' } } })

test('resolveMode: a forced mode wins; system follows the OS between light and dark and never turns into night', () => {
  const table: [ThemeParams['mode'], boolean, 'light' | 'dark' | 'night'][] = [
    ['light', true, 'light'],
    ['light', false, 'light'],
    ['dark', true, 'dark'],
    ['dark', false, 'dark'],
    ['night', true, 'night'],
    ['night', false, 'night'],
    ['system', true, 'dark'],
    ['system', false, 'light'],
  ]
  for (const [mode, prefersDark, want] of table) assert.equal(resolveMode(mode, prefersDark), want, `${mode}/${prefersDark}`)
})

test('tokensFor: the set of the mode; dark stands in when a theme has no night set', () => {
  const old = theme()
  assert.deepEqual(tokensFor(old, 'light'), old.tokens.light)
  assert.deepEqual(tokensFor(old, 'dark'), old.tokens.dark)
  assert.deepEqual(tokensFor(old, 'night'), old.tokens.dark, 'an older server')
  const cur = withNight(old)
  assert.deepEqual(tokensFor(cur, 'night'), cur.tokens.night)
  assert.deepEqual(tokensFor(cur, 'light'), old.tokens.light)
})

test('applyTheme writes the tokens of the resolved mode and the data attributes', () => {
  const { root, props } = fakeRoot()
  applyTheme(root, theme({ mode: 'system', card: 'outline', icons: 'mono' }), true)
  assert.equal(props.get('--canvas'), 'D-canvas')
  assert.equal(props.get('--t1'), 'D-t1')
  assert.equal(root.style.colorScheme, 'dark')
  assert.equal(root.dataset.mode, 'dark')
  assert.equal(root.dataset.card, 'outline')
  assert.equal(root.dataset.icons, 'mono')
})

test('applyTheme: a forced mode ignores the system preference', () => {
  const { root, props } = fakeRoot()
  applyTheme(root, theme({ mode: 'light' }), true)
  assert.equal(props.get('--canvas'), 'L-canvas')
  assert.equal(root.dataset.mode, 'light')
})

test('applyTheme: night is drawn with its own set, as a dark colour scheme', () => {
  const { root, props } = fakeRoot()
  applyTheme(root, withNight(theme({ mode: 'night' })), false)
  assert.equal(props.get('--canvas'), 'N-canvas')
  assert.equal(props.get('--t1'), 'N-t1')
  assert.equal(root.style.colorScheme, 'dark')
  assert.equal(root.dataset.mode, 'night')
})

test('applyTheme: without a night set the page is drawn dark rather than unthemed', () => {
  const { root, props } = fakeRoot()
  const keys = applyTheme(root, theme({ mode: 'night' }), false)
  assert.equal(props.get('--canvas'), 'D-canvas')
  assert.equal(root.dataset.mode, 'night', 'the mode is still night, so the night rules apply')
  assert.equal(root.style.colorScheme, 'dark')
  assert.deepEqual(keys.sort(), ['canvas', 't1'])
})

test('applyTheme removes tokens that disappeared and returns the new key list', () => {
  const { root, props } = fakeRoot()
  const keys = applyTheme(root, theme({}, { extra: 'x' }), true)
  assert.deepEqual(keys.sort(), ['canvas', 'extra', 't1'])
  assert.equal(props.get('--extra'), 'x')
  const next = applyTheme(root, theme({ mode: 'light' }), true, keys)
  assert.deepEqual(next.sort(), ['canvas', 't1'])
  assert.equal(props.has('--extra'), false)
  assert.equal(props.get('--canvas'), 'L-canvas')
})
