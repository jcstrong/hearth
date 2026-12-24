import { t } from '../i18n'
import { resolveMode as resolveThemeMode } from '../design/theme'
import { agoText, cropFor } from './crop'
import { resolveEmbed, type AppAddresses, type EmbedTarget } from './embed'
import { resolveOpenTarget } from './open'
import type {
  Device,
  HomeApp,
  Mode,
  Orientation,
  PreviewOrientation,
  PreviewState,
  Size,
  WidgetCrop,
  WidgetDecl,
  WidgetSize,
} from './types'

// Pure helpers for app widget region pages. Rendering is in
// src/widget/ (A6); this file only decides which page and which address.

/**
 * Whether a declaration serves `size`, one of the sizes a card has. A page an
 * agent hosted for the preview alone has none, so it serves none of them and
 * is skipped wherever the board looks for the page of a size; it is found by
 * its address alone (preview_url). Its sizes may also be null — a server that
 * stores an empty list as null sends that — so they are never read without
 * asking here: the board once read null as a list, threw, and went blank.
 */
export const servesSize = (decl: Pick<WidgetDecl, 'sizes'>, size: WidgetSize): boolean =>
  Array.isArray(decl.sizes) && decl.sizes.includes(size)

/** Whether a declaration names no size: an empty list, or none at all (the null an older server sends). */
const declaresNoSize = (decl: Pick<WidgetDecl, 'sizes'>): boolean => !Array.isArray(decl.sizes) || decl.sizes.length === 0

/**
 * A page an agent hosted for the preview alone (widget_set with as_preview):
 * it declares no size, so no card shows it; the preview popup loads it by the
 * app's preview address. Only a page Hearth hosts may be declared without a
 * size, so any declaration without one is such a page.
 */
export const isPreviewPage = (decl: Pick<WidgetDecl, 'source' | 'sizes'>): boolean => (decl.source ?? 'page') === 'page' && declaresNoSize(decl)

/** The declaration that serves `size`: null for icon, else the first whose sizes include it. */
export function widgetFor(app: Pick<HomeApp, 'widgets'>, size: Size): WidgetDecl | null {
  if (size === 'icon') return null
  return app.widgets.find((w) => servesSize(w, size)) ?? null
}

const LARGEST_FIRST: WidgetSize[] = ['xl', 'l', 'm', 's']

/** The largest declared size, trying xl (not on a phone), l, m, s in turn; null when there is none. */
export function largestWidget(
  app: Pick<HomeApp, 'widgets'>,
  phone: boolean,
): { decl: WidgetDecl; size: WidgetSize } | null {
  for (const size of LARGEST_FIRST) {
    if (phone && size === 'xl') continue
    const decl = widgetFor(app, size)
    if (decl) return { decl, size }
  }
  return null
}

/** The theme's mode param as the look a page renders in; system follows prefers-color-scheme between light and dark. */
export function resolveMode(param: Mode | 'system', prefersDark: boolean): Mode {
  return resolveThemeMode(param, prefersDark)
}

/**
 * The iframe address: /w/<app_id>/<name>?size=&device=&mode=&v=<theme version>,
 * plus &r=<tick> once a timed refresh has happened (tick > 0), and &ctx=preview
 * when rendered inside the interactive preview dialog.
 */
export function frameSrc(
  appId: string,
  name: string,
  size: WidgetSize,
  device: Device,
  mode: Mode,
  themeVersion: number,
  tick: number,
  ctx?: 'preview',
  lang?: string,
): string {
  const q = new URLSearchParams({ size, device, mode, v: String(themeVersion) })
  if (tick > 0) q.set('r', String(tick))
  if (ctx === 'preview') q.set('ctx', 'preview')
  if (lang) q.set('lang', lang)
  return `/w/${encodeURIComponent(appId)}/${encodeURIComponent(name)}?${q.toString()}`
}

/**
 * What the frame actually loads, and what a skeleton reset must key on: the
 * srcdoc string when the mock provides one, the address otherwise. A refresh
 * tick exists only in the address, so in mock mode it changes no key — the
 * srcdoc is deterministic and no load event would ever clear the skeleton.
 */
