---
title: "发布与回写（阶段 5）规格与手册"
linkTitle: "阶段 5 发布与回写"
weight: 35
description: "README 回写、Release Notes、双轨资产与 SHA256SUMS 契约（AC-R01~R08）"
---

> 状态：**已实现** — README 刷新、Release Notes、原子写盘、动态校验文案与 CI 资产编排均已落地；逐条状态见 §7。
> 本文是 Stage 5 的唯一硬规格；`dev/ci-release.md` 只保留操作 Runbook，阶段 3 构建见 [build.md](../dev/build.md)。

---

## 1. 定位与边界

本节界定发布阶段负责的产物与回写，不覆盖构建和校验。

### 1.1 定位

Stage 5 把阶段 3 的 `.dat` 与 `build_summary.json` 转成可发布资产，并回写仓库内的动态文案。

1. `update-readme`：刷新 README 的统计表、标语、徽章与构建日期。
2. `gen-release-notes`：生成 Release 正文，包含三档对比表、变体小节与来源标记。
3. CI：生成 `SHA256SUMS`、上传资产、发版、按周期清理旧 Release。

### 1.2 非目标

- **不构建词库**：`.dat` 与 `build_summary.json` 由阶段 3 产出。
- **不校验词库**：校验见 [validate.md](validate.md)。
- **不定义二进制格式**：见 [format.md](format.md)。
- **不负责 CI 操作步骤**：命令顺序与环境变量见 [ci-release.md](../dev/ci-release.md)。

---

## 2. 结构总览

发布阶段有两条回写链和一条资产链，三者在同一份构建产物上收敛。

```mermaid
flowchart LR
  A[msp_lite/standard/full.dat] --> B[update-readme]
  A --> C[gen-release-notes]
  A --> D[sha256sum]
  B --> E[README.md]
  C --> F[release_notes.md]
  D --> G[SHA256SUMS]
  H[build_valias] --> I[*-valias.dat + SHA256SUMS-valias]
  F --> J[GitHub Release]
  G --> J
  I --> J
```

| 产物 | 来源 | 是否发布到 Release |
|---|---|---|
| `msp_{lite,standard,full}.dat` | 阶段 3 | 是 |
| `SHA256SUMS` | CI shell | 是 |
| `msp_*-valias.dat` + `SHA256SUMS-valias` | `build_valias=true` | 是 |
| `README.md` | `update-readme` | 仓库提交 |
| `release_notes.md` | `gen-release-notes` | Release 正文 |
| `msp_lite_canary.*`、`build_summary*.json`、`msp_full.meta.json` | 阶段 3/4 | 仅 Actions artifact |

---

## 3. README 回写契约

README 回写只改三组锚点与一个日期标记，不动正文其余部分。

### 3.1 锚点

| 标记 | 行为 | 失败处理 |
|---|---|---|
| `<!-- STATS:START -->` … `<!-- STATS:END -->` | 替换为三档统计表 | 缺失即硬错误，退出码 `1`，不写文件 |
| `<!-- TAGLINE:START -->` … `<!-- TAGLINE:END -->` + 徽章正则 | 按 `msp_full.dat` 词条数替换 | 标记缺失静默跳过 |
| `<!-- BUILD_DATE: ... -->` | 替换为当天日期 | 无匹配静默无操作 |

### 3.2 DAT 优先级与回退

- 依次查找 `msp_lite.dat`、`msp_standard.dat`、`msp_full.dat`，在仓库根与 `.tmp/dist/` 中取 mtime 最新者。
- 解析必须无 `InvalidEntries` 且无 `Warnings`，否则硬错误，不退回旧副本。
- 三个 DAT 都不存在时，才回退 `build_summary.json`；两者皆空报错。

> [!IMPORTANT]
> `README.md` 是受版本管理的文件，必须走同目录 `.part` + 原子 `os.Rename`。当前实现复用 `writeFileAtomic`（AC-R01）。

---

## 4. Release Notes 契约

Release Notes 由模板、DAT 解析结果与上一版正文共同决定。

### 4.1 占位符

模板中 `{{TAG}}`、`{{CHANGES}}`、`{{TABLE_HEADER}}`、`{{TABLE}}` 必须各出现且仅出现 1 次；否则报错退出 `1`。

### 4.2 对比与降级

- `--no-compare` 关闭对比。
- 上一版正文必须包含 `<!-- entries: dat-parse -->` 且能解析出至少一行旧数据，否则静默降级为无对比表头。
- 产物表格末尾无条件追加 `<!-- entries: dat-parse -->`，供下一版解析。

### 4.3 变体小节

