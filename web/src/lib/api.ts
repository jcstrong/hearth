import { getLocale, isLocaleInitialized, t } from '../i18n'
import type {
  AgentConnectInfo,
  AppContext,
  AppearancePatch,
  AppMetaPatch,
  BarkDevice,
  Candidate,
  Change,
  ChangeQuery,
  DeletedApp,
  DeliveryResult,
  Diagnostics,
  DndState,
  EmbedCheck,
  HerrError,
  HealthProbeReport,
  HomeApp,
  IconLibEntry,
  Layout,
  LayoutId,
  LayoutOp,
  NewBarkDevice,
  NewLinkApp,
  NetworkState,
  NotifyResult,
  Palette,
  PushInfo,
  PushProbeReport,
  PushSave,
  RecentNotifications,
  SaveLayoutReq,
  ScanResult,
  SeenResult,
  Settings,
  SettingsPatch,
  Snapshot,
  SnapshotDetail,
  SnapshotRestore,
  SystemInfo,
  Theme,
  ThemePatch,
  UISpec,
  WidgetCheckResponse,
  WidgetCropRequest,
  WidgetReportInput,
  WidgetUpsertRequest,
  WriteResult,
} from './types'
import { normalizeHomeApp } from './decl'

/** An error response from Hearth: {code, message, fix_hint} plus the HTTP status. */
export class ApiError extends Error implements HerrError {
  readonly code: string
  readonly fix_hint?: string
  readonly status: number
  constructor(status: number, e: HerrError) {
    super(e.message)
    this.name = 'ApiError'
    this.code = e.code
    this.fix_hint = e.fix_hint
    this.status = status
  }
}

function isHerr(v: unknown): v is HerrError {
  if (typeof v !== 'object' || v === null) return false
  const o = v as Record<string, unknown>
  return typeof o.code === 'string' && typeof o.message === 'string'
}

/**
 * Turns a failed response body into a HerrError. The M3 routes answer with a
 * flat {code, message, fix_hint}; the older M1/M2 routes wrap it as
 * {error: {...}}. Anything else (a proxy's HTML page, an empty body) becomes a
 * generic error that still carries the status.
 */
export function parseErrorBody(status: number, text: string): HerrError {
  let body: unknown
  try {
    body = JSON.parse(text)
  } catch {
    body = undefined
  }
  if (isHerr(body)) return body
  if (typeof body === 'object' && body !== null && isHerr((body as { error?: unknown }).error)) {
    return (body as { error: HerrError }).error
  }
  return {
    code: status === 0 ? 'network_error' : `http_${status}`,
    message: text.trim().slice(0, 200) || t('api.err.requestFailed', { status }),
    fix_hint: status >= 500 ? t('api.err.checkLogs') : undefined,
  }
}

function requestHeaders(hasBody: boolean): Record<string, string> | undefined {
  const headers: Record<string, string> = {}
  if (hasBody) headers['Content-Type'] = 'application/json'
  if (isLocaleInitialized()) headers['X-Hearth-Locale'] = getLocale()
  return Object.keys(headers).length > 0 ? headers : undefined
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers: requestHeaders(body !== undefined),
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch (e) {
    throw new ApiError(0, {
      code: 'network_error',
      message: e instanceof Error ? e.message : t('api.err.network'),
      fix_hint: t('api.err.checkServe'),
    })
  }
  const text = await res.text()
  if (!res.ok) throw new ApiError(res.status, parseErrorBody(res.status, text))
  return (text ? JSON.parse(text) : undefined) as T
}

/** Like request, for the routes that answer plain text. */
async function requestText(method: string, path: string): Promise<string> {
  let res: Response
  try {
    res = await fetch(path, { method, headers: requestHeaders(false) })
  } catch (e) {
    throw new ApiError(0, {
      code: 'network_error',
      message: e instanceof Error ? e.message : t('api.err.network'),
      fix_hint: t('api.err.checkServe'),
    })
  }
  const text = await res.text()
  if (!res.ok) throw new ApiError(res.status, parseErrorBody(res.status, text))
  return text
}

