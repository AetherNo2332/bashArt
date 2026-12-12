# 前端加载速度剩余优化点侦察（2026-12-09）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中「已落地」清单与体积数字为当日快照；`project.tsx` 拆分与 i18n 拆块之后可能已有增量。
> 前端分层与守卫现状见权威文档 §7。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 结论先行：已落地的 i18n 按语言拆块、`project.tsx` 38 个 modal 拆块、INEFFECTIVE_DYNAMIC_IMPORT 修复、路由 lazy + 空闲预取、重型库懒加载、字体 unicode-range 分片、部署层 hash 长缓存/br/gzip、JS chunk 失败恢复，本轮不重复提。剩余最高 ROI 集中在 **启动串行链、预取错配、鉴权 hydrate 阻塞、CSS 关键路径、画布媒体并发**。
>
> 本文是只读侦察结果；未改任何生产/测试代码，未改已有 md，未执行 `vite build`。原因：任务硬约束为「唯一允许写入的是本文」，而构建即使输出到 `web/dist-loadagent` 也会写文件；因此改用源码证据 + 只读 gzip 估算 + 既有实测数字代替独立构建测量。

## 0. 口径与证据状态

| 标记 | 含义 |
| --- | --- |
| 代码已确认 | 源码中可直接读到串行等待、条件分支、import、并发上限；不是推测。 |
| 待实测假设 | 由代码链路推导出的收益，数值必须在施工前用 build / Performance API / Network 复核。 |
| 既有实测 | 引自 `docs/design/frontend-canvas-load-perf-2026-12-09.md:87-92` 等已有落档，不重新声明为本轮实测。 |
| 只读估算 | 本轮用 `gzip -9` 对源文件/依赖文件估算，非构建产物 gzip。 |

不重复项复核：i18n 单语言 chunk 52-61 KB gzip、首屏 i18n runtime 3.2 KB（`docs/design/frontend-canvas-load-perf-2026-12-09.md:88`）；project 主块 292,269 B gzip（`docs/design/frontend-canvas-load-perf-2026-12-09.md:89`）；资源失败恢复只覆盖 JS chunk 的缺口已落档（`docs/design/frontend-pseudo-static-and-load-opt-research-2026-12-09.md:118-126`）。

---

## 1. 剩余优化点总表

