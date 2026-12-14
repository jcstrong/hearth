import assert from 'node:assert/strict'
import test from 'node:test'
import { computeMoreMenuPosition, parsePreviewActionsMessage, parsePreviewAspectMessage, shouldCollapseBuiltins } from './previewBar'

test('parsePreviewActionsMessage ignores non-matching or malformed payloads', () => {
  assert.equal(parsePreviewActionsMessage(null), null)
  assert.equal(parsePreviewActionsMessage(undefined), null)
  assert.equal(parsePreviewActionsMessage('hearth:preview-actions'), null)
  assert.equal(parsePreviewActionsMessage({ type: 'hearth:widget-report', actions: [] }), null)
  assert.equal(parsePreviewActionsMessage({ type: 'hearth:preview-actions', actions: 'bad' }), null)
  assert.deepEqual(parsePreviewActionsMessage({ type: 'hearth:preview-actions', actions: [] }), [])
})

test('parsePreviewActionsMessage enforces limits, deduplication, truncation, and boolean coercion', () => {
  const longId = 'a'.repeat(41)
  const parsed = parsePreviewActionsMessage({
    type: 'hearth:preview-actions',
    actions: [
      { id: '', label: '空ID' },
      { id: longId, label: '过长ID' },
      { id: 'blank-label', label: '   ' },
      { id: 'prev', label: '  上一张  ', active: 1, disabled: 'yes' },
      { id: 'prev', label: '重复ID' },
      { id: 'next', label: '下一张', active: true, disabled: false, title: '  查看下一张照片  ' },
      { id: 'long-cjk', label: '一二三四五六七八九十甲乙丙' },
      { id: 'emoji', label: '🎨✨📷🎬🎭🎪🎯🎫🎬🎥📷✨🎨' },
      { id: 'fifth', label: '第五个被截断' },
    ],
  })

  assert.deepEqual(parsed, [
    { id: 'prev', label: '上一张', active: false, disabled: false },
    { id: 'next', label: '下一张', active: true, disabled: false, title: '查看下一张照片' },
    { id: 'long-cjk', label: '一二三四五六七八九十甲…', active: false, disabled: false, title: '一二三四五六七八九十甲乙丙' },
    { id: 'emoji', label: '🎨✨📷🎬🎭🎪🎯🎫🎬🎥📷…', active: false, disabled: false, title: '🎨✨📷🎬🎭🎪🎯🎫🎬🎥📷✨🎨' },
  ])

  const longTitle = '标'.repeat(70)
  const titleCapped = parsePreviewActionsMessage({
    type: 'hearth:preview-actions',
    actions: [{ id: 'info', label: '信息', title: longTitle }],
  })
  assert.equal(titleCapped?.[0].title, '标'.repeat(60))
})

test('shouldCollapseBuiltins preserves normal previews and collapses only when space is tight', () => {
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 320, narrow: true, titleWidth: 200, agentWidth: 0, sysWidth: 394 }),
    false,
  )

  // Wide landscape desktop (1160px, available 1136px) with 4 agent actions (~260px) stays expanded.
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 1136, narrow: false, titleWidth: 140, agentWidth: 260, sysWidth: 394 }),
    false,
  )

  // Medium desktop (720px, available 696px) with 3 agent actions (~200px) collapses.
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 696, narrow: false, titleWidth: 140, agentWidth: 200, sysWidth: 394 }),
    true,
  )

  // Portrait desktop (420px, available 396px, narrow) with 1 agent action (~56px) collapses because sysWidth is 394px.
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 396, narrow: true, titleWidth: 120, agentWidth: 56, sysWidth: 394 }),
    true,
  )

  // Phone (390px, available 366px, narrow, sysWidth 128px): 2 compact actions fit, 4 actions collapse.
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 366, narrow: true, titleWidth: 120, agentWidth: 120, sysWidth: 128 }),
    false,
  )
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 366, narrow: true, titleWidth: 120, agentWidth: 240, sysWidth: 128 }),
    true,
  )

  // Huge titleWidth caps at PREVIEW_TITLE_RESERVE_MAX (168px) instead of collapsing a 1160px bar.
  assert.equal(
    shouldCollapseBuiltins({ availableWidth: 1136, narrow: false, titleWidth: 500, agentWidth: 260, sysWidth: 394 }),
    false,
  )
})

test('computeMoreMenuPosition clamps near viewport edges', () => {
  assert.deepEqual(
    computeMoreMenuPosition({ right: 1140, top: 820 }, { width: 1200, height: 900 }),
    { right: 60, bottom: 86 },
  )
  assert.deepEqual(
    computeMoreMenuPosition({ right: 1198, top: 899 }, { width: 1200, height: 900 }),
    { right: 8, bottom: 8 },
  )
})

test('parsePreviewAspectMessage validates, clamps, and resets content aspect ratios', () => {
  assert.equal(parsePreviewAspectMessage(null), null)
  assert.equal(parsePreviewAspectMessage({ type: 'hearth:preview-actions', actions: [] }), null)
  assert.equal(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: Number.NaN }), null)
  assert.equal(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: -1 }), null)
  assert.equal(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: '0:0' }), null)
  assert.equal(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: 'bad' }), null)

  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: null }), { aspect: null })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: '' }), { aspect: null })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: 'auto' }), { aspect: null })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: 0 }), { aspect: null })

  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: 16 / 9 }), { aspect: 16 / 9 })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: '16:9' }), { aspect: 16 / 9 })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: '4/3' }), { aspect: 4 / 3 })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: ' 3 : 2 ' }), { aspect: 1.5 })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: '1.5' }), { aspect: 1.5 })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', width: 1920, height: 1080 }), { aspect: 16 / 9 })

  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: 0.1 }), { aspect: 0.5 })
  assert.deepEqual(parsePreviewAspectMessage({ type: 'hearth:preview-aspect', ratio: 10 }), { aspect: 2.4 })
})
