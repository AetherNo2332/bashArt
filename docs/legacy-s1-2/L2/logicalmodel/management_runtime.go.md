# `management_runtime.go`

> 域：logicalmodel · 角色：管理端专用 Runtime 壳（窄依赖/独立缓存） · 迁移判断：收敛合并 · 代码量：约 69 行

## 1. 角色（承担什么）
为“只做管理 + 生产路由解析”的场景提供第二个 Runtime 构造器：`ManagementDependencies`（Store、VersionCache、Coordinator、能力归一、RequireAdmin、AppendAudit、NewAudit）→ 内部仍构造一个 `*Runtime`，但缓存参数、依赖都收窄；暴露保存/删除/按 state 输入解析。它是对“Runtime 依赖袋必须全量依赖”的一种补丁。

## 2. 业务逻辑（可验证的事实）
- ✅ 构造（`management_runtime.go:10-38`）：`ManagementDependencies` 注释明确“不含 task 提交、计费与媒体执行”；只暴露 admin 用例与生产 route resolver；私有 Runtime 不能被当半配置的 task runtime 用。
- ✅ 必填检查：`Store, VersionCache, NormalizeCapability, RequireAdmin, AppendAudit, NewAudit`（**不检查 Coordinator**，可 nil）；缺失 → `ErrRuntimeUnavailable`。
- ✅ 内部 Runtime 参数：`repo=runtimeStore{port: d.Store, ctx: context.Background()}`、`routeCatalogTTL=30s`、`routeCatalogMaxStale=5m`、`routeHealthBlocked=make(map…)`；`VersionCache` 用于路由目录版本。
- ✅ 方法：
  - `SaveAdminLogicalModelStateRaw(actor,id,raw,sourceID)`（`:40-51`）：解码 `LogicalModelRequest`，写 `SourceChannelModelID`，调 `saveAdminLogicalModel`，返回 JSON；错误经 `runtimeJSON`。
  - `DeleteAdminLogicalModel`（`:53-58`）：转发 `deleteAdminLogicalModel`（管理员/来源/在用限制同 `runtime_management.go`）。
  - `ResolveLogicalModelStateRaw(id, raw)`（`:60-76`）：解码成 `Intent`，调 `resolveLogicalModel(nil, id, intent)`——**access 为 nil 表示管理迁移视角的系统级可见性**（保留既有迁移语义）；返回 `encodeRoutedState`。
- ⚠️ 这是“第二个构造器 + 第二套缓存”，与 `NewRuntime` 并存；同一进程里可能有两份独立目录缓存/健康 map（只共享 VersionCache/store）。

## 3. 连接（谁用它 / 它用什么）
- 上游：旧 bootstrap 管理迁移/管理命令（`cmd/server/bootstrap` 的 admin/migration 工具）、管理员保存路径。
- 下游：`Runtime` 私有方法、`StorePort`、`VersionCachePort`、`CoordinatorPort`、`NormalizeCapability`、`RequireAdmin`、`AppendAudit`、`NewAudit`；`runtime_state_wire.go` 的 state 编解码。
- 跨域边：绿地不需要独立 `ManagementRuntime`；一个 `module.New(deps)` 构造唯一 `Module`，`surface/http` 承载管理路由，`api.Admin` 暴露管理用例；复用同一目录/路由。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：识别出“管理用例不需要 task 提交/媒体执行依赖”，这个依赖收窄方向是对的；管理解析要和生产路由用同一套能力/健康/优先级/加权规则（注释 `:60-62`）也是对的。
- 反面 1：用**第二个 Runtime 构造器**解决依赖袋过大的问题，而不是拆接口/拆模块；导致两套缓存、两套构造、状态不一致风险（一个实例的失效不通知另一个）。
- 反面 2：`ManagementDependencies` 仍是 7 个函数/端口字段（含 `RequireAdmin/AppendAudit/NewAudit` 三个 host 函数），接近 G4 红线；`NormalizeCapability` 仍是原始能力域函数。
- 反面 3：`ResolveLogicalModelStateRaw` 用 `nil access` 绕过分组可见性，是“系统级”旁路，若误接到用户路径会越权；绿地必须区分 `ResolveForSystem` 与 `ResolveForUser(group)`。
- 反面 4：仍然 Raw JSON，且错误返回 `(json.RawMessage, error)`。

## 5. 绿地重写落点（What if rewriting）
- 落点：合并进 `capability/logicalmodel/module.go` 的唯一 `New(Deps)`：Deps 只含 Store、Audit、Now、NewID（现绿地 `api/deps.go:40-45`），管理鉴权由 surface 的 AdminGate/identity api 负责或在 module 方法参数中带 actor 校验；不再有第二 Runtime。
- 要保留的语义：管理解析与生产解析同一套规则；系统级解析（nil access）与用户级解析必须显式分方法，系统级仅内部/管理使用；管理保存/删除语义同 `runtime_management.go`。
- 必须改变的做法：删除第二构造器/第二缓存；不暴露 Raw；分组可见性不能用隐式 nil 绕过。
- 最小测试点：管理解析与用户解析对同一 intent 得到相同候选（可见性除外）；系统级解析入口不允许从 HTTP 用户路由触达；模块构造缺依赖即失败。

## 6. 证据
- `backend/internal/logicalmodel/management_runtime.go:10-38` — 依赖收窄与第二 Runtime 构造。
- `backend/internal/logicalmodel/management_runtime.go:40-76` — 三个管理方法、nil access 系统解析。
- `backend/internal/logicalmodel/runtime.go:58-66` — 全量 `NewRuntime`（对比）。
- `backend/internal/logicalmodel/runtime_router.go:323-385` — 两者共用的解析规则。
