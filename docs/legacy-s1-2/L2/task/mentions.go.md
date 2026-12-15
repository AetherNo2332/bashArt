# `mentions.go`

> 域：task · 角色：提示词工具引用校验 · 迁移判断：收敛合并 · 代码量：约 31 行

## 1. 角色（承担什么）

在准入阶段校验 prompt 与 input.prompt 里的工具引用是否可解析，避免排队后才发现引用失效。

## 2. 业务逻辑（可验证的事实）

- ✅ host nil → error；mode 取 `input.mode`，空则 `video_*`/`canvas_video`→video、`canvas_image`→image；调 `Resolver.ResolveToolMentionTokens(userID, mode, prompt)`；若 `input.prompt` 存在且与 prompt 不同，也对它校验（`mentions.go:15-33`）。

## 3. 连接（谁用它 / 它用什么）

上游：`creation.go:129`；下游：`MentionHost`（组合根，工具/工作流域）。跨域边：task → 工具 mention 解析（端口）。

## 4. 反思（旧实现的反面教材或可复用内核）

薄转发壳，业务规则少；但端口把“prompt 里的工具提及”这一产品概念塞进 task 核心，且缺 host 即全拒。绿地应把它归入可选的 preflight 校验链，由 `Preparer` 或消费域承担，而不是 task 固有依赖。

## 5. 绿地重写落点（What if rewriting）

不单列子包；并入 `capability/task/intake` 的可选 `Validate` 链或交给 `Preparer`。保留“prompt 与 input.prompt 两处都校验”的行为。最小测试：mode 推导三例；双 prompt 不一致时两处都校验。

## 6. 证据

`backend/internal/task/mentions.go:15-33`；调用点 `backend/internal/task/creation.go:129`。
