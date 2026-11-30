import { useSyncExternalStore } from 'react'
import { addInstanceToDraft, addSpacer, newSpacerKey, removeFromDraft } from '../grid/order'
import { tileElement } from '../home/keyboard'
import { ApiError, api } from '../lib/api'
import type { Layout, LayoutDraft, LayoutId, LayoutItem, SaveLayoutReq, Size } from '../lib/types'
import { actorLabel } from '../panels/format'
import {
  exitEdit,
  getState,
  loadLayout,
  onServerEvent,
  setLayout,
  setState,
  setUI,
  showToast,
  subscribe,
  toHerr,
  updateDraft,
} from '../state/store'

// The edit session (B7): undo / redo history over the draft, committing with
// the base version, the conflict and discard dialogs, and the draft edits the
// toolbar, the library and the "−" buttons make. The first half is pure and
// tested in session.test.ts; the second half is the runtime around the store.

// ---------------------------------------------------------------- pure ----

export const HISTORY_LIMIT = 100
/** The undo toast after a removal stays this long (visual direction §10.3). */
export const UNDO_TOAST_MS = 10000

/** Snapshots of earlier drafts (oldest first) and of undone ones (most recently undone last). */
export interface History {
  past: LayoutDraft[]
  future: LayoutDraft[]
}

export const EMPTY_HISTORY: History = { past: [], future: [] }

/** Records `prev` (the draft before a change) as an undo step; a new change clears redo. */
export function record(h: History, prev: LayoutDraft, limit: number = HISTORY_LIMIT): History {
  const past = h.past.length >= limit ? h.past.slice(h.past.length - limit + 1) : h.past.slice()
  past.push(prev)
  return { past, future: [] }
}

/** Steps back from `cur`. Null when there is nothing to undo. */
export function undoStep(h: History, cur: LayoutDraft): { history: History; draft: LayoutDraft } | null {
  if (h.past.length === 0) return null
  const draft = h.past[h.past.length - 1]
  return { history: { past: h.past.slice(0, -1), future: [...h.future, cur] }, draft }
}

/** Steps forward from `cur`. Null when there is nothing to redo. */
export function redoStep(h: History, cur: LayoutDraft): { history: History; draft: LayoutDraft } | null {
  if (h.future.length === 0) return null
  const draft = h.future[h.future.length - 1]
  return { history: { past: [...h.past, cur], future: h.future.slice(0, -1) }, draft }
}

function sameItem(a: LayoutItem, b: LayoutItem): boolean {
  return (
    a.key === b.key &&
    a.kind === b.kind &&
    a.size === b.size &&
    (a.app_id ?? '') === (b.app_id ?? '') &&
    (a.x ?? -1) === (b.x ?? -1) &&
    (a.y ?? -1) === (b.y ?? -1)
  )
}

/** Same blocks in the same order with the same sizes, and the same hidden apps (order ignored). */
export function sameDraft(a: LayoutDraft, b: LayoutDraft): boolean {
  if (a === b) return true
  if (a.items.length !== b.items.length || a.hidden.length !== b.hidden.length) return false
  for (let i = 0; i < a.items.length; i++) if (!sameItem(a.items[i], b.items[i])) return false
  const h = new Set(a.hidden)
  return b.hidden.every((id) => h.has(id))
}

/**
 * The body of PUT /api/layouts/{id}. Blocks and hidden entries of apps that
 * no longer exist (removed while editing) are dropped, because the server
 * rejects them; hidden is de-duplicated and never names an app that is on the
 * board.
 */
export function saveRequest(draft: LayoutDraft, baseVersion: number, knownApps: ReadonlySet<string>): SaveLayoutReq {
  const items = draft.items.filter((it) => it.kind !== 'app' || (it.app_id !== undefined && knownApps.has(it.app_id)))
  const placed = new Set(items.map((it) => it.app_id).filter((id): id is string => id !== undefined))
  const hidden: string[] = []
  for (const id of draft.hidden) {
    if (knownApps.has(id) && !placed.has(id) && !hidden.includes(id)) hidden.push(id)
  }
  return { base_version: baseVersion, items: items.map((it) => ({ ...it })), hidden }
}

/** Where the library inserts: right after the block `key`, or at the end when it is not on the board. */
export function insertionIndexAfter(items: readonly LayoutItem[], key: string | null | undefined): number {
  const i = key ? items.findIndex((it) => it.key === key) : -1
  return i < 0 ? items.length : i + 1
}

/**
 * Puts a removed block back where it was, size included (undo of a removal).
 * Unchanged when the block is already back; an app leaves `hidden`.
 */
