# `ecommerce/sink.go`

> 域：taskadapters · 角色：ecommerce ResultSink（历史） · 迁移判断：明确退役 · 代码量：约 143 行

## 1. 角色（承担什么）

ecommerce consumer 的结果回写门：`Deliver` 复验 lease/envelope/binding/Grant 有效期/resolution/项目归属，然后调用 `Materializer.Materialize(ctx, taskID)`。已随 ecommerce 域退役。

## 2. 业务逻辑（可验证的事实——不迁入）

- 构造：`Repository==nil`→`ErrUnavailable`；`Materializer==nil`→`ErrMaterializerMissing`（`backend/internal/taskadapters/ecommerce/sink.go:55-67`）。
- `Deliver`：nil→`ErrMaterializerMissing`；ctx→`ErrLeaseInvalid`；`lease.Validate(now)`；owner=user；target=`ecommerce_project` 非空；envelope TaskID/Consumer(`ecommerce`)/Target 一致；`TaskControlBindingForTask` 存在；绑定七项一致；`now.Before(binding.GrantExpiresAt)`；`ResolutionVersion` 相等；`EcommerceProject(lease.Owner.ID, lease.Target.ID)` 存在且 `UserID==owner`、`User` active；最后 `materializer.Materialize(ctx, string(lease.TaskID))`（`:72-148`）。
- 与 canvas/drama/shortplay 的不同：`Materializer` 只收 `(ctx, taskID)`，不传 lease；这意味着 materializer 拿不到已验证的 owner/target/epoch，需自行按 taskID 回查（安全边界被削弱）。
- 🛠️ 退役：PR13 `distilled/04` §三.1；同域 `doc.go` 说明 workbench image/video 提交仍走 legacy（无 ecommerce materializer result stage，`:30-32`），也反证该 sink 并未覆盖全部 ecommerce 路径。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`cmd/server/bootstrap/ecommerce_bootstrap.go:21`、`repository/taskstore/runtime.go:17`；`sink_test.go` 11 个测试。
- 历史下游：`model.TaskControlBinding/EcommerceProject/User`、`task.ExecutionLease/ResultEnvelope/SinkRouter`、ecommerce materializer。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：相同的 fail-closed 校验顺序与“仅从 lease 取 authority”的声明。
- 病灶：① 与另外三个 sink 复制；② 接口漂移成只传 taskID，与 contract 注释“authority only from lease”冲突；③ ecommerce 域仍被注册到 task sink router，说明退役前的“已闭环”叙述覆盖不全。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 通用替代：消费域 callback 只接收 task 已验证的完成事实（含 taskID/owner/target/resolution），由 module 自己按同事务/唯一键幂等落库；不存在 ecommerce consumer。

## 6. 证据

- `backend/internal/taskadapters/ecommerce/sink.go:32-36,72-106` — 接口与 Deliver。
- `backend/internal/taskadapters/ecommerce/sink.go:138-148` — 项目归属与委托。
- `backend/internal/taskadapters/ecommerce/sink_test.go` — 11 个测试（历史）。