| # | 优化点 | 状态 | 量化收益（口径） | ROI / 风险 | 施工入口 | 验证方法 |
| --- | --- | --- | --- | --- | --- | --- |
| R1 | 预取错配：直接 `/canvas/:id` 不预取本路由，进入画布后却空闲预取 11 个侧栏页 | 代码已确认；收益待实测 | 既有实测：project 主块 292 KB gzip；直接深链可把这段下载与鉴权/local hydrate 重叠，省约 1 个 RTT + 292 KB 关键路径等待；同时取消最多 11 个无关 chunk 的后台竞争（总量需 build 实测） | **高 / 中低** | `web/src/routes/workspace-route-modules.ts:73-78`、`web/src/components/auth/auth-session-hydrator.tsx:17-49`、`web/src/layouts/user-layout.tsx:51-54` | Network 看 `/canvas/:id` 的 project chunk 是否早于 `/auth/session` 返回；确认 `projectLoaded` 前不出现侧栏页 chunk；无顶层 `translate()` key 固化 |
| R2 | 启动入口串行：等 `i18nReady` 后才 import 应用/welcome，welcome API 更晚发出 | 代码已确认；收益待实测 | 既有实测：单语言 chunk ≤61 KB gzip；可把 application/welcome chunk 的下载与 locale chunk 重叠，welcome 再省 1 个 `/public/welcome` RTT（数值依赖 RTT/CDN） | **高（welcome）/ 中（workspace）/ 中** | `web/src/main.tsx:10-24`、`web/src/welcome-application.tsx:8-15`、`web/index.html:71-73` | Waterfall 对比 chunk start time；`i18nReady` 后再求值应用模块，断言 `CANVAS_TEXT_DETECTION_UNSUPPORTED` 不是 key（`:8`） |
| R3 | 鉴权 hydrate 全有全无：`hydrated` 等本地 6 个 store + 远端基线完成后才 true | 代码已确认；收益待实测 | 代码确认 6 个 `persist.rehydrate()` + `initializeRemoteUserDataSession()` 串行在 `setHydrated(true)` 前；估算冷启动/大项目可省 100-800 ms（低端机或大 IndexedDB 更高） | **高 / 高** | `web/src/components/auth/auth-session-hydrator.tsx:27-49,68`、`web/src/lib/user-session.ts:55-87,101-133`、`web/src/stores/use-user-store.ts:92,105` | 诊断事件 `startup.auth_session_ready → startup.workspace_ready` 时间差；脏草稿、账号切换、生成任务抢跑回归 |
| R4 | 全局 CSS 进入渲染关键路径，`index.html` 只有加载条级 critical CSS | 代码已确认；收益待实测 | 只读估算：`web/src/styles/globals.css` 823,897 B / gzip 125,356 B（`gzip -9` 源文件口径）；若拆出非 shell 部分，预计首屏 CSS 少 40-80 KB gzip（需 build/Coverage 复核） | **中 / 中** | `web/src/application.tsx:3-7`、`web/index.html:11-69` | CSS Coverage、Render-Blocking 时间、LCP P75；对比首帧截图确认无 FOUC |
| R5 | 画布图片并发上限 4，和媒体 blob 下载上限 16 不一致 | 代码已确认；收益待实测 | 12 张可见图需约 3 轮（4 并发）；若小图提到 8，约 2 轮，估算省 1 个图片 RTT/解码轮次（100-300 ms，视网络与设备） | **中 / 中** | `web/src/services/canvas-image-loader.ts:3,158-187`、`web/src/components/cached-resource-image.tsx:48-56,61-83`、`web/src/services/resource-blob-cache.ts:33-34` | 大画布冷开 Network 并发、图片完成时间 P75、平移缩放 FPS、峰值内存 |
| R6 | Agent 头像视频在画布入口即 `preload="auto"` 并逐帧抠像 | 代码已确认；收益条件性 | 仅配置视频头像时触发；可能整段视频在画布冷启动下载；主循环每帧最多约 320px 边长像素处理（30-60fps 下约 10 万 px/帧量级） | **条件性中 / 中** | `web/src/components/agent/agent-panel-chrome.tsx:77-80`、`web/src/components/canvas/agent-avatar-video.tsx:22-46,99-111`、`web/src/components/agent/agent-panel-host.tsx:70-91` | 开/关视频头像配置对比视频请求起止时间、Long Task、首屏可交互；确认头像动画延迟可接受 |

---

## 2. R1：预取错配（最高优先级）

**结论**：直接打开 `/canvas/:id` 时，当前代码明确跳过了当前路由 chunk 的预取；而进入任意工作区后，又无条件按空闲队列预取 11 个侧栏页面。应把「当前路由」提前预取，把「非当前路由」延后或按画布状态取消。

### 证据（代码已确认）

| 证据 | 事实 |
| --- | --- |
| `web/src/routes/workspace-route-modules.ts:73-78` | `preloadWorkspaceRoute()` 对 `slug === "canvas" && segments.length > 1` 直接 `return`，既不 warm `canvas`，也不 warm `canvasProject`。 |
| `web/src/components/auth/auth-session-hydrator.tsx:41-49` | `preloadWorkspaceRoute(window.location.pathname)` 在 `applyUserSession(payload)` 成功后才调用；此时已等完 `/auth/session`、动态 import `user-session`、本地 hydrate 与远端初始化。 |
| `web/src/layouts/user-layout.tsx:28-29,51-54` | 即使识别为 `canvasEditor`，只要 `userId` 存在仍调用 `preloadWorkspaceNavigationPages()`。 |
| `web/src/routes/workspace-route-modules.ts:31-52` | 预取列表含 create/canvas/assets/projects/shortplays/tasks/skills/image/video/plugins/settings 共 11 项，逐个 idle 串行。 |
| `web/src/pages/canvas/use-canvas-project-lifecycle.ts:128-129,181-188` | 画布加载 effect 要等 `hydrated && sessionHydrated`；主块未到或数据未到时 `project.tsx:3117` 显示 `CanvasRefreshShell`。 |
| `docs/design/frontend-canvas-load-perf-2026-12-09.md:89` | project 主块既有实测 949,812 B / 292,269 B gzip。 |

