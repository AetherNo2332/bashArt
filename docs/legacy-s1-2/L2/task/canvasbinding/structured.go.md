# `canvasbinding/structured.go`

> 域：task · 角色：画布结构化消费者校验与 pending 标记 · 迁移判断：明确退役 · 代码量：约 87 行

## 1. 角色（承担什么）

画布结构化生成（批量表、分镜表）的消费者校验：node / batch / storyboard / batch_document / storyboard_document 五类与节点类型、模式、行、输出字段的匹配；把 pending 状态写回节点/行 metadata。

## 2. 业务逻辑（可验证的事实）

- ✅ `batch_document`：节点 type=text、Task.Mode=text、Operation=list_analysis，否则 400（`structured.go:10-15`）。
- ✅ `storyboard_document`：节点 type=script、Mode=text、Operation=storyboard（`:16-21`）。
- ✅ kind 空或 node：节点 type 必须等于 Task.Mode（`:22-27`）；其他非法 kind 400（`:28-30`）。
- ✅ batch：需 RowID；节点 type=batch-table 且有 `metadata.batchTable`；行存在、Mode=image、必须有 OutputNodeID 且 `row.outputNodeId` 相等（`:31-46`）。
- ✅ storyboard：节点 type=script 且有 `metadata.storyboard`；字段白名单：image→`imageNodeId`，video→`videoNodeId`，text→`dialogue|videoMotionPrompt|imageGenerationPrompt`；行存在；非 text 必须 OutputNodeID 且 `row[field]==OutputNodeID`（`:47-63`）。
- ✅ `consumerRow` 取 metadata 的 batchTable/storyboard 对应行；`setPending`：batch/storyboard 写行 `taskId/status=loading/taskStatus`；否则节点 metadata 写 `taskId/taskStatus/taskProgress=5/status=loading/prompt` 并删 `errorDetails`（`:66-89`）。

## 3. 连接（谁用它 / 它用什么）

上游：`canvasbinding/service.go:101-114,283-296`；下游：`canvas/commands`（BadAuthRequest）、model。跨域边：canvas binding → canvas 文档/消费模型。

## 4. 反思（旧实现的反面教材或可复用内核）

这些是画布文档 schema 与消费语义（batchTable/storyboard 行、字段名哪类结果写到哪），强属 canvas 域；放在 task canvasbinding 使 task 需要理解画布行结构与字段。绿地在 canvas 提交前校验；写回由 `ResultSink`（canvas 实现）按自己的 schema 更新行状态，task 不写画布文档。

## 5. 绿地重写落点（What if rewriting）

迁 `capability/canvas`（结构化生成子域）；task 通过 `api.Intent` 接 Mode/Operation/References，不校验画布行。`setPending` 的 pending 标记归 canvas 提交/写回；task 只返回 TaskID/状态。

## 6. 证据

`backend/internal/task/canvasbinding/structured.go:8-89`；调用 `canvasbinding/service.go:101-114,281-296`。
