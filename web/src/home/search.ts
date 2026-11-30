import type { HomeApp, LayoutItem } from '../lib/types'

// Which apps the search over the board offers. Pure: Search.tsx renders what
// this returns.

/** Lower-cased and trimmed, so "Jelly" finds "Jellyfin" and a stray space finds the same. */
export function normalizeQuery(s: string): string {
  return s.trim().toLowerCase()
}

/**
 * The apps on the board, in the order they are laid out, an app with several
 * blocks listed once (at its first block). `query` filters them by name: a
 * case-insensitive part of it, so an empty query lists every app.
 */
export function searchHomeApps(apps: readonly HomeApp[], items: readonly LayoutItem[], query: string): HomeApp[] {
  const needle = normalizeQuery(query)
  const byId = new Map(apps.map((a) => [a.id, a]))
  const seen = new Set<string>()
  const out: HomeApp[] = []
  for (const it of items) {
    if (it.kind !== 'app' || !it.app_id || seen.has(it.app_id)) continue
    const app = byId.get(it.app_id)
    if (!app) continue // a block of an app that is not loaded: nothing to open
    seen.add(it.app_id)
    if (!needle || app.name.toLowerCase().includes(needle)) out.push(app)
  }
  return out
}
