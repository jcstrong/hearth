import { useSyncExternalStore } from 'react'
import { t } from '../i18n'
import { gridFor } from '../grid/device'
import {
  compactFill,
  hasPinnedCoords,
  insertRightHorizontal,
  instanceKey,
  layoutCompactScore,
  newSpacerKey,
  normalizeVerticalFlow,
  removeCompact,
  removeFromDraft,
  resize,
  resizeSafe,
} from '../grid/order'
import { pack } from '../grid/pack'
import { dims } from '../grid/sizes'
import { getBoardGeometry } from '../home/geometry'
import { tileElement } from '../home/keyboard'
import { ApiError, api } from '../lib/api'
import type { Grid, Layout, LayoutDraft, LayoutId, LayoutItem, Placement, SaveLayoutReq, Size } from '../lib/types'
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

/** True when cell (ax, ay) comes before (bx, by) in the board's reading order: band, then row, then column. */
function readsBefore(ax: number, ay: number, bx: number, by: number, cols: number): boolean {
  const ba = Math.floor(ax / cols)
  const bb = Math.floor(bx / cols)
  return ba !== bb ? ba < bb : ay !== by ? ay < by : ax < bx
}

// Same stride as pack's cell keys; x is always below it.
const ROW_STRIDE = 1048576

/**
 * The first free rectangle of `w` × `h` cells that starts at or after cell
 * (x0, y0) in reading order, among the cells `taken` covers. The scan is
 * pack's own: band by band, in a band row by row, and last the strip at the
 * band's right edge from where a block may reach into the next band. The
 * board has no last row (or band), so there always is such a rectangle; null
 * only if the loops run out, which they cannot.
 */
export function firstFreeAfter(
  taken: readonly Placement[],
  grid: Grid,
  x0: number,
  y0: number,
  w: number,
  h: number,
): { x: number; y: number } | null {
  const cols = grid.cols < 1 ? 1 : grid.cols
  const rows = grid.band_rows
  const width = Math.min(w, cols)
  const height = rows > 0 ? Math.min(h, rows) : h
  if (x0 < 0) x0 = 0
  if (y0 < 0) y0 = 0
  const occupied = new Set<number>()
  for (const p of taken) {
    for (let dy = 0; dy < p.h; dy++) for (let dx = 0; dx < p.w; dx++) occupied.add((p.y + dy) * ROW_STRIDE + p.x + dx)
  }
  const fits = (x: number, y: number): boolean => {
    for (let dy = 0; dy < height; dy++) for (let dx = 0; dx < width; dx++) if (occupied.has((y + dy) * ROW_STRIDE + x + dx)) return false
    return true
  }
  if (rows === 0) {
    const last = taken.reduce((m, p) => Math.max(m, p.y + p.h), y0)
    for (let y = y0; y <= last; y++) {
      for (let x = y === y0 ? x0 : 0; x + width <= cols; x++) if (fits(x, y)) return { x, y }
    }
    return null
  }
  const band0 = Math.floor(x0 / cols)
  // The first band nobody reaches is free all over.
  const last = taken.reduce((m, p) => Math.max(m, Math.floor((p.x + p.w - 1) / cols)), band0) + 1
  for (let band = band0; band <= last; band++) {
    const base = band * cols
    const fromY = band === band0 ? y0 : 0
    for (let y = fromY; y + height <= rows; y++) {
      for (let x = band === band0 && y === fromY ? x0 : base; x + width <= base + cols; x++) if (fits(x, y)) return { x, y }
    }
    const edgeStart = base + cols - width + 1
    for (let y = fromY; y + height <= rows; y++) {
      for (let x = band === band0 && y === fromY ? Math.max(x0, edgeStart) : edgeStart; x < base + cols; x++) if (fits(x, y)) return { x, y }
    }
  }
  return null
}

/**
 * Whether a block just added after the block `after` needs a position of its
 * own. `next` is `before` with the new block `key` inserted right after it,
 * the way the library does it. On a board that flows, the blocks after the
 * new one make room and it is shown right there. Blocks with a stored
 * position do not move, though, and every board that was dragged once is
 * all stored positions: the new block then falls into the first hole of the
 * whole board, wherever that is. In that case this is the first free spot
 * at or after `after` in reading order, where the panel said the block would
 * go. Null when the flow already shows it there, and when `after` is not on
 * the board (the block goes to the end then, as before).
 */
