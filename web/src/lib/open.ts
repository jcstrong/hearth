import type { HomeApp } from './types'

/** Said (as a toast, or on a preview card) of an app that has no address this page can open. */
export const NO_ADDRESS_MESSAGE = '这个应用没有可以打开的地址'

export type OpenTarget = { url: string } | { reason: string }

function isLocalHost(hostname: string): boolean {
  const h = hostname.replace(/^\[|\]$/g, '')
  return h === 'localhost' || h === '127.0.0.1' || h === '::1'
}

/** Brackets an IPv6 literal so it can sit in a URL authority without ambiguity. */
function hostAuthority(hostname: string): string {
  const h = hostname.replace(/^\[|\]$/g, '')
  return h.includes(':') ? `[${h}]` : h
}

/** `host` of an address, with brackets around an IPv6 literal so a port can follow. */
function withPort(hostname: string, port: number): string {
  return `${hostAuthority(hostname)}:${port}`
}

/**
 * The address an app's LAN access port is opened at from the page that shows
 * it: the hostname this page was opened through, with the access port in
 * place of Hearth's own. Undefined when the app has no access port.
 */
export function lanAddress(app: Pick<HomeApp, 'lan_port'>, pageHostname: string): string | undefined {
  if (!app.lan_port) return undefined
  return `http://${withPort(pageHostname, app.lan_port)}/`
}

/** Appends a link URL's own pathname, query and fragment to a target origin URL. */
function withLinkPath(baseUrl: string, linkUrl: string | undefined): string {
  if (!linkUrl) return baseUrl
  try {
    const u = new URL(linkUrl)
    const base = new URL(baseUrl)
    return new URL(`${u.pathname}${u.search}${u.hash}`, base.origin).href
  } catch {
    return baseUrl
  }
}

/**
 * Which address a click opens.
 *
 * - An official app (`builtin`) opens its same-origin full page `/apps/<id>/`
 *   under the page's own origin (scheme, hostname and port), never an access
 *   port.
 * - A link to somewhere else opens its own `url`, wherever the page is. So
 *   does a link found by discovery: whether those go through an access port
 *   is an open decision, so they open as they did before.
 * - An app of this machine (service, static, or a link recognised as this
 *   machine's address) is opened through its LAN access port, under the
 *   hostname this page was opened through — `http://<主机名>:<lan_port>/`
 *   (keeping a link's own path, query and fragment). On an HTTPS page (Hearth
 *   over the tailnet) its tailnet address comes first when it has one; the
 *   access port is plain HTTP there, which a browser accepts for a new tab
 *   but blocks inside the page.
 * - Apps from a server without access ports keep the old order: tailnet
 *   address, else the app's own address when the page is on localhost.
 *
 * `pageHostname` is `location.hostname`, `secure` whether the page is HTTPS,
 * and `pageOrigin` (optional, e.g. `location.origin`) preserves Hearth's port.
 */
export function resolveOpenTarget(
  app: Pick<HomeApp, 'kind' | 'source' | 'url' | 'remote_url' | 'local_url' | 'lan_port'> & Partial<Pick<HomeApp, 'id'>>,
  pageHostname: string,
  secure = false,
  pageOrigin?: string,
): OpenTarget {
  if (app.kind === 'builtin') {
    if (!app.id) return { reason: NO_ADDRESS_MESSAGE }
    const path = `/apps/${encodeURIComponent(app.id)}/`
    if (pageOrigin && pageOrigin !== 'null') return { url: `${pageOrigin.replace(/\/+$/, '')}${path}` }
    return { url: `${secure ? 'https' : 'http'}://${hostAuthority(pageHostname)}${path}` }
  }
  const elsewhere = app.kind === 'link' && (app.source === 'discovered' || !app.lan_port)
  if (app.url && elsewhere) return { url: app.url }
  if (app.lan_port) {
    const base = secure && app.remote_url ? app.remote_url : (lanAddress(app, pageHostname) as string)
    return { url: app.kind === 'link' ? withLinkPath(base, app.url) : base }
  }
  if (app.remote_url) return { url: app.remote_url }
  if (app.local_url && isLocalHost(pageHostname)) return { url: app.local_url }
  return { reason: NO_ADDRESS_MESSAGE }
}

/** Opens the app in a new tab, or calls notify with the reason it cannot be opened. */
export function openApp(app: HomeApp, notify: (message: string) => void): void {
  const t = resolveOpenTarget(app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  if ('url' in t) window.open(t.url, '_blank', 'noopener,noreferrer')
  else notify(t.reason)
}
