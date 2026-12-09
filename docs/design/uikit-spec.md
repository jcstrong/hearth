# 装箱算法、OKLCH Token 公式与布局基准

> 本文件记录 `internal/uikit` 与 `web/src/grid` 共享的确定性布局装箱算法、OKLCH 色彩换算公式及状态基准，配套视觉沙盒为 [`sandbox.html`](sandbox.html)，自动化校验向量位于 `internal/uikit/testdata/`。

### 3.6 装箱算法（Go 与 TypeScript 等价实现）

卡片尺寸共五档：`icon`（1×1）、`s`（2×2）、`m`（4×2）、`l`（4×4）、`xl`（8×4）；手机布局下 `xl` 按 `l` 计算。

四套独立布局的网格定义：
- `desktop-horizontal`：12 列 × 自适应 4–8 行分带（`band_rows=0` 时默认按视口高度在 6 / 4 行中取可容纳的最大值，若已有固定卡片落在第 7–8 行且视口允许则保底扩展至 8 行；也可由用户手动锁定 `4`–`8` 行）
- `desktop-vertical`：桌面端 12 列纵向；平板竖屏复用该布局并按 8 列装箱（`xl` 恰好占满 8 格一行）
- `phone-vertical`：4 列纵向
- `phone-horizontal`：8 列 × 4 行分带横向滑动

两阶段装箱（`Pack`）：若条目带有合法且不越界碰撞的 2D `(x, y)` 格点坐标，优先按该坐标落位；未指定坐标或因视口变窄/减行临时溢出的条目，按以下顺序回填算法非破坏性流入最早的可用空位（与 CSS `grid-auto-flow: row dense` 一致）：

```text
Pack(items, cols, bandRows, phone):
  occupied = 空集合，元素为 (band, x, y)
  先落放带有效固定坐标的条目并记入 occupied；
  再对其余 item（按列表顺序）:
    (w, h) = Dims(item.size, phone); w = min(w, cols)
    for band = 0, 1, 2, …:
      for y = 0; bandRows == 0 或 y + h ≤ bandRows; y++:
        for x = 0; x + w ≤ cols; x++:
          if 矩形 (band, x..x+w-1, y..y+h-1) 的格子均不在 occupied:
            放置；将该矩形格子加入 occupied；继续下一个 item
      （bandRows 为 0 时只有 band 0，y 无上限，必然可放下）
  屏幕坐标：X = band × cols + x，Y = y
```

顺序插入点计算（`InsertIndexAt`）：

```text
InsertIndexAt(items, moving, X, Y):
  rest = items 去掉 moving；P = Pack(rest)
  若有放置 p 覆盖 (X, Y)：返回 p 在 rest 中的下标（插到它前面）
  否则：将 (X, Y) 换算为 (band, y, x)，找出所有起点按字典序小于它的放置，
        返回其中在 rest 里的最大下标 + 1；若无则返回 0
```

标准测试向量（收录于 `internal/uikit/testdata/pack/`，前后端共用）：

- **V1 分带**：桌面横向，`cols=12, band_rows=6`，顺序为 `A:xl, B:m, C:m, D..K:icon×8, L:l, M:icon, N:icon`。

| 块 | A | B | C | D | E | F | G | H | I | J | K | L | M | N |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| X,Y | 0,0 | 8,0 | 8,2 | 0,4 | 1,4 | 2,4 | 3,4 | 4,4 | 5,4 | 6,4 | 7,4 | 12,0 | 8,4 | 9,4 |

（L 在第 0 带无连续 4 行空位，进入第 1 带；M、N 回填第 0 带第 4 行空位。）

- **V2 纵向**：同一顺序，`cols=12, band_rows=0`。A 到 K 与 V1 相同；L 为 `(8,4)`，M 为 `(0,5)`，N 为 `(1,5)`。
- **V3 手机**：`cols=4`，顺序为 `A:xl, B:m, D:icon, E:icon, C:s, F:icon`。结果：A `(0,0)` 4×4、B `(0,4)`、D `(0,6)`、E `(1,6)`、C `(2,6)` 2×2、F `(0,7)`。
- **V4 插入点**：纵向 `cols=12`，顺序为 `A:m, B:icon`，移入新块 X：
  - 落点 `(4,0)` → `1`（落在 B 上，插在 B 前）
  - 落点 `(5,0)`、`(10,3)`、`(2,5)` → `2`（末尾）
  - 落点 `(0,1)` → `0`（落在 A 上，插在 A 前）