export function spotAfter(
  before: readonly LayoutItem[],
  after: string | null | undefined,
  next: readonly LayoutItem[],
  key: string,
  grid: Grid,
  phone: boolean,
): { x: number; y: number } | null {
  const a = after ? before.findIndex((it) => it.key === after) : -1
  const i = next.findIndex((it) => it.key === key)
  if (a < 0 || i < 0) return null
  const shown = pack(before, grid, phone)
  const anchor = shown[a]
  const flow = pack(next, grid, phone)[i]
  if (!readsBefore(flow.x, flow.y, anchor.x, anchor.y, grid.cols < 1 ? 1 : grid.cols)) return null
  const [w, h] = dims(next[i].size, phone)
  return firstFreeAfter(shown, grid, anchor.x, anchor.y, w, h)
}

/**
 * Places a newly added app or spacer block into the board:
 *  - Vertical flow: normalizes any legacy pinned coordinates into reading order
 *    and inserts right after `afterKey` (or at the end).
 *  - Horizontal flow with a selected anchor `afterKey`:
 *      - If the space immediately to the right of the anchor is occupied,
 *        inserts directly there, pushing colliding right neighbors along their
 *        rows and compacting left.
 *      - If that space is free and still inside the anchor's band (or the row
 *        already extends past the band), places it right beside the anchor
 *        (clamping `y` upward if taller than the remaining rows).
 *      - Otherwise wraps into the next free slot in the current band (or next
 *        band if full) via `firstFreeAfter`.
 *  - Horizontal flow without a selection: starts from the visually last block
 *    in reading order and takes the first free spot after it (or `(0, 0)` on an
 *    empty board), never dropping into earlier holes or blank rows.
 */
export function insertIntoBoard(
  before: readonly LayoutItem[],
  afterKey: string | null | undefined,
  newItem: LayoutItem,
  grid: Grid,
  phone: boolean,
): LayoutItem[] {
  if (grid.band_rows === 0) {
    const base = normalizeVerticalFlow(before, grid, phone)
    const idx = insertionIndexAfter(base, afterKey)
    return [...base.slice(0, idx), { ...newItem }, ...base.slice(idx)]
  }
  if (before.length === 0) return [{ ...newItem }]

  const cols = grid.cols < 1 ? 1 : grid.cols
  const cur = pack(before, grid, phone)
  let [nw, nh] = dims(newItem.size, phone)
  if (nw > cols) nw = cols
  if (nh > grid.band_rows) nh = grid.band_rows

  const anchorIdx = afterKey ? before.findIndex((it) => it.key === afterKey) : -1
  if (anchorIdx >= 0) {
    const anchor = cur[anchorIdx]
    const rightX = anchor.x + anchor.w
    const targetY = Math.min(anchor.y, Math.max(0, grid.band_rows - nh))
    const rightOccupied = cur.some(
      (p) => rightX < p.x + p.w && rightX + nw > p.x && targetY < p.y + p.h && targetY + nh > p.y,
    )
    if (rightOccupied) {
      return insertRightHorizontal(before, grid, anchorIdx, newItem, phone)
    }
    const bandEnd = (Math.floor(anchor.x / cols) + 1) * cols
    const hasExtendingRight = cur.some((p) => p.x >= bandEnd && p.y < targetY + nh && p.y + p.h > targetY)
    const spot =
      rightX + nw <= bandEnd || hasExtendingRight
        ? { x: rightX, y: targetY }
        : firstFreeAfter(cur, grid, anchor.x, anchor.y, nw, nh)
    const idx = anchorIdx + 1
    const unpinned = [...before.slice(0, idx), { ...newItem }, ...before.slice(idx)]
    if (!spot) return unpinned
    if (!hasPinnedCoords(before)) {
      const flow = pack(unpinned, grid, phone)[idx]
      if (flow && flow.x === spot.x && flow.y === spot.y) return unpinned
    }
    return [...before.slice(0, idx), { ...newItem, x: spot.x, y: spot.y }, ...before.slice(idx)]
  }

  // No selection: append after the visually last block in reading order.
  let last = cur[0]
  for (let i = 1; i < cur.length; i++) {
    const p = cur[i]
    if (readsBefore(last.x, last.y, p.x, p.y, cols)) last = p
  }
  const spot = firstFreeAfter(cur, grid, last.x, last.y, nw, nh)
  const unpinned = [...before, { ...newItem }]
  if (!spot) return unpinned
  if (!hasPinnedCoords(before)) {
    const flow = pack(unpinned, grid, phone)[before.length]
    if (flow && flow.x === spot.x && flow.y === spot.y) return unpinned
  }
  return [...before, { ...newItem, x: spot.x, y: spot.y }]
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
  if (!actor) return t('edit.session.otherActor')
  if (actor === 'user') return t('edit.session.otherWindow')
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
  announce(t('edit.session.undone'))
}

