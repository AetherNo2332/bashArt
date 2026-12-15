# `taskcompletion/store.go`

> 域：taskadapters · 角色：task application 完成回调→单事务的 TaskStore 包装（泛型 T 避免 repository import） · 迁移判断：收敛合并 · 代码量：约 110 行

## 1. 角色（承担什么）

`Store[T]` 嵌入 `taskapp.TaskStore`，把 `SaveCompletion` 的 completion hook 适配成在调用方事务 `T` 内依次执行资源写入、项目写入、媒体恢复注册的 `completionTx[T]`。它自己不做业务写库，只把组合根回调绑定进同一事务（`backend/internal/taskadapters/taskcompletion/store.go:1-6,40-48`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `Store[T]` 实现 `taskapp.TaskStore`；`New` 要求底层 store 也实现 `Writer[T]`（`SaveTaskCompletion(*Task, TaskStatus, []Result, func(T) error) error`）；否则或 `ResourceWriter/ProjectWriter/RegisterMedia` 任一为 nil→返回只嵌 `TaskStore` 的 `Store`，其 `SaveCompletion` 永远 `ErrUnavailable`（fail-closed，不退回根 repo）（`:50-58,91-96`）。
- ✅ `New` 的 save hook：task nil→`ErrUnavailable`；`register` 非 nil 时构造 `hook(tx T)`：先 `ResourceWriter(tx)`，再 `ProjectWriter(tx)`（返回 nil→`errProjectWriterUnavailable`）；仅当 `t.MediaRecoveryJSON != ""` 才要求 `Media` 非 nil 并解析出 `*taskapp.MediaRuntime`（纯视觉完成不需要 media checkpoint owner）；然后 `register(completionTx{repo:tx, projects, media, register})`（`:59-88`）。
- ✅ `SaveCompletion`：未成功装配（save nil）→`ErrUnavailable`；否则调用底层 writer 的 `SaveTaskCompletion`（`:91-96`）。
- ✅ `completionTx.FinalizeProjectImage` 委托 `projects`；`RegisterRecoveredOutputs` 需 projects/media/register 全非 nil，先 `projects.RegisterTaskOutput(value)` 再 `register(repo, media, value)`；否则 `ErrUnavailable`（`:101-123`）。
- 语义：完成落库+资源/项目登记+媒体恢复注册在**一个 scoped 事务**内；失败整事务回滚；无 root repository 回退。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_store.go:10,31`（`taskcompletion.New` 包装 task store，注入 ResourceWriter/ProjectWriter/Media/RegisterMedia 回调）；`taskapp.TaskStore`/`SaveTaskCompletion` 的调用方（task application 完成路径）。
- 下游：`taskapp` 类型（`TaskStore/CompletionTxPort/MediaRuntime/ErrUnavailable/ErrMediaUnavailable`）、`model.Task/Result`、`repository` 提供的泛型 `Writer[T]` 实现与资源/项目写回调。
- 跨域边：`task completion → taskcompletion.Store → assets(资源写入)/project/project 资源(登记)/media recovery`；这几个写动作被压在同一事务。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：完成事务内统一登记资源/项目/恢复媒体；缺依赖不降级、不退回根 repo；纯视觉完成不强制 media runtime；部分成功不可能（同事务）。
- 病灶：① 用泛型 `T` + 多个闭包来规避 `taskadapters` 不能 import `repository` 的约束，依赖关系（资源写、项目写、媒体注册、media runtime）不可见，类型安全弱；② `completionTx` 仍是带 `repo T` 的中间层，事务令牌可被任意传递；③ 依赖 `taskapp.TaskStore` 具体接口 + 嵌入，升级时整包要跟；④ 结果持久化 stash/媒体 checkpoint 逻辑跨出 `task` 控制面，归属混杂。
- G4 视角：泛型回调袋并不比函数依赖袋更守纪律；绿地把“完成事务内要做什么”定义成 task 的显式窄端口由 assembly 注入，store 自己持有 SQL。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/store`（完成落库/SQL）与 `capability/task` 的 completion 子域端口；`assembly` 注入 assets/项目/媒体回调。**不保留** `taskadapters/taskcompletion` 包。
- 保留：完成保存 + 资源登记 + 项目收尾 + 恢复媒体登记的单事务原子性；`MediaRecoveryJSON` 空时不需 media；任何依赖缺失 fail-closed。
- 改变：用显式窄接口（如 ≤4 个方法：`CompleteResources(tx)`、`FinalizeProject(tx, task, raw)`、`RegisterRecovered(tx, task)`）替代泛型 T + 闭包袋；事务令牌只能由 task store 内部签发，禁止跨域透传任意 `T`；W1 若相关登记能力尚未接，直接不暴露该路径（返回明确未实现错误）。
- 最小测试：缺任一依赖→SaveCompletion 返回 ErrUnavailable；普通视觉完成无需 media；媒体恢复完成必须解析 media；`ProjectWriter` 返回 nil→错误；资源写失败→不执行后续/不回滚部分（真实 SQLite 事务回滚）；注册失败整体回滚；同 task 重放不重复登记。

## 6. 证据

- `backend/internal/taskadapters/taskcompletion/store.go:26-31,50-58` — 选项与装配降级。
- `backend/internal/taskadapters/taskcompletion/store.go:59-96` — save hook 与 SaveCompletion。
- `backend/internal/taskadapters/taskcompletion/store.go:101-123` — completionTx。
- `backend/cmd/server/bootstrap/task_store.go:10,31` — 装配。
