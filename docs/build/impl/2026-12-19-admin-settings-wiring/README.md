# admin 设置 → 能力包接线补齐 · 集成总报告（2026-12-19）

> **2026-12-21 更新（PR #45 draft）**：本文件是 2026-12-19 快照。后续闭环与剩余项见 [2026-12-21-admin-wiring-closure.md](../2026-12-21-admin-wiring-closure.md)。口径更正：当前 ADMIN_CONFIGS 42 条（报告写 41 系旧稿）；	hird-party/libtv 已随 969b8c54 退役删除；shortplayEnabled 已删（15→14 开关）；equire_verification_on_register 已被 erification_code_enabled 取代；llow_user_s3 保存曾在重构中回退为发对象（已在 PR #45 修复）。

> 基线：`5758703fd`（其上 `7f2fcab46` 为 foundation dialect sink 收口）；共享写回执合同基线提交 `439b85f17`（`AdminWriteResult` 成功分支 `revision: number | null`，禁止伪造 0）。
> 集成分支：`feat/admin-wiring-integration`（从基线拉出，已合并 7 条 lane 分支，未 push，未触碰主工作区未提交批次）。
> 方法：从老仓 `F:\Trae projects\open-ai-canvas` 的 `web/src/pages/admin/**` 与后台接口倒推，两路只读侦察产出“设置/动作 → 能力包缺口矩阵”，再按功能域拆独立 worktree lane 并行施工，总协调做语义合并、验证与落档。
>
> **2026-12-26 后置注记**：H-CHANNEL-20/21/22 已落地并提交（`ab848e55c` / `963063b41` / `3453fc265`）；providercatalog 四端点 + 三步向导已在仓并挂载 `channels-workspace`；本文 2026-12-19 的「未做 / 旧字段名」为当时记录。

## 1. 总览

### 1.1 本轮范围与边界

- **纳入**：admin 设置页/配置对象的读、写、动作、回显，以及“设置真正驱动能力行为”的消费端接线。
- **排除（OUT-OF-SCOPE）**：
  - drama、ecommerce、workbench 消费域包及其后台配置；
  - agent、skill、prompt、agent-memory 相关（含 skills / skill-edit / skill-curation / plugins / pose-library / prompt-templates / workbench-tools / ecommerce-agent / ecommerce-library / library-skills / library-categories / agent-lessons；依据 `docs/build/recon/2026-12-19-admin-settings-gap/09-skills-tools-extensions.md` 与上一轮 README §6）；
  - 老仓多 provider 插件与已删除能力；
  - E2E 浏览器联调（仅单测/窄测/SQLite 实库）。

### 1.2 优先级口径

- **P0**：设置真实读取消费与回显、假回执改真回执、后端就绪的低成本 disabled 动作启用。
- **P1**：常用写面/列表动作补齐，或需补后端合同/实现/surface 的域内闭环。
- **P2**：重型向导、运维、分析聚合、整域新建。
- **OUT**：明确排除项。

### 1.3 两路侦察事实基线（施工前，HEAD `5758703fd`）

- 后端能力包：affiliate、agentgateway、assets、audit、billing、channeladmin、eventbus、generation、identity、logicalmodel、mail、payment、policysettings、protocol、provider、task；缺 feedback、analytics、diagnostics、observability(system-update/system-performance)、ark-private-assets。
- 前端装配链：`policysettings → identity → audit → logicalmodel → assets → affiliate → mail → channeladmin → announcements → payment → billing → unavailable`。
- 全仓设置消费端此前只有 5 条真实接线：邮件域名白名单、注册门禁、身份 `RegistrationPolicy`、资产存储桶查找、计费自动退款；`feature_availability / runtime_policy / drawing_engine / response_interception / libtv / site_appearance` 在 policysettings 外基本 0 消费方（`site_appearance`/`features`/`welcome` 仅公开 HTTP 投影，Web 无消费面）。
- 写回执：此前仅 policysettings 单键写返回真实 revision；`saveAccess` 拆 9 次 `set` 未传 per-key `expectedRevision` 且固定 `revision: 0`；email / channel / announcement / banner / billing 等多处真实调用后仍固定 `{ok:true,key,revision:0}`。

## 2. 全量缺口矩阵（admin 设置/配置/动作 → 能力包，含本轮结果）

> 列说明：**施工前状态**以 HEAD `5758703fd` 为准；**本轮结果**为 `feat/admin-wiring-integration` 合并后的实际状态。

### 2.1 系统设置组 F（设置页）

