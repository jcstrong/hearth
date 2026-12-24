import { useSyncExternalStore } from 'react'
import type { DeviceState } from '../grid/device'
import { isLocaleInitialized, syncLocaleFromSettings } from '../i18n'
import { ApiError, api } from '../lib/api'
import { connectEvents, type ConnState } from '../lib/sse'
import type {
  Candidate,
  Change,
  DeletedApp,
  Diagnostics,
  HerrError,
  HomeApp,
  Layout,
  LayoutDraft,
  LayoutId,
  RecentNotifications,
  ServerEvent,
  Settings,
  Snapshot,
  SystemInfo,
  Theme,
} from '../lib/types'

// The one store. No library: a plain object, a listener set and
// useSyncExternalStore. Other batches keep their own actions next to their
// components and change state only through setState / setUI / updateDraft.

export const CHANGE_LIMIT = 50
export const DEFAULT_TOAST_MS = 4000
/** Diagnostics are refetched this often while the page is open. */
export const DIAGNOSTICS_INTERVAL_MS = 5 * 60_000

export interface MenuState {
  /** Item key ("app:<id>") the menu was opened on. */
  key: string
  /** Viewport coordinates of the pointer, or of the anchor for keyboard / a tap in edit mode. */
  x: number
  y: number
}
/** The space-bar preview of a block on the board (`key`). */
export type PreviewState = { key: string }
/** `library` is rendered by LibraryPanel (edit mode); the others by PanelHost. */
export type PanelName = 'appearance' | 'snapshots' | 'library'
/** A context menu on one entry of the「添加应用」panel: the candidate or app it was opened on. */
export interface LibraryMenuState {
  id: string
  x: number
  y: number
}
/** The menu a long press on an empty spot of the board opens. */
export interface BoardMenuState {
  x: number
  y: number
}
/**
 * Where the focus goes back to when the settings window closes: the block
 * `key` on the board, or the first element `selector` matches. The element
 * that opened the window is often gone by then (a menu entry), so the caller
 * names the target instead.
 */
export interface SettingsReturn {
  key?: string
  selector?: string
}
/** Which page the settings window shows (batch plan §3.3). */
export type SettingsRoute =
  | { page: 'general' }
  | { page: 'notify' }
  | { page: 'network' }
  | { page: 'diagnostics' }
  | { page: 'app'; appId: string }
  | { page: 'spacer'; key: string }
  | { page: 'manual' }
export interface ToastState {
  id: number
  message: string
  actionLabel?: string
  onAction?: () => void
  copyable?: boolean
  copyText?: string
  timeout: number
}
export interface UIState {
  menu: MenuState | null
  preview: PreviewState | null
  panel: PanelName | null
  focusKey: string | null
  toast: ToastState | null
  /** The bell panel is open. */
  bell: boolean
  /** Notification row id to highlight when opened from a push tap. */
  bellHighlightId: number | null
  /** The settings window and its page; null when closed. */
  settings: SettingsRoute | null
  /** Read when the settings window closes; see SettingsReturn. */
  settingsReturn: SettingsReturn | null
  /** The menu of one entry of the「添加应用」panel; null when closed. */
  libraryMenu: LibraryMenuState | null
  /** The menu of an empty spot of the board (the way into editing on a touch screen); null when closed. */
  boardMenu: BoardMenuState | null
  /** The search over the apps on the board is open. */
  search: boolean
}
export interface EditState {
  draft: LayoutDraft
  /** Layout version the draft started from; sent as base_version on commit. */
  baseVersion: number
  /** True once a newer layout version was announced while editing. */
  stale: boolean
}

