---
title: "词库合并：输入源与解析"
linkTitle: "输入与解析"
weight: 61
description: "基础源、扩展 YAML、SCEL 的清单、加载边界、解析规则与输入侧错误处理"
---

> 返回 [Merge 入口](_index.md)。本页只描述输入侧；合并规则、打分与写盘契约见 [规则与输出](rules.md)，验收证据见 [验证与限制](validation.md)。

---

## 1. 输入源分类

Merge 读入三类源：基础 Rime 词库、扩展 YAML 词典、SCEL 二进制词库。所有路径都相对于 `MergeOptions.CacheDir`（CLI `--cache`，默认 `.cache`）。`NoExtended=true` 时跳过扩展 YAML 与 SCEL，且优先级高于 `StrictExt`。

`RunMerge` 的输出行数与错误处理口径见 [规则与输出](rules.md)；本页只说明源侧失败如何进入那套口径。

---

## 2. 基础词库清单

`MergeBaseFiles()` 共 **32 条 = 31 个必选 + 1 个可选**，顺序即读入顺序；`IsOptionalMergeFile("rime-frost_composite.txt")` 为 `true`。

| 组 | 数量 | 文件（按 `MergeBaseFiles()` 顺序，扩展名 `.txt`） |
|---|---|---|
| rime-ice | 5 | `rime-ice_base.txt`、`rime-ice_ext.txt`、`rime-ice_tencent.txt`、`rime-ice_8105.txt`、`rime-ice_others.txt` |
| rime-frost | 27（26 必选 + 1 可选） | `rime-frost_base.txt`、`rime-frost_ext.txt`、`rime-frost_8105.txt`、`rime-frost_others.txt`、`rime-frost_food.txt`、`rime-frost_idiom.txt`、`rime-frost_history.txt`、`rime-frost_medication.txt`、`rime-frost_computer.txt`、`rime-frost_sport.txt`、`rime-frost_geography.txt`、`rime-frost_exthot.txt`、`rime-frost_game.txt`、`rime-frost_music.txt`、`rime-frost_media.txt`、`rime-frost_animal.txt`、`rime-frost_chess.txt`、`rime-frost_chess2.txt`、`rime-frost_composite.txt`（**可选**）、`rime-frost_industry_product.txt`、`rime-frost_inputmethod.txt`、`rime-frost_literature.txt`、`rime-frost_name.txt`、`rime-frost_name2.txt`、`rime-frost_place.txt`、`rime-frost_shulihua.txt`、`rime-frost_luna_pinyin.txt` |

- 5 + 27 = 32 条配置；其中 `rime-frost_composite.txt` 缺失或为空时静默跳过，其余 **31 个必选源**缺失任一即返回错误并列出全部缺失文件名。
- 来源列固定为 `base`。
- 33 个 Stage 1 配置源 = 31 个必选基础源 + 2 个扩展 YAML；SCEL 是按需补充源，不计入 33。

---

## 3. 扩展词库清单

`MergeExtendedFiles()` 固定返回 2 个 YAML，来源列由文件名决定：

| 文件 | Source |
|---|---|
| `ext-moegirl.dict.yaml` | `moegirl` |
| `ext-zhwiki.dict.yaml` | `wiki` |

扩展词只取 `...` 分隔符之后的正文；解析与清洗规则见第 5、8 节。

---

## 4. SCEL 导入

- 路径：`<cache>/scel/*.scel`，`filepath.Glob` 按字典序加载。
- 来源列固定为 `sogou`，频次沿用 SCEL 内部记录值，不执行 B1 降级。
- `NoExtended=true` 时不执行 glob，`sources` 中不出现扩展项。
- 单个 SCEL 加载或解析失败时：默认向 `stderr` 打印 `Warning: 跳过损坏 SCEL ...` 后继续；`StrictExt=true` 时直接返回错误。
- 损坏 SCEL 不计入必需源缺失；它属于扩展侧可降级故障。

---

## 5. 基础词库解析规则

底层流式入口 `ParseRimeFromReader(io.Reader)`；`ParseRimeContent(string)` 是薄包装，逐行判定与错误文案相同（`internal/pipeline/merge.go`）。

### 5.1 行级处理

先 `TrimSpace`，跳过空行、`#` 开头、`---` 开头（含 YAML 头部分隔符）。随后按 `\t` 拆分：

