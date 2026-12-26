# 05 · 用户 / 身份 / 访问控制（identity & access）缺口侦察

> 侦察日期：2026-12-19
> 旧仓（只读参考）：`F:\Trae projects\open-ai-canvas`；当前仓：`F:\Trae projects\bashArt-greenfield`
> 范围：后台用户管理（列表 / 新建 / 编辑 / 停用 / 批量停用 / 详情抽屉）、用户分组、登录日志、访问设置（注册开关 / 邮箱与验证码要求 / Linux.do OAuth 凭据与端点 / 服务协议 / 登录打开方式）、用户侧账号资料（头像 / 改密 / 改邮箱 / 第三方重绑定 / 通知偏好）。
> 排除：drama / ecommerce / workbench 消费业务包与电商后台配置页，不纳入缺口结论。旧用户详情抽屉内的「积分调账」归 billing 域、「存储空间」归 assets 域，本报告仅交叉引用，不展开缺口。
> 方法：只读静态侦察，未跑构建 / 测试 / install，未做 git 操作，未打开浏览器；结论以代码 + 路由 / 测试证据为准，宣传文档不计。

---

## 1. 旧页面功能与行为清单（旧仓前端）

### 1.1 用户管理（`pages/admin/users/**`）

- 列表面板 `web/src/pages/admin/users/users-panel.tsx`
  - 筛选：关键词 `keyword`（L76 防抖 `debouncedFilter`）、角色 `role`（L77/L187-189）、状态 `status`（L78/L194-196，active/disabled）、分组 `group`（L79/L201-203）；筛选状态与分页写入 URL query（`useTableUrlState` L13/L29/L139）。
  - 分页：`page` / `pageSize`（L80-81）；空页回退首页（L88）。
  - 批量停用：勾选 `selectedUserIds`（L41/L141），`bulkDisableAdminUsers`（L151），回显 `disabledCount`（L154）。
  - 动作入口：新建 `AdminUserCreateModal`、编辑 `AdminUserEditModal`（L16）；调账 `UserCreditAdjustModal`（L17，billing 域交叉引用）；详情抽屉 `AdminUserDetailDrawer`（L14）；列可见性设置 `users-columns.tsx` + 本地存储键 `admin-users-visible-columns-v2`（L23）。
- 表单弹窗 `web/src/pages/admin/users/users-modals.tsx`
  - `AdminUserEditModal`（L15）；`AdminUserCreateModal`（L146）。
  - 表单字段：用户名（仅新建，L217）、显示名 `displayName`（L98/L220）、邮箱 `email`（L101/L223）、密码（编辑为重置密码 L104-105，新建为初始密码 L226）、角色 `role`（L107/L229）、状态 `status`（L116/L237）、分组 `userGroup`（L125-126/L245-246）、推广人标记 `isPromoter`（L128，仅编辑）。
  - 编辑自身角色 / 状态有守卫提示（L107/L116 注释）。
- 详情抽屉 `web/src/pages/admin/components/admin-user-detail-drawer.tsx`
  - 子页签：概览、存储、积分账本、任务、审计事件（组件 L9-10 引入 `AdminUserStoragePanel`；数据 L16-18：ledger/tasks/events）。
  - 各子页签独立分页（`ledgerPage` L20、`taskPage` L22、`auditPage` L24）；抽屉内 prev/next 翻人（组件签名 L13：`previousUserId` / `nextUserId` / `onNavigate`）。
  - 概览字段来自 `getAdminUserDetail`（L35）：用户名 / 邮箱 / 角色 / 状态 / 可用积分 / 充值 / 签到 / 冻结 / 注册时间 / 最后登录（旧 `AdminUserDetail` 结构见 §2.2）。
- 存储面板 `web/src/pages/admin/components/admin-user-storage-panel.tsx`（assets 域交叉引用，含配额占用与扩容赠送 / 撤销）。
- 调账弹窗 `web/src/pages/admin/users/user-credit-adjust-modal.tsx`（billing 域交叉引用，两步核对调账）。

### 1.2 用户分组（`pages/admin/user-groups/**`）

- 页面 `web/src/pages/admin/user-groups/user-groups-page.tsx`
  - 列表加载 `listAdminUserGroups`（L28）；分组参考渠道名映射（L42）。
  - 列：分组名 + 徽章（L6）、分组倍率 `ratioBasisPoints`（L86-90，`formatRatioBasisPoints`）、可用渠道 `channelIds`（L105-117，超 2 个折叠为「等 N 个」）、模型倍率覆盖项数 `modelOverrides`（L129-130）、用户数 `userCount`（L134）、排序 `sortOrder`（L215）。
  - 删除守卫：默认分组 `isDefault` 或已有用户 `userCount > 0` 时禁用（L157）。
- 编辑器 `web/src/pages/admin/user-groups/user-group-editor.tsx`
  - 字段：编码 `code`（L105）、名称 `name`（L112）、说明 `description`（L116）、徽章样式 `badgeStyle`（L120-121）、徽章文字 `badgeLabel`（L123）、倍率 `ratio`（L136，0.0001–100）、`pointsPerUsd`（L139）、`pointsPerCny`（L142）、全渠道 `allChannels`（L148）、渠道勾选（L151）。
- 表单模型 `web/src/pages/admin/user-groups/user-group-form.ts`（分组请求形状）。

### 1.3 登录日志（`pages/admin/login-logs/**`）

- 页面 `web/src/pages/admin/login-logs/login-logs-page.tsx`
  - 筛选：关键词 `keyword`（L20）、事件 `event`（L21）、登录方式 `method`（L22）、结果 `result`（L23）、IP `ip`（L24，防抖 L32）、时间区间 `from` / `to`（L25-26）；分页 `page` / `pageSize`（L27-30，可选 20/50/100）。
  - 列：时间、用户账号、事件、登录方式、结果、IP、浏览器 / 系统、失败原因（数据 L57；展示列 L75 起；标签映射 `login-log-display.ts` L14）。
  - 详情抽屉 `LoginLogDetailDrawer`（L15）；空态两档区分（`AdminTableEmpty` L13）。
- 详情 `login-log-detail-drawer.tsx`；展示映射 `login-log-display.ts`。

### 1.4 访问设置面板（`pages/admin/components/access-settings-panel.tsx`）

- 注册开关：`registration.enabled`（读取 L71；切换 `toggleRegistration` L210-215；提交仅带 `enabled` L169）。
- 注册必须邮箱：`emailRequired`；注册必须验证码：`emailVerificationRequired`（`changeEmailPolicy` L231-238；请求体字段 L235）。
- Linux.do 开关：`linuxdo.enabled`（草稿 `draftLinuxDOEnabled` L53/L106）。
- Linux.do 凭据：`clientAuthMethod`、`clientId`、`clientSecret`（表单值；保存 `saveLinuxDO` L264-269）。
- Linux.do 端点：`authorizationUrl`、`tokenUrl`、`userInfoUrl`、`redirectUrl`、`scopes`。
- Linux.do 字段映射：`subjectField`、`usernameField`、`displayNameField`、`emailField`、`avatarField`（服务端 DTO 字段见 §2.5）。
- 服务协议：标题 `agreementTitle`、正文 `agreementContent`（L54-55；读取回填 L75-76；协议段落计数 L114；保存 L170-171）。
- 登录打开方式：`loginMode`（`modal` 弹窗 / `page` 独立页面；`changeLoginMode` L247-256；请求仅带 `enabled` + `loginMode` L251，协议正文由服务端保留）。
- 未保存离开拦截：路由 `useBlocker`（L110）+ `beforeunload`（L118-122）；脏态判定 `unsaved`（L109）。
- 数据来源：`getAdminLinuxDOSetting` / `getAdminRegistrationSetting` / `updateAdminLinuxDOSetting` / `updateAdminRegistrationSetting`（L9，来自 `services/api/wallet.ts`，非 auth.ts）。

