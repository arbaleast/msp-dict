---
title: "diff 语义对比规格"
linkTitle: "diff 语义对比"
weight: 100
description: "两版 DAT 的语义对比与回归门禁（退出码 0/1/2）"
aliases: ["/docs/specs/diff/"]
---

> 状态：已实现 — 对应包 `internal/mschxudp` 与 `cmd/msp-dict`

---

## 1. 定位与明确非目标

### 1.1 定位

`msp-dict diff` 用于对任意两版微软拼音用户自定义短语词库（`mschxudp` `.dat`）执行**确定性的离线语义对比**，服务于两类场景：

1. **策略调优量化**：评估 `internal/profile` 或 `internal/pipeline`（如 B1 降级、A-safe 拦截、扩展源配比）调整后，三档 `.dat` 产物的词条换血率、同音首位漂移与读音变更幅度；
2. **发版前回归门禁**：通过 `--max-*` 阈值卡口保护 `msp_lite.dat` 等高频词库的首位稳定性，防止意外退化流入正式发布。

### 1.2 明确非目标

- **不做词源级溯源**：`.dat` 二进制格式不携带来源标签（如 `rime-ice` / `moegirl`），词源统计由 `msp_full.meta.json` 承担；
- **不修改任何输入文件**：全程只读解析 `<old.dat>` 与 `<new.dat>`；
- **不解析 `ChsPinyinUDL.dat`**：不兼容微软拼音自学习词库格式；
- **不替代二进制格式校验**：头部合法性、偏移单调性与 UTF-16LE 内容规范由 `msp-dict validate` 负责（`diff` 仅做严格的容器解析）。

---

## 2. CLI 契约与退出码

`[稳定契约]`

命令签名、参数与退出码共同构成可脚本化调用的契约。

```mermaid
flowchart LR
  A[旧版 DAT] --> C{diff 引擎}
  B[新版 DAT] --> C
  C -- 参数或解析失败 --> E[退出码 1 + stderr 错误]
  C --> D[集合差异、换血率与读音变更]
  D --> F[Rank-1 首位漂移根因]
  F --> G{--max-* 门禁}
  G -- 任一超限 --> H[退出码 2 + 完整文本或 JSON]
  G -- 达标或未启用 --> I[退出码 0 + 完整文本或 JSON]
```

### 2.1 命令签名

```bash
msp-dict diff <old.dat> <new.dat> [flags]
```

支持位置参数与 flag 任意穿插（例如 `old.dat --json new.dat --top 5`），并支持 `--` 参数终止符。

### 2.2 Flag 参数表

| 参数 | 类型 | 默认值 | 约束与说明 |
|---|---|---|---|
| `--json` | `bool` | `false` | 输出 Schema v1 格式化 JSON 报告（否则输出终端可读文本） |
| `--top` | `int` | `20` | 每类样例最大输出条数；`0` 仅输出汇总统计；CLI 传入 `< 0` 报错退出 `1`（库层 `DiffEntries` 对 `< 0` 自动归一为 `20`） |
| `--short-max-runes` | `int` | `3` | 短词判定的最大汉字（Rune）数；`<= 0` 报错退出 `1` |
| `--max-churn-pct` | `float64` | `-1` | 换血率门禁上限百分比；`< 0` 禁用，`>= 0` 时 `churn_pct > 阈值` 触发违例 |
| `--max-rank1-flips` | `int` | `-1` | 同音 Rank-1 首位漂移总数门禁上限；`< 0` 禁用，`>= 0` 时 `total_flips > 阈值` 触发违例 |
| `--max-short-flips` | `int` | `-1` | 短词 Rank-1 首位漂移总数门禁上限；`< 0` 禁用，`>= 0` 时 `short_word_flips > 阈值` 触发违例 |

> [!IMPORTANT]
> 三类 `--max-*` 门禁默认都是 `-1`（禁用）。只有显式给出 `>= 0` 的阈值才启用对应卡口，任一超阈即退出码 `2` 阻断发布。CI 变体轨的阈值见 §6。

