# 云端 Agent 284 文件四向分流清单（Phase 2 · Stage 1 · W-E0）

> **现状校正（2026-12-11）**：本文是 2026-12-08 的 284 文件四向分流清单，作为历史分流依据保留。清单中的 `backend/internal/app/cloud_*`、`agent_*` 文件均已迁出，`internal/app` 已删除（step 18，`9aada8da2`）；实际落点以 `backend/internal/agent/**`（Agent 运行时）与各业务域/能力包为准，不再逐文件对应本文行数。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-08
> 坐标：worktree `.waves/phase2-we0-agent`，分支 `codex/phase2-we0-agent`，基线 `218d78a9b2c2f6dc72aeab88329d3fe2b97ecc2d`
> 范围：`backend/internal/app` 生产文件（不含 `_test.go`）中 `cloud_*` 261 个 + `agent_*` 23 个，共 284 个 / 63,685 行
> 方法：逐文件读取 import 块、导出符号与调用点后归类；行数取当前工作树实际值
> 边界：本清单只做审计与分流，不搬迁实现；本片 `internal/app` 保持只读

---

## 0. 使用方式（接手者无需聊天历史）

1. 先按方向建包骨架和端口，再按第 4 节“分批建议”逐批搬迁；每批只动一个簇，保持 `go build ./internal/... ./cmd/server` 可编译。
2. **B 方向不是“搬进 agent”**：先把文件落到 `internal/canvas` 或 `internal/drama`，再由域包实现 `CanvasContextPort` / `ToolExecutorPort` 注入 `internal/agent`。
3. **C 方向先确认能力包契约**：能力包缺少公开类型/函数时，先在能力包补契约（0→1），再从 app 搬迁；不要在 agent 里复制一份。
4. **A 方向先抽端口**：`repository` / `platform` 不是 agent 的合法依赖；先定义 `Store` / `Policy` 端口（参考 `internal/ark/service.go` 的 `Store`），再由组合根注入。
5. **D 方向不建新包**：随 `cmd/server` 直装、task 控制面收尾和 `internal/app` 清零一起删除或改写。

## 1. 终审红线（先看这一节）

- **禁止**把 `cloud_agent_canvas*`（32 个）、`cloud_agent_previs*`（24 个）、`cloud_agent_storyboard*`（15 个）直接放进 `internal/agent/`。它们携带画布节点、分镜行、预演镜头等业务实体，直接平移会立刻触发 O3 `agent -> business_domain` 红灯。
- `internal/agent` 对 `business_domain`（`canvas`、`drama`、`shortplay`、`creationplatform`、`ecommerce*`、`platform`）**零豁免**；A 方向文件若残留这些类型，必须先把该部分拆回 B 或抽成端口。
- `repository` 不是 A/C 的合法依赖；迁移前先抽 `Store` 端口。`platform` 属于 `business_domain`，A/C 需要运行时策略时用消费侧 `Policy` 端口。
- `internal/app` 的 284 文件在本阶段只减不增；搬迁时优先“整文件移动 + 包名替换”，不要在原文件里继续加业务分支。

## 2. 四向定义与总量

| 方向 | 定义 | 目标包 | 文件数 | 行数 | 占比（文件） |
| --- | --- | --- | ---: | ---: | ---: |
| A | 零产品线语义的运行时、Harness、上下文、队列、策略与工具骨架 | `internal/agent/*` | 127 | 27,728 | 44.7% |
| B | 直接携带画布/分镜/预演/角色/节点等业务实体 | `internal/canvas`、`internal/drama` | 113 | 27,415 | 39.8% |
| C | 可被非 Agent 接口复用的媒体/生成/模型/视觉/素材能力 | `internal/{assets,generation,storage,provider,providercatalog,logicalmodel,tools}` | 36 | 7,369 | 12.7% |
| D | 残余清理、身份/权限装配、task 控制面接线、legacy 清退 | `cmd/server` + `task` 控制面 + 删除 | 8 | 1,173 | 2.8% |
| **合计** | | | **284** | **63,685** | **100%** |

