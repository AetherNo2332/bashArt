# `application/contract_aliases.go`

> 域：creationplatform · 角色：根包符号别名放大器（36 个别名） · 迁移判断：仅作反例 · 代码量：约 52 行

## 1. 角色（承担什么）

把根包 `creationplatform` 的类型/常量/函数再导出成 `application` 包的别名，让应用层与调用方无需同时 import 两个包。它不实现任何业务，是旧壳“扁平化导出”的典型产物。

## 2. 业务逻辑（可验证的事实）

- 无独立业务规则；全部是别名（`contract_aliases.go:5-52`）：
  - 类型别名 13 个：`ContractService = cp.Service`、`BusinessRef`、`Caller`、`Capability`、`Error`、`ErrorCode`、`GenerationGateway`、`GenerationRequest`、`ModelCatalog`、`PricingFacts`、`Quote`、`ReferenceService`、`SubmitReceipt`；
  - 变量/函数别名 10 个：`AsError`、`BuildQuote`、`DeriveOperation`、`NewError`、`NormalizeApplication`、`QuoteHash`、`NewReferenceService`、`ErrReferenceNotFound`、`TaskType`、`WithinCostLimit`；
  - 常量 13 个：`CapabilityVideo`、`CodeActionNotAllowed/ActiveTaskLimit/CostLimitExceeded/Forbidden/InsufficientCredits/InvalidRequest/ModelNotSupported/ModelUnavailable/NotFound/QuoteExpired/Unauthorized/Unavailable`。
- 合计 **36 个根包别名**（decommission §1.4 原话：“`contract_aliases.go` 单文件 36 个根包别名，是别名放大源”）。
- 其中 `var AsError = cp.AsError`、`var BuildQuote = cp.BuildQuote` 等是包级可变变量（而非 `func` 包装或 `const`），理论上可被重新赋值（虽未这么做）——绿地 G4 禁包级可变状态。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application` 包内其它文件（`generation_runtime_rules.go`、`creation_store.go` 等）直接使用这些短名；部分外部消费方（`canvas/application`、`handler`）习惯 import `cpapp` 拿别名；=`canvas/application/storyboard.go` 等用 `cpapp.CreationConflict` 是 `application_legacy_1.go` 的函数，不是别名。
- 下游：根包 `creationplatform`。
- 跨域边：别名不产生新业务边，但**放大了“谁都能从 cpapp 拿到根合同”的可达面**；拆除时别名一起消失，调用方必须改引 `task/api`/`generation/api`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 典型反例：为了少写一个 import，把 36 个符号复制一遍；结果 `application` 同时暴露根合同与自己的应用 API，消费方无法从 import 判断自己到底依赖哪一层。旧架构守卫（`architecture/composition_guard.go:28` 还登记了 `internal/creationplatform.NewError` 等）不得不为这些别名兜底。
- 和 decommission 的判断一致：别名随 CP 删除，不迁移。
- 可取：无。绿地的 `facade.go` 只允许“类型别名 + 常量，零分支、零命名结构体字段”（ARCHITECTURE 骨架），且只对**本包**稳定的 api 导出，不做跨包符号转发。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。各域只导出自己的 `api`：`capability/task/api`、`capability/generation/api`、`capability/billing/api`。
- 保留：无；调用方直接从对应域 `api` 导入具体类型（跨域只准 `→ 对方/api`，G2）。
- 最小测试：arch guard 的 G1/G2（无跨包别名、无根包 import）；`go vet`/导出面检查。

## 6. 证据

- `backend/internal/creationplatform/application/contract_aliases.go:5-52` — 36 个别名。
- `PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §1.4 — “36 个根包别名，是别名放大源”。
- `backend/internal/architecture/composition_guard.go:28` — 旧守卫对 `internal/creationplatform.NewError` 的登记（别名/符号被守卫引用）。
