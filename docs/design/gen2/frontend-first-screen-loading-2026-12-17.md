# 前端首屏加载与渐进式预取设计（2026-12-17）

> 本文是新项目 bashArt-greenfield 前端首屏加载的**独立设计定稿**：目标、不变量、启动时序、模块边界、性能预算与验收口径。
> 实现落点均在本仓库 `web/`；与旧项目 `open-ai-canvas-pr3` 的历史报告无迁移/兼容关系。

## 1. 目标与不变量

**目标**：让用户更快看到「当前页面的内容」——不是更快看到空壳或 Suspense 占位；其他页面与全局非首屏组件在首屏内容提交后于浏览器空闲期后台加载，切页时直接同步出内容。

**不变量**：

1. **入口轻壳**：入口 chunk 的静态 import 闭包不得包含 React、路由表或任何 feature 实现；只允许 i18n 内核与零依赖的路径/加载器小模块（`bundle-guard` B3 守）。
2. **当前页只付当前页的首屏成本**：启动门只等 `app` 文案 + 当前路由域文案；其他域文案与模块随路由预热 / 空闲预取按需加载。
3. **路由加载与预取同一组件实例**：预取完成的页面首次渲染同步出内容，不先挂起一次再闪掉 Suspense fallback。
4. **后台预取让路前台**：只有当前页真实内容提交（first-screen 信号）后才开始；逐任务等下一次空闲；省流 / 2G / 3G / 离线跳过；失败静默，真正打开时按需重试。
5. **非首屏全局 chunk 延后**：agent 面板宿主、登录弹窗宿主不在首帧渲染时下载，等首屏信号后再挂载。
6. **声明单一真源**：域 → chunk、域 → 文案域、路由路径 → 域、路由页面组件各自只有一份声明；另有路由表一致性测试防漂移。
7. **失败可观测、不白屏**：文案 chunk 失败回退源语言、缺 key 显示 key 字符串；路由 chunk 失败交给路由错误页，不静默吞掉真正打开时的错误。
8. **组合根唯一**：浏览器 API / 预取调度 / 延后挂载只在 `app/` 装配层；feature 域包不感知加载策略、不 import 路由或调度模块。

## 2. 启动时序（T0–T4）

```text
T0  index.html：meta + paint 前主题脚本 + 资源失败一次性恢复脚本 + 内联关键 CSS + boot-shell（发丝进度）
T1  main.tsx（入口求值，零静态 React）：
      · resolveRouteFeature(location.pathname)        → 当前 FeatureKey（未知路径为 null）
      · initI18n({ areas: ['app', 当前域文案] })       → 开始加载 1~2 个文案 chunk
      · loadFeature(当前域)                           → 域模块 chunk + 域文案并行（同一 Promise 去重）
      · import('@/app/mount')                         → 壳 + 路由表 + vendor 字节并行下载
T2  await i18nReady                                   → 当前语言 × (app + 当前域) 就绪
T3  await appChunk → await preloadFeature(当前域)     → 页面组件选择器 / 端口适配器就绪
    createRoot.render(<App/>)                         → 首帧即当前页真实内容（无路由 fallback 闪烁）
    路由页面组件提交 → markFirstScreenReady()          → 首屏内容就绪信号（幂等，只翻转一次）
T4  首屏信号之后：
      · 挂载延后的 AgentPanelMount 与 AuthDialogHost（各自 Suspense fallback=null）
      · 启动后台空闲预取队列（只启动一次，跳过当前域）
      · 侧栏导航 onMouseEnter / onFocus 立即 preloadFeature(目标域)
```

- 404 / 路由错误页同样发出首屏信号（`NotFound` / `RouteError` 的 `useEffect`），保证延后组件不会永久缺席。
- `mountApp` 等当前域页面组件 `preload` 完成后才 `createRoot`：慢网下牺牲「先出壳」，换取首帧直接是页面内容。
- 当前域页面组件 `preload` 与路由渲染共用 `route-modules.ts` 里的同一组件实例与同一 `loadFeature` Promise。

## 3. 模块设计

### 3.1 文案：语言 × 域按需加载

