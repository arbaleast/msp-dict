---
title: "词库合并：验证与限制"
linkTitle: "验证与限制"
weight: 64
description: "Stage 2 AC-M01～AC-M22、AC-M23a/AC-M23b 索引、长期验证命令、测试映射、运行资源边界与现存限制"
aliases:
  - "/docs/dev/merge/validation/"
---

> 返回 [合并总览](_index.md)。输入契约见[输入源与解析](inputs.md)。算法与频次模式见[合并算法](merge.md)。输出契约见[输出与元数据契约](outputs.md)。

## 1. 验证范围

`[稳定契约]` 本页定义阶段 2 合并的长期验收索引。`AC-M01～AC-M22` 与拆分后的 `AC-M23a`/`AC-M23b` 共 24 条，覆盖输入解析、基础合并、频次模式、扩展打分、输出契约、异常路径与确定性。稳定验收目标见 §3，当前测试函数与子测试映射见 §4；测试映射以仓库当前 `internal/pipeline` 测试为准，不记录一次性审计基线、机器环境或临时性能快照。

所有测试文件与函数都位于 `internal/pipeline`。§3 只列稳定目标，§4 列出当前测试函数、子测试与共用关系。

## 2. 验证命令与 CI 入口

### 本地推荐验证命令

```bash
# 阶段 2 合并与相关边界测试
go test -count=1 ./internal/pipeline

# 全仓库竞态检测
go test -race ./...
```

### CI 实际执行命令

