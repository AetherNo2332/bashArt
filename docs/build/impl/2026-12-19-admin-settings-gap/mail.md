# mail lane · admin/settings 缺口施工报告（2026-12-19）

> 基线：`742cee216`；分支：`feat/admin-mail`；范围对应侦察报告 `docs/build/recon/2026-12-19-admin-settings-gap/06-mail.md` 的 P0（日志读轴 + SMTP 配置读写 + 测试信端点 + 前端接线）。P1 模板渲染层、用户订阅/日报不在本轮，未造假接线。

## 1. 状态与一句话结论

**状态：完成（P0 闭环）。** 后端 `capability/mail` 已落地后台 SMTP 配置读写、测试发信、投递日志管理读轴并挂进 assembly；前端新增 `web/src/capabilities/mail` 能力包并把 admin 邮件配置表单、邮件日志页接真实适配器。本地必跑验证（Go 窄测/构建/arch、前端 typecheck/窄测/lint/i18n:check/build）全部通过；PG 实库未验证，已登记债务。

## 2. 改动文件清单

### 后端（`backend/`）

| 文件 | 变更 |
| --- | --- |
| `migrations/00054_mail.sql` | 新增：`mail_config` 单行配置表（主键 `'single'`）；`email_logs` 扩列 `purpose/stage/reason/duration_ms/smtp_host`（存量行默认空/0）。 |
| `migrations/ownership.txt` | 登记 `mail_config mail`（`email_logs mail` 原有）。 |
| `capability/mail/api/contract.go` | 扩 `EmailLog` 审计字段；新增 `ConfigRow / AdminConfig / AdminConfigRequest / EmailLogQuery / EmailLogPage`；`Mail` 接口加 `GetAdminConfig / UpdateAdminConfig / SendTestEmail / EmailLogs`。 |
| `capability/mail/api/deps.go` | `Store` 端口扩 `GetConfig / SaveConfig / ListLogs / LogStats`。 |
| `capability/mail/api/contracttest/contracttest.go` | MemoryStore 补四个新方法桩（编译期合同对齐）。 |
| `capability/mail/config/config.go`（新增） | 纯不变量、无 IO：`Merge`（合并 + 空密码保留凭证 + 校验）、`Project`（脱敏投影）；加密归一化为 `none/starttls/tls`；启用态校验 host/端口区间/发件邮箱合法、发件人名称禁换行、用户名密码成对。 |
| `capability/mail/config/config_test.go`（新增） | 6 个不变量用例。 |
| `capability/mail/store/store.go` | 配置单行 upsert（`ON CONFLICT (id) DO UPDATE`）；日志动态 WHERE（keyword 命中 `to_address/subject/user_id`，purpose/status 精确，from/to 时间窗）；分页 clamp 1..100；`LogStats` 窗口内按状态分组。 |
| `capability/mail/store/store_test.go` | 13 列 insert 占位符断言同步。 |
| `capability/mail/store/store_sqlite_test.go` | SQLite 实库：配置 upsert 往返、日志写入/保留清理、筛选/分页/统计。 |
| `capability/mail/delivery/delivery.go` | 日志行填充 `Purpose`（取自 `Template`）与 `Reason`（脱敏错误文本）。 |
| `capability/mail/module.go` | 组装 config 门面；缺行返回零值；更新=读现行→Merge→保存→投影；测试信经 `net/mail.ParseAddress` 校验、经真实 Sender 投递并写日志；缺 transport 返回 `ErrUnavailable`；日志页组装 + 24h 计数。 |
| `capability/mail/surface/http/handler.go`（新增） | 端口接口 + `Authorize` 闭包；路由 `GET/PATCH /admin/settings/email`、`POST /admin/settings/email/test`、`GET /admin/email-logs`；body 上限 16KB；错误映射 `ErrInvalid→400`、`ErrUnavailable→503`、403 门禁、405 方法不允许；测试信限流 10 次/10 分钟（进程内）。 |
| `capability/mail/surface/http/handler_test.go`（新增） | 11 个 HTTP 面用例。 |
| `assembly/slice1.go` | `wireMail` 增加 authorize 参数并返回 `*mailsurface.Handler`；三条路由挂进 `out.Routes`；编译期对齐 pin 保留。 |

