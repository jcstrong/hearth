import type { Device, DeviceClass, Flow, LayoutId, LayoutItem, Orientation, Placement } from '../lib/types'
import { TABLET_COLS, tierFor } from './device'
import { dims } from './sizes'

// Sizes, gaps and margins of the home screen, numbers taken from the sandbox
// and the settings sample. Pure functions; the board component feeds them the
// home screen's box.

export const TOPBAR_HEIGHT = 44
export const TOPBAR_GAP = 16
/** The top bar and the gap under it: the fixed part between the top edge of the home screen and the board. */
export const TOPBAR_BLOCK = TOPBAR_HEIGHT + TOPBAR_GAP
/** The strip with the edit buttons on a phone held sideways (it has no top bar), and the gap under it. */
export const TOOLBAR_HEIGHT = 32
export const TOOLBAR_BLOCK = TOOLBAR_HEIGHT + 8
export const MARGIN = { top: 20, side: 32, bottom: 40 } as const
export const PHONE_MARGIN = { top: 14, side: 16 } as const
export const DESKTOP_COLS = 12
export const PHONE_COLS = 4
/** A phone held sideways: eight columns, four rows to a band. Eight divides every block width (2 and 4). */
export const LANDSCAPE_COLS = 8
export const LANDSCAPE_ROWS = 4
export const BAND_ROWS = 6
export const BAND_ROWS_MIN = 4
export const BAND_ROWS_MAX = 8
export const ADAPTIVE_EVEN_ROWS = [6, 4] as const
const ADAPTIVE_EVEN_ROWS_EXTENDED = [8, 6, 4] as const
export const CELL_TARGET_ADAPTIVE = 82
/** Smallest cell each tier is normally drawn at. */
export const CELL_MIN_DESKTOP = 76
export const CELL_MIN_PHONE = 60
export const CELL_MAX = 112
/** Below its usual floor a cell keeps shrinking so the board fits the screen; never past this. */
const CELL_HARD_MIN = 40

/** Furthest bottom row (1-based) among items with valid pinned coordinates, or 0 if none. */
export function maxPinnedRow(items: readonly LayoutItem[] | undefined, phone: boolean): number {
  if (!items) return 0
  let max = 0
  for (const it of items) {
    if (it.x === undefined || it.y === undefined || it.x < 0 || it.y < 0) continue
    const [, h] = dims(it.size, phone)
    max = Math.max(max, it.y + h)
  }
  return max
}

/** Resolves desktop horizontal row count: 4–8 when fixed, adaptive even rows (6/4, or 8/6/4 when minRows > 6) by height when 0, or BAND_ROWS (6) when omitted. */
export function resolveBandRows(configured: number | undefined, availH: number, gap: number, minRows = 0): number {
  if (configured === undefined) return BAND_ROWS
  if (configured >= BAND_ROWS_MIN && configured <= BAND_ROWS_MAX) return configured
  const innerH = availH - MARGIN.top - MARGIN.bottom
  const candidates = minRows > BAND_ROWS ? ADAPTIVE_EVEN_ROWS_EXTENDED : ADAPTIVE_EVEN_ROWS
  for (const r of candidates) {
    if (r * CELL_TARGET_ADAPTIVE + (r - 1) * gap <= innerH) return r
  }
  return BAND_ROWS_MIN
}

/**
 * The height under which the minimum desktop-horizontal row count no longer
 * fits between the top bar and the bottom margin, so the vertical flow is
 * shown instead of the horizontal one.
 */
export function horizontalMinHeight(gap: number, configuredRows?: number): number {
  const rows =
    configuredRows === undefined
      ? BAND_ROWS
      : configuredRows === 0
        ? BAND_ROWS_MIN
        : Math.min(BAND_ROWS_MAX, Math.max(BAND_ROWS_MIN, configuredRows))
  return MARGIN.top + TOPBAR_BLOCK + MARGIN.bottom + rows * CELL_MIN_DESKTOP + (rows - 1) * gap
}

export interface LayoutChoice {
  id: LayoutId
  /** True when the horizontal flow was asked for but the window is too short, and the vertical one is shown instead. */
  forced: boolean
}

