# 消费域统一操作层 + 对内 agent / 对外 CLI/MCP 暴露面 + MCP/CLI 与 HTTP 授权统一到 identity 能力包（设计稿）

> **状态：设计稿（待评审），不是已裁决。** 本文只做设计收敛与侦查结论固化，不声称任何未落盘能力已实现。
> **复核日期：2026-12-20。**
> **证据来源**：主 agent 本机实跑 codegraph reindex；本稿逐文件复核契约与实现（`Read`/`Grep` 只读）；CLI 命令树来自本机 `higgsfield --help` 实跑记录 `docs/build/higgsfield-cli-usage-guide-2026-12-20.md:3-4`；Higgsfield 供能机制沿用 `docs/design/gen2/higgsfield-mcp-agent-capability-recon-2026-12-20.md` 的 Part A/B/C 侦查结论。
> **快照说明**：复核时工作区存在并发施工（`identity` / `publicsettings` / `auth-scene` 等写域），本文引用的是 2026-12-20 工作树快照中的符号；行号可能随并发提交漂移，回溯请以「文件路径 + 符号名」为准。

## 0. 结论先行

| # | 裁决 | 性质 | 关键证据 |
|---|---|---|---|
| 1 | 统一操作层 = **一份 `toolapi.Spec` 声明目录 + `agentgateway` 执行语义**；agent / HTTP / CLI / MCP 都只是投影，不是三套实现 | 设计裁决（部分已落盘） | `backend/foundation/toolapi/toolapi.go:44-55,136-140`；`backend/modules/drama/surface/agent/provider.go:52-96` |
| 2 | `Spec.Surfaces` 是暴露面开关；默认 `{"agent"}`，外部投影**只挑显式标注 `"mcp"` / `"cli"` 的 Spec**（fail-closed） | 设计裁决（**过滤逻辑未落盘**） | `toolapi.go:48`；`toolcatalog/catalog.go:95-118` 目前不校验/不过滤 `Surfaces` |
| 3 | 电商不能做成一个大域：按四条独立能力轴拆 `ecommerce/cards`、`ecommerce/photoshoot`、`ecommerce/brand`，建站独立成包；共享的「prompt 增强 + 生成」回流 generation/skills | 设计提案（域未落盘） | CLI 用法文档 `:75-77,221-226`；`backend/modules/` 当前仅 4 域 |
| 4 | **扩展现有 `capability/identity`，不新建 auth 能力包，也不让 MCP/CLI 各自造认证** | 核心裁决（Part 3） | `backend/capability/identity/api/contract.go` 全文；`backend/capability/task/authorization/authorization.go:14-16,89-99` |
| 5 | HTTP 授权与 MCP/CLI 共用同一套：`identity` mint principal → `TargetAuthorizer` 判 target → 投影层只做 transport；admin gate 收敛到 Capability 阶梯 | 设计裁决（admin gate 现为 role/字面量，待收敛） | `backend/assembly/admin_auth.go:23-62`；`foundation/identity/identity.go:19-32` |
| 6 | 三种凭证严格分工：worker grant（5 分钟一次性）、control grant（24h 可重复验证）、agentgateway 冻结 HS256（B02 单一事实源）；外部 access token 不新造 HS256 格式 | 边界裁决 | `identity/api/contract.go:38-89`；`agentgateway/tokens.go:15-24,42-77` |

---

# Part 1 — 核心裁决：统一操作层 = 一份声明 + N 种投影

## 1.1 一句话裁决

**统一操作层不是「每个域各建 agent / CLI / MCP 三套实现」，而是「域包用 `toolapi.Spec` 声明一次、用 `toolapi.Provider.Invoke` 执行一次，`agentgateway` 提供调用语义，四种面各自做薄投影」。** 任何「为了 MCP 改工具实现」或「CLI 另写一份命令清单」都视为违规，对齐 `AGENTS.md:52-54` 的声明单一真源。

## 1.2 分层与投影表