### 2.1 与专题 E 计划表的差异

- 专题 E §2 的 `cloud_agent_canvas*` 单列 32 个；本清单把另外 24 个**直接读写画布文档、节点、连线、看板、表格**的文件也归入 canvas 簇，合计 56 个。这样 A 方向不会残留画布类型，避免 Stage 2 再拆一次。
- 专题 E §2 的 `read`（6）与 `tool`（14）是“通用骨架”口径；本清单把其中直接依赖 `canvas/*` 的 `read_set`、`reference_read`、`tool_contracts`、`tool_repair`、`content`、`approval_preview` 归入 B，A 实际为 127 个（略高于 100–120 的计划区间）。
- `generation` 专题 E 记 2 个；本清单把 `generation_contract`、`generations`、`prepared_media`、`video_operation` 4 个归入 C。

## 3. 方向 B · 子簇（先落域包，再注入 agent）

| 子簇 | 文件数 | 行数 | 目标 | 说明 |
| --- | ---: | ---: | --- | --- |
| canvas 画布 | 56 | 14,331 | internal/canvas（+ canvas/agentadapter） | 含 32 个 cloud_agent_canvas* + 24 个画布辅助文件 |
| previs 预演 | 24 | 5,582 | internal/canvas / internal/drama | 禁止进 internal/agent |
| storyboard 分镜 | 15 | 3,968 | internal/canvas / internal/drama | 禁止进 internal/agent |
| node 节点字段 | 9 | 1,435 | internal/canvas / internal/drama | 按实际产品域核对 |
| director 导演 | 4 | 782 | internal/canvas / internal/drama | 按实际产品域核对 |
| character 角色 | 2 | 550 | internal/canvas / internal/drama | 按实际产品域核对 |
| drawing 绘图 | 2 | 662 | internal/canvas / internal/drama | 按实际产品域核对 |
| drama 短剧读取 | 1 | 105 | internal/drama | 按实际产品域核对 |

## 4. 分批建议

### 4.1 A 方向（127 个）

| 批次 | 范围 | 文件数 | 前置条件 | 退出条件 |
| --- | --- | ---: | --- | --- |
| A1 | `pi*` + `run*` | 21 | agentcontext/agentreceipt 过渡包先合并；Store 端口；ToolRegistry 契约 | Harness 适配与运行循环在新包编译；app 对应文件删除 |
| A2 | `context*` + `conversation*` + `memory*` | 12 | `agentmemory/document` 合并；上下文预算纯规则先下沉 | 上下文/会话/记忆不 import app |
| A3 | `tool*` + `capability*` + `preset*` + `skill*` | 25 | `tools`/`skills` 公开契约；ToolExecutorPort | 工具选择/编译/回执不依赖 canvas 类型 |
| A4 | `prewarm*` + `interjection*` + `read*` | 12 | 读账本/读集端口；缓存策略 | 读路径不 import canvas 包 |
| A5 | `agent_*` 运行态 20 个 | 20 | Store 端口；Task 控制面契约；platform ScopeResolver | 调度/队列/唤醒/工作区不 import repository/platform |
| A6 | 其余 runtime 骨架（checkpoint/contract/runtime/stream/stop 等） | 37 | 先 A1–A5 的端口稳定 | `internal/agent` 对 business_domain 零 import |

### 4.2 B 方向（113 个）

