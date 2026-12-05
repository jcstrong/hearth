import { lanAddress } from '../lib/open'
import type { AppMetaPatch, HomeApp } from '../lib/types'
import { validLinkUrl } from './appform'

export type AddressTabId = 'lan' | 'remote' | 'hearth' | 'other'
export type AddressField = 'local_url' | 'remote_url' | 'url'

export interface AddressRailItem {
  id: AddressTabId
  label: string
  url: string
  editable: boolean
  /** True for non-directly-reachable addresses (e.g. 127.0.0.1 auto-filled on scan/publish). */
  unusable?: boolean
  field?: AddressField
  allowClear?: boolean
  placeholder?: string
  emptyText?: string
  hint?: string
}

export type AddressEditResult =
  | { ok: true; patch: AppMetaPatch | null }
  | { ok: false; error: string }

function parseHost(raw: string): string | null {
  try {
    return new URL(raw).hostname.replace(/^\[|\]$/g, '').toLowerCase()
  } catch {
    return null
  }
}

function parseIPv4(host: string): [number, number, number, number] | null {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host)
  if (!m) return null
  const parts = [Number(m[1]), Number(m[2]), Number(m[3]), Number(m[4])]
  if (parts.some((n) => n > 255)) return null
  return parts as [number, number, number, number]
}

/** Whether hostname is a Tailscale MagicDNS name or CGNAT IP (100.64.0.0/10). */
export function isTailscaleHost(hostname: string): boolean {
  const h = hostname.replace(/^\[|\]$/g, '').toLowerCase()
  if (h.endsWith('.ts.net')) return true
  const ip = parseIPv4(h)
  return ip !== null && ip[0] === 100 && ip[1] >= 64 && ip[1] <= 127
}

/** Whether a URL points to a Tailscale address. */
export function isTailscaleAddress(raw: string): boolean {
  const h = parseHost(raw)
  return h !== null && isTailscaleHost(h)
}

/**
 * Whether a URL is not directly usable from other devices on the network:
 * loopback (127.0.0.0/8, localhost, ::1), unspecified (0.0.0.0, ::), or
 * link-local (169.254.0.0/16, fe80::/10).
 */
export function isUnusableAddress(raw: string): boolean {
  const h = parseHost(raw)
  if (h === null) return false
  if (h === 'localhost' || h === '::1' || h === '::' || h === '0.0.0.0') return true
  if (h.startsWith('fe80:')) return true
  const ip = parseIPv4(h)
  if (ip !== null) {
    if (ip[0] === 127 || ip[0] === 0) return true
    if (ip[0] === 169 && ip[1] === 254) return true
  }
  return false
}

/** Whether a URL points to a private LAN IP or local hostname. */
export function isLanAddress(raw: string): boolean {
  const h = parseHost(raw)
  if (h === null || isUnusableAddress(raw) || isTailscaleHost(h)) return false
  const ip = parseIPv4(h)
  if (ip !== null) {
    if (ip[0] === 10) return true
    if (ip[0] === 172 && ip[1] >= 16 && ip[1] <= 31) return true
    if (ip[0] === 192 && ip[1] === 168) return true
    return false
  }
  if (h.endsWith('.local') || h.endsWith('.lan') || h.endsWith('.internal') || h.endsWith('.home.arpa')) {
    return true
  }
  // Single-label hostname (e.g. "nas", "ubuntu") without a dot.
  return !h.includes('.') && !h.includes(':')
}

/**
 * Builds the address rail items for an app from its stored addresses and
 * Hearth's LAN access port. Builtin apps default to their same-origin page
 * under Hearth when no custom address is stored.
 */
