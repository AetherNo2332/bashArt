# `contract.go`

> 域：creationplatform · 角色：平台根合同（请求/报价/快照/事件类型 + 结构校验 + 指纹） · 迁移判断：收敛合并 · 代码量：约 334 行

## 1. 角色（承担什么）

旧壳对外/对内的唯一数据合同：`GenerationRequest`、`Quote`、`TaskSnapshot`、`TaskEvent`、`BillingAggregate`、`ModelCatalog` 等全部类型都在这里，附带与平台状态无关的 `Validate` 和幂等 `Fingerprint`。它本身不访问存储，只定义“一次提交长什么样、一次读取能看见什么”。是 `/api/platform/v1`（handler/creation_platform.go）与各业务适配器的共同语言。

## 2. 业务逻辑（可验证的事实）

- ✅ `ContractVersion = 1`，请求必须显式声明且 `Validate` 只接受 1（`contract.go:17,90-92`）。
- ✅ 能力只有 `text|image|video|audio` 四种（`:22-35`）；`Capability.Valid` 是旧包第二份能力白名单（CPDT-04），绿地由 `generation` 归一化成唯一来源。
- ✅ 模型选择二选一：要么只给 `logicalModelId`，要么同时给 `channelId + modelKey`；混用或都不给一律 `invalid_request`（`:96-103`）。
- ✅ `GenerationRequest.Validate` 的硬边界：`prompt` 去空白后非空；`idempotencyKey` 去空白后 1..160 字符（`maxIdempotencyKeyLength=160`，`:85,107-110`）；`business.application` 非空；`cost.maxMicrocredits` 不可为负（`:114-116`）；每个参考素材 `resourceId` 非空且 `kind ∈ {image,video,audio}`（`:117-126`）。
- ❓ 合同**不校验** `ReferenceResource.Role` 的取值，只在校验失败里检查 kind（`:117-126`）；`role` 原样透传，`mask/first_frame/last_frame` 的特殊语义全在下游 `references.go`/`operation.go` 里处理。绿地的 `generation/reference` 需要显式定义角色白名单（当前新仓按 “unknown custom role 保留” 处理）。
- ✅ 幂等指纹 `Fingerprint`：清空 `TraceID`、trim `IdempotencyKey` 与 `Prompt`，再对整份结构 `sha256(json)`（`:130-140`）。`encoding/json` 对 map 键排序，参数顺序不影响；`TraceID` 不参与（`:81-82`）。
- ⚠️ 指纹**包含** `Cost`（`quoteHash`/`maxMicrocredits`）与 `Business`（`:132-139`）：同一幂等键、同内容但换了报价签名或业务标签会被判 `idempotency_conflict`，而不是回放原任务。`contract.go` 注释只说 `TraceID` 不参与，未说明代价。
- ✅ `Quote` 金额单位是整数微积分（microcredits）；`Estimated` 只在 token 计费时为真（`rules.go:69-83`）；`QuoteHash` 绑定价格签名与规格（`:156-161`）。
- ✅ 三轴状态互不推导：`ExecutionState`（`queued/running/succeeded/failed/cancelled/uncertain`，`uncertain` 不属终态，`:163-178`）、`ResourceState`（`none/delivering/ready/failed`，`:180-187`）、`BillingState`（`free/reserved/running/settled/refunded/pending_review`，`:189-198`）。
- ✅ `BillingSummary` 区分冻结与实收：`ChargedMicrocredits *int64` 只在 `settled` 时给出，未知不填 0（`:200-207`）。
- ✅ 动作枚举只有 `cancel|retry|recover_media`，且“是否允许由服务端快照给出，SDK 不自行推断”（`:209-216`）。
- ✅ `TaskSnapshot.Revision` 单调递增供事件消费者丢弃旧状态（`:235-252`）；`EventPage.ResyncRequired` 表示游标已过期，需先读快照再续读（`:290-295`）；`EventQuery` 按任务或业务归属至少给一个（`:297-304`）。
- ✅ `BillingAggregate` 把冻结/实收/退款/待核对分列（`:306-315`），`CreditBalance` 分可用与冻结（`:317-321`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`handler/creation_platform.go`（HTTP 路由 10 条，`/api/platform/v1/*`）、`handler/platform_ports.go`（`Platform` 端口类型）、`service/aliases_types.go`、各业务适配器（`canvas`/`drama`/`workbench`/`shortplay`）引用其中的 `BusinessRef`、`ReferenceResource` 等。
- 下游：只 import 标准库；`operation.go`/`rules.go` 等同包文件消费这些类型。
- 跨域边：`creationplatform` 合同 → `task`（提交/快照）、`generation`（能力/参考/操作）、`billing`（金额与状态）、`logicalmodel`（模型选择）；绿地把 `GenerationRequest` 拆成 `task/api.Intent` + `generation/api.ReferenceInput`，把 `TaskSnapshot` 交给 `task/api.TaskSnapshot`（见 L1 §5/§7）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 典型“一个包承载所有域词汇”的合同：报价（billing）、能力/参考（generation）、任务快照/动作（task）、目录（logicalmodel）全塞在一个 `contract.go`，导致任何一域改字段都要动整个壳。
- 可复用内核是“状态三轴分离 + 共享指针表达未知 + 服务端给出动作”的语义；危险点是**事件/游标/报价哈希这类 `/platform/v1` 专属外壳**混进内核，使拆除时很难判断哪些字段有人用。
- `Fingerprint` 把 `Cost`/`Business` 纳入，和 task 的 `TaskIdempotency` 指纹（按 `owner+consumer+target+key+intent`）不是同一口径（CPDT-02/03）。绿地只留 `task` 的唯一键与指纹，不再造第二份。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task/api`（`Intent`、`Submission`、`Handle`、`TaskSnapshot`/`Execution`/`Billing`/`Action`、`Quote`）；`capability/generation/api`（`ReferenceInput`、能力枚举）；`capability/billing/api`（金额/订单投影）。
- 保留：`prompt` 非空、幂等键 1..160、模型二选一、参考 kind 白名单、微积分整数、状态三轴与 `uncertain` 非终态、“未知不填 0”。删除：`ContractVersion`、`QuoteHash` 外部报价合同、`TaskEvent`/`EventPage`/`EventQuery`/`BillingAggregate`/`ModelCatalog`（后两者归目录/账单读面，事件流是否保留见 L1 §8 ❓）。
- 必须改变：幂等指纹交给 `task/intake` 单一实现，不再由调用方自算；`Capability.Valid` 删除，能力归一由 `generation` 唯一负责。
- 最小测试：同键同内容回放、同键改 `prompt`/`model`/`maxCharge` 冲突；`uncertain` 不接受且不自动重试；`BillingSummary` 未结算时 `charged` 为空。

## 6. 证据

- `backend/internal/creationplatform/contract.go:16-35` — 版本与能力枚举。
- `backend/internal/creationplatform/contract.go:85-128` — 幂等键上限与结构校验规则。
- `backend/internal/creationplatform/contract.go:130-140` — 指纹范围。
- `backend/internal/creationplatform/contract.go:163-216` — 三轴状态、账单摘要与动作枚举。
- `backend/internal/creationplatform/contract.go:235-321` — 快照/事件/汇总/目录形状。
- 相关：`backend/internal/handler/creation_platform.go:17-155`（10 条路由）；`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §4（合同根 1059 行整体删除）。