| config id / 键 | 字段与动作 | 老仓语义要点 | 施工前状态 | 缺口与落点 | 优先级 | 本轮结果 |
|---|---|---|---|---|---|---|
| `appearance` / `site_appearance` | brandName/brandSlug/loginTitle/loginDescription/loginVideo/loginPoster/seoTitle/seoDescription/footerCopyright/purchaseLink；save | 品牌、登录媒体、SEO、页脚；保存后公开投影到全站 | admin 表单可读写回显、revision 真实；后端只存 + `/public/appearance` 投影；Web 无消费面 | 补 Web 公开外观 adapter 与外壳/登录/SEO/页脚 fail-closed 消费；缺字段与素材槽后置 | **P0**（消费/回显）；素材 P2 | **已闭环（消费/回显）**：`policysettings` adapter 补 `getPublicAppearance`；`PublicSettingsProvider` 驱动 document.title/meta、外壳品牌名、登录 BrandStage 标题/描述/视频/海报、页脚版权/购买链接；失败/缺行回退安全空外观。admin 外观 mapper 补齐 16 字段防保存抹字段。`logoLight/logoDark` 未渲染为 logo、`icpEnabled/icpNumber` 未渲染页脚、`seoKeywords` 仅 meta；素材槽上传清理未做（P2）。 |
| `drawing-engine` / `drawing_engine` | defaultEngine（excalidraw/tldraw）；save | defaultEngine + tldrawLicenseKey；画布运行时选默认编辑器；license 走 env/加密兜底 | 只存不消费；无公开读取面；license 字段因加密端口缺失未建模 | 公开安全读轴 + 画布运行时按设置选默认引擎；缺/坏 fail-closed excalidraw；license 债务登记 | **P1**（本轮提前 P0 消费） | **已闭环（消费）**：新增匿名 `GET /public/drawing-engine`（`{default_engine}`）；`Module.DrawingEngine` 缺/坏行 fail-closed `excalidraw`、store 故障分类；前端 adapter `drawingEngine()` + 画布 `resolveDrawingEditor` 按策略选编辑器。**债务 D6**：tldraw 本体未打包，选中时为 `tldraw-pending` 占位；license key 待加密端口。 |
| `runtime-policy` / `runtime_policy` | policy JSON；save | resource/storage/task/request 类型化限额（30+ 字段），各运行时读取 | 只存不消费；松散 map，无 typed consumer | 固化至少一组 typed 字段/默认/边界并接入真实运行时消费点；其余字段待续 | **P1** | **部分闭环**：新增 typed `RuntimePolicyView{UpstreamRequestTimeoutSeconds}`（默认 300s，10–600s 夹取，未知字段留 loose map），接入 provider 传输层每上游请求超时；缺/坏/读取失败回落传输层 5min 默认。resource/storage/task 及 request 其余字段见 **D4** 待续。 |
| `features` / `feature_availability` | 15 开关；save | 前台入口按开关显隐；公开投影 | 仅 `/features` 投影；Web 无 adapter/消费面 | 补 Web adapter，非排除域现有入口接真实显隐，排除域开关不接 | **P1** | **部分闭环**：`getFeatures` 投影接入 `PublicSettingsProvider`，已接现有入口：`welcomeEnabled`（`/welcome` 门禁）、`taskCenterEnabled`（`/tasks` 导航）、`customChannelsEnabled`/`creditsEnabled`/`frontendModelsEnabled`（账户设置分组）。未接：`pluginCenterEnabled`/`systemPluginsVisibleToUsers`（无独立插件入口，归 skills 边界）、`inspirationSourcesVisible`（无独立灵感源入口）、`timelineTranscriptionEnabled`（无字幕控制）；`runningHub`/`arkAssets` 无投影保持隐藏。排除域开关（shortDrama/shortplay/ecommerce/imageWorkbench/videoWorkbench）未接、未建页面。 |
| `welcome.enabled`（独立键） | 无独立 admin 控件，由 `features.welcomeEnabled` 承担 | 欢迎页门禁 | 后端阅读器 + `/public/welcome` + adapter 已接；creation 场景未调用；unavailable 回退 true；与 `feature_availability.welcomeEnabled` 双源漂移 | 统一单一真源；欢迎页/路由真实读取，缺/坏 fail-closed false；移除 true 回退 | **P0** | **已闭环**：删除独立键 `welcome.enabled`；`WelcomeEnabled` 单一读 `feature_availability.welcomeEnabled`，缺行/畸形 fail-closed false；`WelcomeRoute` 实际调 `welcomeEnabled` 端口，关闭重定向 `/`；creation 回退 true→false。公开 `public_test.go` 覆盖。**口径备注**：`/features` 投影默认 `WelcomeEnabled=true`，而 `/public/welcome` 缺行 false，维持现状未改默认值。 |
| `access` / 9 键 + `linuxdo_oauth` | registrationEnabled/requireEmail/requireVerification/loginMode/agreementTitle/agreementContent/linuxdoEnabled/linuxdo 字段/allowedDomains；save | 注册门禁、协议、登录方式、LinuxDO OAuth 配置；保存后刷新公开设置 | 读/写已接、部分消费已接；`saveAccess` 无 per-key expectedRevision，固定 `revision:0`；`LinuxDOConfig()` 无消费者；缺 `clientAuthMethod` 控件 | 读轴保留每键 revision → 逐键 CAS 保存 → 真实回执与冲突分类；`clientAuthMethod` 回显；LinuxDO OAuth 运行时消费（受加密端口/未提交批次约束） | **P0**（CAS/回显）；OAuth P1 | **已闭环（CAS/回显）**：`readAccess` 逐键保留真实 revision（内部映射不进表单草稿）；`saveAccess` 逐键 `set(key, value, expectedRevision)`，冲突按 sentinel 分类并标失败键，成功回读真实值刷新基线，回执 revision 取各键存储 revision 最大值（多键投影约定）；保存后重读。补 `linuxdo_oauth.client_auth_method` select（`client_secret_post`/`client_secret_basic`）。**D-WI-03（P1）**：Linux.do 运行时 provider 仍为装配期静态注入，受加密端口缺失与未提交 identity 批次阻断，未伪造已接。 |
| `email` / mail 配置 | enabled/host/port/username/password/encryption/fromEmail/fromName；save/test | SMTP 配置 + 测试信 + 日志；白名单老仓在邮件面板 | 读写/测试信已接；写回执固定 revision 0；无 revision 列；白名单拆到 access 且已桥接 | mail_config 加 revision 列并真实回读；测试信动作回执 `revision:null`；白名单归属裁决记录 | **P0**（回执）；P1 其余 | **已闭环（回执）**：迁移 `00070_mail.sql` 加 `revision`（默认 1）；首次 upsert=1、更新递增，GET/PATCH 回显；`saveEmailConfig` 回执取真实版本；`sendTestEmail` 成功 `revision: null`。日志 stage/host/duration 未回填、密码明文落库债务（P1 待续）。 |
| `storage` / `storage.system` | bucket/endpoint/cdnBaseUrl；save/probe | 多 provider/region/CDN/凭证/公网基址；连接自检 | 系统桶查找已接运行时；表单可读写、revision 真实；多 provider 高级字段未迁 | 核对回显与回执；高级 provider/region/CDN 写入债务 | **P1**（主链路已闭） | **核对通过**：`getPolicySetting` 回显 `{bucket,endpoint,cdn_base_url}` + revision；保存传 `expectedRevision`、回执取后端 `stored.revision`；连接失败如实提示。多 provider/region/CDN 高级字段未迁（范围外/后置）。 |
| `storage-access` / `allow_user_s3` | allowUserS3；save | 用户自带 S3 开关 | 只存不消费；无用户侧入口 | 需真实用户自带 S3 入口/端口后 fail-closed 接闸 | **P2** | **未消费（债务 D3）**：开关读写回显正常；HEAD 无用户侧 S3 入口/端口，未造假消费。 |
| `ark-private-assets` | group/session/reviewEnabled/grantEnabled；save（disabled） | 私有素材设置 + 分组/会话/审核/授权向导 | 占位，无能力包/HTTP/表；save disabled | 新 capability + 迁移 + 双轴 HTTP + 前端向导 | **P2** | **未做（仍 disabled）**，待续批次。 |
| `response-interception` / `response_interception` | interceptEnabled + rules JSON；save | enabled + 有序规则（contains→replace），仅替换用户可见文案，不动上游体/日志 | 只存不消费 | 后端真实文案出口接规则替换，首命中、大小写不敏感、fail-closed；结构化编辑器后置 | **P1**（本轮提前 P0 消费） | **已闭环（核心出口）**：纯函数 `ApplyInterception`（disabled/空规则/空文本/无命中原样；有序、大小写不敏感 contains、首命中整条替换）；接入 W1 worker `fail`/`failAfterProviderSuccess` 用户可见理由投影；`recordCallLog` 仍用原始 err/execErr 落库，审计不经拦截器。**D5**：agentgateway 分类码错误、channeladmin 渠道错误透传、文本流出口未接，后续按同一边界扩展；结构化编辑器仍后置。 |
| `third-party` / `libtv` | enabled；save | enabled + token + UUID 测试连接 | 只存不消费；token 未持久化（缺加密端口）；无测试动作 | 加密端口就绪后接凭证/测试动作/导入流开关；本轮不造假 | **P2** | **阻断（债务 D2）**：仅 `enabled` 开关可配；`token` 不持久化/不回显、无测试连接动作/导入流消费；待加密端口就绪。 |
| `system-update` | updateChannel/autoUpdate；check/rollback（disabled） | 版本状态机：检查/启动/回滚（reason 必填） | 占位，无能力包/HTTP；动作 disabled | 运维能力包（状态/检查/启动/回滚）+ 审计 | **P2** | **未做（check/rollback 仍 disabled）**，待续批次。 |
| `system-performance` | cpuLimit/memoryLimit/cacheEnabled/queueLimit；clearCache（disabled） | 只读 KPI + 清运行时缓存（15s 刷新） | 占位，无能力包；字段语义与老仓不一致 | 性能快照读轴 + 清缓存动作；限额字段应归 runtime_policy 合同 | **P2** | **未做（clearCache 仍 disabled）**，待续批次。 |
| `agent` | slotCount/residentEnabled/canvasLimit/dynamicSubagents/webSearch/defaultSkills；save（disabled） | Agent 调度/联网/默认技能 | 占位 disabled | 排除边界（09 报告；agentmemory/agent 专属 lane） | **OUT** | 不处理（仍 disabled，排除项）。 |

