# 外部 model 创作能力相关包的分工与分层探查（2026-12-11）

> 性质：只读探查。**唯一写入文件为本报告**；未改动任何现有文件、未 `git add` 工作区 298 项改动、未 push。
> 视角：回答"各包应承担哪一层能力、边界在哪、怎么分工分层"，**不使用"哪个包是目标/权威、谁抄谁"框架**。
> 标注：**【事实】** 可由 `file:line` 直接复核；**【推断】** 基于事实的判断，需负责人裁定；**【用户裁决】** 用户明确给定、作为前提。
> 前置裁决：**【用户裁决】** `task` 保持独立（状态机/租约/幂等/路由/计费触发/结果路由），不参与 model 能力分工讨论；除非发现它确实越界承担 model 能力——本轮探查**未发现越界**（见 §3.5）。
> 工具：codegraph（115,141 nodes / 377,058 edges）+ Read/Grep 双向交叉验证。前序报告仅作线索、不作结论。

## 0. 结论先行

| # | 结论 | 等级 |
| --- | --- | --- |
| C1 | "model 能力"不是一个概念，是**四层不同事实**：选项字段目录、能力值域/默认值配置、能力规格解码与判定、协议选择。当前**字段目录层有单一真相**（generation 目录，canvas 合同被测试双向锁定），**值域配置真相在 channeladmin 写入的 `CapabilityConfigJSON`（持久于 model.ChannelModel）**，**判定口径真相在 generation**，**协议选择真相在 logicalmodel/provider**。它们不是"同一份真相的多个副本"，多数是分层消费。 | 事实 |
| C2 | **capacity 概念真重合仅 3 处**：①能力枚举第四份（creationplatform.Capability.Valid / logicalmodel.ValidateQuoteIntent / canvas editor_features，均手写 `text/image/video/audio`）；②legacy 手写参数键表 `creationSafeConfig` 与目录漂移；③视频操作推导双实现（generation.SelectVideoOperation vs creationplatform.DeriveVideoOperation），且口径已分叉、两路径都在生产。 | 事实 |
| C3 | generation 是**生成执行引擎 + 能力判定口径层**，不写协议 wire 格式；provider 是**协议/供应商适配 + attempt/提交键规则**，不做"生成决策"（模式分派、默认值判定仍回 generation）。两者边界**基本清晰、单向依赖**（provider→generation），但 generation 通过 `Deps.Host` 回调承载 legacy 执行，属组合根注入而非职责渗透。 | 事实 |
| C4 | channeladmin 是**能力配置的写控制面**：`CapabilityConfigJSON` 在 model.ChannelModel 持久化，由 channeladmin 归一化后写入并递增 `CapabilityVersion`；generation/logicalmodel/task 只读解码消费。写入与消费**单向、经 generation 归一化函数**，未见消费方反向写配置。 | 事实 |
| C5 | creationplatform 在 model 能力线上是**业务编排/合同适配层**，不是"又一个能力包"：参数合法性问 generation 目录、操作推导部分委托、生成最终走 `generation.Engine.Execute`。它自持的报价/幂等/投影/CreationRun 会话属创作域职责；下沉不彻底的是 legacy 键表与视频推导。 | 事实 |
| C6 | 目标分层：能力声明层（generation 目录/判定）→ 能力配置层（channeladmin 写 + model 持久化）→ 域适配/合同层（canvas.contract、creationplatform、logicalmodel、providercatalog）→ 执行层（generation.Engine + provider/protocol）→ 控制面（task 独立）。收敛顺序按 §6，先处理真重合（视频推导 P0、键表/枚举 P2），其余为职责边界澄清。 | 推断 |

---

## 1. Q1：现状分层图 —— 一个"外部 model 创作请求"从入口到渠道协议经过的包

### 1.1 文字分层图（主链，代码事实）

