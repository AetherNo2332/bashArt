# 基于统一 CRUD 门面的三面编辑形态（真相源已由 R1–R4 改为 S1 字段行表，提案未实施）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：`app/cloud_agent_tool_dispatch.go`、`cloud_agent_canvas_command_facade_adapter.go` 等路径；`internal/app` 已删除，现为 `backend/internal/agent/**` 与 `backend/internal/canvas/commands`。
> 已过时：`UpsertCanvasProject` 符号不存在；写入口是 `Repository.UpsertCanvasDocument` / `Repository.DeleteCanvasProject`，投影 `projectCanvasWrite`。
> 三面编辑形态已由字段行真相源 + 统一写核落地，见 `architecture-current-state-2026-12-11.md` §5。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 状态：**提案，未实施**。本文把用户 2026-12-03 的产品架构决策，与当前仓库代码现实对照后的可行性判断与分阶段计划；方案形态以统一 CRUD 门面为骨架。
> 真相源口径（R1–R4，2026-12-03）：真相源已由「整份 `payload_json`」改为 **S1 字段行表**（`canvas_fields` + `canvas_entities`）；JSON 降为导出投影，写路径 / B1 读账本 / patch 直读字段行，GET / 历史 / 分享 / 备份读 assemble 投影。施工见 `canvas-structured-source-cutover-plan.md`（刀 1–4）。本文涉及旧真相源表述处均按此口径标注。
> 与 `docs/design/canvas-unified-crud-facade-plan.md` 的关系：**本文是该统一 CRUD 构想的三面门面细化，CRUD 构想是基座**（内核已存在 = `canvas/commands.Service.Execute`，幂等 CommandReceipt / 三重 CAS / AfterCommit / Receipt.Changes）。本文只细化三面 adapter 与门面投影的分工，不重新定义内核。
> 基线：HEAD `37fdafaf7`（只读核对）。此前 WIP `capability/agent_surface.go` 已由并发 session 提交；当前工作区有并发 session 的改动，本文一律不触碰。
> 证据来源：`request-logs/2026-12-03/canvas-bash-ls-field-exposure-rootcause.md`（字段泛化根因）、`request-logs/2026-12-03/agent-surface-visible-fields-recon.md`（shortplay agent 面侦察）、本文 §3 的逐文件核对；新增论断沿用 `canvas-unified-crud-facade-plan.md` 的 `文件:行号` 证据，不另造。

## 0. 一句话定义与决策边界

**用户决策（2026-12-03 原话落档）**：本分支既不能继续 4AI 的操作，也不能学 shortplay；而是要从 canvas 的 jsonfile 作为唯一真相源出发（**旧裁决（已被 R1–R4 覆盖）**：原「jsonfile 唯一真相源」现改为 S1 字段行表为真相源，JSON 降为导出投影）。前端、后端 agent 编辑、后端程序性编辑三个面都做成**门面化**；agent 编辑面是**后端编辑面下游的子集**——后端编辑面的东西未必都进入 agent 的认知和可编辑面。

这句话包含三条硬约束，构成本提案的骨架：

1. **真相源唯一**：真相源是 **S1 字段行表**（`canvas_fields` + `canvas_entities`，R1–R4）；画布 JSON 仅为导出投影，不是第二个事实来源。字段声明、字段文件、operations、事件流同样是派生物，不是第二个事实来源。（旧裁决（已被 R1–R4 覆盖）：画布 JSON 是唯一事实。）
2. **三面门面化**：前端编辑面 / 后端 agent 编辑面 / 后端程序性编辑面，各自是一个有明确边界的门面，而不是散落在调用点的 `if(来源)`。
3. **层级而非平级**：`agent 面 ⊆ 后端编辑面`，不是与前端面平级的第二份独立声明。这修正了此前「前端面 / agent 面平级两份声明」的设想。

**统一 CRUD 收敛点**：统一 CRUD 层（`Read / Mutate / Subscribe`）是三面写入的唯一收敛点；门面差异在各自的薄 adapter 层表达，**不在内核协议里表达**（对齐 CRUD 提案 §0、§2）。

