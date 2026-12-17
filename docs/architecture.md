# 架构与接口参考

本文档介绍 Hearth 的设计原则、模块分层、数据库结构、网络与通知管线，以及 HTTP REST / CLI 接口面。

---

## 1. 核心架构原则

1. **单二进制、零外部运行时依赖**：纯 Go 编译（无 CGO），内嵌 SQLite（`modernc.org/sqlite`）与 React SPA 构建产物（`embed.FS`）。安装到 Linux 主机后以非特权 `systemd --user` 服务常驻，无需安装数据库、Node.js 或 Nginx。
2. **确定性流程全部收口代码，不靠 Agent 猜**：端口存活校验、反向代理分配、Tailscale Serve 对账、OKLCH 对比度计算、网格装箱、组件静态 Lint、无头渲染测量与通知重试等全部由 Go 代码确定性执行；Agent 只需调用结构化接口。
3. **单核心业务层、多入口薄封装**：核心逻辑统一收口在 `internal/service`，HTTP REST（`internal/api`）、CLI（`internal/cli`）与 stdio MCP（`internal/mcpserver`）均为薄封装，共享同一套校验与错误码（`{code, message, fix_hint}`）。
4. **只读优先与托管隔离**：宿主机 `/proc`、`/sys` 与 Docker socket 仅做只读采集；`tailscale serve` 经 LocalAPI（unix socket）只管理 Hearth 自身创建的托管条目（`managed=1`），绝不覆盖或删除用户手写的存量规则。
5. **不内置大模型**：Hearth 核心路径不绑定任何 LLM 厂商或 API Key，由用户接入自己日常使用的 Coding Agent（BYOA）。

---

## 2. 目录与模块分层

```text
cmd/hearth/          程序入口
internal/
  service/           核心业务逻辑（应用生命周期、布局主题、组件校验、通知管线、网络对账、诊断）
  store/             SQLite 存储层、增量迁移（migrations/0001..0017）与事务封装
  api/               HTTP REST 路由、同源写防护、SSE 事件推送与前后端契约夹具（testdata/contract/）
  cli/               Cobra 命令行入口、内置文档指令（agent-docs）与技能输出（skill）
  mcpserver/         stdio MCP 服务端（39 个工具，传输层严格保序执行）
  uikit/             OKLCH 令牌生成、WCAG 对比度校验、五档尺寸与两阶段装箱算法
  widgetproxy/       沙箱组件代理（/w/）、主题样式套件（kit.css）与浏览器溢出自测脚本（kit.js）
  widgetlint/        托管组件页 HTML/CSS 静态检查器
  lanproxy/          本机应用局域网访问端口池（8500–8599 反向代理，支持 WebSocket / SSE）
  static/            静态网页与组件包多版本托管（17800–17899，保留最近 3 版）
  tailscale/         Tailscale LocalAPI unix socket 客户端
  discover/          本机监听端口、Docker 容器与 HTTP 指纹只读发现（内置 130+ 服务指纹）
  hoststat/          Linux /proc、/sys（cgroup v2）与 Docker 实时指标内存采集器
  builtin/           内置官方应用（「机器状态」「容器」）元数据与内嵌页面
  outlet/            通知投递出口（Web Push + Bark）与本地代理自动探测自愈
  icons/ iconlib/    图标解析缓存与 200+ 内置精选 SVG 图标库
  barkscan/          存量脚本 Bark 直连调用只读扫描器
  netprobe/          本机端口绑定范围探测
  config/ herr/      命令行/环境变量配置与结构化错误（code / message / fix_hint）
skills/              内嵌进二进制的标准 Agent Skill（skills/hearth/SKILL.md）
web/                 React + TypeScript + Vite 单页前端与 PWA Service Worker
site/                官网落地页（index.html、样式与图标）及其 Cloudflare Pages Functions（/releases/* 先给快照里的包，旧版本透传 GitHub）
scripts/             POSIX sh 安装/升级脚本（install.sh）、官网快照的生成与校验（site-snapshot.sh、site-check.sh）与图标库维护脚本
```

### 跨进程协同机制

