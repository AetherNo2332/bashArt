# `route_kind.go`

> 域：task · 角色：路由类型常量 · 迁移判断：收敛合并 · 代码量：约 8 行

## 1. 角色（承担什么）

四个路由类型的公共常量，无行为。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：`logical_model`、`system_channel`、`custom_channel`、`workflow`（`route_kind.go:4-8`）。路由类型为显式提交意图，工作流需显式 `routeKind=workflow`（见 `application/creation_route_rules.go:22-64`）。
- 🛠️ W1 范围只落 `logical_model + system_channel`；`custom_channel` 与 `workflow` 在当前 slice 不启用（PR13 04:78-80、README 三：`/api/ai/custom` 延后不收敛进 task）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/input_rules.go:149-155`、`application/creation_route_rules.go`；下游：无。跨域边：无。

## 4. 反思（旧实现的反面教材或可复用内核）

无实现问题；命名 `TaskRouteXxx` 与 `TaskRoute` 类型分离，至今未在 `api` 中正式声明（顶层导出）。绿地应作为 intake 输入枚举的一部分，收窄为当前启用的两值 + 明确拒绝其余，而不是 4 值全开等下层判。

## 5. 绿地重写落点（What if rewriting）

并入 `capability/task/api` 的 `Intent`（capability/model/operation 已表达路由选择）或 intake 内部枚举；W1 仅 logical_model/system_channel，未知/未启用路由显式 `ErrInvalid`。

## 6. 证据

`backend/internal/task/route_kind.go:1-9`；`application/creation_route_rules.go:22-64`；W1 范围 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:78-80`。
