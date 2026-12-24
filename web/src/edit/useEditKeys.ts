import { useEffect } from 'react'
import { t } from '../i18n'
import { nudge, type NudgeDir } from '../grid/order'
import { focusTile, tileElement } from '../home/keyboard'
import { getState, setUI, updateDraft } from '../state/store'
import {
  announce,
  boardGrid,
  closeDialog,
  getSession,
  installSession,
  redo,
  removeBlock,
  requestExit,
  undo,
} from './session'
import { cancelDrag, isDragging } from './useDrag'

// Edit-mode keys (B7). Registered after B6's useGlobalKeys, so a key B6
// consumed (Esc closing the menu, the preview or a drawer) arrives here with
// defaultPrevented and is skipped.
//
//   Esc                 cancel the drag > close the dialog > close the library > leave edit mode
//                       (asking first when the draft has changes)
//   ⌘/Ctrl+Z            undo;  ⇧⌘/Ctrl+Shift+Z or Ctrl+Y  redo
//   Alt+←/↑ Alt+→/↓     move the focused block one place earlier / later in the order
//   Delete / Backspace  remove the focused block (same as its "−")

const SLOT = '.board .slot[data-key]'

function isEditable(t: EventTarget | null): boolean {
  if (!(t instanceof HTMLElement)) return false
  return t.isContentEditable || t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT'
}

/** The block keys act on: the one holding the focus, else the last focused / hovered one. */
function focusedKey(t: EventTarget | null): string | null {
  const { edit, ui } = getState()
  if (!edit) return null
  const slot = t instanceof Element ? t.closest<HTMLElement>(SLOT) : null
  const key = slot?.dataset.key ?? ui.focusKey
  return key && edit.draft.items.some((it) => it.key === key) ? key : null
}

function moveBy(key: string, dir: NudgeDir): void {
  const { edit, layout } = getState()
  if (!edit || !layout) return
  const grid = boardGrid(layout)
  const phone = layout.device === 'phone'
  const next = nudge(edit.draft.items, key, dir, grid, phone)
  if (!next) return
  updateDraft((d) => ({ ...d, items: next }))
  setUI({ focusKey: key })
  if (grid.band_rows === 0) {
    const to = next.findIndex((it) => it.key === key)
    if (to >= 0) announce(t('edit.keys.movedTo', { pos: to + 1, total: next.length }))
  } else {
    const label: Record<NudgeDir, string> = {
      left: t('edit.keys.nudge.left'),
      right: t('edit.keys.nudge.right'),
      up: t('edit.keys.nudge.up'),
      down: t('edit.keys.nudge.down'),
    }
    announce(label[dir])
  }
  requestAnimationFrame(() => {
    focusTile(key)
    tileElement(key)?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
  })
}

function onKeyDown(e: KeyboardEvent): void {
  if (e.defaultPrevented || e.isComposing) return
  const { edit, ui } = getState()
  if (!edit) return
  const session = getSession()

  if (e.key === 'Escape') {
    if (isDragging()) {
      e.preventDefault()
      cancelDrag()
    } else if (session.dialog) {
      e.preventDefault()
      closeDialog()
    } else if (ui.panel === 'library') {
      e.preventDefault()
      setUI({ panel: null })
    } else if (!ui.menu && !ui.preview && !ui.panel) {
      e.preventDefault()
      requestExit()
    }
    return
  }
  if (session.dialog || isDragging() || session.saving) return

  const mod = e.metaKey || e.ctrlKey
  const lower = e.key.length === 1 ? e.key.toLowerCase() : e.key
  if (mod && !e.altKey && (e.code === 'KeyZ' || lower === 'z')) {
    if (isEditable(e.target)) return // the field's own undo
    e.preventDefault()
    if (e.shiftKey) redo()
    else undo()
    return
  }
  if (e.ctrlKey && !e.metaKey && !e.altKey && !e.shiftKey && (e.code === 'KeyY' || lower === 'y')) {
    if (isEditable(e.target)) return
    e.preventDefault()
    redo()
    return
  }

  if (isEditable(e.target) || ui.menu || ui.preview) return

  if (e.altKey && !mod && !e.shiftKey) {
    const dir: NudgeDir | null =
      e.key === 'ArrowLeft'
        ? 'left'
        : e.key === 'ArrowRight'
          ? 'right'
          : e.key === 'ArrowUp'
            ? 'up'
            : e.key === 'ArrowDown'
              ? 'down'
              : null
    if (!dir) return
    const key = focusedKey(e.target)
    if (!key) return
    e.preventDefault()
    moveBy(key, dir)
    return
  }

  if ((e.key === 'Delete' || e.key === 'Backspace') && !mod && !e.altKey) {
    // Only when the focus is on a block, so Backspace elsewhere never deletes.
    const slot = e.target instanceof Element ? e.target.closest<HTMLElement>(SLOT) : null
    const key = slot?.dataset.key
    if (!key || e.repeat) return
    e.preventDefault()
    const items = edit.draft.items
    const i = items.findIndex((it) => it.key === key)
    const next = items[i + 1]?.key ?? items[i - 1]?.key ?? null
    removeBlock(key)
    if (next) {
      setUI({ focusKey: next })
      requestAnimationFrame(() => focusTile(next))
    }
  }
}

/** Installs the edit keys and the edit session's store listener for as long as the caller is mounted. */
export function useEditKeys(): void {
  useEffect(() => {
    const stop = installSession()
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      stop()
    }
  }, [])
}
