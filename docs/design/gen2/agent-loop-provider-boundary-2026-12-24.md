# Agent Loop 提供方边界（可替换 loop 的预先架构）

- 日期：2026-12-24（Asia/Shanghai）
- 状态：**【新·目标】设计提案（【待拍板】，未实施）**——本文只定义边界与施工约束，不代表当前代码已经具备该边界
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

- **Run 输入（中性）**：`run_id`（仅日志/关联）、中性 transcript（role = user/assistant/tool，内容为结构化 parts：文本、资产引用、tool_call）、本轮新输入或「无新输入、仅续跑」标记、可用工具声明（name/description/input_schema；不含审批策略）、模型窗口/最大输出/步数上限等服务端冻结上限。
- **中止信号**：lease 丢失、取消、drain 截止都通过宿主侧取消信号终止；provider 不发终态请求。
- **输出 `LoopOutcome`**：`succeeded{finalText}` / `failed{code, message}` / `canceled`。终态、释放与错误归类由宿主写。

### 4.2 provider → 宿主：两条必需端口 + 一条可选能力

| 语义操作 | 输入 | 宿主做什么 | 返回 |
| --- | --- | --- | --- |
| `modelTurn` | 中性消息列表（含 assistant tool_calls 与 tool 结果）、工具名列表 | 分配/复用 `step_id`、上下文富化、canonical content 序列化、调 Go `modelStep`、按分类重试、派生 `text_delta`/`tool_call` 事件并入 outbox、换算 usage | 中性 assistant turn：文本/parts、`tool_calls`、`stop_reason`、原始 usage |
| `executeTool` | 单个 `{call_id, name, args}`（按模型返回的顺序逐个调用；provider 声明顺序执行） | 由上一轮 `modelTurn` 返回的全部 `tool_calls` 建批；处理 `toolBatch`/`toolAdvance`、审批挂起等待、回执、幂等重放、Go `tools/invoke`/`tools/result`、派生 `tool_result` 事件 | 中性工具结果：内容 parts、`is_error`、可分类错误 |
| `compact?`（可选能力） | 当前 transcript 与原因 | 阈值判定（轮后）、校验候选、经 `compaction.request` 提交 checkpoint，只有接受才推进；拒绝/stale 即失败 | `{summary, replaces_through_index, tokens_before, tokens_after}` |

说明：

- **模型步不是流式 token 通道**：现行 Go `modelStep` 返回完整 `ModelStepResult`（`agent/src/frames.ts:64`），宿主据完整 turn 派生增量事件；因此契约不要求 provider 提供 token 级流式，provider 只需消费完整 assistant turn。是否支持流式属于后续扩展，不进首版契约。
- **工具批对 provider 不可见**：宿主在 `modelTurn` 返回时已拿到全部 `tool_calls`，据此完成批次分类；之后每个 `executeTool` 只是推进该批次的下一项。审批挂起表现为 `executeTool` 的等待（可被取消信号打断），不改变 run 终态（与今天「审批挂起不落终态」一致）。
- **压缩**：阈值判定、候选校验、checkpoint 提交与确认永远在宿主；Phase 0 为保持行为不变，允许 provider 通过 `compact?` 继续产出与今天一致的候选（摘要生成方式暂留 provider），目标态可把摘要生成也移到宿主单份实现（见 §9 AL-03，待拍板）。
- **事件**：provider 不需要 `emitEvent` 端口；`text_delta`、`tool_call`、`tool_result`、`status` 由宿主围绕 `modelTurn`/`executeTool` 的输入输出确定性派生，事件 id 与 `confirmed_seq` 仍由宿主 outbox 管理。若未来需要 provider 级进度（非权威），以可选能力扩展。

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
| **Phase 1** | provider 跨进程化：Node 宿主经本地 RPC（建议 stdio NDJSON）驱动同一 TS Pi provider；每 run 一个子进程，沿用每 run 独立 workdir | 无（仅进程边界；崩溃/中止沿用现有 lease/recovery 行为） | Phase 0 验收 + 现有 V1/V2（接管、审批、取消、回执间隙对账、SSE 续读）以跨进程 provider 复跑通过；kill provider 进程后与今天 worker 崩溃同结果 |
| **Phase 2（可选，另案）** | 第二种 provider（如 Rust `rpi-agent` 薄宿主）实现同一语义契约；同一 conformance + V1/V2；切换后按「不留兼容层」规则删除 TS provider | 换 loop 实现 | 单一默认 provider，不双写、不长期并存两套路径；不改变 Go/表/平台契约；回滚只切 Node 配置 |

本 PR 只包含设计文档，不授权/不预做 Phase 0 代码。

## 8. 验收口径（若按本文施工）

- **Phase 0（行为不变）**：现有测试全绿、既有契约向量字节一致、无 Go/DB/公共 API 变更、Pi import 仅限 provider 目录、宿主侧循环无关逻辑单份。
- **Phase 1（边界成立）**：跨进程 provider 与进程内 provider 跑同一套 provider 无关契约用例结果一致；租约丢失/取消/审批挂起/恢复对账语义逐项与现状一致；provider 被杀不写终态、由既有接管路径恢复。
- **Phase 2（换 loop）**：任何新 provider 只需实现 §4 语义契约 + 声明 §4.3 能力；Go、平台 v1、Agent 表、管理 API、面板契约零改动。
- **非目标**：不引入 Go↔loop 直连；不让 loop 直调上游/持凭据/写库；不做双 loop 并跑或运行时静默回退；不改变现有冻结协议与账务口径；不在本提案中承诺具体时间表。

## 9. 待拍板项

| 编号 | 事项 | 建议 | 状态 |
| --- | --- | --- | --- |
| AL-01 | 边界落点 | loop provider 边界定义在 Node worker 内（推荐）；Go 零知情，禁止 Go 拉起/直连 loop | 【待拍板】 |
| AL-02 | 进程形态 | Phase 0 进程内；Phase 1 每 run 一个子进程（沿用每 run 独立工作目录与既有崩溃/租约语义），不做常驻 loop 池 | 【待拍板】 |
| AL-03 | 压缩归属 | 阈值、候选校验、checkpoint 提交与确认永远归宿主；Phase 0 保留 provider 现有摘要生成以保行为不变，目标态可把摘要生成收归宿主单份 prompt | 【待拍板】 |
| AL-04 | 本地 RPC 传输 | Phase 1 默认用 stdio NDJSON（沿用现有帧校验风格，不开网络端口） | 【待拍板】 |
| AL-05 | 新契约清单准入 | Phase 0 施工前在 `declaration-ledger.md §2` 登记 `agentloop/v1` 清单并落三件套（或登记债务 + 退出条件）；真源放 `contracts/agentloop/v1/` | 【待拍板】 |

拍板后：本文件状态改为「已裁决」，按 Phase 0 另开施工 PR；若拍板否决，保留本文作被放弃口径的记录。