import { t } from '../i18n'
import { BAND_ROWS, DESKTOP_COLS, LANDSCAPE_COLS, LANDSCAPE_ROWS, PHONE_COLS, gridExtent } from '../grid/metrics'
import { pack } from '../grid/pack'
import type { Grid, LayoutId, LayoutItem, SnapshotLayout, SnapshotOrigin, SnapshotState, TokenSet } from '../lib/types'

// Pure logic of the snapshots: the list above the change log and the read-only
// preview. Nothing here touches the DOM or the store.

/** The four boards as the server lays them out (a tablet's 8 columns of desktop-vertical is a screen detail, not part of a snapshot). */
export const SNAPSHOT_GRIDS: Record<LayoutId, Grid> = {
  'desktop-horizontal': { cols: DESKTOP_COLS, band_rows: BAND_ROWS },
  'desktop-vertical': { cols: DESKTOP_COLS, band_rows: 0 },
  'phone-vertical': { cols: PHONE_COLS, band_rows: 0 },
  'phone-horizontal': { cols: LANDSCAPE_COLS, band_rows: LANDSCAPE_ROWS },
}
/** In the order the preview offers them. */
export const SNAPSHOT_LAYOUT_IDS: LayoutId[] = ['desktop-horizontal', 'desktop-vertical', 'phone-vertical', 'phone-horizontal']
export const LAYOUT_NAMES: Record<LayoutId, string> = {
  get 'desktop-horizontal'() {
    return t('snapshots.layout.desktopHorizontal')
  },
  get 'desktop-vertical'() {
    return t('snapshots.layout.desktopVertical')
  },
  get 'phone-vertical'() {
    return t('snapshots.layout.phoneVertical')
  },
  get 'phone-horizontal'() {
    return t('snapshots.layout.phoneHorizontal')
  },
}

/**
 * How the preview names a layout. One that was never saved is marked: the
 * desktop board in the horizontal flow is then the default arrangement, every
 * other layout follows that board.
 */
export function layoutLabel(layout: Pick<SnapshotLayout, 'id' | 'stored'>): string {
  if (layout.stored) return LAYOUT_NAMES[layout.id]
  return layout.id === 'desktop-horizontal'
    ? t('snapshots.layoutDefault', { name: LAYOUT_NAMES[layout.id] })
    : t('snapshots.layoutFollow', { name: LAYOUT_NAMES[layout.id] })
}

/** How a snapshot came about, when that is worth a mark; the loop's own snapshots get none. */
export function originLabel(origin: SnapshotOrigin): string | null {
  return origin === 'pre-restore' ? t('snapshots.originPreRestore') : null
}

const SCHEME_NAMES: Record<string, string> = {
  get ink() {
    return t('snapshots.scheme.ink')
  },
  get celadon() {
    return t('snapshots.scheme.celadon')
  },
  get ultramarine() {
    return t('snapshots.scheme.ultramarine')
  },
  get dusk() {
    return t('snapshots.scheme.dusk')
  },
}
const MODE_NAMES: Record<SnapshotState['theme']['mode'], string> = {
  get light() {
    return t('snapshots.mode.light')
  },
  get dark() {
    return t('snapshots.mode.dark')
  },
  get night() {
    return t('snapshots.mode.night')
  },
  get system() {
    return t('snapshots.mode.system')
  },
}
const CARD_NAMES: Record<SnapshotState['theme']['card'], string> = {
  get raised() {
    return t('snapshots.card.raised')
  },
  get outline() {
    return t('snapshots.card.outline')
  },
  get tonal() {
    return t('snapshots.card.tonal')
  },
}
const ICON_NAMES: Record<SnapshotState['theme']['icons'], string> = {
  get color() {
    return t('snapshots.icons.color')
  },
  get mono() {
    return t('snapshots.icons.mono')
  },
}
const FLOW_NAMES: Record<SnapshotState['theme']['flow'], string> = {
  get horizontal() {
    return t('snapshots.flow.horizontal')
  },
  get vertical() {
    return t('snapshots.flow.vertical')
  },
}

/** The name of a palette: a built-in one, else one the snapshot holds, else its id. */
export function paletteName(id: string, palettes: readonly { id: string; name: string }[]): string {
  return SCHEME_NAMES[id] ?? palettes.find((p) => p.id === id)?.name ?? id
}

function shortLayoutName(id: LayoutId): string {
  if (id === 'desktop-horizontal') return t('snapshots.layout.desktopShortH')
  if (id === 'desktop-vertical') return t('snapshots.layout.desktopShortV')
  return LAYOUT_NAMES[id]
}

