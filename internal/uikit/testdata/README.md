# uikit 测试向量

Go 测试用 `go:embed` 读取本目录的 JSON，TS 测试（B4 起）读取同一批 `pack/*.json`。向量由真实浏览器或手算得出，不由被测代码生成。

| 文件 | 来源 | 用途 |
|---|---|---|
| `tokens.json` | `probe.html?what=tokens`：iframe 载入 `docs/design/sandbox.html`，读取计算后的颜色 | 4 配色 × 4 中性色（auto / warm / pure / cool）× 3 卡片 × 3 模式（亮 / 暗 / 夜间）= 144 组，逐 token 对照 `Tokens` |
| `pack/vertical-random.json` | `probe.html?what=pack`：固定种子随机顺序放进 `grid-auto-flow: row dense` 的网格读取位置 | 12 列、4 列（手机）各 20 组纵向装箱 |
| `pack/pack.json` | 手算（`docs/design/uikit-spec.md` §3.6 的 V1–V3，加分带、回填、宽度夹紧等补充用例） | 装箱 |
| `pack/insert.json` | 手算（`docs/design/uikit-spec.md` §3.6 的 V4，加分带、手机、移动已有块等补充用例） | `InsertIndexAt` |

## 重新生成

生成数据不算运行测试。需要 macOS 上的 Chrome 与 `python3`，在仓库根目录执行：

```
internal/uikit/testdata/gen.sh
```

脚本做的事（也可以手动分步执行）：

1. `python3 -m http.server 8765 --bind 127.0.0.1` 托管仓库根目录。
2. 用 headless Chrome 打开探针，`--virtual-time-budget=10000 --dump-dom` 把结果页输出到文件。关闭图片加载（`--blink-settings=imagesEnabled=false`），避免沙盒去拉 jsDelivr 的图标。
3. `python3 -I extract.py <dump.html> <out.json>` 取出 `<pre id="out">` 里的 JSON，格式化后写入。

环境变量：`CHROME` 指定 Chrome 路径，`PORT` 指定端口。开发机设了 `http_proxy` 时，本地地址在 `NO_PROXY` 内，脚本无需额外处理。

`pack/pack.json` 与 `pack/insert.json` 是手工维护的文件，不会被脚本覆盖。改算法时先改 `docs/design/uikit-spec.md` §3.6，再同步这两个文件。

## 向量格式

`tokens.json`：

```json
{"cases": [{"scheme": "ink", "neutral": "auto", "card": "tonal", "mode": "light",
            "tokens": {"canvas": "#ECE9E5", "line": "transparent", "shadow": "none", "...": "..."}}]}
```

- 颜色按 `docs/design/uikit-spec.md` §3.7 的输出格式：`#RRGGBB`（大写）、`rgba(r, g, b, a)`、`transparent`；阴影保持原串结构。
- 向量里没有 `scrim`、`r`、`gap`（沙盒里没有对应的探针），Go 单测单独断言。
- 每个通道允许 ±1 的误差，透明度必须相等。

`pack/*.json`：

```json
{"type": "pack", "cases": [{"name": "…", "grid": {"cols": 12, "band_rows": 6}, "phone": false,
                            "items": [{"key": "app:a", "kind": "app", "app_id": "a", "size": "xl"}],
                            "expect": [{"key": "app:a", "x": 0, "y": 0, "w": 8, "h": 4}]}]}
{"type": "insert", "cases": [{"name": "…", "grid": {…}, "phone": false, "items": [...],
                              "moving": "app:x", "x": 4, "y": 0, "expect_index": 1}]}
```

- `type` 区分两类用例：`pack` 比较 `Pack` 的输出（`expect`，与输入同序），`insert` 比较 `InsertIndexAt` 的返回值（`expect_index`）。
- `moving` 不在 `items` 里时表示从资源库新放入的块。
- `band_rows` 为 0 表示纵向（不分带）。
- 用例名以 `V1-` / `V2-` / `V3-` / `V4-` 开头的是 `docs/design/uikit-spec.md` §3.6 的原样用例，Go 测试会检查它们没有丢失；`random-` 开头的来自探针。
- TS 测试按同样的格式读取这批文件；子格细化（落在块后半部分插到它后面）只在前端实现，不在向量里。