| 文件 | 职责 |
| --- | --- |
| `scripts/gen-i18n.mjs` | 扫描 `features/*/messages`、`app/messages`、`app/auth-scene/messages`；生成 `LocaleArea`、`LOCALE_AREAS`、`localeChunks[locale][area]`、`MESSAGE_KEYS`、`Messages`；`--check` 逐字节陈旧检查 |
| `src/i18n/index.ts` | 唯一运行时：`initI18n({ areas })`、`ensureLocaleAreas(areas)`、`changeLocale(next)`、`t()`；全局单例 locale 状态与订阅 |
| `src/i18n/react.ts` | `useT` / `useLocale`（`useSyncExternalStore` 订阅，渲染期求值，禁止模块级 `t()`） |

规则：

- `initI18n()` 不传 `areas` 时加载全量域（单测 / 独立挂载兼容）；生产入口 `main.tsx` 必须传 `['app', 当前路由域]`（未知路径只传 `app`）。`app` 域总是被并入，保证外壳导航/错误页不出现裸 key。
- 文案域 = 文案源名 = key 前缀（`canvas.*` → `canvas`）；`features/*` 各域 + `app` + `auth`（auth-scene）。
- `ensureLocaleAreas` 合并同域并发 Promise；单域失败不抛错（页面照常渲染，缺 key 显示 key 字符串），失败清 pending 允许后续重试。
- `changeLocale(next)` 只补「当前语言下已请求过的域」在目标语言的 chunk，全部成功才切换并原地通知；加载期间新增请求的域会再补一轮（最多 3 轮）。不整包加载、不 reload、不重建组件树。
- 新增文案源或改文案：运行 `bun run i18n:gen`；`i18n-drift` 按 feature 归因漂移。

### 3.2 路由：路径解析、加载器与页面声明

| 文件 | 职责 |
| --- | --- |
| `src/app/routes/route-paths.ts` | 零依赖纯函数 `resolveRouteFeature(pathname): FeatureKey \| null`；供 T1 预热、后台预取、导航悬停预取复用 |
| `src/app/routes/route-loaders.ts` | 域 → `import()` 与域 → 文案域的唯一映射；`loadFeature(key)` 合并并发、失败清缓存；**不 import React**，入口可静态引用 |
| `src/app/routes/route-lazy.ts` | `preloadableLazy(factory)`：缓存已解析 `default`、`preload()` 静默失败可重试、页面提交后 `markFirstScreenReady()` |
| `src/app/routes/route-modules.ts` | 所有路由页面组件的唯一声明处（含端口适配器注入、auth-scene、AgentPanelHost、AuthDialogHost）；`preloadFeature(key)` 预热该域全部页面组件 |
| `src/app/routes/*-route.tsx` | 只做取参 / 注入导航回调 / 套 Suspense；不写动态 import 与懒加载逻辑 |
| `src/app/router.tsx` | 路由表；每条路由带 `handle: { feature }` 作为与 `resolveRouteFeature` 对齐的声明 |

一致性：`route-paths.test.ts` 遍历 `router.routes`，把参数 / splat 换成样例段后断言 `resolveRouteFeature(sample) === handle.feature`。新增路由必须同步改路由表 + 路径规则 + 页面声明。

### 3.3 首屏信号与延后挂载

- `src/app/first-screen.ts`：模块级 `ready` 布尔 + 订阅集合 + `useFirstScreenReady()`；`markFirstScreenReady()` 幂等。
- 写入点：`preloadableLazy` 包装的页面组件 `useEffect`（真正提交，不是 Lazy 挂起中的 Entry）；`NotFound` / `RouteError`。
- 读取点：
  - `app.tsx`：`AuthDialogHost` 仅在 `firstScreenReady` 后渲染；
  - `app/layout/agent-panel-mount.tsx`：`AgentPanelMount` 在 `firstScreenReady` 前返回 null；
  - `app/mount.tsx`：订阅一次，首屏信号到达后调用 `startBackgroundPrefetch(currentFeature)`。

### 3.4 后台空闲预取

| 文件 | 职责 |
| --- | --- |
| `src/app/routes/route-prefetch-core.ts` | 纯逻辑：`BACKGROUND_PREFETCH_ORDER`、`connectionAllowsPrefetch`、`runIdlePrefetch` |
| `src/app/routes/route-prefetch.ts` | 浏览器接线：`startBackgroundPrefetch(current)` 只启动一次；封装 `requestIdleCallback(cb, {timeout:2000})`，不支持时 `setTimeout(cb, 120)` |

