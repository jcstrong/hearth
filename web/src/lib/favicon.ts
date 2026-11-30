import type { Settings, SystemInfo } from './types'

// Favicon and page title helpers.

/** jsDelivr address of a dashboard-icons SVG: the mock's stand-in for /api/iconlib/<slug>. */
export function libIconUrl(slug: string): string {
  return `https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons/svg/${slug}.svg`
}

const PICTOGRAPHIC = /\p{Extended_Pictographic}/u

/** True when s is exactly one grapheme and that grapheme is an emoji. */
export function isSingleEmoji(s: string): boolean {
  if (!s || !PICTOGRAPHIC.test(s)) return false
  return [...new Intl.Segmenter(undefined, { granularity: 'grapheme' }).segment(s)].length === 1
}

/** The favicon SVG for one emoji, as a data URI (Go encodes the same way). */
export function emojiFaviconHref(emoji: string): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><text x="50" y="54" font-size="84" text-anchor="middle" dominant-baseline="middle">${emoji}</text></svg>`
  return 'data:image/svg+xml,' + encodeURIComponent(svg)
}

/**
 * favicon_href as the mock computes it: empty -> /logo.svg;
 * lib:<slug> -> the jsDelivr dashboard-icons address (Go: /api/iconlib/<slug>);
 * data:image/… and http(s) as they are; one emoji -> an SVG data URI.
 * Anything else falls back to /logo.svg.
 */
export function mockFaviconHref(ref: string): string {
  if (ref === '') return '/logo.svg'
  if (ref.startsWith('lib:') && ref.length > 4) return libIconUrl(ref.slice(4))
  if (ref.startsWith('data:image/') || /^https?:\/\//i.test(ref)) return ref
  if (isSingleEmoji(ref)) return emojiFaviconHref(ref)
  return '/logo.svg'
}

/** The home screen's name: settings.display_name, system.display_name, system.hostname, else "Hearth". */
export function displayName(
  settings: Pick<Settings, 'display_name'> | null,
  system: Partial<Pick<SystemInfo, 'display_name' | 'hostname'>> | null,
): string {
  for (const v of [settings?.display_name, system?.display_name, system?.hostname]) {
    const t = v?.trim()
    if (t) return t
  }
  return 'Hearth'
}

/** Points link[rel=icon] at href (creating it in <head> when missing) and sets the title. */
export function applyHead(doc: Document, href: string, title: string): void {
  let link = doc.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) {
    link = doc.createElement('link')
    link.setAttribute('rel', 'icon')
    doc.head.appendChild(link)
  }
  if (link.getAttribute('href') !== href) link.setAttribute('href', href)
  if (doc.title !== title) doc.title = title
}
