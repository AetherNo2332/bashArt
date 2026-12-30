# 模型协议与前端配置选择器对齐方案（2026-12-21）

> 状态：L1+L2 已施工完成（2026-12-21），验收全绿。本文是施工摘要，真相源为 `AGENTS.md` / `backend/ARCHITECTURE.md` / 本文引用的侦察证据。
> 老项目 `open-ai-canvas-pr3` 只读侦察，不复制目录结构、不搬 antd/store，不搬 `protocol ===` 分支。

## 施工结果（2026-12-21）

L1+L2 全部落地，后端 `go test -race ./capability/protocol/...` + arch 0 findings，前端 `bun run verify` 全绿（i18n 2939×2 / 1530 tests / guard / size B1-B3）。commit 链（均未 push）：

| commit | 内容 |
|---|---|
| `476010394` | 后端协议目录 `GET /admin/protocols` 只读出口 + 窄测 |
| `f30aad7af` | manifest 能力规格声明段 + 首批 4 协议声明数据 |
| `5a1356153` | 前端 `capabilities/protocol` 五件套 |
| `4d8db4a6c` | assembly 挂载 `/admin/protocols` |
| `bb1ead3e2` | 前端协议选择器 + 能力配置编辑器组件 |
| `df5c7d257` | capabilities 运行时下发（生成期函数 + 陈旧检查，规避 G4 禁止的包级 var） |
| `da37ba92b` | assembly 注入 Capabilities 到出口 |
| `f95f12a41` | 前端集成接线（app 装配 / admin 端口 / hooks / i18n 源文案） |
| `f912a439f` | i18n 生成物 |

**关键实现决策**：capabilities 用"运行时下发"而非 codegen 前端镜像表——值域唯一真源是 `manifests/*.json`，用确定性 `gen` 生成函数内字面量（无包级 var，过 G4）+ 逐字节陈旧检查；前端读 `/admin/protocols` 行里的 `capabilities`，不固化任何值域。`CapabilityProvider` 端口放 `api/contract.go`（非 deps.go）规避 G3。

**已对齐的能力**：
- 协议选择器 `ProtocolSelect`：替换 channel-model-dialog 的裸 protocol 文本框，选项从 `Registry.List` 派生、按 capability 过滤、零硬编码。
- 能力配置编辑器 `CapabilityEditor`：按 `capabilities` 声明的 `Control`/`Kind` 派生控件与文案，零 `key ===` 映射表。

**剩余缺口（诚实登记，需后续决策）**：
1. **能力编辑器在逻辑模型 revision 发布弹窗走降级 Textarea**：`PublishDialog` 的列表行不带 protocol，`capabilitySpec` 传 undefined。根因是语义未定——逻辑模型 revision 的能力规格应来自自身冻结的 `capabilitySpecJSON` 还是渠道模型 protocol，需产品决策；本轮不强接。hook 已预留 `protocolId`，行一旦带 protocol 即自动注入编辑器。
2. **首批协议仅 4 个**（deepseek-chat / chat-completion / openai-image / seedance-videos-compatible），用户点名的 gemini / banana / minimax / openai-response / newapi 等 9 个待 W2 同模板补；banana 是模型名（随 gemini-image），非独立协议。
3. **L3 未做**（Agent 模型选择消费 spec + 跨渠道分组），按本轮范围 L1+L2 收口。

## 1. 结论与范围

后端"协议翻译"已作为能力包落地（`capability/protocol`：contract/manifest/registry，纯翻译层），
逻辑模型目录及全部写路径也已落地（`capability/logicalmodel`）。**缺口集中在三处**：

1. 协议目录没有 HTTP 出口——前端拿不到可枚举的协议清单；
2. 前端没有 `capabilities/protocol` 能力包，也没有协议选择器 / 能力配置编辑器——
   admin 里 `protocol`/`capability` 是裸文本框，`capability_spec_json` 是两个裸 textarea；
3. 能力规格（ratios/resolutions/voices/defaults/references…）没有声明真源，
   老项目用 **41 处 `protocol === 'xxx'` 硬编码**承载——这正是用户要求消除的"硬编码"。