### 1.5 用户侧账号资料（`pages/settings/profile-pane.tsx`）

- 头像：上传 + 裁剪 `ImageCropDialog`（L11）+ 预设 `DEFAULT_USER_AVATARS`（L15）；上传 `uploadProfileAvatar`、重置 `resetProfileAvatar`、选预设 `selectDefaultProfileAvatar`（L20）。
- 改密码：`changeProfilePassword`（L20；表单 `PasswordFields` L28）。
- 改邮箱：先取邮箱验证码 ticket `requestProfileEmailCode`，再 `changeProfileEmail`（L20；表单 `EmailFields` L29；ticket 态 L58）；当前密码 / 会话重认证判定 `reauthReady`（L63）。
- Linux.do 重绑定：`profileLinuxDOReauthURL`（L29）；重认证结果回写 `?reauth=`（L61-62/L346-347）。
- 通知 / 消费报告开关：`getNotificationSettings` / `updateNotificationSettings`（L22，来自 `services/api/email.ts`）；消费报告开关 `consumptionReportEnabled`（L632/L637）；通知完成 `notifyOnGenerationDone`、提示音 `playNotificationSound`（展示见旧页 L655-663）。

### 1.6 旧前端 services/api 端点清单（侦察面四个文件）

> 实际分布：身份 / 管理用户端点在 `auth.ts`；用户分组在 `user-groups.ts`；登录日志在 `login-logs.ts`；账号资料在 `profile.ts`；Linux.do / 注册协议设置在 `wallet.ts`。

- `web/src/services/api/auth.ts`
  - 公开：`GET /auth/settings`（L460）；`GET /auth/linuxdo/start`（L466）；`GET /auth/oidc/start`（L472）；`GET /auth/session`（L480）；`POST /auth/login`（L529）；`POST /auth/email-code`（L536）；`POST /auth/password-reset-code`（L540）；`POST /auth/password-reset`（L544）；`POST /auth/register`（L548）；`POST /auth/logout`（L554）。
  - 管理：`GET /admin/users`（L562）；`POST /admin/users`（L566）；`GET /admin/references`（L570）；`GET /admin/users/:id/detail`（L574）；`GET /admin/users/:id/ledger`（L578）；`GET /admin/users/:id/tasks`（L582）；`GET /admin/users/:id/audit-events`（L586）；`PATCH /admin/users/:id`（L590）；`DELETE /admin/users/:id`（L594）；`POST /admin/users/bulk-disable`（L598）。
- `web/src/services/api/user-groups.ts`：`GET /admin/user-groups`（L64）；`POST /admin/user-groups`（L68）；`PATCH /admin/user-groups/:id`（L72）；`DELETE /admin/user-groups/:id`（L76）。
- `web/src/services/api/login-logs.ts`：`GET /admin/login-logs`（L34）；`GET /admin/login-logs/:id`（L38）。
- `web/src/services/api/profile.ts`：`GET /auth/profile`（L15）；`PUT /auth/profile/avatar`（L20）；`DELETE /auth/profile/avatar`（L23）；`POST /auth/profile/avatar/default`（L24）；`POST /auth/profile/password`（L25）；`POST /auth/profile/email-code`（L26）；`POST /auth/profile/email`（L27）；`GET /auth/profile/linuxdo/start`（L29）。
- `web/src/services/api/wallet.ts`（访问设置）：`GET /admin/settings/linuxdo`（L330）；`PATCH /admin/settings/linuxdo`（L334）；`GET /admin/settings/registration`（L338）；`PATCH /admin/settings/registration`（L343）。

---

## 2. 旧后端 HTTP 端点 / 服务 / 表

### 2.1 路由注册位置（旧仓 `backend/internal/handler/`）

- 公开面注册：`handler/auth.go:21` `RegisterAuthRoutes(r, svc)`
  - `GET /auth/settings`（L25）；`POST /auth/login`（L34，经 `rejectedLoginAudit` 包裹 L34）；`GET /auth/linuxdo/start`（L63）；`GET /auth/linuxdo/callback`（L75）；`POST /auth/logout`（L77）；`GET /auth/session`（L85）；`RegisterOAuthCallbackRoutes`（L138）：`GET /oauth/linuxdo/callback`（L139）。
  - 注册 / 找回：`registerAuthRegistrationRoutes`（`auth_registration.go:11`）：`POST /auth/register`（L12）；`POST /auth/email-code`（L32）；`POST /auth/password-reset-code`（L54）；`POST /auth/password-reset`（L76）。
  - 账号资料：`registerAuthProfileRoutes`（`auth_profile.go:12`），组前缀 `/auth/profile`（L13）：`GET ""`（L29）；`PUT /avatar`（L37）；`DELETE /avatar`（L58）；`GET /avatar/:userId`（L69）；`POST /avatar/default`（L79）；`POST /password`（L98）；`POST /email-code`（L115）；`POST /email`（L136）；`GET /linuxdo/start`（L154）。
- 管理面注册：`handler/auth.go:172` `RegisterAdminRoutes(r, svc)`
  - `registerAdminUserRoutes`（L175）；`registerAdminUserGroupRoutes`（L176）；`registerAdminLoginLogRoutes`（L180）；其余渠道 / 设置 / 邮件 / API 日志路由见 L177-181（跨域，不在本报告展开）。
- 访问设置注册：`handler/finance.go:11` `RegisterFinanceRoutes` → `registerFinanceIdentitySettingRoutes`（`finance_identity_setting_routes.go:9`）。该组不在 `RegisterAdminRoutes` 内，而挂在 finance 路由组。

### 2.2 管理面端点 → handler → service 方法 → 归属文件

| 端点 | handler（file:line） | service 方法 | service 归属（file:line） |
| --- | --- | --- | --- |
| `GET /admin/users` | `admin_user_routes.go:16`（查询 L27） | `svc.AdminUsers(actor, AdminListQuery)` | `app/admin_users.go:27` |
| `POST /admin/users` | `admin_user_routes.go:34`（绑参 L41） | `svc.CreateAdminUser(actor, CreateAdminUserRequest)` | `app/admin_users.go:107` |
| `GET /admin/references` | `admin_user_routes.go:53` | `svc.AdminReferences(actor)` | `app/admin_users.go:61` |
| `POST /admin/users/bulk-disable` | `admin_user_routes.go:66`（绑参 L73） | `svc.BulkDisableUsers(actor, BulkDisableUsersRequest)` | `app/admin_users.go:313` |
| `GET /admin/users/:id/detail` | `admin_user_routes.go:85` | `svc.AdminUserDetail(actor, id)` | `app/admin_audit.go:64` |
| `GET /admin/users/:id/ledger` | `admin_user_routes.go:98`（查询 L109） | `svc.AdminUserLedger(actor, id, type, page, limit)` | `app/admin_audit.go:107`（返回 `WalletSummary`，billing 域交叉引用） |
| `GET /admin/users/:id/tasks` | `admin_user_routes.go:116`（查询 L127） | `svc.AdminUserTasks(actor, id, page, limit)` | `app/admin_audit.go:131` |
| `GET /admin/users/:id/audit-events` | `admin_user_routes.go:134`（查询 L145） | `svc.AdminUserAuditEvents(actor, id, page, limit)` | `app/admin_audit.go:143` |
| `PATCH /admin/users/:id` | `admin_user_routes.go:152`（绑参 L158） | `svc.UpdateUser(actor, id, UpdateUserRequest)` | `app/admin_users.go:184` |
| `DELETE /admin/users/:id` | `admin_user_routes.go:170` | `svc.DeleteUser(actor, id)` | `app/admin_users.go:278` |
| `GET /admin/user-groups` | `admin_user_group_routes.go:14` | `svc.AdminUserGroups(actor)` | `app/user_groups.go:415` |
| `POST /admin/user-groups` | `admin_user_group_routes.go:27`（绑参 L33） | `svc.CreateUserGroup(actor, UserGroupRequest)` | `app/user_groups.go:454` |
| `PATCH /admin/user-groups/:id` | `admin_user_group_routes.go:45`（绑参 L51） | `svc.UpdateUserGroup(actor, id, UserGroupRequest)` | `app/user_groups.go:482` |
| `DELETE /admin/user-groups/:id` | `admin_user_group_routes.go:63` | `svc.DeleteUserGroup(actor, id)` | `app/user_groups.go:510` |
| `GET /admin/login-logs` | `admin_login_log_routes.go:28`（RequireAdmin L34；查询 L43） | `svc.AdminLoginLogs(actor, LoginLogQuery, page, limit)` | `app/admin_login_logs.go:23` |
| `GET /admin/login-logs/:id` | `admin_login_log_routes.go:51` | `svc.AdminLoginLog(actor, id)` | `app/admin_login_logs.go:74` |
| `GET /admin/settings/linuxdo` | `finance_identity_setting_routes.go:10` | `svc.AdminLinuxDOSetting(actor)` | `auth/linuxdo.go:88`（`app/auth_bridge.go:202` 桥接） |
| `PATCH /admin/settings/linuxdo` | `finance_identity_setting_routes.go:23`（绑参 L29） | `svc.UpdateLinuxDOSetting(actor, LinuxDOSettingRequest)` | `auth/linuxdo.go:99`（`app/auth_bridge.go:206` 桥接） |
| `GET /admin/settings/registration` | `finance_identity_setting_routes.go:41` | `svc.AdminRegistrationSetting(actor)` | `auth/registration.go:68`（`app/auth_bridge.go:162` 桥接） |
| `PATCH /admin/settings/registration` | `finance_identity_setting_routes.go:54`（绑参 L60） | `svc.UpdateRegistrationSetting(actor, RegistrationSettingRequest)` | `auth/registration.go:79`（`app/auth_bridge.go:166` 桥接） |

