import type { BoardMetrics } from '../grid/metrics'
import { EditToolbar } from '../edit/EditToolbar'
import { displayName } from '../lib/favicon'
import type { Diagnostics } from '../lib/types'
import { closeBell, openBell } from '../notify/bell'
import { useHeadSync } from '../notify/useHeadSync'
import { enterEdit, openSettings, useStore } from '../state/store'
import { BellIcon, GearIcon, SparkleTilesIcon } from './icons'

// The flame is the brand colour: the same in light and dark (visual direction §12).
const FLAME = '#D9581A' // allow-color: brand flame inside the logo, not a UI colour

/** The Hearth mark. In the brand it is sized by .brand svg; other hosts pass a size. */
export function HearthLogo({ size = 22 }: { size?: number }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} aria-hidden="true">
      <path
        d="M3.5 10.2 12 3.5l8.5 6.7V19.5a1.5 1.5 0 0 1-1.5 1.5H5a1.5 1.5 0 0 1-1.5-1.5z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.8"
        strokeLinejoin="round"
      />
      <path
        d="M12 10c1.7 1.5 2.9 3 2.9 4.7a2.9 2.9 0 0 1-5.8 0c0-1 .5-1.8 1.1-2.5.1.8.6 1.4 1.2 1.6-.3-1.5.1-2.7.6-3.8z"
        fill={FLAME}
      />
    </svg>
  )
}

/** The health point's label and tone per diagnostics summary. */
export const HEALTH_TEXT: Record<Diagnostics['summary'], string> = {
  ok: '一切正常',
  warn: '有需要注意的项',
  bad: '有问题需要处理',
}
export const HEALTH_TONE: Record<Diagnostics['summary'], string> = { ok: '', warn: 'warn', bad: 'bad' }

/**
 * The bar above the board. Browsing: logo, the home screen's name, the health
 * point, a word when the live connection is down, then the bell, settings and
 * the edit icon ("编辑主屏"). Editing: the edit toolbar instead; the bell and
 * settings are hidden.
 *
 * A phone held sideways has no bar while browsing (the whole height goes to
 * the board, and the bell, settings and search sit in a column on the side of
 * the cut-out); `sideways` leaves only the edit toolbar, as a thin strip. The
 * side margins follow the board so both line up.
 */
export function Topbar({ metrics, sideways }: { metrics: Pick<BoardMetrics, 'padTop' | 'padLeft' | 'padRight'>; sideways: boolean }) {
  useHeadSync()
  const settings = useStore((s) => s.settings)
  const system = useStore((s) => s.system)
  const diagnostics = useStore((s) => s.diagnostics)
  const unread = useStore((s) => s.unread)
  const bell = useStore((s) => s.ui.bell)
  const editing = useStore((s) => s.edit !== null)
  const hasLayout = useStore((s) => s.layout !== null)
  const connection = useStore((s) => s.connection)

  if (sideways && !editing) return null

  const name = displayName(settings, system)
  const summary = diagnostics?.summary

  return (
    <header
      className={sideways ? 'home-head is-strip' : 'home-head'}
      style={{ paddingTop: metrics.padTop, paddingLeft: metrics.padLeft, paddingRight: metrics.padRight }}
    >
      <div className="top">
        {!sideways && (
          <div className="brand">
            <HearthLogo />
            <span className="host">{name}</span>
            {summary && (
              <button
                type="button"
                className="hp"
                data-health
                aria-label={`健康状态：${HEALTH_TEXT[summary]}`}
                title={HEALTH_TEXT[summary]}
                onClick={() => openSettings({ page: 'diagnostics' }, { selector: '.home-head [data-health]' })}
              >
                <span className={['dot', HEALTH_TONE[summary]].filter(Boolean).join(' ')} />
              </button>
            )}
            {connection === 'down' && (
              <span className="conn" role="status">
                <i className="dot warn" aria-hidden="true" />
                <span className="conn-t">连接中断，正在重试</span>
              </span>
            )}
          </div>
        )}
        {editing ? (
          <EditToolbar />
        ) : (
          <div className="tb">
            <button
              type="button"
              className="ib"
              data-bell-toggle
              aria-label="通知"
              aria-expanded={bell}
              onClick={() => (bell ? closeBell() : void openBell())}
            >
              <BellIcon />
              {unread > 0 && <span className="n">{unread > 99 ? '99+' : unread}</span>}
            </button>
            <button
              type="button"
              className="ib"
              data-settings
              aria-label="设置"
              title="设置"
              onClick={() => openSettings({ page: 'general' }, { selector: '.home-head [data-settings]' })}
            >
              <GearIcon />
            </button>
            <button
              type="button"
              className="ib"
              aria-label="编辑主屏"
              title="编辑主屏"
              disabled={!hasLayout}
              onClick={() => enterEdit()}
            >
              <SparkleTilesIcon />
            </button>
          </div>
        )}
      </div>
    </header>
  )
}
