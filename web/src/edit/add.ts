import type { Candidate, HomeApp } from '../lib/types'

// Pure helpers of the「添加应用」panel. The panel decides what a click does;
// these only sort, filter and describe the data, and remember what was
// adopted from the panel a moment ago.

const byName = (a: { name: string }, b: { name: string }): number => a.name.localeCompare(b.name, 'zh-Hans-CN')

/** One entry of「我的应用」. */
export interface MineEntry {
  app: HomeApp
  /** Adopted from the discovery sections a moment ago, in this visit: it goes first and is marked「新采纳」. */
  fresh: boolean
}

export interface AddSections {
  /** Builtin apps (「官方」); the section is not rendered when empty. */
  official: HomeApp[]
  /** 「我的应用」: what was adopted just now comes first, the rest by name. */
  mine: MineEntry[]
  /** Port candidates nobody has adopted yet (「发现 · 端口」). */
  ports: Candidate[]
  /** Docker candidates nobody has adopted yet (「发现 · Docker」). */
  docker: Candidate[]
}

/**
 * The panel's data: builtin apps apart, adopted candidates out of the two
 * discovery sections, each section sorted by name.
 *
 * `fresh` lists the apps adopted from the panel recently, newest first; they
 * are moved to the top of「我的应用」so the user finds what they just adopted.
 */
export function buildSections(apps: readonly HomeApp[], candidates: readonly Candidate[], fresh: readonly string[] = []): AddSections {
  const found = candidates.filter((c) => !c.app_id)
  const rank = new Map(fresh.map((id, i) => [id, i]))
  const mine: MineEntry[] = apps.filter((a) => a.kind !== 'builtin').map((app) => ({ app, fresh: rank.has(app.id) }))
  // Stable: the adopted ones keep their order among themselves, the rest stays sorted by name.
  mine.sort((a, b) => {
    const ra = rank.get(a.app.id)
    const rb = rank.get(b.app.id)
    if (ra === undefined) return rb === undefined ? byName(a.app, b.app) : 1
    if (rb === undefined) return -1
    return ra - rb
  })
  return {
    official: apps.filter((a) => a.kind === 'builtin').sort(byName),
    mine,
    ports: found.filter((c) => c.source === 'port').sort(byName),
    docker: found.filter((c) => c.source === 'docker').sort(byName),
  }
}

/** The tag on a candidate's cell and in its menu: where it was found. */
export function candidateTag(c: Pick<Candidate, 'source'>): '端口' | 'Docker' {
  return c.source === 'docker' ? 'Docker' : '端口'
}

/** The second line of a candidate's cell: "<process> :<port>", ":<port>" or the container name. */
export function candidateMeta(c: Candidate): string | null {
  if (c.source === 'docker') return c.container ?? null
  return c.process ? `${c.process} :${c.port}` : `:${c.port}`
}

/** How many of the scanned candidates nobody has adopted yet. */
export function newFoundCount(candidates: readonly Candidate[]): number {
  return candidates.filter((c) => !c.app_id).length
}

// ---- what was adopted just now ------------------------------------------------

/** How long an app adopted from the panel counts as「新采纳」. */
export const FRESH_MS = 30 * 60_000

/** Adopted from the panel during this visit, newest first. */
const adoptions: { id: string; at: number }[] = []

/** Remembers that `id` was adopted from the panel now. An app is in the list once: adopting it again moves it back to the top. */
export function markAdopted(id: string, now = Date.now()): void {
  for (let i = adoptions.length - 1; i >= 0; i--) {
    if (adoptions[i].id === id) adoptions.splice(i, 1)
  }
  adoptions.unshift({ id, at: now })
  if (adoptions.length > 50) adoptions.length = 50
}

/** The apps adopted from the panel recently enough to be「新采纳」, newest first. */
export function freshAdoptions(now = Date.now()): string[] {
  return adoptions.filter((a) => now - a.at < FRESH_MS).map((a) => a.id)
}

/** Forgets every adoption. For tests. */
export function forgetAdoptions(): void {
  adoptions.length = 0
}

/** The address a candidate is copied as: its local address, else the one discovery found. */
export function candidateAddress(c: Pick<Candidate, 'local_url' | 'url'>): string {
  return c.local_url || c.url || ''
}

// ---- collapsed state of sections ---------------------------------------------

export type LibrarySectionId = 'ports' | 'docker' | 'official' | 'mine' | 'spacer'

export const LIBRARY_COLLAPSED_KEY = 'hearth.library.collapsed'

const VALID_SECTIONS: ReadonlySet<string> = new Set<LibrarySectionId>(['ports', 'docker', 'official', 'mine', 'spacer'])

function defaultStorage(): Storage | undefined {
  try {
    return typeof globalThis !== 'undefined' && 'localStorage' in globalThis ? globalThis.localStorage : undefined
  } catch {
    return undefined
  }
}

/** Reads the collapsed section IDs from storage, ignoring malformed or unknown entries. */
export function readCollapsedSections(storage: Pick<Storage, 'getItem'> | undefined = defaultStorage()): Set<LibrarySectionId> {
  if (!storage) return new Set()
  try {
    const raw = storage.getItem(LIBRARY_COLLAPSED_KEY)
    if (!raw) return new Set()
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Set()
    const out = new Set<LibrarySectionId>()
    for (const item of parsed) {
      if (typeof item === 'string' && VALID_SECTIONS.has(item)) {
        out.add(item as LibrarySectionId)
      }
    }
    return out
  } catch {
    return new Set()
  }
}

/** Persists the collapsed section IDs into storage; storage errors are ignored. */
export function writeCollapsedSections(
  collapsed: ReadonlySet<LibrarySectionId>,
  storage: Pick<Storage, 'setItem'> | undefined = defaultStorage(),
): void {
  if (!storage) return
  try {
    storage.setItem(LIBRARY_COLLAPSED_KEY, JSON.stringify([...collapsed].sort()))
  } catch {
    // Ignore quota / private-mode storage errors.
  }
}

/** Returns a new Set with `id` toggled. */
export function toggleCollapsedSection(collapsed: ReadonlySet<LibrarySectionId>, id: LibrarySectionId): Set<LibrarySectionId> {
  const next = new Set(collapsed)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  return next
}
