# 词库构建五阶段流水线规格与手册

> 状态：已实现 — 对应包 `internal/pipeline`、`internal/profile`、`internal/mschxudp` 与 `cmd/msp-dict`

## 1. 定位与明确非目标（Scope & Non-Goals）

### 1.1 定位
本文档是 `msp-dict` 五阶段词库构建、校验、发版流水线的唯一权威规格与操作手册，完整覆盖从上游词源拉取到 GitHub Release 产出的全部契约：

```text
download → merge → build-releases / build → validate / check-canary → gen-release-notes / update-readme
```

其中 `download` 负责拉取 Rime 基础源与社区扩展源（33 个固定配置源），与按需补充热词的 `crawl` 爬虫子系统（`internal/crawler`）职责正交。

### 1.2 明确非目标（Non-Goals）
- **不涉及 Windows 图形界面导入步骤**：终端用户导入指引见 [README.md](../README.md)。
- **不定义 `.scel` 二进制细节**：搜狗细胞词库解析属于 `crawl` 子系统（`merge` 仅按可选扩展源读取 `.cache/scel/*.scel`）。
- **不涵盖两版对比与个人叠加**：见 [docs/DIFF.md](DIFF.md) 与 [docs/PATCH.md](PATCH.md)。

---

## 2. CLI 契约与退出码

全部命令通过 `cmd/msp-dict/main.go` 的 `parseMixedFlags` 解析（支持位置参数与 flag 混排）：

| 子命令 | 完整 Flag 与默认值 | 退出码约定 |
|---|---|---|
| `download` | `--cache .cache`、`--force=false`、`--retries 3`、`--strict-ext=false` | `0` 成功；`1` 基础源失败或开启 `--strict-ext` 时扩展源失败；`2` 参数错误 |
| `merge` | `--cache .cache`、`--output .tmp`、`--changelog CHANGELOG.md`、`--no-extended=false`、`--strict-ext=false` | `0` 成功；`1` 缺失必需基础源/读写失败；`2` 参数错误 |
| `build-releases` | `--input .tmp/msp_full.txt`、`--output-dir .tmp/dist`、`--profiles lite,standard,full`、`--summary ""`（默认 `<output-dir>/build_summary.json`）、`--timestamp 0`、`--with-canary=false`、`--canary-only=false`、`--no-validate=false` | `0` 成功；`1` 计数漂移/校验或 Canary 失败；`2` 参数错误 |
| `build` | `<input.txt>`、`[-o\|--output ""]`、`--profile ""`、`--limit -1`、`--min-freq -1`、`--max-word-chars -1`、`--exclude-single=false`、`--timestamp 0`、`--with-canary=false`、`--canary-pinyin`、`--canary-word`、`--manifest ""`、`--rank-mode frequency`（`frequency\|position`） | `0` 成功；`1` 读写/探针缺失；`2` 参数或选项错误 |
| `make-scale-samples` | `--input .tmp/msp_full.txt`、`--output-dir .tmp/scale_samples`（固定生成 `[10000, 50000, 200000, 500000, 1000000]` 五档） | `0` 成功；`1` 输入缺失或写入失败；`2` 参数错误 |
| `validate` | `<file.dat>`、`--json=false`、`--n 5`、`--strict=false` | `0` 通过；`2` 格式错误；`3` 文件损坏；`4` 内容违规（`--strict` 下含告警也返回 `4`） |
| `check-canary` | `<file.dat>`、`--manifest <file.json>`（必填）、`--json=false` | `0` 通过；`1` 任一维度失败（`STRUCT`/`CANARY`/`MANIFEST`）；`2` 参数错误 |
| `gen-release-notes` | `--tag ""`、`--dat-dir .`、`--previous-body ""`、`--changelog CHANGELOG.md`、`--template docs/release-notes-template.md`、`--output release_notes.md`、`--no-compare=false` | `0` 成功；`1` DAT 缺失/解析或模板校验失败；`2` 参数错误 |
| `update-readme` | `--root .`、`--readme ""`（默认 `<root>/README.md`） | `0` 成功；`1` 无可用 DAT/摘要或锚点缺失；`2` 参数错误 |

