export interface PreviewKeyEventLike {
  key: string
  defaultPrevented: boolean
  isComposing: boolean
  repeat: boolean
  ctrlKey: boolean
  metaKey: boolean
  altKey: boolean
  shiftKey: boolean
  target: unknown
}

const TEXT_OR_MEDIA_TAGS = new Set(['INPUT', 'TEXTAREA', 'SELECT', 'VIDEO', 'AUDIO'])

/**
 * True when `el` is a text/form input or media control where Space should
 * keep its native meaning (typing a space or toggling playback).
 */
export function isTextOrMediaElement(el: unknown): boolean {
  if (!el || typeof el !== 'object') return false
  const node = el as { nodeType?: unknown; isContentEditable?: unknown; tagName?: unknown }
  if (node.nodeType !== 1) return false
  if (node.isContentEditable === true) return true
  if (typeof node.tagName === 'string' && TEXT_OR_MEDIA_TAGS.has(node.tagName.toUpperCase())) return true
  return false
}

/**
 * Decides whether a keydown inside an embedded preview iframe should close
 * the preview overlay.
 */
export function shouldClosePreviewOnKey(e: PreviewKeyEventLike, activeElement?: unknown): boolean {
  if (e.defaultPrevented || e.isComposing || e.repeat) return false
  if (e.ctrlKey || e.metaKey || e.altKey) return false
  if (e.key === 'Escape') return true
  if (e.key === ' ' && !e.shiftKey) {
    if (isTextOrMediaElement(e.target) || isTextOrMediaElement(activeElement)) return false
    return true
  }
  return false
}
