import type { Grid, LayoutItem, Placement } from '../lib/types'
import { dims } from './sizes'

// Twin of internal/uikit/pack.go. Keep the two line for line equal: both are
// checked against the same vectors in internal/uikit/testdata/pack/*.json.

// Cell key: row and column packed into one number so the occupied set
// needs no string building. x is always < ROW_STRIDE.
const ROW_STRIDE = 1048576

function cellKey(x: number, y: number): number {
  return y * ROW_STRIDE + x
}

function fits(occupied: Set<number>, x: number, y: number, w: number, h: number): boolean {
  for (let dy = 0; dy < h; dy++) {
    for (let dx = 0; dx < w; dx++) {
      if (occupied.has(cellKey(x + dx, y + dy))) return false
    }
  }
  return true
}

/**
 * Places items in two phases: pinned items with valid non-overlapping (x, y)
 * coordinates inside the current grid are placed first; unpinned items and any
 * pinned items pushed out of bounds by a narrower viewport or fewer rows then
 * take the first free rectangle from the start (CSS `grid-auto-flow: row
 * dense`). The result has one Placement per item, in input order.
 */
export function pack(items: readonly LayoutItem[], grid: Grid, phone: boolean): Placement[] {
  const cols = grid.cols < 1 ? 1 : grid.cols
  const bandRows = grid.band_rows
  const out: Placement[] = new Array(items.length)
  const pinned: boolean[] = new Array(items.length).fill(false)
  const occupied = new Set<number>()

  const placeAt = (idx: number, key: string, x: number, y: number, w: number, h: number) => {
    for (let dy = 0; dy < h; dy++) {
      for (let dx = 0; dx < w; dx++) occupied.add(cellKey(x + dx, y + dy))
    }
    out[idx] = { key, x, y, w, h }
  }

  // Phase 1: pinned coordinates that fit inside the current grid without overlap.
  for (let i = 0; i < items.length; i++) {
    const it = items[i]
    if (it.x === undefined || it.y === undefined || it.x < 0 || it.y < 0) continue
    let [w, h] = dims(it.size, phone)
    if (w > cols) w = cols
    if (bandRows > 0 && h > bandRows) h = bandRows
    const inBounds = (bandRows === 0 && it.x + w <= cols) || (bandRows > 0 && it.y + h <= bandRows)
    if (inBounds && fits(occupied, it.x, it.y, w, h)) {
      placeAt(i, it.key, it.x, it.y, w, h)
      pinned[i] = true
    }
  }

  // Phase 2: unpinned (and overflow) items in original order.
  for (let i = 0; i < items.length; i++) {
    if (pinned[i]) continue
    const it = items[i]
    let [w, h] = dims(it.size, phone)
    if (w > cols) w = cols
    if (bandRows > 0 && h > bandRows) h = bandRows // cannot happen with the V1 sizes; keeps the loop finite
    let placed = false
    if (bandRows === 0) {
      for (let y = 0; !placed; y++) {
        for (let x = 0; x + w <= cols; x++) {
          if (!fits(occupied, x, y, w, h)) continue
          placeAt(i, it.key, x, y, w, h)
          placed = true
          break
        }
      }
      continue
    }
    for (let band = 0; !placed; band++) {
      const base = band * cols
      for (let y = 0; !placed && y + h <= bandRows; y++) {
        for (let x = base; x + w <= base + cols; x++) {
          if (!fits(occupied, x, y, w, h)) continue
          placeAt(i, it.key, x, y, w, h)
          placed = true
          break
        }
      }
      for (let y = 0; !placed && y + h <= bandRows; y++) {
        for (let x = base + cols - w + 1; x < base + cols; x++) {
          if (!fits(occupied, x, y, w, h)) continue
          placeAt(i, it.key, x, y, w, h)
          placed = true
          break
        }
      }
    }
  }

  return out
}