| 批次 | 范围 | 文件数 | 前置条件 | 退出条件 |
| --- | --- | ---: | --- | --- |
| B1 | `cloud_agent_canvas*` + `agent_canvas_runtime` | 33 | `internal/canvas` 先有 Agent 适配器骨架 | 画布命令/读取/渲染在 canvas 内编译 |
| B2 | 其余 canvas 辅助（approval/board/table/copy/undo/layout 等） | 23 | B1 的 CanvasPort 稳定 | 不再有 canvas 类型留在 app/agent |
| B3 | `previs*` | 24 | `internal/drama` 预演子包与镜头模型 | 预演读写走 drama，agent 只拿端口 |
| B4 | `storyboard*` | 15 | `internal/drama` 分镜子包 + task 绑定 | 分镜生成/回写走 drama/task |
| B5 | node/drawing/character/director/drama_read | 18 | 按实际域归属核对（canvas vs drama） | 归属确定并编译 |

### 4.3 C 方向（36 个）

| 批次 | 范围 | 文件数 | 前置条件 | 退出条件 |
| --- | --- | ---: | --- | --- |
| C1 | `media*` | 17 | `generation`/`assets`/`storage` 契约；task 控制面 | 媒体提交/审批/回执走能力包 |
| C2 | `model*` | 6 | `logicalmodel`/`providercatalog` 目录契约 | 模型选择/意图不依赖 agent 状态机 |
| C3 | `vision*` + `agent_scoped_images` + `agent_web_search` | 7 | `tools`/`provider` 视觉与搜索契约 | 视觉批处理可被非 Agent 调用 |
| C4 | `generation*` + `video_operation` + `prepared_media` | 4 | `generation` 合同编解码 | 生成合同不 import canvas |
| C5 | `asset_binding` + `selection_access` | 2 | `assets` 素材组访问契约 | 素材绑定/选择走 assets |

### 4.4 D 方向（8 个）

| 批次 | 范围 | 文件数 | 前置条件 | 退出条件 |
| --- | --- | ---: | --- | --- |
| D1 | `task_enqueue` + `task_facts` + `user_errors` | 3 | task 控制面 `ControlService` + binding | cloud agent 提交统一走 task |
| D2 | `principal` + `permission` + `business` | 3 | authz Factory + canvas/drama 授权契约 | 身份/权限只在基础层铸造 |
| D3 | `call_limits` + `retirement` | 2 | platform 策略端口；legacy 运行清退 | 无 app 内联策略/清退逻辑 |

## 5. 逐文件清单

> “关键依赖”只列会影响搬迁的 internal 包；“搬迁前置”由 import 与方向共同推导，标注“无跨域依赖”的文件仍受方向红线约束。


### 方向 A · 迁入 `backend/internal/agent/`（通用 Agent 运行时）

> 目标：internal/agent/{runtime,pi,context,memory,profiles,receipt,queue,scheduler,tools}；共 127 个 / 27,728 行

子簇：runtime 骨架 43、pi 16、tool 14、conversation 5、skill 5、prewarm 5、read 5、run 5、context 4、capability 3、preset 3、memory 3、message 2、scheduler 2、worker 2、interjection 2、definition 1、platform 1、scope 1、shared 1、task 1、wake 1、watchdog 1、workspace 1