### 收益与风险

- **量化（既有实测 + 估算口径）**：深链 `/canvas/:id` 的 292 KB gzip 主块目前落在鉴权/local hydrate 之后；把它提前到 `i18nReady` 之后即可与 `/auth/session`、IndexedDB 恢复重叠，减少关键路径约 1 个 RTT + 一段下载时间。取消画布页 11 个无关页预取可以避免数百 KB 级别的后台竞争，但总量必须 build 后按 chunk 汇总。
- **ROI/风险**：高收益、中低实现风险。风险一是未登录用户深链会多下载一个 chunk；风险二是若把预取放到 `i18nReady` 之前，会使 `web/src/components/canvas/canvas-node-text-detection.ts:6-8` 的模块顶层 `translate()` 固化 key。
- **边界**：这是应用层预取策略，不是部署层缓存问题。

### 施工入口与验证

- 入口：`web/src/routes/workspace-route-modules.ts:73-78` 让 `/canvas/:id` warm `canvasProject` 而不是直接 return；调用点上移到 `web/src/main.tsx:13` 之后（严格在 `await i18nReady` 之后）或 `web/src/components/auth/auth-session-hydrator.tsx:13-17` 的 effect 开头；`web/src/layouts/user-layout.tsx:51-54` 在 `canvasEditor` 时跳过 `preloadWorkspaceNavigationPages()` 或延迟到 `projectLoaded` 后。
- 验证：同一账号冷缓存打开 `/canvas/<id>`，记录 `project-*.js` 的 `PerformanceResourceTiming.startTime` 是否早于 `/auth/session` 响应；确认首屏未请求 11 个侧栏页 chunk；画布加载后断言 `CANVAS_TEXT_DETECTION_UNSUPPORTED` 是真实文案而非 `canvasB.textDetection.unsupported`。

---

## 3. R2：入口串行链与动态 entry 预取

**结论**：i18n gate 是必要的，但「等 gate 后才开始下载 application/welcome chunk」和「welcome API 在 welcome chunk 求值后才发出」不是必要的。可以把字节下载与 API 提前，模块求值仍留在 gate 后。

### 证据（代码已确认）

| 证据 | 事实 |
| --- | --- |
| `web/src/main.tsx:10-24` | `boot()` 先 `await i18nReady`，然后才 `import("./welcome-application")` 或 `import("./application")`；`appearanceReady` 在 gate 后才启动。 |
| `web/src/i18n/index.ts:17-20` | `i18nReady` 内部动态 `loadLocaleResources(locale)`，这是首屏新增的一跳。 |
| `web/src/welcome-application.tsx:8-15` | `/public/welcome` 在 welcome chunk 求值后才发出，API 成功后才 `createRoot`。 |
| `web/index.html:71-73` | 只有 `<script type="module" src="/src/main.tsx">`，没有 application/welcome 动态 entry 的 modulepreload。 |
| `web/src/components/canvas/canvas-node-text-detection.ts:6-8` | 顶层 `translate()` 固化，说明不能把动态 entry 的**求值**提前到 i18n 前。 |

### 收益与风险

- **量化（估算口径）**：
  - workspace：application entry chunk 可与 locale chunk 并行下载，节省上限为两者中较小的下载时间；locale chunk 既有实测 ≤61 KB gzip（`docs/design/frontend-canvas-load-perf-2026-12-09.md:88`）。
  - welcome：额外省一次 `/public/welcome` RTT；当前它排在 `i18nReady + welcome chunk load` 之后（`web/src/welcome-application.tsx:10`）。
- **ROI/风险**：welcome 高、workspace 中；实现风险中。 hashed chunk 名需要 Vite manifest/插件注入，不能手写固定路径；不要预取全部 6 个 locale chunk，否则把刚省下的字节又发出去。
- **应用层边界**：modulepreload 生成本质是构建产物能力；部署层只负责正确长缓存和压缩。

### 施工入口与验证

