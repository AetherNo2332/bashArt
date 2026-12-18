# 前端渐进式加载与首屏后预取（2026-12-17）

## 1. 老项目报告结论与新项目适用性

老项目报告在 `open-ai-canvas-pr3` 提交 `8ec83533a` 中（该提交后来从工作树删除，可从 git 历史读取）：

- `docs/design/frontend-pseudo-static-and-load-opt-research-2026-12-09.md`
- `docs/design/frontend-load-opt-remaining-2026-12-09.md`
- `docs/design/canvas-project-lazy-split-plan-2026-12-09.md`
- 配套实现：`web/src/lib/preloadable-lazy.ts`、`workspace-route-modules.ts`（后续 `599d6ee5f` 统一可预取路由、`133dee781a` 隔离后台预取与慢网）。

| 老报告结论 | 对新项目的判断 |
| --- | --- |
| 预取与路由加载必须是同一个组件实例（`preloadableLazy`），否则预取过的页面仍会挂起一次、闪一下 Suspense 提示 | **直接适用**。新项目此前每个路由文件各自 `lazy(() => import(...))`，没有预取，也没有已解析组件缓存 |
| 入口在 i18n 门之前先发起 app chunk 字节下载（R2） | **已部分具备**：`main.tsx` 已有 `appChunk = import('@/app/mount')`；本轮补上「当前路由域 chunk + 文案」也在 T1 并行发起，且入口静态闭包保持零 React 依赖 |
| 文案整包按语言加载 → 改为当前语言按需（`i18n-on-demand`） | **新项目仍有缺口**：虽然按语言分 chunk，但启动时 `Promise.all` 了 **14 个域**文案 chunk（zh-CN 共 37,865 B gzip），且 T2 启动门等最慢的一个。本轮改为按域按需：启动只等 `app + 当前路由域` |
| 登录恢复期间预取当前路由（R3） | **当前不适用**：新项目 `RequireAuth` 仍是直通槽位，没有重 hydration 阻塞门；等身份恢复接入时直接把「路由预热」接到恢复完成点即可，本轮已把预热函数独立出来 |
| CSS / 首屏关键样式（R4） | 新项目只有一份 14,176 B gzip 的 `styles.css` + `index.html` 内联关键 CSS，收益低，本轮不动 |
| 画布图片并发 / 头像视频（R5/R6） | 属于画布域内部资源调度，不属于壳层首屏路径；后续在 canvas 域内按可见性/交互触发处理 |
| 慢网下后台预取必须让路前台（`133dee781a`） | **直接适用**：本轮后台队列带 `saveData` / `2g` / `3g` / 离线跳过，且逐任务等下一次空闲 |
| 失败恢复、chunk 失败一次性守卫 | 新项目 `index.html` 已有；本轮路由组件预取失败静默、清 pending，真正打开时重试 |

## 2. 本轮落地

### 2.1 文案按域按需（首屏不再等 14 个 chunk）

- `scripts/gen-i18n.mjs`：生成的 `localeChunks` 从「语言 → 加载器数组」改为「语言 → 文案域 → 加载器」，并导出 `LocaleArea` / `LOCALE_AREAS`；`i18n-drift` 的 loader 校验字符串不变。
- `src/i18n/index.ts`：
  - `initI18n({ areas })`：启动门只加载 `app` + 调用方指定域（生产入口传当前路由域）；不传则全量（单测/独立挂载保持原语义）。
  - `ensureLocaleAreas(areas)`：路由懒加载/预取时补齐当前语言域文案；同域并发请求合并，失败不抛错，缺 key 仍显示 key 字符串（`fallbackLng: false`）。
  - `changeLocale(next)`：只把「当前语言下已请求过的域」补成目标语言，全部成功才切换并原地通知，不整包加载、不 reload。
- 新增 `src/i18n/areas.test.ts` 锁定上述语义。

### 2.2 路由页面唯一声明 + 可预取懒组件

- `src/app/routes/route-loaders.ts`（无 React，可被入口静态引用）：域 → `import('@/features/<域>')`（auth-scene 为 `@/app/auth-scene`）与文案域的唯一映射；`loadFeature` 合并并发 Promise、失败清缓存可重试。
- `src/app/routes/route-paths.ts`（零依赖纯函数）：`pathname → FeatureKey`，供 T1 预热、后台预取、导航悬停预取使用；`router.tsx` 每条路由带 `handle: { feature }`，`route-paths.test.ts` 逐条比对防漂移。
- `src/app/routes/route-lazy.ts`：`preloadableLazy`——缓存已解析 `default`，预取过的页面首次渲染同步出内容、不闪 fallback；页面组件 `useEffect` 提交后发出 `markFirstScreenReady()`（真正的页面内容，不是壳/fallback）。
- `src/app/routes/route-modules.ts`：所有路由页面组件（含端口适配器注入、auth-scene、AgentPanelHost、AuthDialogHost）的唯一声明处；`preloadFeature(key)` 预热该域全部页面组件。路由文件只负责参数/导航回调/Suspense。