> **注意**：`validate --strict` 仅用于本地或按需严格卡口；`.github/workflows/biweekly-build.yml` 实际执行 `./msp-dict validate "$f"`（不带 `--strict`）。`download`/`merge` 的 `--strict-ext` 用于控制扩展源缺失时是否阻断流程。

---

## 3. 五阶段核心规则

### 3.1 词源清单与拉取策略（33 源 = 31 基础源 + 2 扩展源）

定义在 `internal/pipeline/download.go` 与 `internal/pipeline/merge.go`：

- **rime-ice 基础源（5 个）**：`rime-ice_base.txt`、`rime-ice_ext.txt`（**B1 常量源**）、`rime-ice_tencent.txt`（**B1 常量源，纯词频表**）、`rime-ice_8105.txt`、`rime-ice_others.txt`。
- **rime-frost 基础源（26 个）**：`rime-frost_base.txt`、`rime-frost_ext.txt`、`rime-frost_8105.txt`、`rime-frost_others.txt`、`rime-frost_food.txt`、`rime-frost_idiom.txt`、`rime-frost_history.txt`、`rime-frost_medication.txt`、`rime-frost_computer.txt`、`rime-frost_sport.txt`、`rime-frost_geography.txt`、`rime-frost_exthot.txt`、`rime-frost_game.txt`、`rime-frost_music.txt`、`rime-frost_media.txt`、`rime-frost_animal.txt`、`rime-frost_chess.txt`、`rime-frost_chess2.txt`、`rime-frost_composite.txt`（**可选基础源** `OptionalMergeFiles`，上游超 20MB 限制缺失时不报错）、`rime-frost_industry_product.txt`、`rime-frost_inputmethod.txt`、`rime-frost_literature.txt`、`rime-frost_name.txt`、`rime-frost_name2.txt`、`rime-frost_place.txt`、`rime-frost_shulihua.txt`、`rime-frost_luna_pinyin.txt`（**B1 常量源**）。*(注：共 5 ice + 26 frost + 1 luna_pinyin = 32 个基础文件条目，其中 `rime-frost_composite.txt` 为可选，连同 2 个扩展源合计 34 个配置条目；常规稳定拉取 31 必选基础 + 2 扩展 = 33 源。)*
- **扩展源（2 个，`ExtendedSources`）**：
  - `ext-moegirl.dict.yaml`：Repo `outloudvi/mw2fcitx`，匹配 `moegirl.dict.yaml`，回退 `https://github.com/outloudvi/mw2fcitx/releases/download/20261024/moegirl.dict.yaml`；
  - `ext-zhwiki.dict.yaml`：Repo `felixonmars/fcitx5-pinyin-zhwiki`，匹配 `zhwiki-*.dict.yaml`，回退 `https://github.com/felixonmars/fcitx5-pinyin-zhwiki/releases/download/0.3.1/zhwiki-20261018.dict.yaml`。
- **拉取与回退策略**：
  - 基础源三镜像回退顺序：`cdn.jsdelivr.net` → `fastly.jsdelivr.net` → `raw.githubusercontent.com`（若主 URL 为 `raw.githubusercontent.com`，则顺序为 `raw` → `cdn.jsdelivr` → `fastly.jsdelivr`），每文件默认重试 3 轮（指数退避 `attempt` 秒）；
  - 扩展源先请求 GitHub Release API `releases/latest` 动态匹配资产 URL，失败或下载失败则回退 `FallbackURL`；
  - 基础源缺失一律报错退出 `1`；扩展源缺失默认仅打印告警并降级跳过（`--strict-ext` 时报错）；
  - `.part` 原子写入后 `os.Rename`；标准库 `http.Client` 自动继承环境变量 `HTTPS_PROXY` / `HTTP_PROXY`。

### 3.2 清洗与合并（词级 max + B1 + A-safe）

