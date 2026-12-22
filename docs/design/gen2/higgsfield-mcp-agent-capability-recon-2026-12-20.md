# Higgsfield MCP 供能机制侦查与 bashArt-greenfield 消费域 Agent 供能设计稿（2026-12-20）

> 状态：**侦查 + 设计稿，待评审**。本文只新增本文件，不改动 `AGENTS.md`、其它设计文档或源码。
> 基准：`docs/design/gen2/agent-sdk-v2.md`、`docs/design/gen2/consumer-capability-alignment-2026-12-17.md`、根 `AGENTS.md §3.1/§3.2/§3.3`。
> **证据口径（重要）**：`https://mcp.higgsfield.ai/mcp` 是 OAuth 保护的 MCP over HTTP。本次复核匿名 `GET` 返回 `401`，`/.well-known/oauth-protected-resource/mcp` 返回 `authorization_servers=["https://higgsfield.ai/_clerk"]`、`scopes_supported=["openid","email","offline_access"]`、提示 `authorization_code_pkce`；匿名无法取得 **live `tools/list` JSON**。因此下文所有工具名、参数形态与返回值均来自 **官方公开网页 / 官方博客 / 官方 GitHub 仓库 / 搜索引擎对动态页面的索引快照**，并标注证据编号；**未获取精确 JSON Schema，禁止据此伪造字段级契约**。第三方技能仓库的列举单独标注，不与官方证据混同。

---

## 0. 结论先行

| # | 结论 | 证据 |
| --- | --- | --- |
| 1 | Higgsfield 给 agent 供能不是"一个生成按钮"，而是四层叠加：**fail-closed OAuth 工具面** + **多步技能目录** + **可引用资产/历史上下文** + **模型目录作为 agent 可查询的事实源**；异步任务由 `jobs_wait` 一类长轮询工具闭合 | E1/E2/E12/E10 |
| 2 | 工具粒度刻意分层：底层是 `models_explore` / `estimate_video_cost` / `balance` / `generate_video` / `jobs_wait` / `transactions` 等**单次能力工具**；首页六个"代表性工具"是**面向用户意图的组合视图**；`skills` 是**跨多次工具调用的提示词制品**，不是第二套服务端实现 | E2/E12/E10/E14 |
| 3 | 认证无 API key、按 workspace 计费；MCP/CLI 一律扣积分（网页端 Unlimited 不适用）；成本前置靠 `estimate_*` / `balance` / 技能内 preflight，**硬上限需企业后台配置，会话内预算只是提示词约束** | E1/E5/E6/E7/E12 |
| 4 | 我们项目的等价骨架已经落盘：`foundation/toolapi`（跨语言工具契约）、`foundation/toolcatalog`（只读目录）、`foundation/turncontext`（只读上下文契约）、`assembly/agent.go` 单一注册路径；目前**只有 drama 一个域**贡献 4 个只读工具与 1 个上下文提供器 | I5（`backend/foundation/toolapi/toolapi.go:15-58`、`backend/foundation/toolcatalog/catalog.go:1-12`、`backend/assembly/agent.go:32-59`、`backend/modules/drama/surface/agent/provider.go:46-49`） |
| 5 | 设计建议：**域包通过 `surface/agent/` 贡献具名工具与上下文提供器；能力包保有不变量（幂等/计价/权限/URL/模型事实/任务状态）；技能是 `skills` 能力包的目录制品，不在域内复制第二份清单；generation 不直连 canvas，一律经 task** | I1/I2/I3 |
| 6 | 现状偏差需显式登记：`docs/design/gen2/consumer-capability-alignment-2026-12-17.md:26-27` 写"尚无 task、eventbus"，当前树 **已有 `backend/capability/task` 与 `eventbus`**；但**没有 `capability/skills`、`capability/tools`、`capability/authz`、`capability/storage` 目录**，`skills` 静态白名单默认空。（该文档 26-27 行过时口径已于 2026-12-20 本批回写更新，此处保留原陈述仅供历史对照。） | I2/I4（`docs/greenfield/04-r02b-agent-worker-process-migration.md:66`）；本地目录盘点 2026-12-20 |

---

# Part A — Higgsfield MCP 侦查报告

## A1. 连接方式与认证模型

| 维度 | 事实 | 证据 |
| --- | --- | --- |
| 端点 | `https://mcp.higgsfield.ai/mcp`；Claude 自定义连接器、Cursor 市场、任意 MCP 客户端均可接入；ChatGPT 走官方插件（同一账户同一积分） | E1/E7/E9 |
| 匿名访问 | 本次复核匿名 `GET /mcp` → `401`；PRM 元数据中的 `authorization_servers=["https://higgsfield.ai/_clerk"]`、`scopes_supported=[openid,email,offline_access]`、`bearer_methods_supported=[header]`；AS 元数据含 `/oauth2/authorize`、`/oauth2/token`、`/oauth2/register`，grant 含 `authorization_code`、`refresh_token`、`urn:ietf:params:oauth:grant-type:device_code`，`code_challenge_methods_supported=S256` | E16（本次直接请求复核；已知侦查结论一致） |
| 授权流程 | 推荐 `authorization_code_pkce`（Claude/Claude Code 等可完成浏览器重定向的客户端）；`device_code` 适合无浏览器 CLI 场景；Claude Code 也可 `claude mcp add --transport http higgsfield <url>` 后 `/mcp → Authenticate` | E16/E12 |
| API key | **不需要**。MCP 通过 OAuth 连接现有账户；API key 属于独立的 Higgsfield API 产品（美元预付、按秒计费），不是 MCP 路径 | E6/E7/E12 |
| CLI 路径 | `npm i -g @higgsfield/cli` → `higgsfield auth login`（浏览器）→ `npx skills add higgsfield-ai/skills`；`higgsfield workspace list/select/unset` 选择计费 workspace；token 短期有效，过期重登 | E1/E8/E10/E11 |
| workspace/余额 | 连接必须确认所选 workspace 与其 credit balance；网页端与 agent 端可能选中不同 workspace；子 workspace 有独立余额；企业管理员可设成员/组额度与模型/分辨率限制 | E1/E7 |
| 积分语义 | MCP、CLI、Canvas、Supercomputer 等**程序化生成一律按标准费率扣积分**；网页 Unlimited / 免费生成不适用于 agent 路径；费用随模型、分辨率、时长变化；**无内置会话积分上限**，只能提示 agent "先报价再生成"，硬限制走企业后台 | E5/E6/E7/E12 |
| 前置成本查询 | MCP `estimate_video_cost`（不创建任务）、`balance`；CLI `higgsfield generate cost ...`（与 `create` 同参数但不建任务）、`higgsfield account credits/transactions`；技能内 preflight 先 estimate 再提交 | E12/E13/E14/E15 |
| 失败计费 | 官方博客：`failed` / `nsfw` 不收费；MCP 工具层失败/拦截不扣费 | E12 |
| 产物落点 | 所有生成进入 Assets 并带 **MCP 来源标记**，通常任务完成后 60 秒内可见；文件默认保留 7 天（完成后响应含 `expires_at`）；Website Building 返回部署链接而非媒体资产 | E1/E7/E12 |
| 故障模型 | 令牌过期 → 断开重连；"已连接但不调用工具" → 新会话并显式提及 Higgsfield；`MCP HTTP exchange failed` → 重试只读请求，**重提生成前先确认原任务是否已创建，避免重复付费**；参考素材未生效 → 确认上传/导入完成并说明角色 | E1/E7 |

