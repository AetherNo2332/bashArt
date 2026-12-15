# `canvas/doc.go`

> 域：taskadapters · 角色：包边界说明 · 迁移判断：仅作反例 · 代码量：约 10 行

## 1. 角色（承担什么）

纯注释文件，说明 `taskadapters/canvas` 只负责 canvas 目标的授权与结果投递，声明依赖方向 `taskadapters/canvas -> task + canvas + authz`，并声称 canvas 核心与 task 核心都不 import 本包（`backend/internal/taskadapters/canvas/doc.go:1-10`）。

## 2. 业务逻辑（可验证的事实）

- 无运行时代码、无函数、无类型，不产生任何业务行为。
- ❓/反例：声明的依赖方向与实现不符——`backend/internal/canvas/events.go:15,56-57` import 本包并判断 `ErrTargetForbidden/ErrAccountInactive/ErrPrincipalRequired/ErrCapabilityMissing`；`backend/internal/repository/taskstore/runtime.go:15` 也 import 本包。适配器不是叶子。

## 3. 连接（谁用它 / 它用什么）

- 不被任何代码 import（Go 的 package doc 不产生符号）。
- 它是读者入口：交代 canvas authorizer/sink 的定位；实际连接以 `authorizer.go`、`sink.go` 为准。

## 4. 反思（旧实现的反面教材或可复用内核）

- “只做 canvas 授权与结果投递”的意图正确，但“核心从不 import 适配器”的声明没有守卫兜底，事实已被 `canvas/events.go` 打破；说明仅靠包注释无法维持依赖方向。
- 绿地应把这条边界交给 G2 import 图与 `api` 契约守卫，而不是注释。

## 5. 绿地重写落点（What if rewriting）

- 不迁该文件。`capability/taskadapters` 的包注释应按 ARCHITECTURE §G2 只允许 import `capability/task/api` 与 `capability/identity/api`；消费域错误语义不得由适配器的 sentinel 反向渗入业务域。
- 若保留 canvas 适配，错误映射应归 `modules/canvas` 自己或 `task/api` 的既有错误分类，删除 `canvas → taskadapters` 的 import。

## 6. 证据

- `backend/internal/taskadapters/canvas/doc.go:1-10` — 包说明全文。
- `backend/internal/canvas/events.go:15,56-57` — 反例 import。
- `backend/internal/repository/taskstore/runtime.go:15` — 反向依赖。
