# L1 · taskadapters（绿地 `capability/taskadapters`）

> 映射：`backend/internal/taskadapters/**` → `capability/taskadapters`（纯适配器集合）｜旧源码：34 个非测试 `.go` / 2,718 行（非空行口径）｜基线：pr10@1b8377ae5｜圣经：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.1、`docs/distilled/02-task-generation-models.md`、`docs/distilled/04-drama-workbench-ark-retired.md` §三、`docs/README.md` §三

## 0. 结论卡

- **它是什么**：旧 `taskadapters` 是把 **消费域**（canvas / drama / ecommerce / shortplay / taskcenter / worker / media / terminal …）接到 **全局 task 控制面** 的一组形状适配器：目标授权 `TargetAuthorizer`、终态回写 `ResultSink`、媒体/重试/取消宿主端口、worker grant 校验等。它没有自己的表、HTTP 路由或任务状态机。
- **它不是什么**：不是业务域、不是任务控制面、不是调度/计费内核，也不是 `api/` 契约层。PR13 锁定：`capability/taskadapters` **只做消费域与 `task` 之间的 `TargetAuthorizer`/`ResultSink` 适配，自身不另立 `api/`、不混业务规则**（`greenfield/04` §2.1）。
- **最重要的业务不变量**：
  1. 目标授权：owner 必须是 `user` 且 active、subject 非空、capability 命中 `read/write`、target 必须归 owner；Grant 默认 **24h**；`Epoch = 业务 revision`（≤0 钳到 **1**）。
  2. 终态回写前必须按顺序复验：`lease.Validate` → envelope 的 TaskID/Consumer/Target → 持久 `TaskControlBinding` 七项（owner/target/consumer/epoch/grantID）→ `GrantExpiresAt` → `ResolutionVersion` → 域内真实归属/active，全部失败关闭，之后才委托 materializer。
  3. 任务中心读侧：空 scope = 调用者自己的 owner（**不是全部**）；多 owner 聚合有界（`MaxTotal` 默认 **100**、硬上限 **500**、单页上限 **100**）、**不支持 cursor**、不完整就报 `ErrAggregationIncomplete`，绝不静默截断。
  4. 重试上限顺序必须是「先生成账单 → 再 `ApplyRetryCap`」；取消收尾全部幂等，发生在 DB 终态之后（`lifecycle/hosts.go:85-95,105-143`）。
  5. worker grant 校验失败**原样上抛**、不降级为空 grant；workerID 为空/consumers 为空/含空 consumer 都整单拒绝（`workergrant/verifier.go:38-58`）。
- **最危险的旧病**：① `ecommerce`、`shortplay` 两个**已裁决彻底退役**的域仍保留完整 authorizer/binding/sink/materializer/注册（15 个文件）；② 适配器里夹带业务编排与业务规则（ecommerce planning、shortplay 提交事务、`RequireCustomChannels`、媒体结算错误策略）；③ **反向依赖**：`canvas/events.go`、`repository/taskstore/runtime.go` 等 import 适配器，适配器不是叶子；④ 4 份复制粘贴的 sink/authorizer 与 3 份 host-port 回调袋（11+7 个函数字段、晚绑定 resolver）违反 G4；⑤ `taskcenter` 读侧聚合与 `workergrant` 才是适配器应有形态，前者却承载读模型规则。
- **第一优先落地切片**：把 `capability/taskadapters` 收敛到 **通用 `TargetAuthorizer` + `ResultSink`/`SinkRouter`（+ worker grant 转换）**；删除 ecommerce/shortplay；把 taskcenter、lifecycle、media、terminal、worker、taskcompletion 的职责分别迁回 `task` 内部端口、消费域或 `assembly`；用 G2 import 守卫禁止消费域反向 import 适配器。

## 1. 业务域与边界（Purpose & boundary）

为谁解决什么问题：消费域拥有自己的资源（canvas 项目、drama 生产、shortplay 作品、ecommerce 项目、工作台工具…）和结果落库逻辑；task 控制面拥有任务身份/状态、执行租约、`task_control_bindings`、幂等与计费编排。两者不能互相 import 实现，`taskadapters` 就是中间**形状翻译层**：

- 把“这个 principal 能否对这个 target 做这个 capability”翻译成 task 可消费的 `Grant`（`TargetAuthorizer`）。
- 把 worker 产出的终态结果经 `SinkRouter` 投给正确 consumer 的 `ResultSink`，并在写回前复验 lease/binding/归属。
- 把组合根已有的回调/能力（重试、取消、媒体、终端日志、worker 进程原语）翻译成 task application 的宿主端口。
- 把 identity 的 worker grant 校验结果翻译成 `task.WorkerGrant`。

入口：**没有 HTTP 入口**。全部由 `cmd/server` 的 bootstrap、`repository/taskstore/runtime.go` 的运行时装配、以及消费域（canvas/agentadapter、taskcenter service、ecommerceagent）直接构造/注入；L2 的测试为行为证据。

子包职责分工（领域语言）：

| 子包 | 旧职责 | 是否“纯适配器” |
|---|---|---|
| `canvas` | canvas TargetAuthorizer（含命令服务 Authorizer 适配）+ ResultSink | 是（但含迁移期能力回退） |
| `drama` | drama TargetAuthorizer + ResultSink + Target/Submission/Binding + materializer | 基本是；`Binding` 属旧消费方拼绑定 |
| `ecommerce` | 同上 + planning 提交编排 + runtime 工厂 | 否；**已退役** |
| `shortplay` | 同上 + admission/creation 提交事务桥 + tx 端口 | 否；**已退役** |
| `taskcenter` | 任务中心读侧 QueryAdapter（scope 解析/聚合分页） | 否；是读模型聚合，不是 TargetAuthorizer/ResultSink |
| `lifecycle` | `RetryHost`/`CancelHost` 回调袋适配（含渠道规则） | 否；宿主端口/业务规则混杂 |
| `media` | 媒体结算端口、生命周期端口、视频状态查询与协议解析 | 否；generation/task 端口胶水 |
| `taskcompletion` | task 完成回调→单事务 store 包装（泛型 T） | 否；task store 桥 |
| `terminal` | 终态生命周期端口 + 合成失败尝试审计日志 | 否；task terminal 端口 + 日志策略 |
| `worker` | 进程 worker 原语/唤醒/上下文→WorkerHost | 否；task worker 宿主端口 |
| `workergrant` | identity worker grant verifier → `task.TaskWorkerAuthorizer` | 是（最干净的样本） |

