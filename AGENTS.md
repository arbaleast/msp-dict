# msp-dict Agent 入口

> 作用域：本仓库。本文件是**路由**，不是规则仓库——规则正文在 `.trellis/spec/`，长文在 `docs/`。
> 首次接触先读 `README.md`（项目定位、三档产物、Windows 导入限制）。

## 核心原则

- **先读再改**：动 `src/`、`scripts/`、`tests/` 前先读对应分片；格式类问题先看诊断报告。
- **二进制向后兼容**：`mschxudp` 头部与记录布局不可随手改；任何字段/语义变更必须同步 parser、validator 与测试。
- **证据驱动**：修复先用真实词库扫描或测试复现，禁止凭猜测改代码。
- **档位按覆盖面划分**：`lite` 20 万 / `standard` 80 万 / `full` 全量。词条多少不是格式问题，`msp_full.dat` 仅供存档/转其他输入法。

## 按需读取（路由表）

| 任务 | 先读 | 时机 |
|---|---|---|
| 改构建器 / 解析器 / 编辑器 / 校验器 | `.trellis/spec/src/index.md` | 动手前 |
| 改合并 / 三档构建 / CI 发布 | `.trellis/spec/scripts/index.md` | 动手前 |
| 新增或修改测试 | `.trellis/spec/tests/index.md` | 动手前 |
| 提交信息、命名、错误处理 | `.trellis/spec/guides/conventions.md` | 提交前 |
| 不确定读什么 | `.trellis/spec/guides/index.md` | 入口 |
| 排查导入失败 / 格式根因 | `docs/ISSUE3_DIAGNOSIS.md` | 处理 Issue #3 类问题 |
| 验证词库是否真被 Windows 加载 | `docs/CANARY_TESTING.md` | 跑探针 / 解读 check-canary |

## 常驻规则

- 测试：`python -m pytest tests -q`（CI 同一命令，ubuntu + windows 矩阵）。
- 校验：`python -m src.cli validate <file.dat>`；退出码 `0` 通过、`2` 格式错误、`3` 文件损坏、`4` 内容违规。
- Canary 诊断：三档正式产物**默认内置**首尾探针并附 `msp_<profile>.json`，`--no-canary` 产出纯净词库；
  `python -m src.cli check-canary <dat> --manifest <json>` 输出 `STRUCT/CANARY/MANIFEST/WINDOWS` 四维；
  `[WINDOWS]` 只能实机验证，Python 侧通过不代表 Windows 已加载。
- 不提交 `.dat`、`msp_*.txt`、`build_summary.json`、`scale_samples/`（均已在 `.gitignore`），它们只应出现在 `.tmp/`。
- 生成物只落两处：持久缓存 `.cache/`、构建/调试产物 `.tmp/`（DAT 在 `.tmp/dist/`，CHANGELOG 例外保留在根）；仓库根与源码树不落散文件。
- 改二进制语义或 CLI 行为时，提交说明必须写清「旧行为 → 新行为」及原因。
- 不手改 `.trellis/.runtime/`（会话状态）。

## 优先级

1. 用户当前明确指令
2. 本文件
3. `.trellis/spec/` 分片
4. `README.md` 与 `docs/`

## 交付前闭环门禁（必做）

任何代码或配置修改完成后，提交/提 PR 或回复完成前必须依次执行：
1. **客观验证硬门禁**：运行 `scripts/verify.sh`（本地 `pre-push` 钩子通过 `scripts/install-hooks.sh` 安装并强制执行），确认退出码为 `0`；
2. **异构对抗评审**：调用全局 `cross-review` Skill，派发与当前主模型不同家族的只读子代理审查 `git diff` 与测试摘要，清零所有 `BLOCKER`（最多 2 轮，超限则挂起交人工）；
3. **HTML 验收报告交付**：运行 `scripts/gen_report.py` 生成 `.dsh-reports/report-<YYYYMMDD-HHMMSS>.html` 单页离线报告，并通过内置 `present` 工具交付审阅。

**硬性输出阻断约束**：
- 回复“已完成”或调用 `watch_ack` 前，最终消息中**必须**附带三项实测证据：① `scripts/verify.sh` 的退出码与测试摘要行；② 异构评审所用模型 ID 及 `BLOCKER/WARN/NIT` 结论；③ `present` 交付的 HTML 验收报告路径。
- 任一证据缺失或未实际执行工具，**严禁**宣告完成、**严禁**打 `watch_ack` 标签；若环境缺少对应工具/权限导致无法执行，必须如实说明受阻原因并挂起。
