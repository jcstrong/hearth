import { useEffect, useState } from 'react'

import { measureIcon, type IconMetrics } from './measure'

// v2: entries of v1 predate `tile` and would keep plating a dark tile
const CACHE_KEY = 'hearth.icon-metrics.v2'
const CACHE_LIMIT = 300

type Cached = IconMetrics & { t: number }

function readCache(): Record<string, Cached> {
  if (typeof localStorage === 'undefined') return {}
  try {
    const parsed: unknown = JSON.parse(localStorage.getItem(CACHE_KEY) ?? '{}')
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, Cached>) : {}
  } catch {
    return {}
  }
}

function writeCache(cache: Record<string, Cached>): void {
  if (typeof localStorage === 'undefined') return
  const keys = Object.keys(cache)
  if (keys.length > CACHE_LIMIT) {
    keys
      .sort((a, b) => cache[a].t - cache[b].t)
      .slice(0, keys.length - CACHE_LIMIT)
      .forEach((k) => {
        delete cache[k]
      })
  }
  try {
    localStorage.setItem(CACHE_KEY, JSON.stringify(cache))
  } catch {
    // storage full or blocked: measurements simply stop being cached
  }
}

/**
 * Which icon addresses can be measured: a data URI, an absolute http(s)
 * address, or a root-relative one (the icons Hearth serves are /api/...).
 */
export const measurable = (src?: string): src is string =>
  !!src && (/^data:image\//i.test(src) || /^https?:\/\//i.test(src) || /^\/(?!\/)/.test(src))

function strip(c: Cached): IconMetrics {
  return { empty: c.empty, scale: c.scale, cx: c.cx, cy: c.cy, dark: c.dark, tile: c.tile }
}

/**
 * Measures the icon at src on a 64×64 canvas and returns its metrics,
 * cached in localStorage per src. Cross-origin images are requested with
 * CORS; when the pixels cannot be read the result is null and the caller
 * renders the plain image without normalization (batch plan D8).
 *
 * A dark logo is only recognised by these pixels: an icon Hearth serves
 * (/api/...) is measured like any other, so in a dark look it gets its light
 * plate (AppIcon) instead of disappearing into the card.
 */
export function useIconMetrics(src: string | undefined): IconMetrics | null {
  const [metrics, setMetrics] = useState<IconMetrics | null>(() => {
    if (!measurable(src)) return null
    const hit = readCache()[src]
    return hit ? strip(hit) : null
  })

  useEffect(() => {
    if (!measurable(src)) {
      setMetrics(null)
      return
    }
    const hit = readCache()[src]
    if (hit) {
      setMetrics(strip(hit))
      return
    }
    let alive = true
    void measureImage(src).then((m) => {
      if (!alive || !m) return
      const cache = readCache()
      cache[src] = { ...m, t: Date.now() }
      writeCache(cache)
      setMetrics(m)
    })
    return () => {
      alive = false
    }
  }, [src])

  return metrics
}

/** Draws the image onto a 64×64 canvas and measures the pixels. */
export function measureImage(src: string): Promise<IconMetrics | null> {
  return new Promise((resolve) => {
    if (typeof Image === 'undefined' || typeof document === 'undefined') {
      resolve(null)
      return
    }
    const img = new Image()
    if (!/^data:/i.test(src)) img.crossOrigin = 'anonymous'
    img.onload = () => {
      try {
        const canvas = document.createElement('canvas')
        canvas.width = 64
        canvas.height = 64
        const ctx = canvas.getContext('2d', { willReadFrequently: true })
        if (!ctx) {
          resolve(null)
          return
        }
        ctx.clearRect(0, 0, 64, 64)
        ctx.drawImage(img, 0, 0, 64, 64)
        resolve(measureIcon(ctx.getImageData(0, 0, 64, 64).data, 64, 64))
      } catch {
        resolve(null) // tainted canvas (no CORS on the image): no normalization
      }
    }
    img.onerror = () => resolve(null)
    img.src = src
  })
}

/**
 * Whether the system colour scheme is dark. The stylesheets key on
 * <html data-mode>; this is the JS mirror for the components that need it.
 */
export function usePrefersDark(): boolean {
  const [dark, setDark] = useState(() =>
    typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)').matches : false,
  )
  useEffect(() => {
    if (typeof matchMedia !== 'function') return
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const onChange = () => setDark(mq.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])
  return dark
}