| 层 | 现状 | 职责 | 证据 |
|---|---|---|---|
| 域包（注册面） | 4 个已落盘：`canvas` / `drama` / `project` / `workbench` | 实现 `Tools() []Spec` + `Invoke(ctx, Call)`；只导出本域 DTO/接口；严格输入 schema | `backend/modules/` 目录盘点；`toolapi.go:136-140`；`drama/surface/agent/provider.go:52-96,107-120` |
| 统一操作层 | `foundation/toolapi` + `foundation/toolcatalog` + `capability/agentgateway` | 声明目录（名字 `<domain>.<resource>.<verb>`、版本、schema、`Write`/`Approval`/`Cost`）；执行语义（幂等 journal、owner check、审批、租约） | `toolapi.go:15-16,44-55,73-80`；`toolcatalog/catalog.go:138-174`；`agentgateway/operations/operations.go:104,158,171,217` |
| 投影① `surface/agent` | **已落盘**：drama 4 个只读工具 | 内部 agent 运行时面；每次 Invoke 重新授权 | `drama/surface/agent/provider.go:30-50,122-129`；`backend/assembly/agent.go:32-46,76-89` |
| 投影② `surface/http` | **已落盘**：各 module 的 HTTP 面 | 前端面；只投影 `Session.Cookie`，不自行定 cookie 策略 | `identity/api/contract.go:271-280`；`identity/surface/http/handler.go:558-560` |
| 投影③ MCP | **待建** | `tools/list` / `tools/call` 从 catalog 派生；OAuth 由 identity 承担 | 设计提案；参见 `higgsfield-mcp-agent-capability-recon-2026-12-20.md:307,320-327` |
| 投影④ CLI | **待建** | 命令组 / `--json` / `--wait` 从同一 catalog 生成；高层 command 编排细粒度 Spec | 设计提案；同上 `:281-285,351` |

## 1.3 `Surfaces` 取值域与 fail-closed 规则（P0 冻结项）

| 项 | 裁决 | 现状与差距 |
|---|---|---|
| 取值域 | 建议白名单 `agent` / `mcp` / `cli` / `http`；新增取值需评审 | `Spec.Surfaces` 只是 `[]string`，无取值校验（`toolapi.go:48`；`toolcatalog/catalog.go:95-118` 未校验） |
| 默认值 | 未显式标注时视为 `{"agent"}`；**绝不隐式外放** | 现有 drama 4 工具明确写 `Surfaces: []string{"agent"}`（`provider.go:58,68,78,88`） |
| 投影过滤 | MCP 投影只收含 `"mcp"` 的 Spec；CLI 只收含 `"cli"` 的 Spec；缺失/未知值一律不暴露 | 过滤逻辑**尚未落盘**，须在投影 adapter 实现，不得改 catalog 语义（`catalog.go:165-174` 仅返回深拷贝） |
| 写工具门槛 | `Write=true` 且 `Approval==ApprovalNone` 的 Spec 在 `toolcatalog.New` 即被拒绝 | **已落盘**：`toolcatalog/catalog.go:106-108`；写工具必须带审批策略 |
| 幂等 | 写调用必须带 `IdemKey`；`agentgateway/operations` 以 `(owner_user_id, idem_key)` 唯一，intent→succeeded/failed | **已落盘**：`toolapi.go:73-80`；`operations/operations.go:104,158,171`；`operations/operations_test.go:207` |

## 1.4 对外面必须补的三样内部面没有的语义

| # | 缺口 | 内部 agent 面怎么做 | 对外面（MCP/CLI）必须怎么做 | 状态 |
|---|---|---|---|---|
| ① | 外部身份 → 可信 Principal | 由 worker lease / assembly 注入 `PrincipalView`；`toolapi.go:65-71` 明确「minted by auth, never inferred from password/body/run metadata」 | OAuth（PKCE / device code）→ `identity` 解析/铸造 principal；**禁止从请求体反推 owner**；网关 `RequireDelegatedOwner` 语义继续生效（`tokens.go:284-291`） | 原语已落盘，外部流程待设计 |
| ② | 无面板时的写工具审批 | 平台统一面板 + `AgentApproval` 凭证（`agentgateway/approval.go:182-195,280-302`） | MCP elicitation / 带外确认 / 预授权 scope；在 approval 未设计前**不开放写工具** | 未落盘 |
| ③ | 无 run/lease 时的调用表示 | `Call.Run` 必需 `run_id` + `lease_id`（`toolapi.go:57-63,212-214`） | 网关代持 lease（内部 run 包装外部调用），或首期只开放只读工具；两条路二选一后冻结 | 未落盘 |

## 1.5 两级粒度：同一 catalog 声明两种投影，不是两份清单