CI 配置见 [`.github/workflows/test.yml`](https://github.com/arbaleast/msp-dict/blob/main/.github/workflows/test.yml)。测试矩阵使用 Go 1.26：

- Linux：执行 `bash scripts/verify.sh`，再以 `CGO_ENABLED=1` 执行 `go test -race ./...`；
- Windows：执行 `go test -v ./...`；
- 两个平台：构建 CLI 二进制后运行 `--help` 与 `crawl --help` 冒烟，并检查 `.env` 未被跟踪。

### 可选 benchmark 冒烟命令

```bash
go test -run='^$' -bench='.' -benchtime=1x ./internal/pipeline
```

常规发布前仍执行全仓库 CI 检查。改动涉及合并产物语义、Schema、CLI 行为或测试夹具时，应在同一提交说明中写明“旧行为 → 新行为”与原因。

## 3. 稳定验收目标

| 编号 | 类别 | 稳定验收目标 |
|---|---|---|---|
| AC-M01 | 输入解析 | 三列与两列基础词行可解析，空行、注释与 `---` 头跳过 |
| AC-M02 | 输入解析 | 两列拼音行频次记为 `1`；纯词频行拼音为空 |
| AC-M03 | 输入解析 | 扩展 YAML 仅取 `...` 行后的正文并执行扩展词清洗 |
| AC-M04 | 输入解析 | 三列与两列的负频次输入被静默跳过 |
| AC-M05 | 合并规则 | 跨源词级 max、零频不覆盖、全零词表确定性顺序 |
| AC-M06 | 合并规则 | B1 对三个常量频次源统一降级为 `1` |
| AC-M07 | 合并规则 | B1 降级后的字频权重、Bigram 统计与基础合并口径 |
| AC-M08 | 合并规则 | 多音字读音保留及读音级最高频拼写选择 |
| AC-M09 | 合并规则 | A-safe 四种权威情形与 `dropped_ext_bad_reading` 累计 |
| AC-M10 | 输出契约 | 端到端生成 `msp_full.txt`、元数据与变更日志 |
| AC-M11 | 输出契约 | 元数据关键字段与合并/写盘统计读数 |
| AC-M12 | 输出契约 | 四列 TSV、无 BOM、写盘过滤与统计口径一致 |
| AC-M13 | 扩展词 | `--no-extended` 排除扩展 YAML 与 SCEL 词条 |
| AC-M14 | 扩展词 | `--strict-ext` 遇损坏 SCEL 返回错误，默认模式仅告警 |
| AC-M15 | 输出契约 | 无源时 `sources` 序列化为 `[]` 而非 `null` |
| AC-M16 | 扩展词 | 扩展词按 `primary → secondary → 词长 → word → pinyin` 排序且位于基础行之后 |
| AC-M17 | 输出契约 | 合并产物不注入 Canary 探针词条 |
| AC-M18 | 输入解析 | 4 列 TSV 输入行因末列非数字被整行跳过 |
| AC-M19 | 输入解析 | 基础源与扩展词典超过 `4 MiB` 单行均返回错误 |
| AC-M20 | 输出契约 | 默认变更日志路径生效，写入失败向调用方传播 |
| AC-M21 | 输出契约 | `.part` + `rename` 原子写、临时文件清理与 SHA 错误传播 |
| AC-M22 | 输出契约 | 输出为 UTF-8 无 BOM，写出前统一规范化拼音 |
| AC-M23a | 扩展词 | 已有基础项仅限可落盘行（频次不低于 `1`）才屏蔽扩展词 |
| AC-M23b | 扩展词 | 缺失扩展 YAML 时发出包含扩展源名称与“缺失或为空”的告警 |

断言细节按主题归纳如下：

- 输入解析：三列与两列格式、扩展 YAML 的 `...` 边界与清洗、负频次跳过、4 列 TSV 跳过、超长行错误。流式与非流式入口的解析一致性由 `TestBatch3ParsersStreamParityAndBoundaries` 锁定。单行上限唯一归属[输入源与解析](inputs.md)。
- 合并规则：跨源词级 max 与零频保护；B1 三常量源降级不改变非常量源；多音字保留与读音级拼写选择；A-safe 权威集合、扩展冲突累计和零频边界。
- 扩展词：`--no-extended` 与 `--strict-ext` 的行为差异；扩展打分全序与基础/扩展分界；`existing` 仅纳入可落盘基础行；缺失扩展源告警；B1/B2/RRF 下扩展加载和告警一致性。
- 输出契约：端到端产物、元数据空数组、非零统计、无 Canary 注入、变更日志默认路径与错误传播、原子写入与 SHA 错误、输出编码与归一化。
- 异常与确定性：超长行、写失败、损坏 SCEL 与 SHA 失败均返回错误。全零基础词表、扩展词首次胜出与全序排序、B2 对齐条目的文件排序、RRF 十次运行一致性也由对应测试覆盖。

## 4. 测试映射

`[当前实现]` 稳定验收目标到当前测试的映射如下。共用函数时，各 AC 通过不同断言或子测试覆盖；函数名和子测试名是稳定锚点，不附易变行号。

| AC | 当前测试函数 | 子测试 / 共用关系 |
|---|---|---|
| AC-M01、AC-M02、AC-M03 | `TestParseRimeAndExtendedClean` | 共用函数，按输入样例分别断言 |
| AC-M04 | `TestAC_M04_ThreeColumnNegativeFreq` | 独立测试 |
| AC-M05 | `TestAC_M05_CrossSourceMaxFreq`、`TestMergeBaseZeroFreqDoesNotOverride`、`TestMergeBaseAllZeroDeterministicOrder` | 三个测试共同覆盖 |
| AC-M06、AC-M07 | `TestFlattenConstantFreqB1AndMergeBase` | 共用函数；分别验证降级与字频/Bigram 口径 |
| AC-M08、AC-M09 | `TestMergeBasePolyphonicAndASafeAuthority` | 共用函数；分别验证多音字与 A-safe 情形 |
| AC-M10、AC-M11 | `TestRunMergeEndToEndAndMetadata` | 共用函数；分别验证端到端产物与元数据 |
| AC-M12 | `TestRunMergeEndToEndAndMetadata`、`TestAC_M22_NormalizeAndEncoding` | 两个函数按输出与编码断言互补 |
| AC-M13、AC-M14 | `TestRunMergeNoExtendedAndStrictExt` | 共用函数；分别验证跳过与严格失败 |
| AC-M15 | `TestAC_M_metaSourcesEmptyIsArray`、`TestRunMergeEndToEndAndMetadata` | 空数组断言与端到端交叉覆盖 |
| AC-M16 | `TestAC_M16_ExtendedScoringOrder` | 独立测试 |
| AC-M17 | `TestAC_M17_MergeDoesNotInjectCanary` | 独立测试 |
| AC-M18 | `TestAC_M18_FourColumnTSVIsSkipped` | 独立测试 |
| AC-M19 | `TestAC_M19_OverlongLineReturnsError` | 独立测试 |
| AC-M20 | `TestAC_M20_ChangelogDefaultAndWriteFailure` | 独立测试 |
| AC-M21 | `TestAC_M21_AtomicOutputsAndSHAErrors` | 独立测试 |
| AC-M22 | `TestAC_M22_NormalizeAndEncoding` | 独立测试 |
| AC-M23a | `TestAC_M23_ExistingWritableOnlyAndExtWarning` | 子测试 `freq0_base_does_not_block_ext` |
| AC-M23b | `TestAC_M23_ExistingWritableOnlyAndExtWarning` | 子测试 `missing_ext_warns` |

测试函数与文件对应如下：

- `internal/pipeline/merge_test.go`：`TestParseRimeAndExtendedClean`、`TestFlattenConstantFreqB1AndMergeBase`、`TestMergeBasePolyphonicAndASafeAuthority`、`TestRunMergeEndToEndAndMetadata`、`TestRunMergeNoExtendedAndStrictExt`、`TestAC_M16_ExtendedScoringOrder`、`TestAC_M17_MergeDoesNotInjectCanary`、`TestAC_M18_FourColumnTSVIsSkipped`、`TestAC_M19_OverlongLineReturnsError`、`TestAC_M_metaSourcesEmptyIsArray`、`TestAC_M04_ThreeColumnNegativeFreq`、`TestAC_M05_CrossSourceMaxFreq`、`TestAC_M20_ChangelogDefaultAndWriteFailure`、`TestAC_M21_AtomicOutputsAndSHAErrors`、`TestAC_M22_NormalizeAndEncoding`、`TestAC_M23_ExistingWritableOnlyAndExtWarning`、`TestMergeBaseZeroFreqDoesNotOverride`、`TestMergeBaseAllZeroDeterministicOrder`。
- `internal/pipeline/merge_batch2_test.go`：`TestBatch2ExtendedLoadingParityAcrossModes`、`TestBatch2StrictExtWarningsParity`，覆盖 B1/B2/RRF 的扩展加载与警告口径一致。
- `internal/pipeline/batch3_contract_test.go`：`TestBatch3ParsersStreamParityAndBoundaries`、`TestBatch3SourceListsReturnCopies`、`TestBatch3MapQueries`，覆盖流式解析边界、清单副本与字典查询。
- `internal/pipeline/batch3_bench_test.go`：`BenchmarkParseRime`、`BenchmarkParseExtended`，用于解析器基准冒烟。

RRF 补充测试位于 `internal/pipeline/merge_test.go`：`TestRRFNormalizeFreqMode`、`TestRRFCompetitionRanking`、`TestRRFMissingAndZeroFreqSkipped`、`TestRRFFusionAndTotalOrderTieBreak`、`TestRRFDeterminismTenRuns`。

B2 实验通道测试位于 `internal/pipeline/b2_ranking_test.go`，完整函数名为：`TestAC_B2_01_DefaultB1Unchanged`、`TestAC_B2_02_InvalidFreqMode`、`TestAC_B2_03_MedianOddAndWordLevelAnchors`、`TestAC_B2_04_MedianEvenFloors`、`TestAC_B2_05_Shrinkage`、`TestAC_B2_06_ClampBoundaries`、`TestAC_B2_07_Determinism`、`TestAC_B2_08_ZeroAnchorsUsesPrior`、`TestAC_B2_09_ConstantSourcesExempt`、`TestAC_B2_10_MissingReferenceFails`、`TestAC_B2_11_ZeroAndFloor`、`TestAC_B2_12_OverflowGuard`、`TestAC_B2_13_MetaAuditFields`、`TestAC_B2_14_LineFormatCompatible`、`TestAC_B2_15_RegressionStructural`。其中 B2 的数学推导与评测数据见 [B2 频次对齐实验](../b2-ranking.md)。

## 5. 运行资源特征与当前限制

`[稳定契约]` 单行上限为 `4 MiB`。详细触发条件与错误口径只归属[输入源与解析](inputs.md)。

`[当前实现]` 合并读取基础源与扩展源后，会在内存中保留解析结果，再完成基础合并、扩展打分与最终排序。内存占用随总词条数和扩展输入量增长。输出阶段使用缓冲写文件。解析器性能冒烟入口为 `BenchmarkParseRime`、`BenchmarkParseExtended`；全链路合并没有仓库内长期 benchmark 基线。单次本地运行不足以推断平台或规模上限。

`[实验性]` B2 文档中的 `≤+5%` 提升目标与调优数字尚未附带仓库内 benchmark 证据。这些指标按“待基准验证”处理；默认发布主线不使用该目标作为门禁。

## 6. 现存限制

| 状态 | 限制 | 影响与边界 |
|---|---|---|
| 锁定行为 | `--freq-mode rrf` 代码与 CLI 继续保留，但评审已回退、不推荐启用 | 新产物应使用默认 `b1`；RRF 的融合与频次语义只用于兼容和验证测试 |
| 实验性 | B2 默认关闭且仍属实验通道 | 缺参考源会失败；参数与评测结论见 [B2 频次对齐实验](../b2-ranking.md) |
| 锁定行为 | 合并输出不是跨文件事务 | `msp_full.txt` 替换后若元数据或变更日志写入失败，命令返回错误但不会回滚已替换的输出文件 |
| 锁定行为 | 元数据包含生成时间与源文件 mtime | `generated_at`、`modified_at` 变化导致元数据不保证跨次运行字节一致；文本与 SHA 可复现 |
| 锁定行为 | 合并为全内存处理 | 资源需求随输入规模增长；单行文本解析上限为 `4 MiB`，不支持超长单行的流式切分 |

已解决历史项归档：早期“扩展源缺失默认静默跳过”的说明已不再适用。默认模式现在会发出告警，严格模式会失败。详见[输入源与解析](inputs.md)。
