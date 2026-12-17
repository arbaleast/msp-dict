---
title: "词库合并：输入源与解析"
linkTitle: "输入与解析"
weight: 61
description: "基础源、扩展 YAML、SCEL 的清单、加载边界、解析规则与输入侧错误处理"
---

> 返回 [Merge 入口](_index.md)。本页只描述输入侧；合并规则、打分与写盘契约见 [规则与输出](rules.md)，验收证据见 [验证与限制](validation.md)。

---

## 1. 输入源分类

[稳定契约]
Merge 读入三类源：基础 Rime 词库、扩展 YAML 词典、SCEL 二进制词库。所有路径都相对于缓存目录（CLI `--cache`，默认 `.cache`）。`--no-extended` 时跳过扩展 YAML 与 SCEL，且优先级高于 `--strict-ext`。

合并入口的输出行数与错误处理口径见 [规则与输出](rules.md)；本页说明源侧失败如何进入那套口径。

---

## 2. 基础词库清单

[稳定契约]
基础词库共 **32 条 = 31 个必选 + 1 个可选**，顺序即读入顺序；唯一可选源是 `rime-frost_composite.txt`，该文件缺失或为空时静默跳过。

### 2.1 rime-ice（5 条）

| 编号 | 完整文件名 | 必选或可选 | 用途 |
|---|---|---|---|
| 01 | `rime-ice_base.txt` | 必选 | 基础词典 |
| 02 | `rime-ice_ext.txt` | 必选 | 扩展词典（B1 常量源） |
| 03 | `rime-ice_tencent.txt` | 必选 | 词频表（B1 常量源） |
| 04 | `rime-ice_8105.txt` | 必选 | 常用字表 |
| 05 | `rime-ice_others.txt` | 必选 | 其他词条 |

### 2.2 rime-frost（27 条）

| 编号 | 完整文件名 | 必选或可选 | 用途 |
|---|---|---|---|
| 06 | `rime-frost_base.txt` | 必选 | 基础词典 |
| 07 | `rime-frost_ext.txt` | 必选 | 扩展词典 |
| 08 | `rime-frost_8105.txt` | 必选 | 常用字表 |
| 09 | `rime-frost_others.txt` | 必选 | 其他词条 |
| 10 | `rime-frost_food.txt` | 必选 | 分类词库：饮食 |
| 11 | `rime-frost_idiom.txt` | 必选 | 分类词库：成语 |
| 12 | `rime-frost_history.txt` | 必选 | 分类词库：历史 |
| 13 | `rime-frost_medication.txt` | 必选 | 分类词库：医药 |
| 14 | `rime-frost_computer.txt` | 必选 | 分类词库：计算机 |
| 15 | `rime-frost_sport.txt` | 必选 | 分类词库：体育 |
| 16 | `rime-frost_geography.txt` | 必选 | 分类词库：地理 |
| 17 | `rime-frost_exthot.txt` | 必选 | 分类词库：扩展热词 |
| 18 | `rime-frost_game.txt` | 必选 | 分类词库：游戏 |
| 19 | `rime-frost_music.txt` | 必选 | 分类词库：音乐 |
| 20 | `rime-frost_media.txt` | 必选 | 分类词库：媒体 |
| 21 | `rime-frost_animal.txt` | 必选 | 分类词库：动物 |
| 22 | `rime-frost_chess.txt` | 必选 | 分类词库：棋类 |
| 23 | `rime-frost_chess2.txt` | 必选 | 分类词库：棋类补充 |
| 24 | `rime-frost_composite.txt` | 可选 | 可选综合词库（不在阶段 1 下载清单） |
| 25 | `rime-frost_industry_product.txt` | 必选 | 分类词库：工业产品 |
| 26 | `rime-frost_inputmethod.txt` | 必选 | 分类词库：输入法 |
| 27 | `rime-frost_literature.txt` | 必选 | 分类词库：文学 |
| 28 | `rime-frost_name.txt` | 必选 | 分类词库：人名 |
| 29 | `rime-frost_name2.txt` | 必选 | 分类词库：人名补充 |
| 30 | `rime-frost_place.txt` | 必选 | 分类词库：地名 |
| 31 | `rime-frost_shulihua.txt` | 必选 | 分类词库：数理化 |
| 32 | `rime-frost_luna_pinyin.txt` | 必选 | Luna Pinyin 词表（B1 常量源） |

