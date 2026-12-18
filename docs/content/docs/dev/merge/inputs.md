---
title: "词库合并：输入源与解析"
linkTitle: "输入与解析"
weight: 61
description: "Stage 2 基础源清单、扩展输入、解析与清洗契约以及输入侧异常边界"
aliases:
  - "/docs/dev/merge/sources/"
---

> 返回 [合并总览](_index.md)。算法规则见[合并算法](merge.md)。输出契约见[输出与元数据契约](outputs.md)。验证索引见[验证与限制](verification.md)。

## 1. 输入源清单

### 1.1 基础源（32 条）

`[稳定契约]` 阶段 2 的基础源由 31 个必选源与 1 个可选源组成，共 32 条。下表按来源分组，逐行列出来源文件名、必选/可选属性与用途。

**Rime-ice（5 条）**

| 编号 | 完整文件名 | 必选或可选 | 用途 |
|---:|---|---|---|
| 01 | `rime-ice_base.txt` | 必选 | 基础常用词与词频；B2 的默认参考源 |
| 02 | `rime-ice_ext.txt` | 必选 | 扩展词表；B1 常量频次源 |
| 03 | `rime-ice_tencent.txt` | 必选 | 腾讯词频补充；B1 常量频次源 |
| 04 | `rime-ice_8105.txt` | 必选 | 8105 字相关词表补充 |
| 05 | `rime-ice_others.txt` | 必选 | 其他基础词条补充 |

**Rime-frost（27 条）**

| 编号 | 完整文件名 | 必选或可选 | 用途 |
|---:|---|---|---|
| 06 | `rime-frost_base.txt` | 必选 | 基础常用词与词频 |
| 07 | `rime-frost_ext.txt` | 必选 | 扩展词表 |
| 08 | `rime-frost_8105.txt` | 必选 | 8105 字相关词表补充 |
| 09 | `rime-frost_others.txt` | 必选 | 其他基础词条补充 |
| 10 | `rime-frost_food.txt` | 必选 | 食品与饮食专项词表 |
| 11 | `rime-frost_idiom.txt` | 必选 | 成语专项词表 |
| 12 | `rime-frost_history.txt` | 必选 | 历史专项词表 |
| 13 | `rime-frost_medication.txt` | 必选 | 医药专项词表 |
| 14 | `rime-frost_computer.txt` | 必选 | 计算机专项词表 |
| 15 | `rime-frost_sport.txt` | 必选 | 体育专项词表 |
| 16 | `rime-frost_geography.txt` | 必选 | 地理专项词表 |
| 17 | `rime-frost_exthot.txt` | 必选 | 扩展热词词表 |
| 18 | `rime-frost_game.txt` | 必选 | 游戏专项词表 |
| 19 | `rime-frost_music.txt` | 必选 | 音乐专项词表 |
| 20 | `rime-frost_media.txt` | 必选 | 影视媒体专项词表 |
| 21 | `rime-frost_animal.txt` | 必选 | 动物专项词表 |
| 22 | `rime-frost_chess.txt` | 必选 | 棋类专项词表 |
| 23 | `rime-frost_chess2.txt` | 必选 | 棋类补充词表 |
| 24 | `rime-frost_composite.txt` | 可选 | 综合补充词表；缺失或为空时静默跳过 |
| 25 | `rime-frost_industry_product.txt` | 必选 | 行业产品专项词表 |
| 26 | `rime-frost_inputmethod.txt` | 必选 | 输入法专项词表 |
| 27 | `rime-frost_literature.txt` | 必选 | 文学专项词表 |
| 28 | `rime-frost_name.txt` | 必选 | 人名词表 |
| 29 | `rime-frost_name2.txt` | 必选 | 人名补充词表 |
| 30 | `rime-frost_place.txt` | 必选 | 地名专项词表 |
| 31 | `rime-frost_shulihua.txt` | 必选 | 数理化专项词表 |
| 32 | `rime-frost_luna_pinyin.txt` | 必选 | 朙月拼音词表；B1 常量频次源 |

### 1.2 与阶段 1 的 33 个配置源的关系

`[稳定契约]` 阶段 1 的 33 个配置源包括 31 个基础源和 2 个扩展 YAML。阶段 2 的 32 个基础源条目包括这 31 个基础源和可选的 `rime-frost_composite.txt`。阶段 2 还会通过扩展入口读取那 2 个扩展 YAML。`rime-frost_composite.txt` 不属于阶段 1 的下载配置，只作为阶段 2 的可选基础输入。该文件缺失或为空时静默跳过。

### 1.3 扩展输入与 SCEL

`[稳定契约]` 除基础源外，合并还可读取以下扩展输入：

| 输入 | 来源目录/格式 | 识别来源 | 默认行为 |
|---|---|---|---|
| `ext-moegirl.dict.yaml` | `.cache/`，Rime 扩展词典格式 | `moegirl` | 缺失或损坏时告警并跳过 |
| `ext-zhwiki.dict.yaml` | `.cache/`，Rime 扩展词典格式 | `wiki` | 缺失或损坏时告警并跳过 |
| `*.scel` | `.cache/scel/`，按文件名排序 | `sogou` | 缺失不告警；单个文件损坏时告警并跳过 |

`--no-extended` 会整体跳过扩展 YAML 与 SCEL，优先级高于 `--strict-ext`。启用 `--strict-ext` 时，扩展 YAML 缺失、为空或解析失败，或者 SCEL 解析失败，都会使合并失败。没有发现 SCEL 文件本身不构成错误。模式对比见 §6。

