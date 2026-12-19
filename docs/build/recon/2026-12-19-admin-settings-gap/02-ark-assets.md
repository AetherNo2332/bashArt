# 02 ARK 私域素材（ark-portrait / private assets）缺口侦察

> 范围：旧仓 `F:\Trae projects\open-ai-canvas` 只读静态侦察；当前仓 `F:\Trae projects\bashArt-greenfield`。
> 口径：结论须有代码证据；`已实现` 以代码 + 路由/测试为准，宣传文档不算；不确定处标注 `不确定/待确认`。
> 排除：drama / ecommerce / workbench 消费业务包及电商后台配置页不纳入缺口结论。
> 侦察日期：2026-12-19。

---

## 1. 旧页面功能与行为清单（前端证据）

### 1.1 管理后台容器：方舟素材库设置页

`web/src/pages/admin/settings/ark-private-assets-settings-page.tsx`

- 三 Tab 容器：`groups`（素材组）/ `reviews`（上传审核）/ `settings`（配置），Tab 状态由 URL query `tab` 同步（L17-20、L79-83、L87-95）。
- 配置表单常驻挂载：切到其他视图保留草稿（L99-104、L101 注释）。
- 表单字段全集（L22-40）：`enabled`（可信素材自动导入）、`realEnabled` / `virtualEnabled`（真人/虚拟开放）、`realGroupLimit` / `virtualGroupLimit`、`billingEnabled`、`realGroupPrice` / `virtualGroupPrice`、`realReviewRequired` / `virtualReviewRequired`、`realAuthorizationDays`、`site`（volcengine / byteplus）、`callbackBaseUrl`、`region`、`projectName`、`accessKeyId`、`accessKeySecret`。
- 草稿未保存离开确认：路由 blocker + `beforeunload` 双保险（L173-182）；弹确认框放弃/继续（L184-210）。
- 草稿操作：撤销未保存调整（L212-219）、放弃调整并重新读取（L221-234）、保存（L236-259）、提交前字段校验（L261-279）。
- 加载/失败骨架：读取中 skeleton（L281-292）；读取失败空态 + 重新读取（L294-311）。
- 服务端回包一致性校验：保存后逐字段比对 + Secret 存在性比对（L239-247、L627-630）。
- 前置条件门控：凭据齐备（region/project/AK/SK）才允许开启开放/同步开关（L315-319、L357-363、L617-620）。
- 校验规则：回调地址须 `http(s)://` 站点根（L602）；组上限 1–200（L603）；授权有效期 1–3650 天（L604）；开启时 Region / ProjectName / AK / SK 必填（L606-609）。
- 分区卡片：1. 方舟项目与 IAM 凭据（L367-393）；2. 可信素材同步开关（L395-418）；3. 开放用户素材组（真人/虚拟开关、回调基址、组上限、授权天数、真人/虚拟审核开关，L420-485）；4. 素材组收费（收费开关 + 真人/虚拟单价，L486-517）。
- 站点元数据：volcengine / byteplus 两套控制面域名与推理 Base URL 占位（L64-77）。

### 1.2 管理端素材组列表

`web/src/pages/admin/settings/ark-assets/ark-admin-groups-tab.tsx`

- 筛选：类型 `real/virtual/ip`（L26、L50-53）、归属 `user/platform`（L27、L214-226）、授权状态 `valid/expiring/expired`（L28、L227-239）、关键词搜索（L29、L195-209）、分页（L30-31、L272-285）。
- 统计卡片：真人 / 虚拟 / 版权 IP 组数、待审核上传数（L163-182）；类型卡片即类型筛选开关（L303-317）。
- 进行中平台真人认证会话 Callout：按会话列出，可恢复到新建弹窗（L185-195）。
- 表格列：素材组（名 + 方舟组 ID + 不可用徽章）、类型（kind + source）、归属（平台组 / 所属用户 + 授权摘要）、素材（已通过 / 待审 / 审核中计数）、授权期限、创建时间、操作（查看 / 删除）（L58-147）。
- 删除组二次确认：说明方舟侧组与素材同删、已认证图片取消认证、费用不退（L128-142）。
- 查看打开详情抽屉（L126、L287）；新建打开创建弹窗（L250-252、L288-297）。

### 1.3 管理端上传审核列表

`web/src/pages/admin/settings/ark-assets/ark-admin-reviews-tab.tsx`

- 状态切换：`pending_review` / `rejected`（L20、L132-144）。
- 列表列：缩略图 + 素材名 + 尺寸、所属组、上传者、上传时间、驳回原因（已驳回时）、操作（通过 / 驳回）（L89-126）。
- 单条通过 / 驳回（L59-87）；批量通过 / 批量驳回（L151-161）；驳回原因输入 ≤200 字（L188-201）。
- 结果分类提示：成功逐条 toast，失败逐条弹窗列原因（L39-57）。
- 分页（L173-186）。

### 1.4 管理端新建平台素材组弹窗

`web/src/pages/admin/settings/ark-assets/ark-admin-create-modal.tsx`

