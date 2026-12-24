import { t } from '../i18n'
import { placementRect } from '../grid/metrics'
import { dims } from '../grid/sizes'
import type {
  CropCorners,
  CropEdgeScheme,
  CropEdges,
  CropEngine,
  CropEngineOverrides,
  CropEngineRect,
  CropFillMode,
  CropSchemes,
  WidgetCrop,
  WidgetEmbed,
  WidgetSize,
} from './types'

// Geometry of a cropped page: how a selection of a page fills a card, and
// the rectangles the picker draws while the user chooses one. Pure functions;
// CropFrame and Picker do the DOM.

export interface Point {
  x: number
  y: number
}
export interface Rect {
  x: number
  y: number
  w: number
  h: number
}
/** What a selection has to stay inside: the reference viewport the picker shows the page at. */
export interface Bounds {
  width: number
  height: number
}

/** Height of the strip under a cropped page that says which app it is and when it last loaded. */
export const TIME_STRIP = 16
/**
 * How tall the page is that a crop is chosen on, whatever its width: tall
 * enough for a whole phone page, so nothing scrolls while a selection is drawn.
 */
export const PICKER_PAGE_HEIGHT = 860
/** The widths the picker offers for the page; any other in the server's range can be typed. */
export const REF_WIDTHS: readonly number[] = [390, 430, 768, 1024]
/** The heights the picker offers for framing content further down a tall page. */
export const REF_HEIGHTS: readonly number[] = [860, 1600, 3200, 6400]
/** The reference viewport the server accepts: 200–4096 wide, 200–8192 tall. */
export const REF_WIDTH_RANGE = { min: 200, max: 4096 } as const
export const REF_HEIGHT_RANGE = { min: 200, max: 8192 } as const
/** The smallest selection the picker draws. The server takes 20, so a selection never has to be refused. */
export const MIN_SELECT = { w: 60, h: 40 } as const

const clamp = (v: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, v))

/** Clamps a page reference height into the server's accepted range as an integer. */
export const clampRefHeight = (h: number): number => clamp(Math.round(h), REF_HEIGHT_RANGE.min, REF_HEIGHT_RANGE.max)

/** Grows the picker's reference page height by `step` (one default page height by default), capped at the server maximum. */
export const expandRefHeight = (current: number, step: number = PICKER_PAGE_HEIGHT): number =>
  clampRefHeight(current + Math.max(1, step))

/** Smallest reference height that still holds `rect` and is at least `floor` (default 860px). */
export const trimRefHeight = (rect: Pick<Rect, 'y' | 'h'>, floor: number = PICKER_PAGE_HEIGHT): number =>
  clampRefHeight(Math.max(floor, Math.ceil(rect.y + rect.h)))

/**
 * The box a card of `size` fills on a board drawn with `cell` and `gap`,
 * inside the tile's 1px border: what an embedded page has to itself. On a
 * phone an xl card is an l card.
 */
export function cardBox(size: WidgetSize, cell: number, gap: number, phone: boolean): { width: number; height: number } {
  const [w, h] = dims(size, phone)
  const r = placementRect({ key: '', x: 0, y: 0, w, h }, { cell, gap })
  return { width: r.width - 2, height: r.height - 2 }
}

/** Height ÷ width of a card's page area, the card without its time strip: the ratio a selection has to have to fill it. */
export function cardRatio(card: { width: number; height: number }): number {
  return (card.height - TIME_STRIP) / card.width
}

// ---- how a selection fills a card ----

export interface CropFit {
  /** Page pixels → card pixels. */
  k: number
  /** Where the page's top-left corner lands, in card pixels. */
  tx: number
  ty: number
}

/**
 * How the page is placed for `crop` to cover the page area of a card: the
 * larger of the two scales that fit one axis, so the selection always fills
 * the card and never leaves a band. The area's height is the card's without
 * the time strip. A selection wider than the area (the card has another ratio
 * on another device) loses what runs past its right and bottom edge.
 */
export function cropFit(area: { width: number; height: number }, crop: Pick<Rect, 'x' | 'y' | 'w' | 'h'>): CropFit {
  const k = Math.max(area.width / crop.w, area.height / crop.h)
  return { k, tx: -crop.x * k, ty: -crop.y * k }
}

