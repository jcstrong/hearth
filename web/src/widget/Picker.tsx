import {
  useCallback,
  useEffect,
  useId,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type DragEvent as ReactDragEvent,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type Ref,
} from 'react'
import { createPortal } from 'react-dom'
import { useBoardGeometry } from '../home/geometry'
import { refocus } from '../home/keyboard'
import { usePrefersDark } from '../icon/useIconMetrics'
import {
  HANDLES,
  PICKER_PAGE_HEIGHT,
  REF_WIDTHS,
  REF_WIDTH_RANGE,
  TIME_STRIP,
  cardBox,
  cardRatio,
  clientToPage,
  constrainRect,
  cropContain,
  cropFor,
  cropProblem,
  displayScale,
  drawRect,
  fitWidth,
  fromCrop,
  initialRect,
  isFreeCrop,
  moveRect,
  resizeRect,
  sameRect,
  scaleLevel,
  scaleText,
  sizeText,
  toCrop,
  toRatio,
  type Handle,
  type Point,
  type Rect,
} from '../lib/crop'
import {
  EDGE_LABEL,
  EDGE_SIDES,
  applyManualEdge,
  applyUniformEdgeColor,
  autoEdges,
  hasEdges,
  initialSchemesForCrop,
  pixelColor,
  sameOriginDoc,
  schemePreviewBg,
  swatchBg,
  toHex,
  type EdgeSide,
} from '../lib/cropColor'
import { eyedropTier, imageFileFrom, imagePoint, imageShot, loupePosition, shotColor, unreadableHint, type ShotImage } from '../lib/eyedrop'
import { EMBED_SANDBOX, embedSandbox, resolveEmbed } from '../lib/embed'
import type {
  CropColorMode,
  CropCorners,
  CropEdgeScheme,
  CropEdges,
  CropFillMode,
  CropSchemes,
  HomeApp,
  WidgetCrop,
  WidgetDecl,
  WidgetSize,
} from '../lib/types'
import { servesSize } from '../lib/widget'
import { CropFrame } from './CropFrame'
import './picker.css'

// The picker: where on an app's page the region of a size lies. In locked
// mode the selection has the proportion of that size's card (without its time
// strip). In free-ratio mode any proportion can be framed, shown centred
// without clipping, with the margins filled either from the selection's four
// edges or with the card background. The colours of the edges are read
// wherever the browser lets them be: off the page in the frame when Hearth
// can get into its document (another origin is closed, and a page of Hearth's
// own is sandboxed, so in practice a page written into the frame is the only
// one), else with the browser's own eyedropper where it has one, else off a
// screenshot of the page the user pastes; a colour can always be chosen on
// the swatch.

const SIZES: readonly WidgetSize[] = ['s', 'm', 'l', 'xl']
const DEFAULT_REF = REF_WIDTHS[0]
// Used for the card's size while no board is mounted to measure: a typical desktop cell.
const FALLBACK_CELL = 100
const FALLBACK_GAP = 12

type EyeDropperInstance = { open: () => Promise<{ sRGBHex: string }> }
type WindowWithEyeDropper = Window & { EyeDropper?: new () => EyeDropperInstance }

const hasSystemEyeDropper = (): boolean =>
  typeof window !== 'undefined' && typeof (window as WindowWithEyeDropper).EyeDropper === 'function'

/** The declaration a size's region is framed on: the page region that serves the size, if one does. */
const regionOf = (app: Pick<HomeApp, 'widgets'>, size: WidgetSize): WidgetDecl | null =>
  app.widgets.find((w) => (w.source ?? 'page') === 'embed' && servesSize(w, size)) ?? null

type Drag =
  | { mode: 'move' | 'draw'; start: Point; rect: Rect; moved: boolean }
  | { mode: 'resize'; handle: Handle; start: Point; rect: Rect; moved: boolean }

export interface PickerSave {
  size: WidgetSize
  crop: WidgetCrop
}

export interface PickerProps {
  app: HomeApp
  /** The size to start on. */
  size: WidgetSize
  /** The sizes that can be framed now: those nothing serves, and those a page region serves. */
  sizes: readonly WidgetSize[]
  /** The address a region of the app's page is declared on. */
  url: string
  /** Whether the board is drawn with the phone sizes, where an xl card is an l card. */
  phone: boolean
  /** Saves the region. What goes wrong is the caller's to say; the picker stays until it is told to close. */
  onSaved: (save: PickerSave) => void | Promise<void>
  onClose: () => void
}

/** What the page that opened the picker asks of it, when it takes the keyboard's Escape before the picker can. */
export interface PickerHandle {
  /** A press of Escape as the picker reads it: the end of a colour being picked, else the picker's own closing. */
  escape: () => void
}

type EyedropTarget = EdgeSide | 'all'

const COLOR_MODES: readonly CropColorMode[] = ['light', 'dark']
const MODE_LABEL: Record<CropColorMode, string> = { light: '亮色', dark: '暗色' }

function EyedropperIcon() {
  return (
    <svg
      className="pk-ico-ed"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.8}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M2 22l1-1h3l9-9" />
      <path d="M3 21v-3l9-9" />
      <path d="M15 6l3.4-3.4a2.1 2.1 0 1 1 3 3L18 9l.4.4a2.1 2.1 0 1 1-3 3l-3.8-3.8a2.1 2.1 0 1 1 3-3L15 6z" />
    </svg>
  )
}

function edgeValueText(edge: CropEdges[EdgeSide]): string {
  if (!edge) return '未取色'
  return edge.kind === 'flat' ? edge.c : `渐变 · ${edge.stops.length} 色`
}

function schemeStatusText(scheme: CropEdgeScheme | undefined): string {
  if (!scheme || !hasEdges(scheme.edges)) return '未设置 · 卡片底色兜底'
  return scheme.source === 'auto' ? '已自动取色' : '已手动吸取'
}

