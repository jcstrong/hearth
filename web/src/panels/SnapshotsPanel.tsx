import { useCallback, useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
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
  const snapshots = useStore((s) => s.snapshots)
  const [previewId, setPreviewId] = useState<string | null>(null)
  const closePreview = useCallback(() => setPreviewId(null), [])

  useEffect(() => {
    void refreshSnapshots()
  }, [])

  if (snapshots === null) return <p className="pn-note">正在加载…</p>

  return (
    <section className="sn" aria-label="布局快照">
      {snapshots.length === 0 ? (
        <p className="pn-note">主屏停止变动 10 分钟后会自动留下第一份布局快照，最多保留 10 份。</p>
      ) : (
        <>
          <p className="sn-hint">主屏停止变动 10 分钟后自动留档，最多保留 10 份；点预览可查看各端布局与外观。</p>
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
          <span title="这份状态最近一次是主屏的时间">{formatTime(s.updated_at, Date.now())}</span>
          {current && <span className="sn-cur">当前</span>}
          {origin && <span className="sn-tag">{origin}</span>}
        </div>
        <div className="sn-summary">{s.summary}</div>
      </div>
      <div className="sn-actions">
        <button type="button" className="sn-link" aria-label={`预览快照：${s.summary}`} onClick={onPreview}>
          预览
        </button>
        <button
          type="button"
          className="btn"
          disabled={current}
          title={current ? '主屏现在就是这份快照' : undefined}
          onClick={onPreview}
        >
          还原
        </button>
      </div>
    </li>
  )
}