```
【入口 / 域适配层】
  creationplatform.Service.Submit          creationplatform/gateway.go:22
  creationplatform.GenerationRequest.Validate  creationplatform/contract.go:87-128
        │  (参数白名单问 generation 目录)
        │  IsCapabilityOptionFor / CanonicalModelOptionName
        │                          generation/capability_rules.go:307,294
        ▼
【域编排层 / 控制面】
  task 准备+提交 (task/application PrepareTask / CommitTask)
        │  task/application/creation.go:27, task/application/idempotency.go:50
        ▼
【执行引擎层】
  generation.Engine.Execute                generation/engine.go:67
    ├ prepareInputAndConfig / 提示词替换      engine.go:73
    ├ applyTextExecutionCapabilities        engine.go:77
    ├ ValidatePreFlight (凭证/协议/引用传输)  engine.go:137-158
    ├ Host.ValidateCapabilityAndAssets      engine.go:100（能力上限校验）
    ├ prepareMedia (媒体水合)                engine.go:105
    └ RunMode                               engine.go:113-134
         ├ 声明式协议适配器 DeclarativeProtocolAdapter  engine.go:118
         └ Host.RunLegacyMode                engine.go:115,131
        ▼
【协议 / 供应商适配层】
  protocol.Registry / protocol.Adapter      generation/registry.go:29, provider/*
    provider/transport (ConfigResolver 能力校验)  provider/transport/capability.go:13
    provider/text / bailian / legacymedia / videoprocessing（wire DTO/执行）
    outbound → 外部 model HTTP
```

**注入点（组合根，非业务包）**：`cmd/server/bootstrap/step16_task_worker.go:88` 把 worker 的 `ProcessGeneration` 接到 `Engine().Execute`；`step16_generation_runtime.go:49` 用 `generation.NewEngine` 构造引擎并注入 Host/RegistryFn。

### 1.2 四层能力归属（事实 + 推断）

| 层 | 职责 | 主要包 | 证据 |
| --- | --- | --- | --- |
| **能力声明层**（capability declaration） | 用户可选参数字段目录、能力归一化、匹配原语、默认值/值域规则、能力规格解码 | `generation` | `capability_catalog.go:3-9`（目录单一声明）、`capability_match.go:1-3`（匹配原语共用）、`capability_defaults.go:1`、`capability_normalize.go:20` |
| **能力配置层**（capability config / 控制面写） | 管理员为每个渠道模型配置能力值域，归一化并持久化 `CapabilityConfigJSON`，递增版本 | `channeladmin`（写）+ `model`（持久） | `channeladmin/runtime_capability.go:14-38`、`channeladmin/models.go:249-269`、`model/models_channel.go:68` |
| **域适配 / 合同层** | 把各域的合同翻译成能力层输入；消费能力目录，不自持规则 | `canvas/contract`、`canvas/capability`、`creationplatform`、`logicalmodel`、`providercatalog`、`access/modelaccess` | `canvas/contract/generation.go:36-39`、`creationplatform/application/generation_runtime_rules.go:13-63`、`logicalmodel/doc.go:1-6`、`providercatalog/model_capability.go:22` |
| **执行层** | 生成编排执行 + 协议/供应商 wire 适配 | `generation`（Engine）、`provider` + `protocol`（adapter） | `generation/engine.go:65-134`、`provider/protocol.go:1`、`provider/transport/capability.go:13` |
| **独立控制面** | 状态机/租约/幂等/路由/计费触发/结果路由 | `task` | `task/application/execution.go:29,44`、`task/application/creation.go:27`（见 §3.5 未越界） |

**【推断】** 这条线真正"生产 model 能力真相"的只有 generation（声明/判定）与 channeladmin+model（配置值域）；其余包都是消费或适配，其中 creationplatform 因历史路径遗留了少量第二实现（§2）。

---

## 2. Q2："model 能力"概念在哪些包里各有一份？—— 能力真相分布表

把"model 能力"拆成 6 个可核对的维度，逐维度列出"真相 / 消费 / 漂移"。

