# 验证日志

按阶段记录实际执行的命令、退出状态和结论。未执行的项单独列出原因，不写成通过。机读日志在 `.local/studio-world-model-evidence/logs/`（Git 忽略）。本文件随阶段推进追加，不覆盖历史结论。

## 阶段状态

| 阶段 | 状态 | 说明 |
| --- | --- | --- |
| P0 来源与基线冻结 | 完成（含 2 项继承失败登记） | 见下 |
| P1 数据模型与迁移 | 部分完成 | 二开 5 项已落地并验证；上游 12 项、yingce 账本、PostgreSQL 与 v110 升级路径未完成 |
| P2 最小完整链路 | 进行中 | 后端三类失败已有用例并通过；页面/路由对照已产出；前端页面壳与主题未开始 |
| P3 商业/认证/审核/账务 | 进行中 | 供应商账单对账已落地（表 v115 + 服务 + 2 个接口 + 测试）；邀请/计价/会员/审核未开始 |
| P4 画布特色/插件/技能 | 未开始 | |
| P5 世界预演融合与编排 | 未开始 | |
| P6 真实数据迁移与演练 | 副本已恢复并对照结构 | 172 张表与目标 193 张的差异已核对；仍缺引用完整性、账务对齐与中断续跑演练 |
| P7 发布候选验收 | 未开始 | |

## P0

工作区：`previs-world-4ai/.local/worktrees/studio-world-model-port`，分支 `codex/studio-world-model-port`，基线 `0fa00589e412964f0d67a8dc9e585f453d56f51f`。工作区创建时无已跟踪修改。

| # | 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- | --- |
| P0-1 | 远端 refs 核对 | `git ls-remote canvas4ai world-model main` | 0 | `world-model` = `0fa00589e`（与交接一致），`main` = `036b9190e` |
| P0-2 | 隔离工作区创建 | `git worktree add ... -b codex/studio-world-model-port 0fa00589e` | 0 | 新分支指向固定 SHA，未触碰主工作区 |
| P0-3 | 官方基线复现（v1.8.6） | `zip_vs_tag.py --tree v1.8.6` | 0 | 6171 相同 / 461 修改 / 2028 新增 / 1 删除，与交付方自述完全一致 |
| P0-4 | 基线反向校验（v1.8.7） | `zip_vs_tag.py --tree v1.8.7` | 0 | 5865 / 767 / 2028 / 80，与自述「767 改 / 80 缺失」一致 → 基线确为 v1.8.6 |
| P0-5 | 三组差异分类 | `three_way.py` | 0 | 11 965 条路径分类完成，见 `source-baseline.md` §5.3 |
| P0-6 | 迁移账本三方对照 | `migrations.py` | 0 | 官方 103/v105 + yingce 4；Studio 108/v110 + yingce 4；目标 94/v110、无 yingce |
| P0-7 | OpenAPI 差异 | `openapi_paths.py` ×2 | 0 | 官方↔Studio 218/218 全同；官方↔目标 140 共享 / 78 仅官方 / 127 仅目标 |
| P0-8 | 路由片段差异 | `route_diff.py` ×2 | 0 | 官方↔Studio 682/710，仅 Studio 28；官方↔目标 593 共享 / 89 仅官方 / 67 仅目标 |
| P0-9 | 功能矩阵生成与路径校验 | `feature_matrix.py` | 0 | 53 行，全部 source/target 路径按真实文件系统校验通过 |
| P0-10 | 后端编译 | `cd backend && go build ./...` | 0 | 通过 |
| P0-11 | 前端依赖 | `cd web && bun install --frozen-lockfile` | 0 | 1450 包，139s |
| P0-12 | 前端类型检查 | `cd web && bun run typecheck` | 0 | 通过 |
| P0-13 | 前端构建 | `cd web && bun run build` | 0 | 通过 |
| P0-14 | 架构守卫 | `cd backend && go test -count=1 ./internal/architecture` | **1** | **继承失败**：22 处超基线，见下 |
| P0-15 | gofmt | `cd backend && gofmt -l .` | 0 | 报 2164 个文件，**经抽样确认为 CRLF 检出产物，非分支缺陷**，见下 |
| P0-16 | 后端全量测试 | `cd backend && go test ./...` | 见下 | 见下 |
| P0-17 | 验证计划 | `bun scripts/verify-before-push.mjs --base 0fa00589e --mode full --plan-only` | 0 | 计划含 web/后端四片/gofmt/vet/架构基线/工具合同/agent/docs/部署命令/真实 smoke |

### P0-14 架构守卫：继承失败（22 处）

在**没有任何本地改动**的工作区上执行即失败。失败分布：`complexity>20` 12 处、`func>120 行` 8 处、`file>600 行` 2 处，全部位于 `backend/internal/app/cloud_agent_previs_*.go`、`cloud_agent_pi_checkpoint.go`。

典型：`cloud_agent_previs_mutation.go:cloudAgentPrevisApplyObjectPatch:complexity` 实测 91，`baseline.json` 冻结值 61；`...:cloudAgentPrevisApplyPatchOperation:lines` 实测 502，冻结 405；`cloud_agent_previs_mutation.go` 文件 2134 行，冻结 1701。

结论：**这是 world-model 分支自身已经红的门禁**，不是本次改动引起。本轮不通过修改 `baseline.json` 掩盖，也不会把新代码的违规登记为基线；新增代码必须落在上限内（600 行/文件、120 行/函数、复杂度 20）。完整输出：`logs/architecture.log`。

### P0-15 gofmt：CRLF 检出产物

`gofmt -l .` 在 `core.autocrlf=true` 的工作区报告 2164 个文件。抽样 60 个文件做 CRLF→LF 归一后用 `gofmt -l` 复检：**60/60 干净**。同时 `git status` 干净、`git hash-object` 与 HEAD blob 一致，说明只是检出表示差异，CI（Linux/LF）不受影响。

结论：本地不能把 `gofmt -l` 直接当作格式化证据。后续改动的格式化结论以「归一后 gofmt 干净」为准，并在推送前由 `verify-before-push.mjs` 在干净检出上复验。

### P0-16 后端全量测试

见「P1」前的补充记录（本轮执行时间较长，结果写在本节末尾的「后端全量测试结果」）。

### P0 未执行项

| 项 | 原因 |
| --- | --- |
| 真实 Studio UI 截图基线（首页/创作台/画布/Agent/作品查看器/后台/移动端） | 需要运行 Studio 全栈（数据库、渠道、账号）与真实浏览器会话；本轮无启动授权，也没有可用账号/渠道。不伪造截图 |
| Chrome E2E（`test:previs:e2e`） | 需要安装浏览器与预演台依赖；留到 P5 |
| `agent/` Worker 测试（`npm ci --ignore-scripts && npm test`） | 留到 P2（Agent 链路阶段） |
| 真实模型渠道验收 | 无渠道凭据，未授权外发 |
| 真实支付/短信/支付宝/微信外发 | 未授权外发 |
| 真实 Studio 数据库副本 | 无可访问副本；P6 阻塞 |
| `docs/` 站点构建 | 本轮未改文档站内容，留到文档同步时执行 |

## P1

本轮完成「二开 5 项迁移 + 模型」以及对应的空库/重入/归一验证；上游缺口 12 项与 yingce 账本未开始（原因见 `api-data-map.md` §7）。

### 实现

| 文件 | 作用 |
| --- | --- |
| `backend/internal/model/models_studio_port.go` | 7 个二开模型 + `UserPricingTierStandard/SpecialInvited`、`NormalizeUserPricingTier`、`MembershipRank` |
| `backend/internal/model/models_identity.go` | `User.PricingTier` |
| `backend/internal/model/models_finance.go` | `BillingOrder.PricingTier` |
| `backend/internal/model/models_project.go` | `Resource.ModerationBlocked` / `EvidenceHeld` |
| `backend/internal/database/migrations_zzzz_studio_port.go` | v111–v115 五个迁移；文件名保证 append 顺序在 `migrations_zzz_agent_wake.go` 之后 |
| `backend/internal/database/migrations.go` | `CurrentSchemaVersion` 110 → 115 |
| `backend/internal/database/migrations_zzzz_studio_port_test.go` | 建表/列/索引、迁移重入、历史行归一、历史资源不隔离 |
| `docs/content/docs/backend/backend-database.mdx` | 新增 Schema 111–115 说明 |

设计取舍（与 Studio 交付的差异，均有理由）：

- Studio 的 v72 顺带 AutoMigrate `TopupProduct`/`PaymentOrder`；本仓库这两张表由 v5 建立，v111 只建会员两表，不重复迁移。
- `migrateStudioSpecialInvitedPricing` 增加「表不存在则跳过」：Studio 版假定表已存在，移植后要先在部分升级库与空库上安全。
- 版本号从 v111 起，不是因为 Studio 用 v72，而是本仓库 v72–v110 已被上游/ fork 占用；改名与改号都记在 `api-data-map.md` §2/§7。

### 验证

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| 新迁移专项 | `go test -count=1 -run "TestStudio|TestCurrentSchemaVersion" ./internal/database` | 0 | 通过 |
| database 全包 | `go test -count=1 ./internal/database` | 0 | ok 31.0s |
| 受影响包 | `go test -count=1 ./internal/model ./internal/auth ./internal/handler ./internal/repository` | 0 | 全部 ok（handler 146.8s、repository 24.6s） |
| 架构守卫回归 | `go test -count=1 ./internal/architecture` | 1 | 22 处与基线**完全相同**，无新增；详见下条 |
| 新文件格式化 | `gofmt -l` 三个新文件 | 0 | 干净 |

过程中发现并修正的两处真实问题：

1. `init()` 的 append 顺序按文件名排序：`migrations_studio_port.go` 排在 `migrations_upstream_november.go` 之前，导致 v111–v115 插在 v86 前面、`TestCurrentSchemaVersionMatchesMigrationPlan` 报「版本不是严格递增」。改名为 `migrations_zzzz_studio_port.go` 后修正。
2. 给 `migrations.go` 加一行注释让该文件从 964 涨到 965 行，触发架构守卫的 `file_lines` 上限（冻结值 964）。改为在原注释行内补充信息，保持 964 行，守卫回到与基线一致的 22 处。

一次 flake：首次并行运行 `./internal/auth` 时报 FAIL（日志中只有 GORM 的 record not found，没有 `--- FAIL` 行），单独重跑与四包重跑均通过。按「同一失败三次才停」的规则继续，未做代码改动。

### 已有库升级与账本校验（补齐 P1 剩余验收）

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| 升级与篡改专项 | `go test -count=1 -run "TestStudioPort" ./internal/database` | 0 | 6 个用例通过 |
| database 全包 | `go test -count=1 ./internal/database` | 0 | ok 25.3s |

- `TestStudioPortUpgradesExistingV110Database`：先把库推到 v110（复用生产迁移函数与账本记录，不伪造结构），再跑完整 `MigrateSchema`。断言只新增 5 条记录、每条 name/checksum 与计划一致、`pricing_tier=''` 的历史用户被归一到 `standard`、历史资源行保留。
- `TestStudioPortRejectsTamperedLedger`：把已应用迁移的 checksum 改掉后升级必须失败（错误含「校验和不一致」），整条事务回滚，库停在 v110，且不留下任何 v111–v115 记录。
- 过程中发现：fork 账本 **v102–v107 未使用**（没有对应迁移条目），所以「最大版本 110」不等于 110 条迁移，也不能用版本号间距推断缺口。这也是上游缺口按名字比对、而不是按版本号比对的原因之一。
- `ReadSchemaStatus` 只在当前版本等于程序期望时逐项校验；版本落后时它只报告差异。因此「账本被改但版本落后」这类情况由 `MigrateSchema` 拦截，不能只依赖状态查询。

### P1 未覆盖

- `go test ./...` 单进程跑 `internal/app` 会在 10 分钟默认超时被 panic 中断（CI 用 4 片 shard）；本轮用 `scripts/go-test-shard.mjs 1..4` 另行取证，结果见下。
- PostgreSQL 路径未验证：本机无 DSN，迁移在 PostgreSQL 上的 `ALTER TABLE`/唯一索引行为留到有依赖的环境。
- 「已有 world-model v110 库升级到 v115」只用程序自建的 v110 状态验证（见上节），未用真实 v110 库快照；真实快照升级留到 P6 或拿到备份时补测。
- 上游缺口 12 个迁移与 yingce 独立账本未实现。

### 迁移工具：只读来源探测（inspect）

新增包 `backend/internal/studiomigration`（架构角色登记为 `domain`）。只实现 inspect；plan/import/verify 与 `cmd/migrate-studio` 未实现。

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| inspect 专项 | `go test -count=1 ./internal/studiomigration` | 0 | 7 个用例通过 |
| 架构守卫 | `go test -count=1 ./internal/architecture` | 1 | 仍为 22 处，与基线一致；新包分类通过 |

用例覆盖：Studio 指纹 + 完整素材账本通过；world-model 指纹拒绝；**最大版本同为 110 但历史不同**必须判为未知并拒绝；素材账本缺失拒绝；主账本缺失拒绝；Studio 某一项名字不符给出 `unexpected_migration`；Studio 版本不全给出 `incomplete_ledger`。

判定规则用指纹而不是版本号，理由见 `api-data-map.md` §8。

## P2

### 后端门禁：三类失败的现有覆盖（先测后改）

执行补充要求「先写任务结果、重复请求和跨用户拒绝的现有服务集成测试，运行确认新场景的失败原因」。核对后确认目标分支**已有**这些用例，因此不重复造测试，改为按失败类别取证：

| 类别 | 用例 | 结果 |
| --- | --- | --- |
| 迟到结果不覆盖新版本 | `TestTextResultDoesNotOverwriteNewerManualText`、`TestReferenceLateResultDoesNotRebind`、`TestDeleteThenLateEditRejected` | 通过 |
| 重复请求幂等 | `TestReferenceResultDeliveryIsIdempotent`、`TestUnknownSubmissionCannotBeClaimedOrResubmitted`、`TestConcurrentRetriesCommitOneEvent`、`TestMediaVersionSaveRecoveryReusesOriginalTaskAndReceipt` | 通过 |
| 跨用户 / 归属拒绝 | `TestTaskReferenceOwnershipCheckedBeforePreparation`、`TestResourcesRequireOwnership`、`TestMediaOwnerRecreationAndLegacyABARejectLateAdoption` | 通过 |
| 并发与陈旧写 | `TestAgentWriteStaleRevisionConflicts`、`TestReferenceConcurrentStaleWriterKeepsDeclaredInputs` | 通过 |

命令：`go test -count=1 -run "<上列用例>" ./internal/canvas/tasks` 与 `./internal/canvas/commands`，两个包均 ok（1.5s / 1.1s）。

结论：P2 的「最小完整链路」在后端侧已有可回归的行为合同；待补的是前端页面壳与事件接线，以及一次真实页面流程。

### 页面与路由对照

已产出：`api-data-map.md` §9。Studio 93 条路由、目标 81 条；Studio-only 13 条，目标-only 1 条（`settings/agent`，必须保留）。其中 11 条是真实页面缺口（contact、safety、membership、后台 membership/moderation/provider-balances/official-assets/official-asset-recommendations/mcp/traffic/settings-sms），1 条是 `/welcome`（目标已在 `main.tsx` 入口实现，不在 router），1 条是开发预览页。

### 方法教训（已避免一次错误结论）

最初用 PowerShell `Select-String -Path "web/src/**/*.ts"` 搜索目标前端，`**` 没有被当作递归通配符，导致「目标没有 welcome 接口」这类假阴性。改用 ripgrep（`grep` 工具）后确认：目标**已有** `web/src/services/api/welcome.ts`、`web/src/welcome-application.tsx`，且 `main.tsx` 已经把 `/welcome` 分流到独立入口。文档结论已按修正后的事实写；后续前端检索一律用 ripgrep。

### P2 未完成

- Studio 首页 / 创作台 / 画布主题 / Agent 面板的实际移植（`/` 落地页语义需先定，见 §9）
- 真实页面流程：创建→生成→回写→刷新→作品查看；世界场景打开→保存→刷新→恢复→导出
- 浏览器验收（未授权启动 dev server，且无渠道凭据）


## P6（数据副本已获得，未恢复）

用户 2026-11-24 提供真实库副本 `D:/open-ai-canvas/.local/archive/zaojing-open_ai_canvas-20261124T073810.dump`。本轮只做只读检查，未恢复、未读业务行、未写任何库。

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| 格式识别 | 读前 2 KB 魔数 | 0 | `PGDMP`（PostgreSQL 自定义格式），pg_dump 17.11，gzip |
| 归档目录 | `docker run --rm -v <archive>:/dump:ro postgres:17-alpine pg_restore -l` | 0 | 1227 个 TOC 项、344 张表；库名 `open_ai_canvas`；导出时间 2026-11-23T23:38Z |
| 主账本 | `pg_restore -a -t schema_migrations -f -` | 0 | 109 行，v1–v110，只缺 v44（保留号），无重复 |
| 独立账本 | `pg_restore -a -t yingce_schema_migrations -f -` | 0 | 4 行：`official_assets`、`official_asset_recommendations`、`official_character_snapshots`、`official_recommendation_consent` |

结论与影响：

- 副本是 **Studio 库**，不是 world-model 库：v72–v75 为 `studio_*`、v82 为 `supplier_bill_reconciliation`、v105/v110 为官方后移项，与 `source-baseline.md` §9 的实测表一致。
- **真实数据纠正了一处代码错误**：`studiomigration` 里 yingce v4 原本按代码推断写成 `official_asset_recommendation_authorization`，实际是 `official_recommendation_consent`。按旧值，真实 Studio 源会被自己的安全探测拒绝。已改为真实名字并重跑 7 个测试。
- 「同号不同历史」现在是实测结论：把目标程序接到这个副本，v72 期望 `referral_center`、实际 `studio_membership`，`MigrateSchema` 会以名称不一致拒绝——正是要的行为。
- 尚未恢复副本，因此**没有**行数、引用完整性、账务对齐和资源可读性结论；P6 仍未完成。恢复必须进隔离 PostgreSQL 实例，且不能写回原库。

### 副本恢复与结构对照（本轮完成）

隔离方式：容器 `studio-dump-verify`，`--network none`、不发布端口、独立卷 `studio-dump-verify-data`、dump 目录只读挂载；未触碰同机已有的 production-smoke 与 worker-queue 容器。

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| 恢复 | `pg_restore --no-owner --no-privileges --exit-on-error` | 0 | 172 张基础表、主账本 max 110、yingce 4 行 |
| 规模统计 | `ANALYZE` + `pg_stat_user_tables` | 0 | 用户 18、邀请 23/使用 13、资源 1274、素材 1457、任务 1151、订单 1089、积分流水 2497、API 日志 2759、Agent 事件 4371、电商知识 79475 |
| 关键表精确计数 | `select count(*) from ...` | 0 | `projects` 0、`membership_grants` 0、`moderation_cases` 0、`supplier_bill_reconciliations` 0 |
| 目标结构生成 | `CANVAS_DATABASE_DRIVER=sqlite go run ./cmd/migrate-schema up` | 0 | `{"current":115,"expected":115,"ready":true}`，193 张表 |
| 表清单差异 | 两侧 `information_schema` / `sqlite_master` 对比 | 0 | Studio 独有 17 张、目标独有 38 张，明细见 `source-baseline.md` §9.2 |

结论：

- 邀请是**真实在用**的功能（23 张码、13 次使用），迁移必须带数据；会员、审核、供应商对账为 0 行但结构与代码仍要保留。
- Studio 独有的 17 张表与上游缺口一一对应，并且暴露出 `channel_catalog_snapshots`、`channel_protocol_selections` 两张**没有迁移创建记录**的表——移植时并入渠道站点迁移，不要照抄运行时建表。
- `projects` 为 0 说明这个部署的画布主要集中在 `canvas_projects`（另有 `project_*` 短剧表），迁移取样要按真实表而不是按路由名猜。
- 清理（下一轮或交接时执行）：`docker rm -f studio-dump-verify; docker volume rm studio-dump-verify-data`。容器内是生产数据副本，不得导出、不得挂到网络。

P6 仍未完成：没有跑 `inspect/plan/import/verify`，没有做引用完整性、账务对齐、资源可读性与中断续跑演练。

## P3

