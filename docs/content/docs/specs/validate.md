---
title: "词库校验与 Canary（阶段 4）规格与手册"
linkTitle: "阶段 4 校验与 Canary"
weight: 25
description: "validate 结构/内容校验、check-canary 四维与退出码契约（AC-V01~V08）"
---

> 状态：**已实现** — `validate`、`check-canary` 主体校验、`--json` 错误上抛与 Canary manifest 原子写均已落地；AC-V07 为 workflow-only 如实口径，逐条状态见 §7。
> 本文是 Stage 4 的唯一硬规格；`dev/canary-testing.md` 只保留实机操作与探针说明，二进制格式以 [format.md](format.md) 为准。

---

## 1. 定位与边界

本节界定校验阶段的职责，以及它与 diff、格式规格的分工。

### 1.1 定位

Stage 4 负责回答两个问题：

1. `validate`：这个 `.dat` 是不是 Windows 微软拼音能导入的合法 `mschxudp` 文件。
2. `check-canary`：带探针的独立产物是否结构合法、探针齐全、manifest 自洽。

### 1.2 非目标

- **不做两版语义对比**：`diff` 的换血率、Rank-1 漂移与门禁见 [diff.md](diff.md)。
- **不定义字节布局**：Header、偏移表、记录字段以 [format.md](format.md) 为准。
- **不验证 Windows 实际加载**：`[WINDOWS]` 维度恒为 `PENDING`，只能实机确认。
- **不生成探针词库**：探针注入属于阶段 3 的 `build-releases --with-canary`。
- **不做修复**：校验只报告问题，不改写输入文件。

---

## 2. 结构总览

校验由结构检查、内容检查与 Canary 四维共同组成。

```mermaid
flowchart TD
  A[读取 .dat] --> B{文件头与魔数}
  B -- 失败 --> F[format 问题]
  B -- 通过 --> C{偏移表与词条边界}
  C -- 越界/截断 --> X[corruption 问题]
  C -- 通过 --> D{词条内容与候选位}
  D -- 违规 --> Y[content 问题]
  D -- 通过 --> Z[exit 0]
  F --> P[退出码优先级 format]
  X --> Q[退出码 corruption]
  Y --> R[退出码 content]
```

| 命令 | 输入 | 输出 |
|---|---|---|
| `validate` | 单个 `.dat` | 文本或 JSON 报告，退出码 `0/2/3/4` |
| `check-canary` | `.dat` + manifest JSON | `STRUCT`/`CANARY`/`MANIFEST`/`WINDOWS` 四维报告，退出码 `0/1/2` |

---

## 3. validate 契约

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
> `--json` 序列化失败必须返回退出码 `1`，不得输出空内容或半截 JSON。当前实现检查 `MarshalJSONIndent` 错误并返回 `1`（AC-V03）。

---

## 4. check-canary 契约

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

| 维度 | 检查内容 | 失败影响 |
|---|---|---|
| `STRUCT` | 复用 `validate` 的结构/内容检查 | 任一 error → 该维 FAIL |
| `CANARY` | 探针是否按预期落在词条区、拼音与词条是否匹配 | 缺失/错位 → FAIL |
| `MANIFEST` | manifest Schema、`sha256`、`file_size`、三类计数 | 不一致 → FAIL |
| `WINDOWS` | 微软拼音是否实际加载 | 恒 `PENDING`，不参与 `OK()` |

退出码：`0` 前三維通过；`1` 任一自动维度失败；`2` 参数错误。

### 4.3 manifest 契约

| 字段 | 类型 | 约束 |
|---|---|---|
| `format` | string | 固定 manifest 格式标识 |
| `profile` | string | 档位名 |
| `generated_at` | string | RFC3339 |
| `dat_file` | string | DAT 文件名 |
| `sha256` | string | 64 位小写 hex，与 DAT 字节一致 |
| `file_size` | number | DAT 字节数 |
| `selected_entry_count` | number | 构建时选中的普通词条数 |
| `normal_entry_count` | number | 总记录数减探针数 |
| `canary_entry_count` | number | 实际定位到的探针数 |
| `total_entry_count` | number | DAT 物理记录总数 |
| `probes` | array | 每个探针的词、拼音、位置与是否命中 |

