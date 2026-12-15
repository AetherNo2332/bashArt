# 00 · 范围与只读基线（Scope & Baseline）

> 读此文档先于任何 L1/L2。这里固定“我们到底在拆哪个仓库的哪些文件”、两条参考线的差异，以及不可越过的只读边界。

## 1. 任务与输入

- 任务（用户口径）：**范围在 S1–S2**。按 [S1-2对应重建.txt](./_inventory/S1-2对应重建.txt) 给出的“S1–S2 重建对应 legacy 包”，用 **codegraph** 拆解每个包的业务逻辑、包与包之间的连接；**不照搬旧实现（旧实现当反面教材）**；探查时分析“如果重写，怎么按照仓库的架构设计去写”。产出两级文档：**一级（域包）+ 二级（包内每个文件的业务逻辑 / 承担角色 / 反思）**，并回答这些内容**怎么落地**。
- 补充口径：**PR #13 的重写文档是圣经**。见第 2 节。
- 本轮是文档工作：只写 `F:\bashart\docs\legacy-s1-2\`；源码仓库保持只读。

### 1.1 用户映射原件（逐字副本）

原件已复制到 `_inventory/S1-2对应重建.txt`。其“重写的 Legacy 包 / 门面”列是本次拆解范围的唯一输入：

| 批次 & 新仓落点 | 重写的 Legacy 包 / 门面 | 业务状态（用户表原文摘要，仅作背景） |
|---|---|---|
| Batch 2A `capability/channeladmin` | `internal/channeladmin` + `platform.ChannelConcurrencyLimit` | ~90%+，待补几处 P1 |
| Batch 2A `capability/logicalmodel` | `internal/logicalmodel` + `internal/access/modelaccess` | ~90%+，待补几处 P1 |
| Batch 2A `capability/protocol`、`capability/provider` | `internal/protocol` + `internal/provider/{text,image,video,audio}` | ~90%+，待改结构与归因 |
| Batch 2A `capability/generation` | `internal/generation` + `creationplatform` 载荷/操作推导 | ~95%，待收口匹配/引用 |
| Batch 2B `capability/task`、`capability/taskadapters`、`modules/workbench`、`assembly/workbench.go`、`cmd/server` | `internal/task`、`internal/taskadapters`、`internal/workbench`（彻底拆除 `internal/creationplatform` 与 `"ecommerce"`） | 施工中/已提交，验收另账 |

> “业务状态”列是用户面前的重写进度记录，**不是本套文档要复核的验收结论**；本套文档只拆旧包业务与落地方式。按旧代码核实到的行为不因表里写“已实现”而省略。

## 2. 圣经：PR #13（必须遵守的裁决）

- PR #13：`docs(greenfield): consolidate rewrite docs hub and gen2 reconciliation`，分支 `docs/rewrite-consolidation`，head **`a5b3e318a5860eaa95a5a1abcb05f565969f8784`**，`OPEN`（不合入 PR）。
- 只读导出：`F:\bashart\.ref-snapshot\pr13-docs\docs\...`（用 `git archive <head> docs README.md` 导出；不是 git clone，不改工作树/分支文件）。
  - 总索引：`pr13-docs/docs/README.md`。
  - 最高优先级：`pr13-docs/docs/greenfield/`（尤其 `00-overall-construction-map.md`、`04-slice2-w1bc-spec.md`、`05-gen2-impact-and-legacy-distillation.md`）。
  - 旧仓蒸馏台账：`pr13-docs/docs/distilled/README.md`，本范围主读 `02-task-generation-models.md`、`04-drama-workbench-ark-retired.md`，以及 `01-identity-billing-assets.md` 中与 task/quota/退款相关的条目。
  - 设计原稿（只作来源、被 greenfield 改判的以 greenfield 为准）：`pr13-docs/docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md`、`domain-package-discipline-2026-12-14.md`。
- **优先级**：`docs/greenfield/` 的锁定裁决 + `docs/distilled` 的三分法标注 > 设计原稿 > 旧源码。圣经明确改判/退役的行为（例如 `FenceClaimed` 失败必须中止、`ApplyRetryCap` fail-closed、`GEN-01..03` 参考角色、`TargetAuthorizer` 先于路由报价、ecommerce/shortplay 不重建、`/platform/v1` 与 `CreationRun` 退役）**一律不得以“旧仓如此”为由恢复**；要在 L1/L2 中标 🛠️ 并说明新口径。
- **圣经未覆盖的旧行为**：按源码/测试已有断言视为 ✅ 候选（标证据坐标）；旧代码自身冲突或依赖外部配置的标 ❓；是否进 PR13 台账由主控汇总时决定，**本套文档不擅自修改圣经**。
- 若圣经与旧源码在某处不一致：**记录冲突，不静默选边**。L1 的“开放问题/冲突”节与最终总结必须列出。

## 3. 两条旧仓参考线：必须分清，不可混引

| | `legacy-main`（生产旧 main） | `pr10-agent-sdk-v2`（本套文档的 legacy 包来源） |
|---|---|---|
| 路径 | `F:\bashart\legacy-main` | `D:\DevProjects\pr10-agent-sdk-v2` |
| 分支 / HEAD | `legacy/main` · `e86c28e64535096ee6e678ba414988640892b9b8` | `codex/agent-sdk-v2` · `1b8377ae5e5e17946133ff8ae79044a00500410d` |
| 状态 | 干净，与 `origin/legacy/main` 一致 | 干净（只读参考） |
| 关系 | 基线 | 与 legacy-main 同源，但**多 909 个提交**（`rev-list --left-right --count e86c...1b837` = `0 909`） |
| Codegraph | 已索引：3.5.0，fresh，6599 files，native semantic | 检出目录的 `.codegraph/` 只有 `.gitignore`，无索引；本次为它建只读快照索引（见下） |

### 3.1 为什么主对象是 pr10

映射文件里被点名的目录（`internal/channeladmin`、`internal/logicalmodel`、`internal/access/modelaccess`、`internal/taskadapters`、`internal/provider/{text,image,video,audio}` 等）**只存在于 pr10 `codex/agent-sdk-v2` 树**；`legacy-main` 的 `internal/` 下没有这些包，只有较旧的形态：

| 旧包名 | pr10 `backend/internal/` | legacy-main `backend/internal/` |
|---|---|---|
| channeladmin | 40 个非测试 Go 文件 | **不存在**；等价职责散在 `app/`、`repository/`、`handler/`、`platform/` |
| logicalmodel + modelaccess | 39 + 9 | **不存在**；相关 `app/logical_*`、`repository/logical_models.go` 等 |
| taskadapters | 34 | **不存在** |
| protocol | 27 | 有 26（较旧形态） |
| provider | 76（`text/`、`transport/`、`legacymedia/`、`bailian/`、`videoprocessing/`、`text/geminicache/` 等） | 只有 `interface.go`、`registry.go`、`bailian/`（且 `provider` 只有 2 个顶层非测试文件） |
| generation | 49 | 有 18（递归；顶层 14，较旧形态，无 `capability_*`/`task_capability*` 子系统） |
| task | 91（含 `application/`、`runtime/`、`canvasbinding/`） | 有 35（递归；顶层 19，无 `application/`/控制面契约等 pr10 新增文件） |
| workbench | 8 | 有 5 |
| creationplatform | 41 | 有 4（仅旧 contract/operation/ports） |

> 结论：**“legacy 包”在本套文档里默认指映射表所对应的 pr10@1b8377ae5 包**（PR #13 的蒸馏也以它为参考旧仓坐标）。`legacy-main@e86c` 用于“生产旧 main 是否也有同样语义”的对照；它没有的包绝不能写成“旧仓有、新仓缺”，也不得把其较旧行号当 pr10 证据。

### 3.2 本次 codegraph 索引（唯一快照工作区）

不修改两个只读参考仓：用 `git archive` 把 pr10 HEAD 的 Go 后端导出到工作区快照并只对快照建索引：

```powershell
# 只读导出（不写 pr10 工作树/.git；写到 F:\bashart\.ref-snapshot\）
git -C D:\DevProjects\pr10-agent-sdk-v2 archive --format=tar -o <tmp>.tar HEAD `
  backend/internal backend/cmd backend/go.mod backend/go.sum backend/server
tar -xf <tmp>.tar -C F:\bashart\.ref-snapshot\pr10-1b8377ae5
# 在快照内初始化/查询
codegraph init  --root F:\bashart\.ref-snapshot\pr10-1b8377ae5
codegraph status
```

