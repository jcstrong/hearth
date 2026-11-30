import { afterEach, beforeEach, describe, test } from 'node:test'
import assert from 'node:assert/strict'
import { appKey, removeFromDraft, resize } from '../grid/order'
import type { Layout, LayoutDraft, LayoutId, LayoutItem, Size } from '../lib/types'
import { restoreSnapshotAndRefresh } from '../panels/revert'
import { enterEdit, getState, handleServerEvent, resetState, setState, updateDraft } from '../state/store'
import {
  EMPTY_HISTORY,
  HISTORY_LIMIT,
  closeDialog,
  commitEdit,
  conflictActor,
  confirmDiscard,
  editGeneration,
  getSession,
  insertionIndexAfter,
  installSession,
  isDirty,
  keepMine,
  rebaseEdit,
  record,
  recordStep,
  redo,
  redoStep,
  reinsert,
  removeBlock,
  requestExit,
  sameDraft,
  saveRequest,
  shiftIndex,
  suspendHistory,
  switchLayoutWhileEditing,
  undo,
  undoStep,
} from './session'

const app = (id: string, size: Size = 'icon'): LayoutItem => ({ key: appKey(id), kind: 'app', app_id: id, size })
const spacer = (key: string, size: Size = 'icon'): LayoutItem => ({ key, kind: 'spacer', size })
const draft = (ids: string[], hidden: string[] = []): LayoutDraft => ({ items: ids.map((id) => app(id)), hidden })
const keys = (d: LayoutDraft): string[] => d.items.map((i) => i.key.replace('app:', ''))

// ---- pure ----

test('record / undoStep / redoStep walk the history', () => {
  const d0 = draft(['a'])
  const d1 = draft(['a', 'b'])
  const d2 = draft(['b', 'a'])
  let h = record(EMPTY_HISTORY, d0)
  h = record(h, d1)
  assert.equal(h.past.length, 2)
  const u1 = undoStep(h, d2)
  assert.ok(u1)
  assert.equal(u1.draft, d1)
  const u2 = undoStep(u1.history, u1.draft)
  assert.ok(u2)
  assert.equal(u2.draft, d0)
  assert.equal(undoStep(u2.history, u2.draft), null, 'nothing left to undo')
  const r1 = redoStep(u2.history, u2.draft)
  assert.ok(r1)
  assert.equal(r1.draft, d1)
  const r2 = redoStep(r1.history, r1.draft)
  assert.ok(r2)
  assert.equal(r2.draft, d2)
  assert.equal(redoStep(r2.history, r2.draft), null)
})

test('record clears redo and keeps at most the limit', () => {
  const u = undoStep(record(EMPTY_HISTORY, draft(['a'])), draft(['b']))
  assert.ok(u)
  assert.equal(u.history.future.length, 1)
  assert.equal(record(u.history, draft(['c'])).future.length, 0)

  let h = EMPTY_HISTORY
  for (let i = 0; i < HISTORY_LIMIT + 5; i++) h = record(h, draft([`x${i}`]))
  assert.equal(h.past.length, HISTORY_LIMIT)
  assert.deepEqual(keys(h.past[0]), ['x5'], 'the oldest steps are dropped')
  assert.equal(record(EMPTY_HISTORY, draft(['a']), 1).past.length, 1)
})

test('sameDraft compares order, sizes and the hidden set', () => {
  const a = draft(['a', 'b'], ['h', 'i'])
  assert.equal(sameDraft(a, draft(['a', 'b'], ['i', 'h'])), true, 'hidden order does not matter')
  assert.equal(sameDraft(a, draft(['b', 'a'], ['h', 'i'])), false)
  assert.equal(sameDraft(a, { ...a, items: resize(a.items, appKey('a'), 'm') }), false)
  assert.equal(sameDraft(a, draft(['a', 'b'], ['h'])), false)
  assert.equal(sameDraft(a, draft(['a', 'b'], ['h', 'j'])), false)
})

