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

---

## 10. 外部实践评审：影策（yingce.tv）加载拆解的采纳边界（2026-12-17）

> 证据来源：`docs/design/gen2/yingce-loading-teardown-2026-12-17.md`（2026-12-17 真实浏览器登录态 + 静态层取证）。
> 本节只记录逐项采纳边界、与 `AGENTS.md` §1 / §7 的冲突项、拒绝项与落点；现场单次数值（单次采样、Resource Timing 250 条上限）不作基线。

### 10.1 采纳项（按收益 / 成本，全部为结构 / 体验类低成本项）

| 项 | 影策做法（证据见拆解报告 §4 / §5） | 新项目落地形态 | 落点 |
| --- | --- | --- | --- |
| 启动信号相位对齐 | HTML 壳 `#root:empty::before` 发丝条与全屏 loader `.loading-signal` 同尺寸 / 同扫光 / 负延迟相位 | **统一到项目原有启动发丝动画**：`index.html` `.boot-hairline` 与 `styles.css` `.loading-signal` 共用唯一规格（160×1 px、1.1 s `ease-in-out`、`translateX(-100% → 350%)`），不新增第二套扫光关键帧；壳内联脚本写 `--boot-signal-clock`，loader 挂载时写 `--loader-clock`，同一 `performance.now()` 时钟，负延迟对齐相位；`prefers-reduced-motion` 两处均降级为静态满条 | `web/index.html`、`web/src/styles.css`、`web/src/app/layout/loader-clock.ts` |
| 400 ms 会话连续动画 | `Rre()`：400 ms 窗口内连续挂载的 loader 视为同一会话，`--loader-elapsed` 累计；入场动画延迟 `calc(40/120 ms − elapsed)` + `fill-mode: both` → 跨状态切换不重播；`prefers-reduced-motion` 降级为静态 / 呼吸 | `createLoaderClock`：`read()` 计算 `--loader-clock` / `--loader-elapsed`（间隔 > 400 ms 才开新会话），`enter()/leave()` 维护活跃数；`FullScreenLoader` 与 `RouteLoadingFallback` 内容入场动画 `calc(120 ms − var(--loader-elapsed, 0ms))` + `both`；纯 CSS 动画，无 JS 帧循环；降级为呼吸条 / 静态条（`styles.css` 与 `index.html` 各自 reduced-motion 规则） | `web/src/app/layout/loader-clock.ts`、`full-screen-loader.tsx`、`route-loading-fallback.tsx`、`web/src/styles.css` |
| 启动 / 入口失败恢复链 | 静态壳 20 s 慢提示、离线 / 失败文案 + 重试；入口脚本 404/410 时 HEAD 探测 + 重取当前 HTML 比对入口 `src`，变了才带一次性标记重载；error boundary 分类 + 重试 / 重新加载页面 | `index.html` `#boot-recovery` 覆盖层：`app.loading.boot` → 20 s `app.loading.slow`；`offline / online` 切 `app.loading.offline` 并显示 `app.loading.retry`；入口模块脚本 error → HEAD 探测 404/410 → 取当前 HTML 用 `DOMParser` 比对 `script[type=module][src]` → 变了才 `location.replace(?recovered=1)`；**保留双重防循环**：sessionStorage 按资源记名 + `recovered=1` 参数，任一命中不再自动重载，只显示失败与重试；其它 script / link / img 仍走一次性重载；`RouteError` 按离线 / 资源加载失败（404/410、chunk 失败文案）/ 通用错误分类给「重试 / 重新加载页面 / 返回首页」；`BootErrorBoundary` 兜底渲染失败。**启动壳文案全部走 i18n**：`gen-i18n` 从 `src/app/messages/<locale>.ts` 的 `app.loading.*` 生成 `src/i18n/generated/boot-messages.json`，Vite `bootI18n` 插件在 `transformIndexHtml` 注入 `/*__BOOT_I18N__*/ null` 占位；内联脚本按与运行时一致的顺序（URL `?lang=` > `localStorage` > 浏览器语言 > 源语言）取文案并写 `documentElement.lang`，`index.html` 不含任何硬编码语言文案 | `web/index.html`、`web/vite.config.ts`、`web/scripts/gen-i18n.mjs`、`web/src/i18n/generated/boot-messages.json`、`web/src/app/boot-recovery.ts`、`web/src/main.tsx`、`web/src/app/pages/errors.tsx`、`web/src/app/boot-error-boundary.tsx`、`web/src/app/app.tsx` |
| 140 ms 延迟的内容区路由 fallback | `.workspace-route-loader` 挂载 140 ms 后才 `is-visible`；`position:absolute; inset:0` 只覆盖右侧内容区，不遮侧栏 | `RouteLoadingFallback`：挂载先渲染透明空占位（`opacity:0`，无文案、无 `aria-label`），140 ms 后才显示「正在打开页面」+ 信号条；绝对定位在 `<main>` / 画布壳 / 独立场景页容器内，**不遮 AppShell 侧栏**；**匿名首屏主路径不变**：仍等当前域 `preload` 后 `createRoot` 首帧真实内容，不引入全屏 loader | `web/src/app/layout/route-loading-fallback.tsx`、`app-shell.tsx`、`web/src/app/routes/*-route.tsx` |
| 分层加载文案状态机（为 identity 恢复预留） | 恢复工作区（同步账号、模型和项目数据）→ 准备创作环境（连接本地能力与模型配置）→ 打开页面 | 单一声明 `LOADING_PHASES`（`session` / `workspace` / `route` → label/detail key）+ 纯状态机 `STARTUP_STAGE_VIEWS`（`restoring-session` / `preparing-workspace` / `ready` / `session-error` / `workspace-error`）；`FullScreenLoader phase="session\|workspace"` 与 `StartupGate` 只按声明渲染 loader / 错误 / children；**当前不挂到匿名首屏**（`RequireAuth` 仍直通，不伪造会话恢复）；接入 identity 恢复时由 `app/` 装配层把恢复状态映射到 `StartupGate` | `web/src/app/layout/loading-phases.ts`、`full-screen-loader.tsx`、`startup-gate.tsx` |
| 页面 / 分区加载态与不闪零值 | 分区级 loading 文案 + 错误重试；反例：`/assets` 冷启动先画「0 个素材」再跳 2063 | 短剧列表 `useDramaList` 增 `loading / error / reload`：加载中显示 `正在读取作品…`（不渲染空态与零计数），失败显示 `作品列表读取失败` + `重试` + 保留上次缓存提示；素材库接上已有 `error` 状态（失败态 + 重试）；配额未知 / 统计中显示 `正在统计容量…` 而非 0% 进度条 | `web/src/features/drama/**`、`web/src/features/assets/**`、两域 messages |
| 路由数据 30 s 复用 + user scope key | React Query `staleTime: 30000` + `refetchOnWindowFocus:false`，30 s 内重访 0 请求；`user-scope` 维护账号作用域与切换 abort | 现网 `app-providers.tsx` 已一致（`staleTime: 30_000`、`refetchOnWindowFocus: false`）；抽成可测的 `createAppQueryClient()` 固定默认值并加窄测。**user scope key 暂不造**：前端 identity 能力包当前无「当前会话」读轴、也无 `useQuery` 消费方，按 §2.1 不预造 key 生成器；身份恢复接入时由 identity 作用域提供，所有查询 key 必须带 user scope（key 规范写入 `query-client.ts` 注释） | `web/src/app/providers/query-client.ts`、`app-providers.tsx` |

