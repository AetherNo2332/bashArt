# 2026-12-19 admin + settings 缺口侦察落档

- **基线**：`0da4fbd68`（`feat(front): profile 加载中等待门禁——await 会话稳定后一次点击判定`）
- **功能来源**：`F:\Trae projects\open-ai-canvas`（旧仓，只读；按 admin / settings 页面代码静态分析，不打开网页）
- **对照对象**：`F:\Trae projects\bashArt-greenfield`（当前仓：Go `backend/capability`、`backend/modules`、`backend/foundation`、`backend/assembly`、`backend/migrations`；前端 `web/src/features/admin`、`features/account`、`capabilities`、`app/adapters`、`services/api`）
- **范围排除**：drama、ecommerce、workbench 消费业务包重做，暂不纳入；ecommerce 后台配置页同样排除；workbench 仅在工具契约/admin 工具目录边缘被提及。
- **原始侦察报告**：`docs/build/recon/2026-12-19-admin-settings-gap/`（`01-storage-oss.md` … `10-analytics-logs-feedback.md` + `L0-索引.md`，共 11 份，每份含旧页面行为、旧后端端点/表、当前实现对照、Go 缺口、前端缺口、优先级六节，结论带 `file:line` 证据）。
- **性质**：本轮只做落档与汇总，不改业务代码；下文“缺失”均以基线提交为准，存量债务原文状态可能早于基线，已在备注列标明。

---

## 1. 一句话结论

当前项目在 **identity / assets / billing / payment / affiliate / policysettings / audit / channeladmin / logicalmodel / provider / protocol / generation / mail / workbench（部分）** 已具备后端骨架，但相对旧仓 admin + settings 面，**多数运营与设置域仍是“后端无包或无 HTTP 面 + 前端注册表占位/端口 unavailable”**；最突出的空白是 **ARK 私域素材、站点外观/公告、技能/插件/姿势库/提示词/Agent 记忆、分析/反馈/诊断、系统运维（更新/性能/响应拦截/LibTV/RunningHub）**，以及已建包的 **storage 运营面、渠道/模型聚合读面、用户目录与登录日志、SMTP 配置与邮件日志、支付 admin 写面与导出、管理员访问设置**。

---

## 2. 十域结论矩阵

| # | 领域 | 已有基座 | 关键缺口（后端） | 关键缺口（前端/接线） | 报告 |
| --- | --- | --- | --- | --- | --- |
| 01 | storage / OSS | `capability/assets` 基础能力 + local/s3(minio-go) 驱动 | 存储表单仅 3 字段且 probe 禁用；资源页只读、删除禁用；缺连接测试、admin 文件预览、容量账本（单行绝对值 vs 旧仓多行可追溯 grants：撤销/到期/支付订单关联）、用户自带 OSS（`allow_user_s3` 无消费）、阿里云/腾讯/七牛原生驱动与 CDN 签名 | 存储表单/资源页字段与动作不全；`storage-pane.tsx` 为禁用外壳；`AssetAdminPort` 缺连接测试/用户存储/授予撤销/文件预览 | `01-storage-oss.md` |
| 02 | ARK 私域素材库 | `assets`、`billing`、`policysettings` 基座可复用 | 几乎从零：无合同、无表、无上游适配、无路由 | 仅注册表占位与空态壳；`features/assets` 的 `ArkCertifyPort` 为 null 占位 | `02-ark-assets.md` |
| 03 | 渠道 / 逻辑模型 / Provider / Protocol | `channeladmin`/`logicalmodel`/`protocol`/`provider`/`generation` 写骨架与公开 `GET /api/models` 已落 | 后台聚合列表、启停排序、健康聚合、上游拉取/导入/连接测试、服务商目录向导、线路模拟/报价、公共目录投影缺失 | 渠道/模型页为 B-03 占位；消费端 `listModels` 全部回退 | `03-channels-models.md` |
| 04 | 支付 / 计费 / 兑换码 / 返佣 | 账本、兑换码、订单状态机、支付下单/回调/对账导出、返佣入账主干已落 | 管理写面（商品 CRUD、渠道配置、支付设置、积分策略、批量核对、兑换码停用）、三条 CSV 导出、推广概览与本人返佣缺失；旧写面已按 `payment-admin-write-surface-2026-12-18.md` 裁决另立设计 | 钱包/推广中心/admin 支付多页接线缺失（见 §6 支付债务） | `04-billing-payment.md` |
| 05 | 用户 / 用户组 / 登录日志 / 访问策略 / 资料 | 自助账号主链 + Principal/Authorizer/WorkerGrant + audit 台账已落 | 用户目录管理面（List/Create/Update/Delete/BulkDisable/Detail）、登录日志（无表/无端点）、完整访问设置（协议/Linux.do/登录模式/`require_*`）缺失或半实现 | `profile-pane` 控件禁用；users/user-groups/login-logs/access 配置多为占位 | `05-identity-access.md` |
| 06 | 邮件 | 投递底座（`email_logs`、域名白名单 fail-closed、90 天清理）+ SMTP 传输已闭环 | 后台 SMTP 配置读写、测试发信、日志查询/统计、模板渲染、用户订阅五项基本缺失 | email 配置未绑 `policyKey`；日志页空页 | `06-mail.md` |
| 07 | 站点外观 / 欢迎页 / 公告 / Banner / 灵感 / 用户偏好 | `policysettings` 通用 KV 底座 + 主题单一真源 `theme-provider.tsx` | 无 appearance/announcement/banner/inspiration/welcome 包与表 | admin 仅三条占位；公告/banner 空页、无灵感条目与欢迎页开关 | `07-site-appearance-announcements.md` |
| 08 | 系统策略 / 功能开关 / 运维 / 第三方 | 只有 `policysettings` 通用 KV（`system_settings` + CAS revision + 审计 + `/admin/settings`） | 12 组设置面中 2 组半实现、10 组缺失：运行时策略、功能开关、绘图引擎、响应拦截、LibTV、Agent 调度/Worker 状态/联网搜索/默认技能、RunningHub、系统更新、系统性能、提示词偏好 | 9 个注册表占位对象；`prompt-preferences`/`runninghub` 无适配器 | `08-policy-runtime-ops.md` |
| 09 | 技能 / 插件 / 工具 / 姿势库 / 提示词 / Agent 记忆 | 仅 `modules/workbench` 工具/预设部分已落 | `skills`/`plugins`/`poselibrary`/`prompts`/`agentmemory` 的 capability、表、路由、capabilities 客户端与 admin 端口全缺 | 仅有骨架和回退（`features/skills` 端口无后端） | `09-skills-tools-extensions.md` |
| 10 | 分析看板 / 请求日志 / 反馈 / 诊断 | `audit` 台账 + `api_call_logs` 写链路（无管理读面，是否落库待确认） | 分析看板、反馈域、诊断包、日志详情/媒体恢复全部缺失 | 四个 pane 为占位 + 端口 unavailable | `10-analytics-logs-feedback.md` |