### 2.2 用户 / 权限组 A

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮结果 |
|---|---|---|---|---|---|
| `users`（new/disable/bulkDisable） | 列表筛选（keyword/status/role/group/分页）；新建/编辑/删除/停用/详情（账本/任务/审计/存储配额） | 列表/详情/新建/编辑/停用/批量停用已接；无删除/解锁/跨域子页签/配额；前端仅搜索框单页 20 | 删除/解锁、跨域子页签、筛选分页、存储配额补合同与 UI | P1 | 本轮未改，待续。 |
| `user-groups`（new 原 disabled） | 分组 CRUD（name/code/ratioBasisPoints/pointsPerUsd 等） | 后端 logicalmodel Groups CRUD + HTTP 已在；前端仅读轴，new disabled | 前端 capability/ports/adapter 读写 + 编辑器 + registry 启用 + i18n | **P0** | **已闭环**：`logicalmodel` 新增 `UserGroupWriteInput`/`GroupDirectoryWritePort`（POST/PUT/DELETE `/admin/user-groups[/:id]`，409→conflict）；admin 端口 + 分组新建/编辑/删除弹窗 + 行内 edit/delete；registry 解除 `new` disabled；i18n 双语。**D-WI-01**：分组徽章/排序/单模型倍率覆盖/渠道勾选表单未接；**D-WI-02**：code 编辑语义待裁决。 |
| `login-logs` | 独立 `/admin/login-logs` 列表/详情（IP/UA/结果/类型/日期） | 复用 audit 台账投影；无独立登录事件表/路由；写线缺 IP/UA/SessionRef | 登录日志归属与独立路由裁决；事件写线补字段；筛选/详情 | P1 | 待裁决（债务），本轮未改。 |
| `email-logs` | `/admin/email-logs` | mail listLogs 已接 | 日志 stage/host/duration 未回填；密码明文落库债务 | P1（主链已闭） | 待续债务，本轮未改。 |
| `feedbacks`（fallback unavailable） | 用户提交/附件/我的反馈；管理列表筛选/答复/归档/删除 | 无 capability/表/路由；前端 fallback 空页 | 新 capability feedback 双轴 + 表/迁移 + 前端收件箱/提交 | P1 | **未做（仍 fallback unavailable）**，待续批次。 |

