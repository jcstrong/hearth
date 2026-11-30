import { useEffect } from 'react'
import { LIVE_REGION_ID } from './session'
import { isDragging } from './useDrag'

/**
 * Rendered by Board inside `.board` while editing. It draws nothing visible
 * (the dot grid is CSS, the lifted block floats on <body>); it holds:
 *  - the screen reader live region for moves, removals and undo;
 *  - the touch guard: once a block is lifted, touchmove is cancelled so the
 *    page does not scroll under the finger. The listener is non-passive and
 *    present before the touch starts (browsers decide at touchstart whether a
 *    touch can be cancelled); before the 200ms hold is up it does nothing, so
 *    a swipe still scrolls.
 */
export function EditLayer() {
  useEffect(() => {
    const guard = (e: TouchEvent) => {
      if (isDragging() && e.cancelable) e.preventDefault()
    }
    document.addEventListener('touchmove', guard, { passive: false })
    return () => document.removeEventListener('touchmove', guard)
  }, [])
  return <div id={LIVE_REGION_ID} className="sr-only" aria-live="polite" />
}
