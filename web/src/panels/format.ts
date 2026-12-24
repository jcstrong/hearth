import { t } from '../i18n'
import type { Change } from '../lib/types'

// Pure text helpers for the appearance panel, the change log and the change
// banner. Nothing here touches the DOM or the store.

/** "agent:claude-code" -> "claude-code"; null when the actor is not an agent. */
export function agentOf(actor: string): string | null {
  return actor.startsWith('agent:') && actor.length > 6 ? actor.slice(6) : null
}

/** How an actor is shown in the change log. */
export function actorLabel(actor: string): string {
  if (actor === 'user') return t('format.actorMe')
  if (actor === 'cli') return t('format.actorCli')
  return agentOf(actor) ?? actor
}

/** What a change touched, as a noun phrase: "{agent} 修改了{这里}：…". */
export function kindLabel(kind: Change['kind']): string {
  switch (kind) {
    case 'layout':
      return t('format.kind.layout')
    case 'theme':
      return t('format.kind.theme')
    case 'palette':
      return t('format.kind.palette')
    case 'appearance':
      return t('format.kind.appearance')
    case 'app':
      return t('format.kind.app')
    case 'settings':
      return t('format.kind.settings')
    default:
      return t('format.kind.default')
  }
}

const pad = (n: number): string => String(n).padStart(2, '0')

const startOfDay = (d: Date): number => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()

/**
 * A timestamp for the change log, in local time: "刚刚" within a minute,
 * "14:32" today, "昨天 14:32", "11-10 14:32" this year, "2025-11-10 14:32"
 * before that.
 */
export function formatTime(ms: number, now: number): string {
  const diff = now - ms
  if (diff < 60_000 && diff > -60_000) return t('crop.ago.justNow')
  const d = new Date(ms)
  const clock = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  const days = Math.round((startOfDay(new Date(now)) - startOfDay(d)) / 86_400_000)
  if (days === 0) return clock
  if (days === 1) return t('format.yesterday', { time: clock })
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
  if (d.getFullYear() === new Date(now).getFullYear()) return `${md} ${clock}`
  return `${d.getFullYear()}-${md} ${clock}`
}

/** An integer typed into a number field: digits only, within [min, max]; otherwise null. */
export function parseIntInRange(text: string, min: number, max: number): number | null {
  const t = text.trim()
  if (!/^\d+$/.test(t)) return null
  const n = Number(t)
  return n >= min && n <= max ? n : null
}

/** "https://immich.tailnet-name.ts.net/" -> "immich.tailnet-name.ts.net" */
export function shortUrl(url: string): string {
  return url.replace(/^https?:\/\//, '').replace(/\/$/, '')
}
