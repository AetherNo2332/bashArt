# `runtime_management.go`

> 域：logicalmodel · 角色：管理员保存/归档/仿真用例编排 · 迁移判断：保留并重写 · 代码量：约 113 行

## 1. 角色（承担什么）
旧 Runtime 的管理端写路径：校验管理员 → 调领域 `Service.PrepareBundle` → 存储事务保存 bundle → 失效路由目录 → 写审计 → 返回管理视图；归档模型（禁止归档自动同步来源的模型/在用模型）；路由仿真（管理员权限 + 当前目录快照 + `SimulateRoute`）；以及一份与 `source.go` 重复的 `applyLogicalModelSource`。

## 2. 业务逻辑（可验证的事实）
- ✅ `adminLogicalModels`（`runtime_management.go:12-22`）：`RequireAdmin` 后返回 `AdminModels()`。
- ✅ `saveAdminLogicalModel`（`:24-62`）：`RequireAdmin` → `PrepareBundle(actor.ID, id, req)`（校验失败不落库）→ `SaveLogicalModelBundle` 事务 → `invalidateRouteCatalog()` → 审计 `logical_model.create|update`（meta：`revisionId`、`routeCount`）→ 返回 `AdminModel(id)`。**注意：存储成功后才写审计；审计失败会返回错误，但保存已生效**；目录失效也在审计之前。
- ✅ `deleteAdminLogicalModel`（`:64-128`）：
  - 管理员；模型不存在/已归档 → “前台模型不存在或已删除”；
  - `SourceChannelModelID != ""` → “该前台模型由系统渠道自动同步，请在系统渠道模型中停用”（禁止删除来源投影模型）；
  - 先构造 `logical_model.archive` 审计事件（meta code/name），再 `ArchiveLogicalModel(id, audit, time.Now())` 单事务归档 + 写审计；
  - `ErrLogicalModelInUse` → “前台模型仍被排队中或进行中任务使用，请等待任务结束后再归档”；`ErrNotFound` → 不存在；
  - 成功后 `invalidateRouteCatalog()`。
- ✅ 归档存储语义（`repository/logical_models.go:471-507`）：PostgreSQL 对模型行加 `FOR UPDATE`；统计 `logical_model_id=id AND status IN (queued,running,submission_uncertain)` 的任务数，>0 返回 `ErrLogicalModelInUse`；置 `enabled=false, archived_at=now`；审计事件同事务写入；已归档模型仍可被历史任务/账单读取 revision（归档只隐藏目录）。
- ✅ 仿真（`:144-179`）：`RequireAdmin` → 取路由目录快照（只含未禁用模型）→ 模型不存在/未启用 → “前台模型未启用或尚未发布” → `SimulateRoute`（合并默认值、产品能力匹配、线路诊断）→ 转回应用层结果。
- ✅ `applyLogicalModelSource`（`:183-216`）与 `service.go:127-144` 重复：检查渠道模型存在、所属为系统渠道、取能力/默认值、`ApplySource`。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go:186-223,236-247`（`AdminLogicalModelsRaw/SaveAdminLogicalModelRaw/DeleteAdminLogicalModel/SimulateLogicalModelRouteRaw/SaveAdminLogicalModelStateRaw`）；HTTP 管理路由经旧 service/host → 这些 Raw 出口。
- 下游：`Service`、`StorePort`（bundle 保存/归档/逻辑模型查询）、`RequireAdmin`、`AppendAudit`、`NewAudit`、`invalidateRouteCatalog`、`SimulateRoute`、`ApplySource`。
- 跨域边：管理写是 `logicalmodel` 自己的用例，但审计 sink 来自 `audit`/旧 channeladmin host；绿地在 `module.go`/`surface/http` 用 `audit.Recorder` 端口，管理员鉴权由 `identity` 的 admin 能力或 surface 注入的 AdminGate 判定（不自持实现）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：保存前完整校验、事务写 bundle、归档行锁+在途任务检查、归档保留历史、禁止归档来源投影模型、管理操作后使目录失效、仿真只读快照。
- 反面 1：**审计在保存事务之外**（`runtime_management.go:42-56`），保存成功而审计失败时 API 返回错误且无法回滚；删/归档则把审计事件放进归档事务（架构不一致）。绿地应统一：管理写 + 审计同事务或 outbox/at-least-once（并测试）。
- 反面 2：失效目录在审计之前，审计失败不影响失效；但内存失效只在当前实例 → 多实例靠 coordinator（见 `runtime_router.go`）；绿地应经 store/version 端口保证。
- 反面 3：`applyLogicalModelSource` 重复实现；`simulateLogicalModelRoute` 用目录快照（禁用模型不可仿真），管理员无法对未启用/草稿做仿真，这与“配置中验证”冲突 ❓。
- 反面 4：`logicalModelBundle`（`:130-142`）是未使用的死 helper；错误全部 `kernel.BadAuthRequest`。
- 反面 5：归档与“新建任务引用 active revision”需在同一行锁串行（`repository/logical_models.go:509-531` 的 `requireActiveLogicalModelForTask`）；该不变量在 repository，绿地必须明确为 store 合同并测试并发归档/创建。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/module.go`（管理用例：Save/Archive/Simulate，构造时注入 Store/Audit/Admin 检查/Clock/ID）与 `surface/http`（管理员路由）；`catalog/catalog.go` 暴露 `PrepareBundle`/`AdminView`；`store/` 实现 bundle 事务、归档行锁、在途检查、审计同事务。
- 要保留的语义：归档在用模型拒绝；来源投影模型不可删；归档只隐藏新目录；管理写后目录失效；仿真只读；审计动作名 `logical_model.create/update/archive` 与 metadata（revisionId/routeCount、code/name）。
- 必须改变的做法：不再以 Host 函数注入 `RequireAdmin/AppendAudit/NewAudit`，用 `api.Deps` 窄接口；审计与写同事务/outbox；删除重复 source 实现；错误 typed。
- 最小测试点：保存后 audit 与 revision 同事务（audit 失败全回滚）；归档在途任务存在 → 拒；归档后历史 revision 可读；来源投影模型删除 → 拒；仿真权限/快照/结果；并发“归档 vs 创建任务”只能一个成功。

## 6. 证据
- `backend/internal/logicalmodel/runtime_management.go:24-62` — 保存流程与审计顺序。
- `backend/internal/logicalmodel/runtime_management.go:64-128` — 归档限制与错误映射。
- `backend/internal/logicalmodel/runtime_management.go:144-179` — 仿真用例。
- `backend/internal/repository/logical_models.go:471-531` — 归档事务、在途检查、创建任务时校验 active revision。
- `backend/internal/logicalmodel/service.go:127-144` — 被重复的 source 逻辑。
