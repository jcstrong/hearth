# 路线图与已知边界

Hearth 坚持「每发一版都把边界说透」：凡是 V0.1 刻意不做的事项、底层架构的安全前提以及受限于操作系统和浏览器的客观边界，都在本文档中坦诚列出，同时公开下一阶段的演进计划。

---

## 1. V0.1 已落地核心能力

- **零依赖单二进制运行底座**：纯 Go 编译（无 CGO），内嵌 SQLite 与 React SPA 前端，支持 `linux/amd64` 与 `linux/arm64` 一行安装为非特权 `systemd --user` 常驻服务，提供 `hearth doctor` 10 项全链路自检。
- **四套多端独立布局与克制视觉**：桌面横向分带、桌面/iPad 纵向网格（iPad 竖屏 8 列常亮）、手机竖屏 4 列、手机横屏无顶栏 `EdgeRail` 8×4 卡片画布；OKLCH 服务端预计算令牌，支持亮色、暗色与 `#000000` 纯黑夜间三档及四套内置配色。
- **开箱内置应用与只读服务发现**：内置「机器状态」（`/proc`、`/sys` 实时指标）与「容器」（Docker Socket 只读状态）两款官方应用；内置 130+ 常见自建服务 HTTP 指纹与 200+ 枚精选 SVG 图标，端口与容器扫描全程只读。
- **微应用托管与双网自动打通**：支持静态多版本托管（`17800–17899`）与 `127.0.0.1` 后端服务的局域网反向代理（`8500–8599`）；接入 Tailscale 后通过 LocalAPI 自动对账分配 `https://` 远程地址，零侵入用户存量 `tailscale serve` 配置，主动拒绝公网 Funnel 端口。
- **BYOA Agent 完整交付闭环**：内置 `hearth mcp`（39 个工具）、`hearth skill` 跨机免密自愈规范、`hearth agent-docs` 实时文档，以及 `task open → widget scaffold → widget set → widget shoot → task check` 组件与空格快览页验收闭环。
- **统一通知中心与国内网络自愈**：统一 `/api/notify` 与 Bark 兼容入站，支持 `dedupe_key` 幂等合并、默认 `00:30–07:30` 多时段免打扰与结束汇总、按应用静音及双网相对路径深链；支持 PWA Web Push + Bark 双通道投递，内置国内网络下本机代理自动探测与缓存自愈。
- **防改坏安全网**：单卡 `TileBoundary` 崩溃隔离、最近 500 条装修变更单步撤销、主屏停稳 10 分钟自动快照预览与一键还原。

---

## 2. V0.1 明确边界与平台约束

在部署与使用 Hearth V0.1 前，请务必知悉以下真实边界：

1. **无内置登录与访问口令（仅限可信私网）**
   - V0.1 不设账号密码或登录页，任何能访问到 Hearth 监听端口或反向代理端口的设备均拥有完整读写权限。
   - **必须仅在可信家庭局域网或 Tailscale 等私有网络内运行，严禁通过路由器端口映射、FRP、Cloudflare Tunnel 或 Tailscale Funnel 裸露到公网。**
   - 浏览器端写请求配有 `Sec-Fetch-Site` / `Origin` + `application/json` 跨站请求防护，但不防御同网段非浏览器客户端直连或 DNS Rebinding（未锁死 `Host` 头）。
2. **外部集成密钥为接口层只写隔离，落盘未加密**
   - 外部应用 API Key 在 CLI、REST、MCP 与 Web 界面中一律只写不读（仅显示 `key_hint` 掩码，不进日志、快照与提示词）。
   - 但 SQLite 数据库文件 `~/.local/share/hearth/hearth.db` 本身为明文存储，依靠数据目录 `0700` 权限保护；同一 Linux 系统用户下的进程可直接读取该文件。
