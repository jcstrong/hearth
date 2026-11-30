import type { Grid, LayoutDraft, LayoutItem, Size } from '../lib/types'
import { forDevice } from './sizes'
import { pack } from './pack'

// Twin of internal/uikit/order.go. Every function returns a new array and
// never mutates its input.

export const appKey = (appId: string): string => 'app:' + appId

/** A fresh "spacer:<8 hex chars>" key. */
export function newSpacerKey(): string {
  const b = new Uint8Array(4)
  crypto.getRandomValues(b)
  return 'spacer:' + Array.from(b, (v) => v.toString(16).padStart(2, '0')).join('')
}

const indexOf = (items: readonly LayoutItem[], key: string): number => items.findIndex((it) => it.key === key)
const without = (items: readonly LayoutItem[], key: string): LayoutItem[] => items.filter((it) => it.key !== key)

/** A copy of items with it inserted at index; an index outside [0, length] appends. */
function insertAt(items: readonly LayoutItem[], it: LayoutItem, index: number): LayoutItem[] {
  if (index < 0 || index > items.length) index = items.length
  return [...items.slice(0, index), it, ...items.slice(index)]
}

/**
 * Where a block being dragged (key `moving`, which may be absent from items)
 * should be inserted when dropped at screen cell (x, y). The index is into the
 * list with the moving block removed, which is exactly what move expects. If
 * the drop cell is covered by a block the result is that block's index (insert
 * in front of it); otherwise it is one past the last block that starts before
 * the cell in (band, row, column) order. The sub-cell refinement used while
 * dragging (the back half of a block inserts after it) is not part of this.
 */
export function insertIndexAt(
  items: readonly LayoutItem[],
  grid: Grid,
  phone: boolean,
  moving: string,
  x: number,
  y: number,
): number {
  const placements = pack(without(items, moving), grid, phone)
  if (x < 0) x = 0
  if (y < 0) y = 0
  for (let i = 0; i < placements.length; i++) {
    const p = placements[i]
    if (x >= p.x && x < p.x + p.w && y >= p.y && y < p.y + p.h) return i
  }
  const cols = grid.cols < 1 ? 1 : grid.cols
  const band = Math.floor(x / cols)
  const bx = x % cols
  let best = -1
  for (let i = 0; i < placements.length; i++) {
    const p = placements[i]
    if (startsBefore(Math.floor(p.x / cols), p.y, p.x % cols, band, y, bx)) best = i
  }
  return best + 1
}

/** Compares (band, y, x) tuples lexicographically. */
function startsBefore(b1: number, y1: number, x1: number, b2: number, y2: number, x2: number): boolean {
  if (b1 !== b2) return b1 < b2
  if (y1 !== y2) return y1 < y2
  return x1 < x2
}

/**
 * Moves the block `key` so that it ends up at index `to` of the list that
 * remains after removing it (clamped). An unknown key returns an unchanged copy.
 */
export function move(items: readonly LayoutItem[], key: string, to: number): LayoutItem[] {
  const i = indexOf(items, key)
  if (i < 0) return [...items]
  const moved = items[i]
  const rest = without(items, key)
  if (to < 0) to = 0
  if (to > rest.length) to = rest.length
  return insertAt(rest, moved, to)
}

/** Sets the block `key` to size. An unknown key returns an unchanged copy. */
export function resize(items: readonly LayoutItem[], key: string, size: Size): LayoutItem[] {
  return items.map((it) => (it.key === key ? { ...it, size } : it))
}

/** Items without the block `key`. */
export function remove(items: readonly LayoutItem[], key: string): LayoutItem[] {
  return without(items, key)
}

/** Puts a hidden app back as an icon at index (out of range appends); no-op if it is already there. */
export function restore(items: readonly LayoutItem[], appId: string, index: number): LayoutItem[] {
  const key = appKey(appId)
  if (indexOf(items, key) >= 0) return [...items]
  return insertAt(items, { key, kind: 'app', app_id: appId, size: 'icon' }, index)
}

