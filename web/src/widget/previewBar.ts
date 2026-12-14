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

export const PREVIEW_BAR_PADDING_X = 24
export const PREVIEW_TITLE_RESERVE_MAX = 168
export const PREVIEW_AGENT_GAP = 6
export const PREVIEW_CONTROLS_GAP = 8
export const PREVIEW_SEP_WIDTH = 17
export const PREVIEW_FIT_BUFFER = 4
export const PREVIEW_AGENT_BTN_MIN = 32
export const PREVIEW_AGENT_BTN_MAX = 112
export const PREVIEW_AGENT_BTN_MAX_NARROW = 88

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
 * Fallback width estimate for Hearth's built-in preview bar buttons when they
 * are currently collapsed and cannot be measured directly from the DOM.
 */
export function estimateSysActionsWidth(phone: boolean, full: boolean): number {
  if (!phone && !full) return 394
  if (!phone && full) return 338
  if (phone && !full) return 184
  return 128
}

/**
 * Decides whether Hearth's built-in preview bar buttons should collapse into
 * the overflow `⋯` menu to make room for agent-provided preview actions.
 */
export function shouldCollapseBuiltins(input: {
  availableWidth: number
  narrow: boolean
  titleWidth: number
  agentWidth: number
  sysWidth: number
}): boolean {
  if (input.agentWidth <= 0) return false
  const sep = PREVIEW_SEP_WIDTH
  if (input.narrow) {
    const needed = input.agentWidth + sep + input.sysWidth + PREVIEW_FIT_BUFFER
    return needed > input.availableWidth
  }
  const titleReserve = input.titleWidth > 0 ? Math.min(input.titleWidth, PREVIEW_TITLE_RESERVE_MAX) : 140
  const needed = titleReserve + PREVIEW_CONTROLS_GAP + input.agentWidth + sep + input.sysWidth + PREVIEW_FIT_BUFFER
  return needed > input.availableWidth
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