## A2. 它给 agent 供能的机制（核心）

### A2.1 工具层（tools）

#### （a）官方首页六个"代表性工具"——面向意图的组合视图

首页文案为 "A look at the six tools your agent can use, and what each one returns when you ask"（E2，动态页面，经搜索引擎索引快照取得；直接 WebFetch 仅返回连接器安装步骤，故标注为索引快照）。

| 工具（展示名） | 输入形态（来自示例提示词） | 返回/产物 | 异步 | 备注 |
| --- | --- | --- | --- | --- |
| **Video analyzer** | 参考视频（如 YouTube 链接）+ "做成类似的" | 视频结构拆解（场景、时间码、镜头、动作）、可直接复用的 prompt；示例页面显示 `06:46 / 34 scenes` 与 0:00–0:03 分镜 | 未明确（分析类，页面未写轮询） | "把视频变成 prompt"的上下文型工具 |
| **Marketing video generator** | 商品页 URL | 成品营销视频；示例为 5 秒 16:9 带音频，并可派生 9:16 | 是（生成任务） | 依赖 Marketing Studio 预设/模式 |
| **Soul character training** | 8 张参考照片（页面训练控件写 20+ photos、统一风格、不要人脸/混风格/模糊） | 可复用角色身份；第三方技能记为 `reference_id` | 是（训练任务） | 跨生成保持一致面孔 |
| **Cinematic image to video** | 静帧 + 预设（如 "Bullet Time"）+ 时长（6s） |  cinematic 运动镜头；示例标注 Seedance 2.0 / 16:9 | 是 | 预设作为可枚举事实供 agent 选择 |
| **Viral clip generator** | 长视频（18 分钟访谈）+ 条数 + 字幕字体 + 9:16 | 排队中的 3 条竖屏短片，页面显示 "Your job is queued … I can check the status" | 是（分钟级） | 对应 CLI `workflow reframe` / Personal Clipper 家族 |
| **Virality prediction** | 上传视频 | 评分报告；示例 `78/100`、`Duration 0:08`、`Peak hook 0:01`、`Sustain 98%` 及脑区指标 | 是（页面有 "Video being scored"） | 对应 `brain_activity`（video-in/text-out） |

#### （b）官方博客实测的底层工具名（snake_case，非 live schema）

E12 记录 2026-12-12 一次真实 MCP 运行"Claude 依次使用 7 个 Higgsfield 工具"：

| 顺序 | 工具名 | 用途 | 输入/输出形态（文档描述，非 schema） | 同步/异步 |
| --- | --- | --- | --- | --- |
| 1 | `models_explore` | 发现模型 ID | 从目录找到 `happy_wan`；能力/参数对 agent 可见 | 同步查询 |
| 2 | `estimate_video_cost` | 报价，不创建任务 | 与提交同参数 → 积分数（示例 20 积分，标准价 35） | 同步 |
| 3 | `balance` | 查余额 | 返回 workspace 积分余额 | 同步 |
| 4 | `get_preferences` | 查结果保存偏好 | 决定结果保存位置 | 同步 |
| 5 | `generate_video` | 按已报价参数提交 | 提交后返回 `request_id` / job；扣积分 | 提交即返回 |
| 6 | `jobs_wait` | 长轮询取结果 | 每次调用最多等 15 秒；终态 `completed` / `failed` / `nsfw` / `canceled`；`completed` 返回 MP4 链接；`queued` 是唯一可取消态 | 异步轮询 |
| 7 | `transactions` | 对账扣费 | 确认该笔 charge | 同步 |

E12 另记：`generate_video_batch` 一次最多提交 12 个任务，`jobs_wait` 可一起等待；`queued → in_progress → completed/failed/nsfw/canceled` 状态机；`in_progress` 后取消返回 400。E15（**第三方技能文档，非官方**）补充了技能实际调用的工具名：`media_upload` / `media_confirm`（上传与确认）、`show_generation_by_ids` / `show_generations` / `show_medias`（历史与资产检索）、`sandbox_exec`（本地装配/STT 校验）、`upscale_video`、`media_import_url`。这些名字**未经 live tools/list 验证**，只能作为"技能可能组合的工具面"参考。

#### （c）CLI 是同一能力的命令行投影

E11 的命令组：

| 命令组 | 暴露的能力（与 MCP 工具对照） |
| --- | --- |
| `auth` / `account` / `workspace` | 登录态、余额与流水、计费 workspace 选择（≈ `balance` / `transactions` / workspace 上下文） |
| `model` / `workflow` / `preset` / `voices` | 模型目录与参数 schema、工作流参数 schema、预设、音色（≈ `models_explore`） |
| `generate` | `create` / `cost` / `wait` / `get` / `list`，`--wait --wait-timeout --wait-interval --json`（≈ `generate_video` + `estimate_*` + `jobs_wait`） |
| `upload` / `soul-id` / `marketing-studio` / `product-photoshoot` | 参考上传、角色训练、品牌广告、产品图（≈ Soul / Marketing 工具） |
| `website` / `game` | 建站、仓库访问、部署、发布、DB/密钥管理；发布与部署是**两个独立动作** |

CLI 强调机器可读输出（`--json`）、长任务 `--wait`（默认 10m，3s 轮询，可调 20m/5s）与"超时不等于任务失败——用 `generate get` 继续查"（E11/E13）。

### A2.2 技能层（skills）= 可复用的多步指令，不是第二份工具实现

| 事实 | 内容 | 证据 |
| --- | --- | --- |
| 定义 | "技能是针对常见任务的预设工作流。你描述想要的结果，技能就会自动完成中间步骤（概念、脚本、逐项生成），无需为每一步单独输入提示词" | E5/E7 |
| 规模 | 官网写 "Explore 35 skills"；GitHub 官方 `skills` 仓库列出 10 个 Markdown 技能，安装后由编码 agent 加载 | E8/E9/E10 |
| 六大分类 | Marketing（投放广告/营销活动）、UGC Factory（创作者出镜产品视频）、Faceless Content Factory（不露脸爆款视频）、Utility（编辑/本地化/字幕/剪辑）、Motion & Design（品牌套件/动态视觉）、Website Building（建站部署，ChatGPT 不可用） | E5/E7/E8 |
| 斜杠命令目录（节选） | `/short-drama`（剧本→一致演员/场景/风格的短剧集，先出计划与价格待批）、`/sfx`、`/monsters`、`/ugc-flow`、`/marketing-adapt-video`、`/marketing-research-to-ads`、`/marketing-hook-variants`、`/vox-mixed-media`、`/stickman-explainer`、`/marketing-localize-ads`、`/marketing-resize-ads`、`/marketing-feedback-to-ads`、`/marketing-headline-variants`、`/illustration-animation`、`/localization-motion`、`/use-after-effects`、`/paper-collage`、`/presentation-animation` | E3（动态页面索引快照）/E9 |
| GitHub 技能清单 | `higgsfield-generate`（30+ 模型、Marketing Studio 9 模式、Virality Predictor）、`higgsfield-soul-id`（5–20 张照片 → `reference_id`）、`higgsfield-product-photoshoot`（10 模式）、`higgsfield-brandkit`、`higgsfield-marketplace-cards`、`higgsfield-websites`、`higgsfield-faceless-video`、`higgsfield-video-explainer`、`higgsfield-youtube-thumbnail` | E10 |
| 链式关系 | `train Soul → reference_id → generate`；`brandkit` 链式调用 Recraft/Seedream/GPT Image + 本地确定性工具；`websites` 与 `generate` 串联生成 hero/视频；产品图技能由后端 prompt enhancer 增强 | E10 |
| 技能内部纪律（官方 SKILL.md） | 先查完整 model list 再判断，不靠语义搜索猜；workflow 与 model 分开发现；Virality Predictor 按任务意图路由到 `brain_activity`；`--wait` 一步提交+等待；返回 URL + 一行摘要；prompt-only 请求不提交任务；不主动预估更便宜模型（除非用户要求） | E14 |
| 技能 vs 内置工作流 | 官方明确："CLI Skills 安装到编码 agent，与 Supercomputer 内置斜杠工作流不同"；CLI/技能更新是**两个独立步骤**，参考素材未生效要同时检查两者 | E1 |
| 技能 vs MCP 工具 | 技能是**提示词/步骤制品**，运行在 agent 侧；MCP/CLI 提供实际能力调用；技能可跨多次工具调用编排 brief→脚本→逐镜头生成→成片→对账，并把成本检查点嵌入其中 | E5/E10/E14/E15 |

