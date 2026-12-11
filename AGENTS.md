# msp-dict Agent 入口

> 作用域：本仓库。本文件是**仓库宪法与路由**，长文规格在 `docs/content/docs/`（Hugo 站点源），细分规范在 `.trellis/spec/`。
> 首次接触先读 `README.md`（项目定位、三档产物、Windows 导入限制）。

## 核心原则

- **先读再改**：动 `cmd/`、`internal/`、`scripts/` 前先读对应规范或规格；格式问题先看诊断报告。
- **文档驱动契约（Doc-First）**：新增 CLI 子命令或修改 flag、退出码、二进制/JSON 契约前，必须先更新对应 `docs/content/docs/*.md`（写清 Non-Goals、接口契约、公式边界与验收矩阵），确认后再编码；未实现能力必须显式标注状态，严禁先改代码后补文档或夸大未验证能力。
- **二进制向后兼容**：`mschxudp` 头部与记录布局不可随手改；任何字段/语义变更必须同步 parser、validator 与测试。
- **证据驱动与档位划分**：修复先用真实词库或测试复现，禁止凭猜测改码；三档为 `lite`（20 万）/ `standard`（80 万）/ `full`（全量存档）。

## 文档所有权与过程隔离

- **唯一职责**：`README.md`（终端用户）、`docs/content/docs/*.md`（长期架构/规格/手册；硬规格在 `docs/content/docs/specs/`）、`CHANGELOG.md`（发版记录）、`docs/content/docs/archive/issue3-diagnosis.md`（历史归档只读）。
- **过程隔离**：严禁向仓库提交一次性调研草稿、阶段计划或 AI 工作日志；临时产物与验收报告一律隔离在 `.tmp/` 或 `.dsh-reports/`。

## Git 内容与大文件红线

- Git 仅存源码、轻量配置、测试夹具（`testdata/`）与正式文档；大体积 `.dat`、`.scel`、`.cache/`、`msp_*.txt`、`build_summary.json`、`scale_samples/` 与编译二进制严禁入库，禁止用 `git add -f` 绕过 `.gitignore`。
- 生成物只落两处：持久缓存 `.cache/`、构建/调试产物 `.tmp/`（DAT 在 `.tmp/dist/`，`CHANGELOG.md` 例外保留在根）；词库仅保留来源清单、SHA-256 与可复现构建流程。

## Go 编码与测试纪律

- **纯 Go 1.26 标准库**：`go.mod` 严禁引入外部 `require` 依赖；注释只写 *why* 不写 *what*，删除代码不留注释墓志铭。
- **测试与性能实证**：核心逻辑优先表格驱动测试（Table-Driven Tests）；涉及 200 万级数据路径的算法改动必须附带内存/耗时或回归指标实测对比。
- **门禁对齐 CI**：`scripts/verify.sh`、`go test -race ./...` 与 `GOOS=windows GOARCH=amd64 go build ./...`；改二进制语义或 CLI 行为时提交说明写清「旧行为 → 新行为」及原因。

## 按需读取（路由表）

| 任务 | 先读 | 时机 |
|---|---|---|
| 改构建器 / 解析器 / 编辑器 / 校验器 | `.trellis/spec/src/index.md` | 动手前 |
| 改合并 / 三档构建 / CI 发布 | `.trellis/spec/scripts/index.md` | 动手前 |
| 词库构建五阶段流水线与 Schema | `docs/content/docs/dev/build.md` | 改动或排查构建前 |
| `mschxudp` 二进制格式 / Profile / 校验器契约（AC-F01~F21） | `docs/content/docs/specs/format.md` | 改编解码、Profile 或格式校验前 |
| 词源合并 / B1 降级 / A-safe 规则（AC-M01~M19） | `docs/content/docs/specs/merge.md` | 改合并流水线或扩展源规则前 |
| 跨源词频对齐（B2，**实验通道，默认关闭**） | `docs/content/docs/specs/b2-ranking.md` | 改对齐算法或调参前 |
| 新增或修改测试 | `.trellis/spec/tests/index.md` | 动手前 |
| 提交信息、命名、错误处理 | `.trellis/spec/guides/conventions.md` | 提交前 |
| 语义对比（`diff`）规格与验收 | `docs/content/docs/specs/diff.md` | 实施或改动前 |
| 定制补丁（`patch`）规格与验收 | `docs/content/docs/specs/patch.md` | 实施或改动前 |
| 排查导入失败 / 格式根因 | `docs/content/docs/archive/issue3-diagnosis.md` | 处理 Issue #3 类问题 |
| 验证词库是否真被 Windows 加载 | `docs/content/docs/dev/canary-testing.md` | 跑探针 / 解读 check-canary |

## 常驻规则与 Canary

- **校验退出码**：`msp-dict validate <file.dat>` 返回 `0` 通过、`2` 格式错误、`3` 文件损坏、`4` 内容违规。
- **Canary 诊断**：`build --with-canary` 产出独立探针词库（正式产物零污染），`msp-dict check-canary <dat> --manifest <json>` 输出 `STRUCT/CANARY/MANIFEST/WINDOWS` 四维；`[WINDOWS]` 只能实机验证，Go 侧通过不代表 Windows 已加载。
- **会话状态**：不手改 `.trellis/.runtime/`。

## 优先级

1. 用户当前明确指令
2. 本文件（`AGENTS.md`）
3. `docs/content/docs/*.md` 与 `.trellis/spec/`
4. `README.md`

## 交付前闭环门禁（必做）

任何代码或配置修改完成后，提交/提 PR 或回复完成前必须依次执行：
1. **客观验证硬门禁**：运行 `scripts/verify.sh`（本地 `pre-push` 钩子通过 `scripts/install-hooks.sh` 安装并强制执行），确认退出码为 `0`；
2. **异构对抗评审**：调用全局 `cross-review` Skill，派发与当前主模型不同家族的只读子代理审查 `git diff` 与测试摘要，清零所有 `BLOCKER`（最多 2 轮，超限则挂起交人工）；
3. **HTML 验收报告交付**：运行 `scripts/gen_report.py` 生成 `.dsh-reports/report-<YYYYMMDD-HHMMSS>.html` 单页离线报告，并通过内置 `present` 工具交付审阅。

**硬性输出阻断约束**：
- 回复“已完成”或调用 `watch_ack` 前，最终消息中**必须**附带三项实测证据：① `scripts/verify.sh` 的退出码与测试摘要行；② 异构评审所用模型 ID 及 `BLOCKER/WARN/NIT` 结论；③ `present` 交付的 HTML 验收报告路径。
- 任一证据缺失或未实际执行工具，**严禁**宣告完成、**严禁**打 `watch_ack` 标签；若环境缺少对应工具/权限导致无法执行，必须如实说明受阻原因并挂起。
