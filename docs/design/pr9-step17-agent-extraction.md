# PR #9 Step 17：Agent 运行时与业务工具抽取

> **现状校正（2026-12-11）**：本文是 step 17 的施工记录，保留当日边界与数字，不随代码漂移回改。
> 已过时：首段「不能以 app≤45 作为停止条件」的约束——`internal/app` 已于 step 18 删除，该目标已达成；下文所有「原 app 文件」列均为历史坐标，现文件在 `backend/internal/agent/**` 与各域包。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

起点：`2e5045c809d772839a1b377fccea19b7ca6e5975`。沿用 `.waves/pr9-composition-guard`，禁止 push；最终范围为本步全部 83 个原始源文件真实迁出，不能以 app≤45 作为停止条件；Pi/Run/Recovery/Context 与 Service 的后续边界和完整验收按主方最新总台账执行。

## 责任边界

| 组 | 原 app 文件 | 目标 owner | 核心约束 |
| --- | ---: | --- | --- |
| A | agent_* 20 | agent 能力、canvas、platform | 通用运行时不依赖业务域；业务授权和执行由组合根绑定 |
| B | Canvas / Director / Drama / Storyboard / Node / Undo / Read / WriteApproval 19 | canvas/agentadapter、drama | 画布 revision、读账本、租约、审批与同事务提交保留 |
| C | Media / Batch / Vision / Model Selection 17 | canvas 业务编排、assets、generation、logicalmodel | 媒体网络读取保持 assets 边界，任务/计费/写回不拆事务 |
| D | Conversation / Memory / EventStore / Prewarm / Skill / Permission / Tool 27 | agent 及对应能力包 | 请求 DTO 单一 owner；事件序列、技能冻结和上下文隔离保留 |

共享 Service、别名、基线与最终组合接线统一修改。各组只迁自己拥有的规则和状态；不新增整体 Service 副本，不将原实现挪到 Service 文件凑文件数。

## Checkpoint 写入

跨包公开边界仅用强类型 DTO 或 `json.RawMessage`。各操作使用最小状态视图，发布时只更新拥有的字段；不把局部视图序列化后覆盖完整 checkpoint。进程内临时状态不经 JSON 往返。

`agent/checkpointpatch` 对字段原值作比较，再原子形成候选 JSON；未触及字段通过 RawMessage 保留值（包括大整数），不保证字节排版或键序不变。它区分不存在、null、空数组和空对象。字段变化返回可识别 conflict，不发布部分结果；最终仍须使用原仓储 revision CAS，同一事务保存任务、计费、审批与回执。canonical 若在读取后变化，必须重载重算，不能用旧消息覆盖。

## 验证与退出条件

当前为施工记录，尚未完成迁移或验证。基线只删除失效项或下调，不新增、不迁移额度，不放宽 O3 / untyped_protocol_map / media_boundary。

本地提交后，在 VM3 的最终提交运行改动文件 gofmt、architecture/check-architecture-baseline 测试、跨版本基线检查、全仓 vet 与 build（并发 4）。全部迁移收口之前不执行业务测试、PG 或 SIGTERM 验收。完成后记录确切 commit、文件清单、基线变化及实测结果，通过 Agent HUD 回执。

## 最后独立别名复核与施工台账（2026-12-10）

别名与归属台账已完成本轮独立复核并冻结；主方仍在并行收口 app。本节不代表最终提交或完整验收。以下按当前符号重新查源，不依赖历史 gap 坐标。

### 确定已落地

- A14 冻结 thin glue 已归入语义相邻 core；A20 原文件删除由主方确认。无旧循环/channel 复活、整体 Service 副本或业务规则回迁。
- Canvas validation 组装已归 cmd host，app 公开 CanvasCommandValidation 方法/CanvasValidation 字段移除；模型工厂延迟解析并传入实际 tx，缺失依赖 fail closed。
- PiControl 公开返回 `(json.RawMessage,error)`，cmd/handler adapter 透传 Raw，保留终态 status-only 和活动态 null 字段语义。工具目录导出已为 Raw/error，命令接 Raw 排版。
- VMguard-pre1 两处 cmd→app 直接依赖已移除：operations 直用 `agent/pi.ParseLeaseOwner`；scoped-image 私有 cmd helper 复用 `canvasruntime.MediaReference` / `step17MediaCharacterHost`。两个旧 app wrapper 已删除。
- 主方反馈两个快照 cmd 编译通过；这是反馈的定向结果，不扩展为最终准确 HEAD 的全仓 build/vet/guard 或业务验收通过。