---

## 3. 后端缺口清单（按 gen2 域包纪律给落点）

### 3.1 建议新建 capability

- `arkasset/`（或 `assets/privateasset/` 子包）：ARK 私域素材合同/表/上游适配/路由。
- `providercatalog/`（或 `channeladmin` 子包）：服务商目录、向导数据。
- `feedback/`、`analytics/`、`diagnostics/`：反馈收件箱、分析看板聚合、诊断包。
- `announcements/`（可并入 `banner/` 思考）、`banner/`、`inspiration/`、`siteappearance/`（可选；可先由 `policysettings` 键承载）。
- `skills/`、`plugins/`、`poselibrary/`、`prompts/`、`agentmemory/`。
- `agentruntime/`（或 `agentgateway/scheduler/` 子包）、`systemupdate/`、`observability/`。

### 3.2 扩展现有包（不新建顶层 capability）

| 现有包 | 需要补的子包 / 合同 / HTTP | 迁移与附注 |
| --- | --- | --- |
| `assets` | `api` 扩 `AdminResources`（provider 聚合、待卸载最早时间、最后删除错误、status/provider/bucket 筛选、`ReadResourceAsAdmin`）；`Quota` 账本端口；新子包 `storageprofile`；HTTP 加 `/assets/admin/storage/test`、`/assets/admin/resources/{id}/file`、`/assets/admin/users/{id}/storage`、`/assets/admin/grants/{id}/revoke`、`/assets/grants`、`/assets/settings/oss*`；`cmd/server/infra/s3.go` 加 Verify 与 env↔policysettings 双源校验 | 迁移 `0005x_assets.sql` 重建 `user_storage_grants` 账本（可追溯/撤销/到期/订单关联），`resources` 补 `mime/size/provider/bucket/status`，新建 `storage_locations`、`user_oss_settings` |
| `channeladmin` | `health` 子包；跨渠道聚合/启停排序/复制导入导出；上游 fetch/import/test；日志读面与 `/admin/api-logs*` | 与 `03` 报告列出的旧路由一一对齐 |
| `logicalmodel` | `AdminModelProjection`/`Simulator`/`Quoter`/公共目录投影；`GET /admin/user-groups` | 前端渠道/模型读面依赖 |
| `protocol` | `surface/http` 协议目录读面 | — |
| `provider` | `transport` 补 RunningHub 适配 | — |
| `payment` | `product/`、`provider/`、`records/` 三条 CSV 导出 | 遵循 `payment-admin-write-surface-2026-12-18.md` 裁决（读/写合同另见 §6.3） |
| `billing` | `policy/`、`redeem/` 停用、`adminread/` `ListOrders`、`order/` 批量核对 | 账本操作与 `credit-operations` 映射 |
| `affiliate` | `profile/`：概览/邀请人/本人返佣 | — |
| `identity` | `admin/` 用户目录管理面 + Detail；登录事件写线 | 登录日志复用 `audit` 还是独立表待裁决 |
| `audit` | `Filter` 扩时间/结果（或另建 `login_logs`） | — |
| `policysettings` | 键目录 + 校验器 + 公开读轴：`runtime_policy`、`feature_availability`、`drawing_engine`、`response_interception`、`agent_web_search`、`libtv`、外观、`welcome`、访问协议与 Linux.do | 目前仅通用 KV |
| `mail` | `config/`、`surface/http` 三端点、`store` 日志读轴、`template/`、`subscription/` | 投递底座已闭环 |
| `modules/workbench` | 停用项列表、publish/unpublish | 仅工具/预设管理边缘，不展开消费业务 |

