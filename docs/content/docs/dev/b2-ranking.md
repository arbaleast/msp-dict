---
title: "受控 B2 跨源词频对齐规格与实测报告"
linkTitle: "B2 频次对齐实验"
weight: 120
description: "记录 B2 跨源词频对齐算法的设计、实现契约、真实语料评测与最终判定。B2 已实现但未进入正式产线，默认关闭；本文同时记录后续排序与纠错方向，不构成新的实现承诺。"
aliases: ["/docs/specs/b2-ranking/"]
---

> 状态：**实验通道（默认关闭）** — `--freq-mode=b2` 已实现但**不进入正式产线**；
> 正式产线维持 A-safe + B1（`--freq-mode=b1`，默认值）。
> 依据：真实语料回归中 `short_word_flips` 在中位数与 p25 两档倍率下均远超阈值，
> 且翻位样本以「专名/实体词压口语词」为主，属劣化而非纠偏。完整实测见 §4.4。
> 现有 B1 行为见 [MERGE.md](merge.md) §3.3；本文只在 B1 之上追加一层可选对齐，**默认关闭**。

> [!IMPORTANT]
> B2 词频对齐是**默认关闭的实验通道**，不进入正式产线；正式产物始终走 A-safe + B1（`--freq-mode=b1`）。本文的实测数据与判定仅供评估，不作为上线门禁。

---

## 1. 定位

B1 只处理「整表常量词频」这一种失真。基础源之间还存在量级差异：同一批共有词在
`rime-ice_base` 的 P50 是 **560**，在 `rime-frost_base` 是 **34**（约 16 倍），
词级取大时 frost 的贡献几乎被 ice 完全压掉。B2 用**中位数锚点 + 经验贝叶斯收缩**
估计每个源相对参考源的倍率，把各源频次拉到同一量纲后再进入现有的词级 `max` 合并。

文档分工：[合并规格](merge.md)是 B1 基线；[二进制格式](format.md)定义字节布局；[构建五阶段](build.md)是总纲；[diff](diff.md)的 `--max-*` 门禁执行回归红线。

本文将两组数字并列陈述时须先分清快照：早期预研估算与完整构建实测的锚点集合、分母和倍率都不同，不可直接相互替代。数据口径对照如下。

| 快照 | 锚点数 | 锚点口径 | 中位比值 | churn 观测 |
|:---|---:|:---|---:|:---|
| §1 早期预研快照（具体过滤口径未留存） | 576,487 | 词级 | 12.98 | lite 20 万档基础槽位约 17 万条中换词 14,894 条 ≈ 8.8%（估算值） |
| §4.4 正式实测 | 359,088 | 词级（`rime-frost_base`） | 46.94 | 全量 `msp_lite.dat` 实测 12.32% |

早期 12.98 与 8.8% 来自同一份预研测算，仓库记录未留存其具体过滤口径，此处如实标注、不推测差异成因；正式判定一律以 §4.4 的 46.94 与 12.32% 为准。

---

## 2. 输入 / 输出精确契约

先明确新增开关与输入输出的字段约束。
```mermaid
flowchart LR
  A[各源词频] --> B{中位数锚点}
  B --> C[经验贝叶斯收缩 + 钳位]
  C --> D[定点整数化]
  D --> E[对齐后词频进入 MergeBase]
  E --> F[msp_full.txt + freq_alignment 审计]
```


### 2.1 开关 freq-mode

| 项 | 值 |
|---|---|
| CLI flag | `msp-dict merge --freq-mode=<mode>` |
| 合法取值 | `b1`（默认）、`b2` |
| 默认值 | `b1` —— 与当前主干行为**逐字节等价**（同一输入必须产出同一 `msp_full.txt` SHA-256） |
| 非法取值 | 返回错误 `未知的 freq-mode: %q（可选: b1, b2）`，CLI 退出码 `2`（参数错误），不写任何产物 |
| 大小写 | 严格小写；`B2` / ` b2 ` 视为非法 |

`MergeOptions` 新增字段：

```go
type MergeOptions struct {
    // ...现有字段不变
    FreqMode string // "" 等价 "b1"；"b1" | "b2"
}
```

空串必须按 `b1` 处理（保持所有既有调用方与测试不传该字段时行为不变）。

### 2.2 产物兼容

- **`msp_full.txt` 行格式零变更**：仍是 `词\t拼音\t频次\t来源\n`，四列、UTF-8、`\n` 结尾。
  B2 只改变第三列的数值，不改列数、列序、来源取值或行序规则。
- **`--b2` 下的频次是「对齐后整数」**，仍为正整数；`0` 频行的处理与 B1 一致（不参与写盘）。
- `CHANGELOG.md` 的「去重后总词条 / 可写入 DAT」两行口径不变。