| 维度 | 持有包 / 位置 | 性质 | 证据 |
| --- | --- | --- | --- |
| **① 能力枚举** `text/image/video/audio` | generation `NormalizeCapability` | **真相（判定口径）** | `generation/capability_match.go:15-22` |
| | creationplatform `Capability.Valid()` | 漂移（第四份手写） | `creationplatform/contract.go:29-35` |
| | logicalmodel `ValidateQuoteIntent` | 漂移（报价入口内联手写） | `logicalmodel/quote.go:55-56` |
| | canvas/capability editor_features | 消费/UI 展示用途（节点类型集合，语义略宽含 frame） | `canvas/capability/editor_features.go:9`、`editable.go:204` |
| | provider `Model.Capability []string` | 消费（目录发现 DTO，含 3d，比能力维度宽） | `provider/interface.go:29-39` |
| **② 参数字段白名单**（JSON 字段名/task 键/适用模式/控件） | generation `capabilityOptions` 目录 | **唯一真相** | `generation/capability_catalog.go:67-96` |
| | canvas/contract `Options` struct | 消费（测试双向锁定） | `canvas/contract/generation.go:32-57`、`catalog_test.go:20-55,91-100` |
| | creationplatform 主路径 | 消费（问 generation 目录） | `creationplatform/application/generation_runtime_rules.go:13-35` |
| | creationplatform legacy `creationSafeConfig` | **漂移**（手写 16 键，缺 imageResolution/imageParameters/audio*，多 count/videoArkPrivateAssetUpload） | `creationplatform/application/application_legacy_1.go:225-233`；目录事实 `capability_catalog.go:71,86-87,78` |
| | creationplatform `validateResolvedCreationSpec` / submission_scope | 漂移（手写规格键） | `creationplatform/application/task_intent_validation.go:65-71`、`submission_scope.go:25-41` |
| **③ 默认值 / 值域** | generation `capability_defaults.go` + `NormalizeModelCapabilityConfigWith` | **规则真相**（默认算法，如 text streaming=true/ctx128k） | `generation/capability_defaults.go:1,159`、`capability_normalize.go:20-39,46-55` |
| | channeladmin 写 `CapabilityConfigJSON` | **配置真相**（管理员保存的实际值域，持久化） | `channeladmin/models.go:249-269`、`model/models_channel.go:68` |
| | generation `ApplyChannelCapabilityDefaults` | 消费（只采用管理员默认值补空） | `generation/capability_view.go:186-230` |
| | creationplatform text `stream:true` | 消费/请求偏好（非最终判定，判定在 generation `text_streaming.go:12-20`） | `creationplatform/application/generation_runtime_rules.go:20`、`generation/text_streaming.go:1-20` |
| | canvas/capability `generation_params.go` / field_bridge | 消费（从 contract.Options 反射派生） | `canvas/capability/generation_sync.go:88-131`、`field_bridge.go` |
| **④ 协议 / 值归一化口径** | generation `NormalizeModelRequestOption` / `MatchOptionConstraint` / `CapabilityOptionValuesEqual` | **唯一真相**（路由/准入/报价共用） | `generation/capability_match.go:24-59,97-125,162-172` |
| **⑤ 协议选择** | logicalmodel 路由（logical→channel 路线解析、权重路由） | **路由真相** | `logicalmodel/runtime_router.go:323,387`、`runtime_weighted_route.go` |
| | provider `protocol.Registry` / adapter 解析 | **协议适配真相**（wire 格式、鉴权、poll） | `generation/registry.go:29-38`、`provider/protocol.go:1-26` |
| | creationplatform | 消费（不解析渠道/协议，只写 mode/config/metadata） | `creationplatform/application/generation_runtime_rules.go:13-63` |
| **⑥ 操作推导** | generation `SelectVideoOperation` | 真相之一（按参考数量 + operations/defaultOperation） | `generation/media_operation.go:15-44` |
| | generation/imageop `DeriveImageOperation` | 真相（图片操作唯一实现） | `generation/imageop/operation.go:9`、`creationplatform/operation.go:32-35`（薄封装） |
| | creationplatform `DeriveVideoOperation` / `DeriveOperation` | **漂移且口径分叉**（按参考角色/首尾帧：首尾帧→image_to_video；generation 版普通图片优先 reference_to_video） | `creationplatform/operation.go:37-90`、`generation/media_operation.go:20-44` |

