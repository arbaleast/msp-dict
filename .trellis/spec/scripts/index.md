# scripts/：词库合并与三档发布

## 数据流

```
.cache/rime-*.txt（基础源，CI 下载或本地 scripts/download_frost.py）
.cache/ext-*.dict.yaml + .cache/scel/*.scel（扩展源，可选）
        │  scripts/merge.py（强过滤 + 基础源优先去重 + 来源列）
        ▼
.tmp/msp_full.txt（词条\t拼音\t词频\t来源；基础源在前按词频降序，扩展源在后）
        │  scripts/build_releases.py
        ▼
.tmp/dist/msp_lite.dat / msp_standard.dat / msp_full.dat / msp_win10.dat
+ .tmp/dist/build_summary.json（词条数、大小、清洗统计、校验结果）
        │  scripts/update_readme.py（解析 DAT 为准；无 DAT 才回退 build_summary.json）
        ▼
README.md 的 <!-- STATS:START --> 区块 + BUILD_DATE
```

> 落点规则：词源缓存只进 `.cache/`（持久，不受 7 天清理影响）；构建/调试产物只进 `.tmp/`。
> 仓库根与源码树不生成散落文件；`CHANGELOG.md` 是唯一保留在根的生成物。

## 脚本契约

| 脚本 | 输入 | 输出 | 关键约束 |
|---|---|---|---|
| `download_frost.py` | rime-ice / rime-frost + 扩展源 release | `.cache/rime-*.txt`、`.cache/ext-*.dict.yaml` | 基础源缺失即失败；扩展源失败只告警（`--strict-ext` 可收紧）；`.cache/` 不入库 |
| `merge.py` | `.cache/rime-*.txt` + `.cache/ext-*` | `.tmp/msp_full.txt`、根 `CHANGELOG.md` | 基础源缺失直接失败；扩展源强过滤（纯中文、2~6 字、拼音合法）；同词基础源优先；**恒定词频源降级为 1**（B1）；**基础源读音权威 A-safe**（只删错音、不删词）；无拼音/词频<1 剔除并计数 |
| `build_releases.py` | `.tmp/msp_full.txt` | `.tmp/dist/` 下 4 个 DAT + `build_summary.json` | 逐档 validate，非 0 退出阻断；`msp_win10.dat` 必须是 lite 的字节副本；摘要须同时记录 `entries`（构建器计数）与 `entries_parsed`（回读文件），不等即失败 |
| `make_scale_samples.py` | `.tmp/msp_full.txt` | `.tmp/scale_samples/` | 仅用于压测不同规模的构建/解析/校验，不随 Release 发布 |
| `update_readme.py` | `msp_*.dat`（根 / `.tmp/dist/`），无 DAT 时回退 `build_summary.json` | README 统计块 | 词条数以**文件解析**为准，摘要只兜底；两者漂移告警；解析不可信（抛错/结构告警/坏记录）直接失败退出、不写 README；统计块标记必须保留 |
| `gen_release_notes.py` | 四个 `msp_*.dat` + 模板 + 上一版正文（可选）+ `CHANGELOG.md` | `release_notes.md` | 模板必须含 `{{TAG}}` `{{CHANGES}}` `{{TABLE_HEADER}}` `{{TABLE}}` 各一次（表头由脚本注入）；`--no-compare` 用于补写历史正文 | 正文以「本次更新」为主（条数变化 / 数据源规模 / 格式状态），安装与数据来源留在 README；表格词条数必须回读 DAT，禁止用摘要自述；缺产物即失败 |
| `build_releases.py --with-canary` | `.tmp/msp_full.txt` | `msp_<profile>_canary.dat` + `.json` | 独立产物，绝不覆盖正式 DAT；需有词条上限的档位 |

## 档位参数（`src/profiles.py`，改这里即改发布策略）

| 档位 | 上限 | 单字 | 词条长度 | 用途 |
|---|---:|---|---:|---|
| lite | 200,000 | 剔除 | ≤8 单元 | Windows 默认导入 |
| standard | 800,000 | 保留 | ≤16 单元 | 进阶用户 |
| full | 不限 | 保留 | ≤64 单元 | 存档/转 Rime |

