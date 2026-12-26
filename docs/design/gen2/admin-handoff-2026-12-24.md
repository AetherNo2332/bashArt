# 管理员面移交专项清单（2026-12-24）

> **文档维护 owner**：账本文档面控 agent；**状态词**沿用 `admin-rulings-2026-12-24.md` 词表（`已裁定` / `已落盘·已提交（波次 1）` / `波次 2 施工中（对应面控）` / `移交 channel 专项` / `移交 logicalmodel·channel 专项` / `待用户（PG DSN / push）` / `待裁定` / `维持默认`；旧词 `已落盘待接线` / `已落盘待前端` / `已落盘待集成` 仅作历史回填记录保留，不再用于新条目）。
> 口径：本清单只登记「本批不能直接实施」的事项；每条给移交对象、现状、需求内容、证据、验收 / 退出条件、状态。证据取不到文件:行的写「见 rulings §2.x」，**不编造行号**。
> 上游依据：总裁定表 `docs/design/gen2/admin-rulings-2026-12-24.md`（下称「rulings」）；开放决策 `open-decisions-2026-12-23.md`；剩余待办 `docs/build/2026-12-24-admin-remaining-todo.md`。
> **移交纪律（2026-12-24 复盘收口）**：移交事项必须落档成表（对象 / 现状 / 需求 / 证据 / 验收·退出条件 / 状态），不得在裁定表口头悬置；本文件是移交项唯一载体，不另建第二份清单；状态由账本文档面控维护、随收口逐项销项更新，不把「移交」写成「关闭」。

---

## H-CHANNEL · 移交 channel 专项会话（channeladmin / logicalmodel / provider-catalog / model-defaults / 概览分析日志整面）