/** Inserts a spacer (icon or s only). A duplicate key or another size returns an unchanged copy. */
export function addSpacer(items: readonly LayoutItem[], key: string, size: Size, index: number): LayoutItem[] {
  if ((size !== 'icon' && size !== 's') || indexOf(items, key) >= 0) return [...items]
  return insertAt(items, { key, kind: 'spacer', size }, index)
}

/**
 * Places `items[moveIdx]` at `(targetX, targetY)` and materializes explicit
 * `(x, y)` coordinates for every item. In horizontal mode (`band_rows > 0`),
 * colliding neighbors slide rightward along their existing rows; in vertical
 * mode (`band_rows === 0`), colliding neighbors shift downward.
 */
export function placeFree(
  items: readonly LayoutItem[],
  grid: Grid,
  moveIdx: number,
  targetX: number,
  targetY: number,
  phone: boolean,
): LayoutItem[] {
  const out = items.map((it) => ({ ...it }))
  if (moveIdx < 0 || moveIdx >= out.length) return out

  const cur = pack(out, grid, phone)
  const rects = cur.map((p) => ({ x: p.x, y: p.y, w: p.w, h: p.h }))
  const cols = grid.cols < 1 ? 1 : grid.cols
  const mv = rects[moveIdx]
  let mx = Math.max(0, targetX)
  let my = Math.max(0, targetY)
  if (grid.band_rows > 0) {
    const maxY = Math.max(0, grid.band_rows - mv.h)
    if (my > maxY) my = maxY
  } else {
    const maxX = Math.max(0, cols - mv.w)
    if (mx > maxX) mx = maxX
  }
  mv.x = mx
  mv.y = my

  const overlaps = (a: (typeof rects)[number], b: (typeof rects)[number]) =>
    a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y

  const others = out.map((_, i) => i).filter((i) => i !== moveIdx)
  if (grid.band_rows > 0) {
    others.sort((a, b) => rects[a].x - rects[b].x || rects[a].y - rects[b].y || a - b)
  } else {
    others.sort((a, b) => rects[a].y - rects[b].y || rects[a].x - rects[b].x || a - b)
  }

  const settled: number[] = [moveIdx]
  for (const idx of others) {
    const r = rects[idx]
    for (;;) {
      let shifted = false
      for (const si of settled) {
        const s = rects[si]
        if (overlaps(r, s)) {
          if (grid.band_rows > 0) {
            const nx = s.x + s.w
            if (nx > r.x) {
              r.x = nx
              shifted = true
            }
          } else {
            const ny = s.y + s.h
            if (ny > r.y) {
              r.y = ny
              shifted = true
            }
          }
        }
      }
      if (!shifted) break
    }
    settled.push(idx)
  }

  return out.map((it, i) => ({ ...it, x: rects[i].x, y: rects[i].y }))
}

export type ArrangeMode = 'widgets_first' | 'by_name'

const stripXY = (it: LayoutItem): LayoutItem => {
  const { x: _x, y: _y, ...rest } = it
  return rest
}

/**
 * Reorders a layout. `names` maps app id to display name and is only read for
 * by_name; an app missing from it sorts by its id. Clearing saved (x, y)
 * lets pack reflow everything densely according to the new order.
 */
export function arrange(
  items: readonly LayoutItem[],
  mode: ArrangeMode,
  names: Readonly<Record<string, string>> = {},
): LayoutItem[] {
  const clean = items.map(stripXY)
  if (mode === 'widgets_first') {
    return [...clean.filter((it) => it.size !== 'icon'), ...clean.filter((it) => it.size === 'icon')]
  }
  const widgets: LayoutItem[] = []
  const icons: LayoutItem[] = []
  const spacers: LayoutItem[] = []
  for (const it of clean) {
    if (it.kind === 'spacer') spacers.push(it)
    else if (it.size !== 'icon') widgets.push(it)
    else icons.push(it)
  }
  const sortKey = (it: LayoutItem): number[] => codePointsLower(names[it.app_id ?? ''] ?? it.app_id ?? '')
  const keyed = icons.map((it) => ({ it, k: sortKey(it) }))
  keyed.sort((a, b) => compareRunes(a.k, b.k)) // Array.prototype.sort is stable
  return [...widgets, ...keyed.map((e) => e.it), ...spacers]
}