- 三种创建方式：`create`（在方舟新建）/ `register`（登记控制台已有组）/ `liveness`（真人 H5 认证）（L14、L111-120）。
- 类型：`virtual` / `ip` / `real`（L177-185）。
- 表单：组名（必填 ≤40 字）、说明（≤200 字）；登记已有组填 `group-` 开头方舟组 ID（L191-209）。
- 授权使用：全部用户开关；否则远程搜索多选授权用户（L211-219）。
- 真人 H5 会话流程：发起会话（L87-96）；会话状态 3s 轮询（L46-51）；扫码链接 / 复制 / 本机打开（L154-172）；取消认证（L104-109、L134-136）；手动"我已完成认证"查询（L138-140）；成功建组 / 失败提示（L59-74）。

### 1.5 管理端素材组详情抽屉

`web/src/pages/admin/settings/ark-assets/ark-admin-group-drawer.tsx`

- 事实区：kind / scope / source 徽章、授权期限徽章、方舟组 ID（可复制）、创建管理员 / 所属用户、创建时间、真人认证时间（L147-178）。
- 基本信息编辑：名称、说明；真人组可编辑授权到期日（L180-197）。
- 授权使用编辑：全部用户开关 + 指定用户远程搜索多选（L199-209）。
- 组内素材网格：缩略图、状态徽章、上传者、方舟素材 ID（可复制）、错误信息；平台组可上传图片（免审核，JPEG/PNG/WebP，30MB 内，边长 300–6000）；删除单个素材（L211-255）。
- 删除整组二次确认（L80-100）；删除单个素材二次确认（L102-119）。

### 1.6 管理端共用组件与工具

- `ark-grant-users-field.tsx`：授权用户远程搜索多选；已选用户不在搜索结果时保留名称（L9-35）。
- `ark-admin-shared.tsx`：kind/source/状态标签（L6-16）；真人授权期限徽章（L31-36）；用户标签（L38-42）；授权摘要（L44-49）。

### 1.7 用户侧：设置页方舟素材库概览

`web/src/pages/settings/ark-assets-pane.tsx`

- 类型 Tab：真人 / 虚拟 / 版权 IP（L26-30、L146-160）。
- 归属筛选：自建 / 已授权（L178-194）；关键词搜索（L195-202）；真人组授权状态筛选（L203-210）。
- 摘要徽章：用量上限、单价、是否需审核、待审数、审核中数（L162-174）。
- 进行中真人认证会话列表（L218-236）。
- 组列表项：名称、已通过数、授权期限、平台组标记（L238-255、L299-317）。
- 主区按状态切换：真人作曲家 / 虚拟作曲家 / 组详情 / 空态（L258-279）。
- 审核中素材 6s 轮询刷新（L46-48）；素材库认证态对账（L50，`use-ark-library-reconcile`）。

用户侧作曲家与详情：`web/src/pages/settings/ark-group-create.tsx`（真人 / 虚拟作曲家）、`web/src/pages/settings/ark-group-detail.tsx`（组详情 + 组内素材 + 入素材库 / 复制 / 取消认证）。

### 1.8 素材库认证入口与 H5 结果页

- `web/src/pages/assets/ark-certify-modal.tsx`：从素材库图片提交方舟认证；选真人 / 虚拟、选已有组或新建虚拟组（L19-41）。
- `web/src/pages/ark-portrait-result.tsx`：H5 认证回调结果页；无登录态按 `status` 展示文案，按 `scope`（user / platform）回跳对应入口（L24-40）。
- `web/src/components/canvas/ark-portrait-texture-popover.tsx`：画布图片节点"上传到方舟素材库"入口（消费侧，仅登记）。

### 1.9 用户侧 API 客户端与工具

- `web/src/services/api/ark-portraits.ts`：全部 DTO 形状（L1-91）；概览、会话、组、素材、审核、管理端组/会话调用（L95-179+）。
- `web/src/lib/ark-assets.ts`：端侧谓词 / 价格 / 限额 / 授权状态 / 进度映射等纯函数。
- `web/src/hooks/use-ark-library-reconcile.ts`：已认证素材与素材库记录对账。
- `web/src/services/ark-asset-upload.ts`：图片上传前校验（尺寸 / 大小 / 类型）与批量上传编排。

---

## 2. 旧后端 HTTP 端点 / 服务 / 表

### 2.1 路由注册位置

- 总注册：`backend/internal/handler/api.go:66` — `RegisterArkPortraitRoutes(api, svc)`。
- 路由分组装配：`backend/internal/handler/ark_portraits.go:12-22`（用户面 `registerArkPortraitSessionRoutes / GroupRoutes / AssetRoutes`；管理面 `registerAdminArkPortraitRoutes` 挂组 / 素材会话 / 审核三组）。
- 管理面路由在素材路由文件尾部挂载：`backend/internal/handler/ark_portrait_asset_routes.go:83`。
- 管理端配置端点：`backend/internal/handler/admin_setting_routes.go:70`（GET）、`:83`（PATCH）。

