# 06 · mail 邮件域：admin/settings 缺口侦察

> 侦察方式：只读静态代码分析（不改代码、不跑构建/测试/install、不 git 操作、不打开网页）。
> 旧仓 `F:\Trae projects\open-ai-canvas`（功能来源，只读）；当前仓 `F:\Trae projects\bashArt-greenfield`。
> 排除：drama / ecommerce / workbench 消费业务包及电商后台配置页。
> 架构判据：`AGENTS.md`（gen2：`capability/<x>/{api,<sub>,store,surface/http,module.go,facade.go}`；跨域只走 api/；migrations 按域前缀）；`docs/build/recon/2026-12-16-page-recon/06-admin.md`（旧 admin 页面总览）。

---

## 0. 结论摘要（先看）

1. **当前仓 `capability/mail` 已建成三条不变式**：出站投递一次并落日志（`delivery`）、收件域名白名单准入 fail-closed（`policy`）、90 天日志保留 lease 清理（`retention`）；SQL 写路径、`email_logs` 迁移、进程内 SMTP 传输（`cmd/server/infra/smtp.go`）、装配与 `mail_sweep` maintenance job 均已落地并有测试证据。
2. **相对旧仓后台，邮件域是“投递底座已闭环、管理面几乎全缺”**：
   - **后台 SMTP 配置读写**：旧仓有 `GET/PATCH /admin/settings/email`（主机/端口/用户名/密码/加密/发件邮箱/发件人名称/注册域名白名单，密码加密存、留空保留、脱敏回显）；当前仓 **缺失**——SMTP 连接配置仅来自环境变量，无 DB 持久化、无后台读写、无加密回显语义。
   - **测试发信**：旧仓有 `POST /admin/settings/email/test`（管理员限流 10 次/10 分钟、渲染验证码样式测试信、结果写投递日志、失败原因脱敏返回）；当前仓 **缺失**。
   - **投递日志查询/告警**：旧仓有 `GET /admin/email-logs`（关键词/用途/状态/时间范围筛选、分页、近 24h 各状态计数、失败告警）；当前仓 **半实现**——日志只写不读，store 无列表/统计方法，无对应 HTTP 面与前端端口接线。
   - **邮件模板管理**：旧仓模板也是代码内 `emailtpl`（验证码/通知/日报三类，Text+HTML），本身无后台 CRUD；当前仓 **连验证码模板的 Text+HTML 渲染都未移植**，identity 只产出纯文本 Subject/Body。
   - **用户邮件订阅**：旧仓有 `GET/PUT /auth/notification-settings`（消费日报订阅 + `user_notification_settings` 表 + 日报调度）；当前仓 **缺失**。
3. **建议路线**：不新建 capability，沿用 `capability/mail` 扩子包（`config`/`surface/http`/读轴 store/`template`）；P0 先补日志读轴 + SMTP 配置读写 + 测试信端点并接前端；P1 补模板渲染层与用户订阅/日报；P2 再议模板后台可编辑（旧仓亦无，列为可选）。

---

## 1. 旧页面功能与行为清单（file:line / 符号证据）

### 1.1 后台「邮件服务」设置面板 `web/src/pages/admin/components/email-settings-panel.tsx`

