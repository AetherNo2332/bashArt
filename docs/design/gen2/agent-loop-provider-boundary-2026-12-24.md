# Agent Loop 提供方边界（可替换 loop 的预先架构）

- 日期：2026-12-24（Asia/Shanghai）
- 状态：**【新·目标】设计裁决（AL-01~05 已裁决；Phase 0 / Phase 0.5 / Phase 1 已落地）**——本文定义目标边界与施工约束，Phase 0 见 PR #53，Phase 0.5 见 PR #54，Phase 1 跨进程 provider 见 `agent/loop-provider-phase1`（默认 `pi-process` over stdio NDJSON；显式 `pi` 保留进程内模式）
- 适用：`agent/` Node Agent Worker 与其内部 agent loop
- 现行归属（不改）：`docs/greenfield/04-r02b-agent-worker-process-migration.md`（Node/TS Pi Worker 独占调度/管理/12 表存储，Go 保留 `/agent/*` 网关与 `/internal/platform/agent/v1/*`）
- 关联：`docs/design/gen2/agent-sdk-v2.md`、`docs/design/gen2/declaration-ledger.md`（DEBT-R02B-01）

## 0. 一句话

**Node Agent Worker 保留租约、存储、平台调用、规范内容、事件确认、恢复、压缩确认与审批；把「agent loop 本体」显式抽成可替换的 provider。Go 对 loop 实现零知情。** 当前 TypeScript Pi SDK 是第一个 provider；将来若切换 pi-rust（`rpi-agent`）或其他实现，只新增/切换 provider，不改 Go 平台 v1 契约、Agent 12 表结构、公共管理 API 与现有协议帧。

本文对应「先做 ②③ 的边界显式化重构（不换语言、行为不变）」：先把边界定义清楚并规划为行为保持的前置重构，为后续换 loop 预置接缝；**本 PR 只落设计文档，不实施代码**。

## 1. 背景：现状已经有一半边界，但 loop 与平台不变量仍混住

### 1.1 已有的可替换芽（现状证据）

| 现状锚点 | 事实 |
| --- | --- |
| `agent/src/worker/run-types.ts:10` `RunSession` | 一次租约 run 的入口已经收口为 `execute(signal) -> RunOutcome` + `dispose()`，一 run 最多一个 loop |
| `agent/src/worker/run.ts:19-28` `RunSessionFactoryInput` / `RunSessionFactory`；`:56-64` `defaultSessionFactory` | loop 构造已有工厂缝，`executeClaimedRun` 通过 `options.createSession ?? defaultSessionFactory` 选择（`:120`） |
| `agent/src/worker/runner-contract.ts:24` `RunnerBridge` | 既有「loop 依赖的桥面」：`renew` / `snapshot` / `modelStep` / `toolBatch` / `toolAdvance` / `compaction` / `events` / `terminal` |
| `agent/src/scheduler/scheduler.ts:655-702` `launch()` | 调度器创建 `LocalRuntimeBridge` 并把 `ExecuteClaimedRunOptions`（含 `createSession`）交给 worker；租约/守卫/取消/终态都在调度器与 bridge 侧 |
| `agent/src/scheduler/runtime-bridge.ts:140` `LocalRuntimeBridge` | 已把 Node store + Go 平台 v1 客户端包装成 `RunBridge`；模型步（`:440`）、事件（`:487`）、压缩（`:516`）、工具批（`:547`）、终态（`:577`）都在此处落 Go/Node 权威 |
| `agent/src/platform/client.ts:308-321` `PlatformPort`；`backend/capability/agentgateway/api/contract.go:31` `PlatformBasePath` | Go ↔ Node 只有平台 v1 JSON 端口，已经是 loop 语言无关的边界 |

结论：**loop 已经没有模型凭据、不直连上游、不写数据库、不持租约**；把这层边界显式化不是推倒重来，而是把已经形成的缝补正、收口。

### 1.2 【旧·病灶】loop 目录里混着与 loop 无关的平台不变量

现状把「循环本体」和「平台不变量」写在同一个 `agent/src/worker/` 目录，且 loop 直接依赖 Pi 类型：

- **Pi 类型穿透 loop 边界**：
  - `agent/src/worker/pi-session.ts:9-19` 依赖 `@earendil-works/pi-coding-agent`；`:205` 调 `createAgentSession`，`:204` 用 `SessionManager.inMemory`，`:184` 关自动压缩，`:193` 关扩展/技能/上下文文件；
  - `agent/src/worker/model.ts:20-26` 依赖 `@earendil-works/pi-ai` 与 Pi `StreamFn`；`model-port.ts:5` 把 `StreamFn` 写进桥面类型；
  - `agent/src/worker/tools.ts:19` 依赖 Pi `ToolDefinition`；`agent/src/worker/pi-recovery.ts:10-22` 依赖 Pi `SessionEntry`/`CompactionEntry`；
  - `agent/src/worker/run.ts:11` 直接 import `createPiRunSession`。
