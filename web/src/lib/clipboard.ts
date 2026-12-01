/**
 * Copies text to the clipboard and reports whether it worked. The async API
 * needs a secure context (https or localhost); a Hearth opened over plain http
 * on a LAN address falls back to a hidden textarea and execCommand.
 */
export async function copyText(text: string): Promise<boolean> {
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // fall through to the legacy path (permission denied, document not focused)
    }
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.top = '0'
  ta.style.left = '-9999px'
  document.body.appendChild(ta)
  const active = document.activeElement as HTMLElement | null
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  active?.focus?.()
  return ok
}

/**
 * Copies text that must be fetched first while preserving the click's user
 * gesture in browsers that support `ClipboardItem` with a Promise. Falls back
 * to `copyText` after awaiting when `ClipboardItem` / `clipboard.write` is
 * unavailable (e.g. plain HTTP on a LAN address) or fails, returning the
 * fetched text so callers can offer a tap-to-copy toast on failure.
 */
export async function copyAsyncText(load: () => Promise<string>): Promise<{ ok: boolean; text: string }> {
  const textPromise = load()
  if (typeof window !== 'undefined' && window.isSecureContext && navigator.clipboard?.write && typeof ClipboardItem !== 'undefined') {
    try {
      await navigator.clipboard.write([
        new ClipboardItem({
          'text/plain': textPromise.then((t) => new Blob([t], { type: 'text/plain' })),
        }),
      ])
      return { ok: true, text: await textPromise }
    } catch {
      // Fall through to legacy copy after awaiting textPromise (or rethrow load error).
    }
  }
  const text = await textPromise
  return { ok: await copyText(text), text }
}