> 归口与边界：`docs/build/storage-s3-debt-ledger-2026-12-18.md:39` 明确“不建 `capability/storage`、不把存储放入 `foundation/`”，存储归 `capability/assets`，驱动留 `cmd/server/infra/`；本轮报告与该裁决一致。

---

## 4. 前端缺口与后端接线清单

- **装配层**：`web/src/app/adapters/admin-capability-ports.ts` 当前只映射 policy（storage 3 字段）/assets admin/affiliate，其余域全部走 `unavailable-ports.ts` 回退；`capabilities/` 仅 `affiliate/assets/billing/identity/payment/policysettings`，缺 `mail`、`audit`、`ark`、公告/外观、分析/反馈/诊断等客户端能力包。
- **admin 注册表**：storage 表单仅 3 字段且 `registry.ts:601` probe 禁用；resources（`:712-725`）无统计/筛选/分页/勾选/预览且删除 disabled；渠道/模型、runtime-policy/features/agent/drawing-engine 等 9 个对象、email 等均为占位或字段不符；公告/banner 空页、无灵感条目与欢迎页开关。
- **account / settings**：`storage-pane.tsx:14-82` 为禁用外壳且 `AccountPorts` 无 storage 方法；`preferences`/`prompts`/`runninghub` 等无适配器；`profile-pane` 控件禁用；无钱包/推广/反馈提交/诊断导出真实接线。
- **`capabilities/assets`**：`AssetAdminPort` 只有 `listResources`/`storageStats`/`deleteResources`，缺测试连接、用户存储详情、授予/撤销、读者文件预览等；`features/assets` 的 `ArkCertifyPort` 仍为 null 占位。

---

## 5. 施工波次与待裁决

- **P0**：01 连接测试 + 存储表单补齐/回读校验 + 资源运营页（stats/筛选/分页/选择删除/预览）+ S-03 双源校验；06 邮件配置/测试发信/日志读；05 访问设置键补齐 + 分组列表端点；03 渠道/模型聚合列表读与启停排序；10 `api_call_logs` 读面 + 写链路落库确认；07/08 `policysettings` 键目录与公开读轴基础。
- **P1**：01 容量账本迁移 + 撤销/历史 + 用户存储面板 + 与 04 联合接支付/计费容量商品发放；04 兑换码停用/商品 CRUD/导出/推广概览/钱包；05 用户目录 + 登录日志（先裁决路线）；06 模板/订阅；08 功能开关/运行时策略/提示词模板；09 workbench 补全 + prompts；07 外观/公告/banner。
- **P2**：02 ARK 新 capability + 上游适配；07 灵感上新；09 skills/plugins/poselibrary/agentmemory；10 feedback/diagnostics/analytics；03 providercatalog + 模拟/报价/公共目录；01 用户自带 OSS + 多供应商（须先裁决与“平台凭证只走 env”冲突）；08 agentruntime/systemupdate/observability/RunningHub。
- **P3**：01 存量债务 S-01/S-02/S-04/S-05/S-06/S-07；各域 PG 活库验证与真实联调走查。

**关键待裁决**（详见 `docs/build/recon/2026-12-19-admin-settings-gap/L0-索引.md:177-187`，批次建议见同文件 `:171-175`）：用户自带 OSS 凭证入库与 2026-12-18 裁决冲突及是否恢复 6 供应商矩阵；ARK 归属新包还是 assets 子包；providercatalog 归属；登录日志复用 audit 还是独立表；SMTP 配置持久化落点；外观用 policysettings 键还是新包；灵感同步走 job/eventbus；Agent Worker 上报通道是否存在；`api_call_logs` 报文是否落库；旧仓表名/列差异需以旧库复核（多份报告已标注为 GORM 推断/待确认）。

---

## 6. 存量债务索引（其他文档中尚未关闭的条目）