| 编号 | 移交对象 | 现状 | 需求内容 | 证据（文件:行） | 验收 / 退出条件 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| H-CHANNEL-01 | channel 专项会话（channeladmin） | 本轮 task 恢复写面已落盘·已提交（波次 1；`AdminRecoverMedia` / `RecoverMediaBatch`，迁移 `00088_task.sql`）；channeladmin 侧恢复端点未做 | api-logs 手动恢复三端点：单条恢复 / 批量恢复 / 重查上游；对齐老仓形态，fail-closed 管理门控 + 写审计 | rulings §2.9 B11、§6.1；`backend/capability/task/api/contract.go` | 三端点 + 批量按老仓形态落 channeladmin，审计与门控齐备，回归绿；审计 correlation 已由 requestmeta 收口（H-GATEWAY-01 已销） | 移交 channel 专项 |
| H-CHANNEL-02 | channel 专项会话（前端 api-logs 面板） | 前端 api-logs 面板与恢复动作 UI 未排期 | 批量恢复 UI、恢复动作入口、日志详情抽屉动作；随专项会话前端落地 | rulings §6.1、§2.9 B11 | 恢复动作可从面板 / 抽屉发起，错误态有回执 | 移交 channel 专项 |
| H-CHANNEL-03 | channel 专项会话（channeladmin 读面） | 列表 / 详情投影未扩 | api-logs 投影与查询：`CallLogFilter` 透传、详情抽屉字段投影（任务状态 / 阶段 / 上游状态 / 计费摘要 / 显示名 / 渠道名 / 上游渠道 URL 脱敏） | rulings §2.9 B6/B8、§6.1 | 列表与详情字段齐备，不跨域直读别域表 | 移交 channel 专项 |
| H-CHANNEL-04 | channel 专项（常量与清单需求）；我方集成面（三件套落点） | Operation 词表未落；channel 侧只交常量与清单需求 | 常量单一真源落 `backend/capability/channeladmin/api`；**跨端三件套（生成物 / 陈旧检查 / 禁手写守卫）与 `web/scripts`、`backend/scripts/arch` 落点归我方集成面**；前端选项派生，禁第二份字符串 | rulings §2.9 B1/B5、§6.1 | 三件套齐备；裸字面量进审计 / 日志调用即红 | 移交 channel 专项（常量）+ 我方集成面（三件套） |
| H-CHANNEL-05 | channel 专项会话（channeladmin 聚合） | 未做 | 模型耗时 P50 / P95 序列 | rulings §2.9 O4 | 模型表耗时分位可用，口径与样本窗口写明 | 移交 channel 专项 |
| H-CHANNEL-06 | channel 专项会话（channeladmin 聚合） | 未做 | `errorType` 派生分类（timeout / other），单一声明在 channeladmin 聚合层，只用于分组筛选、不改写 `error_summary` | rulings §2.9 O6 | 异常分组按 (model, capability, errorType, errorSummary) 可筛 | 移交 channel 专项 |
| H-CHANNEL-07 | channel 专项会话（channeladmin 聚合） | 未做 | 按用户 top 模型（常用模型） | rulings §2.9 O5 | 用户活动表常用模型列可出 | 移交 channel 专项 |
| H-CHANNEL-08 | channel 专项会话（含迁移 `00086`） | 迁移未建（`backend/migrations/` 无 00086） | `api_call_logs.billing_order_id` 写入 + 读投影；DTO 可空投影 `billingOrderId` / `reserved` / `actual` / `cost` / `billingStatus` / `usageAvailable`；按订单 ID 批量调 billing 只读投影，禁 calllog 冗余金额 / 成本 | rulings §2.9 B6、§4 迁移表 | 迁移落前缀登记；订单关联可投影，`usageAvailable=false` 出空值不造 0 | 移交 channel 专项 |
| H-CHANNEL-09 | channel 专项会话（channeladmin） | 未做 | 渠道名批量读 `ListByIDs`；DTO 可空缺省回退 ID，不加名称冗余列 | rulings §2.9 B3、§6.1 | 渠道名读时批量投影，不回写日志行 | 移交 channel 专项 |
| H-CHANNEL-10 | channel 专项会话（channeladmin 校验） | 未做 | filter 日期上限 366 天校验，分类化 BadRequest；UTC 日桶默认近 30 天 | rulings §2.9 B10 | 超上限请求被分类化拒绝，UTC 口径可复核 | 移交 channel 专项 |
| H-CHANNEL-11 | channel / 上游专项会话 | 未做 | 「重查上游任务（query-task）」 | rulings §2.9 B11、§6.1 | 上游重查链路可触发并回执 | 移交 channel 专项 |
| H-CHANNEL-12 | channel 专项（后端合同 / 投影）；我方波次 2「用户与分组面」（前端） | **后端合同 / 投影已落**（`logicalmodel/api/contract.go:298-314` 含 `ChannelIDs` / `IsDefault` / `OverrideCount` / `UserCount`；`api/contracttest/contracttest.go:756-789` 投影用例）；**前端 U9 待接线** | U9：后端合同 / 投影归 channel 专项——currency 口径 USD/CNY 两值并列（取消二选一）；`UserGroup` 投影补 `ChannelIDs` / `IsDefault` / `OverrideCount` / `UserCount`。**前端**：currency 双值列、四项渠道覆盖列归我方用户与分组面，等 channel 后端合同落地后按合同接线 | rulings §2.2 U9 | 后端合同先落；双值与渠道覆盖字段可投影，前端列按合同接线可渲染 | 后端已落地（channel 专项）；前端 U9 待接线（用户与分组面） |
| H-CHANNEL-13 | channel 专项（后端合同）；我方波次 2「用户与分组面」（前端） | **后端合同已落**：`UserGroup.ModelOverrides []GroupOverride`（`json:"model_overrides,omitempty"`，空数组 `[]`，键 snake_case，`logicalmodel/api/contract.go:310`）；不再序列化 JSON 字符串；**前端 U11 待接线** | U11：后端合同归 channel 专项——`modelOverrides` 结构化行编辑合同（组装 `GroupOverride[]`，空 `[]`；落地为 DTO 直接数组 `model_overrides: GroupOverride[]`，不再序列化 JSON 字符串）；wire 键名统一 snake_case 并注释钉死。**前端**：`modelOverrides` 结构化行编辑归我方用户与分组面，等合同落地后接线 | rulings §2.2 U11 | 合同先于实现，键名口径有测试钉死；前端按合同接线 | 后端已落地（channel 专项）；前端 U11 待接线（用户与分组面） |
| H-CHANNEL-14 | channel 专项（后端词表校验）；我方波次 2「用户与分组面」（前端） | **后端词表校验已落**：`BadgeStyleNone / BadgeStyleVIP / BadgeStyleSVIP`（`logicalmodel/api/contract.go:262-274`）+ `module.go:693-705` 校验（空值归一 `none`，非法拒绝）；**前端 U12 待接线** | U12：后端校验归 channel 专项——`badgeStyle` 词表常量校验。**前端**：badgeStyle 词表选择、allChannels Switch + 渠道多选（false 且未选提示「分组将无可用模型」）归我方用户与分组面 | rulings §2.2 U12 | 非法 badgeStyle 被后端拒绝；前端分组渠道选择按合同校验 | 后端已落地（channel 专项）；前端 U12 待接线（用户与分组面） |
| H-CHANNEL-15 | logicalmodel·channel 专项 | identity 侧 `CountUsersByGroupCode` 端口已落；**logicalmodel 端口已落**（`logicalmodel/api/deps.go:62-68,103` `GroupUserCounter`；`module.go:650,763` 使用）；**assembly 已注入** `GroupUsers: slice1.Identity`（`backend/assembly/workbench.go:232`） | U13：logicalmodel `api/deps.go` 声明 `GroupUserCounter` 端口，assembly 薄转发；删除分组计数 >0 → ErrConflict 同族 | rulings §2.2 U13 | 分组删除有计数保护，冲突错误分类化 | 已落地（后端端口 + assembly 注入）；待集成复核 |
| H-CHANNEL-16 | channel 专项会话（模型名解析） | 未做 | P8：billing 订单与 api 日志**只存 model key**，读时经 logicalmodel 目录投影 code/name，不反查现价；模型名 / 场景名不落冗余列 | rulings §2.3 P8 | 账单订单可展示模型 / 场景，来源为目录投影，不反查现价 | 移交 channel 专项 |
| H-CHANNEL-17 | channel 专项会话（task 快照带出） | 未做 | B5：`providerStatus` 经 task 快照带出；pollCount 由 task 轮次记录 | rulings §2.9 B5 | 详情抽屉上游状态可由 task 快照读出 | 移交 channel 专项 |
| H-CHANNEL-18 | channel 专项（channeladmin + logicalmodel 自身写域）；owner 包 / 集成面（只读端口）；我方 admin model 层（前端聚合） | 本轮仅做恢复写面，概览读扩口未做 | 概览 O1–O9 / B1–B10 只读扩口。**channel 专项只做 channeladmin + logicalmodel 自身写域**；billing / task / assets / identity 的只读端口由 channel 侧给出合同清单后交对应 owner 包（或集成面）落，不新建 `capability/analytics`；**前端聚合与口径函数留在 `web/src/features/admin` model 层**。建议形状（billing 面控回传，待合同定稿）：billing `AdminOverviewTotals(ctx) (RechargedMicrocredits, ConsumedMicrocredits, OutstandingMicrocredits big.Int, error)`、`AdminOrderAnalytics(ctx, query OrderAnalyticsQuery) ([]OrderAnalyticsRow, error)`；task `AdminTaskCounts` / `AdminQueuedCount` / `AdminTaskSnapshot`；assets 按 UserID 资源计数 | rulings §2.9 O2/O3/O4/O5、§1 X1 | 各 owner 包只读方法落 `api/`；前端聚合行集在 admin model 层；不新建 `capability/analytics` | 移交 channel 专项（合同清单）+ owner 包 / 集成面落端口 |
| H-CHANNEL-19 | logicalmodel·channel 专项 | 口径已定（2026-12-24 对齐） | A7：`frontendModelsEnabled` 单一真源 = **logicalmodel 目录中 enabled 且 active revision 可用的前台模型**；渠道 / 上游模型不参与 | rulings §2.6 A7 | 开关只从目录前台模型取数，无第二份来源 | 移交 logicalmodel·channel 专项 |