export interface AppState {
  /** `loading` until the first load of system, apps, theme and changes finishes. */
  boot: 'loading' | 'ready' | 'error'
  bootError: HerrError | null
  apps: HomeApp[]
  /** The layout being shown (which one is up to the board: device and flow). */
  layout: Layout | null
  layoutError: HerrError | null
  theme: Theme | null
  /** Newest first. */
  changes: Change[]
  system: SystemInfo | null
  // V1 (M3.1). Loaded after boot and never part of it: null until the first
  // success, and an M3 backend without these routes just leaves them null.
  settings: Settings | null
  diagnostics: Diagnostics | null
  recent: RecentNotifications | null
  /** Unread notifications (the bell's number). */
  unread: number
  candidates: Candidate[] | null
  /** 「添加应用 › 已删除」里的应用，最近删除的在前；与 candidates 一样只在面板打开时拉取，此前为 null。 */
  deleted: DeletedApp[] | null
  /** Snapshots of the home screen, newest first. Loaded when the change log is opened; null until then. */
  snapshots: Snapshot[] | null
  /** What kind of screen the page is on. App.tsx is the one place that classifies it. */
  device: DeviceState
  /** Whether the event stream is open. While it is not, what is on screen may be out of date. */
  connection: ConnState
  ui: UIState
  edit: EditState | null
}

/** Until the page has been classified: a desktop window, held the usual way. */
export const DEFAULT_DEVICE: DeviceState = { cls: 'desktop', orientation: 'landscape', rail: null }

function initialState(): AppState {
  return {
    boot: 'loading',
    bootError: null,
    apps: [],
    layout: null,
    layoutError: null,
    theme: null,
    changes: [],
    system: null,
    settings: null,
    diagnostics: null,
    recent: null,
    unread: 0,
    candidates: null,
    deleted: null,
    snapshots: null,
    device: DEFAULT_DEVICE,
    connection: 'open',
    ui: {
      menu: null,
      preview: null,
      panel: null,
      focusKey: null,
      toast: null,
      bell: false,
      bellHighlightId: null,
      settings: null,
      settingsReturn: null,
      libraryMenu: null,
      boardMenu: null,
      search: false,
    },
    edit: null,
  }
}

/** Stores what kind of screen the page is on; a value that says the same thing is ignored. */
export function setDevice(device: DeviceState): void {
  const cur = state.device
  if (cur.cls === device.cls && cur.orientation === device.orientation && cur.rail === device.rail) return
  setState({ device })
}

export function setConnection(connection: ConnState): void {
  if (state.connection !== connection) setState({ connection })
}

let state: AppState = initialState()
const listeners = new Set<() => void>()

export function getState(): AppState {
  return state
}

/** Shallow-merges a patch (or the result of fn(state)) into the state and notifies subscribers. */
export function setState(patch: Partial<AppState> | ((s: AppState) => Partial<AppState>)): void {
  const p = typeof patch === 'function' ? patch(state) : patch
  if (Object.keys(p).length === 0) return
  state = { ...state, ...p }
  for (const l of [...listeners]) l()
}

export function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/**
 * Reads a slice of the state. The selector must return a value that is equal
 * (===) between calls while the slice is unchanged: pick fields, never build
 * a new object or array inside it.
 */
export function useStore<T>(selector: (s: AppState) => T): T {
  return useSyncExternalStore(subscribe, () => selector(state))
}

/** Back to the initial state. For tests. */
export function resetState(): void {
  clearLoadRetry()
  loadAttempt = 0
  loadSeq++
  state = initialState()
  for (const l of [...listeners]) l()
}

export function setUI(patch: Partial<UIState>): void {
  setState((s) => ({ ui: { ...s.ui, ...patch } }))
}

// ---- toast ----

let toastSeq = 0

export interface ToastOptions {
  actionLabel?: string
  onAction?: () => void
  copyable?: boolean
  copyText?: string
  /** Milliseconds before it disappears; default 4000 (8000 when copyable). */
  timeout?: number
}

/** Shows a toast (replacing the current one) and returns its id. */
export function showToast(message: string, opts: ToastOptions = {}): number {
  const id = ++toastSeq
  const copyable = opts.copyable || Boolean(opts.copyText)
  setUI({
    toast: {
      id,
      message,
      actionLabel: opts.actionLabel,
      onAction: opts.onAction,
      copyable: copyable || undefined,
      copyText: opts.copyText,
      timeout: opts.timeout ?? (copyable ? 8000 : DEFAULT_TOAST_MS),
    },
  })
  return id
}

