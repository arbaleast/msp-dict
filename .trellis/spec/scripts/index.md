# scripts/：门禁与发布入口

> 本页只列脚本与命令入口；五阶段构建、双轨发布与 CI 编排的权威正文在 `docs/content/docs/dev/`，本文件不复述。

## 1. 仓库脚本

| 脚本 | 职责 |
|---|---|
| `scripts/verify.sh` | 统一门禁：Go 单测、编译、工作流 YAML 严格校验、文档离线断链/README 契约 |
| `scripts/check_docs.go` | 纯 Go 标准库文档链接与锚点离线检查（`//go:build ignore`，由 verify 以 `go run` 调用） |
| `scripts/check_yaml.go` | 无完整解析器时的降级最小结构检查（输出显式标注非完整解析） |
| `scripts/install-hooks.sh` | 安装 pre-push 硬门禁，强制跑 `verify.sh` |

CLI 子命令（`download`、`merge`、`build-releases`、`validate`、`check-canary`、`diff`、`patch`、`gen-release-notes`、`update-readme`）由 `cmd/msp-dict/` 实现，参数见 `docs/content/docs/dev/build.md`。

## 2. 权威正文

- 五阶段流水线、元数据 Schema 与本地 Runbook：`docs/content/docs/dev/build.md`。
- 双轨构建、`*-valias.dat`、同轨 diff、Tag/Release 与空跑演练：`docs/content/docs/dev/release.md`。
- 三个工作流：`test.yml`（双平台门禁）、`docs.yaml`（文档站预检与部署）、`monthly-build.yml`（构建发布）。

## 3. 门禁

- 本地与提交前统一运行 `bash scripts/verify.sh`，退出码必须为 `0`。
- 改工作流或发布脚本前按 `docs/content/docs/dev/release.md` 的清单校验并先跑 `dry_run`。
