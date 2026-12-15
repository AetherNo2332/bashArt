# `ecommerce/binding.go`

> 域：taskadapters · 角色：ecommerce 项目的 Target/ControlBinding 构造器（历史） · 迁移判断：明确退役 · 代码量：约 51 行

## 1. 角色（承担什么）

构造 ecommerce consumer 的 `task.TargetRef`；用 `BindingRequest`（Task、Principal、Grant、ProjectID、ResolutionVersion、Now）校验 owner/target 一致后调 `task.NewControlBinding` 生成绑定行，并允许覆盖 `ResolutionVersion`。已随 ecommerce 域退役。

## 2. 业务逻辑（可验证的事实——不迁入）

- `ProjectTarget(projectID)` → `TargetRef{Kind:"ecommerce_project", ID:trim(projectID)}`（`backend/internal/taskadapters/ecommerce/binding.go:13-15`）。
- `NewProjectBinding`：target 必须 `Valid()`；principal/subject 与 owner 非空；`grant.Owner==owner && grant.Target==target`；若 `task.ProjectID` 非空则必须等于 target.ID；否则 `ErrTargetForbidden`；然后 `task.NewControlBinding(..., ConsumerEcommerce, grant, now)`；`ResolutionVersion>0` 时覆盖（`:33-56`）。
- 🛠️ 退役：`ecommerce` 域不建表、不建适配器（PR13 `distilled/04` §三.1）；本文件属于 ecommerce 专属绑定面。
- 这是旧“消费方自己构造绑定”的过渡形态；绿地 `task.SubmitForPrincipal` 在单事务内创建绑定（TSK-01），消费方不再持绑定构造权。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`ecommerceagent/application/task_binding.go:9` 等 ecommerce 提交路径；`binding_test.go` 8 个测试。
- 历史下游：`task.NewControlBinding`、`identity.Grant/OwnerScope`、`model.Task`。
- 绿地：无；ecommerce 边整体删除。

## 4. 反思（旧实现的反面教材或可复用内核）

- 值得借鉴的只有“消费方不得自报 owner、grant 必须覆盖同 owner/target、task.ProjectID 不得指向别的项目”的校验直觉；其余不应迁移。
- 仍由消费域拼 `TaskControlBinding`，说明旧控制面的绑定写入不是单一门面（TSK-01/02 要修的结构问题）；在绿地保留此类 helper 只会重新制造旁路。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 同类能力已由 `capability/task` 的 `SubmitForPrincipal` 内聚：task 从授权薄门面取得已验证 owner/target/grant 后自己建绑定。

## 6. 证据

- `backend/internal/taskadapters/ecommerce/binding.go:20-56` — 全文。
- `backend/internal/taskadapters/ecommerce/binding_test.go` — 8 个测试（历史）。
- PR13 `docs/distilled/04-drama-workbench-ark-retired.md` §三.1；`docs/greenfield/04-slice2-w1bc-spec.md` §2.1 TSK-01。