绿地边界：只有 `TargetAuthorizer`/`ResultSink`（以及语义相同的 worker grant 校验适配）留在 `capability/taskadapters`；其余职责不能以“适配器”名义继续堆在该包。

## 2. 业务对象、术语与不变量（Domain model）

### 2.1 关键对象与语义

| 对象 | 真实语义 | 证据 |
|---|---|---|
| `identity.Principal` / `identity.Grant` | 已认证主体与授权快照（`Subject/Owner/Target/Capabilities/Epoch/ExpiresAt`）；capability 只有 `read`/`write` | `canvas/authorizer.go:86-128` |
| `task.TargetRef` | `{Kind, ID}`；consumer 的 target kind 是字面量（`canvas`、`drama_project`、`ecommerce_project`、`shortplay`） | `canvas/authorizer.go:16`；`drama/authorizer.go:18`；`ecommerce/authorizer.go:15`；`shortplay/authorizer.go:16` |
| `task.ExecutionLease` | worker 领取任务后得到的执行租约；含 TaskID/Owner/Target/Epoch/GrantID/WorkerID/ExpiresAt 等；`Validate(now)` 校验过期与完整性 | `task/contract.go:242-290`；`canvas/sink.go:80-82` |
| `task.ResultEnvelope` | 终态结果信封：TaskID、Consumer、Result.Target、ResolutionVersion；**不含 owner/capability** | `task/contract.go:329-343`；`canvas/sink.go:115-123` |
| `model.TaskControlBinding` | 任务控制权威绑定：`TaskID/OwnerKind/OwnerID/TargetKind/TargetID/ConsumerKind/Epoch/GrantID/GrantExpiresAt/ResolutionVersion` 等；由 `task.NewControlBinding` 构造 | `task/control_binding.go:31`；`drama/sink.go:141-149` |
| `Materializer` / `ResultApplier` | 消费方结果写入回调；要求按 task identity（+ resolution version）幂等、authority 只来自已验证 lease | `canvas/sink.go:31-36`；`drama/materializer_lease.go:16-22` |
| `RetryHost` / `CancelHost` | task 重试/取消对组合根的回调端口（见 §4.4） | `task/retry.go:29-41`；`task/cancel.go:13-22` |
| `MediaBillingPort`/`MediaLifecyclePort`/`MediaVideoQuery` | 媒体恢复/结算/查询端口 | `task/application/media_contracts.go:66-79` |
| `task.TaskWorkerAuthorizer` / `task.WorkerGrant` | worker 领取任务时的授权校验与 `{WorkerID, Consumers}` | `task/contract.go:304-320`；`workergrant/verifier.go:38-58` |
| `QueryAdapter` | 任务中心读侧聚合器（`ControlPlane` + `ScopeRegistry`），不是 task 内部对象 | `taskcenter/adapter.go:53-108` |

### 2.2 硬阈值与不变量

| 规则 | 数值/语义 | 证据 |
|---|---|---|
| 四域目标授权 TTL | 缺省 **24h**（`TTL<=0` 时）；`ExpiresAt=now(UTC)+TTL` | `canvas/authorizer.go:59-62`；`drama/authorizer.go:61-64`；`ecommerce/authorizer.go:58-61`；`shortplay/authorizer.go:59-62` |
| 授权 epoch | `canvas/drama/ecommerce` = 业务 `Revision`，`<=0`→**1**；`shortplay` 固定 **1** | `canvas/authorizer.go:115-119`；`drama/authorizer.go:101-104`；`shortplay/authorizer.go:105` |
| owner 限制 | 只允许 `OwnerUser`；subject/owner/capability 缺一不可 | `drama/authorizer.go:76-88`；`canvas/authorizer.go:90-102` |
| capability 集合 | 只 `read`/`write`；由 `principal.Capabilities ∩ {read,write}` 得出（canvas 另有迁移期 scope 回退） | `canvas/authorizer.go:170-190`；`drama/authorizer.go:97-100,123-125` |
| sink 绑定比对 | `OwnerKind/OwnerID/TargetKind/TargetID/ConsumerKind/Epoch/GrantID` 全等；`now < GrantExpiresAt`；`ResolutionVersion` 相等 | `drama/sink.go:141-149,102-107`；`canvas/sink.go:125-133,96-101` |
| sink 域内归属 | 目标必须仍属于 owner 且用户 `Status==active` | `canvas/sink.go:135-145`；`drama/sink.go:151-161` |
| taskcenter 页大小 | `MaxTotal` 缺省 **100**、硬上限 **500**；单次 control 页上限 **100**；超限→`ErrResultLimitExceeded` | `taskcenter/adapter.go:22-28,63-80,115-117,159-164,280-289` |
| taskcenter 多 owner | `filter.After!=""`→`ErrCursorUnsupported`；任一页 `NextCursor!=""`→`ErrAggregationIncomplete`；owner 去重；scope 列表与解析结果都受 `authz.MaxResolvedOwners` 限制 | `taskcenter/adapter.go:144-170,172-203` |
| taskcenter scope 过期 | 解析时 `now.Before(ExpiresAt)` 必须为真，`now` 与 `ExpiresAt` 不可为零值 | `taskcenter/adapter.go:207-222` |
| 失败尝试日志 | `Error` 文本截断 **2000 runes**；已存在可见失败日志则不再写；`provider.HTTPError` 才带上游 `StatusCode` | `terminal/terminal.go:100-134` |
| worker grant | workerID 非空、consumers 至少 1 个且逐个 trim 后非空 | `workergrant/verifier.go:46-57` |
| 重试计费 | `CappedRetryBillingOrder` = `RetryBillingOrder` → `ApplyRetryCap`；后者错误必须返回（TSK-02 fail-closed） | `lifecycle/hosts.go:85-95`；PR13 `greenfield/04` §2.1 TSK-02 |
| 取消收尾 | `CancelActiveTask/FinalizeTextReplay/Log/RunWorkerTask/RequestProviderCancellation/RefundBilling/MarkBillingUncertain` 全部幂等；Replay 未接线→`ErrReplayUnavailable` | `lifecycle/hosts.go:105-143` |
| 媒体完成保存 | `SaveTaskCompletionWithinStorageQuota(t, raw, nil, false)`（ops nil / hasOps false）；`MediaRecoveryJSON` 非空才解析 media runtime | `media/lifecycle.go:31-37`；`taskcompletion/store.go:74-83` |
| 媒体视频查询 | 严格 JSON（`UseNumber` + 拒绝尾随 token）；协议不支持→显式 400 错误，不降级查询 | `media/provider.go:56-70,86-101` |

