import { insertIndexAt } from '../grid/order'
import type { Grid, LayoutItem, Placement } from '../lib/types'

// Pure drag maths (B7): when a drag starts, how the lifted block tilts, which
// grid cell the pointer is "in" (with hysteresis), and where the block would
// be inserted. Nothing here touches the DOM or the store; useDrag.ts drives it.

export const DRAG = {
  /** Mouse / pen: the pointer must travel this far (px) before a press becomes a drag. */
  mouseSlop: 4,
  /** Touch: hold this long without moving to pick a block up; a move before that is a scroll. */
  touchHoldMs: 200,
  /** Touch: moving further than this during the hold cancels it (px). */
  touchSlop: 8,
  /** Lift: scale and tilt ease in over this long (visual direction §11: 120ms). */
  liftMs: 120,
  /** Release: the block settles into its slot over this long (§11: 220ms). */
  settleMs: 220,
  liftScale: 1.04,
  /** Tilt at rest, in degrees (§11: −3°). */
  restTilt: -3,
  /** Tilt never leaves ±maxTilt degrees (§11: adjusted by horizontal speed within ±3°). */
  maxTilt: 3,
  /** Degrees of tilt per px/ms of horizontal speed. 1.5 px/ms (a quick flick) swings the full range. */
  tiltPerSpeed: 4,
  /** Share of the new velocity sample taken each frame (exponential smoothing). */
  velocityAlpha: 0.25,
  /** Share of the remaining tilt distance covered each frame, so the angle never snaps. */
  tiltFollow: 0.3,
  /** The probe must leave its cell by this share of a cell step before the cell changes. */
  hysteresis: 0.12,
} as const

/** True once a mouse / pen press has moved far enough to start a drag. */
export function passedSlop(dx: number, dy: number, slop: number): boolean {
  return dx * dx + dy * dy >= slop * slop
}

const clamp = (v: number, lo: number, hi: number): number => (v < lo ? lo : v > hi ? hi : v)

/**
 * Tilt of the lifted block for a smoothed horizontal speed (px/ms, positive to
 * the right). At rest it leans −3°; moving right swings it towards +3°, moving
 * left keeps it at −3° (the range is capped at ±3°). Reduced motion: 0.
 */
export function tiltFor(vx: number, reducedMotion = false): number {
  if (reducedMotion || !Number.isFinite(vx)) return 0
  return clamp(DRAG.restTilt + vx * DRAG.tiltPerSpeed, -DRAG.maxTilt, DRAG.maxTilt)
}

/** One step of exponential smoothing. */
export function smooth(prev: number, sample: number, alpha: number): number {
  return prev + (sample - prev) * alpha
}

/** Lift progress 0..1 after `elapsed` ms, eased out (cubic). Reduced motion: always 1. */
export function liftProgress(elapsed: number, reducedMotion = false): number {
  if (reducedMotion) return 1
  const t = clamp(elapsed / DRAG.liftMs, 0, 1)
  return 1 - (1 - t) ** 3
}

/** CSS transform of the floating block: pinned at (x, y) in viewport px, then tilted and scaled. */
export function ghostTransform(x: number, y: number, angle: number, scale: number): string {
  const a = Math.round(angle * 100) / 100
  const s = Math.round(scale * 1000) / 1000
  return `translate3d(${Math.round(x * 10) / 10}px, ${Math.round(y * 10) / 10}px, 0) rotate(${a}deg) scale(${s})`
}

/**
 * Where the drag probe is, in half columns and rows. `hx` counts half cells
 * along x (so hx / 2 is the column, hx % 2 says front or back half), `y` the
 * row. Both are screen cells (bands of the horizontal flow sit side by side).
 */
export interface ProbeCell {
  hx: number
  y: number
}

/**
 * The cell under a board-relative point (px). Each gap is split between its
 * two neighbours, so the half-cell boundaries fall exactly on block midpoints
 * and edges. With `prev`, the point keeps its old cell until it is more than
 * `hysteresis` x step outside of it; that keeps the insertion point from
 * flickering when the pointer rests on a boundary.
 */
