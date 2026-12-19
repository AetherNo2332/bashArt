# 前端解耦守卫落地与存量债务台账（§7.12 + §7.13，2026-12-17）

> 定位：记录 AGENTS.md §7.12「前端域包与能力包同等解耦（2026-12-17 裁决）」与 §7.13「前端基础包 / 能力包与后端对齐（收紧版，commit ba98161）」的守卫落地口径、本批 `foundation` / `capabilities` 落地与 app 装配结果，以及其余存量问题的带 ID 债务条目。
> 依据：只读侦察报告 `docs/build/frontend-foundation-capability-recon-2026-12-17.md`；守卫 `web/scripts/guard.mjs`（G19–G32）。

---

## 1. 守卫落地口径（G19–G27）

| 规则 | 性质 | 级别 | 判定边界 |
| --- | --- | --- | --- |
| G19 | 跨域门面纯度（§7.12 ①） | **硬判** | feature 生产文件值导入其它 feature 门面：`import type` 放行；值导入经对方 `index.ts` 再导出解析，只有落在对方 `model/` 的纯值/常量放行；落 `ui/hooks/api/messages`、解析不到、默认/命名空间导入即红；深路径仍归 G1 |
| G20 | 端口文件落点（§7.12 ②） | advisory | 端口声明出现在 `model/ports.ts` 之外（如 `api/ports.ts`）出观测；存量迁移后转硬 |
| G21 | 端口类型纯洁（§7.12 ②） | **硬判** | `features/*/model/ports.ts` 与 `api/ports.ts` 只允许本域相对 import（`./`、`../` 且不出域）；`@/` 别域/服务/第三方包即红 |
| G22a | 整域 `available` 布尔（§7.12 ②） | advisory | 端口接口顶层字段 `available: boolean` 出观测；按轴改造后转硬 |
| G22b | 跨轴动作词混入同接口（§7.12 ②） | advisory | 跨轴动作词方法（`open*`/`navigate*`/`handoff*`/`ensureEpisodeCanvas`/`useAsReference`/`makeVideo`/`download*`/`pickRefs*`）与其它非动作方法同接口时提示评审；不按端口/方法数量判 |
| G23 | feature 路由耦合（§7.12 ③） | advisory | feature 生产文件 import `react-router(-dom)` 或使用 `window.location/history`、`useNavigate/useLocation/useSearchParams/useParams`、`history.push/replace` 出清单；存量清零后转硬 |
| G24 | 写操作含糊返回（§7.12 ④） | advisory | 端口声明文件中写动词方法（按语义前缀，不硬编码业务名）返回 `Promise<boolean>` 或 `Promise<X | null>` 出清单；改判别联合后转硬 |
| G24b | 读操作 `Promise<X | null>` | advisory | 非写动词读方法 `T | null` 单独清单，用于评审区分“实体缺失”与“请求失败” |
| G25 | 适配器落点（§7.12 ⑤） | **硬判** | `hooks/ui/model/messages` 禁 `@/services/*`；`api/` 仅允许 `@/services/api/*` 线合同（既有 `canvas/api/http-transport.ts` 合规放行），其它 services 即红 |
| G26 | IO 名册补全 | advisory | clipboard、对象 URL、`document.createElement`、视口尺寸/dpr/getComputedStyle、MutationObserver、visibilityState 只观测，是否端口化待设计裁定 |
| G27 | 主题态直读 | advisory | `classList.contains('dark'|'light')` 等直读信号出观测，应经 `theme-provider` 订阅 |

- 所有新规则均只按性质 / 依赖方向 / 签名语义判，**无任何端口数、接口数、文件数、行数、方法数硬门**；数量与词表命中只进 advisory。
- 每条检查均有夹具：G19/G21/G25 走临时目录“写错即非零、改写合规即 0”；G20–G27 advisory 走“出现 → 清理后消失且始终退出 0”。见 `web/scripts/guard.test.ts` 与 `web/scripts/fixtures/violations/**`。

## 2. 三域 §7.12 收口结果（本轮完成）

| 域 | 端口结构 | 写结果 | 路由/耦合 | 缺省不可用实现 | 状态 |
| --- | --- | --- | --- | --- | --- |
| ecommerce | 7 轴独立端口：`EcommerceCatalogPort / AssetPort / GenerationPort / ProjectPort / QuotePort / DeliveryPort / NavigationPort`；`accountScope` 独立字段 | 写/动作统一 `EcommerceResult<T>`（`ok/value` 或 `failure.reason ∈ unavailable/validation/conflict/notFound/unknown`）；文案 `ecommerce.error.*` | 删除 `use-ecommerce-url-params.ts`；`EcommercePage` 接收 `initialUrlParams` / `initialSearch`，由 `app/routes/ecommerce-route.tsx` 经 `useLocation()` 传 `location.search` | 删除 feature 内 `api/` 与 unavailable 工厂；未注入轴=不可用，保留 disabled/缺口占位 | 完成，窄测 22 pass |
| drama | 9 轴独立端口（项目读/剧集读/设定读/收件箱读/队列读/模型目录/报价/项目命令/剧集命令）；制作台用页面 DI 形状 `DramaWorkspacePorts`（各轴独立可选，非能力轴） | 写操作判别联合（`CreateProjectResult/SaveDraftResult/DeleteProjectResult/RenameEpisodeResult/AddEpisodeResult/DeleteEpisodeResult`），reason 同上；文案 `drama.reason.*` | `handoffToCanvas` 移出端口，改 `DramaCanvasHandoff` 回调 prop `onHandoff`（缺失即 disabled）；`onNavigate` 仍由 app 注入 | 删除 `api/unavailable-ports.ts`；未注入轴=不可用 | 完成，窄测 31 pass |
| workbench | 7 轴独立端口：`WorkbenchCatalogPort / AssetsPort / GenerationPort / QuotePort / OutputPort / ReferencePort / NavigationPort`；`accountScope` 独立 | 判别联合 `WorkbenchActionOutcome / WorkbenchSubmitOutcome / WorkbenchReferenceOutcome`，reason 同上；文案 `workbench.error.*` | `useAsReference`/`downloadOutput`/`makeVideo` 已分别剥离到 reference/output/navigation 轴；feature 无路由/window 耦合 | 删除 `api/unavailable-ports.ts`；未注入轴=不可用 | 完成，窄测 24 pass |