### 10.2 拒绝 / 不照搬项（含与 `AGENTS.md` §1 / §7 的冲突）

| 影策做法（现场证据） | 冲突项 / 拒绝依据 |
| --- | --- |
| head 13 条 modulepreload 把 React / request / appearance / 全语言 i18n 全塞进首屏静态闭包（578,087 B gzip / 1,830,695 B 解码） | `AGENTS.md` §1 不变量 1（入口轻壳）、不变量 2（当前页只付当前页首屏成本）、§7.6 资源与加载、§5 预算（入口约 4.8 KB gzip、`/` 约 182 KB gzip）；`bundle-guard` B3 与 `first-screen-policy` 禁 modulepreload；与 higgsfield 198 条 modulepreload 同属拒绝项 |
| 全语言单 chunk `i18n-BiV2MnXE.js`（354,877 B gzip / 1,139,766 B 解码，占 preload 61.4%） | `AGENTS.md` §7.7：唯一运行时内核 + 按「语言 × 域」按需 chunk、启动门只 2 个文案 chunk、缺 key 显示 key；§1 不变量 2。**不照搬全语言聚合大 chunk** |
| 巨型共享 chunk：vendor-antd 1.34 MB 解码、app-bootstrap 1.05 MB 解码、app-bootstrap.css 1.33 MB 解码、路由级 CSS（drama 162 KB 解码） | `AGENTS.md` §7.5 禁 AntD（Radix + shadcn）；§7.6 单一 `styles.css`（约 14 KB gzip）；§7 非目标不做 CSS 拆分；§5 首屏 JS 预算 181 / 292 KB gzip |
| 首页冷启动 13+ 个 `/api/*` 无差别扇出（含公告、插件状态、团队邀请、埋点） | §1 不变量 2「当前页只付当前页首屏成本」；`AGENTS.md` §7.4 唯一读取口径、§7.12 端口按能力轴；不照搬 |
| 把全屏 loader 作为匿名首屏主路径（先全屏等，再壳，再内容） | 首屏目标「更快看到当前页面内容，不是更快看到空壳或 Suspense 占位」；§2 T3 `mountApp` 等当前域 preload 后 `createRoot` 首帧即内容。全屏 loader 只服务未来 identity 恢复门，匿名首屏不挂 |
| Cloudflare Insights beacon + `/cdn-cgi/rum` + 站内 `/api/traffic/events` | `AGENTS.md` §1.3「不做 E2E / RUM / SSR / 预渲染正文」；§9.3 第三方脚本声明清单 + 首屏后门控（当前清单为空） |
| `/assets` 冷启动先渲染「素材库 0 个素材… 正在统计已用容量…」约 1.7 s 再跳 2063 | 反例，不照搬：加载中用显式 loading 态，不先渲染默认零值；`AGENTS.md` §7.5 UI 必须区分「本地已存」与「服务端已存」 |
| `:root[data-skin]` 品牌皮肤覆写加载信号 / SVG mask 品牌 glyph | `AGENTS.md` §7.5 统一设计系统 + 深浅双主题（只 `:root` / `.dark` + token），不引入第二套皮肤机制；仅借「CSS-only + token + reduced-motion」原则 |
| 路由 loader 非全路由统一（`/canvas`、`/ecommerce` 未观测到）、`__chunk_recovery` URL 参数写入地址栏 | 前者是缺陷不是范式（新项目路由 fallback 统一走 `RouteLoadingFallback`）；后者沿用 `?recovered=1` + sessionStorage 记名双重防循环，不新增 URL 参数污染分享 / 埋点 |
| 修改 `open-ai-canvas-pr3` / 复制其目录结构 / legacy 兼容 / 「顺手搬老代码」 | `AGENTS.md` §1.1 老仓只读侦察、§1.2 无存量不写兼容层、§1.4 不复刻 canvas1 形态 |