> 对 Short Drama 的强证据：官方 `/short-drama` 提示词要求"询问用户手里有什么（剧本/想法/都没有）→ 展示计划与价格待批 → 生成时保持角色、场景、风格与对白跨场次一致"。第三方 `higgsfield-shorts-drama` 技能把它展开为 series bible、cut table（每 cut 7–12 秒）、who-knows-what 表、逐 cut 生成、两次 STT 校验、只重生成失败 cut、积分账本与生产日志（E15，第三方，供流程参考而非契约）。

### A2.3 资源 / 上下文层：资产即 agent 可引用的事实

| 能力 | agent 可做什么 | 证据 |
| --- | --- | --- |
| Asset Library | 浏览过往生成与上传内容，按 MCP 来源筛选；把旧结果作为新生成的参考（"把我之前生成的肖像用作首帧"），无需重复上传 | E6/E7/E1 |
| Soul / Elements | 按名字引用已训练角色与可复用元素（角色、环境、道具）；一条提示词可引用多个 | E7/E12 |
| 参考输入三种路径 | 设备文件 → agent 打开上传窗口 → 确认 Higgsfield 可访问；网络图片直链 → import；历史结果/角色 → 直接按 ID/名称引用 | E7/E1 |
| 多模态参考 | Kling 3.0 Motion Control 需要角色图 + 动作参考视频两个输入，分别上传并说明角色；Cinema Studio 最多 50 个图片/视频/音频参考；参数层由模型声明 `*_references` 媒体角色 | E7/E14；E19 |
| 偏好与位置 | `get_preferences` 告诉 agent 结果保存到哪里；CLI 需主动下载以免 7 天后过期 | E12 |
| 身份/归属上下文 | workspace 与余额属于连接级上下文，生成前必须确认；模型可用性也随 workspace 变化 | E1/E12 |

### A2.4 模型目录：agent 可查询的事实源

| 事实 | 说明 | 证据 |
| --- | --- | --- |
| 数量口径随页面/时间不同 | 首页 FAQ 写 30+（另一版本 35+），CLI 仓库写 40+ 模型且 `model list` 实测返回 107 条（"35+ 指模型与工具合计"），CLI 分类为 Image(23)/3D(5)/Audio(5)+视频 | E2/E8/E9/E13 |
| 目录可枚举 | MCP `models_explore`；CLI `higgsfield model list` / `model get --json`（参数、默认值、枚举、必填、引用数量上限）；官方 SKILL.md 要求先无条件列全目录再判断 | E12/E13/E14 |
| 模型 ID 是稳定句柄 | `happy_wan`、`seedance_2_5`、`kling3_0`、`veo3_1`、`gpt_image_2_6`、`nano_banana_flash`、`brain_activity`（Virality Predictor，text-out 分析）等 `job_set_type` | E12/E13/E14 |
| 选择策略 | agent 自动选择，或用户在提示词中显式指定；技能内有默认偏好（图像 `gpt_image_2_6`/`nano_banana_flash`，视频 `seedance_2_5`，音频 `seed_audio`），便宜模型仅在用户要求时切换 | E5/E10/E14 |
| 预设作为二级目录 | 9 个精选视频预设（UGC、unboxing、product review、hyper motion、TV spot…）；CLI `preset list` 可按 group/category 查询；产品图 10 模式、Marketing Studio 9 模式 | E2/E10/E11 |
| 能力规格可见 | 输入媒体角色、accepted values、默认值、分辨率/时长上限、成本差异对 agent 可见；服务端对非致命强制作返回 `adjustments`，非法声明值返回结构化错误 | E13/E14 |

### A2.5 供能设计原则（供我们借鉴）

| 原则 | Higgsfield 做法 | 我们应借鉴的形状 |
| --- | --- | --- |
| fail-closed 认证 | OAuth/PKCE，无 API key；401 明确；每次重连/接管复核 token 与 workspace | 可信 `Principal` 由 `authz` 签发；每次工具调用/审批/重放复核 owner 与 target |
| 细粒度单次工具 | 发现、报价、余额、偏好、提交、等待、对账各自成工具 | 一工具一能力轴，具名 `<域>.<资源>.<动词>`，写工具带 `IdemKey` 与审批 |
| 成本前置 | `estimate_*` 不建任务；技能内 preflight；余额可见 | `billing.Quoter` / `task.QuoteTask` 作为**只读工具**暴露；价格不得由域内计算 |
| 异步任务显式化 | `request_id` + `jobs_wait` + 终态集合；超时可重连查询 | `task` 状态机/租约/结果路由；工具只提交与查询，不自建轮询表 |
| 幂等与重放 | API `Idempotency-Key`，同键不同参数 422；重复提交前先查原任务 | `sdk.Call.IdemKey` + 操作账本 + 审批绑定摘要；回执丢失按原操作 ID 重放 |
| 资产可引用 | Asset Library / Soul / Elements / 历史生成直接作为参考 | `assets` 按 scope 查询归属、版本钉住、URL 由 `assets+storage` 签发 |
| 模型目录是事实源 | `models_explore` / `model list|get` 返回参数与默认值 | `logicalmodel.Directory` 唯一来源；工具只能按 `CapabilitySpec` 约束，不自己判能力 |
| 技能是制品不是实现 | Markdown/Slash 命令编排多步，CLI 承载调用 | 技能目录归 `skills` 能力包；域只暴露底层工具与上下文，不复制技能清单 |
| 多客户端同能力 | MCP / CLI / 插件共享账户与积分，能力形状相近 | 同一工具注册路径导出离线 schema，Go/Node 双端共享（见 Part B） |
| 预算是产品能力 | 企业后台可硬限；会话内只是提示词约束 | 明确区分 `policysettings` 策略快照与 agent 提示词约束，勿把提示当闸门 |

---

# Part B — 各消费域包如何把能力提供给 agent（设计稿）

