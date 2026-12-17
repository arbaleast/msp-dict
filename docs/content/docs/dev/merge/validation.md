---
title: "词库合并：验证与已知限制"
linkTitle: "验证与限制"
weight: 63
description: "AC-M01～M23 验收矩阵、补充测试、确定性与性能边界、已知限制三态"
---

> 返回 [Merge 入口](_index.md)。规则口径见 [规则与输出](rules.md)，输入边界见 [输入与解析](sources.md)。

---

## 1. 验证范围

本页依据基线 `4f79429`（`4f79429155566281f87fce712bed0eabcf31da74`）核对文档与代码事实；注释类问题的修复状态以 `e2a1a23` 为准。本机实测命令：

```bash
PATH="$REPO/.tmp/gotoolchain/go/bin:$PATH" \
GOTOOLCHAIN=local \
TMPDIR=/data/dsh/home/.cache/msp-dict-p0-tmp \
GOCACHE=/data/dsh/home/.cache/msp-dict-p0-gocache \
GOPATH=/data/dsh/home/.cache/msp-dict-p0-gopath \
GOMODCACHE=/data/dsh/home/.cache/msp-dict-p0-gopath/pkg/mod \
GOFLAGS=-buildvcs=false \
go test -v -count=1 ./internal/pipeline
```

结果：`ok  github.com/arbaleast/msp-dict/internal/pipeline  2.695s`。非致命告警来自故意构造的缺失扩展源、15 字节损坏 SCEL 与 variant-summary 夹具。

版本差异：本机 `.tmp/gotoolchain/go/bin/go` 为 `go1.27.5`，CI `.github/workflows/test.yml` 使用 Go 1.26；本次 **未执行** `-race`。Mermaid 渲染依据 OINK v1.9.0 内置 `mermaid.min.js` 12.4.0，浏览器实测待 CI 确认。

---

## 2. 验收矩阵索引

[当前实现]
下表测试函数名、文件路径与行号锚点是当前实现定位锚点，会随重构调整；AC 行为断言以 [规则与输出](rules.md) 为准。

23 条 AC-M 全部满足；状态 `PASS` 表示基线测试存在并通过。

| 编号 | 类别 | 状态 | 对应测试函数 |
|---|---|---|---|
| AC-M01 | 输入解析 | PASS | `TestParseRimeAndExtendedClean`（`internal/pipeline/merge_test.go:13`） |
| AC-M02 | 输入解析 | PASS | `TestParseRimeAndExtendedClean`（`:13`） |
| AC-M03 | 输入解析 | PASS | `TestParseRimeAndExtendedClean`（`:13`） |
| AC-M04 | 输入解析 | PASS | `TestAC_M04_ThreeColumnNegativeFreq`（`:384`） |
| AC-M05 | 合并规则 | PASS | `TestAC_M05_CrossSourceMaxFreq`（`:394`）、`TestMergeBaseZeroFreqDoesNotOverride`（`:582`）、`TestMergeBaseAllZeroDeterministicOrder`（`:606`） |
| AC-M06 | 合并规则 | PASS | `TestFlattenConstantFreqB1AndMergeBase`（`:51`） |
| AC-M07 | 合并规则 | PASS | `TestFlattenConstantFreqB1AndMergeBase`（`:51`） |
| AC-M08 | 合并规则 | PASS | `TestMergeBasePolyphonicAndASafeAuthority`（`:90`） |
| AC-M09 | 合并规则 | PASS | `TestMergeBasePolyphonicAndASafeAuthority`（`:90`） |
| AC-M10 | 输出契约 | PASS | `TestRunMergeEndToEndAndMetadata`（`:151`） |
| AC-M11 | 输出契约 | PASS | `TestRunMergeEndToEndAndMetadata`（`:151`） |
| AC-M12 | 输出契约 | PASS | `TestRunMergeEndToEndAndMetadata`（`:151`） |
| AC-M13 | 扩展词 | PASS | `TestRunMergeNoExtendedAndStrictExt`（`:221`） |
| AC-M14 | 扩展词 | PASS | `TestRunMergeNoExtendedAndStrictExt`（`:221`） |
| AC-M15 | 输出契约 | PASS | `TestAC_M_metaSourcesEmptyIsArray`（`:355`）、`TestRunMergeEndToEndAndMetadata`（`:151`） |
| AC-M16 | 扩展词 | PASS | `TestAC_M16_ExtendedScoringOrder`（`:262`） |
| AC-M17 | 输出契约 | PASS | `TestAC_M17_MergeDoesNotInjectCanary`（`:295`） |
| AC-M18 | 输入解析 | PASS | `TestAC_M18_FourColumnTSVIsSkipped`（`:319`） |
| AC-M19 | 输入解析 | PASS | `TestAC_M19_OverlongLineReturnsError`（`:340`） |
| AC-M20 | 输出契约 | PASS | `TestAC_M20_ChangelogDefaultAndWriteFailure`（`:429`） |
| AC-M21 | 输出契约 | PASS | `TestAC_M21_AtomicOutputsAndSHAErrors`（`:455`） |
| AC-M22 | 输出契约 | PASS | `TestAC_M22_NormalizeAndEncoding`（`:503`） |
| AC-M23 | 扩展词 | PASS | `TestAC_M23_ExistingWritableOnlyAndExtWarning`（`:546`） |

