import { resolveOpenTarget } from '../lib/open'
import { ApiError } from '../lib/api'
import type { AppMetaPatch, HomeApp, Integration, PreviewOrientation } from '../lib/types'
import { previewMixed } from '../lib/widget'
import { validLinkUrl } from './appform'

// The app page's preview settings: whether the server keeps them, what the
// fields accept, and which address a preview, or a framed region, starts from.
// Pure; the page does the rest.

export const PREVIEW_ORIENTATIONS: readonly { value: PreviewOrientation; label: string }[] = [
  { value: 'auto', label: '自动' },
  { value: 'portrait', label: '竖屏' },
  { value: 'landscape', label: '横屏' },
]

/**
 * Whether the server keeps an app's preview settings (预览地址、画幅方向).
 * It says so by sending `preview_orientation` on the app — always, `auto`
 * while nothing is stored; the address is left out while it is empty, so it
 * cannot be the sign. A server from before the settings sends neither field.
 */
export function supportsPreview(app: Pick<HomeApp, 'preview_orientation'>): boolean {
  return 'preview_orientation' in app
}

/** How a page is previewed; a missing field (a server from before the settings) means auto. */
export function orientationOf(app: Pick<HomeApp, 'preview_orientation'>): PreviewOrientation {
  return app.preview_orientation ?? 'auto'
}

/** What was typed into the address field; "" when left empty, which means the app's own page. */
export const previewUrlOf = (text: string): string => text.trim()

const HOSTED_WIDGET_PATH_RE = /^\/w\/[a-z0-9][a-z0-9-]*\/[a-z0-9][a-z0-9-]{0,31}$/

/** Whether url is a Hearth-hosted preview widget path (optionally scoped to appId). */
export function isHostedPreviewPath(url: string, appId?: string): boolean {
  if (!HOSTED_WIDGET_PATH_RE.test(url)) return false
  if (!appId) return true
  return url.startsWith(`/w/${appId}/`)
}

/** Why a typed preview address cannot be saved, or null. Empty is fine. */
export function previewUrlProblem(url: string, appId?: string): string | null {
  if (url === '' || validLinkUrl(url) || isHostedPreviewPath(url, appId)) return null
  return '填完整的 http(s) 地址（如 http://192.168.1.10:8096/），或托管预览路径 /w/' + (appId || '<app_id>') + '/<name>'
}

/** The code the server refuses a preview address with: it saw the page refuse to be framed. */
export const PREVIEW_REFUSED_CODE = 'preview_not_embeddable'
/** Said under the address field while it holds an address the server refused to keep. */
export const PREVIEW_REFUSED_TEXT = '该页面不允许被嵌入，无法配置为预览'

/** Whether a failed write is the server refusing the preview address; nothing was saved then. */
export function previewRefused(e: unknown): boolean {
  return e instanceof ApiError && e.code === PREVIEW_REFUSED_CODE
}

/** Said under the address field after an address that this page cannot show was not kept. */
export const PREVIEW_MIXED_TEXT = '主屏通过 HTTPS 打开，HTTP 页面会被浏览器拦截；这个地址没有保存，请填 HTTPS 地址'

/** What saving a typed preview address comes to, once it is well-formed (previewUrlProblem). */
export type PreviewUrlSave =
  /** Nothing to write: the address is what the app has. */
  | { kind: 'unchanged' }
  /** Store it. */
  | { kind: 'store'; url: string }
  /**
   * An HTTP page inside this HTTPS one, which the browser blocks
   * (lib/widget.ts previewMixed): it is not kept. The app's own address is
   * deleted when it was this one (`clear`), and left as it is otherwise.
   */
  | { kind: 'mixed'; clear: boolean }

/**
 * Whether a typed preview address can be shown where this page is opened,
 * and so whether it is kept. Only the browser knows whether the page is
 * HTTPS, so the server cannot say it; the preview decides the same way
 * (lib/embed.ts), so an address kept here is one the preview can load.
 */
export function previewUrlSave(app: HomeApp, url: string, pageHostname: string, secure: boolean, pageOrigin?: string): PreviewUrlSave {
  if (previewMixed({ ...app, preview_url: url }, pageHostname, secure, pageOrigin)) return { kind: 'mixed', clear: url === (app.preview_url ?? '') }
  if (url === (app.preview_url ?? '')) return { kind: 'unchanged' }
  return { kind: 'store', url }
}

/**
 * How a write of the preview settings came out: saved; refused, because the
 * page will not be framed — the section says so under the field itself; or
 * failed, which the page toasts.
 */
export type PreviewSave = 'saved' | 'refused' | 'failed'

/** Formats registered integrations (without secrets) for copying into an agent request. */
export function formatAgentIntegrationsHint(appId: string, integrations: readonly Integration[]): string {
  if (integrations.length === 0) return ''
  const lines = integrations.map((it) => {
    const proxy = `/api/apps/${encodeURIComponent(appId)}/integrations/${encodeURIComponent(it.name)}/proxy/`
    const details = [it.url ? `上游 ${it.url}` : '', it.note ? it.note : ''].filter(Boolean).join(' · ')
    if (it.url && ((it.auth_kind && it.auth_kind !== 'none') || it.key_hint)) {
      const held = it.key_hint ? `已代持密钥 ${it.key_hint}` : '已配鉴权转发'
      return `- ${it.name}${details ? `（${details}）` : ''}：${held}；页面免密请求 GET ${proxy}<path>，Agent 探查接口调 app_api_get（或 \`hearth app api ${appId} "${it.name}" <path>\`）`
    }
    return `- ${it.name}${details ? `（${details}）` : ''}${it.url ? `；代理前缀 GET ${proxy}<path>` : ''}`
  })
  return `\n\n已配置集成 API（密钥由 Hearth 后端保管，切勿将密钥写入 HTML 或提示词）：\n${lines.join('\n')}`
}

