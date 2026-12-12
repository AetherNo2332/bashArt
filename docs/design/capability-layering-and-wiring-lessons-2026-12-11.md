# 能力包分层与接线：事件层收敛的架构经验（2026-12-11）

本文从 W8–W11 四个工序与 V-2/V-3/V-4 三项取证中提炼可复用的判断，不是施工记录。
施工细节见 `eventsync-unified-module-施工单-2026-12-11.md`，不变式与准入判据见 `event-layer-contract.md` §11。

一句话结论：**能力包确实要分层，但层不是给"不同复杂度的消费端"准备的档位；层是按不变式归属切出来的边界。**
防止消费侧自造不靠"多接一层"，靠三件事——把选层裁决写成判据、把接错层写成 CI 失败、把重复实现写成测试失败。

## 0. 为什么需要这一节

本轮全部工序**没有新建任何一层**。`eventbus/{bus,transport,frame,contract}` 与 `eventsync` 在 W8 之前就已存在，
四个工序做的全是"收口 + 接线"。这说明能力包分层的常见失败态不是"层不够"，而是：

1. 层够了，但消费端不知道该接哪一层，于是各自实现一份；
2. 层接错了，因为层的形状与消费者数据模型不匹配；
3. 接错和自造都没有任何机制拦截，只能靠评审记忆。

## 1. 分层不产生采纳，形状匹配才产生采纳

本轮最硬的一条实证（W9 前后实测）：

| 层 | 层次位置 | 生产消费者 |
| --- | --- | --- |
| `eventbus/bus`（MemoryBus / ReplayWindow / DedupWindow） | 底层状态 | **0** |
| `eventbus/transport`（`SSEHandler` / `ServeWS`） | 中间传输 | **0** |
| `eventbus/frame`（帧布局 + 游标读取） | 最底层字节 | **4** |
| `eventbus/contract`（游标编码与合并策略） | 编码原语 | 2（`frame`、`eventsync`） |
| `eventsync`（水位、缺口、确认） | 协议编排 | 2（`canvas/eventsync_adapter`、`canvas/commands`） |

`transport` 的层次完全正确、抽象也合理，但至今零生产消费者；比它更低的 `frame` 在 W9 之后立刻被 4 个端点接上。
原因只有一个：**`transport` 要求消费者提供 `bus.Subscriber`（订阅后转发），而现有 SSE 端点全是"从 DB/service 拉增量"。**
消费者必须先把自己的数据源改造成层能接受的形状，这就接不上了。

由此得到选层原则：**层的输入越接近原始字节或原始字符串，可复用面越大；一旦层对"数据从哪来"有假设，就只能被同类消费者接入。**
按可复用面排序：`frame` > `contract` > `transport` > `bus`。

配套一条诚实的数据：后端 `eventbus/facade.go`（116 行、12 个纯转发函数）的唯一生产导入方是 `internal/eventsync/contract.go`。
**门面存在、转发齐全，不等于被采纳**——真正被接的是它内部转发到的具体层。统计"能力包采纳度"时不能数门面。

## 2. 分界线是"协议缺口 vs 领域语义"，不是"通用 vs 领域"

本轮 9 个回流点每一条都能回答同一个问题：这是协议还是语义？

| 类型 | 判据 | 归属 |
| --- | --- | --- |
| 领域语义 | 节点含义、草稿保护谓词、变更集内容、哪些字段算数据承载 | 留消费端 |
| 协议缺口 | gap 判定、锁内提交与 CAS、部分应用不得确认、重试幂等、游标来源、帧字节布局、游标推进口径 | **回流通用层** |

一旦改用"这段代码被几个人用"来划线，协议缺口就会被误判成领域特例，然后在第二个消费端复制一份。

W11 是活证据：两个 Agent 客户端各持一份"哪一帧可以推进游标"的判定，而且**口径相反**
（`services/api/agent.ts` 用白名单、`sdk/agent/client.ts` 用黑名单）。今天等价，明天新增一个带 `seq` 的帧就漂移。

## 3. 防止消费侧自造的三件东西

没有一件是"分层"本身。