- 顺序：`canvas → drama → creation → assets → tasks → workbench → skills → ecommerce → shortplay → account → admin`；跳过 `current`；`auth`、`agent` 不进队列（前者独立场景，后者随首屏后延后挂载加载）。
- 队列语义：一次空闲只发起一个任务；该任务 settle（成功或失败）后再等下一次空闲发起下一个；任务失败不影响后续；同一域模块加载 Promise 与路由懒加载共享。
- 网络准入：`navigator.onLine === false`、`connection.saveData === true`、`effectiveType ∈ {slow-2g, 2g, 3g}` 时跳过整个后台队列。
- 导航悬停/聚焦：`AppShell` 的 `NavItemLink` 调 `preloadFeature(resolveRouteFeature(item.to))`，与队列/路由渲染共用同一 Promise 与已解析组件缓存。
- 不缓存跨请求业务数据，不把预取结果写入 store；预取只是 chunk 字节 + 模块求值（模块内禁止模块级 `t()`）。

## 4. 首屏壳与静态资源（保持现状的决策）

- `index.html` 是唯一稳定 HTML：meta、paint 前主题脚本、chunk 失败一次性恢复（sessionStorage 记名 + `recovered=1` 防循环）、内联关键 CSS、`#root` boot-shell。
- CSS 保持单一 `styles.css`（约 14 KB gzip），不做路由级 CSS 拆分；新增样式必须走 `--bc-*` / `--canvas-*` token。
- 重型运行时 / 媒体（ffmpeg、live2d、画布图片视频等）由所属 feature 按可见性 / 交互触发，不进壳层入口与首屏预取队列。
- 字体维持系统字体栈（0 webfont 请求）；若后续引入 webfont 只能按 §9.2 的强制路径执行。
- 媒体组件加载属性按 §9.1 的共享原语默认值落地；缓存口径按 §9.4 的部署层能力清单。
- 当前不引入新依赖（无 prefetch 库、无 polyfill 依赖）。

## 5. 性能预算与取证口径

| 项 | 预算 / 口径 |
| --- | --- |
| 入口 chunk（静态闭包） | 不得含 feature 实现；gzip 约 ≤ 5 KB（当前 4.8 KB，含域加载器映射） |
| 启动门文案 chunk | 1~2 个（`app` + 当前域）；不得全量 14 个 |
| 当前页域模块 | T1 发起，与 i18n / app mount 并行；`/` 首屏 JS gzip 约 182 KB、`/canvas/:id` 约 292 KB（静态估算，非现场 LCP） |
| 首屏后额外流量 | agent（约 29 KB gzip）+ auth-scene（约 6.8 KB gzip）只在 first-screen 后；后台域逐个空闲加载 |
| 验证 | AGENTS.md §10：不跑 E2E；用 `vite build` + manifest 闭包估算 + 浏览器 Performance/Network API 手工取证；`bundle-guard` B1/B2/B3、`i18n:check`、`guard.mjs`、窄单测 |

## 6. 验收清单

- [x] `bun run i18n:check` 通过；`registry.ts` 无手改（2165 keys × 2 locales，逐字节一致）。
- [x] 窄测试通过：`src/i18n/areas.test.ts`、`src/app/routes/route-paths.test.ts`、`route-lazy.test.ts`、`route-prefetch-core.test.ts`、`scripts/i18n-registry.test.ts`、`scripts/gen-i18n.test.ts`，以及 creation / drama 挂载回归（6 + 2 个测试文件共 30 用例，0 失败）。
- [x] `vite build` 成功、`bundle-guard` B1/B2/B3 通过（入口 `index` chunk 4,795 B gzip，静态 imports 为空、零 React）。
- [x] 触达文件 `tsc --noEmit` 无报错；`guard.mjs` 不新增违规/警告（仅剩工作树中 canvas 域既有未提交改动造成的 typecheck 报错与 G5 违规，与首屏加载无关）。
- [x] 首屏请求集以构建 manifest 静态闭包核验：`/` = 181,383 B gzip（仅 `app` + `creation` 文案与 creation 域 chunk，无其他域 / agent / auth-scene）；`/canvas/:id` = 291,840 B gzip（仅 `app` + `canvas` 文案与 canvas 域 chunk）；agent / auth-scene 只在 first-screen 后挂载，后台预取由 `route-prefetch-core` 单测覆盖慢网 / 省流跳过与逐个空闲执行。浏览器现场 Performance/Network 取证待真实页面联调时按 §5 口径补充（本轮按 AGENTS.md §10 不做 E2E）。

