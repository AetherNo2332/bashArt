# admin 后台域页面侦察（老项目只读）

> 负责域：`pages/admin/`（143 文件，路由 `/admin` 下 40+ 条子页）→ 新 feature `admin`（平台管理配置）/ 侦察日期 2026-12-16 / 只读声明：全程静态阅读老项目，未写、未 install、未 build、未跑测试；新仓库仅写本报告一份。

## 1. 域概览与路由

**入口与装配**：`web/src/router.tsx:15` `AdminPage = lazy(() => import("@/pages/admin"))`，路由在 `router.tsx:264-321`；所有子页套 `RequireAuth`（`router.tsx:265`），管理员角色校验在组件内部而非路由层（`pages/admin/index.tsx:12-29`：`actor?.role !== "admin"` → 无权限页）。`index.tsx:31-35` 装配 `AdminProvider` + `AdminShell`。

**路由清单（40+ 条，`router.tsx:266-320`）**，按配置对象归组（**不按页面切**）：

| 配置对象组 | 路由 path（file:line） | 页面组件来源 |
| --- | --- | --- |
| A 用户/权限 | `/admin/users`(268)、`user-groups`(269)、`login-logs`(270)、`email-logs`(271)、`feedbacks`(272) | `users/users-page`、`user-groups/user-groups-page`、`login-logs/login-logs-page`、`email-logs/email-logs-page`、`feedbacks/feedbacks-page` |
| B 渠道/模型 | `/admin/channels`(273)、`/admin/models`(275) | `channels/channels-page`、`logical-models/logical-models-page` |
| C 支付/额度 | `/admin/payments`(293)、`credit-operations`(300)、`redemption-codes`(301)、`referral`(302) | `payments/payments-page`、`admin-route-pages.tsx:75`、`redemption-codes/redemption-codes-page`、`referral/referral-admin-page` |
| D 技能/扩展 | `/admin/plugins`(287)、`workbench-tools`(288)、`pose-library`(289)、`skills`(290)、`skills/:skillId/edit`(291)、`skill-curation`(292)、`prompt-templates`(294) | 对应 `plugins/`、`workbench-tools/`、`pose-library/`、`skills/`、`skill-curation-page`、`storyboard-prompts/` |
| E 电商配置 | `/admin/ecommerce/agent`(277)、`ecommerce/library`(278)、`library/skills`(279)、`library/categories`(280) | `ecommerce-agent-config-page`、`ecommerce-management-page`（内部 tab 切换 skills/categories/knowledge，见 `ecommerce-management-page.tsx:27-50`） |
| F 系统设置 | `/admin/settings/{appearance,drawing-engine,runtime-policy,features,agent,access,email,storage,ark-private-assets,response-interception,third-party,system-update,system-performance}`(305-318) | `settings/*-page.tsx`；`settings` 与 `concurrency` 为重定向到 runtime-policy(304,307)，`libtv`→third-party(319) |
| G 公告/资源/记忆 | `/admin/announcements`(296)、`banner-announcements`(297)、`agent-lessons`(298)、`resources`(299) | `admin-route-pages.tsx:29/58/123/131` → `components/*panel` |
| H 分析看板 | `/admin` index(267)、`/admin/logs`(303) | `analytics-panel.tsx`、`logs/logs-page.tsx` |

**重定向/兼容路由（新项目不迁）**：`ecommerce`→agent(276)、`ecommerce/skills|categories|ecommerce-knowledge|ecommerce-skills|ecommerce-categories`→library 新版(282-286)、`storyboard-prompts`→prompt-templates(295)。均为老地址兼容，报告仅记录语义归属。

**RequireFeature**：admin 路由未挂 `RequireFeature`（对照 `router.tsx:250` 的 shortplay 用法），但**功能开关页**（`components/feature-availability-panel.tsx:16-29`）管理前台 13 个开关（`shortDramaEnabled`/`frontendModelsEnabled`/`ecommerceEnabled`/`pluginCenterEnabled` 等），本身恒定可达。

## 2. 用户可见功能清单（按配置对象分组，主路径在前）

