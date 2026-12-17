---
title: CI 与文档站架构决策记录
linkTitle: "架构决策记录"
weight: 30
description: 本轮 CI 与文档站四项关键架构决策的背景、结论、取舍与不变约束
---

本文件按编号记录 msp-dict 在 CI、文档站与词库构建上的关键架构决策，供后续维护者与 AI Agent 查阅设计动机和不可破坏的约束。ADR-001 至 ADR-004 于 2026-12-11 作出并合入 main，ADR-005 至 ADR-007 于 2026-12-12 立项、状态为提案，编号只追加不复用。每条注明状态与关联 commit；尚无 commit 的提案明确标注待提交。正文只记录仓库级通用契约，不涉及任何本机临时路径或私有配置。各决策的操作细节与命令口径以[发布与回写](release.md#7-操作手册与排障) 为单一事实来源，本文件不复述正文。

## ADR-001：纯 Go 离线文档断链与 README 契约门禁

决策日期 2026-12-11，状态 Accepted，关联 commit `e711762`（配套文档基线 `467b7a0`）。

### 背景与问题

`verify.sh` 原本只覆盖 Go 单测与编译，文档链接、锚点与 README 的 CI 自动化标记全靠人工核对，改动文档后失效往往到构建或发版时才暴露。引入门禁需同时满足三条硬约束：仓库 `go.mod` 保持零外部依赖、执行必须 100% 离线且确定、不能污染 `go build ./...` 与 `go test ./...` 的包集合。

### 决策结论

新增独立工具 `scripts/check_docs.go`，顶部带 `//go:build ignore`，由 `verify.sh` 以 `go run` 调用，仅用 Go 标准库。它扫描 `README.md` 与 `docs/content/**/*.md`，剥离围栏与行内代码后校验本地文件与图片路径、页内及跨页锚点（兼容 Goldmark 中文 slug、大小写折叠、重复标题后缀与 URL 解码），并守卫 README 的 `TAGLINE:START/END`、`STATS:START/END`、`BUILD_DATE` 三组标记；全部外链（http、https、mailto、tel 等）一律跳过，零网络请求。失败逐条输出文件、行号与目标原因并返回非零，通过时输出文件数、链接数、锚点数统计。

### 备选方案与取舍

> [!NOTE]- 备选方案与取舍
> 引入现成 Markdown 链接检查器或 Python 脚本虽省事，但会打破「零外部依赖」并新增 Python 运行时，且与离线约束冲突。把检查塞进常包又会污染常规构建与测试。选择独立 Go 脚本 + build tag，代价是需要自行维护 Goldmark 锚点规则，换取零依赖、毫秒级确定执行与构建隔离。

### 影响与不变约束

> [!IMPORTANT]
> `go.mod`/`go.sum` 不得为文档检查引入任何 `require`。`check_docs.go` 的 build tag 不得移除。外链跳过与零网络约束不得放宽。README 三组标记必须成对完整存在，改动锚点前须先在副本上跑 `msp-dict update-readme` 验证。

## ADR-002：工作流 YAML 可移植探测链与 CI 双平台分工

决策日期 2026-12-11，状态 Accepted，关联 commit `e711762`（探测链与门禁）、`f92615c`（test.yml 接入）。

### 背景与问题

工作流 YAML 校验需要同时适配两类环境：开发者本机可能只有 `go` 与 `node`，CI 的 `ubuntu-latest` 则自带完整解析器；`windows-latest` 缺少 Ruby/PyYAML，若在严格模式下跑门禁会误挂。此外 Linux 端若既跑原 `go test` 又跑内含单测的门禁，会造成重复执行。

### 决策结论

解析器探测按固定顺序执行，命中信息写入 `.dsh-reports/last-verify.json`：

```text
actionlint → python3/yaml.safe_load → ruby/YAML.load_file → node/js-yaml
```

规则按环境分层：

- `CI=true` 或 `GITHUB_ACTIONS=true` 下若四者全缺则直接硬失败，绝不静默跳过。
- 本地全缺时允许退到零依赖最小结构检查 `scripts/check_yaml.go`，但输出必须显式标注「降级/非完整解析」，不得伪装为完整解析通过。
- 仓库脚本禁止硬编码宿主机绝对路径。

`test.yml` 据此按平台分工：`ubuntu-latest` 唯一执行 `bash scripts/verify.sh`，一次覆盖单测、CI 严格 YAML 校验与文档离线检查，并跳过重复的 `go test`。`windows-latest` 跳过 verify.sh，只跑 `go test -v ./...` 与编译冒烟。

### 备选方案与取舍

> [!NOTE]- 备选方案与取舍
> 强行在所有平台装同一解析器会带来镜像差异与权限问题。让两平台都跑 verify.sh 则造成 Linux 单测重复且 Windows 严格模式误挂。按平台分工并以 `runner.os` 条件隔离，代价是两平台校验覆盖不同（Windows 不含 YAML/文档门禁），换取跨平台构建保障与零误挂。

### 影响与不变约束

> [!IMPORTANT]
> 不得放宽 CI 严格模式的硬失败规则，也不得删除降级状态的显式标注。新增解析器须追加到探测链而非替换。平台 `if` 条件与 `go.mod`/`go.sum`、业务代码、构建产物规则均不在本决策改动范围。`verify.sh` 的临时产物必须保持被 `.gitignore` 忽略。

## ADR-003：文档站 docs.yaml 的 PR 预检、权限收口与并发隔离

决策日期 2026-12-11，状态 Accepted，关联 commit `6f3d097`。

### 背景与问题

文档站原先只对 `main` 的 push 构建部署，文档改动的错误要到合入后才暴露；若直接给 PR 复用部署链路，fork PR 会因缺少 `pages: write`/`id-token: write` 权限而失败，且带部署副作用。同时 PR 预检不能阻塞或取消正在进行的 Pages 部署。

### 决策结论

`docs.yaml` 增加 `pull_request` 触发，限定 `main` 分支且路径过滤 `docs/**` 与工作流自身。PR 阶段只做 Hugo 构建与 `offline-search-index.*.json` 存在性、合法非空 JSON 校验，跳过 `Setup Pages`、`Upload artifact` 与整个 `deploy` Job，并在 PR 下不传 `--baseURL`、沿用 `hugo.yml` 配置基址，规避权限与部署副作用。顶层权限降为 `contents: read`，写权限收口到 `deploy` Job；`concurrency.group` 按事件拆为 `docs-pr-<PR 号>` 与 `pages` 两组，互不阻塞或取消。

### 备选方案与取舍

让 PR 复用完整 push 链路最简单，但会触发 fork 权限错误与误部署；放弃 PR 预检则失去合并前校验。选择构建与部署隔离 + 权限收口，代价是 PR 无法验证真实 Pages 基址下的渲染，换取安全与职责清晰。

### 影响与不变约束

Hugo 继续锁定 `v0.172.0` extended——历史版本（0.169）会把离线搜索索引写成 HTML 转义内容，版本回退或升级都可能重新引入该缺陷，不得解除锁定。PR 跳过部署的条件、写权限收口位置与并发组拆分方式不得回退。

## ADR-004：biweekly-build.yml 原子重命名为 monthly-build.yml 与历史归档边界

决策日期 2026-12-11，状态 Accepted，关联 commit `0fb63b8`；空跑激活实证 Run `48750656828`（`success`）。

### 背景与问题

词库发布工作流文件名沿用 `biweekly-build.yml`，但其调度实为每月 1 日的单条 cron（`17 4 1 * *`，UTC 04:17 / 北京时间 12:17），长期名实不符。重命名还需兼顾 Git 历史追踪、README Badge 与各处引用，且不得篡改历史归档中记录的当时真实文件名。

### 决策结论

以 `git mv` 原子重命名为 `monthly-build.yml` 以保留历史追踪，仅同步修改内部 `concurrency.group`、README 顶部 Badge 与跳转链接、`docs/` 活跃文档及 `.trellis/spec/` 路由中的文件名引用；不改 cron、双轨构建步骤、校验逻辑与产物命名。对 GitHub Actions 改名后 Badge 变为 `no status` 的平台行为，推送后以 `dry_run=true` 触发一次空跑激活新 Badge。

### 备选方案与取舍

复制新文件再删旧文件会丢失重命名追踪；保留旧名则持续名实不符。以 `git mv` 单次原子提交代价最小。空跑虽不验证真实发版路径，但能安全激活 Badge 并验证构建链路，无需承担发版副作用。

### 影响与不变约束

> [!IMPORTANT]
> `docs/content/docs/archive/` 下的历史文件名必须原样保留，不随改名篡改。Badge 激活不等于发版链路已验证，正式发版仍需真实触发确认。

> [!NOTE]- 空跑边界的完整口径
> `dry_run=true` 仅跳过四个写副作用步骤（回写 README、提交推送、更新 Release、清理旧版），不跳过 `valias` 变体轨。变体四步只受 `workflow_dispatch && build_valias` 控制，勾选 `build_valias` 时空跑仍会完整执行双轨构建、校验、结构断言与同轨 diff。此前空跑未执行变体轨是因为未勾选默认关闭的 `build_valias`。

## ADR-005：坚持纯 Go 零运行时 ML 依赖

提案日期 2026-12-12，状态 Proposed，尚无关联 commit。

### 背景与问题

`msp-dict` 是面向微软拼音 `mschxudp` 的离线确定性构建工具，产物需逐字节可复现。前沿端侧神经解码或运行时模型推理会引入重型依赖，并破坏构建的确定性与离线约束。

### 决策结论

主干构建流水线严禁引入运行时机器学习框架或外部模型推理依赖。离线权重寻优（如网格搜索或轻量 LTR）的产物必须收敛为 Go 源码常量，运行时只读取常量，不做在线搜索或推理。

### 备选方案与取舍

> [!NOTE]- 备选方案与取舍
> 在构建时调用模型动态重排可获得更好的上下文适配，但会引入外部依赖与不确定性，换取不了可复现产物。选择常量固化，代价是放弃运行时上下文动态重排能力，换取单二进制零依赖、跨平台可复现与 `.dat` 逐字节确定性。

### 影响与不变约束

> [!IMPORTANT]
> 任何新增 `require` 依赖或在构建主链路调用模型的改动均违反本决策。权重寻优结果须连同切分比例与验证集指标一并留档后固化为常量。

## ADR-006：头部冲突桶静态覆盖走 patch 而非 merge

提案日期 2026-12-12，状态 Proposed，尚无关联 commit。

### 背景与问题

若未来用语言模型或人工精选对高频同音冲突桶做离线重排，直接塞进阶段 2 会污染[合并与排序](merge/_index.md) 的纯粹性，并把构建主链路耦合到外部生成流程。

### 决策结论

所有静态冲突覆盖表统一作为正交叠加层，通过[patch 词库叠加](patch.md) 机制在基础词库之上生效；`merge` 阶段不感知此类覆盖表。覆盖规则遵循 patch 既有的「drop 先于 add、add 优先级更高、同词同音后写覆盖」确定性口径。

### 备选方案与取舍

> [!NOTE]- 备选方案与取舍
> 把覆盖表作为额外输入接入 merge 会让阶段 2 承担与词源合并无关的职责，且难以独立回归。选择走 patch 正交叠加，代价是多一步叠加命令，换取阶段 2 职责边界清晰、覆盖表可按需启用或剥离而不影响通用基础词库构建。

### 影响与不变约束

> [!IMPORTANT]
> 静态覆盖表不得改变基础词库构建契约，`merge` 不得为该机制引入新 flag 或外部依赖。该承接边界与[后续候选方案与转正门槛](b2-ranking.md) 保持一致。

## ADR-007：实验排序策略必须通过 Canary 转正门槛

提案日期 2026-12-12，状态 Proposed，尚无关联 commit。

### 背景与问题

跨源词频对齐极易在局部提升时引发高频词大面积换位（churn），仅凭肉眼抽查决定是否切为默认策略缺乏可复现的判据。

### 决策结论

任意实验排序通道升级为默认策略前，必须完整满足[后续候选方案与转正门槛](b2-ranking.md) 与[Canary 排序量化指标](validate.md) 定义的四项硬门槛：纯 Go 零外部依赖且产物 SHA256 逐字节一致、保留验证集 MRR 严格提升且 Win 大于 Loss、全部锚点零红线即评测退出码等于 `0`、通过[diff 语义对比](diff.md) 人工复核前 3 位互换的 Top-50 词条并留档。

### 备选方案与取舍

> [!NOTE]- 备选方案与取舍
> 以主观手感或单一指标决定是否转正，容易引入静默退化。选择量化门槛加人工复核的组合，代价是转正流程更长、实验通道在达标前保持默认关闭，换取杜绝静默手感退化且不拖慢主干发布。

### 影响与不变约束

> [!IMPORTANT]
> 任一门槛未满足时，实验策略必须保持默认关闭，不得进入正式产线。四项门槛的判定口径以[后续候选方案与转正门槛](b2-ranking.md) 与[Canary 排序量化指标](validate.md) 为准，本决策不另立判据。