/** Hides the toast; with an id, only if that toast is still the one showing. */
export function dismissToast(id?: number): void {
  const t = state.ui.toast
  if (!t || (id !== undefined && t.id !== id)) return
  setUI({ toast: null })
}

// ---- edit mode ----

/** Starts an edit session from the shown layout. False when there is no layout or a session is already open. */
export function enterEdit(): boolean {
  const { layout, edit } = state
  if (!layout || edit) return false
  setState((s) => ({
    edit: { draft: { items: [...layout.items], hidden: [...layout.hidden] }, baseVersion: layout.version, stale: false },
    ui: { ...s.ui, menu: null, preview: null },
  }))
  return true
}

/** Drops the edit session. Committing or confirming discard is the caller's business (B7). */
export function exitEdit(): void {
  if (state.edit) setState({ edit: null })
}

/** Replaces the draft with fn(draft). Return the same object to signal "no change". */
export function updateDraft(fn: (d: LayoutDraft) => LayoutDraft): void {
  const { edit } = state
  if (!edit) return
  const next = fn(edit.draft)
  if (next === edit.draft) return
  setState({ edit: { ...edit, draft: next } })
}

// ---- loading ----

export function toHerr(e: unknown): HerrError {
  if (e instanceof ApiError) return { code: e.code, message: e.message, fix_hint: e.fix_hint }
  return { code: 'unknown', message: e instanceof Error ? e.message : String(e) }
}

function warn(what: string, e: unknown): void {
  console.warn(`hearth: ${what} failed:`, toHerr(e).message)
}

/**
 * How long to wait before everything is loaded again after the first load
 * failed. Doubled with every failure, from baseMs up to maxMs.
 */
export const LOAD_RETRY = { baseMs: 1000, maxMs: 30_000 }

/** The wait before retry number `attempt` (counted from 0). */
export function retryDelayMs(attempt: number, baseMs = LOAD_RETRY.baseMs, maxMs = LOAD_RETRY.maxMs): number {
  return Math.min(maxMs, baseMs * 2 ** Math.max(0, Math.floor(attempt)))
}

let loadSeq = 0
let loadAttempt = 0
let loadTimer: ReturnType<typeof setTimeout> | null = null

function clearLoadRetry(): void {
  if (loadTimer !== null) clearTimeout(loadTimer)
  loadTimer = null
}

/**
 * First load (or a full reload): system info, apps, theme, recent changes, and
 * the layout already on screen if there is one. The layout to show first is
 * chosen by the board, which calls loadLayout. A failure before the first
 * success sets boot = 'error' and is retried by this module with a growing
 * delay until it succeeds; the error card stays up meanwhile. A failure of a
 * later reload is only logged.
 */
export async function loadAll(): Promise<void> {
  // A newer call (the retry timer, a reconnect, the retry button) supersedes a pending retry.
  clearLoadRetry()
  const seq = ++loadSeq
  try {
    const [system, apps, theme, changes] = await Promise.all([
      api.systemInfo(),
      api.homeApps(),
      api.theme(),
      api.changes({ limit: CHANGE_LIMIT }),
    ])
    if (seq !== loadSeq) return // a newer load is under way and will land its own result
    setState({ system, apps, theme, changes, boot: 'ready', bootError: null })
    loadAttempt = 0
    // Not part of boot (batch plan E2): each loads on its own, a failure is only logged.
    void refreshSettings()
    void refreshRecent()
    void refreshDiagnostics()
    if (state.layout) await loadLayout(state.layout.id)
  } catch (e) {
    if (state.boot === 'ready') warn('reload', e)
    else {
      if (seq === loadSeq) setState({ boot: 'error', bootError: toHerr(e) })
      // Only the newest load schedules the retry, so two failures in a row leave one timer.
      if (seq === loadSeq) {
        const delay = retryDelayMs(loadAttempt++)
        loadTimer = setTimeout(() => {
          loadTimer = null
          void loadAll()
        }, delay)
      }
    }
  }
}

