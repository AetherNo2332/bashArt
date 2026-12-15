# `imageop/operation.go`

> 域：generation · 角色：纯函数 `DeriveImageOperation`（无依赖子包） · 迁移判断：保留并重写 · 代码量：约 13 行（非空）

## 1. 角色（承担什么）

只含一个纯函数：按图片参考数量推导生图操作名；子包刻意不依赖任何内部包（甚至生成根），以便 creationplatform 等消费方在不 import generation 根的情况下复用（`:1-7`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `imageCount > 0 → "image_to_image"`；否则 `"text_to_image"`（`imageop/operation.go:9-14`）。
- ✅ 无 IO、无错误、无状态；业务枚举与 `logicalmodel` 报价选择器、`shortplay` 图片操作一致。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation/operation.go`（根转发）、旧 `creationplatform/operation.go:31-33`、旧 `shortplay`（已退役）。
- 下游：无。
- 跨域边：生图操作名 → `logicalmodel` 报价/路由按 operation 选价格档；绿地 `capability/generation/operation` 导出，逻辑模型经 `generation/api` 取值。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：纯函数、零依赖、稳定枚举，是理想的不变量单元。
- 反例：为了绕开“generation 根反向依赖 creationplatform”的循环，把 5 行函数拆成独立子包并让根转发；绿地包结构正确后不需要这种绕行（`capability/generation/operation` 本身即可被引用）。注释里点出的循环依赖正是旧包边界的病灶。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/operation`（greenfield 已把 `DeriveImageOperation` 与 `DeriveVideoOperation` 放在一起）。
- 保留：纯函数与枚举；改变：不再有“为绕依赖而存在的 imageop 子包”；跨域消费只经 `generation/api`（G2）。
- 最小测试：0/1/N 张图；operation 与报价 selector 一致。

## 6. 证据

- `backend/internal/generation/imageop/operation.go:1-14` — 注释、实现。
- 旧引用：`backend/internal/creationplatform/operation.go:31-33`。
