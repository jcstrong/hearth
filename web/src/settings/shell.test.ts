import { test } from 'node:test'
import assert from 'node:assert/strict'
import { clockText, fixOf, nameHint, returnSteps, schemeName, statusWord } from './shell'

test('statusWord: one word for each state of a check', () => {
  assert.deepEqual(
    (['ok', 'warn', 'bad', 'off'] as const).map(statusWord),
    ['正常', '注意', '异常', '不适用'],
  )
})

test('fixOf: only a check that warns or fails carries a fix', () => {
  assert.equal(fixOf({ status: 'warn', fix_hint: 'sudo usermod -aG docker $USER' }), 'sudo usermod -aG docker $USER')
  assert.equal(fixOf({ status: 'bad', fix_hint: 'hearth serve --listen 0.0.0.0:7700' }), 'hearth serve --listen 0.0.0.0:7700')
  assert.equal(fixOf({ status: 'ok', fix_hint: 'nothing to do' }), null, 'a check that is fine has nothing to fix')
  assert.equal(fixOf({ status: 'off', fix_hint: 'only on Linux' }), null, 'nor one that does not apply')
  assert.equal(fixOf({ status: 'warn' }), null, 'nothing to fix with')
  assert.equal(fixOf({ status: 'bad', fix_hint: '' }), null)
})

test('clockText: the local time as HH:MM:SS', () => {
  assert.equal(clockText(new Date(2026, 10, 24, 14, 32, 8).getTime()), '14:32:08')
  assert.equal(clockText(new Date(2026, 0, 1, 0, 0, 0).getTime()), '00:00:00')
  assert.equal(clockText(new Date(2026, 11, 31, 23, 59, 59).getTime()), '23:59:59')
})

test('schemeName: the palette\'s name, else the id', () => {
  const palettes = [
    { id: 'ink', name: '纸墨', kind: 'scheme' },
    { id: 'warm', name: '暖', kind: 'neutral' },
  ]
  assert.equal(schemeName(palettes, 'ink'), '纸墨')
  assert.equal(schemeName(palettes, 'gone'), 'gone', 'an id nobody knows is shown as it is')
  assert.equal(schemeName([], 'celadon'), 'celadon')
})

test('nameHint: the host name at the end, left out while it is unknown', () => {
  assert.equal(nameHint('home-server'), '显示在主屏左上角；留空则用主机名 home-server')
  assert.equal(nameHint(undefined), '显示在主屏左上角；留空则用主机名')
})

test('returnSteps: what the caller named goes first, the opener is last', () => {
  const opener = { place: 'opener' }
  assert.deepEqual(returnSteps(null), [opener])
  assert.deepEqual(returnSteps(undefined), [opener])
  assert.deepEqual(returnSteps({}), [opener], 'nothing named: only the opener')
  assert.deepEqual(returnSteps({ key: 'app:a' }), [{ place: 'tile', key: 'app:a' }, opener])
  assert.deepEqual(returnSteps({ selector: '.rail [data-settings]' }), [{ place: 'element', selector: '.rail [data-settings]' }, opener])
  assert.deepEqual(
    returnSteps({ key: 'app:a', selector: '.x' }),
    [{ place: 'tile', key: 'app:a' }, { place: 'element', selector: '.x' }, opener],
    'both named: the block before the selector'
  )
})
