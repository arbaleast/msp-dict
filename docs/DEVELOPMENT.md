# 开发与构建指南

面向需要自己构建词库、改代码或跑爬虫的人。只想用词库的话，看
[README](../README.md) 就够了。

## 安装

```bash
git clone https://github.com/arbaleast/msp-dict.git
cd msp-dict

# 核心链路（src/）只用标准库；requests 是唯一的基础依赖
pip install -e ".[test]"          # 日常开发 + 跑测试
go build -o msp-dict ./cmd/msp-dict
```

使用 `./msp-dict <子命令>` 执行所有构建、校验、合并与爬虫操作。

| 依赖组 | 内容 | 用途 |
|---|---|---|
| （基础） | `requests>=2.28` | 下载器 |
| `test` | `pytest>=7.0` | 跑测试 |
| `crawler` | `python-dotenv>=1.0`、`pypinyin>=0.49` | 爬虫补拼音、读 `.env` |

## 完整构建流程

```bash
# 0) 下载源词库到 .cache/（.cache/ 不入库，新克隆必须先跑一次，约 140MB）
msp-dict download

# 1) 合并 -> .tmp/msp_full.txt + 根目录 CHANGELOG.md（缺失源文件会直接报错，不再静默产出残缺词库）
msp-dict merge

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

## 脚本参数速查

<details>
<summary><b>scripts/download_frost.py</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--cache` | `./.cache` | 缓存目录 |
| `--force` | 关 | 已存在也重新下载 |
| `--retries` | `3` | 单个文件的下载重试次数（每轮轮换镜像） |
| `--no-extended` | 关 | 不下载扩展源（萌娘/维基） |
| `--extended-only` | 关 | 只下载扩展源 |
| `--strict-ext` | 关 | 扩展源失败也视为失败（默认只告警） |

基础源缺失一律失败；扩展源缺失默认只告警（第三方站点波动不该瘫痪整个构建），
需要严格时加 `--strict-ext`。每个源支持 jsDelivr / Fastly / GitHub Raw 三镜像回退。

</details>

<details>
<summary><b>scripts/merge.py</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--cache` | `./.cache` | 缓存目录（不存在直接报错） |
| `--output` | `./.tmp` | 输出目录，生成 `msp_full.txt` / `msp_full.meta.json` |
| `--changelog` | `./CHANGELOG.md` | CHANGELOG 输出路径（保留写仓库根） |
| `--emit-freq-tiers` | 关 | 额外输出旧的 `msp_freq*.txt`（仅调试用） |
| `--no-extended` | 关 | 不合并扩展源 |
| `--strict-ext` | 关 | 扩展源缺失时直接失败 |

</details>

<details>
<summary><b>scripts/build_releases.py</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的文本词库 |
| `--output-dir` | `.tmp/dist` | 产物目录（仓库根不落产物） |
| `--profiles` | `lite,standard,full` | 要构建的档位 |
| `--timestamp` | `0`（用当前时间） | 固定时间戳以获得可复现产物 |
| `--summary` | `build_summary.json` | 构建摘要文件名（相对 `--output-dir`） |
| `--with-canary` | 关 | 额外生成 `<profile>_canary.dat` + `.json` |
| `--canary-only` | 关 | 只生成 Canary（必须配合 `--with-canary`） |
| `--canary-pinyin` / `--canary-word` | 默认探针 | 成对使用、可重复 |

</details>

<details>
<summary><b>scripts/make_scale_samples.py</b></summary>

| 参数 | 默认 | 说明 |
|---|---|---|
| `--input` | `.tmp/msp_full.txt` | 合并后的文本词库 |
| `--output-dir` | `.tmp/scale_samples` | 梯度样本输出目录 |
| `--sizes` | `10000,30000,50000,100000` | 各档条数 |
| `--timestamp` | `0` | 固定时间戳 |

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
爬虫用于按需补充网络热词、百科新词。

### 依赖

```bash
pip install -e ".[crawler]"
```

| 包 | 用途 | 缺失后果 |
|---|---|---|
| `pypinyin` | 给采集到的纯词条补全拼音 | 采集结果无法写入 DAT，全部进 `unresolved.txt` |
| `python-dotenv` | 读取 `.env` 里的 `SOGOU_COOKIE` | 只有搜狗细胞词库下载器不可用，其余源照常 |

> `python-dotenv` 是**可选依赖**：`crawler/fetchers/__init__.py` 用惰性加载，
> 没装它时基础命令（`--help`、非搜狗数据源）依然能正常启动。

### 用法

```bash
# 目标 DAT 必须已存在且会被整体改写，先复制一份
cp .tmp/dist/msp_lite.dat .tmp/my_words.dat