### 前端（`web/`）

| 文件 | 变更 |
| --- | --- |
| `src/capabilities/mail/contracts.ts`（新增） | `MailConfig / MailConfigDraft / EmailLog / EmailLogQuery / EmailLogPage / MailErrorCode / MailError`，与后端 HTTP 面逐条对齐。 |
| `src/capabilities/mail/ports.ts`（新增） | `MailAdminPort` 管理面轴：`getConfig / saveConfig / sendTestEmail / listLogs`。 |
| `src/capabilities/mail/adapter.ts`（新增） | 真实 HTTP 适配：wire↔类型映射、错误分类、404→null、AbortSignal 透传、`credentials: 'include'`；写草稿序列化为 snake_case。 |
| `src/capabilities/mail/index.ts`（新增） | 门面再导出。 |
| `src/capabilities/mail/adapter.test.ts`（新增） | 7 组用例（配置读取/404/PATCH/测试信/日志页/错误分类/signal 与凭证）。 |
| `src/app/adapters/mail-runtime.ts`（新增） | 装配层单例 adapter（仿 policysettings-runtime），仅在 admin 路由 lazy chunk 内加载。 |
| `src/app/adapters/admin-capability-ports.ts` | `createAdminCapabilityPorts` 加 mail 端口参数；映射 `getEmailConfig / saveEmailConfig / sendTestEmail / listEmailLogs`；失败归一为可分类写结果。 |
| `src/app/adapters/adapters.test.ts` | 构造调用补 mail 伪端口。 |
| `src/app/routes/route-modules.ts` | admin 块 lazy import `mail-runtime` 并传入装配链。 |
| `features/admin/model/ports.ts` | 端口加 `getEmailConfig / saveEmailConfig / sendTestEmail`。 |
| `features/admin/api/unavailable-ports.ts` | 回退桩：`getEmailConfig→null`、`saveEmailConfig/sendTestEmail→UNAVAILABLE_WRITE`、`listEmailLogs→emptyPage`。 |
| `features/admin/hooks/use-admin-data.ts` | invokePort 加 `getEmailConfig` record 分支。 |
| `features/admin/model/types.ts` | `AdminActionIntent` 加 `'sendTestEmail'`。 |
| `features/admin/model/action.ts` | `TestRecipientError` 与 `validateTestRecipient`（非空校验；地址合法性后端裁决）。 |
| `features/admin/hooks/use-admin-action.ts` | 对话框状态扩 `recipient/recipientError`；`setDialogRecipient`、`confirmTestEmail`（AbortController、ok 判定、notice done/failed）；switch 分支与控制器返回。 |
| `features/admin/ui/test-email-dialog.tsx`（新增） | 纯展示 + 回调对话框（仿 export-reconciliation-dialog）。 |
| `features/admin/model/configs/registry.ts` | email 配置字段 `enabled/host/port/username/password/encryption/fromEmail/fromName`；port=`getEmailConfig`、gap=`capability`；动作 save + test（intent `sendTestEmail`）；email-logs 列 `recipient/kind/status/time`。 |
| `features/admin/ui/config-form.tsx` | 接 `useAdminAction`；save 按 port 分支 `saveEmailConfig` vs `savePolicySetting`；渲染 actionApi.notice 与 TestEmailDialog。 |
| `features/admin/messages/zh-CN.ts` / `en-US.ts` | 补邮件字段、加密选项、测试信对话框、通知文案；双语 key/占位符集合一致。 |
| `src/i18n/generated/registry.ts`、`boot-messages.json` | i18n 生成物（`bun run i18n:gen` 再生）。 |

## 3. 新增/扩展的能力、端点、迁移与登记

