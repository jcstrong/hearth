/**
 * Pure URL normalization and LAN-vs-remote classification helpers for the
 * quick-add-link dialog. Mirrors `internal/service/quick_link.go` so the UI
 * can show immediate feedback as the user types.
 */

const LAN_SUFFIXES = [
  '.local',
  '.lan',
  '.home',
  '.home.arpa',
  '.internal',
  '.localdomain',
  '.intranet',
  '.corp',
  '.localhost',
]

function parseIPv4(host: string): [number, number, number, number] | null {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host)
  if (!m) return null
  const parts = [Number(m[1]), Number(m[2]), Number(m[3]), Number(m[4])] as [number, number, number, number]
  if (parts.some((n) => n > 255)) return null
  return parts
}

function isIPv6Literal(host: string): boolean {
  return host.includes(':')
}

/** Reports whether `host` (without port or brackets) is a LAN / loopback host. */
export function isLanHost(host: string): boolean {
  const h = host.trim().replace(/^\[|\]$/g, '').replace(/\.$/, '').toLowerCase()
  if (h === '') return false
  if (h.endsWith('.ts.net')) return false
  const v4 = parseIPv4(h)
  if (v4) {
    const [a, b] = v4
    // Tailscale CGNAT 100.64.0.0/10 is remote.
    if (a === 100 && b >= 64 && b <= 127) return false
    // Loopback, RFC1918, link-local.
    if (a === 127 || a === 10) return true
    if (a === 172 && b >= 16 && b <= 31) return true
    if (a === 192 && b === 168) return true
    if (a === 169 && b === 254) return true
    return false
  }
  if (isIPv6Literal(h)) {
    return h === '::1' || h.startsWith('fc') || h.startsWith('fd') || h.startsWith('fe80:')
  }
  if (h === 'localhost') return true
  if (LAN_SUFFIXES.some((s) => h.endsWith(s))) return true
  if (!h.includes('.')) return true
  return false
}

function extractAuthorityHost(rawWithoutScheme: string): string {
  const cut = rawWithoutScheme.search(/[/?#]/)
  const authority = cut >= 0 ? rawWithoutScheme.slice(0, cut) : rawWithoutScheme
  if (authority.startsWith('[')) {
    const end = authority.indexOf(']')
    return end > 0 ? authority.slice(1, end) : authority
  }
  const colon = authority.lastIndexOf(':')
  return colon > 0 ? authority.slice(0, colon) : authority
}

/**
 * Normalizes a user-typed link into an absolute http(s) URL, adding http://
 * for LAN/IP hosts and https:// for remote domains when no scheme is given.
 * Returns null if the input is empty or cannot form a valid http(s) URL.
 */
export function normalizeQuickLinkUrl(raw: string): string | null {
  const s = raw.trim()
  if (s === '' || /\s/.test(s)) return null
  let candidate = s
  if (!candidate.includes('://')) {
    const host = extractAuthorityHost(candidate)
    if (host === '') return null
    const scheme = isLanHost(host) || parseIPv4(host) !== null || isIPv6Literal(host) ? 'http://' : 'https://'
    candidate = scheme + candidate
  }
  try {
    const u = new URL(candidate)
    if ((u.protocol !== 'http:' && u.protocol !== 'https:') || u.hostname === '' || u.username !== '' || u.password !== '') {
      return null
    }
    return candidate
  } catch {
    return null
  }
}

export type QuickLinkScope = 'lan' | 'remote'

/** Classifies a raw user input as 'lan' or 'remote', or null when not yet a valid URL. */
export function classifyQuickLink(raw: string): QuickLinkScope | null {
  const norm = normalizeQuickLinkUrl(raw)
  if (norm === null) return null
  try {
    const u = new URL(norm)
    return isLanHost(u.hostname) ? 'lan' : 'remote'
  } catch {
    return null
  }
}
