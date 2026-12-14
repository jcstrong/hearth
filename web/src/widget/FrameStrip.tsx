import { useEffect, useState, type ReactNode } from 'react'
import { stripTime, type FrameSituation } from '../lib/widget'

// The strip under a page in a card: the app's mark, its name, and how long ago
// the page loaded. CropFrame draws it under a cropped page; the notices that
// take the page's place keep it, so the card still says whose it is. The
// classes are crop-frame.css's.

export interface FrameStripProps {
  /** The app's mark. */
  mark: ReactNode
  appName: string
  /** When the frame last finished loading on this device; undefined until the first time. */
  loadedAt?: number
  /** How the page stands; it decides what the time says. */
  situation?: FrameSituation
  /** False while the card is off screen: the time is not said again then. */
  active?: boolean
}

export function FrameStrip({ mark, appName, loadedAt, situation = 'ok', active = true }: FrameStripProps) {
  // How long ago the page loaded is said again every minute.
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!active) return
    setNow(Date.now())
    const id = window.setInterval(() => setNow(Date.now()), 60_000)
    return () => window.clearInterval(id)
  }, [active])

  return (
    <div className="cf-strip">
      <span className="cf-mark" aria-hidden="true">
        {mark}
      </span>
      <span className="cf-name">{appName}</span>
      <time className="cf-time" dateTime={loadedAt !== undefined ? new Date(loadedAt).toISOString() : undefined}>
        {stripTime(situation, loadedAt, now)}
      </time>
    </div>
  )
}
