---
title: "词源下载规格"
linkTitle: "词源下载"
weight: 50
description: "源清单、镜像回退、HTTP 健壮性、缓存校验、原子写盘、并发池与调度超时契约（AC-D1～D13）"
aliases: ["/docs/specs/download/"]
---

> 状态：**AC-D1～D13 全部满足** — `internal/pipeline/download.go` 覆盖 33 个配置源、三镜像回退、显式 Transport 与 `--timeout`、响应体上限、重试分类与逐镜像告警、GitHub Token/限流处理、流式 SHA256 与缓存校验、`.part` 与清单原子写、`partial` 标记，以及进程内并发池（`--concurrency`）与 Host 级软降级；测试见 `download_test.go`、`download_ac12_test.go` 与 `download_ac13_test.go`。
> 本文是阶段 1 的唯一硬规格，[构建五阶段](build.md) 只保留摘要。

## 1. Stage 1 职责与术语

[稳定契约]

### 1.1 定位

`msp-dict download` 把 33 个配置源拉取到 `.cache/`，校验后写入唯一权威清单 `manifest.json`。产物是阶段 2（`merge`）的输入；本阶段不解析词条、不合并、不生成任何 `.dat`。

### 1.2 术语定义

| 术语 | 定义 |
|---|---|
| G2P | 字形到读音转换（自动注音）；下载器不做 G2P，拼音完全来自上游 |
| 配置源 | 下载阶段声明的 33 个源：31 个基础源 + 2 个扩展源 |
| 缓存命中 | 目标文件 `Size > 0`、非空且 SHA256 与 `manifest.json` 记录一致，且本次未加 `--force`；命中时零 HTTP 请求 |
| floating | 基础源 URL 指向上游 `main`/`master`，不锁定 commit SHA |
| 镜像链 | 一个源按配置 URL 形态展开的候选 URL 序列；基础源通常为三镜像，扩展源为 API 首选 + `FallbackURL` |
| partial 清单 | 本次存在基础源失败或 `--strict-ext` 下扩展源失败时，写盘清单的 `partial` 为 `true` |
| Host 级软降级 | 某个镜像 Host 连续失败达到阈值后，在后续基础源的三镜像链中被稳定移到队尾；仍保留兜底位置 |

### 1.3 明确非目标（Non-Goals）

- **不做词条解析与合并**：YAML 头、注释与字段切分全部留给阶段 2（[合并规格](merge/_index.md)）。
- **不做 G2P**：拼音完全来自上游。
- **不覆盖爬虫网络栈**：`internal/crawler/fetchers` 的在线源与本阶段完全正交，其超时与重试策略不受本文约束。
- **不硬锁 commit SHA**：基础源采用 floating 策略，理由与补偿手段见 §3.5。
- **不回退本地陈旧缓存**：网络全链失败时直接报错，避免静默产出旧词库；唯一例外是已通过缓存命中校验的正常复用。
- **不发布产物**：上传与 Release 由阶段 5 与 CI 负责。
- **文档分工**：[构建五阶段](build.md) 负责总览与 Runbook；[合并规格](merge/_index.md) 负责词级合并；[发布与回写](release.md) 负责工作流编排；[写作规范](writing-guide.md) 负责排版底线。

## 2. 下载与缓存判定流程

[稳定契约]

### 2.1 业务流程图

```mermaid
flowchart TD
  A["开始 download"] --> B{"缓存记录存在、Size>0、SHA256 一致且未加 --force?"}
  B -->|是| C["缓存命中：跳过下载"]
  B -->|否| D["按镜像链逐个尝试"]
  D --> E{"单次 HTTP 结果"}
  E -->|2xx 且响应体非空| F["写入 .part，流式计算 SHA256 并检查上限"]
  F --> G["原子 rename 落盘"]
  E -->|可重试错误| H{"还有镜像或轮次?"}
  E -->|不可重试 4xx| I["放弃该源并记录失败"]
  H -->|是| D
  H -->|否| I
  C --> J["按原始源顺序汇聚结果"]
  G --> J
  I --> J
  J --> K{"存在基础源失败?"}
  K -->|是| L["有成功下载时写 partial 清单；退出 1"]
  K -->|否| M{"存在扩展源失败且开启 --strict-ext?"}
  M -->|是| N["有成功下载时写 partial 清单；退出 1"]
  M -->|否| O["有成功下载时写清单；退出 0"]
```

### 2.2 判定规则

