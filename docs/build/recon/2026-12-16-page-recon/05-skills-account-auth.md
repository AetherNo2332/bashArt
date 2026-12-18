# skills / account / auth-scene 三块页面侦察（老项目只读）

> 负责域：`skills`（技能库/工作台 + 插件中心合域）+ `account`（设置 + 推广）+ `app/auth-scene/`（登录/注册/忘记密码 + 分享页路由场景）；侦察日期 2026-12-16。
> 只读声明：全程静态阅读 `F:\Trae projects\open-ai-canvas-pr3`，未写、未 install、未 build、未跑测试、未 git 操作；新仓库只写本文件。每条结论带 `file:line` 或符号名，行号仅供追溯、符号名优先。
> 三块在同一份报告里按 8 节模板分节；每节内分 `A. skills` / `B. account` / `C. auth-scene` 三小节。eagle 素材源（`/plugins/eagle`）按派发单与简报判据归 `assets`，本域一句话带过，不展开。跨域交界只记"本域需要什么合同"。

---

## 1. 域概览与路由

### A. skills（新 feature `skills`）
- 技能库 `/skills`：`router.tsx:171`，`RequireAuth` 包裹、**无** feature 开关；入口映射 `routes/workspace-route-modules.ts:19` → `pages/skills/index.tsx:101` `SkillsPage`。
- 技能工作台 `/skills/:skillId/edit`：`router.tsx:172`，`RequireAuth`；`workspace-route-modules.ts:20` → `pages/skills/workbench/index.tsx:140` `SkillWorkbenchPage`（`:91-98` 深链预取）。
- 插件中心 `/plugins`：`router.tsx:173-180`，`RequireAuth` + `RequireFeature feature="pluginCenterEnabled"`；`workspace-route-modules.ts:21` → `pages/plugins/index.tsx:70` `PluginsPage`。
- 页族：`pages/skills/` 13 文件（列表/目录/详情/编辑/安装/Native 指南/工作台 5 件）+ `pages/plugins/` 8 文件。
- 开关来源：`useUserStore.features.pluginCenterEnabled`（`use-user-store.ts:42`，默认 `true` `:63`）。

### B. account（新 feature `account`）
- 设置 `/settings`：`router.tsx:193`，`RequireAuth`、**无** feature 开关；`workspace-route-modules.ts:24` → `pages/settings/index.tsx:57` `SettingsPage`。
- 推广 `/referral`：`router.tsx:194`，`RequireAuth`；`workspace-route-modules.ts:25` → `pages/referral/index.tsx:17` `ReferralPage`。
- 钱包 `/wallet`：`router.tsx:189-192`，`RequireAuth` 但 `element` 内为 `{null}` —— **不建页**（简报 §2.1 / backlog §2 明确），本域只登记不施工。
- 页族：`pages/settings/` 19 文件（1 主壳 + 11 分组 pane + css/校验）+ `pages/referral/` 2 文件。
- 条件可见：`channels` 受 `features.customChannelsEnabled`（`settings/index.tsx:63,82`）、`runninghub` 受插件运行时（`settings/index.tsx:64-66,83`）、`ark-assets` 受 overview（`settings/index.tsx:78-84,79`）门控。
- `/test-voice-recording`（`router.tsx:195`）按简报归 account 诊断，本域不单列。

### C. auth-scene（新 `app/auth-scene/`，路由场景 + 表单，不独立成域）
- `/login`、`/register`、`/forgot-password`：`router.tsx:125-134`，共用父路由 `element=<AuthScene/>`（`router.tsx:11,127`），全屏 deferred；`LoginPage`/`RegisterPage`/`ForgotPasswordPage` 均为 5 行壳，转 `AuthRoutePanel view="login"|"register"|"recovery"`（`pages/auth/login.tsx:3`、`register.tsx`、`forgot-password.tsx:4`、`auth-route-panel.tsx:10`）。
- 分享页 `/share/canvas/:token`：`router.tsx:135`，**公开路由**（在 `AuthenticatedWorkspaceLayout` 之外），`pages/canvas/shared.tsx:32` `SharedCanvasPage`，一句话：只读分享画布 + 登录入口（`shared.tsx:323`），场景归本域、画布渲染复用 canvas。
- 页族：`pages/auth/` 5 文件 + `components/auth/` 13 文件（面板/表单/验证码/弹窗/守卫/hydrator）。
- 双模式：后台 `authLoginMode` 决定"独立页"或"登录弹窗"（`auth-scene.tsx:25-30`），弹窗由 `AuthDialogHost` 全局挂载（`components/auth/auth-dialog-host.tsx:11-20`）。

---

## 2. 用户可见功能清单

