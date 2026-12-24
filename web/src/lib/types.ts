// Wire types. They mirror the Go structs (internal/service/ui*.go,
// internal/uikit) field for field.

export type Size = 'icon' | 's' | 'm' | 'l' | 'xl'
export type LayoutId = 'desktop-horizontal' | 'desktop-vertical' | 'phone-vertical' | 'phone-horizontal'
export type Flow = 'horizontal' | 'vertical'
/** Which of the two size tiers a layout is drawn at: blocks and kit pages come in a phone and a desktop size. */
export type Device = 'desktop' | 'phone'
/** What kind of screen the page is on; a tablet is drawn like a desktop. */
export type DeviceClass = 'desktop' | 'tablet' | 'phone'
/** How a screen is held: wider than tall, or not. */
export type Orientation = 'portrait' | 'landscape'
/** Which of the three concrete looks is on screen. "system" is a theme setting, never a resolved mode. */
export type Mode = 'light' | 'dark' | 'night'

export interface LayoutItem {
  key: string
  kind: 'app' | 'spacer'
  app_id?: string
  size: Size
  x?: number
  y?: number
}
export interface Placement {
  key: string
  x: number
  y: number
  w: number
  h: number
}
/** band_rows is 0 for a vertical flow (no bands). */
export interface Grid {
  cols: number
  band_rows: number
}
export interface Layout {
  id: LayoutId
  device: Device
  flow: Flow
  version: number
  grid: Grid
  items: LayoutItem[]
  hidden: string[]
  placements: Placement[]
}
/** The editable part of a layout. */
export interface LayoutDraft {
  items: LayoutItem[]
  hidden: string[]
}
export interface SaveLayoutReq extends LayoutDraft {
  base_version: number
}
export type LayoutOp =
  | { op: 'place'; app_id: string; size?: Size; index?: number; before?: string; after?: string; at?: [number, number]; band_rows?: number; new_instance?: boolean }
  | { op: 'resize'; key?: string; app_id?: string; size: Size; band_rows?: number }
  | { op: 'remove'; key?: string; app_id?: string; band_rows?: number }
  | { op: 'restore'; app_id: string; index?: number }
  | { op: 'add_spacer'; size: 'icon' | 's'; index?: number }
  | { op: 'arrange'; mode: 'widgets_first' | 'by_name' }
  | { op: 'copy_from'; from: LayoutId }

export interface ThemeParams {
  scheme: string
  neutral: string
  card: 'raised' | 'outline' | 'tonal'
  radius: number
  gap: number
  icons: 'color' | 'mono'
  mode: Mode | 'system'
  flow: Flow
  band_rows?: number
}
/** Every field optional; absent means unchanged. */
export type ThemePatch = Partial<ThemeParams>
/** CSS variable name without the leading `--` -> value (hex / rgba / shadow). */
export type TokenSet = Record<string, string>
export interface PaletteInfo {
  id: string
  name: string
  kind: 'scheme' | 'neutral'
  builtin: boolean
  swatch: { light: string; dark: string }
}
export interface Theme {
  version: number
  params: ThemeParams
  /** All three sets on a current server; night is absent on an M3 backend, which is then drawn with the dark set. */
  tokens: { light: TokenSet; dark: TokenSet; night?: TokenSet }
  palettes: PaletteInfo[]
}
/** A custom palette as sent to PUT /api/palettes/{id}. */
export interface Palette {
  id: string
  name: string
  kind: 'scheme' | 'neutral'
  builtin?: boolean
  neutral: { hue: number; chroma: number }
  accent?: { hue: number; chroma: number; chroma_dark?: number; light_l: number; dark_l: number }
}

