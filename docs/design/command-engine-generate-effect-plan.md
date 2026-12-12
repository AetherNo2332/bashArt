# Command 引擎增强：接通 EffectGenerate、编译期展开 `new --run`、退役 `generate_media_batch`

> **现状校正（2026-12-11）**：本文是 2026-12-04 的 PR 提案。文中 `app/cloud_agent_canvas_command*.go`、`cloud_agent_tool_dispatch.go`、`cloud_agent_batch_tool_compile.go` 等路径已随 `internal/app` 删除（step 18，`9aada8da2`）；命令引擎现落在 `backend/internal/canvascommand/**`，Agent 工具注册在 `backend/internal/agent/tool/**`。§9 验收命令中的 `./internal/app` 已不可执行。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)。

> 日期：2026-12-04。状态：**PR 提案（设计文档，无生产代码改动）**。目标：提交给 4AI 上游（`AetherNo2332/open-ai-canvas4AI`）评议，补齐上游已埋好但未接线的 `EffectGenerate` 钩子，恢复 shortplay 分支验证过的 `new --run`（建完即生成）能力。文中 §0 的 D1–D4 为本提案立场，§6 的开放问题留给上游作者裁决。
> 侦察方法：主 agent 读 shortplay worktree（`F:/Trae projects/open-ai-canvas-shortplay`，分支 `shortplay-clean-root`）的 shell 设计文档与实现、当前 replay 分支（`6a461bdfd`）的 `internal/canvascommand` 门面与 `app/cloud_agent_canvas_command*.go`、以及 fork4ai 的 `origin/main`（`54ceacceb`）。
> 前置裁决：`agent-surface-v2/00-index.md` 的 U3/U4/U5（shortplay worktree）、`canvas-shell-interface-philosophy.md`；上游 `approval-crud-nonblocking-spec`。

---

## 0. 用户本轮裁决（施工不可偏离）

| # | 裁决 | 含义 |
| --- | --- | --- |
| D1 | **EffectGenerate 的审批卡形态取 4AI** | 不做 shortplay 式专用 `media_batch` 卡；沿用 4AI `gate.ApprovalItems`（Effect=generate → Summary「提交生成式任务」）+ `PlanState` 逐 op 决策 + 整批零执行闸。审批状态机、卡片渲染、opId 口径全部是 4AI 现有形态。 |
| D2 | **generator preview 与执行同源，按编译期展开** | `new --run` 的展开放在编译器出口（短播放 `cloudAgentCanvasCompile` 的位置），`PrepareApproval` 与 `Execute` 都经同一 `Compile`，报价与落库拿同一份展开结果。不在执行期另造第二条展开路径。 |
| D3 | **`generate_media_batch` 工具退役** | 从 schema / Policy 行 / binding / 前端展示移除；batch 状态机保留为 `run` 的内部执行器。模型面只留 `canvas`（run 子命令）+ 画布外的 `media_batch_control`（canary 放行/重试/取消）。 |
| D4 | **落成文档，准备 PR 给 4AI 上游** | 本文即交付物。改动应能干净落到上游 `origin/main`（当前 `54ceacceb`），不依赖本地 replay 分支专有的二开契约。 |

---

## 1. 上游现状（PR 基线的证据）

PR 基线 = fork4ai `origin/main`（`54ceacceb`）。核实结果：

- `internal/canvascommand/` 门面**已在上游**：`ports.go` / `facade/facade.go` / `gate/approval.go` / `plan/plan.go` / `execute/runner.go` 齐全，module 名 `yingce/backend` 与本地一致。
- `EffectGenerate` **已声明但未接线**：
  - `ports.go:90` 声明 `EffectGenerate = "generate"`；
  - `gate/approval.go:16` 把 generate 纳入 `RequiresApproval`，`:71` 出卡时 Summary 为「提交生成式任务」；
  - `gate/approval_test.go:14` 用 `{Name: "run", Effect: EffectGenerate}` 做测试；
  - **但** `facade/facade.go` 的 `effectOf()`（`facade.go:129`）只产出 `EffectDestructive` / `EffectDataWrite` / `EffectNone`，**没有任何命令产出 `EffectGenerate`**；`executor()` 对非 none effect 一律走 `WritePort`，不理解生成。
