# `canvasbinding/active_target.go`

> 域：task · 角色：画布任务目标占用校验（防同目标并发） · 迁移判断：明确退役 · 代码量：约 28 行

## 1. 角色（承担什么）

画布任务的“目标是否仍被未完成任务占用”：读当前 document epoch 的 active bindings（已接受、未终态），按 target/row/output 关系判断冲突。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateActiveTarget`：`ActiveCanvasTaskBindings(owner,canvas,epoch)`；逐条解 ConsumerJSON；冲突条件：`sameTarget`（同 TargetNodeID 且任一方 RowID 空或相同）或 `sameOutput`（请求指定 OutputNodeID 且旧 OutputNodeID 相等或旧 TargetNodeID==请求 OutputNodeID）或 `inputIsOutput`（旧 OutputNodeID == 请求 TargetNodeID）→ 400“目标仍有未完成任务，请先处理已有任务”（`active_target.go:12-30`）。
- ✅ 注释：任务 binding 不可变（受任务状态释放），节点 metadata 可被历史修改，不能作为占用真相。

## 3. 连接（谁用它 / 它用什么）

上游：`canvasbinding/service.go:115-117`；下游：`repository.ActiveCanvasTaskBindings`、`canvas/commands`。跨域边：task canvasbinding → canvas 命令/仓储。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：占用判定基于持久任务 binding 而非节点展示 metadata；防同节点/行/输出并发写入。问题：这是画布域的并发控制规则，却活在 task 的 canvasbinding 子包并直读 repository；判断需要理解 canvas consumer 结构（row/output）。绿地在 canvas 提交入口（消费域）做占用检查，task 只保证绑定/幂等；或 canvas 用 task 的 active-by-target 查询。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/canvas`（提交/绑定域）。task 的 `SubmitForPrincipal` 不内嵌 canvas 占用规则；若要做统一的“target 单活跃”约束，由 consumer 传入或 task 提供按 target 查询（可复用）。

## 6. 证据

`backend/internal/task/canvasbinding/active_target.go:10-30`；调用 `canvasbinding/service.go:115-117`。
