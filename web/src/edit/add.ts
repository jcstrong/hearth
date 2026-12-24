import { intlLocale, t } from '../i18n'
import { resolveOpenTarget } from '../lib/open'
import { appSource, type SourceInfo } from '../lib/source'
import type { Candidate, DeletedApp, HomeApp, LayoutItem } from '../lib/types'

// Pure helpers of the「添加应用」panel. The panel decides what a click does;
// these only sort, filter and describe the data, and remember what was
// adopted from the panel a moment ago.

const byName = (a: { name: string }, b: { name: string }): number => a.name.localeCompare(b.name, intlLocale())

/** One entry of「我的应用」. */
export interface MineEntry {
  app: HomeApp
  /** Where the app came from, as its cell and its menu show it: the same words a discovery entry carries. */
  source: SourceInfo
  /** Adopted from the discovery sections a moment ago, in this visit: it goes first. */
  fresh: boolean
}

/**
 * One entry of a discovery section (「发现 · 端口」/「发现 · Docker」). A
 * `candidate` was not adopted yet: a click adopts it. An `app` was adopted
 * from discovery and then taken off the board, so it is listed where it was
 * found until it goes back: a click places it, nothing is adopted again.
 */
export type FoundEntry = { id: string; name: string; tag: string; meta: string | null } & (
  | { kind: 'candidate'; candidate: Candidate }
  | { kind: 'app'; app: HomeApp }
)

/**
 * One entry of「发现 · 未采纳」: either a non-HTML live HTTP candidate not yet
 * adopted, or an app that was deleted.
 */
export type UnadoptedEntry = { id: string; name: string; tag: string; meta: string | null } & (
  | { kind: 'candidate'; candidate: Candidate }
  | { kind: 'deleted'; app: DeletedApp }
)

export interface AddSections {
  /** Builtin apps (「官方」); the section is not rendered when empty. */
  official: HomeApp[]
  /** 「我的应用」: every app that is neither official nor back under 发现; what was adopted just now comes first, the rest by name. */
  mine: MineEntry[]
  /** 「发现 · 端口」: the port candidates nobody has adopted yet, and the apps found on a port that are not on the board, by name. */
  ports: FoundEntry[]
  /** 「发现 · Docker」: the same for what Docker runs. */
  docker: FoundEntry[]
  /** 「发现 · 未采纳」: non-HTML live HTTP candidates and deleted apps, by name. */
  unadopted: UnadoptedEntry[]
}

/**
 * The panel's data: builtin apps apart, adopted candidates out of the two
 * discovery sections, each section sorted by name.
 *
 * `fresh` lists the apps adopted from the panel recently, newest first; they
 * are moved to the top of「我的应用」so the user finds what they just adopted.
 *
 * `onBoard` names the apps that have a block on the board being edited. An
 * app adopted from discovery that is not among them was taken off the board:
 * it leaves「我的应用」and is listed under 发现 again, in the section it came
 * from. Nothing is deleted, so what was set up for it (widgets, the icon, its
 * notifications) is all there when it goes back. Without the set every app
 * counts as on the board.
 *
 * `deleted` is merged into「发现 · 未采纳」alongside non-HTML candidates.
 */
export function buildSections(
  apps: readonly HomeApp[],
  candidates: readonly Candidate[],
  fresh: readonly string[] = [],
  onBoard?: ReadonlySet<string>,
  deleted: readonly DeletedApp[] = [],
): AddSections {
  const rank = new Map(fresh.map((id, i) => [id, i]))
  const mine: MineEntry[] = []
  const back: HomeApp[] = []
  for (const app of apps) {
    if (app.kind === 'builtin') continue
    if (app.source === 'discovered' && onBoard !== undefined && !onBoard.has(app.id)) back.push(app)
    else mine.push({ app, source: appSource(app), fresh: rank.has(app.id) })
  }
  // Stable: the adopted ones keep their order among themselves, the rest stays sorted by name.
  mine.sort((a, b) => {
    const ra = rank.get(a.app.id)
    const rb = rank.get(b.app.id)
    if (ra === undefined) return rb === undefined ? byName(a.app, b.app) : 1
    if (rb === undefined) return -1
    return ra - rb
  })
  const ports: FoundEntry[] = []
  const docker: FoundEntry[] = []
  const unadopted: UnadoptedEntry[] = []
  for (const c of candidates) {
    if (c.app_id) continue
    if (c.other) {
      unadopted.push({
        kind: 'candidate',
        id: c.id,
        name: c.name,
        candidate: c,
        tag: candidateTag(c),
        meta: candidateMeta(c),
      })
      continue
    }
    const entry: FoundEntry = {
      kind: 'candidate',
      id: c.id,
      name: c.name,
      candidate: c,
      tag: candidateTag(c),
      meta: candidateMeta(c),
    }
    if (c.source === 'docker') docker.push(entry)
    else ports.push(entry)
  }
  for (const app of back) {
    const s = appSource(app)
    const fromDocker = s.tag === 'Docker'
    const entry: FoundEntry = {
      kind: 'app',
      id: app.id,
      name: app.name,
      app,
      tag: fromDocker ? 'Docker' : t('source.port'),
      meta: s.meta,
    }
    if (fromDocker) docker.push(entry)
    else ports.push(entry)
  }
  for (const app of deleted) {
    const s = appSource(app)
    unadopted.push({
      kind: 'deleted',
      id: app.id,
      name: app.name,
      app,
      tag: s.tag,
      meta: s.meta || null,
    })
  }
  ports.sort(byName)
  docker.sort(byName)
  unadopted.sort(byName)
  return {
    official: apps.filter((a) => a.kind === 'builtin').sort(byName),
    mine,
    ports,
    docker,
    unadopted,
  }
}