### 3.7 OKLCH Token 公式

记号：中性色 `{hue: nh, chroma: nc}`；强调色 `{h, c, cd, l, ld}`，其中 `cd` 为暗色彩度，缺省时同 `c`。

| Token | 亮色（`light`） | 暗色（`dark`） | 夜间（`night`） |
|---|---|---|---|
| `canvas` | `oklch(0.955 nc nh)` | `oklch(0.175 nc nh)` | `oklch(0 0 0)` |
| `card` | `oklch(1 0 0)` | `oklch(0.228 nc nh)` | `oklch(0.16 nc nh)` |
| `card-2` | `oklch(0.968 nc nh)` | `oklch(0.265 nc nh)` | `oklch(0.21 nc nh)` |
| `menu` | `oklch(1 0 0)` | `oklch(0.275 nc nh)` | `oklch(0.22 nc nh)` |
| `line` | `oklch(0.25 2nc nh / 0.08)` | `oklch(1 0 0 / 0.07)` | 同暗色 |
| `line-2` | `oklch(0.25 2nc nh / 0.15)` | `oklch(1 0 0 / 0.13)` | 同暗色 |
| `track` | `oklch(0.92 nc nh)` | 同 `card-2` | 同 `card-2` |
| `t1` / `t2` / `t3` | `oklch(0.24 1.2nc nh)` / `oklch(0.48 nc nh)` / `oklch(0.60 nc nh)` | `oklch(0.95 nc nh)` / `oklch(0.74 nc nh)` / `oklch(0.60 nc nh)` | `oklch(0.92 nc nh)` / `oklch(0.72 nc nh)` / `oklch(0.60 nc nh)` |
| `accent` | `oklch(l c h)` | `oklch(ld cd h)` | 同暗色 |
| `accent-soft` | `accent` 加 `/ 0.12` | `accent` 加 `/ 0.16` | 同暗色 |
| `on-accent` | `oklch(0.99 0 0)` | `oklch(0.18 nc nh)` | 同暗色 |
| `plate` | `oklch(0.955 nc nh)` | `oklch(0.93 nc nh)` | 同暗色 |
| `shadow` | `0 1px 2px oklch(0.2 0.02 nh / 0.05), 0 8px 24px -12px oklch(0.2 0.02 nh / 0.14)` | `none` | `none` |
| `shadow-lift` | `0 2px 4px oklch(0.2 0.02 nh / 0.06), 0 24px 48px -16px oklch(0.2 0.02 nh / 0.30)` | `0 24px 48px -12px oklch(0 0 0 / 0.6)` | 同暗色 |
| `ok` / `warn` / `warn-dot` / `bad` / `exited` | `#21914E` / `#9D6300` / `#E5A323` / `#D03833` / `#9A2925` | `#65C281` / `#EFB146` / `#EFB146` / `#F26A5F` / `#CE5249` | 同暗色 |
| `scrim` | `rgba(0, 0, 0, 0.45)` | 同左 | `rgba(0, 0, 0, 0.70)` |
| `r` / `gap` | `{radius}px` / `{gap}px` | 同左 | 同左 |

夜间模式（`mode=night`）为手动档位，画布采用 `#000000` 纯黑（面向 OLED 常亮场景）；`mode=system` 仅在亮色与暗色之间跟随系统切换，不自动进入夜间模式。

卡片形态覆盖（在基础表之上覆盖）：

| `card` | 亮色 | 暗色 | 夜间 |
|---|---|---|---|
| `raised` | 不覆盖 | 不覆盖 | 不覆盖 |
| `outline` | `shadow=none`；`card=oklch(0.975 nc nh)`；`line` 取 `line-2` | `shadow=none` | `shadow=none`；`card=oklch(0.16 nc nh)` |
| `tonal` | `shadow=none`；`line=transparent`；`canvas=oklch(0.935 nc nh)`；`card=oklch(0.99 0.5nc nh)` | `shadow=none`；`line=transparent`；`card=oklch(0.24 nc nh)` | `shadow=none`；`line=transparent`；`card=oklch(0.17 nc nh)` |

