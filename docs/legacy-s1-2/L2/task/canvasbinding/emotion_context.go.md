# `canvasbinding/emotion_context.go`

> 域：task · 角色：表情编辑上下文捕获（画布 image 提交） · 迁移判断：明确退役 · 代码量：约 45 行

## 1. 角色（承担什么）

画布“表情编辑”图像任务的提交上下文捕获：从源节点 metadata 找 resource，校验编辑区/人脸框，返回保存到 CanvasTaskBinding.ResultContextJSON 的 JSON 与额外 reads。

## 2. 业务逻辑（可验证的事实）

- ✅ 仅当 `Mode=="image"` 且 consumer kind 为空或 `node` 才处理（`emotion_context.go:12-15`）。
- ✅ 取 `metadata(node)["emotionEdit"]`；`sourceNodeId` 对应源节点必须存在；源 storageKey 或 content 解析为 resourceId，否则 400；组 `{sourceResourceId, editRegion, faceBox}`；两个 region 必须 `validRegion`（非 NaN/Inf 且宽高>0），否则 400（`:16-40`）。
- ✅ `commands.ValidateReferences(...{sourceResourceId:id})` 并加 `node:<sourceID>` 读集（`:41-47`）。

## 3. 连接（谁用它 / 它用什么）

上游：`canvasbinding/service.go:152-158`；下游：`canvas/commands`（ValidateReferences/Document）、`assets`（ResourceID）。跨域边：canvas binding → 画布命令读集。

## 4. 反思（旧实现的反面教材或可复用内核）

这是画布图像编辑特性（表情区域/人脸框），属于画布消费域与 generation 的图像能力；放在 task 的 canvasbinding 只能说明旧包把消费域逻辑并入了 task。风险：编辑区校验/源节点归属规则与画布权限模型绑在一起，改动画布 prompt 结构就要改 task。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/canvas`（或 generation 的参考图角色能力）；task 不感知 emotionEdit。绿地的参考输入应走 `api.Intent.References`（resourceId/kind/role），由生成域推导参数（GEN-01/02），画布只负责组装。

## 6. 证据

`backend/internal/task/canvasbinding/emotion_context.go:12-47`；调用 `canvasbinding/service.go:152-158`。