/** The apps that have a block among `items`: what buildSections takes to know what is on the board. */
export function appsOnBoard(items: readonly LayoutItem[]): Set<string> {
  return new Set(items.flatMap((it) => (it.kind === 'app' && it.app_id !== undefined ? [it.app_id] : [])))
}

/** The tag on a candidate's cell and in its menu: where it was found. */
export function candidateTag(c: Pick<Candidate, 'source'>): string {
  return c.source === 'docker' ? 'Docker' : t('source.port')
}

/** The second line of a candidate's cell: "<process> :<port>", ":<port>" or the container name. */
export function candidateMeta(c: Candidate): string | null {
  if (c.source === 'docker') return c.container ?? null
  return c.process ? `${c.process} :${c.port}` : `:${c.port}`
}

/** How many of the scanned candidates nobody has adopted yet (excluding「发现 · 未采纳」). */
export function newFoundCount(candidates: readonly Candidate[]): number {
  return candidates.filter((c) => !c.app_id && !c.other).length
}

// ---- what was adopted just now ------------------------------------------------

/** How long an app adopted from the panel stays on top of「我的应用」, so the user finds what they just adopted. */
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

/** The apps adopted from the panel recently enough to lead「我的应用」, newest first. */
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

/**
 * The address an app (live or deleted) in「添加应用」is copied as: the URL
 * opening it would reach, falling back to its stored url / local_url / remote_url
 * when a deleted app has no access port.
 */
export function libraryAppAddress(
  app: Pick<HomeApp, 'id' | 'kind' | 'source' | 'url' | 'remote_url' | 'local_url' | 'lan_port'>,
  pageHostname: string,
  secure = false,
  pageOrigin?: string,
): string {
  const t = resolveOpenTarget(app, pageHostname, secure, pageOrigin)
  if ('url' in t) return t.url
  return app.url || app.local_url || app.remote_url || ''
}

// ---- collapsed state of sections ---------------------------------------------

export type LibrarySectionId = 'ports' | 'docker' | 'official' | 'mine' | 'spacer' | 'unadopted'

export const LIBRARY_COLLAPSED_KEY = 'hearth.library.collapsed'

const DEFAULT_COLLAPSED: readonly LibrarySectionId[] = ['unadopted']

const VALID_SECTIONS: ReadonlySet<string> = new Set<LibrarySectionId>(['ports', 'docker', 'official', 'mine', 'spacer', 'unadopted'])

function defaultStorage(): Storage | undefined {
  try {
    return typeof globalThis !== 'undefined' && 'localStorage' in globalThis ? globalThis.localStorage : undefined
  } catch {
    return undefined
  }
}

/** Reads the collapsed section IDs from storage, defaulting to `['unadopted']` when unset or malformed. */
export function readCollapsedSections(storage: Pick<Storage, 'getItem'> | undefined = defaultStorage()): Set<LibrarySectionId> {
  if (!storage) return new Set(DEFAULT_COLLAPSED)
  try {
    const raw = storage.getItem(LIBRARY_COLLAPSED_KEY)
    if (!raw) return new Set(DEFAULT_COLLAPSED)
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Set(DEFAULT_COLLAPSED)
    const out = new Set<LibrarySectionId>()
    for (const item of parsed) {
      if (typeof item !== 'string') continue
      const mapped = item === 'other' ? 'unadopted' : item
      if (VALID_SECTIONS.has(mapped)) {
        out.add(mapped as LibrarySectionId)
      }
    }
    return out
  } catch {
    return new Set(DEFAULT_COLLAPSED)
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