- **loop 无关逻辑住在 loop 文件里**（换语言就得重写第二份，违反「第二份实现」判据）：
  - `agent/src/worker/content.ts:19` 的 canonical content 编解码（`bashart/content/v1` 信封）；
  - `agent/src/worker/model.ts:159,270,315` 的 `toWireMessages`、`createModelStream`、`stepIdFor`（步级幂等键）、usage 的 cache 口径换算与重试分类；
  - `agent/src/worker/model-stream.ts:11,30` 的 step id 与文本增量投影；
  - `agent/src/worker/events.ts:46` 的 `EventOutbox`（`confirmed_seq` 确认）；
  - `agent/src/worker/tools.ts:574` 的 `buildPiToolDefinitions` 夹着工具批/审批/回执编排；
  - `agent/src/worker/checkpoint.ts:53,91` 的压缩候选与 `CheckpointGate`；
  - `agent/src/worker/pi-recovery.ts:147,196` 的恢复计划与 Pi entry 重建。
- **既有「契约」是进程内 TS 类型**：`RunnerBridge` 与 `RunSessionFactoryInput` 不能跨进程/跨语言复用；`PiSessionExecutor`（`runner-contract.ts:80`）在全仓已无引用（仅定义处出现），说明此前冻结的是 Pi/TS 形状而不是 loop 语义。

### 1.3 【新·目标】

把 loop 收成**一条能力轴**：给定中性 transcript、模型端口、工具端口，跑「模型 → 工具 → 模型」循环并回报结果；其余全部回宿主（Node worker）。换 loop = 换一个 provider 实现，不改 Go、不改表、不改平台契约；loop provider 的实现语言不进入任何平台契约。

## 2. 设计判据（按 `AGENTS.md §2.1`）

| 判据 | 应用 |
| --- | --- |
| 一条能力轴 | loop provider 只守「循环控制流」一条轴（调用模型、调度工具、收敛终态）；出现租约、账务、审批、恢复账本、压缩策略即越界 |
| 可伪造性 | 单测需要伪造 loop（假模型轮次 + 假工具执行）→ loop provider 走**端口边**；不需要伪造的纯变换（canonical content、step id、usage 换算）走**宿主单份实现** |
| 归属唯一 | 租约/栅栏、step 幂等、事件序列、恢复账本、checkpoint 确认、审批与回执、终态与释放只有 Node/Go 一个 owner；loop 不写权威状态 |
| 第二份实现 | 上述循环无关逻辑只保留一份（宿主侧）；禁止每个 loop/每种语言各写一份 |
| 声明单一真源 | 新增的 loop↔宿主契约走三件套（唯一 schema 真源 + 生成物 + 陈旧检查/禁手写守卫），见 §6 |

## 3. 目标拓扑与归属

```text
Go 平台（/internal/platform/agent/v1/* + /agent/*）            ← 零改动
        ▲  PlatformPort（Node 内，唯一调用方）
        │
Node Agent Worker（scheduler / management / AgentStore / LocalRuntimeBridge / 宿主侧 loop 逻辑）
        │  Loop Provider 边界（Phase 0 进程内；Phase 1 起可本地跨进程）
        ▼
Loop Provider（一 run 一次调用；只做循环本体）
   ├─ 当前：TS Pi SDK provider（行为不变）
   └─ 将来：Rust rpi-agent 薄宿主 provider（同一语义契约，另案）
```

### 3.1 谁拥有什么

| 关注点 | 归属 | 说明 |
| --- | --- | --- |
| 领取/续租/栅栏/epoch/取消/终态释放 | Node `scheduler` + `LocalRuntimeBridge` + Go 平台 control | 不变；loop 不接触 `lease/lease_id/fence` |
| 模型步 id（`step_id`）、重试分类、超出预算/停止类错误 | Node 宿主侧 | 同一步重试复用同一 `step_id` 与同一请求（现行语义） |
| canonical content 序列化（文本/资产引用/tool_call 保序） | Node 宿主侧 | `content.ts` 收归宿主；loop 只传中性结构化消息 |
| Go `modelStep` 调用、上下文富化（`modelStepEnricher`）、usage 口径换算、账务 | Node 宿主侧 + Go | 不变；loop 只收到一次已完成的 assistant turn |
| 工具批 `toolBatch`/`toolAdvance`、审批挂起、回执、幂等、Go `tools/invoke`/`tools/result` | Node 宿主侧 + Go | loop 只按顺序逐个请求执行工具，排队/审批/回执全在宿主 |
| 事件 outbox、`confirmed_seq`、SSE 来源 | Node 宿主侧 | loop 不上报权威事件；宿主由「模型轮次/工具执行」派生事件与顺序 |
| recovery ledger 校验、待处理工具调用对账、注入标记 | Node 宿主侧（`agentcore` 已有部分） | loop 只接收投影好的中性 transcript |
| 压缩阈值判定、checkpoint 候选校验与提交（`accepted/rejected/stale`） | Node 宿主侧 | 摘要生成可以按能力声明暂留 provider（Phase 0 保行为不变），确认权永远在宿主 |
| 会话持久化、provider 凭据、模型目录、成本 | Node/Go | loop 不持久化会话、不读凭据、不报账 |
| ReAct 循环控制、assistant/tool 消息排序、顺序工具调度、局部取消响应 | **Loop Provider** | 唯一归 loop 的轴 |