扩展源配额（`extended_ratio`）：lite 0.15、standard 0.35、full 不限；
扩展词长上限 `extended_max_word_units`：lite/standard 5、full 6。
同一拼音下基础源永远排在扩展源前面（`_assign_frequency_positions` 的排序键），
扩展词不得挤占第 1 候选位。

## 合并口径（`scripts/merge.py`，改前先看）

- **恒定词频源降级**：`CONSTANT_FREQ_SOURCES`（tencent / ice_ext / luna）整表
  只有一个词频常量，读入后统一降为 `CONSTANT_FREQ_FALLBACK = 1`，只作收录与
  读音来源；否则会与真实语料的 `100` 段并列、并在取最大值时压过 90 段。
- **基础源读音权威（A-safe）**：`build_base_readings()` 只收集**真的有读音且
  `freq >= WRITABLE_MIN_FREQ`（=1，与 `write_full` 同一门槛）**的词（否则会出现
  「基础行被丢弃 + 扩展读音被拦截」= 整词消失）；
  `conflicts_with_base_reading()` 仅在「词在基础源且有读音、扩展读音不在集合内」
  时判定冲突，由 `merge_extended(base_readings=..., stats=...)` 丢弃该读音并累加
  `stats['dropped_ext_bad_reading']`（非 0 时进 `msp_full.meta.json` 的 `merge_stats`）。
- 禁止收紧成 A-literal（词条文本出现过就丢）：基础源约 95 万个词只出现在纯词频表、
  从未注音，字面规则会整条删掉扩展词。基础源自身多音字必须全保留，扩展 OOV 词必须保留。
- 对应回归测试：`tests/test_merge_polyphonic.py`（读音权威 / 多音字 / 纯词频边界 /
  freq<1 不构成权威）、`tests/test_merge.py`（常量源降级、meta `merge_stats`、
  `main()` 端到端接线）。

## CI（`.github/workflows/`）

- `test.yml`：push/PR 触发，ubuntu-latest + windows-latest 矩阵跑 `pytest tests`。
- `biweekly-build.yml`：每月 1 日 04:17 UTC 单条 cron（schedule 会延迟，双 cron 会跑成两批），也可 `workflow_dispatch` 手动触发；
  release tag 绑定「当月」（`vYYYY.MM.01`），延迟跨天也只更新同一页。
  顺序：测试 → 下载源 → merge → build → validate → **upload-artifact** → 更新 README → 提交 → 创建 Release。
- 构建步骤显式传参覆盖本地默认值：`merge.py --output .`、
  `build_releases.py --input msp_full.txt --output-dir . --summary build_summary.json`
  （Canary 步骤同步带 `--output-dir .`），保证后续 validate / upload / Release 无需改路径。
- 两个 workflow 顶层都设 `PYTHONDONTWRITEBYTECODE: '1'`，运行器上也不产生 `__pycache__`。
- 发布资产固定为 4 个 DAT；Actions artifact 保留 30 天，Release 永久。
- 工作流只提交 `README.md` 与 `CHANGELOG.md`，禁止 `git add` 被 gitignore 的产物。

## Pre-dev 检查清单

1. 改档位参数：同时看 `README.md` 的适用场景表与 `tests/test_releases.py`。
2. 改合并口径：样本数必须写进提交说明，并同步 `docs/content/docs/archive/issue3-diagnosis.md` 的统计。
3. 改 CI：先本地按同样顺序跑一遍（可指向 `.tmp/work/merged` 的文本），确认 exit code。
4. 新增产物：加入 `build_releases.py` 的 summary、upload-artifact 与 Release 资产列表，并更新 README。

## 质量门

- 本地演练：`python scripts/download_frost.py && python scripts/merge.py && python scripts/build_releases.py && python -m src.cli validate .tmp/dist/msp_lite.dat`。
- `scripts/` 只保留这 5 个正式脚本；一次性排障脚本不进仓库。
- 默认输出不落仓库根与源码树；`python -m pytest tests -q` 后 `find src scripts crawler tests -name __pycache__` 必须为空。
- 产物名、词条数、体积与 README 统计块一致（允许 CI 自动刷新后略有差异）。
- 工作流 YAML 可被 `yaml.safe_load` 解析；步骤失败必须让 job 失败，不得 `|| true` 吞掉。
