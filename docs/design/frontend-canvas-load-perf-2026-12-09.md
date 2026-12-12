# 前端 canvas 加载性能：侦察证据、优化机会与并行施工编排（2026-12-09）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：「16077 模块、6.54s」等数字为 2026-12-09 本地 `vite build` 实测，随分支漂移。
> 施工编排中引用的 `canvas-event-consumer.ts` 行号在 W7/W10 后已漂移（现 871 行）。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 本文是会话落档 + 派发依据。所有数字来自 2026-12-09 的本地 `vite build` 实测（16077 模块，6.54s）与源码定位，随分支漂移，动工前重测。
> 分支：`codex/local-changes-bundle-pr9`。本文只承载意图与写域；专项施工细节见各子文档。

## 1. 背景与触发

用户诉求：检查前端 canvas 相关内容是否还有优化空间、能否提高加载速度；随后提出增加「按浏览器 / 系统语言侦测初始默认语言」的独立模块，并要求「读到语言前先以英文加载」。

## 2. 侦察证据（实测）

### 2.1 首屏强制下载（index.html modulepreload）

合计约 **564 KB gzip**：

| chunk | 原始 | gzip | 说明 |
| --- | --- | --- | --- |
| `i18n-*.js` | 1,114.86 KB | **348.00 KB** | 6 种语言文案 + 10 个区域目录全量静态内联，首屏强载 |
| `vendor-react-*.js` | 518.67 KB | 161.13 KB | react/react-dom/router/zustand/tanstack，运行时必需 |
| `es-*.js` | 67.38 KB | 22.67 KB | 小头 |
| `request-*.js` | 49.73 KB | 18.99 KB | 小头 |
| `index-*.js` | 37.21 KB | 12.96 KB | 入口 |

### 2.2 大型懒加载 chunk（进入画布页才拉，非首屏）

| chunk | 原始 | gzip | 内容 |
| --- | --- | --- | --- |
| `chunk-EIO257PC` | 1,821.15 KB | 744.55 KB | harfbuzz 字体子集 WASM（`hb_subset`），导出 PDF 时字体裁剪 |
| `project-*.js` | 1,800.91 KB | 559.83 KB | canvas 项目页主块：`pages/canvas/project.tsx` 4003 行 + 静态引入的数十个 modal |
| `dist-esm-*` | 1,296.89 KB | 382.57 KB | 重型依赖 |
| `three.module-*` | 727.75 KB | 186.83 KB | 3D / previs |
| `wasm-*` | 622.41 KB | 232.19 KB | — |
| `canvas-submap-node-*` | 557.32 KB | 160.61 KB | 子图 |

### 2.3 构建告警

`[INEFFECTIVE_DYNAMIC_IMPORT]`：`services/canvas-generation-consumer.ts` 被 `lib/canvas/canvas-generation-task-sync.ts` **同时静态 + 动态 import**，动态 import 不生效、无法拆包。静态引用方还有 `pages/canvas/project.tsx`、`use-canvas-generation-retry.ts`、`use-canvas-generation.ts`、`use-canvas-image-layer-groups.ts`、`use-canvas-media-tools.ts`、`use-canvas-operation-history.ts`。

### 2.4 已经做对、不要动的部分

- 页面级 `lazy` 完整（`router.tsx` + `routes/workspace-route-modules.ts`），`preloadable-lazy.ts` 预取后同步渲染避免 Suspense 闪白，空闲期逐个预取。
- 重型库全懒加载：tldraw / excalidraw（`canvas-drawing-editor-modal.tsx:14-15`）、three / previs、ffmpeg、pixi / live2d、harfbuzz WASM。
- 字体 unicode-range 分片按需下载（noto-sans-sc / noto-serif-sc 每个 woff2 仅几 KB），非一次性全量。
- `vite.config.ts` 已配 codeSplitting 分组（vendor-react / icons / antd），且 `includeDependenciesRecursively:false` 有明确注释。

## 3. 已落地改动（本次会话，未提交）

