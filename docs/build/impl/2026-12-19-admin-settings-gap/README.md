# admin + settings 缺口 · 8 lane 集成收口报告（2026-12-19）

> 集成分支：`feat/canvas-greenfield-capability-wiring`；基线 HEAD：`742cee216`。
> 本目录的 8 份 lane 报告（`policy-runtime.md`、`mail.md`、`storage.md`、`channels-models.md`、`logs-feedback.md`、`identity-access.md`、`payment-billing.md`、`appearance-announcements.md`）与 `_common-brief.md` 为各 lane 原始落地材料；本报告汇总集成结果、验收证据、共享文件冲突处理与遗留/未做项。
> 集成方式：`git merge --no-ff --no-commit <branch>`，按任务建议顺序逐 lane 语义解冲突（不做简单 ours/theirs 丢弃），每 lane 解完显式按路径暂存并提交；冲突热点集中在装配层、policysettings 键目录、channeladmin 合同、admin 注册表/适配器/钩子与 i18n 文案。
>
> **2026-12-26 后置注记**：providercatalog 四端点 + 三步向导已落地并挂载 `channels-workspace`（`3453fc265` 等）；本文 2026-12-19 的「缺失 / 未接」为当时记录。

## 1. 集成总览

| # | lane | 分支 | 合并提交（主分支） | 状态 |
| --- | --- | --- | --- | --- |
| 1 | policy-runtime | `feat/admin-policy-runtime` | `121098aac` | 完成 |
| 2 | mail | `feat/admin-mail` | `ae8202eb1` | 完成（P0 闭环） |
| 3 | storage | `feat/admin-storage` | `65b892335` | 完成（P0；存量 S-01~S-08 部分闭环） |
| 4 | channels-models | `feat/admin-channels-models` | `50c16bd47` | 完成（P0；第二轮写面前端闭环） |
| 5 | logs-feedback | `feat/admin-logs-feedback` | `33fa3e799` | 完成（P0 日志读写闭环） |
| 6 | identity-access | `feat/admin-identity-access` | `021950b18` | 完成（后端闭环；前端读轴/account 写面/admin 用户目录写面接通） |
| 7 | payment-billing | `feat/admin-payment-billing` | `c65713b19` | 完成（读面/禁用写轴/批量核对/三条 CSV/affiliate 读面/钱包抽屉） |
| 8 | appearance-announcements | `feat/admin-appearance-announcements` | `7a0bf22e0` | 部分完成（后端 P1 闭环；公告/横幅写编辑器闭环；欢迎页门禁已接、路由落点切换后置） |
| — | 集成修复 | — | `2dd3c19b1` | fix(assembly)：邮件装配测试对齐 `wireMail` 新签名（policy 模块 + admin 授权闭包两参） |

## 2. 总体验收证据（集成后主 worktree 实跑）

### 2.1 后端

- `go build ./...` —— 通过，退出 0（无编译错误）。
- `go run ./scripts/arch --quiet` —— `arch: OK (0 findings...)`；输出中既有 advisory observe 行（既有子包导出计数咨询触发，非准入 findings），按口径允许。
- 域级窄测（`go test -race -count=1`，非 `./...`）：

  ```
  ./capability/assets/... ./capability/mail/... ./capability/identity/... ./capability/audit/...
  ./capability/logicalmodel/... ./capability/policysettings/... ./capability/announcements/...
  ./capability/channeladmin/... ./capability/payment/... ./capability/billing/...
  ./capability/affiliate/... ./capability/protocol/...
  ```

  全部 `ok`，退出 0。
- 装配与迁移：`go test -count=1 ./assembly/... ./migrations/...` —— 全部 `ok`（assembly 较慢，已耐心等待；首轮因 `wireMail` 签名变化导致测试夹具过期，已在 `2dd3c19b1` 对齐后重跑通过）。

### 2.2 前端