### 2.3 退出码契约

| 退出码 | 含义 | 输出保证 |
|---:|---|---|
| `0` | 比对完成，且所有已启用的 `--max-*` 门禁全部通过（或未启用任何门禁） | stdout 输出完整文本或合法 JSON |
| `1` | 参数个数不等于 2、未知/缺值 flag、非法数值（如 `--top -1` / `--short-max-runes 0`）、文件不存在或 `.dat` 严格解析失败 | stderr 打印错误信息 |
| `2` | 比对完成，但触发至少一条 `--max-*` 回归阈值违例 | stdout 仍输出完整文本（含 `[GATE] FAIL: ...`）或合法 JSON（填充 `gate_violations`），`stderr` 为空 |

### 2.4 典型用法

```bash
# 发版回归门禁（保护 lite 档换血率 ≤ 2.0% 且短词 Rank-1 零漂移）
msp-dict diff old_lite.dat new_lite.dat --max-churn-pct 2.0 --max-short-flips 0

# 与 msp-dict patch 闭环验收（校验个人置顶与黑名单剔除的精确差异）
msp-dict patch msp_lite.dat -o patched.dat --add my_pins.txt --drop block.txt
msp-dict diff msp_lite.dat patched.dat --top 10

# JSON 管道结合 jq 提取短词漂移数与门禁违例
msp-dict diff old_lite.dat new_lite.dat --max-short-flips 0 --json | jq '{short_flips: .rank1_flips.short_word_flips, violations: .gate_violations}'
```

---

## 3. 核心指标公式与边界规则

`[稳定契约]`

核心对比直接消费两版词条的 `(pinyin, word, rank)` 与文件顺序，不依赖词源标签。

### 3.1 唯一键与增删统计

- **唯一键**：`(pinyin, word)`。
- **单文件重复键**：若同一文件内出现重复 `(pinyin, word)`，累加该侧 `duplicate_keys`，**以首次出现的记录（包括其 `Rank` 与顺位）为准**，后续重复项跳过。
- **集合差**：
  - `retained`：两侧均存在的唯一键数；
  - `added`：仅 `new` 存在的唯一键数；
  - `removed`：仅 `old` 存在的唯一键数；
  - `net_delta = new_unique_keys - old_unique_keys`；
  - `rank_changed`：`retained` 中满足 `old.Rank != new.Rank` 的条目数。

### 3.2 对称换血率与零除保护

以两侧去重后唯一键数 `old_unique`、`new_unique` 为分母：

```text
churn_pct   = (added + removed) / (old_unique + new_unique) * 100   （old_unique + new_unique == 0 时为 0.0）
removed_pct = removed / old_unique * 100                            （old_unique == 0 时为 0.0）
added_pct   = added / new_unique * 100                              （new_unique == 0 时为 0.0）
```

### 3.3 同音 Rank-1 首位漂移与三类根因

- **槽位首位赢家**：对每个 `pinyin` 槽位，选取 `Rank` 数值最小者为实际首位赢家；若多个词条 `Rank` 并列最小，选取**文件中出现顺位（index）最靠前**者。
- **比较范围**：仅在两侧共有的拼音集合（`common_pinyins`）中比较；若 `oldWinner.Word != newWinner.Word`，计入 `total_flips`：

```text
flip_rate_pct = total_flips / common_pinyins * 100                  （common_pinyins == 0 时为 0.0）
```

- **三类根因（互斥完备拆解）**：
  1. `old_winner_removed`：旧首位 `(pinyin, oldWinner.Word)` 在 `new` 中不存在（被删除）；
  2. `new_winner_added`：旧首位仍在 `new` 中，但新首位 `(pinyin, newWinner.Word)` 在 `old` 中不存在（新词空降抢占首位）；
  3. `reordered_existing`：新旧两个首位词条在两版同拼音槽中均存在，因 `Rank` 或文件顺位变化发生互换。

### 3.4 短词切片