1. **词级最大词频（`MergeBase`）**：同一词条的多个读音共享该词在各基础源中的最大词频，保留全部合法读音；仅含词频无拼音的行（如 `rime-ice_tencent.txt`）参与词频与 Bigram 统计后在写盘前剔除（门槛 `WritableMinFreq = 1`）。
2. **恒定词频源降级（B1）**：`ConstantFreqSources`（`rime-ice_tencent.txt`、`rime-ice_ext.txt`、`rime-frost_luna_pinyin.txt`）读入后全部降为 `ConstantFreqFallback = 1`，避免整表常量 `100` 在取最大值时压过真实语料词频；`BuildCharWeight` 同样按降级后 `1` 计入。
3. **基础源读音权威（A-safe）**：`BuildBaseReadings` 仅收集 `Freq >= WritableMinFreq`（`1`）且有合法拼音的基础词条作为权威读音集合；`MergeExtended` 按 Bigram + 字频打分（`BigramLambda = 0.7`、`PySaturationPenalty = 1.2`）后判定：

| 情形 | 处理方式 |
|---|---|
| 基础源有可落盘读音（`Freq >= 1`），扩展读音在集合内 | 去重丢弃 |
| 基础源有可落盘读音，扩展读音不在集合内 | **拦截丢弃**，计入 `merge_stats.dropped_ext_bad_reading` |
| 基础源仅含纯词频行（无拼音）或基础读音 `Freq == 0` | 保留扩展读音（A-safe 边界，保护 `tencent` 等纯词频词） |
| 词条在基础源完全不存在（OOV） | 保留扩展读音 |

4. **Canary 探针注入**：`build-releases --with-canary` 调用 `buildCanaryRelease` 时，会从 `prof.Limit` 中预留 `len(probes)` 个名额（默认 2 个探针，即 `limit - 2`）再以 `CanarySourceRank` 写入探针；配合 `--canary-only` 且 `--profiles lite` 时仅产出独立的 `msp_lite_canary.dat` 与 `.json`，零污染正式三档。

### 3.3 三档裁剪与 Rank 映射

`internal/profile/profile.go` 定义三档策略：

| 档位 | `Limit` | `ExcludeSingle` | `MaxWordUnits` | `ExtendedRatio` | `ExtendedMinWordUnits..MaxWordUnits` |
|---|---:|---|---:|---:|---|
| `lite` | `200,000` | `true` | `8` | `0.15` | `2..5` |
| `standard` | `800,000` | `false` | `16` | `0.35` | `2..5` |
| `full` | `0`（不限） | `false` | `64` | `0`（不限） | `2..6` |

`internal/mschxudp/builder.go` 的 Rank 分配：
- `RankModeFrequency`（默认）：基础源按 `freq` 降序、字长升序、词典序；扩展源按 Bigram 得分顺序在 `ExtendedRatio` 配额内交错入围；同一拼音下按顺位分配候选位 `1..9`（`MaxCandidatePosition = 9`），第 10 个及以后候选丢弃并计入 `BuildStats.Reasons["candidate_overflow"]`。
- `RankModePosition`：显式使用输入第 3 列 `1..9` 作为候选位，非法值计入 `invalid_position` / `candidate_overflow` / `duplicate_position`。

### 3.4 产物校验与 Canary 验活

- `msp-dict validate` 检查 64 字节头、偏移表、记录魔数、`+0x07=0x06`、保留字节全 0、UTF-16LE（含孤立代理项拦截）与拼音合法性，返回 `0/2/3/4`。
- `msp-dict check-canary` 核验 `STRUCT`/`CANARY`/`MANIFEST`/`WINDOWS` 四维（`[WINDOWS]` 恒为 `PENDING`，需实机导入确认），详见 [docs/CANARY_TESTING.md](CANARY_TESTING.md)。

### 3.5 发版与清理策略

- **`SHA256SUMS`**：CI 在 `biweekly-build.yml:134` 直接通过 shell `sha256sum msp_lite.dat msp_standard.dat msp_full.dat > SHA256SUMS` 生成（标准双空格格式，固定三行顺序；不含 `msp_win10.dat` 或 Canary）。
- **周期 Release 清理**：`biweekly-build.yml:149-150` 仅筛选匹配正则 `^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}$` 的 Release，按 `createdAt` 保留最近 3 个并删除更早版本，彻底豁免 `v2.0.0` 等 SemVer 标签。

---

## 4. 产物、元数据 Schema 与锚点契约

### 4.1 四个构建期 JSON Schema

1. **`.cache/manifest.json`**（`internal/pipeline/download.go:190-195`）：
   - 顶层：`updated_at`（RFC3339 UTC）、`files`（`map[filename]{url, sha256, size[, kind:"extended"]}`）。
   - **增量跳过行为**：当 `--force=false` 且目标文件已存在且 `Size() > 0` 时直接跳过下载，**且不会写入本次 `manifest`**（若全部跳过则不覆写 `manifest.json`）。