**组 A 用户/权限**（真源 `services/api/auth`、`user-groups`、`login-logs`、`email`、`feedback`、`storage-grants`）
- 用户管理：列表筛选（角色/状态/用户组）、新建/编辑/批量禁用/删除用户、按用户查看额度并人工调账（`users/users-panel.tsx:9-10`、`user-credit-adjust-modal.tsx:6`）；用户详情抽屉含审计事件/额度账本/任务/存储授权（`admin-user-detail-drawer.tsx:10-11`、`admin-user-storage-panel.tsx:5`）。
- 用户分组：列表/新增/编辑/删除用户组，配置倍率（basis points）、币种（`user-groups-page.tsx:7`、`user-group-editor.tsx:7`）。
- 登录日志：登录/注册自动登录/主动退出记录，按设备时区显示时间，详情抽屉（`login-logs-page.tsx:136-138`、`login-log-detail-drawer.tsx:5`）。
- 邮件日志：每封系统邮件投递结果（保留 90 天，不存正文/验证码），近 24h 失败告警（`email-logs-page.tsx:126-128,148`）。
- 反馈收件箱：查阅 Bug/提议/建议，答复与归档/移出归档，附件图片/视频预览（`feedbacks-page.tsx:258,232-233,524`）。

**组 B 渠道/模型**（真源 `services/api/wallet`、`logical-models`、`auth`、`plugin-catalog`）
- 渠道与模型：按渠道管连接与模型 / 切"全部模型"跨渠道比价与健康度；新增/编辑/复制/删除/导入导出渠道（导出不含密钥，`channels-page.tsx:351,379,503`）；渠道模型定价档、协议、改价、token 规则、健康探测（`components/channel-model-*`）；渠道排序（`channel-order-dialog.tsx:6`）；供应商目录向导（`provider-catalog-wizard.tsx:15`）。
- 前台模型目录：配置前台展示/供应线路/能力范围/默认参数，新增编辑与"供应线路匹配模拟"，配置错误与线路价格告警（`logical-models-page.tsx:306,364,405-465,496,675-676`）。

**组 C 支付/额度**（真源 `services/api/payments`、`wallet`、`referral`）
- 支付充值：商品/订单/支付宝/微信配置（`payments/payments-page.tsx:42`）。
- 积分运营：异常计费核对、注册/签到赠送策略、人工调账，自动退款开关（`admin-route-pages.tsx:79-95`、`credit-operations-panel.tsx:11`、`billing-auto-refund-toggle.tsx:6`）。
- 兑换码：批次创建/禁用、批量码查询与单码禁用（`redemption-codes-panel.tsx:10`、`redemption-codes-modals.tsx:7`）。
- 推广中心：返佣模式与佣金列表、返佣设置（`referral-admin-page.tsx:7`）。

**组 D 技能/扩展**（真源 `services/api/{admin-skills,skills,plugins,workbench,pose-library,admin-agent-settings,admin-skill-defaults}`）
- 技能管理：列表/删除/启停/信息编辑（`skills/skills-page.tsx:12`）；技能工作台编辑文件（`admin-skill-workbench-page.tsx:4`）。
- 技能分类：一级/子分类树、技能归类（`skill-curation-page.tsx:7-9,206-208`）。
- 插件管理：平台可用性、自定义插件安装/卸载、用户启用范围、详情权限/能力（`plugins-page.tsx:15`、`plugin-detail-modal.tsx:7`）。
- 工作台工具：工具配置与资源上传（`workbench-tools-page.tsx:11,25`）。
- 姿势库：导入元数据（ai-pose-gallery-zh 的 pose-zh.json）、同步图片、状态机（待同步/正常/失败）、增删改（`pose-library-page.tsx:28,250-251,478`）。
- Agent（beta）设置：调度槽/驻留/画布上限、动态子代理、联网搜索、默认技能（`agent-settings-page.tsx:10,94,160`、`agent-skill-defaults-section.tsx:7`、`agent-web-search-section.tsx:6`）。
- 提示词模板：分镜 prompt 模板（`storyboard-prompts-page.tsx:18`）。

