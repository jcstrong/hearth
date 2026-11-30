import type { ThemeParams } from '../lib/types'

// Names of the look's settings as the appearance panel and the general page
// show them. Pure; the values are what travels on the wire.

/** The mode choices, in the order they are offered. Night is among the forced looks: it is picked by hand, "system" never turns into it. */
export const MODES: { value: ThemeParams['mode']; label: string }[] = [
  { value: 'system', label: '跟随系统' },
  { value: 'light', label: '亮色' },
  { value: 'dark', label: '暗色' },
  { value: 'night', label: '夜间' },
]
export const CARDS: { value: ThemeParams['card']; label: string }[] = [
  { value: 'tonal', label: '色阶' },
  { value: 'raised', label: '浮起' },
  { value: 'outline', label: '描边' },
]
export const ICONS: { value: ThemeParams['icons']; label: string }[] = [
  { value: 'color', label: '原色' },
  { value: 'mono', label: '单色' },
]
export const FLOWS: { value: ThemeParams['flow']; label: string }[] = [
  { value: 'horizontal', label: '横向滚动' },
  { value: 'vertical', label: '纵向滚动' },
]
export const BAND_ROWS_OPTIONS: { value: number; label: string }[] = [
  { value: 0, label: '自适应' },
  { value: 4, label: '4 行' },
  { value: 5, label: '5 行' },
  { value: 6, label: '6 行' },
  { value: 7, label: '7 行' },
  { value: 8, label: '8 行' },
]

/** Said under the mode buttons: night does not follow anything. */
export const NIGHT_HINT = '夜间是纯黑画布，手动选择，不随系统切换。'

export function modeLabel(mode: ThemeParams['mode']): string {
  return MODES.find((m) => m.value === mode)?.label ?? mode
}
export function cardLabel(card: ThemeParams['card']): string {
  return CARDS.find((c) => c.value === card)?.label ?? card
}

/** The neutral's name: the palette's, or「随方案」for auto. */
export function neutralLabel(id: string, names: Readonly<Record<string, string>>): string {
  return id === 'auto' ? '随方案' : (names[id] ?? id)
}

/**
 * The one line under "外观" on the general page: 配色 · 卡片形态 · 圆角 · 间距,
 * e.g. "纸墨 · 色阶 · 圆角 12 · 间距 12".
 */
export function lookSummary(p: ThemeParams, schemeName: string): string {
  return `${schemeName} · ${cardLabel(p.card)} · 圆角 ${p.radius} · 间距 ${p.gap}`
}