let layoutSeq = 0

/** Fetches a layout and shows it. Never throws: a failure lands in layoutError. */
export async function loadLayout(id: LayoutId): Promise<void> {
  const seq = ++layoutSeq
  try {
    const layout = await api.layout(id)
    if (seq !== layoutSeq) return // a newer request superseded this one
    setState({ layout, layoutError: null })
  } catch (e) {
    if (seq !== layoutSeq) return
    setState({ layoutError: toHerr(e) })
  }
}

/** Shows a layout returned by a write, unless it is older than the one already shown. */
export function setLayout(layout: Layout): void {
  const cur = state.layout
  if (cur && cur.id === layout.id && layout.version < cur.version) return
  layoutSeq++ // an older fetch still in flight must not overwrite it
  setState({ layout, layoutError: null })
}

/** Applies a theme returned by a write, unless it is older than the one already shown. */
export function setTheme(theme: Theme): void {
  if (state.theme && theme.version < state.theme.version) return
  setState({ theme })
}

export async function refreshApps(): Promise<void> {
  try {
    setState({ apps: await api.homeApps() })
  } catch (e) {
    warn('refresh apps', e)
  }
}
export async function refreshTheme(): Promise<void> {
  try {
    setTheme(await api.theme())
  } catch (e) {
    warn('refresh theme', e)
  }
}
export async function refreshChanges(): Promise<void> {
  try {
    setState({ changes: await api.changes({ limit: CHANGE_LIMIT }) })
  } catch (e) {
    warn('refresh changes', e)
  }
}

// ---- V1 data (batch plan §4.3); failures are logged and leave the old value ----

export function refreshOnLocaleChange(): void {
  void refreshApps()
  void refreshTheme()
  void refreshDiagnostics()
  void refreshChanges()
  if (state.recent !== null) void refreshRecent()
  if (state.snapshots !== null) void refreshSnapshots()
  if (state.candidates !== null) void refreshCandidates()
}

export async function refreshSettings(): Promise<void> {
  try {
    const settings = await api.settings()
    setState({ settings })
    if (isLocaleInitialized() || (settings.locale && settings.locale !== 'auto')) {
      const { changed } = syncLocaleFromSettings(settings.locale)
      if (changed) refreshOnLocaleChange()
    }
  } catch (e) {
    warn('refresh settings', e)
  }
}
/** The host name and version; system.display_name mirrors the name setting, so it follows a change of that setting. */
export async function refreshSystem(): Promise<void> {
  try {
    setState({ system: await api.systemInfo() })
  } catch (e) {
    warn('refresh system', e)
  }
}
/** Recent notifications; the bell's number follows recent.unread. */
export async function refreshRecent(): Promise<void> {
  try {
    const recent = await api.recentNotifications()
    setState({ recent, unread: recent.unread })
  } catch (e) {
    warn('refresh notifications', e)
  }
}
export async function refreshDiagnostics(): Promise<void> {
  try {
    setState({ diagnostics: await api.diagnostics() })
  } catch (e) {
    warn('refresh diagnostics', e)
  }
}
export async function refreshCandidates(): Promise<void> {
  try {
    setState({ candidates: await api.candidates() })
  } catch (e) {
    warn('refresh candidates', e)
  }
}
export async function refreshDeleted(): Promise<void> {
  try {
    setState({ deleted: await api.deletedApps() })
  } catch (e) {
    warn('refresh deleted apps', e)
  }
}
export async function refreshSnapshots(): Promise<void> {
  try {
    setState({ snapshots: await api.snapshots() })
  } catch (e) {
    warn('refresh snapshots', e)
  }
}