- 入口：`web/src/main.tsx:10-24` 中在 `await i18nReady` 前先保存 welcome API promise（仅 `/welcome`）；为 `./application` / `./welcome-application` 生成 build 期 modulepreload 提示，或由入口脚本在拿到 hash 后提前插入 `<link rel="modulepreload">`。`web/src/welcome-application.tsx:8-15` 改为消费缓存 promise。
- 验证：限制网络为 Fast 3G/高 RTT，比较 locale、application chunk、welcome API 的 start time；确认 `i18nReady` 仍在 `createRoot` 前完成；确认非 welcome 路径不请求 `/public/welcome`。

---

## 4. R3：鉴权 hydrate 全有全无阻塞工作区

**结论**：`user.hydrated` 同时承担「身份已知」和「用户数据完全就绪」两个语义，导致路由 chunk、页面渲染、预取都排在 IndexedDB 与远端基线之后。应拆成两层 ready。

### 证据（代码已确认）

| 证据 | 事实 |
| --- | --- |
| `web/src/components/auth/auth-session-hydrator.tsx:11-17,27-49,68` | 组件读 `hydrated`；`getAuthSession()` 后 logged-in 分支动态 import `user-session` 并 `await applyUserSession(payload)`，成功后才 `preloadWorkspaceRoute`；未 hydrated 时返回 `FullScreenLoader`。 |
| `web/src/lib/user-session.ts:55-87` | `applyUserSession()` 先 `setHydrated(false)`，随后 `switchUserStorageScope()`、写 user/features/limits，`await hydrateUserSessionData()`，`finally` 才 `setHydrated(true)`。 |
| `web/src/lib/user-session.ts:101-133` | `hydrateUserSessionData()` 串行执行 4 个 localForage 读、6 个 `persist.rehydrate()`、`initializeRemoteUserDataSession()`。 |
| `web/src/components/auth/require-auth.tsx:15` | 路由守卫只看 `hydrated`，未区分 auth-ready/data-ready。 |
| `web/src/stores/use-user-store.ts:92,105` | store 只有一个布尔 `hydrated`。 |

### 收益与风险

- **量化（待实测假设）**：代码确认有 6 个 store rehydrate + 远端基线串行；在有大画布/素材缓存的账号上，估算可把路由首帧提前 100-800 ms。收益不是确定值，必须用 `startup.auth_session_ready → startup.workspace_ready` 诊断时间差验证。
- **ROI/风险**：高收益、高风险。风险集中在脏草稿保护、生成任务抢跑、账号切换迟到写回；`web/src/lib/user-session.ts:81-86` 的注释已明确「缓存恢复和同步基线必须先于工作区开放」是既有安全语义，不能简单删除等待。
- **建议拆分**：`authHydrated`（身份 + features + limits 已写入）用于 `RequireAuth` / 路由 chunk；`workspaceDataReady` 用于画布编辑、生成、同步消费者。保留 `withRemoteUserDataSyncExclusive` 与 generation 守卫。

### 施工入口与验证

- 入口：`web/src/stores/use-user-store.ts:73,92,105` 新增 ready 状态；`web/src/lib/user-session.ts:73-87` 在写 user/features 后先置 `authHydrated`；`web/src/components/auth/auth-session-hydrator.tsx:68` 与 `web/src/components/auth/require-auth.tsx:15` 改用 auth-ready；`web/src/pages/canvas/use-canvas-project-lifecycle.ts:128-129` 决定继续等 data-ready 还是允许本地秒开。
- 验证：冷登录、热刷新、账号切换、带未同步草稿打开画布、打开画布即触发生成任务五条路径；对比 `startup.*` 诊断事件与跨账号泄漏检查。

---

## 5. R4：CSS 关键路径

**结论**：已有 `index.html` 内联加载条级 critical CSS，但真正的 UI CSS 仍由 application 入口静态导入，首屏渲染要等这一大段 CSS 完成解析。

### 证据（代码已确认）