### 10.3 验收口径

- 窄测试：`loader-clock.test.ts`（400 ms 会话窗口 / elapsed 连续）、`loading-phases.test.ts`（阶段与错误文案声明）、`route-loading-fallback.test.tsx`（140 ms 隐藏 → 可见 + 状态语义）、`startup-gate.test.tsx`（五态映射）、`boot-recovery.test.ts`、`errors.test.tsx`（离线 / 资源 / 通用分类 + 重试）、`query-client.test.ts`、`projects-page` / `use-drama-list` / 素材库加载态窄测；全部 `bun test --isolate` 限文件运行。
- 静态策略：`first-screen-policy.test.ts` 增补启动壳契约（`data-boot-recovery`、`data-boot-message`、`data-boot-retry`、`/*__BOOT_I18N__*/ null` 文案注入占位、`--boot-signal-clock`、20 s 慢阈值、`bashcanvas:boot-failed` 事件）与负例（含启动文案硬编码 HTML 节点报红）；`design-tokens.test.ts` 增补运行时变量（`--loader-clock` / `--loader-elapsed` / `--boot-signal-clock`）登记校验与负例；`gen-i18n --check` 同批校验 `boot-messages.json` 漂移。
- 工程守卫：`bun run typecheck`、`bun run i18n:check`、`bun run build` + `node scripts/bundle-guard.mjs`（B1/B2/B3 通过、入口 chunk gzip ≤ 5 KB 且无 feature / React / 静态 import 回归）、`node scripts/guard.mjs` 触达文件零新增违规。
- 不做：浏览器 E2E / RUM / 现场 Performance 采样（按 `AGENTS.md` §10 留待真实页面联调；本批为源码 + 窄测 + 构建产物静态核验）。