### A. skills
**技能库（`pages/skills/index.tsx`，主路径）**
- 左侧导航：四范围 `public 技能广场 / mine 我的技能 / created 我创建的 / favorites 我的收藏`（`index.tsx:74-79,502-504`），各范围条数（`index.tsx:198-212`）；广场分类 rail（含策展根/子分类、`__uncategorized__`，`:506-536`）或个人分类 rail（新建/删除分类、`:537-592`）。切范围清空分类筛选（`:145-151`）。
- 结果区：标题+计数（`:606-607`）、搜索（防抖 250ms `:109,627-638`）、排序（最多加入/最新/更新 `:91-95,639-648`）、分页 20/40/80（`:652-662`）；操作「技能转换指南 / 按行业推荐 / 安装技能」（`:615-623`）。
- 技能卡（`:432-453,800-943`）：字形 tile + 名称（伸展点击区开详情）、作者行、分类 chip 或分类选择器、私有锁标；两行简介；底部收藏数（Heart，`likeCount`）+ 加入数（`addedCount`）；右上角常显加入开关（已加入对勾/未加入加号）；owner 显示"我的"与编辑/删除；more 菜单（详情/工作台/编辑/删除/加入移除）。
- 详情弹窗 `SkillDetailModal`（`skill-detail-drawer.tsx:18-167`）：82vw/82vh 全屏弹层，左侧文件树（SKILL.md 置顶 `:43`、路径过滤 `:80-83`），右侧 Markdown 预览/源码 Segmented（`:153`）、内部相对路径跳转（`:228-254,299-315`）、图片/视频/音频原文件预览（`:171-175`）、frontmatter 面板（`:185-226`）；头部动作 同步/技能信息/编辑/工作台/收藏/加入（`:109-119`）。
- 安装弹窗 `SkillInstallModal`（`skill-install-modal.tsx:54-302`）：三模式 Segmented Markdown/ZIP/GitHub（`:24-52,181-191`）；ZIP 上传后预览识别（含多技能合集，`:68-90,239-272`）、GitHub url/ref/subdir + 自动同步（`:194-214,294-298`）；20MB 限制（`:222-228`）；分类/公开状态字段（`:286-293`）；"从空白创建单文件技能"（`:158`）。
- 编辑抽屉 `SkillEditorDrawer`（`skill-editor-drawer.tsx`）：名称/分类/简介/技能指令（markdown → SKILL.md，`:181-215`）、展示媒体列表（`:249-279`）、补充信息（`:279`）、AI 生成草稿 `generateSkillDraft`（`:118`）。
- 个人分类管理：新建（name ≤64、个人/平台范围、admin 才可选平台，`:369-410,667-742`）、归类到分类（`:412-424`）、删除仅解除关联（`:391-410`）。
- 策展/推荐：`useSkillCuration`（`index.tsx:71,102`）、行业推荐弹窗（`:770-779`）、Native 转换指南（`:769`）。
- 边缘：范围计数独立于搜索/分类（`:198-212`）；详情/安装/写入后刷新计数与列表（`:303-346`）。

**技能工作台（`pages/skills/workbench/index.tsx`，主路径）**
- VS Code 式 IDE：可拖拽宽度资源管理器（180–520px、localStorage 记忆 `:66-97,645-668`）、预览/固定标签页（单击预览、双击固定、中键关闭 `:335-364,819-862`）、Markdown 编辑/分栏/预览三态（`:896-908,919-935`）、底部状态栏（行/列/字节/编码/缩进/语言 `:997-1021`）。
- 文件操作：新建文件/文件夹、重命名、删除、路径校验/冲突检测（`:399-466`）、单文件放弃修改（`:468-477`）、全部放弃（`:488-498`）。
- 保存：基线 vs 工作副本 diff → `buildSaveOperations` 批量提交，带 `baseVersionId` 乐观并发（`:500-560`）；版本冲突弹「重新加载」（`:543-552`）。
- 快捷键 Ctrl/⌘+S 保存、+P 快速打开、+B 资源管理器（`:565-584`）；未保存离开保护 `useBlocker` + beforeunload（`:586-614`）。
- 只读模式：GitHub 来源/非 owner 只能浏览、可"加入我的技能"/"同步"（`:183-184,742-766,616-643`）；内置技能保存生成新版本提示（`:767-772`）。

**插件中心（`pages/plugins/index.tsx`，主路径）**
- 左侧分类：全部/文本协议/图片协议/视频协议/音频协议/支付协议/应用插件，带计数（`plugins/index.tsx:62-68,243-281,179-189`）。
- 工具行：搜索 + 状态筛选（全部/已启用/已停用）+ 来源筛选（全部/可信）+ 刷新 + admin 跳后台（`:283-322`）。
- 插件卡网格：图标 tile、名称/版本、来源标签（系统/官方/自定义）、可信标、贡献类型/接入位置/能力标签、发布/更新日期；状态灯 + 启用 Switch（`disabled=!canToggle`，带 `blockedReason` title）、设置按钮、错误横幅（`:324-462,445-449`）。
- 插件设置弹窗：按 manifest 字段动态渲染；Eagle（本地 API 地址/自动归档/写入文件夹，`:510-557`）、Prompt Optimizer 说明（`:558-562`）、RunningHub 跳 `/settings?section=runninghub`（`:563-576`）、通用权限/接入位置展示（`:587-596`）。
- 非 admin 且 `systemPluginsVisibleToUsers=false` 时仅显示官方应用插件（`:145-146,180`）。
- **eagle 一句带过**：`/plugins/eagle` 是 Eagle 作为外部素材源的浏览/写入页（`pages/plugins/eagle.tsx:19-30,53-83`），归 `assets` 域，本施工单不展开。