export function reinsert(d: LayoutDraft, item: LayoutItem, index: number): LayoutDraft {
  if (d.items.some((it) => it.key === item.key)) return d
  const i = Math.max(0, Math.min(index, d.items.length))
  const items = [...d.items.slice(0, i), item, ...d.items.slice(i)]
  const hidden = item.app_id ? d.hidden.filter((id) => id !== item.app_id) : d.hidden
  return { items, hidden }
}

/**
 * Alt+arrow: the `to` for move() that shifts block `key` by `delta` places in
 * the order. Null when the block is unknown or already at that end.
 */
export function shiftIndex(items: readonly LayoutItem[], key: string, delta: number): number | null {
  const i = items.findIndex((it) => it.key === key)
  if (i < 0) return null
  const to = i + delta
  if (to < 0 || to > items.length - 1 || to === i) return null
  return to
}

/** Who to name in "布局已被 {actor} 修改". */
export function conflictActor(actor: string | null | undefined): string {
  if (!actor) return '其他人'
  if (actor === 'user') return '另一个窗口'
  return actorLabel(actor)
}

// ------------------------------------------------------------- runtime ----

export type EditDialog = { kind: 'conflict'; actor: string } | { kind: 'discard' }

export interface SessionState {
  canUndo: boolean
  canRedo: boolean
  saving: boolean
  dialog: EditDialog | null
  /** Who changed the layout on the server during this session (from layout.changed). */
  staleActor: string | null
}

const INITIAL: SessionState = { canUndo: false, canRedo: false, saving: false, dialog: null, staleActor: null }

let session: SessionState = INITIAL
let history: History = EMPTY_HISTORY
/** The draft the session started with; "dirty" means the draft differs from it. */
let origin: LayoutDraft | null = null
/** > 0 while draft changes must not become undo steps (a drag in progress, an undo being applied). */
let suspended = 0
const sessionListeners = new Set<() => void>()

function setSession(patch: Partial<SessionState>): void {
  session = { ...session, ...patch }
  for (const l of [...sessionListeners]) l()
}

function syncHistory(): void {
  const canUndo = history.past.length > 0
  const canRedo = history.future.length > 0
  if (canUndo !== session.canUndo || canRedo !== session.canRedo) setSession({ canUndo, canRedo })
}

export function getSession(): SessionState {
  return session
}

function subscribeSession(l: () => void): () => void {
  sessionListeners.add(l)
  return () => {
    sessionListeners.delete(l)
  }
}

/** Reads a slice of the session state; same rules as useStore (return primitives or stable values). */
export function useSession<T>(selector: (s: SessionState) => T): T {
  return useSyncExternalStore(subscribeSession, () => selector(session))
}

/**
 * Starts listening: every draft change while editing becomes an undo step
 * (the context menu's resize and remove included), entering and leaving edit
 * mode reset the session, and a layout.changed for the layout being edited
 * remembers who changed it. Returns the function that stops listening.
 */
export function installSession(): () => void {
  let prev = getState().edit
  if (prev) origin = prev.draft
  const offStore = subscribe(() => {
    const edit = getState().edit
    if (edit === prev) return
    const before = prev
    prev = edit
    if (!edit) {
      history = EMPTY_HISTORY
      origin = null
      suspended = 0
      session = INITIAL
      for (const l of [...sessionListeners]) l()
      return
    }
    if (!before) {
      history = EMPTY_HISTORY
      origin = edit.draft
      setSession({ ...INITIAL })
      return
    }
    if (edit.draft !== before.draft && suspended === 0) {
      history = record(history, before.draft)
      syncHistory()
    }
  })
  const offEvents = onServerEvent((e) => {
    if (e.type !== 'layout.changed') return
    const { edit, layout } = getState()
    if (!edit || !layout || layout.id !== e.data.layout_id || e.data.version <= edit.baseVersion) return
    setSession({ staleActor: e.data.actor })
  })
  return () => {
    offStore()
    offEvents()
  }
}

/** Stops recording draft changes until the returned function is called (once). */
export function suspendHistory(): () => void {
  suspended++
  let done = false
  return () => {
    if (done) return
    done = true
    suspended = Math.max(0, suspended - 1)
  }
}

/** Records an undo step explicitly: a finished drag records the draft from before it. */
export function recordStep(before: LayoutDraft): void {
  const edit = getState().edit
  if (!edit || sameDraft(before, edit.draft)) return
  history = record(history, before)
  syncHistory()
}

function applyDraft(d: LayoutDraft): void {
  const resume = suspendHistory()
  try {
    updateDraft(() => d)
  } finally {
    resume()
  }
}

export function undo(): void {
  const edit = getState().edit
  if (!edit) return
  const r = undoStep(history, edit.draft)
  if (!r) return
  history = r.history
  applyDraft(r.draft)
  syncHistory()
  announce('已撤销')
}

