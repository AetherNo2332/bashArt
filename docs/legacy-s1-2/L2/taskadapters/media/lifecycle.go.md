# `media/lifecycle.go`

> 域：taskadapters · 角色：媒体生命周期端口→taskapp.Runtime 的惰性解析适配 · 迁移判断：收敛合并 · 代码量：约 46 行

## 1. 角色（承担什么）

`Lifecycle` 实现 `taskapp.MediaLifecyclePort` 三个方法，把媒体完成保存、结果持久化失败处理、成功结算分别转发到单一 `taskapp.Runtime`（`backend/internal/taskadapters/media/lifecycle.go:13-53`）。用 `Runtime func() *taskapp.Runtime` 延迟解析，使媒体运行时能在 task core 发布前装配。

## 2. 业务逻辑（可验证的事实）

- ✅ `Runtime` 为 nil 或返回 nil→`taskapp.ErrMediaUnavailable`（`:20-29`）。
- ✅ `SaveMediaCompletion(t, raw)` → `r.SaveTaskCompletionWithinStorageQuota(t, raw, nil, false)`：`ops=nil`、`hasOps=false`，即在存储配额内保存完成结果，不写 canvas ops（`:31-37`）。
- ✅ `ResultPersistenceFailure(t, cause)` → `r.HandleResultPersistenceFailure(t, cause)`，丢弃返回的 bool（是否可重试），只返回 error（`:39-46`）。
- ✅ `MediaSuccess(t, settle)` → `r.HandleSuccessWithSettlement(t, settle)`：成功与结算在同一处理中串联，`settle` 由调用方传（退款重入时可能是 no-op/恢复结算）（`:48-53`）。
- ✅ 注释约定 `Runtime` 必须始终解析到同一个 task runtime 实例（`:13-15`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：媒体运行时经 `MediaLifecyclePort` 调用（`taskapp` 的 `MediaRuntime`）；`cmd/server/bootstrap/task_media_lifecycle.go:4` 装配。
- 下游：`taskapp.Runtime` 的三个方法（`SaveTaskCompletionWithinStorageQuota`、`HandleResultPersistenceFailure`、`HandleSuccessWithSettlement`）。
- 跨域边：`task media runtime → task application runtime`（同域内回环，经端口解耦）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把“媒体生命周期”与任务应用运行时解耦的端口化思路，以及所有路径对 nil 运行时 fail-closed。
- 病灶：`Runtime func() *taskapp.Runtime` 是典型的后置注入/晚绑定（为绕开初始化顺序），G4 禁止；`ResultPersistenceFailure` 丢弃 bool 结果可能丢失重试语义；`SaveMediaCompletion` 固定 `ops=nil,hasOps=false`，隐含“媒体完成不写 canvas ops”的业务假设，若调用方有 ops 会被吞。
- 与 `terminal` 的 `Replay func()`, `Media func()` 是同一类后置解析债，绿地应改为构造期直接注入端口。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task` 的 media 子域直接依赖 task 的 application 端口（同域依赖无需 adapter）；`assembly` 构造顺序按依赖一次性装配。
- 保留：三阶段（保存完成/持久化失败/成功结算）语义、存储配额内保存、settle 回调的幂等重入、nil fail-closed。
- 改变：删除函数式 resolver；`ResultPersistenceFailure` 的 retryable/bool 语义显式返回或由 task 内部处理；`SaveMediaCompletion` 的 ops 参数按真实调用方需求暴露（不要隐式固定）。
- 最小测试：nil 运行时三方法都拒绝；保存完成走配额路径；成功路径 settle 只执行一次；结算失败不重复扣费（由 task 计费矩阵保证）。

## 6. 证据

- `backend/internal/taskadapters/media/lifecycle.go:16-53` — 全文。
- `backend/internal/task/application/media_contracts.go:73-77` — `MediaLifecyclePort`。
- `backend/cmd/server/bootstrap/task_media_lifecycle.go:4` — 装配引用。
