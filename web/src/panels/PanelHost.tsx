import { useEffect, useRef } from 'react'
import { t, useLocale } from '../i18n'
import { CloseIcon } from '../home/icons'
import { setUI, useStore } from '../state/store'
import { AppearancePanel } from './AppearancePanel'
import { SnapshotsPanel } from './SnapshotsPanel'
import './panels.css'

/**
 * The settings drawer for appearance or layout snapshots. It does not dim the
 * screen (parameter changes show on the board right away) and does not trap
 * the focus. Esc is handled by keyboard.ts. `library` is rendered by
 * LibraryPanel (B7), not here.
 */
export function PanelHost() {
  const panel = useStore((s) => s.ui.panel)
  const editing = useStore((s) => s.edit !== null)

  // Leaving edit mode closes the drawer. `exitEdit` (called by the edit toolbar's
  // 完成) only drops the edit session, so a drawer opened while editing would
  // otherwise stay on screen in browse mode. Drawers opened while browsing are
  // unaffected: `edit` was already null, so the transition never fires.
  const wasEditing = useRef(editing)
  useEffect(() => {
    if (wasEditing.current && !editing && (panel === 'appearance' || panel === 'snapshots')) {
      setUI({ panel: null })
    }
    wasEditing.current = editing
  }, [editing, panel])

  if (panel !== 'appearance' && panel !== 'snapshots') return null
  return <Drawer page={panel} />
}

function Drawer({ page }: { page: 'appearance' | 'snapshots' }) {
  useLocale()
  const ref = useRef<HTMLElement>(null)
  const title = page === 'appearance' ? t('panel.appearance') : t('panel.snapshots')

  // Focus goes into the drawer when it opens and back to where it came from when it closes.
  useEffect(() => {
    const el = ref.current
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    el?.querySelector<HTMLElement>('button, input, select, [tabindex]')?.focus({ preventScroll: true })
    return () => {
      const now = document.activeElement
      const lost = !now || now === document.body || el?.contains(now)
      if (lost && opener?.isConnected) opener.focus({ preventScroll: true })
    }
  }, [])

  return (
    <aside ref={ref} className="drawer" role="dialog" aria-label={title}>
      <header className="dr-head">
        <h2 className="dr-title">{title}</h2>
        <button type="button" className="dr-close" aria-label={t('common.close')} onClick={() => setUI({ panel: null })}>
          <CloseIcon />
        </button>
      </header>
      <div className="dr-body">
        {page === 'appearance' ? <AppearancePanel /> : <SnapshotsPanel />}
      </div>
    </aside>
  )
}