| 粒度 | 形态 | 例子 | 来源 |
|---|---|---|---|
| 细粒度 `Spec` | MCP tool / 单次能力调用，严格 JSON Schema，`<domain>.<resource>.<verb>` | `higgsfield generate create nano_banana_2 --prompt ...`（能力层原子生成） | CLI 用法文档 `:98,110-128` |
| 高层 `Operation` / workflow | CLI command / skill 制品，编排多个细粒度 Spec，**是前者的编排而非第二份手写清单** | `higgsfield product-photoshoot create --mode lifestyle_scene ...`（高层意图→后端拼 prompt→调能力层） | CLI 用法文档 `:223,226`；`higgsfield-mcp-agent-capability-recon-2026-12-20.md:96,136` |

> 关键洞察：Higgsfield 用 CLI 把「能力层」与「消费域层」的边界显式暴露——`generate create` 与 `product-photoshoot` 共存，后者不是前者的复制品，而是把 prompt 模板/参考图/品牌规则留在后端的高层意图入口（CLI 用法文档 `:221-226`）。

## 1.6 已落盘操作层事实清单

| 事实 | 证据 |
|---|---|
| `Spec` 字段：`Name` / `Version` / `Surfaces` / `Scopes` / `InputSchema` / `OutputSchema` / `Write` / `Approval` / `Cost` | `backend/foundation/toolapi/toolapi.go:44-55` |
| `CostHint` 注释明确「display hint only; never participates in billing decisions」 | `toolapi.go:37-42` |
| catalog 校验：版本 ≥1、approval 枚举合法、写工具需审批、schema 合法、禁重名重版本 | `backend/foundation/toolcatalog/catalog.go:95-118,138-163` |
| drama agent 只读 4 工具，全部 `Surfaces:{"agent"}`、`Write:false`、`ApprovalNone`，Invoke 每次重新鉴权 | `backend/modules/drama/surface/agent/provider.go:44-96,122-129` |
| 注释明确「不写剧本、不确认、不提交生成、不计费」 | `provider.go:1-4,197-217` |
| 离线 schema 导出与运行时共用同一 provider 构造器 | `backend/assembly/agent.go:32-46,62-89` |
| 操作 journal：`Begin` / `Complete` / `Fail` / `Get`，owner+idem_key 唯一 | `backend/capability/agentgateway/operations/operations.go:104,158,171,217`；`operations_test.go:207` |

---

# Part 2 — 消费域细分设计（以电商为例）

## 2.1 为什么 ecommerce 不能做成一个大域

| Higgsfield 能力轴 | CLI 证据 | 不变量 / 失败语义 | 合并成一个域的后果 |
|---|---|---|---|
| `marketplace-cards` | `docs/build/higgsfield-cli-usage-guide-2026-12-20.md:75,222` | 主图/A+ 模块**合规图卡**；后端 prompt 增强 + 私有模板，返回模型参数再生成 | 合规规则与摄影 mode 混在一个 provider，第二条不变量出现 |
| `product-photoshoot` | 同上 `:76,223` | 产品摄影 **mode 增强**，提交高层意图 + mode，后端拼结构化 prompt | 与图卡共用「生成」但失败语义不同（合规拒绝 vs 模式参数错误） |
| `brandkit` | 同上 `:249`；recon `:95,96` | 品牌视觉系统创建/延展；链式调用多个生成器 + 本地确定性工具，**规则回流能力包** | 品牌规则被锁在电商域内，第二域要用时只能复制 |
| `website` | CLI 用法文档 `:77,224` | 全栈建站 + repo/deploy/secrets/DB；**deploy 与 publish 是两个独立动作** | 长事务、部署状态机与图卡短调用同域，失败补偿语义污染 |

> 四条轴各自守一条不变量、一类消费者需求，符合 `AGENTS.md:48` 的「一条能力轴」命中即拆判据；recon 文档已把 `creation` / `ecommerce` 标为「待落盘」（`higgsfield-mcp-agent-capability-recon-2026-12-20.md:240`）。

## 2.2 建议拆分表（设计提案，全部未落盘）

