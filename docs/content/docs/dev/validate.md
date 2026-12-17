---
title: "词库校验与 Canary 规格"
linkTitle: "校验与 Canary"
weight: 70
description: "validate 结构/内容校验、check-canary 四维与退出码契约（AC-V01～V08）"
aliases: ["/docs/specs/validate/", "/docs/dev/canary-testing/"]
---

> 状态：**已实现** — `validate`、`check-canary` 主体校验、`--json` 错误上抛与 Canary manifest 原子写均已落地；AC-V07 为 workflow-only 如实口径，逐条状态见 §8。
> 本文是阶段 4 的唯一硬规格；实机操作与探针说明已并入本文[第 7 节](#7-操作手册与排障)，二进制格式以 [format.md](format.md) 为准。

---

## 1. 定位与边界

本节界定校验阶段的职责，以及它与 diff、格式规格的分工。

### 1.1 定位

阶段 4 负责回答两个问题：

1. `validate`：这个 `.dat` 是不是 Windows 微软拼音能导入的合法 `mschxudp` 文件。
2. `check-canary`：带探针的独立产物是否结构合法、探针齐全、manifest 自洽。

### 1.2 非目标

- **不做两版语义对比**：`diff` 的换血率、Rank-1 漂移与门禁见 [diff.md](diff.md)。
- **不定义字节布局**：Header、偏移表、记录字段以 [format.md](format.md) 为准。
- **不验证 Windows 实际加载**：`[WINDOWS]` 维度恒为 `PENDING`，只能实机确认。
- **不生成探针词库**：探针注入属于阶段 3 的 `build-releases --with-canary`。
- **不做修复**：校验只报告问题，不改写输入文件。
- **文档分工**：[format.md](format.md) 负责字节布局；[diff.md](diff.md) 负责语义对比；本文[第 7 节](#7-操作手册与排障) 负责实机验活；[build.md](build.md) 负责五阶段总览。

---

## 2. 结构总览

校验由结构检查、内容检查与 Canary 四维共同组成。

```mermaid
flowchart TD
  A[读取 .dat] --> B{文件头与魔数}
  B -- 失败 --> F[format 问题]
  B -- 通过 --> C{偏移表与词条边界}
  C -- 越界或截断 --> X[corruption 问题]
  C -- 通过 --> D{词条内容与候选位}
  D -- 违规 --> Y[content 问题]
  D -- 通过 --> Z[validate 通过 exit 0]
  F --> P[退出码 2]
  X --> Q[退出码 3]
  Y --> R[退出码 4]
  Z --> CA[check-canary 读取 DAT 与 manifest]
  CA --> S[STRUCT 结构与内容]
  CA --> K[CANARY 探针位置与值]
  CA --> M[MANIFEST 摘要、计数与 Schema]
  CA --> W[WINDOWS 实机加载 PENDING]
  S --> AUTO{自动维度全通过?}
  K --> AUTO
  M --> AUTO
  AUTO -- 是 --> OK[check-canary exit 0]
  AUTO -- 否 --> NG[check-canary exit 1]
```

| 命令 | 输入 | 输出 |
|---|---|---|
| `validate` | 单个 `.dat` | 文本或 JSON 报告，退出码 `0/2/3/4` |
| `check-canary` | `.dat` + manifest JSON | `STRUCT`/`CANARY`/`MANIFEST`/`WINDOWS` 四维报告，退出码 `0/1/2` |

---

## 3. validate CLI 契约

`[稳定契约]`

`validate` 是结构、损坏与内容三层检查的统一入口。

### 3.1 CLI 参数

| 参数 | 默认 | 语义 |
|---|---|---|
| `<file.dat>` | 必填 | 待校验文件 |
| `--json` | `false` | 输出 JSON 报告 |
| `--n` | `5` | 每类问题展示的样本数 |
| `--strict` | `false` | 将仅含 warning 的报告升级为退出码 `4` |

多参数调用独立执行。

```bash
msp-dict validate msp_lite.dat --json --n 10
msp-dict validate msp_lite.dat --strict
```

### 3.2 检查层次与退出码

| 层 | 典型检查 | 问题类别 | 退出码 |
|---|---|---|---|
| 文件头 | 文件过小、魔数、flag、version、偏移表起点、保留区、时间戳高位 | `format` | `2` |
| 结构 | 词条数上界、`phrase_start` 公式、`phrase_end` 越界、偏移表截断、首项非 0、偏移非单调 | `corruption` | `3` |
| 内容 | 记录魔数、`+0x07`、UTF-16LE、拼音合法性、候选位 `1..9`、空词条 | `content` | `4` |
| 通过 | 无 error，允许 warning | — | `0` |

**优先级**：`format > corruption > content`。同一文件同时命中多层时，返回编号最小的非零退出码。

### 3.3 JSON 报告

`--json` 输出包含 `path`、`file_size`、`phrase_count`、`parsed_entries`、`exit_code`、`verdict`、`stats`、`issues`。`issues[]` 的 `category` 取 `format` / `corruption` / `content`，`severity` 取 `error` / `warning`。

> [!IMPORTANT]
> `--json` 序列化失败必须返回退出码 `1`，不得输出空内容或半截 JSON。

### 3.4 边界与现状限制

| 情形 | 当前行为 |
|---|---|
| 文件小于 64 字节 | `format` / `too_small`，退出码 `2` |
| 非 `mschxudp` 容器 | `format` / `bad_magic`，附容器类型提示 |
| 词条数超过文件可容纳偏移表 | `corruption` / `count_too_large`，提前返回 |
| 尾部多余字节 | `corruption` / `trailing_data`，warning |
| 空词库 | `content` / `empty_dictionary`，warning |
| manifest 缺失/损坏 | `MANIFEST` 维度 FAIL，退出码 `1` |
| `WINDOWS` | 恒 `PENDING`，退出码不受影响 |

> [!IMPORTANT]
> 校验器不得因损坏输入 panic。所有切片、偏移与记录长度都必须先做边界检查，再读取。

---

## 4. check-canary 契约与四维诊断

`[稳定契约]`

`check-canary` 核验带探针的独立产物，不替代 `validate` 的结构检查。

### 4.1 CLI 参数

| 参数 | 默认 | 语义 |
|---|---|---|
| `<file.dat>` | 必填 | Canary 词库 |
| `--manifest <file.json>` | 必填 | 与 DAT 配套的 manifest |
| `--json` | `false` | 输出 JSON 报告 |

```bash
msp-dict check-canary msp_lite_canary.dat --manifest msp_lite_canary.json
```

### 4.2 四维判定

四维互不替代；任一自动维度 error 即失败。

| 维度 | 检查内容 | 失败影响 |
|---|---|---|
| `STRUCT` | 复用 `validate` 的结构/内容检查 | 任一 error → 该维 FAIL |
| `CANARY` | 探针是否按预期落在词条区、拼音与词条是否匹配、候选位/偏移是否与 manifest 一致 | 缺失/错位 → FAIL |
| `MANIFEST` | manifest Schema、`sha256`、`file_size`、三类计数 | 不一致 → FAIL |
| `WINDOWS` | 微软拼音是否实际加载 | 恒 `PENDING`，不参与 `OK()` 与退出码；文本报告必须展示 |

退出码：`0` 前三维通过；`1` 任一自动维度失败；`2` 参数错误。

> [!IMPORTANT]
> `WINDOWS=PENDING` 永不参与 `OK()` 与退出码。任何把 `PENDING` 当失败的实现都会让 CI 永久红。

### 4.3 manifest 契约

| 字段 | 类型 | 约束 |
|---|---|---|
| `format` | string | 固定 manifest 格式标识 `msp-dict-canary-manifest/1` |
| `profile` | string | 档位名 |
| `generated_at` | string | RFC3339 |
| `dat_file` | string | DAT 文件名 |
| `sha256` | string | 64 位小写 hex，与 DAT 字节一致 |
| `file_size` | number | DAT 字节数 |
| `selected_entry_count` | number | 构建时选中的普通词条数 |
| `normal_entry_count` | number | 总记录数减探针数 |
| `canary_entry_count` | number | 实际定位到的探针数 |
| `total_entry_count` | number | DAT 物理记录总数 |
| `probes` | array | 每个探针的 `pinyin`、`word`、`rank`、`physical_index`、`byte_offset` 与是否命中 |

`probes[]` 的 `rank` 是最终候选位 `1..9`，不是源词频。manifest 的示例与字段语义见 §7.4。

> [!IMPORTANT]
> manifest 必须走同目录 `.part` 临时文件 + 原子 `os.Rename`；不得直接覆盖目标文件（AC-V04）。

---

## 5. 当前实现参考

`[当前实现]`

- 实现入口：`internal/mschxudp/validator.go`、`internal/mschxudp/canary.go`、`cmd/msp-dict/main.go`（`validate` 与 `check-canary` 命令）。
- 报告对象：`DatValidator.Validate`、`Report.ExitCode()`、`Report.FormatText`、`Report.ToJSONMap`；四维结果由 `CanaryReport.OK()` 汇总，`WINDOWS` 不参与 `OK()`。
- Canary 实现：`DefaultProbes` / `ResolveProbes` 解析默认与自定义探针；`BuildManifest` 回读最终 DAT 并按真实物理位置生成 manifest；`WriteManifest` 走同目录 `.part` + `os.Rename`。
- `--json` 输出路径检查 `MarshalJSONIndent` 错误并返回退出码 `1`；编码失败时不写空报告。
- `validate` 目前整文件读入（`os.ReadFile`），220 万级 full 档峰值内存较高；这是现状而非稳定性契约。

---

## 6. Canary 排序量化指标

本节定义用于评估排序策略优劣的样本集与指标，供[后续候选方案与转正门槛](b2-ranking.md) 引用；这些指标是评估口径，不新增 AC 编号。公式分隔符为仓库已启用的 KaTeX 行内写法，比较符与占位参数均用行内代码包裹。

### 6.1 .dat 排位读取口径

评测直接解析最终 `.dat` 产物，覆盖 `mschxudp` 离散候选位 `rank` 的量化效果。同音桶内按 `rank` 升序排列，相同 `rank` 保持文件中的原始顺序；排名从 `1` 开始，未命中该词时计为 `0`。该口径保证评测看到的候选位次与微软拼音实际候选顺序一致。

### 6.2 样本集分层

| 类别 | 构成 | 检验目标 |
|---|---|---|
| 高频刚需锚点 | 日常高频双字/三字词 | 稳定落在同音桶 Top-1 或 Top-2 |
| 跨源对抗用例 | 日常词与扩展源（`zhwiki`、`moegirl`、`tencent`）高计数专有名词的同音冲突对 | 检验词频通胀抑制效果 |
| 高冲突音节样本 | 同音词密集的头部拼音 | 检查前 5 位是否混入生僻词或脏词 |
| 多音字与长短词边界 | 常见读音与罕见专名、长词与短词并存 | 验证常见读音优先，常规词不被罕见专名反超 |

### 6.3 评估指标与回归红线

| 指标 | 定义 | 用途 | 门禁口径 |
|---|---|---|---|
| Top-1 / Top-3 命中率 | 期望首选词落在同音桶第 1 位或前 3 位的比例 | 衡量首选直出率与翻页成本 | 越高越好，作为辅助观测 |
| MRR（平均倒数排名） | 期望词排名 \(r\) 取倒数 \(1 / r\) 后求均值，即 \(\mathrm{MRR} = (1 / |Q|) \cdot \sum_{q \in Q} 1 / r_q\) | 放大前排位次变动权重，作为综合排序主指标 | 候选策略须相对 `b1` 基线正向提升 |
| Win / Loss / Tie 净胜率 | 对比候选策略与基线，统计样本排名上升、下降、持平的数目 | 判断是否为全局优化而非局部挪动 | Win/Loss 净胜率为正 |
| 高频锚点回归红线 | 任一高频刚需锚点跌出 Top-3，或退步超过 2 位 | 守住日常输入的核心体验 | **硬门禁**，触发即判定该轮排序实验不通过 |

### 6.4 样本集 JSON Schema

样本集为单一 JSON 文件，字段契约如下。

| 字段 | 层级 | 类型 | 必填 | 约束 |
|---|---|---|---|---|
| `version` | 顶层 | 整数 | 是 | 当前固定为 `1`，其余值按配置错误中止 |
| `cases` | 顶层 | 数组 | 是 | 非空；每条为一个用例对象 |
| `id` | 用例 | 字符串 | 是 | 全局唯一，重复按配置错误中止 |
| `category` | 用例 | 字符串 | 是 | 枚举 `anchor` / `adversarial` / `high_conflict` / `boundary`，非法值中止 |
| `pinyin` | 用例 | 字符串 | 是 | 归一化后拼音，不得为空 |
| `expected` | 用例 | 字符串 | 是 | 期望词条，不得为空 |
| `max_rank` | 用例 | 正整数 | 否 | 仅 `anchor` 生效；未填或小于等于零时默认 `3` |
| `note` | 用例 | 字符串 | 否 | 人工说明，不参与计算 |

校验规则：`id` 不可重复、`cases` 不可为空、非法 `category` 或空字段一律按配置错误中止，不进入评测。最小 JSON 示例如下，仓库示例样本见 `testdata/canary_ranking.json`。

```json
{
  "version": 1,
  "cases": [
    {"id": "anc-001", "category": "anchor", "pinyin": "zhidao", "expected": "知道", "max_rank": 1}
  ]
}
```

### 6.5 单产物与双产物评测口径

| 模式 | 输入 | 输出与校验 |
|---|---|---|
| 单产物 | 仅候选 `.dat` | 输出总体及各 `category` 的 `Total`、`Top-1`、`Top-3`、`MRR`（未命中贡献 `0`）；执行 `anchor` 的 `max_rank` 红线校验 |
| 双产物对比 | 基线 `.dat` 加候选 `.dat` | 在单产物输出之上额外输出 `Win`、`Loss`、`Tie`、`Net`；从无到有计 `Win`，从有到无计 `Loss`，双方均命中时候选排名更靠前计 `Win`、相等计 `Tie`、更靠后计 `Loss`；Net 为 Win 减 Loss；叠加相对基线退步超过 `2` 位的红线校验 |

所有红线仅对 `anchor` 类别生效，失败明细逐条输出到标准错误，包含用例 `id`、`pinyin`、`expected` 与具体排名变化。

### 6.6 退出码契约

| 退出码 | 含义 |
|---:|---|
| `0` | 评测完成且零红线触发 |
| `1` | 触发至少一条高频锚点回归红线，失败明细输出至标准错误 |
| `2` | 参数非法、样本集 Schema 校验失败，或 `.dat` 读取与解析失败 |

### 6.7 排序门禁与 canary-eval

`canary-eval` 是独立评测命令，用示例样本集量化候选 `.dat` 的排序质量，并按高频锚点红线给出门禁结论。指标定义见[评估指标与回归红线](#63-评估指标与回归红线)，退出码见[退出码契约](#66-退出码契约)。

编译后运行，参数如下。

```bash
go build -o .tmp/canary-eval ./cmd/canary-eval
.tmp/canary-eval --cand .tmp/dist/msp_standard.dat \
  --base .tmp/dist_prev/msp_standard.dat --cases testdata/canary_ranking.json
```

| 参数 | 默认 | 语义 |
|---|---|---|
| `--cand` | 必填 | 候选 `.dat` 路径，缺失即以退出码 `2` 中止 |
| `--base` | 空 | 基线 `.dat` 路径；给出时进入双产物对比，输出 Win/Loss/Tie/Net |
| `--cases` | `testdata/canary_ranking.json` | 样本集 JSON，Schema 见[样本集 JSON Schema](#64-样本集-json-schema) |

单产物评估省略 `--base`，只输出总体与分组的 Top-1/Top-3/MRR；红线明细逐条写到标准错误，前缀 `[RED-LINE]`，触发任一即退出码 `1`。样本集仓库示例在 `testdata/canary_ranking.json`，后续候选方案的实证对照见 [b2-ranking.md](b2-ranking.md)。

> [!NOTE]
> `canary-eval` 只评估 `.dat` 的候选位次，不验证 Windows 是否真正加载；实机验活仍走[操作手册](#7-操作手册与排障) 的 Canary 闭环。

---

## 7. 操作手册与排障

> 目标：回答一个静态校验无法回答的问题——**`.dat` 真的被微软拼音加载了吗？**

> [!IMPORTANT]
> `[WINDOWS]` 维度恒为 `PENDING`，只能由人工在 Windows 实机确认。Go 侧与 CI 全绿只代表「文件侧没问题」，不代表 Windows 已加载。

### 7.1 为什么需要探针

Windows 的「用户自定义短语」导入有三种结局，而前两种在 Go 侧看起来完全一样：

| 结局 | `msp-dict validate` | Windows 表现 |
|---|---|---|
| 导入成功且生效 | 通过 | 打字能出候选 |
| 导入成功但被静默截断 | 通过 | 只有前一部分词生效 |
| 导入被拒绝 | 通过（文件本身合法） | 弹「文件格式错误或已损坏」 |

Canary 构建把两条**可辨识的探针**写进词库的首尾区域，导入后在记事本里盲打探针拼音：

- 两条都能打出来 → 头尾都加载成功；
- 只能打出靠前那条 → 尾部被静默截断；
- 两条都打不出来 → 词库没生效（入口选错或导入被忽略）。

### 7.2 默认探针

探针刻意使用**合法的汉语拼音音节组合**（如 `cikutanzhen` 可切分为 `ci ku tan zhen`），避免 `mspdicttest` 这类非拼音串被微软拼音的全拼切分器忽略，造成假阴性。

| 探针 | 拼音 | 候选词 | 物理位置 |
|---|---|---|---|
| 头部探针 | `cikutanzhen` | 词库探针已生效 | 拼音字典序靠前 |
| 尾部探针 | `zuiweitan` | 词库尾部已生效 | 拼音字典序靠后 |

两条探针的源词频设为极大值，保证在 `frequency` 模式下候选位为 1。具体落点是第几条记录不固定（随档位与词条数变化），以构建后 manifest 的 `physical_index` / `byte_offset` 为准，不要记死数字。

### 7.3 生成 Canary 产物

正式产物（`msp_lite.dat` 等）**永远不含探针**。Canary 是独立文件，不会覆盖正式产物。

```bash
# 只生成 msp_lite_canary.dat + .json（CI 用这个，最快）
msp-dict build-releases --input .tmp/msp_full.txt --profiles lite \
  --with-canary --canary-only --summary build_summary_canary.json

# 不带 --canary-only 时，会连正式三档一起重建，再额外产出 Canary
msp-dict build-releases --input .tmp/msp_full.txt --profiles lite --with-canary

# 单文件构建（不走发布脚本）
msp-dict build .tmp/msp_full.txt -o .tmp/msp_lite_canary.dat \
  --profile lite --with-canary --manifest .tmp/msp_lite_canary.json
```

自定义探针（`--canary-pinyin` 与 `--canary-word` 必须成对、可重复）：

```bash
msp-dict build .tmp/msp_full.txt -o .tmp/probe.dat --profile lite --with-canary \
  --canary-pinyin cikutanzhen --canary-word 词库探针已生效 \
  --canary-pinyin zuiweitan  --canary-word 词库尾部已生效
```

#### 7.3.1 v 别名 jv 探针

`--v-alias` 生成的别名是非标准音节（`jv/qv/xv/yv`），恰好落在「探针必须是合法拼音音节」这条经验的反面。因此必须单独实机验证，不能拿默认探针的结论代替：

```bash
msp-dict build .tmp/msp_full.txt -o .tmp/valias_canary.dat --with-canary --v-alias \
  --canary-pinyin jv --canary-word 微软探针甲 \
  --canary-pinyin ju --canary-word 微软探针乙
```

判读顺序：

1. 打 `ju` 出「微软探针乙」→ 文件确实被加载（排除整库未生效）；
2. 打 `jv` 出「微软探针甲」→ 引擎会匹配 `jv` 记录。不出则说明该类 code 只被存储不被匹配；
3. 同一词同时写 `ju` 与 `jv` 时打 `jv`，确认是否出现**重复候选**（客户端自带 `jv→ju` 映射时会重复）；
4. 设置页「导出」回环后跑 `check-canary`，确认 `jv` 记录未被 Windows 改写或丢弃。

> [!NOTE]- 16 个 v 别名码位的实机结论
> 2026-12-11 实机结论：全部 16 个 v 别名码位已被微软拼音正确匹配并生效——`jv/qv/xv/yv` 及派生码位 `jve/jvan/jvn`、`qve/qvan/qvn`、`xve/xvan/xvn`、`yve/yvan/yvn`。`v2026.12.11` 的 `msp_*-valias.dat` 已随 Release 正式发布，v 别名轨已转正、变体小节不再带实验性标注。该结论覆盖当次客户端版本；`[WINDOWS]` 维度在自动检查中仍恒为 `PENDING`，换客户端大版本时建议按本节复验。

### 7.4 Manifest

构建完成后会回读最终二进制，按真实物理位置写 manifest（下面是**示意值**，词条数与索引随档位、词源变化，以实际生成的文件为准）：

```json
{
  "format": "msp-dict-canary-manifest/1",
  "profile": "lite",
  "generated_at": "2026-12-11T00:00:00Z",
  "dat_file": "msp_lite_canary.dat",
  "sha256": "afb164c79faeb5ae07ff522f559da44af46a6c3169357be1330e7148c9afadfa",
  "file_size": 890328,
  "selected_entry_count": 19990,
  "normal_entry_count": 19990,
  "canary_entry_count": 2,
  "total_entry_count": 19992,
  "probes": [
    {"pinyin": "cikutanzhen", "word": "词库探针已生效", "rank": 1,
     "physical_index": 2049, "byte_offset": 162540},
    {"pinyin": "zuiweitan", "word": "词库尾部已生效", "rank": 1,
     "physical_index": 19851, "byte_offset": 884666}
  ]
}
```

- `physical_index`：零基 Offset Table 索引，即文件中的第几条记录。
- `byte_offset`：该记录在文件中的绝对起始字节（`phrase_start + offset`）。
- `rank`：**最终候选位**（1～9），不是源词频。

### 7.5 四维检查入口

```bash
msp-dict check-canary msp_lite_canary.dat --manifest msp_lite_canary.json
```

四维定义、检查内容与失败影响统一见 §4.2。`[STRUCT]`/`[CANARY]`/`[MANIFEST]` 全绿而 `[WINDOWS]` 仍是 `PENDING` 时，退出码为 `0`——这只代表「文件侧没问题」，**不代表 Windows 已加载**。

### 7.6 Windows 实测闭环

1. 把 `msp_lite_canary.dat` 导入「用户自定义短语」：
   设置 → 时间和语言 → 语言和区域 → 中文(简体，中国) … → 语言选项 →
   微软拼音 … → 键盘选项 → 词库和自学习 → **添加或编辑自定义短语** → 导入。
2. 打开记事本，盲打 `cikutanzhen`，应出现「词库探针已生效」；再盲打 `zuiweitan`，应出现「词库尾部已生效」。
3. 回到同一页面点 **导出**，得到 Windows 写回的 `.dat`，再跑一次：

   ```bash
   msp-dict check-canary <导出的.dat> --manifest msp_lite_canary.json
   ```

   探针仍在、词条数不减少 = Windows 没有静默截断。

#### 7.6.1 结果解读

| 现象 | 结论 | 下一步 |
|---|---|---|
| 两条探针都出候选 | 头尾都加载成功 | 正常，可放心使用 `msp_lite.dat` |
| 只有 `cikutanzhen` 出候选 | 尾部被静默截断 | 降低词条数（`--limit 10000`）后重试 |
| 两条都不出 | 词库未生效 | 确认走的是「添加或编辑自定义短语 → 导入」，不是「导入自学习词汇」 |
| 导出文件里探针缺失 | Windows 已丢弃 | 同上，按截断处理 |

### 7.7 边界与限制

> [!NOTE]- 边界与限制的完整清单
> 1. 探针依赖「同拼音按词频排序」的 `frequency` 模式。`--rank-mode position` 不做 Canary。
> 2. `full` 档没有词条上限，不生成 Canary。Canary 只针对 `lite` / `standard`。
> 3. 探针词条会计入 profile 上限，先给普通词条预留 `limit - 探针数` 个名额。未开 `--v-alias` 时可保证不突破；开启后别名在选词后追加，只预留探针数、不预留别名，总量可能超过档位上限（见 [build.md](build.md) 的 AC-B13 提醒）。
> 4. Canary 构建同样走完整清洗与序列化路径，探针不会被去重逻辑误删，有单元测试守护。

### 7.8 CI 中的位置

CI 的构建步骤先生成正式三档，再生成 `--with-canary --canary-only` 的独立产物；随后逐档执行 `validate` 检查正式 DAT，再执行 `check-canary`。`check-canary` 非 0 退出即阻断后续发布步骤。

1. 三档正式 DAT、canary DAT/JSON 与构建摘要作为 Actions artifact 上传（保留 30 天）。
2. canary 不发布到 Release；主线附件为三个正式 DAT 加 `SHA256SUMS`，`build_valias=true` 时再追加三档 `*-valias.dat` 与 `SHA256SUMS-valias`。
3. `[WINDOWS]` 维度在 CI 中**不会**变绿——这是设计使然，Windows 加载状态只能由人工在真机确认。

```bash
msp-dict build-releases --with-canary --canary-only
```

---

## 8. 验收矩阵与基准说明

`[当前实现]`

覆盖统计：**8 条**；7 条已满足、1 条 workflow-only（AC-V07 如实口径）。

| 编号 | 场景 | 核心断言 | 真实测试函数 / 证据 |
|---|---|---|---|
| AC-V01 | 退出码优先级 | `format > corruption > content`；`--strict` 将纯 warning 升级为 `4` | `TestValidatorExitCodesAndContainers`、`TestCLISubprocessValidateExitCodes` |
| AC-V02 | 损坏输入不 panic | 过小/坏魔数/偏移越界/截断/非单调偏移均返回报告，不崩溃 | `TestValidatorExitCodesAndContainers`、`TestValidateMissingFileKeepsReportShape` |
| AC-V03 | `--json` 编码失败 | 返回 `1`，不输出空报告 | 实现检查：`cmdValidate` 检查 `MarshalJSONIndent` 错误；暂无独立错误注入单测 |
| AC-V04 | manifest 原子写与 Schema | `.part + rename`；`sha256`/`file_size`/计数自洽 | `TestHardeningWriteManifestAtomic`、`TestCanaryResolveManifestAndDimensions` |
| AC-V05 | `WINDOWS=PENDING` | 不参与 `OK()`，文本必须展示 | `TestCanaryResolveManifestAndDimensions`、`TestCLIBuildValidateAndCheckCanary` |
| AC-V06 | diff 门禁默认与退出码 | 三类 `--max-*` 默认 `-1` 禁用；超限退出 `2` | `TestDiffFilesAndGateEvaluation`、`TestDiffAC12_CommandGates`；契约归属见 [diff.md](diff.md) |
| AC-V07 | CI 同轨 diff 与冷启动降级 | workflow 侧验证，不冒充 Go 单测 | workflow-only：`.github/workflows/monthly-build.yml`（当前仅 workflow） |
| AC-V08 | 失败日志可定位 | 报告包含文件、类别、样本与退出码，不吞错 | `TestValidatorExitCodesAndContainers`、`TestValidateMissingFileKeepsReportShape` |

**AC-V06 归属边界**：`diff` 的命令行契约、三类 `--max-*` 开关与退出码属于 [diff.md](diff.md) 的验收范围；本表只保留跨文档门禁的登记与校验阶段集成引用，不在此重复定义 diff 契约。

**基准说明**：本节只登记功能验收；排序质量与样本规模口径见 §6，性能与内存目前没有仓库级基准门禁（`validate` 的整文件读入属于 §5 的当前实现说明），Canary 40 样本对照数据见[b2-ranking.md 的评测章节](b2-ranking.md#64-rrf-初始评测记录)。
