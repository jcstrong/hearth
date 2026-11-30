import type { CSSProperties } from 'react'
import type { WidgetDecl, WidgetSize } from './types'

/** Logical canvas size (in CSS pixels) that free-form widget pages are designed for. */
export const LOGICAL_CANVAS: Record<WidgetSize, { readonly w: number; readonly h: number }> = {
  s: { w: 212, h: 212 },
  m: { w: 436, h: 212 },
  l: { w: 436, h: 436 },
  xl: { w: 884, h: 436 },
}

export interface BoxSize {
  width: number
  height: number
}

/**
 * Only non-builtin `source === 'page'` declarations scale from a fixed logical
 * canvas; templates and builtin pages fill their container at 100%.
 */
export function usesLogicalCanvas(decl: Pick<WidgetDecl, 'source' | 'page'>): boolean {
  return decl.source === 'page' && (decl.page?.hosting as string | undefined) !== 'builtin'
}

/**
 * Uniform scale factor covering `box` from the size's logical canvas, or null
 * when the container has not been measured yet (width or height <= 0).
 */
export function canvasScale(size: WidgetSize, box: BoxSize): number | null {
  if (!Number.isFinite(box.width) || !Number.isFinite(box.height) || box.width <= 0 || box.height <= 0) {
    return null
  }
  const c = LOGICAL_CANVAS[size]
  return Math.max(box.width / c.w, box.height / c.h)
}

/**
 * Inline iframe style placing the logical canvas at the top-left corner and
 * scaling it uniformly so it covers the outer `.wf` container (which clips
 * any overflow). Returns null when scaling cannot be computed yet.
 */
export function canvasFrameStyle(size: WidgetSize, box: BoxSize): CSSProperties | null {
  const k = canvasScale(size, box)
  if (k === null) return null
  const c = LOGICAL_CANVAS[size]
  return {
    width: `${c.w}px`,
    height: `${c.h}px`,
    right: 'auto',
    bottom: 'auto',
    transform: `scale(${k})`,
    transformOrigin: '0 0',
  }
}
