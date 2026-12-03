// Pure helpers for the horizontal flow: wheel mapping, the history-swipe
// guard, edge fades, the position bar and the column snap anchors (visual
// direction §9.1). No DOM access here; Board.tsx feeds these the numbers it
// reads from the scroll container.

/** Width of the position bar track, px. */
export const POS_TRACK = 160
/** The thumb never gets narrower than this, so it stays clickable and visible. */
export const POS_MIN_THUMB = 24
/** Distance from an edge (px) under which that edge counts as reached. */
export const FADE_EPS = 2
/** Pixels per line when the browser reports wheel deltas in lines (Firefox). */
export const WHEEL_LINE_PX = 40
/** Maximum visual displacement (px) during horizontal edge rubber-band overscroll. */
export const OVERSCROLL_MAX_PX = 48
/** Characteristic raw overscroll distance (px) for exponential rubber-band resistance. */
export const OVERSCROLL_RESISTANCE = 144
/** Cap on accumulated raw overscroll (px) so repeated wheel flicks stay responsive on rebound. */
export const OVERSCROLL_MAX_RAW = 480
/** Idle delay (ms) after the last non-decaying overscroll delta before springing back. */
export const OVERSCROLL_RELEASE_MS = 28
/** Outward spring stiffness (rad/s) while pushing past an edge. */
export const OVERSCROLL_OMEGA_OUT = 58
/** Return spring stiffness (rad/s) for crisp critically-damped rebound. */
export const OVERSCROLL_OMEGA_BACK = 34

const clamp = (v: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, v))

export interface WheelLike {
  deltaX: number
  deltaY: number
  /** 0 pixels, 1 lines, 2 pages (WheelEvent.deltaMode). */
  deltaMode: number
  shiftKey: boolean
  ctrlKey: boolean
}

/**
 * Horizontal scroll distance (px) for a wheel event over the board, or null
 * when the browser should handle it itself:
 *  - the gesture is mostly horizontal (trackpad swipe, tilt wheel): native;
 *  - Shift is held (browsers already turn Shift+wheel into horizontal): native;
 *  - Ctrl is held (pinch zoom on trackpads): native;
 *  - no vertical movement at all.
 * `pageSize` is the width of one page, for wheels that report pages.
 */
export function wheelToScrollDelta(e: WheelLike, pageSize: number): number | null {
  if (e.ctrlKey || e.shiftKey) return null
  if (e.deltaY === 0) return null
  if (Math.abs(e.deltaX) >= Math.abs(e.deltaY)) return null
  const unit = e.deltaMode === 1 ? WHEEL_LINE_PX : e.deltaMode === 2 ? pageSize : 1
  return e.deltaY * unit
}

/**
 * Whether a wheel event looks like a discrete mouse-wheel notch (which jumps
 * instantaneously unless smoothed) rather than a continuous trackpad stream.
 * Once a continuous stream is underway, fast flicks stay 1:1.
 */
export function isDiscreteWheel(e: WheelLike, dtMs: number, inContinuousStream: boolean): boolean {
  if (e.deltaMode !== 0) return true
  if (inContinuousStream) return false
  const absY = Math.abs(e.deltaY)
  if (e.deltaX === 0 && absY >= 40 && Number.isInteger(e.deltaY)) return true
  if (e.deltaX === 0 && absY >= 16 && Number.isInteger(e.deltaY) && dtMs >= 32) return true
  return false
}

/**
 * Advances `current` toward `target` using frame-rate-independent exponential
 * decay, snapping to `target` within half a pixel.
 */
export function stepSmoothScroll(current: number, target: number, dtMs: number, tauMs = 55): number {
  if (Math.abs(target - current) <= 0.5) return target
  if (dtMs <= 0) return current
  const dt = Math.min(dtMs, 64)
  const next = current + (target - current) * (1 - Math.exp(-dt / tauMs))
  return Math.abs(target - next) <= 0.5 ? target : next
}

/**
 * The horizontal part of a wheel gesture, in raw delta units (only its sign
 * and its size against deltaY matter): a trackpad swipe / tilt wheel, or the
 * vertical turns of a Shift+wheel, which browsers apply horizontally. 0 when
 * the gesture carries no horizontal intent at all.
 */
export function horizontalIntent(e: WheelLike): number {
  return e.deltaX !== 0 ? e.deltaX : e.shiftKey ? e.deltaY : 0
}

export interface ScrollSpan {
  /** Scroll offset along the axis. */
  left: number
  /** Visible size. */
  client: number
  /** Content size. */
  total: number
}