对齐目标 = **协议目录出口 + 前端能力包 + 声明驱动的配置界面**，分三层（L1 数据链路 / L2 配置界面 / L3 消费侧）。

> **2026-12-26 后置注记**：H-CHANNEL-20 已落（`ab848e55c`）：logicalmodel wire 的能力规格 / 默认选项字段为 `capability_spec` / `default_options`（`json.RawMessage` 对象），不再以 `*_json` 字符串透传；admin 表单已结构化。本文 2026-12-21 的「裸文本框 / `capability_spec_json` textarea / `CapabilitySpecJSON`」为当时现状记录（`*_json` 仅保留为 DB 存储列名）。

## 2. 侦察关键发现

| 面 | 证据 | 结论 |
|---|---|---|
| 协议包规模 | `open-ai-canvas-pr3/plugin-packages/` 113 个含 manifest 目录 / 122 provider：text 36 / image 36 / video 47 / audio 3 | 清单已列，见 §4 |
| 新 manifest 契约 | `backend/capability/protocol/manifest/internal/manifest.go:44-79` | 只承载静态 path/body 模板 + 响应路径，**不承载 option 元数据 / 能力规格** |
| Metadata 可见字段 | `api/contract.go:161-177` | `id/version/name/vendor/description/categories/scopes/enabled` 已 json 可见；`RequiresPublicMediaURLs/DetachedPolling/IdempotentCreate` 是 `json:"-"` |
| 注册链路 | `api/deps.go` + `module.go:16-29` + `registry/internal/registry.go` | 无包级单例、无后置注册，声明驱动已成立 |
| 协议 HTTP | `protocol` 包无 `surface/http`；`cmd/server` 无协议路由 | 必须新增出口 |
| 装配挂点 | `backend/assembly/workbench.go:274-325`（`adminHook` 已存在） | 路由注册在共享文件，集成者改 |
| 前端现状 | `features/agent/model/model-selection.ts`(35 行)、`types.ts:451` `ModelOption{id,label,requirements}` | 仅 4 个 bool 的 Agent 文本选择器，无协议/能力/渠道/价格概念 |
| 老前端四类 | `model-capabilities.ts` 840 行 / `model-capability-editor.tsx` 1121 行 / `model-picker.tsx` 771 行 / `generation-contract.generated.ts` 892 行 | A 声明 / B 纯投影 / C codegen / D 硬编码+antd，逐项分类见 §3 |
| 硬编码量 | `model-capabilities.ts` 中 `protocol ===` 字面比较 **41 处**，约 26 个协议 ID | 必须声明化，不可 elif 搬家 |

## 3. 核心架构决策（不硬编码的落点）

| # | 决策 | 理由 / 落点 |
|---|---|---|
| D1 | **协议级能力默认值声明化**：扩展 `protocol/manifest` 的 document 结构，新增 `capabilities` 段（text/image/video/audio 各自的 ratios/resolutions/durations/voices/quality/maxOutputs/references/parameters，以及每个字段的 `Control`/`Kind` 元数据） | 老项目 41 处 `protocol ===` 本质是"该协议的值域与默认值"，属声明数据；新项目 `logicalmodel.Revision.CapabilitySpecJSON` 只承载**模型级冻结快照**，不承载协议级默认值——两者职责不同，不可混为一谈 |
| D2 | **跨端清单三件套**：manifest 声明为唯一真源；字节稳定的 `go generate` 产出前端 DTO；陈旧检查 + 禁手写镜像（扩展 `guard.mjs` 的 `declaration-mirror` 覆盖 `protocol === '<字面量>'` 与 key→控件/文案映射） | `AGENTS.md` §2.1 声明驱动；不建三件套即登记为债、不许"先手写以后 codegen" |
| D3 | **模型级快照不重算**：`logicalmodel` 发布 revision 时从"协议默认值声明 + 管理员覆盖"合成 `capabilitySpecJSON` 冻结；前端只读快照，不在前端拼默认值 | 发布不可变 revision 已实现；避免前端第二份默认值逻辑 |
| D4 | **前端零硬编码**：协议选择器从 `Registry.List` 派生，能力编辑器从生成 DTO 的 `Control`/`Kind` 派生控件；禁止 `key === '<字段名>'` 控件/文案表；文案进 i18n | 前端 G6（禁中文字面量）、G31（feature 不值导入能力包实现）、声明单一真源 |

