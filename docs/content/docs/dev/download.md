---
title: "词源下载规格"
linkTitle: "词源下载"
weight: 50
description: "源清单、镜像回退、HTTP 健壮性、缓存校验、原子写盘、并发池与调度超时契约（AC-D1～D13）"
aliases: ["/docs/specs/download/"]
---

> 状态：**AC-D1～D13 全部满足** — `internal/pipeline/download.go` 覆盖 33 个配置源、三镜像回退、显式 Transport 与 `--timeout`、响应体上限、重试分类与逐镜像告警、GitHub Token/限流处理、流式 SHA256 与缓存校验、`.part` 与清单原子写、`partial` 标记，以及进程内并发池（`--concurrency`）与 Host 级软降级；测试见 `download_test.go` 与 `download_ac12_test.go`。大文件优先调度、空闲超时与信号优雅取消（AC-D13）均已落地；测试见 `download_test.go`、`download_ac12_test.go` 与 `download_ac13_test.go`。
> 本文是阶段 1 的唯一硬规格，[构建五阶段](build.md) 只保留摘要。

---

## 1. 定位与非目标

本节界定下载阶段的职责边界，避免与合并、爬虫两条链路混淆。

### 1.1 定位

`msp-dict download` 把 33 个配置源拉取到 `.cache/`，校验后写入唯一权威清单 `manifest.json`。产物是阶段 2（`merge`）的输入，本阶段不解析词条、不合并、不生成任何 `.dat`。

### 1.2 明确非目标（Non-Goals）

