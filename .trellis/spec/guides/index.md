# msp-dict 工程规范索引

> 本目录是**门禁索引**，不是规则仓库：正文在 `docs/content/docs/`，这里只回答「动手前读什么、做完凭什么算过」。

## 1. 按任务路由

| 任务 | 先读 |
|---|---|
| 不确定读什么 / 写文档 | `guides/conventions.md`、`docs/content/docs/dev/writing-guide.md` |
| 改构建器 / 解析器 / 格式契约 | `src/index.md` |
| 改构建 / 双轨发布 / CI | `scripts/index.md` |
| 新增或修改测试 | `tests/index.md` |
| 五阶段流水线与 Schema | `docs/content/docs/dev/build.md` |
| CI 全链路与运维 | `docs/content/docs/dev/release.md` |

## 2. 质量门（完成前逐条核对）

1. **客观验证**：运行 `bash scripts/verify.sh`（含 Go 单测、工作流 YAML 严格校验、文档离线断链/README 契约检查），退出码必须为 `0`。
2. **二进制兼容**：`mschxudp` 头部与记录布局不随手改；格式契约见 `docs/content/docs/dev/format.md`。
3. **文档同步**：改主题或新增页面后同步 `docs/content/docs/`，遵循 `docs/content/docs/dev/writing-guide.md` 的排版规范。
4. **仓库干净**：`git status --short` 只含本次改动；大体积 `.dat`/`.txt` 产物不提交。

产物与临时文件落点、提交粒度等通用约定见 `guides/conventions.md`；本文件不复述正式文档正文。
