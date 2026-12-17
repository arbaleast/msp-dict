---
title: "patch 词库叠加规格"
linkTitle: "patch 词库叠加"
weight: 110
description: "在既有词库上叠加个人置顶词与黑名单"
aliases: ["/docs/specs/patch/"]
---

> 状态：已实现 — 对应包 `internal/mschxudp` 与 `cmd/msp-dict`

## 1. 定位与明确非目标（Scope & Non-Goals）

本节说明 patch 的用途与明确不覆盖的边界。

### 1.1 定位
`msp-dict patch` 面向终端用户与自动化流水线，在官方发布的标准 `.dat` 词库（`msp_lite.dat` / `msp_standard.dat` / `msp_full.dat`）之上，以声明式规则叠加**个人置顶词条（Rank 1）**与**黑名单剔除**，生成可直接在 Windows 10/11 微软拼音导入的定制 `.dat` 文件。

典型场景：月度或周期更新官方 Release 后，一条命令无损保留个人高频专有名词、人名地名，并批量剔除抢占候选位的噪音词条或错误多音字读音。除个人词库外，`patch` 也天然承接离线生成的**静态冲突覆盖表**（如高频同音冲突桶的离线重排结果），其契约与[后续候选方案与转正门槛](b2-ranking.md) 呼应：覆盖表作为叠加输入层，与基础词库的优先级为「drop 先于 add、add 优先级更高、同词同音后写覆盖」，并通过第 3 节的执行流水线保证确定性；该机制与[合并与排序](merge/_index.md) 正交解耦，不改变基础词库构建契约，也不向 `merge` 阶段引入新 flag 或外部依赖。

### 1.2 明确非目标（Non-Goals）
- **不做汉字自动注音（无内置 G2P）**：`--add` 规则必须显式提供目标拼音，不引入拼音库或外部字典依赖。
- **不直接读写系统运行期词库**：不解析也不修改 `%AppData%\Microsoft\InputMethod\Chs\` 下的 `ChsPinyinEUDPv1.lex` 或自学习词库 `ChsPinyinUDL.dat`。
- **不访问网络**：所有输入（基准 `.dat`、白名单、黑名单）均为本地离线文件。
- **不静默覆盖源文件**：默认拒绝将输出路径指向 `<base.dat>` 本身，防止误操作损毁原文件。

> [!IMPORTANT]
> `patch` 全程只读本地文件、不访问网络，且默认不覆盖基准 `.dat`。要原地覆盖必须显式 `--force`。

---

## 2. CLI 契约与退出码

命令签名与退出码共同构成可脚本化调用的契约。
```mermaid
flowchart LR
  A[基准 DAT] --> C{patch 引擎}
  B[白名单置顶] --> C
  D[黑名单剔除] --> C
  C --> E[格式校验]
  E --> F[写出新 DAT]
  F --> G[validate 复核]