# 抓取所有源并写入词库（拼音自动补全）
msp-dict crawl update --all --mspinyin .tmp/my_words.dat

# 只抓某几个源
msp-dict crawl update --sources wikipedia,moegirl --mspinyin .tmp/my_words.dat

# 常用参数
#   --limit N        每个数据源抓取数量（默认 100）
#   --proxy URL      代理地址（不传时自动读 HTTPS_PROXY / HTTP_PROXY，都没有则直连；
#                    显式传 --proxy "" 强制直连）
#   --existing FILE  已有词库文件，用于去重
```

`MSPinyinEditor.load()` 对不存在的文件抛 `FileNotFoundError`，所以 `.tmp/my_words.dat`
不能凭空出现在命令里——先 `build` 一份或复制现有产物。

### 工作原理与产出

```
Fetcher 抓取纯词条
  → pypinyin 补全拼音（逐词校验合法性）
      ├─ 成功 → 写成「词条<TAB>拼音」交给 BatchImporter
      │            └─ 缺拼音 / 非法拼音 → 计入 errors，不会写入词库
      └─ 失败 → 写入 <词库同目录>/unresolved.txt（不是静默丢弃）
  → MSPinyinEditor 载入目标 DAT → 导入 → 保存
```

- `unresolved.txt` 与目标词库同目录，每行一个词；补上拼音后可以手动加回；
- 导入结束会打印 `Imported / Skipped / Errors` 与错误原因分布；
- 采集输出同时生成 `<输出名>.meta.json`，记录各源贡献条数与 SHA-256。

> ⚠️ `update` 会**改写** `--mspinyin` 指定的 DAT 文件。建议先复制一份备份再操作。

## 编辑器批量导入性能

旧 `MSPinyinEditor.add_entry` 每条都线性扫描「待添加列表」，批量导入是 O(N²)。改成
`text -> DictEntry` 哈希索引（`_index` + `_pending_add`）后单条 O(1)，并在 `parse_bytes`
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
复现方法与原始取证记录见 [Issue #3 诊断报告](ISSUE3_DIAGNOSIS.md)。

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

字段常量集中在 `src/format_spec.py`，是唯一事实来源；改格式必须同步
`src/parser.py`、`src/validator.py` 与测试。

## 词频合并与扩展源读音规则

`scripts/merge.py` 的两条清洗规则直接决定三档排序，改动前先看这一节。

### 1. 词级最大词频（未变）

同一词条的多个读音共用该词的**词级最大词频**，去重键是 `(词, 归一化拼音)`：

- 基础源内部的多音字各读音**全部保留**（`银行` yin'hang / yin'xing）；
- 归一化只做「去空格、转小写、去声调、ü→v」，音节分隔符 `'` 保留；
- 只有词频、没有拼音的行（`rime-ice tencent` 等）无法写入 mschxudp，最后剔除。

### 2. 恒定词频源降级（优化 B1）

| 文件 | 词频实况 | 处理 |
|---|---|---|
| `rime-ice_tencent.txt` | 全为 `100` | 读入后统一降为 `1` |
| `rime-ice_ext.txt` | 全为 `100` | 读入后统一降为 `1` |
| `rime-frost_luna_pinyin.txt` | 多数行无词频列（解析记 `1`）；2,298 行第三列是百分比（`4.64%`），解析时被跳过；个别 `0` 行抬到 `1` | 统一降为 `1` |