export function probeCell(
  prev: ProbeCell | null,
  px: number,
  py: number,
  cell: number,
  gap: number,
  hysteresis: number = DRAG.hysteresis,
): ProbeCell {
  const step = cell + gap
  if (!(step > 0)) return prev ?? { hx: 0, y: 0 }
  const half = step / 2
  const ax = px + gap / 2
  const ay = py + gap / 2
  if (prev) {
    const m = hysteresis * step
    const inX = ax >= prev.hx * half - m && ax < (prev.hx + 1) * half + m
    const inY = ay >= prev.y * step - m && ay < (prev.y + 1) * step + m
    if (inX && inY) return prev
  }
  return { hx: Math.max(0, Math.floor(ax / half)), y: Math.max(0, Math.floor(ay / step)) }
}

/**
 * Snaps a floating block's top-left board coordinate `(tlx, tly)` to the
 * nearest target grid `(col, row)`, clamping so the block stays inside the
 * rows (horizontal) or columns (vertical) of `grid`. Keeps `prev` until the
 * ghost top-left crosses `hysteresis` * step past the nearest boundary.
 */
export function targetCell(
  prev: ProbeCell | null,
  tlx: number,
  tly: number,
  cell: number,
  gap: number,
  w: number,
  h: number,
  grid: Grid,
  hysteresis: number = DRAG.hysteresis,
): { col: number; row: number; cell: ProbeCell } {
  const step = cell + gap
  const maxCol = grid.band_rows === 0 ? Math.max(0, grid.cols - w) : Infinity
  const maxRow = grid.band_rows > 0 ? Math.max(0, grid.band_rows - h) : Infinity
  if (!(step > 0)) {
    const c = prev ?? { hx: 0, y: 0 }
    return { col: clamp(c.hx, 0, maxCol), row: clamp(c.y, 0, maxRow), cell: c }
  }
  if (prev) {
    const m = hysteresis * step
    const inX = tlx >= (prev.hx - 0.5) * step - m && tlx < (prev.hx + 0.5) * step + m
    const inY = tly >= (prev.y - 0.5) * step - m && tly < (prev.y + 0.5) * step + m
    if (inX && inY) return { col: prev.hx, row: prev.y, cell: prev }
  }
  const col = clamp(Math.floor((tlx + step / 2) / step), 0, maxCol)
  const row = clamp(Math.floor((tly + step / 2) / step), 0, maxRow)
  return { col, row, cell: { hx: col, y: row } }
}

export function sameCell(a: ProbeCell | null, b: ProbeCell | null): boolean {
  return a === b || (a !== null && b !== null && a.hx === b.hx && a.y === b.y)
}

/** `rest` with `it` inserted at index (clamped); the order shown while dragging. */
export function withItemAt(rest: readonly LayoutItem[], it: LayoutItem, index: number): LayoutItem[] {
  const i = clamp(index, 0, rest.length)
  return [...rest.slice(0, i), it, ...rest.slice(i)]
}

/**
 * Insertion index (into the list without the moving block, as `move` expects)
 * for the probe cell `c`.
 *
 *  - The probe is over a block as it is drawn right now (`shown` is the
 *    packing of the order on screen, moving block included): over the moving
 *    block's own placeholder nothing changes (`current`); over another block
 *    the moving block goes in front of it, or after it when the probe is in
 *    the block's back half along x (the sub-cell refinement of §3.6). Hit
 *    testing what is drawn makes the swap symmetric: a block passes its
 *    neighbour when its centre crosses the neighbour's midpoint, whichever
 *    way it moves.
 *  - Over empty space: insertIndexAt (§3.6), i.e. after the last block that
 *    starts before the cell.
 */
export function dropIndex(
  shownItems: readonly LayoutItem[],
  shown: readonly Placement[],
  grid: Grid,
  phone: boolean,
  moving: string,
  c: ProbeCell,
  current: number,
): number {
  const x = c.hx >> 1
  const y = c.y
  let movingAt = -1
  for (let i = 0; i < shown.length; i++) {
    if (shown[i].key === moving) {
      movingAt = i
      break
    }
  }
  for (let i = 0; i < shown.length; i++) {
    const p = shown[i]
    if (x < p.x || x >= p.x + p.w || y < p.y || y >= p.y + p.h) continue
    if (p.key === moving) return current
    const restIndex = movingAt >= 0 && i > movingAt ? i - 1 : i
    return c.hx >= 2 * p.x + p.w ? restIndex + 1 : restIndex
  }
  return insertIndexAt(shownItems, grid, phone, moving, x, y)
}