| 功能/行为 | 证据（file:line / 符号） |
| --- | --- |
| 加载：`getAdminEmailSetting()` → `GET /admin/settings/email`；响应形状 `isEmailSetting` 校验；加载中骨架 / 加载失败重试 | `email-settings-panel.tsx:40-67,195-222`；service `web/src/services/api/wallet.ts:346-347` |
| 保存：`updateAdminEmailSetting(expected)` → `PATCH /admin/settings/email`；保存后用 `emailResponseMatches` 校验服务端回读与提交一致；失败不自动重试、提示重新读取；成功提示「邮件服务配置已保存」 | `email-settings-panel.tsx:146-166,588-593`；service `wallet.ts:350-351` |
| 表单字段（`EmailSetting`，`wallet.ts:205-220`）：`enabled`、`host`、`port`、`username`、`password?`、`encryption`（`starttls`/`tls`/`none` 三选）、`fromEmail`、`fromName`、`fromNameInherited`、`hasPassword`、`registrationAllowedDomains`、`updatedBy`/`createdAt`/`updatedAt` | `wallet.ts:205-220`；面板控件 `email-settings-panel.tsx:354-388,395-418,452-458` |
| 脏状态离开保护：`useBlocker(dirty && !saving)` + `beforeunload` + `modal.confirm("放弃邮件服务调整？")`（放弃并离开 / 继续编辑，焦点回退） | `email-settings-panel.tsx:82-119` |
| 撤销调整 `resetDraft`：回填服务器值、清校验、恢复 `draftEnabled` | `email-settings-panel.tsx:121-129` |
| 刷新 `requestRefresh`：未脏直接重读；有脏先二次确认丢弃草稿 | `email-settings-panel.tsx:131-144` |
| 保存前校验 `validateEmailDraft`：启用态必须填主机/端口/发件邮箱；发件邮箱格式；用户名填了必须有密码；发件人名称禁换行；域名列表格式校验 | `email-settings-panel.tsx:578-586,628-635` |
| 密码语义：密码留空保留服务端已配置值；`hasPassword` 控制占位文案；密码不回显明文 | `email-settings-panel.tsx:386-388,547,573`；`wallet.ts:210,215` |
| 发件人名称继承：留空自动使用当前站点品牌名，之后改站点名同步更新（`fromNameInherited`） | `email-settings-panel.tsx:415-417,550`；`wallet.ts:214` |
| 测试邮件按钮 `TestEmailButton`：Popover 填收件邮箱（默认当前管理员邮箱）；`sendAdminTestEmail(value)` → `POST /admin/settings/email/test`；未保存/未填齐 SMTP 主机·端口·发件邮箱时禁用并给原因；结果分成功/失败提示 | `email-settings-panel.tsx:467-527,248`；service `web/src/services/api/email.ts:36-38` |
| 域名白名单：TextArea 每行一个域名；归一化去重、去 `@`/尾点、小写；留空保存表示不限制；规则只影响新注册 | `email-settings-panel.tsx:425-460,613-622`；面板说明 `:436` |
| 跳转「发送记录」`/admin/email-logs` | `email-settings-panel.tsx:245-247` |

### 1.2 后台「邮件发送记录」页 `web/src/pages/admin/email-logs/email-logs-page.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 列表加载 `listAdminEmailLogs(params)` → `GET /admin/email-logs`；AbortController 竞态取消；空结果回退第一页 | `email-logs-page.tsx:73-92`；service `email.ts:32-34` |
| 筛选条件：`keyword`（收件人/标题/用户 ID）、`purpose`（7 类）、`status`（sent/failed/skipped）、`from`/`to`（RFC3339 时间范围）；分页 `page`/`pageSize`（20/50/100）；筛选态写入 URL query | `email-logs-page.tsx:47-57,164-193,64-71` |
| 近 24h 概览：`last24h` 各状态计数（sent/failed/skipped），点击可按状态过滤；近 24h 有失败时弹告警 Alert（含常见原因提示） | `email-logs-page.tsx:122-148`；DTO `email.ts:30` |
| 表格列：时间、收件人、类型（`emailPurposeLabels`）、结果（`statusMeta`）、原因/失败环节（`stageLabels` + `reason`，成功行显示 `durationMs` 用时）、标题 | `email-logs-page.tsx:94-119,16-30,32-44` |
| 类型标签映射：`registration` 注册验证码、`password_reset` 找回密码、`verification` 身份验证码、`profile_email` 更换邮箱验证码、`email_changed` 邮箱变更通知、`test` 测试邮件、`consumption_report` 消费日报 | `email-logs-page.tsx:16-24` |
| 失败环节标签：`connect`/`connect_tls`/`greeting`/`starttls`/`auth`/`mail_from`/`rcpt_to`/`data`/`write_body`/`finish_data`/`quit` | `email-logs-page.tsx:32-44` |
| 空态两档：有筛选无结果 / 暂无记录；分页条按总数渲染 | `email-logs-page.tsx:199-207` |

### 1.3 用户侧账号订阅 `web/src/pages/settings/profile-pane.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 消费日报订阅卡片 `ConsumptionReportCard`：`getNotificationSettings` → `GET /auth/notification-settings`；`updateNotificationSettings({consumptionReportEnabled})` → `PUT /auth/notification-settings` | `profile-pane.tsx:623-641`；service `email.ts:42-48` |
| 订阅状态回显：`consumptionReportEnabled` / `emailAvailable`（平台启用邮件且已绑邮箱）/ `email`；未绑邮箱或平台未启用邮件时禁用订阅开关；不可用提示 | `profile-pane.tsx:632-668`；DTO `email.ts:40` |

> 旧仓邮件模板在代码内（`internal/emailtpl`），**旧仓本身也没有后台模板 CRUD**；模板可编辑性在新旧两侧均属可选范围。

---

## 2. 旧后端 HTTP 端点 / 服务 / 表（file:line）