export interface CropContainFit extends CropFit {
  left: number
  top: number
  width: number
  height: number
}

/**
 * How a free-ratio selection is placed inside a card: scaled by the smaller axis
 * so the whole selection sits centred inside the card without clipping.
 */
export function cropContain(area: { width: number; height: number }, crop: Pick<Rect, 'x' | 'y' | 'w' | 'h'>): CropContainFit {
  const k = Math.min(area.width / crop.w, area.height / crop.h)
  const width = crop.w * k
  const height = crop.h * k
  return {
    k,
    left: (area.width - width) / 2,
    top: (area.height - height) / 2,
    width,
    height,
    tx: -crop.x * k,
    ty: -crop.y * k,
  }
}

/** The style of the frame that shows a crop, as CSS writes it. */
export interface FrameStyle {
  width: number
  height: number
  transformOrigin: string
  transform: string
}

const round3 = (v: number): number => Math.round(v * 1000) / 1000

/**
 * The style of the frame that shows `crop` of a page in a card. The page is
 * laid out at its reference viewport — the one the selection was drawn on, so
 * it breaks its lines in the same places — then moved and scaled as a whole,
 * from its top-left corner. `fit.k` keeps full floating-point precision so
 * large vertical offsets (e.g. y=6000) do not drift by several pixels.
 */
export function frameStyle(crop: Pick<WidgetCrop, 'ref_width' | 'ref_height'>, fit: CropFit): FrameStyle {
  return {
    width: crop.ref_width,
    height: crop.ref_height,
    transformOrigin: '0 0',
    transform: `translate(${round3(fit.tx)}px, ${round3(fit.ty)}px) scale(${fit.k})`,
  }
}

/** The scale of a page on a card: what one page pixel becomes on the card. */
export function displayScale(
  card: { width: number; height: number },
  crop: Pick<Rect, 'x' | 'y' | 'w' | 'h'>,
  fit: 'cover' | 'contain' = 'cover',
): number {
  const area = { width: card.width, height: card.height - TIME_STRIP }
  return fit === 'contain' ? cropContain(area, crop).k : cropFit(area, crop).k
}

/** The levels of the scale, as the samples propose: below 80% small, below 65% too small to read, above 130% blurry. */
export const SCALE_LEVELS = { tiny: 0.65, small: 0.8, large: 1.3 } as const
export type ScaleLevel = 'tiny' | 'small' | 'fine' | 'large'

export function scaleLevel(k: number): ScaleLevel {
  if (k < SCALE_LEVELS.tiny) return 'tiny'
  if (k < SCALE_LEVELS.small) return 'small'
  if (k > SCALE_LEVELS.large) return 'large'
  return 'fine'
}

const SCALE_TEXT: Record<ScaleLevel, string> = {
  get tiny() {
    return t('crop.scale.tiny')
  },
  get small() {
    return t('crop.scale.small')
  },
  get fine() {
    return t('crop.scale.fine')
  },
  get large() {
    return t('crop.scale.large')
  },
}

export const scaleText = (level: ScaleLevel): string => SCALE_TEXT[level]

// ---- the rectangles the picker draws ----

/**
 * A selection's size within `bounds`. At a ratio the width decides and the
 * height follows: the width is at least the minimum (and enough for the
 * height to reach the server's smallest), and at most what the page holds at
 * that ratio, whichever of its two edges is reached first. Without a ratio
 * the two are kept, each on its own.
 */
function sizeAt(w: number, h: number, ratio: number, bounds: Bounds): { w: number; h: number } {
  if (ratio <= 0) {
    return { w: clamp(w, Math.min(MIN_SELECT.w, bounds.width), bounds.width), h: clamp(h, Math.min(MIN_SELECT.h, bounds.height), bounds.height) }
  }
  const nw = clamp(w, Math.max(MIN_SELECT.w, 20 / ratio), Math.min(bounds.width, bounds.height / ratio))
  return { w: nw, h: nw * ratio }
}

/** The selection with its top-left corner moved onto the page; its size stays. */
function placeIn(rect: Rect, bounds: Bounds): Rect {
  return { ...rect, x: clamp(rect.x, 0, Math.max(0, bounds.width - rect.w)), y: clamp(rect.y, 0, Math.max(0, bounds.height - rect.h)) }
}