**本提案明确不做什么**（承上两轮裁决）：不采纳 4AI 的「全量 generation 字段无条件声明」（`editable.go:197-221`），也不采纳 shortplay 的「不声明即缺席」收窄（`builtin.go` 手工精简 + 无 `editable.go`）；这两条路都被用户排除。

## 1. 真相源物理位置：旧裁决已由 R1–R4 覆盖（2026-12-03 用户覆盖 12-02，现改为 S1 字段行表）

用户 2026-12-03 明确裁决：**物理真相源做成后端是真源**（旧裁决（已被 R1–R4 覆盖）：后端真源的具体形态由 `payload_json` 改为 S1 字段行表）。Go 侧 tool 操作应反向编辑后端这份真源；后端成为真源，前端只是**操作面**（2026-12-03 进一步修正：不持副本，见 `canvas-patch-retirement-operation-surface.md`）。此裁决覆盖 12-02「权威前移到前端」的旧口径，`docs/design/local-first-agent-product-plan.md` 头部已同步更正。此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan。

| 项 | 裁决 |
| --- | --- |
| 物理真相源 | **S1 字段行表**（`canvas_fields` + `canvas_entities`，R1–R4 定稿）；旧裁决（已被 R1–R4 覆盖）：后端 `canvas_projects.payload_json`（解读 B），曾已拍板、不再是待裁决闸门 |
| JSON 定位（R3） | 降为导出投影：前端 GET / 历史 / 分享 / 备份读 assemble 投影；写路径 / B1 读账本 / patch 直读字段行（R4 不保留 `payload_json` 列） |
| 前端定位 | 操作面：不持真相副本，交互聚合为读写请求交内核（幂等 + CAS + 批量负责正确性），渲染按需读 assemble 投影，不持有唯一权威 |
| Go tool 写入方向 | 反向编辑后端真源；agent 编辑面是后端编辑面的下游子集 |
| 与 12-02 的关系 | 「前端产品」的产品交互主体定位不变；「前端持有唯一权威 / 后端只存 blob 不解释语义」作废 |

**由此 P0 的真相源分歧关闭**（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan），后续阶段全部按后端真源展开。唯一遗留的产品语义分歧（前端重写 22 万行 list 是否仍然成立）由 `local-first-agent-product-plan.md` 的更正块接管，不在本文范围。

## 2. 根因回顾：为什么这个决策能终结字段泛化

上一轮根因结论（`canvas-bash-ls-field-exposure-rootcause.md`）：`ls -l ./image-1` 出现 50+ 无关字段，根源是字段多寡完全由 `capability` 声明决定——4AI 基座 `editable.go:197-221` 无条件追加全量 generation/editor/batch 字段，`ls -l` 索引（`cloud_agent_canvas_field_index.go:91-126`）无条件列 `Descriptor.Fields` 全集，两边过滤层直通不收窄。shortplay 靠「手工精简声明」规避，但代价是与 4AI 基座读写钩子不兼容（侦察报告 §3 列出 20+ 不兼容字段）。

三面门面化把这个「字段多少」的口味之争，转成**可证伪的结构不变量**：

- 真相源（**S1 字段行表**，R1–R4；旧裁决（已被 R1–R4 覆盖）：曾为 JSON）天然承载全量字段，不做删减——这消除了 shortplay 路线「不声明」造成的读写钩子破坏（JSON 现仅为导出投影）。
- agent 面字段集必须满足 `agent ⊆ backend`，作为一个**可断言的集合包含关系**，纳入契约测试。字段是否收窄不再靠人工口味判断，而靠「它是否在后端编辑面里、是否在 agent 认知子集里」。
- `ls -l` 字段文件从 agent 门面描述符派生（现状已是 `canvasShellFieldIndex` 从 `AgentResolve*` 描述符取 `Fields`），因此收窄 agent 门面即可收敛暴露面——**无需改真相源、无需改前端保存逻辑**（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan）。

