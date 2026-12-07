<a id="readme-top"></a>

[![Monthly Build](https://github.com/arbaleast/msp-dict/actions/workflows/biweekly-build.yml/badge.svg)](https://github.com/arbaleast/msp-dict/actions/workflows/biweekly-build.yml)
[![Latest Release](https://img.shields.io/github/v/release/arbaleast/msp-dict?color=blue&label=Release)](https://github.com/arbaleast/msp-dict/releases/latest)
[![词条数](https://img.shields.io/badge/词条-223万+-blue)](https://github.com/arbaleast/msp-dict/releases)
[![Issues](https://img.shields.io/github/issues/arbaleast/msp-dict?color=green)](https://github.com/arbaleast/msp-dict/issues)

<div align="center">

# msp-dict

**微软拼音增强词库**

融合白霜拼音（Rime-Frost）、雾凇拼音（Rime-Ice）、中文维基百科与萌娘百科的
Windows 10/11 中文输入法 `mschxudp` 词库。

<!-- TAGLINE:START -->
<p><strong>223万+</strong> 条有效词条 · 三档可选 · 每月自动更新</p>
<!-- TAGLINE:END -->

<p>📥 <a href="https://github.com/arbaleast/msp-dict/releases/latest"><strong>下载最新词库</strong></a></p>

支持**系统自带「微软拼音」**与**微软商店新版「中文输入法」App**，档位怎么选见[版本选择](#版本选择)。

[快速开始](#快速开始) · [报告 Bug](https://github.com/arbaleast/msp-dict/issues/new?template=bug_report.yml) · [数据源问题](https://github.com/arbaleast/msp-dict/issues/new?template=data_source.yml) · [提出建议](https://github.com/arbaleast/msp-dict/issues/new?template=feature_request.yml)

</div>

---

<details>
<summary>目录</summary>
<ol>

<li><a href="#关于项目">关于项目</a></li>
<li><a href="#快速开始">快速开始</a>
  <ol>
  <li><a href="#版本选择">版本选择</a></li>
  <li><a href="#导入步骤">导入步骤</a></li>
  </ol>
</li>
<li><a href="#命令行清理与重置">命令行清理与重置</a></li>
<li><a href="#本地构建与用法">本地构建与用法</a>
  <ol>
  <li><a href="#环境安装">环境安装</a></li>
  <li><a href="#数据来源与技术栈">数据来源与技术栈</a></li>
  <li><a href="#命令行校验工具">命令行校验工具</a></li>
  <li><a href="#完整构建流水线">完整构建流水线</a></li>
  <li><a href="#导入导出与采集">导入、导出与采集</a></li>
  <li><a href="#canary-探针">Canary 探针</a></li>
  </ol>
</li>
<li><a href="#参与贡献">参与贡献</a></li>
<li><a href="#开源协议">开源协议</a></li>
<li><a href="#致谢">致谢</a></li>

</ol>
</details>

---

## 关于项目

Windows 自带的微软拼音打不出新词、流行语、专业名词和 ACG 角色名。
本项目把多个公开词库合并、清洗后，写成「用户定义的短语」能直接导入的
`mschxudp` 二进制文件，导入后即可正常打出这些词。

产物按覆盖面分三档。选档主要看客户端：系统自带「微软拼音」的旧版设置页会把全部短语
一次性做成 UI 列表，条数越多越容易转圈，用 `msp_lite.dat`；微软商店新版「中文输入法」
App 的设置页不做全量物化，2026-12-07 实测导入 223 万条后仍可正常加载（客户端版本号
未记录），可直接用 `msp_standard.dat` / `msp_full.dat`。

详细取舍见[版本选择](#版本选择)。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

## 快速开始

**不用写代码，也不用装 Python，下载即用。**

1. 打开 [Releases 页面](https://github.com/arbaleast/msp-dict/releases/latest)，按下面的版本选择下载一个 `.dat`
2. 按[导入步骤](#导入步骤)导入你正在用的输入法
3. 打开记事本打 `cikutanzhen`，候选里出现「词库探针已生效」即说明词库已生效；
   再打 `zuiweitan` 出现「词库尾部已生效」，说明尾部没有被截断

> [!NOTE]
> 发布产物**默认内置**这两条诊断探针（见 [Canary 探针](#canary-探针)），它们只用于确认导入成功。
> 本地想要不带探针的纯净词库，构建时加 `--no-canary`。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

### 版本选择

三档按覆盖面和体积区分；系统自带版建议先试 `msp_lite.dat`，商店新版可直接选大档。

<!-- STATS:START -->
| 文件 | 词条数 | 大小 | 适用场景 |
|:---|---:|---:|:---|
| **msp_lite.dat** | 199,580 | ~9 MB | 核心主力档，旧版设置页可用（≤20 万条） |
| msp_standard.dat | 793,872 | ~41 MB | 扩充档，含单字，适合新版 App |
| msp_full.dat | 2,238,292 | ~118 MB | 全量归档，仅供存档 / 转其他输入法 |

> `msp_win10.dat`（199,580 条，~9 MB）是 `msp_lite.dat` 的字节副本，仅为兼容旧下载链接。
<!-- STATS:END -->

按客户端选：

| 你在用哪个输入法 | 推荐档位 | 原因 |
|---|---|---|
| 系统自带「微软拼音」（Windows 10/11 设置里那个） | `msp_lite.dat` | 旧版设置页全量物化短语列表，20 万条以内基本不卡 |
| 微软商店新版「中文输入法」App | `msp_standard.dat` 或 `msp_full.dat` | 设置页不做全量物化，223 万条实测可加载 |

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

### 导入步骤

> [!WARNING]
> 别点 **「导入自学习词汇」**。那个按钮要的是另一种格式（`ChsPinyinUDL`，文件头 `55AA8881`），
> 选本项目的 `.dat` 必然报「文件格式错误或文件已损坏」。
> 必须用 **「添加或编辑自定义短语」** 弹窗里的 **导入**。

#### 系统自带「微软拼音」

**Windows 11**

设置 → 时间和语言 → 语言和区域 → 中文(简体，中国) `…` → 语言选项 → 微软拼音 `…`
→ 键盘选项 → 词库和自学习 → **添加或编辑自定义短语** → **导入**

**Windows 10**

设置 → 时间和语言 → 语言 → 中文(简体) 选项 → 微软拼音 选项 → 词库和自学习
→ **添加或编辑自定义短语** → **导入**

选 `msp_lite.dat`（原因见[版本选择](#版本选择)）。

#### 微软商店新版「中文输入法」App

在 App 内的设置里找到「自定义短语 / 词库」入口，选择导入并选中下载的 `.dat`。
菜单名各版本略有差异，认准 **自定义短语**（不是「自学习词汇」）。

这一版不做全量物化，`msp_standard.dat` / `msp_full.dat` 可直接用。

<details>
<summary>下载后想核对文件完整性？</summary>

用 Windows 自带的 `certutil`，不需要装任何工具。在文件所在目录打开命令提示符：

```bat
certutil -hashfile msp_lite.dat SHA256
```

把输出的哈希与 Releases 页面附件 `SHA256SUMS` 里对应行比对，一致即文件未被改坏。

</details>

导入失败的其他排查见 [导入失败诊断](docs/ISSUE3_DIAGNOSIS.md)。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

## 命令行清理与重置

> [!IMPORTANT]
> 只用于**旧版系统设置页**打不开的情况，新版「中文输入法」App 不需要。
> 命令会**清空全部自定义短语**（本项目导入的词库 + 你手动加的），**先备份再执行**。
> 必须以**管理员 CMD** 执行：下面的 `REM` 注释在 PowerShell 里会报错。

```bat
REM 管理员 CMD；先备份，再删词库
mkdir "%USERPROFILE%\Desktop\msp-backup"
xcopy "%APPDATA%\Microsoft\InputMethod\Chs" "%USERPROFILE%\Desktop\msp-backup\Chs-roaming" /E /I /H
xcopy "%LOCALAPPDATA%\Microsoft\InputMethod\Chs" "%USERPROFILE%\Desktop\msp-backup\Chs" /E /I /H
taskkill /F /IM SystemSettings.exe
taskkill /F /IM TextInputHost.exe
taskkill /F /IM ctfmon.exe
del "%APPDATA%\Microsoft\InputMethod\Chs\ChsPinyinEUDPv1.lex"
REM 注销重登后再导入 msp_lite.dat
```

只删 `Chs` 目录里的词库文件，**不要删除整个 `InputMethod` 目录**。逐文件处理表、回滚方法、
自学习数据的影响见 [卡死恢复流程](docs/RECOVERY.md)。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

## 本地构建与用法

以下内容面向想自己构建、改词库或跑校验的开发者；只想用词库的话看到上一节就够了。

### 环境安装

```bash
git clone https://github.com/arbaleast/msp-dict.git
cd msp-dict

pip install -e ".[test]"        # 测试与核心命令行
pip install -e ".[crawler]"     # 额外装 pypinyin / python-dotenv，用于爬虫采集
```

### 数据来源与技术栈

| 来源 | 提供什么 |
|---|---|
| [Rime-Frost（白霜拼音）](https://github.com/gaboolic/rime-frost) | 基础词库 + 20 多个领域词库（美食、成语、医药、计算机、地名、姓名等） |
| [Rime-Ice（雾凇拼音）](https://github.com/iDvel/rime-ice) | 基础词库 |
| [mw2fcitx](https://github.com/outloudvi/mw2fcitx) | 萌娘百科词条（ACG / 二次元） |
| [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) | 中文维基百科实体与专有名词 |
| 搜狗输入法细胞词库 | 网络流行新词、计算机、医药、财经等垂直领域词库（`.scel`） |

技术栈：Python 3.9+ 标准库为核心，`requests` 为唯一基础依赖。

搜狗 `.scel` 不在版本库里，需要自己准备：把下载到的 `.scel` 放进 `.cache/scel/`，
`scripts/merge.py` 会自动把它当作扩展源读取（只取纯中文、2~6 字的词条，并按档位配额截断）。
`crawler/scel_downloader.py` 里有一个下载器示例，但它的入口是硬编码演示分类，
会往当前目录写 `scel_files/`，正式使用请按需改路径或自行下载。

### 命令行校验工具

两个面向使用者的子命令（另有 `parse` / `export` / `import` / `build` 等，见 `python -m src.cli --help`）：

| 工具 | 作用 |
|---|---|
| `python -m src.cli validate <file.dat>` | 校验词库二进制结构与词条内容是否符合微软拼音要求；退出码 `0` 通过、`2` 格式错误、`3` 文件损坏、`4` 内容违规 |
| `python -m src.cli check-canary <file.dat> --manifest <file.json>` | 核对探针词库与 manifest 是否一致，分结构、探针、清单、实机四维输出 |

### 完整构建流水线

```bash
python scripts/download_frost.py --retries 5     # 下载源词库到 .cache/（约 140MB，不入库）
python scripts/merge.py                          # 合并清洗 -> .tmp/msp_full.txt
python scripts/build_releases.py                 # 生成三档 .dat 到 .tmp/dist/ 与 build_summary.json
python -m src.cli validate .tmp/dist/msp_lite.dat   # 校验产物
```

脚本的完整参数说明见 [开发与构建指南](docs/DEVELOPMENT.md)。

### 导入、导出与采集

文本词库为 TSV，**拼音是必填项**，缺失或非法的拼音会被拦截并计入 `errors`：

```bash
python -m src.cli import msp_lite.dat words.txt   # words.txt: 词条<TAB>拼音<TAB>词频
python -m src.cli export msp_lite.dat -f csv -o words.csv
```

采集（可选）：`update` 会改写目标 DAT，且目标必须已存在，先复制一份再跑。

```bash
cp .tmp/dist/msp_lite.dat .tmp/my_words.dat
python -m crawler.cli update --all --mspinyin .tmp/my_words.dat
```

补不出拼音的词写入 `unresolved.txt`，**空拼音不会进入词库**。数据源、依赖与去重细节见
[开发与构建指南](docs/DEVELOPMENT.md#爬虫)。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

### Canary 探针

三档正式产物**默认内置**两条诊断探针（`cikutanzhen` →「词库探针已生效」、
`zuiweitan` →「词库尾部已生效」），并随包生成 `msp_<profile>.json` manifest，
用来确认 Windows 到底有没有加载成功、尾部有没有被截断：

```bash
python scripts/build_releases.py --input .tmp/msp_full.txt
python -m src.cli check-canary .tmp/dist/msp_lite.dat --manifest .tmp/dist/msp_lite.json
```

只需要纯净词库时加 `--no-canary`；旧的独立 `*_canary.dat` 仍可由 `--with-canary` 产出。

探针原理、四维输出与实机闭环步骤见 [Canary 探针测试](docs/CANARY_TESTING.md)。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

## 参与贡献

1. Fork 本仓库并创建分支（`git checkout -b feature/xxx`）
2. 安装开发环境：`pip install -e ".[test]"`
3. 提交前跑一遍测试：`python -m pytest tests -q`
4. 提交 Pull Request，说明改动动机与验证方式

改动 `.dat` 二进制格式或候选序号语义时，请在 PR 里写清「旧行为 → 新行为」及原因。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

## 开源协议

- **代码**：MIT，全文见 [LICENSE](LICENSE)（`pyproject.toml` 同步声明 `license = { text = "MIT" }`）。
- **词库内容**：版权归各上游词库所有，按各自声明的协议分发（Rime 系词库与百科源各不相同，
  引用前请核对上游仓库的 LICENSE）。
- 本项目只做词条形态转换（写成 `mschxudp`）与清洗排序，不改变词条内容的归属。

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

## 致谢

- [Rime](https://github.com/rime) —— 输入法引擎与词库协议
- [Rime-Frost](https://github.com/gaboolic/rime-frost) / [Rime-Ice](https://github.com/iDvel/rime-ice) —— 基础词库
- [mw2fcitx](https://github.com/outloudvi/mw2fcitx) / [fcitx5-pinyin-zhwiki](https://github.com/felixonmars/fcitx5-pinyin-zhwiki) —— 百科词库
- [imewlconverter](https://github.com/studyzy/imewlconverter) —— `mschxudp` 格式参考与真实样本

<p align="right">(<a href="#readme-top">返回顶部</a>)</p>

---

<!-- BUILD_DATE: 2026-12-02 -->

⭐ **喜欢这个项目？给个 Star 吧！**
