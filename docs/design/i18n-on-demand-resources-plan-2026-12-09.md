# i18n 按当前语言按需加载专项施工方案（2026-12-09）

> 本文只给施工裁决与验收判据，不改生产代码 / 测试代码。开工前 `git status` 已确认目标 md 不存在；基线引自 `docs/design/frontend-canvas-load-perf-2026-12-09.md:2,15-19`（2026-12-09 本地 `vite build` 实测），动工前必须重测。
> 工具约定：前端在 `web/`，用 `/g/dev/bun/bun`；`bunx` 不在 PATH。

## 1. 目标与收益

| 项 | 现状 | 目标 | 依据 |
| --- | --- | --- | --- |
| 首屏 `i18n-*.js` | 1,114.86 KB raw / **348.00 KB gzip** | 60~90 KB gzip（单语言 + i18next 运行时） | 性能落档文档 `:16`；源文件 gzip 汇总见下表 |
| 首屏 JS 合计 | ~564 KB gzip | ~276~304 KB gzip（**-46%~-51%**） | 性能落档文档 `:13-19` |
| 首屏文案语言数 | 6 语言 × (1 公共 + 10 区域) = 66 份 | 1 语言 × 11 份 | `web/src/i18n/index.ts:7-19`、`web/src/i18n/areas.ts:3-25` |
| 初始化 | 同步 `initAsync:false`，全部内联 | 启动期 await 单语言 chunk 后仍同步 `initAsync:false` | `web/src/i18n/index.ts:27-34` |

源文案 `gzip -9` 汇总（施工时以构建产物为准）：

| 语言 | raw | gzip |
| --- | ---: | ---: |
| zh-CN | 201,662 B | 66,662 B |
| en-US | 210,635 B | 60,790 B |
| fr-FR | 239,687 B | 68,279 B |
| de-DE | 236,827 B | 69,160 B |
| ja-JP | 265,293 B | 72,608 B |
| ko-KR | 245,895 B | 69,619 B |

**为什么收益最大**：i18n 模块被 `AppProviders`（`web/src/components/layout/app-providers.tsx:31`）和大量页面/service 静态引用，两个入口（`web/src/main.tsx:10-17`）都会走到它；它不是懒加载页面的一次性成本，而是每个首屏都强制下载、且体积为 `vendor-react` 的 2 倍以上。改为单语言后，其他 5 份文案只在用户真正切换时下载（当前策略甚至是整页 reload 后再下载）。

## 2. 现状证据链

| 环节 | 代码定位 | 事实 / 后果 |
| --- | --- | --- |
| 入口触发 | `web/src/main.tsx:10-17` | `/welcome` 与工作区两分支都动态 import 入口，但入口链上静态引用 `@/i18n`，i18n chunk 进入首屏 modulepreload。 |
| 渲染宿主 | `web/src/application.tsx:21-27`、`web/src/components/layout/app-providers.tsx:31,91` | `createRoot` 渲染 `AppProviders`，后者静态 import `i18n` 并包 `I18nextProvider`；所有 `t()` 都依赖该实例。 |
| 全语言公共文案 | `web/src/i18n/index.ts:7-12,14` | 静态 import 6 个 `messages/<locale>`，组成 `CORE_CATALOGS`。 |
| 全区域文案 | `web/src/i18n/areas.ts:3-12`、`web/src/i18n/messages/areas/create/index.ts:1-8` | `areas.ts` 静态 import 10 个区域；每个区域 index 再静态 import 6 语言。 |
| 全量合并 | `web/src/i18n/index.ts:17-19,27-34` | `buildResources()` 把 6 语言 × (core + 10 区域) 全量塞进 `resources`；`initAsync:false` 同步初始化。 |
| 语言来源 | `web/src/stores/use-locale-store.ts:13-29`、`web/src/i18n/initial-locale.ts:51-64` | store 创建时同步执行 `resolveInitialLocale()`；persist 默认 localStorage 同步 hydrate，`merge` 再次用 URL > stored > browser > system > en 计算。故 `i18n/index.ts:29` 读到的是最终语言，而不是默认英文。 |
| fallback | `web/src/i18n/locales.ts:14`、`web/src/i18n/index.ts:30` | `DEFAULT_LOCALE = "zh-CN"` 且作为 `fallbackLng`：即便只内联一种语言，缺 key 仍会尝试中文。 |
| 切换 | `web/src/i18n/index.ts:36-38,50-58`、`web/src/components/layout/language-menu.tsx:39,62` | store 变化触发 `changeLanguage`；`switchLocale` 保存后整页 reload，避免模块级文案新旧语言混排。 |
| 语义依赖 | `web/src/services/api/error-codes.ts:2,51`、`web/src/pages/create/home-greeting.tsx:5,38` | `DEFAULT_LOCALE` / `matchAppLocale` 表示「中文源语言」语义，不是可随意改成 en-US 的开关。 |
| 测试契约 | `web/test/i18n-catalogs.test.ts:3-13,26-57,66-72`、`web/test/preload-locale.ts:1-5`、`web/bunfig.toml:1-2` | 测试静态 import 全部 6 语言并逐 key/placeholder 对齐 zh-CN；测试启动强制 zh-CN；测试不在 `tsc` 范围（`web/tsconfig.json:20`），漂移只能靠 bun test 发现。 |
| 构建配置 | `web/vite.config.ts:47-55` | `includeDependenciesRecursively:false` + 分组；动态 import 的按语言 adapter 有拆分条件，但产物名与 preload 图需实测。 |