## 2. Rime 基础源解析

`[稳定契约]` 基础源按行解析，行内字段以制表符分隔：

- 丢弃空行、`#` 开头注释行与 `---` 分隔行。
- 至少 3 列时，第一列作为词，第二列作为拼音，最后一列作为非负整数频次。最后一列无法解析为整数、频次为负、词为空或不是合法 UTF-8 时，整行跳过。
- 恰好 2 列时，先判断第二列是否为非空且不含数字的拼音。词首字符的 Unicode 码点不低于 `U+4E00` 时，按拼音行处理，频次记为 `1`。否则进入纯词频行分支：第二列必须能解析为非负整数；解析失败时整行跳过，纯词频行的拼音留空。
- 含 4 列及以上的输入不会读取中间来源列：第三/四列场景下最后一列不是数字时整行跳过（包括 4 列 TSV 输入）。这一行为由 `AC-M18` 锁定。
- 纯词频行没有拼音，不参与扩展词读音权威判断，也不会写出 `msp_full.txt`；其词频仍参与基础词合并统计。

## 3. 扩展词典与 SCEL 解析

`[稳定契约]` 扩展 YAML 只采用 `...` 行之后的正文。正文按制表符拆列；至少两列且词与拼音均非空时，记录为扩展词，原始频次记为 `1`。扩展词和 SCEL 词条都要经过 §4 的清洗与拼音校验，再参与扩展过滤、去重与打分。

SCEL 目录按文件名字典序读取；单个 SCEL 损坏时默认告警并跳过。没有匹配的 SCEL 文件时不产生警告。

## 4. 归一化与清洗

`[稳定契约]`

- 拼音统一归一化为小写、去除声调与空格，并把 `ü` 写为 `v`。
- 扩展词在清洗时去除首尾空白。清洗后的词必须是合法 UTF-8，仅含 CJK 基本区、扩展 A 与兼容区字符，按 UTF-16 单元计长度在 2～6 之间。拼音只含小写字母与 `'`，首尾无 `'`，无连续 `''`。
- 基础源与扩展源输入开头的 UTF-8 BOM 在流起始处剥离；正文中的非法 UTF-8 行按解析规则跳过。
- 写盘前的拼音归一化属于输出边界，另见[输出与元数据契约](outputs.md)。

## 5. 单行上限：4 MiB

`[稳定契约]` 基础源与扩展词典的文本解析器都以单行 **4 MiB**（4,194,304 字节）为扫描上限。超过上限时：

- 基础源解析直接返回错误，合并失败；
- 扩展词典解析返回错误：默认模式告警并跳过该扩展文件，`--strict-ext` 下中止合并；
- 该限制只适用于文本解析，不适用于二进制 SCEL 文件。

错误文案与扫描器实现集中见下文“实现参考”。其他页面只链接到本节，不再重复定义该限制。

## 6. 模式与输入异常对比

`[稳定契约]` 下表集中说明三种输入模式对相同异常的响应。`--no-extended` 与 `--strict-ext` 同时出现时，扩展输入整体跳过，不会触发扩展侧严格失败。

| 场景 | 默认模式 | `--strict-ext` | `--no-extended` |
|---|---|---|---|
| 缺失或为空必选基础源 | 汇总缺失列表并失败 | 同默认模式 | 同默认模式 |
| 缺失可选 `rime-frost_composite.txt` | 静默跳过 | 静默跳过 | 静默跳过 |
| 缺失或为空扩展 YAML | 告警并跳过 | 失败 | 静默跳过 |
| 缺失 SCEL 文件 | 不告警、跳过 | 不告警、跳过 | 静默跳过 |
| 损坏或读取失败 SCEL | 告警并跳过该文件 | 失败 | 静默跳过 |
| 非法行或 4 列 TSV | 整行跳过 | 同默认模式（行级跳过不升级为失败） | 同默认模式；扩展文件整体不读取 |
| 超过 4 MiB 单行（基础源） | 失败 | 失败 | 失败 |
| 超过 4 MiB 单行（扩展词典） | 告警并跳过该文件 | 失败 | 扩展文件不读取 |
| 输出文件、SHA 或元数据写入失败 | 失败；写盘细节见[输出与元数据契约](outputs.md) | 同默认模式 | 同默认模式 |

## 7. 实现参考

`[当前实现]` 以下名称与错误文案用于对照源码。修改实现时，应保持本页描述的行为契约不变：

- 基础源清单与判定：`MergeBaseFiles()`、`IsOptionalMergeFile()`、`IsConstantFreqSource()`；扩展源清单为 `MergeExtendedFiles()`。
- 解析入口：`ParseRimeFromReader`、`ParseRimeContent`、`ParseExtendedDictFromReader`、`ParseExtendedDict`；流式入口内部使用 `bufio.Scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)` 并通过 `scanner.Err()` 返回扫描错误。
- 清洗与归一化：`CleanExtended`、`stripBOM`、`format.NormalizePinyin`、`hasDigit`。
- 扫描错误文案：`解析 Rime 词源失败（单行可能超过 4 MiB 上限）: %w`、`解析扩展词典失败（单行可能超过 4 MiB 上限）: %w`。
- 扩展加载文案：`Warning: 扩展源 %s 缺失或为空（已跳过）\n`、`Warning: 解析扩展源 %s 失败（已跳过）: %v\n`、`Warning: 跳过损坏 SCEL %s: %v\n`；严格模式错误为 `缺少扩展源 %s`、`解析 SCEL %s 失败: %w`。