## 3. 文件地图（按角色聚类）

> 每个文件都有对应的 L2（链接），本表只做角色聚类。

**A. 目标授权（TargetAuthorizer）**
- [canvas/authorizer.go](../L2/taskadapters/canvas/authorizer.go.md) — canvas 授权 + `CommandAuthorizer`（scope 映射、创建路径）。
- [drama/authorizer.go](../L2/taskadapters/drama/authorizer.go.md) — drama 授权（只认 Principal.Capabilities）。
- [ecommerce/authorizer.go](../L2/taskadapters/ecommerce/authorizer.go.md) — ecommerce 授权（🛠️ 退役）。
- [shortplay/authorizer.go](../L2/taskadapters/shortplay/authorizer.go.md) — shortplay 授权（🛠️ 退役，epoch 固定 1）。
- [workergrant/verifier.go](../L2/taskadapters/workergrant/verifier.go.md) — identity worker grant 校验 → task 授权形状（保留并重写）。

**B. 终态回写（ResultSink / Materializer / 绑定形状）**
- [canvas/sink.go](../L2/taskadapters/canvas/sink.go.md) — canvas ResultSink（委托 `MaterializeLeased`）。
- [drama/sink.go](../L2/taskadapters/drama/sink.go.md)、[drama/materializer_lease.go](../L2/taskadapters/drama/materializer_lease.go.md)、[drama/materializer.go](../L2/taskadapters/drama/materializer.go.md)、[drama/target.go](../L2/taskadapters/drama/target.go.md) — drama sink / 生产 materializer / fail-closed 占位 / Target·Submission·Binding。
- [ecommerce/sink.go](../L2/taskadapters/ecommerce/sink.go.md)、[ecommerce/binding.go](../L2/taskadapters/ecommerce/binding.go.md)、[ecommerce/runtime.go](../L2/taskadapters/ecommerce/runtime.go.md)、[ecommerce/doc.go](../L2/taskadapters/ecommerce/doc.go.md) — 退役。
- [shortplay/sink.go](../L2/taskadapters/shortplay/sink.go.md)、[shortplay/materializer_lease.go](../L2/taskadapters/shortplay/materializer_lease.go.md)、[shortplay/materializer.go](../L2/taskadapters/shortplay/materializer.go.md)、[shortplay/target.go](../L2/taskadapters/shortplay/target.go.md)、[shortplay/doc.go](../L2/taskadapters/shortplay/doc.go.md) — 退役。
- [canvas/doc.go](../L2/taskadapters/canvas/doc.go.md)、[drama/doc.go](../L2/taskadapters/drama/doc.go.md) — 包边界/装配/迁移债说明（仅注释，依赖方向声明已被反例打破）。

**C. 提交编排（放错层的“适配器”）**
- [ecommerce/planning.go](../L2/taskadapters/ecommerce/planning.go.md) — 准入后 `CreateTask` 的 ecommerce 编排（🛠️ 退役 + 反例）。
- [shortplay/admission.go](../L2/taskadapters/shortplay/admission.go.md)、[shortplay/creation_host.go](../L2/taskadapters/shortplay/creation_host.go.md)、[shortplay/creation.go](../L2/taskadapters/shortplay/creation.go.md) — 先铸 grant→同事务写绑定/短剧 effect（🛠️ 退役 + 反例）。

**D. 任务中心读侧聚合**
- [taskcenter/adapter.go](../L2/taskadapters/taskcenter/adapter.go.md)、[taskcenter/doc.go](../L2/taskadapters/taskcenter/doc.go.md) — scope 解析/收窄 + 多 owner 有界聚合（改判修订：移出 taskadapters）。

**E. task 宿主端口 / 媒体 / 终端 / 完成事务**
- [lifecycle/hosts.go](../L2/taskadapters/lifecycle/hosts.go.md) — `RetryHost`/`CancelHost` 回调袋（含自定义渠道规则）。
- [media/billing.go](../L2/taskadapters/media/billing.go.md) — 媒体结算端口 + `ErrBillingReview`→`ErrMediaBillingReview` 双 sentinel。
- [media/lifecycle.go](../L2/taskadapters/media/lifecycle.go.md) — 惰性解析 `*taskapp.Runtime` 的三段媒体生命周期。
- [media/provider.go](../L2/taskadapters/media/provider.go.md) — 严格 JSON + 协议适配器解析 + 延迟视频状态查询。
- [terminal/terminal.go](../L2/taskadapters/terminal/terminal.go.md) — 终态五端口 + 合成失败尝试 `ApiCallLog`。
- [worker/host.go](../L2/taskadapters/worker/host.go.md) — 进程 worker 原语→`WorkerHost`，保留 `SubmissionKey`。
- [taskcompletion/store.go](../L2/taskadapters/taskcompletion/store.go.md) — 泛型 `Store[T]` 包装完成事务（资源/项目/媒体登记）。

## 4. 主要业务流程（编号步骤）

### 4.1 消费方提交前的目标授权（Authorization → Grant）

