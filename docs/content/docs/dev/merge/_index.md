---
title: "词库合并规格"
linkTitle: "合并与排序"
weight: 60
description: "Merge 阶段职责边界、输入输出概览、CLI 与规则导航（AC-M01～M23）"
aliases: ["/docs/specs/merge/"]
---

> 状态：已实现 — 对应包 `internal/pipeline`（`merge.go`、`merge_test.go`）与 CLI `msp-dict merge`。
> 本文是 Merge 阶段的入口页，只给全貌与导航；输入解析细节见 [输入与解析](sources.md)，合并与写盘契约见 [规则与输出](rules.md)，验收与限制见 [验证与限制](validation.md)。

---

## 1. Merge 是什么

Merge 负责将基础词库、扩展词库及 SCEL 数据整合为统一的全量词表，完成解析、清洗、词级合并、读音过滤和扩展词排序。Merge 的输出由 Stage 3 Builder 消费。档位裁剪、别名展开和二进制编码不属于 Merge 职责。

### 1.1 明确非目标（Non-Goals）

- **不做 G2P / 自动注音**：拼音完全来自上游词库；没有拼音的行不参与写盘，详见 [规则与输出](rules.md)。
- **不做档位裁剪**：`lite`、`standard`、`full` 的 `Limit`、`ExcludeSingle`、`ExtendedRatio` 在 Stage 3 生效，见 [二进制格式规格](../format.md) §3。
- **不把 B2 / RRF 作为默认产线**：两者已实现并可由 CLI 接受，但 B2 是实验通道、RRF 按评审结论回退且不推荐启用；数学推导与状态见 [B2 频次对齐实验](../b2-ranking.md)。
- **不做二进制编码**：`msp_full.txt` 之后的一切由 Builder 负责。
- **不注入 Canary 探针**：探针在 Stage 3 的 `buildCanaryRelease`（`internal/pipeline/releases.go`）写入独立 `*_canary.dat`。
- **不做 v-alias 展开**：别名展开、别名去重键 `(aliasCode, word)`、撞位守卫 `rankGroup` 与 `MaxTotalEntries` 预算拆分均属 Stage 3，见 [二进制格式规格](../format.md) §3.5～3.6。
- **不覆盖相邻文档**：[构建五阶段](../build.md) 负责流水线总览；[词源下载](../download.md) 负责缓存与 manifest；[校验与 Canary](../validate.md) 负责探针验活；[diff](../diff.md) 与 [patch](../patch.md) 负责产物对比与叠加。

### 1.2 非本目录职责 → 参见文档

| 相邻职责 | 权威文档 |
|---|---|
| Stage 1 下载缓存与清单 | [词源下载](../download.md) |
| B2 数学推导与 RRF 评审结论 | [B2 频次对齐实验](../b2-ranking.md) |
| 二进制编码格式与 Profile | [二进制格式规格](../format.md) |
| Stage 3～5 构包、校验与发布 | [构建五阶段](../build.md)、[校验与 Canary](../validate.md)、[发布与回写](../release.md) |

---

## 2. 在五阶段流水线中的位置

Stage 1 `download` 把 33 个配置源拉入 `.cache/` 并写 `manifest.json`；Stage 2 `merge` 读入这些源并产出 `msp_full.txt` 与 `msp_full.meta.json`；Stage 3 `build-releases` 按 Profile 裁剪并编码为 `.dat`；Stage 4 `validate` 校验格式与 Canary；Stage 5 `release` 编排发布与回写。爬虫子系统 `internal/crawler` 只补充 SCEL 与热词，不改写上述阶段边界。

---

## 3. 完整数据处理流程

```mermaid
flowchart LR
  A[Stage 1 下载缓存] --> B[基础源 31 必选 + 1 可选]
  B --> C[解析基础词库与拼音归一化]
  C --> D[基础词合并：词级与读音级 max]
  D --> E[频次口径处理：默认 b1 / 实验 b2 / 回退 rrf]
  A --> G[扩展 YAML 2 个与 SCEL glob]
  G --> H[清洗扩展词：CJK、长度与拼音校验]
  H --> I[扩展打分与排序]
  E --> F[A-safe 读音权威]
  F --> J[msp_full.txt]
  I --> J
  J --> K[Stage 3 Builder]
  J --> L[msp_full.meta.json 与 changelog]
```

图中 RRF 分支表示代码已保留且 CLI 接受，不代表推荐启用；正式产线默认仍为 `b1`。

---

## 4. 输入与输出概览

[稳定契约] 以下输入分类与产物路径属于对外契约；具体实现入口与临时路径可随重构调整。

### 4.1 输入概览

- 基础源：`MergeBaseFiles()` 共 32 条 = **31 个必选 + 1 个可选**（`rime-frost_composite.txt`）。清单与解析规则见 [输入与解析](sources.md)。
- 扩展源：`MergeExtendedFiles()` 固定 2 个 YAML（`ext-moegirl.dict.yaml`、`ext-zhwiki.dict.yaml`）；SCEL 通过 `<cache>/scel/*.scel` 字典序 glob 加载。
- Stage 1 的 33 个配置源指 31 个必选基础源 + 2 个扩展 YAML；SCEL 是按需补充源，不计入该 33。

