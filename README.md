<div align="center">

<img src="web/public/icon-512.png" width="112" alt="Hearth" />

# Hearth

**把自建服务和 AI 写的小工具，收进同一块常亮主屏。**

面向 NAS、Homelab 与迷你主机的开源个人主屏与运行底座。

![License](https://img.shields.io/badge/License-Apache--2.0-211F1C) ![平台](https://img.shields.io/badge/%E5%B9%B3%E5%8F%B0-Linux%20%C2%B7%20%E5%8D%95%E4%BA%8C%E8%BF%9B%E5%88%B6-D9581A) ![网络](https://img.shields.io/badge/%E7%BD%91%E7%BB%9C-%E5%B1%80%E5%9F%9F%E7%BD%91%20%2F%20Tailscale-B7791F)

<!-- 截图位 ①：主图，桌面主屏（亮色）。把图放到 docs/images/ 后，删掉下一行开头的注释符即可显示 -->
<!-- <img src="docs/images/home-desktop.png" alt="Hearth 桌面主屏" /> -->

</div>

---

家里那台 24 小时开机的机器上，服务越装越多——Jellyfin、Immich、qBittorrent、Home Assistant，还有你让 AI 隔三差五写出来的小网页。它们的入口散落在书签、便签和聊天记录里，通知也各发各的。

**Hearth 把它们收到一块主屏上：** 整个项目编译成单个二进制文件，内嵌 SQLite 与前端界面，没有外部运行时依赖。局域网打开即用，配了 Tailscale 也能从外面连回来。

## 核心体验

- **🧱 一块主屏，收住所有服务**
  自动只读扫描本机端口与 Docker 容器，发现的服务进「添加应用」面板，上不上屏由你决定。图标与 S / M / L / XL 多尺寸卡片混排在同一张网格上，拖拽编辑、自动排布，同一个应用也可以放多份。
- **📱 桌面、iPad、iPhone 各有专属布局**
  按「触屏 + 方向 + 屏幕短边」自动切换四份独立布局：iPad 横屏沿用桌面布局、竖屏排成 8 列；iPhone 竖屏 4 列、横屏 8 列横向滑动且不占顶栏。安装成 PWA 后，把旧 iPad 设成「自动锁定：永不」就能挂墙常亮。
- **🤖 让你的 AI Agent 替你装修与挂组件**
  通过 `hearth mcp`（stdio）把你手头的 Agent（如 Claude Code）接进来，说句话就能发布小网页、调整主题、排布卡片，或给已有服务挂小组件（支持框选网页区域、结构化模板与自由组件页）。Hearth **不内置 LLM**，端口绑定、托管、地址回填、通知投递等确定性流程全部由代码包办。
- **↩️ 改坏了，一键回去**
  你和 Agent 的每一次改动都会记入变更记录，支持单步撤销；主屏停稳 5 分钟后自动保存快照（最多 10 份），还原前可先预览，不会把主屏改乱后无路可退。
- **🔔 统一通知中心**
  所有脚本与网页往同一个 `/api/notify` 发消息（也兼容 Bark 请求格式）。免打扰（支持多时段）、按应用静音与历史记录统一管理，再经 PWA Web Push 与 Bark 双出口送达。
- **🌐 局域网即用，Tailscale 自动打通远程**
  没有 Tailscale 就在局域网内使用；接上 Tailscale 后，Hearth 连同它上面托管的网页一起获得远程 HTTPS 访问地址，且只管理自己创建的条目，不擅动你原有的系统配置。
- **📊 开箱内置应用与克制外观**
  内置「机器状态」与「容器」官方应用。界面采用现代 Bento 网格，不做毛玻璃也不铺大面积色块，提供亮、暗与纯黑夜间三档模式，内置纸墨、青瓷、群青、暮紫四套配色，也支持按 OKLCH 微调并由服务端校验对比度。

<!-- 截图位 ②：多端一览。四张图放到 docs/images/ 后，从下一行「## 界面一览」起整段放开即可显示
## 界面一览

<table>
  <tr>
    <td width="50%"><img src="docs/images/ipad-landscape.png" alt="iPad 横屏" /></td>
    <td width="50%"><img src="docs/images/iphone-landscape.png" alt="iPhone 横屏" /></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/images/iphone-portrait.png" alt="iPhone 竖屏" /></td>
    <td width="50%"><img src="docs/images/home-night.png" alt="桌面夜间" /></td>
  </tr>
</table>
-->

## 快速开始

### 推荐：把 Skill 交给你的 AI Agent 自动安装并接入

还没安装 Hearth？直接把本仓库的 [`skills/hearth/SKILL.md`](skills/hearth/SKILL.md) 交给 Claude Code、Cursor、Codex 等 AI Agent，说一句：

> 「按这份 Skill 帮我把 Hearth 装到我的机器上并接入。」

Agent 会自动检测本机或跨机环境；如果是跨机部署，会静默探测 SSH 并在**绝不索要服务器密码**的前提下引导你完成一次 `ssh-copy-id`，随后自动安装启动 Hearth 并挂载 MCP。

### 从源码构建

需要 **Go 1.27+** 与 **Node.js 24+**（仅构建前端需要，运行时无需 Node）。

```bash
git clone https://github.com/jcstrong/hearth.git
cd hearth

make web     # 构建前端资源（将内嵌进 Go 二进制）
make run     # 编译并以临时数据目录启动，浏览器打开 http://127.0.0.1:7700
```

`make run` 默认只监听本机并使用临时目录，适合先体验。正式在局域网中使用：

```bash
make build
./bin/hearth serve --listen 0.0.0.0:7700
```

在 Linux 上，你可以用一条命令将其安装并启用为 systemd 用户服务（默认监听 `0.0.0.0:7700`，数据保存在 `~/.local/share/hearth`）：

```bash
./bin/hearth service install
```

运行 `./bin/hearth doctor` 可一键自检通知出口、Tailscale、Docker、端口扫描、静态托管与应用健康。在 iPhone 或 iPad 上使用 Safari「添加到主屏幕」即可安装为 PWA；若需 Web Push 推送，请通过 HTTPS（例如经 Tailscale）访问。

> [!TIP]
> 仓库已包含 Linux 一行安装脚本 [`scripts/install.sh`](scripts/install.sh)，待正式 Release 发布后即可直接使用；在此之前请先通过上方源码方式构建。

> [!WARNING]
> **安全边界：Hearth V1 目前没有内置登录与访问口令。**
>
> 请仅在可信局域网或 Tailscale 等私有网络中使用，**切勿将端口直接暴露到公网**。详见 [`SECURITY.md`](SECURITY.md)。

## 连接你的 AI Agent

Hearth 从第一天起就围绕「让 Agent 顺手使用」而设计。安装启动后，可以在 **设置 › 通用 ›「连接 AI Agent」** 一键复制接入指令发给 Agent 自动配置，也可以运行 `hearth skill` 输出完整 [`skills/hearth/SKILL.md`](skills/hearth/SKILL.md) 与当前宿主机信息，或直接手动挂载 MCP：

```bash
claude mcp add hearth -- hearth mcp
```

之后直接在对话里提需求：

> 「帮我做一个 SSL 证书到期提醒页面，发布到 Hearth 上。」
>
> 「给 NAS 挂一张磁盘用量卡，放到 Jellyfin 前面。」
>
> 「把主屏换成青瓷配色，圆角调大一点。」

Hearth 为 Agent 守住四条边界：
- **规则一次说清**：`hearth agent-docs` 与 `hearth ui spec` 提供完整约定与尺寸范围，减少试错。
- **只读优先**：端口、Docker 与系统指标只读探测，仅管理 Hearth 自己创建的托管条目。
- **密钥隔离**：外部集成密钥保存在服务端隔离存储中，只写不读，不落日志、不进变更快照与提示词。
- **改动可回溯**：每次写入生成一条变更记录，支持随时撤销或回滚快照。

## 文档

| 文档 | 内容 |
|---|---|
| [`产品规格`](docs/产品规格.md) | 产品定位、已拍板的设计决策与 V1 边界 |
| [`视觉与交互规范`](docs/视觉与交互规范.md) | 设计方向、主题配色与核心交互 |
| [`Agent 开发与 MCP 规范`](docs/Agent%20开发与%20MCP%20规范.md) | Agent 的分工、写入权限与安全边界 |
| [`架构与接口基线`](docs/架构与接口基线.md) | 系统架构与当前已落地的接口/代码现状 |
| [`路线图与下一阶段计划`](docs/路线图与下一阶段计划.md) | 未拍板事项与待决策池（当前为空） |

## 参与贡献、致谢与许可证

- 欢迎阅读 [`CONTRIBUTING.md`](CONTRIBUTING.md) 了解本地测试与提交方式；发现问题或有功能建议请直接开 Issue。
- 安全漏洞请勿公开提交 Issue，请按 [`SECURITY.md`](SECURITY.md) 的说明私下报告。
- 应用图标源自 [homarr-labs/dashboard-icons](https://github.com/homarr-labs/dashboard-icons)（Apache-2.0），内置了其中 200 多枚精选图标。
- 本项目基于 [Apache-2.0](LICENSE) 协议开源。
