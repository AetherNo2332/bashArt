# Agent SDK 2.0 与统一面板施工计划

**目标**　在不构造 `bootstrap.Host` 的情况下，用统一面板完成首次发送、刷新恢复、续聊、审批和会话管理。业务页面只传 `scope` 与可选 `selection`，业务后端只注册工具和上下文提供器。

**依据**　[设计稿](https://github.com/AetherNo2332/bashArt/blob/e645606f0/docs/design/agent-sdk-v2.md) 和 [接口 §5、§6.4](https://github.com/AetherNo2332/bashArt/blob/e645606f0/docs/design/agent-sdk-v2-interfaces.md)。代码基点 `codex/agent-sdk-v2` 的 `412d6ae64`。Go、GORM、SQLite/PostgreSQL、React/TypeScript、Pi Worker。

## 排程修改

本计划替换原 SDK 排程中将 `RuntimePorts` 接回 Host 的步骤。PR #10 的 S1 无 Host、S2 结构收口、S3 完整验收继续有效。业务 SDK 与面板管理 API 分离，`cmd/server` 只创建实例并注入具体端口。禁止通过闭包、方法值、全局查找或聚合对象重新持有 Host。保持架构基线只减不增。Task、Generation、Creation SDK 最终形态及新自动唤醒继续暂缓。

先完成 M0，随后 M1、M2、M3、M4 从同一提交并行，M5 串行合流，M6 独立验证。使用原生 DeepSeek 编码代理和独立工作树，每组独占下列路径。跨组变更交给集成代理，复审与验收由未参与编码的代理负责。每批先写能暴露旧行为的测试，再实现、复验并本地提交。报告 SHA、测试命令、失败和未覆盖项。

## 重点复审

| 风险 | 验收位置 |
| --- | --- |
| 首发提交后响应丢失、并发重试、队列写入失败 | M1 验证记录数和事务回滚 |
| 同一用户跨对象、切换账号后的迟到事件 | M2、M3 验证服务端拒绝和面板丢弃 |
| 尚未生成 Run 就刷新，或暂停后重启 | M1、M3、M5 验证列表和调度恢复 |
| 审批后改选、撤权、重复批准或旧租约接管 | M4、M6 验证目标、权限和写入次数 |
| 补写旧路径导致重复执行或重复扣费 | M5、M6 验证唯一入口、账单和回执 |

## M0　冻结面板协议与包边界

- [ ] 新建 `backend/internal/agent/management/contracts.go`、`contracts_test.go`。面板使用 `Sessions`、`Messages`、`Runs` 三个窄接口。`sdk` 只给业务提供类型化工具与上下文合同。盘点 `sdk/session.go` 的消费者，等 M5 同批改完后移除旧公开管理类型。
- [ ] 定义 `Messages.Send(context.Context, SendRequest) (SendResult, error)`。请求包含 `Scope{Type, ID}`、可空 `SessionID`、`IdempotencyKey`、`Text`、有序 `[]Selection`。保留模型、技能、预算、队列模式与回答原问题所需的现有字段。主体来自可信上下文，定义由服务端解析。结果含 `SessionID`、`MessageID`、可空 `RunID` 与投递状态。已有 `conversationId` 与管理层 `SessionID` 指向同一标识，映射只在传输边界做一次。
- [ ] 固定会话列表、详情、历史、重命名、归档、删除，消息队列与撤回，运行查询、订阅、审批与取消的请求、错误和游标。复用现有 `/agent/conversations` 与 `/agent/runs/:id` 路由，建议首发增加 `POST /agent/conversations/messages`，续聊保留 `POST /agent/conversations/:id/messages`，均进同一 `Send`。旧 `DELETE /agent/conversations/:id` 先核对归档语义，禁止静默变成硬删除。冻结 `web/src/sdk/agent/contract.ts`，M5 由集成代理将 `backend/internal/handler/openapi.yaml` 和实际路由一起提交，避免规范先于实现。
- [ ] 在 `management/ports.go` 明确依赖方向。M2 从可信上下文获取主体并调用目标授权服务，向 M1 提交已授权的发送请求。M1 的 `Accept(ctx, request)` 原子返回会话与消息回执，M4 按持久消息 ID 领取工作，重新授权后才生成 Run。Web 只消费 M0 的传输合同。冻结各端口的具名请求、结果、错误与事务边界，禁止 agent 子包反向依赖管理实现。
- [ ] `TestSendContract` 覆盖首发无 RunID、续聊无活动运行、多选快照、缺作用域和伪造身份字段。运行 `go test -count=1 ./internal/agent/management`，用同组 JSON 样本核对 Web 请求和返回值。冻结合同后分工作树。

## M1　会话持久化与首条消息事务

独占 `backend/internal/model/agent_message_queue.go`、新增 `model/agent_session.go`、`database/migrations_agent_sessions.go`、`repository/agent_sessions.go`，修改 `repository/agent_message_queue.go`、`repository/cloud_agent_conversations.go`、`agent/message`、`agent/queue` 和对应测试。路径均相对 `backend/internal`。

- [ ] `TestFirstSendConcurrentReplay`、`TestFirstSendRollback`、`TestQueuedSessionVisibleBeforeRun` 先证明当前 `message/enqueue.go` 与 `WithAgentConversation` 依赖最近一次 Run，不能处理空历史。核对现有表及迁移序号。建议增加以现有 conversation ID 为键的会话记录，保存归属、作用域、定义 ID、标题和生命周期，列表不依赖运行行。保留 `CloudAgentPiSession` 的上下文树职责。
- [ ] 在独立数据库副本验证旧会话按可信持久绑定回填，保留历史 ID、归档状态与 Pi 关联。归属缺失或冲突的记录隔离并报告，不推断归属。新增迁移需同步数据库文档。
- [ ] `idx_agent_message_key` 当前按 `UserID + IdempotencyKey` 唯一，`MessageID` 也使用用户和键。建议保留该索引，给新面板请求派生带版本、无歧义编码的内部键。首发按账户、作用域类型、对象 ID、首发键计算，续聊按账户、会话 ID、请求键计算。查重、消息 ID、入队和下游任务统一使用对应身份。相同键不同请求摘要返回 `conflict`，重放前重新授权。
- [ ] 一个事务写入首次请求的去重凭据、会话、队列与首条消息，允许尚无 Run。提交后才调度。首次调度失败由持久队列重试，禁止伪造首条提示词。已有运行仍走原队列、插话、回答及取消等待规则。
- [ ] 在 SQLite 和隔离 PostgreSQL 运行 `go test -count=1 ./internal/repository ./internal/database ./internal/agent/message ./internal/agent/queue -run 'FirstSend|QueuedSession|AgentSession|MessageReplay'`。核对同键并发仅一会话一消息，故障回滚均为零，同一键跨用户、跨作用域和跨会话互不碰撞。

## M2　可信身份与管理服务

独占 `backend/internal/agent/management` 中除 M0 合同外的实现和测试、`sessioncontrol`、`sessionevent`、`sessionprincipal`。消费 M0 端口，仓储实现由 M1 提供。

- [ ] 复用 `auth`、`authz` 和现有目标授权注册。按账户加载绑定，再校验业务对象、定义和当前操作。个人账户归属不能替代业务对象授权。身份缺失或作用域未登记直接拒绝。
- [ ] 实现会话与运行管理。创建仅由首发触发，续聊不要求活动 Run。归档禁止新消息，删除先阻止发送与审批、处理等待队列和运行、完成清理后移出列表，保留账务和幂等证据。事件续读按 `seq > after` 处理，重连重新授权。
- [ ] `TestSessionScopeIsolation`、`TestDeleteDuringApproval`、`TestRevokeBeforeResume` 覆盖同用户跨业务对象、跨账号、删除并发批准、取消后清理和权限撤销。执行 `go test -race -count=1 ./internal/agent/management ./internal/agent/sessioncontrol ./internal/agent/sessionevent`。

## M3　统一面板和消息客户端

独占 `web/src/sdk/agent` 的客户端与传输、`web/src/services/agent/conversation-{controller,storage,types}.ts`、`web/src/components/agent` 和对应 `web/test`。合同变更交 M0。

- [ ] 复用已有 `identityKey`、草稿、`retryPending()`、侧栏和事件续读。新建不发请求。修改 `conversation-controller.ts` 的 `submit()`，按服务端会话 ID 判断首发与续聊，移除对 `stateValue.run` 的前置要求。发送时固定选择和请求键，响应丢失原样重试。
- [ ] 接入列表、历史、改名、归档、删除、队列、审批与取消。切换账号或作用域时取消旧订阅，对异步结果核对面板实例与归属。恢复最近仍可访问的会话，页面不持有用户或会话 ID。
- [ ] 在 `web` 执行 `bun test test/agent-conversation-controller.test.ts test/agent-conversation-scope.test.ts test/agent-panel-host.test.tsx`。覆盖空草稿零请求、首发超时、排队无 Run 时刷新、A→B→A、账号切换和多选后改选。真实浏览器验收留 M6。

## M4　独立执行、上下文和审批

独占 `backend/internal/agent/{sdkapp,context,runlife,pi,receipt,capability}` 与包内测试。`sdk` 公共声明、Worker wire 与制品由集成代理串行处理。

- [ ] 从已授权的会话绑定创建运行，按定义与版本冻结工具、技能、提供器和能力上限。只用该次运行的目录进行调度，进程全局声明不作授权依据。SDK 写审批和回执从旧画布桥中独立出来，通用流程不引用 `canvas/agentadapter`。
- [ ] 将 `ProviderRunner` 接到模型请求形成处。`OnTurn` 仅在新真人轮次组装，`BeforeStep` 在每个模型步骤执行。保留首轮预读顺序、按实际字节计算的上下文预算、局部读取、变化提醒随 CAS 成功消费。可选提供器授权失败也要中止。
- [ ] `TestProviderFactsReachModel` 检查最终模型输入。`TestApprovalBoundToOperation` 验证批准后改选不会改变目标，同参数跨运行不能复用审批。`TestResumeAfterDomainCommit` 断在业务提交与回执保存之间，恢复后只写一次。执行 `go test -count=1 ./internal/agent/sdkapp ./internal/agent/context ./internal/agent/pi ./internal/agent/runlife`，单列已有红灯并复现归因。

## M5　串行接线与书架验收

- [ ] 集成代理依次接入 M1、M2、M4、M3。独占 `backend/internal/handler/agent*.go`、`backend/cmd/server`、`backend/internal/agent/sdk/session.go`、`agent/src`、制品、共享测试、基线与专题文档。直接注入具体服务、事务仓储与授权端口。同步 Go、Web 和 Worker 合同，只有协议确实变化时才升级对应版本。
- [ ] 新增 `backend/internal/agent/management/acceptance_test.go` 外部测试包，用真实服务和隔离存储装配书架。书架只用于验收。禁止引用旧 Host 夹具、预置审批、测试专用批准回退或直接调用提供器代替模型输入断言。新增架构检查限制 SDK 对内核和业务域的依赖，检查新管理链上的 Host 参数、字段、闭包和方法值。
- [ ] 运行 `go test -count=1 ./internal/agent/management ./internal/handler ./internal/architecture -run 'Session|AgentSDK|AgentConversation|OpenAPI|Workspace'`，检查实际命中用例。随后在同一合流 HEAD 按 PR #10 §7 跑 VM3 五项快检，记录完整日志。

## M6　真实链路、消费者切换与退役

- [ ] 独立验收代理在隔离环境用统一面板、Go、真实 Pi Worker、确定性模型跑书架读写。验证断线接管、重复批准、账单次数、跨账号和晚到事件。内存书架仅能证明进程内幂等，验证业务进程重启后找回结果需使用持久化验收存储。
- [ ] 先切一个已具备对象授权的真实业务，建议短剧只读分析。新会话选定路径，旧运行在原路径排空。回退只影响后续新会话，保留既有绑定、已提交操作与账务。Canvas2 具备真实读写入口后再接入。每个入口只保留一个写入方。
- [ ] 按消费者删除 Host 桥、旧适配与对应夹具，迁移断言，逐项核销 S1。非 Agent 的 Host 消费者继续独立拆除。S2 清零 step 文件与符号；组合根的闸门是**只做装配与端口接线、不出现业务规则、不认识业务 model**，文件数与行数只作规模观测（超线触发评审，不直接判违规）。S3 跑 full、Worker、Web、隔离 smoke 和既有失败清单。每项记录命令、退出码及未覆盖项。