## 3. 关键难点与裁决

### 3.1 同步初始化 vs 异步 import（核心裁决）

**裁决：采用「启动期 await 单语言 chunk → 仍以 `initAsync:false` 同步 init」；不使用 i18n 模块顶层 await，也不保留 6 语言内联。**

| 方案 | 优点 | 否决 / 采纳理由 |
| --- | --- | --- |
| A. 顶层 await（在 `@/i18n` 内 await 动态 import） | 所有 importer 自动等待，无需改启动顺序 | `vite.config.ts:48-55` 开启 `strictExecutionOrder` 与自定义分组，TLA 会改变入口 modulepreload 图；测试 fixture 模块级 `i18n.t`（如 `web/test/fixtures/studio-navigation-capabilities.harness.tsx:87`）也隐式依赖时序，难排查。不推荐。 |
| B. 保留同步 init，只内联 `BOOTSTRAP_LOCALE=en-US`，运行时再切 | 改动最小 | 非英文用户首帧英文、随后 reload/changeLanguage，违背「同步拿得到最终语言」的事实（`use-locale-store.ts:16,25`），还可能混入模块级已生成的文案。仅作为止损方案。 |
| **C. 启动期 await（推荐）** | 首屏只拉 1 个语言 chunk；首帧即目标语言；`t()` 全部保持同步 | 需改 `main.tsx` 与测试 preload；行为显式、可测、可回滚。 |

目标结构（施工时按此实现，非生产代码提交）：

```ts
// web/src/i18n/index.ts（改造后要点）
// 删除 areas.ts 与 6 个 messages/<locale> 的静态 import。
const i18n = i18next.createInstance();
let ready: Promise<void> | undefined;

export const i18nReady = (ready ??= (async () => {
    const locale = useLocaleStore.getState().locale;       // 同步、已是最终语言
    const bundle = await loadLocaleResources(locale);      // 动态 import 单语言 adapter
    await i18n.use(initReactI18next).init({
        resources: { [locale]: bundle },
        lng: locale,
        fallbackLng: false,                                // 见 3.3
        initAsync: false,
        returnNull: false,
        interpolation: { escapeValue: false },
    });
    useLocaleStore.subscribe((state, previous) => {
        if (state.locale !== previous.locale && i18n.hasResourceBundle(state.locale, "translation")) {
            void i18n.changeLanguage(state.locale);        // 见 3.2：未加载语言不切换
        }
    });
})());

export async function ensureLocaleResources(locale: AppLocale) { /* 测试用：缺失时 addResourceBundle */ }
```

```ts
// web/src/main.tsx（改造后要点）
installChunkRecovery();                       // 保持第一行（:7）
async function boot() {
    const { i18nReady } = await import("@/i18n");
    await i18nReady;                           // 两个入口分支前统一 gate
    if (/^\/welcome\/?$/.test(window.location.pathname)) {
        void bootstrapAppearance().catch(() => undefined);
        void import("./welcome-application");
    } else {
        const appearanceReady = isIsolatedPrevisRepro(import.meta.env.DEV, window.location.pathname) ? Promise.resolve() : bootstrapAppearance();
        void appearanceReady.catch(() => undefined);   // appearance 仍不阻塞渲染
        void import("./application");
    }
}
void boot();
```

