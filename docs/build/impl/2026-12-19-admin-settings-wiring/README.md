# admin 设置 → 能力包接线补齐 · 集成总报告（2026-12-19）

> 基线：`5758703fd`（其上 `7f2fcab46` 为 foundation dialect sink 收口）；共享回执合同基线提交 `439b85f17`。
> 集成分支：`feat/admin-wiring-integration`（从基线拉出，不触碰主工作区未提交批次）。
> 方法：从老仓 `F:\Trae projects\open-ai-canvas` 的 `web/src/pages/admin/**` 与后台接口倒推，两路只读侦察产出“设置/动作 → 能力包缺口矩阵”，再按功能域拆独立 worktree lane 并行施工，总协调做语义合并、验证与落档。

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
- 全仓设置消费端只有 5 条真实接线：邮件域名白名单、注册门禁、身份 `RegistrationPolicy`、资产存储桶查找、计费自动退款；`feature_availability / runtime_policy / drawing_engine / response_interception / libtv / site_appearance` 在 policysettings 外基本 0 消费方（`site_appearance`/`features`/`welcome` 仅公开 HTTP 投影，Web 无消费面）。
- 写回执：仅 policysettings 单键写返回真实 revision；`saveAccess` 拆 9 次 `set` 未传 per-key `expectedRevision` 且固定 `revision: 0`；email / channel / announcement / banner / billing 等多处真实调用后仍固定 `{ok:true,key,revision:0}`。

## 2. 全量缺口矩阵（admin 设置/配置/动作 → 能力包）

> 列说明：**施工前状态**以 HEAD `5758703fd` 为准；**本轮处理**在集成完成后回填。

### 2.1 系统设置组 F（设置页）

