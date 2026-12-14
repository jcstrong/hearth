import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type CSSProperties, type ReactNode } from 'react'
import { useContentBox } from '../home/geometry'
import { usePrefersDark } from '../icon/useIconMetrics'
import { TIME_STRIP, cropContain, cropFit, detectCropEngine, frameStyle, resolveCropForEngine } from '../lib/crop'
import { computeBands, resolveCropScheme } from '../lib/cropColor'
import { embedSandbox } from '../lib/embed'
import type { CropColorMode, WidgetCrop, WidgetSize } from '../lib/types'
import { FrameStrip } from './FrameStrip'
import { refreshDelayMs } from './refresh'
import { useVisible } from './useVisible'
import './crop-frame.css'

// A page of someone else's shown inside a card: the region that was framed
// on it, and the strip under it that says which app it is and when the page
// last loaded. The home screen's embed cards and the picker's live view are
// both this.

// ---- what the frames did on this device ----
// Kept in memory only and counted per device: when a frame last finished
// loading, and when its page was last asked for again. Not stored anywhere —
// each device says so for itself.

interface FrameState {
  /** When the frame last finished loading; undefined until the first time. */
  loadedAt?: number
  /** How many times the page was asked for again from outside (「立即刷新」). */
  reloads: number
}

const NO_FRAME: FrameState = { reloads: 0 }
const frames = new Map<string, FrameState>()
const frameListeners = new Set<() => void>()

function subscribeFrames(listener: () => void): () => void {
  frameListeners.add(listener)
  return () => {
    frameListeners.delete(listener)
  }
}

function changeFrame(key: string, change: (s: FrameState) => FrameState): void {
  frames.set(key, change(frames.get(key) ?? NO_FRAME))
  for (const l of frameListeners) l()
}

/** One frame for one app, widget and size; every frame like it on the page shares what it did. */
export const frameKey = (appId: string, name: string, size: WidgetSize): string => `${appId}/${name}/${size}`

/** What the frame did so far; the same object until it changes. */
export function useFrame(key: string): FrameState {
  return useSyncExternalStore(subscribeFrames, () => frames.get(key) ?? NO_FRAME)
}

/** Asks every frame of a widget to load its page again now. A frame that is not on screen loads fresh when it comes back. */
export function reloadWidget(appId: string, name: string): void {
  const prefix = `${appId}/${name}/`
  for (const key of frames.keys()) {
    if (key.startsWith(prefix)) changeFrame(key, (s) => ({ ...s, reloads: s.reloads + 1 }))
  }
}

// ---- the frame ----

export interface CropFrameProps {
  appId: string
  /** The widget's name. */
  name: string
  size: WidgetSize
  /** The address the page is loaded from, as lib/embed.ts resolved it. */
  src: string
  /** Where the region is on the page. Without one the page is shown whole, in a window the size of the card. */
  crop?: WidgetCrop | null
  /** Seconds between reloads while the frame is seen; 0 or absent: never on its own. */
  refresh?: number
  /** The app's name: the frame's title, and in the strip. */
  appName: string
  /** The app's mark in the strip. */
  mark: ReactNode
  /** Whether the pointer reaches the page, as in an interactive preview. On the board it does not: the card opens the app. */
  interactive?: boolean
  /** The origin of this page, for the sandbox rule; the window's own. */
  pageOrigin?: string
  /** Called every time the page finished loading: the first time, and after each reload. */
  onLoaded?: () => void
}

/**
 * The page of `src` in a card. With a crop the page is laid out at the
 * reference viewport the region was framed on, then moved and scaled so the
 * region fills the card above the strip. The frame is not mounted while the
 * card is off-screen, and loads again every `refresh` seconds while it is
 * on-screen and the page is visible. Keeping it mounted across browser tab
 * switches avoids flashing the skeleton. In mock mode the page is the one the
 * mock writes into the frame in place of a real one.
 */
