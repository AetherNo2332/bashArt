# 专题 E · 第三顶级目录 `backend/internal/agent/`、`cloud_agent` 四向分流与 `app` 清零施工方案

> **现状校正（2026-12-11）**：本文是 2026-12-08 的施工方案快照，目标已达成：`backend/internal/agent/` 已建立（根包 3 个生产文件 + 45 个子包），`internal/app` 已删除（step 18，`9aada8da2`），`app_shrink_baseline.json` 为 `target:0` / `files:[]`。§3「`internal/app` 全量清零 624 → 0」与「剩余 224 文件处置映射」为当时计划，已完成。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)，验证口径见 [验证手册](./verification-playbook-2026-12-11.md)。

> 日期：2026-12-08
> 分支：`codex/phase2-o3-de`（基线 `c231578e6`）
> 上游裁决：[agent-cloudagent-capability-split-audit-2026-12-07.md](./agent-cloudagent-capability-split-audit-2026-12-07.md) §9.3、§11、§12.4–§12.5（**F1–F5**）；其中 **F1 已被 2026-12-09 裁决取代**，见 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md)（§1 第 1 条已更新，F2–F5 不变）
> 前置依赖：**O3 能力包依赖方向守卫（Stage 0）已合入**；与专题 D 在文件级写集严格隔离下可分段并发，最终装配段依赖专题 D

---

## 1. 不可动摇的终审边界（F1–F5 对齐）

本专题严格执行 `7722c3c63` §12 的五项终审裁决：

1. **F1（工具编排不分裂）——12-09 裁决已翻转口径**：旧 F1 要求“平台全集超集 + 编译期静态配方（`TOOL_SCHEMA.json` v31 + byte-hash 缓存）”，并**禁止**为 `canvas`/`drama`/`ecommerce` 新造独立 tool schema 变体或覆盖规则（历史口径，保留作演进轨迹）。**现行口径**：平台全集不存在，改为**每个业务域一份域级 tool 全集**，域下具体事务从所属域全集**选级**，且**允许域包自带 schema 变体**；配方按域组织、缓存键按域隔离、schema 导出与比对按域拆分。工具编排“不分裂”的稳定性目标不变，但手段从“共享平台全集”改为“每域自有全集 + 域内选级”。裁决与影响面见 [domain-level-tool-schema-variants-2026-12-09.md](./domain-level-tool-schema-variants-2026-12-09.md)。**F2–F5（含本条下方的 O3 铁律）不受影响**；tool 体系改造属后续独立施工批次，本专题不据此改代码。
2. **F2（Go / Pi 双脑分工不变）**：Pi 负责 Harness 与 `compact()` 机制；Go 负责权限、计费、通道、凭证、Canvas 写盘与 Checkpoint 业务事实。
3. **F3 / F4（`internal/app` 全量清零，四步走）**：不留“可接受的胶水层”，以 `app_shrink_baseline.json` 归零为终局：
   - ① `cmd/server` 直接装配所有包；
   - ② `handler`（211 文件，原 711 处 `svc.X` 调用）收口至各包窄接口；
   - ③ `service`（21 份 `aliases_*.go` 共 652 处 `app.` 引用）全部改指领域/能力/`agent` 包并退场；
   - ④ 批量删除 `internal/app/*.go` 生产文件（当前 624 个）。
4. **F5（第三顶级目录 `backend/internal/agent/`）**：在 `backend/internal/` 下与“业务域（`business_domain`）”、“通用能力（`capability`）”并列设立 **`backend/internal/agent/`**，收敛 `agentprofiles`、`agentcontext`、`agentmemory`、`agentreceipt` 及 `cloud_agent` 通用运行时。
   - **O3 铁律**：`internal/agent/...` 对 `capability_dependency_baseline.json` **零豁免**——严禁导入任何 `business_domain`（如 `canvas`、`drama`、`shortplay`、`ecommerce*`、`platform`、`creationplatform`）。

---

## 2. E0 · `cloud_*` (261) + `agent_*` (23) 四向逐类预审分类清单

当前 `internal/app` 内共有 `cloud_*` **261** 个生产文件与 `agent_*` **23** 个生产文件（其中 B2a/B2b 已从 `agent_capabilities_view.go`、`agent_context_policy.go`、`agent_definition_registry.go`、`agent_tool_catalog.go`、`agent_tool_registry.go` 拆出部分纯规则）。若把 261 个 `cloud_*` 不加甄别直接平移进 `internal/agent/`，其中的画布/分镜/预演逻辑会**瞬间触发 O3 `agent -> business_domain` 红灯**。

因此，实施搬迁前必须按职责执行 **四向分流**：