export interface IconMeta {
  /** builtin：官方 App 自带的图标，前端按主题的 token 自己画（builtin 是它的 app id）。 */
  type: 'image' | 'emoji' | 'glyph' | 'builtin'
  builtin?: string
  src?: string
  dark?: string
  mono?: string
  emoji?: string
  glyph: { char: string; light: { bg: string; fg: string }; dark: { bg: string; fg: string } }
}
// ---- App & V1 wire types ----
export type AppKind = 'service' | 'link' | 'static' | 'builtin'
export type AppSource = 'cli' | 'api' | 'mcp' | 'discovered' | 'manual' | 'builtin'
export type WidgetSize = Exclude<Size, 'icon'>
export type WidgetSource = 'embed' | 'template' | 'page'
export type WidgetTemplateKind = 'metric' | 'list' | 'status'
export type CropFillMode = 'edge' | 'card'
export interface CropColorStop {
  p: number
  c: string
}
export type CropEdge =
  | { kind: 'flat'; c: string }
  | { kind: 'grad'; stops: CropColorStop[] }
export type CropEdges = Partial<Record<'n' | 's' | 'w' | 'e', CropEdge>>
export type CropCorners = Partial<Record<'nw' | 'ne' | 'sw' | 'se', string>>
export type CropColorMode = 'light' | 'dark'
export type CropColorSource = 'auto' | 'manual'
export interface CropEdgeScheme {
  edges?: CropEdges
  corners?: CropCorners
  source?: CropColorSource
}
export interface CropSchemes {
  light?: CropEdgeScheme
  dark?: CropEdgeScheme
}
export type CropEngine = 'chromium' | 'webkit' | 'gecko'
export interface CropEngineRect {
  ref_width: number
  ref_height: number
  x: number
  y: number
  w: number
  h: number
}
export type CropEngineOverrides = Partial<Record<CropEngine, CropEngineRect>>

export interface WidgetCrop {
  ref_width: number
  ref_height: number
  x: number
  y: number
  w: number
  h: number
  fit?: 'cover' | 'contain'
  fill?: CropFillMode
  edges?: CropEdges
  corners?: CropCorners
  schemes?: CropSchemes
  engine?: CropEngine
  engines?: CropEngineOverrides
}
export interface WidgetEmbed {
  url: string
  remote_url?: string
  crop?: WidgetCrop
  /** 按尺寸的裁剪；某个尺寸在这里没有条目时用 crop。 */
  crops?: Partial<Record<WidgetSize, WidgetCrop>>
  preview_only?: boolean
}
export interface WidgetTemplate {
  kind: WidgetTemplateKind
  data_url?: string
}
export interface WidgetPage {
  /** builtin：页面随 Hearth 二进制提供，只有官方 App 能声明。 */
  hosting?: 'hearth' | 'app' | 'builtin'
  version?: number
  entry?: string
}
/** App 声明的一个组件。refresh 为 0 表示不自动刷新，否则 60–86400 秒。 */
export interface WidgetDecl {
  name: string
  source?: WidgetSource
  sizes: WidgetSize[]
  refresh: number
  embed?: WidgetEmbed
  template?: WidgetTemplate
  page?: WidgetPage
}
export type IntegrationKind = 'api' | 'cli' | 'local'
export type IntegrationAuthKind = 'none' | 'bearer' | 'header' | 'query'
/** agent 声明与 Hearth 代持的数据来源与集成。api 密钥只在后端保管，只返回 key_hint；cli/local 仅作元信息登记。 */
export interface Integration {
  kind?: IntegrationKind | ''
  name: string
  url?: string
  target?: string
  note?: string
  auth_kind?: IntegrationAuthKind | ''
  auth_name?: string
  key_hint?: string
  /** 仅写入时传给 PUT /api/apps/{id}/meta */
  key?: string
  clear_key?: boolean
}