### 2.2 用户面端点（已在 handler 注册）

| 方法 | 路径 | handler 证据 | service 方法（`backend/internal/app/`） |
| --- | --- | --- | --- |
| GET | `/ark-portraits` | `ark_portrait_session_routes.go:10` | `GetArkPortraitOverview`（`ark_portraits.go`） |
| POST | `/ark-portraits/sessions` | `ark_portrait_session_routes.go:23` | `CreateArkPortraitSession`（`ark_portrait_sessions.go:18`） |
| GET | `/ark-portraits/sessions/:id` | `ark_portrait_session_routes.go:46` | `GetArkPortraitSession` |
| POST | `/ark-portraits/sessions/:id/check` | `ark_portrait_session_routes.go:59` | `CheckArkPortraitSession` |
| POST | `/ark-portraits/sessions/:id/cancel` | `ark_portrait_session_routes.go:75` | `CancelArkPortraitSession` |
| GET | `/ark-portraits/callback/:state` | `ark_portrait_session_routes.go:89` | `HandleArkPortraitCallback`（`ark_portrait_sessions.go:104`） |
| POST | `/ark-portraits/groups` | `ark_portrait_group_routes.go:9` | `CreateArkVirtualGroup`（`ark_portrait_groups.go`） |
| PATCH | `/ark-portraits/groups/:id` | `ark_portrait_group_routes.go:37` | `UpdateArkGroup` |
| DELETE | `/ark-portraits/groups/:id` | `ark_portrait_group_routes.go:54` | `DeleteArkGroup` |
| POST | `/ark-portraits/groups/:id/assets` | `ark_portrait_asset_routes.go:9` | `CreateArkPortraitAsset` |
| POST | `/ark-portraits/assets/:id/refresh` | `ark_portrait_asset_routes.go:29` | `RefreshArkPortraitAsset` |
| DELETE | `/ark-portraits/assets/:id` | `ark_portrait_asset_routes.go:45` | `DeleteArkPortraitAsset` |
| POST | `/ark-portraits/assets/:id/library` | `ark_portrait_asset_routes.go:57` | `AddArkPortraitAssetToLibrary` |
| GET | `/ark-portraits/assets/:id/file` | `ark_portrait_asset_routes.go:70` | `PrepareArkPortraitAssetDelivery` |
| POST | `/resources/:id/ark-private-asset` | `user_data.go:208` | `SyncResourceToArkPrivateAsset`（`provider_ark_private_assets.go:145`） |

> 待确认：旧路由清单文档（`docs/build/recon/2026-12-15-feature-map/01-api-route-inventory.md:141-148`）另列 `GET /admin/ark-portraits/groups/:id/assets`、`GET /admin/ark-portraits/assets/:id`、`GET /admin/ark-portraits/sessions`；在当前 handler `*.go` 中未检索到对应注册（仅 openapi.yaml 描述），是否实际可用需核对运行实例。

### 2.3 管理面端点（已在 handler 注册）

| 方法 | 路径 | handler 证据 | service 方法 |
| --- | --- | --- | --- |
| GET | `/admin/ark-portraits/groups` | `admin_ark_portrait_group_routes.go:9` | `AdminArkGroups`（`ark_portrait_admin.go`） |
| POST | `/admin/ark-portraits/groups` | `admin_ark_portrait_group_routes.go:29` | `AdminCreateArkGroup` |
| GET | `/admin/ark-portraits/groups/:id` | `admin_ark_portrait_group_routes.go:46` | `AdminArkGroup` |
| PATCH | `/admin/ark-portraits/groups/:id` | `admin_ark_portrait_group_routes.go:59` | `AdminUpdateArkGroup` |
| DELETE | `/admin/ark-portraits/groups/:id` | `admin_ark_portrait_group_routes.go:76` | `AdminDeleteArkGroup` |
| POST | `/admin/ark-portraits/groups/:id/assets` | `admin_ark_portrait_asset_session_routes.go:9` | `AdminCreateArkPortraitAsset` |
| DELETE | `/admin/ark-portraits/assets/:id` | `admin_ark_portrait_asset_session_routes.go:29` | `AdminDeleteArkPortraitAsset` |
| POST | `/admin/ark-portraits/sessions` | `admin_ark_portrait_asset_session_routes.go:41` | `AdminCreateArkPortraitSession` |
| GET | `/admin/ark-portraits/reviews` | `admin_ark_portrait_review_routes.go:9` | `AdminArkReviewQueue`（`ark_portrait_admin_review.go:12`） |
| POST | `/admin/ark-portraits/reviews/approve` | `admin_ark_portrait_review_routes.go:27` | `AdminApproveArkAssets`（`:53`） |
| POST | `/admin/ark-portraits/reviews/reject` | `admin_ark_portrait_review_routes.go:49` | `AdminRejectArkAssets`（`:121`） |
| GET | `/admin/settings/ark-private-assets` | `admin_setting_routes.go:70` | `AdminArkPrivateAssetSetting`（`settings_ark_assets.go:133`） |
| PATCH | `/admin/settings/ark-private-assets` | `admin_setting_routes.go:83` | `UpdateArkPrivateAssetSetting`（`:145`） |