| 建议包 | 承载 | 回流能力包 | 禁止 |
|---|---|---|---|
| `backend/modules/ecommerce/cards` | 图卡合规、A+ 模块编排、商品图引用事实 | 生成→`generation`/`task`；资产→`assets`；报价→`billing`；合规规则→`skills`/策略 | 不自判模型能力、不算钱、不拼 URL |
| `backend/modules/ecommerce/photoshoot` | 产品摄影 mode 语义、批量张数、结果对账 | prompt 增强 + 生成→`generation/skills`；任务→`task` | 不复制 cards 的模板表；不自建 `op_id`/`lease_id` |
| `backend/modules/ecommerce/brand` | 品牌视觉系统创建与延展、版本钉住 | 规则回流 `skills`（目录制品）；资产版本→`assets` | 不在域内维护第二份技能清单 |
| `backend/modules/website`（独立包） | 建站、repo 访问、部署与发布分离、DB/secrets 控制面 | 权限→`identity`；事件→`eventbus`；密钥→能力包 | 不把部署状态机塞进电商域 |
| 共享 `generation/skills` | 「prompt 增强 + 生成」是共性能力，归能力包/技能目录 | 单一真源 | 域内不得各自拼 prompt 模板第二份 |

## 2.3 时点与纪律对齐

| 判据（`AGENTS.md`） | 本案应用 |
|---|---|
| §2.1 一条能力轴（`:48`） | 图卡 / 摄影 / 品牌 / 建站四条轴各自独立 → 拆 |
| §2.1 可伪造性（`:49`） | 生成、资产、权限、任务都要注入 fake → 端口边，域只声明窄接口 |
| §2.1 归属唯一（`:50`） | 品牌规则、prompt 模板、商品素材只能有一个写者 → 回流能力包 |
| §2.1 第二份实现（`:51`） | 域内算价 / 判 owner / 拼 URL / 自建幂等键 → 违规，回流 capability |
| §2.1 声明单一真源（`:52-54`） | 工具清单只能来自 `toolapi.Spec` catalog；CLI 命令从它生成 |
| §3.1 薄厚原则（`:88-95`） | **顺序与补偿是本分，单价与账本是越界**；域只做领域语义映射与编排 |

**最佳时点**：`backend/modules/` 当前只落盘 `canvas` / `drama` / `project` / `workbench`，`ecommerce` / `creation` / `shortplay` 均未落盘（recon `:165`）。此时拆分是零迁移成本；一旦先落一个「大 ecommerce」再拆，就要付数据归属与工具名迁移成本。

---

# Part 3 — 认证/授权统一调研与裁决（重点）

## 3.1 结论先行

> **扩展现有 `capability/identity`，不新建 auth 能力包，也不让 MCP / CLI 各自造认证；HTTP 授权同样收敛到这一套。**

理由：`identity` 已提供 PKCE S256 OAuth（`BeginOAuth` / `CompleteOAuth`）、session 解析、fail-closed `TargetAuthorizer`、worker grant / control grant、provider 表（加行不改代码）——这些正是 MCP OAuth（授权码 PKCE + device code）与 CLI 登录所需的全部原语（`backend/capability/identity/api/contract.go:29-156,344-387`）。新建 auth 包必然造成第二份 principal 形状、第二份权限判定、第二份 provider 表，直接命中 `AGENTS.md:50-52`。

## 3.2 identity 现有原语清单（已落盘）