**在统一 CRUD 基座下，字段暴露面的收敛点升级**：从原先的「`AgentDescriptor` 收窄」升级为「**内核 Command 协议 + 门面投影**」。三面写同一份 `Command`（`commands/contracts.go:131-140`），字段语义只在 `capability.Field` 声明一次；门面投影只表达可见性 / 可编辑性，`AgentDescriptor`（`capability/agent_surface.go:126,172,180`）退为 agent adapter 的内部投影实现，不再是唯一收口点。`Receipt.Changes`（`commands/service.go:600-605`）是写入原生字段变更集（实体/字段/顺序变化），不建投影模块——投递层直接序列化它，字段边界由 adapter 的门面声明在写准入时把关，而非事后从文档 diff 派生（patch 生成层已退役，详见 `canvas-patch-retirement-operation-surface.md`；对齐 CRUD 提案 §3）。

## 3. 现状锚点（逐文件核对）

### 3.1 真相源与写链

| 结论（现状事实） | 证据 |
| --- | --- |
| 真相源是 **S1 字段行表**（`canvas_fields` + `canvas_entities`，R1–R4）；旧裁决（已被 R1–R4 覆盖）：真相源是整份画布 JSON 文档，落在 `canvas_projects.payload_json` | 旧形态证据：`backend/internal/model/models_project.go:400-405`（`CanvasProject.PayloadJSON string`）；内存形态 `commands/contracts.go:118`（`type Document map[string]any`） |
| operations 与 command events 都是派生物，不是第二真相源 | `backend/internal/canvas/operations.go:16,22-48`（写请求信封）；`repository/canvas_command_projection.go:23-32,161-165`（事件从文档 diff 派生） |
| 唯一读出口 | `repository/repository_assets_canvases.go:97-103`（`CanvasProjectForUser`） |
| 现状是两套半幂等/CAS，统一 CRUD 提案以 Command 内核收口（见 CRUD 提案 §0） | `repository/canvas_commands.go:165-230`、`repository_assets_canvases.go:105-135`（前端按 `MutationID` + digest 幂等，`operations_apply.go:99-113`；agent 无独立幂等键、靠 before/after，`canvas_commands.go:190-210`） |
| 所有生产写点都经投影，无绕开 | `database/migrations_media_versions.go:140-160`（投影器 nil 时直接拒绝）；`app/shortplay_canvas_cards.go:23,189`（短播放回走 Upsert）；任务结果走 `ExecuteHost → persist → SaveAgentCanvasWrite`（`canvas/tasks/materializer.go:63-76`、`commands/host_mutation.go:137`） |

### 3.2 三面入口

| 面 | 入口 | 写入路径 | 字段声明来源 |
| --- | --- | --- | --- |
| 前端编辑面 | `web/src/services/user-data-sync.ts:1236`（`buildCanvasOperations` 差分）、`api/user-data.ts:202`（PATCH） | `PATCH /canvas-projects/:id/operations`（`handler/user_data.go:587`）→ `ApplyUserCanvasOperations` → `UpsertCanvasProject` | 前端仅 `CanvasOperation` 联合类型（`api/user-data.ts:48-62`），手工与后端对齐；**HEAD 无 `canvas-editable-surface.ts`** |
| 后端 agent 编辑面 | `app/cloud_agent_tool_dispatch.go:368-412`（写工具 switch）、`cloud_agent_canvas_command_facade_adapter.go:58`（门面构造） | `applyCloudAgentCanvasWithLedger → saveCloudAgentDocument → saveCreationCanvasWithHistory → SaveAgentCanvasWrite` | `capability.Field` 经 `AgentDescriptor` 收窄（`capability/agent_surface.go:126,172,180`） |
| 后端程序性编辑面 | `canvas/tasks/materializer.go:21,63`、`commands/host_mutation.go:16,137`、`app/shortplay_canvas_cards.go:189` | `ExecuteHost → persist → SaveAgentCanvasWrite`，或 `repo.UpsertCanvasProject` | `capability.Field` 全量（`PatchFields` 供程序逻辑） |

### 3.3 已有门面骨架（重构抓手）