**组 E 电商配置**（真源 `services/api/{auth,ecommerce-knowledge,ecommerce-categories,ecommerce-skills,logical-models}`）
- 电商 Agent 配置：上线检查清单 + 阶段模型（上传商品→选方向→确认方案→出图→导出），全站共用、前台不可改（`ecommerce-agent-config-page.tsx:5-6,92-133`）。
- 知识与技能：视觉知识（固定版本导入，社区文档待审核）、创作 Skills（GitHub/文件安装，≤1GB，SKILL.md+策划文本≤32KB）、行业品类（Shopify Release 分类路径匹配）（`ecommerce-management-page.tsx:27-29`、`ecommerce-knowledge-page.tsx:77`、`ecommerce-skills-page.tsx:237-238`、`ecommerce-categories-page.tsx:46`）。

**组 F 系统设置**（真源多为 `services/api/auth`、`wallet`、`appearance` 等；详见 §6）
- 站点及外观：品牌名/中英标识、浅/深色 Logo、登录页文案与影片、SEO/备案、全站皮肤主题编辑（`appearance-settings-page.tsx:452,512-605`、`skin-theme-editor`）；欢迎页开关（`welcome-setting.tsx:7`）。
- 绘图引擎、运行时策略（资源/并发/限流/worker，含自用策略）、功能开放、登录与注册（LinuxDO/注册开关/协议）、邮件服务（SMTP，发测试邮件）、存储服务（OSS/S3，连接测试）、方舟素材库（ARK 私域分组/会话/审核/授权）、模型响应拦截（规则）、第三方参数（LibTV，测试）、系统更新（检查/开始/回滚）、系统性能（CPU/内存/缓存/队列，清缓存）。证据见各 `settings/*-page.tsx` 与 §3/§6。

**组 G 公告/资源/记忆**
- 系统公告：发布/更新/关闭公告，图片上传，"结果不确定"二次核对机制（`admin-route-pages.tsx:29-54`、`admin-announcement-safety.ts:1-45`）。
- 常驻通知：首页顶部 banner，标题/状态/有效期（`admin-route-pages.tsx:58-71`）。
- Agent 记忆：按用户只读查看长期记忆文件，编辑/撤销由用户本人处理（`admin-route-pages.tsx:131-135`、`agent-memory-documents-panel.tsx:7`）。
- 存储资源：资源记录/容量分布/文件预览、单删批删（`admin-route-pages.tsx:123-127`、`storage-resources-panel.tsx:11`）。

**组 H 分析看板**
- 运行总览：请求质量/任务队列/成本，趋势按自然日，按时间预设/用户/模型/渠道/能力筛选，导出；模型/用户/失败三 tab（`admin-route-pages.tsx:20-26`、`analytics-panel.tsx:24-66`）。
- 请求明细：模型生成与下载记录（仅计费调用扣积分），日期/用户/模型/状态筛选，详情抽屉，媒体预览与批量/单条恢复（`logs-page.tsx:305-307,334,380,503,600`、`api-log-detail-drawer.tsx:7`）。

## 3. 代码地图（只看本域，跨域一句带过）

```
router.tsx:264-321（/admin 路由表，全部 lazyAdminPage）
  └─ pages/admin/index.tsx:11-35  AdminPage：role==="admin" 门禁 → AdminProvider + AdminShell
      ├─ admin-context.tsx:16-51     AdminProvider：getAdminReferences() → {users,channels}
      │                               （唯一跨页共享态；reloadReferences/updateUserReference）
      ├─ components/admin-shell.tsx  AdminShell：ConfigProvider(固定 dark) + 侧栏7组导航 +
      │   :185-365                   全局搜索 + Outlet；AdminPageFrame(:251-275) 为每页外壳
      ├─ admin-page-loader.ts:11-23  lazyAdminPage + preloadAdminPages（idle 预取全部页面）
      ├─ lib/navigation-search.ts    searchAdminNavigation（NFKC/多词AND/label优先）
      ├─ lib/use-table-url-state.ts  表格筛选↔URL query（filter/role/status/group/page/pageSize）
      └─ 各组页面组件 → components/*panel + services/api/*
```

