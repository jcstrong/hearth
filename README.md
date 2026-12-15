<div align="center">

<img src="web/public/icon-512.png" width="112" alt="Hearth" />

# Hearth

**AI 写的小工具，别再丢在临时端口上。**

Hearth 给它们固定的地址、主屏上的位置，和推到手机的通知。<br>
家里服务器上用 Docker 跑的那些网站，也排在同一块屏幕上。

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

## 它解决什么

家里那台常开的机器，用久了大多是这个样子：

- 服务越装越多，入口散在书签、端口号和记忆里；
- 让 AI 写的小网页跑在某个临时端口上，两周后就忘了，想改还得翻当时的聊天记录；
- 每个脚本各发各的通知，人在外面也连不回来。

Hearth 是这台机器上的一个常驻进程，把这三件事接下来：

- **一块主屏**：只读扫描本机端口和 Docker 容器，认出常见服务的名字和图标，由你决定哪些上屏。桌面横向、竖放的 iPad（与桌面纵向共用）、手机竖屏和横屏各存一份布局。
- **让你的 Agent 来做**：通过 MCP / CLI 接上你在用的 Agent，它可以给任意服务做一张实时卡片、一个按空格弹出的预览页，或者从零写一个小网页并发布上来。
- **用得下去**：发布的应用有固定端口和局域网地址，接上 Tailscale 再多一个 HTTPS 地址；脚本和网页的提醒走同一个通知入口，推到手机。

## 和导航页有什么不同

Homepage、Homarr 这类导航页，擅长把已有服务的入口和预置集成排整齐。Hearth 在几处做了不同的选择：

| | 常见的导航页 | Hearth |
|---|---|---|
| 卡片里的数据 | 来自预置集成，或手写配置 | 由你的 Agent 针对任意服务现写，Hearth 负责规范、检查和回退 |
| 你自己写的小工具 | 放一个链接 | 托管运行：分配端口、生成局域网地址，可选 Tailscale HTTPS |
| 应用的来龙去脉 | 不记录 | 源码目录、数据来源和 systemd 单元记在应用档案里，换个会话也能接着改 |
| 部署方式 | 通常是 Docker 容器 | 单个二进制，装成 `systemd --user` 服务，不需要 root（V0.1 暂无 Docker 镜像） |

Hearth 不内置大模型，也不需要你填任何模型 API Key。

## 快速开始

**环境**：Linux（`amd64` / `arm64`），有 `systemd --user`。不需要 root，也不需要装 Go、Node 或 Docker。

**方式一：交给 Agent 装**（推荐）。把这句话发给 Claude Code、Codex 等你在用的 Agent：

> 按这份 Skill 帮我把 Hearth 装到我的 Linux 主机上，并帮我接好 MCP。<br>
> Skill 地址：https://gethearth.pages.dev/skill.md

Agent 会自己判断是本机还是 SSH 远程。还没配免密登录时，它只会给你一行 `ssh-copy-id` 在自己的终端执行，不会向你要服务器密码。

**方式二：一行命令**。在 Linux 主机上执行：

```bash
curl -fsSL https://gethearth.pages.dev/install.sh | sh
```

脚本下载最新正式版，核对 sha256 后装到 `~/.local/bin/hearth`，注册为用户服务并启动（监听 `0.0.0.0:7700`，数据在 `~/.local/share/hearth`）。

装好后在浏览器打开 `http://<主机 IP>:7700`。

> [!IMPORTANT]
> **只通过 SSH 管理、没有桌面登录的主机**：用户服务默认会在最后一个 SSH 会话退出时停止，开机也不会自启。安装结束时如果提示 `linger` 未开启，执行一次：
> ```bash
> sudo loginctl enable-linger $USER
> ```

> [!WARNING]
> **V0.1 没有登录和访问口令**，能访问到端口的设备都有完整的控制权。请只在可信的局域网或 Tailscale 私网里使用，**不要**通过端口映射、FRP、Cloudflare Tunnel 或 Tailscale Funnel 暴露到公网。详见 [`SECURITY.md`](SECURITY.md)。

## 装好之后的十分钟

### 1. 摆好第一屏

点主屏上的 **「添加应用」**，在 **「发现 · 端口」/「发现 · Docker」** 里把常用服务采纳上屏。进入 **「编辑主屏」** 拖动排布；右键卡片 ›「显示为」切换图标、S、M、L、XL 五种尺寸，留出空洞时点 **「补空」**。从主屏移除后，应用仍在「添加应用」列表里，随时可以再放回主屏；只有执行「删除应用」才会收进「发现 · 未采纳」。

<!--
📸 截图占位 · 第 1 步
文件：docs/images/step1-discover.png ｜ 宽 1600 左右
画面：主屏上打开「添加应用」面板，停在「发现 · Docker」页，列表里有 6~10 个已识别出图标和名称的容器，
      其中两三个已采纳。背景能看到半满的主屏。
-->
<!-- <img src="docs/images/step1-discover.png" alt="添加应用 · 发现本机服务与 Docker 容器" /> -->

### 2. 让 Agent 给服务做卡片和预览页

右键任意服务 ›「复制给 Agent 的提示词」，补上你想看什么，发给 Agent。也可以直接说：

> 给 Hearth 上的相册服务做一张 S 号卡片，显示照片总数和本周新增，放到第一排。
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
> 改得不满意，编辑时按 `⌘Z` / `Ctrl+Z` 撤销。主屏停止变动 10 分钟后会自动存一份布局快照（保留 10 份），在「设置 › 通用 › 布局快照」里预览并还原。

### 3. 发布一个自己的小网页

在「添加应用」里点 **「让 Agent 创建」**，复制提示词发给 Agent；或者直接说：