### 2.4 服务层文件与职责（`backend/internal/app/`）

| 文件 | 职责 |
| --- | --- |
| `ark_portraits.go` | 概览聚合、视图装配、引用校验入口（`validateArkPortraitReferences`，L433）、常量与状态枚举（L32-55） |
| `ark_portrait_sessions.go` | 活体会话创建 / 回调 / 查询 / 取消 / 过期 / 完成；计费冻结、扣减、退款衔接（L18-101 起） |
| `ark_portrait_groups.go` | 虚拟组创建、组更新 / 删除、组内素材创建 / 刷新 / 删除、入素材库、平台素材复制、取消认证 |
| `ark_portrait_admin.go` | 管理端组查询 / 创建 / 更新 / 删除、管理端素材创建 / 删除、管理端会话发起 |
| `ark_portrait_admin_review.go` | 审核队列、批量通过、批量驳回（L12 / L53 / L121） |
| `ark_portrait_library.go` | 认证入素材库、素材库对账、取消认证、平台素材复制成本人资源（L65-234） |
| `ark_portrait_worker.go` | 过期会话 / 审核中素材后台扫描维护 |
| `settings_ark_assets.go` | 方舟配置读 / 写；凭据齐备性、组限额、组单价、是否需审核等纯规则（L15、L90-131、L133-169） |
| `provider_ark_private_assets.go` | 上游方舟控制面适配；可信参考素材生成前自动同步（L49-101、L143-145） |

### 2.5 表与模型

模型定义：`backend/internal/model/models_platform.go`

- `ArkPortraitSession`（L47-66）：会话（user / scope / state / 站点 / 区域 / 项目 / 加密 BytedToken / 状态 / 结果码 / 组 ID / 错误 / 计费订单 ID / 过期时间）。
- `ArkPortraitGroup`（L71-89）：素材组（owner / kind `real|virtual|ip` / scope `user|platform` / 名 / 说明 / 站点 / 区域 / 项目 / 方舟组 ID / source / 全部授权标记 / 授权时间 / 到期时间 / 计费订单 ID）。
- `ArkPortraitAsset`（L93-108）：组内素材（owner / 组 ID / 资源 ID / 方舟素材 ID / 类型 / 名 / 状态 / 错误 / 素材库素材 ID / 审核人 / 审核时间）。
- `ArkPortraitGroupGrant`（L114-120）：平台组单个用户授权记录（组 ID / 用户 ID / 创建人）。
- 计费场景常量 `BillingSceneArkAssetGroup = "ark_asset_group"`（L111）。

仓储：`backend/internal/repository/ark_portrait.go`（组 / 授权 / 素材 / 审核队列 / 计数 / 访问行等 31 个方法，L12-410）。

- 表名推断（GORM 默认复数化）：`ark_portrait_sessions`、`ark_portrait_groups`、`ark_portrait_assets`、`ark_portrait_group_grants`。
- 注意：旧仓 `backend/` 下**无 SQL migrations 目录**，schema 由 GORM AutoMigrate 维护；上述表名为按模型命名规则的推断，**待确认**（需对实际库表结构核对）。

### 2.6 配置 KV

- 配置键：`ark_private_assets`（`settings_ark_assets.go:15`），存于 `system_settings`。
- 配置值：站点、Region、ProjectName、AccessKeyID、AccessKeySecret、默认组 ID、真人 / 虚拟开放开关、组上限、收费开关与单价、审核要求、授权天数、自动同步开关（`settings_ark_assets.go:90-95` 及请求 / 响应映射）。
- 凭据 / 边界（站点 / 区域 / 项目 / AK）变更时默认组 ID 清空并懒重建（L157-163）。
- 管理面写审计：`ark_private_assets.update`（L171）。

### 2.7 上游 SDK 依赖

- 旧仓 `backend/go.mod:17`：`github.com/volcengine/volc-sdk-golang v1.0.253`。
- 上游调用封装：`provider_ark_private_assets.go`（`callArkPrivateAssetAPI`；`CreateVisualValidateSession`、`CreateAsset`、状态查询等）。

---

## 3. 当前实现状态逐项对照

> 当前仓证据：`backend/capability/`、`backend/modules/`、`backend/foundation/`、`backend/assembly/`、`backend/migrations/`、`web/src/features/`、`web/src/capabilities/`、`web/src/app/adapters/` 全量 grep。
> 全局结论：当前仓后端**未检索到任何 ark / portrait / liveness 私域素材特性代码**（仅测试 fixture 与无关命名命中）；前端仅有注册表 / 壳 / 桩端口占位。