- **不做词条解析与合并**：YAML 头、注释与字段切分全部留给阶段 2（[合并规格](merge/_index.md)）。
- **不做 G2P（字形到读音转换 / 汉字自动注音）**：拼音完全来自上游。
- **不覆盖爬虫网络栈**：`internal/crawler/fetchers` 的 7 个在线源与本阶段完全正交，其超时与重试策略不受本文约束。
- **不硬锁 commit SHA**：基础源采用 `floating` 跟踪策略，理由与补偿手段见 §3.2。
- **不回退本地陈旧缓存**：网络全链失败时直接报错，避免静默产出旧词库（§4.4）。
- **不发布产物**：上传与 Release 由阶段 5 与 CI 负责。
- **文档分工**：[构建五阶段](build.md) 负责总览与 Runbook；[合并规格](merge/_index.md) 负责词级合并；[发布与回写](release.md#7-操作手册与排障) 负责工作流编排；[写作规范](writing-guide.md) 负责排版底线。

---

## 2. 结构总览

下载阶段只有三类落盘物：源文件、临时文件与清单。下表给出路径与生命周期。

| 路径 | 类型 | 生命周期 |
|---|---|---|
| `.cache/<filename>` | 源文件 | 持久；命中校验通过后复用 |
| `.cache/<filename>.part` | 临时文件 | 单次下载；成功 `rename`、失败删除 |
| `.cache/manifest.json` | 唯一权威清单 | 持久；每次实际下载后原子重写 |

**进程内并发模型（AC-D12）**：`DownloadSources` 用容量为 `--concurrency`（默认 `4`）的 `chan struct{}` 作信号量限流，配合 `sync.WaitGroup` 等待全部任务；**不使用遇错取消的 `errgroup`**。每个源在原始列表中的下标对应一个预分配结果槽 `results[i]`，工作协程只写自己下标对应的槽、绝不写共享的 `manifest.json` 或错误切片，因此汇聚前零锁且无数据竞争；`wg.Wait()` 后主协程按 `BaseFiles()` / `ExtendedSources()` 的原始顺序串行遍历 `results[i]`，依次写入 `manifest.json` 的 `files` 条目与错误汇总，顺序确定，并维持 AC-D9「单源失败不中止、最后统一汇总」的语义。共享的 `stderr` 逐镜像告警用 `sync.Mutex` 保护，防止并发输出交错。33 源文件名互异，因此 `.part` 不会冲突；跨进程并发仍维持未定义（见 §6.2）。

**大文件优先调度（AC-D13）**：派发任务时，把已知大文件 `ext-zhwiki.dict.yaml`、`rime-ice_tencent.txt`、`rime-ice_base.txt` 排在任务列表最前，优先推入信号量队列，使耗时最长的下载尽早开始，消除尾部单文件空转。这只是**派发顺序**的调整：每个任务仍持有它在原始 `BaseFiles()` / `ExtendedSources()` 列表中的下标，结果一律写回 `results[i]`，主协程按原始下标顺序汇聚清单与错误，因此输出与 AC-D9 的错误顺序保持 100% 确定，与派发顺序无关。

```mermaid
flowchart TD
  A["DownloadSources"] --> B{"缓存可信且未 --force"}
  B -- 是 --> C["跳过并保留清单记录"]
  B -- 否 --> D["按镜像链逐个尝试"]
  D --> E{"HTTP 结果"}
  E -- 2xx --> F["写入 .part 卡上限并流式计算 SHA256"]
  F --> G["原子 rename 落盘"]
  E -- 可重试错误 --> H{"还有镜像或轮次"}
  E -- 不可重试 4xx --> I["放弃该源并记录失败"]
  H -- 是 --> D
  H -- 否 --> I
  C --> J["按原始顺序汇聚并写入清单"]
  G --> J
  I --> K["汇总全部失败"]
  J --> K
  K --> L{"存在基础源失败"}
  L -- 是 --> M["写 partial 清单并退出 1"]
  L -- 否 --> N["写完整清单并退出 0"]
```

---

## 3. 源清单与版本跟踪

源清单是硬编码常量，新增或删除源必须同步本文与验收矩阵。

### 3.1 33 个配置源

| 组 | 数量 | 文件 |
|---|---:|---|
| rime-ice | 5 | `rime-ice_base.txt`、`rime-ice_ext.txt`、`rime-ice_tencent.txt`、`rime-ice_8105.txt`、`rime-ice_others.txt` |
| rime-frost | 26 | `rime-frost_base.txt`、`_ext`、`_8105`、`_others`、`_food`、`_idiom`、`_history`、`_medication`、`_computer`、`_sport`、`_geography`、`_exthot`、`_game`、`_music`、`_media`、`_animal`、`_chess`、`_chess2`、`_industry_product`、`_inputmethod`、`_literature`、`_name`、`_name2`、`_place`、`_shulihua`、`_luna_pinyin`（扩展名均为 `.txt`） |
| 扩展源 | 2 | `ext-moegirl.dict.yaml`、`ext-zhwiki.dict.yaml` |

- **合计**：31 个基础源 + 2 个扩展源 = 33 个配置源。
- **`rime-frost_composite.txt` 不属于本阶段**：它只在阶段 2 作为 `IsOptionalMergeFile("rime-frost_composite.txt")` 判定的可选输入存在，`download` 不拉取、不计入 33 源。
- 基础源与扩展源的枚举分别定义在 `BaseFiles()` 与 `ExtendedSources()`，顺序即尝试顺序。

### 3.2 基础源采用 floating 跟踪

基础源 URL 直接指向上游默认分支，不锁定 commit SHA。

| 上游 | 引用形式 | 例 |
|---|---|---|
| rime-ice | `@main` | `https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml` |
| rime-frost | `@master` | `https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts/base.dict.yaml` |

选择 floating 的理由是月度定时构建必须自动获得上游新词。代价与补偿如下。

- **代价**：同一 tag 在不同月份可能对应不同上游内容，字节级不可复现。
- **补偿**：`manifest.json` 记录每个文件的 `url`、`sha256`、`size` 与本次 `updated_at`。内容完整性由哈希闭环校验，跨月差异可凭两份清单直接归因。
- **边界**：`url` 记录的是配置 URL（含 `@main`/`@master`），不是解析后的 commit；需要精确复现旧版时必须依赖归档的 `.cache/` 或 Release 产物。
- **升级路径**：若未来要求可复现发布，改为在清单中记录解析后的 commit SHA，并把 URL 切换为 `@<sha>`；该变更需同步修订本节与 AC-D1。

### 3.3 扩展源解析

扩展源优先走 GitHub Releases API，失败才回退固定 tag。

1. 请求 `https://api.github.com/repos/<repo>/releases/latest`，按 `Matcher` 匹配资产名。
2. 命中且 `browser_download_url` 非空则作为首选 URL。
3. API 非 `200`、解码失败或无匹配资产时，回退 `FallbackURL`，并向 `stderr` 打印告警。
4. 扩展源默认失败仅告警并跳过；`--strict-ext` 时升级为退出码 `1`。

| 扩展源 | Repo | 匹配规则 | 回退地址 |
|---|---|---|---|
| `ext-moegirl.dict.yaml` | `outloudvi/mw2fcitx` | 文件名等于 `moegirl.dict.yaml` | `releases/download/20261024/moegirl.dict.yaml` |
| `ext-zhwiki.dict.yaml` | `felixonmars/fcitx5-pinyin-zhwiki` | 前缀 `zhwiki-`、后缀 `.dict.yaml` | `releases/download/0.3.1/zhwiki-20261018.dict.yaml` |

### 3.4 许可证与再分发说明

4 个自动上游各自的协议如下，均按上游仓库声明核对，不替上游推断未声明的授权。

| 自动上游 | 协议 | 再分发边界 |
|---|---|---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | GPL-3.0 | 遵循上游 GPL-3.0 条款再分发 |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | GPL-3.0 | 遵循上游 GPL-3.0 条款再分发 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | MIT | 保留上游版权与许可声明 |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | The Unlicense | 上游已贡献至公有领域，无强制保留条款 |

> [!IMPORTANT]
> 本项目的 [MIT 协议](https://github.com/arbaleast/msp-dict/blob/main/LICENSE) 只覆盖构建工具代码，不改变上游词库内容的版权归属。词库以形态转换与清洗排序后的形态随 Release 分发，具体授权与再分发条件以上游仓库声明为准；升级上游或新增来源前先核对协议。

搜狗细胞词库不在此表——它不是自动上游，仅在用户自行放入 `.cache/scel/` 时由合并阶段读取，协议遵循该词库来源声明。

---

## 4. 镜像回退与重试契约

镜像链由配置 URL 的形态决定，重试只发生在可恢复错误上。

### 4.1 三镜像链

| 主链形态 | 尝试顺序 |
|---|---|
| `cdn.jsdelivr.net/gh/<repo>@<ref>/<path>` | `cdn.jsdelivr.net` → `fastly.jsdelivr.net` → `raw.githubusercontent.com` |
| `raw.githubusercontent.com/<repo>/<ref>/<path>` | `raw.githubusercontent.com` → `cdn.jsdelivr.net` → `fastly.jsdelivr.net` |
| 其他 URL | 仅原 URL |

扩展源的首选 URL 与 `FallbackURL` 组成独立的两元素链，不参与上述三镜像展开。

### 4.2 重试与退避

`--retries` 表示整条镜像链的最大轮数，默认 3。

| 项 | 契约 |
|---|---|
| 可重试 | 连接超时、DNS 临时失败、连接重置、`5xx`、`429`、`403（限流）`、空响应体 |
| 不可重试 | 除 `429` 与限流 `403` 外的 `4xx`（含 `404`、`401`、非限流 `403`） |
| 退避 | 指数退避，基准 1s、倍率 2、上限 30s，叠加 ±20% jitter |
| 告警 | 每个镜像失败即向 `stderr` 输出 URL、状态码或错误原因 |

> [!IMPORTANT]
> 普通 `404` 严禁跨轮重复重试。它对同一 URL 是确定性失败，重试只会放大上游压力并拖长构建时间。镜像切换仍可继续，因为不同镜像的可用性不同。

### 4.3 失败告警格式

逐镜像告警与最终汇总都必须包含可定位信息。

```text
Warning: <filename> 镜像失败 <url> — HTTP 404
Warning: <filename> 镜像失败 <url> — dial tcp: i/o timeout
Error: 基础源下载失败 (2 个):
  rime-ice_base.txt: 全部镜像失败: cdn HTTP 500; fastly HTTP 500; raw timeout
```

### 4.4 不回退本地陈旧缓存

网络全链失败时，即使 `.cache/<filename>` 存在且非空，也不得直接复用为兜底。原因是旧词库会在无任何差异提示的情况下进入月度发布，破坏「本月词库」的语义。唯一例外是缓存已通过 §6.1 的完整性校验且本次未加 `--force`，此时属于正常命中，不是失败回退。

### 4.5 Host 级软降级（AC-D12）

跨源镜像按 `url.Host` 维护一份进程内连续失败计数，默认阈值 `2`，达到阈值即把该 Host 标记为「降级」。

| 项 | 契约 |
|---|---|
| 故障判定 | 仅连接错误、超时、`5xx`、`429`、`403（限流）` 计入；`404`、`401`、非限流 `403` 绝不计入，避免确定性失败污染镜像信誉 |
| 重排 | 每个源尝试前，对 §4.1 的三镜像链做稳定重排：健康镜像在前、降级镜像移至队尾兜底（不删除，仍可重试） |
| 恢复 | 任一 `2xx` 立即把该 Host 的连续失败计数清零并解除降级 |
| 范围 | 仅作用于基础源三镜像链；扩展源 API 与 `FallbackURL` 不参与重排 |

软降级与 §4.2 的重试互补：重试处理单次源内的瞬时失败，Host 级降级处理跨源维度的持续故障镜像，两者都不改变「镜像全失败才计入该源失败」的汇总语义。

---

## 5. HTTP 与网络健壮性红线

> [!IMPORTANT]
> 下载器必须显式构造 `http.Transport`，不得依赖 `http.DefaultTransport` 的零值超时。任何一项缺失都视为契约违规。

| 项 | 目标值 | 说明 |
|---|---|---|
| `DialContext` 超时 | 10s | 建连阶段 |
| `TLSHandshakeTimeout` | 10s | 握手阶段 |
| `ResponseHeaderTimeout` | 30s | 首字节前 |
| 总超时 | 5m（`--timeout` 可配） | 单请求总耗时硬上限，放宽后覆盖 57 MiB 大文件在弱网下的慢速传输，不再误杀活连接 |
| 响应体空闲超时 | 30s（`--idle-timeout` 可配） | 每次 `Read` 成功读到字节即重置计时器；连接卡死超过该值立即中止并清理 `.part` |
| `CheckRedirect` | 最多 5 次 | 超出返回错误 |
| `MaxIdleConns` / 每主机 | 16 / 8 | 控制连接复用 |
| 单文件响应体上限 | 128 MiB | `MaxBytesReader` 硬卡，超限中止并清理 `.part` |

- **代理**：沿用标准库行为，继承 `HTTPS_PROXY` 与 `HTTP_PROXY`，大小写均可。
- **GitHub API 鉴权**：读取 `GITHUB_TOKEN`，其次 `GH_TOKEN`，注入 `Authorization: Bearer <token>` 与 `Accept: application/vnd.github+json`。
- **限流处理（扩展源 API）**：`releases/latest` 返回 `403` / `429` 时打印告警并读 `Retry-After`，有该头则按秒等待；**无 `Retry-After` 时直接回退 `FallbackURL`**，不在 API 上重试。
- **限流处理（基础源镜像）**：三镜像链上的 `403（限流）` / `429` 计入可重试，按 §4.2 退避等待或切换到下一镜像；达到 Host 级阈值（§4.5）时该 Host 被软降级并在后续源重排到队尾。
- **令牌不落盘**：Token 只存在于进程环境，严禁写入清单、日志或错误消息。
- **并发度约束（AC-D12）**：`--concurrency` 只控制 §2 的信号量宽度，不改变 §4 的重试、退避与 §6 的原子写语义；告警输出需互斥，汇聚顺序需与原始源列表一致。
- **空闲超时与总上限（AC-D13）**：`--idle-timeout`（默认 `30s`，`<= 0` 返回退出码 `2`）只掐断「无字节进展」的卡死连接，不限制慢速但持续推进的传输；`--timeout`（放宽至 `5m`）仍是整条请求的总硬上限，两者任一触发都按失败处理、清理 `.part` 并交由 §4 的重试逻辑决定下一步。

---

## 6. 缓存、原子写盘与唯一清单

缓存可信度、写盘原子性与清单权威性共同决定阶段 1 的数据可靠性。

### 6.1 缓存命中红线

> [!IMPORTANT]
> 缓存命中必须同时满足 `Size > 0` 且文件 SHA256 与 `manifest.json` 记录一致。缺失清单记录、哈希失配、读取失败一律视为不可信，必须重新下载并向 `stderr` 打印告警。

- **首次迁移**：历史缓存只有 `sources_metadata.json` 而无 `manifest.json`，升级后首轮会把全部源判为不可信并重下一次，属预期行为。
- **`--force`**：跳过命中判断，强制重下并重算哈希。
- **过期策略**：不做时间过期。上游更新通过 `--force` 或清空缓存触发，月度 CI 使用全新 runner 天然冷启动。
- **热跳过行为**：校验通过触发热跳过时，不重新下载、不重写 `manifest.json` 与 `files` 条目，`updated_at` 保持上次实际下载时间。

### 6.2 原子写盘

所有源文件统一走临时文件加原子 `rename`。

1. 在目标同目录创建 `<filename>.part`，保证 `rename` 不跨文件系统。
2. 用 `io.MultiWriter(partFile, sha256.New())` 流式写入：同一遍写完 `.part`、累计字节数并计算 SHA256，超过 §5 上限立即中止；`rename` 成功后直接返回 `(size, sha256Hex)`，不再二次 `os.Open` 读盘算哈希。
3. 写入或 `Close` 失败时删除 `.part` 并返回错误。
4. 空响应体（0 字节）同样删除 `.part` 并返回错误。
5. 全部成功后才 `os.Rename(part, dst)`，目标文件不会出现半截状态。
6. 进程内并发（AC-D12）为每个源分配互异文件名，`.part` 不冲突；但两个 `download` 进程同时运行仍会争用同名 `.part`，跨进程并发不在本阶段范围，调用方需自行串行化。
7. 信号优雅取消（AC-D13）：`cmdDownload` 用 `signal.NotifyContext` 监听 `SIGINT` / `SIGTERM`，把 `ctx` 透传到所有 HTTP 请求。收到中断时立即取消全部在途请求，工作协程在写盘路径上感知取消并清理各自未完成的 `.part`；主协程不写不完整的 `manifest.json`（已落盘的目标文件保留，未完成的丢弃），随后退出。

### 6.3 唯一权威清单

`manifest.json` 是 `.cache/` 的唯一权威清单，`sources_metadata.json` 正式废弃，不再生成也不再读取。

| 项 | 契约 |
|---|---|
| 写盘方式 | 临时文件 + 原子 `rename`，与源文件同策略 |
| 错误处理 | 序列化失败与写盘失败都必须返回错误，严禁 `_ =` 吞掉 |
| 部分成功 | 存在基础源失败时仍写入已成功文件的条目，并置 `"partial": true` |
| 哈希来源 | 下载成功的文件用写 `.part` 时流式计算的 SHA256；缓存命中校验仍由 `fileDigest` 读盘核验 |
| 热跳过 | 不重写清单，保留上次内容 |
| 字段 | `format`、`updated_at`、`partial`、`files` |

> [!NOTE]- manifest.json 完整 Schema 样例（点击展开）
> ```json
> {
>   "format": "msp-dict-cache-manifest/1",
>   "updated_at": "2026-12-11T04:17:00Z",
>   "partial": false,
>   "files": {
>     "rime-ice_base.txt": {
>       "url": "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml",
>       "sha256": "3e0bd5fac9f21494612d7a8525901bb3d1d4647a05770d0c34ffec6f9108572c",
>       "size": 16623015
>     },
>     "ext-zhwiki.dict.yaml": {
>       "url": "https://github.com/felixonmars/fcitx5-pinyin-zhwiki/releases/download/0.3.1/zhwiki-20261018.dict.yaml",
>       "sha256": "b0c1d2e3f4a5968778695a4b3c2d1e0f9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d",
>       "size": 57688941,
>       "kind": "extended"
>     }
>   }
> }
> ```
>
> 约束：`sha256` 为小写 hex；`size` 为字节数；`kind` 仅扩展源出现且固定为 `extended`；`partial` 恒出现，布尔值；`updated_at` 为 UTC `RFC3339`。

---

## 7. CLI 参数、错误处理与退出码

命令行契约必须与 `cmdDownload` 的 flag 定义逐项一致。

| flag | 默认 | 语义 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录，不存在则创建 |
| `--force` | `false` | 忽略缓存命中，强制重下 |
| `--retries` | `3` | 镜像链最大轮数 |
| `--strict-ext` | `false` | 扩展源失败升级为错误 |
| `--timeout` | `5m` | 单请求总耗时硬上限 |
| `--idle-timeout` | `30s` | 响应体读取空闲超时，`<= 0` 返回退出码 `2` |
| `--concurrency` | `4` | 进程内下载并发度（AC-D12）；`<= 0` 返回退出码 `2`，`1` 等价串行 |
| 信号 | `SIGINT` / `SIGTERM` | 通过 `signal.NotifyContext` 取消全部在途请求并清理 `.part` |

| 退出码 | 含义 |
|---:|---|
| `0` | 全部基础源成功，扩展源成功或已按默认降级 |
| `1` | 任一基础源失败，或 `--strict-ext` 下扩展源失败 |
| `2` | 参数解析错误（含 `--concurrency <= 0`、`--idle-timeout <= 0`） |

- **单源失败语义**：继续下载其余源，最后汇总全部失败的文件名、URL 与原因，一次性返回。
- **部分成功**：已成功文件仍写入清单并标记 `partial`，失败文件不产生条目。
- **信号中断语义（AC-D13）**：收到 `SIGINT` / `SIGTERM` 时立即取消在途请求、清理未完成 `.part`，不写不完整清单，按非零退出码结束。
- **CI 契约**：`monthly-build.yml` 以 `--retries 5` 调用，未开启 `--force` 与 `--strict-ext`，runner 每次全新，等价冷启动。

本地调试命令独立执行。

```bash
go build -o .tmp/msp-dict ./cmd/msp-dict
.tmp/msp-dict download --cache .cache --retries 5
```

强制刷新并观察逐镜像告警。

```bash
.tmp/msp-dict download --cache .cache --force --timeout 120s
```

---

## 8. 边界条件

| 情形 | 预期行为 |
|---|---|
| `404` / `401` | 该镜像立即失败，不跨轮重试，继续下一镜像 |
| `403` / `429` 限流 | 读 `Retry-After`，打印告警，必要时回退 `FallbackURL` |
| `5xx` | 计入可重试，按退避换镜像或下一轮 |
| 空响应体 | 删除 `.part`，视为该镜像失败 |
| 响应体超 128 MiB | 中止读取、删除 `.part`、报错 |
| 重定向超过 5 次 | 返回错误，不继续跟随 |
| 磁盘写满 | 返回错误并清理 `.part` |
| 清单损坏或缺失 | 全部缓存判为不可信，重下并重建 |
| 扩展源 API 无匹配资产 | 回退 `FallbackURL` 并告警 |
| 进程内并发（`--concurrency`） | AC-D12 已满足：`chan struct{}` 信号量 + `results[i]` 结果槽 + 主协程按原始顺序串行汇聚，告警由 `sync.Mutex` 保护；`1` 等价串行 |
| 响应体读取卡死（AC-D13） | 空闲超过 `--idle-timeout`（默认 30s）即中止、清理 `.part`；持续慢速传输不受影响 |
| 总耗时超过 `--timeout`（AC-D13） | 放宽到 5m 后仍为硬上限，超时中止并清理 `.part` |
| `SIGINT` / `SIGTERM`（AC-D13） | 取消全部在途请求、清理未完成 `.part`、不写不完整清单，按非零码退出 |
| 两个进程并发下载 | 未定义，调用方需串行化 |

---

## 9. 验收矩阵（AC-D）

覆盖统计：**AC-D1 ~ AC-D13 全部满足**。测试见 `internal/pipeline/download_test.go`、`internal/pipeline/download_ac12_test.go` 与 `internal/pipeline/download_ac13_test.go`。

> [!NOTE]- 13 条验收矩阵（点击展开）
> | 编号 | 场景 | 预期 | 状态 |
> |---|---|---|---|
> | AC-D1 | 源枚举与 floating 声明 | 31 基础 + 2 扩展 = 33 源；不含 `rime-frost_composite.txt`；基础源 URL 指向 `main`/`master`；清单记录 `url`/`sha256`/`size`/`updated_at` | ✅ 现行（`download.go` `BaseFiles()` / `ExtendedSources()`） |
> | AC-D2 | 三镜像顺序与逐镜像告警 | jsdelivr 主链 `cdn → fastly → raw`，raw 主链反向；每次镜像失败向 `stderr` 输出 URL 与原因 | ✅ 已满足（`downloadWithMirrors` 逐镜像告警） |
> | AC-D3 | 重试分类与 403/429 | 仅超时/连接错误/`5xx`/`429` 重试；普通 `4xx` 不跨轮；`403`/`429` 读 `Retry-After` 并支持 Token | ✅ 已满足（`shouldRetry` + `backoffDelay`） |
> | AC-D4 | 分项超时与响应体上限 | `Dial`/`TLS`/`ResponseHeader` 分项超时、`--timeout` 总超时、重定向 ≤5、`MaxBytesReader` 128 MiB | ✅ 已满足（`newHTTPClient` + `downloadAtomic`） |
> | AC-D5 | SHA256 缓存校验 | `Size > 0` 且哈希与清单一致才命中；缺失或失配自动重下并告警；`--force` 强制重下 | ✅ 已满足（`cacheMatches`） |
> | AC-D6 | 原子写盘与 `.part` 清理 | 同目录 `.part` + `rename`；空响应、写失败、超限均删除临时文件 | ✅ 已满足（`downloadAtomic`） |
> | AC-D7 | 清单原子写与 partial | 清单临时文件 + `rename`；序列化/写盘错误必须返回；部分基础源失败仍写已成功条目并置 `partial: true` | ✅ 已满足（`writeManifestAtomic`） |
> | AC-D8 | 扩展源降级与 strict-ext | API 失败回退固定 tag 并告警；默认跳过，`--strict-ext` 返回错误 | ✅ 已满足（`resolveExtendedURL` / `DownloadSources`） |
> | AC-D9 | 多源汇总与退出码 | 单源失败不中止，汇总全部失败后返回；退出码 `0`/`1`/`2` 与 §7 一致 | ✅ 已满足（`cmdDownload`） |
> | AC-D10 | 离线异常测试 | 用 `httptest.Server` 或可注入 `http.Client` 覆盖超时、`404`/`403`/`429`/`500`、空体、超大体、镜像回退、损坏缓存、`--force`、写盘中断 | ✅ 已满足（`httptest.Server` 覆盖超时、404/429/500、Token、重定向、超大体、SHA 篡改、partial） |
> | AC-D11 | CI 与文档口径一致 | `monthly-build.yml` 传 `--retries 5`；本文与[构建五阶段](build.md) 的源数量、默认值与退出码一致 | ✅ 已满足 |
> | AC-D12 | 进程内并发池与 Host 级软降级 | `--concurrency` 默认 `4`、`<=0` 退出 `2`、`1` 等价串行；`chan struct{}` 信号量限流 + 预分配 `results[i]` 结果槽 + 主协程按 `BaseFiles()`/`ExtendedSources()` 原始顺序串行汇聚 `manifest.json` 与错误（汇聚段零锁、顺序确定、无数据竞争），`stderr` 告警由 `sync.Mutex` 保护；按 `url.Host` 统计连续失败，阈值 `2` 触发三镜像链稳定重排（降级镜像移至队尾兜底、不删除），任一 `2xx` 清零恢复；仅连接错误/超时/`5xx`/`429`/限流 `403` 计入，`404`/`401`/非限流 `403` 绝不计入；扩展源 API 与 `FallbackURL` 不参与重排 | ✅ 已满足（`TestAC_D12_ConcurrencyDeterministicAggregation`、`TestAC_D12_HostDegradeSkipsSickMirror`、`TestAC_D12_404DoesNotDegrade`、`TestAC_D12_SuccessResetsDegrade`、`TestAC_D12_StreamingSHA256`） |
> | AC-D13 | 大文件优先调度、空闲超时与信号取消 | 派发时把 `ext-zhwiki.dict.yaml`、`rime-ice_tencent.txt`、`rime-ice_base.txt` 优先推入信号量，结果仍写回原始下标 `results[i]`，清单与错误汇总顺序 100% 确定；`--idle-timeout` 默认 `30s`、`<=0` 退出 `2`，每次成功读到字节重置计时器，卡死即中止并清理 `.part`，慢速但持续传输不受影响；`--timeout` 放宽至 `5m` 作为总硬上限；`signal.NotifyContext` 监听 `SIGINT`/`SIGTERM` 并把 `ctx` 透传到 HTTP 请求，取消时在途请求立即中止、清理未完成 `.part`、不写不完整清单 | ✅ 已满足（`TestAC_D13_IdleTimeoutSlowStream`、`TestAC_D13_IdleTimeoutStalledStream`、`TestAC_D13_ContextCancelCleansPart`、`TestAC_D13_LargeFilesDispatchedFirst`） |