**集成裁决**：
- 可用性以“轴端口是否注入（可选）→ 缺省即不可用”表达；feature 不再携带任何默认/不可用适配器实现，也不在 `app/` 造空实现对象（否则会把缺省轴误判为已接入）。真实适配器后续只落 `app/` 或 `services/`。
- 三域新文案 key（`ecommerce.error.*` / `drama.reason.*` / `workbench.error.*`）已由集成者运行 `bun run i18n:gen` 入注册表（1768 keys × 2 locales）。

## 3. 剩余存量违规 / 债务条目

> 级别均为**软门禁**（不阻塞当前 `guard.mjs`/`verify`；advisory 只进观测清单）；接线真实适配器前必须清零或逐项评审。
> 证据路径以本轮守卫快照为准；行号供追溯，符号名优先。

| ID | 归属域 | 类别 / 规则 | 证据（文件:行） | 根因 | 影响路径 | 临时方案 | 退出条件 | 负责人 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| FE712-01 | account | G23 路由耦合 | `web/src/features/account/hooks/use-settings-section.ts:1,10,15,17` | 设置分区直接用 `useSearchParams` 读写 query | 设置页分区切换依赖 URL 库，测试/复用需 mock 路由 | 保持现状，advisory 清单记录 | 改由 app 注入 `section` 初始值 + `onSelectSection` 回调；G23 中 account 断言转绿 | account 域 owner |
| FE712-02 | account | G23 路由耦合 + G22 依赖袋 + G24/G24b（G26 clipboard 已于 §7.13 迁出） | `web/src/features/account/model/ports.ts:22–46`（`AccountPorts` 10 方法聚合、`exportDiagnostics:43` 返 `Promise<{bundleId}|null>`、`getProfile:27/getPreferences:29/getReferralOverview:39` 返 `T|null`）；`api/unavailable.ts:36` feature 内默认工厂。§7.13 已把 `hooks/use-copy-text.ts` 迁到 `foundation/device` clipboard 端口，profile 已由 app 适配器接 identity | 端口未按能力轴切分；写结果未分类；读 null 语义未区分；feature 仍携带不可用工厂 | 页面缺省走 feature 内不可用工厂；除 profile 外后端合同未对齐 | 保留现有 unavailable 占位与缺口文案；app 已注入 identity→getProfile 适配器 | 拆账号/偏好/模型默认/模板/记忆/反馈/推广/诊断各轴；写返回判别联合；读 null 评审；删除 feature 内不可用工厂 | account 域 owner |
| FE712-03 | admin | G23 路由耦合 + G22 依赖袋 + G24b | `web/src/features/admin/hooks/use-admin-route.ts:1,9–10`、`ui/admin-shell.tsx:2,34–35`；`model/ports.ts:19–63`（`AdminPorts` 8 轴 30 方法；30 处 `T|null` 读返回）；`api/unavailable-ports.ts` 默认工厂 | 路由解析在 feature 内直读 `useLocation`/`Link`；后台配置对象端口扁平聚合 | 后台 41 配置对象共用单端口，页面在 feature 内感知 pathname | 保留现有路由/空状态；advisory 清单记录 | pathname 与导航由 app 路由注入；端口按配置域/能力轴拆；读结果区分缺失/失败/未接入；adapter 移 `app/` | admin 域 owner |
| FE712-04 | agent | G20 端口落点 + G22b 轴混合 + G22 依赖袋（G26 设备 IO 已于 §7.13 迁出） | `web/src/features/agent/api/ports.ts:1,51–75`（端口在 `api/`、`AgentTransport` 8 轴、`openSession` 与其它方法同接口）；`api/unavailable-ports.ts`。§7.13 已把 clipboard / 对象 URL+下载 / 视口尺寸迁到 `foundation/device` 四轴端口 | 端口位置偏离约定；transport 混多轴与会话动作 | agent 面板多适配器接入会被单 transport 绑定 | 现有 unavailable 标记语义保持 | 端口归位 `model/ports.ts` 并按会话/消息/订阅/审批/目录拆轴；adapter 移 `app/` | agent 域 owner |
| FE712-05 | assets | G22a 整域 available + 消费面缺口（§7.13 已注入能力适配器但整域门控仍在） | `web/src/features/assets/model/ports.ts:91`（`AssetsPorts.available`，`:98–99` 另用轴级 null 模式不统一）；`api/unavailable-ports.ts`；`app/adapters/assets-capability-ports.ts` | 可用性用整域布尔表达，轴级可用性模式混用；后端缺 catalog 列表/文件夹列表等端点，`available` 暂沿用 false | 页面/上传 hook 以整域开关控制所有能力轴；即使配额/访问/预留适配器已接，页面仍整体 disabled | 保持现状占位；配额/access.resolve/ingest.reserve/deletion.remove 适配器已就绪 | 去掉整域 `available`，各轴独立可选端口；后端补齐目录列表端点后按轴启用；删除 feature 内不可用工厂 | assets 域 owner + 后端 assets |
| FE712-06 | creation | G22a + G22 依赖袋 + G24 + G22b + 缺省工厂在 feature | `web/src/features/creation/model/ports.ts:18–51`（10 轴聚合；`:20 available`；`:29/:35/:38/:41/:47/:50` 写操作返 boolean/null；`:47 handoffToCanvas` 混端口）；`hooks/use-creation-session.ts:18`、`hooks/use-history-drawer.ts:24,27,28,94` hook 层传播；`api/unavailable-ports.ts:34,36` | 端口未按轴拆；写返回含糊；跨域交接混入生成端口 | 创建会话/历史/欢迎页共享整袋端口 | 保留 unavailable 占位 | 拆目录/生成/会话/历史/欢迎门禁等轴；写返回判别联合；handoff 改 app 回调；adapter 移 `app/` | creation 域 owner |
| FE712-07 | skills | G22a + G22 依赖袋 + G24 + G24b + 缺省工厂在 feature | `web/src/features/skills/model/ports.ts:20–64`（11 轴聚合；`:23 available`；`:31–63` 多处写返回 boolean/null；`:30 getSkillDetail null`）；`hooks/use-skill-install.ts:15,44`、`hooks/use-skill-editor-drawer.ts:15,50`、`hooks/use-ide-session.ts:48,163`、`hooks/use-plugin-center.ts:20,24,69,100`；`api/unavailable.ts` | 端口未按轴拆；写返回含糊并传播到 hook | 技能/插件/IDE 共用整袋端口 | 保留 unavailable 占位 | 按技能目录/详情/安装/IDE/插件拆轴；写返回判别联合；adapter 移 `app/` | skills 域 owner |
| FE712-08 | tasks | G22a + G24 + hook 传播（G26 clipboard/visibility 已于 §7.13 迁出） | `web/src/features/tasks/model/ports.ts:49–50`（`TasksPorts.available`）；`:33 exportDiagnostics` 返 `Promise<{bundleId}|null>`；`hooks/use-task-actions.ts:8–12,27,44,62,96`、`hooks/use-task-sync.ts:9,45`、`api/unavailable-ports.ts`。§7.13 已把 `hooks/use-copy-text.ts` → clipboard 端口、`hooks/use-visibility-refresh.ts` → visibility 端口 | 整域可用性布尔；写结果未分类；同步 hook 耦合整域端口 | 任务列表动作与状态钩子耦合整域端口 | 保留 unavailable 占位 | 去整域 available，按目录/动作/同步/元信息拆轴；写返回判别联合；adapter 移 `app/` | tasks 域 owner |
| FE712-09 | shortplay | G22a + hook 写传播 + 跨域画布动作 | `web/src/features/shortplay/model/ports.ts:64,73–74`（`ensureEpisodeCanvas` 跨域交接、整域 `available`）；`hooks/use-shortplay-create.ts:43,87`、`hooks/use-shortplay-detail.ts:18`、`hooks/use-shortplay-settings.ts:16,52`；`api/unavailable-ports.ts` | 整域可用性布尔；hook 层写返回 boolean/null；画布创建动作混端口 | 详情/创建/设置共用整袋端口 | 保留 unavailable 占位 | 按项目/素材/设置/词汇/画布拆轴，跨域动作改 app 回调；hook 写结果分类化；adapter 移 `app/` | shortplay 域 owner |
| FE712-10 | drama | G24b 读 null（残项） | `web/src/features/drama/model/ports.ts:54` `getProject(): Promise<DramaProject | null>` | 读模型合同未落地，实体缺失与请求失败尚未区分 | 项目详情页用 `null` 表不可用/不存在 | 页面既有空态；待读模型合同对齐 | 合同定型后改分类读结果或明确 null 只表示“不存在” | drama 域 owner |
| FE712-11 | canvas（只读，不改） | G23 + G26 + G27（G32 名册白名单） | `web/src/features/canvas/hooks/use-perf-probe.ts:34`；`hooks/use-theme-signature.ts:14,25`；`hooks/use-canvas-clipboard.ts:10`；`ui/canvas-mini-map.tsx:50,164` | canvas 并发会话既有实现早于 §7.12；本轮约束禁止触碰 `features/canvas/**` | 性能探针读 `window.location`；主题观测经 MutationObserver/class；设备 IO 在 G32 IO 名册白名单内（clipboard / dpr / getComputedStyle / MutationObserver / classList） | 保持现状，仅观测；G26/G27 保持 advisory；G32 硬判仅放行名册内三文件，名册删除即更严 | canvas owner 在自身批次清理私有观测与 clipboard；清理后从 G32 名册移除对应条目并把 G26/G27 升硬判；不阻塞其它域 | canvas 并发改动 owner |

