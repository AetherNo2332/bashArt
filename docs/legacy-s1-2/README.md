# S1–S2 Legacy 包业务逻辑拆解（一级 / 二级文档）

> **本套文档回答的问题**：S1–S2 重写所对应的旧包各自在做什么业务、由哪些角色协作、包与包怎么连接；如果按绿地新仓的架构与 PR13 重写圣经重写一次，应当怎样落地。
>
> **它不是**逐行代码备份、不是 PR14 缺口对账报告、不是新的架构裁决。**它不改任何代码，只把旧包的业务事实与反思摊开。**

## 最高指导口径（来自 PR #13 · `docs/README.md`）

> **复用旧代码已验证的业务逻辑与边界精度，重写实现逻辑、模块骨架与多实例并发承载。**

- PR #13 `docs/rewrite-consolidation`（head `a5b3e318a5860eaa95a5a1abcb05f565969f8784`）是本次重写的**圣经**。其 `docs/README.md` 是总索引；`docs/greenfield/` 是最高优先级的锁定裁决，局部与旧稿冲突时以 `docs/greenfield/` 为准；`docs/distilled/` 是旧仓蒸馏台账。
- PR #13 文档只读快照：`F:\bashart\.ref-snapshot\pr13-docs\docs\`（从 `git archive <PR13 head> docs README.md` 导出，工作区无任何入仓改动）。
- 任何行为结论按 **✅ 已验证沿用 / ❓ 待确认（不得脑补）/ 🛠️ 已改判或退役** 三分类记账。与圣经锁定裁决冲突的旧行为标 🛠️，不得建议恢复。

## 先读（阅读顺序）

| 顺序 | 文档 | 用途 |
|---|---|---|
| 0 | [00-scope-and-baseline.md](./00-scope-and-baseline.md) | 范围、基线、`pr10-agent-sdk-v2` / `legacy-main` 的区别、文件清单 |
| 0 | [01-method-and-doc-contract.md](./01-method-and-doc-contract.md) | 证据规则、codegraph 工作区、三级反思框架、两级文档模板 |
| 1 | [02-domain-connection-map.md](./02-domain-connection-map.md) | 域包之间的连接总图（deps、契约、数据所有权、调用链） |
| 1 | [03-landing-playbook.md](./03-landing-playbook.md) | 这些拆解怎样落进新仓：落点、顺序、门禁、验收 |
| 1 | [04-executive-summary.md](./04-executive-summary.md) | 一页摘要：关键结论、8 类反例、待拍板的 ❓（5 分钟版） |
| 2 | `L1/<domain>.md` | 一级：一个域包的用途、业务对象、流程、边界、病灶、绿地落地方案 |
| 3 | `L2/<domain>/<legacy-file>.go.md` | 二级：每个旧源文件的业务逻辑、承担角色、反思、绿地落点、证据 |

## 范围（与 `_inventory/S1-2对应重建.txt` 一一对应）

| 域（本套文档 slug） | 旧仓包（pr10 `backend/internal/...`） | 非测试 Go 文件 | 行数 | 绿地落点 |
|---|---|---:|---:|---|
| [channeladmin](./L1/channeladmin.md) | `channeladmin`（+ `platform.ChannelConcurrencyLimit` 门面） | 40 | 5,773 | `capability/channeladmin` |
| [logicalmodel](./L1/logicalmodel.md) | `logicalmodel` + `access/modelaccess` | 48 | 7,886 | `capability/logicalmodel` |
| [protocol](./L1/protocol.md) | `protocol` | 27 | 6,331 | `capability/protocol` |
| [provider](./L1/provider.md) | `provider`（含 `text/`、`transport/`、`legacy*`、`bailian/` 等子目录） | 76 | 9,398 | `capability/provider` |
| [generation](./L1/generation.md) | `generation`（含 `polling/`、`imageop/`） | 49 | 8,228 | `capability/generation` |
| [task](./L1/task.md) | `task`（含 `application/`、`runtime/`、`canvasbinding/`） | 91 | 11,670 | `capability/task` |
| [taskadapters](./L1/taskadapters.md) | `taskadapters` | 34 | 2,718 | `capability/taskadapters` |
| [workbench](./L1/workbench.md) | `workbench` | 8 | 1,627 | `modules/workbench` |
| [creationplatform](./L1/creationplatform.md) | `creationplatform`（整体待拆除，按 §decommission 拆归其他域） | 41 | 5,184 | 拆归 `task` / `generation` / `billing` / `modules/workbench` / 新的消费方 |
| **合计** | | **414** | **58,815** | |

