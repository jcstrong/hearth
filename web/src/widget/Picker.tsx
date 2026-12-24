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
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
  type Ref,
  type WheelEvent as ReactWheelEvent,
} from 'react'
import { createPortal } from 'react-dom'
import { useBoardGeometry } from '../home/geometry'
import { refocus } from '../home/keyboard'
import { usePrefersDark } from '../icon/useIconMetrics'
import {
  CROP_ENGINE_LABEL,
  HANDLES,
  PICKER_PAGE_HEIGHT,
  REF_HEIGHTS,
  REF_HEIGHT_RANGE,
  REF_WIDTHS,
  REF_WIDTH_RANGE,
  TIME_STRIP,
  cardBox,
  cardRatio,
  clampRefHeight,
  clientToPage,
  constrainRect,
  cropContain,
  cropFor,
  cropProblem,
  cropRectOf,
  detectCropEngine,
  displayScale,
  drawRect,
  expandRefHeight,
  fitWidth,
  fromCrop,
  hasCrossEngineContext,
  initialRect,
  isCropRefinement,
  isFreeCrop,
  mergeCropForEngine,
  moveRect,
  otherAdaptedEngines,
  resizeRect,
  resolveCropForEngine,
  sameRect,
  scaleLevel,
  scaleText,
  sizeText,
  toCrop,
  toRatio,
  trimRefHeight,
  type CropSaveScope,
  type Handle,
  type Point,
  type Rect,
} from '../lib/crop'
import {
  EDGE_LABEL,
  EDGE_SIDES,
  applyManualEdge,
  applySchemeToBothModes,
  applyUniformEdgeColor,
  autoEdges,
  hasEdges,
  initialSchemesForCrop,
  manualFromScheme,
  sameOriginDoc,
  schemePreviewBg,
  swatchBg,
  type EdgeSide,
} from '../lib/cropColor'
import { EMBED_SANDBOX, embedSandbox, resolveEmbed } from '../lib/embed'
import { t, useLocale } from '../i18n'
import { phoneEyedropHint } from '../lib/eyedrop'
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
import { pickerDeclaredUrl } from '../settings/preview'
import { servesSize } from '../lib/widget'
import { showToast } from '../state/store'
import { CropFrame } from './CropFrame'
import './picker.css'

// The picker: where on an app's page the region of a size lies. In locked
// mode the selection has the proportion of that size's card (without its time
// strip). In free-ratio mode any proportion can be framed, shown centred
// without clipping, with the margins filled either from the selection's four
// edges or with the card background. The colours of the edges are sampled
// automatically when Hearth can read the frame's document, and can always be
// chosen via the color picker on any swatch or eyedropper button (plus the
// browser's own EyeDropper when available). On a phone the eyedropper opens
// nothing: it says where a colour is picked instead.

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
  url: string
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
const MODE_LABEL: Record<CropColorMode, string> = {
  get light() {
    return t('picker.mode.light')
  },
  get dark() {
    return t('picker.mode.dark')
  },
}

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
  if (!edge) return t('picker.edge.unset')
  return edge.kind === 'flat' ? edge.c : t('picker.edge.gradient', { count: edge.stops.length })
}

function schemeStatusText(scheme: CropEdgeScheme | undefined): string {
  if (!scheme || !hasEdges(scheme.edges)) return t('picker.scheme.unset')
  return scheme.source === 'auto' ? t('picker.scheme.auto') : t('picker.scheme.manual')
}

const hasManualScheme = (scheme: CropEdgeScheme | undefined): boolean =>
  scheme?.source === 'manual' && hasEdges(scheme.edges)

function readableContentHeight(doc: Document, curHeight: number): number {
  let h = Math.max(doc.documentElement?.scrollHeight ?? 0, doc.body?.scrollHeight ?? 0)
  if (doc.body) {
    for (const el of doc.body.querySelectorAll<HTMLElement>('*')) {
      if (el.clientHeight >= curHeight * 0.4 && el.scrollHeight > el.clientHeight + 2) {
        h = Math.max(h, curHeight + (el.scrollHeight - el.clientHeight))
      }
    }
  }
  return h
}