/** The selection as the picker keeps it: its size at the ratio, then on the page. */
export function constrainRect(rect: Rect, ratio: number, bounds: Bounds): Rect {
  return placeIn({ ...rect, ...sizeAt(rect.w, rect.h, ratio, bounds) }, bounds)
}

/** Where a new selection starts on a page: nine tenths of its width, centred, a little under the top. */
export function initialRect(ratio: number, bounds: Bounds): Rect {
  const w = Math.round(bounds.width * 0.9)
  return constrainRect({ x: (bounds.width - w) / 2, y: 118, w, h: ratio > 0 ? w * ratio : 230 }, ratio, bounds)
}

/**
 * The selection drawn from `start` to where the pointer is. At a ratio it
 * takes the smaller of the two dragged spans, so it stays inside what was
 * dragged; the corner the drag started from stays put when the pointer crosses it.
 */
export function drawRect(start: Point, pointer: Point, ratio: number, bounds: Bounds): Rect {
  const dx = Math.abs(pointer.x - start.x)
  const dy = Math.abs(pointer.y - start.y)
  const size = sizeAt(ratio > 0 ? Math.min(dx, dy / ratio) : dx, dy, ratio, bounds)
  return placeIn({ x: pointer.x < start.x ? start.x - size.w : start.x, y: pointer.y < start.y ? start.y - size.h : start.y, ...size }, bounds)
}

/** The selection moved by (dx, dy), stopped at the edges of the page. */
export function moveRect(rect: Rect, dx: number, dy: number, bounds: Bounds): Rect {
  return placeIn({ ...rect, x: rect.x + dx, y: rect.y + dy }, bounds)
}

export type Handle = 'nw' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w'
export const HANDLES: readonly Handle[] = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']

/**
 * The selection with `handle` brought to where the pointer is. The corner,
 * or the edge, across from the handle stays where it is. At a ratio the other
 * axis follows the one the pointer moved further, each span counted against
 * what the selection had there; a top or bottom handle only moves vertically,
 * so there the height decides.
 */
export function resizeRect(rect: Rect, handle: Handle, pointer: Point, ratio: number, bounds: Bounds): Rect {
  const west = handle.includes('w')
  const east = handle.includes('e')
  const north = handle.includes('n')
  const south = handle.includes('s')
  const ax = west ? rect.x + rect.w : rect.x
  const ay = north ? rect.y + rect.h : rect.y
  let w = west ? ax - pointer.x : east ? pointer.x - ax : rect.w
  let h = north ? ay - pointer.y : south ? pointer.y - ay : rect.h
  w = Math.max(w, 1)
  h = Math.max(h, 1)
  if (ratio > 0) {
    const verticalOnly = !west && !east
    const horizontalOnly = !north && !south
    if (verticalOnly || (!horizontalOnly && Math.abs(h - rect.h) * ratio >= Math.abs(w - rect.w))) w = h / ratio
    else h = w * ratio
  }
  const size = sizeAt(w, h, ratio, bounds)
  return placeIn({ x: west ? ax - size.w : ax, y: north ? ay - size.h : ay, ...size }, bounds)
}

/** The selection stretched to the full width of the page at its ratio, about its own middle line. */
export function fitWidth(rect: Rect, ratio: number, bounds: Bounds): Rect {
  const w = ratio > 0 ? Math.min(bounds.width, bounds.height / ratio) : bounds.width
  const h = ratio > 0 ? w * ratio : clamp(rect.h, 1, bounds.height)
  return placeIn({ x: 0, y: rect.y + rect.h / 2 - h / 2, w, h }, bounds)
}

/**
 * A selection drawn without its ratio, brought back to it: the width stays
 * and the height follows, the top-left corner stays.
 */
export function toRatio(rect: Rect, ratio: number, bounds: Bounds): Rect {
  return constrainRect({ ...rect, h: rect.w * ratio }, ratio, bounds)
}

// ---- what is stored ----

export interface CropFillOptions {
  fill?: CropFillMode
  edges?: CropEdges
  corners?: CropCorners
  schemes?: CropSchemes
}

function hasKeys(obj: Record<string, unknown> | undefined): boolean {
  return obj !== undefined && Object.values(obj).some((v) => v !== undefined)
}

