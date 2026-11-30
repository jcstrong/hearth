import { test } from 'node:test'
import assert from 'node:assert/strict'
import { NOTICE_TEXT, noticeActions, type NoticeKind } from './EmbedNotice'

// The words of a notice and the buttons it comes with are pure, so they are
// pinned here; how a notice is laid out and what its buttons do when pressed
// are walked through in a browser.

const KINDS: NoticeKind[] = ['blocked', 'unreachable', 'mixed', 'invalid', 'no-address']

test('every notice says what is wrong in a line and why under it', () => {
  for (const kind of KINDS) {
    assert.ok(NOTICE_TEXT[kind].title.length > 0 && !NOTICE_TEXT[kind].title.endsWith('。'), `${kind}: a title is a line`)
    assert.ok(NOTICE_TEXT[kind].desc.length > NOTICE_TEXT[kind].title.length, `${kind}: the reason says more`)
    assert.ok(NOTICE_TEXT[kind].desc.endsWith('。'), `${kind}: the reason is a sentence`)
  }
  assert.ok(NOTICE_TEXT['no-address'].desc.includes('没有可以打开的地址'))
})

test('the buttons of a notice: the one that matters first, and the way out always there', () => {
  const labels = (kind: NoticeKind, canRetry: boolean): string[] => noticeActions(kind, canRetry).map((b) => `${b.label}${b.primary ? '*' : ''}`)
  // A page that did not arrive: 重试 leads, 打开应用 follows.
  assert.deepEqual(labels('unreachable', true), ['重试*', '打开应用'])
  assert.deepEqual(labels('unreachable', false), ['打开应用'], 'nothing to retry with')
  // A page that refuses or is blocked: only the way out.
  assert.deepEqual(labels('blocked', true), ['打开应用*'])
  assert.deepEqual(labels('invalid', true), ['打开应用'])
  assert.deepEqual(labels('no-address', true), ['打开应用'])
  // Mixed content: the way out, and where the HTTPS address is made.
  assert.deepEqual(labels('mixed', true), ['打开应用*', '填 HTTPS 地址'])
  for (const kind of KINDS) {
    const list = noticeActions(kind, true)
    // One button is made the primary one where there is a choice to steer to; a lone way out stays plain, except from a page that refuses.
    const steer = kind === 'mixed' || kind === 'unreachable' || kind === 'blocked' ? 1 : 0
    assert.equal(list.filter((b) => b.primary).length, steer, `${kind}: which button is the primary one`)
    assert.ok(list.length <= 2, `${kind}: at most two buttons`)
  }
})