当新旧首位任一词条满足 `utf8.RuneCountInString(word) <= short_max_runes` 时，标记该漂移为 `is_short_word = true` 并累加 `short_word_flips`。

### 3.5 读音变更

收集 `removed` 词条的 `word` 集合，再单次扫描 `new` 词条：若某被移除词条的 `word` 在 `new` 中仍存在于其他 `pinyin` 下，则归入 `reading_changes`（每个 `word` 汇总去重排序后的 `removed_pinyins` 与 `new_pinyins`）。整词被完全删除者不计入 `reading_changes`。

### 3.6 100% 确定性排序与截断

所有从 `map` 采集的样例切片在截断至 `--top N` 前必须执行**全序多级排序**（所有排序键构成全序，不依赖排序稳定性；`TopN == 0` 时统一输出空切片 `[]`）：

- `rank1_flips.samples`：`is_short_word` 降序（`true` 在前）→ `pinyin` 升序 → `old_word` 升序 → `new_word` 升序；
- `samples.added` / `samples.removed`：`rank` 升序 → `pinyin` 升序 → `word` 升序；
- `samples.rank_changed`：`new_rank` 升序 → `old_rank` 升序 → `pinyin` 升序 → `word` 升序；
- `reading_changes.samples`：`word` 升序。

---

## 4. 输出契约（JSON Schema v1 与文本格式）

`[稳定契约]`

机器可读输出与终端文本共用同一份统计口径。

### 4.1 JSON Schema v1

`gate_violations` 采用 `omitempty`：未触发违例时省略该字段。触发违例（退出码 `2`）时填充可读违例列表，且 stdout 仍保持严格合法的 JSON。输出不转义 `HTML` 字符，`old.path` / `new.path` 带 `omitempty`，内存对比无路径时省略，文本输出显示 `<memory>`。

> [!NOTE]- JSON 输出样例（点击展开）
> ```json
> {
>   "schema_version": 1,
>   "old": {
>     "path": "old_lite.dat",
>     "entries": 2,
>     "unique_keys": 2,
>     "duplicate_keys": 0,
>     "unique_pinyins": 2
>   },
>   "new": {
>     "path": "new_lite.dat",
>     "entries": 3,
>     "unique_keys": 3,
>     "duplicate_keys": 0,
>     "unique_pinyins": 3
>   },
>   "summary": {
>     "retained": 1,
>     "added": 2,
>     "removed": 1,
>     "net_delta": 1,
>     "rank_changed": 0
>   },
>   "churn": {
>     "churn_pct": 60,
>     "removed_pct": 50,
>     "added_pct": 66.66666666666666
>   },
>   "rank1_flips": {
>     "common_pinyins": 2,
>     "total_flips": 1,
>     "flip_rate_pct": 50,
>     "short_word_flips": 1,
>     "by_cause": {
>       "old_winner_removed": 1,
>       "new_winner_added": 0,
>       "reordered_existing": 0
>     },
>     "samples": [
>       {
>         "pinyin": "alpha",
>         "old_word": "旧短词",
>         "old_rank": 1,
>         "new_word": "新短词",
>         "new_rank": 1,
>         "cause": "old_winner_removed",
>         "is_short_word": true
>       }
>     ]
>   },
>   "reading_changes": {
>     "total_words": 0,
>     "samples": []
>   },
>   "samples": {
>     "added": [
>       {"pinyin": "alpha", "word": "新短词", "rank": 1},
>       {"pinyin": "gamma", "word": "新增", "rank": 1}
>     ],
>     "removed": [
>       {"pinyin": "alpha", "word": "旧短词", "rank": 1}
>     ],
>     "rank_changed": []
>   },
>   "gate_violations": [
>     "short_word_flips 1 > max 0"
>   ]
> }
> ```

### 4.2 默认终端文本版式

以下是与 §4.1 同例的输出版式：

