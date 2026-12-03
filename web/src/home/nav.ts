import type { Placement } from '../lib/types'

// Pure helpers for the keyboard, the context menu and the preview: spatial
// navigation between blocks, where the menu goes on screen, and how far the
// preview is magnified. No DOM, no store.

export type Direction = 'left' | 'right' | 'up' | 'down'

interface Edges {
  /** Distance from the edge of `a` facing `dir` to the facing edge of `b`; negative when b is not beyond it. */
  gap: number
  /** True when the two overlap (not merely touch) on the other axis. */
  overlap: boolean
  /** Distance between them on the other axis; 0 when they overlap or touch. */
  cross: number
  /** Distance between the centres on the other axis. */
  centre: number
}

function edges(a: Placement, b: Placement, dir: Direction): Edges {
  const horizontal = dir === 'left' || dir === 'right'
  const gap =
    dir === 'right'
      ? b.x - (a.x + a.w)
      : dir === 'left'
        ? a.x - (b.x + b.w)
        : dir === 'down'
          ? b.y - (a.y + a.h)
          : a.y - (b.y + b.h)
  const [a0, a1, b0, b1] = horizontal ? [a.y, a.y + a.h, b.y, b.y + b.h] : [a.x, a.x + a.w, b.x, b.x + b.w]
  const overlap = Math.min(a1, b1) - Math.max(a0, b0) > 0
  const cross = overlap ? 0 : Math.max(a0, b0) - Math.min(a1, b1)
  const centre = Math.abs((a0 + a1) / 2 - (b0 + b1) / 2)
  return { gap, overlap, cross, centre }
}

/**
 * The block to move the focus to when an arrow key is pressed on block `from`.
 * `placements` are the blocks that can take focus, in layout order (screen
 * coordinates, so the bands of the horizontal flow line up side by side).
 *
 * Only blocks that lie entirely beyond the facing edge count. Among them a
 * block that overlaps `from` on the other axis (touching is not enough) wins
 * over one that does not (arrow keys stay in the row or column when they can), then the nearest, then
 * the one whose centre is closest, then the earlier one in the layout.
 * Returns null when nothing lies in that direction. With no current block (or
 * one that is not in the list) the first block is returned.
 */
export function navigate(placements: readonly Placement[], from: string | null, dir: Direction): string | null {
  if (placements.length === 0) return null
  const cur = from === null ? undefined : placements.find((p) => p.key === from)
  if (!cur) return placements[0].key
  let best: (Cand & { key: string }) | null = null
  for (let order = 0; order < placements.length; order++) {
    const p = placements[order]
    if (p.key === cur.key) continue
    const e = edges(cur, p, dir)
    if (e.gap < 0) continue
    const cand = { key: p.key, miss: e.overlap ? 0 : 1, gap: e.gap, cross: e.cross, centre: e.centre, order }
    if (!best || compare(cand, best) < 0) best = cand
  }
  return best ? best.key : null
}

type Cand = { miss: number; gap: number; cross: number; centre: number; order: number }
function compare(a: Cand, b: Cand): number {
  return a.miss - b.miss || a.gap - b.gap || a.cross - b.cross || a.centre - b.centre || a.order - b.order
}

/** Steps through a list of `count` entries, wrapping around at both ends. */
export function wrapIndex(current: number, delta: number, count: number): number {
  if (count <= 0) return -1
  return (((current + delta) % count) + count) % count
}

export interface Point {
  x: number
  y: number
}
export interface Box {
  width: number
  height: number
}

/**
 * Top-left corner for a menu opened at `anchor`: it opens right and down from
 * the anchor; when that would leave the viewport it flips to the other side of
 * the anchor, and finally it is clamped to stay `margin` inside the viewport.
 */
export function placeMenu(anchor: Point, menu: Box, viewport: Box, margin = 8): { left: number; top: number } {
  const fit = (pos: number, size: number, limit: number): number => {
    let p = pos + size + margin <= limit ? pos : pos - size
    p = Math.min(p, limit - size - margin)
    return Math.max(p, margin)
  }
  return { left: fit(anchor.x, menu.width, viewport.width), top: fit(anchor.y, menu.height, viewport.height) }
}

/** How much the preview card is magnified: min(2, 0.8 * viewport / block) on both axes (visual direction §10.2). */
export function previewScale(block: Box, viewport: Box, max = 2): number {
  if (block.width <= 0 || block.height <= 0) return 1
  return Math.min(max, (0.8 * viewport.width) / block.width, (0.8 * viewport.height) / block.height)
}

export interface Rect {
  left: number
  top: number
  width: number
  height: number
}

const clampPos = (v: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, v))

/**
 * Places a preview box of fixed `size` near `anchor` without altering `size`.
 * When `anchor` is null or the box exceeds the safe viewport margin, it centres
 * along that axis.
 */
export function placeNearAnchor(
  size: Box,
  viewport: Box,
  anchor: Rect | null,
  margin: { x: number; y: number } = { x: 24, y: 24 },
): { left: number; top: number } {
  const fit = (boxSpan: number, vpSpan: number, aStart: number | null, aSpan: number | null, m: number): number => {
    const maxStart = vpSpan - boxSpan - m
    if (maxStart < m) return Math.round((vpSpan - boxSpan) / 2)
    if (aStart === null || aSpan === null) return Math.round((vpSpan - boxSpan) / 2)
    const desired = aStart + aSpan / 2 - boxSpan / 2
    return Math.round(clampPos(desired, m, maxStart))
  }
  return {
    left: fit(size.width, viewport.width, anchor?.left ?? null, anchor?.width ?? null, margin.x),
    top: fit(size.height, viewport.height, anchor?.top ?? null, anchor?.height ?? null, margin.y),
  }
}

/**
 * Computes the starting translation offset and per-axis scales for an opening
 * (or closing) morph animation between `anchor` and `target`, finishing at `endScale`.
 */
export function anchorMotion(
  target: Rect,
  anchor: Rect | null,
  endScale = 1,
): { dx: number; dy: number; sx: number; sy: number; startScale: number } {
  if (anchor === null || target.width <= 0 || target.height <= 0) {
    const s = endScale * 0.94
    return { dx: 0, dy: 0, sx: s, sy: s, startScale: s }
  }
  const dx = Math.round(anchor.left + anchor.width / 2 - (target.left + target.width / 2))
  const dy = Math.round(anchor.top + anchor.height / 2 - (target.top + target.height / 2))
  const sx = clampPos(anchor.width / target.width, 0.06, 1) * endScale
  const sy = clampPos(anchor.height / target.height, 0.06, 1) * endScale
  return { dx, dy, sx, sy, startScale: Math.min(sx, sy) }
}
