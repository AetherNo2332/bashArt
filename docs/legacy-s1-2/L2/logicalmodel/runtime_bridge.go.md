# `runtime_bridge.go`

> 域：logicalmodel · 角色：Runtime 到 generation/渠道/任务/审计/估费的桥接函数 · 迁移判断：仅作反例 · 代码量：约 147 行

## 1. 角色（承担什么）
把 `Runtime` 的依赖桥接到别的域：`normalizeConfig`/`normalizedChannelModelCapability`/`channelModelCapabilitySpec`/`channelModelDefaultOptions`（能力归一化）；`runtimeCapabilities`（实现 `CapabilityPort`）；`domainService`；`taskValidator`/`validateTaskCapability`（借 `generation.TaskValidator` 校验任务载荷并原地替换）；`protectTaskSecrets`（加密/脱敏任务输入）；`resolveSystemChannelModelSelection`（调 `Access.ResolveSelection`）；`estimateTaskBilling`；`createDirectTaskAttempt`；`appendAdminAudit/newAdminAuditEvent`。全是“转接”。

## 2. 业务逻辑（可验证的事实）
- ✅ 能力归一（`:13-43`）：`normalizeConfig` 把 config JSON 序列化 → `deps.NormalizeCapability` → 解回 `*generation.ModelCapabilityConfig`；`normalizedChannelModelCapability` 构造 `providercatalog.CapabilityRecord` 后调 `providercatalog.NormalizedChannelModelCapability`；`channelModelCapabilitySpec`/`channelModelDefaultOptions` 桥到 `source.go`。
- ✅ `runtimeCapabilities`（`:45-69`）：`NormalizeSpec`/`DecodeSpec` → `generation`；`DecodeDefaults` → `DecodeLogicalDefaults`；`SpecForChannelModel`/`DefaultsForChannelModel` → 桥函数；`ProjectImageSpec` → `EffectiveImageParameterSpec`。
- ✅ `taskValidator`（`:73-84`）：`generation.TaskValidator{Lookup: 渠道+key→渠道模型; Normalize/ValidateThinking/ValidateWorkflow: deps}`；`validateTaskCapability`（`:86-96`）把整个 input 序列化给 validator 再**用 validator 返回的 JSON 原地替换 input**（`replaceRuntimeInput` 先删后写），即使校验失败也可能已替换输入。
- ✅ `protectTaskSecrets`（`:112-124`）：序列化 input → `deps.ProtectTaskSecrets` → 非空则替换 input → 返回原错误。
- ✅ `resolveSystemChannelModelSelection`（`:126-141`）：`a.ResolveSelection(raw, kind, operation)`；a 或回调 nil → `ErrRuntimeUnavailable`；非空结果原地替换。
- ✅ `estimateTaskBilling`（`:143-149`）：序列化 → `deps.EstimateTaskBilling(user, raw, capability)`；失败返回 `TokenEstimate{Err:e}`。
- ✅ `createDirectTaskAttempt` → `deps.CreateDirectAttempt(t)`；`appendAdminAudit`/`newAdminAuditEvent` 序列化 meta 后转 `deps.AppendAudit/NewAudit`。
- 没有独立业务规则；价值在于揭示 `logicalmodel` 如何被旧 Host 反向依赖。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_attempts.go`（切线的 `validateTaskCapability/protectTaskSecrets`、`createDirectTaskAttempt`、`estimateTaskBilling`）、`runtime_router.go`（能力规格/默认值）、`runtime_management.go`（审计）、`runtime_quote.go`（`resolveSystemChannelModelSelection`、`validateTaskCapability`）、`runtime_catalog.go`（默认值）。
- 下游：`generation`（`DecodeModelCapabilityConfig`、`TaskValidator`）、`providercatalog`、`protocol.Registry`、`kernel`、`billing`、`model`；`deps` 中的任务/加密/凭证函数。
- 跨域边：这张桥就是旧包跨域边的清单：generation、channeladmin（渠道事实）、task（校验/选择/attempt）、billing（估费）、audit、secrets。绿地应按域拆回各自 api；`logicalmodel` 只保留 `catalog/routing/group/attempts` 的窄端口。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`CapabilityPort` 把能力规则抽象为端口，方向正确；`TaskValidator` 重校验后返回规范化 input（能力参数归一）以保证“路由匹配与最终发送一致”。
- 反面 1：**bridge 文件本身就是边界失守的证据**：logicalmodel 负责加密任务输入、调用 task validator、调 task selection、创建直连 attempt、写审计；这些都不是模型目录/选路职责。
- 反面 2：`replaceRuntimeInput` 先清空再填，若解码失败会留下空 map；`validateTaskCapability` 在校验失败时仍替换（`next` 可能已生成），调用方可能拿到被改写的 input 同时收到错误——副作用与错误语义混杂。
- 反面 3：多次 `json.Marshal/Unmarshal` 往返（能力 config、input、audit meta），性能与精度（数字转字符串）风险；`Raw` 设计放大此问题。
- 反面 4：依赖注入是函数字段（`NormalizeCapability`、`ProtectTaskSecrets`、`EstimateTaskBilling`、`CreateDirectAttempt`、`AppendAudit`、`NewAudit`…）而非角色接口，没有编译期契约。
- 删除测试：删除本文件业务不消失；它只是把别的域的能力接到旧 Runtime 上。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。按职责归位：
  - 能力规格/默认值：`channeladmin/api`（渠道能力事实）+ `logicalmodel/catalog`（revison 合同）；`generation` 只做提交规格校验；
  - 任务输入校验/脱敏/加密：`task`/`generation` 的 Preflight；
  - 任务选择与 attempt：`task` 提交编排 + `logicalmodel/attempts`（纯状态机/store CAS）；
  - 估费/报价：`billing.Quoter`；审计：`audit.Recorder`。
- 要保留的语义：能力参数以服务端规范化结果为准（路由匹配与请求一致）；校验失败不产生副作用；审计、密文不泄漏。
- 必须改变的做法：不提供 `protectTaskSecrets`/`taskValidator`/`ResolveSelection` 这些桥；端口为角色接口而非函数集合（G4）；不做 map 原地替换。
- 最小测试点：能力参数校验后请求与路由匹配使用同一参数；校验失败 input 不变；无跨域 bridge import（G2 守卫）。

## 6. 证据
- `backend/internal/logicalmodel/runtime_bridge.go:13-69` — 能力归一与 `CapabilityPort` 实现。
- `backend/internal/logicalmodel/runtime_bridge.go:73-110` — task validator 与 input 原地替换。
- `backend/internal/logicalmodel/runtime_bridge.go:112-149` — 密文保护、selection、估费。
- `backend/internal/logicalmodel/runtime_bridge.go:151-169` — 直连 attempt 与审计。
- `backend/internal/logicalmodel/runtime_ports.go:124-162` — 这些桥对应的函数字段。
