# `image_result.go`

> 域：provider · 角色：图片结果解析/恢复优先/下载预算与结果形状 · 迁移判断：保留并重写 · 代码量：约 62 行

## 1. 角色（承担什么）

把各图片适配器得到的 `generation.ImageResponse` 或 `[]protocol.MediaReference` 收敛为统一的 `{mode:"image", images:[...]}` 结果：解析 `b64_json`/`url`、判定 data URL 与远程 URL、在下载前尝试媒体恢复（加密检查点）、校验图片数量、按剩余字节预算逐个下载并内联 dataUrl。属于“结果解析 + 恢复/入库衔接”层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`ImageDataURLs` 遍历 `payload.Data`：`b64_json` 非空 → `data:image/png;base64,` 引用（**固定声明 PNG**，不探测真实类型）；否则 `url` 非空 → `ImageURLReference(value)`；两者都空则跳过。`make(..., min(len(payload.Data),32))` 只是容量提示，不截断；超 32 由 `FinishLegacyImageResult` 拒绝（`image_result.go:13-23`）。
- ✅ 沿用：`ImageURLReference`：以 `data:image/` 开头则当 `DataURL`，其他一律当 `URL`（不在本函数校验 scheme；`ImageURLReference` 也被 Gemini/即梦结果复用，`image_gemini.go:123`）（`:25-30`）。
- ✅ 沿用：`FinishLegacyImageResult` 顺序：**先恢复后下载**——若引用中任意一条带 `URL`，先调 `r.RecoverProtocolMedia(ctx,config,"image",references)`；`handled==true` 即返回其结果/错误（恢复写入的是加密检查点，避免尚未持久化就下载大文件）；否则继续本地下载（`:32-38`）。
- ✅ 沿用（硬数值）：引用数量必须 `1..32`，0 或 >32 报“接口返回的图片数量无效”（`:39-41`）；总下载预算 `remaining = r.MaxResponseBytes`，每下载一个远程结果扣减 `len(data)`，后续下载用剩余额度（`:43-59`）。预算**只约束远程下载**，内嵌 data URL 不扣额度。
- ✅ 沿用：内嵌引用 `DecodeDataURL` 后 `mime.ParseMediaType` 必须 `image/*` 且数据非空，否则“上游返回的内嵌图片无效”；成功只输出 `{dataUrl}`（`mimeType` 被重新解析后用于重建 data URL）。远程引用用注入的 `download(ctx,config,url,remaining)`，失败直接返回；成功输出 `{dataUrl, mimeType}`（`:44-60`）。
- ✅ 沿用：最终结果形状 `{"mode":"image","images":[{dataUrl[,mimeType]}, ...]}`（`:61`）。
- ❓ 待确认：`b64_json` 固定声明 `image/png` 且不探测内容；上游返回 JPEG 的 base64 会被错误标成 PNG（但下游 `ReadImage`/入库可能按内容探测纠正，取决于路径）。绿地应按字节探测/声明 MIME，或让 `Finish` 校验。
- ❓ 待确认：远程结果若 `download` 返回空字节或非图片，本文件不二次校验，依赖 `StagedImageReader`→`MediaIngestor.ReadImage` 的 `image/*` 校验；`MaxResponseBytes` 的取值与 `GeneratedFileLimit` 是否一致需核对装配。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_ark.go:30`、`image_grok.go:23`、`image_openai.go:57`、`image_gemini.go:58` 及 `Runtime.FinishImageResult`（在 `bootstrap/generation_legacy_media.go:30-35` 注入为 `finishLegacyImageResult`）最终都汇入 `FinishLegacyImageResult`；`ImageURLReference` 被 Gemini/即梦解析复用。
- 下游：`generation.DecodeDataURL/DataURL/StringField`、`protocol.MediaReference`、`mime`、`slices.ContainsFunc`；`RecoverProtocolMedia`（`generation_ports.go:101-123` → `generation` effects，默认由 `task` 的媒体恢复实现）；远程下载实现由 `bootstrap/generation_runtime.go:36-40` 的 `StagedImageReader`（`staged_image.go`）提供。
- 跨域边：`provider/legacymedia → generation`（恢复 effect 与 data URL 编解码）；`provider/legacymedia → task`（通过 `RecoverProtocolMedia` 的 task 实现与 `StagedImageReader` 的 `StagedImageMedia`，见 `task/application/generation_ports.go:137-139`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：结果把图片以 **base64 dataUrl 内联**在 `map[string]interface{}` 中经任务结果 JSON 持久化，而不是写资产引用；32 张 × 最大 64MB 的响应可把任务结果撑爆内存/DB，且 `MaxResponseBytes` 只约束下载不约束内嵌。绿地应输出资产/暂存引用（`assets` 所有权），结果 DTO 只留资源 ID。
- 反例：`RecoverProtocolMedia` 的“恢复优先”是对 worker 批量的补丁式顺序（注释提到 Worker URL batches enter the encrypted checkpoint before any download），它让结果解析层知道任务检查点/加密恢复概念，耦合 `generation` 执行上下文；绿地应让 `generation` 的结果端口负责“先记账后物化”，provider 不感知恢复。
- 反例：`b64_json` 假定 PNG、`window` 式预算（只减远程）、`images` 中两项形状不同（一项无 mimeType 一项有）都是不整齐的契约；`ImageURLReference` 对任意非 `data:image/` 字符串都当 URL，安全校验完全交给下游。
- 可复用内核：数量上限 32、远程结果共享一个总字节预算、内嵌结果必须 `image/*` 且非空、恢复结果 `handled` 时不重复下载（防重复副作用）、统一结果形状 `{mode:"image",images:[...]}`，以及“恢复先于下载”的幂等顺序（对不确定/重试场景避免重复抓取）。
- 最小测试点：0/33 张拒绝；`handled` 恢复时不再调 download；32 张刚好通过；远程预算跨多项扣减；内嵌非 image MIME 拒绝；`url` 与 `b64_json` 混合；`data:` 大结果不占远程预算的行为。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/image/internal` 的响应解析纯函数（b64/url → 引用、数量/大小校验）；媒体恢复与“先检查点后物化”归 `capability/generation`（结果端口）与 `capability/task`（检查点/媒体恢复），资源入库归 `capability/assets`。`provider` 只产出引用，不下载、不内联、不 import generation。
- 必须保留：1..32 数量上限；远程总字节预算；`image/*` 非空校验；恢复优先且 `handled` 幂等；统一结果 DTO。
- 必须改变：结果不再内联 base64（改资产引用）；不同来源 MIME 统一探测；`b64_json` 不假定 PNG；不依赖 `map[string]interface{}` 与 `RecoverProtocolMedia` 执行上下文；把 `ImageURLReference` 的 scheme 白名单显式化（http/https/data:image）。
- 最小测试点：上述边界 + 远程下载超预算失败；恢复命中返回原结果；data URL 非法 base64/空；非 http(s) URL 拒绝；结果经 assets 入库后不丢数量顺序。

## 6. 证据

- `backend/internal/provider/legacymedia/image_result.go:13-30` — `ImageDataURLs` 与 `ImageURLReference`。
- `backend/internal/provider/legacymedia/image_result.go:32-61` — 恢复优先、数量/预算、内嵌/远程处理与结果形状。
- `backend/internal/provider/legacymedia/generation_ports.go:101-123` — `RecoverProtocolMedia` 的 effects 顺序。
- `backend/internal/provider/legacymedia/image_gemini.go:118-124` — 复用 `ImageURLReference`。
- `backend/cmd/server/bootstrap/generation_legacy_media.go:30-40` — `FinishImageResult` 与 `StagedImageReader` 注入。
- `backend/internal/task/application/generation_ports.go:137-139` — task 侧恢复实现入口。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.3` — provider 结果适配器与 transport 边界。
