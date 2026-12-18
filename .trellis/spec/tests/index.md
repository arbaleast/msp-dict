# tests/：Go 测试体系

> 本页只给测试入口与纪律；验收矩阵与行为契约在 `docs/content/docs/dev/`，本文件不复述。

## 1. 入口

```bash
go test ./...                 # 全部用例
bash scripts/verify.sh        # 统一门禁：单测 + 编译 + YAML + 文档离线检查
```

CI 的 `ubuntu-latest` 跑 `bash scripts/verify.sh`，`windows-latest` 跑 Go 单测与构建冒烟，见 `.github/workflows/test.yml` 与 `docs/content/docs/dev/release.md`。

## 2. 测试纪律

- 期望值写成字面量，禁止调用被测实现复算；强断言具体值/结构，弱断言仅在语义本就只有存在性时允许。
- 先红后绿：修复或新行为必须先在没有修复的实现上看到失败。
- 不为让门禁变绿而删断言、放宽断言或跳过；口径确实变更时在提交说明写原因并同步规格文档。
- 核心逻辑优先表格驱动测试；200 万级数据路径的改动需附内存/耗时实测，见 `AGENTS.md`。

## 3. 规格与探针

- 各子命令验收矩阵：`docs/content/docs/dev/format.md`、`docs/content/docs/dev/merge/verification.md`、`docs/content/docs/dev/diff.md`、`docs/content/docs/dev/patch.md`。
- Canary 四维检查与实机口径：`docs/content/docs/dev/validate.md`；流水线门禁：`docs/content/docs/dev/release.md`。

新增或修改测试前先读对应硬规格，提交前运行 `bash scripts/verify.sh`。