| config id / 键 | 字段与动作 | 老仓语义要点 | 施工前状态 | 缺口与落点 | 优先级 | 本轮处理 |
|---|---|---|---|---|---|---|
| `appearance` / `site_appearance` | brandName/brandSlug/loginTitle/loginDescription/loginVideo/loginPoster/seoTitle/seoDescription/footerCopyright/purchaseLink；save | 品牌、登录媒体、SEO、页脚；保存后公开投影到全站 | admin 表单可读写回显、revision 真实；后端只存 + `/public/appearance` 投影；Web 无消费面 | 补 Web 公开外观 adapter 与外壳/登录/SEO/页脚 fail-closed 消费；缺字段与素材槽后置 | **P0**（消费/回显）；素材 P2 | 本轮 lane public |
| `drawing-engine` / `drawing_engine` | defaultEngine（excalidraw/tldraw）；save | defaultEngine + tldrawLicenseKey；画布运行时选默认编辑器；license 走 env/加密兜底 | 只存不消费；无公开读取面；license 字段因加密端口缺失未建模 | 公开安全读轴 + 画布运行时按设置选默认引擎；缺/坏 fail-closed excalidraw；license 债务登记 | **P1**（本轮提前 P0 消费） | 本轮 lane policy |
| `runtime-policy` / `runtime_policy` | policy JSON；save | resource/storage/task/request 类型化限额（30+ 字段），各运行时读取 | 只存不消费；松散 map，无 typed consumer | 固化至少一组 typed 字段/默认/边界并接入真实运行时消费点；其余字段待续 | **P1** | 本轮 lane policy（部分） |
| `features` / `feature_availability` | 15 开关；save | 前台入口按开关显隐；公开投影 | 仅 `/features` 投影；Web 无 adapter/消费面 | 补 Web adapter，非排除域现有入口接真实显隐，排除域开关不接 | **P1** | 本轮 lane public |
| `welcome.enabled`（独立键） | 无独立 admin 控件，由 `features.welcomeEnabled` 承担 | 欢迎页门禁 | 后端阅读器 + `/public/welcome` + adapter 已接；creation 场景未调用；unavailable 回退 true；与 `feature_availability.welcomeEnabled` 双源漂移 | 统一单一真源；欢迎页/路由真实读取，缺/坏 fail-closed false；移除 true 回退 | **P0** | 本轮 lane public |
| `access` / 9 键 + `linuxdo_oauth` | registrationEnabled/requireEmail/requireVerification/loginMode/agreementTitle/agreementContent/linuxdoEnabled/linuxdo 字段/allowedDomains；save | 注册门禁、协议、登录方式、LinuxDO OAuth 配置；保存后刷新公开设置 | 读/写已接、部分消费已接（RegistrationPolicy、白名单、注册门禁）；`saveAccess` 无 per-key expectedRevision，固定 `revision:0`；`LinuxDOConfig()` 无消费者；缺 `clientAuthMethod` 控件 | 读轴保留每键 revision → 逐键 CAS 保存 → 真实回执与冲突分类；`clientAuthMethod` 回显；LinuxDO OAuth 运行时消费（受加密端口/未提交批次约束） | **P0**（CAS/回显）；OAuth P1 | 本轮 lane identity |
| `email` / mail 配置 | enabled/host/port/username/password/encryption/fromEmail/fromName；save/test | SMTP 配置 + 测试信 + 日志；白名单老仓在邮件面板 | 读写/测试信已接；写回执固定 revision 0；无 revision 列；白名单拆到 access 且已桥接 | mail_config 加 revision 列并真实回读；测试信动作回执 `revision:null`；白名单归属裁决记录 | **P0**（回执）；P1 其余 | 本轮 lane receipts |
| `storage` / `storage.system` | bucket/endpoint/cdnBaseUrl；save/probe | 多 provider/region/CDN/凭证/公网基址；连接自检 | 系统桶查找已接运行时；表单可读写、revision 真实；多 provider 高级字段未迁（范围外/后置） | 核对回显与回执；高级 provider/region/CDN 写入债务 | **P1**（主链路已闭） | 本轮 lane assets 核对 |
| `storage-access` / `allow_user_s3` | allowUserS3；save | 用户自带 S3 开关 | 只存不消费；无用户侧入口 | 需真实用户自带 S3 入口/端口后 fail-closed 接闸；本轮若不存在则登记 P2 债务 | **P2** | 本轮 lane assets 核对/登记 |
| `ark-private-assets` | group/session/reviewEnabled/grantEnabled；save（disabled） | 私有素材设置 + 分组/会话/审核/授权向导 | 占位，无能力包/HTTP/表；save disabled | 新 capability + 迁移 + 双轴 HTTP + 前端向导 | **P2** | 待续批次（未做） |
| `response-interception` / `response_interception` | interceptEnabled + rules JSON；save | enabled + 有序规则（contains→replace），仅替换用户可见文案，不动上游体/日志 | 只存不消费 | 后端真实文案出口接规则替换，首命中、大小写不敏感、fail-closed；结构化编辑器后置 | **P1**（本轮提前 P0 消费） | 本轮 lane policy |
| `third-party` / `libtv` | enabled；save | enabled + token + UUID 测试连接 | 只存不消费；token 未持久化（缺加密端口）；无测试动作 | 加密端口就绪后接凭证/测试动作/导入流开关；本轮不造假 | **P2** | 待续/阻断（加密端口） |
| `system-update` | updateChannel/autoUpdate；check/rollback（disabled） | 版本状态机：检查/启动/回滚（reason 必填） | 占位，无能力包/HTTP；动作 disabled | 运维能力包（状态/检查/启动/回滚）+ 审计 | **P2** | 待续批次（未做） |
| `system-performance` | cpuLimit/memoryLimit/cacheEnabled/queueLimit；clearCache（disabled） | 只读 KPI + 清运行时缓存（15s 刷新） | 占位，无能力包；字段语义与老仓不一致 | 性能快照读轴 + 清缓存动作；限额字段应归 runtime_policy 合同 | **P2** | 待续批次（未做） |
| `agent` | slotCount/residentEnabled/canvasLimit/dynamicSubagents/webSearch/defaultSkills；save（disabled） | Agent 调度/联网/默认技能 | 占位 disabled | 排除边界（09 报告；agentmemory/agent 专属 lane） | **OUT** | 不处理 |

### 2.2 用户 / 权限组 A

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮处理 |
|---|---|---|---|---|---|
| `users`（new/disable/bulkDisable） | 列表筛选（keyword/status/role/group/分页）；新建/编辑/删除/停用/详情（账本/任务/审计/存储配额） | 列表/详情/新建/编辑/停用/批量停用已接；无删除/解锁/跨域子页签/配额；前端仅搜索框单页 20 | 删除/解锁、跨域子页签、筛选分页、存储配额补合同与 UI | P1 | 待续（未做） |
| `user-groups`（new disabled） | 分组 CRUD（name/code/ratioBasisPoints/pointsPerUsd 等） | 后端 logicalmodel Groups CRUD + HTTP 已在；前端仅读轴，new disabled | 前端 capability/ports/adapter 读写 + 编辑器 + registry 启用 + i18n | **P0** | 本轮 lane identity |
| `login-logs` | 独立 `/admin/login-logs` 列表/详情（IP/UA/结果/类型/日期） | 复用 audit 台账投影；无独立登录事件表/路由；写线缺 IP/UA/SessionRef | 登录日志归属与独立路由裁决；事件写线补字段；筛选/详情 | P1 | 待裁决（债务） |
| `email-logs` | `/admin/email-logs` | mail listLogs 已接 | 日志 stage/host/duration 未回填；密码明文落库债务 | P1（主链已闭） | 待续债务 |
| `feedbacks`（fallback unavailable） | 用户提交/附件/我的反馈；管理列表筛选/答复/归档/删除 | 无 capability/表/路由；前端 fallback 空页 | 新 capability feedback 双轴 + 表/迁移 + 前端收件箱/提交 | P1 | 待续批次（未做） |

