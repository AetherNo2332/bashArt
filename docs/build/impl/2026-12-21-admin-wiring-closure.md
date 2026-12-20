# 2026-12-21 · admin 接线收口（PR #45 Draft）

- 分支：`feat/admin-wiring-closure`，基线 `origin/main@d032bab8d`（未包含未合入的 PR #44 `fix/home-v2-ui-polish-v2`）。
- 对照报告：`docs/build/impl/2026-12-19-admin-settings-wiring/README.md`（2026-12-19 快照；本文件给出 2026-12-21 当前状态）。
- 执行口径：2026-12-21 todo 裁决中 **A（立即修）/ B（本轮收口）** 的项；C（后置）与 D（不做）未纳入本批。

## 一、已完成（A：回归 / 数据安全 / 功能损坏）

- **allow_user_s3 保存形状**：admin adapter 的 mapper 改为发送标量 JSON bool（后端 `kindBool`），补读/写与 expectedRevision 窄测。
- **users 编辑清空 `is_promoter`**：identity `AdminUserUpdateRequest.IsPromoter` 改 `*bool`（省略不变），前端 `userToRow` 投影真实值、编辑表单用真实初值。
- **user-groups 编辑覆盖**：弹窗按打开/切换行重置；补齐 badge / sort / model_overrides / 渠道授权字段与 `GET /admin/user-groups/{id}/channels` 读轴（PUT 原有）；`code` 创建后不可改（后端拒绝 + 前端只读）。
- **saveAccess Linux.do secret**：GET 永不回显 `client_secret`（仅 `has_client_secret`）；保存留空保留已存 secret，非空才替换；前端新增 password 型 Client Secret 字段；无任何 Linux.do 字段/secret 时不写 `linuxdo_oauth`。secret 仍以明文存于 policysettings 行内（未做通用凭据加密，见遗留）。
- **mail_config.password 加密落库**：新增 `foundation/credential`（AES-256-GCM，`enc:v1:` 前缀）；`BASHART_CREDENTIAL_KEY` 必填 64 hex；旧明文行首次读取原地 re-encrypt；无 key/密文损坏 fail-closed。
- **兑换码明文存储（D-BILL-02）**：迁移 `00072_billing.sql` 改 `code_hash`（域分隔 SHA-256）+ `code_suffix`，删除 `code` 列；领取/禁用按 hash；明细只回显后缀；创建响应 `Codes` 仍一次性明文。
- **taskCenterEnabled 回归**：`/tasks` 加 `RequireFeature`；顶栏按已接 feature flags 过滤（shortDrama / image / video workbench / tasks）；未落地壳域不新增假门控。
- **brandName 外壳消费回归**：顶栏 / 页脚 `appearance.brandName.trim() || i18n`。
- **日志 CSV 截断**：channeladmin 导出改全量循环分页/流式（200/页，受 context 取消）；顺带修正 `CallLogs` SQL 缺 `LIMIT/OFFSET` 的基线缺陷。
- **login-logs 默认过滤**：默认只查登录/登出/OAuth/注册相关 action；`use-admin-data` 传 page/pageSize/result/from/to。identity 登录/登出/注册/OAuth 事件 metadata 新增 `ip`/`user_agent`（≤512B）/`session_ref`（仅取 RemoteAddr，不信任可伪造头）。
- **批量停用失败**：补 try/catch、分类提示、失败保留选择与弹窗。
- **account adapter configured:false**：所有 feature flag 全部 false（fail-closed）。
- **runtime_policy 可初始写入**：`DefaultRuntimePolicy()` 四组空对象；`builtinKeySpecs` 给 `KeyRuntimePolicy` 加 Default（seed 由 14→15 行）；registry 移除 `gap:'capability'`，JSON 字段 required。
- **SEO meta**：`index.html` 补 description/keywords 默认 meta；provider 缺失节点时创建；seoTitle→title、brandName 仅回退。

## 二、已完成（B：本轮收口）

