---
title: "开发与构建指南"
linkTitle: "开发指南"
weight: 10
description: "构建、测试、爬虫与目录结构：本地开发入口"
---

面向需要自己构建词库、改代码或跑爬虫的人。只想用词库的话，看
[README](https://github.com/arbaleast/msp-dict/blob/main/README.md) 就够了。本文先给出代码与产物的数据流，再逐项展开命令与结构。

```mermaid
flowchart LR
  A[上游词源] --> C[internal/pipeline<br/>download / merge / build]
  G[internal/crawler<br/>可选热词] --> C
  B[cmd/msp-dict CLI] --> C
  C --> D[internal/mschxudp<br/>解析 / 构建 / 校验]
  F[internal/format + internal/profile<br/>契约与档位] --> C
  F --> D
  D --> E[.tmp/dist/*.dat]
```

## 1. 构建与安装

```bash
git clone https://github.com/arbaleast/msp-dict.git
cd msp-dict

# 纯 Go 1.26 标准库实现，零第三方外部依赖
go build -o msp-dict ./cmd/msp-dict
# Windows:
go build -o msp-dict.exe ./cmd/msp-dict
```

使用 `./msp-dict <子命令>`（Windows 下为 `.\msp-dict.exe <子命令>`）执行所有构建、校验、合并与爬虫操作。

## 2. 完整构建流程

```bash
# 0) 下载源词库到 .cache/（.cache/ 不入库，新克隆必须先跑一次，约 140MB）
msp-dict download

# 1) 合并 -> .tmp/msp_full.txt + .tmp/msp_full.meta.json（缺失基础源文件会直接报错）
msp-dict merge --changelog .tmp/merge_changelog.md

# 2) 三档构建（产物默认 .tmp/dist/，含 build_summary.json）
msp-dict build-releases

# 3) 校验
msp-dict validate .tmp/dist/msp_lite.dat

# 可选：梯度测试包（默认 .tmp/scale_samples/，用于压测构建/解析/校验，观察耗时与内存）
msp-dict make-scale-samples

# 测试（CI 的 windows-latest 跑这条；ubuntu-latest 改跑 bash scripts/verify.sh，已内含同一单测）
go test ./...
```

`msp-dict update-readme` 会回读 `msp_*.dat`（仓库根或 `.tmp/dist/`，同名按 mtime 取最新），
按文件里真实存在的词条数刷新 README：

1. 优先解析 DAT。没有任何 DAT 可解析时才回退 `build_summary.json`。
2. 最新文件损坏或解析结果不可信时直接失败退出，不写 README，也不退回旧副本。
3. 脚本幂等，CI 每次构建后执行，本地也可手动跑。

> [!IMPORTANT]
> 宁可不更新，也不把 0 条或摘要自述的数字发布出去。

**产物落点**：词源缓存 → `.cache/`；构建/调试产物 → `.tmp/`（DAT 在 `.tmp/dist/`）。仓库根与源码树不生成散落文件，两类目录均已在 `.gitignore` 中。

## 3. 命令参数速查

<details>
<summary><b>msp-dict download</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录 |
| `--force` | 关 | 已存在也重新下载 |
| `--retries` | `3` | 单个文件的下载重试次数（每轮轮换镜像） |
| `--strict-ext` | 关 | 扩展源失败也视为失败（默认只告警） |
| `--timeout` | `5m` | 单请求总超时 |
| `--idle-timeout` | `30s` | 响应体读取空闲超时 |
| `--concurrency` | `4` | 进程内下载并发度（`<=0` 非法） |

> [!NOTE]-
> 基础源缺失一律失败。扩展源缺失默认只告警，因为第三方站点波动不该瘫痪整个构建，需要严格时加 `--strict-ext`。每个源支持 jsDelivr / Fastly / GitHub Raw 三镜像回退。

</details>

<details>
<summary><b>msp-dict merge</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录（不存在直接报错） |
| `--output` | `.tmp` | 输出目录，生成 `msp_full.txt` / `msp_full.meta.json` |
| `--changelog` | `.tmp/merge_changelog.md` | 合并统计输出路径（默认落 `.tmp/`，不覆盖仓库根 `CHANGELOG.md`） |
| `--no-extended` | 关 | 不合并扩展源 |
| `--strict-ext` | 关 | 扩展源缺失或解析失败时直接失败 |
| `--freq-mode` | `b1` | 词频口径：`b1` 正式产线、`b2` 跨源对齐实验通道（默认关闭）、`rrf` 代码保留但不推荐启用 |

</details>

<details>
<summary><b>msp-dict build-releases</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的文本词库 |
| `--output-dir` | `.tmp/dist` | 产物目录（仓库根不落产物） |
| `--profiles` | `lite,standard,full` | 要构建的档位 |
| `--summary` | 空（默认 `<output-dir>/build_summary.json`） | 构建摘要路径；非空值按给定路径原样使用 |
| `--timestamp` | `0`（用当前时间） | 固定时间戳以获得可复现产物 |
| `--with-canary` | 关 | 额外生成 `<profile>_canary.dat` + `.json` |
| `--canary-only` | 关 | 只生成 Canary（必须配合 `--with-canary`） |
| `--no-validate` | 关 | 跳过构建后校验 |
| `--v-alias` | 关 | 为 `ju/qu/xu/yu` 词派生 `jv/qv/xv/yv` 别名（默认关闭） |
| `--file-suffix` | 空 | 产物文件名后缀（如 `-valias` 用于变体双轨，主线留空） |

> 如需自定义探针拼音与词条（`--canary-pinyin` / `--canary-word`），请使用 `msp-dict build` 子命令。

</details>

<details>
<summary><b>msp-dict make-scale-samples</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的文本词库 |
| `--output-dir` | `.tmp/scale_samples` | 梯度样本输出目录 |

默认生成 `[10000, 50000, 200000, 500000, 1000000]` 五档规模样本。

</details>

## 4. 文本词库格式

`msp_full.txt` 与导入用的 TXT 都是 **TSV**，**拼音是必填项**：

```text
中国	zhongguo
北京	beijing
测试	ceshi
```

- 第一列：词条（纯中文）；
- 第二列：拼音，**只允许小写 `a-z` 与音节分隔符 `'`**（`zhong'guo` 也合法）；
- 第三列（可选）：词频，仅影响排序，不写入 DAT 的候选序号。

> [!WARNING]
> 缺拼音的行会被**拦截并计入 `errors`**（不是静默跳过），也不会产生空拼音记录。

用 `msp-dict import` 导入后，输出会列出每类错误的原因与样例：

```bash
msp-dict import <词库.dat> <文件.txt>
```

## 5. 爬虫

爬虫是**独立于发布流水线**的辅助工具：发布用的正式词库来自 Rime 官方词典，
爬虫用于按需补充网络热词、百科新词。全部抓取器与内置拼音映射均基于 Go 标准库实现，无需安装额外依赖。

### 5.1 用法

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

目标 `.dat` 文件必须预先存在（先 `build-releases` 一份或复制现有产物），否则 `msp-dict crawl update` 会报错退出。

### 5.2 工作原理与产出

```
Fetcher 抓取纯词条
  → internal/crawler/pinyin.go 补全拼音（逐词校验合法性）
      ├─ 成功 → 写成「词条<TAB>拼音」交给导入器
      │            └─ 缺拼音 / 非法拼音 → 计入 errors，不会写入词库
      └─ 失败 → 写入 unresolved.txt（不是静默丢弃）
  → mschxudp.Editor 载入目标 DAT → 导入 → 保存
```

- `unresolved.txt` 与目标词库同目录，每行一个词。补上拼音后可以手动加回。
- 导入结束会打印 `Imported / Skipped / Errors` 与错误原因分布。
- 采集输出同时生成 `<输出名>.meta.json`，记录各源贡献条数与 SHA-256。

> [!WARNING]
> `update` 会**改写** `--mspinyin` 指定的 DAT 文件。建议先复制一份备份再操作。

## 6. 编辑器批量导入性能

旧实现按条线性扫描「待添加列表」，批量导入是 O(N²)。改为
`text -> index` 哈希索引（`internal/mschxudp/editor.go`）后单条 O(1)，并在解析
后重建索引，保证索引与底层列表一致。

实测（同一台机器、`BatchImporter.import_txt`，仅导入不保存）：

| 规模 | 旧实现（00aa6a0） | 新实现（导入） | 新实现（导入 + 保存） |
|---:|---:|---:|---:|
| 1,000 | 0.011 s | — | — |
| 2,000 | 0.035 s | — | — |
| 4,000 | 0.126 s | — | — |
| 8,000 | 0.497 s | — | — |
| 10,000 | 外推 ≈ 0.8 s | 0.026 s | 0.084 s |
| 100,000 | 外推 ≈ 78 s | 0.255 s | 0.870 s |
| 200,000 | 外推 ≈ 310 s | **0.552 s** | 1.858 s |
| 300,000 | 外推 ≈ 700 s | **0.855 s** | 2.842 s |

外推按 O(N²) 从 8,000 条的 0.497 s 计算；新实现 20 万条导入 0.55 s、含保存 1.86 s。
复现方法与原始取证记录见 [Issue #3 诊断报告](../archive/issue3-diagnosis.md)。

## 7. 格式规范

词库文件是微软拼音的 `mschxudp` 容器：

```
Header: 64 字节（mschxudp + 版本 + 偏移表位置 + 词条数 + 时间戳）
词条偏移表: 4 字节 × 词条数
```

记录区逐条布局（偏移相对记录起点）：

| 偏移 | 字段 | 取值 |
|---|---|---|
| `+0x00` | magic | `0x00100010` |
| `+0x04` | `hanzi_offset` | `18 + 拼音 UTF-16LE 字节数` |
| `+0x06` | 候选序号 | 同一拼音下第几个候选，1～9 |
| `+0x07` | 固定值 | `0x06` |
| `+0x08` | 保留 | `0` |
| `+0x0C` | 记录时间戳 | 2000-01-01 起的秒数（**不是词频**） |
| `+0x10` | 拼音 | UTF-16LE，`a-z` 与 `'`，≤32 单元，`0x0000` 结尾 |
| 词区 | 词条 | UTF-16LE，1～64 单元，`0x0000` 结尾 |

- 拼音只允许小写 `a-z` 与音节分隔符 `'`，最多 32 个 UTF-16 单元；
- 词条最多 64 个 UTF-16 单元；
- 候选序号是「同一拼音下的第几个候选」，从 1 起、最多 9，**不是词频**；
- 头部 `0x28～0x3F` 与记录 `+0x08～+0x0B` 是保留字节，必须为 0（校验器会拦）。

字段常量集中在 `internal/format/spec.go`，是唯一事实来源；改格式必须同步
`internal/mschxudp/parser.go`、`internal/mschxudp/validator.go` 与测试。

## 8. 词频合并与数据溯源（摘要）

词频合并清洗、B1/A-safe 的权威定义在[合并与排序规则](merge/_index.md)，`mschxudp` 字节布局与 Profile 参数在[二进制格式规格](format.md)，五阶段总览、元数据 Schema 与 Runbook 在[构建五阶段](build.md)。改 `internal/pipeline/` 先读[合并与排序规则](merge/_index.md)，改 `internal/profile/` 或编解码先读[二进制格式规格](format.md)：

- **词级最大词频**：同一词条的多个读音共享词级最大词频，仅含词频无拼音的行（如 `rime-ice_tencent.txt`）参与热度与 Bigram 统计后在写盘前剔除（`WritableMinFreq = 1`）。
- **恒定词频降级（B1）**：`rime-ice_tencent.txt`、`rime-ice_ext.txt`、`rime-frost_luna_pinyin.txt` 统一降为 `1`，避免压过真实语料（修改常量源需同步更新 `internal/pipeline/merge_test.go`）。
- **基础源读音权威（A-safe）**：仅以 `Freq >= 1` 且有合法拼音的基础词条为权威，拦截扩展源冲突读音（计入 `merge_stats.dropped_ext_bad_reading`），同时保护纯词频词条与 OOV 词条。
- **元数据溯源**：`.cache/manifest.json` 记录本次新下载文件的 `url`、`sha256`、`size` 与全局 `updated_at`。已存在且非空的文件跳过下载且不写入 manifest。`msp_full.meta.json` 完整字段表见 [合并规格：规则与输出](merge/rules.md#10-msp_fullmetajson-完整-schema)；`build_summary*.json` 与 `*_canary.json` 完整 Schema 见 [构建五阶段](build.md#4-产物元数据-schema-与锚点契约)。

## 9. 自动更新流程

词库由 GitHub Actions 每月定时构建并发布，手动触发默认空跑。工作流清单、双轨发布各阶段、资产规范与故障排查见 [CI 与自动化发布流水线](release.md#7-操作手册与排障)，本地逐命令 Runbook 见 [构建五阶段第 5 节](build.md#5-本地-15-全链路-runbook-与-ci-映射)。

## 10. 项目结构

```
msp-dict/
├── .github/workflows/
│   ├── monthly-build.yml     # 每月 1 日构建、校验、发布（dry_run 守卫 + Canary 检查 + 周期 Tag 滚动清理）
│   └── test.yml               # ubuntu 跑 verify.sh（CI 严格）；windows 跑 go test + 冒烟
├── .cache/                    # 持久缓存：词源 / manifest.json（gitignore，不随 .tmp 清理）
├── .tmp/                      # 本地构建与调试产物：msp_full.txt、dist/、scale_samples/（gitignore）
├── cmd/msp-dict/              # 统一 CLI 入口与测试
├── internal/                  # 纯 Go 1.26 标准库核心包
│   ├── format/                # mschxudp 规范常量、UTF-16LE 与拼音校验（唯一事实来源）
│   ├── profile/               # lite / standard / full 三档策略
│   ├── mschxudp/              # 解析器、构建器、编辑器、校验器、Canary、导入导出与转换
│   ├── pipeline/              # 下载器、合并器、发布构建、规模样本、README/Release Notes 生成
│   └── crawler/               # SCEL 解析、拼音映射、HTTP 抓取器与调度
├── testdata/                  # 真实 Windows 样本与测试二进制夹具
├── scripts/                   # 本地门禁与辅助脚本
│   ├── verify.sh              # 统一门禁：go test/build + 工作流 YAML 校验 + 文档离线断链检查
│   ├── check_docs.go          # 纯 Go 标准库文档链接/锚点/README 标记离线检查（go run 调用，build ignore）
│   ├── check_yaml.go          # 无解析器时的降级 YAML 最小结构检查（build ignore）
│   └── install-hooks.sh       # 安装 pre-push 钩子，强制跑 verify.sh
├── docs/                      # Hugo 站点源（Hugo v0.172.0，构建产物在 docs/public/）
│   ├── hugo.yml               # 站点配置（含 OINK 主题模块导入）
│   ├── content/
│   │   ├── _index.md          # 站点首页
│   │   └── docs/              # 「文档」分区，下分三组
│   │       ├── _index.md      # 文档总览
│   │       ├── guide/         # quickstart / custom-patch / recovery
│   │       ├── dev/           # development（本文件）/ build / download / merge / validate / release / format / diff / patch / b2-ranking / writing-guide / decisions（平铺 12 篇）
│   │       └── archive/       # issue3-diagnosis（历史排障，只读）
│   └── templates/
│       └── release-notes-template.md  # Release 正文模板（CI 消费）
├── AGENTS.md                  # Agent 入口（规则正文在 .trellis/spec/）
├── go.mod                     # Go 1.26 模块定义（零第三方外部依赖）
├── LICENSE                    # MIT
└── README.md
```

## 11. 相关文档

- [词库构建五阶段流水线规格（状态：已实现）](build.md)
- [mschxudp 二进制格式与 Profile 契约（状态：已实现；验收 AC-F01～F23）](format.md)
- [阶段 2 清洗合并规格（状态：已实现；验收 AC-M01～M23）](merge/_index.md)
- [msp-dict diff 语义对比规格（状态：已实现）](diff.md)
- [msp-dict patch 定制补丁规格（状态：已实现）](patch.md)
- [卡死恢复流程](../guide/recovery.md)
- [Canary 探针测试](validate.md#7-操作手册与排障)
- [CI 与自动化发布流水线](release.md#7-操作手册与排障)
- [Issue #3 诊断报告](../archive/issue3-diagnosis.md)
