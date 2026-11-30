import type { Change, HomeApp } from '../lib/types'

// What a block of the board does when its card cannot be drawn
// (home/TileBoundary.tsx). Pure; the boundary does the rest.

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null

/** The icon of an app that has none its placeholder can draw: its first letter, in no colour of its own. */
const plainGlyph = (char: string): HomeApp['icon'] => ({ type: 'glyph', glyph: { char, light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } })

/** Whether an icon has the shape the icon component reads. Missing, null, a string, or a type nothing knows is not. */
function drawableIcon(icon: unknown): boolean {
  if (!isRecord(icon)) return false
  switch (icon.type) {
    case 'image':
      return typeof icon.src === 'string'
    case 'emoji':
      return typeof icon.emoji === 'string'
    case 'builtin':
      return typeof icon.builtin === 'string'
    case 'glyph':
      return isRecord(icon.glyph) && typeof icon.glyph.char === 'string' && isRecord(icon.glyph.light) && isRecord(icon.glyph.dark)
    default:
      return false
  }
}

/**
 * The app as its placeholder can draw it, whatever is wrong with the real
 * one: a name that is text, and an icon of a shape the icon component
 * reads. The placeholder of a block that could not be drawn must not throw
 * on the same data itself — an error boundary does not catch what its own
 * fallback throws.
 */
export function drawableApp(app: unknown, fallbackName: string): HomeApp {
  const p = isRecord(app) ? app : {}
  const name = typeof p.name === 'string' && p.name.trim() !== '' ? p.name : fallbackName
  const icon = drawableIcon(p.icon) ? (p.icon as HomeApp['icon']) : plainGlyph([...name][0] ?? '?')
  return { ...(p as Partial<HomeApp>), id: typeof p.id === 'string' ? p.id : '', name, icon } as HomeApp
}

/**
 * What has to change for a block that could not be drawn to be tried again:
 * everything its card reads of the app. Deliberately not the health, the
 * unread count or the times of notifications, which change on their own all
 * day: the block would be tried again on each of them and log its error
 * every time. Never throws.
 */
export function tileResetKey(app: unknown): string {
  const p = isRecord(app) ? app : {}
  try {
    return JSON.stringify([p.id, p.name, p.kind, p.icon, p.widgets, p.url, p.local_url, p.remote_url, p.lan_port, p.preview_url])
  } catch {
    return String(p.id)
  }
}

/** The change a block's「回滚此变更」takes back: the newest one of the log that is still in force for the app. */
export function changeToRollBack(changes: readonly Change[], appId: string): Change | undefined {
  return changes.find((c) => c.target === `app:${appId}` && c.reverted_by === undefined)
}