### 方向 A · 迁入 `backend/internal/agent/`（通用 Agent 核心运行时，约 ~100–120 文件）

只接收**零特定产品线语义**的运行时引擎、Harness 适配、记忆/上下文、队列与策略：

- `pi` (16)、`run` (5)、`context` (4)、`conversation` (4)、`memory` (3)、`interjection` (2)、`prewarm` (5)、`read` (6，需剥离具体画布节点细节，保留通用读取协议)、`capability` (3)、`preset` (2)、`skill` (4) 中的通用加载/路由部分、`tool` (14) 中的通用分发骨架。
- `agent_*` 剩余运行态：`agent_run_context.go`、`agent_scheduler.go`、`agent_scheduler_policy.go`、`agent_message_dispatch.go`、`agent_message_queue.go`、`agent_wake_notify.go`、`agent_watchdog.go`、`agent_worker_auth.go`、`agent_workspace.go`、`agent_scope_memory.go`、`agent_shared_preferences.go`、`agent_skills_bridge.go`、`agent_task_admission.go`、`agent_generation_continuation.go` 等（统一抽为窄 Port，剥离 `repository` 直接依赖后迁入 `internal/agent/runtime` / `session` / `scheduler` / `queue` / `bridge`）。
- 既有过渡包收敛：将 `agentcontext`、`agentmemory`、`agentprofiles`、`agentreceipt` 逐步并在 `internal/agent/{context,memory,profiles,receipt}`（过渡期保留旧包作薄兼容或同仓统一切换 `import`，并在 `architecture/check.go` 更新 `InAgentScope` 使 `internal/agent/...` 全域受 exported-map 与 O3 双重守卫）。

### 方向 B · 归位业务域（`canvas` / `drama` / `platform`，严禁进 `internal/agent/`）

直接携带业务实体（节点、画布连线、剧本分镜、预演镜头、角色设定、平台作用域）的子簇，一律**回流所属 `business_domain`** 或拆分为 `business_domain` 侧的工具执行器（注册进 `agent` 暴露的窄 `ToolExecutorPort` / `ContextProviderPort`）：

| `cloud_*` / `agent_*` 子簇 | 文件数 | 真实归属 `business_domain` | 进入 `agent` 的接口形式 |
| --- | ---: | --- | --- |
| `cloud_agent_canvas*` + `agent_canvas_runtime.go` | 32 + 1 | `internal/canvas`（或 `canvas/agentadapter`） | 通过 `CanvasContextPort` / `CanvasMutationTool` 注入 `agent` |
| `cloud_agent_previs*` | 24 | `internal/drama` / `internal/canvas`（核对 `T1B-PREVIS-01`） | 仅以领域工具适配器实现注入 |
| `cloud_agent_storyboard*` | 15 | `internal/drama` / `internal/canvas`（核对 `T1B-STORYBOARD-01`） | 同上，同步接通 `task` 控制面 |
| `cloud_agent_director*`、`character*`、`drawing*`、`node*` | 4+2+2+8 | 核对所属具体产品域（`canvas` / `drama` / `creationplatform`） | 工具协议实现保留在业务域侧 |
| `agent_platform_scope.go` | 1 | `internal/platform` | 提供 `ScopeResolver` 给 `agent` |

### 方向 C · 归位 `capability`（通用媒体/视觉/模型/搜索能力）

无 Agent 状态机语义、可被非 Agent 接口共用的多模态与工具底层执行器，归回或合并至对应 `capability` 包：

- `media` (17)、`generation` (2)、`asset` (2)、`batch` (2) → 按是否仅负责存储/转码/生图提交分别并入 `internal/assets`、`internal/generation`、`internal/storage`、`internal/media`（同时补齐 `TASK-CONTROL-WIRING-01` 的 `cloud agent` 提交经由 `task.ControlService` + binding）。
- `model` (6) → 并入 `internal/logicalmodel` / `internal/providercatalog`。
- `vision` (5)、`agent_scoped_images.go`、`agent_web_search.go` → 按纯能力下沉至 `internal/tools` / `internal/provider`（严禁逆向依赖 `internal/agent`）。

### 方向 D · 残余清理（C2 / C3 / C4、冗余胶水与 Task 控制面 `cloud agent` 段）

- 收拢 `TASK-CONTROL-WIRING-01` 最后一块（`cloud agent` 触发异步生成的提交路径统一切为同事务 `tasks + task_control_bindings`）。
- 落实 `7722c3c63` §11 审计识别的 C2/C3/C4 残余收口（如 `internal/ark` 中 7 条 `repository`/`platform` O3 违例清零、`billing` 引用路径收敛），确保进入最终清理时 `capability_dependency_baseline.json` 持续递减。

