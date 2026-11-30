// Snapshots for the mock (变更自动快照): the three /api/snapshots routes.
// mock.ts owns the db and the route table and hands this file what it needs
// through SnapshotHost; nothing here imports mock.ts, so the two never form
// an import cycle. The hash is an FNV-1a of the state's JSON where the server
// computes a sha256, and there is no debounce loop: the first time the
// snapshots are asked for, the mock starts with two.
import type {
  Change,
  IconDef,
  LayoutId,
  LayoutItem,
  Mode,
  Palette,
  Snapshot,
  SnapshotDetail,
  SnapshotOrigin,
  SnapshotRestore,
  SnapshotState,
  ThemeParams,
  TokenSet,
} from './types'
import type { MockApp } from './mock-v1'

/** One stored snapshot: the list entry without `current`, plus the state. Oldest first in the db. */
export interface StoredSnapshot {
  id: string
  hash: string
  summary: string
  origin: SnapshotOrigin
  created_at: number
  updated_at: number
  state: SnapshotState
}

/** The part of the mock's db a snapshot is made of, and where it keeps them. */
export interface SnapshotDb {
  apps: MockApp[]
  appearance: Record<string, { name?: string; icon?: IconDef }>
  layouts: Partial<Record<LayoutId, { version: number; items: LayoutItem[]; hidden: string[] }>>
  theme: { version: number; params: ThemeParams }
  palettes: Palette[]
  settings: { display_name: string; favicon: string; version: number }
  /** Oldest first. */
  snapshots: StoredSnapshot[]
}

/** What mock.ts lends this file: its readers of the home screen and its writers of changes. */
export interface SnapshotHost {
  db: SnapshotDb
  /** The layout as it is shown: stored, generated from its source, or filled with new apps. */
  effective: (id: LayoutId) => { items: LayoutItem[]; hidden: string[] }
  /** An app's name with its appearance override applied. */
  appName: (id: string) => string
  tokens: (params: ThemeParams, mode: Mode, palettes: Palette[]) => TokenSet
  /** The state behind a change target, as the mock records it before and after a write. */
  snapshotOf: (target: string) => unknown
  record: (actor: string, kind: Change['kind'], target: string, summary: string, before: unknown, after: unknown) => Change
  announce: (kind: Change['kind'], target: string, actor: string) => void
  /** An event for every client, sent once the request is through. */
  queue: (type: string, data: unknown) => void
  fail: (status: number, code: string, message: string, fixHint: string) => never
}

export interface SnapshotsApi {
  /** GET /api/snapshots */
  list(): Snapshot[]
  /** GET /api/snapshots/{id} */
  get(id: string): SnapshotDetail
  /** POST /api/snapshots/{id}/restore; the caller wraps it in its transaction. */
  restore(id: string): SnapshotRestore
}

const LAYOUTS: LayoutId[] = ['desktop-horizontal', 'desktop-vertical', 'phone-vertical', 'phone-horizontal']
const LAYOUT_LABEL: Record<LayoutId, string> = {
  'desktop-horizontal': '桌面横向',
  'desktop-vertical': '桌面纵向',
  'phone-vertical': '手机',
  'phone-horizontal': '手机横屏',
}
const SCHEME_NAMES: Record<string, string> = { ink: '纸墨', celadon: '青瓷', ultramarine: '群青', dusk: '暮紫' }
/** As many as the server keeps: a new one makes the oldest give way. */
const MAX_SNAPSHOTS = 10

const same = (a: unknown, b: unknown): boolean => JSON.stringify(a) === JSON.stringify(b)

/** A palette with its keys in a fixed order, so equal palettes hash the same. */
function paletteOf(p: Palette): Palette {
  const out: Palette = { id: p.id, name: p.name, kind: p.kind, builtin: false, neutral: { hue: p.neutral.hue, chroma: p.neutral.chroma } }
  if (p.accent) {
    const a = p.accent
    out.accent = { hue: a.hue, chroma: a.chroma, ...(a.chroma_dark ? { chroma_dark: a.chroma_dark } : {}), light_l: a.light_l, dark_l: a.dark_l }
  }
  return out
}

/** FNV-1a (64 bit) of the state's JSON, as hex. */
export function stateHash(state: SnapshotState): string {
  let h = 0xcbf29ce484222325n
  for (const byte of new TextEncoder().encode(JSON.stringify(state))) {
    h ^= BigInt(byte)
    h = (h * 0x100000001b3n) & 0xffffffffffffffffn
  }
  return h.toString(16).padStart(16, '0')
}