### 2.3 启动时序与首屏后预取

```text
T0 HTML（黑底 + 发丝进度 + 关键 CSS）
T1 main.tsx（入口静态闭包只有 i18n + route-paths + route-loaders，零 React）：
   · initI18n({ areas: ['app', 当前路由域] })
   · loadFeature(当前路由域)        ← 模块 + 文案字节并行（当前页只拉当前页）
   · import('@/app/mount')
T2 i18nReady（等 app + 当前域文案，最多 2 个文案 chunk）
T3 await appChunk → await preloadFeature(当前域)（组件选择器/端口就绪）→ createRoot 渲染
   首帧直接是当前页内容，无路由 fallback 闪烁
T4 当前页组件提交 → markFirstScreenReady()：
   · 延后挂载 AgentPanelMount / AuthDialogHost（agent 29.4 KB、auth-scene 6.8 KB 不再抢首屏）
   · 启动后台空闲预取队列：canvas → drama → creation → assets → tasks → workbench → skills
     → ecommerce → shortplay → account → admin（跳过当前域；auth/agent 不进队列）
     requestIdleCallback(timeout 2000)，一个任务 settle 后才等下一次空闲；慢网/saveData 跳过
   · 侧栏导航 onMouseEnter / onFocus 立即 `preloadFeature(域)`（与路由懒加载共用同一 Promise）
```

## 3. 构建数据（vite build 后按 manifest 静态闭包 + gzip -9 估算）

基线来自本轮改动前同一工作树的 `dist`（含当时未提交改动）：

| 指标 | 改动前 | 改动后 |
| --- | --- | --- |
| 启动门等待的文案 chunk | 14 个 / 37,865 B gzip | `/`：app + creation = 2,600 B gzip（2 个） |
| 入口 chunk | 2,426 B gzip | 4,757 B gzip（多出的是域加载器映射，仍零静态 import） |
| `/` 首屏内容所需 JS（entry + mount 静态闭包 + 文案 + creation chunk） | 约 212.7 KB + 串行等 mount 后再拉 creation 6.2 KB | **181,366 B gzip**（creation 在 T1 并行） |
| `/canvas/:id` 首屏内容所需 JS | 约 212.7 KB + 串行拉 canvas 103.1 KB | **291,840 B gzip** 总量，canvas 自 T1 并行（不再等 T2/T3） |
| 首屏竞争 chunk | agent 29,151 B + auth-scene 6,749 B 在首帧渲染时同时发起 | 延后到当前页提交之后，再进后台空闲队列 |
| CSS | 14,170 B gzip | 14,176 B gzip（未改） |

> 以上为静态体积/请求编排估算，不是现场 LCP；真实设备数据需按 AGENTS.md 用 Performance / Network API 手工取证。

## 4. 维护规则与残余

- 新增业务域路由：在 `route-loaders.ts` 补 `featureLoaders` + `FEATURE_MESSAGE_AREA`，`route-modules.ts` 声明页面组件并加入 `FEATURE_PAGES`，`route-paths.ts` 补路径规则，`router.tsx` 的 `handle.feature` 标注；`route-paths.test.ts` 会对比路由表与解析器。文案源新增后重跑 `bun run i18n:gen` 即可。
- 后台预取队列顺序集中在 `route-prefetch-core.ts` 的 `BACKGROUND_PREFETCH_ORDER`；调顺序只改这一处。
- 未做：CSS 拆分/内联关键样式（当前 14 KB gzip，收益低）；canvas 域内媒体并发/可见性调度；登录恢复槽位接入后的预取触发点。
- 验收备注：本轮新增/修改文件 `tsc --noEmit` 无报错；工作树另有 canvas 域未提交改动造成的既有 typecheck 报错（`features/canvas/index.ts` 缺导出、`canvas-library-*.test.tsx` happy-dom 类型）与 guard G5 违规（`canvas-library-card.tsx` / `canvas-library-page.tsx` 模块级译文调用），与本次改动无关，未触碰。

## 5. 复核记录（2026-12-17）

按设计定稿逐条审计现状实现并复跑验证：

- `bun run i18n:check`：通过（2165 keys × 2 locales）。
- 窄测试：`areas.test.ts` / `route-paths.test.ts` / `route-lazy.test.ts` / `route-prefetch-core.test.ts` / `i18n-registry.test.ts` / `gen-i18n.test.ts` 共 19 用例 + creation / drama 挂载回归 11 用例全部通过。
- `vite build`：成功；`node scripts/bundle-guard.mjs`：B1/B2/B3 通过；入口 chunk 4,795 B gzip、manifest 无静态 imports。
- manifest 静态闭包复算：`/` 首屏 181,383 B gzip、`/canvas/:id` 首屏 291,840 B gzip，闭包内无其他业务域 chunk，agent（29.39 KB gzip）与 auth-scene（6.81 KB gzip）不在首屏闭包。
- `tsc --noEmit` / `guard.mjs`：仅剩工作树中 canvas 域既有未提交改动的报错与 G5 违规（见上），本次触达文件零新增。