```


### 2.1 命令签名
全程通过 `parseMixedFlags` 解析，支持位置参数与 flag 自由混排：

```bash
msp-dict patch <base.dat> -o <out.dat> [flags]
```

### 2.2 参数规范

| 参数 | 类型 | 默认值 | 约束与说明 |
|---|---|---|---|
| `-o` / `--output` | `string` | `""` | 输出 `.dat` 文件路径；非 `--dry-run` 模式下**必填**；默认禁止与 `<base.dat>` 相同（除非显式传入 `--force`） |
| `--add` | `[]string` | 空 | 个人置顶/补充词表路径（**可重复传入**，如 `--add work.txt --add names.txt`）；与 `--drop` 至少提供其一 |
| `--drop` | `[]string` | 空 | 黑名单剔除词表路径（**可重复传入**）；与 `--add` 至少提供其一 |
| `--pin-rank` | `int` | `1` | `--add` 2 列格式词条的默认目标 Rank，合法范围 `1..255`（越界返回退出码 `1`） |
| `--demote-existing` | `bool` | `true` | 置顶词条 `(pinyin, word)` 写入 `targetRank` 时，将同 `pinyin` 下其他 `Rank <= targetRank` 的竞争词条顺延降级为 `min(255, targetRank+1)`，确保置顶词稳居首位 |
| `--strict` | `bool` | `false` | 严格模式：`--add` 或 `--drop` 中出现格式非法行时立即报错退出（默认跳过非法行并计入 `skipped_lines`） |
| `--dry-run` | `bool` | `false` | 仅在内存中执行规则并输出文本或 `--json` 报告，不写入任何输出文件（此时允许省略 `-o`） |
| `--force` | `bool` | `false` | 允许输出路径与 `<base.dat>` 相同（通过同目录临时文件原子替换写入） |
| `--json` | `bool` | `false` | 输出结构化 JSON 报告（Schema v1） |

### 2.3 退出码约定

| 退出码 | 含义 | 说明 |
|---|---|---|
| `0` | 成功 | 规则执行完成；非 `--dry-run` 时已通过内置校验并写入 `<out.dat>` |
| `1` | 错误 | 缺少 `<base.dat>` 或 `-o`、未提供任何 `--add`/`--drop`、参数越界、文件不存在、未加 `--force` 覆盖源文件、`--strict` 命中非法行，或 `.dat` 读写/校验失败 |

### 2.4 最小端到端示例

```bash
# 1. 准备规则文件（UTF-8；拼音只使用 a-z，Rank 为 1..255）
printf 'cikutanzhen\t词库探针\nshuju\t数据\t1\n' > pins.txt
printf 'afanggong\t阿房宫\n某冷门噪音词\n' > block.txt

# 2. 先干跑确认命中，再写出定制词库
msp-dict patch msp_lite.dat -o custom.dat --add pins.txt --drop block.txt --dry-run
msp-dict patch msp_lite.dat -o custom.dat --add pins.txt --drop block.txt

# 3. 校验产物；退出码 0 才可导入输入法
msp-dict validate custom.dat
```

上例中，`patch` 成功写出返回 `0`，缺参、规则错误或覆盖源文件但未加 `--force` 返回 `1`；`validate` 返回 `0` 通过、`2` 格式错误、`3` 文件损坏、`4` 内容违规，完整分类见[validate.md](validate.md)。`--pin-rank` 与三列显式 Rank 的合法范围均为 `1..255`；输入法界面通常只展示前 9 个候选位，建议实际排位使用 `1..9`。

---

## 3. 输入格式、优先级与处理规则

先给出词表的通用解析规则，再说明优先级与处理顺序。

### 3.1 文本词表通用解析规则（add 与 drop）
- 编码为 UTF-8，自动剥离文件开头的 UTF-8 BOM（`\xEF\xBB\xBF`）。
- 逐行处理：去除首尾空白；跳过空行及以 `#` 开头的注释行。
- 列分隔符：优先按 `\t`（Tab）分割；若行内无 `\t`，按连续空白字符（空格）分割。

### 3.2 add 白名单格式
支持 2 列或 3 列格式：

```text
# 2 列格式：<pinyin>\t<word>（使用 --pin-rank，默认 1）
cikutanzhen	词库探针
arbaleast	阿巴利斯特

# 3 列格式：<pinyin>\t<word>\t<rank>（显式指定 1..255，覆盖 --pin-rank）
shuju	书局	1
shuju	数据	2
```

- **合法性校验**：
  - `pinyin` 自动转小写后须全部由 ASCII 字母 `a-z` 组成（不允许声调数字、空格或标点）；
  - `word` 须为非空合法 UTF-8 字符串；
  - 若存在第 3 列，须解析为 `1..255` 整数。
- **内部去重（Last-Write-Wins）**：多个 `--add` 文件按命令行传入顺序加载，若出现重复 `(pinyin, word)`，以**后出现**的规则覆盖前者，并累加 `rules.add_deduplicated`。

### 3.3 drop 黑名单格式
支持 1 列（全局按词剔除）与 2 列（精确按读音+词条剔除）混合使用：

