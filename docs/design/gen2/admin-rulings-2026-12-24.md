# 管理员面 · 阶段一 分面裁定总裁定表（2026-12-24）

> 读法：本文件是 2026-12-24 九个只读裁定子 agent（8 个分面 + 1 个横切契约）的**汇总裁定表**，含每条裁定的落点、隐式不变量显式化方案、施工写域、迁移编号与派工波次。逐条证据指针（文件:行）以裁定执行时基线（HEAD `81b3fd0d5` 附近）为准，漂移需重核。
> **并行批次事实（2026-12-24 实核）**：仓库 HEAD 已前进到 `8683d25da`，且工作区存在未提交改动集中在 `web/src/features/admin/messages/{zh-CN,en-US}.ts`、`model/{capability-specs,logical-model-form}.ts`、`ui/logical-models/*` —— **channel / logicalmodel / provider-catalog / model-defaults 批次正在写 `web/src/features/admin/**` 共享文件**。本表所列「前端串行 agent」须等该批次提交后再派，或只碰与其不重叠的文件。
> 纪律重申：greenfield 未上线，禁兼容层 / 双读 / deprecated 再导出 / 过渡开关；写域以包为界；共享文件（`backend/assembly/**`、`backend/cmd/**`、`docs/**`、`go.mod`、`AGENTS.md`、`backend/scripts/arch/**`、`web/scripts/**`、前端 `registry.ts` / `registry.test.ts` / `admin-capability-ports.ts` / i18n 生成物）只由集成者或唯一前端串行 agent 改。
> **范围硬约束（2026-12-24 用户裁定）**：① `agent` / `skills` / `skill-edit` / `skill-curation` / `agent-lessons` 一律不碰（外部协作方开发）；② `model` / `logicalmodel` / `channel` / `provider-catalog` / `model-defaults` 整块不碰（另一专项会话在做），涵盖 channeladmin 及其 api-logs / analytics 写域；③「概览与分析日志」面整体移交该专项会话（见 §2.9、§6），仅 X6 通用前端框架项（通用筛选 / 分页 / query 贯通）不属该专项；④ 其余排除照旧：workbench、drama、ecommerce、ark-private-assets、plugins/pose-library/prompt-templates/system-update/LibTV/inspirations。
> **2026-12-27 总控指令（立即生效，覆盖并扩大 ①，广播全部子 agent / 后续所有波次）**：**本项目 agent 相关一律不施工**——范围：顶层 `agent/`、`web/src/features/skills`、skills 族（`skill-edit` / `skill-curation` / `agent-lessons` 等）、memory 相关、`backend/capability/agentgateway`、agentworker（`assembly/agentworker_wiring.go` 等）、agent 模型选择（`agent/model/model-selection.ts` / B-06 `DEBT-PROTO-03`），以及一切名字或归属带 agent / skill / memory 的目录、能力包、文件与待办；**一律不改、不派、不补、不修、不排期，仅可只读参照**。落账：`admin-handoff-2026-12-24.md` H-EXCL-10；B-06 / DEBT-PROTO-03 由「挂起」改「排除·不施工（agent 相关）」；H-FOLLOW-20 的 agentgateway 部分封存不再推进（仅保留 eventbus / generation 不切链豁免记录）。

---

## 0. 总览

| 面 | 裁定编号 | 结论分布 | 需施工（后端包） | 迁移 | 需用户拍板 |
| --- | --- | --- | --- | --- | --- |
| 横切契约（C1–C7 / B1–B12） | C/B/G | 共享约定 7 条 + 隐式项 12 条 + 守卫 6 个 | foundation/audit、audit、assembly、前端守卫 | — | 否 |
| 用户与用户组 | U1–U13 | 补 9 / 裁剪 2 / 专项协调 4 | identity、billing（logicalmodel 交专项） | 无 | U1/U2（已裁定） |
| 支付与计费 | P1–P13 | 补 10 / 不迁 3 | payment、billing | 00085_payment | 否（P10 注册/签到赠送：裁定做，归营销 affiliate/bonus） |
| 推广 / 营销 | R1–R7 | 补 7 | affiliate（营销域：profile + bonus）、identity（名端口 + SignupHook）、payment（种类闸 + 本金只读端口） | 00082_affiliate、00087_affiliate | 否（本金展示：裁定做，归营销，读时投影）。**2026-12-26 列口径修订**：本金事实 owner 仍归 payment/billing；是否落结构化本金快照列 / 继续读时投影按 §11.3 边界裁决，不再一刀切。 |
| 日志与反馈 | L1–L5 / M1–M3 / F1–F6 | 补 13 / 不迁 1 | audit、identity、feedback、mail | 00083_feedback、00084_audit | 否 |
| 外观与站点设置 | A0–A10 | 补 7 / 不迁 4（R1、R2、brandSlug、tldraw） | policysettings、observability | 无 | A2 维持 URL 模型（2026-12-24 用户确认） |
| 访问 / 邮件 / 存储设置 | S1–S12 | 补 8 / 不补 4 | identity、policysettings、mail、assembly | 无 | 否（我方已裁定 5 项） |
| 公告与存储资源 | N1–N9 | 补 9 | announcements、assets、identity、storagequota、assembly | 无 | 否 |
| 概览与分析日志 | O1–O9 / B1–B11 | 整面移交 channel 专项会话；B11 恢复写面归 task（本轮） | task、billing、assets（恢复写面，本轮）；概览读扩口移交专项 | 00086（channeladmin 专项） | 否（B11 裁定做；活动台账原维持不补，D-3 确认；**2026-12-26 补注**：登录活跃台账已由 A1 专项落地 `scope=login_active`，老仓业务事件活跃仍不补） |

---

## 1. 跨面统一裁定（集成者裁决，覆盖分面之间的冲突）

| # | 冲突 / 缺口 | 总裁定 |
| --- | --- | --- |
| X1 | 横切 C6「不建跨包聚合能力包，assembly 聚合并行」vs 概览面提议新建 `capability/analytics` | **不新建 `capability/analytics`**。跨包事实由各 owner 包在 `api/` 暴露只读方法（billing `TotalAvailableMicrocredits` / 范围财务汇总 / 订单批量读；task 全局计数/排队/快照；identity 目录只读；assets 计数），前端 admin feature `model/` 层做只读聚合与口径函数（窗口 / 环比 / 覆盖比 / 空值归一），单位换算同一处。若后续聚合规模超出前端可控，再立读模型包（登记 OD，不在本批）。`/admin/analytics/export.csv` 改为：导出在 admin 前端聚合行集生成 CSV（复用 `foundation/httpx` CSV 净化口径的前端同构助手）或由对应 owner 端点各自导出；**不在本批新造后端聚合路由**。 |
| X2 | identity 只读目录端口三个提议（推广 R5 `DisplayNames`、概览 B3 `ListByIDs`、公告 N5 `BatchByIDs + SearchIDs`） | **合并为 identity `api/adminread` 一组只读端口**（单一 owner、一次施工）：`BatchByIDs(ctx, ids []string) ([]AdminUserSummary, error)`、`SearchIDs(ctx, query string, limit int) ([]string, error)`、`DisplayNames(ctx, ids []string) (map[string]NameProjection, error)`（NameProjection 含 UserName/DisplayName/Account，脱敏规则归 identity：用户面 `首字符+**`，后台全名）。消费方（affiliate / assets / 概览 / 日志面）只在各自 `api/deps.go` 声明窄接口，assembly 注入 identity Module。 |
| X3 | 审计词表常量落点三方说法（横切 foundation/audit、用户分组「audit 横切」、日志反馈「identity/api」） | **常量落 `foundation/audit`**（target_type / action / result 词表；result 仅 `success`/`failure`），`capability/audit/api` 别名导出；`identity/api` 可别名引用但不得另写第二份字符串；写线一律引用常量；新增 `G5-AUDIT-VOCAB`（hard：`*.go` 生产代码出现裸 target_type/action 字面量进审计调用即红）。metadata 冻结键：`ip` / `user_agent` / `session_ref` / `method` / `result` / `reason`（失败原因收敛 `Entry.Reason`，metadata 不再重复 `reason`）。 |
| X4 | RequestID / TraceID 落地口径（横切 C1 要求写侧从上下文填 vs 日志反馈 L4 说 identity 请求链无中间件） | **有上下文则该填就填（billing/payment/policysettings 既有惯例）；identity 请求链当前无 request-id 中间件 → 写侧留空并由 journal 兜底为 entry id，登记债务 `DEBT-ADMIN-REQID-01`**（2026-12-25 已关闭·已销：requestmeta 读取点收尾落地，journal 旧兜底退役，pg_live harness 断言已随集成面按新口径收口，见 §7）。 |
| X5 | 迁移编号撞号（推广 00082、反馈 00082、payment 三处、audit 快照、channeladmin） | 统一分配（当前最新 `00081_feedback.sql`）：**`00082_affiliate.sql`**（affiliate_commissions 加 `order_credits_microcredits`、`rate_bps`）、**`00083_feedback.sql`**（user_name / user_email / contact）、**`00084_audit.sql`**（admin_audit_events 快照列 `snapshot_username`/`snapshot_account`/`snapshot_display_name`）、**`00085_payment.sql`**（payment_orders `product_name`、对账 run `provider`、topup_products `duration_mode`）、**`00086_channeladmin.sql`**（api_call_logs `billing_order_id`，交 channel 专项会话，不入本批）；**`00087_affiliate.sql`**（bonus 子包）、**`00088_task.sql`**（task 恢复写面，如需列）、**`00089_billing_recovery.sql`**（billing 恢复决策，如需列；2026-12-24 实核未建、复用既有列）。各文件在 `migrations/ownership.txt` 登记前缀。 |
| X6 | 「通用前端框架面」多家都要改（横切 C2 + P1 筛选/分页框架 + S6 dirty 模型 + 推广 R7 表单 + N1 公告 query + L2 通用分页 + A5 离开拦截 + 反馈 F6 指标卡） | **一次做齐，单一 owner（唯一前端串行 agent）**：`AdminConfig` 增 `filters` 声明轴与默认 `pageSize`；`use-admin-data` 把 query/page/pageSize 提为通用状态并对所有 list 端口带参调用；`ConfigList` 按声明渲染筛选条 + 通用分页件（20/50/100 + total，`WorkspacePagination` 上提）；`ConfigForm` 增 dirty 比对 / 撤销 / 保存禁用 / 离开拦截（SPA blocker 接线点归 app 装配层）/ 凭证字段排除 dirty；`registry` 增 `detail` / `action` 声明。**禁止 `key === '<字段名>'` 分派与第二份映射表。** 专用面板冻结名单维持横切 C2。 |
| X7 | 用户详情抽屉「存储」tab（U8 vs N8 vs 横切 D 表） | 抽屉壳 / tab 挂载 / prev-next 归 admin 前端（U8 写域）；配额投影与状态归 storagequota（N9：`AdminStorageOverview` 内嵌 `OverLimit/OverLimitSince/GraceExpired/ReadOnly/PurchasedBytes/NextExpiresAt`）；assets 资源计数经 identity 目录端口。三面口径一致，无双写。 |
| X8 | 公告配图归属（N2 vs 横切 D 表 N2） | 一致：资源生命周期 / 引用账本 / 投递 URL 签发 / 未引用回收 sweep 全归 **assets**；`announcements` 只存 `image_resource_id`，`api/deps.go` 声明窄端口（ResourceByID + 引用登记/释放/详情）经 assembly 注入；装配顺序用 `slice1.go:457-458` 延迟函数指针模式（`wireAnnouncements` :355 早于 `wireAssets` :801）。feed 经 assets 投递/解析端点取 URL，不新增 announcements 投递端点。 |
| X9 | 概览/日志面的只读扩展落在专项会话侧包（channeladmin/billing/task/identity/assets） | 「概览与分析日志」整面**移交 channel 专项会话**（见 §2.9 / §6），其读侧扩口以接口清单形式移交；本批 task / billing / assets 仅按 D-1 做**恢复写面**（`AdminRecoverMedia` / `AdminRestoreCharge` / `AdminWaive` / `AdminSalvage`），不做概览读扩口。 |
| X10 | 审计 `target_type` 前端查询错配（`'user'` vs 写侧 `identity_user`） | 前端 adapter 改 `target_type=identity_user`；词表常量随 X3；`查询精确等值`是 audit store 既有口径，不改。 |
| X11 | **G2 守卫与同形 DTO 收敛冲突（2026-12-27 波 4 集成面裁决 A）**：A1-10 要求跨能力 `api` 直接用别名引用提供方 `api` DTO（AGENTS §3.3「消费端口直接引用提供方 `api` DTO」、§5「契约边：A 只 import B 的 `api/`」），而 `g2_import_graph.go` 的 api/ 分支只放行本域 api 子树，`affiliate/api` 别名 `billing/api` 触发硬判（W4-S2-02 暴露） | **放宽 G2 api 分支**：`api/` 允许 import **另一域 `api/` 子树**（capability 或 modules）——契约边即此边；仍禁 api→另一域非 api 实现、api→本域非 api、capability api→modules api、api→assembly/cmd、api→scripts（`_test.go` 除外）。`g2_import_graph.go` 实现 + 夹具 `TestG2_APIMayImportAnotherDomainsAPI`（正例 affiliate/api 别名 billing/api；负例 api→billing/wallet、capability/api→modules/api）+ `backend/ARCHITECTURE.md` G2 行加契约边说明（`c558c2783`）。未加豁免 / baseline，口径与 §3.3 / §5 一致。 |
| X12 | **波 5 集成面裁决（2026-12-27）**：payment 退款状态机（A5-03 / H-FOLLOW-11）与 assets 时钟口径（A4-02 残余） | **退款状态机**：D1=A admin 写面 `POST /payment/admin/orders/{id}/refund`（`adminActor` 授权，body `RefundOrderRequest{Reason}` snake_case tag，handler 直解直出）；D2=① 本轮只做 storage 商品分支（经已声明 `StorageGrantReclaimer.RevokeStorageGrant`，`ReferenceKey="payment:"+orderID`），credits 商品 fail-closed 拒绝（分类化 `ErrInvalidRequest`、状态不变、不扣减不写账本、不回收；缺口转 H-FOLLOW-25）；D3 两阶段 `paid → refunding → refunded`（`refunding` 中间态存既有 `status` 列；CAS 单赢家；`refunding` 重入即续跑再调幂等回收；`refunded` 回放幂等回原回执、不二次回收不二次审计；`pending/closed/failed` 拒绝；整单全额退款、不做部分退款、无金额列；无 `refund_idempotency_key`）；D4 迁移 `00097_payment.sql` 三加法列 `refunded_at` / `refunded_by` / `refund_reason`（plain ADD COLUMN 既有风格，无 IF NOT EXISTS），成对测试由槽 2 施工新建，`migrations/ownership.txt` 无需加行（`payment_orders payment` 已在第 48 行）；D5 `payment/module.go` 包内转发 `StorageGrantReclaimer` 到新子包 `capability/payment/refund/`，不改 assembly。**assets 时钟口径 A**：删 nil Now 回退、哨兵 `ErrMissingClock`、`New` fail-closed，assembly 注入 Now（对齐 affiliate/store）。G3 探针词表维持现状只登记；G1 只登记。**建议口径待用户确认、可回退**：R1 gemini-image `resolution` 优先、`quality` 回退（旧代码口径，大小写敏感）；3a 两口径——① `ChannelConfigWrite.ChannelID` tag `"-"` + 路径段回填（方式 A，备选 B 删字段 + 端口独立参数未采用）；② `T[]` 不建模 `T[] \| null` + 债务（挂 H-FOLLOW-04 余项，不改 tsdeclgen）。 |
| X13 | **跨能力同形 DTO 四类判定与「不再维持镜像」约束（2026-12-27，用户确认）**：镜像 DTO 的根因是约束漏口（同形检查仅 advisory、X11 前 G2 反向拦别名、文档仍写「只声明自有类型窄端口 / 同形本地接口」）叠加 md 噪声（§8.6「保留」列、历史施工记录） | **四类判定（先语义归属，再定类型）**：① 同一事实、同字段集（真镜像）→ 单一 owner 声明，别处 `type X = ownerapi.X` 别名（消费端口直接引用 owner `api` DTO，G2 契约边已放行）；② 业务中立纯值 → 下沉 `foundation/<轴>`，双方别名；③ 语义不同（seam：事务回调 / 价格快照 / 解密值 / 订单结算）→ **换语义名另立类型**，映射只在 `assembly/` / `surface/`，禁同名或自称镜像，禁建第三个共享投影；④ 读面子集 → 端口返 owner 全量类型，窄化只在边界（HTTP 响应 DTO / 前端从生成物派生）。**统一约束**：禁跨 api 包同名不同形；禁只做同形字段搬运的投影 / 适配层；seam 类型无 `json` tag 并在注释标注 `seam: <owner> / <原因>`（供 advisory 区分，暂 observe 不判红）；前端 wire 只来自 `generated/contracts.ts`，UI view 由端口签名或生成物类型派生（`Parameters<...>` / `ReturnType<...>` / `Pick`）。**存量清项**：直接别名 = `paymentapi.TopupCredit`→`billingapi.TopupEntry`、`affiliateapi.BonusCreditRequest`→`billingapi.BonusCreditRequest`、`policysettingsapi.RegistrationPolicy`→`identityapi.RegistrationPolicy`（或按 quota_policy 先例退场）、`channeladminapi.CallLogMediaRecoveryRequest`→`taskapi.MediaRecoveryRequest`；先字段集合裁决再别名 = `paymentapi.StorageGrantRequest`↔`storagequotaapi.IssueGrantRequest`（先统一 `DurationDays int64` + `StartsAt` 归 storagequota）、`paymentapi.CommissionRequest`↔`affiliateapi.CommissionForOrderRequest`（payment 侧更名后别名；affiliate 显式费率 `CommissionRequest` 保留、不再同名）、`taskapi.Order`↔`billingapi.Order`（选项 A：task 端口返 `billingapi.Order`，删 `taskapi.Order` 与 assembly 搬运）；接线投影 = `PlatformStorageSnapshot` / `PlacementDriverConfig` / `PlatformStorageRuntime` 三份收敛为 policysettings 一份，删 `projectPlatformRuntime` 逐字段拷贝；`ReserveRequest` 计费 seam = 纯值部分别名、`Then` 回调留 billing 自有类型、task 侧按 task 语义命名。**守卫固化（下一批，本轮不改代码）**：`contract-shape-advisory` 的 duplicate-shape 仅对带显式 `json` tag 的导出 struct 升硬判（别名不命中，排除 `deps.go` / contracttest）；新增「跨 api 包同名不同形」观测；advisory 区分 seam 降噪；前端 G50 维持 advisory 至 20 个 adapter 本地 classify 清零（H-FOLLOW-07 前置）。**文档修订同批落盘**：`AGENTS.md` §3.3 / §5、`consumer-capability-alignment-2026-12-17.md` 档③ / §4、`adapter-contract-alignment-2026-12-25.md` §3 / §8.6 头注、`backend/ARCHITECTURE.md` G3 / 对齐 advisory、三篇历史文档（`payment-admin-write-surface-2026-12-18.md`、`payment-extraction-2026-12-18.md`、`storage-capacity-policy-2026-12-22.md`）加废止注。 |
| X14 | **payment 镜像 DTO 消除（X13 ① 落地，2026-12-27 波 6）**：提交 `f9626720f` + `0d7efb84b`（assembly 跟随）；`c9bb72e98` 为 X13 文档前置 | payment 侧不再保留本地名，端口直接引用提供方 api DTO（不留本地名、不写「更名后别名」）。四端口/类型对应：`Creditor.CreditTopup(ctx, billingapi.TopupEntry) (billingapi.TopupResult, error)`（`TopupCredit`→`TopupEntry` 与 `CreditResult` 记为同一对）；`CommissionSink.RecordCommission(ctx, affiliateapi.CommissionForOrderRequest) error`；`StorageGrant.IssueStorageGrant(ctx, storagequotaapi.IssueGrantRequest) (StorageGrantResult, error)`；`Source` 直用 `storagequotaapi.GrantSourcePayment`（删 `checkout/internal/logic.go` 孤儿常量）。`DurationDays: product.StorageDays` 直传（无 int32/int64 强转）；`StartsAt` 归 storagequota（零值=now，payment 不填）。assembly 跟随：删 `billingCreditor` 整块，`payment.New` 注入 `Creditor: billingModule` 直注 `*billing.Module`，加编译期断言 `var _ paymentapi.Creditor = (*billing.Module)(nil)`；`affiliateCommissionSink` 为忽略返回值的薄转发（方法名/返回值不同，适配器保留）；`paymentStorageGrant.IssueStorageGrant` 直传 `a.quota.IssueGrant(ctx, req)`，删 Source 空串兜底、逐字段搬运与 `int32()` 强转，保留错误映射（`ErrGrantReferenceKeyTaken`→`AlreadyIssued: true`；`ErrInvalidInput`→包装 `paymentapi.ErrInvalidRequest`）；`RevokeStorageGrant` 不动。保留 payment 自有 `StorageGrantResult`、`StorageGrantReclaimRequest`；提供方 affiliate/billing/storagequota 类型名一个未改；`checkout.go` 局部窄接口/三处构造、`api/contracttest/contracttest.go` Memory、`checkout/checkout_test.go` fake、`api/declgen_test.go` forbidden 清单（删 4 留 2）跟随。符合 X13 ① 与 AGENTS §3.3。 |
| X15 | **口径① 选 B（2026-12-27 波 6，`f9626720f`）**：`ChannelConfigWrite.ChannelID` 处置 | 删 `ChannelConfigWrite.ChannelID` 字段（含 `json:"-"`；波 5 方式 A「`json:"-"` 保留字段 + 路径段回填」被 B 取代）；`SaveChannelConfig(ctx, actorUserID, channelID string, w ChannelConfigWrite)` 加 `channelID` 形参，对齐 `EnableChannel`；`channels.go`/`module.go`/`surface/http/handler.go`（删 `body.ChannelID = channelID` 回填、注释改为「channel_id 只来自路径段，body 不携带」）/`channels_test.go` 9 处/`contracttest.go` 3 处跟随；`ChannelConfigRecord.ChannelID`/`ChannelConfigView.ChannelID` 保留；assembly 无调用（grep 0）；前端波 5 已去写体 channel_id 无需改。原则：**资源身份走端口形参不进写体**。 |
| X16 | **口径②（2026-12-27 波 6，`f9626720f`）**：wire 列表空值形状 | wire 列表恒 `T[]`，不建模 `T[] \| null`；payment `surface/http/handler.go` 7 处出参边界 nil→`[]`（`listOrders` Orders、`listReconciliations` Runs、`listItems` Items、`listProducts` Products、`runReconciliation` report.Items、`listChannelCatalog` catalog、`listChannelConfigs` configs）；`surface/http/handler_test.go` 新增 `TestHTTP_ListResponsesMarshalEmptySlicesAsArrays`（7 子例，fake 返 nil 切片，断言 JSON 字段 `[]` 非 `null`，注释注明不变量）；前端 `?? []` 只作机会式清理（本波未改）；tsdeclgen 不改；contracttest Memory nil 口径未改；catalog 嵌套切片经 manifest 校验保证非空。 |
| X17 | **storagequota 数值口径（2026-12-27 波 6，`6bc367980`）**：`DurationDays` 类型 | `IssueGrantRequest.DurationDays` 与 `Grant.DurationDays`（及 `MaxGrantDays`）int32→int64 全链贯通（`api/contract.go`、`surface/http/handler.go` 请求体 int64；module/store/contracttest 无显式 int32 无需改）。迁移列 `duration_days INTEGER` 维持：PG 实测未拒收 int64→int4，值域受 `MaxGrantDays=3650` 约束，**无需新迁移**（未建 00098）；新增 `store/grants_pg_live_test.go`（`//go:build pg_live`，外部测试包，真实 PG 写 30 与 boundary 3650 读回断言，`information_schema` 记录列类型 `integer`）。 |
| X18 | **protocol 尾巴定稿（2026-12-27 波 6）**：gemini-image / Veo / responseModalities 建模口径 | R1 按已落：gemini-image `resolution` 优先、`quality` 回退，大小写敏感接受，不加 DSL 算子。R2/R3/R4——Veo image 数组形状、Veo `parameters` 段、gemini-image `responseModalities`——**不建模**，只在 `admin-handoff` H-FOLLOW-17 行尾注登记「待有消费方再补」。 |
| X19 | **3b 其余定稿（2026-12-27 波 6；①② 施工列下一批，本波未落）**：同形 DTO 余项与投影收敛 | `SettleRequest` 单源不并；`CommissionRequest` 不预建 `ReferrerUserID`/`CommissionBPS`。原「task.Order 选 B 保留窄投影」「PlatformStorage 接线侧投影保留」两项作废，按 X13 改为：① `taskapi.Order` 采用**选项 A**——task 端口返 `billingapi.Order`，删 `taskapi.Order` 与 assembly 字段搬运，窄化只在 HTTP 响应 DTO / 前端生成物派生（不再保留窄投影）；② `PlatformStorageSnapshot`/`PlacementDriverConfig`/`PlatformStorageRuntime` 三份收敛为 policysettings 一份，删 `projectPlatformRuntime` 逐字段拷贝。①② 施工列下一批；下一批清单见 `admin-handoff-2026-12-24.md` 波 6 收口回填与 `Current.md`「下一批」。 |

