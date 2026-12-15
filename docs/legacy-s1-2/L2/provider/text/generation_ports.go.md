# `text/generation_ports.go`

> 域：provider · 角色：provider/text 实现 generation 的四个窄端口（提示词准备、流式配置、协议文本执行、结果后处理）· 迁移判断：收敛合并（接线适配层）· 代码量：约 109 行

## 1. 角色（承担什么）

provider/text 对 `generation` 端口接口的**反向实现**：`PromptPreparation`（`generation.PromptPreparer`）、`Streaming`（`TextStreamingConfigurer`）、`LateProtocol`（`ProtocolTextExecutor`）、`ResultPostProcessor`（`TextResultPostProcessor`）。四个 struct 都是“注入回调 + 委托”的适配器，刻意不 import 持久化与产品所有者（prompts/tools/workbench），由组合根 `bootstrap/generation_runtime.go` 注入闭包（`:12-14,80-83`）。

## 2. 业务逻辑（可验证的事实）

- ✅ **`PromptPreparation.PreparePrompt`**（`:20-47`）：入参 nil → `generation.ErrExecutionUnavailable`。取 `input.Metadata["promptTemplateOperation"]`；**非 video 且 operation 非空**时必须有 `Compile`（否则 `ErrExecutionUnavailable`），以 `promptTemplateVariables` 的字符串值表编译，失败包装为“编译用户提示词失败：%w”，并写回 `input.Prompt`。若 `TrimSpace(input.Prompt)==""` → 直接返回 operation、不展开工具提及；否则必须有 `ResolveMentions`，以 `(userID, input.Mode, input.Prompt)` 解析后写回。返回 operation 供后续结果校验使用。
- ✅ **`Streaming.ConfigureTextStreaming`**（`:56-64`）：只做 nil 检查（input / Configure）后退给注入回调；无配置即 `ErrExecutionUnavailable`。真正的流式判定在 `generation_streaming.go`。
- ✅ **`LateProtocol.ExecuteProtocolTextCreate`**（`:72-78`）：每次调用时 `p.Get()` 取 `*Runner`，nil → `ErrExecutionUnavailable`，然后 `runner.ExecuteProtocolCreateRequest(ctx, input, spec)`。注释说明：为了让 engine 与 runner 在同一构造周期里建立，不经 bootstrap 中间类型（`:66-67`）。
- ✅ **`ResultPostProcessor.PostProcessTextResult`**（`:89-102`）：先执行 `Workbench`（若非 nil；出错即中止，不再校验）做工作台归一化；随后**仅当** `promptTemplateOperation != ""` 才要求 `Validate`（nil → `ErrExecutionUnavailable`）并按 operation 校验结果。顺序固定：先工作台归一化、再模板契约校验。
- ✅ 四个编译期断言 `_ generation.<Port> = ...` 保证接口不漂移（`:104-109`）。
- ❓ 缺失的依赖统一映射成 `ErrExecutionUnavailable`：无法区分“端口未装配”与“业务上不可用”；`LateProtocol` 是否在并发下安全取决于 `Get()` 返回的 `*Runner` 是否已冻结，不在此文件证明。

## 3. 连接（谁用它 / 它用什么）

- 上游（实现方 → 消费方）：`generation/deps.go:60-110,140-149` 的 `PromptPreparer`/`TextStreamingConfigurer`/`ProtocolTextExecutor`/`TextResultPostProcessor` 由 `generation.Deps` 持有；`generation/engine.go:111` 调 `Streaming.ConfigureTextStreaming`。
- 装配点：`backend/cmd/server/bootstrap/generation_runtime.go:227-239,256,287-292` 构造四个 struct：Compile → `prompts.New(...).CompilePrompt`；ResolveMentions → `tools.New(...).ResolveToolMentionTokens`；Streaming → `svc.configureGenerationTextStreaming`；Protocol → `text.Runner`；Workbench → `postProcessWorkbenchResult`；Validate → `prompts.ValidatePromptTemplateResult`。
- 下游：`provider/text`（Runner、`ConfigureGenerationStreaming`）、`generation`（Input/元数据/错误）、`protocol`（`RequestSpec`/`Result`）；闭包内实际触达 prompts/tools/workbench 等产品所有者。
- 跨域边：`generation → provider/text`（generation 依赖此四端口）；`provider/text → generation`（类型与端口契约）；模板/工具提及/工作台归一化仍属各自所有者，经 bootstrap 注入。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：这是旧仓少数做对依赖方向的地方——provider/text 不 import prompts/tools/workbench，也不 import service/repository；端口由 generation 定义、由 provider 用闭包实现、由组合根接线，是 G2/G3 可直接继承的形状。
- 反例（结构）：`PromptPreparation` 把“编译用户提示词”“展开工具提及”两个**产品/任务**职责塞进 provider/text 的端口实现；它们与文本协议翻译无关，只是恰好被文本生成调用。`ResultPostProcessor` 同理（工作台归一化、提示词模板结果契约）。绿地应把这两类用例归 `capability/task` / `capability/generation` 或相应产品模块，provider 只保留协议/传输。
- 反例：`LateProtocol.Get func() *Runner` 是**服务定位器**，专门用来绕开 engine↔runner 的构造环（`:66-70`）；它让端口方法在运行时才可能失败，并把“谁先构造”的时序隐含在 bootstrap 中。绿地应通过显式依赖顺序/延迟到用例层的装配消除这种回指。
- 反例：所有缺依赖/无回调的失败都压成同一个 `ErrExecutionUnavailable`，丢失可归因性；错误编码语义不分“未装配/配置错/业务不可用”。

## 5. 绿地重写落点（What if rewriting）

- 落点：若保留端口-适配模式，适配器应放到 `assembly`（或各 owner 的 `module.go` 接线处）而不是 `capability/provider/text` 内部；`capability/generation` 只声明窄端口（≤4 个函数字段，符合 G4），`capability/provider/text` 只提供 `Runner`/adapter 本身。
- 必须改变：把提示词编译/提及展开/结果后处理从 provider 适配器移回各自用例 owner；取消 `Get func() *Runner` 的服务定位，改为构造期显式注入；未装配依赖返回可区分的启动期错误，而不是运行期统一 `ErrExecutionUnavailable`。
- 要保留：窄端口、编译期接口断言、provider 不 import 产品所有者的依赖纪律。
- 最小测试点：`PreparePrompt` 的 mode=video/空 prompt/nil 回调/编译失败包装四分支；`PostProcessTextResult` 的“工作台先归一化、模板后校验”顺序与短路；注入为 nil 时的错误类型。

## 6. 证据

- `backend/internal/provider/text/generation_ports.go:12-47` — `PromptPreparation` 及提示词准备逻辑。
- `backend/internal/provider/text/generation_ports.go:49-78` — `Streaming` 与 `LateProtocol`。
- `backend/internal/provider/text/generation_ports.go:80-109` — `ResultPostProcessor` 与接口断言。
- `backend/internal/generation/deps.go:60-110,140-150` — 端口定义与 `Deps`。
- `backend/cmd/server/bootstrap/generation_runtime.go:227-239,256,287-292` — 组合根装配。