- **后端子包**：`config`（纯不变量）、`surface/http`（管理 HTTP 面）；既有 `delivery/policy/retention/store` 扩读轴与审计字段。
- **HTTP 端点**（admin 门禁，跟随现有 admin 路由写法）：
  - `GET /admin/settings/email` → 无凭证投影 `{enabled, host, port, username, encryption, from_email, from_name, has_password, updated_by, created_at, updated_at}`；密码永不回显。
  - `PATCH /admin/settings/email` → 同形草稿；`password` 留空保留已存凭证。
  - `POST /admin/settings/email/test` → body `{recipient}`，响应 `{sent: true}`；经真实 transport 投递并写日志。
  - `GET /admin/email-logs?keyword&purpose&status&from&to&page&page_size` → `{logs, total, page, page_size, last_24h}`。
- **错误码**：`mail.invalid` 400、`mail.forbidden` 403、`mail.unavailable` 503、`mail.rate_limited` 429、`mail.method` 405；适配器兜底按 HTTP status 映射。
- **迁移号段**：`00054_mail.sql`（分配号段 00054–00055_mail.sql，本轮只用 00054；00055 未占用）。
- **ownership 登记**：`mail_config mail`。
- **dag 白名单边**：无需新增——`config` 为顶层不变量子包，import 本域 `api` 属 G5 允许面；arch 0 findings。

## 4. 待裁决点的保守选择与理由

**配置持久化落点：路线 B —— mail 自有配置表 `mail_config`（单行，主键 `'single'`），不走 policysettings 通用 KV 键族。**

理由：
1. 仓库既有 `channeladmin` 先例把凭证留在能力自有 store，从不经通用读路径投影；mail 配置沿用同一凭证隔离通道，避免 SMTP 密钥进入 KV 的原始 admin 投影面。
2. 侦察报告 §4.5 路线 A 的风险在于 KV 加密口径未定；本轮不引入静态加密件（见债务），把配置内聚到 mail 自有表便于后续单独加密封装。
3. **白名单仍是唯一真源在 policysettings**（`KeyEmailDomainWhitelist`），mail 只经装配层闭包读取；不把 SMTP 配置与白名单拆成两个写入口，避免第二真源。

**凭证约定（已在代码落地）**：密码永不回显，投影只给 `has_password` 布尔；写请求密码留空即保留已存凭证；`Project` 路径不含密码字段。

**未做项明确不接**：邮件模板管理、订阅/消费日报保持未接；registry/adapter 不造假按钮或假链路。

## 5. 测试证据

### 后端（`backend/`）

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | exit 0（无输出）。 |
| `go test -race -count=1 ./capability/mail/...` | 全部 `ok`：`mail` 0.9s（race 12.2s）、`config` 1.96s（race 15.6s）、`delivery` 0.93s、`policy` 0.86s、`retention` 1.93s、`retention/internal` 0.88s、`store` 2.28s（race 22.6s）、`surface/http` 1.92s（race 9.0s）。 |
| `go test -count=1 ./migrations/...` | `ok` 4.28s。 |
| `go run ./scripts/arch --quiet` | `arch: OK (0 findings, no baseline, no exemptions)`，exit 0；输出中的 `arch: observe:` 为既有 advisory 提示，非违规。 |

SQLite 实库测试（`store/store_sqlite_test.go`）：
- `TestSQLite_MigrationsCreateEmailLogs`
- `TestSQLite_EmailLogsAreWrittenAndPurgedByTheRetentionCutoff`
- `TestSQLite_ConfigIsUpsertedAndRoundTrips`
- `TestSQLite_LogsListFiltersPaginatesAndStatsCounts`

HTTP 面测试（`surface/http/handler_test.go`）：`TestNew_RequiresPorts`、`TestNew_RequiresAuthorize`、`TestGetAdminConfig_RequiresAdmin`、`TestGetAdminConfig_ProjectsWithoutPassword`、`TestUpdateAdminConfig_InvalidRequestIs400`、`TestSendTestEmail_EmptyRecipientIs400`、`TestSendTestEmail_UnavailableIs503`、`TestSendTestEmail_RateLimited`、`TestListLogs_ReturnsPage`、`TestListLogs_RejectsBadTimestamp`、`TestMethodNotAllowed`。