**其一，单一读取点 + 单一错误文案。** `frame.ReadCursor` 是唯一读取点，`ErrNumericCursorRequired` 是唯一文案。
想自造的人必须自己写一份非法游标处理，会在日志和测试里立刻显形。同理前端 `agentEventFrame` / `agentEventCursor` 是唯一判定点。

**其二，守卫把"接错层"变成 CI 失败。** 后端 `architecture/composition_guard.go` 的 `allowedHandlerSubpackages`
**只放行 `internal/eventbus/frame`**——handler 想 import `transport` 或 `bus` 直接被拦下；`NewSSEWriter` 单独登记在 `allowedHandlerNewHelpers`。
这比任何文档都有效：它让"图省事直接用 transport"在物理上做不到。前端 eslint 的 `no-restricted-imports` 对 `@/services/event-bus/*` 做同样的事。

**其三，源码级守卫测试钉住"同一判定只允许一处"。** W11 新增的 9 例里包含断言：两个客户端文件必须含 `agentEventCursor(` / `agentEventFrame(`，
且不得残留 `Number.isSafeInteger(event.seq)` 或 `JSON.parse(message.data) as AgentEvent`。重复实现一出现测试就红。

## 4. 通用层留端口，不留策略

消费侧自造的真实动机不是懒，是"通用层表达不了我的情况"。正确形态是**让消费端注入"怎么取"，而不是让它自己发请求**：

| 端口 | 层不知道的事 | 层负责的事 |
| --- | --- | --- |
| `SSESubscribeRequest.cursorFrom?(message)` | 权威游标在 JSON 载荷的哪个字段 | 注入 URL/header、数字游标只前进 |
| `commit`（替代裸 `persist`） | 消费端持久层长什么样 | 锁内 CAS、两键原子写、失败不推进 |
| `reduce` 返回 `{state, effect}` | 变更集如何应用 | 存在 blocked 即不得确认 |

`commitPerPage: true` 是开关不是端口，因为它不改变控制流归属。

**反例已写进契约 §11.1（W9 实测）**：抽帧层时最容易顺手"统一"掉的是各端点的**写失败语义**——
`writeTaskTextSSE` 静默丢弃、`writeAgentSSE` 返回 error、`agentWakeSSE.write` 写成功才推进游标，三者本来就不同。
W9 的做法是把**字节布局**统一、把**失败语义**留在调用点（`agent.go` 心跳失败仍不中断流）。
**凡"统一"会改变控制流的地方，都不属于通用层职责。**

## 5. 泛化的验收标准是删除量，不是抽象数量

本轮全部泛化都是删除式的：

| 工序 | 新增 | 删除 | 净额 |
| --- | --- | --- | --- |
| W8 前端游标来源单点化 | `cursorFrom` 端口 | 两个逐字相同的 `streamURL`、`rewriteTaskTextStreamCursor`、`withoutLastEventId` | **−43 行** |
| W9 后端帧与游标回流 `frame` | `frame/cursor.go`（71 行） | `taskTextEventCursor`、`firstAgentCursor`、`writeTaskTextSSE`、`writeAgentSSE`、`agentWakeSSE.write`、三处心跳字面量 | **−63 行** |
| W10 canvas 适配器下沉 | `contracts.ts`（257）+ `adapter.ts`（268） | `canvas-event-consumer.ts` 426 行 | **−426 行**（1297 → 871，−32.8%） |
| W11 Agent 游标判定单点化 | `agent-event-cursor.ts`（53 行） | 两处 `cursorFrom` 的 `JSON.parse` + 三重校验、两处 `onMessage` 同口径判定 | 约 **−18 行** |

反过来，"只加参数不减代码"的泛化必然留下两份真相：旧路径还在跑、新路径没人删。
契约 §11 的附加要求（新增能力必须同时给出它将删除哪段既有实现）就是防这个。

## 6. 不接入清单优先于接入清单

契约 §11.1 那五条（`bus` / `transport` / 前端 `createEventBusClient` / 给 `lib/event-sync` 找第二消费者 / `canvas/realtime.go`）的价值高于 9 个回流点。
因为**没有"明确不做"的清单，任何一次评审都会以"顺手接上"收场**，而其中三条接上就是错的：
`ReplayWindow` 是进程内内存态（多实例下会产生错误的"我这里有历史"）、`transport` 的数据模型不匹配、`RealtimeHub` 六成是 presence 状态机。