| 原语 | 契约 / 符号 | 关键不变量 | 证据 |
|---|---|---|---|
| `PrincipalIssuer` | `ResolveSession(ctx, rawToken)` / `TaskPrincipal(ctx, userID)` | 空/未知/过期 token 是错误，**绝不返回零 principal** | `identity/api/contract.go:29-36` |
| `TargetAuthorizer` | fail-closed `Authorize` + `IssueControlGrant` / `VerifyControlGrant` / `RevokeControlGrant` | 未知即拒绝；control grant 24h、可重复验证、不消耗 nonce | `contract.go:38-80` |
| `WorkerGrantManager` | `IssueRunLease` / `VerifyRunLease` / `IssueTaskGrant` / `VerifyTaskGrant` | 5 分钟一次性 worker grant，绑定 body | `contract.go:82-89` |
| `Authenticator` | `Register` / `Login` / `BeginOAuth` / `CompleteOAuth` / `Logout` 等 | PKCE S256；state 一次性；code 换 session；**绝不按 email 匹配联邦身份** | `contract.go:91-156` |
| `Provider` 表 | `Name/AuthorizeURL/TokenURL/UserInfoURL/RedirectURL/ClientID/ClientSecret/Scopes` + `Issuer/JWKSURL` | `ProviderOIDC` / `ProviderLinuxDo` 是**表中的行不是代码分支**；部署加行不改代码 | `contract.go:344-364`；`identity/oauth/providers.go:3-7` |
| `PublicAuthSettings` | `LoginMethods` / `OIDCProviders` / `LinuxDOEnabled` 等 | 未认证登录配置快照；能力包拥有决策，消费者只投影 | `contract.go:398-415` |
| `Session` / `Cookie` | transport-neutral cookie 策略 | `Secure/HttpOnly/SameSite=Lax` 由 session 子包固定；`surface/http` 只投影 | `contract.go:254-280`；`identity/surface/http/handler.go:558-560` |
| 共享值类型 | `Principal` / `AccessRequest` / `Capability` 别名到 `foundation/identity` | 避免 `api→api` import 边（G2）；`read < write < manage < admin` | `contract.go:21-27,158-171`；`foundation/identity/identity.go:19-65` |

## 3.3 MCP / CLI / HTTP 三种消费者映射表

| 需求 | 复用 identity 原语 | 现有状态 | 缺口 / 设计提案 |
|---|---|---|---|
| MCP OAuth 授权码 PKCE | `Authenticator.BeginOAuth` / `CompleteOAuth`（`contract.go:142-146,366-387`） | **已落盘** | MCP 客户端 redirect 注册策略需定；state 已一次性，直接复用 |
| MCP device code（无浏览器 CLI） | 需在 identity `oauth` 子包扩展一种 grant：device code 签发/轮询/绑定用户 | **未落盘（设计提案）** | 是否进 identity 还是独立 capability 属开放问题（§4.2） |
| CLI 本地回调登录 | 同一 PKCE 流程 + loopback redirect（`Provider.RedirectURL` 加一行 / 一种 redirect 模式） | PKCE 已落盘；loopback 模式**未落盘** | 对标 `higgsfield auth login` 起 `127.0.0.1:8765` 回调（`docs/build/higgsfield-cli-usage-guide-2026-12-20.md:35-41`） |
| 外部 token → principal | `PrincipalIssuer.ResolveSession`（`contract.go:31-35`） | session 解析已落盘 | 是否 mint 一种 external access token（session scope 投影）属**设计提案**；不在 gateway 造新 HS256 |
| 权限判定 | `TargetAuthorizer.Authorize`（`contract.go:51-52`） | **已落盘，fail-closed** | MCP/CLI 必须显式构造 `AccessRequest`（Kind/Capability/Owners），不得由工具参数隐式推导 |
| 调用归属 | identity mint `Principal` / `toolapi.PrincipalView` | 形状已落盘（`toolapi.go:65-71`） | 网关只转发 `PrincipalView`（`Call.Caller`），投影层只做 transport → identity 验证 |
| 持有证明 | `IssueControlGrant` / `VerifyControlGrant`（`contract.go:53-79`） | **已落盘** | 是否作为 MCP 外部持有凭证形态属开放问题（§4.2） |

## 3.4 HTTP 授权统一

| 环节 | 裁决 | 现状 / 证据 |
|---|---|---|
| principal mint | 只有 `identity`（`PrincipalIssuer` / `Authenticator`）能 mint；HTTP 投影层不得自造 | `contract.go:29-36,91-156` |
| 凭证 transport | `Authorization: Bearer <token>` 或 identity session cookie 都走 `ResolveSession` | `backend/assembly/admin_auth.go:23-45`（Bearer 与 cookie 双通道） |
| target 权限 | 统一调用 `TargetAuthorizer.Authorize`，fail-closed；owner 由消费域 resolver 解析后交给 identity | `contract.go:38-52`；`task/authorization/authorization.go:26-31,75-99` |
| 登录方式暴露 | `PublicAuthSettings.LoginMethods` 是事实来源，前端/CLI/MCP 只投影 | `contract.go:398-415` |
| cookie 策略 | 由 `Session.Cookie` / session 子包固定；`surface/http` 只投影到 `http.Cookie` | `contract.go:271-280`；`identity/surface/http/handler.go:558-560` |
| admin gate | 收敛到 Capability 阶梯（`read < write < manage < admin`），不再靠裸 role 字面量 | 现状 `admin_auth.go:47-62`：`role == "admin"` 或 capability `"admin"`（与阶梯常量相比是字面量）；阶梯声明在 `foundation/identity/identity.go:27-32` |