/**
 * Opens the settings window on a page; closes the menu, the preview and the
 * bell. `returnTo` names where the focus goes when the window closes (see
 * SettingsReturn); without it the element that has the focus now gets it back.
 */
export function openSettings(route: SettingsRoute, returnTo?: SettingsReturn): void {
  setUI({ settings: route, settingsReturn: returnTo ?? null, menu: null, preview: null, bell: false })
}
export function closeSettings(): void {
  setUI({ settings: null, settingsReturn: null })
}

// ---- the other menus and the search ----

/** Opens「添加应用」; what is added then goes after the block `focusKey`, when given. */
export function openLibrary(focusKey?: string): void {
  setUI({ panel: 'library', libraryMenu: null, menu: null, ...(focusKey ? { focusKey } : null) })
}
export function openLibraryMenu(menu: LibraryMenuState): void {
  setUI({ libraryMenu: menu, boardMenu: null })
}
export function closeLibraryMenu(): void {
  setUI({ libraryMenu: null })
}
export function openBoardMenu(menu: BoardMenuState): void {
  setUI({ boardMenu: menu })
}
export function closeBoardMenu(): void {
  setUI({ boardMenu: null })
}
/** Opens the search over the apps on the board; closes what else was open over the board. */
export function openSearch(): void {
  setUI({ search: true, menu: null, preview: null, boardMenu: null, bell: false })
}
export function closeSearch(): void {
  setUI({ search: false })
}

// ---- server events ----

const eventListeners = new Set<(e: ServerEvent) => void>()

/** Lets a component react to server events itself (the change banner needs change.recorded). */
export function onServerEvent(fn: (e: ServerEvent) => void): () => void {
  eventListeners.add(fn)
  return () => {
    eventListeners.delete(fn)
  }
}

/** The store's own reaction to an event: refetch what it announces. Exported for tests. */
export function handleServerEvent(e: ServerEvent): void {
  switch (e.type) {
    case 'layout.changed': {
      const cur = state.layout
      if (!cur || cur.id !== e.data.layout_id) break
      const edit = state.edit
      if (edit && e.data.version > edit.baseVersion && !edit.stale) setState({ edit: { ...edit, stale: true } })
      void loadLayout(cur.id)
      break
    }
    case 'theme.changed':
      void refreshTheme()
      break
    case 'change.recorded':
      void refreshChanges()
      if (e.data.kind === 'settings') {
        void refreshSettings()
        // A cleared name falls back to system.display_name, which has to be current for that.
        void refreshSystem()
      }
      break
    case 'apps.changed':
      void refreshApps()
      void refreshChanges()
      if (state.layout) void loadLayout(state.layout.id)
      // An app deleted, restored, or stored deleted from a candidate, is a change here too.
      if (state.ui.panel === 'library') void refreshDeleted()
      break
    case 'notifications.changed':
      setState({ unread: e.data.unread })
      // The unread badge on an app's block comes with the app list, so that follows too.
      void refreshApps()
      if (state.ui.bell) void refreshRecent()
      break
    case 'candidates.changed':
      if (state.ui.panel === 'library') {
        void refreshCandidates()
        void refreshDeleted()
      }
      break
    case 'snapshots.changed':
      if (state.ui.panel === 'snapshots') void refreshSnapshots()
      break
    case 'ping':
      break // only feeds the SSE watchdog
  }
  for (const fn of [...eventListeners]) fn(e)
}

/**
 * Loads everything and keeps it fresh over SSE. Returns the function that
 * stops it. After a dropped connection comes back, everything is reloaded
 * because events in the gap are lost. Diagnostics are refetched every 5 minutes.
 */
export function startSync(): () => void {
  void loadAll()
  const close = connectEvents({ onEvent: handleServerEvent, onReconnect: () => void loadAll(), onState: setConnection })
  const timer = setInterval(() => void refreshDiagnostics(), DIAGNOSTICS_INTERVAL_MS)
  return () => {
    clearInterval(timer)
    close()
  }
}