1. 消费域 handler/命令服务把 `identity.Principal`（已认证；owner 为 user）与业务 target（如 `{Kind:"canvas", ID}`）交给对应 authorizer 或 `authz.Registry`。canvas 命令服务用 `CommandAuthorizer(authorizer)` 把 `canvas.read/write` scope 映射为 read/write capability（`canvas/authorizer.go:134-168`）。
2. authorizer 按序校验：ctx 有效 → subject/owner → owner=user → capability 非空 → target kind/ID → 域内归属查询（`CanvasProjectForUser` / `DramaProduction` / `EcommerceProject` / `ShortplayByID`）→ `User.Status==active` → capability 在 `{read,write}` 内（`drama/authorizer.go:69-100`）。
3. 铸造 `Grant{ID=NewID, Subject, Owner, Target, Capabilities=交集, Epoch=revision(≥1), ExpiresAt=now+TTL}`；失败按 `ErrPrincipalRequired/ErrTargetForbidden/ErrAccountInactive/ErrCapabilityMissing` 返回（`drama/authorizer.go:101-113`）。
4. 旧路径下消费域随后自行 `ControlService.GrantForTarget` 并 `task.NewControlBinding`（`control_binding.go:85`；`drama/target.go:46-56`）；绿地改为 `task.SubmitForPrincipal` 内先 `TargetAuthorizer` 再路由/报价（TSK-01）并单事务写绑定。
5. 失败/拒绝：不产生 Grant、不进入任务创建；DB 查询错误也被折叠为授权拒绝（fail-closed，但丢失错误身份，见 §6）。

### 4.2 Worker 终态结果回写（Lease → Sink → Materializer）

1. worker 产出终态结果后，task 侧 `SinkRouter.Route(ctx, lease, envelope)` 按 `lease`/envelope 的 consumer 查注册 sink（`task/contract.go:395`；`canvas/sink.go:149-154`）。
2. consumer sink 的 `Deliver`：ctx 有效 → `lease.Validate(now)` → lease target kind/ID/owner 形状 → envelope 的 `TaskID/Consumer/Target` → `TaskControlBindingForTask(taskID)` 必须存在（`canvas/sink.go:72-95`）。
3. 绑定七项与 lease 全等 → `now.Before(binding.GrantExpiresAt)` → `envelope.ResolutionVersion == binding.ResolutionVersion`（`drama/sink.go:99-107,141-149`）。
4. 域内复核：目标仍归 owner 且用户 active（`drama/sink.go:151-161`）；全部通过才调 `Materializer.MaterializeLeased(ctx, lease)`（drama 的 `LeaseMaterializer` 再做一次 lease 形状检查后转 `ResultApplier`）（`drama/materializer_lease.go:41-57`）。
5. 失败：任一校验不通过即返回对应 sentinel（`ErrLeaseInvalid/ErrLeaseMismatch/ErrEnvelopeMismatch/ErrResolutionMismatch/ErrMaterializerMissing`），不调用 materializer；materializer 错误原样向上。**task 任务终态/计费不由 sink 决定**；按 `distilled/02`，投递/日志失败不回滚已提交终态。旧 `PendingMaterializer` 恒失败，保证未接 writer 不会报成功（`drama/materializer.go:22-24`）。
6. 绿地要点：`FenceClaimed` 失败必须释放租约并中止（TSK-01 修复，属 task worker）；sink 仅是写回前最后一道授权复核；只保留控制面领取 + `ResultSink` 统一写回，删除 Legacy 无绑定领取与回调闭包。

### 4.3 任务中心读：scope 解析与多 owner 聚合

1. `taskcenter.QueryAdapter.List(ctx, principal, scopes, filter)`：`ready` 校验依赖、ctx、`Subject/Actor/Owner`（`taskcenter/adapter.go:84-99,255-268`）。
2. `scopes` 为空 → 仅查 `principal` 自己的 owner，`NextCursor` 透传；结果条数 `>maxTotal`→`ErrResultLimitExceeded`（`:110-123`）。
3. scopes 非空 → 去重 scope refs；`ScopeUser` 走 `Resolve`，其他 kind 走 `ResolveSet`（仅 `ErrInvalidScopeResolver` 回退单 `Resolve`）；owner 去重；空集→`ErrEmptyResolvedScope`；数量受 `authz.MaxResolvedOwners` 约束（`:172-203,227-253`）。
4. 每个解析结果用适配器时钟检查 `ExpiresAt`（过期→`ErrScopeExpired`）并 `authz.NarrowPrincipal` 得到收窄后的 Principal（`:207-222`）。
5. 只解析出 1 个 owner → 用收窄 Principal 调 `control.List`，items 标该 owner，cursor 透传（`:125-142`）。
6. 多个 owner → 拒绝 `filter.After`；逐 owner 查，`remaining=maxTotal-len`，每次 limit=`min(remaining+1,100,filter.Limit)`；超过 remaining→`ErrResultLimitExceeded`；返回页仍有 cursor→`ErrAggregationIncomplete`；items 标各自来源 owner（`:144-170,271-289`）。**不静默截断、不合并 cursor**。
7. `Get(ctx, principal, id)` 不接受 scope，只按调用者自己 owner 查 `control.Get`（`:101-108`）；跨 owner 读取由 control plane 拒绝。

### 4.4 重试与取消宿主（RetryHost / CancelHost）