export interface HomeApp {
  id: string
  name: string
  description?: string
  local_url?: string
  remote_url?: string
  alt_urls?: string[]
  /** 局域网访问端口：Hearth 在这个端口上监听并转发到应用，同一网络里的设备打开 http://<本机>:<lan_port>/。官方应用与外部链接没有。 */
  lan_port?: number
  icon: IconMeta
  health?: 'up' | 'down' | 'unknown'
  unread?: number
  /** 近 7 天留在通知中心的通知条数；早于这个字段的服务端不发 */
  notify_7d?: number
  /** 毫秒；这个应用最新一条通知的时间，一条也没有时缺省 */
  notify_last_at?: number
  kind: AppKind
  source: AppSource
  /** 只有 link 有：打开时优先使用 */
  url?: string
  widgets: WidgetDecl[]
  /** 交互预览与区域框选用的地址；空值不出键，缺省表示与打开应用的地址相同 */
  preview_url?: string
  /** 交互预览的画幅；存的是空时服务端输出 auto。早于这两个字段的服务端都不发。 */
  preview_orientation?: PreviewOrientation
  /** 毫秒；缺省表示未静音 */
  muted_until?: number
  /** 发现采纳的应用来自哪个容器、镜像、进程；其余应用没有这些字段 */
  container?: string
  image?: string
  process?: string
  /** 指纹识别出的服务在图标库里的 slug */
  icon_slug?: string
  /** 通知触发说明（纯展示文本） */
  notify_note?: string
  /** 宿主机 systemd 服务单元名（如 video-dl.service） */
  service_unit?: string
}
/** 「添加应用 › 发现 · 未采纳」里的一条已删除应用：应用在家屏上的样子（没有访问端口），加上删除的时间。 */
export interface DeletedApp extends HomeApp {
  /** 毫秒 */
  deleted_at: number
}
export interface AppearancePatch {
  name?: string
  /** A field set to "" clears it. */
  icon?: { src?: string; dark?: string; mono?: string; glyph?: string }
}
// AppPosition represents one placed block of an app; one layout may contain several.
export interface AppPosition {
  layout_id: LayoutId
  key?: string
  hidden: boolean
  index: number
  size?: Size
}
// AppContext carries the fields shared by the app settings page and the agent prompt.
export interface AppContext {
  app: HomeApp
  workdir?: string
  owner: string
  layouts: AppPosition[]
  /** WidgetDecl 的 name 列表，与 app.widgets 同序 */
  widgets: string[]
  prompt: string
  created_at: number
  integrations: Integration[]
  notify: {
    key_hint?: string
    muted_until?: number
    /** 运行中的 hearth serve 接收通知的地址；应用没有 notify key 时缺省 */
    endpoint?: string
    /** 可直接粘贴的 curl */
    example?: string
    /** 通知触发说明 */
    note?: string
  }
  exposure: { remote_url: string; remote_port: number; managed: boolean } | null
  static_version?: number
  health_checked_at?: number
  /** 「暴露到 tailnet」按钮是否可用 */
  can_expose: boolean
  widget_reports?: WidgetReport[]
  /** 交互预览的状态：加载哪一页、空格显示什么、画幅如何（服务端 preview.go 的 previewStateOf） */
  preview: PreviewState
}

/**
 * What an agent needs to know about an app's interactive preview, read off
 * what is stored (app_context.preview): where its page is loaded from, what
 * the space bar shows, how it is framed, and the pages hosted for the preview
 * alone. Whether the page can be embedded is not here: that is a look at the
 * page (hearth app preview-check / MCP app_preview_check).
 */
export interface PreviewState {
  /** default: no page is framed, the space bar shows the card or a widget page; external: an address outside Hearth; hosted: a page Hearth hosts for the app (/w/<app_id>/<widget>) */
  source: 'default' | 'external' | 'hosted'
  /** The stored address; absent on default. */
  url?: string
  orientation: PreviewOrientation
  /** hosted: the page widget the address names. */
  widget?: string
  /** hosted: that page is no longer declared. */
  missing?: boolean
  /** card | widget | page: what the space bar shows. */
  shows: 'card' | 'widget' | 'page'
  /** shows=widget: the widget whose page it magnifies. */
  shown_widget?: string
  /** Pages hosted for the preview alone (no size), by name; never null. */
  hosted_pages: string[]
}

