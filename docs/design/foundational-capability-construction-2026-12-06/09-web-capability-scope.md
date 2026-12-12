# S9a Web 能力与 scope 施工文档

> **现状校正（2026-12-11）**：本文是 S9a 施工合同快照，只覆盖前端。前端 scope/能力边界现由 `web/src/services/**`、`web/src/stores/**` 与 `web/scripts/architecture-guard.mjs` 约束；完整测试唯一调度入口是 `bun run test`（`web/scripts/run-tests.mjs`），无 pretest。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md) §2.1、§5 F9
> 编排：[基础能力施工分工编排](README.md) §2、§4、§5
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 侦察依据：[PR3 前端平台能力缺口侦察](../foundational-capability-recon-2026-12-06/05-frontend-platform.md)、[配置与策略](../foundational-capability-recon-2026-12-06/01-config-and-policy.md)、[运维合同](../foundational-capability-recon-2026-12-06/04-ops-contracts.md)
> 基线：`pr3` / `codex/pr3-takeover` / 施工文档编写时工作树 HEAD `4d637f17d`
> 性质：施工编排文档。本轮只新增本文件，不改生产代码、不改其他文档、不跑 test/build/lint/浏览器验收。

## 1. 目标、非目标与路径边界

### 1.1 目标

把前端“同一个能力判断被路由、导航、命令面板、账户菜单和页面各写一遍”的现状收口为可审计的客户端合同：

1. 单一 `FeatureAvailability` catalog，带 key、默认值、名称、路由、导航策略和执行类别；所有可见性判断经 `can()`。
2. `RequireCapability` / `RequireAdmin` 成为路由和后台首屏的唯一 gate 组件；`/projects` 常驻合同落地。
3. 导航、路由、⌘K、账户菜单从同一 catalog 派生，不再各自维护 key 联合类型和条件数组。
4. 客户端持久化显式区分 `device` 与 `user`，通过 scoped registry 统一 key 生成、迁移和清理。
5. Query key 带 auth epoch；切号集中执行 `resetUserQueryCache()`，不依赖每个登录/恢复路径自觉调用 `clear()`。
6. `presentApiError()` 只消费既有 `ApiError` 字段，统一 title/detail/action/retryable/retryAfter，不新造错误类型。
7. 文档和代码都明确：上述 gate 是 UX/导航边界，不是安全边界；真实授权、配额和资源访问仍由后端判定。

### 1.2 非目标

- 不修改 `web/src/lib/generation-task-display.ts`、任务中心、工作台、画布任务面板等任务展示；归 S9b。
- 不修改 `web/src/lib/agent/*`、Agent 面板、Agent run lifecycle；归 S9b。
- 不修改 resource presentation、`CachedResourceImage`、媒体访问解析；归 S9b。
- 不修改 plugin host、plugin registry、plugin permission catalog、插件页面；归 S8。
- 不修改任何后端 handler/service/repository、`/features` 响应结构或 `error-codes` 后端注册表；归 S1/S5。
- 不重做 D2 SessionScope 的锁、画布同步和 mutation journal；本面只消费其 `generation` 语义作为 auth epoch。
- 不把所有 `localStorage` 都强制 user scope；设备级偏好保持 device 分类。
- 不新建“前端平台框架”或 `web/src/app` 式大目录。

### 1.3 主要落点与保护路径

允许施工的路径（仅在实际施工阶段）：

