# Agent 接入、组件开发与提示词清单

Hearth 从底层围绕 **BYOA（Bring Your Own Agent）** 设计：不内置大模型、不绑定任何厂商 API Key，而是把端口托管、网络对账、密钥代持、静态 Lint、无头浏览器实测与快照回滚全部收口为确定性代码，让你日常使用的 AI Coding Agent（Claude Code、Cursor、Codex、OpenClaw 等）能零试错地替你发布微应用、定制实时卡片与装修主屏。

---

## 1. 接入通道与跨机免密自愈

### 1.1 同源双入口：MCP 与 CLI

- **`hearth mcp`（stdio MCP 服务端）**：内置 **39 个结构化工具**，传输层严格串行保序执行，覆盖应用发布、元数据建档、组件脚手架与写入、无头渲染实测、任务单验收、多端布局排布、OKLCH 主题调色、通知发送与快照回滚。
- **`hearth` CLI**：与 MCP 共享同一套 `internal/service` 业务层与 `{code, message, fix_hint}` 结构化错误提示。即使在不支持 MCP 的 Agent 环境中，直接执行宿主机 CLI 也能获得完全对等的能力。
- **内置权威参考**：Agent 无需联网搜索或翻读 Hearth 源码，随时可通过 `hearth agent-docs [publish|notify|layout|widgets|checks|preview|official|tasks|integrations]` 与 `hearth ui spec` 读取当前二进制版本的精确契约。

### 1.2 三种零摩擦接入方式

1. **界面一键复制接入指令**：打开 **设置 › 通用 ›「连接 AI Agent」**，点击「复制接入指令」发给 Agent。
2. **直接投喂官方 Skill**：将仓库内的 [`../skills/hearth/SKILL.md`](../skills/hearth/SKILL.md)（或在宿主机运行 `hearth skill` 输出带当前机器地址与路径的完整文本）交给 Agent，即可一步完成「跨机安装 + 免密打通 + MCP 挂载」。
3. **手动注册 MCP**（标准 `stdio` 服务端，名称 `hearth`，在任意支持 MCP 的客户端配置启动命令即可）：
   ```json
   // Agent 运行在 Hearth 宿主机本机（command 建议填绝对路径）
   { "command": "/home/<user>/.local/bin/hearth", "args": ["mcp"] }

   // Agent 运行在你的个人电脑，通过 SSH 连接远程 Linux 主机
   { "command": "ssh", "args": ["hearth", "~/.local/bin/hearth", "mcp"] }
   ```

### 1.3 跨机 SSH 免密自愈纪律

当 Agent 运行在你的个人电脑（macOS / Windows / Linux）、而 Hearth 部署在局域网或 Tailscale 内的另一台 Linux 主机时，Hearth 的全部提示词与 `SKILL.md` 均强制要求 Agent 遵守以下安全自愈流程：

1. **先静默探测**：优先使用 `ssh -o BatchMode=yes -o ConnectTimeout=5 <target> true` 测试已有 `~/.ssh/config`（优先 `Host hearth`）或 Tailscale SSH。
2. **严禁索要明文密码**：若尚未免密打通，Agent **绝不在对话中询问服务器密码**，而是仅询问 `<user>@<host>`，在本地按需生成 `~/.ssh/id_ed25519`、向 `~/.ssh/config` 追加 `Host hearth` 配置块，然后只给出一行 `ssh-copy-id -i ~/.ssh/id_ed25519.pub <user>@<host>` 由你在自己的终端执行。
3. **绝对路径调用**：非交互式 `ssh <target> <cmd>` 往往不加载 `~/.local/bin` 到 `PATH`，接入后统一使用探测到的宿主机二进制绝对路径（如 `/home/alice/.local/bin/hearth`）。

---

## 2. 发布自建网页与后台服务（`app publish`）

日常让 AI 写出的个人工具、巡检看板或提醒服务，不再留下一堆孤立的 `localhost` 临时端口：

### 2.1 两种托管形态

| 形态 | 适用场景 | 发布方式与底层机制 |
|---|---|---|
| **静态网页**（`static`） | 纯前端小工具、计算器、参考看板 | 在宿主机生成含 `index.html` 的目录后执行 `hearth app publish --static <宿主机绝对路径> --name "<名称>"`（或 MCP `app_publish`）。Hearth 在 `17800–17899` 分配本机静态服务并自动保留最近 3 个历史版本。 |
| **带后端服务**（`service`） | 需要读写本地状态、定时巡检或调用系统命令的微应用 | 服务自身**仅绑定 `127.0.0.1:<port>`**（严禁直接监听 `0.0.0.0`），配好宿主机 `systemd` 常驻后执行 `hearth app publish --port <port> --name "<名称>" --service-unit <单元名>`。Hearth 自动在 `8500–8599` 分配局域网反向代理端口（支持 WebSocket / SSE），并在 Tailscale 就绪时经 LocalAPI 自动分配 `https://` 远程地址（传 `--no-expose` 则仅留在本机）。 |