| 文件 | 改动 |
| --- | --- |
| `web/src/i18n/initial-locale.ts`（新增） | `BOOTSTRAP_LOCALE = "en-US"`；`resolveInitialLocale()` 纯函数，优先级 `URL ?lang=` → 已保存偏好 → `navigator.languages` → `navigator.language` → `Intl` 系统 locale → 英文；`collectBrowserLocaleSources()` 采集环境。映射复用 `matchAppLocale` |
| `web/src/stores/use-locale-store.ts` | 初始值改用 `resolveInitialLocale()`；persist `merge` 注入已保存偏好 + 浏览器来源，使 `?lang=` 可覆盖旧偏好 |
| `web/test/initial-locale.test.ts`（新增） | 6 例覆盖优先级 / 英文默认 / 非法值 |

验证：typecheck 0；定向 13/13；全量 4046 pass / 7 skip / 1 fail（既有 `welcome-contributors.test.ts`，README 贡献者表被 commit e86c28e6 移除，与本主题无关）。

## 4. 优化机会清单

| 编号 | 项目 | ROI | 风险 | 处置 |
| --- | --- | --- | --- | --- |
| #0 | 旁路清理：`detectBrowserLocale` 生产零引用、仅测试在测，删除并迁移断言 | 中（清债） | 低 | 主 agent 本轮直接做 |
| #1 | i18n 按当前语言加载（首屏 -55%，348KB → ~60KB gzip） | **最高** | 高（同步 init、fallbackLng、areas 10×6、switchLocale reload、测试依赖全量 import） | 专项调研 → 施工 md（agent A） |
| #2 | 拆 `project.tsx` 巨块（modal 逐个 lazy） | 高 | 中（4003 行、50+ import，需区分首屏必需与打开才用） | 专项调研 → 施工 md（agent B） |
| #3 | 修 `INEFFECTIVE_DYNAMIC_IMPORT` 拆包失效 | 中 | 低-中（需确认静态引用方可否直接复用符号、无循环依赖） | 直接施工（agent C） |

## 5. 并行写域矩阵（文件级零重叠）

| 执行方 | 写域 | 可与谁并行 | 共享文件归属 |
| --- | --- | --- | --- |
| 主 agent | `web/src/i18n/locales.ts`、`web/test/i18n-catalogs.test.ts`、本文 | — | 语言契约（`initial-locale.ts` / `use-locale-store.ts` / `initial-locale.test.ts`）主 agent 独占，子 agent 只读 |
| agent A（调研） | 仅新增 `docs/design/i18n-on-demand-resources-plan-2026-12-09.md` | 全部 | 不改任何生产 / 测试代码 |
| agent B（调研） | 仅新增 `docs/design/canvas-project-lazy-split-plan-2026-12-09.md` | 全部 | 不改任何生产 / 测试代码 |
| agent C（施工） | `web/src/lib/canvas/canvas-generation-consumer.ts` 及其静态引用链、相关测试 | 全部 | 不改语言契约、不改 `project.tsx`、不改任何 md |

纪律（来自 refactor-playbook §06 与项目 AGENTS.md）：
- 开工前 `git status`，发现写集文件被并发改动立即停下报告，不覆盖、不裁决。
- 子 agent 不 commit / 不 push；主 agent 复核 diff、定向测试后统一收口。
- 不做全量测试兜底（全量有既有用例失败），用 typecheck + 定向测试 + `git diff --check` 验收。

## 6. 决策与待办