| H-CHANNEL-20 | channel 专项会话（logicalmodel 写域） | **已落地·已提交**（`ab848e55c`：`00092_logicalmodel.sql` + logicalmodel；`e154d5554` 前端契约；`d3b32ad89` / `aec1a4ae4` 集成）：四价格列 DB / api / 前端全改名 `*_token_price_microcredits`（`unit_price_microcredits` 不变）；logicalmodel 13 处 `*JSON string` 清零（`capability_spec` / `default_options` / `selector` 为 `json.RawMessage`，`legacy_model_ids` 为 `[]string`）；`model_overrides` 结构化 `[]GroupOverride`（snake_case 键） | logicalmodel 四个价格列改名 `input/output/cached/cache_write_price_microcredits` → `*_token_price_microcredits`（`unit_price_microcredits` 不改）：新增迁移 `ALTER TABLE logical_models RENAME COLUMN` + `logicalmodel/store/store.go` + `logicalmodel/api/contract.go:92-96` + 前端 contracts / adapter（`admin-capability-ports.ts:1309`）同批；同批把 logicalmodel `*JSON string` 13 处按 §7.3 A 改强类型 / `json.RawMessage`（`model_overrides_json` 已有 snake_case 键契约 `logicalmodel/api/contract.go:245-250`） | `adapter-contract-alignment-2026-12-25.md` §7.5、§8.3（L256）、§8.4（L263）；`backend/migrations/00016_logicalmodel.sql:19-23,74-77`；`logicalmodel/store/store.go:86-87,226-227,243-244` | 四列 DB 列名 / api DTO / 前端全为 `*_token_price_microcredits`，SQLite + PG 双测绿；DTO 无 `*JSON string`；`arch --quiet` 0 findings | 已落地·已提交（待联调复核） |
| H-CHANNEL-21 | channel 专项会话（channeladmin 写域） | **已落地·已提交**（`963063b41`；`e154d5554` 前端契约；`d3b32ad89` / `aec1a4ae4` 集成）：channeladmin 17 处 `*JSON string` 清零；对外 DTO 单套 snake_case（transfer 信封改 snake_case）；`selector` 强类型 `PriceTierSelector`、`tags` 为 `[]ModelTag`、`headers` 为 `map[string]string`、`capability_config` / `token_price_rules` 为 `json.RawMessage`；前端表单不再文本框 `JSON.parse` | channeladmin `*JSON string` 17 处（`models_json` / `retired_models_json` / `headers_json` / `tags_json` / `capability_config_json` / `selector_json` / `token_price_rules_json` 等）按 §7.3 A 改强类型 / `json.RawMessage`；同批收口 channeladmin 同文件 snake_case / camelCase 两套 tag（§7.1 证据 `channeladmin/api/contract.go:28-29,55-57` 对 `:436,453,460,471`） | `adapter-contract-alignment-2026-12-25.md` §7.1、§7.3、§8.4（L262）；`channeladmin/api/contract.go:28-29,55-57,83,99,118,126,137,303,315,436,453,460,471` | 对外 DTO 无 `*JSON string`、单套 snake_case tag；前端表单不再文本框 `JSON.parse`；`arch --quiet` 0 findings | 已落地·已提交（待联调复核） |
| H-CHANNEL-22 | channel 专项会话（providercatalog） | **已落地·已提交**（`3453fc265` providercatalog；`d3b32ad89` assembly；`aec1a4ae4` 前端）：四端点（目录浏览 / 刷新 / Key 校验 / 一键安装）在仓（`providercatalog/surface/http/handler.go:36,59-90`）+ 三步向导已挂载 `web/src/features/admin/ui/channels/channels-workspace.tsx:37,524`；typed `PriceTierSelector` 契约已落；四端点 + 向导在仓并已接，成本腿缺口另立专项 | R4 服务商目录向导（pick / connect / pricing）：目录浏览 / 刷新 / Key 校验 / 一键安装四端点 + 前端三步向导；新 DTO 按 §3.4 随专项出生，不预建无消费字段 | `docs/build/2026-12-24-admin-remaining-todo.md:50-56,93`；`adapter-contract-alignment-2026-12-25.md` §7.6 #5、§8.7（L300） | 四端点 + 三步向导落地，窄测试 + `arch --quiet` 0 findings | 已落地·已提交（四端点 + 向导在仓并已接；成本腿缺口另立专项） |
| H-CHANNEL-23 | channel 专项会话（消费方切换）+ assets owner + 集成面 | §8.2 三列已拍板延后冻结（2026-12-25），本批不删（H20–22 未改动这三列，仍维持冻结） | `resources.provider` / `resources.bucket` / `resources.public_url` 删除前的三项前置任务：① 消费方切到 location 派生（legacy 反查 `assets/location/location.go:118-127`、ByProvider 分组 `assets/api/adminresources.go:161-172` / `assets/store/sql.go:60-65`、前端列 / 筛选 `panel.tsx:530,624,669`、`contracts.ts:294`）；② `storage_locations` 补可读 `bucket` 列（`backend/migrations/00076_assets.sql:45-57`，bucket 当前在 `value_json` 内）；③ 确认 access 层签发 URL 覆盖老站直链兜底（老项目 `file-storage.ts:97`、`image-storage.ts:54,76`）。前置全绿后再向用户申请二次确认删列 | `adapter-contract-alignment-2026-12-25.md` §7.4、§8.2（L246-248）、§8.8；`backend/migrations/00075_assets.sql:36-42`、`00076_assets.sql:45-57,65`；`assets/ingest/ingest.go:490,493` | 三项前置全部落地并有窄测试钉住；获用户二次确认后才删列（迁移 + SQLite / PG 双测） | 移交 channel 专项（前置任务）+ assets owner / 集成面 |

