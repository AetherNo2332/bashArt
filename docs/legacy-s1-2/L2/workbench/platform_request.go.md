# `platform_request.go`

> 域：workbench · 角色：旧 creationplatform 请求的参数别名/元数据与槽位注入（平台请求桥） · 迁移判断：改判修订 · 代码量：约 70 行

## 1. 角色（承担什么）

为旧 creationplatform 的 `GenerationRequest` 生成调用提供两段辅助：`PlatformParameters` 把工作台参数别名映射成平台参数；`ApplyMetadataAndSlots(input, projectID, req, resolved)` 在已由平台生成的 task input 上合并 metadata、写 `ecommerceProjectId`、并按资源 ID 给参考素材回填 `slotKey`（`backend/internal/workbench/platform_request.go:9-74`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `PlatformParameters`：`kind` 非 image/video→`BadAuthRequest("工作台类型无效")`；image 只保留 `size/quality/imageResolution/count`；video 别名 `seconds→videoSeconds`、`ratio→size`、`resolution→vquality`、`generateAudio→videoGenerateAudio`、`watermark→videoWatermark`（`:9-32`）。
- ✅ `ApplyMetadataAndSlots`：input 为 nil 直接返回；取/建 `metadata`；把 `resolved.Input["metadata"]` 的所有键覆盖合并进 `metadata`（`:34-49`）；`projectID != ""` 时写 `metadata["ecommerceProjectId"] = projectID`（`:50-52`）；用 `req.References` 的 `ResourceID→SlotKey`（仅非空 slotKey）映射，在 `referenceImages/referenceVideos/referenceAudios` 的条目上按 `resourceId` 回填 `slotKey`（`:53-73`）。
- ✅ 调用方只有 `creationplatform/application/workbench.go`：`workbenchPlatformRequest` 调 `PlatformParameters`（`:93`），`workbenchTaskRequest` 调 `ApplyMetadataAndSlots`（`:74`）；workbench 自身 `ResolveTask` 不调用它们。
- 🛠️ **平台透传核查结论**：`workbench` 包内没有 `PlatformSubmission` 符号、没有 `SubmitResolved`/`Submit` 调用；但旧 workbench 的**唯一提交路径**在 `creationplatform/application/workbench.go:14-48`：它构造 `ResolvedSubmission{Business: cp.BusinessRef{Application:"ecommerce", ProjectID, ObjectType:"workbench_"+kind, ObjectID:toolID}}`（`:38`），以 `workbench:<batchID>:<index>` 或 `workbench:req:<key>` 作幂等 key（`:40-45`），调 `SubmitResolved`（`:46`）→ 落 `PlatformSubmission` 记录。即“平台请求/PlatformSubmission 透传”确实发生，只是写在 creationplatform 的应用层而不是 workbench 包；`platform_request.go` 是这条旧链路的参数/元数据桥。
- 🛠️ `metadata.ecommerceProjectId` 与 `BusinessRef.Application:"ecommerce"` 必须清零（PR13 `distilled/04` §三.1、`greenfield/04` §2.2）；`PlatformParameters` 的别名映射（尤其 `seconds→videoSeconds`、`resolution→vquality`）与参考素材 `slotKey` 回填仍有输入语义价值，但应归新 workbench/task 的输入规范化，不再叫 platform。

## 3. 连接（谁用它 / 它用什么）

- 上游：`creationplatform/application/workbench.go:74,93`（唯一调用方）；`platform_request_test.go`。
- 下游：`kernel`（`BadAuthRequest`/`StringValue`）、`TaskInput`/`TaskResolution`；被 `creationplatform.GenerationRequest.Business`（ecommerce）消费。
- 跨域边：`workbench → creationplatform（GenerationRequest/PlatformSubmission）`——**必须删除的退役边**；绿地 `workbench → task.SubmitForPrincipal`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用点：参数白名单/别名映射与“按资源 ID 把 slotKey 写回原始引用条目”的输入整形规则（需在新契约中重新定义）；`projectID` 为空不写 ecommerce 字段（旧代码的条件保留）。
- 病灶：① `ecommerceProjectId` 与 ecommerce `BusinessRef` 是历史硬编码（还有 `RequireOwnedEcommerceProject` 校验，见 creationplatform/application/workbench_adapter.go:47-56）；② 文件名为 `platform_request` 且函数直接改 map，隐含旧平台契约，绿地没有 platform 也不该有；③ metadata 整体覆盖合并（resolved 覆盖原始）可能丢 `source` 等字段，顺序/来源不透明；④ 参数别名（vquality、videoSeconds）与另一个层 `tasks.go`/`normalizeTaskParameters` 的白名单（`resolution`、`seconds`）并存，映射散落两处，容易漂移。

## 5. 绿地重写落点（What if rewriting）

- 落点：参数别名与 reference `slotKey` 投影归 `modules/workbench/catalog` 或 `modules/workbench` 的请求规范化（与 `api.TaskSubmission` 对齐）；参数最终形状由 `capability/task` + `generation` 的 capability/option 契约决定，workbench 不自造平台响应结构。
- 保留：image 四参数、video 五别名、未知参数拒绝（由 `tasks.go` 负责）、按 `ResourceID` 回填 `slotKey`。
- 必须删除：`ecommerceProjectId`、`ecommerce` Application、`PlatformParameters/ApplyMetadataAndSlots` 命名与整条 creationplatform/PlatformSubmission 链路。
- 最小测试：image/video 参数映射表（含不存在 key 不输出）；`slotKey` 只给非空 slot 的引用回填；合并时 `source/workbenchKind` 等既有 metadata 不被覆盖；ecommerce 字段全仓 grep 为零。

## 6. 证据

- `backend/internal/workbench/platform_request.go:9-32` — 参数映射。
- `backend/internal/workbench/platform_request.go:34-74` — 元数据合并、ecommerceProjectId、slotKey 回填。
- `backend/internal/creationplatform/application/workbench.go:14-48,74,93` — 唯一调用方与平台提交/PlatformSubmission 链。
- `backend/internal/creationplatform/application/workbench.go:38,117-120` — `BusinessRef{Application:"ecommerce"}`。
- `backend/internal/workbench/platform_request_test.go:11-31` — 历史断言（含 ecommerce attribution）。
