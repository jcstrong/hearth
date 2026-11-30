import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  ICON_DATA_URI_MAX,
  classifyIconRef,
  dataUriTooLarge,
  isSingleEmoji,
  validDeviceKey,
  validDeviceName,
  validServer,
  validTime,
} from './forms'

test('validDeviceName (batch plan §3.4)', () => {
  const table: { name: string; s: string; want: boolean }[] = [
    { name: 'iphone', s: 'iphone', want: true },
    { name: 'single character', s: 'a', want: true },
    { name: '63 characters', s: 'a' + 'b'.repeat(62), want: true },
    { name: 'digits and dashes inside', s: 'ipad-2-mini', want: true },
    { name: 'uppercase', s: 'iPhone', want: false },
    { name: 'leading dash', s: '-iphone', want: false },
    { name: 'space', s: 'my phone', want: false },
    { name: 'empty', s: '', want: false },
    { name: '64 characters', s: 'a' + 'b'.repeat(63), want: false },
    { name: 'underscore', s: 'my_phone', want: false },
  ]
  for (const t of table) assert.equal(validDeviceName(t.s), t.want, t.name)
})

test('validDeviceKey (batch plan §3.4)', () => {
  const table: { name: string; s: string; want: boolean }[] = [
    { name: 'six characters', s: 'abcdef', want: true },
    { name: 'trimmed first', s: '  k123456  ', want: true },
    { name: 'mixed case and digits', s: 'A1b2C3d4E9', want: true },
    { name: 'too short', s: 'abcde', want: false },
    { name: 'whitespace inside', s: 'abc def', want: false },
    { name: 'slash', s: 'abc/def', want: false },
    { name: 'colon', s: 'abc:def', want: false },
    { name: 'only spaces', s: '    ', want: false },
  ]
  for (const t of table) assert.equal(validDeviceKey(t.s), t.want, t.name)
})

test('validServer (batch plan §3.4, §3.7)', () => {
  const table: { name: string; s: string; want: boolean }[] = [
    { name: 'empty is allowed', s: '', want: true },
    { name: 'blank is allowed', s: '   ', want: true },
    { name: 'https', s: 'https://api.day.app', want: true },
    { name: 'http with host and port', s: 'http://192.168.1.10:8096/', want: true },
    { name: 'trimmed', s: '  https://bark.example.com  ', want: true },
    { name: 'other scheme', s: 'ftp://example.com/', want: false },
    { name: 'no scheme', s: 'api.day.app', want: false },
    { name: 'scheme with nothing else', s: 'https://', want: false },
    { name: 'javascript', s: 'javascript:alert(1)', want: false },
  ]
  for (const t of table) assert.equal(validServer(t.s), t.want, t.name)
})

test('validTime (batch plan §3.4)', () => {
  const table: { name: string; s: string; want: boolean }[] = [
    { name: '00:00', s: '00:00', want: true },
    { name: '23:59', s: '23:59', want: true },
    { name: '07:30', s: '07:30', want: true },
    { name: 'hour 24', s: '24:00', want: false },
    { name: 'hour without leading zero', s: '7:30', want: false },
    { name: 'one-digit minute', s: '07:3', want: false },
    { name: 'wrong separator', s: '07-30', want: false },
    { name: 'minute 60', s: '12:60', want: false },
    { name: 'empty', s: '', want: false },
  ]
  for (const t of table) assert.equal(validTime(t.s), t.want, t.name)
})

test('classifyIconRef', () => {
  const table: { name: string; s: string; want: ReturnType<typeof classifyIconRef> }[] = [
    { name: 'empty is the default', s: '', want: 'default' },
    { name: 'lib slug', s: 'lib:immich', want: 'lib' },
    { name: 'url https', s: 'https://example.com/i.svg', want: 'url' },
    { name: 'url http, case-insensitive scheme', s: 'HTTP://192.168.1.10/i.png', want: 'url' },
    { name: 'data URI', s: 'data:image/png;base64,AAAA', want: 'data' },
    { name: 'one emoji', s: '🔥', want: 'emoji' },
    { name: 'ZWJ family is one grapheme', s: '👨‍👩‍👧', want: 'emoji' },
    { name: 'plain text', s: 'ab', want: 'invalid' },
    { name: 'bare lib:', s: 'lib:', want: 'invalid' },
    { name: 'two emoji', s: '🔥🔥', want: 'invalid' },
  ]
  for (const t of table) assert.equal(classifyIconRef(t.s), t.want, t.name)
})

test('isSingleEmoji (re-exported from lib/favicon, A1 handover)', () => {
  assert.equal(isSingleEmoji('🔥'), true)
  assert.equal(isSingleEmoji('📰'), true)
  assert.equal(isSingleEmoji(''), false)
  assert.equal(isSingleEmoji('a'), false)
  assert.equal(isSingleEmoji('🇨🇳'), false) // flags are not Extended_Pictographic
})

test('dataUriTooLarge (batch plan §3.7)', () => {
  assert.equal(ICON_DATA_URI_MAX, 65536)
  assert.equal(dataUriTooLarge(''), false)
  assert.equal(dataUriTooLarge('data:image/png;base64,AAAA'), false)
  assert.equal(dataUriTooLarge('x'.repeat(ICON_DATA_URI_MAX)), false, 'exactly at the limit')
  assert.equal(dataUriTooLarge('x'.repeat(ICON_DATA_URI_MAX + 1)), true, 'one over')
  assert.equal(dataUriTooLarge('data:image/svg+xml,' + 'x'.repeat(ICON_DATA_URI_MAX)), true, 'prefix pushes it over')
})