> 注意：task 域的授权 seam 只允许 `read` / `write` 跨接，`manage` / `admin` 永不跨（`task/authorization/authorization.go:18-24,161-171`）。HTTP admin gate 收敛到 Capability 阶梯时，应保留这条「高权限不通过 task 绑定传播」的边界。

## 3.5 三种凭证的边界裁决（不可混用）

| 凭证 | 生命周期 | 语义 | 事实源 | 证据 |
|---|---|---|---|---|
| worker grant（run lease / task grant） | 5 分钟，一次性（nonce 消费） | 内部 Worker claim run / task，绑定 body | `identity` | `contract.go:43-49,82-89` |
| control grant | 24 小时，可重复验证不消耗 nonce，可撤销 | 外部对 **target** 的持有证明；绑定 Kind+TargetID、owner、ownership epoch、read/write 子集 | `identity` | `contract.go:38-80` |
| `AgentDelegation` / `AgentApproval` HS256 | 冻结的 B02 worker 契约 | `aud=agent-worker, scope=agent` / `aud=agent-platform`；绑定 run/operation/tool/target/call_digest | **`backend/capability/agentgateway/tokens.go` 是单一 Go 事实源** | `tokens.go:15-24,42-77,157-227` |
| 外部 access token（MCP/CLI） | 待定 | **建议复用 session 或在其上加 scope 投影**；绝不在 `tokens.go` 之外再造 HS256 token 格式 | `identity` | 设计提案；`contract.go:29-36` |

## 3.6 「谁能 mint principal」责任表

| 角色 | 能做 | 不能做 |
|---|---|---|
| `capability/identity`（`PrincipalIssuer` / `Authenticator`） | 解析 session、铸造 principal、签发 control/worker grant、OAuth | 不解析业务 target 归属（由消费域 resolver 提供） |
| `capability/agentgateway` | 只**转发** `toolapi.PrincipalView`（`Call.Caller`）；执行 owner check、审批、幂等 journal | 不自己判权限、不从 body 反推 owner（`tokens.go:284-291`） |
| 投影层（CLI / MCP / HTTP surface） | 凭证 transport → 交给 identity 验证 → 拿 principal → 调统一操作层 | 不自己造 principal、不自己判 target 权限、不自己定 cookie 策略 |
| 消费域包 | 解析 target 的 owner/epoch，组装 `AccessRequest` | 不算钱、不判权限、不自建 grant |

## 3.7 与 task 域授权的同源性核实（本次新增证据）

| 核实点 | 结论 | 证据 |
|---|---|---|
| 是否复用 identity 的 `Principal` / `AccessRequest` | **是**，但 task 有自己的 `taskapi.Principal`，经 `identitySubject` 逐字段转换为 `identityapi.Principal`；不是「零适配器直注」 | `task/authorization/authorization.go:183-193,14-16` |
| 权限判定是否同源 | **是**：`a.targets.Authorize(...)` 与 `a.targets.IssueControlGrant(...)` 直接调用 identity 的 `TargetAuthorizer` | `authorization.go:89-99` |
| 越界能力 | 只接受 `read` / `write`，`manage` / `admin` 在 `identityPermission` 处即拒绝 | `authorization.go:18-24,161-171` |
| owner 事实来源 | 消费域 `TargetResolver.ResolveTarget` 提供 owner/epoch；identity 只绑定不发现 | `authorization.go:26-31,75-87`；`contract.go:47-50` |

> 结论：**任务授权与 identity 同源**（同一 `TargetAuthorizer`、同一 Capability 词表、同一 control grant），但存在显式类型转换适配器；对外投影应沿用这条「域解析 owner、identity 决策」的分工，而不是把 principal 判定下沉到投影层。

## 3.8 原语 → 消费者 → 缺口总表

