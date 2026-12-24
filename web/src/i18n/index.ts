import { useSyncExternalStore } from 'react'
import { en } from './en'
import type { EnabledLocale, Locale, LocaleSetting } from './types'
import { zhCN, type MessageKey } from './zh-CN'

export type { EnabledLocale, Locale, LocaleSetting } from './types'
export type { MessageKey } from './zh-CN'

/** Active locales selectable in the UI. Add 'ja' here once ja.ts is populated. */
export const ENABLED_LOCALES: readonly EnabledLocale[] = ['zh-CN', 'en']

/** Native endonyms for each locale (used in language picker & summaries). */
export const LOCALE_NATIVE_NAMES: Record<Locale, string> = {
  'zh-CN': '简体中文',
  en: 'English',
  ja: '日本語',
}

export const FALLBACK_LOCALE: EnabledLocale = 'en'
export const DEFAULT_TEST_LOCALE: EnabledLocale = 'zh-CN'
export const LOCALE_CACHE_KEY = 'hearth.locale.v1'

const CATALOGS: Record<EnabledLocale, Record<MessageKey, string>> = {
  'zh-CN': zhCN,
  en,
}

export function isEnabledLocale(v: string): v is EnabledLocale {
  return (ENABLED_LOCALES as readonly string[]).includes(v)
}

export function normalizeLocale(tag: string | null | undefined): EnabledLocale | null {
  if (!tag) return null
  const s = tag.trim().replace(/_/g, '-').toLowerCase()
  if (!s || s === '*') return null
  if (s === 'zh' || s.startsWith('zh-')) return 'zh-CN'
  if (s === 'en' || s.startsWith('en-')) return 'en'
  if (s === 'ja' || s.startsWith('ja-')) return isEnabledLocale('ja') ? ('ja' as EnabledLocale) : null
  return null
}

export function normalizeLocaleSetting(v: string | null | undefined): LocaleSetting {
  if (!v) return 'auto'
  const s = v.trim()
  if (!s || s.toLowerCase() === 'auto') return 'auto'
  return normalizeLocale(s) ?? 'auto'
}

export function resolveBrowserLocale(languages?: readonly string[]): EnabledLocale {
  const list =
    languages ??
    (typeof navigator !== 'undefined'
      ? navigator.languages?.length
        ? navigator.languages
        : [navigator.language]
      : [])
  for (const tag of list) {
    const loc = normalizeLocale(tag)
    if (loc) return loc
  }
  return FALLBACK_LOCALE
}

export function resolveLocale(setting?: string | null, browserLangs?: readonly string[]): EnabledLocale {
  const norm = normalizeLocaleSetting(setting)
  if (norm !== 'auto') return norm
  return resolveBrowserLocale(browserLangs)
}

let currentLocale: EnabledLocale = DEFAULT_TEST_LOCALE
let currentSetting: LocaleSetting = 'auto'
let initialized = false
const listeners = new Set<() => void>()

function emit(): void {
  for (const fn of [...listeners]) fn()
}

function applyDocumentLang(loc: EnabledLocale): void {
  if (typeof document !== 'undefined' && document.documentElement) {
    document.documentElement.lang = loc
  }
}

function readCachedSetting(): LocaleSetting {
  if (typeof localStorage === 'undefined') return 'auto'
  try {
    const raw = localStorage.getItem(LOCALE_CACHE_KEY)
    if (!raw) return 'auto'
    const parsed: unknown = JSON.parse(raw)
    if (parsed && typeof parsed === 'object' && 'setting' in parsed) {
      return normalizeLocaleSetting(String((parsed as { setting?: unknown }).setting ?? ''))
    }
  } catch {
    // Ignore storage errors.
  }
  return 'auto'
}

function writeCachedLocale(setting: LocaleSetting, resolved: EnabledLocale): void {
  if (typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(LOCALE_CACHE_KEY, JSON.stringify({ setting, resolved }))
  } catch {
    // Ignore storage errors.
  }
}

/** Called once from main.tsx before rendering <App />. */
export function initLocale(): EnabledLocale {
  initialized = true
  currentSetting = readCachedSetting()
  currentLocale = resolveLocale(currentSetting)
  applyDocumentLang(currentLocale)
  writeCachedLocale(currentSetting, currentLocale)
  return currentLocale
}

export function isLocaleInitialized(): boolean {
  return initialized
}

export function getLocale(): EnabledLocale {
  return currentLocale
}

export function getLocaleSetting(): LocaleSetting {
  return currentSetting
}

/** Explicit setter for tests. */
export function setLocaleForTest(loc: EnabledLocale): void {
  currentLocale = loc
  currentSetting = loc
  emit()
}

/** Reset module state for tests. */
export function resetLocaleForTest(): void {
  initialized = false
  currentSetting = 'auto'
  currentLocale = DEFAULT_TEST_LOCALE
  emit()
}

/** Syncs resolved locale from server settings.locale and notifies subscribers if changed. */
export function syncLocaleFromSettings(setting?: string | null): { changed: boolean; locale: EnabledLocale } {
  const prev = currentLocale
  const nextSetting = normalizeLocaleSetting(setting)
  const nextLocale = resolveLocale(nextSetting)
  currentSetting = nextSetting
  currentLocale = nextLocale
  applyDocumentLang(nextLocale)
  writeCachedLocale(nextSetting, nextLocale)
  const changed = prev !== nextLocale
  if (changed) emit()
  return { changed, locale: nextLocale }
}

export function subscribeLocale(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export function useLocale(): EnabledLocale {
  return useSyncExternalStore(subscribeLocale, getLocale)
}

export function intlLocale(loc: EnabledLocale = currentLocale): string {
  if (loc === 'zh-CN') return 'zh-CN'
  if (loc === 'en') return 'en-US'
  return 'ja-JP'
}

export function t(key: MessageKey, params?: Record<string, string | number>, loc: EnabledLocale = currentLocale): string {
  const tpl = CATALOGS[loc]?.[key] ?? CATALOGS[FALLBACK_LOCALE][key] ?? key
  if (!params) return tpl
  return tpl.replace(/\{([a-zA-Z0-9_]+)\}/g, (match, name) =>
    Object.prototype.hasOwnProperty.call(params, name) ? String(params[name]) : match,
  )
}