### 供应商账单对账（S31，本轮落地）

新增后端完整链路（表已在 v115）：

| 层 | 文件 | 内容 |
| --- | --- | --- |
| repository | `backend/internal/repository/supplier_bill.go` | 按调用日志列账、按业务身份查重、插入 |
| app | `backend/internal/app/supplier_bill.go` | 管理员校验、调用日志存在性与渠道归属、币种/金额/SHA-256/长度校验、身份判重与并发兜底、审计 |
| service | `backend/internal/service/aliases_supplier_bill.go` | 类型别名 |
| handler | `backend/internal/handler/admin_api_log_supplier_bills.go` | `GET/POST /admin/api-logs/:id/supplier-bills`，请求体 8 KiB 上限 |
| 规范 | `backend/internal/handler/openapi.yaml` | 两个操作写入 OpenAPI（不往 route baseline 加） |

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| 对账用例 | `go test -run "TestCreateSupplierBill|TestSupplierBills" ./internal/app` | 0 | 4 个用例通过 |
| OpenAPI 门禁 | `go test -run "OpenAPI" ./internal/handler` | 0 | 通过（新路由已入规范） |
| 架构守卫 | `go test ./internal/architecture` | 1 | 仍为 22 处，与基线一致 |

行为边界：同一（渠道 + 上游请求号 + 账单号）重复登记返回 409 且不覆盖历史；币种归一为大写 3 位字母；金额负数拒绝；SHA-256 必须是 64 位十六进制；普通用户 403；日志不存在 404；渠道归属由服务端从调用日志取，前端不能指定。

守卫过程中的一次修正：把路由注册调用直接加到 `registerAdminAPILogRoutes` 末尾会让该函数从 154 行涨到 155 行、超过冻结上限，改为在 `RegisterAdminRoutes` 里单独注册一个函数后回到基线。

P3 未完成：邀请注册与特邀计价、登录注册流程接线、会员/支付草稿、审核与资源隔离的业务层。

## P1 补充：v116 会员购买列（真实副本驱动的修复）

上一轮从恢复的副本发现：`topup_products` 与 `payment_orders` 在真实 Studio 库里有 `membership_tier`、`membership_days`，而本仓库的目标结构没有——因为 Studio 的 v72 顺带 AutoMigrate 这两张表，而 v111 按「表已存在」跳过，把列扩展也跳过了。

| 项 | 内容 |
| --- | --- |
| 迁移 | v116 `studio_membership_purchase_columns`（`migrations_zzzzz_studio_port_columns.go`） |
| 模型 | `TopupProduct.MembershipTier/MembershipDays`、`PaymentOrder.MembershipTier/MembershipDays` |
| `CurrentSchemaVersion` | 115 → 116 |

| 检查 | 命令 | 退出码 | 结果 |
| --- | --- | --- | --- |
| 升级用例 | `go test -count=1 -run "TestStudioMembershipPurchaseColumns" ./internal/database` | 0 | 通过：先跑到 v115、手动 DROP 四列、插入历史商品行，再升级；四列恢复、历史行为空串与 0、重复执行幂等 |
| database 全包 | `go test -count=1 ./internal/database` | 0 | ok 40.4s |
| 支付相关 app | `go test -run "TestTopup|TestPayment|TestMembership|TestRedeem" ./internal/app` | 0 | 通过，新列不影响既有下单/商品逻辑 |
| 架构守卫 | `go test ./internal/architecture` | 1 | 22 处，与基线一致、无新增 |

一次自纠：新增 v116 后，先前 `TestStudioPort*` 里用 `len(studioPortMigrations)` 断言「升级只新增 5 条」失效（变成 6 条）。改为按 `studioMembershipPurchaseColumnsVersion - studioMembershipMigrationVersion + 1` 计算，避免以后每加一条迁移都要改断言。

## P6 补充：把真实账本变成可复现夹具

上一节只证明了「能读副本」，这一节把副本里**唯一可以安全入库的部分**（迁移号、迁移名、checksum）固化成测试夹具，让来源识别的验证跑在真实形态上，而不是我们推测的形态，并且不依赖容器、能在 CI 复跑。

| 文件 | 内容 |
| --- | --- |
| `backend/internal/studiomigration/fixture_real_ledger_test.go` | 真实副本主账本 109 行 + 独立素材账本 4 行，逐行照抄；只含 version/name/checksum |
| `backend/internal/studiomigration/inspect_real_ledger_test.go` | 4 个基于真实账本的用例 |

用例与结论：

| 用例 | 断言 | 结果 |
| --- | --- | --- |
| `TestInspectAcceptsRealProductionLedger` | 真实账本被判为 Studio 来源、0 阻断问题、`MaxVersion=110`、素材账本 4 行；`RequireStudioSource` 放行 | 通过 |
| `TestRealLedgerMatchesSignature` | 代码里 `studioSignature` 的 6 个版本与 `yingceExpected` 的 4 个名字，逐项与真实账本对齐 | 通过 |
| `TestInspectRejectsRealLedgerWithMissingYingce` | 主账本完全正确但缺素材账本时仍拒绝 | 通过 |
| `TestInspectRejectsRealLedgerTransplantedOntoTarget` | 把真实账本改写成目标名字（v72→`referral_center`、v110→`agent_wake_notification`）后必须拒绝 | 通过 |

`go test -count=1 -v ./internal/studiomigration` 共 11 个用例全部通过（7 个原有 + 4 个真实账本）。

为什么只入库账本：迁移名与 checksum 是结构元数据，不含用户、订单、资源或对话内容；表清单与行数留在 `.local` 证据目录。这样夹具既能证明识别逻辑，又不把生产数据带进仓库。

这条夹具把「同 schema 号不同历史」从文档结论变成了**可回归的门禁**：以后任何人改动 `studioSignature` 或 `yingceExpected` 而没同步真实形态，`TestRealLedgerMatchesSignature` 会直接失败。

## P6 补充：plan 阶段与 CLI（本轮落地）

新增 `backend/internal/studiomigration/plan.go`、`types.go` 与 `backend/cmd/migrate-studio/main.go`。

`Plan(source, target)` 先对源库跑 `Inspect` 并 `RequireStudioSource`，再对照两库表清单，逐表给出 `carry`（目标已有同名表）或 `need_model`（目标缺表，先移植模型与迁移），统计源行数，并把不导入的表连同原因写入 `unsupportedItems`。全程只读。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| plan 用例 | `go test -count=1 ./internal/studiomigration` | 15 个用例全通过（11 inspect + 4 plan） |
| plan 只读 | `TestPlanIsReadOnly` 比较 plan 前后两库的表清单与每表行数 | 一致 |
| 拒绝非 Studio 源 | world-model 指纹、未知指纹两例 | 均返回 `ErrUnsupportedSource` |
| 目标缺账本 | 目标库无 `schema_migrations` | 直接失败，不给出「全部 need_model」的假成功 |
| CLI 端到端 | `go run ./cmd/migrate-studio inspect|plan --source-config ... --target-config ...` | 两个子命令退出码 0，产出 `inspect-report.json` / `plan-report.json` |
| CLI 负例 | 缺配置文件 / plan 缺 `--target-config` / 未知子命令 | 三者均退出码 1，错误信息不含连接串 |

CLI 实测报告（源为「真实账本 + 5 张业务表」夹具，目标为 v116 真实结构）：

```json
{"sourceKind":"studio","sourceSchema":110,"targetSchema":116,"phase":"plan","status":"passed",
 "counts":{"sourceTables":7,"targetTables":194,"carryTables":2,"needModelTables":2,"sourceRows":129}}
```

`official_assets`、`mcp_connections` 被判为 `need_model`，`cloud_agent_pi_sessions` 与两张账本进入 `unsupportedItems` 并带原因——与 `api-data-map.md` 的上游缺口结论一致。

未做且未宣称：`import`、`verify` 未实现；plan 未对真实 PostgreSQL 副本执行过（隔离容器是 `--network none`，Go 侧拿不到连接），真实报告仍需一个只读 DSN。

## P6 补充：import 阶段（本轮落地）

新增 v117（`studio_migration_runs` / `studio_migration_batches` 持久进度表）、`copy.go`、`import.go`，以及 CLI 的 `import` 子命令。

设计边界：

- 只导入 plan 判为 `carry` 的表。任何 `need_model` 表**只要有数据就整体失败**，不做「先导一部分」的静默降级。
- 每批数据与它的进度记录在同一个事务里提交；`ON CONFLICT DO NOTHING` 让同一个 `import-id` 重跑不产生重复行。
- 目标库已被别的 `import-id` 占用时拒绝；非空目标库拒绝第一次导入。
- `--expected-target-schema` 与目标实际版本不符时拒绝，避免往半迁移的库写数据。
- 只拷两侧都存在的列，源表独有列跳过（目标列保持 NULL），不静默丢字段。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| import 用例 | `go test -count=1 ./internal/studiomigration` | 22 个用例全通过（11 inspect + 4 plan + 7 import） |
| 只导入 carry 表 | `TestImportCopiesCarryTables` | users 7 行、canvas_projects 3 行；源表独有列在目标为 NULL |
| 重跑幂等 | `TestImportIsIdempotentOnRerun` | 同一 import-id 跑两次，行数不变 |
| 拒绝外部 id | `TestImportRefusesForeignImportID` | 换 import-id 返回 `ErrTargetNotEmpty` |
| 拒绝非空目标 | `TestImportRefusesNonEmptyTarget` | 原有 1 行不被覆盖 |
| 缺表有数据 | `TestImportRefusesTableNeedingModel` | 整体失败且目标 0 行 |
| 版本不符 | `TestImportRejectsSchemaMismatch` | 拒绝且 0 写入 |
| 来源不符 | `TestImportRejectsNonStudioSource` | 返回 `ErrUnsupportedSource` |

CLI 端到端（源为真实账本 + 2 张业务表，目标为 v117 真实结构）：

| 步骤 | 结果 |
| --- | --- |
| `import --import-id run-a` | 退出码 0，`importedRows: 10`（6 users + 4 system_settings） |
| 同 id 重跑 | 退出码 0，目标仍 6 + 4，无重复 |
| 换 `run-b` | 退出码 1，`target is owned by import run-a` |
| 运行记录 | `studio_migration_runs` 1 行、`status=completed`、`rows_imported=10` |

过程中修正的两处真实问题：

1. `Counts.SourceRows` 原本把账本行也算进去（123），与 `importedRows`（10）并列时容易误读。改为只统计要迁移的表。
2. `TestStudioMembershipPurchaseColumnsUpgrade` 把 `status.Current` 钉死在 116，加 v117 后失败。改为断言等于 `CurrentSchemaVersion` 且不低于引入该列的版本。

未做且未宣称：`verify` 未实现；import 未在真实 PostgreSQL 副本上跑过（隔离容器 `--network none`，Go 侧无连接）；没有中断续跑的实机演练（只有幂等重跑）。

## 过程教训：不要对目录跑 gofmt -w

本轮对 `./internal/database` 与 `./internal/model` 两个目录直接执行 `gofmt -w`，把 141 个无关文件的换行从 CRLF 改成 LF。

- 内容损失为零：`git hash-object` 与 `git rev-parse HEAD:` 对这些文件逐一相等，`git diff` 只报 0 处内容差异；`core.autocrlf=true` 下，纯换行变化在规范化后与 HEAD 完全一致。
- 但 `git status` 仍把它们全部标成 ` M`，会让 diff 审阅完全不可用。
- 处理：用 `git restore` 精确还原这 141 个文件（还原前先断言「不在本次 11 个真实改动文件里」且「全部位于 database/model 两个目录下」），工作树随即回到只有 11 个改动 + 4 个新文件的状态。

规则：手工编辑的格式化只对本次改动的具体文件执行，绝不传目录；改完用「CRLF 归一后再 gofmt -l」判断，而不是在 CRLF 检出上直接看结果。

同类教训（本轮再犯一次，已固化为自检）：本仓库文档 blob 存 LF，工作区检出是 CRLF。用 PowerShell `Get-Content -Raw` + `Set-Content` 改文档会把整份文件写成 CRLF 并原样提交，diff 变成整文件重写——`backend-database.mdx` 曾因此出现 1418 行变更，实际只加了 16 行。

自检：对 `git diff --name-only <基线> HEAD` 的每个文件跑一遍 `git show HEAD:<file>`，检查是否含 `\r\n`；有就说明被写成 CRLF，归一为 LF 后 amend。本轮修正后 51 个改动文件的 blob 全部为 LF。

## P6 补充：verify 阶段（本轮落地）

新增 `verify.go`，CLI 增加 `verify` 子命令。核验三项可以通用判断的一致性，全部只读：

| 检查项 | 做法 | 能发现什么 |
| --- | --- | --- |
| 行数 | 逐表比对源/目标 `COUNT(*)` | 漏行、多行 |
| 主键身份集合 | 两侧按主键排序后对主键值做 SHA-256 滚动哈希比较 | **行数相同但内容换了**——只比行数会漏掉的情况 |
| 财务金额 | 对声明的财务表与金额列比对 `SUM(...)` 整数合计 | 金额被改写、精度丢失 |

明确不覆盖、也不在报告里冒充通过：外键级引用完整性（需要逐表映射）与资源文件真实可读性（需要对象存储访问）。`referenceErrors` 字段因此恒为空。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| verify 用例 | `go test -count=1 ./internal/studiomigration` | 27 个用例全通过（11 inspect + 4 plan + 7 import + 5 verify） |
| 正常导入后核验 | `TestVerifyPassesAfterSuccessfulImport` | `passed`，`countErrors`/`financialErrors` 均为空，`targetRows == rows` |
| 漏行 | `TestVerifyDetectsMissingRows`（删 1 行） | `failed`，报 `users: source 6 rows, target 5 rows` |
| 换内容 | `TestVerifyDetectsIdentityDrift`（删 1 行又插 1 行） | `failed`，报 `canvas_projects: primary key set differs` |
| 金额被改 | `TestVerifyDetectsFinancialDrift`（金额 +1） | `failed`，报 `billing_orders.reserved_microcredits` |
| 只读 | `TestVerifyDoesNotWrite` | 两侧每表行数前后一致 |

CLI 端到端：

| 场景 | 结果 |
| --- | --- |
| import 后 verify | `verify: passed`，退出码 0；报告含 `tables: [(system_settings,4,4),(users,6,6)]` |
| 删 1 行后 verify | `verify: failed`，退出码 **1**，`countErrors: ["users: source 6 rows, target 5 rows"]` |

一处修正：最初 `verify` 即使结论是 `failed` 也返回退出码 0（函数返回 nil error），自动化没法按状态门禁。改为「状态不是 passed 就退出码 1」，并保留报告文件供排查。

## P1 补充：独立素材账本（yingce_schema_migrations）本轮落地

上游 v1.8.6 用一张独立账本维护官方素材、素材推荐与角色快照。此前目标完全没有这张表，导致 `plan` 必然把官方素材相关表判为 `need_model`，P6 走不下去。

新增：

| 文件 | 内容 |
| --- | --- |
| `backend/internal/model/models_official_asset.go` | `OfficialAsset`、`OfficialAssetImport`、`OfficialAssetRecommendation` 与状态常量、标签编解码 |
| `backend/internal/database/migrations_yingce.go` | 独立账本 4 项（版本号、名称、校验和与真实库逐项一致） |
| `backend/internal/database/schema_version.go` | `RequireSchemaVersion` 移出 `migrations.go` 并扩展为同时校验两个账本 |
| `backend/internal/database/migrations_creation_platform_triggers.go` | `finishSchemaMigration` 在同一事务里推进素材账本 |

真实值对齐（2026-11-24 副本实测，已固化为测试常量）：

| 版本 | name | checksum |
| --- | --- | --- |
| 1 | `official_assets` | `sha256:official-assets-v61-20261026` |
| 2 | `official_asset_recommendations` | `sha256:official-asset-recommendations-v62-20261027` |
| 3 | `official_character_snapshots` | `sha256:official-character-snapshots-v63-20261029` |
| 4 | `official_recommendation_consent` | `sha256:official-recommendation-consent-v64-20261031` |

结构对齐：生成的 `official_assets` 19 列、`official_asset_imports` 6 列、`official_asset_recommendations` 15 列，与真实生产库的列数**完全一致**。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| 账本对齐 | `TestYingceLedgerMatchesRealStudioLedger` | 4 项版本/名称/校验和与真实库逐项一致 |
| 空库建库 | `TestMigrateSchemaCreatesYingceLedger` | 4 张表 + 去重索引 + 4 条记录 |
| 重入 | `TestMigrateSchemaYingceReentry` | 重复执行不重复登记 |
| 缺账本拒绝 | `TestRequireSchemaVersionRejectsMissingYingceLedger` | 错误信息点明 `yingce_schema_migrations` |
| 篡改校验和拒绝 | `TestRequireSchemaVersionRejectsTamperedYingceChecksum` | 报「校验和不一致」 |
| 旧库补列 | `TestYingceMigrationAddsColumnsToLegacyTables` | 只跑过 v1 的库补上快照与同意列 |
| database 全包 | `go test -count=1 ./internal/database` | ok 42.8s |
| plan 不再阻挡 | CLI `plan` 对含 `official_assets` 的源库 | `official_assets` 由 `need_model` 变为 **`carry`**，`needModelTables: 0` |
| 端到端 | CLI `import` + `verify` | 两者 `passed`，目标 `official_assets` 3 行，`countErrors` 为空 |

架构守卫的一处连带处理：`migrations.go` 因移出 `RequireSchemaVersion` 从 964 行降到 951 行，`check-architecture-baseline` 报 `stale_baseline: lower the existing baseline to the improved value`。按规则把 `baseline.json` 的 `internal/database/migrations.go:file_lines` 从 964 下调到 950（只下调，不新增）。下调后该条不再报告；其余 22 处 `cloud_agent_previs_*` 等是分支原有债务，未动。

## P1 补充：上游缺口 v118–v119 本轮落地

上游缺口共 12 项（官方 v94–v105），本轮按官方顺序落地最靠前的两项，版本接在 v117 之后。

| 本仓库版本 | 官方版本 | 迁移 | 内容 |
| --- | --- | --- | --- |
| v118 | v97 | `channel_websites` | 新建站点三表；`model_channels` 补 `website_id` 与索引；系统渠道按上游规则归并到站点 |
| v119 | v98 | `api_log_generation_content` | `api_call_logs` 补 `generation_content_json`；历史行为 NULL |

结构对齐（与真实生产库逐表比列数）：`channel_websites` 10 列、`channel_catalog_snapshots` 4 列、`channel_protocol_selections` 8 列，三者与真实库完全一致；`model_channels.website_id`、`api_call_logs.generation_content_json` 均已存在。

归并规则沿用上游，不自行简化：

- 分组键是「作用域 + 规范化 BaseURL + 协议格式 + 代理 + 可公开 Header」。
- 任一 Header 不可公开时，该渠道**独占**一个站点——不去猜任意凭据 Header 之间的共同归属。
- 只回填 `scope=system` 且 `website_id` 为空的渠道；用户自建渠道不动。
- 回填用 `UpdateColumn` 只写归属，保留渠道配置版本与 ID。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| 建表/列/索引 | `TestChannelWebsitesMigrationCreatesTables` | 三表 + `website_id` + 两处索引齐备 |
| 归并分组 | `TestChannelWebsitesMigrationGroupsSharedUpstream` | 格式、代理、Header 各自导致拆分，4 个渠道 → 4 个站点 |
| 相同上游合并 | `TestChannelWebsitesMigrationSharesIdenticalChannels` | 主机大小写与默认端口归一后合并为 1 个站点 |
| 私有 Header | `TestChannelWebsitesMigrationKeepsPrivateHeadersApart` | 同 Header 的两个渠道仍各自成站，且站点 `headers_json` 为 `[]`（不泄露） |
| 只动系统渠道 | `TestChannelWebsitesMigrationSkipsUserChannels` | 用户渠道 `website_id` 保持空，不建站点 |
| 重入 | `TestChannelWebsitesMigrationReentry` | 重复执行不重复归并 |
| 留档列 | `TestAPILogGenerationContentMigration` | 补列、重复执行幂等、历史行 NULL |
| 纯函数 | `TestChannelWebsiteHelpers` | URL 归一与公共 Header 判定用例 |
| database 全包 | `go test -count=1 ./internal/database` | ok 120.0s |
| 工具链端到端 | CLI `plan` / `import` / `verify` | 四张上游表全部 `carry`、`needModelTables=0`、verify `passed` |