### B. account
**设置主壳（`pages/settings/index.tsx`）**：左侧四组导航（general/creation/integrations/support）+ 11 个分组，深链 `?section=`、保存返回 `?continue=1`（`settings/index.tsx:30-51,109-133,225-264`）；
- `profile` 个人资料（`profile-pane.tsx:20-45`）：头像上传/裁剪/预设（`profile-pane.tsx:114-197`）、改邮箱（邮箱码 + 当前密码 `:20,26`）、改密码（`:25`）、通知设置（`getNotificationSettings/updateNotificationSettings` `:22`）、第三方重绑定 `profileLinuxDOReauthURL`（`:29`）。
- `preferences` 偏好（`preferences-pane.tsx:20-135`）：主题（只读展示暗色）、界面语言（`switchLocale`，`:57-75`）、生成完成通知/提示音（`:87-104`）、画布默认生成张数（`:116-130`）；Agent 输出偏好语言/语气/详略/格式（`agent-shared-preferences-pane.tsx:18-28`）随本组渲染（`settings/index.tsx:164-169`）。
- `models` 模型默认（`model-default-grid.tsx:35-49,83-88`）：按能力分组单选网格，展示系统/自定义范围与计价单位（token/秒/次）。
- `prompts` 提示词偏好（`prompt-preferences-pane.tsx:37-150`）：读取/切换/保存/重置自定义提示词模板，失败 Callout + 空态。
- `agent-memory` Agent 记忆（`agent-memory-pane.tsx:77-120,139-174`）：容量上限校验、编辑/新增/删除条目、修订历史与撤销。
- `channels` 自定义渠道（`channel-settings-pane.tsx:66-166`）：新增/拉取模型/连接校验、批量拉取、`secretKeyProtocolIds` 校验（`settings/index.tsx:10,75-76,118-123`）；关闭自定义渠道时整组隐藏（`settings/index.tsx:82`）。
- `runninghub` 工作流（`runninghub-settings-pane.tsx:113-206`）：API Key + workflow/app id → 拉取字段映射与 JSON 编辑。
- `storage` OSS 存储（`settings/index.tsx:193-199` → `UserOSSSettingsForm`）。
- `ark-assets` 方舟资产（`ark-assets-pane.tsx:43-49,80-98,140-200`）：按 kind 分组列表、processing 时 6s 轮询、搜索、认证组管理；不可见时入口隐藏。
- `feedbacks` 反馈收件箱（`feedback-inbox-pane.tsx:22-107`）：我的反馈列表（进行中/归档筛选、类型标签、视频预览、提交入口）。
- `diagnostics` 诊断（`diagnostics-panel.tsx:19-60,62-164`）：时间窗（15m/30m/1h/24h）、客户端事件/任务/API 调用计数预览、问题描述（≤1000）→ 导出/下载诊断包（脱敏说明 `:75-83`）。

**推广中心（`pages/referral/index.tsx`，主路径）**：推广链接+推广码复制、返佣比例说明（`:72-87`）；四项统计（邀请注册/已充值用户/邀请充值金额/累计返佣积分 `:88-93`）；邀请/返佣双 Tab 记录 + 分页（`:96-145`）；入口不可见或 403 直接跳回首页（`:27-30`）。

### C. auth-scene
- **登录/注册一体表单**（`auth-login-form.tsx:26-30,95-138`）：密码登录 + 短信/邮箱/双通道验证码 Tab（方法来自后台策略 `:52-60`）；账号不存在时原地补注册（确认密码/邮箱/验证码/协议，`account_not_registered` → `startRegistration` `:95-109,112-138`）；首用户/允许注册/邮箱必填/验证码必填等策略分支（`:54-65`）；服务协议标题与内容来自后台配置（`auth-form-parts.tsx:95-100`）；429 限流倒计时（`:132`）；Linux.do / OIDC 第三方登录按钮（`:286-303`）；推广码会话缓存（`:47-48`）。
- **忘记密码**（`auth-recovery-form.tsx:12-81`）：两阶段 request（邮箱 → 发码 60s 倒计时）/ reset（邮箱码 + 两次新密码 ≥8 + 重发），错误/禁用态。
- **验证码字段**（`verification-fields.tsx:8-121`）：+86 固定前缀手机号、邮箱/双通道输入、6 位数字码、倒计时与 `retryAfter`、目标未填时按钮禁用。
- **双栏 AuthScene 外观**（`pages/auth/auth-scene.tsx:76-151`）：左品牌影片区（视频/海报/标题/描述，`:79-125`）+ 右表单区（max-w 460，`:127-148`），响应式 `lg:grid-cols-[minmax(0,1.32fr)_minmax(520px,1fr)]`（`:78`）；顶部语言菜单/返回首页、底部合规 footer（`:128-134,147`）。
- **登录弹窗**（`auth-dialog.tsx:27-95`）：左侧品牌舞台（4 项能力：drama/ecommerce/canvas/agent，`:12-16,80-92`）+ 右侧共用 `AuthPanel variant="dialog"`。
- **会话与守卫**：`RequireAuth`（`require-auth.tsx:10-28`）未登录按模式开弹窗或跳登录；`RequireFeature`（`require-feature.tsx:23-80`）按 `features` 开关拦截；`AuthSessionHydrator`（`auth-session-hydrator.tsx:11-13`）启动时水合会话；登录成功后 `applyUserSession(getAuthSession())`（`auth-login-form.tsx:73-78`）。
- **分享页**（`shared.tsx`）：公开只读画布——顶部"只读分享"角标 + 登录入口（`:314-328`）、节点/连线渲染（`:330-441`）、所有编辑/生成/下载动作统一 `unauthorized()` 提示（`:56,450-489,498-512`）、右键仅"查看信息/添加临时节点（刷新即失）"（`:230-247,517-544`）、加载失败空态（`:295-310`）。

