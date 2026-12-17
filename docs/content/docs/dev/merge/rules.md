---
title: "词库合并：规则与输出契约"
linkTitle: "规则与输出"
weight: 62
description: "词级合并、B1/B2/RRF、A-safe、扩展打分排序、写盘过滤与 msp_full.meta.json 唯一字段表"
---

> 返回 [Merge 入口](_index.md)。本页是合并与输出规则的唯一归属；输入源清单、解析与清洗见 [输入与解析](sources.md)，验收证据见 [验证与限制](validation.md)，B2 数学推导见 [B2 频次对齐实验](../b2-ranking.md)。

---

## 1. 合并规则概述

[当前实现] 步骤入口与函数命名位于 `internal/pipeline/merge.go`；以下各节的业务口径适用于所有 `--freq-mode`。

`RunMerge(opts MergeOptions) (int, error)` 的顺序是：读必需基础源 → `ParseRimeFromReader` → B1 降级 → 可选 B2 对齐或 RRF 融合 → `MergeBase` → 读扩展 YAML/SCEL → `ParseExtendedDictFromReader`/SCEL 解析 → `CleanExtended` → `MergeExtended` → `writeFullTextAtomic` → `writeMergeMetadata` → `writeMergeChangelog`。任意一步返回错误时函数返回 `0, err`，CLI 映射为退出码 `1`。

本页描述这些步骤的业务口径；源文件缺失与告警升级规则见 [输入与解析](sources.md) 第 9 节。

---

## 2. 基础词库合并

[稳定契约]
词级与读音级的最大频次、稳定顺序和零频处理如下。

`MergeBase` 维护三张 map：`wordFreq`（词级最大频次）、`wordPinyins`（读音级最大频次与拼写）、`wordPyOrder`（首次出现顺序）。

- **词级 max**：主键 `word`，跨所有基础源取 `max(freq)`；`word` 首次出现顺序用于稳定排序。
- **读音级 max**：读音键 `(word, NormalizePinyin(pinyin))`，同一读音保留该读音自身的最大频次；拼写取最大频次对应的拼写，同频时保留首次出现的拼写；不同读音全部保留，多音字不受影响。
- **严格大于覆盖**：同一 `(word, 归一化拼音)` 在多源重复出现时，仅正频次可覆盖已有记录；`Freq=0` 既不覆盖已有正频次，也不覆盖首条 `0`（AC-M05 及零频防护单测）。
- 无拼音行（`Pinyin==""`）只参与词级频次统计，产出一行 `Pinyin=""` 的记录。
- 输出行频次统一使用**词级 max**，不是读音级 max；随后按该值降序 `SliceStable` 排序。
- 全零词表仍按首次出现顺序稳定产出，不受 Go map 遍历随机性影响（`TestMergeBaseAllZeroDeterministicOrder`）。

`BuildBaseReadings` 从基础合并结果中挑选 `Pinyin != "" && Freq >= WritableMinFreq(=1)` 的行构成 A-safe 权威集合；`ConflictsWithBaseReading` 在集合为空或词不存在时恒返回 `false`。

---

## 3. B1 频次降级

[稳定契约]
`--freq-mode b1` 是默认产线口径；常量频次源必须先降级再参与合并。

`IsConstantFreqSource(name)` 对 `rime-ice_tencent.txt`、`rime-ice_ext.txt`、`rime-frost_luna_pinyin.txt` 返回 `true`。`FlattenConstantFreq` 在 `ParseRimeFromReader` 之后、`MergeBase` 之前把这三源整表 `Freq` 覆盖为 `ConstantFreqFallback = 1`。

- 原因：这三源整表为同一常量（100 / 100 / 多为 1），直接取最大词频会与真实语料的 100 段并列甚至压过 90 段。
- 口径区分：降级后的 `Freq=1` 是可落盘频次；上游原始 `Freq=0` 的行会在写盘阶段丢弃，二者不可混为一谈。
- `BuildCharWeight` 按降级后的 `1` 计入，权重为 `log1p(1)`；Bigram 模型只吃 `Freq >= 1` 的基础合并行（含纯词频行），与字频共享降级口径。

