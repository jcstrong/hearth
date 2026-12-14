import { useEffect, useState, type RefObject } from 'react'

// Whether a widget frame is currently near the viewport (`inView`: within
// 200px via IntersectionObserver), has ever been near it (`seen`: lazy-mounts
// on first approach and stays mounted when scrolled off-screen so scrolling
// never discards or reloads the iframe), and is actively ticking (`active`:
// currently in view with the browser tab visible, driving timed refreshes and
// background polling).
// A browser without IntersectionObserver counts everything as in view and seen.

const ROOT_MARGIN = '200px'

export interface Visibility {
  inView: boolean
  seen: boolean
  active: boolean
}

export function useVisible(ref: RefObject<HTMLElement | null>): Visibility {
  const [inView, setInView] = useState(() => typeof IntersectionObserver === 'undefined')
  const [seen, setSeen] = useState(() => typeof IntersectionObserver === 'undefined')
  const [pageVisible, setPageVisible] = useState(() =>
    typeof document === 'undefined' ? true : document.visibilityState === 'visible',
  )

  useEffect(() => {
    const el = ref.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver(
      (entries) => {
        const hit = entries.some((e) => e.isIntersecting)
        setInView(hit)
        if (hit) setSeen(true)
      },
      { rootMargin: ROOT_MARGIN },
    )
    io.observe(el)
    return () => io.disconnect()
  }, [ref])

  useEffect(() => {
    const onVisibility = () => setPageVisible(document.visibilityState === 'visible')
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [])

  return { inView, seen, active: inView && pageVisible }
}