> **channel 口径对齐（2026-12-24 最终口径）**：
> - **不迁 / 维持**：下载 / 上传生命周期事件不落库；请求 / 响应 body 不落库（前端不出现对应 Tab 占位）；~~活动 KPI 维持 D-3 不补~~（**2026-12-26 补注**：登录活跃台账已由 A1 专项落地——`00091_identity.sql` + `GET /identity/admin/activity` + 概览「活跃用户」区块，`scope=login_active`；老仓业务事件「真实使用活跃」口径仍不补 / 留扩展）；旧仓 currency 二选一 bug、camelCase `modelOverrides`、自由字符串 `badgeStyle` 均不复制。
> - **我方不碰**：`channeladmin/**`、`logicalmodel/**`、`provider-catalog`、`model-defaults`、概览 / 日志面板前端切片；迁移 `00086` 仍归 channel 专项。
> - **让出通知占位（波次 2 提交与共享文件）**：待专项集成 agent 提交完成后由总控通知。我方确认不碰 / 不回退 / 不提交 channel 侧 `channeladmin/**`、`logicalmodel/**`、api-logs / 概览前端切片；channel 侧不碰我方 `web` / `docs` 未提交改动。

---

## H-ACCOUNT · account 面项

| 编号 | 移交对象 | 现状 | 需求内容 | 证据（文件:行） | 验收 / 退出条件 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| H-ACCOUNT-01 | account 面控（前端入口接线）；门禁推迟项 + 路由家族归集成面 | 后端 `contact` 列已落（`00083_feedback.sql`）；侦察后裁定不改代码：用户侧上传链已存在（assets `/assets/uploads/reserve|chunk|complete`、`/assets/register`、`/assets/probe`，guard 后 `serveCaller` 会话绑定 `UserID=caller`，他人资源 `ErrNotFound`）；feedback 提交已有校验（归属会话解析、空 owner 拒、附件 ≤9、id ≤200、trim 去重） | 三项缺口：① **前端入口接线**——附件按钮占位与上传入口接线点 `web/src/features/account/model/ports.ts:80`、`web/src/app/adapters/account-capability-ports.ts:250,442-456`、`web/src/app/routes/route-modules.ts:215,218`（集成面）；② **资源存在性 / 归属 / 类型门禁**未校验，属设计推迟项（rulings F5 / W1-feedback），预留缝 `feedback/api/deps.go:44-46 AttachmentLookup.ByIDs` 未挂 Deps；③ **dev 路由家族**——已按方案 A 收口（2026-12-25 集成面裁定）：对齐 identity/assets 根路径家族，后端用户轴改挂 `/feedback`（`assembly/slice1.go:395`、`feedback/surface/http/handler.go:20` `userRoute`）；前端 runtime 仍发 `/api/feedback`，dev 代理剥 `/api`（`web/vite.config.ts:104-107`）→ `/feedback` 命中；管理轴 `/admin/feedback` 不变。选 A 理由：feedback 是标准能力包适配器（`createFeedbackAdapter(runtime)`，裸根路径），与 identity/assets/announcements/billing 等同族；前端零改动 | rulings §6.2、§2.5 F5；`assets/surface/http/handler.go:167-176`、`assembly/slice1.go:515`、`assets/api/resourcemanager.go:37-41`、`feedback/api/deps.go:44-46` | 前端入口可上传；门禁缝按推迟口径登记；路由家族用户轴 / 管理轴一致命中 | **已派面控·account 面控施工中**（前端入口）；门禁推迟项保留；路由家族已收口 |
| H-ACCOUNT-02 | account 面控（前端清理，施工中） | archived 分段残留仍在 | 清理 `feedbacks-pane` 的 open / archived 分段残留；归档由 `closed` 状态承担，不做独立归档 | `web/src/features/account/ui/panes/feedbacks-pane.tsx:18-30`（:18 open 状态、:23-24 archived 选项、:30 Segmented）；rulings §2.5 F4 | 面板无 archived 页签 / 筛选 / 文案；closed 状态可表达归档 | **已派面控·account 面控施工中** |
| H-ACCOUNT-03 | account 面控（营销用户侧前端，施工中） | 后端签到 / 奖励 / 佣金投影已落盘·已提交（波次 1）；account 面入口未排期 | account 侧营销入口：签到 `POST /affiliate/checkin`、奖励 `GET /affiliate/bonus`、佣金 / 充值金额展示；写域文件零重叠；用户侧签到 / 奖励归 account 面，管理端营销面板归前端营销面 | rulings §2.4 R1/R3/R6；`open-decisions-2026-12-23.md` OD-17 / OD-18 | 签到 / 奖励 / 佣金列在 account 面可呈现，口径与后端投影一致；与营销管理端面写域零重叠 | **已派面控·account 面控施工中** |

