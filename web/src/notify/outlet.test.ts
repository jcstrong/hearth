import { test } from 'node:test'
import assert from 'node:assert/strict'
import { failureSource, outletLabel } from './outlet'

test('outletLabel: the ways out in the words of the lists', () => {
  assert.equal(outletLabel('bark'), 'Bark')
  assert.equal(outletLabel('webpush'), 'Web Push')
  assert.equal(outletLabel('carrier-pigeon'), 'carrier-pigeon', "a way an older page doesn't know is named as the server names it")
  assert.equal(outletLabel(''), undefined)
  assert.equal(outletLabel(undefined), undefined)
})

test('failureSource: the way and the device, "Bark · phone"; nothing when the server named neither', () => {
  assert.equal(failureSource({ outlet: 'bark', device: 'phone' }), 'Bark · phone')
  assert.equal(failureSource({ outlet: 'webpush', device: '客厅 iPad' }), 'Web Push · 客厅 iPad')
  assert.equal(failureSource({ outlet: 'bark' }), 'Bark', 'the way alone')
  assert.equal(failureSource({ device: 'phone' }), 'phone', 'the device alone')
  assert.equal(failureSource({ outlet: 'bark', device: '  ' }), 'Bark', 'a device that is only spaces is no device')
  assert.equal(failureSource({}), null, 'a server older than both fields')
  assert.equal(failureSource(undefined), null)
  assert.equal(failureSource(null), null)
})
