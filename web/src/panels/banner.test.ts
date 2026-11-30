import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Change } from '../lib/types'
import { MERGE_WINDOW_MS, laterChangesOnTarget, mergeIntoGroup, planRevertAll } from './banner'

const SEC = 1000
const ch = (id: string, actor: string, target: string, at: number, extra: Partial<Change> = {}): Change => ({
  id,
  actor,
  kind: target.startsWith('layout') ? 'layout' : 'theme',
  target,
  summary: `s-${id}`,
  created_at: at,
  ...extra,
})

test('mergeIntoGroup: a first agent change starts a group', () => {
  const g = mergeIntoGroup(null, ch('1', 'agent:a', 'theme', 0))
  assert.deepEqual(g, { agent: 'a', changes: [ch('1', 'agent:a', 'theme', 0)] })
})

test('mergeIntoGroup: same agent within two minutes joins; the window slides with the latest change', () => {
  let g = mergeIntoGroup(null, ch('1', 'agent:a', 'theme', 0))
  g = mergeIntoGroup(g, ch('2', 'agent:a', 'layout:x', 100 * SEC))
  g = mergeIntoGroup(g, ch('3', 'agent:a', 'theme', 210 * SEC)) // 110 s after the previous one
  assert.equal(g?.changes.length, 3)
  assert.deepEqual(
    g?.changes.map((c) => c.id),
    ['1', '2', '3'],
  )
})

test('mergeIntoGroup: a gap of more than two minutes starts a new group', () => {
  let g = mergeIntoGroup(null, ch('1', 'agent:a', 'theme', 0))
  g = mergeIntoGroup(g, ch('2', 'agent:a', 'theme', MERGE_WINDOW_MS)) // exactly on the edge: still merged
  assert.equal(g?.changes.length, 2)
  g = mergeIntoGroup(g, ch('3', 'agent:a', 'theme', MERGE_WINDOW_MS + MERGE_WINDOW_MS + 1))
  assert.deepEqual(
    g?.changes.map((c) => c.id),
    ['3'],
  )
})

test('mergeIntoGroup: another agent starts a new group', () => {
  let g = mergeIntoGroup(null, ch('1', 'agent:a', 'theme', 0))
  g = mergeIntoGroup(g, ch('2', 'agent:b', 'theme', 5 * SEC))
  assert.equal(g?.agent, 'b')
  assert.equal(g?.changes.length, 1)
})

test('mergeIntoGroup: changes by the user or the CLI do not touch the group', () => {
  const g = mergeIntoGroup(null, ch('1', 'agent:a', 'theme', 0))
  assert.equal(mergeIntoGroup(g, ch('2', 'user', 'theme', SEC)), g)
  assert.equal(mergeIntoGroup(g, ch('3', 'cli', 'theme', SEC)), g)
  assert.equal(mergeIntoGroup(null, ch('4', 'user', 'theme', 0)), null)
})

test('mergeIntoGroup: the same change twice is ignored', () => {
  const c = ch('1', 'agent:a', 'theme', 0)
  const g = mergeIntoGroup(null, c)
  assert.equal(mergeIntoGroup(g, c), g)
})

// Store list, newest first.
//   7 user    theme            (after the group, same target as 3)
//   6 agent:a layout:x
//   5 user    layout:y
//   4 agent:a theme
//   3 agent:a theme
//   2 agent:a layout:x
//   1 user    layout:x
const list: Change[] = [
  ch('7', 'user', 'theme', 70),
  ch('6', 'agent:a', 'layout:x', 60),
  ch('5', 'user', 'layout:y', 50),
  ch('4', 'agent:a', 'theme', 40),
  ch('3', 'agent:a', 'theme', 30),
  ch('2', 'agent:a', 'layout:x', 20),
  ch('1', 'user', 'layout:x', 10),
]
const byId = (id: string): Change => list.find((c) => c.id === id) as Change

test('laterChangesOnTarget', () => {
  const cases: [string, number][] = [
    ['7', 0],
    ['6', 0],
    ['5', 0],
    ['4', 1], // 7 on theme
    ['3', 2], // 4 and 7
    ['2', 1], // 6
    ['1', 2], // 2 and 6
  ]
  for (const [id, want] of cases) assert.equal(laterChangesOnTarget(list, byId(id)), want, `change ${id}`)
})

test('laterChangesOnTarget: a change that fell off the list is counted by time', () => {
  assert.equal(laterChangesOnTarget(list, ch('gone', 'agent:a', 'theme', 35)), 2) // 4 and 7
})

test('planRevertAll: earliest change of each target, cascade over the rest', () => {
  const group = [byId('2'), byId('3'), byId('4'), byId('6')]
  const plan = planRevertAll(group, list)
  assert.deepEqual(plan.ids, ['2', '3'])
  // Foreign changes after those: 7 on theme. (5 is on layout:y, not touched.)
  assert.equal(plan.foreign, 1)
})

test('planRevertAll: nothing foreign when the group is the tail of every target', () => {
  const only = list.slice(1, 5) // 6, 5, 4, 3 -> group of agent changes 3, 4, 6
  const plan = planRevertAll([byId('3'), byId('4'), byId('6')], only)
  assert.deepEqual(plan.ids, ['3', '6'])
  assert.equal(plan.foreign, 0)
})

test('planRevertAll: reverted changes are skipped, and reverted state comes from the store', () => {
  const marked = list.map((c) => (c.id === '3' ? { ...c, reverted_by: '9' } : c))
  const group = [byId('3'), byId('4')] // the event copies carry no reverted_by
  const plan = planRevertAll(group, marked)
  assert.deepEqual(plan.ids, ['4']) // 3 is already reverted; 4 is the earliest live change on theme
  assert.equal(plan.foreign, 1)
})

test('planRevertAll: everything reverted means nothing to do', () => {
  const marked = list.map((c) => ({ ...c, reverted_by: '9' }))
  assert.deepEqual(planRevertAll([byId('2'), byId('3')], marked), { ids: [], foreign: 0 })
})

test('planRevertAll: empty group', () => {
  assert.deepEqual(planRevertAll([], list), { ids: [], foreign: 0 })
})
