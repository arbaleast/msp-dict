---
title: "词库构建五阶段规格"
linkTitle: "构建五阶段"
weight: 40
description: "词源拉取、合并、三档构建、校验与发版的五阶段总纲"
---

> 状态：已实现 — 对应包 `internal/pipeline`、`internal/profile`、`internal/mschxudp` 与 `cmd/msp-dict`

本文是 `msp-dict` 五阶段词库构建、校验、发版流水线的唯一权威规格与操作手册。下图先给出全链路骨架，后续章节逐段展开契约。

```mermaid
flowchart LR
  A[1 download<br/>拉取 33 源] --> B[2 merge<br/>清洗与合并]
  B --> C[3 build-releases / build<br/>三档与 Canary]
  C --> D[4 validate / check-canary<br/>结构与验活]
  D --> E[5 gen-release-notes / update-readme<br/>发版与回写]
```

> [!IMPORTANT]
> `download` 负责拉取 Rime 基础源与社区扩展源（31 个基础源 + 2 个扩展源 = 33 个配置源），与按需补充热词的 `crawl` 爬虫子系统（`internal/crawler`）职责正交。源清单、重试分类与缓存校验的字段级契约以 [阶段 1 下载规格](download.md) 为准，本节只保留摘要。

## 1. 定位与明确非目标（Scope & Non-Goals）

本节说明本文档的权威范围与明确不覆盖的边界。

### 1.1 定位

本文档完整覆盖从上游词源拉取到 GitHub Release 产出的全部契约：

```text
download → merge → build-releases / build → validate / check-canary → gen-release-notes / update-readme
```

