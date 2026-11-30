import { isSingleEmoji } from '../lib/favicon'

// Field validators for the settings pages and icon references.
// Pure functions; the error texts themselves
// live in the pages.

/** Emoji check shared with lib/favicon (A1 handover): flags do not count; the Go side must match. */
export { isSingleEmoji }

/** A Bark device name: a lowercase slug of at most 63 characters (batch plan §3.4). */
export function validDeviceName(name: string): boolean {
  return /^[a-z0-9][a-z0-9-]{0,62}$/.test(name)
}

/** A Bark device key: at least 6 characters once trimmed, without whitespace, "/" or ":". */
export function validDeviceKey(key: string): boolean {
  const t = key.trim()
  return t.length >= 6 && !/[\s/:]/.test(t)
}

/** An optional server / icon address: empty, or a full absolute http(s) URL. */
export function validServer(url: string): boolean {
  const t = url.trim()
  if (t === '') return true
  try {
    const u = new URL(t)
    return (u.protocol === 'http:' || u.protocol === 'https:') && u.hostname !== ''
  } catch {
    return false
  }
}

/** A time-of-day from input[type=time]: HH:MM, 00:00 through 23:59. */
export function validTime(hhmm: string): boolean {
  return /^([01]\d|2[0-3]):[0-5]\d$/.test(hhmm)
}

export type IconRefKind = 'default' | 'lib' | 'url' | 'data' | 'emoji' | 'invalid'

/**
 * Which kind of icon reference a string is: "" the default,
 * lib:<slug>, an http(s) URL, a data:image/… URI, or exactly one emoji.
 * Anything else cannot be stored.
 */
export function classifyIconRef(ref: string): IconRefKind {
  if (ref === '') return 'default'
  if (ref.startsWith('lib:') && ref.length > 4) return 'lib'
  if (ref.startsWith('data:image/')) return 'data'
  if (/^https?:\/\//i.test(ref)) return 'url'
  if (isSingleEmoji(ref)) return 'emoji'
  return 'invalid'
}

/** An uploaded icon is rejected above this many characters (batch plan §3.7). */
export const ICON_DATA_URI_MAX = 65536

/** True when a data URI read from a file is longer than the upload limit. */
export function dataUriTooLarge(dataUri: string): boolean {
  return dataUri.length > ICON_DATA_URI_MAX
}
