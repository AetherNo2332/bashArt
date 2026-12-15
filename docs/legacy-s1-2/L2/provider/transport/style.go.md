# `transport/style.go`

> 域：provider · 角色：项目画风执行配置校验与 Prompt 编译注入 · 迁移判断：收敛合并 · 代码量：约 180 行

## 1. 角色（承担什么）

`StyleApplication`：在生成请求发出前，把项目画风配置（`styleProfileJson`）与项目服务端快照核对/锁定，按最终模型重新编译画风资产（Prompt/负面 Prompt/模板/参考图/LoRA），把【项目画风执行规范】块拼进 `input.Prompt`，并在严格策略下阻断。这是完整业务用例（画风一致性），却寄居在 transport。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`Apply(userID, taskProjectID, input)` 入口：`Ready()`/input nil → `ErrExecutionUnavailable`；`metadataString(input.Metadata,"styleProfileJson")` 为空直接返回 nil（`style.go:29-36`）。
- ✅ 沿用：先用 `prompts.ValidateStyleProfileJSON` 校验内联配置（失败“项目画风执行配置无效：%w”），再反序列化为 `prompts.StyleProfileDocument`（失败“项目画风执行配置解析失败：%w”）（`:37-43`）。
- ✅ 沿用：读服务端快照 `Store.TaskProjectStyleProfile(userID, taskProjectID)`（失败“读取项目画风失败：%w”）。若 `belongsToProject`：
  - 服务端快照为空（旧项目只有 preset ID）：要求 `storedPresetID` 非空且 `profile.PresetID == storedPresetID`，否则报“项目画风已发生变化，请返回项目列表后重新打开当前项目再生成”（**不能借降级换画风**）（`:48-53`）；
  - 否则用 `equivalentStyleProfileJSON`（两边 unmarshal 后重新 marshal 做规范 JSON 字节比较，忽略键序/空白）比较：解析失败 → “项目画风配置暂时无法读取，请在项目设置中重新保存画风后重试”；不一致时以**服务端快照为准**（重新校验并替换 profile；校验失败同样报错），注释：项目画风可能在另一页更新，生成时自动采用最新版本（`:54-66,95-113`）。
- ✅ 沿用：`plan, _ := decodeStyleExecutionPlan(input.Metadata["styleExecutionPlan"])`（错误被忽略）；调用 `resolveGenerationStyleExecution(profile, input.Config.Model, FirstNonEmpty(InterfaceType, APIFormat))`（`:68-71`）。
- ✅ 沿用：`reconcileGenerationStylePrompt(prompt, previousStylePrompt, currentStylePrompt)`：若正文以旧块 `"【项目画风执行规范】\n"+previous` 结尾则剥掉；current 非空且正文尚未以该块结尾则追加 `"\n\n【项目画风执行规范】\n"+current`（`strings.TrimSpace` 处理）（`:79-93`）。
- ✅ 沿用：`expectedStatus=="blocked"` → 报错“当前图片模型无法完整执行项目画风：<warnings 用；连接>。请切换图片模型，或在项目设置中停用对应画风资产”（`:73-75`）。
- ✅ 沿用：`resolveGenerationStyleExecution`：fragments 起于 `profile.Prompt`；负面 Prompt 非空追加 `"【全局负面 Prompt】\n"+negative`；遍历 `profile.Assets`：`Enabled != nil && !*Enabled` 跳过；`Status != "validated"`（原因“资产尚未验证”/`unavailable`“资产当前不可用”）→ warning；`BaseModels` 非空且不含当前模型（大小写不敏感）→ warning“仅兼容 ...”；`Kind=="prompt"/"template"` → 追加 `PromptFragment` 与去空后的 `TriggerWords`；`"reference"` → warning“项目参考图自动注入适配器尚未启用”；`"lora"` → warning“当前 <interfaceType> 协议未启用 LoRA 适配器”。fragments 去空去重后 `\n` 连接；无 warning → `ready`，有 → `degraded`，若 `ExecutionPolicy=="strict-assets"` → `blocked`（`:130-171`）。
- ✅ 沿用：`styleAssetSupportsModel` 大小写不敏感等值比较（`:173-180`）。
- ❓ 待确认：`input.Metadata["styleExecutionPlan"]` 解码错误被丢弃，plan 仅用于取旧 `Plan.Prompt`；`reference`/`lora` 资产只产生 warning 不注入——`degraded` 时是否允许继续由调用方决定（`service` 只对 blocked 报错）。旧项目 `storedPresetID` 路径是兼容降级，绿地是否保留需产品确认。