- 快照：`F:\bashart\.ref-snapshot\pr10-1b8377ae5`（Go 后端，4609 个 `.go`，4708 indexed files，native semantic，Codegraph 3.5.0，`fresh`）。
- 快照内路径从 `backend/...` 开始，行号与 pr10 HEAD 一致；证据一律写这种相对路径（如 `backend/internal/task/controlplane.go:463`）。需要核对原件时以快照为准，两个仓库内容同字节。
- 索引范围含全仓 `backend/internal` 以便看**跨包引用**；文档正文只对第 1 节范围内的 414 个文件建 L2。
- `legacy-main` 的 Codegraph 保持原样（`F:\bashart\legacy-main`）；**不要在 F:\bashart 根目录 init codegraph**，也不要在 pr10/legacy-main 上 sync/init。

### 3.3 圣经/旧仓名和绿地方的时点

- 影射：本套文档以 pr10@1b8377ae5 为旧源码基线。若同名包在 `legacy-main` 有对照，写在 L1 的“legacy-main 对照”节，坐标用 `legacy-main/backend/...:line`。
- 绿地新仓（仅供参考落点，不在本轮修改）：`D:\DevProjects\bashArt-greenfield`，分支 `feat/slice2-w1bc`，HEAD `128e5eb`（另有审计 worktree `D:\DevProjects\bashArt-greenfield-audit-fix` 同 HEAD；Arch Guard 半成品 worktree 不参考）。新仓代码只用于“落点对齐”，**不把它的现状当旧业务事实**。