### 4.2 输出概览

| 产物 | 默认路径 | 说明 |
|---|---|---|
| 全量词表 | `<output>/msp_full.txt` | UTF-8、无 BOM、4 列 TSV；行序与过滤见 [规则与输出](rules.md) |
| 元数据 | `<output>/msp_full.meta.json` | 完整字段表唯一归属 [规则与输出](rules.md) |
| 合并统计 | `.tmp/merge_changelog.md` | 默认隔离根目录 CHANGELOG；可由 `--changelog` 改写或置空跳过 |

`RunMerge` 返回可写入行数；解析失败、写盘失败与元数据失败都返回 `0, err`，CLI 映射为退出码 `1`。

---

## 5. 执行方式

[稳定契约] `msp-dict merge` 的参数、默认值与退出码如下；示例仅使用当前 CLI 已支持的 flag。

```bash
msp-dict merge --cache .cache --output .tmp --changelog .tmp/merge_changelog.md
msp-dict merge --no-extended --output .tmp
msp-dict merge --strict-ext --output .tmp
msp-dict merge --freq-mode b2 --output .tmp
```

| `MergeOptions` 字段 | CLI flag | 默认 | 说明 |
|---|---|---|---|
| `CacheDir` | `--cache` | `.cache` | 词源目录 |
| `OutputDir` | `--output` | `.tmp` | 输出目录 |
| `ChangelogPath` | `--changelog` | `.tmp/merge_changelog.md` | 统计文件；空串表示不写 |
| `NoExtended` | `--no-extended` | `false` | 完全跳过扩展 YAML 与 SCEL |
| `StrictExt` | `--strict-ext` | `false` | 扩展源缺失或解析失败由告警升级为错误 |
| `FreqMode` | `--freq-mode` | `b1` | `b1` 默认；`b2` 实验；`rrf` 代码保留但不推荐启用 |

非法 `--freq-mode` 由 `NormalizeFreqMode` 返回 `未知的 freq-mode: %q（可选: b1, b2, rrf）`，CLI 退出码 `2`。完整行为边界见 [规则与输出](rules.md) 与 [验证与限制](validation.md)。

### 5.1 最小端到端示例

以下示例假设阶段 1 已准备好 `.cache/`（31 个必选基础源与 2 个扩展 YAML；SCEL 可按需放在 `.cache/scel/`）：

```bash
# 阶段 1：如尚未缓存，先下载到 .cache/
msp-dict download --cache .cache

# 阶段 2：按默认 b1 模式合并；默认输出 .tmp/msp_full.txt、.tmp/msp_full.meta.json
# 与 .tmp/merge_changelog.md
msp-dict merge --cache .cache --output .tmp

# 核对关键产物
head -n 3 .tmp/msp_full.txt
sed -n '1,24p' .tmp/msp_full.meta.json
test -s .tmp/merge_changelog.md && echo "merge changelog ok"

# 可选：要求扩展 YAML 缺失/为空或已有 SCEL 解析失败时直接报错
msp-dict merge --cache .cache --output .tmp --strict-ext
```

默认模式在扩展源缺失时只告警并跳过；`--strict-ext` 会放大扩展侧错误，二者差异见 [输入与解析](sources.md)。`--freq-mode b2` 属于实验通道，`--freq-mode rrf` 属于已回退能力，均不改变上面的输入输出路径。

---

## 6. 核心规则导航

本文按 [写作指南](../writing-guide.md) 的分级标签说明维护约束：[稳定契约] 表示对外行为与安全规则，[当前实现] 表示可随重构调整的 Go 符号、临时路径或测试锚点；[实验性] 与 [已回退] 仅标注非默认通道。

| 主题 | 文档 |
|---|---|
| 32 条基础源、扩展 YAML、SCEL glob、解析上限、4 列 TSV 跳过、扩展源告警 | [输入与解析](sources.md) |
| 词级 / 读音级 max、B1 降级、B2 / RRF 状态、A-safe 四态、打分排序、写盘与 Metadata Schema | [规则与输出](rules.md) |
| AC-M01～M23 映射、补充测试、确定性、性能红线与已知限制三态 | [验证与限制](validation.md) |

---

## 7. 阶段职责边界

Merge 不感知 Canary 探针：`internal/pipeline/merge.go` 无探针常量与注入逻辑；探针仅由 `internal/pipeline/releases.go` 的 `buildCanaryRelease` 写入独立文件。合并产物不含探针，因此不存在被探针覆盖的可能。

Merge 不做档位裁剪、别名展开、字节布局编码或 Windows 导入诊断；这些分别由 [构建五阶段](../build.md)、[二进制格式规格](../format.md)、[校验与 Canary](../validate.md) 负责。

---

## 8. 相关文档

- [词源下载](../download.md)
- [构建五阶段](../build.md)
- [二进制格式规格](../format.md)
- [B2 频次对齐实验](../b2-ranking.md)
- [校验与 Canary](../validate.md)
- [发布与回写](../release.md)
- [diff 语义对比](../diff.md)
- [patch 词库叠加](../patch.md)
