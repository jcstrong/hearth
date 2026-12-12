import type { Grid, LayoutDraft, LayoutItem, Size } from '../lib/types'
import { dims, forDevice } from './sizes'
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

type Rect = { x: number; y: number; w: number; h: number }

const rectsOverlap = (a: Rect, b: Rect): boolean =>
  a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y

const yOverlaps = (a: Rect, b: Rect): boolean => a.y < b.y + b.h && a.y + a.h > b.y

/** True when at least one item carries explicit (x, y) coordinates. */
export function hasPinnedCoords(items: readonly LayoutItem[]): boolean {
  return items.some((it) => it.x !== undefined && it.y !== undefined)
}

/**
 * Slides every rectangle in `indices` as far left as possible while preserving
 * its row `y` and the left-to-right order of vertically overlapping rectangles.
 */
function compactRectsLeft(rects: Rect[], indices: readonly number[]): void {
  const order = [...indices].sort((a, b) => rects[a].x - rects[b].x || rects[a].y - rects[b].y || a - b)
  const placed: Rect[] = []
  for (const idx of order) {
    const r = rects[idx]
    let minX = 0
    for (const p of placed) {
      if (yOverlaps(p, r) && p.x + p.w > minX) minX = p.x + p.w
    }
    r.x = minX
    placed.push(r)
  }
}

/**
 * Pushes any rectangle in `others` (processed left-to-right) rightward along
 * its existing row whenever it collides with `anchors` or an already-settled
 * rectangle.
 */
function pushRightHorizontal(rects: Rect[], anchors: readonly number[], others: readonly number[]): void {
  const ordered = [...others].sort((a, b) => rects[a].x - rects[b].x || rects[a].y - rects[b].y || a - b)
  const settled: number[] = [...anchors]
  for (const idx of ordered) {
    const r = rects[idx]
    for (;;) {
      let shifted = false
      for (const si of settled) {
        const s = rects[si]
        if (rectsOverlap(r, s)) {
          const nx = s.x + s.w
          if (nx > r.x) {
            r.x = nx
            shifted = true
          }
        }
      }
      if (!shifted) break
    }
    settled.push(idx)
  }
}

/**
 * Converts a legacy vertical layout that still carries pinned (x, y) into a
 * pure reading-order flow sorted by current on-screen (y, x). Already unpinned
 * layouts are returned as a shallow copy in their existing order.
 */
export function normalizeVerticalFlow(items: readonly LayoutItem[], grid: Grid, phone: boolean): LayoutItem[] {
  if (!hasPinnedCoords(items)) return items.map((it) => ({ ...it }))
  const cur = pack(items, grid, phone)
  const order = items.map((_, i) => i).sort((a, b) => cur[a].y - cur[b].y || cur[a].x - cur[b].x || a - b)
  return order.map((i) => stripXY(items[i]))
}

/**
 * Materializes left-compacted (x, y) coordinates for every item while keeping
 * each item on its current row `y` (preserving intentional blank rows).
 */
export function compactLeft(items: readonly LayoutItem[], grid: Grid, phone: boolean): LayoutItem[] {
  if (items.length === 0) return []
  const cur = pack(items, grid, phone)
  const rects: Rect[] = cur.map((p) => ({ x: p.x, y: p.y, w: p.w, h: p.h }))
  compactRectsLeft(
    rects,
    rects.map((_, i) => i),
  )
  return items.map((it, i) => ({ ...it, x: rects[i].x, y: rects[i].y }))
}

/**
 * Horizontal-flow drag placement with row-preserving left compaction:
 * 1. Lifts `items[moveIdx]` and compacts all other items left along their rows,
 *    closing the vacated hole at once.
 * 2. Places the moving item at row `targetY` (clamped to `band_rows`), using
 *    symmetric horizontal midpoint checks (`2 * targetX >= 2 * r.x + r.w`)
 *    against vertically intersecting neighbors so half-overlaps snap cleanly
 *    left or right without leaving gaps.
 * 3. Pushes colliding right-hand neighbors rightward along their rows and runs
 *    a final left-compaction pass across all items.
 */