### 3.2 三条硬边界

1. **Go 零知情**：Go 不感知 loop 实现、语言、版本或进程形态；不新增 Go→loop 的通道，不把 loop 配置写进 Go env 或数据库。容量仍由 worker 槽位/并发表达。
2. **loop 无权威**：loop 不持租约、不写 store、不直接调 Go、不写终态、不持久化会话；provider 进程崩溃/被中止的真实状态由宿主既有 lease/recovery 路径兜底（与今天 worker 进程被杀等价）。
3. **宿主单份逻辑**：§1.2 列出的循环无关逻辑全部留在宿主侧一份实现，provider 只做「循环 + 消息形状转换」。

## 4. Loop Provider 语义契约（目标态）

契约按「语义操作」定义，不照抄 Pi/TS 的内存接口，也不暴露 `step_id`/`batch` 等宿主细节。具体传输与字段命名在 Phase 0 施工时随 schema 定稿（见 §6、§9）。

### 4.1 宿主 → provider：一次 run 的输入

- **Run 输入（中性）**：`run_id`（仅日志/关联）、中性 transcript（role = user/assistant/tool，内容为结构化 parts：文本、资产引用、tool_call）、本轮新输入或「无新输入、仅续跑」标记、可用工具声明（name/description/input_schema；不含审批策略）、模型窗口/最大输出/步数上限等服务端冻结上限，以及宿主冻结的 `reasoning_level`（规范 Pi ThinkingLevel：`minimal|low|medium|high|xhigh|max`；缺省=off）。
- **reasoning_level 归宿主**：由 Node 在发送/快照期按模型能力解析并冻结到 Snapshot（非法/不支持值拒绝，不静默 clamp）；宿主 `modelTurn` 据此构造 Go `modelStep` 的 `reasoning`。provider 只可用该规范值配置自身 loop（如 Pi `thinkingLevel`/`model.reasoning`），不得引入 provider 原生词表或覆盖宿主选择；canonical level → provider wire 值的映射仍由 Go `provider/text` 独占（`reasoning_effort` / `reasoning.effort`，off/缺省省略字段）。Pi 原生 `callOptions.reasoning` 只是 provider 内部到中性值的转换，不进入契约。
- **中止信号**：lease 丢失、取消、drain 截止都通过宿主侧取消信号终止；provider 不发终态请求。
- **输出 `LoopOutcome`**：`succeeded{finalText}` / `failed{code, message}` / `canceled`。终态、释放与错误归类由宿主写。

### 4.2 provider → 宿主：两条必需端口 + 一条可选能力

| 语义操作 | 输入 | 宿主做什么 | 返回 |
| --- | --- | --- | --- |
| `modelTurn` | 中性消息列表（含 assistant tool_calls 与 tool 结果）、工具名列表；宿主同时按 run 输入冻结的 `reasoning_level` 调 Go `modelStep`（provider 不另传/不覆盖） | 分配/复用 `step_id`、上下文富化、canonical content 序列化、按宿主冻结的 `reasoning_level` 填 Go `modelStep` 的 `reasoning`、按分类重试、派生 `text_delta`/`tool_call` 事件并入 outbox、换算 usage | 中性 assistant turn：文本/parts、`tool_calls`、`stop_reason`、原始 usage（**不含 thinking**） |
| `executeTool` | 单个 `{call_id, name, args}`（按模型返回的顺序逐个调用；provider 声明顺序执行） | 由上一轮 `modelTurn` 返回的全部 `tool_calls` 建批；处理 `toolBatch`/`toolAdvance`、审批挂起等待、回执、幂等重放、Go `tools/invoke`/`tools/result`、派生 `tool_result` 事件 | 中性工具结果：内容 parts、`is_error`、可分类错误 |
| `compact?`（可选能力） | 当前 transcript 与原因 | 阈值判定（轮后）、校验候选、经 `compaction.request` 提交 checkpoint，只有接受才推进；拒绝/stale 即失败 | `{summary, replaces_through_index, tokens_before, tokens_after}` |

说明：

