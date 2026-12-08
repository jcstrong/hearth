import { test } from 'node:test'
import assert from 'node:assert/strict'
import type { DndState, DndWindow, HomeApp, RecentNotifications } from '../lib/types'
import { MUTED_FOREVER } from './appform'
import { toWindows } from './dnd'
import { MUTE_OPTIONS, appNotifyMeta, barkDeviceDesc, dndSilencedCount, dndStep, failureDetail, hasNotifyActivity, howToNotify, minuteOf, mutedCount, mutePill, notifyBanner, partitionNotifyApps, sameDnd, windowAt, withWindows } from './notify'

const w = (start: string, end: string): DndWindow => ({ start, end })
const HOUR = 3_600_000
const outlet = (o: Partial<RecentNotifications['outlet']>): RecentNotifications['outlet'] => ({ configured: true, ...o })

test('notifyBanner: only while something is wrong, a failed delivery before having no outlet', () => {
  assert.equal(notifyBanner(null), null, 'nothing was loaded yet')
  assert.equal(notifyBanner(undefined), null)
  assert.equal(notifyBanner(outlet({})), null, 'a way to push, and nothing failed: no reminder')
  assert.deepEqual(notifyBanner(outlet({ last_failure: { at: 1763100000000, error: 'bark: HTTP 500' } })), {
    tone: 'bad',
    title: '最近一次推送失败',
    detail: 'bark: HTTP 500',
  })
  assert.deepEqual(notifyBanner(outlet({ configured: false })), {
    tone: 'warn',
    title: '还没有设备接收推送',
    detail: '通知只会留在通知中心，不会推到手机或电脑',
  })
  assert.equal(notifyBanner(outlet({ configured: false, last_failure: { at: 1, error: 'x' } }))?.tone, 'bad', 'a failure is said first')
  assert.equal(
    notifyBanner(outlet({ last_failure: { at: 1, error: '   ' } }))?.detail,
    undefined,
    'an error without words leaves the line under the title out',
  )
})

test('notifyBanner: the way and the device that failed come before the error, when the server names them', () => {
  assert.equal(
    notifyBanner(outlet({ last_failure: { at: 1, error: 'bark: HTTP 500', outlet: 'bark', device: 'phone' } }))?.detail,
    'Bark · phone：bark: HTTP 500',
  )
  assert.equal(
    notifyBanner(outlet({ last_failure: { at: 1, error: 'the push service did not take the push', outlet: 'webpush', device: '客厅 iPad' } }))?.detail,
    'Web Push · 客厅 iPad：the push service did not take the push',
  )
  // A server that names the way but not the device, or the other way round, still gets what it said.
  assert.equal(notifyBanner(outlet({ last_failure: { at: 1, error: 'x', outlet: 'bark' } }))?.detail, 'Bark：x')
  assert.equal(notifyBanner(outlet({ last_failure: { at: 1, error: 'x', device: 'phone' } }))?.detail, 'phone：x')
  assert.equal(notifyBanner(outlet({ last_failure: { at: 1, error: '  ', outlet: 'bark', device: 'phone' } }))?.detail, 'Bark · phone', 'no words from the server: the way and the device alone')
  assert.equal(failureDetail({ error: 'bark: HTTP 500' }), 'bark: HTTP 500', 'nothing to name: the error alone')
})

test('appNotifyMeta: the last seven days and the newest moment, in the sample\'s words; unread first when there are any', () => {
  const now = new Date(2026, 10, 26, 9, 30).getTime()
  const today = new Date(2026, 10, 26, 8, 0).getTime()
  const yesterday = new Date(2026, 10, 25, 21, 14).getTime()
  const earlier = new Date(2026, 10, 21, 9, 0).getTime()
  assert.equal(appNotifyMeta({ notify_7d: 7, notify_last_at: today }, now), '近 7 天 7 条 · 08:00')
  assert.equal(appNotifyMeta({ notify_7d: 23, notify_last_at: yesterday }, now), '近 7 天 23 条 · 昨天 21:14')
  assert.equal(appNotifyMeta({ notify_7d: 2, notify_last_at: earlier }, now), '近 7 天 2 条 · 11-21 09:00')
  assert.equal(appNotifyMeta({ notify_7d: 0 }, now), '近 7 天没有通知', 'nothing in seven days: no moment either')
  assert.equal(appNotifyMeta({ notify_7d: 0, notify_last_at: earlier }, now), '近 7 天没有通知', 'an older moment is not shown')
  assert.equal(appNotifyMeta({ unread: 3, notify_7d: 7, notify_last_at: today }, now), '3 条未读 · 近 7 天 7 条 · 08:00')
  assert.equal(appNotifyMeta({ unread: 0, notify_7d: 0 }, now), '近 7 天没有通知', 'no unread ones: nothing says so')
  // A server that does not count: what there was before, the unread ones, or nothing.
  assert.equal(appNotifyMeta({ unread: 2 }, now), '2 条未读')
  assert.equal(appNotifyMeta({ unread: 0 }, now), undefined)
  assert.equal(appNotifyMeta({}, now), undefined)
})