启动顺序影响：

- `application.tsx` **无需改代码**：`createRoot` 在 `main.tsx` 的 `await i18nReady` 之后才执行（`application.tsx:21`）。
- `AuthSessionHydrator` 的 `getAuthSession()` 在 React 渲染后的 `useEffect`（`web/src/components/auth/auth-session-hydrator.tsx:13-17`）才开始，天然晚于 i18n ready，不需要额外 gate。
- `Suspense` loader 的 `t("shell.preparing")`（`app-providers.tsx:46`）与路由 loader（`web/src/router.tsx:86-103`）都在渲染期求值，ready 保证不会先渲染出 key 字符串。
- 测试：`web/test/preload-locale.ts:5` 设完 zh-CN 后追加 `const { i18nReady } = await import("@/i18n"); await i18nReady;`（Bun preload 支持 TLA，**需施工时实测**），否则直接 import `@/i18n` 的 fixture 会在未初始化时取 `t()`。

### 3.2 `switchLocale()` 与按语言 import

**裁决：保留整页 reload；生产路径不做运行时 `addResourceBundle`。**

- 理由：`web/src/i18n/index.ts:50-53` 已明确 reload 是为了避免模块加载期 / 缓存数据里的文案新旧语言混排；语言菜单两处入口（`language-menu.tsx:39,62`）都走它。
- 配合点：`switchLocale` 先 `setLocale(next)` 再 `reload()`（`index.ts:56-57`），这中间 store 订阅（`index.ts:36-38`）会同步触发 `changeLanguage(next)`。若 next 尚未加载，会把 `i18n.language` 改成无资源语言。必须按 3.1 伪代码加 `hasResourceBundle` 守卫；reload 后 `main.tsx` 重新按 store 新值 await 对应 chunk。
- `ensureLocaleResources()` 仅用于测试 / 未来去 reload 的演进；不在当前 `switchLocale` 中调用，避免为「即将卸载的页面」多下载一个 chunk。

### 3.3 `fallbackLng`

**裁决：改为 `fallbackLng: false`，不保留 zh-CN 第二份运行时兜底；`DEFAULT_LOCALE="zh-CN"` 保留，仅作为「源语言 / 语义中文」常量。**

| 选项 | 代价 | 结论 |
| --- | --- | --- |
| 保留 `fallbackLng: DEFAULT_LOCALE` | 非中文界面每次多拉 ~60~75 KB gzip；且缺 key 时静默显示中文，掩盖翻译缺口 | 否决 |
| 去掉 fallback，靠测试门禁 | 缺 key 会显示 key 字符串（`returnNull:false` 已是现状 `index.ts:32`） | **采纳**：`i18n-catalogs.test.ts:29-53` 已逐 key / placeholder 对齐 zh-CN，把它升级为 CI 门禁即可 |
| 过渡期保留 zh 兜底 | 收益从 ~290 KB 降到 ~200 KB gzip | 仅当门禁未收敛时临时启用，见第 5 节 B 方案 |

`error-codes.ts:51` 和 `home-greeting.tsx:38` 比较的是 `DEFAULT_LOCALE` 语义，不是 i18next fallback；**不要**为了「默认英文」把 `DEFAULT_LOCALE` 改成 `en-US`，否则中文错误原文策略会被破坏。

### 3.4 `areas.ts` 10 区域 × 6 语言拆分

**裁决：按语言聚合，一个语言一个 chunk；不按区域拆。**

```text
web/src/i18n/resources.ts               # 6 个显式动态 import 的 loader map
web/src/i18n/resources.zh-CN.ts         # 静态 import messages/zh-CN + 10 个 areas/*/zh-CN，导出 resources
web/src/i18n/resources.en-US.ts         # 同上
... 其余 4 个语言 adapter
```

