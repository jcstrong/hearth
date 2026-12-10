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

## 核心功能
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

和你的 Agent 直接说：

> 「按这份 Skill [HearthInstallSkill](https://gethearth.pages.dev/skill.md) 帮我把 Hearth 装到我的 Linux 主机上，并帮我接好 MCP。」

**运行环境**：V0.1 支持 **Linux（`amd64` / `arm64`）**，以非特权 `systemd --user` 用户服务运行，**无需 root**（访问口令、官方 Docker 镜像与 macOS 常驻支持见下方 [V0.2 路线图](#已知边界与-v02-路线图)）。

### 上手体验指南

装好后，在浏览器打开 `http://<你的主机IP>:7700`，按下面 4 步就能把 Hearth 的核心功能跑通一遍：

#### 1. 收拢本机服务，摆好第一屏
安装后会自动扫描本机运行的服务与 Docker 容器。点开 **「添加应用 / 发现」**，把平时常用的服务一键收进主屏；

#### 2. 让 Agent 给服务做实时卡片和空格预览
不想只看静态图标？直接在主屏**右键任意服务 ›「让 Agent 做组件」**，或者直接跟你的 Agent 对话：
> 「用Hearth给 Immich 做一张 s 号相册统计卡片放到第一排，再配一个画廊视图样式的预览页展示近期上传的优选照片」
>
> 「为Hearth上的plex做一个L号组件，展示最近添加列表中的前几个媒体的名称，每一个媒体占一行，宽度适中，带白色半透明蒙版的海报背景，发挥你的创意做到和hearth面板协调」
> 
> 「为Hearth上的plex做一个预览页面，复用当前L号组件，区别是预览可上下滑动、每个条目可点击后继续播放。」
>

做完后，**桌面端选中卡片按空格键、手机/平板长按**，就能直接弹出快速预览页。不用担心 AI 把排版改花——内置规范和渲染检查会自动兜底，改得不满意随时可以单步撤销，或从自动保留的历史快照一键回退。

#### 3. 发布你的第一个 Vibe Coding 小网站
平时让 AI 写的小工具不用再丢在临时端口里了。在 **「添加应用」** 里点 **「复制发布指令」**，或直接对 Agent 提需求：
> 「帮我写一个域名与 SSL 证书到期巡检网站发布到 Hearth，挂一张 S 号倒计时卡片，到期前 7 天给我发通知。」
>
> 「用 `openlist` cli 帮我做一个网页并托管到 Hearth，根据实际功能和我讨论一轮需求」
> 
> 「使用Hearth给我做一个磁盘空间监控应用，并添加通知功能可用空间低于20G时提醒」

Agent 会自动完成打包托管并摆上主屏，同时把用到的 CLI / API 来源和端口记录在应用设置页里，以后想接着改功能，不用再翻旧聊天记录。

#### 4. 接上手机通知与远程访问，在手机上打开即用
- **手机端装成 App（PWA）**：在 iPhone / iPad 的 Safari 打开主屏地址，点击 **「分享 › 添加到主屏幕」**，即可全屏使用（iPhone 横屏放桌面支架时会自动隐藏顶栏）。
- **开启远程访问与通知**：纯局域网下可直接填 **Bark** 接收手机推送；如果宿主机装了 **Tailscale**，开启远程访问后主屏和托管网站会自动拿到 `https://` 地址，也能直接启用浏览器 **Web Push** 推送。所有网站的提醒都会汇总到主屏的通知中心，随时可以一键静音或设置免打扰时段。

<details>
<summary><b>进阶：手动接入 Agent、环境自检、可选依赖与升级卸载</b></summary>

- **手动接入 AI Agent**（如果没用开头的自动安装 Skill）：
  1. **界面一键复制（推荐）**：进入 **设置 › 通用 ›「连接 AI Agent」**，复制接入指令发给 Agent；
  2. **命令行导出技能**：在宿主机运行 `~/.local/bin/hearth skill`；
  3. **手动注册 MCP**（以 Claude Code 为例）：
     ```bash
     # 本机同机运行
     claude mcp add hearth -- ~/.local/bin/hearth mcp

     # 本地电脑连接远程 Linux 主机（SSH 别名 hearth）
     claude mcp add hearth -- ssh hearth ~/.local/bin/hearth mcp
     ```
- **一键自检**：运行 `~/.local/bin/hearth doctor`，检查通知、Tailscale、Docker、端口扫描、服务与 `linger` 状态。
- **可选依赖**：Tailscale（远程 HTTPS）、Docker（容器监控与发现）、Chrome/Chromium（供 Agent 做无头渲染检查，未装时自动退化为浏览器打开主屏时静默检查），均按需选配。
- **密钥说明**：第三方服务的 API 密钥在前端、CLI、MCP 与日志中只写不读；本地数据库 `~/.local/share/hearth/hearth.db` 由 `0700` 目录权限保护。
- **升级与卸载**：
  - **升级**：重新运行安装脚本，或替换 `~/.local/bin/hearth` 后执行 `hearth service install`（保留全部数据）。
  - **卸载**：若开启过远程访问，先对对应应用执行 `hearth app unexpose <id>`，再运行 `~/.local/bin/hearth service uninstall`；数据目录 `~/.local/share/hearth` 与二进制默认保留，按需手动清理。

</details>


## 已知边界与 V0.2 路线图

为了保持 V0.1 单二进制底座的干净与克制，当前版本存在以下明确边界，并已规划进 **V0.2 路线图**（完整说明见 [`docs/roadmap.md`](docs/roadmap.md)）：

> [!WARNING]
> **安全边界：Hearth V0.1 没有内置登录与访问口令。**
>
> 任何能访问到监听端口的设备均拥有完整控制权。请**仅在可信局域网或 Tailscale 等私有网络中使用，严禁通过端口映射、FRP、Cloudflare Tunnel 或 Tailscale Funnel 暴露到公网**。详见 [`SECURITY.md`](SECURITY.md)。


- **macOS 常驻与多语言（V0.2）**：补齐面向 24h Mac mini 家庭服务器的 `launchd` 服务与原生系统指标支持，并提供英文界面（English i18n）。
- **官方 Docker / Compose 镜像（V0.2）**：V0.1 仅面向 Linux 裸机 `systemd --user`；V0.2 将提供官方容器镜像与编排模板，覆盖群晖 DSM、飞牛 fnOS、威联通、Unraid 等主流 NAS 系统。
- **访问口令与会话保护（V0.2 首要目标）**：V0.1 无登录鉴权，仅限可信局域网/Tailscale 私网使用；V0.2 将引入可选 PIN / 访问口令与常亮设备长效会话保护。
- **服务发现增强（V0.2）**：V0.1 自动发现仅只读探测 `http://` 根路径 `/`；V0.2 将补充自签名 `https://` 端口（如 Proxmox VE `8006`）回退与常见子路径识别。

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



> [!IMPORTANT]
> **纯 SSH 管理、无桌面登录的 Linux 主机必看**：`systemd` 用户服务默认在最后一个 SSH 会话退出时停止，且开机不会自启。若安装末尾提示 `linger` 未开启，请执行一次：
> ```bash
> sudo loginctl enable-linger $USER
> ```

## 参与贡献、致谢与许可证

- 欢迎阅读 [`CONTRIBUTING.md`](CONTRIBUTING.md) 了解本地构建与测试流程；遇到 Bug 或有新场景建议欢迎直接提交 Issue。
- 如发现安全隐患，请勿公开提 Issue，请按 [`SECURITY.md`](SECURITY.md) 指引通过 GitHub Security Advisories 私下报告。
- 内置精选应用图标源自 [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons)（Apache-2.0）。
- 本项目基于 [Apache-2.0](LICENSE) 许可证开源。