## P1/P6 补充：上游缺口 v120–v122 与 plan 必填列预检

本轮落地上游缺口三项（官方 v99/v101/v102），并修掉两个在工具链实测中暴露的真实问题。

### 迁移

| 本仓库版本 | 官方版本 | 迁移 | 内容 |
| --- | --- | --- | --- |
| v120 | v99 | `site_traffic_events` | 新建站点流量表；只存匿名摘要与服务端接收时刻 |
| v121 | v101 | `creation_conversation_history` | 新建创作会话三表；主键均含 `user_id` |
| v122 | v102 | `wechat_oauth` | `o_auth_states` 补 `purpose`/`client_id`/`profile_json`；历史行 NULL |

结构对齐（与真实生产库列数逐表一致）：`site_traffic_events` 7、`creation_conversations` 8、`creation_conversation_messages` 8、`creation_conversation_resources` 4、`channel_websites` 10。

### 发现并修掉的两个真实问题

1. **早退时报告误报 passed**：`Import`/`Verify` 先把 `report = plan`（此时 `Status=passed`），若随后在 claim、版本校验等早期分支返回错误，报告仍写 `passed`。实测表现为：import 退出码 1 但报告文件写 `status: passed`。修法是在接管 plan 结果后立刻复位 `Status = StatusFailed`，只有跑到最后才置 `passed`。

2. **目标必填列源库给不出时，import 会写到一半才失败**：实测 `site_traffic_events` 在目标有 5 个 NOT NULL 无默认值列，源夹具只给了 2 列，第一条插入就报 `NOT NULL constraint failed`，此时目标已被 import 占用、留下部分数据。改为 **plan 阶段预检**：新增 `TablePlan.RequiredMissing` 与 `Counts.BlockedTables`，列出「目标 NOT NULL 且无默认值、源表没有」的列；`Import` 在写任何数据、占用目标之前就拒绝，错误信息点名表与列。

### 验证

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| 站点流量表 | `TestSiteTrafficEventsMigration` | 两处索引齐备、可写入 |
| 创作会话三表 | `TestCreationConversationMigration` | 三表建成、资源反查索引存在、同一会话 ID 换用户可共存（归属由主键保证） |
| OAuth 三列 | `TestWechatOAuthColumns` | 补列、重入幂等、历史行为 NULL |
| 必填列预检 | `TestPlanReportsRequiredColumnsSourceLacks` | 无默认值的列进 `RequiredMissing`，有默认值的不算阻塞 |
| 写前拒绝 | `TestImportRefusesBeforeWritingWhenRequiredMissing` | import 拒绝且目标 0 行、0 条运行记录 |
| studiomigration 全包 | `go test -count=1 ./internal/studiomigration` | 29 个用例全通过 |
| database 全包 | `go test -count=1 ./internal/database` | ok 33.2s |
| 工具链端到端 | CLI `plan`/`import`/`verify`（源列与真实库一致） | 6 张表全 `carry`、`needModelTables=0`、`blockedTables=0`、verify `passed` |
| 架构守卫 | `check-architecture-baseline --base 0fa00589e` | 无 stale、无新增；22 处为分支原有债务 |

## P1 补充：上游缺口 v123–v124（MCP 接入与租户边界）

官方 v100/v103 对应本仓库 v123/v124。这两项不是纯建表，带两类**破坏性语义**，已在实现和测试里显式处理。

| 本仓库版本 | 官方版本 | 迁移 | 内容 |
| --- | --- | --- | --- |
| v123 | v100 | `agent_mcp_connections` | 新建目录模板、连接、调用回执三表；写入 2 个内置模板 |
| v124 | v103 | `mcp_tenant_boundaries` | 新建租户授权与存储用量表；**重置全部已有连接**；按字节口径回填用量 |

结构对齐：`mcp_connections` 18、`mcp_connection_grants` 2、`mcp_server_templates` 5、`mcp_tool_executions` 9、`mcp_storage_usages` 2，与真实生产库逐表一致；15 张已迁移表全部 `OK`。

沿用上游的语义，不自行放宽：

- 内置模板只是「可安装的配置」，不含任何真实令牌；定义里只有 `{{token}}` 占位符。
- v124 会**禁用所有已有连接**并清空工具发现结果与策略（revision+1），要求重新发现与授权；凭据密文与调用回执保留，供对账。
- 存储用量按上游口径：平台连接固定 32 KiB、个人 1 KiB，加各文本列字节数；回执 1 KiB 固定开销，运行中的回执至少预留 48 KiB。回填用 `ON CONFLICT DO NOTHING`，不覆盖真实用量。

### 实测中发现并修掉的工具缺陷：种子表被当成「目标非空」

`mcp_server_templates` 由目标迁移自己写入种子行，导入时 `requireEmptyTables` 判它「已有 2 行业务数据」直接拒绝，导入根本走不下去。

修法（窄口径，不放松其他表）：

- 新增 `targetSeededTables` 声明目标迁移会写种子行的表（目前只有 `mcp_server_templates`）。这类表不要求目标为空，靠 `ON CONFLICT DO NOTHING` 与种子行合并。
- `verify` 对这类表改为**子集判定**：行数允许目标多于源库（少则报错），主键要求「源库全部存在于目标」。单看行数会漏掉的「同数不同键」也能发现。
- 子集核验有 20000 行上限，超限跳过并按行数判定，避免在超大种子上逐行查询。

### 验证

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| MCP 建表与模板 | `TestAgentMCPMigration` | 三表建成、重入后仍为 2 个模板、定义只含占位符 |
| 连接重置 | `TestMCPTenantBoundariesResetsConnections` | 连接被禁用、工具/策略清空、revision=2、凭据与回执保留、用量为正 |
| 用量回填幂等 | `TestMCPStorageUsageBackfillIsIdempotent` | 重复执行不覆盖真实用量；平台连接不低于 32 KiB 基数 |
| 种子表合并 | `TestImportMergesTargetSeededTable` | 导入成功、模板 2 条不重复、verify 通过 |
| 子集判定 | `TestVerifyFlagsSourceKeysMissingFromSeededTarget` | 行数相同但键不同时报「source key(s) absent from target」 |
| studiomigration 全包 | `go test -count=1 ./internal/studiomigration` | 31 个用例全通过 |
| database 全包 | `go test -count=1 ./internal/database` | ok 51.3s |
| 工具链端到端 | CLI `import` + `verify` | 两者 `passed`；`mcp_server_templates` 源 2 / 目标 4 仍判通过（种子表允许更多） |
| 架构守卫 | `check-architecture-baseline --base 0fa00589e` | 无 stale、无新增 |

## P1 补充：上游缺口 v125–v127（造型导入、绑定索引、Agent 存储限额）

官方 v94/v95/v104 对应本仓库 v125/v126/v127。这三项都是「既有表加固」，不是新建业务域。

| 本仓库版本 | 官方版本 | 迁移 | 内容 |
| --- | --- | --- | --- |
| v125 | v94 | `drama_cast_styles_import` | `drama_casts` 补画风三列与来源关联两列；历史 NULL 归一为空串；建部分唯一索引 |
| v126 | v95 | `ark_private_asset_binding_identity` | 保证绑定表上的唯一索引是「两列 + unique」正确形态，形态不对则删除重建 |
| v127 | v104 | `agent_storage_limits` | 新建 `agent_storage_usages` |

结构对齐：`drama_casts` 30 列、`ark_private_asset_bindings` 10 列、`agent_storage_usages` 3 列，与真实生产库一致；连同此前迁移，本轮复核的 13 张表全部 `OK`。

几个刻意的实现取舍：

- **部分唯一索引**：`(project_id, source_cast_id) WHERE source_cast_id <> ''`。空来源不参与唯一约束，否则所有未导入的角色都会互相冲突。
- **索引形态修正而不是无脑重建**：先读现有索引，确认是「两列 + unique」就直接返回；只有形态不对才删除重建。避免每次启动都重建索引。
- **历史 NULL 归一为空串**：五列在旧库里是 NULL，服务端读字符串会踩错，按上游做法写成空串。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| 造型五列与索引 | `TestDramaCastStylesImportMigration` | 五列齐备、历史行归一空串、重入幂等、**同一来源角色重复导入被唯一索引挡住** |
| 绑定索引形态 | `TestArkPrivateAssetBindingIdentityRebuildsWrongIndex` | 旧的非唯一单列同名索引被删除并重建为两列 unique，重复执行稳定 |
| 存储限额表 | `TestAgentStorageLimitsMigration` | 建表幂等、可写入与回读 |
| database 全包 | `go test -count=1 ./internal/database` | ok 35.2s |
| 结构复核 | 13 张已迁移表与真实库列数比对 | 0 处不一致 |
| 架构守卫 | `check-architecture-baseline --base 0fa00589e` | 无 stale、无新增 |

## P1 补充：上游缺口 v128（图片用量计费）与列级全量收口

官方 v105 对应本仓库 v128。这一项属于计费口径，处理原则是「只加列、不回填、不动金额」。

| 表 | 补的列 | 列数 |
| --- | --- | --- |
| `channel_model_price_tiers` | `image_pricing`、`cost_image_pricing` | 2 |
| `billing_orders` | `image_pricing`、`cost_image_pricing`、`image_usage`、`image_input_images`、`image_max_output_images` | 5 |
| `logical_models` | `image_pricing` | 1 |

同时落 `ImagePricing` 的**严格解析**：缺字段直接报错，不把缺失价格静默解析成 0——在写路径上，静默的 0 就是「明确免费」，属于真金白银的错误。

### 列级全量对比（本轮新增证据）

把目标全库结构与真实 Studio 副本逐表逐列比对，差异收敛到 5 处，全部可解释：

| 表 | 差异 | 性质 |
| --- | --- | --- |
| `agent_lessons` | 缺 `evidence_json`、`origin_run_id` | **二开缺口**（Agent 教训），随 P3 移植补列 |
| `agent_memory_settings` | 缺 `compact_cursor`、`compact_proposal_id` | **二开缺口**（记忆压缩），随 P3 移植补列 |
| `cloud_agent_canvas_mutations` | 目标多 `after_json` | fork 自有扩展，预期差异 |
| `cloud_agent_executions` | 目标 45 列 / 真实 18 列 | fork 替换了上游运行时的恢复与租约字段，预期差异 |
| `cloud_agent_pi_sessions` | 目标用 `cloud_agent_pi_entries` 替代 | 计划已记录的替代关系，旧表保留为 legacy，不补列 |

结论：**上游缺口只剩 `canvas_unified_text_nodes`（官方 v96）一项**；其余列级差异要么是二开功能（未移植功能前不建空列），要么是 fork 的有意替代。

### 一次文档误改（已修复，记下来避免复发）

批量替换把「已补」标签错误地打进了 `agent_memory_settings`、`STUDIO_REALESRGAN_MODELS`、`/` 路由行，还让一行出现重复标签。已逐行读回并修复，同时对整份文档做 `v128` 关键字扫描确认只剩正确位置。

教训：**多行的表格不能用「同上」压缩**——它让批量替换失去唯一锚点，也会在后续编辑时被误伤。已把相关行的「同上」展开成明确内容。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| 三表补列 | `TestImageUsageBillingMigration` | 8 列齐备、重入幂等、历史订单金额不变且图片口径为 NULL/0 |
| 严格解析 | `TestImagePricingRejectsMissingFields` | 缺输入价、空档位、缺档位价都被拒绝；合法定义解析正确 |
| database 全包 | `go test -count=1 ./internal/database` | ok 42.7s |
| studiomigration / model | `go test -count=1 ./internal/studiomigration ./internal/model` | 均 ok |
| 列级对比 | 全库逐表逐列与真实副本比对 | 差异 5 处，全部可解释 |

## P1 收口：上游缺口最后一项 v129（画布统一文本节点）

官方 v96 与前面所有迁移都不同：它**不改表结构**，而是按画布作用域重写节点 JSON。因此单独成文件、单独一轮处理，并先把纯变换包移植进来。

| 文件 | 内容 |
| --- | --- |
| `backend/internal/canvas/document/canonical.go` | 纯变换包：`Canonicalize`（退役节点归一）与 `SnapshotHash`（撤销哈希契约） |
| `backend/internal/database/migrations_zzzzzzzz_canvas_nodes.go` | v129：按作用域重写画布本体、快照、Agent 前快照与创作批准基线 |

### 迁移处理范围与安全约束

- **只改写文档列**：`canvas_projects.payload_json`、`canvas_snapshots.payload_json`、`cloud_agent_canvas_mutations.before_json`、`creation_runs.approved_canvas_json`。事件日志与被计费的请求标识是审计记录，绝不当作任意 JSON 递归改写。
- **作用域独立**：按 `(user_id, canvas_id)` 游标分页（批 100），哈希映射只在本作用域内有效，撤销授权不能借用其它用户或其它文档的证明。
- **画布本体用乐观锁**：带 `revision` 做条件更新，`RowsAffected != 1` 就报「迁移期间发生并发写入」，宁可失败也不覆盖别人的修改；同时从 payload 里删掉 `revision`（行是权威来源）。
- **版本号上限**：超过 9007199254740990 或为负直接失败，不写出无法安全递增的版本。
- **撤销授权不凭空发明**：Agent 变更记录必须能用旧哈希契约自证原文；没有 after 文档可证明新哈希时，保留快照供审计但把状态改成 `not_undoable`。
- **同一原始哈希不能映射到两个结果**：出现即拒绝推断。

### 真实源的影响面（如实标注）

真实副本 `canvas_projects` 此前实测为 0 行，因此该项在真实源上**预计接近空操作**；但 `canvas_snapshots` 与 `cloud_agent_canvas_mutations` 的行数没有记录，**实际影响面未测量**。这是 P6 真实副本演练的必查项，不能用「预计为空」代替实测。

| 检查 | 命令/方式 | 结果 |
| --- | --- | --- |
| 节点归一 | `TestCanonicalizeRetiredNodeTypes` | markdown→markdown、html/svg/chart→plain，`chartKind` 移除、正文保留 |
| 非目标节点 | `TestCanonicalizeKeepsOtherNodes` | 未变化文档逐字节不变，嵌套的同名字段不被递归处理 |
| 对比节点 | `TestCanonicalizeCompareBuildsReference` / `...WithoutConnections` | 连线合成为「对比参考」，有标题用标题、无标题回落 ID，无关连线不串入；空对比写入占位文案 |
| 缓存值清理 | `TestCanonicalizeDropsRemoteContentHash` | `remoteContentHash` 被删除 |
| 错误输入 | `TestCanonicalizeRejectsBrokenInput` | 非 JSON、nodes 非数组、null 节点、content 非字符串、metadata 非对象都报错，不覆盖原文 |
| 哈希契约 | `TestSnapshotHashIgnoresPresentationFields` | 视口/修订/时间戳不参与，业务字段参与，空 title 与缺失等价 |
| 画布本体 | `TestCanvasNodeModelMigrationRewritesProject` | 节点归一、版本 7→8、payload 去掉 revision、时间戳刷新 |
| 历史快照 | `TestCanvasNodeModelMigrationRewritesSnapshot` | 表示与字节数更新，修订号与创建时间保留 |
| 重入 | `TestCanvasNodeModelMigrationIsIdempotent` | 第二次执行不改版本、不改 payload |
| 版本越界 | `TestCanvasNodeModelMigrationRejectsRevisionOverflow` | 报「安全递增范围」 |
| Agent 哈希映射 | `TestCanvasNodeModelMigrationMapsMutationHashes` | 前/后哈希都被映射；无 after 证明的记录转 `not_undoable` |
| 哈希不匹配 | `TestCanvasNodeModelMigrationRejectsHashMismatch` | 报「原始哈希不匹配」，内容未被修改 |
| 创作基线 | `TestCanvasNodeModelMigrationRewritesCreationBaseline` | 内容归一、版本 4→5 |
| 空库 | `TestCanvasNodeModelMigrationSkipsEmptyDatabase` | 无数据时直接返回 |
| 包测试 | `go test -count=1 ./internal/canvas/document` | 7 个用例全通过 |
| database 全包 | `go test -count=1 ./internal/database` | ok 34.9s（含 8 个新迁移用例） |
| 架构守卫 | `check-architecture-baseline --base 0fa00589e` | 无 stale、无新增；`canvas/document` 继承 `canvas` 的 domain 角色 |

### 结论

上游 12 项缺口（官方 v94–v105）**全部落地**，`CurrentSchemaVersion = 129`。P1 的数据模型与迁移工作到此完整；剩下面的是 P6 的真实 PostgreSQL 与真实副本演练，以及 P2/P3/P4/P5 的功能移植。

## P6 实测：真实 PostgreSQL 路径（本轮突破）

此前所有迁移只在 SQLite 上验证过，这是最大的未验证面。本轮起了一个隔离的 `postgres:17-alpine`（`127.0.0.1` 端口映射、独立库、用完即删），把整条链路跑通。

### 1. 迁移链在真实 PG 上建库

`migrate-schema up` 一次跑到 v129：212 张表、主账本 122 行（v1–v129，7 个保留号跳过）、yingce 账本 4 行。第二次执行是干净的 no-op，启动门禁 `{"current":129,"expected":129,"ready":true}`。

**25 张关键表与真实 Studio 副本逐表比列数，0 处不一致**（含 `billing_orders` 69、`channel_model_price_tiers` 33、`logical_models` 23、`model_channels` 21、`api_call_logs` 43）。

PG 专属形态也确认了：

- `drama_casts` 的部分唯一索引在 PG 上确实是 `UNIQUE (project_id, source_cast_id) WHERE source_cast_id <> ''`。
- `ark_private_asset_bindings` 的唯一索引是两列 unique。

### 2. 跨驱动工具链

SQLite 源 → 真实 PG 目标，`inspect` / `plan` / `import` / `verify` 全部 `passed`：7 张源表、5 张 carry、`needModelTables=0`、导入 17 行、verify 无计数错误。

### 3. 中断续跑演练（真实杀进程）

- 源库 30000 行、`--batch-size 200`，导入跑到 3 秒时**强制结束进程**。
- 中断后状态：`studio_migration_runs` 为 `running`，目标表已有 1800 行。
- 用**同一 `--import-id`** 重跑：`completed`，目标 30000 行，`count(*) = count(distinct id)`，无重复无丢失，`verify` 通过。

结论：续跑机制成立——`claimTarget` 遇到同一 import-id 会放行，`copyTable` 的 `ON CONFLICT DO NOTHING` 保证重放幂等。

### 4. 回滚单元演练（备份 → 恢复）

`pg_dump -Fc` → 删库 → 建库 → `pg_restore`：恢复后版本 v129、账本 122 行、业务行数与原状一致；恢复后的库能通过启动门禁，`verify` 也通过。

这证明「切换失败就恢复备份」这条回滚路径本身是可靠的，而且恢复出来的库不会卡在门禁外。

### 本轮实测抓到的两个真缺陷

**缺陷一：`drama_casts` 唯一索引少了 `project_id`。**
PG 上实测发现索引是 `UNIQUE (source_cast_id)` 单列。上游契约是「**按作品**唯一」——同一来源角色导入到另一个作品必须允许。单列唯一会把这种正常导入挡掉，属于功能回归。

根因是我上一轮加索引标签时，把复合标签写在了 `ProjectID` 上，但插入逻辑按「遇到 `ImagePrompt` 之后」才生效，而 `ProjectID` 在它之前，于是只改了 `SourceCastID` 一侧。

修法：补上 `ProjectID` 的复合标签；同时把 v125 从「索引不存在才建」改成**校验索引形态、形态不对就删掉重建**（否则已迁移的库会一直留着错索引），并把这段逻辑抽成 `ensureIndexShape` 供 v125/v126 共用。测试补了「同来源角色导入另一个作品必须成功」与「索引必须两列 unique」。

**缺陷二：必填列预检把「默认值是空串」当成「没有默认值」。**
PG 上 `users.user_group` 是 `NOT NULL DEFAULT ''`，GORM 的 `DefaultValue()` 返回 `("", true)`——值恰好是空串。我原来的判断是 `ok && strings.TrimSpace(value) != ""`，于是空串默认值被判成无默认值，导入被误拒。