/** Builds the agent prompt copied from 设置 › 应用 › 预览. */
export function agentPreviewRequest(
  app: Pick<HomeApp, 'id' | 'name' | 'preview_url'>,
  integrations: readonly Integration[] = [],
  appContextPrompt?: string,
): string {
  const lines = [
    `请为本机 Hearth 应用 ${app.id}（${app.name}）制作或修改交互预览页面。`,
    '',
    '执行步骤（Hearth 是本机已安装的本地服务与 CLI/MCP 工具，请勿联网搜索，也勿查阅 Hearth 源码）：',
    '1. 先运行 `hearth agent-docs` 阅读组件约定、kit 语义颜色变量与 lint 规则（如需最新状态可运行 `hearth app context ' + app.id + ' --prompt` 或调用 MCP 工具 `app_context`）。',
    '2. 如需读取外部 API 且涉及密钥，用 MCP `app_set_meta` 或 CLI `hearth app meta ' + app.id + ' --integration \'<name>|<url>|<note>|<auth_kind>|<auth_name>\'`（后两段可省）登记集成代理，都可预设 auth_kind/auth_name；页面内免密请求 `/api/apps/' + app.id + '/integrations/<name>/proxy/<path>`，切勿将密钥写入 HTML。',
    '3. 调用 MCP 工具 `widget_set`（或 CLI `hearth app widget set ' + app.id + ' preview --source page --file <path> --as-preview --agent <你的名字>`），传入 source="page"、name="preview"、hosting="hearth"、as_preview=true（仅用于预览可不传 sizes），Hearth 会将其托管在 /w/' + app.id + '/preview 并在空格预览弹窗中展示，请使用 kit 语义颜色变量并做好响应式布局。',
    '4. 完成标准：写入返回 `applied` 且 `warnings` 中 lint 警告清零（如有警告按 `fix_hint` 修复后重提）；对返回的预览地址（`preview_url`）验证 HTTP 200（如有集成代理同时确认接口连通）。',
    '5. 完成后回复用户：`change_id`（便于 `hearth change revert <change_id>` 回滚）、组件名与预览地址；如集成 API 需用户在「设置 › 应用详情 › 集成的 API」补填密钥请一并说明。',
  ]
  const body = lines.join('\n')
  const ctx = appContextPrompt?.trim()
  if (ctx) return `${body}\n\n---\n${ctx}`
  return body + formatAgentIntegrationsHint(app.id, integrations)
}

/** The write that saves both settings. */
export function previewPatch(url: string, orientation: PreviewOrientation): AppMetaPatch {
  return { preview_url: url, preview_orientation: orientation }
}

/**
 * The address the app's page is previewed from: the app's own preview
 * address, else the one a click opens it at. Null when there is none.
 */
export function previewAddress(app: HomeApp, pageHostname: string, secure: boolean, pageOrigin?: string): string | null {
  const own = (app.preview_url ?? '').trim()
  if (own !== '') return own
  const target = resolveOpenTarget(app, pageHostname, secure, pageOrigin)
  return 'url' in target ? target.url : null
}

/**
 * The address a region of the app's page is declared with, before it is
 * framed: the app's own preview address, else the address the app lives at
 * on its machine — the one form of it that every device can recognise and
 * take to its own way of reaching the app (lib/embed.ts). The server keeps
 * only the origin of it for a link it recognised as this machine's address,
 * so the path of the link's own address is carried onto it; an address that
 * names a page of its own is used as it is. An app that is only known by
 * where a click opens it is declared with that. Null when there is no
 * address to frame.
 */
export function regionAddress(app: HomeApp, pageHostname: string, secure: boolean, pageOrigin?: string): string | null {
  const own = (app.preview_url ?? '').trim()
  if (own !== '') return own
  const local = (app.local_url ?? '').trim()
  if (local === '' || !validLinkUrl(local)) return previewAddress(app, pageHostname, secure, pageOrigin)
  const base = new URL(local)
  if (base.pathname !== '/' || base.search !== '' || base.hash !== '') return local
  return withLinkPath(base, app.url) ?? local
}

/** The link's own address, with its origin taken off; null when it is no address or names the root. */
function withLinkPath(base: URL, link: string | undefined): string | null {
  const tail = urlTail(link)
  return tail === null || tail === '/' ? null : new URL(tail, base.origin).href
}

/** Path, query and fragment of an address; null when it is not an http(s) address. */
function urlTail(url: string | undefined): string | null {
  const t = (url ?? '').trim()
  if (t === '' || !validLinkUrl(t)) return null
  const u = new URL(t)
  return `${u.pathname}${u.search}${u.hash}`
}
