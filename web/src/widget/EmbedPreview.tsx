import { useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { useViewportHeight, useViewportWidth } from '../home/geometry'
import { closePreview, measureTileRect } from '../home/keyboard'
import { anchorMotion } from '../home/nav'
import { previewSandbox } from '../lib/embed'
import { openApp } from '../lib/open'
import type { HomeApp, Size, WidgetSize } from '../lib/types'
import {
  appMark,
  pageSecure,
  popupShape,
  previewAspect,
  previewTarget,
  previewWidget,
  readPreviewDynamicAspect,
  readPreviewExpanded,
  writePreviewDynamicAspect,
  writePreviewExpanded,
  type PhoneRoom,
  type Place,
} from '../lib/widget'
import { showToast, useStore } from '../state/store'
import { regionAddress } from '../settings/preview'
import { PAGE_LOAD_TIMEOUT } from './EmbedCard'
import { EmbedNotice, type NoticeKind } from './EmbedNotice'
import { forgetEmbedVerdict, useEmbedVerdict } from './embedCheck'
import { Picker, type PickerHandle, type PickerSave } from './Picker'
import { pickableSizes, saveRegion } from './regionSave'
import { useRegionParams } from './RegionFrame'
import {
  computeMoreMenuPosition,
  parsePreviewActionsMessage,
  parsePreviewAspectMessage,
  PREVIEW_ASPECT_HOLD_HOSTED_MS,
  previewOpenHoldMs,
  type PreviewBarAction,
} from './previewBar'
import { shouldClosePreviewOnKey } from './previewKeys'
import '../styles/preview.css'

// The interactive preview of an app's page: the whole page, to click and
// scroll in, loaded when the preview opens and gone when it closes. Opened by
// the space bar, the menu's 预览 and the app page's 打开预览 / 查看组件
// (all through ui.preview), like the preview of a widget page and of an app
// card, which Preview shows instead where this does not apply.
//
// Keys do not come out of the page in the frame: with the pointer in it, Esc
// never reaches this document. So the bar always has 关闭, and a press on the
// scrim closes too. The focus stays in the preview while it is open, as far
// as it can be held: a Tab out of the page in the frame brings it back here.
//
// The page's own dialogs are shown here (lib/embed.ts previewSandbox): a
// confirm() before a write, an alert() after a failure. The frame of a card
// on the board goes without them.
//
// On a phone the preview fills the home screen's content: held sideways, the
// column of shortcut buttons stays on screen and can still be pressed, and the
// preview keeps clear of the side the cut-out is on. On a desktop or a tablet
// it stands in the middle: tall for a portrait page, wide for a landscape one.
// The bar's 为主屏卡片框选区域 is not on a phone: there a region is framed on
// the app's page in Settings, with the picker's own ways of choosing a colour.

const OPEN_ANIM_FALLBACK_MS = 280

export interface EmbedPreviewProps {
  app: HomeApp
  /** The size of the block the preview was opened from; the picker starts there. */
  size: Size
  /** The board slot key when opened from a tile on the board. */
  tileKey?: string
  /** True while playing the closing morph animation back into the tile. */
  closing?: boolean
}

export function EmbedPreview({ app, size, tileKey, closing = false }: EmbedPreviewProps) {
  const dlg = useRef<HTMLDivElement>(null)
  const phone = useStore((s) => s.device.cls === 'phone')
  const held = useStore((s) => s.device.orientation)
  const viewportWidth = useViewportWidth()
  const viewportHeight = useViewportHeight()
  const room = usePhoneRoom(phone)
  const [anchor] = useState<Place | null>(() => measureTileRect(tileKey))
  const hostname = window.location.hostname
  const secure = pageSecure()
  // Where a region is declared on goes by the page's real protocol: that is the picker's own rule.
  const pickerSecure = window.location.protocol === 'https:'
  const pageOrigin = window.location.origin

  const regionParams = useRegionParams()
  const target = previewTarget(app, hostname, secure, pageOrigin)
  // The region whose page the server's look says something about; without one nothing is known beforehand.
  const region = target === null ? null : previewWidget(app, target, hostname, secure, pageOrigin)
  const rawLookAt = region !== null && target?.kind === 'url' ? target.url : null
  const isHostedSelfW =
    target?.kind === 'url' &&
    (() => {
      try {
        const u = new URL(target.url)
        return u.origin === pageOrigin && u.pathname.startsWith('/w/')
      } catch {
        return false
      }
    })()
  const lookAt = isHostedSelfW ? null : rawLookAt
  const [picking, setPicking] = useState<WidgetSize | null>(null)
  const [expanded, setExpanded] = useState(() => readPreviewExpanded(app.id))
  useEffect(() => {
    setExpanded(readPreviewExpanded(app.id))
  }, [app.id])
  const pickerRef = useRef<PickerHandle | null>(null)
  const pickingRef = useRef<WidgetSize | null>(picking)
  pickingRef.current = picking
  const frameKeyCleanupRef = useRef<(() => void) | null>(null)
  useLocale()
  const frameRef = useRef<HTMLIFrameElement>(null)
  const moreBtnRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const [agentActions, setAgentActions] = useState<PreviewBarAction[]>([])
  const [contentAspect, setContentAspect] = useState<number | null>(null)
  const [menuOpen, setMenuOpen] = useState(false)
  const [menuPos, setMenuPos] = useState<{ right: number; bottom: number } | null>(null)
  const builtinsCollapsed = agentActions.length > 0
  // Which load of the page is under way, and which one arrived.
  const [attempt, setAttempt] = useState(0)
  const [arrivedKey, setArrivedKey] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)
  const timer = useRef(0)
  const rafRef = useRef<number>(0)
  // A new attempt has the page looked at again, after what was seen of it was dropped (重试).
  const verdict = useEmbedVerdict(app.id, region?.name ?? '', lookAt, true, attempt)

  const shape = popupShape(previewAspect(app.preview_orientation, held), { width: viewportWidth, height: viewportHeight }, room, expanded, contentAspect)
  const currentAnchor = (closing ? measureTileRect(tileKey) : null) ?? anchor
  const box: Place = shape.box
  const motion = anchorMotion(box, currentAnchor, 1)
  const canPick = pickableSizes(app, hostname, pickerSecure, pageOrigin)
  // The picker starts on the block's own size where that can be framed, else on M, as the samples do.
  const startOn: WidgetSize | undefined = canPick.includes(size as WidgetSize) ? (size as WidgetSize) : canPick.includes('m') ? 'm' : canPick[0]

  const refusal: NoticeKind | null =
    target === null
      ? 'no-address'
      : target.kind === 'mixed'
        ? 'mixed'
        : target.kind === 'invalid'
          ? 'invalid'
          : verdict === 'blocked'
            ? 'blocked'
            : null
  const rawPageUrl = refusal === null && target?.kind === 'url' ? target.url : ''
  const pageUrl = useMemo(() => {
    if (rawPageUrl === '' || !isHostedSelfW) return rawPageUrl
    const u = new URL(rawPageUrl)
    if (!u.searchParams.has('device')) u.searchParams.set('device', regionParams.device)
    if (!u.searchParams.has('mode')) u.searchParams.set('mode', regionParams.mode)
    if (!u.searchParams.has('v')) u.searchParams.set('v', String(regionParams.themeVersion))
    return u.href
  }, [rawPageUrl, isHostedSelfW, regionParams.device, regionParams.mode, regionParams.themeVersion])
  const shown: NoticeKind | null = failed ? 'unreachable' : refusal
  const openHoldMs = previewOpenHoldMs({
    full: shape.full,
    hasNotice: shown !== null,
    hasPage: pageUrl !== '',
    isHostedSelfW,
    knownDynamic: readPreviewDynamicAspect(app.id),
  })
  const [openPhase, setOpenPhase] = useState<'entering' | 'opening' | 'open'>(() => (openHoldMs > 0 ? 'entering' : 'opening'))

  useEffect(() => {
    if (openPhase !== 'entering' || closing) return
    if (shown !== null || shape.full || pageUrl === '') {
      setOpenPhase('opening')
      return
    }
    const ms = openHoldMs > 0 ? openHoldMs : PREVIEW_ASPECT_HOLD_HOSTED_MS
    const t = window.setTimeout(() => {
      setOpenPhase((cur) => (cur === 'entering' ? 'opening' : cur))
    }, ms)
    return () => window.clearTimeout(t)
  }, [openPhase, closing, shown, shape.full, pageUrl, openHoldMs])

  useEffect(() => {
    if (openPhase !== 'opening' || closing) return
    const t = window.setTimeout(() => {
      setOpenPhase((cur) => (cur === 'opening' ? 'open' : cur))
    }, OPEN_ANIM_FALLBACK_MS)
    return () => window.clearTimeout(t)
  }, [openPhase, closing])

  // The focus comes in with the preview; the page in it takes it when pressed.
  // It stays in the preview — the page, the bar, or the preview itself — for as
  // long as it is open: what leaves it (a Tab out of the page in the frame)
  // brings it back. The picker is a dialog of its own while it is open.
  useEffect(() => {
    if (closing) return
    const el = dlg.current
    el?.focus({ preventScroll: true })
    const keep = (e: FocusEvent): void => {
      if (!el || !(e.target instanceof Element) || el.contains(e.target) || e.target.closest('.pk-modal')) return
      el.focus({ preventScroll: true })
    }
    document.addEventListener('focusin', keep)
    return () => document.removeEventListener('focusin', keep)
  }, [closing])

  // A press outside the preview closes it, so that what it was pressed on
  // (a button of the shortcut column, on a phone) is left to act on its own.
  // While the picker is open every press is the picker's.
  useEffect(() => {
    if (closing || picking !== null) return
    const outside = (e: PointerEvent): void => {
      const el = dlg.current
      if (e.target instanceof Element && e.target.classList.contains('pvx-scrim')) return
      if (el && e.target instanceof Node && !el.contains(e.target)) closePreview()
    }
    document.addEventListener('pointerdown', outside, true)
    return () => document.removeEventListener('pointerdown', outside, true)
  }, [closing, picking])

  // Esc is the picker's alone, wherever the focus is — on the bar, in the
  // page — before the board's keys can close the preview under it: a colour
  // being picked ends first, and only then the picker.
  useEffect(() => {
    if (picking === null) return
    const onKey = (e: KeyboardEvent): void => {
      if (e.key !== 'Escape' || e.defaultPrevented) return
      e.preventDefault()
      e.stopImmediatePropagation()
      if (pickerRef.current) pickerRef.current.escape()
      else setPicking(null)
    }
    window.addEventListener('keydown', onKey, true)
    return () => window.removeEventListener('keydown', onKey, true)
  }, [picking])

  // Clicking the Hearth brand icon inside a builtin full page closes the preview instead of nesting Hearth.
  // Also receives optional global action buttons from hosted preview pages (window.hearth.previewBar).
  useEffect(() => {
    const onMessage = (e: MessageEvent): void => {
      if (e.data && typeof e.data === 'object' && (e.data as { type?: unknown }).type === 'hearth:close-preview') {
        if (picking !== null) return
        const win = frameRef.current?.contentWindow
        if (win && e.source !== win) return
        closePreview()
        return
      }
      if (shown !== null) return
      const win = frameRef.current?.contentWindow
      if (!win || e.source !== win) return
      const parsedAspect = parsePreviewAspectMessage(e.data)
      if (parsedAspect !== null) {
        setContentAspect(parsedAspect.aspect)
        if (parsedAspect.aspect !== null) writePreviewDynamicAspect(app.id, true)
        setOpenPhase((cur) => (cur === 'entering' ? 'opening' : cur))
        return
      }
      const parsed = parsePreviewActionsMessage(e.data)
      if (parsed !== null) setAgentActions(parsed)
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [app.id, shown, picking])

  useEffect(() => {
    setAgentActions([])
    setContentAspect(null)
    setMenuOpen(false)
    frameKeyCleanupRef.current?.()
    frameKeyCleanupRef.current = null
  }, [app.id, pageUrl, attempt, shown])

  useEffect(() => () => {
    frameKeyCleanupRef.current?.()
    frameKeyCleanupRef.current = null
  }, [])

  // Every load of the page is given its time: the first, and one after 重试.
  useEffect(() => {
    if (pageUrl === '' || failed) return
    timer.current = window.setTimeout(() => setFailed(true), PAGE_LOAD_TIMEOUT)
    return () => window.clearTimeout(timer.current)
  }, [pageUrl, attempt, failed])

  const retry = (): void => {
    if (region !== null) forgetEmbedVerdict(app.id, region.name)
    setFailed(false)
    setAttempt((n) => n + 1)
  }
  const open = (): void => {
    openApp(app, (m) => void showToast(m))
    closePreview()
  }
  const toggleExpanded = (): void => {
    const next = !expanded
    setExpanded(next)
    writePreviewExpanded(app.id, next)
  }
  const onSaved = async ({ size: framed, crop, url: framedUrl }: PickerSave): Promise<void> => {
    if (await saveRegion(app, framed, crop, hostname, pickerSecure, pageOrigin, framedUrl)) closePreview()
  }
  const triggerAgentAction = (id: string): void => {
    frameRef.current?.contentWindow?.postMessage({ type: 'hearth:preview-action', id }, '*')
  }

  useEffect(() => {
    if (!builtinsCollapsed || closing || picking !== null) setMenuOpen(false)
  }, [builtinsCollapsed, closing, picking, viewportWidth, viewportHeight])

  useEffect(() => {
    if (!menuOpen) return
    const onKey = (e: KeyboardEvent): void => {
      if (e.key !== 'Escape') return
      e.preventDefault()
      e.stopImmediatePropagation()
      setMenuOpen(false)
      moreBtnRef.current?.focus()
    }
    const onOutside = (e: PointerEvent): void => {
      const t = e.target
      if (!(t instanceof Node)) return
      if (menuRef.current?.contains(t) || moreBtnRef.current?.contains(t)) return
      setMenuOpen(false)
    }
    const onBlur = (): void => setMenuOpen(false)
    window.addEventListener('keydown', onKey, true)
    document.addEventListener('pointerdown', onOutside, true)
    window.addEventListener('blur', onBlur)
    return () => {
      window.removeEventListener('keydown', onKey, true)
      document.removeEventListener('pointerdown', onOutside, true)
      window.removeEventListener('blur', onBlur)
    }
  }, [menuOpen])

  const toggleMoreMenu = (): void => {
    if (menuOpen) {
      setMenuOpen(false)
      return
    }
    const rect = moreBtnRef.current?.getBoundingClientRect()
    if (!rect) return
    setMenuPos(computeMoreMenuPosition(rect, { width: window.innerWidth, height: window.innerHeight }))
    setMenuOpen(true)
  }

  // In mock mode the page is the one the mock writes into the frame in place of a real one.
  const mock = typeof window.__hearthMockEmbed === 'function' ? window.__hearthMockEmbed : undefined
  const doc = useMemo(
    () => (pageUrl === '' || mock === undefined ? undefined : mock(app.id, region?.name ?? 'preview', Math.round(shape.box.width))),
    [mock, pageUrl, app.id, region?.name, shape.box.width],
  )
  const loadKey = `${attempt}:${doc ?? pageUrl}`
  const isArrived = arrivedKey === loadKey
  useEffect(() => {
    return () => {
      if (rafRef.current && typeof cancelAnimationFrame === 'function') {
        cancelAnimationFrame(rafRef.current)
        rafRef.current = 0
      }
    }
  }, [loadKey])

  // The Tab key stays in the preview: the page, then the buttons, then back.
  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>): void => {
    if (e.key !== 'Tab') return
    const root = dlg.current
    if (!root) return
    const stops = [...root.querySelectorAll<HTMLElement>('iframe, button:not(:disabled)')].filter((el) => el.tabIndex >= 0 && el.getClientRects().length > 0)
    const first = stops[0]
    const last = stops[stops.length - 1]
    if (!first || !last) return
    const active = document.activeElement
    if (e.shiftKey && (active === first || active === root)) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && (active === last || active === root)) {
      e.preventDefault()
      first.focus()
    }
  }

  let page: ReactNode
  if (shown !== null) {
    page = (
      <div className="pvx-notice" data-embed={shown}>
        <EmbedNotice
          kind={shown}
          actions={
            shown === 'unreachable' ? (
              <button type="button" className="btn pri" onClick={retry}>
                {t('common.retry')}
              </button>
            ) : undefined
          }
        />
      </div>
    )
  } else {
    page = (
      <>
        <iframe
          ref={frameRef}
          key={attempt}
          className={isArrived ? 'pvx-frame loaded' : 'pvx-frame'}
          style={{ colorScheme: regionParams.mode === 'light' ? 'light' : 'dark' }}
          title={t('embed.preview.iframeTitle')}
          sandbox={previewSandbox(doc === undefined ? pageUrl : null, window.location.origin)}
          src={doc === undefined ? pageUrl : undefined}
          srcDoc={doc}
          onLoad={() => {
            window.clearTimeout(timer.current)
            frameKeyCleanupRef.current?.()
            frameKeyCleanupRef.current = null
            try {
              const win = frameRef.current?.contentWindow
              if (win) {
                const onFrameKey = (ev: KeyboardEvent): void => {
                  if (pickingRef.current !== null) return
                  if (!shouldClosePreviewOnKey(ev, win.document.activeElement)) return
                  ev.preventDefault()
                  closePreview()
                }
                win.addEventListener('keydown', onFrameKey)
                frameKeyCleanupRef.current = () => {
                  try {
                    win.removeEventListener('keydown', onFrameKey)
                  } catch {
                    // ignore cross-origin or detached frame cleanup errors
                  }
                }
              }
            } catch {
              // cross-origin or opaque sandbox iframe: kit.js handles /w/ pages via postMessage
            }
            const targetKey = loadKey
            if (typeof requestAnimationFrame !== 'function') {
              setArrivedKey(targetKey)
              return
            }
            if (rafRef.current && typeof cancelAnimationFrame === 'function') {
              cancelAnimationFrame(rafRef.current)
            }
            rafRef.current = requestAnimationFrame(() => {
              rafRef.current = requestAnimationFrame(() => {
                rafRef.current = 0
                setArrivedKey(targetKey)
              })
            })
          }}
        />
        {/* Until the look at the page is back; until the page arrives. */}
        {lookAt !== null && verdict === undefined && (
          <div className="pvx-wait" aria-hidden="true">
            <i />
            <i />
            <i />
          </div>
        )}
        {!isArrived && (
          <div key={loadKey} className="pvx-skel" aria-hidden="true">
            <i />
            <i />
            <i />
          </div>
        )}
      </>
    )
  }

  const phaseClass =
    openPhase === 'entering'
      ? 'is-entering'
      : closing
        ? 'is-closing'
        : openPhase === 'opening'
          ? 'is-opening'
          : ''
  const cls = ['pvx', shape.full ? 'is-full' : '', shape.narrow ? 'is-narrow' : '', expanded && !shape.full ? 'is-expanded' : '', phaseClass]
    .filter(Boolean)
    .join(' ')
  return (
    <>
      <div
        className={closing ? 'pvx-scrim is-closing' : 'pvx-scrim'}
        style={placeStyle(shape.scrim)}
        onClick={(e) => {
          if (!closing && e.target === e.currentTarget) closePreview()
        }}
      >
        <div
          ref={dlg}
          className={cls}
          role="dialog"
          aria-modal="true"
          aria-label={t('preview.aria', { name: app.name })}
          tabIndex={-1}
          style={
            {
              ...placeStyle(box),
              '--pvx-dx': `${motion.dx}px`,
              '--pvx-dy': `${motion.dy}px`,
              '--pvx-sx': motion.sx,
              '--pvx-sy': motion.sy,
            } as CSSProperties
          }
          onKeyDown={onKeyDown}
          onAnimationEnd={(e) => {
            if (e.target === e.currentTarget && e.animationName === 'pvx-in') {
              setOpenPhase((cur) => (cur === 'opening' ? 'open' : cur))
            }
          }}
        >
          <div className="pvx-page" data-embed={shown ?? 'page'}>
            {page}
          </div>
          <div className="pvx-bar" style={{ height: shape.bar }}>
            <span className="pvx-ttl">
              <span className="pvx-mini" aria-hidden="true">
                {appMark(app)}
              </span>
              <span className="pvx-name">{app.name}</span>
              <span className="pvx-tag">{t('embed.preview.tag')}</span>
            </span>
            <div className={['pvx-controls', builtinsCollapsed ? 'has-agent is-collapsed' : ''].filter(Boolean).join(' ')}>
              {builtinsCollapsed && (
                <>
                  <div className="pvx-agent-actions" role="group" aria-label={t('embed.preview.agentActions')}>
                    {agentActions.map((act) => (
                      <button
                        key={act.id}
                        type="button"
                        className={act.active ? 'btn pvx-agent-btn is-active' : 'btn pvx-agent-btn'}
                        aria-pressed={act.active ? true : undefined}
                        disabled={act.disabled}
                        title={act.title}
                        onClick={() => triggerAgentAction(act.id)}
                      >
                        <span className="pvx-agent-lbl">{act.label}</span>
                      </button>
                    ))}
                  </div>
                  <span className="pvx-sep" aria-hidden="true" />
                </>
              )}
              {builtinsCollapsed ? (
                <button
                  ref={moreBtnRef}
                  type="button"
                  className={menuOpen ? 'btn pvx-more is-open' : 'btn pvx-more'}
                  aria-label={t('embed.preview.moreActions')}
                  aria-haspopup="menu"
                  aria-expanded={menuOpen}
                  onClick={toggleMoreMenu}
                >
                  <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
                    <circle cx="3.2" cy="8" r="1.35" />
                    <circle cx="8" cy="8" r="1.35" />
                    <circle cx="12.8" cy="8" r="1.35" />
                  </svg>
                </button>
              ) : (
                <div className="pvx-sys-actions">
                  {/* Not on a phone: framing a region is left to the app's page in Settings there, and the bar keeps to the preview. */}
                  {!phone && (
                    <button
                      type="button"
                      className="btn"
                      disabled={startOn === undefined}
                      title={startOn === undefined ? t('embed.preview.noCropAddress') : undefined}
                      onClick={() => setPicking(startOn ?? null)}
                    >
                      {t('embed.preview.cropForCard')}
                    </button>
                  )}
                  {!shape.full && (
                    <button type="button" className="btn" aria-pressed={expanded} onClick={toggleExpanded}>
                      {expanded ? t('embed.preview.restoreSize') : t('embed.preview.expandSize')}
                    </button>
                  )}
                  <button type="button" className="btn pri" onClick={open}>
                    {t('embed.notice.openApp')}{!phone && <kbd>Enter</kbd>}
                  </button>
                  <button type="button" className="btn" onClick={closePreview}>
                    {t('common.close')}{!phone && <kbd>Esc</kbd>}
                  </button>
                </div>
              )}
            </div>
          </div>
          {builtinsCollapsed && menuOpen && menuPos !== null && (
            <div
              ref={menuRef}
              className="pvx-more-menu"
              role="menu"
              aria-label={t('embed.preview.moreActions')}
              style={{ right: menuPos.right, bottom: menuPos.bottom }}
            >
              {!phone && (
                <button
                  type="button"
                  role="menuitem"
                  className="pvx-more-item"
                  disabled={startOn === undefined}
                  title={startOn === undefined ? t('embed.preview.noCropAddress') : undefined}
                  onClick={() => {
                    setMenuOpen(false)
                    setPicking(startOn ?? null)
                  }}
                >
                  <span>{t('embed.preview.cropForCard')}</span>
                </button>
              )}
              {!shape.full && (
                <button
                  type="button"
                  role="menuitem"
                  className="pvx-more-item"
                  onClick={() => {
                    setMenuOpen(false)
                    toggleExpanded()
                  }}
                >
                  <span>{expanded ? t('embed.preview.restoreSize') : t('embed.preview.expandSize')}</span>
                </button>
              )}
              <button
                type="button"
                role="menuitem"
                className="pvx-more-item pri"
                onClick={() => {
                  setMenuOpen(false)
                  open()
                }}
              >
                <span>{t('embed.notice.openApp')}</span>
                {!phone && <kbd className="pvx-more-key">Enter</kbd>}
              </button>
              <hr className="pvx-more-sep" />
              <button
                type="button"
                role="menuitem"
                className="pvx-more-item"
                onClick={() => {
                  setMenuOpen(false)
                  closePreview()
                }}
              >
                <span>{t('common.close')}</span>
                {!phone && <kbd className="pvx-more-key">Esc</kbd>}
              </button>
            </div>
          )}
        </div>
      </div>
      {picking !== null && (
        <Picker
          ref={pickerRef}
          app={app}
          size={picking}
          sizes={canPick}
          url={regionAddress(app, hostname, pickerSecure, pageOrigin) ?? ''}
          phone={phone}
          onSaved={onSaved}
          onClose={() => setPicking(null)}
        />
      )}
    </>
  )
}

