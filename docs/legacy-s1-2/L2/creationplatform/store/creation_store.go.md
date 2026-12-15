# `store/creation_store.go`

> 域：creationplatform · 角色：CreationRun/创建画布的 `RunTx`/`RunStore` 持久化实现（含画布命令直调） · 迁移判断：明确退役 · 代码量：约 295 行

## 1. 角色（承担什么）

旧壳 `Application`（CreationRun 会话）的 store 实现：CreationRun/CreationSubmission 的读写与事务（`MutateCreationRun`）、画布项目/文档读取、CreationRun 存储配额校验、画布创建与提交（直接调 `canvas/commands.Service`）、以及“执行提交项”时的任务落库（`CommitCreationTask`）。它同时持有 `*repository.Repository`、`identity`、`platform` 策略与 canvas 命令服务，是 CP 与 canvas 两个域最深的耦合点。

## 2. 业务逻辑（可验证的事实）

- ✅ `CreationStore` 实现 `cpapp.RunStore`（`:64`）；选项 `Repository/Principal/Policy/Canvas(Commands,Comparable)/References`（`:45-51`）。`CanvasCommandFactory` 用 `any` 字段 + 构造期类型断言 `func(*repository.Repository) (*commands.Service,error)` 与 `func(commands.Document) commands.Document` 来隐藏 GORM 类型（`:34-37,70-77`）——类型安全被绕开，错型只在构造期报 `ErrApplicationUnavailable`。
- ✅ `ReferenceService()` 暴露 `cp.NewReferenceService(o.References)`（`:84-91`）。
- ✅ 读方法：`CreationRun(user,id)`/`CreationRunByClientKey(user,key)`/`CreateCreationRun` 经 `Error()` 映射；`CreationRuns(user)`、`CreationSubmissions(user,run)`、`SaveCreationSubmission`、`RevokeCreationSubmissions`、`TaskForUser`、`ResourceForUser`、`AssetsForUserIDs`、`SystemChannel`、`ChannelModelByKey` 直接转发（部分不包 `Error`，`:98-174`）。
- ✅ `MutateCreationRun(user,id,fn)`（`:111-119`）：把 `fn` 包在 `repo.MutateCreationRun` 事务里，并传入**绑定同一事务 repo 的 scoped `CreationStore`**（`RunTx` 接口）；`Error()` 映射事务错误。
- ✅ `ValidateCreationStorage(user, creating, delta)`（`:176-190`）：读 `UserStorageUsage` + `CreationStorageUsage`（该用户 CreationRun 存储字节）→ `Policy.RuntimePolicy()` → `taskmod.ValidateStructuredQuota(usage, "canvas", creating, bytes+delta, policy.Resource)`。即 **CreationRun 的存储记入 `canvas` 配额桶**，增量 = 已有 creation 存储 + 本次 delta。
- ✅ `ValidateCanvasStorage(user, creating, bytes)`（`:192-202`）：同样 `ValidateStructuredQuota(usage,"canvas",creating,bytes,policy.Resource)`，用于新建/提交画布文档字节。
- ✅ `CommitCreationTask(task, order, policy)`（`:204-217`，`RunTx` 方法，被 `legacy_2.executeCreationSubmission` 用）：读 `UserStorageUsage`；`bytes = len(Prompt)+len(InputJSON)+len(Error)`；`taskmod.ValidateTaskQuota(usage, bytes, policy.Resource)`；`order != nil` → `repo.CreateTaskWithCreditReservation(task, order, policy.Task.ActiveTaskLimit)`，否则 `repo.CreateTaskWithActiveLimit(task, policy.Task.ActiveTaskLimit)`。→ CreationRun 路径**另有一套任务落库**（与 `task/application.CommitTask` 的 `createWithinQuota` 并行），因此“同一任务可能走不同提交实现”（decommission R2/R3）。
- ✅ `CreateCreationCanvas`（`:219-237`）：取 `TaskPrincipal(user)`（在 application 层调用），`commandsService.CommitDocumentInTx`：`ClientID:"program:creation"`、`Surface: CanvasChangeSurfaceProgram`、`Actor: CanvasChangeActorBrowser`、`LeaseHolder{Kind: Browser}`、`AllowCreate:true`；`Mutate` 设文档与标题。
- ✅ `SaveCreationCanvas(project, before, after)`（`:239-295`）：
  - 解析 `before/after` 为 `commands.Document`；`TaskPrincipal(project.UserID)`；`CommitDocumentInTx`：`ClientID:"program:bridge"`、`Surface: CanvasChangeSurfaceAgent`、`Actor: CanvasChangeActorAgent`、`ActorKind: ActorKindAgent`、`LeaseHolder{Kind: Agent}`、`ExpectedRevision = project.Revision`、`PreserveHistory:true`、`HistoryReason:"automatic"`；
  - `Mutate` 内：`comparable(doc) != comparable(old)` → `repository.ErrCreationConflict`（并发改过画布）；`comparable(next) == comparable(doc)` → `NoOp`；否则删除 `revision`/`remoteContentHash`、写 `id`/`updatedAt`、`PreserveTitle`（`next.title` 存在则 trim 并更新）、`projectId`；
  - `ErrCanvasRevisionConflict` → `ErrCreationConflict`；成功更新 `project.Title/ProjectID/Revision/UpdatedAt`。
  - `comparable` 在组合根定义为去掉 `updatedAt`/`revision`/`remoteContentHash` 后的文档（`cmd/server/bootstrap/creation_store.go:22-32`）。