修法：只认 `ok` 标志。默认值是空串也是真默认值，数据库能补，不该阻塞导入。

这两个缺陷都只有在**真实 PG + 真实数据形状**下才会暴露，SQLite 单测全部通过——这正是 P6 必须单独做的理由。

### 验证汇总

| 检查 | 结果 |
| --- | --- |
| PG 建库与版本 | v129，212 表，幂等 |
| 列级对齐 | 25 张关键表 0 处不一致 |
| PG 索引形态 | `drama_casts` 复合部分唯一、`ark_private_asset_bindings` 两列 unique |
| 跨驱动工具链 | inspect/plan/import/verify 全 passed |
| 中断续跑 | 30000 行无重复，verify passed |
| 备份恢复 | 恢复后通过门禁与 verify |
| SQLite 全量测试 | `go test -count=1 ./internal/database` ok 34.4s；`studiomigration` ok |

### 仍未验证的部分（如实保留）

- **真实 Studio 副本本身没有在 PG 上跑过**：本轮用的是自建夹具，不是那份 34.9 MiB 的生产 dump。真实副本导入需要单独一轮（要先在 PG 里恢复 dump）。
- **没有跑起真实服务进程**：`inspect/plan/import/verify` 是 CLI 直连，未经 HTTP 层与 Agent Worker。
- **回滚只演练了数据库单元**，没有演练「切换后应用起不来再切回」的完整编排。
- `canvas_unified_text_nodes` 在真实副本上的影响面仍未测量。

## P6 突破：真实生产 dump 跑通四段工具

上一轮用的是自建夹具；本轮把那份 34.9 MiB 的生产 dump 恢复进 PG 17，跑真实数据。

### 1. 恢复真实副本（先核对已知事实）

| 项 | 实际 | 已知记录 | 一致 |
| --- | --- | --- | --- |
| 基础表 | 172 | 172 | 是 |
| 主账本 | `max=110`、109 行 | 110 / 109 | 是 |
| yingce 账本 | 4 行 | 4 | 是 |
| users / invitations / resources / assets / tasks / billing_orders | 18 / 23 / 1274 / 1457 / 1151 / 1089 | 同 | 是 |

**一处事实更正**：真实副本 `canvas_projects` 是 **39 行**，不是此前记录的 0。混来源是另一张表 `projects` 为 0。这个更正直接影响 v129 的影响面判断，已同步到相关文档。

### 2. v129 在真实数据上的影响面（实测，不再是推测）

39 个真实画布的节点类型分布：`image 289`、`video 272`、`text 68`、`script 13`、`audio 6`、`frame 6`——**没有任何退役类型**（markdown/html/svg/chart/compare）。所以 v129 对真实数据是**空操作**，不会改写任何画布。

这一点用两条独立证据确认：直接查源库节点类型；导入后由新增的 verify 画布格式检查复核，`countErrors` 为空。

### 3. 原地升级在真实库上被正确拒绝

对真实副本执行 `migrate-schema up` 会在 v72 停下：`数据库迁移 72 名称不一致：记录为 studio_membership，程序期望 referral_center`。

这不是缺陷，而是**设计边界**：Studio 在 v72–v75 与 v82 插入了 5 个二开迁移，官方 v72+ 整体后移，两套账本号段冲突。迁移器在名称不一致时 fail-closed 拒绝执行，而不是继续跑坏数据。这正是「新建目标库 + 数据导入」这条路线成立的原因，runbook 不会走原地升级。

### 4. 真实数据四段工具

| 阶段 | 结果 |
| --- | --- |
| `inspect` | 指纹判定 `studio` |
| `plan` | 172 张源表、**169 张 carry**、`needModelTables=0`、`blockedTables=0`、114594 行待导入 |
| `import` | **passed**，150 秒，114594 行 |
| `verify` | **passed**，`countErrors` 为空 |

补充核对：169 张 carry 表**逐表行数比对，0 处不一致**；`id_sequences` 计数已合并到真实值（ATTEMPT 1029、MODEL 966、PTIER 1226）；导入后画布节点类型与源库完全一致。

### 5. 真实数据上暴露的四个缺陷（SQLite 全部测不出来）

**① 序列计数会被种子行吃掉（最危险）**
目标迁移把 7 个 `id_sequences` 行预置为 0，而真实库是 1029/966/1226。导入用 `ON CONFLICT DO NOTHING` 时目标行赢，计数回退到 0 → 切流后新建记录会与既有 ID 冲突。
修法：新增 `counterTables` 策略，拷贝后按「取较大值」合并（`WHERE value < 源值`），绝不把计数改小。

**② 其余三张目标种子表会直接挡住导入**
`skill_curation_roots`（5 行）、`skill_curation_settings`（1 行）、`id_sequences`（7 行）都是目标迁移预置的。实测这三张表在真实 Studio 库与目标种子**内容完全一致**，因此并入 `targetSeededTables`，用 `DO NOTHING` 合并（`id_sequences` 另行做①的取大值）。

**③ 进度表主键短于实际要写入的 ID**
`studio_migration_batches.id` 是 `varchar(36)`，而 ID 是 `导入ID:表名`，实测可达 38+ 字符。SQLite 不校验 varchar 长度，PostgreSQL 直接报 `value too long`。已加宽到 200 并注释原因。

**④ 导入顺序没有尊重外键**
表按字母序导入，`cloud_agent_event_records` 排在 `cloud_agent_executions` 前面，触发 `fk_cloud_agent_executions_journal` 外键失败。SQLite 默认不校验外键，所以一直没暴露。
修法：新增 `orderByDependencies`，读目标库外键关系做拓扑排序（同层字母序、遇环按原序收尾），PostgreSQL 与 SQLite 各一套读取实现。

**⑤ 附带发现：导入绕过了 v129**
v129 只在建库时重写「已存在」的画布；导入发生在建库之后，旧格式画布会原样搬进目标且不会被任何后续迁移处理。为此给 `verify` 增加画布格式检查：扫描目标 `canvas_projects` / `canvas_snapshots`，发现仍含退役节点就报错并提示补跑归一。真实数据上该项为空（39 个画布都是统一格式），但这是沉默缺口，必须可发现。

### 验证汇总

| 检查 | 结果 |
| --- | --- |
| 真实副本恢复一致性 | 172 表、账本 110/109、yingce 4、业务行数全对 |
| 真实数据 plan | 169 carry、needModel 0、blocked 0 |
| 真实数据 import / verify | 均 passed，114594 行 |
| carry 表逐表行数 | 169 张，0 处不一致 |
| 序列计数 | 合并为真实值 |
| 画布格式 | 导入后 39 个画布节点类型与源一致 |
| studiomigration 全量 | 34 个用例通过（新增计数合并、拓扑排序、画布格式检查用例） |
| 架构守卫 | 无 stale、无新增 |

### 仍未验证（如实保留）

- 只跑了 CLI 直连，**没有起真实服务进程**（HTTP 层、Agent Worker、Redis 协调均未涉及）。
- **没有演练「切换后应用起不来再切回」的完整编排**；上一轮只验证了备份/恢复这一单元的可靠性。
- Studio 的 114 行 `cloud_agent_executions` 被导入到 fork 的 45 列运行时表里，**运行期是否安全未验证**（该表在 fork 有恢复/租约等 27 个额外列）。这是下一步要单独判断的设计问题。
- 前端、P3 业务闭环、P4/P5 能力移植未开始。

## P6 补充：Studio 运行记录导入 fork 运行时表的设计判定

上一轮遗留的问题是：Studio 的 114 行 `cloud_agent_executions` 被导进 fork 的 45 列运行时表，**运行期是否安全**。本轮把它判清楚了，结论是「可以导入，但必须归档」。

### 取证过程

1. **列层面**：18 个 Studio 列全部在 fork 表里共享；fork 独有的 27 列**没有一个**是「NOT NULL 且无默认值」，所以插入本身不会失败（这也解释了 `plan` 为何判 `blockedTables=0`）。
2. **运行时查询**：调度、准入、恢复、兼容清理**全部带 `engine = 'pi'`**（`agent_scheduler.go`、`agent_admission.go`、`agent_worker_recovery.go`、`agent_compat.go`、`cloud_agent.go`）。
3. **关键属性**：`engine` 在 fork 表里可空且**无默认值**，导入行的 `engine` 为 NULL → 上述所有查询都不会选中它们，**不会被重新领取或恢复**。
4. **但有一处漏洞**：`repository/cloud_agent_conversations.go` 的会话列表查询 `FROM cloud_agent_executions e WHERE e.user_id = ?` **不带 engine 过滤**。不处理的话，Studio 时代的 114 条运行会直接混进当前 Agent 会话历史。

### 采用的方案：导入即归档

新增 `archiveOnImport` 策略：`cloud_agent_executions` 导入后把所有 `archived_at IS NULL` 的行标记为归档。

- 历史仍然可查（审计、对账）。
- 不会被当成当前工作出现在会话历史里。
- **不改写任何状态字段**——归档不是篡改历史，测试专门断言 `status` 保持 `completed` 原值。
- 重复执行只更新尚未归档的行，归档时间不被覆盖。

真实数据复核：目标 `cloud_agent_executions` 114 行、`archived_at` 114 个、`engine` 0 个非空；`cloud_agent_event_records` 4371 行完整保留；`import` 与 `verify` 均 passed。

### 为什么不是更简单的做法

- **不导入**：会丢掉 Studio 时代的运行审计线索，与「保留真实数据」的要求冲突。
- **改写状态为 failed**：等于伪造历史结论，比不导入更糟。
- **只在 UI 过滤**：把运行时安全问题推给前端，任何新的查询路径都会重新踩坑。归档是数据层的保证。

| 检查 | 结果 |
| --- | --- |
| 归档用例 | `TestImportArchivesRuntimeRows`：3 行全部归档、`status` 未被改写 |
| studiomigration 全量 | 35 个用例通过 |
| 真实数据 import / verify | 均 passed，114594 行 |
| 真实数据归档复核 | 114 行全归档、engine 全 NULL、4371 条事件保留 |

## P6 收口：真实服务进程与切换失败回滚演练

前几轮都是 CLI 直连。本轮起真实后端进程（PostgreSQL + Redis，隔离容器、仅本机端口、用完即删），把「切换失败会怎样、能不能回滚」跑成事实。

### 演练矩阵

用三个库代表三种切换现场，服务用 `127.0.0.1:18080` 起，用 `GET /api/openapi.yaml`（公开路由）作就绪探针。

| 场景 | 库状态 | 结果 |
| --- | --- | --- |
| 正常 | v129（程序期望值） | **SERVING http=200** |
| 新库版本高于程序 | 人为插入 v999 | **进程退出 1**：`数据库结构版本 999 高于程序支持的 129，拒绝使用旧程序连接新数据库` |
| 新库版本落后、关自动迁移 | 删掉 v111–v129，`CANVAS_AUTO_MIGRATE=false` | **进程退出 1**：`数据库结构版本过旧：当前 110，程序要求 129，请先执行 migrate-schema up` |
| 新库版本落后、开自动迁移 | 同上，`CANVAS_AUTO_MIGRATE=true` | **自动升到 v129 并 SERVING http=200**，yingce 账本随之建出 4 行 |
| **回滚**：切回原库 | v129 | **SERVING http=200** |

### 结论

- 启动门禁在**真实进程**里生效，不只是 CLI 里的检查：`RequireSchemaVersion` 在 `cmd/server/main.go` 启动路径上，版本过高/过旧都 fail-closed，并给出可执行的下一步（跑 `migrate-schema up`）。
- **切换失败不会半启动**：进程直接退出，不会带着错误结构对外服务。
- **回滚路径成立**：把连接串指回原库重启即可恢复服务；上一轮已验证备份/恢复单元本身可用。
- 落后库在开启自动迁移时会自己升上去，这是生产默认路径；要把「必须人工确认」的场景锁死，就显式关掉 `CANVAS_AUTO_MIGRATE`。

### 踩到的环境前提（对运维有用）

PostgreSQL 模式下服务**强制要求 `REDIS_URL`**，缺了会直接退出（`PostgreSQL 多实例模式必须配置 REDIS_URL，用于限流、并发和熔断协调`）。演练第一轮就是被这条挡住的——这不是缺陷，是部署前提，已记进手册。

### 仍未验证（如实保留）

- 没有前端与 Agent Worker 参与，也就没有验证「切库后画布能不能打开、Agent 能不能跑」这类端到端功能。
- 没有演练「切换过程中有并发写入」的竞争场景。
- 回滚只到「指回原库」这个粒度，没有演练 Host Updater 之类的镜像级回滚。

## 又一类「格式化越界」（本轮新增教训）

对 `web/src/stores/canvas/use-canvas-store.ts` 跑 `prettier --write` 时，它顺带重排了 **51 行与我无关的代码**（该文件在 HEAD 上本来就不是 prettier-clean）。这和之前 gofmt 传目录是同一类错误。

规则：**只对新增文件跑格式化工具**。修改既有文件时先确认它在 HEAD 上是否已经符合格式——用 `git show HEAD:<path>` 导出后单独检查；本来就不合规的文件不要顺手格式化，否则 diff 会混入大量无关改动。

本轮的实际处理：撤回重做，只保留 4 处功能补丁（1 处 import + 3 处边界），diff 收敛到 9 增 1 删。

## P2 起步：前端节点归一 + Studio 主题资源缺口的实测结论

P2（前端移植）开始。本轮做了一件可独立完成且与已有后端工作直接互补的事，同时把「主题包能不能移植」这个问题判清楚了。

### 1. 前端节点归一（补齐 v129 的另一半边界）

后端 v129 只改写**库里已存在**的画布。浏览器 localforage 里缓存的旧画布、以及工程导入进来的旧数据，都绕过它——这是 Studio 在前端另写一份 `migrateCanvasNodeModel` 的原因。

| 文件 | 内容 |
| --- | --- |
| `web/src/lib/canvas/migrate-canvas-node-model.ts` | 纯函数：退役节点（markdown/svg/html/compare/chart）合并为文本节点，语义与后端 `Canonicalize` 对齐 |
| `web/src/types/canvas.ts` | `CanvasNodeMetadata` 补 `textFormat?: "plain" \| "markdown"` —— 统一文本节点的类型契约，目标原先缺失 |
| `web/src/stores/canvas/use-canvas-store.ts` | 三处边界接入：日志回放的持久化恢复、恢复失败分支、`importProject` |

接入点与上游一致：只在**本地文档恢复**与**工程导入**两个边界调用，运行时只应有统一后的节点模型。恢复路径改动了文档时会写回本地存储并推进 `storageRevision`，避免每次启动重复迁移。

验证：新增 7 个用例（无退役节点返回同一对象、markdown→markdown 格式、svg/html/chart→plain、空对比合成参考正文并用节点 ID 回落、无连线写占位文案、清理 `remoteContentHash`、范围外节点保持同一引用）；`bun test src/lib/canvas` 27 个用例通过；`bun run typecheck` 通过；`bun run build`（tsc + vite）**构建成功**。

### 2. 如实结论：Studio 主题包当前不可完整移植

Studio 的签名主题（`themes/longying-ink` 龙影水墨、`themes/yunhe-xianguan` 云鹤仙馆）共 15 个文件、约 330 KB。逐个看依赖后确认**不能移植**：

| 依赖 | 实际情况 |
| --- | --- |
| `fonts.css`（每个主题 111–112 KB，各 101 条 `@font-face`） | 指向 `public/themes/<id>/fonts/` 下的 woff2，**文件不在本地快照** |
| `theme.css` 里的 `hero.webp` | 指向 `public/themes/longying-ink/hero.webp`，**不存在** |
| `index.ts` 的 `assetsEmptyFrames` | 三张 `public/themes/longying-ink/assets-empty-*.webp`，**不存在** |

实测证据：Studio 快照里 `web/public` 整个目录缺失，全树 `*.webp`/`*.woff2` 计数为 **0**；而三向对比记录显示 Studio 新增了 `web/public` **1783 项**（含 198 个 woff2）。也就是说这些二进制资源在 Studio 仓库里存在，但没有被复制进本地分析快照。

如果只把 CSS 和 TS 搬过来，结果是首页 hero 与字体全部 404、主题的视觉签名丢失——这比不做更糟，因为它看起来「移植了」。因此本轮**不移植主题包**，并把 S01/S11 的阻塞原因写进功能矩阵，避免后续重复踩。

好消息是：主题系统的**代码层**可以原样移植，因为目标已有全部前置件——`lib/skin-themes.ts` 的 `SkinDefinition`/`SkinTokens` 与 Studio **结构完全一致**，`lib/canvas-theme.ts`（`canvasThemes`）、`lib/canvas/canvas-appearance.ts`（`CANVAS_APPEARANCE_PRESETS`）、`skin-themes.ts:709` 的 `root.dataset.skin = skin.id` 都在。缺的只是那批二进制资源。

### P2 后续判据

| 部分 | 状态 |
| --- | --- |
| 画布统一文本节点（前端边界） | **已完成** |
| 主题包（龙影水墨 / 云鹤仙馆） | **阻塞**：需先取回 Studio 的 `web/public`（1783 项） |
| `/welcome` 双影片首页 | **阻塞**：同上（视频与海报资源） |
| 其余 Studio 页面/组件 | 多数依赖未移植的后端接口（P3），或同样依赖 `web/public` |

## P3 起步：认证邮件限流（S30）与一次守卫违规的自查

### 认证邮件限流

Studio 的 `auth/email_rate_limit.go` 是纯后端逻辑，目标已有全部前置件（`Host.AllowRequest` / `Host.RequestRetryAfter` 早已在接口里），因此可以直接落地。

| 位置 | 内容 |
| --- | --- |
| `backend/internal/auth/email_rate_limit.go` | 全站双窗口（小时 100 / 24 小时 1000）+ 重置邮件按账号每分钟 1 次 |
| `backend/internal/auth/email.go` | `deliverEmail` 在**真正投递前**扣配额——所有认证邮件共用同一预算 |
| `backend/internal/auth/password_reset.go` | 重置邮件先按账号扣一次，再走原有逻辑 |
| `backend/internal/handler/response.go` | 新增分支：配额耗尽返回 429 + `Retry-After` |
| `service`/`app` 别名 | `EmailRateLimitError` 透出到 handler 可见层 |

刻意保留的语义：

- **先扣后发**：投递失败也保留扣减，避免上游故障被无限重试放大。
- **防枚举**：配额键只含邮箱的 SHA-256 散列，日志里不出现收件人；未知地址消耗同样预算，所以「账号是否存在」不会从限流响应里漏出去。
- **协调服务不可用就 fail-closed**（返回 503），不因为拿不到计数就放行。

验证：5 个用例——小时窗口耗尽后拒绝且 `Retry-After` 正确、两个窗口都被扣减、重置邮件按账号每分钟 1 次且不影响其他账号、配额键不含明文邮箱、协调失败不放行；`internal/auth` 全包通过，`internal/handler`/`internal/app` 相关用例无回归。

### 一次必须记录的自查：我先前引入的两处守卫违规

本轮跑架构守卫时发现 `go test ./internal/architecture` 的报错数是 **24**，而分支既有债务是 **22**。多出来的两条正是**我在前面几轮新增的代码**：

| 文件 | 规则 | 实测 |
| --- | --- | --- |
| `internal/canvas/document/canonical.go` | 圈复杂度 ≤ 20 | `Canonicalize` = 33 |
| `internal/studiomigration/order.go` | 圈复杂度 ≤ 20 | `orderByDependencies` = 21 |

为什么之前没发现：这个测试在基线上本来就 FAIL（22 处旧债务），我在前几轮是「数条数、看有没有我的文件名」，而不是逐条比对集合；条数从 22 变成 24 时我按「仍是 22」放过了。**这种按数量粗筛的做法本身就是错的。**

两处都已按规矩重构（不加基线条目）：

- `Canonicalize` 拆成「解析/提前返回」「节点归一」「metadata 校验」「对比参考合成」四个函数；
- `orderByDependencies` 改成 `dependencyGraph` 结构体 + 逐层取就绪表。

重构后条数回到 **22**，且过滤我的文件名时无任何命中；两个包的功能测试（document 7 个、studiomigration 35 个、database 全包）全部通过。

规则补记：**判据是「我的文件是否出现在违规列表里」，不是「总数是否没变」**。基线 FAIL 的包更要逐条 grep，不能靠计数。