| identity 原语 | MCP | CLI | HTTP | 缺口标注 |
|---|---|---|---|---|
| `BeginOAuth` / `CompleteOAuth`（PKCE S256） | ✅ 授权码流 | ✅ 本地回调登录 | ✅ 网页登录 | 已落盘 |
| `ResolveSession` | ✅ 外部 token 换 principal | ✅ 本地凭证换 principal | ✅ Bearer / cookie | 已落盘 |
| `TargetAuthorizer.Authorize` | ✅ | ✅ | ✅ | 已落盘，调用点需统一 |
| `IssueControlGrant` / `VerifyControlGrant` | ⭕ 可作持有证明 | ⭕ 可选 | ⭕ 可选 | 形态未裁决（开放问题） |
| `WorkerGrantManager` | ❌ 外部不直接使用 | ❌ | ❌ | 仅内部 worker |
| provider 表 | ✅ | ✅ | ✅ | 加行不改代码；device code 行未落盘 |
| `PublicAuthSettings.LoginMethods` | ✅ 发现登录方式 | ✅ | ✅ | 已落盘 |
| device code grant | ⭕ 需要 | ⭕ 需要 | ❌ | **待设计 / 未落盘** |
| external access token scope 投影 | ⭕ 需要 | ⭕ 需要 | ⭕ 可选 | **待设计 / 未落盘** |
| loopback redirect 显式支持 | ❌ | ⭕ 需要 | ❌ | **待设计 / 未落盘** |

---

# Part 4 — 落地顺序与开放问题

## 4.1 实施顺序（设计提案）

| 阶段 | 内容 | 验收口径 | 状态 |
|---|---|---|---|
| P0 | 冻结 `Surfaces` 取值域与投影过滤规则（默认 `{"agent"}`、fail-closed） | 投影 adapter 只暴露显式标注工具；未知值不暴露 | 未落盘 |
| P1 | 只读 MCP 投影，drama 4 个只读工具当试验田 | `tools/list` 与离线 `TOOL_SCHEMA.json` 字节一致；`tools/call` 复用同一 `Invoke` | 未落盘 |
| P2 | 外部 OAuth 接入 identity：PKCE 复用 + device code 扩展 | CLI/MCP 登录经 `BeginOAuth`/`CompleteOAuth`；无第二份 principal | 未落盘 |
| P3 | 审批 / lease 代持设计 | 写工具无审批不外泄；代持 lease 不破坏 `ValidateCall` 不变量 | 未落盘 |
| P4 | 写工具 + 异步 | 写工具带 `IdemKey` + 审批；走 operations journal 与 task 状态 | 未落盘 |
| P5 | CLI 从同一 catalog 生成 | 命令/工具一一对应，无第二份 schema | 未落盘 |

**HTTP 授权统一与上述并行**：先统一 principal mint 与 `TargetAuthorizer` 的调用点，再把 admin gate（`admin_auth.go:47-62`）收敛到 Capability 阶梯（`foundation/identity/identity.go:27-32`）。

## 4.2 开放问题清单

| # | 问题 | 影响 | 需裁决方 |
|---|---|---|---|
| 1 | device code grant 进 identity `oauth` 子包，还是独立 capability？ | 决定 principal 是否仍单一 mint 点 | 架构 |
| 2 | 外部 access token 复用 session，还是在 session 上加 scope 投影？ | 决定撤销/过期/审计语义 | 架构 + 安全 |
| 3 | control grant 是否作为 MCP 外部持有的凭证形态？ | 决定 24h 可重复验证凭证是否外放 | 架构 + 安全 |
| 4 | ecommerce 最终拆几个域？cards/photoshoot/brand 是否一次落盘还是分批？ | 决定工具命名与迁移成本 | 产品 + 架构 |
| 5 | `skills` / `tools` / `authz` 能力包仍缺（当前 `backend/capability/` 无这三个目录）；技能目录制品归 `skills` 还是各域自带？ | 决定第二份技能清单风险 | 架构（对齐 `AGENTS.md:51-52`） |
| 6 | HTTP 授权是否引入 Bearer token 中间件，还是继续 session cookie？ | 决定 surface/http 投影形状 | 架构 + 前端 |
| 7 | admin gate 从 `role=="admin"` 字面量收敛到 `Capability`，是否需要兼容期？ | 决定并发施工中的迁移策略 | 架构 |
| 8 | 外部投影的 run/lease 代持由网关还是 MCP adapter 负责？ | 决定 `toolapi.Call.Run` 不变量是否修改 | 架构 |

---

# 结尾 — 证据清单