- ⚠️ 关键反例：CP 的 store 直接**调用画布命令服务**并按“程序/Agent”身份落画布（`program:creation`、`program:bridge`），且 `SaveCreationCanvas` 把 Agent 身份用于代号 bridge 的同步。这让“创建画布/提交画布”的写核不在 canvas 域里，而是 CP 扮演第三个写方；`ActorKindAgent`/`LeaseHolderAgent` 与实际用户操作不符，审计语义被伪装。
- ⚠️ 并发：`Application` 层用 `sync.Locker` 串行化；`SaveCreationCanvas` 还依赖 `ExpectedRevision` 与 `comparable(old)` 双校验。单进程锁在多实例下无效（`ARCHITECTURE G4` 无全局/进程内可变状态）；真并发一致性只能靠 DB 的 revision CAS + `commands` 写核。
- ⚠️ 存储配额：CreationRun 与画布共享 `"canvas"` 桶；配额校验在锁内、事务外读 usage（`ValidateCreationStorage` 由 `Application` 在 `MutateCreationRun` 回调里调用，能看到事务内数据；但 `ValidateCanvasStorage` 在创建前独立调用）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_store.go:51-60`（`NewCreationStore` 装配，传入 `svc` 作为 `Principal`/`Policy`、`creationCanvas` 作为 `CanvasAccess`、`strictCanvasCommands`）；`Application` 的 `RunStore`/`RunTx`（`application_contract.go`）全部方法。
- 下游：`repository`（`CreationRun*`、`CreationSubmission*`、`CanvasProject*`、`CanvasDocumentJSON`、`CreationPriceSignature`、`TaskForUser`、`ResourceForUser`、`AssetsForUserIDs`、`SystemChannel`、`ChannelModelByKey`、`UserStorageUsage`、`CreationStorageUsage`、`CreateTaskWithCreditReservation`、`CreateTaskWithActiveLimit`、`MutateCreationRun`）；`canvas/commands`（`Service.CommitDocumentInTx`、`DocumentCommitRequest`、`DocumentCommitMutation`、`ActorKindAgent`）；`identity.Principal`；`platform.RuntimePolicySetting`；`taskmod.ValidateStructuredQuota/ValidateTaskQuota`；`model`。
- 跨域边：`creationplatform → canvas/commands`（写画布）、`→ repository`（10+ 域表）、`→ task`（配额校验/任务落库）、`→ identity`（principal）、`→ platform`（策略）。绿地：不建 CreationRun → 本文件不迁；若未来仍需该能力，落 `canvas`（`commands.Write.Apply`）与 `task`（提交/配额），`store` 只做自有表 SQL（G6/所有权）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 删除测试：删掉这个文件，CreationRun 的持久化/配额/画布提交能力会消失——但按圣经这些能力应由 Canvas 2.0 与 task 重新拥有；**因为绿地不建 CreationRun，文件整体退役**。decommission §9.2 曾裁 `store/creation_store.go → repository/creationstore`，**该落点已被后来的 `docs/README §三` 改判**：不建 `/api/creation-runs`，由 Canvas 2.0 + Agent SDK 2.0 + `modules/critique` 取代，故本文件不迁。
- 反例清单：① 一个 store 跨 10+ 张表与 5 个域；② 直接调 canvas 写核并伪装 Actor；③ `any` 字段 + 运行期断言绕类型；④ `RunStore` 22 方法（`RunTx` 17 + 5）巨型接口；⑤ `sync.Locker` 单机锁；⑥ 两套任务落库（本文件 `CommitCreationTask` vs task `createWithinQuota`）；⑦ 配额校验散落 `ValidateCreationStorage`/`ValidateCanvasStorage`/`CommitCreationTask` 三处。
- 可复用语义：`comparable` 忽略 `updatedAt/revision/remoteContentHash` 的“无操作判定”；`NoOp` 不写历史；`ExpectedRevision` 冲突映射；文档 `title/projectId` 更新；配额按差量增量校验。这些是 Canvas 2.0 写核（字段级 LWW、revision CAS、`NoOp`）的历史前身，可作为回归用例参考。

## 5. 绿地重写落点（What if rewriting）

- 落点：**驳回/退役**（不迁 `repository/creationstore`，依 `PR13 docs/README.md §三`）。画布创建/提交能力归 Canvas 2.0 的写核（`canvas` 域的命令/字段级 LWW），任务落库归 `capability/task/intake`，配额归 `capability/assets`/`task` 的准入，画布访问/快照归 `canvas`。
- 必须改变：不建 CreationRun 表/路由；不把 canvas 写核塞进 CP store；无 `sync.Locker`、无 `program:bridge` 伪装 Actor；无两套任务 commit。
- 若需要保留的“规则内核”：`comparable` 忽略字段集、`NoOp` 语义、`ExpectedRevision` CAS、按 owner 的配额差量——交 canvas/task 各自实现（Canvas 2.0 已有结构/引用 CAS + 字段级 LWW，需确认是否覆盖）。
- 最小测试（若 canvas 需要）：修改 `updatedAt` 不算变更；同一文档提交为 NoOp；并发 revision 冲突返回冲突；存储配额为 0 时新建拒绝。

## 6. 证据

- `backend/internal/creationplatform/store/creation_store.go:20-82` — 构造与 `any` 断言、端口。
- `backend/internal/creationplatform/store/creation_store.go:111-119` — 事务内 scoped store。
- `backend/internal/creationplatform/store/creation_store.go:176-217` — 配额校验与两套任务落库。
- `backend/internal/creationplatform/store/creation_store.go:219-295` — 画布创建/提交与 `program:*` 身份。
- `backend/cmd/server/bootstrap/creation_store.go:22-32,46-68` — `comparable` 与装配。
- 圣经：`PR13 docs/README.md §三`（不建 `/api/creation-runs`）；`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §9（原裁决，已被改判）。