### 2.1 HTTP 端点与路由注册

| 方法/路径 | 处理与服务调用 | 证据 |
| --- | --- | --- |
| `GET /admin/email-logs` | `currentUser` 取 actor；分页 `parsePaginationQuery(20)`；query `keyword/purpose/status/from/to` → `EmailLogQuery`；`svc.AdminEmailLogs(actor, query, page, limit)` | `internal/handler/email_routes.go:12-30` |
| `POST /admin/settings/email/test` | body 16KB 上限；`currentUser`；body `{recipient}`；限流 `email-test:<actor.ID>` 10 次/10 分钟；`svc.SendTestEmail(actor, recipient)`；返回 `{sent:true}` | `internal/handler/email_routes.go:31-53`（限流 `:45`） |
| `GET /auth/notification-settings` | `currentUser`；`svc.UserNotificationSettings(actor)` → `{settings}` | `internal/handler/email_routes.go:54-66` |
| `PUT /auth/notification-settings` | body 16KB；body `{consumptionReportEnabled}`（必填）；`svc.UpdateUserNotificationSettings(actor, enabled)` | `internal/handler/email_routes.go:67-87` |
| `GET /admin/settings/email` | `currentUser`；`svc.AdminEmailSetting(user)` → `{setting}` | `internal/handler/finance_email_setting_routes.go:10-22` |
| `PATCH /admin/settings/email` | `currentUser`；body `service.EmailSettingRequest`；`svc.UpdateEmailSetting(user, req)` → `{setting}` | `internal/handler/finance_email_setting_routes.go:23-40` |

路由注册位置：`internal/handler/auth.go:181` `registerEmailRoutes(r, svc)`；`internal/handler/finance.go:13` `registerFinanceEmailSettingRoutes(r, svc)`。

### 2.2 服务 / 领域方法

- **app 桥接**：`internal/app/auth_bridge.go:24,26-27` 类型别名 `EmailSettingRequest`/`EmailLogQuery`/`EmailLogPage`；`:182-191` `AdminEmailSetting`/`UpdateEmailSetting`/`EmailEnabled`；`:286-291` `AdminEmailLogs`/`SendTestEmail`，均委托 `authDomain()`。
- **auth 域配置** `internal/auth/email.go`：
  - `EmailSettingRequest :43-53`；`PublicEmailSetting :55-69`（`FromNameInherited`/`HasPassword`/`UpdatedBy`/`CreatedAt`/`UpdatedAt`，不含密码明文）；`EmailSettingValue :71-81`（含 `Password`）。
  - `AdminEmailSetting :83-92`（`RequireAdmin` → 读配置 → 投影公开形态）。
  - `UpdateEmailSetting :94-134`（`RequireAdmin`；域名白名单未传则沿用当前值 `:102-105`；归一化 `:106-110`；密码留空保留 `:111-113`；校验 `validateEmailSetting :114`；密码 `EncryptSecret` 加密 `:118`；JSON 入库 `system_settings` key=`email` `:122-130`）。
  - `EmailEnabled :136-`（平台邮件开关）。
  - 用途/状态常量 `:449-458`：`registration/password_reset/verification/profile_email/email_changed/test/consumption_report`；`sent/failed/skipped`。
  - 注册默认放行域名 `:31-41`（gmail/163/126/qq/outlook/hotmail/icloud/yahoo/foxmail）。
- **auth 域后台日志/测试** `internal/auth/email_admin.go`：
  - `EmailLogQuery :17`；`EmailLogPage :19-26`（`Logs/Total/Page/PageSize/Last24h map[string]int64`）；合法用途集 `emailLogPurposes :28`。
  - `AdminEmailLogs :30-69`（`RequireAdmin`；purpose/status 白名单校验 `:35`；关键词 ≤160 字 `:38`；`from/to` RFC3339 解析 `:41-53`；分页 1–100 `:54-59`；仓储 `EmailLogs` + `EmailLogStats` `:60-67`）。
  - `SendTestEmail :72-100`（`RequireAdmin`；收件人归一/`mail.ParseAddress` 校验 `:76-82`；缺主机/端口/发件邮箱拦截 `:87-89`；`codeMail` 渲染验证码样式测试信 `:91-92`；`deliverEmail` 投递并写日志 `:96`；失败原因经 `smtpLogError` 脱敏 `:97`）。
  - `CleanupEmailLogs :102-104`（90 天保留；`emailLogRetention :15`）。
