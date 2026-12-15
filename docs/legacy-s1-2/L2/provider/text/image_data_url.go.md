# `text/image_data_url.go`

> 域：provider · 角色：图片 dataURL 发送副本压缩 · 迁移判断：收敛合并 · 代码量：约 32 行

## 1. 角色（承担什么）

在发送前把过大的内联图片 `data:image/...;base64,...` 压缩为更小的 dataURL。只处理**发送副本**，不修改原资产；非图片、格式异常、已小于上限的输入原样返回。属于 wire 输入整形工具。

## 2. 业务逻辑（可验证的事实）

- ✅ `limit <= 0` 或值不是 `data:` 前缀 → 原样返回（`image_data_url.go:13-15`）。
- ✅ 仅识别 `data:image/<...>;base64,`：按 `;base64,` 切两段，要求 mode 以 `image/` 开头，否则原样返回（`image_data_url.go:16-19`）。
- ✅ 先用 base64 长度估算字节数 `len(b64)/4*3 <= limit` 则返回原串；解码失败或真实解码长度 `<= limit` 也返回原串（`image_data_url.go:20-26`）。
- ✅ 只有真正压缩成功（`CompressImage` 返回 `Compressed=true`）才用 `generation.DataURL(mime, data)` 重组；否则保留原串（`image_data_url.go:27-31`）。
- ❓ 压缩算法、目标质量与是否可能越压越大由 `generation.CompressImage` 决定，不在本文件；`limit` 是**字节**上限还是压缩目标需看调用方传值（调用点 `ecommerceagent/application/agent_provider.go:202`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`ecommerceagent/application/agent_provider.go:202`（准备图片输入时按 `limit` 压缩）。
- 下游：`generation.CompressImage`、`generation.DataURL`（`image_data_url.go:7,27,31`），仅纯函数、无 IO。
- 跨域边：`ecommerceagent → provider/text`（此工具被产品域复用，说明它已不是协议私有逻辑）；`provider/text → generation`（图片压缩与 dataURL 编解码）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：只压发送副本、超限才压、非图片/异常/已小原样返回、压缩失败回退原串——这些“保守无损”边界值得保留。
- 反例：一个 dataURL 预处理的纯函数放进文本协议包，并反向 import `generation` 的压缩实现，导致文本适配器与图片能力/产品域纠缠；`ecommerceagent` 因此绕过协议层直接依赖 `provider/text`。
- 反例：无任何包内单元测试（由调用方测试），边界（估算长度、解码失败）容易回归。

## 5. 绿地重写落点（What if rewriting）

- 落点：三协议共用的内联图片发送整形建议放 `capability/provider/text/internal`（纯函数）或独立的中性媒体工具；压缩能力由调用方（`task` 输入准备/`assets`）在进入 provider 前完成，provider 只消费已定型的 dataURL。
- 必须改变：provider 不 import `generation`；压缩策略通过注入的窄端口或预处理的输入提供，不在 wire 层做有损决策。
- 最小测试点：`limit<=0`、非 data、非 image、非法 base64、已小、压缩失败回退、超大压缩成功重组 6 类表驱动。

## 6. 证据

- `backend/internal/provider/text/image_data_url.go:10-32` — 全部判定与保守回退。
- `backend/internal/provider/text/image_data_url.go:7,27,31` — 对 `generation` 的依赖。
- `backend/internal/ecommerceagent/application/agent_provider.go:202` — 实际调用点。
