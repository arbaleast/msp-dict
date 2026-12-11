---
title: "Canary 探针测试指南"
linkTitle: "Canary 探针测试"
weight: 30
description: "用探针词库验证 Windows 是否真的加载（四维检查）"
---

> 目标：回答一个静态校验无法回答的问题——**`.dat` 真的被微软拼音加载了吗？**
> 相关实现：`internal/mschxudp/canary.go`、`internal/mschxudp/validator.go`、`cmd/msp-dict/main.go`（`check-canary`）

> [!IMPORTANT]
> `[WINDOWS]` 维度恒为 `PENDING`，只能由人工在 Windows 实机确认。Go 侧与 CI 全绿只代表「文件侧没问题」，不代表 Windows 已加载。

## 为什么需要探针

Windows 的「用户自定义短语」导入有三种结局，而前两种在 Go 侧看起来完全一样：

| 结局 | `msp-dict validate` | Windows 表现 |
|---|---|---|
| 导入成功且生效 | 通过 | 打字能出候选 |
| 导入成功但被静默截断 | 通过 | 只有前一部分词生效 |
| 导入被拒绝 | 通过（文件本身合法） | 弹「文件格式错误或已损坏」 |

Canary 构建把两条**可辨识的探针**写进词库的首尾区域，导入后在记事本里盲打探针拼音：

- 两条都能打出来 → 头尾都加载成功；
- 只能打出靠前那条 → 尾部被静默截断；
- 两条都打不出来 → 词库没生效（入口选错或导入被忽略）。

## 默认探针

探针刻意使用**合法的汉语拼音音节组合**（如 `cikutanzhen` 可切分为 `ci ku tan zhen`），
避免 `mspdicttest` 这类非拼音串被微软拼音的全拼切分器忽略，造成假阴性。

| 探针 | 拼音 | 候选词 | 物理位置 |
|---|---|---|---|
| 头部探针 | `cikutanzhen` | 词库探针已生效 | 拼音字典序靠前 |
| 尾部探针 | `zuiweitan` | 词库尾部已生效 | 拼音字典序靠后 |

两条探针的源词频设为极大值，保证在 `frequency` 模式下候选位为 1。
具体落点是第几条记录不固定（随档位与词条数变化），以构建后 manifest 的
`physical_index` / `byte_offset` 为准，不要记死数字。

## 生成 Canary 产物

正式产物（`msp_lite.dat` 等）**永远不含探针**。Canary 是独立文件，不会覆盖正式产物。

```bash
# 只生成 msp_lite_canary.dat + .json（CI 用这个，最快）
msp-dict build-releases --input .tmp/msp_full.txt --profiles lite \
  --with-canary --canary-only --summary build_summary_canary.json

# 不带 --canary-only 时，会连正式三档一起重建，再额外产出 Canary
msp-dict build-releases --input .tmp/msp_full.txt --profiles lite --with-canary

# 单文件构建（不走发布脚本）
msp-dict build .tmp/msp_full.txt -o .tmp/msp_lite_canary.dat \
  --profile lite --with-canary --manifest .tmp/msp_lite_canary.json
```

自定义探针（`--canary-pinyin` 与 `--canary-word` 必须成对、可重复）：

```bash
msp-dict build .tmp/msp_full.txt -o .tmp/probe.dat --profile lite --with-canary \
  --canary-pinyin cikutanzhen --canary-word 词库探针已生效 \
  --canary-pinyin zuiweitan  --canary-word 词库尾部已生效
```

### v 别名 jv 探针

`--v-alias` 生成的别名是非标准音节（`jv/qv/xv/yv`），恰好落在「探针必须是合法拼音音节」这条经验的反面。因此必须单独实机验证，不能拿默认探针的结论代替：

```bash
msp-dict build .tmp/msp_full.txt -o .tmp/valias_canary.dat --with-canary --v-alias \
  --canary-pinyin jv --canary-word 微软探针甲 \
  --canary-pinyin ju --canary-word 微软探针乙
```

判读顺序：

1. 打 `ju` 出「微软探针乙」→ 文件确实被加载（排除整库未生效）；
2. 打 `jv` 出「微软探针甲」→ 引擎会匹配 `jv` 记录。不出则说明该类 code 只被存储不被匹配；
3. 同一词同时写 `ju` 与 `jv` 时打 `jv`，确认是否出现**重复候选**（客户端自带 `jv→ju` 映射时会重复）；
4. 设置页「导出」回环后跑 `check-canary`，确认 `jv` 记录未被 Windows 改写或丢弃。

> [!NOTE]- 16 个 v 别名码位的实机结论
> 2026-12-11 实机结论：全部 16 个 v 别名码位已被微软拼音正确匹配并生效——`jv/qv/xv/yv` 及派生码位 `jve/jvan/jvn`、`qve/qvan/qvn`、`xve/xvan/xvn`、`yve/yvan/yvn`。`v2026.12.11` 的 `msp_*-valias.dat` 已随 Release 正式发布，v 别名轨已转正、变体小节不再带实验性标注。该结论覆盖当次客户端版本；`[WINDOWS]` 维度在自动检查中仍恒为 `PENDING`，换客户端大版本时建议按本节复验。