## B0. 对齐既有体系与当前落盘现状

### B0.1 设计真相源

- `docs/design/gen2/agent-sdk-v2.md:3`："业务方只注册工具和上下文提供器"；`:58-69` 的 `sdk.Definition{Tools, Context}`、`:91` 严格 Schema、`:93` 运行前冻结目录、`:132` 主体/归属/权限来源、`:147-156` 审批与幂等重放，是本文的直接约束。
- 该文件末尾 `:186` 的 R02b 注记 + `docs/greenfield/04-r02b-agent-worker-process-migration.md:7-11`：**Node/Pi Worker 是唯一 Agent 写者**，Go 保留 `/agent/*` 公共网关与 `/internal/platform/agent/v1/*` 私有端口；`capability/agent` 已退役，Node 独占 12 张 `agent_*` 表。
- `docs/design/gen2/consumer-capability-alignment-2026-12-17.md:9-22` 四档对齐策略；`:31-39` 能力包盘点；`AGENTS.md` §3.1 薄厚原则与禁止自造的能力包族表；`AGENTS.md` §3.3 消费包与能力包对齐（2026-12-17 裁决）。

### B0.2 当前树实际形态（2026-12-20 盘点，必须以此为准）

| 项 | 现状 | 位置 |
| --- | --- | --- |
| 跨语言工具契约 | `toolapi.Name`（`<域>.<资源>.<动词>`）、`Spec{Version,Surfaces,Scopes,InputSchema,OutputSchema,Write,Approval,Cost}`、`Call{Run,Caller,Args,IdemKey}`；`CostHint` **只做展示，不参与计费决策** | `backend/foundation/toolapi/toolapi.go:15-58` |
| 工具目录 | 启动时由显式 provider 列表构造，注册后只读，无 `init()`/全局 map/第二份目录；重复名/版本、保留名、缺执行器均启动失败 | `backend/foundation/toolcatalog/catalog.go:1-20` |
| 上下文契约 | `turncontext.Turn` 只读快照；`Selection` 只定位不授权；`Provider{Name,Requirement,Fetch}` 必须只读、可重试、无副作用、fail-closed | `backend/foundation/turncontext/contract.go:1-70` |
| 单一注册路径 | `newAgentToolProviders` / `newAgentContextProviders`，离线 schema 导出与 live Platform 用**同一 provider 构造器**（离线用 fail-closed stub） | `backend/assembly/agent.go:32-88`、`backend/assembly/platform_agentsurface.go:22-26` |
| 已落盘域工具 | 仅 drama：4 个只读工具 `drama.work.list` / `drama.episode.list` / `drama.episode.read` / `drama.shot.list`；离线 schema 亦为这 4 个 | `backend/modules/drama/surface/agent/provider.go:46-49`、`agent/harness/TOOL_SCHEMA.json` |
| 已落盘上下文 | `drama.episode.context`（Optional），按 scope 定位、每次 `EpisodeContext` 重新鉴权，不写脚本/不确认/不提交生成 | `backend/modules/drama/surface/agent/context.go:13-60` |
| 平台端点 | `/profile`、`/tools/invoke`、`/tools/result`、`/context/fetch`；服务 token + 委托 HMAC + 批准凭证 + owner check + 操作账本；缺省上限 12 步 / 4096 tokens / 50,000 microcredits / 131,072 窗口 | `backend/assembly/agentworker_catalog.go:23-49,74-98,194-208` |
| 能力包 | 现有 `affiliate, agentgateway, announcements, assets, audit, billing, channeladmin, eventbus, generation, identity, logicalmodel, mail, payment, policysettings, protocol, provider, task`；**`task` 与 `eventbus` 已落盘**，`task.ControlPlane` 提供 `SubmitForPrincipal` / `QuoteTask` / `Snapshot` / `CancelTask` | `backend/capability/task/api/contract.go:17-24`；本地目录盘点 |
| 缺失 | 无 `capability/skills`、`capability/tools`、`capability/authz`、`capability/storage` 目录；skills 静态白名单默认空 | 本地目录盘点；`docs/greenfield/04-r02b-agent-worker-process-migration.md:66` |
| 域包 | 当前只有 `canvas`、`drama`、`project`、`workbench`；用户语境中的 `shortplay` / `creation` / `ecommerce` 尚未作为 `backend/modules/*` 落盘 | 本地目录盘点（本文仍给出目标设计，标注"待落盘"） |

> 口径校正：本文沿用 2026-12-17 裁决的**原则**，但把"尚无 task/eventbus"更新为"已落盘、待验证接线成熟度"；`sdk.Tool/sdk.Provider/Definition` 是 `agent-sdk-v2.md` 的**目标声明模型**，当前物理载体是 `foundation/toolapi` + `foundation/toolcatalog` + `foundation/turncontext` + `assembly` 注册路径。两者是同一分工的不同阶段表述，不能混用为两套注册机制。

## B1. Higgsfield → bashArt-greenfield 能力映射表

| Higgsfield 供能面 | 我们项目对应（能力包优先） | 域包职责 | 对齐档（I2 §2） |
| --- | --- | --- | --- |
| MCP/CLI 工具（发现、提交、等待、对账） | `foundation/toolapi` + `foundation/toolcatalog` 声明/目录；`capability/agentgateway` 网关；`capability/task` 提交/租约/状态 | 域在 `surface/agent/` 贡献具名工具，调用自身 `api/` 端口 | ①/②；`Authorizer` 走 identity 零适配器直注判例 |
| 多步 Skills / 斜杠命令 | `capability/skills`（**待建**）作为唯一目录制品；`skills` 静态白名单由 Go profile 下发、Node 冻结 | 域只提供底层工具与上下文，**不复制第二份技能清单** | ①；禁止域内第二份清单（`AGENTS.md:119`） |
| Asset Library / Soul / Elements / 历史生成 | `capability/assets`（`ResourceManager` / `AssetCatalog` / `ResourceReader`）+ `storage`（若单列）；`scope` 归属查询由 assets 提供 | 域只传 `assetRef` / `version`，不自拼 URL、不自探元数据 | ①/③（DTO 留 assets api） |
| 模型目录 / 参数 / 预设 | `capability/logicalmodel`（`Directory`、`Revision.CapabilitySpecJSON`、`DefaultOptionsJSON`）；`capability/provider` 渠道清单 | 域不判"模型支不支持 X"，只把 `model` 当带版本的引用交给 task/generation | ①；I2:33 已裁决 |
| 异步任务 / 长轮询 / 取消 | `capability/task`（`ControlPlane`、`Lease`、`CancelTask`、`Snapshot`）；`capability/eventbus` 游标（待接线成熟） | 域不建 `op_id` / `lease_id` / cancel 标记表；工具只提交与查询 | ①；I2:39、`AGENTS.md:113` |
| 计价 / 余额 / 流水 / 退款 | `capability/billing`（`Quoter` / `OrderManager` / `Wallet` / `Refund`）；`task.QuoteTask` 编排 | 域只读展示 Quote，不算钱、不开账本、不自划退款边界 | ①；`AGENTS.md:110` |
| workspace / 余额作为连接上下文 | `turncontext.Provider` 只读片段 + `policysettings` 策略快照 + `identity` 归属 | 域提供本域选择/范围片段，`Selection` 仅定位 | ①/② |
| 权限 / fail-closed | `capability/identity`（`Principal`）→ `authz` 职责（当前由 identity 承载 target 授权） | 工具与提供器通过域服务复核子对象归属；审批不能授予对象访问权 | ②；I1:132-138 |
| SSE / 事件回执 | `capability/eventbus`（`Event{OwnerScope,Stream,Sequence,Payload}`）+ `agentgateway` SSE 转发 | 域不手搓帧、不维护 `Last-Event-ID` | ①；I3:106 |
| 版本冻结 / 幂等 / 租约接管 | `toolcatalog` 只读目录 + `agentgateway/operations` 操作账本 + Node `agentcore` 快照/恢复 | 域写工具在同一事务按 `scope+operationID` 查重，uses `baseVersion` | ①；I1:93,151-156 |