## 4. 说明

- 上述债务均为结构与契约类软门禁；不涉及安全边界、owner 归属、计费/退款、幂等、数据完整性等硬门禁。
- G23/G22a/G24/G26/G27 在对应存量清零或完成设计裁定（设备 IO 端口化边界、读 null 语义）后，可逐项由 advisory 升为硬判；升级时须同步本台账与 `guard.test.ts` 夹具。
- 三域重构后：ecommerce / workbench 无 advisory 命中；drama 仅剩 FE712-10 一条读 null 观测。

## 5. §7.13 前端基础包 / 能力包落地（2026-12-17 收紧口径）

> 口径：设备 IO 按「跨域同源原语进 `foundation/device`，单域私有观测留域内」；能力包与后端 `backend/capability/*` 同名同边界，只做合同、端口与真实适配器，不含 JSX 与业务域语义。

### 5.1 落地清单

| 包 / 落点 | 内容 | 边界 / 守卫 |
| --- | --- | --- |
| `web/src/foundation/result/` | `Result<T,E>` / `ok` / `err` 纯类型与窄测 | 无 IO / 无浏览器 API；G28 |
| `web/src/foundation/http/` | `HttpError`（`status/reason?/code?`）、`FetchLike`、`requestJson<T>` 信封解包 | 不依赖 features/capabilities/app/shared/services；G28 |
| `web/src/foundation/device/` | 四轴窄端口 `ClipboardPort` / `DownloadPort` / `VisibilityPort` / `ViewportPort`；唯一浏览器适配 `browser-device.ts`（`createBrowserDevicePorts()` 深路径仅 app import）；`fake-device.ts`；门面 `index.ts` 不导出浏览器适配器 | 端口只收原语，不含 toast / i18n / 重试 / 权限；G32 白名单 |
| `web/src/foundation/storage/` | `LocalKvPort` / `AsyncKvPort` 纯类型；`browser-storage.ts`（localStorage + localforage 唯一适配，仅 app import）；`fake-storage.ts` | 不认识 canvasId / 投影 DTO；key 组合留 app；G32 白名单 |
| `web/src/shared/device/` | `DeviceProvider` + `useDevice()`；无 Provider 明确 throw；无全局单例 / prop drilling | app 注入唯一浏览器实现；feature hook 内取轴；测试换 fake Provider |
| `web/src/services/api/http.ts` | 暂留为转发门面（再导出 `@/foundation/http`），供未迁移的 canvas 使用 | 见 FE713-01 |
| `web/src/services/storage/` | 已删除；`app/providers/canvas-session.tsx` 改为 `useDevice()` 的 download 轴 + `foundation/storage` 组合 key（投影 `${scope}::${canvasId}`、视口偏好 `canvas.viewport.v1:${scope}:${canvasId}`） | 不动 `features/canvas/**`；见 FE713-07 |
| `web/src/capabilities/identity/` | `contracts.ts`（snake_case wire DTO + `IdentityError`）、`ports.ts`（AccountSession / Credential / Profile / OAuth 四轴）、`adapter.ts`（`createIdentityAdapter({baseUrl?, fetchImpl})`）、`adapter.test.ts`、`index.ts` | 对齐 `/identity/*`；`credentials:'include'`；错误 `{code,message}` 分类；无 JSX / React；G29/G30 |
| `web/src/capabilities/assets/` | `contracts.ts`（PascalCase 嵌套 wire + `AssetsError`）、`ports.ts`（Quota / Resource / Ingest / Catalog / Probe 五轴）、`adapter.ts`（`createAssetsAdapter`）、`adapter.test.ts`、`index.ts` | 对齐 `/assets/*` caller 路由；errors 分类；无 JSX / React；G29/G30 |
| `web/src/app/providers/app-providers.tsx` | 注入 `DeviceProvider`（模块级单一 `createBrowserDevicePorts()`），位于 `CanvasSessionProvider` 外层 | app 独占装配 |
| `web/src/app/adapters/` | `capability-runtime.ts`（baseUrl / fetch 注入）、`identity-auth-ports.ts`、`account-capability-ports.ts`、`assets-capability-ports.ts`、`adapters.test.ts` | 只翻译真实接口，缺面无假成功；feature 不 import `@/capabilities/*` 实现（G31） |
| 路由接线 | `account-route.tsx` 注入 identity→account；`assets-route.tsx` 注入 assets→assets；`auth-scene-route.tsx` 与 `app.tsx` AuthDialogHost 注入 identity→auth-scene（lazy 内组合 fallback + 能力端口，保留路由分包） | 不修改 feature 端口签名与 feature 内 unavailable 回退 |