| 路径 | 允许内容 |
| --- | --- |
| `web/src/components/auth/` | `RequireCapability`、`RequireAdmin`；保留 `RequireAuth` 的登录边界；删除旧 `RequireFeature` 或改为薄别名 |
| `web/src/router.tsx` | 路由表改为从 capability catalog 取 gate；`/projects` 常驻；`/admin` 套 `RequireAdmin` |
| `web/src/components/layout/studio-navigation-items.ts` | 导航 manifest 从 catalog 派生，不再手写 feature 联合类型 |
| `web/src/components/layout/studio-navigation.tsx` | 消费导航 manifest，不再逐个 `useUserStore(features.x)` |
| `web/src/components/layout/workspace-sidebar-nav.tsx` | `buildNav` 改为消费同一 manifest；`/projects` 不再按 `shortDramaEnabled` 过滤 |
| `web/src/components/layout/workspace-command-palette.tsx` | ⌘K 条目从同一 manifest 派生 |
| `web/src/components/layout/workspace-account-card.tsx` | 管理入口用 `can("adminConsole")` 或 `RequireAdmin` 同源判断 |
| `web/src/lib/user-scope.ts`、`web/src/lib/user-scope-*.ts` | device/user 分类、scoped registry、key 迁移 |
| `web/src/lib/user-session.ts` | auth epoch 发布、`resetUserQueryCache()` 调用点、feature refresh |
| `web/src/lib/query-client.ts`、`web/src/lib/query-keys*.ts` | QueryClient 工厂、`userQueryKey()`、epoch 注入 |
| `web/src/services/api/error-codes.ts` | 仅前端 reason 映射与展示元数据，不扩后端枚举 |
| 新增 `web/src/lib/api-error-presentation.ts` 或 `web/src/services/api/api-error-presenter.ts` | `presentApiError()`；按 §2.2 选择落点 |

禁止改动：

- `web/src/lib/generation-task-display.ts`、`web/src/lib/agent/**`、resource presentation、`web/src/services/plugin-host.ts`、`web/src/lib/plugins/**`、`web/src/pages/plugins/**`。
- 后端任何文件、`web/src/services/api/request.ts` 的 `ApiError` 字段形状（除非 S1 先冻结新增字段并单独交接）。
- `web/src/stores/use-user-store.ts` 的 feature 字段形状可保留为兼容投影，但不得成为第二套 catalog；新增 key 只进 catalog。

## 2. 依赖与接口冻结点

### 2.1 上游依赖

| 依赖 | 需要冻结的接口 | 未冻结时的临时策略 |
| --- | --- | --- |
| S1 API 错误/reason/重试 | `ApiError` 的 `status/code/reason/details/retryable/retryAfterMs` 语义；`retryable_uncertain` 是否进入 HTTP 投影 | 先按现有字段写 `presentApiError` 接口与纯函数测试；不新增错误类，不解析 `msg`。S1 落地后只替换 reason 元数据来源 |
| S5 配置/策略/feature | `/features` 的 `FeatureAvailability` 字段、默认值、capability/visibility 分类 | 先在 `web/src/lib` 建 catalog 与 `can()`，字段用现有 `FeatureAvailability` 投影；S5 提供 descriptor 后再把 catalog 改为生成/校验，不改消费面 |
| D2 SessionScope | `SessionScope.generation` 的正整数语义与 `assertSessionScopeCurrent` | 直接复用 `web/src/lib/session-scope.ts`，不新建第二套会话代际 |

### 2.2 落点判定

按总纲 §2.1：

- `web/src/lib`：catalog 定义、`can()`、`userQueryKey()`、`presentApiError()` 的纯投影、device/user 分类常量、reason→展示元数据表。
- `web/src/services`：读写 `localStorage`/`localforage` 的 scoped registry、auth epoch 的发布与订阅、`resetUserQueryCache()` 这类有副作用的编排。
- `web/src/components/auth`、`web/src/components/layout`、`web/src/router.tsx`：只做 React 绑定和渲染，不承载规则。

禁止把 `presentApiError` 放进页面目录；禁止把 storage 读写塞进 `lib` 纯函数；禁止为“统一”新建 `web/src/platform` 或 `web/src/app`。

## 3. 合同设计

### 3.1 FeatureAvailability catalog

新增 `web/src/lib/feature-catalog.ts`（名称可调整，但只允许一个文件拥有 catalog）：

