# Hearth 文档目录索引

> 面向人类与 AI Agent 的官网文档入口（在线地址：`https://gethearth.pages.dev/docs/`）。每个核心功能均提供网页版（`.html`）与纯文本 Markdown 版（`.md`），Agent 可直接读取对应 `.md` 文件。

## 起步

- [快速开始](https://gethearth.pages.dev/docs/)：Linux 单二进制安装、Agent 跨机免密安装、上手四步走与升级卸载。

## 核心功能

| 专题 | 网页版 | Markdown（供 Agent 查阅） | 涵盖内容 |
|---|---|---|---|
| 应用托管与发现 | `apps.html` | `apps.md` | 静态/后端双形态托管、端口与 Docker 自动发现、数据来源归档、密钥只写不读与同源只读代理 |
| 组件与空格快览 | `widgets.html` | `widgets.md` | 主屏只读卡片与空格快览分工、`template`/`page`/`embed` 三种来源、JSON 契约、`widgetlint` 与单卡故障隔离 |
| 多端主屏与回溯 | `board.html` | `board.md` | 五档尺寸、四套设备独立布局、OKLCH 主题与纯黑夜间档、内置官方应用、500 条变更撤销与 10 份自动快照 |
| 统一通知中心 | `notifications.html` | `notifications.md` | `/api/notify` 与 Bark 兼容入口、Web Push + Bark 双出口、国内网络本地代理自愈、免打扰与幂等去重 |
| 局域网与远程访问 | `network.html` | `network.md` | 纯局域网运行、三段互不重叠端口池、双网智能路由、Tailscale LocalAPI 自动对账与托管隔离 |

## 参考与协作

- **Agent 操作与开发规范**：`agent.html` / `agent.md`（宿主机自动同步至 `~/.local/share/hearth/docs/agent.md`）
- **跨机安装 Skill**：`https://gethearth.pages.dev/skill.md`
- **安全边界与 FAQ**：`faq.html`