### 2.3 渠道 / 模型组 B

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮处理 |
|---|---|---|---|---|---|
| `channels`（new/export disabled；moveUp/moveDown/fetchUpstream） | 列表/新建/编辑/删除/复制/导出/导入；字段 name/baseUrl/apiKey/secretKey/concurrencyLimit/models/headers/proxyUrl/enabled | 后端 Create/Update/Delete + HTTP 已在（无 headers 自由字段，已有 ProxyURL/ConcurrencyLimit/APIKey/SecretKey）；前端仅列表/排序/拉取；new/export disabled | 前端 create/update/delete adapter+表单+registry 启用；revision 真回执；export 需后端 Export 合同 P1；import/duplicate P2 | **P0**（写面）；P1 export | 本轮 lane channels（export 待续） |
| `models`（new disabled；toggle/probe） | 模型新建/编辑/删除/排序/批量删/批量改价/协议/拉取导入/测试；字段价格/能力/协议/标签/配置 | 后端 Save/Delete/Toggle/Reorder/Fetch/Import/Test 合同+HTTP 已在；前端仅列表/启停/探测；new disabled | 前端 create/update/delete adapter+表单+registry 启用；revision 真回执；批量/健康下钻 P2 | **P0**（写面）；P1 排序/健康 | 本轮 lane channels |
| `providercatalog`（老仓设置/向导） | provider-catalog 刷新/校验/安装/模型模拟/报价 | 后端无目录刷新/校验/安装合同与 HTTP；前端未接 | 新能力/向导、模拟、报价 | P2 | 待续（未做；多 provider 插件不迁） |

### 2.4 支付 / 额度组 C

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮处理 |
|---|---|---|---|---|---|
| `payments` / `payment-reconciliations` | 订单/对账列表、详情、CSV 导出、批量核对、支付设置/商品目录 | 读面/CSV/批量核对/明细抽屉已接 | 对账明细/导出边界与批量核对上限裁决；商品/支付设置 CRUD 后置 | P0 已闭；边界 P1；CRUD P2 | 边界裁决待续 |
| `credit-operations`（refund disabled） | 订单 settle/refund、批量 resolve、按用户 admin grant/调额；CreditPolicy/auto-refund 设置 | 后端 AdminResolve/AdminResolveBatch/AdminGrant/Refund + HTTP 已在；前端仅读流水；refund disabled | 前端 adapter + 行内/页面动作 + 二次确认 + registry 启用；真实回执；策略设置表单 P1 | **P0**（写面）；策略 P1 | 本轮 lane billing |
| `redemption-codes`（batch disabled） | 批次列表/新建（amount/count/note/expiresAt → 明文码一次性展示）、单码列表、禁用批次/单码 | 后端创建分支已存在（核对是否返回明文码/过期时间）；前端读/禁用已接；batch disabled | 前端 create 表单 + 一次性明文码弹窗 + registry 启用 + 真回执；如后端缺 codes/expiresAt 最小补齐 | **P0** | 本轮 lane billing |
| `referral` | 返佣佣金列表 + `/admin/settings/referral` 设置写面 | 佣金读轴已接；设置写面未接 | 设置写面（enabled/mode/commissionRateBasisPoints）与主工作区未提交 referral 批次核对 | P1 | 待续（与未提交批次重叠） |
| 积分策略 / 自动退款设置 | `GET/PATCH /admin/settings/credits`、`/billing-auto-refund` | 后端 `auto_refund_enabled` 消费已接；无 admin 表单；CreditPolicy 未接 | 后台表单/键归属与回显 | P1 | 待续债务 |

### 2.5 公告 / 资源组 G