| 抓手 | 位置 | 价值 |
| --- | --- | --- |
| `capability.Field` 单一声明 | `capability/field_contract.go:36-68`、`descriptor.go:33,71` | 真相源的字段语义锚点，不要重建第二套 |
| `AgentDescriptor` + `AgentFieldExclusions` | `capability/agent_surface.go:32,126,172,180`、`registry.go:198-205` | **已实现「后端全能力 → agent 子集」的派生**，方向正确；统一 CRUD 下作为 agent adapter 的投影实现，纳入门面投影层的包含关系守卫 |
| `facade.Facade` 端口容器 | `app/cloud_agent_canvas_command_facade_adapter.go:37-71,206-271,363-430` | **agent adapter 的现成骨架**（Compiler/Catalog/Freshness/Read/Write/Preview/Land/Filter/Footprint/ReadLedger）；不再上升为三面共用门面本体，本体是统一 CRUD 门面 |
| 统一 CRUD 内核抓手 `commands.Service.Execute` | `commands/service.go:511-628`；`Command` 结构 `commands/contracts.go:131-140` | 已有事务内 `CommandReceipt` 幂等（`:533-540`）、epoch + revision + entity version 三重 CAS（`:530,587`）、`AfterCommit`（`:625-627`）、`Receipt.Changes`（`:600-605`）；三面写入的唯一收口点 |
| 写链现状（两套半幂等/CAS） | `repository/canvas_commands.go:165-230`、`repository_assets_canvases.go:105-135`、`canvas_command_projection.go:32-204` | 现状两套实现；统一 CRUD 下其职责被 Command 内核取代，这里是迁移起点而非合流点 |
| 来源标记 | `canvas_edit_leases.go:72-73`（browser/agent lease）、`canvas_change_notifications.go:6-7`（actor）、`commands/contracts.go:29-31,40`（actorKind） | 散落的「来自哪一侧」判断；三面专属语义收敛到 adapter 前置门后，由 adapter 显式翻译为 `Command` 字段（如 `ClientID` / actor），门面不再按来源分叉 |

## 4. 目标结构

```
三面（browser / agent / program）
  → 薄 adapter（三面专属语义前置门：editProofs / 读账本+审批 / actor=system）
  → 统一 CRUD 门面（Read / Mutate / Subscribe，唯一写收敛点）
  → Command 内核 commands.Service.Execute（幂等回执 · 三重 CAS · AfterCommit · Receipt.Changes）
  → S1 字段行表 canvas_fields + canvas_entities（唯一真相源，R1–R4；旧裁决（已被 R1–R4 覆盖）：payload_json 唯一真相源）
  → assemble 投影（GET / 历史 / 分享 / 备份读；写路径 / B1 账本 / patch 直读字段行）
  → post-commit notifier → 投递 Receipt.Changes 字段变更集（带 surface）→ 前端按需读投影
```

依赖方向保持 `handler → service(alias only) → app → canvas/repository`；统一门面接口放 `internal/canvas` 域包，`internal/service` 只做 alias 再导出（参照 `service/doc.go:1-4`，对齐 CRUD 提案 §2）。

**三条门面规则**：

1. **三面写同一 Command 协议**：三面都把请求翻译成同一个 `Command`（`commands/contracts.go:131-140`：`Protocol / CanvasID / DocumentEpoch / OperationID / ClientID / BaseRevision / ExpectedEntityVersions / Operations`）交给内核（此为 R1–R4 前现状；结构化真相源阶段后写路径/账本/patch 直读 S1 字段行，GET/历史/分享/备份读 assemble 投影，详见 cutover-plan），写回同一份 JSON；`operations` 只是写请求协议，事件流只是投影，二者均不持有事实。
2. **三面专属语义留在各自 adapter 前置门**：浏览器的 `editProofs` 校验、agent 的读账本 fail-closed + 审批/preview、程序的 `actor=system` 都在进入门面之前处理，**不进内核协议**；内核只做幂等 + CAS + 落库 + 回执（对齐 CRUD 提案 §0、§5）。
3. **`agent ⊆ program` 在门面投影层可断言**：agent 字段集 ⊆ program 字段集写成契约测试；`capability.Field`（`capability/field_contract.go:36-68`、`descriptor.go:33,71`）仍是唯一字段语义声明，门面只做可见性 / 可编辑性投影，不另造字段表；该可见面声明的用途收敛为**写准入 + `ls -l` 读面收窄**，不再用于 patch 裁剪（patch 生成层已退役）。

