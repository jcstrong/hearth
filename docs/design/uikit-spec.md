# M3 装箱算法、OKLCH Token 公式与布局基准

> **归档说明（2026-11-23）**：从原 `docs/M3 批次计划.md` 原文提取 §3.6–§3.8（保留原节号），供 `internal/uikit`、`internal/service` 及测试向量（`internal/uikit/testdata/`）对照查阅。
> 变更记录演进与多端横屏/常亮布局扩展以 `docs/视觉与交互规范.md` 与 `docs/路线图与下一阶段计划.md` 为准。

### 3.6 装箱算法（Go 与 TS 必须逐字等价）

尺寸为 `icon 1×1`、`s 2×2`、`m 4×2`、`l 4×4`、`xl 8×4`；手机上 `xl` 按 `l` 计。

四份布局的网格：`desktop-horizontal` 12 列 × 6 行分带，`desktop-vertical` 12 列，`phone-vertical` 4 列，`phone-horizontal` 8 列 × 4 行分带。平板竖屏沿用 `desktop-vertical` 这份布局，但按 8 列装箱：同一份顺序在桌面上是 12 列、在平板竖屏上是 8 列，装箱算法不变，只是 `cols` 不同。8 能被 2 和 4 整除，`xl`（8 格宽）正好占满一行。

```
Pack(items, cols, bandRows, phone):
  occupied = 空集合，元素为 (band, x, y)
  for item in items（按顺序）:
    (w, h) = Dims(item.size, phone); w = min(w, cols)
    for band = 0, 1, 2, …:
      for y = 0; bandRows == 0 或 y + h ≤ bandRows; y++:
        for x = 0; x + w ≤ cols; x++:
          if 矩形 (band, x..x+w-1, y..y+h-1) 的格子都不在 occupied:
            放置；把这些格子加入 occupied；继续下一个 item
      （bandRows 为 0 时只有 band 0，y 没有上限，必然能放下）
  屏幕坐标：X = band × cols + x，Y = y
```

每个块都从最开头找第一个放得下的位置，与 CSS `grid-auto-flow: row dense` 一致：后面的小块会回填前面留下的空洞。

插入点（拖放与 `place` 的 `at` 参数共用）：

```
InsertIndexAt(items, moving, X, Y):
  rest = items 去掉 moving；P = Pack(rest)
  若有放置 p 覆盖 (X, Y)：返回 p 在 rest 中的下标（插到它前面）
  否则：把 (X, Y) 换算成 (band, y, x)，找出所有起点 (band, y, x) 按字典序小于它的放置，
        返回其中在 rest 里的最大下标 + 1；一个都没有则返回 0
```

前端拖拽另加「子格细化」：指针落在某块沿 x 方向的后半部分时，插到它后面。这条只在前端实现，不进 Go。

手算向量。B1 必须原样收入 `testdata/pack/`，TS 测试使用同一批文件。

**V1 分带**：桌面横向，`cols=12, band_rows=6`，顺序为 `A:xl, B:m, C:m, D..K:icon×8, L:l, M:icon, N:icon`。

| 块 | A | B | C | D | E | F | G | H | I | J | K | L | M | N |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| X,Y | 0,0 | 8,0 | 8,2 | 0,4 | 1,4 | 2,4 | 3,4 | 4,4 | 5,4 | 6,4 | 7,4 | 12,0 | 8,4 | 9,4 |

L 在第 0 带找不到连续 4 行的空位，进入第 1 带；M、N 回填第 0 带第 4 行的空位。

**V2 纵向**：同一顺序，`cols=12, band_rows=0`。A 到 K 与 V1 相同；L 为 (8,4)，M 为 (0,5)，N 为 (1,5)。

**V3 手机**：`cols=4`，顺序为 `A:xl, B:m, D:icon, E:icon, C:s, F:icon`。结果：A (0,0) 4×4、B (0,4)、D (0,6)、E (1,6)、C (2,6) 2×2、F (0,7)。

**V4 插入点**：纵向 `cols=12`，顺序为 `A:m, B:icon`，移入新块 X：
- 落点 (4,0) → 1（落在 B 上，插在 B 前）。
- 落点 (5,0)、(10,3)、(2,5) → 2（末尾）。
- 落点 (0,1) → 0（落在 A 上，插在 A 前）。