- `--valias-summary` 指向 `build_summary_valias.json` 且文件存在时，追加 `*-valias.dat` 小节。
- 未传该参数时，主线正文逐字不变。
- 显式传入但读取/解析失败时向 stderr 告警，不再完全静默（AC-R06）。

> [!IMPORTANT]
> `release_notes.md` 必须原子写盘。当前复用 `writeFileAtomic`（AC-R03）。

> [!IMPORTANT]
> 正文中的“三档/已校验”文案由实际档位数与 `NoValidate` 状态驱动，不再写死（AC-R04）。

---

## 5. 资产与校验和契约

发布资产分主线与变体两轨，两轨必须同源同一份 `msp_full.txt`。

### 5.1 主线

| 资产 | 格式 |
|---|---|
| `msp_lite.dat`、`msp_standard.dat`、`msp_full.dat` | 阶段 3 产物 |
| `SHA256SUMS` | `sha256sum` 标准双空格格式，固定三行，顺序为 lite、standard、full，仅文件名无目录前缀 |

### 5.2 变体

| 资产 | 触发条件 |
|---|---|
| `msp_{lite,standard,full}-valias.dat` | `build_valias=true` |
| `SHA256SUMS-valias` | 同上，固定三行，文件名无 `.tmp/valias/` 前缀 |

### 5.3 触发与清理

- `workflow_dispatch` 的 `dry_run` 默认 `true`：只构建、校验、上传 artifact，不提交 README、不发版、不清理。
- 周期清理仅匹配 `^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}$`，按创建时间保留最近 3 个；SemVer 标签豁免。
- `gh release list` 使用 `--limit 1000`，避免历史周期 Tag 超过 100 后无法清理（AC-R08）。

> [!IMPORTANT]
> `build_valias` 关闭时，Release 资产、`SHA256SUMS-valias` 与 Notes 变体小节必须全部缺席；开启时三者必须同时出现（AC-R06）。

---

## 6. 边界与现状限制

| 情形 | 当前行为 |
|---|---|
| README 缺 `STATS` 锚点 | 硬错误，不写文件 |
| README 缺 `TAGLINE`/`BUILD_DATE` | 静默跳过 |
| DAT 解析有 warning | 硬错误，不降级 |
| 无 DAT 有 summary | 回退 summary 渲染 |
| 上一版无来源标记 | 静默降级为无对比 |
| `--valias-summary` 文件损坏 | 告警并省略变体小节 |
| README/Notes 写盘中断 | `.part` 清理后返回错误，不破坏原文 |
| Release 数量超过 1000 | 清理仍可能遗漏（上限 1000） |

---

## 7. 验收矩阵（AC-R）

覆盖统计：**8 条全部满足（AC-R01 ~ AC-R08）**。

> [!NOTE]- 8 条验收矩阵（点击展开）
> | 编号 | 场景 | 预期 | 状态 |
> |---|---|---|---|
> | AC-R01 | README 原子写 | `.part + rename`，失败不破坏原文 | ✅ `readme.go` `writeFileAtomic` + `hardening_test.go` |
> | AC-R02 | 锚点缺失边界 | `STATS` 硬错误；`TAGLINE`/`BUILD_DATE` 静默跳过 | ✅ `release_test.go` |
> | AC-R03 | Release Notes 原子写 | `.part + rename`，失败清理临时文件 | ✅ `releasenotes.go` `writeFileAtomic` + `hardening_test.go` |
> | AC-R04 | 文案条件化 | “三档/已校验”由实际状态驱动，不写死“四档” | ✅ `buildChangesSection` 按档位数与 `NoValidate` 生成 |
> | AC-R05 | 主线 SHA256SUMS | 标准双空格、固定三行、仅文件名 | ✅ `monthly-build.yml` 发布步骤 |
> | AC-R06 | 双轨资产对称与告警 | 关闭时变体资产与小节缺席；显式传参读取失败时告警 | ✅ `releasenotes.go` 缺失摘要告警 + `hardening_test.go` |
> | AC-R07 | dry_run 守卫 | `true` 不提交、不发版、不清理 | ✅ `monthly-build.yml` 条件判断 |
> | AC-R08 | 周期 Release 清理 | 仅匹配 `^vYYYY.MM.DD$`，保留最近 3 个 | ✅ `monthly-build.yml` `gh release list --limit 1000` |

---

## 8. 文档边界

| 文档 | 负责内容 | 本文不重复 |
|---|---|---|
| [build.md](../dev/build.md) | 五阶段总览、阶段 3 构建与产物 | 构建参数 |
| [validate.md](validate.md) | 校验、Canary 与退出码 | 校验规则 |
| [ci-release.md](../dev/ci-release.md) | CI 操作步骤、排障与命令示例 | 字段级契约 |
| [format.md](format.md) | 二进制格式与 Profile | 字节布局 |
