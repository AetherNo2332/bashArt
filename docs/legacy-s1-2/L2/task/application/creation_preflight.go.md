# `application/creation_preflight.go`

> 域：task · 角色：Creator 与 Runtime 的适配（creationHost / replayCreationHost） · 迁移判断：明确退役 · 代码量：约 158 行

## 1. 角色（承担什么）

私有适配器：把旧 `Runtime` 的效果函数与本次提交上下文（intent/authority）装成顶层 `task.Creator` 需要的 `CreationHost`（14 方法），再跑 Top-level `Creator.Preflight`；另有 `replayCreationHost` 把 `TextReplayHost`（6 方法）接给 `CreateTextReplay`。

## 2. 业务逻辑（可验证的事实）

- `RequireFeatures`：marshal input 调 `runtime.effects.RequireFeatures`（`:18-24`）。
- `PrepareEcommerceWorkbench`：调 `effects.PrepareWorkbench`，normalize 后**就地 clear+回填** input map（`:25-43`）；`PrepareEcommerceModel`→`effects.PrepareEcommerce`（`:44-54`）；`PrepareVideoProcessing`→`effects.PrepareVideo`（`:55-71`）。
- `ValidatePromptMentions`→`taskmod.ValidatePromptMentions(h,…)`（`:72-74`）；`PrepareModelRoute`→`runtime.prepareRoute`（`:78-80`）；`IsTextReplay`→`replayRequest`（`:81`）。
- `ValidateVideoConfig`：`executableVideo(input)` 才通过，否则要求 mode=video 并报缺模型配置（`:82-90`）。
- `ActiveTaskLimit`=当前 Policy；`ActiveTaskCount`=`store.ActiveTaskCountForUser`；`RequireStorageCapacity`→`runtime.requireStorage(..., CallerHoldsStorageMu)`；`EnsureProjectActive`→`effects.EnsureProject`（`:97-126`）。
- `replayCreationHost`：NewTaskID/HasCreationPrepare/CompleteCreationPrepare（把 `authority.Preparation.Order=nil`）/ProtectSecrets/CreateWithinQuota/Log（`:128-155`）；`createReplayTask` 调 `taskmod.CreateTextReplay` 再 publicTask（`:157-163`）。
- 🛠️ ecommerce/workbench 效果随域退役；文本回放不在 Slice 2。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go:53-54` 每次创建 new 一个 `creationHost`；下游：`task.Creator`（顶层）、`Runtime` 的 models/effects/store。跨域边：与 `task/application/creation.go` 一起构成“顶层 Preflight（task.CreationHost）+ application 编排（Runtime）”双轨。

## 4. 反思（旧实现的反面教材或可复用内核）

反例：这是双轨叠层最直观的接缝——顶层 `task` 定义 `CreationHost`，application 再实现它，把 Runtime 的依赖袋“翻译”一遍；每个创建都重新组装 host；map 就地回填（clear/repopulate）使数据流难追踪。做得好：ecommerce→workbench→video 的效果顺序明确（保留为 Preparer 内组合），回放路径的“只准备不落库”由 `Preparation.Order=nil` 表示。

## 5. 绿地重写落点（What if rewriting）

整体退役。绿地 `capability/task/intake` 直接接受 `api.Preparer`（一次 `Prepare` 调用返回 Prepared）；`TextReplay` 不属 Slice 2；无需 `CreationHost`/`replayCreationHost`。若需要挂“创建后 effect”（如写 workbench 提交行），用 intake 的 `AfterCommit` 或消费域事务回调（在 assembly 注入），而不是 14 函数 host。

## 6. 证据

`backend/internal/task/application/creation_preflight.go:12-126,128-163`；调用 `application/creation.go:53-54`；对照 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`。
