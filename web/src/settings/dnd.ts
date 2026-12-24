import { t } from '../i18n'
import type { DND, DndMulti, DndState, DndWindow } from '../lib/types'
import { validTime } from './forms'

// Do-not-disturb and its time windows. Pure: the notification page renders
// and validates with this, and the mock server enforces the same rules.
//
// Two shapes travel on GET /api/notify/dnd:
//
//   multi   { "enabled": true, "windows": [ { "start": "00:30", "end": "07:30" }, … ] }
//           What the server answers: one to twelve windows. A window may run
//           past midnight (its end is not after its start); two windows may
//           overlap — a notification is silenced by whichever covers the
//           moment — but two windows with both the same start and the same
//           end are refused (invalid_argument), and so is a list with none.
//
//   single  { "enabled": true, "start": "00:30", "end": "07:30" }
//           What a server of an earlier shape answered: one window.
//
// PUT takes whichever shape GET gave: `windows` for the server of today, the
// single one back for an older one (which also still reads it as one window).
// The page only offers to add a window once it has seen the multi shape, so
// nothing is sent that a single-window server would not understand.

/** How many windows a server that keeps several accepts at most. */
export const DND_MAX_WINDOWS = 12

export type DndKind = 'single' | 'multi'

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)

/** True for "HH:MM", 00:00 through 23:59. */
export function validWindow(v: unknown): v is DndWindow {
  return isRecord(v) && validTime(String(v.start)) && validTime(String(v.end))
}

/**
 * Which shape a do-not-disturb answer has:
 *  - "multi" when it carries a `windows` array;
 *  - "single" when it carries a `start` and an `end`;
 *  - null for anything else (not an object, or neither).
 */
export function dndShape(v: unknown): DndKind | null {
  if (!isRecord(v)) return null
  if (Array.isArray(v.windows)) return 'multi'
  if (typeof v.start === 'string' && typeof v.end === 'string') return 'single'
  return null
}

/** The windows of either shape: one for the single shape. */
export function toWindows(d: DndState): DndWindow[] {
  return 'windows' in d ? d.windows : [{ start: d.start, end: d.end }]
}

export function singleDnd(enabled: boolean, w: DndWindow): DND {
  return { enabled, start: w.start, end: w.end }
}

export function multiDnd(enabled: boolean, windows: readonly DndWindow[]): DndMulti {
  return { enabled, windows: windows.map((w) => ({ start: w.start, end: w.end })) }
}

/** True when the window runs past midnight: it ends at or before it starts. */
export function crossesMidnight(w: DndWindow): boolean {
  return w.end <= w.start
}

/** Minutes since midnight of "HH:MM". */
export function minutesOfDay(hhmm: string): number {
  const [h, m] = hhmm.split(':').map(Number)
  return (h ?? 0) * 60 + (m ?? 0)
}

/**
 * The window that covers `minute` (minutes since midnight), if any; the first
 * one that does. A window whose start equals its end never applies: the server
 * reads it the same way, so the page must not call it "on" while nothing is
 * being silenced.
 */
export function activeWindow(windows: readonly DndWindow[], minute: number): DndWindow | null {
  for (const w of windows) {
    if (!validWindow(w)) continue
    const a = minutesOfDay(w.start)
    const b = minutesOfDay(w.end)
    if (a === b) continue
    if (a < b ? minute >= a && minute < b : minute >= a || minute < b) return w
  }
  return null
}

/** True when two windows have both the same start and the same end. */
export function sameWindow(a: DndWindow, b: DndWindow): boolean {
  return a.start === b.start && a.end === b.end
}

/**
 * The first pair of windows that are exactly the same, as their indexes —
 * the one that repeats first and the one before it that it repeats. Null when
 * every window differs from the others in start or end; overlapping windows
 * are fine.
 */
export function findIdentical(windows: readonly DndWindow[]): [number, number] | null {
  for (let i = 0; i < windows.length; i++) {
    for (let j = 0; j < i; j++) {
      if (validWindow(windows[i]) && validWindow(windows[j]) && sameWindow(windows[i], windows[j])) return [j, i]
    }
  }
  return null
}

/**
 * Why a list of windows cannot be saved, in so many words; null when it can.
 *  - no window at all;
 *  - a window without both times;
 *  - two windows that are exactly the same.
 */
export function windowsProblem(windows: readonly DndWindow[]): string | null {
  if (windows.length === 0) return t('dnd.err.empty')
  const bad = windows.findIndex((w) => !validWindow(w))
  if (bad >= 0) return t('dnd.err.incomplete', { index: bad + 1 })
  if (findIdentical(windows)) return t('dnd.err.duplicate')
  return null
}