### 2.3 msp_full.meta.json 的 B2 审计字段

在既有顶层（`format` / `generated_at` / `cache_dir` / `merged_entries` /
`writable_entries` / `sources` / `output` / `merge_stats`）之外新增 **1 个顶层字段**：

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `freq_mode` | string | **恒有**，取值 `"b1"` 或 `"b2"` |

`b2` 模式下再新增 **1 个顶层对象**：

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `freq_alignment` | object | **仅 `freq_mode=="b2"` 时出现**；`b1` 模式下整键省略（不是 `{}`、不是 `null`） |

`freq_alignment` 结构：

| 字段 | 类型 | 说明 |
|---|---|---|
| `reference_source` | string | 参考源文件名，如 `"rime-ice_base.txt"` |
| `scale_unit` | number | 定点精度常量，`10000` |
| `smoothing_m` | number | 收缩平滑强度 `m` |
| `prior_k` | number | 保守先验 `k0`（定点值，即 `k0 × scale_unit`） |
| `k_min` / `k_max` | number | 钳位上下限（定点值） |
| `sources` | array | **恒为数组**（无参与源时为 `[]`，绝不 `null`） |

`sources[]` 元素（按 `file` 字典序排序，保证确定性）：

| 字段 | 类型 | 出现规则 |
|---|---|---|
| `file` | string | 源文件名 |
| `role` | string | `"reference"` / `"aligned"` / `"exempt"`（B1 常量源） |
| `anchor_count` | number | 锚点交集条数 `n`；`role != "aligned"` 时为 `0` |
| `raw_k` | number | 中位比值的定点值 `k_S`；`n == 0` 时省略该键（`omitempty`） |
| `final_k` | number | 收缩+钳位后的定点值 `k_final`；`role == "exempt"` 时省略该键 |
| `applied` | bool | 是否真的对频次做过乘法（`exempt` 与 `reference` 为 `false`） |
| `clamped` | bool | `final_k` 是否被 `[k_min, k_max]` 改写 |
| `prior_used` | bool | `n == 0`、直接采用先验时为 `true` |

> `merge_stats` 里已有的 `dropped_ext_bad_reading` 保持原样；B2 不新增 `merge_stats` 键，
> 审计信息全部集中在 `freq_alignment`，避免与「内容过滤统计」混在一起。

---

## 3. 确定性算法与边界处理

算法按固定顺序执行，下面逐项给出参与范围与边界处理。

### 3.1 参与范围

| 源 | 参与 B2？ | 理由 |
|---|---|---|
| `rime-ice_base.txt` | **参考源**，`k = scale_unit` | 规模最大、词频连续分布（P50 = 560，`freq=1` 仅 12%） |
| `rime-frost_*`（除 `luna_pinyin`） | 参与对齐 | 真实语料词频，但与 ice 差 ~13–17 倍 |
| `rime-ice_8105.txt` / `rime-frost_8105.txt` / `rime-ice_others.txt` / `rime-frost_others.txt` | 参与对齐；`n` 通常为 0 → 走先验 | 与参考源几乎无交集（实测 8105 交集为 0） |
| `rime-ice_tencent.txt` / `rime-ice_ext.txt` / `rime-frost_luna_pinyin.txt` | **豁免**（`role = "exempt"`） | B1 已降级为 `1`，再乘系数只会把常量放大，仍无排序信息 |
| 扩展源（moegirl / zhwiki / SCEL） | **不参与** | 词频恒为 `1` 或来自 SCEL，靠 bigram + 字频打分，不参与频次竞争 |

### 3.2 中位比值 k_S

对每个参与源 `S`：

```
锚点集合 A_S = { word | word ∈ S ∩ ref, f_S > 0, f_ref > 0 }
其中 f_S(word) = 该词在源 S 内的最大词频（同词多音时取最大的那个读音，
    与 MergeBase 的「词级取大」语义一致）；f_ref 同理取自参考源
```

> **锚点是词级，不是 (word, code) 对级**。理由：`MergeBase` 最终写入 `msp_full.txt`
> 的频次就是词级最大值，对齐的目标是让「词级频次」跨源可比；按读音对计锚点会把
> 多音字重复计数，且与下游取大语义不一致（早期草稿按对级实现，实测 k=46.91，
> 明显高于词级口径）。

比值用定点整数，避免浮点：

```
r_i = (f_ref_i × SCALE_UNIT) / f_S_i     // 整数除法，向下取整
k_S = median(r_i)
```

**偶数个锚点的中位数取法**：排序后取中间两个，`(r[m] + r[m+1]) / 2`，**整数除法向下取整**。
（不定死这一条，n 为偶数时不同实现的取值可能差 1，破坏跨平台确定性。）

