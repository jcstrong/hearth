import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent } from 'react'
import { t, useLocale } from '../i18n'
import { api } from '../lib/api'
import { resolveMode, tokensFor } from '../design/theme'
import { usePrefersDark } from '../icon/useIconMetrics'
import type { HerrError, LayoutId, SnapshotDetail, SnapshotLayout } from '../lib/types'
import { showToast, toHerr } from '../state/store'
import { formatTime } from './format'
import { restoreSnapshotAndRefresh, toastError } from './revert'
import {
  LAYOUT_NAMES,
  SNAPSHOT_GRIDS,
  SNAPSHOT_LAYOUT_IDS,
  layoutLabel,
  miniCell,
  miniGap,
  miniSize,
  miniTiles,
  originLabel,
  snapshotFacts,
  tokenVars,
} from './snapshots'
import './snapshots.css'

/** The miniature board is drawn at most this large (pixels). */
const BOARD_MAX_WIDTH = 520
const BOARD_MAX_HEIGHT = 190
/** How long the toast after a restore offers to undo it. */
const UNDO_MS = 8000

/** Brings back the snapshot a restore kept before it replaced the state. */
async function undoRestore(id: string): Promise<void> {
  try {
    await restoreSnapshotAndRefresh(id)
    showToast(t('snapshots.undoRestore'))
  } catch (e) {
    toastError(e)
  }
}

const visible = (el: HTMLElement | null | undefined): boolean => !!el && el.getClientRects().length > 0

/**
 * The snapshot preview: a read-only miniature of the home screen as the
 * snapshot holds it, drawn with the snapshot's own colours. Those are set as
 * inline custom properties on the dialog, so they hold inside it and the page
 * keeps its theme. The restore button is where a restore is confirmed; the
 * state it replaces is kept as a snapshot of its own.
 */