- 5 + 27 = 32 条配置；其中 `rime-frost_composite.txt` 缺失或为空时静默跳过，其余 **31 个必选源**缺失任一即返回错误并列出全部缺失文件名。
- 来源列固定为 `base`。
- 33 个阶段 1 配置源 = 31 个必选基础源 + 2 个扩展 YAML；SCEL 是按需补充源，不计入 33。

### 2.3 实现参考

[当前实现] `MergeBaseFiles()`（`internal/pipeline/merge.go`）返回上述清单的副本；`IsOptionalMergeFile("rime-frost_composite.txt")` 为 `true`，其余条目均按必选处理。

---

## 3. 扩展词库清单

[稳定契约]
扩展词库固定为 2 个 YAML 文件，来源列由文件名决定：

| 文件 | Source |
|---|---|
| `ext-moegirl.dict.yaml` | `moegirl` |
| `ext-zhwiki.dict.yaml` | `wiki` |

扩展词只取 `...` 分隔符之后的正文；解析与清洗规则见第 5、8 节。

[当前实现] 清单由 `MergeExtendedFiles()` 返回副本并对两个文件做固定映射。

---

## 4. SCEL 导入

[稳定契约]
- 路径：`<cache>/scel/*.scel`，按字典序加载。
- 来源列固定为 `sogou`，频次沿用 SCEL 内部记录值，不执行 B1 降级。
- `--no-extended` 时不执行 glob，`sources` 中不出现扩展项。
- 单个 SCEL 加载或解析失败时：默认向 `stderr` 打印 `Warning: 跳过损坏 SCEL ...` 后继续；`--strict-ext` 时直接返回错误。
- 没有匹配的 SCEL 文件时不告警、不报错，`--strict-ext` 也不会仅因缺少 SCEL 文件而失败；已存在但损坏的 SCEL 才属于扩展侧可降级故障。

---

## 5. 基础词库解析规则

[稳定契约]
基础词库按行读取；行级判定与错误边界如下。

### 5.1 行级处理

先去除整行首尾空白，跳过空行、`#` 开头、`---` 开头（含 YAML 头部分隔符）。随后按 `\t` 拆分：

| 列数 | 判定 | 结果 |
|---|---|---|
| `>= 3` | 最后一列可解析为非负整数，词非空且为合法 UTF-8 | 记录 `(词, 第 2 列拼音, 频次)` |
| `>= 3` | 最后一列非数字 / 负数 / 词为空 / 非法 UTF-8 | **整行静默跳过** |
| `== 2` | 第 2 列非空、不含数字、词非空、首 rune `>= 0x4E00` | 拼音行，`Freq = 1` |
| `== 2` | 第 2 列含数字且可解析为非负整数、词非空 | 纯词频行，`Pinyin = ""` |
| `== 2` | 第 2 列为空串 | 走数字分支，解析失败 → 跳过 |
| 1 列 | — | 跳过 |

`>= 4` 列的行仍以**最后一列**当频次。因此 `词\t拼音\t频次\t来源` 这类 4 列 TSV 会因来源列不是数字而逐行静默跳过；把 `msp_full.txt` 喂回 `merge` 会得到空词表。该现状由 AC-M18 锁定，不属于解析 bug。

### 5.2 单行 4 MiB 上限与错误处理

[稳定契约]
两个文本解析器（基础 Rime 与扩展 YAML）都按换行切分输入，单行上限为 **4 MiB**（`4*1024*1024` 字节；当前使用 `bufio.Scanner`，初始缓冲 64 KiB、最大 token 设为此上限）。SCEL 走二进制记录解析，不适用这一文本行上限。

- 单行超过上限或底层读取失败时，解析器检查 `scanner.Err()` 并返回带 `%w` 的错误：基础源文案为 `解析 Rime 词源失败（单行可能超过 4 MiB 上限）: %w`，扩展 YAML 文案为 `解析扩展词典失败（单行可能超过 4 MiB 上限）: %w`；不会静默截断剩余行（AC-M19）。
- **基础源**：解析错误会包装源文件名并终止合并，CLI 退出码为 `1`。
- **扩展 YAML**：默认向 `stderr` 打印 warning 后跳过该文件；`--strict-ext` 时直接返回错误并终止；`--no-extended` 时不读取该文件。
- 底层读取器的 I/O 错误同样走 `scanner.Err()` 分支，行为与超长行一致。

### 5.3 实现参考

[当前实现] 流式入口为 `ParseRimeFromReader(io.Reader)`；`ParseRimeContent(string)` 是其薄包装。逐行判定与错误文案以本页规则为准，函数名属于实现锚点。

---

## 6. 扩展词库解析规则

