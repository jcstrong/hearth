import { Component, useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { t, useLocale } from '../i18n'
import { placementRect } from '../grid/metrics'
import { dims } from '../grid/sizes'
import type { HomeApp, Size } from '../lib/types'
import { pageSecure, previewMixed, previewOf, type Place } from '../lib/widget'
import { closePreview, measureTileRect } from '../home/keyboard'
import { showToast, useStore } from '../state/store'
import { EmbedPreview } from '../widget/EmbedPreview'
import { RegionFrame, useRegionParams } from '../widget/RegionFrame'
import { AppCard } from './AppCard'
import { useBoardGeometry, useViewportHeight, useViewportWidth } from './geometry'
import { anchorMotion, previewScale } from './nav'
import './overlay.css'

// Used when the board is not mounted (nothing to measure): a typical desktop cell.
const FALLBACK_CELL = 100
const FALLBACK_GAP = 12
/** The fallback card is an m block: 4 x 2 cells. */
const CARD_CELLS = { x: 0, y: 0, w: 4, h: 2 }
/** Duration of the closing morph animation (ms), matching preview.css / overlay.css. */
const CLOSE_MS = 190

interface PreviewSnapshot {
  app: HomeApp
  size: Size | undefined
  tileKey: string | undefined
}

/**
 * The preview, opened by the space bar, a long press on a touch screen, the
 * menu's 预览 and the app page (keyboard.ts / Tile / the menu, through
 * `ui.preview`). Esc, Space, Enter and the arrow keys are handled there. What
 * it shows is decided per app (lib/widget.ts previewOf):
 *  - an app with a preview address of its own: its whole page, interactive
 *    (EmbedPreview) — unless that address is an HTTP page inside this HTTPS
 *    one, which the browser blocks: then what the app shows without an
 *    address, and a toast says why (the address itself is left as it is: it
 *    does load on a page opened over HTTP);
 *  - an app with pages of its own: the block of the largest declared one,
 *    magnified — and interactive here, where on the board it only shows; a
 *    framed page region is not one of them;
 *  - an app without a widget: the M3 app card, magnified, saying where the
 *    app came from.
 * The focus stays inside while it is open and goes back to the block when it
 * closes.
 */
export function Preview() {
  const preview = useStore((s) => s.ui.preview)
  const items = useStore((s) => s.edit?.draft.items ?? s.layout?.items)
  const apps = useStore((s) => s.apps)
  const skipCloseAnim = useStore((s) => s.ui.settings !== null || s.ui.search || s.edit !== null)

  const key = preview?.key
  const item = key ? items?.find((i) => i.key === key) : undefined
  const id = item?.app_id
  const app = id ? apps.find((a) => a.id === id) : undefined
  const gone = preview !== null && !app
  useEffect(() => {
    if (gone) closePreview()
  }, [gone])

  const lastRef = useRef<PreviewSnapshot | null>(null)
  const [closing, setClosing] = useState<PreviewSnapshot | null>(null)
  const closeTimer = useRef(0)

  const active: PreviewSnapshot | null = app ? { app, size: item?.size, tileKey: key } : null
  if (active) lastRef.current = active

  const reduced = typeof window !== 'undefined' && window.matchMedia('(prefers-reduced-motion: reduce)').matches
  const canAnimateClose = !skipCloseAnim && !reduced

  useEffect(() => {
    if (app) {
      window.clearTimeout(closeTimer.current)
      closeTimer.current = 0
      setClosing(null)
      return
    }
    const snap = lastRef.current
    if (!snap) return
    lastRef.current = null
    if (!canAnimateClose) {
      setClosing(null)
      return
    }
    setClosing(snap)
    window.clearTimeout(closeTimer.current)
    closeTimer.current = window.setTimeout(() => {
      closeTimer.current = 0
      setClosing(null)
    }, CLOSE_MS)
  }, [app, canAnimateClose])

  useEffect(() => () => window.clearTimeout(closeTimer.current), [])

  const shown = active ?? (canAnimateClose ? closing ?? lastRef.current : null)
  if (!shown) return null
  const isClosing = !active
  // Keyed by the block/app: with the arrows from block to block, the next preview measures and animates afresh.
  return (
    <PreviewBoundary>
      <PreviewBody key={shown.tileKey ?? shown.app.id} app={shown.app} size={shown.size} tileKey={shown.tileKey} closing={isClosing} />
    </PreviewBoundary>
  )
}

/**
 * Keeps a preview that cannot be drawn from taking the home screen down
 * with it: the data that broke a card can break its preview the same way,
 * and the preview is opened over the board (the space bar on a block). It
 * closes and says so; the board stays. Drawn anew for each preview, as the
 * body inside is keyed by the block.
 */
class PreviewBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false }

  static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true }
  }

  componentDidCatch(error: Error): void {
    console.error('hearth: the preview could not be drawn', error)
    closePreview()
    showToast(t('preview.failed'), { copyable: true, copyText: error.message })
  }

  componentDidUpdate(prev: { children: ReactNode }): void {
    if (this.state.failed && prev.children !== this.props.children) this.setState({ failed: false })
  }

  render(): ReactNode {
    return this.state.failed ? null : this.props.children
  }
}

/** Said when the preview is the default one because the app's own preview address is blocked on this page. */
const MIXED_PREVIEW_TEXT = () => t('preview.mixedHttp')