---

## 3. 代码地图

### A. skills
```
router.tsx:171-180 / workspace-route-modules.ts:19-22
 ├─ skills/index.tsx:101 ── SkillCard:800 / SkillDetailModal(skill-detail-drawer.tsx:18)
 │    ├─ SkillInstallModal(skill-install-modal.tsx:54) / SkillEditorDrawer(skill-editor-drawer.tsx:25)
 │    ├─ skill-catalog.ts:4-73（分类/字形/accent/计数格式化）
 │    └─ lib/skills/skill-curation-browser.tsx（useSkillCuration，index.tsx:71）
 ├─ workbench/index.tsx:140 ── SkillWorkbenchExplorer / SkillCodeEditor / SkillQuickOpen（:39-41）
 │    └─ lib/skills/skill-workbench-model.ts（buildFileTree/buildSaveOperations/路径校验，index.tsx:13-36）
 └─ plugins/index.tsx:70 ── lib/plugins/plugin-registry.ts + builtin（:10-14）
      └─ plugin-documentation-modals.tsx（PluginDetailsModal）
store：use-user-store.ts:34-53（FeatureAvailability）/ use-plugin-store.ts:28-69（localForage persist 安装配置）
services：services/api/skills.ts:225-360（listSkills/getSkill/install*/saveSkillFiles/syncSkill 等）
         services/api/plugins.ts:39-68（fetchPlugins/setUserPluginEnabled）/ skill-curation.ts / services/api/eagle.ts
```
> 跨域：插件中心 `RUNNINGHUB_PLUGIN_ID` 跳 `/settings?section=runninghub`（`plugins/index.tsx:563-576`）只记一句依赖 account 的设置深链；eagle 素材源归 assets。

### B. account
```
router.tsx:189-194 / workspace-route-modules.ts:24-25
 ├─ settings/index.tsx:57 ── 11 panes（:135-210）：profile-pane / preferences-pane /
 │    model-default-grid / prompt-preferences-pane / agent-memory-pane / channel-settings-pane /
 │    runninghub-settings-pane / UserOSSSettingsForm / ark-assets-pane / feedback-inbox-pane / diagnostics-panel
 │    └─ use-user-store.ts:34-53（features 门控）+ use-plugin-store.ts:13（runtimeStatuses）
 └─ referral/index.tsx:17 ── services/api/referral.ts:45-53
store：use-config-store.ts:86-133（scoped localStorage persist，模型/渠道/RunningHub 配置）
      use-notification-preferences-store.ts:14-30（本设备偏好）/ use-user-store.ts:91-114（用户/限额/功能）
services：api/profile.ts:15-29、api/auth.ts:459-539（settings/session/channels/prompt-prefs）、
         api/email.ts（通知设置）、api/ark-portraits.ts、api/feedback.ts、api/runninghub.ts、
         api/referral.ts:45-53、services/diagnostics/diagnostics-api.ts:7
```
> 跨域：ARK 资产概览与 assets 共享 `arkPortraitOverviewQueryKey`（`settings/index.tsx:27,78`），只记依赖 assets 的 ARK 合同；诊断依赖 task 数据（`diagnostics-panel.tsx:7,120`），只记依赖 tasks 合同。

### C. auth-scene
```
router.tsx:125-135（AuthScene 父路由 + 公开分享路由）
 ├─ auth-scene.tsx:25-30（模式分流）→ AuthPageScene:52-151 / AuthDialogRedirect:32-50
 ├─ pages/auth/auth-route-panel.tsx:10-30 → components/auth/auth-panel.tsx:22-44
 │    ├─ auth-login-form.tsx:30（登录/注册一体）→ verification-fields.tsx:8
 │    └─ auth-recovery-form.tsx:12（忘记密码）
 ├─ auth-dialog.tsx:27-95（弹窗双栏）+ auth-dialog-host.tsx:11-20（全局挂载）
 └─ lib/auth-entry.ts（authPageURL/authViewFromPath/next/ref 安全处理）
    + hooks/use-auth-entry.ts（useAuthLoginMode/useAuthSettings）
stores：use-user-store.ts:91-114（会话用户）/ use-auth-settings-store.ts:22-47（公开登录配置，inflight 去重）
      use-auth-dialog-store.ts:16-23（弹窗 open/view/next）
services：api/auth.ts:439-539（AuthSettings/login/OIDC/LinuxDO/session/settings）、
         api/verification.ts:4-39（startVerification/loginVerification）、api/profile.ts
分享页 pages/canvas/shared.tsx:32-638 → services/api/canvas-share.ts:25（getPublicCanvasShare）
                                      + AuthLoginLink（components/auth/auth-login-link.tsx）
```