- **仓储** `internal/repository/email_logs.go`：
  - `EmailLogFilter :9-15`（`Keyword/Purpose/Status/From/To`）。
  - `AppendEmailLog :17`；`EmailLogs :19-44`（关键词命中 `recipient/subject/user_id` `:23`；purpose/status/时间范围过滤；`created_at DESC, id DESC` 分页 `:42`）。
  - `EmailLogStats :47-60`（窗口内按 `status` 分组计数）；`DeleteEmailLogsBefore :62-65`。
  - 配置/订阅仓储：`repository_channels_settings.go:148` `SaveSystemSetting`；`consumption_report.go:52` `UserNotificationSetting`、`:58` `SaveConsumptionReportSubscription`。
- **模板** `internal/emailtpl/`：`code.go`（`CodeEmail` + `Rendered{Subject,Text,HTML}` `:10-29`）、`layout.go`（HTML 外壳）、`report.go`（`ConsumptionReport` 日报数据 `:11-30`）、`report_charts.go`；`emailtpl_test.go`。
- **消费日报调度** `internal/app/consumption_report.go:18-27`（东八区 23:59、批次 200、锁 TTL 10m、扫描 20s）；订阅读写 `:36-71`（`EmailEnabled` + 已绑邮箱才允许订阅）。

### 2.3 表 / 迁移

> 旧仓使用 GORM AutoMigrate，无独立 SQL 迁移文件；模型在 `internal/database/schema.go:46-47,80` 注册，`migrations_upstream_november.go:46` 自动迁移 `EmailLog`/`UserNotificationSetting`，`:217` 起建 `SystemSetting`。

| 表 | 模型与字段（file:line） | 用途 |
| --- | --- | --- |
| `email_logs` | `model/models_email.go:6-18`：`ID/UserID/Purpose/Recipient/Subject/Status/Stage/Reason/SMTPHost/DurationMS/CreatedAt` | 每次投递结果；不存正文与验证码；失败原因脱敏 |
| `user_notification_settings` | `models_email.go:21-27`：`UserID(主键)/ConsumptionReportEnabled/LastConsumptionReportDate/CreatedAt/UpdatedAt` | 用户邮件订阅；`LastConsumptionReportDate` 条件更新保证每天最多一发 |
| `system_settings` | `model/models_platform.go:21-25`：`Key(主键)/ValueJSON/UpdatedBy/CreatedAt` | key=`email` 存 SMTP 配置 JSON（`auth/email.go:126`） |
| `email_verification_codes`（旧注册/验证码表） | `model/models_identity.go:62` 附近 | 验证码存储（当前仓已由 identity `verification_codes` 取代，见 §3） |

---

## 3. 当前实现状态逐项对照（已实现 / 半实现 / 缺失 + 代码证据）

### 3.1 已实现

| # | 旧仓能力 | 当前仓证据 |
| --- | --- | --- |
| 1 | 出站投递一次并落一条日志 | `backend/capability/mail/delivery/delivery.go:47-74`（发送成功/失败均写日志行；日志写失败不隐藏）；`Module.Deliver` `module.go:68-73`；无配置传输时 fail-closed 不写日志 `module.go:69-71` |
| 2 | 收件域名白名单准入（fail-closed，不限制=空表） | `policy/policy.go:36-59`（域精确/父域后缀匹配；源错误 `ErrUnavailable` 关闭；畸形地址不放行）；`Module.EmailAllowed` `module.go:76-78`；白名单源接 policysettings `KeyEmailDomainWhitelist`（`assembly/slice1.go:376-378`） |
| 3 | 90 天日志保留，lease 下单实例清理 | `retention/retention.go:61-79`（拿不到 lease 报 `Skipped` 不动表；释放后再 purge）；`Module.Sweep` `module.go:81-87`；maintenance job `mail_sweep` `assembly/maintenance.go:373-384` |
| 4 | 投递日志表迁移 | `backend/migrations/00050_mail.sql:4-15`（`email_logs`：`id,user_id,to_address,template,subject,status,error,created_at` + `created_at` 索引） |
| 5 | SQL 仓储写路径 | `store/store.go:63-73`（`LogDelivery`/`PurgeLogs`；SQLite/Postgres 双方言 `:23-26`） |
| 6 | 进程内 SMTP 传输 | `cmd/server/infra/smtp.go`：`SMTPConfig :32-38`、`SMTPMailer :102-136`、`Send :143-217`（拨号超时、STARTTLS、PLAIN AUTH、MAIL FROM/RCPT TO/DATA；主题/地址头注入防护 `:153-159,248-261`）；空块=停用返回 nil，半配置=启动失败 `:53-84,119-125` |
| 7 | 装配与跨域零适配器消费 | `assembly/slice1.go:105-109` `MailDeps.Sender`；`wireMail :361-386`（store/lease/sender/whitelist/now/newID）；编译期对齐 pin `:353-354`；identity 直接持有 `mailModule` `:416` |
| 8 | 注册门禁与白名单配置键 | `policysettings/api/contract.go:89` `KeyEmailDomainWhitelist`、`:93` `KeySMSEmailRegistration`；identity 注册门 `slice1.go:427` |
| 9 | 验证码邮件纯文本渲染 | `identity/verification/internal/logic.go:170-188`（`Subject`/`Message`）；用途闭合集 `:43-46`（`login/change_email/reset_password/verify_email`）；投递调用 `verification/verification.go:167-169`（`Template/Subject/Body` 入 `Delivery`） |
| 10 | 验证码存储（取代旧 `email_verification_codes`） | `migrations/00003_identity.sql:79-96` `verification_codes`（target/purpose/code_hash/expires_at 索引） |