### 10.4 核验记录（2026-12-17 施工后回填）

**改动面（`web/`，未提交，主 agent 汇总提交）**

- 启动壳与静态策略：`index.html`（`#root` + `#boot-recovery` 覆盖层、内联时钟/恢复脚本、内联 CSS）；`scripts/first-screen-policy.mjs`（`BOOT_RECOVERY_CONTRACT` 契约 + 20 s 阈值断言）、`scripts/design-tokens.mjs`（`RUNTIME_STYLE_VARS` 增补 `--loader-clock` / `--loader-elapsed` / `--boot-signal-clock`，正则覆盖 `--loader-*` / `--boot-signal-*` 拼错）。
- 共享 loader 契约：`src/styles.css`（`--loader-z` / `--loader-dur` / `--loader-ease` token、`.loading-signal`、`.full-screen-loader`、`.route-loading-fallback` / `-page` / `-content`、`.startup-error-retry`、keyframes、reduced-motion 降级）；`src/app/layout/` 新增 `loader-clock.ts`、`loading-phases.ts`、`loading-signal.tsx`、`full-screen-loader.tsx`、`route-loading-fallback.tsx`、`startup-gate.tsx` 及 4 个窄测。
- 启动恢复与错误态：新增 `src/app/boot-recovery.ts`（`reportBootFailure` → `dataset.boot/bootStatus=failed` + `bashcanvas:boot-failed`）、`src/app/route-error-classify.ts`（`classifyRouteError` 三分类，独立成文件避开 G16 页面装配禁 `fetch` 字面量）、`src/app/boot-error-boundary.tsx`（class 边界，重试重置 + 重新加载）；修改 `src/main.tsx`（catch → `reportBootFailure()`）、`src/app/pages/errors.tsx`（离线 / 资源失败 / 通用分支 + 重试 / 重新加载 / 返回首页）、`src/app/app.tsx`（`BootErrorBoundary` 包住 `RouterProvider` / `AfterFirstScreen` / 第三方脚本宿主）。
- 路由级 fallback：`src/app/layout/app-shell.tsx`（非画布 `<main>` 与画布分支容器补 `relative`）；12 个 `src/app/routes/*-route.tsx` 删除局部 `RouteFallback` / `CanvasFallback` 改用 `<RouteLoadingFallback />`（`auth-scene` 4 条与 `creation` Welcome 用 `variant="page"`，其余 `content`）；新增静态契约测试 `src/app/routes/route-fallback.test.ts`。
- 页面 / 分区加载态：`features/drama/hooks/use-drama-list.ts` 增 `loading` / `error` / `stale`（Abort 守卫、失败保留旧数据置 stale）、`features/drama/ui/projects-page.tsx` 接加载区 / 错误区 / stale 提示 + 重试；`features/assets/ui/assets-page.tsx`（无数据错误区 + 重试）、`asset-grid.tsx`（`role="status"` / `aria-busy`）、`storage-usage.tsx`（统计中显示 `assets.storage.counting`，不渲染 0% progressbar）；新增窄测 3 个。
- 查询层默认值：新增 `src/app/providers/query-client.ts`（`APP_QUERY_STALE_TIME_MS = 30_000`、`APP_QUERY_DEFAULTS`、`createAppQueryClient()`，JSDoc 写明查询 key 必须带 user scope、**当前不预造 key 生成器**）与 `query-client.test.ts`；`app-providers.tsx` 改用 `createAppQueryClient()`。
- 文案：`app` / `assets` / `drama` 三域 zh-CN / en-US 补 key 并 `bun run i18n:gen` 重建 `src/i18n/generated/registry.ts`（2194 keys × 2 locales）与 `src/i18n/generated/boot-messages.json`（启动壳 5 条文案 × 2 locales，Vite 注入 `index.html`）。

