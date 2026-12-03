# Hearth Agent 开发与 MCP 规范

> 修订：2026-11-26 · **仅记录已拍板的 Agent 与 MCP 原则。**
> Agent 工作流的权威来源是 `hearth agent-docs` 与 `app_context` 提示词（代码里），本文只写原则。已实现工具现状见 `docs/架构与接口基线.md` §2，未拍板的组件架构与工具演进见 `docs/路线图与下一阶段计划.md`。

## 核心原则

1. **分工定位**：
   - 用户提出想法，agent 负责制作网页 App，或为已有 App 制作小组件与预览；
   - 绑定检查、端口管理、远程暴露、通知投递、地址回填、结构化错误等确定性流程由 Hearth 后端完成，降低 agent 的 token 开销与出错率。
2. **上下文与组件/预览能力**：
   - 通过应用上下文（「复制给 agent 的提示词」）与 MCP，支持 agent 为**已有 App（含第三方/发现型服务）**制作样式美观合理的组件与可点击交互的预览弹窗，并响应「美化统一 Hearth 视觉效果」等指令。
3. **写入即时生效与变更快照**：
   - agent 的全部写入直接生效，不需要用户弹窗确认；
   - 装修类写入（布局、主题、配色、外观、元信息、设置）须留变更记录并支持一键还原；变更记录在 V1 升级为自动快照与预览。
4. **受控主题边界**：
   - agent 可在受控参数范围内修改主题（配色方案、中性色、卡片形态、圆角、间距、亮暗模式）并新增配色方案与中性色（由服务端校验范围与对比度）；
   - 不开放主屏主题的自定义 CSS（组件页自带样式不受此限）；图标风格（`icons`）、桌面流向（`flow`）与横向行数（`band_rows`）仅用户可改。
5. **集成与只读代理 / 托管预览边界**：
   - 外部 API 地址、鉴权方式与密钥由服务端统一托管；密钥仅存于服务端密文表（`app_integration_secrets`），**只写不读**，不落日志、不进变更快照与提示词（仅露 `key_hint`），**也不得把密钥硬编码进 HTML/URL**；Agent 在已知密钥时可通过 `app_add_link` / `app_set_meta`（及对应 CLI）直接填入或更新密钥，但**严禁 Agent 清除或删除已有密钥（`param_not_agent_writable`）**；
   - Agent 需要核对上游接口字段时调用只读 MCP 工具 `app_api_get`（或 `hearth app api`）；Hearth 托管组件与自定义预览页直接请求同源只读代理 `GET /api/apps/<id>/integrations/<name>/proxy/<path>`；
   - 对无法直接 iframe 嵌入的需要登录应用，agent 可用 `widget_set` 传入 `as_preview: true`（`source=page`、`hosting=hearth`，`sizes` 可为空）托管自定义交互预览页于 `/w/<app_id>/<name>` 并自动绑定 `preview_url`；
   - 组件支持已有页面区域裁剪（A）、结构化模板（B）与受控自由页（C），其中 B 与 C 由 agent 按用户需求选择，Hearth 提供能力、画布与校验约束，并在新建 App/链接命中已有端口或地址时代码级拦截，禁止为挂组件新建假 App；组件登记统一走 `widget_set` / `widget_remove` / `widget_clear_crop`（`app_set_meta` 不再声明组件），Hearth 托管页登记时跑静态 lint（只警告不拦截）并向 `app_context` 回传实测溢出反馈。
6. **只读优先与密钥保护**：
   - 不擅动用户存量的 `tailscale serve` 等已有配置；
   - 任何密钥与 token 不落日志、不进提示词输出，日常仅显示前 4 位指纹。
7. **上屏规则**：
   - agent 发布的 App 自动出现在主屏上；
   - 自动发现的存量服务只进入「添加应用」面板，不自动上主屏。