### 3.2 半实现

| # | 能力 | 现状与证据 | 缺口 |
| --- | --- | --- | --- |
| H1 | 域名白名单后台读写 | 可经通用 `GET/PUT /admin/settings` KV 读写（`policysettings/surface/http/handler.go:51-115`；路由挂载 `slice1.go:209-210`）；白名单源已被 mail 读取（`slice1.go:376-378`） | mail 无专属配置面；**前端 email 配置对象挂 `getPolicySetting` 端口但未绑定 `policyKey`**，adapter 只映射 storage 字段（`web/src/app/adapters/admin-capability-ports.ts:28-54,94-115`）；白名单键在前端未接线 |
| H2 | SMTP 连接配置持久化与后台读写 | 仅环境变量 `BASHART_SMTP_HOST/PORT/USERNAME/PASSWORD/FROM`（`infra/smtp.go:19-25`）；`cmd/server/main.go` 读 env 构造 `SMTPMailer` 注入 `MailDeps.Sender` | 无 DB 持久化、无后台读写端点、无密码加密/`hasPassword`/`fromNameInherited`/`fromName`/`encryption` 持久化；配置变更不能在后台完成 |
| H3 | 投递日志读轴 | 日志有写（`store/store.go:63-68`）无读：store 仅 `LogDelivery/PurgeLogs`，无列表/筛选/统计；`api.EmailLog` 字段少于旧表（`api/contract.go:19-28`：`ToAddress/Template/Subject/Status/Error`，无 `purpose/recipient/stage/reason/smtpHost/durationMs`） | 缺查询仓储方法、缺 admin HTTP 面、缺前端列表/统计接线 |
| H4 | 邮件模板渲染 | identity 只产出纯文本 `Message`（`logic.go:185-188`）；旧仓 `emailtpl/code.go:24-29` 同时产出 Text+HTML | 无 HTML 模板层；无通知/日报模板；验证码邮件外观未对齐旧仓 |

### 3.3 缺失

| # | 旧仓能力 | 当前仓现状（证据） |
| --- | --- | --- |
| M1 | 后台 SMTP 配置读写端点 `GET/PATCH /admin/settings/email` | **缺失**。当前仓 `capability/mail` 无 `surface/http` 子包；`slice1.go` 挂载路由仅 audit/settings/identity/canvases/billing/affiliate/payment/assets/healthz（`:202-274`），无 `/admin/settings/email`；policysettings 键族无 SMTP 连接项（`contract.go:87-111`） |
| M2 | 测试发信端点 `POST /admin/settings/email/test`（管理员限流、测试信渲染、日志落库、失败脱敏） | **缺失**。无端点、无限流、无测试信模板；`Module` 仅 `Deliver/EmailAllowed/Sweep`（`module.go:68-87`），无 test 方法 |
| M3 | 投递日志查询端点 `GET /admin/email-logs`（筛选/分页/近 24h 统计/失败告警数据轴） | **缺失**。无 HTTP 面；store 无读方法；`api` 无查询 DTO；前端 `listEmailLogs` 端口回退空页（`features/admin/api/unavailable-ports.ts:38`） |
| M4 | 邮件模板管理（旧仓亦无 CRUD，代码内三类模板） | **缺失**。当前仓无 `emailtpl` 等价物；`html/template` 在 backend 无引用（grep 0 命中）；验证码/通知/日报模板均未移植 |
| M5 | 用户邮件订阅 `GET/PUT /auth/notification-settings` + `user_notification_settings` 表 + 日报调度 | **缺失**。backend 无 notification/consumption_report 引用（grep 0 命中）；migrations 无订阅表；前端 account 通知开关为 disabled 外壳（`features/account/ui/panes/preferences-pane.tsx:68,75`、`profile-pane.tsx:132,139`） |
| M6 | 前端邮件能力包与 API 封装 | **缺失**。`web/src/capabilities/` 现有 affiliate/assets/billing/identity/payment/policysettings（glob 实测），无 mail/email；`web/src/services/api/` 仅 http/canvas/canvas.test，无 email 模块 |