test('saveRequest: base version, drops apps that no longer exist, cleans hidden', () => {
  const d: LayoutDraft = {
    items: [app('a', 'm'), spacer('spacer:1', 's'), app('gone'), app('b')],
    hidden: ['h', 'h', 'b', 'gone2'],
  }
  const req = saveRequest(d, 7, new Set(['a', 'b', 'h']))
  assert.equal(req.base_version, 7)
  assert.deepEqual(
    req.items.map((i) => [i.key, i.size]),
    [
      ['app:a', 'm'],
      ['spacer:1', 's'],
      ['app:b', 'icon'],
    ],
  )
  assert.deepEqual(req.hidden, ['h'], 'deduplicated; not on the board; known apps only')
  assert.notEqual(req.items[0], d.items[0], 'items are copies')
})

test('insertionIndexAfter', () => {
  const items = draft(['a', 'b', 'c']).items
  assert.equal(insertionIndexAfter(items, appKey('a')), 1)
  assert.equal(insertionIndexAfter(items, appKey('c')), 3)
  assert.equal(insertionIndexAfter(items, appKey('zz')), 3)
  assert.equal(insertionIndexAfter(items, null), 3)
  assert.equal(insertionIndexAfter([], undefined), 0)
})

test('reinsert puts a removed block back with its size', () => {
  const start: LayoutDraft = { items: [app('a'), app('b', 'l'), app('c')], hidden: [] }
  const removed = removeFromDraft(start, appKey('b'))
  assert.deepEqual(removed.hidden, ['b'])
  const back = reinsert(removed, app('b', 'l'), 1)
  assert.ok(sameDraft(back, start))
  assert.equal(reinsert(back, app('b', 'l'), 0), back, 'already there: unchanged')
  assert.deepEqual(keys(reinsert(removed, app('b'), 99)), ['a', 'c', 'b'], 'index clamped')
  const sp = reinsert({ items: [app('a')], hidden: ['x'] }, spacer('spacer:9'), 0)
  assert.deepEqual(sp.hidden, ['x'], 'a spacer leaves hidden alone')
})

test('shiftIndex: one place earlier / later, null at the ends', () => {
  const items = draft(['a', 'b', 'c']).items
  const cases: [string, number, number | null][] = [
    ['b', -1, 0],
    ['b', 1, 2],
    ['a', -1, null],
    ['c', 1, null],
    ['c', -1, 1],
    ['zz', 1, null],
  ]
  for (const [id, delta, want] of cases) assert.equal(shiftIndex(items, appKey(id), delta), want, `${id} ${delta}`)
})

test('conflictActor', () => {
  assert.equal(conflictActor('agent:openclaw'), 'openclaw')
  assert.equal(conflictActor('cli'), '命令行')
  assert.equal(conflictActor('user'), '另一个窗口')
  assert.equal(conflictActor(null), '其他人')
})

