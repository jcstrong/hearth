import { MAX_PREVIEW_ASPECT, MIN_PREVIEW_ASPECT } from '../lib/widget'

export interface PreviewBarAction {
  id: string
  label: string
  active: boolean
  disabled: boolean
  title?: string
}

export const MAX_PREVIEW_ACTIONS = 4
export const MAX_PREVIEW_ACTION_ID = 40
export const MAX_PREVIEW_ACTION_LABEL = 12
export const MAX_PREVIEW_ACTION_TITLE = 60

function truncateCodePoints(text: string, max: number, ellipsis: boolean): { value: string; truncated: boolean } {
  const cps = Array.from(text)
  if (cps.length <= max) return { value: text, truncated: false }
  if (ellipsis && max > 1) return { value: `${cps.slice(0, max - 1).join('')}…`, truncated: true }
  return { value: cps.slice(0, max).join(''), truncated: true }
}

/**
 * Parses and validates a `hearth:preview-actions` message from an embedded preview page.
 * Returns null if the message is not a valid preview-actions payload.
 */
export function parsePreviewActionsMessage(data: unknown): PreviewBarAction[] | null {
  if (typeof data !== 'object' || data === null) return null
  const msg = data as Record<string, unknown>
  if (msg.type !== 'hearth:preview-actions' || !Array.isArray(msg.actions)) return null

  const seen = new Set<string>()
  const out: PreviewBarAction[] = []

  for (const raw of msg.actions) {
    if (typeof raw !== 'object' || raw === null) continue
    const item = raw as Record<string, unknown>
    if (typeof item.id !== 'string' || typeof item.label !== 'string') continue

    const id = item.id.trim()
    if (id === '' || id.length > MAX_PREVIEW_ACTION_ID || seen.has(id)) continue

    const rawLabel = item.label.replace(/\s+/g, ' ').trim()
    if (rawLabel === '') continue

    const labelRes = truncateCodePoints(rawLabel, MAX_PREVIEW_ACTION_LABEL, true)

    let title: string | undefined
    if (typeof item.title === 'string') {
      const cleanTitle = item.title.replace(/\s+/g, ' ').trim()
      if (cleanTitle !== '') {
        title = truncateCodePoints(cleanTitle, MAX_PREVIEW_ACTION_TITLE, false).value
      }
    }
    if (title === undefined && labelRes.truncated) {
      title = truncateCodePoints(rawLabel, MAX_PREVIEW_ACTION_TITLE, false).value
    }

    seen.add(id)
    out.push({
      id,
      label: labelRes.value,
      active: item.active === true,
      disabled: item.disabled === true,
      ...(title !== undefined ? { title } : null),
    })

    if (out.length >= MAX_PREVIEW_ACTIONS) break
  }

  return out
}

/**
 * Computes fixed viewport coordinates (right/bottom) for the collapsed built-in
 * actions dropdown anchored above the `⋯` trigger button.
 */
export function computeMoreMenuPosition(
  triggerRect: { right: number; top: number },
  viewport: { width: number; height: number },
): { right: number; bottom: number } {
  return {
    right: Math.max(8, Math.round(viewport.width - triggerRect.right)),
    bottom: Math.max(8, Math.round(viewport.height - triggerRect.top + 6)),
  }
}

export interface PreviewAspectMessage {
  aspect: number | null
}

export const PREVIEW_ASPECT_HOLD_KNOWN_MS = 450
export const PREVIEW_ASPECT_HOLD_HOSTED_MS = 140

export interface PreviewOpenHoldOptions {
  full: boolean
  hasNotice: boolean
  hasPage: boolean
  isHostedSelfW: boolean
  knownDynamic: boolean
}

/**
 * How long EmbedPreview should wait for an initial `hearth:preview-aspect`
 * message before starting the opening morph animation, so dynamic-aspect
 * previews open directly at their content ratio instead of expanding wide first.
 */
export function previewOpenHoldMs(opts: PreviewOpenHoldOptions): number {
  if (opts.full || opts.hasNotice || !opts.hasPage) return 0
  if (opts.knownDynamic) return PREVIEW_ASPECT_HOLD_KNOWN_MS
  if (opts.isHostedSelfW) return PREVIEW_ASPECT_HOLD_HOSTED_MS
  return 0
}

const ASPECT_PAIR_RE = /^\s*(\d+(?:\.\d+)?)\s*[:/]\s*(\d+(?:\.\d+)?)\s*$/
const ASPECT_NUM_RE = /^\s*(\d+(?:\.\d+)?)\s*$/

const clampAspect = (ratio: number): number => Math.min(MAX_PREVIEW_ASPECT, Math.max(MIN_PREVIEW_ASPECT, ratio))

/**
 * Parses and validates a `hearth:preview-aspect` message from an embedded preview page.
 * Returns null if the message is not a valid preview-aspect payload.
 */
export function parsePreviewAspectMessage(data: unknown): PreviewAspectMessage | null {
  if (typeof data !== 'object' || data === null) return null
  const msg = data as Record<string, unknown>
  if (msg.type !== 'hearth:preview-aspect') return null

  const ratio = msg.ratio
  if (ratio === null || ratio === '' || ratio === 'auto' || ratio === 0) {
    return { aspect: null }
  }
  if (typeof ratio === 'number') {
    if (!Number.isFinite(ratio) || ratio <= 0) return null
    return { aspect: clampAspect(ratio) }
  }
  if (typeof ratio === 'string') {
    const pair = ASPECT_PAIR_RE.exec(ratio)
    if (pair) {
      const w = Number(pair[1])
      const h = Number(pair[2])
      if (Number.isFinite(w) && Number.isFinite(h) && w > 0 && h > 0) {
        return { aspect: clampAspect(w / h) }
      }
      return null
    }
    const single = ASPECT_NUM_RE.exec(ratio)
    if (single) {
      const n = Number(single[1])
      if (Number.isFinite(n) && n > 0) return { aspect: clampAspect(n) }
    }
    return null
  }
  if (ratio === undefined && typeof msg.width === 'number' && typeof msg.height === 'number') {
    if (Number.isFinite(msg.width) && Number.isFinite(msg.height) && msg.width > 0 && msg.height > 0) {
      return { aspect: clampAspect(msg.width / msg.height) }
    }
  }
  return null
}