```text
# 1 列格式：<word> —— 删除所有拼音下的该词条
某冷门噪音词

# 2 列格式：<pinyin>\t<word> —— 仅删除指定拼音下的该词条，保留其他正确读音
afanggong	阿房宫
```

### 3.4 执行流水线与冲突优先级（确定性规则）
引擎严格按以下 4 步顺序执行：

1. **步骤 1 — 加载基准库**：解析 `<base.dat>` 得到有序词条切片；若基准库本身存在重复 `(pinyin, word)`，首次出现保留、重复项去重并计入 `base.duplicate_keys`。
2. **步骤 2 — 先执行 `--drop` 黑名单剔除**：
   - 命中 1 列全局黑名单 `word` 的所有词条全部移除（计入 `summary.dropped_global`）；
   - 命中 2 列精确黑名单 `(pinyin, word)` 的词条移除（计入 `summary.dropped_exact`）。
3. **步骤 3 — 后执行 `--add` 个人词条叠加（`--add` 优先级高于 `--drop`）**：
   - 先执行 `--drop` 再执行 `--add`，使得用户可在 `--drop` 中全局封杀某词的错误读音，同时在 `--add` 中补回其唯一正确读音。
   - 对每条有效 `--add` 规则 `(p, w, targetRank)`：
     - **同音顺位保证**：无论 `(p, w)` 是新插入（`summary.inserted`）还是已存在更新（`summary.updated`），均将其排列在同拼音 `p` 现有词条之前（多条 `--add` 命中同一 `p` 时，按 `--add` 声明顺序排列），确保在相同 `Rank` 并列时稳居最前。
     - **竞争词顺延降级**：当 `--demote-existing=true` 时，扫描同拼音 `p` 下的其他词条（非本轮 `--add` 写入项），凡 `entry.Rank <= targetRank` 者，将 `entry.Rank` 更新为 `min(255, targetRank + 1)`，并计入 `summary.demoted`。
4. **步骤 4 — 序列化前强校验与原子落盘**：
   - 调用 `mschxudp` 校验器验证生成结果（头部魔数、字节对齐、词条计数、无零长度字段），校验不通过则中止并返回退出码 `1`。
   - 非 `--dry-run` 时，写入目标目录临时文件后 `os.Rename` 至 `<out.dat>`，保证落盘原子性。

---

## 4. 输出契约（JSON Schema v1 与文本格式）

机器可读报告与终端文本给出同一批计数的不同视图。

### 4.1 JSON 输出（json，schema_version 1）
使用 `json.NewEncoder` 并设置 `SetEscapeHTML(false)` 输出格式化 JSON：

```json
{
  "schema_version": 1,
  "dry_run": false,
  "base": {
    "path": "msp_standard.dat",
    "entries": 791797,
    "duplicate_keys": 0
  },
  "output": {
    "path": "msp_standard_patched.dat",
    "entries": 791795,
    "size_bytes": 42045210
  },
  "rules": {
    "add_files": ["my_words.txt"],
    "drop_files": ["blocklist.txt"],
    "add_valid": 12,
    "add_deduplicated": 1,
    "drop_global_words": 3,
    "drop_exact_pairs": 2,
    "skipped_lines": 0
  },
  "summary": {
    "inserted": 8,
    "updated": 4,
    "dropped_global": 5,
    "dropped_exact": 2,
    "demoted": 9,
    "net_delta": 1
  },
  "warnings": []
}
```

*(注：`warnings` 为字符串切片，无告警时序列化为空数组 `[]`。`--dry-run` 时 `output.path` 为 `""`，`output.size_bytes` 为 `0`。)*

### 4.2 默认终端文本输出

```text
Patch: msp_standard.dat -> msp_standard_patched.dat
  Base entries:   791,797
  Output entries: 791,795 (40.10 MB, net -2)

[RULES]
  Add rules:  12 valid (1 deduplicated) from 1 file(s)
  Drop rules: 3 global words, 2 exact pairs from 1 file(s)
  Skipped:    0 malformed lines

[CHANGES]
  Inserted: +8  |  Updated: 4  |  Demoted peers: 9
  Dropped:  -7 (5 global, 2 exact)
```

