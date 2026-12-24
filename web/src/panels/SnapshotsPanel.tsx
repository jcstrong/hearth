import { useCallback, useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { t, useLocale } from '../i18n'
import type { Snapshot } from '../lib/types'
import { refreshSnapshots, useStore } from '../state/store'
import { formatTime } from './format'
import { originLabel } from './snapshots'
import { SnapshotPreview } from './SnapshotPreview'
import './snapshots.css'

/**
 * The standalone layout snapshots panel (布局快照): one row per automatic or
 * pre-restore snapshot, showing when it was last the home screen, what it
 * holds and a「当前」mark. Both「预览」and「还原」open the read-only preview,
 * where restoring is confirmed.
 */
export function SnapshotsPanel() {
  useLocale()
  const snapshots = useStore((s) => s.snapshots)
  const [previewId, setPreviewId] = useState<string | null>(null)
  const closePreview = useCallback(() => setPreviewId(null), [])

  useEffect(() => {
    void refreshSnapshots()
  }, [])

  if (snapshots === null) return <p className="pn-note">{t('common.loading')}</p>

  return (
    <section className="sn" aria-label={t('panel.snapshots')}>
      {snapshots.length === 0 ? (
        <p className="pn-note">{t('snapshots.empty')}</p>
      ) : (
        <>
          <p className="sn-hint">{t('snapshots.hint')}</p>
          <ul className="sn-list">
            {snapshots.map((s) => (
              <SnapshotRow key={s.id} snapshot={s} onPreview={() => setPreviewId(s.id)} />
            ))}
          </ul>
        </>
      )}
      {previewId !== null &&
        createPortal(<SnapshotPreview id={previewId} onClose={closePreview} />, document.body)}
    </section>
  )
}

function SnapshotRow({ snapshot: s, onPreview }: { snapshot: Snapshot; onPreview: () => void }) {
  const origin = originLabel(s.origin)
  const current = s.current
  return (
    <li className={current ? 'sn-row is-current' : 'sn-row'}>
      <div className="sn-main">
        <div className="sn-meta">
          <span title={t('snapshots.lastTimeTitle')}>{formatTime(s.updated_at, Date.now())}</span>
          {current && <span className="sn-cur">{t('snapshots.currentTag')}</span>}
          {origin && <span className="sn-tag">{origin}</span>}
        </div>
        <div className="sn-summary">{s.summary}</div>
      </div>
      <div className="sn-actions">
        <button type="button" className="sn-link" aria-label={t('snapshots.previewAria', { summary: s.summary })} onClick={onPreview}>
          {t('snapshots.preview')}
        </button>
        <button
          type="button"
          className="btn"
          disabled={current}
          title={current ? t('snapshots.alreadyCurrent') : undefined}
          onClick={onPreview}
        >
          {t('snapshots.restore')}
        </button>
      </div>
    </li>
  )
}
