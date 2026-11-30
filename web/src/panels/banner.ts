import type { Change } from '../lib/types'
import { agentOf } from './format'

// Rules of the change banner (visual direction §10.4), kept apart from the
// component so they can be tested. `changes` below is the store's list: newest
// first, with reverted_by filled in.

/** Changes by one agent closer together than this are one banner. */
export const MERGE_WINDOW_MS = 120_000
/** The banner goes away by itself after this long (paused while the pointer is on it). */
export const BANNER_MS = 15_000

export interface BannerGroup {
  agent: string
  /** Oldest first. */
  changes: Change[]
}

/**
 * Adds a change that just arrived to the banner's group. A change by someone
 * other than an agent, or one already in the group, leaves the group as it is
 * (the same object is returned). A change by the same agent less than
 * MERGE_WINDOW_MS after the group's latest joins it; anything else starts a new group.
 */
export function mergeIntoGroup(group: BannerGroup | null, change: Change, windowMs = MERGE_WINDOW_MS): BannerGroup | null {
  const agent = agentOf(change.actor)
  if (agent === null) return group
  if (group?.changes.some((c) => c.id === change.id)) return group
  if (group && group.agent === agent) {
    const last = group.changes[group.changes.length - 1]
    if (change.created_at - last.created_at <= windowMs) {
      return { agent, changes: [...group.changes, change] }
    }
  }
  return { agent, changes: [change] }
}

/** How many changes on the same target came after `c` (what a plain revert would trip over). */
export function laterChangesOnTarget(changes: readonly Change[], c: Change): number {
  const i = changes.findIndex((x) => x.id === c.id)
  if (i < 0) return changes.filter((x) => x.target === c.target && x.created_at > c.created_at).length
  return changes.slice(0, i).filter((x) => x.target === c.target).length
}

export interface RevertAllPlan {
  /** Changes to revert with cascade, in this order: the earliest live change of each target. */
  ids: string[]
  /** Changes by others (or reverts) that sit after those and would be undone with them. */
  foreign: number
}

/**
 * What "全部还原" has to do for a group. A cascade revert undoes one change
 * and everything after it on the same target, so the earliest change per
 * target is reverted with cascade (reverting only the first change of the
 * group would leave the other targets as they are). Changes already reverted
 * are skipped. `foreign` counts the changes on those targets that are not
 * part of the group: the user is asked before they are swept along.
 */
export function planRevertAll(group: readonly Change[], changes: readonly Change[]): RevertAllPlan {
  const live = (c: Change): boolean => !(changes.find((x) => x.id === c.id) ?? c).reverted_by
  const inGroup = new Set(group.map((c) => c.id))
  const seen = new Set<string>()
  const ids: string[] = []
  let foreign = 0
  for (const c of group) {
    if (seen.has(c.target) || !live(c)) continue
    seen.add(c.target)
    ids.push(c.id)
    const i = changes.findIndex((x) => x.id === c.id)
    if (i < 0) continue
    foreign += changes.slice(0, i).filter((x) => x.target === c.target && !inGroup.has(x.id)).length
  }
  return { ids, foreign }
}