## 5. 分阶段计划（C0–C5，对齐统一 CRUD 提案 §4）

> 每阶段以可验证闸门收口。沿用项目纪律：fresh cutover，一步切换，**不建兼容层 / 双写 / 开关**；回退靠 git。各阶段以类型检查 + Go 测试收尾。原 P0–P5 的阶段编号替换为 C0–C5，动作按统一 CRUD 内核重新归属。**顺序已改为真相源先于内核、内核后三面 adaptor，见 cutover-plan 刀 1–4**；旧 C 编号作为阶段号仍可引用，但施工按刀 1→4（C1 browser 迁入整体后移到真相源落地之后）。

| 阶段（← 原 P 阶段） | 动作 | 收口闸门 |
| --- | --- | --- |
| **C0 · 契约裁决**（← P0）✅ **已定稿** | CRUD 提案 §6 四项已由用户拍板 **A1/B1/C1/D1**：`Command` 为唯一写协议、`surface` 进 patch envelope；读账本为 agent adapter 独立模块（B1）；频率维持低频大批次（C1）；基线方案退役、一套 route（D1）。operations 保留为写请求协议（非真相源）；`AgentFieldExclusions` 四类排除升格为门面投影契约 | 提案定稿，零生产代码改动；真相源分歧已关闭（§1）；四项裁决无前置闸门 |
| **C1 · browser 迁入**（← P1 + P4 的写链部分） | `ApplyUserCanvasOperations` 改为生成 `Command` 调内核；`editProofs` 前置校验留 adapter；`MutationID → OperationID` 由 adapter 映射；`UserDataSummary` 由 adapter 翻译回执；原 `browserLeaseHolder` / `actorKind` 分叉由 adapter 显式翻译，不进内核；**前端聚合读写请求、不持副本，不 rebase** | 现有 operations 测试全绿；守卫断言所有 `canvas_projects` 写点均经门面；写后全量 GET 暂保留（C5 再收） |
| **C2 · agent 迁入**（← P3） | `SaveAgentCanvasWrite` 收进内核；读账本 fail-closed 经 `FreshnessPort`（`canvascommand/ports.go:45-58`）注入 adapter 前置门，**不降级为普通 CAS**；审批/preview 留 adapter；`AgentDescriptor`（`agent_surface.go:32-101` 四类排除）升格为门面投影实现，`canvasShellFieldIndex` 从该投影派生 | Agent 写测试全绿；契约测试 `agentFields ⊆ programFields` 通过；`ls -l ./image-1` 字段数显著下降且均为 image 相关、generation 读写钩子零破坏；B6 保护带（HEAD 已退役）不复活 |
| **C3 · program 迁入**（← P2） | 宿主直写改走门面，`actor=system` 在 adapter 声明；`ExecuteHost` / `materializer` / 生成回写统一 `facade(source=program)`；清理绕开投影的写点；不删字段、不改读写钩子 | 守卫测试：所有画布写点均经门面；程序面写入沿用内核 CAS 与投影，零绕开 |
| **C4 · 变更集投递公共化**（← P5 部分 + 原 P3/P4 的字段边界） | `Receipt.Changes`（`commands/service.go:600-605`）即字段变更集，写入天然产出、不建投影；`canvas_changed` 投递变更集（补基线三座桥 #2/#3）；envelope 的 `surface` 随回执带出；`cloudAgentPatchCoversDocument`（`cloud_agent_canvas_events.go:267-292`）随生成层退役，`complete=false` / `slimmed` 判定作废 | 三面写均投递字段变更集；前端按需读投影，无三方合并 |
| **C5 · 前端=操作面按需读投影**（← P4/P5 前端部分） | 前端不持副本、不 rebase；交互聚合为读写请求，命中幂等回执拿 `Receipt.Changes` 决定刷新哪些视图、按需读 assemble 投影，无写后回读兜底链；前端声明只描述「可编辑字段子集」，不持权威；契约号（canvas-capabilities / cloud-agent-tools / schemaVersion）同批发布，harness 制品、提示词、文档同步 | S=500KB 时出口字节显著下降；按需读投影正确；全量测试 + 三面包含关系守卫，基线红灯用干净 worktree 对照确认非本轮引入 |

