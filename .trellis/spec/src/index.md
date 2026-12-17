# src/：核心库与硬规格入口

> 本页只做代码布局与红线的门禁指针；格式、合并、比对、补丁的权威契约在 `docs/content/docs/specs/`，本文件不复述正文。

## Go 代码布局

| 路径 | 职责 |
|---|---|
| `cmd/msp-dict/` | 统一 CLI 入口与 `parseMixedFlags` 混排解析 |
| `internal/format/` | `mschxudp` 常量、UTF-16LE 与拼音校验（唯一事实来源） |
| `internal/profile/` | `lite` / `standard` / `full` 三档策略与预算 |
| `internal/mschxudp/` | 解析、构建、编辑、校验、Canary、导入导出、diff、patch |
| `internal/pipeline/` | 下载、合并、发布构建、规模样本、README/Release Notes 生成 |
| `internal/crawler/` | 可选词条采集（不参与发布主链路） |

目录结构与测试方式见 `docs/content/docs/dev/development.md`。

## 不可破坏的红线

- 字节布局与 Profile 契约：`docs/content/docs/specs/format.md`。
- 合并、B1 降级与 A-safe：`docs/content/docs/dev/merge/_index.md`。
- diff 指标与门禁：`docs/content/docs/specs/diff.md`；patch 叠加规则：`docs/content/docs/specs/patch.md`。
- 校验退出码：`msp-dict validate` 返回 `0` 通过、`2` 格式错误、`3` 文件损坏、`4` 内容违规；`--strict` 只影响本地告警是否算失败。
- Canary 的 `[WINDOWS]` 维度恒为 PENDING，Go 侧通过不等于 Windows 已加载，见 `docs/content/docs/dev/canary-testing.md`。

改动上述任一契约前先读对应规格；门禁统一运行 `bash scripts/verify.sh`。
