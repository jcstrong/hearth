import { t } from '../i18n'
import { lanAddress, resolveOpenTarget } from '../lib/open'
import { ApiError } from '../lib/api'
import type { AppMetaPatch, HomeApp, PreviewOrientation, WidgetDecl } from '../lib/types'
import { previewMixed } from '../lib/widget'
import { validLinkUrl } from './appform'

// The app page's preview settings: whether the server keeps them, what the
// fields accept, and which address a preview, or a framed region, starts from.
// Pure; the page does the rest.

export const PREVIEW_ORIENTATIONS: readonly { value: PreviewOrientation; label: string }[] = [
  { value: 'auto', get label() { return t('preview.orient.auto') } },
  { value: 'portrait', get label() { return t('preview.orient.portrait') } },
  { value: 'landscape', get label() { return t('preview.orient.landscape') } },
]

/**
 * Whether the server keeps an app's preview settings (预览地址、画幅方向).
 * It says so by sending `preview_orientation` on the app — always, `auto`
 * while nothing is stored; the address is left out while it is empty, so it
 * cannot be the sign. A server from before the settings sends neither field.
 */
export function supportsPreview(app: Pick<HomeApp, 'preview_orientation'>): boolean {
  return 'preview_orientation' in app
}

/** How a page is previewed; a missing field (a server from before the settings) means auto. */
export function orientationOf(app: Pick<HomeApp, 'preview_orientation'>): PreviewOrientation {
  return app.preview_orientation ?? 'auto'
}

/** What was typed into the address field; "" when left empty, which means the app's own page. */
export const previewUrlOf = (text: string): string => text.trim()

const HOSTED_WIDGET_PATH_RE = /^\/w\/[a-z0-9][a-z0-9-]*\/[a-z0-9][a-z0-9-]{0,31}$/

/** Whether url is a Hearth-hosted preview widget path (optionally scoped to appId). */
export function isHostedPreviewPath(url: string, appId?: string): boolean {
  if (!HOSTED_WIDGET_PATH_RE.test(url)) return false
  if (!appId) return true
  return url.startsWith(`/w/${appId}/`)
}

/** Why a typed preview address cannot be saved, or null. Empty is fine. */
export function previewUrlProblem(url: string, appId?: string): string | null {
  if (url === '' || validLinkUrl(url) || isHostedPreviewPath(url, appId)) return null
  return t('preview.urlProblem', { appId: appId || '<app_id>' })
}

/** The code the server refuses a preview address with: it saw the page refuse to be framed. */
export const PREVIEW_REFUSED_CODE = 'preview_not_embeddable'
/** Said under the address field while it holds an address the server refused to keep. */
export const PREVIEW_REFUSED_TEXT = '该页面不允许被嵌入，无法配置为预览'
export const previewRefusedText = (): string => t('preview.refused')

/** Whether a failed write is the server refusing the preview address; nothing was saved then. */
export function previewRefused(e: unknown): boolean {
  return e instanceof ApiError && e.code === PREVIEW_REFUSED_CODE
}

/** Said under the address field after an address that this page cannot show was not kept. */
export const PREVIEW_MIXED_TEXT = '主屏通过 HTTPS 打开，HTTP 页面会被浏览器拦截；这个地址没有保存，请填 HTTPS 地址'
export const previewMixedText = (): string => t('preview.mixed')
/** Said when an HTTP preview URL belongs to this exposable app and can be upgraded via Tailscale. */
export const PREVIEW_MIXED_UPGRADE_TEXT = '主屏通过 HTTPS 打开，HTTP 页面会被浏览器拦截；可先改用 https 后再保存'
export const previewMixedUpgradeText = (): string => t('preview.mixedUpgrade')

function originOfUrl(raw: string | undefined): string | null {
  if (!raw) return null
  try {
    return new URL(raw).origin
  } catch {
    return null
  }
}

/**
 * Whether `url` is an HTTP address whose origin belongs to `app` itself
 * (matching `local_url`, `lanAddress`, `remote_url`, or `url`).
 */
export function isAppOwnHttpUrl(
  app: Pick<HomeApp, 'local_url' | 'remote_url' | 'url' | 'lan_port'>,
  url: string,
  pageHostname: string,
): boolean {
  let u: URL
  try {
    u = new URL(url)
  } catch {
    return false
  }
  if (u.protocol !== 'http:') return false
  const candidates = [app.local_url, lanAddress(app, pageHostname), app.remote_url, app.url]
  for (const c of candidates) {
    if (originOfUrl(c) === u.origin) return true
  }
  return false
}

/**
 * Rewrites `inputUrl` onto the origin of `httpsRemoteUrl`, preserving pathname,
 * search and hash. Returns null when `httpsRemoteUrl` is not a valid https URL.
 */