function PreviewBody({
  app,
  size,
  tileKey,
  closing,
}: {
  app: HomeApp
  size: Size | undefined
  tileKey: string | undefined
  closing: boolean
}) {
  const phone = useStore((s) => s.device.cls === 'phone')
  // The app's own preview address is an HTTP page inside this HTTPS one: the
  // browser blocks it (「HTTP 页面被拦截」), and a notice is all the preview could
  // show. It shows what the app shows without an address instead, and says so.
  // The address is left as it is: on a page opened over HTTP it does load; the
  // app's settings page deletes it when the field is saved again
  // (settings/preview.ts previewUrlSave).
  const mixed = previewMixed(app, window.location.hostname, pageSecure(), window.location.origin)
  const of = previewOf(mixed ? { ...app, preview_url: '' } : app, phone)
  useEffect(() => {
    if (mixed) showToast(MIXED_PREVIEW_TEXT())
  }, [mixed])
  if (of.kind === 'embed') return <EmbedPreview app={app} size={size ?? 'icon'} tileKey={tileKey} closing={closing} />
  return <Magnified app={app} hit={of.kind === 'widget' ? of : null} tileKey={tileKey} closing={closing} />
}

/**
 * The block of the largest declared page, or the app card, at natural size and
 * magnified with a transform: min(2, 0.8 viewport / card) on both axes.
 */
function Magnified({
  app,
  hit,
  tileKey,
  closing = false,
}: {
  app: HomeApp
  hit: Extract<ReturnType<typeof previewOf>, { kind: 'widget' }> | null
  tileKey?: string
  closing?: boolean
}) {
  const ref = useRef<HTMLDivElement>(null)
  useLocale()
  const geo = useBoardGeometry()
  const vw = useViewportWidth()
  const vh = useViewportHeight()
  const region = useRegionParams()
  const [anchor] = useState<Place | null>(() => measureTileRect(tileKey))
  // On a touch screen there is no Esc or Enter: the card closes on a tap outside it.
  const touch = useStore((s) => s.device.cls !== 'desktop')

  // With a declared region page the card takes the hit size's cells; without
  // one it stays the M3 app card in the m size (batch plan §3.10).
  const phone = region.device === 'phone'
  const [w, h] = hit ? dims(hit.size, phone) : [CARD_CELLS.w, CARD_CELLS.h]
  const card = placementRect(
    { key: 'preview', x: 0, y: 0, w, h },
    { cell: geo.cell || FALLBACK_CELL, gap: geo.cell ? geo.gap : FALLBACK_GAP },
  )
  const scale = previewScale(card, { width: vw, height: vh })
  const currentAnchor = (closing ? measureTileRect(tileKey) : null) ?? anchor
  const targetRect: Place = {
    left: (vw - card.width * scale) / 2,
    top: (vh - card.height * scale) / 2,
    width: card.width * scale,
    height: card.height * scale,
  }
  const motion = anchorMotion(targetRect, currentAnchor, scale)

  useEffect(() => {
    if (closing) return
    const el = ref.current
    el?.focus({ preventScroll: true })
    const keep = (e: FocusEvent) => {
      if (el && e.target instanceof Node && !el.contains(e.target)) el.focus({ preventScroll: true })
    }
    document.addEventListener('focusin', keep)
    return () => document.removeEventListener('focusin', keep)
  }, [closing])

  // The page of a widget is display-only on the board: the frame takes no
  // pointer and cannot be tabbed into (RegionFrame sets tabIndex -1). Here it
  // can: the cover is hidden by the styles, and the frame is made a stop for
  // Tab — each time the frame is mounted, as it is again whenever it comes
  // back into view.
  useEffect(() => {
    const el = ref.current
    if (!el || hit === null) return
    const reach = (): void => el.querySelectorAll('iframe').forEach((f) => f.setAttribute('tabindex', '0'))
    reach()
    if (typeof MutationObserver === 'undefined') return
    const observer = new MutationObserver(reach)
    observer.observe(el, { childList: true, subtree: true })
    return () => observer.disconnect()
  }, [hit])

  useEffect(() => {
    if (closing || hit === null) return
    const onMessage = (e: MessageEvent): void => {
      if (!e.data || typeof e.data !== 'object' || (e.data as { type?: unknown }).type !== 'hearth:close-preview') return
      const win = ref.current?.querySelector('iframe')?.contentWindow
      if (!win || e.source !== win) return
      closePreview()
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [closing, hit])

  // The `.t.wgt` block carries the card chrome itself, so the `.pv` box steps
  // back to being just the scaled, focusable frame.
  const style = {
    width: card.width,
    height: card.height,
    '--pv-k': scale,
    '--pv-dx': `${motion.dx}px`,
    '--pv-dy': `${motion.dy}px`,
    '--pv-sx': motion.sx,
    '--pv-sy': motion.sy,
    ...(hit ? { background: 'transparent', border: 'none', boxShadow: 'none' } : null),
  } as CSSProperties

  return (
    <div
      className={closing ? 'pv-scrim is-closing' : 'pv-scrim'}
      onClick={(e) => {
        if (!closing && e.target === e.currentTarget) closePreview()
      }}
    >
      <div
        ref={ref}
        className={closing ? 'pv is-closing' : 'pv'}
        role="dialog"
        aria-modal="true"
        aria-label={t('preview.aria', { name: app.name })}
        tabIndex={-1}
        style={style}
      >
        {hit ? (
          // The block as it looks on the board; `.t`'s hover lift and pointer
          // cursor are tile behaviours the preview does not have.
          <div className="t wgt" style={{ cursor: 'default', transform: 'none' }}>
            <RegionFrame
              appId={app.id}
              appName={app.name}
              decl={hit.decl}
              size={hit.size}
              device={region.device}
              mode={region.mode}
              themeVersion={region.themeVersion}
              eager
              interactive
            />
          </div>
        ) : (
          <AppCard app={app} />
        )}
      </div>
      <div className="pv-hint">{touch ? t('preview.hintTouch') : t('preview.hintDesktop')}</div>
    </div>
  )
}