export function frameReloadKey(srcDoc: string | undefined, src: string): string {
  return srcDoc ?? src
}

// ---- what a block shows ----

/** Whether a declaration is a page region: a crop of a page that is someone else's. One from before declarations had a source is a page of the app's own. */
export const isEmbed = (decl: Pick<WidgetDecl, 'source'>): boolean => (decl.source ?? 'page') === 'embed'

/** The size a block is drawn at: an xl block is an l block on a phone. */
const drawnAs = (size: Size, phone: boolean): Size => (phone && size === 'xl' ? 'l' : size)

export type BlockContent =
  | {
      kind: 'embed'
      decl: WidgetDecl
      /** The size the block is drawn at: l for an xl block on a phone. */
      size: WidgetSize
      crop: WidgetCrop
    }
  | { kind: 'page'; decl: WidgetDecl; size: WidgetSize }

/**
 * What a block of `app` in `size` shows, or null when it shows the enlarged
 * logo instead. A page region is shown only where it has a crop to show — a
 * size without one shows the logo, like a size without a widget — and never
 * when it is for the preview alone. On a phone an xl block is an l block and
 * shows the l selection.
 */
export function blockContent(app: Pick<HomeApp, 'widgets'>, size: Size, phone: boolean): BlockContent | null {
  if (size === 'icon') return null
  const decl = widgetFor(app, size)
  if (!decl) return null
  if (!isEmbed(decl)) return { kind: 'page', decl, size }
  if (decl.embed?.preview_only === true) return null
  const drawn = drawnAs(size, phone) as WidgetSize
  const crop = cropFor(decl.embed, drawn)
  return crop ? { kind: 'embed', decl, size: drawn, crop } : null
}

// ---- the interactive preview ----

export type PreviewOf =
  /** The app's whole page, to click and scroll in. */
  | { kind: 'embed' }
  /** The app's largest widget page, magnified. */
  | { kind: 'widget'; decl: WidgetDecl; size: WidgetSize }
  /** The app card: the app has no widget. */
  | { kind: 'card' }

/**
 * What the preview of an app shows. Only an app with its own preview address
 * (`preview_url`) is previewed as an interactive page; otherwise it shows the
 * largest page/template widget of the app's own (never an embed crop region),
 * or falls back to the app card.
 */
export function previewOf(app: Pick<HomeApp, 'widgets' | 'preview_url'>, phone: boolean): PreviewOf {
  if ((app.preview_url ?? '').trim() !== '') return { kind: 'embed' }
  const hit = largestWidget({ widgets: app.widgets.filter((w) => !isEmbed(w)) }, phone)
  return hit ? { kind: 'widget', decl: hit.decl, size: hit.size } : { kind: 'card' }
}

const WIDGET_NAME_RE = /^[a-z0-9][a-z0-9-]{0,31}$/

/**
 * The preview state an agent reads (app_context.preview): the rule of
 * previewOf in words, by the desktop's sizes, with where the page is loaded
 * from and the pages hosted for the preview alone. The server's
 * previewStateOf (internal/service/preview.go) is this, and the mock answers
 * app_context with it; the real front end only previews.
 */
export function previewStateOf(app: Pick<HomeApp, 'id' | 'widgets' | 'preview_url' | 'preview_orientation'>): PreviewState {
  const state: PreviewState = { source: 'default', orientation: app.preview_orientation ?? 'auto', shows: 'card', hosted_pages: [] }
  const declared = new Set<string>()
  for (const w of app.widgets) {
    declared.add(w.name)
    if (isPreviewPage(w)) state.hosted_pages.push(w.name)
  }
  const url = (app.preview_url ?? '').trim()
  if (url !== '') {
    state.url = url
    state.shows = 'page'
    state.source = 'external'
    if (url.startsWith('/w/')) {
      // A write only stores /w/<app id>/<name>; another shape is a hosted page that is gone.
      state.source = 'hosted'
      const [id, ...rest] = url.slice(3).split('/')
      const name = rest.join('/')
      if (id === app.id && rest.length === 1 && WIDGET_NAME_RE.test(name)) state.widget = name
      if (!state.widget || !declared.has(state.widget)) state.missing = true
    }
    return state
  }
  const hit = largestWidget({ widgets: app.widgets.filter((w) => !isEmbed(w)) }, false)
  if (hit) {
    state.shows = 'widget'
    state.shown_widget = hit.decl.name
  }
  return state
}

