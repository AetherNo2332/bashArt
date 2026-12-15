# `creation.go`

> 域：task · 角色：创建前置编排（Preflight 壳） · 迁移判断：改判修订 · 代码量：约 183 行

## 1. 角色（承担什么）

顶层 `Creator`，由 app 组合根经 `CreationHost`（14 方法）驱动。只做 Preflight（不写库、不扣费）；旧版 `application/creation_preflight.go` 把它接回 Runtime。

## 2. 业务逻辑（可验证的事实）

- 顺序：trim prompt/type → `ValidateType` → `NormalizeInput` → `RequireFeatures` → `PrepareEcommerceWorkbench` → `PrepareEcommerceModel` → `PrepareVideoProcessing` → prompt 非空 → `ValidatePromptMentions` → `PrepareModelRoute` → `video_*` 校验 config → 标记 text replay → 非 replay 时：`RequireCustomChannels` → `ValidateCapability` → 拒内联 `data:image/|video/|audio/` → `ActiveTaskCount > = ActiveTaskLimit` 拒 → `RequireStorageCapacity` → `EnsureProjectActive`（`creation.go:73-174`）。
- ✅ 内联媒体拒绝：递归检查任意 string 是否以 `data:image/`、`data:video/`、`data:audio/` 开头（`creation.go:177-195`）。
- ✅ `ActiveTaskCount >= ActiveTaskLimit` 时 400 `LifecycleError`（`:159-169`）；text replay 提前返回、不查活跃配额（`:90-92`）。
- 🛠️ `PrepareEcommerceWorkbench/PrepareEcommerceModel` 与 ecommerce 业务随域退役；`RequireCustomChannels` 在 W1 只保留 logical_model+system_channel 后不需要。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go:54`、`application/creation_preflight.go`；下游：`CreationHost` 实现（app wiring）调 workspace / video / mention / logicalmodel / billing。跨域边：按 TSK-01，task 只应依赖一个 `Preparer` 端口（generation 规格校验 + logicalmodel 路由 + billing 报价）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：14 方法 `CreationHost` 是依赖袋（G4 禁 ≥5 函数字段）；Preflight 混合配额查询、存储锁、提示词 mention、视频配置、模型路由，而计费又在 app create 里另算，变成“编排所有域的穷人版 orchestration”；ecommerce hook 渗入 task 核心。内核：准入顺序（先输入/功能，再路由，最后配额/存储）、内联媒体拒绝、活跃任务上限值得保留为 intake 纯规则。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake`：Preflight 只经单一 `api.Preparer`（assembly 组合 generation+logicalmodel+billing），返回 `Prepared{TaskType,Capability,Operation,LogicalModel…,ChargeMicrocredits,InputJSON}`（对照新仓 `api.PrepareRequest/Prepared`）；task 内只保留纯校验与顺序（type 白名单、内联媒体、prompt 必填、活跃上限、存储门槛）。ecommerce/自定义渠道不迁；所有调用方统一走 `SubmitForPrincipal`。

## 6. 证据

`backend/internal/task/creation.go:45-60,73-97,99-174`；`PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-100`；ecommerce 退役 PR13 README §三。
