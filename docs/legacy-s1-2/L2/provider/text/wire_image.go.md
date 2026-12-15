# `text/wire_image.go`

> 域：provider · 角色：发给文本模型的图片压缩（按模型单图上限缩小/降质，保留透明）· 迁移判断：保留并重写（迁至共享图片准备子包）· 代码量：约 257 行

## 1. 角色（承担什么）

**看图场景的发送副本压缩器**（文件名带 wire，但与文本线格式无关）：当内联 data URL 的原图超出“渠道模型声明的单张图片上限”时，等比缩边 + 降 JPEG 质量把发送副本压到上限内；透明图优先保 PNG，PNG 仍超才铺白底转 JPEG。上限为 0 或未超限时零开销、不解码。**只改发送副本**：资源文件、任务输入 JSON、检查点里的 `resource:` 占位都不动（`:18-27`）。

## 2. 业务逻辑（可验证的事实）

- ✅ **常量/阈值**（`:29-50`）：`ImageCompressionMaxInput = 32<<20`（可读入内存的单张硬顶，与出站内镜单张读取上限同口径）；最长边 `imageMaxEdge = 1568`（导出 `ImageMaxEdge`）；缩放下限 `imageMinEdge = 256`；质量探针 `imageQualityProbe = 80`；质量地板 `imageQualityFloor = 45`；经验体积比 `imageQualityStepRatio = 0.97`（每降 1 档质量体积约乘 0.97，实测 0.96–0.98）。
- ✅ **错误与策略**（`:52-71`）：`ErrImageLimitNeedsPixels`（“看图需要内联真实像素，不能按对象存储地址交付”，拦签名 URL 绕过压缩）；`ErrImageOversized`；`ImageOversizedMessage()` = “图片超过可处理的单张上限 32 MB，请先缩小后再查看”；`ImageRejectable(limit) = limit > ImageCompressionMaxInput/2`（16MB）：只有模型上限本身把 32MB 硬顶当目标时才在读取前拒绝，小上限/不限的模型不被 32MB 硬顶新增拒绝。
- ✅ **`CompressImage(data, mimeType, limit)`**（`:86-136`）：`limit<=0`（未声明）或 `len(data)<=limit` → 原样返回（MIME 不变、`Compressed=false`）；`image.Decode` 失败（HEIC/TIFF 等）→ 原样；宽高 ≤0 → 原样。计算是否含透明像素；`edge = min(1568, max(w,h))`。循环每档：`scaleImage` → 若含透明先 `encodePNG`，≤limit 即返回 PNG，否则记为候选；随后（透明图先 `flattenImage` 铺白）`fitJPEG`，命中即返回 JPEG，否则记候选；`edge <= 256` 则停，否则 `edge = max(256, edge*3/4)`。循环后：若没得到更小的压缩结果（`!best.Compressed || len(best.Data) >= len(data)`）→ 原样；否则返回 best。
- ✅ **`fitJPEG`**（`:144-172`）：先用 q80 探一次，命中直接返回；否则至多再校验 2 次：`estimateQuality` 估目标质量，若 `next >= quality` 则停；按新质量编码，命中即返回，否则保留最小者。
- ✅ **`estimateQuality`**（`:175-188`）：`steps = ceil(log(currentBytes/limit) / log(1/0.97))`；`next = current - max(1, steps)`，下限 45，且必须严格小于 current；`limit<=0/currentBytes<=limit` 原样。
- ✅ **缩放/铺底/透明**：`scaleImage` 最长边 ≤ edge 时返回原图，否则 CatmullRom 等比缩到目标尺寸（round，最小 1 像素）（`:201-214`）；`flattenImage` 白底 `draw.Over` 合成（JPEG 无透明，透明区域直接编码会变黑）（`:216-224`）；`imageIsOpaque` 优先 `Opaque()` 接口，未知图型逐像素判 alpha<0xffff（`:242-257`）；解码器支持 PNG/JPEG（标准库）与 WebP（空白 import `golang.org/x/image/webp`，`:15`）。
- ❓ 压到 256 仍超限时返回“最小尝试结果”，**并不保证 ≤limit**；调用方（`provider/transport/hydration.go:208-250` 等）仍须按模型上限拒绝。`CompressImage` 对超大原图会在解码前判 `len(data)<=limit`，真正的 32MB 内存硬顶由调用方在读入前执行。