| H-ACCOUNT-04 | feedback 后续批次（后端）+ account 前端接线（见 H-ACCOUNT-01） | 缝未挂 Deps：`feedback/api/deps.go:40-46`（`AttachmentLookup.ByIDs` 声明，`Deps` 未挂）；老项目无对应读投影；§8.7 判「延后」 | 资源存在性 / 归属 / 类型门禁读投影端口挂 Deps + 前端附件入口接线；设计裁决（rulings F5 / W1-feedback）后再施工 | `adapter-contract-alignment-2026-12-25.md` §8.7（L297）；`feedback/api/deps.go:40-46`；H-ACCOUNT-01 | 门禁生效（存在性 / 归属 / 类型）；用户侧附件上传入口可用 | 延后·后续批次（待裁定） |

> **口径核对（2026-12-24）**：波次 2 营销面控**只做管理端**；用户侧签到 / 奖励 / 佣金入口（含 H-ACCOUNT-03 的 `POST /affiliate/checkin` / `GET /affiliate/bonus` / 佣金展示）不属营销波次 2 施工面，归 account 面控施工（H-ACCOUNT-03）。H-ACCOUNT-01 / 02 同为 account 面前端事项，与营销管理端面不重叠。

---

## H-GATEWAY · gateway / 中间件

| 编号 | 移交对象 | 现状 | 需求内容 | 证据（文件:行） | 验收 / 退出条件 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| H-GATEWAY-01 | 已销（pg_live 断言已随集成面收口） | requestmeta 读取点收尾已落地：identity `recordAdmin`/`recordEvent`、audit `Append`/`AppendTx` 从 ctx 读 `foundation/requestmeta.From(ctx)` 补齐 RequestID/TraceID；journal 旧兜底（RequestID 空→entry id、TraceID 空→抄 RequestID）已退役；pg_live harness 已在 ctx 绑定固定 `pg-live-req`/`pg-live-trace` 并断言落库值等于绑定值 | 方案已落地：HTTP 入口单点中间件（assembly / cmd 生成 / 清洗 / 透传 + 响应头回写）→ `foundation/requestmeta` 纯包（唯一 context key + 唯一读取函数，缺失空串语义）→ 写线 / 审计统一从它读；禁各包自造 header / ID / 第二中间件 | rulings §1 X4、§7 DEBT-ADMIN-REQID-01；`identity/admin.go:333/363/420`、`audit/module.go:40/47/59`、`audit/journal/internal/logic.go:56-58`、`assembly/pg_live_governance_test.go:71-100` | 写线从 requestmeta 读 correlation；窄测钉有 ctx→写入、无 ctx→空串；pg_live 测试断言已按新口径更新 | **已关闭·已销** |