export function buildAddressItems(
  app: Pick<HomeApp, 'kind' | 'source' | 'url' | 'local_url' | 'remote_url' | 'lan_port'> & Partial<Pick<HomeApp, 'id'>>,
  pageHostname: string,
  pageOrigin?: string,
): AddressRailItem[] {
  const canEdit = app.kind === 'link' || app.kind === 'builtin' || app.source === 'discovered'
  const rawLocal = (app.local_url ?? '').trim()
  const rawRemote = (app.remote_url ?? '').trim()
  const rawUrl = (app.url ?? '').trim()
  const hearthUrl = lanAddress(app, pageHostname) ?? ''

  let lanUrl = ''
  let lanField: AddressField = 'local_url'
  let remoteUrl = ''
  let remoteField: AddressField = 'remote_url'
  let otherUrl = ''

  if (rawLocal !== '') {
    if (isUnusableAddress(rawLocal)) {
      otherUrl = rawLocal
    } else if (isTailscaleAddress(rawLocal)) {
      if (rawRemote === '') remoteUrl = rawLocal
    } else {
      lanUrl = rawLocal
      lanField = 'local_url'
    }
  }

  if (rawRemote !== '') {
    remoteUrl = rawRemote
    remoteField = 'remote_url'
  }

  if (rawUrl !== '' && rawUrl !== lanUrl && rawUrl !== remoteUrl && rawUrl !== otherUrl) {
    if (isUnusableAddress(rawUrl)) {
      if (otherUrl === '') otherUrl = rawUrl
    } else if (isLanAddress(rawUrl)) {
      if (lanUrl === '') {
        lanUrl = rawUrl
        lanField = 'url'
      }
    } else if (remoteUrl === '') {
      remoteUrl = rawUrl
      remoteField = 'url'
    }
  }

  if (app.kind === 'builtin' && app.id && lanUrl === '' && remoteUrl === '' && otherUrl === '') {
    const origin =
      pageOrigin && pageOrigin !== 'null'
        ? pageOrigin.replace(/\/+$/, '')
        : `${isTailscaleHost(pageHostname) ? 'https' : 'http'}://${pageHostname.includes(':') && !pageHostname.startsWith('[') ? `[${pageHostname}]` : pageHostname}`
    const builtinUrl = `${origin}/apps/${encodeURIComponent(app.id)}/`
    if (isTailscaleHost(pageHostname) || (pageOrigin?.startsWith('https:') ?? false)) {
      remoteUrl = builtinUrl
    } else {
      lanUrl = builtinUrl
    }
  }

  const hasOtherUsable = (exclude: AddressTabId): boolean => {
    if (exclude !== 'lan' && lanUrl !== '') return true
    if (exclude !== 'remote' && remoteUrl !== '') return true
    if (exclude !== 'other' && otherUrl !== '') return true
    return false
  }

  const items: AddressRailItem[] = []

  if (lanUrl !== '' || canEdit) {
    items.push({
      id: 'lan',
      label: '局域网',
      url: lanUrl,
      editable: canEdit,
      field: lanField,
      allowClear: lanField !== 'url' || hasOtherUsable('lan'),
      placeholder: 'http://192.168.1.10:8080/',
      emptyText: '未配置',
      hint: '局域网内可直接打开的地址',
    })
  }

  items.push({
    id: 'remote',
    label: '远程',
    url: remoteUrl,
    editable: canEdit,
    field: remoteField,
    allowClear: remoteField !== 'url' || hasOtherUsable('remote'),
    placeholder: 'https://…',
    emptyText: canEdit ? '未配置' : '未暴露',
    hint: 'Tailnet 或公网远程访问地址',
  })

  if (hearthUrl !== '') {
    items.push({
      id: 'hearth',
      label: 'Hearth 访问端口',
      url: hearthUrl,
      editable: false,
      hint: '由 Hearth 分配的局域网访问端口，转发到本机应用',
    })
  }

  if (otherUrl !== '') {
    items.push({
      id: 'other',
      label: '其他',
      url: otherUrl,
      editable: false,
      unusable: true,
      hint: '仅本机可用或不可直接访问的地址（扫描/发布时自动填入）',
    })
  }

  return items
}

/**
 * Picks which tab should be expanded by default, matching how Hearth opens
 * the app from the current page (remote-first over HTTPS/Tailscale, LAN-first
 * otherwise).
 */
export function defaultActiveAddress(
  items: readonly AddressRailItem[],
  pageHostname: string,
  secure: boolean,
): AddressTabId {
  const preferRemote = secure || isTailscaleHost(pageHostname)
  const order: readonly AddressTabId[] = preferRemote
    ? ['remote', 'hearth', 'lan', 'other']
    : ['lan', 'hearth', 'remote', 'other']
  for (const id of order) {
    const found = items.find((it) => it.id === id && it.url !== '')
    if (found) return found.id
  }
  return items[0]?.id ?? 'lan'
}

/** Validates an edited rail input and builds the AppMetaPatch to send. */
export function patchForAddressEdit(item: AddressRailItem, rawValue: string): AddressEditResult {
  if (!item.editable || !item.field) return { ok: true, patch: null }
  const value = rawValue.trim()
  if (value === item.url) return { ok: true, patch: null }
  if (value === '') {
    if (!item.allowClear) return { ok: false, error: '至少保留一个有效地址' }
    return { ok: true, patch: { [item.field]: '' } }
  }
  if (!validLinkUrl(value)) {
    return { ok: false, error: '地址格式不正确，未保存' }
  }
  if (item.id === 'lan' && item.field === 'url') {
    return { ok: true, patch: { local_url: value, url: value } }
  }
  return { ok: true, patch: { [item.field]: value } }
}