### 别名复核计数

范围为全部 `backend/internal/service/aliases_*.go`，按 AST 声明名称计数。

| 项目 | 数量 |
| --- | ---: |
| 类型别名 | 436 |
| var 再导出 | 76 |
| 常量声明项 | 100 |
| 合计 | 612 |
| 仍直指 app | 29 |
| 其余声明项 | 583 |
| 前次复核新增翻指 | 2 |
| 本次恢复复核新增翻指 | 0 |
| Step17 本 worker 前序16项加本轮累计 | 18 |

其余声明项包括前序各阶段已有 owner 导入面，不表示全部由本轮迁移。前序16项覆盖 capabilities/permission/skill usage、message、conversation、capability metadata 及已迁出三项 Pi alias。前次新增2项此次再次确认保持直指 owner：

| 符号 | 新 owner | 当前 app 同一性证据 |
| --- | --- | --- |
| `CloudAgentConversationRunPage` | `agent/sessionconversation.RunPage` | `backend/internal/app/cloud_agent_run_output.go` |
| `CloudAgentUndoResult` | `canvas/agentadapter/runops.UndoResult` | `backend/internal/app/cloud_agent_canvas_facade_execute.go` |

仅在 app 已确实成为新 owner 的类型 alias 时翻指。旧剩余不同类型不强翻；没有新 wrapper、baseline/O3/map 豁免。

### 剩余 app 别名完整台账

下列路径相对 `backend/internal/`，按符号记录最新归属，不固定并行修改中的行号。

| service 文件 | 符号 | 当前声明 | pending |
| --- | --- | --- | --- |
| `aliases_agent.go` | `CloudAgentPendingDirectorPreviewPage` | `app/cloud_agent.go` | Page/元素尚为独立 app 类型。 |
| `aliases_agent.go` | `CloudAgentRun` | `app/cloud_agent.go` | 运行视图仍由 app 持有。 |
| `aliases_agent.go` | `PiCheckpointMessageOutcome` | `app/cloud_agent_pi_checkpoint.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiNativeCompactionModelView` | `app/cloud_agent_pi_native_compaction.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiWorkerRecoveryView` | `app/cloud_agent_worker_recovery.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiAgentSnapshot` | `app/cloud_agent_pi_snapshot.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiContextCompactionCommit` | `app/cloud_agent_pi_compaction.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiContextCompactionStart` | `app/cloud_agent_pi_compaction.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiContextCompactionView` | `app/cloud_agent_pi_compaction.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiModelStepRequest` | `app/cloud_agent_pi_model_step.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiModelStepView` | `app/cloud_agent_pi_model_step.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiNativeCompactionComplete` | `app/cloud_agent_pi_native_compaction.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiNativeCompactionModelRequest` | `app/cloud_agent_pi_native_compaction.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiSkillFileRequest` | `app/cloud_agent_pi_skill_file.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiSkillReadPage` | `app/cloud_agent_pi_skill_file.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiToolBatchRequest` | `app/cloud_agent_pi_tool_batch.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiToolReceipt` | `app/cloud_agent_pi_tool_batch.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiTurnDecision` | `app/cloud_agent_pi_turn.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent.go` | `PiWorkerRecoveryRequest` | `app/cloud_agent_worker_recovery.go` | app 独立 Pi DTO，待 Step18 类型与状态所有权收口。 |
| `aliases_agent_tool_catalog.go` | `CloudAgentToolSchemaArtifact` | `app/cloud_agent_stream.go` | Raw 边界已完成；零参编译回调仍由 app 绑定。 |
| `aliases_agent_tool_catalog.go` | `CloudAgentToolCount` | `app/cloud_agent_stream.go` | 仍依赖 app 私有目录编译回调。 |
| `aliases_funcs.go` | `ErrTaskPrincipalUnavailable` | `app/service.go` | 保留 app 私有错误的 sentinel 身份。 |
| `aliases_funcs.go` | `ErrTaskPrincipalAccount` | `app/service.go` | 保留 app 私有错误的 sentinel 身份。 |
| `aliases_funcs.go` | `New` | `app/service.go` | 宿主构造仍在 app。 |
| `aliases_types.go` | `CloudAgentRunViewOptions` | `app/cloud_agent.go` | app 独立读取参数。 |
| `aliases_types.go` | `CloudAgentMediaSettings` | `app/cloud_agent_empty_output.go` | app 与 mediaflow 仍为独立命名类型。 |
| `aliases_types.go` | `CreateTaskRequest` | `app/service.go` | 仍含 app 私有提交权威，不等同 TaskIntent。 |
| `aliases_types.go` | `Service` | `app/service.go` | 整体宿主待 Step18 收口。 |
| `aliases_types.go` | `CloudAgentSupportedToolNames` | `app/cloud_agent_stream.go` | registry.SupportedNames 需 compile 回调，不能直接替换零参入口。 |