/** 交互预览的画幅：跟随设备，或固定竖屏、横屏。 */
export type PreviewOrientation = 'auto' | 'portrait' | 'landscape'

export interface AppMetaPatch {
  name?: string
  description?: string
  /** 只对 link 有效 */
  url?: string
  /** 局域网地址（link / discovered） */
  local_url?: string
  /** 远程地址（link / discovered） */
  remote_url?: string
  icon?: { src?: string; dark?: string; mono?: string; glyph?: string }
  /** 整体替换（单个组件增删改用 putWidget / removeWidget）；各类型应用均可配置组件 */
  widgets?: WidgetDecl[]
  /** 整体替换 */
  integrations?: Integration[]
  /** 设为 "" 清除，回到与打开应用的地址相同 */
  preview_url?: string
  preview_orientation?: PreviewOrientation
  /** 通知触发说明（≤120 字；"" 清除） */
  notify_note?: string
  /** 宿主机 systemd 服务单元名（"" 清除） */
  service_unit?: string
}
/** PUT /api/apps/{id}/widgets/{name} 的请求体；名字取自路径。 */
export interface WidgetUpsertRequest {
  source: WidgetSource
  sizes: WidgetSize[]
  /** 0 或缺省表示不自动刷新 */
  refresh?: number
  embed?: WidgetEmbed
  template?: WidgetTemplate
  /** 只对 page 来源：页面由 Hearth 托管还是由应用自己提供；缺省沿用这个组件原来的。builtin 只出现在官方 App 自带的组件上，由服务端校验 */
  hosting?: 'hearth' | 'app' | 'builtin'
  entry?: string
  html?: string
  static_path?: string
  /** 为 true 且 source=page, hosting=hearth 时，自动将 app.preview_url 设为 /w/<app_id>/<name> */
  as_preview?: boolean
}
/** PUT /api/apps/{id}/widgets/{name}/crop 的请求体；crop 为 null 或缺省表示清除这个尺寸的裁剪。 */
export interface WidgetCropRequest {
  size: WidgetSize
  crop?: WidgetCrop | null
}
/** GET /api/apps/{id}/widgets/{name}/embed-check：服务端去看目标页面让不让被嵌入。 */
export interface EmbedCheck {
  url: string
  reachable: boolean
  /** 连不上时为 null */
  status?: number | null
  /** 响应里没有这个头时为 null */
  x_frame_options?: string | null
  frame_ancestors?: string | null
  /** 连得上、并且响应头允许被别的源嵌入 */
  embeddable: boolean
  reason: 'ok' | 'x_frame_options' | 'frame_ancestors' | 'unreachable' | 'invalid_url'
  checked_at: number
}
export interface WidgetLintFinding {
  code: string
  file: string
  line: number
  message: string
  fix_hint: string
}
export interface WidgetLintRecord {
  app: string
  widget: string
  version: number
  sizes: WidgetSize[]
  checked_at: number
  findings: WidgetLintFinding[]
}
export interface WidgetReport {
  widget: string
  size: WidgetSize
  device: DeviceClass
  viewport: string
  overflow_x: number
  overflow_y: number
  empty: boolean
  reported_at: number
  stale: boolean
}
export interface WidgetReportInput {
  size: WidgetSize
  device: DeviceClass
  viewport?: string
  overflow_x: number
  overflow_y: number
  empty: boolean
}
export interface WidgetSizeCheck {
  size: WidgetSize
  lint: 'pass' | 'fail' | 'none'
  measured: 'pass' | 'fail' | 'stale' | 'none'
}
/** GET /api/apps/{id}/widgets/{name}/check 的返回。 */
export interface WidgetCheckResponse {
  widget: string
  lint: WidgetLintRecord | null
  reports: WidgetReport[]
  sizes: WidgetSizeCheck[]
}
export interface NewLinkApp {
  name: string
  url?: string
  local_url?: string
  remote_url?: string
  alt_urls?: string[]
  description?: string
  icon?: string
  preview_url?: string
  preview_orientation?: PreviewOrientation
  integrations?: Integration[]
  service_unit?: string
}

