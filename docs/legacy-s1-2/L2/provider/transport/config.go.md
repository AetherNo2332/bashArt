# `transport/config.go`

> 域：provider · 角色：生成配置解析（渠道/模型/密钥/价格档/媒体传输/SSRF） · 迁移判断：收敛合并 · 代码量：约 187 行

## 1. 角色（承担什么）

`ConfigResolver`：把 `generation.Config`（可能只有 BaseURL 或 ChannelID）解析成可执行配置——校验出站 URL、规范化出站 header、查系统渠道与已授权渠道模型、合并 APIFormat/协议/密钥、解析价格档对应上游模型键、回写模型能力（text）、应用媒体传输策略。它是一整套“配置解析用例”，旧仓放在 transport，并依赖 `outbound`、`protocol`、`providercatalog`、`tools/workflow`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`ConfigStore` 四方法：`SystemChannel`、`ChannelModelByKey`、`ChannelModels`、`ChannelMediaTransport`（`config.go:17-22`）；`ConfigResolver{Store, Registry func() *protocol.Registry, Normalize}`（`:23-27`）。
- ✅ 沿用：`Resolve(config)`（`:38-117`）：
  1. `Ready()` 失败 → `ErrExecutionUnavailable`；`outbound.NormalizeOutboundHeadersForAPI(config.Headers)` 规范化/拒绝非法头，失败即返回（`:39-46`）；
  2. RunningHub 接口且 BaseURL 空 → 默认 `https://www.runninghub.cn`（`:47-49`）；
  3. `channelID = trim(ChannelID)`，为空则 `SystemChannelIDFromBaseURL(BaseURL)`；仍为空 → 仅 `outbound.ValidateOutboundURLForAPI(BaseURL)` 后原样返回（自定义 base 路径，`:50-59`）；
  4. 从 Store 取 `SystemChannel(channelID)`，失败 → “系统渠道不存在或已停用”（`:60-63`）；
  5. `modelKey = trimPrefix("models/", ChannelModelKey)`，空则取 `requestedModel = trimPrefix("models/", Model)`，仍空则 `defaultProviderChannelModelKey(channel)`（`:64-74`）；
  6. 对 `channel.BaseURL` 做 `ValidateOutboundURLForAPI`（SSRF 校验，`:75-77`）；
  7. 写回 `ChannelID`、`APIFormat=channel.APIFormat`；按 `(channel.ID, modelKey)` 查 `ChannelModelByKey`，失败 → “当前系统渠道未授权该模型”（注释：`ModelsJSON` 只是旧目录缓存，**唯一授权来源是已启用 `channel_models` 记录**）（`:78-85`）；
  8. `channelModel.Protocol == ""` → “当前模型尚未配置请求协议”（`:86-88`）；
  9. 若 `NormalizeCapability(channelModel.Capability)=="text"` → 从渠道模型重新归一化 `config.CapabilityConfig`，失败 → `kernel.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")`（注释：admission 会剥掉客户端 capability，必须恢复权威 text 契约再解析 thinking）（`:89-96`）；
  10. `provider.ResolvePriceTierProviderModel(...)` 解析价格档上游模型键（`:97-100`）；
  11. 回写 `InterfaceType=channelModel.Protocol`、`APIFormat=ChannelAPIFormatForProtocol(...)`、`BaseURL`、`APIKey`、`SecretKey`、`Headers=ParseOutboundHeadersJSONForAPI(channel.HeadersJSON)`（`:101-109`）；
  12. `applyProviderMediaTransport`（`:110-112,139-158`）：读渠道媒体传输，解码渠道模型 `CapabilityConfigJSON.MediaTransport`，`NormalizeReferenceMediaTransport` 后 `ResolveReferenceMediaTransport(channelTransport, modelTransport)` 写入 config（模型覆盖渠道）；
  13. 回写 `ChannelModelKey=modelKey`、`ProviderModelKey`、`Model = FirstNonEmpty(providerModelKey, channelModel.ProviderModelKey, modelKey)`（`:113-116`）。
