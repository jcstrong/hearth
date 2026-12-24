import { useEffect, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { focusTile, tileElement } from '../home/keyboard'
import { AppIcon } from '../icon/AppIcon'
import { closeSettings, getState, openSettings, useStore, type SettingsReturn, type SettingsRoute } from '../state/store'
import { AppPage } from './AppPage'
import { DiagnosticsPage } from './DiagnosticsPage'
import { GeneralPage } from './GeneralPage'
import { BackIcon, BellIcon, CloseIcon, GearIcon, GlobeIcon, PulseIcon } from './icons'
import { initialView, routeEquals, sideEntries, titleFor, type SideIcon } from './nav'
import { NetworkPage } from './NetworkPage'
import { NotifyPage } from './NotifyPage'
import { returnSteps } from './shell'
import { SpacerPage } from './SpacerPage'
import './settings.css'

/**
 * The settings window: a centred dialog on desktop, a list / detail pair of
 * views on the phone. `ui.settings` decides whether it shows; the frame keeps
 * no data of its own beyond the store's app list.
 */
export function SettingsDialog() {
  const route = useStore((s) => s.ui.settings)
  if (!route) return null
  return <Window route={route} />
}

const visible = (el: HTMLElement | null | undefined): boolean => !!el && el.getClientRects().length > 0

/** True when the focus is on the page itself, i.e. on nothing the user was doing. */
const focusOnPage = (): boolean => {
  const now = document.activeElement
  return !now || now === document.body
}

/** The icons of the Hearth group; the apps show their own icon instead. */
const SIDE_ICONS: Record<SideIcon, ReactNode> = {
  general: <GearIcon />,
  notify: <BellIcon />,
  network: <GlobeIcon />,
  diagnostics: <PulseIcon />,
}

/**
 * Gives the focus back once the window has closed: what the caller named
 * first, the element that opened the window last. A target that is no longer
 * on the page is skipped for the next one. A block on the board is focused one
 * frame later — the window's own closing is still unwinding now — and only if
 * nothing else has taken the focus by then.
 */
function giveBack(target: SettingsReturn | null, opener: HTMLElement | null): void {
  for (const step of returnSteps(target)) {
    if (step.place === 'tile') {
      if (!tileElement(step.key)) continue
      requestAnimationFrame(() => {
        if (focusOnPage()) focusTile(step.key)
      })
      return
    }
    if (step.place === 'element') {
      const el = document.querySelector<HTMLElement>(step.selector)
      if (!el?.isConnected) continue
      el.focus({ preventScroll: true })
      return
    }
    if (opener?.isConnected) opener.focus({ preventScroll: true })
  }
}

function Window({ route }: { route: SettingsRoute }) {
  const apps = useStore((s) => s.apps)
  // The phone's current view; the desktop layout shows both columns regardless.
  const [view, setView] = useState<'list' | 'detail'>(() => initialView(route))
  const ref = useRef<HTMLDivElement>(null)
  const groups = sideEntries(apps)

  // Esc closes the window; the capture phase plus stopPropagation keeps every
  // other Esc handler (menu, bell, drawers) out of it.
  useEffect(() => {
    const onKey = (e: KeyboardEvent): void => {
      if (e.key !== 'Escape') return
      if (getState().ui.preview !== null) return
      e.preventDefault()
      e.stopPropagation()
      closeSettings()
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [])

  // Focus goes into the window on open — the current nav entry, on the phone's
  // list view the first one — and back to where it came from on close, like the
  // M3 drawer (PanelHost). On the phone's detail view both nav entries are hidden
  // (display:none), so the back button takes it.
  useEffect(() => {
    const el = ref.current
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    // Where the focus goes when the window closes, as the caller named it when
    // it opened the window. It is read now and kept: the store forgets it when
    // the window closes, and when another page is opened inside the window.
    const returnTo = getState().ui.settingsReturn
    const target = [
      el?.querySelector<HTMLElement>('.st-nav[aria-current="page"]'),
      el?.querySelector<HTMLElement>('.st-nav'),
      el?.querySelector<HTMLElement>('.st-back'),
      el?.querySelector<HTMLElement>('.st-head .st-hbtn:not(.st-back)'),
    ].find(visible)
    target?.focus({ preventScroll: true })
    return () => {
      const now = document.activeElement
      // The focus falls to the page when the element that had it goes with the window.
      if (!focusOnPage() && !(el !== null && el.contains(now))) return
      giveBack(returnTo, opener)
    }
  }, [])

  // Tab stays inside the window.
  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>): void => {
    if (e.key !== 'Tab') return
    const root = ref.current
    if (!root) return
    const focusables = [...root.querySelectorAll<HTMLElement>('button,input,select,textarea')].filter(
      (el) => !el.hasAttribute('disabled') && el.tabIndex !== -1 && visible(el),
    )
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

  // Picking a nav entry switches the page; on the phone it also leaves the
  // list, so focus follows into the detail view (the back button).
  const go = (next: SettingsRoute): void => {
    openSettings(next)
    setView('detail')
    requestAnimationFrame(() => {
      const back = ref.current?.querySelector<HTMLElement>('.st-back')
      if (visible(back)) back?.focus({ preventScroll: true })
    })
  }
  const backToList = (): void => {
    setView('list')
    requestAnimationFrame(() => {
      const side = ref.current?.querySelector<HTMLElement>('.st-side')
      const target = side?.querySelector<HTMLElement>('.st-nav[aria-current="page"]') ?? side?.querySelector<HTMLElement>('.st-nav')
      target?.focus({ preventScroll: true })
    })
  }

  const body = (): ReactNode => {
    switch (route.page) {
      case 'general':
        return <GeneralPage />
      case 'notify':
        return <NotifyPage />
      case 'network':
        return <NetworkPage />
      case 'diagnostics':
        return <DiagnosticsPage />
      case 'app':
        // The frame itself answers for a deleted app; AppPage only renders live ones.
        return apps.some((a) => a.id === route.appId) ? (
          <AppPage key={route.appId} appId={route.appId} />
        ) : (
          <p className="st-note">{t('settings.appDeleted')}</p>
        )
      case 'spacer':
        return <SpacerPage key={route.key} spacerKey={route.key} />
      case 'manual':
        return <SpacerPage key="manual" />
    }
  }

  useLocale()
  return (
    <>
      <div className="st-scrim" onClick={() => closeSettings()} />
      <div ref={ref} className="st" data-view={view} role="dialog" aria-modal="true" aria-label={t('home.settings')} onKeyDown={onKeyDown}>
        <nav className="st-side">
          {/* Always rendered: the stylesheet shows this button only where the title row is the top of the screen. */}
          <div className="st-side-head">
            <h2>{t('home.settings')}</h2>
            <button type="button" className="st-hbtn" aria-label={t('common.close')} onClick={() => closeSettings()}>
              <CloseIcon />
            </button>
          </div>
          {groups.map((g) => (
            <div key={g.label}>
              <div className="st-grp">{g.label}</div>
              {g.entries.map((en) => (
                <button
                  key={en.route.page === 'app' ? en.route.appId : en.route.page}
                  type="button"
                  className="st-nav"
                  aria-current={routeEquals(en.route, route) ? 'page' : undefined}
                  onClick={() => go(en.route)}
                >
                  {en.icon && <span className="st-ni">{SIDE_ICONS[en.icon]}</span>}
                  {en.app && (
                    <span className="ic s20">
                      <AppIcon icon={en.app.icon} />
                    </span>
                  )}
                  <span>{en.label}</span>
                </button>
              ))}
            </div>
          ))}
        </nav>
        <div className="st-main">
          <header className="st-head">
            {/* Always rendered: the stylesheet shows it only where the side bar is hidden. */}
            <button type="button" className="st-hbtn st-back" aria-label={t('settings.back')} onClick={backToList}>
              <BackIcon />
            </button>
            <h2>{titleFor(route, apps)}</h2>
            <button type="button" className="st-hbtn" aria-label={t('common.close')} onClick={() => closeSettings()}>
              <CloseIcon />
            </button>
          </header>
          <div className="st-body">{body()}</div>
        </div>
      </div>
    </>
  )
}
