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
 * Uniform scale factor fitting `box` without magnifying above 1:1, or null
 * when the container has not been measured yet (width or height <= 0).
 */
export function canvasScale(size: WidgetSize, box: BoxSize): number | null {
  if (!Number.isFinite(box.width) || !Number.isFinite(box.height) || box.width <= 0 || box.height <= 0) {
    return null
  }
  const c = LOGICAL_CANVAS[size]
  return Math.min(1, box.width / c.w, box.height / c.h)
}

/**
 * Inline iframe style placing the logical canvas at the top-left corner when
 * the container is smaller than the logical canvas (`k < 1`), expanding the
 * internal layout viewport (`box / k`) so it scales down to fill `box` with
 * zero clipping. Returns null when unmeasured or when `box` is at least the
 * logical canvas size (`k >= 1`), letting CSS `width: 100%; height: 100%`
 * render natively at 1:1.
 */
export function canvasFrameStyle(size: WidgetSize, box: BoxSize): CSSProperties | null {
  const k = canvasScale(size, box)
  if (k === null || k >= 1) return null
  return {
    width: `${box.width / k}px`,
    height: `${box.height / k}px`,
    right: 'auto',
    bottom: 'auto',
    transform: `scale(${k})`,
    transformOrigin: '0 0',
  }
}