export function Picker({ ref, app, size: first, sizes, url, phone, onSaved, onClose }: PickerProps & { ref?: Ref<PickerHandle> }) {
  const titleId = useId()
  const geo = useBoardGeometry()
  const cell = geo.cell || FALLBACK_CELL
  const gap = geo.cell ? geo.gap : FALLBACK_GAP
  const hostname = window.location.hostname
  const secure = window.location.protocol === 'https:'
  const pageOrigin = window.location.origin
  const mock = typeof window.__hearthMockEmbed === 'function' ? window.__hearthMockEmbed : undefined

  const prefersDark = usePrefersDark()
  const activeMode: CropColorMode = prefersDark ? 'dark' : 'light'
  const otherMode: CropColorMode = activeMode === 'light' ? 'dark' : 'light'

  const [size, setSize] = useState<WidgetSize>(first)
  const region = regionOf(app, size)
  const card = useMemo(() => cardBox(size, cell, gap, phone), [size, cell, gap, phone])
  // The proportion of the card's page area when locked.
  const locked = cardRatio(card)
  const firstCrop = cropFor(regionOf(app, first)?.embed, first)
  const [mode, setMode] = useState<'lock' | 'free'>(() => (isFreeCrop(firstCrop, cardRatio(cardBox(first, cell, gap, phone))) ? 'free' : 'lock'))
  const [refWidth, setRefWidth] = useState(() => cropFor(region?.embed, size)?.ref_width ?? DEFAULT_REF)
  const [rect, setRect] = useState<Rect>(() => {
    const saved = cropFor(region?.embed, size)
    return saved ? fromCrop(saved) : initialRect(locked, { width: refWidth, height: PICKER_PAGE_HEIGHT })
  })
  const [fill, setFill] = useState<CropFillMode>(() => firstCrop?.fill ?? 'edge')
  const [schemes, setSchemes] = useState<CropSchemes>(() => initialSchemesForCrop(firstCrop, activeMode))
  const [manual, setManual] = useState<Partial<Record<EdgeSide, string>>>({})
  const [eyedrop, setEyedrop] = useState<EyedropTarget | null>(null)
  const [edHint, setEdHint] = useState('')
  const [flashSide, setFlashSide] = useState<EyedropTarget | null>(null)
  const currentScheme = schemes[activeMode]
  const edges = currentScheme?.edges
  const corners = currentScheme?.corners
  const [loupe, setLoupe] = useState<{ x: number; y: number; color: string | null; text: string } | null>(null)
  const [pageReadable, setPageReadable] = useState(false)
  // The screenshot the eyedropper reads when it can read neither the page nor the screen. It stays for the next edge.
  const [shot, setShot] = useState<ShotImage | null>(null)
  const [shift, setShift] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [saving, setSaving] = useState(false)
  const [refText, setRefText] = useState(String(refWidth))
  const [refBad, setRefBad] = useState(false)
  const [availWidth, setAvailWidth] = useState(0)

  const bodyRef = useRef<HTMLDivElement>(null)
  const sideRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLDivElement>(null)
  const pageFrameRef = useRef<HTMLIFrameElement>(null)
  const innerRef = useRef<HTMLDivElement>(null)
  const miniShellRef = useRef<HTMLDivElement>(null)
  const dialogRef = useRef<HTMLDivElement>(null)
  const colorInputRef = useRef<HTMLInputElement>(null)
  const colorTargetRef = useRef<EdgeSide | null>(null)
  const shotRef = useRef<ShotImage | null>(null)
  const shotHostRef = useRef<HTMLDivElement | null>(null)
  const shotInputRef = useRef<HTMLInputElement>(null)
  const loupeRef = useRef<HTMLDivElement>(null)
  const flashTimerRef = useRef<number | null>(null)
  const drag = useRef<Drag | null>(null)
  const alive = useRef(true)

  // Whether the page in the frame can be read (lib/embed.ts), and so where the eyedropper reads (lib/eyedrop.ts).
  const sysPicker = hasSystemEyeDropper()
  const tier = eyedropTier(pageReadable, sysPicker)
  const cancelEyedrop = useCallback((): void => {
    setEyedrop(null)
    setLoupe(null)
    setEdHint('已取消取色')
  }, [])

  // The screenshot is a canvas that already holds its pixels; it is put on the page as it is, whenever it arrives or its place is made again.
  const mountShot = useCallback((host: HTMLDivElement | null): void => {
    shotHostRef.current = host
    if (host && shotRef.current) host.replaceChildren(shotRef.current.canvas)
  }, [])

  useEffect(() => {
    const host = shotHostRef.current
    if (host && shot) host.replaceChildren(shot.canvas)
  }, [shot])

  const page = { width: refWidth, height: PICKER_PAGE_HEIGHT }
  const lockActive = mode === 'lock' ? !shift : shift
  const ratio = lockActive ? locked : 0
  const fitMode = mode === 'free' ? 'contain' : 'cover'
  const crop = useMemo(
    () => toCrop(rect, refWidth, fitMode, fitMode === 'contain' ? { fill, schemes } : undefined),
    [rect, refWidth, fitMode, fill, schemes],
  )
  const contain = useMemo(
    () => (mode === 'free' ? cropContain({ width: card.width, height: card.height - TIME_STRIP }, rect) : null),
    [mode, card.width, card.height, rect],
  )
  const k = displayScale(card, rect, fitMode)
  const level = scaleLevel(k)
  // Where the page is loaded from on this device (lib/embed.ts); a region already has its address.
  const declared = region?.embed?.url ?? url
  const target = resolveEmbed(app, declared, hostname, secure, region?.embed?.remote_url, pageOrigin)
  const pageUrl = target.kind === 'url' ? target.url : ''
  // The mock's page, written into the frame in place of a real one: once per width.
  const pageDoc = useMemo(() => mock?.(app.id, size, refWidth), [mock, app.id, size, refWidth])
  const pageSandbox = pageDoc !== undefined ? EMBED_SANDBOX : embedSandbox(pageUrl, pageOrigin)
  const canSave = target.kind === 'url' && cropProblem(crop) === null

  useEffect(() => {
    setPageReadable(false)
  }, [pageUrl, pageDoc, refWidth])

  // In locked mode, keep the selection at the card's proportion (unless Shift temporarily unlocks it).
  useEffect(() => {
    if (!lockActive) return
    setRect((r) => {
      const next = toRatio(r, locked, { width: refWidth, height: PICKER_PAGE_HEIGHT })
      return sameRect(next, r) ? r : next
    })
  }, [lockActive, locked, refWidth])

  // Shift, while it is held and from wherever the pointer is.
  useEffect(() => {
    const down = (e: KeyboardEvent) => {
      if (e.key === 'Shift') setShift(true)
    }
    const up = (e: KeyboardEvent) => {
      if (e.key === 'Shift') setShift(false)
    }
    const blur = () => setShift(false)
    window.addEventListener('keydown', down)
    window.addEventListener('keyup', up)
    window.addEventListener('blur', blur)
    return () => {
      window.removeEventListener('keydown', down)
      window.removeEventListener('keyup', up)
      window.removeEventListener('blur', blur)
    }
  }, [])

  useEffect(() => {
    if (eyedrop === null) return
    const onWinKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      cancelEyedrop()
    }
    window.addEventListener('keydown', onWinKey, true)
    return () => window.removeEventListener('keydown', onWinKey, true)
  }, [eyedrop, cancelEyedrop])

  // The focus comes in, and goes back to what opened the picker.
  useEffect(() => {
    alive.current = true
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    dialogRef.current?.focus({ preventScroll: true })
    return () => {
      alive.current = false
      if (flashTimerRef.current !== null) window.clearTimeout(flashTimerRef.current)
      refocus(opener)
    }
  }, [])

  // How wide the card can be in the column. It is read off what is inside the
  // column, never off the column itself: the column's width is its own (set
  // below, and the viewport's share on a narrow screen), and feeding a
  // measurement of it back into it would have it shrink with every reading.
  useLayoutEffect(() => {
    const el = innerRef.current
    if (!el) return
    const update = () => setAvailWidth(el.clientWidth)
    update()
    if (typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(update)
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  // ---- edge sampling & eyedropper ----

  const sampleEdgesFromFrame = useCallback(
    (
      targetRect: Rect,
      curManual: Partial<Record<EdgeSide, string>>,
      targetMode: CropColorMode,
      opts?: { forceClearManual?: boolean; resetAllSchemes?: boolean },
    ) => {
      const forceClearManual = opts?.forceClearManual ?? false
      const resetAllSchemes = opts?.resetAllSchemes ?? false
      const doc = sameOriginDoc(pageFrameRef.current)
      if (!doc) {
        if (resetAllSchemes) {
          setSchemes({})
          setManual({})
        }
        setEdHint(unreadableHint(eyedropTier(false, hasSystemEyeDropper())))
        return
      }
      const sampled = autoEdges(doc, targetRect)
      const nextEdges: CropEdges = { ...sampled.edges }
      const nextCorners: CropCorners = { ...sampled.corners }
      let hasManualEdge = false
      if (!forceClearManual && !resetAllSchemes) {
        for (const s of EDGE_SIDES) {
          const hex = curManual[s]
          if (hex) {
            nextEdges[s] = { kind: 'flat', c: hex }
            hasManualEdge = true
          }
        }
      } else {
        setManual({})
      }
      const nextScheme: CropEdgeScheme = {
        edges: nextEdges,
        corners: nextCorners,
        source: hasManualEdge ? 'manual' : 'auto',
      }
      setSchemes((prev) => (resetAllSchemes ? { [targetMode]: nextScheme } : { ...prev, [targetMode]: nextScheme }))
      const miss = EDGE_SIDES.filter((s) => !nextEdges[s]).map((s) => EDGE_LABEL[s])
      setEdHint(
        miss.length
          ? `这几条边没取到颜色（${miss.join('、')}），可点色块或吸管指定。`
          : `已自动取色（${MODE_LABEL[targetMode]}方案）：三边一致将统一四边，点色块或吸管可单独微调。`,
      )
    },
    [],
  )

  // Follow system light/dark changes while the picker is open: keep both schemes intact and
  // auto-sample the newly active mode when it is empty on a readable page.
  const prevModeRef = useRef<CropColorMode>(activeMode)
  useEffect(() => {
    if (prevModeRef.current === activeMode) return
    prevModeRef.current = activeMode
    setManual({})
    setEyedrop(null)
    setLoupe(null)
    if (mode === 'free' && pageReadable && !hasEdges(schemes[activeMode]?.edges)) {
      requestAnimationFrame(() => sampleEdgesFromFrame(rect, {}, activeMode))
    }
  }, [activeMode, mode, pageReadable, rect, schemes, sampleEdgesFromFrame])

  const flashRow = (target: EyedropTarget): void => {
    setFlashSide(target)
    if (flashTimerRef.current !== null) window.clearTimeout(flashTimerRef.current)
    flashTimerRef.current = window.setTimeout(() => {
      if (alive.current) setFlashSide(null)
    }, 900)
  }

  const applyEdgeColor = (target: EyedropTarget, hex: string, hintNote?: string): void => {
    const upper = hex.toUpperCase()
    if (target === 'all') {
      const next = applyUniformEdgeColor(upper)
      setSchemes((prev) => ({
        ...prev,
        [activeMode]: { edges: next.edges, corners: next.corners, source: 'manual' },
      }))
      setManual(next.manual)
      setFill('edge')
      flashRow('all')
      setEdHint(hintNote ?? `已快速填充 ${upper} 到${MODE_LABEL[activeMode]}方案四边。`)
      return
    }
    const next = applyManualEdge(edges, corners, manual, target, upper)
    setSchemes((prev) => ({
      ...prev,
      [activeMode]: { edges: next.edges, corners: next.corners, source: 'manual' },
    }))
    setManual(next.manual)
    setFill('edge')
    flashRow(target)
    setEdHint(
      hintNote ??
        `已吸取 ${upper}（${MODE_LABEL[activeMode]}方案 · ${EDGE_LABEL[target]}）。`,
    )
  }

  const openColorInput = (side: EdgeSide, anchor?: HTMLElement | null): void => {
    colorTargetRef.current = side
    const cur = edges?.[side]
    const input = colorInputRef.current
    if (input) {
      if (anchor) {
        const b = anchor.getBoundingClientRect()
        input.style.left = `${b.left}px`
        input.style.top = `${b.top}px`
        input.style.width = `${b.width}px`
        input.style.height = `${b.height}px`
      }
      input.value = cur?.kind === 'flat' ? cur.c : cur?.kind === 'grad' && cur.stops[0] ? cur.stops[0].c : '#808080' // allow-color
      input.click()
    }
  }

  const runSystemPick = async (target: EyedropTarget): Promise<void> => {
    const ED = (window as WindowWithEyeDropper).EyeDropper
    if (!ED) return
    try {
      const res = await new ED().open()
      if (!alive.current) return
      const upper = res.sRGBHex.toUpperCase()
      const note =
        target === 'all'
          ? `已用系统吸管快速填充 ${upper}（${MODE_LABEL[activeMode]}方案四边）。`
          : `已用系统吸管取色 ${upper}（${MODE_LABEL[activeMode]}方案 · ${EDGE_LABEL[target]}）。`
      applyEdgeColor(target, upper, note)
    } catch {
      // User cancelled native eyedropper.
    }
  }

  const startEyedrop = (target: EyedropTarget): void => {
    if (tier === 'system') {
      void runSystemPick(target)
      return
    }
    setEyedrop(target)
    setLoupe(null)
    setEdHint(
      tier === 'page'
        ? '吸管已就绪：在左侧页面或右侧预览卡上点一下取色（Esc 取消）。'
        : shot
          ? '上一张截图还在：直接在截图上点一下取色；要换一张，点「换一张截图」（Esc 取消）。'
          : '等一张页面截图：截图后粘贴（⌘V / Ctrl+V）或拖进来，也可以点「选择截图文件」（Esc 取消）。',
    )
  }

  const loadShot = useCallback((file: Blob): void => {
    imageShot(file).then(
      (next) => {
        if (!alive.current) return
        shotRef.current = next
        setShot(next)
        setEdHint(`截图已就绪（${next.canvas.width} × ${next.canvas.height}）：在截图上点一下取色。`)
      },
      () => {
        if (alive.current) setEdHint('这张图读不出来，换一张截图（PNG、JPG）再试。')
      },
    )
  }, [])

  // What was dropped on the picker while the eyedropper reads a screenshot.
  const takeTransfer = (transfer: Parameters<typeof imageFileFrom>[0], empty: string): void => {
    const file = imageFileFrom(transfer)
    if (file) loadShot(file)
    else setEdHint(empty)
  }

  /** The colour under the pointer on the screenshot, as hex; null when it is off the screenshot. */
  const shotAt = (cx: number, cy: number): string | null => {
    const image = shotRef.current
    if (!image) return null
    // The canvas is shown smaller than its pixels where the window asks for it; the pointer follows.
    const b = image.canvas.getBoundingClientRect()
    const p = imagePoint(
      { width: image.canvas.width, height: image.canvas.height },
      {
        left: b.left + image.canvas.clientLeft,
        top: b.top + image.canvas.clientTop,
        width: image.canvas.clientWidth || b.width,
        height: image.canvas.clientHeight || b.height,
      },
      { x: cx, y: cy },
    )
    return p ? shotColor(image, p.x, p.y) : null
  }

  const loupeAt = (cx: number, cy: number, color: string | null, text: string): void => {
    const pos = loupePosition(
      { x: cx, y: cy },
      { width: loupeRef.current?.offsetWidth || 190, height: loupeRef.current?.offsetHeight || 44 },
      { width: window.innerWidth, height: window.innerHeight },
    )
    setLoupe({ x: pos.x, y: pos.y, color, text })
  }

  const pickTarget = (cx: number, cy: number): Point | null => {
    const cBox = canvasRef.current?.getBoundingClientRect()
    const bBox = bodyRef.current?.getBoundingClientRect()
    const inView = (r: DOMRect, box: DOMRect) =>
      cx >= Math.max(r.left, box.left) && cx <= Math.min(r.right, box.right) && cy >= Math.max(r.top, box.top) && cy <= Math.min(r.bottom, box.bottom)
    if (cBox && bBox && inView(cBox, bBox)) {
      return clientToPage({ x: cx, y: cy }, { left: cBox.left, top: cBox.top, width: cBox.width || refWidth }, refWidth)
    }
    const sBox = sideRef.current?.getBoundingClientRect()
    const cf = miniShellRef.current?.querySelector('.cf')?.getBoundingClientRect()
    const clip = miniShellRef.current?.querySelector('.cf-clip')?.getBoundingClientRect() ?? cf
    const strip = miniShellRef.current?.querySelector('.cf-strip')?.getBoundingClientRect()
    if (sBox && cf && clip && clip.width > 0 && clip.height > 0) {
      const winBox = new DOMRect(cf.left, cf.top, cf.width, Math.max(0, (strip?.top ?? cf.bottom) - cf.top))
      if (inView(winBox, sBox)) {
        return {
          x: rect.x + ((cx - clip.left) / clip.width) * rect.w,
          y: rect.y + ((cy - clip.top) / clip.height) * rect.h,
        }
      }
    }
    return null
  }

  const onCatchMove = (e: ReactPointerEvent<HTMLDivElement>): void => {
    if (!eyedrop) return
    if (e.target instanceof Element && e.target.closest('.pk-ed-tools')) {
      setLoupe(null)
      return
    }
    if (tier === 'shot') {
      const color = shotAt(e.clientX, e.clientY)
      if (color) loupeAt(e.clientX, e.clientY, color, `${color} · 点击取色`)
      else setLoupe(null)
      return
    }
    const doc = sameOriginDoc(pageFrameRef.current)
    const p = pickTarget(e.clientX, e.clientY)
    let color: string | null = null
    let text = '移到左侧页面或右侧预览卡上'
    if (p) {
      if (!doc?.defaultView) {
        text = '这个页面读不到像素，请点色块指定'
      } else {
        const W = doc.defaultView.innerWidth
        const H = doc.defaultView.innerHeight
        if (p.x < 0 || p.y < 0 || p.x >= W || p.y >= H) {
          text = '这一点在页面之外'
        } else {
          const c = pixelColor(doc, p.x, p.y)
          if (c.unknown) {
            text = '这里是图片或矢量元素，读不到像素'
          } else {
            color = toHex(c)
            text = `${color} · 点击取色`
          }
        }
      }
    }
    loupeAt(e.clientX, e.clientY, color, text)
  }

  const onCatchDown = (e: ReactPointerEvent<HTMLDivElement>): void => {
    if (!eyedrop || e.button !== 0) return
    if (e.target instanceof Element && e.target.closest('.pk-ed-tools')) return
    e.preventDefault()
    const side = eyedrop
    if (tier === 'shot') {
      const hex = shotAt(e.clientX, e.clientY)
      if (!hex) {
        setEdHint('请在截图上点一下取色；要换一张，点「换一张截图」。')
        return
      }
      const note =
        side === 'all'
          ? `已从截图快速填充 ${hex}（${MODE_LABEL[activeMode]}方案四边）。`
          : `已从截图取色 ${hex}（${MODE_LABEL[activeMode]}方案 · ${EDGE_LABEL[side]}）。`
      applyEdgeColor(side, hex, note)
      setEyedrop(null)
      setLoupe(null)
      return
    }
    const doc = sameOriginDoc(pageFrameRef.current)
    const p = pickTarget(e.clientX, e.clientY)
    if (!p) {
      setEdHint('请在左侧页面或右侧预览卡上点一下取色')
      return
    }
    if (!doc?.defaultView) {
      setEdHint('这个页面读不到像素，请用系统吸管或点色块指定')
      return
    }
    const W = doc.defaultView.innerWidth
    const H = doc.defaultView.innerHeight
    if (p.x < 0 || p.y < 0 || p.x >= W || p.y >= H) {
      setEdHint('这一点在页面之外，换一处再点')
      return
    }
    const c = pixelColor(doc, p.x, p.y)
    if (c.unknown) {
      setEdHint('这里是图片或矢量元素，读不到像素；请用系统吸管或点色块')
      return
    }
    const hex = toHex(c)
    applyEdgeColor(side, hex)
    setEyedrop(null)
    setLoupe(null)
  }

  // ---- what the pointer does on the page ----

  const pointOf = (e: { clientX: number; clientY: number }): Point => {
    const b = canvasRef.current?.getBoundingClientRect()
    return clientToPage({ x: e.clientX, y: e.clientY }, { left: b?.left ?? 0, top: b?.top ?? 0, width: b?.width || refWidth }, refWidth)
  }

  const onDown = (e: ReactPointerEvent<HTMLDivElement>): void => {
    if (eyedrop !== null) return
    if (drag.current !== null) return // one pointer draws at a time
    if (e.pointerType === 'mouse' && e.button !== 0) return
    const el = e.target instanceof HTMLElement ? e.target : null
    const p = pointOf(e)
    const handle = el?.closest<HTMLElement>('[data-handle]')?.dataset.handle as Handle | undefined
    drag.current = handle
      ? { mode: 'resize', handle, start: p, rect, moved: false }
      : el?.closest('.pk-rect')
        ? { mode: 'move', start: p, rect, moved: false }
        : { mode: 'draw', start: p, rect, moved: false }
    // The focus stays in the dialog: the overlay is not a stop for Tab, but it can hold the focus.
    e.currentTarget.focus({ preventScroll: true })
    e.currentTarget.setPointerCapture(e.pointerId)
    if (drag.current.mode === 'draw') setRect(drawRect(p, p, ratio, page))
    setDragging(true)
    e.preventDefault()
  }

  const onMove = (e: ReactPointerEvent<HTMLDivElement>): void => {
    const d = drag.current
    if (!d) return
    const p = pointOf(e)
    if (Math.hypot(p.x - d.start.x, p.y - d.start.y) > 3) d.moved = true
    if (!d.moved) return
    if (d.mode === 'resize') setRect(resizeRect(d.rect, d.handle, p, ratio, page))
    else if (d.mode === 'move') setRect(moveRect(d.rect, p.x - d.start.x, p.y - d.start.y, page))
    else setRect(drawRect(d.start, p, ratio, page))
  }

  const onUp = (): void => {
    const d = drag.current
    drag.current = null
    // A pointer that never went down here ends nothing: one the eyedropper's layer took, whose going up lands here once that layer is gone.
    if (!d) return
    setDragging(false)
    // A tap on the page, not a drag: nothing was selected afresh.
    if (d.mode === 'draw' && !d.moved) {
      setRect(d.rect)
      return
    }
    if (mode === 'free') {
      if (d.moved) {
        setSchemes({})
        setManual({})
        requestAnimationFrame(() => sampleEdgesFromFrame(rect, {}, activeMode, { resetAllSchemes: true }))
      }
    }
  }

  // ---- what the controls do ----

  /** What another size starts from: the region it already has, else the usual width. */
  const cropOfNext = (next: WidgetSize): { width: number; crop: WidgetCrop | null } => {
    const c = cropFor(regionOf(app, next)?.embed, next)
    return { width: c?.ref_width ?? DEFAULT_REF, crop: c }
  }
  const chooseSize = (next: WidgetSize): void => {
    if (next === size) return
    const saved = cropOfNext(next)
    const nextLocked = cardRatio(cardBox(next, cell, gap, phone))
    const nextMode = isFreeCrop(saved.crop, nextLocked) ? 'free' : 'lock'
    const nextRect = saved.crop ? fromCrop(saved.crop) : initialRect(nextLocked, { width: saved.width, height: PICKER_PAGE_HEIGHT })
    const nextSchemes = initialSchemesForCrop(saved.crop, activeMode)
    setEyedrop(null)
    setLoupe(null)
    setSize(next)
    setMode(nextMode)
    setRefWidth(saved.width)
    setRefText(String(saved.width))
    setRefBad(false)
    setRect(nextRect)
    setFill(saved.crop?.fill ?? 'edge')
    setSchemes(nextSchemes)
    setManual({})
    setEdHint('')
    if (nextMode === 'free' && !hasEdges(nextSchemes[activeMode]?.edges)) {
      requestAnimationFrame(() => sampleEdgesFromFrame(nextRect, {}, activeMode))
    }
  }

  const switchMode = (next: 'lock' | 'free'): void => {
    setEyedrop(null)
    setLoupe(null)
    setMode(next)
    if (next === 'lock') {
      setRect((r) => toRatio(r, locked, page))
    } else if (!hasEdges(edges)) {
      requestAnimationFrame(() => sampleEdgesFromFrame(rect, manual, activeMode))
    }
  }

  const takeRef = (width: number): void => {
    setRefText(String(width))
    setRefBad(false)
    if (width === refWidth) return
    const nextRect = constrainRect(rect, ratio, { width, height: PICKER_PAGE_HEIGHT })
    setRefWidth(width)
    setRect(nextRect)
    if (mode === 'free') {
      setSchemes({})
      setManual({})
      window.setTimeout(() => sampleEdgesFromFrame(nextRect, {}, activeMode, { resetAllSchemes: true }), 60)
    }
  }
  const commitRef = (): void => {
    const t = refText.trim()
    const n = Number(t)
    if (t !== '' && Number.isInteger(n) && n >= REF_WIDTH_RANGE.min && n <= REF_WIDTH_RANGE.max) takeRef(n)
    else setRefBad(true)
  }
  const fit = (): void => {
    const nextRect = fitWidth(rect, ratio, page)
    setRect(nextRect)
    if (mode === 'free') {
      setSchemes({})
      setManual({})
      requestAnimationFrame(() => sampleEdgesFromFrame(nextRect, {}, activeMode, { resetAllSchemes: true }))
    }
  }
  const save = (): void => {
    if (!canSave || saving) return
    setSaving(true)
    Promise.resolve(
      onSaved({
        size,
        crop: toCrop(rect, refWidth, fitMode, fitMode === 'contain' ? { fill, schemes } : undefined),
      }),
    )
      .catch(() => {})
      .finally(() => {
        if (alive.current) setSaving(false)
      })
  }

  // A press of Escape ends a colour being picked before it ends anything else.
  const escape = (): void => {
    if (eyedrop !== null) {
      cancelEyedrop()
      return
    }
    onClose()
  }

  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>): void => {
    if (e.key === 'Escape') {
      e.preventDefault()
      escape()
      return
    }
    if (e.key !== 'Tab') return
    const root = dialogRef.current
    if (!root) return
    const stops = [...root.querySelectorAll<HTMLElement>('button,input,select,textarea')].filter(
      (el) => !el.hasAttribute('disabled') && el.tabIndex >= 0 && el.getClientRects().length > 0,
    )
    const firstStop = stops[0]
    const lastStop = stops[stops.length - 1]
    const active = document.activeElement
    if (e.shiftKey && (active === firstStop || active === root)) {
      e.preventDefault()
      lastStop?.focus()
    } else if (!e.shiftKey && active === lastStop) {
      e.preventDefault()
      firstStop?.focus()
    }
  }

  // Made anew on every render, as `escape` closes over what is current now.
  useImperativeHandle(ref, () => ({ escape }))

  // ---- what is drawn ----

  const r = rect
  const dims: Record<string, [number, number, number, number]> = {
    n: [0, 0, page.width, r.y],
    s: [0, r.y + r.h, page.width, page.height - r.y - r.h],
    w: [0, r.y, r.x, r.h],
    e: [r.x + r.w, r.y, page.width - r.x - r.w, r.h],
  }
  const coords = `${Math.round(r.x)}, ${Math.round(r.y)} · ${Math.round(r.w)}×${Math.round(r.h)}${mode === 'free' ? ' · 自由' : ''}`
  // The card is shown at its real size; when the column is too narrow for that, smaller, and it says so.
  const columnWidth = Math.min(Math.max(Math.min(card.width, 520) + 38, 340), 620)
  const previewK = Math.min(1, Math.max(0.1, ((availWidth || columnWidth) - 32) / card.width))
  const bandsText =
    mode === 'free' && contain
      ? [contain.top > 0.5 ? `上下各 ${Math.round(contain.top)}px` : '', contain.left > 0.5 ? `左右各 ${Math.round(contain.left)}px` : '']
          .filter(Boolean)
          .join(' · ')
      : ''
  const fitNote =
    level === 'tiny'
      ? '文字会明显偏小。建议让 agent 为这个尺寸制作组件。'
      : level === 'large'
        ? '放大得比较多，页面会发虚；把选框拉大一些会更清楚。'
        : mode === 'free'
          ? bandsText
            ? `选区等比完整居中显示；留白用「${fill === 'edge' ? '边缘取色延展' : '卡片底色'}」填充。`
            : '选区比例与卡片一致：等比完整填满，没有留白。'
          : '选框与卡片同比例：框里的内容原样填满卡片。'
  const mark = app.icon.type === 'emoji' && app.icon.emoji ? app.icon.emoji : [...app.name][0]
  const blocked =
    target.kind === 'mixed'
      ? '这个页面是 HTTP 的，在 HTTPS 的主屏里打不开（混合内容）。给这个应用设置远程地址后再试。'
      : '这个应用没有可以框选的页面地址。先在「预览」里填一个预览地址。'
  // Whether the eyedropper is reading a screenshot now, and whether it is still waiting for one.
  const onShot = eyedrop !== null && tier === 'shot'
  const shotWaiting = onShot && shot === null

  useEffect(() => {
    if (!onShot) return
    const onWinPaste = (e: ClipboardEvent) => {
      const file = imageFileFrom(e.clipboardData)
      if (!file) {
        setEdHint('剪贴板里没有图片：先截图，再粘贴；或点「选择截图文件」。')
        return
      }
      e.preventDefault()
      loadShot(file)
    }
    window.addEventListener('paste', onWinPaste)
    return () => window.removeEventListener('paste', onWinPaste)
  }, [onShot, loadShot])

  return createPortal(
    <div
      className="pk-scrim"
      onClick={(e) => {
        if (e.target === e.currentTarget && eyedrop === null) onClose()
      }}
    >
      <div
        ref={dialogRef}
        className="pk-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        onKeyDown={onKeyDown}
        onDragOver={(e: ReactDragEvent<HTMLDivElement>) => {
          // Saying the drop is taken is what lets one happen.
          if (onShot) e.preventDefault()
        }}
        onDrop={(e: ReactDragEvent<HTMLDivElement>) => {
          if (!onShot) return
          e.preventDefault()
          takeTransfer(e.dataTransfer, '拖进来的不是图片：请拖一张截图（PNG、JPG）。')
        }}
        style={{ '--pk-side': `${columnWidth}px` } as CSSProperties}
      >
        <div className="pk-top">
          <b id={titleId}>
            框选 · {app.name} · {size.toUpperCase()}
          </b>
          <div className="pk-seg" role="group" aria-label="尺寸">
            {SIZES.map((s) => {
              const open = sizes.includes(s)
              return (
                <button
                  key={s}
                  type="button"
                  className={s === size ? 'on' : undefined}
                  aria-pressed={s === size}
                  disabled={!open}
                  title={open ? undefined : `${s.toUpperCase()} 已由别的组件占用；先移除它`}
                  onClick={() => chooseSize(s)}
                >
                  {s.toUpperCase()}
                </button>
              )
            })}
          </div>
          <div className="pk-seg" role="group" aria-label="选框比例">
            <button type="button" className={mode === 'lock' ? 'on' : undefined} aria-pressed={mode === 'lock'} onClick={() => switchMode('lock')}>
              锁定比例
            </button>
            <button type="button" className={mode === 'free' ? 'on' : undefined} aria-pressed={mode === 'free'} onClick={() => switchMode('free')}>
              自由尺寸
            </button>
          </div>
          <span className="pk-spacer" />
          <button type="button" className="btn" onClick={fit}>
            {mode === 'free' ? '选区贴满页面宽度' : '贴合页面宽度'}
          </button>
          <button type="button" className="btn" onClick={onClose}>
            取消
          </button>
          <button type="button" className="btn pri" disabled={!canSave || saving} onClick={save}>
            {saving ? '保存中…' : '保存到卡片'}
          </button>
        </div>
        <div className="pk-main">
          <div ref={bodyRef} className="pk-body">
            {target.kind === 'url' ? (
              <div ref={canvasRef} className={eyedrop ? 'pk-canvas is-eyedropping' : 'pk-canvas'} style={{ width: page.width, height: page.height }}>
                <iframe
                  ref={pageFrameRef}
                  className="pk-page"
                  title="目标页面"
                  tabIndex={-1}
                  sandbox={pageSandbox}
                  src={pageDoc === undefined ? pageUrl : undefined}
                  srcDoc={pageDoc}
                  onLoad={() => {
                    setPageReadable(sameOriginDoc(pageFrameRef.current) !== null)
                    if (mode === 'free' && !hasEdges(edges)) {
                      sampleEdgesFromFrame(rect, manual, activeMode)
                    }
                  }}
                />
                <div
                  className={dragging ? 'pk-overlay is-dragging' : 'pk-overlay'}
                  tabIndex={-1}
                  onPointerDown={onDown}
                  onPointerMove={onMove}
                  onPointerUp={onUp}
                  onPointerCancel={onUp}
                >
                  {(['n', 's', 'w', 'e'] as const).map((d) => {
                    const [left, top, width, height] = dims[d]
                    return <i key={d} className="pk-dim" style={{ left, top, width, height }} />
                  })}
                  <div
                    className={r.y < 32 ? 'pk-rect is-low' : 'pk-rect'}
                    style={{ left: r.x, top: r.y, width: r.w, height: r.h }}
                  >
                    <span className="pk-coords">{coords}</span>
                    <span className="pk-guides" aria-hidden="true">
                      <i className="v1" />
                      <i className="v2" />
                      <i className="h1" />
                      <i className="h2" />
                    </span>
                    {HANDLES.map((h) => (
                      <span key={h} className={`pk-handle ${h}`} data-handle={h} />
                    ))}
                  </div>
                </div>
              </div>
            ) : (
              <p className="pk-nopage">{blocked}</p>
            )}
          </div>
          <div ref={sideRef} className="pk-side">
            <div className="pk-side-in" ref={innerRef}>
              <h4>操作</h4>
              <p>
                拖选框内<b>移动</b>；拖四角<b>等比缩放</b>；拖四边中点<b>调整</b>；空白处拖动<b>重新框选</b>。按住 <b>Shift</b>{' '}
                临时切换比例锁定。
              </p>
              <p className={level === 'tiny' ? 'pk-warn' : undefined}>{fitNote}</p>
              <h4>页面宽度</h4>
              <div className="pk-row">
                <div className="pk-seg" role="group" aria-label="页面宽度的预设">
                  {REF_WIDTHS.map((w) => (
                    <button key={w} type="button" className={w === refWidth ? 'on' : undefined} aria-pressed={w === refWidth} onClick={() => takeRef(w)}>
                      {w}
                    </button>
                  ))}
                </div>
                <label className="pk-ref">
                  <input
                    className={refBad ? 'pk-inp is-bad' : 'pk-inp'}
                    inputMode="numeric"
                    aria-invalid={refBad || undefined}
                    aria-label="页面宽度"
                    value={refText}
                    onChange={(e) => {
                      setRefText(e.target.value)
                      setRefBad(false)
                    }}
                    onBlur={commitRef}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        commitRef()
                      }
                    }}
                  />
                  px
                </label>
              </div>
              <p className="pk-hint">
                {refBad
                  ? `填 ${REF_WIDTH_RANGE.min}–${REF_WIDTH_RANGE.max} 之间的整数。`
                  : '裁剪按这个宽度记下；卡片上照同样的宽度排版，再按显示比例缩放。'}
              </p>
              <h4>
                {previewK < 1
                  ? `实时效果（这里放不下，按 ${Math.round(previewK * 100)}% 缩小；主屏上是真实大小）`
                  : '实时效果（主屏上的真实大小）'}
              </h4>
              {target.kind === 'url' && (
                <div
                  ref={miniShellRef}
                  className="pk-shell"
                  style={{ width: Math.round(card.width * previewK), height: Math.round(card.height * previewK) }}
                >
                  <div className="pk-mini" style={{ width: card.width, height: card.height, transform: `scale(${previewK})` }}>
                    <CropFrame
                      appId={app.id}
                      name={region?.name ?? size}
                      size={size}
                      src={pageUrl}
                      crop={crop}
                      appName={app.name}
                      mark={mark}
                      pageOrigin={pageOrigin}
                    />
                  </div>
                </div>
              )}
              <div className="pk-read">
                <div className="pk-line">
                  <span>卡片</span>
                  <b>{sizeText(card.width, card.height)}</b>
                </div>
                <div className="pk-line">
                  <span>显示比例</span>
                  <b>{Math.round(k * 100)}%</b>
                  <span className={`pk-pill pk-${level}`}>{scaleText(level)}</span>
                </div>
                {bandsText && (
                  <div className="pk-line">
                    <span>留白</span>
                    <b>{bandsText}</b>
                    <button
                      type="button"
                      className={eyedrop === 'all' ? 'pk-icon-btn is-active' : 'pk-icon-btn'}
                      title="留白快速填充"
                      aria-label="留白快速填充"
                      onClick={() => startEyedrop('all')}
                    >
                      <EyedropperIcon />
                    </button>
                  </div>
                )}
              </div>
              {mode === 'free' && (
                <div className="pk-fill-panel">
                  <h4>留白填充</h4>
                  <div className="pk-seg pk-seg-full" role="group" aria-label="留白填充方式">
                    <button type="button" className={fill === 'edge' ? 'on' : undefined} aria-pressed={fill === 'edge'} onClick={() => setFill('edge')}>
                      边缘取色延展
                    </button>
                    <button type="button" className={fill === 'card' ? 'on' : undefined} aria-pressed={fill === 'card'} onClick={() => setFill('card')}>
                      卡片底色
                    </button>
                  </div>
                  {fill === 'edge' && (
                    <>
                      <div className="pk-schemes" aria-label="亮暗配色方案">
                        {COLOR_MODES.map((m) => {
                          const sc = schemes[m]
                          const isCurrent = m === activeMode
                          const saved = hasEdges(sc?.edges)
                          return (
                            <div key={m} className={isCurrent ? 'pk-scheme is-current' : 'pk-scheme'}>
                              <i className={saved ? 'pk-scheme-dot' : 'pk-scheme-dot is-empty'} style={{ background: schemePreviewBg(sc) }} aria-hidden="true" />
                              <div className="pk-scheme-meta">
                                <span className="pk-scheme-title">
                                  {MODE_LABEL[m]}方案
                                  {isCurrent && <em className="pk-scheme-tag">当前编辑</em>}
                                </span>
                                <span className="pk-scheme-sub">{schemeStatusText(sc)}</span>
                              </div>
                            </div>
                          )
                        })}
                      </div>
                      <p className="pk-hint">
                        当前系统为{MODE_LABEL[activeMode]}，正在编辑{MODE_LABEL[activeMode]}方案；{MODE_LABEL[otherMode]}未设置时主屏自动用卡片底色兜底。
                      </p>
                      <div className="pk-edge-rows">
                        {EDGE_SIDES.map((s) => {
                          const edge = edges?.[s]
                          const isFlashing = flashSide === s || flashSide === 'all'
                          return (
                            <div
                              key={s}
                              className={`pk-edge-row${pageReadable && sysPicker ? ' has-sys' : ''}${isFlashing ? ' is-flash' : ''}`}
                            >
                              <span>{EDGE_LABEL[s]}</span>
                              <button
                                type="button"
                                className={eyedrop === s ? 'pk-swatch is-active' : 'pk-swatch'}
                                title="点击指定纯色"
                                aria-label={`${EDGE_LABEL[s]}颜色`}
                                style={{ background: swatchBg(edge) }}
                                onClick={(e) => openColorInput(s, e.currentTarget)}
                              />
                              <button
                                type="button"
                                className={eyedrop === s ? 'pk-btn-xs pk-btn-ed is-active' : 'pk-btn-xs pk-btn-ed'}
                                onClick={() => startEyedrop(s)}
                              >
                                <EyedropperIcon />
                                <span>吸管</span>
                              </button>
                              <span className="pk-ed-val">{edgeValueText(edge)}</span>
                              {pageReadable && sysPicker && (
                                <button type="button" className="pk-btn-xs" onClick={() => void runSystemPick(s)}>
                                  系统吸管
                                </button>
                              )}
                            </div>
                          )
                        })}
                      </div>
                      {/* Off a page that cannot be read there is nothing to sample; the eyedropper and the swatch are the way. */}
                      <button
                        type="button"
                        className="pk-btn-sm"
                        disabled={!pageReadable}
                        title={pageReadable ? undefined : '浏览器不允许直接读取这个页面上的颜色，自动取色用不了；请用吸管或色块。'}
                        onClick={() => sampleEdgesFromFrame(rect, manual, activeMode, { forceClearManual: true })}
                      >
                        自动取色四边（{MODE_LABEL[activeMode]}）
                      </button>
                      {edHint && <p className="pk-hint">{edHint}</p>}
                    </>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
        <input
          ref={colorInputRef}
          type="color"
          className="pk-color-input"
          tabIndex={-1}
          aria-hidden="true"
          onChange={(e) => {
            const side = colorTargetRef.current
            if (side) applyEdgeColor(side, e.target.value, `已指定 ${e.target.value.toUpperCase()}（${EDGE_LABEL[side]}）。`)
          }}
        />
        <input
          ref={shotInputRef}
          type="file"
          accept="image/*"
          className="pk-file-input"
          tabIndex={-1}
          aria-hidden="true"
          onChange={(e) => {
            const file = e.target.files?.[0]
            // Cleared, so that choosing the same picture again is a change again.
            e.target.value = ''
            if (file) loadShot(file)
          }}
        />
        {eyedrop !== null && (
          <div
            className={shotWaiting ? 'pk-catch is-waiting' : 'pk-catch'}
            onPointerMove={onCatchMove}
            onPointerLeave={() => setLoupe(null)}
            onPointerDown={onCatchDown}
          >
            <div className="pk-ed-banner">
              {onShot
                ? shotWaiting
                  ? `${eyedrop === 'all' ? `留白快速填充（${MODE_LABEL[activeMode]}方案）` : `吸管取色中（${MODE_LABEL[activeMode]} · ${EDGE_LABEL[eyedrop]}）`} · 截一张这个页面的图，粘贴到这里或拖进来 · Esc 取消`
                  : `${eyedrop === 'all' ? `留白快速填充（${MODE_LABEL[activeMode]}方案）` : `吸管取色中（${MODE_LABEL[activeMode]} · ${EDGE_LABEL[eyedrop]}）`} · 在截图上点一下取色 · Esc 取消`
                : `${eyedrop === 'all' ? `留白快速填充（${MODE_LABEL[activeMode]}方案）` : `吸管取色中（${MODE_LABEL[activeMode]} · ${EDGE_LABEL[eyedrop]}）`} · 在左侧页面或右侧预览卡上点一下 · Esc 取消`}
            </div>
            {onShot && (
              <div className="pk-ed-tools">
                <div className="pk-ed-tools-row">
                  <button type="button" className="pk-btn-xs" onClick={() => shotInputRef.current?.click()}>
                    {shotWaiting ? '选择截图文件' : '换一张截图'}
                  </button>
                  <button type="button" className="pk-btn-xs" onClick={cancelEyedrop}>
                    取消
                  </button>
                </div>
                {shotWaiting && (
                  <p className="pk-ed-note">
                    <span className="pk-ed-note-desk">截图：macOS ⇧⌘4 · Windows Win+Shift+S · </span>
                    iPhone / iPad 电源键＋音量上键
                  </p>
                )}
              </div>
            )}
            {onShot && shot !== null && <div ref={mountShot} className="pk-shot" />}
          </div>
        )}
      </div>
      {eyedrop !== null && loupe !== null && (
        <div ref={loupeRef} className={loupe.color ? 'pk-loupe' : 'pk-loupe is-off'} style={{ left: loupe.x, top: loupe.y }} aria-hidden="true">
          <i style={{ background: loupe.color ?? 'transparent' }} />
          <span>{loupe.text}</span>
        </div>
      )}
    </div>,
    document.body,
  )
}