`SCALE_UNIT = 10000`，即 `k = 12980` 表示 1.298 倍。

### 3.3 经验贝叶斯收缩

```
k_final = (n × k_S + m × k0) / (n + m)     // 整数除法，四舍五入：先加 (n+m)/2 再除
```

- `m`（平滑强度）：**推荐 50**。锚点 n ≫ m 时几乎等于 `k_S`；n 很小时被拉向先验。
- `k0`（保守先验）：**推荐 `SCALE_UNIT`（即 1.0）**，含义是「没有证据就假设不需要缩放」。
- `n == 0` 时直接取 `k_final = k0`，并置 `prior_used = true`、`applied = false`。

示例（m=50, k0=10000）：
`n = 333`（实测 `rime-frost_ext`）、`k_S = 6.28 → 62800`：`k_final = (333×62800 + 50×10000) / 383 = 55906 ≈ 5.59`。

### 3.4 钳位

```
k_final = clamp(k_final, k_min, k_max)
```

- 推荐 `k_min = SCALE_UNIT / 8`（`1250`，即 0.125 倍）、`k_max = SCALE_UNIT × 128`（`1,280,000`）。
- 被改写时置 `clamped = true`。
- 依据：实测 word 级比值分位数差异极大（p10 = 0.03，p90 = 224），不钳位会让个别源的
  极端锚点把整源频次推到荒谬量级。

### 3.5 应用与定点整数化

对参与源的**每一条原始行**（B1 降级后、`MergeBase` 之前）：

```
if f_S <= 0:     保持原值（仍为 0，后续按 WritableMinFreq 丢弃）
else:            f' = (f_S × k_final + SCALE_UNIT/2) / SCALE_UNIT    // 四舍五入
                 f' = max(f', 1)                                      // 保底 1
                 f' = min(f', MAX_FREQ)                               // 溢出保护
```

- 中间乘积用 `int64` 计算：`f_S` 上限 `19,260,817`（实测 ice 最大值）× `k_max (1,280,000)`
  ≈ `2.5e13`，超出 `int32`，但远小于 `int64` 上限（约 `9.2e18`），无溢出风险。
- `MAX_FREQ = 2^31 - 1`；超出时钳位而不是回绕（回绕会让大词频变成小词频，直接改变排序）。
- **全程不出现浮点**：中位数、收缩、钳位、应用全部是整数运算；跨 Linux/Windows/arm64
  结果按位一致。

### 3.6 介入点（实现位置）

```
ParseRimeContent(每源) → FlattenConstantFreq(B1) → 【B2: 逐源乘 k_final】 → MergeBase → BuildCharWeight → Bigram
```

- **`MergeBase` 之前**：因为 `MergeBase` 用「词级取大」，必须在取大之前把量纲拉平，否则
  frost 的词永远输给 ice。
- **`BuildCharWeight` 与 Bigram 的口径已定稿**：两者都消费 B2 对齐后的频次（`BuildCharWeight` 读取对齐后的源行，Bigram 读取对齐后的基础合并行），不再存在「对齐前/后」两种口径；见 §5 P3。
- 扩展源与 SCEL 不经过该函数。

### 3.7 边界与协同

| 情形 | 行为 |
|---|---|
| 参考源 `rime-ice_base.txt` 缺失/为空 | **返回错误** `B2 需要参考源 rime-ice_base.txt（缺失或为空）`，退出码 `1`；不静默降级为 B1 |
| 某参与源 `n == 0` | 取先验 `k0`，`applied=false`，记录 `prior_used=true`；不报错 |
| 某参与源全部 `f_S <= 0` | 同 `n == 0` |
| 锚点比值极值（如 `1/3` 溢出） | 定点整数除法天然向下取整，`f_ref < f_S` 时 `k < scale_unit`；由钳位兜底 |
| 扩展源打分 | 不受 B2 影响（不参与频次竞争）；其 `pinyin_count` 与 `bigram` 仍基于合并后的基础行 |
| 同频 Tie-breaker | 该全序属于阶段 3 builder（`code` 升序 → `extFlag`（base 先）→ `freq` 降序 → 词长 → `word` → `pinyin`），不是 merge 阶段规则；merge 侧基础行只按词级频次稳定排序（见 [merge.md](merge.md) §3.2），B2 不引入新键 |
| `--no-extended` | 与 B2 正交，可同时使用 |
| `profile.MinFreq > 0`（当前全为 0） | 比较对象是**对齐后**频次（即写进 `msp_full.txt` 的值），保持「所见即所筛」 |

---

## 4. 非目标、性能红线与回归门禁

本节界定实验通道的边界、性能红线与回归判定口径。

### 4.1 非目标