test('barkDeviceDesc and dndSilencedCount', () => {
  const now = new Date(2026, 10, 26, 9, 30).getTime()
  const today = new Date(2026, 10, 26, 8, 0).getTime()
  assert.equal(barkDeviceDesc({ server: 'https://api.day.app', key_hint: 'abcd' }, now), 'https://api.day.app · abcd…')
  assert.equal(
    barkDeviceDesc({ server: 'https://api.day.app', key_hint: 'abcd', sent_7d: 4, last_at: today }, now),
    'https://api.day.app · abcd… · 近 7 天 4 条 · 最近送达 08:00',
  )
  assert.equal(
    barkDeviceDesc({ server: 'https://api.day.app', key_hint: 'abcd', sent_7d: 0 }, now),
    'https://api.day.app · abcd… · 近 7 天未发送',
  )
  assert.equal(dndSilencedCount(null), 0)
  assert.equal(dndSilencedCount({ enabled: true, start: '22:30', end: '05:00' }), 0)
  assert.equal(dndSilencedCount({ enabled: true, windows: [{ start: '22:30', end: '05:00' }], silenced_count: 3 }), 3)
  assert.equal(dndSilencedCount({ enabled: true, windows: [{ start: '22:30', end: '05:00' }], silenced_count: -1 }), 0)
})

test('minuteOf: minutes since midnight, read from the clock of this device', () => {
  assert.equal(minuteOf(new Date(2026, 0, 15, 0, 0)), 0)
  assert.equal(minuteOf(new Date(2026, 0, 15, 9, 5)), 545)
  assert.equal(minuteOf(new Date(2026, 0, 15, 23, 59, 30)), 1439)
})

test('windowAt: the window that covers the moment, and none while switched off', () => {
  const night = w('22:30', '05:00')
  const day = w('12:00', '13:00')
  assert.deepEqual(windowAt({ enabled: true, start: '22:30', end: '05:00' }, 1439), night)
  assert.deepEqual(windowAt({ enabled: true, start: '22:30', end: '05:00' }, 299), night, 'past midnight, up to its end')
  assert.equal(windowAt({ enabled: true, start: '22:30', end: '05:00' }, 300), null, 'no longer at its end')
  assert.equal(windowAt({ enabled: true, start: '22:30', end: '05:00' }, 720), null)
  assert.equal(windowAt({ enabled: false, start: '22:30', end: '05:00' }, 1439), null, 'switched off')
  const multi: DndState = { enabled: true, windows: [night, day] }
  assert.deepEqual(windowAt(multi, 750), day, 'the second of several')
  assert.deepEqual(windowAt({ enabled: true, windows: [day, night] }, 299), night, 'whichever covers it, past midnight included')
  assert.equal(windowAt(multi, 480), null, 'in neither window')
  assert.equal(windowAt(null, 0), null, 'nothing loaded yet')
  assert.equal(windowAt({ enabled: true, windows: [w('', ''), day] }, 750), day, 'a window still being filled in is skipped')
})

