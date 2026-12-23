# 07 · 站点外观 / 主题 / 公告 / 漫游灵感（site appearance & announcements）：admin/settings 缺口侦察

> 侦察方式：只读静态代码分析（不改代码、不跑构建/测试/install、不 git 操作、不打开网页）。
> 旧仓 `F:\Trae projects\open-ai-canvas`（功能来源，只读）；当前仓 `F:\Trae projects\bashArt-greenfield`。
> 排除：drama / ecommerce / workbench 消费业务包及电商后台配置页（遇到仅一句话说明，不纳入缺口结论）。
> 架构判据：`AGENTS.md`（gen2：`capability/<x>/{api,<sub>,store,surface/http,module.go,facade.go}`；跨域只走 `api/`；migrations 按域前缀；DTO 留能力包 `api/`，不下沉 foundation）；`backend/ARCHITECTURE.md`（G2–G8 导入与子包纪律）；`docs/build/recon/2026-12-16-page-recon/06-admin.md`（旧 admin 页面总览）。

---

## 0. 结论摘要（先看）

1. **本域在当前仓后端基本是空白**：`backend/capability` 16 个能力包、`backend/modules` 5 个业务模块中，**没有** appearance / announcement / banner / inspiration / welcome 对应的包；全局 grep 仅命中 `asking`、`appearance order` 等无关词，无真实业务实现。`system_settings` KV 表（`00002_policysettings.sql`）与 `policysettings` 能力包已建成，但其键目录只有布尔开关、字符串数组、int、json、storage 五类，**未登记任何外观/公告/灵感键**。
2. **当前仓前端只保留了占位外壳**：admin 注册表有 `appearance`（组 F）、`announcements`、`banner-announcements`（组 G）三条声明，字段/列文案已就位，但保存动作全部 `disabled: true`；公告与常驻通知端口在装配层未覆盖、沿用空页回退；**注册表无灵感上新条目、无欢迎页开关条目**。前台（account / creation / canvas）无公告中心、常驻通知条、品牌外观或灵感大厅的消费端接线。
3. **旧仓本域包含四条独立业务轴**，复刻时应分别落地，不宜合并成一个 KV 包：
   - **站点外观**：品牌名/slug、深浅 Logo、登录页标题/描述/视频/海报/自动播放、Logo 外框、皮肤主题（多套可编辑）、画布外观、SEO 三件套、页尾版权、ICP 备案、购买链接、更新公告（`services/api/appearance.ts` 全量）；
   - **系统公告**：级别/置顶/状态/已读未读、图片上传、发布/更新/关闭、管理分页（`services/api/announcements.ts:11-79`）；
   - **常驻通知（banner）**：标题分段、通知类型、外链/站内路径、启停、排序、有效期（`services/api/announcements.ts:81-134`）；
   - **灵感上新**：上游定时同步条目、开关、同步状态与手动触发（`services/api/inspiration-feed.ts`）。
4. **主题纪律已裁决，复刻外观不得触碰**：全应用只有一套 token（`web/src/styles.css` 的 `:root` / `.dark` / `@theme`，画布 `--canvas-*`），主题态只由 `app/providers/theme-provider.tsx` 持有（light/dark/system）。旧仓皮肤编辑器产出的 `appearance.activeSkin` 属于**前台品牌配置**，新架构不得让后台控件随之变色，也不得新建第二套主题变量、第二份主题 store 或 `data-theme` 双机制（`AGENTS.md` §7.5 技术栈「统一设计系统 + 深浅双主题」）。
5. **建议路线**：
   - 外观结构化配置可复用 `policysettings` KV（扩 `json` 外观包键 + revision 乐观锁 + 审计），素材复用现有 `assets` 能力包；
   - 公告 / 常驻通知 / 灵感上新是**独立表域**，建议各自成能力包子域（`announcements`、`banner` 可并入同一包、`inspiration` 另立），按域前缀建迁移并在 `ownership.txt` 登记；
   - 灵感上新的周期同步机制受 G8（非测试文件禁定时轮询循环）约束，落地形态（assembly maintenance job / eventbus / 既有 polling roster）**需架构裁决，本报告标"待确认"**。

---

## 1. 旧页面功能与行为清单（file:line / 符号证据）

### 1.1 后台「站点及外观」设置页 `web/src/pages/admin/settings/appearance-settings-page.tsx`

| 功能 / 行为 | 证据（file:line / 符号） |
| --- | --- |
| 本地草稿状态：品牌名/slug、登录页标题/描述、视频自动播放、Logo 外框、皮肤 ID/主题集、SEO 标题/描述/关键词、页尾版权、ICP 开关/编号、购买链接、待上传文件、重置标记、加载/保存/恢复态 | `appearance-settings-page.tsx:31-50`（`useState` 字段组） |
| 脏检查 `dirty`：逐字段与服务端值比对（含 JSON 序列化比对 updates/canvas/skinThemes、待上传/待重置素材）；离开阻断器 `useBlocker(dirty && !saving && !restoring)` | `:64-85`；`:86`（`blocker`） |
| 回填 `applySetting`：皮肤集归一化、选中 ID 兜底 classic、逐字段 set 草稿、清素材/重置标记与错误 | `:88-112` |
| 加载 `load(initial)`：请求版本号防竞态、加载骨架 / 刷新中 / 加载失败提示 | `:114-135` |
| 恢复默认 `resetAdminAppearance()` → `DELETE /admin/settings/appearance`；恢复后 `commitPublicAppearance(restored.public)` 同步前台缓存 | `:257-259` |
| 素材上传 `uploadAppearanceAsset(slot, file)`；表单字段更新 `updateAdminAppearance({…})`；保存后 `commitPublicAppearance(updated.public)` | `:363`；`:367`；`:391` |
| Tabs 框架：品牌识别 / 登录页内容媒体 / 欢迎页 / SEO / 页尾备案 / 皮肤主题 / 画布配置 / 更新公告 | `:500`（`Tabs`）；分区卡片见下 |
| 品牌识别：品牌名、brandSlug、浅色 Logo、深色 Logo、Logo 外框开关、深浅 Logo 预览 | `:509-594`（`SettingsSectionCard`）；字段 `:512,528,531,543,550,562,582,589-590` |
| 登录页内容与媒体：标题、描述、视频资源、海报资源、视频自动播放、视频/海报预览 | `:602-690`；字段 `:605,617,620,639,644,655,675` |
| 欢迎页开关分区：`WelcomeSetting`（独立组件，见 1.4） | `:697-699` |
| SEO：标题、描述、关键词 | `:708-735`；字段 `:711,717,720,724` |
| 页尾与备案：版权、ICP 开关、ICP 编号、购买链接 | `:742-776`；字段 `:745,751,761,772` |
| 皮肤主题编辑器 `SkinThemeEditor`：多套皮肤增删改、选中当前皮肤、校验草稿 | `:783-790`；校验 `validateSkinDrafts`（`appearance-settings-parts.tsx`） |
| 画布外观编辑器 `CanvasAppearanceEditor`：画布相关外观 + 素材上传 | `:803` |
| 更新公告编辑器 `UpdateAnnouncementEditor`：公告标题/内容/图片/视频等 | `:804` |