- 命令表已有 `run` 条目：本地 `cloud_agent_canvas_command.go:34` 的 `run <nodedir...> [--glob ...] [--mode ...] [--concurrency N] [--max-retries N] [--canary]`，Sensitive=true、Action「触发生成」。上游同形态（两分支 HEAD 同为 `6a461bdfd`，门面文件差异属本地 replay 相对 `origin/main` 的 13 提交）。
- 当前 run 走**编排层特例**：`cloud_agent_tool_dispatch.go:152-181` 的 `routeCloudAgentSpecialCall` → `requestCloudAgentCanvasRunApproval` → `cloudAgentCanvasRunBatchArgs` → `generate_media_batch`；`cloud_agent_canvas_run.go:25-50` 限制「一次 canvas 调用只能有一条 run，且不能和其他命令混用；请拆成多次调用」。
- `generate_media_batch` 目前是**活跃工具**：`canvas.default.yaml:34` profile 列出、`cloud_agent_batch_tool_compile.go:26` 注册、`cloud_agent_tool_dispatch.go:53,185` 分派、`agent-tool-descriptions.md:399` 文档、`web` 前端展示项。

**结论**：PR 不是移植新概念，而是接通上游已埋好的 `EffectGenerate` 半截钩子——改动面小、语义已在 gate 层声明，符合"取 4AI"的判据。

---

## 2. 设计原理：一条 command = 一轮内逻辑化的一串原子 tool

用户的底层设计（作为本文的"为什么"）：

- `canvas` 命令工具是一层**假 shell**：接口唯一约束是"模型的 Linux 肌肉记忆能直接用"，语法照抄真实 `cat` / `sed -i` / `grep` / `&&` / heredoc，语义只在**显式声明的更宽容方向**做超集（shortplay `canvas-shell-interface-philosophy.md` §1–§3）。
- 一条 command 在语义上等价于"Agent 一轮内按一定逻辑与顺序执行一串原子操作 tool"。因此 **tool use 与审批不应为它做特例**：引擎的本质就是"翻译命令 → 编排成一串 tool"，审批对象应是编译后的 op，而不是命令背后的某个隐藏工具名。
- 短播放为绕过 Pi 对 tool 批次的规制另造了 op 层（`cloudAgentCanvasCompile` / `Intent` 标记 / `state.CanvasOpIDs`）。4AI 基座已经解决这个约束：`plan.PlanState` 随 `StateJSON` 落盘但不进 `state.Calls`，不参与 `piSameCalls` 逐字校验（`plan/plan.go:4-5`、`cloud_agent_runtime.go:198`）。所以本 PR 可以把 run 从编排层特例迁回引擎正路，不需要重造执行计划/审批/发号机制。

---

## 3. 施工面（PR 内容）

### 3.1 接通 EffectGenerate，让 run 成为 plan 一等 op

| 文件 | 改动 | 依据 |
| --- | --- | --- |
| `internal/canvascommand/facade/facade.go` | `effectOf(name)` 增分支：`name == "run"` → `EffectGenerate`（命令表已有该名，不新增命令） | gate 已识别 generate；效应映射是唯一缺口 |
| 同文件 `executor()` | 增 `EffectGenerate` 分支：转调媒体批次提交执行器（`GeneratePort`），不写字段、不进 `WritePort` | 生成本质是提交批次任务，不是画布字段写；复用 batch 状态机 |
| `internal/canvascommand/ports.go` | 新增 `GeneratePort`（窄接口：`Submit(ctx, runtime, call) (Preview/Result, error)` 及 preview 同源入口），由 app adapter 注入 | 保持模块不 import app、不持有第二套词法/发号 |

**审批卡形态取 4AI（D1）**：generate op 的卡由 `gate.ApprovalItems` 出（Summary「提交生成式任务」），`gate.AttachOpIDs` 贴稳定 op-N，`PrepareApproval` 写 `state.Approval.Preview` 与 `state.CanvasPlanState`，不进 `state.Calls`。**不新建 `media_batch` 专用卡类型、不改 4AI 审批状态机**。

### 3.2 编译期展开 `new --run`（D2）