---

## 4. B2 与 RRF

[稳定契约] `--freq-mode` 的合法取值与默认值固定如下；非默认通道的状态标签见对应条目。

`--freq-mode` 合法取值为 `b1`、`b2`、`rrf`，由 `NormalizeFreqMode` 归一化；非法值返回 `未知的 freq-mode: %q（可选: b1, b2, rrf）`。

- `b1`（默认）：保持存量行为，正式产线使用。
- [实验性] `b2`：跨源词频对齐的**实验通道**，在 B1 之后、`MergeBase` 之前执行；B1 三源豁免、不参与对齐。完整公式与审计字段见 [B2 频次对齐实验](../b2-ranking.md)。
- [已回退] `rrf`：倒数排名融合，代码已实现（`mergeRRF`，`internal/pipeline/merge.go`），CLI 接受该值；但按 [B2 频次对齐实验](../b2-ranking.md) 的评审结论已回退，**不推荐启用**。是否清理代码不属于本次文档重构范围。

`b2` 模式下 `msp_full.meta.json` 额外出现 `freq_alignment` 顶层对象；`b1`/`rrf` 不出现该键。字段表见第 10 节。

---

## 5. 多音字与读音保留

[稳定契约]
不同归一化读音全部保留，`baseReadings[word]` 可包含多个 code；写盘时同一词输出多行，每行一个读音。拼写按该读音最大频次对应的原始拼写选取，同频时取首次出现者。基础源内部的纯词频行不会抹掉已有读音行，只会贡献词级频次。

---

## 6. A-safe 读音权威

[稳定契约]
权威集合 `baseReadings: map[word]set[code]` 只收 `Pinyin != "" && Freq >= WritableMinFreq(=1)` 的基础合并行。对每条扩展读音 `(word, code)`：

| # | 基础源该词有可落盘读音？ | `code` 在权威集合内？ | 判定 | 计入 |
|---|---|---|---|---|
| 1 | 是 | 是 | 与基础 `(word, code)` 重复 → 去重丢弃 | 无 |
| 2 | 是 | 否 | 拦截（错音 / 幽灵读音） | `merge_stats.dropped_ext_bad_reading += 1` |
| 3 | 否（只有纯词频行，或全部读音 `Freq<1`） | — | 保留扩展读音 | — |
| 4 | 词条完全不存在（OOV） | — | 保留扩展读音 | — |

边界：`ConflictsWithBaseReading` 在权威集合为空、或该词不在集合中时恒返回 `false`。基础源自身的多音字互不影响，因为它们在 `baseReadings[word]` 中是多个 code。

---

## 7. 扩展词去重

[稳定契约]
- 去重键为 `(code, word)`；`existing` 映射只收录基础侧 `Freq >= 1` 的可落盘行（AC-M23）。
- 与基础侧 `(word, code)` 重复者不再引入；同一扩展 `(word, code)` 多次出现时**首次出现者胜出**（`extMap` 先写先赢）。
- `NoExtended=true` 时不加载扩展 YAML 与 SCEL，`existing` 之外不产生任何扩展候选；合并退化为纯基础词表，`sources` 中也不出现扩展项。
- 清洗规则（纯 CJK、2～6 UTF-16 单元、`IsValidPinyin`）属于输入侧，见 [输入与解析](sources.md) 第 8 节。

---

## 8. 扩展词打分

[稳定契约]
对通过 A-safe 与去重的扩展条目：

```text
primary   = bigram.Score(word)，Total=0 时退化为 sumW/len
secondary = Σ charWeight[r] / len(runes)
若 primary > InvalidScore/2: primary -= PySaturationPenalty(1.2) * ln(1 + 同拼音基础词条数)
排序 key = primary 降序, secondary 降序, 词长(rune) 升序, word 升序, pinyin 升序
```