### 1.2 外观页配套工具 `web/src/pages/admin/settings/appearance-settings-parts.tsx`

| 导出符号 | 职责 |
| --- | --- |
| `normalizeDraftCopy` / `normalizeSingleLine` / `hasUnsupportedControlCharacter` | 文案归一化（换行/空白/控制字符）与非法字符校验 |
| `validateSkinDrafts` | 皮肤草稿结构校验 |
| `useAppearancePreviews` | 素材预览（本地文件 / 资源 ID 解析） |
| `AppearanceSkeleton` / `AssetPicker` / `LogoThemePreview` / `DraftFiles` / `FILE_RULES` / `ResetState` | 骨架屏、素材选择器、Logo 预览、草稿文件类型、文件规则、重置状态类型 |

### 1.3 系统公告后台面板 `web/src/pages/admin/components/admin-announcements-panel.tsx`

| 功能 / 行为 | 证据 |
| --- | --- |
| 面板挂载与发布入口（发布弹窗由路由页装配） | `admin-announcements-panel.tsx:22`（`AdminAnnouncementsPanel`）；路由页 `admin-route-pages.tsx:29-56` |
| 公告列表：标题、内容、图片、级别（info/success/warning/critical）、置顶、状态（active/closed）、创建人、发布时间、关闭时间；管理分页（keyword/status/page/pageSize） | service `announcements.ts:11-25`（`SystemAnnouncement`）；`:32-37`（`AdminAnnouncementListParams`）；`:55-57`（`listAdminAnnouncements`） |
| 发布公告 `createAdminAnnouncement`；更新 `updateAdminAnnouncement`；关闭 `closeAdminAnnouncement` | `announcements.ts:69-71`；`:73-75`；`:77-79` |
| 公告图片上传 `uploadAdminAnnouncementImage`；丢弃草稿图 `discardAdminAnnouncementImage` | `announcements.ts:59-63`；`:65-67` |
| 发布"结果不确定"二次核对机制：pending-review 真源在 `sessionStorage`，键 `yingce.admin.announcements.pending-review`；读/写/清三条纯函数 | `admin-announcement-safety.ts:1`（键常量）；`:16-42`（读）；`:44-51`（写）；`:53-61`（清） |
| 前台公告中心（消费端）：`components/layout/system-announcement-center.tsx`；公告图片 `components/ui/announcement-content.tsx`；更新公告内容 `components/layout/update-announcement-content.tsx` | 旧仓文件清单（`components/layout/`、`components/ui/`） |

### 1.4 常驻通知（banner）后台面板 `web/src/pages/admin/components/admin-banner-announcements-panel.tsx`

| 功能 / 行为 | 证据 |
| --- | --- |
| 面板挂载与新增入口 | `admin-banner-announcements-panel.tsx:39`；路由页 `admin-route-pages.tsx:58-73` |
| Banner 字段：标题、标题样式分段 `titleRuns[]`（字号/字重/字体/颜色）、通知类型 `noticeType`（notice/activity/update/warning）、跳转链接 `link`、状态 active/disabled、排序 `sortOrder`、起止时间 `startsAt/endsAt`、创建人/时间 | `announcements.ts:81-96`（`BannerAnnouncement`）；`:105-114`（`AdminBannerPayload`） |
| 管理列表 `listAdminBanners`；新建 `createAdminBanner`；更新 `updateAdminBanner`；删除 `deleteAdminBanner` | `announcements.ts:120-122`；`:124-126`；`:128-130`；`:132-134` |
| 标题分段编辑器、类型选择器、Emoji 选择器：`banner-title-editor.tsx`、`banner-notice-type-selector.tsx`、`banner-notice-emoji-picker.tsx`（旧仓 `pages/admin/components/`） | 文件清单 |
| 前台消费端：`components/layout/banner-announcements-content.tsx`、`banner-announcements-slider.tsx` | 旧仓 `components/layout/` |

### 1.5 功能开放面板与欢迎页开关

| 功能 / 行为 | 证据 |
| --- | --- |
| 功能开放面板 `FeatureAvailabilityPanel`：13 个前台开关（短剧/短片/任务中心/积分/自定义渠道/灵感来源可见/前台模型/插件中心/系统插件可见/图片工作台/视频工作台/电商/电商视频），分组、依赖说明、子开关、跳转链接 | `feature-availability-panel.tsx:16-29`（`FeatureKey`）；`:53-67`（可编辑键）；`:69-80`（分组）；`:209`（面板组件） |
| 欢迎页开关 `WelcomeSetting`：读 `getAdminFeatureAvailability()` → `GET /admin/settings/features`；写 `updateAdminFeatureAvailability({welcomeEnabled})` → `PATCH /admin/settings/features`；保存后手动 `useUserStore.setFeatures(features)` 同步本地用户态 | `welcome-setting.tsx:7`（组件）；`:18-25`（读）；`:31-45`（写，`:35-38` 提交与 setFeatures） |
| 公开欢迎页门禁 `getWelcomeAvailability()` → `GET /public/welcome`，返回 `{ welcomeEnabled: boolean }` | `services/api/welcome.ts:3-5` |

### 1.6 灵感上新（漫游灵感）

| 功能 / 行为 | 证据 |
| --- | --- |
| 条目 DTO `InspirationFeedEntry`：id、标题、描述、封面、模式（text/image/video）、提示词、分类、标签、来源 ID、署名、来源 URL、收录时间、发布时间 | `inspiration-feed.ts:4-18` |
| 公开 Feed：`enabled`、条目、来源→分类码→中文名映射、最近同步时间 | `inspiration-feed.ts:20-26` |
| 管理状态 `AdminInspirationFeedStatus`：enabled、间隔小时、最近尝试/成功/下次同步时间、最近错误、触发来源、各来源结果、总数、按来源计数 | `inspiration-feed.ts:37-48` |
| 公开读取 `getPublicInspirationFeed()` → `GET /public/inspirations/feed`；管理读状态 `getAdminInspirationFeed()` → `GET /admin/settings/inspiration-feed`；开关写 `updateAdminInspirationFeed({enabled})` → `PATCH …`；手动同步 `syncAdminInspirationFeed()` → `POST …/sync` | `inspiration-feed.ts:51-53`；`:55-57`；`:59-61`；`:63-65` |
| 后台行内组件 `InspirationFeedRow`：挂在功能开放面板「辅助」分组下；独立查询缓存，开关/同步不进功能开放整包保存；同步结果按来源汇总新收录数、部分失败告警 | `inspiration-feed-row.tsx:19-50`；挂载点 `feature-availability-panel.tsx:389` |
| 前台灵感大厅消费端：`pages/create/creation-inspiration-tunnel.tsx`、`pages/create/creation-inspirations.ts`、`pages/inspirations/inspiration-detail-modal.tsx`；静态目录与动态条目按 ID 去重（静态为准） | 旧仓文件清单；去重口径见后端 `internal/inspirations/service.go:1-8` |