| 证据 | 事实 |
| --- | --- |
| `web/src/application.tsx:3-7` | 静态 import `antd/dist/reset.css`、`globals.css`、3 个 shared CSS。 |
| `web/src/styles/globals.css:1-6` | 顶层再 `@import "tailwindcss"`、`tw-animate-css`、`shadcn/tailwind.css` 等。 |
| `web/index.html:11-69` | 只内联黑底 + 发丝进度条；没有 UI shell 的 critical CSS。 |
| 只读 gzip 估算 | `web/src/styles/globals.css` 823,897 B，源文件 `gzip -9` 125,356 B；不是构建产物口径，构建可能因 Tailwind 扫描变化。 |

### 收益与风险

- **量化（只读估算）**：125 KB gzip 源文件进入 application 的 CSS 关键路径；若 shell 只保留 tokens/loader/body 背景，预计首屏阻塞 CSS 降 40-80 KB gzip（待 build/Coverage 复核）。
- **ROI/风险**：中等 ROI、中等风险。拆分过度会造成 FOUC；Tailwind v4 的 utility 生成依赖内容扫描，不能简单复制半份 CSS。
- **应用层边界**：CSS 拆包是应用/构建层；压缩与长缓存仍由部署层负责，不重复建议。

### 施工入口与验证

- 入口：`web/src/application.tsx:3-7` 改为先加载 shell-critical CSS，`globals.css` 及 route/workbench 风格 CSS 在首帧后或对应路由加载；`web/index.html:11-69` 可扩展 shell 最小样式但不要塞完整 UI。
- 验证：Vite build 后查看 HTML 中 blocking `<link rel=stylesheet>`；Chrome Coverage 看首屏 CSS 使用率；LCP/布局偏移/截图对比；无 FOUC 后再放量。

---

## 6. R5：画布图片并发与媒体缓存边界

**结论**：资源访问签发已做得很好（100 条/16 ms 批量，`web/src/services/api/resources.ts:428-441`），无需重复建议；剩余问题是展示图片的并发上限 4 明显低于 blob 下载上限 16。

### 证据（代码已确认）

| 证据 | 事实 |
| --- | --- |
| `web/src/services/canvas-image-loader.ts:3,158-187` | `MAX_ACTIVE_IMAGE_PREPARATIONS = 4`，`pump()` 同时最多 4 个 `new Image()` 下载/解码。 |
| `web/src/components/cached-resource-image.tsx:48-56,61-83` | 远程图用 IntersectionObserver `rootMargin: 240px` 触发；随后先 `getResourceAccess()`，再 `prepareCanvasImage()`。 |
| `web/src/services/resource-blob-cache.ts:33-34` | 另一条字节缓存链路允许 16 个并发下载。 |
| `web/src/services/api/resources.ts:428-441` | display access 已批量，不是 N+1 请求；本项不重复提。 |

### 收益与风险

- **量化（待实测假设）**：12 张同时进入视口的图片按 4 并发约 3 轮；提到 8 并发约 2 轮，估算节省 1 个图片 RTT/解码轮次，约 100-300 ms。收益取决于图片是否同源、是否 CDN 命中、设备解码能力。
- **ROI/风险**：中收益、中风险。提高并发会增加内存峰值和大画布平移掉帧；`canvas-image-loader.ts:5-7` 的 48 张/1600 万像素/60 秒缓存上限必须保留。
- **施工入口**：`web/src/services/canvas-image-loader.ts:3,158-187` 做自适应并发（小缩略图 6-8、大图仍 4）；不要改 `cached-resource-image.tsx:48-56` 的视口门槛，那是已有的必要节流。

### 验证方法

构造 12/24 张图片节点画布，冷开记录最后一张可见图完成时间 P75；平移缩放 FPS；`performance.memory` 或 DevTools 堆峰值；与 4 并发基线对比。

---

## 7. R6：Agent 头像视频的画布冷启动成本（条件性）

**结论**：若实例配置了视频头像，Agent 启动器在画布页一挂载就下载并逐帧处理视频，而用户尚未打开 Agent 面板。

### 证据（代码已确认）

| 证据 | 事实 |
| --- | --- |
| `web/src/components/agent/agent-panel-host.tsx:70-91` | 页面声明 enabled 且 account 正常时，`DeclaredAgentPanel` 挂载；launcher 在 `open=false` 时仍存在。 |
| `web/src/components/agent/agent-panel-chrome.tsx:60-80` | `media` 存在时渲染 `AgentAvatarVideo`，没有 `paused` prop。 |
| `web/src/components/canvas/agent-avatar-video.tsx:22-46,99-111` | 逐帧 `drawImage/getImageData/putImageData` 抠像；`<video preload="auto" autoPlay>`。 |

