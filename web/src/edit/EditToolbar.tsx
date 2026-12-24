import { useState } from 'react'
import { t, useLocale } from '../i18n'
import { TimeMachineIcon } from '../home/icons'
import { setUI, useStore } from '../state/store'
import { EditDialog } from './EditDialog'
import { QuickLinkDialog } from './QuickLinkDialog'
import { commitEdit, compactBoard, conflictActor, redo, undo, useSession } from './session'
import './edit.css'

const IS_MAC = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform || navigator.userAgent)
const MOD = IS_MAC ? '⌘' : 'Ctrl+'
const SHIFT = IS_MAC ? '⇧' : 'Shift+'

const Plus = () => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden="true">
    <path d="M12 5v14M5 12h14" />
  </svg>
)
const LinkIcon = () => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
    <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
  </svg>
)
const CompactIcon = () => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <rect x="4" y="4" width="6.5" height="6.5" rx="1.5" />
    <rect x="13.5" y="4" width="6.5" height="6.5" rx="1.5" />
    <rect x="4" y="13.5" width="6.5" height="6.5" rx="1.5" />
    <path d="M19.5 19.5 14 14M14 18.5V14h4.5" />
  </svg>
)
const UndoIcon = () => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="M9 14 4 9l5-5" />
    <path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11" />
  </svg>
)
const RedoIcon = () => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d="m15 14 5-5-5-5" />
    <path d="M20 9H9.5a5.5 5.5 0 0 0 0 11H13" />
  </svg>
)

/**
 * The top bar while editing (visual direction §10.3): 添加组件 (the library),
 * 外观, 撤销, 重做, 完成. A notice appears when the layout changed on the
 * server during the session; 完成 then runs into the conflict dialog.
 */
export function EditToolbar() {
  useLocale()
  const panel = useStore((s) => s.ui.panel)
  const stale = useStore((s) => s.edit?.stale ?? false)
  const canUndo = useSession((s) => s.canUndo)
  const canRedo = useSession((s) => s.canRedo)
  const saving = useSession((s) => s.saving)
  const staleActor = useSession((s) => s.staleActor)
  const [linkOpen, setLinkOpen] = useState(false)

  const toggle = (name: 'library' | 'appearance' | 'snapshots') => setUI({ panel: panel === name ? null : name })
  const staleText = t('edit.conflict.title', { actor: conflictActor(staleActor) })

  return (
    <div className="tb ed-tb">
      {stale && (
        <span className="ed-stale" role="status" title={t('edit.toolbar.staleTitle', { text: staleText })}>
          <i className="dot" aria-hidden="true" />
          <span className="ed-txt">{staleText}</span>
        </span>
      )}
      <button
        type="button"
        className="btn ed-add"
        aria-pressed={panel === 'library'}
        aria-label={t('edit.toolbar.addApp')}
        onClick={() => toggle('library')}
      >
        <Plus />
        <span className="ed-txt">{t('edit.toolbar.addApp')}</span>
      </button>
      <button
        type="button"
        className="btn ed-link"
        aria-label={t('edit.toolbar.addLink')}
        title={t('edit.toolbar.addLinkTitle')}
        disabled={saving}
        onClick={() => {
          if (panel !== null) setUI({ panel: null })
          setLinkOpen(true)
        }}
      >
        <LinkIcon />
        <span className="ed-txt">{t('edit.toolbar.addLink')}</span>
      </button>
      <button
        type="button"
        className="btn ed-compact"
        aria-label={t('edit.toolbar.compact')}
        title={t('edit.toolbar.compactTitle')}
        disabled={saving}
        onClick={compactBoard}
      >
        <CompactIcon />
        <span className="ed-txt">{t('edit.toolbar.compact')}</span>
      </button>
      <button type="button" className="btn" aria-pressed={panel === 'appearance'} onClick={() => toggle('appearance')}>
        {t('edit.toolbar.appearance')}
      </button>
      <button
        type="button"
        className="ib ed-ib"
        aria-label={t('edit.toolbar.snapshots')}
        title={t('edit.toolbar.snapshots')}
        aria-pressed={panel === 'snapshots'}
        onClick={() => toggle('snapshots')}
      >
        <TimeMachineIcon />
      </button>
      <button
        type="button"
        className="ib ed-ib"
        aria-label={t('edit.toolbar.undo')}
        title={t('edit.toolbar.undoTitle', { mod: MOD })}
        disabled={!canUndo || saving}
        onClick={undo}
      >
        <UndoIcon />
      </button>
      <button
        type="button"
        className="ib ed-ib"
        aria-label={t('edit.toolbar.redo')}
        title={t('edit.toolbar.redoTitle', { shift: SHIFT, mod: MOD })}
        disabled={!canRedo || saving}
        onClick={redo}
      >
        <RedoIcon />
      </button>
      <button type="button" className="btn pri" disabled={saving} onClick={() => void commitEdit()}>
        {saving ? t('common.saving') : t('common.done')}
      </button>
      <EditDialog />
      <QuickLinkDialog open={linkOpen} onClose={() => setLinkOpen(false)} />
    </div>
  )
}