/**
 * Whether a horizontal swipe over the board has nothing left to scroll in its
 * direction — the case where the browser default for the gesture is history
 * back / forward (macOS trackpad swipe). The caller answers with
 * preventDefault, so the swipe dies over the board instead of leaving the
 * page. Gestures that can still scroll — the board, or an inner scrollable
 * under the pointer — keep their native behaviour, and Ctrl (pinch zoom) is
 * never blocked.
 */
export function wouldNavigateHistory(e: WheelLike, board: ScrollSpan, innerCanScroll: boolean): boolean {
  if (e.ctrlKey) return false
  const dx = horizontalIntent(e)
  if (dx === 0 || Math.abs(dx) < Math.abs(e.deltaY)) return false
  if (innerCanScroll) return false
  return !canScroll(board.left, board.client, board.total, dx)
}

/**
 * Whether moving by `delta` along one axis would change anything: false for a
 * zero delta, for content that fits, and when already at the end the delta
 * points to. Used so a wheel that cannot scroll the board is left to the page
 * instead of being swallowed, and for inner scrollable elements.
 */
export function canScroll(pos: number, client: number, total: number, delta: number): boolean {
  const max = total - client
  if (max <= 0 || delta === 0) return false
  return delta > 0 ? pos < max - 0.5 : pos > 0.5
}

/** Keeps a scroll offset inside [0, total - client]. */
export function clampScroll(pos: number, client: number, total: number): number {
  return clamp(pos, 0, Math.max(0, total - client))
}

/**
 * Signed overshoot (px) beyond [0, total - client] when moving from `base` by
 * `delta`: negative past the left edge, positive past the right edge, 0 inside.
 */
export function scrollOvershoot(base: number, delta: number, client: number, total: number): number {
  const max = Math.max(0, total - client)
  const next = base + delta
  if (next < 0) return next
  if (next > max) return next - max
  return 0
}

/**
 * Asymptotic rubber-band translateX (px) for a raw overscroll amount.
 * Positive overscroll (past the right edge) shifts content left (negative X);
 * negative overscroll (past the left edge) shifts content right (positive X).
 */
export function rubberBandOffset(
  rawOverscroll: number,
  maxPx: number = OVERSCROLL_MAX_PX,
  resistance: number = OVERSCROLL_RESISTANCE,
): number {
  if (rawOverscroll === 0) return 0
  return -Math.sign(rawOverscroll) * maxPx * (1 - Math.exp(-Math.abs(rawOverscroll) / resistance))
}

export interface BounceSpring {
  pos: number
  vel: number
}

/**
 * Advances a critically-damped spring one step toward `target` using the exact
 * closed-form solution, preserving velocity when the target drops to 0.
 */
export function stepBounceSpring(
  pos: number,
  vel: number,
  target: number,
  dtMs: number,
  omega: number,
): BounceSpring {
  if (dtMs <= 0) return { pos, vel }
  const dt = Math.min(dtMs, 64) / 1000
  const x0 = pos - target
  const e = Math.exp(-omega * dt)
  const c = vel + omega * x0
  const x1 = (x0 + c * dt) * e
  const v1 = (vel - c * omega * dt) * e
  const nextPos = target + x1
  if (Math.abs(nextPos - target) <= 0.4 && Math.abs(v1) <= 8) {
    return { pos: target, vel: 0 }
  }
  return { pos: nextPos, vel: v1 }
}

export interface OverscrollState {
  raw: number
  peakAbs: number
  prevAbs: number
  decaySteps: number
  ignoringTail: boolean
  lastAt: number
}

export function initialOverscrollState(): OverscrollState {
  return { raw: 0, peakAbs: 0, prevAbs: 0, decaySteps: 0, ignoringTail: false, lastAt: 0 }
}

/**
 * Updates overscroll accumulation and detects macOS trackpad inertial momentum
 * tails (monotonically decaying pixel wheel events after finger lift) so the
 * edge springs back immediately instead of pausing until the tail finishes.
 */
