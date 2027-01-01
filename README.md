<div align="center">

# msp-dict

[![Latest Release](https://img.shields.io/github/v/release/arbaleast/msp-dict?color=blue&label=Release)](https://github.com/arbaleast/msp-dict/releases/latest) [![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE) [![Docs](https://img.shields.io/badge/Docs-site-blue)](https://arbaleast.github.io/msp-dict/)

**微软拼音开源词库**：把公开中文词库整理成 Windows 10/11 微软拼音可直接导入的词库，提供三档与 V 码别名版。下载一个 `.dat` 文件、按几步导入即可使用，不需要安装任何工具，也不需要命令行。

面向只想安心打字的普通用户：词库每月自动构建发布，三档只是覆盖面不同，不是版本新旧。完整教程、排障与技术规格都在文档站，本页只保留快速理解、下载、选型与安装。

<!-- TAGLINE:START -->
<p><strong>225万+</strong> 条有效词条 · 三档可选 · 每月自动更新</p>
<!-- TAGLINE:END -->

[下载最新词库](https://github.com/arbaleast/msp-dict/releases/latest) · [文档站](https://arbaleast.github.io/msp-dict/) · [快速上手](https://arbaleast.github.io/msp-dict/docs/guide/quickstart/) · [反馈问题](https://github.com/arbaleast/msp-dict/issues/new/choose)

</div>

---

## 1. 下载词库

从 [GitHub Releases](https://github.com/arbaleast/msp-dict/releases/latest) 下载一个档位的 `.dat` 文件即可，每个版本附 `SHA256SUMS` 校验清单。词条数与体积是构建时的统计快照，会随上游词库和每月构建变化。请以对应 Release 的附件和构建摘要为准，不要把示例数字当作固定承诺。

首次使用建议先看[文档站首页](https://arbaleast.github.io/msp-dict/)的三档对比与 V 码别名版说明，再决定下载哪一个。

---

## 2. 版本选择

三档只是覆盖面不同，不是版本新旧。不知道选哪个，先选 Lite。

<!-- STATS:START -->
| 文件 | 词条数 | 大小 | 适用场景 |
|:---|---:|---:|:---|
| **msp_lite.dat** | 199,580 | ~9 MB | 系统自带微软拼音（旧版设置页，≤20 万条） |
| msp_standard.dat | 791,795 | ~40 MB | 商店新版中文输入法 App（含单字） |
| msp_full.dat | 2,251,775 | ~118 MB | 商店新版 App / 全量存档、转其他输入法 |
<!-- STATS:END -->

旧版系统设置页会把全部短语一次性展开成列表，条目越多越容易转圈；新版“中文输入法”App 不做这种全量物化，可以直接用更大的档位。

> [!WARNING]
> 不要在传统设置页导入 Full：该页面会把全部词条一次性展开，可能长时间无响应。大档位留给商店新版 App，旧版设置页只用 Lite。

---

## 3. 快速安装（三步）

1. **下载**：从 [Releases](https://github.com/arbaleast/msp-dict/releases/latest) 取一个档位的 `.dat`。可选：用附件里的 `SHA256SUMS` 核对完整性，需要命令行。
2. **导入**：导入会覆盖现有自定义短语，操作前先备份。然后进入微软拼音“词库和自学习 → 添加或编辑自定义短语 → 导入”。不要点“导入自学习词汇”，两者格式不同，导入后会报“文件格式错误或文件已损坏”。
3. **确认生效**：打开记事本，切换到微软拼音，先关掉云计算候选。盲打 `guipaiqigongbo` 应出“龟派气功波”，`kaiduohaizeituan` 应出“凯多海贼团”。这两个词三档共有。如果怀疑导入未生效，可改用独立 Canary 验证词库排查，见[校验与 Canary](https://arbaleast.github.io/msp-dict/docs/dev/validate/)。

完整步骤与常见问题见[快速上手](https://arbaleast.github.io/msp-dict/docs/guide/quickstart/)。导入报错、设置页转圈或想撤掉词库，见[导入异常与卡死恢复](https://arbaleast.github.io/msp-dict/docs/guide/recovery/)。哈希校验命令与逐条排障都在这两页，本页不再重复。

---

## 4. 进阶功能

### 4.1 V 码别名版

随三档一起发布的 `msp_*-valias.dat` 为 `ju/qu/xu/yu` 这类实际读 ü 的编码派生 `jv/qv/xv/yv` 写法，方便按“用 v 代 ü”的习惯输入。`lv/nv` 本来就是 v 写法，不再重复派生。

V 码别名版不做首字母简拼，也不会把词库变成“`zg` = 中国”这类缩写。它只在原本就是 `ju/qu/xu/yu` 的词条上派生 v 编码。派生码位、去重与配额规则见[格式规格 §3.5](https://arbaleast.github.io/msp-dict/docs/dev/format/#35-可选-v-别名展开v-alias-默认关闭)。别名版是随 Release 发布的可选变体，选档口径与主档相同。

### 4.2 个人词库定制

用 `msp-dict patch` 把自己的高频词置顶，按黑名单剔除噪音词条。它不修改官方 `.dat`，也不需要重新构建。步骤见[个人词库定制指南](https://arbaleast.github.io/msp-dict/docs/guide/custom-patch/)。

---

## 5. 数据来源与许可证

词库由以下公开来源整理合并而成，版权归各原作者所有。

| 来源 | 主要内容 |
|:---|:---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | 基础词库与美食、成语、医药、计算机、地名、姓名等领域词库 |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | 基础词库与扩展词表 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | 萌娘百科词条（ACG / 二次元） |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | 中文维基百科实体与专有名词 |

这些是流水线自动下载并启用的上游；搜狗细胞词库不是自动上游，只有用户自行放入 `.cache/scel/` 时才会被合并阶段读取。

工具代码采用 [MIT 协议](LICENSE)。上游词库各自遵循[原作者的协议与再分发条件](https://arbaleast.github.io/msp-dict/docs/dev/download/#34-许可证与再分发说明)。本项目只做形态转换、清洗与排序，不改变归属。源清单、镜像回退与合并口径见[词源下载规格](https://arbaleast.github.io/msp-dict/docs/dev/download/)与[合并与排序](https://arbaleast.github.io/msp-dict/docs/dev/merge/)。

---

## 6. 开发者入口

想改代码、自己构建词库或跑校验的维护者，从文档站进入，本页不复述实现细节。

- [开发与构建指南](https://arbaleast.github.io/msp-dict/docs/dev/development/)：目录结构、编译与本地跑通。
- [构建流水线与规范](https://arbaleast.github.io/msp-dict/docs/dev/build/)：五阶段流水线、硬规格与文档写作规范。
- [架构决策与评估](https://arbaleast.github.io/msp-dict/docs/dev/decisions/)：ADR-001～007 记录 CI、文档站、词库构建与文档工程的关键决策。其中 ADR-001～004 已接受，ADR-005～007 为提案。页面另含 B2 词频对齐评估。
- [贡献与问题反馈](https://github.com/arbaleast/msp-dict/issues)：提交 Issue、查看构建状态。

---

<!-- BUILD_DATE: 2027-01-01 -->
