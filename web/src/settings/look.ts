import { t } from '../i18n'
import type { ThemeParams } from '../lib/types'

// Names of the look's settings as the appearance panel and the general page
// show them. Pure; the values are what travels on the wire.

/** The mode choices, in the order they are offered. Night is among the forced looks: it is picked by hand, "system" never turns into it. */
export const MODES: { value: ThemeParams['mode']; label: string }[] = [
  { value: 'system', get label() { return t('look.mode.system') } },
  { value: 'light', get label() { return t('look.mode.light') } },
  { value: 'dark', get label() { return t('look.mode.dark') } },
  { value: 'night', get label() { return t('look.mode.night') } },
]
export const CARDS: { value: ThemeParams['card']; label: string }[] = [
  { value: 'tonal', get label() { return t('look.card.tonal') } },
  { value: 'raised', get label() { return t('look.card.raised') } },
  { value: 'outline', get label() { return t('look.card.outline') } },
]
export const ICONS: { value: ThemeParams['icons']; label: string }[] = [
  { value: 'color', get label() { return t('look.icon.color') } },
  { value: 'mono', get label() { return t('look.icon.mono') } },
]
export const FLOWS: { value: ThemeParams['flow']; label: string }[] = [
  { value: 'horizontal', get label() { return t('look.flow.horizontal') } },
  { value: 'vertical', get label() { return t('look.flow.vertical') } },
]
export const BAND_ROWS_OPTIONS: { value: number; label: string }[] = [
  { value: 0, get label() { return t('look.bandRows.auto') } },
  { value: 4, get label() { return t('look.bandRows.n', { count: 4 }) } },
  { value: 5, get label() { return t('look.bandRows.n', { count: 5 }) } },
  { value: 6, get label() { return t('look.bandRows.n', { count: 6 }) } },
  { value: 7, get label() { return t('look.bandRows.n', { count: 7 }) } },
  { value: 8, get label() { return t('look.bandRows.n', { count: 8 }) } },
]

/** Said under the mode buttons: night does not follow anything. */
export const NIGHT_HINT = '夜间是纯黑画布，手动选择，不随系统切换。'
export const nightHint = (): string => t('look.nightHint')

export function modeLabel(mode: ThemeParams['mode']): string {
  return MODES.find((m) => m.value === mode)?.label ?? mode
}
export function cardLabel(card: ThemeParams['card']): string {
  return CARDS.find((c) => c.value === card)?.label ?? card
}

/** The neutral's name: the palette's, or「随方案」for auto. */
export function neutralLabel(id: string, names: Readonly<Record<string, string>>): string {
  return id === 'auto' ? t('appearance.neutralAuto') : (names[id] ?? id)
}

/**
 * The one line under "外观" on the general page: 配色 · 卡片形态 · 圆角 · 间距,
 * e.g. "纸墨 · 色阶 · 圆角 12 · 间距 12".
 */
export function lookSummary(p: ThemeParams, schemeName: string): string {
  return t('look.summary', { scheme: schemeName, card: cardLabel(p.card), radius: p.radius, gap: p.gap })
}