- 管理员判定：`svc.RequireAdmin(user)`（`app/admin_users.go:17`：`Role != "admin"` → Forbidden）；部分路由在 handler 内先 `currentUser` 再调 `RequireAdmin`（如 `admin_login_log_routes.go:34`）。
- 登录拒绝落审计：`rejectedLoginAudit`（`admin_login_log_routes.go:15`）→ `svc.RecordRejectedLogin(method, LoginContext, status)`（L21）；登录成功 / 注册 / 登出 / OAuth / 验证码登录在 `auth/auth.go:329,468`、`auth/linuxdo.go:344`、`auth/verification.go:318` 经 `loginLogUser` 写 `LoginLog`。

### 2.3 公开 / 用户侧端点 → service 归属（身份主链）

| 端点 | handler | service 方法 / 归属 |
| --- | --- | --- |
| `POST /auth/login` | `auth.go:34` | `svc.Login(req)`（rate-limit L42-52；`LoginContext` L53） |
| `POST /auth/register` | `auth_registration.go:12` | 注册服务（`auth/registration.go` 同包） |
| `POST /auth/email-code` | `auth_registration.go:32` | 匿名验证码下发 |
| `POST /auth/password-reset-code` | `auth_registration.go:54` | 找回密码验证码 |
| `POST /auth/password-reset` | `auth_registration.go:76` | 凭验证码重置 |
| `POST /auth/logout` | `auth.go:77` | `svc.Logout(sessionCookie, LoginContext)` |
| `GET /auth/session` | `auth.go:85` | `currentUser` 解析会话 |
| `GET /auth/settings` | `auth.go:25` | `svc.PublicAuthSettings()`（`auth/auth.go:89`） |
| `GET /auth/linuxdo/start` / callback | `auth.go:63/75/139` | `svc.BeginLinuxDOLogin(next, acceptedTerms)`；`linuxDOCallbackHandler` |
| `GET /auth/profile` 及子路由 | `auth_profile.go:29/37/58/69/79/98/115/136/154` | 账号资料读写服务（`auth/` 包） |

### 2.4 表清单（旧仓 `internal/model/`，无 `TableName` 覆写，走 GORM 默认复数蛇形表名）

| model 类型 | 表名（GORM 默认） | 定义位置 | 关键字段 |
| --- | --- | --- | --- |
| `User` | `users` | `models_identity.go:5` | ID/Username/Email/Phone/EmailVerifiedAt/PhoneVerifiedAt/DisplayName/AvatarMode/AvatarPreset/AvatarVersion/Role/Status/IsPromoter/UserGroup/PasswordHash/LastLoginAt/CreatedAt/UpdatedAt（L6-24） |
| `AuthSession` | `auth_sessions` | `models_identity.go:27` | ID/UserID/TokenHash/ReauthenticatedAt/ExpiresAt/CreatedAt/UpdatedAt |
| `UserIdentity` | `user_identities` | `models_identity.go:37` | ID/UserID/Provider/Subject/ProviderUsername/AvatarURL/CreatedAt/UpdatedAt；(provider, subject) 唯一索引 L40-41 |
| `OAuthState` | `oauth_states` | `models_identity.go:48` | ID/Provider/StateHash/CodeVerifier/ReauthUserID/ReauthSessionID/NextPath/AcceptedTerms/ExpiresAt/UsedAt/CreatedAt |
| `EmailVerificationCode` | `email_verification_codes` | `models_identity.go:62` | ID/Email/CodeHash/Purpose/Attempts/ExpiresAt/UsedAt/CreatedAt |
| `LoginLog` | `login_logs` | `models_login_log.go:6` | ID/UserID/Username/DisplayName/Account/Event/Method/Source/Result/IP/UserAgent/SessionRef/Reason/Message/CreatedAt（L7-21） |
| `UserGroup` | `user_groups` | `models_user_group.go:26` | ID/Code/Name/Description/BadgeLabel/BadgeStyle/SortOrder/RatioBasisPoints/PointsPerUSD/PointsPerCNY/AllChannels/ModelOverridesJSON/CreatedAt/UpdatedAt（L27-40） |
| `UserGroupChannel` | `user_group_channels` | `models_user_group.go:44` | GroupID/ChannelID/CreatedAt（复合主键） |
| `UserGroupModelOverride` | 内嵌 JSON（`ModelOverridesJSON` 文本，非独立表） | `models_user_group.go:52` | ModelKey/RatioBasisPoints/PointsPerUSD/PointsPerCNY |
| `AdminAuditEvent` | `admin_audit_events` | `models.go:30` | ID/ActorUserID/Action/TargetType/TargetID/Summary/MetadataJSON/CreatedAt（L31-38） |
| `SystemSetting` | `system_settings` | `models_platform.go:21` | Key/ValueJSON/UpdatedBy/CreatedAt/UpdatedAt；注册与 Linux.do 设置均以 KV 存于此表（`registration.go:128`、`linuxdo.go:65-80`） |

> 旧仓表由 GORM `AutoMigrate` 建表（`database/schema.go:42`、`database/migrations.go:183`），无独立 SQL 迁移文件；本表名按 GORM 默认规则推断，标注「推断」。

### 2.5 访问设置 DTO（旧仓）

- `RegistrationSettingRequest`（`auth/registration.go:26`）：`Enabled`、`AgreementTitle *string`、`AgreementContent *string`、`LoginMode *string`、`EmailRequired *bool`、`EmailVerificationRequired *bool`（指针区分「未提交」与「明确修改」，L24-33）。
- `PublicRegistrationSetting`（`registration.go:36`）：Enabled/AgreementTitle/AgreementContent/LoginMode/EmailRequired/EmailVerificationRequired/UpdatedBy/CreatedAt/UpdatedAt（L37-46）；`LoginMode` 常量 `modal` / `page`（L20-21）。
- `LinuxDOSettingRequest`（`auth/linuxdo.go:28`）：Enabled/ClientID/ClientSecret/AuthorizationURL/TokenURL/UserInfoURL/RedirectURL/Scopes/ClientAuthMethod/SubjectField/UsernameField/DisplayNameField/EmailField/AvatarField（L29-42）。
- `PublicLinuxDOSetting`（`linuxdo.go:45`）：除密钥外同上，`HasClientSecret` 替代明文 `ClientSecret`（L46-59）。
- 公开登录配置 `PublicAuthSettings`（`auth/auth.go:56`）：VerificationPolicy/SMSBindingAvailable/EmailBindingAvailable/FirstUser/RegistrationEnabled/LinuxDOEnabled/OIDCEnabled/EmailEnabled/EmailCodeRequired/EmailRequired/EmailVerificationRequired/AgreementTitle/AgreementContent/LoginMode（L57-72）。