## 7. 非目标与后续扩展点

- 不做 CSS 关键/非关键拆分与路由级样式预取（收益低于复杂度）。
- 不做登录恢复期间预取：当前 `RequireAuth` 为直通槽位；接入身份恢复后，在「恢复会话期间」调用 `preloadFeatureModule(resolveRouteFeature(...))` 即可复用现有入口。
- 不做画布域内媒体并发/可见性调度（图片并发 4、视频 1、音频 1 等），属 canvas 域内部队列，后续在域内实现。
- 不修改旧项目 `open-ai-canvas-pr3`，不引入其兼容层或目录结构。

## 8. 维护规则

新增业务域 / 路由时按顺序补齐：

1. `src/app/routes/route-paths.ts`：补 `EXACT` 或 `PREFIX` 规则；
2. `src/app/routes/route-loaders.ts`：补 `featureLoaders` 与 `FEATURE_MESSAGE_AREA`；
3. `src/app/routes/route-modules.ts`：声明页面组件并加入 `FEATURE_PAGES`；
4. `src/app/router.tsx`：路由加 `handle: { feature }`；
5. 运行 `route-paths.test.ts` 与 `i18n:check`；若加新文案源，先 `bun run i18n:gen`。

---

## 9. 外部实践评审：higgsfield.ai 加载拆解的采纳边界（2026-12-17）

> 证据来源：`docs/design/gen2/higgsfield-loading-teardown-2026-12-17.md`（2026-12-17 现场静态层取证：curl 响应头 / HTML / CSS / 字体 + `web_fetch` 交叉验证）。
> 本节只记录逐项采纳边界、拒绝项与取证局限；现场单次数值（gzip 估算、单次 `server-timing` 采样）不作基线。

### 9.1 媒体加载属性规范（采纳）

| 项 | 规则 | 落点 |
| --- | --- | --- |
| 图片 | 一律 `decoding="async"`；`loading` 按位置显式选择：首屏关键图 `eager`，非首屏 / 列表 / 消息附件 / 弹窗内默认 `lazy`；只有首屏最大图（hero / LCP 候选）允许 `fetchPriority="high"`，其余不设 high | `shared/ui/media-image.tsx` 原语默认值 + 域内消费 |
| 视频 | 默认 `preload="none"` + `muted` + `playsInline` + `loop`；不自动播放，交互或可见性触发后再取流；禁止 `preload="auto"`；带控件的播放器可显式改为 `preload="metadata"` 并关闭 `loop`（有意识的例外） | `shared/ui/media-video.tsx` 原语默认值 + 域内消费 |
| 源与尺寸 | `srcset` / `sizes` / 图片格式协商由资产能力包 / 媒体来源给出；原语只消费，不自己拼 URL、不探测尺寸 | AGENTS.md §3.1 / §7.12（能力规则不出域） |

约束：原语是纯呈现组件，不含业务语义、不发请求、不调度可见性（并发队列与离屏暂停归所属域 hook，见 AGENTS.md §7.8）；不新增依赖、不新造图片 CDN 规则。两个原语是图片 / 视频属性的唯一入口，禁止在 feature / app 里裸写 `loading` / `preload` / `fetchPriority` 分派（豁免：`<img>` 在 markdown 等非受控富文本渲染路径内，由解析器自行处理）。

### 9.2 字体策略（采纳为强制路径；当前维持系统栈）

- 现状：`styles.css` 走系统字体栈（`--font-ui-stack`），0 webfont 请求；本轮不主动引入字体二进制。
- 任何未来 webfont 只能走：自托管 woff2 → 按 `unicode-range` 子集化 → `@font-face` 带 `font-display: swap` → 仅在 `index.html` preload 首屏用到的 1–2 个字体文件（`crossorigin`）。
- 禁止：Google Fonts / 任何第三方字体 CDN（含其 `preconnect` / `dns-prefetch`）；未子集化的全量字体；`font-display: auto | block`。
- 取舍记录：higgsfield 的字体做法（自托管 + preload + `unicode-range` + swap）本身可借鉴，但新项目当前系统栈已无字体请求成本，不为了「对齐竞品」新增首屏请求；`size-adjust` 等度量补偿在真正引入 webfont 时再评估。

