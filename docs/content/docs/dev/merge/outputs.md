---
title: "词库合并：输出与元数据契约"
linkTitle: "输出与契约"
weight: 63
description: "Stage 2 的最终排序、TSV、写盘过滤、原子写入、变更日志与唯一 msp_full.meta.json Schema"
---

> 返回 [合并总览](_index.md)。输入边界见[输入源与解析](inputs.md)。算法口径见[合并算法](merge.md)。验证索引见[验证与限制](verification.md)。

## 1. 输出顺序与 TSV

`[稳定契约]`

- 最终词表先列全部基础词行，再列全部扩展词行。基础词行沿用[合并算法](merge.md)的基础合并顺序，即按词级频次降序稳定排序。扩展词行按扩展打分后的全序排列。
- `msp_full.txt` 使用 UTF-8（无 BOM）和 LF 换行。每行固定四列，字段之间用一个制表符分隔：

```text
词<TAB>规范化拼音<TAB>频次<TAB>来源
```

- 写出前再次归一化拼音。基础词行的来源为 `base`；扩展词典来源为 `moegirl`、`wiki`；SCEL 来源为 `sogou`。
- RRF 模式先生成带分数的汇总顺序，最终仍按同一四列格式写出。其“频次”语义见[合并算法](merge.md#8-rrf竞争名次融合已回退)。

## 2. 写盘过滤与统计口径

`[稳定契约]`

- 只有具有非空合法规范化拼音、且频次不低于 `1` 的行才会写入 `msp_full.txt`；`WritableMinFreq = 1`。
- 纯词频行、空拼音行、频次为 `0` 或负数的行留在合并结果中参与统计或中间计算，但不写出。
- `merged_entries` 是写盘过滤前的合并结果总行数；`writable_entries` 是实际写出的行数。
- 写盘过滤不改变基础词的合并顺序与扩展词排序。被过滤的词不会重新插入其他位置。

## 3. 原子写入与输出错误

`[稳定契约]` 合并阶段使用原子替换写出输出文件：先在同目录写入临时 `.part` 文件，再用 `rename` 替换目标路径。

- `msp_full.txt` 通过缓冲写入。`Fprintf`、`Flush`、`Close` 或 `Rename` 任一步失败，函数都会返回错误。写入或关闭失败时会清理 `.part`；成功替换后不保留 `.part`。
- `msp_full.meta.json` 与变更日志也采用同样的 `.part` 加 `rename` 方式。`rename` 失败时会尝试删除 `.part`；写入失败时函数返回错误。
- 输出顺序固定：先写 `msp_full.txt`，再计算文件大小与 SHA-256 并写元数据，最后写变更日志（若启用）。这些写入不构成跨文件事务。后续元数据或变更日志失败时，已经替换的 `msp_full.txt` 会保留，命令仍返回失败。
- 读取输出文件、计算输出摘要或计算某个源文件摘要失败时，函数会包装错误并中止后续写入。错误文本见 §6 的实现参考。
- 失败时命令返回退出码 `1`；参数与 `--freq-mode` 解析失败返回 `2`。

## 4. 合并变更日志

`[稳定契约]`

- CLI 默认把变更日志写到 `.tmp/merge_changelog.md`，路径相对项目当前工作目录。可用 `--changelog` 修改路径；传入空字符串会跳过写入。
- 内容固定为一级标题、当日日期（本地日期 `YYYY-MM-DD`）与两行指标：

```markdown
# 更新日志

## YYYY-MM-DD

| 指标 | 数值 |
|---|---:|
| 去重后总词条 | <merged_entries> |
| 可写入 DAT（有拼音） | <writable_entries> |
```

`[当前实现]` 上表中的“可写入 DAT（有拼音）”是 `merge.go` 的既有日志字面文案；实际传入的数值是写入 `msp_full.txt` 的有效词条数，与 `writable_entries` 一致。Stage 2 不生成 DAT；该文案暂按代码原样保留，列入后续代码侧清理项。

- 变更日志写入失败时，命令返回错误。已经完成的 `msp_full.txt` 与元数据不会回滚。

`[当前实现]`

- 默认路径由 `DefaultMergeChangelogPath` 定义。路径为空时，`RunMerge` 直接跳过，不会创建文件。目录不存在时，原子写辅助函数会创建父目录（`0755`）；文件权限为 `0644`。

## 5. msp_full.meta.json 完整 Schema

`[稳定契约]` 本表是全仓唯一完整字段表。`msp_full.meta.json` 是单一 JSON 对象，顶层键如下：

| 字段 | 类型 | 出现条件 | 含义 |
|---|---|---|---|
| `format` | string | 始终 | 固定为 `msp-dict-merge-metadata/1` |
| `generated_at` | string | 始终 | 元数据生成时间，UTC RFC3339 |
| `cache_dir` | string | 始终 | 合并使用的缓存目录（按调用参数原样记录） |
| `freq_mode` | string | 始终 | 规范化后的 `b1`、`b2` 或 `rrf` |
| `merged_entries` | integer | 始终 | 写盘过滤前的合并结果行数 |
| `writable_entries` | integer | 始终 | 实际写入 `msp_full.txt` 的行数 |
| `sources` | array | 始终 | 参与合并且非空的源文件审计列表；没有源时序列化为 `[]`，不输出 `null` |
| `output` | object | 始终 | `msp_full.txt` 的文件信息 |
| `freq_alignment` | object | 仅 `b2` 且对齐成功 | B2 跨源对齐审计信息，字段见下表 |
| `merge_stats` | object | 仅存在非零统计项时 | 统计表，只写出值不为零的项；当前包含 `dropped_ext_bad_reading` |

### 5.1 `output`

| 字段 | 类型 | 含义 |
|---|---|---|
| `file` | string | 固定为 `msp_full.txt` |
| `size_bytes` | integer | 输出文件实际字节数 |
| `sha256` | string | 输出文件的 SHA-256 十六进制摘要 |

### 5.2 `sources[]` 元素

| 字段 | 类型 | 出现条件 | 含义 |
|---|---|---|---|
| `file` | string | 始终 | 源文件名；扩展 YAML 为文件名，SCEL 为相对于缓存目录的 `scel/...` 路径 |
| `size_bytes` | integer | 始终 | 源文件字节数 |
| `sha256` | string | 始终 | 源文件 SHA-256 十六进制摘要 |
| `modified_at` | string | 始终 | 源文件修改时间，UTC RFC3339 |
| `kind` | string | 扩展源存在 | 扩展 YAML 与 SCEL 固定为 `extended`；基础源不写该键 |

基础源按规范基础清单顺序列出。扩展源按扩展加载顺序列出，先列两个 YAML，再列按文件名排序的 SCEL。缺失或为空的源不进入 `sources`。源在解析后、写元数据前消失或变为空时，列表也会跳过该项。当前实现只为扩展项写入 `kind`；除 `sha256` 外，不记录其他来源角色。

### 5.3 `freq_alignment`（仅 `b2`）

| 字段 | 类型 | 含义 |
|---|---|---|
| `reference_source` | string | 参考源文件名（当前为 `rime-ice_base.txt`） |
| `scale_unit` | integer | 定点倍率单位 `10000` |
| `smoothing_m` | integer | 先验收缩强度 `50` |
| `prior_k` | integer | 先验倍率 `10000` |
| `k_min` | integer | 倍率下界 `1250` |
| `k_max` | integer | 倍率上界 `1280000` |
| `sources` | array | 各基础源的对齐审计条目 |

`freq_alignment.sources[]` 元素字段：

| 字段 | 类型 | 出现条件 | 含义 |
|---|---|---|---|
| `file` | string | 始终 | 基础源文件名 |
| `role` | string | 始终 | `reference`（参考源）、`aligned`（被对齐源）或 `exempt`（常量源豁免） |
| `anchor_count` | integer | 始终 | 与参考源共有的有效锚点词数 |
| `raw_k` | integer | 当前实现中非零时 | 收缩前的定点倍率（`0` 省略） |
| `final_k` | integer | 当前实现中非零时 | 最终采用的定点倍率（`0` 省略） |
| `applied` | boolean | 始终 | 是否实际应用了非 `1.0` 的倍率缩放 |
| `clamped` | boolean | 始终 | 倍率是否被 `k_min`/`k_max` 钳位 |
| `prior_used` | boolean | 始终 | 是否因锚点不足而采用先验倍率 |

字段省略规则来自 JSON 的 `omitempty`。`raw_k`、`final_k` 为 `0` 时不出现；其他布尔值即使为 `false` 也保留。`freq_alignment` 只在 `freq_mode = b2` 且运行完成对齐后存在。`b1` 与 `rrf` 不写该键。

## 6. 输出确定性与实现参考

`[稳定契约]`

- `msp_full.txt` 的内容、行序与 SHA-256 只由输入和参数决定。相同输入重复运行时，输出字节应相同。
- `output.sha256` 与 `sources[].sha256` 可复现。`generated_at` 与 `modified_at` 会随时间和文件 mtime 变化，因此元数据不保证跨次运行字节一致。
- 扩展词排序、RRF 汇总排序和 B2 `freq_alignment.sources` 的 `file` 排序都使用确定性全序。
- 元数据由 `encoding/json` 序列化。字段集合与数组顺序固定；顶层 map 键按字典序输出，`freq_alignment` 等结构体按字段声明顺序输出。

`[当前实现]`

- 输出函数：`RunMerge`、`writeFullTextAtomic`、`writeMergeMetadata`、`writeMergeChangelog`、`writeFileAtomic`、`sha256File`。
- 元数据常量：`DefaultMergeChangelogPath = ".tmp/merge_changelog.md"`、`format = "msp-dict-merge-metadata/1"`；结构体 `FreqAlignment`、`FreqAlignmentSource`。
- 错误文案：`读取 %s 失败: %w`、`计算输出摘要失败: %w`、`计算 %s 摘要失败: %w`；变更日志与元数据通过 `writeFileAtomic` 写入。