export function redo(): void {
  const edit = getState().edit
  if (!edit) return
  const r = redoStep(history, edit.draft)
  if (!r) return
  history = r.history
  applyDraft(r.draft)
  syncHistory()
  announce('已重做')
}

/** True when the draft differs from what the session started with. */
export function isDirty(): boolean {
  const edit = getState().edit
  return edit !== null && origin !== null && !sameDraft(edit.draft, origin)
}

// ---- commit ----

function knownApps(): Set<string> {
  return new Set(getState().apps.map((a) => a.id))
}

function errorText(e: unknown): string {
  const h = toHerr(e)
  return h.fix_hint ? `${h.message}（${h.fix_hint}）` : h.message
}

async function latestLayoutActor(id: LayoutId): Promise<string | null> {
  try {
    const list = await api.changes({ target: `layout:${id}`, limit: 1 })
    return list[0]?.actor ?? null
  } catch {
    return null
  }
}

/**
 * PUTs the draft to the layout it belongs to, with base_version. True on
 * success. On a conflict the dialog opens (the caller then waits for it);
 * another error becomes a toast.
 */
async function saveDraft(baseVersion: number): Promise<boolean> {
  const { edit, layout } = getState()
  if (!edit || !layout) return false
  const id = layout.id
  const sent = edit.draft
  setSession({ saving: true })
  try {
    const res = await api.saveLayout(id, saveRequest(sent, baseVersion, knownApps()))
    // The session may have moved to another layout while the request was out
    // (a flow switch): this answer then describes a document nobody edits.
    if (getState().layout?.id !== id || !getState().edit) return false
    // Show the saved layout right away: the SSE echo takes about a second and
    // would otherwise mark a still-open session stale.
    setLayout(res.result)
    // A session that stays open continues from what was sent, so an edit made
    // while the request was out still counts as a change.
    setState({ edit: { ...getState().edit!, baseVersion: res.result.version } })
    origin = sent
    return true
  } catch (e) {
    if (e instanceof ApiError && e.code === 'layout_conflict') {
      const actor = session.staleActor ?? (await latestLayoutActor(id))
      if (getState().edit) setSession({ dialog: { kind: 'conflict', actor: conflictActor(actor) } })
    } else {
      showToast(`保存失败：${errorText(e)}`, { timeout: 8000 })
    }
    return false
  } finally {
    if (getState().edit) setSession({ saving: false })
  }
}

/** 完成: submits the draft with the version it was based on; an unchanged draft just leaves. */
export async function commitEdit(): Promise<void> {
  const edit = getState().edit
  if (!edit || session.saving || session.dialog) return
  if (!isDirty()) {
    exitEdit()
    return
  }
  if (await saveDraft(edit.baseVersion)) exitEdit()
}

/** Conflict dialog, 以我的为准: take the newest version number and submit the same draft again. */
export async function keepMine(): Promise<void> {
  const layout = getState().layout
  if (!getState().edit || !layout || session.saving) return
  setSession({ dialog: null, saving: true })
  let version: number
  try {
    version = (await api.layout(layout.id)).version
  } catch (e) {
    showToast(`保存失败：${errorText(e)}`, { timeout: 8000 })
    if (getState().edit) setSession({ saving: false })
    return
  }
  if (await saveDraft(version)) exitEdit()
}

/** Conflict dialog, 放弃我的修改: leave edit mode and show the newest layout. */
export function discardMine(): void {
  const layout = getState().layout
  setSession({ dialog: null })
  exitEdit()
  if (layout) void loadLayout(layout.id)
}

/** Esc: leaves at once when nothing changed, otherwise asks first. */
export function requestExit(): void {
  if (!getState().edit || session.saving) return
  if (isDirty()) setSession({ dialog: { kind: 'discard' } })
  else exitEdit()
}

/** Discard dialog, 放弃修改. */
export function confirmDiscard(): void {
  setSession({ dialog: null })
  exitEdit()
}

export function closeDialog(): void {
  if (session.dialog) setSession({ dialog: null })
}

// ---- switching the layout under an open session (a 桌面流向 change) ----

/** Bumped whenever the session's document changes; a drag that started before
 * the change must drop what it knows instead of writing it into the new draft. */
let generation = 0

/** The session's document generation (see `generation`). */
export function editGeneration(): number {
  return generation
}

let switchSeq = 0

/**
 * The user changed 桌面流向 in the appearance drawer while editing: the draft
 * is committed to the layout it belongs to (完成's save) and the session moves
 * onto the wanted layout as a fresh edit of it, so the board switches at once
 * without leaving edit mode. HomeScreen calls this only when the flow setting
 * disagrees with the flow being edited — switches nobody asked for (a resize)
 * still wait for the session to end. A newer call supersedes an older one.
 */