/** The addresses that decide where a preview page is loaded from. */
export type PreviewApp = AppAddresses & Pick<HomeApp, 'preview_url'>

/**
 * Where the page of a preview is loaded from: the app's own preview address;
 * else a link's own address, which keeps its path — the server keeps only the
 * origin of where a link on this machine lives, so the address a click opens
 * it at is the root of its access port; else that address (for an app that is
 * not a link). Then taken where this device reaches it, like any embedded page
 * (lib/embed.ts). Null when the app has no address this page can open.
 */
export function previewTarget(app: PreviewApp, pageHostname: string, secure: boolean, pageOrigin?: string): EmbedTarget | null {
  let base = (app.preview_url ?? '').trim()
  if (base === '') {
    if (app.kind === 'link' && app.url) {
      base = app.url
    } else {
      const open = resolveOpenTarget(app, pageHostname, secure, pageOrigin)
      if (!('url' in open)) return null
      base = open.url
    }
  }
  return resolveEmbed(app, base, pageHostname, secure, undefined, pageOrigin)
}

/**
 * Whether the app's own preview address is an HTTP page inside an HTTPS one
 * (lib/embed.ts mixed content): the browser does not load it, so the preview
 * cannot show that page (「HTTP 页面被拦截」). False without a preview address —
 * what the preview shows then is not a framed page.
 */
export function previewMixed(app: PreviewApp, pageHostname: string, secure: boolean, pageOrigin?: string): boolean {
  return (app.preview_url ?? '').trim() !== '' && previewTarget(app, pageHostname, secure, pageOrigin)?.kind === 'mixed'
}

/**
 * The page region whose page the preview shows — the one the server's look at
 * a page (the embed check of a widget) says something about it. It is the
 * first region that is loaded from the same origin as the preview's page;
 * null when no region is (the preview address leads somewhere else), and
 * then nothing is known about the page beforehand.
 */
export function previewWidget(
  app: PreviewApp & Pick<HomeApp, 'widgets'>,
  target: EmbedTarget | null,
  pageHostname: string,
  secure: boolean,
  pageOrigin?: string,
): WidgetDecl | null {
  if (target === null || target.kind !== 'url') return null
  const origin = originOf(target.url)
  return (
    app.widgets.find((w) => {
      if (!isEmbed(w) || !w.embed) return false
      const where = resolveEmbed(app, w.embed.url, pageHostname, secure, w.embed.remote_url, pageOrigin)
      return where.kind === 'url' && originOf(where.url) === origin
    }) ?? null
  )
}

function originOf(url: string): string | null {
  try {
    return new URL(url).origin
  } catch {
    return null
  }
}

export type Aspect = 'portrait' | 'landscape'

/** How the preview is shaped: as the app says, or — on auto — the way the screen is held. */
export function previewAspect(setting: PreviewOrientation | undefined, screen: Orientation): Aspect {
  return setting === 'portrait' || setting === 'landscape' ? setting : screen
}

/** A rectangle on the viewport. */
export interface Place {
  left: number
  top: number
  width: number
  height: number
}

/** The room a phone leaves for the preview: the home screen's, without the column of shortcut buttons. */
export interface PhoneRoom {
  /** What the scrim may cover: the home screen's width, the column left alone. */
  scrim: Place
  /** The home screen's content: where the preview goes. */
  box: Place
}

export interface PopupShape {
  /** Where the preview goes. */
  box: Place
  /** Where the scrim goes. */
  scrim: Place
  /** Height of the bar under the page. */
  bar: number
  /** The bar wraps onto two rows: the name above, the buttons below. */
  narrow: boolean
  /** The preview fills a phone's screen: square, without a shadow. */
  full: boolean
}