// ---- runtime, against the real store and a fake fetch ----
// Hooks are scoped to this describe: all test files are bundled into one, and
// root-level hooks would run around every other file's tests too.
describe('edit session runtime', () => {

  const layout = (version: number, ids: string[] = ['a', 'b', 'c']): Layout => ({
    id: 'desktop-horizontal',
    device: 'desktop',
    flow: 'horizontal',
    version,
    grid: { cols: 12, band_rows: 6 },
    items: ids.map((id) => app(id)),
    hidden: [],
    placements: [],
  })

  const vlayout = (version: number, ids: string[] = ['a', 'b']): Layout => ({
    id: 'desktop-vertical',
    device: 'desktop',
    flow: 'vertical',
    version,
    grid: { cols: 12, band_rows: 0 },
    items: ids.map((id) => app(id)),
    hidden: [],
    placements: [],
  })

  interface Call {
    method: string
    url: string
    body: unknown
  }
  let calls: Call[] = []
  let routes: (c: Call) => { status: number; body: unknown }
  let stop: () => void = () => {}
  const realFetch = globalThis.fetch

  beforeEach(() => {
    resetState()
    calls = []
    routes = () => ({ status: 404, body: { code: 'not_found', message: 'no route' } })
    globalThis.fetch = (async (url: string, init?: RequestInit) => {
      const c: Call = { method: init?.method ?? 'GET', url, body: init?.body ? JSON.parse(String(init.body)) : undefined }
      calls.push(c)
      const r = routes(c)
      return new Response(JSON.stringify(r.body), { status: r.status })
    }) as typeof fetch
    stop = installSession()
    setState({
      boot: 'ready',
      layout: layout(3),
      apps: ['a', 'b', 'c'].map((id) => ({
        id,
        name: id.toUpperCase(),
        icon: { type: 'glyph', glyph: { char: id, light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
        kind: 'service' as const,
        source: 'cli' as const,
        widgets: [],
      })),
    })
  })

  afterEach(() => {
    stop()
    resetState()
    globalThis.fetch = realFetch
  })

  const tick = () => new Promise((r) => setTimeout(r, 0))
  const saves = () => calls.filter((c) => c.method === 'PUT')

  test('session: draft changes become undo steps; undo / redo restore them', () => {
    assert.ok(enterEdit())
    assert.equal(getSession().canUndo, false)
    updateDraft((d) => ({ ...d, items: resize(d.items, appKey('a'), 'm') }))
    updateDraft((d) => removeFromDraft(d, appKey('b')))
    assert.equal(getSession().canUndo, true)
    assert.ok(isDirty())

    undo()
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'b', 'c'])
    assert.equal(getSession().canRedo, true)
    undo()
    assert.equal(getState().edit!.draft.items[0].size, 'icon')
    assert.equal(getSession().canUndo, false)
    assert.equal(isDirty(), false)
    redo()
    redo()
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'c'])
    assert.equal(getSession().canRedo, false)
  })

  test('session: a suspended stretch (a drag) is one explicit step', () => {
    enterEdit()
    const before = getState().edit!.draft
    const resume = suspendHistory()
    updateDraft((d) => ({ ...d, items: [d.items[1], d.items[0], d.items[2]] }))
    updateDraft((d) => ({ ...d, items: [d.items[1], d.items[2], d.items[0]] }))
    resume()
    assert.equal(getSession().canUndo, false, 'nothing recorded while suspended')
    recordStep(before)
    assert.equal(getSession().canUndo, true)
    undo()
    assert.equal(getState().edit!.draft, before)
    recordStep(getState().edit!.draft)
    assert.equal(getSession().canUndo, false, 'an unchanged draft records nothing')
  })

  test('session: leaving edit mode resets the history', () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    confirmDiscard()
    assert.equal(getState().edit, null)
    enterEdit()
    assert.equal(getSession().canUndo, false)
    assert.equal(getSession().canRedo, false)
  })

  test('removeBlock: soft delete with an undo toast that restores place and size', () => {
    enterEdit()
    updateDraft((d) => ({ ...d, items: resize(d.items, appKey('b'), 'l') }))
    removeBlock(appKey('b'))
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'c'])
    assert.deepEqual(getState().edit!.draft.hidden, ['b'])
    const toast = getState().ui.toast
    assert.ok(toast)
    assert.equal(toast.message, '已移除「B」')
    assert.equal(toast.timeout, 10000)
    toast.onAction?.()
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'b', 'c'])
    assert.equal(getState().edit!.draft.items[1].size, 'l')
    assert.deepEqual(getState().edit!.draft.hidden, [])
  })

  test('commit: an unchanged draft leaves without a request', async () => {
    enterEdit()
    await commitEdit()
    assert.equal(getState().edit, null)
    assert.equal(calls.length, 0)
  })

  test('commit: PUT with base_version, then the saved layout is shown', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    routes = (c) =>
      c.method === 'PUT'
        ? { status: 200, body: { status: 'applied', change_id: 'c1', result: { ...layout(4, ['b', 'c']), hidden: ['a'] } } }
        : { status: 404, body: { code: 'x', message: 'x' } }
    await commitEdit()
    const put = saves()
    assert.equal(put.length, 1)
    assert.equal(put[0].url, '/api/layouts/desktop-horizontal')
    assert.deepEqual(put[0].body, { base_version: 3, items: [app('b'), app('c')], hidden: ['a'] })
    assert.equal(getState().edit, null)
    assert.equal(getState().layout?.version, 4)
  })

  test('commit: 409 asks; 以我的为准 resubmits the same draft on the newest version', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    const version = 5
    routes = (c) => {
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-horizontal') return { status: 200, body: layout(version) }
      if (c.method === 'PUT') {
        const base = (c.body as { base_version: number }).base_version
        if (base !== version) return { status: 409, body: { code: 'layout_conflict', message: 'conflict', fix_hint: 'GET again' } }
        return { status: 200, body: { status: 'applied', result: layout(version + 1, ['a', 'b']) } }
      }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    // The agent's write arrives over SSE while editing.
    handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 5, actor: 'agent:openclaw' } })
    await tick()
    assert.equal(getState().edit?.stale, true)
    assert.equal(getSession().staleActor, 'agent:openclaw')

    await commitEdit()
    assert.deepEqual(getSession().dialog, { kind: 'conflict', actor: 'openclaw' })
    assert.ok(getState().edit, 'still editing')

    await keepMine()
    const put = saves()
    assert.equal(put.length, 2)
    assert.equal((put[1].body as { base_version: number }).base_version, 5)
    assert.deepEqual((put[1].body as LayoutDraft).items, [app('a'), app('b')])
    assert.equal(getState().edit, null)
    assert.equal(getState().layout?.version, 6)
  })

  test('commit: 409 without an event names the last layout writer', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    routes = (c) => {
      if (c.method === 'PUT') return { status: 409, body: { code: 'layout_conflict', message: 'conflict' } }
      if (c.url.startsWith('/api/changes')) return { status: 200, body: [{ id: 'x', actor: 'cli', kind: 'layout', target: 'layout:desktop-horizontal', summary: '', created_at: 0 }] }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    await commitEdit()
    assert.ok(calls.some((c) => c.url.includes('target=layout%3Adesktop-horizontal')))
    assert.deepEqual(getSession().dialog, { kind: 'conflict', actor: '命令行' })
    closeDialog()
    assert.equal(getSession().dialog, null)
    assert.ok(getState().edit)
  })

  test('commit: another error keeps editing and shows a toast', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    routes = () => ({ status: 400, body: { code: 'invalid_layout', message: '坏布局', fix_hint: '修一下' } })
    await commitEdit()
    assert.ok(getState().edit)
    assert.equal(getSession().saving, false)
    assert.equal(getState().ui.toast?.message, '保存失败：坏布局（修一下）')
  })

  test('flow switch while editing: a dirty draft is saved to its layout, then the session moves to the wanted one', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    assert.equal(getSession().canUndo, true)
    routes = (c) => {
      if (c.method === 'PUT' && c.url === '/api/layouts/desktop-horizontal')
        return { status: 200, body: { status: 'applied', change_id: 'c1', result: { ...layout(4, ['b', 'c']), hidden: ['a'] } } }
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-vertical') return { status: 200, body: vlayout(7) }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    await switchLayoutWhileEditing(() => 'desktop-vertical')
    const put = saves()
    assert.equal(put.length, 1, 'the draft is committed once, to the layout it belongs to')
    assert.equal((put[0].body as { base_version: number }).base_version, 3)
    assert.equal(getState().layout?.id, 'desktop-vertical')
    const edit = getState().edit
    assert.ok(edit, 'edit mode continues')
    assert.deepEqual(keys(edit.draft), ['a', 'b'], 'the draft restarts from the wanted layout')
    assert.equal(edit.baseVersion, 7)
    assert.equal(edit.stale, false)
    assert.equal(isDirty(), false)
    assert.equal(getSession().canUndo, false, 'the history of the old layout is dropped')
  })

  test('flow switch while editing: a clean draft switches without saving', async () => {
    enterEdit()
    routes = (c) =>
      c.method === 'GET' && c.url === '/api/layouts/desktop-vertical'
        ? { status: 200, body: vlayout(2) }
        : { status: 404, body: { code: 'x', message: 'x' } }
    await switchLayoutWhileEditing(() => 'desktop-vertical')
    assert.equal(saves().length, 0)
    assert.equal(getState().layout?.id, 'desktop-vertical')
    assert.deepEqual(keys(getState().edit!.draft), ['a', 'b'])
    assert.equal(getState().edit!.baseVersion, 2)
  })

  test('flow switch while editing: a conflict stops the switch and asks', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('c')))
    routes = (c) =>
      c.method === 'PUT'
        ? { status: 409, body: { code: 'layout_conflict', message: 'conflict' } }
        : { status: 404, body: { code: 'x', message: 'x' } }
    await switchLayoutWhileEditing(() => 'desktop-vertical')
    assert.deepEqual(getSession().dialog, { kind: 'conflict', actor: '其他人' })
    assert.equal(getState().layout?.id, 'desktop-horizontal', 'the board stays')
    assert.ok(getState().edit)
    assert.equal(getState().edit!.draft.items.length, 2)
  })

  test('flow switch while editing: flipping back during the save keeps everything consistent', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    let wanted: LayoutId = 'desktop-vertical'
    routes = (c) => {
      if (c.method === 'PUT' && c.url === '/api/layouts/desktop-horizontal') {
        wanted = 'desktop-horizontal' // the user flips back while the save is out
        return { status: 200, body: { status: 'applied', change_id: 'c1', result: { ...layout(4, ['b', 'c']), hidden: ['a'] } } }
      }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }
    await switchLayoutWhileEditing(() => wanted)
    assert.equal(getState().layout?.id, 'desktop-horizontal')
    assert.equal(getState().layout?.version, 4)
    const edit = getState().edit
    assert.ok(edit)
    assert.equal(edit.baseVersion, 4, 'the session continues from the saved state')
    assert.equal(isDirty(), false)
    assert.equal(calls.filter((c) => c.method === 'GET').length, 0, 'the other layout is never loaded')
  })

  test('requestExit: leaves when clean, asks when dirty', () => {
    enterEdit()
    requestExit()
    assert.equal(getState().edit, null)
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    requestExit()
    assert.deepEqual(getSession().dialog, { kind: 'discard' })
    assert.ok(getState().edit)
    confirmDiscard()
    assert.equal(getState().edit, null)
    assert.equal(getSession().dialog, null)
  })

  test('rebaseEdit: updates draft, baseVersion (including version 0), clears history and stale, and increments generation', () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    updateDraft((d) => removeFromDraft(d, appKey('b')))
    undo()
    handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 4, actor: 'cli' } })
    assert.equal(getSession().canUndo, true)
    assert.equal(getSession().canRedo, true)
    assert.equal(getSession().staleActor, 'cli')
    assert.equal(getState().edit?.stale, true)
    assert.equal(isDirty(), true)
    const genBefore = editGeneration()

    const restored = { ...layout(0, ['c', 'a']), hidden: ['b'] }
    rebaseEdit(restored)

    const edit = getState().edit
    assert.ok(edit, 'edit mode stays open')
    assert.deepEqual(keys(edit.draft), ['c', 'a'])
    assert.deepEqual(edit.draft.hidden, ['b'])
    assert.equal(edit.baseVersion, 0)
    assert.equal(edit.stale, false)
    assert.equal(isDirty(), false)
    assert.equal(getSession().canUndo, false)
    assert.equal(getSession().canRedo, false)
    assert.equal(getSession().staleActor, null)
    assert.equal(editGeneration(), genBefore + 1)
  })

  test('rebaseEdit: no-op when not editing', () => {
    assert.equal(getState().edit, null)
    const genBefore = editGeneration()
    rebaseEdit(layout(5, ['a']))
    assert.equal(getState().edit, null)
    assert.equal(editGeneration(), genBefore)
  })

  test('restoreSnapshotAndRefresh: while editing, rebases draft immediately without leaving edit mode', async () => {
    enterEdit()
    updateDraft((d) => removeFromDraft(d, appKey('a')))
    handleServerEvent({ type: 'layout.changed', data: { layout_id: 'desktop-horizontal', version: 4, actor: 'cli' } })
    assert.equal(isDirty(), true)
    assert.equal(getSession().canUndo, true)

    const restoredLayout = { ...layout(2, ['c', 'b']), hidden: ['a'] }
    routes = (c) => {
      if (c.method === 'POST' && c.url === '/api/snapshots/snp_1/restore')
        return {
          status: 200,
          body: {
            status: 'applied',
            change_id: 'ch_1',
            result: { snapshot: { id: 'snp_1' }, pre_restore: { id: 'snp_pre' }, changes: [{ id: 'ch_1' }] },
          },
        }
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-horizontal') return { status: 200, body: restoredLayout }
      if (c.method === 'GET' && c.url.startsWith('/api/changes')) return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/theme') return { status: 200, body: { version: 1, preset: 'default', palette: 'warm', params: { flow: 'horizontal', gap: 12, band_rows: 0 } } }
      if (c.method === 'GET' && c.url === '/api/apps') return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/settings') return { status: 200, body: { display_name: '' } }
      if (c.method === 'GET' && c.url === '/api/system/info') return { status: 200, body: { version: '1', display_name: 'Hearth' } }
      if (c.method === 'GET' && c.url === '/api/snapshots') return { status: 200, body: [] }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }

    await restoreSnapshotAndRefresh('snp_1')

    assert.deepEqual(keys({ items: getState().layout!.items, hidden: getState().layout!.hidden }), ['c', 'b'])
    const edit = getState().edit
    assert.ok(edit, 'edit mode remains open')
    assert.deepEqual(keys(edit.draft), ['c', 'b'])
    assert.deepEqual(edit.draft.hidden, ['a'])
    assert.equal(edit.baseVersion, 2)
    assert.equal(edit.stale, false)
    assert.equal(isDirty(), false)
    assert.equal(getSession().canUndo, false)
    assert.equal(getSession().staleActor, null)
  })

  test('restoreSnapshotAndRefresh: when not editing, refreshes layout and stays out of edit mode', async () => {
    const restoredLayout = layout(1, ['b', 'a'])
    routes = (c) => {
      if (c.method === 'POST' && c.url === '/api/snapshots/snp_1/restore')
        return {
          status: 200,
          body: {
            status: 'applied',
            change_id: 'ch_1',
            result: { snapshot: { id: 'snp_1' }, pre_restore: { id: 'snp_pre' }, changes: [{ id: 'ch_1' }] },
          },
        }
      if (c.method === 'GET' && c.url === '/api/layouts/desktop-horizontal') return { status: 200, body: restoredLayout }
      if (c.method === 'GET' && c.url.startsWith('/api/changes')) return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/theme') return { status: 200, body: { version: 1, preset: 'default', palette: 'warm', params: { flow: 'horizontal', gap: 12, band_rows: 0 } } }
      if (c.method === 'GET' && c.url === '/api/apps') return { status: 200, body: [] }
      if (c.method === 'GET' && c.url === '/api/settings') return { status: 200, body: { display_name: '' } }
      if (c.method === 'GET' && c.url === '/api/system/info') return { status: 200, body: { version: '1', display_name: 'Hearth' } }
      if (c.method === 'GET' && c.url === '/api/snapshots') return { status: 200, body: [] }
      return { status: 404, body: { code: 'x', message: 'x' } }
    }

    await restoreSnapshotAndRefresh('snp_1')
    assert.equal(getState().edit, null)
    assert.deepEqual(keys({ items: getState().layout!.items, hidden: getState().layout!.hidden }), ['b', 'a'])
  })
})