**验证结果（均在 `web/` 执行，2026-12-17）**

| 项 | 命令 | 结果 |
| --- | --- | --- |
| 类型检查 | `bun run typecheck` | exit 0（`tsc --noEmit` 无错误） |
| i18n 一致 | `bun run i18n:check` | 通过：注册表一致（2194 keys × 2 locales） |
| 窄测试 | `bun test --isolate`（18 个文件：4 个守卫脚本测试 + 14 个本批新增/既有触达测试） | **66 pass / 0 fail，307 expect** |
| 构建 | `bun run build` | 成功（`vite build` 1.68 s）；入口 `assets/index-DnXnydb8.js` 11.98 kB / **gzip 4.89 kB**（≤ 5 KB 预算）；`dist/index.html` 保留 `#boot-recovery` / `--boot-signal-clock` / `bashcanvas:boot-failed` 5 处命中 |
| 产物守卫 | `node scripts/bundle-guard.mjs` | B1 / B2 / B3 全部通过（业务归属、vendor 纯净、入口轻壳） |
| 工程守卫 | `node scripts/guard.mjs` | 通过（763 文件）；仅既有 advisory 观测项（G22a/G24/G24b/G26/G27 等），本批触达文件零新增硬违规 |

**刻意未落地 / 留待项（理由）**

- **user scope key 生成器**：前端 identity 能力包当前没有「当前会话」读轴、前端也无 `useQuery` 消费方；按 §2.1 不预造第二份声明或假门，待 identity 恢复轴接入时由 identity 作用域提供并在所有查询 key 上强制携带。
- **`StartupGate` / `FullScreenLoader` 接线**：`RequireAuth` 仍直通槽位、无真实会话恢复状态，不把匿名首屏改成全屏等待（§10.2）；identity 恢复接入时由 `app/` 装配层映射 `restoring-session → preparing-workspace → ready / *-error`。
- **`BootErrorBoundary` 语言切换订阅**：class 边界直接读运行时 `t` 在 render 期求值，边界态下切换语言不会原地刷新（失败兜底态可接受；后续可包 `useSyncExternalStore`）。
- **assets 刷新失败保留旧数据时的 stale 提示条**：本批只覆盖无数据错误区 + 重试（与拆解报告 §8 的优先级一致），有旧数据时的 stale 提示先落 drama。
- **现场浏览器 Performance / Network 取证**：按 §10.3 与 `AGENTS.md` §10/§1.3，不做 E2E / RUM；首屏时序与 chunk 体积以构建产物与窄测为准，真实页面联调留给集成环境。