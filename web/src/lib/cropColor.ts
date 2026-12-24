import { t } from '../i18n'
import type { CropContainFit, Rect } from './crop'
import type {
  CropColorMode,
  CropColorStop,
  CropCorners,
  CropEdge,
  CropEdgeScheme,
  CropEdges,
  CropFillMode,
  CropSchemes,
  WidgetCrop,
} from './types'

// Edge-colour sampling and margin-band layout for free-ratio crops.
// Pure DOM/CSS colour composition: works on any same-origin or srcDoc iframe
// document without screenshots or external libraries.

export type EdgeSide = 'n' | 's' | 'w' | 'e'
export type CornerKey = 'nw' | 'ne' | 'sw' | 'se'

export const EDGE_SIDES: readonly EdgeSide[] = ['n', 's', 'w', 'e']

export const EDGE_LABEL: Record<EdgeSide, string> = {
  get n() {
    return t('crop.edge.n')
  },
  get s() {
    return t('crop.edge.s')
  },
  get w() {
    return t('crop.edge.w')
  },
  get e() {
    return t('crop.edge.e')
  },
}

interface RGBA {
  r: number
  g: number
  b: number
  a: number
  unknown?: boolean
}

interface LinearGradientSpec {
  repeat: boolean
  dir: string | null
  deg: number | null
  stops: { c: RGBA; pos: { v: number; px: boolean } | null }[]
}

export interface BandRect {
  key: string
  left: string
  top: string
  width: string
  height: string
  background: string
}

let colorCtx: CanvasRenderingContext2D | null | undefined
let measureCtx: CanvasRenderingContext2D | null | undefined

function getColorCtx(): CanvasRenderingContext2D | null {
  if (colorCtx !== undefined) return colorCtx
  if (typeof document === 'undefined') {
    colorCtx = null
    return null
  }
  const cv = document.createElement('canvas')
  cv.width = 1
  cv.height = 1
  colorCtx = cv.getContext('2d', { willReadFrequently: true })
  return colorCtx
}

function getMeasureCtx(): CanvasRenderingContext2D | null {
  if (measureCtx !== undefined) return measureCtx
  if (typeof document === 'undefined') {
    measureCtx = null
    return null
  }
  measureCtx = document.createElement('canvas').getContext('2d')
  return measureCtx
}

/** Returns the iframe's Document when same-origin (or srcDoc), else null. */
export function sameOriginDoc(frame: HTMLIFrameElement | null): Document | null {
  if (!frame) return null
  try {
    const doc = frame.contentDocument
    if (!doc || !doc.defaultView || !doc.documentElement) return null
    return doc
  } catch {
    return null
  }
}

export function parseColor(str: string | null | undefined): RGBA | null {
  if (!str || str === 'transparent') return { r: 0, g: 0, b: 0, a: 0 }
  const cx = getColorCtx()
  if (!cx) return null
  cx.clearRect(0, 0, 1, 1)
  cx.fillStyle = '#010203' // allow-color
  cx.fillStyle = str
  if (cx.fillStyle === '#010203' && str.toLowerCase() !== '#010203') return null // allow-color
  const read = (bg: string) => {
    cx.fillStyle = bg
    cx.fillRect(0, 0, 1, 1)
    cx.fillStyle = str
    cx.fillRect(0, 0, 1, 1)
    return cx.getImageData(0, 0, 1, 1).data
  }
  const b0 = read('#000000') // allow-color
  const b1 = read('#ffffff') // allow-color
  const a = Math.max(0, Math.min(1, 1 - (b1[0] - b0[0] + (b1[1] - b0[1]) + (b1[2] - b0[2])) / 765))
  if (a < 0.004) return { r: 0, g: 0, b: 0, a: 0 }
  return {
    r: Math.min(255, b0[0] / a),
    g: Math.min(255, b0[1] / a),
    b: Math.min(255, b0[2] / a),
    a,
  }
}

