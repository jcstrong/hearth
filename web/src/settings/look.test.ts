import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { ThemeParams } from '../lib/types'
import { CARDS, FLOWS, ICONS, MODES, cardLabel, lookSummary, modeLabel, neutralLabel } from './look'

test('the mode choices: system first, then the three forced looks, night last', () => {
  assert.deepEqual(
    MODES.map((m) => `${m.value}=${m.label}`),
    ['system=跟随系统', 'light=亮色', 'dark=暗色', 'night=夜间'],
  )
  assert.deepEqual(CARDS.map((c) => `${c.value}=${c.label}`), ['tonal=色阶', 'raised=浮起', 'outline=描边'])
  assert.deepEqual(ICONS.map((c) => `${c.value}=${c.label}`), ['color=原色', 'mono=单色'])
  assert.deepEqual(FLOWS.map((c) => `${c.value}=${c.label}`), ['horizontal=横向滚动', 'vertical=纵向滚动'])
})

test('labels', () => {
  assert.equal(modeLabel('night'), '夜间')
  assert.equal(modeLabel('system'), '跟随系统')
  assert.equal(cardLabel('tonal'), '色阶')
  assert.equal(neutralLabel('auto', {}), '随方案')
  assert.equal(neutralLabel('warm', { warm: '暖' }), '暖')
  assert.equal(neutralLabel('gone', {}), 'gone', 'an id nobody knows is shown as it is')
})

test('lookSummary: the one line of current values', () => {
  const p: ThemeParams = {
    scheme: 'ink',
    neutral: 'auto',
    card: 'tonal',
    radius: 12,
    gap: 12,
    icons: 'color',
    mode: 'system',
    flow: 'horizontal',
  }
  assert.equal(lookSummary(p, '纸墨'), '纸墨 · 色阶 · 圆角 12 · 间距 12')
  assert.equal(lookSummary({ ...p, card: 'outline', radius: 20, gap: 8 }, '青瓷'), '青瓷 · 描边 · 圆角 20 · 间距 8')
})