> D1 是本方案唯一的架构级扩张，需你拍板。若同意，manifest 从"薄翻译声明"升级为"薄翻译 + 能力规格声明"，仍不含凭据/计费/轮询租约，不违反能力包边界。

### D1 补充论证：老项目硬编码适不适合灵活插拔？

**答：不适合——这正是要消灭它的理由。** 但对"协议"必须拆两层，否则会误解 D1：

| 层 | 性质 | 去向 |
|---|---|---|
| 协议适配器（`BuildCreate/ParseCreate/Poll`，请求翻译、凭据注入、DSL） | 稳定、按协议固定、含密钥与行为逻辑 | **留在代码里**（已是 `capability/protocol` adapter），不进声明、不需要运行时插拔 |
| 能力规格（ratio/resolution/voice/duration/默认值/Control/Kind） | 随渠道与模型变化，前端选择器必须区分 | **声明化**：manifest 声明 → codegen → 前端只读生成物 |

老项目 41 处 `protocol ===` 硬编码散在 `model-capabilities.ts` 840 行、覆盖约 26 个协议 ID，
每加一个协议或改一个值域都要改前端代码 + 重新发版，且与后端 catalog 构成"同一事实两份实现"。
它命中 AGENTS.md §2.1 明令禁止的"第二份清单"与 `key === '<字段名>'` 分派——**不是可插拔的资产，是债**。

因此 D1 ≠ 把 41 个 elif 搬进 manifest，而是：只把"前端需要区分的行为"声明化。
声明化后加协议 = 加一份 manifest 声明数据，不改前端代码——这才是可插拔。用户点名的 13 个协议
若靠硬编码要写 13 轮 elif，靠声明只是 13 份数据，差异即价值所在。

## 4. 协议清单与首批建议

**全量清单**（按 capability）：text 36 / image 36 / video 47 / audio 3，共 122 provider，详见侦察记录。
字段映射：老 manifest 的 `apiVersion/id/name/version/description/capabilities/scopes/create/poll/cancel/response.statusMap`
可落新 schema；`documentation/permissions/configuration.fields/auth/baseUrl` 设计上不进 adapter（凭据由 trusted host 注入）；
`parameters/imageParameters/textWire/requiresSecretKey/validations` 及表达式 DSL（`$coalesce/$if/$map`）新契约不承载。

**首批迁移集合（用户点名品牌，已映射到精确协议 ID）**：

| 用户品牌 | 协议 ID | capability | 生命周期 | 复杂度 |
|---|---|---|---|---|
| deepseek | `deepseek-chat` | text | 同步 bearer | 低（3.8KB manifest） |
| openai gpt | `chat-completion` | text | 同步 bearer | 低（4.2KB） |
| openai gpt | `openai-response` | text | 同步 bearer | 中（responses wire） |
| openai gpt | `openai-image` | image | 同步 bearer | 中（option 元数据） |
| openai gpt | `newapi`（OpenAI Videos/Sora） | video | 异步 poll | 中 |
| gemini | `gemini-generate-content` | text | 同步 | 中（google-api-key） |
| gemini | `gemini-image` | image | 同步 | 中（resolutionUsesQuality） |
| gemini | `gemini-veo` | video | 异步 poll | 中 |
| banana（= Gemini Nano Banana，非独立协议） | 归入 `gemini-image` / `wavespeed-image-edit` 模型名 | image | — | 走模型名识别，不建新协议 |
| seedance | `seedance-videos-compatible` | video | 异步 poll | 中（3.8KB） |
| seedance | `volcengine-ark-video` | video | 异步 poll | 高（5.2KB + validations） |
| minimax | `minimax-text-native` | text | 同步 bearer | 低 |
| minimax | `minimax-image` | image | 同步 bearer | 低 |
| minimax | `minimax-video` | video | 异步 poll | 高（6.8KB） |