| 场景 | 缓存可信 | 行为 | 清单行为 |
|---|---|---|---|
| 冷启动或 `manifest.json` 缺失/损坏 | 否 | 全部源走网络下载 | 至少一个源成功时写入新清单；全失败不写 |
| 命中：文件非空、SHA256 与记录一致、未加 `--force` | 是 | 跳过下载，零 HTTP | 全部跳过时不重写，保留旧内容或不存在 |
| 文件为空、读取失败、哈希/大小失配或缺少记录 | 否 | 打印告警并重新下载 | 成功下载后更新对应条目 |
| `--force` | 忽略命中判断 | 强制重新下载并重算 SHA256 | 成功下载后更新条目 |
| 基础源失败 | — | 单源失败不中止，最后统一汇总并退出 `1` | 有成功下载时写 `partial: true`；失败源不产生条目 |
| 扩展源失败、未开 `--strict-ext` | — | 告警并降级跳过，其他源继续 | 不计入严格失败；有成功下载时写清单，`partial` 取决于基础源/严格扩展失败 |
| 扩展源失败、开启 `--strict-ext` | — | 退出 `1` | 有成功下载时写 `partial: true` |

> [!IMPORTANT]
> 网络全链失败时，即使 `.cache/<filename>` 存在且非空，也不得直接复用为兜底。旧词库会在无差异提示的情况下进入月度发布，破坏“本月词库”的语义；缓存复用只发生在 §4.5 的完整性校验通过时。

## 3. 下载源清单

[稳定契约]

### 3.1 Rime-Ice 基础源（5 个）

上游默认引用：`iDvel/rime-ice@main`；基础 URL 使用 `cdn.jsdelivr.net/gh/<repo>@<ref>/<path>`。

| 文件名 | 上游路径 | 说明 |
|---|---|---|
| `rime-ice_base.txt` | `cn_dicts/base.dict.yaml` | 基础词典 |
| `rime-ice_ext.txt` | `cn_dicts/ext.dict.yaml` | 扩展词典（B1 常量源） |
| `rime-ice_tencent.txt` | `cn_dicts/tencent.dict.yaml` | 词频表（B1 常量源） |
| `rime-ice_8105.txt` | `cn_dicts/8105.dict.yaml` | 常用字表 |
| `rime-ice_others.txt` | `cn_dicts/others.dict.yaml` | 其他词条 |

### 3.2 Rime-Frost 基础源（26 个）

上游默认引用：`gaboolic/rime-frost@master`；除 `rime-frost_luna_pinyin.txt` 外均使用 `cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/<path>`。

| 文件名 | 上游路径 | 说明 |
|---|---|---|
| `rime-frost_base.txt` | `cn_dicts/base.dict.yaml` | 基础词典 |
| `rime-frost_ext.txt` | `cn_dicts/ext.dict.yaml` | 扩展词典 |
| `rime-frost_8105.txt` | `cn_dicts/8105.dict.yaml` | 常用字表 |
| `rime-frost_others.txt` | `cn_dicts/others.dict.yaml` | 其他词条 |
| `rime-frost_food.txt` | `cn_dicts_cell/food.dict.yaml` | 分类词库 |
| `rime-frost_idiom.txt` | `cn_dicts_cell/idiom.dict.yaml` | 分类词库 |
| `rime-frost_history.txt` | `cn_dicts_cell/history.dict.yaml` | 分类词库 |
| `rime-frost_medication.txt` | `cn_dicts_cell/medication.dict.yaml` | 分类词库 |
| `rime-frost_computer.txt` | `cn_dicts_cell/computer.dict.yaml` | 分类词库 |
| `rime-frost_sport.txt` | `cn_dicts_cell/sport.dict.yaml` | 分类词库 |
| `rime-frost_geography.txt` | `cn_dicts_cell/geography.dict.yaml` | 分类词库 |
| `rime-frost_exthot.txt` | `cn_dicts_cell/exthot.dict.yaml` | 分类词库 |
| `rime-frost_game.txt` | `cn_dicts_cell/game.dict.yaml` | 分类词库 |
| `rime-frost_music.txt` | `cn_dicts_cell/music.dict.yaml` | 分类词库 |
| `rime-frost_media.txt` | `cn_dicts_cell/media.dict.yaml` | 分类词库 |
| `rime-frost_animal.txt` | `cn_dicts_cell/animal.dict.yaml` | 分类词库 |
| `rime-frost_chess.txt` | `cn_dicts_cell/chess.dict.yaml` | 分类词库 |
| `rime-frost_chess2.txt` | `cn_dicts_cell/chess2.dict.yaml` | 分类词库 |
| `rime-frost_industry_product.txt` | `cn_dicts_cell/industry_product.dict.yaml` | 分类词库 |
| `rime-frost_inputmethod.txt` | `cn_dicts_cell/inputmethod.dict.yaml` | 分类词库 |
| `rime-frost_literature.txt` | `cn_dicts_cell/literature.dict.yaml` | 分类词库 |
| `rime-frost_name.txt` | `cn_dicts_cell/name.dict.yaml` | 分类词库 |
| `rime-frost_name2.txt` | `cn_dicts_cell/name2.dict.yaml` | 分类词库 |
| `rime-frost_place.txt` | `cn_dicts_cell/place.dict.yaml` | 分类词库 |
| `rime-frost_shulihua.txt` | `cn_dicts_cell/shulihua.dict.yaml` | 分类词库 |
| `rime-frost_luna_pinyin.txt` | `luna_pinyin.dict.yaml` | 唯一使用 `raw.githubusercontent.com` 入口的源；B1 常量源 |