### 1.2 明确非目标（Non-Goals）
- **不涉及 Windows 图形界面导入步骤**：终端用户导入指引见 [README.md](https://github.com/arbaleast/msp-dict/blob/main/README.md)。
- **不定义 `.scel` 二进制细节**：搜狗细胞词库解析属于 `crawl` 子系统（`merge` 仅按可选扩展源读取 `.cache/scel/*.scel`）。
- **不涵盖两版对比与个人叠加**：见 [diff 语义对比](diff.md) 与 [patch 词库叠加](patch.md)。

---

## 2. CLI 契约与退出码

全部命令通过 `cmd/msp-dict/main.go` 的 `parseMixedFlags` 解析（支持位置参数与 flag 混排）：

| 子命令 | 完整 Flag 与默认值 | 退出码约定 |
|---|---|---|
| `download` | `--cache .cache`、`--force=false`、`--retries 3`、`--strict-ext=false`、`--timeout 5m`、`--idle-timeout 30s`、`--concurrency 4` | `0` 成功；`1` 基础源失败或开启 `--strict-ext` 时扩展源失败；`2` 参数错误（含 `--concurrency <= 0`、`--idle-timeout <= 0`） |
| `merge` | `--cache .cache`、`--output .tmp`、`--changelog .tmp/merge_changelog.md`、`--no-extended=false`、`--strict-ext=false`、`--freq-mode b1`（`b1\|b2`，`b2` 为实验通道，见 [B2 频次对齐实验](b2-ranking.md)） | `0` 成功；`1` 缺失必需基础源/读写失败/B2 缺参考源；`2` 参数错误（含非法 `--freq-mode`） |
| `build-releases` | `--input .tmp/msp_full.txt`、`--output-dir .tmp/dist`、`--profiles lite,standard,full`、`--summary ""`（默认 `<output-dir>/build_summary.json`）、`--timestamp 0`、`--with-canary=false`、`--canary-only=false`、`--no-validate=false`、`--v-alias=false`、`--file-suffix ""` | `0` 成功；`1` 计数漂移/校验或 Canary 失败；`2` 参数错误；`--file-suffix` 用于变体产物命名（如 `-valias`） |
| `build` | `<input.txt>`、`[-o\|--output ""]`、`--profile ""`、`--limit -1`、`--min-freq -1`、`--max-word-chars -1`、`--exclude-single=false`、`--timestamp 0`、`--with-canary=false`、`--canary-pinyin`、`--canary-word`、`--manifest ""`、`--rank-mode frequency`（`frequency\|position`）、`--v-alias=false`、`--max-total-entries -1` | `0` 成功；`1` 读写/探针缺失；`2` 参数或选项错误 |
| `make-scale-samples` | `--input .tmp/msp_full.txt`、`--output-dir .tmp/scale_samples`（固定生成 `[10000, 50000, 200000, 500000, 1000000]` 五档） | `0` 成功；`1` 输入缺失或写入失败；`2` 参数错误 |
| `validate` | `<file.dat>`、`--json=false`、`--n 5`、`--strict=false` | `0` 通过；`2` 格式错误；`3` 文件损坏；`4` 内容违规（`--strict` 下含告警也返回 `4`） |
| `check-canary` | `<file.dat>`、`--manifest <file.json>`（必填）、`--json=false` | `0` 通过；`1` 任一维度失败（`STRUCT`/`CANARY`/`MANIFEST`）；`2` 参数错误 |
| `gen-release-notes` | `--tag ""`、`--dat-dir .`、`--previous-body ""`、`--changelog CHANGELOG.md`、`--template docs/templates/release-notes-template.md`、`--output release_notes.md`、`--no-compare=false`、`--valias-summary ""` | `0` 成功；`1` DAT 缺失/解析或模板校验失败；`2` 参数错误；`--valias-summary` 可选，传入且文件存在时追加 `*-valias.dat` 变体小节，不传时正文逐字不变 |
| `update-readme` | `--root .`、`--readme ""`（默认 `<root>/README.md`） | `0` 成功；`1` 无可用 DAT/摘要或锚点缺失；`2` 参数错误 |

> **注意**：`validate --strict` 仅用于本地或按需严格卡口；`.github/workflows/monthly-build.yml` 实际执行 `./msp-dict validate "$f"`（不带 `--strict`）。`download`/`merge` 的 `--strict-ext` 用于控制扩展源缺失时是否阻断流程。

---

## 3. 五阶段核心规则

以下按阶段顺序给出各环节的核心规则与判定口径。

### 3.1 词源清单与拉取策略（33 源 = 31 基础源 + 2 扩展源）

清单定义在 `internal/pipeline/download.go`（下载）与 `internal/pipeline/merge.go`（消费），完整字段级契约见 [阶段 1 下载规格](download.md)。

- **rime-ice 基础源（5 个）**：`rime-ice_base.txt`、`rime-ice_ext.txt`（**B1 常量源**）、`rime-ice_tencent.txt`（**B1 常量源，纯词频表**）、`rime-ice_8105.txt`、`rime-ice_others.txt`。
- **rime-frost 基础源（26 个，含 `rime-frost_luna_pinyin.txt`）**：`rime-frost_base.txt`、`rime-frost_ext.txt`、`rime-frost_8105.txt`、`rime-frost_others.txt`、`rime-frost_food.txt`、`rime-frost_idiom.txt`、`rime-frost_history.txt`、`rime-frost_medication.txt`、`rime-frost_computer.txt`、`rime-frost_sport.txt`、`rime-frost_geography.txt`、`rime-frost_exthot.txt`、`rime-frost_game.txt`、`rime-frost_music.txt`、`rime-frost_media.txt`、`rime-frost_animal.txt`、`rime-frost_chess.txt`、`rime-frost_chess2.txt`、`rime-frost_industry_product.txt`、`rime-frost_inputmethod.txt`、`rime-frost_literature.txt`、`rime-frost_name.txt`、`rime-frost_name2.txt`、`rime-frost_place.txt`、`rime-frost_shulihua.txt`、`rime-frost_luna_pinyin.txt`（**B1 常量源**）。
- **`rime-frost_composite.txt` 不属于 download 阶段**：它只作为阶段 2 的可选输入（`IsOptionalMergeFile("rime-frost_composite.txt")`）存在，缺失即静默跳过，不计入 33 个配置源。
- **扩展源（2 个，`ExtendedSources()`）**：
  - `ext-moegirl.dict.yaml`：Repo `outloudvi/mw2fcitx`，匹配 `moegirl.dict.yaml`，回退固定 tag `20261024`；
  - `ext-zhwiki.dict.yaml`：Repo `felixonmars/fcitx5-pinyin-zhwiki`，匹配 `zhwiki-*.dict.yaml`，回退固定 tag `0.3.1`。

阶段 1 的摘要如下，细则与验收矩阵见 [阶段 1 下载规格](download.md)。

| 项 | 规则 |
|---|---|
| 版本跟踪 | 基础源采用 `floating` 策略，跟踪上游 `main`/`master`，不硬锁 commit；完整性由 `manifest.json` 的 `sha256` 闭环 |
| 镜像顺序 | jsdelivr 主链 `cdn → fastly → raw`，raw 主链 `raw → cdn → fastly` |
| 原子写入 | `.part` 临时文件 + `os.Rename`，失败与空响应清理临时文件 |
| 扩展源 | 先请求 `releases/latest` 匹配资产，失败回退固定 tag 并告警 |
| 缺失处理 | 基础源缺失一律退出 `1`；扩展源默认告警降级，`--strict-ext` 时退出 `1` |

### 3.2 清洗与合并（词级 max + B1 + A-safe）

> 完整契约（输入容错、词级 max、B1 三源、A-safe 真值表、扩展打分、meta Schema）见 **[合并与排序规格](merge.md)**；本节只保留流水线摘要。

- **词级 max**：同一词条的多个读音全部保留，频次统一取该词在全部基础源中的最大值。
- **B1**：`rime-ice_tencent.txt` / `rime-ice_ext.txt` / `rime-frost_luna_pinyin.txt` 读入后整表降为 `Freq=1`，`BuildCharWeight` 与 Bigram 同口径。
- **A-safe**：基础源可落盘读音（`Freq>=1`）是权威。扩展源带来的不同读音直接丢弃并计入 `merge_stats.dropped_ext_bad_reading`。纯词频词与 OOV 保留。
- **输出**：`msp_full.txt`（`词\t拼音\t频次\t来源`，4 列，仅写 `Pinyin!="" && Freq>=1`）+ `msp_full.meta.json`。
- **Canary**：合并阶段不注入探针，探针在阶段 3 的 `buildCanaryRelease` 生成独立 `*_canary.dat`。

### 3.3 三档裁剪与 Rank 映射

> 字节级布局（Header / 偏移表 / Entry 记录）、字段上限、清洗顺序与 Profile 字段语义以 **[二进制格式规格](format.md)** 为准；本节只保留流水线视角的摘要，不重复维护字节表。

`internal/profile/profile.go` 定义三档策略：

| 档位 | `Limit` | `ExcludeSingle` | `MaxWordUnits` | `ExtendedRatio` | `ExtendedMinWordUnits..MaxWordUnits` |
|---|---:|---|---:|---:|---|
| `lite` | `200,000` | `true` | `8` | `0.15` | `2..5` |
| `standard` | `800,000` | `false` | `16` | `0.35` | `2..5` |
| `full` | `0`（不限） | `false` | `64` | `0`（不限） | `2..6` |

`internal/mschxudp/builder.go` 提供两种 Rank 模式，按输入口径选择：

{{< tabs >}}
{{< tab label="frequency（默认）" >}}

基础源按 `freq` 降序、字长升序、词典序排序。扩展源按 Bigram 得分顺序在 `ExtendedRatio` 配额内交错入围。

同一拼音下按顺位分配候选位 `1..9`（`MaxCandidatePosition = 9`）。第 10 个及以后候选丢弃并计入 `BuildStats.Reasons["candidate_overflow"]`。

{{< /tab >}}
{{< tab label="position" >}}

显式使用输入第 3 列 `1..9` 作为候选位。非法值计入 `invalid_position` / `candidate_overflow` / `duplicate_position`。

{{< /tab >}}
{{< /tabs >}}

`--v-alias`（默认 `false`）在候选位分配**之后**为含 `ju/qu/xu/yu` 子串的词条派生 `jv/qv/xv/yv` 别名，`jue→jve`、`juan→jvan` 一并派生；规则与位次守卫见 [二进制格式规格](format.md) §3.5。其语义按四条红线掌握：

> [!IMPORTANT]
> **默认零回归**：三档内置 profile 的 `AliasV` 全为 `false`。未显式传 `--v-alias` 时 `.dat` 产物逐字节不变；`build_summary.json` 的 `build` 对象会多一个 `"aliases": 0` 键（JSON 侧非逐字节一致）。

> [!NOTE]- 配额、预算与 Canary 组合的细节
> 1. **配额顺序**：`Limit` 只在 `AddFromTextFile` 选词阶段生效，别名在选词之后展开，因此不挤占原始配额。`BuildStats.Accepted` 含别名，`BuildStats.Aliases` 单独计数（最终写入的别名条数，被截断的不计），二者差值为原始写入数。
> 2. **lite 20 万预算**：`lite` profile 配置 `MaxTotalEntries=200000`。开启 `--v-alias` 时选词阶段按成本预算约束（普通词条成本 1、可派生别名词条成本 2，按预算拆分 `ExtendedRatio`，余量不足立即停止），确保最终写入严格 ≤ 20 万条，详见 [二进制格式规格](format.md) §3.6。未配置预算或 `AliasV=false` 时走原配额路径、零行为变化。旧口径“实测约 229k 会破线”仅针对不启用预算的裸 `--v-alias`。
> 3. **Canary 组合提醒**：`--with-canary --v-alias` 同时开启时，探针预留仍是 `limit - len(probes)`，而别名在选词后追加。`msp_lite_canary.dat` 的 `total_entry_count` 会超过档位上限，`selected_entry_count` 不再等于 `normal_entry_count`（AC-B13 的不变式只在未开 `--v-alias` 时成立）。

### 3.4 产物校验与 Canary 验活

- `msp-dict validate` 检查 64 字节头、偏移表、记录魔数、`+0x07=0x06`、保留字节全 0、UTF-16LE（含孤立代理项拦截）与拼音合法性，返回 `0/2/3/4`。
- `msp-dict check-canary` 核验 `STRUCT`/`CANARY`/`MANIFEST`/`WINDOWS` 四维（`[WINDOWS]` 恒为 `PENDING`，需实机导入确认）。字段级契约见 [阶段 4 校验规格](validate.md)，实机操作与排障见 [validate.md 第 7 节](validate.md#7-操作手册与排障)。

### 3.5 发版与清理策略

发版与清理按下表分工，资产与回写契约见 [阶段 5 发布规格](release.md)，`monthly-build.yml` 的完整编排见 [CI 与自动化发布流水线](release.md#7-操作手册与排障)：

| 项 | 规则 |
|---|---|
| `SHA256SUMS` | CI 在 `monthly-build.yml` 的 `Update release` 步骤通过 shell 生成，标准双空格格式、固定三行顺序，不含 `msp_win10.dat` 或 Canary |
| 变体双轨产物 | `build_valias=true` 时主线三 DAT + `build_summary.json` + `SHA256SUMS` 固定不变；变体在 `.tmp/valias/` 隔离构建，产物为 `msp_{lite,standard,full}-valias.dat` + `build_summary_valias.json`，校验和单独生成 `SHA256SUMS-valias` 并加入上传资产 |
| 变体命名 | 由 `--file-suffix -valias` 决定，未传时主线文件名零变化 |
| 周期 Release 清理 | `monthly-build.yml` 的 `Prune old releases (keep 3)` 步骤仅筛选匹配正则 `^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}$` 的 Release，按 `createdAt` 保留最近 3 个并删除更早版本，彻底豁免 `v2.0.0` 等 SemVer 标签 |

```bash
sha256sum msp_lite.dat msp_standard.dat msp_full.dat > SHA256SUMS
```

---

## 4. 产物、元数据 Schema 与锚点契约

本节给出构建期 JSON 产物、README 锚点与 Release Notes 的精确契约。

### 4.1 构建期 JSON 契约（精确字段 / 类型 / 省略规则）

构建期 JSON 统一遵守三条序列化约定：

- 缩进 2 空格。
- 时间一律 `time.RFC3339`（UTC，形如 `2026-12-10T16:56:01Z`）。
- Go 侧 `nil` 切片序列化为 `null`，空 map 序列化为 `{}`。

#### A. cache manifest.json（DownloadSources 与 downloadAtomic）

`manifest.json` 是 `.cache/` 的唯一权威清单，完整 Schema 与缓存命中红线见 [阶段 1 下载规格](download.md) §6。现行落盘字段如下。

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `format` | string | 恒为 `"msp-dict-cache-manifest/1"` |
| `updated_at` | string(RFC3339) | 恒有，仅在**本次确实下载了文件**时写盘 |
| `partial` | boolean | 恒有；本次存在基础源或扩展源失败时为 `true` |
| `files` | object，键=文件名 | 恒有；含本次下载与热跳过的已知文件 |

`files.<name>` 子字段如下：

| 子字段 | 类型 | 说明 |
|---|---|---|
| `url` | string | 下载地址 |
| `sha256` | string | 小写 hex |
| `size` | number | 文件字节数 |
| `kind` | string | 仅扩展源为 `"extended"`，基础源无此键 |

- **热跳过**：目标已存在且 SHA256 与清单记录一致且未加 `--force` 时直接 `continue`，不重算摘要也**不写入 `files`**；全部跳过时 `manifest.json` 保持原样（可能为旧值或根本不存在）。
- **无尾换行**：该文件由 `json.MarshalIndent` 直接落盘，末尾无 `\n`（与下面三份不同）。

#### B. msp_full.meta.json（writeMergeMetadata，merge.go）

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `format` | string | 恒为 `"msp-dict-merge-metadata/1"` |
| `generated_at` | string(RFC3339) | 恒有 |
| `cache_dir` | string | 恒有（原样回显 `--cache`） |
| `freq_mode` | string | 恒有，`"b1"` 或 `"b2"` |
| `merged_entries` | number | 恒有，合并后总条数（含无拼音行） |
| `writable_entries` | number | 恒有，`freq >= 1` 且有拼音、可落盘的条数 |
| `sources` | array | 逐个 `os.Stat` 成功且非空的源；**无源时恒为 `[]`，不会为 `null`** |
| `output` | object | 恒有：`file`(`"msp_full.txt"`)、`size_bytes`、`sha256` |
| `merge_stats` | object | **仅在存在非零计数时出现**（全 0 时整键省略） |

`sources[i]`：`file`、`size_bytes`、`sha256`、`modified_at`(RFC3339)，`kind` 仅扩展源为 `"extended"`（基础源省略该键）。文件无尾换行。

#### C. build_summary.json 与 build_summary_canary.json（releases.go 的 BuildReleases）

顶层（键按字母序输出）：`generated_at`(string RFC3339)、`profiles`(array \| **null**)、`source`(string)、`timestamp`(number, Unix 秒)。

| `profiles[]` 字段 | 类型 | 说明 |
|---|---|---|
| `profile` / `label` / `source` / `file` | string | 档位名、中文标签、输入文本、产物文件名 |
| `selected` | number | `AddFromTextFile` 选中的行数 |
| `entries` | number | `BuildStats.Accepted` |
| `entries_parsed` | number | 回读产物得到的条数；与 `entries` 不等即整体失败 |
| `size_bytes` | number | 产物字节数 |
| `size_mb` | number | 两位小数（四舍五入） |
| `build` | object | `accepted`/`skipped`/`truncated`/`aliases`(number) + `reasons`(object，空为 `{}`)；`aliases` 默认 0，仅 `--v-alias` 时非 0；`skipped` 含被截断的别名（与原词条拦截同口径） |
| `validation` | object | **`--no-validate` 时整键省略**；否则 `exit_code`(number)、`verdict`(string)、`issues`(array \| null) |

`issues[]` 元素：`category`、`severity`、`code`、`message`(string)、`count`(number)、`samples`(array)。

- **`--canary-only` 的确定性差异**：该模式不构建正式档，`records` 保持 `nil`，因此 `build_summary_canary.json` 的 `profiles` 为 **`null`** 而非 `[]`；`timestamp` 为该次构建时间戳，`source` 为输入文本。
- **`--summary` 是原样路径**（相对当前工作目录），不与 `--output-dir` 拼接；仅当未传时默认 `<output-dir>/build_summary.json`。CI 因 `--output-dir .` 与 CWD 相同而无差异，本地用 `.tmp/dist` 时必须显式写全路径。

### 4.2 README 锚点与 Release Notes 契约（含失败边界）

两组锚点 / 占位符契约分别约束 README 刷新与发版正文生成。

#### A. README 三组锚点（readme.go 的锚点常量）

| # | 标记 / 正则 | 失败行为 |
|---|---|---|
| 1 | 字面量 `<!-- STATS:START -->` … `<!-- STATS:END -->` | **硬错误**：`README 缺少 <!-- STATS:START --> / <!-- STATS:END --> 标记`（进程退出 1，不写文件） |
| 2 | 字面量 `<!-- TAGLINE:START -->` … `<!-- TAGLINE:END -->` + 徽章正则 `词条-\d+万\+-blue` | **静默跳过**：仅当 `msp_full.dat` 存在且条数 > 0 时才替换；标记缺失不报错 |
| 3 | 正则 `<!--\s*BUILD_DATE:\s*[^>]*-->`，替换为 `<!-- BUILD_DATE: YYYY-MM-DD -->` | **静默无操作**：无匹配也不报错 |

README 回写的填充规则按下表执行：

| 项 | 规则 |
|---|---|
| DAT 优先 | 按 `msp_lite.dat`、`msp_standard.dat`、`msp_full.dat` 逐个在 `rootDir` 与 `rootDir/.tmp/dist` 查找，取 **mtime 最新**者。解析用非 strict，但出现 `InvalidEntries > 0` 或任一 `Warnings` 即硬错误（不降级、不换文件） |
| 回退条件 | 仅当三个 DAT 一个都没找到（`len(datStats)==0`）时才读 `build_summary.json`，先 root、再 `.tmp/dist`，取第一个 `profiles` 非空的。两者皆空才报 `未找到任何 msp_*.dat 或 build_summary.json` |
| 表格渲染 | 只渲染 stats 中实际存在的档位，缺档即少一行。`msp_lite.dat` 加粗；`< 1 KB` 用 `B`、`< 1 MB` 用 `KB`、其余 `~N MB` |

> [!WARNING]
> 最新 DAT 解析不可信时直接硬错误，不写 README，也不退回旧副本。宁可不更新，也不把 0 条或摘要自述的数字发布出去。

#### B. Release Notes 占位符与降级（releasenotes.go）

| 规则 | 精确条件 | 结果 |
|---|---|---|
| 占位符唯一性 | `{{TAG}}`/`{{CHANGES}}`/`{{TABLE_HEADER}}`/`{{TABLE}}` 每个 `strings.Count(tmpl, ph) != 1` | 报错 `模板占位符 X 必须恰好出现 1 次（当前 N 次）`，退出 1 |
| 溯源标记 | 常量 `releaseProvenance = "<!-- entries: dat-parse -->"` | 渲染时**无条件**追加在表格末行之后 |
| 上一版对比 | `compare = !NoCompare`；且 `PreviousBody` 文件**内容包含** `<!-- entries: dat-parse -->`；且能解析出至少一行旧数据 | 三者任一不满足 → **静默降级**为无对比表头（不报错、不告警） |
| 旧版表格行解析 | 正则 `^\|\s*\*{0,2}(msp_\w+\.dat)\*{0,2}\s*\|\s*([\d,]+)\s*\|` | 只认带 `.dat` 的表格行；逗号千分位会被去掉后转 int |
| CHANGELOG 行解析 | 正则 `^\|\s*([^|]+?)\s*\|\s*([\d,]+)\s*\|`，键名等于 `去重后总词条` 或以 `可写入 DAT` 开头 | 转为 `- 键：N 条` 列表项 |
| 产物缺失 | 三档任一 `os.Stat` 失败 | 报错 `发布产物缺失: <file>（目录: <dir>）`，退出 1 |
| 未替换占位符 | **只靠渲染前的 Count 校验**；渲染后不再扫描输出 | 若替换文本自身含 `{{...}}` 不会被发现（已知边界） |

---

## 5. 本地 1→5 全链路 Runbook 与 CI 映射

先给出本地隔离执行顺序，再与 CI 步骤逐项对照。

### 5.1 本地隔离 Runbook（全部产物落 .tmp 目录）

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

### 5.2 本地与 monthly-build.yml 对照表

> [!IMPORTANT]
> **路径差异**：CI 将中间文件与 `.dat` 直接输出到仓库根目录（`.`），本地开发统一输出到 `.tmp/` 与 `.tmp/dist/`。

| 阶段 | 本地命令 | CI 工作流步骤（monthly-build.yml） |
|---|---|---|
| 下载 | `download --retries 5` | `Download sources (rime-ice / rime-frost + extended)` |
| 合并 | `merge --output .tmp --changelog .tmp/merge_changelog.md` | `Merge RIME sources`（`--output . --changelog .tmp/merge_changelog.md`） |
| 构建 + Canary | `build-releases --output-dir .tmp/dist`（两次） | `Build release DAT files (lite / standard / full + canary)`（`--output-dir .`） |
| 校验 + 探针 | `validate` + `check-canary` | `Validate DAT files` + `Check canary probes`（无 `--strict`） |
| 产物归档 | `.tmp/dist/` 人工核验 | `Upload DAT artifacts`（三档 DAT + Canary + `build_summary*.json` + `msp_full.meta.json`） |
| 写副作用守卫 | 手动决定是否运行 `update-readme` | `Update README stats` / `Commit and push` / `Update release` / `Prune old releases (keep 3)`（`workflow_dispatch` 默认 `dry_run: true` 跳过提交与发版） |
| Release 与清理 | `gen-release-notes` + `sha256sum` | `Update release` + `Prune old releases (keep 3)`（生成 `SHA256SUMS`、更新 Release、仅淘汰周期 Tag） |

合并与构建的本地命令独立列出，便于直接复制：

```bash
.tmp/msp-dict merge --output .tmp --changelog .tmp/merge_changelog.md
.tmp/msp-dict build-releases --output-dir .tmp/dist --summary .tmp/dist/build_summary.json
```

---

## 6. 验收矩阵与回归清单

验收矩阵把每条契约映射到具体单测，并列出变更时的联动测试。

### 6.1 五阶段验收矩阵（Acceptance Criteria）

下表将五阶段核心契约映射到现有 Go 单元测试（`S1`–`S5` = 阶段编号），并如实标注测试缺口（不虚标未验证边界）：

| 编号 | 验收场景与核心断言 | 测试定位 |
|---|---|---|
| `AC-B01` (S1) | 三镜像 URL 扩展顺序（`cdn.jsdelivr` → `fastly.jsdelivr` → `raw`）与反向回退 | ✅ `download_test.go#TestMirrorURLsTable` |
| `AC-B02` (S1) | 主源失败回退备源、`.part` 原子写入/清理、全镜像失败报错、热缓存 0 HTTP 命中 | ✅ `download_test.go#TestDownloadSourcesMirrorFallbackAndNoPart` |
| `AC-B03` (S1) | 扩展源失败默认降级告警 vs `--strict-ext` 硬失败 | ✅ `download_test.go#TestStrictExtVsNonStrictExt` |
| `AC-B04` (S1) | `manifest.json` 字段完整、热跳过不写入、`--force` 重下、Release API 失败回退 `FallbackURL` | ✅ `download_test.go#TestCacheSHA256HitTamperAndMissingRecord、TestResolveExtendedURLTokenAndRateLimit` |
| `AC-B05` (S2) | Rime/扩展词典解析、`CleanExtended` 合法性、词级最大词频保留多音字 | ✅ `merge_test.go#TestParseRimeAndExtendedClean` |
| `AC-B06` (S2) | B1 常量频次降级至 `1` 与 `BuildCharWeight` 口径 | ✅ `merge_test.go#TestFlattenConstantFreqB1AndMergeBase` |
| `AC-B07` (S2) | A-safe 四情形与 `WritableMinFreq=1` 门槛 | ✅ `merge_test.go#TestMergeBasePolyphonicAndASafeAuthority` |
| `AC-B08` (S2) | `RunMerge` 产出 txt/meta（含 `dropped_ext_bad_reading`）、剔除无拼音项、缺源报错 | ✅ `merge_test.go#TestRunMergeEndToEndAndMetadata` |
| `AC-B09` (S2) | `--no-extended` 跳过扩展源与 `--strict-ext` 缺失/SCEL 损坏报错 | ✅ `merge_test.go#TestRunMergeNoExtendedAndStrictExt` |
| `AC-B10` (S3) | 三档参数与非法档位报错（`Limit`/`ExcludeSingle`/`MaxWordUnits`/`ExtendedRatio`/长度区间） | ✅ `profile_test.go#TestProfilesConfig、TestGetInvalidProfile` |
| `AC-B11` (S3) | `frequency` vs `position` 模式、`MaxCandidatePosition=9` 截断与三类统计 | ✅ `builder_parser_test.go#TestBuilderFrequencyAndPositionModes` |
| `AC-B12` (S3) | `BuildReleases` 产出三档 `.dat`、`build_summary.json`、规模样本 | ✅ `release_test.go#TestBuildReleasesUpdateReadmeReleaseNotesAndSamples` |
| `AC-B13` (S3) | `--canary-only` 不出正式三档、`build_summary_canary.json`、`limit-2` 配额预留 | ✅ `release_test.go#TestBuildReleasesCanaryOnlyAndLimitReservation` |
| `AC-B14` (S4) | `validate` `0/2/3/4` 退出码与 `check-canary` 四维（`WINDOWS=PENDING`） | ✅ `validator_canary_test.go#TestValidatorExitCodesAndContainers` |
| `AC-B15` (S4) | `validate --strict` 将纯 warning 升级为退出码 `4` | ✅ `commands_io_test.go#TestCLIBuildValidateAndCheckCanary` |
| `AC-B16` (S5) | `UpdateReadme` 回读 DAT 刷新 `STATS`/`TAGLINE`/`BUILD_DATE`/徽章与无文件报错 | ✅ `release_test.go#TestBuildReleasesUpdateReadmeReleaseNotesAndSamples` |
| `AC-B17` (S5) | `UpdateReadme` 无 DAT 时回退 `build_summary.json` 及缺失锚点报错 | ✅ `release_test.go#TestUpdateReadmeAndReleaseNotesErrors` |
| `AC-B18` (S5) | `GenReleaseNotes` 的 `--previous-body` 对比、`--no-compare`、缺 `entries: dat-parse` 降级、占位符校验 | ✅ `release_test.go#TestBuildReleasesUpdateReadmeReleaseNotesAndSamples、TestUpdateReadmeAndReleaseNotesErrors` |
| `AC-B19` (S3) | `BuildReleases` 使用 `BuildChecked`，越界返回错误而非 panic | ✅ `releases.go` 改用 `BuildChecked`；`hardening_test.go` |
| `AC-B20` (S3) | DAT / summary / canary DAT+manifest 全部 `.part + rename` | ✅ 复用 `writeFileAtomic` / `WriteManifest`；`hardening_test.go` |
| `AC-B21` (S3) | `--summary` 父目录创建，`os.Stat` 错误上抛 | ✅ `releases.go` 双层 `MkdirAll` + 检查 `os.Stat`；`hardening_test.go` |
| `AC-B22` (S3) | 跨源重复键保留 base 优先的 `source`/`extFlag` | ✅ `builder.go` 去重时 base 优先；`hardening_test.go` |
| `AC-B23` (S3) | CLI 文档参数与 `main.go` 对齐（含 BOM 剥离） | ✅ 文档已对齐；`builder.go` 首行剥离 BOM |
| `AC-B24` (S3) | `full` 档 Canary 显式拒绝 | ✅ `releases.go` 返回明确错误；`pipeline_crawl_test.go` |

> 阶段 1 的 `AC-B01`~`AC-B04` 锁定现行实现行为；完整验收矩阵以 [阶段 1 下载规格](download.md) 的 `AC-D1`~`AC-D13` 为准；阶段 3 的 `AC-B19`~`AC-B24` 均已落地，构建字段级契约见 [format.md](format.md)。

### 6.2 回归门禁与联动清单

- **本地门禁（`scripts/verify.sh`）**：执行单测与编译，外加工作流 YAML 严格校验与文档离线断链检查，退出码必须为 0。

```bash
bash scripts/verify.sh
```

若需竞态检测与静态检查，手动补充：

```bash
go test -buildvcs=false -race -count=1 ./...
go vet -buildvcs=false ./...
```
- **CI 双平台矩阵（`.github/workflows/test.yml`）**：在 `ubuntu-latest` 与 `windows-latest` 上运行 `go test ./...` 与二进制编译冒烟。
- **Canary 实机口径**：CI 与本地 Go 侧通过仅代表 `STRUCT` / `CANARY` / `MANIFEST` 三维 PASS，`[WINDOWS]` 维度始终为 `PENDING`，发布前须在 Windows 10/11 实机验证导入。
- **变更联动测试清单**：修改词源清单、B1 常量源、A-safe 规则、`profile.go` 裁剪或 `build-releases` / `readme` / `releasenotes` 逻辑时，必须同步更新并跑通：
  - `internal/pipeline/download_test.go`
  - `internal/pipeline/merge_test.go`
  - `internal/pipeline/release_test.go`
  - `internal/profile/profile_test.go`