- 不做在线/上下文排序（不引入 LLM、不做用户行为反馈、不做个性化）。
- 不引入第三方依赖（纯标准库；统计只用整数运算）。
- **不修改 `mschxudp` 二进制格式**、不新增 DAT 字段、不改 `validate` / `check-canary` 语义。
- 不做跨语言/跨输入法（五笔、双拼）频次对齐。
- 不自动调参（`m`、`k0`、`k_min`、`k_max` 全部是常量，写进 meta 供审计）。

### 4.2 性能红线（220 万级）

| 指标 | 预算 | 依据 |
|---|---|---|
| 时间复杂度 | `O(Σ rows)` 单次扫描，每源一次哈希建锚点 | 不得出现「先整体排序再算锚点」的二次排序 |
| 额外内存 | 锚点表 ≤ 锚点条数 × 24 B（词级 `word` 键 + 2 int，见 §3.2） | 实测最大 57.6 万词级锚点 ≈ 14 MB |
| 额外耗时 | ≤ 全流程的 5%（参考基线：完整 `merge` 在 220 万行输入下约数秒） | 需在实现时实测并写入提交说明 |
| 确定性 | 同一输入两次运行 `msp_full.txt` SHA-256 必须相同；linux/amd64 与 windows/amd64 交叉编译产物同哈希 | `go test` 内固定用例 + CI 双平台 |

### 4.3 B1 vs B2 的量化观测项（实验通道的评估口径，非上线门禁）

以「B1 产出的 `msp_lite.dat`」为 old、「B2 产出的 `msp_lite.dat`」为 new：

| 门禁 | 阈值 | 理由 |
|---|---|---|
| `churn_pct` | ≤ **12.0%** | 预研测算 8.8%，留 ~35% 余量；超 12% 说明对齐把词表洗牌过头 |
| `rank1_flips`（同音首位漂移） | ≤ **1.0% of common_pinyins** | 首位是用户感知最强的位置 |
| `short_word_flips` | ≤ **50**（绝对值） | 短词（≤3 字）漂移直接影响日常打字 |
| `reading_changes.source_words` | = **0** | 源数据层读音变化：B2 只改数值，不改任何词在 `msp_full.txt` 中的读音；与 DAT 候选截断区分，见下 |
| `check-canary` | `STRUCT`/`CANARY`/`MANIFEST` 全 PASS | 探针零回归（Canary 是独立产物，B2 不应波及） |
| `validate`（三档） | 全部退出码 `0` | 格式零回归 |

两项读音指标必须分开报告，不得共用 `reading_changes` 一名：

| 指标 | 定义 | 实测口径 |
|:---|:---|:---|
| `reading_changes.source_words` | 源数据层：B2 对齐是否改写 `msp_full.txt` 中词的读音 | 恒为 `0`；实现只乘词频，不读写读音 |
| `effective_reading_set.dropped_words`（非 `reading_changes`） | DAT 候选层：同音桶候选位 9 溢出重排后，某词的可用读音集合变化 | §4.4 实测 `1` 条（`一撮` 的 `yizuo` 跌出前 9）；与倍率无关，B1 基线同样存在 |

> **定位变更**：按 §4.4 的实测结论，B2 已降级为**实验通道**，上表不再作为上线门禁，
> 只作为评估「某个倍率是否值得继续研究」的观测口径；正式产线不启用 B2，故无需通过。

### 4.4 真实语料实测（2026-12-10，当前 cache，2,298,436 条可写词条）

核心结论：真实语料下 `short_word_flips` 与 `rank1_flips` 均远超阈值，翻位以专名/实体词压口语词为主，属劣化而非纠偏。因此 B2 保持实验通道、默认关闭。

