import { useEffect } from 'react'
import { gridFor } from '../grid/device'
import { pack } from '../grid/pack'
import { openApp } from '../lib/open'
import type { Placement } from '../lib/types'
import { closeBoardMenu, closeLibraryMenu, closeSearch, enterEdit, getState, setUI, showToast } from '../state/store'
import { reloadAppWidgets } from '../widget/frameState'
import { navigate, type Direction } from './nav'

// Global keyboard handling for the browsing state (B6): arrow navigation,
// Enter, Space, Esc, E, Shift+F10 / the menu key. One window listener reads
// the store when a key arrives, so it never goes stale. The pointer listeners
// below keep the block focus in step with hover (visual direction §10.2).
//
// Priority for Esc (and for who sees a key first): context menu, preview,
// appearance / change-log panel, then the rest. A key this handler consumes
// gets preventDefault(); handlers that run later (B7's edit keys, registered
// after this one) must skip events with `defaultPrevented`.
//
// In the preview of an app's page the keys are shared: a button of its bar
// keeps its own Enter while Space and Esc close the preview, and the picker it
// opens is a dialog of its own. Hosted / same-origin preview frames forward
// Space and Esc back to the host; cross-origin frames cannot, which is why
// that preview has a 关闭 button and closes on the scrim.
//
// Keys are left alone while a text field has focus, with Ctrl / Meta / Alt
// held (Alt+arrows belong to editing, B7), and while the focus is on some
// other control (a toolbar button keeps its own Enter and Space).

const ARROWS: Record<string, Direction> = {
  ArrowLeft: 'left',
  ArrowRight: 'right',
  ArrowUp: 'up',
  ArrowDown: 'down',
}

const SLOT = '.board .slot[data-key]'
const CHROME = '.home-head, .rail'

function hasOpenOverlay(ui: ReturnType<typeof getState>['ui']): boolean {
  return Boolean(ui.menu || ui.libraryMenu || ui.boardMenu || ui.preview || ui.settings || ui.bell || ui.search || ui.panel)
}

// ---- DOM helpers shared with the menu and the preview ----

/** The slot container of a block (unscaled by `.t`'s hover or previewing transforms). */
export function slotElement(key: string): HTMLElement | null {
  return document.querySelector<HTMLElement>(`${SLOT}[data-key="${CSS.escape(key)}"]`)
}

/** The focusable element of a block (the `.t` inside its slot). */
export function tileElement(key: string): HTMLElement | null {
  return document.querySelector<HTMLElement>(`${SLOT}[data-key="${CSS.escape(key)}"] .t`)
}

/** Measures the unscaled board slot rect for a tile when not inside settings. */
export function measureTileRect(tileKey: string | undefined): { left: number; top: number; width: number; height: number } | null {
  if (!tileKey || getState().ui.settings !== null) return null
  const r = slotElement(tileKey)?.getBoundingClientRect()
  if (!r || r.width <= 0 || r.height <= 0) return null
  return { left: r.left, top: r.top, width: r.width, height: r.height }
}

/** Focuses a block's element, if it is on screen. */
export function focusTile(key: string | null | undefined): void {
  if (key) tileElement(key)?.focus()
}

// After an overlay closes its own focus handling is still unwinding, so
// focus goes back one frame later.
function focusTileSoon(key: string | null | undefined): void {
  if (key) requestAnimationFrame(() => focusTile(key))
}

/**
 * Gives the focus back to the element that had it before a menu opened. One
 * frame later, because the menu's own entry still has it while it unmounts.
 */
export function refocus(opener: HTMLElement | null): void {
  requestAnimationFrame(() => {
    if (opener?.isConnected) opener.focus({ preventScroll: true })
  })
}

// Last known pointer position; null when it has never moved or has left the
// window. Closing the preview needs it for a hit test, because while the
// scrim is up no block is :hover and hover only updates on the next move.
let pointerX: number | null = null
let pointerY: number | null = null

function onPointerMove(e: PointerEvent): void {
  pointerX = e.clientX
  pointerY = e.clientY
}

function onPointerOut(e: PointerEvent): void {
  if (!e.relatedTarget) {
    pointerX = null
    pointerY = null
  }
}

/** The app block at a viewport position, if any; gaps and the background do not count. */
function tileAt(x: number | null, y: number | null): string | null {
  if (x === null || y === null) return null
  const el = document.elementFromPoint(x, y)
  const key = el instanceof Element ? el.closest<HTMLElement>(SLOT)?.dataset.key : undefined
  return key && appOfKey(key) ? key : null
}

/**
 * Focus follows the pointer between blocks: when the pointer moves onto a
 * block while the focus sits on another one, the focus moves over, so the
 * focus ring does not stay behind on the block the pointer left and Space /
 * Enter act on the block under the pointer. When focus sits on a top-bar or
 * rail button (e.g. restored after closing settings), moving onto a block
 * blurs it back to the page so board keys act on the hovered block. Never
 * runs while an overlay or edit session manages its own focus.
 */