/**
 * Which layout the screen shows.
 *  - A phone follows how it is held: upright phone-vertical, sideways phone-horizontal.
 *  - A tablet follows how it is held: desktop-horizontal or desktop-vertical.
 *  - A desktop follows the theme's flow, except that a window too short for
 *    the horizontal flow gets the vertical one.
 * `gap` is the gap setting: the smallest cell is a width too.
 */
export function chooseLayout(cls: DeviceClass, orientation: Orientation, flow: Flow, height: number, gap: number, configuredRows?: number): LayoutChoice {
  if (cls === 'phone') return { id: orientation === 'landscape' ? 'phone-horizontal' : 'phone-vertical', forced: false }
  if (cls === 'tablet') return { id: orientation === 'landscape' ? 'desktop-horizontal' : 'desktop-vertical', forced: false }
  if (flow === 'horizontal' && height >= horizontalMinHeight(gap, configuredRows)) return { id: 'desktop-horizontal', forced: false }
  return { id: 'desktop-vertical', forced: flow === 'horizontal' }
}

const clamp = (v: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, v))

/**
 * The cell that makes a board `cols` columns wide fill `width` exactly. Above
 * `min` it is that size, capped at CELL_MAX; below it the cell keeps shrinking,
 * because a vertical board has nowhere to scroll sideways, but not past
 * CELL_HARD_MIN.
 */
function fitCell(width: number, cols: number, gap: number, min: number): number {
  const fit = (width - (cols - 1) * gap) / cols
  if (fit >= min) return Math.min(fit, CELL_MAX)
  return Math.max(CELL_HARD_MIN, fit)
}

export const PHONE_GAP_FACTOR = 0.75

/** The gap between cells; the phone uses 0.75 times the setting. */
export function effectiveGap(cls: DeviceClass, gap: number): number {
  return tierFor(cls) === 'phone' ? gap * PHONE_GAP_FACTOR : gap
}

export interface Viewport {
  width: number
  height: number
}

/** What sits between the edges of the home screen and the board. */
export interface BoardFrame {
  /** The top bar or the edit strip above the board. */
  top: number
  bottom: number
}
export const NO_FRAME: BoardFrame = { top: 0, bottom: 0 }

export interface BoardMetrics {
  id: LayoutId
  cls: DeviceClass
  device: Device
  flow: Flow
  cols: number
  /** Rows per band; 0 when the flow is vertical. */
  bandRows: number
  cell: number
  gap: number
  /** Width of one band: cols cells and cols-1 gaps. */
  bandWidth: number
  /** Space around the board inside the home screen. */
  padTop: number
  padLeft: number
  padRight: number
  padBottom: number
  /** Extra vertical offset above .scroll-wrap on tall desktop-horizontal screens (0 otherwise). */
  boardLead: number
}

export interface MetricsInput {
  cls: DeviceClass
  /** The layout on screen. */
  id: LayoutId
  /** The box the home screen has: the viewport without the safe areas. */
  vp: Viewport
  /** The gap setting. */
  gap: number
  /** Horizontal row count preference: 0 = adaptive (6/4, or 8/6/4 when minBandRows > 6), 4–8 = fixed, undefined = default 6. */
  bandRows?: number
  /** Minimum row count needed to keep existing pinned items in bounds (used when bandRows is adaptive). */
  minBandRows?: number
  frame?: BoardFrame
}

/**
 * Cell size and margins for a layout on a screen.
 *  - desktop-horizontal: (height - 60 - 20 - 40 - 5 gap) / 6, 76–112. The
 *    cell is fixed by the height; a narrow window scrolls the board sideways.
 *  - desktop-vertical: (width - 64 - 11 gap) / 12, 76–112; at the cap the board
 *    is centred. On a tablet held upright: 8 columns, the same margins.
 *  - phone-vertical: (width - 32 - 3 g) / 4 with g = 0.75 gap, 60–112; at the
 *    cap the board is centred.
 *  - phone-horizontal: the smaller of what the height allows for 4 rows
 *    (14 above and below) and what the width allows for 8 columns (16 each
 *    side), 60–112; the first band is centred in the width and the board
 *    scrolls sideways.
 * A panel docked beside the home screen does not change any of this: the board
 * keeps its size and the narrower area scrolls it.
 */