## 3. 连接（谁用它 / 它用什么）

- 上游：`image_data_url.go:12-29`（`CompressImageDataURL` 对 data URL 解码后调用）；`provider/transport/hydration.go:193-250`（资源读取上限 `min(resourceLimit, ImageCompressionMaxInput)`、`ImageRejectable` 提前拒绝、`ErrImageLimitNeedsPixels`、`CompressImage`）；`provider/vision.go:62-63`（看图上限拒绝）；`ecommerceagent/application/agent_provider.go:202`（`CompressImageDataURL`）；`bootstrap/cloud_agent_runtime.go:40-44` 把常量/文案/策略转发给云 Agent 运行时。
- 下游：标准库 `image`/`image/jpeg`/`image/png` 与 `golang.org/x/image/draw`、`x/image/webp`；无 IO、无域包。
- 跨域边：`provider/text → provider/transport`（共享图片准备规则）；`cloud_agent / ecommerceagent → provider/text`（看图压缩策略）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：整套阈值与策略是线上打磨的精度——只压缩超限的发送副本、先缩边再降质、q80 单探针 + 解析式估质量（避免“首个可行即停”在 1MB 预算下只发 122KB）、质量地板 45 后缩一档尺寸、透明图先试 PNG 再铺白转 JPEG、压不回上限时保持原字节交给调用方拒绝；应保留为纯函数并有表驱动/性质测试。
- 反例（归属）：这是**视觉输入媒体准备**能力，不是文本线格式；放在 `provider/text` 让文件名与职责都误导（`wire_image.go` 实际与 wire 无关），并让 transport、vision、云 Agent、电商 Agent 都依赖文本 provider 的导出常量与中文文案函数。绿地应放 `capability/provider` 共享的图片准备子包（或 `foundation` 的媒体准备），由 text/image/agent 共用。
- 反例：`ImageRejectable(limit)` 用“上限 > 硬顶一半”的阈值推断策略，规则不直观；`ImageOversizedMessage()` 把产品文案写死在库函数里；常量多为经验值（1568/256/80/45/0.97）却不可配置；`CompressImage` 返回的 best 可能仍超限，契约靠注释而非错误表达。`:131` 注释“不引入新的拒绝理由”说明这是刻意的 fail-to-caller 设计。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/` 共享的 `imageprep/internal`（纯算法：缩放/质量搜索/透明判断/铺底）+ 窄接口给 text/agent 的看图路径；`provider/transport` 的 hydration 通过端口调用它。`capability/provider/text` 不再持有图片压缩。
- 必须改变：策略常量进配置/能力声明；把“仍超限”表达为明确返回值（如 `Fits bool`）而不是靠注释；错误文案由 surface/调用方拥有；用类型化策略替代 `ImageRejectable` 的神奇阈值（或至少命名并文档化）。
- 要保留：只改发送副本、原样返回未超限/不可解码、PNG 优先保透明、白底铺平、q80 探针 + 最多 2 次估质校验、质量地板 + 尺寸每档 ×3/4 直到 256、不产生比原图更大的结果。
- 最小测试点：未超限/limit≤0 不解码；透明 PNG 仍超时铺白转 JPEG；JPEG 预算下质量与尺寸档位收敛；压不回上限返回原字节；不可解码 MIME 原样；内存硬顶与 `ImageRejectable` 边界。

## 6. 证据

- `backend/internal/provider/text/wire_image.go:18-71` — 设计说明、全部阈值、错误与 `ImageRejectable`。
- `backend/internal/provider/text/wire_image.go:86-136` — `CompressImage` 主循环与兜底。
- `backend/internal/provider/text/wire_image.go:144-224` — `fitJPEG`/`estimateQuality`/`scaleImage`/`flattenImage`。
- `backend/internal/provider/text/image_data_url.go:12-29`、`provider/transport/hydration.go:193-250`、`provider/vision.go:62-63` — 调用点。