function onMouseOver(e: MouseEvent): void {
  const { ui, edit } = getState()
  if (hasOpenOverlay(ui) || edit) return
  const slot = e.target instanceof Element ? e.target.closest<HTMLElement>(SLOT) : null
  const key = slot?.dataset.key
  if (!key || !appOfKey(key)) return
  const active = document.activeElement
  if (!(active instanceof Element)) return
  const activeSlot = active.closest(SLOT)
  if (activeSlot) {
    if (activeSlot !== slot) tileElement(key)?.focus({ preventScroll: true })
    return
  }
  if (active instanceof HTMLElement && active.closest(CHROME) !== null) {
    active.blur()
  }
}

export function closeMenu(restoreFocus = false): void {
  const key = getState().ui.menu?.key
  setUI({ menu: null })
  if (restoreFocus) focusTileSoon(key)
}

/**
 * Closes the preview. A frame later, once the scrim is gone, the focus goes
 * to the block under the pointer when there is one (hover selects, §10.2)
 * and back to the block that was shown otherwise, so keyboard navigation
 * keeps its place.
 */
export function closePreview(): void {
  const { ui } = getState()
  if (!ui.preview) return
  const shown = ui.focusKey ?? (ui.preview && 'key' in ui.preview ? ui.preview.key : null)
  // Snapshot the pointer before the overlay goes, so boundary events fired
  // while the scrim is removed cannot clear it ahead of the hit test.
  const x = pointerX
  const y = pointerY
  setUI({ preview: null })
  requestAnimationFrame(() => {
    if (getState().ui.settings !== null) return
    const hovered = tileAt(x, y)
    if (hovered && hovered !== shown) setUI({ focusKey: hovered })
    focusTile(hovered ?? shown)
  })
}

export function openPreview(key: string, opts: { held?: boolean } = {}): void {
  const { edit, ui } = getState()
  if (edit) return
  if (ui.preview?.key !== key) {
    const app = appOfKey(key)
    if (app) reloadAppWidgets(app.id)
  }
  releasePending = opts.held === true
  setUI({ menu: null, preview: { key }, focusKey: key })
}

// The finger that opened the preview by a long press on a block is still down
// when it appears, and the browser may make a click of its release — on
// whatever lies under it now: the scrim, a button of the preview's bar. That
// one click is swallowed (onClick below). The next press ends the wait, so
// every tap after the release acts normally.
let releasePending = false

function onPointerDown(): void {
  releasePending = false
}

function onClick(e: MouseEvent): void {
  if (!releasePending) return
  releasePending = false
  e.stopPropagation()
  e.preventDefault()
}

/** Opens the context menu to the right of a block, as the menu key and Shift+F10 do. */
export function openMenuAt(key: string): void {
  const el = tileElement(key)
  if (!el) return
  const r = el.getBoundingClientRect()
  setUI({ menu: { key, x: r.right, y: r.top }, focusKey: key })
}

// ---- what the keys act on ----

/** Blocks that can take focus, in layout order, with their screen placement. */
function focusablePlacements(): Placement[] {
  const { layout, edit, apps } = getState()
  if (!layout) return []
  const items = edit?.draft.items ?? layout.items
  const known = new Set(apps.map((a) => a.id))
  const placed = pack(items, gridFor(layout, getState().device.cls), layout.device === 'phone')
  return placed.filter((_, i) => items[i].kind === 'app' && known.has(items[i].app_id ?? ''))
}

function appOfKey(key: string | null | undefined) {
  if (!key) return undefined
  const { layout, edit, apps } = getState()
  const items = edit?.draft.items ?? layout?.items
  const id = items?.find((i) => i.key === key)?.app_id
  return id ? apps.find((a) => a.id === id) : undefined
}

/** True when a key started in a control — a button, a link, a field — inside a dialog. */
function onDialogControl(t: EventTarget | null): boolean {
  return t instanceof Element && t.closest('[role="dialog"] button, [role="dialog"] a, [role="dialog"] input, [role="dialog"] select, [role="dialog"] textarea') !== null
}

function isEditable(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false
  return t.isContentEditable || t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT'
}

function isBodyLike(t: EventTarget | null): boolean {
  return t === null || t === document.body || t === document.documentElement || t === document
}

/** True when the focus is on the board (or nowhere), i.e. where board keys apply. */
function inBoardContext(t: EventTarget | null): boolean {
  if (isBodyLike(t)) return true
  return t instanceof Element && t.closest('.scroller, .board') !== null
}

/**
 * The block a key acts on: the one that holds the focus, or, when nothing is
 * focused, the one under the pointer (hover selects, visual direction §10.2).
 */
function targetKey(t: EventTarget | null): string | null {
  const slot = t instanceof Element ? t.closest<HTMLElement>(SLOT) : null
  const key = slot?.dataset.key ?? document.querySelector<HTMLElement>(`${SLOT}:hover`)?.dataset.key ?? null
  return key && appOfKey(key) ? key : null
}