1. **重试**：task 的 Retryer 回调 `RetryHost`（`task/retry.go:29-41`）。旧 adapter 提供 11 个函数：`Draining`、`DecryptInput`、`RequireTaskFeatures`、`PrepareLogicalRetry`、`RequireCustomChannels`、`RetryBillingOrder`、`ApplyRetryCap`、`ActiveTaskLimit`、`EnsureProjectActive`、`CheckRetryEligibility`、`Log`（`lifecycle/hosts.go:22-34`）。
2. `PrepareLogicalRetry`：input→raw→上层→若返回 raw 则解码后**清空并回填** map；即使返回错误也先合并（`:56-73`）。
3. `RequireCustomChannels`：仅当 `interfaceType` 非 RunningHub 且无 channelId、非系统渠道 baseURL、baseUrl/key 都非空时才要求自定义渠道能力；否则放行（`:74-84`）。
4. `CappedRetryBillingOrder`：先生成 `BillingOrder`，再 `ApplyRetryCap(user,t,order)`（`:85-95`）。🛠️ `ApplyRetryCap` 缺记录/`MaxChargeSet==false`/无有效账单必须报错，不可静默放行（TSK-02）。
5. **取消**：task 的 Canceller 回调 7 个 `CancelHost` 方法（全部幂等；`task/cancel.go:13-22`）：`CancelActiveTask` → `FinalizeTextReplay`（Replay 未接→`ErrReplayUnavailable`）→ `RunWorkerTask`（异步上游取消）→ `RequestProviderCancellation`；终态后按结果调 `RefundBilling(orderID,reason)` 或 `MarkBillingUncertain(orderID,reason)`（`lifecycle/hosts.go:126-143`）。
6. 绿地：宿主端口仍存在，但改由 `capability/task` 的窄接口 + `assembly` 注入实现；`RequireCustomChannels` 归 generation 路由校验；`ApplyRetryCap` 在 task 内 fail-closed。

### 4.5 媒体恢复/结算、完成事务与失败尝试日志

1. **媒体结算**：`MediaRuntime` 经 `MediaBillingPort` 调 `media.Billing`：`CheckRetryEligibility` 在下层 `ErrBillingReview` 时包成同时 `errors.Is(ErrMediaBillingReview)` 且可 `Unwrap` 到原错误的链式错误；`BillingOrder/RestoreRefundedBilling/SettleBilling/MarkBillingUncertain` 透传（`media/billing.go:34-53,55-70`）。已退款任务媒体恢复禁止自动二次扣费，必须管理员 `charge`/`waive`（`distilled/02` §二.5）。
2. **媒体生命周期**：`media.Lifecycle` 惰性解析唯一 `*taskapp.Runtime`：`SaveMediaCompletion`→`SaveTaskCompletionWithinStorageQuota(t,raw,nil,false)`；`ResultPersistenceFailure`→`HandleResultPersistenceFailure`；`MediaSuccess(t,settle)`→`HandleSuccessWithSettlement`；runtime nil→`ErrMediaUnavailable`（`media/lifecycle.go:20-53`）。
3. **视频状态查询**：`PrepareVideoQuery` 严格解码 `generation.Input`→`Resolve(config)`→注入 `ProtocolRegistry` 与官方适配器→命中 `DeclarativeProtocolAdapterForContext` 才继续，否则 400 `"该任务的请求协议不支持安全查询上游状态"`；返回的闭包检查 `t!=nil`、`WithTask`、`Engine.QueryProtocolVideoTask`，结果 nil/err 原样返回，否则 marshal（`media/provider.go:52-83`）。
4. **完成事务**：`taskcompletion.Store[T].SaveCompletion` 在没有 `Writer[T]` 或 `ResourceWriter/ProjectWriter/RegisterMedia` 任一 nil 时永远 `ErrUnavailable`；正常时在同一事务 hook 中 `ResourceWriter(tx)`→`ProjectWriter(tx)`→仅 `MediaRecoveryJSON!=""` 才解析 media→`register(completionTx)`；`FinalizeProjectImage`/`RegisterRecoveredOutputs` 都由该 tx/owners 完成（`taskcompletion/store.go:50-96,101-123`）。
5. **失败尝试日志**：终态协调器调用 `attemptLogger.Log(t,cause)`：task/cause 空→返回；已存在可见失败日志→返回；查库失败→只 `log.Printf` 并返回；否则组装 metadata（解密成功则重算）→按 `HTTPError`/`ProviderRequestID`/默认三种情况确定 path/code/status→构造 `ApiCallLog`（`Source="backend-task"`、`Billable=false`、`Method="INTERNAL"`、Error 截断 2000 runes）→写入失败只记 log（`terminal/terminal.go:100-135`）。日志/投递失败不改变终态（`distilled/02` §二.5）。

## 5. 包与包之间的连接（Connections）

**入边（谁用 taskadapters）**
- `cmd/server/bootstrap/canvas_runtime.go:18`、`ecommerce_bootstrap.go:21`、`support_runtime.go:21`、`task_consumers.go:9-10`、`task_lifecycle.go:11`、`task_media_runtime.go:17`、`task_media_provider.go:11`、`task_media_lifecycle.go:4`、`task_store.go:10,31`、`task_terminal.go:12`、`task_worker.go:15`；`cmd/server/agent_management.go:23-24`。
- `internal/repository/taskstore/runtime.go:15-20`（运行时装配/registry/consumers）、`shortplay_tx.go:5-11`（shortplay binder）；`internal/canvas/events.go:15,56-57`（**反向**）；`internal/canvas/agentadapter/runops/canvas_command_host.go:18,78-86`；`internal/taskcenter/service.go:19,42,51`；`internal/ecommerceagent/application/task_binding.go:9`、`task_materializer.go:12`。
- `internal/task` 自身**不 import** taskadapters（grep 证实），方向为 `consumer/taskadapters → task`；但 `repository/taskstore` 与 `canvas/events.go` 的反向 import 破坏了这一声明。

**出边（taskadapters 依赖谁）**
- `identity`（Principal/Grant/CapabilitySet/OwnerScope/worker.TaskGrantSigner）、`authz`（Registry/TargetAuthorizer/ScopeRegistry/NarrowPrincipal）、`kernel`。
- `task`/`task/application`/`task/runtime`（Contract、Lease、Envelope、ControlPlane、RetryHost、CancelHost、ReplayService、Runtime、BillingCoordinator）、`generation`（Config/Input/Engine/ExecutionMetadata/SystemChannelIDFromBaseURL）、`logicalmodel.DecodeStateJSON`、`protocol`、`provider.HTTPError`、`tools/workflow.IsRunningHubInterface`。
- `model`（Task/Binding/CanvasProject/DramaProduction/EcommerceProject/Shortplay/User/Resource/ApiCallLog…）、`repository`（authorizer 的 `Repository` 实现、taskcompletion 的 `Writer[T]` 实现）；旧适配器直接穿 repository 类型，是病灶。

