<div align="center">

<img src="web/public/icon-512.png" width="112" alt="Hearth" />

# Hearth

**一个可以交给 Agent 一起管理的开源 Dashboard。**

自动发现本机端口与 Docker 自托管服务，托管你和 AI 写的小网页，也能把任何网页变成 Hearth 应用；<br>
一句话让 Agent 给 Hearth 应用长出组件、预览和通知功能，有事主动推到手机，在家和在外都能一屏直达。

![License](https://img.shields.io/badge/License-Apache--2.0-211F1C) ![平台](https://img.shields.io/badge/%E5%B9%B3%E5%8F%B0-Linux%20%C2%B7%20%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6-D9581A) ![网络](https://img.shields.io/badge/%E7%BD%91%E7%BB%9C-%E5%B1%80%E5%9F%9F%E7%BD%91%20%2F%20Tailscale-B7791F) ![Agent](https://img.shields.io/badge/Agent-MCP%20%2F%20CLI-2B6CB0)

[官网](https://gethearth.pages.dev) · [文档](https://gethearth.pages.dev/docs/) · [快速开始](#快速开始)

<!--
📸 截图占位 · 主图（README 第一屏，最重要）
文件：docs/images/home-desktop.png ｜ 建议 2400×1350 左右，压缩到 300KB 内
画面：亮色「纸墨」配色的桌面主屏，网格摆满——
      第一排放 2~3 张实时数据卡片（如 Immich 相册统计、SSL 到期倒计时、机器状态），
      其余为常用服务图标（Jellyfin / qBittorrent / Home Assistant 等），不留大块空白。
脱敏：主屏名改成「客厅主机」，隐藏真实域名、IP 与任何密钥。
放好图片后删掉本注释，并取消下一行的注释。
-->
<!-- <img src="docs/images/home-desktop.png" alt="Hearth 桌面主屏" /> -->

<!--
🎬 动图占位 · 30 秒核心演示（紧跟主图）
文件：docs/images/demo.webp（或 .gif）｜ 不超过 8MB，宽 1200 左右
画面：一镜到底只演一件事——终端里对 Agent 说一句话 → 主屏上一个静态图标变成实时卡片 → 选中按空格弹出预览页。
-->
<!-- <img src="docs/images/demo.webp" alt="对 Agent 说一句话，服务图标变成实时卡片，按空格弹出预览页" /> -->

</div>

---

## 尽管 Vibe，剩下的交给 Hearth

让 AI 写一个小工具越来越容易，麻烦的是写完之后放在哪：跑在临时端口上的网页，过两周就忘了地址；回头想加功能，还得翻半天旧聊天记录找目录、端口和接口。

Hearth 在主机上常驻运行，把写完之后的托管与维护接过来：

- **集中托管，告别散落**：静态页由 Hearth 直接托管（保留最近 3 个版本）；带后端的服务只监听本机 `127.0.0.1`，由 Hearth 分配固定局域网端口并转发（支持 WebSocket 和 SSE），自动上主屏。接上 Tailscale 后，再一并获得远程 `https://` 地址。
- **应用档案，减少翻查上下文**：每个应用的说明、源码目录、systemd 单元，以及用到的 API、CLI、本地文件或数据库，都记在 **「应用设置… › 数据来源与集成」** 里。下次换个新会话让 Agent 接着改，先读这份档案就能上手，不用再翻旧对话。
- **数据管理与密钥隔离**：支持使用 **API、CLI 命令或本地文件**作为数据源制作 Hearth 应用，供 Agent 开发网页、做卡片或后续迭代直接复用；外部 API 密钥交由 Hearth 集中保管，在界面、CLI、MCP 和 REST 接口上**只写不读**，不写进页面代码、不进日志与提示词，页面和卡片通过 Hearth 的同源只读代理安全取数。
- **用你手头的 Agent，不绑死模型**：Hearth 不内置大模型，也不需要填任何模型 API Key。提供标准 MCP / CLI，一句话接入你在用的 Agent，直接完成发布、建档和迭代。

## 除了网页，自托管服务也从这里进入

家里常开的 Linux 机器用久了，Docker 容器和各种自建服务越装越多，入口散在书签、端口号和记忆里，自己写的小工具和已有服务还容易互相撞端口。Hearth 把它们收进同一套秩序里：

- **只读发现，也能把任何网页变成应用**：自动只读扫描本机监听端口和 Docker 容器，认出上百种常见自托管服务的名称与图标，先收进 **「添加应用」** 里的 **「发现 · 端口」/「发现 · Docker」**，上不上屏完全由你决定；也可以手动或让 Agent 把**任何网页**添加为 Hearth 应用，同样支持配卡片、做预览和接通知。
- **清晰的端口管理**：主机已有服务、静态页内部服务（`17800–17899`）、局域网转发端口（`8500–8599`）与 Tailscale 远程端口（`8443–8499`）分区管理、互不重叠。每个应用占用了哪些端口，在设置页和应用档案里一目了然；开启 Tailscale 远程访问时，Hearth 只管理自己创建的托管条目，绝不碰你手写的 `tailscale serve` 规则。
- **一块多端常亮主屏**：桌面横向、竖放的 iPad（与桌面纵向共用）、手机竖屏和横屏各存一份独立布局；提供亮、暗和纯黑夜间三档外观及四套克制配色，手机装成 PWA 横放在支架上，就是一块不花哨的桌面看板。

## 不止是入口，还有通知、组件、预览

传统导航页只解决「点进去」，Hearth 让整块主屏能直接看数据、甚至能主动找你：

- **实时组件**：不依赖有限的预置集成。无论是服务的 **API**、主机上的 **CLI** 还是 **本地文件**，接入数据源后右键把提示词发给 Agent，就能按需做出 S / M / L / XL 实时数据卡片（支持模板卡片、沙箱自由页面与网页框选）。Hearth 内置视觉规范、静态检查和无头渲染检查，保证卡片风格统一、不撑破排版；每次改动都支持撤销和自动快照回退。
- **空格快速预览**：桌面端选中卡片按 **空格**，手机和平板上 **长按**，直接弹出可滚动、可筛选的预览页——比如在主屏上直接翻看影音库最近入库列表并点选继续播放，或浏览相册近期照片，不必每次整页跳转。
- **统一通知中心**：脚本、巡检任务和自建网页只需接入 Hearth 这一个通知入口（支持 HTTP API、`hearth notify send`，也兼容替换已有 Bark 地址），一条提醒即可**同时推送到 Bark（纯局域网可用）、PWA（Web Push，需 HTTPS）和主屏右上角的通知中心**，并支持失败重试与国内本地代理自动探测。你可以在通知中心里集中管理未读消息、免打扰时段（结束时自动汇总）、按应用静音与消息去重，点开通知还会按你当前在局域网还是 Tailscale 自动跳到可访问的地址。

## 快速开始

**环境**：Linux（`amd64` / `arm64`），有 `systemd --user`。不需要 root，也不需要装 Go、Node 或 Docker。

**方式一：交给 Agent 装**（推荐）。把这句话发给你在用的 Coding Agent：

> 按这份 Skill 帮我把 Hearth 装到我的 Linux 主机上，并帮我接好 MCP。<br>
> Skill 地址：https://gethearth.pages.dev/skill.md

Agent 会自己判断是本机还是 SSH 远程。还没配免密登录时，它只会给你一行 `ssh-copy-id` 在自己的终端执行，不会向你要服务器密码。

**方式二：一行命令**。在 Linux 主机上执行：

```bash
curl -fsSL https://gethearth.pages.dev/install.sh | sh
```

脚本下载最新正式版，核对 sha256 后装到 `~/.local/bin/hearth`，注册为用户服务并启动（监听 `0.0.0.0:7700`，数据在 `~/.local/share/hearth`）。

装好后在浏览器打开 `http://<主机 IP>:7700`。随后可在 **「设置 › 通用 › 连接 AI Agent」** 一键复制接入指令，或参考[接入 Agent 文档](https://gethearth.pages.dev/docs/agent.html)手动配置 MCP。

> [!IMPORTANT]
> **只通过 SSH 管理、没有桌面登录的主机**：用户服务默认会在最后一个 SSH 会话退出时停止，开机也不会自启。安装结束时如果提示 `linger` 未开启，执行一次：
> ```bash
> sudo loginctl enable-linger $USER
> ```

> [!WARNING]
> **V0.1 没有登录和访问口令**，能访问到端口的设备都有完整的控制权。请只在可信的局域网或 Tailscale 私网里使用，**不要**通过端口映射、FRP、Cloudflare Tunnel 或 Tailscale Funnel 暴露到公网。详见 [`SECURITY.md`](SECURITY.md)。

## 上手指南

### 1. 收拢本机服务，摆好第一屏

点主屏上的 **「添加应用」**，在 **「发现 · 端口」/「发现 · Docker」** 里把常用服务采纳上屏。从主屏移除后，应用仍在「添加应用」列表里，随时可以再放回主屏；只有执行「删除应用」才会收进「发现 · 未采纳」。

<!--
📸 截图占位 · 第 1 步
文件：docs/images/step1-discover.png ｜ 宽 1600 左右
画面：主屏上打开「添加应用」面板，停在「发现 · Docker」页，列表里有 6~10 个已识别出图标和名称的容器，
      其中两三个已采纳。背景能看到半满的主屏。
-->
<!-- <img src="docs/images/step1-discover.png" alt="添加应用 · 发现本机服务与 Docker 容器" /> -->

### 2. 让 Agent 给服务做实时卡片和预览页

右键任意服务 ›「复制给 Agent 的提示词」，补上你的需求，发给 Agent。也可以直接说：

> 给 Hearth 上的相册 App 做一张 S 号卡片，显示照片总数和本周新增，放到第一排。
>
> 给家里的影音库做一张 L 号卡片，列出最近添加的几部影片；再配一个预览页，可以上下滑动，点条目继续播放。

做好后，桌面端选中卡片按 **空格**，手机和平板上 **长按**，就会弹出预览页。

<!--
📸 截图占位 · 第 2 步（左右对比，两张并排）
文件：docs/images/step2-before.png + docs/images/step2-after.png ｜ 各宽 800 左右
画面：同一位置的影音库服务，左图是普通图标；右图是 Agent 做好的 L 号「最近添加」卡片。
-->
<!--
<table><tr>
<td><img src="docs/images/step2-before.png" alt="改造前：图标" /></td>
<td><img src="docs/images/step2-after.png" alt="改造后：Agent 做的实时卡片" /></td>
</tr></table>
-->

> [!TIP]
> 改得不满意，编辑时按 `⌘Z` / `Ctrl+Z` 撤销。主屏停止变动 10 分钟后会自动存一份布局快照（保留 10 份），在「设置 › 通用 › 布局快照」里随时预览并还原。

### 3. 发布一个自己的小网页

在「添加应用」里点 **「让 Agent 创建」**，复制提示词发给 Agent；或者直接说：

> 帮我写一个域名和 SSL 证书到期巡检页，发布到 Hearth，挂一张 S 号倒计时卡片，到期前 7 天给我发通知。

Agent 写完会自动发布到 Hearth 并维护应用档案：源码路径、分配的端口、用到的 API / CLI 与本地文件都登记在 **「应用设置… › 数据来源与集成」** 里；API 密钥由服务端保管，不进页面代码。下次想加新功能，新开会话让 Agent 先读这份档案即可。

<!--
📸 截图占位 · 第 3 步
文件：docs/images/step3-app-settings.png ｜ 宽 1600 左右
画面：「SSL 到期巡检」应用的设置页，停在「数据来源与集成」区域，能看到登记的 API / CLI 来源。注意打码真实域名。
-->
<!-- <img src="docs/images/step3-app-settings.png" alt="应用设置 · 数据来源与集成" /> -->

### 4. 接上通知中心，放到手机上

- **通知中心与手机推送**：应用接入 Hearth 通知 API 后，提醒会**同步送达主屏通知中心、Bark（需在 Hearth 设置中配置）和 PWA**。免打扰时段和按应用静音都在主屏右上角的通知中心里统一管理。
- **装成 PWA**：iPhone / iPad 用 Safari 打开主屏地址，「分享 › 添加到主屏幕」。iPhone 横放时顶栏会收进侧边，适合关闭自动锁定后放在支架上常亮。
- **远程访问**：主机装好 **Tailscale** 后，在「设置 › 网络与远程访问」开启，主屏和发布的应用会各得到一个 `https://` 地址。

<!--
📸 截图占位 · 第 4 步（真机实拍）
文件：docs/images/step4-iphone.jpg ｜ 宽 1600 左右
画面：显示器下方支架上横放的 iPhone，运行纯黑夜间配色的 Hearth；旁边另一部手机锁屏上弹出一条来自「SSL 到期巡检」的推送。
-->
<!-- <img src="docs/images/step4-iphone.jpg" alt="iPhone 横放常亮与手机推送" /> -->

<details>
<summary><b>自检、升级与卸载</b></summary>

**自检**：`~/.local/bin/hearth doctor` 检查服务、linger、通知出口、Tailscale、Docker、端口扫描等。

**可选依赖**：Tailscale（远程 HTTPS）、Docker（容器发现与状态）、Bark App（推送通知到手机，纯局域网可用，比 PWA 通知更稳定）、Chrome / Chromium（Agent 做卡片时的渲染检查；没装时，等你下次在浏览器打开主屏时补测）。

**升级**：重新运行安装脚本，数据保留。

**卸载**：如果开过远程访问，先对相应应用执行 `hearth app unexpose <id>`，再运行 `~/.local/bin/hearth service uninstall`。数据目录 `~/.local/share/hearth` 和二进制默认保留，按需手动删除。

</details>

## V0.1 边界与安全说明

- 没有登录和访问口令，只适合可信局域网或 Tailscale 私网。
- 只支持 Linux `systemd --user`。群晖、威联通等裁掉了用户级 systemd 的 NAS 系统，目前只能手动运行 `hearth serve`。
- 外部 API 密钥在所有接口上只写不读，但数据库文件本身没有加密，靠数据目录的 `0700` 权限保护。

访问口令、官方 Docker 镜像、macOS 常驻和英文界面在 V0.2 计划里，见 [`docs/roadmap.md`](docs/roadmap.md)。

## 文档

- [官网文档](https://gethearth.pages.dev/docs/)：涵盖安装、主屏布局、实时组件、应用发布、通知与远程访问。
- [`skills/hearth/SKILL.md`](skills/hearth/SKILL.md)：交给 AI Agent 的安装、接入、发布与组件开发规范。

## 参与与许可

- 本地构建和测试见 [`CONTRIBUTING.md`](CONTRIBUTING.md)；Bug 和新场景欢迎直接提 [Issue](https://github.com/jcstrong/hearth/issues)。
- 安全问题请不要公开提 Issue，按 [`SECURITY.md`](SECURITY.md) 通过 GitHub Security Advisories 私下报告。
- 内置应用图标来自 [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons)（Apache-2.0）。
- Hearth 基于 [Apache-2.0](LICENSE) 许可证开源。