- [x] 用户确认：范围=先侦测并接入 store；来源含 URL 参数与已保存偏好；读到语言前先用英文。
- [x] #0 旁路清理完成：`locales.ts` 删除 `detectBrowserLocale`，`i18n-catalogs.test.ts` 移除旧断言；typecheck 0、定向 13/13、无残留。
- [x] agent A 已产出 `docs/design/i18n-on-demand-resources-plan-2026-12-09.md`（193 行）。主 agent 复核：代码定位属实（create/index.ts 顶层 import 6 语言、tsconfig 不含 test、105 处静态 import i18n、store 同步 hydrate）；5 项核心裁决（启动期 await 单语言仍同步 init / 保留 reload + hasResourceBundle 守卫 / fallbackLng:false / 按语言聚合 chunk / 直接用 store 最终语言）均站得住。补充 1 条遗漏风险：`canvas-node-text-detection.ts:8` 模块顶层 `translate()` 固化，W1 gate 必须严格前置于 application import，已写入施工 md 风险表。**待用户裁决是否施工。**
- [x] agent B 已产出 `docs/design/canvas-project-lazy-split-plan-2026-12-09.md`（322 行）。主 agent 复核：约 50 个 import 逐个给了行号/触发点/gate；三处「同模块拆不动」约束均属实（`canvas-style-picker-modal.tsx:402` 的 `resolveProjectCanvasStyle`、`canvas-node-toolbar.tsx:102/614`  toolbar 与 InfoModal 同模块、`storyboard-asset-picker-modal.tsx:5` 静态引用 ProjectAssetModal）；`preloadable-lazy.ts` 路径与波次 2 的 4 个测试文件均存在。裁决（统一 preloadableLazy + 顶层 lazy 边界 + `state &&` gate + fallback 不包画布 + 不做大搬家）站得住。预期主块 -160~230 KB gzip。**待用户裁决是否施工。**
- [x] agent C 拆包修复已施工并复核：`canvas-generation-task-sync.ts:14` 把 `applyCanvasGenerationTaskNodeEffect` 合并进静态导入、删除 :697 冗余动态 import。主 agent 独立构建验证：`INEFFECTIVE_DYNAMIC_IMPORT` 计数 0，告警消失；typecheck / 定向 10 pass / `git diff --check` 全过。其余三个动态 import（user-data-sync / project-asset-sync / generation-task-materializer）是有效拆包点，保留。
- [x] 用户裁决：**#1 与 #2 两个都施工**（2026-12-09）。已并行派发施工 agent，写集零重叠：i18n builder 独占 `i18n/*`、`main.tsx`、`test/preload-locale.ts`、`test/i18n-catalogs.test.ts`；canvas builder 独占 `pages/canvas/project.tsx`、`canvas-style-picker-modal.tsx`、`lib/canvas/canvas-style-presets.ts`。两者均避开主线的 6 个既有改动；`i18n-catalogs.test.ts` 主线已删旧断言，明确要求只追加不回退。构建各写 `dist-i18n` / `dist-canvas` 独立目录避免产物冲突。施工完由主 agent 独立复核 diff + 构建 + chunk 体积对比。
- [x] 施工 agent 返回后主 agent 复核完成（2026-12-09）：
  - **#1 i18n 按需加载达标**：6 个语言 chunk 独立生成（52-61 KB gzip），首屏仅 i18n runtime 3.2 KB，`index.html` 语言 chunk 出现 0 次；i18n 首屏 gzip 348 KB → 最坏 61 KB（≤90 KB 目标），无需 §5 A 方案。`fallbackLng:false` + `hasResourceBundle` 守卫 + 订阅守卫均落地。
  - **#2 canvas 拆块达标**：project 主块 1,800,914 / 553,265 gzip → 949,812 / 292,269 gzip（-831 KB raw / -255 KB gzip）。38 个 `preloadableLazy` + `state &&` gate + Suspense 只包 modal；`resolveProjectCanvasStyle` 解耦到 `canvas-style-presets.ts`，style-picker 重导出。`CanvasNodeLightingPanel` / `CanvasNodeInfoModal` / `CanvasScriptEditor` 因同模块静态依赖未 lazy（施工 md 已标注，属预期不可收敛）。
  - **构建告警清零**：`INEFFECTIVE_DYNAMIC_IMPORT` 计数 0。
  - **回归修复**：i18n 契约变化（`fallbackLng:false` + 单 bundle）导致 3 个测试失败，主 agent 修复——`home-greeting.test.ts` 六语言测试与 harness 补 `ensureLocaleResources` + try/finally 清理避免污染共享单例；`studio-navigation-capabilities.harness.tsx` 首个 test 冷启动 26s 超 5s 默认（热缓存 2s），加 35s 显式 timeout 与外层 45s 对齐。
  - **最终验收**：typecheck 0；定向 20/20；全量 4115 pass / 7 skip / 1 fail（唯一 fail 为既有 README contributors 表，与本次无关，基线一致）；`git diff --check` 干净；`dist` 与临时日志已清理。写集零越界。