### 2.3 渠道 / 模型组 B

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮结果 |
|---|---|---|---|---|---|
| `channels`（new/export 原 disabled；moveUp/moveDown/fetchUpstream） | 列表/新建/编辑/删除/复制/导出/导入；字段 name/baseUrl/apiKey/secretKey/concurrencyLimit/models/headers/proxyUrl/enabled | 后端 Create/Update/Delete + HTTP 已在；前端仅列表/排序/拉取；new/export disabled | 前端写面 adapter+表单+registry 启用；revision 真回执；export 需后端 Export 合同 P1；import/duplicate P2 | **P0**（写面）；P1 export | **已闭环（写面/回执）**：迁移 `00068_channeladmin.sql` 给 `model_channels`/`channel_models` 加 `revision`（默认 1）；创建=1、更新/启停/改并发/模型 upsert/排序递增；`api.Channel/ChannelModel` 暴露 `Revision`；快照行扩列预填字段。前端 `createChannel/updateChannel/deleteChannel` + 渠道弹窗、行内 edit/delete，registry 解除 `channels.new`。`export` **仍 disabled**（无 `ExportSystemChannels` 合同，P1）；duplicate/provider-catalog 后置；`fetchUpstream` nil 时 fail-closed。 |
| `models`（new 原 disabled；toggle/probe） | 模型新建/编辑/删除/排序/批量删/批量改价/协议/拉取导入/测试；字段价格/能力/协议/标签/配置 | 后端 Save/Delete/Toggle/Reorder/Fetch/Import/Test 合同+HTTP 已在；前端仅列表/启停/探测；new disabled | 前端写面 adapter+表单+registry 启用；revision 真回执；批量/健康下钻 P2 | **P0**（写面）；P1 排序/健康 | **已闭环（写面/回执）**：`createChannelModel/updateChannelModel/deleteChannelModel` + 模型弹窗 + 行内 edit/delete，registry 解除 `models.new`；toggle/创建/更新/导入用服务端实体 revision，reorder 写后回读列表取真实 revision，delete 显式 `revision: null`。批量删除/改价/改协议、健康下钻未做（P1/P2）。 |
| `providercatalog`（老仓设置/向导） | provider-catalog 刷新/校验/安装/模型模拟/报价 | 后端无目录刷新/校验/安装合同与 HTTP；前端未接 | 新能力/向导、模拟、报价 | P2 | 未做，待续；多 provider 插件不迁。 |

### 2.4 支付 / 额度组 C

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮结果 |
|---|---|---|---|---|---|
| `payments` / `payment-reconciliations` | 订单/对账列表、详情、CSV 导出、批量核对、支付设置/商品目录 | 读面/CSV/批量核对/明细抽屉已接 | 对账明细/导出边界与批量核对上限裁决；商品/支付设置 CRUD 后置 | P0 已闭；边界 P1；CRUD P2 | 本轮未改；边界裁决待续。 |
| `credit-operations`（refund 原 disabled） | 订单 settle/refund、批量 resolve、按用户 admin grant/调额；CreditPolicy/auto-refund 设置 | 后端 AdminResolve/AdminResolveBatch/AdminGrant/Refund + HTTP 已在；前端仅读流水；refund disabled | 前端 adapter + 行内/页面动作 + 二次确认 + registry 启用；真实回执；策略设置表单 P1 | **P0**（写面）；策略 P1 | **已闭环（写面）**：`capabilities/billing` 写轴 `resolveOrder/resolveOrdersBatch/grantCredits`；admin 四弹窗（单订单结算/退款、批量核对、手工调额）；registry 解除 `credit-operations.refund` 并改指订单读轴；退款额按 `Reserved−Actual−Refunded` 推导（与后端 `refund/logic.go` 一致）；grant 回执取后端 `Account.Version`，订单/批次/单码无版本列显式 `revision: null`。CreditPolicy/auto-refund/referral 表单 P1 待续。 |
| `redemption-codes`（batch 原 disabled） | 批次列表/新建（amount/count/note/expiresAt → 明文码一次性展示）、单码列表、禁用批次/单码 | 后端创建分支已存在；前端读/禁用已接；batch disabled | 前端 create 表单 + 一次性明文码弹窗 + registry 启用 + 真回执；如后端缺 codes/expiresAt 最小补齐 | **P0** | **已闭环（主路径）**：后端批次创建响应补 `Cache-Control: no-store`（明文码一次性返回）；前端 `createRedeemBatch` + 批次弹窗表单 + 一次性明文码清单（可复制、关闭不回显、不进列表）；registry 解除 `redemption-codes.batch` disabled。**D-BILL-01**：`expires_at` 迁移/领取校验未做（预留 `00069_billing.sql`）；**D-BILL-02**：明文码 hash/后缀分离既有债务；**D-BILL-03**：批量勾选主表通用 UX 未做（批量核对在弹窗内勾选）。 |
| `referral` | 返佣佣金列表 + `/admin/settings/referral` 设置写面 | 佣金读轴已接；设置写面未接 | 设置写面与主工作区未提交 referral 批次核对 | P1 | 本轮未做（与主工作区未提交批次重叠，按红线不碰）。 |
| 积分策略 / 自动退款设置 | `GET/PATCH /admin/settings/credits`、`/billing-auto-refund` | 后端 `auto_refund_enabled` 消费已接；无 admin 表单；CreditPolicy 未接 | 后台表单/键归属与回显 | P1 | 待续债务，本轮未做。 |