| 列数 | 判定 | 结果 |
|---|---|---|
| `>= 3` | `Atoi(最后一列)` 成功且 `>= 0`，词非空且 `utf8.ValidString(word)` | 记录 `(词, 第 2 列拼音, 频次)` |
| `>= 3` | 最后一列非数字 / 负数 / 词为空 / 非法 UTF-8 | **整行静默跳过** |
| `== 2` | 第 2 列不含数字、词非空、首 rune `>= 0x4E00` | 拼音行，`Freq = 1` |
| `== 2` | 第 2 列含数字且 `Atoi` 成功、`>= 0`、词非空 | 纯词频行，`Pinyin = ""` |
| `== 2` | 第 2 列为空串 | 走数字分支，`Atoi("")` 失败 → 跳过 |
| `1` 列 | — | 跳过 |

`>= 4` 列的行仍以**最后一列**当频次。因此 `词\t拼音\t频次\t来源` 这类 4 列 TSV 会因来源列不是数字而逐行静默跳过；把 `msp_full.txt` 喂回 `merge` 会得到空词表。该现状由 AC-M18 锁定，不属于解析 bug。

### 5.2 超长行与编码

- `bufio.Scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)`，单行上限 **4 MiB**。
- 遍历结束后检查 `scanner.Err()`；非 `nil` 时返回 `解析 Rime 词源失败（单行可能超过 4 MiB 上限）: %w`，不再静默丢弃剩余内容。基础源解析失败直接终止合并（AC-M19）。
- 输入首 BOM 由 `stripBOM` 剥离；写出编码与归一化校验见 [规则与输出](rules.md)。

---

## 6. 扩展词库解析规则

底层流式入口 `ParseExtendedDictFromReader(io.Reader)`；`ParseExtendedDict(string)` 是薄包装。

- 只在 `strings.TrimSpace(line) == "..."` 之后取正文；此前内容全部忽略。
- 正文跳过空行与 `#` 开头；按 `\t` 拆分，`len(parts) < 2` 跳过，多余列忽略。
- 第 1 列为词、第 2 列为拼音（可含空格），**频次固定为 1**；来源列由文件决定，不由行内容决定。
- `scanner.Err()` 同样检查；超长行默认打印 warning 并跳过该文件，`StrictExt=true` 返回错误（`解析扩展词典失败（单行可能超过 4 MiB 上限）: %w`）。
- 后续清洗见第 8 节，去重与 A-safe 见 [规则与输出](rules.md)。

---

## 7. 拼音标准化

- 全链路唯一权威入口是 `format.NormalizePinyin`（去空格、小写、去调、ü→v），幂等；Merge 不实现第二套归一化。
- `stripBOM` 只在流首剥离 UTF-8 BOM；不在行中间处理。
- 输入校验仅要求 `utf8.ValidString(word)`；拼音是否可写由 `CleanExtended` 与写盘过滤共同决定，详见 [规则与输出](rules.md)。
- 超 32 个 UTF-16 单元的拼音由 Stage 3 Builder 丢弃并计 `code_too_long`，Merge 不负责该边界。

---

## 8. 数据清洗

`CleanExtended(word, pinyin)` 对扩展条目统一过滤，任一不满足即丢弃：

1. 词非空且纯 CJK：正则 `^[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{f900}-\x{faff}]+$`，不含扩展 B 区。
2. UTF-16 单元数落在 `[ExtMinUnits=2, ExtMaxUnits=6]`。
3. `NormalizePinyin(pinyin)` 后通过 `IsValidPinyin`：仅 `a-z` 与 `'`，首尾无 `'`，无连续 `''`。

清洗只决定扩展词能否进入合并；与基础词去重、错音拦截的衔接在 [规则与输出](rules.md) 的 A-safe 四态表中定义。

---

## 9. 缺失源与解析失败处理

| 情形 | 默认 | `StrictExt=true` |
|---|---|---|
| 必需基础源缺失或空文件 | **返回错误**，一次列出全部缺失文件名 | 同左 |
| `rime-frost_composite.txt` 缺失 | 静默跳过 | 静默跳过 |
| 扩展 YAML 缺失或空 | 向 `stderr` 告警（`warnf`）后跳过，**不再静默** | **返回错误** `缺少扩展源 <file>` |
| SCEL 解析失败 | `stderr` 打印 `Warning: 跳过损坏 SCEL ...` 后继续 | **返回错误** |
| 基础源解析失败（超长行等） | **返回错误**，终止合并 | 同左 |
| 扩展 YAML 解析失败（超长行等） | `stderr` 打印 `Warning: 解析扩展源 ... 失败（已跳过）` 后继续 | **返回错误** |
| `NoExtended=true` | 不读扩展 YAML、不 glob SCEL，`sources` 中无扩展项 | 同左（优先级更高） |

`AC-M23` 锁定 `existing` 仅收录 `Freq >= 1` 的可落盘基础行，并验证非 `--strict-ext` 下扩展 YAML 缺失会向 `stderr` 告警；旧文档所述「完全静默」已不再是现状。
