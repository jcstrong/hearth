import type { Device, DeviceClass, Grid, Layout, Orientation } from '../lib/types'

// What kind of screen the page is on, and what follows from it for the grid.
// The classification is read once per change (App.tsx) and kept in the store;
// everything here is pure, so the rules can be pinned by tests.

/** Below this short edge a touch screen is a phone, not a tablet. */
export const PHONE_MAX_SHORT_EDGE = 600
/** Below this width there is no room for a panel beside the home screen. */
export const COMPACT_MAX_WIDTH = 640
/** Columns a tablet holds desktop-vertical on when it is upright (a desktop shows 12). */
export const TABLET_COLS = 8

/** What the page can ask the browser about itself. */
export interface DeviceSignals {
  width: number
  height: number
  /** A mouse or trackpad is attached: (any-pointer: fine) or (any-hover: hover) matches. */
  pointer: boolean
  /** navigator.maxTouchPoints. */
  touchPoints: number
  /**
   * The browser reports a Mac as its platform. iPadOS Safari does so too in
   * its desktop mode, together with a fine pointer that is not really there.
   */
  macPlatform: boolean
}

const shortEdge = (s: Pick<DeviceSignals, 'width' | 'height'>): number => Math.min(s.width, s.height)

/**
 * The kind of screen:
 *  - a mouse or trackpad makes it a desktop, whatever the size;
 *  - except an iPad, which iPadOS passes off as a Mac: a Mac has no touch
 *    screen, so touch points on a "Mac" mean an iPad;
 *  - a pure touch screen is a phone below 600px on its short edge, else a tablet.
 */
export function classifyDevice(s: DeviceSignals): DeviceClass {
  const iPadOS = s.macPlatform && s.touchPoints > 0
  if (s.pointer && !iPadOS) return 'desktop'
  return shortEdge(s) < PHONE_MAX_SHORT_EDGE ? 'phone' : 'tablet'
}

export function orientationOf(width: number, height: number): Orientation {
  return width > height ? 'landscape' : 'portrait'
}

/** Which size tier blocks and kit pages are drawn in: the phone sizes, or the desktop ones (tablets included). */
export function tierFor(cls: DeviceClass): Device {
  return cls === 'phone' ? 'phone' : 'desktop'
}

export type NotchSide = 'left' | 'right'

/** What the page knows about its screen, kept in the store. */
export interface DeviceState {
  cls: DeviceClass
  orientation: Orientation
  /** On a phone held sideways: the side the cut-out is on, where the column of shortcut buttons stands. Else null. */
  rail: NotchSide | null
}

/**
 * The side the cut-out is on: whichever safe-area inset is wider. Left when
 * they are equal or both zero (no cut-out, a desktop window).
 */
export function notchSide(insetLeft: number, insetRight: number): NotchSide {
  return insetRight > insetLeft ? 'right' : 'left'
}

/**
 * The grid a layout is packed with on this screen. The order of a layout is
 * all that is stored, so the same layout can be packed on different grids:
 * on a tablet held upright desktop-vertical has 8 columns instead of 12.
 */
export function gridFor(layout: Pick<Layout, 'id' | 'grid'>, cls: DeviceClass): Grid {
  if (cls === 'tablet' && layout.id === 'desktop-vertical') return { cols: TABLET_COLS, band_rows: 0 }
  return layout.grid
}

export type PanelMode = 'side' | 'full'

/**
 * How a panel that belongs to the home screen (the edit panels) is shown:
 * beside the home screen, which then leaves room for it, when there is room
 * for both; in place of it otherwise. A phone held upright has no room, and
 * neither has any screen narrower than 640px.
 */
export function panelMode(cls: DeviceClass, orientation: Orientation, width: number): PanelMode {
  if (cls === 'phone' && orientation === 'portrait') return 'full'
  return width < COMPACT_MAX_WIDTH ? 'full' : 'side'
}

/**
 * The edge a side panel is docked to: away from the cut-out, where the
 * column of shortcut buttons stands on a phone held sideways.
 */
export function panelSide(notch: NotchSide | null): NotchSide {
  return notch === 'right' ? 'left' : 'right'
}
