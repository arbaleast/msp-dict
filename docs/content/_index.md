---
title: msp-dict
description: 面向微软拼音 mschxudp 的纯 Go 离线确定性词库构建与定制工具链
---

msp-dict 把公开词库清洗成 Windows 10/11 微软拼音可导入的 `mschxudp` 词库。构建全程使用 Go 标准库，零运行时机器学习依赖，相同输入逐字节可复现。

## 三秒分流

| 你是谁 | 直接去看 |
|---|---|
| Windows 用户，只想下载、导入、确认生效 | [快速上手](/docs/guide/quickstart/) · [卡死恢复](/docs/guide/recovery/) |
| Windows 用户，想把自己的高频词叠加到官方词库 | [个人词库定制](/docs/guide/custom-patch/) |
| 开发者，想改构建、跑校验或理解规格 | [开发指南](/docs/dev/development/) · [构建五阶段](/docs/dev/build/) · [架构决策记录](/docs/dev/decisions/) |

## 档位速览

| 档位 | 定位 |
|---|---|
| `lite` | 核心主力档，适合系统自带微软拼音旧版设置页 |
| `standard` | 全能进阶档，覆盖更广，适合商店新版中文输入法应用 |
| `full` | 全量档，供存档或转其他输入法使用 |
| `*-valias.dat` | 简拼双轨变体，在 `ju/qu/xu/yu` 词上额外派生 `jv/qv/xv/yv` 别名，仅在需要该别名匹配时选用 |

三档与双轨的选档口径以[项目主页](https://github.com/arbaleast/msp-dict#版本选择)为准；本页只保留稳定契约，不写易变数字。

## 开发者入口

- [开发与技术](/docs/dev/)：五阶段流水线、硬规格、Canary 门禁与 ADR 的分组入口。
- [写作规范](/docs/dev/writing-guide/)：新增或修订文档前先读的排版与 Doc-First 底线。
- [校验与 Canary](/docs/dev/validate/)：Canary 排序量化指标与评测口径；[diff 语义对比](/docs/dev/diff/)提供回归门禁。
- [历史归档](/docs/archive/)：已结案问题的取证与归因，只读。

> [!NOTE]
> 想直接跑命令的用户可先看[快速上手](/docs/guide/quickstart/)；上方开发者入口面向要改代码或自行构建词库的维护者。