AC-M06 与 AC-M07 的正确映射是 `TestFlattenConstantFreqB1AndMergeBase`；旧文档误写为 `TestParseRimeAndExtendedClean`，本次已订正。

---

## 3. 输入解析测试

- `TestParseRimeAndExtendedClean`（`:13`）：3 列 Rime 行取词/拼音/频次；跳过注释与 `---` 头；2 列拼音行 `Freq=1`；2 列纯词频行 `Pinyin=""`；扩展 YAML 仅取 `...` 后正文。
- `TestAC_M04_ThreeColumnNegativeFreq`（`:384`）：3 列负频次与 2 列负频次均静默跳过。
- `TestAC_M18_FourColumnTSVIsSkipped`（`:319`）：4 列 TSV 因最后一列非数字而整行跳过，不报错。
- `TestAC_M19_OverlongLineReturnsError`（`:340`）：`ParseRimeContent` 与 `ParseExtendedDict` 超出输入侧单行上限时都返回错误（上限与错误处理见 [输入与解析](sources.md#52-单行-4-mib-上限与错误处理)）。
- `TestAC_M22_NormalizeAndEncoding`（`:503`）：写出前统一 `format.NormalizePinyin`，输入首 BOM 剥离并校验 `utf8.ValidString`。

---

## 4. 合并规则测试

- `TestAC_M05_CrossSourceMaxFreq`（`:394`）：跨源取词级 max，多音读音全部保留。
- `TestFlattenConstantFreqB1AndMergeBase`（`:51`）：B1 三源频次降为 1，非常量源不变；`BuildCharWeight` 按降级后的 1 计。
- `TestMergeBasePolyphonicAndASafeAuthority`（`:90`）：A-safe 四情形与扩展 `(word,code)` 去重。
- `TestMergeBaseZeroFreqDoesNotOverride`（`:582`）：`Freq=0` 不覆盖已有正频次，也不覆盖首条 0。
- `TestMergeBaseAllZeroDeterministicOrder`（`:606`）：全零词表顺序稳定，不受 map 遍历影响。

---

## 5. 扩展词测试

- `TestRunMergeNoExtendedAndStrictExt`（`:221`）：`--no-extended` 排除扩展词；`StrictExt` 遇损坏 SCEL 返回错误，默认仅告警。
- `TestAC_M16_ExtendedScoringOrder`（`:262`）：`primary → secondary → 词长 → word → pinyin` 排序，扩展行整体在基础行之后。
- `TestAC_M23_ExistingWritableOnlyAndExtWarning`（`:546`）：`existing` 仅含 `Freq >= 1` 的可落盘基础行；非 `--strict-ext` 下扩展 YAML 缺失向 `stderr` 告警。
- `TestBatch2ExtendedLoadingParityAcrossModes`（`internal/pipeline/merge_batch2_test.go:78`）与 `TestBatch2StrictExtWarningsParity`（`:99`）：B1/B2/RRF 模式下扩展加载与告警口径一致。

---

## 6. 输出契约测试

- `TestRunMergeEndToEndAndMetadata`（`:151`）：端到端产出 txt、meta、changelog；meta 含非零 `dropped_ext_bad_reading`。
- `TestAC_M_metaSourcesEmptyIsArray`（`:355`）：无源时 `sources` 序列化为 `[]`，不是 `null`。
- `TestAC_M17_MergeDoesNotInjectCanary`（`:295`）：产物不含 `cikutanzhen` / `zuiweitan`。
- `TestAC_M20_ChangelogDefaultAndWriteFailure`（`:429`）：默认 changelog 落在 `.tmp/merge_changelog.md`，写失败返回错误。
- `TestAC_M21_AtomicOutputsAndSHAErrors`（`:455`）：`.part` + `rename` 原子写；`Fprintf`、`Close`、`sha256File`、`os.WriteFile` 错误均上抛，失败清理临时文件。
- `TestAC_M22_NormalizeAndEncoding`（`:503`）：UTF-8、无 BOM、拼音归一化口径。
- `TestBatch3ParsersStreamParityAndBoundaries`（`internal/pipeline/batch3_contract_test.go:87`）：流式与非流式入口逐行判定一致。
- `TestBatch3SourceListsReturnCopies`（`:10`）与 `TestBatch3MapQueries`（`:57`）：包级清单与字典查询返回副本，防止调用方篡改共享状态。

---

## 7. 异常路径与补充测试

[当前实现] 以下测试函数名与文件名用于定位于当前实现，行为契约见 [规则与输出](rules.md)。

- 错误返回与原子回滚：`TestAC_M19_OverlongLineReturnsError`、`TestAC_M21_AtomicOutputsAndSHAErrors`、`TestAC_M20_ChangelogDefaultAndWriteFailure`。
- `StrictExt` / 超长行 / SHA 异常：`TestRunMergeNoExtendedAndStrictExt`、`TestBatch2StrictExtWarningsParity`、`TestAC_M19_OverlongLineReturnsError`、`TestAC_M21_AtomicOutputsAndSHAErrors`。
- RRF 未并入 AC-M 编号的 5 项测试：`TestRRFNormalizeFreqMode`（`:642`）、`TestRRFCompetitionRanking`（`:651`）、`TestRRFMissingAndZeroFreqSkipped`（`:704`）、`TestRRFFusionAndTotalOrderTieBreak`（`:741`）、`TestRRFDeterminismTenRuns`（`:780`）。
- B2 实验通道：`internal/pipeline/b2_ranking_test.go` 中从 `TestAC_B2_01_DefaultB1Unchanged` 至 `TestAC_B2_15_RegressionStructural` 共 15 项，覆盖默认 b1 不变、非法 freq-mode、中位数、收缩钳位、确定性、先验、常量源豁免、缺参考源、零频与下界、溢出守卫、meta 审计字段、行格式兼容与结构回归。`merge_batch2_test.go` 另覆盖扩展加载与告警 parity。
- 性能基准：`BenchmarkParseRime` 与 `BenchmarkParseExtended`（`internal/pipeline/batch3_bench_test.go:19`、`:35`）；可在本地外置缓存下执行 `go test -run='^$' -bench='.' -benchtime=1x ./internal/pipeline` 做编译冒烟。

---

## 8. 确定性验证

- 基础词级 max 与读音级 max 均按首次出现顺序破同值；全零词表由 `TestMergeBaseAllZeroDeterministicOrder` 锁定。
- 扩展去重 `(code, word)` 首次胜出；扩展排序最终 tie-breaker 依次为词长、word、pinyin。
- `freq_alignment.sources` 按 `file` 字典序排序，避免 map 遍历影响 B2 审计字段顺序。
- RRF 十次重复运行一致性由 `TestRRFDeterminismTenRuns` 覆盖。
- 原子写与输出 SHA 由 `TestAC_M21_AtomicOutputsAndSHAErrors` 覆盖，避免跨次运行读到半截产物。

---

## 9. 性能与资源限制

- 全内存：所有源先整体读入 `[][]RawEntry`，`MergeBase` 建 `wordFreq`/`wordPinyins`/`wordPyOrder`，`MergeExtended` 再建 `existing`/`pinyinCount`/`extMap`/`scored`；无流式合并模式。
- 220 万级词表峰值内存约为原始文本的 3～5 倍。
- 规模上限：无显式常量；受 Stage 3 的 uint32 偏移限制，单文件 ≤ 4 GiB。
- 单行上限与超限错误处理统一见 [输入与解析](sources.md#52-单行-4-mib-上限与错误处理)；两个解析器均经 `scanner.Err()` 上抛（AC-M19）。
- 去重 map 键为 `(code, word)` 字符串对，词表越大 GC 压力越明显；不建议在 Merge 阶段逐条落盘。
- B2 设计目标 `≤+5%` 耗时、220 万行约数秒；**仓库内尚无实测基准落证**，不得作为已验证性能承诺。

---

## 10. 已知限制（三态）

| 状态 | 条目 | 代码 / 测试依据 |
|---|---|---|
| 锁定行为 | 4 列 TSV 会被整表丢弃 | `ParseRimeFromReader` 以最后一列为频次；`TestAC_M18_FourColumnTSVIsSkipped` |
| 锁定行为 | 全内存合并，无流式模式 | `RunMerge` 读入所有源；`TestAC_M05_CrossSourceMaxFreq` 等依赖完整词表 |
| 锁定行为 | `--no-extended` 与「扩展全部缺失」在 meta 中不可区分 | 两者都只留下基础源 `sources`；`TestRunMergeNoExtendedAndStrictExt` |
| 锁定行为 | 单文件 ≤ 4 GiB | Stage 3 uint32 偏移约束，Merge 无独立上限常量 |
| 待解决问题 | RRF 代码保留但按评审结论回退 | `mergeRRF`（`internal/pipeline/merge.go`）与 CLI `--freq-mode rrf` 仍可用；[B2 频次对齐实验](../b2-ranking.md) 评审结论为不推荐启用，后续清理决策未定 |
| 待解决问题 | B2 `≤+5%` / 220 万行约数秒缺少仓库实测落证 | `BenchmarkParseRime` / `BenchmarkParseExtended` 存在，但无对应规模报告 |
| 已解决（移除并归档） | 超长行静默截断 | `scanner.Err()` 返回错误；`TestAC_M19_OverlongLineReturnsError` |
| 已解决（移除并归档） | `meta.sources` 为 `null` | `sources := make([]map[string]any, 0)`；`TestAC_M_metaSourcesEmptyIsArray` |
| 已解决（移除并归档） | 扩展源缺失默认完全静默 | `loadExtendedSources` 现调用 `warnf`；`TestAC_M23_ExistingWritableOnlyAndExtWarning` |
| 已解决（移除并归档） | 默认 changelog 覆盖仓库根 `CHANGELOG.md` | 默认 `.tmp/merge_changelog.md`；`TestAC_M20_ChangelogDefaultAndWriteFailure` |
| 已解决（移除并归档） | 原子写与 SHA 错误被吞 | `.part` + `rename` 与错误上抛；`TestAC_M21_AtomicOutputsAndSHAErrors` |
| 已解决（移除并归档） | 过期 Go 注释：`internal/pipeline/merge.go:35` 引用旧版 specs 路径 | 已改为 `docs/content/docs/dev/b2-ranking.md`（commit `e2a1a23`） |
| 已解决（移除并归档） | 过期 Go 注释：`internal/pipeline/merge.go:1032` 称默认写 `CHANGELOG.md` | 已改为 `.tmp/merge_changelog.md`（AC-M20，commit `e2a1a23`） |