- `bun run i18n:gen` —— 重新生成成功；`bun run i18n:check` —— 注册表一致（**2504 keys × 2 locales**），退出 0。
- `bun run typecheck` —— `tsc --noEmit` 零诊断，退出 0。
- `bun run lint`（`node scripts/guard.mjs`）—— 通过，退出 0（仅既有 advisory 观测，无新增红线）。
- 窄测 `bun test --isolate src/capabilities src/app/adapters src/features/admin src/features/account` —— **190 pass / 0 fail**。
- `bun run build` —— `✓ built`，退出 0；产物 `web/dist/` 为构建产物，未纳入提交。

### 2.3 基线既有失败（非本轮引入，记录归属，不混入业务提交）

- `./cmd/export-agent-tool-schema`：`TestCommittedToolSchemaIsCurrent` —— `agent/harness/TOOL_SCHEMA.json` 生成物 stale。
- `./modules/canvas/node`：`TestDeclarationArtifactCurrent` —— node 声明生成物过期。
- 两处均为提交生成物 stale，本轮 diff 未触碰对应源码/生成物；由对应 owner 重新生成收口。
- 另：`assembly/pg_live_notify_retry_test.go` 在 `pg_live` tag 下存在基线编译缺口（`notifyGateway` 未实现 `payment/api.Gateway.Query`），基线 `742cee216` 即存在，与本轮改动无关；见 logs-feedback 报告 DEBT-PG-02。

## 3. 各 lane 改动摘要与测试证据

### 3.1 policy-runtime（`121098aac`）

- **改动**：复用既有 `policysettings`，新增不变量子包 `policy/`；五复合键 `runtime_policy`、`feature_availability`、`drawing_engine`、`response_interception`、`libtv` 进入构造期冻结的键目录 + 校验器 + fail-closed 读取器；公开 `GET /features`（仅投影公开安全布尔开关）；admin 注册表五组表单/适配器按 `policyKey` 映射（passthrough / interception / runtime_policy 整对象 JSON 互转）。
- **测试证据**：policy 包五复合键正反校验/默认值自校验/投影；module 读取器缺行/坏行 fail-closed；http 缺省/已配置/坏行/405/端口拒绝；SQLite 实库种子计数（种子默认键 9 行、`runtime_policy` 不播种、二次播种 0 行）；前端 adapters 19 pass、policysettings 能力包 6 pass；typecheck/lint/i18n/build 通过。
- **遗留债务**：D1 PG 实库未验证；D2 凭证类值（LibTV token / tldraw license key）不落库，待加密端口就位；D3 `runtime_policy` 旧仓 30+ 限额字段与 per-field 上下限未迁移；D4 公开投影子集待产品/安全复核；D5 基线生成物 stale（归属见 §2.3）。

### 3.2 mail（`ae8202eb1`）

- **改动**：`00054_mail.sql`（`mail_config` 单行配置表；`email_logs` 扩 `purpose/stage/reason/duration_ms/smtp_host`）；`config/` 不变量（Merge/脱敏投影/加密归一/启用态校验）；store 配置 upsert、日志动态筛选/分页/统计；模块测试信经真实 Sender 投递并写日志；HTTP `GET/PATCH /admin/settings/email`、`POST /admin/settings/email/test`、`GET /admin/email-logs`；前端 `capabilities/mail` 能力包 + admin 配置表单/日志页接线。
- **测试证据**：config 6 不变量用例；store SQLite 实库配置往返/日志写入/筛选分页统计；http 11 用例；前端 adapter 7 组用例；后端窄测/build/arch、前端 typecheck/窄测/lint/i18n/build 通过。
- **遗留债务**：D1 PG 未验证；D2 测试信限流为进程内 map（多实例可被绕过）；D3 SMTP 配置不随 DB 变更热重载；D4 配置密码明文落库（未静态加密）；D5 日志 `stage/smtp_host/duration_ms` 未由 sender 回填；D6 模板渲染层未做（P1）；D7 用户订阅/日报未做（P1）；D8 注册域名白名单后台表单未接线。

### 3.3 storage（`65b892335`）