| 文件路径 | 关键符号 / 行号 | 支撑结论 |
|---|---|---|
| `backend/foundation/toolapi/toolapi.go` | `Spec:44-55`、`CostHint:37-42`、`PrincipalView:65-71`、`Call:73-80`、`Provider:136-140`、`ValidateCall:204-225` | 统一声明与执行契约；principal 只能由 auth mint |
| `backend/foundation/toolcatalog/catalog.go` | `validateSpec:95-118`、`New:138-163`、`Catalog:165-174` | 目录校验与不可变深拷贝；`Surfaces` 未过滤（差异证据） |
| `backend/capability/agentgateway/tokens.go` | B02 常量 `:15-24`、`DelegationClaims:42-52`、`ApprovalClaims:60-77`、`VerifyPlatformAuth:251-282`、`RequireDelegatedOwner:284-291` | HS256 冻结契约单一事实源；owner check 语义 |
| `backend/capability/agentgateway/operations/operations.go` | `Begin:104`、`Complete:158`、`Fail:171`、`Get:217`；测试 `:207` | 幂等 journal 与 `(owner_user_id, idem_key)` 唯一 |
| `backend/capability/agentgateway/approval.go` | `approvalBinding:73-89`、`serveApprovalDecide:182-195`、`approvalClaimsFor:280-302` | 写工具审批与凭证绑定 |
| `backend/modules/drama/surface/agent/provider.go` | 工具常量 `:44-50`、`Tools:52-96`、`Invoke:122-129`、`AnalysisInstruction:197-200` | 现有唯一 agent 工具域；只读、每次重授权 |
| `backend/assembly/agent.go` | `newAgentToolProviders:32-46`、`ExportAgentToolSchema:76-89` | 离线 schema 与运行时同一注册路径 |
| `backend/capability/identity/api/contract.go` | `PrincipalIssuer:29-36`、`TargetAuthorizer:38-80`、`WorkerGrantManager:82-89`、`Authenticator:91-156`（`BeginOAuth:143`、`CompleteOAuth:146`）、`Session/Cookie:254-280`、`Provider:344-364`、`PublicAuthSettings:398-415` | Part 3 全部裁决的主证据 |
| `backend/foundation/identity/identity.go` | `Capability:19-32`、`Principal:34-46`、`AccessRequest:48-65` | 共享值类型与 Capability 阶梯单一声明 |
| `backend/capability/identity/oauth/providers.go` | `ProviderOIDC` / `ProviderLinuxDo`:3-7 | provider 是表中的行不是代码分支 |
| `backend/capability/identity/surface/http/handler.go` | `PublicSettings:53`、cookie 投影 `:558-560` | HTTP 只做投影 |
| `backend/capability/task/authorization/authorization.go` | import `:14-16`、read/write 限制 `:18-24`、`Authorize:57-117`、`identitySubject:183-193` | task 授权与 identity 同源，且存在显式转换 |
| `backend/assembly/admin_auth.go` | `adminActor:23-45`、`isAdminPrincipal:47-62` | admin gate 现状与收敛目标 |
| `docs/build/higgsfield-cli-usage-guide-2026-12-20.md` | 命令树 `:59-81`、消费域命令 `:221-226`、CLI 登录 `:35-41` | CLI 三层结构与高层意图封装 |
| `docs/design/gen2/higgsfield-mcp-agent-capability-recon-2026-12-20.md` | 现状 `:160-165`、映射 `:173`、B3.5 `:240`、Part C `:271-285,307-327,348-355` | 暴露面与拆分的历史侦查依据 |
| `AGENTS.md` | §2.1 `:42-56`、§3.1 `:88-95` | 拆分判据与薄厚原则 |

## 状态与未落盘项声明

- 本文为**待评审设计稿**；P0–P5、device code、external token scope、loopback redirect、审批/lease 代持、MCP/CLI 投影、ecommerce 拆域均**未落盘**。
- 已落盘仅包括：`toolapi` 声明、`toolcatalog` 目录、`agentgateway` 执行语义（journal / owner check / 审批 / 冻结 HS256 token）、identity 全套原语、drama 4 个只读工具、`surface/http` 与 admin gate 现状。
- 本文不夸大任何能力：凡标注「设计提案 / 待设计 / 未落盘」者，均不得被当作已裁决或已实现。
