# `contract.go`

> 域：task · 角色：控制面公共契约（类型/状态/租约/结果路由） · 迁移判断：保留并重写 · 代码量：约 400 行

## 1. 角色（承担什么）

只定义公共契约：TaskID/TaskKind/Status/ConsumerKind、Submission/Spec/IdempotencyKey、Handle/View/Event/Filter/Page、ControlPlane/ExecutionControl、ExecutionLease/ExecutionTask/WorkerGrant、ResultEnvelope/ResultSink/SinkRouter；含 `SinkRouter` 实现（本文件唯一带可变状态的逻辑）。

## 2. 业务逻辑（可验证的事实）

- ✅ 状态 6 个：`queued/running/succeeded/failed/cancelled/submission_uncertain`；终态判定额外含 `submission_uncertain`（`contract.go:35-42,113-120`）。`TaskStatusTextReplay` 在 model 另存，不在本接口枚举。
- ✅ `Submission.Validate`：kind、`target.Valid()`、consumer、operationId+clientId 必填；payload 非空须合法 JSON（`contract.go:126-143`）。
- ✅ `ExecutionLease.Validate`：taskID/owner/workerID/target/grantID/capabilities/epoch>0/expiresAt 非零，且 `now.Before(expiresAt)`（`contract.go:255-287`）。
- ✅ `SinkRouter.Register` 拒空 consumer、typed-nil sink、重复注册；`Route` 拒 nil ctx/已取消 ctx/空 TaskID/任务 ID 不匹配/未注册 consumer，全 fail-closed（`contract.go:369-422`）。路由只查身份，不代消费者做目标域授权。
- ✅ `Spec.Payload` 对 task core 不透明，kind 由 consumer 解释（`contract.go:28-30,53-60`）。
- ❓ `ResultRef.Version`/`ResolutionVersion` 的递进语义由 repository 决定，本文件无断言。

## 3. 连接（谁用它 / 它用什么）

上游：所有消费者（canvas/workbench/agent/…）与 `ControlService`；下游：仅 import `identity`（`TargetRef` 别名、OwnerScope、Grant）。跨域边：消费域只准依赖 task 的 `api`；绿地 `api/contract.go` 仅 stdlib，Principal 由 assembly 从 identity 适配（对照新仓 `capability/task/api/contract.go`）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：契约窄、身份相关字段都有 fail-closed Validate、`ResultEnvelope` 不复带 owner/grant 声明（sink 从 lease 再验证）。问题：`api` 文件混入 `SinkRouter` 实现与 `sync.RWMutex`；`ControlPlane.Submit` 在导出的 facade 上但生产零调用（PR13 §8.1），形成“有入口、门禁不全”的假象；`Spec.Payload` 为任意 `json.RawMessage`，任务核心无法验证。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/api/contract.go`（类型、接口、错误哨兵）+ `api/errors.go`；SinkRouter 若仍需放 `execution` 或 taskadapters，不进 api。按 TSK-01..05 增 `SubmitForPrincipal`、`QuoteTask`、`Snapshot`、`TypeForCapability`；删 `Submit`/`Subscribe`/Event 空壳（旧 `Subscribe` 必返 ErrSubscribeUnavailable）。新仓已落同名四方法 `api.ControlPlane`。

## 6. 证据

`backend/internal/task/contract.go:35-42,113-143,255-287,329-422`；TSK-01..05 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:94-105`；新仓对照 `backend/capability/task/api/contract.go`。