### 3.3 扩展源（2 个）

| 文件名 | Repo | 匹配规则 | API 失败时的回退地址 |
|---|---|---|---|
| `ext-moegirl.dict.yaml` | `outloudvi/mw2fcitx` | 资产名等于 `moegirl.dict.yaml` | `https://github.com/outloudvi/mw2fcitx/releases/download/20261024/moegirl.dict.yaml` |
| `ext-zhwiki.dict.yaml` | `felixonmars/fcitx5-pinyin-zhwiki` | 前缀 `zhwiki-`、后缀 `.dict.yaml` | `https://github.com/felixonmars/fcitx5-pinyin-zhwiki/releases/download/0.3.1/zhwiki-20261018.dict.yaml` |

### 3.4 不计入 33 源的输入

- **合计**：31 个基础源 + 2 个扩展源 = 33 个配置源。
- **`rime-frost_composite.txt` 不属于本阶段**：它只在阶段 2 作为 `IsOptionalMergeFile("rime-frost_composite.txt")` 判定的可选输入存在，`download` 不拉取、不计入 33 源。
- **搜狗细胞词库（`.cache/scel/*.scel`）**：只在用户自行放置后由阶段 2 读取；下载器不拉取。
- 基础源与扩展源的枚举顺序即尝试和结果汇聚顺序；当前顺序由 `BaseFiles()` 与 `ExtendedSources()` 常量给出，见 §7.1。

### 3.5 基础源采用 floating 跟踪

基础源 URL 直接指向上游默认分支，不锁定 commit SHA。

| 上游 | 引用形式 | 例 |
|---|---|---|
| rime-ice | `@main` | `https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml` |
| rime-frost | `@master` | `https://cdn.jsdelivr.net/gh/gaboolic/rime-frost@master/cn_dicts/base.dict.yaml` |

- **代价**：同一 tag 在不同月份可能对应不同上游内容，字节级不可复现。
- **补偿**：`manifest.json` 记录每个文件的 `url`、`sha256`、`size` 与本次 `updated_at`。内容完整性由哈希闭环校验，跨月差异可凭两份清单直接归因。
- **边界**：`url` 记录的是配置 URL（含 `@main`/`@master`），不是解析后的 commit；需要精确复现旧版时必须依赖归档的 `.cache/` 或 Release 产物。
- **升级路径**：若未来要求可复现发布，改为在清单中记录解析后的 commit SHA，并把 URL 切换为 `@<sha>`；该变更需同步修订本节与 AC-D1。

### 3.6 扩展源解析与许可证

扩展源优先请求 GitHub Releases API：`https://api.github.com/repos/<repo>/releases/latest`，按 `Matcher` 匹配资产名；命中且 `browser_download_url` 非空时作为首选 URL。API 非 `200`、解码失败或无匹配资产时回退 `FallbackURL` 并告警。扩展源默认失败仅告警并跳过；`--strict-ext` 时升级为退出码 `1`。

| 自动上游 | 协议 | 再分发边界 |
|---|---|---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | GPL-3.0 | 遵循上游 GPL-3.0 条款再分发 |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | GPL-3.0 | 遵循上游 GPL-3.0 条款再分发 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | MIT | 保留上游版权与许可声明 |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | The Unlicense | 上游已贡献至公有领域，无强制保留条款 |