- **共享 SQLite（WAL 模式）**：`hearth serve` 守护进程与一次性 CLI / `hearth mcp` 子进程直接读写同一数据库（`busy_timeout=5000`，迁移在 `BEGIN IMMEDIATE` 事务内幂等执行）。
- **实时状态推送（SSE）**：`hearth serve` 内的 `Watcher` 每秒检测版本与表状态变化，通过 `/api/events` 向所有打开的主屏广播增量事件（`layout.changed`、`theme.changed`、`apps.changed`、`notifications.changed`、`candidates.changed`、`snapshots.changed`、`change.recorded`），前端无需手动刷新。
- **静默自动快照**：`Snapshotter` 每 15 秒检查一次装修类变更，主屏停止变动满 10 分钟后自动按内容 SHA-256 去重保存快照（上限 10 份），还原前支持可视化预览并自动留存 `pre-restore` 保护快照。

---

## 3. 数据存储模型（SQLite 迁移 `0001`–`0017`）

数据目录默认为 `~/.local/share/hearth`（权限 `0700`，可通过 `--data-dir` 或 `HEARTH_DATA_DIR` 指定）：

| 表名 | 职责说明 |
|---|---|
| `apps` | 应用注册表（`service` / `static` / `link` / `builtin` 四类），记录名称、地址（`url` / `local_url` / `remote_url` / `alt_urls`）、工作目录 `workdir`、守护单元 `service_unit`、组件声明 `widgets`、数据来源 `integrations`（不含密钥）、预览配置（`preview_url` / `preview_orientation`）、通知密钥与 `notify_note`、软删时间戳 `deleted_at` 等 |
| `app_integration_secrets` | 外部 API 集成密钥物理隔离表（与 `apps`、`changes`、提示词彻底分离），仅服务端只读代理与 `app_api_get` 读取；全接口只写不读，对外仅暴露掩码 `key_hint` |
| `exposures` | 网络暴露记录：`lan-proxy`（局域网代理端口 `8500–8599`）与 `tailscale-serve`（tailnet HTTPS 端口 `8443–8499`），标记 `managed` 与遗留 `orphan` 状态 |
| `static_versions` | 静态应用（`kind=static`）多版本元数据，每个应用保留最近 3 个版本 |
| `widget_versions` | Hearth 托管自由组件页（`source=page, hosting=hearth`）多版本元数据，保留最近 3 个版本 |
| `widget_data` | 结构化模板组件（`source=template`）的服务端拉取 JSON 缓存（上限 256 KiB）与过期/错误状态 |
| `widget_reports` | 浏览器与 `widget shoot` 回写的组件尺寸 × 设备实测报告（`overflow_x`、`overflow_y`、`empty`） |
| `candidates` | 端口与 Docker 发现候选，支持多端口自动归并（`alt_ports` / `alt_urls`）、非网页标记 `non_html` 与可见性覆写 `visibility` |
| `notifications` / `deliveries` | 统一通知历史、幂等去重索引（`app_id + dedupe_key`）与各出口（`webpush` / `bark`）投递状态及指数退避重试队列 |
| `push_subscriptions` | Web Push 浏览器/PWA 订阅端点与加密公钥（接口仅返回脱敏 `endpoint_hint`） |
| `layouts` | 四套设备布局（`desktop-horizontal` / `desktop-vertical` / `phone-vertical` / `phone-horizontal`）的条目顺序、坐标与隐藏列表 |
| `theme` / `palettes` | 当前主题参数与用户/Agent 自定义的 OKLCH 配色方案 |
| `changes` / `snapshots` | 最近 500 条单步装修变更记录（含 `before` / `after` 快照）与最多 10 份全屏自动快照 |
| `settings` | 键值配置（主屏显示名、Favicon、免打扰多时段 `dnd.windows`、VAPID 密钥对、推送出站代理 `webpush.proxy`、监听地址、托管页 Lint 结果等） |

---

## 4. 网络分层、端口池与服务发现

### 4.1 互不重叠的三段端口池

| 端口池 | 范围 | 用途 |
|---|---|---|
| 静态页面内部托管池 | `17800–17899` | 仅绑定 `127.0.0.1`，在宿主机内部托管 `kind=static` 静态站点 |
| 局域网访问反向代理池 | `8500–8599` | 跟随 Hearth `--listen` 的绑定范围（如 `0.0.0.0`），为绑定在 `127.0.0.1` 的本机服务、静态站点及本机链接分配局域网可访问端口，完整透传 WebSocket 与 SSE 流式响应 |
| Tailscale Serve HTTPS 池 | `8443–8499` | 优先复用应用本机端口号，冲突时从该池分配空闲端口，经 Tailscale LocalAPI 自动映射为 `https://<machine>.<tailnet>.ts.net:<port>/` |