### 9.3 非首屏 / 第三方脚本在 app 装配层门控（采纳）

- 非首屏全局 UI（登录弹窗宿主、Agent 面板宿主）只经 `app/after-first-screen.tsx` 门控组件在首屏信号后挂载，feature 域不感知加载策略（§1 不变量 5）。
- 第三方脚本（分析 / 客服 / 支付 / 监控等）当前项目为 0 个；后续接入只能：① 在 `app/deferred-third-party-scripts.ts` 的声明清单 `THIRD_PARTY_SCRIPTS` 登记（唯一真源）；② 由 `DeferredThirdPartyScriptsHost` 在首屏信号后注入（`async`）；③ 标 `requiresConsent` 的脚本先过同意门控（同意状态由装配层注入，无同意不加载）；④ feature / shared 内禁止自建 script 注入（G32 已拦 `document.createElement`，静态策略测试再守只允许 `app/`）。
- 首屏必需 SDK（若有）必须在设计记录里写明「为什么必须首屏」，且首屏前只允许单条 `async` 脚本。

### 9.4 缓存口径（采纳为部署层能力清单）

- `index.html`：`Cache-Control: no-cache`（每次回源 / 边缘校验，不长期缓存壳）。
- 带内容 hash 的 JS / CSS / 字体 / 静态媒体：`Cache-Control: public, max-age=31536000, immutable`。
- 不带 hash 的公开文件（manifest、robots 等）：短缓存或不缓存。
- 本仓库尚无部署配置；按 AGENTS.md §7.6「部署层只给能力清单，不在代码里假设具体厂商配置」，不写 `_headers` / nginx 等厂商文件。口径固化在本文档 + 构建产物 hash 命名（Vite 默认），上线配置按此清单验收。

### 9.5 拒绝 / 不照搬项

| higgsfield 做法 | 现场证据 | 拒绝依据 |
| --- | --- | --- |
| SSR + 流式 Suspense 预渲染正文 | TanStack Start SSR、`ssr_waits;dur=3289.0`（单次采样） | AGENTS.md §1 硬边界第 3 条（不做 SSR / 预渲染正文）；§4 唯一稳定 HTML 壳 |
| head 一次性 modulepreload 198 个 JS（low 优先级） | 首页 198 条 modulepreload，抽样含 529 KB / 1.24 MB 解码 chunk | §1 不变量 2「当前页只付当前页首屏成本」；§3.4 后台预取让路前台；§5 预算 |
| 45 个外链 CSS / 5.29 MB 解码框架 CSS | Tailwind v4 CSS 5,290,856 B 解码 | §4 单一 `styles.css`（约 14 KB gzip）；§7 非目标不做 CSS 拆分 |
| 内联 322 KB 路由 manifest + 22.7 KB 媒体清单 | 内联 `$_TSR.router` 等脚本 | §1 不变量 6 声明单一真源、§3.2 路由声明唯一入口 |
| 批量接 RUM / 反爬 / 支付 / 客服脚本 | CSP 白名单大量第三方域名、静态层未见 src | AGENTS.md §1.3 不做 RUM；§7.5 依赖准入四问；§7.12 端口注入 |
| 服务端 `server-timing` 观测链路 | 响应头 server-timing 多段 SSR 耗时 | 新项目无 SSR；§10 验证纪律（Performance/Network 手工取证，不接 RUM） |
| Google Fonts preconnect | head 保留 fonts.googleapis.com / fonts.gstatic.com preconnect | §9.2；§7.5 依赖准入四问 |
| `rel=prefetch` 缺失、预取全靠 modulepreload | 0 条 prefetch | §3.4 已定稿的空闲预取队列 + 悬停预取与路由懒加载同实例；不以 modulepreload 替代 |

红线（非 higgsfield 现场做法，但同属媒体加载反例）：入口 `preload="auto"`、自动播放、首屏外视频预取——一律禁止（AGENTS.md §7.6、§7.8）。

### 9.6 取证局限与复核口径