### 2.5 公告 / 资源组 G

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮结果 |
|---|---|---|---|---|---|
| `announcements`（new/edit/close） | 公告列表/新建/编辑/关闭 + 图片上传 | 读写主链路已接；写回执固定 revision 0；无图片上传轴；前台消费未接 | revision 列 + 真实回执；图片/前台消费 P2；编辑器素材 P2 | **P0**（回执） | **已闭环（回执）**：迁移 `00071_announcements.sql` 给 `announcements` 加 `revision`；create=1、update 递增、close SQL 层 +1 后重读；列表/feed/公开/写响应回显真实 revision；前端 create/update/close 取实体 revision。未加 CAS（Update/Close 不校验 expectedRevision，合同扩展另评估）；图片上传/前台消费未做（P2）。 |
| `banner-announcements`（new/edit/delete） | 横幅列表/新建/更新/删除 | 读写主链路已接；写回执固定 revision 0 | revision 列 + 真实回执；delete 动作型 `revision:null` | **P0**（回执） | **已闭环（回执）**：同 `00071_announcements.sql` 给 `banner_announcements` 加 `revision`；create/update 回显/回执真实 revision；`deleteBanner` 成功显式 `revision: null`；列表行保留 revision。未加 CAS（同上）；排序/时间窗语义未动。 |
| `resources`（delete 原 disabled） | 资源列表筛选/分页、预览/下载、批量删除（ids → deleted/failed/referenced） | 后端列表/删除/读取/统计/自检 + 前端端口均已接；列表无选择 UI，delete disabled | 列表勾选/全选 + 删除确认 + 仲裁摘要 + registry 启用 | **P0** | **已闭环**：`storage-resources-panel` 补行勾选/全选/半选/清空/已选计数、二次确认、真实调 `deleteStorageResources(ids)`、透传 `{deleted,failed,referenced}` 摘要（全删 info，部分失败/引用 warning；端口抛错保留选择且不刷新不伪造成功）；成功后清空选择并重读列表统计；registry 解除 `resources.delete` disabled；5 例组件挂载窄测。 |
| `agent-lessons` | Agent 记忆条目 | fallback | 排除边界（agentmemory） | **OUT** | 不处理。 |
| `overview`（getAnalyticsOverview fallback） | 分析看板：KPI/趋势/模型/用户分析/异常/CSV | 无 analytics 能力包；fallback null | 聚合口径/查询/CSV + 看板 | P2 | **未做（仍 fallback unavailable）**，待续批次。 |
| `logs` | 调用日志筛选/详情/统计/CSV/媒体预览下载/失败任务恢复 | 读/详情/统计/CSV 已接；筛选控件未接；媒体/恢复未做 | 筛选控件 P1；媒体端点 P1；恢复链路 P2（依赖 task 合同） | P1/P2 | 读/详情/统计/CSV 保持已接；筛选控件/媒体/恢复未做，待续。 |

### 2.6 排除组 D/E 与老仓其它页面

| 老仓/registry 项 | 说明 | 处理 |
|---|---|---|
| `plugins`、`workbench-tools`、`pose-library`、`skills`、`skill-edit`、`skill-curation`、`prompt-templates` | 09 报告边界；技能/工具/提示词/工作台工具 | **OUT**（仍 disabled/fallback 属排除，不计未完成） |
| `ecommerce-agent`、`ecommerce-library`、`library-skills`、`library-categories`；drama/shortplay | 用户明确排除 ecommerce/drama/workbench 及其后台配置 | **OUT** |
| 老仓 `theme`、`storyboard-prompts` 等页面 | 主题纪律/提示词/故事板不在本轮 admin 设置接线范围 | **OUT / 后置** |
| 灵感源 `inspiration-feed` 同步 | 缺整域；与 `feature_availability.inspirationSourcesVisible` 关系待裁决 | 待续 P2 债务 |

## 3. 本轮完成明细（P0，按 lane）

| lane / 分支 | 提交（lane 分支，均基于 `439b85f17`） | 核心改动 | lane 报告 |
|---|---|---|---|
| `public` / `feat/admin-wire-public` | `545d8b3f1` | 后端删除 `welcome.enabled` 双源，`WelcomeEnabled` 单一读 `feature_availability.welcomeEnabled`；新增 `/public/appearance`、`/features` 前端 adapter 与 `PublicSettingsProvider`；外壳品牌/登录 BrandStage/页脚/SEO 消费；欢迎门禁真实调端口 fail-closed；账户分组门控；admin 外观 16 字段回显修正 | `public.md` |
| `policy` / `feat/admin-wire-policy` | `7ab2a9f60`、`98ccfb68e`、`badf7cd5e`、`8e068d075`、`22e072e45`、`2d5dd1790` | `drawing_engine` 公开读轴 + 画布编辑器选择；`response_interception` W1 用户可见失败理由替换（原始日志/审计不经过）；`runtime_policy` 上游请求超时 typed 消费（300s/10–600s）；`.gitignore` 补 `web/dist/` | `policy.md` |
| `identity` / `feat/admin-wire-identity` | `5bdd4472e`、`80c4d91ee` | `saveAccess` 逐键 CAS + 冲突分类 + 真实 revision 回读/刷新；`user-groups` 新建/编辑/删除闭环并解除 `new` disabled；`client_auth_method` 控件；Linux.do 运行时消费登记债务 | `identity.md` |
| `channels` / `feat/admin-wire-channels` | `9f0f3cb48`、`5a93d0cd9` | 迁移 `00068_channeladmin.sql` 加 revision；渠道/模型创建、更新、删除、启停、排序、导入真回执；渠道/模型弹窗与行内 edit/delete；解除 `channels.new`、`models.new` disabled；快照行扩列；SQLite 实库测试 | `channels.md` |
| `assets` / `feat/admin-wire-assets` | `c328ee1e5` | `resources` 行选择/全选/半选/删除确认/真实仲裁摘要/失败保留选择；解除 `resources.delete` disabled；`storage.system` 回显/回执核对；`allow_user_s3` 登记 P2 债务 | `assets.md` |
| `billing` / `feat/admin-wire-billing` | `57f8dfad1`、`3eec8c9f3`、`839e72c09` | 批次新建响应 `no-store`；兑换码批次新建 + 一次性明文码弹窗；单订单结算/退款、批量核对、手工调额写轴与弹窗；解除 `redemption-codes.batch`、`credit-operations.refund` disabled；grant 真实 `Account.Version`，无版本实体显式 null | `billing.md` |
| `receipts` / `feat/admin-wire-receipts` | `c4d3a22a2`、`55b261525` | 迁移 `00070_mail.sql`、`00071_announcements.sql` 加 revision；mail 保存/更新 revision 递增并回显；公告 create/update/close、横幅 create/update 真实回执；测试信/删除横幅显式 `revision: null` | `receipts.md` |