> [!NOTE]- 两轮实测、门禁对照与分位数明细（点击展开）
> **两轮实测**：第一轮按 (word, code) 对级锚点，第二轮改为词级锚点（§3.2 当前定义）。
>
> | 口径 | `rime-frost_base` anchors | `raw_k` | `final_k` |
> |---|---:|---:|---:|
> | 对级（已废弃） | 359,644 | 469085（46.91×） | 469021 |
> | **词级（现行）** | **359,088** | **469375（46.94×）** | **469311** |
>
> 两轮 `k` 几乎相同（46.91 vs 46.94）——因为绝大多数锚点词只有一个读音，改成词级只影响
> 多音字（约 556 个词），对整体中位数没有实质影响。
>
> `merge --freq-mode=b1` 与 `=b2` 各建 `msp_lite.dat` 后 `msp-dict diff`（词级口径）：
>
> | 门禁 | 阈值 | 实测 | 结论 |
> |---|---|---|---|
> | `churn_pct` | ≤ 12.0% | **12.32%** | ❌ 超标 0.32pt |
> | `rank1_flips` | ≤ 1.0% | **1.95%**（2920 / 150064） | ❌ 近 2 倍 |
> | `short_word_flips` | ≤ 50 | **2889** | ❌ 远超 |
> | `reading_changes.source_words` | = 0 | **0** | ✅ 对齐未改写源读音 |
> | `effective_reading_set.dropped_words` | — | **1** | 见下；DAT 候选位 9 截断，非对齐错误 |
> | `validate`（三档） | 全 `0` | b1=0、b2=0 | ✅ |
> | 耗时 | ≤ +5% | 10.90s → 10.98s（+0.8%） | ✅ |
> | 可写条数 | 不变 | 2,298,436 → 2,298,436 | ✅ |
>
> **源数据层读音变化**：对齐只乘词频，不改写 `msp_full.txt` 中任何词的读音，`reading_changes.source_words = 0`。
> 另有一条独立现象属 DAT 候选层：`一撮` 本身是多音词（`一撮盐` cuō / `一撮儿` zuǒ），
> 同音候选位 9 的溢出重排使 `yizuo` 组内序位变化、该对未进前 9，形成一条有效读音集合缺失：
>
> ```
> 一撮  移除读音 [yizuo]  新增读音 [yicuo]
> ```
>
> 该现象记为 `effective_reading_set.dropped_words = 1`，与倍率无关，B1 基线同样存在，不能算作 B2 改写读音。
>
> **`short_word_flips` 前 15 条样本**（`[拼音] 旧 → 新 [根因]`）：
>
> | # | 拼音 | 旧首位 | 新首位 | 根因 |
> |---|---|---|---|---|
> | 1 | aba | 阿爸 | 阿巴 | new_winner_added |
> | 2 | aijiu | 爱就 | 艾灸 | new_winner_added |
> | 3 | aile | 爱了 | 挨了 | reordered_existing |
> | 4 | aima | 爱吗 | 挨骂 | reordered_existing |
> | 5 | aimeili | 爱美丽 | 埃梅里 | new_winner_added |
> | 6 | aishi | 碍事 | 爱是 | new_winner_added |
> | 7 | aizheta | 爱着他 | 爱着她 | old_winner_removed |
> | 8 | ajie | 阿姐 | 阿杰 | new_winner_added |
> | 9 | ala | 啊啦 | 阿拉 | new_winner_added |
> | 10 | amei | 阿妹 | 阿梅 | new_winner_added |
> | 11 | ameng | 阿盟 | 阿蒙 | old_winner_removed |
> | 12 | anbu | 按不 | 暗部 | new_winner_added |
> | 13 | andi | 暗地 | 安迪 | new_winner_added |
> | 14 | anhe | 暗河 | 暗合 | reordered_existing |
> | 15 | anjian | 按键 | 案件 | reordered_existing |
>
> 样本的共同特征：**口语/虚词被专名压掉**（`碍事→爱是`、`按不→暗部`、`爱就→艾灸`）。
> 这是「把 frost 放大 47 倍」的直接后果——frost 的姓名/地名/实体词原本排在 ice 的口语词之下，
> 放大后反超。对输入法候选而言，这类翻位多数是**劣化**，不是纠偏。
>
> **灵敏度预研**（同一 `.cache/`，仅 ice_base ↔ frost_base 双源简化模型）：
>
> | 缩放取值 | k | top-170k 换词 |
> |---|---:|---:|
> | p25 | 15.88 | 8,953（5.3%） |
> | p50（现行） | 46.94 | 22,931（13.5%） |
> | p90 | 360.46 | 43,685（25.7%） |
>
> 即：**口径不是问题，倍率才是**。要让 churn 落进 12% 以内，需要把倍率压到 p25 一档
> （≈16×），这意味着放弃「中位数」改用「下四分位」，或把 `k_max` 收紧到 ~20×。
>
> **p25 实测（临时构建，未提交）**：把中位数换成下四分位（`idx = n×25/100`）后，
> `rime-frost_base` 的 `raw_k = 158840`（15.88×）、`final_k = 158819`（15.88×）。
>
> p25 下的完整门禁读数（同一 `.cache/`、同一基线 `msp_lite.dat`）：
>
> | # | 指标 | 阈值 | 中位数（k=46.94） | **p25（k=15.88）** | p25 判定 |
> |---:|---|---:|---:|---:|---|
> | 1 | `churn_pct` | ≤12.0% | 12.32% | **4.55%** | ✅ |
> | 2 | `rank1_flips`（占 common_pinyins） | ≤1.0% | 1.95% | **0.55%**（891/162010） | ✅ |
> | 3 | `short_word_flips` | ≤50 | 2889 | **881** | ❌ 17.6× |
> | 4 | `reading_changes.source_words` | =0 | 0 | **0** | ✅ |
> | 5 | `effective_reading_set.dropped_words` | — | 1 | **1** | 候选位 9 截断，非对齐错误 |
> | 6 | `validate` 三档 | 全 0 | 0 | **0** | ✅ |
> | 7 | `check-canary` 四维 | STRUCT/CANARY/MANIFEST 全 PASS | PASS | **PASS**（199,549 条，2 探针命中） | ✅ |
> | 8 | 耗时 / 可写条数 | ≤+5% / 不变 | +0.8% / 不变 | **11.24s vs 11.59s / 2,298,436 不变** | ✅ |
>
> p25 的 `effective_reading_set.dropped_words` 仍是同一条：`一撮` 的 `yizuo` 被 `yicuo` 取代——与倍率无关，
> 是候选位 9 溢出重排的固有行为，`reading_changes.source_words` 仍为 `0`。
>
> **结论与判定**：
>
> 按事先约定的判定线——「若 p25 下 `short_word_flips` 仍远超阈值，且前 15 条仍以专名/实体词
> 压口语词为主，则不再继续调倍率，直接降级为实验通道」——**触发方案 4**：
>
> - `short_word_flips = 881`，仍是阈值 50 的 **17.6 倍**；
> - 上表前 15 条中 5 条是专名/实体词压口语词（`阿姐→阿杰`、`啊啦→阿拉`、`阿盟→阿蒙`、
>   `按不→暗部`、`暗地→安迪`），其余是同类重排；
> - 结论：**瓶颈不是倍率**。即便压到 p25，frost 的实体词仍然会顶掉 ice 的口语词——因为
>   对齐只解决「量纲」，不解决「同一量纲下 frost 的实体词本来就比 ice 的口语词更常见」这一
>   语料结构差异。
>
> 因此：**B2 降级为实验通道（默认关闭），正式产线维持 A-safe + B1**；不再引入
> `--b2-quantile` 开关（分位数实验已证伪，增加参数只会扩大维护面）。