function cleanScheme(s: CropEdgeScheme | undefined): CropEdgeScheme | undefined {
  if (!s || !hasKeys(s.edges)) return undefined
  return {
    edges: s.edges,
    ...(hasKeys(s.corners) ? { corners: s.corners } : null),
    ...(s.source ? { source: s.source } : null),
  }
}

function cleanSchemes(s: CropSchemes | undefined): CropSchemes | undefined {
  if (!s) return undefined
  const light = cleanScheme(s.light)
  const dark = cleanScheme(s.dark)
  if (!light && !dark) return undefined
  return {
    ...(light ? { light } : null),
    ...(dark ? { dark } : null),
  }
}

/**
 * The selection as it is stored, in integers. Each edge is rounded once, so
 * a selection on the page's edge stays on it.
 */
export function toCrop(
  rect: Rect,
  refWidth: number,
  fit: 'cover' | 'contain' = 'cover',
  fillOptions?: CropFillOptions,
  refHeight: number = PICKER_PAGE_HEIGHT,
): WidgetCrop {
  const x = Math.round(rect.x)
  const y = Math.round(rect.y)
  const fill = fit === 'contain' ? (fillOptions?.fill ?? 'edge') : undefined
  const schemes = fit === 'contain' && fill === 'edge' ? cleanSchemes(fillOptions?.schemes) : undefined
  const edges = !schemes && fit === 'contain' && fill === 'edge' && hasKeys(fillOptions?.edges) ? fillOptions?.edges : undefined
  const corners = !schemes && fit === 'contain' && fill === 'edge' && hasKeys(fillOptions?.corners) ? fillOptions?.corners : undefined
  return {
    ref_width: refWidth,
    ref_height: Math.round(refHeight),
    x,
    y,
    w: Math.max(1, Math.round(rect.x + rect.w) - x),
    h: Math.max(1, Math.round(rect.y + rect.h) - y),
    ...(fit === 'contain'
      ? { fit, fill, ...(schemes ? { schemes } : null), ...(edges ? { edges } : null), ...(corners ? { corners } : null) }
      : null),
  }
}

/** Whether a saved crop was framed in free-ratio mode rather than locked to the card ratio. */
export function isFreeCrop(crop: Pick<WidgetCrop, 'w' | 'h' | 'fit'> | null | undefined, lockedRatio: number): boolean {
  if (!crop || crop.w <= 0 || crop.h <= 0 || lockedRatio <= 0) return false
  if (crop.fit === 'contain') return true
  if (crop.fit === 'cover') return false
  return Math.abs(crop.h / crop.w / lockedRatio - 1) > 0.03
}

/** The selection a stored crop describes. */
export function fromCrop(crop: WidgetCrop): Rect {
  return { x: crop.x, y: crop.y, w: crop.w, h: crop.h }
}

/** Whether two selections cover the same piece of the page. */
export const sameRect = (a: Rect, b: Rect): boolean => a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h

/**
 * The crop a size of a page region shows: the one drawn for that size, else
 * the region's default; null without either.
 */
export function cropFor(embed: Pick<WidgetEmbed, 'crop' | 'crops'> | undefined, size: WidgetSize): WidgetCrop | null {
  return embed?.crops?.[size] ?? embed?.crop ?? null
}

// ---- per-browser-engine crop coordinates ----

export const CROP_ENGINES: readonly CropEngine[] = ['chromium', 'webkit', 'gecko']

/** Human-facing labels for browser layout engines; raw engine keys stay internal. */
export const CROP_ENGINE_LABEL: Record<CropEngine, string> = {
  webkit: 'Safari / iOS',
  chromium: 'Chrome / Edge',
  gecko: 'Firefox',
}

/**
 * Classifies the browser rendering engine into `webkit` (Safari and all iOS
 * browsers), `chromium` (Chrome, Edge, Arc, Brave, Opera, etc.) or `gecko`
 * (Firefox). Returns undefined when no UA is available.
 */