- **模型步不是流式 token 通道**：现行 Go `modelStep` 返回完整 `ModelStepResult`（`agent/src/frames.ts:64`），宿主据完整 turn 派生增量事件；因此契约不要求 provider 提供 token 级流式，provider 只需消费完整 assistant turn。是否支持流式属于后续扩展，不进首版契约。
- **工具批对 provider 不可见**：宿主在 `modelTurn` 返回时已拿到全部 `tool_calls`，据此完成批次分类；之后每个 `executeTool` 只是推进该批次的下一项。审批挂起表现为 `executeTool` 的等待（可被取消信号打断），不改变 run 终态（与今天「审批挂起不落终态」一致）。
- **压缩**：阈值判定、候选校验、checkpoint 提交与确认永远在宿主；Phase 0 为保持行为不变，允许 provider 通过 `compact?` 继续产出与今天一致的候选（摘要生成方式暂留 provider），目标态可把摘要生成也移到宿主单份实现（见 §9 AL-03，待拍板）。
- **事件**：provider 不需要 `emitEvent` 端口；`text_delta`、`tool_call`、`tool_result`、`status` 由宿主围绕 `modelTurn`/`executeTool` 的输入输出确定性派生，事件 id 与 `confirmed_seq` 仍由宿主 outbox 管理。若未来需要 provider 级进度（非权威），以可选能力扩展。
- **思考内容不在 v1 契约**：中性 transcript parts 与 assistant turn 不含 thinking / signature；当前 Go `modelStep` 不回传 reasoning blocks，`storedModelStepResult` 也不落库/不展示。provider 不得依赖或私自附带 provider 原生 thinking 字段；未来若要做 thinking 回程，须另立契约（同时改 Go/Node 协议与 `agentloop/v1` part 词表），不进 Phase 0。
- **权限/审批归宿主与 Go**：run 输入不含 `permission_mode` / approval policy，工具声明不含审批策略；provider 不得判权、放行、或借本进程 hook 当审批权威。审批挂起表现为宿主 `executeTool` 的等待/取消；未来 permission mode（`auto`/`request_approval` 等）的权威判定在 Go 控制/凭证与 Node 宿主工具运行时，provider 只消费中性工具结果。
- **v1 不提供 run 内 steering**：`LoopProvider` 没有 emit/steer 端口；现行 `mode: 'interject'` 只是宿主队列排序，消息在当前 run 结束后作为下一条 user 消息交付。若未来要 run 内插话，须在契约增加宿主↔provider 的 steering 语义（或明确为取消/重启等价），不得只做在 Pi provider 私有层。

### 4.3 能力握手（fail-closed）

provider 启动时声明能力，宿主据此选择路径，缺少必需能力即拒绝启动（不做静默降级/回退）：

- `tool_ordering = sequential`（现行 `toolBatch` 语义要求顺序执行）
- `durable_session = none`（provider 不得把会话文件当权威；每次 run 的 transcript 由宿主投影）
- `resume_from_transcript = true`
- `compaction = external`（确认权在宿主；provider 可选 `compact?` 能力仅负责摘要候选）
- `parallel_tool_calls = false`（首版不支持并行工具）

## 5. 逻辑搬家清单（Phase 0 行为不变重构）

Phase 0 只做「搬家 + 显式接口 + 同语言」，不换 loop、不跨进程、不改协议/表。建议目录形状（施工定稿时按仓库习惯落位）：

```text
agent/src/loop/contract/   # 中性语义契约（schema/类型/校验；唯一真源见 §6）
agent/src/loop/host/       # 宿主侧 loop 无关逻辑（从 worker/ 搬入）
agent/src/loop/pi/         # TS Pi provider（唯一允许 import @earendil-works/* 的目录）
agent/src/worker/          # 保留：run 生命周期协调（lease keeper、snapshot、terminal、dispose）
```

| 现状 | 处理 | 目标归属 |
| --- | --- | --- |
| `worker/content.ts` | 整文件搬入宿主；成为 canonical content 唯一实现 | host |
| `worker/model.ts` 的 `toWireMessages`、`piUsage`、重试分类、`stepIdFor` 使用、outbox flush | 拆出宿主侧；Pi 消息 ↔ 中性 turn 的映射留在 provider | host + provider 转换器 |
| `worker/model-stream.ts` 的 `stepIdFor` / `TextDeltaAccumulator` | 搬入宿主（step id 归宿主；事件文本投影归宿主） | host |
| `worker/events.ts` `EventOutbox` | 整文件搬入宿主 | host |
| `worker/tools.ts` `ToolTurnCoordinator`、批/审批/回执/outbox | 拆出宿主侧；`buildPiToolDefinitions` 缩成 provider 的工具透传适配（`executeTool`） | host + provider 适配器 |
| `worker/checkpoint.ts` `candidateFromPiCompaction`、`CheckpointGate` | 校验/提交门归宿主；provider 仅产出候选（若声明 `compact?` 能力） | host + provider 可选能力 |
| `worker/pi-recovery.ts` `planRecovery`、校验/对账 | 恢复计划与账本校验归宿主（与 `agentcore/recovery` 合并去重）；provider 只做「中性 transcript → 自身消息结构」 | host + provider 转换器 |
| `worker/model-port.ts` 的 `StreamFn` / `RunModelStream` | Pi 私有类型；随 provider 移入 `loop/pi/`，不再出现在宿主接口 | provider 内部 |
| `worker/run.ts:56-64` `defaultSessionFactory`、`:11` import `createPiRunSession` | 宿主不再直接 import Pi；由 provider 工厂注入（provider 选择在 Node 配置层） | host 工厂注入点 |
| `worker/runner-contract.ts` `RunnerBridge`、`PiSessionExecutor` | `RunnerBridge` 留作宿主内部（Node 侧）实现细节，不跨进程直接暴露；删除无引用的 `PiSessionExecutor`（`runner-contract.ts:80` 全仓仅定义处） | host 内部 |