---

## 4. 外观与交互规格（可测断言）

### A. skills
- 技能库断言：范围 rail 4 项 + 计数；切范围后 `tag/platformCategory/libraryCategoryId` 全部回 "all/空"（`index.tsx:145-151`）；加载时 8 个骨架（`index.tsx:945-952`）；错误态 `WorkspaceErrorState compact + 重试`（`:459`）；空态按 scope 给不同标题/动作（`:465-482`）。
- 技能卡断言：`article.skill-tile[data-accent]`（`index.tsx:841`）、`likeCount` 用 `formatSkillCount` compact（`:892`）、加入按钮 `aria-pressed=skill.isAdded` 且 owner 不渲染（`:925-940`）；次要操作 hover/focus-within 显示、触屏常显（`:899-901` 注释）。
- 详情弹层断言：`width=82vw` + body `height:100%`（`skill-detail-drawer.tsx:90-97`）；文件树 SKILL.md 默认选中（`:43`）；Markdown 内部链接仅当目标在 `filePaths` 内才拦截跳转（`:230-235`）。
- 工作台断言：资源管理器宽度范围 180–520 且 `localStorage` 按 `getActiveUserScope()` 隔离持久化（`workbench/index.tsx:66-97`）；`pendingCount>0` 时 save 按钮启用且状态栏显示"N 处未保存修改"（`:694,729-737,997-1001`）；保存走 `baseVersionId` 乐观并发，冲突仅弹"重新加载"（`:543-552`）。
- 外观映射：全部 AntD `Input/Select/Switch/Dropdown/Modal/Tree` → 新项目 `shared/ui/{input,select,switch,dropdown,dialog,segmented}`（`shared/ui` 现有 11 个原语）；token 用 `styles.css` + 深浅双主题，禁引 AntD/第二套主题。

### B. account
- 布局断言：`.settings-layout` 左 nav + 右 `.settings-scroll`，分组用 `role=group` + `aria-labelledby`（`settings/index.tsx:225-264,233`）；深链 `?section=` 命中才高亮，非法/不可用回落到 profile（`:90-96`）。
- 门控断言：`channels` 隐藏当 `!customChannelsEnabled`（`:82`）、`runninghub` 隐藏当插件未启用（`:64-66,83`）、`ark-assets` 隐藏直到 overview.enabled（`:78-84`）。
- 完成校验断言：`finishConfig` 先校验渠道 secretKey、再校验至少一条 ready 渠道或 RunningHub workflow，失败选中对应分组并 `focusInvalidChannelField`（`settings/index.tsx:117-133`）。
- 偏好表单断言：主题只读展示暗色（旧项目锁暗色，新项目用现有 light/dark/system provider）；语言下拉来自 `SUPPORTED_LOCALES`（`preferences-pane.tsx:61-75`）——**新项目只保留 zh-CN/en-US 且无 reload**；生成通知/声音开关（`:87-104`）。
- 诊断断言：时间窗 4 档、客户端事件上限 500、任务/API 计数来自 preview（`:99-127`）、描述 ≤1000（`:143`）、导出后显示 bundleId（`:151-156`）。
- 推广断言：`referralAvailable=false` 或 403 直接 `<Navigate to="/">`（`referral/index.tsx:27-30`）；记录 Tab 用 `SegmentedControl`（`:97-109`）。

### C. auth-scene
- 双栏断言：`auth-scene` 为 `h-dvh`，`lg:grid-cols-[minmax(0,1.32fr)_minmax(520px,1fr)]`，左 hero 最小高 250/320px、右表单 min-h 660px（`auth-scene.tsx:77-79,127`）；`lg` 以下纵向堆叠。
- 影片断言：无视频时回退海报、海报失败再回退纯色（`auth-scene.tsx:80-96`）；`prefers-reduced-motion` 下不自动播放（`:55,61`）；手动播放按钮 disabled 当无视频或已在播（`:104-113`）。
- 表单断言：登录 Tab 来自 `verificationMethods(settings,"login")` + password（登录方式验证码优先，`auth-login-form.tsx:52-53`）；密码登录返回 `account_not_registered` 即原地进入补注册且账号输入框 locked（`:95-109,209-211`）；未勾协议或注册验证码缺失时主按钮 disabled（`:282-284`）；429 倒计时期间禁止提交（`:140-143`）。
- 错误横幅断言：`AuthNotice` 四种语气/场景——首用户蓝提示、补注册蓝提示、配置读取失败 amber + "重新读取"、无验证码方式 amber、找回密码邮箱禁用 amber（`auth-login-form.tsx:158-184,auth-recovery-form.tsx:95`），统一 `data-tone` + `role` 语义（`auth-form-parts.tsx:22-28`）。
- 分享页断言：公开路由无需登录（router.tsx:135）；顶栏"只读分享"角标 + 登录按钮（`shared.tsx:314-328`）；任何编辑/生成/保存/下载动作触发 `unauthorized()` 文案（`:56,450-489`）；临时节点带 `shared-` 前缀且提示"刷新后消失"（`:230-247`）；链接失效显示空态（`:295-310`）。