### 3.7 token 公式（沙盒逐字；B1 实现，探针核对）

记号：中性色 `{hue: nh, chroma: nc}`；强调色 `{h, c, cd, l, ld}`，其中 `cd` 为暗色彩度，缺省时同 `c`。

| token | 亮色 | 暗色 | 夜间 |
|---|---|---|---|
| canvas | `oklch(0.955 nc nh)` | `oklch(0.175 nc nh)` | `oklch(0 0 0)` |
| card | `oklch(1 0 0)` | `oklch(0.228 nc nh)` | `oklch(0.16 nc nh)` |
| card-2 | `oklch(0.968 nc nh)` | `oklch(0.265 nc nh)` | `oklch(0.21 nc nh)` |
| menu | `oklch(1 0 0)` | `oklch(0.275 nc nh)` | `oklch(0.22 nc nh)` |
| line | `oklch(0.25 2nc nh / 0.08)` | `oklch(1 0 0 / 0.07)` | 同暗色 |
| line-2 | `oklch(0.25 2nc nh / 0.15)` | `oklch(1 0 0 / 0.13)` | 同暗色 |
| track | `oklch(0.92 nc nh)` | 同 card-2 | 同 card-2 |
| t1 / t2 / t3 | `oklch(0.24 1.2nc nh)` / `oklch(0.48 nc nh)` / `oklch(0.60 nc nh)` | `oklch(0.95 nc nh)` / `oklch(0.74 nc nh)` / `oklch(0.60 nc nh)` | `oklch(0.92 nc nh)` / `oklch(0.72 nc nh)` / `oklch(0.60 nc nh)` |
| accent | `oklch(l c h)` | `oklch(ld cd h)` | 同暗色 |
| accent-soft | accent 加 `/ 0.12` | accent 加 `/ 0.16` | 同暗色 |
| on-accent | `oklch(0.99 0 0)` | `oklch(0.18 nc nh)` | 同暗色 |
| plate | `oklch(0.955 nc nh)` | `oklch(0.93 nc nh)` | 同暗色 |
| shadow | `0 1px 2px oklch(0.2 0.02 nh / 0.05), 0 8px 24px -12px oklch(0.2 0.02 nh / 0.14)` | `none` | `none` |
| shadow-lift | `0 2px 4px oklch(0.2 0.02 nh / 0.06), 0 24px 48px -16px oklch(0.2 0.02 nh / 0.30)` | `0 24px 48px -12px oklch(0 0 0 / 0.6)` | 同暗色 |
| ok / warn / warn-dot / bad / exited | `#21914E` / `#9D6300` / `#E5A323` / `#D03833` / `#9A2925` | `#65C281` / `#EFB146` / `#EFB146` / `#F26A5F` / `#CE5249` | 同暗色 |
| scrim | `rgba(0, 0, 0, 0.45)` | 同左 | `rgba(0, 0, 0, 0.70)` |
| r / gap | `{radius}px` / `{gap}px` | 同左 | 同左 |

夜间是手动模式：`mode=night` 选了才生效，画布纯黑（OLED）；`mode=system` 只在亮、暗之间切换，不进入夜间，也不按时间自动切换。

卡片形态覆盖（先按上表算，再覆盖）：

| card | 亮色 | 暗色 | 夜间 |
|---|---|---|---|
| raised | 不覆盖 | 不覆盖 | 不覆盖 |
| outline | shadow=`none`；card=`oklch(0.975 nc nh)`；line 取 line-2 的值 | shadow=`none` | shadow=`none`；card=`oklch(0.16 nc nh)` |
| tonal | shadow=`none`；line=`transparent`；canvas=`oklch(0.935 nc nh)`；card=`oklch(0.99 0.5nc nh)` | shadow=`none`；line=`transparent`；card=`oklch(0.24 nc nh)` | shadow=`none`；line=`transparent`；card=`oklch(0.17 nc nh)` |

注意：`tonal` 把 `line` 置为透明，卡片内列表的分隔线也随之消失。沙盒就是这样，照做。

输出格式：
- 不透明色写成 `#RRGGBB`（大写）。
- 带透明度的写成 `rgba(r, g, b, a)`，a 保留原公式里的小数。
- 阴影保持原串结构，只把其中的颜色替换掉。

