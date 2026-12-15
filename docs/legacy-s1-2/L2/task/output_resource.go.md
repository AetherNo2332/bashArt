# `output_resource.go`

> 域：task · 角色：任务类型→能力/媒体/资源 ID 推断 · 迁移判断：改判修订 · 代码量：约 66 行

## 1. 角色（承担什么）

从任务类型字符串推断 capability/输出媒体类型，并从结果 JSON 找存储资源引用。纯函数。

## 2. 业务逻辑（可验证的事实）

- ✅ `CapabilityFromTaskType`：小写后 contains video/image/audio/text；含 storyboard/agent→text；否则空（`output_resource.go:11-22`）。
- 🛠️ `OutputMediaType`：含 video→video，否则**一律 image**（`:25-30`）。audio/text 被当 image，是错误回退；旧调用方应改为显式 kind。
- ✅ `OutputResource` / `FindOutputResource`：递归查 key `resourceId/storageKey/url/dataUrl/resultUrl/outputUrl`，识别 `resource:` 前缀与 `assets.IDFromFileURL`（`:33-71`）。

## 3. 连接（谁用它 / 它用什么）

上游：`diagnostic.go`、`media_assets.go:64`、`public_task.go`、`output_preview.go`、`application/replay_service.go:76`；下游：`assets`。跨域边：无。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：`CapabilityFromTaskType` 用 `strings.Contains` 猜能力（`agent`→text），任务类型命名没有唯一来源（TSK-03）；`OutputMediaType` 的非视频→图片 fallback 会让音频/文本结果走错路径，也是消费域拿不到结构化 capability 的症状。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/api` 的 `TypeForCapability(capability) string`（实现应在 intake/internal 表，module 只转发）；`view` 直接读表内 `capability` 或 intent，不再猜；删 `OutputMediaType` 的 image fallback，未知显式报错/空。保留“从 result 找存储资源引用”的兼容解析，但绿地主路径应是结构化 `resources[]`。

## 6. 证据

`backend/internal/task/output_resource.go:11-71`；TSK-03 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:102`；`creationplatform-decommission…:149`。