3. **仅面向 Linux 裸机 `systemd --user`**
   - V0.1 预编译包与安装脚本仅支持 Linux（`amd64` / `arm64`）。
   - 纯 SSH 管理、无桌面登录的 Linux 服务器必须执行一次 `loginctl enable-linger $USER`，否则退出 SSH 会话后用户级 systemd 服务会被系统回收。
   - 群晖 DSM、威联通 QTS 等裁剪了标准用户级 systemd 会话的定制 NAS 系统，目前仅能手工拉起 `hearth serve` 二进制，尚无官方容器镜像。
4. **端口自动发现仅探测 `http://` 根路径 `/`**
   - 发现器仅对本机监听端口发起只读 `http://127.0.0.1:<port>/` 请求匹配指纹：暂不回退探测自签名 `https://` 端口（如 Proxmox VE `8006`、Portainer `9443`），也不猜测 `/ui/`、`/admin/` 等非根子路径。未识别出标题的服务会静默归入「添加应用 › 发现 · 未采纳」，可手动添加或由 Agent 登记。
5. **集成数据代理与主屏卡片严格只读**
   - `/api/apps/{id}/integrations/{name}/proxy/...` 仅允许 `GET` 与 `HEAD` 请求；主屏卡片外层屏蔽内部指针事件以保证整卡点击直达应用。轻交互筛选请放入 `--as-preview` 空格快览页；需要完整读写后端能力的工具请使用 `hearth app publish --port` 作为独立应用发布。
6. **浏览器安全策略带来的客观限制**
   - **Web Push 推送**：浏览器标准强制要求安全上下文（`https://` 或 `localhost`）。在纯局域网 `http://192.168.x.x:7700` 下打开主屏时，Web Push 会自动隐藏，建议通过 Tailscale HTTPS 访问并在 iOS Safari 中先执行「添加到主屏幕」，或直接使用 Bark 通道（HTTP 下立即可用）。
   - **`source=embed` 网页区域框选**：多数自建服务带有 `X-Frame-Options` / CSP `frame-ancestors` 保护或跨源 Cookie 限制；且当通过 Tailscale `https://` 打开主屏时，浏览器会拦截内嵌的 `http://` 局域网 iframe（Mixed Content）。因此推荐优先采用 `source=template` 模板卡或 `source=page` 同源组件页。

---

## 3. V0.2 演进路线图

下一阶段将根据开源社区的真实使用反馈推进以下重点方向（按优先级排列）：

### 3.1 访问口令与会话保护（PIN / Session Auth）
- 提供可选的管理员访问口令 / PIN 码与 HttpOnly 会话 Cookie（支持常亮 iPad 等受信任设备长效免登），降低合租局域网、校园网或小型办公网环境下的越权风险，同时补齐可选的 `Host` 白名单校验（防 DNS Rebinding）。

### 3.2 官方 Docker / Docker Compose 部署方案
- 提供多架构最小化容器镜像与标准 `docker-compose.yml`，妥善处理容器网络下宿主机端口发现、Docker Socket 只读挂载与静态/反向代理端口映射，让群晖、飞牛 fnOS、威联通、Unraid 等 NAS 用户无需折腾 `systemd --user` 即可一键常驻。

### 3.3 服务发现增强：自签名 HTTPS 与常见子路径
- 在只读端口探测中支持自签名 TLS 端口回退识别（覆盖 Proxmox VE、ESXi、Portainer HTTPS、路由器后台等），并为已知指纹补充常见子路径探测，减少手工填写链接的频率。

### 3.4 macOS 常驻支持（面向 24h Mac mini 玩家）
- 支持 `darwin/arm64` 预编译分发、`hearth service install` 生成 `launchd` LaunchAgent，以及 macOS 原生 CPU / 内存 / 磁盘 / 网络指标采集，让作为家庭服务器常开的 Mac mini 获得与 Linux 一致的完整体验。

### 3.5 多语言界面（English i18n）
- 抽离前后端 UI、通知模板与内置 Agent 技能/提示词词条，提供英文（`en`）与简体中文（`zh-CN`）双语支持。

---

欢迎在 [GitHub Issues](https://github.com/jcstrong/hearth/issues) 中为你最关心的特性投票或提交场景反馈。