**关键澄清**：
- **banana 没有独立协议**——它是 Google Gemini 2.5 Flash Image 的模型代号（老项目 `model-picker.tsx:751` 按模型名 `nano banana`/`nanobanana` 识别，文案归 Gemini），
  在 `gemini-image` 或 `wavespeed-image-edit` 渠道下以模型名形式存在。所以它随 `gemini-image` 一起对齐，不单列协议。
- 这批约 13 个协议，比原方案的 4 个 representative 大，且含 validations/DSL 较重的 `volcengine-ark-video`、`minimax-video`。
  **建议做法**：W1 先落 4 个轻量代表打通声明链路（deepseek-chat / chat-completion / openai-image / seedance-videos-compatible），
  W2 用同一套声明模板批量补其余 9 个——避免第一批就卡在 DSL 复杂度上。

避开：`anthropic-messages`（agentResponse + 3 条 validations）、`lxmone-*`（单包 8 provider）、
midjourney 系（多 provider + 大量 option）——留后续批次。

## 5. 写域拆分与批次规划

共享文件（`docs/**`、`assembly/**`、`app/adapters/**`、`features/admin` 的 types/ports/registry/index/messages、i18n 生成物）**只由集成者（主 agent）改**，子 agent 只在自己独占写域内动。

| 波次 | Agent | 独占写域 | 交付 |
|---|---|---|---|
| W1-A | manifest 声明 | `backend/capability/protocol/manifest/**` + `backend/capability/protocol/manifests/**`（新） | D1 schema 扩展 + parser 校验 + 4 个协议声明数据 + 单测 |
| W1-B | HTTP 出口 | `backend/capability/protocol/surface/http/**`（新） | `GET /admin/protocols?surface=&capability=` + 窄测契约 |
| W1-C | 前端能力包 | `web/src/capabilities/protocol/**`（新） | contracts/ports/adapter/index + adapter 窄测；仅定义契约，不接线 |
| W2-A | 前端配置界面 | `web/src/features/admin/ui/**` 新组件（picker/editor） | 从生成 DTO 派生的协议选择器 + 能力编辑器，替换裸文本框 |
| 集成者 | 主 agent | 共享文件全部 | 装配接线、DTO 翻译、registry 声明、i18n:gen、守卫、逐批 commit |

W1 三 agent 写域不重叠可并行；W2 依赖 W1 的 DTO 契约。每批完成后集成者验证 + 精确 `--only` commit，不 push。

## 6. 验证矩阵

- 后端：`check.ps1` + `go run ./scripts/arch --scope capability/protocol` + `go test -race ./capability/protocol/...` + `go test ./assembly -run <wiring>`（禁 `./...`）
- 前端：`bun run i18n:gen && bun run verify`（i18n:check → typecheck → test → build → guard → size）
- 守卫重点：G1/G4/G5（handler 落点）、G29/G30/G31（能力包边界）、G6（中文字面量）、B3（入口轻壳）、declaration-mirror（新）

## 7. 决策记录（2026-12-21 用户拍板）

1. **范围**：L1+L2（协议目录出口 + 前端能力包 + 协议选择器/能力编辑器替换裸文本框）。L3 本轮不做。
2. **首批协议**：用户点名 deepseek / openai gpt / gemini / banana / seedance / minimax，已映射到 §4 的精确协议 ID。
   banana 澄清为 Gemini 模型名（非独立协议），随 `gemini-image` 对齐。
3. **D1**：以 §3 补充论证为准——只声明"前端需区分的能力规格"，适配器行为留代码。
   manifest 扩 `capabilities` 段（薄声明，不含凭据/计费/租约），按此施工。

### 施工节奏