2. **`msp_full.meta.json`**（`internal/pipeline/merge.go:671-697`）：
   - 字段：`format`（`"msp-dict-merge-metadata/1"`）、`generated_at`、`cache_dir`、`merged_entries`、`writable_entries`、`sources[]`（`file`、`size_bytes`、`sha256`、`modified_at`、`kind`）、`output`（`file`、`size_bytes`、`sha256`）、`merge_stats`（非零时输出，含 `dropped_ext_bad_reading`）。
3. **`build_summary*.json`**（`internal/pipeline/releases.go:94-105`）：
   - 字段：`generated_at`、`timestamp`、`source`、`profiles[]`（`profile`、`label`、`source`、`file`、`selected`、`entries`、`entries_parsed`、`size_bytes`、`size_mb`、`build`、`validation`）。
4. **`*_canary.json`**（`internal/mschxudp/canary.go:217-229`）：
   - 字段：`format`、`profile`、`generated_at`、`dat_file`、`sha256`、`file_size`、`selected_entry_count`、`normal_entry_count`、`canary_entry_count`、`total_entry_count`、`probes[]`（`pinyin`、`word`、`found`、`physical_index`、`byte_offset`、`rank`）。

### 4.2 `README.md` 锚点与 Release Notes 模板契约

- **`README.md` 三组锚点**（`internal/pipeline/readme.go:17-26`，严禁手动删除）：
  1. `<!-- STATS:START -->` … `<!-- STATS:END -->`：三档统计表；
  2. `<!-- TAGLINE:START -->` … `<!-- TAGLINE:END -->`（及 `词条-\d+万\+-blue` 徽章）：全量词条万级摘要；
  3. `<!-- BUILD_DATE: YYYY-MM-DD -->`：构建日期。
  *(回读优先级：先解析 DAT，无 DAT 时才回退 `build_summary.json`。)*
- **`docs/release-notes-template.md`**：必须恰好包含 1 次 `{{TAG}}`、`{{CHANGES}}`、`{{TABLE_HEADER}}`、`{{TABLE}}`，并保留 `<!-- entries: dat-parse -->` 溯源标记供下一版 `--previous-body` 识别。

---

## 5. 本地 `1→5` 全链路 Runbook 与 CI 映射

### 5.1 本地隔离 Runbook（全部产物落 `.tmp/`）

```bash
go build -o .tmp/msp-dict ./cmd/msp-dict

# 1) 拉取或复用 .cache/ 词源
.tmp/msp-dict download --retries 5

# 2) 合并（隔离根 CHANGELOG.md）
.tmp/msp-dict merge --cache .cache --output .tmp --changelog .tmp/merge_changelog.md

# 3) 构建三档正式产物与独立 Canary
.tmp/msp-dict build-releases --input .tmp/msp_full.txt --output-dir .tmp/dist --summary .tmp/dist/build_summary.json
.tmp/msp-dict build-releases --input .tmp/msp_full.txt --output-dir .tmp/dist --profiles lite --with-canary --canary-only --summary .tmp/dist/build_summary_canary.json

# 4) 校验与 Canary 四维核对
for f in .tmp/dist/msp_lite.dat .tmp/dist/msp_standard.dat .tmp/dist/msp_full.dat; do
  .tmp/msp-dict validate "$f"
done
.tmp/msp-dict check-canary .tmp/dist/msp_lite_canary.dat --manifest .tmp/dist/msp_lite_canary.json

# 5) 哈希校验与 Release Notes 试生成（README 刷新建议先复制副本验证）
(cd .tmp/dist && sha256sum msp_lite.dat msp_standard.dat msp_full.dat > SHA256SUMS && sha256sum -c SHA256SUMS)
.tmp/msp-dict gen-release-notes --tag v2026.12.01 --dat-dir .tmp/dist --changelog .tmp/merge_changelog.md --no-compare --output .tmp/dist/release_notes.md
```

### 5.2 本地与 `.github/workflows/biweekly-build.yml` 对照表