export function upgradePreviewUrl(inputUrl: string, httpsRemoteUrl: string): string | null {
  try {
    const inU = new URL(inputUrl)
    const remoteU = new URL(httpsRemoteUrl)
    if (remoteU.protocol !== 'https:') return null
    return new URL(`${inU.pathname}${inU.search}${inU.hash}`, remoteU.origin).href
  } catch {
    return null
  }
}

/** What saving a typed preview address comes to, once it is well-formed (previewUrlProblem). */
export type PreviewUrlSave =
  /** Nothing to write: the address is what the app has. */
  | { kind: 'unchanged' }
  /** Store it. */
  | { kind: 'store'; url: string }
  /**
   * An HTTP page inside this HTTPS one, which the browser blocks
   * (lib/widget.ts previewMixed): it is not kept. The app's own address is
   * deleted when it was this one (`clear`), and left as it is otherwise.
   */
  | { kind: 'mixed'; clear: boolean }

/**
 * Whether a typed preview address can be shown where this page is opened,
 * and so whether it is kept. Only the browser knows whether the page is
 * HTTPS, so the server cannot say it; the preview decides the same way
 * (lib/embed.ts), so an address kept here is one the preview can load.
 */
export function previewUrlSave(app: HomeApp, url: string, pageHostname: string, secure: boolean, pageOrigin?: string): PreviewUrlSave {
  if (previewMixed({ ...app, preview_url: url }, pageHostname, secure, pageOrigin)) return { kind: 'mixed', clear: url === (app.preview_url ?? '') }
  if (url === (app.preview_url ?? '')) return { kind: 'unchanged' }
  return { kind: 'store', url }
}

/**
 * How a write of the preview settings came out: saved; refused, because the
 * page will not be framed — the section says so under the field itself; or
 * failed, which the page toasts.
 */
export type PreviewSave = 'saved' | 'refused' | 'failed'

/** The write that saves both settings. */
export function previewPatch(url: string, orientation: PreviewOrientation): AppMetaPatch {
  return { preview_url: url, preview_orientation: orientation }
}

/**
 * The address the app's page is previewed from: the app's own preview
 * address, else the one a click opens it at. Null when there is none.
 */
export function previewAddress(app: HomeApp, pageHostname: string, secure: boolean, pageOrigin?: string): string | null {
  const own = (app.preview_url ?? '').trim()
  if (own !== '') return own
  const target = resolveOpenTarget(app, pageHostname, secure, pageOrigin)
  return 'url' in target ? target.url : null
}

/**
 * The address a region of the app's page is declared with, before it is
 * framed: the app's own preview address, else the address the app lives at
 * on its machine — the one form of it that every device can recognise and
 * take to its own way of reaching the app (lib/embed.ts). The server keeps
 * only the origin of it for a link it recognised as this machine's address,
 * so the path of the link's own address is carried onto it; an address that
 * names a page of its own is used as it is. An app that is only known by
 * where a click opens it is declared with that. Null when there is no
 * address to frame.
 */
export function regionAddress(app: HomeApp, pageHostname: string, secure: boolean, pageOrigin?: string): string | null {
  const own = (app.preview_url ?? '').trim()
  if (own !== '') return own
  const local = (app.local_url ?? '').trim()
  if (local === '' || !validLinkUrl(local)) return previewAddress(app, pageHostname, secure, pageOrigin)
  const base = new URL(local)
  if (base.pathname !== '/' || base.search !== '' || base.hash !== '') return local
  return withLinkPath(base, app.url) ?? local
}

/** The link's own address, with its origin taken off; null when it is no address or names the root. */
function withLinkPath(base: URL, link: string | undefined): string | null {
  const tail = urlTail(link)
  return tail === null || tail === '/' ? null : new URL(tail, base.origin).href
}

/** Path, query and fragment of an address; null when it is not an http(s) address. */
function urlTail(url: string | undefined): string | null {
  const t = (url ?? '').trim()
  if (t === '' || !validLinkUrl(t)) return null
  const u = new URL(t)
  return `${u.pathname}${u.search}${u.hash}`
}

/**
 * Resolves the declared page URL for the region picker.
 * UI-created region widgets (`region-*`) track the app's current `regionAddress`
 * whenever `url` is a valid `http(s)` address, so stale stored URLs are
 * replaced on re-frame instead of keeping an outdated address.
 */
export function pickerDeclaredUrl(region: Pick<WidgetDecl, 'name' | 'embed'> | null, url: string): string {
  const stored = (region?.embed?.url ?? '').trim()
  const current = url.trim()
  if (stored === '') return current
  if (current === '' || !validLinkUrl(current)) return stored
  if (region?.name.startsWith('region-')) return current
  return stored
}