```ts
export type FeatureKey = keyof FeatureAvailability;
export type FeatureSurface = "route" | "navigation" | "command" | "account" | "control";
export type FeatureKind = "visibility" | "capability";

export type FeatureDescriptor = {
  key: FeatureKey;
  labelKey: string;
  kind: FeatureKind;
  defaultEnabled: boolean;
  route?: string;
  navigation?: "always" | "when-enabled" | "hidden";
  surfaces: readonly FeatureSurface[];
  adminOnly?: boolean;
};

export const FEATURE_CATALOG: readonly FeatureDescriptor[] = [...];

export function can(
  key: FeatureKey,
  features: FeatureAvailability,
  principal?: { role?: "admin" | "user" } | null,
): boolean;
```

合同要求：

1. `can()` 只做纯判断：`visibility` 读 feature 值；`adminOnly` 必须同时满足 `principal.role === "admin"`；未知 key 在 TypeScript 层拒绝，运行期 fail closed。
2. catalog 是 key、默认值、路由、导航策略的唯一来源；`defaultFeatureAvailability` 从 catalog 生成或由测试比对，二者不得漂移。
3. `kind: "capability"` 的条目只表示前端可展示能力，不表示后端已授权；UI 不得用 `can()` 结果替代后端拒绝。
4. `shortDramaEnabled` 对 `/projects` 的语义是“部署级兜底”：入口常驻，路由被关闭时显示 `RequireCapability` 的未开放状态，而不是从导航消失。
5. `ecommerceEnabled`、`imageWorkbenchEnabled`、`videoWorkbenchEnabled`、`pluginCenterEnabled`、`taskCenterEnabled` 继续按 `when-enabled` 处理；`creditsEnabled` 属于 control，不产生独立路由。

### 3.2 RequireCapability / RequireAdmin

`web/src/components/auth/require-capability.tsx`：

```tsx
<RequireCapability feature="shortDramaEnabled">{children}</RequireCapability>
```

- 保留 `RequireAuth` 的登录/匿名边界；`RequireCapability` 只处理“已登录但功能关闭”。
- 未加载 feature 时只允许一次 `refreshFeatureAvailability()`；失败展示可重试错误态，不默认放行。
- 关闭时使用现有 `WorkspaceState` 的 forbidden 形态；返回路径来自 descriptor（`/admin` 或 `/`），不在组件内写 `feature === "frontendModelsEnabled"` 特判。
- 旧 `RequireFeature` 要么删除，要么变成 `RequireCapability` 的 deprecated 别名；不得保留第二份 `FeatureKey` 联合类型和 `featureNames` 表。

`web/src/components/auth/require-admin.tsx`：

- `RequireAdmin` 是 `/admin` 路由和后台首屏的唯一 gate；内部使用 `can("adminConsole", features, user)` 或等价 catalog 条目。
- `web/src/pages/admin/index.tsx` 保留页面级兜底（防直接渲染），但不得再成为唯一判断点。
- 账户菜单的“管理后台”入口、插件/技能/姿势库中的 admin 控件统一用 `can()`；页面不得各自写 `user.role === "admin"` 作为能力目录。

### 3.3 导航、路由、⌘K 同源

新增 `web/src/components/layout/navigation-manifest.ts`（或放在 `studio-navigation-items.ts` 内并导出纯函数）：

```ts
export type NavigationEntry = {
  id: string;
  to: string;
  labelKey: string;
  icon: LucideIcon;
  feature?: FeatureKey;
  visibility: "always" | "when-enabled";
  surface: "sidebar" | "studio" | "command" | "account";
};

export function navigationEntries(input: {
  features: FeatureAvailability;
  principal: { role?: "admin" | "user" } | null;
  surface: NavigationEntry["surface"];
  hasConversations?: boolean;
}): NavigationEntry[];
```

消费规则：

- `workspace-sidebar-nav.tsx`、`studio-navigation-items.ts`、`workspace-command-palette.tsx` 只调用 `navigationEntries()`，不再各自写 `features.x ? [...] : []`。
- `/projects` 在 sidebar 与 studio 导航中 `visibility: "always"`；`/tasks`、`/plugins`、`/toolbox/*`、`/ecommerce`、`/shortplays` 为 `when-enabled`。
- ⌘K 与侧栏的差异只允许“surface 过滤”和已有动作项（钱包、Agent、会话），不允许第二套 feature 条件。
- 路由 gate 从 catalog 的 `route` + `feature` 生成；`/projects` 的四条路由都套 `RequireCapability feature="shortDramaEnabled"`，但入口不隐藏。
- 导航与路由的 key 漂移由测试阻断：每个 `FeatureDescriptor.route` 必须能在 `router.tsx` 找到对应 gate，每个导航 `feature` 必须存在于 catalog。

