import type { WidgetDecl } from '../lib/types'

/**
 * Milliseconds between reloads of a region page: refresh is 0
 * (never) or a number of seconds; anything else counts as "no timed refresh".
 */
export function refreshDelayMs(decl: Pick<WidgetDecl, 'refresh'>): number | null {
  return decl.refresh > 0 ? decl.refresh * 1000 : null
}

/**
 * Milliseconds until the next timed reload, measured from when the frame last
 * finished loading (`lastLoadedAt`). Returns null when timed refresh is off,
 * `delayMs` before the first load finishes, and 0 once the interval has
 * elapsed while off-screen or in a background tab. Clamped at `delayMs` so a
 * backwards clock jump never stalls a reload past one full period.
 */
export function nextRefreshDelayMs(
  delayMs: number | null,
  lastLoadedAt: number | undefined,
  now: number,
): number | null {
  if (delayMs === null || delayMs <= 0) return null
  if (lastLoadedAt === undefined) return delayMs
  return Math.min(delayMs, Math.max(0, lastLoadedAt + delayMs - now))
}
