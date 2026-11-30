import { useLayoutEffect, useRef, useState, useSyncExternalStore, type RefObject } from 'react'
import type { BoardMetrics } from '../grid/metrics'

// What the board publishes about itself so other components can position
// things against it: the context menu and preview (B6), drag and drop (B7).
// Board.tsx is the only writer.

/**
 * Space above the board inside the scroll content, so outlines and the hover
 * lift of the top row are not clipped by the scroller. The scroller is pulled
 * up by the same amount, so the board still sits exactly one topbar gap below
 * the topbar.
 */
export const TOP_BLEED = 8

export interface BoardGeometry {
  /** Cell edge in px. */
  cell: number
  /** Gap between cells in px (already 0.75 times the setting on a phone). */
  gap: number
  cols: number
  /** Rows per band; 0 for the vertical flow. */
  bandRows: number
  /** Where the board's top-left corner is inside the scrolled content of `scroller`. */
  originLeft: number
  originTop: number
  /**
   * The element the board scrolls in. For a pointer at (clientX, clientY) the
   * board-relative position is
   *   x = clientX - rect.left + scroller.scrollLeft - originLeft
   *   y = clientY - rect.top  + scroller.scrollTop  - originTop
   * with rect = scroller.getBoundingClientRect(). In the vertical flow the
   * page scrolls, not this element: its rect moves with the page and
   * scrollLeft / scrollTop stay 0, so the same formula holds.
   * Null while no board is mounted.
   */
  scroller: HTMLElement | null
}

export const EMPTY_GEOMETRY: BoardGeometry = {
  cell: 0,
  gap: 0,
  cols: 0,
  bandRows: 0,
  originLeft: 0,
  originTop: 0,
  scroller: null,
}

let current: BoardGeometry = EMPTY_GEOMETRY
const listeners = new Set<() => void>()

function same(a: BoardGeometry, b: BoardGeometry): boolean {
  return (
    a.cell === b.cell &&
    a.gap === b.gap &&
    a.cols === b.cols &&
    a.bandRows === b.bandRows &&
    a.originLeft === b.originLeft &&
    a.originTop === b.originTop &&
    a.scroller === b.scroller
  )
}

export function getBoardGeometry(): BoardGeometry {
  return current
}

/** Replaces the published geometry; a value equal to the current one is ignored. */
export function setBoardGeometry(g: BoardGeometry): void {
  if (same(current, g)) return
  current = g
  for (const l of [...listeners]) l()
}

function subscribe(l: () => void): () => void {
  listeners.add(l)
  return () => {
    listeners.delete(l)
  }
}

/** The board's geometry; all zeros and a null scroller while it is not mounted. */
export function useBoardGeometry(): BoardGeometry {
  return useSyncExternalStore(subscribe, getBoardGeometry)
}

// ---- viewport ----

function subscribeResize(l: () => void): () => void {
  window.addEventListener('resize', l)
  return () => window.removeEventListener('resize', l)
}

/** Width the page can use (without a classic scrollbar). Re-renders on resize. */
export function useViewportWidth(): number {
  return useSyncExternalStore(subscribeResize, () => document.documentElement.clientWidth)
}

export function useViewportHeight(): number {
  return useSyncExternalStore(subscribeResize, () => window.innerHeight)
}

/**
 * The content box of an element — its box without the safe areas the
 * stylesheet pads it with. The first render, before the element can be
 * measured, answers the viewport, so the board is never sized from a zero;
 * a layout effect then measures before the first paint, and again whenever the
 * element changes size (a rotation moves the safe areas without a resize of
 * the viewport).
 */
export function useContentBox(ref: RefObject<HTMLElement | null>): { width: number; height: number } {
  const [box, setBox] = useState(() => measure(ref.current) ?? { width: document.documentElement.clientWidth, height: window.innerHeight })
  const last = useRef(box)
  last.current = box
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const update = () => {
      const next = measure(el)
      if (next && (next.width !== last.current.width || next.height !== last.current.height)) setBox(next)
    }
    update()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(update)
    ro.observe(el)
    return () => ro.disconnect()
  }, [ref])
  return box
}

function measure(el: HTMLElement | null): { width: number; height: number } | null {
  if (!el) return null
  const cs = getComputedStyle(el)
  const px = (v: string) => (v.endsWith('px') ? parseFloat(v) : 0)
  return {
    width: el.clientWidth - px(cs.paddingLeft) - px(cs.paddingRight),
    height: el.clientHeight - px(cs.paddingTop) - px(cs.paddingBottom),
  }
}

// ---- sizes ----

export interface BoardSize {
  cols: number
  rows: number
  /** Board size in px. */
  width: number
  height: number
}

/**
 * Size of the board for a packing extent (cells). Horizontal flow: always
 * `bandRows` rows, and at least one band wide so the screen is filled; the
 * width grows with the content. Vertical flow: always `cols` wide, as tall as
 * the content (at least one row).
 */
export function boardSize(
  m: Pick<BoardMetrics, 'cell' | 'gap' | 'cols' | 'bandRows'>,
  extent: { cols: number; rows: number },
): BoardSize {
  const horizontal = m.bandRows > 0
  const cols = horizontal ? Math.max(extent.cols, m.cols) : m.cols
  const rows = horizontal ? m.bandRows : Math.max(extent.rows, 1)
  return {
    cols,
    rows,
    width: cols * m.cell + (cols - 1) * m.gap,
    height: rows * m.cell + (rows - 1) * m.gap,
  }
}

/** Size of the scroll content: the board plus the page margins around it. */
export function canvasSize(
  m: Pick<BoardMetrics, 'padLeft' | 'padRight' | 'padBottom'>,
  board: Pick<BoardSize, 'width' | 'height'>,
): { width: number; height: number } {
  return {
    width: m.padLeft + board.width + m.padRight,
    height: TOP_BLEED + board.height + m.padBottom,
  }
}