/** Height of the bar under the page; 72 where it wraps onto two rows. */
export const PREVIEW_BAR = 48
export const PREVIEW_BAR_NARROW = 72
/** Below this width the bar wraps. */
export const PREVIEW_NARROW = 520
/** Safe host bounds for an embedded preview's requested content aspect ratio (width / height). */
export const MIN_PREVIEW_ASPECT = 0.5
export const MAX_PREVIEW_ASPECT = 2.4
/** Width of the portrait and the landscape shape, and how tall their page is at most. */
export const PREVIEW_SHAPE = { portrait: { width: 420, page: 712 }, landscape: { width: 1160, page: 720 } } as const
/** What is left around the preview on a desktop: 32 on either side, 48 above and below. */
const DESKTOP_MARGIN = 64
const DESKTOP_MARGIN_V = 96
const EXPANDED_MARGIN = 48
const EXPANDED_MARGIN_V = 48

const PREVIEW_EXPANDED_KEY = 'hearth.preview.expanded.v1'
const PREVIEW_DYNAMIC_ASPECT_KEY = 'hearth.preview.dynamicAspect.v1'

const clamp = (v: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, v))

function fitAspect(ratio: number, maxW: number, maxPage: number): { width: number; page: number } {
  const safeMaxW = Math.max(240, maxW)
  const safeMaxPage = Math.max(120, maxPage)
  let width: number
  let page: number
  if (safeMaxW / safeMaxPage >= ratio) {
    page = safeMaxPage
    width = Math.round(page * ratio)
  } else {
    width = safeMaxW
    page = Math.round(width / ratio)
  }
  const minW = Math.min(safeMaxW, 280)
  const minPage = Math.min(safeMaxPage, 160)
  return {
    width: clamp(width, minW, safeMaxW),
    page: clamp(page, minPage, safeMaxPage),
  }
}

function readIdSet(key: string): string[] {
  if (typeof localStorage === 'undefined') return []
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return []
    const parsed: unknown = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed.filter((v): v is string => typeof v === 'string') : []
  } catch {
    return []
  }
}

function writeIdSet(key: string, appId: string, active: boolean): void {
  if (typeof localStorage === 'undefined') return
  try {
    const next = new Set(readIdSet(key))
    if (active) next.add(appId)
    else next.delete(appId)
    if (next.size === 0) localStorage.removeItem(key)
    else localStorage.setItem(key, JSON.stringify([...next]))
  } catch {
    // Ignore storage errors (private mode / quota).
  }
}

/** Whether the user last left this app's desktop preview expanded. */
export function readPreviewExpanded(appId: string): boolean {
  return readIdSet(PREVIEW_EXPANDED_KEY).includes(appId)
}

/** Remember or clear this app's desktop preview expanded state in localStorage. */
export function writePreviewExpanded(appId: string, expanded: boolean): void {
  writeIdSet(PREVIEW_EXPANDED_KEY, appId, expanded)
}

/** Whether this app's embedded preview has previously reported a dynamic content aspect ratio. */
export function readPreviewDynamicAspect(appId: string): boolean {
  return readIdSet(PREVIEW_DYNAMIC_ASPECT_KEY).includes(appId)
}

/** Remember or clear whether this app's embedded preview uses dynamic content aspect ratios. */
export function writePreviewDynamicAspect(appId: string, dynamic: boolean): void {
  writeIdSet(PREVIEW_DYNAMIC_ASPECT_KEY, appId, dynamic)
}

/**
 * Where the preview goes and how it is shaped. On a phone (`room`) it fills
 * the home screen's content, and the scrim stays off the column of shortcut
 * buttons and the side the cut-out is on. Else it stands in the middle of the
 * viewport: tall and narrow for a portrait page, wide and low for a landscape
 * one, leaving a margin (or expanded near-fullscreen when `expanded` is true).
 * The bar wraps when the preview is too narrow for it.
 */