- W1（4 轻量代表打通链路）：deepseek-chat / chat-completion / openai-image / seedance-videos-compatible。
- W2（同模板批量补 9 个）：openai-response / newapi / gemini-generate-content / gemini-image / gemini-veo /
  volcengine-ark-video / minimax-text-native / minimax-image / minimax-video。
- 每批按 §5 写域派发子 agent，共享文件集成者改；每批验证 + 精确 commit，不 push。

## 8. 债务登记（2026-12-21 落档）

三项缺口按 `AGENTS.md` 的债务条目规范登记：写清现状、根因、退出条件、触发时机；
**"以后做"不是合法债务条目，退出条件必须可机械判定**。本轮只登记不施工。

### DEBT-PROTO-01：能力事实归渠道 vs 产品承诺归模型（✅ 已实现·已销项 2026-12-26）

> **2026-12-26 销项回填**：后端门禁退出条件已实现——①`capabilityguard.Covers`（`backend/capability/logicalmodel/capabilityguard/capabilityguard.go:47`）/ `CoversSpec`（`:74`）+ 窄测覆盖 operations / 区间 / 值域 / 预设 / 空值通配 / 解析失败（`capabilityguard_test.go`，提交 `c8b146c78`、`63ba19ad6`）；②`SaveRoute` 能力不匹配 → `api.ErrCapabilityMismatch` 且无 store 写入（`logicalmodel/module.go:303-305`、`module_test.go:192-193`）；③`routing` 候选按能力过滤（`routing/internal/routing.go:97`、`routing_test.go:154` `TestCandidates_FiltersInsufficientCapability`）；④`ChannelModelAccess` / `ChannelAccess` DTO 带出 `CapabilityConfig`（`logicalmodel/api/contract.go:229,252`）并经 Deps 注入 routing（`module.go:74,82`）；⑤相关包窄测 + `arch --quiet` 0 findings。前端编辑器接线（`capabilitySpec` 非 undefined）仍属后续前端批次，不属后端门禁退出条件（§8 原文口径不变）。

> **2026-12-21 裁决**：语义争议已消解，真相源见 `capability-fact-vs-product-promise-2026-12-21.md`。
> 结论：**两层都留，真源唯一——事实归渠道、承诺归模型、发布期覆盖校验、路由期按能力过滤**。
> 用户"逻辑模型支持但渠道不支持则调用失败"的观察成立，但"砍掉逻辑模型"是过度推论。

- **现状**：`logical-revision-dialog.tsx` 的 `capabilitySpec` 恒为 undefined，能力编辑器走降级 Textarea；
  `routing/internal/routing.go:44-89` 的 `Candidates()` 只按 enabled/weight/group 过滤，不校验渠道能力，
  用户担心的"承诺超出渠道能力导致调用失败"当前真实存在。
- **根因（契约层，非漏字段）**：
  1. `Revision.CapabilitySpecJSON`（`contract.go:67`）是**冻结的 value**（用户选了什么），不是 spec（能选什么），
     拿它当编辑器 schema 是类型错位；
  2. `Route` 把 revision 绑到 N 个 channel model（`Routes(ctx, revisionID) []Route`，`contract.go:217`），
     每条路由的 protocol 可能不同，"当前 revision 的 protocol"**没有唯一解**；
  3. 能力事实的物理真源是 `ChannelModel.CapabilityConfigJSON`，不在逻辑模型侧。
- **裁决（替换原 A/B/C 三选一）**：C 的归属 + B 的校验——spec 住在逻辑模型（产品承诺），
  真源是渠道能力；`SaveRoute` 发布期校验覆盖（fail-closed）、`Candidates` 路由期按能力过滤。
  判定不变量落 `capability/logicalmodel/capabilityguard/`（纯函数、无 IO），经 Deps 注入 routing。
  详见定调文档 §4/§5/§6。
