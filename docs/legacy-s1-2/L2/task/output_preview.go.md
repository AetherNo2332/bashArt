# `output_preview.go`

> 域：task · 角色：结果媒体预览投影 · 迁移判断：保留并重写 · 代码量：约 213 行

## 1. 角色（承担什么）

从任务结果 JSON 派生统一预览媒体（descriptor/kind/poster）与按输出 ID 取媒体；给列表、任务中心与旧管理端分析用。

## 2. 业务逻辑（可验证的事实）

- ✅ `previewGroups` 仅 `images/image`→image、`video`→video（`output_preview.go:13-15`）。
- ✅ `TaskMediaOutput(raw, outputID)` 按 `assets.DirectTaskOutputs(raw)` 里 `ResourceID==outputID` 精确匹配；`TaskMediaOutputIDs` 顺序列出（`:19-34`）。
- ✅ `MediaPreview` 只对 `Origin==MediaOriginStore` 且有 ResourceID 的返回 `assets.FileURL`（`:37-43`）；summary 选 preview+poster，图片无 poster 用自身（`:45-52`）。
- ✅ 递归：字符串须是 file URL，数组取第一个 descriptor，对象优先 descriptor 字段；`validPreviewDelivery`/mime 收敛（`:59-232`）。

## 3. 连接（谁用它 / 它用什么）

上游：`output.go:120,143-145` 的 `SummaryOf`；下游：`assets`（DirectTaskOutputs / MediaDescriptor / FileURL）、model。跨域边：view 读资源引用。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：预览统一从 asset descriptor（origin/sealed）派生，不直接回显任意 URL；按 outputID 精确取避免顺序漂移。问题：视图投影与 root `output.go` 混放；大量从自由 JSON 猜 key 的兼容分支，说明结果形状未由执行层结构化统一。

## 5. 绿地重写落点（What if rewriting）

归 `capability/task/view/internal/preview.go`；输入应为结构化 `resources`（id/kind/url），不再从任意 result JSON 猜；旧行在 store 读时归一化。最小测试：outputID 精确命中；无 descriptor 不伪造 URL；不返回未密封的外部链接。

## 6. 证据

`backend/internal/task/output_preview.go:13-52,59-117`；调用 `backend/internal/task/output.go:120,143-145`。
