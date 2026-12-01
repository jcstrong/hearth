import { useMemo, type DragEvent, type MouseEvent, type PointerEvent as ReactPointerEvent } from 'react'
import { gridFor } from '../grid/device'
import { placementRect } from '../grid/metrics'
import { placeFree } from '../grid/order'
import { pack } from '../grid/pack'
import { dims } from '../grid/sizes'
import { getBoardGeometry } from '../home/geometry'
import type { Grid, LayoutDraft, LayoutItem, Placement } from '../lib/types'
import { getState, setUI, updateDraft } from '../state/store'
import { armed, edgeSpeed, scrollStep } from './autoscroll'
import {
  DRAG,
  ghostTransform,
  liftProgress,
  passedSlop,
  sameCell,
  smooth,
  targetCell,
  tiltFor,
  type ProbeCell,
} from './drag'
import { editGeneration, getSession, recordStep, removeBlock, suspendHistory } from './session'

// Drag and drop in edit mode (B7). Tile spreads useDrag(key) onto its `.slot`.
//
// How a drag looks (visual direction §11):
//  - The block's own slot stays in the grid as the placeholder (`.slot.drag`,
//    card-2) and moves with the order like every other block; its `.t` is
//    hidden.
//  - A clone of the `.t` floats in a fixed layer on <body> (`.drag-ghost`),
//    pinned under the pointer, lifted (1.04, tilt from the horizontal speed,
//    shadow-lift) over 120ms. Being outside the scroller it is never clipped
//    by its overflow or edge-fade mask.
//  - While dragging, the draft order is replaced only when the insertion index
//    changes, so the other blocks make room (their slots glide 200ms) and
//    React re-renders only then. Undo history is paused; the whole drag is one
//    step, recorded on release.
//  - Release: the clone glides into the placeholder's final rectangle (220ms),
//    then goes away and the real block shows again.
//
// One controller for the whole board (module state): only one block can be
// dragged at a time. Every pointermove only stores the position; the work is
// done once per animation frame.

type Pending = {
  phase: 'pending'
  key: string
  pointerId: number
  touch: boolean
  slot: HTMLElement
  startX: number
  startY: number
  x: number
  y: number
  hold: number
}

type Active = {
  phase: 'dragging'
  key: string
  pointerId: number
  touch: boolean
  slot: HTMLElement
  startX: number
  startY: number
  x: number
  y: number
  /** Pointer offset inside the block at the start. */
  grabX: number
  grabY: number
  ghost: HTMLElement
  startedAt: number
  lastT: number
  lastX: number
  vx: number
  angle: number
  armed: boolean
  reduced: boolean
  /** Draft before the drag (restored on cancel, recorded as the undo step on drop). */
  before: LayoutDraft
  /** Session generation at the start; a mismatch means the draft was replaced. */
  gen: number
  moving: LayoutItem
  /** Items without the moving block; constant for the whole drag. */
  rest: LayoutItem[]
  grid: Grid
  phone: boolean
  /** Index of the moving block in `rest` order, as currently shown. */
  index: number
  shownItems: LayoutItem[]
  shown: Placement[]
  cell: ProbeCell | null
  /** Scroller rect and window scroll at the start; the rect is derived from them later. */
  rectLeft: number
  rectTop: number
  rectRight: number
  winX: number
  winY: number
  raf: number
  resume: () => void
}

let current: Pending | Active | null = null
/** The ghost that is gliding home after a release, if any. */
let settling: { ghost: HTMLElement; slot: HTMLElement; timer: number } | null = null
/** Swallows the click that the browser sends after a drag ends. */
let swallowClick = false
let lastPointerType = 'mouse'

const reducedMotion = (): boolean =>
  typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches

/** True while a block is lifted (the touchmove guard and the edit keys read it). */
export function isDragging(): boolean {
  return current?.phase === 'dragging'
}

// ---- window listeners, only while a press or a drag is going on ----