这些源整表只有一个常量，等于没有排序信号；保留原值会与真实语料的 `100`
段大批并列，并在「取最大词频」时压过真实语料的 90 段（100 词频倒挂）。
降级后它们仍是**收录来源 + 读音来源**（词频 `1` 仍 >= `write_full` 的 `1` 门槛），
不再决定基础源排序；注意扩展源打分用的「单字热度」代理
（`build_char_weight`）仍按降级后的 `1` 计入，这是有意为之——常量不能当热度。

实测（同一份 `.cache/`、同一版代码，仅开/关 B1 对比——把 `main()` 里的
`flatten_constant_freq(fn, entries)` 临时改成直传 `entries` 即可复现）：
lite 档 0 换词，standard 档 97,711 进 / 99,788 出（约 9.8 万条换血）。

`CONSTANT_FREQ_SOURCES` + `CONSTANT_FREQ_FALLBACK` 定义在 `scripts/merge.py`
顶部，新增常量源时改这里，并补一条 `tests/test_merge.py` 用例。

### 3. 基础源读音权威（优化 A，A-safe）

扩展源（moegirl / zhwiki / SCEL）的注音是众包的，会给基础源已收录的词带上
错音（如 wiki 的 `长三角 -> zhangsanjiao`，基础源只有 `changsanjiao`）。
规则如下（`build_base_readings` + `conflicts_with_base_reading`）：

| 情形 | 处理 |
|---|---|
| 词条在基础源中**有会落盘的读音**（freq ≥ 1），扩展读音在集合内 | 去重丢弃（重复） |
| 词条在基础源中**有会落盘的读音**，扩展读音在集合外 | **丢弃扩展读音**，计入 `dropped_ext_bad_reading` |
| 词条在基础源中**只有纯词频行**（无读音） | 保留扩展读音（没有权威可依，A-safe 边界） |
| 词条基础源完全没有（OOV） | 保留 |
| 基础源自身的多音字 | 全部保留，不受影响 |

> ⚠️ 不要把规则收紧成「词条文本在基础源里出现过就丢」（A-literal）：
> 基础源里有约 95 万个词只出现在纯词频表里、从未注音，字面规则会把它们的
> 扩展词连同读音整条删掉。A-safe 只删**读音**，不删**词**。

**权威读音必须真的会落盘**：`build_base_readings()` 只收
`freq >= WRITABLE_MIN_FREQ`（=1，与 `write_full()` 同一门槛）的词条。
否则会出现「基础行 freq 为 0 被 `write_full` 丢掉 + 扩展读音被判错音丢弃」
= 整词消失（A-safe 退化成删词）。

实测口径（当前 `.cache/`）：全量池拦截 3,654 条，其中 lite 档换入/换出各 88 条、
standard 档各 968 条（对照同代码关闭 A 的构建）；两类边界词都保留扩展读音——
只在纯词频表出现的词（如 `二次元世界`，仅见于 `rime-ice_tencent`），以及基础读音
freq 为 0、会被 `write_full` 丢弃的词（如 `一色藤长`，`rime-frost_name2` 中词频 0）。
拦截条数同时写入 `msp_full.meta.json` 的
`merge_stats.dropped_ext_bad_reading`，并在合并日志里打印一行。

## 数据溯源

| 元数据文件 | 由谁生成 | 内容 |
|---|---|---|
| `.cache/sources_metadata.json` | `scripts/download_frost.py` | 每个下载源的 URL / 状态 / 时间 / 大小 / **SHA-256** |
| `msp_full.meta.json` | `scripts/merge.py` | 基础源与扩展源各自的 SHA-256、合并条数、可写入条数、产物 SHA-256 |
| `<输出名>.meta.json` | `crawler/pipeline.py` | 采集输出的条目数与 SHA-256、各数据源贡献条数 |
| `SHA256SUMS` | CI | 四个 Release 产物的 SHA-256 清单（canary 只进 artifact，不进 Release） |

## 自动更新流程

GitHub Actions **每月 1 日 04:17 UTC（北京时间 12:17）跑一次**，单条 cron；
GitHub 的 schedule 可能延迟十几小时，所以不设第二条兜底 cron（避免同一批数据跑两遍、
跨天多出一个 Release）。需要补跑时用 `workflow_dispatch`，tag 绑定当月，重跑只更新同一页。

