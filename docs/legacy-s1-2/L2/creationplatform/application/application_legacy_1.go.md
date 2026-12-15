# `application/application_legacy_1.go`

> 域：creationplatform · 角色：CreationRun 基础（错误映射、哈希、Guard、JSON 校验、创建/保存/准备/报价） · 迁移判断：明确退役 · 代码量：约 294 行

## 1. 角色（承担什么）

CreationRun 用例的“底座”：`CreationGuard`/`creationRequest`/输出结构与 `CreationQuote`、错误归一 `creationError`、内容哈希 `creationHash`、执行权 guard、创作 JSON 安全校验（1MB + 密钥/内嵌媒体扫描）、创建/读取/列表/变更会话、`creationSafeConfig` 白名单、`prepareCreationTask` 的 CreationRun 版本、`creationQuoteFor` 内部报价算法。它是“会话/审批/报价”这条产品流程的核心实现。

## 2. 业务逻辑（可验证的事实）

- ✅ 类型：`CreationGuard{ExecutionEpoch, Owner}`（`:14-17`）；`CreationRequest`（同 `application.go` 的 HTTP 外观）；`CreationRunOutput` 把 `model.CreationRun` 的 `StateJSON` 解成 `state`（`:36-39`）；`CreationQuote{Model, BillingMode, Quantity, AmountMicrocredits, Estimated, ExpiresAt, QuoteHash, Options}`（`:40-49`）；`CreationSubmissionOutput` 内嵌 `model.CreationSubmission` + `Quote`（`:50-53`）；`CreationDetail{Run, Submissions}`（`:54-57`）。
- ✅ `creationConflict` = `kernel.AppError{409,409,message}`（`:59-61`）；`creationError`（`:62-79`）：`ErrInsufficientCredits`→400 “积分不足，请充值后重试”；`ErrActiveTaskLimit`→400 “同时排队或运行的任务已达到上限”；`ErrLogicalModelUnavailable`→409 “模型已更新或停用，请重新准备报价”；`ErrCreationConflict`→409 “创作状态已变化，请重新读取后继续”；`ErrRunNotFound`→404 “创作记录不存在或无权访问”；其余原样。⚠️ 配额/并发上限被当 400；其余错误（store 的 500）不映射。
- ✅ `creationHash(value)` = `sha256(json.Marshal(value))` 十六进制（`:80-84`）；用于 `CreateHash`、`QuoteHash`、`snapshotHash`、`ProposalHash`。`creationRunOutput`/`creationSubmissionOutput`（`:85-94`）解 `StateJSON`/`QuoteJSON`，解析失败静默零值。
- ✅ `validateCreationGuard(run, guard)`（`:95-100`）：`Owner` 非空、`run.ExecutionOwner == Owner`、`run.ExecutionEpoch == guard.ExecutionEpoch`、`run.LeaseExpiresAt != nil` 且晚于 `time.Now()`；任一不满足 → 409 “执行控制权已过期，请在当前页面重新接管”。
- ✅ `validateCreationJSON(value)`（`:101-140`）：
  - `json.Marshal` 失败或 **> 1MB（1<<20）** → 400 “创作内容超过限制或格式无效”；
  - 解码后递归遍历：**map 键（小写比较）命中 `apikey, secretkey, authorization, cookie, headers, baseurl, token, accesstoken, refresh_token` 且值非 nil/非空 → 拒绝**；
  - **字符串以 `data:` 开头，或含 `X-Amz-Signature=` / `X-Tos-Signature=` → 拒绝**；
  - 拒绝消息“创作记录不能包含密钥、内嵌媒体或临时签名链接”。
- ✅ `createCreationRun(userID, req)`（`:141-172`）：
  - `userID` 空 / `ClientKey` 去空白为空 / `len(ClientKey)>120` → 400 “缺少稳定会话键”；
  - `validateCreationJSON(req.State)`；`CanvasID != ""` 时 `CanvasProjectForUser` 校验归属；
  - `CreateHash = creationHash([CanvasID, req.State])`；新建 `CreationRun{ID:NewID, UserID, ClientKey, CreateHash, CanvasID, Revision:1, Status:"idle", StateJSON}`；
  - 先按 `(user, clientKey)` 查旧记录：旧 `CreateHash` 相同 → 返回旧详情（幂等）；不同 → 409 “同一会话键的内容不同”；查库非 notfound 错误返回；
  - 加 `locker` 后 `ValidateCreationStorage(user, creating=true, len(stateJSON))` → `CreateCreationRun` → 返回详情。
  - ⚠️ 查旧记录在加锁之前（先读后锁），并发下靠 DB 唯一索引 `idx_creation_client(user_id, client_key)` 兜底（`models_creation.go:8-9`）。