## 4. 范围（In Scope / Out of Scope）

### 4.1 纳入二级文档的 414 个文件

统计来自 `_inventory/source-files.tsv`（脚本按快照重新点算，2026-12-15）。**行数口径**：PowerShell `Get-Content | Measure-Object -Line` 的**非空行**；PR13 `distilled/02` 的 LOC 是含空行物理行数（如 protocol 6,747、generation 9,377），两者相差空行数，文件数完全一致。证据行号一律是物理行号。

| domain（slug） | 快照里的旧目录 | 非测试 .go 数 | 行数 |
|---|---|---:|---:|
| channeladmin | `backend/internal/channeladmin/**` | 40 | 5,773 |
| logicalmodel | `backend/internal/logicalmodel/**` | 39 | 6,937 |
| modelaccess | `backend/internal/access/modelaccess/**` | 9 | 949 |
| protocol | `backend/internal/protocol/**` | 27 | 6,331 |
| provider | `backend/internal/provider/**`（递归全部子目录） | 76 | 9,398 |
| generation | `backend/internal/generation/**`（含 `polling/`、`imageop/`） | 49 | 8,228 |
| task | `backend/internal/task/**`（含 `application/`、`runtime/`、`canvasbinding/`） | 91 | 11,670 |
| taskadapters | `backend/internal/taskadapters/**` | 34 | 2,718 |
| workbench | `backend/internal/workbench/**` | 8 | 1,627 |
| creationplatform | `backend/internal/creationplatform/**` | 41 | 5,184 |
| **合计** | | **414** | **58,815** |

口径：**所有非 `_test.go` 的 `.go` 文件**，包括 `doc.go`、`errors.go`、纯类型/常量/wire 文件（它们也必须有 L2，但可按“薄文件”短写）。`_test.go` 只在“证据”中引用断言，不建 L2。测试数：channeladmin 5、logicalmodel 10、modelaccess 1、protocol 38、provider 18、generation 10、task 47、taskadapters 17、workbench 6、creationplatform 11（引自已批量统计；写文档时以实际文件为准）。

### 4.2 只在一级文档里作为“连接”出现的相邻方（不建 L2）