```
下载源词库（30+ 文件，约 140MB，含扩展源；三镜像回退）
  → merge.py 合并去重（同词同读音保留，多音字各读音都保留，剔除无拼音项）
  → build_releases.py 构建 lite / standard / full + msp_win10.dat
  → validate 逐文件校验（失败即阻断发布）
  → build_releases.py --with-canary 生成诊断产物 → check-canary 校验
  → update_readme.py 刷新 README 统计 → 提交 → 发布 Release
  → 生成 SHA256SUMS → 淘汰第 4 个及更早的历史版本
```

正式产物与 Canary 产物完全隔离：Canary 只生成 `msp_lite_canary.dat`，不会污染三档词库。

## 项目结构

```
msp-dict/
├── .github/workflows/
│   ├── biweekly-build.yml     # 每月构建、校验、发布（含 Canary 检查与滚动清理）
│   └── test.yml               # ubuntu + windows 测试矩阵
├── .cache/                    # 持久缓存：词源 / sogou / pytest（gitignore，不随 .tmp 清理）
├── .tmp/                      # 本地构建与调试产物：msp_full.txt、dist/、scale_samples/（gitignore）
├── src/                       # 核心库（只有库代码，无测试）
│   ├── format_spec.py         # mschxudp 规范常量与字段校验（唯一事实来源）
│   ├── parser.py              # 解析器（strict 模式区分格式错误与损坏）
│   ├── builder_win10.py       # 构建器（清洗、候选位、时间戳、配额）
│   ├── validator.py           # 四类问题分类 + Canary 四维检查
│   ├── canary.py              # 探针定义、二进制回读、manifest schema
│   ├── profiles.py            # lite / standard / full 三档策略
│   ├── converter.py           # Rime ↔ mschxudp 转换
│   ├── editor.py              # 编辑器（哈希索引，批量导入 O(N)）
│   ├── exporter.py            # 导出 txt / csv / json
│   ├── importer.py            # 导入 txt / csv / Rime（拼音必填）
│   └── cli.py                 # 命令行入口
├── scripts/                   # 正式流水线脚本（5 个）+ 交付门禁脚本
│   ├── download_frost.py      # 下载 rime-ice / rime-frost / 扩展源到 .cache/（三镜像回退）
│   ├── merge.py               # 合并 Rime 源 -> .tmp/msp_full.txt（保留多音字各读音）
│   ├── build_releases.py      # 三档 DAT + 兼容副本 + Canary + 构建摘要
│   ├── make_scale_samples.py  # 1w/3w/5w/10w 梯度测试包
│   ├── update_readme.py       # 自动刷新 README 统计
│   ├── verify.sh              # 本地/钩子统一校验（pytest + 结构检查）
│   ├── install-hooks.sh       # 安装 pre-push 钩子，强制跑 verify.sh
│   ├── gen_release_notes.py   # 用 DAT 真值渲染 Release 正文
│   └── gen_report.py          # 生成单页 HTML 验收报告到 .dsh-reports/
├── tests/                     # pytest（fixtures/ 下是真实 Windows 样本与 SCEL 样本）
├── crawler/                   # 可选词条采集器
├── docs/
│   ├── DEVELOPMENT.md         # 本文件
│   ├── RECOVERY.md            # 卡死恢复流程
│   ├── CANARY_TESTING.md      # 探针测试指南
│   ├── ISSUE3_DIAGNOSIS.md    # 导入失败的实证诊断
│   └── release-notes-template.md  # Release 正文模板（CI 消费）
├── AGENTS.md                  # Agent 入口（规则正文在 .trellis/spec/）
├── pyproject.toml             # 项目元数据 + pytest / coverage 配置
├── LICENSE                    # MIT
├── .env.example               # 凭据模板（复制为 .env，后者已被 gitignore）
└── README.md
```

## 相关文档

- [卡死恢复流程](RECOVERY.md)
- [Canary 探针测试](CANARY_TESTING.md)
- [Issue #3 诊断报告](ISSUE3_DIAGNOSIS.md)
