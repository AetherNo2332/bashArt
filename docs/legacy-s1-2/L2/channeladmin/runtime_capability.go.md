# `runtime_capability.go`

> 域：channeladmin · 角色：模型能力配置规范化委托 + 参考视频计费开关 + AutoDL 屏幕规格 + 思考配置归一 · 迁移判断：保留并重写（规则） · 代码量：约 79 行

## 1. 角色（承担什么）

渠道模型「能力配置（`ModelCapabilityConfig`）」相关的 runtime 方法：把能力/协议/模型名 + 输入配置交给 `generation.NormalizeModelCapabilityConfigWith` 规范化（其中思考配置走 `text.WireForProtocol`/`text.NormalizeConfig`，屏幕规格走 `ScreenSpecPort` 的 AutoDL 归一），提供 `normalizedChannelModelCapability` 读取路径、参考视频计费开关应用、模型名同步、以及把 `text.ValidationError` 映射为 400。

## 2. 业务逻辑（可验证的事实）

- ✅ `normalizeModelCapabilityConfigForModel(capability, protocolID, modelName, input, registries...)`（18-30）：取第一个 registry（可空）；调 `generation.NormalizeModelCapabilityConfigWith`，注入 `CapabilityNormalization{Registry, NormalizeThinking, NormalizeScreenSpec}`；`NormalizeThinking` 用 `text.WireForProtocol(protocolID, registry)` + `text.NormalizeConfig(value, wire, maxTokens)`；`NormalizeScreenSpec` 走 `normalizeAutoDLVideoScreenSpec`。
- ✅ `normalizedChannelModelCapability(channelModel, registries...)`（32-38）：把 channelModel 的 `Capability/ConfigJSON/Protocol/ProviderModelKey/ModelKey` 包成 `providercatalog.CapabilityRecord`，调 `providercatalog.NormalizedChannelModelCapability(record, normalizeFn, registries...)`。
- ✅ `applyChannelModelReferenceVideoBilling(item, enabled, capability, tiers)`（40-48）：`enabled != nil` 时写 `item.ReferenceVideoBilling`；**非 video 强制 `false`**；再 `validateReferenceVideoTierPrices(item.ReferenceVideoBilling, tiers)`（规则见 `runtime_tiers.go:306-335`）。
- ✅ `syncChannelModelNames(channel)`（50-52）：`repo.SyncChannelModelNames(channel.ID, time.Now())`（把启用模型的 `ModelKey` 同步回渠道 `ModelsJSON`）。
- ✅ `normalizeAutoDLVideoScreenSpec(profile, modelName)`（54-71）：`json.Marshal(profile)` → `ports.ScreenSpec.NormalizeVideoScreenSpec(raw, modelName)` → 严格解码为 `*generation.VideoCapabilityConfig`（nil → `ErrRuntimeUnavailable`）→ 返回。`adapters.ScreenSpecNormalizer` 用 `plugincenter` 读取官方 `autodl-comfyui.yingce-plugin` 包的工作流 manifest 并调 `generation.NormalizeAutoDLVideoScreenSpec`（`adapters/adapters.go:55-78`）。
- ✅ `normalizeThinking`（73-79）：`text.NormalizeConfig` 的 `*text.ValidationError` → 400 `kernel.BadAuthRequest(message)`；其它错误原样返回。
- ✅ 这解释了 `models.go` 保存时为何要求「模型能力配置规范化」：文本模型的 thinking 参数、视频的屏幕规格都依赖协议与模型名；规范化失败应 400。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime.go:36-40` 把它挂到 `legacy.deps.NormalizeCapabilityForModel`；`models.go` 保存/契约校验、`runtime_protocol_batch.go` 协议切换、`runtime_model_probe.go`、`runtime_catalog.go`/`catalog_application_1.go`、`runtime_exports.go`。
- 下游：`generation.NormalizeModelCapabilityConfigWith / ModelCapabilityConfig / VideoCapabilityConfig / ImageCapabilityConfig`、`text.WireForProtocol / NormalizeConfig / ValidationError`、`protocol.Registry`、`providercatalog`、`ports.ScreenSpec`。
- 02 边：`channeladmin → generation`（能力规范化）、`channeladmin → provider/text`（思考配置 wire 规则）、`channeladmin → protocol`（按协议取思考 wire）；这些是旧能力校验的跨域依赖，绿地分属 generation/protocol 的纯规则。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：channeladmin 为了「保存模型时校验能力配置」，直接 import `provider/text` 并依赖 `text.WireForProtocol`/`text.NormalizeConfig` 与 `generation.NormalizeModelCapabilityConfigWith`；能力规范化其实归 `generation`（PR13 §1.4「能力匹配与冻结」），渠道管理只需要校验结果。绿地应经 `api.Deps` 的窄接口（或 `generation/api` 暴露 `NormalizeCapability`）调用，而不是 import 内部。
- 病灶：AutoDL 屏幕规格经 `ScreenSpecPort` → `adapters.ScreenSpecNormalizer` → `plugincenter` 读本地插件包（`adapters.go:61-78`）；渠道保存因此隐含依赖 plugins 目录存在，缺失时 400「无法读取 AutoDL 工作流规格」——渠道管理的可用性被插件目录耦合。绿地若保留该规范化，应作为 `generation` 端口/数据驱动配置，失败降级策略需明确 ❓。
- 病灶：三种规范化（能力/思考/屏幕规格）由不同域拥有却挂在 `Runtime` 方法上；`normalizeModelCapabilityConfigForModel` 带可变 `registries ...*protocol.Registry`，`runtime.go:36` 绑定为无 registry 版本，而 `runtime_ports` 里又有 `protocolRegistry()`——两套取值路径。
- 可复用内核：能力规范化需要协议 + providerModelKey + registry；thinking 的非法配置映射为 400 而非 500；非视频不允许参考视频计费；`NormalizedChannelModelCapability` 按记录读取时用同一规范化入口（读与写一致）。

## 5. 绿地重写落点（What if rewriting）

- 落点：能力规范化归 `capability/generation`（纯规范化函数 + 可选 `api` 方法）；`channeladmin/channels` 在保存模型时调用 `api.Deps` 的 `NormalizeCapability` 窄端口或直接调用 `generation/api`（跨域只准 `→ 对方 api`）；`pricingtier` 拥有参考视频价格成对校验；`channels` 拥有「非视频 → false」的开关规则。
- 必须保留：按能力+协议+模型名规范化；thinking 校验错误 400；非视频不开参考视频；AutoDL 屏幕规格读能力配置的语义（若 W1 仍支持该协议/模型）。
- 必须改变：不 import `provider/text` 内部；不经 `Runtime` 转发；去 `normalizedChannelModelCapability` 双路径；AutoDL 插件依赖改为 `generation` 端口。
- 最小测试点：文本 thinking 非法 → 400；未知模型/协议 → 规范化错误；视频参考视频价格成对；非视频开启被强制 false；屏幕规格桥被 mock 时规范化。

## 6. 证据

- `backend/internal/channeladmin/runtime_capability.go:14-38` — 能力规范化与读取路径。
- `backend/internal/channeladmin/runtime_capability.go:40-52` — 参考视频开关与模型名同步。
- `backend/internal/channeladmin/runtime_capability.go:54-71` — AutoDL 屏幕规格端口。
- `backend/internal/channeladmin/runtime_capability.go:73-79` — thinking 校验错误映射。
- `backend/internal/channeladmin/adapters/adapters.go:55-78` — ScreenSpec 实现（plugincenter 依赖）。
- `backend/internal/channeladmin/models.go:157-166` — 能力校验调用点。
