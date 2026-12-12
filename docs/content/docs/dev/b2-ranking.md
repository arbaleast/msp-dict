---
title: "受控 B2 跨源词频对齐规格（草稿）"
linkTitle: "B2 频次对齐实验"
weight: 120
description: "跨源词频对齐实验通道：算法、实测数据与判定（默认关闭）"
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

预研测算（当前 `.cache/`，词级锚点 n=576,487，中位比值 **12.98**）：把 frost 按
12.98 对齐后，lite 20 万档基础槽位（约 17 万条）换词 **14,894 条 ≈ 8.8%**。
这就是 B2 的收益规模，也是它必须可回退的原因。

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
| 额外内存 | 锚点表 ≤ 锚点条数 × 24 B（`(word,code)` 键 + 2 int） | 实测最大 57.6 万锚点 ≈ 14 MB |
| 额外耗时 | ≤ 全流程的 5%（参考基线：完整 `merge` 在 220 万行输入下约数秒） | 需在实现时实测并写入提交说明 |
| 确定性 | 同一输入两次运行 `msp_full.txt` SHA-256 必须相同；linux/amd64 与 windows/amd64 交叉编译产物同哈希 | `go test` 内固定用例 + CI 双平台 |

### 4.3 B1 vs B2 的量化观测项（实验通道的评估口径，非上线门禁）

以「B1 产出的 `msp_lite.dat`」为 old、「B2 产出的 `msp_lite.dat`」为 new：

| 门禁 | 阈值 | 理由 |
|---|---|---|
| `churn_pct` | ≤ **12.0%** | 预研测算 8.8%，留 ~35% 余量；超 12% 说明对齐把词表洗牌过头 |
| `rank1_flips`（同音首位漂移） | ≤ **1.0% of common_pinyins** | 首位是用户感知最强的位置 |
| `short_word_flips` | ≤ **50**（绝对值） | 短词（≤3 字）漂移直接影响日常打字 |
| `reading_changes.total_words` | = **0** | B2 不应改变任何词的读音 |
| `check-canary` | `STRUCT`/`CANARY`/`MANIFEST` 全 PASS | 探针零回归（Canary 是独立产物，B2 不应波及） |
| `validate`（三档） | 全部退出码 `0` | 格式零回归 |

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
> | `reading_changes` | = 0 | **1** | ❌ 见下 |
> | `validate`（三档） | 全 `0` | b1=0、b2=0 | ✅ |
> | 耗时 | ≤ +5% | 10.90s → 10.98s（+0.8%） | ✅ |
> | 可写条数 | 不变 | 2,298,436 → 2,298,436 | ✅ |
>
> **读数变更（全部 1 条）**：
>
> ```
> 一撮  移除读音 [yizuo]  新增读音 [yicuo]
> ```
>
> `一撮` 本身是多音词（`一撮盐` cuō / `一撮儿` zuǒ）。该读音的丢失来自同音候选位 9 的溢出
> 重排（`yizuo` 组内序位变化导致该对未进前 9），不是对齐算法读写错误。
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
> | 4 | `reading_changes` | =0 | 1 | **1** | ❌ |
> | 5 | `validate` 三档 | 全 0 | 0 | **0** | ✅ |
> | 6 | `check-canary` 四维 | STRUCT/CANARY/MANIFEST 全 PASS | PASS | **PASS**（199,549 条，2 探针命中） | ✅ |
> | 7 | 耗时 / 可写条数 | ≤+5% / 不变 | +0.8% / 不变 | **11.24s vs 11.59s / 2,298,436 不变** | ✅ |
>
> p25 的 `reading_changes` 仍是同一条：`一撮` 的 `yizuo` 被 `yicuo` 取代——与倍率无关，
> 是候选位 9 溢出重排的固有行为。
>
> **结论与判定**：
>
> 按事先约定的判定线——「若 p25 下 `short_word_flips` 仍远超阈值，且前 15 条仍以专名/实体词
> 压口语词为主，则不再继续调倍率，直接降级为实验通道」——**触发方案 4**：
>
> - `short_word_flips = 881`，仍是阈值 50 的 **17.6 倍**；
> - 前 15 条中 8 条是专名/实体词压口语词（`阿姐→阿杰`、`啊啦→阿拉`、`阿盟→阿蒙`、`按不→暗部`、
>   `暗地→安迪`、`按你→安妮`、`八寸→八村`、`把儿→巴尔`、`拔河→巴赫`），其余是同类重排；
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