| 位置 | 改动 |
| --- | --- |
| app 侧 `canvasCommandAdapter` 的 `Compile()`（`cloud_agent_canvas_command_facade_adapter.go:116`）之后、转 DTO 处 | 检测 `new` 步骤带 `--run` 开关 → 向 `CompiledStep[]` 插入紧随其后的 `run @new` 步骤，Connector=`&&`（建节点失败则短路、不生成）。`--run` 是无值布尔开关，类型之后任意位置，不进标题/字段，可与 heredoc / 创建期字段共存（短播放 `03-shell-grammar-v2.md:139`、`08-new-creation-time-fields.md:69-89`） |
| 展开的 nodeID 传递 | `@new` 是编译期内部标记（模型不可见）。run 从**同一计划内相邻前一条 new op 的运行期结果**取 nodeID：用 `plan.Op.Result`（`plan.go:26` 已有字段，仅运行期、不持久化）承载，或给 `plan.Op` 增"引用前序 op ID"字段。审批期报价走 new 的声明（模型/规格/张数），不依赖执行期 ID——与短播放 `state.CanvasOpIDs` 同源发号，但用 4AI 的 op 身份机制，不引入短播放发号源 |
| 命令表 | `new` 的 Usage 增加 `[--run]`，help/schema 描述同步；`canvasCommandSpecs` 是 help/报错/敏感度的唯一真相源，一处改即可 |

**同源性保证**：展开放编译器出口 → `PrepareApproval`（`facade.go:199-236`）与 `Execute`（`facade.go:238-285`）都先 `Compile`，报价与执行拿同一份展开。这是把展开放编译期而非执行期的核心理由，对应短播放 U 不变量「预览与执行同源」。

**边界**：`--run` 只对 `new` 生效；`run` 仍可作为独立命令单独使用（`run <nodedir...>`）。`new --run` 展开出的两条 op 各自审批、各自回执，一条 canvas 调用汇总两步——这正是"一条命令 = 一串原子 tool"的直接兑现。

### 3.3 退役 `generate_media_batch`（D3）

**必须同批删除**，否则注册表双向封闭校验 panic（`internal/agent/tool/registry.go:38-55`、`cloud_agent_tool_registry.go:96-111`）。按上游 `origin/main` 重新定位的清单：

| 位置（本地 replay 复测，PR 时按上游行号重定位） | 动作 |
| --- | --- |
| `cloud_agent_tools.go` schema + `add("generate_media_batch"...)`；`cloud_agent_batch_tool_compile.go:26` | 删除 schema、注册、编译 |
| `internal/agent/tool/policy.go` 常量与 Policy 行；`internal/agentprofiles/profiles/canvas.default.yaml:34` | 删除 Policy 行与 profile 声明 |
| `cloud_agent_tool_bindings.go` binding | 删除 |
| `cloud_agent_tool_dispatch.go:53,152-181,185` | 删除 batch 分派与 `routeCloudAgentSpecialCall` 的 run 特例（run 已在引擎内完成提交）；`routeCloudAgentApprovalCall` 里 `generate_media_batch` 分支删除 |
| `cloud_agent_media_approval.go:37` | 按工具名分派改为按 `state.MediaBatch != nil` 或 `PlanState`/preview.effect |
| `cloud_agent_canvas_run.go` | 保留 batch 参数展开作为 GeneratePort 内部实现；删除"只能一条 run/不能混用"的限制（展开后 run 是普通 op） |
| `cloud_agent_retired_tools.go` | 把 `generate_media_batch` 加入 `cloudAgentRetiredToolNames`（硬退役表，让旧配方续轮静默剔除）；**`media_batch_control` 不进表** |
| 其余按工具名判批处：`cloud_agent_tools_read.go`、`cloud_agent_pi_bridge.go`、`cloud_agent_turn_finish.go`、`cloud_agent_runtime_media.go`、`cloud_agent_node_generation_supersede.go` | 判据从工具名改为 `state.MediaBatch != nil` / preview.kind / plan effect |
| `agent-tool-descriptions.md:399`、`web` 前端 `agent-tools.generated.ts` / `agent-tool-presentation.ts` / `agent-canvas-sync.ts` 事件白名单 | 删该工具展示项与事件；`/agent/capabilities` 由 schema 派生自动消失 |
| 契约数字 | 活跃工具数、schema golden 指纹按上游实测回填；`cloudAgentToolSchemaVersion` 只在有意重洗缓存时动，否则只回填 fingerprint |

