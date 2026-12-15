# `application/generation_runtime_rules.go`

> 域：creationplatform · 角色：`GenerationRequest` → 任务意图映射、`SubmitResolved` 幂等提交、报价/费用授权、`PlatformSubmission` 记录 · 迁移判断：改判修订 · 代码量：约 248 行

## 1. 角色（承担什么）

`GenerationRuntime` 的核心业务：`platformTaskRequest` 把平台合同转成 task 输入（参数白名单、文本选项、参考物化、视频操作）；`SubmitResolved` 是 workbench/drama/task 自提交的入口（查 CP 幂等→准备→提交→并发回放）；`PrepareSubmission/QuoteFor/applyCostAuthorization/quoteFor` 实现 `/platform/v1` 的提交与报价；`platformSubmissionRecord` 构造旧 `PlatformSubmission` 行。它是 TSK-01/02/05、GEN-01/02/03 的旧实现集散地。

## 2. 业务逻辑（可验证的事实）

**`platformTaskRequest(userID, req)`（`:13-63`）**：
- `config := {}`；若 `req.Model.LogicalModelID == ""` → `config["channelId"]=trim(req.Model.ChannelID)`、`config["model"]=trim(req.Model.ModelKey)`；逻辑模型则留空让预检填。
- 默认 `textOptions := {"stream": true}`（文本默认流式，供 SDK 从 `/tasks/:id/text-deltas` 续读，`:20-21`）。
- 遍历 `req.Parameters`（`:22-37`）：
  - `text` + `maxTokens` → `textOptions["maxOutputTokens"]=value`；
  - `text` + `stream` → `textOptions["stream"]=value`；
  - `text` + `systemPrompt` → `config["systemPrompt"]=configOptionValue(value)`；
  - 若 `generation.IsCapabilityOptionFor(capability, generation.CanonicalModelOptionName(capability,key))` → `config[canonical]=configOptionValue(value)` 且 `options[canonical]=value`；
  - **否则 → `invalid_request` “不支持的生成参数：<key>”**（严格白名单，未知参数拒，不忽略）。
- `metadata := {"source":"creation_platform","application":req.Business.Application}`；`input := {"mode":capability, "prompt":trim(req.Prompt), "config":config, "metadata":metadata}`（`:38-42`）。
- 若逻辑模型且 `len(options)>0` → `input["capabilityOptions"]=options`（`:43-45`）；text → `input["textOptions"]=textOptions`（`:46-48`）。
- `references.MaterializeReferences(userID, req.Capability, req.References, input, metadata)`（`:49-51`）。
- `operation := trim(req.Operation)`；video → `metadata["videoEditOperation"] = DeriveOperation(Video, operation, req.References)`（`:52-57`，GEN-01 的旧调用点）。
- 返回 `taskIntent{TaskRequest{Type: TaskType(Capability), Operation, Prompt(trim), Model: trim(ModelKey), LogicalModelID, TraceID}, Input: input}`（`:58-62`）。注意 `Input` 里没有 `ProjectID`（由调用方补）；`Business` 只进 metadata，不进 task 归属字段。

**`adapterApplication`（`:65-70`）**：`"tasks"` 原样放行，否则 `NormalizeApplication`（多一个白名单值）。

**`SubmitResolved(in)`（`:76-110`）**：
- `ready()`；`adapterApplication(in.Business.Application)`；
- `key := trim(in.Key)`；空 → `"auto:"+kernel.NewID()`（**自动键 = 一次性，不可重放**，`:84-87`）；
- `fingerprint := submissionFingerprint(in)`；
- `lookup := core.ExistingSubmission(user, application, key, fingerprint)`；命中或 err → `replayedTask`（`:92-97`）；
- `prepareSubmission(in)` → `commitSubmission(in, task, order, ResolvedSubmissionRecord(in, application, key, fingerprint))`；
- 出错 → `replayConcurrentWinner(lookup, err)`：同键并发赢家回放（同指纹）或返回冲突，否则 `PlatformError(cause)`；
- 成功 → `taskOutput(*task), replayed=false`（`:109`）。
- `replayedTask`（`:112-121`）：`replay==nil` 返回 err；否则 `store.TaskForUser(user, replay.Snapshot.TaskID)` 返回任务行 + `replayed=true`。