- 非基本区 CJK（`< 0x4E00` 或 `> 0x9FFF`）直接给 `InvalidScore = -1000`。
- `BigramModel.Score` 用 `BigramLambda = 0.7` 插值；词长偏置：2～3 字 `+0.2`、4 字 `+0.05`、≥5 字每多 1 字 `-0.15`。
- SCEL 条目沿用其原始频次，但扩展打分公式本身不直接读取该频次；它只影响 SCEL 源自身的记录值。

---

## 9. 最终排序与写盘过滤

[稳定契约]
### 9.1 行序

文件顺序为：**先全部基础行，再全部扩展行**。

- 基础行由 `MergeBase` 按词级最大频次降序稳定排序，同频次保持首次出现顺序。
- 扩展行按第 8 节综合得分降序。
- 文件顺序不代表最终候选位顺序；候选位在 Stage 3 重新分配。

### 9.2 msp_full.txt 格式

- UTF-8、无 BOM、`\n` 换行，`bufio.Writer` 逐行写入；写盘前校验 `utf8.ValidString`。
- 每行固定 4 列、`\t` 分隔：`词条 \t 拼音 \t 词频 \t 来源`。
- 拼音写出前统一调用 `format.NormalizePinyin`（去空格、小写、去调、ü→v），基础行与扩展行同一口径（AC-M22）。全工具链拼音归一化唯一权威入口就是该函数，Merge 不实现第二套。
- 来源取值：`base` / `moegirl` / `wiki` / `sogou`。

| 输入形态 | 处理口径 |
|---|---|
| 空字符串或纯符号 | 归一化后为空或通不过 `IsValidPinyin`，按 `empty_pinyin` / `invalid_pinyin` 丢弃并计入统计 |
| 连续 ASCII 空格 `U+0020` | 折叠去除，例如 `zhong   guo` → `zhongguo` |
| Tab、全角空格、非 ASCII 拉丁字符 | 不折叠，归一化后通不过 `IsValidPinyin`，按 `invalid_pinyin` 丢弃 |
| 超 32 个 UTF-16 单元的拼音 | Stage 3 Builder 丢弃并计 `code_too_long`，不属于 Merge 职责 |

### 9.3 写盘过滤

仅写 `Pinyin != "" && Freq >= WritableMinFreq(=1)` 的行；纯词频行与 `Freq<1` 的行被丢弃，但仍计入 `merged_entries`。`writable_entries` 只统计实际写出的行。

若某词所有来源均为 `Freq=0`，合并仍产出 `Freq=0` 行，写盘时过滤、不计入 `writable_entries`，但保留在 `merged_entries` 中；产出顺序按首次出现顺序稳定。

### 9.4 原子写入与错误传播

[稳定契约]
`writeFullTextAtomic` 与 `writeMergeMetadata` 都经同目录 `.part` 临时文件 + `rename` 原子落盘；`Fprintf`、`Close`、`sha256File`、`os.WriteFile`/`rename` 任一步失败都返回错误，并清理临时文件（AC-M21）。输出目录不存在时 `MkdirAll`；目录不可写或元数据写失败返回错误，不产生半截正式产物。

合并统计文件默认 `.tmp/merge_changelog.md`，可由 `--changelog` 改写；置空字符串则跳过写 changelog。默认路径不覆盖仓库根 `CHANGELOG.md`（AC-M20）；写失败同样返回错误。

[当前实现] 当前临时文件使用同目录 `.part` 后缀，写盘与元数据函数分别为 `writeFullTextAtomic`、`writeMergeMetadata`。

---

## 10. msp_full.meta.json 完整 Schema

[稳定契约]
本节是 `msp_full.meta.json` 字段表的**唯一归属**；[构建五阶段](../build.md) 与 [B2 频次对齐实验](../b2-ranking.md) 只保留指向本节的链接。