---

## 3. 当前实现状态逐项对照（当前仓证据）

> 状态口径：**已实现** = 代码 + 路由 / 测试证据齐备；**半实现** = 合同 / 数据层 / 部分接线存在，但端点、前端接线或字段不全；**缺失** = 当前仓无对应实现。证据路径均为当前仓 `F:\Trae projects\bashArt-greenfield` 下相对路径。

### 3.1 自助账号工作流（注册 / 登录 / 登出 / 验证码 / 找回密码）—— **已实现（后端 + 前端主链）**

- 后端合同：`backend/capability/identity/api/contract.go` `Authenticator`（L94）：`Register`（L101）、`RegisterVerified`（L107）、`RegisterVerifiedWithReferral`（L111）、`Login`（L113）、`RequestCode`（L115）、`RequestAccountCode`（L121）、`LoginWithCode`（L123）、`ChangePassword`（L126）、`ChangeEmail`（L131）、`VerifyEmail`（L134）、`ResetPassword`（L139）、`BeginOAuth`（L141）、`CompleteOAuth`（L144）、`PublicAuthUser`（L146）、`Profile`（L148）、`UpdateAvatar`（L151）、`Logout`（L153）。
- 后端路由：`backend/capability/identity/surface/http/handler.go` `ServeHTTP`（L94）：`/identity/settings` GET（L96）、`/identity/register` POST（L98）、`/identity/login` POST（L100）、`/identity/logout` POST（L102）、`/identity/password` POST（L104）、`/identity/email` POST（L106）、`/identity/email/verify` POST（L108）、`/identity/reset` POST（L110）、`/identity/codes` POST（L112）、`/identity/codes/login` POST（L114）、`/identity/profile` GET（L116）、`/identity/avatar` GET/POST（L118-123）、`/identity/oauth/begin` POST（L127）、`/identity/oauth/complete` POST（L129）。**无任何 `/admin/*` 路由**。
- 后端表：`backend/migrations/00003_identity.sql`：`users`（L7）、`auth_sessions`（L34）、`user_identities`（L47）、`oauth_states`（L62）、`verification_codes`（L79）；`00009_identity.sql` 补 `nonce` 列。
- 装配：`backend/assembly/slice1.go:219` `wireIdentity(...)`；`out.Routes.Handle("/identity/", identityHandler)`（L224）；注册开关门 `RegistrationGate` 读 `sms_email_registration`（L426-432）。
- 前端：`web/src/capabilities/identity/adapter.ts`：`register` L239、`login` L240、`logout` L241、`loginWithCode` L253、`requestCode` L254、`changePassword` L255、`changeEmail` L256、`verifyEmail` L257、`resetPassword` L258、`getProfile` L259、`getAvatar` L260、`updateAvatar` L263、`begin` L287、`complete` L288、`getPublicSettings` L289。
- 前端接线：`web/src/app/adapters/identity-auth-ports.ts`：`loadSettings`（L109-128）、`login`（L130-147）、`register`（L149-164）、`startVerification`（L166-180）、`requestRecovery`（L182-194）、`resetPassword`（L196-212）；`loadSharedCanvas` 仍走 fallback（L221，依赖画布分享合同，FE713-03）。

### 3.2 主体解析 / 目标授权 / Worker 与 Control Grant —— **已实现**

- 合同：`backend/capability/identity/api/contract.go` `PrincipalIssuer`（L30：`ResolveSession` L33、`TaskPrincipal` L35）；`TargetAuthorizer`（L51：`Authorize` L52、`IssueControlGrant` L60、`VerifyControlGrant` L71、`RevokeControlGrant` L79）；`WorkerGrantManager`（L85：`IssueRunLease`/`VerifyRunLease`/`IssueTaskGrant`/`VerifyTaskGrant` L85-88）。
- 子包：`backend/capability/identity/` 下 `principal/`、`session/`、`scopeauthz/`、`workergrant/`、`oauth/`、`verification/`、`credentials/`、`avatar/`、`store/`、`surface/`（目录实测）。
- 授权判定复用：`backend/assembly/canvas.go:30` 编译期断言 `var _ canvasapi.Authorizer = (*identity.Module)(nil)`；`assembly/canvas.go:113` 注入 `Authorizer: identityModule`；critique / drama / project / agentworker 等装配点经 `identity.Authorize` 判定（`assembly/platform_critique.go:161`、`platform_drama.go:42`、`platform_project.go:160`、`agentworker_execution.go:395` 等）。

### 3.3 审计台账（后台写操作审计）—— **半实现：台账与 HTTP 面已有，identity 写线未接**

- 后端合同：`backend/capability/audit/api/contract.go` `Recorder`（L14：`Append` L16、`AppendTx` L19、`Query` L21）；`Filter`（L30：`ActorUserID`/`Action`/`TargetType`/`TargetID`/`Limit`/`Offset`，L31-36）；`MaxPageLimit` L40、`DefaultPageLimit` L43。
- 条目形状：`backend/foundation/audit/audit.go` `Entry`（L16：ActorUserID/Action/TargetType/TargetID/Summary/Reason/RequestID/TraceID/Metadata/CreatedAt，L17-27）。
- HTTP 面：`backend/capability/audit/surface/http/handler.go`：admin 门禁闭包（L49-54）；`GET /admin/audit` 列表（L56/L66-96，查询参数 `actor_user_id`/`action`/`target_type`/`target_id`/`limit`/`offset` L69-88）；`POST /admin/audit` 追加（L58/L98 起）。
- 表：`backend/migrations/00001_audit.sql` `admin_audit_events`（L4）；`00012_audit.sql` 补 `reason`/`request_id`/`trace_id`（L8-10）。
- 装配：`backend/assembly/slice1.go:197` `wireAudit(...)`；`out.Routes.Handle("/admin/audit", auditHandler)`（L202）。
- **缺口**：identity 能力包内 grep 未发现任何 audit / Recorder / Append 调用（`backend/capability/identity/` 全目录实测）；旧仓在用户创建 / 更新 / 停用、分组创建 / 更新 / 删除时写 `admin_audit_events`（`app/admin_users.go:170,272,310`；`app/user_groups.go:476,504,531`），当前仓对应写线缺失。
- **Filter 缺口**：当前 `Filter` 无时间范围（from/to）、无结果 / 状态字段、无 IP / UserAgent / 会话引用字段；旧登录日志的 `event/method/result/ip/from/to` 筛选无法直接由审计台账替代。

### 3.4 策略 KV（访问策略键）—— **半实现：KV 与 HTTP 面已有，访问相关键不全**

