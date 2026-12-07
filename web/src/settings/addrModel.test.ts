import assert from 'node:assert/strict'
import { test } from 'node:test'
import {
  buildAddressItems,
  defaultActiveAddress,
  isLanAddress,
  isTailscaleAddress,
  isUnusableAddress,
  patchForAddressEdit,
} from './addrModel'

test('address classifiers distinguish unusable, LAN, Tailscale and public URLs', () => {
  assert.equal(isUnusableAddress('http://127.0.0.1:5111/'), true)
  assert.equal(isUnusableAddress('http://localhost:8080/'), true)
  assert.equal(isUnusableAddress('http://[::1]:3000/'), true)
  assert.equal(isUnusableAddress('http://0.0.0.0:8080/'), true)
  assert.equal(isUnusableAddress('http://169.254.1.2:8080/'), true)
  assert.equal(isUnusableAddress('http://192.168.1.10:8080/'), false)

  assert.equal(isLanAddress('http://192.168.31.162:2283/'), true)
  assert.equal(isLanAddress('http://10.0.0.5:8096/'), true)
  assert.equal(isLanAddress('http://172.16.0.10:8096/'), true)
  assert.equal(isLanAddress('http://nas.local:8096/'), true)
  assert.equal(isLanAddress('http://ubuntu:8096/'), true)
  assert.equal(isLanAddress('http://127.0.0.1:8096/'), false)
  assert.equal(isLanAddress('http://100.90.80.9:8096/'), false)
  assert.equal(isLanAddress('https://github.com/'), false)

  assert.equal(isTailscaleAddress('https://box.tailb07d66.ts.net:5111/'), true)
  assert.equal(isTailscaleAddress('http://100.90.80.9:2283/'), true)
  assert.equal(isTailscaleAddress('http://192.168.1.10:2283/'), false)
})

test('buildAddressItems: builtin apps show editable lan & remote with /apps/<id>/ default', () => {
  const lanItems = buildAddressItems(
    { id: 'system', kind: 'builtin', source: 'builtin' },
    '192.168.1.10',
    'http://192.168.1.10:7700',
  )
  assert.deepEqual(
    lanItems.map((it) => ({ id: it.id, url: it.url, editable: it.editable, allowClear: it.allowClear })),
    [
      { id: 'lan', url: 'http://192.168.1.10:7700/apps/system/', editable: true, allowClear: true },
      { id: 'remote', url: '', editable: true, allowClear: true },
    ],
  )
  const remoteItems = buildAddressItems(
    { id: 'system', kind: 'builtin', source: 'builtin' },
    'box.ts.net',
    'https://box.ts.net',
  )
  assert.deepEqual(
    remoteItems.map((it) => ({ id: it.id, url: it.url, editable: it.editable })),
    [
      { id: 'lan', url: '', editable: true },
      { id: 'remote', url: 'https://box.ts.net/apps/system/', editable: true },
    ],
  )
  const customItems = buildAddressItems(
    {
      id: 'system',
      kind: 'builtin',
      source: 'builtin',
      local_url: 'http://192.168.1.10:9000/',
      remote_url: 'https://sys.ts.net/',
    },
    '192.168.1.10',
    'http://192.168.1.10:7700',
  )
  assert.deepEqual(
    customItems.map((it) => ({ id: it.id, url: it.url, editable: it.editable })),
    [
      { id: 'lan', url: 'http://192.168.1.10:9000/', editable: true },
      { id: 'remote', url: 'https://sys.ts.net/', editable: true },
    ],
  )
})

test('buildAddressItems: service app places loopback in other and hearth port as read-only', () => {
  const items = buildAddressItems(
    {
      kind: 'service',
      source: 'cli',
      local_url: 'http://127.0.0.1:5111/',
      remote_url: 'https://box.ts.net:5111/',
      lan_port: 8506,
    },
    '192.168.31.162',
  )
  assert.deepEqual(
    items.map((it) => ({ id: it.id, url: it.url, editable: it.editable, unusable: Boolean(it.unusable) })),
    [
      { id: 'remote', url: 'https://box.ts.net:5111/', editable: false, unusable: false },
      { id: 'hearth', url: 'http://192.168.31.162:8506/', editable: false, unusable: false },
      { id: 'other', url: 'http://127.0.0.1:5111/', editable: false, unusable: true },
    ],
  )
  assert.equal(defaultActiveAddress(items, '192.168.31.162', false), 'hearth')
  assert.equal(defaultActiveAddress(items, 'box.ts.net', true), 'remote')
})

test('buildAddressItems: discovered loopback app keeps editable lan/remote, read-only hearth and unusable other', () => {
  const items = buildAddressItems(
    {
      kind: 'link',
      source: 'discovered',
      local_url: 'http://127.0.0.1:18789/',
      remote_url: 'https://box.ts.net:18789/',
      url: 'https://box.ts.net:18789/',
      lan_port: 8501,
    },
    '192.168.31.162',
  )
  assert.deepEqual(
    items.map((it) => ({ id: it.id, url: it.url, editable: it.editable, unusable: Boolean(it.unusable) })),
    [
      { id: 'lan', url: '', editable: true, unusable: false },
      { id: 'remote', url: 'https://box.ts.net:18789/', editable: true, unusable: false },
      { id: 'hearth', url: 'http://192.168.31.162:8501/', editable: false, unusable: false },
      { id: 'other', url: 'http://127.0.0.1:18789/', editable: false, unusable: true },
    ],
  )
  assert.equal(defaultActiveAddress(items, '192.168.31.162', false), 'hearth')
  assert.equal(defaultActiveAddress(items, 'box.ts.net', true), 'remote')
})

