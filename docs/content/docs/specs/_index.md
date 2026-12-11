---
title: 技术规格
linkTitle: 技术规格
weight: 30
description: 下载、合并、校验、发布与格式、diff、patch、B2 的契约与验收矩阵
---

这里放**改动风险最高**的契约：改一处就动全量词表或二进制产物。
每篇都带编号的验收矩阵（`AC-*`），逐条映射到仓库里的具体单测。
下列顺序按流水线阶段（下载 → 合并 → 校验 → 发布）再接通用与扩展规格（格式 → diff → patch → B2），与侧边栏一致。

- [词源下载](download.md)：源清单、镜像回退、HTTP 健壮性、缓存校验与原子写盘（AC-D）
- [合并与排序](merge.md)：词级合并、B1 降级、A-safe 读音权威（AC-M）
- [校验与 Canary](validate.md)：结构/内容校验、四维检查与 manifest 契约（AC-V）
- [发布与回写](release.md)：README/Release Notes 回写、双轨资产与 SHA256SUMS（AC-R）
- [二进制格式 (mschxudp)](format.md)：字节布局、Profile 参数、候选位分配（AC-F）
- [diff 语义对比](diff.md)：两版产物比对、退出码 0/1/2 与回归门禁
- [patch 词库叠加](patch.md)：个人置顶词与黑名单的合成规则
- [B2 频次对齐实验](b2-ranking.md)：**默认关闭**的跨源对齐方案与实测判定