**搬家后的验收事实**：`agent/src/loop/host/**` 与 `agent/src/worker/**` 对 `@earendil-works/*` 的 import 数为 0；`@earendil-works/*` 只出现在 `agent/src/loop/pi/**`（及对应测试）。

## 6. 跨端契约与守卫

1. **新契约走三件套**。施工 Phase 0 前按 `docs/design/gen2/declaration-ledger.md §1` 登记新清单（建议真源 `contracts/agentloop/v1/loop.schema.json` + `contracts/agentloop/v1/cases.json`）：唯一真源 + 字节稳定生成命令（TS 类型/严格校验器；Rust 在引入第二种语言 provider 前补齐，缺失即登记债务并写退出条件）+ 陈旧检查与禁手写守卫。**禁止**像现状 `protocol.ts` 那样手写第二份校验器而不生成（`contracts/agentprotocol` 的 `cases.json` 是现有向量风格参照）。
2. **既有契约零变更**：`contracts/agentprotocol/**`、`contracts/agentworker/v1/cases.json` 字节不变；Go 平台 v1 帧不变；Agent 12 表 schema 不变；`runner-contract.ts` 冻结的 wire 语义（重试分类、错误码、`confirmed_seq`、checkpoint 判定）不变。
3. **行为保持的兜底测试**：现有 `agent/test/`（`runner-contracts.test.ts`、`pi-recovery.test.ts`、`worker-run.test.ts`、`tools.test.ts`、`events.test.ts`、`model.test.ts`、`checkpoint.test.ts` 等）不删、不放宽；Phase 0 搬迁后同一批断言全部保持绿。再新增 provider 无关的契约测试（正常轮次、工具调用、审批挂起后续跑、可重试/停止类模型错误、lease lost、恢复待处理工具调用、checkpoint accept/reject/stale、取消），供未来任意 provider 复用。
4. **静态守卫**：新增测试扫描 `agent/src/loop/host/**` 与 `agent/src/worker/**` 的 import，出现 `@earendil-works/*` 即红；`agent/src/loop/pi/**` 之外出现 Pi 类型名（`AssistantMessage`/`SessionEntry`/`ToolDefinition`/`StreamFn`）即红。
5. **台账钩子**：本提案不新建清单；进入施工时先在 `declaration-ledger.md §2` 增行（含状态与退出条件）再落代码。

## 7. 分阶段路线

| 阶段 | 内容 | 行为变化 | 退出条件 |
| --- | --- | --- | --- |
| **Phase 0（本文对应的首个施工）** | 中性契约类型 + 宿主侧搬家 + `LoopProvider` 接口 + 现有 Pi 以 in-process provider 接入 + import 隔离守卫 + provider 无关契约测试 | **无**（不换 loop、不跨进程、不改 Go/协议/表） | 现有 `agent/test/**` 全绿且断言未放宽；两份既有 `cases.json` 字节不变；无 Go/DB/公共 API 改动；Pi import 隔离守卫绿；`go run ./scripts/arch` 无新增（本阶段不碰后端） |
| **Phase 1（已落地）** | provider 跨进程化：Node 宿主经本地 RPC（裁决为 stdio NDJSON）驱动同一 TS Pi provider；每 run 一个子进程，沿用每 run 独立 workdir | 无（仅进程边界；崩溃/中止沿用现有 lease/recovery 行为） | Phase 0 验收 + 现有 V1/V2（接管、审批、取消、回执间隙对账、SSE 续读）以跨进程 provider 复跑通过；kill provider 进程后与今天 worker 崩溃同结果 |
| **Phase 2（可选，另案）** | 第二种 provider（如 Rust `rpi-agent` 薄宿主）实现同一语义契约；同一 conformance + V1/V2；切换后按「不留兼容层」规则删除 TS provider | 换 loop 实现 | 单一默认 provider，不双写、不长期并存两套路径；不改变 Go/表/平台契约；回滚只切 Node 配置 |