- 后端合同：`backend/capability/policysettings/api/contract.go` `Store`（L19：`Get` L22、`Set` L27、`Snapshot` L29）；`KeySpec`（L62）；内置键常量 L85-111。
- 访问相关已有键：`KeyEmailDomainWhitelist = "email_domain_whitelist"`（L89，邮箱域名白名单）；`KeySMSEmailRegistration = "sms_email_registration"`（L93，自注册开关，被 identity `RegistrationGate` 消费）。
- **缺失键**：Linux.do 开关与整套凭据 / 端点 / 字段映射、服务协议标题 / 正文、注册必须邮箱 `require_email`、注册必须验证码 `require_verification`、登录打开方式 `loginMode` 等，在当前仓键目录中均不存在（L87-111 实测）。
- HTTP 面：`backend/capability/policysettings/surface/http/handler.go`：`route = "/admin/settings"`（L22）；`GET` 读（L59/L69）；`PUT` 写（L61/L91，`expected_revision` L104）。
- 表：`backend/migrations/00002_policysettings.sql` `system_settings`（L5）；`00013_policysettings.sql` 补 `revision`（L8）。
- 装配：`backend/assembly/slice1.go:204` `wirePolicysettings(...)`；`out.Routes.Handle("/admin/settings", ...)`（L209-210）。
- 公开设置派生现状：`backend/capability/identity/module.go` `PublicSettings`（L972）：`AllowRegister` 来自 `RegistrationGate`（L982-987）；`RequireEmailOnRegister`/`RequireVerificationOnRegister`/`EmailRecoveryEnabled` 硬编码 `true`（L993-995）；`LoginMethods` 硬编码 `["password"]`（L996）；`AgreementTitle`/`AgreementContent` 硬编码空串（L997-998）；`LinuxDOEnabled` 由注入的 provider 表是否含非 OIDC 行派生（L1001-1010）。**旧仓的协议正文 / 登录模式 / 邮箱与验证码要求均来自 `system_settings` 配置，当前仓未接该读面。**

### 3.5 用户分组（后台管理）—— **半实现：合同 / 表 / 写面已挂，读面 HTTP 分支与前端接线缺失**

- 后端合同：`backend/capability/logicalmodel/api/contract.go` `Groups`（L224：`Create` L225、`Update` L226、`Delete` L227、`List` L229、`UpdateChannels` L233）；`UserGroup` DTO（L166：Code/Name/Description/BadgeLabel/BadgeStyle/SortOrder/RatioBasisPoints/PointsPerUSD/PointsPerCNY/AllChannels/ModelOverridesJSON，L167-179）；`GroupPolicy`（L184，含 ChannelIDs/Overrides）。
- 后端路由：`backend/capability/logicalmodel/surface/http/handler.go`：`POST /admin/user-groups`（L159-165）；`PUT /admin/user-groups/:id/channels`（L166-175）；`PUT/DELETE /admin/user-groups/:id`（L176-192）。**`GET /admin/user-groups` 列表分支不存在**（L159-192 分支表实测；`Groups.List` 合同方法已声明但无 HTTP 暴露）。
- 表：`backend/migrations/00016_logicalmodel.sql`：`user_groups`（L115）、`user_group_channels`（L135）。
- 前端端口：`web/src/features/admin/model/ports.ts` `listUserGroups`（L47）；注册表 `web/src/features/admin/model/configs/registry.ts`：`user-groups` 配置对象（L194-205，`port: 'listUserGroups'` L202，新建动作 disabled L204）。
- 前端接线：`web/src/app/adapters/admin-capability-ports.ts` **未实现** `listUserGroups`，落在 fallback 空态（L91-142 实测；已接通的仅 `getPolicySetting`/`savePolicySetting`/`listStorageResources`/`deleteStorageResources`/`listAffiliateCommissions`）。
- 字段对照：当前 `UserGroup` DTO 与旧仓 `UserGroup`（`models_user_group.go:26`）字段基本对齐；旧仓前端编辑器的倍率 / 币种 / 渠道 / 徽章编辑项（§1.2）当前仓前端无对应表单。

### 3.6 登录日志 —— **缺失**

- 后端：当前仓 migrations 全表清单实测**无 `login_logs` 表**（`backend/migrations/` 86 条 `CREATE TABLE` 逐条核对）；identity / audit 合同均无登录事件记录与登录日志读面；audit `Filter` 也无旧仓 `event/method/result/ip/from/to` 对应字段（§3.3）。
- 前端端口：`web/src/features/admin/model/ports.ts` `listLoginLogs`（L48）；注册表 `login-logs` 配置对象（`registry.ts:207-217`，`port: 'listLoginLogs'` L215，列 `[COL_USER, COL_STATUS, COL_DEVICE, COL_TIME]` L216）。
- 前端接线：`admin-capability-ports.ts` 未实现 `listLoginLogs`，fallback 空态；无登录日志详情抽屉组件（旧仓 `login-log-detail-drawer.tsx` 对应物不存在）。

### 3.7 访问设置管理面（后台表单 → 后端读写）—— **半实现：前端字段骨架已声明，后端键与写线缺失**

- 前端字段声明：`web/src/features/admin/model/configs/registry.ts` `ACCESS_FIELDS`（L93-97）：`registrationEnabled`（L94，switch）、`linuxdoEnabled`（L95，switch）、`agreementText`（L96，textarea）、`allowedDomains`（L97，text）；`access` 配置对象（L557-569，`port: 'getPolicySetting'` L566，保存动作 disabled L568）。
- 后端：`policysettings` 仅有 `email_domain_whitelist` / `sms_email_registration` 两键（§3.4）；Linux.do 管理凭据 / 端点 / 字段映射、协议标题正文、登录模式均无对应键与后台读写端点；旧仓 `GET/PATCH /admin/settings/linuxdo`、`GET/PATCH /admin/settings/registration`（§2.2）在当前仓无对应路由。
- 前端缺口：旧仓 Linux.do 高级字段映射（subject/username/displayName/email/avatar field）、凭据与端点编辑、协议编辑器、modal/page 切换、未保存离开拦截（§1.4）当前仓表单均未实现；`getPolicySetting` 接线只映射了存储服务配置字段（`admin-capability-ports.ts:28-54`，bucket/endpoint/cdnBaseUrl），访问设置字段未接入。

### 3.8 账号资料写面（用户侧改密 / 改邮箱 / 头像 / 第三方重绑定）—— **半实现：后端适配器方法已备，account 端口与页面未接**

- 后端合同：identity `Authenticator` 已有 `ChangePassword`/`ChangeEmail`/`VerifyEmail`/`UpdateAvatar`/`Profile`（§3.1）；`Profile` DTO（`contract.go:437`：UserID/Username/Email/EmailVerified/DisplayName/Role/Status/AvatarMode/AvatarPreset/AvatarVersion/IsPromoter/Avatar/CreatedAt/LastLoginAt，L438-451）**不返回头像 URL、不返回 OAuth 绑定提供方**。
- 前端适配器：`changePassword`/`changeEmail`/`verifyEmail`/`updateAvatar` 方法已存在（`capabilities/identity/adapter.ts:255-263`）。
- 前端端口：`web/src/features/account/model/ports.ts` `AccountPorts`（L19）仅声明 `getFeatureFlags`（L21）、`getProfile`（L23）、`getPreferences`（L25）、`getModelDefaults`（L27）、`getPromptTemplates`（L29）、`getAgentMemory`（L31）、`getFeedbacks`（L33）、`exportDiagnostics`（L35-38）；**无改密 / 改邮箱 / 头像更新 / 验证码 / 第三方重绑定方法**。
- 前端接线：`web/src/app/adapters/account-capability-ports.ts` 仅映射 `getProfile` → `{displayName, email, avatarUrl: null, oauthProvider: null}`（L23-31）；缺口登记于 FE713 台账（L11-13 注释）。
- 页面：`web/src/features/account/ui/panes/profile-pane.tsx` 全部控件 disabled：头像上传按钮 L40、邮箱输入 L58/68/77、邮箱提交 L83、密码字段 L96/103/112、密码提交 L120、通知开关 L132/139、OAuth 重绑按钮 L151；缺口说明 Notice L155。
- 通知 / 消费报告偏好：`preferences-pane.tsx` 通知完成开关 L68、提示音开关 L75 均 disabled；偏好投影 `getPreferences` 当前走 fallback（`account-capability-ports.ts:21`）。旧仓该数据来自 email 服务（§1.5），当前仓 account 无对应写线。

### 3.9 管理面用户目录（后台用户列表 / 新建 / 编辑 / 停用 / 批量停用 / 详情）—— **缺失**