/** The home screen's decoration right now: what a snapshot keeps. */
export function snapshotState(h: Pick<SnapshotHost, 'db' | 'effective' | 'appName'>): SnapshotState {
  const { db } = h
  return {
    layouts: LAYOUTS.map((id) => {
      const { items, hidden } = h.effective(id)
      return { id, stored: db.layouts[id] !== undefined, items: structuredClone(items), hidden: [...hidden] }
    }),
    theme: { ...db.theme.params },
    palettes: db.palettes.map(paletteOf),
    settings: { display_name: db.settings.display_name, favicon: db.settings.favicon },
    apps: db.apps.map((a) => ({
      id: a.id,
      name: h.appName(a.id),
      icon: { ...(db.appearance[a.id]?.icon ?? {}) },
      description: a.description ?? '',
    })),
  }
}

/** One line for the list: the palette, the blocks of the desktop board, the apps. */
export function snapshotSummary(state: SnapshotState): string {
  const board = state.theme.flow === 'vertical' ? 'desktop-vertical' : 'desktop-horizontal'
  const blocks = state.layouts.find((l) => l.id === board)?.items.length ?? 0
  const scheme = SCHEME_NAMES[state.theme.scheme] ?? state.palettes.find((p) => p.id === state.theme.scheme)?.name ?? state.theme.scheme
  return `${scheme} · ${blocks} 块 · ${state.apps.length} 个应用`
}

/**
 * A plausible earlier state than the one now: another palette, rounder corners,
 * one block enlarged, one app renamed. All three layouts are given a row of
 * their own, so the state is one the home screen can be exactly again.
 */
function earlierState(cur: SnapshotState): SnapshotState {
  const s = structuredClone(cur)
  s.theme = { ...s.theme, scheme: 'dusk', radius: 20, gap: 16 }
  for (const l of s.layouts) l.stored = true
  const board = s.layouts[0]
  const at = board.items.findIndex((it) => it.app_id === 'immich')
  if (at >= 0) board.items[at] = { ...board.items[at], size: 'l' }
  const ollama = s.apps.find((a) => a.id === 'ollama')
  if (ollama) ollama.name = 'Ollama · 本地模型'
  s.settings = { ...s.settings, display_name: '家里的服务器' }
  return s
}

function newSnapshotId(): string {
  const alphabet = 'abcdefghijklmnopqrstuvwxyz234567'
  let s = 'snp_'
  for (let i = 0; i < 10; i++) s += alphabet[Math.floor(Math.random() * 32)]
  return s
}

