// Edge auto-scroll while dragging (B7), pure part. The horizontal flow looks
// at the left and right edges of the scroller, the vertical flow (and the
// phone) at the top and bottom of the viewport. useDrag.ts calls these once
// per animation frame.

/** Width of the sensing band at each edge, px. */
export const EDGE_ZONE = 48
/** Speed with the pointer at (or past) the very edge, px per ms (1200 px/s). */
export const EDGE_MAX_SPEED = 1.2
/** A frame longer than this (a background tab, a stall) is counted as this long. */
export const MAX_FRAME_MS = 50
/** Auto-scroll arms only after the pointer has travelled this far from where the drag began. */
export const ARM_DISTANCE = 24

/**
 * Scroll speed (px/ms; negative = towards `start`) for a pointer at `pos` on
 * an axis whose visible span is [start, end]. Zero outside the two bands;
 * inside, it grows with the square of the depth, so the outer part of the band
 * is for fine moves and the edge itself is full speed. A span too small for
 * two bands shrinks them to half of it.
 */
export function edgeSpeed(
  pos: number,
  start: number,
  end: number,
  zone: number = EDGE_ZONE,
  max: number = EDGE_MAX_SPEED,
): number {
  const span = end - start
  if (!(span > 0) || !(zone > 0)) return 0
  const z = Math.min(zone, span / 2)
  if (pos < start + z) {
    const r = Math.min(1, (start + z - pos) / z)
    return -max * r * r
  }
  if (pos > end - z) {
    const r = Math.min(1, (pos - (end - z)) / z)
    return max * r * r
  }
  return 0
}

/**
 * How far to scroll this frame: speed x frame time, rounded to whole pixels
 * away from zero so slow speeds still move, and clamped so the scroll position
 * stays inside [0, total - client]. 0 when there is nothing to scroll.
 */
export function scrollStep(speed: number, dtMs: number, pos: number, client: number, total: number): number {
  if (speed === 0 || !(dtMs > 0)) return 0
  const dt = Math.min(dtMs, MAX_FRAME_MS)
  const raw = speed * dt
  const want = raw > 0 ? Math.ceil(raw) : Math.floor(raw)
  const maxPos = Math.max(0, total - client)
  const next = Math.min(maxPos, Math.max(0, pos + want))
  return next - pos
}

/** True once the pointer is far enough from the drag's start for edge scrolling to kick in. */
export function armed(dx: number, dy: number, distance: number = ARM_DISTANCE): boolean {
  return dx * dx + dy * dy >= distance * distance
}