## B2. 通用供能契约：一个域如何向 agent 提供能力

1. **目录制品**：域在 `backend/modules/<域>/surface/agent/` 实现 `toolapi.Provider`（`Tools() []toolapi.Spec` + `Invoke(ctx, Call, args)`）与可选 `turncontext.Provider`。名字必须 `<域>.<资源>.<动词>`（如 `drama.episode.read`），版本从 1 起，注册后不可变。
2. **读写分离**：只读工具默认无审批，可在首步前被预读复用；写工具 `Write=true`、`Approval=always|by_policy`、必须提供 `IdemKey`；只读定义不得绑定写工具（I1:72）。
3. **严格输入**：具名类型 + JSON Schema，拒绝非类型化 map 与未知字段；模型只能填 `In`；`sdk.Call`/`toolapi.Call` 提供可信主体、作用域、run、operation/idem key。
4. **上下文提供器**：`OnTurn` 类必需项（缺失即止步）与 `BeforeStep` 类可选项（可省略但留痕）；`Selection` 只定位不授权；每次 `Fetch` 重新鉴权、无写副作用。
5. **审批与重放**：写前持久化主体与参数摘要；审批绑定对象、版本、定义/工具版本、操作 ID；等待审批期间选择变化或版本冲突 → 旧批准失效；提交成功回执丢失 → 用原操作 ID 幂等重放（I1:145-156）。
6. **单一导出**：`assembly/agent.go` 的同一构造器同时产出离线 `agent/harness/TOOL_SCHEMA.json` 与 live 目录；新增工具必须两端字节一致，不允许"Go 一份、Worker 一份"。
7. **成本与策略**：`Spec.Cost` 只是 `CostHint`；真实报价走 `billing.Quoter` / `task.QuoteTask`；硬限额来自 `policysettings` 快照，不读环境变量自判。
8. **技能归位**：需要跨多次工具调用的工作流写成 `skills` 目录制品（Markdown/Slash），由 Go profile 冻结白名单、Node 执行；域不内嵌"技能表"。

## B3. 分域设计

### B3.1 canvas（已落盘域）

| 类别 | 建议具名工具/提供器 | 要点 |
| --- | --- | --- |
| Read | `canvas.scene.read`、`canvas.node.read`、`canvas.selection.read` | 通过 `Read.Canvas` 取授权视图；返回扁平 DTO + 字段版本，不返回实体/ORM 对象 |
| Write | `canvas.node.update`、`canvas.command.apply`（`ApprovalAlways`） | 一次工具调用 = 一个 op = 一条 `Command`；带 `Surface=agent`、稳定 `OpID`、`baseVersion`、字段版本；多节点同事务；写核按字段声明的 `Writers` 校验（I1:163） |
| Context | `canvas.selection.context`（Required）、`canvas.changes.context`（Optional） | 选中节点/作用域/版本作为数据；扁平 `scopeId` 由 canvas 转译用户可读范围 |
| 回流能力包 | 权限→identity/authz；引用与版本钉住→assets；生成提交→**task**（`SubmitForPrincipal`）；状态/事件→task/eventbus；URL→assets+storage；模型能力→logicalmodel | 遵循 I2:22/34：generation **不直连 canvas**；canvas 不建出向 generation 端口 |
| 禁止 | 在域内自判模型能力、自冻结快照、自连 provider、算积分、签 URL、把批量编排做成第二条写通道 | 批量命令建立在 agent 操作面**之上**，产出仍是普通 op |

### B3.2 drama（已落盘，当前唯一供能域）

| 类别 | 建议具名工具/提供器 | 要点 |
| --- | --- | --- |
| Read（已有） | `drama.work.list`、`drama.episode.list`、`drama.episode.read`、`drama.shot.list` | `backend/modules/drama/surface/agent/provider.go:46-49`；保持只读、按 caller 鉴权 |
| Read（扩） | `drama.cast.read`、`drama.script.read` | 为"角色 consistency"提供素材事实；DTO 来自 drama api，不复制 identity/assets 类型 |
| Write（待建） | `drama.script.confirm`、`drama.episode.plan`（`ApprovalAlways`，带 `baseVersion` + `IdemKey`） | 域只做领域语义（哪集先规划、失败补偿顺序），生成提交交 task |
| Context（已有） | `drama.episode.context`（Optional） | 已实现 scope 定位、每次鉴权；扩 chunks 时仍须 side-effect free |
| 技能归位 | "剧本→分集→角色/场景→逐镜头生成→成片"是 `skills` 目录制品（对应 Higgsfield `/short-drama`），不是新的 drama 工具 | 技能内部报价用 `QuoteTask`，审批点由平台统一处理 |
| 回流与禁止 | 消耗/退款→billing；任务→task；资产引用→assets；模型→logicalmodel。域内不得自开账本或模型映射表 | 当前 4 工具与离线 schema 必须同步扩容 |

### B3.3 shortplay（~~目标域，尚未落盘~~ **已退役 2026-12-20 / 清理 2026-12-21：统一由 drama 承担，本节工具设计作废，仅供历史侦察参考**，见 `debt-rulings-2026-12-21.md` §5）

| 类别 | 建议具名工具/提供器 | 要点 |
| --- | --- | --- |
| Read | `shortplay.work.read`、`shortplay.episode.read`、`shortplay.cast.read`、`shortplay.bible.read` | 提供 series bible / cut table / who-knows-what 的可引用快照；所有权由 domain service 检查 |
| Write | `shortplay.bible.confirm`、`shortplay.episode.submit`（`ApprovalAlways`） | `episode.submit` 只组装意图并交 `task.SubmitForPrincipal`，**不得**直接调 generation；`baseVersion` 防并发改剧本 |
| Context | `shortplay.bible.context`（Required）、`shortplay.continuity.context`（Optional） | 跨集一致性事实作为上下文；选择只定位；缺失必需项即止步 |
| Skill | `shortplay.episode.produce`：bible → 脚本/cut table → 报价 → 审批 → 逐 cut 生成 → STT/质检 → 装配 → 生产日志 | 对应 Higgsfield 的 multi-step 技能；清单只放 `skills` 能力包，域内零副本 |
| 回流与禁止 | 角色一致性参考→assets（版本钉住）；台词/字幕与语音→generation 能力目录；成本账本→billing；状态→task/eventbus。域内不写"模型选择"规则、不存第二份渠道/预设表 | 与 drama 的边界：drama 管剧本项目/分集/镜头事实，shortplay 管跨集叙事连续性与成片流程；避免两个域各自维护 cast 表 |