| # | 旧仓功能项 | 当前仓状态 | 当前仓证据 |
| --- | --- | --- | --- |
| 1 | 方舟账号配置（凭据 / 站点 / 区域 / 项目 / 回调基址 / 开放开关 / 组限额 / 授权天数 / 审核开关 / 收费开关与单价 / 自动同步） | **缺失** | 后端无 ark 配置读模型；`policysettings/api/contract.go:19-30` 仅通用 KV 三操作，无 ark 键定义。前端 `features/admin/model/configs/registry.ts:605-616` 有 `ark-private-assets` 条目，但字段为桩（`ARK_FIELDS` L119-124）、保存禁用（L615）。 |
| 2 | 素材组管理（真人 / 虚拟 / IP；自建 / 平台；授权用户；授权期限；组内素材计数；CRUD） | **缺失** | `capability/assets/api/contract.go`、`api/deps.go:157-175` 仅有资源 / 版本 / 表示 / 目录聚合，无 group / grant / 授权期限概念；无对应 store 方法与 HTTP 路由。 |
| 3 | 真人 H5 认证会话（发起 / 回调 / 查询 / 取消 / 过期 / 完成 / 计费冻结扣减退款） | **缺失** | 后端无会话聚合、无回调状态机、无上游 `CreateVisualValidateSession` 适配；grep `ark_portrait` / `liveness` 0 命中业务代码。 |
| 4 | 素材提交与审核队列（`pending_review` / approve / reject / processing / active / failed；认证入素材库；平台素材复制；取消认证） | **缺失** | assets 能力包无 review 状态轴、无审批端口；无对应表与路由。 |
| 5 | 方舟控制面上游适配（会话创建、素材创建、状态查询、站点 / 区域 / 项目 / AK/SK 封装） | **缺失** | `capability/provider/` 仅生成协议适配（image / video / audio / text / transport 子包），无私域素材管理 API 适配；无上游客户端端口。 |
| 6 | 生成期素材引用校验（他人组 / 未授权平台组 / 过期真人组拒绝）与可信参考素材自动同步 | **缺失** | 后端无引用校验端口；generation / task 链路未接 ark 素材校验与预同步。 |
| 7 | 素材组计费（建组冻结 / 扣减 / 退款；billing scene `ark_asset_group`） | **缺失** | 当前仓 `ark_asset_group` / `ArkAssetGroup` grep 0 命中；billing 能力包未登记该计费场景。 |
| 8 | 素材库手工填写方舟素材 ID（`asset-` 前缀校验） | **半实现** | `features/assets/model/types.ts:44,128` 保留 `arkAssetId`；`model/format.ts:6` `validateArkAssetId`；`ui/asset-form-modal.tsx:32-122` 表单字段与校验。仅前端字段，无后端提交 / 认证链路。 |
| 9 | 用户侧方舟素材库设置页（概览 / 组 / 会话 / 素材库认证 / 复制 / 取消认证） | **半实现（壳）** | section 已注册：`features/account/model/settings-sections.ts:19,36,44`；开关 `arkAssetsEnabled` 默认 false：`model/types.ts:15,22`。面板为空态壳：`ui/panes/ark-assets-pane.tsx:12-31`；无 account ark api 端口。 |
| 10 | 管理侧方舟后台页（三 Tab + 创建弹窗 + 详情抽屉 + 审核列表 + 授权用户选择） | **半实现（注册表占位）** | `registry.ts:605-616` 条目存在；无对应 UI 组件；`features/admin/model/ports.ts:44-102` `AdminPorts` 无任何 ark 方法。 |
| 11 | H5 回调结果页路由 `/ark-portrait/result` | **缺失** | `web/src/app/routes/` 无 ark 路由；router 未登记该结果页。 |
| 12 | 上游 SDK 依赖（volcengine Go SDK） | **缺失（待确认）** | 当前仓 `backend/go.mod` 无 volcengine / byteplus 依赖（grep 0 命中）；是否在后续批次引入待确认。 |
| 13 | 素材字节 / 文件存储、URL 签发、删除仲裁、目录版本、配额 | **已实现（可复用，非 ark 特有）** | `capability/assets/`：`api/contract.go`（ResourceManager / QuotaChecker / AssetCatalog / 管理端口）、`api/deps.go:20-61`（Objects / KV / Reservations / Store）、`surface/http/handler.go:45-64`（Maintenance / ReadTokens / AdminResources）；装配挂载 `/assets/`、`/assets/admin/`（`assembly/slice1.go:271-272`）。 |
| 14 | 通用配置 KV 读写（乐观 revision、审计） | **已实现（可复用）** | `capability/policysettings/`：`api/contract.go:19-55`；管理面设置 HTTP 已装配（`assembly/slice1.go:330-332`）。 |
| 15 | 钱包 / 订单 / 预留 / 结算 / 退款计费基座 | **已实现（可复用）** | `capability/billing/` 能力包；旧仓建组计费场景需在其上新增，而非自建账本。 |

---

## 4. 缺口明细：Go 缺失包与子包（gen2 架构建议路径）

### 4.1 归属判断

旧域包含两组性质不同的不变量：