## 5. 已定稿参数

| # | 项目 | 定稿值 | 说明 |
|---|---|---|---|
| P1 | 默认参考源 | **`rime-ice_base.txt`** | 规模最大、P50 最高、`freq=1` 占比最低；不做「按源规模自动选」，以免随 `.cache/` 内容漂移 |
| P2 | 收缩与钳位 | **`m=50`、`k0=1.0`（10000）、`[k_min, k_max]=[0.125, 128]`** | `k0=1.0` 保证「无锚点 = 不缩放」 |
| P3 | `BuildCharWeight` 口径 | **消费 B2 对齐后频次** | 字频权重服务于扩展词打分，未对齐会让 frost 来源的字权重被系统性低估 |
| P4 | 参考源缺失 | **硬失败**（`退出码 1`），不静默降级为 b1 | 静默降级会让 CI 在缺源时产出「看似正常」但口径不同的词库 |

实现常量（`internal/pipeline/merge.go`）：`ScaleUnit=10000`、`ShrinkM=50`、`PriorK=10000`、
`KMin=1250`、`KMax=1280000`、`MaxAlignedFreq=math.MaxInt32`、`ReferenceSourceFile="rime-ice_base.txt"`。

## 6. 后续排序与纠错方向

本节记录 B2 之外的排序与纠错方向及实验准入原则；全部内容都是候选方向，不进入当前实现，不新增 AC 编号，也不构成 B2 的实现承诺。首轮实证已终止纯排名融合方向，其余方向仅作后续研究储备。公式分隔符沿用仓库已启用的 KaTeX 行内写法，比较符与占位参数用行内代码包裹，避免被 Goldmark 误解析为 HTML。

### 6.1 已验证的排序基线

`standard` 档、40 条 Canary 样本下，`b1` 默认基线全面优于 `rrf` 初始实验，后者触发高频锚点红线。

| 口径 | Top-1 | Top-3 | MRR | Win / Loss / Net | Anchor 红线 | 退出码 |
|:---|---:|---:|---:|---:|:---|---:|
| `b1`（默认） | `90.00%`（36/40） | `100.00%`（40/40） | `0.9500` | — | `0` 条 | `0` |
| `rrf`（初始实验） | `65.00%`（26/40） | `90.00%`（36/40） | `0.7654` | `2 / 14 / -12` | `anc-001`（`zhidao` → `知道` 跌至 rank 2） | `1` |

`rrf` 初始实验取 `k=60`、基础源等权 `1.0`、扩展源 `0.25`；评测口径见[校验与 Canary](validate.md)第 8 节。

### 6.2 纯 RRF 路线的终止结论

`rrf` 是 rank-only 融合：抛弃各源词频绝对值，仅用词条在源内的同音桶排名 \(r_i\) 计算融合分 \(\mathrm{RRF}(w) = \sum_i w_i / (k + r_i)\)，常数默认 \(k = 60\)。首轮实证后不再继续投入纯排名融合网格寻优，维持 `b1` 为长期默认基线，理由有三。

