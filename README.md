<div align="center">

# msp-dict

[![Monthly Build](https://github.com/arbaleast/msp-dict/actions/workflows/monthly-build.yml/badge.svg)](https://github.com/arbaleast/msp-dict/actions/workflows/monthly-build.yml) [![Latest Release](https://img.shields.io/github/v/release/arbaleast/msp-dict?color=blue&label=Release)](https://github.com/arbaleast/msp-dict/releases/latest) [![Issues](https://img.shields.io/github/issues/arbaleast/msp-dict?color=green)](https://github.com/arbaleast/msp-dict/issues)

**微软拼音开源词库**：把公开词库清洗成 Windows 10/11 微软拼音「用户自定义短语」可直接导入的 `mschxudp` 词库。全程 Go 标准库、零运行时机器学习依赖，相同输入逐字节可复现。

<!-- TAGLINE:START -->
<p><strong>三档可选</strong> · V 码别名版 · 下载即导入</p>
<!-- TAGLINE:END -->

📥 [下载最新词库](https://github.com/arbaleast/msp-dict/releases/latest) · [快速上手](https://arbaleast.github.io/msp-dict/docs/guide/quickstart/) · [卡死恢复](https://arbaleast.github.io/msp-dict/docs/guide/recovery/) · [开发与技术](https://arbaleast.github.io/msp-dict/docs/dev/) · [反馈问题](https://github.com/arbaleast/msp-dict/issues/new/choose)

</div>

---

## 三秒分流

| 你是谁 | 直接去看 |
|:---|:---|
| Windows 用户，只想下载、导入、确认生效 | [快速上手](https://arbaleast.github.io/msp-dict/docs/guide/quickstart/) · [卡死恢复](https://arbaleast.github.io/msp-dict/docs/guide/recovery/) |
| Windows 用户，想把自己的高频词叠加到官方词库 | [个人词库定制](https://arbaleast.github.io/msp-dict/docs/guide/custom-patch/)（`msp-dict patch`） |
| 开发者，想改构建、跑校验或理解规格 | [开发指南](https://arbaleast.github.io/msp-dict/docs/dev/development/) · [构建五阶段](https://arbaleast.github.io/msp-dict/docs/dev/build/) · [架构决策记录](https://arbaleast.github.io/msp-dict/docs/dev/decisions/) |

选档口径以本页[版本选择](#版本选择)为准；文档站只写稳定契约，不写易变数字。

---

## Windows 用户：下载与导入

从 [Releases](https://github.com/arbaleast/msp-dict/releases/latest) 下载对应档位的 `.dat` 即可，不用安装任何运行时。词条数与体积随每月构建变化，以 Release 附件为准，本页只给稳定口径。

### 版本选择

三档按覆盖面与体积区分。系统自带「微软拼音」的旧版设置页会把全部短语一次性做成 UI 列表，条数越多越容易转圈，用 `lite`；微软商店新版「中文输入法」App 不做全量物化，可直接用大档。

<!-- STATS:START -->
| 档位 | 定位 | 适用场景 |
|:---|:---|:---|
| **`lite`**（`msp_lite.dat`） | 核心主力档 | 系统自带微软拼音旧版设置页 |
| `standard`（`msp_standard.dat`） | 全能进阶档，覆盖更广（含单字） | 商店新版中文输入法 App |
| `full`（`msp_full.dat`） | 全量档 | 全量存档、转其他输入法 |
<!-- STATS:END -->

三档各有随 Release 发布的 V 码别名版（`msp_*-valias.dat`）：把词里 `ju/qu/xu/yu` 的编码派生一份 `jv/qv/xv/yv` 写法，兼容用 `v` 代 `ü` 的输入习惯；这不是首字母简拼，选档口径与上表相同，仅在需要这类 `v` 编码时选用。规则见[格式规格](https://arbaleast.github.io/msp-dict/docs/dev/format/)。

### 快速开始

不用写代码，下载后导入即可。

> [!WARNING]
> 别点 **「导入自学习词汇」**——那个按钮要的是另一种格式（`ChsPinyinUDL`，文件头 `55AA8881`），选本项目的 `.dat` 必然报「文件格式错误或文件已损坏」。必须走 **「添加或编辑自定义短语」** 弹窗里的 **导入**。

1. 从 [Releases](https://github.com/arbaleast/msp-dict/releases/latest) 下载一个 `.dat`（档位怎么选见[版本选择](#版本选择)）。
2. 按你的输入法路径导入：**Windows 11** 设置 → 时间和语言 → 语言和区域 → 中文(简体，中国) `…` → 语言选项 → 微软拼音 `…` → 键盘选项 → 词库和自学习 → **添加或编辑自定义短语** → **导入**；**Windows 10** 设置 → 时间和语言 → 语言 → 中文(简体) 选项 → 微软拼音 选项 → 词库和自学习 → **添加或编辑自定义短语** → **导入**；**商店新版「中文输入法」App** 在 App 内设置里找到「自定义短语 / 词库」入口导入（认准**自定义短语**，不是「自学习词汇」）。
3. 打开记事本输入 `chuyinweilai`，候选里出现「初音未来」即说明词库已生效。

<details>
<summary>校验文件哈希 / 导入异常排查</summary>

用 Windows 自带的 `certutil` 核对完整性，在文件所在目录打开命令提示符：

```bat
certutil -hashfile msp_lite.dat SHA256
```

把输出的哈希与 Releases 附件 `SHA256SUMS` 中对应行比对，一致即文件未损坏。若设置页转圈或卡死，见[卡死恢复流程](https://arbaleast.github.io/msp-dict/docs/guide/recovery/)；导入报错的其他根因见[导入失败诊断](https://arbaleast.github.io/msp-dict/docs/archive/issue3-diagnosis/)。

</details>

### 个人词库叠加

想把自己的高频词置顶、按黑名单剔除噪音词条？用 `msp-dict patch` 在官方词库之上叠加个人词表，步骤见[个人词库定制](https://arbaleast.github.io/msp-dict/docs/guide/custom-patch/)。

---

## 开发者：构建与校验

面向想自己构建、改词库或跑校验的开发者；只想用词库的话到[下载与导入](#windows-用户下载与导入)即可。

底线口径与架构决策（纯 Go 零运行时 ML、相同输入产物逐字节确定性、实验排序须过 Canary 门槛）见[架构决策记录](https://arbaleast.github.io/msp-dict/docs/dev/decisions/)（ADR-005~007）；流水线与命令细节见[开发指南](https://arbaleast.github.io/msp-dict/docs/dev/development/)与[构建五阶段](https://arbaleast.github.io/msp-dict/docs/dev/build/)，本页不复述。

```bash
go build -o msp-dict ./cmd/msp-dict          # 编译 CLI
msp-dict download                            # 下载源词库到 .cache/
msp-dict merge                               # 合并清洗 -> .tmp/msp_full.txt
msp-dict build-releases                      # 生成三档 .dat -> .tmp/dist/
msp-dict validate .tmp/dist/msp_lite.dat     # 校验产物
```

校验与门禁：`validate` 的退出码契约、Canary 四维与排序量化指标、`canary-eval` 评测口径见[校验与 Canary](https://arbaleast.github.io/msp-dict/docs/dev/validate/)；`diff` 语义回归见[diff 规格](https://arbaleast.github.io/msp-dict/docs/dev/diff/)。提交 PR 前运行 `bash scripts/verify.sh` 确认门禁全绿。

---

## 数据来源

| 来源 | 提供什么 |
|:---|:---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | 基础词库与多个领域词库（美食、成语、医药、计算机、地名、姓名等） |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | 基础词库 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | 萌娘百科词条（ACG / 二次元） |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | 中文维基百科实体与专有名词 |
| 搜狗输入法细胞词库 | 网络新词与计算机、医药、财经等垂直领域词库（`.scel`），需自行放入 `.cache/scel/` |

合并、去重与词频口径见[构建与清洗规格](https://arbaleast.github.io/msp-dict/docs/dev/merge/)。

---

## 开源协议与致谢

代码为 MIT（见 [LICENSE](LICENSE)）；词库内容版权归各上游所有，按各自协议分发，本项目只做形态转换（`mschxudp`）与清洗排序，不改变归属。感谢 [Rime](https://github.com/rime)、[Rime-Frost](https://github.com/gaboolic/rime-frost)、[Rime-Ice](https://github.com/iDvel/rime-ice)、[mw2fcitx](https://github.com/outloudvi/mw2fcitx)、[fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) 与 [imewlconverter](https://github.com/studyzy/imewlconverter)。

<!-- BUILD_DATE: 由 CI 每次构建回写，README 不保留易变数字 -->