function query(params: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams()
  for (const [k, v] of Object.entries(params)) if (v !== undefined && v !== '') q.set(k, String(v))
  const s = q.toString()
  return s ? `?${s}` : ''
}

const enc = encodeURIComponent

// The app as the page keeps it comes from lib/decl.ts: whatever the wire brings ends the same way there.
export { normalizeHomeApp } from './decl'

/** A write's answer, with the app in it as the page keeps it (normalizeHomeApp). */
const appWrite = (call: Promise<WriteResult<HomeApp>>): Promise<WriteResult<HomeApp>> =>
  call.then((res) => ({ ...res, result: normalizeHomeApp(res.result) }))
/** An app a write answers with, as the page keeps it. */
const appOf = (call: Promise<HomeApp>): Promise<HomeApp> => call.then(normalizeHomeApp)

/** Every call is a thin wrapper over one route in batch plan §3.4. */
export const api = {
  systemInfo: () => request<SystemInfo>('GET', '/api/system/info'),
  agentConnect: () => request<AgentConnectInfo>('GET', '/api/agent/connect'),
  uiSpec: () => request<UISpec>('GET', '/api/ui/spec'),
  homeApps: async (): Promise<HomeApp[]> => (await request<HomeApp[]>('GET', '/api/ui/apps')).map(normalizeHomeApp),
  appContext: async (id: string): Promise<AppContext> => {
    const ctx = await request<AppContext>('GET', `/api/apps/${enc(id)}/context`)
    return { ...ctx, app: normalizeHomeApp(ctx.app) }
  },
  /** The prompt text for "copy for agent": the same template as AppContext.prompt. */
  appPrompt: async (id: string): Promise<string> => (await api.appContext(id)).prompt,
  /**
   * The text one entry point copies for an agent, the server's template
   * verbatim. task picks widget, preview or adapt; size only matters to
   * widget and defaults to m.
   */
  agentPrompt: (id: string, task: 'widget' | 'preview' | 'adapt' | 'icon', size?: string): Promise<string> =>
    requestText('GET', `/api/apps/${enc(id)}/agent-prompt${query({ task, size })}`),
  setAppearance: (id: string, patch: AppearancePatch & { dry_run?: boolean }) =>
    appWrite(request<WriteResult<HomeApp>>('PUT', `/api/apps/${enc(id)}/appearance`, patch)),

  layout: (id: LayoutId) => request<Layout>('GET', `/api/layouts/${id}`),
  saveLayout: (id: LayoutId, req: SaveLayoutReq) =>
    request<WriteResult<Layout>>('PUT', `/api/layouts/${id}`, req),
  layoutOp: (id: LayoutId, op: LayoutOp, dryRun = false) =>
    request<WriteResult<Layout>>('POST', `/api/layouts/${id}/ops`, dryRun ? { ...op, dry_run: true } : op),

  theme: () => request<Theme>('GET', '/api/theme'),
  setTheme: (patch: ThemePatch, dryRun = false) =>
    request<WriteResult<Theme>>('PUT', '/api/theme', dryRun ? { ...patch, dry_run: true } : patch),
  putPalette: (p: Palette, dryRun = false) =>
    request<WriteResult<Palette>>('PUT', `/api/palettes/${enc(p.id)}`, dryRun ? { ...p, dry_run: true } : p),
  deletePalette: (id: string) => request<WriteResult<Record<string, never>>>('DELETE', `/api/palettes/${enc(id)}`),

  changes: (q: ChangeQuery = {}) =>
    request<Change[]>('GET', `/api/changes${query({ limit: q.limit, target: q.target })}`),
  revertChange: (id: string, cascade = false) =>
    request<WriteResult<Change>>('POST', `/api/changes/${enc(id)}/revert`, { cascade }),

  // ---- snapshots ----
  /** Newest first: the snapshot that was current last comes first. */
  snapshots: () => request<Snapshot[]>('GET', '/api/snapshots'),
  snapshot: (id: string) => request<SnapshotDetail>('GET', `/api/snapshots/${enc(id)}`),
  /** No body: the preview the user saw is what confirmed it. */
  restoreSnapshot: (id: string) => request<WriteResult<SnapshotRestore>>('POST', `/api/snapshots/${enc(id)}/restore`),

  // ---- V1 routes ----
  appMeta: (id: string, patch: AppMetaPatch, dryRun = false) =>
    appWrite(request<WriteResult<HomeApp>>('PUT', `/api/apps/${enc(id)}/meta`, dryRun ? { ...patch, dry_run: true } : patch)),
  addLink: (req: NewLinkApp) => appOf(request<HomeApp>('POST', '/api/apps/link', req)),
  quickAddLink: (url: string) => appOf(request<HomeApp>('POST', '/api/apps/quick-link', { url })),
  /** Puts the app on the tailnet; an entry that was removed by hand is put back, on the port it had. */
  exposeApp: (id: string) => appOf(request<HomeApp>('POST', `/api/apps/${enc(id)}/expose`)),
  /** Takes the app off the tailnet: Hearth 写的 serve 条目拿掉，应用忘掉远程地址；已发布的应用从此不再自动暴露（同 `app expose` 可以再暴露）。 */
  unexposeApp: (id: string) => appOf(request<HomeApp>('DELETE', `/api/apps/${enc(id)}/expose`)),
  /** until: milliseconds; null unmutes. */
  muteApp: (id: string, until: number | null) => appOf(request<HomeApp>('POST', `/api/apps/${enc(id)}/mute`, { until })),
  rotateNotifyKey: (id: string) => request<{ notify_key: string }>('POST', `/api/apps/${enc(id)}/notify-key`),
  notifyTest: (id: string) => request<NotifyResult>('POST', `/api/apps/${enc(id)}/notify-test`),
  deleteApp: (id: string) => request<unknown>('DELETE', `/api/apps/${enc(id)}`),

  // ---- 组件与预览 ----
  /** 登记或更新一个组件；同名声明被替换，已有的裁剪保留。 */
  putWidget: (id: string, name: string, req: WidgetUpsertRequest, dryRun = false) =>
    appWrite(request<WriteResult<HomeApp>>('PUT', `/api/apps/${enc(id)}/widgets/${enc(name)}`, dryRun ? { ...req, dry_run: true } : req)),
  removeWidget: (id: string, name: string) =>
    appWrite(request<WriteResult<HomeApp>>('DELETE', `/api/apps/${enc(id)}/widgets/${enc(name)}`)),
  /** 写入一个尺寸的裁剪；crop 为 null 清除它。 */
  putCrop: (id: string, name: string, req: WidgetCropRequest, dryRun = false) =>
    appWrite(
      request<WriteResult<HomeApp>>('PUT', `/api/apps/${enc(id)}/widgets/${enc(name)}/crop`, { ...req, ...(dryRun ? { dry_run: true } : null) }),
    ),
  /** 服务端去看目标页面让不让被嵌入。 */
  embedCheck: (id: string, name: string) => request<EmbedCheck>('GET', `/api/apps/${enc(id)}/widgets/${enc(name)}/embed-check`),
  /** 组件的 lint 结果、最近实测报告与各尺寸结论。 */
  getWidgetCheck: (id: string, name: string) => request<WidgetCheckResponse>('GET', `/api/apps/${enc(id)}/widgets/${enc(name)}/check`),
  /** 上报浏览器量出来的组件实测结果。 */
  postWidgetReports: (id: string, name: string, reports: WidgetReportInput[]) =>
    request<{ saved: number }>('POST', `/api/apps/${enc(id)}/widgets/${enc(name)}/reports`, reports),

  candidates: () => request<Candidate[]>('GET', '/api/candidates'),
  adoptCandidate: (id: string) => request<HomeApp>('POST', `/api/candidates/${enc(id)}/adopt`),
  restoreCandidate: (id: string) => request<Candidate>('POST', `/api/candidates/${enc(id)}/restore`),
  scan: () => request<ScanResult>('POST', '/api/discovery/scan'),
  /** 把一个发现的候选移到「发现 · 未采纳」；应答是它在那里的那一条。 */
  deleteCandidate: (id: string) =>
    request<DeletedApp>('DELETE', `/api/candidates/${enc(id)}`).then((d) => ({ ...normalizeHomeApp(d), deleted_at: d.deleted_at })),
  // ---- 发现 · 未采纳（已删除应用） ----
  /** 「添加应用 › 发现 · 未采纳」里的已删除应用，最近删除的在前。 */
  deletedApps: () =>
    request<DeletedApp[]>('GET', '/api/deleted-apps').then((ds) => ds.map((d) => ({ ...normalizeHomeApp(d), deleted_at: d.deleted_at }))),
  /** 把已删除应用从「发现 · 未采纳」采纳回来；应答是它在家屏上的样子。 */
  restoreApp: (id: string) => appOf(request<HomeApp>('POST', `/api/apps/${enc(id)}/restore`)),

  recentNotifications: (limit = 20) =>
    request<RecentNotifications>('GET', `/api/notifications/recent${query({ limit })}`),
  markSeen: (upTo: number) => request<SeenResult>('POST', '/api/notifications/seen', { up_to_id: upTo }),

  barkDevices: () => request<BarkDevice[]>('GET', '/api/notify/devices'),
  addBarkDevice: (d: NewBarkDevice) => request<BarkDevice>('POST', '/api/notify/devices', d),
  removeBarkDevice: (name: string) => request<unknown>('DELETE', `/api/notify/devices/${enc(name)}`),
  testBarkDevices: () => request<DeliveryResult[]>('POST', '/api/notify/devices/test'),
  /** 只向这一台 Bark 设备发测试推送；应答的形状与全部设备的那条相同，只有一项。 */
  testBarkDevice: (name: string) => request<DeliveryResult[]>('POST', `/api/notify/devices/${enc(name)}/test`),
  dnd: () => request<DndState>('GET', '/api/notify/dnd'),
  setDnd: (d: DndState) => request<DndState>('PUT', '/api/notify/dnd', d),

  // ---- Web Push ----
  /** The key to subscribe with, the subscriptions (never their endpoints) and the push-only proxy, masked. */
  pushInfo: () => request<PushInfo>('GET', '/api/notify/push'),
  /** Adds or refreshes a subscription, renames one (id, name), or sets the proxy (proxy, "" clears it). Answers with the same state as pushInfo. */
  savePush: (req: PushSave) => request<PushInfo>('POST', '/api/notify/push', req),
  removePush: (id: string) => request<unknown>('DELETE', `/api/notify/push/${enc(id)}`),
  /** A test push to every subscription, or to one by id. Not recorded in the history. */
  testPush: (id?: string) => request<DeliveryResult[]>('POST', '/api/notify/push/test', id ? { id } : undefined),

  settings: () => request<Settings>('GET', '/api/settings'),
  setSettings: (p: SettingsPatch, dryRun = false) =>
    request<WriteResult<Settings>>('PUT', '/api/settings', dryRun ? { ...p, dry_run: true } : p),
  diagnostics: () => request<Diagnostics>('GET', '/api/diagnostics'),
  probePush: () => request<PushProbeReport>('POST', '/api/diagnostics/push-probe'),
  probeHealth: () => request<HealthProbeReport>('POST', '/api/diagnostics/health-probe'),
  // ---- 网络与远程访问 ----
  network: () => request<NetworkState>('GET', '/api/network'),
  /** Writes Hearth's own serve entry again (after it was removed by hand); answers with the state as it is afterwards. */
  exposeSelf: () => request<NetworkState>('POST', '/api/network/expose-self'),
  iconLib: (q: string, limit = 24) => request<IconLibEntry[]>('GET', `/api/iconlib${query({ q, limit })}`),
}

/** URL of an app's icon image (variant: "", "dark" or "mono"). */
export function iconUrl(appId: string, variant = ''): string {
  return `/api/apps/${enc(appId)}/icon${query({ variant })}`
}
