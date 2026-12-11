<div align="center">

# msp-dict

[![Monthly Build](https://github.com/arbaleast/msp-dict/actions/workflows/biweekly-build.yml/badge.svg)](https://github.com/arbaleast/msp-dict/actions/workflows/biweekly-build.yml) [![Latest Release](https://img.shields.io/github/v/release/arbaleast/msp-dict?color=blue&label=Release)](https://github.com/arbaleast/msp-dict/releases/latest) [![词条数](https://img.shields.io/badge/词条-223万+-blue)](https://github.com/arbaleast/msp-dict/releases) [![Issues](https://img.shields.io/github/issues/arbaleast/msp-dict?color=green)](https://github.com/arbaleast/msp-dict/issues)

**微软拼音增强词库**：融合白霜拼音、雾凇拼音、中文维基百科与萌娘百科，写成 Windows 10/11 微软拼音「用户自定义短语」可直接导入的 `mschxudp` 词库，下载即用、不用装 Python。

<!-- TAGLINE:START -->
<p><strong>223万+</strong> 条有效词条 · 三档可选 · 每月自动更新</p>
<!-- TAGLINE:END -->

📥 [下载最新词库](https://github.com/arbaleast/msp-dict/releases/latest) · [快速开始](#快速开始) · [卡死恢复](https://arbaleast.github.io/msp-dict/docs/guide/recovery/) · [开发文档](https://arbaleast.github.io/msp-dict/docs/dev/development/) · [反馈问题](https://github.com/arbaleast/msp-dict/issues/new/choose)

</div>

---

## 版本选择

三档按覆盖面与体积区分。系统自带「微软拼音」的旧版设置页会把全部短语一次性做成 UI 列表，条数越多越容易转圈，用 `msp_lite.dat`；微软商店新版「中文输入法」App 不做全量物化，可直接用大档。

<!-- STATS:START -->
| 文件 | 词条数 | 大小 | 适用场景 |
|:---|---:|---:|:---|
| **msp_lite.dat** | 199,580 | ~9 MB | 系统自带微软拼音（旧版设置页，≤20 万条） |
| msp_standard.dat | 791,797 | ~40 MB | 商店新版中文输入法 App（含单字） |
| msp_full.dat | 2,236,386 | ~117 MB | 商店新版 App / 全量存档、转其他输入法 |
<!-- STATS:END -->

三档各有随 Release 发布的 `*-valias.dat` 双轨变体（`jv/qv/xv/yv` 别名编码，已转正），选档口径与上表相同，只在需要这类别名匹配时选用；规则见[格式规格](https://arbaleast.github.io/msp-dict/docs/specs/format/)。

---

## 快速开始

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

---

## 数据来源

| 来源 | 提供什么 |
|---|---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | 基础词库与 20 多个领域词库（美食、成语、医药、计算机、地名、姓名等） |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | 基础词库 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | 萌娘百科词条（ACG / 二次元） |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | 中文维基百科实体与专有名词 |
| 搜狗输入法细胞词库 | 网络新词与计算机、医药、财经等垂直领域词库（`.scel`），需自行放入 `.cache/scel/` |

技术栈为纯 Go 1.26 标准库（零外部依赖、单二进制分发）。合并与去重细节见[构建与清洗规格](https://arbaleast.github.io/msp-dict/docs/specs/merge/)。

---

## 本地构建与开发

面向想自己构建、改词库或跑校验的开发者；只想用词库的话到上一节即可。

```bash
go build -o msp-dict ./cmd/msp-dict          # 编译 CLI
msp-dict download --retries 5                # 下载源词库到 .cache/
msp-dict merge                               # 合并清洗 -> .tmp/msp_full.txt
msp-dict build-releases                      # 生成三档 .dat -> .tmp/dist/
msp-dict validate .tmp/dist/msp_lite.dat     # 校验产物
```

全部子命令（导入导出、爬虫、Canary 探针、diff、patch 等）与参数说明见[开发与构建指南](https://arbaleast.github.io/msp-dict/docs/dev/development/)和[Canary 探针测试](https://arbaleast.github.io/msp-dict/docs/dev/canary-testing/)。提交 PR 前运行 `bash scripts/verify.sh` 确认门禁全绿。

---

## 开源协议与致谢

代码为 MIT（见 [LICENSE](LICENSE)）；词库内容版权归各上游所有，按各自协议分发，本项目只做形态转换（`mschxudp`）与清洗排序，不改变归属。感谢 [Rime](https://github.com/rime)、[Rime-Frost](https://github.com/gaboolic/rime-frost)、[Rime-Ice](https://github.com/iDvel/rime-ice)、[mw2fcitx](https://github.com/outloudvi/mw2fcitx)、[fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) 与 [imewlconverter](https://github.com/studyzy/imewlconverter)。

<!-- BUILD_DATE: 2026-12-11 -->
