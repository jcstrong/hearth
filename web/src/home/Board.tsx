import { useEffect, useLayoutEffect, useMemo, useRef, type CSSProperties, type MouseEvent, type PointerEvent } from 'react'
import { EditLayer } from '../edit/EditLayer'
import { gridFor } from '../grid/device'
import { gridExtent, placementRect, type BoardMetrics } from '../grid/metrics'
import { pack } from '../grid/pack'
import type { Grid, HomeApp, LayoutItem } from '../lib/types'
import { getState, openBoardMenu, setUI, useStore } from '../state/store'
import { EmptyState } from './EmptyState'
import {
  EMPTY_GEOMETRY,
  TOP_BLEED,
  boardSize,
  canvasSize,
  setBoardGeometry,
} from './geometry'
import {
  OVERSCROLL_OMEGA_BACK,
  OVERSCROLL_OMEGA_OUT,
  OVERSCROLL_RELEASE_MS,
  canScroll,
  clampScroll,
  fadeState,
  horizontalIntent,
  initialOverscrollState,
  isDiscreteWheel,
  rubberBandOffset,
  scrollLeftForTrackX,
  scrollOvershoot,
  snapAnchors,
  stepBounceSpring,
  stepOverscrollInput,
  stepSmoothScroll,
  thumbMetrics,
  wheelHorizontalDelta,
  wheelToScrollDelta,
  wouldNavigateHistory,
} from './scroll'
import { Tile } from './Tile'
import { TileBoundary } from './TileBoundary'
import { tileResetKey } from './tileFallback'

/** After the last wheel event, snapping stays off this long so it cannot undo small steps. */
const WHEEL_IDLE_MS = 220
/** Gap after which a trackpad gesture is no longer treated as the same continuous stream. */
const STREAM_GAP_MS = 80
/** Touch: holding an empty spot of the board this long opens its menu (it is a scroll if the finger moves). */
const LONG_PRESS_MS = 500
const LONG_PRESS_SLOP = 8
/** The empty-state card is one m block (4 x 2 cells). */
const EMPTY_EXTENT = { cols: 4, rows: 2 }
const NO_ITEMS: LayoutItem[] = []
const NO_APPS: Map<string, HomeApp> = new Map()

/** True when something between the pointer and the scroller can still scroll on `axis` in the delta's direction. */
function innerScrollerCaptures(target: EventTarget | null, boundary: HTMLElement, axis: 'x' | 'y', delta: number): boolean {
  let n = target instanceof Element ? target : null
  while (n && n !== boundary) {
    const o = axis === 'x' ? getComputedStyle(n).overflowX : getComputedStyle(n).overflowY
    const pos = axis === 'x' ? n.scrollLeft : n.scrollTop
    const view = axis === 'x' ? n.clientWidth : n.clientHeight
    const span = axis === 'x' ? n.scrollWidth : n.scrollHeight
    if ((o === 'auto' || o === 'scroll') && canScroll(pos, view, span, delta)) {
      return true
    }
    n = n.parentElement
  }
  return false
}

const reducedMotion = (): boolean => window.matchMedia('(prefers-reduced-motion: reduce)').matches

/**
 * The grid. Slots are absolutely positioned from the packing result of the
 * layout being shown (the edit draft while editing). Horizontal flow: the
 * scroller scrolls sideways, vertical wheel turns are mapped to that, the edges
 * fade while there is more content, a position bar at the bottom jumps, and
 * one snap anchor per column lets proximity snapping settle on columns.
 * Vertical flow: the page scrolls and none of that is active.
 *
 * `lead` is the room to leave above the board when nothing else does it: the
 * top margin above the grid is normally the top bar's padding, and a phone
 * held sideways has no top bar while browsing. The cell was sized with that
 * room in mind, so without it the first row would sit flush against the edge.
 */