/** An app as the registry stores it: what GET /api/apps and the publish / unpublish outputs carry. */
export interface RegistryApp {
  id: string
  host_id: string
  name: string
  icon?: string
  description?: string
  kind: string
  local_url?: string
  remote_url?: string
  alt_urls?: string[]
  port?: number
  workdir?: string
  owner: string
  source: string
  status: string
  managed: boolean
  created_at: number
  updated_at: number
  url?: string
  static_version?: number
  muted_until?: number
  health?: 'up' | 'down' | 'unknown'
  health_checked_at?: number
  container?: string
  image?: string
  process?: string
  icon_slug?: string
  notify_note?: string
}
/** One remote entry point Hearth knows about. */
export interface Exposure {
  id: string
  app_id: string
  kind: string
  remote_port: number
  target: string
  url: string
  managed: boolean
  created_at: number
}
/**
 * What `hearth app unpublish --dry-run` and MCP app_unpublish with dry_run
 * answer instead of the app: what removing it would do, without changing anything.
 */
export interface UnpublishPlan {
  app: RegistryApp
  kind: AppKind
  /** Only Hearth's record goes; the tailscale serve entries stay. */
  keep_serve: boolean
  /** Hearth-created tailscale serve entries that would be removed. */
  serve_entries: Exposure[]
  releases_candidate: boolean
  deletes_widgets: boolean
  /** Why the real run may still stop before it is done. */
  warnings?: string[]
}

export type CandidateSource = 'port' | 'docker'
export interface Candidate {
  id: string
  source: CandidateSource
  port: number
  /** 并入这个候选的其余端口 */
  alt_ports?: number[]
  /** 并入这个候选的其余地址 */
  alt_urls?: string[]
  bind: 'loopback' | 'all' | 'ip'
  name: string
  title?: string
  process?: string
  container?: string
  image?: string
  url?: string
  local_url: string
  remote_url?: string
  icon: IconMeta
  app_id?: string
  /** 归入「发现 · 未采纳」：根路径非网页的活跃 HTTP 服务 */
  other?: boolean
  first_seen: number
  last_seen: number
}
export interface ScanResult {
  scanned_at: number
  candidates: Candidate[]
}

export interface NotificationItem {
  id: number
  app_id?: string
  app_name?: string
  title: string
  body: string
  url?: string
  level: string
  requested_level: string
  dnd_applied: boolean
  muted: boolean
  /** pending：一条 Web Push 还在等下一次重试 */
  delivery: 'delivered' | 'failed' | 'pending' | 'muted' | 'none'
  created_at: number
}
export interface RecentNotifications {
  items: NotificationItem[]
  unread: number
  seen_id: number
  outlet: {
    configured: boolean
    /** 最近一次失败的投递；outlet 是 bark 或 webpush，device 是列表里的名字（两项早于它们的服务端不发） */
    last_failure?: { at: number; error: string; outlet?: string; device?: string }
  }
}
export interface SeenResult {
  seen_id: number
  unread: number
}
export interface BarkDevice {
  name: string
  server: string
  key_hint: string
  /** 近 7 天发到这台设备的条数（测试推送不算） */
  sent_7d?: number
  /** 毫秒；最近一次送达的时间，一次也没有时缺省 */
  last_at?: number
}
export interface NewBarkDevice {
  name: string
  key: string
  server?: string
}
/** 免打扰的单时段形状：只保存一个时段的服务端这样应答，本页按原样回传。 */
export interface DND {
  enabled: boolean
  start: string
  end: string
}
/** One quiet hours window. It may run past midnight (start later than end). */
export interface DndWindow {
  start: string
  end: string
}
/** 保存多个时段的服务端应答的形状。 */
export interface DndMulti {
  enabled: boolean
  windows: DndWindow[]
  /** 已被免打扰降级、还没汇总推送的条数 */
  silenced_count?: number
}
/** What GET /api/notify/dnd answers: the single window of today's server, or several windows. */
export type DndState = DND | DndMulti
export interface DeliveryResult {
  device: string
  /** pending：Web Push 这次没送到，已排进重试队列 */
  status: 'ok' | 'failed' | 'pending'
  attempts: number
  error?: string
}
export interface NotifyResult {
  id: number
  app_id?: string
  requested_level: string
  level: string
  dnd_applied: boolean
  url?: string
  deliveries: DeliveryResult[]
  muted?: boolean
  no_outlet?: boolean
  deduplicated?: boolean
  warning?: string
}