---

## 5. 新架构落位建议

### A. `features/skills`（六层）
- `ui/`：`SkillCatalogPage`（范围 rail + 结果网格 + 搜索排序分页）、`SkillCard`、`SkillDetailModal`、`SkillInstallModal`、`SkillEditorDrawer`、`SkillWorkbench`（IDE 壳 + Explorer + CodeEditor + QuickOpen）、`PluginCenterPage`（分类侧栏 + 插件卡 + 设置弹窗）——只依赖本域 hooks/model/messages + shared/ui。
- `hooks/`：`useSkillList`（范围/分类/搜索/分页/计数）、`useSkillFileTree`、`useSkillSave`（乐观并发）、`usePluginToggle`、`useSkillCuration`。
- `model/`：`Skill`/`SkillScope`/`SkillSort`/`SkillPackageFile`/`SkillLibraryCategory`/`PluginManifest`/`PluginState` 纯类型 + 分类/accent/字形/计数格式化（`skill-catalog.ts:4-73` 迁此处，去 `translate()`，改共置 messages）；保持纯、不 import React/API。
- `api/`（端口边）：声明 skill 目录/详情/文件/安装/保存/同步、plugin 列表/开关/配置端口 interface；wire 适配落 `services/api/`；IO 由 `app/` 注入。
- `messages/{zh-CN,en-US}.ts`：中文硬编码串（`"技能库"/"安装技能"/"保存（N）"` 等，`index.tsx:498,621` 等）改为共置文案。
- `index.ts` 门面只导出窄接口；页面装配 `app/routes` 只编排 `RequireAuth` + Suspense + 布局槽位，不塞业务规则。
- 技能执行/文件读写能力依赖 `capability/skills`、`tools`（B-05）→ **前端先做外壳 + disabled 占位 + 缺口文案**，不走本地假数据提交链路。
- 复用 `shared/ui`：button/input/select/switch/segmented/dialog/dropdown/tooltip/tag/popover/input-number + `styles.css` token；`PluginCenter` 的错误横幅用统一 notice token，禁第二套主题。

### B. `features/account`（六层）
- `ui/`：`SettingsPage`（分组 nav + pane 容器）、11 个 pane（Profile/Preferences/ModelDefaults/PromptPreferences/AgentMemory/Channels/RunningHub/Storage/ArkAssets/Feedback/Diagnostics）、`ReferralPage`；配置真源语义：**协议下发即事实源**——config/channels/features/protocol 以后端快照为准，前端 store 仅缓存投影。
- `hooks/`：`useSettingsSection`（深链 + 门控）、`useProfile`、`useModelDefaults`、`useChannels`、`useReferral`、`useDiagnostics`。
- `model/`：`AiConfig`/`ModelChannel`/`FeatureAvailability`/`ReferralOverview`/`ArkPortraitGroup`/`DiagnosticBundle` 纯类型 + 校验规则（`profile-validation.ts`、`channelValidationError`）；不 import React/hooks/API。
- `api/`（端口边）：profile/settings/verification/channels/referral/ark/feedback/diagnostics/runninghub 端口 interface；wire 落 `services/api/`。
- `messages/`：现有 `account.settings.*`/`settings.*`/`settings.groups.*` 键（老项目 `settings/index.tsx:35-50` 已按 i18n 组织）迁为共置 2 语言。
- `index.ts` 门面；页面装配只做编排。
- **可真接**（有 capability）：登录资料/头像/改密/改邮箱（`identity` avatar/credentials + `services/api/profile.ts:15-29`）、功能开关与协议策略（`policysettings` snapshot）、额度/推广返佣（`billing` order/referral/pricing，`referral.ts:45-53`）——这些是"协议下发即事实源"的落点。
- **先占位**：自定义渠道拉模型/模型目录（`generation`/`logicalmodel`/`provider` 缺，B-03/B-06）、诊断任务数据（`task` 缺，B-04）、Feedback 提交/收件箱（无对应 capability module，B-06）、ARK 认证配置（admin 面仍未建，B-06）。

### C. `app/auth-scene/`（路由场景 + 表单，不独立成域）
- 场景装配：`AuthScene`（模式分流/双栏外壳）、`AuthRoutePanel`（页面视图切换/next）、`AuthDialogHost`（全局弹窗）、`SharedCanvasRoute`（公开分享页）。
- 表单 `ui/`：`AuthPanel`、`AuthLoginForm`（含补注册）、`AuthRecoveryForm`、`VerificationFields`、`AuthNotice`/`AuthTabs`/`AuthAgreementDialog`——共用一套，页面/弹窗只换外壳（`auth-panel.tsx:22-44`）。
- 状态：`use-user-store`（会话，迁 TanStack Query + 装配层会话 provider）、`use-auth-settings-store`（公开登录配置，inflight 去重 `:16-46`）→ 新项目用 Query key 带 `scope`；`use-auth-dialog-store` 为跨 feature UI 态保留 Zustand；三者不互换。
- 外观：全部映射到 `shared/ui` + `styles.css` token + 深浅双主题；`motion/react`/AntD 动画改 CSS 过渡，遵守 reduced-motion；不建独立 `auth` feature、不建第二套主题 store。
- 分享页画布渲染复用 `features/canvas` 只读视图；`app/routes` 声明公开路由（不进 `AuthenticatedWorkspaceLayout`），GET 分享合同端口由 `app/` 注入。