**纪律补充**：原 P5 的契约号同批发布与全量测试收口动作已并入 C5 闸门；三面包含关系守卫在 C2 / C3 落地后全程生效。侦察报告 §3 的 spec-generation 不兼容字段（`audioEmotion*`×11、`videoCameraMove*`、`promptTemplate*`、`generationMode/Type`、`count` vs `gencount`、`workflow*` 等）在 C0 裁决、C2 验证，不另开阶段。

## 6. 风险与硬约束

| 项 | 性质 | 说明 / 处置 |
| --- | --- | --- |
| agent 子集口径 | 机制已定，清单待 C2 落地 | 四类排除升格为门面投影契约已随 A1/B1 定稿；是否纳入 generation 不兼容字段（侦察报告 §3）属字段清单逐项确认，归 C2；由 `agentFields ⊆ programFields` 守卫（C2） |
| 三面 adapter 语义保留 | 中风险 | 三面写入口语义不同：`editProofs` / 读账本+审批 / `actor=system`；统一到 Command 内核时差异留在各自 adapter 前置门，不进内核协议（C1–C3）；守卫测试断言三面写点均经门面，actor 语义不丢 |
| 内核全局写锁 | 已裁决（C1） | `commands.Service.Execute` 有进程级 `s.mu.Lock()`（`commands/service.go:519`）串行化写入；**C1 裁决维持低频大批次不放宽 16ms**，无并发锁改造工作；频率策略由前端自控，压测有结论后再议 |
| 两套幂等键 | 迁移风险 | browser `MutationID`（`operations_apply.go:99-113`）vs 内核 `OperationID`（`commands/contracts.go:131-140`）；adapter 做 `MutationID → OperationID` 映射，canonical body 口径统一，不建双轨（C1） |
| 字段声明不重建 | 硬约束 | `capability.Field`（`capability/field_contract.go:36-68`）是唯一声明；门面只做可见性 / 可编辑性投影，禁止第二张字段表；可见面声明用于写准入与读面收窄，不再用于 patch 裁剪 |
| 契约号同批 | 发布风险 | 门面签名变化会触发 schemaVersion / 指纹 / 字节预算联动，漏同步即 CI 红灯（C5） |
| 基线红灯 | 既有 | 当前分支已有若干基线失败（见前轮日志），收口时须用干净 worktree 对照，不误判为本轮回归 |

## 7. 可回溯命令清单

```bash
cd "F:/Trae projects/open-ai-canvas"
git log -2 --oneline && git status --short
rg -n "UpsertCanvasProject|SaveAgentCanvasWrite|projectCanvasWrite" backend --glob '*.go'
rg -n "AgentDescriptor|AgentFieldExclusions|AgentResolve" backend --glob '*.go'
rg -n "buildCanvasOperations|CanvasOperation" web/src --glob '*.ts' --glob '*.tsx'
rg -n "browserLeaseHolder|agentLeaseHolder|actorKind|CanvasChangeActor" backend/internal --glob '*.go'
rg -n "facade.Facade|canvasCommandFacadeFor" backend/internal/app --glob '*.go'
# 统一 CRUD 基座核对
rg -n "commands.Service.Execute|CommandReceipt|Receipt.Changes|AfterCommit" backend/internal/canvas --glob '*.go'
rg -n "s\.mu\.Lock\(\)|OperationID|MutationID" backend/internal/canvas backend/internal/app --glob '*.go'
rg -n "FreshnessPort|CANVAS_READ_LEDGER|fail.closed|failClosed" backend/internal --glob '*.go'
```

**本文边界**：只修改本设计文档，未改生产代码 / 测试 / 其他文档（含并发 session 正在改的 `cloud_agent_canvas_command.go`、`cloud_agent_canvas_command_write.go`、`local-first-agent-product-plan.md`）；未提交、未 push。