集成分支 `feat/admin-wiring-integration` 上的合并与修复提交（在基线 `439b85f17` 之后）：

- `934779910` docs(admin-wire): 总报告骨架与全量缺口矩阵初稿
- `c9beb4f67` Merge `feat/admin-wire-assets`
- `caa0d6604` Merge `feat/admin-wire-identity`（解 `use-admin-action.ts`/`types.ts` 冲突，合并 intent/ports/返回并集）
- `a5846bbe4` Merge `feat/admin-wire-receipts`
- `bc95fea1b` Merge `feat/admin-wire-channels`（解 hook/types/config-list 冲突，合并渠道/分组弹窗与确认文案；i18n 重生成）
- `3077d6121` fix(admin-wire): 合并后对齐写回执测试夹具与 i18n 生成物
- `ca181c597` Merge `feat/admin-wire-public`（i18n 重生成）
- `80143172a` chore(i18n): 集成后重新生成 admin 文案注册表
- `b5016918d` Merge `feat/admin-wire-billing`（解 hook/ports/types/config-list/index 冲突：合并四类弹窗、intents、控制器；订单行数值归一 `String(...)` 兼容 `AdminRowValue`；i18n 重生成）
- `db67f57e5` fix(admin-wire): 对齐合并后订单行数值归一与 i18n 生成物
- `d924b62a8` Merge `feat/admin-wire-policy`（解 `public_test.go` add/add 与 policysettings adapter/ports 冲突；合并 public/drawing-engine 两套读轴与测试）
- 其后总报告更新提交见 `git log -- docs/build/impl/2026-12-19-admin-settings-wiring/README.md`

## 4. 仍 disabled / unavailable 项与待续批次

### 4.1 非排除项（真实未完成，均保留 disabled/unavailable 或部分接）

| 项 | 当前状态 | 原因 / 待续内容 |
|---|---|---|
| `channels.export` | **disabled** | 后端无 `ExportSystemChannels` 合同与 HTTP；需补导出合同/实现/surface（P1） |
| `ark-private-assets.save` | **disabled** | 无独立能力包/表/HTTP；整域待建（P2） |
| `system-update.check` / `rollback` | **disabled** | 无运维能力包/状态机/HTTP；整域待建（P2） |
| `system-performance.clearCache` | **disabled** | 无性能快照读轴/清缓存动作；整域待建（P2） |
| `feedbacks` | **fallback unavailable** | 无 feedback 能力包/表/路由；待建整域（P1） |
| `overview`（analytics） | **fallback unavailable** | 无 analytics 聚合能力包；看板/趋势/异常/CSV 待建（P2） |
| `logs` 筛选控件 / 媒体预览下载 / 失败任务恢复 | 部分未接 | 读/详情/统计/CSV 已接；筛选控件与媒体端点 P1、恢复链路依赖 task 合同 P2 |
| `users` 删除/解锁、跨域子页签、筛选分页、存储配额 | 未接 | P1 待续 |
| `login-logs` 独立路由 | 未接 | 归属/路由待裁决；写线缺 IP/UA/SessionRef |
| `email-logs` stage/host/duration、密码明文 | 未接/债务 | P1 待续 |
| `referral` 设置写面 | 未接 | 与主工作区未提交 referral 批次重叠，P1 待集成 |
| CreditPolicy / auto-refund 设置表单 | 未接 | 后端 `auto_refund_enabled` 消费已接但后台无表单；P1 待续 |
| `payments` 商品目录/支付设置 CRUD | 未接 | P2 待续 |
| `providercatalog` 向导 | 未接 | 无后端目录/校验/安装合同；P2 待续 |
| `allow_user_s3` 消费端 | 未消费 | 开关读写正常；无用户侧 S3 入口/端口（P2，D3） |
| `libtv` token/测试连接/导入流 | 未消费 | 加密端口缺失（P2，D2）；仅 enabled 可配 |
| `runtime_policy` 其余字段 | 未消费 | D4：resource/storage/task 各组及 request 其余字段待对应消费方落地 |
| `response_interception` 其余出口 | 未覆盖 | D5：agentgateway 分类码/渠道错误透传/文本流；结构化编辑器未做 |
| `drawing_engine` tldraw 本体/license | 未打包 | D6：`tldraw-pending` 占位；license 待加密端口 |
| 外观 `logoLight/logoDark`、`icp*` 页脚、素材槽上传 | 未渲染/未做 | P2 外观消费批次 |
| `/features` 未映射开关 | 未接 | `pluginCenterEnabled`/`systemPluginsVisibleToUsers`（无独立入口，skills 边界）、`inspirationSourcesVisible`、`timelineTranscriptionEnabled`；`runningHub`/`arkAssets` 无投影 |
| 删除/测试信/无版本实体 | 显式 `revision: null` | 实体无版本列或动作型回执，不伪造 revision；CAS 扩展另评估 |
| 公告/横幅编辑 CAS | 未做 | 仅真实回执，Update/Close 不校验 expectedRevision |
| E2E | 未做 | 按约束不做浏览器端到端；需与后端同起走查 |
| PostgreSQL 实库 | **未验证** | 无 `BASHART_TEST_PG_DSN`；仅 SQLite 实库 + `pg_live` 编译确认 |