function codePointsLower(s: string): number[] {
  return Array.from(s, (c) => {
    const cp = c.codePointAt(0) as number
    return cp >= 65 && cp <= 90 ? cp + 32 : cp
  })
}

function compareRunes(a: number[], b: number[]): number {
  for (let i = 0; i < a.length && i < b.length; i++) {
    if (a[i] !== b[i]) return a[i] - b[i]
  }
  return a.length - b.length
}

/** A copy fit for the target device: on a phone xl becomes l and pinned desktop coordinates are dropped so pack reflows into 4 columns. */
export function copyForDevice(items: readonly LayoutItem[], phone: boolean): LayoutItem[] {
  return items.map((it) => (phone ? { ...stripXY(it), size: forDevice(it.size, true) } : { ...it, size: forDevice(it.size, false) }))
}

// ---- draft helpers ----

const KEY_ALPHABET = 'abcdefghijklmnopqrstuvwxyz0123456789'

function randomSuffix(): string {
  const b = new Uint8Array(8)
  crypto.getRandomValues(b)
  return Array.from(b, (v) => KEY_ALPHABET[v % KEY_ALPHABET.length]).join('')
}

/**
 * The key for a new block of app `appId`: "app:<id>" while no
 * block uses it, otherwise "app:<id>#" plus 8 random [a-z0-9], drawn again on
 * a clash.
 */
export function instanceKey(appId: string, items: readonly LayoutItem[]): string {
  const taken = new Set(items.map((it) => it.key))
  const plain = appKey(appId)
  if (!taken.has(plain)) return plain
  for (;;) {
    const k = `${plain}#${randomSuffix()}`
    if (!taken.has(k)) return k
  }
}

/** Adds one more block of an app at index (out of range appends) and takes the app out of hidden. */
export function addInstanceToDraft(
  d: LayoutDraft,
  appId: string,
  index: number,
  size: Size = 'icon',
): { draft: LayoutDraft; key: string } {
  const key = instanceKey(appId, d.items)
  const items = insertAt(d.items, { key, kind: 'app', app_id: appId, size }, index)
  return { draft: { items, hidden: d.hidden.filter((id) => id !== appId) }, key }
}

/**
 * Removes a block from a draft. A spacer is just deleted; an app becomes
 * hidden only when its last block goes. An unknown key returns d.
 */
export function removeFromDraft(d: LayoutDraft, key: string): LayoutDraft {
  const it = d.items.find((x) => x.key === key)
  if (!it) return d
  const items = without(d.items, key)
  const appId = it.kind === 'app' ? it.app_id : undefined
  if (appId && !items.some((x) => x.app_id === appId) && !d.hidden.includes(appId)) {
    return { items, hidden: [...d.hidden, appId] }
  }
  return { items, hidden: d.hidden }
}

/**
 * Turns a spacer into a block of app `appId` in place, keeping the spacer's
 * size, and takes the app out of hidden. Null when the spacer is not in the draft.
 */
export function replaceSpacerWithApp(
  d: LayoutDraft,
  spacerKey: string,
  appId: string,
): { draft: LayoutDraft; key: string } | null {
  const i = d.items.findIndex((x) => x.key === spacerKey && x.kind === 'spacer')
  if (i < 0) return null
  const key = instanceKey(appId, d.items)
  const items = d.items.map((it, j): LayoutItem => (j === i ? { key, kind: 'app', app_id: appId, size: it.size } : it))
  return { draft: { items, hidden: d.hidden.filter((id) => id !== appId) }, key }
}

/** Puts a hidden app back into a draft as an icon (index out of range appends). */
export function restoreToDraft(d: LayoutDraft, appId: string, index: number): LayoutDraft {
  return { items: restore(d.items, appId, index), hidden: d.hidden.filter((id) => id !== appId) }
}
