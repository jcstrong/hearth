import { t } from '../i18n'
import type { CheckStatus, DiagnosticCheck, PaletteInfo } from '../lib/types'
import type { SettingsReturn } from '../state/store'

// Pure helpers of the settings window's shell and of the general and
// diagnostics pages. Nothing here touches the DOM or the store.

// ---- diagnostics ----

const WORDS: Record<CheckStatus, string> = {
  get ok() { return t('diag.status.ok') },
  get warn() { return t('diag.status.warn') },
  get bad() { return t('diag.status.bad') },
  get off() { return t('diag.status.off') },
}

/** The one word for a check's state; a state this build does not know is shown as it is. */
export function statusWord(status: CheckStatus): string {
  return WORDS[status] ?? status
}

/**
 * The fix a check offers: only a check that warns or fails carries one. A
 * check that is fine, or that does not apply here, has nothing to fix.
 */
export function fixOf(check: Pick<DiagnosticCheck, 'status' | 'fix_hint'>): string | null {
  if (check.status !== 'warn' && check.status !== 'bad') return null
  return check.fix_hint || null
}

const pad = (n: number): string => String(n).padStart(2, '0')

/** The time a check ran at: HH:MM:SS, local time. */
export function clockText(ms: number): string {
  const d = new Date(ms)
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`
}

// ---- general ----

/** The name of the scheme a theme uses; an id nobody knows is shown as it is. */
export function schemeName(palettes: readonly Pick<PaletteInfo, 'id' | 'name'>[], id: string): string {
  return palettes.find((x) => x.id === id)?.name ?? id
}

/** The sentence under the home screen's name: where it shows, and what stands in when it is empty. */
export function nameHint(hostname: string | null | undefined): string {
  return hostname ? t('general.nameHintWithHost', { hostname }) : t('general.nameHint')
}

// ---- where the focus goes when the window closes ----

/**
 * One place the focus can go back to: a block on the board (`tile`), the
 * first element a selector matches (`element`), or the element that had the
 * focus when the window opened (`opener`).
 */
export type ReturnStep = { place: 'tile'; key: string } | { place: 'element'; selector: string } | { place: 'opener' }

/**
 * Those places in the order they are tried. The caller that opened the
 * window names the first ones; the element that had the focus when the
 * window opened is the last resort, and is often gone by then (a menu entry).
 */
export function returnSteps(target: SettingsReturn | null | undefined): ReturnStep[] {
  const steps: ReturnStep[] = []
  if (target?.key) steps.push({ place: 'tile', key: target.key })
  if (target?.selector) steps.push({ place: 'element', selector: target.selector })
  steps.push({ place: 'opener' })
  return steps
}
