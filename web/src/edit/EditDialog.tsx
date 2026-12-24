import { useEffect, useRef, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { t, useLocale } from '../i18n'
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
  useLocale()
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
        <h2 id="ed-dlg-title">{t('edit.conflict.title', { actor: dialog.actor })}</h2>
        <p id="ed-dlg-desc">{t('edit.conflict.desc')}</p>
        <div className="ed-actions">
          <button type="button" className="btn" onClick={discardMine}>
            {t('edit.conflict.discardMine')}
          </button>
          <button type="button" className="btn pri" data-autofocus onClick={() => void keepMine()}>
            {t('edit.conflict.keepMine')}
          </button>
        </div>
      </>
    ) : (
      <>
        <h2 id="ed-dlg-title">{t('edit.discard.title')}</h2>
        <p id="ed-dlg-desc">{t('edit.discard.desc')}</p>
        <div className="ed-actions">
          <button type="button" className="btn" onClick={confirmDiscard}>
            {t('edit.discard.confirm')}
          </button>
          <button type="button" className="btn pri" data-autofocus onClick={closeDialog}>
            {t('edit.discard.keep')}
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