- **B1** users role/status/group 筛选 + 分页 UI；**B2** admin PATCH 三态语义（省略=不变；display_name/user_group 传空串清空；role/status 不可空；is_promoter 省略不变）；**B3** login 事件指纹（见上）。
- **B4** email_logs 真实回填 `stage`/`duration_ms`/`smtp_host`（delivery），前端 adapter 映射与列补齐；**B5** 持久化 `mail_config` 成为运行时 SMTP 真源（逐次 Deliver 读取、enabled 门控、保存即生效；`BASHART_SMTP_*` 降级为一次性引导默认）。
- **B6** Linux.do 运行时 provider：identity `oauth` 增加 `ProviderSource`，每次 Start/Exchange 从 policysettings 解析 `linuxdo_oauth`；`client_auth_method` 支持 `client_secret_post`/`client_secret_basic`（Basic 按 RFC 6749 §2.3.1 form-urlencode）；`/public` 之外 structs 不带 secret。
- **B7** logs 筛选（status/model/user/keyword/from/to）与分页（query 提升至 AdminShell、Stats 与列表同 query）；**B8** channel health 摘要接线（读时聚合，只读一次、无轮询）；**B9** models 排序列（同时修跨渠道 reorder id 与行内动作文案 bug）。
- **B10** assets admin 筛选：`state/trashed/sort/project_id/canvas_id/scope_type/scope_id/user_id` 全量透传 + 面板表单、加载失败/scope 不完整处理与分页。
- **B11** 跨域 `RefChecker`：删除 `noReferences{}`；assembly `resourceReferences` 组合 canvas + drama 只读投影并在 deletions 中 fail-closed 生效（canvas：活节点 `runtime.outputs[].assetId`；drama：bindings/cuts/export artifacts/job pinned refs/package manifest zip/source id）。
- **B12** 新增 admin `billing-auto-refund` 表单（`auto_refund_enabled`，标量 bool + CAS）。**B13** 新增 `referral-settings` 表单（`affiliate.enabled/mode/rate_bps`，逐键 CAS；点号 key 经通用 `/admin/settings/{key}`）；原 referral 佣金列表保留。
- **B14** 批次级 `redeem_batches.expires_at`（RFC3339 UTC、将来时间、NULL=永不过期）；领取原子 UPDATE 内置过期条件，过期 409 `billing.redeem_code_expired`；前端批次创建/明细展示。
- **B16** task `GET /api/tasks/{id}/logs`（分页默认 50 上限 200）与 `GET /api/tasks/{id}/provider-query`（仅本地快照，`source=local_task_snapshot`）；task 能力包/前端 tasks 接通 logs/queryProvider。**B17** agent 会话只读端点 `GET /agent/sessions/{sid}/messages|context|trace`（Node 管理面，经 `/agent/*` 网关），前端 `openSession` 接真实消息/context/trace。
- **B18** workbench admin tools 前端接线：`capabilities/workbench.listAdminTools` GET `/api/workbench/admin/tools`；admin `listWorkbenchTools` 映射；清 `B-05` gap。**B19** site_appearance 剩余消费：logoLight/logoDark（按主题写 `--bc-brand-logo`）、icpEnabled/icpNumber 页脚、loginAutoplay（BrandStage 显式 opt-in，默认 false，preload=none）；`brandSlug` 从 admin 表单/contracts/adapter 与后端 PublicAppearance 全部移除。
- **B20** announcements / banners 乐观锁：PATCH 公告、close 公告、PUT 横幅必须带正数 `expected_revision`；store 条件更新（`WHERE id=? AND revision=?`/close 含 active），冲突 409 `announcements.conflict`；前端全部调用点传行内 revision 并展示冲突提示。
- **B21** 删除 `/public/welcome` 孤立读轴（后端 route/reader、前端 `welcomeEnabled` 端口/装配）；欢迎门禁只读 `/features` 的 `welcomeEnabled`。

## 三、未完成（本 PR 明确不宣称完成）

