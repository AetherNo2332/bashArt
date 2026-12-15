# `public_task.go`

> 域：task · 角色：任务对外脱敏投影 · 迁移判断：保留并重写 · 代码量：约 268 行

## 1. 角色（承担什么）

把持久 task 收成普通用户可返回的 `model.Task`：清内部路由字段、隐藏 provider 配置、错误转用户文案、input 只留恢复归属所需非敏感字段。

## 2. 业务逻辑（可验证的事实）

- ✅ `PublicTask`：补 `ClientOperationID`、`CanRecoverMedia`、`Diagnostic`；`InputJSON=PublicTaskInputJSON`；`ResultJSON=publicTaskMediaJSON`；非空 Error 转 `UserFacingError`；`ProviderCancelError` 脱敏；清 `LogicalModelRevisionID/RouteID/ChannelModelID`（`public_task.go:14-31`）。
- ✅ `PublicTaskInputJSON` 白名单：`mode, metadata, workflowStepId, domainProjectId, assetVersionId, resourceId, mediaType, role`；含 workbench 时附加 `publicWorkbenchInput`（`:34-57`）。
- ✅ workbench：仅 source=workbench 且 kind image/video；parameters 白名单（image: size/quality/imageResolution/count(1..20)；video: seconds(1..3600)/ratio/resolution/generateAudio/watermark）；工具/预设 ID；references 上限 20，只留 resourceId/kind/role/slotKey(安全字符≤64)；batch 校验 `workbench.ValidTaskBatch`（`:59-281`）。
- ❓ `publicWorkbenchParameters` 对 image `count` 用 1..20、video seconds 1..3600；是否与 workbench 工具约束一致需核对（旧注释只说沿用）。
- 🛠️ `ClientContextOf` 相关短剧字段不在本文件；workbench 批次校验直接依赖消费域函数，绿地应把消费域参数 schema 留在消费域。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go:185`、`application/lifecycle.go`、`cancel.go`（经 publicTask）；下游：`model`、`workbench.ValidTaskBatch`、`public_media.go`、`user_errors.go`、`diagnostic.go`。跨域边：task → workbench（应删）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：对外投影默认“少给”，内部路由/渠道模型/供应商字段清空，错误重写为用户文案，input 只留恢复归属必需字段——privacy 边界完整。问题：task 既要懂 workbench 参数/引用/批次，又要懂短剧字段，成为所有消费域协议的交汇点；白名单与各域校验规则容易漂移（TSK-03 同类）。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/view/internal`：`PublicTask` 保留（语义等价于 `Snapshot` 的对外视图），消费域专属参数由消费域在读取结果时自行投影；task 只保证 resource/status/billing/错误安全。删除 workbench import；`workbenchKind` 等仍可存 task 列但不解释。最小测试：渠道字段被清、input 中密钥被清、错误 URL 被脱敏。

## 6. 证据

`backend/internal/task/public_task.go:14-57,59-281`；调用 `application/creation.go:185`、`application/lifecycle.go:43,65,81`。