### 2.1 单一真相判定汇总（事实）

- **真正的单一真相**：generation 参数目录（`capability_catalog.go`）+ 判定口径（`capability_match.go`）、canvas 合同镜像被 `catalog_test.go:20-55` 双向锁死。
- **配置真相**：channeladmin 写入 + model 持久化，generation 只解码消费——这是"配置-消费"分工，不是重复。
- **漂移（真重合）**：能力枚举多份手写、legacy 键表、视频操作推导双实现（详见 §5）。

---

## 3. Q3/Q4/Q5：逐包边界与职责

### 3.1 generation：生成执行引擎 + 能力判定口径层（不是供应商适配）

【事实】generation 持有：能力目录与判定口径（`capability_catalog.go`、`capability_match.go`）、能力规格解码（`capability_normalize.go:20`、`capability_rules.go:18`）、默认值/值域算法（`capability_defaults.go`）、执行编排（`engine.go:65-134`）、声明式协议适配器调用（`engine.go:118`、`registry.go:29-38`）、媒体操作规则（`media_operation.go`）。
【事实】它**不写供应商 wire 格式**：具体请求体在 `provider/protocol.go:28` 起（Seedance/Grok/Gemini DTO）；generation 经 `protocol.Adapter` 接口调用（`generation/protocol_runtime.go:85`、`cancellation.go:63-94`）。
【事实】依赖方向：`generation` 不 import task/provider/channeladmin/logicalmodel/creationplatform（Grep 实测为空）。
【推断】定性：**generation 是执行引擎 + 能力判定口径层**，"供应商适配"不在其职责内；没有越界做生成决策之外的供应商细节。

### 3.2 provider：协议/供应商适配 + attempt 规则（不做生成决策）

【事实】provider 持有：协议 DTO 与请求转换（`provider/protocol.go:1,28-105`、`RequestAsMap:11`）、进度提取委托 generation（`protocol.go:24-26`）、提交键规则（`rules.go:11-18`）、价格档上游模型解析（`rules.go:20-35`）、能力归一化委托 generation（`capability_normalization.go:12-41`）、子包竖切 transport/text/bailian/legacymedia/videoprocessing（目录实测）。
【事实】能力白名单判定回 generation：`IsProviderCapabilityOption → IsCapabilityOptionFor`（`generation/capability_rules.go:316-322`，codegraph 调用边确认）。
【推断】定性：**provider 是协议适配层**；模式分派、默认值判定、能力上限校验都在 generation，provider 不做"该不该这样生成"的决策。边界清晰、方向单向（provider→generation）。

### 3.3 channeladmin 与 generation/provider：能力配置写控制面（单向）

【事实】channeladmin 持有 `CapabilityConfigJSON` 的**写入真相**：`applyCapabilityConfig`（`channeladmin/models.go:249-269`）调用归一化函数后写 `item.CapabilityConfigJSON` 并 `CapabilityVersion++`；归一化走 `generation.NormalizeModelCapabilityConfigWith`（`channeladmin/runtime_capability.go:14-38`）。
【事实】持久化在 `model.ChannelModel.CapabilityConfigJSON`（`model/models_channel.go:68-69`）；`model` 为技术角色（表结构），不自持规则。
【事实】消费方只读：generation `DecodeModelCapabilityConfig`/`TaskValidator`（`generation/capability_rules.go:18`、`task_capability.go:65,312,386`）、logicalmodel（`source.go:141,252`、`quote.go:520`）、provider（`capability_normalization.go:35-41`）、task（`task_capability.go`）——均解码消费，未见反向写配置。
【事实】写入也经同一归一化：`providercatalog.NormalizedChannelModelCapability`（`providercatalog/model_capability.go:22-38`）被 channeladmin/provider/logicalmodel 共用。
【推断】结论：**配置写入与运行时消费单向**，channeladmin 是控制面，generation 提供归一化规则，二者分工成立，不是重复真相。

