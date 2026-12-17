---
title: "发布与回写规格"
linkTitle: "发布与回写"
weight: 80
description: "README 回写、Release Notes、双轨资产与 SHA256SUMS 契约（AC-R01～R08）"
aliases: ["/docs/specs/release/", "/docs/dev/ci-release/"]
---

> 状态：**已实现** — README 刷新、Release Notes、原子写盘、动态校验文案与 CI 资产编排均已落地；逐条状态见 §8。
> 本文是阶段 5 的唯一硬规格；操作 Runbook 与故障排查已并入本文第 7 节，阶段 3 构建见 [build.md](build.md)。

---

## 1. 定位与边界

本节界定发布阶段负责的产物与回写，不覆盖构建和校验。

### 1.1 定位

阶段 5 把阶段 3 的 `.dat` 与 `build_summary.json` 转成可发布资产，并回写仓库内的动态文案。

1. `update-readme`：刷新 README 的统计表、标语、徽章与构建日期。
2. `gen-release-notes`：生成 Release 正文，包含三档对比表、变体小节与来源标记。
3. CI：生成 `SHA256SUMS`、上传资产、发版、按周期清理旧 Release。

### 1.2 非目标

- **不构建词库**：`.dat` 与 `build_summary.json` 由阶段 3 产出。
- **不校验词库**：校验见 [validate.md](validate.md)。
- **不定义二进制格式**：见 [format.md](format.md)。
- **不负责 CI 操作步骤**：命令顺序与环境变量见本文[第 7 节](#7-操作手册与排障)。
- **文档分工**：[build.md](build.md) 负责五阶段总览与阶段 3 构建；[validate.md](validate.md) 负责校验与退出码；本文[第 7 节](#7-操作手册与排障) 负责 CI 操作步骤；[format.md](format.md) 负责字节布局。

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
| `msp_lite_canary.*`、`build_summary*.json` | 阶段 3 | 仅 Actions artifact |
| `msp_full.meta.json` | 阶段 2 | 仅 Actions artifact |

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

## 7. 操作手册与排障

本文以仓库中的 `.github/workflows/` 与 `internal/pipeline/` 为唯一事实来源，系统记录 msp-dict 的自动化校验、文档站部署与词库发布链路。写作格式遵循[写作规范](writing-guide.md)，CLI 参数的权威定义在[构建五阶段](build.md)，设计动机见[架构决策记录](decisions.md)。

### 7.1 工作流总览

仓库把「代码验证」「文档构建」「词库发布」拆到三个互不触发的工作流，各自独立配置权限与并发组，避免词库发布的长任务拖慢代码检查，也避免文档部署误带发布副作用。

#### 7.1.1 工作流清单

| 工作流文件 | 触发条件 | Cron（UTC → 北京时间） | 核心职责 | permissions | 产物与副作用 |
|---|---|---|---|---|---|
| `.github/workflows/test.yml` | `push`、`pull_request`、`workflow_dispatch`（不限制分支与路径） | 无 | 双平台门禁：Linux 跑统一校验、Windows 跑 Go 单测；两平台均编译 CLI、冒烟、守卫 `.env` | 未显式声明（用仓库默认令牌权限） | 无持久化产物，失败即阻断 PR/Push |
| `.github/workflows/docs.yaml` | `push` 到 `main`、`pull_request` 到 `main`，两者均限定改动命中 `docs/**` 或工作流自身；`workflow_dispatch` | 无 | PR 只做 Hugo `v0.172.0` 构建与索引校验（不部署）；`push main` 才构建并部署 Pages | 顶层 `contents: read`；`pages: write`、`id-token: write` 收口在 `deploy` Job | 非 PR 时上传 `docs/public` 为 Pages artifact 并部署；PR 只留构建产物，无部署副作用 |
| `.github/workflows/monthly-build.yml` | `schedule` + `workflow_dispatch` | `17 4 1 * *` → 每月 1 日 04:17 UTC / 12:17 北京时间 | 双轨词库构建、校验、同轨 diff、发版、README 回写与旧版清理；发布 Job 设 `timeout-minutes: 60` 上限 | `contents: write` | Actions artifact（保留 30 天）、GitHub Release 与 Tag、README 统计提交 |

#### 7.1.2 职责解耦的设计意图

`test.yml` 在 `ubuntu-latest` 用 `scripts/verify.sh` 统一回答「单测、工作流 YAML、文档链接是否全绿」，在 `windows-latest` 只跑 Go 单测与构建冒烟，两个平台都不产出外部副作用；`docs.yaml` 同时覆盖「PR 构建预检」与「合入后部署」，写权限只收口在部署 Job；`monthly-build.yml` 是唯一持有仓库写权限的词库工作流，承担发布副作用。三者不通过 `workflow_call` 互相触发，因此单独调试某一条链路不会连锁触发发布。并发组方面，文档站按事件拆成 `docs-pr-<PR 号>` 与 `pages` 两组，PR 预检不会阻塞或取消正在进行的 Pages 部署；两组与 `monthly-build` 都是 `cancel-in-progress: false`，新任务排队而非取消正在运行的任务，防止构建中途被截断。

### 7.2 代码与文档预检流水线

代码侧门禁覆盖 Push 与 PR，文档侧构建校验覆盖 `push` 到 `main`、`pull_request` 到 `main`（均限定改动命中 `docs/**` 或工作流自身）以及手动触发。两条链路使用不同的 Go 缓存策略，理解这一点有助于解释本地与 CI 行为的差异。

#### 7.2.1 代码测试门禁

`test.yml` 以 `fail-fast: false` 在 `ubuntu-latest` 与 `windows-latest` 并行执行，Go 版本固定为 `1.26` 且 `cache: false`，即不启用模块/构建缓存；`on.push` 与 `on.pull_request` 均无路径过滤，改动文档、工作流、脚本或代码都会触发门禁。两平台按系统分工，避免 Linux 重复跑单测，也避免 Windows 缺 Ruby/PyYAML 在严格模式下误挂。

{{< tabs >}}
{{< tab label="ubuntu-latest" >}}

单测步骤名为 `Run verify.sh (CI strict)`，条件 `if: runner.os == 'Linux'`，执行 `bash scripts/verify.sh`。它一次覆盖 Go 单测、CI 严格模式工作流 YAML 完整解析校验与纯 Go 文档离线断链/契约检查；临时产物 `.dsh-reports/last-verify.*` 与 `.tmp/msp-dict` 已被 `.gitignore` 忽略，不干扰后续步骤。

{{< /tab >}}
{{< tab label="windows-latest" >}}

单测步骤名为 `Run go test`，条件 `if: runner.os == 'Windows'`，执行 `go test -v ./...`，不运行 `verify.sh`。这样既保留跨平台测试与编译冒烟，又避开 Windows runner 缺完整 YAML 解析器时的严格模式误挂。

{{< /tab >}}
{{< /tabs >}}

两平台随后都执行编译、CLI 冒烟与 `.env` 守卫，命令如下（Windows 的可执行文件名为 `msp-dict-cli.exe`）：

```bash
go build -o msp-dict-cli ./cmd/msp-dict
./msp-dict-cli --help
./msp-dict-cli crawl --help
! git ls-files '*.env' | grep -q .
```

> [!IMPORTANT]
> CI 由 GitHub Actions 默认注入 `CI=true` 与 `GITHUB_ACTIONS=true`，`verify.sh` 据此进入严格模式：工作流 YAML 的完整解析器四者全缺时直接失败，绝不静默降级。

本地对应的硬门禁同样是 `scripts/verify.sh`：按 `GO_BIN` 环境变量、`/usr/local/go/bin/go`、`PATH` 的顺序探测 Go，找不到时退出 `127`。它依次完成单测、编译、YAML 校验与文档检查，任一失败即非零退出，并把状态与通过/失败/跳过计数写入 `.dsh-reports/last-verify.json` 与 `.dsh-reports/last-verify.log`。

```bash
bash scripts/verify.sh
```

> [!NOTE]- 本地 verify.sh 的解析器探测链与降级边界
> 工作流 YAML 校验按 `actionlint`、`python3` 的 `yaml.safe_load`、`ruby` 的 `YAML.load_file`、`node` 的 `js-yaml` 顺序探测解析器。CI 下四者全缺则直接失败，绝不静默跳过；本地全缺时退到零依赖 Go 最小结构检查 `scripts/check_yaml.go`，输出明确标注「降级/非完整解析」，不冒充完整 YAML 解析。文档检查由 `scripts/check_docs.go` 实现，仅用 Go 标准库、全程零网络：对 `README.md` 与 `docs/content/**/*.md` 剥离围栏代码块与行内代码后，校验本地文件与图片路径、页内及跨页锚点（兼容 Goldmark 中文 slug、大小写折叠、重复标题后缀与 URL 解码），并守卫 README 的 `TAGLINE:START/END`、`STATS:START/END` 与 `BUILD_DATE` 三组标记。两个 Go 工具都带 `//go:build ignore`，不进入常规构建与测试。`scripts/install-hooks.sh` 可把整套校验装成 pre-push 钩子，非 0 退出直接拦截推送。

#### 7.2.2 文档站部署链路

`docs.yaml` 对 `push` 与 `pull_request` 都限定 `main` 分支，并都用路径过滤 `docs/**` 与工作流自身，因此无关代码 PR 不会触发文档构建；`workflow_dispatch` 仍可随时手动触发。PR 阶段只做构建预检：顶层权限仅 `contents: read`，`Setup Pages`、`Upload artifact` 与整个 `deploy` Job 都带 `github.event_name != 'pull_request'` 条件，避免 fork PR 因缺少 Pages 写权限而失败，也不会产生部署副作用；构建步骤在 PR 下不传 `--baseURL`，沿用 `hugo.yml` 配置的基址，非 PR 才用 Setup Pages 步骤输出的 `base_url`。构建后统一执行离线搜索索引校验：在 `docs/public` 下查找 `offline-search-index.*.json`，缺失即报错，再用 `node` 解析确认是非空 JSON 数组。工作流设置 `GOWORK=off` 与 `HUGO_MODULE_WORKSPACE=off`，`HUGO_CACHEDIR` 指向 `docs/.hugo_cache`；Go 版本取自 `docs/go.mod`，并按 `docs/go.sum` 缓存模块依赖，随后拉取 OINK 主题。Hugo 锁定 `0.172.0` extended，`--printPathWarnings` 输出可疑路径告警，`enableGitInfo` 依赖 checkout 的 `fetch-depth: 0`。非 PR 构建的产物上传为 artifact 后由 `deploy` Job 发布到 `github-pages` 环境。

```bash
go mod download github.com/pgsty/oink
hugo --cleanDestinationDir --gc --minify --environment production --printPathWarnings
```

本地复核应使用同一版本，并检查离线搜索索引是否完整且无 HTML 实体残留。

### 7.3 词库双轨自动构建与发布流水线

`monthly-build.yml` 的 `build` Job 在 `ubuntu-latest` 上顺序执行全部阶段，中间文件与 `.dat` 直接输出到仓库根目录（本地开发则统一落在 `.tmp/`）。主流程如下（节点按实际执行顺序排列）：

```mermaid
flowchart LR
  A[1 download] --> B[2 merge]
  B --> C[3 build-releases<br/>主线 / Canary / 可选 valias]
  C --> D[4 validate / check-canary<br/>变体结构断言]
  D --> E[5 变体同轨 diff<br/>可冷启动降级]
  E --> F[6 update-readme<br/>回写并提交]
  F --> G[7 SHA256SUMS / release notes<br/>创建或更新 Release]
  G --> H[8 周期 Release 清理<br/>保留 3 个]
```

#### 7.3.1 上游源拉取

第一步执行 `./msp-dict download --retries 5`。下载器对 33 个源（31 个必选基础源 + 2 个扩展源）按 jsDelivr → Fastly → GitHub Raw 的顺序轮换镜像（主链是 raw 时顺序相反），失败按指数退避叠加 jitter，`.part` 原子写入后再重命名，空响应视为失败。基础源缺失一律报错退出 `1`；扩展源缺失默认只告警，只有显式加 `--strict-ext` 才升级为失败。缓存命中要求文件 SHA256 与 `manifest.json` 记录一致，失配会告警并重下；成功下载后原子写入 `manifest.json`，部分失败时标记 `partial`。代理走标准环境变量 `HTTPS_PROXY` 与 `HTTP_PROXY`。

```bash
./msp-dict download --retries 5
```

#### 7.3.2 词表合并清洗

第二步执行下一条命令，在根目录产出 `msp_full.txt` 与 `msp_full.meta.json`。把 changelog 指到 `.tmp/` 是为了隔离根目录的 `CHANGELOG.md`。合并规则为词级最大词频、B1 恒定频次降级与 A-safe 基础源读音权威，权威定义在[合并与排序规则](merge/_index.md)，本节不复述。

```bash
./msp-dict merge --output . --changelog .tmp/merge_changelog.md
```

#### 7.3.3 双轨 DAT 构建

三档主线、Canary 探针与 valias 变体按轨道隔离构建，两轨同源——都读同一份 `msp_full.txt`。

{{< tabs >}}
{{< tab label="主线三档" >}}

生成 `lite`、`standard`、`full` 三档正式产物，摘要落 `build_summary.json`。

```bash
./msp-dict build-releases --input msp_full.txt --output-dir . --summary build_summary.json
```

{{< /tab >}}
{{< tab label="Canary 探针" >}}

用 `--profiles lite --with-canary --canary-only` 单独生成探针产物，正式词库零污染。

```bash
./msp-dict build-releases --input msp_full.txt --output-dir . \
  --profiles lite --with-canary --canary-only --summary build_summary_canary.json
```

{{< /tab >}}
{{< tab label="valias 变体轨" >}}

变体轨只在手动触发且 `build_valias=true` 时执行：在隔离目录 `.tmp/valias` 下用 `--v-alias --file-suffix -valias` 构建三档 `msp_*-valias.dat` 与 `build_summary_valias.json`，再拷回根目录。校验和在变体目录内单独生成，避免重复生成改变路径格式。

```bash
./msp-dict build-releases --input msp_full.txt --output-dir .tmp/valias \
  --profiles lite,standard,full --v-alias --file-suffix -valias \
  --summary .tmp/valias/build_summary_valias.json
cd .tmp/valias && sha256sum msp_lite-valias.dat msp_standard-valias.dat \
  msp_full-valias.dat > SHA256SUMS-valias && cd -
```

{{< /tab >}}
{{< /tabs >}}

`lite` 档开启别名时按 `MaxTotalEntries=200000` 总成本预算选词，普通词条成本 `1`、可派生别名词条成本 `2`，确保写入严格不超过 20 万条；未开启 `--v-alias` 时主线产物逐字节不变。

#### 7.3.4 结构与内容校验

三档主线逐文件 `validate`，Canary 核验四维，变体另有结构断言，三者互不替代。

{{< tabs >}}
{{< tab label="主线三档" >}}

逐文件执行 `validate`，CI 不带 `--strict`；`--strict` 只影响本地「warning 是否也算失败」，不改变分类。

```bash
for f in msp_lite.dat msp_standard.dat msp_full.dat; do ./msp-dict validate "$f"; done
```

{{< /tab >}}
{{< tab label="Canary 四维" >}}

核验 STRUCT / CANARY / MANIFEST / WINDOWS 四维，前三维全绿即返回 `0`，`[WINDOWS]` 维度恒为 PENDING，只能实机确认。

```bash
./msp-dict check-canary msp_lite_canary.dat --manifest msp_lite_canary.json
```

{{< /tab >}}
{{< tab label="变体结构断言" >}}

每档 `entries` 必须等于 `entries_parsed`、`aliases` 必须大于 `0`、别名占选中行数比值须落在 `[0.12, 0.22]`、`lite` 写入条数不得超过 `200000`。

```bash
jq -r --arg p lite '.profiles[] | select(.profile==$p) | .build.aliases' build_summary_valias.json
```

{{< /tab >}}
{{< /tabs >}}

> [!WARNING]
> CI 不带 `--strict`：它是本地可选严格卡口，不改变 `validate` 的分类语义。

> [!NOTE]- 退出码分类优先级与变体断言阈值
> | 项 | 取值 |
> |---|---|
> | `validate` 退出码 | `0` 通过、`2` 格式错误、`3` 文件损坏、`4` 内容违规 |
> | 分类优先级 | format → corruption → content |
> | 变体 `entries` | 必须等于 `entries_parsed` |
> | 变体 `aliases` | 每档必须大于 `0` |
> | 别名占比 | `[0.12, 0.22]` |
> | `lite` 写入上限 | `200000` |

#### 7.3.5 同轨基线比对

主线不做 diff，只有变体轨在手动开启变体时做同轨比对；冷启动与失败路径的判定如下。

```mermaid
flowchart TD
  A[取上一版 Release] --> B{有上一版?}
  B -- 否 --> S1[冷启动降级跳过]
  B -- 是 --> C{查询资产列表成功?}
  C -- 否 --> F1[阻断: 网络或令牌问题]
  C -- 是 --> D{含 msp_lite-valias.dat?}
  D -- 否 --> S2[冷启动降级跳过]
  D -- 是 --> E{下载成功?}
  E -- 否 --> F2[阻断: 不降级]
  E -- 是 --> G[执行 diff]
  G --> H{换血率超 2.0%<br/>或短词漂移超 0?}
  H -- 是 --> F3[退出码 2 阻断发布]
  H -- 否 --> OK[通过]
```

工作流先从最近 10 个 Release 中排除当前 Tag 取上一版，比对命令如下。

```bash
./msp-dict diff .tmp/prev-valias/msp_lite-valias.dat msp_lite-valias.dat \
  --max-churn-pct 2.0 --max-short-flips 0
```

> [!WARNING]
> 换血率超过 `2.0%` 或短词首位漂移超过 `0` 即视为门禁违例，退出码 `2` 阻断发布。CLI 侧这三个门禁默认都是 `-1`（禁用），阈值由 CI 显式传入；指标定义见[语义对比规格](diff.md)。资产查询失败（网络或令牌问题）与下载失败同样阻断，严禁静默降级，避免漏检。

#### 7.3.6 校验和与发布说明生成

主线校验和与变体校验和分别生成，发布说明由模板组装，两条轨道互不影响。

```bash
sha256sum msp_lite.dat msp_standard.dat msp_full.dat > SHA256SUMS
```

主线校验和在更新 Release 步骤中生成，固定三行、内容即文件名，不随工作目录变化。变体校验和则由变体构建步骤在 `.tmp/valias` 目录内生成 `SHA256SUMS-valias`（纯文件名、无目录前缀），再拷回根目录，避免重复生成改变路径格式。

```bash
./msp-dict gen-release-notes --tag "$TAG" --dat-dir . \
  --template docs/templates/release-notes-template.md \
  --changelog .tmp/merge_changelog.md --output release_notes.md
```

模板的四个占位符 `{{TAG}}`、`{{CHANGES}}`、`{{TABLE_HEADER}}`、`{{TABLE}}` 必须各出现恰好 1 次；有上一版正文且包含溯源标记 `<!-- entries: dat-parse -->` 并能解析出旧数据行时才输出「较上版」列，否则静默降级为无对比表；开启变体时追加 `## 可选变体（*-valias.dat 双编码）` 小节，不传变体摘要时主线正文逐字不变。

#### 7.3.7 文档状态回写

在创建或更新 Release 之前执行 `./msp-dict update-readme`，按真实 DAT 词条数刷新根目录 `README.md` 的统计表、标语、徽章与构建日期。DAT 在仓库根或 `.tmp/dist` 中按修改时间取最新；只有三个 DAT 一个都找不到时才回退读 `build_summary.json`；最新文件损坏或解析结果不可信时直接失败退出、不写 README，也不退回旧副本。随后以 `github-actions[bot]` 身份提交 `README.md`（提交信息 `Monthly build: <日期>`）并推送，无差异则跳过提交。这一系列副作用与发布步骤一样受 `dry_run` 守卫，空跑时全部跳过。

```bash
./msp-dict update-readme
```

#### 7.3.8 创建 Tag 与 GitHub Release

发布步骤先生成 Release Notes 与主线 `SHA256SUMS`，再按 Tag 处理 Release：Tag 存在则更新正文并覆盖资产，不存在则新建并一次性上传全部资产。Tag 由专门的步骤解析并写入 `GITHUB_ENV`，发布步骤以 Tag 同时作为标题。

```bash
gh release view "$TAG" --repo arbaleast/msp-dict
gh release edit "$TAG" --title "$TAG" --notes-file release_notes.md --repo arbaleast/msp-dict
gh release upload "$TAG" $ASSETS --clobber --repo arbaleast/msp-dict
gh release create "$TAG" $ASSETS --title "$TAG" --notes-file release_notes.md --repo arbaleast/msp-dict
```

资产清单为主线的 `msp_lite.dat`、`msp_standard.dat`、`msp_full.dat`、`SHA256SUMS`，开启变体时再追加三档 `*-valias.dat` 与 `SHA256SUMS-valias`。发布完成后执行旧版清理：按 `^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}$` 筛选周期 Tag，按创建时间倒序保留最近 3 个，其余删除，SemVer 风格的 Tag 全部豁免。

```bash
gh release delete "$tag" --cleanup-tag --yes --repo arbaleast/msp-dict
```

### 7.4 发布资产与版本标签规范

每次正式 Release 的资产分主线与变体两轨，各自有独立的校验文件；Canary 与摘要 JSON 只进 Actions artifact，不进入 Release。

#### 7.4.1 发布资产清单

资产与回写的字段级契约见本文第 3 至第 5 节。

| 资产文件名 | 所属轨道 | 用途 | 校验对应 |
|---|---|---|---|
| `msp_lite.dat` | 主线 | 系统自带微软拼音旧版设置页（≤20 万条） | `SHA256SUMS` |
| `msp_standard.dat` | 主线 | 商店新版中文输入法 App（含单字） | `SHA256SUMS` |
| `msp_full.dat` | 主线 | 商店新版 App / 全量存档 / 转其他输入法 | `SHA256SUMS` |
| `SHA256SUMS` | 主线 | 主线三档的 SHA-256 校验和，固定三行 | 自身即校验清单，用 `sha256sum -c` 核对 |
| `msp_lite-valias.dat` | v-alias 变体 | `jv/qv/xv/yv` 别名轨的 lite 档 | `SHA256SUMS-valias` |
| `msp_standard-valias.dat` | v-alias 变体 | 别名轨的 standard 档 | `SHA256SUMS-valias` |
| `msp_full-valias.dat` | v-alias 变体 | 别名轨的 full 档 | `SHA256SUMS-valias` |
| `SHA256SUMS-valias` | v-alias 变体 | 变体三档的 SHA-256 校验和，仅在开启变体时随 Release 上传 | 自身即校验清单 |

`msp_lite_canary.dat`、`msp_lite_canary.json`、`build_summary.json`、`build_summary_canary.json`、`msp_full.meta.json`、`build_summary_valias.json` 只上传为 Actions artifact（保留 30 天），用于排障与取证，不是 Release 附件；`SHA256SUMS-valias` 则在上表所示的开启变体场景随 Release 上传；`release_notes.md` 作为发版正文注入，也不作为附件上传。

#### 7.4.2 版本标签与防覆盖

定时触发固定使用周期标签 `vYYYY.MM.01`，日期取 UTC；手动触发未填 `tag` 时用当天 UTC 日期 `vYYYY.MM.DD`，填了自定义 Tag 则必须先通过正则 `^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}(-[0-9A-Za-z.-]+)?$`，否则步骤报错退出 `1`。Tag 已存在时不重建 Release，而是更新正文并以 `--clobber` 覆盖同名资产，因此重复手动触发同一天不会失败，只会重写当版资产。旧版清理只淘汰严格匹配周期格式的 Tag，自定义 SemVer 标签永远保留。

### 7.5 手动触发、空跑演练与版本撤回

手动触发用于验证流程与补发版本，默认空跑，所有外部副作用都被 `dry_run` 守卫拦下。

> [!WARNING]
> 误发布撤回涉及删除 Release、Tag 与回退提交，属于不可逆操作；执行前确认目标 Tag，并优先在空跑环境复核。

#### 7.5.1 workflow_dispatch 输入参数

| 参数 | 类型 | 默认值 | 适用场景 |
|---|---|---|---|
| `dry_run` | boolean | `true` | 默认空跑：构建、校验、上传 artifact，但不回写 README、不打 Tag、不发 Release、不清理旧版；确认无误后改为 `false` 正式发版 |
| `build_valias` | boolean | `false` | 额外构建 `*-valias.dat` 变体；定时触发从不构建变体，只有手动触发且置 `true` 才执行 |
| `tag` | string | 空字符串（非必填） | 自定义 Release Tag，须符合 `vYYYY.MM.DD` 或 `vYYYY.MM.DD-suffix`；留空则手动触发用当天 UTC 日期 |

#### 7.5.2 dry_run 空跑演练

在 Actions 页面选择 `monthly-build.yml` 的 Run workflow，`dry_run` 保持默认 `true`，按需勾选 `build_valias`，等价于下面的 CLI 触发。

```bash
gh workflow run monthly-build.yml --ref main -f dry_run=true
```

空跑仍会执行检出、Go 测试、编译 CLI、下载与合并词源、解析 Tag、构建三档与 Canary、逐档校验、Canary 四维检查，并上传名为 `msp-dict-dat-<run_number>` 的 Actions artifact；勾选变体时还会构建、校验、做结构断言与同轨 diff。被跳过的是四个带写副作用的步骤：更新 README 统计、提交并推送、更新 Release、清理旧版——它们的条件都是 `github.event_name != 'workflow_dispatch' || !inputs.dry_run`。验收方式是查看 Job 日志中「Build release DAT files」「Validate DAT files」「Check canary probes」「Upload DAT artifacts」等步骤是否全绿，并在 Summary/artifact 中确认 DAT、摘要 JSON 齐全；同时确认没有 `Monthly build:` 提交、没有新 Release。「Upload DAT artifacts」带 `if: always()`，即使构建或校验失败也会上传 DAT 与摘要并保留 `30` 天，失败时同样可下载 artifact 取证。变体冷启动降级会打印「冷启动」提示，grep 日志即可区分「降级跳过」与真正校验失败。

#### 7.5.3 误发布撤回清单

确认需要撤回时，按以下顺序操作，避免先删 Tag 后找不到对应 Release。

```bash
# 1) 删除 Release 及其本地引用对应的远程 Tag（--cleanup-tag 一并删远程 Tag）
gh release delete <TAG> --cleanup-tag --yes --repo arbaleast/msp-dict

# 2) 若第 1 步未带 --cleanup-tag，则单独删除远程与本地 Tag
gh release delete <TAG> --yes --repo arbaleast/msp-dict
git push --delete origin <TAG>
git tag -d <TAG>

# 3) 回退 README 统计提交（先用 git log 找到 "Monthly build: YYYY-MM-DD" 的提交号）
git log --oneline -5
git revert <回写提交号>
git push

# 4) 复核：确认 Tag、Release 与 README 状态已恢复
gh release view <TAG> --repo arbaleast/msp-dict || echo "Release 已删除"
git status --short
```

旧版清理步骤删除的历史 Release 不在回退范围内，若误删的是被清理的旧版本，须重新触发对应 Tag 的发版才能恢复；撤回过程中不要修改 STATS/TAGLINE 标记本身，否则下一次 `update-readme` 会因锚点缺失而硬失败。

### 7.6 自动化契约与修改工作流须知

自动化依赖一组不可破坏的契约：README 锚点、Hugo 版本、产物与校验文件命名，以及双轨同源关系。任何工作流或发布脚本改动前都要先守住这些边界，并按规定顺序本地验证。

#### 7.6.1 不可破坏的自动化契约

产物与校验文件名是关键对外契约：主线固定三档 DAT 与 `SHA256SUMS`，变体固定三档 `*-valias.dat` 与 `SHA256SUMS-valias`，两轨必须同源同一份 `msp_full.txt`，变体通过 `--file-suffix -valias` 命名，主线文件名零变化。徽章 `词条-\d+万\+-blue` 由同一逻辑按全量档词条数替换。

> [!NOTE]- README 三组自动化标记与 Hugo 版本锁定
> `README.md` 的三个锚点是 `msp-dict update-readme` 的写入点：`<!-- STATS:START -->` 与 `<!-- STATS:END -->` 缺失会硬报错退出 `1`；`<!-- TAGLINE:START -->` 与 `<!-- TAGLINE:END -->` 缺失只静默跳过；`<!-- BUILD_DATE: … -->` 正则缺失则静默无操作。Hugo 版本锁定在 `docs.yaml` 的 `hugo-version: '0.172.0'`（extended），历史上 0.169 会把离线搜索索引写成 HTML 转义内容，因此不得升级或降级；站点 `params.offline_search: true` 依赖该版本生成正确的 JSON。

#### 7.6.2 修改前本地校验清单

改动 `.github/workflows/*.yml` 或 `internal/pipeline/` 的发布逻辑前，依次完成：

1. 对 YAML 做语法校验（`bash scripts/verify.sh` 已内置探测链，也可用编辑器或 actionlint 单独校验），确认 `on`、`permissions`、`concurrency` 与步骤 `if` 条件未误改。
2. 运行 `bash scripts/verify.sh` 确认退出码 `0`（同时覆盖单测、编译、YAML 与文档离线检查）。
3. 用 `workflow_dispatch` 先跑一次 `dry_run: true`，核对 artifact 完整性与日志告警；只有空跑验收通过，才把 `dry_run` 改为 `false` 正式发版。
4. 若改动涉及 README 锚点或文档链接，`scripts/check_docs.go` 会在本地直接报出文件与行号；仍建议先在副本上执行 `msp-dict update-readme` 验证再合入。若涉及 Tag 清理正则，务必保留 SemVer 豁免，避免误删手工版本。

### 7.7 常见 CI 故障排查

高频故障按现象、根因与处理方式归类如下；所有命令在本地仓库根目录执行，排障时优先对照对应工作流的 Job 日志。发布 Job 设有 `timeout-minutes: 60` 上限，超时会被 Actions 终止；「Upload DAT artifacts」带 `if: always()`，构建或校验失败仍会上传 DAT 与摘要并保留 `30` 天，可下载 artifact 事后定位。

| 故障现象 | 常见根因 | 定位与处理方式 |
|---|---|---|
| 上游源下载超时或全部镜像失败 | 网络/代理异常，或上游文件名变更、镜像下线 | 检查 `HTTPS_PROXY`/`HTTP_PROXY`，本地重跑 `./msp-dict download --retries 5`；查 `.cache/manifest.json` 确认哪些源成功。基础源必须修复，扩展源可临时用默认告警降级；上游改名需同步 `internal/pipeline/download.go` 的源清单 |
| 变体同轨 diff 词条数异常触发熔断 | 换血率超过 `2.0%` 或短词首位漂移超过 `0` | 从 Job 日志读 `churn_pct`、`rank1_flips`、`short_word_flips`，对照[语义对比规格](diff.md) 判断是否预期；属预期变更则按需调整基线，否则回查合并/profile 改动。注意资产查询或下载失败也会阻断，日志会明确区分「失败」与「冷启动跳过」 |
| `validate` 校验失败 | 退出码 `2` 格式错误、`3` 文件损坏、`4` 内容违规 | 按[二进制格式规格](format.md) 的分类定位，本地用 `--json` 看具体 issue；`--strict` 只影响 warning 是否算失败。产物损坏时重跑构建，不要手动改 `.dat` |
| `update-readme` 锚点不匹配或推送冲突 | README 被手工改动导致 `STATS:START/END` 标记缺失，或 CI 与人工同时提交 README | 缺失标记时按错误提示补回字面量标记；推送冲突时先拉取最新 `main` 再重试，保留 CI 的统计结果，不要手改 STATS 区块。全部 DAT 缺失会回退 `build_summary.json`，摘要也缺失则直接报错 |
| Hugo 构建或搜索索引异常 | Hugo 版本漂移、OINK 模块拉取失败、frontmatter 或链接写法错误 | 确认 `hugo version` 为 `0.172.0`，本地 `go mod download github.com/pgsty/oink`，用 `--printPathWarnings` 复现路径告警；检查 `docs/public/offline-search-index.zh.*.json` 能否被 JSON 解析、是否残留 `&lt;` 等实体；索引缺失多与 `params.offline_search` 被改动有关 |

---

## 8. 验收矩阵（AC-R）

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
> | AC-R08 | 周期 Release 清理 | 仅匹配 `^v[0-9]{4}\.[0-9]{2}\.[0-9]{2}$`，保留最近 3 个 | ✅ `monthly-build.yml` `gh release list --limit 1000` |