- 后端：identity `Authenticator` 合同**无任何管理面目录方法**（无 List / References / Create / Update / Delete / BulkDisable；`contract.go:94-154` 实测）；identity HTTP 面无 `/admin/*` 路由（§3.1）。
- 前端端口：`web/src/features/admin/model/ports.ts` `listUsers`（L46）；注册表 `users` 配置对象（`registry.ts:178-192`，`port: 'listUsers'` L186，新建 / 调账动作 disabled L189-190）。
- 前端接线：`admin-capability-ports.ts` 未实现 `listUsers`，fallback 空态；**无用户写端口**（旧仓新建 / 编辑 / 停用 / 批量停用无对应端口声明）；无用户详情抽屉组件（旧仓 `admin-user-detail-drawer.tsx` 对应物不存在）。
- 旧仓详情抽屉的账本（billing）、任务、审计事件、存储（assets）交叉引用端点在当前仓分属其他能力包；本域只负责用户主目录与审计事件读线，账本 / 存储缺口见对应报告。

---

## 4. 缺口明细：后端（Go 缺失包 / 子包 / 合同 / 存储 / 装配）

> 架构判据（`AGENTS.md` §3-4）：能力包 `api/` 只导出接口 / DTO / 常量 / 错误分类；内部平铺 `node/<sub>/internal/**`；`store/` 独立持久适配；`surface/http/` 适配面；跨域只走 `api/`；装配在 `assembly/`。以下建议路径按此形状给出；归属裁决不确定处标注「待确认」。

### 4.1 identity 管理面用户目录（新增子包，归 `capability/identity`）

- 现状：`Authenticator` 仅自助轴（§3.1）；缺管理面目录读写。
- 建议落点（同一能力包内按能力轴拆子包，不新建 capability）：
  - `backend/capability/identity/admin/`（或 `directory/`，命名待架构评审确认）：管理面用例；`internal/` 放实体 / 规则。
  - `backend/capability/identity/api/contract.go` 新增管理面接口（建议名 `AdminDirectory`，一条能力轴）：
    - `List(ctx, actor, AdminListQuery) (AdminUserPage, error)`——关键词 / 角色 / 状态 / 分组 / 分页；
    - `References(ctx, actor) (AdminReferenceData, error)`——用户 / 渠道下拉参考（旧 `GET /admin/references`）；
    - `Create(ctx, actor, AdminUserCreateRequest) (AdminUser, error)`；
    - `Update(ctx, actor, userID, AdminUserUpdateRequest) (AdminUser, error)`；
    - `Delete(ctx, actor, userID) error`；
    - `BulkDisable(ctx, actor, BulkDisableRequest) (BulkDisableResult, error)`；
    - `Detail(ctx, actor, userID) (AdminUserDetail, error)`——概览投影；账本 / 任务 / 存储子项走对应能力包端口，不在 identity 内直读。
  - DTO 字段对齐旧仓 `app/admin.go:12-67`（CreateAdminUserRequest / UpdateUserRequest / AdminListQuery / AdminUserPage / AdminUser）与 `app/admin_audit.go:12-22`（AdminUserDetail）；密码哈希、内部字段不进 `api/` 导出 DTO。
- 存储：`identity/store` 扩目录查询（按 keyword/role/status/group + 分页）；复用现有 `users` 表（`00003_identity.sql:7`），**不新建用户表**；如需按分组 / 角色复合索引，评估在 identity 域迁移内补索引（R6：schema 归所有权域）。
- HTTP 面：`identity/surface/http` 新增 `/admin/users`、`/admin/references`、`/admin/users/:id`、`/admin/users/bulk-disable` 分支；admin 门禁复用装配闭包 `authorizeAdmin`（`assembly/slice1.go:193-195`，经 `identityModule` 解析实时会话与角色，不信任头）。
- 装配：`assembly/slice1.go` `wireIdentity` 注入管理面所需端口；admin 路由挂到现有 mux（参照 audit `slice1.go:202`、policy `slice1.go:209-210`）。
- 审计写线：管理面 Create / Update / Disable / Delete 成功后经注入的 audit `Recorder` 写 `admin_audit_events`（复用 §4.2）；identity `Deps` 增窄端口（一条能力轴），不由 identity 直 import audit 实现（R2/R3）。
- 备注：旧仓 `AdminUserLedger`/`AdminUserTasks`/`AdminUserAuditEvents` 均在 `app/admin_audit.go:107/131/143`；当前仓账本归 billing、任务归 task、审计事件归 audit，目录详情装配时按域端口对接。

### 4.2 audit 台账读面扩展（归 `capability/audit`）

- 现状：`Filter` 仅 ActorUserID/Action/TargetType/TargetID/分页（§3.3）；无时间范围 / 结果 / IP / UA / 会话引用。
- 建议：
  - `audit/api/contract.go` `Filter` 增 `From` / `To`（time.Time）；如需区分登录结果与失败原因，评估增 `Result` / `Reason`（旧 `LoginLog.Result/Reason/Message`）。
  - `audit/store` 查询补时间区间与结果条件；`surface/http/handler.go` 查询参数补 `from`/`to`/`result`（对齐旧 `login-logs` 筛选语义）。
- 归属待确认：登录日志是独立表（旧仓 `login_logs`）还是复用 audit 台账扩展字段。两条路线：
  - 路线 A（复用 audit）：在 audit `Entry.Metadata` 或扩展列存 IP / UA / 会话引用 / 登录方式 / 事件；读面扩展筛选。优点是不新建第二份审计台账；风险是 audit 条目语义偏治理事件，登录高频事件混入需评估保留期与查询性能。
  - 路线 B（独立登录日志表）：在 identity（或 audit 域）内建 `login_logs` 表与读写子包，迁移前缀 `000xx_identity.sql` / `000xx_audit.sql`；字段对齐旧 `models_login_log.go:7-21`。
  - 裁决建议：先按 §6 优先级评估路线 A 是否满足旧仓筛选与详情展示；不满足再走路线 B。**当前证据不足以选定，标注待确认。**

### 4.3 访问策略管理键与读写面（归 `capability/policysettings` + identity 读面派生）

- 现状：仅 `email_domain_whitelist`、`sms_email_registration`（§3.4）；协议 / Linux.do / 登录模式 / 邮箱与验证码要求键缺失。
- 建议在 `policysettings/api/contract.go` 键目录补 KeySpec（值类型与校验对齐旧 DTO）：
  - 注册规则：`require_email_on_register`（bool）、`require_verification_on_register`（bool）、`login_mode`（enum `modal`/`page`）；
  - 服务协议：`agreement_title`（string）、`agreement_content`（text）；
  - Linux.do：`linuxdo_enabled`（bool）+ 提供商连接配置（client_id / 客户端认证方式 / 授权 / 令牌 / 用户信息 / 回调 URL / scopes / 字段映射 subject/username/displayName/email/avatar）。
- 存储：复用 `system_settings` KV（`00002_policysettings.sql:5`）；Linux.do 连接配置作为一个 JSON 值行或分组键集，具体形状待合同评审；**不在 identity 内自存第二份配置**。**2026-12-26 列口径**：允许结构化配置列，形状与归属待业务裁决；不建第二份审计表仍有效。
- 读写面：复用 `GET/PUT /admin/settings/{key}`（`policysettings/surface/http/handler.go:69/91`）；旧仓 `/admin/settings/linuxdo`、`/admin/settings/registration` 两个专用端点在新架构收敛为 KV 键读写，是否保留专用形状待裁决。
- identity 派生：`identity/module.go` `PublicSettings`（L972-1013）改从注入的策略源读取协议标题 / 正文、邮箱与验证码要求、登录模式、Linux.do 开关；取消 L993-998 的硬编码 `true` / 空串；`RegistrationGate` 之外补注册规则读端口（经 `Deps` 注入窄接口，R2）。
- 安全约束：Linux.do `client_secret` 不进公开快照（对齐旧 `PublicLinuxDOSetting.HasClientSecret`，`linuxdo.go:48`）；管理面读回只返回「是否已配置」。