```text
Old: old_lite.dat (entries=2, unique=2, dup=0, pinyins=2)
New: new_lite.dat (entries=3, unique=3, dup=0, pinyins=3)

[ENTRIES & CHURN]
  retained=1, added=2, removed=1, net_delta=+1, rank_changed=0
  churn_pct=60.00%, removed_pct=50.00%, added_pct=66.67%
  added samples (2):
    + [alpha] 新短词 (rank=1)
    + [gamma] 新增 (rank=1)
  removed samples (1):
    - [alpha] 旧短词 (rank=1)

[RANK-1 FLIPS]
  common_pinyins=2, total_flips=1 (50.00%), short_word_flips=1
  by_cause: old_winner_removed=1, new_winner_added=0, reordered_existing=0
  samples (1):
    * [alpha] 旧短词(r1) -> 新短词(r1) [old_winner_removed] [SHORT]

[READING CHANGES]
  total_words=0

[GATE] FAIL: short_word_flips 1 > max 0
```

当 `rank_changed` 样例非空时追加：

```text
  rank_changed samples (1):
    ~ [beta] 稳固 (rank 2 -> 1)
```

当 `reading_changes.samples` 非空时追加：

```text
  samples (1):
    ? 改音词: removed=[gaiyin] new=[xiugai]
```

未启用 `--max-*` 时不输出 `[GATE]` 行。启用且全部通过时末尾输出 `[GATE] PASS`。存在违例时以 `; ` 拼接以下三种模板输出 `[GATE] FAIL: ...`：

- `churn_pct %.2f%% > max %.2f%%`
- `rank1_flips %d > max %d`
- `short_word_flips %d > max %d`

---

## 5. 性能与内存约束

`[当前实现]`

面向 220 万级 `msp_full.dat`：

1. **单 Map 流式探查**：主比对阶段仅对 `old` 构建紧凑索引 `map[key]{rank, seen}`，随后线性遍历 `new` 标记 `seen`（仅对未命中 `old` 的新增键做去重跟踪），**严禁**同时构建两份全量 `(pinyin, word)` 大 Map。
2. **受限读音变更扫描**：读音变更仅针对 `removed` 涉及的 `word` 集合对 `new` 做单次线性过滤扫描，**严禁**为全量 220 万词条构建 `word -> []pinyin` 倒排索引。
3. **无并发竞争与跨平台安全**：核心计算纯内存、无共享可变全局状态，路径拼接统一使用 `filepath.Join`，并通过 CI 的双平台测试验证。

---

## 6. CI 集成与实现参考

`[当前实现]`

Go 实现位于 `internal/mschxudp/diff.go`（`DiffFiles`、`DiffEntries`、`DiffReport.EvaluateGates`、`DiffReport.FormatText`），CLI 入口位于 `cmd/msp-dict/commands_dat.go` 的 `cmdDiff`。