// ---- Web Push（GET /api/notify/push 及其写接口）----

/** 一台订阅了 Web Push 的设备（浏览器或添加到主屏幕的 PWA）。订阅地址只给出主机名和尾 4 位。 */
export interface PushSubscriptionInfo {
  id: string
  name: string
  /** 订阅时这台设备是怎么接入的，如 "iPad · 添加到主屏幕"；名称改了它也不变 */
  client?: string
  user_agent?: string
  endpoint_hint: string
  created_at: number // milliseconds
  /** 毫秒；第一次推送成功前没有 */
  last_ok_at?: number
  last_error?: string
}
/** 只用于推送的出站代理，界面上只显示掩码。 */
export interface PushProxyInfo {
  configured: boolean
  masked?: string
}
export interface PushInfo {
  /** 浏览器订阅时用的应用服务器公钥 */
  public_key: string
  subscriptions: PushSubscriptionInfo[]
  proxy: PushProxyInfo
}
/** POST /api/notify/push 的请求体，三选一：新增或刷新订阅（endpoint、keys）、改名（id、name）、设置代理（proxy）。 */
export interface PushSave {
  endpoint?: string
  keys?: { p256dh: string; auth: string }
  name?: string
  client?: string
  user_agent?: string
  /** 这个订阅顶替的那一个（pushsubscriptionchange 之后） */
  replace_endpoint?: string
  id?: string
  /** 传空字符串清除代理 */
  proxy?: string
}

export interface Settings {
  display_name: string
  favicon: string
  favicon_href: string
  locale?: string
  hostname: string
  version: number
}
export interface SettingsPatch {
  display_name?: string
  favicon?: string
  locale?: string
}

export type CheckStatus = 'ok' | 'warn' | 'bad' | 'off'
export interface DiagAction {
  kind: 'settings' | 'app' | 'command'
  page?: string
  app_id?: string
  command?: string
  label: string
}
export interface DiagRuntime {
  version: string
  os: string
  arch: string
  listen?: string
  db_bytes?: number
  app_count: number
  widget_count: number
  push_count: number
  bark_count: number
  push_proxy?: string
  healed_proxy?: string
}
export interface DiagnosticCheck {
  id: string
  title: string
  status: CheckStatus
  detail: string
  fix_hint?: string
  action?: DiagAction
}
export interface Diagnostics {
  checked_at: number
  summary: 'ok' | 'warn' | 'bad'
  checks: DiagnosticCheck[]
  runtime?: DiagRuntime
}
export interface PushProbeTarget {
  name: string
  endpoint: string
  ok: boolean
  status?: number
  latency_ms?: number
  error?: string
}
export interface PushProbeRoute {
  kind: 'direct' | 'env' | 'configured' | 'auto'
  proxy?: string
  label: string
  ok: boolean
  targets: PushProbeTarget[]
}
export interface PushProbeReport {
  checked_at: number
  configured_proxy?: string
  healed_proxy?: string
  recommended_proxy?: string
  discovered?: string[]
  routes: PushProbeRoute[]
}
export interface HealthProbeItem {
  app_id: string
  name: string
  health: 'up' | 'down' | 'unknown'
  probed: boolean
}
export interface HealthProbeReport {
  checked_at: number
  probed: number
  up: number
  down: number
  items: HealthProbeItem[]
}

