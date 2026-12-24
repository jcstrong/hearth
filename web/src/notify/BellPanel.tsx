import { useEffect, useRef, type KeyboardEvent } from 'react'
import { t, useLocale } from '../i18n'
import { HearthLogo } from '../home/Topbar'
import { AppIcon } from '../icon/AppIcon'
import { openAppWithUrl } from '../lib/open'
import type { HomeApp, NotificationItem } from '../lib/types'
import { openSettings, showToast, useStore } from '../state/store'
import { bellWarning, closeBell, isNew, metaParts, seenAtOpen } from './bell'
import './notify.css'

/**
 * The bell panel (batch plan §3.2), anchored under the top bar on desktop and
 * a bottom sheet on phones. The inner Panel mounts fresh on every open, so
 * the 「new」 markers (rows above the seen_id of the moment it opened) hold
 * for as long as it stays open, even after the list is refetched.
 */
export function BellPanel() {
  const open = useStore((s) => s.ui.bell)
  const editing = useStore((s) => s.edit !== null)
  // Entering edit mode hides the bell button; an open panel must not linger.
  useEffect(() => {
    if (editing) closeBell()
  }, [editing])
  if (!open) return null
  return <Panel />
}

function Panel() {
  const recent = useStore((s) => s.recent)
  const apps = useStore((s) => s.apps)
  const highlightId = useStore((s) => s.ui.bellHighlightId)
  const ref = useRef<HTMLDivElement>(null)
  const openedAt = seenAtOpen()

  // Clicking outside closes the panel; Esc is taken in the capture phase so
  // the board keys never see it (the priority order is settings > bell > menu).
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopPropagation()
      closeBell()
    }
    const onDown = (e: PointerEvent) => {
      if (e.target instanceof Node && ref.current?.contains(e.target)) return
      // The bell button toggles the panel itself; let its own click do that.
      if (e.target instanceof Element && e.target.closest('[data-bell-toggle]')) return
      closeBell()
    }
    document.addEventListener('keydown', onKey, true)
    document.addEventListener('pointerdown', onDown, true)
    return () => {
      document.removeEventListener('keydown', onKey, true)
      document.removeEventListener('pointerdown', onDown, true)
    }
  }, [])

  const warning = bellWarning(recent)
  const items = recent?.items ?? []
  const now = Date.now()

  const openRow = (item: NotificationItem) => {
    const app = item.app_id ? apps.find((a) => a.id === item.app_id) : undefined
    if (app) openAppWithUrl(app, item.url, (m) => void showToast(m))
    else if (item.url) window.open(item.url, '_blank', 'noopener,noreferrer')
    closeBell()
  }

  useLocale()
  return (
    <div ref={ref} className="bell" role="dialog" aria-label={t('notify.title')}>
      <div className="bell-head">
        <b>{t('notify.title')}</b>
        <button type="button" onClick={() => openSettings({ page: 'notify' }, { selector: '[data-bell-toggle]' })}>
          {t('notify.settings')}
        </button>
      </div>
      {warning && (
        <div className="bell-warn">
          <span className="dot" aria-hidden="true" />
          <span>{warning}</span>
          <button type="button" className="btn" onClick={() => openSettings({ page: 'notify' }, { selector: '[data-bell-toggle]' })}>
            {t('notify.goSettings')}
          </button>
        </div>
      )}
      {items.length === 0 ? (
        <div className="bell-empty">{t('notify.empty')}</div>
      ) : (
        <ul className="bell-list">
          {items.map((item) => (
            <Row key={item.id} item={item} apps={apps} openedAt={openedAt} now={now} highlighted={highlightId === item.id} onOpen={openRow} />
          ))}
        </ul>
      )}
    </div>
  )
}

function Row({
  item,
  apps,
  openedAt,
  now,
  highlighted,
  onOpen,
}: {
  item: NotificationItem
  apps: HomeApp[]
  openedAt: number
  now: number
  highlighted: boolean
  onOpen: (item: NotificationItem) => void
}) {
  const rowRef = useRef<HTMLLIElement>(null)
  useEffect(() => {
    if (highlighted) rowRef.current?.scrollIntoView({ block: 'nearest' })
  }, [highlighted])
  const app = item.app_id ? apps.find((a) => a.id === item.app_id) : undefined
  const { text, failed } = metaParts(item, now)
  // The 「投递失败」 marker is the only one rendered in colour; it sits first
  // among the markers, right after the time.
  const marker = t('notify.delivery.failed')
  const at = failed ? text.indexOf(` · ${marker}`) : -1
  const meta =
    failed && at >= 0 ? (
      <>
        {text.slice(0, at)}
        {' · '}
        <span className="bad">{marker}</span>
        {text.slice(at + marker.length + 3)}
      </>
    ) : null
  return (
    <li
      ref={rowRef}
      className={highlighted ? 'bell-row hl' : 'bell-row'}
      role="button"
      tabIndex={0}
      aria-label={item.title}
      onClick={() => onOpen(item)}
      onKeyDown={(e: KeyboardEvent) => {
        if (e.key !== 'Enter' && e.key !== ' ') return
        e.preventDefault()
        onOpen(item)
      }}
    >
      <span className="ic s28">{app ? <AppIcon icon={app.icon} /> : <HearthLogo size={18} />}</span>
      <div>
        <div className="bell-t">
          {isNew(item.id, openedAt) && <i className="new" aria-hidden="true" />}
          <span>{item.title}</span>
        </div>
        <div className="bell-b">{item.body}</div>
        <div className="bell-m">{meta ?? text}</div>
      </div>
    </li>
  )
}