| 文件 | 行数 | 方向 | 关键依赖 | 搬迁前置条件 |
| --- | ---: | --- | --- | --- |
| `cloud_agent_usage_anchor.go` | 263 | A | platform, repository | 迁 internal/agent；Store 端口 + PlatformPolicy 端口 |
| `agent_capabilities_view.go` | 249 | A | agentprofiles | 迁 internal/agent；过渡 agent* 包合并 |
| `agent_context_policy.go` | 70 | A | agentprofiles | 迁 internal/agent；过渡 agent* 包合并 |
| `agent_definition_registry.go` | 174 | A | agentprofiles | 迁 internal/agent；过渡 agent* 包合并 |
| `agent_generation_continuation.go` | 288 | A | repository | 迁 internal/agent；Store 端口 |
| `agent_message_dispatch.go` | 270 | A | repository | 迁 internal/agent；Store 端口 |
| `agent_message_queue.go` | 579 | A | repository, skills | 迁 internal/agent；Store 端口 + 能力包接口 |
| `agent_platform_scope.go` | 68 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `agent_run_context.go` | 354 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `agent_scheduler_policy.go` | 141 | A | platform, repository | 迁 internal/agent；Store 端口 + PlatformPolicy 端口 |
| `agent_scheduler.go` | 384 | A | repository | 迁 internal/agent；Store 端口 |
| `agent_scope_memory.go` | 95 | A | agentmemory, agentmemory/document, repository | 迁 internal/agent；Store 端口 + 过渡 agent* 包合并 |
| `agent_shared_preferences.go` | 70 | A | repository | 迁 internal/agent；Store 端口 |
| `agent_skills_bridge.go` | 11 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `agent_task_admission.go` | 22 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `agent_tool_catalog.go` | 122 | A | tools | 迁 internal/agent；能力包接口 |
| `agent_tool_registry.go` | 299 | A | tools | 迁 internal/agent；能力包接口 |
| `agent_wake_notify.go` | 260 | A | repository | 迁 internal/agent；Store 端口 |
| `agent_watchdog.go` | 60 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `agent_worker_auth.go` | 52 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `agent_workspace.go` | 87 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_anchor.go` | 109 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_batch_tool_compile.go` | 52 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_capability_budget.go` | 99 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_capability_discovery.go` | 60 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_capability_snapshot.go` | 79 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_checkpoint.go` | 231 | A | agentcontext | 迁 internal/agent；过渡 agent* 包合并 |
| `cloud_agent_compaction_history.go` | 77 | A | agentcontext | 迁 internal/agent；过渡 agent* 包合并 |
| `cloud_agent_completion.go` | 383 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_context_budget.go` | 305 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_context_compaction.go` | 495 | A | agentcontext, repository | 迁 internal/agent；Store 端口 + 过渡 agent* 包合并 |
| `cloud_agent_context_frame.go` | 103 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_context_pressure.go` | 479 | A | agentcontext | 迁 internal/agent；过渡 agent* 包合并 |
| `cloud_agent_continuation.go` | 230 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_contract.go` | 491 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_conversation_identity.go` | 33 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_conversation_message.go` | 26 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_conversation_request.go` | 114 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_conversation.go` | 508 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_conversations.go` | 233 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_empty_output.go` | 64 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_event_store.go` | 142 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_harness_segments.go` | 26 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_history_tools.go` | 107 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_interjection_withdraw.go` | 58 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_interjection.go` | 244 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_internal_selection.go` | 116 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_json.go` | 182 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_legacy_history.go` | 42 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_main_session_preset.go` | 269 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_memory_admin.go` | 33 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_memory_document_api.go` | 48 | A | agentmemory/document | 迁 internal/agent；过渡 agent* 包合并 |
| `cloud_agent_memory_document.go` | 71 | A | agentmemory, agentmemory/document | 迁 internal/agent；过渡 agent* 包合并 |
| `cloud_agent_native_skills.go` | 257 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_output_recovery.go` | 49 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_parent.go` | 31 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_pi_arguments.go` | 151 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_bridge.go` | 510 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_checkpoint.go` | 529 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_compaction_source.go` | 463 | A | agentcontext | 迁 internal/agent；过渡 agent* 包合并 |
| `cloud_agent_pi_compaction.go` | 451 | A | agentcontext, repository | 迁 internal/agent；Store 端口 + 过渡 agent* 包合并 |
| `cloud_agent_pi_historical_images.go` | 143 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_pi_model_step.go` | 443 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_native_compaction.go` | 490 | A | agentcontext, repository | 迁 internal/agent；Store 端口 + 过渡 agent* 包合并 |
| `cloud_agent_pi_native_preparation.go` | 200 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_pi_receipt_history.go` | 175 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_pi_recovery.go` | 110 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_skill_file.go` | 187 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_snapshot.go` | 68 | A | skills | 迁 internal/agent；能力包接口 |
| `cloud_agent_pi_tool_batch.go` | 348 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_turn.go` | 333 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_pi_vision_tail.go` | 233 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_plan.go` | 456 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_policy.go` | 225 | A | prompts | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_preflight.go` | 254 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_preset_admission.go` | 88 | A | skills | 迁 internal/agent；能力包接口 |
| `cloud_agent_preset_tools.go` | 183 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_prewarm_admission.go` | 76 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_prewarm_failure.go` | 138 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_prewarm_program.go` | 398 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_prewarm_support.go` | 10 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_prewarm.go` | 457 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_prompt_context.go` | 65 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_read_cache.go` | 197 | A | platform, repository | 迁 internal/agent；Store 端口 + PlatformPolicy 端口 |
| `cloud_agent_read_ledger_verify.go` | 116 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_read_ledger.go` | 465 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_read_tool.go` | 364 | A | identity, repository, task | 迁 internal/agent；Store 端口 + Canvas 端口/适配器 + Task 控制面契约 + Identity/Authz 契约 |
| `cloud_agent_read_views.go` | 97 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_recovery.go` | 227 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_request_validate.go` | 156 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_run_control.go` | 355 | A | repository | 迁 internal/agent；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_run_create.go` | 578 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_run_output.go` | 217 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_run_scope.go` | 16 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_run_state.go` | 35 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_runtime_validate.go` | 363 | A | platform, prompts | 迁 internal/agent；PlatformPolicy 端口 |
| `cloud_agent_runtime.go` | 578 | A | agentcontext, observability, repository | 迁 internal/agent；Store 端口 + Canvas 端口/适配器 + 过渡 agent* 包合并 + 能力包接口 |
| `cloud_agent_sdk.go` | 104 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_skill_preset.go` | 380 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_skill_selection.go` | 405 | A | skills | 迁 internal/agent；能力包接口 |
| `cloud_agent_skill_snapshot.go` | 127 | A | skills | 迁 internal/agent；能力包接口 |
| `cloud_agent_skill_usage.go` | 216 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_step_hash.go` | 5 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_step_timeout.go` | 55 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_stop_reason.go` | 332 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_stream.go` | 83 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_strict_tools.go` | 130 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_stuck.go` | 84 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_tool_categories.go` | 130 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tool_compile.go` | 338 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tool_dispatch.go` | 579 | A | observability, repository | 迁 internal/agent；Store 端口 + Canvas 端口/适配器 + 能力包接口 |
| `cloud_agent_tool_error_class.go` | 246 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_tool_feedback.go` | 380 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tool_loadout.go` | 83 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tool_preflight.go` | 267 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tool_receipt.go` | 273 | A | agentreceipt, repository, task | 迁 internal/agent；Store 端口 + Task 控制面契约 + 过渡 agent* 包合并 |
| `cloud_agent_tool_refresh.go` | 55 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_tool_result.go` | 219 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_tool_schema.go` | 524 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tool_text.go` | 57 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_tools_memory.go` | 128 | A | agentmemory/document, repository | 迁 internal/agent；Store 端口 + 过渡 agent* 包合并 |
| `cloud_agent_tools.go` | 565 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_working_context.go` | 142 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_write_approval.go` | 293 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent.go` | 472 | A | — | 迁 internal/agent；无跨域依赖，可直接平移 |
| `cloud_agent_edit_lease.go` | 55 | A | repository | 迁 internal/agent；Store 端口 |
| `cloud_agent_worker_recovery.go` | 289 | A | repository | 迁 internal/agent；Store 端口 |

