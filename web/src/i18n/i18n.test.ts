import { afterEach, test } from 'node:test'
import assert from 'node:assert/strict'
import { agoText } from '../lib/crop'
import { embedCheckText } from '../lib/embed'
import { mockRequest } from '../lib/mock'
import { appSource } from '../lib/source'
import { stripTime } from '../lib/widget'
import { bellWarning, metaParts } from '../notify/bell'
import { actorLabel, kindLabel } from '../panels/format'
import { snapshotFacts } from '../panels/snapshots'
import { windowsProblem } from '../settings/dnd'
import { CARDS, MODES, lookSummary } from '../settings/look'
import { sideEntries, titleFor } from '../settings/nav'
import { tailnetPill } from '../settings/network'
import { pageCheckBadge, rowMeta } from '../settings/widgetrows'
import { en } from './en'
import {
  normalizeLocale,
  normalizeLocaleSetting,
  resetLocaleForTest,
  resolveBrowserLocale,
  resolveLocale,
  setLocaleForTest,
  t,
} from './index'
import { zhCN } from './zh-CN'

afterEach(() => {
  resetLocaleForTest()
})

test('i18n: catalog parity and placeholder consistency between zh-CN and en', () => {
  const zhKeys = Object.keys(zhCN).sort()
  const enKeys = Object.keys(en).sort()
  assert.deepEqual(enKeys, zhKeys, 'zh-CN and en catalogs must have identical keys')

  const placeholders = (s: string): string[] => [...s.matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((m) => m[1]).sort()
  for (const k of zhKeys) {
    const zv = zhCN[k as keyof typeof zhCN]
    const ev = en[k as keyof typeof en]
    assert.ok(zv.length > 0, `zh-CN[${k}] must be non-empty`)
    assert.ok(ev.length > 0, `en[${k}] must be non-empty`)
    assert.deepEqual(placeholders(ev), placeholders(zv), `placeholders mismatch for ${k}`)
  }
})

test('i18n: normalizeLocale and fallback behavior', () => {
  assert.equal(normalizeLocale('zh-CN'), 'zh-CN')
  assert.equal(normalizeLocale('zh_TW'), 'zh-CN')
  assert.equal(normalizeLocale('zh-Hans'), 'zh-CN')
  assert.equal(normalizeLocale('en'), 'en')
  assert.equal(normalizeLocale('en-US'), 'en')
  assert.equal(normalizeLocale('en_GB'), 'en')
  assert.equal(normalizeLocale('ja-JP'), null)
  assert.equal(normalizeLocale('fr-FR'), null)

  assert.equal(normalizeLocaleSetting(undefined), 'auto')
  assert.equal(normalizeLocaleSetting(''), 'auto')
  assert.equal(normalizeLocaleSetting('auto'), 'auto')
  assert.equal(normalizeLocaleSetting('en-US'), 'en')
  assert.equal(normalizeLocaleSetting('fr-FR'), 'auto')

  assert.equal(resolveBrowserLocale(['zh-TW', 'en-US']), 'zh-CN')
  assert.equal(resolveBrowserLocale(['en-GB', 'zh-CN']), 'en')
  assert.equal(resolveBrowserLocale(['ja-JP', 'fr-FR']), 'en')
  assert.equal(resolveBrowserLocale([]), 'en')

  assert.equal(resolveLocale('auto', ['fr-FR']), 'en')
  assert.equal(resolveLocale('zh-CN', ['en-US']), 'zh-CN')
  assert.equal(resolveLocale('en', ['zh-CN']), 'en')
})

test('i18n: t() interpolation and locale switching', () => {
  setLocaleForTest('zh-CN')
  assert.equal(t('api.err.requestFailed', { status: 502 }), '请求失败（HTTP 502）')
  setLocaleForTest('en')
  assert.equal(t('api.err.requestFailed', { status: 502 }), 'Request failed (HTTP 502)')
})

test('i18n: pure helpers return English when locale is en', () => {
  setLocaleForTest('en')
  assert.equal(appSource({ source: 'manual', container: '', process: '', local_url: '' }).tag, 'Manual')
  assert.equal(appSource({ source: 'discovered', container: '', process: 'caddy', local_url: 'http://127.0.0.1:8080' }).tag, 'Port')
  assert.match(embedCheckText({ embeddable: true, reason: 'ok' }), /allows embedding/i)
  assert.equal(agoText(undefined, 1000), 'Not loaded yet')
  assert.equal(stripTime('loading', undefined, 1000), 'Loading…')
  assert.equal(stripTime('failed', undefined, 1000), 'Unavailable')
  assert.equal(actorLabel('user'), 'Me')
  assert.equal(kindLabel('layout'), 'home layout')
  assert.match(bellWarning({ items: [], unread: 0, seen_id: 0, outlet: { configured: false } }) ?? '', /No notification outlet/)
  assert.equal(
    metaParts({ id: 1, app_name: 'Plex', title: 'hi', body: '', created_at: 1000, level: 'normal', requested_level: 'normal', delivery: 'failed', muted: false, dnd_applied: false }, 1500).text,
    'Plex · Just now · Delivery failed',
  )
  assert.equal(MODES.find((m) => m.value === 'night')?.label, 'Night')
  assert.equal(CARDS.find((c) => c.value === 'tonal')?.label, 'Tonal')
  assert.equal(lookSummary({ scheme: 'ink', neutral: 'auto', card: 'tonal', radius: 12, gap: 12, icons: 'color', flow: 'horizontal', mode: 'system' }, 'Ink'), 'Ink · Tonal · Radius 12 · Gap 12')
  assert.equal(titleFor({ page: 'network' }, []), 'Network & Remote Access')
  assert.equal(sideEntries([])[0]?.entries[0]?.label, 'General')
  assert.equal(windowsProblem([]), 'Keep at least one window, or turn off DND')
  assert.equal(tailnetPill('connected').label, 'Connected')
  assert.equal(rowMeta({ size: 'm', decl: null, kind: null, grid: '2 × 2', source: null, crop: null }), '1–3 sizes recommended; XL automatically becomes L on phone')
  assert.equal(pageCheckBadge(null, 'm').label, 'No lint or measured result yet')

  const facts = snapshotFacts({
    theme: { scheme: 'ink', neutral: 'auto', card: 'tonal', radius: 12, gap: 12, icons: 'color', flow: 'horizontal', mode: 'light' },
    palettes: [],
    apps: [],
    layouts: [{ id: 'desktop-horizontal', stored: true, items: [], hidden: [] }],
    settings: { display_name: '', favicon: '' },
  })
  assert.equal(facts[0]?.[0], 'Theme')
  assert.match(facts[0]?.[1] ?? '', /Palette Ink · Light/)
})

test('i18n: mock settings.locale and English agent prompts', async () => {
  setLocaleForTest('en')
  const s1 = (await mockRequest('GET', '/api/settings')).body as { locale?: string }
  assert.equal(s1.locale, 'auto')
  const s2 = (await mockRequest('PUT', '/api/settings', { locale: 'en' })).body as { result: { locale?: string } }
  assert.equal(s2.result.locale, 'en')
  const conn = (await mockRequest('GET', '/api/agent/connect')).body as { connect_prompt: string; publish_prompt: string }
  assert.match(conn.connect_prompt, /\[Hearth Connect\]/)
  assert.match(conn.publish_prompt, /\[Hearth Task\]/)
  const prompt = (await mockRequest('GET', '/api/apps/system/agent-prompt?task=widget&size=m')).body as string
  assert.match(prompt, /\[Hearth Task\].*home widget/)
  await mockRequest('PUT', '/api/settings', { locale: 'auto' })
})