export function popupShape(
  aspect: Aspect,
  viewport: { width: number; height: number },
  room: PhoneRoom | null,
  expanded = false,
  contentAspect: number | null = null,
): PopupShape {
  if (room) {
    const narrow = room.box.width < PREVIEW_NARROW
    return { box: room.box, scrim: room.scrim, bar: narrow ? PREVIEW_BAR_NARROW : PREVIEW_BAR, narrow, full: true }
  }
  if (contentAspect !== null && Number.isFinite(contentAspect) && contentAspect > 0) {
    const ratio = clamp(contentAspect, MIN_PREVIEW_ASPECT, MAX_PREVIEW_ASPECT)
    const maxW = expanded
      ? Math.min(viewport.width, Math.max(240, viewport.width - EXPANDED_MARGIN))
      : Math.min(PREVIEW_SHAPE.landscape.width, Math.max(240, viewport.width - DESKTOP_MARGIN))
    const maxPageFor = (bar: number): number =>
      expanded
        ? Math.max(120, viewport.height - EXPANDED_MARGIN_V - bar)
        : Math.max(120, Math.min(PREVIEW_SHAPE.landscape.page, viewport.height - DESKTOP_MARGIN_V - bar))
    let fit = fitAspect(ratio, maxW, maxPageFor(PREVIEW_BAR))
    const narrow = fit.width < PREVIEW_NARROW
    const bar = narrow ? PREVIEW_BAR_NARROW : PREVIEW_BAR
    if (narrow) {
      fit = fitAspect(ratio, maxW, maxPageFor(PREVIEW_BAR_NARROW))
    }
    return {
      box: {
        left: Math.round((viewport.width - fit.width) / 2),
        top: Math.round((viewport.height - fit.page - bar) / 2),
        width: fit.width,
        height: fit.page + bar,
      },
      scrim: { left: 0, top: 0, width: viewport.width, height: viewport.height },
      bar,
      narrow,
      full: false,
    }
  }
  if (expanded) {
    const width = Math.min(viewport.width, Math.max(240, viewport.width - EXPANDED_MARGIN))
    const narrow = width < PREVIEW_NARROW
    const bar = narrow ? PREVIEW_BAR_NARROW : PREVIEW_BAR
    const page = Math.max(120, viewport.height - EXPANDED_MARGIN_V - bar)
    return {
      box: {
        left: Math.round((viewport.width - width) / 2),
        top: Math.round((viewport.height - page - bar) / 2),
        width,
        height: page + bar,
      },
      scrim: { left: 0, top: 0, width: viewport.width, height: viewport.height },
      bar,
      narrow,
      full: false,
    }
  }
  const form = PREVIEW_SHAPE[aspect]
  const width = Math.min(form.width, viewport.width - DESKTOP_MARGIN)
  const page = clamp(Math.min(form.page, viewport.height - DESKTOP_MARGIN_V - PREVIEW_BAR), 120, form.page)
  const narrow = width < PREVIEW_NARROW
  const bar = narrow ? PREVIEW_BAR_NARROW : PREVIEW_BAR
  return {
    box: {
      left: Math.round((viewport.width - width) / 2),
      top: Math.round((viewport.height - page - bar) / 2),
      width,
      height: page + bar,
    },
    scrim: { left: 0, top: 0, width: viewport.width, height: viewport.height },
    bar,
    narrow,
    full: false,
  }
}

// ---- what the strip under a page says ----

/** How the page of a frame stands: still loading, shown, or not to be had. */
export type FrameSituation = 'loading' | 'ok' | 'failed'

/**
 * What the strip says of the time. While loading it says so; when the page
 * cannot be had it says when it last could, or that it never did.
 */
export function stripTime(situation: FrameSituation, loadedAt: number | undefined, now: number): string {
  if (situation === 'loading') return t('common.loading')
  if (situation === 'failed') return loadedAt === undefined ? t('widget.stripFailed') : t('widget.stripLastOk', { ago: agoText(loadedAt, now) })
  return agoText(loadedAt, now)
}

/** The app's mark in a strip: its emoji, else its first letter. */
export function appMark(app: Pick<HomeApp, 'name' | 'icon'>): string {
  return app.icon.type === 'emoji' && app.icon.emoji ? app.icon.emoji : [...app.name][0]
}

/**
 * Whether this page is served over HTTPS, which decides whether an HTTP
 * target is mixed content. The mock can say so itself (`__hearthMock.https`):
 * its dev server is plain HTTP, and that is the only way to see the case there.
 */
export function pageSecure(): boolean {
  if (typeof window === 'undefined') return false
  const said = window.__hearthMock?.secure
  return said === undefined ? window.location.protocol === 'https:' : said
}