### 3.4 creationplatform：业务编排/合同适配层，不是能力包

【事实】角色登记为 `business_domain`（`architecture/package_roles.go:61`）。
【事实】其自持的是创作域职责：`GenerationRequest` 合同校验（`contract.go:69-128`）、报价/费用上限（`rules.go`）、幂等回放 `PlatformSubmission`（`rules.go:36-42`）、状态只读投影（`facts.go`）、CreationRun 会话 lease（`run_actions.go`）、参考素材归属校验（`references.go`）。
【事实】model 能力相关部分多为**消费/薄封装**：参数合法性问 generation 目录（`generation_runtime_rules.go:13-35`）、指纹委托 task、图片操作委托 imageop（`operation.go:32-35`）、最终执行走 `Engine.Execute`（`step16_task_worker.go:88`）。
【事实】下沉不彻底处：legacy `creationSafeConfig` 键表（`application_legacy_1.go:225-233`）、`DeriveVideoOperation`（`operation.go:37-64`）、`Capability.Valid`（`contract.go:29-35`）。
【推断】定性：**creationplatform 是创作域业务编排层**，在 model 能力线上属适配/消费，不是"又一个能力包"；三处第二实现是收敛对象（§6）。

### 3.5 task 未越界（尊重用户裁决）

【事实】task 持有控制面：状态机/租约/幂等/路由/计费触发（`task/application/*`、`task/controlplane.go`）；它 import generation 仅用于执行编排与能力事实（`task/application/execution.go`、`creation_route.go`、`input_rules.go`），不定义能力目录、值域或协议 wire。
【事实】依赖倒挂 debt：`task/idempotency.go:9` import creationplatform（错误码），已登记 architecture baseline O3 债务——属控制面引用域包错误码，与 model 能力分工无关。
【推断】结论：**task 未越界承担 model 能力**，遵守用户裁决不纳入本次分层收敛。

### 3.6 其余相关包（快速定位）

| 包 | 角色 | model 能力线上的职责 | 证据 |
| --- | --- | --- | --- |
| `logicalmodel` | capability | 逻辑模型目录、路由选择、覆盖/报价投影；**协议选择真相**；解码 capability config 做规格投影 | `logicalmodel/doc.go:1-6`、`runtime_router.go:323,387`、`source.go:141,252` |
| `providercatalog` | capability | 能力记录归一化桥接（CapabilityRecord），被 channeladmin/provider/logicalmodel 共用 | `providercatalog/model_capability.go:11-38` |
| `access/modelaccess` | capability | 纯策略：账户→授权主体、用户组→渠道可见性/价格覆盖/倍率；不碰能力定义 | `access/modelaccess/doc.go:1-9` |
| `canvas/contract` | business_domain 子包 | 无凭证生成合同；Options 字段集 = generation 目录 ContractField:true（测试锁定）；模型选择二选一校验 | `canvas/contract/generation.go:1-3,32-57,109-123`、`catalog_test.go:20-55` |
| `canvas/capability` | business_domain 子包 | 画布能力清单/字段契约/编辑器 manifest，从 contract.Options 反射派生 | `canvas/capability/generation_sync.go:88-131`、`field_bridge.go` |
| `billing` | capability | 计费报价按能力+价格档投影；按能力分派计量（video 按秒）；不持有能力定义 | `billing/unified_quote.go:18-32`、`channel_quote.go:26-33`、`pricing.go:123` |
| `skills` / `tools` | capability | 技能/工具目录与 seed，经 workflow 调 generation（工具目录与 agent capability 是另一条"能力"语义，非 model 能力） | `skills/skills.go`、`tools/catalog.go`、`tools/workflow/*`（目录实测 + grep） |
| `agent` | agent（第三根） | 模型视图/媒体工具经 logicalmodel 选择句柄，不持有能力定义；`agent/capability` 是**工具目录能力**（DirectoryVersion=2），与 model 能力同名不同义 | `agent/modelview/catalog.go:1-12`、`agent/capability/directory.go:11-17`、`agent/sessiontask/admission.go:1-11` |
| `platform` | business_domain | 运行时策略/限流/worker/Host 端口，不持有能力定义 | `platform/runtime_policy.go`、`host.go`（目录实测） |

