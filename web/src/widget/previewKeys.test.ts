import assert from 'node:assert/strict'
import test from 'node:test'
import { isTextOrMediaElement, shouldClosePreviewOnKey, type PreviewKeyEventLike } from './previewKeys'

function keyEvent(overrides: Partial<PreviewKeyEventLike> = {}): PreviewKeyEventLike {
  return {
    key: ' ',
    defaultPrevented: false,
    isComposing: false,
    repeat: false,
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    target: { nodeType: 1, tagName: 'BODY' },
    ...overrides,
  }
}

test('isTextOrMediaElement distinguishes text/media controls from ordinary elements', () => {
  for (const tagName of ['INPUT', 'TEXTAREA', 'SELECT', 'VIDEO', 'AUDIO', 'input', 'video']) {
    assert.equal(isTextOrMediaElement({ nodeType: 1, tagName }), true)
  }
  assert.equal(isTextOrMediaElement({ nodeType: 1, tagName: 'DIV', isContentEditable: true }), true)

  for (const tagName of ['BODY', 'DIV', 'BUTTON', 'A', 'SPAN']) {
    assert.equal(isTextOrMediaElement({ nodeType: 1, tagName }), false)
  }
  assert.equal(isTextOrMediaElement({ nodeType: 3, tagName: 'INPUT' }), false)
  assert.equal(isTextOrMediaElement(null), false)
  assert.equal(isTextOrMediaElement(undefined), false)
})

test('shouldClosePreviewOnKey closes on Space for ordinary elements and buttons', () => {
  for (const tagName of ['BODY', 'DIV', 'BUTTON', 'A']) {
    assert.equal(shouldClosePreviewOnKey(keyEvent({ target: { nodeType: 1, tagName } })), true)
  }
})

test('shouldClosePreviewOnKey ignores Space in text, form, editable, or media controls', () => {
  for (const tagName of ['INPUT', 'TEXTAREA', 'SELECT', 'VIDEO', 'AUDIO']) {
    assert.equal(shouldClosePreviewOnKey(keyEvent({ target: { nodeType: 1, tagName } })), false)
    assert.equal(shouldClosePreviewOnKey(keyEvent(), { nodeType: 1, tagName }), false)
  }
  assert.equal(
    shouldClosePreviewOnKey(keyEvent({ target: { nodeType: 1, tagName: 'DIV', isContentEditable: true } })),
    false,
  )
  assert.equal(
    shouldClosePreviewOnKey(keyEvent(), { nodeType: 1, tagName: 'DIV', isContentEditable: true }),
    false,
  )
})

test('shouldClosePreviewOnKey respects modifiers, repeat, composition, and defaultPrevented', () => {
  assert.equal(shouldClosePreviewOnKey(keyEvent({ shiftKey: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ ctrlKey: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ metaKey: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ altKey: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ repeat: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ isComposing: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ defaultPrevented: true })), false)
})

test('shouldClosePreviewOnKey handles Escape and ignores unrelated keys', () => {
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'Escape', target: { nodeType: 1, tagName: 'INPUT' } })), true)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'Escape', defaultPrevented: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'Escape', isComposing: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'Escape', repeat: true })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'Escape', metaKey: true })), false)

  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'Enter' })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'ArrowRight' })), false)
  assert.equal(shouldClosePreviewOnKey(keyEvent({ key: 'a' })), false)
})