### 3.4 `/projects` 常驻合同

合同：

1. `/projects`、`/projects/new`、`/projects/:projectId`、`/projects/:projectId/e/:episodeId` 继续受 `shortDramaEnabled` 路由 gate 保护。
2. sidebar 与 studio 顶部导航始终显示“短剧创作”入口，不因 `shortDramaEnabled=false` 隐藏。
3. 用户从常驻入口进入被关闭的功能时，看到统一“暂未开放”状态，返回创作台；不得 404、空白或静默跳转。
4. 现有 `docs/design/workspace-shell-design.mdx` §2.2 已写该合同；本施工只让代码与文档一致，不改该设计文档。
5. 测试至少覆盖：`shortDramaEnabled=false` 时 sidebar/studio/⌘K 仍出现 `/projects`；直接访问 `/projects` 渲染 forbidden 态而非导航消失。

### 3.5 客户端存储分类与 scoped registry

新增 `web/src/lib/storage-scope.ts`（纯分类与 key 生成）和 `web/src/services/scoped-storage.ts`（读写副作用）：

```ts
export type StorageScopeKind = "device" | "user";

export type StorageDescriptor = {
  key: string;
  scope: StorageScopeKind;
  backend: "localStorage" | "localforage";
  migrateFrom?: string;
};

export const STORAGE_REGISTRY = {
  workspaceSidebarCollapsed: { key: "yingce:workspace-sidebar-collapsed", scope: "device", backend: "localStorage" },
  agentPanelLayout: { key: "yingce:agent-panel-layout", scope: "device", backend: "localStorage" },
  styleFavorites: { key: "canvas:style-library:favorites", scope: "user", backend: "localStorage", migrateFrom: "canvas:style-library:favorites" },
  skillWorkbenchLayout: { key: "yingce:skill-workbench:layout", scope: "user", backend: "localStorage" },
  // ...
} as const;
```

规则：

1. `device`：侧栏折叠、焦点模式、Agent 面板布局、管理后台分组展开、资产网格密度、语言/主题等“本机偏好”；不按用户隔离，切号不清理。
2. `user`：风格收藏/最近、技能工作台布局、任务中心偏好、电商会话、生成偏好、插件安装状态等“账号数据”；必须经 `userScopedStorage` 或 `userScopedForage` 写入。
3. 所有 user key 统一由 registry 生成，形如 `<base>:user:<scope>`；禁止页面手拼 `yingce:...:${getActiveUserScope()}`。
4. 迁移：旧裸 key（如 `canvas:style-library:favorites`、`canvas:style-library:recent`、`ecommerce-direction:*`、`ecommerce-confirm-skip:*`）在首次读取时迁移到 scoped key；迁移失败保留旧值并记录可诊断信号，不阻断页面。
5. 清理：`clearUserScopedStorage(scope)` 只删 registry 中 `scope: "user"` 的 key；不得清 device key。`getActiveUserScope()` 仍只是分区标识，不是认证。
6. 守卫：新增裸 `localStorage` user key 由 lint/测试阻断；允许清单只包含 registry 和明确的 device key。

### 3.6 Query key auth epoch 与 resetUserQueryCache

复用 `SessionScope.generation`，不新增第二套 epoch：

```ts
export function userQueryKey(input: {
  scope: SessionScope;
  name: readonly unknown[];
}): readonly unknown[];

export async function resetUserQueryCache(input: {
  client: QueryClient;
  scope: SessionScope;
}): Promise<void>;
```

合同：