function listen(): void {
  window.addEventListener('pointermove', onMove, { passive: true })
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

function unlisten(): void {
  window.removeEventListener('pointermove', onMove)
  window.removeEventListener('pointerup', onUp)
  window.removeEventListener('pointercancel', onCancel)
  window.removeEventListener('blur', cancelDrag)
  window.removeEventListener('resize', cancelDrag)
}

function onMove(e: PointerEvent): void {
  const d = current
  if (!d || e.pointerId !== d.pointerId) return
  d.x = e.clientX
  d.y = e.clientY
  if (d.phase === 'pending') {
    const dx = d.x - d.startX
    const dy = d.y - d.startY
    if (d.touch) {
      // Moving before the hold is up: it is a scroll, not a drag.
      if (!passedSlop(dx, dy, DRAG.touchSlop)) return
      clearPending()
    } else if (passedSlop(dx, dy, DRAG.mouseSlop)) {
      start(d, e)
    }
    return
  }
  if (!d.armed && armed(d.x - d.startX, d.y - d.startY)) d.armed = true
}

function onUp(e: PointerEvent): void {
  const d = current
  if (!d || e.pointerId !== d.pointerId) return
  if (d.phase === 'pending') clearPending()
  else finish(true)
}

function onCancel(e: PointerEvent): void {
  const d = current
  if (!d || e.pointerId !== d.pointerId) return
  if (d.phase === 'pending') clearPending()
  else finish(false)
}

function clearPending(): void {
  const d = current
  if (d?.phase === 'pending') window.clearTimeout(d.hold)
  current = null
  unlisten()
}

/** Esc, window blur or resize: put everything back where it was. */
export function cancelDrag(): void {
  const d = current
  if (!d) return
  if (d.phase === 'pending') clearPending()
  else finish(false)
}

// ---- start ----

function start(p: Pending, e?: PointerEvent): void {
  const { edit, layout } = getState()
  const g = getBoardGeometry()
  const tile = p.slot.querySelector<HTMLElement>('.t')
  const index = edit ? edit.draft.items.findIndex((it) => it.key === p.key) : -1
  if (!edit || !layout || !g.scroller || !tile || index < 0 || getSession().dialog || !p.slot.isConnected) {
    clearPending()
    return
  }
  window.clearTimeout(p.hold)
  finishSettle()

  const items = edit.draft.items
  const moving = items[index]
  const rest = items.filter((it) => it.key !== p.key)
  const phone = layout.device === 'phone'
  const baseGrid = gridFor(layout, getState().device.cls)
  const grid: Grid = g.bandRows > 0 ? { ...baseGrid, band_rows: g.bandRows } : baseGrid
  // The slot, not the .t: hover lifts the .t by 1px.
  const rect = p.slot.getBoundingClientRect()
  const sr = g.scroller.getBoundingClientRect()
  const grabX = p.startX - rect.left
  const grabY = p.startY - rect.top
  const reduced = reducedMotion()

  const ghost = buildGhost(tile, rect.width, rect.height, grabX, grabY, g.cell, g.gap)
  ghost.style.transform = ghostTransform(rect.left, rect.top, 0, 1)
  document.body.appendChild(ghost)
  p.slot.classList.add('drag')
  document.body.classList.add('hearth-dragging')
  if (!p.touch && e) {
    try {
      p.slot.setPointerCapture(e.pointerId)
    } catch {
      // The pointer is already gone; the up / cancel listener ends the drag.
    }
  }

  const now = performance.now()
  const d: Active = {
    phase: 'dragging',
    key: p.key,
    pointerId: p.pointerId,
    touch: p.touch,
    slot: p.slot,
    startX: p.startX,
    startY: p.startY,
    x: p.x,
    y: p.y,
    grabX,
    grabY,
    ghost,
    startedAt: now,
    lastT: now,
    lastX: p.x,
    vx: 0,
    angle: reduced ? 0 : DRAG.restTilt,
    armed: false,
    reduced,
    before: edit.draft,
    gen: editGeneration(),
    moving,
    rest,
    grid,
    phone,
    index,
    shownItems: items,
    shown: pack(items, grid, phone),
    cell: null,
    rectLeft: sr.left,
    rectTop: sr.top,
    rectRight: sr.right,
    winX: window.scrollX,
    winY: window.scrollY,
    raf: 0,
    resume: suspendHistory(),
  }
  // Start in the cell the block currently occupies so lifting without moving
  // never rearranges neighbors.
  const startPl = d.shown[index]
  if (startPl) {
    d.cell = { hx: startPl.x, y: startPl.y }
  } else {
    const [tlx, tly] = boardPoint(d, d.x - d.grabX, d.y - d.grabY)
    const [w, h] = dims(d.moving.size, phone)
    d.cell = targetCell(null, tlx, tly, g.cell, g.gap, w, h, d.grid).cell
  }
  current = d
  swallowClick = true
  if (getState().ui.menu) setUI({ menu: null })
  window.addEventListener('blur', cancelDrag)
  window.addEventListener('resize', cancelDrag)
  requestAnimationFrame(() => ghost.classList.add('up'))
  d.raf = requestAnimationFrame(frame)
}

function buildGhost(tile: HTMLElement, w: number, h: number, grabX: number, grabY: number, cell: number, gap: number): HTMLElement {
  const wrap = document.createElement('div')
  wrap.className = 'drag-ghost'
  wrap.setAttribute('aria-hidden', 'true')
  wrap.style.width = `${w}px`
  wrap.style.height = `${h}px`
  wrap.style.transformOrigin = `${grabX}px ${grabY}px`
  wrap.style.setProperty('--cell', `${cell}px`)
  wrap.style.setProperty('--g', `${gap}px`)
  const clone = tile.cloneNode(true) as HTMLElement
  clone.classList.remove('sel')
  for (const a of ['tabindex', 'role', 'aria-label', 'title', 'id']) clone.removeAttribute(a)
  clone.querySelector('.del')?.remove()
  wrap.appendChild(clone)
  return wrap
}

// ---- every frame while dragging ----

/** Board-relative position of a viewport point (see BoardGeometry in home/geometry.ts). */
function boardPoint(d: Active, clientX: number, clientY: number): [number, number] {
  const g = getBoardGeometry()
  const left = d.rectLeft - (window.scrollX - d.winX)
  const top = d.rectTop - (window.scrollY - d.winY)
  const sl = g.scroller?.scrollLeft ?? 0
  const st = g.scroller?.scrollTop ?? 0
  return [clientX - left + sl - g.originLeft, clientY - top + st - g.originTop]
}

function autoScroll(d: Active, dt: number): void {
  if (!d.armed) return
  const g = getBoardGeometry()
  const el = g.scroller
  if (!el) return
  if (g.bandRows > 0) {
    const v = edgeSpeed(d.x, d.rectLeft, d.rectRight)
    const step = scrollStep(v, dt, el.scrollLeft, el.clientWidth, el.scrollWidth)
    if (step !== 0) el.scrollLeft += step
  } else {
    if (el.scrollWidth - el.clientWidth > 1) {
      const step = scrollStep(edgeSpeed(d.x, d.rectLeft, d.rectRight), dt, el.scrollLeft, el.clientWidth, el.scrollWidth)
      if (step !== 0) el.scrollLeft += step
    }
    const v = edgeSpeed(d.y, 0, window.innerHeight)
    const doc = document.scrollingElement ?? document.documentElement
    const step = scrollStep(v, dt, window.scrollY, window.innerHeight, doc.scrollHeight)
    if (step !== 0) window.scrollBy(0, step)
  }
}

function frame(now: number): void {
  const d = current
  if (!d || d.phase !== 'dragging') return
  if (!getState().edit || !d.slot.isConnected || editGeneration() !== d.gen) {
    finish(false)
    return
  }
  const dt = now - d.lastT
  d.lastT = now
  autoScroll(d, dt)

  // Lift and tilt.
  if (dt > 0) d.vx = smooth(d.vx, (d.x - d.lastX) / dt, DRAG.velocityAlpha)
  d.lastX = d.x
  const lift = liftProgress(now - d.startedAt, d.reduced)
  const target = tiltFor(d.vx, d.reduced)
  d.angle = d.reduced ? 0 : d.angle + (target - d.angle) * DRAG.tiltFollow
  const scale = d.reduced ? 1 : 1 + (DRAG.liftScale - 1) * lift
  d.ghost.style.transform = ghostTransform(d.x - d.grabX, d.y - d.grabY, d.angle * lift, scale)

  // Target cell: snapped from the ghost's top-left corner and computed from
  // `d.before.items` non-destructively so moving away lets pushed neighbors return.
  const g = getBoardGeometry()
  const activeGrid = g.bandRows > 0 ? { ...d.grid, band_rows: g.bandRows } : d.grid
  d.grid = activeGrid
  const [tlx, tly] = boardPoint(d, d.x - d.grabX, d.y - d.grabY)
  const [w, h] = dims(d.moving.size, d.phone)
  const snap = targetCell(d.cell, tlx, tly, g.cell, g.gap, w, h, activeGrid)
  if (!sameCell(snap.cell, d.cell)) {
    d.cell = snap.cell
    const moveIdx = d.before.items.findIndex((it) => it.key === d.key)
    if (moveIdx >= 0) {
      const next = placeFree(d.before.items, activeGrid, moveIdx, snap.col, snap.row, d.phone)
      d.shownItems = next
      d.shown = pack(next, activeGrid, d.phone)
      updateDraft((dr) => ({ ...dr, items: next }))
    }
  }
  d.raf = requestAnimationFrame(frame)
}

// ---- end ----

function finish(drop: boolean): void {
  const d = current
  if (!d || d.phase !== 'dragging') return
  current = null
  cancelAnimationFrame(d.raf)
  unlisten()
  document.body.classList.remove('hearth-dragging')
  try {
    if (d.slot.hasPointerCapture(d.pointerId)) d.slot.releasePointerCapture(d.pointerId)
  } catch {
    // Already released.
  }

  // The session moved to another layout while this drag was out (a 桌面流向
  // switch): what it reordered belonged to the old draft and left with it.
  if (editGeneration() !== d.gen) {
    d.resume()
    endGhost(d.ghost, d.slot)
    return
  }

  if (!drop && getState().edit) updateDraft(() => d.before)
  d.resume()
  if (drop) {
    recordStep(d.before)
    setUI({ focusKey: d.key })
  }

  // Glide into the slot's final rectangle, then hand back to the real block.
  const items = drop ? d.shownItems : d.before.items
  const g = getBoardGeometry()
  const p = pack(items, d.grid, d.phone).find((x) => x.key === d.key)
  if (!p || !g.scroller || d.reduced || !getState().edit) {
    endGhost(d.ghost, d.slot)
    return
  }
  const r = placementRect(p, g)
  const sr = g.scroller.getBoundingClientRect()
  const left = sr.left + g.originLeft + r.left - g.scroller.scrollLeft
  const top = sr.top + g.originTop + r.top - g.scroller.scrollTop
  const ghost = d.ghost
  ghost.classList.add('settle')
  ghost.style.transform = ghostTransform(left, top, 0, 1)
  const done = () => {
    if (settling?.ghost === ghost) finishSettle()
  }
  ghost.addEventListener('transitionend', (ev) => {
    if (ev.target === ghost && ev.propertyName === 'transform') done()
  })
  settling = { ghost, slot: d.slot, timer: window.setTimeout(done, DRAG.settleMs + 80) }
}

function endGhost(ghost: HTMLElement, slot: HTMLElement): void {
  ghost.remove()
  slot.classList.remove('drag')
}

/** Ends a settle animation at once (a new press, or its timer). */
function finishSettle(): void {
  const s = settling
  if (!s) return
  settling = null
  window.clearTimeout(s.timer)
  endGhost(s.ghost, s.slot)
}

// ---- the hook ----

export interface DragProps {
  onPointerDown: (e: ReactPointerEvent<HTMLElement>) => void
  onClick: (e: MouseEvent<HTMLElement>) => void
  onDragStart: (e: DragEvent<HTMLElement>) => void
  onContextMenu: (e: MouseEvent<HTMLElement>) => void
}

/**
 * Props for a block's `.slot`. Inert while browsing. In edit mode: press and
 * drag to move (mouse / pen after 4px, touch after a 200ms hold), "−" to
 * remove, and a tap of a finger or a pen opens the block's menu (sizes,
 * remove) — on a touch screen that is the only way to it, since a long press
 * there is taken by the drag and opens the preview while browsing.
 */
export function useDrag(key: string): DragProps {
  return useMemo<DragProps>(
    () => ({
      onPointerDown: (e) => {
        lastPointerType = e.pointerType
        // A drag that ended without a click (touch) must not swallow this press's click.
        swallowClick = false
        if (!e.isPrimary || current || !getState().edit || getSession().dialog) return
        if (e.pointerType === 'mouse' && e.button !== 0) return
        const target = e.target instanceof Element ? e.target : null
        if (target?.closest('.del')) return
        const touch = e.pointerType === 'touch'
        const p: Pending = {
          phase: 'pending',
          key,
          pointerId: e.pointerId,
          touch,
          slot: e.currentTarget,
          startX: e.clientX,
          startY: e.clientY,
          x: e.clientX,
          y: e.clientY,
          hold: 0,
        }
        if (touch) {
          p.hold = window.setTimeout(() => {
            if (current === p) start(p)
          }, DRAG.touchHoldMs)
        }
        current = p
        listen()
      },
      onClick: (e) => {
        if (!getState().edit) return
        if (swallowClick) {
          swallowClick = false
          return
        }
        const target = e.target instanceof Element ? e.target : null
        if (target?.closest('.del')) {
          e.stopPropagation()
          removeBlock(key)
          return
        }
        if (lastPointerType !== 'mouse') {
          setUI({ menu: { key, x: e.clientX, y: e.clientY }, focusKey: key })
        }
      },
      onContextMenu: (e) => {
        // Spacers have no menu; keep the browser's own menu off them while editing.
        // App blocks handle the context menu on their .t (Tile).
        if (getState().edit && !key.startsWith('app:')) e.preventDefault()
      },
      onDragStart: (e) => {
        // Native image drag would steal the pointer (pointercancel) in the middle of ours.
        e.preventDefault()
      },
    }),
    [key],
  )
}