---

## 4. 缺口明细：Go 缺失包与子包（按 gen2 架构建议）

> 归属判断：依 `AGENTS.md:118`，mail 域内自调 SMTP、自写 `email_logs`、自判域名白名单、自做 90 天清理；**不新建 capability**，在 `capability/mail` 内扩子包。

### 4.1 邮件配置面（对应 M1/H2）

- **新增子包 `backend/capability/mail/config`**（或 `settings`）
  - 配置合同：`Enabled/Host/Port/Username/Password/Encryption/FromEmail/FromName/RegistrationAllowedDomains`（对齐旧 `EmailSettingValue`，`auth/email.go:71-81`）；投影公开形态（不含密码、`HasPassword`/`FromNameInherited`/`UpdatedBy`/时间戳）。
  - 校验：主机/端口区间/发件邮箱格式/加密枚举/用户名密码成对/发件人名称禁换行（对齐旧 `validateEmailSetting` 与面板 `validateEmailDraft`）。
  - 密码存储：加密落库（旧仓 `host.EncryptSecret`，`auth/email.go:118`）；读回脱敏；密码留空保留原值。
- **api 合同补方法**（`backend/capability/mail/api/contract.go`）：`GetAdminConfig(ctx) (AdminConfig, error)`、`UpdateAdminConfig(ctx, actorID, req AdminConfigRequest) (AdminConfig, error)`；admin 门禁在 surface 层或经 host 端口完成（参照旧 `RequireAdmin`，`auth/email.go:84,95`）。
- **新增子包 `backend/capability/mail/surface/http`**
  - 路由：`GET /admin/settings/email`、`PATCH /admin/settings/email`、`POST /admin/settings/email/test`、`GET /admin/email-logs`。
  - 复用 `slice1.go` 的 `authorizeAdmin`（参照 `:197-210` audit/settings 接线）；参数校验、body 上限、错误分类（errclass）。
  - 测试信：复用现有 `delivery.Deliver` 落日志（`module.go:68-73`），不另写日志路径；限流参照旧 `email-test:<actor.ID>` 10 次/10 分钟（`email_routes.go:45`）。

### 4.2 日志读轴（对应 M3/H3）

- **`backend/capability/mail/store` 扩读端口**：`ListLogs(ctx, query LogQuery) ([]EmailLog, int64, error)`、`LogStats(ctx, since time.Time) (map[string]int64, error)`；SQL 筛选（关键词命中收件人/标题/用户 ID、purpose、status、时间范围）、`created_at DESC, id DESC` 分页、窗口内按状态分组计数（参照旧 `repository/email_logs.go:19-60`）。
- **`api` 补查询 DTO**：`EmailLogQuery{Keyword,Purpose,Status,From,To}`、`EmailLogPage{Logs,Total,Page,PageSize,Last24h}`（对齐旧 `email_admin.go:17-26`）。
- **表结构补齐**（新迁移，如 `00051_mail.sql`）：`email_logs` 补 `purpose`（或沿用 `template` 语义并约定取值集）、`stage`、`reason`、`smtp_host`、`duration_ms`；当前表列见 `00050_mail.sql:4-13`。**待确认**：`template` 与旧 `purpose` 是否同语义，迁移是 ALTER 还是重建。**2026-12-26 列口径**：与 2026-12-26 列口径一致；`template`/`purpose` 语义、ALTER vs 重建待合同评审。

### 4.3 模板渲染层（对应 M4/H4）

- **新增子包 `backend/capability/mail/template`**（或在 `foundation/mail` 扩展）：验证码 / 通知 / 日报三类模板，Text+HTML 双形态渲染；旧 `internal/emailtpl/{code,layout,report,report_charts}.go` 作参考移植（注意旧模板样式不直接搬，按新设计系统输出）。
- 用途取值集需在 mail api 闭合声明（旧 7 类 `auth/email.go:449-455`；当前 identity 4 类 `logic.go:43-46`，差 `registration/profile_email/email_changed/test/consumption_report`）。

