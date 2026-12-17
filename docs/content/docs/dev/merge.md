---
title: "词库合并规格"
linkTitle: "合并与排序"
weight: 60
description: "词级合并、B1 降级、A-safe 读音权威与合并元数据（AC-M01~M23）"
aliases: ["/docs/specs/merge/"]
---

> 状态：已实现 — 对应包 `internal/pipeline`（`merge.go`、`merge_test.go`）与 CLI `msp-dict merge`。
> 本文覆盖「基础源读入 → 词级合并 → B1 降级 → A-safe 过滤 → 扩展打分 → 写出 `msp_full.txt` / `msp_full.meta.json`」全链路；阶段 3 的三档截断与二进制编码见 [FORMAT.md](format.md)。

---

## 1. 定位与明确非目标

本节说明合并阶段的职责与不覆盖的边界。

### 1.1 定位

把 31 个 Rime 基础源、2 个扩展 YAML 与 `.cache/scel/*.scel` 合并成**单一 TSV 全量词表**，并落盘可复现的元数据。合并阶段的输出是阶段 3（三档裁剪 + `mschxudp` 编码）的唯一输入。

### 1.2 明确非目标（Non-Goals）

- **不做 G2P / 自动注音**：拼音完全来自上游词库；没有拼音的行不参与写盘（见 §3.7）。
- **不做档位裁剪**：`lite`/`standard`/`full` 的 `Limit`、`ExcludeSingle`、`ExtendedRatio` 在阶段 3 生效（[FORMAT.md](format.md) §3）。
- **不含 B2 跨源词频对齐**：B2 已作为可选开关实现（`merge --freq-mode=b2`，默认 `b1`），契约见 [B2_RANKING.md](b2-ranking.md)；本文只描述默认路径。
- **不做二进制编码**：`msp_full.txt` 之后的一切由 builder 负责。
- **不注入 Canary 探针**：探针在阶段 3 的 `buildCanaryRelease` 注入，合并产物永远不含探针（见 §3.9）。
- **文档分工**：[构建五阶段](build.md)负责流水线总览；[二进制格式](format.md)负责字节布局；[校验与 Canary](validate.md#7-操作手册与排障)负责探针验活；[B2 对齐实验](b2-ranking.md)是默认关闭的可选通道；[diff](diff.md) 与 [patch](patch.md) 负责产物对比与叠加。
- **不做 v-alias 展开**：别名展开、别名去重键 `(aliasCode, word)`、撞位守卫 `rankGroup` 与 `MaxTotalEntries` 预算拆分均属于阶段 3 builder 职责，与 Stage 2 正交解耦，详见[二进制格式](format.md)第 3.5 节「可选 v 别名展开」与第 3.6 节「打包预算 MaxTotalEntries」。

---

## 2. 输入 / 输出精确契约

输入源与输出文件共同定义合并阶段的契约。
```mermaid
flowchart LR
  A[基础源 31] --> C{解析与清洗}
  B[扩展源 2 + SCEL] --> C
  C --> D[词级 max + B1 + A-safe]
  D --> E[msp_full.txt]
  D --> F[msp_full.meta.json]
```


### 2.1 输入源清单

**基础源（`MergeBaseFiles()` 共 32 条 = 31 个必选 + 1 个可选，顺序即读入顺序）**

| 组 | 数量 | 文件 |
|---|---|---|
| rime-ice | 5 | `rime-ice_base.txt`、`rime-ice_ext.txt`、`rime-ice_tencent.txt`、`rime-ice_8105.txt`、`rime-ice_others.txt` |
| rime-frost | 27（26 必选 + 1 可选） | `rime-frost_base.txt`、`_ext`、`_8105`、`_others`、`_food`、`_idiom`、`_history`、`_medication`、`_computer`、`_sport`、`_geography`、`_exthot`、`_game`、`_music`、`_media`、`_animal`、`_chess`、`_chess2`、`_composite`（**可选**）、`_industry_product`、`_inputmethod`、`_literature`、`_name`、`_name2`、`_place`、`_shulihua`、`_luna_pinyin`（按 `MergeBaseFiles()` 顺序，扩展名为 `.txt`） |

- **合计**：5 + 27 = 32 条配置项；其中 `rime-frost_composite.txt` 为可选，其余 **31 个必选**。
- **可选源**：`IsOptionalMergeFile("rime-frost_composite.txt")` 为 `true`，缺失/空文件时**静默跳过**；其余 31 个必选源缺失任一即报错（§3.8）。
- **扩展源（2 个，`MergeExtendedFiles()`）**：`ext-moegirl.dict.yaml`（`Source=moegirl`）、`ext-zhwiki.dict.yaml`（`Source=wiki`）。
- **SCEL 源**：`<cache>/scel/*.scel`，按字典序 glob；`Source` 固定为 `sogou`。

### 2.2 MergeOptions 与 CLI

| `MergeOptions` 字段 | CLI flag | 默认 | 语义 |
|---|---|---|---|
| `CacheDir` | `--cache` | `.cache` | 词源目录；不存在则读文件失败并报错 |
| `OutputDir` | `--output` | `.tmp` | 输出目录（不存在会 `MkdirAll`） |
| `ChangelogPath` | `--changelog` | `.tmp/merge_changelog.md`（CLI 层） | 合并统计 Markdown 路径；空串表示不写 |
| `NoExtended` | `--no-extended` | `false` | 完全跳过扩展 YAML 与 SCEL |
| `StrictExt` | `--strict-ext` | `false` | 扩展 YAML 缺失、空文件或解析失败，以及 SCEL 损坏/解析失败时，由「告警或静默跳过」升级为**返回错误** |
| `FreqMode` | `--freq-mode` | `b1` | `b1` 保持存量行为（正式产线）；`b2` 为实验通道（见 [B2_RANKING.md](b2-ranking.md)） |

返回值为**可写入行数** `usableCount`（不等于读入总数）；错误一律 `return 0, err`，CLI 映射为退出码 `1`。

### 2.3 输出词表 msp_full.txt

- 编码 UTF-8、无 BOM、`\n` 换行（`bufio.Writer` 逐行写入）；写盘前校验 `utf8.ValidString`，输入首 BOM 在解析时剥离（AC-M22）。
- 每行固定 4 列、`\t` 分隔：`词条 \t 拼音 \t 词频 \t 来源`。
  - 拼音为**归一化后**形式（去空格/小写/去调/ü→v），基础行与扩展行统一口径（AC-M22）。全工具链拼音归一化的唯一权威入口为 `format.NormalizePinyin`；各阶段在写入前统一再次调用该函数，且保持幂等，不存在第二套归一化实现。
  - 来源取值：`base` / `moegirl` / `wiki` / `sogou`。
  - 归一化边界输入的处理口径见下表。

| 输入形态 | 处理口径 |
|---|---|
| 空字符串或纯符号 | 归一化后为空或通不过 `IsValidPinyin`，按 `empty_pinyin` 或 `invalid_pinyin` 丢弃并计入统计 |
| 连续 ASCII 空格 `U+0020` | 折叠去除，例如 `zhong   guo` 归一化为 `zhongguo` |
| Tab 字符、全角空格、非 ASCII 拉丁字符 | 不折叠，归一化后通不过 `IsValidPinyin`，按 `invalid_pinyin` 丢弃 |
| 超 32 个 UTF-16 单元的拼音 | 阶段 3 builder 丢弃并计 `code_too_long`，不属于 Stage 2 职责 |
- **行序**：先全部基础源行，再全部扩展行。
  - 基础行由 `MergeBase` 按**词级最大词频降序**稳定排序（同频次保持首次出现顺序）；
  - 扩展行按 §3.6 的综合得分降序。
  - 因此文件顺序**不代表**最终候选位顺序——候选位在阶段 3 重新分配。
- **写盘过滤**：仅写 `Pinyin != "" && Freq >= WritableMinFreq(=1)` 的行；纯词频行（`Pinyin==""`）与 `Freq<1` 的行被丢弃，但仍计入 `merged_entries`。

### 2.4 msp_full.meta.json 完整 Schema

缩进 2 空格；时间统一 `time.RFC3339` UTC；文件无尾换行。

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `format` | string | 恒 `"msp-dict-merge-metadata/1"` |
| `generated_at` | string | 恒有 |
| `cache_dir` | string | 恒有（回显 `CacheDir`） |
| `freq_mode` | string | 恒有，`"b1"` 或 `"b2"` |
| `merged_entries` | number | 恒有，`len(merged)`（含无拼音行） |
| `writable_entries` | number | 恒有，`usableCount` |
| `sources` | array | 逐个 stat 成功且非空的源；**无源时序列化为 `[]`（恒为数组，不会是 `null`）** |
| `output` | object | `file`(`"msp_full.txt"`)、`size_bytes`、`sha256` |
| `merge_stats` | object | **仅在存在非零计数时出现**，目前唯一键为 `dropped_ext_bad_reading` |

`sources[i]`：`file`、`size_bytes`、`sha256`、`modified_at`(RFC3339)；`kind` 仅扩展源/SCEL 为 `"extended"`，基础源**省略该键**。

---

## 3. 确定性规则与边界

按解析、合并、打分的顺序逐条给出规则。

### 3.1 基础源行解析容错（ParseRimeContent）

先 `TrimSpace`，行级跳过：空行、`#` 开头、`---` 开头（含 `...` 头部分隔符之后才出现的数据）。随后按 `\t` 拆分：

| 列数 | 判定 | 结果 |
|---|---|---|
| `>= 3` | `Atoi(最后一列)` 成功且 `>= 0` 且词非空 | 记录 `(词, 第 2 列拼音, 频次)` |
| `>= 3` | 最后一列非数字 / 负数 / 词为空 | **整行静默跳过** |
| `== 2` | 第 2 列**不含数字**且词非空且首 rune `>= 0x4E00` | 记为拼音行，`Freq = 1` |
| `== 2` | 第 2 列为数字 | 记为纯词频行（`Pinyin = ""`） |
| `== 2` | 第 2 列为空串 | 走数字分支，`Atoi("")` 失败 → 跳过 |
| `1` 列 | — | 跳过 |

注意：`>= 4` 列的行仍以**最后一列**当频次，因此把 4 列 TSV（`词\t拼音\t频次\t来源`）直接喂给 merge 会被整体丢弃（来源列不是数字）。该行为由 AC-M18 锁定。

**超长行（> 4 MiB）**：`bufio.Scanner` 的 token 上限为 4 MiB，遍历结束后函数检查 `scanner.Err()`，非 `nil` 时**返回错误**（`解析 Rime 词源失败（单行可能超过 4 MiB 上限）: ...`），不再静默丢弃剩余内容；基础源解析失败会直接终止合并（AC-M19）。

**流式入口**：`ParseRimeFromReader(io.Reader)` 与 `ParseExtendedDictFromReader(io.Reader)` 是底层解析入口；`ParseRimeContent(string)` / `ParseExtendedDict(string)` 分别为其薄包装，逐行判定与错误文案不变。

### 3.2 词级最大词频合并（MergeBase）

- 主键 `word`：跨所有基础源取 `max(freq)`；`word` 首次出现顺序用于稳定排序。
- 读音键 `(word, NormalizePinyin(pinyin))`：同一读音保留**该读音自身的最大频次**；拼写取**最大频次对应的拼写**，同频时保留首次出现的拼写；不同读音全部保留（多音字不受影响）。
- 频次更新采用严格大于比较：同一 `(word, 归一化拼音)` 在多源重复出现时，仅正频次可覆盖已有记录；`Freq=0` 既不覆盖已有正频次，也不覆盖首条 `0` 记录（AC-M05、零频防护单测）。
- 无拼音行（`Pinyin==""`）只参与词级频次统计，产出一行 `Pinyin=""` 的记录。
- 输出行频次统一使用**词级 max**（不是读音级），随后按该值降序 `SliceStable`。

### 3.3 B1：恒定词频源降级

`IsConstantFreqSource(name)` 对 `rime-ice_tencent.txt`、`rime-ice_ext.txt`、`rime-frost_luna_pinyin.txt` 返回 `true`：文件读入后整表 `Freq` 覆盖为 `ConstantFreqFallback = 1`（`FlattenConstantFreq`，在 `ParseRimeContent` 之后、`MergeBase` 之前）。

- 目的：这三种源整表同一常量（100 / 100 / 多为 1），在「取最大词频」时会与真实语料的 100 段并列甚至压过 90 段。
- 口径区分：B1 常量源经 `FlattenConstantFreq` 降级后的 `Freq=1` 是可落盘频次，与上游原始 `Freq=0` 的写盘丢弃语义不同，不可混为一谈。
- **`BuildCharWeight` 按降级后的 1 计入**：权重来自 `log1p(freq)`，因此这三源对字频只贡献 `log1p(1)`，不被常量抬高。
- Bigram 模型只吃 `Freq >= 1` 的**基础合并行**（含纯词频行），与字频权重共享同一份降级口径。

> B2（可选 `--freq-mode=b2`）在 B1 之后、`MergeBase` 之前对基础源频次做跨源对齐；B1 三源在 B2 下豁免、不参与对齐。完整契约见 [B2_RANKING.md](b2-ranking.md)。

### 3.4 扩展源解析与清洗

- **YAML 扩展词典**（`ParseExtendedDict`）：只在 `...` 之后取正文，跳过空行与 `#`。要求 `>= 2` 列，多余列忽略。第 1 列词、第 2 列拼音（可含空格），**频次固定 1**，来源列由文件决定。解析阶段同样检查 `scanner.Err()`，超长行时默认打印 warning 并跳过该文件，`StrictExt` 时返回错误。
- 扩展词典流式入口为 `ParseExtendedDictFromReader(io.Reader)`；包装函数与非流式版本共享同一套解析规则。
- **SCEL**：`filepath.Glob(<cache>/scel/*.scel)` 按字典序；`crawler.NewScelParser().Load` 失败时默认打印 warning 并跳过该文件（`StrictExt` 时直接返回错误），频次沿用 SCEL 内记录值，来源 `sogou`。
- **`CleanExtended(word, pinyin)`** 统一过滤，任一不满足即丢弃：
  1. 词非空且**纯 CJK**（正则 `^[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{f900}-\x{faff}]+$`，不含扩展 B 区）；
  2. UTF-16 单元数落在 `[ExtMinUnits=2, ExtMaxUnits=6]`；
  3. `NormalizePinyin` 后通过 `IsValidPinyin`（仅 `a-z` 与 `'`，首尾无 `'`、无连续 `''`）。

### 3.5 A-safe：基础源读音权威（真值表）

权威集合 `baseReadings: map[word]set[code]`，只收 `Pinyin != "" && Freq >= WritableMinFreq(=1)` 的基础合并行。对每条扩展读音 `(word, code)`：

| # | 基础源该词有可落盘读音？ | `code` 在权威集合内？ | 判定 | 计入 |
|---|---|---|---|---|
| 1 | 是 | 是 | 与基础 `(word, code)` 重复 → 去重丢弃 | 无 |
| 2 | 是 | 否 | **拦截**（错音/幽灵读音） | `merge_stats.dropped_ext_bad_reading += 1` |
| 3 | 否（只有纯词频行，或全部读音 `Freq<1`） | — | 保留扩展读音 | — |
| 4 | 词条完全不存在（OOV） | — | 保留扩展读音 | — |

边界：`ConflictsWithBaseReading` 在权威集合为空、或该词不在集合中时**恒返回 false**（即不拦截）；基础源自身的多音字不受影响，因为它们在 `baseReadings[word]` 里是多个 code。

### 3.6 扩展打分与排序

对通过 A-safe 的扩展条目（同 `(word, code)` 先去重，**首次出现者胜出**）：

```
primary   = bigram.Score(word)        // 无 bigram（Total=0）时退化为 sumW/len
secondary = Σ charWeight[r] / len(runes)
若 primary > InvalidScore/2: primary -= PySaturationPenalty(1.2) * ln(1 + 同拼音基础词条数)
排序 key = primary 降序, secondary 降序, 词长(rune) 升序, word 升序, pinyin 升序
```

- 非基本区 CJK（`< 0x4E00` 或 `> 0x9FFF`）直接 `InvalidScore = -1000`；
- `BigramModel.Score` 用 `BigramLambda = 0.7` 插值，并按词长做偏置：2–3 字 `+0.2`、4 字 `+0.05`、≥5 字每多 1 字 `-0.15`；
- 扩展行**整体追加在基础行之后**，不参与基础行排序。

### 3.7 写盘过滤

`Pinyin == "" || Freq < 1` 的行不写入 `msp_full.txt`，但计入 `merged_entries`、不减少任何统计。`usableCount` 仅统计实际写出的行。若某词所有来源均为 `Freq=0`，合并仍产出 `Freq=0` 行，写盘时被过滤、不计入 `usableCount`，但保留在 `merged_entries` 中；产出顺序按首次出现顺序稳定，不受 Go map 遍历随机性影响（零频防护单测）。

### 3.8 异常分支矩阵

| 情形 | 默认 | `StrictExt=true` |
|---|---|---|
| 必需基础源缺失/空文件 | **返回错误**（列全部缺失文件名） | 同左 |
| `rime-frost_composite.txt` 缺失 | 静默跳过 | 静默跳过 |
| 扩展 YAML 缺失/空 | 静默跳过（不告警） | **返回错误** `缺少扩展源 <file>` |
| SCEL 解析失败 | stderr `Warning: 跳过损坏 SCEL ...` 后继续 | **返回错误** |
| 基础源解析失败（超长行等） | **返回错误**（终止合并） | 同左 |
| 扩展 YAML 解析失败（超长行等） | stderr `Warning: 解析扩展源 ... 失败（已跳过）` 后继续 | **返回错误** |
| `NoExtended=true` | 不读扩展 YAML、不 glob SCEL，`sources` 中不含扩展项 | 同左（优先级更高） |
| 输出目录不可写 / 元数据写失败 | 返回错误 | 同左 |

### 3.9 Canary 探针：合并阶段不注入

`merge.go` 中不存在任何探针常量或注入逻辑。合并产物里的词条完全来自上游；`cikutanzhen` / `zuiweitan` 仅在阶段 3 `buildCanaryRelease` 写入**独立的** `*_canary.dat`。因此「合并阶段防覆盖规则」的实际契约是：**合并不感知探针，也不存在被探针覆盖的可能**。

---

## 4. 非目标与性能红线

1. **全内存合并**：所有源先整体读入 `[][]RawEntry`，`MergeBase` 建 `wordFreq`/`wordPinyins`/`wordPyOrder` 三张 map，`MergeExtended` 再建 `existing`/`pinyinCount`/`extMap`/`scored`。220 万级词表时峰值内存约为原始文本的 3–5 倍，无流式模式。
2. **规模上限**：无显式上限常量；受阶段 3 的 uint32 偏移限制（单文件 ≤ 4 GiB）。
3. **单行上限**：`bufio.Scanner` 的 `max token` 为 4 MiB；超长行在 `ParseRimeContent` 与 `ParseExtendedDict` 中经 `scanner.Err()` 检查并返回错误，不静默丢弃剩余内容（见 §3.1、§5，AC-M19）。
4. 去重 Map 的键是 `(code, word)` 字符串对，词表越大 GC 压力越明显；不建议在合并阶段做逐条落盘。

---

## 5. 已知限制（锁定现状，非缺陷）

1. **4 列 TSV 会被整表丢弃**：`>= 3` 列时取**最后一列**当频次，`词\t拼音\t频次\t来源` 逐行 `Atoi` 失败后跳过，不报错（AC-M18 锁定）。把 `msp_full.txt` 喂回 `merge` 会得到空词表。
2. **扩展源缺失默认完全静默**：YAML 缺失只 `continue`，连 warning 都没有；只有 SCEL 损坏才打印 warning。CI 可能在缺扩展源的情况下产出「看起来正常」的档位。
3. **`--no-extended` 与「扩展全部缺失」在 meta 中不可区分**：两者都只留下基础源 `sources`。

> 已修复（不再列为隐患）：超长行静默截断（现返回错误，AC-M19）、`meta.sources` 为 `null`（现恒为 `[]`）。

## 6. 验收矩阵（AC-M）

覆盖统计：**23 条全部满足（AC-M01 ~ AC-M23）**，测试见 `internal/pipeline/merge_test.go`。

> [!NOTE]- 23 条验收矩阵（点击展开）
> | 编号 | 场景 | 预期 | 状态 |
> |---|---|---|---|
> | AC-M01 | 3 列 Rime 行解析 | 取词/拼音/频次，注释与 `---` 头跳过 | ✅ `merge_test.go#TestParseRimeAndExtendedClean` |
> | AC-M02 | 2 列拼音行 | 无数字第二列 → 拼音，`Freq=1` | ✅ `merge_test.go#TestParseRimeAndExtendedClean` |
> | AC-M03 | 2 列纯词频行 | 数字第二列 → `Pinyin=""`，保留频次 | ✅ `merge_test.go#TestParseRimeAndExtendedClean` |
> | AC-M04 | 非法/负频次行 | 3 列负数与 2 列负数均静默跳过 | ✅ `merge_test.go` `TestAC_M04_ThreeColumnNegativeFreq` |
> | AC-M05 | 词级 max + 多音保留 | 同词多读音全留，频次取该词在全部基础源中的最大值 | ✅ `merge_test.go` `TestAC_M05_CrossSourceMaxFreq`、`TestMergeBaseZeroFreqDoesNotOverride`、`TestMergeBaseAllZeroDeterministicOrder` |
> | AC-M06 | B1 三源降级 | 三源 `Freq`→1；非常量源不变 | ✅ `merge_test.go#TestParseRimeAndExtendedClean` |
> | AC-M07 | `BuildCharWeight` 口径 | 降级后按 `log1p(1)` 计 | ✅ `merge_test.go#TestParseRimeAndExtendedClean` |
> | AC-M08 | A-safe 四情形 | 重复去重 / 错音拦截计数 / 纯词频词保留 / OOV 保留 | ✅ `merge_test.go#TestMergeBasePolyphonicAndASafeAuthority` |
> | AC-M09 | 扩展 `(word,code)` 去重 | 与基础重复者不重复引入 | ✅ `merge_test.go#TestMergeBasePolyphonicAndASafeAuthority` |
> | AC-M10 | `RunMerge` 端到端 | 产出 txt + meta + CHANGELOG，meta 含 `dropped_ext_bad_reading` | ✅ `merge_test.go#TestRunMergeEndToEndAndMetadata` |
> | AC-M11 | 无拼音行不写盘 | `msp_full.txt` 不含纯词频词 | ✅ `merge_test.go#TestRunMergeEndToEndAndMetadata` |
> | AC-M12 | 必需基础源缺失 | 返回错误 | ✅ `merge_test.go#TestRunMergeEndToEndAndMetadata` |
> | AC-M13 | `--no-extended` | 扩展词不进入产物 | ✅ `merge_test.go#TestRunMergeNoExtendedAndStrictExt` |
> | AC-M14 | `StrictExt` + 损坏 SCEL | 返回错误；默认仅告警 | ✅ `merge_test.go` `TestRunMergeNoExtendedAndStrictExt`（先补齐两个扩展 YAML） |
> | AC-M15 | 可选源缺失 + meta Schema | 缺失不报错；`sources` 无源时为 `[]` | ✅ `merge_test.go#TestAC_M_metaSourcesEmptyIsArray`、`TestRunMergeEndToEndAndMetadata` |
> | AC-M16 | 扩展打分排序确定性 | `primary`→`secondary`→词长→word→pinyin；扩展行在基础行之后 | ✅ `merge_test.go#TestAC_M16_ExtendedScoringOrder` |
> | AC-M17 | 合并阶段不注入 Canary | 产物不含 `cikutanzhen`/`zuiweitan` | ✅ `merge_test.go#TestAC_M17_MergeDoesNotInjectCanary` |
> | AC-M18 | 4 列 TSV 输入 | 逐行跳过、不报错（现状锁定） | ✅ `merge_test.go#TestAC_M18_FourColumnTSVIsSkipped` |
> | AC-M19 | 超长行（>4 MiB） | 两个解析器均返回错误 | ✅ `merge_test.go#TestAC_M19_OverlongLineReturnsError` |
> | AC-M20 | `--changelog` 默认路径（P0-1） | 默认 `.tmp/merge_changelog.md`，不再默认覆盖仓库根 `CHANGELOG.md`；写失败必须返回错误 | ✅ `merge_test.go` `TestAC_M20_ChangelogDefaultAndWriteFailure` |
> | AC-M21 | 产物原子写与错误上抛（P0-2 / P1-4） | `msp_full.txt` 与 `msp_full.meta.json` 走同目录 `.part` + 原子 `rename`；`Fprintf`/`Close`/`sha256File`/`os.WriteFile` 错误必须返回；失败清理临时文件 | ✅ `merge_test.go` `TestAC_M21_AtomicOutputsAndSHAErrors` |
> | AC-M22 | 拼音归一化与编码校验（P1-1 / P1-2） | 写出前统一 `NormalizePinyin`；输入剥离首 BOM 并校验 `utf8.ValidString`，兑现「UTF-8、无 BOM」 | ✅ `merge_test.go` `TestAC_M22_NormalizeAndEncoding` |
> | AC-M23 | A-safe 去重口径与扩展源告警（P1-3 / P1-5） | `existing` 仅含 `Freq >= 1` 的可落盘基础行；非 `--strict-ext` 下扩展 YAML 缺失向 `stderr` 告警 | ✅ `merge_test.go` `TestAC_M23_ExistingWritableOnlyAndExtWarning` |
