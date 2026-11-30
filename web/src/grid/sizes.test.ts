import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { Size } from '../lib/types'
import { SIZES, dims, forDevice, isSize } from './sizes'

test('dims: desktop and phone', () => {
  const table: { size: Size; desktop: [number, number]; phone: [number, number] }[] = [
    { size: 'icon', desktop: [1, 1], phone: [1, 1] },
    { size: 's', desktop: [2, 2], phone: [2, 2] },
    { size: 'm', desktop: [4, 2], phone: [4, 2] },
    { size: 'l', desktop: [4, 4], phone: [4, 4] },
    { size: 'xl', desktop: [8, 4], phone: [4, 4] },
  ]
  for (const t of table) {
    assert.deepEqual(dims(t.size, false), t.desktop, `${t.size} desktop`)
    assert.deepEqual(dims(t.size, true), t.phone, `${t.size} phone`)
  }
  assert.deepEqual(dims('bogus' as Size, false), [1, 1])
})

test('forDevice: only xl on a phone changes', () => {
  for (const s of SIZES) {
    assert.equal(forDevice(s, false), s)
    assert.equal(forDevice(s, true), s === 'xl' ? 'l' : s)
  }
})

test('isSize', () => {
  for (const s of SIZES) assert.ok(isSize(s))
  for (const v of ['XL', '', 'xxl', 3, null, undefined]) assert.ok(!isSize(v), String(v))
})
