---
title: msp-dict
description: Windows 10/11 微软拼音离线增强词库的构建与定制工具链
---

msp-dict 把多个公开词库（Rime-Frost、Rime-Ice、萌娘百科、中文维基）合并、清洗，
写成微软拼音「用户定义的短语」可直接导入的 `mschxudp` 二进制词库；同时提供两版对比、
个人置顶补丁、格式校验与探针诊断。

- [文档总览](/docs/) —— 用户手册、工程规格与实验记录
- [GitHub 仓库](https://github.com/arbaleast/msp-dict) —— 源码、Releases 与 Issue

产物按覆盖面分三档：`msp_lite.dat`（约 20 万条，系统自带微软拼音首选）、
`msp_standard.dat`（约 80 万条，商店版「中文输入法」可用）、`msp_full.dat`（全量，仅供存档或转其他输入法）。
