# `runtime_ports.go`

> 域：logicalmodel · 角色：旧 Runtime 依赖袋与宽 StorePort / Access 闭包 · 迁移判断：仅作反例 · 代码量：约 122 行

## 1. 角色（承担什么）
定义旧包的所有“外部依赖”形状：`StorePort`（30 方法，涵盖逻辑模型/图/revision/线路/渠道模型/系统渠道/账单/尝试/任务切换/归档/ID）与 `RuntimeDependencies`（18 个函数/端口字段）、`CoordinatorPort`、`Access`（三个函数字段：`AllowsChannel`/`Pricing`/`ResolveSelection`）、`FailureFacts`、`Err*` 哨兵、`missingDependency`/`validateDependencies`。它是 G4（≤4 func 字段、禁 Host）与 G3（api deps 只 assembly 引）的直接反面。

## 2. 业务逻辑（可验证的事实）
- 哨兵（`runtime_ports.go:14-22`）：`ErrRuntimeUnavailable`、`ErrInsufficientCredits`、`ErrBillingChargeLimit`、`ErrLogicalModelInUse`、`ErrCatalogMismatch`。
- `StorePort`（`:29-83`）：读（可用性日志、账单、渠道模型/按ID/按key/批量、逻辑模型/列表、revision、lines、图、系统渠道、管理渠道）、写（Reserve 账单、attempt 创建/保存/标记派发、切线、bundle、归档、provider 状态、NextPrefixedID）。**它把 task、billing、channel、logicalmodel、audit 的读写都塞进一个端口**。
- `Access`（`:93-116`）：`UserID`；`AllowsChannel func(string) bool`；`Pricing func(string, ...string) (billing.Pricing,error)`；`ResolveSelection func(json.RawMessage,string,string) (json.RawMessage,error)`。辅助 `allowsChannel`（nil→false，失败关闭）、`requireChannel`（失败 → `ModelCatalogMismatch`“当前账号分组无权使用该模型，请刷新后重新选择”）、`pricing`（缺回调 → ErrRuntimeUnavailable）。
- `FailureFacts{Code,Message string; SafeRejection bool; RetryAfter time.Duration}`（`:118-122`）。
- `RuntimeDependencies`（`:124-162`）：`VersionCache, Store, Coordinator, UserAccess, SystemAccess, CreditPolicy, FeatureEnabled, NormalizeCapability, TextWire, ValidateThinking, ValidateWorkflow, ProtectTaskSecrets, DecryptTaskInputJSON, EstimateTaskBilling, RequireAdmin, AppendAudit, NewAudit, CreateDirectAttempt, FailureFacts`（19 个）。
- 校验（`:164-182`）：`missingDependency` 用 `reflect` 判断 nil（含 typed nil）；`validateDependencies` 要求除 `Coordinator` 外全部非 nil（18 项）；缺失 → `ErrRuntimeUnavailable`（fail-closed，但只报“依赖不可用”）。
- `CoordinatorPort`（`:85-91`）：`Enabled/RouteCatalogVersion/BumpRouteCatalogVersion/RouteBlockedUntil/BlockRoute`。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime.go`、`runtime_bridge.go`、`runtime_router.go`、`runtime_attempts.go`、`management_runtime.go`；组合根 bootstrap 构造依赖与 `Access`（`bootstrap/foundation_bootstrap.go:30-44`）。
- 下游：`billing`、`model`、`kernel`、`json`、`reflect`、`time`、`context`。
- 跨域边：这是旧包**所有**跨域依赖的清单，也是绿地要拆掉的边：`StorePort` 应拆为每子包自己的窄端口，由 `store/` 实现；`Access` 应换成 `group` 的 typed `Grant`/`Policy` 值；`ResolveSelection` 属于 task 回调，应删除。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`allowsChannel` nil/false 失败关闭；`requireChannel` 明确错误；依赖缺失构造即失败（比运行期空指针好）；`FailureFacts` 把“安全拒绝（未发上游）”与重试时长作为显式字段，支撑 uncertain/切线决策——绿地在 attempts 的端口也应保留 typed `FailureClass{SafeRejection, RetryAfter}`。
- 反面 1：`StorePort` 30 方法跨五域，任一子包想测就要 mock 30 个方法；绿地每子包 ≤ 几方法端口，store 实现。
- 反面 2：`RuntimeDependencies` 18 函数字段 + `Access` 3 闭包 + `Store` = god Host；严重违反 G4（≤4 func 字段）与 G3；`reflect` 判 nil 是动态依赖检查，绿地在构造期用 typed 接口 nil 判断即可。
- 反面 3：`Access.ResolveSelection` 用 raw JSON 回调到 task（`bootstrap/foundation_bootstrap.go:35-39`），让 `logicalmodel` 的选路依赖 task application，形成环；绿地删除。
- 反面 4：`FailureFacts` 由外部传入（`deps.FailureFacts(taskErr)`），错误分类不在领域内，路由健康策略依赖外部函数；绿地应由 `task`/provider 提供 typed failure class 给 attempts/routing。
- 反面 5：`CoordinatorPort` 把 Redis 能力暴露为 `Enabled` 布尔（见 `coordinator_adapter.go` 反思）。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。绿地 `capability/logicalmodel/api/deps.go` 只保留 Store/Audit/Now/NewID（现绿地 `api/deps.go:40-45`）；各子包自行声明更窄的两个接口（如 `routing.Source`/`Policy`、`attempts.Store`）；`group` 输出 typed `GroupPolicy/GroupGrant`；失败分类由 `task`/provider 以 typed 值传入；路由目录版本/健康由独立窄端口或 store 承担。
- 要保留的语义：nil/缺失依赖失败关闭；无渠道权限返回稳定 `ModelCatalogMismatch`；`FailureClass` 的 `SafeRejection`/`RetryAfter`；不依赖任何全局 registry。
- 必须改变的做法：禁止 30 方法端口、18 字段依赖袋、`Access` 闭包、`ResolveSelection` 回调和 `reflect` 校验。
- 最小测试点：各子包构造缺任一依赖即报错；无权限 → 稳定错误；`SafeRejection=false` 时 attempt 保持 uncertain；G4 守卫对函数字段数/`New` 签名零 findings。

## 6. 证据
- `backend/internal/logicalmodel/runtime_ports.go:29-83` — `StorePort` 30 方法。
- `backend/internal/logicalmodel/runtime_ports.go:85-116` — CoordinatorPort、Access 闭包、权限失败。
- `backend/internal/logicalmodel/runtime_ports.go:118-182` — FailureFacts、RuntimeDependencies、反射校验。
- `backend/cmd/server/bootstrap/foundation_bootstrap.go:30-44` — `ResolveSelection` 回调 task 的装配。