### 文件数、core 行数与待验

app 最终生产 Go 文件数、删除清单及最终提交 **待主方冻结后填写**；不沿用此前 59/62/73 等施工快照作为完成计数。用户当前反馈仍在继续删除；本轮不将动态数字写成最终值。

core glue 最终行数同样由主方在准确冻结提交上以 VM3 gofmt 结果确认。此前 snapshot、pi_arguments 接近 600 行，后续合入须继续检查余量；本轮只整理别名和文档，不修改或拆分 core，不把历史行数作为当前验收证据。

最终 pending：

1. 达到 app 文件退出门槛，核对删除路径的基线销账；不新增或转移额度。
2. 最终准确提交在 VM3 确认 gofmt 后文件 ≤600、新函数 ≤120 行/复杂度 ≤20；执行计划要求的架构、跨版本基线、build、vet。
3. 迁移收口后按既定顺序进行业务、PG、SIGTERM 验收，记录确切 commit、文件清单和结果。
4. Step18 收口剩余 Pi/Run/Recovery/Context、Service 和 app 导入面。

本次恢复复核已用 Python/tree-sitter 检查全部 aliases_*.go 语法及剩余 app 的真实声明：新增可安全翻指 0 项；前次2项 owner 直指仍保持。计数仍为 436 个类型别名、76 个 var 再导出、100 个常量声明项，共 612 项，剩余 app 引用 29 项。累计18项翻指不变。此次 alias 源码无需修改，仅更新本文档的最新符号归属与待主方填写项；完成后冻结。未运行 Go/gofmt/build/test/vet/SSH/commit/push，未声称最终编译、架构或业务验收通过。

## CLI 附加子任务：生产 owner 与真实 checkpoint codec

历史主方临时 freeze 建议已撤回，最终范围恢复 B19 全迁。原 `app/cloud_agent_canvas_cli.go` 已删除，不能将先前的 bounded 状态当作最终用户裁决。

`canvas/agentadapter/runops/cli_session.go` 负责会话归属、身份/请求构造与命令入口，`cli_checkpoint.go` 负责 Begin 的 calls/cursor/canonical 字段比较和 patch，复用既有 `DispatchCLI` 批准/派发规则。`runops/prewarm.go` 归集同源编译/只读验证及失败判定。cmd 独立 `step17_canvas_cli_host.go` 负责创建行、真实 IO 与 CAS；close 只回写 checkpoint/索引/journal/transcript 所有权字段，保留当前行 `ArchivedAt`、`ConversationArchived` 等控制字段，禁止整 row 覆盖。

真实 codec 位于 existing `cloud_agent_pi_receipt_history.go`，只桥接共享 checkpoint 编解码、令牌/批准投影及已有 dispatch；继续调用 `cloudAgentDecodeForExecution`、`cloudAgentApplyCheckpointChanges` 和 `cloudAgentSave`，Export 从 CAS 事务当前行 envelope 重新解码已提交 checkpoint/canonical，再由真实 cloudAgentSave 保存；不会用内存旧 state 覆盖 dispatch 或并发已提交更新。注册工具目录及初始状态薄投影在 existing `cloud_agent_stream.go`；prewarm/history 共享桥分别并入相邻 core，未将 CLI 会话/IO/Begin 规则搬入 core。