[稳定契约]
- 只在 `strings.TrimSpace(line) == "..."` 之后取正文；此前内容全部忽略。
- 正文跳过空行与 `#` 开头；按 `\t` 拆分，`len(parts) < 2` 跳过，多余列忽略。
- 第 1 列为词、第 2 列为拼音（可含空格），**频次固定为 1**；来源列由文件决定，不由行内容决定。
- 超长行与读取错误按 §5.2 的统一口径处理；默认告警跳过该文件，`--strict-ext` 返回错误，`--no-extended` 不读取。
- 后续清洗见第 8 节，去重与 A-safe 见 [规则与输出](rules.md)。

### 6.1 实现参考

[当前实现] 流式入口为 `ParseExtendedDictFromReader(io.Reader)`；`ParseExtendedDict(string)` 是其薄包装。

---

## 7. 拼音标准化

[稳定契约]
- 全链路唯一归一化口径：去空格、小写、去调、`ü→v`，幂等；Merge 不实现第二套归一化。
- 输入流首 UTF-8 BOM 在解析前剥离；只处理流首，不处理行中间。
- 输入校验仅要求词为合法 UTF-8；拼音是否可写由清洗与写盘过滤共同决定，详见 [规则与输出](rules.md)。
- 超 32 个 UTF-16 单元的拼音由阶段 3 Builder 丢弃并计 `code_too_long`，Merge 不负责该边界。

### 7.1 实现参考

[当前实现] 归一化入口为 `format.NormalizePinyin`；BOM 处理入口为 `stripBOM`。

---

## 8. 数据清洗

[稳定契约]
扩展条目必须同时满足以下条件，任一不满足即丢弃：

1. 词非空且纯 CJK：正则 `^[\x{4e00}-\x{9fff}\x{3400}-\x{4dbf}\x{f900}-\x{faff}]+$`，不含扩展 B 区。
2. UTF-16 单元数落在 `[2, 6]`。
3. 归一化拼音后通过拼音合法性校验：仅 `a-z` 与 `'`，首尾无 `'`，无连续 `''`。

清洗只决定扩展词能否进入合并；与基础词去重、错音拦截的衔接在 [规则与输出](rules.md) 的 A-safe 四态表中定义。

### 8.1 实现参考

[当前实现] 入口为 `CleanExtended(word, pinyin)`；长度与拼音校验调用 `format.UTF16Units` 与 `format.IsValidPinyin`，边界常量为 `ExtMinUnits` / `ExtMaxUnits`。

---

## 9. 缺失源与解析失败处理

[稳定契约]
下表集中对比默认模式、`--strict-ext` 与 `--no-extended`；`--no-extended` 优先级高于 `--strict-ext`。

| 场景 | 默认模式 | `--strict-ext` | `--no-extended` |
|---|---|---|---|
| 必选基础源缺失或为空 | **返回错误**，一次列出全部缺失文件名；可选 `rime-frost_composite.txt` 缺失/为空则静默跳过 | **返回错误**；可选源仍静默跳过 | **返回错误**；可选源仍静默跳过 |
| 扩展 YAML 缺失/为空；SCEL 缺失或损坏 | YAML：向 `stderr` 告警后跳过；SCEL 无匹配文件：静默跳过；已有 SCEL 损坏：向 `stderr` 告警后跳过 | YAML：返回 `缺少扩展源 <file>`；SCEL 无匹配文件不报错；已有 SCEL 损坏：返回错误 | 不读取扩展 YAML、不扫描 SCEL；无告警、无错误 |
| 非法行 / 4 列 TSV | 基础源非法行与 4 列 TSV 整行跳过；扩展 YAML 列数不足或清洗不通过者丢弃，多余列忽略；不报错 | 同左（坏行不会因 `--strict-ext` 升级为错误） | 同左；仅基础源解析生效，不读取扩展 YAML |
| 超过 4 MiB 单行（规则见 §5.2） | 基础源：返回错误并终止；扩展 YAML：`stderr` 告警后跳过该文件 | 基础源：返回错误并终止；扩展 YAML：返回错误并终止 | 基础源：返回错误并终止；扩展 YAML 不读取 |
| 输出 / SHA 写失败 | 返回错误，CLI 退出码 `1`，清理临时文件，不留下半截正式产物 | 同左 | 同左 |

`AC-M23` 锁定 `existing` 仅收录 `Freq >= 1` 的可落盘基础行，并验证非 `--strict-ext` 下扩展 YAML 缺失会向 `stderr` 告警；旧文档所述「完全静默」已不再是现状。