### 4.4 登录日志记录写线（依赖 §4.2 路线裁决）

- 后端落点：identity 注册 / 登录 / 验证码登录 / 登出 / OAuth 完成路径，在成功与失败分支记录登录事件（旧仓 `auth/auth.go:329,468`、`linuxdo.go:344`、`verification.go:318`、`admin_login_log_routes.go:21`）。
- 若路线 A：identity 经 audit `Recorder.AppendTx` 写条目（IP/UA/会话引用/方式/事件/结果入 Metadata 或扩展列）。
- 若路线 B：identity 内（或 audit 域）建登录日志 store 与写端口；表字段对齐旧 `LoginLog`（§2.4）。
- 鉴权失败记录：旧仓 `rejectedLoginAudit` 在 handler 后置中间件捕获 4xx；当前仓 identity HTTP 面需在登录失败路径补事件记录（不保存请求正文，对齐旧仓 `admin_login_log_routes.go:14` 注释）。

### 4.5 用户分组读面补全（归 `capability/logicalmodel`，最小改动）

- 现状：`Groups.List` 合同已声明（`contract.go:229`），HTTP 面缺 `GET /admin/user-groups`（§3.5）。
- 建议：`logicalmodel/surface/http/handler.go` 补 `GET /admin/user-groups` 分支，调 `h.groups.List(ctx)` 返回分组列表（含渠道 ID / 模型覆盖投影，对齐旧仓 `UserGroupView`）；无需新表、无需新合同方法。
- 校验守卫：默认分组不可删、有人分组不可删（旧 `user-groups-page.tsx:157`；旧 `UserGroup.Code == "default"`，`models_user_group.go:6`）；当前仓删除规则是否同口径待核对。

### 4.6 后端缺口清单（路径 + 缺什么）

| # | 能力包 / 建议路径 | 缺什么 |
| --- | --- | --- |
| B-1 | `backend/capability/identity/admin/`（子包，命名待评审）+ `api/contract.go` 管理面接口 | 目录 List / References / Create / Update / Delete / BulkDisable / Detail 合同；store 目录查询；`/admin/users` 等 HTTP 分支；assembly 注入与 admin 门禁接线；管理面操作 audit 写线端口 |
| B-2 | `backend/capability/audit/api/contract.go` + `store/` + `surface/http/` | Filter 时间区间 / 结果字段；对应查询条件与 HTTP 查询参数；（路线 B 时）`login_logs` 表与读写子包 |
| B-3 | `backend/capability/policysettings/api/contract.go` 键目录 + identity `PublicSettings` 派生 | 协议 / Linux.do / 登录模式 / 邮箱与验证码要求键；策略读端口注入；取消硬编码；Linux.do 密钥脱敏快照 |
| B-4 | identity 登录事件写线（落 audit 或独立日志表） | 注册 / 登录 / 验证码登录 / 登出 / OAuth 成功与失败事件记录；鉴权失败捕获；IP/UA/会话引用/方式/事件/结果字段 |
| B-5 | `backend/capability/logicalmodel/surface/http/handler.go` | `GET /admin/user-groups` 列表分支（合同 `Groups.List` 已备） |

---

## 5. 缺口明细：前端缺失实现与后端接线缺失

### 5.1 admin 后台域（`web/src/features/admin`）

| # | 前端缺口 | 现状证据 | 接线缺口（后端 → 前端端口） |
| --- | --- | --- | --- |
| F-1 | 用户管理列表：关键词 / 角色 / 状态 / 分组筛选、分页、批量停用 | 端口 `listUsers`（`model/ports.ts:46`）；注册表 `users`（`registry.ts:178-192`，动作 disabled L189-190）；`admin-capability-ports.ts` 未实现，fallback 空态 | 后端 B-1 目录 List 落地后，在 `admin-capability-ports.ts` 接 `listUsers`；补筛选 / 分页端口形状（旧仓 URL query 状态见 `users-panel.tsx:29/76-81`） |
| F-2 | 用户新建 / 编辑弹窗：用户名 / 显示名 / 邮箱 / 密码重置 / 角色 / 状态 / 分组 / 推广人 | 注册表仅声明 `new` 动作且 disabled（`registry.ts:189`）；无用户写端口 | 后端 B-1 Create/Update/UpdateStatus 落地后，admin 域端口补写方法（分类化结果，不用 boolean）；表单控件按声明字段派生（§7.2 声明驱动）；编辑自身角色 / 状态守卫对齐旧仓 `users-modals.tsx:107/116` |
| F-3 | 用户停用 / 批量停用 / 删除 | 旧仓 `bulkDisableAdminUsers`（`auth.ts:598`）、`updateAdminUser`（L590）、`deleteAdminUser`（L594）；当前仓无对应端口 | 后端 B-1 BulkDisable/Update/Delete 落地后补端口；批量选择 UI 复用共享表格选择件 |
| F-4 | 用户详情抽屉：概览 + 账本 / 任务 / 审计事件 / 存储子页签，抽屉内翻人 | 旧仓 `admin-user-detail-drawer.tsx:13-18`；当前仓 admin UI 为通用 `config-list.tsx` / `config-form.tsx`，无抽屉组件 | 账本走 billing、存储走 assets、审计事件走 audit、任务走 task；identity 目录 Detail 提供概览投影；抽屉子项按域端口对接（账本 / 存储缺口见对应报告） |
| F-5 | 用户分组列表 + 编辑器：倍率 / 币种兑换 / 渠道勾选 / 模型覆盖 / 徽章 / 排序 | 端口 `listUserGroups`（`ports.ts:47`）；注册表 `user-groups`（`registry.ts:194-205`，新建 disabled L204）；`admin-capability-ports.ts` fallback | 后端 B-5 GET 列表落地后接 `listUserGroups`；分组写面后端已有（POST/PUT/DELETE/channels），前端需补写端口与编辑器表单（旧仓 `user-group-editor.tsx:105-151`） |
| F-6 | 登录日志列表：关键词 / 事件 / 方式 / 结果 / IP / 时间区间筛选 + 分页 + 详情抽屉 | 端口 `listLoginLogs`（`ports.ts:48`）；注册表 `login-logs`（`registry.ts:207-217`）；`admin-capability-ports.ts` fallback；无详情抽屉组件 | 后端 B-2/B-4 登录日志读面落地后接 `listLoginLogs`；详情抽屉按 audit/日志条目字段补；筛选形状对齐旧仓 `login-logs-page.tsx:20-30,57` |
| F-7 | 访问设置表单：注册开关 / 邮箱与验证码要求 / Linux.do 开关 + 凭据 + 端点 + 字段映射 / 协议标题正文 / 登录模式 / 未保存拦截 | `ACCESS_FIELDS`（`registry.ts:93-97`）仅 4 字段；`access` 配置保存 disabled（L568）；`admin-capability-ports.ts` 只接存储配置字段（L28-54） | 后端 B-3 策略键与读写面落地后，补访问设置字段映射与 `savePolicySetting` 接线；Linux.do 高级字段映射 / 协议编辑器 / modal-page 切换按声明补控件；未保存离开拦截复用共享路由 blocker |
| F-8 | 审计事件后台视图（用户详情审计子项 + 全局审计台账） | audit 后端 HTTP 面已有（§3.3）；前端无 audit 能力包（`web/src/capabilities/` 目录实测：affiliate/assets/billing/identity/payment/policysettings，**无 audit**）；admin 端口无审计事件读方法 | 后端 audit 读面扩展后，前端建 `capabilities/audit` 四件套（合同 DTO / 端口 / 真实适配器 / 窄测），再由 admin 域端口消费；台账列表筛选对齐旧仓审计事件语义 |

### 5.2 account 账号域（`web/src/features/account`）