---

## H-USER · 待用户 / 外部环境

| 编号 | 移交对象 | 现状 | 需求内容 | 证据（文件:行） | 验收 / 退出条件 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| H-USER-01 | 用户（PG DSN） | 本机检查：未设置 `BASHART_TEST_PG_DSN` 环境变量，无本地 PG 服务；未在有 PG 的机器跑过 feedback / 迁移 PG live | 提供 `BASHART_TEST_PG_DSN`，跑 `go test ./capability/feedback/... ./migrations/... -count=1`（00080 / 00081 / 00083 的 `ALTER TABLE`、关键字 `LIKE ... ESCAPE`） | `docs/build/2026-12-24-admin-remaining-todo.md` §4 T2 | PG live 绿，无方言分支遗留 | 待用户提供 `BASHART_TEST_PG_DSN`（本机检查：未设置环境变量，无本地 PG 服务）——保留环境债，不阻塞 |
| H-USER-02 | 用户（push） | 未推远端，Actions 未首跑 | push 后确认 `guards.yml` 的 `arch --decl` 能拿到 node / bun 并首跑绿 | `docs/build/2026-12-24-admin-remaining-todo.md` §4 T3；`.github/workflows/guards.yml` | Actions 首跑绿；红则按日志调整 workflow | 待用户（需本人执行或明确授权） |
| H-USER-03 | billing 面控（单入口收口；2026-12-24 用户裁定） | billing orders 既有 `idempotency_key` 列（迁移 00005 / 00006）；恢复决策幂等现状由 task 指纹（00088 `key_hash` + `fingerprint`）+ billing 状态门 + 账本唯一索引兜底 | **用户裁定：不补 `00089` 列，维持现有兜底**；恢复决策幂等由 billing 单一入口 `RestoreChargeByReference` / `WaiveByReference` 收口——状态门 + 账本唯一键在 billing 内部处理；契约定测试钉「同键重放 / 换键拒绝 / 已处理状态」三情形 | rulings §2.9 B11、§4 迁移表；`backend/capability/billing/api/contract.go:186-199` | 单入口测试钉三情形；状态门 + 账本唯一键 billing 内部收口；无第二份幂等口径 | **已裁定·关闭（由 billing 单入口收口）** |

