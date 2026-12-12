# PR3 前端平台能力缺口侦察

> **现状校正（2026-12-11）**：本文是 2026-12-06 的只读侦察快照，只覆盖前端。前端能力边界现状见 `web/src/services/**`、`web/src/stores/**`、`web/src/lib/**`；架构守卫是 `web/scripts/architecture-guard.mjs`。文中对后端 `app` 的引用属当时坐标。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

- 侦察对象：`F:\Trae projects\open-ai-canvas-pr3`
- 分支：`codex/pr3-takeover`
- HEAD：`827416222`
- 范围：`web/src` 的 feature/auth gating、admin 判断、任务与 Agent 状态映射、资源 representation、API/query/cache/user scope、localforage/localStorage、插件权限、错误展示。
- 工作方式：全程只读；未修改、删除、格式化任何既有文件，未 `git add`、`commit`、`push`。
- 说明：目标工作树存在其他任务的未提交改动；本次没有触碰 `AGENTS.md`、`docs/design/pr189-d2-independent-review.md`、canvas/event 相关修改或其他 dirty 文件。

## 结论先行

以下 `RequireAuth`、`RequireFeature`、角色判断、导航条件渲染和插件 permission 都是 UX/路由/宿主层 gate，不是安全边界。真实对象读取、写入、权限、计费和资源访问仍必须由后端校验。`getActiveUserScope` 只是客户端存储分区，不是认证或授权。

粗扫 `web/src` 约 1,716 个文件，命中约 198 处 `getActiveUserScope()`、90 处资源访问或资源 URL 构造、56 处直接 `localStorage` 读写、263 个 `catch` 块。计数仅用于判断触点密度和排序，不作为门禁数字。

按基础性和影响面排序，优先收口三类能力：

1. feature/capability catalog 与统一路由、导航、admin gate。
2. 任务和 Agent run 的 canonical presentation/lifecycle。
3. 客户端 user-scope 持久化与 Query cache 边界。

资源 presentation、插件权限 catalog、API error presentation 属于第二梯队，但同样具有跨页面复用价值。

## 候选表