> 口径：以下均为**其他文档原文登记的剩余债务**，给出“文件:行号”便于按图索骥；备注列是本轮对基线 `0da4fbd68` 的快速快照校核，**最终状态以对应文档最新章节/收口记录为准**。已标注“已关/有意不做”的条目不再重复计入。

### 6.1 存储 / 资产 / 邮件 / 计费 早期接受债务

| 文档:行号 | 条目 | 剩余内容（摘要） | 快照备注 |
| --- | --- | --- | --- |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:26` | **S-01** | 真实 S3 端点未联调；缺 `/assets/admin/storage/test`；前端 probe 禁用 | 未关闭（对应 01 报告 P0） |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:27` | **S-02** | `Join` 未升级真实 S3 multipart 会话 | 未关闭（需先裁决路线 B） |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:28` | **S-03** | `storage.setting.*`/`storage.system` 与 `BASHART_STORAGE_S3_*` 双源缺启动期交叉校验 | 未关闭（P0） |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:29` | **S-04** | admin 新 SQL 仅 SQLite 验证，PG 实库未跑 | 未关闭 |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:30` | **S-05** | 前端未与真实后端联调；资源批量删除 UI 禁用 | 未关闭 |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:31` | **S-06** | 对象写入/读取为 `[]byte` 整包，大对象内存/带宽未优化 | 未关闭 |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:32` | **S-07** | 其余 provider 故障路径/SigV4 假端点未覆盖 | 未关闭 |
| `docs/build/storage-s3-debt-ledger-2026-12-18.md:33` | **S-08** | 其它 admin 配置对象与浏览器端到端未接通/未验证 | 未关闭；同文 `:39-43` 为“有意不做”，不再登记 |
| `docs/design/gen2/storage-s3-construction-2026-12-18.md:123-129` | §6 已登记债务 | 连接测试端点、Join multipart、双源配置校验、整包 `[]byte`、其余 admin 配置 unavailable | 与 S-01/S-02/S-03/S-06/S-08 同源，按 S 编号跟踪 |
| `docs/API.md:161` | assets 未暴露项 | catalog list/search、单资源 offload 触发、`?d=` token 过期校验、真 RefChecker/转码/远端 8MB head 读端口、`allow_user_s3` 无消费 | 未关闭 |
| `docs/API.md:170` | 本切片未做 / 已知债务 | 真实 `yingce.payment/v1` 支付 provider（当前 fail-closed）、`storage` 商品 defer、`topup_products`/`referral_profiles` seed、跨域 task/provider Facts、T2.6 剩余（cookie 名/TTL、白名单上限、验证码窗口、头像裁方、停用 admin 补选）、assets 真视频转码/远端 8MB head 读端口/`allow_user_s3` | 未关闭；`AUDIT-1` 等已在 W4 关闭 |
| `docs/superpowers/plans/2026-12-16-slice1-w2-w5-prd.md:102` | W2 接受债务 | T2.6：cookie 名/TTL、白名单上限、验证码窗口、头像裁方、停用 admin 补选、Sweep 调度后置；`verify_email` 枚举与验证码同 target 遮蔽 | 后置保留；Sweep 调度已由 W4 maintenance 承接 |
| `docs/superpowers/plans/2026-12-16-slice1-w2-w5-prd.md:109` | W3 剩余债务 | 真实视频转码、远端 8MB head 读端口、`allow_user_s3` 消费等后置，不用假实现填补 | 未关闭 |
| `docs/superpowers/plans/2026-12-16-slice1-w2-w5-prd.md:157` | 不重开 W1/W2/W3 债务 | 真实 yingce 支付 adapter、storage 商品实际 grant、真实视频转码、远端 8MB head 读端口、`allow_user_s3` 消费、`noReferences` 换真实 RefChecker、T2.6 等 | 未关闭（同 API.md:170） |
| `docs/superpowers/plans/2026-12-16-w4-debt-register.md:15` | **SEED-1（R2）** | `topup_products` / `referral_profiles` 默认种子未做，BLOCKED 等产品目录/返佣值 | 仍 BLOCKED；详见同文 `:53-62`，状态汇总 `:24` / `:120` |
| `docs/superpowers/plans/2026-12-16-w4-debt-register.md:20-21` | W4-M6 / W4-M7 | `policysettings` `NewID` 可选；PG governance 删 `allow_user_s3` seed 走 revision-0 | 已 ACCEPTED（非待修，仅保留口径）；同文 `:13-18`、`:111-122` 为已关闭项 |

### 6.2 前端解耦 / 结构债务

| 文档:行号 | 条目 | 剩余内容（摘要） | 快照备注 |
| --- | --- | --- | --- |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:46-56` | **FE712-01 ~ FE712-11** | 各域路由耦合/依赖袋/读 null/`available` 整域开关/设备 IO 直连等（account、admin、agent、assets、creation、skills、tasks、shortplay、drama、canvas）；明细逐行见 46–56 | 软门禁，仍为存量清单 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:119` | **FE713-01** | `services/api/http.ts` 转发门面仍在，`features/canvas/api/http-transport.ts` 仍从 `@/services/api/http` 导入 | 快照 `web/src/services/api/http.ts` 仍存在，未关闭 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:120` | **FE713-02** | `generation`/`provider`/`protocol` 无 HTTP 面；`task`/`eventbus`/`storage`/`authz`/`skills`/`tools` 目录不存在（原文口径） | 部分已随 12-18 变化（`task`/`eventbus` 已有相关 HTTP/包），需按最新报告复核；对应本轮 08/09 缺口 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:121` | **FE713-03** | 公开登录配置已接（12-18）；**残留**：共享画布摘要端点、Profile 缺头像 URL/OAuth 提供方字段 | 未关闭 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:122` | **FE713-04** | `app/auth-scene/api/ports.ts` 仅声明 `login` 无 `register`，登录表单注册模式仍走 `login` | 快照 `ports.ts:65-67` 已增 `register`，可能已部分解决，表单分派需复核 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:123` | **FE713-05** | `features/assets` 与后端能力形状不一致：catalog list/folders GET、restore/purge、probe 形状、uploadChunk bytes、complete 返回 Resource、无 ark/external、DTO 无 json tag | 未关闭（与本轮 01/02 报告一致） |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:124` | **FE713-06** | `foundation/storage` 实例名改 `foundation_kv`，旧 `canvas_projection` 本地投影未迁移 | 仍为接受项（本地非权威投影） |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:125` | **FE713-07** | G26/G27 仍 advisory，canvas 名册 3 文件私有观测未清 | 未关闭 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:126` | **FE713-08** | billing/logicalmodel 有后端 HTTP 但未建前端包；policysettings/audit/channeladmin 暂缓；generation/provider/protocol 无 HTTP 面不建前端包 | 快照 `capabilities/` 已新增 `billing`、`payment`、`affiliate`；`logicalmodel` 等仍缺，需复核 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:150` | §7 残留 | FE713-03 共享画布摘要端点仍缺；FE713-04 注册仍复用 `login`（12-18 批次记录） | 以 §7 时点为准 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:168` | §8 残留 | pr3「游客起草、提交产生账号数据时才弹登录」未接（/create 写操作当前经 unavailable ports 返回 null） | 已被 §9 游客起草门禁补齐（见 `:170-185`），残留转为下一条 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md:185` | §9 残留 | ① profile 加载中误弹框（已由 §10 补）；② generation 后端链路（B-03/B-04）仍未接 | ② 仍开着；同文 `:201` §10 残留“仅剩 generation 后端链路（B-03/B-04）未接” |
| `docs/build/frontend-stack-versions-2026-12-14.md:70` | 体积基线欠账 | `web/size-baseline.json` 停在旧值，`bun run size` 早已红；基线统一刷新留显式裁决批次，禁止为过闸改基线 | 未关闭 |
| `docs/build/frontend-foundation-capability-recon-2026-12-17.md:478-511` | §5 债务台账（旧口径） | 含 FE712（:486-496）与旧编号 FE713-01~05（:502-506，与本条 6.2 的 8 条 FE713 内容不同） | **历史口径**，与 `frontend-decoupling-debt-ledger-2026-12-17.md` 同名条目编号冲突，以解耦台账为现行；同文 `:510-511` 为后端缺口备注（generation/provider/protocol 无 HTTP 面等） |
| `docs/build/frontend-migration-backlog-2026-12-16.md:67-74` | B-01 ~ B-08 | 早期迁移待办：canvas 三端口、eventbus、generation/logicalmodel、task、skills/tools、其余业务域 module、submission、program 回写 | **历史文档**：多数已随 12-16~12-18 施工关闭/变化，仅作溯源，不再作为施工清单 |

### 6.3 支付 / 计费 admin 写面（设计已裁决、实现待落）

| 文档:行号 | 条目 | 剩余内容（摘要） | 快照备注 |
| --- | --- | --- | --- |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:251` | 订单 / 对账批次 CSV 导出 | `payment/api.AdminRead` 只有按日对账 `ExportCSV`，订单/批次筛选导出合同未建 | 待落（write-surface §8.2 已给落点） |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:252` | 手工触发对账 | `Pay.Reconcile` 已有，缺 admin HTTP 触发面与二次确认 | 待落 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:253` | 订单查单 / 关单写面 | payment 无 admin 写合同（`CloseExpiredOrders` 仅维护任务） | 设计已裁（1C），待落；带 D-1/D-2 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:254` | 对账明细第二轮 UI | 后端 `ListReconciliationItems` 已给；admin 前端尚无明细抽屉/页 | 待落（4A 页内抽屉） |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:255` | 兑换码禁用（批次/单码） | billing 无禁用写方法 + 审计 | 待落 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:256` | 兑换码单码明细第二轮 UI | 后端 `ListRedeemCodes` 已给；admin 页仍一行一批次 | 待落 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:257` | usage 订单 admin 列表 / resolve / 退款 / 自动退款开关 | 无 `billing_orders` admin 读轴与 resolve 写合同 | 待落 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:258` | 商品 / 渠道配置 / 支付设置 / 关单动作 | 新项目无多 provider 插件与配置表（已删不迁）；商品目录管理未建合同 | 部分不迁；商品目录管理仍待落 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:259` | payment 新列 / 迁移 `00049` 的 PG 实库验证 | `paid_at`/`credited_at` 时间列筛选仅在 SQLite 覆盖，缺 `BASHART_TEST_PG_DSN` | 未关闭 |
| `docs/design/gen2/payment-admin-wiring-2026-12-18.md:260` | 前端 big.Int 字段精度 | 大额超 `Number.MAX_SAFE_INTEGER` 展示可能丢精度（统一 toFiniteNumber 展示口径） | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:716` | **D-1** | `Gateway.Query` 无真实渠道适配器（assembly fail-closed） | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:717` | **D-2** | 关单不调上游渠道关单（`Gateway.Close` 未建） | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:718` | **D-3** | 现有按日对账导出有写副作用且未审计 actor，本轮保留 | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:719` | **D-4** | 对账结果 kind 词表只在 `checkout/internal`，`api` 未导出 | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:720` | **D-5** | 手工对账无同日 running 互斥/失败态（同日重跑覆盖） | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:721` | **D-6** | admin `payments` 列表无筛选 UI（导出只能全量，受 10000 上限） | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:722` | **D-7** | 查单/关单→入账 paid 跨 billing 账本事务无法原子，靠幂等重试 | 未关闭 |
| `docs/design/gen2/payment-admin-write-surface-2026-12-18.md:723` | **D-8** | 对账自动补发（pr3 `recovered`）不迁，待业务拍板 | 未关闭 |

### 6.4 Agent 合并 / 跨端合同债务

| 文档:行号 | 条目 | 剩余内容（摘要） | 快照备注 |
| --- | --- | --- | --- |
| `docs/superpowers/plans/2026-12-18-r02b-consolidation-ruling.md:100` | **DEBT-R02B-01** | 跨端清单缺单源 manifest/codegen/陈旧检查（仅 `cases.json` 部分向量） | 未关闭；同步登记于 `docs/design/gen2/declaration-ledger.md:39` |
| `docs/superpowers/plans/2026-12-18-r02b-consolidation-ruling.md:101` | **DEBT-R02B-02** | `capability/agentgateway` 缺 `api/`/`facade.go`/`module.go`/`surface/http/`，`operations` 根包嵌 SQL | 未关闭 |
| `docs/superpowers/plans/2026-12-18-r02b-consolidation-ruling.md:102` | **DEBT-R02B-03** | Node 活跃路径仍复用 `agentprotocol/v1` / `BridgeError` / `frames.ts` | 未关闭 |
| `docs/superpowers/plans/2026-12-18-r02b-consolidation-ruling.md:129` | 裁决未实施项 | D9–D12/T1、D13–D16/T2、D17–D19/T3 仍未实施（仅 T0 + 方案 A 已做） |
| `docs/superpowers/plans/2026-12-17-parallel-delivery-ledger.md:172-173` | B07/B08/B09 已知边界 | B07/B08 计划交接仅 expiry 接管（无 seal API）、无 in-flight 端点时 cleanup 保守保留；B09 Snapshot 无 system_prompt、skills 默认空、工具 description 不进快照、去重缓存仅内存 | 已知边界，未关闭 |
| `docs/superpowers/plans/2026-12-17-parallel-delivery-ledger.md:176` | 仍待 | B11 跨库迁移/回退演练、B12 新边界 V2、B13 退役旧 Go Agent 实现与守卫同步、B14 V3 与硬门/F1；D09 未裁定项 | 未完成 |
| `docs/design/gen2/declaration-ledger.md:34` | **D-CANVAS-09** | 前端 `KnownNodeType`/`KNOWN_TYPES` 仍手写，未从生成物派生 | 未关闭 |
| `docs/design/gen2/declaration-ledger.md:38` | **DEBT-EVENTBUS-01** | 阶段 1 仅进程内唤醒总线（无 OwnerScope/Sequence/Cursor/持久化/contracttest/跨实例 Redis fanout），多实例前补齐 | 未关闭 |
| `docs/design/gen2/declaration-ledger.md:39` | **DEBT-R02B-01** | 同上，R02b 跨端清单 | 同源条目 |

### 6.5 画布（canvas）相关债务

| 文档:行号 | 条目 | 剩余内容（摘要） | 快照备注 |
| --- | --- | --- | --- |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:50` | **W-01** | Store/Authorizer/ChangeSink 无实现、无 assembly/cmd/server | 12-16 后已落 `modules/canvas/store`、`assembly/`；`api/deps.go:101-106` 已注入五端口，原文状态已过期（按最新代码为准） |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:51` | **W-02** | 缺 `ModelCatalog` 端口（提交前能力校验） | 快照 `api/deps.go` 仍无 ModelCatalog，未关闭（对应 03 域） |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:52` | **W-03** | 缺 `AssetResolver` 端口（槽位/@ 资产解析） | 快照 `api/deps.go` 仍无，未关闭（对应 01/02 域） |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:53` | **W-04** | 缺 `ChangeSource`，订阅无实现 | 快照 `api/deps.go:96-98` 已声明并注入 ChangeSource，原文已过期 |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:54` | **W-05** | 缺 `submission` 子包 | 已落 `modules/canvas/submission`（12-17 施工），原文已过期 |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:55` | **W-06** | `Surface=program` 回写缺调用方；`outputs[]` 形状未裁决 | 未关闭（R1 形状与 task 回写） |
| `docs/build/canvas-external-capability-wiring-debt-2026-12-15.md:56` | **W-07** | 槽位 `asset` 源归属写期校验缺 assets 归属端口；2026-12-17 裁决 fail-closed | 未关闭；`api/deps.go` 仍无资产归属端口 |
| `docs/build/canvas-node-types-batch-2026-12-15.md:436` | **D-CANVAS-01** | frame/submap 折叠未实现 | 未关闭（软门禁） |
| `docs/build/canvas-node-types-batch-2026-12-15.md:437` | **D-CANVAS-02** | 媒体预览/播放未接（G-05） | 未关闭（对应 assets 签发 URL + 播放器） |
| `docs/build/canvas-node-types-batch-2026-12-15.md:438` | D-CANVAS-03 | markdown 渲染 | **已关闭 2026-12-15**（仅留档，不重复计入） |
| `docs/build/canvas-node-types-batch-2026-12-15.md:439-443` | **D-CANVAS-04 ~ 08** | 视频承载面底色、绘图编辑器（仅自研 SVG）、移入背板入口、`outputs[]` 元素 schema 未定、convert 未声明（不做，空态兜底） | 未关闭（D-08 为裁决不做，仅记空态边界） |
| `docs/build/canvas-node-types-batch-2026-12-15.md:444` | **D-CANVAS-09** | `KnownNodeType` 手写未从生成物派生 | 与 declaration-ledger:33 同源 |
| `docs/build/canvas-node-types-batch-2026-12-15.md:445` | **D-CANVAS-10** | Markdown 受限子集不含表格/任务框/内联 HTML，代码块无高亮 | 未关闭（出现真实用例再扩） |
| `docs/build/canvas-node-chrome-parity-2026-12-15.md:148-152` | **D-B01 ~ D-B05** | 生成提交链路未接（footer 生成/重试/下载/素材/抠图等 disabled）、模型/比例/尺寸候选未接 logicalmodel、references 仅空态骨架、toolbar 工具表常量、面板头部动作/标题编辑/放大编辑/draw 槽位未做 | 未关闭（D-B01 属硬约束“未接前不可点”） |
| `docs/build/canvas-node-chrome-parity-2026-12-15.md:158-164` | **DEBT-C-01 ~ 07** | 空白投递/沿连线新建菜单、派生边策略校验（C-02）、无空间索引/视口 retain/渲染上限（C-03）、tilt/高光/comet 动效（C-04）、协作 presence（C-05，不排期）、连线标签避让（C-06）、松手只写本地视觉投影不落库（C-07，硬门禁） | **C-07 已随 2026-12-17 视觉边删除裁决失效；C-02 由约束模块承接**；其余以原文与新裁决为准 |
| `docs/build/canvas-node-chrome-parity-2026-12-15.md:170-171` | **D-DS-01 / D-DS-02** | 非选中节点标题透明度 `0.78` 无 token（暂 `opacity-75`）；工具条 44px 无 token（暂复用 32px dock 档） | 未关闭（软门禁） |

### 6.6 其余批次边界（非台账 ID，但原文明确“未做/已知边界”）

| 文档:行号 | 条目 | 剩余内容（摘要） |
| --- | --- | --- |
| `docs/superpowers/plans/2026-12-16-s2-batch2b-plan.md:105` | P1-3 | 5 分钟 task-scoped worker claim grant（nonce）仍按交接延后；当前以 control binding + epoch + lease 做 fence |
| `docs/superpowers/plans/2026-12-16-s2-batch2b-plan.md:106` | 审计事务边界 | workbench 管理写审计走既有 `AuditSink.Record → audit.Recorder.Append`，未与目录写同事务（仅接线中 tx 业务用 `AppendTx`） |
| `docs/superpowers/plans/2026-12-16-s2-batch2b-plan.md:107` | 并发调度 | `task.max_concurrency` 仅作领取前 fail-closed 校验；单进程 worker 顺序执行一个任务，未实现多 worker 并发调度 |
| `docs/superpowers/plans/2026-12-16-w5-s2-contract-regression.md:52` | W5 已知未做 | P1-3 worker claim grant；S2 接入 adapter（big.Int→数字、task store tx 写、target owner/epoch resolver、wrote/fingerprint replay 判法、PutBytes 结果登记替换 objects.Put）；storage grant、T2.6 仍在 |

### 6.7 本轮侦察报告自身登记的未决/债务

- 十份报告各自的“优先级与复用判断/缺口明细”节即本轮新增缺口明细，不重复搬运；索引与待裁决见 `docs/build/recon/2026-12-19-admin-settings-gap/L0-索引.md:171-175`（建议批次）与 `docs/build/recon/2026-12-19-admin-settings-gap/L0-索引.md:177-187`（待裁决汇总）；storage 域存量债务摘录见 `docs/build/recon/2026-12-19-admin-settings-gap/L0-索引.md:33`。
- 报告内的旧仓表名/列名、部分端点参数为静态代码推断（旧仓 GORM 模型/迁移），已在各报告标注“待旧库复核”。

---

## 7. 本轮落档文件

- `docs/build/2026-12-19-admin-settings-gap-landing.md`（本文件：总览 + 存量债务索引）
- `docs/build/recon/2026-12-19-admin-settings-gap/L0-索引.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/01-storage-oss.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/02-ark-assets.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/03-channels-models.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/04-billing-payment.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/05-identity-access.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/06-mail.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/07-site-appearance-announcements.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/08-policy-runtime-ops.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/09-skills-tools-extensions.md`
- `docs/build/recon/2026-12-19-admin-settings-gap/10-analytics-logs-feedback.md`

---

## 8. 开发落地（2026-12-19，集成于 `feat/canvas-greenfield-capability-wiring`）

8 个并行 lane 已合并进主分支，集成收口报告（每 lane 状态/合并提交/改动摘要/测试证据/遗留债务/共享文件冲突处理/未做项）见：

- `docs/build/impl/2026-12-19-admin-settings-gap/README.md`
- 各 lane 原始报告与共同简报同目录：`policy-runtime.md`、`mail.md`、`storage.md`、`channels-models.md`、`logs-feedback.md`、`identity-access.md`、`payment-billing.md`、`appearance-announcements.md`、`_common-brief.md`

**本轮已收口（P0/P1 范围内）**：policy-runtime 五复合键目录/校验/公开 `/features`；mail SMTP 配置读写/测试信/日志读轴；storage 自检/资源预览/双源校验与资源面板；channels-models 渠道聚合/健康/启停/排序/上游拉取导入与模型投影；logs-feedback 调用日志写链路落库与管理读面/统计/CSV；identity-access 访问键/用户目录分组/审计筛选与登录事件/account 写面；payment-billing 兑换码禁用/订单读/批量核对/三条 CSV/affiliate 读面/钱包抽屉；appearance-announcements 站点外观/欢迎开关/公告横幅管理与公开读轴。

**验收证据（集成后实跑）**：`go build ./...` 0 错；`go run ./scripts/arch --quiet` 0 findings；域级窄测与 `assembly/...`、`migrations/...` 全部 `ok`；前端 `i18n:check`（2504 keys × 2 locales）、`typecheck`、`lint`、窄测 190 pass / 0 fail、`build` 通过。明细见集成报告 §2。

**仍开债务（未关闭）**：

- **PG 实库未验证**：本机 `BASHART_TEST_PG_DSN` 未设置，所有 SQL/store/迁移仅 SQLite 实库覆盖；`pg_live` 用例可编译未跑，需在带 PG DSN 环境回归。
- 各 lane 域级细项债务见集成报告 §3 与对应 lane 报告（存储 S-01~S-08、mail D1~D8、channels D1~D6、logs DEBT-FB/DIAG/ANALYTICS/RECOVERY/MEDIA/FILTER/PG、identity D-IA-01/03~10、payment 4.1~4.5、appearance D1~D7）。
- 范围排除/后置：agent/skill 与提示词/记忆、ARK 私域素材、灵感上新、analytics 大看板/diagnostics/feedback/失败恢复、providercatalog 向导/模拟/报价、运维面（system-update/performance/RunningHub）、用户自带 OSS 与容量账本、兑换码批次新建与商品目录管理、分组编辑器与详情跨域子页签、公告素材选择器与分段样式。

**基线既有失败（非本轮引入，归属对应 owner）**：`cmd/export-agent-tool-schema` 生成物 stale、`modules/canvas/node` 声明生成物过期；`assembly/pg_live_notify_retry_test.go` 的 `pg_live` 编译缺口（payment/assembly）。