import type { DeviceClass, WidgetReportInput, WidgetSize } from '../lib/types'

export const REPORT_THROTTLE_MS = 60_000

export interface ReportGateState {
  roundFirstSent: boolean
  lastSent: WidgetReportInput | null
}

export type ReportGateDecision =
  | { action: 'send'; next: ReportGateState }
  | { action: 'defer'; delayMs: number }
  | { action: 'drop' }

export function initialGateState(): ReportGateState {
  return { roundFirstSent: false, lastSent: null }
}

export function sameReportValues(a: WidgetReportInput | null, b: WidgetReportInput): boolean {
  if (a === null) return false
  return (
    a.size === b.size &&
    a.device === b.device &&
    a.overflow_x === b.overflow_x &&
    a.overflow_y === b.overflow_y &&
    a.empty === b.empty
  )
}

export function isReportIssue(r: WidgetReportInput | null): boolean {
  if (r === null) return false
  return r.empty || r.overflow_x > 0 || r.overflow_y > 0
}

/**
 * Decides whether a parsed widget report should be sent right away, deferred
 * until the 60s per-widget throttle window expires, or dropped because its
 * measured values match the last sent report of this reload round.
 *
 * A recovery from an issue (e.g. initial skeleton `empty: true` settling into
 * rendered content `empty: false`) bypasses the throttle so stale false
 * positives are cleared immediately.
 */
export function decideReport(
  state: ReportGateState,
  sample: WidgetReportInput,
  lastWidgetSentAt: number | undefined,
  now: number,
  throttleMs = REPORT_THROTTLE_MS,
): ReportGateDecision {
  if (!state.roundFirstSent) {
    return { action: 'send', next: { roundFirstSent: true, lastSent: sample } }
  }
  if (sameReportValues(state.lastSent, sample)) {
    return { action: 'drop' }
  }
  if (isReportIssue(state.lastSent) && !isReportIssue(sample)) {
    return { action: 'send', next: { roundFirstSent: true, lastSent: sample } }
  }
  const elapsed = lastWidgetSentAt === undefined ? throttleMs : now - lastWidgetSentAt
  if (elapsed < throttleMs) {
    return { action: 'defer', delayMs: throttleMs - elapsed }
  }
  return { action: 'send', next: { roundFirstSent: true, lastSent: sample } }
}

const VALID_DEVICES = new Set<DeviceClass>(['desktop', 'tablet', 'phone'])

/** Resolves the 3-tier device class (`desktop` | `tablet` | `phone`) for reporting. */
export function resolveReportDevice(cls: DeviceClass | undefined, datasetDevice?: string): DeviceClass {
  if (cls && VALID_DEVICES.has(cls)) return cls
  if (datasetDevice && VALID_DEVICES.has(datasetDevice as DeviceClass)) return datasetDevice as DeviceClass
  return 'desktop'
}

/**
 * Validates a `hearth:widget-report` message payload and builds the wire
 * input, or returns null when the message is malformed or `size` is not
 * declared by the widget.
 */
export function parseWidgetReportMessage(
  data: unknown,
  size: WidgetSize,
  declaredSizes: readonly WidgetSize[],
  device: DeviceClass,
  viewport: string,
): WidgetReportInput | null {
  if (typeof data !== 'object' || data === null) return null
  const msg = data as Record<string, unknown>
  if (msg.type !== 'hearth:widget-report') return null
  if (!declaredSizes.includes(size)) return null
  const ox = msg.overflow_x
  const oy = msg.overflow_y
  if (typeof ox !== 'number' || !Number.isFinite(ox) || ox < 0) return null
  if (typeof oy !== 'number' || !Number.isFinite(oy) || oy < 0) return null
  if (typeof msg.empty !== 'boolean') return null
  return {
    size,
    device,
    viewport,
    overflow_x: Math.round(ox),
    overflow_y: Math.round(oy),
    empty: msg.empty,
  }
}

export const widgetReportKey = (appId: string, name: string, size?: WidgetSize): string =>
  size ? `${appId}\0${name}\0${size}` : `${appId}\0${name}`