**`ResolvedSubmissionRecord(in, application, key, fingerprint)`（`:123-130`）**：构造旧 `PlatformSubmission`：`UserID/Application/IdempotencyKey/Fingerprint/Capability`（`taskmod.CapabilityFromTaskType(in.Request.Type)`）、`BusinessJSON`、`ProjectRef/ObjectType/ObjectID/OperationID`。**`Capability` 从任务类型反推**（`canvas_video→video` 等）——类型命名与能力枚举耦合（TSK-03 的又一理由）。

**`PrepareSubmission(caller, application, req)`（`:132-144`）**：`preparePlatformTask` → `applyCostAuthorization` → `commitPlatformTask`（带 `platformSubmissionRecord`）→ 返回 `task.ID`。

**`QuoteFor(caller, req)`（`:146-153`）**：`preparePlatformTask` → `quoteFor`；不冻结、不落库、不派发。

**`applyCostAuthorization(req, task, order)`（`:155-183`）**：
- 若 `req.Cost.MaxMicrocredits != nil`：`limit=*Max`；`amount=order.Amount`（无 order → 0）；`!WithinCostLimit(amount,&limit)` → `cost_limit_exceeded` “报价超过授权的费用上限，尚未创建任务或冻结费用”；否则 `order.ChargeLimitSet/Microcredits=limit`（有 order 时）并 `task.AuthorizedChargeMicrocredits=limit`（`:158-171`）。
- 若 `req.Cost.QuoteHash` 非空：重算 `quoteFor`；`quote.QuoteHash != trim(req.Cost.QuoteHash)` → `quote_expired` “报价已失效，请重新报价确认”（`:172-182`）。
- 注意：`order==nil` 且给了上限 → `amount=0` 通过并把 `task.AuthorizedChargeMicrocredits` 设上限（免费任务也记录授权上限）；`order.ChargeLimit*` 不设（无 order）。❓ 免费任务是否需要 authorize 上限语义，绿地 `task` 需定义。

**`quoteFor(req, task, order)`（`:185-198`）**：`signature = store.PlatformPriceSignature(task, trim(req.Model.ChannelID), trim(req.Model.ModelKey))`；`PricingFacts{ModelLabel: task.Model}`；有 order 时填 `HasOrder/BillingMode/Quantity/Amount`；`BuildQuote(req, signature, pricing, time.Now())`。

