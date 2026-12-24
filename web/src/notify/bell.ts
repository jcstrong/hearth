// Bell panel logic (M3.1 batch plan §3.2, §5 A2): the pure line builders the
// panel renders, plus the open / close actions. Opening reads everything
// (batch plan E9): the list is fetched, then the whole list is marked seen.
import { t } from '../i18n'
import { api } from '../lib/api'
import type { NotificationItem, RecentNotifications } from '../lib/types'
import { formatTime } from '../panels/format'
import { getState, refreshRecent, setState, setUI } from '../state/store'
import { failureSource } from './outlet'

/** The outlet warning line, in order (batch plan §3.2); null when all is well. */
export function bellWarning(recent: RecentNotifications | null): string | null {
  if (!recent) return null
  if (!recent.outlet.configured) return t('notify.outletUnconfigured')
  if (recent.outlet.last_failure) {
    return t('notify.outletLastFailure', {
      where: failureWhere(recent.outlet.last_failure),
      error: recent.outlet.last_failure.error,
    })
  }
  return null
}

/** "（Bark · iphone）" for a failure the server names the way and the device of; nothing when it names neither. */
function failureWhere(failure: NonNullable<RecentNotifications['outlet']['last_failure']>): string {
  const source = failureSource(failure)
  return source ? `（${source}）` : ''
}

/**
 * The meta line of one row: "<app 或 Hearth> · <时间>" plus the markers of
 * §3.2, joined by 「 · 」 in that order. `failed` tells the component to wrap
 * the 「投递失败」 part in `.bad` (the only coloured marker).
 */
export function metaParts(item: NotificationItem, now: number): { text: string; failed: boolean } {
  const parts = [item.app_name || 'Hearth', formatTime(item.created_at, now)]
  const failed = item.delivery === 'failed'
  if (failed) parts.push(t('notify.delivery.failed'))
  // A Web Push waiting for another attempt is on its way, not lost.
  if (item.delivery === 'pending') parts.push(t('notify.delivery.pending'))
  if (item.muted) parts.push(t('notify.delivery.muted'))
  if (item.dnd_applied) parts.push(t('notify.delivery.dnd'))
  if (item.delivery === 'none' && !item.muted) parts.push(t('notify.delivery.none'))
  return { text: parts.join(' · '), failed }
}

/** The largest notification id, 0 for an empty list. */
export function maxId(items: readonly NotificationItem[]): number {
  return items.reduce((m, n) => Math.max(m, n.id), 0)
}

/** True when the row is newer than the seen_id captured when the bell opened. */
export function isNew(id: number, seen: number): boolean {
  return id > seen
}

let seenAt = 0

/** The seen_id of the moment the bell was opened; new markers hold until it closes. */
export function seenAtOpen(): number {
  return seenAt
}

/**
 * Opens the bell panel: shows it, refetches the list, remembers the old
 * seen_id for the 「new」 markers, then — opening reads everything — marks the
 * list seen and updates `unread` and `recent.seen_id` from the reply.
 */
export async function openBell(focusId?: number): Promise<void> {
  setUI({ bell: true, bellHighlightId: focusId && focusId > 0 ? focusId : null, menu: null })
  await refreshRecent()
  seenAt = getState().recent?.seen_id ?? 0
  const items = getState().recent?.items ?? []
  if (items.length === 0) return
  try {
    const r = await api.markSeen(maxId(items))
    setState((s) => ({ unread: r.unread, recent: s.recent ? { ...s.recent, seen_id: r.seen_id } : s.recent }))
  } catch (e) {
    console.warn('hearth: mark notifications seen failed:', e instanceof Error ? e.message : e)
  }
}

export function closeBell(): void {
  setUI({ bell: false, bellHighlightId: null })
}