---

## 5. 性能与内存约束

- **时间复杂度 \(O(N + M)\)**：其中 \(N\) 为基准 `.dat` 词条数（最高约 224 万），\(M\) 为 `--add` 与 `--drop` 规则总数。构建 `globalDropSet`（`map[string]struct{}`）、`exactDropSet`（`map[entryKey]struct{}`）、`addMap`（`map[entryKey]addRule`）及 `affectedPinyins`（`map[string]struct{}`）后，仅需对基准切片做单次线性过滤与受影响拼音组的局部重排。
- **确定性保证**：所有规则加载、去重、受影响拼音重排及 JSON 输出顺序完全确定，不依赖 Go `map` 随机迭代顺序；同一组输入多次执行产出的 `.dat` 二进制文件与 JSON 报告必须逐字节一致。

---

## 6. 验收矩阵（Acceptance Criteria）

以下 12 项离线单元测试验证已实现的 `internal/mschxudp/patch.go` 与 `cmd/msp-dict` 行为：


> [!NOTE]- 12 项验收矩阵（点击展开）
> | 编号 | 验收场景 | 核心断言 |
> |---|---|---|
> | `AC-01` | 无命中空操作（`--drop` 仅含不存在的词条） | 输出 `.dat` 合法，词条总数与原库一致，`inserted=0`、`dropped=0`、`net_delta=0` |
> | `AC-02` | `--add` 2 列插入新词与更新已有词 | 新词以 `--pin-rank`（默认 `1`）插入；已存在词条更新为目标 Rank，`inserted` 与 `updated` 计数准确 |
> | `AC-03` | `--add` 3 列显式 Rank 覆盖 | `pinyin\tword\t4` 覆盖全局 `--pin-rank 1`，实际写入 Rank 为 `4` |
> | `AC-04` | `--demote-existing` 开关行为 | `true` 时同拼音竞争 `Rank 1` 词条降级为 `Rank 2`（`demoted >= 1`）；`false` 时竞争词 Rank 不变但置顶词排在同拼音最前 |
> | `AC-05` | `--drop` 1 列全局剔除与 2 列精确剔除 | 1 列 `<word>` 删除该词所有读音；2 列 `<pinyin>\t<word>` 仅删指定读音、保留其他读音 |
> | `AC-06` | `--drop` 先于 `--add` 执行的优先级 | 某词同时出现在 1 列 `--drop` 与 2 列 `--add` 中，最终保留且仅保留 `--add` 指定的拼音 |
> | `AC-07` | 多文件叠加、UTF-8 BOM、注释与重复规则覆盖 | 支持多 `--add`/`--drop` 参数、剥离 BOM、忽略 `#` 注释；后加载的 `--add` 覆盖先加载的同 `(pinyin, word)` |
> | `AC-08` | 100% 确定性（10 次重复运行） | 含插入、更新、降级与剔除的复合场景连续执行 10 次，输出 `.dat` 字节与 JSON 字节完全一致 |
> | `AC-09` | 产物二进制协议合法性 | 生成的 `.dat` 通过 `mschxudp` 完整校验（头部、对齐、总数、无编码异常） |
> | `AC-10` | CLI `parseMixedFlags`、`--dry-run` 与 `--json` | 混排参数顺序可正常执行；`--dry-run` 退出码 `0` 且不创建输出文件；`--json` 可合法反序列化且 `schema_version == 1` |
> | `AC-11` | 异常入参退出码 `1` | 缺 `<base.dat>`、缺 `-o`（非 dry-run）、无 `--add`/`--drop`、`--pin-rank` 为 `0` 或 `256`、输出覆盖输入且无 `--force`、`--strict` 遇坏行，均返回退出码 `1` |
> | `AC-12` | 与 `msp-dict diff` 端到端闭环联动 | 对测试 `.dat` 执行 1 条置顶与 1 条剔除后调用 `DiffEntries`，精确检出 `added=1`、`removed=1` 及对应 Rank-1 首位变化 |
