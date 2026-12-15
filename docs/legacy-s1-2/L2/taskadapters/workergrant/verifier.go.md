# `workergrant/verifier.go`

> 域：taskadapters · 角色：identity worker TaskGrant 校验器→task.TaskWorkerAuthorizer 的形状适配 · 迁移判断：保留并重写 · 代码量：约 54 行

## 1. 角色（承担什么）

唯一把 `identity/worker.TaskGrantSigner` 与 `task.TaskWorkerAuthorizer` 接起来的适配器：调用 signer 验证 worker grant token，再把 `identity` 的 grant 形状转换为 `task.WorkerGrant{WorkerID, Consumers}`。不改签名/权限语义，不新增 authority（`backend/internal/taskadapters/workergrant/verifier.go:1-8`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewVerifier`：signer 为 nil→`ErrVerifierUnavailable`（fail-closed，`:27-33`）。
- ✅ `VerifyTaskWorkerGrant(token, now)`：自身/signer nil→`task.ErrWorkerGrantRequired`；调 `signer.VerifyTaskWorkerGrant(token, now)`，验证错误**原样上抛**，不降级为空 grant（`:38-45`）。
- ✅ 形状校验：`strings.TrimSpace(grant.WorkerID)` 必须非空、`len(grant.Consumers)>0`，否则 `task.ErrWorkerGrantRequired`（`:46-49`）。
- ✅ Consumer 转换：逐个 `TrimSpace`；任一为空→`task.ErrWorkerGrantRequired`（整 grant 拒绝，不静默丢弃）；返回 `task.WorkerGrant{WorkerID: trimmed, Consumers: []task.ConsumerKind{...}}`（`:50-58`）。
- 编译期接口断言 `var _ task.TaskWorkerAuthorizer = (*Verifier)(nil)`（`:61`）。
- 语义：token 校验与 TTL/轮换/签名算法仍由 identity signer 负责（PR13 `distilled/02` §二.3 的 Worker 签名授权、默认 10m TTL 等属于 identity）；本适配器只保证“验证通过且 workerID/consumer 列表可用”才交给 task 控制面。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server` 的 task runtime 装配（`repository/taskstore/runtime.go:20` import；worker grant verifier 注入 `task.ControlOptions.TaskWorkerAuthorizer`）。
- 下游：`identity/worker.TaskGrantSigner.VerifyTaskWorkerGrant`、`task.WorkerGrant/TaskWorkerAuthorizer/ErrWorkerGrantRequired`。
- 跨域边：`task worker claim → taskadapters/workergrant → identity/worker（签名校验）`；任务控制面不 import identity/worker，identity/worker 不 import task。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（正面）：**这是 taskadapters 里最符合“只做适配器”定位的文件**——无业务规则、无存储、无全局态、双向隔离清晰、验证失败 fail-closed、空字段不静默过滤。
- 可改进：依赖具体 `*worker.TaskGrantSigner` 而非 identity 的窄接口（`WorkerGrantManager`/Verifier 端口），测试需真 signer；消费者列表转换与 task 的 `ConsumerKind` 集合校验可交给 `task/api` 的构造函数。
- 没有 `api/`、没有独立 auth；绿地的 `capability/taskadapters` 可保留同类形态。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/taskadapters`（身份端口→task Authorizer 适配）→ 或 `capability/task` 的 `WorkerGrantVerifier` 端口由 `assembly` 用 identity 端口实现。保持“无 api、无存储、无业务规则”。
- 保留：验证错误上抛不降级、workerID 与 consumers 非空、空 consumer 整单拒绝、trim 规范化、`ErrWorkerGrantRequired` fail-closed。
- 改变：依赖 identity `api` 的窄接口（如 `WorkerGrantManager.VerifyTaskGrant`）而不是具体 signer；补充 grant 过期 `now` 边界测试；consumer 值需在 task 已知 consumer 集合内（未知 consumer 应由 task 侧拒绝，而非在此硬编码）。
- 最小测试：nil signer 构造失败；空 token/验证失败→错误非 nil；空 workerID/空 consumers/含空 consumer→ErrWorkerGrantRequired；正常转换保留顺序与 trim；过期 token 拒绝。

## 6. 证据

- `backend/internal/taskadapters/workergrant/verifier.go:19-61` — 全文。
- `backend/internal/taskadapters/workergrant/verifier_test.go` — `TestVerifierConvertsIdentityGrantToTaskConsumers`、`TestVerifierFailsClosed`。
- `backend/internal/repository/taskstore/runtime.go:20` — 装配 import。