1. `userQueryKey()` 输出 `["user", scope.userId, scope.generation, ...name]`；scope 必须来自会话建立时捕获的 `SessionScope`，不得在异步回调里重新读 `getActiveUserScope()`。
2. `applyUserSession()` 在身份或 generation 变化时调用 `resetUserQueryCache()`；实现为 `cancelQueries()` 后 `clear()`，并保留 mutation cache 的明确处理（默认一并清除）。
3. 页面不再直接 `appQueryClient.clear()`；只允许 `resetUserQueryCache()` 或按 `userQueryKey()` 精确失效。
4. 现有 key 迁移分两批：先改共享 hook/服务（钱包、插件 runtime、账户存储、资产库），再改页面；迁移期允许 `["legacy", ...]` 包装，但必须在退出条件前删除。
5. 测试：同一账号重新登录 generation 变化后旧 key 不再命中；切号后旧请求被取消；`resetUserQueryCache()` 不依赖调用顺序。

### 3.7 presentApiError

落点：`web/src/lib/api-error-presentation.ts`（纯投影）。若需要 i18n 或 toast 副作用，只在 `web/src/services/api/api-error-presenter.ts` 做薄包装，不复制规则。

```ts
export type ApiErrorPresentation = {
  title: string;
  detail?: string;
  reason?: string;
  action?: "retry" | "login" | "upgrade" | "refresh" | "contact-admin" | "none";
  retryable: boolean;
  retryAfterMs?: number;
  ref?: string;
  tone: "error" | "warning" | "info";
};

export function presentApiError(
  error: unknown,
  context?: { fallbackTitle?: string; surface?: "toast" | "inline" | "page" },
): ApiErrorPresentation;
```

合同：

1. 只读 `ApiError` 已有字段：`status/code/reason/details/retryable/retryAfterMs`；不新增 `ApiError` 子类，不解析 `msg` 作为协议。
2. 401 → login；402/`quota_exceeded`/`storage_capacity_exceeded` → upgrade；403 → contact-admin；409 → refresh；429/5xx/`retryable` → retry，并带 `retryAfterMs`。
3. `reason` 文案优先用 `error-codes.ts` 的本地化表；未知 reason 保留后端 `message`，但标记 `reason` 供日志/诊断。
4. 非 `ApiError` 的 `Error` 走 fallback；`AbortError` 返回 `action: "none"`，不得弹错误。
5. 页面 toast/inline 只消费 `ApiErrorPresentation`；禁止继续写 `error instanceof Error ? error.message : fallback` 的新代码。旧页面迁移按消费者清单推进，不要求本面一次改完。
6. `generation-error.ts` 保持生成专用文案；`presentApiError` 不吞并其 provider 细节规则，生成页面可先调用专用 presenter 再回退到通用 presenter。

## 4. 原子施工切片

### 切片 A：catalog 与 can()

- 路径：`web/src/lib/feature-catalog.ts`、`web/src/lib/feature-catalog.test.ts`、`web/src/stores/use-user-store.ts`（仅类型/默认值对齐）。
- 改动：建立 descriptor 表、`can()`、默认值一致性测试；把 `RequireFeature` 的 `FeatureKey` 联合类型改为从 catalog 导出。
- 退出条件：catalog 覆盖现有全部 feature 字段；默认值与 `defaultFeatureAvailability` 一致；未知 key 编译失败；`can()` 对 admin-only 与关闭态有纯函数测试。
- 回退：删除新文件，恢复 `RequireFeature` 本地联合类型；不触碰路由和导航。

### 切片 B：gate 组件与 /admin

- 路径：`web/src/components/auth/require-capability.tsx`、`require-admin.tsx`、`require-feature.tsx`、`web/src/pages/admin/index.tsx`。
- 改动：新增 `RequireCapability`/`RequireAdmin`；`RequireFeature` 变薄别名或删除；`/admin` 路由套 `RequireAdmin`；后台页面保留兜底。
- 退出条件：`/admin` 非管理员看到统一 forbidden 态；`frontendModelsEnabled` 不再触发 `isAdminFeature` 特判；旧 `RequireFeature` 无第二份 key 表。
- 回退：恢复 `RequireFeature` 原实现和 `/admin` 页面内判断；新增组件删除。