// ---- 网络与远程访问（GET /api/network）----

/** Tailscale 的状态。前四种都写不了任何条目。 */
export type TailnetStateName = 'unconfigured' | 'denied' | 'not_running' | 'no_https' | 'connected'
export interface TailnetInfo {
  state: TailnetStateName
  dns_name?: string
  https: boolean
  /** 没连上时的一句话说明 */
  detail?: string
  /** 让 Tailscale 可用的命令 */
  fix?: string
}
/** Hearth 自己的条目：在 / 用户手动的 / 被手动移除 / 被手动改指向 / 条目在但打不开 / 没写（端口开着 Funnel）/ 还没有 */
export type HearthRemoteState = 'ok' | 'manual' | 'removed' | 'changed' | 'broken' | 'funnel' | 'none'
export interface HearthNetwork {
  /** serve 启动时的监听地址，可能是 0.0.0.0:7700 */
  listen: string
  lan_reachable: boolean
  /** 给局域网设备的地址，最好的在前 */
  lan_addresses: string[]
  remote_url?: string
  remote_port?: number
  remote_state: HearthRemoteState
  /** 这条条目是 Hearth 自己写的（在用，或被手动移除）；用户手动添加的为 false。 */
  managed: boolean
}
export interface ServeInfo {
  managed: number
  others: number
  broken: string[]
}
export type AppRemoteState =
  | 'exposed'
  | 'broken'
  | 'removed'
  | 'changed'
  | 'manual'
  | 'funnel'
  | 'no_expose'
  | 'self'
  | 'external'
  | 'auto_pending'
  | 'manual_pending'
export interface AppRemote {
  state: AppRemoteState
  /** 这条条目由 Hearth 创建并维护 */
  managed: boolean
  port?: number
  url?: string
}
export interface AppNetwork {
  id: string
  name: string
  kind: AppKind
  local_url?: string
  lan_port?: number
  remote: AppRemote
}
export interface NetworkState {
  checked_at: number
  tailscale: TailnetInfo
  hearth: HearthNetwork
  /** 读不到 serve 配置时为 null（Tailscale 未连接，或没有权限） */
  serve: ServeInfo | null
  apps: AppNetwork[]
  /** Hearth 没能做到、需要用户知道的事 */
  warnings?: string[]
}

export interface IconLibEntry {
  slug: string
  url: string
}

export interface Change {
  id: string
  actor: string
  kind: 'layout' | 'theme' | 'palette' | 'appearance' | 'app' | 'settings'
  target: string
  summary: string
  created_at: number // milliseconds
  revert_of?: string
  reverted_by?: string
}
export interface ChangeQuery {
  limit?: number
  target?: string
}
export interface WriteResult<T> {
  status: 'applied' | 'dry_run'
  change_id?: string
  preview_url?: string
  warnings?: string[]
  /** 只在 dry_run 时有：将记录的那条变更。 */
  plan?: WritePlan
  result: T
}
/**
 * dry-run 的回显：将会记录的变更——类别、目标、摘要，以及目标的前后快照。
 * after 是将写入的全部字段，正是回滚会恢复的那份（App 的话含 integrations 与
 * preview_url，密钥只有 key_hint）；result 是各个写入自己的答案，不一定是写入后的样子。
 * no_change 为 true 时这条写入什么也不会记录。
 */
export interface WritePlan {
  kind: Change['kind']
  target: string
  summary: string
  no_change: boolean
  /** 目标原先不存在时为 null */
  before: unknown
  after: unknown
}

// ---- snapshots (automatic snapshots of the home screen) ----

