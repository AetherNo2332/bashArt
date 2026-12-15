# `text/wire.go`

> 域：provider · 角色：文本思考能力配置域（统一档位、预设、校验归一、计划解析、legacy 兜底、协议→线格式映射）· 迁移判断：保留并重写（拆分策略/校验/线映射）· 代码量：约 573 行

## 1. 角色（承担什么）

provider/text 中最大的“非 IO 策略文件”：定义 **思考（thinking）的产品语义与配置规则**——统一档位 `off/minimal/low/medium/high/max`、请求意图 `auto/deep`、模式 `none/toggle/levels/always`、开关方式（omit/effort-none/enable-flag/thinking-type/budget-zero/effort 等）、强度方式（effort/budget/gemini-level/model-suffix）、各协议允许写入的字段白名单、预算比例与地板、13 个后台快捷预设、配置归一校验（被 `channeladmin` 调用于保存模型能力）、按模型声明/legacy 兜底解析本次档位，以及 `InterfaceType → 线格式` 的映射函数。

## 2. 业务逻辑（可验证的事实）

- ✅ **枚举与常量**（`:19-52`）：档位 6 个（off 最低，顺序即 `levelOrder`，`:54`）；意图 `auto`（用模型默认）/`deep`（最高档，**不含 max**）；模式 `none/toggle/levels/always`；开关 `none/omit/effort-none/enable-flag/thinking-type/budget-zero`；强度 `none/effort/budget/gemini-level/model-suffix`；`WireGemini="gemini"`（注释：只用于思考参数写入，Gemini 的请求/响应仍由插件映射）。
- ✅ **字段白名单**（`:84-102`）：effort：chat `{reasoning_effort, reasoning.effort}`、responses `{reasoning.effort}`、claude `{output_config.effort}`；budget：chat `{thinking_budget, reasoning.max_tokens}`、claude `{thinking.budget_tokens}`、gemini `{generationConfig.thinkingConfig.thinkingBudget}`；开关方式↔允许 wire：effort-none 仅 chat/responses、enable-flag 仅 chat、thinking-type chat/claude、budget-zero chat/gemini。字段只允许从白名单写，管理员不能借思考配置改写 `model`/`messages`（注释 `:16-17`；`model` 例外由 model-suffix 追加，见 `wire_thinking.go`）。
- ✅ **预算常量**（`:104-112`）：按 maxOutputTokens 比例 minimal .1 / low .2 / medium .4 / high .6 / max .8；`BudgetFloor=1024`；`BudgetFallbackLimit=16384`。
- ✅ **13 个预设**（`:115-142`）：openai-gpt5、openai-o、claude-adaptive、claude-budget、gemini-3-pro、gemini-3-flash、gemini-2.5、deepseek、qwen-hybrid、qwen-budget、thinking-type-toggle、openrouter、model-suffix；每个给出模式/档位/默认档/开关/强度取值（如 gpt5 max→xhigh；deepseek thinking-type + `reasoning_effort`；model-suffix 的 medium→`-thinking`）。`Presets()` 返回 map **浅拷贝**（`:145-151`），注释“调用方只能读取”，但 Config 内的 slice/map 仍共享。
- ✅ **`ValidateLevelRequest`**（`:168-177`）：空、`auto`、`deep`、任意合法档位通过；否则报“思考等级 %q 无效，仅支持 off、minimal、low、medium、high、max、auto、deep”。
- ✅ **`NormalizeConfig(value, wire, maxOutputTokens)`**（`:180-225`）：nil 原样；trim Preset 后按 `Mode==""` 是否应用预设默认（`applyPreset`：mode/levels/default/switch/intensity 分别仅补空）；`Mode==none` → 规范化成 `{Preset, none, Switch:none, Intensity:none}` 并**跳过其余校验**；否则 Mode 必须 ∈ toggle/levels/always；档位 trim 去重并按 `levelOrder` 排序，非档位报错、空报错；模式约束：toggle 恰 2 档且含 off，always 不能含 off，levels 至少 2 档（`:295-311`）；`Default` 必须在档位里；`normalizeSwitch`（thinking-type 的 OnValue 仅 `""|enabled|auto|adaptive`）；`normalizeIntensity`（值/预算映射的键必须在开启档位中且不能是 off；none 清空字段映射；effort 清 budgets 且各值非空、字段在白名单；budget 见下；gemini-level / model-suffix 清字段与 budgets，suffix 不得为空或含空格 `/?#`）；交叉校验：effort-none 需 intensity=effort，budget-zero 需 intensity=budget（`:213-218`）；`wire != ""` 才 `validateWire`。
- ✅ **预算校验** `normalizeBudget`（`:519-533`）：`Budgets` 每档 ≥1024；若 `maxOutputTokens>0` 则必须 **< maxOutputTokens**；字段必须在 budgetFields 白名单。
- ✅ **`validateWire`**（`:313-339`）：开关方式必须支持该 wire；effort/budget 字段必须支持该 wire；gemini-level 仅 gemini；model-suffix 禁 gemini；**gemini 且 intensity=none 时 mode 必须 always**（否则报“需要配置 thinkingLevel 或 thinkingBudget”）。
- ✅ **字段解析** `EffortField/BudgetField`（`:350-365`）：传入空字段返回该 wire 的首个允许字段；传入非空则既原样返回又报告是否在白名单（不在则调用方报“不支持该思考强度/预算字段”）。
- ✅ **legacy 兜底**（`:390-412`）：模型未声明思考能力时：chat/responses → toggle（off/medium，默认 off，omit 关闭）；claude → toggle（off/medium，默认 off，thinking-type 关闭，intensity=budget，medium=1024）；其它（Gemini/插件）→ `ModeNone`。`EffectiveConfig`：模型声明的 `input.Config.CapabilityConfig.Text.Thinking` 优先，否则 `LegacyConfig(wire)`。
- ✅ **档位解析** `ResolveLevel`（`:416-465`）：先校验请求值；配置 nil/`ModeNone`/无档位 → `""`（不写参数）；`""`/auto → `config.Default`；deep → 档位里最后一个非 off/非 max 的档（若没有再取最后档）；命中支持档位 → 原样；请求 off 但不支持关闭 → **最低开启档**（不发会被拒的关闭参数）；其它按 `levelRank` 就近取档、等距取低、**开启请求永不归到 off**；无可用 → off。`ResolvePlan`（`:468-475`）组合两者得 `Plan{Config, Level}`；`Plan.Enabled()` = Level 非空且非 off（`:70-73`）。
- ✅ **`WireForProtocol(protocol, registry)`**（`:537-564`）：三内置接口 → `chat-completion`/`responses`/`claude-api`；registry 为 nil → `""`；否则 `Resolve(protocol)` → `Metadata().TextWire` 优先、次 `AgentWire`、再看 `Create` 路径是 Gemini generateContent → `gemini`；否则 `""`（注释：保存模型配置时确定协议格式，确定不了只做通用校验）。`IsGeminiGenerateContentPath`（`:567-573`）：小写去 query/hash 后以 `:generatecontent` 或 `:streamgeneratecontent` 结尾。
- ❓ 请求档位/配置在“保存时”按当时 wire 校验，换渠道/接口后是否重校验取决于调用方；`Presets()` 浅拷贝可被调用方通过 `Levels`/`Values` 反向污染全局 `presets`；`LegacyConfig` 的“未声明即给默认思考能力”是兼容兜底，是否与新仓 fail-closed 能力声明冲突需主控裁决。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channeladmin/runtime_capability.go:26,74`（`WireForProtocol` + `NormalizeConfig` 保存/归一模型思考能力）；`provider/capability_normalization.go:27`；`agent/context/policy_compiler.go:58-72` 与 `agent/runtime/checkpoint_validation.go:63`（`IsLevel`/`IntentAuto`/`IntentDeep`/`LevelOff`）；`drama/settings.go:85,97`、`ecommerceagent/application_settings_orchestration.go:118`（`IntentAuto`、`ValidateLevelRequest`）；同包 `task_agent.go:17-28`、`task_create.go`、`wire_thinking.go`、`wire_context.go`。
- 下游：`generation.TextThinkingConfig/ThinkingSwitchConfig/ThinkingIntensityConfig` 的类型别名（`:56-61`，类型归 generation、规则归 provider/text）；`model.ChannelInterface*`；`protocol`（`Registry.Resolve`、`Metadata().TextWire/AgentWire/Create`、`OperationPath`）；`agent.go` 的 `CanonicalAgentRequest`。
- 跨域边：`channeladmin → provider/text`（配置归一/校验入口）；`agent/drama/ecommerceagent → provider/text`（思考档位词表）；`provider/text → generation/protocol/model`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：**思考领域的业务规则**密度很高且经过线上打磨——统一档位与意图、开关与强度正交、每 wire 字段白名单、预算比例/1024 地板/小于 maxOutputTokens、档位就近与等距取低、请求 off 不可关闭时降最低开启档、deep 不含 max、gemini 无强度必须 always、model-suffix 禁 gemini、预设表。绿地应保留这些规则并做成纯函数 + 表驱动测试。
- 反例（归属/过载）：573 行文件把产品档位词表与预设（被 5 个非 provider 包 import 的“领域语言”）、后台配置校验（channeladmin 职责）、运行期计划解析、模型能力兜底（generation 职责）、协议字段白名单（protocol 适配器职责）、`InterfaceType→wire` 映射（注册表职责）全放在 `provider/text`。类型却在 `generation`（别名 `:56-61`），规则在 provider，形成“类型/规则分家”。
- 反例：`LegacyConfig` 在模型未声明能力时按 wire 猜默认思考行为（chat/responses/claude 各一套），是隐式兼容兜底；`WireForProtocol` 对未知返回 `""`，把“未知”与“无需思考”混为一谈；`ResolveLevel` 的错误路径与默认路径都退回空/默认档，调用方很难区分“用户请求非法”与“模型不支持”。
- 反例：`presets` 是包级 map（读路径返回浅拷贝，内部 slice/map 可被外部改）；`NormalizeConfig` 里 `Mode==none` 提前返回跳过全部校验；`validateWire` 只在保存时拿得到 wire，运行时换线不重校验；配置里用字符串常量而非枚举类型。

## 5. 绿地重写落点（What if rewriting）

- 落点：按职责拆三处——(a) 档位/意图/预设/配置校验归 `capability/channeladmin`（模型能力配置）或一个共享的 `capability/.../thinking` 包；(b) `Plan` 解析与 per-wire 字段写入归 `capability/provider/text/thinking/internal`（纯函数，输入 typed 请求，输出字段补丁或错误）；(c) `WireForProtocol`/Gemini 路径识别归 `capability/protocol` 的 Registry/Adapter 元数据，`provider/text` 不再自己嗅探。
- 必须改变：枚举类型化（档位/模式/开关/强度不用裸字符串）；`LegacyConfig` 默认策略显式评审——模型未声明思考能力时按 fail-closed 报不支持或由能力声明给默认，不隐式猜；未知 wire/未知协议显式报错；预设改为不可变值或返回深拷贝；计划解析错误与“未配置”用不同类型表达。
- 要保留的语义：6 档顺序与 deep 不含 max、auto 用默认、off 不可关闭降最低开启、就近等距取低、永不把开启请求归 off、预算公式（比例/1024 地板/<max）、字段白名单、模式-开关-强度交叉校验、13 个预设的取值、gemini 特殊规则。
- 最小测试点：`ValidateLevelRequest`/`NormalizeConfig` 的模式×开关×强度组合矩阵与全部错误文案分支；`ResolveLevel`（空/auto/deep/命中/off/就近/等距/无档）；预算边界（1024、maxOutputTokens-1、maxOutputTokens）；`WireForProtocol` 内置×注册表×Gemini 路径×未知；预设应用只补空字段。

## 6. 证据

- `backend/internal/provider/text/wire.go:19-151` — 枚举、字段白名单、预算常量、13 预设与 `Presets`。
- `backend/internal/provider/text/wire.go:168-339` — 档位校验、`NormalizeConfig`、强度/开关/线格式校验。
- `backend/internal/provider/text/wire.go:350-475` — 字段解析、legacy/effective 配置、`ResolveLevel`/`ResolvePlan`。
- `backend/internal/provider/text/wire.go:477-573` — 预设应用、预算校验、`WireForProtocol`、Gemini 路径识别。
- `backend/internal/channeladmin/runtime_capability.go:26,74`、`provider/capability_normalization.go:27`、`agent/context/policy_compiler.go:58-72` — 外部调用点。