> **路径差异**：CI 将中间文件与 `.dat` 直接输出到仓库根目录（`.`），本地开发统一输出到 `.tmp/` 与 `.tmp/dist/`。

| 阶段 | 本地命令 | CI 工作流位置（`biweekly-build.yml`） |
|---|---|---|
| 下载 | `download --retries 5` | `:40`（`./msp-dict download --retries 5`） |
| 合并 | `merge --output .tmp --changelog .tmp/merge_changelog.md` | `:46`（`--output . --changelog .tmp/merge_changelog.md`） |
| 构建 + Canary | `build-releases --output-dir .tmp/dist`（两次） | `:51-53`（`--output-dir .`） |
| 校验 + 探针 | `validate` + `check-canary` | `:60`、`66`（无 `--strict`） |
| 产物归档 | `.tmp/dist/` 人工核验 | `:70-83`（上传三档 DAT + Canary + `build_summary*.json` + `msp_full.meta.json`） |
| 写副作用守卫 | 手动决定是否运行 `update-readme` | `:86,93,109,145`（`workflow_dispatch` 默认 `dry_run: true` 跳过提交与发版） |
| Release 与清理 | `gen-release-notes` + `sha256sum` | `:131-158`（生成 `SHA256SUMS`、更新 Release、仅淘汰周期 Tag） |

---

## 6. 验收矩阵与回归清单

### 6.1 五阶段验收矩阵（Acceptance Criteria）

下表将五阶段核心契约映射到现有 Go 单元测试，并如实标注当前测试缺口（不虚标未验证边界）：