- **退出条件（按定调文档 §6 六条 INV 机械验收）**：
  ①`capabilityguard.Covers` 窄测覆盖 operations/区间/值域/预设 + 空值通配/解析失败（schema 用 generation CapabilitySpec，见定调文档 §5 施工期修正）；
  ②`SaveRoute` 窄测：能力不匹配 → `ErrCapabilityMismatch` 且无 store 写入；
  ③`routing` 窄测：能力不足候选被过滤；④`ChannelModelAccess`/`ChannelAccess` DTO 带出 `CapabilityConfigJSON`；
  ⑤后端 `go build/test ./capability/{channeladmin,logicalmodel}/...` + arch 0 findings。
- **前端编辑器接线**（本裁决的后续一批，非后端门禁退出条件）：`AdminModelView` 携带所选渠道能力声明后，
  `logical-revision-dialog` 的 `capabilitySpec` 非 undefined，编辑器实测生效。
- **施工批次**：A1(channeladmin)/A2(capabilityguard)/A3(logicalmodel api) 并行 → B(logicalmodel module+routing+surface)
  → 集成者改 `assembly/workbench_channel_access.go`；写域隔离见定调文档 §7。

### DEBT-PROTO-02：待接协议声明数据（首批 4 个之外）

- **现状**：`manifests/*.json` 仅 4 个（deepseek-chat / chat-completion / openai-image / seedance-videos-compatible）。
- **待补清单（§4 §7 已映射，同模板批量补）**：
  `openai-response` / `newapi` / `gemini-generate-content` / `gemini-image` / `gemini-veo` /
  `volcengine-ark-video` / `minimax-text-native` / `minimax-image` / `minimax-video`（9 个）。
  **banana 不单列**：是 Gemini 2.5 Flash Image 的模型名，随 `gemini-image` 生效。
- **退出条件**：9 份声明数据落 `manifests/`，`gen` 重生成 + 逐字节陈旧检查通过，
  `go test ./capability/protocol/...` 全绿，前端无需改动（声明驱动，运行时下发）。
- **触发时机**：无前置依赖，可随时按 §5 W2 批量派发；`volcengine-ark-video` / `minimax-video`
  含 validations/DSL 较重，建议单独一批，不阻塞其余 7 个。
- **风险（2026-12-21 裁决更新）**：`newapi` 网关本体已定型（开源 new-api），风险不再是"等网关定型"——老项目实为 **4 种不同构 wire profile**（channel-1 `/v1/videos` 嵌套 / channel-2 `/v1/video/generations` 扁平 / newapi-chat `/v1/chat/completions` / builtin multipart），现有 manifest schema 无法 1:1 承载多候选响应与 body DSL。用户拍板 **全 profile 建模**：扩 schema + 落 4 份声明，详见 `debt-rulings-2026-12-21.md` §1。

### DEBT-PROTO-03：L3 消费侧对齐

- **现状**：`features/agent/model/model-selection.ts`(35 行) 仅 4 个 bool requirements 过滤；
  `ModelOption{id,label,requirements}` 无协议/能力/渠道/价格维度。老项目 `model-picker.tsx`(771 行)
  + `model-picker-groups.ts` + codegen 值域整套未对齐。
- **范围**：①Agent 模型选择从 protocol capabilities 派生能力维度（替掉 4 个 bool）；
  ②跨渠道分组（groupModelsForPicker / modelChannelLabel 纯投影）从目录派生；
  ③若引入 codegen 值域，走跨端清单三件套并登记到 `declaration-ledger.md`。
- **退出条件**：①`ModelOption` 的能力维度来自 capabilities 声明、无 `protocol ===` 硬编码；
  ②分组纯投影函数有窄测；③`guard.mjs` 的 `declaration-mirror` 覆盖 agent/model 下的按字段名分派；
  ④前端 `bun run verify` 全绿。
- **触发时机**：DEBT-PROTO-02 完成后（需足够协议样本验证分组）；写域 `features/agent/**` + `capabilities/protocol` 消费侧。
- **依赖**：DEBT-PROTO-02（协议覆盖度不足时分组观测不到多协议场景）。

> 三项债务均**未施工**，本轮只完成登记。上层 `declaration-ledger.md` 已登记 protocol capabilities 声明清单条目。
