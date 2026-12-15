# `media/billing.go`

> 域：taskadapters · 角色：媒体结算的 BillingHost→taskapp.MediaBillingPort 适配 · 迁移判断：收敛合并 · 代码量：约 60 行

## 1. 角色（承担什么）

把 `*taskruntime.BillingCoordinator`（旧具体协调器）适配为 media 运行时要求的 `taskapp.MediaBillingPort`；并做错误语义翻译：`taskruntime.ErrBillingReview` → `taskapp.ErrMediaBillingReview`，同时保留原错误链（`backend/internal/taskadapters/media/billing.go:11-32`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `BillingHost` 五个方法：`CheckRetryEligibility`、`BillingOrder`、`RestoreRefundedBilling`、`SettleBilling`、`MarkBillingUncertain`（`:13-19`）——对应媒体恢复/结算中的重试资格、查单、恢复已退款账单、结算、标不确定。
- ✅ `NewBilling`：host 为 nil→`taskapp.ErrMediaUnavailable`（不降级结算）；返回 `taskapp.MediaBillingPort`（`:26-32`）。
- ✅ `CheckRetryEligibility`：若下层返回 `taskruntime.ErrBillingReview`，用 `wrapError` 包成同时满足 `errors.Is(err, taskapp.ErrMediaBillingReview)` 且 `Unwrap()` 仍到原 `ErrBillingReview` 的错误；其它错误原样返回（`:34-41`）。
- ✅ `wrapError`/`errorTarget`：`Error()` 返回 cause 文本；`Unwrap()` 返回 cause；`Is(target)` 对目标 sentinel 返回 true；nil 错误不包装（`:55-70`）。
- ✅ 其余方法（BillingOrder/RestoreRefundedBilling/SettleBilling/MarkBillingUncertain）纯透传（`:42-53`）。
- 与 PR13 失败矩阵的关联：已退款任务媒体恢复不得自动二次扣费，须管理员显式 `charge`/`waive`；`ErrMediaBillingReview` 是“需人工复核”的哨兵（PR13 `distilled/02` §二.5）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_media_runtime.go:17` 装配 media 运行时依赖；`taskapp.MediaRuntime` 通过 `MediaBillingPort` 调它。
- 下游：`taskruntime.BillingCoordinator`（`BillingHost` 实际实现）、`taskapp` 错误常量、`model.BillingOrder`。
- 跨域边：`task media recovery → billing 端口`（`billing` 能力/协调器；旧实现经 runtime 协调器）；媒资结算不归本适配器所有。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（正面）：双 sentinel 包装既让上层用 media 语义判断，又保留下层错误身份，比直接吞错/替换错误好；nil host 构造即失败。
- 病灶：适配器直接依赖旧 `*taskruntime.BillingCoordinator` 具体类型（仅靠 `BillingHost` 形状解耦），没有注入窄接口；与 task 应用层自己的 billing 端口重复了一层镜像；`CheckRetryEligibility` 等只是透传，适配价值主要在错误映射。
- 若绿地 task 媒体结算端口直接采用统一错误分类，可消除整层“双 sentinel 翻译”。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task` 的 media 结算端口（或 `capability/billing` 的查询接口由 `assembly` 注入 task）；不保留 `taskadapters/media` 包。
- 保留：`ErrBillingReview` 类语义→调用方可区分“需人工复核”；所有重试/结算/恢复/uncertain 操作幂等；nil 端口 fail-closed。
- 改变：由 `billing/api` 提供窄端口（BillingOrder 查询、Settle/Cap/Refund 按 task 的 order 引用），错误分类用 `task/api` 或统一 errclass，不再借道 `taskruntime` 具体协调器；W1 不开放媒体恢复，但端口形态可先定。
- 最小测试：review 错误同时可被 media 与底层 sentinel 识别；nil host 拒绝；四操作透传且错误不吞；`MarkBillingUncertain` 不退款。

## 6. 证据

- `backend/internal/taskadapters/media/billing.go:13-53` — 接口、构造与五方法。
- `backend/internal/taskadapters/media/billing.go:55-70` — 双重 sentinel 错误包装。
- `backend/internal/task/application/media_contracts.go:66-72` — 被适配端口。
- `backend/cmd/server/bootstrap/task_media_runtime.go:17` — 装配。