| X20 | **波 7 分类槽（2026-12-27，只读分类，不施工）**：守卫落盘后「同名不同形 23 组」与「40 文件未标注 seam 候选」清点 | **A 侧（23 组同名不同形）分诊**：主判 ① 真镜像 1 组（#5 `BonusCreditor` result 未对齐）；② 建议下沉 `foundation` 0 组（#9 `OrderPage` 为待裁候选）；③ 语义不同 seam 19 组；④ 读面子集 1 组（#4 `AssetVersion`）；待裁 3（#7 `Grant`、#9 `OrderPage`、#18 `Resource`）；已裁 2（#8 `Order` → 槽 1 X19①；#17 `ReserveRequest` → 槽 3 X13③）。排除面：H-EXCL-02（`Admin`/`Directory`/`PriceTier`/`Provider` providercatalog 侧/`Store` channeladmin 侧）；H-EXCL-03（`Receipt`/`ReferenceInput` drama 侧、`Service`/`Submission` workbench 侧）。**需用户拍板 9 项（不得自行进入施工）**：#5 `BonusCreditor`（result 对齐 / 端口名）、#7 `Grant`（④/③ 与 `[]string` vs `[]Capability`）、#9 `OrderPage`（分页外壳下沉 / 命名）、#11 `PolicyAdmin` 五侧接口名是否按域限定、#18 `Resource`（④/③、Role/Name 归属）、#19 `SalvageRequest`（别名 + ResourceID 或换语义名）、#4 `AssetVersion`（全量字段暴露口径）、通用轴名口径（#2/#3/#10/#14/#21）、#13 `Provider`（identity 侧是否随 providercatalog 复核改名）。**B 侧（seam 候选）**：① 补 snake_case tag = 0；② 补 `// seam: <owner> / <原因>` = 97 struct / 33 文件（按包见 handoff 波 7 回填）；已裁 1（storagequota `UploadReserveRequest` 随槽 3）；待裁：providercatalog 整包 8 struct（H-EXCL-02 归属复核后移交 channel 专项）、`LocationPublicInfo` 边缘 seam；排除面只登记（channeladmin 2 文件、logicalmodel、agentgateway、drama、workbench）。本波 A 侧无「无需拍板即可施工」项。 |
| X21 | **槽 2 `PlatformStorage` 三→一 落地口径（2026-12-27 波 7）**：X19② 施工回填 | 唯一真源 = `policysettingsapi.PlatformStorageRuntime`（含嵌入 `PlatformStorageConfig` 13 非密字段 + `AccessKeySecretPlain`/`SessionTokenPlain` 明文 `json:"-"` + 密封副本 + `ArchivedCredentials`/`TestedDigest`/`TestedAt`/`UpdatedAt`/`UpdatedBy`）；`assembly.PlatformStorageSnapshot` 与 `projectPlatformRuntime`（X13① 真镜像投影）**删除**；`assembly/assets.go` `wireAssets`/`readPlatformStorage` 直引 Runtime。`PlacementDriverConfig` 属 X13③ seam（事实源 assets `LocationSnapshot` + 已打开凭证）→ **保留为 assembly 内部 seam** 并加 `// seam: assets LocationSnapshot / 接线侧驱动事实集（assembly 内部 seam）`。**G2 合规口径**：`cmd/server` 不得直引 capability api → `assembly/storage_snapshot.go` 导出 X13① 别名 `type PlatformStorageConfig = policysettingsapi.PlatformStorageConfig`、`type PlatformStorageRuntime = policysettingsapi.PlatformStorageRuntime`，`cmd/server/main.go`/`main_test.go` 经 `assembly.*` 消费并读 `*Plain` 字段；`placementToStorageConfig` 在接线边界构造 `assembly.PlatformStorageRuntime` 再委托平台 mapper。capability/policysettings 生产代码零变更。未决：`PlacementDriverConfig` 归属、Runtime 生成物暴露面（`declgen_test.go:96` 钉住，前端零消费）、G50 建 `Storage|Location` 验收。 |
| X22 | **槽 3 `ReserveRequest` 计费 seam 落地口径（2026-12-27 波 7）**：X13③ 按三包语义名分立 | billing `api.ReserveRequest`（30 字段、零 tag、含 `Then func(tx.Tx) error`、`// seam: billing / …`）**保留名**为计费真源；task `api.ReserveRequest` → **`OrderReserveRequest`**（29 字段全剥 snake_case tag、补 seam 注释；`Model` 与 billing `ModelKey` 映射留 assembly）；storagequota `api.ReserveRequest` → **`UploadReserveRequest`**（3 字段）；assets `api/quota.go` 别名 `UploadReserveRequest = storagequotaapi.UploadReserveRequest` 跟随。**不新建第三共享投影**：task `OrderReserveRequest` 仍扁平携带 29 个计费快照事实，纯值部分并表（共享快照值类型字段集合）留后续裁决（X19② 口径不变：先字段集合裁决再并）。 |
| X23 | **槽 4 seam 注释规范落地（2026-12-27 波 7）**：X13「seam 类型无 json tag 并标注 `seam: <owner> / <原因>`」存量清点补注 | 按分类 B 清单逐包补 `// seam: <owner> / <原因>`（纯注释，不改字段/类型/tag/逻辑/测试语义；一包一施工，禁跨包）：affiliate 3 文件 5、announcements 1/2、assets 7/16、eventbus 1/1、feedback 1/3、identity 9/15（`AdminUserSummary` 带 tag 属 wire 未动）、payment 3/5、policysettings 1/2、provider 1/6、storagequota 1/1、project 1/2、task 1/9、canvas 2/9、billing 1/20（`ReserveRequest` 既有标注未动）；槽 3 改名同步标注 `OrderReserveRequest`、`UploadReserveRequest`。清零后守卫「未标注 seam 候选」仅余排除面 7 文件：`agentgateway/api/contract.go`、`channeladmin/api/{calllog_projection.go,contract.go}`、`logicalmodel/api/contract.go`、`providercatalog/api/contract.go`（待裁归属移交）、`modules/drama/api/errors.go`、`modules/workbench/api/contract.go`。本波不改守卫、不新增硬判。 |
| X24 | **流程减负规范（2026-12-27，用户确认；只改文档 / 规则描述，不改守卫实现、不做产品代码变更）**：收敛过度谨慎流程，全部硬边界照旧保留 | **变更分档**：A 档机械变更（纯改名 / 别名 / 注释 / 测试跟随，不改 wire 语义）单 agent 直做 + 窄测 + 集成一笔提交，不设面控；B 档契约 / 语义变更保留面控复核；C 档迁移 / 安全 / 钱保留全流程 + PG（涉 SQL / 迁移 / 事务 / 并发 / 回滚须真实 PG `BASHART_TEST_PG_DSN`，保留 SQLite 测试）。**验证频率**：槽内只跑窄测；`go build ./...`、`arch --quiet`、`arch --decl`、前端 `typecheck` + `guard`、`go test ./assembly/...` 只在波收口由集成面跑一次。**裁决默认**：低风险裁决按建议执行并记账；仅改 wire 语义 / 钱 / 权限 / 数据模型留用户拍板。**H-FOLLOW 标记**：每条必须二选一——「阻塞」（写明阻塞谁 + 解阻条件）或「冻结池 + 波次」（写明触发波次 / 条件）；每波净收口，未收口项转阻塞或冻结池，不留悬空。**账本单一真源**：状态详述只在 `admin-handoff-2026-12-24.md`；`Current.md` 只留一行基线 / 指针；`pending-dispatch` / rulings / `declaration-ledger` 等只放指针或各自 owner 范围，不复制第二份状态抄本。**advisory**（same-name / 投影观察等）不单开波，随集成槽顺手处理或只登记，不阻塞收口。**不削弱的硬边界**：int64 checked 金额、安全密钥、跨域 owner / 写域纪律、SQL 真 PG、禁兼容层 / 双字段、零 baseline 硬守卫、排除面 H-EXCL-02 / 03 / 10（channeladmin / logicalmodel / providercatalog；drama / workbench / ecommerce；agent / skill / memory 整族）照旧。 |

---

## 2. 逐面裁定表