| # | 前端缺口 | 现状证据 | 接线缺口 |
| --- | --- | --- | --- |
| F-9 | 改密码表单：当前密码 / 新密码 / 确认密码，提交后会话轮换 | 适配器 `changePassword` 已备（`capabilities/identity/adapter.ts:255`）；`AccountPorts` 无改密方法（`model/ports.ts:19-38`）；`profile-pane.tsx` 密码控件 disabled L96/103/112/120 | account 端口补 `changePassword` 方法；`account-capability-ports.ts` 接 identity 适配器；表单提交分类化失败；改密成功回写会话快照 |
| F-10 | 改邮箱：邮箱验证码 ticket + 当前密码 / 会话重认证 + 新邮箱提交 | 适配器 `changeEmail`/`verifyEmail` 已备（`adapter.ts:256-257`）；端口缺失；`profile-pane.tsx` 邮箱控件 disabled L58/68/77/83 | 端口补 `requestEmailCode`/`changeEmail`；接适配器；ticket 过期 / 重试对齐旧仓 `profile-pane.tsx:236/263` |
| F-11 | 头像上传 / 裁剪 / 预设选择 / 重置 | 适配器 `getAvatar`/`updateAvatar` 已备（`adapter.ts:260-263`）；端口缺失；`profile-pane.tsx` 头像按钮 disabled L40 | 端口补头像更新方法；接适配器；裁剪 / 预设控件（旧仓 `ImageCropDialog` + `DEFAULT_USER_AVATARS`）按 shared 能力件重建；头像 URL 由 blob URL 装配（当前 `avatarUrl: null`，`account-capability-ports.ts:28`） |
| F-12 | 第三方（Linux.do）重绑定 / 重认证入口 | 适配器 `begin`/`complete` 已备（`adapter.ts:287-288`）；端口缺失；`profile-pane.tsx` 重绑按钮 disabled L151；`Profile` 不返回 OAuth 提供方 | 后端 `Profile` DTO 补 OAuth 绑定提供方投影（或新增公开绑定查询）；端口补重绑定入口；重认证回写流程对齐旧仓 `profile-pane.tsx:61-63,328-347` |
| F-13 | 通知 / 消费报告偏好开关 | `preferences-pane.tsx` 通知完成 L68、提示音 L75 disabled；`getPreferences` fallback；旧仓数据来自 email 服务 | 偏好投影合同待后端落地（account 端口 `getPreferences` L25 已声明但无实现）；通知开关写线归属 mail/identity 待裁决；当前保持 disabled 占位，不造假提交 |

### 5.3 前端接线现状（已接通 / 未接通汇总）

- 已接通：`identity` 自助登录 / 注册 / 验证码 / 找回 / 公开设置 → auth-scene（`identity-auth-ports.ts`）；`account` 仅 `getProfile`（`account-capability-ports.ts:23-31`）；admin 侧仅 policy 存储配置、assets 存储资源、affiliate 佣金（`admin-capability-ports.ts:94-141`）。
- 未接通（fallback 空态 / disabled）：admin `listUsers`/`listUserGroups`/`listLoginLogs`；admin 访问设置保存；account 改密 / 改邮箱 / 头像 / 第三方重绑定 / 通知偏好；前端无 audit 能力包。
- 待后端合同：共享画布摘要（FE713-03，非本域）；account 偏好投影；Linux.do 绑定提供方投影。

---

## 6. 优先级 / 施工顺序与复用现有能力判断

### 6.1 优先级建议

**P0 · 安全基线（先于任何后台管理面落地）**
1. 管理面身份门禁复用：`assembly/slice1.go:193-195` `authorizeAdmin` 闭包已按实时会话 + 角色判定，后续 `/admin/users` 等路由统一挂该闭包，不按头信息信任角色。
2. 后台写操作审计写线：B-1 管理面 Create/Update/Disable/Delete 成功即经 audit `Recorder` 落台账；先复用现有 `admin_audit_events` 表与 audit HTTP 面，不新建第二份审计存储。
3. 登录事件记录：B-4 在注册 / 登录 / 验证码登录 / 登出 / OAuth 成功与失败路径落事件；表形态（复用 audit vs 独立 `login_logs`）按 §4.2 路线裁决先行。

**P1 · 后台用户与分组管理面**
4. B-5 分组读面补全（最小改动：HTTP 分支 + 前端 `listUserGroups` 接线；后端写面已备）。
5. B-1 identity 管理面目录合同 + store 查询 + `/admin/users` HTTP 面；前端 F-1/F-2/F-3 列表、筛选、新建 / 编辑 / 停用 / 批量停用按域端口接通；F-4 详情抽屉先接概览投影，账本 / 存储 / 任务 / 审计子项随对应能力包落地。
6. B-2 audit 读面扩展（时间区间 / 结果字段），支撑 F-6 登录日志列表与 F-8 审计事件视图；前端按四件套建 `capabilities/audit`。

**P2 · 访问策略管理面**
7. B-3 policysettings 键目录补全（协议 / Linux.do / 登录模式 / 邮箱与验证码要求）；identity `PublicSettings` 改读策略源，取消硬编码；F-7 访问设置表单字段与保存接线。
8. Linux.do 管理凭据 / 端点 / 字段映射后台读写；密钥脱敏快照；公开登录选择按配置派生。

**P3 · 用户侧账号资料写面**
9. F-9 ~ F-12：account 端口补改密 / 改邮箱 / 头像 / 第三方重绑定方法，接 identity 适配器；`Profile` 补 OAuth 提供方投影；头像 URL 经 blob 装配。
10. F-13 通知 / 消费报告偏好：待后端偏好投影合同落地后接通；归属 mail/identity 裁决前保持 disabled 占位。

### 6.2 复用现有能力判断

- **复用 audit 台账**：后台写操作审计落点复用现有 `capability/audit`（Recorder + `admin_audit_events` 表 + `/admin/audit` HTTP 面），不新建第二份审计表；登录日志是否复用 audit 按 §4.2 路线裁决。
- **复用 policysettings KV**：访问策略（注册规则 / 协议 / Linux.do 配置 / 登录模式）存入现有 `system_settings` KV + revision 乐观锁，对齐旧仓 registration/linuxdo 同为 `system_setting` KV 的事实；identity 不自存第二份配置。
- **用户分组归属 logicalmodel**：分组目录、渠道绑定、倍率覆盖已在 `capability/logicalmodel`（`user_groups` / `user_group_channels` 表），不新建 capability；仅补 HTTP 读分支与前端接线。
- **授权判定复用 identity**：目标授权、owner 归属、control/worker grant 均走现有 `TargetAuthorizer`/`WorkerGrantManager`；后台管理面角色门禁复用 `authorizeAdmin` 闭包，不在各 handler 内重复 `if role == "admin"`。
- **跨域只读快照**：用户详情抽屉的账本（billing）、存储（assets）、任务（task）、审计事件（audit）经各域 `api/` 窄端口对接；identity 目录 DTO 不携带账本 / 存储内部字段（R3）。
- **前端能力包对齐**：后端合同稳定后，前端按 `capabilities/identity`、`capabilities/audit`、`capabilities/policysettings` 既有四件套模板补包；admin / account 域只经 `app/` 装配端口消费，不直连能力包实现（AGENTS §7.12-7.13）。

### 6.3 待确认 / 不确定项

- 登录日志表形态：复用 audit 台账扩展字段 vs 独立 `login_logs` 表（§4.2 路线 A/B），当前证据不足以裁决。
- Linux.do 连接配置在 `system_settings` 内的键集形状（单 JSON 行 vs 分组键），待合同评审。
- 旧仓访问设置专用端点（`/admin/settings/linuxdo`、`/admin/settings/registration`）在新架构是否保留专用形状，还是收敛为 KV 键读写，待裁决。
- 旧仓账号资料通知 / 消费报告偏好的后端归属（email 服务），当前仓 account 偏好投影合同未落地；本报告只登记前端缺口，不臆造后端端点。