---

## H-EXCL · 排除面清单（不碰）

| 编号 | 移交对象 | 现状 | 需求内容 | 证据（文件:行） | 验收 / 退出条件 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| H-EXCL-01 | 外部协作方 | 未开工 | `agent` / `skills` / `skill-edit` / `skill-curation` / `agent-lessons` 族一律不碰 | rulings §0 范围硬约束① | 本仓不出现上述写域改动 | 排除不碰 |
| H-EXCL-02 | 另一专项会话 | 并行批次在写 | `model` / `logicalmodel` / `channel` / `provider-catalog` / `model-defaults` 整块（含 channeladmin 写域）不碰 | rulings §0 范围硬约束② | 本批不改上述包与 api-logs / analytics 写域 | 排除不碰 |
| H-EXCL-03 | 暂缓（待重设计） | 未开工 | `workbench`、`drama`、`ecommerce` 待产品形态重设计后再开发 | rulings §3 排除项；remaining-todo §3 | 本批不派写面 | 排除不碰 |
| H-EXCL-04 | 单独立项 | 未开工 | `ark-private-assets`（4 表 + 26 端点 + 上游控制面）不塞 assets | rulings §0 范围硬约束④ | 不进 assets 能力包 | 排除不碰 |
| H-EXCL-05 | 已清理勿复活 | 已退场 | plugins / pose-library / prompt-templates / system-update / LibTV / inspirations 六不迁项 | rulings §0 范围硬约束④ | 前端占位与后端键不复活 | 排除不碰 |
| H-EXCL-06 | 集成面（专项集成 agent） | 子 agent 不得改 | 前端 `web/scripts/guard*.mjs` 与 `guard.test.ts` 归集成面 | rulings §5 派工架构；`web/scripts/guard.mjs`、`web/scripts/guard.test.ts` | 守卫脚本只由集成面改动 | 排除不碰（归集成面） |
| H-EXCL-07 | 集成面（专项集成 agent） | 五组清单后端契约 / 常量已落，三件套未建 | DEBT-ADMIN-DECL-01 声明三件套欠账（audit 词表 / 公告枚举与长度 / 存储驱动枚举 / 策略三段 / 营销策略键）归集成面收口 | rulings §7 DEBT-ADMIN-DECL-01；`declaration-ledger.md` §2 | 五组三件套齐备或债务按口径退出 | 排除不碰（归集成面） |
| H-EXCL-08 | channel 专项 | 面板主体未排期 | 概览 / 分析日志面板主体移交 channel 专项，集成面与 admin 前端不重复施工 | rulings §2.9、§6.1 | 面板实现归专项会话 | 排除不碰（移交专项） |
| H-EXCL-09 | workbench 重设计会话 | 未开工（workbench 暂缓，见 H-EXCL-03） | §8.6 判 `Principal` workbench 副本「延后」：重设计时收敛到 `foundation/identity/identity.go:36` 单源，删 `modules/workbench/api/contract.go:29` 副本，不再新增同形主体副本 | `adapter-contract-alignment-2026-12-25.md` §8.6（L282）；`modules/workbench/api/contract.go:29`；`foundation/identity/identity.go:36` | 重设计产物直接引用 `foundation/identity.Principal`，无同形副本 | 排除不碰（暂缓，待重设计） |

---

## H-INTEG · 移交专项集成 agent（波次 1 已收口；波次 2 首批已提交）

> **组状态（2026-12-24 三次回填）**：**波次 1 已完成（提交 17 笔 + 波次 2 首批 `10f404738`）**；波次 2 前端七面控**施工中（面控）**。波次 1 assembly 接线、`foundation/audit` 词表与快照字段、迁移前缀登记已随提交收口；残余在办项为守卫收口（H-INTEG-02，进行中）与声明三件套（H-INTEG-03，挂中期债），归波次 2 守卫与声明面继续。

