# `generation_ports.go`

> 域：provider · 角色：旧 generation 模式端口适配 + 旧协议选择/音频绑定/媒体恢复辅助 · 迁移判断：改判修订（端口上移） · 代码量：约 125 行

## 1. 角色（承担什么）

`provider/legacymedia` 反过来实现 `generation.LegacyDispatcher`：`Dispatch` 把 image/text/video/audio 四种旧模式分派给调用方注入的回调，`SelectLegacy` 决定哪些输入走旧模式。另含 `ValidateAudioBinding`、`PollingDeadline`、`RecoverProtocolMedia` 三个共享辅助。它是把“产品资格/模式选择/协议执行”三件事粘在一起的**端口适配文件**，是旧包反向依赖 `generation` 的入口之一。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Dispatch` 五字段：`ShouldUseLegacy`、`RunImage`、`RunText`、`RunVideo`、`RunAudio`，由组合根注入（`generation_ports.go:19-25`；`bootstrap/generation_runtime.go:257-286`）。
- ✅ 沿用：`ShouldUseLegacyMode` 无回调时返回 `false`（不接管）；`RunLegacyMode` 按 `input.Mode` 分发，对应回调为 nil 返回 `generation.ErrExecutionUnavailable`，未知模式报“不支持的生成模式”（`:27-59`）。`var _ generation.LegacyDispatcher = Dispatch{}` 编译期约束（`:125`）。
- ✅ 沿用：`SelectLegacy` 的旧模式条件只有两类：`Mode=="image"` 且 `InterfaceType==ChannelInterfaceOpenAIImage`；或 `Mode=="text"` 且（`AgentRequests != nil` 或调用方 `batchable(input)` 为真）。视频/音频**不经** `SelectLegacy` 选旧模式（`:61-78`）。`batchable` 由 `bootstrap` 注入 `ecommercePlanningBatchable`（`:258-261`）——产品资格外置为回调。
- ✅ 沿用：`ValidateAudioBinding`：当 `input.Metadata["resolvedCharacterVersions"]` 是**非空 `[]interface{}`** 时，要求 `resolvedCharacterVoiceKey` 非空且等于 `Config.AudioVoice`，否则报“角色配音缺少已解析的声音绑定”（`:80-91`）。注意该类型断言只认 `[]interface{}`，其他形态（如 `[]string`/`[]map`）直接跳过，属隐式 fail-open ❓。
- ✅ 沿用：`PollingDeadline(ctx)`：有 deadline 用 ctx 的，否则 `time.Now().Add(time.Hour)`（`:93-99`）。
- ✅ 沿用：`RecoverProtocolMedia` 的顺序：从 ctx 取 `generation.ExecutionFromContext` 的 effects → 若 `SuppressTransportEffects` 返回 `(nil,false,nil)`（抑制时视为未处理）→ 若 `RecoverMedia==nil` 返回 `(nil,true,ErrExecutionUnavailable)`（fail-closed）→ `json.Marshal(references)` → 调 `effects.RecoverMedia(ctx,config,mode,referencesRaw)` → 仅当无 err、handled、raw 非 nil 时用 `logicalmodel.DecodeStateJSON` 解码为 map（`:101-123`）。
- ❓ 待确认：`RecoverProtocolMedia` 的 `handled` 在效果缺失时返回 true+错误（把“未接线”当已处理失败），而抑制时返回 false；这是刻意区分“关闭副作用”和“端口缺失”，绿地需明确对应语义（圣经未直接规定此函数）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap/generation_runtime.go:257-286` 构造 `Dispatch`（RunImage/RunVideo/RunAudio → `r.legacy.*`，RunText 仍走旧文本执行，`ShouldUseLegacy` 注入 `ecommercePlanningBatchable`）；`generation/engine.go:135-151` 在声明式执行失败/不适用时调 `ShouldUseLegacyMode` 与 `RunLegacyMode`。
- 下游：`generation`（`Input/Config/ErrExecutionUnavailable/ExecutionFromContext/ExecutionProviderRequestID/WithExecutionRequestKind` 等）、`generation/polling` 之外的时间默认、`logicalmodel.DecodeStateJSON`、`model.ChannelInterfaceOpenAIImage`、`protocol.MediaReference`。
- 跨域边：`generation → provider/legacymedia`（LegacyDispatcher 端口）；`provider/legacymedia → generation/logicalmodel/protocol/model` 四条反向 import。`RecoverProtocolMedia` 还被 `task/application/generation_ports.go:137-139` 直接调用，形成 `task → provider/legacymedia`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（核心）：**端口实现放错包、import 方向倒挂**。`provider` 本应是纯协议/适配层，却 import `generation`、`logicalmodel`、`protocol`、`model` 并实现 `generation.LegacyDispatcher`，数据恢复还调 `logicalmodel.DecodeStateJSON`。这是圣经所说“generation 59 条 import 来源之一”（本包 13 个非测试文件全部 import `generation`）：`provider → generation` 让生成引擎无法独立演进，也迫使 `task/application` 直接 import provider 执行细节。
- 反例：`Dispatch` 把“模式分派 + 产品资格（ecommerce planning batchable）+ 回调注入”混在 provider 包里；`SelectLegacy` 用 `Mode == "image"` + `InterfaceType == OpenAI` 的硬编码判定旧模式，是四轴之前的“模式字符串”世界观，与绿地 `text/image/video/audio` 能力轴 + `protocolID` 显式装配冲突。
- 反例：`ValidateAudioBinding` 只识别 `[]interface{}` 一种 metadata 反序列化形态，且只挂在旧音频入口（`audio.go:23`）；换一种 metadata 构造方式即绕过。应改为强类型输入校验，绑定缺失一律拒绝。
- 可复用内核：`PollingDeadline` 的“调用方 deadline 优先、否则 1h”与圣经 1h 轮询超时一致；`RecoverProtocolMedia` 的“副作用抑制优先 → 端口缺失 fail-closed → 恢复失败不吞”顺序是真实业务精度；`ValidateAudioBinding` 的“有角色版本就必须有匹配声音键”规则（GEN 相关）应保留为强类型不变量。
- 结构：`var _ generation.LegacyDispatcher` 与 `Dispatch` 的 `generation.ErrExecutionUnavailable` 说明这是旧“Legacy 模式”兼容桥，而圣经已明确取消 `Legacy` 无绑定领取与旧引擎模式，绿地不应保留整个 Dispatch 面。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不落 `capability/provider`**。`Dispatch/SelectLegacy` 属旧 `generation` 执行器兼容桥，随旧 `LegacyDispatcher` 一并退役；如绿地仍需“声明式 vs 旧手写”分流，应由 `assembly` 中以显式 `protocolID → adapter` 的装配决定，不下沉为 provider 包职责。
- 上移/拆分：`ValidateAudioBinding` 的“角色配音绑定”应归 `capability/generation/submission`（或音频输入校验）的强类型规则，或归引用解析后的派生校验；`PollingDeadline` 并入 `capability/generation/polling` 的 1h 超时；`RecoverProtocolMedia` 的恢复语义应归 `capability/generation` 的媒体恢复端口（`task` 提供实现），不再由 provider 实现、更不 import `logicalmodel`。
- 必须改变：删掉 `bootstrap → legacymedia.Dispatch` 与 `task/application → legacymedia.RecoverProtocolMedia` 两条边；`provider` 不 import `generation`/`logicalmodel`/`model`；旧 `ecommerce` batchable 资格随 `ecommerce` 退役（圣经：`ecommerce` 不重建），不得在新 `SelectLegacy` 中复活。
- 最小测试点：metadata 为 `[]string`/空时绑定校验必须拒绝（修 fail-open）；恢复 effects 缺失返回 Err、抑制返回未处理；无 deadline 时 1h；旧模式选择不再以 `Mode` 字符串作四轴主路由依据。

## 6. 证据

- `backend/internal/provider/legacymedia/generation_ports.go:16-59` — Dispatch 结构、无回调 fail-closed、按 mode 分派。
- `backend/internal/provider/legacymedia/generation_ports.go:61-78` — `SelectLegacy` 判定与 batchable 回调。
- `backend/internal/provider/legacymedia/generation_ports.go:80-99` — 音频角色声音绑定与 1h deadline。
- `backend/internal/provider/legacymedia/generation_ports.go:101-125` — 媒体恢复顺序与 `LegacyDispatcher` 断言。
- `backend/internal/generation/engine.go:135-151`、`deps.go:101-104,148` — 旧模式调用点与接口定义。
- `backend/cmd/server/bootstrap/generation_runtime.go:257-286` — 组合根装配 `Dispatch`。
- `backend/internal/task/application/generation_ports.go:137-139` — task 直接复用 `RecoverProtocolMedia`。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.4`、`docs/distilled/02-task-generation-models.md §四.3` — 取消 Legacy 无绑定领取/旧模式；GEN 规则归 generation。
