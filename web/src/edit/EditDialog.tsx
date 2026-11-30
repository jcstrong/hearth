import { useEffect, useRef, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { closeDialog, confirmDiscard, discardMine, keepMine, useSession } from './session'

/**
 * The two questions an edit session can ask (visual direction §10.3):
 *  - commit hit a newer version: 以我的为准 / 放弃我的修改;
 *  - Esc with unsaved changes: 继续编辑 / 放弃修改.
 * A modal on <body> (outside the scroller and its edge mask), focus kept
 * inside, Esc (handled in useEditKeys) or a click on the scrim closes it and
 * keeps editing.
 */
export function EditDialog() {
  const dialog = useSession((s) => s.dialog)
  const ref = useRef<HTMLDivElement>(null)
  const kind = dialog?.kind

  useEffect(() => {
    if (!kind) return
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    ref.current?.querySelector<HTMLElement>('[data-autofocus]')?.focus()
    return () => {
      if (opener?.isConnected) opener.focus({ preventScroll: true })
    }
  }, [kind])

  if (!dialog) return null

  const trap = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'Tab') return
    const buttons = [...(ref.current?.querySelectorAll<HTMLElement>('button') ?? [])]
    if (buttons.length === 0) return
    const i = buttons.indexOf(document.activeElement as HTMLElement)
    const next = e.shiftKey ? (i <= 0 ? buttons.length - 1 : i - 1) : i === buttons.length - 1 ? 0 : i + 1
    e.preventDefault()
    buttons[next].focus()
  }

  const body =
    dialog.kind === 'conflict' ? (
      <>
        <h2 id="ed-dlg-title">布局已被{dialog.actor}修改</h2>
        <p id="ed-dlg-desc">你编辑期间，这份布局有了更新的版本。以你的为准会覆盖那次修改（之后仍可在变更记录里还原）。</p>
        <div className="ed-actions">
          <button type="button" className="btn" onClick={discardMine}>
            放弃我的修改
          </button>
          <button type="button" className="btn pri" data-autofocus onClick={() => void keepMine()}>
            以我的为准
          </button>
        </div>
      </>
    ) : (
      <>
        <h2 id="ed-dlg-title">放弃未提交的修改？</h2>
        <p id="ed-dlg-desc">这次编辑的改动还没有提交，退出后不会保存。</p>
        <div className="ed-actions">
          <button type="button" className="btn" onClick={confirmDiscard}>
            放弃修改
          </button>
          <button type="button" className="btn pri" data-autofocus onClick={closeDialog}>
            继续编辑
          </button>
        </div>
      </>
    )

  return createPortal(
    <div
      className="ed-scrim"
      onPointerDown={(e) => {
        if (e.target === e.currentTarget) closeDialog()
      }}
    >
      <div
        ref={ref}
        className="ed-dlg"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="ed-dlg-title"
        aria-describedby="ed-dlg-desc"
        onKeyDown={trap}
      >
        {body}
      </div>
    </div>,
    document.body,
  )
}