### 1.7 旧前端状态仓与第二真源（复刻时不照搬）

| 项 | 证据 | 说明 |
| --- | --- | --- |
| `useAppearanceStore`（zustand）：外观/皮肤/Logo/SEO/应用元数据本地缓存态 | `stores/use-appearance-store.ts:42-50`；`commitPublicAppearance` `:121-125` | 旧仓后台写、前台缓存的**第二份真源**；新架构后端合同为准，不在前端另建缓存真源 |
| 皮肤应用 `applySkinTheme`、文档标题/SEO 元数据写入 | `use-appearance-store.ts:123-125,128-130` | 主题态只归 `theme-provider`；品牌元数据（title/meta）由公开读轴投影 |
| `useUserStore.setFeatures` 手动同步 | `welcome-setting.tsx:35-38`；`feature-availability-panel.tsx:11` | 旧仓病灶之一，新架构经端口注入、不手改全局态 |

---

## 2. 旧后端 HTTP 端点 / 服务 / 表（file:line）

### 2.1 路由注册位置

| 层 | 证据 |
| --- | --- |
| 组合根挂载 `/api`：`api := r.Group("/api")`；`handler.RegisterCanvasAPI(api, svc)` | 旧仓 `backend/cmd/server/main.go:111`；`:114` |
| 注册函数 `RegisterCanvasAPI(api, svc)`；外观/功能开放/公告/灵感路由依次注册 | `backend/internal/handler/api.go:12`；`:17`（Appearance）；`:18`（FeatureAvailability）；`:32`（Announcement）；`:54`（InspirationFeed） |
| 旧仓鉴权：handler 内 `currentUser(c, svc)` 取登录态；公开端点按各自合同放行（见下） | `handler/appearance.go:21,57`；`handler/announcement.go:22,35,49`；`handler/inspiration_feed.go:26,39,58` |

### 2.2 端点清单（路由 → handler → service 方法）

#### A. 站点外观 `handler/appearance.go`

| 方法 / 路径 | 鉴权 | handler 证据 | 调用 service 方法（`internal/app/`） |
| --- | --- | --- | --- |
| GET `/public/appearance` | 公开 | `appearance.go:37-45` | `Appearance()`（`app/appearance.go:157`） |
| GET `/public/appearance/assets/:slot` | 公开（Range/访问选项） | `:47-54` | `PrepareAppearanceAssetDelivery(slot, …)`（`app/appearance.go:359`） |
| GET `/public/appearance/updates/:id` | 公开 | `:35` | `PrepareUpdateAnnouncementDelivery(nil, id, …)`（`app/appearance_updates.go:188`） |
| GET `/admin/settings/appearance` | 管理员 | `:56-68` | `AdminAppearance(actor)`（`app/appearance.go:166`） |
| PATCH `/admin/settings/appearance` | 管理员（512KB 上限） | `:70-93` | `UpdateAppearance(actor, req)`（`app/appearance.go:188`） |
| DELETE `/admin/settings/appearance` | 管理员 | `:95-107` | `ResetAppearance(actor)`（`app/appearance.go:285`） |
| POST `/admin/settings/appearance/assets/:slot` | 管理员 + 上传限流 | `:109-139` | `UploadAppearanceAsset(actor, slot, file)`（`app/appearance.go:306`） |
| POST `/admin/settings/appearance/live2d` | 管理员 + 限流 | `handler/appearance_live2d.go:14` | Live2D 模型上传（同 app 层素材路径；具体方法名在旧仓 live2d 服务内，**待确认**） |
| GET `/public/appearance/live2d/:id/*file`；`/admin/settings/appearance/live2d/:id/*file` | 公开 / 管理员 | `appearance_live2d.go:70-71` | 素材投递 |
| POST `/admin/settings/appearance/avatar-bundles` | 管理员 | `handler/appearance_avatar_bundle.go:15` | Agent 形象包上传（app 层素材路径，**待确认**） |
| GET `/public/appearance/avatar/:id/*file`；`/admin/settings/appearance/avatar/:id/*file` | 公开 / 管理员 | `appearance_avatar_bundle.go:78-79` | 素材投递 |

#### B. 系统公告 `handler/announcement.go`

| 方法 / 路径 | 鉴权 | handler 证据 | 调用 service 方法（`internal/app/announcement.go`） |
| --- | --- | --- | --- |
| GET `/announcements` | 登录用户 | `announcement.go:21-33` | `UserAnnouncements(user)`（`announcement.go:199`） |
| GET `/announcements/:id/image` | 登录用户 | `:34-46` | `PrepareAnnouncementImageDelivery(user, id, …)`（`announcement.go:273`） |
| POST `/announcements/read` | 登录用户 | `:48-67` | `MarkAnnouncementsRead(user, ids)`（`announcement.go:469`） |
| GET `/admin/announcements` | 管理员 + 分页 | `:69-86` | `AdminAnnouncementPage(user, query)`（`announcement.go:45`） |
| POST `/admin/announcements` | 管理员 | `:88-105` | `CreateAnnouncement(user, req)`（`announcement.go:60`） |
| POST `/admin/announcement-images` | 管理员 + 限流 | `:107-129` | `UploadAnnouncementImage(user, file)`（`announcement.go:213`） |
| DELETE `/admin/announcement-images/:id` | 管理员 | `:131-142` | `DiscardAnnouncementImage(user, id)`（`announcement.go:236`） |
| PATCH `/admin/announcements/:id` | 管理员 | `:144-161` | `UpdateAnnouncement(user, id, req)`（`announcement.go:91`） |
| POST `/admin/announcements/:id/close` | 管理员 | `:163-175` | `CloseAnnouncement(user, id)`（`announcement.go:170`） |

#### C. 常驻通知（banner）`handler/announcement.go`

| 方法 / 路径 | 鉴权 | handler 证据 | 调用 service 方法（`internal/app/announcement.go`） |
| --- | --- | --- | --- |
| GET `/banner-announcements` | 公开 | `announcement.go:13-20` | `ActiveBannerAnnouncements()`（`announcement.go:537`） |
| GET `/admin/banner-announcements` | 管理员 + 分页 | `:177-199` | `AdminBannerAnnouncementPage(user, query)`（`announcement.go:548`） |
| POST `/admin/banner-announcements` | 管理员 | `:201-218` | `CreateBannerAnnouncement(user, req)`（`announcement.go:736`） |
| PUT `/admin/banner-announcements/:id` | 管理员 | `:220-237` | `UpdateBannerAnnouncement(user, id, req)`（`announcement.go:780`） |
| DELETE `/admin/banner-announcements/:id` | 管理员 | `:239-250` | `DeleteBannerAnnouncement(user, id)`（`announcement.go:826`） |

#### D. 功能开放 / 欢迎页 `handler/feature_availability.go`