## P3 续：本地磁盘准入（S36 第一段）

S36 在计划里标的是 `three-way: conflict（存储写入路径双方都改）`，整段一次做完风险高。本轮只做其中**边界最清楚、收益最直接**的一段：磁盘准入。

| 文件 | 内容 |
| --- | --- |
| `backend/internal/app/storage_disk_guard.go` | 1 GiB 保留量准入：磁盘信息不可用、目录不可写、写入量为负、剩余空间不足以「容纳本次写入 + 保留余量」都返回 503 |
| `backend/internal/app/task_media_storage.go` | 在作品暂存**落盘之前**调用准入 |

刻意保留的语义：

- 这是**准入判断，不是预留**：并发 IO 仍可能在这之后写满磁盘，所以真正的写入路径依旧要检查每一步 write/sync 的错误并保持可恢复。注释里写清了这一点，避免后人误以为它是保障。
- **采集不到磁盘信息就拒绝**（fail-closed）：`collectSystemDisk` 在部分平台返回零值，若按「未知 = 无限」放行，反而在磁盘满时继续收活。
- 错误是 **503**（稍后重试）而不是 500，并且提示里说明「已有作品不会重新生成」，避免用户反复提交。

验证：14 个用例——空间充足、零字节、刚好用满余量、超出余量、磁盘不可用、目录不可写、剩余低于保留量、刚好等于保留量、负数写入，以及真实磁盘上的小写入通过 / `1<<62` 写入被拒、**路径不是目录时 fail-closed**、保留量常量为 1 GiB。

S36 其余部分（校验和、分片 `X-Idempotency-Key`）**本轮未做**，功能矩阵保持 `in_progress`，不标 `passed`。

`internal/app` 的媒体/存储相关用例（58.9s）无回归；架构守卫仍为 22 处既有债务，我新增的两个文件零命中。

## P3 续：本地资源原子写与分片幂等（S36 收口）

上一轮只做了磁盘准入。本轮补齐 S36 的剩余两段，并**改掉两个断言了旧的不安全行为的旧测试**。

### 1. 本地资源原子写

目标原来的 `writeLocalResourceObject` 直接 `os.OpenFile(dest, O_CREATE|O_WRONLY|O_TRUNC)` 再 `io.Copy`，后果有三条：

- 传输中断会把**已有的完好文件毁掉**（已被 truncate）；
- 声明大小与实际内容不符时静默接受；
- 没有 fsync，断电可能留下半份文件。

改为上游的实现：

| 要求 | 做法 |
| --- | --- |
| 同目录临时文件 | `os.CreateTemp(filepath.Dir(filePath), ".upload-*")`，避免跨卷 rename 失败 |
| 严格大小 | `io.CopyN(…, expectedSize)` 少传报「传输不完整」；再读 1 字节，多传报「实际大小与声明大小不一致」 |
| 持久化 | `file.Sync()` 后再 `Close()` |
| 原子替换 | `os.Rename(tempPath, filePath)`；失败路径 `defer os.Remove(tempPath)` 清理 |
| 准入 | 写入前调用上一轮落地的 `requireLocalDiskCapacity` |

三个调用点（`storeResourceObject`、媒体兜底两处）都传入 `resource.Size`。

### 2. 分片会话识别 X-Idempotency-Key

普通上传一直读 `X-Idempotency-Key` 头，分片会话原先只认 JSON `idempotencyKey`。浏览器在「响应丢失后整段重试」时会因此失去幂等性、重复创建资源。抽出 `resolveUploadIdempotencyKey(jsonKey, headerKey)`：两个来源都为空返回空、只给一个就用它、两个都给且不一致直接 400（说明这不是同一次重试）。

### 3. 两个旧测试的期望被改正（这是行为改善，不是迁就测试）

| 测试 | 原断言 | 问题 | 现在 |
| --- | --- | --- | --- |
| `TestStoreResourceLocalPathUnaffectedByOSS` | 声明 size=512，实际只写 11 字节，且断言成功 | 依赖「不校验大小」的旧行为 | 声明值改为真实长度 |
| `TestBatch4ResourceStoreCancellation…` | 取消后断言目标对象**存在且长度=8** | 等于断言「半份媒体被当成作品发布」 | 改为断言目标对象**不存在**，只有临时碎片被清理 |

第二处尤其重要：旧断言把数据损坏当成正确行为固定了下来。修复后与上游 `TestResourceShortUploadCannotBecomeReadyAndRetryReusesIdentity` 的契约一致。

### 验证

| 检查 | 结果 |
| --- | --- |
| 原子写黄金用例 | `TestLocalResourceAtomicWrite*`：短传 / 多传 / 断连都失败且原文件不变、目录里只剩原文件、随后完整传输能正常替换；非法大小不创建目标文件；成功路径不留临时文件 |
| 幂等标识 | `TestResolveUploadIdempotencyKey` 7 个子用例 |
| 资源与上传回归 | `go test ./internal/app -run "Resource|Upload|Media|Storage"` ok 100.9s |
| handler 全包 | `go test ./internal/handler` ok 113.9s |

S36 标为 `passed`，但**证据里明确写了「未做真实 HTTP 上传端到端」**——单测覆盖的是契约，不是浏览器行为。

### 顺带处理的一处守卫问题

加上幂等标识处理后，`RegisterChunkedUploadRoutes` 从 191 行涨到 197 行，超过了它在 `baseline.json` 里的冻结值 191 —— 这正是「不得增长」的规则要挡的情况。

处理方式不是压缩新增代码，而是**把「开始分片上传」的处理器抽成 `startChunkedUpload`**：注册函数从 197 行降到 **127 行**，随后按规则把基线条目从 191 下调到 127（只能下调或删除）。基线检查随之不再报 `stale_baseline`，我的文件在违规列表里零命中。

这也印证上一轮的教训：判据是「我的文件是否出现在违规列表里」——这次正是靠它发现的。

## P3 续：邀请码注册闭环（数据 → 服务 → 注册网关）

目标此前有邀请码的**表**（v112）但没有任何逻辑。本轮把整条闭环接上：仓库层 → 服务层 → 注册网关。

| 文件 | 内容 |
| --- | --- |
| `backend/internal/repository/invitations.go` | `ErrInvitationInvalid`、`ActiveInvitation`、`Invitations`、`InvitationUses`、`CreateInvitation`、`RevokeInvitation`、`CreateInvitedUser` |
| `backend/internal/auth/invitations.go` | `InvitationRequired()`、`registrationInvitation()`、管理员创建/列表/明细/撤销 |
| `backend/internal/auth/auth.go` | `RegisterRequest.InviteCode`；注册网关按开关校验邀请码并传给落库 |
| `backend/internal/auth/auth_registration_persist.go` | 从 `auth.go` 抽出的落库逻辑 + 邀请码分支 |

几条关键语义（与上游一致）：

- **只存摘要**：邀请码原文只在创建时返回一次，库里存 HMAC 摘要；校验一律按摘要比对。
- **并发不超发**：兑换用条件 `UPDATE … SET used_count = used_count + 1 WHERE … used_count < max_uses`，只有把计数从「未满」推到「已满」的那一次拿到 `RowsAffected=1`；扣用量、建用户、写使用明细在同一事务里。
- **档位由邀请码决定**：兑换时用邀请码上的计价档位覆盖用户自带值——邀请码是这个档位唯一的公开来源。
- **不泄露码空间**：「没填」「长度不对」「已过期」「已撤销」「已用完」对外都是同一句「邀请码无效、已过期或已用完」。
- **不强制时仍校验**：`CANVAS_INVITATION_REQUIRED` 关闭时允许不填，但填了就必须有效。

### 验证

7 个用例：形状与状态校验（含大小写不敏感、摘要一致）、过期与撤销拒绝、可选模式、创建时只存摘要且写审计事件、创建参数边界（次数/有效期/档位/非管理员）、兑换扣用量并套用档位且**失败兑换不建用户**、以及端到端「无码被拒 → 有码注册成功 → 用户拿到特别邀请档位 + 邀请码用量 +1」。

`internal/auth` 3.3s、`internal/repository` 11.5s、`internal/app` 注册相关 22.3s、`internal/handler` 认证相关 6.9s 全通过。

### 撞到三处守卫，都靠拆分解决

接完注册网关后 `internal/auth/auth.go` 触发三个违规：

| 规则 | 实测 | 处理 |
| --- | --- | --- |
| `auth.go:file_lines` | 619 行（上限 600，无基线） | 把 `persistRegisteredUser` 与新的邮箱校验抽到 `auth_registration_persist.go`，降到 **562 行** |
| `Service.Register:complexity` | 39（冻结值 38） | 把「邮箱必填 + 域名校验」两段合成一次调用，降到 **36**，并按规定把基线从 38 **下调**到 36 |
| `Service.Register:lines` | 133（冻结值 128） | 同上拆分后回到基线以内 |

一个值得记的点：**拆分不是为了让数字好看，而是这次拆出来的两个函数本身就该独立**——`persistRegisteredUser` 是「把用户写进库」的完整职责，放在 600 行的 `auth.go` 里本来就该搬走。

### 一次未能复现的失败（如实记录）

首次跑 `go test ./internal/auth` 时 `TestPasswordResetRecordsSkipReasonsAndDeliveries` 失败过一次；单独重跑、以及连续三次整包重跑都通过。该用例走的是 `nopHost`（`AllowRequest` 恒为 true），与本轮新增的配额逻辑没有机制上的联系，因此记为**未复现的偶发失败**，没有改测试去迁就它。

保留这条记录的原因：如果后续再见到同一用例失败，说明存在真实的时序或共享状态问题，不能因为「重跑就好了」而放过。

### 仍未做

邀请码的**管理员 HTTP 接口**（列表/创建/撤销/使用明细的路由与 OpenAPI）本轮没有接，只在服务层可用。功能矩阵里 S02/S03 保持 `in_progress`。

## P3 收口：邀请码管理员接口与 OpenAPI