配套统计纪律：`frame` 有 2 处**伪消费者**——`handler/drama_routes.go:57` 与 `handler/ecommerce_skill_catalog_routes.go:37` 是 `application/zip` 下载路径，
只借 `NewSSEWriter(...).Flush()` 当 flusher，与 SSE 无关。不核对"它到底在干什么"，"4 个消费者"会虚报成 6 个，准入判据 1 就被污染。

画布生成也列入**不接入**清单：不接 creationplatform 的提交网关与 TS SDK。
理由：运行域归 `task`、冻结函数由 `generation` 实现且只读 canvas 门面，CP 通用合同装不下节点绑定 / 文档版本 / 结果放置，强推还会踩 `CPDT-01` 视频推导双真相（用户裁决仅登记技术债、暂不施工）。
裁决全文见 `canvas-node-data-model-2026-12-12.md` §7.1。

## 7. 工序顺序

先做**语义最确定、争议最小**的层（W8/W9：字节布局与游标读取），后动编排层（W10：1297 行的消费端）。
反过来先动编排，会在"到底该抽什么"上无限争论。

另一条：W11 不在计划内，是复核 W8 时发现的**新引入的口径漂移**。收敛一层会暴露相邻层的分叉，
所以每轮收敛后要专门做一次"相邻层口径核对"，不要假设收敛是局部手术。

## 8. 架构守卫能把哪些接线错误变成 CI 失败

### 8.1 已有守卫（可直接复用，不要另建）

| 守卫 | 位置 | 拦住的接线错误 |
| --- | --- | --- |
| `allowedHandlerSubpackages = {internal/eventbus/frame}` | `architecture/composition_guard.go:14-16` | handler 越层 import `transport` / `bus` |
| `allowedHandlerNewHelpers = {frame.NewSSEWriter, creationplatform.NewError}` | 同上 `:22-25` | handler 用未裁决的构造函数直接造帧 |
| `handlerSubpackageFindings` | 同上 `:70-90` | 上述两条的实际检查实现，负例见 `composition_guard_test.go:47` |
| `no-restricted-imports` 的 `@/services/event-bus/*` | `web/eslint.config.js:76-97` | 业务代码越层 import transport / parser 内部模块 |
| `no-restricted-syntax`（EventSource / WebSocket / `Accept: text/event-stream`） | 同上 `:99-124` | 绕过 transport 自建连接 |
| 依赖方向 baseline（只降不升） | `web/scripts/architecture-baseline.json` | 新增反向依赖 |

这一组已经构成"接线正确性守卫"的雏形：**它的本质是把已裁决的接法固化成白名单，而不是自动发现正确接法。**

### 8.2 可新增的守卫（按性价比排序）

**① 手写 SSE 帧字面量守卫（后端 AST）——性价比最高，且现在就能抓到真实缺陷。**

规则：生产 Go 代码中，除 `internal/eventbus/frame` 与 `internal/eventbus/transport` 外，
禁止手写帧字面量直接写 `c.Writer`。

**判定条件必须是"以帧字段开头 且 含帧终止空行"，缺一不可。** 已用真实 AST 原型在三版规则上实测（扫描 2,472 个生产文件，排除测试、`testdata`、`third_party` 与 `frame`/`transport` 自身）：

| 规则版本 | 命中文件数 | 结果 |
| --- | --- | --- |
| 子串包含 `"data: "` 等 | 10 | **误报 9**：`"plugin data directory is invalid"`、`"add tasks.canvas_id"`、`"decode streamed audio data"` 等错误文案全中 |
| 行首匹配帧字段 | 14 | **误报 12**：`": "` 分隔符、`"decode Agent event: %w"`、facade 报错文案全中 |
| 行首匹配 **且** 含终止空行 | **2** | 零误报，见下 |

第三版的 2 处命中都是真实手写帧，且**其中一处是 W9 的漏网者**：

```
backend/internal/handler/ecommerce_agent_stream_routes.go:46   "data: %s\n\n"
backend/internal/handler/ecommerce_agent_stream_routes.go:67   ": preparing\n\n"
backend/internal/handler/routes.go:235                         ": connected\n\n"
```