| 缺口/现象 | 源码证据（2-4 个 file:line） | 受影响页面/消费者 | 为什么是基础能力而非页面私有逻辑 | 风险 | 置信度 | 与现有计划关系 | 建议的最小基础能力 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1. feature/capability/admin 守卫分散：路由、导航、侧栏、命令面板、页面各维护条件；`RequireFeature` 自建 `FeatureKey`；`/admin` 仅页面内判断 role | `web/src/components/auth/require-feature.tsx:10`；`web/src/router.tsx:145`；`web/src/components/layout/studio-navigation-items.ts:3`；`web/src/components/layout/workspace-sidebar-nav.tsx:65` | 所有 feature 路由、顶栏/侧栏/⌘K、后台首屏、插件/技能/姿势库中的 admin 控件 | 同一开关同时决定路由、入口和控件可见性，页面私有实现无法保持一致 | 入口与路由漂移；设计要求 `/projects` 常驻，但侧栏在关闭时直接隐藏；admin 判断散落。均为 UX gate，后端仍须真实 authz | 高 | 新发现；与 `docs/design/workspace-shell-design.mdx:47` 的常驻入口合同冲突 | 单一 `FeatureAvailability` catalog（key、名称、默认值、路由、nav 可见性）+ `can()`；`RequireCapability`/`RequireAdmin`；导航 manifest 从 catalog 生成 |
| 2. 任务 presentation/lifecycle 未单一化；工作台直接按 status/stage 显示，进度在无真实值时仍显示 4–99%；`resultState` 只在客户端物化链写入，展示层没有消费者 | `web/src/lib/generation-task-display.ts:229`；`web/src/pages/workbench/workbench-gallery.tsx:203`；`web/src/services/api/task-center.ts:10`；`web/src/services/project-asset-sync.ts:388` | 任务中心、生图工作台、画布任务面板、创建页和电商结果区 | `status/stage/mediaStage/resultState/outputs/billing` 是共享任务语义，画布、工作台、任务中心必须给同一结论 | 假进度；保存或物化未完成时可能提前显示完成；取消、重试和“需要关注”提示不一致 | 高 | 扩展现有 `generation-task-display.ts`；任务控制面/计费不在本次范围 | 在现有模块增加 `presentGenerationTask()`，输出 phase、terminal、saving/materialization、attention、canCancel/canRetry、showsProgress、label；工作台和任务中心共用 |
| 3. Agent run 终态/清理态判断重复且不一致；SSE 客户端把 `cleanupPending` 算作未终态，面板计划条、撤销、上下文压缩和头像却只按 status 判终态 | `web/src/sdk/agent/client.ts:40`；`web/src/components/agent/agent-panel.tsx:334`；`web/src/lib/agent/agent-run-undo.ts:21`；`web/src/lib/agent/context-usage.ts:189` | Agent 计划条、撤销按钮、上下文环、启动器头像/循环、工作消息、停止和排队控件 | 公共 Agent 面板和多个页面适配器共享同一运行生命周期，每个消费者各写集合必然漂移 | 清理未完成时计划条标“本轮已结束”、撤销提前出现、压缩状态提前清空、头像停止循环；可能造成撤销冲突或误导 | 高 | 新发现/扩展公共 Agent 面板；不重复 SSE/事件总线 | `agentRunLifecycle(run)` 或 `presentAgentRun(run)` 输出 isActive/isTerminal/isCleaning/label/avatarState/canUndo/contextCompaction，所有消费者共用 |
| 4. 客户端持久化缺 scope-aware registry；已有 `scopedLocalStorage`，但部分用户数据裸写 localStorage，部分直接 localforage 实例靠手工拼 key | `web/src/lib/user-scope.ts:29`；`web/src/components/canvas/canvas-style-picker-modal.tsx:420`；`web/src/pages/skills/workbench/index.tsx:73`；`web/src/services/image-storage.ts:26` | 画布风格中心收藏/最近、任务中心偏好、技能工作台布局、媒体本地降级、电商会话 | 每个持久化 key 都必须决定设备级还是用户级；页面各自决定无法审计、枚举和清理 | 风格收藏/最近使用可能跨账号串数据；直接 store 无统一清理；设备偏好不应被误隔离。当前非认证边界 | 中高 | 扩展 AGENTS §4 的 scoped localforage 要求；不是 D2 画布同步缺陷 | 类型化 `userScopedStorage`/`userScopedForage` registry，显式分类 `device` 与 `user`；迁移风格收藏；ESLint/测试拦截裸 user key |
| 5. Query cache 缺 scope-aware key 约定；key 基本不带用户 ID，切号依赖一次全局 `appQueryClient.clear()` | `web/src/lib/user-session.ts:45`；`web/src/lib/query-client.ts:3`；`web/src/pages/shortplays/index.tsx:21`；`web/src/pages/settings/profile-pane.tsx:43` | 短剧列表、项目/画布库、风格配置、推荐/邀请、活动任务等所有 `useQuery` 页面 | 登录态和查询缓存是全局基础设施；页面无法各自保证切号时取消、失效和 key 隔离 | 当前全局 clear 会销毁并取消查询，降低实际串号概率；但依赖每个登录/恢复路径，缺 auth epoch，异步写回或未来新增 key 仍有回归风险。中等置信度，不声称当前已稳定串号 | 中 | 新发现；与 #4 同属客户端 user-scope 边界 | `userQueryKey(name)` 或 `[scope, authEpoch, ...]`；集中 `cancelQueries + clear` 的 `resetUserQueryCache()`；key factory + 测试 |
| 6. 资源 presentation 缺单一决策入口；页面各自拼 `/resources/:id/file`、thumbnail/original、`getResourceAccess`、缓存和 fallback | `web/src/services/api/resources.ts:609`；`web/src/components/cached-resource-image.tsx:68`；`web/src/components/assets/asset-rich-cover.tsx:18`；`web/src/pages/ecommerce/result-gallery.tsx:275` | 任务中心/工作台缩略图、电商结果与历史、素材封面、画布媒体节点、下载和播放 | 资源访问、变体、鉴权、缓存和失败降级是所有媒体消费者共享的协议；页面私有 helper 会漂移 | 一部分路径走签名 access，一部分直接拼 URL；缩略图回退、cookie/credentials、缓存和过期行为不一致，预览可用性依赖调用点 | 中高 | 扩展 `browser-first-media-delivery-design.md:130` 的统一媒体消费门面；不重复 assets access/授权结论 | `resolveResourcePresentation({ storageKey/url, kind, intent })` 输出 src、poster、variant、access、cache、fallback；`MediaPreview` 保持 primitive |
| 7. 插件权限目录重复且宿主只强制极少数权限；manifest 有 15 项权限，host 实际只检查 `ai.text`，页面和文档各有一份标签表且漏 `media.read`、`usage.read`、`payment.*` | `web/src/lib/plugins/plugin-types.ts:132`；`web/src/services/plugin-host.ts:17`；`web/src/services/external-asset-sources.ts:41`；`web/src/pages/plugins/plugin-documentation.ts:3` | 插件中心、插件宿主 SDK、Eagle/外部素材源、支付/用量观察器、安装和详情页 | permission 是宿主合同，不是某个页面的文案；权限标签、检查和贡献点必须同源 | UI 声称的能力与实际 gate 不一致；未声明权限的宿主调用可能未被拦截，形成错误安全感。前端不是安全边界，真实写入仍须后端授权 | 中高 | 扩展 `plugin-system.mdx` 的权限/宿主 API 合同；不是新增插件运行时常量 | `pluginPermissionCatalog`（唯一 label、scope、required gate）+ `assertPluginPermission` 包装 host/service；页面和文档从 catalog 生成 |
| 8. `ApiError` 已有机器字段，但非生成页面普遍退化为 `error.message`，缺统一 error presentation | `web/src/services/api/request.ts:21`；`web/src/services/api/error-codes.ts:6`；`web/src/lib/generation-error.ts:27`；`web/src/pages/assets/index.tsx:290` | 素材、后台渠道、电商知识库、用户/分组、支付、插件、Agent 附件等大量写路径 | 错误来自统一 `http`/`ApiError`，retryable、retryAfter、reason 是跨页面合同；页面各自只能看到 message | 401/402/403/409/429、quota/storage/rate limit 的 action、retry 和展示不一致；容易继续解析 msg；用户不知道是否该重试 | 高 | 新发现；复用 `error-codes.ts`/`generation-error.ts`，不替换 `ApiError`，不重复 generation/billing 门面 | `presentApiError(error, context)` 输出 title、detail、reason、action、retryable、retryAfter、ref；toast 和 inline 两态复用 |