**关键 store（本域读到的全局态）**：`useUserStore`（features：`use-user-store.ts:34,55,77,84,102`）、`useAppearanceStore`（`use-appearance-store.ts:42-50`，皮肤/Logo/SEO/应用元数据）；二者均为后台写入、前台消费的**第二份真源**（详见 §7）。`admin-context.tsx` 自身只缓存 users/channels 两个下拉引用数据，不是配置真源。

**services/api 依赖面（admin 是瘦 UI、厚 service 消费者）**：`auth`、`wallet`、`user-groups`、`login-logs`、`email`、`feedback`、`storage-grants`、`admin-storage`、`admin-skills`、`skills`、`plugins`、`workbench`、`pose-library`、`admin-agent-settings`、`admin-skill-defaults`、`logical-models`、`channel-order`、`plugin-catalog/provider-catalog`、`appearance`、`announcements`、`ecommerce-*`、`ark-portraits`、`system-update`、`system-performance`、`response-interception`、`inspiration-feed` 等 25+ 个 service 模块。跨域交界：电商后台配置读 ecommerce 域合同（本域只依赖 DTO，不展开 ecommerce 域）；Agent 记忆/默认技能读 skills/agent 域合同。

## 4. 外观与交互规格（可测断言，映射到新设计系统）

**骨架**：`AdminShell` = 左侧可折叠 7 组侧栏 + 主区 `<Outlet>`；桌面 `lg:flex` 双栏，移动端抽屉导航（`admin-shell.tsx:206-244`）。每页 `AdminPageFrame`：`h1 title` + `p description` + 右上 `actions` + 可选 `back`/`scroll`（`:251-269`）。可测：`/admin/users` 首屏含标题"用户管理"语义、`data-admin-root` 根节点、侧栏组 7 个折叠触发器（`:75-150`）。

**表格/筛选/分页/空态（高频模式，几乎每组复用）**：
- `ListToolbar` 筛选默认折叠，激活时显示圆点，可一键重置（`admin-ui.tsx:42-90`）；`AdminFilterChip` 展示已应用条件。
- `AdminDataTable`（AntD Table 包装）+ `PaginationBar`；列 `ellipsis/truncate` + `title` 悬浮全文（`logs-page.tsx:212`）。
- 空态两档：`AdminTableEmpty filtered` 区分"无匹配"与"暂无数据"并给差异化引导文案（`login-logs-page.tsx:211-213`、`pose-library-page.tsx:373`）。
- 状态标记 `AdminStatusBadge tone ∈ neutral|success|warning|error|info`（`admin-ui.tsx:12-20`）。
- 表格筛选状态写入 URL query（`use-table-url-state.ts:1-47`），刷新/分享可还原。

**弹窗/表单/控件密度**：`AdminModal`/`AdminDrawer`（`ui/overlays.tsx`）承载新增/编辑/详情，常带 `flush`、自定义 `width`；控件为 `AdminSegmented`、`Switch`、`InputNumber`、`Select`、`DatePicker`。密度断言（老 admin 固定主题 token，`admin-ant-theme.ts:27-62,134-145`）：基础字号 13px/小 12px、控件高 34/28/40px、表格单元格纵向内边距 6px、圆角 8px、无阴影。全局搜索 NFKC 归一化、多词 AND、标题精确>前缀>包含计分（`navigation-search.ts:8-24`）。

**主题纪律（新架构重点）**：老 admin **固定深色**（`admin-ant-theme.ts:4` 注释"固定深色的管理主题"，`darkAlgorithm`、cssVar key `admin-console-studio`，`admin-shell.tsx:204`），并有独立 `theme/admin-tokens.css`、`admin-chrome.css`、`skin-theme-editor`。**新项目必须用现有 `styles.css` 的 `:root`/`.dark` + shared token 实现深浅双主题通吃后台，禁引 AntD、禁第二套主题 store**（共享前提 §0/§2.4）；老 admin 的皮肤编辑器产出的 `appearance.activeSkin` 属于前台品牌配置，不得让后台控件随之变色。

## 5. 新架构落位建议（features/admin/ 按配置对象切子模块）

