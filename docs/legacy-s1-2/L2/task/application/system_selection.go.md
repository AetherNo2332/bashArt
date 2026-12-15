# `application/system_selection.go`

> 域：task · 角色：系统渠道选择入口（store+normalize 注入） · 迁移判断：收敛合并 · 代码量：约 44 行

## 1. 角色（承担什么）

系统渠道选择的最小入口：读 store 的渠道与模型状态，用注入的 normalize 归一能力配置，然后调 `resolveSystemChannelModelSelection`；同时给 Runtime 一个包装。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewSystemSelection`：store 非 nil 且 normalize 非 nil，否则 ErrUnavailable（`application/system_selection.go:21-26`）。
- ✅ `ResolveRaw`：解码 input → `resolveSystemChannelModelSelection(access,input,kind,operation)` → marshal 返回（即使 err 也返回编码后的 next 与 err）（`:28-42`）。
- ✅ Runtime 包装 `resolveSystemChannelModelSelection` 用 `r.store` 与 `r.models.NormalizedChannelModelCapabilityRaw` 调 `NewSystemSelection`（`:44-49`）。

## 3. 连接（谁用它 / 它用什么）

上游：`creation_route.go:62-71`（`SystemChannelSelectionRaw`）、`creation_route.go:36-41`；下游：`SystemSelectionStore`（repository）、`resolveSystemChannelModelSelection`（`creation_system_route.go`）、logicalmodel.Access。跨域边：task → logicalmodel/system channel 目录。

## 4. 反思（旧实现的反面教材或可复用内核）

这是 logicalmodel 的“选择+访问”领域入口，放在 task application；`Access` 与路由解析紧耦合，无法脱离 task 复用（如报价、模型预览都要同一逻辑）。绿地：`logicalmodel` 提供 `ResolveTaskSelection(access, input, kind, operation) → RoutedModel`；`generation`/billing 用同一结果；task 不接触 system channel store。

## 5. 绿地重写落点（What if rewriting）

归 `capability/logicalmodel`（或 `generation` 的 route 解析子包）；task `Preparer` 只调用 `Resolve` 并冻结结果。

## 6. 证据

`backend/internal/task/application/system_selection.go:11-50`；`creation_system_route.go:11-50`。