---

## 6. 后端依赖标注（本次不接线）

### A. skills
- 纯前端可独立实现：范围/分类/搜索/排序/分页骨架、技能卡外观、详情弹层壳、工作台 IDE 布局/快捷键/脏检查（纯本地 UI 态）、插件中心分类侧栏与卡片外观。
- 需后端合同：`skills` 目录/详情/文件树/文件读取/安装（Markdown/ZIP/GitHub）/保存/同步（现 `services/api/skills.ts:225-360` 是老合同，新后端无）、`plugins` 列表/开关/配置（B-06）、策展/推荐（B-06）。
- 先 disabled 占位：**技能执行与全部依赖 `capability/skills`+`tools` 的能力（B-05，后端确认不存在）**——技能库数据、工作台文件读写/保存、插件中心真开关、agent 工具调用；前端做外壳 + disabled + "技能能力后端待接入"文案，不造本地假数据提交链路。对齐 B-05/B-06。

### B. account
- 纯前端可独立实现：设置分组布局/深链/门控、偏好本机开关（通知声音，localStorage 语义）、诊断时间窗与描述输入、推广页骨架。
- 需后端合同：**已有 capability 可真接**——登录资料/头像/改密/改邮箱（`identity` 已含 `oauth/session/credentials/avatar/scopeauthz/verification`，`backend/capability/identity/{avatar,credentials,session,oauth,scopeauthz,verification}/`）、功能开关与协议策略（`policysettings/snapshot/snapshot.go`）、额度/推广返佣统计与记录（`billing/referral/referral.go`、`billing/{pricing,order,payment}/`）。这些合同新后端已具备，前端可按 wire 适配真接。
- 先 disabled 占位：模型默认/渠道拉模型（依赖 `generation`/`logicalmodel`/`provider`，B-03）、诊断导出的任务/API 明细（`task`/`audit` 明细未对齐，B-04）、反馈提交/收件箱（无 module，B-06）、ARK 资产认证（admin 面缺，B-06）、RunningHub workflow 拉取（provider，B-03）。对齐 B-03/B-04/B-06。

### C. auth-scene
- 纯前端可独立实现：双栏 AuthScene 外观、登录/注册一体表单的布局/字段/校验切换、补注册原地流程 UI、忘记密码两阶段 UI、验证码倒计时、协议弹窗渲染、分享页只读画布外观与 `unauthorized()` 提示。
- 需后端合同：**已有 capability 可真接**——登录/注册/会话/OIDC/Linux.do、验证码下发/校验、找回密码、头像与凭据（`identity` 的 `oauth/internal/oauth.go`/`oidc.go`、`session/session.go`、`credentials/credentials.go`、`verification/verification.go`、`surface/http/handler.go` 含 `oauth_flow_test`/`register_flow_test`）；登录方式/注册开关/协议配置（`policysettings` 可承载 AuthSettings）；推广码归属（`billing/referral`）。
- 先 disabled 占位：分享页 `getPublicCanvasShare(token)` 依赖 canvas 分享合同与 B-01/B-02（canvas 三端口/eventbus 未实现）——**渲染外壳先做，数据接口按端口注入，后端合同到位再接**；OIDC/Linux.do 具体 provider 列表需 identity 配置下发（已有 `oauth/providers.go` 可接）。对齐 B-01/B-02/B-06。

---

## 7. 风险与避坑

- **account 的第二份真源（最高风险）**：老项目 `useConfigStore`（`use-config-store.ts:86-127`，scoped localStorage persist）与 `useUserStore.features`（`:34-53`）是前端本地配置副本，另有 `use-plugin-store`（localForage）与 `use-notification-preferences-store`（localStorage）；新架构"配置真源 = 协议下发即事实源"，若照搬多份 persist 会与后端快照漂移。做法：后端协议/会话快照为唯一真源，前端 store 只作 Query 缓存投影；本机偏好（通知声音/主题/布局）才允许 localStorage，且按 scope 隔离（老项目已按 `getActiveUserScope()` 分键，`workbench/index.tsx:72-78`）。
- **auth 双 store / 双模式**：`use-auth-settings-store`（公开配置）+ `use-auth-dialog-store`（弹窗 UI 态）+ `use-user-store`（会话）职责不同易混；登录又有"独立页 vs 弹窗"双模式（`auth-scene.tsx:25-30`）。做法：会话走 Query + provider，公开配置走带 scope 的 Query key，弹窗态保留一个 Zustand；两种外壳共用 `AuthPanel`，禁复制表单（`auth-panel.tsx:21` 已验证共用可行）。
- **单文件多职能**：`pages/skills/workbench/index.tsx` 1051 行，含 IO/全局监听/状态仓/快捷键/离开保护/JSX（`useBlocker` `:588`、`window.addEventListener` `:582,592`）；`pages/skills/index.tsx` 953 行含 store 式 useState 集合 + 卡片 JSX。新架构按 §2.2 拆 ui/hooks/model/api，一文件一职能，页面装配只编排。
- **跨域深层 import**：老项目 `pages/plugins/index.tsx:571` 直跳 `/settings?section=runninghub`、`pages/settings/index.tsx:78` 依赖 ARK overview、`pages/canvas/shared.tsx:25` 依赖 `canvas-share`；新项目一律走门面边（兄弟 feature `index.ts` 纯类型/DTO）+ 端口边（IO 由 `app/` 注入），capability 之间禁止直接 import。
- **外观双套**：老项目大量 AntD（`Form/Input/Modal/Tree/Upload/Switch`）与自建 `components/ui/base/*`、`components/ui/*` 混用；新项目禁引 AntD、禁第二套主题，统一 `shared/ui` + token（`styles.css` 已有 light/dark/`@theme`）。
- **i18n**：老项目 6 语言 + reload（`preferences-pane.tsx:61-75` 用 `SUPPORTED_LOCALES`/`switchLocale`），新项目只 2 语言 zh-CN/en-US 且无 reload；`skill-catalog.ts:1,8` 模块级 `translate()` 需改为共置 messages。
- **wallet 空路由**：`/wallet` element=null（router.tsx:189-192）不建页，额度展示并入 account 设置/推广，避免误排空页工单。