- **B15 task 真正 requeue：未实现**。`POST /api/tasks/{id}/retry` 仍是授权门禁（本轮还收紧：仅 in-flight `reserved/running` 订单可作重试基础，`settled/uncertain` 返回 `ErrRetryCapUnavailable`）。阻塞证据：billing 订单状态机无 re-arm 边；task 与 billing 无共享事务/退款栅栏；`task_idempotency` 每任务唯一、无 attempt 合同。设计建议（下一批）：billing 增加 `PrepareRetry` 同事务原语 + task `task_attempts`/`task_retry_requests` 迁移 + CAS failed→queued 且 epoch 失效旧 lease。
- **B22 PostgreSQL live：未验证**。环境无 `BASHART_TEST_PG_DSN`、Docker daemon 不可用；所有新 SQL/迁移只做 SQLite 实库 + `pg_live` 编译确认。billing 新增了 `TestPG_Live_RedeemCodeHashAndExpiry`，refchecker 在既有 canvas/drama pg_live 测试补投影断言，均未实跑；`migrations/migrations.go` 改为「先写 ledger 再执行 DDL」的同事务顺序（修 00072 DROP COLUMN 并发启动问题）也只经 SQLite 并发测试验证。
- **其它未纳入（C/D 裁决）**：task media recover；overview analytics；system-update；system-performance；feedbacks；ark-private-assets；assets 上传/媒体 probe 装配、文件夹 rename/move/delete、scope UI；渠道 export/probe、批量渠道操作、复制渠道、providercatalog；CreditPolicy；billing quote HTTP；D-BILL-03 勾选 UX；wallet 流水分页；runtime_policy 其余字段；response_interception 其余出口；tldraw 本体/license；allow_user_s3 运行时消费；用户硬删除/独立解锁（不做）；logs 媒体下载（不做）；支付商品目录 CRUD（不做）；LibTV 恢复（不做，已退役）。

## 四、行为 / 契约变化（部署需知）

- **新必填 env `BASHART_CREDENTIAL_KEY`**（64 hex）。`BASHART_SMTP_*` 仅首次引导；已有 `mail_config` 行时改 env 不再生效，改后台配置。`mail_config.password` 密文落库；更换 key 会导致旧密文无法解密（当前无轮换）。
- **迁移 `00072_billing.sql`**：drop `redeem_codes.code`，加 `code_hash`/`code_suffix`/`redeem_batches.expires_at`；迁移前旧兑换码不回填（greenfield，fail closed）。
- **公告/横幅 API 收紧**：PATCH 公告、close 公告、PUT 横幅必须带 `expected_revision`（缺失/非正 400）；旧版本冲突 409。
- **admin users PATCH**：字段可选三态；不再用 PUT（此前已统一 PATCH，本轮语义明确）。`role` 同时接受 `user`/`member`/`admin` 原样保存（权限映射既有不一致未改）。
- **新增/变更响应**：`RedeemCode.Code` → `CodeSuffix`；`RedeemBatch.Codes` 仅创建响应有明文；`context`/`trace` 为真实可测数据（`measured:false`/字段缺席，不伪造 0）；task logs 目前**无写入者**（`task_logs` 表此前迁移已有，但执行链尚无人写日志 → 端点可调用、通常为空页）。
- **`/public/welcome` 删除**；`brand_slug` 从 policy/appearance 契约删除；runtime_policy 默认 seed 行出现。

## 五、验证证据（integration worktree `admin-wiring-closure` @ 完成后）

- `cd backend && go build ./...` → exit 0；`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`。
- `go test -count=1`（改动相关包）：capability/{policysettings,identity,mail,billing,announcements,channeladmin,logicalmodel,task}/...、migrations/...、foundation/{credential,mail}、cmd/server/...、modules/canvas、modules/canvas/{resourceref,store,internal/archguard}、modules/drama/... → **全部 ok**；`go test -count=1 ./assembly` → `ok bashart/backend/assembly 125.123s`。
- `cd web`：`bun run typecheck` exit 0；`bun run i18n:check` 2865 keys × 2 一致；`bun run guard` 通过（965 文件）；`bun run build` ✓；`bun run size` B1/B2/B3 全部通过。
- 定向 bun test（单独运行避免既有跨文件 DOM 隔离问题）：`src/features/admin` 118 pass；`src/app/adapters` 127 pass；`src/capabilities + app/layout + route-guards + public-settings-provider + brand-stage + home-footer + tasks + agent` 423 pass。**admin + adapters 同次运行有 20 个既有跨文件隔离失败**（同类文件单独运行均全绿；前序 lane 报告也有 full-suite 基线失败），未修改测试基础设施。
- agent：`npm run typecheck` / `npm run build` 通过；`node --test` 四个文件 30/30 pass。
- **未运行**：PostgreSQL live（无 DSN）、浏览器 E2E（按 AGENTS §1.3 不做）、全量 `go test ./...`（已知既有 `modules/canvas/surface/http` fakeTasks 缺 ListTasks 编译失败为基线问题，不在本 diff）。