**数据所有权与共享载体**
- taskadapters **不拥有任何表**。任务/绑定/幂等/账单归 `task` 与 `billing`；canvas/drama/ecommerce/shortplay/资源/项目数据归各自业务域；`api_call_logs` 由审计/调用日志侧拥有，`terminal` 只经回调写入。
- 跨界载体：`identity.Grant`、`task.TargetRef/ExecutionLease/ResultEnvelope/TaskControlBinding`、`taskapp.TaskIntent/SubmissionAuthority/TaskCreatedEffect/CompletionTxPort`、`taskruntime` 端口。

**给 02 连接图的边**
1. `consumer domain (canvas/drama/...) → taskadapters (TargetAuthorizer) → identity/authz + 业务归属读 → task`（提交授权）。
2. `task worker(终态) → task.SinkRouter → taskadapters (ResultSink) → 业务 materializer → 业务表`（结果回写）。
3. `taskcenter service → taskadapters/taskcenter → task.ControlPlane + authz.ScopeRegistry`（读聚合）。
4. `task retry/cancel → taskadapters/lifecycle → generation/计费/provider 取消/日志`（宿主回调）。
5. `task media/terminal/completion → taskadapters/{media,terminal,taskcompletion} → generation/provider/assets/project/api_call_logs`。
6. `task worker claim → taskadapters/workergrant → identity/worker`（worker grant 校验）。

**时序**：授权发生在任务创建前；sink 发生在任务终态之后；materializer 幂等；取消收尾发生在 DB 终态之后（全幂等）；适配器自身无后台循环/定时任务（循环都在 task worker / generation polling / cancellation 中）。

## 6. 旧实现的架构病灶（反思：反面教材，逐条有证据）

1. **退役域仍整套挂在适配器层（只增不删）**：`ecommerce` 6 文件 + `shortplay` 9 文件；`repository/taskstore/runtime.go:17-18`、`bootstrap/task_consumers.go:9-10` 仍装配；`bootstrap/support_runtime.go:21` 还引 shortplay。PR13 `distilled/04` §三.1/2 与 `greenfield/04` §2.2 已裁决彻底退役。危险：绿地若“按旧目录照搬”，会把退役域常量、消费者、表依赖带回新仓，且 `task` 的 consumer 白名单永远删不干净。
2. **适配器夹带业务规则/业务编排**：`ecommerce/planning.go:24-38`（准入→`CreateTask` 编排）、`shortplay/admission.go:22-39,42-63`（先铸 grant→事务内写绑定+短剧 effect）、`shortplay/creation_host.go:21-48`（AfterTaskCreate 闭包桥）、`lifecycle/hosts.go:74-84`（自定义渠道判定规则）；与 PR13 §2.1“只做适配器、不混业务规则”直接冲突。危险：业务规则散落在无 `api` 的适配器包，无法被领域测试/守卫覆盖，且任务创建多条旁路。
3. **反向依赖与循环风险**：`canvas/events.go:15,56-57` import `taskadapters/canvas` 判错；`repository/taskstore/runtime.go:15-20` import 5 个适配器包；`canvas/agentadapter/runops/canvas_command_host.go:18` import adapter；而 `taskadapters/canvas/authorizer.go:28-31` 的 `Repository` 实际由 `*repository.Repository` 实现——adapter↔repository、adapter↔canvas 双向边。`doc.go` 宣称“core never import this package”被证伪。危险：适配器无法独立演进；绿地 G2 `跨域只准对方 api` 会直接红灯。
4. **四份复制粘贴的 authorizer/sink**：canvas/drama/ecommerce/shortplay 的 sink 各 140–157 行、authorizer 各 120–186 行，仅常量/查询/委托签名不同；ecommerce `Materializer.Materialize(ctx, taskID)` 已与其它域漂移（`ecommerce/sink.go:32-36`）。危险：租约/绑定校验若有安全修复必须改 4 处；漂移导致某一域漏校验；绿地只需一个通用 lease/binding 复核 + 通用 sink 路由。
5. **回调袋 + 晚绑定 violate G4**：`lifecycle.RetryOptions` 11 个 func、`CancelOptions` 7 个；`worker.HostOptions` 11 个；`terminal.LifecycleOptions` 5 个 + `Replay func()/Media func()` resolver；`media.VideoQueryOptions` 4 个 + 闭包；`media.Lifecycle.Runtime func() *Runtime`。危险：依赖不可见、构造期不校验（lifecycle 无 validate）、测试只能靠反射/大量 stub、运行期 nil panic 或初始化顺序竞态；绿地 G4 禁 ≥5 函数字段与后置注入。
6. **读模型聚合规则混入 taskadapters**：`taskcenter/adapter.go` 269 行承载默认/硬上限、owner 聚合、cursor 语义；且 task 控制面分页上限在 `taskcenter` 里以 `maxControlPageLimit=100` 复制硬编码（`:25-27,280-289`）。危险：read model 归属不清，限制漂移，且违背“taskadapters 只做 TargetAuthorizer/ResultSink”。绿地把这组规则迁到 taskcenter 模块/task 读面，adapter 不保留。
7. **错误语义被吞/折叠**：authorizer 把 repository 查询错误一律映射 `ErrTargetForbidden/ErrAccountInactive`（`canvas/authorizer.go:103-110`、`drama/authorizer.go:89-95`）→ DB 故障被当成 403；`terminal` 查库/写日志失败仅 `log.Printf`（`terminal/terminal.go:105-109,132-134`）；`catalog` 式吞错在同域不是问题，但 adapter 层这些吞错让运维无法分辨“拒绝/不可用”。危险：安全上 fail-closed 但可观测性差；绿地需区分 `denied`/`unavailable`/`not_found`。
8. **能力/Auth 来源不统一**：canvas 有 `Capabilities`→scope 回退与 `OwnerID` fallback（`canvas/authorizer.go:174-201`），drama/ecommerce/shortplay 只用 `Capabilities`；shortplay epoch 恒 1，其它用 revision floor 1。危险：四个域的授权强度与版本围栏不一致；迁移债 ID-08 若继续“兼容”会被带进新授权模型。绿地以 `identity` 的授权快照为唯一来源，不再有 scope/OwnerID 回退。
9. **完成事务用泛型 + 闭包避开 repository import**：`taskcompletion.Store[T]`（110 行）用类型参数 `T` 与 4 个回调把资源/项目/媒体写绑进 task 完成事务（`store.go:26-31,43-88`）。危险：依赖不可见、事务令牌跨层传递；绿地由 task store 的显式窄端口/同域 store 完成，不应保留这种“为编译边界而成”的桥。
10. **合成审计日志策略藏在 adapter**：`terminal` 依 `errors.As(provider.HTTPError)`/`ProviderRequestID` 硬编码 3 条 path/code 规则（`:124-130`），时钟 `time.Now()`、日志 `log.Printf` 不可注入。危险：运维策略改动要改适配器；测试无法固定时钟；绿地应归 task/audit 的显式策略或表驱动纯函数。