> [!IMPORTANT]
> manifest 必须走同目录 `.part` 临时文件 + 原子 `os.Rename`。当前 `WriteManifest` 已按此实现（AC-V04）。

---

## 5. 红线

> [!IMPORTANT]
> `WINDOWS=PENDING` 永不参与 `OK()` 与退出码，但文本报告必须展示该维度。任何把 PENDING 当失败的实现都会让 CI 永久红。

> [!IMPORTANT]
> 校验器不得因损坏输入 panic。所有切片、偏移与记录长度都必须先做边界检查，再读取。

> [!IMPORTANT]
> `--json` 报告必须是严格合法 JSON。编码失败返回 `1`，不输出空报告。

---

## 6. 边界与现状限制

| 情形 | 当前行为 |
|---|---|
| 文件小于 64 字节 | `format` / `too_small`，退出码 `2` |
| 非 `mschxudp` 容器 | `format` / `bad_magic`，附容器类型提示 |
| 词条数超过文件可容纳偏移表 | `corruption` / `count_too_large`，提前返回 |
| 尾部多余字节 | `corruption` / `trailing_data`，warning |
| 空词库 | `content` / `empty_dictionary`，warning |
| 整文件读入 | `os.ReadFile`，220 万级 full 档峰值内存较高 |
| manifest 缺失/损坏 | `MANIFEST` 维度 FAIL，退出码 `1` |
| `WINDOWS` | 恒 `PENDING`，退出码不受影响 |

---

## 7. 验收矩阵（AC-V）

覆盖统计：**8 条**；7 条已满足、1 条 workflow-only（AC-V07 如实口径）。

> [!NOTE]- 8 条验收矩阵（点击展开）
> | 编号 | 场景 | 预期 | 状态 |
> |---|---|---|---|
> | AC-V01 | 退出码优先级 | `format > corruption > content`；`--strict` 将纯 warning 升级为 `4` | ✅ `validator_canary_test.go`、`commands_io_test.go` |
> | AC-V02 | 损坏输入不 panic | 过小/坏魔数/偏移越界/截断/非单调偏移均返回报告，不崩溃 | ✅ `validator_canary_test.go` |
> | AC-V03 | `--json` 编码失败 | 返回 `1`，不输出空报告 | ✅ `main.go` 检查 `MarshalJSONIndent` 错误 |
> | AC-V04 | manifest 原子写与 Schema | `.part + rename`；`sha256`/`file_size`/计数自洽 | ✅ `canary.go` `WriteManifest` + `hardening_test.go` |
> | AC-V05 | `WINDOWS=PENDING` | 不参与 `OK()`，文本必须展示 | ✅ `validator.go` 四维逻辑 |
> | AC-V06 | diff 门禁默认与退出码 | 三类 `--max-*` 默认 `-1` 禁用；超限退出 `2` | ✅ `diff.go`、`cmd/msp-dict/diff_test.go` |
> | AC-V07 | CI 同轨 diff 与冷启动降级 | workflow 侧验证，不冒充 Go 单测 | ⏳ 待补可重复测试（当前仅 workflow） |
> | AC-V08 | 失败日志可定位 | 报告包含文件、类别、样本与退出码，不吞错 | ✅ `FormatText` / `ToJSONMap` |

---

## 8. 文档边界

| 文档 | 负责内容 | 本文不重复 |
|---|---|---|
| [format.md](format.md) | 字节布局、Profile、候选位与 AC-F14 | 二进制字段定义 |
| [diff.md](diff.md) | 两版语义对比、换血率与 Rank-1 门禁 | diff 算法 |
| [canary-testing.md](../dev/canary-testing.md) | 实机验活步骤、探针定义与故障排查 | 四维自动检查契约 |
| [build.md](../dev/build.md) | 五阶段总览与 Canary 生成命令 | 校验字段级规则 |