### 2.2 完整建档与双网自适应预览

- **一次填齐档案**：发布或适配应用时，一并登记 `description`、`workdir`（宿主机源码绝对路径）、`service_unit`、`icon` 以及 `integrations`（支持 `kind=api` HTTP 接口、`kind=cli` 宿主机命令/脚本、`kind=local` 本地数据库/文件/定时器），确保下次新开会话的 Agent 打开任务单就能拿到全部维护上下文。
- **预览地址自动重写**：通过 `--preview-url` 设置空格预览地址时，统一填写本机回环地址 `http://127.0.0.1:<port>/`（即 `local_url`），**严禁写死局域网 IP 或 Tailscale 域名**——Hearth 会根据当前浏览器来自局域网 HTTP 还是 Tailscale HTTPS 动态下发可达地址。

### 2.3 外部密钥隔离与同源只读代理

当组件需要拉取第三方服务（如 Immich、Jellyfin、Home Assistant、Portainer）的受保护 API 时：

- **接口层只写不读**：API Key / Token 单独保存在 SQLite 的 `app_integration_secrets` 表中。经 CLI、REST、MCP 与 Web 界面查询时**一律只写不读**，仅返回掩码提示 `key_hint`（如 `••••abcd`），绝不写入日志、变更快照或 Agent 提示词。Agent 在已知密钥时可只写式填入或轮换，无法清空已有密钥。
  > **安全事实说明**：「只写不读」是接口层隔离；宿主机数据目录（默认 `~/.local/share/hearth`，权限 `0700`）下的 `hearth.db` 文件本身未落盘加密，详见 [`../SECURITY.md`](../SECURITY.md)。
- **同源只读代理**：托管组件页与预览页通过同源路径 `/api/apps/{id}/integrations/{name}/proxy/<subpath>` 拉取数据，由 Hearth 服务端自动注入鉴权头（`header` / `bearer` / `basic` / `query`）。代理层**严格只放行 `GET` 与 `HEAD`**（超时 10 秒，响应上限 8 MiB），从根源杜绝主屏卡片误发写请求修改外部业务状态。

### 2.4 有状态提醒微应用标准范式

- **按需主动询问一次**：当用户要求开发涉及**到期续期**（证件、SSL 证书、订阅）、**阈值巡检告警**（备份失败、额度监控）或**慢速异步任务**的应用时，Agent 会主动给出一套具体默认提醒方案询问一次；纯计算器或静态看板绝不主动打扰。
- **状态落盘宿主机，拒绝 `localStorage` 孤岛**：跨端提醒状态必须保存在宿主机 `127.0.0.1` 轻量守护进程的本地文件/SQLite 中（同进程定时检查 + 暴露 `/api/hearth/summary` 供模板卡片读取），严禁存在浏览器 `localStorage`，也严禁在客户端电脑建定时任务。
- **幂等发信与深链闭环**：宿主机发信优先调用 `hearth notify send --app <id> --dedupe-key <key>`，传入相对路径 `--url "/?renew=1"`（双网自动拼接），在 `notify_note` 写明触发规则，并在状态变更后调用 `hearth app widget refresh <id>` 即时刷新主屏卡片。

---

## 3. 三种组件来源与空格快览页

### 3.1 主屏卡片与空格快览页的职责分工

- **主屏卡片（`s` / `m` / `l` / `xl`）——纯只读一瞥**：主屏网格为点击卡片即打开原应用而设计（外层包裹透明点击保护层，`pointer-events: none`）。因此主屏卡片必须**零交互控件（无 `<button>` / `<input>` / `<form>`）、零内部滚动条**，一屏干净呈现核心数值与状态。
- **空格快览页（`--as-preview`）——轻交互与多维明细**：桌面端选中卡片按 **空格键**（或触屏长按卡片菜单点「预览」）弹出快览抽屉。快览页拥有完整指针与键盘焦点，适合放置时间范围切换、分组折叠、筛选框与完整明细列表；涉及真正修改外部数据的写操作，通过外链按钮一键打开原应用完成。仅在全幅相册、视频、地图或画布等场景，可按需通过 `window.hearth.previewBar`（最多 4 个底栏按钮）与 `window.hearth.preview.setAspect(w, h)` / `resetAspect()`（按内容比例贴合窗口以消除黑边，普通列表/看板留空）扩展宿主预览框。