### B3.4 workbench（已落盘域）

| 类别 | 建议具名工具/提供器 | 要点 |
| --- | --- | --- |
| Read | `workbench.task.list`、`workbench.job.status`、`workbench.quote.read` | `quote.read` 只读转发 `billing.Quoter` / `task.QuoteTask` 结果做展示；不自算价格 |
| Write | `workbench.job.cancel`（`ApprovalByPolicy`）、`workbench.batch.apply`（审批 + IdemKey） | 取消走 `task.CancelTask`；批量只是域内编排顺序/补偿，幂等键来自 task，不自建 cancel 表 |
| Context | `workbench.quota.context`（Optional，来自 `policysettings` 快照）、`workbench.selection.context`（Optional） | 限额快照只读；选择仅定位；策略失败记 Omitted 不猜默认值 |
| 回流与禁止 | 事件流→eventbus（不手搓 SSE）；余额/流水→billing；权限→identity/authz；模型→logicalmodel。不得读 `os.Getenv` 判限额、不得维护 `feature_flags` 第二份 | 工作台是"观察与控制面"，不应成为生成执行方 |

### B3.5 其余域（简述）

- `project`：提供 `project.scope.context`（Required），把项目作用域变成其它域工具的定位事实；不授予权限。
- `creation` / `ecommerce`（待落盘）：按同一模板——只读事实工具 + 审批写工具 + 上下文提供器；营销/商品图技能归 `skills`；商品素材引用归 assets；报价归 billing。不要在电商域内做"商品图模型判断"或价格计算。

## B4. 边界与守卫（不可协商）

| 约束 | 落地口径 |
| --- | --- |
| generation 不与 canvas 直连 | I2:22/34；后期 canvas 只经 task 提交，generation 由 task/worker 驱动；canvas 不建出向 generation 端口 |
| 域内不自造能力 | 权限、计价、URL 签发、模型能力、幂等键、租约、事件游标、技能清单全部回流能力包（`AGENTS.md` §3.1「能力包族与禁止自造的类似物」） |
| 声明单一真源 | 工具目录 = `toolcatalog` 一次注册 + `TOOL_SCHEMA.json` 导出；技能目录 = `skills` 能力包制品；跨端清单三件套（Go Spec / 离线 schema / Node harness）字节一致 |
| 消费端对齐能力包 | 首选零适配器直注（identity 判例），其次消费端对齐能力包 `api/` 契约；能力缺口扩能力包 `api/`，`assembly/` 只做单行转发，不改形、不缓存、不重算（I2:15-22, I3:130-139） |
| 审批/幂等/冻结 | 写默认审批；审批只确认意图不授权；冻结目录不可扩大权限；同一 `operationID` 摘要一致返回原结果、不一致拒绝；下游不可幂等则标"待核实"禁止自动重发（I1:93,145-156） |
| R02b 进程边界 | Go 不接回 `bootstrap.Host`、无 Agent 调度循环/存储写权；Node 是唯一 Agent 写者；业务工具在 Go 侧经平台 v1 端口执行（I4:7-11） |

## B5. 待评审的开放问题

| # | 问题 | 性质 |
| --- | --- | --- |
| 1 | `task` / `eventbus` 已落盘但在 agent 路径的接线成熟度（尤其 `ChangeSource`/订阅与跨进程事件游标）是否达到可暴露工具的门槛？ | 工程验证 |
| 2 | `capability/skills` 与 `capability/tools` 是否新建？若建，技能清单的版本冻结、白名单下发与 Node 侧 `skills` 白名单（当前默认空）如何统一为单一制品？ | 架构决策 |
| 3 | `creation` / `ecommerce` 何时落盘为 `backend/modules/*`？与 drama/canvas 的 cast、资产引用归属如何切分，避免两份角色表？（shortplay 已退役，不在列） | 产品 + 架构 |
| 4 | 是否提供"硬预算"工具（对标企业后台额度），还是仅以 `Spec.Cost` + Quote 展示、依赖 `policysettings` 策略闸门？会话内预算是否可写入冻结目录？ | 产品决策 |
| 5 | 参考素材上传走什么 agent 可调用面（对标 Higgsfield 上传窗口 / `media_upload` + `media_confirm`）？当前 assets 是否已有等价 scope 上传与确认契约？ | 能力缺口 |
| 6 | Quote → Charge 的绑定：技能内"先报价后生成"如何保证生成参数与报价摘要一致（Higgsfield 靠同参数 `estimate_*` + 提交，`generate_video` 按报价原样提交）？ | 契约设计 |
| 7 | 资产有效期（Higgsfield 默认 7 天，`expires_at`）与我们的 assets 保留/过期策略如何对齐？历史生成作为上下文引用时版本钉住规则？ | 能力对齐 |
| 8 | I4:62 的 D4 残留：Go 签发批准凭证时绑定源自 Node，未在签发前独立核对目标/内容对冻结快照；是否补 Go 侧独立待批记录？ | 安全边界 |
| 9 | 工具重放幂等：`toolapi.Call.IdemKey`、`agentgateway/operations` 账本与业务写事务三者摘要口径是否需要一份跨语言规范（call_digest 已有跨语言实现）？ | 契约设计 |
| 10 | 模型目录 `Revision` 与服务端预设/模式（9 模式、10 模式）的冻结粒度：工具引用是否携带 revision，恢复时按哪个版本校验？ | 契约设计 |
| 11 | 多任务长轮询：是否提供 `generate_*_batch` 等价能力与元数上限（Higgsfield 12 个），还是由 task 侧批量编排承担？ | 产品决策 |

---

# Part C — 暴露面形态决策：内部 agent 面 vs 外部 agent 面（2026-12-20）

> 本章回答两个问题：① 各消费域包给"项目内 agent"的暴露面该走 MCP / CLI / 其它？② 该面如何升级为"给外部 agent"的暴露面？
> 口径：**内部面与外部面是同一份声明的两种投影，不是两套实现**。证据沿用 Part A/B 的 I1–I5、E1–E19。

## C0. 结论先行

| # | 结论 | 证据 |
| --- | --- | --- |
| 1 | **内部 agent 面：既不是 MCP 也不是 CLI，而是"声明式工具目录 + 跨进程私有 v1 协议"**。`toolapi.Spec` + `toolcatalog` + `turncontext` 是单一真源，Node/Pi Worker 经 `/internal/platform/agent/v1/*` 消费。再套 MCP 会丢掉幂等/审批/归属/租约/版本冻结/账本等平台不变量，并制造第二份 schema | I4/I5（`backend/foundation/toolapi/toolapi.go:15-140`、`backend/assembly/agentworker_catalog.go:194-209`、`docs/greenfield/04-r02b-agent-worker-process-migration.md:7-11`） |
| 2 | **CLI 不是内部 agent 的运行时面，而是"人 / 外部 coding agent"的操作面**。对标 Higgsfield CLI（终端登录 + 命令组 + `--json`，给 Claude Code/Cursor 用），适合调试与外部接入，不适合替代内部 v1 协议 | E8/E10/E11/E13 |
| 3 | **外部 agent 面首选 MCP**（事实标准 + OAuth 生态成熟），CLI 作为可选补充；但二者都必须是从内部 catalog **派生**的薄适配层，不得另造工具实现或第二份 schema | E1/E6/E12/E16；I5 |
| 4 | **内部面 → 外部面的关键钩子就是 `Spec.Surfaces`**：当前所有工具 `Surfaces: []string{"agent"}`。扩展为 `{"agent","mcp"}` / `{"agent","cli"}` 即可声明哪些工具进外部面，默认不进（fail-closed） | I5（`backend/modules/drama/surface/agent/provider.go:58,68,78,88`、`backend/foundation/toolapi/toolapi.go:48`） |
| 5 | **外部面必须补三类内部面没有的语义**：外部 OAuth → 可信 Principal 映射、无面板时的写工具审批、无 run/lease 时的调用表示；成本/技能/资源由 billing / skills / assets 供数，不在适配层内重算 | E1/E5/E12；I1（`:132-138,145-156`）、I2 |
| 6 | 落地顺序：冻结 Surfaces 语义 → 只开放只读工具 + 模型目录 + 资产查询 + 报价的 MCP 投影 → 解决审批/租约后再开放写工具 → CLI 从同一 catalog 生成 | E12/E14；I5 |