### 2.1 横切契约（C1–C7）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| C1 审计契约 | target_type/action/result 词表落 `foundation/audit` + `capability/audit/api` 别名；命名 `<domain>.<object>` / `<domain>.<verb>`；result 仅 `success`/`failure`（mail sent/failed/skipped 不进 audit）；不扩 Filter 多值；metadata 冻结键 `ip/user_agent/session_ref/method/result/reason`；RequestID/TraceID/Reason 写侧从上下文填（见 X4） | foundation/audit + audit + identity（写侧）；后端跨包 |
| C2 通用列表框架 | 端口签名 `list<Face>(query)`；registry 增 `filters` 声明轴；`useAdminConfigData` query 传所有 list 端口；禁本页条数冒充 total。通用 ConfigList 面：支付订单、对账批次/明细、账单订单、兑换码批次/码、公告、Banner、登录日志、邮件日志、推广佣金、资源列表、用户/分组；保留专用面板冻结名单：feedback-inbox、user-storage-panel、storage-resources-panel、system-performance-pane、platform-storage-pane、storage-quota-policy-pane、task/identity/assets-policy-pane、model-defaults-pane、response-interception-pane、provider-catalog-wizard | 前端（唯一串行 agent）；见 X6 |
| C3 单位 | wire / 库内定点整数（micro 1e6、bps 1e4、cents 1/100、micros 1e6）；换算只在前端 feature model 层一份助手；字段名带单位后缀；可选值 null 不把 0 当未设置 | 前端 + 各包 api 注释 |
| C4 声明单一真源 | policy 键真源后端能力包 `api/` + `policy` 子包，前端读 catalog；枚举以后端 `api` 常量为真源；Banner runs 样式 adapter 不得静默清零；features 默认值真源后端；双端同形清单按 declaration-ledger 三件套 | 各包 api + 前端 |
| C5 防线 | 每个 `*ToRow` 投影往返测试（字段映射或显式「有意丢弃+理由」）；新增 wire 字段未投影测红；DTO 零消费字段 advisory；有策略键必有 assembly 注入（扩 `G5-PS-KEY-SOURCE` 到端口接线 → 新 `G5-PS-WIRED-PORT`）；新守卫 id 后端前缀 `G5-` 进 `backend/scripts/arch/rule.go:59`，前端接 `G43`/`G44` 后 | 守卫 / 测试 |
| C6 跨包聚合 | 各能力包在自己 `api/` 暴露只读方法；不建聚合能力包；不直读别域表（见 X1） | 各 owner 包 + 前端聚合 |
| C7 迁移 | 未上线可直接改列 / 加 NOT NULL / 删列；迁移前缀↔域登记 `migrations/ownership.txt`；子包边登记 `backend/scripts/arch/dag.txt`；新增 api 文件带 `// axis:` 声明 | 迁移 / 守卫登记 |

**横切隐式项 → 显式化（B1–B12）**：B1 target_type 词表（常量 + 守卫 `G5-AUDIT-VOCAB`）；B2 metadata 键冻结（audit/api 注释 + 窄测）；B3 result 命名空间（仅 success/failure）；B4 投影往返（`*ToRow` 测 + 前端 `G45` adapter 投影覆盖 hard）；B5 零参 query / 硬编码分页（`G45` + 端口签名带 query）；B6 策略三段 + allow_user_s3 未接线（`G5-PS-WIRED-PORT` hard：有 KeySpec 必注入）；B7 单位（C3 + 字段后缀 + 前端唯一换算助手）；B8 零值语义（DTO 注释 + 测试，null 不把 0 当未设置）；B9 状态派生（后端派生字段，前端不二次判断）；B10 双端枚举（后端常量真源，前端派生，`G46` 策略字段一致性 hard→可先 advisory）；B11 文档回填（本文件 + §7.1/§7.2）；B12 Linux.do 映射字段（identity Provider 五字段 + assembly 透传，见 S1）。
**建议守卫**：后端 `G5-AUDIT-VOCAB`(hard)、`G5-PS-WIRED-PORT`(hard)、`G5-PROJECTION-WIRE`(advisory)；前端 `G45` adapter 投影覆盖(hard)、`G46` 策略字段一致性(hard 可先 advisory)、`G26b` 未消费能力包字段(advisory)。**以下条目不立新守卫 id、先以测试固定**：`G5-PROJECTION-WIRE` 与 `G26b` 由 `*ToRow` 往返测覆盖；`G46` 先以 registry 字段集合 ⊆ 后端 DTO 的测试固定。

### 2.2 用户与用户组（U1–U13）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| U1 | **保留裁剪**：后台不补改邮箱 / 重置密码（自助链路 `/identity/password`、`/identity/email`、`/identity/reset` 已闭环） | 无代码；登记 |
| U2 | **按老仓放宽**：自我可改 DisplayName / IsPromoter / UserGroup；禁 self-disable；禁 self 把角色从 admin 降走；**补最后管理员保护** `CountActiveAdminsExcluding(ctx, excludeID)`，Update 降角色 / Disable / BulkDisable 前计数为 0 → ErrDenied「至少保留一个管理员」；actorId 前端从 `useIdentitySession().profile.user_id` 取，不新增端点 | identity 单包；前端 |
| U3 | adapter 查询 `targetType: 'identity_user'`；写侧 `recordAdmin` 填 `Entry.Reason` + 按 X4 处理 RequestID/TraceID | 前端 + identity |
| U4 | 分组筛选与表单分组改 `Select`（选项来自 `listUserGroups`，含 default）；分组列渲染 `badgeLabel + badgeStyle`；入口链到 `/admin/user-groups` | 纯前端 |
| U5 | 累计充值 / 累计消耗：billing 扩 `AdminAccountsReader` 投影 `AdminUserTotals{RechargedMicrocredits, ConsumedMicrocredits}`（ledger SUM 现算，**不建 totals 表**；签到 / 推广佣金不计入「充值」）；注册 / 登录分列 纯前端；来源徽章 identity summary 补主身份 `provider`。**2026-12-26 列口径修订**：SUM 现算 / 不建 totals 表为当时默认实现；未来状态建模 / 演进需结构化列时按 §11.3 裁决，金额分类与 billing 单包 owner 不变。 | billing 单包；identity；前端 |
| U6 | `AdminUserCreateRequest` 增 `Status *string`（active/disabled，缺省 active）；前端新建表单加 Select | identity；前端 |
| U7 | 列表筛选 / 分页 / 页大小写 URL searchParams；搜索防抖 ~300ms；脏关闭弹窗沿用 discard | 纯前端（归 X6 通用框架） |
| U8 | 抽屉加「存储」tab 挂载 `UserStoragePanel(userId)`；概览补 可用/冻结余额、累计充值/消耗（依赖 U5）、计数（流水/任务/审计 total）、占用条；prev/next 基于列表行集合 | 前端壳；投影见 X7 |
| U9 | `currency` 口径错误修正：USD/CNY 两值并列（取消 `pointsPerUsd>0?'USD':'CNY'` 二选一）；后端 logicalmodel（**专项会话**）`UserGroup` 投影补 `ChannelIDs/IsDefault/OverrideCount/UserCount`；前端列：名称徽章+默认标记 / 倍率小数换算 / 兑换积分双值 / 可用渠道 / 模型覆盖数 / 用户数 / 排序值 | logicalmodel 专项会话协调；前端待字段 |
| U10 | 后端 DTO 单位不改（bps=10000、micro=1e6）；换算在前端表单 + 适配器展示层（录入小数 ×10000 / 积分 ×1e6，展示 ÷）；文案「倍率（小数，1 = 100%）」「每美元兑换积分」「每人民币兑换积分」 | 前端 + logicalmodel 专项会话注释 |
| U11 | 前端改 `modelOverrides` 结构化行编辑（组装 `GroupOverride[]` 再序列化 JSON，空 `[]`）；wire 键名混合（camelCase vs snake_case）统一 snake_case 并注释钉死 → logicalmodel 专项会话协调。**2026-12-26 补注（H20 已落 `ab848e55c`）**：wire 直接 `model_overrides: GroupOverride[]`（`logicalmodel/api/contract.go:310`），键 snake_case，不再序列化 JSON 字符串；前端结构化行编辑待接线 | 后端已落（H20）；前端（待接线） |
| U12 | 徽章样式改 `Select`（none/vip/svip）+ 预览（none 不渲染）；后端 logicalmodel（专项会话）补 badgeStyle 词表常量校验；新建分组补 allChannels Switch + 渠道多选，false 且未选提示「分组将无可用模型」 | 前端；logicalmodel 专项会话 |
| U13 | **否决 code→id 外键化**（R6 不建跨域 FK）；identity 暴露 `CountUsersByGroupCode(ctx, code)` 读端口 + Create/Update 校验分组 code 存在；logicalmodel `api/deps.go` 声明 `GroupUserCounter` 端口，assembly 注入 identity 薄转发，`Delete` 计数 >0 → ErrConflict 同族 | identity 单包先行；logicalmodel 专项会话接端口 |

**隐式项（B1–B12）**：B1 user_group 字符串码悬空（应用层端口校验，不建 FK）；B2 modelOverrides JSON 键名混用→统一 snake_case（**2026-12-26 补注**：H20 已落 `model_overrides: GroupOverride[]`，字段键统一 snake_case，不再序列化 JSON 字符串）；B3 PATCH 语义钉死（nil=不改 / UserGroup 空串=清空 / Role/Status 非法拒绝）；B4 actorId 不可见（请求体不得命名 actor，测试钉死）；B5 target_type 词表（X3）；B6 分组 code 归一化 / 格式 / 唯一（`00016_logicalmodel.sql:132` 唯一索引，创建后不可改 code）；B7 倍率 / 积分单位注释；B8 logicalmodel↔identity 边界（G2）；B9 可填不生效字段（badgeStyle 校验、currency 双值、新建 false 渠道警告、badgeLabel ≤16 / description ≤500）；B10 default 不可删 / 不可改 code（补三条测试）；B11 summary 无 provider；B12 充值 / 消耗口径在 billing api 声明并测试。

### 2.3 支付与计费（P1–P13）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| P1 | 通用列表筛选 + 分页框架（声明驱动，落 `features/admin`，不下沉能力包前端）；共用面：payments、payment-reconciliations、credit-operations、billing-orders、redemption-codes、redeem codes 明细抽屉、payment-products。后端 query 已全备 | 纯前端（X6） |
| P2 | 商品名走**订单行快照**：`payment_orders` 增 `product_name` 列（下单拷贝），不 join 商品表；补订单详情抽屉（订单号 / 用户 / 商品名快照 / 渠道 / 渠道订单号 / 交易号 / 原价 Cents / 实收 PaidCents / 币种 / 状态 / 入账积分 / 库存预留 / 幂等键 / 创建 / 支付 / 入账时间） | payment + 00085 + 前端 |
| P3 | 三条导出（订单 / 对账批次 / 明细）带当前列表同一 query（删 `{}`，payment-admin-ports.ts:397/401/405） | 纯前端 |
| P4 | 对账渠道维度保留并补齐（`RunReconciliation` 加 provider、run 头存 `Provider`、`ReconciliationQuery` 加 Provider、HTTP、前端对账批次筛选）；**recovered / error 计数不补**（一次性当日比对，词表 8 种 Kind；recovered 归 billing 核对状态机与审计，error 表现为 run 失败） | payment + 00085 + 前端 |
| P5 | 对账明细抽屉补 query 透传 + 分页 + 结果筛选；**不拆**结构化金额 / 币种 / 交易号列（证据沿用 `Detail` 快照串）。**2026-12-26 列口径修订**：快照串为当时默认口径；若成为可查询核心事实，按 §11.3 裁决强类型列。 | 纯前端 |
| P6 | 商品销售策略轴（4 策略 + 派生状态）**本轮不纳入**；保留 Active / Stock / PerUserLimit；待 Q4 用户侧下单设计按真实消费方定 schema；登记。**2026-12-26 列口径修订**：P6 商品销售策略轴仍属未决业务范围，需业务裁决；列许可不替代字段集合裁决。 | 不施工 |
| P7 | 存储商品显式化 `DurationMode`（`permanent` \| `days`）：permanent→StorageBytes>0、StorageDays=0；days→两者>0；DTO + 列 + `ValidateProduct` + 表单模式选择器 | payment + 00085 + 前端 |
| P8 | 模型名 / 场景快照**不进 billing 订单**；主列 = 订单号 / 用户 / 场景（Capability）/ 用量金额 / 预留 / 已退 / 状态 / 时间 / 参考键；补 `reserved`、`refunded` 上主列；`ProviderReqID`、`UncertainReason` 进抽屉。**2026-12-26 列口径修订**：名称 / 场景不落订单为当时默认口径；时点快照列可按 §11.3 与模块解耦口径裁决，主列集合与不反查现价口径不变。 | 纯前端投影（模型名待 logicalmodel 专项会话） |
| P9 | 人工调账用户目标复用 `listUsers` 检索选择；**memo（调账）必填、note（resolve）必填**，前后端同步校验（billing 返分类化 ErrInvalidRequest） | 前端 + billing |
| P10 | **注册赠送 / 签到赠送：裁定做，归营销（`capability/affiliate/bonus`，2026-12-24 用户裁定）**；营销域 = `capability/affiliate/**`（不新建第二个营销能力包），子包 `profile/`（推广 profile）、`bonus/`（注册赠送 + 每日签到赠送）；策略键 `affiliate.signup_bonus` / `affiliate.checkin_bonus` 由 affiliate 自持 `api/policy.go` + `policy` 子包；用户侧 `POST /affiliate/checkin`（同日幂等，user_id+date 唯一约束）、`GET /affiliate/bonus`；注册赠送经 identity 注册链路 `SignupHook` 窄端口触发（失败不阻塞注册、幂等 `signup:<userId>`）；账本写入一律经 billing 账本端口，affiliate 不算钱不写账本表；迁移 `00087_affiliate.sql`。**旧全局默认倍率 + 模型独立倍率表明确不迁**（已被 logicalmodel 用户组 `RatioBasisPoints` + `ModelOverridesJSON` 取代；billing 只消费传入的 `MultiplierBPS`/`BaseMultiplierBPS`）。**2026-12-26 列口径修订**：旧倍率表仍不迁，不因列许可复活。 | 营销 `affiliate/bonus` + billing 账本端口 + identity `SignupHook`；迁移 `00087_affiliate.sql` |
| P11 | 兑换码：keyword 后端补（`RedeemBatchQuery`/`RedeemCodeQuery` + `LIKE ... ESCAPE`）；`available`/`expired` 后端读模型聚合进 DTO（`RedeemBatch` 补 `AvailableCount`/`ExpiredCount` + 派生状态 `disabled`/`expired`/`active`）；批次行补 count/redeemedCount/available/派生状态；明细抽屉 status 筛选 + 分页 + 单码复制；**TXT 下载仅创建回执弹窗内**（历史批次无明文）；创建对话框补 `amount × count` 总额预览 + 二次确认；词表由后端常量声明前端 badge 派生 | billing + 前端 |
| P12 | 自动退款：**仅开启**（checked→true）弹 danger 二次确认（说明范围：任务失败 / 取消且无交付 / 待恢复证据；上游可能已产生成本，平台承担）；关闭直存 | 纯前端 |
| P13 | 渠道「插件已开放」独立开关**不保留**；可用性 = catalog 收录 AND config enabled 派生（未收录→目录外；收录未启用→未配置/停用；收录且启用→可用） | 纯前端派生 |

**隐式项（B-1–B-8）**：B-1 金额单位（Cents / Microcredits / Bytes 后缀强制，前端只走 `formatCredits`/`formatMoney`，守卫审 api 无裸金额）；B-2 零值语义（DurationMode 显式化；grant 永久=NULL ExpiresAt；批次零时间=不过期；订单零时间=旧行，禁当真实时间展示，对账回退 UpdatedAt）；B-3 状态派生与词汇（api 导出词表常量，前端 badge 派生，测试词汇封闭性）；B-4 退款 / 预授权 / 成本事实归属（本金 / 实收归 payment；预留 / 实扣 / 已退 / 不确定原因归 billing；成本只在 billing 核对 / 审计，不进 payment 对账；G2 兜底）；B-5 导出与筛选一致（同 query 模型、`MaxExportRows+1` 拒绝、CSV 净化、测试）；B-6 payment↔billing 边界（账本唯一写者 billing；payment 入账经 billing `Creditor` 端口；返佣=affiliate 经 billing 接缝）；B-7 policy key 与前端镜像（不新增 `credit_policy`；affiliate 自持 `affiliate.signup_bonus` / `affiliate.checkin_bonus` 策略键，三段一致见 §7）；B-8 未声明默认值（迁移列默认 `kind=credits`/`currency=CNY`/`multiplier=10000`/`group=default` 在合同 + 测试钉住）。

### 2.4 推广 / 营销（R1–R7）

