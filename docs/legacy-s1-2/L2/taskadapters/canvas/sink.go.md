# `canvas/sink.go`

> 域：taskadapters · 角色：canvas ResultSink（终态结果回写前复验租约/绑定/归属） · 迁移判断：保留并重写 · 代码量：约 140 行

## 1. 角色（承担什么）

`ResultSink.Deliver(ctx, lease, envelope)` 在把终态结果交给 canvas materializer 之前，复验执行租约、结果信封、`TaskControlBinding`、授权过期、resolution 版本与 canvas 真实归属。它不改变任务终态，也不写 canvas 数据（委托 `Materializer.MaterializeLeased`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造要求 `Repository` 与 `Materializer` 都非空，否则 `ErrUnavailable`/`ErrMaterializerMissing`；`Now` 缺省 `time.Now`（`backend/internal/taskadapters/canvas/sink.go:55-67`）。
- ✅ `Deliver` 顺序：ctx 为空/取消→`ErrLeaseInvalid`；`lease.Validate(now)`；lease target 必须 `Kind==canvas` 且 ID 非空；envelope 的 `TaskID`、`Consumer==ConsumerCanvas`、`Result.Target` 必须与 lease 一致；`TaskControlBindingForTask` 必须存在（`:72-105`）。
- ✅ 绑定比对六元组加两项：`OwnerKind/OwnerID/TargetKind/TargetID/ConsumerKind/Epoch/GrantID` 全等；`now.Before(binding.GrantExpiresAt)` 必须为真；`envelope.ResolutionVersion == binding.ResolutionVersion`，否则 `ErrResolutionMismatch`（`:125-133,96-101`）。
- ✅ 终局再做域内归属：`CanvasProjectForUser(lease.Owner.ID, lease.Target.ID)` 必须存在且属于 owner，`User` 必须 active（`:135-145`）。随后才 `materializer.MaterializeLeased(ctx, lease)`；materializer 错误原样上抛。
- ✅ `ConsumerCanvas = "canvas"`；`Register` 调 `task.SinkRouter.Register`，router 为空→`ErrSinkRouterUnavailable`；重复/空 consumer 由 router 拒绝（`:14,149-154`；测试 `sink_test.go:TestCanvasSinkRegisterRejectsDuplicates`）。
- ✅ 授权只从 lease 取，信封不携带 owner/capability 声明（注释 `:31-33,69-71`；测试 `TestCanvasSinkRejectsBadAuthority`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.SinkRouter.Route(ctx, lease, envelope)` 按 `ConsumerKind` 路由到本 sink（`task/contract.go:395` 附近）；`cmd/server/bootstrap/canvas_runtime.go:18` + `repository/taskstore/runtime.go:15` 装配；`canvas/events.go` 使用其错误值。
- 下游：`model.TaskControlBinding/CanvasProject/User`、`task.ExecutionLease/ResultEnvelope/SinkRouter`，以及由 `assembly` 注入的 canvas materializer（`Materializer` 接口）。
- 跨域边：`task → sink(canvas) → canvas materializer`（结果回写）；数据所有权仍在 canvas；适配器不拥有表。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：租约→信封→持久绑定→授权有效期→resolution→真实归属的多重 fail-closed 顺序，以及“仅从已验租约取 authority”的原则，是 `ResultSink` 的核心价值。
- 病灶：与 drama/ecommerce/shortplay 的 sink 几乎逐行复制（各约 140–170 行，仅常量/查询/委托签名不同），任一边界修复要改四处；ecommerce 版本的 materializer 甚至只拿 `taskID`，漂移可见。
- 本文件不负责 `FenceClaimed`；task worker 的围栏校验仍须按 TSK 口径失败即中止，不能靠 sink 兜底。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/taskadapters` 的通用 `ResultSink`/`SinkRouter` 只做“按 consumer 分发到消费方回调”；canvas 专属的租约/绑定/归属复核可收敛为 task 提供的统一校验结果（或 taskapi 暴露的已验证 lease/完成事实），消费方只负责幂等落库。
- 保留：全部元组校验、GrantExpiresAt、resolution 版本、域内归属/active 复查、materializer 幂等（按 task identity + resolution version）。
- 必须改变：不再让四个域各自复制；不要向消费域反向暴露适配器 sentinel；W1 不接 canvas，Canvas 2.0 接入时按 `canvas` 消费方注册。
- 最小测试：缺绑定、owner/target/consumer/epoch/grantID 各错一项、过期 lease、过期 Grant、resolution 不一致、跨账户/停用账户、materializer 错误冒泡、重复注册拒绝。

## 6. 证据

- `backend/internal/taskadapters/canvas/sink.go:72-106` — `Deliver` 全流程。
- `backend/internal/taskadapters/canvas/sink.go:115-145` — envelope/binding/归属校验。
- `backend/internal/taskadapters/canvas/sink.go:149-156` — 注册与接口断言。
- `backend/internal/taskadapters/canvas/sink_test.go` — `TestCanvasSinkDeliversValidatedLease`、`...RejectsBadAuthority`、`...RegisterRejectsDuplicates`。
