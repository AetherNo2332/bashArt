# `application/media_assets.go`

> 域：task · 角色：浏览器媒体直传/同步范围/镜像/清理（媒体交付侧） · 迁移判断：改判修订 · 代码量：约 390 行

## 1. 角色（承担什么）

旧 task application 内的媒体交付逻辑：已完成任务的输出媒体访问键、媒体云同步范围与开关（资源/画布/项目三级）、镜像补传/清理、浏览器直传计划。约 390 行，与 assets/媒体同步强耦合。

## 2. 业务逻辑（可验证的事实）

- ✅ `BrowserTaskMediaKey`：outputID 必须 `assets.ValidID` 且非空；任务须 succeeded 且 `TaskMediaOutput(resultJSON, outputID)` 命中；TaskMediaState 非空→410“已清理”；用签名 key 生成 payload（失效→410），返回 `TaskMediaDeliveryKey` base64url（`application/media_assets.go:23-55`）。
- ✅ `userMediaTask`：按 owner scope 的 `TasksForControlOwnerIDs` 必须恰好 1 行（`:61-70`）；`TaskMediaScopes`：优先 canvas 映射取 canvasID+projectID，否则 project 映射（`:83-105`）。
- ✅ 同步规则：`TaskMediaSyncRule` 读取/更新 per-user setting；`taskMediaSyncScopeAllowed`：resource 规则要求 succeeded 且输出命中，project/canvas 规则要求 scopes.Includes；`TaskMediaSyncBatch` 每页 40、只列非 cleaned 的 output IDs、NextCursor=最后 task ID（`:107-181`）。
- ✅ `TaskMediaSyncEnabled`：按 `assets.ResolveMediaSync(resource,canvas,project)` 合并三级设置（`:197-217`）。
- ✅ `MirrorTaskMedia`：仅 succeeded 且输出存在、未 cleaned、同步开启；必须是有效图片；`UploadResourceFileWithReservation`（`:219-258`）；`TaskMediaMirror`：remove=false 只返回 DirectMirror ready 的 descriptor；remove=true 走 `removeTaskMediaMirror`（共享引用检查 + 删除任务 + outbox jobs；`ErrMediaStillReferenced`→400、`UploadInProgress`）（`:260-294,326-353`）。
- ✅ `DirectOutputMediaState`：无 taskID 时按 `TaskForDirectOutput` 反查；返回 descriptor/localOnly（`:300-324`）。
- ✅ `planBrowserTaskMedia`：仅 `browserTaskMediaEligible`（image、canvas_image、无 target/agent/workbench/creationSubmission，metadata.browserMediaV1 且无 workflowStepId，有 canvas 或空项目）；全部 refs 无 DataURL、同步关闭、ingestor.ProviderPlan 有 Direct → 逐项 seal descriptor；否则回退常规下载（`:355-410`）。
- 🛠️ 这些是 assets（媒体交付/同步/清理）域能力，不属于“任务控制面”；PR13 task 范围只保留调度/账务/结果引用。

## 3. 连接（谁用它 / 它用什么）

上游：HTTP 媒体/同步接口、任务成功交付；下游：`assets`（FileURL/DirectTaskOutputs/MediaSync*/Seal/DirectPlan）、`repository`（TaskMediaState/SaveSystemSetting/MediaSyncTasks/DeleteTaskMediaMirror/ResourceStorageReferenceCount）、`repository.Repository` 直接调用、`resourceapi`。跨域边：task → assets、canvas/project 归属、repository。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：task application 包了几乎整个媒体交付域（390 行），并直接调 repository/资源删除；`TaskMediaSyncRule` 把用户设置写入 task 流程；`mediaSyncScopes` 跨 canvas/project 读归属。绿地 `capability/assets` 才拥有 media/resource 生命周期；task 只给 `Resources[]`（resourceId/kind/mime），交付 URL/同步/清理全走 assets api。做得好：确定性 outputID、按 outputID 精确取、cleaned 410、共享引用检查、先建 outbox 再删。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/assets`（媒体同步/镜像/交付）；task `Snapshot.Resources` 只列引用（id/kind/已清理状态可由 assets 标记）；`ResultJSON` 不再作为交付真相。`BrowserTaskMediaKey` 等归 assets 的交付子包。删除 task 对 repository 的直接调用。

## 6. 证据

`backend/internal/task/application/media_assets.go:23-55,83-181,197-258,260-353,355-410`。
