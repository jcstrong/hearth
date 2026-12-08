import { test } from 'node:test'
import assert from 'node:assert/strict'
import { actorLabel, agentOf, formatTime, kindLabel, parseIntInRange, shortUrl } from './format'

test('agentOf', () => {
  const cases: [string, string | null][] = [
    ['agent:claude-code', 'claude-code'],
    ['agent:a', 'a'],
    ['agent:', null],
    ['user', null],
    ['cli', null],
    ['xagent:foo', null],
  ]
  for (const [actor, want] of cases) assert.equal(agentOf(actor), want, actor)
})

test('actorLabel', () => {
  assert.equal(actorLabel('user'), '我')
  assert.equal(actorLabel('cli'), '命令行')
  assert.equal(actorLabel('agent:openclaw'), 'openclaw')
  assert.equal(actorLabel('something'), 'something')
})

test('kindLabel', () => {
  assert.equal(kindLabel('layout'), '主屏布局')
  assert.equal(kindLabel('theme'), '主题')
  assert.equal(kindLabel('palette'), '配色')
  assert.equal(kindLabel('appearance'), '应用外观')
  assert.equal(kindLabel('app'), '应用信息')
  assert.equal(kindLabel('settings'), '主屏设置')
})

test('formatTime: local time, relative to now', () => {
  const at = (y: number, mo: number, d: number, h: number, mi: number): number => new Date(y, mo - 1, d, h, mi).getTime()
  const now = at(2026, 11, 12, 15, 0)
  const cases: [string, number, string][] = [
    ['seconds ago', now - 30_000, '刚刚'],
    ['clock skew: slightly in the future', now + 30_000, '刚刚'],
    ['earlier today', at(2026, 11, 12, 14, 32), '14:32'],
    ['this morning, zero padded', at(2026, 11, 12, 8, 5), '08:05'],
    ['yesterday', at(2026, 11, 11, 23, 5), '昨天 23:05'],
    ['this year', at(2026, 11, 10, 8, 5), '11-10 08:05'],
    ['a long time ago this year', at(2026, 1, 2, 9, 0), '01-02 09:00'],
    ['last year', at(2025, 12, 31, 9, 0), '2025-12-31 09:00'],
  ]
  for (const [name, ms, want] of cases) assert.equal(formatTime(ms, now), want, name)
  // Twenty minutes ago but across midnight is still "yesterday".
  assert.equal(formatTime(at(2026, 11, 11, 23, 50), at(2026, 11, 12, 0, 10)), '昨天 23:50')
})

test('parseIntInRange', () => {
  const cases: [string, number | null][] = [
    ['8', 8],
    ['32', 32],
    ['20', 20],
    [' 16 ', 16],
    ['7', null],
    ['33', null],
    ['', null],
    ['1e1', null],
    ['12.5', null],
    ['-12', null],
    ['abc', null],
  ]
  for (const [text, want] of cases) assert.equal(parseIntInRange(text, 8, 32), want, JSON.stringify(text))
})

test('shortUrl', () => {
  assert.equal(shortUrl('https://immich.tailnet-name.ts.net/'), 'immich.tailnet-name.ts.net')
  assert.equal(shortUrl('http://nas.local:8096'), 'nas.local:8096')
  assert.equal(shortUrl('https://a.b/c/'), 'a.b/c')
})
