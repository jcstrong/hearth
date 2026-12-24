import { t } from '../i18n'
import type { BarkDevice, DndState, DndWindow, HomeApp, RecentNotifications } from '../lib/types'
import { formatTime } from '../panels/format'
import { failureSource } from '../notify/outlet'
import { muteChoice, muteText, type MuteChoice } from './appform'
import { activeWindow, dndShape, multiDnd, sameWindow, singleDnd, toWindows, validWindow, windowsProblem } from './dnd'

// The pure part of the notification page (设置 › 通知): what the reminder at
// its top says, how a do-not-disturb edit keeps the shape the server gave,
// the badge of a muted app, and the words of the 接入方式 card. Nothing here
// touches the DOM or the store, so every piece is tested on its own.

/** The reminder at the top of the page; it only stands there while something is wrong. */
export interface NotifyBanner {
  /** The colour of its status dot: a delivery that failed is bad, having no way to push at all is a warning. */
  tone: 'bad' | 'warn'
  title: string
  /** The error, as the server worded it, behind the way and the device that failed when the server names them. */
  detail?: string
}

/**
 * What the top of the notification page has to remind of, or null when all
 * is well. A delivery that failed comes first: it is what the user opened the
 * page to find out about. `outlet` is the state of the ways out, as the
 * recent notifications carry it.
 */
export function notifyBanner(outlet: RecentNotifications['outlet'] | null | undefined): NotifyBanner | null {
  if (!outlet) return null
  const failure = outlet.last_failure
  if (failure) return { tone: 'bad', title: t('notifySettings.bannerFailed'), detail: failureDetail(failure) }
  if (!outlet.configured) {
    return { tone: 'warn', title: t('notifySettings.bannerUnconfTitle'), detail: t('notifySettings.bannerUnconfDesc') }
  }
  return null
}

/** The sentence under the reminder: which way and device failed, then the server's words for it. */
export function failureDetail(failure: { error: string; outlet?: string; device?: string }): string | undefined {
  const source = failureSource(failure)
  const error = failure.error?.trim()
  if (source && error) return `${source}：${error}`
  return source || error || undefined
}

/**
 * What an app's row says about its notifications, in the sample's words:
 * "近 7 天 7 条 · 08:00", "近 7 天没有通知"; unread ones come first when
 * there are any. Nothing for an app of a server that does not count, with
 * nothing unread.
 */
export type NotifyAppSummary = Pick<HomeApp, 'unread' | 'notify_7d' | 'notify_last_at' | 'notify_note'>

/** True when the app has an explicit notify_note or any notification activity/history. */
export function hasNotifyActivity(app: NotifyAppSummary): boolean {
  if (app.notify_note?.trim()) return true
  if (app.unread !== undefined && app.unread > 0) return true
  if (app.notify_7d !== undefined && app.notify_7d > 0) return true
  return Boolean(app.notify_last_at)
}

/** Splits apps into those actively using notifications and the rest. */
export function partitionNotifyApps<T extends NotifyAppSummary>(apps: readonly T[]): { active: T[]; others: T[] } {
  const active: T[] = []
  const others: T[] = []
  for (const app of apps) {
    if (hasNotifyActivity(app)) active.push(app)
    else others.push(app)
  }
  return { active, others }
}

/**
 * What an app's row says about its notifications, in the sample's words:
 * "近 7 天 7 条 · 08:00", "近 7 天没有通知"; notify_note and unread ones come first.
 */
export function appNotifyMeta(app: NotifyAppSummary, now: number): string | undefined {
  const parts: string[] = []
  const note = app.notify_note?.trim()
  if (note) parts.push(note)
  if (app.unread !== undefined && app.unread > 0) parts.push(t('notifySettings.unread', { count: app.unread }))
  if (app.notify_7d !== undefined) {
    if (app.notify_7d > 0) parts.push(t('notifySettings.7dCount', { count: app.notify_7d }) + (app.notify_last_at ? ` · ${formatTime(app.notify_last_at, now)}` : ''))
    else if (!note) parts.push(t('notifySettings.7dNone'))
  }
  return parts.length > 0 ? parts.join(' · ') : undefined
}

/**
 * A Bark device's subtitle: its server and key hint, followed by 7-day send
 * count and last delivery time when the server provides them.
 */
export function barkDeviceDesc(d: Pick<BarkDevice, 'server' | 'key_hint' | 'sent_7d' | 'last_at'>, now: number): string {
  const parts = [`${d.server} · ${d.key_hint}…`]
  if (d.sent_7d !== undefined) {
    parts.push(d.sent_7d > 0 ? t('notifySettings.7dCount', { count: d.sent_7d }) : t('notifySettings.7dUnsent'))
  }
  if (d.last_at) {
    parts.push(t('notifySettings.lastSent', { time: formatTime(d.last_at, now) }))
  }
  return parts.join(' · ')
}

