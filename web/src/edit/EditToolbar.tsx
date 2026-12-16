import { useState } from 'react'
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
  const panel = useStore((s) => s.ui.panel)
  const stale = useStore((s) => s.edit?.stale ?? false)
  const canUndo = useSession((s) => s.canUndo)
  const canRedo = useSession((s) => s.canRedo)
  const saving = useSession((s) => s.saving)
  const staleActor = useSession((s) => s.staleActor)
  const [linkOpen, setLinkOpen] = useState(false)

  const toggle = (name: 'library' | 'appearance' | 'snapshots') => setUI({ panel: panel === name ? null : name })
  const staleText = `布局已被${conflictActor(staleActor)}修改`

  return (
    <div className="tb ed-tb">
      {stale && (
        <span className="ed-stale" role="status" title={`${staleText}，点「完成」时可选择保留哪一份`}>
          <i className="dot" aria-hidden="true" />
          <span className="ed-txt">{staleText}</span>
        </span>
      )}
      <button
        type="button"
        className="btn ed-add"
        aria-pressed={panel === 'library'}
        aria-label="添加应用"
        onClick={() => toggle('library')}
      >
        <Plus />
        <span className="ed-txt">添加应用</span>
      </button>
      <button
        type="button"
        className="btn ed-link"
        aria-label="添加链接"
        title="输入网址，自动识别名称、图标与地址类型并添加到主屏"
        disabled={saving}
        onClick={() => {
          if (panel !== null) setUI({ panel: null })
          setLinkOpen(true)
        }}
      >
        <LinkIcon />
        <span className="ed-txt">添加链接</span>
      </button>
      <button
        type="button"
        className="btn ed-compact"
        aria-label="补空"
        title="消除空隙，按当前顺序紧密排布"
        disabled={saving}
        onClick={compactBoard}
      >
        <CompactIcon />
        <span className="ed-txt">补空</span>
      </button>
      <button type="button" className="btn" aria-pressed={panel === 'appearance'} onClick={() => toggle('appearance')}>
        外观
      </button>
      <button
        type="button"
        className="ib ed-ib"
        aria-label="布局快照"
        title="布局快照"
        aria-pressed={panel === 'snapshots'}
        onClick={() => toggle('snapshots')}
      >
        <TimeMachineIcon />
      </button>
      <button
        type="button"
        className="ib ed-ib"
        aria-label="撤销"
        title={`撤销（${MOD}Z）`}
        disabled={!canUndo || saving}
        onClick={undo}
      >
        <UndoIcon />
      </button>
      <button
        type="button"
        className="ib ed-ib"
        aria-label="重做"
        title={`重做（${SHIFT}${MOD}Z）`}
        disabled={!canRedo || saving}
        onClick={redo}
      >
        <RedoIcon />
      </button>
      <button type="button" className="btn pri" disabled={saving} onClick={() => void commitEdit()}>
        {saving ? '保存中…' : '完成'}
      </button>
      <EditDialog />
      <QuickLinkDialog open={linkOpen} onClose={() => setLinkOpen(false)} />
    </div>
  )
}