/**
 * What a snapshot holds, as label / value pairs for the preview: the theme,
 * its style, what is on the boards, and the name and favicon.
 */
export function snapshotFacts(state: SnapshotState): [string, string][] {
  const { theme, palettes, apps, settings } = state
  const custom = palettes.length
  const hidden = state.layouts.reduce((n, l) => n + l.hidden.length, 0)
  const blocks = state.layouts.map((l) => t('snapshots.blocksCount', { layout: shortLayoutName(l.id), count: l.items.length })).join(' · ')
  return [
    [t('snapshots.fact.theme'), t('snapshots.fact.themeVal', { palette: paletteName(theme.scheme, palettes), mode: MODE_NAMES[theme.mode] })],
    [
      t('snapshots.fact.style'),
      t('snapshots.fact.styleVal', {
        card: CARD_NAMES[theme.card],
        radius: theme.radius,
        gap: theme.gap,
        icons: ICON_NAMES[theme.icons],
        flow: FLOW_NAMES[theme.flow],
      }),
    ],
    [
      t('snapshots.fact.content'),
      t('snapshots.fact.contentVal', { blocks, apps: apps.length }) +
        (custom ? t('snapshots.fact.customPalettes', { count: custom }) : '') +
        (hidden ? t('snapshots.fact.hiddenCount', { count: hidden }) : ''),
    ],
    [
      t('snapshots.fact.name'),
      t('snapshots.fact.nameVal', {
        name: settings.display_name || t('snapshots.fact.nameUnset'),
        favicon: settings.favicon === '' ? t('snapshots.fact.faviconDefault') : t('snapshots.fact.faviconCustom'),
      }),
    ],
  ]
}

// ---- the miniature board ----

export interface MiniTile {
  key: string
  kind: 'app' | 'spacer'
  /** The rectangle inside the miniature board, in pixels. */
  left: number
  top: number
  width: number
  height: number
}

/** The grid a layout needs, in cells, when packed like the board does. */
function extent(items: readonly LayoutItem[], grid: Grid, phone: boolean): { cols: number; rows: number } {
  return gridExtent(pack(items, grid, phone))
}

/** Pixel size of the gaps between the cells of a miniature. */
export function miniGap(cell: number): number {
  return Math.max(1, Math.round(cell / 10))
}

/**
 * The size of one cell that gets the whole layout into width × height, tried
 * from the largest down. It stays between min and max: a small board is not
 * blown up, and one with many bands is still drawn, only smaller. A board
 * that does not fit even at min is drawn at min and wider than the stage,
 * which then scrolls.
 */
export function miniCell(
  items: readonly LayoutItem[],
  grid: Grid,
  phone: boolean,
  width: number,
  height: number,
  min = 3,
  max = 18,
): number {
  const { cols, rows } = extent(items, grid, phone)
  if (cols === 0 || rows === 0) return max
  for (let cell = max; cell >= min; cell--) {
    const gap = miniGap(cell)
    if (cols * cell + (cols - 1) * gap <= width && rows * cell + (rows - 1) * gap <= height) return cell
  }
  return min
}

/** Where each block goes on the miniature board, in the layout's order. */
export function miniTiles(items: readonly LayoutItem[], grid: Grid, phone: boolean, cell: number, gap: number): MiniTile[] {
  const step = cell + gap
  return pack(items, grid, phone).map((p, i) => ({
    key: p.key,
    kind: items[i].kind,
    left: p.x * step,
    top: p.y * step,
    width: p.w * cell + (p.w - 1) * gap,
    height: p.h * cell + (p.h - 1) * gap,
  }))
}

/** The size of the miniature board that holds a layout at this cell size (cols cells and cols - 1 gaps). */
export function miniSize(
  items: readonly LayoutItem[],
  grid: Grid,
  phone: boolean,
  cell: number,
  gap: number,
): { width: number; height: number } {
  const { cols, rows } = extent(items, grid, phone)
  return { width: cols * cell + Math.max(0, cols - 1) * gap, height: rows * cell + Math.max(0, rows - 1) * gap }
}

/**
 * The tokens as custom properties. Set inline on the preview's root, they
 * give everything inside the snapshot's colours, and nothing outside.
 */
export function tokenVars(tokens: TokenSet): Record<string, string> {
  return Object.fromEntries(Object.entries(tokens).map(([k, v]) => [`--${k}`, v]))
}