- ✅ 沿用：`defaultProviderChannelModelKey`：优先 `ChannelModels(channel.ID,false)` 的第一个 `ModelKey`；否则解析 `channel.ModelsJSON`（`[]string`）经 `UniqueNonEmpty` 取第一个；都没有 → “系统渠道未配置可用模型”（`:119-137`）。
- ✅ 沿用：`SystemChannelIDFromBaseURL`：依次找 `/api/ai/system/`、`/api/` 的**最后一个**匹配；取其后段、去首尾 `/`、截到 `?`/`#`；若含 `/` 则跳过本次匹配；去空白；忽略保留词 `v1,v1beta,v2,v3,plan,ai`；否则作为渠道 ID 返回；找不到返回空（`:160-187`）。
- ❓ 待确认：`defaultProviderChannelModelKey` 回退解析 `ModelsJSON` 与“ModelsJSON 不能代表可执行模型”的注释自相矛盾——仅用于“未指定 modelKey 时猜第一个”；绿地若不保留该回退需确认老调用。`Registry` 是返回 registry 的函数字段（`func() *protocol.Registry`），与全局注册表组合；`ChannelMediaTransport` 错误直接透传。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation.ConfigResolver` 端口由本类型实现（`generation_ports.go:8-13,92`）；bootstrap 装配并经 generation 运行时调用；`transport/video.go`、`transport/client.go` 等消费解析后的 config。
- 下游：`ConfigStore`（渠道/渠道模型/媒体传输 store）、`outbound`（header 规范化、URL 校验）、`protocol.Registry`、`providercatalog`、`provider.ResolvePriceTierProviderModel`、`generation`（Config、能力归一化、ChannelAPIFormatForProtocol、媒体传输）、`kernel`、`tools/workflow`（RunningHub 判定）、`model`。
- 跨域边：`generation → transport.ConfigResolver → {channeladmin 渠道模型, outbound, protocol, providercatalog, tools/workflow}`；绿地里这是 `generation` 的“配置解析”用例，应由 generation 拥有，经 `channeladmin/api` 读模型、`provider/transport` 只拿解析结果。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：这是**整个生成配置解析用例**（渠道授权、密钥、价格档、能力、媒体传输、SSRF），却落在 `provider/transport`：它 import 了 `tools/workflow`、`outbound`、`protocol`、`providercatalog`、`model` 与 `generation`，transport 完全不是“传输”；`protocol/adapter.go` 注释都写明“凭据、出站安全、任务恢复归宿主”，配置解析同理应归 generation/task/assembly。
- 反例：`Registry func() *protocol.Registry` 函数字段 + 全局运行时取 registry，属于后置注入/隐式全局；`ConfigStore` 是 4 方法的宽接口，且直接出 `*model.ModelChannel`/`*model.ChannelModel` 持久化 DTO（与绿地 channeladmin api 的类型隔离相悖）。
- 反例：错误多为中文自由字符串（渠道不存在、未授权、协议未配置），调用方无法区分类型；直接读取 `channel.APIKey`/`SecretKey` 并写入 `generation.Config` 明文（在内存中，但配置对象随请求/日志流转的风险需绿地以不透明凭据端口处理）。
- 可复用内核（重要业务不变量）：**唯一授权来源是启用的 `channel_models` 记录**（ModelsJSON 只是缓存）；自定义 base URL 与系统渠道 URL 都要过 `ValidateOutboundURLForAPI`（SSRF）；出站 header 必须先规范化；`models/` 前缀归一；text 能力须从服务端权威配置恢复（不能信客户端）；价格档 `ResolvePriceTierProviderModel` 校验；模型媒体传输优先于渠道（`ResolveReferenceMediaTransport`）；`FirstNonEmpty(providerModelKey, channelModel.ProviderModelKey, modelKey)` 的最终模型键优先级；RunningHub 默认 BaseURL。

## 5. 绿地重写落点（What if rewriting）

- 落点：配置解析用例归 `capability/generation`（如 `generation/submission` 或 config 子包），渠道模型/媒体传输读取走 `capability/channeladmin/api` 端口，SSRF/header 规范化走 `foundation/outbound`；`capability/provider/transport` 只接收解析后的 `RequestSpec`（base URL、auth 头由调用方/transport 策略生成）并执行 `Fetch`（G5：`internal/` 禁 `net/http`，响应上限 64MB、超时 5m）。`tools/workflow` 的 RunningHub 特判属工具域适配，宜在 assembly 注入默认 base URL 或 generation 配置层按协议声明。
- 保留：10 步解析顺序与全部失败语义；唯一授权来源、SSRF 两处校验、header 规范化、models/ 前缀、价格档校验、text 权威能力恢复、媒体传输优先级、模型键优先级、SystemChannelIDFromBaseURL 规则。
- 改变：去掉 `Registry` 函数字段（改显式只读 registry 值）；store 收窄为 channeladmin api 端口、不出持久化 DTO；错误用 `api/errors.go` 哨兵；凭据以不透明结构传给 transport 的 auth 策略，不散落在 Config。
- 最小测试点：自定义 base 与系统渠道两路径；未授权模型拒绝；协议缺失拒绝；text 能力服务端恢复；价格档失效/不一致；媒体传输模型覆盖渠道；models/ 前缀；SystemChannelIDFromBaseURL 保留词与多段路径；SSRF/header 非法拒绝。

## 6. 证据

- `backend/internal/provider/transport/config.go:17-37` — Store 宽接口、Resolver 字段、归一化入口。
- `backend/internal/provider/transport/config.go:38-117` — `Resolve` 全流程（含 SSRF `:55,75`、授权 `:80-85`、text 能力 `:89-96`、价格档 `:97-100`）。
- `backend/internal/provider/transport/config.go:119-137` — 默认模型键回退与 `ModelsJSON` 解析。
- `backend/internal/provider/transport/config.go:139-158` — 媒体传输合并。
- `backend/internal/provider/transport/config.go:160-187` — `SystemChannelIDFromBaseURL`。
- `backend/internal/provider/transport/config.go:6-14` — import `outbound`/`protocol`/`tools/workflow` 等（transport 非纯传输的证据）。