export function CropFrame({
  appId,
  name,
  size,
  src,
  crop,
  refresh = 0,
  appName,
  mark,
  interactive = false,
  pageOrigin,
  onLoaded,
}: CropFrameProps) {
  const box = useRef<HTMLDivElement>(null)
  const { width, height } = useContentBox(box)
  const { inView, active } = useVisible(box)
  const key = frameKey(appId, name, size)
  const frame = useFrame(key)
  const mock = typeof window === 'undefined' ? undefined : window.__hearthMockEmbed
  const delay = refreshDelayMs({ refresh })
  const [ticks, setTicks] = useState(0)
  // Which load the skeleton was cleared on; -1 is none.
  const [loadedTick, setLoadedTick] = useState(-1)

  // Reloads on its own: every `refresh` seconds, and only while seen with the page in front.
  useEffect(() => {
    if (!active || delay === null) return
    const id = window.setInterval(() => setTicks((t) => t + 1), delay)
    return () => window.clearInterval(id)
  }, [active, delay])

  const prefersDark = usePrefersDark()
  const colorMode: CropColorMode = prefersDark ? 'dark' : 'light'
  const tick = ticks + frame.reloads
  const area = useMemo(() => ({ width: Math.max(0, width), height: Math.max(0, height - TIME_STRIP) }), [width, height])
  const engine = detectCropEngine()
  const effective = useMemo(() => resolveCropForEngine(crop, engine), [crop, engine])
  const shown = effective !== null && effective.w > 0 && effective.h > 0 ? effective : null
  const refWidth = shown ? shown.ref_width : Math.round(area.width)
  const sandbox = embedSandbox(mock === undefined ? src : null, pageOrigin ?? window.location.origin)
  const contain = useMemo(() => (shown?.fit === 'contain' ? cropContain(area, shown) : null), [area, shown])
  const activeScheme = useMemo(() => resolveCropScheme(shown, colorMode), [shown, colorMode])
  const bands = useMemo(
    () => (contain ? computeBands(area, contain, activeScheme.edges, activeScheme.corners, shown?.fill ?? 'edge') : []),
    [area, contain, activeScheme.edges, activeScheme.corners, shown?.fill],
  )
  const style = shown
    ? contain
      ? frameStyle(shown, { k: contain.k, tx: contain.tx, ty: contain.ty })
      : frameStyle(shown, cropFit(area, shown))
    : { width: area.width, height: area.height }

  const framePage = inView ? (
    <FramePage
      key={tick}
      appId={appId}
      name={name}
      refWidth={refWidth}
      src={src}
      sandbox={sandbox}
      title={`${appName} · ${name}`}
      style={style}
      interactive={interactive}
      onLoad={() => {
        setLoadedTick(tick)
        changeFrame(key, (s) => ({ ...s, loadedAt: Date.now() }))
        onLoaded?.()
      }}
    />
  ) : null

  return (
    <div className="cf" ref={box}>
      {inView && bands.length > 0 && (
        <div className="cf-bands" aria-hidden="true">
          {bands.map((b) => (
            <i key={b.key} style={{ left: b.left, top: b.top, width: b.width, height: b.height, background: b.background }} />
          ))}
        </div>
      )}
      {inView &&
        (contain !== null ? (
          <div className="cf-clip" style={{ left: contain.left, top: contain.top, width: contain.width, height: contain.height }}>
            {framePage}
          </div>
        ) : (
          framePage
        ))}
      {!interactive && <div className="cf-cover" aria-hidden="true" />}
      {inView && loadedTick !== tick && (
        <div className="cf-skel" aria-hidden="true">
          <i />
          <i />
          <i />
        </div>
      )}
      {/* The strip says the page is loading until each load, then how long ago it loaded. */}
      <FrameStrip mark={mark} appName={appName} loadedAt={frame.loadedAt} situation={loadedTick !== tick ? 'loading' : 'ok'} active={active} />
    </div>
  )
}

/**
 * The frame's page. It is a component of its own so that it is remounted —
 * and so loads again — for every tick of its key, and so that the mock's
 * document is written once per load: it is computed from what the page is,
 * never from how often the card around it came to render again.
 */
function FramePage({
  appId,
  name,
  refWidth,
  src,
  sandbox,
  title,
  style,
  interactive,
  onLoad,
}: {
  appId: string
  name: string
  refWidth: number
  src: string
  sandbox?: string
  title: string
  style: CSSProperties
  interactive: boolean
  onLoad: () => void
}) {
  const mock = typeof window === 'undefined' ? undefined : window.__hearthMockEmbed
  const srcDoc = useMemo(() => mock?.(appId, name, refWidth), [mock, appId, name, refWidth])
  return (
    <iframe
      className={interactive ? 'cf-page is-interactive' : 'cf-page'}
      style={style}
      sandbox={sandbox}
      title={title}
      tabIndex={-1}
      src={srcDoc === undefined ? src : undefined}
      srcDoc={srcDoc}
      onLoad={onLoad}
    />
  )
}