| 方法 / 路径 | 鉴权 | handler 证据 | 调用 service 方法（`internal/app/platform_bridge.go`） |
| --- | --- | --- | --- |
| GET `/public/welcome` | 公开（no-store） | `feature_availability.go:12-20` | `FeatureAvailability()`（`platform_bridge.go:117`）→ 取 `WelcomeEnabled` |
| GET `/features` | 登录用户 | `:22-33` | `FeatureAvailability()`（`platform_bridge.go:117`） |
| GET `/admin/settings/features` | 管理员 | `:35-47` | `AdminFeatureAvailability(user)`（`platform_bridge.go:121`） |
| PATCH `/admin/settings/features` | 管理员（16KB 上限） | `:49-72` | `UpdateFeatureAvailability(user, value)`（`platform_bridge.go:125`） |
| 路由守卫 `RequireFeature(svc, feature)` | 先鉴权再判开放 | `:76-90` | `RequireFeature(feature)`（`platform_bridge.go:133`） |

#### E. 灵感上新 `handler/inspiration_feed.go`

| 方法 / 路径 | 鉴权 | handler 证据 | 调用 service 方法（`internal/app/inspiration_feed_bridge.go` → `internal/inspirations/service.go`） |
| --- | --- | --- | --- |
| GET `/public/inspirations/feed` | 公开 + IP 限流（120/分钟） | `inspiration_feed.go:14-24` | `InspirationFeed()`（`inspiration_feed_bridge.go:49`） |
| GET `/admin/settings/inspiration-feed` | 管理员 | `:25-37` | `AdminInspirationFeed(user)`（`inspiration_feed_bridge.go:53`） |
| PATCH `/admin/settings/inspiration-feed` | 管理员（4KB 上限） | `:38-56` | `UpdateInspirationFeedSettings(user, input)`（`inspiration_feed_bridge.go:57`） |
| POST `/admin/settings/inspiration-feed/sync` | 管理员 | `:57-69` | `SyncInspirationFeed(ctx, user)`（`inspiration_feed_bridge.go:61`） |

### 2.3 模型与表（旧仓 GORM 模型；表名口径见末尾"待确认"）

| 模型 | 证据 | 关键字段 |
| --- | --- | --- |
| `Announcement` | `model/models_project.go:447-461` | ID、Title、Content、ImageResourceID、Level、Pinned、Status、CreatedBy、PublishedAt、ClosedAt、CreatedAt、UpdatedAt |
| `UserAnnouncementRead` | `model/models_project.go:463-468` | ID、UserID、AnnouncementID、ReadAt；`(UserID, AnnouncementID)` 唯一索引 |
| `BannerAnnouncement` | `model/models_project.go:480-496` | ID、Title、TitleRuns（`TitleRunsJSON` 文本列编解码）、NoticeType、Link、Status、SortOrder、StartsAt、EndsAt、CreatedBy、CreatedAt、UpdatedAt |
| `BannerTitleRun` | `model/models_project.go:472-478` | Text、FontSize*、FontWeight*、FontFamily、Color |
| `InspirationFeedEntry` | `model/models_inspiration.go:7-24` | ID（`<来源>:<上游标识>`）、SourceID、Mode、Title、Description、Image、Prompt、Category、Tags、Credit、SourceURL、ContentHash、PublishedAt、FirstSeenAt、CreatedAt、UpdatedAt |
| `SystemSetting`（KV 底座） | `model/models_platform.go:21-27` | Key（主键）、ValueJSON、UpdatedBy、CreatedAt、UpdatedAt |
| 模型登记：`InspirationFeedEntry`、`Announcement`、`UserAnnouncementRead`、`BannerAnnouncement` 均在业务模型集合；`AnnouncementImageDraft` 在草稿资源集合 | `internal/database/schema.go:149,153,154,155`；`:102` |

> **表名口径（不确定 / 待确认）**：以上模型均未显式声明 `TableName()`，旧仓通过 `AutoMigrate` 建表（`internal/database/migrations.go:93,96,99`；`migrations_upstream_november.go:33`）；表名按 GORM 默认复数规则推断为 `announcements` / `user_announcement_reads` / `banner_announcements` / `inspiration_feed_entries`。**旧仓未提供对应迁移 SQL 核实表名**，复刻建表时以模型字段与索引为准，表名在迁移评审中定稿。

### 2.4 KV 键（`system_settings`）

| 业务 | 键常量 | 证据 | 说明 |
| --- | --- | --- | --- |
| 站点外观 | `appearanceSettingKey = "appearance"` | `internal/app/appearance.go:25` | 整包 JSON（含 updates/canvas/品牌/媒体/皮肤/SEO/备案/购买链接）；读 `:157`、写 `:188`、重置 `:285` |
| 功能开放 | `featureAvailabilitySettingKey = "feature_availability"` | `internal/app/platform_bridge.go:213` | 13 个前台开关 + `welcomeEnabled` |
| 灵感上新配置 | `settingKey = "inspiration_feed"` | `internal/inspirations/service.go:26` | enabled 等配置 |
| 灵感同步状态 | `stateKey = "inspiration_feed_sync"` | `internal/inspirations/service.go:27` | 最近尝试/成功/下次同步、错误、来源结果 |
| 灵感同步锁 | `lockKey = "inspiration-feed-sync"` | `internal/inspirations/service.go:28` | 多实例同步互斥（TTL 15min，`:40`） |
| 同步节奏 | `SyncInterval = 6h`；启动延迟 2min；检查间隔 10min；拉取超时 90s；同步超时 8min；Feed 缓存 TTL 5min；上限 3000 条 | `internal/inspirations/service.go:31,35-43` | 旧仓 worker 形态；新架构受 G8 约束，见 §4.4 |

---

## 3. 当前实现状态逐项对照

### 3.1 总体现状（当前仓实测）

- **后端能力包清单**：`backend/capability` = affiliate, agentgateway, assets, audit, billing, channeladmin, eventbus, generation, identity, logicalmodel, mail, payment, policysettings, protocol, provider, task；**无** appearance / announcement / banner / inspiration / welcome 包。
- **后端模块清单**：`backend/modules` = canvas, critique, drama, project, workbench；**无**站点外观 / 通知 / 灵感模块。
- **policysettings 合同现状**：`api/contract.go:19-30` 仅 `Get / Set / Snapshot` 三操作；`Setting` 行结构 `:34-43`；`Snapshot` `:49-51`；`MaxSnapshotKeys=64` `:55`；键目录常量 `:85-112`（自动退款、注册域名白名单、允许用户 S3、短信邮箱注册、工作台开关/图像/视频、任务超时/并发）；**目录中无 appearance / announcement / banner / inspiration / welcome 键**。
- **policysettings 装配现状**：`backend/assembly/slice1.go:52-55` 导入；`:204` `wirePolicysettings`；`:209-210` 挂载 `/admin/settings` 与 `/admin/settings/`；`:280-281` seed；`:315-332` store/module/surface 接线；`:342` `seedPolicysettings`。HTTP 面仅管理员 GET/PUT（`surface/http/handler.go:22` `route="/admin/settings"`；`:51-67` 鉴权后 403；`:70-89` 读；`:92-118` 写，`expected_revision` 乐观锁）；**无公开（匿名）读取面；无公告/banner/灵感路由**。
- **迁移现状**：`00002_policysettings.sql:5-11` 建 `system_settings(key, value_json, updated_by, created_at, updated_at)`；`00013_policysettings.sql:8` 加 `revision BIGINT NOT NULL DEFAULT 1`；`migrations/ownership.txt` 仅登记既有域表，**无公告/banner/已读/灵感表登记**。
- **前端能力包清单**：`web/src/capabilities` = affiliate, assets, billing, identity, payment, policysettings；**无**公告/通知/外观/灵感能力包。
- **前端功能包清单**：`web/src/features` = account, admin, affiliate, agent, assets, canvas, creation, drama, ecommerce, shortplay, skills, tasks, workbench；公告/banner/灵感/品牌外观仅在 admin 注册表占位，account/creation/canvas 无对应消费端口。
- **前端装配与主题**：`app/adapters/` 14 个适配器；`app/providers/theme-provider.tsx:41-63` 为全应用唯一主题态（mode/resolved/setTheme，light/dark/system）；`features/canvas/model/theme.ts:1-22` 只做节点类型 → token 名映射，无主题 store、无运行时状态。