export function placeCompactHorizontal(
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
  const rects: Rect[] = cur.map((p) => ({ x: p.x, y: p.y, w: p.w, h: p.h }))
  const others = out.map((_, i) => i).filter((i) => i !== moveIdx)

  compactRectsLeft(rects, others)

  const mv = rects[moveIdx]
  const mx = Math.max(0, targetX)
  const maxY = grid.band_rows > 0 ? Math.max(0, grid.band_rows - mv.h) : Infinity
  const my = Math.min(Math.max(0, targetY), maxY)
  mv.y = my

  let leftLimit = 0
  for (const idx of others) {
    const r = rects[idx]
    if (yOverlaps(r, mv) && 2 * mx >= 2 * r.x + r.w) {
      if (r.x + r.w > leftLimit) leftLimit = r.x + r.w
    }
  }
  mv.x = leftLimit

  pushRightHorizontal(rects, [moveIdx], others)
  compactRectsLeft(
    rects,
    rects.map((_, i) => i),
  )

  return out.map((it, i) => ({ ...it, x: rects[i].x, y: rects[i].y }))
}

/**
 * Inserts `newItem` immediately to the right of `items[anchorIdx]` in
 * horizontal flow, pushing colliding right-hand neighbors rightward along
 * their rows and compacting left. Clamps `y` upward if `newItem` is taller
 * than the remaining rows below the anchor.
 */
export function insertRightHorizontal(
  items: readonly LayoutItem[],
  grid: Grid,
  anchorIdx: number,
  newItem: LayoutItem,
  phone: boolean,
): LayoutItem[] {
  if (anchorIdx < 0 || anchorIdx >= items.length) return [...items, newItem]
  const cols = grid.cols < 1 ? 1 : grid.cols
  const cur = pack(items, grid, phone)
  const rects: Rect[] = cur.map((p) => ({ x: p.x, y: p.y, w: p.w, h: p.h }))
  const anchor = rects[anchorIdx]
  let [nw, nh] = dims(newItem.size, phone)
  if (nw > cols) nw = cols
  if (grid.band_rows > 0 && nh > grid.band_rows) nh = grid.band_rows

  const rightX = anchor.x + anchor.w
  const maxY = grid.band_rows > 0 ? Math.max(0, grid.band_rows - nh) : Infinity
  const targetY = Math.min(anchor.y, maxY)
  const newRect: Rect = { x: rightX, y: targetY, w: nw, h: nh }

  // If clamping y upward causes an item starting strictly left of rightX to
  // extend across rightX on those rows, start the new block just past it so
  // that left-hand item stays in place.
  for (const r of rects) {
    if (yOverlaps(r, newRect) && r.x < rightX && r.x + r.w > newRect.x) {
      newRect.x = r.x + r.w
    }
  }

  const out = insertAt(items, { ...newItem }, anchorIdx + 1)
  const newIdx = anchorIdx + 1
  rects.splice(newIdx, 0, newRect)
  const others = out.map((_, i) => i).filter((i) => i !== newIdx)

  pushRightHorizontal(rects, [newIdx], others)
  compactRectsLeft(
    rects,
    rects.map((_, i) => i),
  )

  return out.map((it, i) => ({ ...it, x: rects[i].x, y: rects[i].y }))
}

/**
 * Resizes block `key` safely:
 *  - Unpinned layouts update only the size so `pack` reflows cleanly.
 *  - Legacy pinned vertical layouts normalize to reading-order flow.
 *  - Pinned horizontal layouts clamp `y` inside `band_rows`, push colliding
 *    neighbors right along their rows when growing, and compact left when
 *    shrinking or settling.
 */