CI（`monthly-build.yml`，仅 `build_valias=true` 时）对 `*-valias.dat` 走**同轨对比**，与主线 diff 互不干扰；发布背景与完整步骤见[发布流程](release.md#7-操作手册与排障)：

1. **基础结构断言先跑**（阻断级）：三档 `validate` 退出码 `0`。`build_summary_valias.json` 的 `build.aliases > 0`。别名占比 `aliases / variant_selected ∈ [0.12, 0.22]`，分母为变体自身选中行数，即原始词条数，lite≈14.8% / standard≈16.4% / full≈17.6%，稳落区间中段。lite 写入 `entries <= 200000`、`entries == entries_parsed`。任一不满足即阻断。
2. **资产判定**：先列出上一版资产名：

   ```bash
   gh release view "$PREV_TAG" --json assets --jq '.assets[].name'
   ```

   - 查询失败（网络/token 异常）→ **阻断**，不得降级。
   - 列表中无 `msp_lite-valias.dat` → 冷启动降级（仅第 1 步结构断言为准），跳过 diff。
   - 列表中有该资产 → 必须下载（`gh release download` 失败即阻断，不降级）。
3. **同轨 diff**：资产存在时执行：

   ```bash
   msp-dict diff OLD msp_lite-valias.dat --max-churn-pct 2.0 --max-short-flips 0
   ```

   - exit `0` → 通过。
   - exit `2`（门禁违例，如换血率 > 2.0% 或短词首位漂移 > 0）→ **阻断工作流**。
   - exit `1`（文件缺失/解析失败）→ 视为异常，阻断。

> [!IMPORTANT]
> 严格区分：只有「资产列表中明确不存在变体」才降级。网络/下载/diff 任何失败都不降级。

---

## 7. 验收矩阵（Acceptance Criteria）

`[当前实现]`

AC-01～AC-12 由 `internal/mschxudp/diff_test.go` 与 `cmd/msp-dict/diff_test.go` 覆盖；AC-13 是 workflow 侧验证，不宣称已有 Go 单测。

| 编号 | 验收场景 | 核心断言 | 真实测试函数或口径 |
|---|---|---|---|
| AC-01 | 相同词库零差异 | `churn_pct == 0`、`total_flips == 0`、`reading_changes.total_words == 0` | `TestDiffAC01_Identical` |
| AC-02 | 双空与单侧空词库零除保护 | 不 panic；双空 `0/0/0`，单空对应比率为 `100.0` 与 `0.0` | `TestDiffAC02_EmptyDivisionByZeroGuards` |
| AC-03 | 等量换血精确验算（100 条替换 20 条） | `churn_pct == 20.0`、`removed_pct == 20.0`、`added_pct == 20.0` | `TestDiffAC03_EqualChurnMath` |
| AC-04 | 重复 `(pinyin, word)` 键处理 | 正确累加 `duplicate_keys`，且以首次出现记录的 `Rank` 为准 | `TestDiffAC04_DuplicateKeysFirstWins` |
| AC-05 | Rank-1 三类根因精确归类 | `old_winner_removed`、`new_winner_added`、`reordered_existing` 计数与样例准确 | `TestDiffAC05_Rank1Causes` |
| AC-06 | 同 `Rank` 并列最小时顺位决胜 | 文件出现顺位调换导致实际首位变化时，计入 `reordered_existing` | `TestDiffAC06_EqualRankTieBreak` |
| AC-07 | UTF-8 短词边界 | 默认 `short_max_runes=3` 时 3 字命中短词、4 字归为长词；自定义 `--short-max-runes 4` 生效 | `TestDiffAC07_ShortWordBoundary` |
| AC-08 | 读音变更检出与隔离 | 同词改拼音检出；整词删除不误报；多音字增删其中一音正确汇总 | `TestDiffAC08_ReadingChanges` |
| AC-09 | 10 次连续 JSON 输出确定性 | 50+ 差异项连续运行 10 次 `DiffEntries` + `json.Marshal`，字节 100% 一致 | `TestDiffAC09_DeterministicJSONAndTopZero` |
| AC-10 | CLI 混排参数与 `--top 0` | `old.dat --json new.dat --top 5` 正常解析；`--top 0` 输出空样例切片 | `TestDiffAC10_CommandTextAndJSONMixedFlags` |
| AC-11 | 非法入参与损坏文件 | 缺参/多参/`--top -1`/`--short-max-runes 0`/未知 flag/缺失或损坏 `.dat` 均返回退出码 `1` | `TestDiffAC11_CommandErrorExit1` |
| AC-12 | 三类 `--max-*` 回归门禁 | 达标返回 `0`（文本含 `[GATE] PASS`）；超限返回 `2`（文本含 `[GATE] FAIL`，JSON 合法且 `gate_violations` 非空） | `TestDiffAC12_CommandGates` |
| AC-13 | CI 变体轨同轨 diff 与冷启动降级 | 三档 `validate` + aliases 占比 ∈[0.12,0.22] + lite ≤20 万断言先跑；有上一版变体时同轨 diff（exit 2 阻断）；仅“资产不存在”才降级跳过 | workflow-only：`.github/workflows/monthly-build.yml`（无 Go 单测） |
