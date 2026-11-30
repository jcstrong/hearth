# web/dist

前端构建产物目录，由 Vite 输出到 `dist/app/`（`make web`），再经 `web/embed.go` 嵌进二进制。

本文件只用来保证 `go:embed all:dist` 在前端尚未构建时也能编译。`dist/app/` 不存在时，`hearth serve` 会返回一张「前端尚未构建，运行 make web」的说明页。
