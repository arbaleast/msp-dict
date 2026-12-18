---
title: "词库合并：阶段总览"
linkTitle: "合并总览"
weight: 60
description: "词库合并（Stage 2）的职责边界、数据流、输入输出概览与命令入口"
aliases:
  - "/docs/specs/merge/"
---

> 状态：已实现。对应 `internal/pipeline`、`internal/format` 与 CLI 子命令 `merge`。

本页是词库合并（Stage 2）的唯一入口。本 Bundle 使用 `[稳定契约]`、`[当前实现]`、`[实验性]`、`[已回退]` 四级维护标签，含义与使用要求见[文档写作指南](../writing-guide.md#权威页单点归属与维护分级)。

## 1. 职责与边界

`[稳定契约]` **词库合并**读取阶段 1 缓存的基础源、扩展源与可选 SCEL。它完成解析、归一化、频次口径处理、A-safe 读音过滤与扩展词排序，产出全量词表和元数据，交给阶段 3 Builder 消费。

档位裁剪、别名展开、二进制编码、Canary 探针注入与发布由阶段 3～5 处理。合并阶段不承担这些工作。

| 阶段 | 职责 | 权威文档 |
|---|---|---|
| 阶段 1 | 拉取配置源、校验缓存并写 `.cache/manifest.json` | [下载与缓存](../download.md) |
| 阶段 2 | 基础源、扩展源与 SCEL 合并为 `msp_full.txt`、元数据与合并日志 | 本页 |
| 阶段 3～5 | 档位构包、二进制编码、结构/内容/Canary 校验与发布 | [构建五阶段](../build.md)、[二进制格式](../format.md)、[校验与 Canary](../validate.md)、[发布与回写](../release.md) |
| 实验与回退 | 跨源词频对齐（B2）的数学推导与评测结论 | [B2 频次对齐实验](../b2-ranking.md) |

## 2. 数据流总览

```mermaid
flowchart LR
  A["阶段 1：下载缓存"] --> B["31 个必选基础源"]
  A --> G["2 个扩展 YAML 与 SCEL"]
  C["可选基础源 composite（缓存提供）"]
  B --> D["解析与归一化"]
  C --> D
  D --> E["基础词与读音合并"]
  G --> F["扩展词清洗与打分"]
  E --> H["扩展过滤与最终排序"]
  F --> H
  H --> J["msp_full.txt"]
  J --> K["阶段 3 Builder"]
  J --> L["msp_full.meta.json 与合并日志"]
```

基础源清单、解析与清洗规则见[输入源与解析](inputs.md)。合并算法、频次模式与 A-safe 规则见[合并算法](merge.md)。`msp_full.txt`、元数据与写盘语义见[输出与元数据契约](outputs.md)。

## 3. 输入与输出概览

`[稳定契约]` **输入**由三部分组成：

- 31 个必选基础源与 1 个可选基础源 `rime-frost_composite.txt`，共 32 个基础源条目；
- 2 个扩展 YAML（萌娘百科与中文维基）；
- `.cache/scel/*.scel` 下图索排序的可选 SCEL 扩展词典。

阶段 1 的 33 个配置源包括 31 个基础源和 2 个扩展 YAML。`rime-frost_composite.txt` 不在阶段 1 的下载配置中，只作为阶段 2 的可选基础输入。精确对应关系与异常处理见[输入源与解析](inputs.md)。

**输出**包括 `msp_full.txt`、`msp_full.meta.json`，以及默认写入 `.tmp/merge_changelog.md` 的变更日志。`msp_full.txt` 使用四列 TSV（`词\t拼音\t频次\t来源`）。只有拼音合法且频次不低于 1 的词条会写入，Canary 探针不进入合并产物。完整编码、写入顺序与 Schema 见[输出与元数据契约](outputs.md)。

## 4. 执行入口

`[稳定契约]` `msp-dict merge` 的常用参数见下表。`--freq-mode` 只接受 `b1`、`b2`、`rrf`，未知值返回退出码 `2`。

| 参数 | 默认值 | 说明 |
|---|---|---|
| `--cache` | `.cache` | 阶段 1 缓存目录，也是基础源、扩展 YAML 与 SCEL 的根目录 |
| `--output` | `.tmp` | 输出目录，写入 `msp_full.txt` 与 `msp_full.meta.json` |
| `--changelog` | `.tmp/merge_changelog.md` | 变更日志路径；传入空字符串可跳过写入 |
| `--freq-mode` | `b1` | 频次模式：`b1` 为默认主路径，`b2` 为实验通道，`rrf` 为已回退模式 |
| `--strict-ext` | 关闭 | 扩展 YAML 缺失、为空或解析失败，或 SCEL 读取失败时直接失败；缺失 SCEL 文件不报错，默认模式仅告警并跳过 |
| `--no-extended` | 关闭 | 跳过扩展 YAML 与 SCEL；与 `--strict-ext` 同时使用时以本开关为准 |

基础源缺失、解析失败或输出写入失败时，命令返回退出码 `1`。成功时返回 `0`。

最小端到端示例（前提：阶段 1 已将基础源写入 `.cache/`）：

```bash
msp-dict merge \
  --cache .cache \
  --output .tmp

ls -lh .tmp/msp_full.txt .tmp/msp_full.meta.json .tmp/merge_changelog.md
```

上述命令省略 `--freq-mode`，默认使用 `b1`。扩展 YAML 缺失、为空或损坏，或者 SCEL 损坏时，追加 `--strict-ext` 会让流程中止。只需要基础词表时，使用 `--no-extended`。

## 5. 子页导航

- [输入源与解析](inputs.md)：32 个基础源清单、与阶段 1 的对应关系、扩展输入、解析边界，以及 `4 MiB` 单行上限。
- [合并算法](merge.md)：基础词与读音合并、B1/B2/RRF 策略、多音字、A-safe 权威，以及扩展打分排序。
- [输出与元数据契约](outputs.md)：最终顺序、TSV、写盘过滤、原子写入、变更日志，以及唯一完整的 `msp_full.meta.json` Schema。
- [验证与限制](verification.md)：`AC-M01～AC-M23` 索引、测试函数映射、验证命令、性能边界与现存限制。