**旧仓里做对了什么（必须继承的内核）**
- 构造期 fail-closed：authorizer/repo、sink/repo/materializer、NewLifecycle/NewAttemptLogger/NewHost/NewVerifier 对必需依赖 nil 全部显式报错（`canvas/authorizer.go:51-56`；`drama/sink.go:58-69`；`terminal/terminal.go:43-48,90-95`；`worker/host.go:36-41`；`workergrant/verifier.go:28-33`）。
- 授权先校验 owner 归属与账户 active、只授 read/write、TTL 有界、epoch 有下限（§2.2）。
- `ResultSink` 的“租约→信封→持久绑定→Grant 有效期→resolution→域内归属”fail-closed 顺序与“authority 只来自 lease”（`canvas/sink.go:69-105`）。
- `PendingMaterializer` 永不报成功（`drama/materializer.go:15-24`）；`taskcompletion` 缺依赖不退回根 repo（`store.go:50-58`）。
- `media` 的双 sentinel 错误包装保留原因链（`media/billing.go:55-70`）；`media/provider.go` 的严格 JSON 与协议支持前置校验。
- `taskcenter` 的空 scope=自己、owner 去重、聚合标来源、溢出多取 1 行、不完整报错（`adapter.go:110-170,271-289`）。
- `workergrant` 是“只做适配器”的正面样板：无存储/无业务规则/双向隔离/空字段拒绝（`verifier.go:1-61`）。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 目标形态（建议）

```text
capability/taskadapters/                # 无 api/、无 store/、无 HTTP；imports 只允许 task/api + identity/api
├── authorizer.go                       # identityapi.TargetAuthorizer + WorkerGrantManager → taskapi Authorizer 适配
├── sink.go                             # ResultSink 接口 + SinkRouter（按 consumer 分发，不解释业务）
├── grantverifier.go（或并入 authorizer.go） # identity worker grant 校验 → task.WorkerGrant
└── taskadapters_test.go
```

与现有绿地骨架对齐（`D:\...\bashArt-greenfield\backend\capability\taskadapters\{authorizer.go,sink.go}`）：`AuthorizerDeps{Targets identityapi.TargetAuthorizer; Grants identityapi.WorkerGrantManager; Now}`、`TargetAuthorizer.Authorize` 先 identity 授权再铸短时 task grant；`SinkRouter` 只按 `consumer -> ResultSink` 路由、缺 consumer 失败关闭。**workbench 是 W1 唯一接入的 consumer**；canvas 等不在 W1。

### 7.2 逐子包去留（落地结论）

| 旧子包/文件 | 去留 | 绿地落点 |
|---|---|---|
| `canvas/authorizer.go`, `canvas/sink.go` | 行为保留，**归属**改到 canvas 消费侧（Slice 3）或通用适配器 | `modules/canvas` 适配 + `capability/taskadapters` 通用校验；W1 不落 |
| `drama/*`（authorizer/sink/materializer/target） | 行为保留，归 Slice 4 | `modules/drama` 适配 + `capability/taskadapters` 通用件；`Binding` 并入 `task.SubmitForPrincipal` |
| `ecommerce/*` | **明确退役**（不迁任何符号/表） | 驳回；全仓零 `ecommerce` 标识 |
| `shortplay/*` | **明确退役** | 驳回；不建域/表；独有资产收录/音色样本不迁 drama |
| `taskcenter/*` | 规则保留，**移出 taskadapters** | 后续 `modules/taskcenter`（或 task 读面）；W1 不建 |
| `lifecycle/hosts.go` | 规则部分保留，**拆回 task 端口 + assembly** | `capability/task` retry/cancel 窄端口；`RequireCustomChannels` 归 generation；`ApplyRetryCap` fail-closed |
| `media/{billing,lifecycle,provider}.go` | 规则保留，**迁 generation/task 端口** | `capability/generation` query；`capability/task` media 端口；W1 媒体恢复未开 |
| `taskcompletion/store.go` | 语义保留，**并入 task store/完成端口** | `capability/task` store + completion 子域；不保留 adapter |
| `terminal/terminal.go` | 语义保留，**并入 task terminal + audit 端口** | `capability/task` + `capability/audit`/call log；不再 adapter |
| `worker/host.go` | 语义保留，**assembly 注入窄接口** | `capability/task` worker 端口 + `assembly`；分布式槽/租约由 task 承载 |
| `workergrant/verifier.go` | **保留并重写**（符合纯适配器） | `capability/taskadapters`（或 task WorkerGrant 端口，由 assembly 用 identity 实现） |

### 7.3 必须保留 / 必须重写 / 必须丢弃

- **保留（业务内核）**：§2.2 全部不变量；§4 的校验顺序；fail-closed 构造；`ResolutionVersion` 围栏；taskcenter 有界聚合；重试上限顺序；取消幂等；媒体错误语义与严格 JSON；失败尝试日志幂等且不影响终态；worker grant 空字段拒绝。
- **重写（承载）**：所有回调袋/晚绑定 → `api/deps` 窄接口 + `assembly` 注入；所有 `*repository.Repository`/`model.*` 穿透 → `task/api`、`identity/api` 契约类型；四份 sink → 一份通用；authorizer 错误区分 denied/unavailable；单机 worker 原语 → DB 租约 + 分布式槽（task 侧）。
- **丢弃**：`ecommerce`/`shortplay` 全部适配器与常量；`OwnerID`/scope 能力回退；`PendingMaterializer` 作为生产类型；`PlatformSubmission` 相关桥；`Platform*` 命名；任何 consumer 反向 import 适配器。