- **改动**：infra 端口 `Verify` 往返自检；assets `TestPlatformStorage`/`ReadResourceAsAdmin` 与 `POST /assets/admin/storage/test`、`GET /assets/admin/resources/{id}/file`；启动期 env↔policysettings 双源一致性校验（不一致 fail-closed，缺持久化行以 env 为源不算冲突）；前端 `capabilities/assets` 补 `testPlatformStorage`/`readResourceFile`；admin 资源面板（统计卡/关键词·类型·位置筛选/分页/勾选批量删除/预览下载）与 `allow_user_s3` 开关。
- **测试证据**：Local/S3 Verify 单测；fake 补齐；后端窄测/build/arch、前端面板与适配器窄测、typecheck/lint/i18n/build 通过。
- **遗留债务**：S-01 真实 S3 端点未联调；S-02 Join 未升级真实 multipart；S-03 配置真源待裁决（双源启动期比对已落）；S-04 PG 未跑；S-05 前端未与真实后端联调；S-06 大对象整包 `[]byte` 未流式化；S-07 其余 provider 故障路径/SigV4 假端点未覆盖；S-08 其它 admin 配置端到端未接通。范围外：用户自带 OSS 面板、容量账本迁移、provider/status/bucket 筛选列、多供应商原生驱动与 CDN 签名、Range 流式读取。

### 3.4 channels-models（`50c16bd47`）

- **改动**：channeladmin 渠道聚合读/健康汇总/启停/渠道与模型排序/上游 fetch-import 合同与装配；logicalmodel 后台模型投影读面 `GET /admin/logical-models`；前端新建 `capabilities/channeladmin`、`capabilities/logicalmodel`；第二轮把启停/排序/上游拉取/导入在 admin 前端真正闭环。
- **测试证据**：`go build ./...`；arch 0 findings；channeladmin/logicalmodel 窄测 `ok`；protocol/assembly `ok`；SQLite 实库 `TestStore_SnapshotHealthToggleAndReorder`；前端 23 pass；typecheck/lint/i18n/build 通过。
- **遗留债务**：D1 PG 未验证；D2 上游 Probe 中立执行传输未接（`UpstreamProbe` 留 nil fail-closed，前端捕获 unavailable 如实呈现，不造假成功）；D3 新建渠道/模型、导出、重复检测、批量启停、健康明细下钻、行选择未接（registry 保持 `disabled`）；D4 protocol 目录读面未做（P3）；D5 providercatalog 向导/模拟/报价未接（P2）；D6 上游清单能力/协议字段推断未做。

### 3.5 logs-feedback（`33fa3e799`）

- **改动**：核实并补齐 `api_call_logs` 写链路（`assembly/calllog_recorder.go` best-effort 同步记录，不轮询/不起 goroutine/不重试，不阻断执行；6 处挂载）；channeladmin 调用日志管理读面（列表/详情/统计/CSV 导出），迁移 `00062_channeladmin.sql`；前端 admin logs 面板 + 详情抽屉接真实能力包。
- **测试证据**：写链路挂载测试；calllog store SQLite 实库；读面 http 用例；前端面板/适配器窄测；后端 build/arch、前端 typecheck/lint/i18n/build 通过。
- **遗留债务**：DEBT-FB-01 feedback 域空白（P1）；DEBT-DIAG-01 diagnostics 未建（P1）；DEBT-ANALYTICS-01 analytics 聚合大看板部分完成（2026-12-22 已补日志维度 KPI/趋势/模型·用户·失败/CSV 看板；任务·账本·活跃用户维度仍未建，P2）；DEBT-RECOVERY-01 失败任务恢复链路未做（P2）；DEBT-PG-01 PG 未验证；DEBT-PG-02 pg_live 装配测试基线编译缺口（归属 payment/assembly）。**已关闭（2026-12-22）**：DEBT-FILTER-01（渠道/能力等全筛选控件接入）、DEBT-MEDIA-01（日志媒体读时投影 + `/admin/api-logs/{id}/media` 预览下载）；证据见 `logs-feedback.md` §10。

### 3.6 identity-access（`021950b18`）