export function boardMetrics({ cls, id, vp, gap: setting, bandRows: configuredRows, minBandRows = 0, frame = NO_FRAME }: MetricsInput): BoardMetrics {
  const device = tierFor(cls)
  const gap = effectiveGap(cls, setting)
  const width = Math.max(0, vp.width)
  const height = Math.max(0, vp.height - frame.top - frame.bottom)
  let cols: number
  let bandRows = 0
  let cell: number
  let padTop: number
  let padBottom: number
  let side: number
  let boardLead = 0
  switch (id) {
    case 'desktop-horizontal': {
      cols = DESKTOP_COLS
      bandRows = resolveBandRows(configuredRows, height, gap, minBandRows)
      padTop = MARGIN.top
      padBottom = MARGIN.bottom
      side = MARGIN.side
      cell = clamp((height - padTop - padBottom - (bandRows - 1) * gap) / bandRows, CELL_MIN_DESKTOP, CELL_MAX)
      const innerH = height - padTop - padBottom
      const boardHeight = bandRows * cell + (bandRows - 1) * gap
      boardLead = Math.round(Math.max(0, innerH - boardHeight) * 0.4)
      break
    }
    case 'desktop-vertical':
      cols = cls === 'tablet' ? TABLET_COLS : DESKTOP_COLS
      padTop = MARGIN.top
      padBottom = MARGIN.bottom
      side = MARGIN.side
      cell = fitCell(width - 2 * side, cols, gap, CELL_MIN_DESKTOP)
      break
    case 'phone-horizontal': {
      cols = LANDSCAPE_COLS
      bandRows = LANDSCAPE_ROWS
      side = PHONE_MARGIN.side
      cell = clamp(
        Math.min(
          (height - PHONE_MARGIN.top * 2 - (LANDSCAPE_ROWS - 1) * gap) / LANDSCAPE_ROWS,
          (width - 2 * side - (LANDSCAPE_COLS - 1) * gap) / LANDSCAPE_COLS,
        ),
        CELL_MIN_PHONE,
        CELL_MAX,
      )
      // Centre the 4 rows vertically in the available height so top and bottom
      // spacing stay identical even when width or CELL_MAX limits the cell size.
      const boardHeight = LANDSCAPE_ROWS * cell + (LANDSCAPE_ROWS - 1) * gap
      const vPad = Math.max(PHONE_MARGIN.top, (height - boardHeight) / 2)
      padTop = vPad
      padBottom = vPad
      break
    }
    default:
      cols = PHONE_COLS
      padTop = PHONE_MARGIN.top
      padBottom = PHONE_MARGIN.top
      side = PHONE_MARGIN.side
      cell = fitCell(width - 2 * side, cols, gap, CELL_MIN_PHONE)
  }
  const bandWidth = cols * cell + (cols - 1) * gap
  // The horizontal desktop board starts at the left margin and scrolls from
  // there; every other board is centred once it stops growing, the sideways
  // phone board included (its first band sits in the middle of the width).
  const inset = id === 'desktop-horizontal' ? side : Math.max(side, (width - bandWidth) / 2)
  const flow: Flow = bandRows > 0 ? 'horizontal' : 'vertical'
  return { id, cls, device, flow, cols, bandRows, cell, gap, bandWidth, padTop, padLeft: inset, padRight: inset, padBottom, boardLead }
}

export interface Rect {
  left: number
  top: number
  width: number
  height: number
}

/** Pixel rectangle of a placement relative to the board's top-left corner. */
export function placementRect(p: Placement, m: Pick<BoardMetrics, 'cell' | 'gap'>): Rect {
  const step = m.cell + m.gap
  return {
    left: p.x * step,
    top: p.y * step,
    width: p.w * m.cell + (p.w - 1) * m.gap,
    height: p.h * m.cell + (p.h - 1) * m.gap,
  }
}

/** Size of the grid in cells: the furthest right and bottom edges of all placements. */
export function gridExtent(placements: readonly Placement[]): { cols: number; rows: number } {
  let cols = 0
  let rows = 0
  for (const p of placements) {
    cols = Math.max(cols, p.x + p.w)
    rows = Math.max(rows, p.y + p.h)
  }
  return { cols, rows }
}