### 切片 C：导航/路由/⌘K 同源与 /projects 常驻

- 路径：`web/src/components/layout/navigation-manifest.ts`、`studio-navigation-items.ts`、`studio-navigation.tsx`、`workspace-sidebar-nav.tsx`、`workspace-command-palette.tsx`、`web/src/router.tsx`。
- 改动：manifest 生成 sidebar/studio/command 条目；`/projects` 改为 `always`；路由 gate 从 descriptor 读取；删除三处重复 feature 条件。
- 退出条件：`shortDramaEnabled=false` 时 `/projects` 入口仍显示且路由显示未开放；sidebar/studio/⌘K 条目集合一致（除 surface 允许差异）；无页面级 feature 数组。
- 回退：恢复三个消费文件的本地条件；manifest 保留但不接线。

### 切片 D：storage registry 与迁移

- 路径：`web/src/lib/storage-scope.ts`、`web/src/services/scoped-storage.ts`、`web/src/lib/user-scope.ts`、`web/src/lib/localforage-storage.ts`、`web/src/components/layout/workspace-sidebar-state.ts`、`web/src/components/canvas/canvas-style-picker-modal.tsx`、`web/src/pages/skills/workbench/index.tsx`。
- 改动：建立 device/user registry；user key 走 `userScopedStorage`/`userScopedForage`；迁移风格收藏/最近与技能工作台布局；device key 标注并保持原行为。
- 退出条件：user key 不再手拼 scope；切号后风格收藏/技能布局不串；device 偏好切号保留；迁移有单测。
- 回退：registry 保留但恢复旧 key 读写；迁移函数可关闭。

### 切片 E：Query epoch 与 reset

- 路径：`web/src/lib/query-client.ts`、`web/src/lib/query-keys.ts`、`web/src/lib/user-session.ts`、`web/src/hooks/use-wallet-balance.ts`、`web/src/components/layout/client-root-init.tsx`、共享列表 hook。
- 改动：新增 `userQueryKey()` 与 `resetUserQueryCache()`；`applyUserSession()` 使用 `SessionScope.generation`；共享 hook 先迁移。
- 退出条件：切号/同账号重新登录后旧 query 不命中；无新增 `appQueryClient.clear()` 调用；取消语义保留。
- 回退：恢复 `appQueryClient.clear()`；`userQueryKey` 保留但未接线。

### 切片 F：presentApiError 与消费者迁移

- 路径：`web/src/lib/api-error-presentation.ts`、`web/src/services/api/api-error-presenter.ts`、`web/src/services/api/error-codes.ts`、首批页面（素材库、后台渠道、用户/分组、支付、插件）。
- 改动：实现纯投影与薄 toast/inline 包装；按 reason 映射 action；迁移首批 `error.message` 调用点。
- 退出条件：401/403/409/429/配额/存储只读有统一 action；`AbortError` 不提示；未知 reason 保留 message 且可诊断；不新增错误类。
- 回退：删除 presenter 接线，保留纯函数；页面恢复原 `error.message`。

## 5. 消费者迁移顺序与旧路径删除条件

| 顺序 | 消费者 | 迁移内容 | 旧路径删除条件 |
| --- | --- | --- | --- |
| 1 | `RequireFeature` 调用点 | 改为 `RequireCapability` | 所有路由/页面无 `RequireFeature` 引用；旧组件删除 |
| 2 | sidebar / studio / ⌘K | 改为 `navigationEntries()` | 三个文件无 `features.x ?` 条件；manifest 测试通过 |
| 3 | `/admin` 与账户菜单 | 改为 `RequireAdmin` / `can("adminConsole")` | 无页面级 `role === "admin"` 作为唯一 gate；保留数据展示用 role 判断 |
| 4 | 风格收藏/最近、技能工作台 | 改为 registry user key | 无裸 user key；迁移测试通过 |
| 5 | 钱包、插件 runtime、资产库等共享 query | 改为 `userQueryKey()` | 无直接 `appQueryClient.clear()`；切号测试通过 |
| 6 | 素材、后台渠道、用户/分组、支付、插件页面 | 改为 `presentApiError()` | 首批页面无新增 `error.message` 直出；其余页面登记债务 ID |