> **营销域 = `backend/capability/affiliate/**`**（2026-12-24 用户裁定）：不新建第二个营销能力包；其下不变量子包 `profile/`（推广 profile）、`bonus/`（注册赠送 + 每日签到赠送）。

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| R1 | 资格闸：抽共享纯谓词 `Eligible(settings, approved)`（`affiliate/commission/internal` 或共享 eligibility 位），入账 `commission.go:149-170` 与用户侧三读轴共用禁第二份；affiliate 新增 `GET /affiliate/eligibility` 返回 `{available, enabled, mode, rate_bps}`；identity session/Profile 不带 `referralAvailable`；未过闸三读端点 403 `affiliate.forbidden`，前端 403→`available=false` 走现有 unavailable 空态，顶栏 `top-nav-account.tsx:83-86` 按 verdict 渲染 | affiliate；前端 |
| R2 | profile：概览**懒创建**（不做管理员开通端点）；assigned 非 promoter 不建；取消 promoter 不删 profile/历史；8 位码小写字符集 `abcdefghjkmnpqrstuvwxyz23456789`，冲突重试 5 次，常量落 `api`；新不变量子包 `capability/affiliate/profile/`（门面 `profile.go` + `internal`），store 扩 `EnsureProfile`，随机源注入端口（assembly 给 crypto/rand 实现）；**无迁移** | affiliate（新子包）；assembly |
| R3 | 链接：前端按注册路由派生 `${origin}/register?ref=<code>`，纯函数落 `capabilities/affiliate/contracts.ts`；删 `affiliate-feature-ports.ts:31` link=code 投影；后端不下发 link | 纯前端 |
| R4 | **显示「邀请充值金额」（用户侧概览）/ 后台佣金列表「充值金额」列：裁定做，归营销（2026-12-24 用户裁定）**；本金事实仍归 payment/billing，**affiliate 不落本金账本列**；由 `capability/payment`（或 billing）暴露只读按 referrer 聚合端口（`ReferrerPrincipalReader.TotalsByReferrer(ctx, referrerUserID) (Cents, error)`、按订单 ID 批量 `OrderPrincipalByIDs(ctx, orderIDs) map[string]Cents`），affiliate `api/deps.go` 声明窄端口、assembly 注入；affiliate 读时批量投影到 overview stats（`recharge_amount_cents`，带单位后缀）与佣金行（`recharge_cents`，来源订单本金快照，不落库）；到账积分 `order_credits_microcredits` 与比例 `rate_bps` 仍按 R5 落 affiliate 行快照；脱敏名称沿用 X2 identity 目录端口（用户面 `首字符+**`，后台全名） | payment 只读端口 + affiliate 投影 + 前端；无新迁移（读时投影）。**2026-12-26 列口径修订**：无新迁移 / 读时投影为当时实现；本金 owner 仍归 payment/billing，affiliate 如确需本金时点快照列按 §11.3 边界与只读端口口径裁决。 |
| R5 | 佣金行新增两列 `order_credits_microcredits`、`rate_bps`（写入时快照；`00082_affiliate.sql`）；名称经 **X2 identity 目录只读端口** `DisplayNames` 批量投影（用户面脱敏 / 后台全名）；DTO / store / 写入同步 | affiliate + **00082** + identity（X2）+ 前端 |
| R6 | `listAffiliateCommissions(query?: {page,pageSize})` 透传，删硬编码 page1/size20（admin-capability-ports.ts:2089-2099）；registry `referral` 条目扩 **7 列**（推广人 / 被邀请人 / 到账积分 / 比例 / 返佣积分 / 充值金额 / 入账时间） | 纯前端 |
| R7 | 表单脏禁用 / 状态徽标归通用 `ConfigForm`（X6）；hint「修改只影响之后入账的订单；存储空间订单不返佣」「1% = 100 基点」；保持 bps 输入不引 percent 控件；**payment checkout 按 `product.Kind` 显式过滤 storage 不调 commission**（`checkout.go:718-723`，调用点 :700 与 :709 同口径） | 前端（X6）+ payment 小改 |

**隐式项（B1–B8）**：B1 profile 缺失静默空 code（`EnsureProfile` 行为进 api 合同 + 三测）；B2 码归一化 / 唯一（常量入 api、DB 唯一索引已有、双端归一函数一份真源 + 一致性测试）；B3 资格双源（共享谓词 + 五组输入同结论测）；B4 比例未快照（`rate_bps` 列 + 改策略后旧行展示旧比例测）；B5 只读 fact 边界（本金经 payment 只读端口读时投影，affiliate 不落本金账本列；DTO 注释 + wire 形状断言）。**2026-12-26 列口径修订**：同 R4；owner 与只读端口边界不变，快照列按 §11.3 裁决。；B6 policy 三键双源（前端键名 / 区间 0–5000 与后端常量对齐测试，后续升级三件套登记；bonus 策略键 `affiliate.signup_bonus` / `affiliate.checkin_bonus` 三段一致）；B7 binding 幂等（唯一索引已有，回放 / 重试测试固化）；B8 本金投影口径（R4 不再硬编码 0；充值金额字段带单位后缀，wire 形状测）。

### 2.5 日志与反馈（L1–L5 / M1–M3 / F1–F6）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| L1 | `Method` 升为一等合同查询字段（audit Filter + query arm + handler 解析 + 前端透传）；`keyword` 随 L5 快照落地（命中 snapshot_username / display_name / account / summary） | audit + 前端 |
| L2 | admin 框架层通用分页件（page/pageSize/total + 20/50/100），三面板与后续列表复用；不新建后端分页合同 | 纯前端（X6） |
| L3 | 能力包投影**保留完整 Entry**（`capabilities/audit/adapter.ts:131-146` 透出 ip/userAgent/sessionRef/requestId/traceId/reason/快照）；admin `auditToRow` 不二次裁剪；result 仅 `success`/`failure`（不保留 `failed` 别名）；词表常量见 X3；UA 解析纯函数放 `features/admin/model`；registry login-logs 增 IP / 设备（UA 解析）/ 失败原因列 | 前端 + foundation/audit |
| L4 | 详情抽屉（R3 已裁定纯前端）：单行抽屉取完整投影，字段 时间 / 用户（actorUserId + 快照名）/ action / method / result / IP / UA / 会话引用 / 失败原因 / summary / request_id / trace_id；不建单条 GET；写线把失败分支 `metadata.reason` 提升到 `Entry.Reason` | audit/identity + 前端 |
| L5 | **补快照**：`00084_audit.sql` 加 `snapshot_username`、`snapshot_account`（必补）、`snapshot_display_name`（集成者按成本定，最低 username+account）；`foundation/audit.Entry` 增快照字段；Recorder.Append 透传；identity 成功 / 注册分支取自身用户记录，失败分支 account=提交账号串；读轴 keyword arm；前端双行展示 | audit + identity + 00084 + 前端 |
| M1 | `MailPorts.listEmailLogs(query)` 收 query，axisMail 透传 keyword/purpose/status/from/to/page/pageSize（删 `admin-capability-ports.ts:2258-2259` 硬编码）；stage 不做筛选仅展示列；词表 purpose/status 归 mail，stage 真源 `foundation/mail/transport.go:13-27` | 前端 + mail 常量 |
| M2 | 前端补 24h 统计卡（sent/failed/skipped）+ failed>0 失败 Alert（纯展示）；统计卡可点击按 status 过滤；axisMail 回传 last24h | 纯前端 |
| M3 | 补 Subject、Reason 两列；axisMail row 透传 reason | 纯前端 |
| F1 | 前端补 `q`（contracts / adapter / 防抖关键字态 / 搜索框）；匹配范围本期 title/content，F5 补 contact 后扩 keyword arm 到 contact | 前端 + feedback |
| F2 | 前端补「内部备注 admin_note（仅管理员）」+「官方答复 reply（用户可见）」两层；DTO / 入参透出 reply / replied_at；抽屉拆两控件；列表 / 抽屉已答复标记 + replied_at 与备注标记分开（后端已闭环） | 纯前端 |
| F3 | admin 面板补删除入口（danger 行内动作 + 二次确认），端口 `deleteFeedback(id)`，adapter DELETE→204；不级联删素材 | 纯前端 |
| F4 | **明确不迁归档**；后端无 archived 列；前端不得出现 archived 页签 / 筛选 / 文案；`features/account/ui/panes/feedbacks-pane.tsx:18-30` 的 open/archived 分段残留交 account 面批次清理 | 前端清理 + 登记 |
| F5 | 补 `userName` / `userEmail`（提交时经 identity 会话快照固化；`00083_feedback.sql` 加列；SubmitFeedbackInput 不收这两字段）；补 `contact`（可选入参，空则回落快照 email / username；表加列 + 长度校验；F1 keyword arm 扩 contact）；**裁剪 `environment`**（greenfield account 提交表单未建，本期不采集不建列不展示）。**2026-12-26 列口径修订**：列许可不等同恢复采集；若 feedback 表单 / 演进立项，`environment` 字段化 / 附件引用计数列按 §11.3 与 H-ACCOUNT-04 一并裁决；附件元数据不复制快照（名称 / 类型 / 大小 / URL 归 assets，经注入的 assets 只读端口按 resource id 批量投影；先展示附件数量 + resource id）。**2026-12-25 侦察现状（裁定不改代码）**：用户侧上传链已存在（assets `/assets/uploads/reserve|chunk|complete`、`/assets/register`、`/assets/probe`，guard 后会话绑定 `UserID=caller`，他人资源 `ErrNotFound`）；提交侧存在性 / 归属 / 类型门禁未校验属设计推迟项，预留缝 `feedback/api/deps.go:44-46 AttachmentLookup.ByIDs` 未挂 Deps；dev 路由家族已按方案 A 收口（后端用户轴挂 `/feedback`，前端零改动，见 H-ACCOUNT-01） | feedback + 00083 + 前端 |
| F6 | feedback 面板补指标卡（pending/processing/resolved/closed，无 archived 卡；从当前列表本地派生，精确全量计数另立后端统计轴本期不做）；页大小并入 L2 通用分页件 | 纯前端 |

**隐式项（1–10）**：1 audit metadata 隐式 schema（一等字段覆盖 + 失败原因收敛 `Entry.Reason` + 合法键集合在 audit/api 声明 + 每字段 SQL arm 窄测 + 前端合同注释）；2 action/result/method 词表双源→X3；3 target_type→X3/X10；4 登录抽屉字段靠 wire 全量透传而投影丢弃→adapter 单测断言无丢失；5 mail log query 与适配器脱节→测试断言每字段下发；6 feedback admin_note/reply 分层→DTO 区分 + caller 投影剥 admin_note 测试 + 抽屉两控件；7 q 匹配范围注释 + 测试；8 归档残留清理；9 状态枚举闭合声明（feedback / mail / audit）→各包 api 常量 + 非法值 400；10 快照冗余边界（追加时点固化，读面不得 join 别域用户表，不复制可派生事实）。

### 2.6 外观与站点设置（A0–A10）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| A0 | R1 缓存清理写面 **不迁**、R2 `appearance.logoFrameEnabled` **不迁**（全仓无渲染点，同 `brandSlug` 零消费删除）；回填 §7.1（本批已写） | 文档；无代码 |
| A1 | `brandSlug` **不迁并登记**；后端不增字段，前端 `APPEARANCE_FIELDS` 不加行，不补老仓正则 | 登记；无代码 |
| A2 | 外观素材闭环分层：资源生命周期 / 上传 / 引用 / 投递 URL 签发 / 未引用回收归 **assets**；policysettings 只持资源引用；公开匿名投递端点挂 assets surface（白名单限系统品牌素材槽位），policysettings 不新增投递端点；系统级 owner = 系统 / 管理员 actor，scope `{Type:"system-appearance", ID: slot}`；未发布草稿回收走 assets 引用仲裁（`BindResourceScope` / `UnbindResourceScope`），客户端不做删除；**D-4 维持默认（2026-12-24 用户确认）**：维持 URL 字符串模型，不建匿名投递边，本批不做上传 / 匿名投递 | 后端跨包（assets + policysettings + assembly）；投递边本批不做 |
| A3 | 四字段（`footerCopyright`/`icpEnabled`/`icpNumber`/`purchaseLink`）全保留；落地页脚已消费；`auth-scene` 品牌舞台补版权 / ICP；工作区 / admin 内壳不补页脚；`purchaseLink` 钱包内入口随 workspace 重设计（登记移交）；后端 `validateAppearance` 补 `purchaseLink` 仅 `https://` scheme 校验 | 前端 + policysettings 小补 |
| A4 | **补恢复默认外观**：policysettings `Module` 增按 key reset 轴（删 `site_appearance` 行，默认由 fail-closed 空投影承担）；HTTP `DELETE /admin/settings/site_appearance`（admin 权限 + audit）；前端端口 reset 轴 + registry `action: reset` + 二次确认；不删 assets 素材、不清缓存 | policysettings + 前端 |
| A5 | dirty 离开拦截归通用表单层（X6，SPA blocker 接线点归 `app/` 装配层，表单层只暴露 dirty 与确认回调）；**实时预览仅外观表单专有**（本地草稿预览舞台，不发请求） | 纯前端 |
| A6 | tldraw License Key **本阶段不迁**（`@tldraw` 未引入、无消费方、不移植 env 兜底）；订正 `policy/policy.go:82-84` 过期注释（「缺加密端口」→「编辑器未落地；将来到场时复用 `foundation/credential` codec + `hasXxx` 投影」） | 注释 + 登记 |
| A7 | features 交互补齐（纯前端）：① 即切即存（开关变更直接 CAS 保存，冲突 / 失败回退基线）；② 分组 / 排序 / 文案；③ 依赖态禁用 + requires 徽章；④ `frontendModelsEnabled` 用 `segmented` 控件；⑤ `creditsEnabled` / `frontendModelsEnabled` 关闭前 confirm；⑥ 计数 / 徽章汇总条（**外链行暂缓**，不造外链行）。策略（分组 / 依赖 / 确认）放 features model 单一策略表并绑定后端 14 flag 集合（`后端 ⊆ 前端策略`，前端无后端不存在的 key）；挂起面子项随挂起禁用 | 纯前端；`frontendModelsEnabled` 渠道/模型口径交专项会话 |
| A8 | response-interception 编辑器补三项（纯前端）：规则上移 / 下移（保存随整组 CAS）；重复 `contains` 大小写不敏感告警（本地预检不阻塞保存，后端不补拦截）；replace 改多行 textarea（后端 500 runes 上限不变） | 纯前端 |
| A9 | 性能面板 15s 自动刷新 **不迁**（G37 禁轮询；前端 `setInterval`/`refetchInterval`/递归 `setTimeout` 即红，roster 仅 `app/auth-scene/hooks/use-verification-countdown.ts`；后端 `time.NewTicker/Tick/After/NewTimer/AfterFunc` 即红，roster 仅 `capability/generation/polling/`）；保持手工 reload | 无代码 |
| A10 | 指标扩展：**不做** host / disk / loadAverage / 宿主内存 / pg 内部统计 / Redis `cacheGroups` / cache clear / hostname / pid；**经既有探测端口扩展**：BuildSummary 填 Version/Revision/BuildTime（装配注入）；DB 补 `connected`；Redis 补 `configured/connected/keys` + 池 Stats（hits/misses/timeouts/total/idle/stale/pending）；只读 `status`（healthy/degraded 派生） | observability + assembly（`observability.go:88-111`、`slice1.go:395,399-400`） |

**隐式项（B1–B10）**：B1 Appearance / FeatureAvailability / InterceptionSetting 三处镜像不漂移（短期：后端契约 + 前端集合绑定测试；中期：三件套登记 `declaration-ledger.md` §2）；B2 policy key 与 KeySpec 一致（`G5-PS-KEY-SOURCE` 已存在；新增 X 项 `G5-PS-WIRED-PORT`）；B3 feature flag 默认 fail-closed（后端缺行 / 坏值→disabled；前端空快照全 false，不另写默认 true 表）；B4 `DisallowUnknownFields` ↔ 前端字段集（测试绑定，前端不展开未知 key）；B5「刻意不纳入」靠排除表 + 注释「理由 + 再评估触发条件」+ `G5-PS-API-FREEZE`；B6 主题 / 画布外观 / 更新公告 / live2d / avatar bundle 排除边界（registry 不复活）；B7 observability 只读边界（模块无写方法、HTTP 只 GET、无 store / 缓存 / timer）；B8 G37 禁轮询 roster 复核；B9 policy CAS revision（冲突回 409，前端重读基线不静默覆盖）；B10 公开投影不泄露 secret（`json:"-"` / 公开 DTO 测试 + `G5-PS-API-FREEZE`/`G5-PS-RUNTIME-FREEZE`）。

### 2.7 访问 / 邮件 / 存储设置（S1–S12）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| S1 | Linux.do 五字段映射**保留并补齐**：`identity/api/oauth.go` Provider 增五字段（`subject_field`/`username_field`/`display_name_field`/`email_field`/`avatar_field`）；identity/oauth/internal claims 解析按字段路径（支持点号嵌套）+ 静态默认回落；`assembly/oauth_policy_source.go:56-68` 透传（集成者） | identity + assembly |
| S2 | `allow_user_s3` **assembly 注入闭包** `AllowUserS3: func(ctx) { policy.Feature(ctx, policysettingsapi.KeyAllowUserS3) }`（`slice1.go:801-818`）；fail-closed false；补 assembly 接线断言（X 项 `G5-PS-WIRED-PORT` hard） | assembly（assets 端口已就绪） |
| S3 | Linux.do 校验分层：policysettings 只做形状（未知字段拒绝、`client_auth_method` 枚举、**仅 enabled=true 时**要求四 URL 非空，关闭允许残缺）；identity `ValidateProvider` 继续 HTTPS 强制，**`redirect_url` 增回环 HTTP 豁免**（127.0.0.1 / localhost），其余三 URL 仍 HTTPS。**我方裁定：保留回环豁免仅限 redirect** | policysettings + identity |
| S4 | 服务协议**补齐**：上限 title 60 / content 20000（常量纯声明入 identity `api`，policysettings 校验调同一纯函数）；前端协议专用区块（maxLength、段落计数按空行、字数统计、模板一键填充 DEFAULT 模板常量前端声明）、独立保存 / dirty 隔离；registry 字段元数据声明驱动（maxLength / 统计类型 / 模板键），禁 key 分派 | identity + policysettings + 前端 |
| S5 | 开关即保存**不采用**：沿用当前单一保存（草稿态不下发后端） | 前端交互口径；登记 |
| S6 | 通用表单 dirty 模型**补齐**（X6）：逐字段 dirty（凭证字段空串不参与）、`useLeaveGuard(dirty)`、撤销回填基线、重载 / 刷新前确认 | 纯前端 |
| S7 | 补齐规范化 + 显式声明：identity/oauth scopes trim / 去空 / 去重 / 空格 join；前端白名单 split `[,，;；\s\n]`；mail/policy 匹配前归一化（小写 / 去 @ / 去尾点 / 去重去空）；匹配语义**保留「精确 + 父域后缀」**并在 mail/api 契约注释 + admin 文案写明 + 两组匹配测试 | identity + mail + 前端 |
| S8 | 平台存储校验补 6 条：local `public_base_url` 合法 URL；aliyun/tencent/qiniu endpoint 统一过 `validateStorageEndpoint`；`cdn_base_url` 根 URL 校验；`public_base_url` 根 URL 补齐；全新 remote 配置 AK 显式非空；volcengine 保存强制 `path_style=false`。**tencent endpoint 不自动推导**（显式填写） | policysettings（`storageconfig.go`） |
| S9 | CDN 鉴权 select 补 `""`（未配置）选项；historyCount / referencedResourceCount **本期不补**（登记债务；后者后续走 assets 窄端口，禁 policysettings 直查 assets 表）；探测轴补进程内 limiter 6 次/分钟/actor（同 mail 型，`policysettings/surface/http/storage.go`），聚簇共享计数器登记债务 | policysettings + 前端 |
| S10 | SMTP 密码 registry 改 `kind:'password'` + 只读 `hasPassword` 投影（占位「已配置·留空保留」）；测试对话框收件人默认回填当前管理员邮箱 + 未就绪禁用；品牌继承本期**前端提示「将继承品牌名」**，后端品牌名兜底渲染列后续（依赖跨域读 appearance） | 前端 + mail（可选 inherited 投影） |
| S11 | 用户 OSS CDN 策略三字段（cdnAuthMode / requireCDN / allowPrivateProxy）**不迁入用户侧**；保持平台轴 CDN 策略；无代码，登记 | 登记 |
| S12 | 邮件日志列表前端归**日志与反馈**面（M1–M3）走通用 ConfigList；设置面只做 SMTP 配置 / 测试信 / 白名单 | 分工声明 |

