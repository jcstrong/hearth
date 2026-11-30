import type { CSSProperties } from 'react'
import { AppIcon } from '../icon/AppIcon'
import type { HomeApp } from '../lib/types'

/** Share of the block's short side taken by the enlarged logo (visual direction §7). */
const LOGO_SHARE = 0.4

/**
 * What a non-icon size shows while there are no widgets (M3): the logo
 * enlarged to 40% of the short side, and the name at 13px. It is only a
 * placeholder, so it shows no status and no badge. Rendered inside the
 * `.t.fb` element that Tile owns.
 */
export function FallbackTile({ app, width, height }: { app: HomeApp; width: number; height: number }) {
  const logo = Math.round(Math.min(width, height) * LOGO_SHARE)
  const style = { width: logo, height: logo, '--fb-logo': `${logo}px` } as CSSProperties
  return (
    <>
      <div className="logo" style={style}>
        <AppIcon icon={app.icon} />
      </div>
      <div className="lbl">{app.name}</div>
    </>
  )
}