## Manifest

构建完成后会回读最终二进制，按真实物理位置写 manifest（下面是**示意值**，
词条数与索引随档位、词源变化，以实际生成的文件为准）：

```json
{
  "format": "msp-dict-canary-manifest/1",
  "profile": "lite",
  "sha256": "afb164c79faeb5ae07ff522f559da44af46a6c3169357be1330e7148c9afadfa",
  "file_size": 890328,
  "normal_entry_count": 19990,
  "canary_entry_count": 2,
  "total_entry_count": 19992,
  "probes": [
    {"pinyin": "cikutanzhen", "word": "词库探针已生效", "rank": 1,
     "physical_index": 2049, "byte_offset": 162540},
    {"pinyin": "zuiweitan", "word": "词库尾部已生效", "rank": 1,
     "physical_index": 19851, "byte_offset": 884666}
  ]
}
```

- `physical_index`：零基 Offset Table 索引，即文件中的第几条记录。
- `byte_offset`：该记录在文件中的绝对起始字节（`phrase_start + offset`）。
- `rank`：**最终候选位**（1~9），不是源词频。

## 四维检查

```bash
msp-dict check-canary msp_lite_canary.dat --manifest msp_lite_canary.json
```

输出固定四个维度，互不替代：

| 维度 | 检查内容 | 失败含义 |
|---|---|---|
| `[STRUCT]` | DAT 二进制结构与 Offset Table | 文件本身损坏 |
| `[CANARY]` | 探针是否物理存在，拼音/词条/候选位/偏移是否与 manifest 一致 | 探针被丢弃或位置漂移 |
| `[MANIFEST]` | SHA-256 与词条计数 | 文件被改动或计数不符 |
| `[WINDOWS]` | 微软拼音实际加载 | **永远是 PENDING**，只能实机验证 |

`[STRUCT]`/`[CANARY]`/`[MANIFEST]` 全绿而 `[WINDOWS]` 仍是 `PENDING` 时，退出码为 0——
这只代表「文件侧没问题」，**不代表 Windows 已加载**。

## Windows 实测闭环

1. 把 `msp_lite_canary.dat` 导入「用户自定义短语」：
   设置 → 时间和语言 → 语言和区域 → 中文(简体，中国) … → 语言选项 →
   微软拼音 … → 键盘选项 → 词库和自学习 → **添加或编辑自定义短语** → 导入。
2. 打开记事本，盲打 `cikutanzhen`，应出现「词库探针已生效」；
   再盲打 `zuiweitan`，应出现「词库尾部已生效」。
3. 回到同一页面点 **导出**，得到 Windows 写回的 `.dat`，再跑一次：

   ```bash
   msp-dict check-canary <导出的.dat> --manifest msp_lite_canary.json
   ```

   探针仍在、词条数不减少 = Windows 没有静默截断。

### 结果解读

| 现象 | 结论 | 下一步 |
|---|---|---|
| 两条探针都出候选 | 头尾都加载成功 | 正常，可放心使用 `msp_lite.dat` |
| 只有 `cikutanzhen` 出候选 | 尾部被静默截断 | 降低词条数（`--limit 10000`）后重试 |
| 两条都不出 | 词库未生效 | 确认走的是「添加或编辑自定义短语 → 导入」，不是「导入自学习词汇」 |
| 导出文件里探针缺失 | Windows 已丢弃 | 同上，按截断处理 |

## 边界与限制

> [!NOTE]- 边界与限制的完整清单
> 1. 探针依赖「同拼音按词频排序」的 `frequency` 模式。`--rank-mode position` 不做 Canary。
> 2. `full` 档没有词条上限，不生成 Canary。Canary 只针对 `lite` / `standard`。
> 3. 探针词条会计入 profile 上限，先给普通词条预留 `limit - 探针数` 个名额。未开 `--v-alias` 时可保证不突破；开启后别名在选词后追加，只预留探针数、不预留别名，总量可能超过档位上限（见 `build.md` 的 AC-B13 提醒）。
> 4. Canary 构建同样走完整清洗与序列化路径，探针不会被去重逻辑误删，有单元测试守护。

## CI 中的位置

`.github/workflows/monthly-build.yml` 在正式三档构建后：

CI 在正式三档构建后按四步执行：生成 canary、`check-canary` 检查、上传 artifact、发布 Release。四维自动检查契约见 [阶段 4 校验规格](../specs/validate.md)，生成命令独立如下：

```bash
msp-dict build-releases --with-canary --canary-only
```

1. 生成 canary 后由 `check-canary` 检查，非 0 退出即阻断发布。
2. 三个正式 DAT + canary DAT/JSON + 构建摘要作为 Actions artifact 上传（保留 30 天）。
3. canary 不发布到 Release；主线附件为三个正式 DAT 加 `SHA256SUMS`，`build_valias=true` 时再追加三档 `*-valias.dat` 与 `SHA256SUMS-valias`。

`[WINDOWS]` 维度在 CI 中**不会**变绿——这是设计使然，Windows 加载状态只能由人工在真机确认。
