import { lanAddress, resolveOpenTarget } from './open'
import type { EmbedCheck, HomeApp } from './types'

// What an embedded page is to the home screen: which address it loads from
// on this page, what it may do inside its frame, and what the server's look
// at the page comes to. Pure functions; CropFrame and the app page do the rest.

/** The addresses of an app that decide where its page is loaded from. */
export type AppAddresses = Pick<HomeApp, 'kind' | 'source' | 'url' | 'local_url' | 'remote_url' | 'lan_port'> & Partial<Pick<HomeApp, 'id'>>

export type EmbedTarget =
  /** It loads; `via` says which address it was taken to: its own, the app's access port on this network, or the app's tailnet address. */
  | { kind: 'url'; url: string; via: 'declared' | 'lan' | 'remote' }
  /** An HTTP page inside an HTTPS one. The browser blocks it as mixed content. */
  | { kind: 'mixed'; url: string }
  /** Not an http(s) address. */
  | { kind: 'invalid' }

function originOf(url: string | undefined): string | null {
  if (!url) return null
  try {
    return new URL(url).origin
  } catch {
    return null
  }
}

function parseHttpsUrl(url: string | undefined): URL | null {
  if (!url) return null
  try {
    const u = new URL(url)
    return u.protocol === 'https:' && u.hostname !== '' ? u : null
  } catch {
    return null
  }
}

/**
 * Where the page `url` is loaded from.
 *
 * On an HTTPS page, a widget-level `embed.remote_url` (when a valid `https:`
 * URL) takes precedence over app-level addresses so links and custom widget
 * endpoints can specify their own tailnet/HTTPS target.
 *
 * An address on the app's own machine — the app's local address, its access
 * port as this page reaches it, or its tailnet address — is taken to the
 * address a click opens the app at, by the rule of open.ts: on an HTTP page
 * the access port under the name this page was opened through, on an HTTPS
 * page the app's tailnet address when it has one. The path, the query and the
 * fragment stay. Any other address is used as it is.
 *
 * The access port is plain HTTP. So on an HTTPS page an address that ends up
 * HTTP with no tailnet address to go to is mixed content, and is said so.
 */