> 帮我写一个域名和 SSL 证书到期巡检页，发布到 Hearth，挂一张 S 号倒计时卡片，到期前 7 天给我发通知。

Agent 写完会发布到 Hearth：静态页由 Hearth 直接托管，带后端的服务只监听本机，由 Hearth 分配局域网端口。它用到的 API、CLI 和本地文件登记在 **「应用设置… › 数据来源与集成」** 里；API 密钥由服务端保存，不写进页面代码。下次想加功能，让 Agent 先读这份档案。

<!--
📸 截图占位 · 第 3 步
文件：docs/images/step3-app-settings.png ｜ 宽 1600 左右
画面：「SSL 到期巡检」应用的设置页，停在「数据来源与集成」区域，能看到登记的 API / CLI 来源。注意打码真实域名。
-->
<!-- <img src="docs/images/step3-app-settings.png" alt="应用设置 · 数据来源与集成" /> -->

### 4. 放到手机上

- **装成 PWA**：iPhone / iPad 用 Safari 打开主屏地址，「分享 › 添加到主屏幕」。iPhone 横放时顶栏会收进侧边，适合关闭自动锁定后放在支架上常亮。
- **通知**：在「设置 › 通知」里填 **Bark**，纯局域网下就能推送；浏览器原生的 **Web Push** 需要 HTTPS 访问。
- **远程访问**：主机装好 **Tailscale** 后，在「设置 › 网络与远程访问」开启，主屏和发布的应用会各得到一个 `https://` 地址。

<!--
📸 截图占位 · 第 4 步（真机实拍）
文件：docs/images/step4-iphone.jpg ｜ 宽 1600 左右
画面：显示器下方支架上横放的 iPhone，运行纯黑夜间配色的 Hearth；旁边另一部手机锁屏上弹出一条来自「SSL 到期巡检」的推送。
-->
<!-- <img src="docs/images/step4-iphone.jpg" alt="iPhone 横放常亮与手机推送" /> -->

<details>
<summary><b>手动接入 Agent、自检、升级与卸载</b></summary>

**手动接入 Agent**（没有用开头的 Skill 安装时）：

- 在界面里：「设置 › 通用 ›「连接 AI Agent」」，复制接入指令发给 Agent；
- 导出 Skill：在主机上运行 `~/.local/bin/hearth skill`；
- 手动注册 MCP（标准 `stdio` 服务端，名称 `hearth`，在任意支持 MCP 的客户端配置启动命令即可）：

  ```json
  // Agent 和 Hearth 在同一台机器（command 建议填绝对路径）
  { "command": "/home/<user>/.local/bin/hearth", "args": ["mcp"] }

  // Agent 在你的电脑上，Hearth 在 SSH 别名为 hearth 的主机上
  { "command": "ssh", "args": ["hearth", "~/.local/bin/hearth", "mcp"] }
  ```

**自检**：`~/.local/bin/hearth doctor` 检查服务、linger、通知出口、Tailscale、Docker、端口扫描等。

**可选依赖**：Tailscale（远程 HTTPS）、Docker（容器发现与状态）、Chrome / Chromium（Agent 做卡片时的渲染检查；没装时，等你下次在浏览器打开主屏时补测）。

**升级**：重新运行安装脚本，数据保留。

**卸载**：如果开过远程访问，先对相应应用执行 `hearth app unexpose <id>`，再运行 `~/.local/bin/hearth service uninstall`。数据目录 `~/.local/share/hearth` 和二进制默认保留，按需手动删除。

</details>

## V0.1 的边界

- 没有登录和访问口令，只适合可信局域网或 Tailscale 私网。
- 只支持 Linux `systemd --user`。群晖、威联通等裁掉了用户级 systemd 的 NAS 系统，目前只能手动运行 `hearth serve`。
- 外部 API 密钥在所有接口上只写不读，但数据库文件本身没有加密，靠数据目录的 `0700` 权限保护。

访问口令、官方 Docker 镜像、macOS 常驻和英文界面在 V0.2 计划里，见 [`docs/roadmap.md`](docs/roadmap.md)。

## 文档

| 文档 | 内容 |
|---|---|
| [官网文档](https://gethearth.pages.dev/docs/) | 安装、主屏、卡片、发布、通知、远程访问的使用说明 |
| [`skills/hearth/SKILL.md`](skills/hearth/SKILL.md) | 交给 Agent 的安装、接入、发布与组件开发规范 |
| [`docs/agent-and-widgets.md`](docs/agent-and-widgets.md) | Agent 接入机制、三种组件来源、验收流程与界面提示词清单 |
| [`docs/architecture.md`](docs/architecture.md) | 模块分层、SQLite 存储、网络与通知管线、REST / CLI 接口 |
| [`docs/design-system.md`](docs/design-system.md) | 视觉原则、OKLCH 令牌、尺寸与多端布局 |
| [`docs/roadmap.md`](docs/roadmap.md) | 已有能力、已知边界与 V0.2 路线图 |
| [`SECURITY.md`](SECURITY.md) | 部署边界、跨站防护范围、密钥落盘说明与漏洞报告方式 |
| [`CONTRIBUTING.md`](CONTRIBUTING.md) | 本地开发、测试命令与发布流程 |

## 参与、致谢与许可

- 本地构建和测试见 [`CONTRIBUTING.md`](CONTRIBUTING.md)；Bug 和新场景欢迎直接提 [Issue](https://github.com/jcstrong/hearth/issues)。
- 安全问题请不要公开提 Issue，按 [`SECURITY.md`](SECURITY.md) 通过 GitHub Security Advisories 私下报告。
- 内置应用图标来自 [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons)（Apache-2.0）。
- Hearth 以 [Apache-2.0](LICENSE) 许可证开源。