export function stepOverscrollInput(
  state: OverscrollState,
  overshoot: number,
  deltaMode: number,
  now: number,
): { state: OverscrollState; active: boolean; released: boolean } {
  if (overshoot === 0) return { state, active: false, released: false }
  const abs = Math.abs(overshoot)
  const dt = state.lastAt > 0 ? now - state.lastAt : Infinity
  if (dt > 80 || (state.raw !== 0 && Math.sign(state.raw) !== Math.sign(overshoot))) {
    return {
      state: {
        raw: clamp(overshoot, -OVERSCROLL_MAX_RAW, OVERSCROLL_MAX_RAW),
        peakAbs: abs,
        prevAbs: abs,
        decaySteps: 0,
        ignoringTail: false,
        lastAt: now,
      },
      active: true,
      released: false,
    }
  }
  if (state.ignoringTail) {
    if (abs > state.prevAbs * 1.25 + 0.5) {
      return {
        state: {
          raw: clamp(overshoot, -OVERSCROLL_MAX_RAW, OVERSCROLL_MAX_RAW),
          peakAbs: abs,
          prevAbs: abs,
          decaySteps: 0,
          ignoringTail: false,
          lastAt: now,
        },
        active: true,
        released: false,
      }
    }
    return {
      state: { ...state, raw: 0, prevAbs: abs, lastAt: now },
      active: false,
      released: false,
    }
  }
  const peakAbs = Math.max(state.peakAbs, abs)
  let decaySteps = state.decaySteps
  if (deltaMode === 0 && dt <= 48 && state.prevAbs > 0) {
    decaySteps = abs < state.prevAbs ? state.decaySteps + 1 : abs > state.prevAbs ? 0 : state.decaySteps
    if ((decaySteps >= 2 && abs <= peakAbs * 0.72) || (peakAbs >= 4 && abs <= peakAbs * 0.35)) {
      return {
        state: {
          raw: 0,
          peakAbs,
          prevAbs: abs,
          decaySteps,
          ignoringTail: true,
          lastAt: now,
        },
        active: false,
        released: true,
      }
    }
  }
  return {
    state: {
      raw: clamp(state.raw + overshoot, -OVERSCROLL_MAX_RAW, OVERSCROLL_MAX_RAW),
      peakAbs,
      prevAbs: abs,
      decaySteps,
      ignoringTail: false,
      lastAt: now,
    },
    active: true,
    released: false,
  }
}

/** Horizontal scroll delta (px) for a wheel event's horizontal intent (deltaX or Shift+wheel). */
export function wheelHorizontalDelta(e: WheelLike, pageSize: number): number {
  const hx = horizontalIntent(e)
  if (hx === 0) return 0
  const unit = e.deltaMode === 1 ? WHEEL_LINE_PX : e.deltaMode === 2 ? pageSize : 1
  return hx * unit
}

export interface FadeState {
  left: boolean
  right: boolean
}

/** Which edges show a fade: only where there is more content in that direction. */
export function fadeState(scrollLeft: number, clientWidth: number, scrollWidth: number, eps: number = FADE_EPS): FadeState {
  if (scrollWidth - clientWidth <= eps) return { left: false, right: false }
  return {
    left: scrollLeft > eps,
    right: scrollLeft + clientWidth < scrollWidth - eps,
  }
}

export interface Thumb {
  /** False when everything fits and the bar is hidden. */
  visible: boolean
  width: number
  /** Offset of the thumb from the left end of the track. */
  left: number
}

/** Size and offset of the position bar thumb: its share of the track is the share of content in view. */
export function thumbMetrics(
  scrollLeft: number,
  clientWidth: number,
  scrollWidth: number,
  track: number = POS_TRACK,
  minThumb: number = POS_MIN_THUMB,
): Thumb {
  const max = scrollWidth - clientWidth
  if (clientWidth <= 0 || max <= 1) return { visible: false, width: track, left: 0 }
  const width = clamp((track * clientWidth) / scrollWidth, minThumb, track)
  const ratio = clamp(scrollLeft / max, 0, 1)
  return { visible: true, width, left: (track - width) * ratio }
}

/**
 * Scroll offset to jump to when the track is clicked at `x` (px from the
 * track's left end): the thumb is centred on the click and clamped to the track.
 */
export function scrollLeftForTrackX(
  x: number,
  clientWidth: number,
  scrollWidth: number,
  track: number = POS_TRACK,
  minThumb: number = POS_MIN_THUMB,
): number {
  const max = scrollWidth - clientWidth
  if (max <= 0) return 0
  const t = thumbMetrics(0, clientWidth, scrollWidth, track, minThumb)
  const span = track - t.width
  if (span <= 0) return 0
  return clamp((x - t.width / 2) / span, 0, 1) * max
}

/**
 * Left offsets (inside the scroll content) of the snap anchors, one per column.
 * With `scroll-padding-left` equal to `originLeft`, snapping an anchor to the
 * start puts that column at the left margin.
 */
export function snapAnchors(cols: number, cell: number, gap: number, originLeft: number): number[] {
  const out: number[] = []
  for (let c = 0; c < cols; c++) out.push(originLeft + c * (cell + gap))
  return out
}
