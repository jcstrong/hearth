# 参与贡献（Contributing to Hearth）

感谢你对 Hearth 的关注！项目目前处于早期阶段，欢迎提交 Issue 讨论想法、反馈问题，或直接提交 Pull Request。

## 开发环境要求

- **Go** `1.27+`（纯 Go，无需 CGO）
- **Node.js** `24+`（仅用于构建与校验 `web/` 前端）

## 本地开发与校验

```bash
# 1. 安装前端依赖并构建（产物内嵌进 Go 二进制）
make web

# 2. 本地编译并启动（使用临时数据目录，默认监听 127.0.0.1:7700）
make run

# 3. 运行 Go 测试
make build && make test

# 4. 运行前端静态检查、类型检查、lint、构建与测试打包
make check-web

# 5. 运行前端单元测试
node --test bin/tests/web.test.mjs
```

如果只需要调试前端界面且没有启动后端，可以使用 Vite mock 模式：

```bash
cd web && npm run dev:mock
```

## 持续集成与发版

推送到 GitHub 后，CI（[`.github/workflows/ci.yml`](.github/workflows/ci.yml)）会在 Linux 上自动运行前端静态检查（`make check-web`）、前端测试与 Go 测试，另加 `gofmt`、`make vet`、`install.sh` 的语法检查与 dry run、linux/arm64 交叉编译；`main` 的每次推送和每个 Pull Request 都会运行。

发版只需推送一个版本 tag（`v` 加三段版本号，如 `v0.1.0`）：

```bash
git tag v0.1.0
git push origin v0.1.0
```

[`.github/workflows/release.yml`](.github/workflows/release.yml) 会先跑完整 CI，再执行 `make dist`，把 `hearth-linux-amd64.tar.gz`、`hearth-linux-arm64.tar.gz` 及各自的 `.sha256` 作为附件创建 GitHub Release（tag 名含 `-rc`、`-beta` 或 `-alpha` 时标记为 Pre-release）。发布后可在 Release 页面补充说明。

## 提交规范建议

- 提交 PR 前请确保 `make test`、`make check-web` 与 `node --test bin/tests/web.test.mjs` 全部通过。
- 涉及接口、视觉规范、Agent 提示词或路线图变更时，请同步更新 `docs/` 与 `skills/hearth/SKILL.md` 下对应文档。
- 请勿在测试数据、文档或截图中包含真实内网 IP、域名、个人设备名或密钥信息。