本 PR 只包含设计文档，不授权/不预做 Phase 0 代码。

## 8. 验收口径（若按本文施工）

- **Phase 0（行为不变）**：现有测试全绿、既有契约向量字节一致、无 Go/DB/公共 API 变更、Pi import 仅限 provider 目录、宿主侧循环无关逻辑单份；宿主冻结 `reasoning_level` 经 provider→`modelTurn`→Go `modelStep` 保持同一规范值（off/缺省不产生字段，非法/不支持值仍被拒绝）。
- **Phase 1（边界成立）**：跨进程 provider 与进程内 provider 跑同一套 provider 无关契约用例结果一致；租约丢失/取消/审批挂起/恢复对账语义逐项与现状一致；provider 被杀不写终态、由既有接管路径恢复。
- **Phase 2（换 loop）**：任何新 provider 只需实现 §4 语义契约 + 声明 §4.3 能力；Go、平台 v1、Agent 表、管理 API、面板契约零改动。
- **非目标**：不引入 Go↔loop 直连；不让 loop 直调上游/持凭据/写库；不做双 loop 并跑或运行时静默回退；不改变现有冻结协议与账务口径；不做 thinking blocks/signature 回程（另立契约）；v1 不做 run 内用户 steering；不在本提案中承诺具体时间表。

## 9. 裁决项（依据 PR #53 Phase 0 实现补记，2026-12-24）

| 编号 | 事项 | 建议 | 状态与裁决（对照 PR #53） |
| --- | --- | --- | --- |
| AL-01 | 边界落点 | loop provider 边界定义在 Node worker 内（推荐）；Go 零知情，禁止 Go 拉起/直连 loop | **已裁决（按建议）**：边界落在 Node `agent/src/loop/` 内；`provider-selection.ts`（`BASHART_AGENT_LOOP_PROVIDER` 封闭枚举 `["pi", "pi-process"]`，默认 `pi-process`）、`provider-registry.ts` 与 `HostLoopSession` 已落地，未知 provider 启动即 fail-closed；Go 对 loop 实现零知情。 |
| AL-02 | 进程形态 | Phase 0 进程内；Phase 1 每 run 一个子进程（沿用每 run 独立工作目录与既有崩溃/租约语义），不做常驻 loop 池 | **已裁决并落地（Phase 0 / Phase 1）**：`LoopProvider` / `LoopHost`（`agent/src/loop/contract/ports.ts`）保持原边界；Phase 1 默认 `pi-process` 每 run `spawn` 一个 `loop/pi/worker-entry.ts`，不做池；显式 `pi` 保留 in-process 模式供双模契约测试。 |
| AL-03 | 压缩归属 | 阈值、候选校验、checkpoint 提交与确认永远归宿主；Phase 0 保留 provider 现有摘要生成以保行为不变，目标态可把摘要生成收归宿主单份 prompt | **已裁决（按建议，补记 Phase 0.5 接缝）**：确认权归宿主 `CheckpointGate`（`HostLoopSession.compact` 先 outbox flush、再查 `tools.failure`，通过后才提交）；摘要生成保留在 `agent/src/loop/pi/pi-compaction.ts`。PR #54 已将 compaction 身份收成生成的 `CompactionIdentityRef` / `CompactionRequest`，`LoopHost.compact?` 直接收 `CompactionRequest`（无手写 ref/重载）；跨进程经 `compact` 帧传同一请求到宿主，确认不越过宿主。 |
| AL-04 | 本地 RPC 传输 | Phase 1 默认用 stdio NDJSON（沿用现有帧校验风格，不开网络端口） | **已裁决（Phase 1 已落地）**：跨进程唯一传输为本地 stdio NDJSON，不开网络端口；帧定义、严格解码、`rpc_id` 1:1 匹配、握手 fail-closed、宽限取消与关闭回收均已落地，详见 §9.2 与 `agent/src/loop/rpc/`、`agent/src/loop/process/`。 |
| AL-05 | 新契约清单准入 | Phase 0 施工前在 `declaration-ledger.md §2` 登记 `agentloop/v1` 清单并落三件套（或登记债务 + 退出条件）；真源放 `contracts/agentloop/v1/` | **已裁决（已落地）**：PR #53 已新增 `contracts/agentloop/v1/{loop.schema.json,cases.json}`、确定性生成器 `agent/scripts/gen-agentloop-contract.mjs` → `agent/src/loop/contract/generated.ts`（带 `Code generated … DO NOT EDIT.`），接入 `npm run contracts:check`、`agentloop-contract.test.ts` 与禁手写守卫 `agentloop-boundary.test.ts`；并在 `docs/design/gen2/declaration-ledger.md` 登记清单及 **`DEBT-AGENTLOOP-RUST-01`**（Rust 生成链在 Phase 2 引入第二种语言 provider 前补齐）。 |

