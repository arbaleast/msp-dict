---
title: "个人词库定制指南"
linkTitle: "个人词库定制"
weight: 20
description: 用自己的词表给官方词库加置顶词、删噪音词，并跟着版本更新无损复用
---

官方词库是三档通用词表。你自己的高频专有名词、同事姓名、内部术语，用 `msp-dict patch` 叠加到官方 `.dat` 上即可——不用改词库源码，也不用重新构建。

原理很简单：`patch` 读入基准 `.dat`，先按你的黑名单删词，再把你的白名单词按指定 Rank 插到同拼音最前面，最后做一次格式校验并写出新的 `.dat`。

> [!IMPORTANT]
> `patch` 不修改官方基准 `.dat`，只写出新文件。默认禁止输出路径与基准文件相同；要原地覆盖必须显式加 `--force`。

## 1. 准备材料

| 需要什么 | 说明 |
|---|---|
| 一份官方 `.dat` | 从 [Releases](https://github.com/arbaleast/msp-dict/releases/latest) 下载，如 `msp_lite.dat`。周期自动发版只包含 `.dat` 与 `SHA256SUMS` |
| `msp-dict` 命令 | 从 Go 源码安装或本地编译获得，见下方说明 |
| 个人词表 | 纯文本，UTF-8 编码，Tab 分隔，见下 |

GitHub Releases 仅分发 `.dat` 词库与 `SHA256SUMS` 校验文件，**不提供预编译的 `msp-dict.exe`**。请从 Go 源码获取命令（`go.mod` 要求 Go 1.26 及以上）：

- **方式一（推荐，`go install`）**：安装 Go 后运行下面的命令，`msp-dict` 会被装到 Go 的 `bin` 目录（确保它已加入 PATH）：

  ```powershell
  go install github.com/arbaleast/msp-dict/cmd/msp-dict@latest
  ```

- **方式二（源码编译）**：克隆仓库后本地编译，或用 `go run` 直接运行：

  ```powershell
  git clone https://github.com/arbaleast/msp-dict.git
  cd msp-dict
  go build -o msp-dict.exe ./cmd/msp-dict
  # 或直接运行：go run ./cmd/msp-dict <子命令>
  ```

两种方式得到的命令用法相同。下文示例用 `msp-dict` 表示命令；Windows 下若用方式二且未把当前目录加入 PATH，把命令中的 `msp-dict` 换成 `.\msp-dict.exe` 即可。更多构建细节见[开发与构建指南](../dev/development.md)。

## 2. 写个人词表

个人词表分白名单与黑名单两类，先写白名单，再加黑名单。

### 2.1 白名单 --add：加词

两列格式，`拼音<Tab>词条`，Rank 取 `--pin-rank`（默认 `1`，即排在同音候选第一位）：

```text
qiyeweixin	企业微信
ading	阿丁
mspdict	词库工具
```

三列格式，`拼音<Tab>词条<Tab>Rank`，显式指定 `1..255`（协议合法范围；输入法界面只展示前 9 个候选位，建议实际排位取 `1..9`）：

```text
shuju	数据	1
shuju	书局	2
```

编写要点：

- **拼音只写小写字母 `a-z`**，不带声调、不带空格、不带标点。`ü` 写成 `v`（`lvxing`）。
- **词条不能为空**，同一个拼音可以写多条，靠第三列 Rank 决定先后。
- **同一 `(拼音, 词条)` 重复出现时，后面的覆盖前面的**。因此可以先用通用规则、再在文件末尾覆盖特例。
- 行首 `#` 是注释，空行会被跳过。文件开头的 UTF-8 BOM 会自动剥离。

> **与 `--v-alias` 词库配合**：用 `--v-alias` 构建的词库里，同一个词会同时存在于 `ju` 与 `jv` 两个编码下。
> `patch` 的 `--demote-existing` 按**精确 code** 生效，`ju` 的置顶不会自动降级 `jv` 组；需要两组都排前时，
> 在 `--add` 里分别写 `ju	词条` 与 `jv	词条` 两行（各自的 Rank 独立计算）。

### 2.2 黑名单 --drop：删词

一列格式表示「不管什么拼音，这个词全删」：

```text
某冷门噪音词
```

两列格式表示「只删这个读音」，保留该词其他正确读音：

```text
afanggong	阿房宫
```

> 执行顺序是**先 drop 后 add**，所以可以「先全删掉某词的错误读音，再在 add 里补回正确读音」。

## 3. 合成定制词库

在 PowerShell 里执行（把文件名换成你自己的）：

```powershell
msp-dict patch .\msp_lite.dat -o .\msp_lite_custom.dat --add .\my_pins.txt
```

同时加词和删词：

```powershell
msp-dict patch .\msp_lite.dat -o .\msp_lite_custom.dat `
  --add .\my_pins.txt --add .\my_names.txt --drop .\my_block.txt
```

常用参数：

| 参数 | 作用 |
|---|---|
| `-o` / `--output` | 输出文件；不给 `-o` 又不开 `--dry-run` 会报错退出 |
| `--add FILE` | 白名单词表，**可以写多次** |
| `--drop FILE` | 黑名单词表，可以写多次 |
| `--pin-rank N` | 两列格式词的默认 Rank，默认 `1`（范围 `1..255`） |
| `--demote-existing` | 默认开启：置顶时把同音下别的词顺延到 `Rank+1`，保证你的词排第一 |
| `--dry-run` | 只在内存里跑一遍并打印报告，不写文件——**建议先跑它看规则命中数** |
| `--strict` | 词表里有格式错误时直接报错，而不是跳过 |
| `--json` | 输出 JSON 报告（`inserted` / `updated` / `dropped_*` / `demoted` 计数） |

先干跑看一眼：

```powershell
msp-dict patch .\msp_lite.dat -o .\msp_lite_custom.dat --add .\my_pins.txt --dry-run
```

## 4. 校验产物

合成完务必跑一次校验，退出码 `0` 才是合法词库：

```powershell
msp-dict validate .\msp_lite_custom.dat
```

退出码含义如下，想看具体问题加 `--json`：

| 退出码 | 含义 |
|---:|---|
| `0` | 通过 |
| `2` | 格式错误（不是 mschxudp） |
| `3` | 文件损坏 |
| `4` | 内容违规 |

校验通过后，按 [快速上手](quickstart.md) 的导入步骤把它导进输入法即可。

## 5. 在 Windows 里导入并确认生效

1. 先按[快速上手](quickstart.md)备份现有「用户定义的短语」，再在微软拼音的「词库和自学习 → 添加或编辑自定义短语 → 导入」中选择刚生成的 `msp_lite_custom.dat`。不要点「导入自学习词汇」，那是另一种格式。
2. 打开记事本切换到微软拼音并关闭云计算候选，输入置顶词的拼音，确认该词出现在候选中且排位符合预期；再输入一个三档共有的长尾词，确认基础词库已正常加载。
3. 若导入报错、候选未出现或设置页卡住，先检查 `validate` 是否返回 `0`、规则文件中的同词同音规则是否互相覆盖；需要回退时按[词库恢复指南](recovery.md)处理。

## 6. 进阶：官方更新后怎么无损复用

官方每月会更新三档 `.dat`。你不需要重新写词表——**词表是独立的，只有基准库变了**：

```powershell
# 1) 下载新版 msp_lite.dat，直接对新的基准库重跑同一条 patch 命令
msp-dict patch .\msp_lite.dat -o .\msp_lite_custom.dat --add .\my_pins.txt

# 2) 确认定制真的生效：基准库 vs 定制库的差异
msp-dict diff .\msp_lite.dat .\msp_lite_custom.dat --top 10
```

想确认「新版本相比旧版本到底动了哪些词」，就用 `diff` 比两个官方版本：

```powershell
msp-dict diff .\msp_lite_old.dat .\msp_lite.dat --top 10
```

输出会给出换血率（`churn_pct`）、同音首位漂移（`rank1_flips`）与前若干条增删样例。
如果你只想确认「我的定制没被冲掉」，可以加门禁参数让它变成 CI 式的硬检查：

```powershell
msp-dict diff .\msp_lite_old.dat .\msp_lite.dat --max-churn-pct 5.0
```

超阈值时退出码为 `2`（报告仍会打印），适合放进脚本里当回归闸门。

`patch` 的完整规则（冲突优先级、原子落盘、JSON 报告字段）见
[`patch` 规格与使用手册](../dev/patch.md)；`diff` 的指标定义与三类根因见
[语义对比规格](../dev/diff.md)。

## 7. 常见问题

> [!NOTE]- 点击展开常见问题
> **Q：`patch` 会改我的原始 `msp_lite.dat` 吗？**
> 不会。默认禁止输出路径与基准文件相同。确实要原地覆盖必须显式加 `--force`（同目录临时文件原子替换）。
>
> **Q：我的词 Rank 写 1，为什么还不是第一个？**
> 检查是否被多个 `--add` 文件里的同名规则覆盖了（后写者胜），或该拼音下还有别的词也是 Rank 1。`--demote-existing` 默认会处理后者，但如果你手动关掉了它，就需要自己调 Rank。
>
> **Q：词条里能写英文或符号吗？**
> 词条本身是 UTF-8 文本，但拼音必须是纯 `a-z`。英文词建议按读音写拼音（`github` → `github`）。
