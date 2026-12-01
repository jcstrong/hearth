import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { HomeApp } from '../lib/types'
import { initialView, routeEquals, sideEntries, titleFor } from './nav'

const app = (id: string, name: string): HomeApp => ({
  id,
  name,
  icon: {
    type: 'glyph',
    glyph: {
      char: name[0],
      light: { bg: '', fg: '' },
      dark: { bg: '', fg: '' },
    },
  },
  kind: 'builtin',
  source: 'builtin',
  widgets: [],
})

test('sideEntries: two groups with the fixed pages, then every app', () => {
  const groups = sideEntries([app('jjz', '进京证管家'), app('system', '机器状态')])
  assert.equal(groups.length, 2)
  assert.equal(groups[0].label, 'Hearth')
  assert.deepEqual(
    groups[0].entries.map((e) => e.label),
    ['通用', '通知', '网络与远程访问', '诊断'],
  )
  assert.deepEqual(
    groups[0].entries.map((e) => e.route.page),
    ['general', 'notify', 'network', 'diagnostics'],
  )
  assert.ok(groups[0].entries.every((e) => e.app === undefined))
  assert.deepEqual(
    groups[0].entries.map((e) => e.icon),
    ['general', 'notify', 'network', 'diagnostics'],
    'each Hearth entry names its icon',
  )
  assert.equal(groups[1].label, '应用')
  assert.deepEqual(
    groups[1].entries.map((e) => e.label),
    ['机器状态', '进京证管家'],
  )
})

test('sideEntries: apps are sorted by name, zh-Hans-CN collation', () => {
  const names = ['中', 'b', '进', 'a', '阿', '家']
  const sorted = sideEntries(names.map((n, i) => app(`id${i}`, n)))[1].entries.map((e) => e.label)
  // The comparator is the spec (batch plan §3.3): the entries come out in
  // localeCompare('zh-Hans-CN') order — which script family leads differs
  // between ICU builds, so pin the order itself, not a hardcoded sequence.
  assert.equal(new Set(sorted).size, names.length, 'a permutation of the input')
  for (let i = 1; i < sorted.length; i++) {
    assert.ok(sorted[i - 1].localeCompare(sorted[i], 'zh-Hans-CN') <= 0, `${sorted[i - 1]} sorts before ${sorted[i]}`)
  }
  assert.ok(sorted.indexOf('阿') < sorted.indexOf('家'), '阿 (ā) before 家 (jiā)')
  assert.ok(sorted.indexOf('家') < sorted.indexOf('进'), '家 (jiā) before 进 (jìn)')
  assert.ok(sorted.indexOf('进') < sorted.indexOf('中'), '进 (jìn) before 中 (zhōng)')
  assert.ok(sorted.indexOf('a') < sorted.indexOf('b'), 'a before b')
  // the entry keeps the app and its route
  const first = sideEntries([app('a', 'a'), app('b', 'b')])[1].entries[0]
  assert.equal(first.app?.id, 'a')
  assert.deepEqual(first.route, { page: 'app', appId: 'a' })
})

test('sideEntries: the input array is not reordered', () => {
  const apps = [app('x', '乙'), app('a', '甲')]
  sideEntries(apps)
  assert.deepEqual(
    apps.map((a) => a.id),
    ['x', 'a'],
  )
})

test('titleFor: every row of the table (batch plan §3.3)', () => {
  const apps = [app('jjz', '进京证管家')]
  const table: { name: string; route: Parameters<typeof titleFor>[0]; want: string }[] = [
    { name: 'general', route: { page: 'general' }, want: '通用' },
    { name: 'notify', route: { page: 'notify' }, want: '通知' },
    { name: 'network', route: { page: 'network' }, want: '网络与远程访问' },
    { name: 'diagnostics', route: { page: 'diagnostics' }, want: '诊断' },
    { name: 'app', route: { page: 'app', appId: 'jjz' }, want: '进京证管家' },
    { name: 'app gone', route: { page: 'app', appId: 'nope' }, want: '应用' },
    { name: 'spacer', route: { page: 'spacer', key: 'spacer:ab12cd34' }, want: '把留白块变成应用' },
    { name: 'manual', route: { page: 'manual' }, want: '手动添加应用' },
  ]
  for (const t of table) assert.equal(titleFor(t.route, apps), t.want, t.name)
})

test('initialView: general opens on the list, everything else on the detail', () => {
  assert.equal(initialView({ page: 'general' }), 'list')
  assert.equal(initialView({ page: 'notify' }), 'detail')
  assert.equal(initialView({ page: 'network' }), 'detail')
  assert.equal(initialView({ page: 'diagnostics' }), 'detail')
  assert.equal(initialView({ page: 'app', appId: 'jjz' }), 'detail')
  assert.equal(initialView({ page: 'spacer', key: 'spacer:ab12cd34' }), 'detail')
  assert.equal(initialView({ page: 'manual' }), 'detail')
})

test('routeEquals', () => {
  const g = { page: 'general' } as const
  assert.ok(routeEquals(g, { page: 'general' }), 'same page, new objects')
  assert.ok(routeEquals(null, null), 'both closed')
  assert.ok(!routeEquals(null, g), 'closed vs open')
  assert.ok(!routeEquals(g, null), 'open vs closed')
  assert.ok(!routeEquals(g, { page: 'notify' }), 'different pages')
  assert.ok(!routeEquals({ page: 'app', appId: 'jjz' }, { page: 'app', appId: 'immich' }), 'different app ids')
  assert.ok(routeEquals({ page: 'app', appId: 'jjz' }, { page: 'app', appId: 'jjz' }), 'same app id')
  assert.ok(
    !routeEquals({ page: 'spacer', key: 'spacer:ab12cd34' }, { page: 'spacer', key: 'spacer:ff99ee00' }),
    'different spacer keys',
  )
  assert.ok(
    routeEquals({ page: 'spacer', key: 'spacer:ab12cd34' }, { page: 'spacer', key: 'spacer:ab12cd34' }),
    'same spacer key',
  )
  assert.ok(routeEquals({ page: 'manual' }, { page: 'manual' }), 'same manual page')
  assert.ok(!routeEquals({ page: 'manual' }, g), 'manual vs general')
})
