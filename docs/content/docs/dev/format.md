---
title: "mschxudp 二进制格式与档位契约规范"
linkTitle: "二进制格式 (mschxudp)"
weight: 90
description: "mschxudp 字节布局、Profile 参数与候选位分配（AC-F01～F23）"
aliases: ["/docs/specs/format/"]
---

> 状态：已实现 — 对应包 `internal/format`、`internal/mschxudp`（builder / parser / validator）、`internal/profile`。
> 本文只描述**字节级格式与档位参数**；五阶段流水线规则见 [构建五阶段](build.md)，Canary 四维见 [校验与 Canary](validate.md#7-操作手册与排障)。

---

## 1. 定位与明确非目标

本节界定格式层的职责与明确不覆盖的内容。

### 1.1 定位

`mschxudp` 是 Windows 10/11 微软拼音「用户自定义短语」的二进制容器格式。本文目标是：**只看这一份文档就能写出等价的读写实现与校验器**，不依赖源码注释或历史文档。

所有偏移、常量、上限均以 `internal/format/spec.go` 为唯一事实来源（该文件注释即声明自己是 single source of truth）。

### 1.2 明确非目标（Non-Goals）

- **不覆盖 `ChsPinyinUDL.dat` / `ChsPinyinEUDPv1.lex`**：前者是自学习词库、后者是输入法私有短语库，都不属于本格式。
- **不做 G2P / 注音**：拼音由上游词库提供，格式层只做归一化与合法性校验。
- **不定义合并与配额规则**：词源拉取、A-safe、B1、扩展源打分属于流水线，见 [构建五阶段](build.md) 第 3 节。
- **不定义 Canary 探针语义**：探针只是普通词条，四维核对流程见 [校验与 Canary](validate.md#7-操作手册与排障)。
- **不引入任何第三方依赖**：实现只用 Go 标准库。
- **文档分工**：[构建五阶段](build.md) 负责流水线规则；[校验与 Canary](validate.md#7-操作手册与排障) 负责探针验活；[diff](diff.md) 与 [patch](patch.md) 负责产物对比与叠加；[Issue #3 诊断](../archive/issue3-diagnosis.md) 是只读的历史归因。

---

## 2. 字节级二进制布局

从文件整体结构到单条记录，逐层给出字节布局。

### 2.1 总体结构

文件由 Header、偏移表与记录区三段顺序构成，记录区内部严格首尾相接：

```mermaid
flowchart LR
  H[Header 0x00-0x3F<br/>固定 64 字节] --> O[Offset Table<br/>0x40 起 4N 字节]
  O --> R[Records<br/>N 条变长记录]
  R --> E[phrase_end 指向记录区末尾<br/>允许 trailing bytes 并告警]
```

```
[0x00, 0x40)                  Header            固定 64 字节
[0x40, 0x40+4N)               Offset Table      N 个 uint32，相对词条区起点
[phrase_start, phrase_end)    Records           N 条变长记录，首尾相接无填充
```

- 全部多字节整数为 **Little-Endian**。
- 文件内**不存在**对齐填充：记录严格首尾相接，`offset[i+1] - offset[i]` 就是第 `i` 条记录的字节长度。
- `N = phrase_count`，`phrase_start = 0x40 + 4N` 恒成立（builder 如此写，validator 校验 `bad_phrase_start`）。
- `phrase_end` 正常应等于文件实际长度；不等时 parser 记 warning（`phrase_end != len(data)`），validator 记 `trailing_bytes` 类问题。

### 2.2 Header（0x00～0x3F）

| 偏移 | 长度 | 类型 | 字段 | 常量 / 约束 |
|---:|---:|---|---|---|
| `0x00` | 8 | ASCII bytes | magic | `mschxudp`（8 字节，无 `\0`） |
| `0x08` | 4 | uint32 LE | flag | `HeaderFlag = 0x00600002` |
| `0x0C` | 4 | uint32 LE | version | `HeaderVersion = 1` |
| `0x10` | 4 | uint32 LE | phrase_offset_start | 必须 `= 0x40`（`PhraseOffsetStart`） |
| `0x14` | 4 | uint32 LE | phrase_start | `= 0x40 + 4 × phrase_count` |
| `0x18` | 4 | uint32 LE | phrase_end | `= phrase_start + Σ entry_size` |
| `0x1C` | 4 | uint32 LE | phrase_count | 词条数 `N`（`uint32`，0 表示空词库） |
| `0x20` | 8 | uint64 LE | timestamp | Unix 秒；有效范围 `0..math.MaxUint32`，高 32 位恒为 0 |
| `0x28` | 24 | bytes | reserved | **必须全 0**（`0x28`～`0x3F`） |

> [!IMPORTANT]
> 校验器额外把 `0x24`～`0x27` 单列为「时间戳高位」，要求为 0（`dirty_timestamp_high`）。`NewBuilder` 与 `BuildChecked` 均显式拒绝 `<0` 或 `>math.MaxUint32`，与 builder 写完整 64 位、记录时间戳截断为低 32 位的布局一致，见 §5 第 3 条。

### 2.3 Offset Table（0x40 起，4 × N 字节）

| 项 | 含义 |
|---|---|
| `offset[i]`（i = 0..N-1） | 第 `i` 条记录相对 `phrase_start` 的字节偏移；`offset[0]` 必须为 `0` |
| 隐含哨兵 `offset[N]` | 不存在于文件，由 `phrase_end - phrase_start` 推出 |
| 单调性 | 必须严格非递减（`offset[i+1] >= offset[i]`）；相等意味着零长度记录，parser 记为越界/无法解析 |
| 记录长度 | `size[i] = offset[i+1] - offset[i]`，解析结束位置为 `phrase_start + offset[i+1]` |

### 2.4 Entry 记录布局

`start` 为记录绝对起点，`size` 为记录字节长度：

| 相对偏移 | 长度 | 类型 | 字段 | 约束 |
|---:|---:|---|---|---|
| `+0x00` | 4 | uint32 LE | entry magic | `EntryMagic = 0x00100010` |
| `+0x04` | 2 | uint16 LE | `hanzi_offset` | `= 18 + len(pinyin_bytes)`，必须 `>= 18` 且为**偶数** |
| `+0x06` | 1 | uint8 | `position` | 候选位 `1..9`（`MaxCandidatePosition = 9`） |
| `+0x07` | 1 | uint8 | flag | 固定 `EntryFlag = 0x06` |
| `+0x08` | 4 | bytes | reserved | **必须全 0**（`dirty_entry_reserved`） |
| `+0x0C` | 4 | uint32 LE | record timestamp | `max(0, file_ts - 946684800)` 截断为 uint32；`0` 只产生 warning |
| `+0x10` | `hanzi_offset-18` | UTF-16LE | pinyin | 只允许 `a-z` 与 `'`，空串不允许；单元数 `<= 32` |
| `hanzi_offset-2` | 2 | bytes | split | `0x0000`，拼音与词条的分隔符 |
| `hanzi_offset` | `size - hanzi_offset - 2` | UTF-16LE | word | 词条，不得为空；单元数 `<= 64` |
| `size-2` | 2 | bytes | terminator | `0x0000`，记录结尾 |

由此可得记录长度的唯一公式：

```
entry_size = EntryHeadBase(16) + pinyin_bytes + 2 + word_bytes + 2
hanzi_offset = EntryHanziOffsetBase(18) + pinyin_bytes
```

其中 `pinyin_bytes = 2 × utf16_units(pinyin)`、`word_bytes = 2 × utf16_units(word)`。

### 2.5 UTF-16LE 与单元计数

- 编码为 UTF-16LE，**BMP 字符 1 单元，补充平面字符 2 单元**（如 emoji `😀`、`𠀀`）。
- `utf16_units(s)` 定义：遍历 rune，`r > 0xFFFF → +2`，否则 `+1`。
- 解码失败条件：字节长度为奇数，或存在孤立代理项（高代理后未紧跟低代理、或低代理单独出现）。
- 空词条（`word_bytes == 0`）与空拼音均为非法记录。

### 2.6 文件体积上限

| 约束 | 上限 | 依据 |
|---|---|---|
| 单文件字节数 | `2^32 - 1` | 所有偏移是 uint32 |
| 词条数 | `(len(data) - 0x40) / 4` | 偏移表长度受文件大小约束，parser 以此拒绝异常 `phrase_count` |
| 单条 pinyin | 32 单元 = 64 字节 | `MaxCodeUnits` |
| 单条 word | 64 单元 = 128 字节 | `MaxWordUnits` |

---

## 3. 档位（Profile）与构建契约

档位字段与构建参数共同决定写入的词条与候选位。

### 3.1 profile.Profile 字段

| 字段 | 类型 | 语义 |
|---|---|---|
| `Name` | `string` | 档位名，`lite` / `standard` / `full` |
| `Label` | `string` | 展示名 |
| `Limit` | `int` | 总词条上限；`<= 0` 表示不限（`0` 也用于 `full`） |
| `ExcludeSingle` | `bool` | 是否剔除单字词（单字由输入法自带） |
| `MaxWordUnits` | `int` | 基础源词条最大 UTF-16 单元数 |
| `MinFreq` | `int` | 来源词频下限（`0` 表示不过滤） |
| `ExtendedRatio` | `float64` | 扩展源最多占比；`<= 0` 表示不给配额 |
| `ExtendedMaxWordUnits` | `int` | 扩展源词条最大单元数 |
| `ExtendedMinWordUnits` | `int` | 扩展源词条最小单元数 |

### 3.2 三档精确取值

| 档位 | `Limit` | `ExcludeSingle` | `MaxWordUnits` | `MinFreq` | `ExtendedRatio` | `ExtendedMin..Max` |
|---|---:|---|---:|---:|---:|---|
| `lite` | 200,000 | `true` | 8 | 0 | 0.15 | 2..5 |
| `standard` | 800,000 | `false` | 16 | 0 | 0.35 | 2..5 |
| `full` | 0（不限） | `false` | 64 | 0 | 0（不给配额） | 2..6 |

`DefaultProfile = "lite"`，`Names()` 返回顺序副本 `[lite, standard, full]`。

### 3.3 mschxudp.TextFilterOptions（文本到构建的选词参数）

| 字段 | 类型 | 缺省行为 |
|---|---|---|
| `MinFreq` | `*int` | `nil` 不过滤 |
| `ExcludeSingle` | `bool` | 仅作用于 `source == "base"` 的行 |
| `MaxWordUnits` | `*int` | `nil` 不限制 |
| `Limit` | `*int` | `nil` 或 `<= 0` 表示不限；**显式 `0` 表示一条都不要** |
| `ExtendedRatio` | `*float64` | `nil` 或 `<= 0` 时扩展源配额为 0 |
| `ExtendedMaxWordUnits` | `int` | 传 `0` 时回退为 `6` |
| `ExtendedMinWordUnits` | `int` | 传 `0` 时回退为 `2` |
| `MaxTotalEntries` | `int` | 打包预算上界；仅当 `AliasV==true` 且 `>0` 时生效，`0` 表示禁用（走原配额路径） |

### 3.4 CLI 映射

| 命令 | 关键 flag | 对应字段 |
|---|---|---|
| `msp-dict build` | `--profile` / `--limit` / `--min-freq` / `--max-word-chars` / `--exclude-single` / `--rank-mode` / `--v-alias` / `--max-total-entries` | 单档构建，`--rank-mode` 取 `frequency`（默认）或 `position`；`--v-alias` 见 §3.5，`--max-total-entries` 见 §3.6 |
| `msp-dict build-releases` | `--profiles`（逗号分隔，默认三档）/ `--with-canary` / `--canary-only` / `--no-validate` / `--v-alias` / `--file-suffix` | 逐档通过 `profile.Get(name)` 套用策略；`--v-alias` 见 §3.5，`--file-suffix` 用于变体产物命名，`MaxTotalEntries` 由 profile 提供（见 §3.6） |
| `msp-dict gen-release-notes` | `--valias-summary`（可选） | 传入且文件存在时在正文追加「可选变体（`*-valias.dat`）」小节；不传时正文逐字不变 |
| `msp-dict validate` | `--strict` / `--json` / `-n` | 见 §4.7 分类矩阵 |

### 3.5 可选 v 别名展开（v-alias 默认关闭）

2026-12-11 实机验证结论：微软拼音可把全部 **16 个 v 别名码位**当独立编码匹配并生效——
基础码位 `jv/qv/xv/yv`，以及由全替换派生的 `jve/jvan/jvn`、`qve/qvan/qvn`、
`xve/xvan/xvn`、`yve/yvan/yvn`。`v2026.12.11` 的 `msp_*-valias.dat` 已随 Release 正式发布，
v 别名轨已正式转正，实机验证方法见 [校验与 Canary](validate.md#7-操作手册与排障)。

> 引擎边界（与实机通过无关，属微软拼音自定义短语机制）：`.dat` 仅支持单字/整词的精确编码匹配，
> 不参与引擎整句切分与连打；整句级 `v=u` 模糊音仍需外部热字串或支持拼写运算的输入法。

开启后，`Builder` 在**候选位分配之后**为含 `ju`/`qu`/`xu`/`yu` **子串**的词条额外派生一条全替换别名
（因此 `jue→jve`、`juan→jvan`、`jun→jvn` 等派生码一并生成）：

- **规则**：`ju→jv`、`qu→qv`、`xu→xv`、`yu→yv`，单趟全替换（`quju→qvjv`、`ju'an→jv'an`）；
  每个词条**只生成 1 条**别名，不做 $2^k-1$ 组合展开。
- **幂等**：替换后与原 code 相同（`jv`/`lv`/`nv`/`gu`/`ku`/`hu`/`lu`/`nu` 等）不生成。
- **门禁**：`CanDeriveVAlias` 要求词条含 CJK 且**不含 ASCII 或全角拉丁字母**
  （`Jupyter笔记`、`Ｊｕｐｙｔｅｒ笔记` 都不派生），避免误改中英混排词。
- **配额**：展开发生在 `AddFromTextFile` 选词之后，`Limit` 仍只约束原始词条，别名不挤占原始配额。
- **去重**：`(aliasCode, word)` 已存在于已接受条目时跳过。
- **位次守卫（对所有目标组生效）**：只要一个目标组收到了别名，就按 §4.5 的对应模式规则重排并截断到 9。
  目标组原本不存在时，单来源派生等价于“复制 `position`（1:1 同 rank 镜像）”；
  但替换不是单射——`juqu` 与 `jvqu` 会同时映射到 `jvqv`——因此多来源汇入同一 alias code 时同样走守卫，不会产生重复位次。
  - `frequency` 模式：别名与既有条目**同池按词频竞争**，第 10 条起截断（可能是低词频的既有条目），计 `candidate_overflow`；
  - `position` 模式：显式位次优先，**原始条目在同位冲突中必胜**，被丢弃的是别名并计 `candidate_overflow`；
    源组本身有位次空档时别名组会继承空档，`validate` 的 `position_sequence` 会给出 warning。
- **统计**：`BuildStats.Aliases` 记录**最终写入**的别名条数（被截断的不计），`Accepted` 为含别名的最终写入条数；
  被截断的别名计入 `candidate_overflow`，同时也会反映在 `BuildStats.Skipped`（与原词条拦截同口径）。

`AliasV == false`（默认，三档内置 profile 亦为 `false`）时完全不进入展开路径，`.dat` 产物与未实现该功能前**逐字节一致**
（`build_summary.json` 会新增 `"aliases": 0` 键，JSON 侧不属于逐字节一致）。
`lite` 档开启时总量可能突破 20 万（实测约 +15%），取舍见 [构建五阶段](build.md) §3.3。

### 3.6 打包预算 MaxTotalEntries（仅 alias 模式）

为使 `lite` 档在开启 `--v-alias` 后仍满足 ≤20 万条红线，`TextFilterOptions.MaxTotalEntries`
在 **`b.AliasV==true && MaxTotalEntries>0`** 时对选词阶段施加“预算”约束（其余情况完全走 §4.2 原路径）：

- **单行成本**：对第 2 列拼音做 `format.NormalizePinyin` 得 `norm`，仅当
  `format.IsValidPinyin(norm) && format.CanDeriveVAlias(word) && format.ContainsVAliasPattern(norm)` 同时为真时成本为 `2`
  （该行会派生一条别名），否则成本为 `1`。
- **按预算拆分 ExtendedRatio**（禁止先合并再截断，与 §4.2 同构）：
  1. `extBudget = int(float64(MaxTotalEntries) * ExtendedRatio)`；
  2. 从 `extRows` 按成本累加选择至 `extBudget`，得 `extSelected` / `extUsed`；
  3. `baseBudget = MaxTotalEntries - extUsed`，从 `baseRows` 按成本累加选择至 `baseBudget`，得 `baseSelected` / `baseUsed`；
  4. 若 `rem := MaxTotalEntries - extUsed - baseUsed > 0`，从剩余 `extRows` 按 `rem` 补足；
  5. 同时遵守 `Limit`（若 `Limit>0`，选中总行数亦不得超过 `Limit`）。
- **余量不足立即停止**：遇到剩余预算 `<` 当前行成本时**立即停止该序列的选词**，不跳过该行去捞后面的低成本行（保留行序截取语义）。
- **严格上界**：该模式下最终写入 `.dat` 的总记录数（原始 + 别名）数学上严格 `<= MaxTotalEntries`；
  因为每条成本 2 的行恰好对应一条别名，成本总和 = 原始行数 + 派生别名数 ≤ 预算。
- **Canary 配合**：`buildCanaryRelease` 手动追加 `len(probes)` 条探针，若档位配置了 `MaxTotalEntries` 需先从预算中扣除该值，避免探针突破上界。

`profile.Get("lite")` 返回值的 `MaxTotalEntries=200000`，`standard`/`full` 为 `0`（禁用）。

---

## 4. 确定性规则与边界

下列规则按固定顺序执行，任何调整都会改变产物字节。

### 4.1 文本解析与入列过滤（严格按执行顺序）

`Builder.AddFromTextFile` 按行处理，逐条判定后进入 `baseRows` 或 `extRows`：

1. 跳过空行与 `#` 开头的行；
2. 第 1 列 `word` 为空 → 整行丢弃；
3. 第 2 列拼音去空格。缺列则视为空拼音，后续清洗阶段记 `empty_pinyin` 并丢弃。
4. 第 3 列词频，缺列或非整数 → `1`；
5. 第 4 列来源，缺列或空 → `base`；
6. `MinFreq` 过滤：`freq < MinFreq` 丢弃；
7. `source == "base"`：`ExcludeSingle && units < 2` 丢弃，`MaxWordUnits` 超限也丢弃（`units` 为 UTF-16 单元数）。
8. 否则（扩展源）：`units < extMin || units > extMax` 丢弃；
9. 行序即 `baseRows` / `extRows` 的入列顺序，**不做排序**。

过滤只决定候选是否进入 `baseRows` / `extRows`；随后按 §4.2 配额选词，再在 §4.3 统一清洗、去重并分配候选位。

### 4.2 配额分配与选词（在入列后、清洗前）

```
extCap   = int(Limit × ExtendedRatio)          // Ratio<=0 或 nil → 0
extCap   = min(extCap, len(extRows))
extSel   = extRows[:extCap]
baseCap  = min(Limit - len(extSel), len(baseRows))
baseSel  = baseRows[:baseCap]
若 len(baseSel) < Limit - len(extSel):
    rem      = Limit - len(baseSel)
    extSel   = extRows[:min(rem, len(extRows))]   // 基础源不足时用扩展源补足
selected = baseSel + extSel
```

注意两点：配额按**行序**截取，不是按词频排序后截取；`Limit == 0` 明确产出空集合（不是"不限"）。

### 4.3 清洗顺序与拦截原因

`prepareEntries` 对每条候选按固定顺序检查，命中即 `continue` 并计数（`BuildStats.Reasons[key]`）：

| 顺序 | 检查 | reason key | 中文标签 |
|---:|---|---|---|
| 1 | UTF-8 非法 / 含代理项 rune | `unpaired_surrogate` | 孤立 UTF-16 代理项 |
| 2 | 词为空 | `empty_word` | 空词条 |
| 3 | 归一化后拼音为空 | `empty_pinyin` | 空拼音 |
| 4 | 词或拼音含 NUL / 控制字符（`<0x20`、`0x7F`） | `illegal_char` | 含控制字符/NUL |
| 5 | 拼音非法（非 `a-z`/`'`、首尾 `'`、连续 `''`） | `invalid_pinyin` | 非法拼音字符 |
| 6 | 拼音超 32 单元 | `code_too_long` | 拼音超长(>32) |
| 7 | 词超 64 单元 | `word_too_long` | 词条超长(>64) |
| 8 | `(code, word)` 重复 | `duplicate`（不计入 `Skipped`） | 重复(拼音+词) |

`BuildStats` 中 `Skipped` 累加除 `duplicate` 之外的全部拦截数；`Accepted` 为最终写入条数。

### 4.4 去重合并规则

- 去重键 `(归一化拼音, 词)`，`word` 先 `TrimSpace`。
- `RankModeFrequency`：保留**较大**的 freq（同键后者更大才覆盖），`source` 保留首条。
- `RankModePosition`：保留**首次出现**的候选位，后续同键直接计 `duplicate` 丢弃。

### 4.5 排序与候选位分配（确定性核心）

**Frequency 模式**（`RankModeFrequency`，构建发布产物用）：

```
sort key = (code 升序, extFlag 升序[base=0 < ext=1], freq 降序, runeLen 升序, word 升序)
```

- 排序后**按 code 分组连续编号**：每组内第 1 条 `position = 1`，第 2 条 `2`……。
- `position > 9` 直接丢弃并计 `candidate_overflow`（不钳位、不循环回绕）。
- 基础源永远排在扩展源之前，因此扩展词不会挤占同拼音的第 1 候选位。
- 该 key 对同一 `(code, word)` 唯一，故结果与 map 遍历顺序无关（`TestBuilderFrequencyAndPositionModes` 断言两次 Build 字节一致）。

**Position 模式**（`RankModePosition`）：

```
排序 key = (code 升序, pos 升序, runeLen 升序, word 升序)
```

- 输入候选位 `pos < 1` → `invalid_position`。`pos > 9` → `candidate_overflow`。同 `(code, pos)` 冲突 → `duplicate_position`，保留先入列者。
- 不做重排，`pos` 原样写入 `position` 字段；`preparedEntry.rank` 也等于 `pos`。

### 4.6 序列化顺序

1. 先算 `phraseBytesLen = Σ entry_size`，得到 `phraseStart`、`phraseEnd`；
2. 一次性分配 `phraseEnd` 字节，零值即所有保留位与 `0x0000` 分隔/终止符；
3. 写 Header（含 uint64 时间戳）；
4. 顺序写偏移表（`offset[i]` 为累计值，`offset[0] = 0`）；
5. 顺序写记录的各段：`magic` → `hanzi_offset` → `position` → `0x06` → `ts(uint32)` → `pinyin` → `0x0000` → `word` → `0x0000`。

### 4.7 异常处理：静默跳过 / warning / fatal

| 场景 | Builder | Parser（strict=false） | Parser（strict=true） | Validator |
|---|---|---|---|---|
| 空词条 / 空拼音 / 非法字符 / 超长 | **静默跳过**并计数 | —（合法文件不会有） | — | `content` error（`empty_word` 等） |
| `(code,word)` 重复 | 去重（计数 `duplicate`） | 逐条返回，不去重 | 同左 | `content` error `duplicate_entry` |
| `candidate position > 9` | 丢弃（`candidate_overflow`） | 记录照常返回 | 同左 | `content` error `position_out_of_range` |
| 文件 < 64 字节 / magic 错 | — | **fatal**（`FormatError{format}`） | fatal | `format` error → exit 2 |
| `phrase_count` 超出可容纳 | — | **fatal**（`corruption`） | fatal | `corruption` → exit 3 |
| 偏移表非单调 | — | warning + break | **fatal** | `corruption` |
| 单条记录越界 / 解析失败 | — | warning + `InvalidEntries++`，跳过该条 | **fatal** | `corruption` |
| `phrase_end != len(data)` | — | warning（尾部多余字节） | 同左（仅 warning） | `trailing_bytes` 类问题 |
| 记录 timeSt 为 0 | 写 `0`（当 `fileTS <= 946684800`） | 不检查 | 不检查 | `content` **warning** |
| 保留区非 0 | 永不产生（零初始化） | 不检查 | 不检查 | `format` error（`dirty_reserved`） |

`Validator.ExitCode()` 优先级：`format`(2) → `corruption`(3) → `content`(4) → `0`。`--strict` 只影响 CLI 层「warning 是否也算失败」，不改变上述分类。

---

## 5. 性能与红线

1. **全内存模型**：`Builder.BuildChecked()` 一次性分配 `phraseEnd` 字节；`Parser` 一次性 `os.ReadFile` + `Entries` 切片（每条含两个 string）。没有流式 API。220 万词条时单文件约 120 MB、解析常驻内存约为文件体量的 3～5 倍。
2. **上限即格式上限**：偏移是 uint32，单文件不能超过 4 GiB，`phrase_count` 也是 uint32。`builder.go` 的 `validateBinaryBounds` 在构建期显式校验 `phrase_count`、偏移表终点与总字节长度不得超过 `math.MaxUint32`。超限由 `BuildChecked()` 返回错误而非静默截断；旧的 panicking `Build()` 已删除，所有调用点必须显式处理错误。要支持更大词库必须改格式版本，不能只改常量。
3. **时间戳双轨与上限契约**：文件头 `0x20` 写 uint64（低 32 位为有效时间戳，高位 `0x24～0x27` 恒为 0）、记录 `+0x0C` 写 uint32（2000 纪元秒）。`NewBuilder` 与 `BuildChecked` 显式拒绝 `fileTS < 0 || fileTS > math.MaxUint32`（消除「自产自拒」与记录时间戳 uint32 回绕）；`fileTS <= 946684800` 时记录时间戳写 0（无下溢）。
4. **字段命名与校验职责分工**：
   - `internal/format/spec.go 的 EntryHeadBase 布局定义` 明确将记录 `+0x08` 标注为 `reserved(4, must be 0)`，与 `validator` 的 `dirty_entry_reserved` 保持一致；
   - `parser` 的 `readPhrase` 负责二进制结构可读性（`hanzi_offset` 与 `0x0000` 边界），`validator` 负责拼音 32 单元 / 词条 64 单元等语义合规（strict 解析通过的文件仍可能被 `validate` 判退出码 `4`）。
5. **改格式的联动清单**：`internal/format/spec.go`（常量）→ `builder.go`（写）→ `parser.go`（读）→ `validator.go`（校验）→ `format/spec_test.go` + `builder_parser_test.go`（断言）。缺一处就会出现「自产自拒」。

---

## 6. 验收矩阵（AC-F）

覆盖统计：**23 条全部由现有单测覆盖（AC-F01 ~ AC-F23），无待补缺口**。


> [!NOTE]- 23 条验收矩阵（点击展开）
> | 编号 | 验收场景 | 预期 | 测试定位 |
> |---|---|---|---|
> | AC-F01 | 常量表与格式上限 | magic/flag/version/offset/上限逐项匹配 | ✅ `spec_test.go#TestSpecConstants` |
> | AC-F02 | UTF-16 单元计数 | BMP 1 单元、补充平面 2 单元、混合计数 | ✅ `spec_test.go#TestUTF16UnitsTable` |
> | AC-F03 | UTF-16LE 编解码 | 往返一致；奇数字节/孤立代理项解码失败 | ✅ `spec_test.go#TestEncodeDecodeUTF16LETable` |
> | AC-F04 | 拼音归一化与合法性 | 去空格/小写/去调/ü→v；否则 `IsValidPinyin=false` | ✅ `spec_test.go#TestNormalizeAndValidatePinyinTable` |
> | AC-F05 | 控制字符与代理项判定 | NUL/`<0x20`/`0x7F`/孤立代理项命中 | ✅ `spec_test.go#TestForbiddenAndSurrogateTable` |
> | AC-F06 | Builder 模式校验 | 未知 rank mode 报错；空串默认 `frequency` | ✅ `builder_parser_test.go#TestNewBuilderValidation` |
> | AC-F07 | Frequency 排序与确定性 | base 先于 ext；重复取大 freq；两次 Build 字节相同 | ✅ `builder_parser_test.go#TestBuilderFrequencyAndPositionModes` |
> | AC-F08 | Position 模式边界 | `0`→`invalid_position`、`10`→`candidate_overflow`、同位置→`duplicate_position` | ✅ `builder_parser_test.go#TestBuilderFrequencyAndPositionModes` |
> | AC-F09 | 清洗原因表 | 空词/空拼音/非法拼音 → 对应 reason 计数 | ✅ `builder_parser_test.go#TestBuilderCleaningTable` |
> | AC-F10 | 文本过滤与配额 | `MinFreq`/单字/长度/`ExtendedRatio`/补足名额 | ✅ `builder_parser_test.go#TestAddFromTextFileQuotasAndFilters` |
> | AC-F11 | 损坏文件拒收不 panic | 过小/魔数/词条数/偏移越界/非单调/记录魔数/孤立代理项 → 正确 `FormatError.Category` | ✅ `builder_parser_test.go#TestParserMalformedInputsNoPanic` |
> | AC-F12 | 尾部多余字节 | strict 不报错但记 warning | ✅ `builder_parser_test.go#TestParserMalformedInputsNoPanic` |
> | AC-F13 | 真实 Windows 样本 | `testdata/mschxudp_wubi_sample.dat` 可解析且条数正确 | ✅ `builder_parser_test.go#TestParserRealWubiSampleFixture` |
> | AC-F14 | 校验器退出码与容器识别 | `0/2/3/4` 分类；非 mschxudp 容器给提示 | ✅ `validator_canary_test.go#TestValidatorExitCodesAndContainers` |
> | AC-F15 | Profile 三档取值 | 三档字段与 `Describe()`；未知档位报错 | ✅ `profile_test.go#TestProfilesConfig` |
> | AC-F16 | Round-Trip 字节级断言 | Header 各字段、`hanzi_offset`、偏移表首项、`entry_size` 公式逐字节校验 | ✅ `builder_parser_test.go#TestAC_F16_BuildRoundTripByteLayout` |
> | AC-F17 | 空词库（0 条） | 64 字节文件，`phrase_start == phrase_end == 0x40`，解析 0 条无 warning | ✅ `builder_parser_test.go#TestAC_F17_EmptyDictionary64Bytes` |
> | AC-F18 | uint32 溢出边界 | 超上限明确报错而非静默截断 | ✅ `builder_parser_test.go#TestAC_F18_Uint32BoundsOverflow` |
> | AC-F19 | 时间戳边界校验 | `<0` 或 `>MaxUint32` 被拒；上限值通过 `validator` | ✅ `builder_parser_test.go#TestAC_F19_TimestampBounds` |
> | AC-F20 | 同拼音候选位截断 | 第 10 条起丢弃并计 `candidate_overflow`（不钳位） | ✅ `format_layout_test.go#TestAC_F20_CandidateOverflowTruncation` |
> | AC-F21 | 文本过滤与配额边界 | `Limit=0` 选 0 条；配额不足由基础补足；长度 0 值回退 2..6 | ✅ `format_layout_test.go#TestAC_F21_TextFilterBoundaries` |
> | AC-F22 | v 别名展开（opt-in） | 全替换无组合展开、幂等、CJK/拉丁门禁、位次复制/冲突重排、多来源合流守卫、`Aliases` 计数；关闭时 `.dat` 字节不变 | ✅ `alias_test.go#TestVAliasCodeTable`、`alias_test.go#TestCanDeriveVAliasTable`、`builder_parser_test.go#TestBuilderAliasVDefaultOffByteStable` |
> | AC-F23 | 打包预算 `MaxTotalEntries` | 仅 `AliasV && >0` 生效；成本按规范化拼音判定；按预算拆分 ExtendedRatio；余 1 遇 2 立即停止；最终写入严格 ≤ 预算 | ✅ `budget_test.go#TestRowCostTable`、`valias_release_test.go#TestBuildReleasesFileSuffix` |