主方接线契约为 `svc.AgentCanvasCLIBindings() (runops.CLICodec, canvasruntime.CLIHost, error)`，工厂为 `newStep17CanvasCLI(repo *repository.Repository, codec runops.CLICodec, catalog canvasruntime.CLIHost) (*runops.CLI, error)`，Service 字段 `AgentCanvasCLI *runops.CLI`。原 Service 入口已改成 nil fail-closed 的字段转发。共享 Service/bootstrap 接线已在当前源码确认：Bindings → factory → 字段赋值，foundation 传回 error。初始化仅保存绑定，不提前调用目录/codec/model/task；VM3 编译及五项快速验证由主方执行。CLI owner 未改共享文件，未运行 Go/SSH/测试。Python 静态检查不替代编译/验收，最终 app 文件数与基线由主方更新。契约和逐文件归属见 `.local/step17-cli-bounded-handoff.md`（文件名保留，内容已更新为生产切换）。

本步最终范围仍为全部 83 个原始源文件真实迁出；不存在按 45 文件阈值停止的最终裁决。CLI 子任务不代报全局完成或 VM3 验收通过。

别名最终源码复核：`internal/service/aliases_*.go` 共 612 项（type 436、var 76、const 100），其中仍有 29 项引用 app；本轮无新增可安全翻指项。Pi/运行态类型仍仅 app 持有；CloudAgentMediaSettings 在 mediaflow 有同名结构，但 app 仍是独立 defined type，现有方法签名尚未统一，不能仅靠字段相同强翻。New/Service/CreateTaskRequest、工具目录编译函数及 task principal 哨兵保留当前权威。逐符号证据见 `.local/step17-cli-alias-final-audit.json`；不将同名视为类型统一，不修改共享 Service 或 owner 接口凑翻指。

## Step17 冻结清单与 Step18 接续

实际删除全部 83 个原始 app 生产文件，app 清单 119 → 36；handler_service_ratchet 保持 0。普通架构额度 242 → 228（删除14项，新增0、增长0），O3、媒体边界和迁移映射未放宽。

下列清单按 Step16 基准逐项对照磁盘，不能用低于45的阈值替代分组迁出范围。

```text
internal/app/agent_canvas_runtime.go
internal/app/agent_capabilities_view.go
internal/app/agent_context_policy.go
internal/app/agent_definition_registry.go
internal/app/agent_generation_continuation.go
internal/app/agent_message_dispatch.go
internal/app/agent_message_queue.go
internal/app/agent_platform_scope.go
internal/app/agent_scheduler.go
internal/app/agent_scheduler_policy.go
internal/app/agent_scope_memory.go
internal/app/agent_scoped_images.go
internal/app/agent_shared_preferences.go
internal/app/agent_tool_catalog.go
internal/app/agent_tool_registry.go
internal/app/agent_wake_notify.go
internal/app/agent_watchdog.go
internal/app/agent_web_search.go
internal/app/agent_worker_auth.go
internal/app/agent_workspace.go
internal/app/cloud_agent_canvas_cli.go
internal/app/cloud_agent_canvas_command_facade_adapter.go
internal/app/cloud_agent_canvas_commandrun.go
internal/app/cloud_agent_canvas_facade_execute.go
internal/app/cloud_agent_canvas_read.go
internal/app/cloud_agent_capability_budget.go
internal/app/cloud_agent_capability_snapshot.go
internal/app/cloud_agent_conversation.go
internal/app/cloud_agent_conversation_request.go
internal/app/cloud_agent_conversations.go
internal/app/cloud_agent_director_preview.go
internal/app/cloud_agent_director_preview_list.go
internal/app/cloud_agent_drama_read.go
internal/app/cloud_agent_edit_lease.go
internal/app/cloud_agent_event_store.go
internal/app/cloud_agent_generations.go
internal/app/cloud_agent_interjection.go
internal/app/cloud_agent_internal_selection.go
internal/app/cloud_agent_main_session_preset.go
internal/app/cloud_agent_media.go
internal/app/cloud_agent_media_approval.go
internal/app/cloud_agent_media_batch.go
internal/app/cloud_agent_media_batch_approval.go
internal/app/cloud_agent_media_batch_completion.go
internal/app/cloud_agent_media_batch_control.go
internal/app/cloud_agent_media_batch_runner.go
internal/app/cloud_agent_media_batch_submission.go
internal/app/cloud_agent_media_call.go
internal/app/cloud_agent_media_defaults.go
internal/app/cloud_agent_media_preparation.go
internal/app/cloud_agent_memory_admin.go
internal/app/cloud_agent_memory_document.go
internal/app/cloud_agent_model_intent.go
internal/app/cloud_agent_model_query.go
internal/app/cloud_agent_model_selection.go
internal/app/cloud_agent_model_selection_token.go
internal/app/cloud_agent_node_field_projection.go
internal/app/cloud_agent_node_model.go
internal/app/cloud_agent_permission.go
internal/app/cloud_agent_presence.go
internal/app/cloud_agent_preset_admission.go
internal/app/cloud_agent_prewarm.go
internal/app/cloud_agent_prewarm_admission.go
internal/app/cloud_agent_prewarm_support.go
internal/app/cloud_agent_principal.go
internal/app/cloud_agent_read_cache.go
internal/app/cloud_agent_read_tool.go
internal/app/cloud_agent_skill_preset.go
internal/app/cloud_agent_skill_selection.go
internal/app/cloud_agent_skill_snapshot.go
internal/app/cloud_agent_skill_usage.go
internal/app/cloud_agent_storyboard_generation.go
internal/app/cloud_agent_storyboard_models.go
internal/app/cloud_agent_storyboard_split.go
internal/app/cloud_agent_strict_tools.go
internal/app/cloud_agent_task_enqueue.go
internal/app/cloud_agent_tool_dispatch.go
internal/app/cloud_agent_tool_refresh.go
internal/app/cloud_agent_tools_memory.go
internal/app/cloud_agent_undo.go
internal/app/cloud_agent_video_operation.go
internal/app/cloud_agent_vision.go
internal/app/cloud_agent_write_approval.go
```

