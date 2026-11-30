import { rebaseEdit } from '../edit/session'
import { api } from '../lib/api'
import type { Change, SnapshotRestore, WriteResult } from '../lib/types'
import {
  getState,
  loadLayout,
  refreshApps,
  refreshChanges,
  refreshSettings,
  refreshSnapshots,
  refreshSystem,
  refreshTheme,
  showToast,
  toHerr,
} from '../state/store'

/**
 * Reverts a change and refreshes everything it may have touched right away
 * (the SSE events for it arrive about a second later). Throws ApiError, so
 * callers can look at `code` (revert_conflict, already_reverted).
 */
export async function revertAndRefresh(id: string, cascade: boolean): Promise<WriteResult<Change>> {
  const res = await api.revertChange(id, cascade)
  const layout = getState().layout
  await Promise.all([
    refreshChanges(),
    refreshTheme(),
    refreshApps(),
    layout ? loadLayout(layout.id) : Promise.resolve(),
  ])
  return res
}

/**
 * Restores a snapshot and refreshes everything it may have touched right
 * away: the look of the boards, the theme, the apps, the name and favicon,
 * the change log and the snapshots themselves. Throws ApiError
 * (snapshot_not_found).
 */
export async function restoreSnapshotAndRefresh(id: string): Promise<WriteResult<SnapshotRestore>> {
  const res = await api.restoreSnapshot(id)
  const layout = getState().layout
  if (layout) {
    await loadLayout(layout.id)
    const { layout: fresh, layoutError } = getState()
    if (fresh && fresh.id === layout.id && layoutError === null) rebaseEdit(fresh)
  }
  await Promise.all([
    refreshChanges(),
    refreshTheme(),
    refreshApps(),
    refreshSettings(),
    refreshSystem(),
    refreshSnapshots(),
  ])
  return res
}

/** An error as one line for a toast: the message, then the hint in brackets. */
export function errorLine(e: unknown): string {
  const h = toHerr(e)
  return h.fix_hint ? `${h.message}（${h.fix_hint}）` : h.message
}

export function toastError(e: unknown): void {
  showToast(errorLine(e), { copyable: true })
}