- ✅ `getCreationRun`（`:173-187`）：读 run + 全部 submissions → `CreationDetail`（`Submissions` 初始化为空切片）。
- ✅ `listCreationRuns`（`:188-195`）：`{"runs":[...]}`；`err` 存在时仍返回部分结果与 err（`:194`）。
- ✅ `changeCreationRun(userID, id, action, req)`（`:196-223`）：仅 `save`/`proposal-approve`/`proposal-invalidate` 加锁；`MutateCreationRun` 回调里记 `previousBytes = len(StateJSON)+len(ApprovedOperationsJSON)+len(ApprovedCanvasJSON)` → `applyCreationRunAction`（`run_actions.go`）→ 若 terminal 直接返回 result（不递增 revision、不校验存储）→ 否则 `run.Revision++`；`save`/`proposal-approve` 计算 `delta` 并 `ValidateCreationStorage(user, creating=false, delta)`（delta 可为负）；输出 run。
- ✅ `creationSafeConfig(config)`（`:225-233`）：白名单 16 个 key：`channelId, channelModelKey, model, priceTierId, apiFormat, interfaceType, size, quality, transparentBackground, count, videoSeconds, vquality, videoGenerateAudio, videoWatermark, videoArkPrivateAssetUpload, systemPrompt`；其余丢弃（前端 sentinel 凭据等不进任务输入）。
- ✅ `prepareCreationTask(userID, req)`（`:235-273`，CreationRun 提交项的“准备”）：
  - `validateCreationTaskIntent(req)` 得 `expectedMode, config`（`task_intent_validation.go`）；
  - 非 text：`validateCreationImageReferences(userID, req)`（参考图必须对应画布节点 `type=image`、`metadata.status=success` 且 `storageKey` 一致）；
  - `hydrateTaskMediaReferences(userID, req.Input)`；
  - `prepareTask(userID, req, prepared)`（经 `TaskPreparer`，不传 admission/canvasID）；解 `task.InputJSON` 的 `resolved` config；
  - `validateResolvedCreationSpec(config, resolved)`：`size/videoSeconds/vquality/quality/count` 请求值与解析值必须 `EqualFold` 一致（否则 409 “模型解析后的生成规格与请求不同”）；
  - `channelID = FirstNonEmpty(prepared.ChannelID, resolved["channelId"])`；若 `prepared.ChannelID == ""`，要求 `SystemChannel(channelID)` 存在（系统渠道兜底校验）；
  - text：`validateCreationTextReferences(channelID, resolved, task, prepared)`（profile `Text.References.MaxImages` + 占位符解析）；
  - `signature = store.CreationPriceSignature(task, channelID, resolved["model"])`（用于后续报价/批准校验）；返回 task、order、signature。