export function Picker({ ref, app, size: first, sizes, url, phone, onSaved, onClose }: PickerProps & { ref?: Ref<PickerHandle> }) {
  const titleId = useId()
  const confirmTitleId = useId()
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
  const currentEngine = useMemo(() => detectCropEngine(), [])

  const [size, setSize] = useState<WidgetSize>(first)
  const region = regionOf(app, size)
  const rawSavedCrop = cropFor(region?.embed, size)
  const savedCrop = useMemo(() => resolveCropForEngine(rawSavedCrop, currentEngine), [rawSavedCrop, currentEngine])
  const card = useMemo(() => cardBox(size, cell, gap, phone), [size, cell, gap, phone])
  // The proportion of the card's page area when locked.
  const locked = cardRatio(card)
  const firstRawCrop = cropFor(regionOf(app, first)?.embed, first)
  const firstCrop = resolveCropForEngine(firstRawCrop, currentEngine)
  const firstHeight = clampRefHeight(firstCrop?.ref_height ?? PICKER_PAGE_HEIGHT)
  const [mode, setMode] = useState<'lock' | 'free'>(() => (isFreeCrop(firstCrop, cardRatio(cardBox(first, cell, gap, phone))) ? 'free' : 'lock'))
  const [refWidth, setRefWidth] = useState(() => firstCrop?.ref_width ?? DEFAULT_REF)
  const [refHeight, setRefHeight] = useState(firstHeight)
  const [rect, setRect] = useState<Rect>(() =>
    firstCrop ? fromCrop(firstCrop) : initialRect(locked, { width: refWidth, height: firstHeight }),
  )
  const [manualScope, setManualScope] = useState<CropSaveScope | null>(null)
  const [fill, setFill] = useState<CropFillMode>(() => firstCrop?.fill ?? 'edge')
  const [schemes, setSchemes] = useState<CropSchemes>(() => initialSchemesForCrop(firstCrop, activeMode))
  const [manual, setManual] = useState<Partial<Record<EdgeSide, string>>>(() =>
    manualFromScheme(initialSchemesForCrop(firstCrop, activeMode)[activeMode]),
  )
  const [picking, setPicking] = useState<EyedropTarget | null>(null)
  const [confirmSave, setConfirmSave] = useState(false)
  const [edHint, setEdHint] = useState('')
  const [flashSide, setFlashSide] = useState<EyedropTarget | null>(null)
  const currentScheme = schemes[activeMode]
  const edges = currentScheme?.edges
  const corners = currentScheme?.corners
  const [pageReadable, setPageReadable] = useState(false)
  const [shift, setShift] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [saving, setSaving] = useState(false)
  const [refText, setRefText] = useState(String(refWidth))
  const [refBad, setRefBad] = useState(false)
  const [refHeightText, setRefHeightText] = useState(String(firstHeight))
  const [refHeightBad, setRefHeightBad] = useState(false)
  const [offscreenDir, setOffscreenDir] = useState<'above' | 'below' | null>(null)
  const [availWidth, setAvailWidth] = useState(0)

  useLocale()
  const bodyRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLDivElement>(null)
  const pageFrameRef = useRef<HTMLIFrameElement>(null)
  const innerRef = useRef<HTMLDivElement>(null)
  const dialogRef = useRef<HTMLDivElement>(null)
  const confirmDlgRef = useRef<HTMLDivElement>(null)
  const confirmPrimaryRef = useRef<HTMLButtonElement>(null)
  const colorInputRef = useRef<HTMLInputElement>(null)
  const colorTargetRef = useRef<EyedropTarget | null>(null)
  const pickingRef = useRef(false)
  // The modes whose colours were picked by hand while the picker is open and whose question is still
  // open. Only those make saving ask about the other mode; a scheme that came from the saved crop or
  // from the automatic sampling is stored as it is.
  const handPickedRef = useRef<Partial<Record<CropColorMode, true>>>({})
  const flashTimerRef = useRef<number | null>(null)
  const drag = useRef<Drag | null>(null)
  const lastPointerRef = useRef<{ clientX: number; clientY: number } | null>(null)
  const refHeightRef = useRef(firstHeight)
  const manualHeightRef = useRef(firstCrop !== null && firstHeight !== PICKER_PAGE_HEIGHT)
  const pendingScrollByRef = useRef(0)
  const pendingRevealRef = useRef<Rect | 'top' | null>(firstCrop ? fromCrop(firstCrop) : null)
  const rectRef = useRef(rect)
  const alive = useRef(true)

  const sysPicker = hasSystemEyeDropper()

  const page = useMemo(() => ({ width: refWidth, height: refHeight }), [refWidth, refHeight])
  const lockActive = mode === 'lock' ? !shift : shift
  const ratio = lockActive ? locked : 0
  const fitMode = mode === 'free' ? 'contain' : 'cover'
  const draft = useMemo(
    () => toCrop(rect, refWidth, fitMode, fitMode === 'contain' ? { fill, schemes } : undefined, refHeight),
    [rect, refWidth, refHeight, fitMode, fill, schemes],
  )
  const crossEngine = hasCrossEngineContext(rawSavedCrop, currentEngine)
  const autoScope: CropSaveScope =
    !crossEngine || (savedCrop !== null && !isCropRefinement(cropRectOf(savedCrop), cropRectOf(draft))) ? 'all' : 'engine'
  const saveScope: CropSaveScope = manualScope ?? autoScope
  const crop = useMemo(
    () => mergeCropForEngine(rawSavedCrop, draft, currentEngine, saveScope),
    [rawSavedCrop, draft, currentEngine, saveScope],
  )
  const contain = useMemo(
    () => (mode === 'free' ? cropContain({ width: card.width, height: card.height - TIME_STRIP }, rect) : null),
    [mode, card.width, card.height, rect],
  )
  const k = displayScale(card, rect, fitMode)
  const level = scaleLevel(k)
  // Where the page is loaded from on this device (lib/embed.ts); UI-created regions follow the app's current address.
  const declared = pickerDeclaredUrl(region, url)
  const widgetRemote = declared === region?.embed?.url ? region?.embed?.remote_url : undefined
  const target = resolveEmbed(app, declared, hostname, secure, widgetRemote, pageOrigin)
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
      const next = toRatio(r, locked, { width: refWidth, height: refHeight })
      return sameRect(next, r) ? r : next
    })
  }, [lockActive, locked, refWidth, refHeight])

  useLayoutEffect(() => {
    refHeightRef.current = refHeight
  }, [refHeight])

  useLayoutEffect(() => {
    rectRef.current = rect
  }, [rect])

  const updateOffscreen = useCallback(() => {
    const bodyEl = bodyRef.current
    const canvasEl = canvasRef.current
    if (!bodyEl || !canvasEl) return
    const bb = bodyEl.getBoundingClientRect()
    const cb = canvasEl.getBoundingClientRect()
    const visTop = bb.top - cb.top
    const visBottom = bb.bottom - cb.top
    if (visBottom <= visTop) {
      setOffscreenDir(null)
      return
    }
    const cur = rectRef.current
    if (cur.y + cur.h < visTop + 20) setOffscreenDir('above')
    else if (cur.y > visBottom - 20) setOffscreenDir('below')
    else setOffscreenDir(null)
  }, [])

  useLayoutEffect(() => {
    const el = bodyRef.current
    if (!el) return
    const reveal = pendingRevealRef.current
    if (reveal !== null) {
      pendingRevealRef.current = null
      pendingScrollByRef.current = 0
      if (reveal === 'top') {
        el.scrollTop = 0
      } else {
        const canvasEl = canvasRef.current
        if (canvasEl) {
          const bb = el.getBoundingClientRect()
          const cb = canvasEl.getBoundingClientRect()
          const visTop = bb.top - cb.top
          const visBottom = bb.bottom - cb.top
          if (reveal.y < visTop || reveal.y + reveal.h > visBottom) {
            const targetCenter = reveal.y + reveal.h / 2
            const canvasOffsetInScroll = cb.top - bb.top + el.scrollTop
            el.scrollTop = Math.max(0, Math.round(canvasOffsetInScroll + targetCenter - el.clientHeight / 2))
          }
        }
      }
      updateOffscreen()
      return
    }
    const delta = pendingScrollByRef.current
    if (delta !== 0) {
      pendingScrollByRef.current = 0
      el.scrollTop += delta
    }
    updateOffscreen()
  }, [refHeight, size, updateOffscreen])

  useLayoutEffect(() => {
    updateOffscreen()
  }, [rect, refWidth, updateOffscreen])

  useLayoutEffect(() => {
    const el = bodyRef.current
    if (!el || typeof ResizeObserver === 'undefined') return
    const ro = new ResizeObserver(updateOffscreen)
    ro.observe(el)
    return () => ro.disconnect()
  }, [updateOffscreen])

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

  // Focus the confirm overlay when it opens, and return focus to the dialog when it closes.
  useEffect(() => {
    if (confirmSave) confirmPrimaryRef.current?.focus({ preventScroll: true })
  }, [confirmSave])

  // ---- edge sampling & eyedropper ----

  const sampleEdgesFromFrame = useCallback(
    (
      targetRect: Rect,
      curManual: Partial<Record<EdgeSide, string>>,
      targetMode: CropColorMode,
      opts?: { forceClearManual?: boolean },
    ) => {
      const forceClearManual = opts?.forceClearManual ?? false
      const doc = sameOriginDoc(pageFrameRef.current)
      if (!doc) {
        setEdHint(t('picker.hint.unreadable'))
        return
      }
      const sampled = autoEdges(doc, targetRect)
      const nextEdges: CropEdges = { ...sampled.edges }
      const nextCorners: CropCorners = { ...sampled.corners }
      let hasManualEdge = false
      if (!forceClearManual) {
        for (const s of EDGE_SIDES) {
          const hex = curManual[s]
          if (hex) {
            nextEdges[s] = { kind: 'flat', c: hex }
            hasManualEdge = true
          }
        }
      } else {
        setManual({})
        delete handPickedRef.current[targetMode]
      }
      const nextScheme: CropEdgeScheme = {
        edges: nextEdges,
        corners: nextCorners,
        source: hasManualEdge ? 'manual' : 'auto',
      }
      setSchemes((prev) => ({ ...prev, [targetMode]: nextScheme }))
      const miss = EDGE_SIDES.filter((s) => !nextEdges[s]).map((s) => EDGE_LABEL[s])
      setEdHint(
        miss.length
          ? t('picker.hint.missingEdges', { edges: miss.join('、') })
          : t('picker.hint.autoSampled', { mode: MODE_LABEL[targetMode] }),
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
    setManual(manualFromScheme(schemes[activeMode]))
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
    handPickedRef.current[activeMode] = true
    if (target === 'all') {
      const next = applyUniformEdgeColor(upper)
      setSchemes((prev) => ({
        ...prev,
        [activeMode]: { edges: next.edges, corners: next.corners, source: 'manual' },
      }))
      setManual(next.manual)
      setFill('edge')
      flashRow('all')
      setEdHint(hintNote ?? t('picker.hint.filledAll', { hex: upper, mode: MODE_LABEL[activeMode] }))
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
        t('picker.hint.pickedEdge', { hex: upper, mode: MODE_LABEL[activeMode], edge: EDGE_LABEL[target] }),
    )
  }

  const openColorInput = (target: EyedropTarget, anchor?: HTMLElement | null): void => {
    colorTargetRef.current = target
    const cur = target === 'all' ? EDGE_SIDES.map((s) => edges?.[s]).find(Boolean) : edges?.[target]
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

  const startEyedrop = (target: EyedropTarget, anchor?: HTMLElement | null): void => {
    // A phone is told where to pick instead, whatever eyedropper its browser has: none reads the screen there.
    if (phone) {
      showToast(phoneEyedropHint(), { timeout: 8000 })
      return
    }
    const ED = (window as WindowWithEyeDropper).EyeDropper
    if (!ED) {
      openColorInput(target, anchor)
      return
    }
    if (pickingRef.current) return
    pickingRef.current = true
    setPicking(target)
    void new ED()
      .open()
      .then((res) => {
        if (!alive.current) return
        const upper = res.sRGBHex.toUpperCase()
        const note =
          target === 'all'
            ? t('picker.hint.eyedropAll', { hex: upper, mode: MODE_LABEL[activeMode] })
            : t('picker.hint.pickedEdge', { hex: upper, mode: MODE_LABEL[activeMode], edge: EDGE_LABEL[target] })
        applyEdgeColor(target, upper, note)
      })
      .catch((err: unknown) => {
        if (!alive.current) return
        const name = err instanceof Error ? err.name : ''
        if (name === 'AbortError') return
        openColorInput(target, anchor)
      })
      .finally(() => {
        pickingRef.current = false
        if (alive.current) setPicking(null)
      })
  }

  // ---- what the pointer does on the page ----

  const pointOf = useCallback(
    (e: { clientX: number; clientY: number }): Point => {
      const b = canvasRef.current?.getBoundingClientRect()
      return clientToPage({ x: e.clientX, y: e.clientY }, { left: b?.left ?? 0, top: b?.top ?? 0, width: b?.width || refWidth }, refWidth)
    },
    [refWidth],
  )

  const applyDragPoint = useCallback(
    (client: { clientX: number; clientY: number }): void => {
      const d = drag.current
      if (!d) return
      const p = pointOf(client)
      if (Math.hypot(p.x - d.start.x, p.y - d.start.y) > 3) d.moved = true
      if (!d.moved) return
      const curPage = { width: refWidth, height: refHeightRef.current }
      if (d.mode === 'resize') setRect(resizeRect(d.rect, d.handle, p, ratio, curPage))
      else if (d.mode === 'move') setRect(moveRect(d.rect, p.x - d.start.x, p.y - d.start.y, curPage))
      else setRect(drawRect(d.start, p, ratio, curPage))
    },
    [pointOf, ratio, refWidth],
  )

  const onDown = (e: ReactPointerEvent<HTMLDivElement>): void => {
    if (drag.current !== null) return // one pointer draws at a time
    if (e.pointerType === 'mouse' && e.button !== 0) return
    const el = e.target instanceof HTMLElement ? e.target : null
    const handle = el?.closest<HTMLElement>('[data-handle]')?.dataset.handle as Handle | undefined
    const inRect = Boolean(el?.closest('.pk-rect'))
    // On touch screens, swiping outside the selection box scrolls the page so below-the-fold regions can be reached.
    if (e.pointerType === 'touch' && !handle && !inRect) return
    const p = pointOf(e)
    lastPointerRef.current = { clientX: e.clientX, clientY: e.clientY }
    drag.current = handle
      ? { mode: 'resize', handle, start: p, rect, moved: false }
      : inRect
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
    if (!drag.current) return
    const ptr = { clientX: e.clientX, clientY: e.clientY }
    lastPointerRef.current = ptr
    applyDragPoint(ptr)
  }

  const onUp = (): void => {
    const d = drag.current
    drag.current = null
    lastPointerRef.current = null
    // A pointer that never went down here ends nothing: one the eyedropper's layer took, whose going up lands here once that layer is gone.
    if (!d) return
    setDragging(false)
    // A tap on the page, not a drag: nothing was selected afresh.
    if (d.mode === 'draw' && !d.moved) {
      setRect(d.rect)
      return
    }
    if (mode === 'free' && d.moved && !hasManualScheme(schemes[activeMode])) {
      if (sameOriginDoc(pageFrameRef.current) !== null) {
        requestAnimationFrame(() => sampleEdgesFromFrame(rectRef.current, {}, activeMode))
      }
    }
  }

  // Auto-scroll the page container (and grow height when reaching the bottom) while dragging near its top or bottom edge.
  useEffect(() => {
    if (!dragging) return
    let raf = 0
    const step = () => {
      const bodyEl = bodyRef.current
      const ptr = lastPointerRef.current
      const d = drag.current
      if (bodyEl && ptr && d && d.moved) {
        const bb = bodyEl.getBoundingClientRect()
        const zone = 44
        let vy = 0
        if (ptr.clientY < bb.top + zone) {
          vy = -Math.min(18, Math.ceil(((bb.top + zone - ptr.clientY) / zone) * 14))
        } else if (ptr.clientY > bb.bottom - zone) {
          vy = Math.min(18, Math.ceil(((ptr.clientY - (bb.bottom - zone)) / zone) * 14))
        }
        if (vy !== 0) {
          const prevScroll = bodyEl.scrollTop
          bodyEl.scrollTop += vy
          let movedScroll = bodyEl.scrollTop !== prevScroll
          if (!movedScroll && vy > 0) {
            const curH = refHeightRef.current
            const doc = sameOriginDoc(pageFrameRef.current)
            if (curH < REF_HEIGHT_RANGE.max && (doc === null || readableContentHeight(doc, curH) > curH + 2)) {
              const nextH = clampRefHeight(curH + vy)
              const added = nextH - curH
              if (added > 0) {
                refHeightRef.current = nextH
                pendingScrollByRef.current += added
                setRefHeight(nextH)
                setRefHeightText(String(nextH))
                setRefHeightBad(false)
                movedScroll = true
              }
            }
          }
          if (movedScroll) applyDragPoint(ptr)
        }
      }
      raf = window.requestAnimationFrame(step)
    }
    raf = window.requestAnimationFrame(step)
    return () => window.cancelAnimationFrame(raf)
  }, [dragging, applyDragPoint])

  const onBodyWheel = (e: ReactWheelEvent<HTMLDivElement>): void => {
    if (e.ctrlKey || e.metaKey) return
    if (e.deltaY <= 0 || Math.abs(e.deltaX) > Math.abs(e.deltaY)) return
    const el = bodyRef.current
    if (!el) return
    const curH = refHeightRef.current
    if (curH >= REF_HEIGHT_RANGE.max) return
    const doc = sameOriginDoc(pageFrameRef.current)
    if (doc !== null && readableContentHeight(doc, curH) <= curH + 2) return
    const rawDy = e.deltaMode === 1 ? e.deltaY * 32 : e.deltaMode === 2 ? e.deltaY * 360 : e.deltaY
    const remaining = Math.max(0, el.scrollHeight - el.clientHeight - el.scrollTop)
    if (rawDy <= remaining + 2) return
    const overflowDy = rawDy - remaining
    const nextH = clampRefHeight(curH + Math.max(1, Math.ceil(overflowDy)))
    const added = nextH - curH
    if (added <= 0) return
    refHeightRef.current = nextH
    pendingScrollByRef.current += added
    setRefHeight(nextH)
    setRefHeightText(String(nextH))
    setRefHeightBad(false)
  }

  // ---- what the controls do ----

  /** What another size starts from: the region it already has, else the usual width and height. */
  const cropOfNext = (next: WidgetSize): { width: number; height: number; crop: WidgetCrop | null } => {
    const c = resolveCropForEngine(cropFor(regionOf(app, next)?.embed, next), currentEngine)
    return {
      width: c?.ref_width ?? DEFAULT_REF,
      height: clampRefHeight(c?.ref_height ?? PICKER_PAGE_HEIGHT),
      crop: c,
    }
  }
  const chooseSize = (next: WidgetSize): void => {
    if (next === size) return
    const saved = cropOfNext(next)
    const nextLocked = cardRatio(cardBox(next, cell, gap, phone))
    const nextMode = isFreeCrop(saved.crop, nextLocked) ? 'free' : 'lock'
    const nextRect = saved.crop ? fromCrop(saved.crop) : initialRect(nextLocked, { width: saved.width, height: saved.height })
    const nextSchemes = initialSchemesForCrop(saved.crop, activeMode)
    refHeightRef.current = saved.height
    manualHeightRef.current = saved.crop !== null && saved.height !== PICKER_PAGE_HEIGHT
    pendingRevealRef.current = saved.crop ? nextRect : 'top'
    setSize(next)
    setMode(nextMode)
    setManualScope(null)
    setRefWidth(saved.width)
    setRefText(String(saved.width))
    setRefBad(false)
    setRefHeight(saved.height)
    setRefHeightText(String(saved.height))
    setRefHeightBad(false)
    setRect(nextRect)
    setFill(saved.crop?.fill ?? 'edge')
    setSchemes(nextSchemes)
    setManual(manualFromScheme(nextSchemes[activeMode]))
    handPickedRef.current = {}
    setEdHint('')
    if (nextMode === 'free' && !hasEdges(nextSchemes[activeMode]?.edges)) {
      requestAnimationFrame(() => sampleEdgesFromFrame(nextRect, {}, activeMode))
    }
  }

  const switchMode = (next: 'lock' | 'free'): void => {
    setMode(next)
    if (next === 'lock') {
      setRect((r) => toRatio(r, locked, page))
    } else if (!hasEdges(edges)) {
      requestAnimationFrame(() => sampleEdgesFromFrame(rect, manual, activeMode))
    }
  }

  const syncReadableHeight = useCallback((curWidth: number, curRatio: number): void => {
    if (manualHeightRef.current) return
    const doc = sameOriginDoc(pageFrameRef.current)
    if (!doc) return
    const fullH = readableContentHeight(doc, refHeightRef.current)
    if (fullH <= refHeightRef.current + 2) return
    const nextH = clampRefHeight(fullH)
    if (nextH === refHeightRef.current) return
    refHeightRef.current = nextH
    setRefHeight(nextH)
    setRefHeightText(String(nextH))
    setRefHeightBad(false)
    setRect((r) => constrainRect(r, curRatio, { width: curWidth, height: nextH }))
  }, [])

  const takeRef = (width: number): void => {
    setRefText(String(width))
    setRefBad(false)
    if (width === refWidth) return
    const nextRect = constrainRect(rect, ratio, { width, height: refHeight })
    setRefWidth(width)
    setRect(nextRect)
    window.setTimeout(() => {
      syncReadableHeight(width, ratio)
      if (mode === 'free' && !hasManualScheme(schemes[activeMode])) {
        if (sameOriginDoc(pageFrameRef.current) !== null) sampleEdgesFromFrame(nextRect, {}, activeMode)
      }
    }, 60)
  }
  const commitRef = (): void => {
    const t = refText.trim()
    const n = Number(t)
    if (t !== '' && Number.isInteger(n) && n >= REF_WIDTH_RANGE.min && n <= REF_WIDTH_RANGE.max) takeRef(n)
    else setRefBad(true)
  }
  const takeRefHeight = (height: number, opts?: { scrollBy?: number; manual?: boolean }): void => {
    const clamped = clampRefHeight(height)
    setRefHeightText(String(clamped))
    setRefHeightBad(false)
    if (opts?.manual ?? true) manualHeightRef.current = true
    if (clamped === refHeightRef.current) return
    refHeightRef.current = clamped
    if (opts?.scrollBy) pendingScrollByRef.current += opts.scrollBy
    const nextRect = constrainRect(rect, ratio, { width: refWidth, height: clamped })
    setRefHeight(clamped)
    setRect(nextRect)
    if (mode === 'free' && !sameRect(nextRect, rect) && !hasManualScheme(schemes[activeMode])) {
      window.setTimeout(() => {
        if (sameOriginDoc(pageFrameRef.current) !== null) sampleEdgesFromFrame(nextRect, {}, activeMode)
      }, 60)
    }
  }
  const commitRefHeight = (): void => {
    const t = refHeightText.trim()
    const n = Number(t)
    if (t !== '' && Number.isInteger(n) && n >= REF_HEIGHT_RANGE.min && n <= REF_HEIGHT_RANGE.max) takeRefHeight(n)
    else setRefHeightBad(true)
  }
  const expandMore = (): void => {
    const cur = refHeightRef.current
    const next = expandRefHeight(cur, PICKER_PAGE_HEIGHT)
    const added = next - cur
    if (added <= 0) return
    const viewStep = Math.min(added, Math.round((bodyRef.current?.clientHeight ?? 480) * 0.65))
    takeRefHeight(next, { scrollBy: viewStep, manual: true })
  }
  const minTrimHeight = trimRefHeight(rect, PICKER_PAGE_HEIGHT)
  const trimExtraHeight = (): void => {
    takeRefHeight(minTrimHeight, { manual: true })
  }
  const bringRectToView = (): void => {
    const bodyEl = bodyRef.current
    const canvasEl = canvasRef.current
    if (!bodyEl || !canvasEl) return
    const bb = bodyEl.getBoundingClientRect()
    const cb = canvasEl.getBoundingClientRect()
    const visTop = Math.max(0, bb.top - cb.top)
    const visBottom = Math.min(refHeightRef.current, bb.bottom - cb.top)
    if (visBottom <= visTop) return
    const centerY = (visTop + visBottom) / 2
    const nextRect = moveRect(rect, 0, centerY - (rect.y + rect.h / 2), page)
    setRect(nextRect)
    if (mode === 'free' && !hasManualScheme(schemes[activeMode])) {
      if (sameOriginDoc(pageFrameRef.current) !== null) {
        requestAnimationFrame(() => sampleEdgesFromFrame(nextRect, {}, activeMode))
      }
    }
  }
  const fit = (): void => {
    const nextRect = fitWidth(rect, ratio, page)
    setRect(nextRect)
    if (mode === 'free' && !hasManualScheme(schemes[activeMode])) {
      if (sameOriginDoc(pageFrameRef.current) !== null) {
        requestAnimationFrame(() => sampleEdgesFromFrame(nextRect, {}, activeMode))
      }
    }
  }
  const commitSave = (schemesToSave: CropSchemes): void => {
    if (!canSave || saving) return
    setSaving(true)
    const draftToSave = toCrop(rect, refWidth, fitMode, fitMode === 'contain' ? { fill, schemes: schemesToSave } : undefined, refHeight)
    Promise.resolve(
      onSaved({
        size,
        crop: mergeCropForEngine(rawSavedCrop, draftToSave, currentEngine, saveScope),
        url: declared,
      }),
    )
      .catch(() => {})
      .finally(() => {
        if (alive.current) setSaving(false)
      })
  }
  const save = (): void => {
    if (!canSave || saving) return
    if (mode === 'free' && fill === 'edge' && hasEdges(currentScheme?.edges) && handPickedRef.current[activeMode]) {
      setConfirmSave(true)
      return
    }
    commitSave(schemes)
  }
  const saveCurrentOnly = (): void => {
    setConfirmSave(false)
    delete handPickedRef.current[activeMode]
    commitSave(schemes)
  }
  const saveBothSchemes = (): void => {
    const merged = applySchemeToBothModes(schemes, activeMode)
    setSchemes(merged)
    setConfirmSave(false)
    handPickedRef.current = {}
    commitSave(merged)
  }

  const escape = (): void => {
    if (pickingRef.current) return
    if (confirmSave) {
      setConfirmSave(false)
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
    const root = confirmSave ? confirmDlgRef.current : dialogRef.current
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
  const coords = `${Math.round(r.x)}, ${Math.round(r.y)} · ${Math.round(r.w)}×${Math.round(r.h)}${mode === 'free' ? t('picker.coordsFree') : ''}`
  // The card is shown at its real size; when the column is too narrow for that, smaller, and it says so.
  // Subtract 32px column padding + 2px outer border on .pk-shell (content-box) so the frame never overflows or clips.
  const columnWidth = Math.min(Math.max(Math.min(card.width, 520) + 38, 340), 620)
  const previewK = Math.min(1, Math.max(0.1, ((availWidth || columnWidth) - 34) / card.width))
  const otherEngines = otherAdaptedEngines(rawSavedCrop, currentEngine)
  const currentEngineLabel = currentEngine ? CROP_ENGINE_LABEL[currentEngine] : ''
  const engineNote = (() => {
    if (!crossEngine || !currentEngine) return ''
    if (autoScope === 'all' && manualScope === null) {
      return t('picker.engine.moveAll')
    }
    const otherText = otherEngines.map((e) => CROP_ENGINE_LABEL[e]).join(', ')
    if (rawSavedCrop?.engine && rawSavedCrop.engine !== currentEngine && !rawSavedCrop.engines?.[currentEngine]) {
      return t('picker.engine.fromOther', { from: CROP_ENGINE_LABEL[rawSavedCrop.engine], current: currentEngineLabel })
    }
    if (otherText) {
      return t('picker.engine.adaptedOthers', { others: otherText, current: currentEngineLabel })
    }
    return t('picker.engine.unknownOrigin', { current: currentEngineLabel })
  })()
  const bandsText =
    mode === 'free' && contain
      ? [
          contain.top > 0.5 ? t('picker.bands.tb', { px: Math.round(contain.top) }) : '',
          contain.left > 0.5 ? t('picker.bands.lr', { px: Math.round(contain.left) }) : '',
        ]
          .filter(Boolean)
          .join(' · ')
      : ''
  const fitNote =
    level === 'tiny'
      ? t('picker.fit.tiny')
      : level === 'large'
        ? t('picker.fit.large')
        : mode === 'free'
          ? bandsText
            ? t('picker.fit.freeBands', { fill: fill === 'edge' ? t('picker.fill.edge') : t('picker.fill.card') })
            : t('picker.fit.freeExact')
          : t('picker.fit.locked')
  const mark = app.icon.type === 'emoji' && app.icon.emoji ? app.icon.emoji : [...app.name][0]
  const blocked =
    target.kind === 'mixed'
      ? t('picker.blocked.mixed')
      : t('picker.blocked.noUrl')

  return createPortal(
    <div
      className="pk-scrim"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose()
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
        style={{ '--pk-side': `${columnWidth}px` } as CSSProperties}
      >
        <div className="pk-top">
          <b id={titleId}>
            {t('picker.title', { name: app.name, size: size.toUpperCase() })}
          </b>
          <div className="pk-seg" role="group" aria-label={t('picker.sizeGroup')}>
            {SIZES.map((s) => {
              const open = sizes.includes(s)
              return (
                <button
                  key={s}
                  type="button"
                  className={s === size ? 'on' : undefined}
                  aria-pressed={s === size}
                  disabled={!open}
                  title={open ? undefined : t('picker.sizeTaken', { size: s.toUpperCase() })}
                  onClick={() => chooseSize(s)}
                >
                  {s.toUpperCase()}
                </button>
              )
            })}
          </div>
          <div className="pk-seg" role="group" aria-label={t('picker.ratioGroup')}>
            <button type="button" className={mode === 'lock' ? 'on' : undefined} aria-pressed={mode === 'lock'} onClick={() => switchMode('lock')}>
              {t('picker.ratioLock')}
            </button>
            <button type="button" className={mode === 'free' ? 'on' : undefined} aria-pressed={mode === 'free'} onClick={() => switchMode('free')}>
              {t('picker.ratioFree')}
            </button>
          </div>
          <span className="pk-spacer" />
          <button type="button" className="btn" onClick={fit}>
            {mode === 'free' ? t('picker.fitWidthFree') : t('picker.fitWidthLock')}
          </button>
          <button type="button" className="btn" onClick={onClose}>
            {t('common.cancel')}
          </button>
          <button type="button" className="btn pri" disabled={!canSave || saving} onClick={save}>
            {saving ? t('common.saving') : t('picker.saveToCard')}
          </button>
        </div>
        <div className="pk-main">
          <div className="pk-pane">
            {target.kind === 'url' && offscreenDir !== null && (
              <button type="button" className="pk-float-bring" onClick={bringRectToView}>
                {t('picker.bringToView', { dir: offscreenDir === 'above' ? t('picker.offscreenAbove') : t('picker.offscreenBelow') })}
              </button>
            )}
            <div ref={bodyRef} className="pk-body" onScroll={updateOffscreen} onWheel={onBodyWheel}>
              {target.kind === 'url' ? (
                <div className="pk-stage">
                  <div ref={canvasRef} className="pk-canvas" style={{ width: page.width, height: page.height }}>
                    <iframe
                      ref={pageFrameRef}
                      className="pk-page"
                      title={t('picker.iframeTitle')}
                      tabIndex={-1}
                      sandbox={pageSandbox}
                      src={pageDoc === undefined ? pageUrl : undefined}
                      srcDoc={pageDoc}
                      onLoad={() => {
                        const readable = sameOriginDoc(pageFrameRef.current) !== null
                        setPageReadable(readable)
                        if (readable) syncReadableHeight(refWidth, ratio)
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
                  <div className="pk-more">
                    <span className="pk-more-info">{t('picker.pageHeightInfo', { height: refHeight })}</span>
                    {refHeight < REF_HEIGHT_RANGE.max && (
                      <button type="button" className="pk-btn-xs" onClick={expandMore}>
                        {t('picker.expandMore')}
                      </button>
                    )}
                    {refHeight > minTrimHeight && (
                      <button type="button" className="pk-btn-xs" onClick={trimExtraHeight}>
                        {t('picker.trimHeight')}
                      </button>
                    )}
                  </div>
                </div>
              ) : (
                <p className="pk-nopage">{blocked}</p>
              )}
            </div>
          </div>
          <div className="pk-side">
            <div className="pk-side-in" ref={innerRef}>
              <h4>{t('picker.help.title')}</h4>
              <p dangerouslySetInnerHTML={{ __html: t('picker.help.body') }} />
              <p className={level === 'tiny' ? 'pk-warn' : undefined}>{fitNote}</p>
              <h4>{t('picker.pageWidth')}</h4>
              <div className="pk-row">
                <div className="pk-seg" role="group" aria-label={t('picker.pageWidthPresets')}>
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
                    aria-label={t('picker.pageWidth')}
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
                  ? t('picker.pageWidthHintErr', { min: REF_WIDTH_RANGE.min, max: REF_WIDTH_RANGE.max })
                  : t('picker.pageWidthHint')}
              </p>
              <h4>{t('picker.pageHeight')}</h4>
              <div className="pk-row">
                <div className="pk-seg" role="group" aria-label={t('picker.pageHeightPresets')}>
                  {REF_HEIGHTS.map((h) => (
                    <button
                      key={h}
                      type="button"
                      className={h === refHeight ? 'on' : undefined}
                      aria-pressed={h === refHeight}
                      onClick={() => takeRefHeight(h)}
                    >
                      {h}
                    </button>
                  ))}
                </div>
                <label className="pk-ref">
                  <input
                    className={refHeightBad ? 'pk-inp is-bad' : 'pk-inp'}
                    inputMode="numeric"
                    aria-invalid={refHeightBad || undefined}
                    aria-label={t('picker.pageHeight')}
                    value={refHeightText}
                    onChange={(e) => {
                      setRefHeightText(e.target.value)
                      setRefHeightBad(false)
                    }}
                    onBlur={commitRefHeight}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault()
                        commitRefHeight()
                      }
                    }}
                  />
                  px
                </label>
              </div>
              <p className="pk-hint">
                {refHeightBad
                  ? t('picker.pageWidthHintErr', { min: REF_HEIGHT_RANGE.min, max: REF_HEIGHT_RANGE.max })
                  : t('picker.pageHeightHint')}
              </p>
              <h4>
                {previewK < 1
                  ? t('picker.previewScaled', { pct: Math.round(previewK * 100) })
                  : t('picker.previewActual')}
              </h4>
              {target.kind === 'url' && (
                <div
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
                  <span>{t('picker.cardLabel')}</span>
                  <b>{sizeText(card.width, card.height)}</b>
                </div>
                <div className="pk-line">
                  <span>{t('picker.scaleLabel')}</span>
                  <b>{Math.round(k * 100)}%</b>
                  <span className={`pk-pill pk-${level}`}>{scaleText(level)}</span>
                </div>
                {bandsText && (
                  <div className="pk-line">
                    <span>{t('picker.bandsLabel')}</span>
                    <b>{bandsText}</b>
                    <button
                      type="button"
                      className={`pk-icon-btn${picking === 'all' ? ' is-active' : ''}`}
                      title={phone ? phoneEyedropHint() : sysPicker ? t('picker.quickFillTitleSys') : t('picker.quickFillTitle')}
                      aria-label={t('picker.quickFillTitle')}
                      aria-pressed={picking === 'all' || undefined}
                      onClick={(e) => startEyedrop('all', e.currentTarget)}
                    >
                      <EyedropperIcon />
                    </button>
                  </div>
                )}
              </div>
              {crossEngine && currentEngine && (
                <div className="pk-engine-bar">
                  <div className="pk-engine-note">{engineNote}</div>
                  <div className="pk-seg pk-seg-full" role="group" aria-label={t('picker.engineScopeGroup')}>
                    <button
                      type="button"
                      className={saveScope === 'engine' ? 'on' : undefined}
                      aria-pressed={saveScope === 'engine'}
                      onClick={() => setManualScope('engine')}
                    >
                      {t('picker.engineScopeCurrent', { engine: currentEngineLabel })}
                    </button>
                    <button
                      type="button"
                      className={saveScope === 'all' ? 'on' : undefined}
                      aria-pressed={saveScope === 'all'}
                      onClick={() => setManualScope('all')}
                    >
                      {t('picker.engineScopeAll')}
                    </button>
                  </div>
                </div>
              )}
              {mode === 'free' && (
                <div className="pk-fill-panel">
                  <h4>{t('picker.fillTitle')}</h4>
                  <div className="pk-seg pk-seg-full" role="group" aria-label={t('picker.fillGroup')}>
                    <button type="button" className={fill === 'edge' ? 'on' : undefined} aria-pressed={fill === 'edge'} onClick={() => setFill('edge')}>
                      {t('picker.fill.edge')}
                    </button>
                    <button type="button" className={fill === 'card' ? 'on' : undefined} aria-pressed={fill === 'card'} onClick={() => setFill('card')}>
                      {t('picker.fill.card')}
                    </button>
                  </div>
                  {fill === 'edge' && (
                    <>
                      <div className="pk-schemes" aria-label={t('picker.schemesGroup')}>
                        {COLOR_MODES.map((m) => {
                          const sc = schemes[m]
                          const isCurrent = m === activeMode
                          const saved = hasEdges(sc?.edges)
                          return (
                            <div key={m} className={isCurrent ? 'pk-scheme is-current' : 'pk-scheme'}>
                              <i className={saved ? 'pk-scheme-dot' : 'pk-scheme-dot is-empty'} style={{ background: schemePreviewBg(sc) }} aria-hidden="true" />
                              <div className="pk-scheme-meta">
                                <span className="pk-scheme-title">
                                  {t('picker.schemeName', { mode: MODE_LABEL[m] })}
                                  {isCurrent && <em className="pk-scheme-tag">{t('picker.schemeCurrentTag')}</em>}
                                </span>
                                <span className="pk-scheme-sub">{schemeStatusText(sc)}</span>
                              </div>
                            </div>
                          )
                        })}
                      </div>
                      <p className="pk-hint">
                        {t('picker.schemeHint', { active: MODE_LABEL[activeMode], other: MODE_LABEL[otherMode] })}
                      </p>
                      <div className="pk-edge-rows">
                        {EDGE_SIDES.map((s) => {
                          const edge = edges?.[s]
                          const isFlashing = flashSide === s || flashSide === 'all'
                          return (
                            <div
                              key={s}
                              className={`pk-edge-row${isFlashing ? ' is-flash' : ''}`}
                            >
                              <span>{EDGE_LABEL[s]}</span>
                              <button
                                type="button"
                                className="pk-swatch"
                                title={t('picker.swatchTitle')}
                                aria-label={t('picker.swatchAria', { edge: EDGE_LABEL[s] })}
                                style={{ background: swatchBg(edge) }}
                                onClick={(e) => openColorInput(s, e.currentTarget)}
                              />
                              <button
                                type="button"
                                className={`pk-btn-xs pk-btn-ed${picking === s ? ' is-active' : ''}`}
                                title={phone ? phoneEyedropHint() : sysPicker ? t('picker.eyedropTitleSys') : t('picker.eyedropTitleInput')}
                                aria-pressed={picking === s || undefined}
                                onClick={(e) => startEyedrop(s, e.currentTarget)}
                              >
                                <EyedropperIcon />
                                <span>{t('picker.eyedropLabel')}</span>
                              </button>
                              <span className="pk-ed-val">{edgeValueText(edge)}</span>
                            </div>
                          )
                        })}
                      </div>
                      {/* Off a page that cannot be read there is nothing to sample; the eyedropper and the swatch are the way. */}
                      <button
                        type="button"
                        className="pk-btn-sm"
                        disabled={!pageReadable}
                        title={pageReadable ? undefined : t('picker.autoSampleDisabled')}
                        onClick={() => sampleEdgesFromFrame(rect, manual, activeMode, { forceClearManual: true })}
                      >
                        {t('picker.autoSampleBtn', { mode: MODE_LABEL[activeMode] })}
                      </button>
                      {edHint && <p className="pk-hint">{edHint}</p>}
                    </>
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
        {confirmSave && (
          <div
            className="pk-confirm"
            onClick={(e) => {
              if (e.target === e.currentTarget) setConfirmSave(false)
            }}
          >
            <div ref={confirmDlgRef} className="pk-dlg" role="dialog" aria-modal="true" aria-labelledby={confirmTitleId}>
              <h4 id={confirmTitleId}>{t('picker.confirm.title')}</h4>
              <p>
                {t('picker.confirm.descPrefix')}
                <b>{t('picker.schemeName', { mode: MODE_LABEL[activeMode] })}</b>
                {t('picker.confirm.descMid')}
                <b>{t('picker.schemeName', { mode: MODE_LABEL[otherMode] })}</b>?
                {hasEdges(schemes[otherMode]?.edges)
                  ? t('picker.confirm.overwrite', { mode: MODE_LABEL[otherMode] })
                  : t('picker.confirm.fallback', { mode: MODE_LABEL[otherMode] })}
              </p>
              <div className="pk-dlg-actions">
                <button type="button" className="btn" onClick={() => setConfirmSave(false)}>
                  {t('common.cancel')}
                </button>
                <button type="button" className="btn" onClick={saveCurrentOnly}>
                  {t('picker.confirm.onlyCurrent', { mode: MODE_LABEL[activeMode] })}
                </button>
                <button ref={confirmPrimaryRef} type="button" className="btn pri" onClick={saveBothSchemes}>
                  {t('picker.confirm.both')}
                </button>
              </div>
            </div>
          </div>
        )}
        <input
          ref={colorInputRef}
          type="color"
          className="pk-color-input"
          tabIndex={-1}
          aria-hidden="true"
          onChange={(e) => {
            const target = colorTargetRef.current
            if (!target) return
            const upper = e.target.value.toUpperCase()
            const note =
              target === 'all'
                ? t('picker.hint.filledAll', { hex: upper, mode: MODE_LABEL[activeMode] })
                : t('picker.hint.setEdge', { hex: upper, mode: MODE_LABEL[activeMode], edge: EDGE_LABEL[target] })
            applyEdgeColor(target, upper, note)
          }}
        />
      </div>
    </div>,
    document.body,
  )
}