- 本拆解只有**静态层**证据：HTML / 响应头 / CSS / 字体 / 脚本标签属性（curl + `web_fetch`）。未能取证：Navigation / Resource Timing、LCP、首屏前后 chunk 切分、水合 / Suspense fallback 差异、悬停 / 空闲预取触发、第三方脚本实际加载时机、AVIF 协商、hero 视频运行时自动播放。
- 因此对 higgsfield 的判断只覆盖静态可验证的结构；所有数值（gzip 估算、单次 `server-timing` 采样）不作基线。
- 新项目复核仍按 §5 与 AGENTS.md §10：`vite build` manifest 闭包静态核验 + 源码静态检查 + 窄测试；不跑 E2E、不接 RUM、不用静态仿制页面冒充现场取证。

### 9.7 落点与验收（施工后补核验记录）

| 落点 | 内容 |
| --- | --- |
| `web/src/shared/ui/media-image.tsx` / `media-video.tsx` | 媒体加载属性唯一原语：`MediaImage`（`priority: 'hero' \| 'eager' \| 'lazy'`，恒 `decoding="async"`）；`MediaVideo`（默认 `preload="none" + muted + playsInline + loop`，类型层面禁止 `autoPlay` 与 `preload="auto"`） |
| `web/src/app/auth-scene/ui/brand-stage.tsx` | 现有视频 / 海报图改走原语（视频 `preload="none"`；海报图 dialog 变体 lazy、scene 变体 hero） |
| `web/src/features/agent/ui/agent-message-attachments.tsx` | 附件缩略图 lazy + `decoding="async"`；大图预览 eager + `decoding="async"` |
| `web/src/app/after-first-screen.tsx` | 非首屏全局 UI 唯一挂载门（`app.tsx` 的 AuthDialogHost、`app/layout/agent-panel-mount.tsx` 的 AgentPanelHost 复用之） |
| `web/src/app/deferred-third-party-scripts.ts` + `deferred-third-party-scripts-host.tsx` | 第三方脚本声明清单（当前为空）+ 首屏后注入 + 同意门控；`app.tsx` 挂载宿主 |
| `web/scripts/first-screen-policy.mjs` + `first-screen-policy.test.ts` | 静态策略核验：`index.html` 无第三方字体域 / 无 modulepreload 批量预取 / 无 `preload="auto"`；`styles.css` 无远程字体、`@font-face` 必带 `swap` 且本地自托管；`createElement('script')` 只允许 `app/` |

核验口径（静态，不跑 E2E）：窄测试（媒体原语 / 门控 / 静态策略）、`tsc --noEmit`、`vite build` + `bundle-guard`（入口轻壳不回归）、`guard.mjs` 触达文件零新增违规。浏览器 Performance/Network 现场取证按 §5 留待真实页面联调时补充。

**核验记录（2026-12-17 施工后复核）**

- 窄测试（`bun test --isolate`，4 个新测试文件）：**22 pass / 0 fail**（52 expect）；相关回归 `route-lazy.test.ts` / `agent-panel.mount.test.tsx` / `product-controls.test.tsx`：**8 pass / 0 fail**。`first-screen.ts` 是模块级单例，必须走仓库 `test` 脚本的 `--isolate`（不带时同进程跨文件会共享「就绪」状态，既有 `route-lazy.test.ts` 同口径）。
- `bun run typecheck`：exit 0。
- `bun run i18n:check`：通过（2165 keys × 2 locales，未受影响）。
- `bun run build`：成功；`node scripts/bundle-guard.mjs`：B1/B2/B3 全部通过；入口 chunk `index-CZqyS0xY.js` raw 11,775 B / **gzip 4,816 B**（基线约 4,795 B，仍 < 5 KB 预算），静态 imports 0，仍零 React、无 feature 实现。
- `node scripts/guard.mjs`：exit 0，`[guard] 通过（741 文件）`（施工前 733）；触达文件在报告（违规 / 警告 / observe）中零命中，既有 feature 的 advisory 观测未新增。
- 字体（§9.2）：维持系统栈，未新增字体二进制；`first-screen-policy.test.ts` 锁住「无 Google Fonts 域 / `@font-face` 必本地自托管 + `font-display: swap`」。缓存口径（§9.4）：仓库无部署配置，按 AGENTS.md §7.6 不写厂商文件，仅口径落档。
- 浏览器 Performance/Network 现场取证未做（§5 / §10，本轮为静态核验）。