### 收益与风险

- **量化（待实测假设）**：条件性明显。视频头像文件未给出固定大小，冷启动可能下载整段视频；主循环每帧处理上限约 320px 边长的像素（约 10 万 px/帧量级）。若无视频头像配置，收益为 0。
- **ROI/风险**：条件性中收益、中风险。改为 `preload="metadata"` 或延后播放会降低头像首帧即时性。
- **施工入口**：`web/src/components/agent/agent-panel-chrome.tsx:77-80` 根据 canvas `projectLoaded` / `requestIdleCallback` 控制视频挂载；`web/src/components/canvas/agent-avatar-video.tsx:99-111` 把 `preload="auto"` 改为 metadata，首帧或用户交互后再 play。

### 验证方法

分别开启/关闭视频头像配置，冷开画布对比视频请求是否发生在 project chunk/media 之前；记录 Long Task 与主线程 CPU；确认头像动画延迟可接受。

---

## 8. 边界归类：应用层 vs 部署层

| 类别 | 项目 | 判定 |
| --- | --- | --- |
| 应用层可做 | R1-R6、modulepreload 生成、CSS 拆分、API promise 提前发起 | 都由 web 源码/构建配置控制；本轮只侦察。 |
| 部署层可做 | hash 资源 immutable 长缓存、HTML no-cache、br/gzip、history fallback | 已在 `docs/design/frontend-pseudo-static-and-load-opt-research-2026-12-09.md:98-112` 建议，不重复。 |
| 部署层 + 应用层 | `/mediapipe/wasm/*` 等同源静态资源的缓存头、`/assets/*` 的 Content-Encoding | `web/src/lib/canvas/canvas-face-detector.worker.ts:45-46` 显示 MediaPipe WASM 走固定同源路径，需部署方确认长缓存/MIME；代码侧已懒加载，不重复。 |
| API 合并 | `/auth/session`、`/public/appearance`、`/model-catalog`、`/plugin-runtime` | `web/src/services/api/auth.ts:475-489` 已有 5 秒去重；`web/src/services/appearance-bootstrap.ts:5-26` 只去重 refresh，bootstrap 独立。未看到首屏确定重复请求；合并 bootstrap endpoint 是后端 + 前端联合项，需 RUM 证明 RTT 占比后再做。 |
| 不建议本轮做 | 字体 `unicode-range` 再分片、ffmpeg/three/tldraw 再懒加载、全语言 i18n 回退 | 已有实现/落档；`web/node_modules/@fontsource-variable/inter/index.css:1-68` 与 `jetbrains-mono/index.css:1-58` 已 `font-display:swap` + `unicode-range`。 |

---

## 9. 独立构建测量说明

本轮**未执行**独立构建，原因是任务硬约束「唯一允许写入的是本文」；`vite build --outDir web/dist-loadagent` 会创建新目录和文件，违反该约束。未覆盖、未删除 `web/dist` 或任何已有产物。可核对的替代数据：

| 数据 | 来源与口径 |
| --- | --- |
| project 主块 292,269 B gzip | `docs/design/frontend-canvas-load-perf-2026-12-09.md:89`，既有构建实测。 |
| i18n 单语言 chunk 52-61 KB gzip | `docs/design/frontend-canvas-load-perf-2026-12-09.md:88`，既有构建实测。 |
| `globals.css` 823,897 B / gzip 125,356 B | 本轮 `wc -c` + `gzip -9 -c` 只读估算，源文件口径。 |
| fontsource CSS 约 592/591 B gzip | 本轮 `gzip -9 -c` 只读估算；实际 woff2 由 `unicode-range` 决定按需下载。 |

后续施工前如需精确 chunk 数，建议在获得写入授权后执行 `cd web && /g/dev/bun/bun run build -- --outDir dist-loadagent`，对比 `dist-loadagent/assets` 与本文口径，用完仅删除该临时目录。