### 5.2 设备 IO 迁移结果（非 canvas）

- 已迁：`features/account/hooks/use-copy-text.ts`、`features/agent/hooks/use-copy-text.ts`、`features/tasks/hooks/use-copy-text.ts`（clipboard）；`features/agent/hooks/use-debug-export.ts`（对象 URL + 下载原语）；`features/agent/hooks/use-agent-panel-layout.ts`（viewport size + resize 订阅）；`features/tasks/hooks/use-visibility-refresh.ts`（visibility current + subscribe）。
- 留域内：toast / i18n 文案 / 重试 / 权限提示 / 复制复位计时器；canvas 的 dpr / `getComputedStyle` / `MutationObserver` / 主题 `classList` 读取仍在 canvas，登记 FE712-11；热路径不新增每帧 hook/context 读取（agent 布局缓存尺寸，resize 才更新）。

### 5.3 守卫 §7.13 增量

| 规则 | 级别 | 判定 |
| --- | --- | --- |
| G28 | 硬判 | `foundation/**` 不得（值/类型）import `@/features/*`、`@/capabilities/*`、`@/app/*`、`@/shared/*`、`@/services/*` |
| G29 | 硬判 | `capabilities/**` 不得 import features/app/services/shared；跨能力包值导入即红，`import type` 放行；仅 `@/foundation/*` 与本包相对可依赖 |
| G30 | 硬判 | `capabilities/**` 禁 `.tsx` / `react` / JSX / 状态仓创建 |
| G31 | 硬判 | `features/**` 生产文件不得值导入 `@/capabilities/*`；仅 `import type` 放行 |
| G32 | 硬判 | 浏览器/设备 API（clipboard / 对象 URL / createElement / visibilityState / innerWidth·innerHeight·devicePixelRatio / getComputedStyle / MutationObserver / classList 主题读）只允许 `foundation/device/browser-device.ts`、`foundation/storage/browser-storage.ts` + 显式 canvas 私有观测名册 3 文件；名册条目删除即更严；测试文件跳过 |
| G26/G27 | advisory | 非 canvas 同源原语已清零；仅剩 canvas 名册债务，待 canvas owner 清理后转硬判 |
| G33 | 对照说明 | 适配器合法落点 `app/`、`capabilities/<name>/adapter.ts`、`services/api/*`（不另建闸门） |