### 3.2 逐项对照

| # | 旧仓功能 | 当前仓状态 | 当前仓代码证据 | 备注 / 差距 |
| --- | --- | --- | --- | --- |
| 1 | 站点品牌名 / slug / 登录页标题 / 描述 | **半实现** | admin 注册表 `registry.ts:56-62`（`APPEARANCE_FIELDS`：brandName/loginTitle/loginVideo/seo/skinTheme）；条目 `:492-504`（id `appearance`，组 F，form，B-06，port `getPolicySetting`，save `disabled: true`，**无 policyKey**）；文案 `messages/zh-CN.ts:185-186,229-231,283-285` | 表单外壳与字段就位；无后端合同、无真实读写链路；适配器 `settingToRow` 只映射 storage 三字段（见 §5.1），品牌字段会被丢弃 |
| 2 | 浅 / 深色 Logo、Logo 外框、登录页视频 / 海报 / 自动播放 | **缺失** | 注册表字段未含 logo/darkLogo/video/poster/自动播放（`registry.ts:56-62`）；前端无素材选择/上传端口；后端无素材引用与投递合同 | 旧仓素材经 appearance 专属槽位上传；新架构应复用 `assets` 能力包（资源上传/投递/删除），不在外观域另建存储 |
| 3 | 皮肤主题（多套可编辑皮肤：色板/变量/选中态） | **缺失**（且不得按旧仓形态复刻为第二套主题机制） | 后端无皮肤键/模型；前端 `theme-provider.tsx:41-63` 唯一主题态；`canvas/model/theme.ts:1-22` 仅 token 映射；注册表仅 `skinTheme` 下拉占位（`registry.ts:61`） | 旧仓 `activeSkin` 属前台品牌配置；新架构若保留皮肤定制，须落在既有 token 体系内，禁止 feature 自建主题 store / 第二套变量 / `data-theme` 并存（`AGENTS.md` §7.5 技术栈「统一设计系统 + 深浅双主题」）。是否需要皮肤编辑器，**待产品裁决** |
| 4 | 画布外观（CanvasAppearance） | **缺失** | 注册表无画布外观字段；后端无对应配置键；`features/canvas` 无外观配置端口 | 旧仓 `CanvasAppearance` 与皮肤同包存于 `appearance`；新架构归属（canvas 模块编排 or 外观配置）需按 G2/G6 裁决 |
| 5 | SEO 标题 / 描述 / 关键词、页尾版权、ICP 备案开关/编号、购买链接 | **半实现** | 注册表 `seo` 文本域占位（`registry.ts:60`；文案 `zh-CN.ts:232,233,286`）；无备案/版权/购买链接字段；后端无公开读轴投影文档 title/meta/页尾 | 公开投影（document title、meta、footer、ICP 展示）当前仓完全缺失 |
| 6 | 更新公告（挂在外观包内的站内更新通知，含图/视频素材） | **缺失** | 后端无公告模型/端点；前端无更新公告编辑器与消费端；注册表无对应条目 | 与 §3.2-7 系统公告是两条旧仓链路，复刻时需先归并合同（更新公告素材可复用 assets） |
| 7 | 系统公告：级别/置顶/状态/已读未读、图片、发布/更新/关闭、管理分页 | **缺失**（占位外壳） | 注册表条目 `registry.ts:674-686`（id `announcements`，组 G，list，B-06，port `listAnnouncements`，列 title/status/time，new `disabled: true`）；端口 `ports.ts:95`；回退空页 `unavailable-ports.ts:68`；装配层未覆盖（`admin-capability-ports.ts:117-131` 之外沿用 fallback） | 后端无 announcements / user_announcement_reads 表与 HTTP 面；前端无公告编辑器、图片上传、已读标记、前台公告中心 |
| 8 | 常驻通知（banner）：标题分段、类型、链接、启停、排序、有效期 | **缺失**（占位外壳） | 注册表条目 `registry.ts:687-698`（id `banner-announcements`，组 G，list，B-06，port `listBannerAnnouncements`，列 title/status/time）；端口 `ports.ts:96`；回退空页 `unavailable-ports.ts:69` | 后端无 banner 表与管理/公开端点；前端无 banner 编辑器（标题分段/类型/Emoji/有效期）与前台通知条 |
| 9 | 欢迎页开关（公开门禁 + 后台读写） | **半实现** | 前端 creation 端口 `CreationPorts.welcomeEnabled`（`features/creation/model/ports.ts:50`）；回退 `welcomeEnabled: () => Promise.resolve(true)`（`api/unavailable-ports.ts:36`，注释"合同未定义，外壳先按可渲染"）；后端无 `/public/welcome` 合同；admin 注册表无欢迎页开关条目 | 旧仓开关挂在功能开放 KV（`feature_availability`）；新架构可复用 policysettings 键（如 `welcome.enabled`）并补公开读轴；当前仓无接线 |
| 10 | 灵感上新：公开 Feed、管理状态/开关/手动同步、上游同步条目 | **缺失** | 后端无 inspiration 包/模块/表；前端无 inspiration 端口、注册表无灵感条目；creation 无灵感大厅消费端 | 旧仓含定时同步 worker（`internal/inspirations/service.go`）；新架构受 G8 约束，同步落地形态待裁决（见 §4.4） |
| 11 | 前台品牌外观消费端（Logo/标题/SEO/页尾/备案） | **缺失** | `features/account` 端口 `AccountPorts`（`model/ports.ts:19-39`）无品牌外观/公告订阅；偏好面板主题为只读说明（`preferences-pane.tsx:59`），通知开关 disabled（`:68,75`）；`features/creation` 无外观/灵感端口 | 登录页/导航/页尾/文档元数据的品牌投影当前仓不存在 |
| 12 | 前台公告中心 / 常驻通知条消费端 | **缺失** | 前端全局 grep 公告/banner 仅命中 admin 注册表/端口/文案与 creation `welcomeEnabled`；无 layout 级公告中心或通知条组件 | 旧仓消费端见 §1.3/§1.4；新架构消费端需对齐对应能力包公开合同 |