/** The three snapshot routes over one host. */
export function snapshotsApi(h: SnapshotHost): SnapshotsApi {
  const { db } = h

  // The mock has no debounce loop: the first time the snapshots are asked
  // for it starts with two, the home screen as it is and an earlier one.
  const seed = (): void => {
    if (db.snapshots.length > 0) return
    const now = Date.now()
    const cur = snapshotState(h)
    put(earlierState(cur), 'auto', now - 2 * 3600_000)
    put(cur, 'auto', now - 10 * 60_000)
  }

  /** Stores a state. One that is a snapshot already is not written twice: it becomes the newest, current as of now. */
  function put(state: SnapshotState, origin: SnapshotOrigin, now: number): StoredSnapshot {
    const hash = stateHash(state)
    const at = db.snapshots.findIndex((s) => s.hash === hash)
    if (at >= 0) {
      const [s] = db.snapshots.splice(at, 1)
      s.updated_at = now
      db.snapshots.push(s)
      return s
    }
    const s: StoredSnapshot = {
      id: newSnapshotId(),
      hash,
      summary: snapshotSummary(state),
      origin,
      created_at: now,
      updated_at: now,
      state,
    }
    db.snapshots.push(s)
    if (db.snapshots.length > MAX_SNAPSHOTS) db.snapshots.splice(0, db.snapshots.length - MAX_SNAPSHOTS)
    return s
  }

  const view = (s: StoredSnapshot, current: string): Snapshot => ({
    id: s.id,
    hash: s.hash,
    summary: s.summary,
    origin: s.origin,
    created_at: s.created_at,
    updated_at: s.updated_at,
    current: s.hash === current,
  })

  const list = (): Snapshot[] => {
    seed()
    const current = stateHash(snapshotState(h))
    return db.snapshots.slice().reverse().map((s) => view(s, current))
  }

  const find = (id: string): StoredSnapshot =>
    db.snapshots.find((s) => s.id === id) ?? h.fail(404, 'snapshot_not_found', `没有快照 ${id}`, 'GET /api/snapshots 列出快照')

  return {
    list,
    get(id) {
      seed()
      const s = find(id)
      return {
        ...view(s, stateHash(snapshotState(h))),
        state: s.state,
        tokens: {
          light: h.tokens(s.state.theme, 'light', s.state.palettes),
          dark: h.tokens(s.state.theme, 'dark', s.state.palettes),
          night: h.tokens(s.state.theme, 'night', s.state.palettes),
        },
      }
    },
    restore(id) {
      seed()
      const s = find(id)
      const w = s.state
      const now = Date.now()
      // What is about to be replaced is kept first.
      const pre = put(snapshotState(h), 'pre-restore', now)
      const changes: Change[] = []
      // `always` is for a layout that only gains or loses a row of its own:
      // the board looks the same, but from now on it does not follow its source.
      const act = (kind: Change['kind'], target: string, summary: string, write: () => void, always = false): void => {
        const before = h.snapshotOf(target)
        write()
        const after = h.snapshotOf(target)
        if (always || !same(before, after)) changes.push(h.record('user', kind, target, summary, before, after))
        h.announce(kind, target, 'user')
      }
      // 1. The palettes the snapshot has come back first: the theme may point at them.
      for (const p of w.palettes) {
        const cur = db.palettes.find((x) => x.id === p.id)
        if (cur && same(paletteOf(cur), p)) continue
        const copy = structuredClone(p)
        act('palette', `palette:${p.id}`, `还原快照：配色 ${p.name}`, () => {
          db.palettes = [...db.palettes.filter((x) => x.id !== p.id), copy]
        })
      }
      // 2. The theme.
      if (!same(db.theme.params, w.theme)) {
        const params = { ...w.theme }
        act('theme', 'theme', '还原快照：主题', () => {
          db.theme = { version: db.theme.version + 1, params }
        })
      }
      // 3. Palettes the snapshot does not have, once the theme no longer uses them.
      for (const p of [...db.palettes]) {
        if (w.palettes.some((x) => x.id === p.id)) continue
        act('palette', `palette:${p.id}`, `还原快照：移除配色 ${p.name}`, () => {
          db.palettes = db.palettes.filter((x) => x.id !== p.id)
        })
      }
      // 4. The layouts, in display order so one that follows its source comes after it.
      const alive = (appId: string | undefined): boolean => db.apps.some((a) => a.id === appId)
      for (const l of w.layouts) {
        const row = db.layouts[l.id]
        const target = `layout:${l.id}`
        if (!l.stored) {
          if (row) act('layout', target, `还原快照：布局 ${LAYOUT_LABEL[l.id]}，恢复跟随来源`, () => void delete db.layouts[l.id], true)
          continue
        }
        const items = l.items.filter((it) => it.kind === 'spacer' || alive(it.app_id))
        const hidden = l.hidden.filter(alive)
        if (row && same(row.items, items) && same(row.hidden, hidden)) continue
        const version = (row?.version ?? 0) + 1
        act('layout', target, `还原快照：布局 ${LAYOUT_LABEL[l.id]}`, () => {
          db.layouts[l.id] = { version, items: structuredClone(items), hidden }
        }, !row)
      }
      // 5. How each app looks; an app that is gone since is left out.
      for (const a of w.apps) {
        const app = db.apps.find((x) => x.id === a.id)
        if (!app) continue
        const o = db.appearance[a.id] ?? {}
        if (h.appName(a.id) === a.name && same(o.icon ?? {}, a.icon) && (app.description ?? '') === a.description) continue
        const description = a.description || undefined
        act('app', `app:${a.id}`, `还原快照：${a.name} 的信息`, () => {
          db.appearance[a.id] = { ...o, name: a.name, icon: { ...a.icon } }
          app.description = description
        })
      }
      // 6. The name and the favicon.
      if (db.settings.display_name !== w.settings.display_name || db.settings.favicon !== w.settings.favicon) {
        const { display_name, favicon } = w.settings
        const version = db.settings.version + 1
        act('settings', 'settings', '还原快照：主屏设置', () => {
          db.settings = { display_name, favicon, version }
        })
      }
      // The restored snapshot counts as current again from now on, a moment
      // after the one it replaced, so it leads the list.
      const after = snapshotState(h)
      if (stateHash(after) === s.hash) put(after, s.origin, now + 1)
      h.queue('snapshots.changed', { count: db.snapshots.length })
      const all = list()
      return {
        snapshot: all.find((x) => x.hash === s.hash) ?? view(s, s.hash),
        pre_restore: all.find((x) => x.id === pre.id) ?? { ...view(pre, pre.hash), current: false },
        changes,
      }
    },
  }
}