- 无数量闸门；每条新增规则均有「写错就红、删掉即绿」夹具（`web/scripts/guard.test.ts` 23 pass）。

### 5.4 本批验证记录（窄测）

- `bun x tsc --noEmit -p .`：通过。
- `bun test src/foundation src/capabilities src/shared/device src/app/adapters`：43 pass / 0 fail。
- `bun test src/features/account src/features/agent src/features/tasks`：81 pass / 0 fail。
- `bun test scripts/guard.test.ts`：23 pass / 0 fail。
- `node scripts/guard.mjs`：通过（677 文件）；G28–G32 零命中；G26/G27 仅 canvas 名册债务。
- 后端 `backend/**`、`features/canvas/**` 未改动。

## 6. FE713 债务与后端 / 消费面缺口（2026-12-17）

> 级别均为软门禁；后端合同缺口只登记、不修改 `backend/**`、不在前端伪造端点或假成功。

| ID | 归属 | 证据 / 现状 | 根因 | 影响路径 | 临时方案 | 退出条件 | 负责人 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| FE713-01 | 装配 / canvas | `web/src/services/api/http.ts` 为转发门面；`features/canvas/api/http-transport.ts` 仍从 `@/services/api/http` 导入 | 本轮禁止改 `features/canvas/**`，无法同批删旧门面 | `foundation/http` 与旧门面并存，易被新代码误引 | 新代码只从 `@/foundation/http` 导入；门面仅转发 | canvas owner 把 http-transport 改到 `@/foundation/http` 后删除 `services/api/http.ts`，同步更新守卫/测试 | canvas owner |
| FE713-02 | 后端能力面 | `docs/build/frontend-foundation-capability-recon-2026-12-17.md`：后端有 HTTP 面的为 identity / assets / billing / audit / policysettings / channeladmin / logicalmodel；`generation` / `provider` / `protocol` 无 HTTP 面；AGENTS §3.1 列出的 `task` / `eventbus` / `storage` / `authz` / `skills` / `tools` 后端目录尚不存在 | 后端能力包分批落地，HTTP 面未齐全 | 前端无法为这些轴建真实适配器；对应域页面保持未接入占位 | 只读侦察记录缺口；前端不建包、不伪造合同；域端口维持现有不可用/空态 | 后端提供对应 `api/` + HTTP surface 合同；前端再按 capabilities 模板建包接线 | 后端 owner + 集成者 |
| FE713-03 | identity / auth-scene | **公开登录配置已接（2026-12-18）**：后端 identity 新增 `GET /identity/settings`（`PublicAuthSettings`/`OidcProviderView` DTO + `Module.PublicSettings` + surface 自有 `PublicSettingsSource` 窄端口，assembly 注入 `PublicSettings: module`）；前端 `capabilities/identity` 新增 `PublicSettingsPort.getPublicSettings` + wire→DTO 翻译，`identity-auth-ports.ts` 的 `loadSettings` 已走真实读取并抛分类化失败（不冒充成功）。**残留**：共享画布摘要端点仍缺 | 分享画布摘要依赖 canvas 分享合同（B-01/B-02）尚未实现；Profile 无头像 URL / OAuth 提供方字段 | `loadSettings` 不再返回 `available:false`，登录/注册表单可用；`loadSharedCanvas` 仍走 fallback，`account` 的 avatarUrl / oauthProvider 仍为 null，偏好/模型默认/模板/记忆/反馈/推广/诊断无合同 | `loadSharedCanvas` 沿用 fallback 拒绝，不伪造；公开配置失败抛分类化 `AuthFailure` | 剩余：后端提供共享画布摘要（或公开聚合面）后把 `loadSharedCanvas` 换成真实读取；账号资料扩展另案 | 后端 identity/canvas / 集成者 |
| FE713-04 | auth-scene / identity | `web/src/app/auth-scene/api/ports.ts` 仅声明 `login` 无 `register`；`auth-login-form.tsx` 注册模式仍调用 `login(input)` | 旧 AuthPorts 接口未区分登录与注册，能力包已暴露 `/identity/register` | 无法把注册按钮接到对应能力方法 | 本轮保持 AuthPorts 形状；identity 能力包已提供 `register` 待消费 | 扩展 AuthPorts 增加 `register`（或等价判别输入）并在表单按 mode 分派，补窄测 | auth-scene owner |
| FE713-05 | assets / 后端 assets | `features/assets` 域端口与后端 capability 形状不一致：无 catalog list / folders GET；无 restore / purge；probe 域以 uploadKey、后端以字节；uploadChunk 缺 bytes；complete/register 返回 Resource 非完整 AssetItem；无 ark / external；assets 嵌套 DTO 无 json tag 为 PascalCase wire | 后端 catalog / 回收站 / 探测 / 上传合同与前端域端口尚未对齐 | `assets-capability-ports.ts` 只接 quota / access.resolve / ingest.reserve / deletion.remove；`available` 暂沿用 false，素材页仍 disabled 占位 | 适配器保持真实翻译与 fallback 拒绝，不假成功；登记 PascalCase wire 风险，后端补 tag 时同步前端 | 后端补齐目录列表 / 回收站 / 上传字节合同并补 json tag 或稳定 wire；assets 域按轴整形（FE712-05）后启用 | 后端 assets + assets 域 owner |
| FE713-06 | foundation/storage | `foundation/storage/browser-storage.ts` localforage 使用新实例 storeName `foundation_kv`；旧 `services/storage/projection-localforage.ts` 用 `canvas_projection`，本批删除旧适配未做数据迁移 | §7.13 要求 foundation 通用存储不携带 canvas 语义，key 组合上移 app 后实例名统一 | 既有本地视觉边投影（非权威本地数据）不会从旧 store 读出；视口偏好 key 不变（localStorage）不受影响 | 本地视觉边是本地投影、不入库、不跨设备；接受重新开始，不写迁移兼容层 | 若后续需要保留旧本地投影，由 canvas owner 在装配层一次性读旧 store 或确认可丢弃后清理旧 store | canvas owner / 集成者 |
| FE713-07 | 守卫 / canvas | G26/G27 仍为 advisory，仅剩 canvas 名册 3 文件命中（clipboard、dpr/getComputedStyle、MutationObserver、主题 classList） | canvas 并发约束未清除，G32 以显式名册放行 | 若忘登记新私有观测，G32 会红；若 canvas 清理后未删名册，白名单会过宽 | 名册最小化 3 文件，删除条目即更严；G26/G27 保持观测 | canvas owner 清理私有观测并改用 theme provider 订阅 / 设备端口后，从 G32 名册移除条目并同步 G26/G27 升硬判与夹具 | canvas owner + 集成者 |
| FE713-08 | capabilities 后续 | billing / logicalmodel 有后端 HTTP 面但本轮未建前端包；policysettings / audit / channeladmin 暂缓；generation / provider / protocol 后端无 HTTP 面不建前端包 | 首批只落地 identity + assets，按后端合同成熟度排序 | 对应域仍走各自 unavailable 占位 | 报告列出第二批候选；不先建空壳 | 后端合同稳定且域端口按轴整形后，按同一四件套模板建包并接装配 | 集成者 |