## C1. 内部面现状：既不是 MCP，也不是 CLI

| 层 | 实际形态 | 代码定位 |
| --- | --- | --- |
| 工具契约 | `toolapi.Spec{Name,Version,Surfaces,Scopes,InputSchema,OutputSchema,Write,Approval,Cost}`；`Call{Run,Lease,Caller,Args,IdemKey}`；`Result/ErrorClass` | `backend/foundation/toolapi/toolapi.go:15-140` |
| 工具目录 | 启动构造、注册后只读，无 `init()`/全局 map；重复名/版本与缺执行器启动失败 | `backend/foundation/toolcatalog/catalog.go:1-20` |
| 上下文契约 | `turncontext.Turn` 只读快照；`Selection` 只定位不授权；Provider 只读、可重试、fail-closed | `backend/foundation/turncontext/contract.go` |
| 域贡献点 | `modules/<域>/surface/agent/` 提供具名工具 + 上下文提供器；当前仅 drama 4 只读工具 + 1 context | `backend/modules/drama/surface/agent/{provider.go,context.go}` |
| 单一注册 | `assembly/agent.go` 同一构造器产出离线 `agent/harness/TOOL_SCHEMA.json` 与 live 目录，字节一致 | `backend/assembly/agent.go:32-88` |
| 跨进程传输 | Node → Go 私有 v1：`/profile`、`/tools/invoke`、`/tools/result`、`/context/fetch`；服务 token + 委托 HMAC + 批准凭证 + owner check + 操作账本 | `backend/assembly/agentworker_catalog.go:194-209,379-479` |
| 公共网关 | `/agent/*`（身份/委托/SSE 转发/背压）；Node 是唯一 Agent 写者，12 张 `agent_*` 表归 Node | `docs/greenfield/04-r02b-agent-worker-process-migration.md:7-11` |

**为什么不直接套 MCP**：MCP 的 `tools/list` + `tools/call` 是比 `toolapi` 更薄的协议，没有 `Run/Lease/Caller/IdemKey`、没有 `Approval` 绑定、没有操作账本与 owner check。若把内部域包改成 MCP 供能，等于用薄协议替换厚契约——幂等、审批、归属、冻结、对账全部要在 MCP 层重写一遍，这正是 `consumer-capability-alignment` 裁决禁止的"第二份实现"。CLI 同理：它是命令行的**人/脚本操作面**（`higgsfield auth login` + `--json` + `--wait`），不是 agent 运行时的高频调用通道。

## C2. 四种形态对比与选择

| 形态 | 适合消费者 | 我们项目当前 | 决策 |
| --- | --- | --- | --- |
| 声明式工具目录（`toolapi`/`toolcatalog`/`turncontext` + `surface/agent`） | 项目内 Node/Pi Worker | 已落盘（drama 4 工具 1 context） | ✅ **内部面保持** |
| 跨进程私有 v1 HTTP（`/internal/platform/agent/v1/*` + `/agent/*`） | 内部 Worker ↔ Go 平台 | 已落盘（R02b B14） | ✅ **内部传输保持** |
| MCP（Streamable HTTP + OAuth，`tools`/`resources`/`prompts`） | 外部 agent（Claude/Cursor/ChatGPT/OpenClaw） | 无 | ✅ **外部面首选** |
| CLI（命令组 + `--json` + `--wait`） | 人 / 外部 coding agent 终端 | 无 | ⭕ **外部面可选补充** |

## C3. 内部面 → 外部面：投影模型（不是重写）

Higgsfield 真正值得抄的是"**同一能力、多客户端同形**"（MCP / CLI / 插件共享账户与积分，能力形状相近，见 E1/E6/E12）。落到本项目：

```text
单一真源（Go assembly 一次注册，backend/assembly/agent.go）
  toolapi.Spec{Name,Version,Surfaces,Scopes,InputSchema,OutputSchema,Write,Approval,Cost}
        │
        ├── 内部面：catalog.Catalog() → /profile → Node Worker → tools/invoke → Provider.Invoke
        ├── 离线投影：agent/harness/TOOL_SCHEMA.json（与 live 目录字节一致）
        ├── 外部 MCP 面：Surfaces 含 "mcp" → tools/list（inputSchema/outputSchema/annotations）
        │                  tools/call → 同一 Provider.Invoke + 同一 owner check + 同一操作账本
        └── 外部 CLI 面：Surfaces 含 "cli" → 命令组（create/cost/wait/get/list 语义）
```

- **`Surfaces` 是天然开关**：当前所有工具 `Surfaces: []string{"agent"}`（`drama/surface/agent/provider.go:58,68,78,88`）。外部面适配层只投影 `Surfaces` 含 `"mcp"`/`"cli"` 的工具；默认不进外部面，满足 fail-closed。
- **外部面适配层放在哪**：在 `capability/agentgateway` 旁增加一个**无状态投影子面**（如 `capability/agentgateway/mcp` 或独立的 `capability/agentexternal`），它只读 `toolcatalog`、只转发 `Provider.Invoke`，**自身不持有工具规则、不写业务表、不建第二份目录**。
- **技能/资源**：MCP `prompts`/`resources` 从 `capability/skills` 目录与 `assets` 引用派生（对标 Higgsfield 技能是提示词制品、资产可引用），不在 MCP server 内嵌第二份清单。

## C4. 外部面必须补齐的语义差异（对标 Higgsfield）

| 差异轴 | 内部面做法 | 外部面需要 | 对标 Higgsfield | 归属 |
| --- | --- | --- | --- | --- |
| 认证 | 服务 token + 委托 HMAC + 批准凭证 | OAuth PKCE / device code → 映射为可信 `identity.Principal`，fail-closed | E1/E16 | identity（+ OAuth 适配） |
| 归属 | `RequireDelegatedOwner` + `TaskPrincipal` + `Authorize` | 外部 token 必须换出可信 owner，禁止从请求体/工具参数反推 | E1 | identity/authz |
| 审批 | 平台统一面板，Go 签发批准凭证 | 无面板：MCP elicitation / 带外确认 / 预授权 scope | E1/E14 | agentgateway 扩展 |
| 租约 / run | `toolapi.Call` 强制 `RunID`+`LeaseID` | 外部无 run：网关代持"外部运行"lease，或首期限定只读/低风险同步工具 | E12 | task |
| 版本冻结 | 运行开始冻结目录/定义版本 | 外部会话同样冻结目录版本，重连按版本校验 | E14 | toolcatalog |
| 成本 | `CostHint` 只展示，billing 落账 | `estimate_*` 类只读工具（不建任务）+ `balance`/`transactions` 对账 | E12/E13 | billing |
| 异步 | 内部 v1 + SSE | `jobs_wait` 类长轮询工具 + 终态集合 + 超时续查 | E12 | task |
| 技能 | skills 白名单（当前默认空） | MCP prompts/resources 从 skills 目录派生，非第二份 | E5/E14 | skills（待建） |
| 资源 / 上下文 | `turncontext.Provider` | MCP resources 暴露资产引用，URL 由 assets+storage 签发 | E1/E6 | assets |