- [x] 伪静态/加载优化专项调研（用户点名 zzai.app/canvas 案例）：`docs/design/frontend-pseudo-static-and-load-opt-research-2026-12-09.md`（174 行，仅新增 md）。主 agent 复核关键定位属实（chunk-recovery.ts:6 只听 vite:preloadError、welcome-application.tsx:8-14 render 前 await、产物带 hash、临时目录已清）。核心裁决：① "伪静态"拆 5 概念逐条裁决，try_files 回 index.html 只是 SPA 正确性配置非性能项；② canvas 强交互+登录态，预渲染/SSR/SEO 兜底不适用，/welcome 条件适用、/docs 已独立 Next.js；③ zzai /canvas 实为空壳 SPA + rsbuild，非 SSR，自身 noindex，首屏资源原始 10.38MB，快来自 TTFB 0.254-0.293s + defer 拆分 + 长缓存 + 资源重试，非预渲染；④ 最高 ROI 为部署层 hash 资源 immutable 长缓存 + br/gzip + HTML no-cache；⑤ 应用层真实缺口：资源失败恢复只覆盖 JS chunk（vite:preloadError），未覆盖 CSS/link/img，无换域重试（需部署方先提供镜像域）。
- [x] zzai 开源溯源调查（用户要求，已知含 new-api 不研究）：确认 zzai 运营方 GitHub=T8mars / T8star（B站 @T8star-Aix），90 个仓库。画布功能开源源=`T8mars/T8-penguin-canvas`（企鹅共创版，React 19 + Vite + xyflow 12 + Electron + Tailwind，MIT，672★，含 .agents/skills/zhenzhen-canvas + Creator Agent + zcanvas CLI，关联旧站 ai.t8star.org）。**注意边界**：线上 zzai 是 rsbuild 产物（/static/js/ + data-rsbuild-assets-retry），开源仓库是 Vite 桌面版，同源产品但非精确源码。其他整合：new-api（用户已知，跳过）、ComfyUI_Seedance、RunningHub 工作流、VigoZhao/AI-Visual-Prompt-Cookbook（191 风格库，MIT）、airadar.tv（同生态 AI 雷达）。均未改代码。
- [x] T8-penguin-canvas 设计借镜专项调研（用户要求）：`docs/design/t8-penguin-canvas-design-borrowing-2026-12-09.md`（181 行，仅新增 md，未改代码）。主 agent 复核：写集干净（只新增该 md、无临时残留）；本地「② 已具备」证据全部属实（`canvas-node-lod.ts` 确有 shell/preview/full 三态 + 0.23/0.27 缩放滞回，10 个本地引用文件均存在）；上游 raw 域名本轮网络超时（HTTP 000），已改用 contents API 复核核心证据。核心裁决：真正补我们空白的是**运行时降级**（性能档位 auto/balanced/performance + 可见原因 + 用户回退、冷热节点壳保留 Handle/hooks 不卸载、媒体分类型队列 4/1/1 + 30s 槽位超时 + 交互抢占 + 离屏视频暂停）与 **i18n 硬编码中文基线门禁**，命中 pan 文档 R6「交互帧无降级」与 R5「图4/blob16 并发不一致」；节点注册表主体 / 事件总线 / 三层 LOD / 按功能域 catalog 我们已具备或更强；Electron 桌面、主题矩阵、RunningHub/ComfyUI 绑定、DOM 翻译层、上游简化 Vite 配置明确不适用。Top 3 可落地项见该 md §3，均待用户裁决是否施工。
- [ ] 本会话全部改动未提交未 push，待用户决定是否并入 PR9。