1. **平台私域素材聚合关系**：素材组、授权用户、授权期限、组内素材、审核队列、活体会话；
2. **上游供应商适配**：方舟控制面 OpenAPI 会话创建 / 素材创建 / 状态查询。

与现有 `capability/assets` 的边界：assets 负责资源字节、文件存储、URL 签发、目录版本、删除仲裁与配额；**素材组 / 授权 / 审核 / 会话不属于通用资产存储规则**，不应塞进 assets 的 catalog / access 子包。

**推荐归属：新建 capability `capability/arkasset/`**（对外命名可再议；旧名 `arkportrait` 仅为历史内部名）。理由：不变量自成一体，与通用 assets 目录 / 配额解耦；计费走 billing 端口，配置走 policysettings 端口，生成侧只经 `api/` 引用校验。

> 备选（待架构裁决）：若判断私域素材是通用资产存储的一层视图，可落 `capability/assets/privateasset/` 子包，复用 assets 既有 Store / Objects / RefChecker / 删除仲裁；此时 ark 相关 DTO 进 `capability/assets/api/`。

### 4.2 建议包结构（新 capability 方案）

```
backend/capability/arkasset/
├── api/
│   ├── contract.go      # Group / Asset / Session / Grant / Review / Config / Overview DTO；错误分类；方法集
│   ├── deps.go          # Store / Upstream / Billing / Settings / Audit / Clock / IDGen / KV 端口
│   └── errors.go
├── group/               # 素材组不变量：创建 / 更新 / 删除 / 授权 / 期限 / 计数
├── session/             # 活体会话不变量：发起 / 回调 / 查询 / 取消 / 过期 / 完成 / 计费衔接
├── asset/               # 素材与审核队列：提交 / 审批 / 驳回 / 状态回写 / 入素材库 / 复制 / 解绑
├── upstream/
│   └── internal/        # 方舟控制面客户端（中立 Fetch 端口注入；OpenAPI 封装）
├── store/               # SQL 适配器（arkasset 自有表；tx.DB 固定模板）
├── surface/http/        # 用户面 + 管理面 HTTP 投影
├── module.go            # New(deps Deps) (T, error)
└── facade.go
```

纪律对齐：跨域只引对方 `api/`；子包声明窄端口；`internal/` 禁 `net/http` 与 `database/sql`；store 独占 SQL；每子包配 `*_test.go`（依据 `backend/ARCHITECTURE.md:46-51` G1–G5）。

### 4.3 缺失合同与端口（`api/contract.go` + `api/deps.go`）

建议方法集（按旧服务行为归并）：

- 概览：`Overview(ctx, userID)` → 配置摘要 + 用量 + 组列表 + 进行中会话。
- 组：`CreateGroup` / `UpdateGroup` / `DeleteGroup` / `GrantUsers`（全部授权 / 指定用户）/ `GroupDetail`。
- 会话：`CreateSession`（user / platform）/ `SessionCallback` / `SessionStatus` / `CancelSession` / `ExpireSessions`（后台扫描）。
- 素材：`SubmitAsset` / `ReviewApprove` / `ReviewReject` / `RefreshAsset` / `DeleteAsset` / `AddToLibrary` / `CopyPlatformAsset` / `UncertifyAsset` / `AssetFileDelivery`。
- 配置：`ReadAdminConfig` / `UpdateAdminConfig`（revision 乐观并发）。
- 生成校验：`ValidateReferences(ctx, userID, refs)` → 拒绝未授权 / 过期 / 他人组素材。

端口（`deps.go`）：

- `Store`：组 / 会话 / 素材 / 授权行读写、计数、审核队列、访问行。
- `Upstream`：方舟控制面会话创建、素材创建、状态查询（站点 / 区域 / 项目 / AK/SK 由配置注入）。
- `Billing`：预留冻结 / 结算扣减 / 退款（接 billing 能力包端口；新增场景 `ark_asset_group`）。
- `Settings`：ark 配置读模型（经 policysettings `Get` / `Snapshot` 注入函数值，不反向 import policysettings 域）。
- `Audit`：管理面写审计 Sink。
- `Clock` / `IDGen` / `KV`：时间源、标识、频率 / 并发约束。

### 4.4 缺失迁移与表（`backend/migrations/`）

按域前缀 `arkasset` 建表（owner 登记 `migrations/ownership.txt`，G6 纪律）：

| 建议表 | 对应旧模型 | 关键字段（源自 `models_platform.go`） |
| --- | --- | --- |
| `arkasset_groups` | `ArkPortraitGroup` | owner_user_id、kind、scope、name、description、site、region、project_name、group_id、source、grant_all、authorized_at、expires_at、billing_order_id |
| `arkasset_sessions` | `ArkPortraitSession` | owner_user_id、scope、state（唯一）、name、description、site、region、project_name、token_cipher、status、result_code、group_id、error、billing_order_id、expires_at |
| `arkasset_assets` | `ArkPortraitAsset` | owner_user_id、group_id、resource_id、ark_asset_id、asset_type、name、status、error、library_asset_id、reviewed_by、reviewed_at |
| `arkasset_grants` | `ArkPortraitGroupGrant` | group_id、user_id、created_by（group + user 唯一索引） |