export function redo(): void {
  const edit = getState().edit
  if (!edit) return
  const r = redoStep(history, edit.draft)
  if (!r) return
  history = r.history
  applyDraft(r.draft)
  syncHistory()
  announce(t('edit.session.redone'))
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
      showToast(t('edit.session.saveFailed', { error: errorText(e) }), { timeout: 8000 })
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
    showToast(t('edit.session.saveFailed', { error: errorText(e) }), { timeout: 8000 })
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
      showToast(t('edit.session.loadFailed', { error: errorText(e) }), { timeout: 8000 })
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
  if (item.kind === 'spacer') return t('tile.spacer')
  return getState().apps.find((a) => a.id === item.app_id)?.name ?? item.app_id ?? item.key
}

/** "−" on a block (or Delete / context menu): soft delete + auto-compact, with a 10 second undo toast. */
export function removeBlock(key: string): void {
  const { edit, layout } = getState()
  if (!edit) return
  const index = edit.draft.items.findIndex((it) => it.key === key)
  if (index < 0) return
  const item = edit.draft.items[index]
  const before = edit.draft
  const removed = removeFromDraft(before, key)
  const items = layout ? removeCompact(before.items, key, boardGrid(layout), layout.device === 'phone') : removed.items
  const after: LayoutDraft = { items, hidden: removed.hidden }
  updateDraft(() => after)
  const name = blockName(item)
  announce(t('edit.session.removedNamed', { name }))
  showToast(item.kind === 'spacer' ? t('edit.session.removedSpacer') : t('menu.removed', { name }), {
    actionLabel: t('menu.undo'),
    timeout: UNDO_TOAST_MS,
    onAction: () => {
      const cur = getState().edit
      if (!cur) return
      if (sameDraft(cur.draft, after)) updateDraft(() => before)
      else updateDraft((d) => reinsert(d, item, index))
    },
  })
}

/** Resizes a block in the edit draft safely, clamping y and compacting horizontal gaps. */
export function resizeBlock(key: string, size: Size): void {
  const { edit, layout } = getState()
  if (!edit) return
  updateDraft((d) => ({
    ...d,
    items: layout ? resizeSafe(d.items, key, size, boardGrid(layout), layout.device === 'phone') : resize(d.items, key, size),
  }))
}

/** One-click compaction (工具栏「补空」): defaults to shape-preserving compaction,
 *  offering a Toast 「深度拼紧」 action when tight packing yields a strictly
 *  better geometric score. */
export function compactBoard(): void {
  const { edit, layout } = getState()
  if (!edit || !layout || session.saving || session.dialog) return
  const grid = boardGrid(layout)
  const phone = layout.device === 'phone'
  const gentle = compactFill(edit.draft.items, grid, phone, 'gentle')
  const afterGentle = gentle ?? edit.draft.items
  const tight = compactFill(afterGentle, grid, phone, 'tight')
  const hasTight =
    tight !== null && layoutCompactScore(tight, grid, phone) < layoutCompactScore(afterGentle, grid, phone)
  const expectedAfterGentle = { ...edit.draft, items: afterGentle }

  const applyTight = (): void => {
    const { edit: curEdit, layout: curLayout } = getState()
    if (!curEdit || !curLayout || session.saving || session.dialog) return
    const nextTight = sameDraft(curEdit.draft, expectedAfterGentle)
      ? tight
      : compactFill(curEdit.draft.items, boardGrid(curLayout), curLayout.device === 'phone', 'tight')
    if (!nextTight) {
      showToast(t('edit.session.compactAlready'))
      return
    }
    updateDraft((d) => ({ ...d, items: nextTight }))
    announce(t('edit.session.compactTightDone'))
    showToast(t('edit.session.compactTightDone'))
  }

  if (gentle) {
    updateDraft((d) => ({ ...d, items: gentle }))
    announce(t('edit.session.compactGentleDone'))
    if (hasTight) {
      showToast(t('edit.session.compactTightened'), { actionLabel: t('edit.session.compactTight'), timeout: UNDO_TOAST_MS, onAction: applyTight })
    }
    return
  }
  if (hasTight) {
    showToast(t('edit.session.compactNoGap'), { actionLabel: t('edit.session.compactTight'), timeout: UNDO_TOAST_MS, onAction: applyTight })
    return
  }
  showToast(t('edit.session.compactAlready'))
}

