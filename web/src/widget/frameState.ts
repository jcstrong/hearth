import type { WidgetSize } from '../lib/types'

// ---- what the frames did on this device ----
// Kept in memory only and counted per device: when a frame last finished
// loading, and how many external reloads were requested for a widget
// (「立即刷新」, retry) or for every widget of an app (opening its preview).
// Not stored anywhere — each device tracks it for itself.

export interface FrameState {
  /** When the frame last finished loading; undefined until the first time. */
  loadedAt?: number
  /** How many times this widget or its app was asked to reload from outside. */
  reloads: number
}

const NO_FRAME: FrameState = { reloads: 0 }
const loadedAtByFrame = new Map<string, number>()
const reloadsByWidget = new Map<string, number>()
const reloadsByApp = new Map<string, number>()
const snapshots = new Map<string, FrameState>()
const listeners = new Set<() => void>()

function emit(): void {
  for (const l of listeners) l()
}

function dropSnapshots(prefix: string): void {
  for (const key of snapshots.keys()) {
    if (key.startsWith(prefix)) snapshots.delete(key)
  }
}

/** One frame key for one app, widget and size; every frame like it on the page shares its load state. */
export const frameKey = (appId: string, name: string, size: WidgetSize): string => `${appId}/${name}/${size}`

const widgetKey = (appId: string, name: string): string => `${appId}/${name}`

export function subscribeFrames(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/** What the frame did so far; returns the same object reference until its state changes. */
export function getFrameState(key: string): FrameState {
  const cached = snapshots.get(key)
  if (cached !== undefined) return cached
  const firstSlash = key.indexOf('/')
  const secondSlash = firstSlash >= 0 ? key.indexOf('/', firstSlash + 1) : -1
  const appId = firstSlash >= 0 ? key.slice(0, firstSlash) : key
  const wKey = secondSlash >= 0 ? key.slice(0, secondSlash) : key
  const loadedAt = loadedAtByFrame.get(key)
  const reloads = (reloadsByWidget.get(wKey) ?? 0) + (reloadsByApp.get(appId) ?? 0)
  if (loadedAt === undefined && reloads === 0) return NO_FRAME
  const next: FrameState = { loadedAt, reloads }
  snapshots.set(key, next)
  return next
}

/** Records that a frame finished loading at `at` (ms since epoch). */
export function recordFrameLoaded(appId: string, name: string, size: WidgetSize, at = Date.now()): void {
  const key = frameKey(appId, name, size)
  loadedAtByFrame.set(key, at)
  snapshots.delete(key)
  emit()
}

/** Asks every mounted frame of one widget to load its page again now. */
export function reloadWidget(appId: string, name: string): void {
  const wKey = widgetKey(appId, name)
  reloadsByWidget.set(wKey, (reloadsByWidget.get(wKey) ?? 0) + 1)
  dropSnapshots(`${wKey}/`)
  emit()
}

/** Asks every mounted widget frame of an app to load its page again now (e.g. when opening its preview). */
export function reloadAppWidgets(appId: string): void {
  reloadsByApp.set(appId, (reloadsByApp.get(appId) ?? 0) + 1)
  dropSnapshots(`${appId}/`)
  emit()
}

/** Clears all in-memory frame load and reload state. For tests. */
export function resetFrameState(): void {
  loadedAtByFrame.clear()
  reloadsByWidget.clear()
  reloadsByApp.clear()
  snapshots.clear()
  emit()
}