---

## 3. E1–E3 · `internal/app` 全量清零（624 → 0）的剩余 224 文件处置映射

除专题 D（`drama` 30 + `shortplay` 14 + `ecommerce` 52 + `project` 10 + `creation` 10 = **116**）与专题 E0（`cloud_*` 261 + `agent_*` 23 = **284**）之外，`internal/app` 仍余 **224** 个生产文件，集中在成熟能力包的遗留胶水与装配壳层，必须在 **F3/F4 四步收尾段（E3）** 一并清空：

| `internal/app` 文件前缀（实盘 224 个） | 文件数 | 处置去向 |
| --- | ---: | --- |
| `provider*` (35)、`model*` (10)、`logical*` (6)、`ark*` (6)、`runninghub*` (1)、`upstream*` (1)、`tools*` (1)、`capability*` (1) | 61 | 并入已抽出的 `provider` / `providercatalog` / `logicalmodel` / `ark` / `tools`（消去遗留胶水，直接由 `cmd/server` & `handler` 调用） |
| `task*` (21)、`workflow*` (5)、`generation*` (3) | 29 | 并入 `task` / `taskcenter` / `durablejob` / `generation` / `canvascommand`（结合专题 D0） |
| `channel*` (13)、`admin*` (13)、`payment*` (9)、`credit*` (2)、`billing*` (2)、`finance*` (2)、`consumption*` (1)、`price*` (1)、`auth*` (2)、`sms*` (1)、`user*` (1)、`profile*` (1)、`referral*` (1) | 49 | 按职责归属并入 `channeladmin`、`payment`、`billing`、`identity`、`auth`、`sms`、`platform` 等已存在包 |
| `canvas*` (10)、`resource*` (9)、`text*` (7)、`appearance*` (6)、`settings*` (5)、`storage*` (5)、`analytics*` (5)、`video*` (4)、`media*` (3)、`diagnostics*` (2)、`service*` (2)、`protocol*` (2)、`eagle*` (2)、`skill/skills` (2)、其余单文件 (`asset`, `platform`, `upload`, `workbench`, `timeline`, `transcription`, `system`, `submap`, `announcement`, `notifications`, `drawing`, `outbound`, `inspiration`, `error/errors`, `image`, `feedback`, `prompts`, `pose`, `plugin`, `response`) | 85 | `canvas*` 入 `internal/canvas`；`resource/media/video/image/upload/asset` 入 `assets`/`storage`/`generation`/`transcode`；`service_*` / `app` 容器壳迁入 `cmd/server`（组合根）与对应领域包；纯兼容 alias 移除 |

---

## 4. `architecture` 守卫跟随演进清单

伴随 `internal/agent/` 落地与 `internal/app` 清零，需同步更新以下守卫规则（Coordinator 统一收口维护）：

1. **`backend/internal/architecture/package_roles.go`**：
   - 将 `"agent": "agent"` 注册为一级包角色，禁止其导入任何 `business_domain`。
   - 随着过渡包（`agentcontext`, `agentmemory`, `agentprofiles`, `agentreceipt`）合并入 `internal/agent/*`，按阶段从兼容清单移出并清理空目录。
2. **`backend/internal/architecture/check.go` (`InAgentScope`)**：
   - 在保留现有校验的同时，将 `strings.HasPrefix(dir, "internal/agent")` 纳入 `InAgentScope` 范围（延续“禁止对外暴露非类型安全 `map` / O3 方向约束”）。
3. **`backend/internal/architecture/app_shrink_baseline.json`**：
   - 按波次递减：Stage D 后从 624 降至 ≤ 508，Stage E0 后降至 ≤ 224，Stage E3 最终归 `0`（仅保留空 `Files: []` 或按 F3/F4 将 `internal/app` 锁定为禁建回流目录：`forbidden_dir`）。

---

## 5. 专题 E 分层验收门禁

1. `cd backend && go test -count=1 ./internal/agent/... ./internal/architecture/...`（新建 `internal/agent` 全包单测 + `InAgentScope` / O3 测试通过）
2. `cd backend && go run ./cmd/check-architecture-baseline --base origin/main`（`internal/agent` 零 `capability_dependency` 违例；`app_shrink_baseline.json` 严格递减至 0）
3. `cd backend && go build -p 1 ./... && go vet ./...` exit 0
4. `node scripts/go-test-shard.mjs 1..4` 4/4 exit 0
5. 最终清零验收：`rg "yingce/backend/internal/app" backend/` 返回 0 条生产/测试引用（除明确禁令单测外）；`internal/app` 目录无 `.go` 文件。