export function resizeSafe(
  items: readonly LayoutItem[],
  key: string,
  size: Size,
  grid: Grid,
  phone: boolean,
): LayoutItem[] {
  const idx = indexOf(items, key)
  if (idx < 0) return items.map((it) => ({ ...it }))
  if (!hasPinnedCoords(items)) return resize(items, key, size)
  if (grid.band_rows === 0) {
    return resize(normalizeVerticalFlow(items, grid, phone), key, size)
  }
  const cols = grid.cols < 1 ? 1 : grid.cols
  const cur = pack(items, grid, phone)
  const rects: Rect[] = cur.map((p) => ({ x: p.x, y: p.y, w: p.w, h: p.h }))
  const out = items.map((it, i) => (i === idx ? { ...it, size } : { ...it }))
  let [nw, nh] = dims(size, phone)
  if (nw > cols) nw = cols
  if (nh > grid.band_rows) nh = grid.band_rows
  const target = rects[idx]
  target.w = nw
  target.h = nh
  const maxY = Math.max(0, grid.band_rows - nh)
  if (target.y > maxY) target.y = maxY

  const others = out.map((_, i) => i).filter((i) => i !== idx)
  pushRightHorizontal(rects, [idx], others)
  compactRectsLeft(
    rects,
    rects.map((_, i) => i),
  )
  return out.map((it, i) => ({ ...it, x: rects[i].x, y: rects[i].y }))
}

/**
 * Removes block `key` and closes the vacated space:
 *  - Unpinned layouts remove the item directly (dense `pack` closes the gap).
 *  - Legacy pinned vertical layouts normalize remaining items to reading order.
 *  - Pinned horizontal layouts compact remaining items leftward along their rows.
 */
export function removeCompact(items: readonly LayoutItem[], key: string, grid: Grid, phone: boolean): LayoutItem[] {
  const idx = indexOf(items, key)
  if (idx < 0) return items.map((it) => ({ ...it }))
  if (!hasPinnedCoords(items)) return remove(items, key)
  const cur = pack(items, grid, phone)
  if (grid.band_rows === 0) {
    const restIndices = items
      .map((_, i) => i)
      .filter((i) => i !== idx)
      .sort((a, b) => cur[a].y - cur[b].y || cur[a].x - cur[b].x || a - b)
    return restIndices.map((i) => stripXY(items[i]))
  }
  const remItems: LayoutItem[] = []
  const remRects: Rect[] = []
  for (let i = 0; i < items.length; i++) {
    if (i === idx) continue
    remItems.push({ ...items[i] })
    const p = cur[i]
    remRects.push({ x: p.x, y: p.y, w: p.w, h: p.h })
  }
  compactRectsLeft(
    remRects,
    remRects.map((_, i) => i),
  )
  return remItems.map((it, i) => ({ ...it, x: remRects[i].x, y: remRects[i].y }))
}

/**
 * One-click compaction: sorts items by their current on-screen visual reading
 * order and strips pinned coordinates so `pack` fills every hole, blank row,
 * and cross-row pocket densely. Returns `null` when every item already sits at
 * the exact same visual coordinates.
 */
export function compactFill(items: readonly LayoutItem[], grid: Grid, phone: boolean): LayoutItem[] | null {
  if (items.length === 0) return null
  const cols = grid.cols < 1 ? 1 : grid.cols
  const cur = pack(items, grid, phone)
  const order = items.map((_, i) => i).sort((a, b) => {
    const pa = cur[a]
    const pb = cur[b]
    if (grid.band_rows > 0) {
      const ba = Math.floor(pa.x / cols)
      const bb = Math.floor(pb.x / cols)
      if (ba !== bb) return ba - bb
      if (pa.y !== pb.y) return pa.y - pb.y
      const xa = pa.x % cols
      const xb = pb.x % cols
      if (xa !== xb) return xa - xb
      return a - b
    }
    return pa.y - pb.y || pa.x - pb.x || a - b
  })
  const next = order.map((i) => stripXY(items[i]))
  const nextPack = pack(next, grid, phone)
  const beforeByKey = new Map(cur.map((p) => [p.key, p]))
  const moved = nextPack.some((p) => {
    const prev = beforeByKey.get(p.key)
    return !prev || prev.x !== p.x || prev.y !== p.y
  })
  return moved ? next : null
}

export type NudgeDir = 'left' | 'right' | 'up' | 'down'