> 排除说明：drama / ecommerce / workbench 业务消费包与电商后台配置页不在本域缺口结论内；`features/shortplay` 的 `gap-banner.tsx` 为业务占位 UI，与常驻通知能力无关。

---

## 4. 缺口明细：Go 缺失包与子包（按 gen2 架构建议路径）

### 4.1 站点外观配置（建议二选一，评审定稿）

**方案 A（推荐，先复用 policysettings KV）**：外观整包作为一个 `json` 键落入 `system_settings`，复用既有 revision 乐观锁、审计、快照与 seed 机制。

- 复用项（不新写）：`policysettings` Store 接口、`module.go` Set/Get/Snapshot/SeedDefaults、CAS + 同事务审计、`surface/http` 管理员面、store SQL 适配、`00002/00013` 迁移。
- 缺口：
  - **键目录扩展**：`policysettings/api/contract.go:85-112` 登记外观包键（建议 `site_appearance`，`kind: json`），必要时补 `Validate` 结构校验（品牌名/Logo 槽位/URL 形状/ICP 编号等）。
  - **公开读轴合同**：当前 HTTP 面只有管理员 GET/PUT（`surface/http/handler.go:22,51-118`），缺匿名 `GET /public/site-appearance`（或 `/public/appearance`）投影；需在能力包 `api/` 定义 `PublicAppearance` DTO（DTO 留能力包 `api/`，不下沉 foundation）。
  - **装配**：`assembly/slice1.go:204-210` 补公开路由挂载；公开面鉴权放行规则与现有身份/会话机制对齐。
  - **素材**：外观 Logo/视频/海报/更新公告素材复用现有 `assets` 能力包（`backend/capability/assets`），外观配置只存资源引用；不在外观域建资源表/上传存储。

**方案 B（独立能力包 `capability/siteappearance/`）**：当外观需要独立表、独立校验规则、独立公开面且与策略 KV 语义分离时采用。建议子包结构对齐 gen2：

| 子包 | 职责 | 缺口内容 |
| --- | --- | --- |
| `api/` | 公开合同与 DTO | `PublicAppearance` / `AdminAppearance` / `UpdateAppearanceInput` / 素材槽位枚举；Store 端口（Get/Set/Reset/PrepareAssetDelivery/UploadAsset）；错误哨兵 |
| `module.go` | 规则中心 | schemaVersion、默认值、字段校验、素材引用校验、审计写入口；`New(deps Deps) (T, error)` |
| `store/` | SQL 适配 | 外观配置读写（复用 `system_settings` 或独立表）；按 `foundation/sqltext` 做方言分派；真实 SQLite 实库测试 |
| `surface/http/` | 对外投影 | 公开 GET；管理 GET/PATCH/DELETE；素材上传 POST；素材投递 GET（Range/访问选项）；错误分类映射 |
| `facade.go` | 别名/常量 | 零分支、零命名字段（`ARCHITECTURE.md:12`） |

### 4.2 系统公告（建议新能力包 `capability/announcements/`）

公告与已读记录是独立表域，**不宜塞进 policysettings KV**（旧仓即为独立模型集合，`schema.go:153-154`）。

| 子包 | 职责 | 缺口内容 |
| --- | --- | --- |
| `api/` | 合同与 DTO | `Announcement`（id/title/content/imageResourceID/level/pinned/status/createdBy/publishedAt/closedAt/时间戳）；`AnnouncementFeed`（条目 + unreadCount）；`AdminAnnouncementPage`（分页/关键词/状态）；`Create/Update/Close/MarkRead/ImageUpload/Discard` 输入；错误哨兵 |
| `module.go` | 规则中心 | 级别/状态白名单、置顶规则、已读未读统计、关闭语义、图片草稿与正式引用绑定；审计入口 |
| `store/` | SQL 适配 | 公告表 CRUD + 分页/筛选；已读表写入与 `(UserID, AnnouncementID)` 唯一约束；未读计数查询；实库测试 |
| `surface/http/` | HTTP 面 | 公开：`GET /announcements`、`POST /announcements/read`、`GET /announcements/:id/image`；管理：`GET/POST/PATCH/POST-close /admin/announcements`、`POST /admin/announcement-images`、`DELETE /admin/announcement-images/:id` |
| `facade.go` | 别名/常量 | 公告级别、状态常量 |
| 迁移 | schema 资产 | 按域前缀新建迁移（表名评审定稿；推断 `announcements`、`user_announcement_reads`，见 §2.3 待确认）；`ownership.txt` 登记 `announcements` 域表 |
| 端口/装配 | 跨域注入 | 依赖身份（actor）、审计、assets（图片资源）；`assembly/` 加薄转发端口与编译期断言（`ARCHITECTURE.md:59`）；公告消费端只走 `api/` |

### 4.3 常驻通知 banner（建议并入 `capability/announcements/` 子域，或独立 `capability/banner/`）

| 子包 / 层 | 缺口内容 |
| --- | --- |
| `api/` | `BannerAnnouncement`（title/titleRuns/noticeType/link/status/sortOrder/startsAt/endsAt/createdBy/时间戳）；`BannerTitleRun`（text/fontSize*/fontWeight*/fontFamily/color）；`Create/Update/Delete` 输入；公开活动 Banner 投影 |
| `module.go` | 类型白名单、链接形状（http(s) 外链或 `/` 站内路径）、有效期过滤、排序规则、标题分段编解码 |
| `store/` | banner 表 CRUD + 分页/状态/关键词筛选；活动条目查询（按起止时间与状态） |
| `surface/http/` | 公开 `GET /banner-announcements`；管理 `GET/POST/PUT/DELETE /admin/banner-announcements` |
| 迁移 | 表名评审定稿（推断 `banner_announcements`）；`ownership.txt` 登记 |
| 装配 | 复用 4.2 的身份/审计/assets 依赖；公开面限流可参考旧仓 IP 限流口径 |

### 4.4 灵感上新（建议新能力包 `capability/inspiration/`，同步机制待架构裁决）

| 子包 / 层 | 缺口内容 |
| --- | --- |
| `api/` | `InspirationFeedEntry`（id/sourceId/mode/title/description/image/prompt/category/tags/credit/sourceURL/contentHash/publishedAt/firstSeenAt/时间戳）；`InspirationFeed`（enabled/entries/分类映射/syncedAt）；`AdminStatus`（enabled/intervalHours/lastAttempt/lastSuccess/nextSync/lastError/trigger/sources/total/bySource）；`SettingsUpdate`；`SyncNow` 输入与结果 |
| `module.go` | 开关裁决、条目去重（ID + contentHash）、上游收录规则（旧仓仅中文正文、CC BY 4.0 来源、封面直引不下载）、分类聚合、状态汇总 |
| `store/` | 灵感条目表 CRUD + 来源/模式/收录时间筛选；同步状态读写（旧仓 KV 键 `inspiration_feed` / `inspiration_feed_sync`，新架构可落独立表或复用 policysettings，评审定稿） |
| `surface/http/` | 公开 `GET /public/inspirations/feed`；管理 `GET/PATCH /admin/settings/inspiration-feed`、`POST …/sync` |
| 同步机制（**待确认**） | G8 约束：`capability/`、`modules/` 非测试文件禁 `time.NewTicker/Tick/After/NewTimer/AfterFunc` 定时轮询循环；进度/状态经 `eventbus` 发布订阅（SSE 推送）。旧仓的 6h 周期 worker + 启动延迟 + 检查间隔不能直接照搬；可行方向：assembly maintenance job（`backend/assembly/maintenance.go` 既有模式）触发模块同步方法，或 eventbus 调度。最终形态需架构裁决 |
| 迁移 | 条目表（推断 `inspiration_feed_entries`）；`ownership.txt` 登记 |
| 装配 | 依赖 outbound Fetch 中性端口（G5：能力包 `internal/` 禁 `net/http`，出口只经注入 Fetch）、时钟、ID、eventbus；锁口径（旧仓协调器 TTL 15min）在新架构按既有并发原语实现 |