- 旧仓表名（`ark_portrait_*`）为 GORM 推断，新仓迁移表名按上表裁决；字段映射以旧模型结构体为准。
- 缺失项：索引（组 / 素材 / 会话 / 授权查询路径）、唯一约束、与 assets 资源表的引用关系（经 resource_id 逻辑关联，不建跨 capability 外键）。

### 4.5 缺失装配（`backend/assembly/`）

- 注册 arkasset Module 依赖：store、upstream、billing、settings、audit、clock、idgen、KV。
- 挂载 HTTP 面：用户面 `/ark-portraits/...`、管理面 `/admin/ark-portraits/...`、配置 `/admin/settings/ark-private-assets`。
- policysettings `KeySpec` 注册 ark 配置键（若配置走 KV；键名沿用旧仓 `ark_private_assets` 或按新裁决重命名）。
- 生成侧引用校验端口注入：`modules/generation`（或 agent / task 装配）经 arkasset `api/` 调用 `ValidateReferences`；可信参考素材预同步接入视频生成前流程。
- 审计：管理面 ark 写操作接入 audit Sink。

### 4.6 缺失上游适配（`upstream/internal/`）

- 方舟控制面客户端：站点（volcengine / byteplus）→ 控制面域名；Region、ProjectName、AccessKeyID、AccessKeySecret 从配置读取；会话创建（`CreateVisualValidateSession`，回调 URL 由配置基址拼接）、素材创建（`CreateAsset`）、素材 / 会话状态查询。
- 凭据加密存储与回包脱敏（旧仓 BytedToken 加密落库、Secret 不回显）。
- 上游错误归一为 capability 分类错误；账号级 QPS / 频率约束经 KV 限流（旧仓 `enforceArkPortraitRate` 口径）。
- 依赖：是否引入 `volcengine/volc-sdk-golang` 或改走中立 HTTP 客户端，**待确认**（当前 go.mod 无该依赖）。

---

## 5. 前端缺失实现与后端接线缺失

### 5.1 `features/admin`（管理面）

缺失实现：

- 方舟后台面板组组件（对齐旧仓 `ark-assets/` 目录）：
  - 素材组列表 Tab（筛选 / 统计卡片 / 会话 Callout / 表格 / 删除确认）；
  - 上传审核 Tab（状态切换 / 缩略图 / 单条与批量通过 / 驳回原因弹窗 / 分页）；
  - 新建平台素材组弹窗（类型 / 方式 / 组名说明 / 登记组 ID / 授权范围 / H5 会话轮询与取消）；
  - 素材组详情抽屉（事实区 / 基本信息 / 授权用户 / 组内素材网格 / 上传 / 单删 / 整组删除）；
  - 授权用户远程搜索多选字段；共用标签 / 状态徽章 / 日期格式化。
- 注册表字段替换：`registry.ts:119-124` `ARK_FIELDS` 为桩字段（group / session / reviewEnabled / grantEnabled），需替换为旧仓 1.1 节真实配置字段；`registry.ts:615` 保存动作当前 `disabled: true`，需启用并接保存链路。

缺失端口 / 接线：

- `features/admin/model/ports.ts:44-102` `AdminPorts` 无 ark 方法集；需补：组列表 / 组详情 / 建组 / 改组 / 删组 / 素材上传 / 素材删除 / 会话发起 / 审核队列 / 通过 / 驳回 / 配置读 / 配置写。
- `web/src/app/adapters/admin-capability-ports.ts:85-142` 当前仅翻译 policy setting / 存储资源 / affiliate；需新增 ark 端口翻译（DTO ↔ 域形状，不造规则）。
- `web/src/capabilities/` 下需新增 arkasset 客户端能力包（contracts / ports / adapter），或在现有 `capabilities/assets` 扩 ark 轴（当前 `capabilities/assets/ports.ts:104-111` `AssetAdminPort` 无私域素材方法）。
- 管理面路由 `/admin/settings/ark-private-assets` 已在 registry 占位（`registry.ts:607`），需接页面组件。

### 5.2 `features/account`（用户侧）

缺失实现：

- `ui/panes/ark-assets-pane.tsx:12-31` 当前为空态壳；需实现真实概览：类型 Tab、归属 / 关键词 / 授权状态筛选、摘要徽章、进行中会话列表、组列表、真人作曲家、虚拟作曲家、组详情、素材库认证 / 复制 / 取消认证。
- 配置开关 `arkAssetsEnabled`（`model/types.ts:15,22`）当前无后端快照来源；需接 account 能力包端口读取。

缺失端口 / 接线：

- `features/account/api/` 无 ark 端口；`api/unavailable.ts` 为回退壳。需补概览 / 会话 / 组 / 素材库认证相关读与写端口。
- `web/src/app/adapters/account-capability-ports.ts:17-33` 当前仅接 profile；需接 arkasset 客户端端口。