### 9.1 Phase 0 已知接缝（进入 Phase 1 前复核）

- **`LoopCompactionRef`（见 AL-03）**：`HostLoopSession.compact` 当前要求 provider 提供不透明的 `compaction_id` + `continuity_ref`。Phase 1 跨进程化或 Phase 2 换语言前，需决定保留为契约字段还是收回宿主生成。
- **`recovered_tool_batch` / 恢复字段**：PR #53 说明其目前作为 Phase 0 行为保持边界，Phase 1 前决定是否收口为纯中性 transcript 标记并回写本文。
- **PR 依赖关系**：本裁决依据 PR #53（`agent/loop-provider-phase0`）的实际实现补记；待 PR #53 合入 `main` 后，若实现细节有调整需同步修订本节。

### 9.2 Phase 1 跨进程实现（已落地）

- **契约**：`contracts/agentloop/v1/loop.schema.json` + `cases.json` 新增严格封闭的 `HelloFrame` / `HelloOkFrame` / `RunStartFrame` / `ModelTurnFrame` / `ExecuteToolFrame` / `CompactFrame` / `RpcResultFrame` / `RpcErrorFrame`（复用 `RpcError`）/ `AbortFrame` / `RunOutcomeFrame` 与 `RpcFrame` 联合；所有帧带必填 `rpc_id`，`rpc_result` 用 `kind` 区分 `model_turn` / `execute_tool` / `compact` 结果，`rpc_error` 只走生成错误 DTO。生成物由 `npm run contracts:gen` 更新、`contracts:check` 守卫。
- **RPC（零 Pi 依赖）**：`agent/src/loop/rpc/` 实现 NDJSON 编解码（默认 4 MiB 行上限、UTF-8 严格解码、粘包/半包处理、EOF 半行拒绝、空行/畸形帧拒绝）、`RpcChannel` 的 `rpc_id` 1:1 请求/响应匹配（未知/重复/错 kind 立即协议致命）、方向帧白名单、断管/输入关闭拒绝待决请求；`serve.ts` 提供单 run provider 侧通用循环。
- **子进程入口**：`agent/src/loop/pi/worker-entry.ts` 是生产 Pi 子进程唯一入口（动态调用 `createPiLoopProvider()`）；启动先把 raw stdout 与 `console.*` 非协议输出重定向到 stderr，再用保存的原始 stdout writer 写 NDJSON，防止 Pi 库/导入期输出污染协议。
- **宿主 ProcessLoopProvider**：`agent/src/loop/process/process-provider.ts` 每 run `spawn` 一个 Node 子进程（无池），`cwd = input.work_dir`；环境变量只从 `CHILD_ENV_KEYS` 白名单传入（排除 DB/平台凭据/`NODE_OPTIONS`）；`hello_ok` 严格核对 protocol / provider_id / 固定 capabilities，失败即关闭子进程；`AbortSignal` 时发 `abort` 帧 → `abortGraceMs` 后 `SIGKILL` → 等 `close` 返回后才交给 `HostLoopSession.dispose()` 删 work_dir；子进程退出、断管、畸形帧只映射为 failed 结果，绝不伪造 succeeded。
- **配置与双模**：默认 `BASHART_AGENT_LOOP_PROVIDER=pi-process`；显式 `pi` 保留 in-process 路径。`agentloop-host-contract.test.ts` 用同一套真实 Pi 场景对 in-process / process 双模复跑：reasoning_level、工具调用、审批挂起、checkpoint+injected+pending 恢复、阈值 compaction、外部取消；另有 `agentloop-rpc.test.ts` / `agentloop-process-provider.test.ts` / `agentloop-worker-entry.test.ts` 覆盖编解码异常、断管、stdout 污染、env/cwd、abort 回收与失败不伪造。
- **范围**：仅 `agent/` + `contracts/agentloop/v1` + 文档；未改 Go/backend、DB 迁移、web、PR #51。

---

## 10. 补充边界：与 bashArt Agent 已落地工作对齐（2026-12-24）

> 本节由 bashArt agent 工作线根据本工作线已落地（本地提交，待合入 main）的 reasoning P1 与 B1 审批拒绝理由补充，把现有实现中的边界纳入本提案。不改变 §9 AL-01~05 的待拍板状态；其中 §10.1–§10.4 是 Phase 0 契约/验收必须满足的补充条款。

### 10.1 Reasoning（已落地 P1，Phase 0 必须行为保持）