### 3.2 三种组件来源对比

| 来源 | 适用场景 | 开发成本与运行特性 |
|---|---|---|
| **`template`**（结构化模板，按需选用） | 上游能直接提供 Hearth 格式 JSON 的常规数值指标、条目列表、服务健康状态；或用户明确要求零 HTML、稳定优先 | **零 HTML / CSS**，天然跟随全部主题配色且永不溢出。只需提供一个返回标准 JSON 的只读接口（配合 `data_integration` + `data_path`）。 |
| **`page`**（自由组件页） | 其余一切：版式由 Agent 决定——多维图表、专属视觉排版、任何构图，以及 `--as-preview` 交互快览页 | 独立沙箱 iframe（`/w/{id}/{slot}/`，`sandbox="allow-scripts allow-same-origin"`，CSP `default-src 'self'`），自动注入 Hearth 主题令牌套件 `kit.css` 与实测脚本 `kit.js`。Hearth 不规定构图：`kit.css` 的类是可选原语而非骨架，效果取决于用户使用的 Agent 与模型。 |
| **`embed`**（网页区域框选，辅助手段） | 少量无嵌入限制的同协议内网页面局部展示 | **必须由用户在浏览器界面「框选页面区域」设定**（Agent 不可手写裁剪坐标）。受目标站点 `X-Frame-Options` / CSP `frame-ancestors`、跨源 Cookie 隔离及 HTTPS 下嵌入 HTTP 的浏览器 Mixed Content 拦截限制，不作为主力方式。 |

### 3.3 结构化模板（`source=template`）JSON 契约

- **`template="metric"`**（核心数值 + 进度条 + 副指标）：
  ```json
  {
    "label": "可用空间",
    "value": "4.2",
    "unit": "TB",
    "sub": "共 12 TB · 3 块盘",
    "progress": 0.35,
    "tone": "ok",
    "items": [{ "label": "温度", "value": "38°C" }]
  }
  ```
- **`template="list"`**（状态列表）：
  ```json
  {
    "title": "最近任务",
    "empty": "暂无任务",
    "items": [
      { "title": "每日增量备份", "meta": "耗时 3 分钟", "status": "ok" },
      { "title": "异地校验", "meta": "等待重试", "status": "warn" }
    ]
  }
  ```
- **`template="status"`**（健康总览 + 明细键值）：
  ```json
  {
    "title": "网关状态",
    "state": "ok",
    "summary": "全部节点在线",
    "updated_at": "刚刚",
    "items": [{ "label": "延迟", "value": "14 ms" }]
  }
  ```
  > 状态枚举 `tone` / `status` / `state` 统一取 `ok`、`warn`、`bad`（`list` 与 `status` 另支持表示停止/未启用的中性态 `exited`）。

### 3.4 自由组件页（`source=page`）画布与 `widgetlint` 规则

- **固定逻辑画布像素**：`s` `212×212`、`m` `436×212`、`l` `436×436`、`xl` `660×436`；快览页 `--as-preview` 支持横版 `landscape`（默认，`960×640` 基准）与竖版 `portrait`（`520×680` 基准）。主屏容器自动按实际卡片宽高做等比缩放。
- **语义样式套件（`/w/_kit/kit.css`）**：所有颜色必须引用语义 CSS 变量（`--bg`、`--card`、`--card-2`、`--t1`、`--t2`、`--t3`、`--line`、`--line-2`、`--accent`、`--accent-soft`、`--accent-ink`、`--ok`、`--warn`、`--bad`、`--exited`、`--track`），天然适配亮色、暗色与 `#000000` 纯黑夜间三档模式及四套主题配色。
- **`widgetlint` 静态检查（8 条规则）**：
  - **阻断级（Error，直接拒绝写入）**：`entry-missing`（缺少 `index.html`）、`external-url`（引用外部 CDN / 远程脚本 / Web 字体）、`mixed-content`（硬编码 `http://` 资源）。
  - **告警级（Warning，计入 `task check` 验收）**：`hardcoded-color`（出现 `#hex` / `rgb()` / `hsl()` 硬编码色值）、`interactive-control`（主屏卡片含 `<button>` / `<input>` / `<select>` / `<textarea>` / `<form>` / `contenteditable`，预览页豁免）、`fixed-viewport`（使用 `100vh` / `100vw` 导致缩放失真）、`inline-scroll`（主屏卡片出现 `overflow: auto|scroll`，预览页豁免）、`small-font`（字号小于 `10px`）。

---

## 4. 确定性交付闭环与安全兜底