- ✅ `creationQuoteFor(task, order, signature, expires)`（`:274-293`）：`Model=task.Model`；默认 `free/1`；有 order 时取 mode/quantity/amount，`Estimated=(mode=="token")`；`options` 取 `config` 中 `size/videoSeconds/vquality/quality/maxTokens`；**`QuoteHash = creationHash([signature, mode, quantity, amount, options])`**——与根包 `rules.go` 的 `QuoteHash(priceSignature, specFingerprint)` **是两种算法**（另：`expires` 不参与哈希）。
- ⚠️ `prepareCreationTask` 的 `prepareTask` 传 `nil` admission、空 canvasID → `TaskPorts.PrepareCreationTask` 的 `Control` 为 `nil`，靠 `Execute` 时自己补 canvas 绑定（与 `adapters/task_ports.go:55,80` 的漏洞同源）。
- ⚠️ 哈希/报价/guard 都是“会话产品逻辑”；`creationHash` 的 JSON 依赖 map 键排序（encoding/json 保证）但对 `json.RawMessage`/浮点格式敏感（1MB 文档/数字精度，`UseNumber` 只在 `canvas_raw.go` 用；这里 `State` 解成 `map[string]any` 时 JSON number 变 float64，大整数/精度可能失真）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`application_api.go`（11 入口）、`run_actions.go`（`applyCreationRunAction` 用 `creationConflict`/`creationHash` 等）、`application_legacy_2.go`（`creationQuoteFor`/`prepareCreationTask`）、`application_legacy_3.go`（`creationHash`/`creationObjects`）、`application_projection.go`；`canvas/application/storyboard.go`（`cpapp.CreationError/CreationConflict`）；`canvas/application/document_raw.go` 等。
- 下游：`kernel`、`model`、`store`（`RunStore`/`RunTx`）、`secrets`、`prepare`、`references`。
- 跨域边：`creationplatform → task`（`PrepareCreationTask`/`TaskForUser`）、`→ canvas`（画布归属/文档/节点校验）、`→ assets`（`ResourceForUser`/`AssetsForUserIDs` 经 store）、`→ logicalmodel`（价格签名）、`→ billing`（订单）。绿地：CreationRun 退役；`validateCreationJSON` 的密钥/内嵌媒体扫描交 `canvas`/`task` 输入守卫；`creationSafeConfig` 白名单交 `task` 输入净化；`creationHash` 的稳定 JSON 摘要若需保留，应由 `canvas` 自己定义规范化。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：① “创作文档不得含密钥/内嵌媒体/临时签名链接”的递归扫描（1MB 上限）；② 配置白名单丢弃前端凭据（与 `task_intent_validation.go` 的 “System selectors are the only authority” 同义）；③ 会话键幂等（同键同 hash 回放、异 hash 冲突）；④ 执行权 guard（owner+epoch+45s 未过期）；⑤ refs 必须对应画布已成功节点且 storageKey 一致。
- 反例：`creationError` 把积分不足/并发上限映射成 400，语义错误；`listCreationRuns` 带错还返回部分结果；`creationHash` 多处用途算法不同（字段/顺序/类型不同）；`guess 1MB`、`120/160/20/100` 等魔法数散落。
- 反例：`creationHash` 被 `canvas/application/document_raw.go`/`storyboard.go` 等反向引用（CPF-02/03），使 canvas 在 CP 拆除时必须先改引本地实现——旧壳把 canvas 规则私有化了。

## 5. 绿地重写落点（What if rewriting）

- 落点：**整体退役**（不建 CreationRun/不迁 `canvas/creationrun`；`PR13 docs/README.md §三`）。逐条语义去向：
  - 会话创建幂等/列表/详情 → Agent SDK 2.0 session/run（`docs/greenfield/02`/`03`）；
  - 创作 JSON 安全校验 + `safeConfig` 白名单 → `canvas` 输入守卫 / `task` 输入净化（需确认新仓是否有等价，**列入 L1 §8 ❓**）；
  - `CreationGuard`/epoch/45s lease → Agent SDK run lease（`RunLease`，新仓已有 HMAC/租约体系）或 Canvas 2.0 的写核；不再由 CP 的 45s 内存/DB lease 承担；
  - `prepareCreationTask` + 报价 → `task` 的 `SubmitForPrincipal`/`QuoteTask`（TSK-01/05）；
  - `creationHash` 的稳定摘要 → 若需要，由 `canvas` 域定义 `documentHash`；`QuoteHash` 由 `task`/`billing` 定义。
- 保留（给新流程的回归用例）：1MB/密钥扫描；同 `clientKey` 幂等；`execute` 的 `TaskID` 指针一次性；同 `ItemKey` 同 hash 回放。
- 最小测试：含 `apiKey` 非空 / `data:` / 签名 URL 的 state 被拒；`clientKey` 不同内容冲突；guard 过期/epoch 不符拒；报价过期后 execute 拒。

## 6. 证据

- `backend/internal/creationplatform/application/application_legacy_1.go:59-140` — 错误映射、哈希、guard、JSON 校验。
- `backend/internal/creationplatform/application/application_legacy_1.go:141-223` — 创建/读/列表/变更。
- `backend/internal/creationplatform/application/application_legacy_1.go:225-273` — safeConfig、准备任务（规格核对/渠道/文本参考）。
- `backend/internal/creationplatform/application/application_legacy_1.go:274-293` — CreationRun 版报价哈希。
- `backend/internal/model/models_creation.go:6-34` — `CreationRun`/`CreationSubmission` 列语义（画布/状态/审批字段）。
- 圣经：`PR13 docs/README.md §三`；`PR13 docs/distilled/04-drama-workbench-ark-retired.md §3.3`。