`writeMergeMetadata` 用 `json.MarshalIndent(payload, "", "  ")` 输出，缩进 2 空格；时间统一 `time.RFC3339` UTC；文件无尾换行。payload 是 `map[string]any`，条件字段按需出现。

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `format` | string | 恒 `"msp-dict-merge-metadata/1"` |
| `generated_at` | string | 恒有，UTC RFC3339 |
| `cache_dir` | string | 恒有，回显 `CacheDir` |
| `freq_mode` | string | 恒有，取值 `"b1"` / `"b2"` / `"rrf"` |
| `merged_entries` | number | 恒有，`len(merged)`，含无拼音行 |
| `writable_entries` | number | 恒有，实际写出行数 `usableCount` |
| `sources` | array | 逐个 `os.Stat` 成功且非空的源；**无源时序列化为 `[]`，绝不 `null`** |
| `output` | object | `file`（`"msp_full.txt"`）、`size_bytes`、`sha256` |
| `freq_alignment` | object | **仅 `freq_mode=="b2"` 时出现**；`b1`/`rrf` 整键省略（不是 `{}`、不是 `null`） |
| `merge_stats` | object | **仅在存在非零计数时出现**；目前唯一键为 `dropped_ext_bad_reading` |

`sources[i]` 字段：

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `file` | string | 源文件名 |
| `size_bytes` | number | `os.Stat().Size()` |
| `sha256` | string | 文件内容 SHA-256 |
| `modified_at` | string | UTC RFC3339 |
| `kind` | string | 仅扩展 YAML / SCEL 为 `"extended"`；基础源省略该键 |

`freq_alignment` 结构（`b2` 专属）：

| 字段 | 类型 | 说明 |
|---|---|---|
| `reference_source` | string | 参考源文件名，如 `"rime-ice_base.txt"` |
| `scale_unit` | number | 定点精度常量 `10000` |
| `smoothing_m` | number | 收缩平滑强度 `m` |
| `prior_k` | number | 保守先验 `k0`（定点值，即 `k0 × scale_unit`） |
| `k_min` / `k_max` | number | 钳位上下限（定点值） |
| `sources` | array | 恒为数组；无参与源时为 `[]`，绝不 `null` |

`freq_alignment.sources[]` 元素（按 `file` 字典序排序）：

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `file` | string | 源文件名 |
| `role` | string | `"reference"` / `"aligned"` / `"exempt"`（B1 常量源） |
| `anchor_count` | number | 锚点交集条数 `n`；`role != "aligned"` 时为 `0` |
| `raw_k` | number | 中位比值定点值 `k_S`；`n == 0` 时省略（`omitempty`） |
| `final_k` | number | 收缩 + 钳位后的定点值 `k_final`；`role == "exempt"` 时省略 |
| `applied` | bool | 是否真的对频次做过乘法；`exempt` 与 `reference` 为 `false` |
| `clamped` | bool | `final_k` 是否被 `[k_min, k_max]` 改写 |
| `prior_used` | bool | `n == 0`、直接采用先验时为 `true` |

`merge_stats` 中的 `dropped_ext_bad_reading` 来自 A-safe 第 2 类错音拦截；B2 不新增 `merge_stats` 键。

---

## 11. 确定性保证

- 基础词级频次取 `max`，同频保持首次出现顺序；读音级同频拼写取首次出现者。
- 全零词表按首次出现顺序稳定产出，不依赖 Go map 遍历顺序。
- 扩展去重 `(code, word)` 首次出现者胜出；扩展排序 tie-breaker 依次为词长、word、pinyin，`freq_alignment.sources` 按文件名排序。
- 原子写入保证正式产物不会读到半截文件；SHA-256 与 `size_bytes` 在写盘后计算并写入元数据。
- 跨次运行一致性证据见 [验证与限制](validation.md) 第 8 节。