test('withWindows: the shape that came in is the shape that goes back', () => {
  const single: DndState = { enabled: true, start: '22:30', end: '05:00' }
  assert.deepEqual(withWindows(single, false, [w('01:00', '02:00')]), { enabled: false, start: '01:00', end: '02:00' })
  assert.deepEqual(withWindows(single, false, [w('01:00', '02:00'), w('03:00', '04:00')]), { enabled: false, start: '01:00', end: '02:00' }, 'one window: the first')
  const multi: DndState = { enabled: true, windows: [w('01:00', '02:00')] }
  const next = withWindows(multi, false, [w('01:00', '02:00'), w('22:00', '05:00')])
  assert.deepEqual(next, { enabled: false, windows: [w('01:00', '02:00'), w('22:00', '05:00')] })
  // Both shapes at once count as the multi one, as dndShape says.
  assert.deepEqual(withWindows({ enabled: true, start: '01:00', end: '02:00', windows: [w('01:00', '02:00')] } as DndState, true, [w('03:00', '04:00')]), {
    enabled: true,
    windows: [w('03:00', '04:00')],
  })
  // Neither: treated as a single window, and an empty list gives the one unfinished window the page can say something about.
  assert.deepEqual(withWindows({ enabled: true } as unknown as DndState, true, []), { enabled: true, start: '', end: '' })
  // Copies, so that editing the list afterwards changes neither side.
  const list = [w('01:00', '02:00')]
  const built = withWindows(multi, true, list)
  list[0] = w('09:00', '10:00')
  assert.deepEqual(built, { enabled: true, windows: [w('01:00', '02:00')] })
})

test('sameDnd: switched alike and the same windows in the same order', () => {
  assert.ok(sameDnd({ enabled: true, start: '22:30', end: '05:00' }, { enabled: true, start: '22:30', end: '05:00' }))
  assert.ok(!sameDnd({ enabled: true, start: '22:30', end: '05:00' }, { enabled: false, start: '22:30', end: '05:00' }))
  assert.ok(!sameDnd({ enabled: true, start: '22:30', end: '05:00' }, { enabled: true, start: '22:30', end: '06:00' }))
  const a: DndState = { enabled: true, windows: [w('01:00', '02:00'), w('03:00', '04:00')] }
  assert.ok(sameDnd(a, { enabled: true, windows: [w('01:00', '02:00'), w('03:00', '04:00')] }))
  assert.ok(!sameDnd(a, { enabled: true, windows: [w('03:00', '04:00'), w('01:00', '02:00')] }), 'the order is part of it')
  assert.ok(!sameDnd(a, { enabled: true, windows: [w('01:00', '02:00')] }), 'one removed')
})

test('dndStep: what becomes of the list once a change is complete', () => {
  const night = w('22:30', '05:00')
  const noon = w('12:00', '13:00')
  const sent: DndState = { enabled: true, windows: [night, noon] }
  // Nothing to send: not when a field is only passed through either.
  assert.equal(dndStep(sent, sent), 'asked')
  assert.equal(dndStep(sent, sent, 0), 'asked')
  // A window added with ＋, being filled in.
  const added: DndState = { enabled: true, windows: [night, noon, { start: '', end: '' }] }
  assert.equal(dndStep(added, sent, 2), 'unfinished', 'left with no time yet')
  const half: DndState = { enabled: true, windows: [night, noon, { start: '21:00', end: '' }] }
  assert.equal(dndStep(half, sent, 2), 'unfinished', 'its start in, its end not yet: nothing is said')
  assert.deepEqual(dndStep(half, sent), { problem: '第 3 个时段还缺开始或结束时间' }, 'the switch has to save the whole list')
  assert.deepEqual(dndStep(half, sent, 0), { problem: '第 3 个时段还缺开始或结束时间' }, 'so does a change in another window')
  // Complete.
  const full: DndState = { enabled: true, windows: [night, noon, w('21:00', '23:00')] }
  assert.equal(dndStep(full, sent, 2), 'save', 'once both of its times are in; it overlaps the first one')
  assert.equal(dndStep({ enabled: false, windows: [night, noon] }, sent), 'save', 'the switch')
  assert.equal(dndStep({ enabled: true, windows: [noon] }, sent), 'save', 'one deleted')
  assert.equal(dndStep({ enabled: true, windows: [night, noon, w('23:00', '01:00')] }, sent, 2), 'save', 'past midnight is fine')
  // Refused, and why.
  assert.deepEqual(dndStep({ enabled: true, windows: [night, noon, night] }, sent, 2), { problem: '有两个时段完全相同，请改掉其中一个或者删掉它' })
  assert.deepEqual(dndStep({ enabled: false, windows: [] }, sent), { problem: '至少留一个时段，或者关掉免打扰' })
  // The single shape: the one window is the whole list.
  const one: DndState = { enabled: true, start: '22:30', end: '05:00' }
  assert.equal(dndStep(one, one, 0), 'asked')
  assert.equal(dndStep({ enabled: true, start: '', end: '05:00' }, one, 0), 'unfinished')
  assert.deepEqual(dndStep({ enabled: true, start: '', end: '05:00' }, one), { problem: '第 1 个时段还缺开始或结束时间' }, 'the switch cannot save it')
  assert.equal(dndStep({ enabled: true, start: '23:00', end: '05:00' }, one, 0), 'save')
  assert.deepEqual(toWindows(sent), [night, noon])
})

