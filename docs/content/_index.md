---
title: msp-dict
description: Windows 10/11 微软拼音离线增强词库的构建与定制工具链
---

msp-dict 基于微软拼音开源词库，自动构建 `lite`、`standard`、`full` 三档 `mschxudp` 词库，下载 `.dat` 即可导入 Windows 10/11 微软拼音的「用户定义的短语」。除词库本体外，还提供纯 Go CLI 的格式校验（validate）、两版语义对比（diff）与个人词条叠加（patch）能力，全部离线可用、零第三方依赖。

## 文档导航

| 入口 | 内容 |
|---|---|
| [使用指南](/docs/guide/quickstart/) | 下载、选档、导入与确认生效；卡住时看[卡死恢复](/docs/guide/recovery/) |
| [开发与技术](/docs/dev/) | 开发协作、五阶段流水线规格、CI 校验与双轨发版；本地契约见[开发指南](/docs/dev/development/)与[写作规范](/docs/dev/writing-guide/) |
| [历史归档](/docs/archive/) | 已结案问题的取证与归因记录 |

> [!NOTE]
> 三档为 `lite`、`standard`、`full`，另有 `*-valias.dat` 双轨变体；选档口径以[README](https://github.com/arbaleast/msp-dict#版本选择)为准。