- **改动**：policysettings 访问策略键目录/校验/快照读取器（`require_email_on_register`、`require_verification_on_register`、`login_mode`、`agreement_title`、`agreement_content`、`linuxdo_enabled`、`linuxdo_oauth`）；identity 管理目录合同与 HTTP 面（`GET/POST /admin/users`、`GET /admin/users/{id}`、`PATCH /admin/users/{id}`、`POST /admin/users/{id}/disable`、`POST /admin/users/bulk-disable`）；分组读轴 `GET /admin/user-groups`；audit 台账筛选扩展与登录事件写线；前端 admin 用户目录管理面（新建/编辑/停用/批量停用/详情抽屉）与 account 写面接通。
- **测试证据**：policysettings/identity/audit 窄测与 SQLite 实库；http 注册流/admin 目录用例；前端写端口/适配器/目录面板窄测；typecheck/lint/i18n/build 通过。
- **遗留债务**：D-IA-01 PG 未验证；D-IA-10 列表仅搜索框 + 单页 20 条，无角色/状态/分组下拉筛选与分页控件，详情抽屉账本/存储/任务/审计子页签未接；D-IA-03 `saveAccess` 不传 `expectedRevision`（访问设置多键保存无 per-key 乐观锁）；D-IA-04 audit 指纹字段走 `metadata_json LIKE` 子串匹配；D-IA-05 事件写线未记录 IP/UA/SessionRef；D-IA-06 登录日志是否独立 `/admin/login-logs` 路由未裁决；D-IA-07 分组写面/编辑器未接；D-IA-08 account 偏好/模型默认/提示词模板/Agent 记忆/反馈/诊断导出仍 fallback；D-IA-09 Linux.do 上游真实 OAuth 联调不在本轮。

### 3.7 payment-billing（`c65713b19`）

- **改动**：billing 兑换码批次/单码禁用 + 订单 admin 读 + 批量核对（`00063_billing.sql`）；payment 三条扩展 CSV 导出（orders / runs / items）；affiliate 概览/邀请人/本人返佣读面；前端三能力包 + admin 装配翻译 + ReferralPage 真实适配器 + account 钱包余额/流水面板 + 对账批次明细抽屉 + 禁用二次确认弹窗。
- **测试证据**：billing/payment/affiliate 三能力 SQLite 实库窄测；contracttest 形状断言（OrderManager 15、AdminRead 5）；前端 adapter/抽屉/钱包窄测；后端 build/arch、前端 typecheck/lint/i18n/build 通过。
- **遗留债务**：4.1 钱包流水仅首屏 20 条，未做“加载更多”分页；4.2 对账明细/导出边界（items 导出是否带 result 筛选、列名/文件名/空态回执形态）待裁决；4.3 兑换码批次新建写面未建（按钮 disabled）；4.4 批量核对上限/部分成功回执形态、affiliate 枚举与字段映射待裁决；4.5 手工对账/批量核对前端确认弹窗与后端互斥/同事务审计逐条对齐。`00064_payment.sql`、`00065_affiliate.sql` 未占用（无 schema 变更）。

### 3.8 appearance-announcements（`7a0bf22e0`）

- **改动**：policysettings 新增 `site_appearance`、`welcome.enabled` 键目录与公开读轴；新建 `capability/announcements`（公告 + 已读 + 横幅，迁移 `00066_announcements.sql`、`00067_announcements.sql`，三表 ownership=announcements）；公开/登录/管理三轴 HTTP；前端 `capabilities/announcements` 适配器（读 + 写六轴）、外观表单接 `site_appearance` 键、公告/横幅列表与新建/编辑/关闭/删除弹窗表单、欢迎页门禁公开读轴（fail-closed）。
- **测试证据**：announcements 包合同/store/http 窄测；policysettings 外观/欢迎读取器测试；前端 adapter 与弹窗窄测；集成后 typecheck/lint/i18n:check/窄测/build 通过。
- **遗留债务**：D1 PG 未验证；D2 公告/横幅写编辑器主链路闭环，素材选择器与分段样式后置；D3 前台消费端未接；D4 欢迎页门禁公开读轴已接，路由落点切换后置；D5 外观素材字段与部分外观投影未暴露；D6 灵感上新（inspiration）整域后置；D7 旧仓 Live2D / Avatar Bundle 素材路径未核实。

