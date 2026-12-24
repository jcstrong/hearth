import { useEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { t, useLocale } from '../i18n'
import { AppIcon } from '../icon/AppIcon'
import { displayName } from '../lib/favicon'
import { openApp } from '../lib/open'
import type { HomeApp } from '../lib/types'
import { closeBell, openBell } from '../notify/bell'
import { closeSearch, enterEdit, openSearch, openSettings, showToast, useStore } from '../state/store'
import { HEALTH_TEXT, HEALTH_TONE, HearthLogo } from './Topbar'
import { BellIcon, GearIcon, SearchIcon, SparkleTilesIcon } from './icons'
import { searchHomeApps } from './search'
import './rail.css'

/**
 * The shortcut strip along the cut-out side of a phone held sideways.
 * That layout has no top bar (the whole height goes to the board), so shortcuts
 * sit inside the cut-out's safe-area band split into two groups above and below
 * the notch / Dynamic Island:
 *   - top group: Favicon, search, bell (with unread badge)
 *   - bottom group: edit home, settings, diagnostics health dot (and reconnect dot)
 * It is not shown while editing; the edit buttons are in a strip above the board then.
 */
export function EdgeRail() {
  useLocale()
  const rail = useStore((s) => s.device.rail)
  const editing = useStore((s) => s.edit !== null)
  const unread = useStore((s) => s.unread)
  const bell = useStore((s) => s.ui.bell)
  const connection = useStore((s) => s.connection)
  const settings = useStore((s) => s.settings)
  const system = useStore((s) => s.system)
  const diagnostics = useStore((s) => s.diagnostics)
  const hasLayout = useStore((s) => s.layout !== null)
  if (!rail || editing) return null

  const badge = unread > 99 ? '99+' : String(unread)
  const favicon = settings?.favicon ?? ''
  const faviconHref = settings?.favicon_href ?? ''
  const customFavicon = favicon !== '' && faviconHref !== ''
  const name = displayName(settings, system)
  const summary = diagnostics?.summary

  return (
    <nav className="rail" data-side={rail} aria-label={t('home.shortcuts')}>
      <div className="rail-group" data-rail-group="top">
        <span className="rail-brand" title={name} aria-label={name}>
          {customFavicon ? <img src={faviconHref} alt="" /> : <HearthLogo size={20} />}
        </span>
        <button type="button" className="ib" data-search-toggle aria-label={t('home.searchPlaceholder')} title={t('home.search')} onClick={openSearch}>
          <SearchIcon />
        </button>
        <button
          type="button"
          className="ib"
          data-bell-toggle
          aria-label={unread > 0 ? t('home.notifyUnread', { count: unread }) : t('home.notify')}
          title={t('home.notify')}
          aria-expanded={bell}
          onClick={() => (bell ? closeBell() : void openBell())}
        >
          <BellIcon />
          {unread > 0 && <span className="n">{badge}</span>}
        </button>
      </div>
      <div className="rail-group" data-rail-group="bottom">
        <button
          type="button"
          className="ib"
          data-edit
          aria-label={t('home.edit')}
          title={t('home.edit')}
          disabled={!hasLayout}
          onClick={() => enterEdit()}
        >
          <SparkleTilesIcon />
        </button>
        <button
          type="button"
          className="ib"
          data-settings
          aria-label={t('home.settings')}
          title={t('home.settings')}
          onClick={() => openSettings({ page: 'general' }, { selector: '.rail [data-settings]' })}
        >
          <GearIcon />
        </button>
        <div className="rail-status">
          {summary && (
            <button
              type="button"
              className="hp"
              data-health
              aria-label={t('health.label', { status: HEALTH_TEXT[summary] })}
              title={HEALTH_TEXT[summary]}
              onClick={() => openSettings({ page: 'diagnostics' }, { selector: '.rail [data-health]' })}
            >
              <span className={['dot', HEALTH_TONE[summary]].filter(Boolean).join(' ')} />
            </button>
          )}
          {connection === 'down' && (
            <span className="rail-conn" role="status" aria-label={t('conn.retrying')} title={t('conn.retrying')}>
              <i className="dot warn" aria-hidden="true" />
            </span>
          )}
        </div>
      </div>
    </nav>
  )
}

/**
 * Search over the apps on the board: a field that filters them by name as
 * one types; Enter or a click opens the app the way a click on its block
 * would. Esc or a click on the empty space around closes it.
 */
export function Search() {
  const open = useStore((s) => s.ui.search)
  return open ? <SearchBox /> : null
}

function SearchBox() {
  const apps = useStore((s) => s.apps)
  const items = useStore((s) => s.layout?.items)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0)
  const input = useRef<HTMLInputElement>(null)

  const results = useMemo(() => searchHomeApps(apps, items ?? [], query), [apps, items, query])
  // A new query starts from the first hit; a hit that disappeared is not stayed on.
  const index = Math.min(active, Math.max(0, results.length - 1))

  useEffect(() => {
    input.current?.focus({ preventScroll: true })
    return () => {
      // The button that opened it is still there; a click on empty space leaves the focus nowhere.
      requestAnimationFrame(() => {
        if (document.activeElement === document.body) document.querySelector<HTMLElement>('[data-search-toggle]')?.focus({ preventScroll: true })
      })
    }
  }, [])

  const openHit = (app: HomeApp) => {
    closeSearch()
    openApp(app, (m) => void showToast(m))
  }
  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return
    switch (e.key) {
      case 'Escape':
        e.preventDefault()
        closeSearch()
        break
      case 'ArrowDown':
        if (results.length > 0) {
          e.preventDefault()
          setActive((index + 1) % results.length)
        }
        break
      case 'ArrowUp':
        if (results.length > 0) {
          e.preventDefault()
          setActive((index - 1 + results.length) % results.length)
        }
        break
      case 'Enter':
        if (results[index]) {
          e.preventDefault()
          openHit(results[index])
        }
        break
    }
  }

  return createPortal(
    <div
      className="srch-scrim"
      onPointerDown={(e) => {
        if (e.target === e.currentTarget) closeSearch()
      }}
    >
      <div className="srch" role="dialog" aria-label={t('home.searchPlaceholder')}>
        <div className="srch-field">
          <span className="srch-ic" aria-hidden="true">
            <SearchIcon />
          </span>
          <input
            ref={input}
            className="in"
            type="search"
            placeholder={t('home.searchPlaceholder')}
            aria-label={t('home.searchPlaceholder')}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            value={query}
            role="combobox"
            aria-expanded={results.length > 0}
            aria-controls="srch-list"
            aria-autocomplete="list"
            onChange={(e) => {
              setQuery(e.target.value)
              setActive(0)
            }}
            onKeyDown={onKeyDown}
          />
        </div>
        <ul id="srch-list" className="srch-list" role="listbox" aria-label={t('home.searchResults')}>
          {results.map((app, i) => (
            <li
              key={app.id}
              className={i === index ? 'srch-hit is-active' : 'srch-hit'}
              role="option"
              aria-selected={i === index}
              onPointerEnter={() => setActive(i)}
              onClick={() => openHit(app)}
            >
              <span className="ic s28">
                <AppIcon icon={app.icon} />
              </span>
              <span className="srch-name">{app.name}</span>
            </li>
          ))}
          {results.length === 0 && <li className="srch-empty">{query.trim() ? t('home.searchNoMatch') : t('home.searchEmpty')}</li>}
        </ul>
      </div>
    </div>,
    document.body,
  )
}