## C5. 分阶段落地建议

| 阶段 | 动作 | 验收 |
| --- | --- | --- |
| P0 | 冻结 `Surfaces` 语义：补一份"外部面声明"规格，`{"agent"}` 默认不外泄 | catalog 无第二份目录；Surfaces 取值有守卫；声明单一真源 |
| P1 | 在 agentgateway 旁加无状态 MCP 投影 adapter：只暴露只读工具 + 模型目录 + 资产查询 + 报价 | `tools/list` 与 `TOOL_SCHEMA.json` 字节一致；`tools/call` 复用同一 `Invoke` + owner check |
| P2 | 设计外部审批/租约：OAuth → Principal 映射、外部运行 lease、MCP elicitation | 写工具无审批不得外泄；重放幂等与内部一致 |
| P3 | 开放写工具 + 异步任务工具（`jobs_wait`）+ skills prompts/resources | 外部面与内部面共用账本；generation 仍经 task |
| P4 | CLI 从同一 catalog 生成，共享账户/配额/账本 | CLI 与 MCP 命令/工具一一对应，无第二份 schema |

## C6. 不可协商边界

- 外部面 = **投影**，不是第二套实现；任何"为了 MCP 改工具实现"视为违规。
- 外部面不得绕过 owner/target 授权、审批、幂等、账本、版本冻结。
- OAuth token 必须映射为可信 `identity.Principal`，禁止从请求体/工具参数反推 owner。
- generation 不与 canvas / 外部面直连，仍经 task（I2:22/34）。
- 外部技能清单单一源归 `skills` 能力包，跨端清单三件套（唯一真源 + 字节稳定生成 + 陈旧检查）。
- 内部面（Worker v1 协议）不因外部面改动而改形。

---

## 证据清单

| 编号 | URL / 来源 | 说明 |
| --- | --- | --- |
| E1 | https://higgsfield.ai/enterprise-help-center/platform/integrations | 企业帮助中心（Last updated Nov 30, 2026）：连接方法、workspace/余额、任务清单、参考上传、CLI/Skills、故障排查 |
| E2 | https://higgsfield.ai/mcp （含 UTM 变体，经搜索引擎索引快照） | 六个工具及输入输出示例、模型列表、预设、FAQ；**直接 WebFetch 仅返回连接器安装步骤，动态内容来自索引快照** |
| E3 | https://higgsfield.ai/mcp?tab=cli （经搜索引擎索引快照） | `/short-drama`、`/sfx`、`/ugc-flow` 等斜杠命令目录；同 E2 的快照限制 |
| E4 | https://www.higgsfield.company/zh/mcp | 中文 MCP 页与指南入口 |
| E5 | https://higgsfield.ai/zh/blog/mcp-for-marketers | 技能六大分类、成本示例（Soul 2.0 4×0.125=0.5 积分；UGC 20s=270 积分）、提示词层预算限制 |
| E6 | https://higgsfield.ai/zh/creator-hub/help-center/integrations/what-is-higgsfield-mcp | MCP 与网页差异、始终扣积分、能力清单、OAuth 无 API key |
| E7 | https://higgsfield.ai/zh/creator-hub/help-center/integrations/how-do-i-connect-higgsfield-to-ai-agent | 完整操作清单、参考素材三种路径、余额/确认提示词、60 秒可见、故障排查 |
| E8 | https://higgsfield.ai/cli?tab=claude-code | 35+ 技能与六分类、CLI+Skills 工作流、异步轮询 FAQ |
| E9 | https://higgsfield.ai/skills | 技能安装三步、`/higgsfield:generate`、模型与 FAQ |
| E10 | https://github.com/higgsfield-ai/skills | 官方技能仓库 README：10 个技能、安装方式、模式、链式关系 |
| E11 | https://github.com/higgsfield-ai/cli | 官方 CLI 仓库 README：命令组、模型分类、`--wait` 标志、website/game 工作流 |
| E12 | https://higgsfield.ai/blog/ai-video-generation-claude-agent-pipeline （另有中文版 /zh/...） | 实测 7 个工具及顺序、`generate_video_batch` 12 个、`jobs_wait` 15 秒、状态机、7 天过期、不可非幂等重试 |
| E13 | https://higgsfield.ai/blog/higgsfield-cli | CLI 成本查询、107 条 model list、状态与幂等、超时继续查 |
| E14 | https://raw.githubusercontent.com/higgsfield-ai/skills/main/higgsfield-generate/SKILL.md | 官方技能内部纪律：目录发现、模型路由、`brain_activity`、`--wait`、媒体参数 |
| E15 | https://skillmd.com/skills/skillcdn/higgsfield-shorts-drama | **第三方**短剧技能文档：工具名清单与分镜/对账流程，仅供参考，非官方契约 |
| E16 | `https://mcp.higgsfield.ai/mcp` 与 `/.well-known/oauth-protected-resource/mcp`、`/.well-known/oauth-authorization-server` | 本次直接请求复核：401、Clerk 授权服务、PKCE/device_code、S256；**未取得 live tools/list** |
| E17 | https://higgsfield.ai/blog/unlimited-mcp | Unlimited MCP 试验的范围与模型清单（辅助口径，说明 Unlimited 与常规积分路径差异） |
| E18 | https://geo.higgsfield.ai/blog/recommended/best-ai-video-generator-that-works-inside-claude-d40595 | 官方子域营销页：长轮询最多 12 任务、MCP 来源标记、客户端差异（辅助） |
| E19 | https://higgsfield.ai/ko/ai-movie-generator （另有 /de/ 版本，经搜索引擎索引快照） | Cinema Studio 4.0 最多 50 个图片/视频/音频参考、场景级导演控制；动态页面索引快照 |

**内部证据（文件路径）**：`docs/design/gen2/agent-sdk-v2.md`、`docs/design/gen2/consumer-capability-alignment-2026-12-17.md`、`AGENTS.md`（§3.1–§3.3、§4）、`docs/greenfield/04-r02b-agent-worker-process-migration.md`、`backend/foundation/toolapi/toolapi.go`、`backend/foundation/toolcatalog/catalog.go`、`backend/foundation/turncontext/contract.go`、`backend/assembly/agent.go`、`backend/assembly/agentworker_catalog.go`、`backend/assembly/platform_agentsurface.go`、`backend/modules/drama/surface/agent/{provider.go,context.go}`、`backend/capability/task/api/contract.go`、`agent/harness/TOOL_SCHEMA.json`。