function moveFocus(from: string | null, dir: Direction): boolean {
  const next = navigate(focusablePlacements(), from, dir)
  if (!next) return false
  setUI({ focusKey: next })
  focusTile(next)
  return true
}

function movePreview(from: string, dir: Direction): void {
  const next = navigate(focusablePlacements(), from, dir)
  if (!next) return
  const app = appOfKey(next)
  if (app) reloadAppWidgets(app.id)
  setUI({ preview: { key: next }, focusKey: next })
  tileElement(next)?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
}

function open(key: string): void {
  const app = appOfKey(key)
  if (app) openApp(app, (m) => void showToast(m))
}

function onKeyDown(e: KeyboardEvent): void {
  if (e.defaultPrevented || e.isComposing) return
  const { ui, edit, layout } = getState()
  const key = e.key

  if (ui.menu || ui.libraryMenu || ui.boardMenu) {
    // A menu handles its own keys while it has focus; Esc works from anywhere.
    if (key === 'Escape') {
      e.preventDefault()
      if (ui.menu) closeMenu(true)
      else if (ui.libraryMenu) closeLibraryMenu()
      else closeBoardMenu()
    }
    return
  }

  if (ui.search) {
    // The search field has the focus and closes itself on Esc; from anywhere else the same key closes it.
    if (key === 'Escape') {
      e.preventDefault()
      closeSearch()
    }
    return
  }

  if (ui.preview) {
    // The picker the preview opened has the focus: its keys are its own (it handles Esc itself).
    if (e.target instanceof Element && e.target.closest('.pk-modal')) return
    if (e.ctrlKey || e.metaKey || e.altKey) return
    const from = ui.preview.key
    if (key === 'Escape' || (key === ' ' && !e.shiftKey && !isEditable(e.target))) {
      e.preventDefault()
      if (!e.repeat) closePreview()
      return
    }
    // On a button of the preview Enter presses it; Space and Esc still close.
    if (onDialogControl(e.target)) return
    if (key === 'Enter') {
      e.preventDefault()
      if (!e.repeat) {
        open(from)
        closePreview()
      }
    } else if (key === 'Tab') {
      e.preventDefault() // the focus stays in the preview
    } else if (ARROWS[key] && !e.shiftKey && ui.settings === null) {
      e.preventDefault()
      movePreview(from, ARROWS[key])
    }
    return
  }

  if (key === 'Escape' && (ui.panel === 'appearance' || ui.panel === 'snapshots')) {
    e.preventDefault()
    setUI({ panel: null })
    return
  }

  if (isEditable(e.target)) return
  if (e.ctrlKey || e.metaKey || e.altKey) return

  // Shift+F10 and the menu key: the menu of the focused block, to its right.
  if (key === 'ContextMenu' || (key === 'F10' && e.shiftKey)) {
    const k = targetKey(e.target) ?? (inBoardContext(e.target) ? ui.focusKey : null)
    if (k && appOfKey(k)) {
      e.preventDefault()
      openMenuAt(k)
    }
    return
  }

  if (
    key === ' ' &&
    !e.shiftKey &&
    !e.repeat &&
    !edit &&
    !hasOpenOverlay(ui) &&
    e.target instanceof HTMLElement &&
    e.target.closest(CHROME) !== null &&
    !e.target.matches(':hover')
  ) {
    const hovered = document.querySelector<HTMLElement>(`${SLOT}:hover`)?.dataset.key ?? tileAt(pointerX, pointerY)
    if (hovered && appOfKey(hovered)) {
      e.preventDefault()
      e.target.blur()
      openPreview(hovered)
      return
    }
  }

  if (e.shiftKey || !inBoardContext(e.target)) return

  const dir = ARROWS[key]
  if (dir) {
    const from = targetKey(e.target) ?? ui.focusKey
    if (moveFocus(from, dir)) e.preventDefault()
    return
  }

  if (e.repeat) return
  if (key === ' ' || key === 'Enter') {
    if (edit) return // while editing a block is dragged, not opened
    const k = targetKey(e.target)
    if (!k) return
    e.preventDefault()
    if (key === 'Enter') open(k)
    else openPreview(k)
    return
  }

  if ((key === 'e' || key === 'E') && !edit && layout) {
    e.preventDefault()
    enterEdit()
  }
}

/** Installs the window key and pointer handlers for as long as the calling component is mounted. */
export function useGlobalKeys(): void {
  useEffect(() => {
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerout', onPointerOut)
    window.addEventListener('mouseover', onMouseOver)
    window.addEventListener('pointerdown', onPointerDown, true)
    window.addEventListener('click', onClick, true)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerout', onPointerOut)
      window.removeEventListener('mouseover', onMouseOver)
      window.removeEventListener('pointerdown', onPointerDown, true)
      window.removeEventListener('click', onClick, true)
    }
  }, [])
}