上一轮邀请码只在服务层可用；本轮把四条管理接口接到 HTTP 并写进规范。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/admin/invitations` | 分页列表，`Cache-Control: no-store` |
| POST | `/api/admin/invitations` | 创建；**明文邀请码只在本响应返回一次** |
| GET | `/api/admin/invitations/{id}/uses` | 使用明细 |
| POST | `/api/admin/invitations/{id}/revoke` | 撤销；重复撤销返回 404 |

分层按仓库既有约定走：`handler/invitations.go` → `service` 别名 → `app/auth_bridge.go` 单 return 透传 → `auth` 域实现。新路由写进了 `openapi.yaml`，**没有**往 `openapi-route-baseline.txt` 里加条目。

### 撞到的问题与处理

**1. 不能把注册调用塞进已冻结的函数。** `registerAdminUserRoutes` 基线是 168 行，加一行就超。改为像之前的供应商账单那样，在 `RegisterAdminRoutes` 里单独加一行 `registerInvitationRoutes(r, svc)`。

**2. OpenAPI 契约测试把问题暴露得很准。** 加完路由后 `TestOpenAPIRouteContract` 直接列出四条未登记路由——这正是「新增路由应写进规范，不往基线里加」的护栏在起作用。

**3. 第一次写规范把 YAML 写坏了。** 响应描述里写了 `data 为 { items, total }`，内层花括号破坏了流式映射，YAML 解析在第 226 行报 `',' or '}' must be specified`，连带 `TestAgentRunReadQueryMatchesOpenAPI` 一起失败。改成加引号的完整描述后两个测试都通过。

这次失败很有价值：**它证明测试真的会读规范文件**，不是摆设。

### 验证

| 检查 | 结果 |
| --- | --- |
| 路由注册 | `TestInvitationAdminRoutesAreRegistered` 四条全在 |
| OpenAPI 契约 | `TestOpenAPIRouteContract`、`TestAgentRunReadQueryMatchesOpenAPI` 通过 |
| handler 全包 | `go test ./internal/handler` ok 113.0s |
| 架构守卫 | 无 stale、无新增，`invitations.go` / `auth.go` 零命中 |

邀请码闭环到这里**从数据库到 HTTP 全部可用**。

## P3 续：内容审核服务层（S05 + S35 后端）

目标的审核**表和模型**从 v113 起就在，但没有任何逻辑。本轮补上仓库层与服务层。

| 文件 | 内容 |
| --- | --- |
| `backend/internal/repository/moderation.go` | 案件读取/列表、创建（带每日上限）、乐观锁更新、事件追加、资源留证、删除前置校验、巡查记录、隔离同步 |
| `backend/internal/app/moderation.go` | 举报提交、用户/管理员列表、详情、处置动作、巡查记录、导出、举报联系方式设置 |

三条不变量写进了代码，也写进了测试：

- **举报不可改写**：处置只能追加事件；案件行用版本号做乐观锁，版本过期返回 409「请刷新后重新处理」。
- **留证优先于删除**：`RequireNoModerationHolds` 要求资源删除事务在创建外发任务前调用；隔离中的资源删除返回 409「资源已被审核留证」。
- **举报内容不外泄**：普通用户列表会清掉 `evidenceJSON`、`resourceSnapshot`、`reporterId` 三个字段。

并发与限流：

- 创建举报前 `SELECT … FOR UPDATE` 锁住举报人，并发标签页无法绕过 **24 小时 20 条**上限（返回 429）。
- 留证与隔离用 `FOR UPDATE` 锁住资源行，把「留证保留」和「删除」串行化。
- 隔离/放行后调用 `SyncModerationBlock` 按「是否仍有隔离中的案件」重算资源标记，避免多个案件互相覆盖。

### 验证

6 个用例：输入校验（未知类别、说明过短、缺位置、证据超过 6 份、匿名）、每日上限第 21 条被 429、用户列表隐藏内部字段而管理员可见、隔离后资源受删除保护且放行后解除、结案必须填回复 / 版本过期 409 / 未知动作拒绝、巡查记录与举报联系方式（含非法邮箱、越界巡查间隔、非管理员改设置）。

`internal/app` 审核用例全通过，`internal/repository` 11.2s 通过，架构守卫无新增、无 stale。

### 本轮未做（如实标注）

- **举报的 HTTP 接口**（`/abuse/*`、`/admin/moderation/*`）未接。
- **证据私有读取**（`PrepareModerationEvidence`）未移植：它要复用资源分段读取与 `assets.ResourceAccess` 的私有旁路，属于资源投递链路的改动，单独一轮做更安全。
- ~~**隔离对用户侧资源访问的拦截**未接到投递路径~~ —— **下一轮已补齐，见下节。**

## P3 补齐：隔离对读取与生成链路的拦截

上一轮我自己写下的缺口是「隔离只保护删除、不阻止读取」。本轮把它补掉，否则这套审核名不副实。

### 三处闸门

| 位置 | 作用 |
| --- | --- |
| `app/resource_access.go` `prepareResourceDelivery` | 用户侧投递前拒绝受隔离资源（403） |
| `app/provider_resource_helpers.go` `providerResourceURL` | **所有把资源交给上游模型的路径都经过这里签名**，在此兜底 |
| `app/provider_resource_helpers.go` `ResourceForUser` | Provider worker 读取资源的 service 层入口 |

为什么把主要闸门放在 `providerResourceURL`：目标里有大量直接调用 `s.repo.ResourceForUser(...)` 的路径，逐个加校验既容易漏又难维护；而资源要进入生成链路**必须**经过 `providerResourceURL` 签名，在那里拦截一次就覆盖全部上游交付。

管理员查看证据走 `PrepareResourceDeliveryAsAdmin`，**不经过**这些闸门——审核必须能读到被隔离的内容，否则没法工作。

### 验证

两个新用例：

- `TestQuarantinedResourceIsNotDeliverableToOwner`：未隔离时投递描述正常返回；隔离后返回 403 且提示提到「隔离审核」。
- `TestQuarantinedResourceCannotReachProvider`：隔离后 `ResourceForUser` 与 `providerResourceURL` 都拒绝。

`internal/app` 审核/资源/Provider 相关 66.9s 通过，架构守卫无新增。

### 仍未做

- 举报的 HTTP 接口（`/abuse/*`、`/admin/moderation/*`）仍未接。
- 证据私有读取（`PrepareModerationEvidence`）未移植。

## P3 收口：举报与审核的 HTTP 接口

上一轮审核只有服务层。本轮把 12 条接口接到 HTTP 并写进规范。

| 分组 | 路由 |
| --- | --- |
| 用户侧 | `GET /api/abuse/contact`、`POST /api/abuse/reports`、`GET /api/abuse/my`、`POST /api/abuse/evidence` |
| 后台 | `GET/PUT /api/admin/moderation/settings`、`GET/POST /api/admin/moderation/patrols`、`GET /api/admin/moderation/cases`、`GET /api/admin/moderation/cases/{id}`、`POST …/actions`、`POST …/export` |

实现要点：

- 所有审核响应带 `Cache-Control: private, no-store`——举报与处置记录不进任何共享缓存。
- `moderationActor` 把「登录」与「管理员」两类校验收在一处，避免每个处理器各写一遍。
- JSON 请求体统一 `MaxBytesReader` 32 KiB；证据上传 21 MiB 上限（业务侧再卡 20 MiB）。
- 公开组与后后台组拆成两个注册函数：`RegisterModerationRoutes` 放在 `api.go`，`registerAdminModerationRoutes` 放在 `RegisterAdminRoutes`，与仓库既有约定一致（Studio 原本是一个函数）。

### 验证

| 检查 | 结果 |
| --- | --- |
| 路由注册 | `TestModerationRoutesAreRegistered` 十二条全在 |
| OpenAPI 契约 | `TestOpenAPIRouteContract` 通过（12 条已写入规范，未加基线条目） |
| handler 全包 | `go test ./internal/handler` ok 115.0s |
| 架构守卫 | 无 stale、无新增 |

### 仍未做（如实保留）

- **证据私有读取** `GET /admin/moderation/cases/{id}/resources/{resourceId}` 没有接：它依赖 `PrepareModerationEvidence`，需要复用资源分段读取与 `assets.ResourceAccess` 的私有旁路，属于资源投递链路改动，单独一轮做更安全。**当前管理员无法在后台直接查看举报证据文件**，只能看到证据资源的编号与元数据。

## P3 完成：证据私有读取

上一轮标注的最后一个审核缺口——管理员看不到证据文件——本轮补上。

### 做法

`app/moderation.go` 新增 `PrepareModerationEvidence`，`handler/moderation.go` 新增
`GET /api/admin/moderation/cases/{id}/resources/{resourceId}`。

授权链严格三步：

1. 先走 `AdminModerationDetail`（含 `RequireAdmin`），拿不到案件直接失败；
2. `resourceId` 必须**等于案件关联资源**或**在证据清单里**，否则 404「证据不属于此审核记录」；
3. 读取前追加 `evidence_view` 事件，事后可审计谁看过哪份证据。

这是对整个隔离机制的**有意旁路**：只有被某条审核记录授权过的管理员能读到字节。这里不做公共 CDN 重定向、不签发对外地址、响应头是 `private, no-store`——证据不经过第三方。

读取复用既有的 `openResourceRange`（它内部没有隔离校验），所以不需要像上游那样另造一个 `openResourceRangeForReview`。

### 顺带修的一处守卫

把证据路由塞进 `registerAdminModerationRoutes` 后该函数涨到 **128 行**（上限 120），触发违规。把证据路由抽成独立的 `registerModerationEvidenceRoute` 并单独调用——顺带让这条「刻意旁路」在代码结构上就与普通后台接口分开，更好审。

### 验证

`TestPrepareModerationEvidenceAllowsOnlyLinkedResources`：先把证据资源隔离（证明读取确实是旁路），管理员能读到真实字节且内容一致；同一次上传但未关联的资源被拒；普通用户被拒；读取后事件表里存在 `evidence_view`。

`internal/handler` 全包 114.2s 通过，审核相关 7 个用例全绿，架构守卫无新增、无 stale，OpenAPI 契约通过（新路由已写入规范）。

### 审核功能到此闭环

| 能力 | 状态 |
| --- | --- |
| 举报提交 / 每日上限 / 用户列表 | ✅ |
| 管理员列表、详情、处置、巡查、导出 | ✅ |
| 留证、删除保护 | ✅ |
| 隔离拦截读取与上游交付 | ✅ |
| 证据私有读取 | ✅ 本轮 |
| 举报 HTTP 接口 | ✅ |

## P3 续：会员服务与内容分级

目标有会员的两张表（v111）但零逻辑。本轮补上仓库层、服务层与 6 条接口。

| 文件 | 内容 |
| --- | --- |
| `backend/internal/repository/membership.go` | 授权读取、内容目录（**永不取正文**）、内容读取、保存 |
| `backend/internal/app/membership.go` | 会员状态计算、内容分级访问、管理员维护 |
| `backend/internal/handler/membership.go` | 6 条路由 |

三条语义：

- **等级取当前有效的最高档**：过期与未开始的授权都不算；`pro` 高于 `creator`，即使 `creator` 到期更晚也显示 `pro`。
- **连续续期合并**：同档位首尾相接的预付费续期会合并成真正的到期时间，而不是只显示第一段。
- **正文永远不进目录**：`MembershipContents` 连 `body` 字段都不 `.Select`；只有 `GET /membership/contents/{id}` 在通过启用状态与等级校验后才返回正文。

内容门槛的判定顺序是刻意的：**未启用内容对普通用户返回 404 而不是 403**——不能让草稿的存在性泄露出去。

### 验证

5 个服务层用例 + 1 个路由用例：

- 无有效授权时 `free` 且无到期时间（过期与未开始的授权都被排除）
- 多档位取最高档（含到期时间断言）
- 三段连续续期合并为最晚到期
- 内容门槛：creator 能读 creator、读不到 pro、未启用返回 404、管理员不受等级限制但目录仍无正文、普通用户目录只见已启用两条
- 保存校验（无效等级、空正文、更新不存在、非管理员）与审计事件落库

`internal/handler` 全包 109.8s、`internal/repository` 10.3s 通过，OpenAPI 契约通过（6 条已写入规范），架构守卫无新增无 stale。

### 测试夹具的一处纠正

首版用例给多个授权填了空 `payment_order_id`，触发唯一索引冲突。**这是夹具不真实，不是代码有问题**：真实授权必然来自一笔支付订单，`payment_order_id` 唯一正是「一单一授权」的约束。改夹具而不是放宽断言。

### 本轮未做（如实标注）

- **支付发放会员**（`grantPaymentMembership`）没有移植：它要串起支付订单结算、积分充值、存储扩容三条链路，必须与支付集成一起做，单独抠出来会留下半条事务。
- **特别邀请定价**没有移植：它依赖 `imagebilling` 包（目标没有）与 `ChannelModelPriceTier` 的定价分层，需要连同计价链路一起移植。

## 前端首次验证 + MCP 仓储层（U02 起点）

### 1. 前端终于跑了类型检查与构建

此前只改过画布节点迁移的前端代码却从未验证。本轮补上：

| 检查 | 结果 |
| --- | --- |
| `bun run typecheck`（tsc --noEmit） | 通过 |
| `bun run build`（tsc + vite build） | 通过，11.25s |
| `bun test src/lib/canvas/migrate-canvas-node-model.test.ts` | 7 pass |
| `bun run test`（唯一调度入口） | **3539 pass / 7 skip / 13 fail** |

### 2. 那 13 个失败是 Windows 换行伪影，不是功能缺陷

逐个查证了三个不同类型的失败，根因完全一致：

| 用例 | 失败方式 | 根因 |
| --- | --- | --- |
| `canvas-keyboard` | 断言源文件包含 `"event.preventDefault();\n                copySelectedNodes();"` | 文件是 CRLF，断言里是 LF |
| `canvas-resource-mention-editor` | `Received: ""` | 用 `indexOf("\n}\n")` 截取函数体，CRLF 下找不到，`slice` 得到空串 |
| `canvas-media-performance` | `Received: ""` | 同上 |

这类「源码断言」测试在 LF 检出（CI）下成立，在当前 `core.autocrlf=true` 的 Windows 工作区必然失败。**我改动的 4 个 web 文件与这些失败无关**：`git log --oneline <base>..HEAD -- web/src/pages/canvas/use-canvas-keyboard.ts` 为空。

结论：前端没有因移植引入的新失败；但**这 13 项在当前环境未通过**，如实记录，不声称「前端全绿」。

### 3. MCP 仓储层落地（U02 的第一步）

先纠正上一轮一处**错误判断**：我曾把 MCP 记为「本地无参考实现」。实际上 Studio v1.8.6 有完整 MCP 实现（`app/mcp.go`、`repository/mcp.go`、`repository/mcp_quota.go`、`handler/mcp.go`、`outbound/mcp.go`、`model/models_mcp.go`），只是类型名与我先前的猜测不同。模型逐字段比对结果：5 个结构体、36 个字段**完全一致**，可以直接移植。

本轮移植了仓储层两个文件：

| 文件 | 内容 |
| --- | --- |
| `repository/mcp_quota.go` | 64 MB 账号级配额、按真实字节回溯计量、回执过期清理（保留 id 与指纹） |
| `repository/mcp.go` | 模板目录与级联清空、连接 CRUD 与版本 CAS、授权名单、回执抢占与结算 |

关键不变量：

- **加锁顺序固定**：Agent run → 配额 → 模板 → 连接；模板编辑反向只减少用量，任何网络 IO 期间不持锁。
- **改模板即作废密钥**：更新模板会原子清空所有已安装连接的参数密文、探测结果与授权，`revision + 1`，并释放对应配额。
- **回执先抢占后外呼**：`ClaimMCPExecution` 用主键冲突实现幂等；被中断的调用不会自动重发。
- **过期只清正文**：`PruneMCPExecutionResults` 把结果正文清空、状态置 `expired`，但保留 id 与指纹，防止外部效果被重放。

### 4. 移植中发现的真实计费不对称问题

首版用例里「创建后删除」报配额错误。查因：创建时按**内存里**的空 JSON 字段算增量（约 1024+长度），删除时按**库里读回**的默认值 `[]` 算减量（更大），于是减出负数被 `bytes + delta >= 0` 拒绝。

这不是测试的锅，是配额记账对调用方的隐含要求：**创建连接时必须显式写入 `[]`/`{}` 这些 JSON 默认值**，否则增减不对称。已在测试里按真实形态构造（`mcpTestConnection`），并在下一轮移植应用层时确保同样成立。

### 验证

8 个仓储用例全通过，`internal/repository` 全包 10.8s 通过，架构守卫无新增无 stale。

### 仍未做

- MCP 的应用层（`app/mcp.go`）、HTTP 接口、`outbound` 客户端与 Agent 工具桥接。
- 站点访问记录（U04）、Agent 存储限额（U08）仍是只建表。

## P7 起点：后端全量分片验证，发现并修复迁移工具漏表

### 为什么现在做

此前各阶段只跑受影响包的测试。这一轮按项目自己的分片方式跑完整后端：

| 检查 | 结果 |
| --- | --- |
| `go-test-shard.mjs rest` | 通过，仅 `TestWorkspaceArchitecture`（继承的 22 处 baseline）失败 |
| shard 1 | 全绿 |
| shard 2 / 3 / 4 | 仅 `TestSettingsEncryptionKey*`（Windows 权限语义）失败 |
| `go vet ./...` | 通过 |
| `check-architecture-baseline` | 通过（无新增、无 stale） |
| `go test ./internal/app -run TestAgentToolSchemaArtifactMatchesRuntime` | 通过 |

### 发现：迁移工具漏登记 22 张表

`cmd/migrate-sqlite-postgres` 第一次跑就红了，逐张列出「initialized schema table missing from copy list」：

```
moderation_cases, moderation_events, supplier_bill_reconciliations,
studio_migration_runs, studio_migration_batches,
channel_websites, channel_catalog_snapshots, channel_protocol_selections,
site_traffic_events, creation_conversations, creation_conversation_messages,
creation_conversation_resources, mcp_server_templates, mcp_connections,
mcp_tool_executions, mcp_connection_grants, mcp_storage_usages,
agent_storage_usages, yingce_schema_migrations,
official_assets, official_asset_imports, official_asset_recommendations
```

这是我这几轮新增表时的真实疏漏：只写了迁移，没同步搬迁清单。后果不是「测试红」这么轻——**用这个工具把 SQLite 搬到 PostgreSQL 时，这 22 张表会被静默跳过**，会员、邀请码、审核、MCP、官方素材全部丢数据。

修复：

1. 新增 `database/studioPortModels()`，把 26 个模型登记进 `Models()`。它们仍由各自迁移 AutoMigrate，**不参与 v1 初始化**，升级边界不变。
2. 二开独立账本类型从 `yingceSchemaMigration` 导出为 `YingceSchemaMigration`，一并登记，账本本身也能搬。
3. 搬迁清单按父表在前补齐；`mcp_server_templates` 用 `migrateSeededTable` 覆盖目标端内置模板，避免主键冲突或重复。

修复后 `cmd/migrate-sqlite-postgres` 与 `internal/database` 全通过。

### 教训

这个缺陷 `go build`、`go vet`、单包测试全都发现不了，只有跑全量分片才会暴露。此前的「跑受影响包」策略在**跨包契约**（迁移清单 ↔ 模型注册表）上是盲的。

## P7 续：跑通项目权威门禁，并更正一处错误的「通过」记录

### 先说更正

本轮执行 `bun scripts/verify-before-push.mjs --only backend --mode full`，才发现
`go run ./cmd/check-architecture-baseline` **退出码一直是 1**。

此前若干轮我写「权威门禁通过（无新增、无 stale）」，依据是 `grep stale_baseline|new_violation`
没有输出——但该工具输出里根本没有这两个词。**空输出被我当成了通过**，这是自检方法错误。

实际情况：22 处超限全部落在 8 个 `cloud_agent_*` 文件，`git diff --name-only <base> HEAD`
对这批文件为空，属继承问题；且部分基线条目冻结值（如 61）低于实测值（91），即使不改代码也必然判为增长。

结论改为：**本分支新增代码零违规，但仓库级门禁在干净基线上就是红的。**

### 权威门禁执行结果

10 项检查，3 项通过、7 项失败，总用时 401.3s。

| 检查 | 结果 | 原因 |
| --- | --- | --- |
| backend:app-shard-1 | PASS | — |
| backend:vet | PASS | — |
| backend:tool-contract | PASS | — |
| backend:app-shard-2/3/4 | FAIL | 仅 `TestSettingsEncryptionKey*`（Windows 权限语义） |
| backend:full（rest） | FAIL | 仅 `TestWorkspaceArchitecture`（继承的 22 处） |
| backend:baseline | FAIL | 同上，继承问题 |
| backend:gofmt | FAIL | 2140 个文件全是 CRLF 伪影 |
| backend:agent-lint | FAIL | golangci-lint 二进制版本过旧，读不了 Go 1.25 导出数据 |

**没有任何一项失败可归因于本分支改动的代码。** 但也不能因此声称门禁通过——脚本明确写了
「A plan is not an execution result」，而这里是执行结果不通过。

### 文档同步

`docs/content/docs/backend/http-api.mdx` 补了四节：注册邀请码、举报与内容审核、会员与内容分级、
上传与本地资源写入。前三者此前只存在于 OpenAPI，缺行为说明；第四节把原子写与幂等头的规则写进了专题文档。

文档站验证：

| 检查 | 结果 |
| --- | --- |
| `cd docs && bun install --frozen-lockfile` | 286 包，16.3s（未改 `bun.lock`） |
| `bun run types:check` | 通过 |
| `bun run build` | 通过（57 条静态路径预渲染） |

### 版本号

按仓库约定，`VERSION` 里的 commit 取 bump 之前的 HEAD：本轮设为 `v1.8.3(17a773c)`。
`node scripts/changelog.mjs --check` 通过。

## P7 续：用 LF 会话分辨「环境伪影」与「真实失败」

### 方法

`git -c core.autocrlf=false worktree add --detach .local/worktrees/lf-verify HEAD` 建了一个
全 LF 检出的临时工作区（同一个 HEAD、同一份代码），把 `web/node_modules` 用 junction 挂进去，
然后在那里重跑同样的检查。这样能把「换行导致的失败」和「代码/环境的失败」彻底分开。

### 结果矩阵

| 检查 | CRLF 工作区 | LF 工作区 | 归因 |
| --- | --- | --- | --- |
| `gofmt -l .` | 2140 个文件 | **0 个** | 换行伪影 |
| 前端全量测试 | 3539 pass / 13 fail | **3549 pass / 3 fail** | 10 项换行伪影 + 3 项继承 |
| 架构基线门禁 | 22 处，退出 1 | 22 处，退出 1 | 继承代码，与换行无关 |
| `TestSettingsEncryptionKey*` | 失败 | 失败 | Windows 文件权限语义 |

三个结论因此从「推测」变成「已验证」：

1. **gofmt 门禁失败 100% 是换行**：LF 检出下 0 发现，而不是我改的文件有问题。
2. **13 个前端失败里有 10 个是换行**：断言里写死 `\n`、文件里是 `\r\n`；LF 检出后自然通过。
3. **剩下 3 个不是换行，也不是本次移植**：world-model 分支把错误文案从「预演台」改成了「世界引擎」，
   但测试仍断言旧文案：

   ```
   Expected substring: "缺少预演台引导的用户 scope"
   Received message:  "缺少世界引擎引导的用户 scope"
   ```

   在 `0fa00589e`（本分支起点）上核对：源码已是「世界引擎」，测试仍是「预演台」，
   而 `git diff --name-only <base> HEAD` 对这两个文件为空——**这是继承的测试/代码漂移**，
   修它属于 world-model 分支自己的事务，移植方不应顺手改它的文案或断言。

### 顺带确认的两件事

- 架构基线门禁在 LF 检出下**同样失败**，所以上一轮记录的「继承的 22 处」结论成立，不掺换行因素。
- `TestSettingsEncryptionKey*` 在 LF 下同样失败（`key permissions = 666`），确认是 Windows
  文件权限语义，不是换行。

## P3 尾：imagebilling 计价库移植 + 功能矩阵按实况重算

### 1. `imagebilling` 计价库

图片按用量计费是 v128 三张表（`channel_model_price_tiers` / `billing_orders` / `logical_models` 的图片用量列）
所服务的能力，但目标此前只有列、没有算法。本轮移植 `backend/internal/imagebilling`（上游 v105 `image_usage` 模式）：

| 函数 | 语义 |
| --- | --- |
| `Validate` / `ValidateUsage` | 价格定义与用量快照的边界校验；缺失或越界一律报错 |
| `Amount` | 免费张数只抵输入图，输出按像素落档逐张相加，最后**只舍入一次** |
| `Reserve` | 预留按「最贵档位 × 最大张数」计算，因为预留时还不知道实际像素 |
| `MapPrices` | 对整份价格定义套用换算（例如特邀价固定加价），返回副本不改原对象 |

关键取舍：全程整数微积分 + `big.Int`，不经过浮点；`Reserve` 取最高档而不是平均档，宁可多留不可少留；
价格缺失不兜底成 0——**兜底成 0 就等于免费**。

6 个用例覆盖：像素边界（含恰好等于上界）、混合档位、预留取最高档、缺少尺寸/越界像素/重复边界/
负数张数拒绝、只舍入一次、`MapPrices` 不改原对象、缺失价格不被当成免费、非法倍率拒绝。
包角色已登记为 `domain`（纯计算，不碰数据库与外部服务）。

### 2. 为什么没有接线特邀计价

`special_invited_pricing.go`（122 行）在 Studio 里挂在四处：`finance.go` 两处计价、`model_catalog.go`
目录展示、`model_router_attempts.go` 路由尝试。它同时影响**展示价格**与**实际扣费**。

只接展示会让特邀用户看到特邀价却被扣标准价；只接扣费会让用户看不到自己应付的价。**必须一起接**，
而这属于每一笔生成都走的结算链路。剩余轮次不足以在有真实扣费影响的链路上做完并验证，因此：

- 已移植：纯计算库 `imagebilling`（本轮）。
- 未移植：`special_invited_pricing.go` 及其四处接线。

这条在功能矩阵里保持未完成，不写成「已支持特邀计价」。

### 3. 功能矩阵按实况重算

矩阵由 `feature_matrix.py` 生成，路径会逐条校验存在性。本轮按已有证据更新 5 行：

| 行 | 旧状态 | 新状态 | 依据 |
| --- | --- | --- | --- |
| M01 真实数据迁移 | in_progress | **passed** | 真实副本 172 表 / 114,594 行跑通 inspect→plan→import→verify；169 表逐行比对 0 差异；中断续跑、备份恢复、版本门禁均演练 |
| S35 举报与人工审核 | in_progress | **passed** | 12 条路由 + 服务/仓储层 + 8 个用例；隔离同时阻断读取与上游交付；证据读取记事件 |
| S05 举报申诉页 /safety | pending | in_progress | 后端三条接口完成，页面未移植 |
| U02 MCP | pending | in_progress | 仓储层与配额完成，领域包 1759 行未移植 |
| U08 统一文本节点/会话历史/存储限额 | pending | in_progress | 文本节点后端 v129 + 前端边界完成，另两项仍只有表 |

当前分布：passed 4、in_progress 6、pending 30、retained_disabled 4、blocked_external 9。

## P7 收尾：交付文档重写

多轮追加让两份操作文档出现质量问题，本轮按现状重写而不是继续追加。

### `release-readiness.md` 重写

原文件有两个硬问题：

1. **章节重号**：`## 4`/`## 5`/`## 6` 各出现两次。
2. **自相矛盾**：§4「未验证清单」写着「真实 PostgreSQL 上的迁移与迁移工具」未验证、「真实副本上完整 inspect→plan→import→verify」未验证，
   而 §5 与阶段表又说这些已经完成。同一份文档两种结论，等于没有结论。

重写后结构：三层状态 → 阶段状态 → 已验证项与命令 → 权威门禁逐项归因 → LF 会话分离 → 架构门禁更正 →
未验证清单 → 上线门槛 → 风险 → 变更记录。所有历史「未验证」项按实际结果重新归类。

### `runbook.md` 修正三处

| 问题 | 原内容 | 修正 |
| --- | --- | --- |
| 目标版本写错 | `确认 {"current":117,"expected":117,"ready":true}` | 改为 129（v118–v129 已落地） |
| §8 表格被段落打断 | 「回滚 = 把连接串指回原库」插在表格最后三行之前 | 表格行归位，段落移到表格之后 |
| §9「当前未完成」全部过期 | 称未跑真实副本四段、未做中断续跑、未验证 PostgreSQL 路径、上游迁移未实现 | 改写为「已完成的演练」（附具体数字）与「仍然必须人工完成的部分」 |

执行手册写错比代码写错更危险：照着做的人会重复劳动或不信文档。最后一条「上游 12 个迁移尚未实现，plan 必然判 need_model，
这是第 2 步就要停下的条件」——它现在是**错的**，会把正常的迁移卡在第二步。

### 新增 `handoff.md`

面向接手者的交接摘要：分支与基线、已可用能力表、三条推荐起点的价值/风险排序（MCP 领域包、特邀计价接线、前端页面）、
接手前必须知道的三件事（架构门禁本就红、CRLF 影响、读退出门禁要看退出码而不是 grep）、可复现的环境事实。

文中引用的每个路径与 Studio 侧文件大小都核对过实际文件。

### 一处数字纠正

`studiomigration` 的用例数此前记为 27，实测 35 个测试函数；已更正 `release-readiness.md` 中的引用。

## P4 续：nginx 网关收口（S37）

目标原来的 `nginx.conf` 对所有未知路径执行 `try_files $uri $uri/ /index.html`——**任何拼错的文件路径都会返回 200 的 HTML**，
部署文件若被误拷进静态根也会照原样服务出去。本轮按 Studio 的形态收口。

### 四项改动

| 改动 | 作用 |
| --- | --- |
| `map $uri $canvas_spa_route` 白名单 | 只有 `web/src/router.tsx` 里真实存在的路由才回退到 SPA |
| `map $uri $canvas_blocked_static_path` | 点文件（`.well-known` 除外）、`/src`、`/node_modules`、`/backend`、`.git`、锁文件、compose 文件、Dockerfile、nginx.conf、`backup|dump` 一律 404 |
| `server_tokens off` + `X-Robots-Tag: noindex, nofollow` + `robots.txt` 整体禁抓 | 内部工作台不应被收录 |
| 统一 404 出口 `@not_found` | `text/plain` + `Cache-Control: no-store`，不再返回 HTML 错误页 |

白名单按**目标仓库自己的**路由表重建（`/dev/folders`、`/dev/previs-repro` 等 world-model 独有路由），
不是照抄 Studio 的列表——两边路由已经分叉，抄错了会把真实页面打成 404。

### 验证：用真实 nginx 跑行为断言，不是只看语法

`nginx -t` 只能证明语法。本轮在一次性容器里用真实的 `nginx:alpine` 加载该配置，配一个临时静态根，
逐条探测（容器已删除，端口只用 `127.0.0.1`）：

| 请求 | 期望 | 实测 |
| --- | --- | --- |
| `/`、`/create`、`/canvas/abc`、`/admin/settings/storage`、`/share/canvas/tok`、`/dev/folders` | 200 HTML | 200 `text/html` |
| `/toolbox/image`、`/skills/x/edit`、`/projects/p1/e/e2` | 200 HTML | 200 `text/html` |
| `/assets`、`/assets/`、`/inspirations(/)`、`/welcome/`、`/canvas/`、`/admin` | 200 HTML | 200 `text/html` |
| `/not-a-route`、`/admin/nope` | 404 非 HTML | 404 `text/plain` |
| `/assets/missing.js` | 404 非 HTML | 404 `text/plain` |
| `/package.json`、`/.env`、`/src/main.tsx`、`/Dockerfile` | 404 | 404 `text/plain` |
| `/robots.txt` | 全站 Disallow | 200 `User-agent: *` / `Disallow: /` |
| `/assets/app.js`（真实文件） | 200 JS | 200 `application/javascript` |
| `/api/health` | 转发到后端 | 502（容器内无后端，证明仍走代理而非 SPA） |

所有响应都带 `X-Robots-Tag: noindex, nofollow`。

### 过程中修掉的一个自己引入的问题

首版给 `/assets/` 单独留了 `@missing_asset` 命名位置，结果缺失资源返回的是 **nginx 默认 HTML 错误页**
且丢了 `X-Robots-Tag`（该位置自己的 `add_header` 会终止继承）。改成让资源 404 统一走 `@not_found`，
并把 `X-Robots-Tag` 补到资源位置后，实测变为 `text/plain` + 头齐全。

这类问题 `nginx -t` 完全发现不了——只有真的发请求看响应才会暴露。

## P7 续：功能矩阵一致性审计

矩阵由脚本生成，路径会逐条校验存在性，但**状态字段**一直是人手维护的，容易被忘掉。本轮补了一个审计脚本
（`.local/studio-world-model-evidence/tools/audit_matrix.py`），对生成结果做四项检查：

1. 每行声明的 `target_paths` 必须真实存在；
2. 标为 `passed` 的行必须至少有一个存在的目标文件——否则就是「声称完成却拿不出产物」；
3. 标为 `pending`/`in_progress` 但目标路径全部存在的行单独列出，供人工复核（不判失败，因为目标仓库常有同名但未移植的文件）；
4. 生成器本身的路径校验（源侧对照 Studio 树）继续生效。

### 审计发现并修正的三处

| 行 | 问题 | 修正 |
| --- | --- | --- |
| S35 举报与人工审核 | 标 `passed`，但 `target_paths` 是 `["none"]`——声称完成却没有任何产物登记 | 填上实际落地的 4 个文件，并按现状重写证据 |
| S24 邀请内测 | 标 `in_progress`，证据停留在「schema 已落地 + 4 条路由」，而服务层/网关强制校验/13 个用例早已完成 | 改为 `passed` |
| S31 供应商账单对账 | 同上，证据停留在「schema 已落地 + 2 条路由」 | 改为 `passed` |

**低估进度和夸大进度都算记录失真**，S24/S31 属于前者：文档写得像没做完，接手者会重复劳动。

### 修 S35 时踩到的一个自造错误

改 `target_paths` 时把 `source_paths` 一起改了，而生成器会用 Studio 树校验源侧路径，
于是报 `S24 source: missing paths ['backend/internal/model/models_studio_port.go']` 并拒绝写盘——
**生成器的校验拦住了我的错误**。同时正则替换留下了两处 `,,`，把生成器写成了语法错误；
用 `ast.parse` 做语法自检才发现。

这两个都是「改生成器」而非「改产物」带来的风险，记在这里提醒后续：改生成器后先跑 `ast.parse` 再跑生成。

### 当前矩阵分布

`passed` 7、`in_progress` 4、`pending` 29、`retained_disabled` 4、`blocked_external` 9。

## P7 生产环境模拟测试（对 zaojing 原站克隆）

用户提供了 zaojing 原站（Studio v1.8.6 生产形态）在 VM3 上的完整克隆：`http://192.168.90.200:6070`，
生产 `pg_dump` 恢复、数据卷完整复制、健康检查一致。本轮对它做只读探测，并与移植后的目标做对照。

**边界**：只发只读 GET；不使用任何真实账号或密码；不改动克隆数据；探测结束后停掉本地起的目标进程并清理临时数据。

### 1. 克隆站实测行为（只读）

| 请求 | 克隆站响应 |
| --- | --- |
| `/`、`/create`、`/welcome`、`/canvas`、`/admin`、`/membership`、`/safety`、`/contact`、`/referral`、`/admin/moderation` | 200 `text/html` |
| `/not-a-route-xyz`、`/assets/missing-xyz.js`、`/package.json` | **404 `text/plain`** |
| `/robots.txt` | 200，内容 `User-agent: *` / `Disallow: /` |
| 所有响应 | 带 `X-Robots-Tag: noindex, nofollow` |
| `/api/health` | `schema.current=110, expected=110, yingceCurrent=4, yingceExpected=4, ready=true`，`go1.25.14` |
| `/api/openapi.yaml` | 200，约 246 KB |

**这组结果反过来验证了上一轮的 nginx 收口**：原站对未知路径和缺失资源返回的就是 `404 text/plain` + 整站 noindex，
而我移植前目标仓库的 `nginx.conf` 会把它们回退成 200 的 HTML。也就是说 S37 不是「照文档抄」，是**对齐了真实生产行为**。

（差异：原站 `Server: nginx/1.18.0`，即未关闭版本号；目标配置按 Studio 的做法加了 `server_tokens off`，属于收紧而非偏离。）

### 2. 把移植后的目标真正跑起来

此前各轮只验证过单包测试与迁移工具，**没有在最终状态下启动过目标服务**。本轮补上：

- 空目录 + SQLite，`go build ./cmd/server` 后启动：自动建库到 `current=129, expected=129, ready=true`；
- 挂载 `/api` 路由 **697 条**，`/api/openapi.yaml` 正常产出（276 KB）；
- 未登录错误信封与源站**逐字节一致**：

  ```
  源站：{"code":401,"data":null,"msg":"请先登录","reason":"unauthorized"}
  目标：{"code":401,"data":null,"msg":"请先登录","reason":"unauthorized"}
  ```

### 3. 发现：健康检查少两个字段

源站 `/api/health` 的 `schema` 里有 `yingceCurrent` / `yingceExpected`（二开独立账本），
目标只报主账本的 `current` / `expected`。目标启动时**确实校验**两套账本（不一致会 fail-closed），
但没有把它们暴露到健康检查——运维看监控时会以为只有一个账本。这是真实的一致性缺口，已记入待办。

### 4. API 覆盖面量化（附方法论更正）

用两边 OpenAPI 做集合差分（路径参数归一化后）：

| 指标 | 数量 |
| --- | --- |
| 源站文档化操作 | 217 |
| 目标文档化操作 | 292 |
| 交集 | 140 |
| 源站有、目标没有 | **77** |
| 目标有、源站没有 | 152 |

77 项按区域分布：`agent` 24、`admin/mcp` 9、`auth` 9、`dramas` 5、`admin/channel-websites` 4、`admin/channels` 4、
`admin/settings` 4、`appearance` 4、`admin/integrations` 3、`admin/system-update` 3，其余零星。

**但这个数字被高估了，必须用运行态校正**。对目标实例逐个探测：

| 端点 | 规范差分 | 目标运行态 | 结论 |
| --- | --- | --- | --- |
| `/api/admin/mcp/connections` | 缺 | **404** | 真缺 |
| `/api/admin/channel-websites` | 缺 | **404** | 真缺 |
| `/api/agent/memories` | 缺 | **404** | 真缺 |
| `/api/creation-conversations` | 缺 | **404** | 真缺 |
| `/api/payments/orders` | 缺 | **401** | 假阳性：路由存在 |
| `/api/auth/settings` | 缺 | **200** | 假阳性：路由存在 |

所以：**OpenAPI 差分只能当上界，判断缺口要看运行态**。这条方法结论已写进 handoff，避免接手者照着一张差分表去补已经存在的接口。

### 结论

- 生产形态下的 HTTP 行为、错误信封、启动迁移与目标一致或更严；本次未发现移植引入的回归。
- 真实缺口集中在 MCP、渠道站点、Agent 记忆、创作会话、外观资源、微信登录、系统更新等已在矩阵中标注未完成的区域；
  差分数字与功能矩阵的 pending 区域吻合，互为交叉验证。
- 健康检查缺 `yingce*` 字段：小修，已列入待办。

## P7 修：健康检查补齐二开账本（模拟测试发现的第一处缺口）

上一节记录的一致性缺口已修复。

改动：

| 位置 | 内容 |
| --- | --- |
| `database/migrations_yingce.go` | 新增 `YingceSchemaStatus` 与 `ReadYingceSchemaStatus`，账本缺失时返回 `Ready=false` 而不是报错；导出 `YingceSchemaExpectedVersion()` |
| `cmd/server/system_status.go` | `schema` 字段改为内嵌主账本状态的 `systemStatusSchema`，追加 `yingceCurrent` / `yingceExpected` / `yingceReady` |

判定规则：`checks.schema` = 主账本就绪 **且** 素材账本就绪。启动时本来就会在账本不一致时 fail-closed，
运行时把它反映到健康检查里，监控才能看到「主账本升级了、素材账本还落后」这种半升级状态。

### 实测对照

```
源站：{"schema":{"current":110,"expected":110,"yingceCurrent":4,"yingceExpected":4,"ready":true}, ...}
目标：{"schema":{"current":129,"expected":129,"ready":true,"yingceCurrent":4,"yingceExpected":4,"yingceReady":true}, ...}
```

字段集合与源站一致，额外多一个 `yingceReady`（增量字段，不破坏兼容）。

### 验证

两个新用例：`TestSystemHealthReportsBothLedgers`（迁移后 `/api/health` 同时给出两套账本且素材账本就绪）、
`TestYingceSchemaStatusReportsMissingLedger`（账本缺失时如实报不 ready）。`cmd/server` 包通过。

### 一处需要如实记录的偶发失败

跑 `./cmd/server` 整包时 `TestServerDrainClosesRealSSERoutesAndFinishesOrdinaryWrite` 偶发失败
（约 10 次整包中出现 2 次）；单独跑该用例 6 次未复现，最后连续 8 次整包也未复现。
`git log` 确认该测试与本分支改动无关（drain 路径未改动），判断为 Windows 上的时序敏感用例。
**没有改测试去迁就它**；若后续稳定复现，需要按 SSE 超时断言重新审。

## P6/P7 完整模拟迁移演练（一次性跑完四段工具）

用户要求「完成一次模拟迁移」。用生产 dump 在隔离环境完整跑了一遍，并把踩到的问题当场修进工具与手册。

### 演练环境（全部隔离，结束后删除）

| 角色 | 配置 |
| --- | --- |
| 源库 | `postgres:17-alpine`，恢复 `zaojing-open_ai_canvas-20261124T073810.dump`（34.9 MiB），`--exit-on-error` 退出 0，**172 张表** |
| 目标库 | 另一只 `postgres:17-alpine`，`migrate-schema up` → `{"current":129,"expected":129,"ready":true}`，212 张表，账本 122 行，`yingce` 4 行 |
| Redis | 独立容器，供目标后端启动用（PG 模式强制要求 `REDIS_URL`） |
| 配置 | `source.json` / `target.json` 单独文件，凭据不进命令行 |

### 四段工具结果

| 阶段 | 结论 | 关键数字 |
| --- | --- | --- |
| `inspect` | passed | 来源判定 `studio`；账本 109 项；`yingce` 4 项 |
| `plan` | passed | 源 172 表 / 目标 212 表 / **carry 169** / needModel 0 / blocked 0 / 源数据 114,594 行 |
| `import` | passed（160.9s） | 写入 114,594 行 |
| `verify` | passed | countErrors 0、referenceErrors 0、financialErrors 0 |

上一轮修掉的「22 张表漏登记」在本轮**得到实证**：这些表现在出现在 plan 里并带真实行数——
`channel_websites` 9、`site_traffic_events` 767、`agent_storage_usages` 3、`mcp_server_templates` 2、`moderation_events` 1。

### 独立核对（不依赖工具自己的结论）

1. **逐表行数**：对 169 张 carry 表在源库与目标库分别 `count(*)` 比对，**0 处不一致**。
2. **业务口径**：用户 18、邀请码 23、邀请使用 13、资源 1274、画布 39、订单 1089、积分流水 2497、
   `channel_websites` 9、`site_traffic_events` 767、`cloud_agent_executions` 114 —— 两边完全一致。
3. **ID 序列**：`id_sequences` 七项取值两边一致（ATTEMPT 1029 / CHANNEL 19 / MODEL 966 / PTIER 1226，其余 0）。
4. **Studio 运行记录归档**：目标端 114/114 `archived_at` 非空（源表没有这一列，属预期差异）。
5. **幂等**：用**同一个** `--import-id` 再跑一次 import（138.6s，passed），行数不变。
6. **目标服务实跑**：把这套目标库接到移植后的后端（PG + Redis），`/api/health` 返回
   `current=129, expected=129, yingceCurrent=4, yingceExpected=4, ready=true`；未登录 401 信封与源站一致；
   用不存在的账号探测登录返回 401「用户名、邮箱或密码不正确」——说明迁移后的数据可被子系统正常查询。

### 演练抓到的问题：设置密钥不随迁移走

目标端 `/api/auth/settings` 返回 **500**。追查结果：源库 `system_settings.email` 的 SMTP 密码以 `enc:v1:` 加密，
目标端用的是自己新生成的 `.settings-key`，解不出来 → 错误一路上抛 → 公开设置接口 500 → **登录页打不开**。

因果验证（在隔离目标库上做，未触碰源库）：把这一个字段的密文去掉后，同一进程立刻恢复 200。

两处改动：

1. **工具**：`inspect` 增加 `secrets` 段与命令行告警，统计依赖设置密钥的字段数（真实数据：5 项配置 + 18 个渠道），
   并明确 `keyFileCopied=false`——工具不搬运密钥是刻意的安全边界。
2. **手册**：`runbook.md` 的准备步骤新增「复制 `.settings-key`」为硬前置，并新增第 9 节记录症状、因果验证与处置方式。

**没有**把"解密失败"改成静默降级：那会把密钥被换掉/被篡改伪装成"功能未开启"，是更坏的结果。

### 仍未覆盖

- 目标端只验证了公开接口与鉴权拒绝路径；登录成功后的业务闭环需要真实账号，本轮未使用任何真实凭据。
- 资源文件本体未随库迁移（工具只搬数据库），画布内媒体的可读性仍属人工补验项。
- Agent Worker 未接入，`/internal-agent` 未挂载。

## P7 VM3 部署演练（本地源码 → 内网克隆站 → 浏览器功能验收）

用户要求「把本地源码更新到 VM3 后对网站做完整功能测试」。本轮在同一台 VM 上并排起了一套
**世界模型栈**（端口 6071），不碰原来的 Studio 克隆（6070），用克隆的真实生产库做数据源。

### 部署链路（实测）

| 步骤 | 结果 |
| --- | --- |
| 源码传输 | `git archive` 只打包跟踪文件（545 MB）→ 压缩 328 MB → 两跳 scp 到 VM3 |
| 镜像构建 | VM3 上构建 `wmp-web`(368 MB) / `wmp-backend`(589 MB)；镜像内含 `yingce-backend`、`migrate-schema`、`migrate-sqlite-postgres`、`migrate-studio` 四个二进制 |
| 目标库 | 独立 PG 实例，`migrate-schema up` → 129/129 |
| 数据导入 | 容器内 `migrate-studio plan → import → verify` 全部 passed（源 = 克隆站 PG，目标 = 新 PG） |
| 密钥同步 | 复制克隆的 `.settings-key`，加密配置可解密 |
| 服务 | `backend` healthy，`web` 在 6071 提供页面 |

访问路径：Windows → `.200` → `192.168.122.170:6071`，用 SSH 本地转发 `127.0.0.1:16071` 做浏览器验收。

### 浏览器功能验收（真实数据）

| 项 | 结果 |
| --- | --- |
| 游客首页 | 渲染正常，灵感大厅读到 **1,540 条**真实记录（图片 753 / 视频 778 / 文本 9），分页 52 页 |
| 登录/注册弹窗 | 正常；未注册账号走「确认密码 + 邮箱验证码」注册分支（验证码会走真实 SMTP，**未触发**） |
| CORS 闸门 | 用不在白名单的 Origin 请求 `/api/auth/login` → **403 不允许的跨域来源**（策略生效） |
| 登录 | 200，会话返回完整 feature flags 与运行限额；`role=admin` |
| 页面走查 | `/`、`/projects`、`/tasks`、`/assets`、`/skills`、`/plugins`、`/admin` 全部渲染，无错误边界，控制台 0 error |
| 画布写路径 | `/canvas` → 新建画布 → 添加文本节点 → 状态显示「已同步」，服务端 `nodes=1`、`revision=3`；**刷新后节点仍在**；库内 `canvas_projects` 由 39 变 40 |
| 后台 | 运营总览读到真实指标：生成任务 **1,151**、用户总余额 **11,099,571**、已结算 **758** 笔订单、异常 **357** 次，趋势图有 10-27→11-24 的真实分布 |
| 移植后的二开接口 | `/api/membership` 200；`/api/admin/invitations` 200 带真实邀请码行；`/api/admin/moderation/settings` 200（真实举报邮箱）；`/api/admin/moderation/cases`、`/api/abuse/my` 200；`/api/referral/invitees` 403（未开放，符合预期） |
| 网关 | `/robots.txt` 200 `text/plain` + `Disallow: /`；未知路由、`/package.json`、`/.env`、`/Dockerfile` 全部 **404 text/plain**；`X-Robots-Tag` 全站存在；`Server: nginx`（无版本号） |

### 部署中暴露并修掉的三个问题

1. **`/docs` 反代被我自己的 nginx 重写弄丢了（真实回归）**
   基线 `nginx.conf` 有 `resolver` + `set $canvas_docs_upstream http://docs:3001` 与
   `location = /docs` / `location ^~ /docs/`。我重写时漏了这两段，部署环境里侧栏「文档」入口返回 404。
   已恢复（变量上游保证文档容器缺失时工作台仍能启动）。修复后用真实 `nginx:1.27-alpine` 验证：
   `/docs`、`/docs/` → 502（代理已发生，上游缺失），其余 404 语义不变。

2. **Windows 打包把 shell 脚本变成 CRLF，镜像启动即崩**
   `git archive` 在 `core.autocrlf=true` 的 Windows 工作区导出时按工作树转换，`docker/canvas-web-entrypoint.sh`
   变成 CRLF，容器报 `exec /usr/local/bin/canvas-web-entrypoint: no such file or directory`（`#!/bin/sh\r`）。
   **仓库里的 blob 本身是 LF**，问题出在导出路径。已给 `.gitattributes` 加
   `docker/*.sh` 与 `scripts/*.sh` 的 `text eol=lf`，让任何平台的导出都稳定为 LF。

3. **运维镜像缺 `migrate-studio`**
   backend 镜像原先只带 `migrate-schema` / `migrate-sqlite-postgres`，切库演练必须在同一网络里跑
   `migrate-studio`。已在 `backend/Dockerfile` 里补上编译与 COPY。

### 一次必须记录的越界（存储写入）

做上传路径验收时（`POST /api/resources` 上传 77 字节测试 PNG），后端按**迁移过来的** `oss` 设置
把文件写进了生产对象存储桶 `studiobb`（`https://cn-nb2.rains3.com`），
key 为 `studio-assets/users/qa-probe-01-id/image/2026/11/24/c1cd8fbc4c8bb260b56b45eeafe5974a.png`。

处置与结论：

- 演练库里的资源记录已删除（`resources` 归零），生产库未受影响；
- 生产桶里的这 77 字节对象仍在，清理需要生产存储凭据，**没有擅自操作**；
- 这条经验已写进 `runbook.md` 第 4.5 节：存储设置随迁移走，上线前必须先决定是否切到目标环境自己的桶。

教训：在本环境里任何"上传/生成"类验收都会真实出网，验收前必须先确认存储与出站配置指向测试目标。

### 明确未验证的部分

- 邮箱验证码注册、支付下单、短信、微信登录：都会触达真实外部通道，**本轮一次都没有触发**。
- Agent Worker 未部署（无 `/internal-agent`，Agent 运行会停在 queued）。
- 文档站容器未部署，`/docs` 只验证到「代理已发生」。
- 只在 SQLite 与 PostgreSQL 各验证了 schema 129；未做真实阈值/并发压力测试。

## P7 VM3 演练：Agent Worker 部署

在演练栈里补上 Pi Agent Worker（`agent/`，Node 22），目标是「后端能派活、Worker 能领活」。

### 部署

| 项 | 值 |
| --- | --- |
| 镜像 | VM3 自建 `wmp-agent:rehearsal`（558 MB，`agent/Dockerfile` 多阶段构建） |
| 后端令牌 | `CANVAS_AGENT_INTERNAL_TOKEN`（48 hex，VM3 上 `openssl rand` 生成，只写进 compose 文件，`chmod 600`） |
| Worker 身份 | `CANVAS_AGENT_WORKER_ID=vm3-rehearsal-1` + `CANVAS_AGENT_WORKER_TOKEN`（48 hex） |
| 引导方式 | 后端启动时 `SeedAgentWorker()` 用同一组 ID/令牌写入 `agent_workers`（存哈希） |
| 依赖 | `depends_on: backend healthy`，同 `default` + `zaojing-clone_default` 网络 |

### 验证（实测）

| 项 | 结果 |
| --- | --- |
| 容器 | `agent` Up，healthy（镜像自带 `dist/src/health-probe.js` 健康检查） |
| 后端挂载 | 日志出现 `agent wake listener ready mode=notify listeners=1`（Redis 唤醒通道就绪） |
| 领活循环 | 后端访问日志每 5s 出现 `POST /internal-agent/claim status=200`，来源为 agent 容器 IP |
| Worker 注册 | `agent_workers` 有 `vm3-rehearsal-1` 记录，`secret_hash` 已落库；`GET /api/admin/agent/workers` 200 返回该 Worker |
| Worker 状态 | 后台「创作与扩展 → Agent (beta)」显示 **`vm3-rehearsal-1:9a4709-1-events · 就绪 · 0/4 会话`** |
| 内网隔离 | 从浏览器（经 nginx）打 `POST /internal-agent/claim` → **404 text/plain**，内网接口未被网关暴露 |
| 资源占用 | agent 0.44% CPU / 61.8 MiB（限额 1 GiB）；backend 0.37% / 205 MiB |

### 刻意没有做的事

**没有触发任何一次 Agent 运行。** 迁移过来的渠道密钥可用（`.settings-key` 已同步），
一旦创建 Agent 会话并发送消息，Worker 就会用真实渠道调用真实模型、产生真实费用。
本轮只验证到「派活/领活链路打通」，运行态留给有授权的环境。

同样没有验证：多 Worker 并发、记忆文档写入、子代理、联网搜索工具。

## P7 补：Studio 黑金配色回归（用户指出「新版本没有黑金」）

用户观察：新版站点找不到 Studio 原版的黑金配色。查证后确认这不是观感差异，而是**功能缺失**。

### 根因

Studio 的黑金**不在 CSS 里**。它是 `web/src/lib/skin-themes.ts` 里一个运行时函数：

```ts
function studioRuntimeSkin(skin, mode) {
    if (skin.id !== "classic" || mode !== "dark") return skin;
    ... primary: "#dfc294", canvas: "#101011", surface: "#19191a", border: "#413b32",
        buttons.dark: { mode: "gradient", angle: 115, start: "#eed3a3", end: "#caa875" } ...
}
```

它在三个入口套用：`getSkinAntOverrides`、`applySkinTheme`、`getSkinButtonAppearance`。
目标分支早期把 classic 皮肤整体交给 `globals.css` 默认灰阶，并**删掉了这个函数**，
于是 classic 深色变成中性灰白；而我的移植只做了后端/接口/数据，没有碰前端主题层，所以一直没有黑金。

实测对照（同一份代码部署在 VM3 6071 与 Studio 克隆 6070）：

| Token | Studio 克隆（深色） | 移植前 | 移植后 |
| --- | --- | --- | --- |
| `--background` | `#101011` | `#0f0f11` | `#101011` |
| `--surface` | `#19191a` | `#1f1f1f` | `#19191a` |
| `--primary` | `#dfc294` | 近白 `oklch(92.2% 0 0)` | `#dfc294` |
| `--foreground` | `#f4f0e9` | `#f4f4f6` | `#f4f0e9` |
| `--border` | `#413b32` | `#ffffff17` | `#413b32` |
| 主按钮 | 115° 香槟金渐变 | 灰阶纯色 | `linear-gradient(115deg,#eed3a3,#caa875)` |

### 改动

`web/src/lib/skin-themes.ts` 恢复 `studioRuntimeSkin` 并接回三个入口；浅色模式行为不变
（classic + light 仍不写行内变量，保持 globals.css 的默认灰阶与首屏无闪）。

三个测试同步改为新合同（它们原先断言 classic 深色是灰阶，属于旧品牌决策）：
`site-appearance-and-skins`、`skin-button-fill`（两处）、`app-theme`。

### 验证

- 相关测试 18 项全通过（3 个文件）；
- `bun run typecheck` 通过；
- 重新构建 web 镜像并在 VM3 重部署，浏览器实测深色 token 与 Studio 完全一致（见上表「移植后」列）。

### 这次还查清了一件关键的事：素材并没有真的丢失

之前记录「Studio `web/public` 缺失（1783 文件），主题包与落地页无法移植」——**素材其实在克隆站里**：
`/srv/zaojing-clone/web/` 就是 Studio 构建产物，`studio-cover/` 41 MB 内含 `dragon-orbit.mp4`、
`whale.mp4`、`showcase/*.webp`、`studio-cinema-title.ttf`，`inspirations/`、`images/`、`live2d/`、
`icons/` 等目录齐全。也就是说 P2 的素材阻塞可以解除，落地页（`pages/home`，11 文件 2445 行）
具备移植条件。

## P2/P3 前端移植：Studio 落地页 + 会员 / 安全 / 联系

用户要求把 Studio 缺少的页面补上（「黑金配色大部分功能找不到」的第二半）。
Studio 参考源码（`web/src`，1684 文件）与素材都可用，P2 的素材阻塞实际可以解除。

### 移植内容

| 页面 | 来源文件 | 说明 |
| --- | --- | --- |
| `/`、`/welcome` | `pages/home/studio-video-home.tsx` + css + `use-cover-film-enabled.ts` | Studio 电影感落地页：双片循环背景（龙焰城堡 / 云海鲸游）、`让想象，自成一幕`、观看影片弹窗、减少动效与省流量时自动停播 |
| `/membership` | `pages/membership/index.tsx` + css | 会员服务页；`MEMBERSHIP_OPEN=false` 时展示「敬请期待」，与 Studio 默认一致 |
| `/safety` | `pages/safety/safety-page.tsx` + css | 举报与申诉：真实举报邮箱、七类问题、证据上传、我的举报记录 |
| `/contact` | `pages/contact/index.tsx` + css | 「让好想法，有新的回响」联系页 + 二维码卡片（未配置时占位） |
| `/admin/membership` | `pages/admin/membership-page.tsx` | 会员内容后台：列表、新增/编辑、发布开关 |

配套补齐（Studio 有、目标分支没有）：

- `services/api/membership.ts`、`services/api/moderation.ts`、`lib/membership-availability.ts`
- `components/contact/contact-qr-code.tsx` + css
- `TopupProductKind` 增加 `membership`，`TopupProduct` 增加 `membershipTier` / `membershipDays`；钱包充值分类补 `membership`（含六语文案）
- `storageGrantsQueryKey`、`PublicAppearance.contactQrUrl`、`nav.pageTitles.membership`
- 素材：`web/public/studio-cover/premiere/`（龙焰城堡/云海鲸游 mp4+jpg、`studio-cinema-title.ttf`、OFL 许可）
  从克隆站 `/srv/zaojing-clone/web/studio-cover/` 取回，共 38.7 MB

### 路由调整（行为变更，已写进测试）

Studio 的 `/` 是落地页、工作台在 `/create`；目标分支原来 `/` 就是工作台。按 Studio 对齐后：

- `/` 与 `/welcome` → 落地页（整屏，不入工作区外壳）；`/welcome` 带 `welcomeEnabled` 守卫
- `/create` → 工作台首页；侧栏「创作」、品牌按钮、顶栏面包屑、画布「主页」、后台「返回创作台」统一改到 `/create`
- `isGuestWorkspacePath` 收窄为只看 `/create`（`/` 已是公开落地页）
- nginx 白名单补 `/membership`、`/safety`、`/contact`、`/admin/membership`

### 验证

| 项 | 结果 |
| --- | --- |
| 构建 | `bun run build` 通过（9.8s），`dist/studio-cover/premiere/` 6 个素材齐全 |
| 类型 | `bun run typecheck` 通过 |
| 测试 | web 全量 **3539 pass / 13 fail**，与移植前基线完全一致（13 个是此前记录的 CRLF 产物 + 继承文案漂移） |
| 落地页 | VM3 实测：`/` 200，双片背景与文案渲染，`/studio-cover/premiere/dragon-orbit.jpg` 200 image/jpeg |
| 会员页 | `/membership` 渲染「会员服务 敬请期待」，黑金渐变主按钮 |
| 安全页 | `/safety` 渲染，举报邮箱为迁移过来的真实值 `943892416@qq.com`，问题类型下拉来自审核接口 |
| 联系页 | `/contact` 渲染，二维码卡片显示「二维码即将上线」占位 |
| 后台 | `/admin/membership` 渲染，新增内容成功入库（`id 2dba48d7…`，tier=creator）；用户侧列表仍为 0（草稿不外露），管理员可预览 |

### 仍未完成（如实）

- **联系二维码图片**：Studio 的 `contactQrUrl` 由外观资产上传链路（`AppearanceAssetContactQR` + 上传/读取路由 + 后台输入）产生，
  本分支只有 logo/头像/live2d 的资产机制，没有联系二维码这一种；页面因此只能显示占位。
- **会员购买闭环**：Studio 的套餐价格/有效期/支付渠道在「支付充值」里配置，对应后端发放会员的逻辑（`grantPaymentMembership`）尚未移植，
  所以 `MEMBERSHIP_OPEN` 保持 `false`，只展示已购权益与会员内容。
- 落地页为中文硬编码（与 Studio 原文一致），未接入目标分支的六语 i18n。

## P2 续：联系二维码资产链路

上一轮记录「联系页二维码只能显示占位」，因为目标分支的外观资产机制里没有二维码这一种。本轮补上了。

### 实现

Studio 的 `contactQrUrl` 走的是通用外观资产槽位；目标分支已有同一套机制（`slot → resourceId → /api/public/appearance/assets/:slot`），
所以只需要新增一个槽位，不需要新路由：

| 位置 | 改动 |
| --- | --- |
| `backend/internal/app/appearance_assets.go`（新文件） | 从 `appearance.go` 抽出槽位解析/校验（`AppearanceAssetMaxBytes`、`appearanceAssetSlots`、`validateAppearanceResourceType`、`appearanceAllowedMIMETypes`、`appearanceAssetLabel`、`appearanceResourceID`、`appearanceAssetURL` 等），并新增 `AppearanceAssetContactQR = "contact-qr"`（5MB，PNG/JPEG/WebP） |
| `appearance.go` | 存储字段 `ContactQRResourceID`、公开字段 `ContactQRURL` / `ContactQRConfigured`；上传走本地资源目录（与 Logo 一致，不依赖对象存储）；公开 payload 独立于品牌视频，只配二维码也生效；资源引用登记，删文件前会拦 |
| 前端 | `AppearanceAssetSlot` 增加 `contact-qr`、`FILE_RULES` 增加 5MB 图片规则、后台外观设置新增「联系二维码（可选）」上传器、保存时提交 `contactQrResourceId` |

### 验证

- 新增后端用例 `TestContactQRAppearanceAssetRoundTrip`：上传 → 公开 payload 给出 `contactQrUrl` → 能读到本地文件字节 → 删资源后自动回落为未配置；
- `go test ./internal/app -run Appearance` 通过，`go vet` 通过；
- 架构守卫：`appearance.go` 行数从 835 降到 723，基线同步下调；守卫剩余输出只有此前记录的 22 条继承项。

### 顺带修掉的架构问题

`appearance.go` 原来已贴着基线冻结值（835 行），再往里加槽位逻辑必然顶破基线。
把「槽位 → 资源 → 地址」这一组函数抽成 `appearance_assets.go` 才是正解：文件回到 723 行，基线只能下调。

## P3 续：会员购买发放（grantPaymentMembership）

之前判断「Studio 的会员购买闭环没移植」，查证后是**一半对**：Studio 的支付结算里确实有会员发放，
只是分散在三个文件里，而且默认 `MEMBERSHIP_OPEN=false` 把购买入口关着。本轮把后端链路补齐。

### 改动

| 位置 | 内容 |
| --- | --- |
| `internal/model/models_payment.go` | 新增 `TopupProductKindMembership` |
| `internal/app/payment_products.go` | 会员商品校验（等级必须有效、时长 1–366 天、可附带积分与整 GB 存储；普通充值商品禁止夹带会员字段）；`TopupProductRequest` 增加 `membershipTier` / `membershipDays`；`topupProductKind` 放行 membership |
| `internal/app/payment_order_create.go` | 下单时快照 `MembershipTier` / `MembershipDays`（回调按快照发放，不受商品后续改价影响） |
| `internal/repository/payment.go` | 结算分支：会员订单走 `grantPaymentMembership`；新增 `paymentOrderGrantPayloadValid` 做发放入参校验 |
| `internal/repository/membership.go` | `grantPaymentMembership`：用户行加锁串行化，同等级续费从原到期时间**顺延**，附带的积分/存储分别复用既有发放函数 |
| `internal/app/payment.go` | 订单视图补 `membershipTier` / `membershipDays` |

### 验证

| 用例 | 覆盖 |
| --- | --- |
| `TestCompletePaymentOrderGrantsMembershipExactlyOnce` | 首付发放一条 grant；续费起点等于旧到期时间、终点 = 旧到期 + 30 天；重复回调不再发放 |
| `TestCompletePaymentOrderRejectsIncompleteMembershipOrder` | 缺等级/天数的会员订单在结算阶段被拒（`ErrPaymentOrderStateConflict`） |
| `TestTopupProductMembershipFieldsAreValidated` | 合法会员商品落库；缺等级、未知等级、0 天、367 天、普通商品夹带会员字段全部拒绝 |

`go test ./internal/app -run 'Payment|Topup|Membership'` 与 `./internal/repository -run 'Payment|Membership'` 均通过。

### 架构守卫

这次有三处自查发现的自造违规，都按「拆而不是压」处理：

- `payment.go` 行数超冻结值 → 把 `TopupProductRequest`、`topupProductKind` 移到 `payment_products.go`（608 行，基线同步下调）；
- `topupProductFromRequest` 复杂度超基线 → 抽出 `validateTopupProductKind`；
- `CompletePaymentOrder` 闭包复杂度超基线 → 抽出 `paymentOrderGrantPayloadValid`，并删除该条已有基线（问题已被消除）。

守卫最终仍只有 22 条继承项，我改的文件零新增。

### 仍未做

前端购买入口：Studio 用 `MEMBERSHIP_OPEN=false` 常量控制，本分支保持一致（会员页显示「敬请期待」）。
真要开放购买，需要连同支付渠道配置一起验证真实回调，属于需要授权的动作。

## P2 续：落地页接入多语言

Studio 的落地页文案是中文硬编码（它的 i18n 只覆盖工作台）。目标分支有完整六语 i18n，本轮把落地页接进去。

### 实现

| 位置 | 内容 |
| --- | --- |
| `web/src/i18n/messages/areas/home/` | 新增 `home` 区域，六种语言（zh-CN 为源语言）+ `index.ts` 聚合 |
| `web/src/i18n/areas.ts` | 注册 `home` 区域，键以 `home.*` 命名空间合并 |
| `web/src/pages/home/studio-video-home.tsx` | 全部文案改走 `t()`：品牌 aria、导航、标题（含标点分片）、描述、按钮、播放失败提示、影片名称、播放器 aria |
| 落地页头部 | 复用工作台的 `LanguageMenu`（auth 外观）+ 落地页玻璃胶囊样式 `.svh-language` |
| `studio-video-home.css` | 语言切换按钮样式，与「我的账户」按钮同高同质感 |

键结构（源语言 zh-CN 约束其他语言）：

```
home.brand.aria / home.nav.{label,canvas,account,signIn}
home.hero.{titleAria,titleLine1,titlePause,titleLine2,descriptionLine1,descriptionLine2,sectionLabel}
home.actions.{start,watch} / home.status.playbackFailed
home.films.{dragon,whale} / home.player.{label,previous,next,close}
```

标题保留原来的 `svh-pause` 标点分片（中文用「，」、英法德用「,」、日文用「、」），所以排版与动画不变。

### 验证

| 项 | 结果 |
| --- | --- |
| `bun run typecheck` | 通过（六语键结构由 `DeepStringRecord` 强制一致，漏译会直接编译失败） |
| `bun run build` | 通过 |
| VM3 实测（中文） | `让想象，自成一幕` / `从剧本、分镜到影像，在同一张画布里完成。` / `开始创作` `观看影片`，头部显示「中文」切换器 |
| VM3 实测（英文） | `Let imagination, become a scene` / `From script and storyboard to picture — all inside one canvas.` / `Start creating` `Watch the film`，头部显示 `EN`，`<html lang>` 同步为 `en-US` |
| 切换机制 | 选中语言后整页刷新（沿用仓库 `switchLocale` 的既有约定，避免新旧语言混排） |

### 说明

- 页尾版权与 ICP 备案号来自后台「外观设置」的服务端文案，不随界面语言变化（与工作台一致）。
- 落地页语言偏好与工作台共用 `useLocaleStore`（本设备级），不是每次访问都要重选。

## 后端全量测试结果（P0 基线）

`cd backend && go test ./...`（单个进程，2026-11-24，动手前的工作区）退出码 **1**：

- 51 个包 ok，26 个包无测试文件。
- `internal/architecture` FAIL：`TestWorkspaceArchitecture`，22 处超基线（见 P0-14）。
- `internal/app` FAIL：`panic: test timed out after 10m0s`。这是单进程跑全量 app 测试的超时，不是断言失败；CI 用 `scripts/go-test-shard.mjs` 分 4 片。

### app 分片结果（按 CI 方式）

在包含 P1 schema 增量与 inspect 包的工作区上执行 `node ../scripts/go-test-shard.mjs 1..4`：

| 分片 | 退出码 | 失败用例 |
| --- | --- | --- |
| 1 | 0 | 无 |
| 2 | 1 | `TestSettingsEncryptionKeyPublication` |
| 3 | 1 | `TestSettingsEncryptionKeyConcurrentFirstUse` |
| 4 | 1 | `TestSettingsEncryptionKeyLinkFallback`（含两个子用例） |

这 4 个失败全部在 `settings_key_concurrency_test.go`，断言的是 Unix 文件权限（期望 chmod/link 失败，Windows 上成功）。为此在 `0fa00589e` 的**干净工作树**上单独复验：`go test -count=1 -run TestSettingsEncryptionKey ./internal/app` 同样 3 组失败、报错文本一致（`temporary permissions: <nil>`、`permissions: <nil>`、`key permissions = 666`）。

结论：属**继承的平台相关失败**，与本轮改动无关；分片运行证明了除这 3 个用例外的 app 测试可通过。CI 在 Linux 上不受影响。临时复验工作树已删除，主工作区未改动。