OKLCH 到 sRGB 的换算（Björn Ottosson 矩阵；8 位量化为 `round(x × 255)`；任一通道越出 [0,1] 时 `inGamut=false`）：

```
a = c·cos(h°), b = c·sin(h°)
l_ = L + 0.3963377774a + 0.2158037573b
m_ = L − 0.1055613458a − 0.0638541728b
s_ = L − 0.0894841775a − 1.2914855480b
l, m, s = l_³, m_³, s_³
R =  4.0767416621l − 3.3077115913m + 0.2309699292s
G = −1.2684380046l + 2.6097574011m − 0.3413193965s
B = −0.0041960863l − 0.7034186147m + 1.7076147010s
编码：x ≤ 0.0031308 ? 12.92x : 1.055·x^(1/2.4) − 0.055
```

默认主题（ink · auto · tonal）的核对值，已用上式计算，并与沙盒取色一致：
- 亮色：canvas `#ECE9E5`、card `#FDFBFA`、card-2 `#F7F4F0`、t1 `#211F1C`、t2 `#605D5A`、t3 `#82807C`、accent `#23211E`、on-accent `#FCFCFC`。
- 暗色：canvas `#12100E`、card `#211F1C`、t1 `#F1EEEA`、t2 `#ADAAA7`、accent `#EAE7E3`、on-accent `#13110F`。
- 夜间（同一主题，色阶卡片）：canvas `#000000`、card `#110F0D`、card-2 `#1A1815`、menu `#1C1A18`、t1 `#E7E4E0`、t2 `#A7A4A0`、t3 `#82807C`、accent `#EAE7E3`、on-accent `#13110F`。

首字图标颜色（B8 使用）：
- 亮色：bg `oklch(0.93 0.045 hue)`，fg `oklch(0.46 0.11 hue)`。
- 暗色：bg `oklch(0.32 0.045 hue)`，fg `oklch(0.86 0.11 hue)`。
- `hue = FNV-1a 32 位哈希（名称的 UTF-8 字节）mod 360`。
- 单色模式下首字改用 `card-2` 作底、`t2` 作字（沙盒 `.frame.mono .mg`）。

### 3.8 生效布局与变更记录

**生效布局**（Go 计算，前端直接使用）：
1. 读存储的 `items` 与 `hidden`，丢掉指向已不存在应用的条目。
2. 既不在 `items` 也不在 `hidden` 里的应用（新发布或新发现），按 `created_at` 升序、以 `icon` 尺寸追加到末尾。
3. 布局不存在时：
   - `desktop-horizontal` 从空布局开始。
   - `desktop-vertical` 复制 `desktop-horizontal` 的顺序。
   - `phone-vertical` 复制当前桌面流向所用布局的顺序，并把 `xl` 降为 `l`。
   - `phone-horizontal` 与 `phone-vertical` 规则相同（复制当前桌面流向所用布局的顺序，`xl` 降为 `l`），两者各自独立保存。
   - 生成本身不记变更，首次写入时才落库。

**变更记录**：
- 每次成功写入（布局保存与单步操作、主题、配色、外观），都在同一事务里写一条 `Change`。`target` 取值为 `layout:<id>`、`theme`、`palette:<id>` 或 `app:<id>`；`before` / `after` 是该目标写入前后的完整 JSON。
- `Revert(id, cascade)`：
  - 已被还原过 → 返回 `already_reverted`。
  - 同一 `target` 在它之后没有其他变更 → 把目标写回 `before`，记一条新变更（`revert_of = id`），并给原变更标上 `reverted_by`。
  - 之后还有变更且 `cascade=false` → 返回 `revert_conflict`，`fix_hint` 写明后续变更的条数和最近一条的摘要。
  - `cascade=true` → 写回 `before`，等于同时撤销它及之后的全部变更，并给这些变更都标上 `reverted_by`。
  - 还原本身也是一条变更，可以再还原（即重做）。
- 只保留最近 500 条，超出时删除最早的。
- 摘要由 Go 生成中文短句，例如「把 demo-a 改为 m」「配色改为青瓷」「移除 Nextcloud」。