落点 `web/src/features/admin/`，六层切面；**按 8 个配置对象建子模块，不按 40+ 路由建**：`users/`、`channels/`、`billing/`、`skills/`、`ecommerce-config/`、`settings/`、`notices/`、`analytics/`。

- **ui/**：复用 `shared/ui` 的 table（用 **TanStack Table** 重建 `AdminDataTable` 的排序/分页/列 ellipsis）、dialog/drawer（替代 `AdminModal`/`AdminDrawer`）、select/switch/segmented/input-number/tooltip/popover、button/card；自建的仅是本域组合件：`AdminPageFrame`（标题+描述+actions 外壳）、`ListToolbar`（筛选折叠+激活点+重置）、`AdminStatusBadge`、`AdminTableEmpty`、`PaginationBar`——这些是布局/状态呈现，可落在 `ui/`。**不引 AntD**。
- **hooks/**：`use-table-url-state`（URL query 作为筛选真源，改用 react-router 的 searchParams）、`use-admin-references`（替代 `AdminProvider`，服务端态走 **TanStack Query**，key 带 `admin` scope）、`use-admin-search`。
- **model/**：纯类型与分组常量——8 组导航定义（从 `admin-shell.tsx:75-150` 抽成数据）、FeatureKey 与 featureGroups（`feature-availability-panel.tsx:16-69`）、状态 tone 映射、字段语义；保持纯，不 import React/UI/api。
- **api/** + services 端口：每组一端口 interface（IO 在模块声明），由 `app/` 注入；契约形状参照 `services/api/canvas.ts` wire 范式。admin 不得在 ui 直接 `import @/services/api/*`（老项目正是如此，见 §3），统一走 `features/<域>/index.ts` 门面或 `app/` 装配的端口。
- **messages/**：`zh-CN.ts`/`en-US.ts`，共置页面标题/描述/空态/错误文案；老项目后台文案全中文硬编码（如 `admin-route-pages.tsx:23`），新项目 2 语言无 reload。
- **index.ts**：只再导出窄接口（各配置对象门面 + 导航 model），供 `app/router` 装配。
- **页面装配**：`app/` 只做路由表 + Provider + 布局槽位；管理员门禁从 `index.tsx:16` 组件内上移到路由层（`RequireRole` 端口）。一文件一职能：拆开老 `admin-route-pages.tsx`（10+ 页混写）与 `admin-ui.tsx`（407 行多控件混写）。

## 6. 后端依赖标注（本次不接线，对齐 B-01~B-08）

后端现状：`backend/capability/` 仅 `assets`/`audit`/`billing`/`identity`/`policysettings`，无 generation/provider/logicalmodel/skills/tools/task/ecommerce 等业务 module（`backend/capability/` 目录实测；backlog §0/§3）。据此分组标注：

| 配置对象组 | 可真接的 capability 与证据 | 需新合同/先占位的缺口 ID |
| --- | --- | --- |
| A 用户/权限 | **identity 可真接**（`identity/api/contract.go:222-238` User 含 Role/UserGroup，scopeauthz/session/oauth/verification；backlog §2 "identity 有 admin 面"）；**audit 可真接**（`audit/journal`、`audit/store` 支撑登录日志/审计事件）；**billing 可真接**用户额度账本（`billing/api/contract.go:192` Ledger） | 邮件日志投递记录、反馈收件箱、用户存储授权（storage-grants）无对应 capability → **B-06** 先占位 |
| B 渠道/模型 | 无。generation/logicalmodel/provider 能力包不存在（`billing/pricing` 只管定价，不含模型目录） | 渠道连接/模型目录/定价档/协议/健康/供应线路全部 → **B-03** 先占位（前端外壳 + disabled + 缺口文案）；渠道排序因依赖渠道本身同挂 B-03 |
| C 支付/额度 | **billing 可真接且方法面完整**：`AdminReserve/AdminSettle/AdminResolve/Refund/MarkUncertain/Restore`（`billing/api/contract.go:84-186`）、`CreateRedeemBatch`/`Redeem`(196-197)、Referral(`billing/referral/referral.go`)、wallet/Ledger、auto-refund(`AutoRefundRunningCutoff`:69)；**policysettings 可真接**积分赠送策略（system_settings KV） | 支付商品页若含支付宝/微信渠道接入配置，需确认是否落在 billing/payment（`billing/payment/payment.go`）——未验证到对应 admin HTTP 面，标 B-06 待确认 |
| D 技能/扩展 | 无。skills/tools 能力包不存在（仅 `foundation/toolapi` 基础件） | 技能库/分类/插件中心/工作台工具/默认技能/Agent 调度/pose 库/提示词模板 → **B-05**（skills/tools）+ **B-06**（module 缺）先占位；pose 图片同步还涉及 assets，可借 assets 但元数据目录无合同 → B-06 |
| E 电商配置 | 无 ecommerce module | 电商 Agent 配置/阶段模型/知识/品类/Skills → **B-06** 先占位；阶段模型读模型目录另挂 **B-03** |
| F 系统设置 | **policysettings 可真接**功能开放与运行时策略：`Get/Set(ctx, actorID, key, rawJSON, expectedRevision)` system_settings KV + revision 乐观锁（`policysettings/api/contract.go:20-41`、`snapshot/`）；**assets 可真接**存储服务配置中的资源/配额面（`assets/catalog`、`quota`、`access`、`probe`） | 外观/邮件 SMTP/ARK 私域/响应拦截/LibTV 第三方/系统更新/系统性能/绘图引擎/LinuxDO 注册等无专属 capability → **B-06** 先占位；部分可复用 policysettings 的 KV 但语义键未裁决 → 标"需合同确认" |
| G 公告/资源/记忆 | **assets 可真接**存储资源：`list/delete/download/stats` + 预览 URL（`storage-resources-panel.tsx:11` ↔ `assets/catalog`、`deletion`、`quota`）；**audit 可真接**（公告/资源删除审计） | 公告/banner 发布（含图片上传与 pending-review 机制）、Agent 记忆文档无对应 capability → **B-06**（记忆另涉 agent 域，未建）先占位 |
| H 分析看板 | 运行总览的指标数据无现成 capability（`audit/journal` 仅事件流水，非聚合看板） | 分析看板聚合/导出 → **B-06** 先占位；请求明细的任务恢复/媒体回填（`api-log-detail-drawer.tsx:7` recover）→ **B-04**（task 缺）先占位；模型/渠道维度另挂 **B-03** |

**结论**：因现有 capability 可真接的后台组 = **C 支付/额度（billing 全套 + policysettings）、A 用户/权限中的用户/用户组/登录日志与审计（identity+audit）及额度账本（billing）、F 中的功能开放/运行时策略（policysettings）与存储服务资源面（assets）、G 中的存储资源（assets）**。其余组一律外壳 + disabled 占位，后端合同到位再接，禁止本地假数据提交链路。

## 7. 风险与避坑

1. **一文件多职能**：`admin-route-pages.tsx:1-137` 把 10+ 页面组件塞进一份；`components/admin-ui.tsx:1-407` 混装 badge/stat/toolbar/table/pagination/export/empty；`logical-models-page.tsx`(547 行)、`appearance-settings-page.tsx`(460+ 行) 单页承载多张表单。新架构按"一文件一职能"拆（AGENTS §7.10），否则触犯"JSX 不同框出现 IO/状态仓/z.object/文案表"禁令。
2. **第二份配置真源（具体形态已定位）**：
   - `appearance`：后台写 `services/api/appearance`，前台 `useAppearanceStore`（`use-appearance-store.ts:42-50,121-125`）缓存一份，改配置后需同步 store；
   - `feature availability`：后台 `updateAdminFeatureAvailability` 后手动 `useUserStore.setFeatures`（`welcome-setting.tsx:35-38`、`feature-availability-panel.tsx:11`）；
   - 公告 pending-review：`sessionStorage` 键 `yingce.admin.announcements.pending-review` 作为"结果不确定"二次核对真源（`admin-announcement-safety.ts:1-45`）；
   - 导航展开组 `localStorage` `admin-nav-expanded-groups-v2`（`admin-shell.tsx:168-179`）、表格筛选 URL query（`use-table-url-state.ts`）。
   新架构统一为：服务端态 TanStack Query（单一真源）+ 小配置 localStorage；`setFeatures` 这类"手改第二份真源"改为 Query cache 失效；“pending-review 补偿态”新项目无对应机制，需产品裁决，不照搬。
3. **跨域深层 import**：admin 页面直接 import 25+ 个 `@/services/api/*`（§3），新架构禁止 capability 域间直连；经 `shared` 端口 + `app/` 注入，ui 只依赖本域 hooks/model/api/messages + shared。
4. **AntD/双主题**：老 admin 有独立 `admin-ant-theme.ts` + `theme/admin-tokens.css`/`admin-chrome.css` + `skin-theme-editor`，且固定 dark；新项目已裁决不改 AntD（共享前提 §0/§2.4），务必用 shared/ui + `styles.css` token 重写，深浅通吃，前台皮肤不得污染后台控件。
5. **角色门禁位置**：老项目门禁在组件内（`index.tsx:16`），新项目上移路由层，避免"能看到路由但组件内才拦截"。
6. **预加载策略**：老项目进入后台 idle 预取全部 40+ 页（`admin-page-loader.ts:19-23`）；新项目按需评估，避免首屏拉全量 chunk。

## 8. 证据索引（符号名优先，行号仅追溯）

- 路由与入口：`web/src/router.tsx:15,264-321`（`/admin` 路由表）；`pages/admin/index.tsx:11-35`（AdminPage 门禁/装配）。
- 外壳与导航：`components/admin-shell.tsx:75-150`（adminNavigation 7 组）、`:185-249`（AdminShell）、`:251-275`（AdminPageFrame）、`:309-365`（AdminNavigation）；`lib/navigation-search.ts:8-24`；`lib/use-table-url-state.ts:23-47`；`admin-page-loader.ts:11-23`。
- 配置态与真源：`admin-context.tsx:16-51`；`use-appearance-store.ts:42-50,121-125`；`use-user-store.ts:34,55,77,102`；`components/feature-availability-panel.tsx:16-69`；`components/welcome-setting.tsx:35-38`（路径 `settings/components/welcome-setting.tsx`）；`components/admin-announcement-safety.ts:1-45`。
- 表格/控件/主题：`components/admin-ui.tsx:12-20`（AdminStatusBadge）、`:42-90`（ListToolbar）；`theme/admin-ant-theme.ts:4,24-62,134-145`；`ui/controls.tsx`、`ui/overlays.tsx`。
- 分组页面（每组代表）：`users/users-panel.tsx:9-10`、`user-groups/user-groups-page.tsx:7`、`login-logs/login-logs-page.tsx:136-138`、`email-logs/email-logs-page.tsx:126-148`、`feedbacks/feedbacks-page.tsx:258`；`channels/channels-page.tsx:351-503`、`logical-models/logical-models-page.tsx:306-676`；`admin-route-pages.tsx:75-95,123-135`、`components/credit-operations-panel.tsx:11`、`redemption-codes/redemption-codes-panel.tsx:10`、`referral/referral-admin-page.tsx:7`；`skills/skills-page.tsx:12`、`skill-curation-page.tsx:206`、`plugins/plugins-page.tsx:15,244`、`pose-library/pose-library-page.tsx:250`、`settings/agent-settings-page.tsx:94`；`ecommerce-agent-config-page.tsx:92-133`、`ecommerce-management-page.tsx:27-29`；`settings/appearance-settings-page.tsx:452-605`、`settings/runtime-policy-settings-page.tsx:7`；`components/analytics-panel.tsx:24-66`、`logs/logs-page.tsx:305-307`。
- 后端能力（新仓库实测）：`backend/capability/{assets,audit,billing,identity,policysettings}/`；`billing/api/contract.go:84-197`；`identity/api/contract.go:222-238`；`policysettings/api/contract.go:20-41`；缺口 ID 见 `docs/build/frontend-migration-backlog-2026-12-16.md` §3 B-03/B-04/B-05/B-06。