### 4.1 五步验收闭环

Agent 为任何应用新增或修改组件/预览页时，统一走以下五步闭环，拒绝盲写 HTML：

> 版式归 Agent，验收归 Hearth：闭环只检查安全、主题令牌、画布与溢出；无论主屏卡片还是交互预览页，均先探查真实数据，再基于无版式的 `widget_scaffold` 起步页在 `<main>` 内自行设计，并用 `widget_shoot` 截图自检。

```text
1. task_open       读取应用实时档案、已有组件、集成状态与分步指引（严禁重复新建应用）
      ↓
2. widget_scaffold 先探查真实接口字段，再生成对应尺寸或预览画幅的 0 告警无版式起步页（含数据通道与占位态）
      ↓
3. widget_set      先传 dry_run=true 静态预检，清零 widgetlint 告警后正式写入
      ↓
4. widget_shoot    调用宿主机无头 Chrome/Chromium 在真实逻辑画布下渲染，实测 DOM 溢出与控制台报错
      ↓
5. task_check      汇总静态检查、集成密钥就绪度与实测回写结果，输出 PASS 即闭环交付
```

> 若宿主机未安装 Chrome/Chromium，`widget_shoot` 会返回温和提示并将实测状态置为 `pending`；当你在自己的浏览器打开一次主屏，卡片内自动注入的 `kit.js` 会在首帧渲染后静默把溢出测量结果回写给服务端。

### 4.2 故障隔离与时光机回溯

- **单卡异常边界（`TileBoundary`）**：前端每张主屏卡片均包裹独立的 React Error Boundary 与沙箱 iframe 错误兜底，任何单卡脚本报错或数据异常仅在该卡框内显示温和提示，绝不拖垮整张主屏。
- **500 条变更记录 + 10 份自动快照**：Agent 与用户的每一次装修类写入（布局、主题、配色、应用元数据与组件、主屏设置）均自动记录摘要并支持单步撤销；主屏停稳 10 分钟后自动按内容哈希去重保存快照（还原前可全屏预览，还原瞬间自动留存 `pre-restore` 保护快照）。

---

## 5. 界面复制入口与提示词模板清单

Hearth 界面中所有复制给 AI Agent 的提示词均由 Go 后端**唯一集中渲染**，前端不做二次拼装，确保 Web 界面、REST 接口与 CLI 输出一字不差。

### 5.1 服务端提示词模板源与任务编码（`HT1-...`）

Hearth 为提示词引入了无状态任务票据 `HT1-<K><S>-<INST>-<APP>-<CRC>`（新建发布任务为 `HT1-N0-<INST>-<CRC>`，采用 Crockford Base32 与 CRC-20 校验）：复制出的提示词仅保留极简的任务定位、票据入口、`agent.md` 文档定位（本地 `~/.local/share/hearth/docs/agent.md` 与在线 `https://gethearth.pages.dev/docs/agent.md`）及结构化用户需求模板；完整实时事实与步骤由 Agent 调用 `task_open` / `hearth task open` 动态获取。

| 模板类别 | 渲染函数位置 | 接口 / 命令出口 | 用途与包含内容 |
|---|---|---|---|
| **接入指令**（`connect_prompt`） | [`../internal/service/agent_connect.go`](../internal/service/agent_connect.go) `BuildAgentConnectWithInstance` | `GET /api/agent/connect`、`hearth skill` | 开头为 `【Hearth 接入】连接我的 Hearth（<displayName> / <hostname>）`，附带当前局域网/Tailscale 地址、二进制绝对路径与 `agent.md` 文档定位（SSH 免密自愈、MCP 挂载与 Skill 持久化规范收口在 `agent.md`）。 |
| **新建发布指令**（`publish_prompt`） | [`../internal/service/agent_connect.go`](../internal/service/agent_connect.go) `BuildAgentConnectWithInstance` | `GET /api/agent/connect` | 开头为 `【Hearth 任务】HT1-N0-...（新建并发布网页应用）`，引导 Agent 调用 `task_open(ticket=...)` 获取宿主机实时事实与发布规范，主体留出「名称与用途 / 核心功能 / 界面样式与主屏卡片 / 数据来源 / 是否需要手机提醒」可填模板。 |
| **单应用任务指令**（`widget` / `preview` / `adapt` / `icon`） | [`../internal/service/agent_prompt.go`](../internal/service/agent_prompt.go) `agentPromptText` / `iconPromptText` | `GET /api/apps/{id}/agent-prompt?task=...&size=...` | 开头为 `【Hearth 任务】HT1-...（为「<名称>」...）`，引导 Agent 调用 `task_open(ticket=...)` 或 `<exe> task open <ticket>`，主体留出对应任务的结构化需求模板（其中 `task=icon` 附带当前应用图标摘要与说明）。 |