## 4. 共享文件冲突处理记录

- **`backend/assembly/slice1.go`（及 workbench*.go、announcements.go、calllog_recorder.go）**：保留所有 lane 的路由挂载与装配注入；`wireMail` 签名统一为 `(deps, dialect, now, newID, policyModule, authorizeAdmin)` 返回 `(mailModule, mailHandler, err)`；`wireIdentity` 注入 Policy/Audit/Admin；`wireAnnouncements(db, dialect, now, newID, auth, auditModule)`（无 authorizeAdmin，AdminActor 闭包内部用 `adminActor(auth)`）；identityModule 先声明后赋值、auth 捕获指针延迟解析；announcements 块位于 mail 之后、identity 赋值之前。
- **`backend/capability/policysettings/api/contract.go`、`module.go`**：内置键目录取并集。baseline 5 个带默认值 + policy-runtime 4 个（`feature_availability`/`drawing_engine`/`response_interception`/`libtv`；`runtime_policy` 无默认）+ identity 6 个（`require_email_on_register`/`require_verification_on_register`/`login_mode`/`agreement_title`/`agreement_content`/`linuxdo_enabled`；`linuxdo_oauth` 无默认）+ appearance 2 个（`site_appearance` 无默认；`welcome.enabled` 默认 false）。**带 seed 默认值的内置键总数 = 16；含 3 个 S2 自定义键默认值 = 19**。对应测试断言已同步：`module_test.go` 三处（16/19/16）、`store/module_sqlite_test.go` 两处（inserted 16、countRows 16）。键名无冲突；custom 不覆盖 built-in；内置目录规格完整。
- **`backend/capability/channeladmin/**`（channels-models 与 logs-feedback 双改）**：合并 Directory/Admin/Store 扩展（渠道/模型/健康/启停/排序/fetch-import/probe）与 calllog 写/读面（`InsertCallLog` + `CallLogAdminRead` 列表/详情/统计/导出）；错误类型统一 `ChannelAdminError`/`ChannelAdminErrorCode`。
- **`backend/migrations/ownership.txt`**：取并集，00051–00067 各表 owner 与迁移前缀一致；迁移纯新增无号段冲突：00054 mail、00062 channeladmin、00063 billing、00066/00067 announcements；00064/00065 未占用。
- **`web/src/features/admin/model/configs/registry.ts`**：各条目字段/动作/`policyKey`/disabled 状态取并集；未接项保持 `disabled: true` 占位，不留“按钮存在但永远 fallback”的假接线。
- **`web/src/app/adapters/admin-capability-ports.ts`**：`createAdminCapabilityPorts` 最终 10 参：`policySettings, identityAdmin, audit, groups, assetsAdmin, affiliate, mail, channelAdmin, announcements, fallback`。类型裁剪：identityAdmin 取用户目录方法、audit 取 `list`、groups 取 `listGroups`、mail 取配置/测试信/日志、channelAdmin 合并渠道/模型与调用日志读轴、announcements 取公告/横幅八方法；`fallback` 实参当前传 `paymentPorts`（其链 `createPaymentAdminPorts → createBillingAdminPorts → module.createUnavailableAdminPorts()` 已落 unavailable 回退）。所有调用点（`route-modules.ts`、`adapters.test.ts` 夹具）已同步。
- **`web/src/app/routes/route-modules.ts`**：AdminPage `Promise.all` 扩展为 11 个 runtime：policysettings/assets/affiliate/announcements/payment/billing/identity/audit/logicalmodel/mail/channeladmin；runtime 导出名 `appPolicySettingsAdapter`、`appAssetsAdapter`、`appAffiliateAdapter`、`appAnnouncementsAdapter`、`appPaymentAdapter`、`appBillingAdapter`、`appIdentityAdapter`、`appAuditAdapter`、`appLogicalModelAdapter`、`appMailAdapter`、`appChannelAdminAdapter`。
- **`web/src/app/adapters/unavailable-ports.ts`**：已由真实 adapter 覆盖的轴移除回退，回退仅保留确实未接通轴。
- **`web/src/capabilities/channeladmin`、`web/src/capabilities/logicalmodel`**：两 lane 各自新建的同名能力包 union 合并；`channeladmin` 含渠道/模型/写轴 + 调用日志读轴；`logicalmodel` 含模型投影读轴 `GET /admin/logical-models` 与分组读轴 `GET /admin/user-groups`，adapter 返回对象同时实现两接口。
- **admin 域 hooks/types/ports/shell/actions**：合并公告/横幅/确认弹窗态与提交方法；`triggerAction` 签名 `(action: ConfigAction | ConfigRowAction, row?: AdminRow | null)`；行内动作按意图分流——渠道/模型写轴走 `triggerRowAction`，公告/横幅/关闭/删除走 `triggerAction(action, row)`；HEAD 既有能力（导入/启停/探测/排序/拉取/导出/测试信/禁用批次与单码/存储自检/资源读取）全部保留。
- **i18n**：`messages/zh-CN.ts`、`en-US.ts` 文案取并集（移除废弃的 `admin.field.seo`/`admin.field.skinTheme` 旧键）；`generated/registry.ts` 不手改，解冲突后统一 `bun run i18n:gen` 重新生成，再 `i18n:check` 通过。