---

## 8. 证据索引（符号名优先，行号仅追溯）

- 路由：`router.tsx:125-135`（auth + 分享）、`:171-194`（skills/plugins/wallet/settings/referral）；`routes/workspace-route-modules.ts:19-25`；`require-auth.tsx:10-28`、`require-feature.tsx:23-80`。
- skills：`pages/skills/index.tsx:74-79,101,145-151,432-453,800-943,945-952`；`skill-catalog.ts:4-73`；`skill-detail-drawer.tsx:18-167,228-254`；`skill-install-modal.tsx:24-52,54-302`；`skill-editor-drawer.tsx:118,181-215`；`workbench/index.tsx:66-97,140,337-364,500-560,565-614,819-862,997-1021`；`services/api/skills.ts:225-360`。
- plugins：`pages/plugins/index.tsx:62-68,70,145-146,179-189,283-322,324-462,510-596`；`services/api/plugins.ts:39-68`；`stores/use-plugin-store.ts:28-79`；eagle `pages/plugins/eagle.tsx:19-30`（归 assets，一句带过）。
- account：`pages/settings/index.tsx:30-51,57,64-96,109-133,135-210,225-264`；`preferences-pane.tsx:20-135`；`profile-pane.tsx:20-45,114-197`；`model-default-grid.tsx:35-88`；`channel-settings-pane.tsx:66-166`；`ark-assets-pane.tsx:43-49,80-98`；`diagnostics-panel.tsx:19-60,62-164`；`feedback-inbox-pane.tsx:22-107`；`agent-memory-pane.tsx:77-174`；`prompt-preferences-pane.tsx:37-150`；`runninghub-settings-pane.tsx:113-206`；`pages/referral/index.tsx:17-30,72-145`；`services/api/referral.ts:45-53`；`stores/use-config-store.ts:86-133`、`use-notification-preferences-store.ts:14-30`。
- auth-scene：`pages/auth/auth-scene.tsx:25-30,52-151`；`auth-route-panel.tsx:10-30`；`components/auth/auth-panel.tsx:22-44`、`auth-login-form.tsx:26-30,52-65,95-138,158-184,282-303`、`auth-recovery-form.tsx:12-81`、`verification-fields.tsx:8-121`、`auth-form-parts.tsx:22-28,95-100`、`auth-dialog.tsx:27-95`、`auth-dialog-host.tsx:11-20`、`auth-session-hydrator.tsx:11-13`；`lib/auth-entry.ts`（authPageURL/safeAuthNext/rememberReferralCode）、`hooks/use-auth-entry.ts`（useAuthLoginMode/useAuthSettings）；`stores/use-auth-settings-store.ts:16-46`、`use-auth-dialog-store.ts:16-23`、`use-user-store.ts:91-114`；`services/api/auth.ts:439-539`、`verification.ts:4-39`。
- 分享页：`pages/canvas/shared.tsx:32-56,230-247,295-328,450-512,517-638`；`services/api/canvas-share.ts:25`（getPublicCanvasShare）。
- 后端核实：`backend/capability/` 仅 `assets/audit/billing/identity/policysettings`（命令 `find backend -maxdepth 4 -type d`）；`identity/{oauth,session,credentials,avatar,scopeauthz,verification,principal,surface/http}`、`billing/{referral,order,pricing,payment,refund}`、`policysettings/snapshot/snapshot.go` 均存在；`skills`/`tools`/`generation`/`task`/`logicalmodel`/`provider` **不存在**（B-03/B-05）。
- 新架构：`web/src/features/` 仅 `canvas`（api/hooks/messages/model/ui/index.ts）；`web/src/shared/ui/` 11 个原语；`web/src/app/router.tsx:7-18` 集中路由；对齐 `docs/build/frontend-migration-backlog-2026-12-16.md` B-01~B-08。