不变量测试（`config/config_test.go`）：`TestMerge_DisabledEmptyConfigIsValid`、`TestMerge_EnabledRequiresHostPortAndFromEmail`、`TestMerge_EmptyPasswordKeepsStoredCredential`、`TestMerge_UsernamePasswordPairingIsEnforced`、`TestMerge_NormalizesEncryptionAndFromNameLineBreaks`、`TestProject_NeverExposesPassword`。

### 前端（`web/`）

| 命令 | 结果 |
| --- | --- |
| `bun run typecheck`（`tsc --noEmit --pretty false`） | 0 错。 |
| `bun test --isolate src/capabilities/mail src/features/admin src/app/adapters` | 77 pass / 0 fail（593 expect，10 文件）。其中 `adapter.test.ts` 7 组用例。 |
| `bun run lint`（`node scripts/guard.mjs`） | `[guard] 通过（829 文件）`；输出剩余项为既有跨域端口形态 advisory，非本轮引入。 |
| `bun run i18n:gen` → `bun run i18n:check` | `[i18n] 注册表一致（2261 keys × 2 locales）`。 |
| `bun run build`（`tsc --noEmit && vite build`） | `✓ built in ~2.3s`；bundle 归属守卫 `真实产物零违规` 通过。 |

> 环境时序备注：`bundle-guard.test.ts` 的"真实产物零违规"用例内部 `spawnSync node` 实测约 4.6–4.9s，贴近 bun 5s 默认超时；偶发 sibling 用例超时（如 B2），重跑即全绿。该超时是测试工时预算问题，不是产物归属违规。

### PG 状态（如实登记）

本机未设置 `BASHART_TEST_PG_DSN`，**PostgreSQL 实库路径未验证**。本轮 SQL（`ON CONFLICT DO UPDATE`、`LIKE ?`、`Rebind` 占位、`ALTER TABLE ADD COLUMN`、时间戳文本列）只经 SQLite 实库测试覆盖；PG 方言行为未跑过。退出条件：设置真实 PG DSN 后跑 `go test -count=1 ./migrations/... ./capability/mail/store/...`。

## 6. 遗留债务与未做项

| # | 债务 / 未做项 | 证据 / 根因 | 归属 | 影响 | 临时方案 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- |
| D1 | PG 实库未验证 | 本机无 `BASHART_TEST_PG_DSN`；SQL 仅 SQLite 实库覆盖 | mail lane / 集成者 | PG 下迁移与查询方言行为未知 | 已在报告标注；SQL 按双方言模板书写 | 配 PG DSN 后跑 migrations 与 mail store 测试并归档结果 |
| D2 | 测试信限流为进程内 map | `handler.go` `limiter` 单实例计数，无共享存储 | mail lane | 多实例部署时限流可被绕过 | 单实例部署可接受；错误码 `mail.rate_limited` 已定义 | 接入共享 KV/Redis 计数器，或改由网关层限流 |
| D3 | SMTP 配置不随 DB 变更热重载 | 进程启动后 Sender 来自装配/env；后台保存的配置当前不重建 transport | mail lane | 改配置后需重启进程生效 | 文档注明；测试信经当前已装配 transport 投递 | 实现配置变更 → Sender 重建/热更新（含连接池回收） |
| D4 | 配置密码未做静态加密 | `mail_config.password` 当前明文落库；旧仓 `host.EncryptSecret` 未移植 | mail lane（安全） | 库表泄露即泄露 SMTP 凭证 | 访问面仅限 admin 门禁；密码不回显 | 引入对称加密件（KMS/密钥派生），落库密文 + 读取解密，补 round-trip 测试 |
| D5 | 日志 `stage/smtp_host/duration_ms` 未由 sender 回填 | `foundation/mail.Delivery` 不含传输环节、主机、耗时；日志行这些列默认空/0 | mail lane | 失败定位信息不足 | 已有 `purpose/reason/error` 支撑基础排查 | transport 层埋点（环节/主机/耗时）回传 Delivery 或日志行 |
| D6 | 邮件模板渲染层未做 | recon M4/P1：验证码/通知/日报 Text+HTML 双形态未移植 | mail lane（P1） | 验证码邮件外观未对齐旧仓 | identity 纯文本 Subject/Body 维持现状 | 按 P1 排期移植模板子包，样式按新设计系统输出 |
| D7 | 用户订阅 / 消费日报未做 | recon M5/P1：`notification-settings`、订阅表、日报调度均未接 | mail lane（P1）/ 业务侧 | account 通知开关保持 disabled 外壳 | 不造假订阅链路 | 待业务侧对接日报数据来源后落 subscription 子包 + maintenance job |
| D8 | 注册域名白名单后台表单未接线 | 白名单真源在 policysettings；前端 email 配置表单未展示/编辑该键 | mail lane / policysettings | 白名单只能经通用 settings 面调整 | 避免第二真源；mail 经装配闭包读取 | 如需专属白名单编辑面，再在配置表单接入该 policy 键（只读投影 + 写入口唯一） |