### 4.4 用户订阅与日报（对应 M5，是否本期纳入需裁决）

- **新增子包 `backend/capability/mail/subscription`**：订阅设置读写、`LastConsumptionReportDate` 条件更新（每天最多一发）；依赖 mail 配置开关 + 已绑邮箱校验（参照旧 `consumption_report.go:36-71`）。
- **新迁移表** `user_notification_settings`（字段对齐旧 `models_email.go:21-27`）。
- **日报调度**：复用 maintenance lease 框架（`assembly/maintenance.go` job 结构）；模板走 4.3 子包；日报统计数据来源需对接 billing/task 域合同（**待确认**，旧仓日报内容见 `emailtpl/report.go:11-30`）。

### 4.5 配置持久化落点（待裁决，两条路线）

- **路线 A：复用 policysettings KV 新键族**（如 `mail.smtp`、`mail.registration_allowed_domains`），mail 经现有 whitelist 同款闭包读取；密码需加密落 KV。优点：复用 revision 乐观锁与 admin 面；风险：SMTP 密钥进 KV 的加密口径需定。
- **路线 B：mail 自有配置表**（如 `mail_config`），独立迁移与 store。优点：配置内聚；风险：与 policysettings 已有白名单键形成双真源，需明确谁是唯一写入口。**2026-12-26 列口径**：KV vs 独立配置表仍属未决业务项，勿记为已裁定走 KV；立项后结构化列 / 表按 §11.3 边界评审。
- **注意**：当前白名单已在 policysettings（`contract.go:89`），无论选哪条路线，避免 SMTP 配置与白名单拆成两个真源。

### 4.6 缺失端口 / 装配清单

- `slice1.go` 未挂 mail HTTP 路由（当前仅 `out.Mail = mailModule` 供 maintenance 与 identity 注入，`:212-216`）。
- `wireMail` 未注入 config store / 订阅 store（`:361-386`）。
- 无 admin 配置读写方法暴露给 surface；无日志查询/统计方法暴露给 surface。
- 迁移缺口：邮件配置表（路线 B）、`email_logs` 补列、`user_notification_settings` 表。

---

## 5. 前端缺失实现与后端接线缺失

### 5.1 前端缺失实现

| # | 缺口 | 建议落点与现状证据 |
| --- | --- | --- |
| F1 | 邮件能力包 `web/src/capabilities/mail/`（ports/contracts/adapter/test，结构对齐 `capabilities/policysettings/`） | 当前 `web/src/capabilities/` 无 mail（glob 实测）；需提供：`getAdminEmailConfig()` / `saveAdminEmailConfig(draft, expectedRevision)`、`sendAdminTestEmail(recipient)`、`listEmailLogs(query)` → `{rows,total,page}` + `last24h` 统计 |
| F2 | API 封装 `web/src/services/api/email.ts` | 当前 `services/api/` 无 email 模块（glob 实测）；端点封装对照旧 `services/api/email.ts:32-48`（logs/test/notification-settings）与 `wallet.ts:346-351`（settings GET/PATCH） |
| F3 | admin 端口补邮件方法 | `features/admin/model/ports.ts` 已有 `listEmailLogs :49`、`getPolicySetting/savePolicySetting :85-90`；需补 mail 配置读写/测试信端口（或复用 policy 端口并补 `policyKey` 绑定） |
| F4 | admin adapter 邮件映射 | `web/src/app/adapters/admin-capability-ports.ts:28-54` 现有 `settingToRow/rowToSettingValue` 只映射 storage 三字段；需为 mail 配置补 row↔config DTO 映射；`listEmailLogs` 接真实能力包（当前 `:94-115` 仅接 storage/affiliate/assets） |
| F5 | 配置表单字段与动作补齐 | `features/admin/model/configs/registry.ts:100-106` `EMAIL_FIELDS` 仅 `smtpHost/smtpPort/sender/smtpUser/smtpPassword`，缺 `enabled/encryption/fromEmail/fromName/registrationAllowedDomains`；email 配置对象 `:571-585` 的 `save`/`test` 动作均 `disabled: true`；email-logs 列表 `:219-229` 列为 `COL_USER/COL_KIND/COL_STATUS/COL_TIME`，需补原因/环节/标题/用时列 |
| F6 | 消息文案 | `features/admin/messages/zh-CN.ts` / `en-US.ts` 补邮件配置、测试信、记录页、筛选与空态文案（旧仓文案见 §1.1/1.2 面板） |
| F7 | account 订阅开关接线 | `features/account/ui/panes/preferences-pane.tsx:68,75` 与 `profile-pane.tsx:132,139` 现有 disabled Switch；需接 subscription 端口展示消费日报订阅状态与可写开关；当前 `AccountPorts` 无邮件方法（参照 `features/account/model/ports.ts`） |