export function Board({ metrics, lead = 0 }: { metrics: BoardMetrics; lead?: number }) {
  const layout = useStore((s) => s.layout)
  const draftItems = useStore((s) => s.edit?.draft.items)
  const editing = useStore((s) => s.edit !== null)
  const apps = useStore((s) => s.apps)

  const horizontal = metrics.bandRows > 0
  const phone = metrics.device === 'phone'
  const items = draftItems ?? layout?.items ?? NO_ITEMS
  const empty = !editing && items.length === 0
  const { cols, bandRows, cell, gap } = metrics

  // The layout's grid as this screen packs it: the same layout can have
  // another number of columns on a tablet than on a desktop.
  const grid: Grid = useMemo(() => {
    const base = layout ? gridFor(layout, metrics.cls) : { cols, band_rows: bandRows }
    return bandRows > 0 ? { ...base, band_rows: bandRows } : base
  }, [layout, metrics.cls, cols, bandRows])

  // A long press on an empty spot (touch) opens the board's menu, the way
  // into editing on a screen that has no edit button: a phone held sideways.
  const press = useRef<{ x: number; y: number; timer: number } | null>(null)
  const cancelPress = () => {
    if (press.current) window.clearTimeout(press.current.timer)
    press.current = null
  }
  useEffect(() => cancelPress, [])
  const onPressStart = (e: PointerEvent<HTMLDivElement>) => {
    if (e.pointerType === 'mouse' || e.button !== 0 || getState().edit) return
    if (e.target instanceof Element && e.target.closest('.board .slot')) return
    cancelPress()
    const x = e.clientX
    const y = e.clientY
    press.current = { x, y, timer: window.setTimeout(() => openBoardMenu({ x, y }), LONG_PRESS_MS) }
  }
  const onPressMove = (e: PointerEvent<HTMLDivElement>) => {
    const p = press.current
    if (p && Math.hypot(e.clientX - p.x, e.clientY - p.y) > LONG_PRESS_SLOP) cancelPress()
  }
  const placements = useMemo(() => pack(items, grid, phone), [items, grid, phone])
  const appById = useMemo(() => (empty ? NO_APPS : new Map(apps.map((a) => [a.id, a]))), [apps, empty])

  const rawExtent = empty ? EMPTY_EXTENT : gridExtent(placements)
  const extent = editing && horizontal ? { cols: Math.max(rawExtent.cols + 4, cols), rows: rawExtent.rows } : rawExtent
  const size = boardSize(metrics, extent)
  const canvas = canvasSize(metrics, size)
  const anchors = useMemo(
    () => (horizontal ? snapAnchors(size.cols, cell, gap, metrics.padLeft) : []),
    [horizontal, size.cols, cell, gap, metrics.padLeft],
  )

  const scrollerRef = useRef<HTMLDivElement>(null)
  const canvasRef = useRef<HTMLDivElement>(null)
  const posRef = useRef<HTMLDivElement>(null)
  const thumbRef = useRef<HTMLElement>(null)
  const cancelWheelRef = useRef<(() => void) | null>(null)

  // Publish the geometry for the menu, preview and drag code.
  useLayoutEffect(() => {
    setBoardGeometry({
      cell,
      gap,
      cols,
      bandRows,
      originLeft: metrics.padLeft,
      originTop: TOP_BLEED,
      scroller: scrollerRef.current,
    })
  }, [cell, gap, cols, bandRows, metrics.padLeft])
  useEffect(() => () => setBoardGeometry(EMPTY_GEOMETRY), [])

  // Horizontal flow: fades, position bar and wheel mapping.
  useEffect(() => {
    const el = scrollerRef.current
    if (!horizontal || !el) return
    el.scrollLeft = 0

    const update = () => {
      const f = fadeState(el.scrollLeft, el.clientWidth, el.scrollWidth)
      el.toggleAttribute('data-fade-left', f.left)
      el.toggleAttribute('data-fade-right', f.right)
      const t = thumbMetrics(el.scrollLeft, el.clientWidth, el.scrollWidth)
      const pos = posRef.current
      const thumb = thumbRef.current
      if (pos) pos.hidden = !t.visible
      if (thumb) {
        thumb.style.width = `${t.width}px`
        thumb.style.transform = `translateX(${t.left}px)`
      }
    }
    update()
    el.addEventListener('scroll', update, { passive: true })
    const ro = new ResizeObserver(update)
    ro.observe(el)
    if (canvasRef.current) ro.observe(canvasRef.current)

    // A vertical wheel scrolls sideways. Snapping is switched off while the
    // wheel is turning (re-snapping after every small step would pin the
    // board to a column) and comes back when it stops. Continuous trackpad
    // streams apply 1:1 per animation frame; discrete mouse-wheel notches
    // ease smoothly toward the target.
    let wheeling = false
    let animating = false
    let raf = 0
    let idle = 0
    let target = 0
    let current = 0
    let lastWheelAt = 0
    let lastFrameAt = 0
    let inContinuousStream = false
    let overscroll = initialOverscrollState()
    let bouncePos = 0
    let bounceVel = 0
    let bounceRebound = 0

    const applyBounce = (offset: number) => {
      bouncePos = offset
      el.style.transform = offset === 0 ? '' : `translate3d(${offset.toFixed(2)}px, 0, 0)`
    }

    const clearBounceTimer = () => {
      window.clearTimeout(bounceRebound)
      bounceRebound = 0
    }

    const resetBounce = () => {
      clearBounceTimer()
      overscroll = initialOverscrollState()
      bounceVel = 0
      applyBounce(0)
    }

    const scheduleIdle = () => {
      window.clearTimeout(idle)
      idle = window.setTimeout(() => {
        wheeling = false
        inContinuousStream = false
        el.removeAttribute('data-wheeling')
      }, WHEEL_IDLE_MS)
    }

    const stopScroll = (clearAttr: boolean) => {
      window.clearTimeout(idle)
      idle = 0
      animating = false
      if (clearAttr && wheeling) {
        wheeling = false
        inContinuousStream = false
        el.removeAttribute('data-wheeling')
      }
    }

    const stopWheel = (clearAttr: boolean) => {
      if (raf) {
        window.cancelAnimationFrame(raf)
        raf = 0
      }
      lastFrameAt = 0
      stopScroll(clearAttr)
      resetBounce()
    }
    cancelWheelRef.current = () => stopWheel(true)

    const tick = (now: number) => {
      raf = 0
      const dt = lastFrameAt ? now - lastFrameAt : 16
      lastFrameAt = now
      if (wheeling) {
        if (!animating) {
          current = target
          el.scrollLeft = current
        } else {
          current = stepSmoothScroll(current, target, dt)
          el.scrollLeft = current
          if (current === target) animating = false
        }
      }
      const bounceTarget = rubberBandOffset(overscroll.raw)
      if (bouncePos !== bounceTarget || bounceVel !== 0) {
        const omega = bounceTarget === 0 ? OVERSCROLL_OMEGA_BACK : OVERSCROLL_OMEGA_OUT
        const next = stepBounceSpring(bouncePos, bounceVel, bounceTarget, dt, omega)
        bounceVel = next.vel
        applyBounce(next.pos)
      }
      const needScroll = wheeling && animating
      const needBounce = bouncePos !== bounceTarget || bounceVel !== 0
      if (needScroll || needBounce) {
        raf = window.requestAnimationFrame(tick)
      } else {
        lastFrameAt = 0
        if (wheeling) scheduleIdle()
      }
    }

    const triggerOverscroll = (overshoot: number, deltaMode: number, now: number) => {
      if (overshoot === 0 || reducedMotion()) return
      const res = stepOverscrollInput(overscroll, overshoot, deltaMode, now)
      overscroll = res.state
      if (res.released) {
        clearBounceTimer()
        if ((bouncePos !== 0 || bounceVel !== 0) && !raf) {
          lastFrameAt = now
          raf = window.requestAnimationFrame(tick)
        }
        return
      }
      if (!res.active) return
      clearBounceTimer()
      bounceRebound = window.setTimeout(() => {
        bounceRebound = 0
        overscroll = { ...overscroll, raw: 0 }
        if ((bouncePos !== 0 || bounceVel !== 0) && !raf) {
          lastFrameAt = performance.now()
          raf = window.requestAnimationFrame(tick)
        }
      }, OVERSCROLL_RELEASE_MS)
      if (!raf) {
        lastFrameAt = now
        raf = window.requestAnimationFrame(tick)
      }
    }

    const onWheel = (e: WheelEvent) => {
      // A horizontal swipe the board cannot consume would fall through to the
      // browser's back / forward navigation; swallow it instead (the second
      // line of defence after overscroll-behavior-x: none) and show a subtle
      // horizontal edge bounce. Swipes that can still scroll — the board, or an
      // inner scrollable under the pointer — and pinch zoom keep their default behaviour.
      const hx = horizontalIntent(e)
      if (
        hx !== 0 &&
        Math.abs(hx) >= Math.abs(e.deltaY) &&
        wouldNavigateHistory(
          e,
          { left: el.scrollLeft, client: el.clientWidth, total: el.scrollWidth },
          innerScrollerCaptures(e.target, el, 'x', hx),
        )
      ) {
        e.preventDefault()
        if (wheeling) stopScroll(true)
        triggerOverscroll(wheelHorizontalDelta(e, el.clientWidth), e.deltaMode, performance.now())
        return
      }
      const d = wheelToScrollDelta(e, el.clientWidth)
      if (d === null) {
        if (hx !== 0 && (bouncePos !== 0 || overscroll.raw !== 0) && Math.sign(hx) === Math.sign(bouncePos || -overscroll.raw)) {
          resetBounce()
        }
        if (hx !== 0 && wheeling) stopWheel(true)
        return
      }
      if (innerScrollerCaptures(e.target, el, 'y', e.deltaY)) return
      e.preventDefault()
      const now = performance.now()
      const base = wheeling ? target : el.scrollLeft
      const canMove = canScroll(base, el.clientWidth, el.scrollWidth, d)
      const overshoot = scrollOvershoot(base, d, el.clientWidth, el.scrollWidth)
      if (!canMove) {
        triggerOverscroll(d, e.deltaMode, now)
        return
      }
      if (overscroll.raw !== 0 && Math.sign(overscroll.raw) !== Math.sign(d)) {
        clearBounceTimer()
        overscroll = initialOverscrollState()
      }
      const dt = lastWheelAt ? now - lastWheelAt : Infinity
      lastWheelAt = now
      if (dt > STREAM_GAP_MS) inContinuousStream = false
      const discrete = !reducedMotion() && isDiscreteWheel(e, dt, inContinuousStream)
      if (!discrete) inContinuousStream = true
      if (!wheeling) {
        wheeling = true
        current = el.scrollLeft
        el.setAttribute('data-wheeling', '')
      }
      target = clampScroll(base + d, el.clientWidth, el.scrollWidth)
      window.clearTimeout(idle)
      if (discrete) {
        animating = true
        if (!raf) {
          lastFrameAt = now
          raf = window.requestAnimationFrame(tick)
        }
      } else {
        animating = false
        if (!raf) raf = window.requestAnimationFrame(tick)
      }
      if (overshoot !== 0) triggerOverscroll(overshoot, e.deltaMode, now)
    }
    el.addEventListener('wheel', onWheel, { passive: false })

    return () => {
      el.removeEventListener('scroll', update)
      el.removeEventListener('wheel', onWheel)
      ro.disconnect()
      stopWheel(true)
      cancelWheelRef.current = null
      el.removeAttribute('data-fade-left')
      el.removeAttribute('data-fade-right')
    }
  }, [horizontal])

  const jumpTo = (e: PointerEvent<HTMLDivElement>) => {
    const el = scrollerRef.current
    if (!el) return
    cancelWheelRef.current?.()
    const rect = e.currentTarget.getBoundingClientRect()
    const left = scrollLeftForTrackX(e.clientX - rect.left, el.clientWidth, el.scrollWidth)
    el.scrollTo({ left, behavior: reducedMotion() ? 'auto' : 'smooth' })
  }

  const boardStyle = {
    width: size.width,
    height: size.height,
    marginLeft: metrics.padLeft,
    marginTop: TOP_BLEED,
    '--cell': `${cell}px`,
    '--g': `${gap}px`,
  } as CSSProperties

  const tiles = empty
    ? null
    : placements.map((p, i) => {
        const item = items[i]
        const r = placementRect(p, metrics)
        const app = item.app_id ? appById.get(item.app_id) : undefined
        // Each block in a boundary of its own: a card that cannot be drawn shows its placeholder, and the rest of the board stays.
        return (
          <TileBoundary key={item.key} item={item} app={app} resetKey={tileResetKey(app)} left={r.left} top={r.top} width={r.width} height={r.height}>
            <Tile item={item} app={app} left={r.left} top={r.top} width={r.width} height={r.height} editing={editing} />
          </TileBoundary>
        )
      })
  const emptyRect = placementRect({ key: 'empty', x: 0, y: 0, w: EMPTY_EXTENT.cols, h: EMPTY_EXTENT.rows }, metrics)

  const onBoardClick = (e: MouseEvent<HTMLDivElement>) => {
    if (!getState().edit) return
    if (e.target instanceof Element && e.target.closest('.board .slot')) return
    if (getState().ui.focusKey !== null) setUI({ focusKey: null })
  }

  return (
    <div className="scroll-wrap" style={lead ? { marginTop: lead - TOP_BLEED } : undefined}>
      <div
        ref={scrollerRef}
        className="scroller"
        style={{ scrollPaddingLeft: metrics.padLeft }}
        onClick={onBoardClick}
        onPointerDown={onPressStart}
        onPointerMove={onPressMove}
        onPointerUp={cancelPress}
        onPointerCancel={cancelPress}
        onPointerLeave={cancelPress}
        onContextMenu={(e) => {
          // The menu of the long press, not the browser's callout, on an empty spot under a finger.
          if (getState().edit || !(e.target instanceof Element) || e.target.closest('.board .slot')) return
          if ((e.nativeEvent as globalThis.PointerEvent).pointerType !== 'mouse') e.preventDefault()
        }}
      >
        <div ref={canvasRef} className="canvas" style={{ width: canvas.width, height: canvas.height }}>
          <div className="board" style={boardStyle}>
            {tiles}
            {empty && <EmptyState {...emptyRect} />}
            {editing && <EditLayer />}
          </div>
          {anchors.map((left, c) => (
            <i key={c} className="snap" style={{ left }} aria-hidden="true" />
          ))}
        </div>
      </div>
      {horizontal && (
        <div ref={posRef} className="pos" hidden onPointerDown={jumpTo} aria-hidden="true">
          <i ref={thumbRef} className="thumb" />
        </div>
      )}
    </div>
  )
}