**隐式项（1–8）**：1 policy key ↔ DTO ↔ assembly 三段一致（三向对齐 + 装配断言 + `G5-PS-WIRED-PORT`）；2 secret 留空保留（合同 optional + 合并层纯函数 + `HasXxx` 回显 + 前端凭证字段排除 dirty + 测试）；3 开关可开但运行时忽略（每个开关必有消费端口 + assembly 断言）；4 Linux.do 校验分层口径写入 api 注释；5 存储驱动枚举双源（唯一真源 policysettings/api 常量，infra builder 引用常量，交叉核对测试）；6 用户 OSS vs 平台 OSS 字段集注释边界；7 白名单匹配语义声明 + 测试；8 policy 默认值真源（KeySpec Default，前端草稿基线从快照派生，缺行 fail-closed 注释 + 测试）。

### 2.8 公告与存储资源（N1–N9）

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| N1 | 公告 / banner 列表 query 贯通：admin 轴补参；适配器映射 page/page_size/keyword/status（去硬编码 `admin-capability-ports.ts:3257,3262`）；`use-admin-data` 加 case（同 `listLoginLogs` :97-104）；registry 两条 list 补 keyword/status 筛选 + 分页 | 纯前端（后端已备） |
| N2 | ① 配图归属见 X8（assets 生命周期 + 引用账本 + 投递 + 未引用回收 sweep 移交 assets 批次；announcements 窄端口 + 延迟函数指针装配）② 未知 level / notice_type / status **fail-closed 拒绝 400**（`announcement/internal/rules.go:59-68`、`banner/internal/rules.go:65-87` 去回落）③ 正文 GFM Markdown 受控渲染（前端 `react-markdown` + `remark-gfm` + `skipHtml`，链接仅 http/https 或站内 `/`，`target=_blank rel=noopener noreferrer`；**`web/package.json` 当前未含两依赖，前端批次需加**）④ 长度上限单一真源后端 api 常量：标题 ≤120 runes（现无上限）、正文 ≤4000 runes（现 10000 字节）、配图 ID ≤64（现 200），rune 度量；前端镜像 + 跨端三件套 ⑤「重发布清已读」按老仓复刻：Update 同事务重置 `Status=Active`、`ClosedAt=nil`、`PublishedAt=now` 并删除该公告 `user_announcement_reads`；前端二次确认 | announcements + assets + 前端；无新迁移 |
| N3 | 公告列表列与 feed：前端补配图缩略图 / 分级徽标 / 置顶 / 正文预览截断 / publishedAt / closedAt；`announcements-runtime.ts:39-48` 补 `image_resource_id`；`AnnouncementItem` 补 image；feed entry 渲染配图 / 分级徽标 / Markdown | 纯前端 |
| N4 | banner 沿用结构化 `[]BannerTitleRun`（`Title` 纯文本为 runs 空时回落）；后端白名单 fail-closed：字号 10–20；字重 ∈ {400,500,600,700}；字体 ∈ {sans,serif,mono}；颜色 `#RGB`/`#RRGGBB`；runs ≤60；总标题 ≤120 runes；链接 ≤500 runes 且 http(s)/站内 `/`；窗口 `end≥start`；词汇常量唯一真源 `announcements/api/contract.go`，前端派生禁第二份；前端 runs 结构化编辑器 + 前台实时预览（类型底色）+ 日期范围选择器 + 链接校验 + 120 计数 + 脏关闭确认；投影修复：`toBannerItem` 补 `titleRuns/sortOrder/startsAt/endsAt`、`bannerToRow` 补 `title_runs`、`bannerToWire` 不再清零 run 样式 | announcements + 前端；无迁移 |
| N5 | 资源显示名 / 用户文字查询 / 行投影：assets 经 **X2 identity 目录只读端口**（不直读 users 表、不 SQL join）；assets `api/deps.go` 声明窄端口，assembly 注入；资源 filter 加 `UserQuery`（先 SearchIDs → `user_id IN (...)`）；`resourceToRow:668-684` 补 `ObjectKey/Width/Height/DurationMillis/UserName`；registry resources 列补 | assets + identity（X2）+ 前端 |
| N6 | 资源统计 byKind / byLocation / Offload（pending/failed/pendingBytes/oldestPending/lastErrorCode）/ Deletion 前端补齐渲染（后端已全量 `assets/api/adminresources.go:143-203`） | 纯前端 |
| N7 | 预览 / 下载仅 `ready` 可用（其余禁用 + 状态提示）；音频 `<audio controls>` 内嵌；行内下载；批量选择上限 100 截断 + 提示；后端 `DeleteResourcesAsAdmin` 补 size ≤100 校验 | 前端 + assets 小校验 |
| N8 | 抽屉存储 tab 壳归 admin 前端（X7）；配额投影归 storagequota（N9）；与 U8 同写域协调 | 前端 |
| N9 | `AdminStorageOverview` 内嵌 `OverLimit/OverLimitSince/GraceExpired/ReadOnly`（取自内部已调 Status）+ 派生 `PurchasedBytes`（Σ active grants bytes）+ `NextExpiresAt`（最早 active grant ExpiresAt）；状态计算唯一归 storagequota；`overviewWire` 投影新字段；前端进度条 / 剩余额度 / 状态文案 / 下一到期 / 已购扩容 | storagequota + 前端；无迁移 |

**隐式项（B1–B14）**：B1 `image_resource_id` 无校验→窄端口校验存在 / ready / kind=image + 三失败路径测；B2 feed 投影丢字段→DTO 与域类型补 + runtime 显式映射 + 测；B3 banner runs 存储形态（runs 空回落 Title；读损坏 JSON 降级 nil runs；文档固化）;B4 未知值回落 fail-open→fail-closed + 词表 api 常量 + 未知值 400 测；B5 长度上限双源→后端唯一真源 + 前端镜像 + 三件套；B6 Used/Effective 口径（仅平台位置 ready 资源，user OSS 经注入 `UsageExclusion` 排除；contracttest 覆盖）；B7 Grant 状态派生规则单一求值 + contracttest 四态；B8 宽限 7 天常量唯一真源（`StorageOverLimitGracePeriod=7*24h`、`DefaultGracePeriodDays=7`；策略覆盖走 policy；三段测试）；B9 readiness 门控（前端 + 后端非 ready 分类）；B10 批量上限 100（前端截断 + 后端 fail-closed）；B11 类型 / 状态词汇（greenfield `ready/uploading/blocked`，api 常量真源，前端派生）；B12 重发布清已读（事务内删 read marks + 测试未读计数回 1）；B13 未引用临时资源回收归 assets（确认既有 sweep 是否覆盖「上传后未挂引用」，缺则 assets 批次补）；B14 引用账本一致性（公告删除 / 替换须 release，被他人引用保留；测试覆盖替换 / 删除）。

### 2.9 概览与分析日志（O1–O9 / B1–B11）

> **整面移交 channel 专项会话（2026-12-24 用户裁定）**：本节所有读侧扩口（O1–O9、B1–B10 涉及 channeladmin / task / billing / assets / identity 的扩口）列入 §6 移交清单，本批不派写；仅 X6 通用前端框架项（通用筛选 / 分页 / query 贯通，见 §1 X6）不属该专项。B11 恢复写面按裁定归 task-owned（见下行与 §5）。

| 编号 | 裁定 | 落点 / 性质 |
| --- | --- | --- |
| O1 | 概览端口带 query：`getAnalyticsOverview(query: AnalyticsLogQuery)`，invokePort 透传，adapter `logAnalytics(toCallLogFilters(query))`，轮询依赖数组含查询；后端 filter 已备 | 纯前端（后端已备） |
| O2 | KPI 逐项：activeUsers（calllog distinct，口径=**请求活跃**，UI 标注）补；**DAU/WAU/MAU + 活跃环比 本批不补**（无活动事件台账，禁 calllog 冒充登录活跃）登记缺口；环比（成功率 / 任务数 / 请求活跃）补；totalBalanceMicrocredits 补（billing 扩口）；范围实收 + 已结算订单数 补；生成任务数 vs 请求数双计数 补（并列）；当前排队任务数 补（实时快照不进趋势，标「实时快照·非累计」）；成本 / 利润 / 利润率 / 订单覆盖比 补（成本取订单快照不反查现价）；任务环比补；successRate 环比补 | 前端 + 各 owner 包扩口（见 §6 移交） |
| O3 | 趋势补 `tasks` / `activeUsers` / `consumedMicrocredits`（已结算实收）序列，后端全量序列一次返，前端三档 Segmented（用量 / 质量 / 活跃）本地切 | 前端 + owner 扩口 |
| O4 | 模型表：tasks 计数 + 任务成功率（task）；P50/P95（channeladmin）；Tokens 入 / 出 / 缓存命中 / 写入 + usageAvailable（billing 订单 usage 经 `calllog.billing_order_id` 关联；`usageAvailable=false` 出空值不造 0）；模型级收入 / 成本 / 利润（billing 按 model/capability 归因）；**媒体数 / 视频秒 deferred** | owner 扩口 + 前端 |
| O5 | 用户活动表：显示名（X2 读时投影，缺省回退 user_id）、任务数（task）、常用模型（channeladmin 按用户 top）、素材 / 资源数（assets 计数）；**活跃天数 / Agent 消息数 / 画布活跃天数 deferred** | owner 扩口 + 前端 |
| O6 | 异常定位补 `errorType`（timeout / other）派生分类单一声明在 channeladmin 聚合层，只用于分组筛选不改写 `error_summary`；失败分组按 `(model, capability, errorType, errorSummary)` | channeladmin（专项会话） |
| O7 | 侧栏三卡 + 锚点本地滚动；未接通卡占位横杠 | 纯前端 |
| O8 | 修导出错配：`overview-pane.tsx:51` 现调 `exportCallLogsCsv(emptyLogQuery())` → 改为前端**按 X1 由 admin 聚合行集导出**（或 remove 按钮待 owner 端点）；日志列表保留 `exportCallLogsCsv`；导出上限复用 200 行/次 | 纯前端；见 X1 |
| O9 | 筛选写 URL：`AnalyticsLogQuery` 序列化 querystring 双向同步（范围 / 预设 / 用户 / 模型 / 渠道 / 能力 / 状态 / 关键词 / 页码 / 页大小 / operation） | 纯前端（X6） |
| B1 | `CallLogFilter.Operation` 精确过滤 + store 等值谓词 + 前端控件；下载类事件（download/upload）本批不补落库 | channeladmin（专项会话）+ 前端 |
| B2 | 用户筛选改远程搜索下拉（identity 目录 `AdminUserQuery.Search`），后端仍 `user_id` 精确 | 前端 + X2 |
| B3 | 列表显示名 / 渠道名读时批量投影（X2 + channeladmin 渠道名 `ListByIDs`），DTO 可空缺省回退 ID；**不加名称冗余列**。**2026-12-26 列口径修订**：为当时默认口径；名称时点快照列可按 §11.3 与模块解耦口径裁决，跨域只走只读端口 / 不直读别域表 / 无第二写者不变。 | owner 扩口 + 前端 |
| B4 | 列表媒体缩略图**不回填**（保持 detail 才解析防 N+1）；列表只显 `mediaKind/mediaName` 文本 | 裁定不补 |
| B5 | 详情抽屉优先：taskStatus / mediaStage 经 task 快照、providerStatus 经 task 快照带出、pollCount 由 task 轮次记录；**列表列 deferred**；Operation 常量单一真源在 `channeladmin/api`（跨端三件套）；老仓生命周期事件落库由 task/assets 写链路另裁 | owner 扩口 + 前端 |
| B6 | 积分计算列补：`api_call_logs.billing_order_id`（**00086**，channeladmin 专项会话）；DTO 加可空投影字段 billingOrderId / reserved / actual / cost / billingStatus / usageAvailable；按订单 ID 批量调 billing AdminRead 投影；禁 calllog 冗余金额 / 成本 | channeladmin（专项会话）+ billing 扩口 + 前端 |
| B7 | Tokens 随 B6 订单批量读带出 usage 快照 + usageAvailable（`usageAvailable=false` 空值） | 同上 |
| B8 | 详情抽屉扩展：任务状态 / 阶段 / 上游状态（task 快照）、计费摘要（billing 单条）、显示名 / 渠道名、上游渠道 URL（脱敏投影，凭证不外泄） | owner 扩口 + 前端 |
| B9 | 请求 / 响应报文 Tabs **确认关闭（不落 body）**，登记显式设计决策（`calllog` contract 注释、`assembly/calllog_recorder.go:20-21`），前端不出现该 Tab 占位。**2026-12-26 列口径修订**：call-log 请求 / 响应正文明文列仍不落库，不因列许可复活。 | 登记 |
| B10 | 外围：日期上限 366 天（后端 filter 校验分类化 BadRequest）；UTC 日桶，默认近 30 UTC 日；前端 UTC 渲染；关键词防抖；视图切换三套列集（排障 / 计费 / 全部）声明派生；页大小 20/50/100（后端 max 200）；URL 持久化 | 前端 + channeladmin（专项会话）小校验 |
| B11 | **裁定（2026-12-24 用户）：做，对齐老项目，归 task-owned 恢复写面**。task 退款任务不变量由「不可重跑」改为「可重跑，但必须带 billing 决策（补扣 restore-charge / 免除 waive）且幂等」；admin 写面 `AdminRecoverMedia(ctx, actor, taskID, decision)`（task api + 内部 + `surface/http`，如 `POST /admin/tasks/{id}/recover`）+ 批量 `RecoverMediaBatch(...)`（上限 50、逐条回执、部分成功）；幂等键 task 生成并在 task 侧持久；fail-closed admin gate + authz；写审计。编排 owner = task（重入队 + 调 billing 决策 + 调 assets salvage + 审计），billing / assets 只供窄能力。api-logs 面板 / 恢复动作 UI / 日志详情抽屉动作 / Operation 词表移交 channel 专项会话；「重查上游任务（query-task）」移交 channel/上游专项；generation / provider / channel / logicalmodel / model-defaults 一律不动 | task + billing + assets（本轮写面）；channeladmin / 前端 api-logs（移交专项） |

**隐式项（1–11）**：1 跨包只读经 api 端口（G2 覆盖 + 合同注释 + X1 不再立 analytics 包）；2 活跃口径写死为「调用活跃」，活动类 KPI 标无事实源 deferred，D-3 已确认维持不补，前端不渲染这些列（**2026-12-26 补注**：A1 已落登录活跃台账 DAU/WAU/MAU 与登录次数，`scope=login_active`，概览已渲染「活跃用户」区块；老仓业务事件活跃口径仍 deferred，前端不渲染业务活跃列）；3 Operation 常量单一真源 + 三件套 + 老仓生命周期事件落库前不进前端选项；4 名称 / 媒体投影规则进 DTO 注释 + 测试「列表投影不触发跨包批量读」+ 名称不落列。**2026-12-26 列口径修订**：名称时点快照列可按 §11.3 裁决，读时投影与跨域只读边界不变；5 tokens / 成本口径（订单快照不冗余；`usageAvailable=false`→null；成本快照不反查现价）；6 channeladmin 保持纯日志聚合，跨包事实归 owner 包；7 导出与列表口径分离（`exportCallLogsCsv` vs 概览导出）；8 筛选候选来源声明（用户 / 渠道来自目录端口，模型 / 能力来自日志聚合 distinct，前端候选从端口派生）；9 UTC 口径 + 366 天上限 + 测试；10 查询形状复用 `AnalyticsLogQuery`，不出现第二份等价查询清单；11 B11 已裁定做（D-1）：task 退款任务可重跑但必带 billing 决策（restore-charge / waive）且幂等；合同先于实现，测试固定重复决策 / 非幂等回放拒绝。