/**
 * Moves block `key` one step via Alt+Arrow:
 *  - Vertical flow: one place earlier/later in reading order (normalizing
 *    legacy pinned coordinates first).
 *  - Horizontal flow: left/right swaps with the nearest neighbor on the same
 *    rows; up/down moves one row up/down, preserving left-compaction.
 * Returns null when the block is unknown or already at that boundary.
 */
export function nudge(
  items: readonly LayoutItem[],
  key: string,
  dir: NudgeDir,
  grid: Grid,
  phone: boolean,
): LayoutItem[] | null {
  if (grid.band_rows === 0) {
    const base = normalizeVerticalFlow(items, grid, phone)
    const i = indexOf(base, key)
    if (i < 0) return null
    const delta = dir === 'left' || dir === 'up' ? -1 : 1
    const to = i + delta
    if (to < 0 || to >= base.length) return null
    return move(base, key, to)
  }
  const moveIdx = indexOf(items, key)
  if (moveIdx < 0) return null
  const cur = pack(items, grid, phone)
  const mv = cur[moveIdx]
  if (dir === 'up') {
    if (mv.y <= 0) return null
    return placeCompactHorizontal(items, grid, moveIdx, mv.x, mv.y - 1, phone)
  }
  if (dir === 'down') {
    const maxY = Math.max(0, grid.band_rows - mv.h)
    if (mv.y >= maxY) return null
    return placeCompactHorizontal(items, grid, moveIdx, mv.x, mv.y + 1, phone)
  }
  if (dir === 'left') {
    let best: (typeof cur)[number] | null = null
    for (let i = 0; i < cur.length; i++) {
      if (i === moveIdx) continue
      const p = cur[i]
      if (!yOverlaps(p, mv) || p.x >= mv.x) continue
      if (!best || p.x + p.w > best.x + best.w || (p.x + p.w === best.x + best.w && p.x > best.x)) best = p
    }
    if (!best) {
      if (mv.x > 0) return placeCompactHorizontal(items, grid, moveIdx, 0, mv.y, phone)
      return null
    }
    return placeCompactHorizontal(items, grid, moveIdx, best.x, mv.y, phone)
  }
  // dir === 'right'
  let bestIdx = -1
  for (let i = 0; i < cur.length; i++) {
    if (i === moveIdx) continue
    const p = cur[i]
    if (!yOverlaps(p, mv) || p.x < mv.x + mv.w) continue
    if (bestIdx < 0 || p.x < cur[bestIdx].x || (p.x === cur[bestIdx].x && p.y < cur[bestIdx].y)) bestIdx = i
  }
  if (bestIdx < 0) return null
  const rects: Rect[] = cur.map((p) => ({ x: p.x, y: p.y, w: p.w, h: p.h }))
  const others = items.map((_, i) => i).filter((i) => i !== moveIdx)
  compactRectsLeft(rects, others)
  const targetX = rects[bestIdx].x + rects[bestIdx].w
  return placeCompactHorizontal(items, grid, moveIdx, targetX, mv.y, phone)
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
 * size and pinned coordinates (if any), and takes the app out of hidden.
 * Null when the spacer is not in the draft.
 */
export function replaceSpacerWithApp(
  d: LayoutDraft,
  spacerKey: string,
  appId: string,
): { draft: LayoutDraft; key: string } | null {
  const i = d.items.findIndex((x) => x.key === spacerKey && x.kind === 'spacer')
  if (i < 0) return null
  const key = instanceKey(appId, d.items)
  const items = d.items.map((it, j): LayoutItem => {
    if (j !== i) return it
    const next: LayoutItem = { key, kind: 'app', app_id: appId, size: it.size }
    if (it.x !== undefined && it.y !== undefined) {
      next.x = it.x
      next.y = it.y
    }
    return next
  })
  return { draft: { items, hidden: d.hidden.filter((id) => id !== appId) }, key }
}

/** Puts a hidden app back into a draft as an icon (index out of range appends). */
export function restoreToDraft(d: LayoutDraft, appId: string, index: number): LayoutDraft {
  return { items: restore(d.items, appId, index), hidden: d.hidden.filter((id) => id !== appId) }
}