export async function switchLayoutWhileEditing(getWanted: () => LayoutId): Promise<void> {
  const seq = ++switchSeq
  for (;;) {
    const { edit, layout } = getState()
    const wanted = getWanted()
    if (!edit || !layout || layout.id === wanted || session.dialog) return
    if (isDirty() && !session.saving) {
      if (!(await saveDraft(edit.baseVersion))) return // the conflict dialog is open, or the save failed
      if (seq !== switchSeq) return // a newer switch took over
      continue // the user may have flipped the flow again while saving
    }
    let next: Layout
    try {
      next = await api.layout(wanted)
    } catch (e) {
      showToast(`无法加载布局：${errorText(e)}`, { timeout: 8000 })
      return
    }
    if (seq !== switchSeq || !getState().edit) return
    if (getWanted() !== wanted) continue // flipped again while loading
    applySwitch(next)
  }
}

/**
 * Replaces the open edit session's draft with `next` (e.g. after restoring a
 * snapshot while editing): the board shows `next` at once, baseVersion moves
 * to `next.version`, and the previous draft's undo history and stale state
 * are dropped. No-op when not editing.
 */
export function rebaseEdit(next: Layout): void {
  if (!getState().edit) return
  const resume = suspendHistory()
  try {
    setState((s) =>
      s.edit
        ? { edit: { draft: { items: [...next.items], hidden: [...next.hidden] }, baseVersion: next.version, stale: false } }
        : {},
    )
  } finally {
    resume()
  }
  history = EMPTY_HISTORY
  origin = getState().edit?.draft ?? null
  generation++
  setSession(INITIAL)
}

/** Puts the open session onto `next`: the board shows it and the draft starts
 * over from its content, with the undo history and the stale flag of the old
 * layout dropped. The edit session is replaced in place, so edit mode, the
 * toolbar and the drawer stay on screen. */
function applySwitch(next: Layout): void {
  setLayout(next)
  rebaseEdit(next)
}

// ---- draft edits from the board, the library and the keyboard ----

function blockName(item: LayoutItem): string {
  if (item.kind === 'spacer') return '留白块'
  return getState().apps.find((a) => a.id === item.app_id)?.name ?? item.app_id ?? item.key
}

/** "−" on a block (or Delete): soft delete into the draft, with a 10 second undo toast. */
export function removeBlock(key: string): void {
  const edit = getState().edit
  if (!edit) return
  const index = edit.draft.items.findIndex((it) => it.key === key)
  if (index < 0) return
  const item = edit.draft.items[index]
  updateDraft((d) => removeFromDraft(d, key))
  const name = blockName(item)
  announce(`已移除${name}`)
  showToast(item.kind === 'spacer' ? '已移除留白块' : `已移除「${name}」`, {
    actionLabel: '撤销',
    timeout: UNDO_TOAST_MS,
    onAction: () => {
      if (getState().edit) updateDraft((d) => reinsert(d, item, index))
    },
  })
}

export type LibraryEntry = { kind: 'app'; appId: string } | { kind: 'spacer'; size: Extract<Size, 'icon' | 's'> }

/**
 * Adds another instance of an app (the key is app:<id>, or
 * app:<id>#<suffix> when that is taken, and the app leaves hidden), or a
 * spacer, after the focused block (or at the end) and focuses the new block.
 */
export function addFromLibrary(entry: LibraryEntry): void {
  const { edit, ui } = getState()
  if (!edit) return
  const index = insertionIndexAfter(edit.draft.items, ui.focusKey)
  let key: string
  if (entry.kind === 'app') {
    const added = addInstanceToDraft(edit.draft, entry.appId, index)
    updateDraft(() => added.draft)
    key = added.key
  } else {
    key = newSpacerKey()
    updateDraft((d) => ({ ...d, items: addSpacer(d.items, key, entry.size, index) }))
  }
  setUI({ focusKey: key })
  announce(entry.kind === 'app' ? `已添加${blockName({ key, kind: 'app', app_id: entry.appId, size: 'icon' })}` : '已添加留白块')
  requestAnimationFrame(() => tileElement(key)?.scrollIntoView({ block: 'nearest', inline: 'nearest' }))
}

// ---- screen reader announcements (the live region lives in EditLayer) ----

export const LIVE_REGION_ID = 'hearth-edit-live'

export function announce(text: string): void {
  const el = typeof document === 'undefined' ? null : document.getElementById(LIVE_REGION_ID)
  if (el) el.textContent = text
}