### 4.2 排除项（OUT-OF-SCOPE，不计未完成）

- `skill-edit` save/delete（disabled）、`ecommerce-agent` save（disabled）、`agent` save（disabled）、`agent-lessons`（fallback）、`skills`/`skill-curation`/`prompt-templates`/`plugins`/`workbench-tools`/`pose-library`/`ecommerce-library`/`library-skills`/`library-categories`；
- drama/shortplay/ecommerce/workbench 消费域及后台配置；
- 老仓多 provider 插件回迁；
- 排除域特性开关 `shortDramaEnabled`/`shortplayEnabled`/`imageWorkbenchEnabled`/`videoWorkbenchEnabled`/`ecommerceEnabled`/`ecommerceVideoEnabled` 未接、未建页面。

## 5. 共享文件与集成冲突记录

- **主工作区未提交批次绝对未触碰**：51+ 未提交文件（identity 注册/OAuth/referral、email verification、policysettings 新键、auth-scene、router 等）与未跟踪 `backend/foundation/verification/`、`web/src/app/auth-scene/ui/auth-register-form.tsx` 保持原样；所有开发/提交只在 `-wt-wiring-recon`、`-wt-wire-*`、`-wt-wiring-integration` 独立 worktree 完成。既有 `-wt-affiliate`/`-wt-integration`/`-wt-payment` 等旧 worktree 未触碰。
- **共享文件集成冲突及语义处理**：
  - `web/src/features/admin/hooks/use-admin-action.ts`：assets/identity/channels/billing 四方叠加；合并保留全部弹窗态与控制器（group/channel/channelModel/createBatch/resolve/bulk/grant/deleteResources）、`openIntent` 统一为 `(action, row)`、`triggerRowAction` 并集、写回调并集。
  - `web/src/features/admin/model/types.ts` / `ports.ts` / `index.ts`：合并所有 intent、端口方法、DTO 导出（渠道、分组、资源删除、计费四写）。
  - `web/src/features/admin/ui/config-list.tsx`：合并全部 Dialog 渲染与确认文案 switch（公告/横幅/分组/渠道/模型）；保留通用行内/工具栏动作绑定。
  - `web/src/capabilities/policysettings/{adapter,ports}.ts`：合并 public（appearance/features）与 policy（drawingEngine）两套读轴与 imports。
  - `backend/capability/policysettings/surface/http/public_test.go`：add/add 冲突，重写为合并版测试（外观/欢迎/绘图引擎 + 方法/路由异常）。
  - `web/src/app/adapters/adapters.test.ts`：补分组与渠道模型写端口 stub；`bulk-resolve-dialog.tsx`/`resolve-dialog.tsx` 对 `AdminRowValue` 做 `String(...)` 归一（兼容身份/分组合并后扩展的行值联合类型）。
  - i18n：`web/src/i18n/generated/registry.ts` 统一 `bun run i18n:gen` 重新生成（最终 2636 keys × 2 locales）；`boot-messages.json` 仅本机 autocrlf 行尾噪声，已还原未提交。
- **与主工作区未提交批次的潜在语义重叠（合并前需人工核对）**：`web/src/app/auth-scene/ui/brand-stage.tsx`（public 仅增外观 props/hook，未改 AuthScene 结构）、`auth-scene/**`、`router`、`policysettings/{api/module}` 新键、`backend/foundation/verification`、identity 注册/OAuth/referral、`admin-capability-ports.ts`、`registry.ts`、`route-modules.ts`。合并时保留双方语义，尤其 `access` 键目录、referral 设置、注册校验、LinuxDO OAuth provider、auth-scene 登录 UI。
- `web/dist/` 已由 policy lane 补入 `.gitignore`；所有 lane 未提交 `web/dist/`、`.codegraph/`、`node_modules/`。

## 6. 验证证据（集成 worktree 实跑）

### 6.1 后端（`F:\Trae projects\bashArt-greenfield-wt-wiring-integration\backend`）

