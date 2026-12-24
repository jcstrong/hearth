import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { tierFor } from '../grid/device'
import { useLocale } from '../i18n'
import { usePrefersDark } from '../icon/useIconMetrics'
import { api } from '../lib/api'
import { canvasFrameStyle, usesLogicalCanvas, type BoxSize } from '../lib/canvas'
import type { Device, Mode, WidgetDecl, WidgetReportInput, WidgetSize } from '../lib/types'
import { frameReloadKey, frameSrc, resolveMode } from '../lib/widget'
import { useStore } from '../state/store'
import { frameKey, getFrameState, recordFrameLoaded, subscribeFrames } from './frameState'
import { nextRefreshDelayMs, refreshDelayMs } from './refresh'
import {
  decideReport,
  initialGateState,
  parseWidgetReportMessage,
  resolveReportDevice,
  widgetReportKey,
  type ReportGateState,
} from './reportGate'
import { useVisible } from './useVisible'
import './widget-frame.css'

/** Last POST timestamp per appId+widgetName so repeated measurements are throttled to once per minute. */
const lastReportAt = new Map<string, number>()

export interface RegionFrameProps {
  appId: string
  /** The app's display name; it becomes the iframe's title. */
  appName: string
  /** The declaration serving this block: its page name and refresh interval. */
  decl: WidgetDecl
  size: WidgetSize
  device: Device
  mode: Mode
  themeVersion: number
  /** Mount the iframe on the first paint without waiting for IntersectionObserver (e.g. in the preview dialog). */
  eager?: boolean
  /** Allow popups and user-activated external app/link handoff inside the interactive preview dialog. */
  interactive?: boolean
}

/**
 * What every region frame needs from the page: the size tier (the phone sizes
 * or the desktop ones, by what kind of screen this is), the colour mode (the
 * theme's "system" resolved through prefers-color-scheme) and the theme
 * version that keys the kit stylesheet.
 */
export function useRegionParams(): { device: Device; mode: Mode; themeVersion: number } {
  const theme = useStore((s) => s.theme)
  const prefersDark = usePrefersDark()
  const cls = useStore((s) => s.device.cls)
  return {
    device: tierFor(cls),
    mode: resolveMode(theme?.params.mode ?? 'system', prefersDark),
    themeVersion: theme?.version ?? 0,
  }
}

/**
 * One declared region page: a sandboxed iframe behind a
 * transparent cover. The cover exists because WebKit (Safari) does not honour
 * pointer-events:none on an iframe for context-menu and wheel events, so the
 * events must be caught above it; region pages are display-only anyway. The
 * iframe mounts lazily once the block approaches the viewport (200px root
 * margin) and stays mounted across off-screen scrolls and browser tab switches
 * so neither triggers an unwanted reload. Timed refreshes reload every
 * `refresh` seconds while on-screen and visible (measured from the last load,
 * via the `r` counter in the address); board frames also reload on external
 * triggers (opening preview, 立即刷新). The skeleton covers it until each load
 * event. In mock mode the document comes from window.__hearthMockWidget as
 * srcdoc, so no request is made (batch plan E6).
 */