旧路径删除必须满足：无生产引用、测试覆盖替代路径、回退开关移除、文档同步。不得保留“新旧两套 catalog”或“两套 query key”长期并存。

## 6. 门禁与验证

### 6.1 硬门禁

- catalog 与 `defaultFeatureAvailability` 字段集合一致；新增 feature 必须同时更新 catalog、默认值和消费测试。
- 每个 `FeatureDescriptor.route` 都有路由 gate；每个导航 `feature` 都在 catalog 中。
- `/projects` 常驻：关闭 `shortDramaEnabled` 时入口存在、路由 forbidden、无 404/空白。
- `/admin` 非管理员无法渲染后台壳；`RequireAdmin` 不是唯一防线时页面兜底仍在。
- user storage key 必须经 registry；切号后 user 数据不串，device 偏好保留。
- Query key 含 `userId + generation`；切号/重新登录后旧 key 不命中；`resetUserQueryCache()` 取消并清空。
- `presentApiError` 不新增错误类型、不解析 `msg`；401/403/409/429/配额/存储只读 action 正确；`AbortError` 静默。
- 所有 gate 文档与代码注释明确“UX gate，不是安全边界”。

### 6.2 软门禁

- 首批页面之外的 `error.message` 直出可登记债务 ID，但不得新增。
- 迁移期 legacy query key 可暂时存在，但必须有删除阶段和退出条件。
- 设备级偏好未纳入 registry 的，可先登记允许清单，但不得新增裸 user key。

### 6.3 后续窄检查命令（规划阶段不执行）

```powershell
cd web
bun test src/lib/feature-catalog.test.ts src/lib/storage-scope.test.ts src/lib/query-keys.test.ts src/lib/api-error-presentation.test.ts
bun run typecheck
```

浏览器验收（汇总阶段，不在本轮执行）：

- `shortDramaEnabled=false`：sidebar、studio 导航、⌘K 均可见 `/projects`；直接访问显示未开放。
- 非管理员访问 `/admin`：显示 forbidden，不渲染后台壳。
- 切号：风格收藏/技能布局隔离；钱包/资产列表不命中旧账号；device 侧栏状态保留。
- 错误：401 触发登录 action；429 显示重试与 `retryAfter`；`AbortError` 不弹提示。

## 7. 与其他面的交接

| 面 | 交接点 | 冲突规避 |
| --- | --- | --- |
| S1 API 错误/reason/重试 | `presentApiError` 消费 `ApiError` 字段；reason 集合来源 | S9a 不改 `request.ts` 的错误类型；S1 新增字段时单独交接 |
| S5 配置/策略/feature | catalog 字段与默认值；capability/visibility 分类 | S9a 先建 catalog 投影；S5 提供 descriptor 后替换来源，不改消费面 |
| S8 插件权限 | 插件页面/宿主不在 S9a | `pluginCenterEnabled` 只作为导航/路由 visibility；插件权限目录由 S8 维护 |
| S9b Web 展示与生命周期 | 任务/Agent/resource presentation 不在 S9a | `presentApiError` 只做通用错误投影；生成专用文案仍由 S9b/现有模块处理 |
| D2 SessionScope | `generation` 作为 auth epoch | S9a 只读 `session-scope.ts`，不改锁、journal、画布同步 |

## 8. 汇总阶段责任

- 汇总阶段统一运行完整前端检查与浏览器验收；S9a 不单独跑全量。
- 汇总阶段核对 catalog 与后端 `/features` 字段是否一致；S5 未落地前只记录差异，不擅自扩字段。
- 汇总阶段删除迁移期 legacy query key、裸 user key 允许清单和旧 `RequireFeature` 别名。
- 汇总阶段确认文档同步：本文件、`workspace-shell-design.mdx` 的 `/projects` 合同、必要的 `pending-test.mdx` 条目。