---

## 3. 用户裁定回填（2026-12-24）与维持默认项

> 2026-12-24 用户已对原五项待拍板给出裁定：**D-1 / D-2 / D-5 裁定做**（见下「已裁定」），**D-3 / D-4 维持集成者默认口径**（用户确认）。

| # | 事项 | 裁定 / 口径 | 落点与阻塞 |
| --- | --- | --- | --- |
| D-1 | **B11** 上线前是否必须带「管理员手动恢复 / 救援媒体」能力 | **裁定：做，对齐老项目（2026-12-24 用户）**。task 退款任务可重跑（必带 billing 决策 + 幂等）；task `AdminRecoverMedia` + 批量、billing `AdminRestoreCharge` / `AdminWaive`、assets `AdminSalvage`；task 为恢复写面 owner；api-logs 面板 / 动作 UI / 抽屉动作移交 channel 专项；迁移 `00088_task.sql` 已建，`00089` billing 无列未建 | **已裁定**；后端恢复写面已落盘·已提交（波次 1，见 §5 W1-task / W1-billing / W1-assets；assembly 接线随 `5f8a87513`）；api-logs 路由 / 投影 / 查询 / 恢复动作 UI / 抽屉动作 / Operation 词表移交 channel 专项；「重查上游任务」移交 channel / 上游专项 |
| D-2 | **P10** 是否要「注册赠送 / 签到赠送」激励 | **裁定：做，归营销（2026-12-24 用户）**。营销域 = `capability/affiliate/**`（不新建第二个营销能力包），子包 `profile/` + `bonus/`；策略键 `affiliate.signup_bonus` / `affiliate.checkin_bonus`；`POST /affiliate/checkin`、`GET /affiliate/bonus`；identity `SignupHook` 注入；账本经 billing 端口；迁移 `00087_affiliate.sql`；旧倍率表不迁口径保留 | **已裁定**；affiliate/bonus 后端已落盘·已提交（波次 1，`00087` 已建；`SignupHook` 已接线 `assembly/slice1.go:744`）；前端波次 2 施工中（营销面 / 用户与分组面） |
| D-5 | **推广本金展示**（用户「邀请充值金额」/后台「充值金额」列） | **裁定：做，归营销（2026-12-24 用户）**。本金事实归 payment/billing，payment 暴露只读按 referrer 聚合端口；affiliate 读时批量投影，不落本金账本列；无新迁移。**2026-12-26 列口径修订**：同 R4 口径——本金 owner 仍归 payment/billing，时点快照列按 §11.3 边界与只读端口口径裁决。 | **已裁定**；payment 只读按 referrer 聚合端口 + affiliate 读时投影已落盘·已提交（波次 1）；无新迁移；前端波次 2 施工中（营销面） |
| D-3 | **O2-2 / O5** 活动类 KPI（DAU/WAU/MAU、活跃天数、Agent 消息数、画布活跃天数）事实源归属 | **维持默认（2026-12-24 用户确认）**：本批不补，登记缺口；前端不渲染这些列。**2026-12-26 补注**：A1 专项已落登录活跃台账（`00091_identity.sql`、`GET /identity/admin/activity?days=`、`scope=login_active`、概览「活跃用户」区块）；本裁定剩余范围为老仓业务事件「真实使用活跃」（Agent 消息数 / 画布活跃天数等）维持不补、留扩展 | 不阻断 |
| D-4 | **A2** 外观品牌素材是否开放「本仓上传 + 匿名公开投递边」 | **维持默认（2026-12-24 用户确认）**：维持 URL 字符串模型（admin 填外部 / 已发布 URL）；不建匿名投递边 | 不阻断其他外观项 |
| — | 以下分面自报「拍板」项由集成者已裁定，**不再上抛**：U1 保留裁剪；U2 放宽 + last-admin 保护；S3 回环豁免保留仅 redirect；S5 单一保存；S7 精确 + 父域后缀保留并显式声明；S8 tencent 不自动推导；S10 本期仅前端提示；N2⑤ 重发布清已读按老仓复刻；A7 外链行暂缓；A6 tldraw 不迁 | — | — |

> **2026-12-27 总控指令 · agent 相关整族排除（立即生效，用户口径）**：**本项目 agent 相关一律不施工**——顶层 `agent/`、`web/src/features/skills`、skills 族（`skill-edit` / `skill-curation` / `agent-lessons` 等）、memory 相关、`backend/capability/agentgateway`、agentworker（`assembly/agentworker_wiring.go` 等）、agent 模型选择（`agent/model/model-selection.ts` / B-06 `DEBT-PROTO-03`），以及一切名字或归属带 agent / skill / memory 的目录、能力包、文件与待办；一律不改、不派、不补、不修、不排期，仅可只读参照。**B-06 / DEBT-PROTO-03 由「挂起」改标「排除·不施工（agent 相关）」**；H-FOLLOW-20 的 agentgateway 部分封存不再推进（eventbus / generation 不切链豁免记录保留）；B-03 中 agentworker 部分（`DEBT-R02B-01`）同属排除，eventbus 背板（`DEBT-EVENTBUS-01`）仍挂起。正式条目见 `admin-handoff-2026-12-24.md` H-EXCL-10；波 4 暂不开工，待总控向用户确认清单后再派。

---

## 4. 迁移编号分配（当前最新 `00081_feedback.sql`；均按未上线口径可直接改列）

| 编号文件 | 域前缀 | 内容 | 写域批次 | 2026-12-24 状态 |
| --- | --- | --- | --- | --- |
| `00082_affiliate.sql` | affiliate | `affiliate_commissions` 增 `order_credits_microcredits`、`rate_bps` | affiliate | **已落盘·已提交**（波次 1） |
| `00083_feedback.sql` | feedback | 增 `user_name`、`user_email`、`contact` | feedback | **已落盘·已提交**（波次 1） |
| `00084_audit.sql` | audit | `admin_audit_events` 增 `snapshot_username`、`snapshot_account`、`snapshot_display_name` | audit | **已落盘·已提交**（波次 1） |
| `00085_payment.sql` | payment | `payment_orders.product_name`、对账 run `provider`、`topup_products.duration_mode` | payment | **已落盘·已提交**（波次 1） |
| `00086_channeladmin.sql` | channeladmin | `api_call_logs.billing_order_id`（+ 索引） | **channel 专项会话**，本批不派；我方不碰 `channeladmin/**` / `logicalmodel/**` / `provider-catalog` / `model-defaults` | **移交 channel 专项**（未建；写入 + 读投影随专项会话；2026-12-24 口径对齐） |
| `00087_affiliate.sql`（原规划名 `00087_affiliate_bonus.sql`） | affiliate | bonus 子包：注册赠送 / 每日签到赠送（签到唯一约束 user_id+date；表名 / 前缀按 `migrations/ownership.txt` 实读） | affiliate | **已落盘·已提交**（波次 1） |
| `00088_task.sql`（原规划名 `00088_task_recovery.sql`） | task | 恢复写面所需列：`task_recovery_requests`（幂等键 task 侧持久 + 指纹防复用） | task | **已落盘·已提交**（波次 1） |
| `00089_billing_recovery.sql` | billing | 恢复决策所需列（如需列；无列则不加） | billing | **未建**：2026-12-24 用户裁定不补列，维持现有兜底；恢复决策幂等由 billing 单入口 `RestoreChargeByReference` / `WaiveByReference` 收口（H-USER-03 已裁定·关闭）。**2026-12-26 列口径修订**：不补 00089 列为当时兜底；恢复决策若需结构化状态 / 失败信息列按 §11.3 裁决，billing 单入口幂等收口不变。 |

---

## 5. 阶段二 派工计划（写域 / 波次 / 依赖）

> 原则：**后端按能力包并行（一包一子 agent）**，前端**唯一串行 agent** 一次做齐 X6 通用面 + 各面板接线。所有子 agent 禁 git 写操作、禁新建 `*.md`、不动 `.codegraph/` / `.mcode-src-probe/`；共享文件只在汇报里写接线点（文件:行）。
> **范围硬约束（2026-12-24 用户裁定）**：agent / skills / skill-edit / skill-curation / agent-lessons 一律不碰；model / logicalmodel / channel / provider-catalog / model-defaults 整块不碰（含 channeladmin 及其 api-logs / analytics 写域）；概览与分析日志面整体移交 channel 专项会话（见 §6）。波次 1 名单与下表零文件重叠、一包一 agent。**2026-12-27 总控指令（立即生效，覆盖并扩大首句，广播全部子 agent / 后续所有波次）**：agent 相关整族不施工（顶层 `agent/`、`web/src/features/skills`、skills 族、memory 相关、`backend/capability/agentgateway`、agentworker、agent 模型选择 / B-06 `DEBT-PROTO-03` 及一切名字或归属带 agent / skill / memory 的目录、能力包、文件与待办）——不改、不派、不补、不修、不排期，仅可只读参照（H-EXCL-10）；波 4 等后续波次待总控向用户确认清单后再派。
> 验收：后端 `cd backend && go build ./... && go test ./<包>/... -count=1 && go run ./scripts/arch --quiet`（期望 `arch: OK`）；前端 `cd web && bun run i18n:gen && bun run verify && bun test scripts/guard.test.ts`；跨包收口（集成者）`cd backend && go test ./assembly/... -count=1`；涉迁移补 PG live（`BASHART_TEST_PG_DSN`）。

### 派工架构（2026-12-24 用户指令·硬约束）

**六条纪律**：

1. **三层派工**：总控 → 面控 agent → 施工子 agent。任何面、任何波次的工作都先任命面控主 agent；由面控拆窄写域施工子 agent（同一文件只归一个子 agent）、盯进度、处理卡点、汇总验收。**总控不再直派施工子 agent。**
2. **集成专项化**：单设专项集成 agent，作为集成面唯一 owner。共享文件（`backend/assembly/**`、`backend/cmd/**`、`backend/scripts/arch/**`、`web/scripts/**`、守卫与声明链）与 git 提交由它执行；总控监督确认。
3. **移交落档**：不能在本批直接实施的事项必须落档成表（移交对象 / 现状 / 需求内容 / 证据 / 验收·退出条件 / 状态），载体唯一 = `docs/design/gen2/admin-handoff-2026-12-24.md`；不在裁定表口头悬置，不把「移交」写成「关闭」。状态由账本文档面控维护、一次更新。
4. **先合同后并行**：跨包端口形状先钉死（DTO / 方法签名 / 参数类型 / 入参 / 失败语义），再拆并行施工子 agent；端口缺口先回能力包 `api/` 扩合同，不在消费包另造等价类型。
5. **上下文纪律**：子 agent 只读自己写域 + 面控 / 总控给定的合同与验收口径，不互相读半成品实现；验收按包跑（单包 build / test + arch），跨包收口只由集成者跑一次全量。
6. **写域纪律**：一包一 agent、同文件只归一个子 agent；子 agent 禁 git 写、禁新建 md、共享文件只由集成面改；各施工子 agent 只在汇报里写接线点（文件:行）。

**波次 2 面控名单（2026-12-24 派工）**：7 个前端面控——① 框架面（X6 通用框架：filters 声明轴 / 通用分页件 / `ConfigForm` dirty+撤销+离开拦截 / registry detail+action）；② 用户与分组面（U2–U8、U13 前端接线）；③ 交易面（P1–P13 前端：payment/billing 订单、对账、兑换码、调账）；④ 营销面（R1/R3/R4/R6/R7 前端，**仅管理端**；用户侧签到 / 奖励 / 佣金入口归 account 面，见 handoff H-ACCOUNT-03）；⑤ 日志与反馈面（L1–L5、M1–M3、F1–F6 前端）；⑥ 站点设置面（A3/A4/A5/A7/A8、S4/S6/S7/S9/S10 前端）；⑦ 公告与资源面（N1–N7 前端：announcements / assets / storagequota 投影）；另有 **守卫与声明面**（G45/G46/G47 收口、DEBT-ADMIN-DECL-01 三件套评估）、**账本面**（本文件 / handoff / declaration-ledger 状态维护）、**专项集成 agent**（共享文件与 git 提交唯一 owner，编号 `s_0002xVBqYLn`）。

下表（波次 1 / 波次 2）**每一行的执行主体 = 该面面控 agent（其下再拆施工子 agent），总控只任命面控**。

**本轮教训（复盘摘要，2026-12-24）**：

1. 一个面 11 条裁定塞给单 agent → 读码过宽、进度久；后改 checkpoint + 面控拆窄写域。
2. 跨包端口形状未先钉死（task `RecoveryDecision` 的 amount 类型 / referenceKey 入参、`MediaSalvage` 缺 SourceURL/Bytes、affiliate 缺 billing `CreditBonus`）→ 事后补一轮「跨包端口对齐」返工；下一批先合同后并行。
3. 子 agent 各自跑全量 `go build ./...` 与 `arch`，反复读到别的包半成品报错 → 改为按包验收、跨包只跑一次（集成者收口）。
4. 文档状态多处手改易漂 → 收敛到单一账本（本文件 + handoff 清单），由账本文档面控一次更新。

### 波次 1（可立即派，与并行批次零文件重叠 / 独立包 + 独立迁移）

> 表头口径：每行执行主体 = 该面面控 agent，其下再拆施工子 agent；总控只任命面控。

