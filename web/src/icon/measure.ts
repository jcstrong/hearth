// Pure pixel maths for icon normalization (batch plan B8 / D8). The DOM part
// lives in useIconMetrics.ts; everything here works on plain pixel arrays so
// the tests run in node.
//
// Rules: the icon is drawn on a 64×64 canvas; the bounding box of pixels with
// alpha > 24 gives the content frame; the content is scaled so its larger
// side fills 80% of the box, the scale clamped to 0.6–1.6; a mean relative
// luminance (alpha > 128) below 0.12 marks a dark logo; opaque pixels
// covering at least 90% of the canvas mark a tile, a picture that paints its
// own background.

export interface IconMetrics {
  /** no visible content: nothing to normalize */
  empty: boolean
  /** content scale, clamped to 0.6–1.6; 1 when there is nothing to do */
  scale: number
  /** content centre as a fraction of the canvas (0–1) */
  cx: number
  cy: number
  /** mean relative luminance of opaque pixels below 0.12 */
  dark: boolean
  /** opaque pixels cover the canvas: the picture paints its own background */
  tile: boolean
}

/** Inclusive bounding box in pixel coordinates. */
export interface BBox {
  x0: number
  y0: number
  x1: number
  y1: number
}

export const CANVAS_SIZE = 64
const CONTENT_TARGET = 0.8
export const MIN_SCALE = 0.6
export const MAX_SCALE = 1.6
export const DARK_LOGO_LUMINANCE = 0.12
/** share of the canvas that opaque pixels must cover for the picture to be a tile */
export const TILE_COVERAGE = 0.9

/** Bounding box of pixels with alpha above the threshold. */
export function boundingBox(
  pixels: Uint8ClampedArray,
  w: number,
  h: number,
  alphaThreshold = 24,
): BBox | null {
  let minX = w
  let minY = h
  let maxX = -1
  let maxY = -1
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      if (pixels[(y * w + x) * 4 + 3] > alphaThreshold) {
        if (x < minX) minX = x
        if (x > maxX) maxX = x
        if (y < minY) minY = y
        if (y > maxY) maxY = y
      }
    }
  }
  if (maxX < 0) return null
  return { x0: minX, y0: minY, x1: maxX, y1: maxY }
}

/** WCAG relative luminance of one sRGB pixel (0–1 per channel). */
export function relativeLuminance(r: number, g: number, b: number): number {
  return 0.2126 * linearize(r) + 0.7152 * linearize(g) + 0.0722 * linearize(b)
}

function linearize(v: number): number {
  const c = v / 255
  return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4)
}

/** Mean relative luminance over pixels with alpha above the threshold; null when there are none. */
export function meanLuminance(
  pixels: Uint8ClampedArray,
  w: number,
  h: number,
  alphaThreshold = 128,
): number | null {
  let sum = 0
  let n = 0
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      const i = (y * w + x) * 4
      if (pixels[i + 3] > alphaThreshold) {
        sum += relativeLuminance(pixels[i], pixels[i + 1], pixels[i + 2])
        n++
      }
    }
  }
  return n > 0 ? sum / n : null
}

/** Share of the canvas covered by pixels with alpha above the threshold. */
export function opaqueCoverage(
  pixels: Uint8ClampedArray,
  w: number,
  h: number,
  alphaThreshold = 128,
): number {
  let n = 0
  for (let y = 0; y < h; y++) {
    for (let x = 0; x < w; x++) {
      if (pixels[(y * w + x) * 4 + 3] > alphaThreshold) n++
    }
  }
  return n / (w * h)
}

/** Measures drawn pixels and derives the normalization metrics. */
export function measureIcon(pixels: Uint8ClampedArray, w: number, h: number): IconMetrics {
  const lum = meanLuminance(pixels, w, h)
  const dark = lum !== null && lum < DARK_LOGO_LUMINANCE
  const tile = opaqueCoverage(pixels, w, h) >= TILE_COVERAGE
  const box = boundingBox(pixels, w, h)
  if (!box) return { empty: true, scale: 1, cx: 0.5, cy: 0.5, dark, tile }
  const fw = (box.x1 - box.x0 + 1) / w
  const fh = (box.y1 - box.y0 + 1) / h
  const fill = Math.max(fw, fh)
  const scale = Math.min(MAX_SCALE, Math.max(MIN_SCALE, CONTENT_TARGET / fill))
  const cx = (box.x0 + box.x1 + 1) / 2 / w
  const cy = (box.y0 + box.y1 + 1) / 2 / h
  return { empty: false, scale, cx, cy, dark, tile }
}

/**
 * The CSS transform that centers and scales the content inside its box:
 * `translate(X%, Y%) scale(s)` with transform-origin at the element center
 * (translate percentages refer to the unscaled box, so X = (0.5 − cx)·s·100).
 * Undefined when there is nothing to do.
 */
export function metricsTransform(m: IconMetrics | null): string | undefined {
  if (!m || m.empty || (m.scale === 1 && m.cx === 0.5 && m.cy === 0.5)) return undefined
  const dx = (0.5 - m.cx) * m.scale * 100
  const dy = (0.5 - m.cy) * m.scale * 100
  return `translate(${dx.toFixed(2)}%, ${dy.toFixed(2)}%) scale(${m.scale.toFixed(4)})`
}
