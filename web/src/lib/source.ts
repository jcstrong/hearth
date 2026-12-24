import { t } from '../i18n'
import type { HomeApp } from './types'

// Where an app came from, in the words every place that names a source uses:
// the cells of the「添加应用」panel, the head of its menus and the default
// preview. An app adopted from discovery keeps what its service was (the
// container, the process, the local address it answered on), so it still reads
// as Docker or as a port once its candidate row is gone.

/** How a source is written: a short tag, and the detail that follows it. */
export interface SourceInfo {
  /** `Docker`, `端口`, `手动添加`, `Agent 添加`, `发布` or `预装`; empty for a source this front end does not know. */
  tag: string
  /** The container of a Docker service, "<process> :<port>" for one found on a port; empty where there is no such detail. */
  meta: string
}

const TAG = {
  get manual() {
    return t('source.manual')
  },
  get mcp() {
    return t('source.mcp')
  },
  get cli() {
    return t('source.publish')
  },
  get api() {
    return t('source.publish')
  },
  get builtin() {
    return t('source.builtin')
  },
} as const satisfies Record<Exclude<HomeApp['source'], 'discovered'>, string>

/** True for a source that has a tag of its own (looked up among the table's own keys, never up a prototype). */
function tagged(s: unknown): s is keyof typeof TAG {
  return typeof s === 'string' && Object.hasOwn(TAG, s)
}

/** A text field as a source can show it: the string when it is one and not empty, else "". */
function text(v: unknown): string {
  return typeof v === 'string' && v !== '' ? v : ''
}

/**
 * The port an http(s) address names; null for any other address. The parser
 * drops a default port, so 80 and 443 are read off the protocol.
 */
function portOf(address: unknown): number | null {
  if (typeof address !== 'string') return null
  let u: URL
  try {
    u = new URL(address)
  } catch {
    return null
  }
  const https = u.protocol === 'https:'
  if (!https && u.protocol !== 'http:') return null
  if (u.port !== '') return Number(u.port)
  return https ? 443 : 80
}

/** Where an app came from. Never throws: a field that is missing or malformed only leaves its detail out. */
export function appSource(app: Pick<HomeApp, 'source' | 'container' | 'process' | 'local_url'>): SourceInfo {
  const source: unknown = app.source
  if (source !== 'discovered') return { tag: tagged(source) ? TAG[source] : '', meta: '' }
  const container = text(app.container)
  if (container !== '') return { tag: 'Docker', meta: container }
  const process = text(app.process)
  const port = portOf(app.local_url)
  if (port === null) return { tag: t('source.port'), meta: process }
  return { tag: t('source.port'), meta: `${process === '' ? '' : `${process} `}:${port}` }
}

/** The source on one line, as the head of a menu shows it under the name: "Docker · plex", or the tag alone. */
export function sourceLine(s: SourceInfo): string {
  return s.meta === '' ? s.tag : `${s.tag} · ${s.meta}`
}