已落地链路：`logicalmodel` revision `capability_spec_json.reasoning`（`{supported, levels, default?}`，规范 Pi 词表）→ `/api/models` 与平台 profile 投影 → web 选择 → `agent_messages.reasoning_level` → `Snapshot.reasoning_level`（宿主冻结）→ Pi provider → Go `modelStepRequestObject.Reasoning` → `provider/text` 映射 OAI 两协议。P1 暂定只做 OpenAI 系请求侧（`chat-completion` 的 `reasoning_effort`、`openai-response` 的 `reasoning.effort`），`claude-api` 不接收非 off reasoning；不做 thinking 回程与 `usage.reasoning` 计费/展示。

| 现有实现 | Phase 0 目标归属 |
| --- | --- |
| `agent/src/agentcore/snapshot.ts` 的 `Snapshot.reasoning_level`、`agentcore/profile.ts` 的解析/默认/拒绝、`management/*`、`store/*`、migration `0003`、`frames.ts`、`protocol.ts`、`contracts/agentprotocol` | **host / 协议，不动**；`Snapshot.reasoning_level` 仍是唯一冻结源 |
| `agent/src/worker/pi-session.ts` 的 `model.reasoning`、`createAgentSession({thinkingLevel})`、`ThinkingLevel` 类型 | **`loop/pi` provider 内部**（允许出现 Pi 类型） |
| `agent/src/worker/model.ts` 中从 Pi `callOptions.reasoning` 取等级并写入 `ModelRequest.reasoning`、request fingerprint 组装 | **拆分**：Pi `callOptions` → 中性等级的转换归 provider；`ModelRequest.reasoning`、step id、fingerprint、重试、usage 归 host；provider 契约输入用 §4.1 `reasoning_level`，不再靠 Pi callOptions 作为跨边界的等级传递 |
| `backend/capability/logicalmodel/reasoning`、`assembly/agentworker_catalog.go` 的 reasoning 投影、`capability/provider/text` 的 OAI 映射与 claude 拒绝 | **Go / 能力包，不动**（Go 仍对 loop 实现零知情） |

**Phase 0 新增验收**：

1. run 输入携带冻结的 `reasoning_level`（缺失=off）；同一输入下 Pi provider 与未来任意 provider 传给宿主 `modelTurn` 的规范等级一致；`off`/缺失时 Go `modelStep` 请求不出现 `reasoning` 字段。
2. 非法或模型不支持的显式等级在宿主发送/快照期即拒绝（`invalid_input`，不 clamp）；模型能力投影来自 `logicalmodel` revision，不在 provider 里重建能力表。
3. provider 不定义 `reasoning_effort`/`reasoning.effort` 等 wire 词；这些映射仍留在 Go `provider/text`。

### 10.2 Thinking 回程：明确不做

当前 Agent 与 Go `model-step` 均只落 text + tool_calls（`storedModelStepResult` 无 reasoning 字段；Node `partsFromPiContent` 丢弃 thinking）。本方向**不实现** thinking blocks / signature 回程，也不把它作为 Phase 0 的前置：中性 transcript 与 assistant turn 只含 text / asset / tool_call；provider 不得以私有字段或旁路把 thinking 送进宿主。若产品将来要显示/回传思考内容，另立 `agentprotocol + agentloop/v1` 变更并补 provider 能力握手，不混入本次搬家。

### 10.3 Permission mode / 审批边界

审批策略不进入 provider 输入；未来 permission mode 设计落地时，权威只放在 **Go 控制/凭证与 Node 宿主工具运行时**（`tool-runtime.ts` / `ToolTurnCoordinator` 的 host 侧）：

- `LoopProvider` 不接收 `permission_mode`，不知道 `auto`/`request_approval`，不得在 provider hook 中判定或自动放行；
- `executeTool` 在审批挂起时只表现为等待/可取消，返回中性 tool result/错误；审批记录、回执、幂等仍走宿主 `toolBatch`/`toolAdvance` 与 Go `tools/invoke`；
- permission mode 的冻结、回读与拒绝全部走宿主/Go，不因换 loop 实现而改变。

### 10.4 用户插话 / steering 边界

当前 B1 实现是 web 把拒绝理由作为一条普通 user 消息（`mode: 'interject'`，固定幂等键）交给宿主队列，等当前 run 结束后才被 claim 为下一条消息；Node worker 没有 run 内 steer 通道。`LoopProvider` v1 不定义 steering/emit 端口，因此该行为保持由宿主队列负责，不放进 provider。若未来要真正在 run 内插话，需新增契约能力（宿主向 provider 注入用户消息或取消/重建语义）并同步恢复账本/事件，属另案，不借 provider 私有实现绕过。

### 10.5 工具与能力包

Go 平台工具（包括后续 `task.task.list` / `assets.asset.list` 等平台 scope 工具）仍由 Go 能力包与 assembly 授权映射提供，经既有平台 v1 进入宿主工具端口；工具声明冻结后传给 provider，provider 只按顺序调用 `executeTool`。工具授权、审批、回执和平台目录均不因 loop provider 化而改变，也不得把业务工具逻辑写进 Pi provider。
