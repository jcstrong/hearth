<div align="center">

<img src="web/public/icon-512.png" width="112" alt="Hearth" />

# Hearth

**把自建服务和 AI 写的小工具，收进同一块常亮主屏。**

面向 Linux 小主机、Homelab 与 AI Agent 玩家的开源个人主屏与微应用运行底座。

![License](https://img.shields.io/badge/License-Apache--2.0-211F1C) ![平台](https://img.shields.io/badge/%E5%B9%B3%E5%8F%B0-Linux%20%C2%B7%20%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6-D9581A) ![网络](https://img.shields.io/badge/%E7%BD%91%E7%BB%9C-%E5%B1%80%E5%9F%9F%E7%BD%91%20%2F%20Tailscale-B7791F) ![Agent](https://img.shields.io/badge/Agent-MCP%20%2F%20CLI-2B6CB0)

<!-- 截图位 ①：主图，桌面主屏（亮色）。把图放到 docs/images/ 后，删掉下一行开头的注释符即可显示 -->
<!-- <img src="docs/images/home-desktop.png" alt="Hearth 桌面主屏" /> -->

</div>

---


### 1. 你的 Vibe Coding 作品集——把散落的 AI 网站集中托管，打开即用。

Vibe Coding 让写一个小工具变得很简单，麻烦的是写完之后怎么管：花了大把 Token 写出来的网站，想用的时候早忘了端口；回头想改点东西，还得去翻当时的聊天记录。Hearth 把所有 Agent 开发的项目统统收编到一起：

- **数据来源归档**：自动记录每个网站用到的 CLI、API 等数据来源，方便日后让 Agent 接着改，不用重翻旧对话找上下文。
- **服务与端口托管**：统计本机已有服务，统一托管静态页面和本地应用，每个项目用过哪些端口在设置页记得清清楚楚，告别零散端口。
- **清爽的多端主屏**：把零散的小工具整理到同一块克制耐看的主屏上，电脑、平板和手机随时打开即用。
### 2. 接入你手头的 AI Agent，一句话让Hearth统一管理

- Hearth 不内置大模型，也不用填任何模型 API Key，通过 MCP / CLI 让你的agent直接调用hearth能力，自动管理vibecoding出的网页，一句话长出主屏小组件、预览页。
	- `/hearth 使用openlist cli为我制作一个网页`
	- `/hearth 为docker plex做一个快速预览页，复用当前L号组件，区别是预览可上下滑动、每个条目可点击后继续播放。`
- **从静态图标长出实时卡片和空格预览**：右键任意服务点「复制给 Agent」，就能挂上 S / M / L / XL 实时数据卡片，或者做一个按空格键（触屏长按）就能弹出的快速预览页。
* **不怕 AI 写花或改坏**：内置样式规范、静态检查和自动渲染检查，保证所有 AI 生成的卡片风格统一、不撑破排版；每次改动都支持单步撤销，并自动保留历史快照，改坏一键回退。
### 3. 接上手机提醒与远程访问，让自建网站真正有用

* **统一的手机提醒**：使用hearth的通知API，支持网页 Web Push 和 Bark推送，让自建网站的消息通知能直达手机，- 内置可视化通知中心，可直接在页面上快捷免打扰、关闭通知或设置免打扰时段。
- **无痛接入 Tailscale 远程 HTTPS**：平时纯局域网运行；接上 Tailscale 后，整块主屏和托管在上面的网站都会自动获得 `https://` 远程地址。每个应用用过哪些端口也会在设置页里记得清清楚楚，且严格只管理 Hearth 自身创建的条目，绝不碰你手写的存量规则。

## 快速开始

> [!WARNING]
> **安全边界：Hearth V0.1 没有内置登录与访问口令。**
>
> 任何能访问到监听端口的设备均拥有完整控制权。请**仅在可信局域网或 Tailscale 等私有网络中使用，严禁通过端口映射、FRP、Cloudflare Tunnel 或 Tailscale Funnel 暴露到公网**。详见 [`SECURITY.md`](SECURITY.md)。

**运行环境**：V0.1 支持 **Linux（`amd64` / `arm64`）**，以非特权 `systemd --user` 用户服务运行，**无需 root**（访问口令、官方 Docker 镜像与 macOS 常驻支持见下方 [V0.2 路线图](#已知边界与-v02-路线图)）。

和你的agent直接说：

> 「按这份 Skill [HearthInstallSkill](https://) 帮我把 Hearth 装到我的 Linux 主机上，并帮我接好 MCP。」


### 方式一：一行命令安装

以**普通用户**（不要加 `sudo`）在 Linux 主机执行：

```bash
curl -fsSL https://raw.githubusercontent.com/jcstrong/hearth/main/scripts/install.sh | sh
```

脚本会下载最新正式版压缩包并校验 `sha256`，将单个二进制安装到 `~/.local/bin/hearth`，注册并启动 `systemd --user` 服务（默认监听 `0.0.0.0:7700`，数据保存在 `~/.local/share/hearth`）。

- **常用安装参数**：预览执行计划加 `| sh -s -- --dry-run`；仅下载二进制不装服务加 `--no-service`；指定版本加 `--version v0.1.0`。若国内主机直连 GitHub 较慢，可配置终端 `https_proxy` 或通过环境变量 `HEARTH_DOWNLOAD_BASE` 指定镜像前缀。

> [!IMPORTANT]
> **纯 SSH 管理、无桌面登录的 Linux 主机必看**：`systemd` 用户服务默认在最后一个 SSH 会话退出时停止，且开机不会自启。若安装末尾提示 `linger` 未开启，请执行一次：
> ```bash
> sudo loginctl enable-linger $USER
> ```

### 方式二：把 Skill 交给 AI Agent 自动安装并接入

还没装 Hearth？直接把本仓库的 [`skills/hearth/SKILL.md`](https://raw.githubusercontent.com/jcstrong/hearth/main/skills/hearth/SKILL.md) 发给你的本地 Claude Code、Cursor 或 Codex，说一句：

> 「按这份 Skill 帮我把 Hearth 装到我的 Linux 机器上并完成接入。」

Agent 会自动探测本机或跨机 SSH 环境。若尚未配置免密登录，**它绝不会在对话里向你索要服务器密码**，而是自动在本地生成密钥、写入 `~/.ssh/config` 的 `Host hearth`，并只给你一行 `ssh-copy-id` 命令在自己的终端执行；随后自动完成远程安装、服务自检与跨机 MCP 挂载。

### 方式三：从源码构建

需要 **Go 1.27+** 与 **Node.js 24+**（仅构建前端时需要，运行期无需 Node）：

```bash
git clone https://github.com/jcstrong/hearth.git
cd hearth

make web     # 构建前端静态产物（通过 embed.FS 打进二进制）
make build   # 编译单二进制至 bin/hearth

# 本机临时目录快速体验（仅监听 127.0.0.1:7700）
make run

# 或在 Linux 上正式安装为 systemd 用户服务
mkdir -p ~/.local/bin && cp bin/hearth ~/.local/bin/hearth
~/.local/bin/hearth service install
```

### 自检、移动端 PWA 与升级卸载

- **全链路自检**：运行 `~/.local/bin/hearth doctor`，一键检查通知出口、Tailscale、Docker、端口扫描、静态托管、应用健康、组件与预览、主机指标、systemd 服务与 `linger` 状态。
- **iPhone / iPad 安装 PWA**：在 Safari 打开主屏地址，点击「分享 › 添加到主屏幕」。注意浏览器标准要求 **Web Push 必须在 HTTPS 下生效**（推荐配合 Tailscale HTTPS 使用；纯局域网 HTTP 下可直接使用 Bark 通道推送）。
- **可选依赖**：Tailscale（远程 HTTPS）、Docker（容器卡片与发现）、Chrome/Chromium（供 Agent 执行 `hearth widget shoot` 无头实测卡片溢出；未装时自动退化为浏览器打开主屏时静默实测）均按需选配。
- **升级与卸载**：
  - **升级**：重新运行一次安装脚本，或替换 `~/.local/bin/hearth` 后执行 `hearth service install`（数据目录完整保留）。
  - **卸载**：若开启过 Tailscale 远程暴露，先对已暴露应用执行 `hearth app unexpose <id>`，再运行 `hearth service uninstall` 停止并移除服务单元；数据目录 `~/.local/share/hearth`、二进制与主屏自身的 `tailscale serve` 条目默认保留不误删，可按需手动清理。

## 连接并使用你的 AI Agent

安装启动后，你有三种方式把日常使用的 Coding Agent 接进来：

1. **界面一键复制（推荐）**：在浏览器打开 Hearth，进入 **设置 › 通用 ›「连接 AI Agent」**，点击「复制接入指令」粘贴给 Agent，自动完成跨机 SSH 免密与 MCP 挂载。
2. **命令行导出完整技能**：在宿主机执行 `~/.local/bin/hearth skill`，输出带当前主机地址与二进制绝对路径的完整技能说明。
3. **手动注册 stdio MCP**（以 Claude Code 为例）：
   ```bash
   # Agent 与 Hearth 在同一台 Linux 主机
   claude mcp add hearth -- ~/.local/bin/hearth mcp

   # Agent 在你的个人电脑，Hearth 在远程 Linux 主机（SSH 别名 hearth）
   claude mcp add hearth -- ssh hearth ~/.local/bin/hearth mcp
   ```

接通之后，直接在主屏右键任意卡片点击 **「让 Agent 做组件」**，或在「添加应用」面板点击 **「复制发布指令」**，也可以直接对话提需求：

> 「帮我写一个域名与 SSL 证书到期巡检小工具发布到 Hearth 上，挂一张 S 号倒计时卡片，到期前 7 天发通知提醒我。」
>
> 「给 Immich 做一张 M 号相册统计卡片放到第一排，再配一个按空格弹出的最近上传快览页。」
>
> 「把主屏换成青瓷配色，夜间切到纯黑模式。」

Hearth 在底层为 Agent 划定了四条工程护栏：
- **确定性验收闭环**：提供 `hearth agent-docs`、`hearth ui spec` 与 `task open → widget scaffold → widget set → widget shoot → task check` 五步流水线，拒绝盲猜接口与手写残缺 HTML。
- **只读与托管隔离**：宿主机指标、端口与容器全程只读探测；`tailscale serve` 仅管理 Hearth 自身创建的条目。
- **接口层密钥只写隔离**：第三方集成 API 密钥在 CLI、REST、MCP 与前端界面一律**只写不读**（仅露 `key_hint` 掩码，不进日志、快照与提示词）。注：数据库文件 `~/.local/share/hearth/hearth.db` 本身为明文存储并由 `0700` 目录权限保护，同一系统用户下的本地进程不受接口层隔离限制。
- **全量装修可回溯**：任何布局、主题、组件写入均可单步撤销或从 10 分钟自动快照一键还原。

## 已知边界与 V0.2 路线图

为了保持 V0.1 单二进制底座的干净与克制，当前版本存在以下明确边界，并已规划进 **V0.2 路线图**（完整说明见 [`docs/roadmap.md`](docs/roadmap.md)）：

- **访问口令与会话保护（V0.2 首要目标）**：V0.1 无登录鉴权，仅限可信局域网/Tailscale 私网使用；V0.2 将引入可选 PIN / 访问口令与常亮设备长效会话保护。
- **官方 Docker / Compose 镜像（V0.2）**：V0.1 仅面向 Linux 裸机 `systemd --user`；V0.2 将提供官方容器镜像与编排模板，覆盖群晖 DSM、飞牛 fnOS、威联通、Unraid 等主流 NAS 系统。
- **服务发现增强（V0.2）**：V0.1 自动发现仅只读探测 `http://` 根路径 `/`；V0.2 将补充自签名 `https://` 端口（如 Proxmox VE `8006`）回退与常见子路径识别。
- **macOS 常驻与多语言（V0.2）**：补齐面向 24h Mac mini 家庭服务器的 `launchd` 服务与原生系统指标支持，并提供英文界面（English i18n）。

## 文档索引

| 文档                                                       | 说明                                        |
| -------------------------------------------------------- | ----------------------------------------- |
| [`skills/hearth/SKILL.md`](skills/hearth/SKILL.md)       | 可直接交给 AI Agent 的跨机安装、接入、发布与组件开发技能规范       |
| [`docs/agent-and-widgets.md`](docs/agent-and-widgets.md) | BYOA 接入机制、三种组件来源、五步验收闭环与界面提示词模板总表         |
| [`docs/architecture.md`](docs/architecture.md)           | 模块分层、SQLite 存储模型、网络与通知管线及 REST / CLI 接口参考 |
| [`docs/design-system.md`](docs/design-system.md)         | Bento 视觉原则、OKLCH 令牌与纯黑夜间档、五档尺寸与四套多端独立布局   |
| [`docs/roadmap.md`](docs/roadmap.md)                     | V0.1 真实能力边界、平台客观限制与 V0.2 演进路线图            |
| [`SECURITY.md`](SECURITY.md)                             | 安全策略、部署边界、跨站防护范围、密钥落盘说明与漏洞私密报告方式          |
| [`CONTRIBUTING.md`](CONTRIBUTING.md)                     | 本地开发环境、前后端测试命令与 CI / Release 流程           |

## 参与贡献、致谢与许可证

- 欢迎阅读 [`CONTRIBUTING.md`](CONTRIBUTING.md) 了解本地构建与测试流程；遇到 Bug 或有新场景建议欢迎直接提交 Issue。
- 如发现安全隐患，请勿公开提 Issue，请按 [`SECURITY.md`](SECURITY.md) 指引通过 GitHub Security Advisories 私下报告。
- 内置精选应用图标源自 [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons)（Apache-2.0）。
- 本项目基于 [Apache-2.0](LICENSE) 许可证开源。
