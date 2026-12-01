import { useEffect, useState, type CSSProperties, type ReactNode } from 'react'

import { resolveMode } from '../design/theme'
import type { IconMeta } from '../lib/types'
import { useStore } from '../state/store'
import { metricsTransform } from './measure'
import { useIconMetrics, usePrefersDark } from './useIconMetrics'
import './icon.css'

// Fills a tile's .logo box (batch plan B8): an image, an emoji, or the
// first-letter glyph in the colours the server computed (styles/tile.css
// reads them from the --mg-* variables). Image content is measured on a
// canvas and normalized to 80% of the box; a dark logo in a dark look (dark or
// night) gets a plate behind it, unless it is a tile that paints its own
// background; the mono icon style prefers an explicit mono asset via
// mask-image and falls back to the sandbox grayscale filter (in CSS).
// The icon of an official app is none of these files: it is drawn here, from
// the theme's tokens.
export function AppIcon({ icon }: { icon: IconMeta }) {
  const [broken, setBroken] = useState(false)
  const theme = useStore((s) => s.theme)
  const prefersDark = usePrefersDark()
  const mode = resolveMode(theme?.params.mode ?? 'system', prefersDark)
  const iconStyle = theme?.params.icons ?? 'color'

  const dark = mode !== 'light'
  const useMonoMask = iconStyle === 'mono' && !!icon.mono
  const src: string | undefined = useMonoMask ? icon.mono : dark && icon.dark && !broken ? icon.dark : icon.src
  const metrics = useIconMetrics(src)
  const transform = metricsTransform(metrics)
  // switching variants (light/dark/mono) re-arms the load-failure fallback
  useEffect(() => {
    setBroken(false)
  }, [src])

  if (icon.type === 'builtin' && icon.builtin && hasBuiltinArt(icon.builtin)) {
    return <BuiltinIcon id={icon.builtin} />
  }

  if (useMonoMask && src) {
    const style: CSSProperties = {
      WebkitMaskImage: `url("${src}")`,
      maskImage: `url("${src}")`,
      transform,
    }
    return <span className="appicon-box mono-mask" style={style} aria-hidden="true" />
  }

  if (src && !broken) {
    // The plate is for a dark logo that would sink into a dark card; a tile
    // (Plex, Hoppscotch) carries its own background and shows as it is.
    const plate = dark && !icon.dark && metrics?.dark === true && !metrics.tile
    return (
      <span className={plate ? 'appicon-box plate' : 'appicon-box'} aria-hidden="true">
        <img
          src={src}
          alt=""
          loading="lazy"
          draggable={false}
          style={transform ? { transform } : undefined}
          onError={() => setBroken(true)}
        />
      </span>
    )
  }

  if (icon.emoji && (icon.type === 'emoji' || broken)) {
    return (
      <span className="emoji" aria-hidden="true">
        {icon.emoji}
      </span>
    )
  }

  const g = icon.glyph
  const style = {
    '--mg-bg-l': g.light.bg,
    '--mg-fg-l': g.light.fg,
    '--mg-bg-d': g.dark.bg,
    '--mg-fg-d': g.dark.fg,
  } as CSSProperties
  return (
    <span className="mg" style={style} aria-hidden="true">
      {g.char}
    </span>
  )
}

// builtinArt is the line drawing of each official app's icon, as its sample
// page draws it: a monitor with a curve for the machine status, stacked
// squares for the containers. The stroke in the accent is marked `acc`.
const builtinArt: Record<string, ReactNode> = {
  system: (
    <>
      <rect x="3" y="4" width="18" height="12" rx="2" />
      <path d="M7 20h10M12 16v4" />
      <path className="acc" d="M7 12l2-3 2 2 2-4 2 3" />
    </>
  ),
  containers: (
    <>
      <rect className="acc" x="7.5" y="3" width="9" height="8" rx="1.6" />
      <rect x="3" y="13" width="8.5" height="8" rx="1.6" />
      <rect x="12.5" y="13" width="8.5" height="8" rx="1.6" />
    </>
  ),
}

// hasBuiltinArt says whether this front end can draw the icon of that
// official app; one it has never heard of falls back to the first letter.
const hasBuiltinArt = (id: string): boolean => Object.hasOwn(builtinArt, id)

// BuiltinIcon fills the box its host gives it with a rounded square in
// card-2 and the drawing in it (styles in icon.css).
function BuiltinIcon({ id }: { id: string }) {
  return (
    <span className="builtin-icon" data-builtin={id} aria-hidden="true">
      <svg viewBox="0 0 24 24">{builtinArt[id]}</svg>
    </span>
  )
}