---

## 4. Q3 边界判定：generation 与 provider 是否分离

【事实】generation 侧：执行编排 + 能力判定口径 + 声明式适配器调用；`engine.go:65-134`。
【事实】provider 侧：wire DTO/鉴权/poll/attempt 提交键 + 能力归一化委托；`provider/protocol.go:1-26`、`rules.go:11-35`、`capability_normalization.go:12-41`。
【事实】`generation.Engine.RunMode` 通过 `Deps.Host.ShouldUseLegacyMode/RunLegacyMode` 回调把 legacy wire 执行交给组合根注入的 Host（`engine.go:115-116,131`），而非 generation 自己写供应商协议。
【推断】结论：**职责清晰分离、依赖单向**。非"相互渗透"——Host 回调是分层注入点，不算 generation 越界做供应商适配。唯一交叉点是能力归一化：规则在 generation，执行入口在 provider/channeladmin/logicalmodel 各自包装，属合理复用。

---

## 5. Q2 深挖：三处真重合的证据细节

1. **能力枚举第四份**【事实】：`creationplatform/contract.go:29-35`、`logicalmodel/quote.go:55-56`、`canvas/capability/editor_features.go:9` 各手写 `text/image/video/audio`，与 `generation/capability_match.go:15-22` 口径相同但无单一来源；provider.Model.Capability 含 `3d`（`provider/interface.go:33`）语义更宽，属发现 DTO 非能力维度。
2. **legacy 键表漂移**【事实】：`creationSafeConfig`（`application_legacy_1.go:225-233`）缺 `imageResolution/imageParameters/audioVoice/audioFormat/audioSpeed/audioInstructions`（目录 `capability_catalog.go:71,84-87`），多 `count`（目录 `ContractField:false`，`capability_catalog.go:78`）、`videoArkPrivateAssetUpload`（非能力键）。`validateResolvedCreationSpec`（`task_intent_validation.go:65-71`）、`submission_scope.go:25-41` 另有规格键清单。
3. **视频操作推导双实现**【事实】：`generation.SelectVideoOperation`（`media_operation.go:20-44`）按参考数量 + operations/defaultOperation，普通图片优先 `reference_to_video`；`creationplatform.DeriveVideoOperation`（`operation.go:37-64`）按参考角色，首尾帧→`image_to_video`。两者生产并用：`generation` 版被 `canvas/agentadapter/mediaflow/media_support.go:209`、`runops/video.go:44,64` 调用；CP 版被 `workbench/tasks.go:244`、`canvas/agentadapter/runops/video.go:61`（经 DeriveOperation）、`media_reference_rules.go:52`、CP 主路径 `generation_runtime_rules.go:56` 调用。**【推断】** 口径已分叉（同一首尾帧场景两处推出不同操作名），是用户可见行为风险，优先级最高。
   - 注：前序报告称 `generation.SelectVideoOperation` 不接受参考角色，当前代码 `media_operation.go:20` 签名为 `(operations, defaultOperation, images, videos, audios int)`；codegraph 与 Read 确认为此签名，收敛时以当前代码为准。

---

## 6. 分层建议：目标分层与收敛顺序

### 6.1 目标分层（每层职责 / 包归属 / 依赖方向）

```
能力声明层   generation（目录 + 判定口径 + 默认值算法 + 规格解码）
   ↑ 规则调用          ↓ 归一化函数被注入
能力配置层   channeladmin（写 CapabilityConfigJSON）+ model（持久化）
   ↑ 配置消费（只读）
域适配/合同层 canvas.contract / canvas.capability / creationplatform(合同适配部分)
             / logicalmodel(路由选择) / providercatalog / access.modelaccess
   ↓ 执行请求
执行层       generation.Engine（编排）+ provider/protocol（wire 适配）+ outbound
独立控制面   task（不与 model 能力线交叉）
```