## 7. 共享文件改动清单与冲突风险

| 共享文件 | 本轮改动 | 冲突风险 |
| --- | --- | --- |
| `backend/assembly/slice1.go` | `wireMail` 签名加 authorize 返 handler；三条 mail 路由挂 `out.Routes` | **高**：与其他 lane 争用同一装配文件；集成者合并时保留 mail 挂载点与对齐 pin。 |
| `backend/migrations/ownership.txt` | 加 `mail_config mail` | 低：单行追加，注意别与其他 lane 同行覆盖。 |
| `web/src/app/adapters/admin-capability-ports.ts` | 构造函数加 mail 参数；新增四个映射方法 | **高**：签名变化；payment/billing 组合链已在 `route-modules.ts` 适配，其他 lane 分支改此文件需同步保留 mail 参数与映射。 |
| `web/src/app/routes/route-modules.ts` | admin 块 lazy import `mail-runtime` 并传入装配 | 中：与其他 lane 的路由装配改动同文件合并。 |
| `web/src/features/admin/model/ports.ts` | 加三个 mail 端口方法 | 中：共享域端口表，并行 lane 追加方法。 |
| `web/src/features/admin/api/unavailable-ports.ts` | 回退桩补齐 | 低：桩函数追加。 |
| `web/src/features/admin/hooks/use-admin-data.ts` | invokePort record 分支 | 低：switch 分支追加。 |
| `web/src/features/admin/model/types.ts` | intent 联合类型加 `'sendTestEmail'` | 低：联合类型追加。 |
| `web/src/features/admin/model/action.ts` | 收件人校验 helper | 低：纯函数追加。 |
| `web/src/features/admin/hooks/use-admin-action.ts` | 对话框流扩 recipient 轴 | 中：与导出对账对话框共存，状态结构已兼容。 |
| `web/src/features/admin/model/configs/registry.ts` | email/email-logs 条目字段/动作/列 | **高**：共享注册表，各 lane 并行加条目，集成者按 id 回查合并。 |
| `web/src/features/admin/ui/config-form.tsx` | 动作控制器接线 + notice/对话框渲染 | 中：表单渲染器共享。 |
| `web/src/features/admin/messages/zh-CN.ts` / `en-US.ts` | 邮件文案 key | 中：双语文件各 lane 追加；key/占位符集合须一致（已 check）。 |
| `web/src/i18n/generated/registry.ts`、`boot-messages.json` | i18n 生成物 | 低：集成阶段重新 `gen`，不手改。 |

## 8. 提交哈希

| 提交 | 说明 |
| --- | --- |
| `cb36ef33911336e829eded1842c55d76960c923b` | feat(mail): admin 邮件配置读写/测试信/日志读轴 — 合同、config 不变量、store 读写与 HTTP 面装配 |
| `0d24f1f8ab4bda91b5ccdb3ab94ebf3a65e12acc` | feat(mail): 前端 mail 能力包与 admin 邮件配置/日志页接线 — 适配器、注册表、对话框与 i18n |

基线 `742cee216`；未 push、未合并主分支、未触碰主 worktree 或其他 lane。`web/dist/` 未提交（未跟踪产物）。
