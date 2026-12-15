# `shortplay/target.go`

> 域：taskadapters · 角色：shortplay 的 Target/Submission/Binding 构造器（历史） · 迁移判断：明确退役 · 代码量：约 43 行

## 1. 角色（承担什么）

把 shortplay 作品 ID 映射为 `task.TargetRef{Kind:"shortplay"}`、构造 shortplay consumer 的 `task.Submission`，并在拿到 grant 后调 `task.NewControlBinding` 生成绑定行（`backend/internal/taskadapters/shortplay/target.go:19-48`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- `Target(shortplayID)` 只 TrimSpace；空 ID 留给控制面拒绝（`:21-23`）。
- `Submission`：`Kind/Target/Consumer=shortplay/Spec/Idempotency`，不含 owner（`:28-36`）。
- `Binding`：grant target 必须 `shortplay` 且 ID 非空；`taskRow==nil`→`errors.New(...persisted task row is required)`；不校验 `taskRow.ProjectID`（与 drama 不同），直接 `task.NewControlBinding(...)`（`:41-48`）。
- 🛠️ 退役：PR13 `distilled/04` §三.2；shortplay 域/表/适配器不重建。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`shortplay/admission.go:58`、`shortplay/target_test.go` 3 个测试。
- 历史下游：`task.TargetRef/Submission/NewControlBinding`、`identity.Grant`、`model.Task`。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：空 ID 不兜底、grant target 必须匹配、consumer 常量统一来源。
- 病灶：不检查 taskRow 的归属/项目，绑定与任务的同元组只靠调用方；与 drama 版本不一致，说明复制后各自腐化。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁；绑定由 `task.SubmitForPrincipal` 内聚。
- 教训：任何消费域 adapter 都不应持有 `NewControlBinding` 调用权。

## 6. 证据

- `backend/internal/taskadapters/shortplay/target.go:21-48` — 全文。
- `backend/internal/taskadapters/shortplay/target_test.go` — 3 个测试（历史）。