export type SnapshotOrigin = 'auto' | 'pre-restore'
/** One entry of GET /api/snapshots. */
export interface Snapshot {
  id: string
  /** sha256 of the state; two snapshots never share one. */
  hash: string
  summary: string
  /** auto: taken once the home screen stopped changing; pre-restore: the state a restore replaced. */
  origin: SnapshotOrigin
  created_at: number // milliseconds
  /** 毫秒；这份状态最近一次是主屏的时间。列表按它从新到旧。 */
  updated_at: number
  /** 主屏现在就是这份快照。 */
  current: boolean
}
/** IconDef as a snapshot keeps it: the fields that are set. */
export interface IconDef {
  src?: string
  dark?: string
  mono?: string
  glyph?: string
}
/** One layout as it was shown. `stored` is false for a layout that only followed its source. */
export interface SnapshotLayout {
  id: LayoutId
  stored: boolean
  items: LayoutItem[]
  hidden: string[]
}
/**
 * Everything a snapshot keeps and a restore writes back. Urls, widgets and
 * integrations are left out on purpose.
 */
export interface SnapshotState {
  layouts: SnapshotLayout[]
  theme: ThemeParams
  /** The custom palettes. */
  palettes: Palette[]
  settings: { display_name: string; favicon: string }
  apps: { id: string; name: string; icon: IconDef; description: string }[]
}
/** GET /api/snapshots/{id}: the entry plus its state and the tokens it is drawn with. */
export interface SnapshotDetail extends Snapshot {
  state: SnapshotState
  tokens: { light: TokenSet; dark: TokenSet; night?: TokenSet }
}
/** What POST /api/snapshots/{id}/restore did. */
export interface SnapshotRestore {
  /** The restored snapshot as the list shows it now. */
  snapshot: Snapshot
  /** The state the restore replaced, kept as a snapshot. */
  pre_restore: Snapshot
  /** One per target that differed, in the order they were written. */
  changes: Change[]
}

export interface SystemInfo {
  hostname: string
  version: string
  display_name: string
}
export interface AgentConnectInfo {
  hostname: string
  display_name: string
  exe: string
  lan_url?: string
  remote_url?: string
  mcp_command_local: string
  mcp_command_ssh: string
  skill_command: string
  connect_prompt: string
  publish_prompt: string
}
export interface UISpec {
  version: string
  sizes: Record<Size, [number, number]>
  phone_degrade: Record<string, string>
  grids: Record<LayoutId, Grid>
  layout_model: string
  theme: {
    card: string[]
    radius: [number, number]
    gap: [number, number]
    mode: string[]
    icons: string[]
    flow: string[]
  }
  agent_writable: string[]
  palettes: PaletteInfo[]
  limits: {
    neutral_chroma_max: number
    accent_chroma_max: number
    contrast_text_min: number
    contrast_ui_min: number
  }
  tools: Record<string, string[]>
  docs: string
}

export interface HerrError {
  code: string
  message: string
  fix_hint?: string
}

// ---- SSE (GET /api/events) ----

export type ServerEvent =
  | { type: 'layout.changed'; data: { layout_id: LayoutId; version: number; actor: string } }
  | { type: 'theme.changed'; data: { version: number; actor: string } }
  | { type: 'change.recorded'; data: Change }
  | { type: 'apps.changed'; data: Record<string, never> }
  | { type: 'notifications.changed'; data: { latest_id: number; unread: number } }
  | { type: 'candidates.changed'; data: { count: number } }
  | { type: 'snapshots.changed'; data: { count: number } }
  | { type: 'ping'; data: Record<string, never> }

export const SERVER_EVENT_TYPES: ServerEvent['type'][] = [
  'layout.changed',
  'theme.changed',
  'change.recorded',
  'apps.changed',
  'notifications.changed',
  'candidates.changed',
  'snapshots.changed',
  'ping',
]
