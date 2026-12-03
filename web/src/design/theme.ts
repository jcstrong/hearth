import type { Mode, Theme, TokenSet } from '../lib/types'

// Writes the theme the server computed onto <html>. The browser does no colour
// maths: Theme.tokens already holds ready hex / rgba values for every mode.
// The server also inlines the current tokens into index.html, so the first
// paint is right; this module keeps them current afterwards.

/**
 * The look that is on screen. "system" follows the OS between light and dark
 * only; night is never reached that way, it has to be chosen.
 */
export function resolveMode(mode: Theme['params']['mode'], prefersDark: boolean): Mode {
  if (mode === 'light' || mode === 'dark' || mode === 'night') return mode
  return prefersDark ? 'dark' : 'light'
}

/** The tokens of a mode. A theme without a night set (an older server) is drawn with the dark one. */
export function tokensFor(theme: Pick<Theme, 'tokens'>, mode: Mode): TokenSet {
  return theme.tokens[mode] ?? theme.tokens.dark ?? {}
}

/** The slice of HTMLElement that applyTheme touches (so tests can pass a plain object). */
export interface ThemeRoot {
  style: {
    setProperty(name: string, value: string): void
    removeProperty(name: string): string
    colorScheme: string
  }
  dataset: Record<string, string | undefined>
}

/**
 * Sets every token of the resolved mode as a `--name` custom property and the
 * data-mode / data-card / data-icons attributes the stylesheets key on.
 * `previous` is the key list returned by the last call; keys no longer present
 * are removed. Returns the key list to pass next time.
 */
export function applyTheme(root: ThemeRoot, theme: Theme, prefersDark: boolean, previous: readonly string[] = []): string[] {
  const mode = resolveMode(theme.params.mode, prefersDark)
  const tokens = tokensFor(theme, mode)
  const keys = Object.keys(tokens)
  for (const k of previous) if (!(k in tokens)) root.style.removeProperty('--' + k)
  for (const k of keys) root.style.setProperty('--' + k, tokens[k])
  // Night is a dark look as far as scrollbars and form controls go.
  root.style.colorScheme = mode === 'light' ? 'light' : 'dark'
  root.dataset.mode = mode
  root.dataset.card = theme.params.card
  root.dataset.icons = theme.params.icons
  return keys
}

export interface ThemeSource {
  getTheme(): Theme | null
  subscribe(listener: () => void): () => void
}

const DARK_QUERY = '(prefers-color-scheme: dark)'

/**
 * Applies the theme now and whenever the source changes it, and re-applies when
 * the system colour scheme flips (it only matters for mode = system). The
 * browser's own chrome (the address bar, the strip around a home-screen app)
 * takes the colour of the canvas. Returns the function that stops it.
 */
export function installTheme(root: HTMLElement, source: ThemeSource): () => void {
  const mq = window.matchMedia(DARK_QUERY)
  let keys: string[] = []
  let applied: Theme | null = null

  // Before the theme arrives the stylesheet in index.html carries the tokens;
  // only data-mode is guessed from the system so dark logos get their plate.
  root.dataset.mode = mq.matches ? 'dark' : 'light'

  const sync = () => {
    const theme = source.getTheme()
    if (!theme) return
    applied = theme
    keys = applyTheme(root, theme, mq.matches, keys)
    try {
      if (typeof localStorage !== 'undefined') {
        localStorage.setItem('hearth.page.mode', theme.params.mode)
        localStorage.setItem('hearth.theme.cache.v1', JSON.stringify(theme))
      }
    } catch {
      // ignore storage errors
    }
    const meta = root.ownerDocument.querySelector<HTMLMetaElement>('meta[name="theme-color"]')
    const canvas = tokensFor(theme, resolveMode(theme.params.mode, mq.matches)).canvas
    if (meta && canvas && meta.content !== canvas) meta.content = canvas
  }
  const onScheme = () => {
    if (applied && applied.params.mode === 'system') sync()
  }
  const unsubscribe = source.subscribe(() => {
    if (source.getTheme() !== applied) sync()
  })
  mq.addEventListener('change', onScheme)
  sync()
  return () => {
    unsubscribe()
    mq.removeEventListener('change', onScheme)
  }
}