export type LibraryEntry = { kind: 'app'; appId: string } | { kind: 'spacer'; size: Extract<Size, 'icon' | 's'> }

/** The grid the board on screen is packed with, as Board and useDrag derive it. */
export function boardGrid(layout: Layout): Grid {
  const base = gridFor(layout, getState().device.cls)
  const rows = getBoardGeometry().bandRows
  return rows > 0 ? { ...base, band_rows: rows } : base
}

/**
 * Adds another instance of an app (the key is app:<id>, or
 * app:<id>#<suffix> when that is taken, and the app leaves hidden), or a
 * spacer, after the focused block (or at the visual end) and focuses the new block.
 */
export function addFromLibrary(entry: LibraryEntry): void {
  const { edit, ui, layout } = getState()
  if (!edit) return
  let key: string
  let newItem: LayoutItem
  let hidden = edit.draft.hidden
  if (entry.kind === 'app') {
    key = instanceKey(entry.appId, edit.draft.items)
    newItem = { key, kind: 'app', app_id: entry.appId, size: 'icon' }
    hidden = hidden.filter((id) => id !== entry.appId)
  } else {
    key = newSpacerKey()
    newItem = { key, kind: 'spacer', size: entry.size }
  }
  const items = layout
    ? insertIntoBoard(edit.draft.items, ui.focusKey, newItem, boardGrid(layout), layout.device === 'phone')
    : (() => {
        const index = insertionIndexAfter(edit.draft.items, ui.focusKey)
        return [...edit.draft.items.slice(0, index), newItem, ...edit.draft.items.slice(index)]
      })()
  updateDraft(() => ({ items, hidden }))
  setUI({ focusKey: key })
  announce(entry.kind === 'app' ? t('edit.session.addedNamed', { name: blockName(newItem) }) : t('edit.session.addedSpacer'))
  requestAnimationFrame(() => tileElement(key)?.scrollIntoView({ block: 'nearest', inline: 'nearest' }))
}

/**
 * Removes every block and hidden entry of `appId` from `d`. Returns `d`
 * unchanged when `appId` is not present.
 */
function stripAppFromDraft(d: LayoutDraft, appId: string): LayoutDraft {
  const items = d.items.filter((it) => !(it.kind === 'app' && it.app_id === appId))
  const hidden = d.hidden.filter((id) => id !== appId)
  if (items.length === d.items.length && hidden.length === d.hidden.length) return d
  return { items, hidden }
}

function dedupHistoryDrafts(list: readonly LayoutDraft[], cur: LayoutDraft): LayoutDraft[] {
  const out: LayoutDraft[] = []
  for (const d of list) {
    if (out.length === 0 || !sameDraft(out[out.length - 1], d)) out.push(d)
  }
  while (out.length > 0 && sameDraft(out[out.length - 1], cur)) out.pop()
  return out
}

/**
 * Purges a deleted app from the active edit session (draft, origin, focusKey,
 * and undo/redo history) without recording an undo step to a non-existent app.
 */
export function purgeAppFromSession(appId: string): void {
  const { edit, ui } = getState()
  if (!edit) return
  if (ui.focusKey) {
    const focused = edit.draft.items.find((it) => it.key === ui.focusKey)
    if (focused?.kind === 'app' && focused.app_id === appId) setUI({ focusKey: null })
  }
  const nextDraft = stripAppFromDraft(edit.draft, appId)
  if (nextDraft !== edit.draft) {
    const resume = suspendHistory()
    try {
      updateDraft(() => nextDraft)
    } finally {
      resume()
    }
  }
  const latest = getState().edit?.draft ?? nextDraft
  origin = origin ? stripAppFromDraft(origin, appId) : null
  history = {
    past: dedupHistoryDrafts(
      history.past.map((d) => stripAppFromDraft(d, appId)),
      latest,
    ),
    future: dedupHistoryDrafts(
      history.future.map((d) => stripAppFromDraft(d, appId)),
      latest,
    ),
  }
  syncHistory()
}

// ---- screen reader announcements (the live region lives in EditLayer) ----

export const LIVE_REGION_ID = 'hearth-edit-live'

export function announce(text: string): void {
  const el = typeof document === 'undefined' ? null : document.getElementById(LIVE_REGION_ID)
  if (el) el.textContent = text
}