## 7. FE713 后续闭环：登录门禁 + 弹框（2026-12-18，批次 A/B/C 追加，不改写上文）

**结论**：登录门禁与弹框闭环已补齐；`FE713-03` / `FE713-04` 的后端合同缺口按原条目保留，本批未消解也未扩大。

**三批语义（单一真源 = `GET /identity/profile` 解析出的 `profile`）**

| 批次 | 语义 |
| --- | --- |
| A | `identity-session.tsx` 暴露 `isAuthenticated = profile !== null`（fail-closed）；`RequireAuth` 弹框模式：loading → `null`、未登录 → effect 内 `openDialog('login', pathname+search)` + 轻量占位、已登录 → children；`RequireRole` 保持 loading → `null`、role 不符 → `Navigate('/')`。 |
| B | 弹窗宿主登录成功 → `closeDialog()` + `useRefreshIdentitySession()` 原地 invalidate profile，Router 外不 navigate；页面级登录成功 → refresh + `navigate(resolveSafeNext(?next), {replace:true})`；新增 `model/safe-next.ts` 防开放重定向及单测。 |
| C | `RequireAuth` 挂到 `AppShell` 父路由，工作区全量受保护；独立场景路由保持兄弟节点不套守卫；分享页补登录后分享数据 reload。 |

**本批（C）改动文件清单（严格写域）**