### 5.3 `features/assets`（素材库消费侧）

- 已有桩：`model/ports.ts:69-80` `ArkCertifyRequest` / `ArkCertifyPort`；`ark: null` 占位（`api/unavailable-ports.ts:50`）；`hooks/use-ark-certify.ts`；`ui/ark-certify-modal.tsx`。
- 缺口：端口未接真实后端；`app/adapters/assets-capability-ports.ts:21,26-29` 明示 `ark` / `external` 后端无对应能力包、未接线。需在后端合同落地后补 adapter 翻译并移除 null 占位。
- 手工 `arkAssetId` 字段与校验保留（`model/types.ts:44,128`、`model/format.ts:6`、`ui/asset-form-modal.tsx`），但与方舟认证链路未打通。

### 5.4 应用装配与路由

- `web/src/app/adapters/` 无 ark 适配器；admin / account / assets 三条链路均未注入 ark 端口。
- `web/src/services/api/` 无 ark 服务模块（新架构由 capabilities adapter 取代旧 http service；旧仓 `services/api/ark-portraits.ts` 方法集需在新能力包 contract 中对齐）。
- H5 回调结果页 `/ark-portrait/result` 路由未建（旧仓 `pages/ark-portrait-result.tsx`）；回调跳转与 scope 回跳逻辑需在新 router 落地。
- 画布 / 素材库"上传到方舟素材库"入口（旧仓 texture popover、assets 认证弹窗）在当前消费侧未接线。

### 5.5 前端证据基线（已实现可复用部分）

- 通用资产目录 / 配额 / 访问 / 删除 / 探测端口形状已在 `features/assets/model/ports.ts` 定义；后端对应能力包已存在（见 §3 第 13 项）。
- admin 注册表 / 分组 / 筛选 / 分页 / 批量操作骨架齐备（`features/admin/model/configs/`、`components/admin-ui`），ark 面板可复用该骨架。
- account 设置分组注册表与门控机制齐备（`settings-sections.ts`），ark-assets 分组已登记，仅缺实现与端口。

---

## 6. 优先级 / 施工顺序与复用判断

### 6.1 建议批次

**P0 — 后端地基（无前端可起真数据）**

1. `capability/arkasset/api/` 合同：DTO、错误分类、方法集、deps 端口（§4.3）。
2. `store/` + 迁移：四张表、索引、ownership 登记（§4.4）。
3. `upstream/internal/`：方舟控制面会话 / 素材 / 状态查询客户端。
4. `group` / `session` / `asset` 不变量子包落地；`surface/http/` 用户面 + 管理面投影。
5. `assembly/` 接线：依赖注入、HTTP 挂载、审计接入、配置 KV 键注册。

**P1 — 管理面闭环**

6. admin 端口集（组 / 审核 / 素材 / 会话 / 配置）与 admin adapter 翻译。
7. 后台三 Tab 面板 + 创建弹窗 + 详情抽屉 + 授权用户选择 + 审核列表。
8. 注册表桩字段替换为真实配置字段并启用保存。

**P2 — 用户侧闭环**

9. account ark 概览页与端口；会话作曲家、组详情、素材库认证 / 复制 / 取消认证。
10. assets 认证弹窗接真实端点；移除 ark null 占位。

**P3 — 生成衔接**

11. 生成期引用校验（未授权 / 过期 / 他人组拒绝）；可信参考素材视频生成前自动同步。
12. 画布 / 素材库入口接线。

### 6.2 复用判断

| 既有能力包 | 复用什么 | 不复用 / 新建什么 |
| --- | --- | --- |
| `capability/assets` | 资源登记、文件存储、URL 签发、目录版本、删除仲裁、配额；素材字节与文件仍归 assets | 组 / 授权 / 审核 / 会话聚合关系与不变量，不进 assets catalog |
| `capability/billing` | 建组冻结、结算扣减、退款账本；钱包与订单基座 | 新增计费场景 `ark_asset_group`；不自建账本 |
| `capability/policysettings` | 配置 KV 读写、乐观 revision、审计挂钩 | ark 配置读模型规则归 arkasset 能力包 |
| `capability/audit` | 管理面写审计记录 | — |
| `capability/provider` | （对照）生成协议适配位置；私域素材管理 API 不并入生成协议 | 上游方舟客户端在 arkasset `upstream/` 内自建 |

### 6.3 待确认事项

1. 旧仓四张表的实际库表结构与索引（旧仓无 SQL migration 目录，表名为 GORM 推断）。
2. 旧仓 openapi 列出但 handler 未检索到的管理端 GET 端点（组内素材列表 / 素材详情 / 会话列表）是否实际可用。
3. 上游 SDK 选型：引入 `volcengine/volc-sdk-golang` 还是中立 HTTP 客户端。
4. 能力归属最终裁决：新 `capability/arkasset/` 还是 `capability/assets/privateasset/` 子包（§4.1 备选）。
5. 配置键命名：沿用 `ark_private_assets` 或按新域前缀重命名。