- **打开地址智能路由（`resolveOpenTarget`）**：
  - 官方内置应用：始终在当前源下打开同源全页 `/apps/<id>/`；
  - 当通过 HTTPS（如 Tailscale）访问主屏时：优先打开应用的 `remote_url`（HTTPS），避免混合内容或跨网不可达；
  - 当通过局域网 HTTP 访问主屏时：本机应用自动跳转到 `http://<当前主机>:<lan_port>/`（并保留子路径与查询参数）。
- **Tailscale 对账与安全保护（`Reconciler`）**：
  - 未安装或未授权 Tailscale（`sudo tailscale set --operator=$USER`）时静默降级为纯局域网模式，`hearth doctor` 中记为 `off` 提示而非故障；
  - 仅管理 Hearth 自己写入的条目，用户手动修改或移除的条目只读不覆盖；
  - 若检测到目标 tailnet 端口开启了公网 **Tailscale Funnel**，主动拒绝写入（`funnel_port`），防止无鉴权应用意外暴露公网。

### 4.2 只读端口与 Docker 服务发现

- **采集范围**：启动 10 秒后首扫，之后每 6 小时例行扫描，并每 60 秒比对本机监听端口集合，发生变动自动补扫（自动排除 Hearth 自身端口、三段托管端口池及 22/53/3306/5432/6379 等 13 个常见非 Web 基础设施端口）。
- **HTTP 根路径探测**：并发 8 路对候选端口发起 2 秒超时的只读 `http://` 根路径请求（直连绕过 `HTTP_PROXY`，最多读取 64 KiB，仅跟随同主机最多 2 次跳转）。返回 HTML 页面的归入「发现 · 端口 / Docker」，返回非 HTML HTTP 响应（如部分 API 控制器根路径返回 401 JSON）的归入折叠的「发现 · 未采纳」。
- **指纹识别与多端口归并**：内置 130+ 常见自托管服务指纹（镜像名、容器名、精确标题前缀与特定响应头如 Plex / Cockpit），同一容器或同一进程下的多端口自动归并为单条候选并记录 `alt_ports` 与 `alt_urls`。发现结果**绝不自动上主屏**，交由用户采纳决定。

---

## 5. 统一通知管线与国内网络自愈

- **统一入口**：支持 `POST /api/notify`（Bearer `notify_key`）、宿主机免密钥 `hearth notify send --app <id>`、MCP `notify` 工具，以及存量脚本零代码迁移的 `/bark/<notify_key>/...` 兼容路由。
- **幂等去重（`dedupe_key`）**：在 `dedupe_window`（默认 86400 秒，范围 60 秒–7 天）内，同一应用相同 `dedupe_key` 若已有成功送达或排队重试的记录，自动幂等跳过（`deduplicated: true`）；若前次因断网投递全部失败、被静音或尚未配置推送设备，则**不占用去重坑位**，修复后重发立即放行。
- **多时段免打扰与早间汇总**：支持配置 1–12 个免打扰时段（可跨午夜，新库默认开启 `00:30–07:30`）。时段内通知静默落入铃铛中心、不打扰手机；时段结束时自动推送一条合并汇总提醒。
- **Web Push 出站路线与本地代理自愈**：
  - Apple / Mozilla 推送服务通常可直连，而 Google FCM（Chrome / Edge / Android）在中国大陆网络下直连易超时。
  - 当未显式配置专用代理与 `HTTPS_PROXY` 时，Hearth 会在直连超时（3.5 秒）后自动探测宿主机常见本地代理端口（如 Clash / Mihomo / v2ray 等），一旦接通即完成投递并缓存该代理路线供后续优先复用；用户也可在「设置 › 诊断」一键并发探测并固化最优代理。
  - 临时失败（429 / 403 / 5xx / 网络抖动）进入持久化重试队列（30 秒起指数退避至 15 分钟，最长重试 24 小时）；404 / 410 失效订阅自动清理。

---

## 6. 接口速查

### 6.1 核心 HTTP 端点

