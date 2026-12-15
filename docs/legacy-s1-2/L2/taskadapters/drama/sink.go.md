# `drama/sink.go`

> 域：taskadapters · 角色：drama ResultSink（复验租约/绑定/归属后委托 materializer） · 迁移判断：保留并重写 · 代码量：约 155 行

## 1. 角色（承担什么）

`ConsumerDrama="drama"` 的 `ResultSink`：在 `Deliver` 中复验 lease、envelope、`TaskControlBinding`、Grant 有效期、resolution 版本与 drama production 归属，然后调用 `Materializer.MaterializeLeased`。不写任务终态，不直接写 drama 表。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造：`Repository=nil`→`ErrUnavailable`；`Materializer=nil`→`ErrMaterializerMissing`；`Now` 缺省 `time.Now`（`backend/internal/taskadapters/drama/sink.go:58-70`）。
- ✅ 顺序：nil 检查→ctx 有效→`lease.Validate(now)`→owner 必须 `user`、target 必须 `drama_project` 且 ID 非空→envelope 的 TaskID/Consumer(`drama`)/Target 一致→`TaskControlBindingForTask` 存在→绑定七项比对（ownerKind/ownerID/targetKind/targetID/consumerKind/epoch/grantID）→`now.Before(binding.GrantExpiresAt)`→envelope.ResolutionVersion 等于 binding.ResolutionVersion→`DramaProduction(target.ID)` 存在且 `ProjectID==target.ID`、`UserID==Owner.ID`、用户 active→委托 materializer（`:75-161`）。
- ✅ 错误语义：lease 无效/过期→`ErrLeaseInvalid`；绑定/归属不符→`ErrLeaseMismatch`；信封/消费方/target 不符→`ErrEnvelopeMismatch`；resolution 不符→`ErrResolutionMismatch`；materializer 错误上抛（测试 `sink_test.go` 15 个）。
- ✅ 只从 lease 取 authority；envelope 不携带 owner/capability（`:69-74`）。
- ✅ `Register` 调 `SinkRouter.Register(ConsumerDrama, s)`；空 router→`ErrSinkRouterUnavailable`（`:163-172`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.SinkRouter.Route` 按 consumer 分发（`repository/taskstore/runtime.go:16` 的装配、`cmd/server` 的 sink router 构建）；测试 `sink_test.go`。
- 下游：`model.TaskControlBinding/DramaProduction/User`、`task.ExecutionLease/ResultEnvelope/SinkRouter`、`Materializer`（通常 `LeaseMaterializer`→drama app）。
- 跨域边：`task（终态）→ sink(drama) → drama ResultApplier`；task 是任务/绑定所有者，drama 是结果归属所有者。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：先持久绑定、再 Grant 有效期、再 resolution、再真实归属的四重校验，以及所有错误 fail-closed；`ResolutionVersion` 防旧版本结果覆盖新解析。
- 病灶：与 canvas/shortplay sink 复制粘贴（本文件与 shortplay 155/153 行同构），ecommerce 的 `Materializer` 签名还漂移成 `Materialize(ctx, taskID)`；每个域都重复读 `TaskControlBinding`/`User`，跨域查询放大。
- `doc.go` 已承认 legacy 提交仍可绕开绑定（DRAMA-ADAPTER-02）；sink 再严密也挡不住“任务从未写绑定”时的过期结果路径——但缺绑定会被这里拒绝，符合 fail-closed。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/taskadapters` 的统一 `ResultSink` 路由 + `modules/drama` 的幂等落库回调；W1 不接 drama，Slice 4 落地。
- 保留：全部元组/过期/resolution/归属校验；consumer 与 target kind 的单一来源改为 `task/api` 常量，消除双边字面量复制。
- 改变：通用校验收敛到 task 侧一次完成，consumer 仅处理已验完成事实；不向 drama 暴露适配器 sentinel；materializer 幂等由 DB 约束保证。
- 最小测试：同 canvas sink 的负例集合 + `ResolutionVersion`、`GrantExpiresAt`、缺失绑定、跨账户 production、停用账户、materializer 错误传播；路由未注册 consumer 拒绝。

## 6. 证据

- `backend/internal/taskadapters/drama/sink.go:75-112` — `Deliver` 主流程。
- `backend/internal/taskadapters/drama/sink.go:121-161` — lease target/envelope/binding/归属校验。
- `backend/internal/taskadapters/drama/sink_test.go` — 15 个测试。