| 编号 | 阶段 | 验收场景与核心断言 | 当前测试覆盖状态 |
|---|---|---|---|
| `AC-B01` | 阶段 1 | 三镜像 URL 扩展顺序（`cdn.jsdelivr` → `fastly.jsdelivr` → `raw`）与反向回退 | 已覆盖：`TestMirrorURLsTable` (`download_test.go:29`) |
| `AC-B02` | 阶段 1 | 主源失败回退备源、`.part` 原子写入/清理、全镜像失败报错及热缓存 0 HTTP 命中 | 已覆盖：`TestDownloadSourcesOffline` (`download_test.go:75-185`) |
| `AC-B03` | 阶段 1 | 扩展源失败默认降级告警 vs `--strict-ext` 硬失败 | 已覆盖：`strict_ext_vs_non_strict_ext` (`download_test.go:150`) |
| `AC-B04` | 阶段 1 | `.cache/manifest.json` 字段完整（`updated_at`/`files`）、热跳过不写入及 `--force` 重下、GitHub Release API 失败回退 `FallbackURL` | **缺口（待补单测）**（`download_test.go:104` 仅判文件存在，API 仅测 200） |
| `AC-B05` | 阶段 2 | Rime/扩展词典解析、`CleanExtended` 合法性与词级最大词频保留多音字 | 已覆盖：`TestParseRimeAndExtendedClean`、`TestFlattenConstantFreqB1AndMergeBase` (`merge_test.go:11,43`) |
| `AC-B06` | 阶段 2 | B1 常量频次降级至 `1`（`rime-ice_tencent` / `rime-ice_ext` / `rime-frost_luna_pinyin`）与 `BuildCharWeight` 口径 | **部分覆盖 / 缺口（待补单测）**（`merge_test.go:44` 仅测 `rime-ice_tencent`，未测另两源与字频权重口径） |
| `AC-B07` | 阶段 2 | A-safe 四情形与 `WritableMinFreq=1` 门槛（拦截冲突读音、保护纯词频词与 OOV） | 已覆盖：`TestMergeBasePolyphonicAndASafeAuthority` (`merge_test.go:71`) |
| `AC-B08` | 阶段 2 | `RunMerge` 产出 `msp_full.txt`/`msp_full.meta.json`（含 `merge_stats.dropped_ext_bad_reading`）、剔除无拼音项、缺失基础源报错 | 已覆盖：`TestRunMergeEndToEndAndMetadata` (`merge_test.go:129`) |
| `AC-B09` | 阶段 2 | `RunMerge` 的 `--no-extended` 跳过扩展源与 `--strict-ext` 扩展源/SCEL 缺失报错 | **缺口（待补单测）**（`merge.go:559-608` 分支未覆盖） |
| `AC-B10` | 阶段 3 | `lite`/`standard`/`full` 三档配置参数与非法档位报错（`Limit`/`ExcludeSingle`/`MaxWordUnits`/`ExtendedRatio`/`ExtendedMaxWordUnits`） | **部分覆盖 / 缺口（待补单测）**（`profile_test.go:8` 覆盖主体字段，漏检 `ExtendedMinWordUnits`） |
| `AC-B11` | 阶段 3 | `frequency` vs `position` 模式、`MaxCandidatePosition=9` 截断与 `candidate_overflow`/`invalid_position` 统计 | 已覆盖：`TestBuilderFrequencyAndPositionModes`、`TestBuilderCleaningTable` (`builder_parser_test.go:24,96`) |
| `AC-B12` | 阶段 3 | `BuildReleases` 产出三档 `.dat`、`build_summary.json`、`MakeScaleSamples` 与无 `msp_win10.dat` | 已覆盖：`TestBuildReleasesUpdateReadmeReleaseNotesAndSamples` (`release_test.go:11`) |
| `AC-B13` | 阶段 3 | `BuildReleases --canary-only` 不出正式三档、`build_summary_canary.json` 及 `limit - len(probes)` 配额预留 | **缺口（待补单测）**（`release_test.go:28` 仅测 4 条词 `WithCanary: true`） |
| `AC-B14` | 阶段 4 | `validate` `0/2/3/4` 退出码与 `check-canary` 四维核验（`STRUCT`/`CANARY`/`MANIFEST`/`WINDOWS=PENDING`） | 已覆盖：`TestValidatorExitCodesAndContainers`、`TestCanaryResolveManifestAndDimensions` (`validator_canary_test.go:13,178`) |
| `AC-B15` | 阶段 4 | `validate --strict` 将纯 `warning`（如 `position_sequence`）升级为退出码 `4` | **缺口（待补单测）**（`commands_io_test.go:194` 仅对全绿文件测了返回 `0`） |
| `AC-B16` | 阶段 5 | `UpdateReadme` 回读 DAT 刷新 `STATS`/`TAGLINE`/`BUILD_DATE`/徽章与无文件报错 | 已覆盖：`TestBuildReleasesUpdateReadmeReleaseNotesAndSamples`、`TestUpdateReadmeAndReleaseNotesErrors` (`release_test.go:49,96`) |
| `AC-B17` | 阶段 5 | `UpdateReadme` 无 DAT 时回退 `build_summary.json` 及缺失锚点报错 | **缺口（待补单测）**（`readme.go:48-66` 分支未覆盖） |
| `AC-B18` | 阶段 5 | `GenReleaseNotes` 含 `--previous-body` 对比、`--no-compare`、缺失 `entries: dat-parse` 降级与模板占位符校验 | **部分覆盖 / 缺口（待补单测）**（`release_test.go:73` 仅测对比成功路径，缺 `--no-compare`、无 `dat-parse` 降级与占位符错误） |

### 6.2 回归门禁与联动清单

- **本地门禁（`scripts/verify.sh`）**：实际执行 `go test -buildvcs=false -v ./...` 与 `go build -buildvcs=false -o .tmp/msp-dict ./cmd/msp-dict`；若需竞态检测与静态检查，手动补充 `go test -buildvcs=false -race -count=1 ./...` 与 `go vet -buildvcs=false ./...`。
- **CI 双平台矩阵（`.github/workflows/test.yml`）**：在 `ubuntu-latest` 与 `windows-latest` 上运行 `go test ./...` 与二进制编译冒烟。
- **Canary 实机口径**：CI 与本地 Go 侧通过仅代表 `STRUCT` / `CANARY` / `MANIFEST` 三维 PASS，`[WINDOWS]` 维度始终为 `PENDING`，发布前须在 Windows 10/11 实机验证导入。
- **变更联动测试清单**：修改词源清单、B1 常量源、A-safe 规则、`profile.go` 裁剪或 `build-releases` / `readme` / `releasenotes` 逻辑时，必须同步更新并跑通：
  - `internal/pipeline/download_test.go`
  - `internal/pipeline/merge_test.go`
  - `internal/pipeline/release_test.go`
  - `internal/profile/profile_test.go`