- 旧 `handler/`、`repository/`、`app/`、`bootstrap/`、`service/`、`platform/`（除 `ChannelConcurrencyLimit` 门面）、`eventbus/`、`outbound/` 等，只记**进来的调用、出去的调用、共享表、契约**，不拆内部每个文件。
- 新仓 `assembly/`、`cmd/server`、`foundation/*`、`capability/{identity,billing,assets,audit,policysettings}`：只在“绿地落点/跨域契约”里点名。
- `platform.ChannelConcurrencyLimit`（映射表点名的门面）在 `channeladmin` 域里单独写一个 `_seam-platform.ChannelConcurrencyLimit.md` + L1 一节，因为它是被重写方接管的旧门面，不按全量 L2 对待。
- `provider/{text,image,video,audio}` 是用户表里的**新仓形态**；旧 pr10 `provider` 实际是 `text/ transport/ legacymedia/ bailian/ videoprocessing/ text/geminicache/`，没有 `image/`、`video/`、`audio/` 子目录。按**实际的旧 `internal/provider/**` 全部 76 文件**建 L2，并在 L1 说明旧形态与新四轴的关系。

### 4.3 不在范围

- 前端 web 代码、plugin-packages、脚本、数据与提示词资产、builtin、数据库迁移正文（表字段可在连接里点名）。
- 旧仓库其它业务域（canvas、timeline、agent、identity、billing 等）的逐文件拆解。
- PR #14 的验收/缺漏对账（另账：`F:\bashart\slice1-2-audit-report-2026-12-15.md`、`F:\bashart\slice2-legacy-codegraph-verification.md`）。本套文档的“反思/落点”不是对 PR14 的缺陷清单，两者不要互相替代。
- 新架构最终拍板（`docs/greenfield` 已有）；本文只写“可以怎样落地”的建议，不新立裁决。

## 5. 产物与责任

- 每个域：`L1/<domain>.md` + `L2/<domain>/**` 逐文件 `.md` + `_inventory/<domain>-files.tsv`（role / landing / verdict）。`logicalmodel` 域的 L2 分到 `L2/logicalmodel/` 与 `L2/modelaccess/` 两个目录，L1 一篇涵盖两旧包。
- 主控：总 [README](./README.md)、本文件、[方法论](./01-method-and-doc-contract.md)、[跨域连接图](./02-domain-connection-map.md)、[落地手册](./03-landing-playbook.md)，以及最终核对。
- 代码改动：**零**。只读参考仓库的 git 状态必须保持干净（见 `01-method` §7）。

## 6. 已知基线修正（写给未来的读者）

这些是上一轮对账暴露出的易混点，先钉在这里：

1. **`legacy-main` 没有** `TargetAuthorizer` / `ResultSink` / `SinkRouter` / 5 分钟未验签 TaskGrant 这些旧实现名；它们不是 `legacy-main` 的业务回补清单，属于 **pr10 codex 分支/绿地新设计**（在圣经台账的语境里列“已验证行为”时须注明来源是 pr10@1b8377，而不是 `legacy-main`）。
2. **旧幂等 KeyHash “八段复合哈希”只适用于 pr10 控制面 `task_idempotency`**（`sha256(ownerKind\0ownerID\0consumer\0targetKind\0targetID\0subject\0clientID\0operationID)`，见圣经 `distilled/02`）；`legacy-main` 是 `(user_id, application, idempotency_key)` + fingerprint。两套并存时按所属基线引用，不能互证。
3. 旧文本回放的名字在 pr10/legacy-main 各有演化，不可因符号名不同断言缺失；关键看行为（文本增量、SSE 游标、保留期、重放上限）与所在包。
4. PR #13 `docs/greenfield` 已改判的规则（如 `15m/40m`、`"income"` 七类、`FenceClaimed` 必须失败中止、`ApplyRetryCap` fail-closed、`GEN-01..03`、`ecommerce`/`shortplay` 退役、`cloud_agent_holding` 废弃）**不得**从旧代码“恢复原状”。
5. 资料只读快照的路径不是仓库内资产；本套文档里引用 PR13/旧仓文件的**绝对路径**只在工作机有效，入仓/分享时以代码坐标（相对路径 + 行号）为准。
