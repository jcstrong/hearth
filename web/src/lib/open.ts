import { t } from '../i18n'
import type { HomeApp } from './types'

/** Said (as a toast, or on a preview card) of an app that has no address this page can open. */
export function noAddressMessage(): string {
  return t('open.noAddress')
}
export const NO_ADDRESS_MESSAGE = '这个应用没有可以打开的地址'

export type OpenTarget = { url: string } | { reason: string }

function isLocalHost(hostname: string): boolean {
  const h = hostname.replace(/^\[|\]$/g, '')
  return h === 'localhost' || h === '127.0.0.1' || h === '::1'
}

function isRemoteHostname(hostname: string): boolean {
  const h = hostname.replace(/^\[|\]$/g, '').toLowerCase()
  if (h.endsWith('.ts.net')) return true
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(h)
  if (!m) return false
  const a = Number(m[1])
  const b = Number(m[2])
  return a === 100 && b >= 64 && b <= 127
}

function isLoopbackUrl(raw: string | undefined): boolean {
  if (!raw) return false
  try {
    return isLocalHost(new URL(raw).hostname)
  } catch {
    return false
  }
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
  const builtinFallback = (): OpenTarget => {
    if (!app.id) return { reason: NO_ADDRESS_MESSAGE }
    const path = `/apps/${encodeURIComponent(app.id)}/`
    if (pageOrigin && pageOrigin !== 'null') return { url: `${pageOrigin.replace(/\/+$/, '')}${path}` }
    return { url: `${secure ? 'https' : 'http'}://${hostAuthority(pageHostname)}${path}` }
  }
  if (app.kind === 'builtin' && !app.url && !app.local_url && !app.remote_url) {
    return builtinFallback()
  }
  const preferRemote = secure || isRemoteHostname(pageHostname)
  // A loopback-only link found by discovery uses its HTTPS tailnet address when
  // opened remotely and exposed; otherwise it keeps opening its own address.
  if (app.lan_port && app.kind === 'link' && app.source === 'discovered' && app.url) {
    if (preferRemote && app.remote_url) return { url: withLinkPath(app.remote_url, app.url) }
    return { url: app.url }
  }
  if (app.lan_port) {
    const base = preferRemote && app.remote_url ? app.remote_url : (lanAddress(app, pageHostname) as string)
    return { url: app.kind === 'link' ? withLinkPath(base, app.url) : base }
  }
  const nonLoopbackLocal = app.local_url && !isLoopbackUrl(app.local_url) ? app.local_url : undefined
  const loopbackLocal = app.local_url && isLoopbackUrl(app.local_url) && isLocalHost(pageHostname) ? app.local_url : undefined
  if (preferRemote) {
    if (app.remote_url) return { url: app.remote_url }
    if (nonLoopbackLocal) return { url: nonLoopbackLocal }
    if (app.url) return { url: app.url }
    if (loopbackLocal) return { url: loopbackLocal }
    if (app.kind === 'builtin') return builtinFallback()
    return { reason: NO_ADDRESS_MESSAGE }
  }
  if (nonLoopbackLocal) return { url: nonLoopbackLocal }
  if (app.url && !app.local_url && !app.remote_url) return { url: app.url }
  if (app.remote_url) return { url: app.remote_url }
  if (app.url) return { url: app.url }
  if (loopbackLocal) return { url: loopbackLocal }
  if (app.kind === 'builtin') return builtinFallback()
  return { reason: NO_ADDRESS_MESSAGE }
}

/**
 * Merges a notification's itemUrl onto the app's resolved baseUrl.
 * Relative paths (e.g. "/?renew=1") and loopback URLs (e.g. "http://127.0.0.1:5111/?renew=1")
 * have their path/query/hash applied onto baseUrl so LAN and Tailscale clients
 * land on the right subpath. Different external origins are returned as-is.
 */
export function mergeAppSubpath(baseUrl: string, itemUrl?: string): string {
  const raw = itemUrl?.trim()
  if (!raw) return baseUrl
  try {
    const base = new URL(baseUrl)
    if (raw.startsWith('/')) {
      return new URL(raw, base.origin).href
    }
    const u = new URL(raw)
    if (isLocalHost(u.hostname)) {
      return new URL(`${u.pathname}${u.search}${u.hash}`, base.origin).href
    }
    if (u.host === base.host) {
      return new URL(`${u.pathname}${u.search}${u.hash}`, base.origin).href
    }
    return raw
  } catch {
    return baseUrl
  }
}

/** Opens the app in a new tab, or calls notify with the reason it cannot be opened. */
export function openApp(app: HomeApp, notify: (message: string) => void): void {
  openAppWithUrl(app, undefined, notify)
}

/** Opens the app in a new tab, merging a notification's subpath/query when present. */
export function openAppWithUrl(app: HomeApp, itemUrl: string | undefined, notify: (message: string) => void): void {
  const t = resolveOpenTarget(app, window.location.hostname, window.location.protocol === 'https:', window.location.origin)
  if ('url' in t) window.open(mergeAppSubpath(t.url, itemUrl), '_blank', 'noopener,noreferrer')
  else notify(t.reason)
}
