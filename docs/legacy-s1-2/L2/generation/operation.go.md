# `operation.go`

> 域：generation · 角色：`DeriveImageOperation` 的根包转发壳 · 迁移判断：收敛合并 · 代码量：约 7 行（非空）

## 1. 角色（承担什么）

把根包的 `DeriveImageOperation` 委托给无依赖的 `imageop` 子包，注释称“实现位于无依赖的 imageop 子包，能力包通过本入口复用”（`operation.go:1-9`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 无独立规则：`imageCount>0 → image_to_image`，否则 `text_to_image`（实现见 `imageop/operation.go:9-14`）。
- ✅ 仅为避免循环依赖（imageop 被 CP 使用而不想 import generation 根）的转发；旧 `operation.go` 与 `imageop/operation.go` 是同一函数两份。

## 3. 连接（谁用它 / 它用什么）

- 上游：外部调用方 `generation.DeriveImageOperation`；`logicalmodel/quote.go:431,528` 用它推导报价选择器 `operation`；`shortplay`（已退役）等。
- 下游：`generation/imageop`。
- 跨域边：计费报价对图片操作的选择（`text_to_image` vs `image_to_image`）由 generation 唯一提供；绿地 `capability/generation/operation.DeriveImageOperation` 直接导出，不再需要转发壳。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把“操作名”作为计费/路由的稳定枚举，并集中推导。
- 反例：因旧依赖方向问题而拆出 `imageop` 子包 + 根包转发，形成两份同名函数；绿地 `capability/generation/operation` 本身可被 `logicalmodel` 经 `api` 引用，不需要这个壳。
- 反例：无角色感知的 `DeriveVideoOperation` 旧版本（在 `media_operation.go`）与本文件不对称；GEN-01 后两者都应在 `operation` 子包。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/operation`（greenfield 已有 `DeriveImageOperation`）；根包若需要导出，可经 `module` 方法或 `api`，不保留重复函数。
- 保留：`imageCount>0→image_to_image` 否则 `text_to_image`。
- 改变：删转发壳；`logicalmodel` 通过 `capability/generation/api` 或 `operation` 门面调用（注意跨域只能 `→ 对方/api`，G2：logicalmodel 应经 `generation/api` 拿到操作，而不是 import `operation` 子包）。
- 最小测试：0/1/N 张图的返回；报价 selector 的 operation 与之一致。

## 6. 证据

- `backend/internal/generation/operation.go:7-9` — 转发。
- `backend/internal/generation/imageop/operation.go:9-14` — 实现。
- 调用点：`backend/internal/logicalmodel/quote.go:431,528`。