`routes.go:235` 是**半合规**的：该处紧接着就 `frame.NewSSEWriter(c.Writer)` 走 `WriteJSONSequence`，只是开场注释帧还没收口。`frame` 当前只有 `WriteHeartbeat`（固定文案），**没有通用的注释帧入口**，所以守卫引入时必须同时补一个 `WriteComment(text string)`，把开场提示帧收口——而不是给该行登记豁免。这也说明守卫常会顺带暴露帧层的接口缺口。

`ecommerce_agent_stream_routes.go` 则是**真漏网**：该文件手写 `c.Writer.Flush()`、私有心跳文案 `": preparing"`（不是标准 `": heartbeat"`），是第 5 个 SSE 生产者，W9 的"4 处已接 `frame`"未覆盖它。**这条守卫的价值不在于抓历史债，而在于证明"一次性清扫必然漏"——漏的那处只有在规则存在时才不会再漏。**

**② 前端 SSE 载荷解析白名单守卫（eslint `no-restricted-syntax`）。**

规则：`JSON.parse(message.data)` 只允许出现在 `src/services/event-bus/**` 与已裁决的消费点白名单内。
实测当前 4 处：`sdk/agent/client.ts:271`、`services/api/agent.ts:334`（两处 Agent 已合规——parse 后交给 `agentEventFrame`，属必要的一次解析）、
`services/api/task-center.ts:748,792`（任务文本流，尚未裁决）。

注意这条守卫的**边界**：它禁的不是 `JSON.parse`，而是"重复实现帧判定"。Agent 两处保留 parse 是因为 `onMessage` 还要读 `run_snapshot`，
这是域语义，不是协议缺口。守卫应表述为"帧类型判定必须调用 `agentEventFrame`"，而不是"禁止 parse"。

**③ `Last-Event-ID` 字面量守卫（后端 AST + 前端 eslint）。**

规则：`Last-Event-ID` 只允许出现在 `frame/cursor.go` 与 `sse-transport.ts`。
这条直接固化 W8/W9 的单点化成果，防止"我只要发个 header"式的第二次分叉。

**④ 门面采纳度**——不建议做。数门面导入数会鼓励"为了指标而 import"，与本轮结论相反。

### 8.2.1 可行性结论（已实测，不是推测）

第 ① 条守卫已用真实 AST 原型跑过三版规则（`go/parser` 扫全部生产文件，2,472 个文件，约 5 秒），结论如下：

- **技术上完全可行**：不需要新增依赖，可并入现有 `backend/internal/architecture` 的 `scanner`，复用 `InScope`（已排除测试、`testdata`、`third_party`）。
- **规则设计是唯一难点**：宽松规则误报 9–12 处，全是错误文案与 `": "` 分隔符。必须用"行首匹配帧字段 **且** 含 `\n\n`"双条件，才能降到零误报。
- **它抓到的第一件事就是 W9 的漏网者**，是"一次性清扫必然漏"的直接证据。
- **它会顺带暴露帧层接口缺口**：`frame` 没有通用注释帧入口，导致 `routes.go` 与电商流各自手写开场提示帧。

第 ② 条（帧判定调用守卫）与第 ③ 条（`Last-Event-ID` 字面量守卫）未做原型，但形态与第 ① 条同构：都是"字面量或调用点只允许出现在指定模块"，可用同样的 `BasicLit` 遍历实现；前端侧直接落到 eslint 的 `no-restricted-syntax`，不需要写新脚本。

### 8.3 守卫覆盖不到的部分（必须靠判据与评审）

| 问题 | 为什么守卫做不到 |
| --- | --- |
| 该接 `frame` 还是 `transport` | 需要判断消费者数据模型与层的输入形状是否匹配，静态不可判 |
| 层要不要新增第二个消费者 | 判据 1（≥2 真实消费者）是事实判断，不是语法事实 |
| 某段逻辑是协议缺口还是领域语义 | 需要语义裁决；守卫只能固化裁决结果 |
| 泛化是否真的减少了实现 | "删除量"需要人工核对，`diff --stat` 可辅助但不能替代审查 |
| 通用层是否越界改了控制流 | 例如统一写失败语义——语法上完全合法，语义上是错的 |

