---
title: msp-dict
description: 微软拼音扩展词库：公开中文词库整理成 Lite / Standard / Full 三档与 V 码别名版，Windows 10/11 下载即用
---

msp-dict 把公开中文词库整理成 Windows 10/11 微软拼音可直接导入的词库，提供三档与 V 码别名版，下载后按几步导入即可使用。普通用户先看下面的选档、三步上手与词库来源；想叠加个人词库或自己构建校验的维护者，直接看文末的下沉区。

## 三档怎么看

三档只是覆盖面不同，不是版本新旧。不知道选哪个，先选 Lite。

| 档位 | 定位 | 用在哪 |
|---|---|---|
| Lite | 精简稳妥 | 系统自带微软拼音的旧版设置页，日常打字最稳 |
| Standard | 覆盖更广（含单字） | 微软商店新版「中文输入法」App |
| Full | 尽可能完整收录 | 全量使用、存档或转成其他输入法 |

> [!WARNING]
> 不要在传统设置页导入 Full：该页面会把全部词条一次性展开成列表，容易长时间无响应。大档位留给商店新版 App，旧版设置页只用 Lite。

更细的档位判断与体积口径见[快速上手](/docs/guide/quickstart/)。

## 普通拼音与 V 码别名版

随三档一起发布的还有 V 码别名版（`msp_*-valias.dat`）。它解决的是一个具体习惯：标准拼音里 `ju/qu/xu/yu` 的 `u` 实际读 ü，有些人习惯用 `v` 代 ü，别名版就把这些编码再派生一份 `jv/qv/xv/yv` 的写法，方便按 v 习惯打出来。

规则来自源码与[格式规格 §3.5](/docs/dev/format/#35-可选-v-别名展开v-alias-默认关闭)：

- 单趟全替换 `ju→jv`、`qu→qv`、`xu→xv`、`yu→yv`，派生码位含 `jve/jvan/jvn` 等共 16 个。
- `lv/nv` 不派生：n、l 后的 ü 上游本来就写成 v，已经是正确的 v 写法；`jv` 这类已是 v 的写法也不会重复生成。
- 别名不是首字母简拼——不会把词库变成「`zg` = 中国」这类缩写，只在原本就是 `ju/qu/xu/yu` 的词条上派生 v 写法。
- 别名版默认关闭，是随 Release 发布的可选变体；选档口径与主档相同，只在需要按 v 习惯匹配时才选它。

六个 `.dat` 的对应关系如下，主档与别名版同批同源。

| 主档 | V 码别名版 |
|---|---|
| `msp_lite.dat` | `msp_lite-valias.dat` |
| `msp_standard.dat` | `msp_standard-valias.dat` |
| `msp_full.dat` | `msp_full-valias.dat` |

## 三步开始使用

不用装工具、不用敲命令，全程用 Windows 设置即可。

1. **下载**：从 [Releases](https://github.com/arbaleast/msp-dict/releases/latest) 取一个档位的 `.dat`，用附件里的 `SHA256SUMS` 核对完整性。
2. **导入**：先备份现有自定义短语，再走「添加或编辑自定义短语 → 导入」。别点「导入自学习词汇」——那是另一种格式，会报「文件格式错误或已损坏」。导入会覆盖现有短语，步骤见[快速上手](/docs/guide/quickstart/)。
3. **确认生效**：打开记事本切到微软拼音，盲打 `cikutanzhen` 应出「词库探针已生效」、盲打 `zuiweitan` 应出「词库尾部已生效」。这两条是官方 Canary 探针，写在独立的验证词库里，正式三档不含探针；导出回环与四维判读见[校验与 Canary 操作手册](/docs/dev/validate/#7-操作手册与排障)。

导入时界面短暂无响应是正常的；若设置页卡死或想撤掉词库，按[故障恢复](/docs/guide/recovery/)处理。

## 词库来源

词库由下列公开来源整理合并而成，版权与许可证归各原作者所有，本项目只做形态转换、清洗与排序。

| 来源 | 提供什么 |
|---|---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | 基础词库与多个领域词库（美食、成语、医药、计算机、地名、姓名等） |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | 基础词库与扩展词表 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | 萌娘百科词条（ACG / 二次元） |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | 中文维基百科实体与专有名词 |

这些是流水线自动下载并启用的上游；搜狗细胞词库不是自动上游，只有用户自行放入 `.cache/scel/` 时才会被合并阶段读取。源清单与合并口径见[词源下载](/docs/dev/download/)与[合并与排序](/docs/dev/merge/)。工具代码为 MIT（见仓库 [LICENSE](https://github.com/arbaleast/msp-dict/blob/main/LICENSE)），词库内容按各自上游协议分发；致谢名单见[项目主页](https://github.com/arbaleast/msp-dict#开源协议与致谢)。

## 不只是下载词库

### 个人词库定制

想把自己的高频词置顶、按黑名单剔除噪音词条，用 `msp-dict patch` 在官方词库之上叠加个人词表，步骤见[个人词库定制](/docs/guide/custom-patch/)。

### 开发与构建

面向想自己构建、改词库或跑校验的维护者。底线口径统一收口在文档站，不在首页复述实现细节：

- 纯 Go 标准库、零运行时机器学习依赖、相同输入产物逐字节确定性，见[架构决策记录](/docs/dev/decisions/)（ADR-005~007）。
- 下载、合并、构建、校验、发布五阶段流水线与命令，见[开发指南](/docs/dev/development/)与[构建五阶段](/docs/dev/build/)。
- 校验退出码、Canary 四维与排序评测、`diff` 回归门禁，见[校验与 Canary](/docs/dev/validate/)与[diff 语义对比](/docs/dev/diff/)。

> [!NOTE]
> 只想用词库的话，[快速上手](/docs/guide/quickstart/)三步即可，无需进入上面任何开发入口。