| 子 agent | 写域 | 内容（裁定号） | 迁移 | 说明 | 2026-12-24 状态 |
| --- | --- | --- | --- | --- | --- |
| W1-identity | `backend/capability/identity/**` | U2 放宽 + last-admin；U3 Reason（+X4）；U5 主身份 provider；U6 创建 status；U13 `CountUsersByGroupCode` + Create/Update 分组 code 存在性；**X2 目录只读端口组**（`BatchByIDs`/`SearchIDs`/`DisplayNames` + `NameProjection`）；**`SignupHook` 窄端口声明**（`api/deps.go`，注册链路注入 affiliate；失败不阻塞注册、幂等 reference_key `signup:<userId>`）；S1 Provider 五字段 + claims 路径解析 + 默认回落；S3 `ValidateProvider` redirect 回环豁免；S4 协议上限纯常量 + 校验函数；S7 scopes 规范化；L4/L5 写线快照 + `Entry.Reason` + action/method/result/target_type 引用 `foundation/audit` 常量；U3/W 面 target_type 常量 | 无 | 最大包；按「先合同 DTO → 实现 → 测试」内部顺序；对其他包是依赖源（X2 目录端口 + SignupHook） | **已落盘·已提交（波次 1）**：U2/U3/U5/U6/U13/X2 目录端口/S4/`SignupHook`/S1 oauth 字段路径解析/S3 redirect 回环豁免/S7 scopes 规范化已落；assembly 接线随 `5f8a87513` 收口；前端波次 2 施工中（用户与分组面） |
| W1-affiliate | `backend/capability/affiliate/**`（营销域：`profile/` + `bonus/`） | R1 共享资格谓词 + `GET /affiliate/eligibility` + 三读端点闸；R2 `profile/` 子包 + `EnsureProfile` + 码常量 + 注入随机源端口；R5 两列 DTO/store/写入（消费 identity `DisplayNames`，先按自己 `api/deps.go` 窄接口声明，不阻塞于 W1-identity 完成）；**bonus 子包**：策略键 `affiliate.signup_bonus` / `affiliate.checkin_bonus`（`api/policy.go` + `policy` 子包，`GET/PUT /affiliate/admin/policy` + `POST .../reset`，assembly 注册 KeySpec）；用户侧 `POST /affiliate/checkin`（同日幂等，user_id+date 唯一约束）、`GET /affiliate/bonus`；注册赠送经 identity `SignupHook` 触发（失败不阻塞注册、幂等 `signup:<userId>`）；账本写入经 billing `Creditor` / 账本端口（affiliate 不算钱不写账本表）；**R4/R6 本金只读投影**：声明 payment 窄端口（`TotalsByReferrer` / `OrderPrincipalByIDs`），overview `recharge_amount_cents` + 佣金行 `recharge_cents` 读时批量投影、不落库；contracttest 补 | `00082_affiliate.sql`、`00087_affiliate.sql` | 依赖源：identity `SignupHook` + X2 目录端口（接口形状已知，各自先声明窄接口，不阻塞）；billing 账本端口；assembly 接线报集成者 | **已落盘·已提交（波次 1）**：R1–R7、`bonus/`、策略键、00082/00087 已落；`SignupHook`、payment 本金只读端口、bonus 策略 KeySpec 已随 assembly 接线收口；前端波次 2 施工中（营销面） |
| W1-feedback | `backend/capability/feedback/**` | F5 `user_name`/`user_email`/`contact`（会话快照由 port 注入，feedback 不 import identity）+ contact 校验 + keyword arm 扩 contact + DTO/store | `00083_feedback.sql` | 独立；附件元数据投影留 assets 只读端口（报接线点） | **已落盘·已提交（波次 1）**：会话快照端口 + contact 校验 + keyword arm 已落（00083）；附件存在性 / 归属 / 类型门禁属设计推迟项（`AttachmentLookup.ByIDs` 缝未挂 Deps）；dev 路由家族已按方案 A 收口（用户轴 `/feedback`）；前端波次 2 施工中（日志与反馈面） |
| W1-audit | `backend/capability/audit/**` | L1 `Filter.Method`/`Keyword` + query arm + handler；L5 快照列 select/scan + Entry 快照字段消费；`foundation/audit` 词表常量（**同样由集成者落，若 W1-identity 与 W1-audit 并行，词表常量由集成者先落一次**——见下「集成者前置」）；词表冻结键 | `00084_audit.sql` | 依赖 `foundation/audit`（集成者前置小提交） | **已落盘·已提交（波次 1）**：L1 Method/Keyword + L5 快照列已落（00084）；`foundation/audit` 词表常量已落；前端波次 2 施工中（日志与反馈面） |
| W1-payment | `backend/capability/payment/**` | P2 `product_name` 快照；P4 对账 `Provider` 维度；P7 `DurationMode`；R7 `checkout` 按 `product.Kind` 过滤 storage 不调 commission；**本金只读按 referrer 聚合端口**：`ReferrerPrincipalReader.TotalsByReferrer(ctx, referrerUserID) (Cents, error)` + `OrderPrincipalByIDs(ctx, orderIDs) map[string]Cents`（只读，供 affiliate 投影） | `00085_payment.sql` | 独立；本金事实归属 payment/billing，affiliate 不落本金列 | **已落盘·已提交（波次 1）**：P2 product_name、P4 provider、P7 DurationMode、R7 storage 过滤、本金只读端口已落（00085）；前端波次 2 施工中（交易面 / 营销面） |
| W1-billing | `backend/capability/billing/**` | U5 `AdminUserTotals`（`AdminAccountsReader` 扩口，ledger SUM 现算）+ 充值/消耗分类常量；P9 `AdminGrant.Memo`/`AdminResolve.Note` 非空校验；P11 兑换码 keyword + `AvailableCount`/`ExpiredCount` + 派生状态；**恢复决策写面**：`AdminRestoreCharge(ctx, actor, orderID, amountMicrocredits, reason)`（补扣入账，账本唯一写者仍是 billing）、`AdminWaive(ctx, actor, orderID, reason)`（免除：订单状态 refunded → waived/restored 按既有状态机口径）；幂等 reference_key；审计；**给概览/日志面的只读扩口一并评估列出方法形状（不改行为，读扩口移交专项）** | 无（`00089_billing_recovery.sql` 未建：复用既有列，无需新迁移）。**2026-12-26 列口径修订**：当时无需新迁移；后续结构化列按 §11.3 裁决。 | 独立；账本 / 恢复决策是 affiliate bonus 与 task 恢复的依赖源 | **已落盘·已提交（波次 1）**：U5 `AdminTotalsByUserIDs`、P9 非空、P11 keyword/available/expired、`AdminRestoreCharge`/`AdminWaive` 已落；前端波次 2 施工中（交易面） |
| W1-storagequota | `backend/capability/storagequota/**` | N9 `AdminStorageOverview` 内嵌状态 + 派生 `PurchasedBytes`/`NextExpiresAt` + `overviewWire` | 无 | 小包 | **已落盘·已提交（波次 1）**：overview `over_limit/over_limit_since/grace_expired/read_only/purchased_bytes/next_expires_at` 字段 + `grant/` 纯求值子包已落；前端波次 2 施工中（站点设置公告资源面） |
| W1-policysettings | `backend/capability/policysettings/**` | A4 appearance reset 轴 + `DELETE /admin/settings/site_appearance` + audit；A3 `purchaseLink` https 校验；S3 条件非空（enabled=false 允许残缺）；S4 协议上限校验调 identity 纯函数（或本地镜像常量并测试对齐——禁双源，优先 import identity `api` 纯函数）；S8 存储校验 6 条；S9 探测 limiter 6/min/actor；A6 `policy.go` 注释订正；驱动枚举与 infra 交叉核对测试 | 无 | 若 identity 纯函数未落，先本地常量并标 TODO 由集成者收口 | **已落盘·已提交（波次 1）**：`ResetAppearance` + DELETE `site_appearance`、A3 https、S3 条件校验、S4 本地镜像常量、S8 校验、S9 limiter、A6 注释已落；reset 路由已随 assembly 接线收口；前端波次 2 施工中（站点设置面） |
| W1-observability | `backend/capability/observability/**` | A10 指标扩展（BuildSummary 字段消费 / DB connected / Redis configured/connected/keys/池 Stats / 只读 status），只经既有探测端口 | 无 | 依赖 assembly 填 BuildSummary（集成者） | **已落盘·已提交（波次 1）**：BuildTime、DB connected、Redis configured/connected/keys/池 Stats、只读 status 已落；BuildSummary 装配注入随接线收口 |
| W1-mail | `backend/capability/mail/**` | S7 域名归一化（小写 / 去 @ / 尾点 / 去重 / 去空）+ 契约注释匹配语义；purpose/status 闭合常量（若缺）；S10 `FromNameInherited` 可选投影（默认不补，可跳过） | 无 | 小包 | **已落盘·已提交（波次 1）**：域名归一化 + purpose/status 闭合常量（非法值 400）已落；前端波次 2 施工中（日志与反馈面） |
| W1-announcements | `backend/capability/announcements/**` | N2② fail-closed 词表；N2④ 长度上限 runes + 常量 + 配置 ID 上限；N2⑤ 重发布清已读（store 删 read marks + 重置字段）；N4 banner 白名单 fail-closed + 样式常量 + runs 上限 / 链接校验；N2① assets 窄端口声明（`api/deps.go`）+ 校验存在 / ready / kind=image；contracttest | 无 | 依赖 assets 端口形状（报接线点），assembly 用延迟函数指针 | **已落盘·已提交（波次 1）**：level/notice_type/status fail-closed、rune 上限 120/4000/64、banner 白名单、重发布清已读、`AssetReferences` 窄端口已落；assembly 接 assets 延迟指针已收口；前端波次 2 施工中（站点设置公告资源面） |
| W1-assets | `backend/capability/assets/**` | N5 identity 窄端口声明（`api/deps.go`）+ `AdminResourceFilter.UserQuery` + 行投影 `ObjectKey/Width/Height/DurationMillis`；N7 `DeleteResourcesAsAdmin` size ≤100；B13 确认「上传后未挂引用」回收 sweep 是否覆盖，缺则补 assets 侧 sweep（单测）；引用账本对外可复用面复核（供 announcements）；**管理员媒体救援写面 `AdminSalvage(ctx, actor, req{SourceURL 或 bytes, OwnerUserID, Kind, ReferenceKey})`**：上游 URL 转存 / 重新封存进对象存储、登记资源、幂等；fail-closed 校验（URL scheme 白名单、大小上限、kind）；复用既有 ingest/RegisterDirect，不建第二份存储规则 | 无 | 独立；salvage 接口形状供 task 恢复编排 | **已落盘·已提交（波次 1）**：`UserQuery`、行投影、batch ≤100 fail-closed、非 ready 拒、`ReclaimUnreferenced` sweep、`AdminSalvage` 已落；identity/Fetcher 端口已随 assembly 接线收口；前端波次 2 施工中（站点设置公告资源面） |
| W1-task | `backend/capability/task/**` | **恢复写面（D-1 裁定）**：退款任务不变量由「不可重跑」改为「可重跑，但必须带 billing 决策（补扣 restore-charge / 免除 waive）且幂等」；admin 写面 `AdminRecoverMedia(ctx, actor, taskID, decision)`（task api + 内部 + `surface/http` 路由，如 `POST /admin/tasks/{id}/recover`）+ 批量 `RecoverMediaBatch(...)`（上限 50、逐条回执、部分成功）；幂等键由 task 生成并在 task 侧持久；权限 fail-closed 沿用 admin gate + authz；写审计；**编排 owner = task**：重入队 + 调 billing 决策 + 调 assets salvage + 审计，billing / assets 只供窄能力；generation / provider / channel / logicalmodel / model-defaults 一律不动；「重查上游任务（query-task）」移交 channel/上游专项 | `00088_task.sql`（如需列） | 依赖源：billing 决策 + assets salvage 接口形状（各自先声明 `api/deps.go` 窄接口，不阻塞）；概览 task 全局读扩口移交专项 | **已落盘·已提交（波次 1）**：00088 `task_recovery_requests`、`AdminRecoverMedia`/`RecoverMediaBatch`、退款任务带决策可重跑已落；billing 决策 + assets salvage 窄端口已随 assembly 接线收口；概览读扩口移交专项；前端波次 2 施工中（交易面；api-logs 恢复动作 UI 移交 channel 专项） |

**集成者前置（先于或并行 W1，小改动、共享文件）**：① `foundation/audit` 增 target_type / action / result 词表常量（+ `capability/audit/api` 别名）；② `foundation/audit.Entry` 增快照字段（若 W1-audit 要改同一文件，由集成者先落字段，W1-audit 只改 store/surface）；③ 迁移编号 `00082`–`00089` 文件头与 `migrations/ownership.txt` 前缀登记（或由各包子 agent 建其自有前缀文件，集成者验收）；④ 守卫 `G5-AUDIT-VOCAB`、`G5-PS-WIRED-PORT` 进 `backend/scripts/arch/rule.go:59`。
**集成者收口**：`assembly/**` 接线（S1 透传 `oauth_policy_source.go:56-68`、S2 `wireAssets` 注入 `AllowUserS3`、X2 目录端口注入 affiliate/assets、announcements←assets 窄端口、profile 随机源、observability BuildSummary 注入、policy reset 路由挂载、audit Recorder 快照透传、feedback 会话快照端口；**identity `SignupHook` → affiliate；affiliate ← payment 本金只读端口；task ← billing 决策 / assets salvage 窄端口；bonus 策略 KeySpec 注册**）；`cd backend && go test ./assembly/... -count=1`。

> **依赖序（2026-12-24 补充）**：identity 的 `SignupHook`、X2 目录端口是 affiliate 依赖源；billing 的账本 / 恢复决策是 affiliate bonus 与 task 恢复的依赖源；task 恢复依赖 billing 决策 + assets salvage 接口形状。各方先在自己 `api/deps.go` 声明窄接口，接口形状已知即不阻塞并行。

### 波次 2（后端依赖 / 专项会话协调后才派）

| 项 | 写域 | 内容 | 前置 |
| --- | --- | --- | --- |
| channel 专项会话（**移交，本批不派**） | `backend/capability/channeladmin/**`、前端 api-logs 面板 / 恢复动作 UI / 日志详情抽屉 | 见 §6 第 1 项需求清单（Operation 词表、P50、errorType、用户 top 模型、`00086` `billing_order_id`、渠道名批量读、日期上限校验、api-logs 手动恢复三端点 / 批量恢复 UI / 投影 / 查询） | 交 channel / 上游专项会话 |
| channel 专项会话（**移交**） | `backend/capability/logicalmodel/**` | U9/U10/U11/U12/U13、`frontendModelsEnabled` 渠道 / 模型来源口径（A7） | 交专项会话 |
| channel 专项会话（**移交**） | `backend/capability/task/**`（概览读侧） | 概览 O2/O3/O4/O5：全局 `AdminTaskCounts` / `AdminQueuedCount` / `AdminTaskSnapshot` 等读扩口 | 交专项会话；本轮 task 仅做恢复写面 |
| assets 后续 | `backend/capability/assets/**` | 概览 O5 按 UserID 资源计数读（移交专项）；资源引用计数端口（S9 后续，登记 DEBT-ADMIN-REFCOUNT-01） | 后续波次 |
| A2 闭环 | — | 品牌素材上传 / 匿名公开投递边：D-4 维持 URL 模型，本批不做 | 不阻断 |
| 前端七面控（波次 2 施工中） | `web/src/features/admin/**`、`web/src/capabilities/**`、`web/src/app/adapters/**`、`web/src/app/routes/**`、`web/src/app/layout/top-nav-account.tsx`、`web/package.json` | X6 通用框架（filters / 分页件 / use-admin-data query / ConfigForm dirty + 撤销 + 离开拦截 / registry detail+action）；C2 各面 list query 贯通；C1/X10 审计 target_type；U3/U4/U5/U6/U7/U8；P1/P2/P3/P5/P8/P9/P11/P12/P13；R1/R3/R4/R6/R7 前端；L2/L3/L4 前端（全字段 / UA 解析 / 列 / 抽屉）；M1/M2/M3；F1/F2/F3/F4/F6；A3/A4/A5/A7/A8/A9 前端；S4/S6/S7/S9/S10 前端；N1/N2/N3/N4/N5/N6/N7 前端；O9 query 贯通（X6 通用框架项）；概览与分析日志面板主体移交 channel 专项；前端守卫 `G45`/`G46`、i18n 生成物 | **波次 2 七面控并行施工中**（2026-12-24；名单见上「波次 2 面控名单」）；合同字段已随波次 1 提交；新增依赖 `react-markdown`、`remark-gfm`；渠道 / 模型来源口径项交专项会话 |
| 守卫 / 文档 | `backend/scripts/arch/**`、`web/scripts/guard.mjs`、`docs/**` | `G5-AUDIT-VOCAB`（已落地 `e5b435e7b`）、`G5-PS-WIRED-PORT`、`G5-PROJECTION-WIRE`(advisory)、`G45`、`G46`、`G26b`；`declaration-ledger.md` §2 新增行（audit 词表 / 公告枚举与长度 / 存储驱动枚举 / 策略三段 / 审计快照）；`technical-debt-ledger.md` 不塞 admin 条目（范围仅 canvas），改用 `DEBT-ADMIN-*` 登记在本文件 §7 | 守卫与声明面（波次 2）；`G45/G46/G47` 已在 `guard.mjs` 登记为 advisory（首批 `10f404738`），收口随守卫面 |

---

## 6. 移交专项会话 / 集成者的需求清单（不在本批派写）

> **明细与状态见** `docs/design/gen2/admin-handoff-2026-12-24.md`（移交专项清单，分组 H-CHANNEL / H-ACCOUNT / H-GATEWAY / H-USER / H-EXCL / H-INTEG）；本节为速览，销项以该清单状态列为准。

1. **channel 专项会话**（channeladmin / logicalmodel / provider / model-defaults / 概览分析日志整面，本批不碰、不并行改；需求清单）——**移交 channel 专项 / 移交 logicalmodel·channel 专项**（H-CHANNEL-01~19）：
   - api-logs 手动恢复三端点 / 批量恢复 UI / 投影 / 查询；前端 api-logs 面板与恢复动作 UI、日志详情抽屉动作；Operation 词表（跨端三件套）；
   - `CallLogFilter.Operation`；P50；errorType 派生；按用户 top 模型；`00086` `billing_order_id` 写入 + 读投影；渠道名 `ListByIDs`（批量读）；filter 日期上限 366 天校验；
   - logicalmodel：U9/U10/U11/U12/U13（见 §2.2）；`frontendModelsEnabled` 渠道 / 模型来源口径（A7）；
   - provider / model-defaults：providerStatus 经 task 快照带出（B5）；账单订单模型名解析（P8）；
   - 「重查上游任务（query-task）」移交该专项 / 上游会话。
   - **channel 口径对齐（2026-12-24）**：U9–U12 后端合同 / 投影 / 校验归 channel 专项，前端分组管理列（currency 双值、渠道覆盖四列、`modelOverrides` 行编辑、badgeStyle 选择 / allChannels Switch）归我方波次 2 用户与分组面，等合同接线，我方不改 `logicalmodel` 后端；Operation 词表常量归 `channeladmin/api`，三件套落点归我方集成面；billing / task / assets / identity 只读端口由 channel 侧给合同清单后交 owner 包 / 集成面落，不建 `capability/analytics`，前端聚合留 `web/src/features/admin` model 层；A7 真源 = 目录 enabled 且 active revision 可用前台模型；P8 只存 model key、目录投影 code/name；不迁：生命周期事件 / 请求响应 body 不落库、活动 KPI 原维持 D-3（**2026-12-26 列口径修订**：P8 名称 / 场景时点快照列可按 §11.3 裁决；请求 / 响应正文明文列不因列许可复活）（**2026-12-26 补注**：登录活跃已由 A1 落地，老仓业务事件活跃仍不补）、旧仓 currency 二选一 bug / camelCase `modelOverrides` / 自由字符串 `badgeStyle` 不复制。
2. **account 面**——**已派面控·account 面控施工中**（H-ACCOUNT-01~03）：feedback 提交表单（contact 采集 + 前端附件入口接线；environment 裁剪）；附件上传链已存在（assets 用户侧），存在性 / 归属 / 类型门禁属设计推迟项；dev 路由家族已按方案 A 收口（见 H-ACCOUNT-01）；`features/account/ui/panes/feedbacks-pane.tsx:18-30` archived 残留清理（F4）；account 侧营销入口（签到 / 奖励 / 佣金展示）；用户侧签到 / 奖励归 account 面，管理端营销面板归前端营销面。
3. **集成者**——**波次 1 已收口（残余在办：守卫收口 H-INTEG-02 进行中、声明三件套 H-INTEG-03 挂中期债）**；波次 2 前端七面控施工中（面控）：assembly 全部接线点；`foundation/audit` 词表与快照字段；守卫；文档；OSS 匿名投递边（D-4 已维持默认，本批不做）。
4. **gateway / 中间件**——**已关闭·已销**（H-GATEWAY-01；`DEBT-ADMIN-REQID-01`）：requestmeta 读取点收尾已落地——写线从 ctx 读 RequestID/TraceID，journal 旧兜底退役；pg_live harness 断言已按新口径更新（绑定固定 request/trace id 并比对落库值）。
5. **待用户 / 环境**——**待用户（PG DSN / push）**（H-USER-01~02）；H-USER-03 已裁定·关闭（billing 单入口收口，不补 00089 列）。**2026-12-26 列口径修订**：同 L247；单入口幂等收口不变，结构化列按 §11.3 裁决。PG DSN 跑 feedback / 迁移 live（本机未设置、无本地 PG 服务，保留环境债不阻塞）；push 后 Actions 首跑（需本人执行或明确授权）。

