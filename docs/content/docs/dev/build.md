---
title: "词库构建五阶段规格"
linkTitle: "构建五阶段"
weight: 40
description: "词源拉取、合并、三档构建、校验与发版的五阶段总纲"
---

> 状态：已实现 — 对应包 `internal/pipeline`、`internal/profile`、`internal/mschxudp` 与 `cmd/msp-dict`

## 1. 五阶段总览与职责边界

[稳定契约]

本文是 `msp-dict` 五阶段词库构建、校验、发版流水线的跨阶段权威页。下图给出全链路骨架，各阶段细则与参数表跳转到对应权威页。

```mermaid
flowchart LR
  A["1 download<br/>拉取 33 源"] --> B["2 merge<br/>清洗与合并"]
  B --> C["3 build-releases / build<br/>三档与 Canary"]
  C --> D["4 validate / check-canary<br/>结构与验活"]
  D --> E["5 gen-release-notes / update-readme<br/>发版与回写"]
```

> [!IMPORTANT]
> `download` 负责拉取 Rime 基础源与社区扩展源（31 个基础源 + 2 个扩展源 = 33 个配置源），与按需补充热词的 `crawl` 爬虫子系统（`internal/crawler`）职责正交。源清单、重试分类与缓存校验的字段级契约以 [阶段 1 下载规格](download.md) 为准。

### 1.1 阶段职责与权威页

| 阶段 | 职责 | 主要产物 | 权威页 |
|---|---|---|---|
| 1 Download | 拉取基础源与扩展源，校验缓存并写入清单 | `.cache/<源文件>`、`.cache/manifest.json` | [词源下载规格](download.md) |
| 2 Merge | 读取基础源、可选扩展源与 SCEL 输入，执行清洗、B1/A-safe 与词频合并 | `msp_full.txt`、`msp_full.meta.json`、合并统计 | [合并总览](merge/_index.md)、[合并算法](merge/merge.md)、[输出与元数据契约](merge/outputs.md) |
| 3 Build | 按档位构建正式三档与独立 Canary 产物 | `msp_*.dat`、`build_summary*.json`、`*_canary.json` | [二进制格式与档位契约](format.md)、本文 §4 |
| 4 Validate | 校验容器结构、内容与 Canary 四维；不以 CI 的 `--strict` 替代正式门禁 | `validate` / `check-canary` 裁决与退出码 | [校验与 Canary](validate.md) |
| 5 Release | 生成 Release Notes、刷新 README，上传资产并清理周期 Release | `README.md`、`release_notes.md`、`SHA256SUMS`、GitHub Release | [发布与回写](release.md) |

### 1.2 明确非目标（Non-Goals）