| 症结 | 精确口径 |
|:---|:---|
| 幂律量级丢失 | 同一来源中，排名第 1 与第 2 的单源贡献比为 `(k+2)/(k+1)`（`k=60` 时约 `1.0164`）；该公式描述单源贡献而非多源总分上限，纯 RRF 的核心局限是丢弃原始词频量级 |
| 来源相关性与凑数效应 | 33 个词库源存在继承与数据重叠，按源数量直接累加会放大重复证据，冲垮核心高频锚点（实测 `anc-001` 跌至 rank 2） |
| 处置 | `--freq-mode rrf` 仅保留为默认关闭的实验与消融通道，不作为默认候选 |

确定性边界仍按既有定义冻结：`r_i` 是源内同音桶 1-based 排名，同频采用竞赛排名 `1, 2, 2, 4`，缺失源与零频贡献计 `0`，按固定源顺序以 `float64` 累加；该确定性仅指同一实现与运行环境下的累加确定性，不宣称跨架构位级一致。同音桶全序为 RRF 分降序、有效来源数降序、拼音升序、词条的 UTF-8 字典序升序，最后映射为[二进制格式规范](format.md)的离散候选位。

### 6.3 后续候选方案

以下三项均为候选方向，不构成 B2 的实现承诺；任何一项要转为实现都须另立规格并走 §6.4 准入。

**有界跨源共识（候选实验）**：保留 `b1` 处理后的实际排序分 \(F_{b1}(w)\)，仅用独立来源家族的归一化共识分做小幅有界乘法提权 \(S(w) = F_{b1}(w) \cdot (1 + \beta \cdot C(w))\)。\(F_{b1}(w)\) 指 B1 处理后的实际排序分，不是未经清洗的原始词频；\(C(w)\) 归一化至 `[0, 1]`，按独立来源家族去重而非按 33 源直接计票；小 \(\beta\) 保护高频词不被轻易翻盘。启动前的五项前置条件依次为：先对 `b1` 失分样本做根因解剖，确认存在足够比例的「近频冲突」；固定来源家族去重映射；冻结 \(F_{b1}(w)\) 的口径；建立按拼音桶隔离的调参与保留切分；明确最小实际收益阈值。若进入实现，寻优结果须固化为常量并采用整数定点运算以保障确定性，运行时不引入模型或搜索。

**静态覆盖 patch（正式纠错能力）**：依据[架构决策记录](decisions.md) ADR-006，将 `msp-dict patch` 作为处理语言习惯偏好与头部冲突桶的正式能力，通过[patch 词库叠加](patch.md)叠加静态覆盖表。为少数偏好改动只影响定点词条，避免触发 230 万词条的全局隐性洗牌（churn）；严禁向[合并与排序](merge.md)引入运行时模型或外部推理依赖，模型只在离线环节出现。

**用户自学习词库（远期研究）**：研究 `ChsPinyinUDL.dat` 形态的用户自学习词库，作为定点覆盖之外的长期方向；当前无实现承诺。

### 6.4 实验准入与验证要求

候选方向转为默认策略须满足 ADR-007 的四条门槛，并遵守本节补充的验证要求；任一不满足即不得进入默认产线。

既有四条转正门槛（ADR-007，编号不变）：纯 Go 零新增依赖且 `msp_full.txt` 与 `.dat` 的 SHA256 逐字节一致；保留验证集相对 `b1` 的 MRR 严格提升且 Win 大于 Loss；全部锚点零红线、[校验与 Canary](validate.md)评测退出码为 `0`；经[diff 语义对比](diff.md)人工复核前 3 位互换的 Top-50 词条并留档。

| 要求 | 精确口径 |
|:---|:---|
| 固定 Canary | Canary 样本固定，仅作最终硬门禁，不参与任何参数调优 |
| 切分隔离 | Tune 与 Holdout 按完整拼音桶（`pinyin`）分组隔离，防止同桶泄漏 |
| 样本报告 | 随机真实分布样本与人工难例分别报告，不合并为单一均值 |
| 分档评测 | `lite`、`standard`、`full` 三档分别评测，不只看单档结果 |
| 指标完备 | 除 MRR 外同时报告 Top-1、Top-3、Win / Loss 与排序扰动 |
| 统计口径 | 样本规模只是数据体量，不构成充分统计保证；后续须明确最小实际收益阈值并做成对统计分析后再判定净胜 |

### 6.5 研发止损原则

