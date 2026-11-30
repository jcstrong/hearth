import type { WidgetDecl } from '../lib/types'

/**
 * Milliseconds between reloads of a region page: refresh is 0
 * (never) or a number of seconds; anything else counts as "no timed refresh".
 */
export function refreshDelayMs(decl: Pick<WidgetDecl, 'refresh'>): number | null {
  return decl.refresh > 0 ? decl.refresh * 1000 : null
}