- **不涉及 Windows 图形界面导入步骤**：终端用户导入指引见 [README.md](https://github.com/arbaleast/msp-dict/blob/main/README.md)。
- **不定义 `.scel` 二进制细节**：搜狗细胞词库解析属于 `crawl` 子系统；`merge` 仅按可选扩展源读取 `.cache/scel/*.scel`。
- **不定义源清单与合并细目**：下载源、镜像与缓存契约见 [下载规格](download.md)；源清单、B1/A-safe 与扩展打分见 [合并输入源](merge/inputs.md) 与 [合并算法](merge/merge.md)。
- **不重复字节布局与档位参数**：二进制布局、Profile 取值与选词/配额细节唯一归属 [格式规格](format.md)。
- **不涵盖两版对比与个人叠加**：见 [diff 语义对比](diff.md) 与 [patch 词库叠加](patch.md)。
- **不重画发布与工作流顺序**：版本 tag、资产来源与 CI 发布/回写顺序以 [发布流程](release.md) 为准。

---

## 2. 跨阶段 CLI 入口与参数

[稳定契约]

全部命令通过 `cmd/msp-dict/main.go` 的 `parseMixedFlags` 解析（支持位置参数与 flag 混排）。每个子命令只列跨阶段关键参数；阶段专有参数、默认值与边界以对应权威页为准。参数解析失败统一返回退出码 `2`。

### 2.1 `download`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录；缺失时创建 |
| `--force` | `false` | 忽略缓存命中并重新下载 |
| `--strict-ext` | `false` | 扩展源失败会阻断流程 |
| 退出码 | — | `0` 成功；`1` 基础源失败或 `--strict-ext` 下扩展源失败；`2` 参数错误 |

完整超时、并发与重试参数见 [下载规格](download.md)。

### 2.2 `merge`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `--cache` | `.cache` | 阶段 2 输入缓存目录 |
| `--output` | `.tmp` | 输出 `msp_full.txt` 与元数据 |
| `--changelog` | `.tmp/merge_changelog.md` | 合并统计输出路径 |
| `--no-extended` | `false` | 跳过可选扩展源 |
| `--freq-mode` | `b1` | 可选 `b1` / `b2` / `rrf`；`b2` 为实验通道，`rrf` 为已回退通道，详见 [B2 频次对齐实验](b2-ranking.md) |
| 退出码 | — | `0` 成功；`1` 缺失必需基础源、读写失败或 B2 缺参考源；`2` 参数错误或非法 `--freq-mode` |

### 2.3 `build-releases`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的全量文本输入 |
| `--output-dir` | `.tmp/dist` | 正式与 Canary 产物目录 |
| `--profiles` | `lite,standard,full` | 逗号分隔的档位列表；`full` 与 `--with-canary` 组合报错 |
| `--summary` | 空（默认 `<output-dir>/build_summary.json`） | 非空时按原样路径使用，不自动拼接 `--output-dir` |
| `--timestamp` | `0`（当前时间） | 固定时间戳以获得可复现产物 |
| `--with-canary` | `false` | 额外构建独立 Canary 产物与 manifest |
| `--canary-only` | `false` | 跳过正式档；与 `--with-canary` 同用时只产出 Canary |
| `--no-validate` | `false` | 跳过构建后校验 |
| `--v-alias` | `false` | 派生 v 别名；默认关闭 |
| `--file-suffix` | 空 | 产物文件名后缀（如 `-valias`）；空值保持主线命名 |
| 退出码 | — | `0` 成功；`1` 计数漂移、构建或校验失败；`2` 参数错误 |

### 2.4 `build`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `<input.txt>` | 必填位置参数 | 输入 TSV 词库 |
| `-o` / `--output` | 空 | 输出 `.dat` 路径 |
| `--profile` | 空 | 可选 `lite` / `standard` / `full` 档位 |
| `--limit` | `-1` | 覆盖总条数上限；`-1` 使用档位值 |
| `--min-freq` | `-1` | 覆盖最低词频；`-1` 使用档位值 |
| `--max-word-chars` | `-1` | 覆盖基础源词条最大 UTF-16 单元数 |
| `--exclude-single` | `false` | 剔除单字词 |
| `--timestamp` | `0` | 固定 Unix 时间戳 |
| `--with-canary` | `false` | 注入诊断探针并生成 manifest |
| `--canary-pinyin` / `--canary-word` | 空 | 自定义探针拼音与词条 |
| `--manifest` | 空 | Canary manifest 输出路径 |
| `--rank-mode` | `frequency` | `frequency` / `position` |
| `--v-alias` | `false` | 派生 v 别名 |
| `--max-total-entries` | `-1` | `<0` 使用档位值；`0` 禁用别名打包预算 |
| 退出码 | — | `0` 成功；`1` 读写或探针失败；`2` 参数或选项错误 |

### 2.5 `make-scale-samples`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的全量文本输入 |
| `--output-dir` | `.tmp/scale_samples` | 固定生成 `[10000, 50000, 200000, 500000, 1000000]` 五档样本 |
| 退出码 | — | `0` 成功；`1` 输入缺失或写入失败；`2` 参数错误 |

### 2.6 `validate`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `<file.dat>` | 必填位置参数 | 待校验的 mschxudp 文件 |
| `--json` | `false` | 输出 JSON 报告 |
| `--n` | `5` | 每类问题展示样本数 |
| `--strict` | `false` | 告警也按失败处理 |
| 退出码 | — | `0` 通过；`2` 格式错误；`3` 文件损坏；`4` 内容违规；`--strict` 下含告警亦返回 `4` |

### 2.7 `check-canary`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `<file.dat>` | 必填位置参数 | Canary DAT |
| `--manifest` | 必填 | Canary manifest JSON |
| `--json` | `false` | 输出 JSON 报告 |
| 退出码 | — | `0` 通过；`1` 任一维度失败；`2` 参数错误 |

### 2.8 `gen-release-notes`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `--tag` | 空 | Release tag |
| `--dat-dir` | `.` | DAT 文件目录 |
| `--previous-body` | 空 | 上一版 Release 正文文件；用于对比表 |
| `--changelog` | `CHANGELOG.md` | 合并统计来源 |
| `--template` | `docs/templates/release-notes-template.md` | Release Notes 模板 |
| `--output` | `release_notes.md` | 生成路径 |
| `--no-compare` | `false` | 禁用上一版对比 |
| `--valias-summary` | 空 | 可选变体摘要；存在时追加 `*-valias.dat` 小节 |
| 退出码 | — | `0` 成功；`1` DAT 缺失、解析或模板校验失败；`2` 参数错误 |

### 2.9 `update-readme`

| 参数 | 默认值 | 退出码或影响范围 |
|---|---|---|
| `--root` | `.` | 仓库根目录 |
| `--readme` | 空（默认 `<root>/README.md`） | README 文件路径 |
| 退出码 | — | `0` 成功；`1` 无可用 DAT/摘要或锚点缺失；`2` 参数错误 |

> **注意**：`validate --strict` 仅用于本地或按需严格卡口；`.github/workflows/monthly-build.yml` 实际执行 `./msp-dict validate "$f"`（不带 `--strict`）。`download`/`merge` 的 `--strict-ext` 用于控制扩展源缺失时是否阻断流程。

---

## 3. 阶段交接与产物契约

[稳定契约]

下表只描述阶段输入、输出与阻断条件；字段级细则以各阶段权威页为准。

| 阶段 | 输入 | 输出 | 阻断条件 |
|---|---|---|---|
| 1 Download | 远程源配置与 `.cache/` 历史状态 | `.cache/<源文件>`、`.cache/manifest.json` | 任一基础源失败；`--strict-ext` 下扩展源失败 |
| 2 Merge | `.cache/` 基础源、可选扩展源与可选 `.cache/scel/*.scel` | `msp_full.txt`、`msp_full.meta.json`、合并统计 | 缺失必需基础源、读写失败；`--strict-ext` 下扩展源缺失；B2 缺参考源 |
| 3 Build | `msp_full.txt`、档位与构建选项 | `msp_*.dat`、`build_summary*.json`、可选 `*_canary.dat` 与 manifest | 档位或选项非法、计数漂移、构建后校验失败、Canary 校验失败 |
| 4 Validate | 正式 DAT、Canary DAT 与 manifest | 退出码、文本或 JSON 报告 | `validate` 返回 `2`/`3`/`4`；`check-canary` 任一维度失败 |
| 5 Release | 正式 DAT、摘要、模板与上一版 Release 正文 | `README.md`、`release_notes.md`、`SHA256SUMS`、Release 资产 | DAT 缺失、模板占位符不合法、锚点缺失；CI 由命令退出码阻断 |

### 3.1 阶段交接不变量

- **下载 → 合并**：`download` 拉取 31 个基础源 + 2 个扩展源；`rime-frost_composite.txt` 不属于下载阶段，只在阶段 2 作为可选输入存在，缺失即静默跳过。爬虫 `msp-dict crawl` 与正式发布流水线正交，属于按需热词分支。
- **合并 → 构建**：`msp_full.txt` 为四列 TSV（`词\t拼音\t频次\t来源`），只写入 `Pinyin!="" && Freq>=1` 的词条；合并阶段不注入 Canary 探针。完整字段见 [输出与元数据契约](merge/outputs.md#5-msp_fullmetajson-完整-schema)，A-safe/B1 规则见 [合并算法](merge/merge.md)。
- **构建 → 校验**：`lite`、`standard`、`full` 三档由档位策略决定词条上限与扩展配额；`--v-alias` 默认关闭且不改动默认 `.dat` 字节。`full` 不支持 Canary 预留。字节布局与配额细节见 [格式规格](format.md)，Canary 四维见 [校验与 Canary](validate.md)。
- **校验 → 发布**：`validate` 不通过时不得进入发布；`check-canary` 的 `[WINDOWS]` 维度恒为 `PENDING`，Go 侧通过只代表其余三维通过。发布资产、版本 tag 与清理规则见 [发布与回写](release.md)。
- **元数据边界**：`msp_full.meta.json` 的完整 Schema 见 [输出与元数据契约](merge/outputs.md#5-msp_fullmetajson-完整-schema)；`manifest.json` 的完整 Schema 见 [下载规格](download.md)；构建摘要、README 锚点与 Release Notes 占位符契约见本文 §4。

---

## 4. 产物、元数据 Schema 与锚点契约

[稳定契约]

本节给出构建期 JSON 产物、README 锚点与 Release Notes 的精确契约；Go 实现文件与测试定位集中在 §4.3。

### 4.1 构建期 JSON 契约（精确字段 / 类型 / 省略规则）

构建期 JSON 统一遵守三条序列化约定：

- 缩进 2 空格。
- 时间一律 `time.RFC3339`（UTC，形如 `2026-12-10T16:56:01Z`）。
- Go 侧 `nil` 切片序列化为 `null`，空 map 序列化为 `{}`。

#### 4.1.1 cache manifest.json

`manifest.json` 是 `.cache/` 的唯一权威清单，完整字段表、缓存命中红线与最小示例见 [阶段 1 下载规格](download.md) §5。现行落盘字段如下。

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `format` | string | 恒为 `"msp-dict-cache-manifest/1"` |
| `updated_at` | string(RFC3339) | 恒有，仅在**本次确实下载了文件**时写盘 |
| `partial` | boolean | 恒有；本次存在基础源失败，或 `--strict-ext` 下扩展源失败时为 `true` |
| `files` | object，键=文件名 | 仅在写盘时出现；保存已有成功记录与本次成功下载文件的并集，失败源不产生条目 |

`files.<name>` 子字段如下：

| 子字段 | 类型 | 说明 |
|---|---|---|
| `url` | string | 本次记录的下载地址 |
| `sha256` | string | 小写 hex |
| `size` | number | 文件字节数 |
| `kind` | string | 仅扩展源为 `"extended"`，基础源无此键 |

- **热跳过**：目标已存在且 SHA256 与清单记录一致且未加 `--force` 时直接 `continue`，不重算摘要，也不新增清单条目；全部跳过时不重写 `manifest.json`（可能保持旧值或根本不存在）。
- **无尾换行**：该文件由 JSON 序列化直接落盘，末尾无 `\n`（与下面三份不同）。

#### 4.1.2 msp_full.meta.json

完整字段表与出现规则唯一归属 [输出与元数据契约](merge/outputs.md#5-msp_fullmetajson-完整-schema)；本节不复述，避免 Schema 漂移。

#### 4.1.3 build_summary.json 与 build_summary_canary.json

顶层（键按字母序输出）：`generated_at`(string RFC3339)、`profiles`(array \| **null**)、`source`(string)、`timestamp`(number, Unix 秒)。

| `profiles[]` 字段 | 类型 | 说明 |
|---|---|---|
| `profile` / `label` / `source` / `file` | string | 档位名、中文标签、输入文本、产物文件名 |
| `selected` | number | `AddFromTextFile` 选中的行数 |
| `entries` | number | 最终接受条数（`BuildStats.Accepted`） |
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

#### 4.2.1 README 三组锚点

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

#### 4.2.2 Release Notes 占位符与降级

| 规则 | 精确条件 | 结果 |
|---|---|---|
| 占位符唯一性 | `{{TAG}}`/`{{CHANGES}}`/`{{TABLE_HEADER}}`/`{{TABLE}}` 每个 `strings.Count(tmpl, ph) != 1` | 报错 `模板占位符 X 必须恰好出现 1 次（当前 N 次）`，退出 1 |
| 溯源标记 | 常量 `releaseProvenance = "<!-- entries: dat-parse -->"` | 渲染时**无条件**追加在表格末行之后 |
| 上一版对比 | `compare = !NoCompare`；且 `PreviousBody` 文件**内容包含** `<!-- entries: dat-parse -->`；且能解析出至少一行旧数据 | 三者任一不满足 → **静默降级**为无对比表头（不报错、不告警） |
| 旧版表格行解析 | 正则 `^\|\s*\*{0,2}(msp_\w+\.dat)\*{0,2}\s*\|\s*([\d,]+)\s*\|` | 只认带 `.dat` 的表格行；逗号千分位会被去掉后转 int |
| CHANGELOG 行解析 | 正则 `^\|\s*([^|]+?)\s*\|\s*([\d,]+)\s*\|`，键名等于 `去重后总词条` 或以 `可写入 DAT` 开头 | 转为 `- 键：N 条` 列表项 |
| 产物缺失 | 三档任一 `os.Stat` 失败 | 报错 `发布产物缺失: <file>（目录: <dir>）`，退出 1 |
| 未替换占位符 | **只靠渲染前的 Count 校验**；渲染后不再扫描输出 | 若替换文本自身含 `{{...}}` 不会被发现（已知边界） |

### 4.3 当前实现与测试定位

[当前实现]

| 主题 | 当前实现位置 | 测试定位 |
|---|---|---|
| 正式档与 Canary 构建、摘要与原子写盘 | `internal/pipeline/releases.go`（`BuildReleases`、`buildOneRelease`、`buildCanaryRelease`）、`writeFileAtomic` | `internal/pipeline/release_test.go` 的 `TestBuildReleasesUpdateReadmeReleaseNotesAndSamples`、`TestBuildReleasesCanaryOnlyAndLimitReservation`；`hardening_test.go` 的 `TestHardeningBuildReleasesAtomicAndSummaryDir`、`TestHardeningRejectFullCanary` |
| README 回写 | `internal/pipeline/readme.go`（`UpdateReadme`） | `internal/pipeline/release_test.go` 的 `TestUpdateReadmeAndReleaseNotesErrors`；`hardening_test.go` 的 `TestHardeningUpdateReadmeAtomic` |
| Release Notes 生成 | `internal/pipeline/releasenotes.go`（`GenReleaseNotes`） | `internal/pipeline/release_test.go` 的 `TestBuildReleasesUpdateReadmeReleaseNotesAndSamples`、`TestUpdateReadmeAndReleaseNotesErrors`；`hardening_test.go` 的 `TestHardeningReleaseNotesAtomicAndDynamicClaim`、`TestHardeningVAliasMissingSummaryNoSection` |
| 变体与后缀 | `internal/pipeline/releases.go`、`valias_release_test.go` | `TestBuildReleasesFileSuffix`、`TestGenReleaseNotesVAliasSectionAndMainlineUnchanged` |
| 产物校验与退出码 | `internal/mschxudp/validator.go`、`canary.go` | `internal/mschxudp/validator_canary_test.go`、`validator_test.go` |

---

## 5. 本地 1→5 全链路 Runbook 与 CI 映射

[稳定契约]

先给出本地隔离执行顺序，再检查产物与退出码，最后与 CI 步骤逐项对照。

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

### 5.2 产物与退出码检查

| 检查项 | 通过条件 |
|---|---|
| 输入与产物 | `.tmp/msp_full.txt`、`.tmp/dist/msp_lite.dat`、`msp_standard.dat`、`msp_full.dat`、`build_summary.json` 均存在 |
| 正式校验 | 三档 `validate` 均返回 `0`；返回 `2` 为格式错误、`3` 为损坏、`4` 为内容违规 |
| Canary | `check-canary` 返回 `0`；其报告中的 `[WINDOWS]` 仍为 `PENDING` |
| 计数一致 | `build_summary.json` 每档 `entries == entries_parsed` |
| 哈希 | `sha256sum -c SHA256SUMS` 返回 `0` |
| Release Notes | 生成退出码为 `0` 且产物包含 `entries: dat-parse` 溯源标记 |

### 5.3 本地与 monthly-build.yml 对照表

> [!IMPORTANT]
> **路径差异**：CI 将中间文件与 `.dat` 直接输出到仓库根目录（`.`），本地开发统一输出到 `.tmp/` 与 `.tmp/dist/`。

| 阶段 | 本地命令 | CI 工作流步骤（monthly-build.yml） |
|---|---|---|
| 下载 | `download --retries 5` | `Download sources (rime-ice / rime-frost + extended)` |
| 合并 | `merge --output .tmp --changelog .tmp/merge_changelog.md` | `Merge RIME sources`（`--output . --changelog .tmp/merge_changelog.md`） |
| 构建 + Canary | `build-releases --output-dir .tmp/dist`（两次） | `Build release DAT files (lite / standard / full + canary)`（`--output-dir .`） |
| 校验 + 探针 | `validate` + `check-canary` | `Validate DAT files` + `Check canary probes`（无 `--strict`） |
| 可选 valias 变体 | `build-releases --v-alias --file-suffix -valias ...` | `Build valias variants (opt-in, gray)` 及其校验、结构断言与同轨 diff |
| 产物归档 | `.tmp/dist/` 人工核验 | `Upload DAT artifacts`（三档 DAT + Canary + `build_summary*.json` + `msp_full.meta.json` + 可选 valias 资产） |
| 写副作用守卫 | 手动决定是否运行 `update-readme` | `Update README stats` / `Commit and push` / `Update release` / `Prune old releases (keep 3)`（`workflow_dispatch` 默认 `dry_run: true` 跳过提交与发版） |
| Release 与清理 | `gen-release-notes` + `sha256sum` | `Update release` + `Prune old releases (keep 3)`（生成 `SHA256SUMS`、更新 Release、仅淘汰周期 Tag） |

---

## 6. 实现参考与验证入口

[当前实现]

### 6.1 代码与工作流定位

| 主题 | 文件 / 入口 | 说明 |
|---|---|---|
| CLI 分派与参数 | `cmd/msp-dict/main.go`、`cmd/msp-dict/commands_pipeline.go`、`commands_dat.go` | 子命令注册、混合 flag 解析与退出码映射 |
| 下载 | `internal/pipeline/download.go`（`DownloadSources`、`downloadAtomic`） | 源清单、镜像、缓存与清单原子写 |
| 合并 | `internal/pipeline/merge.go` | Rime/扩展解析、B1/A-safe 与元数据输出 |
| 构建 | `internal/mschxudp/builder.go`（`AddFromText`、`BuildChecked`）、`internal/pipeline/releases.go`、`internal/profile/profile.go` | 选词、清洗、排序、二进制编码与档位策略 |
| 校验与 Canary | `internal/mschxudp/validator.go`、`canary.go`、`cmd/msp-dict/commands_dat.go` | 结构与内容校验、探针定位 |
| 发布与回写 | `internal/pipeline/readme.go`、`releasenotes.go`、`samples.go`、`.github/workflows/monthly-build.yml` | README、Release Notes、规模样本与 CI 编排 |
| 验证脚本 | `scripts/verify.sh`、`scripts/check_docs.go`、`scripts/check_yaml.go` | 单测/构建、文档断链与工作流 YAML 检查 |

### 6.2 五阶段验收矩阵（Acceptance Criteria）

下表将五阶段核心契约映射到现有 Go 单元测试（`S1`～`S5` = 阶段编号），并如实标注测试缺口（不虚标未验证边界）：

| 编号 | 验收场景与核心断言 | 测试定位 |
|---|---|---|
| `AC-B01` (S1) | 三镜像 URL 扩展顺序（`cdn.jsdelivr` → `fastly.jsdelivr` → `raw`）与反向回退 | `download_test.go#TestMirrorURLsTable` |
| `AC-B02` (S1) | 主源失败回退备源、`.part` 原子写入/清理、全镜像失败报错、热缓存 0 HTTP 命中 | `download_test.go#TestDownloadSourcesMirrorFallbackAndNoPart` |
| `AC-B03` (S1) | 扩展源失败默认降级告警 vs `--strict-ext` 硬失败 | `download_test.go#TestStrictExtVsNonStrictExt` |
| `AC-B04` (S1) | `manifest.json` 字段完整、热跳过不写入、`--force` 重下、Release API 失败回退 `FallbackURL` | `download_test.go#TestCacheSHA256HitTamperAndMissingRecord`、`TestResolveExtendedURLTokenAndRateLimit` |
| `AC-B05` (S2) | Rime/扩展词典解析、`CleanExtended` 合法性、词级最大词频保留多音字 | `merge_test.go#TestParseRimeAndExtendedClean` |
| `AC-B06` (S2) | B1 常量频次降级至 `1` 与 `BuildCharWeight` 口径 | `merge_test.go#TestFlattenConstantFreqB1AndMergeBase` |
| `AC-B07` (S2) | A-safe 四情形与 `WritableMinFreq=1` 门槛 | `merge_test.go#TestMergeBasePolyphonicAndASafeAuthority` |
| `AC-B08` (S2) | `RunMerge` 产出 txt/meta（含 `dropped_ext_bad_reading`）、剔除无拼音项、缺源报错 | `merge_test.go#TestRunMergeEndToEndAndMetadata` |
| `AC-B09` (S2) | `--no-extended` 跳过扩展源与 `--strict-ext` 缺失/SCEL 损坏报错 | `merge_test.go#TestRunMergeNoExtendedAndStrictExt` |
| `AC-B10` (S3) | 三档参数与非法档位报错（`Limit`/`ExcludeSingle`/`MaxWordUnits`/`ExtendedRatio`/长度区间） | `profile_test.go#TestProfilesConfig`、`TestGetInvalidProfile` |
| `AC-B11` (S3) | `frequency` vs `position` 模式、`MaxCandidatePosition=9` 截断与三类统计 | `builder_parser_test.go#TestBuilderFrequencyAndPositionModes` |
| `AC-B12` (S3) | `BuildReleases` 产出三档 `.dat`、`build_summary.json`、规模样本 | `release_test.go#TestBuildReleasesUpdateReadmeReleaseNotesAndSamples` |
| `AC-B13` (S3) | `--canary-only` 不出正式三档、`build_summary_canary.json`、`limit-2` 配额预留 | `release_test.go#TestBuildReleasesCanaryOnlyAndLimitReservation` |
| `AC-B14` (S4) | `validate` `0/2/3/4` 退出码与 `check-canary` 四维（`WINDOWS=PENDING`） | `validator_canary_test.go#TestValidatorExitCodesAndContainers` |
| `AC-B15` (S4) | `validate --strict` 将纯 warning 升级为退出码 `4` | `commands_io_test.go#TestCLIBuildValidateAndCheckCanary` |
| `AC-B16` (S5) | `UpdateReadme` 回读 DAT 刷新 `STATS`/`TAGLINE`/`BUILD_DATE`/徽章与无文件报错 | `release_test.go#TestBuildReleasesUpdateReadmeReleaseNotesAndSamples` |
| `AC-B17` (S5) | `UpdateReadme` 无 DAT 时回退 `build_summary.json` 及缺失锚点报错 | `release_test.go#TestUpdateReadmeAndReleaseNotesErrors` |
| `AC-B18` (S5) | `GenReleaseNotes` 的 `--previous-body` 对比、`--no-compare`、缺 `entries: dat-parse` 降级、占位符校验 | `release_test.go#TestBuildReleasesUpdateReadmeReleaseNotesAndSamples`、`TestUpdateReadmeAndReleaseNotesErrors` |
| `AC-B19` (S3) | `BuildReleases` 使用 `BuildChecked`，越界返回错误而非 panic | `releases.go` 改用 `BuildChecked`；`hardening_test.go#TestHardeningBuildReleasesAtomicAndSummaryDir`、`batch1_test.go#TestBatch1BuildCheckedRejectsOutOfRangeTimestamp` |
| `AC-B20` (S3) | DAT / summary / canary DAT+manifest 全部 `.part + rename` | `hardening_test.go#TestHardeningBuildReleasesAtomicAndSummaryDir`、`TestHardeningBuildCheckedNoPanicOnOversize` |
| `AC-B21` (S3) | `--summary` 父目录创建，`os.Stat` 错误上抛 | `hardening_test.go#TestHardeningBuildReleasesAtomicAndSummaryDir` |
| `AC-B22` (S3) | 跨源重复键保留 base 优先的 `source`/`extFlag` | `builder_parser_test.go#TestBuilderFrequencyAndPositionModes`；`hardening_test.go` |
| `AC-B23` (S3) | CLI 文档参数与 `main.go` 对齐（含 BOM 剥离） | `builder_parser_test.go#TestBuilderCleaningTable`；文档静态核对 |
| `AC-B24` (S3) | `full` 档 Canary 显式拒绝 | `releases.go` 返回明确错误；`pipeline_crawl_test.go#TestCLIPipelineOfflineEndToEnd`、`internal/pipeline/hardening_test.go#TestHardeningRejectFullCanary` |

> 阶段 1 的 `AC-B01`~`AC-B04` 锁定现行实现行为；完整验收矩阵以 [阶段 1 下载规格](download.md) 的 `AC-D1`~`AC-D13` 为准；阶段 3 的 `AC-B19`~`AC-B24` 均已落地，构建字段级契约见 [format.md](format.md)。

### 6.3 回归门禁与联动清单

- **本地门禁（`scripts/verify.sh`）**：执行单测与编译，外加工作流 YAML 严格校验与文档离线断链检查，退出码必须为 0。

```bash
bash scripts/verify.sh
```

若需竞态检测与静态检查，手动补充：

```bash
go test -buildvcs=false -race -count=1 ./...
go vet -buildvcs=false ./...
```

- **CI 双平台矩阵（`.github/workflows/test.yml`）**：`ubuntu-latest` 运行 `scripts/verify.sh` 与 `go test -race ./...`；`windows-latest` 运行 `go test -v ./...`；两个平台均构建 CLI 冒烟。
- **Canary 实机口径**：CI 与本地 Go 侧通过仅代表 `STRUCT` / `CANARY` / `MANIFEST` 三维 PASS，`[WINDOWS]` 维度始终为 `PENDING`，发布前须在 Windows 10/11 实机验证导入。
- **变更联动测试清单**：修改词源清单、B1 常量源、A-safe 规则、`profile.go` 裁剪或 `build-releases` / `readme` / `releasenotes` 逻辑时，必须同步更新并跑通：
  - `internal/pipeline/download_test.go`
  - `internal/pipeline/merge_test.go`
  - `internal/pipeline/release_test.go`
  - `internal/profile/profile_test.go`