## 5. 未验证债务（如实登记，不得宣称已通过）

- **PostgreSQL 实库未验证**：本机 `BASHART_TEST_PG_DSN` 未设置；所有 SQL/store/迁移路径仅经 SQLite 实库测试覆盖。`pg_live` 用例保持可编译（`go vet -tags pg_live` 编译通过），但未跑 PG live 用例。退出条件：在带 PG DSN 的环境跑通 `pg_live` 用例并核对方言差异（布尔、占位重绑、日期比较、部分唯一索引）。
- **浏览器端到端联调未做**：前端仅单测（注入 fetch / 假适配），未与真实后端同起走查表单读写/revision 冲突/列表筛选分页/删除仲裁/禁用回执。
- 各 lane 域级细项债务见 §3 与对应 lane 报告，不重复搬运。

## 6. 明确未做 / 后置项（范围排除与后续波次）

- **agent / skill 相关**：调度配置、Worker 状态、联网搜索、默认技能、Agent 记忆、prompts/提示词模板/偏好；09 全部；workbench/ecommerce/drama 消费业务包重做；ecommerce 后台配置页。
- **02 ARK 私域素材库**：未立新 capability、未接上游适配。
- **07 灵感上新（inspiration）**：整域后置。
- **10 analytics 聚合大看板、diagnostics 诊断包、feedback 收件箱、失败任务恢复链路**：P1/P2，保持空态占位。
- **03 providercatalog 向导、模型模拟、报价**：P2 未接。
- **运维面**：system-update、system-performance（observability 快照/缓存清理）、RunningHub 协议与拉取、agent_web_search 键。
- **存储后置**：用户自带 OSS 面板、容量账本迁移、多供应商原生驱动与 CDN 签名、大对象流式读取。
- **支付后置**：兑换码批次新建写面、商品/渠道配置/支付设置管理面、商品目录 CRUD。
- **身份后置**：分组编辑器、详情跨域子页签、登录日志独立路由裁决、Linux.do 真实 OAuth 联调。
- **公告/外观后置**：素材选择器与标题分段样式、前台消费端、外观素材字段与部分投影、灵感条目。

## 7. 收尾核对口径

- 未跟踪禁提交：`.codegraph/`、`web/dist/`（构建产物）；提交均显式按路径暂存，未使用 `git add -A` / `git add .`。
- 未为过闸删除测试、放宽断言或 `t.Skip`。
- 8 份 lane 报告与 `_common-brief.md` 随本报告纳入 docs 提交；本目录材料只读留档。