### 方向 B · 归位业务域（`canvas` / `drama`）

> 目标：internal/canvas、internal/drama（含 agent 适配器）；共 113 个 / 27,415 行

| 文件 | 行数 | 方向 | 关键依赖 | 搬迁前置条件 |
| --- | ---: | --- | --- | --- |
| `agent_canvas_runtime.go` | 95 | B | canvas/commands, identity, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 + Identity/Authz 契约 |
| `cloud_agent_approval_preview.go` | 447 | B | canvas/capability, canvas/layout, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_arrange_modes.go` | 77 | B | canvas/layout | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_asset_usage.go` | 72 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_batch_table.go` | 499 | B | canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_board.go` | 579 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_canvas_cli_tool.go` | 196 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_cli.go` | 261 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_canvas_command_copy.go` | 182 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_command_delivery.go` | 70 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_command_facade_adapter.go` | 482 | B | canvascommand, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_command_filters.go` | 81 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_command_freshness.go` | 96 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_command_write.go` | 451 | B | canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_command.go` | 483 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_commandrun.go` | 231 | B | canvascommand, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_delivery_coverage.go` | 52 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_events.go` | 206 | B | canvas/commands, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_facade_execute.go` | 88 | B | canvascommand, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_field_codec.go` | 115 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_field_index.go` | 430 | B | assets, canvas/capability | 归 B 域包；Canvas 端口/适配器 + 能力包接口 |
| `cloud_agent_canvas_field_write.go` | 347 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_generate.go` | 429 | B | canvascommand | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_new_receipt.go` | 95 | B | agentreceipt, canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 + 过渡 agent* 包合并 |
| `cloud_agent_canvas_page_delivery.go` | 73 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_page.go` | 555 | B | canvas/mediaversions, canvas/references, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_path.go` | 486 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_preset.go` | 209 | B | canvas/references, canvas/submappreset | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_projected_write.go` | 35 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_read.go` | 532 | B | canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_reference_write.go` | 396 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_render.go` | 129 | B | canvas/document | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_run_inputs.go` | 215 | B | canvas/contract | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_canvas_run.go` | 416 | B | canvas/contract, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_shell_bridge.go` | 136 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_canvas_state.go` | 354 | B | canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_canvas_summary.go` | 175 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_canvas_write_context.go` | 16 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_connections.go` | 428 | B | canvas/capability, canvas/connection, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_content.go` | 164 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_copy.go` | 400 | B | canvas/references | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_generation_references.go` | 7 | B | canvas/references | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_graph_policy.go` | 21 | B | canvas/connection | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_layout.go` | 361 | B | canvas/layout, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_mutation.go` | 86 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_operation_order.go` | 20 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_operations.go` | 248 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_presence.go` | 104 | B | canvas | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_read_set.go` | 582 | B | canvas/capability, canvas/contract, canvas/relation | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_reference_read.go` | 141 | B | canvas/references, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_table_state.go` | 451 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_tldraw_validation.go` | 373 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_tool_contracts.go` | 262 | B | canvas/contract, canvas/references | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_tool_repair.go` | 311 | B | canvas/commands, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_undo.go` | 410 | B | canvas/commands, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_write_policy.go` | 171 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_character_create.go` | 315 | B | canvas/layout, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_character.go` | 235 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_director_freshness.go` | 51 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_director_preview_list.go` | 46 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_director_preview.go` | 174 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_director_tool.go` | 511 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_drama_read.go` | 105 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_drawing_edit.go` | 323 | B | assets | 归 B 域包；能力包接口 |
| `cloud_agent_drawing.go` | 339 | B | assets, repository | 归 B 域包；Store 端口 + 能力包接口 |
| `cloud_agent_node_field_capability.go` | 153 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_node_field_image.go` | 447 | B | protocol | 归 B 域包；能力包接口 |
| `cloud_agent_node_field_projection.go` | 188 | B | canvas/capability, protocol, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 + 能力包接口 |
| `cloud_agent_node_field_support_extra.go` | 83 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_node_field_write.go` | 126 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_node_model_preview.go` | 56 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_node_model_read.go` | 133 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_node_model.go` | 183 | B | canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_nodes.go` | 66 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_previs_array.go` | 246 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_camera_recipes.go` | 319 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_camera.go` | 427 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_catalog.go` | 280 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_dispatch_camera.go` | 131 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_dispatch_lights.go` | 151 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_dispatch_objects.go` | 97 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_dispatch_shots.go` | 178 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_dispatch.go` | 60 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_fields.go` | 353 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_previs_mutation_motion.go` | 83 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_object.go` | 305 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation_prepare.go` | 230 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_previs_mutation_validate.go` | 326 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_mutation.go` | 481 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_previs_params.go` | 130 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_path_set.go` | 241 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_path_validate.go` | 20 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_path.go` | 540 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_position.go` | 25 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_review.go` | 204 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs_scene_update.go` | 14 | B | canvas/previs | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_previs_travel.go` | 304 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_previs.go` | 437 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_storyboard_assets.go` | 201 | B | canvas/capability, canvas/references | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_storyboard_contract.go` | 113 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_storyboard_edges.go` | 158 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_storyboard_generation.go` | 436 | B | canvas/capability, canvas/commands, canvas/contract, canvas/mediaversions, canvas/references, identity, repository, task/canvasbinding | 归 B 域包；Store 端口 + Canvas 端口/适配器 + Task 控制面契约 + Identity/Authz 契约 |
| `cloud_agent_storyboard_models.go` | 195 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_storyboard_prompt.go` | 25 | B | canvas/contract, canvas/references | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_storyboard_read.go` | 459 | B | canvas/capability, canvas/references, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_storyboard_receipt.go` | 198 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_storyboard_recovery.go` | 197 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_storyboard_references.go` | 206 | B | canvas/capability, canvas/references, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_storyboard_revision.go` | 175 | B | repository | 归 B 域包；Store 端口 |
| `cloud_agent_storyboard_row_ids.go` | 35 | B | — | 归 B 域包；无跨域依赖，可直接平移 |
| `cloud_agent_storyboard_split.go` | 416 | B | canvas/commands, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_storyboard_workflow.go` | 560 | B | canvas/capability | 归 B 域包；Canvas 端口/适配器 |
| `cloud_agent_storyboard.go` | 594 | B | canvas/capability, repository | 归 B 域包；Store 端口 + Canvas 端口/适配器 |

### 方向 C · 归位通用能力（capability）

> 目标：internal/{assets,generation,storage,provider,providercatalog,logicalmodel,tools}；共 36 个 / 7,369 行

| 文件 | 行数 | 方向 | 关键依赖 | 搬迁前置条件 |
| --- | ---: | --- | --- | --- |
| `cloud_agent_asset_binding.go` | 232 | C | assets, repository | 归能力包；Store 端口 + 能力包接口 |
| `cloud_agent_selection_access.go` | 38 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_generation_contract.go` | 95 | C | canvas/contract | 归能力包；Canvas 端口/适配器 |
| `cloud_agent_generations.go` | 457 | C | canvas/commands, repository | 归能力包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_prepared_media.go` | 293 | C | canvas/contract, canvas/mediaversions, repository | 归能力包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_video_operation.go` | 77 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_media_approval.go` | 207 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_media_batch_approval.go` | 97 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_media_batch_completion.go` | 118 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_media_batch_control.go` | 275 | C | canvas/layout, repository | 归能力包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_media_batch_lifecycle.go` | 11 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_media_batch_runner.go` | 227 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_media_batch_submission.go` | 209 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_media_batch.go` | 417 | C | canvas/contract | 归能力包；Canvas 端口/适配器 |
| `cloud_agent_media_call.go` | 214 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_media_catalog.go` | 41 | C | canvas/contract | 归能力包；Canvas 端口/适配器 |
| `cloud_agent_media_defaults.go` | 153 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_media_options.go` | 18 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_media_preparation.go` | 211 | C | identity | 归能力包；Identity/Authz 契约 |
| `cloud_agent_media_prompt.go` | 84 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_media_receipts.go` | 130 | C | canvas/commands, repository | 归能力包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_media_versions.go` | 152 | C | canvas/mediaversions, repository | 归能力包；Store 端口 + Canvas 端口/适配器 |
| `cloud_agent_media.go` | 655 | C | canvas/mediaversions, creationplatform, repository | 归能力包；Store 端口 + Canvas 端口/适配器 + 业务域契约 |
| `cloud_agent_model_catalog_view.go` | 346 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_model_intent.go` | 236 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_model_query.go` | 336 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_model_receipt_tokens.go` | 120 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_model_selection_token.go` | 159 | C | repository | 归能力包；Store 端口 |
| `cloud_agent_model_selection.go` | 265 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `agent_scoped_images.go` | 94 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `agent_web_search.go` | 117 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_vision_batch.go` | 12 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_vision_projection.go` | 139 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_vision_retry.go` | 33 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_vision_size.go` | 12 | C | — | 归能力包；无跨域依赖，可直接平移 |
| `cloud_agent_vision.go` | 1089 | C | repository | 归能力包；Store 端口 |

### 方向 D · 残余清理与组合根收尾

> 目标：cmd/server、task 控制面、删除/改写；共 8 个 / 1,173 行

| 文件 | 行数 | 方向 | 关键依赖 | 搬迁前置条件 |
| --- | ---: | --- | --- | --- |
| `cloud_agent_business.go` | 71 | D | — | 随组合根/控制面收尾；随控制面收尾改写（不直接平移） |
| `cloud_agent_principal.go` | 223 | D | authz, canvas/commands, identity, repository, taskadapters/canvas | 随组合根/控制面收尾；Store 端口 + Canvas 端口/适配器 + Task 控制面契约 + Identity/Authz 契约 |
| `cloud_agent_retirement.go` | 93 | D | repository | 随组合根/控制面收尾；Store 端口 |
| `cloud_agent_call_limits.go` | 80 | D | platform | 随组合根/控制面收尾；PlatformPolicy 端口 |
| `cloud_agent_task_facts.go` | 17 | D | repository, task | 随组合根/控制面收尾；Store 端口 + Task 控制面契约 |
| `cloud_agent_task_enqueue.go` | 403 | D | repository | 随组合根/控制面收尾；Store 端口 |
| `cloud_agent_user_errors.go` | 110 | D | task | 随组合根/控制面收尾；Task 控制面契约 |
| `cloud_agent_permission.go` | 176 | D | repository | 随组合根/控制面收尾；Store 端口 |

## 6. 迁移顺序与回滚

1. **先 A 后 B/C？不**：先做 B1/B3/B4 的域包骨架，再做 A1–A5。理由：A 的端口需要域包提供实现，否则只能在 agent 里复制业务类型。
2. **C 可与 A 并行**：C1–C5 只依赖能力包契约，不依赖 agent；先落 C 能减少 A 的媒体/模型耦合。
3. **D 最后**：D 的 task 接线依赖 A5 的调度端口和 B 的域适配器；D 完成后再删 app 文件。
4. **回滚**：每批保持“新包编译 + app 旧文件保留”双路径，直到该簇全部迁完；回滚只回滚该批 commit，不触碰其他方向。

## 7. 未完成债务

| ID | 现象 | 影响 | 退出阶段 |
| --- | --- | --- | --- |
| CLOUD-MANIFEST-01 | A 方向 127 个，略高于计划 100–120 | Stage 2 的 W-E1 工作量比预估多约 7 个文件 | Stage 2 启动前复核 A1–A6 批次 |
| CLOUD-MANIFEST-02 | B 的 canvas 簇含 24 个非 `cloud_agent_canvas*` 文件 | 需要逐文件确认归 canvas 还是 drama | B2 开工前 |
| CLOUD-MANIFEST-03 | C 的 `media` 17 个仍直连 repository/task | 迁移前需先抽 Store/Task 端口 | C1 开工前 |
| CLOUD-MANIFEST-04 | D 的 `task_enqueue` 403 行是控制面收尾的最大单文件 | 需要与 task 控制面负责人对齐契约 | D1 开工前 |
