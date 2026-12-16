import { describe, test } from 'node:test'
import assert from 'node:assert/strict'
import { classifyQuickLink, isLanHost, normalizeQuickLinkUrl } from './quickLink'

describe('quickLink helpers', () => {
  test('isLanHost distinguishes LAN, loopback, Tailscale and public hosts', () => {
    for (const host of [
      'localhost',
      '127.0.0.1',
      '::1',
      '192.168.31.162',
      '10.0.0.5',
      '172.16.0.1',
      '172.31.255.254',
      '169.254.1.10',
      'nas.local',
      'router.lan',
      'box.home',
      'app.internal',
      'nas',
    ]) {
      assert.equal(isLanHost(host), true, host)
    }
    for (const host of [
      'macmini.tail1234.ts.net',
      '100.64.0.1',
      '100.124.60.66',
      '100.127.255.254',
      '172.32.0.1',
      'github.com',
      'notion.so',
      '8.8.8.8',
    ]) {
      assert.equal(isLanHost(host), false, host)
    }
  })

  test('normalizeQuickLinkUrl prepends http for LAN and https for remote', () => {
    assert.equal(normalizeQuickLinkUrl('192.168.1.10:8080'), 'http://192.168.1.10:8080')
    assert.equal(normalizeQuickLinkUrl('localhost:3000/ui'), 'http://localhost:3000/ui')
    assert.equal(normalizeQuickLinkUrl('nas.local:5000'), 'http://nas.local:5000')
    assert.equal(normalizeQuickLinkUrl('github.com/jcstrong/hearth'), 'https://github.com/jcstrong/hearth')
    assert.equal(normalizeQuickLinkUrl('macmini.tail123.ts.net'), 'https://macmini.tail123.ts.net')
    assert.equal(normalizeQuickLinkUrl('ftp://example.com/'), null)
    assert.equal(normalizeQuickLinkUrl('   '), null)
    assert.equal(normalizeQuickLinkUrl('http://user:pass@example.com/'), null)
  })

  test('classifyQuickLink reports lan vs remote', () => {
    assert.equal(classifyQuickLink('192.168.1.10:8080'), 'lan')
    assert.equal(classifyQuickLink('http://localhost:3000'), 'lan')
    assert.equal(classifyQuickLink('github.com'), 'remote')
    assert.equal(classifyQuickLink('https://box.tail1234.ts.net:8443/'), 'remote')
    assert.equal(classifyQuickLink('http://100.124.60.66:8080/'), 'remote')
    assert.equal(classifyQuickLink(''), null)
  })
})
