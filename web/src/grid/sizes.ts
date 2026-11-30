import type { Size } from '../lib/types'

// Twin of internal/uikit/sizes.go.

export const SIZES: readonly Size[] = ['icon', 's', 'm', 'l', 'xl']

export function isSize(v: unknown): v is Size {
  return typeof v === 'string' && (SIZES as readonly string[]).includes(v)
}

/** Width and height in grid cells. On a phone xl counts as l; an unknown size as icon. */
export function dims(size: Size, phone: boolean): [number, number] {
  switch (size) {
    case 's':
      return [2, 2]
    case 'm':
      return [4, 2]
    case 'l':
      return [4, 4]
    case 'xl':
      return phone ? [4, 4] : [8, 4]
    default:
      return [1, 1]
  }
}

/** The size actually shown on the device: xl becomes l on a phone. */
export function forDevice(size: Size, phone: boolean): Size {
  return phone && size === 'xl' ? 'l' : size
}