## 关键证据复核

- `EcommerceResultCanvas` 的 `ecommerce-canvas:${storageKey}` 未按用户 scope，但当前 `rg` 只找到组件定义，没有调用方。该文件未列入实际跨账号风险，只作为死代码记录。
- `@tanstack/query-core` 的 `QueryClient.clear()` 会清 Query/Mutation cache，`Query.destroy()` 会 silent cancel；但它不会等待取消完成，也不带认证代际。因此 query cache 问题是“约定与回归风险”，不是已证实的稳定串号缺陷。
- `resultState` 的前端赋值只在 `generation-task-materializer.ts` 和 `project-asset-sync.ts`，任务中心、工作台、画布任务面板没有读取它。当前最明确的展示缺陷是工作台未复用 `generationTaskShowsProgress()`，仍把空进度钳到 4–99%。
- Agent SSE 的 `isTerminal` 在 `sdk/agent/client.ts:40` 和 `services/api/agent.ts:354` 都把 `cleanupPending === true` 视为未终态；但 `agent-panel.tsx` 的 `TERMINAL`、`agent-run-undo.ts` 和 `context-usage.ts` 只看 status。至少会影响计划条、撤销、上下文压缩和头像循环。
- 资源展示同时存在两种路径：`CachedResourceImage` 先 `getResourceAccess` 再渲染，电商页面则直接 `resolveResourceVariantUrl` 拼 `/resources/:id/file?variant=thumbnail`。这不是再做一层 assets 授权，而是统一“展示语义到交付形态”的前端决策。
- 插件 manifest 权限包含 `canvas.*`、`asset.*`、`generation.run`、`media.read`、`usage.read`、`payment.*`、`external.open`；`createPluginHostContext` 目前只对 `ai.text` 做断言。前端 gate 不能当作真实安全边界。
- `ApiError` 已保留 `status/code/reason/details/retryable/retryAfterMs/cause`；`error-codes.ts` 有标准 reason 集合，`generation-error.ts` 有生成专用 reason 文案。缺的是面向页面的统一 presenter，而不是新的错误类型。