export function resolveEmbed(
  app: AppAddresses,
  url: string,
  pageHostname: string,
  secure = false,
  widgetRemoteUrl?: string,
  pageOrigin?: string,
): EmbedTarget {
  let u: URL
  if (url.startsWith('/w/')) {
    const base = pageOrigin || (typeof window !== 'undefined' ? window.location.origin : `${secure ? 'https' : 'http'}://${pageHostname}`)
    try {
      u = new URL(url, base)
      return { kind: 'url', url: u.href, via: 'declared' }
    } catch {
      return { kind: 'invalid' }
    }
  }
  try {
    u = new URL(url)
  } catch {
    return { kind: 'invalid' }
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return { kind: 'invalid' }

  if (secure) {
    const widgetRemote = parseHttpsUrl(widgetRemoteUrl)
    if (widgetRemote) return { kind: 'url', url: widgetRemote.href, via: 'remote' }
  }

  // Official builtin pages (/apps/<id>/) always live on Hearth's own origin;
  // rewrite any stored host/port so frame-ancestors 'self' always matches.
  if (app.kind === 'builtin' && app.id) {
    const bare = `/apps/${encodeURIComponent(app.id)}`
    const prefix = `${bare}/`
    if (u.pathname === bare || u.pathname === prefix || u.pathname.startsWith(prefix)) {
      const open = resolveOpenTarget(app, pageHostname, secure, pageOrigin)
      if ('url' in open) {
        const base = new URL(open.url)
        const path = u.pathname === bare ? prefix : u.pathname
        const target = new URL(`${path}${u.search}${u.hash}`, base.origin)
        if (secure && target.protocol === 'http:') return { kind: 'mixed', url: target.href }
        const via = target.origin === u.origin ? 'declared' : secure ? 'remote' : 'lan'
        return { kind: 'url', url: target.href, via }
      }
    }
  }

  const lan = lanAddress(app, pageHostname)
  const remote = originOf(app.remote_url)
  const own = new Set([originOf(app.local_url), originOf(app.url), originOf(lan), remote])
  let target = u
  let via: 'declared' | 'lan' | 'remote' = 'declared'
  if (own.has(u.origin)) {
    const open = resolveOpenTarget(app, pageHostname, secure)
    if ('url' in open) {
      const base = new URL(open.url)
      target = new URL(`${u.pathname}${u.search}${u.hash}`, base.origin)
      via = target.origin === u.origin ? 'declared' : target.origin === originOf(lan) ? 'lan' : target.origin === remote ? 'remote' : 'declared'
    }
  }
  if (secure && target.protocol === 'http:') return { kind: 'mixed', url: target.href }
  return { kind: 'url', url: target.href, via }
}

/** What an embedded page may do. It is another origin, which cannot touch Hearth's routes even with its own origin kept. */
export const EMBED_SANDBOX = 'allow-scripts allow-same-origin allow-forms allow-popups'
/** A page of Hearth's own origin must not keep it, or it could act as the user: the frame gets an origin of nobody's. */
export const OWN_SANDBOX = 'allow-scripts allow-forms allow-popups'
/**
 * What the interactive preview adds to either: the page's own dialogs. A
 * frame without `allow-modals` gets confirm() answered false and alert()
 * dropped, without a word — a button that asks first is then pressed for
 * nothing, and looks dead. Given to the interactive preview alone, where the
 * user is in the page on purpose; a card on the board keeps the two above, so
 * that a page asking on every refresh cannot hold the home screen up. (A page
 * Hearth hosts at /w/ is under its response's CSP as well, which stays without it.)
 */
export const PREVIEW_MODALS = 'allow-modals'
/**
 * Extra sandbox flags granted only in the interactive preview:
 * - `allow-popups-to-escape-sandbox` lets `_blank` / `window.open` escape the sandbox for external links, Universal Links, and custom URL schemes.
 * - `allow-top-navigation-by-user-activation` lets user-clicked custom-scheme links and redirects hand off to native apps in Chrome and Safari.
 */
export const PREVIEW_SANDBOX_EXTRAS = `${PREVIEW_MODALS} allow-popups-to-escape-sandbox allow-top-navigation-by-user-activation`

/**
 * Official builtin full pages (`/apps/<id>/`) shipped inside Hearth's binary
 * (`internal/api/builtin.go` serves only embedded first-party HTML there and
 * 404 JSON for every other `/apps/*` path). They enforce `default-src 'self'`
 * and `connect-src 'self'` CSP and sync theme via `/api/theme`, so sandboxing
 * them without `allow-same-origin` leaves Safari/WebKit with an opaque origin
 * where `'self'` matches nothing (blocking `kit.css`, `/api/theme`, and
 * `/apps/<id>/api/metrics`), while same-origin `allow-scripts allow-same-origin`
 * provides no isolation and triggers browser warnings. Omit `sandbox` for these
 * first-party pages instead.
 */
const BUILTIN_FULL_PAGE_PATH = /^\/apps\/[a-z0-9][a-z0-9-]*\/?$/

/**
 * The sandbox of a frame that shows `target`, on a page at `pageOrigin`.
 * Another origin keeps its own; Hearth's own origin loses it so hosted `/w/`
 * pages or the SPA cannot act as the user — except Hearth's own builtin full
 * pages (`/apps/<id>/`), which are trusted first-party binary assets and omit
 * `sandbox` (`undefined`) so their strict `'self'` CSP works in Safari/WebKit
 * without same-origin sandbox-escape warnings in Chromium. A frame that is not
 * an address (one written straight into the frame) is the page's own.
 */
export function embedSandbox(target: string | null | undefined, pageOrigin: string): string | undefined {
  if (!target || !/^[a-z][a-z0-9+.-]*:/i.test(target) || /^(about|data|javascript):/i.test(target)) return OWN_SANDBOX
  let u: URL
  try {
    u = new URL(target)
  } catch {
    return OWN_SANDBOX
  }
  if (u.origin !== pageOrigin) return EMBED_SANDBOX
  return BUILTIN_FULL_PAGE_PATH.test(u.pathname) ? undefined : OWN_SANDBOX
}

/** The sandbox of the interactive preview's frame: the rule above, plus dialogs and external app/link handoff (PREVIEW_SANDBOX_EXTRAS). */
export function previewSandbox(target: string | null | undefined, pageOrigin: string): string | undefined {
  const base = embedSandbox(target, pageOrigin)
  return base === undefined ? undefined : `${base} ${PREVIEW_SANDBOX_EXTRAS}`
}

// ---- the server's look at the page ----

/** What a check comes to. Only a page the server saw refuse is blocked; one it could not reach is not a verdict. */
export type EmbedCheckKind = 'ok' | 'blocked' | 'unreachable' | 'invalid'

export function embedCheckKind(check: Pick<EmbedCheck, 'embeddable' | 'reason'>): EmbedCheckKind {
  if (check.reason === 'x_frame_options' || check.reason === 'frame_ancestors') return 'blocked'
  if (check.reason === 'invalid_url') return 'invalid'
  if (check.reason === 'unreachable') return 'unreachable'
  return 'ok'
}

/** The check as one sentence. */
export function embedCheckText(check: Pick<EmbedCheck, 'embeddable' | 'reason'>): string {
  switch (embedCheckKind(check)) {
    case 'ok':
      return '已检查：这个页面允许被嵌入。'
    case 'blocked':
      return check.reason === 'frame_ancestors'
        ? '这个页面的安全策略（frame-ancestors）不允许被嵌入，卡片会显示提示并保留「打开应用」。'
        : '这个页面设置了 X-Frame-Options，不允许被嵌入，卡片会显示提示并保留「打开应用」。'
    case 'unreachable':
      // From the machine Hearth runs on it never saw the page: it was not reached, or it went on to another address.
      return 'Hearth 所在的机器没能看到这个页面（连不上、超时，或者它跳到了别的地址）；这只是提示，先照常显示。'
    default:
      return '嵌入地址不是有效的 http(s) 地址。'
  }
}
