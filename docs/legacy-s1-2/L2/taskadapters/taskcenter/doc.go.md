# `taskcenter/doc.go`

> 域：taskadapters · 角色：taskcenter 查询适配器包说明 · 迁移判断：改判修订 · 代码量：约 20 行

## 1. 角色（承担什么）

纯注释：说明 taskcenter 是任务中心唯一查询聚合点，仅消费 `task.ControlPlane` + `authz.ScopeRegistry`、不读 repository；列出三条 scope 语义与依赖方向，并记两笔迁移债 `SCOPE-02`（handler/web 仍走旧 task list，尚未切到本 adapter）、`TASKCENTER-01`（handler 仍调 `TasksWithOptions(userID,...)`，R6c 切换）（`backend/internal/taskadapters/taskcenter/doc.go:1-20`）。

## 2. 业务逻辑（可验证的事实）

- 无运行时代码。
- 三条规则声明：空 scope=调用者自己的 owner（不是全部）；显式 scope 由 authz 解析后用 `NarrowPrincipal` 收窄再查；多 owner 结果有界并标注来源 owner（`:5-10`）——与 `adapter.go` 实现一致。
- 依赖方向声明：`taskadapters/taskcenter -> task + authz + identity`，不得 import repository/database/app/handler/消费域（`:11-13`）。
- 历史事实：写本文件时 handler 尚未切到 adapter，任务中心存在新旧两条读路径（`:15-20`）。

## 3. 连接（谁用它 / 它用什么）

- 不被 import；实现在 `adapter.go`。
- 与 `handler/task_center_port.go`、`cmd/server` 的 `ConfigureTaskCenter` 装配相关。

## 4. 反思（旧实现的反面教材或可复用内核）

- “空 scope=自己”与“聚合有界并标 owner”的声明清晰，适合作为任务中心读模型 README 的核心不变量。
- 因为其职责是读侧聚合而非 target 授权/结果回写，放在 `taskadapters` 包本身是命名/边界错位；doc 声称“不 import repository”与 `adapter.go` 的实现一致，但 `task.ControlPlane` 是 task 内部接口（非 `api` 稳定面），跨包耦合仍重。

## 5. 绿地重写落点（What if rewriting）

- 不迁该文件到 `capability/taskadapters`；其内容改写为任务中心模块（后续 Slice）的读模型说明。
- 保留三条不变量与两笔迁移债的教训：切换消费者必须删旧路径（`SCOPE-02`/`TASKCENTER-01` 不应永留）。

## 6. 证据

- `backend/internal/taskadapters/taskcenter/doc.go:1-20` — 全文。
- `backend/internal/taskadapters/taskcenter/adapter.go:84-170` — 对应实现。