export function toHex(c: Pick<RGBA, 'r' | 'g' | 'b'>): string {
  return (
    '#' +
    [c.r, c.g, c.b]
      .map((v) =>
        Math.round(Math.max(0, Math.min(255, v)))
          .toString(16)
          .padStart(2, '0'),
      )
      .join('')
      .toUpperCase()
  )
}

function over(top: RGBA, bot: RGBA): RGBA {
  const a = top.a + bot.a * (1 - top.a)
  if (a <= 0) return { r: 0, g: 0, b: 0, a: 0 }
  const mix = (k: 'r' | 'g' | 'b') => (top[k] * top.a + bot[k] * bot.a * (1 - top.a)) / a
  return { r: mix('r'), g: mix('g'), b: mix('b'), a }
}

function splitTop(s: string): string[] {
  const out: string[] = []
  let depth = 0
  let cur = ''
  for (const ch of s) {
    if (ch === '(') depth++
    else if (ch === ')') depth--
    if (ch === ',' && depth === 0) {
      out.push(cur)
      cur = ''
    } else {
      cur += ch
    }
  }
  if (cur.trim()) out.push(cur)
  return out
}

function parseGradient(img: string): LinearGradientSpec | null {
  const m = img.trim().match(/^(repeating-)?(linear|radial|conic)-gradient\((.*)\)$/)
  if (!m || m[2] !== 'linear') return null
  const g: LinearGradientSpec = { repeat: !!m[1], dir: null, deg: null, stops: [] }
  const parts = splitTop(m[3])
    .map((p) => p.trim())
    .filter(Boolean)
  let i = 0
  if (parts.length && /^(to\s|-?[\d.]+deg|in\s)/.test(parts[0])) {
    const head = parts[0].replace(/\bin\s+[a-z0-9-]+(\s+(shorter|longer|increasing|decreasing|hue))?/g, '').trim()
    const to = head.match(/^to\s+(.+)$/)
    if (to) {
      g.dir = to[1].trim().replace(/\s+/g, ' ')
    } else {
      const dg = head.match(/^-?[\d.]+deg$/)
      if (dg) g.deg = parseFloat(dg[0])
    }
    i = 1
  }
  for (; i < parts.length; i++) {
    const mm = parts[i].match(/^(#[0-9a-fA-F]{3,8}|[a-zA-Z][\w-]*\([^)]*\)|[a-zA-Z]+)\s*(.*)$/)
    if (!mm) continue
    const c = parseColor(mm[1])
    if (!c) continue
    const rest = mm[2].trim()
    const pos = rest ? rest.split(/[\s,]+/)[0].match(/^(-?[\d.]+)(px|%)?$/) : null
    g.stops.push({ c, pos: pos ? { v: parseFloat(pos[1]), px: pos[2] !== '%' } : null })
  }
  return g.stops.length ? g : null
}

function gradientColorAt(g: LinearGradientSpec, box: { l: number; t: number; r: number; b: number }, x: number, y: number): RGBA {
  const w = Math.max(1, box.r - box.l)
  const hh = Math.max(1, box.b - box.t)
  let theta: number
  if (g.dir !== null) {
    if (!g.dir.includes(' ')) {
      const map: Record<string, number> = { top: 0, right: 90, bottom: 180, left: 270 }
      theta = ((map[g.dir] ?? 0) * Math.PI) / 180
    } else {
      const kv = g.dir.split(' ')
      theta = Math.atan2(kv[1] === 'right' ? w : -w, kv[0] === 'bottom' ? -hh : hh)
    }
  } else {
    theta = ((g.deg ?? 180) * Math.PI) / 180
  }
  const dx = Math.sin(theta)
  const dy = -Math.cos(theta)
  const L = Math.abs(w * dx) + Math.abs(hh * dy) || 1
  const t = ((x - (box.l + w / 2)) * dx + (y - (box.t + hh / 2)) * dy) / L + 0.5
  const st = g.stops.map((s) => ({ c: s.c, p: s.pos ? (s.pos.px ? s.pos.v / L : s.pos.v / 100) : null }))
  if (st[0].p === null) st[0].p = 0
  if (st[st.length - 1].p === null) st[st.length - 1].p = 1
  for (let i = 1; i < st.length - 1; i++) {
    if (st[i].p !== null) continue
    let j = i
    while (j < st.length && st[j].p === null) j++
    const a0 = st[i - 1].p ?? 0
    const b0 = st[j].p ?? 1
    const n = j - i + 1
    for (let q = i; q < j; q++) st[q].p = a0 + ((b0 - a0) * (q - i + 1)) / n
    i = j
  }
  const tt = g.repeat ? ((t % 1) + 1) % 1 : Math.max(0, Math.min(1, t))
  let A = st[0]
  let B = st[0]
  for (let i = 0; i < st.length - 1; i++) {
    const p0 = st[i].p ?? 0
    const p1 = st[i + 1].p ?? 1
    if (tt >= p0 && tt <= p1) {
      A = st[i]
      B = st[i + 1]
      break
    }
  }
  const pA = A.p ?? 0
  const pB = B.p ?? 1
  if (tt < (st[0].p ?? 0)) A = B = st[0]
  if (tt > (st[st.length - 1].p ?? 1)) A = B = st[st.length - 1]
  const k = pB === pA ? 0 : (tt - pA) / (pB - pA)
  const a = A.c.a + (B.c.a - A.c.a) * k
  const mix = (c: 'r' | 'g' | 'b') => (a > 0 ? (A.c[c] * A.c.a + (B.c[c] * B.c.a - A.c[c] * A.c.a) * k) / a : 0)
  return { r: mix('r'), g: mix('g'), b: mix('b'), a }
}

function bgLayer(cs: CSSStyleDeclaration, box: { l: number; t: number; r: number; b: number }, x: number, y: number, out: { unknown: boolean }): RGBA {
  let acc: RGBA = { r: 0, g: 0, b: 0, a: 0 }
  const img = cs.backgroundImage
  if (img && img !== 'none') {
    const layers = splitTop(img)
    for (let i = layers.length - 1; i >= 0; i--) {
      const g = parseGradient(layers[i])
      if (!g) {
        out.unknown = true
        continue
      }
      acc = over(gradientColorAt(g, box, x, y), acc)
    }
  }
  const c0 = parseColor(cs.backgroundColor)
  if (c0 && c0.a > 0) acc = over(acc, c0)
  return acc
}

export function colorAt(doc: Document, x: number, y: number): RGBA {
  const win = doc.defaultView
  const html = doc.documentElement
  const body = doc.body
  if (!win || !html) return { r: 0, g: 0, b: 0, a: 0, unknown: true }
  const csOf = (n: Element) => win.getComputedStyle(n)
  const hasBg = (cs: CSSStyleDeclaration) =>
    (cs.backgroundColor && cs.backgroundColor !== 'rgba(0, 0, 0, 0)') || (cs.backgroundImage && cs.backgroundImage !== 'none') // allow-color
  const rectOf = (n: Element) => {
    const rc = n.getBoundingClientRect()
    return { l: rc.left, t: rc.top, r: rc.right, b: rc.bottom }
  }
  const out = { unknown: false }
  const hs = csOf(html)
  const bs = body ? csOf(body) : null
  let canvas: RGBA
  let skip: Element | null = null
  if (hasBg(hs)) {
    canvas = bgLayer(hs, rectOf(html), x, y, out)
  } else if (body && bs && hasBg(bs)) {
    canvas = bgLayer(bs, rectOf(html), x, y, out)
    skip = body
  } else {
    canvas = /dark/.test(hs.colorScheme || '') ? { r: 18, g: 18, b: 18, a: 1 } : { r: 255, g: 255, b: 255, a: 1 }
  }
  const el = doc.elementFromPoint(x, y)
  if (el && /^(IMG|SVG|CANVAS|VIDEO|PICTURE)$/.test(el.tagName)) out.unknown = true
  let acc: RGBA = { r: 0, g: 0, b: 0, a: 0 }
  for (let n: Element | null = el; n; n = n.parentElement) {
    if (n !== skip) {
      const cs = csOf(n)
      const rc = n.getBoundingClientRect()
      const bl = parseFloat(cs.borderLeftWidth) || 0
      const bt = parseFloat(cs.borderTopWidth) || 0
      const br = parseFloat(cs.borderRightWidth) || 0
      const bb = parseFloat(cs.borderBottomWidth) || 0
      const box = { l: rc.left + bl, t: rc.top + bt, r: rc.right - br, b: rc.bottom - bb }
      acc = over(acc, bgLayer(cs, box, x, y, out))
      let bc: string | null = null
      if (bl > 0 && x < box.l && cs.borderLeftStyle !== 'none') bc = cs.borderLeftColor
      else if (br > 0 && x > box.r && cs.borderRightStyle !== 'none') bc = cs.borderRightColor
      else if (bt > 0 && y < box.t && cs.borderTopStyle !== 'none') bc = cs.borderTopColor
      else if (bb > 0 && y > box.b && cs.borderBottomStyle !== 'none') bc = cs.borderBottomColor
      if (bc) {
        const c = parseColor(bc)
        if (c && c.a > 0) acc = over(acc, c)
      }
    }
    if (n === html) break
    const op = parseFloat(csOf(n).opacity)
    if (op < 1) acc = { r: acc.r, g: acc.g, b: acc.b, a: acc.a * op }
  }
  acc = over(acc, canvas)
  acc.unknown = out.unknown
  return acc
}

function inkAt(doc: Document, x: number, y: number): RGBA | null {
  const win = doc.defaultView
  const mt = getMeasureCtx()
  if (!win || !mt) return null
  let node: Node | null = null
  let off = 0
  const caretDoc = doc as Document & {
    caretRangeFromPoint?: (px: number, py: number) => Range | null
    caretPositionFromPoint?: (px: number, py: number) => { offsetNode: Node; offset: number } | null
  }
  if (caretDoc.caretRangeFromPoint) {
    const r = caretDoc.caretRangeFromPoint(x, y)
    if (r) {
      node = r.startContainer
      off = r.startOffset
    }
  } else if (caretDoc.caretPositionFromPoint) {
    const q = caretDoc.caretPositionFromPoint(x, y)
    if (q) {
      node = q.offsetNode
      off = q.offset
    }
  }
  if (!node || node.nodeType !== 3 || !node.parentElement) return null
  const text = node.textContent ?? ''
  for (const i of [off - 1, off]) {
    if (i < 0 || i >= text.length || /\s/.test(text[i])) continue
    if ((text.codePointAt(i) ?? 0) > 0xffff) return { r: 0, g: 0, b: 0, a: 0, unknown: true }
    const rg = doc.createRange()
    rg.setStart(node, i)
    rg.setEnd(node, i + 1)
    const b = rg.getBoundingClientRect()
    if (b.width < 1 || b.height < 1) continue
    const cs = win.getComputedStyle(node.parentElement)
    mt.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`
    const m = mt.measureText(text[i])
    const fs = parseFloat(cs.fontSize) || 16
    const asc = Number.isFinite(m.fontBoundingBoxAscent) ? m.fontBoundingBoxAscent : fs * 0.8
    const desc = Number.isFinite(m.fontBoundingBoxDescent) ? m.fontBoundingBoxDescent : fs * 0.2
    const baseline = b.top + (b.height - asc - desc) / 2 + asc
    const l = b.left - (m.actualBoundingBoxLeft || 0)
    const r = b.left + (m.actualBoundingBoxRight || b.width)
    const t = baseline - (m.actualBoundingBoxAscent || asc * 0.7)
    const bt = baseline + (m.actualBoundingBoxDescent || desc * 0.5)
    if (x >= l && x <= r && y >= t && y <= bt) {
      const c = parseColor(cs.color)
      if (c && c.a > 0) return c
    }
  }
  return null
}

/** Eyedropper colour at (x, y) in page coordinates: includes text ink over background. */
export function pixelColor(doc: Document, x: number, y: number): RGBA {
  const bg = colorAt(doc, x, y)
  if (bg.unknown) return bg
  const ink = inkAt(doc, x, y)
  if (ink?.unknown) return ink
  return ink ? over(ink, bg) : bg
}

function parseHex(hex: string | null | undefined): RGBA | null {
  if (!hex || !/^#[0-9a-fA-F]{6}$/.test(hex)) return null
  return {
    r: parseInt(hex.slice(1, 3), 16),
    g: parseInt(hex.slice(3, 5), 16),
    b: parseInt(hex.slice(5, 7), 16),
    a: 1,
  }
}

function rgbDiff(a: Pick<RGBA, 'r' | 'g' | 'b'>, b: Pick<RGBA, 'r' | 'g' | 'b'>): number {
  return Math.max(Math.abs(a.r - b.r), Math.abs(a.g - b.g), Math.abs(a.b - b.b))
}

function medianColor(colors: Pick<RGBA, 'r' | 'g' | 'b'>[]): string {
  const pick = (k: 'r' | 'g' | 'b') => {
    const sorted = colors.map((c) => c[k]).sort((a, b) => a - b)
    const mid = Math.floor(sorted.length / 2)
    return sorted.length % 2 === 1 ? sorted[mid] : (sorted[mid - 1] + sorted[mid]) / 2
  }
  return toHex({ r: pick('r'), g: pick('g'), b: pick('b') })
}

/**
 * Cross-edge consensus: when 4/4 or 3/4 edges are flat and match within
 * tolerance, unifies all four edges and corners to the consensus colour so a
 * single edge touching a divider, navbar or image does not break the margin.
 */
export function harmonizeEdges(
  edges: CropEdges,
  corners: CropCorners,
  tolerance = 10,
): { edges: CropEdges; corners: CropCorners } {
  const flatEntries: { side: EdgeSide; rgb: RGBA }[] = []
  for (const s of EDGE_SIDES) {
    const e = edges[s]
    if (e?.kind === 'flat') {
      const rgb = parseHex(e.c)
      if (rgb) flatEntries.push({ side: s, rgb })
    }
  }
  if (flatEntries.length < 3) return { edges, corners }

  // Find the largest mutually close cluster among flat edges.
  let bestCluster: RGBA[] = []
  for (const anchor of flatEntries) {
    const cluster = flatEntries.filter((item) => rgbDiff(anchor.rgb, item.rgb) <= tolerance).map((item) => item.rgb)
    if (cluster.length > bestCluster.length) bestCluster = cluster
  }
  if (bestCluster.length < 3) return { edges, corners }

  const unified = medianColor(bestCluster)
  const flat: CropEdge = { kind: 'flat', c: unified }
  return {
    edges: { n: flat, s: flat, w: flat, e: flat },
    corners: { nw: unified, ne: unified, sw: unified, se: unified },
  }
}

function sampleEdge(doc: Document, r: Rect, side: EdgeSide): CropEdge | null {
  const win = doc.defaultView
  if (!win) return null
  const off = 3
  const N = 9
  const m = 0.1
  const W = win.innerWidth
  const H = win.innerHeight
  const raw: { f: number; c: RGBA | null }[] = []
  for (let i = 0; i < N; i++) {
    const f = m + ((1 - 2 * m) * i) / (N - 1)
    let x: number
    let y: number
    if (side === 'n' || side === 's') {
      x = r.x + r.w * f
      y = side === 'n' ? r.y - off : r.y + r.h + off - 1
      if (y < 0 || y >= H) y = side === 'n' ? r.y + off : r.y + r.h - off - 1
    } else {
      y = r.y + r.h * f
      x = side === 'w' ? r.x - off : r.x + r.w + off - 1
      if (x < 0 || x >= W) x = side === 'w' ? r.x + off : r.x + r.w - off - 1
    }
    const c = colorAt(doc, x, y)
    raw.push({ f, c: c.unknown ? null : c })
  }
  const keep = raw.map((s) => s.c !== null)
  if (!keep.some(Boolean)) return null
  for (let i = 1; i < raw.length - 1; i++) {
    const a = raw[i - 1].c
    const b = raw[i].c
    const c = raw[i + 1].c
    if (a && b && c && rgbDiff(a, b) > 24 && rgbDiff(b, c) > 24 && rgbDiff(a, c) <= 12) keep[i] = false
  }
  const ks = raw.filter((_, i) => keep[i]).map((s) => s.c as RGBA)
  if (!ks.length) return null

  // Majority clustering: if >= 70% of valid samples agree within tolerance, treat as flat.
  const flatTol = 8
  let bestCluster: RGBA[] = []
  for (const anchor of ks) {
    const cluster = ks.filter((c) => rgbDiff(anchor, c) <= flatTol)
    if (cluster.length > bestCluster.length) bestCluster = cluster
  }
  if (bestCluster.length / ks.length >= 0.7) {
    return { kind: 'flat', c: medianColor(bestCluster) }
  }

  const stops: CropColorStop[] = []
  for (let i = 0; i < raw.length; i++) {
    const cur = raw[i]
    if (keep[i] && cur.c) {
      stops.push({ p: Math.round(cur.f * 1000) / 1000, c: toHex(cur.c) })
      continue
    }
    let a = i - 1
    let b = i + 1
    while (a >= 0 && !keep[a]) a--
    while (b < raw.length && !keep[b]) b++
    if (a < 0) a = b
    if (b >= raw.length) b = a
    const ca = raw[a].c
    const cb = raw[b].c
    if (!ca || !cb) continue
    const t = raw[a].f === raw[b].f ? 0 : (cur.f - raw[a].f) / (raw[b].f - raw[a].f)
    const mix = (k: 'r' | 'g' | 'b') => ca[k] + (cb[k] - ca[k]) * t
    stops.push({ p: Math.round(cur.f * 1000) / 1000, c: toHex({ r: mix('r'), g: mix('g'), b: mix('b') }) })
  }
  return stops.length >= 2 ? { kind: 'grad', stops } : { kind: 'flat', c: toHex(ks[0]) }
}

/** Samples the four edges and four corners immediately outside `rect`, applying cross-edge consensus. */
export function autoEdges(doc: Document, rect: Rect): { edges: CropEdges; corners: CropCorners } {
  const edges: CropEdges = {}
  const corners: CropCorners = {}
  for (const s of EDGE_SIDES) {
    const sampled = sampleEdge(doc, rect, s)
    if (sampled) edges[s] = sampled
  }
  const win = doc.defaultView
  if (win) {
    const o = 3
    const W = win.innerWidth
    const H = win.innerHeight
    const inside = (x: number, y: number): [number, number] => [
      x < 0 || x >= W ? rect.x + rect.w / 2 : x,
      y < 0 || y >= H ? rect.y + rect.h / 2 : y,
    ]
    const pts: Record<CornerKey, [number, number]> = {
      nw: inside(rect.x - o, rect.y - o),
      ne: inside(rect.x + rect.w + o - 1, rect.y - o),
      sw: inside(rect.x - o, rect.y + rect.h + o - 1),
      se: inside(rect.x + rect.w + o - 1, rect.y + rect.h + o - 1),
    }
    for (const k of ['nw', 'ne', 'sw', 'se'] as const) {
      const c = colorAt(doc, pts[k][0], pts[k][1])
      if (!c.unknown) corners[k] = toHex(c)
    }
  }
  return harmonizeEdges(edges, corners)
}

/** Applies one colour uniformly to all four edges and four corners (quick margin fill). */
export function applyUniformEdgeColor(hex: string): {
  edges: CropEdges
  corners: CropCorners
  manual: Record<EdgeSide, string>
} {
  const upper = hex.toUpperCase()
  const flat: CropEdge = { kind: 'flat', c: upper }
  return {
    edges: { n: flat, s: flat, w: flat, e: flat },
    corners: { nw: upper, ne: upper, sw: upper, se: upper },
    manual: { n: upper, s: upper, w: upper, e: upper },
  }
}

/**
 * Resolves the active edges and corners for the current system appearance.
 * When `schemes` is present, only the matching mode (`light` or `dark`) is
 * returned; an unset opposite mode returns empty so the card dynamically falls
 * back to its own theme background instead of clashing. Legacy crops without
 * `schemes` fall back to top-level `edges` / `corners`.
 */
export function resolveCropScheme(
  crop: Pick<WidgetCrop, 'edges' | 'corners' | 'schemes'> | null | undefined,
  mode: CropColorMode,
): { edges?: CropEdges; corners?: CropCorners } {
  if (!crop) return {}
  const s = crop.schemes
  if (s && (hasEdges(s.light?.edges) || hasEdges(s.dark?.edges))) {
    const active = s[mode]
    return active && hasEdges(active.edges) ? { edges: active.edges, corners: active.corners } : {}
  }
  return { edges: crop.edges, corners: crop.corners }
}

/**
 * Extracts editable light/dark schemes from a saved crop. Legacy crops that
 * only stored flat `edges`/`corners` are attributed to `currentMode`.
 */
export function initialSchemesForCrop(
  crop: Pick<WidgetCrop, 'edges' | 'corners' | 'schemes'> | null | undefined,
  currentMode: CropColorMode,
): CropSchemes {
  if (!crop) return {}
  if (crop.schemes && (hasEdges(crop.schemes.light?.edges) || hasEdges(crop.schemes.dark?.edges))) {
    const out: CropSchemes = {}
    if (crop.schemes.light && hasEdges(crop.schemes.light.edges)) out.light = crop.schemes.light
    if (crop.schemes.dark && hasEdges(crop.schemes.dark.edges)) out.dark = crop.schemes.dark
    return out
  }
  if (hasEdges(crop.edges)) {
    return { [currentMode]: { edges: crop.edges, corners: crop.corners, source: 'manual' } }
  }
  return {}
}

/** Representative CSS background for a light/dark scheme summary swatch. */
export function schemePreviewBg(scheme: CropEdgeScheme | undefined): string {
  if (!scheme || !hasEdges(scheme.edges)) return 'var(--card-2)'
  for (const s of EDGE_SIDES) {
    if (scheme.edges?.[s]) return swatchBg(scheme.edges[s])
  }
  return 'var(--card-2)'
}

/** Extracts per-edge flat hex colours from a manually picked scheme. */
export function manualFromScheme(scheme: CropEdgeScheme | undefined): Partial<Record<EdgeSide, string>> {
  if (!scheme || scheme.source !== 'manual' || !scheme.edges) return {}
  const out: Partial<Record<EdgeSide, string>> = {}
  for (const s of EDGE_SIDES) {
    const e = scheme.edges[s]
    if (e?.kind === 'flat') out[s] = e.c
  }
  return out
}

/** Copies `schemes[mode]` into both `light` and `dark` schemes without sharing mutable references. */
export function applySchemeToBothModes(schemes: CropSchemes, mode: CropColorMode): CropSchemes {
  const src = schemes[mode]
  if (!src || !hasEdges(src.edges)) return schemes
  const clone = (): CropEdgeScheme => {
    const clonedEdges: CropEdges = {}
    for (const s of EDGE_SIDES) {
      const e = src.edges?.[s]
      if (!e) continue
      clonedEdges[s] = e.kind === 'grad' ? { kind: 'grad', stops: e.stops.map((st) => ({ ...st })) } : { ...e }
    }
    return {
      edges: clonedEdges,
      corners: src.corners ? { ...src.corners } : undefined,
      source: src.source,
    }
  }
  return {
    ...schemes,
    light: clone(),
    dark: clone(),
  }
}

/** Updates one edge with a manual hex colour and syncs adjacent corners not overridden by another manual edge. */
export function applyManualEdge(
  prevEdges: CropEdges | undefined,
  prevCorners: CropCorners | undefined,
  manual: Partial<Record<EdgeSide, string>>,
  side: EdgeSide,
  hex: string,
): { edges: CropEdges; corners: CropCorners | undefined; manual: Partial<Record<EdgeSide, string>> } {
  const upper = hex.toUpperCase()
  const nextManual = { ...manual, [side]: upper }
  const edges: CropEdges = { ...prevEdges, [side]: { kind: 'flat', c: upper } }
  const corners = prevCorners ? { ...prevCorners } : undefined
  if (corners) {
    const ends: Record<EdgeSide, [CornerKey, CornerKey]> = {
      n: ['nw', 'ne'],
      s: ['sw', 'se'],
      w: ['nw', 'sw'],
      e: ['ne', 'se'],
    }
    const adj: Record<EdgeSide, [EdgeSide, EdgeSide]> = {
      n: ['w', 'e'],
      s: ['w', 'e'],
      w: ['n', 's'],
      e: ['n', 's'],
    }
    ends[side].forEach((cKey, idx) => {
      if (!nextManual[adj[side][idx]] && corners) corners[cKey] = upper
    })
  }
  return { edges, corners, manual: nextManual }
}

/** CSS background value for one edge strip. */
export function edgeCss(edge: CropEdge | undefined, dir: 'x' | 'y', c0?: string, c1?: string): string {
  if (!edge) return 'var(--card-2)'
  if (edge.kind === 'flat') return edge.c
  if (edge.stops.length === 0) return 'var(--card-2)'
  const first = c0 || edge.stops[0].c
  const last = c1 || edge.stops[edge.stops.length - 1].c
  const stops: CropColorStop[] = [{ p: 0, c: first }, ...edge.stops, { p: 1, c: last }]
  return `linear-gradient(to ${dir === 'x' ? 'right' : 'bottom'}, ${stops.map((s) => `${s.c} ${(s.p * 100).toFixed(1)}%`).join(', ')})`
}

/** CSS background for the edge swatch button in the picker side column. */
export function swatchBg(edge: CropEdge | undefined): string {
  if (!edge) return 'var(--card-2)'
  if (edge.kind === 'flat') return edge.c
  if (edge.stops.length === 0) return 'var(--card-2)'
  return `linear-gradient(to right, ${edge.stops.map((s) => s.c).join(', ')})`
}

const px = (v: number): string => `${Math.round(v * 100) / 100}px`

/**
 * Computes the corner and edge extension bands around a free-ratio contained
 * crop. Returns empty when `fill !== 'edge'`, no edges exist, or the margin is negligible.
 */
export function computeBands(
  area: { width: number; height: number },
  contain: CropContainFit,
  edges?: CropEdges,
  corners?: CropCorners,
  fill: CropFillMode = 'edge',
): BandRect[] {
  if (fill !== 'edge' || !edges || area.width <= 0 || area.height <= 0) return []
  const L = contain.left
  const T = contain.top
  const cw = contain.width
  const ch = contain.height
  const R = area.width - L - cw
  const B = area.height - T - ch
  const ov = 0.5
  const out: BandRect[] = []
  const add = (key: string, x: number, y: number, w: number, h: number, background: string) => {
    if (w <= 0.3 || h <= 0.3) return
    out.push({ key, left: px(x), top: px(y), width: px(w), height: px(h), background })
  }
  const col = (c: string | undefined) => c || 'var(--card-2)'
  add('nw', 0, 0, L, T, col(corners?.nw))
  add('ne', L + cw, 0, R, T, col(corners?.ne))
  add('sw', 0, T + ch, L, B, col(corners?.sw))
  add('se', L + cw, T + ch, R, B, col(corners?.se))
  if (T > 0.3) add('n', L, 0, cw, T + ov, edgeCss(edges.n, 'x', corners?.nw, corners?.ne))
  if (B > 0.3) add('s', L, T + ch - ov, cw, B + ov, edgeCss(edges.s, 'x', corners?.sw, corners?.se))
  if (L > 0.3) add('w', 0, T, L + ov, ch, edgeCss(edges.w, 'y', corners?.nw, corners?.sw))
  if (R > 0.3) add('e', L + cw - ov, T, R + ov, ch, edgeCss(edges.e, 'y', corners?.ne, corners?.se))
  return out
}

export function hasEdges(edges: CropEdges | undefined): boolean {
  return !!edges && EDGE_SIDES.some((s) => edges[s] !== undefined)
}