止损线在准入之前生效：触发任一条即停止全局公式优化，转由 `msp-dict patch` 定点覆盖，或推进[用户自学习词库](#63-后续候选方案)的远期研究。

| 触发条件 | 处置 |
|:---|:---|
| 保留验证集上无显著净收益 | 停止全局公式优化 |
| Top-3 下降 | 停止全局公式优化 |
| 触发任一 Anchor 红线 | 停止全局公式优化 |
| 两轮独立验证不达标 | 停止全局公式优化 |

---

## 7. 验收矩阵（AC-B2）

> 本节记录 B2 实验通道的实现验收情况。AC-B2 全部通过仅代表算法实现符合规格，不代表真实语料评测通过，也不构成进入正式产线的依据；真实语料评测结论以 §4.4 为准。

> 15 条全部落地为单测（`internal/pipeline/b2_ranking_test.go`，CLI 侧另见 `cmd/msp-dict/pipeline_crawl_test.go`）。
> **注意**：AC-B2-15 只断言结构项；真实语料的 `churn_pct` / `rank1_flips` 阈值实测未达标，见 §4.4。

| 编号 | 场景 | 预期 | 测试定位 |
|---|---|---|---|
| AC-B2-01 | 默认 `b1` 零变更 | 默认与显式 `b1` 的 `msp_full.txt` 逐字节一致；meta 无 `freq_alignment` | ✅ `b2_ranking_test.go#TestAC_B2_01_DefaultB1Unchanged` |
| AC-B2-02 | 非法 `--freq-mode` | `b3`/`B2`/带空格等 → 报错并列合法值；CLI 退出码 `2` 且不写产物 | ✅ `b2_ranking_test.go#TestAC_B2_02_InvalidFreqMode`、`pipeline_crawl_test.go#TestCLIDownloadAndCrawlOfflineBranches` |
| AC-B2-03 | 词级锚点 + 中位比值 | 同源同词多音只算 1 个锚点、频次取源内最大值；奇数锚点取正中间值 | ✅ `b2_ranking_test.go#TestAC_B2_03_MedianOddAndWordLevelAnchors` |
| AC-B2-04 | 偶数锚点中位数 | 中间两值整数平均，向下取整（1.5→1、3.5→3） | ✅ `b2_ranking_test.go#TestAC_B2_04_MedianEvenFloors` |
| AC-B2-05 | 经验贝叶斯收缩 | n=1 → 10196；n=10 严格介于先验与 raw 之间；n=10000 与 raw 差 ≤100；n=0 → 先验 | ✅ `b2_ranking_test.go#TestAC_B2_05_Shrinkage` |
| AC-B2-06 | 上下限钳位 | 超大 → `k_max`，过小 → `k_min`，1.0 不变 | ✅ `b2_ranking_test.go#TestAC_B2_06_ClampBoundaries` |
| AC-B2-07 | 定点确定性 | 同输入两次运行 `msp_full.txt` 逐字节一致 | ✅ `b2_ranking_test.go#TestAC_B2_07_Determinism` |
| AC-B2-08 | `n == 0` 降级 | `prior_used=true`、`applied=false`、`final_k=k0`、频次不变 | ✅ `b2_ranking_test.go#TestAC_B2_08_ZeroAnchorsUsesPrior` |
| AC-B2-09 | B1 常量源豁免 | 三源 `role="exempt"`，频次仍为 1 | ✅ `b2_ranking_test.go#TestAC_B2_09_ConstantSourcesExempt` |
| AC-B2-10 | 参考源缺失 | 对齐函数报错；端到端 `RunMerge` 失败 | ✅ `b2_ranking_test.go#TestAC_B2_10_MissingReferenceFails` |
| AC-B2-11 | 零频与保底 | `f=0` 保持 0（不写盘）；`f=1` 缩放后 ≥1 | ✅ `b2_ranking_test.go#TestAC_B2_11_ZeroAndFloor` |
| AC-B2-12 | 溢出保护 | 极大值钳到 `MaxAlignedFreq`，不回绕为负 | ✅ `b2_ranking_test.go#TestAC_B2_12_OverflowGuard` |
| AC-B2-13 | meta 审计字段 | b2 全字段（`raw_k`/`final_k` 数值）；参考源 `role=reference`；豁免源省略 `raw_k` | ✅ `b2_ranking_test.go#TestAC_B2_13_MetaAuditFields` |
| AC-B2-14 | 行格式兼容 | 仍为 4 列 TSV，来源列取值集合不变 | ✅ `b2_ranking_test.go#TestAC_B2_14_LineFormatCompatible` |
| AC-B2-15 | B1↔B2 diff 结构门禁 | 两档 `validate` 退出码 0；合成夹具下读音变更 0、条数集合不变 | ✅ `b2_ranking_test.go#TestAC_B2_15_RegressionStructural`（真实语料的 churn/rank1 阈值见 §4.4，尚未达标） |
