import { useEffect } from 'react'
import { COMPACT_MAX_WIDTH, classifyDevice, notchSide, orientationOf, type DeviceSignals, type NotchSide } from '../grid/device'
import { setDevice } from '../state/store'

// The one place that finds out what kind of screen the page is on. The
// result goes to <html> (data-device, data-rail, data-narrow) for the
// stylesheets and to the store for the components.

export interface SafeArea {
  top: number
  right: number
  bottom: number
  left: number
}

let probe: HTMLElement | null = null

/**
 * The safe areas (the cut-out, the home indicator) as the stylesheet sees
 * them. env() cannot be read from script, so a hidden element is padded with
 * them and its padding is read back.
 */
export function readSafeArea(doc: Document): SafeArea {
  if (!probe || probe.ownerDocument !== doc) {
    probe = doc.createElement('div')
    probe.setAttribute('aria-hidden', 'true')
    probe.style.cssText =
      'position:fixed;left:0;top:0;width:0;height:0;visibility:hidden;pointer-events:none;' +
      'padding:env(safe-area-inset-top,0px) env(safe-area-inset-right,0px) env(safe-area-inset-bottom,0px) env(safe-area-inset-left,0px)'
  }
  doc.body.appendChild(probe)
  const cs = doc.defaultView?.getComputedStyle(probe)
  const px = (v: string | undefined) => {
    const n = v ? parseFloat(v) : 0
    return Number.isFinite(n) && n > 0 ? n : 0
  }
  const area: SafeArea = {
    top: px(cs?.paddingTop),
    right: px(cs?.paddingRight),
    bottom: px(cs?.paddingBottom),
    left: px(cs?.paddingLeft),
  }
  probe.remove()
  return area
}

/** Reads the browser: the viewport, the input devices, and the platform. */
export function readSignals(win: Window & typeof globalThis): DeviceSignals {
  const mq = (q: string) => win.matchMedia(q).matches
  const nav = win.navigator
  return {
    width: win.document.documentElement.clientWidth,
    height: win.innerHeight,
    pointer: mq('(any-pointer: fine)') || mq('(any-hover: hover)'),
    touchPoints: nav.maxTouchPoints ?? 0,
    // platform is the reliable one while it exists; the user agent is the fallback.
    macPlatform: /Mac/i.test(nav.platform || '') || /Macintosh/.test(nav.userAgent),
  }
}

/**
 * Classifies the screen and publishes the result. The shortcut column of a
 * phone held sideways stands on the side of the cut-out, which is the wider
 * safe-area inset of the two.
 */
export function syncDevice(win: Window & typeof globalThis = window): void {
  const s = readSignals(win)
  const cls = classifyDevice(s)
  const orientation = orientationOf(s.width, s.height)
  let rail: NotchSide | null = null
  if (cls === 'phone' && orientation === 'landscape') {
    const area = readSafeArea(win.document)
    rail = notchSide(area.left, area.right)
  }
  const ds = win.document.documentElement.dataset
  ds.device = cls
  ds.orientation = orientation
  if (rail) ds.rail = rail
  else delete ds.rail
  // Narrow windows get the one-column layouts whatever kind of screen they are on.
  if (s.width < COMPACT_MAX_WIDTH) ds.narrow = ''
  else delete ds.narrow
  setDevice({ cls, orientation, rail })
}

/** Classifies the screen now and again whenever something it depends on changes. */
export function useDeviceSync(): void {
  useEffect(() => {
    const sync = () => syncDevice()
    sync()
    const queries = ['(any-pointer: fine)', '(any-hover: hover)', '(orientation: portrait)']
    const mqs = queries.map((q) => window.matchMedia(q))
    for (const mq of mqs) mq.addEventListener('change', sync)
    window.addEventListener('resize', sync)
    // The safe areas settle a moment after a rotation, later than the resize.
    let later = 0
    const turned = () => {
      sync()
      window.clearTimeout(later)
      later = window.setTimeout(sync, 300)
    }
    window.addEventListener('orientationchange', turned)
    return () => {
      for (const mq of mqs) mq.removeEventListener('change', sync)
      window.removeEventListener('resize', sync)
      window.removeEventListener('orientationchange', turned)
      window.clearTimeout(later)
    }
  }, [])
}