---

## 7. 债务与登记（`DEBT-ADMIN-*`，不写进仅限 canvas 域的 `technical-debt-ledger.md`）

| ID | 事项 | 触发条件 / 退出条件（含 owner） | 2026-12-24 状态 |
| --- | --- | --- | --- |
| DEBT-ADMIN-REQID-01 | **已关闭·已销（2026-12-25）**：requestmeta 读取点收尾面落地——identity `recordAdmin`/`recordEvent`（`backend/capability/identity/admin.go:333/363/420`）与 audit `Append`/`AppendTx`（`backend/capability/audit/module.go:40/47/59`）均从 ctx 读 `foundation/requestmeta.From(ctx)` 补齐 `RequestID`/`TraceID`（非空入口值优先、未绑定留空、不造 ID）；journal 旧兜底（RequestID 空→entry id、TraceID 空→抄 RequestID）已退役（`backend/capability/audit/journal/internal/logic.go:56-58`）；单测 / 契约测试钉住「有 ctx→写入、无 ctx→空串」；pg_live harness 已绑定固定 `pg-live-req`/`pg-live-trace` 并断言落库值等于绑定值（`backend/assembly/pg_live_governance_test.go:71-100`）；build / 单测 / arch 全绿（`arch: OK 0 findings`） | **退出**：写线从 requestmeta 读 correlation；journal 兜底 entry id 口径退役；窄测钉「有上下文必填、无上下文留空」；pg_live 测试断言已按新口径更新 | **已关闭·已销**；登记见 H-GATEWAY-01 |
| DEBT-ADMIN-PROJECTION-01 | `*ToRow` 投影往返测试覆盖不全（C5）。**Owner**：波次 2 守卫与声明面（集成面） | **退出**：`G5-PROJECTION-WIRE` / `G45` 落地，且各包 `*ToRow` 投影往返测试全量覆盖（字段映射或显式「有意丢弃+理由」） | **已落盘·已提交（波次 1）**：各包 `*ToRow` 投影随波次 1 落；`G5-PROJECTION-WIRE` / `G45` 守卫待波次 2 守卫与声明面收口 |
| DEBT-ADMIN-WIRING-01 | 策略键 / 端口声明存在但 assembly 未注入（如 `allow_user_s3`）。**Owner**：专项集成 agent（assembly 接线）；守卫口径归守卫与声明面 | **退出**：`G5-PS-WIRED-PORT` hard 上线；无未注入的已声明端口 / 策略键 | **已收口（波次 1）**：`allow_user_s3`、`SignupHook`、X2 目录端口、announcements←assets、task recovery / assets salvage、bonus KeySpec 等已随 `5f8a87513` 接线；`G5-PS-WIRED-PORT` hard 守卫待守卫与声明面落地 |
| DEBT-ADMIN-DECL-01 | 双端同形清单（audit 词表、公告枚举 / 长度、存储驱动枚举、策略三段、营销策略键）无 codegen 陈旧检查。**Owner**：专项集成 agent（守卫与声明面） | **退出**：按 `declaration-ledger.md` §1 三件套逐组建齐——① 唯一真源（后端能力包 `api/` + `policy` 子包）；② 字节稳定生成命令；③ 陈旧检查 + 禁手写守卫；或按各清单既有口径以静态守卫 + 集合绑定测试固定并在台账登记退出理由。台账同步 `declaration-ledger.md` §2 | **挂中期债（Owner：专项集成 agent）**：不现在手写；等前端消费方落地后统一补生成链（真源→生成→陈旧检查→禁手写守卫）；五组后端契约 / 常量已随波次 1 提交，前端镜像 + 生成命令 + 陈旧检查未建（详见 `declaration-ledger.md` §2）。**2026-12-27 波 4 第 1 批（组 ③ 存储驱动 / CDN 鉴权 / S3 预设词表）已落**：`policysettings/api/contract.go` const 块加 `// tsdeclgen:vocab:` 标记 → `web/src/capabilities/policysettings/generated/vocab.ts`（13 字面量，SHA256 `9E645AF9…09A519`）→ `TestPolicysettingsVocabArtifactCurrent` + `declaration_stale.go` 第 25 条登记；`contracts.ts` 三数组引用生成物（`1e97933ef`）；余组（① audit 排除面 / ② 公告枚举 admin 排除域 / ④ 策略三段 admin 排除域 / ⑤ 营销键）与组 ③ 残余（G1 排除域第二份清单 / G2 `DRAWING_ENGINES` / G3 探针词表）及禁手写守卫留后续批次 |
| DEBT-ADMIN-LIMIT-01 | policysettings 存储探测 limiter 仅进程内；聚簇部署无共享计数器。**Owner**：policysettings 面 + 后续基础设施批次 | **退出**：共享 KV / Redis 计数器接入，进程内 limiter 被替换 | **保持待后续**：limiter 仍进程内；聚簇共享计数器未接 |
| DEBT-ADMIN-SWEEP-01 | assets「上传后始终未挂引用」临时资源回收 sweep 是否覆盖待确认。**Owner**：assets 面 | **退出**：覆盖性测试复核通过（未挂引用临时资源被 sweep 回收；被引用资源受保护）；缺口径则补 assets 侧 sweep | **已落盘·已提交（波次 1）**：assets `ReclaimUnreferenced` sweep 已补；待覆盖性测试复核后退出 |
| DEBT-ADMIN-ACTIVITY-01 | 无活动事件台账（DAU / WAU / MAU / 活跃天数 / Agent 消息数 / 画布活跃天数）。**Owner**：后续产品 / 数据立项 | D-3 已确认维持不补（2026-12-24）；**退出**：活动事件台账另立项建设后回填，前端再渲染对应列 | **维持默认**：本批不补、前端不渲染；活动台账另立项后回填。**2026-12-26 补注**：登录活跃台账已由 A1 落地（`00091_identity.sql`，`scope=login_active`）；本条剩余范围为老仓业务事件「真实使用活跃」（task / agent_message / canvas / asset / resource），继续 deferred |
| DEBT-ADMIN-REFCOUNT-01 | 平台存储历史条数 / 引用资源计数不补。**Owner**：assets 面（后续波次） | **退出**：引用计数经 assets 窄端口暴露后另批接线；禁 policysettings 直查 assets 表 | **保持待后续**：引用计数走 assets 窄端口，另批处理 |

> **台账口径（2026-12-24 确认）**：`technical-debt-ledger.md` 范围仅限 canvas 跨子包轴散居条目，**不收录本批管理员面债务**；`DEBT-ADMIN-*` 一律在本表登记，不在该台账开条目。

**营销（affiliate/bonus）隐式不变量（2026-12-24 裁定补登）**：① 签到同日幂等：唯一约束 user_id+date，回放 / 重复领取测试固化；② 策略键三段：`api/policy.go` + `policy` 子包 + assembly KeySpec，前端读 catalog（不手写镜像）；③ 账本引用幂等：账本写入经 billing 端口，reference_key 幂等，affiliate 不算钱不写账本表；④ SignupHook 失败语义：失败不阻塞注册，幂等 reference_key `signup:<userId>`；⑤ 单位口径：microcredits / cents 字段带单位后缀，前端唯一换算助手（C3）。

### 7.1 单一真源收口结论（2026-12-24，占位表）

> 本表先落结构性收口形状；终态结论待专项集成 agent 回填，本轮不编造结论。状态词：`已单点化` / `评估中（专项集成 agent 回填）`。

| 真源轴 | 收口形状（唯一真源落点） | 状态 |
| --- | --- | --- |
| request-id / trace-id 中间件 | HTTP 入口单点中间件（assembly / cmd 生成 / 清洗 / 透传 + 响应头回写）→ `backend/foundation/requestmeta` 纯包（唯一 context key + 唯一读取函数，缺失空串语义）；写线 / 审计统一从它读；禁各包自造 header / ID / 第二中间件 | 已单点化（2026-12-25 落地；pg_live harness 断言已随集成面收口） |
| audit 词表 + 快照 | `foundation/audit` 常量块 + `audit/api` 别名导出；写线一律引用常量、禁裸字面量；快照字段随 `foundation/audit.Entry` | 已单点化（波次 1）；前端镜像随中期债 |
| Operation 词表（channeladmin） | 常量单一真源归 `backend/capability/channeladmin/api`（channel 专项交常量与清单需求）；**跨端三件套（生成物 / 陈旧检查 / 禁手写守卫）与 `web/scripts`、`backend/scripts/arch` 落点归我方集成面**（Owner：专项集成 agent） | 评估中（专项集成 agent 回填） |
| 策略键默认值 | 各能力包 `api/policy.go` + `policy` 子包（默认值 / 归一化 / 范围校验唯一真源）；`policysettings` 只持 `KeySpec{Key,Kind,Owner}` 目录，不持业务 DTO | 已单点化（波次 1）；三件套随中期债 |
| 兜底幂等 billing 单入口 | `RestoreChargeByReference` / `WaiveByReference`；状态门 + 账本唯一键在 billing 内部收口；不补 `00089` 列；测试钉「同键重放 / 换键拒绝 / 已处理状态」三情形。**2026-12-26 列口径修订**：同 L247；不补 00089 列为当时兜底，结构化状态 / 失败信息列按 §11.3 裁决，单入口幂等收口不变。 | 已单点化（2026-12-24 裁定） |
| 其他 | 待专项集成 agent 回填 | 评估中（专项集成 agent 回填） |

---

## 8. 本批文档回填记录（2026-12-24）

- 新建本文件（总裁定表）。
- `docs/design/gen2/admin-settings-capability-policy-2026-12-23.md` §7.1：`system-performance 缓存清理` 行 → 裁定不迁（A0/R1）；`appearance.logoFrameEnabled` 行 → 裁定不迁（A0/R2）；§7.1 晚更新段「仍待裁定」移除上述两项，并把登录日志详情抽屉（R3→A 纯前端，L4）与响应拦截编辑器（已还债 + A8 补三项）标注状态；**新增 §7.2「2026-12-24 分面裁定收口」摘要**（指向本文件）。
- `docs/build/2026-12-24-admin-remaining-todo.md` §4 裁定记录表：T1–T4 填齐，并加一行指向本文件。
- `docs/design/gen2/declaration-ledger.md` §2：新增审计词表 / 公告枚举与长度 / 存储驱动枚举 / 策略三段 4 行（状态：欠，DEBT-ADMIN-DECL-01）。
- `docs/design/gen2/open-decisions-2026-12-23.md`：追加 OD-2026-12-23-14（B11 手动恢复轴）、OD-2026-12-23-15（活动台账归属）、OD-2026-12-23-16（外观品牌素材上传与匿名公开投递边）、OD-2026-12-23-17（注册 / 签到赠送）、OD-2026-12-23-18（推广本金展示）——当时为「待用户拍板」，默认口径见下条回填。
- **2026-12-24 用户裁定回填**：D-1 裁定做（对齐老项目，task-owned 恢复写面：task `AdminRecoverMedia` / 批量、billing `AdminRestoreCharge` / `AdminWaive`、assets `AdminSalvage`，迁移 `00088` / `00089`）；D-2 裁定做（归营销 `capability/affiliate/bonus`：策略键、签到 / 注册赠送、`00087`）；D-5 裁定做（归营销，本金经 payment 只读端口读时投影，不落 affiliate 列）；D-3 / D-4 维持原默认（用户确认）；范围硬约束：agent / skills 族与 model / logicalmodel / channel / provider-catalog / model-defaults 整块移交专项会话，概览与分析日志面整体移交 channel 专项。上述 OD-2026-12-23-14 / 15 / 16 / 17 / 18 的「待用户拍板」状态以本次回填为准。
- **2026-12-24（落盘后回填）**：用户裁定 + 范围硬约束收口；波次 1 后端 13 包全部落盘（未提交）待集成——identity / affiliate / feedback / audit / payment / billing / storagequota / policysettings / observability / mail / announcements / assets / task。迁移 `00082_affiliate.sql` / `00083_feedback.sql` / `00084_audit.sql` / `00085_payment.sql` / `00087_affiliate.sql` / `00088_task.sql` 已建；`00086` 移交 channel 专项（未建）；`00089` billing 复用既有列、未建。assembly 接线（`SignupHook`、X2 目录端口、`AllowUserS3`、announcements←assets、affiliate policy spec、task recovery / salvage / audit、observability Build/RedisRuntime、policysettings Reset、assets Identity/Fetcher）、前端波次 2、守卫新增、git 提交归集成者 / 后续专项；前端波次 2 待派，channel / logicalmodel / provider-catalog / model-defaults 与概览分析日志整面待交接。
- **2026-12-24（二次回填，账本面控）**：波次 1 13 包 + 迁移 + assembly 接线 + `G5-AUDIT-VOCAB` 已全部提交（assembly 接线 `5f8a87513`；守卫 `e5b435e7b`；波次 2 首批前端 `10f404738`）；§5 W1 各行状态由「已落盘待集成」改为「已落盘·已提交（波次 1）」，前端项标注「波次 2 施工中（对应面控）」；§7 债务表补 owner 与退出条件；`G5-PS-WIRED-PORT` / `G5-PROJECTION-WIRE` / `G45` / `G46` 待波次 2 守卫与声明面收口；前端波次 2 七面控并行（名单见 §5「波次 2 面控名单」）；channel / logicalmodel / provider-catalog / model-defaults 与概览分析日志整面仍待交接。
- **2026-12-24（三次回填，账本面控）**：H-USER-03 裁定关闭（不补 `00089` 列，billing 单入口 `RestoreChargeByReference` / `WaiveByReference` 收口）；H-GATEWAY-01 转进行中·专项集成 agent 落地（单点中间件 + foundation 纯包）；H-ACCOUNT-01~03 已派面控·account 面控施工中；DEBT-ADMIN-DECL-01 转挂中期债（Owner 专项集成 agent，等前端消费方落地后补生成链）；T4 守卫扩面进行中；新增 §7.1 单一真源收口结论占位表（终态待专项集成 agent 回填）；OD-04~07 暂缓、OD-08 按既有 `guards.yml` 销项。
- **2026-12-24（四次回填，channel 口径对齐）**：U9–U12 后端归 channel 专项、前端归我方用户与分组面；Operation 词表常量归 channeladmin/api、三件套落点归集成面；概览只读端口由 channel 侧给合同清单后交 owner 包 / 集成面，不建 `capability/analytics`，前端聚合留 admin model 层；A7 真源 = 目录 enabled 且 active revision 前台模型；P8 只存 model key；§4 `00086` 仍归 channel 专项；§7.1 补 Operation 词表三件套 owner = 集成面；让出通知占位（不碰 / 不回退 / 不提交 channel 侧切片，channel 侧不碰我方 web/docs 未提交改动）待总控通知。
- **2026-12-25（五次回填，账本面控 + 集成面收口）**：`DEBT-ADMIN-REQID-01` 关闭·已销——requestmeta 读取点收尾落地（identity `recordAdmin`/`recordEvent`、audit `Append`/`AppendTx` 从 ctx 读 `foundation/requestmeta.From(ctx)`，journal 旧兜底退役，单测 / 契约测试钉有 ctx→写入、无 ctx→空串，pg_live harness 绑定固定 id 并比对落库值，build / 单测 / arch 全绿）。反馈附件闭环侦察后裁定不改代码：用户侧 assets 上传链已存在；提交侧存在性 / 归属 / 类型门禁属设计推迟项（`AttachmentLookup.ByIDs` 缝未挂 Deps）；dev 路由家族按方案 A 收口（后端用户轴挂 `/feedback`，对齐 identity/assets 根路径家族，前端零改动）；F5 / W1-feedback 行同步现状。
- **2026-12-27（波 7 收口回填，账本 owner + 集成面）**：§1 新增 X20（波 7 分类槽分诊结论与需用户拍板 9 项 / 待裁 / 排除面）、X21（`PlatformStorage` 三→一落地 + assembly 别名供 cmd 壳，G2 合规）、X22（`ReserveRequest` 三包语义名：billing 留名 / task `OrderReserveRequest` / storagequota `UploadReserveRequest` / assets 别名）、X23（seam 注释 96 struct / 33 文件补注规范落地，守卫未标注候选仅余排除面 7 文件）；本波不改守卫、不新增硬判、无兼容层。提交与验收证据见 `admin-handoff-2026-12-24.md` 波 7 收口回填。
- **2026-12-27（流程减负规范落盘，账本 owner）**：§1 新增 X24（变更分档 A / B / C；槽内窄测 + 收口全量验证归集成面一次跑；低风险裁决默认按建议执行并记账；H-FOLLOW 阻塞 / 冻结池二选一且每波净收口；账本单一真源；advisory 不单开波）。仅改文档 / 规则描述，不改守卫实现、不改产品代码、不做 git 写；硬边界（int64 checked 金额、安全密钥、跨域 owner / 写域纪律、SQL 真 PG、禁兼容层 / 双字段、零 baseline、H-EXCL-02 / 03 / 10）未削弱。细则见 `admin-handoff-2026-12-24.md` 派工与验证规范节。