**`media_batch_control` 不退役**：它是画布外的任务/资产控制面（批次放行、重试、取消、进度），`run --canary` 的后续放行靠它（D3 边界与短播放 U17 一致）。

---

## 4. 与本地其他工作的关系

- **与 WIP tool 层收紧重构**：正交。本 PR 改动面在 `internal/canvascommand/**` 与 `app/cloud_agent_canvas_command*.go`、`cloud_agent_canvas_run.go`、`cloud_agent_tool_dispatch.go` 的 run/batch 分支。唯一交点是 `cloud_agent_tool_dispatch.go` 的 run 特例段——在本 PR 内删掉，避免与 tool 重构批交叉改同一文件。
- **与 shortplay 分支**：shortplay 是能力来源与设计验证（`docs/design/agent-surface-v2/03-shell-grammar-v2.md`、`04-run-in-shell-engine.md`、`08-new-creation-time-fields.md`、`docs/design/canvas-shell-interface-philosophy.md`），但**不照搬代码**：shortplay 的 `cloud_agent_canvas_expand.go` / `Intent` 标记 / `state.CanvasOpIDs` / 专用审批卡是为旧基座设计的；本 PR 用 4AI 的 `plan.Op` / `EffectGenerate` / `PlanState` / gate 卡重新表达同一语义。
- 本文为纯设计提案，落地实现与提交节奏由上游作者决定。

---

## 5. 验收清单

1. `new image --run <title> [--prompt 正文]` 编译出 2 条 op（`new` + `run @new`，`&&` 衔接），`--run` 在类型后任意位置均被识别、不进标题/字段。
2. `request_approval` 下 generate op 出 4AI 形态卡（Summary「提交生成式任务」、稳定 opId），`auto` 下无卡直接提交；`read_only` 下按现有敏感命令判据拒绝。
3. preview 与 execute 用同一展开：审批报价的模型/规格/张数 = 实际提交批次的模型/规格/张数；nodeID 在审批与执行拿同一个号。
4. `new` 失败时 `run @new` 被 `&&` 短路，不产生孤立生成任务。
5. `run <nodedir...>` 独立命令仍可用；退役 `generate_media_batch` 后注册表不 panic、活跃工具数下降、`/agent/capabilities` 不含它但含 `media_batch_control`。
6. 旧配方声明 `generate_media_batch` 命中 `cloudAgentRetiredToolNames` 被静默剔除（写 Warn），不整份拒绝。
7. `run --canary` 回执给「其余等待放行」，`media_batch_control action=continue` 放行剩余条目。
8. piSameCalls 逐字校验不回归：`PlanState` / opId 不进 `state.Calls`，不携带任何 revision/snapshotHash。
9. 基线：`go build -p 1 ./...`；`go test -p 1 ./internal/app ./internal/agent/tool ./internal/canvascommand/...`（2026-12-11：`./internal/app` 已删除，改跑 `./internal/agent/tool ./internal/canvascommand/...`）（`-p 1` 避免 errno=1455；日志 `GOTMPDIR/TMP/TEMP=F:/tmp`）。

---

## 6. 风险与未决

- **审批卡粒度**：D1 取 4AI 卡形态后，generate 卡只带 Summary + Source（`gate.ApprovalItems`），没有短播放 media_batch 卡的逐条报价明细。若上游要求卡面显示条数/总积分，需扩 `PreviewItem.Details`——属 4AI 卡面增强，不改变状态机，可在 PR review 时按上游意见决定。
- **跨 op nodeID 传递**：用 `plan.Op.Result` 运行期传递需确认它在 `runner.go` 的逐步执行中确实对相邻 op 可读（当前 `Result json.RawMessage` 字段存在，但 `PlanState` 刻意不持久化 Result 以防令牌回流）。若执行器每步重建 Op 副本，需改为在 runner 的 step 上下文里传递，不动持久化。
- **上游基线漂移**：fork4ai 相对 `origin/main` 领先 13 提交（含本轮 replay merge）；PR 前需 rebase 到最新 `origin/main`，按新行号重定位本文所有位置。
- **schema 版本**：删 `generate_media_batch` 会改工具 schema 字节；按上游惯例只回填 fingerprint，除非有意重洗前缀缓存才动 `cloudAgentToolSchemaVersion`。
