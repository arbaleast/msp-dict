---
title: msp-dict
layout: all
description: Windows 10/11 微软拼音离线增强词库的构建与定制工具链
---

msp-dict 把公开词库清洗成 Windows 微软拼音「用户定义的短语」可导入的 `mschxudp` 词库，并提供格式校验与定制工具。

## 文档导航

| 入口 | 内容 |
|---|---|
| [使用指南](/docs/guide/quickstart/) | 下载、选档、导入与确认生效；卡住时看[卡死恢复](/docs/guide/recovery/) |
| [开发与构建](/docs/dev/ci-release/) | CI 校验、双轨发版流水线；本地契约见[开发指南](/docs/dev/development/)与[写作规范](/docs/dev/writing-guide/) |
| [技术规格](/docs/specs/format/) | 二进制格式、合并规则与 diff/patch 契约 |
| [历史归档](/docs/archive/) | 已结案问题的取证与归因记录 |

> [!NOTE]
> 三档为 `lite`、`standard`、`full`，另有 `*-valias.dat` 双轨变体；选档口径以[README](https://github.com/arbaleast/msp-dict#版本选择)为准。
