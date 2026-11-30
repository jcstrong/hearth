import { FallbackTile } from '../home/FallbackTile'
import type { HomeApp, Size, WidgetDecl, WidgetSize } from '../lib/types'
import { blockContent } from '../lib/widget'
import { useStore } from '../state/store'
import { EmbedCard } from './EmbedCard'
import { RegionFrame, useRegionParams } from './RegionFrame'

export interface SizedTileProps {
  app: HomeApp
  /** The block's size as the layout has it. */
  size: Size
  width: number
  height: number
  /** The block's key on the board. */
  blockKey: string
  /** True while the board is edited. */
  editing: boolean
}

/**
 * The content of a non-icon block: the app's declared page for that size in a
 * region frame, a page region of someone else's page where one was framed for
 * the size, or — when there is none to show — the enlarged-logo placeholder
 * from M3. A page region that is for the preview alone, or that has no crop
 * for this size yet, counts as none: the block looks like one without a
 * widget. The `.t.wgt` / `.t.fb` class sits on the `.t` element that Tile
 * owns; this component fills it.
 */
export function SizedTile({ app, size, width, height, blockKey, editing }: SizedTileProps) {
  // A phone draws an xl block as an l one, and the region with it.
  const phone = useStore((s) => s.device.cls === 'phone')
  const content = blockContent(app, size, phone)
  if (!content) return <FallbackTile app={app} width={width} height={height} />
  if (content.kind === 'embed') {
    return <EmbedCard app={app} decl={content.decl} size={content.size} crop={content.crop} blockKey={blockKey} editing={editing} />
  }
  return <DeclaredRegion app={app} decl={content.decl} size={content.size} />
}

function DeclaredRegion({ app, decl, size }: { app: HomeApp; decl: WidgetDecl; size: WidgetSize }) {
  const { device, mode, themeVersion } = useRegionParams()
  return (
    <RegionFrame
      appId={app.id}
      appName={app.name}
      decl={decl}
      size={size}
      device={device}
      mode={mode}
      themeVersion={themeVersion}
    />
  )
}