const placeStyle = (p: Place): CSSProperties => ({ left: p.left, top: p.top, width: p.width, height: p.height })

/**
 * The room a phone leaves for the preview, read off the home screen element
 * and its paddings: the cut-out, the home indicator and — held sideways — the
 * column of shortcut buttons are all kept out of its content that way. The
 * preview fills that content, and the scrim covers no more than its width, so
 * the column stays free. Held upright the page scrolls and the top bar with
 * it: the preview starts under the bar while the bar is on screen, and at the
 * top edge once it has scrolled away. Null anywhere but on a phone.
 */
function usePhoneRoom(phone: boolean): PhoneRoom | null {
  const [room, setRoom] = useState(() => measureRoom(phone))
  useLayoutEffect(() => {
    const update = (): void => setRoom((cur) => {
      const next = measureRoom(phone)
      return cur !== null && next !== null && samePlace(cur.box, next.box) && samePlace(cur.scrim, next.scrim) ? cur : next
    })
    update()
    window.addEventListener('resize', update)
    return () => window.removeEventListener('resize', update)
  }, [phone])
  return room
}

function measureRoom(phone: boolean): PhoneRoom | null {
  if (!phone) return null
  const home = document.querySelector<HTMLElement>('main.home')
  if (!home) return null
  const px = (v: string): number => (v.endsWith('px') ? parseFloat(v) : 0)
  const cs = getComputedStyle(home)
  const padLeft = px(cs.paddingLeft)
  const padRight = px(cs.paddingRight)
  const padTop = px(cs.paddingTop)
  const padBottom = px(cs.paddingBottom)
  const vh = window.innerHeight
  const width = Math.max(0, document.documentElement.clientWidth - padLeft - padRight)
  let top = padTop
  const head = home.querySelector<HTMLElement>('.home-head')
  if (head) {
    const bar = head.querySelector<HTMLElement>('.top')
    const under = head.getBoundingClientRect().bottom + (bar ? px(getComputedStyle(bar).marginBottom) : 0)
    top = Math.max(padTop, Math.min(vh - padBottom, under))
  }
  return {
    scrim: { left: padLeft, top: 0, width, height: vh },
    box: { left: padLeft, top, width, height: Math.max(0, vh - padBottom - top) },
  }
}

const samePlace = (a: Place, b: Place): boolean => a.left === b.left && a.top === b.top && a.width === b.width && a.height === b.height