## 3. 连接（谁用它 / 它用什么）

- 上游：`generation.StyleProfileApplier` 端口由 `StyleApplication` 实现（`generation_ports.go:21-24,93`）；bootstrap 装配进 generation 执行前链路。
- 下游：`StyleProfileStore.TaskProjectStyleProfile`（项目画风快照，属项目/任务域表）、`prompts`（画风文档校验与常量）、`generation.Input`/`Metadata`、`kernel`。
- 跨域边：`generation → transport.StyleApplication → prompts + 项目域 store`；这是生成前对项目画风快照的读取与 Prompt 改写，业务归属应是 project/workbench/generation，不是 provider。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：画风一致性规则（预设锁定、快照优先、按模型重编译、strict-assets 阻断）是完整业务用例，却放在 `provider/transport` 并通过 `StyleProfileStore` 直读项目域数据；`provider` 包于是 import `prompts`、`generation`、`kernel`，transport 成为用例编排层——与“transport 只执行 RequestSpec/返回响应”的绿地定位冲突。
- 反例：画风内容以中文字符串拼接（`【项目画风执行规范】`、`【全局负面 Prompt】`、警告文案）耦合进 transport；`decodeStyleExecutionPlan` 错误被忽略、`previousStylePrompt` 来自前端派生的 plan，说明 Prompt 的“当前值/旧值”靠客户端元数据对齐，失败不报错。
- 反例：`equivalentStyleProfileJSON` 用 `interface{}` 往返 + `json.Marshal` 做“等价”比较，依赖 map 键排序；数值精度/数组顺序差异语义未声明（推断：数组顺序不同判不等是期望行为）。
- 可复用内核：**服务端快照优先**（防另一页面已更新导致用旧画风）；预设锁定（旧项目只有 presetID 时必须一致）；`strict-assets` 下任一资产不可用/不兼容即 blocked；`degraded` 与 `ready` 的区分及 warnings 可读文案；“按最终模型重新编译，不要求用户刷新配置”；Prompt 块幂等替换（先剥旧块再加新块，不重复叠加）。

## 5. 绿地重写落点（What if rewriting）

- 落点：画风编译/注入归 `capability/generation` 的提交前处理（或独立 style 子包，由 generation 调）；项目画风快照经 `capability/task`/项目域 api 端口读取；Prompt 模板常量与画风文档校验归 prompts 资产/对应领域。`capability/provider/transport` 不参与。
- 保留：服务端快照优先、preset 锁定、strict-assets blocked、degraded/ready 分级、按最终模型重编译、Prompt 块幂等拼接、资产状态与 BaseModels 兼容校验、`【全局负面 Prompt】` 顺序。
- 改变：从 transport 迁出；画风 prompt 模板与警告文案归合适领域；不依赖前端 plan 的旧 Prompt（服务端自行维护已注入块，或以结构化字段标记）；错误用哨兵类型（`ErrStyleBlocked` 等）；快照读取走窄端口而非旧 store 直连。
- 最小测试点：快照优先（客户端旧配置被服务端覆盖）；preset 不一致拒绝；strict-assets 阻断；degraded 继续；旧块剥离+新块追加幂等；模型兼容过滤；资产跳过/未验证；等价 JSON 比较。

## 6. 证据

- `backend/internal/provider/transport/style.go:29-77` — `Apply` 全流程：校验、快照比对、重编译、注入、blocked。
- `backend/internal/provider/transport/style.go:79-93` — Prompt 块幂等替换。
- `backend/internal/provider/transport/style.go:95-113` — JSON 等价比较。
- `backend/internal/provider/transport/style.go:115-128` — `styleExecutionPlan` 解码（错误被忽略）。
- `backend/internal/provider/transport/style.go:130-171` — 资产筛选/警告/状态机（ready/degraded/blocked）。
- `backend/internal/provider/transport/style.go:14-17` — `StyleProfileStore` 与 `StyleApplication` 定义。
- `backend/internal/provider/transport/generation_ports.go:21-24,93` — generation 端口实现与断言。
