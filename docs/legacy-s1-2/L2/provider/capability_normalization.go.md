# `capability_normalization.go`

> 域：provider · 角色：模型能力归一化兼容门面 + 注入 · 迁移判断：收敛合并 · 代码量：约 41 行

## 1. 角色（承担什么）

三层薄包装，把 `generation.NormalizeModelCapabilityConfigWith` 暴露给 `provider` 的调用方（bootstrap、migration、channeladmin 测试替身），并注入两个 provider 侧依赖：文本思考配置归一化器、视频 screenSpec 归一化器。属于旧架构的“兼容转接/桥”层，不是独立业务策略。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`NormalizeModelCapabilityConfig(cap, protocolID, input)` 是不带 modelName 的便捷入口；`...ForModel` 可传 `modelName` 与可选 `*protocol.Registry`（只取第一个 registry，多余被忽略，`capability_normalization.go:12-21`）。
- ✅ 沿用：真正算法在 `generation.NormalizeModelCapabilityConfigWith`；本文件只组装 `generation.CapabilityNormalization{Registry, NormalizeThinking, NormalizeScreenSpec}`（`:24-34`）。
- ✅ 沿用：`NormalizeThinking` 调 `text.NormalizeConfig(value, text.WireForProtocol(id, registry), max)`；若返回 `*text.ValidationError`，转成 `kernel.BadAuthRequest(validation.Message)`（HTTP 400 语义），不再透传 `text` 包错误类型（`:26-32`）。
- ✅ 沿用：`NormalizedChannelModelCapability(item *model.ChannelModel, ...)` 把 `ChannelModel` 转成 `providercatalog.CapabilityRecord{Capability, ConfigJSON, Protocol, ProviderModelKey, ModelKey}` 再委托 `providercatalog.NormalizedChannelModelCapability`；`item == nil` 时传 nil record（`:35-41`）。
- ❓ 待确认：`screenSpec` 为 nil 时 `NormalizeScreenSpec` 也传 nil，视频能力归一化能否在缺 screenSpec 的调用方（如 `NormalizeModelCapabilityConfig` 便捷入口）安全退化，需核对 `generation` 内部对 nil 的处理。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/generation_runtime.go:163`、`cmd/internal/modelmigration/service.go:48`（迁移）、以及旧测试替身；`provider/transport/config.go:36` 的 `NormalizedChannelModelCapability` 也间接走这里。
- 下游：`generation`（归一化算法与全部 DTO）、`protocol.Registry`、`text`（思考配置）、`kernel`（错误分类）、`model`（ChannelModel）、`providercatalog`（能力记录解析）。
- 跨域边：这是一条 `provider → generation/model/text/providercatalog/kernel` 的全向桥；绿地的能力归一化应由 `generation` 自己拥有，协议特化（thinking 线格式）由 `protocol`/`provider` 的显式适配器提供，不能再靠 provider 包反向聚合。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：整个文件是“转发 + 注入”的薄壳，删掉它能力不会消失，只会让 `channeladmin`/bootstrap 直接调 `generation`；它存在的原因是旧仓 `channeladmin/runtime_capability.go:23` 与 `provider` 各自拼了一份归一化入口，形成**双轨归一化**（一处直接调 `generation`，一处经 `provider`），迟早漂移。
- 反例：`provider` 反向 import `generation` + `model` + `providercatalog` + `kernel`，`registry` 用可变参数且只取第一个，类型契约松散；`NormalizeThinking` 里把 `text.ValidationError` 映射成 `kernel.BadAuthRequest` 的 HTTP 语义，把错误翻译藏在适配域。
- 可复用内核：两步归一的顺序（provider 线格式先归一 → generation 做集合并校验）、`*text.ValidationError` 必须变成用户可读 400 而不是 500，这条错误语义值得保留；`CapabilityRecord` 的五字段形状是能力配置解析的事实输入。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation`（session/submission 的归一化子包，如 `capability/generation/capability/`）拥有唯一归一化入口；`capability/provider/<axis>` 只提供 `protocol` 侧的 thinking 线格式/规格解析，由 `generation` 通过显式依赖调用。旧的 `provider` 包装函数（`NormalizeModelCapabilityConfig*`、`NormalizedChannelModelCapability`）**不迁**。
- 保留：thinking 归一化失败 → 400 级可读错误；无 modelName 的便捷调用语义；`ChannelModel → CapabilityRecord` 的字段映射。
- 改变：去掉双轨入口与可变参数 registry；错误类型由 `generation/api` 或 `protocol/api` 定义，不在 provider 层转 `kernel`；不做跨 4 个包的桥。
- 最小测试点：thinking 非法值返回 400 类错误（不是 500）；空 capability/modelName 的归一化行为；`NormalizedChannelModelCapability(nil)` 不 panic。

## 6. 证据

- `backend/internal/provider/capability_normalization.go:12-21` — 三层入口与 registry 取值。
- `backend/internal/provider/capability_normalization.go:24-34` — 注入 `Registry`/`NormalizeThinking`/`NormalizeScreenSpec` 及错误翻译。
- `backend/internal/provider/capability_normalization.go:35-41` — `ChannelModel` 到 `CapabilityRecord` 的映射。
- `backend/internal/channeladmin/runtime_capability.go:23,37` — 另一条直接归一化路径（双轨证据）。
- `backend/internal/provider/transport/config.go:36` — `s.Normalize` 的复用点。
- `backend/internal/generation/capability_normalize.go:20` — 真正实现的归一化入口。
- `backend/internal/generation/capability_normalize.go` 内 `NormalizeModelCapabilityConfigWith` — 算法与校验归属。