## 6. 后续候选方案与转正门槛

本节记录 B2 之外的候选方向与转正判据；这些内容都是**提案**，不进入当前实现，也不新增 AC 编号。公式分隔符为仓库已启用的 KaTeX 行内写法，比较符与占位参数均用行内代码包裹。

### 6.1 候选演进方向

**RRF（倒数排名融合）**：抛弃各源原始词频的绝对值，仅用词条在各源内的相对排名 \(r_i\) 计算融合分 \(\mathrm{RRF}(w) = \sum_i w_i / (k + r_i)\)，常数默认 \(k = 60\)。它纯数学、100% 确定性，能从根上消除多源量纲失衡，比当前的中位数比值更稳健。数学与确定性边界写死如下。

| 边界 | 精确口径 |
|---|---|
| 排名作用域 | \(r_i\) 是词条在源 \(i\) **同音桶内的 1-based 排名**，不是全库全局排名；同音桶按归一化拼音分组 |
| 同频并列 | 同源同桶内原始词频相同时采用标准竞赛排名 \(1, 2, 2, 4\)，即排名等于 1 加上严格高于该词频的词条数，避免字典序干扰初始分 |
| 缺失源与零频 | 源 \(i\) 未收录该词，或该词在该源中词频等于零时，源 \(i\) 的贡献计为 `0`（跳过累加，不分配虚拟末位） |
| 浮点确定性 | 按固定源枚举顺序以 `float64` 累加，消除浮点结合律差异；源顺序固定为 `BaseFiles` 加 `ExtendedSources` 的原始次序 |
| 全序兜底 | 同音桶最终排序全序为：RRF 分降序、有效来源数降序、归一化拼音升序、词条 UTF-8 字典序升序，最后按[二进制格式规范](format.md)映射为 `mschxudp` 离散候选位 |

**离线权重寻优**：基于[校验与 Canary](validate.md)的偏好样本集，离线用网格搜索或轻量 LTR 求得各源最优权重常量，再把常量硬编码回 Go 流水线。运行时不引入模型或搜索，保持标准库与确定性。防过拟合约束写死如下。

| 约束 | 精确口径 |
|---|---|
| 样本切分 | 样本至少切分为调参集与保留验证集，建议比例 `7:3`；严禁在全量样本上直接拟合权重 |
| 锚点定位 | `anchor` 锚点样本仅作硬门禁约束，不参与目标函数优化 |
| 权重符号 | 所有 \(w_i \ge 0\)；基准源权重锚定为 `1.0`；扩展源设权重上限，必须小于 `1.0` |
| 固化方式 | 寻优结果固化为 Go 源码常量，评审时连同切分比例与验证集指标一并留档 |

**头部冲突桶静态覆盖（正交边界）**：若未来探索用语言模型离线重排高频同音冲突桶，产出物必须收敛为静态覆盖表，并通过[patch 词库叠加](patch.md)机制叠加。**严禁**向[合并与排序](merge.md)引入运行时模型或外部推理依赖；模型只在离线环节出现，不进入构建主链路。

### 6.2 转正准入门槛

实验通道升级为默认策略，需同时满足以下四条。

| # | 门槛 | 量化判定口径 |
|---|---|---|
| 1 | 纯 Go 与确定性 | 零新增外部依赖；相同输入下 `msp_full.txt` 与 `.dat` 的 SHA256 逐字节一致 |
| 2 | 量化指标净胜 | 保留验证集相对 `b1` 基线满足 MRR 严格提升，且 Win 大于 Loss（净胜为正） |
| 3 | 锚点零退步 | 全部 `anchor` 锚点零红线触发，[校验与 Canary](validate.md)评测退出码等于 `0` |
| 4 | 人工抽检通过 | 通过[diff 语义对比](diff.md)人工复核前 3 位发生互换的 Top-50 词条，确认无明显生僻词劫持首选并留档 |

---

## 7. 验收矩阵（AC-B2）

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