【推断】依赖方向原则：**能力声明与判定只向 generation 收敛；配置写只向 channeladmin 收敛；各域只消费、不复制规则**；task 维持独立。这与 `package_roles.go` 现有角色登记一致（generation/provider/channeladmin/logicalmodel 均 capability，creationplatform/canvas business_domain，`architecture-current-state.md:36-41` 的判据"唯一来源在哪"）。

### 6.2 收敛动作（按优先级，标注类型）

| 优先级 | 动作 | 类型 | 涉及包 |
| --- | --- | --- | --- |
| P0（**暂缓施工**） | 统一视频操作推导：确定唯一实现形态（建议扩 `generation.SelectVideoOperation` 接受参考角色/首尾帧，覆盖 CP 版全部用例），改 `workbench/tasks.go:244`、`runops/video.go:61`、`media_reference_rules.go:52`、`generation_runtime_rules.go:56` 调同一门面，删除重复规则主体；补"推导唯一来源"负例。**用户裁决 2026-12-11：本项暂不施工，仅登记为技术债（见债务台账 CPDT-01），待后续专项排期再启动。** | **真能力重合** | generation + creationplatform + 4 消费点 |
| P1 | 能力枚举单点化：creationplatform.Capability.Valid / logicalmodel.ValidateQuoteIntent 委托 `generation.NormalizeCapability`；canvas editor_features 若为 UI 用途则显式标注"展示集合、非 model 能力维度" | 真能力重合（枚举）/ 职责边界澄清（UI） | generation + creationplatform + logicalmodel + canvas |
| P2 | legacy 键表派生：`creationSafeConfig`、`validateResolvedCreationSpec`、`submission_scope` 键清单改为由 `generation.CapabilityOptions()` 派生；`count` 显式标域字段 | **真能力重合** | generation + creationplatform |
| 澄清 A | 明确并记录"能力配置层"职责：channeladmin 写 + model 持久 + generation 归一化，三方是分工而非重复；消费方只读不写——补文档/守卫，不改代码 | 职责边界澄清 | channeladmin / model / generation / logicalmodel / provider |
| 澄清 B | 记录 generation=执行+判定口径、provider=协议适配、task=独立控制面三层边界；generation 经 `Deps.Host` 回调是注入点非越界；task 的 O3 依赖倒挂属错误码、与能力无关，按既有 baseline 处理 | 职责边界澄清 | generation / provider / task |
| 保持 | 报价/费用授权、幂等回放业务键、状态只读投影、CreationRun lease、参考资源归属、审批范围校验、图片操作薄封装、指纹委托 | 域职责 / 合理薄封装（不动） | creationplatform |

### 6.3 收敛顺序理由

【推断】先做 P0（视频推导，用户可见行为分叉、口径已分叉），再做 P1/P2（枚举与键表，静态一致性、低风险、可由测试锁定）；澄清 A/B 可并行穿插、主要产出判据与守卫，固化已裁决接法（参照 `capability-layering-and-wiring-lessons.md` §8"守卫固化裁决、不产生裁决"）。**不做**：不动 task 控制面、不动能力配置写入方向、不合并 generation/provider（边界已清晰）、不把 creationplatform 整体下沉为能力包（域职责占多数）。

---

## 7. 复核命令

```bash
cd backend/internal
grep -rn 'internal/generation"' --include=*.go creationplatform logicalmodel provider channeladmin task access canvas/capability
grep -rn 'CapabilityConfigJSON' generation channeladmin logicalmodel provider model/models_channel.go
grep -rn 'DeriveVideoOperation\|SelectVideoOperation' --include=*.go .. | grep -v _test.go
# 目录真相与测试锁定
sed -n '60,96p' generation/capability_catalog.go
sed -n '20,55p' canvas/contract/catalog_test.go
```