> [!IMPORTANT]
> 本项目的 [MIT 协议](https://github.com/arbaleast/msp-dict/blob/main/LICENSE) 只覆盖构建工具代码，不改变上游词库内容的版权归属。词库以形态转换与清洗排序后的形态随 Release 分发；升级上游或新增来源前先核对协议。搜狗细胞词库不在本表，协议遵循该词库来源声明。

## 4. 参数、并发与失败语义

[稳定契约]

### 4.1 CLI 参数与退出码

| flag | 默认 | 语义 |
|---|---|---|
| `--cache` | `.cache` | 缓存目录，不存在则创建 |
| `--force` | `false` | 忽略缓存命中，强制重下 |
| `--retries` | `3` | 整条镜像链最大轮数 |
| `--strict-ext` | `false` | 扩展源失败升级为错误 |
| `--timeout` | `5m` | 单请求总耗时硬上限 |
| `--idle-timeout` | `30s` | 响应体读取空闲超时，`<= 0` 返回退出码 `2` |
| `--concurrency` | `4` | 进程内下载并发度；`<= 0` 返回退出码 `2`，`1` 等价串行 |
| 信号 | `SIGINT` / `SIGTERM` | 取消全部在途请求并清理未完成 `.part`，不写不完整清单 |

| 退出码 | 含义 |
|---:|---|
| `0` | 全部基础源成功，扩展源成功或已按默认降级 |
| `1` | 任一基础源失败，或 `--strict-ext` 下扩展源失败 |
| `2` | 参数解析错误（含 `--concurrency <= 0`、`--idle-timeout <= 0`） |

### 4.2 并发、调度与顺序确定性

- `--concurrency` 只控制同时处理的任务数，不改变重试、退避与原子写语义；`1` 等价串行。
- 派发时优先开始耗时最长的大文件：`ext-zhwiki.dict.yaml`、`rime-ice_tencent.txt`、`rime-ice_base.txt`；这只改变派发顺序，不改变结果顺序。
- 每个源保留原始下标；所有任务结束后按原始源清单顺序汇聚结果，清单条目与错误汇总顺序确定，与完成先后无关。
- 逐镜像告警需互斥输出，避免并发交错；跨进程同时运行两个 `download` 会争用同名 `.part`，不在本阶段支持范围。
- 单源失败不中止其他源；全部结束后统一汇总失败，再按退出码规则返回。

### 4.3 镜像回退、重试与 Host 软降级

镜像链由配置 URL 的形态决定，重试只发生在可恢复错误上。

| 主链形态 | 尝试顺序 |
|---|---|
| `cdn.jsdelivr.net/gh/<repo>@<ref>/<path>` | `cdn.jsdelivr.net` → `fastly.jsdelivr.net` → `raw.githubusercontent.com` |
| `raw.githubusercontent.com/<repo>/<ref>/<path>` | `raw.githubusercontent.com` → `cdn.jsdelivr.net` → `fastly.jsdelivr.net` |
| 其他 URL | 仅原 URL |

扩展源的首选 URL 与 `FallbackURL` 组成独立的两元素链，不参与基础源三镜像展开。

| 项 | 契约 |
|---|---|
| 可重试 | 连接超时、DNS 临时失败、连接重置、`5xx`、`429`、`403（限流）`、空响应体 |
| 不可重试 | 除 `429` 与限流 `403` 外的 `4xx`（含 `404`、`401`、非限流 `403`） |
| 退避 | 指数退避，基准 1s、倍率 2、上限 30s，叠加 ±20% jitter |
| 告警 | 每个镜像失败即向 `stderr` 输出 URL、状态码或错误原因 |
| 普通 `404` | 不跨轮重复重试，但仍切换到下一个镜像；避免放大上游压力 |

逐镜像告警与最终汇总都必须包含可定位信息：

```text
Warning: <filename> 镜像失败 <url> — HTTP 404
Warning: <filename> 镜像失败 <url> — dial tcp: i/o timeout
Error: 基础源下载失败 (2 个):
  rime-ice_base.txt: 全部镜像失败: cdn HTTP 500; fastly HTTP 500; raw timeout
```

**Host 级软降级**：跨源镜像按 `url.Host` 维护进程内连续失败计数，默认阈值 `2`。

| 项 | 契约 |
|---|---|
| 故障判定 | 仅连接错误、超时、`5xx`、`429`、`403（限流）` 计入；`404`、`401`、非限流 `403` 不计入 |
| 重排 | 每个源尝试前对三镜像链做稳定重排：健康镜像在前，降级镜像移至队尾兜底，不删除 |
| 恢复 | 任一 `2xx` 立即把该 Host 的连续失败计数清零并解除降级 |
| 范围 | 仅作用于基础源三镜像链；扩展源 API 与 `FallbackURL` 不参与重排 |

### 4.4 HTTP 与网络健壮性

> [!IMPORTANT]
> 下载器必须显式构造 `http.Transport`，不得依赖 `http.DefaultTransport` 的零值超时。

| 项 | 目标值 | 说明 |
|---|---|---|
| `DialContext` 超时 | 10s | 建连阶段 |
| `TLSHandshakeTimeout` | 10s | 握手阶段 |
| `ResponseHeaderTimeout` | 30s | 首字节前 |
| 总超时 | 5m（`--timeout` 可配） | 单请求总耗时硬上限 |
| 响应体空闲超时 | 30s（`--idle-timeout` 可配） | 每次成功读到字节即重置计时器；卡死超过该值立即中止并清理 `.part` |
| `CheckRedirect` | 最多 5 次 | 超出返回错误 |
| `MaxIdleConns` / 每主机 | 16 / 8 | 控制连接复用 |
| 单文件响应体上限 | 128 MiB | 读取上限，超限中止并清理 `.part` |

- **代理**：沿用标准库行为，继承 `HTTPS_PROXY` 与 `HTTP_PROXY`，大小写均可。
- **GitHub API 鉴权**：读取 `GITHUB_TOKEN`，其次 `GH_TOKEN`，注入 `Authorization: Bearer <token>` 与 `Accept: application/vnd.github+json`。
- **限流处理（扩展源 API）**：`releases/latest` 返回 `403` / `429` 时打印告警并读取 `Retry-After`；有该头则按秒等待，无该头时直接回退 `FallbackURL`，不在 API 上重试。
- **限流处理（基础源镜像）**：三镜像链上的 `403（限流）` / `429` 计入可重试，按 §4.3 退避或切换镜像；达到 Host 阈值后按 §4.3 软降级。
- **令牌不落盘**：Token 只存在于进程环境，不写入清单、日志或错误消息。
- **空闲超时与总上限**：`--idle-timeout` 只掐断“无字节进展”的卡死连接，不限制慢速但持续推进的传输；`--timeout` 是整条请求的总硬上限，两者任一触发都按失败处理、清理 `.part` 并交由重试逻辑决定下一步。

### 4.5 缓存、原子写盘与失败语义

**缓存命中红线**：必须同时满足文件 `Size > 0` 且 SHA256 与 `manifest.json` 记录一致。缺失清单记录、哈希失配、文件为空或读取失败都视为不可信，重新下载并告警。历史缓存只有 `sources_metadata.json` 而无 `manifest.json` 时，首轮视为不可信并重下；不做时间过期，上游更新通过 `--force` 或清空缓存触发。

**原子写盘**：所有源文件统一走同目录临时文件加原子 `rename`。

1. 在目标同目录创建 `<filename>.part`，保证 `rename` 不跨文件系统。
2. 流式写入 `.part`，同一遍累计字节数并计算 SHA256；超过 §4.4 上限立即中止；`rename` 成功后直接返回 `(size, sha256Hex)`，不再二次读盘算哈希。
3. 写入或 `Close` 失败时删除 `.part` 并返回错误；空响应体（0 字节）同样删除 `.part` 并返回错误。
4. 全部成功后才将 `.part` 原子改名为目标文件，目标文件不会出现半截状态。
5. 信号取消（`SIGINT` / `SIGTERM`）：立即取消全部在途请求；每个未完成任务清理自己的 `.part`；主流程不写不完整清单，已落盘目标保留、未完成丢弃，随后按非零退出码结束。
6. 两个 `download` 进程同时运行仍会争用同名 `.part`，跨进程并发不在本阶段范围。

**失败语义**：

- 单源失败继续下载其余源，最后汇总全部失败的文件名、URL 与原因，一次性返回。
- 基础源失败：汇总后退出 `1`；若本次至少有一个成功下载的文件，仍写入已成功条目并置 `partial: true`，失败文件不产生条目。
- 扩展源默认失败仅告警并跳过；`--strict-ext` 下作为失败汇总并退出 `1`。
- 全部源都失败时没有可写清单，直接返回错误；不得回退旧缓存。

### 4.6 边界条件

| 情形 | 预期行为 |
|---|---|
| `404` / `401` | 该镜像立即失败，不跨轮重试，继续下一镜像 |
| `403` / `429` 限流 | 基础源按可重试处理；扩展源 API 读取 `Retry-After` 后回退 `FallbackURL` |
| `5xx` | 计入可重试，按退避换镜像或下一轮 |
| 空响应体 | 删除 `.part`，视为该镜像失败 |
| 响应体超 128 MiB | 中止读取、删除 `.part`、报错 |
| 重定向超过 5 次 | 返回错误，不继续跟随 |
| 磁盘写满 | 返回错误并清理 `.part` |
| 清单损坏或缺失 | 全部缓存判为不可信，重下并重建 |
| 扩展源 API 无匹配资产 | 回退 `FallbackURL` 并告警 |
| 进程内并发（`--concurrency`） | 并发池限流；结果按原始源顺序汇聚，告警互斥输出；`1` 等价串行 |
| 响应体读取卡死 | 空闲超过 `--idle-timeout` 即中止、清理 `.part`；持续慢速传输不受影响 |
| 总耗时超过 `--timeout` | 超时中止并清理 `.part`；默认 5m 仍为硬上限 |
| `SIGINT` / `SIGTERM` | 取消全部在途请求、清理未完成 `.part`、不写不完整清单，按非零码退出 |
| 两个进程并发下载 | 未定义，调用方需自行串行化 |

## 5. .cache/manifest.json Schema

[稳定契约]

### 5.1 顶层字段

| 字段 | 类型 | 出现规则 | 说明 |
|---|---|---|---|
| `format` | string | 写盘时恒有 | 固定 `"msp-dict-cache-manifest/1"` |
| `updated_at` | string(RFC3339) | 写盘时恒有 | 上次实际下载后的 UTC 时间；热跳过保持旧值 |
| `partial` | boolean | 写盘时恒有 | 本次存在基础源失败，或 `--strict-ext` 下扩展源失败时为 `true` |
| `files` | object，键=文件名 | 写盘时恒有 | 成功清单记录的并集；失败源不产生条目；热跳过不产生本次新条目 |

### 5.2 `files.<name>` 子字段

| 子字段 | 类型 | 说明 |
|---|---|---|
| `url` | string | 该文件记录的下载地址（扩展源为 API 解析出的首选地址或回退地址） |
| `sha256` | string | 小写 hex |
| `size` | number | 文件字节数 |
| `kind` | string | 仅扩展源出现，固定为 `"extended"`；基础源无此键 |

### 5.3 最小示例

```json
{
  "format": "msp-dict-cache-manifest/1",
  "updated_at": "2026-12-11T04:17:00Z",
  "partial": false,
  "files": {
    "rime-ice_base.txt": {
      "url": "https://cdn.jsdelivr.net/gh/iDvel/rime-ice@main/cn_dicts/base.dict.yaml",
      "sha256": "3e0bd5fac9f21494612d7a8525901bb3d1d4647a05770d0c34ffec6f9108572c",
      "size": 16623015
    },
    "ext-zhwiki.dict.yaml": {
      "url": "https://github.com/felixonmars/fcitx5-pinyin-zhwiki/releases/download/0.3.1/zhwiki-20261018.dict.yaml",
      "sha256": "b0c1d2e3f4a5968778695a4b3c2d1e0f9a8b7c6d5e4f3a2b1c0d9e8f7a6b5c4d",
      "size": 57688941,
      "kind": "extended"
    }
  }
}
```

约束：`sha256` 为小写 hex；`size` 为字节数；`kind` 仅扩展源出现；`partial` 恒出现；`updated_at` 为 UTC RFC3339；文件末尾无额外换行。

### 5.4 记录与重写规则

- **记录范围**：`files` 只为成功下载文件生成或更新条目；失败源不写入，热跳过不生成本次新条目。旧版文档“仅记录本次新下载文件”的意图是“只有实际成功下载才新增/更新条目”；当前实现会先载入既有清单，保留原有成功条目，再合并本次成功下载项后写回（见 §7.1）。
- 当 `downloaded == 0`（全部缓存命中或全部失败）时不重写 `manifest.json`；因此全热跳过时文件可能保持旧值或根本不存在。
- 清单序列化失败或写盘失败必须返回错误，不得吞掉；写入使用同目录临时文件 + 原子 `rename`，失败清理临时文件。
- `loadManifest` 遇到损坏 JSON 时告警并按空清单处理，随后所有源按不可信重下。
- `sources_metadata.json` 已废弃，不再生成也不再读取。

## 6. 端到端使用示例

[稳定契约]

### 6.1 准备与冷启动

1. 构建 CLI 并准备缓存目录：

```bash
go build -o .tmp/msp-dict ./cmd/msp-dict
mkdir -p .cache
```

2. 执行下载（基础源失败会返回 `1`，参数错误返回 `2`）：

```bash
.tmp/msp-dict download --cache .cache --retries 5
```

成功时标准输出打印 `词源下载完成。`；检查缓存文件、临时文件与清单：

```bash
ls .cache/*.part 2>/dev/null || true
ls .cache/rime-ice_base.txt .cache/manifest.json
```

### 6.2 查看与复核清单

```bash
python3 -m json.tool .cache/manifest.json | head -40
```

确认 `format` 为 `msp-dict-cache-manifest/1`、`partial` 符合本次结果、`files` 含 `rime-ice_base.txt` 且扩展源条目带 `"kind": "extended"`。

### 6.3 强制刷新与排障

```bash
.tmp/msp-dict download --cache .cache --force --timeout 120s
```

- 强制刷新绕过缓存命中并重算哈希；镜像失败会向 `stderr` 输出逐镜像告警。
- 若需让扩展源失败阻断流程，追加 `--strict-ext`；若只想排查第三方波动，保持默认降级。
- 中断下载后确认没有残留的 `.part` 文件：

```bash
find .cache -name '*.part' -print
```

## 7. 当前实现参考与验收矩阵

[当前实现]

### 7.1 Go 实现映射

| 主题 | 当前实现符号 / 位置 | 行为说明 |
|---|---|---|
| 源常量与镜像链 | `internal/pipeline/download.go`：`BaseFiles()`、`ExtendedSources()`、`MirrorURLs()`、`baseFiles`、`extendedSources` | 返回切片副本；31 个基础源 + 2 个扩展源；基础源 URL 形态决定镜像展开 |
| 主流程与并发 | `DownloadSources(ctx, opts)`、`sem := make(chan struct{}, opts.Concurrency)`、`sync.WaitGroup`、`results[i]` | 任务写入各自预分配结果槽；`wg.Wait()` 后主协程按原始顺序汇聚；不使用遇错取消的 `errgroup` |
| 告警互斥 | `warnf(...)`、`warnMu sync.Mutex`、`warnWriter` | 并发告警串行写出，防交错；测试可替换状态 |
| 大文件派发 | `largeFiles` map、`dispatchOrder(tasks)` | `ext-zhwiki.dict.yaml`、`rime-ice_tencent.txt`、`rime-ice_base.txt` 先派发，结果仍按原始下标写回 |
| 单源下载 | `fetchSource`、`downloadWithMirrors`、`downloadAtomic`、`resolveExtendedURL` | 缓存命中返回跳过结果；扩展源 API 在 fetch 内解析，热命中零网络请求 |
| HTTP 与缓存 | `newHTTPClient`、`cacheMatches`、`loadManifest`、`writeManifestAtomic` | 显式 Transport、SHA256 流式写盘、清单原子写与失败清理 |

当前并发汇聚实现细节：每个源在原始列表中的下标对应一个预分配结果槽；工作协程只写自己的槽，不共享写 `manifest.json` 或错误切片；主协程在等待全部任务后按原始顺序串行写入清单条目与错误汇总，因此汇聚前无需锁。测试通过 `DownloadOptions` 的 `testBaseFiles` / `testBaseChains` 注入离线夹具。

### 7.2 AC-D 验收矩阵

覆盖统计：**AC-D1 ~ AC-D13 全部满足**。下表测试定位均指向真实测试函数；未列测试函数的条目由源码/工作流静态核对。

| 编号 | 场景 | 核心断言 | 测试定位 |
|---|---|---|---|
| AC-D1 | 源枚举与 floating 声明 | 31 个基础源 + 2 个扩展源 = 33 源；不含 `rime-frost_composite.txt`；基础源 URL 指向 `main`/`master`；清单记录 `url`/`sha256`/`size`/`updated_at` | 静态核对：`BaseFiles()` / `ExtendedSources()`、`download.go`；`TestCacheSHA256HitTamperAndMissingRecord` 验证清单元数据 |
| AC-D2 | 三镜像顺序与逐镜像告警 | jsDelivr 主链 `cdn → fastly → raw`，raw 主链反向；每次镜像失败向 `stderr` 输出 URL 与原因 | `internal/pipeline/download_test.go#TestMirrorURLsTable`、`TestDownloadSourcesMirrorFallbackAndNoPart` |
| AC-D3 | 重试分类与 403/429 | 仅超时/连接错误/`5xx`/`429`/限流 `403` 重试；普通 `4xx` 不跨轮；扩展源 API 读取 `Retry-After` 并支持 Token | `TestDownloadRetryClassification`、`TestBackoffDelayRanges`、`TestResolveExtendedURLTokenAndRateLimit` |
| AC-D4 | 分项超时与响应体上限 | `Dial`/`TLS`/`ResponseHeader` 分项超时、`--timeout` 总超时、重定向 ≤5、响应体硬上限 128 MiB | `TestHTTPClientRedirectLimit`、`TestDownloadTimeoutRetries`、`TestDownloadMaxBytes` |
| AC-D5 | SHA256 缓存校验 | `Size > 0` 且哈希与清单一致才命中；缺失、为空、失配自动重下并告警；`--force` 强制重下 | `TestCacheSHA256HitTamperAndMissingRecord` |
| AC-D6 | 原子写盘与 `.part` 清理 | 同目录 `.part` + `rename`；空响应、写失败、超限均删除临时文件 | `TestEmptyResponseBodyRejectedAndPartRemoved`、`TestDownloadSourcesMirrorFallbackAndNoPart` |
| AC-D7 | 清单原子写与 partial | 清单临时文件 + `rename`；序列化/写盘错误必须返回；部分基础源失败仍写已成功条目并置 `partial: true` | `TestManifestPartialOnBaseFailure` |
| AC-D8 | 扩展源降级与 strict-ext | API 失败回退固定 tag 并告警；默认跳过，`--strict-ext` 返回错误 | `TestStrictExtVsNonStrictExt`、`TestResolveExtendedURLTokenAndRateLimit` |
| AC-D9 | 多源汇总与退出码 | 单源失败不中止，汇总全部失败后返回；退出码 `0`/`1`/`2` 与 §4.1 一致 | `TestManifestPartialOnBaseFailure`、`TestStrictExtVsNonStrictExt`、`cmd/msp-dict/pipeline_crawl_test.go#TestCLIDownloadAndCrawlOfflineBranches` |
| AC-D10 | 离线异常测试 | 用 `httptest.Server` 或可注入 `http.Client` 覆盖超时、`404`/`403`/`429`/`500`、空体、超大体、镜像回退、损坏缓存、`--force`、写盘中断 | `TestDownloadRetryClassification`、`TestDownloadTimeoutRetries`、`TestDownloadMaxBytes`、`TestEmptyResponseBodyRejectedAndPartRemoved`、`TestCacheSHA256HitTamperAndMissingRecord`、`TestManifestPartialOnBaseFailure`、`TestStrictExtVsNonStrictExt`、`TestResolveExtendedURLTokenAndRateLimit`、`TestDownloadSourcesMirrorFallbackAndNoPart` |
| AC-D11 | CI 与文档口径一致 | `monthly-build.yml` 传 `--retries 5`；本文与[构建五阶段](build.md) 的源数量、默认值与退出码一致 | 静态核对：`.github/workflows/monthly-build.yml`、本文与 `build.md` |
| AC-D12 | 进程内并发池与 Host 级软降级 | `--concurrency` 默认 `4`、`<=0` 退出 `2`、`1` 等价串行；结果槽按原始顺序汇聚且无数据竞争；告警互斥输出；按 Host 连续失败阈值 `2` 稳定重排三镜像链，任一 `2xx` 清零恢复；404/401/非限流 403 不计入；扩展源不参与重排 | `download_ac12_test.go#TestAC_D12_ConcurrencyDeterministicAggregation`、`TestAC_D12_ConcurrencyInvalid`、`TestAC_D12_HostDegradeSkipsSickMirror`、`TestAC_D12_404DoesNotDegrade`、`TestAC_D12_SuccessResetsDegrade`、`TestAC_D12_StreamingSHA256` |
| AC-D13 | 大文件优先调度、空闲超时与信号取消 | 派发时把 `ext-zhwiki.dict.yaml`、`rime-ice_tencent.txt`、`rime-ice_base.txt` 优先推入；结果的清单与错误汇总顺序确定；`--idle-timeout` 默认 `30s`、`<=0` 退出 `2`，成功读到字节即重置计时器，卡死即中止并清理 `.part`；慢速持续传输不受影响；`--timeout` 为总硬上限；信号取消在途请求、清理未完成 `.part`、不写不完整清单 | `download_ac13_test.go#TestAC_D13_IdleTimeoutSlowStream`、`TestAC_D13_IdleTimeoutStalledStream`、`TestAC_D13_IdleTimeoutApplied`、`TestAC_D13_ContextCancelCleansPart`、`TestAC_D13_LargeFilesDispatchedFirst` |
