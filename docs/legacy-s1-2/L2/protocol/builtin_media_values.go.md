# `protocol/builtin_media_values.go`

> 域：protocol · 角色：内置适配器共用的媒体/数据 URL 小工具 · 迁移判断：收敛合并 · 代码量：约 56 行

## 1. 角色（承担什么）

四个无状态辅助函数：`mediaValues` 把媒体引用压成 URL/dataURL 字符串数组（丢空）；`mediaFromArray` 从上游数组回收 `MediaReference`；`dataMIME`/`dataPayload` 拆 data URL。供 `builtin.go`/`builtin_agnes.go` 及解析器共用。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`mediaValues` 保留 `mediaValue` 非空项（URL 优先于 DataURL，见 `builtin.go:766`）（`builtin_media_values.go:7-15`）。
- ✅ 沿用：`mediaFromArray`：字符串元素→`{URL, Kind}`；map 元素在 image 能力下先看 `b64_json`/`data`，无 `data:` 前缀时补 `data:image/png;base64,`；再取 `url/image_url/video_url/audio_url`（`builtin_media_values.go:17-42`）。
- ✅ 沿用：`dataMIME(value)`：形如 `data:<mime>;...` 时取分号前 MIME，否则 `application/octet-stream`；`dataPayload(value)`：data URL 取逗号后原文，否则原样返回（`builtin_media_values.go:44-56`）。
- ❓ `dataMIME`/`dataPayload` 对非 data URL 的普通 URL 返回 `application/octet-stream` + 原 URL；`gemini-veo` 直接用它们拼 `inlineData`（`builtin.go:367`），因此若上游给 URL 而非 data URL，会发出“把 URL 当 base64”的 body。旧适配器只在 data URL 前置水合下正确；这是隐含前置条件，未见显式校验。

## 3. 连接（谁用它 / 它用什么）

- 上游：`builtin.go`（`mediaValues`、`mediaFromArray`、`dataMIME`/`dataPayload`）、`builtin_agnes.go`（`mediaValues`）、`builtin.go:367` 等。
- 下游：只 import `strings`。
- 跨域边：无独立跨域契约；随内置适配器迁 `capability/provider/{video,image,audio}` 后作为 provider 内部 helper。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：空引用过滤、`b64_json` 补 data URL 的兼容、URL 优先的取法。
- 不足：文件在 `protocol` 而非“媒体输入归一”子域；与 `request_values.go` 的 `MediaReference` 归一、`manifest_adapter.go` 的 `mediaReferencesFromManifestValue` 有重复（三处都在做“从数组/对象提取 URL 或 b64”）。绿地把媒体提取归 `capability/provider` 共用 helper 或 `generation/reference`，只留一套。
- 危险默认：`dataMIME` 对非法输入返回 octet-stream 而非报错；调用方若不做校验会把错误体发给上游。绿地应在 `dataMIME` 返回 `(string, bool)` 或先 `manifestSplitDataURL`/类型校验。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/<axis>/internal`（共用媒体 helper，例如 `provider/media` 内部包）；或 `foundation` 级纯工具若 ≥2 域需要。
- 保留：URL 优先、空丢弃、`b64_json` 补 data URL、MIME/载荷拆分语义。
- 改变：拆分函数返回错误；去掉对普通 URL 的静默 octet-stream；与 `manifest_adapter`/`request_values` 的媒体提取合并为一套；避免 `Kind` 字符串魔法值（用 `api.Capability` 常量）。
- 最小测试点：`data:image/png;base64,AA` 拆分；非 data URL 的显式失败/分支；`b64_json` 补前缀；空项过滤；`mediaFromArray` 各字段优先级。

## 6. 证据

- `backend/internal/protocol/builtin_media_values.go:7-42` — 媒体数组转换。
- `backend/internal/protocol/builtin_media_values.go:44-56` — data URL 拆分。
- `backend/internal/protocol/builtin.go:766` — `mediaValue` URL 优先。
- `backend/internal/protocol/builtin.go:367` — Gemini Veo 直接使用 `dataMIME`/`dataPayload`。
- `backend/internal/protocol/manifest_adapter.go:455-491` — 另一套媒体提取逻辑（重复）。
