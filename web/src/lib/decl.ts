import type { HomeApp, WidgetDecl, WidgetSize, WidgetSource } from './types'

// Widget declarations as the page keeps them. Whatever the wire brings —
// a server that keeps an empty list as null, a row nobody wrote through
// Hearth, a shape nobody planned for — ends the same way here, and nothing
// here throws. On 2026-11-28 one declaration whose sizes were null was read
// as a list; the board threw, and every app disappeared.

const NAME = /^[a-z0-9][a-z0-9-]{0,31}$/
const SIZES: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']
const SOURCES: readonly WidgetSource[] = ['embed', 'template', 'page']

/** Where a declaration that is not kept, or kept only in part, came from, and what was wrong with it. */
export interface DeclNote {
  where: string
  reason: string
}

/** What is said by default of such a declaration: a warning in the console, as the store's own warnings are. */
const noteToConsole = (note: DeclNote): void => console.warn(`hearth: widget declaration ${note.where}: ${note.reason}`)

/** Up to this many characters of a value in a note. */
const shown = (v: unknown): string => JSON.stringify(v)?.slice(0, 48) ?? String(v)

const isSize = (s: unknown): s is WidgetSize => SIZES.includes(s as WidgetSize)
/** Whether a declaration says where it comes from. One from before declarations had a source does not. */
const hasSource = (d: Record<string, unknown>): boolean => d.source !== undefined && d.source !== null && d.source !== ''

/**
 * A declaration as the page keeps it, or null when it is none. Kept is a
 * declaration with a name a page can be asked for, a source Hearth knows,
 * sizes that are sizes (each once, or none for a page) and a refresh that is
 * a number or none; a declaration without sizes is kept only as a page,
 * which is the one that may be for the preview alone. These are the rules
 * the server reads a stored declaration by (its cleanWidget, and the JSON
 * decoding before it), so that the two drop the same declarations. Whatever
 * is dropped is noted. A declaration that needs nothing is the same object
 * as it came in: the board finds the page of a size by identity.
 */
export function normalizeWidget(decl: unknown, where: string, note: (n: DeclNote) => void = noteToConsole): WidgetDecl | null {
  if (typeof decl !== 'object' || decl === null || Array.isArray(decl)) {
    note({ where, reason: 'dropped, it is not a declaration' })
    return null
  }
  const d = decl as Record<string, unknown>
  const name = typeof d.name === 'string' ? d.name : ''
  if (!NAME.test(name)) {
    note({ where, reason: `dropped, its name ${shown(name)} is not a name a widget can have` })
    return null
  }
  if (hasSource(d) && !SOURCES.includes(d.source as WidgetSource)) {
    note({ where, reason: `dropped, its source ${shown(d.source)} is not one Hearth knows` })
    return null
  }
  // Sizes: a list is kept only when every entry is one of the four sizes,
  // each once. Missing or null is no sizes — which a page may have. Anything
  // else is not a declaration the server could have decoded.
  let sizes: WidgetSize[]
  let sizesAsCame: boolean
  if (Array.isArray(d.sizes)) {
    if (!d.sizes.every(isSize) || new Set(d.sizes).size !== d.sizes.length) {
      note({ where, reason: `dropped, its sizes ${shown(d.sizes)} are not sizes, each once` })
      return null
    }
    sizes = d.sizes as WidgetSize[]
    sizesAsCame = true
  } else if (d.sizes === undefined || d.sizes === null) {
    sizes = []
    sizesAsCame = false
  } else {
    note({ where, reason: `dropped, its sizes ${shown(d.sizes)} are not a list` })
    return null
  }
  if (sizes.length === 0 && hasSource(d) && d.source !== 'page') {
    note({ where, reason: 'dropped, it has no size, and only a page may be for the preview alone' })
    return null
  }
  // The refresh: a number as it is, missing or null none, anything else not a declaration.
  if (d.refresh !== undefined && d.refresh !== null && !(typeof d.refresh === 'number' && Number.isFinite(d.refresh))) {
    note({ where, reason: `dropped, its refresh ${shown(d.refresh)} is not a number` })
    return null
  }
  const refresh = typeof d.refresh === 'number' ? d.refresh : 0
  if (sizesAsCame && refresh === d.refresh) return decl as WidgetDecl
  return { ...(decl as WidgetDecl), sizes, ...(refresh === d.refresh ? null : { refresh }) }
}

/**
 * An app as the page keeps it, whatever it came as. It fills in the V1
 * fields an M3 backend does not send yet (batch plan E2): kind defaults to
 * service, source to cli, widgets to []. Every declaration goes through
 * normalizeWidget. Never throws: anything that is not an object is an app
 * with nothing. An app that needs nothing is the same object as it came in.
 */
export function normalizeHomeApp(a: unknown): HomeApp {
  const raw: Record<string, unknown> = typeof a === 'object' && a !== null ? (a as Record<string, unknown>) : {}
  const p = raw as Partial<HomeApp>
  const stored: unknown[] | null = Array.isArray(raw.widgets) ? raw.widgets : null
  const widgets: WidgetDecl[] = []
  if (stored !== null) {
    stored.forEach((decl, i) => {
      const kept = normalizeWidget(decl, `of ${String(raw.id ?? 'an app')} [${i}]`)
      if (kept !== null) widgets.push(kept)
    })
  }
  const said = (v: unknown): v is string => typeof v === 'string' && v !== ''
  const whole = said(raw.kind) && said(raw.source) && stored !== null && widgets.length === stored.length && widgets.every((w, i) => w === stored[i])
  if (whole) return a as HomeApp
  // Kind and source are words; anything else is as good as none.
  return {
    ...(p as HomeApp),
    kind: (said(raw.kind) ? raw.kind : 'service') as HomeApp['kind'],
    source: (said(raw.source) ? raw.source : 'cli') as HomeApp['source'],
    widgets,
  }
}