### 4.5 欢迎页开关（复用 policysettings，不新立包）

- 缺口：`policysettings` 键目录登记 `welcome.enabled`（`kind: bool`，fail-closed 读取）；补公开读轴 `GET /public/welcome` 投影 `{ welcomeEnabled }`；管理读写复用现有 `/admin/settings` 面。
- 归属：策略开关归 `policysettings`；前台门禁消费端（creation）经端口读取，不手改全局用户态。

### 4.6 后端明确不需要新建的东西

- 不新建通用 DB/存储抽象或第二套 Repository（`ARCHITECTURE.md:66`）；素材复用 `assets`。
- 不把公告/banner/灵感 DTO 下沉 `foundation/`；DTO 留各能力包 `api/`。
- 不为外观域新建主题 store / 第二套 CSS 变量体系（见 §3.2-3 与 §5.4）。

---

## 5. 前端缺失实现与后端接线缺失

### 5.1 admin 域现状（当前仓代码证据）

| 层 | 现状 | 证据 |
| --- | --- | --- |
| 注册表 | 外观条目 `appearance`（form，B-06，port `getPolicySetting`，save disabled，无 policyKey）；公告条目 `announcements`（list，B-06，port `listAnnouncements`）；常驻通知条目 `banner-announcements`（list，B-06，port `listBannerAnnouncements`）；**无灵感上新条目、无欢迎页开关条目** | `features/admin/model/configs/registry.ts:492-504`；`:674-686`；`:687-698` |
| 端口声明 | F 组 `getPolicySetting(scope)` / `savePolicySetting(scope, draft, expectedRevision?)`；G 组 `listAnnouncements()` / `listBannerAnnouncements()`；无 inspiration / welcome 端口 | `features/admin/model/ports.ts:85-90`；`:95-96` |
| 回退端口 | `getPolicySetting` → nullRow；`savePolicySetting` → `UNAVAILABLE_WRITE`；`listAnnouncements` / `listBannerAnnouncements` → 空页 | `features/admin/api/unavailable-ports.ts:63-64`；`:68-69` |
| 装配适配器 | `settingToRow` 只映射 `bucket/endpoint/cdnBaseUrl`（storage 形状）；`rowToSettingValue` 只回写 storage 三字段；`getPolicySetting(scope)` 透传 scope 为键；`savePolicySetting` 包分类错误；公告/banner 未覆盖，沿用 fallback | `app/adapters/admin-capability-ports.ts:28-42`；`:45-54`；`:94-97`；`:99-115`；`:117-131` |
| 能力包合同 | `PolicySetting`（key/value/updatedBy/createdAt/updatedAt/revision）；`PolicySettingStored`（key/revision）；错误 kind 分类；管理端口 `get(key)` / `set(key, rawJSONValue, expectedRevision?)`；HTTP 适配器 GET `/admin/settings?key=`、PUT `/admin/settings/{key}?expected_revision=N`，`credentials: 'include'` | `web/src/capabilities/policysettings/contracts.ts:20-35,38-77`；`ports.ts:19-33`；`adapter.ts:147-160`；`:162-179` |

### 5.2 前端缺失实现（按域）

**站点外观后台**
- 表单模型对齐后端外观包 DTO：品牌名/slug、登录页标题/描述、深浅 Logo 引用、Logo 外框、视频/海报引用、自动播放、SEO 三件套、页尾版权、ICP 开关/编号、购买链接；补齐注册表字段与 `policyKey`（当前外观条目无 policyKey，适配器无法定位键）。
- 素材选择/上传链路：复用 assets 能力包端口；预览（本地文件 / 资源 ID / revision 缓存破坏）；旧仓 `AssetPicker` / `LogoThemePreview` / `DraftFiles` / `FILE_RULES` 可作为交互参考，组件按当前仓 shared/ui 重写。
- 脏检查 / 离开阻断 / 重置默认 / 保存冲突（revision）交互：旧仓 `dirty` + `useBlocker` 可参考；新架构错误分类对接 policysettings conflict。
- 公开外观投影消费端：登录页/导航 Logo、站点标题与文档 title、meta description/keywords、页尾版权、ICP 展示位。

**公告后台**
- 公告列表（级别/置顶/状态/发布时间/关闭时间、关键词/状态筛选、分页）；公告编辑器（标题/内容/级别/置顶/图片上传/丢弃草稿图）；关闭动作；管理分页参数合同。
- 公告图片选择/上传/丢弃链路（复用 assets 或公告能力包自带图片端口，评审定稿）。
- 旧仓 pending-review 二次核对机制基于 sessionStorage 真源（`admin-announcement-safety.ts:1-61`）；新架构是否需要该幂等/核对流程**待产品裁决**，不照搬 sessionStorage 病灶。

**常驻通知后台**
- Banner 列表（标题/类型/状态/排序/有效期）；编辑器：标题纯文本与分段（字号/字重/字体/颜色）、通知类型、跳转链接（外链/站内路径）、启停、排序、起止时间；新建/更新/删除。
- 前台通知条：活动 Banner 拉取、有效期与状态过滤、链接跳转、标题分段渲染。

**灵感上新后台与前台**
- 管理行：开关、同步状态（最近尝试/成功/下次/错误/来源结果/总数）、手动同步、来源汇总；注册表补灵感条目。
- 前台灵感大厅：公开 Feed 拉取、条目卡片（模式/封面/标题/描述/提示词/分类/标签/署名/来源）、详情弹窗；与静态目录按 ID 去重（静态为准）的规则落地。

**欢迎页开关**
- admin 补开关条目；creation `welcomeEnabled` 端口接真实合同（当前回退恒 true，`unavailable-ports.ts:36`）；门禁裁决后未启用时前台路由落点。

### 5.3 后端接线缺失（装配 / 端口 / 迁移）