- 每个 adapter 产出 `{ translation: { ...core, home: ..., create: ..., ..., ecommerce: ... } }`，形状与现 `buildResources()`（`index.ts:17-19`）一致，命名空间不变，`t("create.home.title")` 无需改调用方。
- 按语言聚合：首屏 1 个请求、约 60~90 KB gzip；按区域拆会产生最多 10 个并行请求 + 60 个 chunk，且构建 grouping（`vite.config.ts:51-55`）下更容易把区域 chunk 并回 entry，收益不稳定。
- 预加载：只加载当前语言；不预取其他 5 种。可选优化是语言菜单 hover 时 `void loadLocaleResources(next)`，**本波不做**，避免把节省的字节又提前发出去。
- `web/src/i18n/areas.ts:3-25` 保留为测试专用 catalog（测试 `:4,42` 仍需要），生产 `index.ts` 不再 import 它；建议加注释「test-only」防止误引用。

### 3.5 初始语言在 import 文案前同步拿到

**裁决：直接用 `useLocaleStore.getState().locale`，不需要先英文再切。**

- `use-locale-store.ts:13-29` 的 `create(persist(...))` 在模块求值时同步设置 `locale: resolveInitialLocale()`（`use-locale-store.ts:16`），同步 storage 的 `merge` 也同步执行（`use-locale-store.ts:22-27`）。
- `i18n/index.ts:4` 先 import store，ESM 依赖先求值；`index.ts:29` 读到的已是 URL `?lang=` > 持久化偏好 > `navigator.languages` > `navigator.language` > `Intl` > `BOOTSTRAP_LOCALE="en-US"`（`initial-locale.ts:7,51-64`）的结果。
- 因此 `BOOTSTRAP_LOCALE` 只是「全都读不到时」的英文默认，不是首帧强制语言；`resolveInitialLocale` 返回 ja-JP 时首屏直接拉 ja-JP chunk。
- **需施工时实测**：Bun/happy-dom 下 zustand v5 persist 的 hydrate 是否完全同步；若未来改异步 storage，需要把 `i18nReady` 与 `persist.onFinishHydration()` 串起来，否则会先按 en-US 加载再切。

### 3.6 测试：全量 key 一致性如何保留

**裁决：保留测试侧全量静态 import，生产侧不 import；新增 ready / 资源加载门禁。**

- `web/test/i18n-catalogs.test.ts:3-13` 的 6 语言 + `AREA_CATALOGS` import 继续作为「各语言 key / placeholder 与 zh-CN 一致」的契约（`:29-53`），不能因为生产拆包而删掉；它们只存在于测试图，不进前端 bundle。
- 改造点：
  1. `web/test/preload-locale.ts:5` 后 await `i18nReady`，保证 fixture 中模块级 `i18n.t` 可用；
  2. 切换用例（`i18n-catalogs.test.ts:66-72`）在 `setLocale("ko-KR")` 前 `await ensureLocaleResources("ko-KR")`，否则 `fallbackLng:false` 下会拿到 key；
  3. 新增断言：初始只 `i18n.hasResourceBundle("zh-CN","translation")` 为 true，其他语言为 false；并断言 `i18n.options.fallbackLng === false`；
  4. `web/tsconfig.json:20` 不含 `test/`，这些改动必须由 bun test 覆盖，不能只靠 typecheck。

## 4. 分批施工计划

| 波次 | 写域 | 内容 | 退出条件 / 验证 |
| --- | --- | --- | --- |
| W0 基线与适配器 | 新增 `web/src/i18n/resources.ts`、`resources.<locale>.ts`（6 个） | 只建立按语言聚合的 adapter，不改 `index.ts` 行为；记录基线 `dist/assets/i18n-*.js` raw/gzip 与 `index.html` modulepreload | `typecheck` 0；`bun test test/i18n-catalogs.test.ts` 通过；基线数字落施工记录 |
| W1 主路径切换 | `web/src/i18n/index.ts`、`web/src/main.tsx`、`web/test/preload-locale.ts` | 按 3.1 / 3.2 / 3.3 改造 init、gate、订阅守卫、fallback；`areas.ts` 标注 test-only | `typecheck` 0；`bun test test/i18n-catalogs.test.ts test/initial-locale.test.ts` 通过；build 后 `index.html` 不再出现 6 语言全量 i18n chunk |
| W2 契约收紧 | `web/test/i18n-catalogs.test.ts` | 按 3.6 加 `ensureLocaleResources`、单 bundle 断言、fallback 断言 | 定向测试全绿；缺 key / placeholder 场景能被测试拦住 |
| W3 验收 | 无代码写域 | `git diff --check`；`/g/dev/bun/bun run build`；对比 W0/W1 的 i18n chunk gzip 与首屏总 gzip | i18n chunk ≤ 90 KB gzip、首屏节省 ≥ 200 KB gzip；否则进入第 5 节止损 |

