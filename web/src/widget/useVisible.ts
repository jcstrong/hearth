import { useEffect, useState, type RefObject } from 'react'

// Whether a region page is worth keeping mounted (`inView`: within 200px of
// the viewport via IntersectionObserver) and actively ticking (`active`: also
// page visible). Keeping `inView` mounted while hidden avoids flashing the
// loading skeleton on browser tab switches, while `active` pauses timed
// refreshes and background polling in hidden tabs.
// A browser without IntersectionObserver counts everything as in view.

const ROOT_MARGIN = '200px'

export interface Visibility {
  inView: boolean
  active: boolean
}

export function useVisible(ref: RefObject<HTMLElement | null>): Visibility {
  const [inView, setInView] = useState(() => typeof IntersectionObserver === 'undefined')
  const [pageVisible, setPageVisible] = useState(() =>
    typeof document === 'undefined' ? true : document.visibilityState === 'visible',
  )

  useEffect(() => {
    const el = ref.current
    if (!el || typeof IntersectionObserver === 'undefined') return
    const io = new IntersectionObserver((entries) => setInView(entries.some((e) => e.isIntersecting)), {
      rootMargin: ROOT_MARGIN,
    })
    io.observe(el)
    return () => io.disconnect()
  }, [ref])

  useEffect(() => {
    const onVisibility = () => setPageVisible(document.visibilityState === 'visible')
    document.addEventListener('visibilitychange', onVisibility)
    return () => document.removeEventListener('visibilitychange', onVisibility)
  }, [])

  return { inView, active: inView && pageVisible }
}