- `web/src/app/router.tsx:27,42-43,48-52`：import `RequireAuth`，`path:'/'` 父路由 element 改为 `<RequireAuth><AppShell /></RequireAuth>`；`/login` `/register` `/forgot-password` `/welcome` `/share/canvas/:token` 仍在最外层（`:89-93`），位置未动。
- `web/src/app/routes/route-guards.test.tsx:255-322`：新增 4 条断言：真实 router 结构（父路由 = RequireAuth、children = AppShell、公开路由不被包、admin/* 仍是 RequireRole）+ 未登录 admin 只被外层拦截（弹框打开、URL 仍 `/admin`、既不渲染 ADMIN_VIEW 也不跳 HOME_VIEW）+ 已登录 viewer 仍被内层 RequireRole 重定向 + 已登录 admin 双门放行。
- `web/src/app/auth-scene/ui/share-canvas-scene.tsx:26,28-35`：订阅 `useIdentitySession().isAuthenticated`，`useRef` 记录上一次值，仅 false→true 跳变时调 `reload()`；初始已登录由 `useSharedCanvas` 挂载加载覆盖，不重复请求；未改 store / app / router 结构。

**admin/auth 交互结论（已由窄测覆盖）**：未登录访问 `admin/*` → 外层 `RequireAuth` 返回占位并开弹框，children（含 `RequireRole`）不 mount，无 `Navigate('/')` 冲突；已登录非 admin → 外层放行、内层 `RequireRole` 重定向 `/`；已登录 admin → 双门放行。

**全量验证（web 目录）**：`bun run typecheck` 通过；`bun test src/app/routes/route-guards.test.tsx --isolate` 12 pass / 0 fail；`bun test --isolate` **1001 pass / 0 fail**（基线 997 + 本批 4 条）；`bun run lint`（guard.mjs）通过（822 文件，仅既有 advisory，无新增命中）；`bun run i18n:check` 注册表一致（2244 keys × 2 locales）。未执行 `git commit` / `git push`。

**残留**：`FE713-03` 共享画布摘要端点仍缺（分享数据仍走 unavailable fallback，登录后 reload 只重发请求）；`FE713-04` 注册仍复用 `login`（未在本批授权范围）。本批无新增残留。未改 `AGENTS.md`，未改 `route-guards.tsx` / `identity-session.tsx` / `auth-dialog-host.tsx` / `auth-scene.tsx` / `safe-next.ts` / `route-modules.ts` / `app.tsx` / `app-providers.tsx` / `query-client.ts` / i18n / 后端。

## 8. 门禁范围修正：游客白名单 + 纯弹框（2026-12-19，对齐 pr3 边界）

**背景**：用户对照 pr3 指出——首页不拦、只有 scope 到账号的页面才拦；且拦截时应直接弹登录框，不显示文字占位。审计确认属实：新项目此前 `RequireAuth` 挂 `path:'/'` 父路由，首页 `/`（`home-page.tsx` 用 `createUnavailableCreationPorts`，不读账号数据）被误拦；未登录渲染「请先登录以继续。」文字占位。

**方案（白名单派生，router.tsx 结构不动）**：
- `route-paths.ts`（零依赖纯函数，声明单一真源）：新增 `isGuestWorkspacePath(pathname)`，白名单精确为 `/` 与 `/create`（去尾斜杠精确匹配，非前缀，避免 `/create/xxx` 误放行）。游客落地/创作入口无需账号 scope，`/create` 用 unavailable ports 游客放行安全。
- `route-guards.tsx` `RequireAuth`：`guest` 优先于.loading/auth 门禁直接放行（profile pending 不阻塞首页/创作页）；非白名单保留 fail-closed dialog 模式——loading→null、未登录→effect 内 `openDialog('login', next)` + `return null`（**删除文字占位**，只弹框）；已登录→children。删除 `useT` import 与 `app.auth.required` 文案引用。
- 文案清理：`app/messages/{zh-CN,en-US}.ts` 删除 `app.auth.required`（上一轮为裸 key 修复新增，本轮占位文字取消后成孤儿）；`bun run i18n:gen` 重生成 registry（2245 → 2244 keys）。
- `requireRole` / `RequireFeature` / 登录成功闭环（批次 B）/ router 挂载（批次 C）/ 分享页 reload 均未动。

**为何不用路由分层方案**：把首页移出受保护父路由需重排 `path:'/'` 路由结构 + 首页自带整页布局容器（脱离 AppShell 的 `h-full`），改动面大且动 admin/auth 交互；白名单方案只改守卫与声明，语义与 pr3 的 `allowAnonymous` 同构。

**改动文件清单**：`web/src/app/routes/{route-paths.ts,route-paths.test.ts,route-guards.tsx,route-guards.test.tsx}`（批次 A，子 agent）+ `web/src/app/messages/{zh-CN.ts,en-US.ts}` + `web/src/i18n/generated/registry.ts`（批次 B，集成者）+ 本台账。

**全量验证（web 目录，集成者亲自重跑）**：`bun run typecheck` 通过；`bun test --isolate` **1011 pass / 0 fail**（1005 基线 + 白名单/去文字窄测）；`bun run lint` guard 通过（822 文件，仅既有 G22a/G24 advisory）；`bun run i18n:check` 一致（2244 keys × 2 locales）；`bun run build` ✓（674ms）。

**残留**：pr3 的「游客起草、提交产生账号数据时才弹登录」新项目未接（`/create` 写操作当前经 unavailable ports 返回 null，不弹框）——属后续功能增强，不在本批。未 git commit / push（含上轮 `vite.config.ts` rewrite 修复一并待提交）。

## 9. 游客起草发送门禁（2026-12-19，补齐 §8 残留）

**目标**：对齐 pr3 `openAuth({ preferDialog: true })`——游客在 `/` 与 `/create` 起草，点发送时未登录则弹全局登录框；登录后原地恢复、草稿（组件 state）保留。generation 后端链路未接是既定缺口，不造假：未登录分支不调 `submitGeneration`、不追加假消息。

**架构落点（依赖方向约束）**：features 层禁止反向 import app 层；auth gate 以 callback prop `onRequireAuth?: () => boolean` 从 app 装配层注入，不塞进 `CreationPorts`（保持纯后端能力端口语义）。`AuthDialogHost` 成功时只 closeDialog + refreshIdentitySession、原地恢复（void next），草稿天然保留，未改该文件。

**改动（子 agent `creation-auth-gate`，集成者复核并清死参数）**：
- `hooks/use-creation-session.ts`：`useCreationSession(ports, onRequireAuth?)`；submit 闸门顺序 = 草稿校验 → 登录门禁 → 端口可用性 → 提交。`false` 即中止。
- `ui/create-page.tsx` / `ui/home-page.tsx`：透传 `onRequireAuth`，未注入时默认放行（独立 mount 场景不变）。
- `ui/thread/composer.tsx` / `ui/landing/hero-composer.tsx`：发送按钮 `disabled` 从 `!canSubmitDraft || !ports.available` 改为 `!canSubmitDraft`，使游客草稿非空可点、从而触发弹框；集成者顺手移除 `ThreadComposer` 因此变死的 `ports` prop（`LandingHero.ports` 仍用于缺口文案，保留）。
- `app/routes/creation-route.tsx`：`useCreationSubmitGate()` 用 `useIdentitySession().isAuthenticated` + `useAuthDialogStore.openDialog` + `useLocation` 组装 gate，注入 `CreationHomeRoute` / `CreationSessionRoute` 两条懒路由；改 `router.tsx` / `route-modules.ts` 均不需要（props 类型自动推导）。
- `ui/creation-pages.mount.test.tsx`：+4 窄测（gate false 不调端口不造假消息 / gate true 走端口 / 未注入默认放行 / 两页按钮 disabled 只由草稿决定）。

**全量验证（集成者重跑）**：`bun run typecheck` ✓；`bun test --isolate` **1015 pass / 0 fail**（1011 + 本批 4）；`bun run lint` guard ✓（822 文件，仅既有 advisory）；`bun run i18n:check` 一致（2244 keys × 2 locales）；`bun run build` ✓（558ms）。无新增 i18n key。

**残留**：① profile 加载中 `isAuthenticated=false`，极早点击会弹框；登录后需再次点发送（草稿保留）——按拍板契约未引入 `isLoading` 判定；② generation 后端链路（B-03/B-04）仍未接，已登录点发送走 unavailable 返回 null，属既定缺口。

## 10. profile 加载中等待门禁（2026-12-19，补齐 §9 残留①）

**目标**：消除「profile 加载中 `isAuthenticated=false` 导致极早点击误弹框」。做到**等待 profile 稳定后一次点击搞定**——已登录自动继续提交，确未登录才弹框；不是静默中止让用户二次点击。

**可行性取证（集成者）**：`bun test` 探针验证 `queryClient.fetchQuery({queryKey: 已在途的 key})` 会等待在途 query 完成并返回稳定结果，不产生第二真源。TanStack Query 5.108.7。

**改动（子 agent `profile-gate-async`，集成者复核）**：
- `providers/identity-session.tsx`：新增 `useIdentitySessionGate(): () => Promise<boolean>`——await `fetchQuery({queryKey: IDENTITY_PROFILE_QUERY_KEY})`（省略 queryFn，复用 Provider 已注册的同 key 查询），按 `profile !== null` 判定；查询未注册抛错时 catch 返回 false（fail-closed → 弹框）。与 `useIdentitySession` 的即时快照区分，是「等待会话稳定」的唯一入口。
- `app/routes/creation-route.tsx`：`useCreationSubmitGate()` 改 async，await `ensureSession()` 后再判，契约 `() => Promise<boolean>`；未登录才 `openDialog`。
- `hooks/use-creation-session.ts`：`onRequireAuth` 放宽为 `() => boolean | Promise<boolean>`，submit 内 `await onRequireAuth()`；闸门顺序不变。create-page/home-page prop 类型同步放宽。
- 测试：`identity-session.test.tsx` +2 例（pending→已登录 true / pending→null false，断言 `loadCalls()===1` 证复用不二次取数）；`creation-pages.mount.test.tsx` +1 例异步 gate（resolve 前不调端口不造假消息，true 继续 / false 中止）。

**全量验证（集成者重跑）**：`bun run typecheck` ✓；`bun test --isolate` **1018 pass / 0 fail**（1015 + 本批 3）；`bun run lint` guard ✓（822 文件，仅既有 advisory）；`bun run i18n:check` 一致（2244 keys × 2 locales）；`bun run build` ✓（838ms）。无新增 i18n key。

**残留**：仅剩 §9 残留②——generation 后端链路（B-03/B-04）未接，已登录点发送走 unavailable 返回 null，属既定缺口。并发 session 产物 `docs/build/recon/2026-12-19-admin-settings-gap/` 非本批写域，未触碰。