| 编号 | 移交对象 | 现状 | 需求内容 | 证据（文件:行） | 验收 / 退出条件 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| H-INTEG-01 | 专项集成 agent | 各包端口 / 策略键已声明，assembly 已接线收口 | assembly 全部接线：S1 oauth 透传 `oauth_policy_source.go:56-68`；S2 `AllowUserS3`；X2 目录端口注入 affiliate / assets；announcements←assets 窄端口；profile 随机源；observability BuildSummary 注入；policy reset 路由挂载；audit Recorder 快照透传；feedback 会话快照端口；identity `SignupHook` → affiliate；affiliate ← payment 本金只读端口；task ← billing 决策 / assets salvage；bonus 策略 KeySpec 注册 | rulings §5「集成者收口」 | `go test ./assembly/... -count=1` 绿；无未注入的已声明端口 | **已完成（波次 1）**：assembly 接线随 `5f8a87513` 收口；收口测试由集成者验收 |
| H-INTEG-02 | 专项集成 agent / 波次 2 守卫与声明面 | `G5-AUDIT-VOCAB` 已落地；`G5-PS-WIRED-PORT` / `G5-PROJECTION-WIRE` / 前端 G45 / G46 / G26b 待收口；`G5-PS-KEY-SOURCE` 纳入 `cmd/**` 与 policysettings 自身包裸键扫描已派专项集成 agent | 后端 `G5-AUDIT-VOCAB`（已落地）、`G5-PS-WIRED-PORT`、`G5-PROJECTION-WIRE`(advisory)；前端 G45 / G46 / G26b 建议落地；`G5-PS-KEY-SOURCE` 纳入 `cmd/**` 与 policysettings 自身包裸键扫描 + 夹具 | rulings §1 C5、§5 波次 2 守卫行 | 守卫进 `rule.go:59` 注册表；本地窄跑 + 流水线可执行；裸键扫描覆盖 `cmd/**` 与 policysettings 自身包并有夹具 | **进行中·专项集成 agent**：`G5-AUDIT-VOCAB` 已落地（`e5b435e7b`）；`G45/G46/G47` 已在 `guard.mjs` 登记 advisory（首批 `10f404738`）；`G5-PS-KEY-SOURCE` 扩面与其余守卫待波次 2 守卫与声明面收口 |
| H-INTEG-03 | 专项集成 agent / 波次 2 守卫与声明面 | 三件套未建 | DEBT-ADMIN-DECL-01 五组声明三件套收口（真源 → 生成 → 陈旧检查 + 禁手写守卫），台账同步 `declaration-ledger.md` §2 | rulings §7 DEBT-ADMIN-DECL-01 | 五组清单陈旧检查可执行；禁手写守卫生效；或按既有静态守卫 + 集合绑定测试口径登记退出 | **挂中期债（Owner：专项集成 agent）**：不现在手写；等前端消费方落地后统一补生成链（真源→生成→陈旧检查→禁手写守卫）；五组后端契约 / 常量已随波次 1 提交 |
| H-INTEG-04 | 专项集成 agent | 波次 1 16 施工笔 + 2 纪律文档笔已提交；波次 2 首批 `10f404738` 已提交 | 按包显式路径分批 git 提交；总控监督确认 | rulings §5 派工架构；remaining-todo §5 | 每包提交路径清晰，无跨包混提 | **已完成（波次 1 + 波次 2 首批）**：波次 1 提交 17 笔（含纪律文档）+ 波次 2 首批 `10f404738`；后续波次 2 各面控产物仍由本 agent 统一提交 |
| H-INTEG-05 | 专项集成 agent | assembly 接线已收口；前端波次 2 已启动 | 跨包收口验收（`go test ./assembly/... -count=1`）；通知总控唤醒前端面控（波次 2 七面控） | rulings §5 验收口径 | assembly 测试绿；前端面控按序唤醒 | **已完成（波次 1）**：assembly 接线收口；前端波次 2 七面控已并行施工 |
| H-INTEG-06 | 专项集成 agent | 前置项已随波次 1 提交 | `foundation/audit` 词表与快照字段验收；00082–00088 迁移文件头与 `migrations/ownership.txt` 前缀登记验收 | rulings §5「集成者前置」、§4 迁移表 | 词表 / 快照字段被写线引用；迁移前缀登记齐备 | **已完成（波次 1）**：词表 / 快照字段 / 迁移前缀随 `04b9fd019`、`e5b435e7b` 落盘并验收 |
| H-INTEG-07 | 专项集成 agent | 生产零引用，仅注释残留（如 `task/policy/internal/logic.go:17` 及 assembly 侧注释）；已退场提交 `7ce653664`；§8.7 判「删除」 | 清掉 `runtime_policy` 遗留注释口径；`G5-PS-RUNTIME-FREEZE` 维持（新增引用即红） | `adapter-contract-alignment-2026-12-25.md` §8.7（L298）；`docs/build/2026-12-23-admin-settings-handoff.md:137` | 仓内 `runtime_policy` 零代码引用（注释亦清）；守卫保持绿 | 待集成面清理 |

---

> **文档维护 owner**：账本文档面控 agent；状态词沿用 `admin-rulings-2026-12-24.md` 词表。本清单随专项收口逐项销项，销项记录回写本表「状态」列与 rulings §7 债务表。