- **外观公开读轴**：policysettings 现有 HTTP 面仅管理员（`handler.go:22,51-67`），缺匿名 GET 投影；装配 `slice1.go:209-210` 需补公开路由与鉴权放行。
- **公告 / banner / 灵感能力包**：`api/` 合同、`module.go` 规则、`store/` SQL、`surface/http/` 投影、`facade.go` 别名整体缺失；迁移未建、`ownership.txt` 未登记；assembly 无端口注入与编译期断言。
- **跨域依赖**：公告/banner/灵感需引用身份（actor 校验）、审计（AppendTx）、assets（素材）、eventbus（状态推送）、outbound Fetch（灵感上游）；这些端口需在各能力包 `api/deps.go` 声明窄接口，由 assembly 注入。
- **KV 键目录**：若外观包/欢迎开关/灵感配置走 policysettings，需在 `module.go` 内置目录或 `Deps.Keys` 构造期登记；未知键当前返回 `ErrUnknownKey`（`module.go:258-261`）。
- **素材投递合同**：旧仓 appearance/announcement 各自的素材投递（Range、访问选项、缓存头）在新架构统一到 assets 能力包投影，外观/公告后端只存引用，不重复实现投递。

### 5.4 主题纪律红线（复刻外观时必须遵守）

- 全应用 token 唯一：`web/src/styles.css`（`:root` light / `.dark` dark / `@theme`），画布语义变量 `--canvas-*` 同文件（`AGENTS.md` §7.5 技术栈「统一设计系统 + 深浅双主题」）。
- 主题态只归 `app/providers/theme-provider.tsx`（light/dark/system；`theme-storage` / `theme-runtime` 分层）；禁止 feature 自建主题 store、第二套变量、组件手写主题分支、`data-theme` 与 `.dark` 并存、切主题 reload 丢画布状态。
- 旧仓皮肤编辑器产出的 `activeSkin` 是前台品牌配置，**不得让后台控件随之变色**；皮肤定制是否保留、以何种 token 内形态保留，待产品/设计裁决。

---

## 6. 优先级 / 施工顺序与复用判断

### 6.1 建议分期

| 优先级 | 范围 | 交付要点 | 复用判断 |
| --- | --- | --- | --- |
| **P0** | 站点外观配置底座 + 后台表单读写 + 公开读轴 | 外观包键入 policysettings（方案 A）或新 `siteappearance` 包（方案 B）；后台表单字段/校验/脏检查/重置；公开投影品牌名/标题/Logo/SEO/页尾/ICP；素材复用 assets | 复用 policysettings 的 KV 行、revision CAS、审计、快照、seed；复用 assets 上传/投递/删除；不新建存储抽象 |
| **P1** | 系统公告能力包（公开 feed + 已读 + 管理 CRUD + 图片） | 公告表 + 已读表；公开 `GET /announcements`、`POST /announcements/read`、图片投递；管理分页/发布/更新/关闭/图片上传丢弃；前端公告列表与编辑器；前台公告中心 | 公告是独立表域，不塞 KV；素材复用 assets；审计复用 audit 能力包；消费端对齐能力包公开合同 |
| **P1** | 常驻通知 banner 管理 + 前台通知条 | banner 表；公开活动条目；管理 CRUD；标题分段/类型/链接/排序/有效期编辑器；前台通知条渲染与跳转 | 与公告同包或独立包评审定稿；类型/链接白名单在模块层裁决 |
| **P2** | 灵感上新能力包（Feed + 状态 + 开关 + 手动同步） | 条目表；公开 Feed；管理状态/开关/同步；上游收录与去重规则；前台灵感大厅；同步机制按 G8 经 assembly maintenance job / eventbus 落地 | 配置状态可复用 policysettings 或独立表；上游 Fetch 走注入中性端口；周期 worker 形态待架构裁决 |
| **P2** | 欢迎页开关接线 | 键入 policysettings；公开读轴；admin 开关；creation 门禁消费 | 复用策略 KV；不新立包；失败 fail-closed |

### 6.2 施工顺序建议

1. **先定合同归属**：外观包走 KV 还是独立包；公告/banner/灵感表名与归属；皮肤定制是否保留。这些决定迁移目录与能力包边界，避免返工。
2. **后端先行**：能力包 `api/` 合同 → `module.go` 规则 → `store/` SQL 与实库测试 → `surface/http/` 投影 → assembly 接线与编译期断言 → 迁移与 `ownership.txt` 登记。
3. **前端对齐合同**：admin 注册表补字段/条目/端口 → 装配适配器替换 fallback → 表单/列表/编辑器/前台消费端落地；DTO 直接引用能力包合同类型，不在前端另造第二套合同。
4. **素材链路最后闭环**：外观/公告素材选择、上传、预览、丢弃、投递统一走 assets；旧仓各槽位上传端点不逐个复刻。

### 6.3 复用现有能力判断一览

| 旧仓需求 | 可复用当前仓能力 | 不可复用 / 需新建 |
| --- | --- | --- |
| 外观结构化配置读写、revision 冲突、审计、seed | `capability/policysettings`（KV 行 + CAS + 审计 + 快照） | 外观专属公开读轴、品牌字段校验、素材引用合同 |
| Logo / 视频 / 海报 / 公告图片上传与投递 | `capability/assets`（资源上传/目录/投递/删除） | 公告/banner 业务表与公告 CRUD 规则 |
| 后台操作审计 | `capability/audit`（AppendTx 同事务审计） | — |
| 身份鉴权（actor / 管理员） | `capability/identity`（鉴权端口由 assembly 注入） | 公告/banner/灵感自身授权规则 |
| 状态推送（公告/同步进度） | `capability/eventbus`（SSE 发布订阅，G8 替代轮询） | 灵感上游 Fetch 端口与同步调度 |
| 主题深浅切换 | `app/providers/theme-provider.tsx` + `styles.css` token | 不新建皮肤 store / 第二套变量；皮肤定制形态待裁决 |

---

## 附：不确定 / 待确认清单

1. **旧仓表名**：四张业务表（announcements / user_announcement_reads / banner_announcements / inspiration_feed_entries）按 GORM 默认复数推断，旧仓无迁移 SQL 核实；复刻建表时以模型字段/索引为准，表名迁移评审定稿（§2.3）。
2. **旧仓 Live2D / Avatar Bundle 服务方法签名与落库路径**：handler 证据已定位（`appearance_live2d.go:14,70-71`；`appearance_avatar_bundle.go:15,78-79`），app 层具体方法名与资源表归属未逐一核实，标"待确认"。
3. **灵感上新周期同步落地形态**：受 G8 禁定时轮询约束，旧仓 worker 不能照搬；采用 assembly maintenance job、eventbus 调度还是既有 polling roster，需架构裁决（§4.4）。
4. **皮肤主题编辑器是否保留**：旧仓多套可编辑皮肤属前台品牌配置；新架构 token 体系下是否需要皮肤定制、以何种形态落地，待产品/设计裁决；当前仓不得新建第二套主题机制。
5. **公告 pending-review 机制是否保留**：旧仓以 sessionStorage 作为"结果不确定"二次核对真源；新架构是否需要该流程及幂等口径，待产品裁决，不照搬旧仓本地存储病灶。
6. **外观配置归属 KV 还是独立包**：§4.1 方案 A/B 待评审定稿；若外观字段膨胀、需要独立表与独立规则，倾向独立 `siteappearance` 能力包。