test('buildAddressItems: discovered direct LAN app shows lan and remote without hearth or other', () => {
  const items = buildAddressItems(
    {
      kind: 'link',
      source: 'discovered',
      local_url: 'http://192.168.31.162:2283/',
      remote_url: 'http://100.90.80.9:2283/',
      url: 'http://192.168.31.162:2283/',
    },
    '192.168.31.162',
  )
  assert.deepEqual(
    items.map((it) => ({ id: it.id, url: it.url, editable: it.editable })),
    [
      { id: 'lan', url: 'http://192.168.31.162:2283/', editable: true },
      { id: 'remote', url: 'http://100.90.80.9:2283/', editable: true },
    ],
  )
  assert.equal(defaultActiveAddress(items, '192.168.31.162', false), 'lan')
  assert.equal(defaultActiveAddress(items, 'box.ts.net', true), 'remote')
})

test('buildAddressItems: manual external link maps url to remote and allows adding lan', () => {
  const items = buildAddressItems(
    { kind: 'link', source: 'manual', url: 'https://github.com/' },
    '192.168.1.10',
  )
  assert.deepEqual(
    items.map((it) => ({ id: it.id, url: it.url, field: it.field, allowClear: it.allowClear })),
    [
      { id: 'lan', url: '', field: 'local_url', allowClear: true },
      { id: 'remote', url: 'https://github.com/', field: 'url', allowClear: false },
    ],
  )
  assert.equal(defaultActiveAddress(items, '192.168.1.10', false), 'remote')
})

test('patchForAddressEdit validates, clears when allowed, and skips no-op edits', () => {
  const items = buildAddressItems(
    {
      kind: 'link',
      source: 'discovered',
      local_url: 'http://192.168.1.10:2283/',
      remote_url: 'https://box.ts.net:2283/',
    },
    '192.168.1.10',
  )
  const lan = items[0]!
  assert.deepEqual(patchForAddressEdit(lan, 'http://192.168.1.10:2283/'), { ok: true, patch: null })
  assert.deepEqual(patchForAddressEdit(lan, 'http://192.168.1.20:2283/'), {
    ok: true,
    patch: { local_url: 'http://192.168.1.20:2283/' },
  })
  assert.deepEqual(patchForAddressEdit(lan, ''), { ok: true, patch: { local_url: '' } })
  assert.equal(patchForAddressEdit(lan, 'not-a-url').ok, false)

  const ext = buildAddressItems({ kind: 'link', source: 'manual', url: 'https://github.com/' }, '192.168.1.10')
  assert.equal(patchForAddressEdit(ext[1]!, '').ok, false)
  assert.deepEqual(patchForAddressEdit(ext[1]!, 'https://gitlab.com/'), {
    ok: true,
    patch: { url: 'https://gitlab.com/' },
  })
})

test('buildAddressItems: single preserved HTTP remote appears as usable 其他', () => {
  const items = buildAddressItems(
    {
      kind: 'link',
      source: 'discovered',
      local_url: 'http://192.168.1.10:2283/',
      remote_url: 'https://box.ts.net:8443/',
      alt_urls: ['http://100.64.0.2:2283/'],
    },
    '192.168.1.10',
  )
  assert.deepEqual(
    items.map((it) => ({ id: it.id, label: it.label, url: it.url, unusable: Boolean(it.unusable) })),
    [
      { id: 'lan', label: '局域网', url: 'http://192.168.1.10:2283/', unusable: false },
      { id: 'remote', label: '远程', url: 'https://box.ts.net:8443/', unusable: false },
      { id: 'other', label: '其他', url: 'http://100.64.0.2:2283/', unusable: false },
    ],
  )
})

test('buildAddressItems: multiple extra addresses render as 其他1, 其他2 and deduplicate primary URLs', () => {
  const items = buildAddressItems(
    {
      kind: 'link',
      source: 'discovered',
      local_url: 'http://127.0.0.1:32400/',
      remote_url: 'https://box.ts.net:8443/',
      lan_port: 8501,
      alt_urls: [
        'http://100.64.0.2:32400/',
        'http://192.168.1.10:32469/',
        'https://box.ts.net:8443/', // duplicate of remote_url -> skipped
        'http://192.168.1.10:8501/', // duplicate of hearthUrl -> skipped
        'http://100.64.0.2:32400/', // duplicate within alt_urls -> skipped
      ],
    },
    '192.168.1.10',
  )
  assert.deepEqual(
    items.map((it) => ({ id: it.id, label: it.label, url: it.url, unusable: Boolean(it.unusable) })),
    [
      { id: 'lan', label: '局域网', url: '', unusable: false },
      { id: 'remote', label: '远程', url: 'https://box.ts.net:8443/', unusable: false },
      { id: 'hearth', label: 'Hearth 访问端口', url: 'http://192.168.1.10:8501/', unusable: false },
      { id: 'other-1', label: '其他1', url: 'http://127.0.0.1:32400/', unusable: true },
      { id: 'other-2', label: '其他2', url: 'http://100.64.0.2:32400/', unusable: false },
      { id: 'other-3', label: '其他3', url: 'http://192.168.1.10:32469/', unusable: false },
    ],
  )
  assert.equal(defaultActiveAddress(items, '192.168.1.10', false), 'hearth')
  assert.equal(
    defaultActiveAddress(
      items.filter((it) => it.id.startsWith('other-')),
      '192.168.1.10',
      false,
    ),
    'other-1',
  )
})