- **系统与诊断**：`GET /healthz`、`GET /api/version`、`GET /api/system/info`、`GET|PUT /api/settings`、`GET /api/agent/connect`、`GET /api/diagnostics`、`POST /api/diagnostics/push-probe`、`POST /api/diagnostics/health-probe`、`GET /api/events`（SSE）
- **应用与集成代理**：`GET|POST /api/apps`、`POST /api/apps/link`、`GET /api/ui/apps`、`GET|DELETE /api/apps/{id}`、`POST /api/apps/{id}/restore`、`GET /api/deleted-apps`、`GET /api/apps/{id}/context`、`GET /api/apps/{id}/agent-prompt`、`PUT /api/apps/{id}/meta`、`PUT /api/apps/{id}/appearance`、`POST|DELETE /api/apps/{id}/expose`、`POST /api/apps/{id}/mute`、`POST /api/apps/{id}/notify-key`、`POST /api/apps/{id}/notify-test`、`GET|OPTIONS /api/apps/{id}/integrations/{name}/proxy/{rest...}`（只读 `GET`/`HEAD`）
- **组件与沙箱渲染**：`PUT|DELETE /api/apps/{id}/widgets/{name}`、`PUT /api/apps/{id}/widgets/{name}/crop`、`GET /api/apps/{id}/widgets/{name}/embed-check`、`GET /api/apps/{id}/widgets/{name}/check`、`POST /api/apps/{id}/widgets/{name}/reports`、`POST /api/apps/{id}/widgets/refresh`、`GET /w/{app_id}/{name}`、`GET /w/_kit/kit.css`、`GET /w/_kit/kit.js`
- **主屏、主题与回溯**：`GET /api/ui/spec`、`GET|PUT /api/layouts/{id}`、`POST /api/layouts/{id}/ops`、`GET|PUT /api/theme`、`PUT|DELETE /api/palettes/{id}`、`GET /api/changes`、`POST /api/changes/{id}/revert`、`GET /api/snapshots`、`GET /api/snapshots/{id}`、`POST /api/snapshots/{id}/restore`
- **发现、网络与通知**：`GET /api/candidates`、`POST /api/discovery/scan`、`POST /api/candidates/{id}/adopt`、`POST /api/candidates/{id}/restore`、`DELETE /api/candidates/{id}`、`GET /api/network`、`POST /api/network/expose-self`、`POST /api/notify`、`/bark/*`、`GET /api/notifications/recent`、`POST /api/notifications/seen`、`GET|POST /api/notify/devices`、`POST /api/notify/devices/test`、`GET|PUT /api/notify/dnd`、`GET|POST /api/notify/push`、`DELETE /api/notify/push/{id}`、`POST /api/notify/push/test`
- **官方应用与图标库**：`GET /apps/{id}/`、`GET /apps/{id}/api/metrics`、`GET /api/iconlib`、`GET /api/iconlib/{slug}`

> **写接口同源保护**：浏览器发起的写请求（`POST` / `PUT` / `PATCH` / `DELETE`）强制校验 `Sec-Fetch-Site: same-origin`（或 `Origin` 与 `Host` 一致）及 `application/json` 类型；仅携带应用 `notify_key` 的通知与模板刷新接口豁免。详见 [`SECURITY.md`](../SECURITY.md)。

### 6.2 CLI 命令树

```text
hearth
├── serve                    启动 HTTP 服务与后台采集/对账/快照循环
├── service                  管理 Linux systemd 用户服务（install | uninstall | status）
├── mcp                      启动 stdio MCP 服务端（供 AI Agent 挂载）
├── skill                    输出内置 Agent Skill（SKILL.md）与当前宿主机接入信息
├── agent-docs               输出分主题 Agent 开发参考文档（--topic <主题>）
├── doctor                   一键自检 10 项运行环境与服务状态
├── app                      应用管理（list | publish | unpublish | add | meta | appearance |
│                            context | api | preview-check | expose | unexpose | mute |
│                            rotate-key | delete | widget set/rm/clear-crop/refresh）
├── task                     Agent 组件/预览任务闭环（open | check）
├── widget                   组件开发辅助（scaffold 无版式起步页：组件/预览数据通道与占位态 | shoot 无头 Chrome 渲染实测）
├── discover                 服务发现（scan | list | adopt）
├── notify                   通知发送与记录（send | list | recent | seen）
├── bark                     Bark 设备管理与旧脚本扫描（add | list | remove | test | scan）
├── dnd                      多时段免打扰配置（show | set | on | off）
├── ui spec                  输出主屏网格、尺寸与主题受控参数规格
├── layout                   主屏布局操作（get | place | remove | restore | spacer | arrange | copy）
├── theme / palette          主题模式与 OKLCH 配色管理
├── change                   装修变更历史与单步回滚（list | revert）
├── settings                 主屏名称与 Favicon 配置（get | set）
└── version                  打印版本号与构建 Commit
```