## 反例与边界

- `MediaPreview` 本身只是已解析 URL 的 `<img>/<video>` primitive，不值得再包一层框架；要修的是上游 presentation resolver。
- Agent 面板布局、侧栏折叠、焦点模式等是设备级 UI 偏好，故意不按用户隔离；不要把所有 `localStorage` 都强制 user scope。
- `generation-task-display.ts` 已经是任务文案最接近 canonical 的模块；应扩展它，不要新建第二套 task status 模块。
- `useUserStore` 作为 Zustand 会话 store 本身合理；不建议为了 capability policy 再造一个全局 user context。
- `workspace-sidebar-state.ts` 一类折叠状态是设备级偏好，不应纳入用户数据隔离。
- 插件 permission、`RequireAuth`、`RequireFeature` 和 admin role 判断都不是安全边界；不能把“直接访问 URL”写成越权结论。

## 已读文档

- `docs/design/task-control-plane-construction.md`
- `docs/design/partial-consolidation-bypass-audit.md`
- `docs/design/universal-event-bus-module-proposal.md`
- `docs/design/browser-first-media-delivery-design.md`
- `docs/design/pr189-d2-independent-review.md`
- `docs/design/workspace-shell-design.mdx`
- `docs/design/ui-skin-library.mdx`
- `docs/content/docs/plugins/plugin-system.mdx`

注意：`workspace-shell-design.mdx` 和 `ui-skin-library.mdx` 实际位于 `docs/design/`，不是 `docs/content/docs/overview/`。

## 方法与证据边界

### 方法

1. 在目标工作树先执行 `git status --short`、`git rev-parse --show-toplevel`、`git rev-parse --short HEAD` 和 `git branch --show-current`，确认分支、HEAD 和他人未提交改动。
2. 以 `rg` 先做触点扫描，再直接读取入口、调用方、配置、类型和相邻实现；没有用 codegraph 结论替代源码复核。
3. 对跨页面能力按“路由入口 -> 调用方 -> 共享 helper -> 服务边界”追踪，区分页面私有逻辑和跨消费者协议。
4. 对高风险结论做二次核对：例如确认 `EcommerceResultCanvas` 是否有调用方、`QueryClient.clear()` 是否取消查询、`resultState` 是否有展示消费者、Agent `cleanupPending` 在哪些消费者被忽略。
5. 只阅读和检索，不运行前端构建、类型检查、测试或浏览器验收；本次没有代码改动。

### 证据边界

- 行号对应侦察时目标工作树 HEAD `827416222`；后续文件变化可能使行号漂移，应以符号名和路径为主。
- 计数是 `rg` 粗扫结果，只表示触点密度，不是静态检查或覆盖率结论。
- 目标工作树有他人未提交改动；本报告只针对当前可见源码，不评价其他任务正在修改的 canvas/event、D2 或身份授权线。
- 未重复已经审过的 identity/authz、task 控制面、SSRF、legacy skill runtime、SSE/事件总线、assets access、媒体本地优先、generation/billing 门面、旧画布聊天链、前端面板死配置和 D2 SessionScope/画布同步结论。
- “风险”描述的是前端展示、状态一致性和客户端数据分区风险；除非明确写出，不声称存在安全越权、真实数据泄露或线上故障。
- 反例用于防止过度抽象：`MediaPreview`、`generation-task-display.ts`、`useUserStore` 和设备级 UI 偏好不应被重新包装成新框架。