test('mutePill: the badge of a muted app', () => {
  const now = 1_000_000_000_000
  const table: { name: string; until: number | undefined; want: string | null }[] = [
    { name: 'never muted', until: undefined, want: null },
    { name: 'the mute is over', until: now - 1, want: null },
    { name: 'an hour', until: now + HOUR, want: '静音 1 小时' },
    { name: 'eight hours', until: now + 8 * HOUR, want: '静音 8 小时' },
    { name: 'until cancelled', until: MUTED_FOREVER, want: '一直静音' },
  ]
  for (const t of table) assert.equal(mutePill(t.until, now), t.want, t.name)
  // Longer than eight hours, set from the CLI: nothing of its own, so it says until when, in muteText's words.
  const evening = new Date(2026, 0, 15, 18, 30).getTime()
  assert.equal(mutePill(evening + 9 * HOUR, evening), '静音到 01-16 03:30')
})

test('mutedCount and MUTE_OPTIONS', () => {
  const now = 1_000_000_000_000
  const apps: Pick<HomeApp, 'muted_until'>[] = [{}, { muted_until: now + HOUR }, { muted_until: MUTED_FOREVER }, { muted_until: now - 1 }]
  assert.equal(mutedCount(apps, now), 2)
  assert.equal(mutedCount([], now), 0)
  assert.deepEqual(
    MUTE_OPTIONS.map((o) => o.choice),
    ['off', '1h', '8h', 'forever'],
  )
  assert.deepEqual(
    MUTE_OPTIONS.map((o) => o.label),
    ['关闭', '1 小时', '8 小时', '直到取消'],
  )
})

test('howToNotify: the command names where the page is open, and the key stays a variable', () => {
  const t = howToNotify('http://127.0.0.1:7700')
  assert.equal(
    t.command,
    [
      'curl -X POST http://127.0.0.1:7700/api/notify \\',
      '  -H "Authorization: Bearer $HEARTH_NOTIFY_KEY" \\',
      '  -H "Content-Type: application/json" \\',
      `  -d '{"title":"备份完成","body":"耗时 3 分钟"}'`,
    ].join('\n'),
  )
  assert.deepEqual(t.barkNote, {
    before: '已有的 Bark 脚本不用改：把服务器指向 ',
    server: 'http://127.0.0.1:7700/bark',
    after: '，设备 key 换成应用的通知 key。',
  })
  const far = howToNotify(' https://home-server.tailnet-name.ts.net/ ')
  assert.ok(far.command.startsWith('curl -X POST https://home-server.tailnet-name.ts.net/api/notify \\\n  -H "Authorization'), 'no slash doubled')
  assert.equal(far.barkNote.server, 'https://home-server.tailnet-name.ts.net/bark')
  assert.equal(t.command.split('\n').length, 4, 'four lines, as the card shows it')
  assert.equal(t.command.split('\n').filter((l) => l.endsWith(' \\')).length, 3, 'every line but the last continues')
})

test('hasNotifyActivity, partitionNotifyApps, and appNotifyMeta with notify_note', () => {
  const now = new Date(2026, 10, 26, 9, 30).getTime()
  const withNote = { notify_note: '到期前 1 天提醒', notify_7d: 0 }
  const withRecent = { notify_7d: 2, notify_last_at: now }
  const withUnread = { unread: 1, notify_7d: 0 }
  const plain = { notify_7d: 0 }
  assert.equal(hasNotifyActivity(withNote), true)
  assert.equal(hasNotifyActivity(withRecent), true)
  assert.equal(hasNotifyActivity(withUnread), true)
  assert.equal(hasNotifyActivity(plain), false)

  const { active, others } = partitionNotifyApps([plain, withNote, withRecent])
  assert.deepEqual(active, [withNote, withRecent])
  assert.deepEqual(others, [plain])
  assert.equal(appNotifyMeta(withNote, now), '到期前 1 天提醒')
  assert.equal(appNotifyMeta({ ...withNote, unread: 2 }, now), '到期前 1 天提醒 · 2 条未读')
})