输出格式与 OKLCH → sRGB 换算（Björn Ottosson 矩阵，8 位量化 `round(x × 255)`，任一通道越出 `[0, 1]` 时 `inGamut=false`）：
- 不透明色输出大写 `#RRGGBB`；带透明度输出 `rgba(r, g, b, a)`；阴影保持原结构仅替换色值。

```text
a = c·cos(h°), b = c·sin(h°)
l_ = L + 0.3963377774a + 0.2158037573b
m_ = L − 0.1055613458a − 0.0638541728b
s_ = L − 0.0894841775a − 1.2914855480b
l, m, s = l_³, m_³, s_³
R =  4.0767416621l − 3.3077115913m + 0.2309699292s
G = −1.2684380046l + 2.6097574011m − 0.3413193965s
B = −0.0041960863l − 0.7034186147m + 1.7076147010s
伽马编码：x ≤ 0.0031308 ? 12.92x : 1.055·x^(1/2.4) − 0.055
```

默认主题（`ink · auto · tonal`）基准色值：
- 亮色：`canvas #ECE9E5`、`card #FDFBFA`、`card-2 #F7F4F0`、`t1 #211F1C`、`t2 #605D5A`、`t3 #82807C`、`accent #23211E`、`on-accent #FCFCFC`
- 暗色：`canvas #12100E`、`card #211F1C`、`t1 #F1EEEA`、`t2 #ADAAA7`、`accent #EAE7E3`、`on-accent #13110F`
- 夜间：`canvas #000000`、`card #110F0D`、`card-2 #1A1815`、`menu #1C1A18`、`t1 #E7E4E0`、`t2 #A7A4A0`、`t3 #82807C`、`accent #EAE7E3`、`on-accent #13110F`

首字占位图标色值（无自定义图标时按应用名 UTF-8 字节的 FNV-1a 32 位哈希 `mod 360` 取 `hue`）：
- 亮色：`bg = oklch(0.93 0.045 hue)`，`fg = oklch(0.46 0.11 hue)`
- 暗色与夜间：`bg = oklch(0.32 0.045 hue)`，`fg = oklch(0.86 0.11 hue)`
- 单色图标模式（`icons=mono`）：统一使用 `card-2` 作底、`t2` 作字

### 3.8 生效布局与变更回溯

**生效布局合成规则**（服务端计算，前端直接渲染）：
1. 读取已落库的 `items` 与 `hidden`，剔除指向已不存在应用的条目。
2. 既不在 `items` 也不在 `hidden` 中的新发布应用，按 `created_at` 升序以 `icon` 尺寸追加至末尾（内置官方应用若在已保存布局中未被放置，则归入 `hidden`）。
3. 布局尚未落库时的默认派生：
   - 全新数据库的 `desktop-horizontal` 首次打开默认放置官方应用「机器状态（`l`）」与「容器（`m`）」；
   - `desktop-vertical` 继承 `desktop-horizontal` 的顺序；
   - `phone-vertical` 与 `phone-horizontal` 各自独立继承当前桌面流向布局顺序，并将 `xl` 降为 `l`；
   - 派生过程只读不落库，首次发生编辑写入时才持久化。

**变更记录与单步还原**：
- 每次装修类写入（布局、主题、配色、应用外观与元信息、主屏设置）在同一事务内写入一条 `Change`（`target` 取 `layout:<id>`、`theme`、`palette:<id>`、`app:<id>` 或 `settings`，保存写入前后的 JSON 快照，保留最近 500 条）。
- `Revert(id, cascade)`：若目标在此后无后续变更，直接恢复 `before` 并生成一条 `revert_of = id` 的新变更（还原操作本身可再次还原，即重做）；若存在后续变更且 `cascade=false` 返回 `revert_conflict`，传入 `cascade=true` 则连同后续同目标变更一并回退。
