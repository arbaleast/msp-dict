---
title: "mschxudp 二进制格式与档位契约规范"
linkTitle: "二进制格式 (mschxudp)"
weight: 90
description: "mschxudp 字节布局、Profile 参数与候选位分配（AC-F01～F23）"
aliases: ["/docs/specs/format/"]
---

> 状态：已实现 — 对应包 `internal/format`、`internal/mschxudp`（builder / parser / validator）、`internal/profile`。
> 本文只描述**字节级格式、档位参数以及写入 DAT 前的选词/配额/排序契约**；五阶段流水线规则见 [构建五阶段](build.md)，Canary 四维见 [校验与 Canary](validate.md)，源合并规则见 [合并规则与输出](merge/rules.md)。

## 1. 格式定位与边界

[稳定契约]

### 1.1 格式定位

`mschxudp` 是 Windows 10/11 微软拼音「用户自定义短语」的二进制容器格式。本页是字节布局、档位参数与构建排序的唯一权威页，目标是不依赖源码注释或历史文档即可实现等价的读写与校验器；当前 Go 常量与入口函数映射集中在 §5。

### 1.2 明确非目标（Non-Goals）

- **不覆盖 `ChsPinyinUDL.dat` / `ChsPinyinEUDPv1.lex`**：前者是自学习词库、后者是输入法私有短语库，都不属于本格式。
- **不做 G2P / 注音**：拼音由上游词库提供，格式层只做归一化与合法性校验。
- **不定义词源拉取、合并与 A-safe/B1 规则**：这些属于 Stage 1/2，见 [下载规格](download.md) 与 [合并规则与输出](merge/rules.md)；本页定义流入构建器之后的档位、选词与配额。
- **不定义 Canary 探针语义**：探针只是普通词条，四维核对流程见 [校验与 Canary](validate.md)。
- **不引入任何第三方依赖**：实现只用 Go 标准库。
- **文档分工**：[构建五阶段](build.md) 负责跨阶段入口与 Runbook；[diff](diff.md) 与 [patch](patch.md) 负责产物对比与叠加；[Issue #3 诊断](../archive/issue3-diagnosis.md) 是只读历史归因。

## 2. 二进制布局总览

[稳定契约]

### 2.1 总体结构与告警边界

文件由 Header、偏移表与记录区三段顺序构成，记录区内部严格首尾相接；`phrase_end` 指向记录区末尾，记录区之后若还有字节，只按告警处理，不属于记录区：

```mermaid
flowchart LR
  H["Header 0x00–0x3F<br/>固定 64 字节"] --> O["Offset Table<br/>0x40 起，4×N 字节"]
  O --> R["Records<br/>phrase_start .. phrase_end"]
  R --> F["文件实际末尾"]
  R -.->|phrase_end 小于文件长度：尾部多余字节| W["Parser warning / validator trailing_data warning"]
```

| 区间 | 区段 | 大小 / 约束 |
|---|---|---|
| `[0x00, 0x40)` | Header | 固定 64 字节 |
| `[0x40, 0x40+4N)` | Offset Table | `N` 个 uint32 LE，相对 `phrase_start` 的偏移 |
| `[phrase_start, phrase_end)` | Records | `N` 条变长记录，首尾相接无填充 |
| `[phrase_end, len(data))` | 尾部多余字节 | 存在时 parser 记 warning；validator 记 `trailing_data` warning |

- 全部多字节整数为 **Little-Endian**。
- 文件内**不存在**对齐填充：记录严格首尾相接，`offset[i+1] - offset[i]` 就是第 `i` 条记录的字节长度。
- `N = phrase_count`；正常构建满足 `phrase_start = 0x40 + 4N`。`phrase_end` 大于文件长度是截断损坏；小于文件长度是尾部多余字节告警。

### 2.2 Header 字节偏移表（0x00～0x3F）

| 偏移 | 长度 | 类型 | 字段 | 约束 / 取值 |
|---:|---:|---|---|---|
| `0x00` | 8 | ASCII bytes | magic | 字面量 `mschxudp`（8 字节，无 `\0`） |
| `0x08` | 4 | uint32 LE | flag | `0x00600002` |
| `0x0C` | 4 | uint32 LE | version | `1` |
| `0x10` | 4 | uint32 LE | phrase_offset_start | 必须为 `0x40` |
| `0x14` | 4 | uint32 LE | phrase_start | 正常为 `0x40 + 4 × phrase_count` |
| `0x18` | 4 | uint32 LE | phrase_end | 记录区结束；不得大于文件长度 |
| `0x1C` | 4 | uint32 LE | phrase_count | 词条数 `N`（uint32；`0` 表示空词库） |
| `0x20` | 8 | uint64 LE | timestamp | Unix 秒；有效范围 `0..2^32-1`，高 32 位为 0 |
| `0x28` | 24 | bytes | reserved | 必须全 0（`0x28`～`0x3F`） |

### 2.3 Entry 记录字节偏移表

以记录起点为 `start`，记录长度为 `size`：

| 相对偏移 | 长度 | 类型 | 字段 | 约束 / 取值 |
|---:|---:|---|---|---|
| `+0x00` | 4 | uint32 LE | entry magic | `0x00100010` |
| `+0x04` | 2 | uint16 LE | hanzi_offset | `18 + pinyin_bytes`，必须 `>= 18` 且为偶数 |
| `+0x06` | 1 | uint8 | position | 候选位 `1..9`（`9` 为最大值） |
| `+0x07` | 1 | uint8 | flag | 固定 `0x06` |
| `+0x08` | 4 | bytes | reserved | 必须全 0 |
| `+0x0C` | 4 | uint32 LE | record timestamp | `max(0, file_ts - 946684800)` 截断为 uint32；`0` 只产生 warning |
| `+0x10` | `hanzi_offset-18` | UTF-16LE | pinyin | 只允许 `a-z` 与 `'`，空串不允许；单元数 `<= 32` |
| `hanzi_offset-2` | 2 | bytes | split | `0x0000`，拼音与词条的分隔符 |
| `hanzi_offset` | `size - hanzi_offset - 2` | UTF-16LE | word | 词条不得为空；单元数 `<= 64` |
| `size-2` | 2 | bytes | terminator | `0x0000`，记录结尾 |

记录长度的唯一公式：

```text
entry_size = 16 + pinyin_bytes + 2 + word_bytes + 2
hanzi_offset = 18 + pinyin_bytes
```

其中 `pinyin_bytes = 2 × utf16_units(pinyin)`、`word_bytes = 2 × utf16_units(word)`。

### 2.4 文件体积与字段上限

| 约束 | 上限 / 规则 |
|---|---|
| 单文件字节数 | `2^32 - 1`（所有偏移为 uint32） |
| 词条数 | `(len(data) - 0x40) / 4` 是解析器允许的最大偏移表容量 |
| 单条 pinyin | 32 UTF-16 单元 = 64 字节 |
| 单条 word | 64 UTF-16 单元 = 128 字节 |
| 候选位 | 同一拼音下 `1..9`；第 10 条起截断或拒绝 |

## 3. Header、索引与词条编码

[稳定契约]

### 3.1 Header 约束与当前时间戳规则

- Header 必须至少 64 字节且前 8 字节严格等于 `mschxudp`；否则 parser 返回格式错误。
- `phrase_offset_start` 固定为 `0x40`；`phrase_start` 正常等于 `0x40 + 4N`，validator 对不一致报 `bad_phrase_start`。
- `phrase_end` 是记录区结束而不是“允许任意尾部数据”的字段：`phrase_end == len(data)` 时无告警；`phrase_end < len(data)` 时 parser 记 warning、validator 记 `trailing_data` warning；`phrase_end > len(data)` 或 `phrase_end < phrase_start` 属于结构损坏。
- 文件头 `0x20` 写 uint64 LE，但有效时间戳只在 `0..math.MaxUint32` 之间，`0x24～0x27` 的高 32 位必须为 0；validator 会报 `dirty_timestamp_high`。当前 builder 显式拒绝 `<0` 或 `>MaxUint32` 的输入时间戳。
- 记录 `+0x0C` 写 `uint32(file_ts - 946684800)`；`file_ts <= 946684800` 时写 0，validator 对记录时间戳 0 给出 content warning。

> 历史注记（已解决）：旧文档记录的“文件头写完整 64 位时间戳、记录时间戳却截断为 uint32”的张力已由现行 `NewBuilder` / `BuildChecked` 统一限制到 `uint32` 范围消除，高 32 位恒为 0；旧的 panicking `Build()` 已删除，调用方统一使用 `BuildChecked()`。

### 3.2 偏移表语义

| 项 | 约定 |
|---|---|
| `offset[i]`（`i = 0..N-1`） | 第 `i` 条记录相对 `phrase_start` 的字节偏移；`offset[0]` 必须为 `0` |
| 隐含哨兵 `offset[N]` | 不存在于文件，由 `phrase_end - phrase_start` 推出 |
| 单调性 | 必须非递减；解析器在 strict 模式遇到非单调直接报结构损坏，非 strict 模式记 warning 并停止后续解析 |
| 记录长度 | `size[i] = offset[i+1] - offset[i]`；`size <= 0` 或越界时 parser 返回损坏信息 |
| 偏移表容量 | `phrase_count` 不得超过 `(len(data) - 0x40) / 4` |

### 3.3 词条编码与 UTF-16LE

- 编码为 UTF-16LE；BMP 字符 1 单元，补充平面字符 2 单元（如 emoji `😀`、`𠀀`）。
- 解码失败条件：字节长度为奇数，或存在孤立代理项（高代理后未紧跟低代理、或低代理单独出现）。
- 空词条（`word_bytes == 0`）与空拼音均为非法记录；拼音只允许小写 `a-z` 与音节分隔符 `'`，不允许首尾 `'` 或连续 `''`。
- 词条最大 64 UTF-16 单元，拼音最大 32 单元；`position` 必须是同一拼音下的 `1..9`。
- 记录 `+0x08～+0x0B` 与 Header `0x28～0x3F` 是保留区，必须全 0。

### 3.4 序列化顺序

1. 计算 `phraseBytesLen = Σ entry_size`，得到 `phraseStart = 0x40 + 4N` 与 `phraseEnd`。
2. 一次性分配 `phraseEnd` 字节；零初始化保证保留区、分隔符与终止符为 0。
3. 写入 Header（含 uint64 小端时间戳，高 32 位为 0）。
4. 顺序写入偏移表，`offset[0] = 0`，后续为累计字节数。
5. 顺序写入每条记录：magic → `hanzi_offset` → `position` → `0x06` → record timestamp → pinyin → `0x0000` → word → `0x0000`。

## 4. 选词、配额、清洗与排序流水线

[稳定契约]

### 4.1 档位配置与默认值

| 档位 | 总条数上限 | 剔除单字 | 基础词最大单元 | 最低词频 | 扩展初始配额比例 | 扩展词长度范围 | 默认 v 别名 | 别名打包预算 |
|---|---:|---|---:|---:|---:|---|---|---:|
| `lite` | 200,000 | 是 | 8 | 0 | 0.15 | 2..5 | 关 | 200,000 |
| `standard` | 800,000 | 否 | 16 | 0 | 0.35 | 2..5 | 关 | 0 |
| `full` | 0（发布构建按不限处理） | 否 | 64 | 0 | 0 | 2..6 | 关 | 0 |

`full` 的 `Limit=0` 在 `build-releases` 中会转为“不限制”；直接向构建器传入显式 `Limit=0` 时按“选 0 条”处理，二者不能混淆。扩展词长度范围的 0 值回退为下界 `2`、上界 `6`；扩展初始配额比例 `<=0` 时不分配初始扩展名额（`full` 在无条数上限的路径中仍会接收全部满足长度过滤的行，见 §4.3）。

### 4.2 输入解析与入列过滤

`Builder.AddFromText` 按行读取 TSV（词、拼音、频次、来源），处理顺序如下：

1. 去除行尾换行与行首 BOM；跳过空行与 `#` 开头行（当前实现的单行扫描上限为 4 MiB，超限返回输入错误）。
2. 第 1 列 `word` 为空则整行丢弃；否则对 `word` 做首尾空白裁剪。
3. 第 2 列拼音归一化：去空白、转小写、去声调、`ü`/带调 `ü` 映射为 `v`；缺列视为空拼音，后续清洗阶段计 `empty_pinyin` 并拦截。
4. 第 3 列词频：缺列或不是整数时按 `1` 处理。
5. 第 4 列来源：缺列或为空时按 `base` 处理。
6. `MinFreq` 不为 `nil` 且 `freq < MinFreq` 时丢弃。
7. `source == "base"`：`ExcludeSingle` 且 UTF-16 单元数 `<2` 时丢弃；`MaxWordUnits` 不为 `nil` 且超限时丢弃。
8. 其他来源（扩展源）：UTF-16 单元数小于扩展下界或大于扩展上界时丢弃。
9. 每个通过的词条保持**输入行序**进入 `baseRows` 或 `extRows`，此阶段不排序；`AddFromText` 的返回值为后续选中的原始行数。

### 4.3 配额分配与选词

选词发生在清洗与排序之前，且严格保持行序。记基础源候选为 `baseRows`、扩展源候选为 `extRows`：

| 条件 | 基础源选择 | 扩展源选择 | 结果 |
|---|---|---|---|
| `AliasV && MaxTotalEntries > 0` | 先按 `ExtendedRatio` 给扩展源预算，再给基础源剩余预算；按成本累计 | 先按成本选扩展源；基础选完后若有余量，再从未选扩展源补足 | 走 §4.4 的打包预算规则 |
| `Limit` 为 `nil` 或 `<0` | 全部 `baseRows` | 全部 `extRows` | 不限制总条数 |
| 显式 `Limit == 0` | 空集 | 空集 | 不选任何行 |
| `Limit > 0` | `extCap` 确定后，取 `baseRows` 前段；基础不足时补入扩展源 | `extCap = min(int(Limit × ExtendedRatio), len(extRows))`；基础不足时从头补足剩余名额 | 最终行数最多 `Limit`，均按输入行序截取 |

- `ExtendedRatio` 只影响 `Limit > 0` 时的初始扩展名额；`ExtendedRatio <= 0` 时 `extCap = 0`，但基础源不足时仍可按“补足剩余名额”规则从 `extRows` 取行。
- 基础源与扩展源的候选都按**输入行序**截取，不是按词频排序后截取；`Limit` 表示选中的原始行数，不代表最终写入条数（后续清洗、别名与候选位截断仍可能减少）。
- `ExtendedMaxWordUnits` / `ExtendedMinWordUnits` 传入 0 时分别回退为 `6` / `2`。

### 4.4 别名打包预算（仅 `AliasV && MaxTotalEntries > 0`）

`TextFilterOptions.MaxTotalEntries` 在 `Builder.AliasV==true && MaxTotalEntries>0` 时启用；其他情况完全走 §4.3 的普通配额路径。

- **单行成本**：对第 2 列拼音做归一化；仅当拼音合法、词条满足 `CanDeriveVAlias` 且拼音含 v 别名模式时，成本为 `2`（该行会派生一条别名），否则为 `1`。
- **预算顺序**：`extBudget = int(float64(MaxTotalEntries) * ExtendedRatio)`；先按成本从 `extRows` 选至 `extBudget`，再按剩余预算从 `baseRows` 选，最后若还有余量则从剩余 `extRows` 补足。
- **停止规则**：遇到剩余预算小于当前行成本时立即停止该序列选词，不跳过当前行去捞后面的低成本行；`Limit > 0` 时同时约束选中行数。
- **严格上界**：最终写入记录数（原始行 + 派生别名）不超过 `MaxTotalEntries`；`lite` 发布档配置 `MaxTotalEntries=200000`，因此正常 `lite` 构建可严格控制总量。
- **Canary 配合**：Canary 探针在预算之外追加；发布构建会先从 `MaxTotalEntries` 中扣除探针条数（下限为 0），避免探针突破上限；`build --with-canary` 采用同一扣除逻辑。开启 `--with-canary --v-alias` 时仍属于特殊组合，`selected` / `normal_entry_count` 不变式只在未开 `--v-alias` 时成立。

### 4.5 清洗、去重与候选位分配

`Builder.prepareEntries` 对选中的行执行以下固定顺序（命中即 `continue` 并记入 `BuildStats.Reasons`）：

| 顺序 | 检查 | reason key | 中文标签 |
|---:|---|---|---|
| 1 | UTF-8 非法 / 含孤立代理项 rune | `unpaired_surrogate` | 孤立 UTF-16 代理项 |
| 2 | 词为空 | `empty_word` | 空词条 |
| 3 | 归一化后拼音为空 | `empty_pinyin` | 空拼音 |
| 4 | 词或拼音含 NUL / 控制字符（`<0x20`、`0x7F`） | `illegal_char` | 含控制字符/NUL |
| 5 | 拼音非法（非 `a-z`/`'`、首尾 `'`、连续 `''`） | `invalid_pinyin` | 非法拼音字符 |
| 6 | 拼音超 32 单元 | `code_too_long` | 拼音超长(>32) |
| 7 | 词超 64 单元 | `word_too_long` | 词条超长(>64) |
| 8 | `(code, word)` 重复 | `duplicate`（不计入 `Skipped`） | 重复(拼音+词) |

- 去重键为 `(归一化拼音, 去除首尾空白后的词)`；`BuildStats.Skipped` 累计除 `duplicate` 外的全部拦截数，`Accepted` 为最终写入条数（含别名的最终集合在展开后计入）。
- **Frequency 模式**：重复键保留较大 `freq`；`source` 保留首条并让 `base` 优先（即使扩展源先到，后到的 base 也会把来源标记修正为 base）。
- **Position 模式**：重复键保留首次出现的候选位，后续计 `duplicate` 丢弃。
- **排序与候选位**：

```text
frequency: sort key = (code 升序, extFlag 升序[base=0 < ext=1], freq 降序, runeLen 升序, word 升序)
position:  sort key = (code 升序, pos 升序, runeLen 升序, word 升序)
```

  - frequency 模式按 `code` 分组连续编 `position = 1..9`；`position > 9` 丢弃并计 `candidate_overflow`，不钳位、不循环。
  - position 模式要求输入 `pos` 在 `1..9`；`pos < 1` 计 `invalid_position`，`pos > 9` 计 `candidate_overflow`，同 `(code, pos)` 冲突保留先入列者并计 `duplicate_position`。
  - 两次构建在同一输入下结果确定；同一 `(code, word)` 去重后排序键唯一，不受 map 遍历顺序影响。

<a id="35-可选-v-别名展开v-alias-默认关闭"></a>

### 4.6 可选 v 别名展开（v-alias，默认关闭）

开启 `AliasV` 后，构建器在候选位分配**之后**为含 `ju`/`qu`/`xu`/`yu` 子串且满足门禁的词条额外派生一条全替换别名（例如 `jue→jve`、`juan→jvan`、`jun→jvn`）：

- **替换规则**：`ju→jv`、`qu→qv`、`xu→xv`、`yu→yv`，单趟全替换（`quju→qvjv`、`ju'an→jv'an`）；每个词条最多生成 1 条别名，不做 `2^k-1` 组合展开。
- **幂等与门禁**：替换后与原 code 相同不生成；要求词条含 CJK 且不含 ASCII 或全角拉丁字母（`Jupyter笔记`、`Ｊｕｐｙｔｅｒ笔记` 不派生），避免误改中英混排词。
- **去重与位次守卫**：`(aliasCode, word)` 已存在则跳过；只要目标 code 组收到别名，就按当前模式重排并截断到 9。frequency 模式中别名与既有条目按词频竞争；position 模式中原条目在同位冲突必胜，被丢弃的是别名并计 `candidate_overflow`，原组有空档时别名可继承空档。
- **统计**：`BuildStats.Aliases` 记录最终写入的别名条数（被截断的不计）；`Accepted` 为含别名的最终写入条数，被截断的别名同时反映在 `Skipped`（与原词条拦截同口径）。
- **默认零回归**：`AliasV == false`（三档内置 profile 均为 `false`）时不进入展开路径，`.dat` 产物与未实现该功能前逐字节一致；`build_summary.json` 会新增 `"aliases": 0` 键，JSON 侧不属于逐字节一致。
- **总量边界**：普通构建在别名展开前受 `Limit` 约束，别名不挤占原始选词配额；`lite` 发布构建通过 `MaxTotalEntries=200000` 覆盖别名成本，正常产物总量不超过 20 万。`--with-canary --v-alias` 同时开启时探针在预算之外追加，属于可越界的特殊组合；旧文档记载的裸 `--v-alias` 约 `+15%` 超线只适用于不使用打包预算的历史路径，已不再代表正常发布构建。

### 4.7 异常处理：静默跳过 / warning / fatal

| 场景 | Builder | Parser（strict=false） | Parser（strict=true） | Validator |
|---|---|---|---|---|
| 空词条 / 空拼音 / 非法字符 / 超长 | 跳过并计数 | —（合法文件不会出现） | — | `content` error（`empty_word` 等） |
| `(code,word)` 重复 | 去重（计 `duplicate`） | 逐条返回，不去重 | 同左 | `content` error `duplicate_entry` |
| 候选位 `> 9` | 丢弃（`candidate_overflow`） | 记录照常返回 | 同左 | `content` error `position_out_of_range` |
| 文件 `< 64` 字节 / magic 错 | — | fatal `FormatError{format}` | fatal | `format` error → exit 2 |
| `phrase_count` 超出可容纳范围 | — | fatal `corruption` | fatal | `corruption` → exit 3 |
| 偏移表非单调 | — | warning + 停止后续解析 | fatal `corruption` | `corruption` |
| 单条记录越界 / 解析失败 | — | warning + `InvalidEntries++`，跳过该条 | fatal `corruption` | `corruption` |
| `phrase_end < len(data)` | — | warning（尾部多余字节） | 同左（仅 warning） | `trailing_data` warning |
| `phrase_end > len(data)` / 小于 `phrase_start` | — | 结构损坏 warning 或 fatal | fatal `corruption` | `corruption` error |
| 记录时间戳为 0 | 写 `0`（当 `file_ts <= 946684800`） | 不检查 | 不检查 | `content` warning |
| 保留区非 0 | 永不产生（零初始化） | 不检查 | 不检查 | `format` error（`dirty_reserved`） |

`Validator.ExitCode()` 优先级：`format`(2) → `corruption`(3) → `content`(4) → `0`；`--strict` 只影响 CLI 层“warning 是否也算失败”，不改变上述分类。

## 5. 当前实现参考

[当前实现]

### 5.1 Go 常量、类型与入口

| 位置 | 符号 / 值 | 对应契约 |
|---|---|---|
| `internal/format/spec.go` | `Magic = "mschxudp"`、`HeaderSize = 0x40`、`HeaderFlag = 0x00600002`、`HeaderVersion = 1`、`PhraseOffsetStart = 0x40` | Header 与偏移表常量 |
| `internal/format/spec.go` | `EntryMagic = 0x00100010`、`EntryHeadBase = 16`、`EntryFlag = 0x06`、`EntryHanziOffsetBase = 18`、`EntrySplit = 0x0000` | Entry 记录布局 |
| `internal/format/spec.go` | `MaxCodeUnits = 32`、`MaxWordUnits = 64`、`MaxCandidatePosition = 9`、`Epoch2000Unix = 946684800` | 字段上限与时间戳纪元 |
| `internal/profile/profile.go` | `Profile`、`DefaultProfile = "lite"`、`Names()`、`Get(name)` | 三档策略与档位名 |
| `internal/mschxudp/builder.go` | `Builder`、`NewBuilder`、`AddFromTextFile`、`AddFromText`、`BuildChecked`、`prepareEntries`、`expandVAliases`、`rankGroup` | 选词、清洗、排序与序列化入口 |
| `internal/mschxudp/parser.go` / `validator.go` | `Parser`、`ParseBytes`、`readPhrase`；`DatValidator`、`ValidationReport` | 读取、结构/内容校验 |
| `internal/mschxudp/canary.go` | `ResolveProbes`、`BuildManifest`、`LocateProbes`、`CanaryChecker` | 探针与 manifest 实现 |

### 5.2 `profile.Profile` 字段语义

| 字段 | 类型 | 语义 |
|---|---|---|
| `Name` | `string` | 档位名，`lite` / `standard` / `full` |
| `Label` | `string` | 展示名 |
| `Limit` | `int` | 总词条上限；`<=0` 表示不限（`full` 使用 `0`） |
| `ExcludeSingle` | `bool` | 是否剔除单字词 |
| `MaxWordUnits` | `int` | 基础源词条最大 UTF-16 单元数 |
| `MinFreq` | `int` | 来源词频下限（`0` 表示不过滤） |
| `ExtendedRatio` | `float64` | 扩展源初始配额比例；`<=0` 不给初始配额 |
| `ExtendedMaxWordUnits` | `int` | 扩展源词条最大单元数 |
| `ExtendedMinWordUnits` | `int` | 扩展源词条最小单元数 |
| `AliasV` | `bool` | 是否派生 v 别名；三档内置值均为 `false` |
| `MaxTotalEntries` | `int` | 别名模式打包预算；仅 `AliasV && >0` 生效，当前 `lite=200000`，其余为 `0` |

### 5.3 `mschxudp.TextFilterOptions` 字段

| 字段 | 类型 | 缺省行为 |
|---|---|---|
| `MinFreq` | `*int` | `nil` 不过滤 |
| `ExcludeSingle` | `bool` | 仅作用于 `source == "base"` 的行 |
| `MaxWordUnits` | `*int` | `nil` 不限制 |
| `Limit` | `*int` | `nil` 或 `<0` 表示不限；显式 `0` 表示一条都不要 |
| `ExtendedRatio` | `*float64` | `nil` 或 `<=0` 时初始扩展配额为 0 |
| `ExtendedMaxWordUnits` | `int` | 传 `0` 时回退为 `6` |
| `ExtendedMinWordUnits` | `int` | 传 `0` 时回退为 `2` |
| `MaxTotalEntries` | `int` | 仅 `AliasV==true` 且 `>0` 时生效；`0` 禁用预算并走普通配额 |

### 5.4 CLI 到构建字段映射

| 命令 | 关键 flag / 参数 | 对应字段或行为 |
|---|---|---|
| `msp-dict build` | `--profile`、`--limit`、`--min-freq`、`--max-word-chars`、`--exclude-single`、`--rank-mode`、`--v-alias`、`--max-total-entries` | 单档构建；`--rank-mode` 取 `frequency`（默认）或 `position`；`--max-total-entries <0` 使用档位值，`0` 禁用预算 |
| `msp-dict build-releases` | `--profiles`、`--with-canary`、`--canary-only`、`--no-validate`、`--v-alias`、`--file-suffix` | 逐档通过 `profile.Get(name)` 套用策略；`--file-suffix` 用于变体命名；`full` 与 `--with-canary` 组合返回错误 |
| `msp-dict gen-release-notes` | `--valias-summary` | 传入且文件存在时追加 `*-valias.dat` 变体小节；不传时正文不变 |
| `msp-dict validate` | `--strict`、`--json`、`-n` | 见 §4.7 与 [校验与 Canary](validate.md) |

## 6. 限制、历史变更与验收矩阵

[稳定契约]

### 6.1 现行限制与已修复历史

1. **全内存模型**：`BuildChecked()` 一次性分配 `phraseEnd` 字节；parser 一次性读取并构造 `Entries` 切片。220 万词条单文件约 120 MB，解析常驻内存约为文件体量的 3～5 倍。要支持更大词库必须修改格式版本，不能只改常量。
2. **上限即格式上限**：偏移是 uint32，单文件不能超过 4 GiB，`phrase_count` 也是 uint32。`validateBinaryBounds` 在构建期显式校验 `phrase_count`、偏移表终点与总字节长度不超过 `math.MaxUint32`，超限由 `BuildChecked()` 返回错误；旧的 panicking `Build()` 已删除。
3. **时间戳双轨与上限契约**：文件头 `0x20` 写 uint64，但仅低 32 位有效且高位恒为 0；记录 `+0x0C` 写 uint32（2000 纪元秒）。`NewBuilder` 与 `BuildChecked` 均拒绝 `fileTS < 0 || fileTS > math.MaxUint32`，`fileTS <= 946684800` 时记录时间戳写 0。
4. **字段命名与校验职责分工**：`internal/format/spec.go` 把记录 `+0x08` 定义为 `reserved(4, must be 0)`，与 validator 的 `dirty_entry_reserved` 一致；parser 负责二进制结构可读性（`hanzi_offset`、`0x0000` 边界），validator 负责拼音 32 单元 / 词条 64 单元等语义合规（strict 解析通过的文件仍可能被 `validate` 判退出码 `4`）。
5. **改格式的联动清单**：`internal/format/spec.go`（常量）→ `builder.go`（写）→ `parser.go`（读）→ `validator.go`（校验）→ `format/spec_test.go` + `builder_parser_test.go`（断言）。缺一处就会出现“自产自拒”。
6. **已修复历史注记**：早期的 timeStamp 高位张力与 panicking `Build` 已移除；早期“无预算 v-alias 会让 `lite` 超过 20 万”的记载仅保留为历史说明，当前发布构建通过 `MaxTotalEntries` 预算约束正常档位，Canary 探针是唯一明确记录在外的特殊组合。

### 6.2 AC-F 验收索引

覆盖统计：**23 条全部由现有单测覆盖（AC-F01～AC-F23）**。下表测试定位均为真实存在函数；括号中的 `[当前实现]` 表示测试函数名属于实现锚点，行为契约以左侧断言为准。

| 编号 | 场景 | 核心断言 | 测试定位（[当前实现]） |
|---|---|---|---|
| AC-F01 | 常量表与格式上限 | magic/flag/version/offset/上限逐项匹配 | `internal/format/spec_test.go#TestSpecConstants` |
| AC-F02 | UTF-16 单元计数 | BMP 1 单元、补充平面 2 单元、混合计数 | `internal/format/spec_test.go#TestUTF16UnitsTable` |
| AC-F03 | UTF-16LE 编解码 | 往返一致；奇数字节/孤立代理项解码失败 | `internal/format/spec_test.go#TestEncodeDecodeUTF16LETable` |
| AC-F04 | 拼音归一化与合法性 | 去空格/小写/去调/`ü→v`；否则 `IsValidPinyin=false` | `internal/format/spec_test.go#TestNormalizeAndValidatePinyinTable` |
| AC-F05 | 控制字符与代理项判定 | NUL/`<0x20`/`0x7F`/孤立代理项命中 | `internal/format/spec_test.go#TestForbiddenAndSurrogateTable` |
| AC-F06 | Builder 模式校验 | 未知 rank mode 报错；空串默认 `frequency` | `internal/mschxudp/builder_parser_test.go#TestNewBuilderValidation` |
| AC-F07 | Frequency 排序与确定性 | base 先于 ext；重复取大 freq；两次 Build 字节相同 | `internal/mschxudp/builder_parser_test.go#TestBuilderFrequencyAndPositionModes` |
| AC-F08 | Position 模式边界 | `0`→`invalid_position`、`10`→`candidate_overflow`、同位置→`duplicate_position` | `internal/mschxudp/builder_parser_test.go#TestBuilderFrequencyAndPositionModes` |
| AC-F09 | 清洗原因表 | 空词/空拼音/非法拼音→对应 reason 计数 | `internal/mschxudp/builder_parser_test.go#TestBuilderCleaningTable` |
| AC-F10 | 文本过滤与配额 | `MinFreq`/单字/长度/`ExtendedRatio`/补足名额 | `internal/mschxudp/builder_parser_test.go#TestAddFromTextFileQuotasAndFilters` |
| AC-F11 | 损坏文件拒收不 panic | 过小/魔数/词条数/偏移越界/非单调/记录魔数/孤立代理项→正确 `FormatError.Category` | `internal/mschxudp/builder_parser_test.go#TestParserMalformedInputsNoPanic` |
| AC-F12 | 尾部多余字节 | strict 不报错但记 warning | `internal/mschxudp/builder_parser_test.go#TestParserMalformedInputsNoPanic` |
| AC-F13 | 真实 Windows 样本 | `testdata/mschxudp_wubi_sample.dat` 可解析且条数正确 | `internal/mschxudp/builder_parser_test.go#TestParserRealWubiSampleFixture` |
| AC-F14 | 校验器退出码与容器识别 | `0/2/3/4` 分类；非 mschxudp 容器给提示 | `internal/mschxudp/validator_canary_test.go#TestValidatorExitCodesAndContainers` |
| AC-F15 | Profile 三档取值 | 三档字段与 `Describe()`；未知档位报错 | `internal/profile/profile_test.go#TestProfilesConfig`、`TestGetInvalidProfile` |
| AC-F16 | Round-Trip 字节级断言 | Header 各字段、`hanzi_offset`、偏移表首项、`entry_size` 公式逐字节校验 | `internal/mschxudp/builder_parser_test.go#TestAC_F16_BuildRoundTripByteLayout` |
| AC-F17 | 空词库（0 条） | 64 字节文件，`phrase_start == phrase_end == 0x40`，解析 0 条无 warning | `internal/mschxudp/builder_parser_test.go#TestAC_F17_EmptyDictionary64Bytes` |
| AC-F18 | uint32 溢出边界 | 超上限明确报错而非静默截断 | `internal/mschxudp/builder_parser_test.go#TestAC_F18_Uint32BoundsOverflow` |
| AC-F19 | 时间戳边界校验 | `<0` 或 `>MaxUint32` 被拒；上限值通过 validator | `internal/mschxudp/builder_parser_test.go#TestAC_F19_TimestampBounds` |
| AC-F20 | 同拼音候选位截断 | 第 10 条起丢弃并计 `candidate_overflow`（不钳位） | `internal/mschxudp/format_layout_test.go#TestAC_F20_CandidateOverflowTruncation` |
| AC-F21 | 文本过滤与配额边界 | `Limit=0` 选 0 条；配额不足由基础补足；长度 0 值回退 2..6 | `internal/mschxudp/format_layout_test.go#TestAC_F21_TextFilterBoundaries` |
| AC-F22 | v 别名展开（opt-in） | 全替换无组合展开、幂等、CJK/拉丁门禁、位次复制/冲突重排、多来源合流守卫、`Aliases` 计数；关闭时 `.dat` 字节不变 | `internal/format/alias_test.go#TestVAliasCodeTable`、`TestCanDeriveVAliasTable`；`internal/mschxudp/builder_parser_test.go#TestBuilderAliasVDefaultOffByteStable` |
| AC-F23 | 打包预算 `MaxTotalEntries` | 仅 `AliasV && >0` 生效；成本按规范化拼音判定；按预算拆分 ExtendedRatio；余 1 遇 2 立即停止；最终写入严格 ≤ 预算 | `internal/mschxudp/budget_test.go#TestRowCostTable`、`TestSelectRowsByBudgetStopsAtInsufficientRemainder`、`TestAddFromTextFileBudgetUpperBound`；`internal/pipeline/valias_release_test.go#TestBuildReleasesFileSuffix` |
