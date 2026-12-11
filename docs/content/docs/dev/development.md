---
title: "开发与构建指南"
linkTitle: "开发指南"
weight: 10
description: "构建、测试、爬虫与目录结构：本地开发入口"
---

面向需要自己构建词库、改代码或跑爬虫的人。只想用词库的话，看
[README](https://github.com/arbaleast/msp-dict/blob/main/README.md) 就够了。

## 构建与安装

```bash
git clone https://github.com/arbaleast/msp-dict.git
cd msp-dict

# 纯 Go 1.26 标准库实现，零第三方外部依赖
go build -o msp-dict ./cmd/msp-dict
# Windows:
go build -o msp-dict.exe ./cmd/msp-dict
```

使用 `./msp-dict <子命令>`（Windows 下为 `.\msp-dict.exe <子命令>`）执行所有构建、校验、合并与爬虫操作。

## 完整构建流程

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

# 测试（CI 使用同一命令，ubuntu + windows 矩阵）
go test ./...
```

`msp-dict update-readme` 会回读 `msp_*.dat`（仓库根或 `.tmp/dist/`，同名按 mtime 取最新），
按文件里真实存在的词条数刷新 README：

1. 优先解析 DAT；没有任何 DAT 可解析时才回退 `build_summary.json`；
2. 最新文件损坏或解析结果不可信时直接失败退出、不写 README，也不退回旧副本；
3. 脚本幂等，CI 每次构建后执行，本地也可手动跑。

宁可不更新，也不把 0 条或摘要自述的数字发布出去。

**产物落点**：词源缓存 → `.cache/`；构建/调试产物 → `.tmp/`（DAT 在 `.tmp/dist/`）。
仓库根与源码树不生成散落文件；`.cache/` 与 `.tmp/` 均已在 `.gitignore` 中。

## 命令参数速查

<details>
<summary><b>msp-dict download</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录 |
| `--force` | 关 | 已存在也重新下载 |
| `--retries` | `3` | 单个文件的下载重试次数（每轮轮换镜像） |
| `--strict-ext` | 关 | 扩展源失败也视为失败（默认只告警） |

基础源缺失一律失败；扩展源缺失默认只告警（第三方站点波动不该瘫痪整个构建），
需要严格时加 `--strict-ext`。每个源支持 jsDelivr / Fastly / GitHub Raw 三镜像回退。

</details>

<details>
<summary><b>msp-dict merge</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录（不存在直接报错） |
| `--output` | `.tmp` | 输出目录，生成 `msp_full.txt` / `msp_full.meta.json` |
| `--changelog` | `CHANGELOG.md` | 合并统计输出路径（CI 中传 `.tmp/merge_changelog.md` 以隔离根 `CHANGELOG.md`） |
| `--no-extended` | 关 | 不合并扩展源 |
| `--strict-ext` | 关 | 扩展源缺失时直接失败 |

</details>

<details>
<summary><b>msp-dict build-releases</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的文本词库 |
| `--output-dir` | `.tmp/dist` | 产物目录（仓库根不落产物） |
| `--profiles` | `lite,standard,full` | 要构建的档位 |
| `--summary` | `build_summary.json` | 构建摘要文件名（相对 `--output-dir`） |
| `--timestamp` | `0`（用当前时间） | 固定时间戳以获得可复现产物 |
| `--with-canary` | 关 | 额外生成 `<profile>_canary.dat` + `.json` |
| `--canary-only` | 关 | 只生成 Canary（必须配合 `--with-canary`） |
| `--no-validate` | 关 | 跳过构建后校验 |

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

## 文本词库格式

`msp_full.txt` 与导入用的 TXT 都是 **TSV**，**拼音是必填项**：

```text
中国	zhongguo
北京	beijing
测试	ceshi
```

- 第一列：词条（纯中文）；
- 第二列：拼音，**只允许小写 `a-z` 与音节分隔符 `'`**（`zhong'guo` 也合法）；
- 第三列（可选）：词频，仅影响排序，不写入 DAT 的候选序号。

> ⚠️ 缺拼音的行会被**拦截并计入 `errors`**（不是静默跳过），也不会产生空拼音记录。
> 用 `msp-dict import <词库.dat> <文件.txt>` 导入后，
> 输出会列出每类错误的原因与样例。

## 爬虫

爬虫是**独立于发布流水线**的辅助工具：发布用的正式词库来自 Rime 官方词典，
爬虫用于按需补充网络热词、百科新词。全部抓取器与内置拼音映射均基于 Go 标准库实现，无需安装额外依赖。

### 用法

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

### 工作原理与产出

```
Fetcher 抓取纯词条
  → internal/crawler/pinyin.go 补全拼音（逐词校验合法性）
      ├─ 成功 → 写成「词条<TAB>拼音」交给导入器
      │            └─ 缺拼音 / 非法拼音 → 计入 errors，不会写入词库
      └─ 失败 → 写入 unresolved.txt（不是静默丢弃）
  → mschxudp.Editor 载入目标 DAT → 导入 → 保存
```

- `unresolved.txt` 与目标词库同目录，每行一个词；补上拼音后可以手动加回；
- 导入结束会打印 `Imported / Skipped / Errors` 与错误原因分布；
- 采集输出同时生成 `<输出名>.meta.json`，记录各源贡献条数与 SHA-256。

> ⚠️ `update` 会**改写** `--mspinyin` 指定的 DAT 文件。建议先复制一份备份再操作。

## 编辑器批量导入性能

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

## 格式规范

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
| `+0x06` | 候选序号 | 同一拼音下第几个候选，1–9 |
| `+0x07` | 固定值 | `0x06` |
| `+0x08` | 保留 | `0` |
| `+0x0C` | 记录时间戳 | 2000-01-01 起的秒数（**不是词频**） |
| `+0x10` | 拼音 | UTF-16LE，`a-z` 与 `'`，≤32 单元，`0x0000` 结尾 |
| 词区 | 词条 | UTF-16LE，1–64 单元，`0x0000` 结尾 |

- 拼音只允许小写 `a-z` 与音节分隔符 `'`，最多 32 个 UTF-16 单元；
- 词条最多 64 个 UTF-16 单元；
- 候选序号是「同一拼音下的第几个候选」，从 1 起、最多 9，**不是词频**；
- 头部 `0x28–0x3F` 与记录 `+0x08–+0x0B` 是保留字节，必须为 0（校验器会拦）。

字段常量集中在 `internal/format/spec.go`，是唯一事实来源；改格式必须同步
`internal/mschxudp/parser.go`、`internal/mschxudp/validator.go` 与测试。

## 词频合并与数据溯源（摘要）

词频合并清洗、B1/A-safe 的权威定义在 **[docs/content/docs/specs/merge.md](../specs/merge.md)**；`mschxudp` 字节布局与 Profile 参数在 **[docs/content/docs/specs/format.md](../specs/format.md)**；五阶段总览、元数据 Schema 与 Runbook 在 [BUILD.md](build.md)。改 `internal/pipeline/` 先读 MERGE.md，改 `internal/profile/` 或编解码先读 FORMAT.md：

- **词级最大词频**：同一词条的多个读音共享词级最大词频，仅含词频无拼音的行（如 `rime-ice_tencent.txt`）参与热度与 Bigram 统计后在写盘前剔除（`WritableMinFreq = 1`）。
- **恒定词频降级（B1）**：`rime-ice_tencent.txt`、`rime-ice_ext.txt`、`rime-frost_luna_pinyin.txt` 统一降为 `1`，避免压过真实语料（修改常量源需同步更新 `internal/pipeline/merge_test.go`）。
- **基础源读音权威（A-safe）**：仅以 `Freq >= 1` 且有合法拼音的基础词条为权威，拦截扩展源冲突读音（计入 `merge_stats.dropped_ext_bad_reading`），同时保护纯词频词条与 OOV 词条。
- **元数据溯源**：`.cache/manifest.json` 记录本次新下载文件的 `url`/`sha256`/`size` 与全局 `updated_at`（已存在且非空文件跳过下载且不写入 manifest）；`msp_full.meta.json`、`build_summary*.json` 与 `*_canary.json` 完整 Schema 见 [BUILD.md 第 4 节](build.md#4-产物元数据-schema-与锚点契约)。

## 自动更新流程

GitHub Actions **每月 1 日 04:17 UTC（北京时间 12:17）跑一次**，单条 cron（为兼容历史 Actions URL，工作流文件沿用 `.github/workflows/biweekly-build.yml` 命名）；手动触发 `workflow_dispatch` 时默认 `dry_run: true`。详细阶段与本地 Runbook 见 [BUILD.md 第 5 节](build.md#5-本地-15-全链路-runbook-与-ci-映射)：

```text
msp-dict download（33 个词源：31 必选基础源 + 2 扩展源，约 140MB；三镜像回退）
  → msp-dict merge --changelog .tmp/merge_changelog.md（隔离根 CHANGELOG.md，产出 msp_full.meta.json）
  → msp-dict build-releases 构建 lite / standard / full
  → msp-dict validate "$f" 逐文件校验（CI 不带 --strict；--strict 为本地可选）
  → msp-dict build-releases --with-canary --canary-only → check-canary 校验
  → 上传三档 DAT + canary + build_summary*.json + msp_full.meta.json 至 Actions Artifact
  → （仅非 dry_run）update-readme → 提交推送 → gen-release-notes → 发布 Release（SHA256SUMS + 3 DAT）
  → 仅按 ^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}$ 淘汰第 4 个及更早的周期 Release（豁免 SemVer）
```

正式产物与 Canary 产物完全隔离：Canary 只生成 `msp_lite_canary.dat`，不会污染三档词库。

## 项目结构

```
msp-dict/
├── .github/workflows/
│   ├── biweekly-build.yml     # 每月 1 日构建、校验、发布（dry_run 守卫 + Canary 检查 + 周期 Tag 滚动清理）
│   └── test.yml               # ubuntu + windows 测试矩阵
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
│   ├── verify.sh              # 本地/钩子统一校验（go test -buildvcs=false -v ./... + go build；可手动补 go vet 与 -race）
│   ├── install-hooks.sh       # 安装 pre-push 钩子，强制跑 verify.sh
│   └── gen_report.py          # 生成单页 HTML 验收报告到 .dsh-reports/
├── docs/                      # 根目录只放总纲与运维手册
│   ├── DEVELOPMENT.md         # 本文件
│   ├── BUILD.md               # 词库构建五阶段流水线规格与手册（已实现）
│   ├── RECOVERY.md            # 卡死恢复流程
│   ├── specs/                 # 核心硬规格（协议/契约/验收矩阵）
│   │   ├── FORMAT.md          # mschxudp 二进制格式与 Profile 契约（AC-F01~F21）
│   │   ├── MERGE.md           # 阶段 2 清洗合并规格（AC-M01~M19）
│   │   ├── DIFF.md            # msp-dict diff 语义对比规格与手册
│   │   ├── PATCH.md           # msp-dict patch 定制补丁规格与手册
│   │   └── CANARY_TESTING.md  # 探针测试指南
│   ├── templates/
│   │   └── release-notes-template.md  # Release 正文模板（CI 消费）
│   └── archive/
│       └── ISSUE3_DIAGNOSIS.md        # 历史排障归档（只读）
├── AGENTS.md                  # Agent 入口（规则正文在 .trellis/spec/）
├── go.mod                     # Go 1.26 模块定义（零第三方外部依赖）
├── LICENSE                    # MIT
└── README.md
```

## 相关文档

- [词库构建五阶段流水线规格（状态：已实现）](build.md)
- [mschxudp 二进制格式与 Profile 契约（状态：已实现；验收 AC-F01~F21）](../specs/format.md)
- [阶段 2 清洗合并规格（状态：已实现；验收 AC-M01~M19）](../specs/merge.md)
- [msp-dict diff 语义对比规格（状态：已实现）](../specs/diff.md)
- [msp-dict patch 定制补丁规格（状态：已实现）](../specs/patch.md)
- [卡死恢复流程](../guide/recovery.md)
- [Canary 探针测试](canary-testing.md)
- [Issue #3 诊断报告](../archive/issue3-diagnosis.md)