| 命令 | 结果 |
|---|---|
| `go build ./...` | exit 0 |
| `go vet ./...` | exit 0 |
| `go vet -tags pg_live ./...` | exit 0（仅编译确认） |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`；observe 为既有 advisory |
| `go test -race -count=1 ./capability/policysettings/...` | 全绿（store 51.352s；surface/http 6.961s） |
| `go test -race -count=1 ./capability/mail/... ./capability/announcements/... ./capability/channeladmin/...` | 全绿（mail/store 24.1s、announcements/store 23.324s、channeladmin/store 20.796s 等） |
| `go test -race -count=1 ./capability/billing/... ./capability/provider/...` | 全绿（billing/store 224.408s、provider/transport 15.162s 等） |
| `go test -count=1 ./migrations/...` | `ok bashart/backend/migrations 3.984s` |
| `go test -count=1 ./assembly/...` | `ok bashart/backend/assembly 66.366s`；`ok .../contracttest 1.753s` |

### 6.2 前端（`F:\Trae projects\bashArt-greenfield-wt-wiring-integration\web`）

| 命令 | 结果 |
|---|---|
| `bun run typecheck` | exit 0（零诊断） |
| `bun run i18n:gen` / `bun run i18n:check` | 生成 2636 keys × 2 locales；check 一致 |
| `bun run lint` | `[guard] 通过（886 文件）`；剩余 G22a/G24/G26 为基线既有观察项 |
| `bun test --isolate` | **1109 pass / 0 fail**，10881 expect，186 files（41.99s） |
| `bun run build` | `✓ built in 1.73s`，exit 0 |

### 6.3 未验证项（如实登记）

- **PostgreSQL 实库未验证**：无 `BASHART_TEST_PG_DSN`；所有新增迁移/加列/`revision = revision + 1`/typed 读轴仅 SQLite 实库与 `pg_live` 编译确认，未对真实 PG 执行迁移与 `pg_live` 用例。
- **未做浏览器 E2E**：前端仅单测/窄测/构建与 guard；未与真实后端同起做浏览器走查。
- 前一轮已知 `modules/critique/store` SQLite 并发用例偶发失败（`TestSQLite_ReportReplayIgnoresClockAndConcurrentSameID`）属既有 flake，本轮未改该域、未以全量 `go test ./...` 作为唯一证据。

## 7. 债务与待裁决登记

| ID / 项 | 内容 | 归属 / 退出条件 |
|---|---|---|
| PG 未验证 | 无 `BASHART_TEST_PG_DSN`，加列迁移/revision 递增/typed 读轴仅 SQLite 实库覆盖 | 集成环境提供 PG DSN，跑 `pg_live` 并核对布尔/重绑/时间/`ALTER TABLE ADD COLUMN` |
| 凭证加密端口缺失 | tldraw license key、LibTV token、LinuxDO client secret 不得明文落库/回显；相关字段/动作被阻断 | 平台底座提供加密端口后补存取、hasToken 回显、连接测试/导入流/provider 运行时 |
| D2 / D3 `libtv`、`allow_user_s3` | 开关可配但无运行时消费；LibTV token/测试未接，用户自带 S3 无入口 | 加密端口 / 用户侧 S3 消费方落地后按开关 fail-closed 接入 |
| D4 `runtime_policy` 其余字段 | resource/storage/task/request 其余限额/TTL/并发/超时未迁移；当前仅上游请求超时 | 对应 task/storage/assets 消费方 lane 落地后逐组补 typed reader/上下界/分区表单 |
| D5 response_interception 其余出口 | 仅 W1 worker 用户可见失败理由；agentgateway 分类码、渠道错误透传、文本流未接 | 各出口确认真实用户可见文案后按同一边界扩展 |
| D6 tldraw 本体/license | `drawing_engine=tldraw` 为 `tldraw-pending` 占位 | 打包 tldraw 编辑器 + license 加密存取 + 历史笔画兼容 |
| D-WI-01 / D-WI-02 分组表单 | 渠道勾选/徽章/排序/模型倍率覆盖未进表单；分组 code 编辑语义待裁决 | 前端 admin + logicalmodel 写轴后续切片 |
| D-WI-03 Linux.do 运行时 | provider 表装配期静态注入；secret 不落库；与未提交 identity 批次重叠 | 加密端口 + 运行时按策略解析 provider + 回调校验联调 |
| D-BILL-01 / 02 / 03 | 兑换码 `expires_at` 未迁移（预留 `00069_billing.sql`）；明文码 hash/后缀分离既有债务；批量核对主表通用勾选 UX 未下沉 ConfigList | billing store/领码校验/迁移评审；后续通用 admin 选择能力 |
| 公告/横幅 CAS | 后端 Update/Close 不校验 expectedRevision，仅真实回执 | 合同扩展评估后补乐观锁；不造假冲突行为 |
| 用户 OSS (`allow_user_s3`) 冲突 | 设置可读写但无用户侧 S3 入口；与产品/架构裁决相关 | 产品确认是否提供用户自带 S3 及入口后接闸 |
| 灵感同步 `inspiration-feed` | 整域未建；`inspirationSourcesVisible` 与同步/入口关系待裁决 | 后续 inspiration lane 裁决并建域 |
| 登录日志归属 | 独立 `/admin/login-logs` 表/路由 vs 复用 audit 台账待裁决；写线缺 IP/UA/SessionRef | 审计/identity 归属裁决后补事件字段与筛选/详情 |
| 密码明文/邮件日志字段 | mail_config 密码明文落库既有债务；日志 stage/host/duration 未回填 | 凭证加密端口就位后迁移并补观测字段 |
| 主工作区未提交批次 | identity 注册/OAuth/referral、email verification、policysettings 新键、auth-scene、router 等 51+ 文件未纳入本集成分支 | 用户提交/整理该批次后合并 `feat/admin-wiring-integration`，按 §5 重叠清单保留双方语义 |
| 既有 L0 债务 | 上一轮 gap 报告的 `TOOL_SCHEMA.json` stale、canvas node 声明生成物过期、钱包流水分页、用户删除/解锁/存储配额等 | 原 owner 按上一轮台账继续推进 |

## 8. 主工作区未提交批次保护说明

- 本轮所有开发在 `F:\Trae projects\bashArt-greenfield-wt-wire-*` 与 `-wt-wiring-integration` 独立 worktree 进行；未在主工作区执行任何写/提交/stash/revert/checkout/merge。
- 既有 worktree `-wt-affiliate`、`-wt-integration`、`-wt-payment` 及其他旧 lane worktree 未触碰。
- 主工作区当前仍停留在 `feat/admin-settings-gap-integration` @ `5758703fd` 及其 51+ 未提交改动；集成结果在独立分支 `feat/admin-wiring-integration`，未 push，待用户裁决合并时机。
- `.codegraph/`、`web/dist/`、`node_modules/` 未提交；`web/dist/` 忽略规则已补入 `.gitignore`（随 policy lane 提交）。