### 5.2 后端接线缺失

| # | 缺口 | 证据 |
| --- | --- | --- |
| B1 | mail HTTP 面未挂载 | `assembly/slice1.go:202-274` 路由表无 `/admin/settings/email`、`/admin/settings/email/test`、`/admin/email-logs`；`capability/mail` 无 `surface/http` 子包（目录 glob 实测） |
| B2 | 配置读写合同未暴露 | `Module` 方法仅 `Deliver/EmailAllowed/Sweep`（`module.go:68-87`）；无 admin config 读写、无测试信、无日志查询/统计方法 |
| B3 | 前端端口 ↔ 后端合同未对齐 | 前端 `listEmailLogs` 回退空页（`unavailable-ports.ts:38`）；`getPolicySetting/savePolicySetting` 回退不可写（`:63-64`）；后端无对应查询/配置端点可供接线 |
| B4 | 白名单前端未绑定键 | 前端 email 配置对象未绑 `email_domain_whitelist`（`registry.ts:571-585` 无 `policyKey`）；后端该键已存在并被 mail 读取（`slice1.go:376-378`） |
| B5 | 订阅/日报后端合同缺失 | 无 subscription 端口、无日报 job、无订阅表；前端 account 开关无后端可接（§3.3 M5） |

---

## 6. 优先级 / 施工顺序与复用现有能力判断

### 6.1 建议顺序

**P0 — 后台可观测与配置闭环（先打通）**

1. **日志读轴**：mail api/store 补 `ListLogs/LogStats` + 查询 DTO；迁移补列；`surface/http` 挂 `GET /admin/email-logs`（admin 门禁 + 筛选/分页/24h 统计）。
2. **SMTP 配置读写**：裁决 KV 键族 vs 配置表（§4.5）；落地 config 子包与 `GET/PATCH /admin/settings/email`；密码加密、留空保留、脱敏回显、更新人/时间。
3. **测试信端点**：`POST /admin/settings/email/test` + 管理员限流；复用 `delivery.Deliver` 落日志；失败原因脱敏返回。
4. **前端接线**：`capabilities/mail` + admin adapter 落地；registry email 表单字段/动作/列补齐；消息文案；记录页筛选/统计/告警 UI。

**P1 — 模板与用户订阅（体验对齐）**

5. **模板渲染层**：先验证码 Text+HTML，再通知/日报；移植旧 `emailtpl` 结构，样式按新设计系统输出。
6. **用户订阅读写 + 日报 job**：subscription 子包 + 订阅表 + maintenance 调度；是否本期纳入消费日报需产品裁决（旧仓有，当前仓无业务侧对接）。

**P2 — 可选增强**

7. 近 24h 失败告警前端（复用旧仓 Alert 交互，`email-logs-page.tsx:148`）；模板后台可编辑（旧仓亦无，列为可选，不阻塞 P0/P1）。

### 6.2 复用现有能力判断

- **保留复用**：delivery / policy / retention 三不变式；`SMTPMailer` 传输；`mail_sweep` lease 清理；policysettings KV + revision 乐观锁；admin 授权器；maintenance job 框架；admin 端口与不可用回退外壳（`unavailable-ports.ts`）。
- **不要重复造**：白名单源已在 policysettings；日志表归 mail；不要把 SMTP 配置写入 appearance / user store 形成第二份真源（旧仓外观/特征已有第二真源债务，见 `06-admin.md` §7.2）。
- **待确认事项**：
  - 邮件配置持久化落点（KV 键族 vs 独立配置表）；
  - `email_logs.template` 与旧 `purpose` 是否同语义，迁移 ALTER 还是重建；
  - 消费日报订阅与日报调度是否本期纳入；
  - HTML 模板是否需要后台可编辑（旧仓无此能力）。**2026-12-26 列口径**：模板可编辑仍属未决业务项，勿记为已裁定；立项后结构化列 / 表按 §11.3 边界评审。

### 6.3 证据边界说明

- 本报告结论均来自当前仓/旧仓静态代码阅读；未跑构建、测试或联调。
- 旧仓无独立 SQL 迁移（GORM AutoMigrate），表结构以 `model` 定义为准；当前仓迁移以 `backend/migrations/` SQL 文件为准。
- 旧仓邮件模板为代码内实现，两侧均无模板后台 CRUD；报告不把“模板可编辑”列为既有能力。