剩余36项如下，均交 Step18 完成清零；不得再顺延新步骤。

```text
internal/app/cloud_agent.go
internal/app/cloud_agent_business.go
internal/app/cloud_agent_context_budget.go
internal/app/cloud_agent_context_compaction.go
internal/app/cloud_agent_context_frame.go
internal/app/cloud_agent_context_pressure.go
internal/app/cloud_agent_contract.go
internal/app/cloud_agent_empty_output.go
internal/app/cloud_agent_output_recovery.go
internal/app/cloud_agent_pi_arguments.go
internal/app/cloud_agent_pi_checkpoint.go
internal/app/cloud_agent_pi_compaction.go
internal/app/cloud_agent_pi_historical_images.go
internal/app/cloud_agent_pi_model_step.go
internal/app/cloud_agent_pi_native_compaction.go
internal/app/cloud_agent_pi_receipt_history.go
internal/app/cloud_agent_pi_recovery.go
internal/app/cloud_agent_pi_skill_file.go
internal/app/cloud_agent_pi_snapshot.go
internal/app/cloud_agent_pi_tool_batch.go
internal/app/cloud_agent_pi_turn.go
internal/app/cloud_agent_pi_vision_tail.go
internal/app/cloud_agent_preflight.go
internal/app/cloud_agent_recovery.go
internal/app/cloud_agent_retirement.go
internal/app/cloud_agent_run_control.go
internal/app/cloud_agent_run_create.go
internal/app/cloud_agent_run_output.go
internal/app/cloud_agent_runtime.go
internal/app/cloud_agent_step_timeout.go
internal/app/cloud_agent_stream.go
internal/app/cloud_agent_stuck.go
internal/app/cloud_agent_usage_anchor.go
internal/app/cloud_agent_worker_recovery.go
internal/app/service.go
internal/app/service_exports.go
```

最后复审修复：审批草稿 mutation 使用外层当前 state recorder，避免另查询 row 的 journal 丢失；facade 草稿及资源租约全部成功后在同事务重读写后文档生成 media token；角色 definition 校验失败先返回原错误，避免空 Raw 解码 panic。CLI Close 从当前 CAS 行解码 canonical 并仅复制拥有列，保留归档控制字段。

三个读 factory 已由 cmd 真实注入：CanvasStateRead、CanvasReadRevision、BusinessRead；归属过滤、媒体版本 principal 与 shortplay 写端口绑定调用方仓储。公开边界保持强类型或 Raw JSON。部分 legacy 测试通过 test-only 适配保留断言，但裸 Service fixture 的生产同型注入仍需 Step18 在运行测试前补齐，不添加生产 fallback。

本地提交后仅在 VM3 对最终 HEAD 执行改动文件 gofmt、architecture/check-baseline 测试、跨版本 baseline、vet及build（p4）。当前文档不提前声明最终检查已通过；实测提交与日志由协调回执记录。Step18 在 app=0、service别名闭环后统一运行既定业务/PG/SIGTERM验收。