### 5.2 前端一键复制入口总表

| 界面位置 | 源码组件 | 按钮文案 | 复制内容 | 成功 Toast 文案 |
|---|---|---|---|---|
| **设置 › 通用 › 连接 AI Agent** | [`../web/src/settings/GeneralPage.tsx`](../web/src/settings/GeneralPage.tsx) | `复制接入指令` | `connect_prompt` | `已复制接入指令` |
| **编辑主屏 › 添加应用 › 交给 AI Agent 构建并发布** | [`../web/src/edit/LibraryPanel.tsx`](../web/src/edit/LibraryPanel.tsx) | `复制发布指令` | `publish_prompt` | `已复制发布指令，粘贴给你的 AI Agent 并补充想做什么` |
| **设置 › 手动添加应用** | [`../web/src/settings/SpacerPage.tsx`](../web/src/settings/SpacerPage.tsx) | `复制给 Agent 制作应用` | `publish_prompt` | `已复制给 Agent 的提示词` |
| **编辑主屏 › 添加应用 › 发现候选行** | [`../web/src/edit/LibraryPanel.tsx`](../web/src/edit/LibraryPanel.tsx) | `采纳并让 Agent 做组件` | 先采纳该服务上屏，再复制 `task=widget`（默认 `M`）提示词 | `已采纳并复制 Agent 指令` |
| **主屏空状态引导** | [`../web/src/home/EmptyState.tsx`](../web/src/home/EmptyState.tsx) | `连接 AI Agent` | `connect_prompt` | `已复制接入指令，粘贴给你的 AI Agent 即可` |
| **主屏卡片右键/长按菜单** | [`../web/src/home/ContextMenu.tsx`](../web/src/home/ContextMenu.tsx) | `让 Agent 做组件` / `复制链接` | `task=widget`（跟随当前卡片尺寸，图标取 `M`）提示词 / 应用当前可达 URL | `已复制 Agent 指令` / `已复制链接` |
| **设置 › 应用详情 › 顶部操作栏** | [`../web/src/settings/AppPage.tsx`](../web/src/settings/AppPage.tsx) | `复制给 Agent` | `task=adapt` 综合评估与完善提示词 | `已复制给 Agent 的提示词` |
| **设置 › 应用详情 › 基本信息 › 图标** | [`../web/src/settings/IconPicker.tsx`](../web/src/settings/IconPicker.tsx) | `复制给 Agent 创建图标` | `task=icon` 图标创建提示词（含应用 ID、类型、当前图标与说明） | `已复制图标创建指令` |
| **设置 › 应用详情 › 地址栏** | [`../web/src/settings/AddressRail.tsx`](../web/src/settings/AddressRail.tsx) | 各地址右侧复制图标 | 对应的外部地址、局域网地址、远程 HTTPS 地址或本机地址 | `已复制<标签>地址` |
| **设置 › 应用详情 › 空格预览** | [`../web/src/settings/PreviewSection.tsx`](../web/src/settings/PreviewSection.tsx) | `让 Agent 做交互预览` / `让 Agent 修改预览` | `task=preview` 交互预览提示词 | `已复制 Agent 指令` |
| **设置 › 应用详情 › 主屏组件** | [`../web/src/settings/WidgetsSection.tsx`](../web/src/settings/WidgetsSection.tsx) | 各尺寸行 `让 Agent 制作` / `让 Agent 修改`，及底部 `复制综合评估指令` | 对应尺寸 `task=widget&size=s\|m\|l\|xl` 或 `task=adapt` 提示词 | `已复制 Agent 指令` |
| **设置 › 通知 › 发送通知示例** | [`../web/src/settings/NotifyPage.tsx`](../web/src/settings/NotifyPage.tsx) | `复制命令` | 带所选应用密钥或占位符的 `curl` / `hearth notify send` 示例 | `已复制` |
| **设置 › 网络与远程访问** | [`../web/src/settings/NetworkPage.tsx`](../web/src/settings/NetworkPage.tsx) | 地址与配置命令旁复制按钮 | Tailscale operator 授权命令、局域网/远程访问地址 | `已复制<标签>` |
| **设置 › 诊断** | [`../web/src/settings/DiagnosticsPage.tsx`](../web/src/settings/DiagnosticsPage.tsx) | `复制诊断报告` 及修复动作命令按钮 | 自动脱敏后的完整诊断报告文本 / 对应修复终端命令 | `已复制脱敏诊断报告` / `已复制命令` |