export function RegionFrame({ appId, appName, decl, size, device, mode, themeVersion, eager = false, interactive = false }: RegionFrameProps) {
  const box = useRef<HTMLDivElement>(null)
  const iframeRef = useRef<HTMLIFrameElement>(null)
  const { seen, active } = useVisible(box)
  const mounted = eager || seen
  const key = frameKey(appId, decl.name, size)
  const frame = useSyncExternalStore(subscribeFrames, () => getFrameState(key))
  const deviceClass = useStore((s) => s.device.cls)
  const delay = refreshDelayMs(decl)
  const [ticks, setTicks] = useState(0)
  const [loadedKey, setLoadedKey] = useState<string | null>(null)
  const [loadedAt, setLoadedAt] = useState<number | undefined>(undefined)
  const rafRef = useRef<number>(0)
  const [boxSize, setBoxSize] = useState<BoxSize>({ width: 0, height: 0 })

  const locale = useLocale()
  const tick = ticks + (interactive ? 0 : frame.reloads)
  const mock =
    typeof window !== 'undefined' && typeof window.__hearthMockWidget === 'function' ? window.__hearthMockWidget : undefined
  const src = frameSrc(appId, decl.name, size, device, mode, themeVersion, tick, interactive ? 'preview' : undefined, locale)
  const srcDoc = mock?.(appId, decl.name, size, device, mode)
  const scaled = usesLogicalCanvas(decl)

  // Measure the outer `.wf` box for non-builtin page widgets so the logical
  // canvas scales uniformly to cover the card.
  useEffect(() => {
    const el = box.current
    if (!scaled || !el || typeof ResizeObserver === 'undefined') return
    const update = (w: number, h: number): void => {
      setBoxSize((cur) => (cur.width === w && cur.height === h ? cur : { width: w, height: h }))
    }
    const ro = new ResizeObserver((entries) => {
      const rect = entries[0]?.contentRect
      if (rect) update(rect.width, rect.height)
    })
    ro.observe(el)
    return () => ro.disconnect()
  }, [scaled])

  // Every load starts on the skeleton: the first mount, a new document (theme
  // version, mode, device or size), a refresh tick, or an external reload. The
  // key is what the iframe really loads — never a string it does not show, so
  // a mock-mode tick that reloads nothing shows no skeleton.
  const reloadKey = frameReloadKey(srcDoc, src)
  const loaded = mounted && loadedKey === reloadKey

  // Timed refresh: only while the page is visible and a real reload can happen,
  // preserving remaining time across off-screen scrolls and tab switches.
  useEffect(() => {
    if (!active || delay === null || srcDoc !== undefined || !loaded) return
    const wait = nextRefreshDelayMs(delay, loadedAt, Date.now())
    if (wait === null) return
    const id = window.setTimeout(() => setTicks((t) => t + 1), wait)
    return () => window.clearTimeout(id)
  }, [active, delay, srcDoc, loaded, loadedAt])
  useEffect(() => {
    return () => {
      if (rafRef.current && typeof cancelAnimationFrame === 'function') {
        cancelAnimationFrame(rafRef.current)
        rafRef.current = 0
      }
    }
  }, [reloadKey, mounted])

  // Listen for `hearth:widget-report` messages from this iframe's kit.js and
  // report measurements with first-per-load immediacy + 60s per-widget throttle.
  const gateRef = useRef<ReportGateState>(initialGateState())
  const pendingRef = useRef<WidgetReportInput | null>(null)
  const timerRef = useRef<number | null>(null)
  const declaredSizes = decl.sizes
  const widgetName = decl.name
  useEffect(() => {
    gateRef.current = initialGateState()
    pendingRef.current = null
    if (!mounted) return

    const key = widgetReportKey(appId, widgetName, size)
    const clearTimer = (): void => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current)
        timerRef.current = null
      }
    }
    const send = (sample: WidgetReportInput, nextState: ReportGateState): void => {
      gateRef.current = nextState
      lastReportAt.set(key, Date.now())
      api.postWidgetReports(appId, widgetName, [sample]).catch(() => {})
    }
    const scheduleFlush = (delayMs: number): void => {
      if (timerRef.current !== null) return
      timerRef.current = window.setTimeout(() => {
        timerRef.current = null
        const queued = pendingRef.current
        pendingRef.current = null
        if (!queued) return
        const flush = decideReport(gateRef.current, queued, lastReportAt.get(key), Date.now())
        if (flush.action === 'send') {
          send(queued, flush.next)
        } else if (flush.action === 'defer') {
          pendingRef.current = queued
          scheduleFlush(flush.delayMs)
        }
      }, delayMs)
    }
    const onMessage = (event: MessageEvent): void => {
      const win = iframeRef.current?.contentWindow
      if (!win || event.source !== win) return
      const reportDevice = resolveReportDevice(deviceClass, document.documentElement.dataset.device)
      const viewport = `${window.innerWidth}x${window.innerHeight}`
      const parsed = parseWidgetReportMessage(event.data, size, declaredSizes, reportDevice, viewport)
      if (!parsed) return

      const now = Date.now()
      const decision = decideReport(gateRef.current, parsed, lastReportAt.get(key), now)
      if (decision.action === 'drop') {
        pendingRef.current = null
        clearTimer()
        return
      }
      if (decision.action === 'send') {
        pendingRef.current = null
        clearTimer()
        send(parsed, decision.next)
        return
      }
      pendingRef.current = parsed
      scheduleFlush(decision.delayMs)
    }

    window.addEventListener('message', onMessage)
    return () => {
      window.removeEventListener('message', onMessage)
      clearTimer()
      pendingRef.current = null
    }
  }, [appId, widgetName, size, declaredSizes, deviceClass, reloadKey, mounted])

  const canvasStyle = scaled ? canvasFrameStyle(size, boxSize) : null

  return (
    <div className="wf" ref={box}>
      {mounted && (
        <iframe
          ref={iframeRef}
          className={loaded ? 'wf-frame loaded' : 'wf-frame'}
          style={{ colorScheme: mode === 'light' ? 'light' : 'dark', ...canvasStyle }}
          sandbox={
            interactive
              ? 'allow-scripts allow-popups allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation'
              : 'allow-scripts'
          }
          referrerPolicy="no-referrer"
          loading={eager ? undefined : 'lazy'}
          title={appName}
          tabIndex={-1}
          src={srcDoc === undefined ? src : undefined}
          srcDoc={srcDoc}
          onLoad={() => {
            const targetKey = reloadKey
            const now = Date.now()
            if (!interactive) recordFrameLoaded(appId, decl.name, size, now)
            if (typeof requestAnimationFrame !== 'function') {
              setLoadedAt(now)
              setLoadedKey(targetKey)
              return
            }
            if (rafRef.current && typeof cancelAnimationFrame === 'function') {
              cancelAnimationFrame(rafRef.current)
            }
            rafRef.current = requestAnimationFrame(() => {
              rafRef.current = requestAnimationFrame(() => {
                rafRef.current = 0
                setLoadedAt(now)
                setLoadedKey(targetKey)
              })
            })
          }}
        />
      )}
      <div className="wf-cover" aria-hidden="true" />
      {!loaded && (
        <div key={reloadKey} className="wf-skel" aria-hidden="true">
          <i />
          <i />
          <i />
        </div>
      )}
    </div>
  )
}
