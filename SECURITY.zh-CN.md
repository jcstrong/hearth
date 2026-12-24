<p><a href="SECURITY.md">English</a> · <b>简体中文</b></p>

# 安全策略（Security Policy）

## 支持版本

仅最新发布的正式版（Latest Release）接收安全修复；`main` 分支开发态提交与历史旧版本不提供单独安全维护。

## 部署边界（V0.1）

**Hearth V0.1 不包含用户登录系统或访问口令。**

- 请**仅**在回环地址（`127.0.0.1`）、你完全信任的家庭/私人局域网（LAN）或私有 Tailscale tailnet 中运行 Hearth。
- **严禁将 Hearth 主端口或其反向代理的应用端口直接暴露到公网**（包括但不限于路由器公网端口映射、FRP、Cloudflare Tunnel 或 Tailscale Funnel）。
- `hearth serve` 直接运行时默认仅监听 `127.0.0.1:7700`；当绑定到 `0.0.0.0:7700`（包括使用 `install.sh` 或 `hearth service install` 安装为服务时的默认配置）后，同一局域网内的任何设备均可访问 Hearth 及其托管的应用。
- 当前版本无任何身份鉴权：任何能够访问该端口的设备均拥有对 Hearth 的完整读写控制权——包括发布与替换托管页面、移除应用、修改系统设置、读取通知历史以及调用外部集成的只读代理。「可信局域网」意味着你信任该网段内的每一台设备。

当通过 `hearth service install` 安装运行时，生成的 `systemd --user` 服务单元默认启用 `NoNewPrivileges=yes`、`PrivateTmp=yes` 与 `ProtectSystem=strict` 沙箱限制，除数据目录外无法向系统其他路径写入。

## 跨站请求防护（CSRF）与覆盖范围

- **浏览器同源写保护**：来自浏览器的所有写请求（`POST`、`PUT`、`PATCH`、`DELETE`）必须同时满足同源校验（`Sec-Fetch-Site` 为 `same-origin` / `none`，或 `Origin` 与当前目标主机一致）且请求体为 `application/json`，否则直接拒绝（`403` 或 `415`），防止外部恶意网页借访问者浏览器篡改局域网内的 Hearth。
- **令牌鉴权豁免路由**：`/bark/*`、`POST /api/notify` 与 `POST /api/apps/{id}/widgets/refresh` 因自身强制校验应用的 `notify_key`（Bearer Token 或路径密钥），豁免上述浏览器同源头检查。
- **未覆盖范围**：当前未锁死 HTTP `Host` 请求头，因此不防御针对浏览器的 DNS Rebinding 攻击；同时不防御能够直接连接监听端口的任何非浏览器客户端（如局域网内其他主机的脚本或 `curl`）。

## 密钥存储与隔离边界

- **接口层只写不读**：第三方数据集成的 API Key 保存在本地 SQLite 数据库独立表（`app_integration_secrets`）中，绝不写入运行日志、装修变更快照或提供给 AI Agent 的提示词上下文；CLI、REST、MCP 与 Web 界面一律只写不读，仅返回尾部掩码 `key_hint`。应用的通知密钥（`notify_key`）在日志与界面中同样脱敏展示。
- **落盘明文说明**：「只写不读」描述的是 Hearth 各对外接口的返回边界。底层数据库文件 `<数据目录>/hearth.db` **未做落盘加密**：外部集成密钥、应用通知密钥、Bark 设备密钥以及 Web Push VAPID 私钥均以明文保存在该 SQLite 文件中。数据目录在创建时默认设为 `0700` 权限；任何能读取该数据库文件、或能以同一 Linux 系统用户身份执行命令的进程（包括宿主机同用户下的 Agent Shell）均可读取其中的内容。

## 发行产物校验

- 每次 GitHub Release 发布均包含 `hearth-linux-amd64.tar.gz`、`hearth-linux-arm64.tar.gz` 及对应的 `.sha256` 校验文件。压缩包目前未附带独立公钥签名，且校验文件来自同一 Release，因此 `.sha256` 用于防止下载传输损坏，不防御针对发布源本身的篡改。

## 报告安全漏洞

如果你在 Hearth 中发现了安全漏洞，**请勿提交公开的 GitHub Issue**。

请通过 `jcstrong/hearth` 仓库的 [GitHub Security Advisories](https://github.com/jcstrong/hearth/security/advisories/new) 私密提交报告，并附上：

- 漏洞原理描述与潜在影响范围
- 复现步骤或最小验证代码（PoC）
- 如有修复建议也欢迎一并提供

我们会在收到报告后第一时间确认，并在公开披露前完成修复。
