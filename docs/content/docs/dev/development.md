---
title: "开发与构建指南"
linkTitle: "开发指南"
weight: 10
description: "构建、测试、爬虫与目录结构：本地开发入口"
---

> 面向需要自己构建词库、改代码或跑爬虫的人。只想用词库的话，看
> [README](https://github.com/arbaleast/msp-dict/blob/main/README.md) 就够了。本文提供全仓阅读路线、主线流程与模块地图；单阶段规则与参数表跳转到对应权威页。

## 1. 仓库定位与阅读路线

### 1.1 仓库定位

`msp-dict` 是一个**纯 Go 1.26 标准库**项目：从上游词源拉取、清洗合并，构建 Windows 10/11 微软拼音的 `mschxudp` 词库，并生成校验结果、README 统计与 GitHub Release 资产。仓库按“入口层 → 领域核心 → 独立爬虫 → 运维脚本/文档”分层：

- `cmd/msp-dict/` 是唯一 CLI 入口与参数解析层；
- `internal/pipeline/` 负责下载、合并、发布构建、README 与 Release Notes；
- `internal/mschxudp/` 负责解析、构建、编辑、校验、Canary、导入导出与转换；
- `internal/format/` 与 `internal/profile/` 提供格式常量与三档策略；
- `internal/crawler/` 是按需补充热词的独立子系统，不进入正式发布主线。

产物落点固定为：词源缓存 → `.cache/`；本地构建/调试产物 → `.tmp/`（DAT 在 `.tmp/dist/`）。两类目录均不入库。

### 1.2 按任务跳转权威页

| 任务 | 先读 | 说明 |
|---|---|---|
| 拉源、缓存、超时、并发与 manifest | [词源下载规格](download.md) | Stage 1 唯一权威页 |
| 合并输入源、算法、输出元数据 | [合并输入源](merge/inputs.md)、[合并算法](merge/merge.md)、[输出与元数据契约](merge/outputs.md) | Stage 2 输入、算法与 `msp_full.meta.json` Schema |
| 合并验收与限制三态 | [合并验证](merge/verification.md) | `AC-M01`～`AC-M23` 与测试映射 |
| 五阶段入口、构建摘要、日程与 Runbook | [构建五阶段](build.md) | 跨阶段总纲、构建 JSON 与 README/Release Notes 契约 |
| 二进制字节布局、档位与选词/配额 | [格式规格](format.md) | `mschxudp` 与 Profile 唯一权威页 |
| `validate`、Canary 四维与退出码 | [校验与 Canary](validate.md) | 退出码 `0/2/3/4` 与探针验活 |
| Release、CI 编排与目录清理 | [发布与回写](release.md) | tag、资产与工作流顺序 |
| 语义对比、定制补丁 | [差异对比](diff.md)、[补丁规格](patch.md) | 两个独立产物能力 |
| B2 实验通道与 RRF 回退背景 | [B2 频次对齐实验](b2-ranking.md) | 默认关闭的经验评分实验 |
| 历史架构取舍理由 | [架构决策记录](decisions.md) | ADR-001～007 |
| 文档写作与单点归属 | [写作规范](writing-guide.md) | 新增或重构文档前先读 |
| 旧问题取证与卡死恢复 | [卡死恢复流程](../guide/recovery.md)、[Issue #3 诊断](../archive/issue3-diagnosis.md) | 历史归档只读 |

## 2. 主线构建流程与扩展分支

### 2.1 主线与分支图

```mermaid
flowchart TD
  U["上游词典与扩展源"] --> D["1 download"]
  D --> C[".cache 词源 + manifest.json"]
  C --> M["2 merge"]
  M --> T[".tmp/msp_full.txt + msp_full.meta.json"]
  T --> B["3 build-releases / build"]
  B --> DAT["msp_*.dat + build_summary*.json"]
  B --> CAN["独立 Canary DAT + manifest"]
  DAT --> V["4 validate / check-canary"]
  CAN --> V
  DAT --> R["5 gen-release-notes / update-readme"]
  V --> R
  R --> CI[".github/workflows/monthly-build.yml"]
  DAT -.-> DIFF["diff 语义对比"]
  DAT -.-> PATCH["patch 叠加规则"]
  PATCH -.-> PDAT["派生 .dat"]
  H["可选热词 crawl"] --> ED["mschxudp.Editor"]
  ED --> PDAT
```

### 2.2 主线阶段与扩展分支

- **主线五阶段**：`download` 把 33 个配置源拉取到 `.cache/`；`merge` 产出 `msp_full.txt` 与元数据；`build-releases` 按 `lite` / `standard` / `full` 生成正式 DAT，并可按需生成独立 Canary；`validate` / `check-canary` 校验结构与探针；最后生成 Release Notes、刷新 README 并由 CI 发布。阶段细则以 §1.2 的权威页为准。
- **Canary 分支**：Canary 是独立探针产物，不污染正式三档；`full` 档不支持 Canary 预留。`--with-canary` 与 `--canary-only` 的语义见 [构建五阶段](build.md) §2.3。
- **v 别名变体**：`--v-alias --file-suffix -valias` 生成独立变体，主线资产与摘要保持不变；变体在 `.tmp/valias/` 隔离构建，默认关闭。规则见 [格式规格](format.md) §4.5。
- **交叉工具分支**：`diff` 对比两个 DAT 的语义变化；`patch` 在基准 DAT 上叠加个人规则并输出派生 DAT；两者不回写正式输入链。
- **爬虫分支**：`crawl` 是发布流水线之外的按需热词工具，结果通过编辑器写入用户复制的 DAT，不参与月度正式构建。

### 2.3 本地构建与安装

```bash
git clone https://github.com/arbaleast/msp-dict.git
cd msp-dict

# 纯 Go 1.26 标准库实现，零第三方外部依赖
go build -o msp-dict ./cmd/msp-dict
# Windows:
go build -o msp-dict.exe ./cmd/msp-dict
```

使用 `./msp-dict <子命令>`（Windows 下为 `.\msp-dict.exe <子命令>`）执行构建、校验、合并、编辑与爬虫操作。

### 2.4 独立爬虫分支

爬虫独立于月度发布流水线：发布用正式词库来自 Rime 官方词典，爬虫用于按需补充网络热词、百科新词；全部抓取器与内置拼音映射基于 Go 标准库实现。它不会修改正式输入链，而是通过 `mschxudp.Editor` 改写用户准备好的目标 DAT。

```bash
# 目标 DAT 必须已存在且会被整体改写，先复制一份
cp .tmp/dist/msp_lite.dat .tmp/my_words.dat

# 抓取所有源并写入词库（拼音自动补全）
msp-dict crawl update --all --mspinyin .tmp/my_words.dat

# 只抓某几个源
msp-dict crawl update --sources wikipedia,moegirl --mspinyin .tmp/my_words.dat

# 常用参数
#   --limit N           每个数据源抓取数量（默认 100）
#   --unresolved FILE   未匹配拼音词条输出路径（默认 unresolved.txt）
# 代理可通过标准环境变量 HTTPS_PROXY / HTTP_PROXY 控制
```

目标 `.dat` 文件必须预先存在，否则 `msp-dict crawl update` 会报错退出。

```
Fetcher 抓取纯词条
  → internal/crawler/pinyin.go 补全拼音（逐词校验合法性）
      ├─ 成功 → 写成「词条<TAB>拼音」交给导入器
      │            └─ 缺拼音 / 非法拼音 → 计入 errors，不会写入词库
      └─ 失败 → 写入 unresolved.txt（不是静默丢弃）
  → mschxudp.Editor 载入目标 DAT → 导入 → 保存
```

- `unresolved.txt` 与目标词库同目录，每行一个词；补上拼音后可以手动加回。
- 导入结束会打印 `Imported / Skipped / Errors` 与错误原因分布。
- 采集输出同时生成 `<输出名>.meta.json`，记录各源贡献条数与 SHA-256。
- `update` 会**改写** `--mspinyin` 指定的 DAT 文件；操作前复制备份。

## 3. CLI 命令速查与权威入口

[稳定契约]

下表把 CLI 子命令映射到职责、主要产物与权威文档；参数以 [构建五阶段](build.md) §2 与对应阶段页为准，不在本页复制全量参数表。

| 子命令 | 职责 | 主要产物 | 权威文档 |
|---|---|---|---|
| `parse` | 解析并查看 DAT 内容 | 标准输出 | [格式规格](format.md) |
| `export` | 将 DAT 导出为文本/CSV/JSON | 导出文件 | [格式规格](format.md) |
| `import` | 从文本导入词条到 DAT | 更新的 DAT | [格式规格](format.md) |
| `convert` | 在 Rime 与 MSP 文本/DAT 之间转换 | 目标文件 | [格式规格](format.md) |
| `add` / `remove` | 单条增删 DAT 词条 | 更新的 DAT | [格式规格](format.md) |
| `stats` | 查看 DAT 统计 | 标准输出 | [格式规格](format.md) |
| `build` | 单档构建 `.dat`，可注入自定义 Canary 探针 | `.dat`、可选 manifest | [格式规格](format.md) §5.4、本文 §2.1 |
| `validate` | 校验容器结构与内容 | 退出码与报告 | [校验与 Canary](validate.md) |
| `check-canary` | 校验 Canary 探针与 manifest | 四维报告 | [校验与 Canary](validate.md) |
| `diff` | 对比两个 DAT 的语义差异 | 文本/JSON 报告 | [差异对比](diff.md) |
| `patch` | 按规则在基准 DAT 上叠加补丁 | 派生 DAT/报告 | [补丁规格](patch.md) |
| `download` | 拉取 33 个配置源到 `.cache/` | 源文件、`manifest.json` | [词源下载规格](download.md) |
| `merge` | 合并基础源、扩展源与可选 SCEL | `msp_full.txt`、元数据、统计 | [合并算法](merge/merge.md) |
| `build-releases` | 批量构建三档正式 DAT 与独立 Canary | DAT、`build_summary*.json`、manifest | [构建五阶段](build.md) |
| `update-readme` | 回读 DAT/摘要并刷新 README 锚点 | `README.md` | [构建五阶段](build.md) §4 |
| `gen-release-notes` | 生成 Release 正文 | `release_notes.md` | [发布与回写](release.md) |
| `make-scale-samples` | 生成五档规模样本 | `.tmp/scale_samples/` | [构建五阶段](build.md) §2.5 |
| `crawl` | 按需抓取网络热词并写入用户 DAT | 用户 DAT、`unresolved.txt`、meta | 本文 §2.4 |

### 3.1 关键参数消歧

- `--summary`：非空值按当前工作目录原样使用；仅空值才默认 `<output-dir>/build_summary.json`，不会与 `--output-dir` 自动拼接。详见 [构建五阶段](build.md) §4.1.3。
- `--freq-mode`：`b1` 为默认正式口径；`b2` 为默认关闭的实验通道；`rrf` 代码保留但评审结论不推荐启用，见 [B2 频次对齐实验](b2-ranking.md)。
- `--with-canary` / `--canary-only`：Canary 是独立产物；仅传 `--canary-only` 会跳过正式档，需要同时传 `--with-canary` 才产出 Canary。`full` 档不支持 Canary。
- `--file-suffix`：为空时主线文件名零变化；非空时追加到 DAT 文件名，用于 `-valias` 等变体隔离。

## 4. 跨阶段开发不变量与本地校验

[稳定契约]

### 4.1 输入、输出与文本词库

`msp_full.txt` 与 `build` / `import` 使用的文本词库按 TSV 处理，**拼音是必填项**：

```text
中国	zhongguo
北京	beijing
测试	ceshi
```

- 第一列：词条（纯中文，`build` 会再做清洗）；
- 第二列：拼音，只允许小写 `a-z` 与音节分隔符 `'`（`zhong'guo` 也合法）；
- 第三列（可选）：词频，仅影响排序，不写入 DAT 候选位；
- `msp_full.txt` 由合并阶段输出，固定为四列：`词\t拼音\t频次\t来源`。

缺拼音或拼音非法的行会按具体入口报错或计数拦截，不会产生空拼音记录；`import` 会把错误原因与样例列在汇总中：

```bash
msp-dict import <词库.dat> <文件.txt>
```

输出位置固定为：缓存 `.cache/`、构建/调试 `.tmp/`、正式 DAT `.tmp/dist/`；源码树不生成散落产物。

### 4.2 跨阶段契约索引

| 契约 | 权威页 | 本页保留的阅读要点 |
|---|---|---|
| 源清单、镜像、缓存 manifest | [下载规格](download.md) | 33 个配置源；缓存命中需 `Size > 0` 且 SHA-256 与清单一致 |
| 输入源、B1、A-safe | [合并输入源](merge/inputs.md)、[合并算法](merge/merge.md) | 基础源读音权威；B1 常量源统一降为 `1`；元数据 Schema 只在[输出契约](merge/outputs.md)维护 |
| 二进制布局、Profile、选词与配额 | [格式规格](format.md) | 字节级布局与档位唯一权威；本页不复制字节表 |
| 构建摘要、README/Release Notes 锚点 | [构建五阶段 §4](build.md#4-产物元数据-schema-与锚点契约) | `build_summary*.json` 与锚点契约在构建页集中维护 |
| `validate`、Canary 四维 | [校验与 Canary](validate.md) | 退出码 `0/2/3/4`；`[WINDOWS]` 恒为 `PENDING` |
| 发版与 CI 顺序 | [发布与回写](release.md) | tag 正则、资产来源与回写顺序由发布页维护 |

词频合并的要点保持不变：

- **词级最大词频**：同一词条的多个读音共享词级最大词频；仅含词频无拼音的行参与统计后在写盘前剔除。
- **恒定词频降级（B1）**：`rime-ice_tencent.txt`、`rime-ice_ext.txt`、`rime-frost_luna_pinyin.txt` 统一降为 `1`。
- **基础源读音权威（A-safe）**：以 `Freq >= 1` 且有合法拼音的基础词条为权威，拦截扩展源冲突读音并计入 `merge_stats.dropped_ext_bad_reading`，同时保护纯词频词条与 OOV 词条。

> `msp_full.meta.json` 完整字段表见 [输出与元数据契约](merge/outputs.md#5-msp_fullmetajson-完整-schema)；`build_summary*.json` 与 `*_canary.json` 完整 Schema 见 [构建五阶段](build.md) §4。

### 4.3 本地校验入口

```bash
go build -o msp-dict ./cmd/msp-dict
go test ./...
go test -race ./...
GOOS=windows GOARCH=amd64 go build ./...
bash scripts/verify.sh
```

`scripts/verify.sh` 是统一门禁：单测与构建、工作流 YAML 严格校验、文档离线断链检查；需要静态检查时可另行运行 `go vet ./...`。

本地全链路命令与 CI 对照表见[构建五阶段 §5](build.md#5-本地-15-全链路-runbook-与-ci-映射)。

## 5. 代码模块地图

[当前实现]

### 5.1 模块职责

| 目录 / 文件 | 职责 | 关键入口或产物 |
|---|---|---|
| `cmd/msp-dict/` | 统一 CLI 入口与测试 | `main.go`、`commands_pipeline.go`、`commands_dat.go`、`commands_dict.go` |
| `internal/format/` | `mschxudp` 规范常量、UTF-16LE 与拼音校验 | 格式唯一事实来源与测试 |
| `internal/profile/` | `lite` / `standard` / `full` 三档策略 | `profile.go`、`profile_test.go` |
| `internal/mschxudp/` | 解析器、构建器、编辑器、校验器、Canary、导入导出与转换 | `parser.go`、`builder.go`、`validator.go`、`canary.go` |
| `internal/pipeline/` | 下载器、合并器、发布构建、规模样本、README/Release Notes 生成 | `download.go`、`merge.go`、`releases.go`、`readme.go`、`releasenotes.go` |
| `internal/crawler/` | SCEL 解析、拼音映射、HTTP 抓取器与调度 | 独立爬虫子系统 |
| `scripts/` | 本地门禁与辅助脚本 | `verify.sh`、`check_docs.go`、`check_yaml.go`、`install-hooks.sh` |
| `.github/workflows/` | 月度发布与双平台测试 | `monthly-build.yml`、`test.yml` |
| `docs/` | Hugo 站点源、正式规格与 Release Notes 模板 | `docs/content/`、`docs/templates/` |
| `testdata/` | Windows 样本与测试二进制夹具 | 离线解析/校验夹具 |

### 5.2 文档与构建目录

```text
msp-dict/
├── cmd/msp-dict/
├── internal/
│   ├── format/
│   ├── profile/
│   ├── mschxudp/
│   ├── pipeline/
│   └── crawler/
├── testdata/
├── scripts/
├── .github/workflows/
│   ├── monthly-build.yml
│   └── test.yml
├── docs/
│   ├── hugo.yml
│   ├── content/docs/
│   │   ├── guide/            # quickstart / custom-patch / recovery
│   │   ├── dev/              # 单页规格 + merge/ Branch Bundle
│   │   └── archive/          # issue3-diagnosis（只读）
│   └── templates/release-notes-template.md
├── AGENTS.md
├── go.mod
├── README.md
└── CHANGELOG.md
```

`docs/content/docs/dev/` 除本页外包含 `b2-ranking`、`build`、`decisions`、`diff`、`download`、`format`、`patch`、`release`、`validate`、`writing-guide` 单页，以及 `merge/` Branch Bundle（`_index`、`rules`、`sources`、`validation`）。

## 6. 附录：历史性能快照

[实验性]

下表是编辑器批量导入的历史快照，**不是当前基线**：旧实现基线为 commit `00aa6a0`（2026-05-27），数据由原文档迁入（文档快照 commit `a11e0d7`，2026-12-11），复现取证记录见 [Issue #3 诊断报告](../archive/issue3-diagnosis.md)。当前实现路径在 `internal/mschxudp/editor.go`；复测必须基于当前 commit 重新采集。

| 规模 | 旧实现（00aa6a0） | 新实现（导入） | 新实现（导入 + 保存） |
|---:|---:|---:|---:|
| 1,000 | 0.011 s | — | — |
| 2,000 | 0.035 s | — | — |
| 4,000 | 0.126 s | — | — |
| 8,000 | 0.497 s | — | — |
| 10,000 | 外推 ≈ 0.8 s | 0.026 s | 0.084 s |
| 100,000 | 外推 ≈ 78 s | 0.255 s | 0.870 s |
| 200,000 | 外推 ≈ 310 s | 0.552 s | 1.858 s |
| 300,000 | 外推 ≈ 700 s | 0.855 s | 2.842 s |

口径：同一台机器，`BatchImporter.import_txt`，仅导入不保存的列与旧实现同口径；“新实现（导入 + 保存）”另含写盘耗时。外推按 O(N²) 从 8,000 条旧实现 0.497 s 计算；原记录未保留统一采集日期，因此本表只用于回溯改善方向。