**`preparePlatformTask`（`:200-207`）**：`platformTaskRequest` → `prepareResolvedTask`。
**`prepareResolvedTask`（`:209-225`）**：marshal `taskReq.Input` → `prepare.PrepareCreationTask(userID, wire, nil, "")`；`PlatformError`；`Task==nil` → `ErrApplicationUnavailable`；返回 `task, order`。
**`platformSubmissionRecord`（`:227-238`）**：`UserID/Application/IdempotencyKey(trim)/Fingerprint(req.Fingerprint())/Capability(string(req.Capability))/BusinessJSON/ProjectRef/ObjectType/ObjectID/OperationID`；`MaxMicrocredits != nil` 时 `MaxChargeSet=true, MaxChargeMicrocredits=*`。
**`replayConcurrentWinner`（`:240-248`）**：lookup；有回放/err 则返回；否则 `PlatformError(cause)`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation_runtime.go`（`PrepareSubmission`/`QuoteFor`/`SubmitResolved`/`PlatformTaskRequestRaw`）；`gateway.go`（`Service.Submit` → `PrepareSubmission`；`Quote` → `QuoteFor`；`Models` → `ModelCatalogFor`）；`workbench.go:46`（`SubmitResolved`）；`drama/platform_task_adapter.go:49`（`SubmitResolved`）；`adapters/task_ports.go:91`（task 自身 `SubmitResolved` 桥）。
- 下游：`generation`（`IsCapabilityOptionFor`/`CanonicalModelOptionName`/`DeriveOperation`/`TaskType` 经 operation）、`references.go`（`MaterializeReferences`）、`rules.go`（`BuildQuote`/`Fingerprint`/`WithinCostLimit`）、`store`（`PlatformPriceSignature`/`TaskForUser`/`PlatformSubmissionForTask`）、`task`（`CapabilityFromTaskType`）、`kernel`、`model`。
- 跨域边：`creationplatform/application → generation`（参数/能力/操作）、`→ task`（类型/能力/准备/提交）、`→ logicalmodel`（价格签名）、`→ billing`（订单/费用上限）、`→ workbench/drama`（经 `SubmitResolved`）。绿地：参数映射 → `generation/submission` + `task/intake`；`applyCostAuthorization` 的“报价上限/签名校验” → `task` 的 `QuoteTask`/`SubmitForPrincipal` Preflight（billing 报价）；`SubmitResolved` 退役；`platformSubmissionRecord` 合并入 `task_idempotency`（TSK-02）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用（业务精度）：① 参数严格白名单（未知参数拒）；`maxTokens→maxOutputTokens`、`systemPrompt` 进 config、`text` 默认 `stream=true`；② 逻辑模型才写 `capabilityOptions`；③ 视频 `videoEditOperation` 元数据；④ 费用上限校验（`amount > max` 拒）与 `quoteHash` 过期（409）；⑤ 并发同键回放赢家、异指纹冲突；⑥ 空 `Key` 自动生成一次性键（不可重放）需显式声明；⑦ `PlatformSubmission` 字段映射（供 TSK-02 合并 `task_idempotency` 参照：`application, business_ref, max_charge_set, max_charge_microcredits, fingerprint, capability`）。
- 反例：`SubmitResolved` 与 `Service.Submit` 两条提交路径、两套幂等查找（`core.ExistingSubmission` vs `task.TaskIdempotency`）、两套指纹（`GenerationRequest.Fingerprint` vs `submissionFingerprint`→task 指纹）；`platformTaskRequest` 把 `Business.Application` 只放 metadata，而归属又作为幂等键的一部分（application 字符串既是标签又是作用域）；`Capability` 从任务类型字符串反推（`CapabilityFromTaskType`）是逆映射的脆弱点；`applyCostAuthorization` 对免费任务（order nil）设 `AuthorizedChargeMicrocredits` 但订单无上限。
- 反例：`platformSubmissionRecord` 与 `ResolvedSubmissionRecord` 各自构造同一张表的不同字段（一个 `Capability=string(req.Capability)`，一个 `CapabilityFromTaskType`）；同一张 `platform_submissions` 被两条路径写，字段口径不同。

## 5. 绿地重写落点（What if rewriting）

- 落点：**整体拆散/退役**：
  - 参数映射（`platformTaskRequest`）→ `capability/generation/submission`（能力/选项校验）+ `task/intake`（组装 `Intent`/`Prepared`）；
  - 提交（`SubmitResolved`/`PrepareSubmission`）→ `capability/task/intake.SubmitForPrincipal`（TSK-01）；`PlatformSubmission` 的价值字段 → `task_idempotency`（TSK-02：`application/business_ref/max_charge_set/max_charge_microcredits`）；
  - 报价（`QuoteFor`/`applyCostAuthorization`/`quoteFor`）→ `task.QuoteTask`（TSK-05）+ `billing.Quoter`（纯函数）+ `logicalmodel`（价格档/路由）；`quoteHash`/过期语义如保留由 task 定义；
  - `CapabilityFromTaskType` 的逆映射 → 删除（`TypeForCapability` 单向唯一来源，TSK-03）。
- 保留（验收点）：未知参数拒；文本默认流式/`maxTokens` 映射；视频操作元数据；费用上限/报价过期；同键回放与异指纹冲突；空 key 一次性语义。
- 最小测试：未知参数→`ErrInvalid`；`amount == max` 通过、+1 拒；`quoteHash` 不匹配→`ErrQuoteExpired`；同键并发只建一任务；同键异指纹→`ErrFingerprintMismatch`；自动 key 不产生可回放记录。

## 6. 证据

- `backend/internal/creationplatform/application/generation_runtime_rules.go:13-63` — `platformTaskRequest` 的参数/参考/操作映射。
- `backend/internal/creationplatform/application/generation_runtime_rules.go:65-130` — `adapterApplication`、`SubmitResolved`、`ResolvedSubmissionRecord`。
- `backend/internal/creationplatform/application/generation_runtime_rules.go:132-198` — 提交/报价/费用授权/报价重算。
- `backend/internal/creationplatform/application/generation_runtime_rules.go:200-248` — 准备、`PlatformSubmission` 记录、并发回放。
- `backend/internal/creationplatform/rules.go:44-57,69-88` — `BuildQuote`/`QuoteHash`/`WithinCostLimit` 规则。
- `backend/internal/creationplatform/application/generation_runtime.go:56-70` — `submissionFingerprint` 的第三套指纹。
- 圣经：TSK-01/02/05、GEN-01/02/03（`04-slice2-w1bc-spec.md §1.4, §2.1`）。
