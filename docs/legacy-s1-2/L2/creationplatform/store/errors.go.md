# `store/errors.go`

> 域：creationplatform · 角色：GORM/仓储错误 → CP 哨兵的适配映射 · 迁移判断：仅作反例 · 代码量：约 38 行

## 1. 角色（承担什么）

把持久层（`gorm.ErrRecordNotFound`、`repository.ErrCreationConflict/ErrInsufficientCredits/ErrActiveTaskLimit/ErrLogicalModelUnavailable/ErrBillingChargeLimit`）映射为 CP 应用的 `Err*` 哨兵，且用 `repositoryError` 包装保留原 cause，支持 `errors.Is` 双向判断。

## 2. 业务逻辑（可验证的事实）

- ✅ `repositoryError{cause, semantic}`：`Error()` 返回 cause 文本；`Unwrap()` 返回 cause；`Is(target)` 为真当 `target == semantic` 或 `errors.Is(cause,target)`（`store/errors.go:11-17`）。因此调用方既能 `errors.Is(err, cpapp.ErrCreationConflict)`，也能 `errors.Is(err, repository.ErrCreationConflict)`。
- ✅ 映射表 6 条（`:25-32`）：`gorm.ErrRecordNotFound→ErrRunNotFound`；`repository.ErrCreationConflict→ErrCreationConflict`；`ErrInsufficientCredits`；`ErrActiveTaskLimit`；`ErrLogicalModelUnavailable`；`ErrBillingChargeLimit`。未命中则原样返回。
- ✅ 被 `CreationStore` 的多数方法使用（`creation_store.go:93-109,121-140,204-236`）；注意 `CreateCreationRun` 等直接 `Error(...)`，而 `CreationSubmissions`/`SaveCreationSubmission`/`RevokeCreationSubmissions`/`TaskForUser` 等部分方法**并未包 `Error`**（`creation_store.go:126-136,156-158`），错误语义不一致。
- ❓ 第三层错误词表：gorm/repository → CPApp 哨兵 → kernel.AppError/CP Error（`application_legacy_1.go:62-79`、`generation_errors.go:10-36`）。旧壳里同一个“积分不足”要走 3 次映射；绿地应只有一层 `errclass`/`Err*`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`store/creation_store.go`、`store/generation.go`（`:33`）。
- 下游：`repository`、`gorm`、`creationplatform/application` 哨兵。
- 跨域边：`creationplatform/store → repository`（旧仓储层）；绿地 store 归各 capability，错误由 `foundation/errclass` + 各域 `api/errors.go` 表达，`store` 不做语义转译给另一个域。

## 4. 反思（旧实现的反面教材或可复用内核）

- 核心反例：一个将被删除的域包制造了一套自己的领域错误哨兵，再为旧仓储错误做映射；于是同一业务失败在 repository、CPApp、kernel/CP 三层有三个名字，`errors.Is` 链越来越长。
- 可取之处：`repositoryError.Is` 同时识别语义与 cause 的做法，说明作者意识到“调用方需要按语义判断、日志需要原 cause”；新仓 `fmt.Errorf("%w: ...", ErrX)` 即可达到且不需要自定义包装类型。
- 位置反例：把错误映射放在 `store`（持久化适配）里，业务层拿到的是已被改名的错误；绿地的语义错误由领域层/端口契约定义，store 只返回自己的基础设施错误。

## 5. 绿地重写落点（What if rewriting）

- 落点：删除；由 `capability/*/api/errors.go` 定义 `Err*`，store 用 `fmt.Errorf("%w: ...", api.ErrX)` 包装或让错误经 `foundation/errclass`；surface 统一映射 HTTP。
- 保留：调用方可用 `errors.Is` 区分“冲突/积分不足/并发上限/模型不可用/费用上限”；原始 cause 不丢。
- 最小测试：`errors.Is(err, ErrInsufficientCredits)` 在 DB 错误路径成立；日志保留 cause 文本；未知错误不被误判成业务错误。

## 6. 证据

- `backend/internal/creationplatform/store/errors.go:11-37` — 包装类型与映射表。
- `backend/internal/creationplatform/store/creation_store.go:93-109,121-140` — 使用点与漏用点。
- `backend/internal/creationplatform/application/generation_errors.go:10-50` — 第二层映射（`kernel.ModelError`/`kernel.AppError`/仓储哨兵 → CP Error）。