export function SnapshotPreview({ id, onClose }: { id: string; onClose: () => void }) {
  const [detail, setDetail] = useState<SnapshotDetail | null>(null)
  const [error, setError] = useState<HerrError | null>(null)
  const [busy, setBusy] = useState(false)
  const [shown, setShown] = useState<LayoutId>(SNAPSHOT_LAYOUT_IDS[0])
  const ref = useRef<HTMLDivElement>(null)
  const prefersDark = usePrefersDark()

  useEffect(() => {
    let live = true
    api.snapshot(id).then(
      (d) => {
        if (live) setDetail(d)
      },
      (e: unknown) => {
        if (live) setError(toHerr(e))
      },
    )
    return () => {
      live = false
    }
  }, [id])

  // Esc closes the preview. The capture phase and stopPropagation keep every
  // other Esc handler (the drawer, the menu) out of it.
  useEffect(() => {
    const onKey = (e: KeyboardEvent): void => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      onClose()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [onClose])

  // Focus goes into the dialog on open and back to the opener on close.
  useEffect(() => {
    const el = ref.current
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    el?.querySelector<HTMLElement>('.snv-close')?.focus({ preventScroll: true })
    return () => {
      const now = document.activeElement
      const lost = !now || now === document.body || (el !== null && el.contains(now))
      if (lost && opener?.isConnected) opener.focus({ preventScroll: true })
    }
  }, [])

  // Tab stays inside the dialog.
  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>): void => {
    if (e.key !== 'Tab') return
    const root = ref.current
    if (!root) return
    const focusables = [...root.querySelectorAll<HTMLElement>('button')].filter((el) => !el.hasAttribute('disabled') && visible(el))
    if (focusables.length === 0) {
      e.preventDefault()
      return
    }
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    const active = document.activeElement
    if (e.shiftKey && (active === first || !root.contains(active))) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && (active === last || !root.contains(active))) {
      e.preventDefault()
      first.focus()
    }
  }

  const restore = async (): Promise<void> => {
    setBusy(true)
    try {
      const res = await restoreSnapshotAndRefresh(id)
      const when = detail ? formatTime(detail.updated_at, Date.now()) : t('snapshots.thisSnapshot')
      onClose()
      if (res.result.changes.length === 0) {
        showToast(t('snapshots.alreadyThis'))
        return
      }
      // The state the restore replaced was kept as a snapshot: one tap brings it back.
      const kept = res.result.pre_restore.id
      showToast(t('snapshots.restoredTo', { when }), {
        actionLabel: t('menu.undo'),
        timeout: UNDO_MS,
        onAction: () => void undoRestore(kept),
      })
    } catch (e) {
      setError(toHerr(e))
    } finally {
      setBusy(false)
    }
  }

  useLocale()
  const layouts = detail?.state.layouts ?? []
  const layout = layouts.find((l) => l.id === shown) ?? layouts[0]
  const current = detail?.current ?? false
  // The snapshot's tokens of the mode it is shown in, scoped to this dialog.
  const vars = detail ? (tokenVars(tokensFor(detail, resolveMode(detail.state.theme.mode, prefersDark))) as CSSProperties) : undefined
  const heading = detail ? formatTime(detail.updated_at, Date.now()) : t('snapshots.previewTitle')
  const sub = detail
    ? [originLabel(detail.origin), detail.summary, current ? t('snapshots.alreadyCurrent') : null].filter(Boolean).join(' · ')
    : ''

  return (
    <>
      <div
        className="snv-scrim"
        onClick={(e) => {
          if (e.target === e.currentTarget) onClose()
        }}
      />
      <div ref={ref} className="snv" role="dialog" aria-modal="true" aria-label={t('snapshots.previewDialogAria', { heading })} style={vars} onKeyDown={onKeyDown}>
        <header className="snv-head">
          <div className="snv-heading">
            <h2>{heading}</h2>
            {sub && <p>{sub}</p>}
          </div>
          <button type="button" className="dr-close snv-close" aria-label={t('common.close')} onClick={onClose}>
            ×
          </button>
        </header>
        <div className="snv-body">
          {error ? (
            <div className="pn-error" role="alert">
              <b>{error.message}</b>
              {error.fix_hint && <span>{error.fix_hint}</span>}
            </div>
          ) : !detail || !layout ? (
            <p className="pn-note">{t('snapshots.reading')}</p>
          ) : (
            <>
              <div className="snv-tabs" role="tablist" aria-label={t('snapshots.layoutsTablist')}>
                {SNAPSHOT_LAYOUT_IDS.map((lid) => (
                  <button key={lid} type="button" role="tab" aria-selected={lid === layout.id} onClick={() => setShown(lid)}>
                    {layoutLabel(layouts.find((x) => x.id === lid) ?? { id: lid, stored: true })}
                  </button>
                ))}
              </div>
              <div className="snv-stage" role="tabpanel" aria-label={LAYOUT_NAMES[layout.id]}>
                <MiniBoard layout={layout} />
              </div>
              <dl className="snv-facts">
                {snapshotFacts(detail.state).map(([label, value]) => (
                  <div key={label} className="snv-fact">
                    <dt>{label}</dt>
                    <dd>{value}</dd>
                  </div>
                ))}
              </dl>
              <p className="pn-note">
                {t('snapshots.restoreNote')}
              </p>
            </>
          )}
        </div>
        <footer className="snv-foot">
          <button type="button" className="btn" onClick={onClose}>
            {t('common.close')}
          </button>
          <button type="button" className="btn pri" disabled={busy || !detail || current || error !== null} onClick={() => void restore()}>
            {current ? t('snapshots.alreadyCurrent') : t('snapshots.restoreButton')}
          </button>
        </footer>
      </div>
    </>
  )
}

/** The layout as a board of small cells, packed the way the real board is. */
function MiniBoard({ layout }: { layout: SnapshotLayout }) {
  const grid = SNAPSHOT_GRIDS[layout.id]
  // The phone layouts are drawn with the phone sizes (an xl block counts as l there).
  const phone = layout.id === 'phone-vertical' || layout.id === 'phone-horizontal'
  const cell = miniCell(layout.items, grid, phone, BOARD_MAX_WIDTH, BOARD_MAX_HEIGHT)
  const gap = miniGap(cell)
  const size = miniSize(layout.items, grid, phone, cell, gap)
  // Corners shrink with the cells: --r is the radius for a 100 px cell.
  const style = { ...size, '--snv-k': cell / 100 } as CSSProperties
  return (
    <div className="snv-board" style={style}>
      {miniTiles(layout.items, grid, phone, cell, gap).map((t) => (
        <span
          key={t.key}
          className={t.kind === 'spacer' ? 'snv-tile is-spacer' : 'snv-tile'}
          style={{ left: t.left, top: t.top, width: t.width, height: t.height }}
        />
      ))}
    </div>
  )
}