因此守卫的正确定位是：**把已经裁决过的接线固化成不可回退的约束**。它不产生裁决，只防止裁决被遗忘。
没有判据表，守卫只会把错误接法也一起固化下来。

## 9. 判据速查

1. 这段逻辑是协议缺口还是领域语义？协议缺口回流，领域语义留下。
2. 目标层的输入形状与消费者数据模型匹配吗？不匹配就说明该接更低的层，而不是改造消费者。
3. 这个能力已有 ≥2 个真实消费者，还是跨域同构的执行协议？两者都不是就留在消费端。
4. 这次泛化删除了哪段既有实现？说不出来就拒绝。
5. 有没有把"不该接"的设施写进不接入清单并附理由？
6. 这次收敛之后，相邻层有没有出现新的口径分叉？


---

## 附录 A：原 AGENTS.md §11.1 原文（2026-12-11 迁入）

> AGENTS.md §11 的九条判据仍是规范正文，§11.1 的完整原文迁到此处备查。内容与本文 §8 重叠（§8 是本轮实测后的重写版，含 2,472 文件 AST 原型数据），两者冲突时以 §8 为准。

守卫的定位是**把已裁决的接法固化成不可回退的约束**，它不产生裁决，只防止裁决被遗忘。已有机制：`backend/internal/architecture/composition_guard.go` 的 `allowedHandlerSubpackages`（只放行 `internal/eventbus/frame`）与 `allowedHandlerNewHelpers`（`frame.NewSSEWriter` 等），让 handler 越层 import `transport`/`bus` 在物理上做不到；前端 `web/eslint.config.js` 的 `no-restricted-imports`（`@/services/event-bus/*` 内部路径）与 `no-restricted-syntax`（EventSource / WebSocket / `Accept: text/event-stream`）做同一件事。新增能力包接线时优先扩这两个白名单，不新建第二套守卫。

可新增且按性价比排序：

1. **手写 SSE 帧字面量守卫（后端 AST）**：除 `internal/eventbus/frame` 与 `transport` 外，生产代码禁止 `"data: "`/`"event: "`/`"id: "`/`": heartbeat"` 字面量与直接 `Fprint*` 到 `c.Writer` 组帧。只扫生产文件（沿用 `InScope`），测试自建假上游 SSE 服务属合法。
2. **帧判定调用守卫（前端 eslint）**：帧类型判定必须调用 `lib/agent/agent-event-cursor` 的 `agentEventFrame`；规则表述为“禁止重复实现帧判定”，不是“禁止 `JSON.parse`”——`onMessage` 仍需解析以读 `run_snapshot`，那是域语义。
3. **`Last-Event-ID` 字面量守卫（后端 AST + 前端 eslint）**：只允许出现在 `frame/cursor.go` 与 `sse-transport.ts`，固化游标载体单点化。
4. **不建议做门面采纳度守卫**：数门面导入数会鼓励“为了指标而 import”，与本节结论相反。

第 1 条已用真实 AST 原型实测（`go/parser` 扫 2,472 个生产文件，约 5 秒，零新增依赖，可并入现有 `scanner` 并复用 `InScope`）：宽松规则误报 9–12 处（错误文案与 `": "` 分隔符），**必须用“行首匹配帧字段 且 含 `\n\n`”双条件才降到零误报**；第三版命中 2 处，其中 `handler/ecommerce_agent_stream_routes.go:46,67` 是 W9 未覆盖的第 5 个 SSE 生产者，`handler/routes.go:235` 则暴露了 `frame` 缺通用注释帧入口（当前只有固定文案的 `WriteHeartbeat`）。引入该守卫时须同时补 `WriteComment` 把开场提示帧收口，不给命中行登记豁免。详见经验文档 §8.2.1。

守卫覆盖不到、必须靠判据与评审的四类问题：该接哪一层（需判断输入形状是否匹配）、要不要新增第二个消费者（判据是事实判断）、某段逻辑是协议还是语义（需语义裁决）、泛化是否真的减少了实现（删除量需人工核对）。**没有判据表，守卫只会把错误接法一起固化下来。**