/** Number of notifications silenced by DND and awaiting flush, or 0 when absent. */
export function dndSilencedCount(dnd: DndState | null | undefined): number {
  if (!dnd || !('silenced_count' in dnd) || typeof dnd.silenced_count !== 'number') return 0
  return Math.max(0, dnd.silenced_count)
}

/** Minutes since midnight of a moment, in the clock of this device. */
export function minuteOf(date: Date): number {
  return date.getHours() * 60 + date.getMinutes()
}

/** The window that silences notifications at `minute`; null while do-not-disturb is off, or outside every window. */
export function windowAt(dnd: DndState | null | undefined, minute: number): DndWindow | null {
  if (!dnd || !dnd.enabled) return null
  return activeWindow(toWindows(dnd), minute)
}

/**
 * Do-not-disturb switched as `enabled`, keeping `windows`, in the shape it
 * came in: a server that answered with one window gets one back (the first),
 * one that answered with several gets the list. So nothing is sent that the
 * server would not understand.
 */
export function withWindows(dnd: DndState, enabled: boolean, windows: readonly DndWindow[]): DndState {
  if (dndShape(dnd) === 'multi') return multiDnd(enabled, windows)
  return singleDnd(enabled, windows[0] ?? { start: '', end: '' })
}

/** True when both say the same thing: switched alike, and the same windows in the same order. */
export function sameDnd(a: DndState, b: DndState): boolean {
  if (a.enabled !== b.enabled) return false
  const wa = toWindows(a)
  const wb = toWindows(b)
  return wa.length === wb.length && wa.every((w, i) => sameWindow(w, wb[i]))
}

/**
 * What becomes of the do-not-disturb on screen (`draft`) once a change is
 * complete. `sent` is what the server was last asked for, confirmed or still
 * on its way; `left` is the window whose time field was just left.
 *  - "asked": the server is already being asked for exactly this, so nothing is sent;
 *  - "unfinished": the window left still lacks a time. It is being filled in,
 *    and is saved once it is complete, so nothing is said;
 *  - "save": send it;
 *  - otherwise why it cannot be saved, in the words shown under the windows.
 */
export type DndStep = 'asked' | 'unfinished' | 'save' | { problem: string }

export function dndStep(draft: DndState, sent: DndState, left?: number): DndStep {
  if (sameDnd(draft, sent)) return 'asked'
  if (left !== undefined && !validWindow(toWindows(draft)[left])) return 'unfinished'
  const wrong = windowsProblem(toWindows(draft))
  return wrong ? { problem: wrong } : 'save'
}

/**
 * The badge under a muted app's name; null while the app is not muted. A mute
 * with more than eight hours left (set from the CLI) has no segment of its
 * own, so it says until when instead.
 */
export function mutePill(mutedUntil: number | undefined, now: number): string | null {
  switch (muteChoice(mutedUntil, now)) {
    case 'off':
      return null
    case '1h':
      return t('appform.muteStatus.1h')
    case '8h':
      return t('appform.muteStatus.8h')
    case 'forever':
      return t('appform.muteStatus.forever')
    default:
      return muteText(mutedUntil, now)
  }
}

/** How many of these apps are muted at the moment. */
export function mutedCount(apps: readonly Pick<HomeApp, 'muted_until'>[], now: number): number {
  return apps.filter((a) => muteChoice(a.muted_until, now) !== 'off').length
}

/** The four parts of the 静音 control, in order; which one is chosen follows muteChoice. */
export const MUTE_OPTIONS: readonly { choice: Exclude<MuteChoice, 'custom'>; label: string }[] = [
  { choice: 'off', get label() { return t('notifySettings.muteOff') } },
  { choice: '1h', get label() { return t('notifySettings.mute1h') } },
  { choice: '8h', get label() { return t('notifySettings.mute8h') } },
  { choice: 'forever', get label() { return t('notifySettings.muteForever') } },
]

/** The 接入方式 card, for the address Hearth is open at. */
export interface HowTo {
  /** The curl to copy. The key only ever appears as an environment variable, never in the text. */
  command: string
  /** The sentence for Bark scripts already in use, in the parts around the server they are pointed to. */
  barkNote: { before: string; server: string; after: string }
}

/**
 * The words of the 接入方式 card. `origin` is where the page is open
 * (window.location.origin), so the command names an address this browser is
 * known to reach.
 */
export function howToNotify(origin: string): HowTo {
  const base = origin.trim().replace(/\/+$/, '')
  return {
    command: [
      `curl -X POST ${base}/api/notify \\`,
      '  -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" \\',
      '  -H "Content-Type: application/json" \\',
      `  -d '${t('notifySettings.samplePayload')}'`,
    ].join('\n'),
    barkNote: { before: t('notifySettings.barkNoteBefore'), server: `${base}/bark`, after: t('notifySettings.barkNoteAfter') },
  }
}
