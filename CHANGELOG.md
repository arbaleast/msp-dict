# Changelog

All notable changes to this project will be documented in this file.

## [Unreleased]

### Added
- 新增 `--v-alias`（`build` / `build-releases`，默认关闭）：为含 `ju/qu/xu/yu` 子串的词条额外派生 `jv/qv/xv/yv` 双编码别名（`jue→jve`、`juan→jvan` 等一并派生），兼容习惯用 `v` 代表 `ü` 的输入习惯。别名在选词配额之后展开，不挤占原始配额；`BuildStats.Aliases` 与 `build_summary.json` 记录最终写入的别名条数。默认关闭时 `.dat` 产物逐字节不变（`build_summary.json` 仅新增 `"aliases": 0` 键）。
- 位次守卫：目标组已存在或出现多来源同时映射到同一 alias code（如 `juqu` 与 `jvqu` 都映射到 `jvqv`）时按既有模式重排并截断到 9；`frequency` 模式同池按词频竞争（低词频的既有条目同样可能被截断），`position` 模式原始条目在同位冲突中必胜。
- `format.VAliasCode` / `format.CanDeriveVAlias`：全替换（不做组合展开）、幂等、仅对不含 ASCII/全角拉丁字母的 CJK 词条派生。
- `profile.Profile.AliasV` 字段，三档内置值均为 `false`。

### Added
- 双轨发布：CI 新增 `build_valias` 灰度开关（dispatch 默认 false，schedule 不构建变体），变体产物 `msp_<tier>-valias.dat` + `build_summary_valias.json` + `SHA256SUMS-valias` 隔离于 `.tmp/valias/`；主线三 DAT / `build_summary.json` / `SHA256SUMS` / README / Release Notes 逐字不变。
- `build-releases --file-suffix` 变体命名；`gen-release-notes --valias-summary` 可选 `*-valias.dat` 变体小节（含精确匹配边界提示）。

### Changed
- v-alias 正式转正：全部 16 个码位（`jv/qv/xv/yv` 及 12 个派生码位）已在 Windows 微软拼音实机验证通过，`v2026.12.11` 的 `msp_*-valias.dat` 随 Release 正式发布，变体小节去除实验性标注。
- `MaxTotalEntries` 打包预算（lite=200000）：`AliasV && >0` 时按成本（可别名词条记 2）拆分 ExtendedRatio 选词，余量不足立即停止，最终写入严格 ≤ 预算；canary 路径先扣 `len(probes)`。

### Docs
- `specs/format.md` 新增 §3.5/§3.6 与 AC-F22/AC-F23；`dev/build.md`、`dev/canary-testing.md`、`guide/custom-patch.md`、`specs/diff.md`（AC-13 变体轨同轨 diff/冷启动）同步更新。

## [v2026.12.10] - 2026-12-10

### Added
- 纯 Go 1.26 零外部依赖重写核心包（`internal/format`、`internal/profile`、`internal/mschxudp`、`internal/pipeline`、`internal/crawler`）。
- 统一可执行 CLI `cmd/msp-dict`（整合原 `src.cli`、`scripts/*`、`crawler.cli` 全部子命令），支持 `parseMixedFlags` 混合参数解析与 `validate --strict`（`0/2/3/4` 分类退出码）。
- 全包离线表格驱动单元测试矩阵（42 个顶级测试 / 118 个子测试，总语句覆盖率 83.1%，`cmd/msp-dict` 89.9%），通过 `-race` 与 `go vet`。

### Changed
- 采用预分配连续字节序列化与 O(1) 哈希索引保序编辑（20 万条 `AddEntry` 约 0.06s），`scripts/verify.sh` 全量门禁缩短至 ~1s。
- 完整对齐三档（`lite` / `standard` / `full`）发布策略、A-safe 基础源读音权威拦截、B1 恒定词频降级、`.part` 原子下载回退、Canary 零污染探针与 `STRUCT/CANARY/MANIFEST/WINDOWS` 四维核对。
- 同步迁移 `scripts/verify.sh`、GitHub Actions 工作流、`README.md`、`AGENTS.md`、`docs/` 与 Issue 模板至 Go 工具链。

### Fixed
- 修复 `builder.go` 中先规范化后校验导致的非法 UTF-8 绕过风险，锁死 `DecodeUTF16LE` 在 `utf16.Decode` 之前的逐码元孤立代理项拦截。
- 抽取 `readRimeLines` 修复 `ImportRime` / `ParseRimeDict` 在首行 UTF-8 BOM（`\uFEFF---`）、未闭合 `...` 与正文含 `---` 时的解析边界缺陷。
- 修复 `.scel` 解析器遇到 12 字节词尾截断时未返回 `ScelParseError` 的问题。
- 修复 `parseMixedFlags` 遇到 `--` 终止符时未保留分隔标记以及末尾缺值 flag 误吞前置位置参数的解析缺陷。

### Removed (BREAKING)
- 移除旧版 Python 源码、爬虫脚本、测试与 `pyproject.toml`。
- 移除冗余的 `msp_win10.dat` 发布产物及相关构建、CI 与文档引用，统一收敛为 `msp_lite.dat` / `msp_standard.dat` / `msp_full.dat`。

---

## 词库统计

| 指标 | 数值 |
|------|------|
| 去重后总词条 | 3,703,250 |
| 可写入 DAT（有拼音） | 2,302,207 |
| 无拼音剔除（纯词频表） | 936,256 |
| 词频 ≥ 100 | 1,698,151 |
| 词频 ≥ 500 | 288,753 |

## 数据来源

- **rime-ice** (雾凇拼音) — 1,873,569 条
  - rime-ice_base.txt: 543,423 条
  - rime-ice_ext.txt: 339,214 条
  - rime-ice_tencent.txt: 981,543 条
  - rime-ice_8105.txt: 8,757 条
  - rime-ice_others.txt: 632 条

- **rime-frost** (白霜拼音) — 1,293,984 条
  - base.txt: 365,756 条
  - ext.txt: 235,580 条
  - 8105.txt: 8,529 条
  - others.txt: 5,012 条
  - food.txt: 144,437 条
  - idiom.txt: 48,714 条
  - history.txt: 19,957 条
  - medication.txt: 129,408 条
  - computer.txt: 35 条
  - sport.txt: 13,266 条
  - geography.txt: 2,607 条
  - exthot.txt: 2,080 条
  - game.txt: 150,756 条
  - music.txt: 23 条
  - media.txt: 9 条
  - animal.txt: 575 条
  - chess.txt: 154 条
  - chess2.txt: 3,222 条
  - industry_product.txt: 2,980 条
  - inputmethod.txt: 123 条
  - literature.txt: 35,830 条
  - name.txt: 1,746 条
  - name2.txt: 18,360 条
  - place.txt: 6,428 条
  - shulihua.txt: 36,744 条
  - luna_pinyin.txt: 61,653 条

- **扩展源**（可选，构建时按档位配额截断）
  - 萌娘百科：原始 130,504 条，清洗后 113,369 条，去重后入选 88,626 条
  - 中文维基百科：原始 1,734,070 条，清洗后 1,340,355 条，去重后入选 1,145,637 条

## 下载文件

- `msp_lite.dat` — 核心主力档（≤ 20 万条，剔除单字；扩展源 ≤15%）
- `msp_standard.dat` — 全能进阶档（≤ 80 万条，含单字；扩展源 ≤35%）
- `msp_full.dat` — 全量档（不截断，仅供存档/转其他输入法）
- `msp_win10.dat` — 兼容旧链接，等同 `msp_lite.dat`
