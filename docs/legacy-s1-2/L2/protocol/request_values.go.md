# `protocol/request_values.go`

> 域：protocol · 角色：媒体输入归一与参考图角色分配（含首尾帧） · 迁移判断：改判修订 · 代码量：约 164 行

## 1. 角色（承担什么）

平台媒体输入 → `MediaReference` 的归一：`MediaInput`/`VideoFrameHints` 类型、`NormalizeImageParameterValues`（去 `size`）、`NormalizeMediaInput`、`NormalizeMediaReferences`、`BuildImageReferences`（按 mode 与首尾帧提示分配 role）、`videoImageRole` 等。它是旧 generation 组装 `GenerationRequest` 时用的 helper，却放在 protocol 里。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`NormalizeImageParameterValues`：`nil` 返回 nil；否则拷贝并删除 `size` 键——尺寸只通过 aspectRatio 由路由换算（`request_values.go:30-45`）。
- ✅ 沿用：`NormalizeMediaInput(value, kind, order)`：trim ID/URL/DataURL/Role/MIMEType/Name；Kind=kind；Order=order；Metadata 固定写 `bytes/width/height/durationMs/storageKey`（`request_values.go:47-67`）。
- ✅ 沿用：`NormalizeMediaReferences(values, kind)`：每个做 normalize（角色为空时 video→`reference_video`、audio→`reference_audio`）；丢弃 URL 与 DataURL 都为空的项（`request_values.go:69-86`）。
- ✅ 沿用：`BuildImageReferences(mode, images, mask, hints)`：
  - `mode=="video"`：对每图 normalize 后 `videoImageRole`：已有 `first_frame|last_frame` 保留；`hints.Operation=="reference_to_video"` → 一律 `reference_image`；否则 `hints.StartFrameID` 命中的图→`first_frame`，`EndFrameID` 命中→`last_frame`，其余→fallback（hints 有 start/end 任一非空时 fallback=`reference_image`，否则空）；丢弃空媒体；**忽略 mask**（注释：匹配既有 manifest 契约）（`request_values.go:88-105, 150-164`）。
  - 其他 mode：每图 normalize 后默认 `reference_image`，`mode=="image"` 时 `edit_source`；若有 mask：追加 normalize 后的 `{Role:"mask"}`（order=当前结果长度）；丢弃空媒体（`request_values.go:107-126`）。
- ✅ 沿用：`normalizeMediaReference`：trim 字段、Kind 强制为入参 kind、Order 强制为传入 index（覆盖原 Order）、复制 Metadata 并 trim `storageKey`（`request_values.go:128-148`）。
- 测试断言：`request_values_test.go` 覆盖视频角色保留/顺序、编辑 mask 追加与空媒体丢弃、去 `size`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation/protocol_request.go:282` 用 `BuildImageReferences`（传 `VideoFrameHints`）；`:300` 用 `NormalizeMediaInput`；`:149` 用 `NormalizeImageParameterValues`。旧 generation 把图片/视频/音频列表与 mask 组装进 `GenerationRequest`。
- 下游：只 import `strings`。
- 跨域边：`generation → protocol`（参考媒体角色/顺序）；`provider/{video,image}` 消费 `GenerationRequest` 中的 role。

## 4. 反思（旧实现的反面教材或可复用内核）

- 业务重要：`first_frame`/`last_frame`/`reference_image`/`edit_source`/`mask` 角色与顺序是上游视频/图片协议的关键输入；旧 `request_values.go` 与 `builtin.go` 的 `splitVideoImages`、`hasVideoImageRole` 共同构成角色语义。
- PR13 已改判归属：`GEN-01` 要求 `DeriveVideoOperation(refs, allowed)` 明确区分 `first_frame`/`last_frame`/`reference`；`GEN-02/03` 要求 `ParseTaskReferences`/`NormalizeReferenceRole`/`ReferenceGroupKey`——这些都写在 **`capability/generation`** 的 `reference`/`operation` 子包，不再放 protocol。本文件的“role 猜测”是旧形态，绿地不得照搬角色判定到 protocol。
- 旧实现有猜测：`videoImageRole` 在 `hints.Operation=="reference_to_video"` 时强制 reference_image，但若调用方已显式给 `first_frame` 会先被保留（顺序：显式 role 优先）；`hints` 的 start/end 用 ID 相等匹配。不同 mode 下同一批图的 role 可能不同，语义依赖调用方传参，容易错。
- `NormalizeMediaInput` 固定 Metadata 键（bytes/width/height/durationMs/storageKey）是宿主存储信息进入协议 DTO；绿地 `MediaReference` 仍保留 Metadata（通用），但要避免协议层依赖具体键。

## 5. 绿地重写落点（What if rewriting）

- 落点：**`capability/generation/reference`**（`NormalizeReferenceRole`、`ReferenceGroupKey`、`DeriveVideoOperation`、`ParseTaskReferences`）+ `capability/generation/operation`；媒体输入组装归 generation 的提交/引用解析。旧 `request_values.go` 整体不落 protocol。
- 保留：`first_frame`/`last_frame`/`reference_image`/`edit_source`/`mask` 的语义与顺序；视频模式忽略 mask（若确认上游无 mask 需求）；丢弃空媒体；`size` 不进入图片参数（尺寸由 aspectRatio/路由换算）。
- 改变：按 GEN-01 用“允许的操作 + 引用角色”推导，不再由协议 helper 猜；`reference_to_video` 的强制规则以 generation 的显式规则为准；`NormalizeMediaInput` 别把存储元数据塞进协议 DTO（由 generation/task 持有）。
- 最小测试点：首帧/尾帧/参考图角色推导（GEN-01 表驱动负例）；显式 role 优先；reference_to_video 全转 reference_image；mask 只在不含视频时追加；空媒体丢弃；顺序重排。

## 6. 证据

- `backend/internal/protocol/request_values.go:8-45` — 类型与 size 剥离。
- `backend/internal/protocol/request_values.go:47-86` — 归一与去空。
- `backend/internal/protocol/request_values.go:88-148` — 角色分配/顺序。
- `backend/internal/protocol/request_values.go:150-164` — `videoImageRole`。
- `backend/internal/generation/protocol_request.go:149, 282, 300` — 宿主调用。
- `backend/internal/protocol/request_values_test.go` — 3 个测试。
- 圣经：`PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.4 GEN-01..03（归 generation）。