export function detectCropEngine(userAgent?: string): CropEngine | undefined {
  const ua = userAgent ?? (typeof navigator !== 'undefined' ? navigator.userAgent : '')
  if (!ua) return undefined
  // All iOS / iPadOS browsers (including CriOS, FxiOS, EdgiOS) render with WebKit.
  if (/iPhone|iPad|iPod/i.test(ua)) return 'webkit'
  if (/Firefox\//i.test(ua)) return 'gecko'
  if (/Chrome\/|Chromium\/|Edg\/|EdgA\/|OPR\//i.test(ua)) return 'chromium'
  if (/AppleWebKit\//i.test(ua)) return 'webkit'
  return undefined
}

/** Extracts the six layout-geometry fields from a crop or engine override. */
export function cropRectOf(crop: CropEngineRect): CropEngineRect {
  return {
    ref_width: crop.ref_width,
    ref_height: crop.ref_height,
    x: crop.x,
    y: crop.y,
    w: crop.w,
    h: crop.h,
  }
}

/**
 * Resolves the effective crop for `engine`: uses the engine's coordinate
 * override when present while keeping shared appearance fields (`fit`, `fill`,
 * `edges`, `corners`, `schemes`), falling back to the top-level crop otherwise.
 */
export function resolveCropForEngine(crop: WidgetCrop | null | undefined, engine?: CropEngine): WidgetCrop | null {
  if (!crop) return null
  const ov = engine ? crop.engines?.[engine] : undefined
  if (!ov) return crop
  return {
    ...crop,
    ref_width: ov.ref_width,
    ref_height: ov.ref_height,
    x: ov.x,
    y: ov.y,
    w: ov.w,
    h: ov.h,
  }
}

function cleanEngineOverrides(engines: CropEngineOverrides | undefined): CropEngineOverrides | undefined {
  if (!engines) return undefined
  const out: CropEngineOverrides = {}
  let count = 0
  for (const e of CROP_ENGINES) {
    const r = engines[e]
    if (r) {
      out[e] = cropRectOf(r)
      count++
    }
  }
  return count > 0 ? out : undefined
}

/** Other browser engines (besides `current`) that have coordinates stored on `crop`. */
export function otherAdaptedEngines(crop: WidgetCrop | null | undefined, current?: CropEngine): CropEngine[] {
  if (!crop) return []
  const out: CropEngine[] = []
  for (const e of CROP_ENGINES) {
    if (e === current) continue
    if (crop.engine === e || crop.engines?.[e] !== undefined) out.push(e)
  }
  return out
}

/**
 * True when editing `crop` in `current` involves another browser engine — either
 * the crop originated in another (or legacy unknown) engine, or another engine
 * already has a saved override. False for brand-new crops and single-engine edits.
 */
export function hasCrossEngineContext(crop: WidgetCrop | null | undefined, current?: CropEngine): boolean {
  if (!crop || !current) return false
  if (crop.engine !== current) return true
  return otherAdaptedEngines(crop, current).length > 0
}

/**
 * Whether `next` is a positional micro-adjustment of `base` (same reference
 * width, substantial overlap >= 25% of the smaller box, and center displacement
 * within the selection's own size) rather than re-framing a different part of
 * the page.
 */
export function isCropRefinement(base: CropEngineRect, next: CropEngineRect): boolean {
  if (base.ref_width !== next.ref_width) return false
  const ix = Math.max(0, Math.min(base.x + base.w, next.x + next.w) - Math.max(base.x, next.x))
  const iy = Math.max(0, Math.min(base.y + base.h, next.y + next.h) - Math.max(base.y, next.y))
  const inter = ix * iy
  if (inter <= 0) return false
  const minArea = Math.min(base.w * base.h, next.w * next.h)
  if (minArea <= 0 || inter / minArea < 0.25) return false
  const dx = Math.abs(next.x + next.w / 2 - (base.x + base.w / 2))
  const dy = Math.abs(next.y + next.h / 2 - (base.y + base.h / 2))
  return dx <= Math.max(base.w, next.w) && dy <= Math.max(base.h, next.h)
}

export type CropSaveScope = 'engine' | 'all'

/**
 * Merges a newly framed `draft` with an optional previously saved crop for
 * `engine`.
 *  - New crop (`!prev`) or `scope === 'all'`: writes top-level coordinates with
 *    `engine` recorded as source and clears any stale per-engine overrides.
 *  - `scope === 'engine'` on an existing crop: updates only `engine`'s
 *    coordinates (top-level when `prev.engine === engine`, else `engines[engine]`)
 *    while preserving other engines' coordinates and applying shared appearance
 *    settings (`fit`, `fill`, `edges`, `corners`, `schemes`) from `draft`.
 */
export function mergeCropForEngine(
  prev: WidgetCrop | null | undefined,
  draft: WidgetCrop,
  engine?: CropEngine,
  scope: CropSaveScope = 'all',
): WidgetCrop {
  const { engine: ignoredEngine, engines: ignoredEngines, ...cleanDraft } = draft
  void ignoredEngine
  void ignoredEngines

  if (!engine) return cleanDraft
  if (!prev || scope === 'all') {
    return { ...cleanDraft, engine }
  }

  const existing = cleanEngineOverrides(prev.engines)
  if (prev.engine === engine) {
    let others: CropEngineOverrides | undefined
    if (existing) {
      const rest = { ...existing }
      delete rest[engine]
      others = cleanEngineOverrides(rest)
    }
    return {
      ...cleanDraft,
      engine,
      ...(others ? { engines: others } : null),
    }
  }

  const nextEngines: CropEngineOverrides = {
    ...(existing ?? {}),
    [engine]: cropRectOf(cleanDraft),
  }
  return {
    ...cleanDraft,
    ref_width: prev.ref_width,
    ref_height: prev.ref_height,
    x: prev.x,
    y: prev.y,
    w: prev.w,
    h: prev.h,
    ...(prev.engine ? { engine: prev.engine } : null),
    engines: nextEngines,
  }
}

function rectProblem(r: CropEngineRect): 'viewport' | 'small' | 'outside' | null {
  if (
    r.ref_width < REF_WIDTH_RANGE.min ||
    r.ref_width > REF_WIDTH_RANGE.max ||
    r.ref_height < REF_HEIGHT_RANGE.min ||
    r.ref_height > REF_HEIGHT_RANGE.max
  ) {
    return 'viewport'
  }
  if (r.x < 0 || r.y < 0 || r.w < 20 || r.h < 20) return 'small'
  if (r.x + r.w > r.ref_width + 1 || r.y + r.h > r.ref_height + 1) return 'outside'
  return null
}

/**
 * Why the server refuses a crop, or null: its reference viewport is out of
 * range, it is too small, it runs past the viewport (the server allows one
 * pixel there), or an engine key is unknown.
 */
export function cropProblem(crop: WidgetCrop): 'viewport' | 'small' | 'outside' | 'engine' | null {
  const top = rectProblem(crop)
  if (top) return top
  if (crop.engine !== undefined && !CROP_ENGINES.includes(crop.engine)) return 'engine'
  if (crop.engines) {
    for (const [k, v] of Object.entries(crop.engines)) {
      if (v === undefined) continue
      if (!CROP_ENGINES.includes(k as CropEngine)) return 'engine'
      const p = rectProblem(v)
      if (p) return p
    }
  }
  return null
}

// ---- pointer and page coordinates ----

/** Where the canvas lies on screen and how wide it is drawn; the page inside it is `pageWidth` wide. */
export interface CanvasBox {
  left: number
  top: number
  width: number
}

/**
 * A pointer position on screen, in page coordinates. The canvas shows the
 * page one to one; should it ever be drawn scaled, the position follows.
 */
export function clientToPage(client: Point, canvas: CanvasBox, pageWidth: number): Point {
  const scale = canvas.width / pageWidth
  return { x: (client.x - canvas.left) / scale, y: (client.y - canvas.top) / scale }
}

/** A page position as it lies on screen. */
export function pageToClient(page: Point, canvas: CanvasBox, pageWidth: number): Point {
  const scale = canvas.width / pageWidth
  return { x: page.x * scale + canvas.left, y: page.y * scale + canvas.top }
}

// ---- what the picker and the frame say ----

/** "350 × 162" for a selection or a card; fractions of a pixel are dropped. */
export function sizeText(width: number, height: number): string {
  return `${Math.round(width)} × ${Math.round(height)}`
}

/** How long ago a frame last loaded on this device. */
export function agoText(at: number | undefined, now: number): string {
  if (at === undefined) return t('crop.ago.never')
  const past = now - at
  if (past < 60_000) return t('crop.ago.justNow')
  if (past < 3_600_000) return t('crop.ago.minutes', { count: Math.floor(past / 60_000) })
  if (past < 86_400_000) return t('crop.ago.hours', { count: Math.floor(past / 3_600_000) })
  return t('crop.ago.days', { count: Math.floor(past / 86_400_000) })
}