> 说明：表中是**映射文件给出的旧包名**所在的快照（`pr10-agent-sdk-v2@1b8377ae5`）。`legacy-main@e86c28e64` 比它早 909 个提交，**没有** `channeladmin`/`logicalmodel`/`access/modelaccess`/`taskadapters` 这些目录；两者不可混用。详见 [00-scope-and-baseline.md](./00-scope-and-baseline.md)。
>
> 计数口径：`非测试 Go 文件` 为 `*.go` 去掉 `_test.go`；`行数` 为 `source-files.tsv` 的 `lines` 字段，由 PowerShell `Get-Content | Measure-Object -Line` 点数，**是非空行口径**。PR13 `distilled/02` 报的 LOC（如 `generation 9,377`、`protocol 6,747`）是含空行的物理行口径，两者会差约 10–20%，不是漏文件。证据行号一律是源码物理行号。

## 目录结构

```text
docs/legacy-s1-2/
├── README.md                       ← 本文件（导航）
├── 00-scope-and-baseline.md        ← 范围 + 基线 + 414 文件清单口径
├── 01-method-and-doc-contract.md   ← 证据规则 + codegraph 用法 + 模板 / 验收
├── 02-domain-connection-map.md     ← 域间连接总图
├── 03-landing-playbook.md          ← 绿地从 0 到 1 的落地手册
├── 04-executive-summary.md         ← 一页摘要（关键结论 + 8 类反例 + 待拍板 ❓）
├── L1/                             ← 一级：每个域包一篇
│   ├── channeladmin.md
│   ├── logicalmodel.md
│   ├── protocol.md
│   ├── provider.md
│   ├── generation.md
│   ├── task.md
│   ├── taskadapters.md
│   ├── workbench.md
│   └── creationplatform.md
├── L2/                             ← 二级：每个旧 .go 文件一篇，目录镜像旧包
│   ├── channeladmin/…
│   ├── logicalmodel/…
│   ├── modelaccess/…
│   ├── protocol/…
│   ├── provider/…
│   ├── generation/…
│   ├── task/…
│   ├── taskadapters/…
│   ├── workbench/…
│   └── creationplatform/…
└── _inventory/
    ├── S1-2对应重建.txt            ← 用户映射原件副本
    ├── source-files.tsv            ← 范围快照：domain / relpath / source_path / bytes / lines
    ├── <domain>-files.tsv          ← 各域文件索引（role / verdict / landing / one_line）
    ├── import-edges.tsv            ← 旧包非测试源码 → 内部包 import 边（02 连接图证据）
    ├── domain-importers.tsv        ← 范围外 importer 文件表
    ├── verify-docs.ps1             ← 一键覆盖/结构校验（只读）
    └── provider-*-notes.md 等      ← 各作者给主控的合成底稿（辅助读取，不是文档正文）
```

L2 文件名规则：**旧包内相对路径 + `.md`**，例如旧文件 `backend/internal/channeladmin/health/xxx.go` → `L2/channeladmin/health/xxx.go.md`；`task/application/worker.go` → `L2/task/application/worker.go.md`。

## 怎样使用这套文档

1. **先读圣经**：`F:\bashart\.ref-snapshot\pr13-docs\docs\README.md` → `docs/greenfield/05-gen2-impact-and-legacy-distillation.md` → `docs/distilled/02-task-generation-models.md`（+ 本域相关的 `01`/`04`）。圣经与旧代码冲突时圣经赢。
2. **要改某个绿地包**：先读本域 L1 的“业务不变量 + 病灶 + 绿地落点”，再按 L2 的旧文件角色与落点决定哪些子包/契约/表要补。
3. **要查一条旧规则为什么存在**：打开对应 L2 的“业务逻辑清单”与“证据”，用 `file:line` 回旧仓核实；标注 ❓ 的必须核实后再编码。
4. **不要把旧实现搬进新仓**：`canonical_*` / `emit_*` / `bridge_*` / `runtime_*_exports` 这类旧桥接文件是反面教材；L2 的“反思”说明为什么、绿地应该落在哪一层。
5. **验收检查**：`_inventory/source-files.tsv` 的 414 个文件必须逐个有 `L2/<domain>/<relpath>.md`（不重、不漏）；见 `01-method-and-doc-contract.md` §7 的核对命令。一键复验：`pwsh -File F:\bashart\docs\legacy-s1-2\_inventory\verify-docs.ps1`（只读，覆盖 L1、L2、TSV 与关键词自检）。

## 明确不做的事（本轮边界）

- 不修改 `F:\bashart\legacy-main`、`D:\DevProjects\pr10-agent-sdk-v2`（只读参照）、`D:\DevProjects\bashArt-greenfield` 代码；不建 PR、不 push。
- 不做前端、测试文件逐文件文档、旧仓其他域（canvas/timeline/agent 等）；只在这些包的“连接”里点名必须知道的相邻方。
- 不把 PR14 的缺口对账结论复制进来充当“业务逻辑”；缺口结论另见 `F:\bashart\slice1-2-audit-report-2026-12-15.md` 与 `F:\bashart\slice2-legacy-codegraph-verification.md`。
- 不把 `docs/design/gen2` 原稿里已被 `docs/greenfield/` 改判的旧口径当依据（例如 `ecommerce`/`shortplay` 重建、`cloud_agent_holding`、`/api/creation-runs` 等，见圣经总索引第三节）。