| config id / 动作 | 老仓语义 | 施工前状态 | 缺口与落点 | 优先级 | 本轮处理 |
|---|---|---|---|---|---|
| `announcements`（new/edit/close） | 公告列表/新建/编辑/关闭 + 图片上传 | 读写主链路已接；写回执固定 revision 0；无图片上传轴；前台消费未接 | revision 列 + 真实回执；图片/前台消费 P2；编辑器素材 P2 | **P0**（回执） | 本轮 lane receipts |
| `banner-announcements`（new/edit/delete） | 横幅列表/新建/更新/删除 | 读写主链路已接；写回执固定 revision 0 | revision 列 + 真实回执；delete 动作型 `revision:null` | **P0**（回执） | 本轮 lane receipts |
| `resources`（delete disabled） | 资源列表筛选/分页、预览/下载、批量删除（ids → deleted/failed/referenced） | 后端列表/删除/读取/统计/自检 + 前端端口均已接；列表无选择 UI，delete disabled | 列表勾选/全选 + 删除确认 + 仲裁摘要 + registry 启用 | **P0** | 本轮 lane assets |
| `agent-lessons` | Agent 记忆条目 | fallback | 排除边界（agentmemory） | **OUT** | 不处理 |
| `overview`（fallback） | 分析看板：KPI/趋势/模型/用户分析/异常/CSV | 无 analytics 能力包；fallback null | 聚合口径/查询/CSV + 看板 | P2 | 待续批次（未做） |
| `logs` | 调用日志筛选/详情/统计/CSV/媒体预览下载/失败任务恢复 | 读/详情/统计/CSV 已接；筛选控件未接；媒体/恢复未做 | 筛选控件 P1；媒体端点 P1；恢复链路 P2（依赖 task 合同） | P1/P2 | 待续（未做） |

### 2.6 排除组 D/E 与老仓其它页面

| 老仓/registry 项 | 说明 | 处理 |
|---|---|---|
| `plugins`、`workbench-tools`、`pose-library`、`skills`、`skill-edit`、`skill-curation`、`prompt-templates` | 09 报告边界；技能/工具/提示词/工作台工具 | **OUT** |
| `ecommerce-agent`、`ecommerce-library`、`library-skills`、`library-categories`；drama/shortplay | 用户明确排除 ecommerce/drama/workbench 及其后台配置 | **OUT** |
| 老仓 `theme`、`storyboard-prompts` 等页面 | 主题纪律/提示词/故事板不在本轮 admin 设置接线范围 | **OUT / 后置** |
| 灵感源 `inspiration-feed` 同步 | 缺整域；与 feature_availability.inspirationSourcesVisible 关系待裁决 | 待续 P2 债务 |

## 3. 本轮完成明细（P0）

> 待各 lane 集成后回填：分支、提交、实际改动、设置生效/回显/回执证据。

## 4. 仍 disabled / unavailable 项与待续批次

> 待集成后回填（区分排除项与非排除后置项）。

## 5. 共享文件与集成冲突记录

> 待集成后回填。

## 6. 验证证据

> 待集成后回填。

## 7. 债务与待裁决登记

- **PG 实库未验证**：无 `BASHART_TEST_PG_DSN`；所有 SQL/迁移/store 仅 SQLite 实库验证，`pg_live` 至多编译确认。退出条件：带 PG DSN 环境跑通 `pg_live` 并核对布尔/占位重绑/时间比较/加列迁移。
- **凭证加密端口缺失**：tldraw license key、LibTV token、LinuxDO client secret 不能明文落库/回显；相关设置字段/动作受阻断，需加密端口就位后补齐。
- **用户自带 OSS/S3 (`allow_user_s3`)**：设置键可读写但无用户侧 S3 入口/消费端；范围外且缺用户侧合同，待产品/架构裁决后接闸。
- **灵感同步 (`inspiration-feed`)**：整域未建，`inspirationSourcesVisible` 开关与同步/入口关系待裁决。
- **登录日志归属**：独立 `/admin/login-logs` 路由/表 vs 复用 audit 台账待裁决；事件写线缺 IP/UA/SessionRef。
- **主工作区未提交批次**：identity 注册/OAuth/referral、email verification、policysettings 新键、auth-scene、router 等 51+ 文件未纳入本轮集成分支；与 access 表单、LinuxDO OAuth、referral 设置、auth-scene 公开设置消费存在重叠，合并时需保留双方语义并手工核对。
- 其它按 lane 报告追加。

## 8. 主工作区未提交批次保护说明

- 本轮所有开发在 `F:\Trae projects\bashArt-greenfield-wt-wire-*` 与 `-wt-wiring-integration` 独立 worktree 进行；未在主工作区执行任何写/提交/stash/revert/checkout。
- 既有 worktree `-wt-affiliate`、`-wt-integration`、`-wt-payment` 及其他旧 lane worktree 未触碰。
- `.codegraph/`、`web/dist/` 永不提交；各 lane 显式按路径暂存。