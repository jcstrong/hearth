import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { HomeApp, LayoutItem } from '../lib/types'
import { normalizeQuery, searchHomeApps } from './search'

const app = (id: string, name: string): HomeApp => ({
  id,
  name,
  icon: { type: 'glyph', glyph: { char: name[0], light: { bg: '', fg: '' }, dark: { bg: '', fg: '' } } },
  kind: 'service',
  source: 'cli',
  widgets: [],
})
const block = (appId: string, key = `app:${appId}`): LayoutItem => ({ key, kind: 'app', app_id: appId, size: 'icon' })
const spacer: LayoutItem = { key: 'spacer:1', kind: 'spacer', size: 's' }

const apps = [app('jellyfin', 'Jellyfin'), app('home-assistant', 'Home Assistant'), app('jjz', '进京证管家'), app('md-drop', 'md-drop')]
const items = [block('jjz'), spacer, block('jellyfin'), block('home-assistant'), block('jellyfin', 'app:jellyfin#k3m9q2x7'), block('gone')]

test('searchHomeApps: an empty query lists the apps on the board once each, in layout order', () => {
  assert.deepEqual(
    searchHomeApps(apps, items, '').map((a) => a.id),
    ['jjz', 'jellyfin', 'home-assistant'],
    'not the second Jellyfin block, not the spacer, not an app that is not loaded, not the hidden ones'
  )
  assert.deepEqual(searchHomeApps(apps, items, '   ').map((a) => a.id), ['jjz', 'jellyfin', 'home-assistant'])
})

test('searchHomeApps: the query is a case-insensitive part of the name', () => {
  assert.deepEqual(searchHomeApps(apps, items, 'jelly').map((a) => a.id), ['jellyfin'])
  assert.deepEqual(searchHomeApps(apps, items, 'JELLYFIN').map((a) => a.id), ['jellyfin'])
  assert.deepEqual(searchHomeApps(apps, items, ' Home ').map((a) => a.id), ['home-assistant'])
  assert.deepEqual(searchHomeApps(apps, items, '进京').map((a) => a.id), ['jjz'])
  assert.deepEqual(searchHomeApps(apps, items, 'md'), [], 'an app that is not on the board is not offered')
  assert.deepEqual(searchHomeApps(apps, items, 'nothing like it'), [])
})

test('searchHomeApps: only what is on the board counts', () => {
  assert.deepEqual(searchHomeApps(apps, [], ''), [])
  assert.deepEqual(searchHomeApps([], items, ''), [])
  // Keeps the objects it was given, so React keys and opens work on the real app.
  assert.equal(searchHomeApps(apps, items, '进京')[0], apps[2])
})

test('normalizeQuery', () => {
  assert.equal(normalizeQuery('  AbC '), 'abc')
  assert.equal(normalizeQuery(''), '')
})