### 7.4 装配与守卫

- `assembly` 一次性构造 `identity` 端口、`taskadapters.NewTargetAuthorizer`、`NewSinkRouter`（只注册现存 consumer 的 sink 回调）；不建 `Host`、不建全局 registry；`api/deps.go` 不出现 `taskadapters`。
- G2：`capability/taskadapters` 只 import `capability/task/api`、`capability/identity/api`（+ stdlib）；禁止 import `repository/model/generation/...`。G1：无 `api/`，不新增导出面；`NewTargetAuthorizer`/`NewSinkRouter` 各一个构造（如作为独立包可保留多个 `New*`，但不再用 G1 子包形态堆导出）。
- 验收测试（最小）：① 授权：跨账户拒绝、inactive owner 拒绝、缺 capability 拒绝、非 user owner 拒绝、TTL 过期边界；② sink/router：缺 consumer、重复注册、缺绑定、各元组错一项、过期 lease/grant、resolution 不匹配、materializer 错误冒泡；③ workergrant：nil signer、验证失败非空错误、空 workerID/consumer 拒绝、正常转换；④ `task` 侧回归：`FenceClaimed` 失败必须中止、`ApplyRetryCap` 缺失 fail-closed、`target authorizer` 先于路由/报价、同幂等键重放/异指纹冲突；⑤ 全仓 grep `ecommerce`/`shortplay` 在 taskadapters 为 0。
- 推荐顺序：a) 先立通用 `TargetAuthorizer` + `SinkRouter` 与守卫；b) W1 `modules/workbench` 接入并写回（consumer=workbench）；c) 再做 task worker/terminal/media 端口去适配器化；d) Slice 4 drama、Slice 3 canvas 的消费侧适配；e) 删除 ecommerce/shortplay 遗留（若旧代码仍在只读仓，文档标退役即可）。

## 8. 开放问题 / 冲突 / legacy-main 对照

- **legacy-main 无 `taskadapters`**：`F:\bashart\legacy-main\backend\internal\taskadapters` 不存在（核实）；TargetAuthorizer/ResultSink/SinkRouter/`workergrant` 等是 pr10 `codex/agent-sdk-v2` 线新增，不能写成“legacy-main 已修复/已有业务”。见 `00-scope` §6.1。
- ❓ **taskcenter 归属**：PR13 `greenfield/04` §2.1 把 taskcenter 列为 taskadapters 消费者之一，但它是读侧聚合（269 行）且承载分页/游标/owner 标注规则，不属于 `TargetAuthorizer`/`ResultSink`。建议主控裁决：迁 `modules/taskcenter`（或 task 读面），**不**留在 `capability/taskadapters`；本套文档已按“改判修订 / 移出”记账。
- ❓ **lifecycle/media/terminal/worker/taskcompletion 的归宿**：它们不是 TargetAuthorizer/ResultSink，却放在 taskadapters。是并入 `capability/task` 的 `api/deps` 端口 + `assembly`，还是允许 `capability/task` 下另立子包（`media/`、`terminal/`）？PR13 未逐文件裁决；本套文档按“收敛合并回 task/assembly，不保留 adapter”记账，待主控确认。
- ❓ **drama/canvas 消费侧适配的生命周期**：W1 只接 workbench；canvas 属 Slice 3（Canvas 2.0）、drama 属 Slice 4。是否在 W1 就把通用 TargetAuthorizer 定义好等后续接入（建议是），还是到时再立？`TargetAuthorizer` 先于路由/报价是 TSK-01 硬要求，W1 workbench 必须已有授权适配。
- ❓ **authorizer 错误折叠**：旧代码将 DB 查询错误映射为 `ErrTargetForbidden`/`ErrAccountInactive`；绿地是否维持 fail-closed 同时区分 `ErrUnavailable`？建议区分（不改变拒绝决策），但需主控/identity 契约确认。
- ❓ **`Epoch` 来源**：canvas/drama/ecommerce 用业务 `Revision`，shortplay 固定 1；绿地 task 的 `epoch`/`control_epoch` 语义需与 `task` 契约对齐（尤其 canvas 2.0 的 revision 模型），不能照搬“revision floor 1”。
- ❓ **`ApplyRetryCap` 旧实现是否已 fail-open**：本文件只看到 adapter 转发（`lifecycle/hosts.go:85-95`）；任务控制面旧实现的确切漏洞以 PR13 `distilled/02` §四.2 与 `greenfield/04` §2.1 TSK-02 为准（旧仓 `return nil` 放行），编码前须回旧 `task` 核实并写回归负例。
- ❓ **媒体/终端/重试端口是否 W1 必须保留**：W1 验收（`greenfield/04` §第三部分）主要覆盖 workbench 提交流/worker/轮询/结算；媒体恢复、文本回放、取消等完整链路可能延后。端口形状可先定义，但不要为“保留适配器”而提前实现未验收能力。
- **范围/计数说明**：`source-files.tsv` 中 taskadapters 34 文件 / 2,718 行为非空行口径（`read` 显示总行数略多）；测试 17 个只作证据引用，未建 L2。`ecommerce`/`shortplay` 的 L2 按契约仍逐文件建文，但迁移判断均为“明确退役”。
- **圣经 vs 旧码冲突已按圣经记账**：ecommerce/shortplay 适配器存在且被装配 ≠ 应迁移；`PlatformSubmission`/`CreationGeneration` 回调与 Legacy 无绑定领取在 `distilled/02` §四.3 被删除，`greenfield/04` §2.1 要求只留控制面领取 + `ResultSink` 写回。旧适配器中任何“旁路更顺”的实现都只能作反例。