验证命令（在 `web/` 下）：

```bash
/g/dev/bun/bun run typecheck
/g/dev/bun/bun test test/i18n-catalogs.test.ts test/initial-locale.test.ts
/g/dev/bun/bun run build
gzip -9 -c dist/assets/i18n-*.js | wc -c   # 逐个 chunk 对比；需施工时实测产物名
```

## 5. 风险与止损

| 风险 | 症状 | A 方案（推荐路径收敛） | B 方案（止损） |
| --- | --- | --- | --- |
| Rolldown 把 6 个 adapter 又并回 entry | `index.html` modulepreload 仍只有一个巨大 i18n chunk，gzip 无下降 | 检查是否有人静态 import `resources.*`；保持 `includeDependenciesRecursively:false`（`vite.config.ts:54`），把 6 个 loader 拆成独立文件、用 `import.meta.glob(..., { eager:false })` 生成 map（**需施工时实测**产物） | 回退到「内联 en-US + 异步切实际语言」，至少首屏去掉 5 语言；接受一次英文闪现 |
| 首帧等待 chunk 反而变慢 | 弱网下 LCP 上升 | 只 await 单语言 chunk；appearance 保持并行不阻塞（`main.tsx:15-17`）；对比 W0/W1 真机数据 | 内联 `BOOTSTRAP_LOCALE=en-US` 同步 init，后台加载目标语言后 `changeLanguage` + reload |
| key / placeholder 门禁失败 | `fallbackLng:false` 暴露 key 字符串 | 修复对应语言 catalog，让 `i18n-catalogs.test.ts:29-53` 全绿后再去掉 fallback | 临时恢复 `fallbackLng: DEFAULT_LOCALE`，多付 ~60~75 KB gzip，登记技术债并在下波修 |
| store hydrate 在测试 / 浏览器不同步 | 首屏按 en-US 加载后又切，或测试断言语言错乱 | 把 `i18nReady` 串上 `persist.onFinishHydration()`；`preload-locale.ts` 先 set zh-CN 再 await ready（**需施工时实测**） | 测试 preload 内显式 `addResourceBundle(zh-CN)`，生产仍走 gate |
| 订阅守卫遗漏 | 切语言瞬间 `i18n.language` 变成无资源语言、出现 key 字符串 | 严格按 3.1 伪代码加 `hasResourceBundle`；补一条 store 订阅单测 | `switchLocale` 改为先 `reload()`、不调用 `setLocale` 前触发订阅（不推荐，需重新评估持久化时序） |
| 收益被其他静态 import 稀释 | build 后 i18n chunk 变小但首屏总 gzip 未明显下降 | 与性能落档文档 `:6-11` 同口径重测；确认 antd/dayjs 6 语言静态 import（`app-providers.tsx:6-17`）属于另一专项，不混入本波指标 | 停止本波扩大范围，另立专项，避免把 reload / 语言语义一起改坏 |
| **模块顶层 `translate()` 固化未初始化文案**（主 agent 复核补充） | `src/components/canvas/canvas-node-text-detection.ts:8` 在模块顶层 `export const ... = translate(...)`，求值一次即固化。若该模块在 `i18nReady` 之前被 import，常量永久变成 key 字符串 | 严格保持 `main.tsx` 的 `await i18nReady` 在 `import("./application")` **之前**（3.1 已如此）；W1 验收加一条：画布页加载后断言该常量为真实文案而非 key。全仓仅此 1 处顶层固化（已扫描确认），其余 `translate()` 均在渲染 / 函数体内 | 若 gate 被迫后移，把该常量改为函数内惰性求值 `canvasTextDetectionSupportError` 中调用 `translate()` |
