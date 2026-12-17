# 影策（yingce.tv）线上加载手段拆解调研报告（2026-12-17）

> 本文对老项目 `open-ai-canvas-pr3` 的线上部署版 `https://yingce.tv/` 做**真实浏览器登录态拆解**：首屏时序与骨架、侧边栏常驻 + 右侧工作区延后加载、`/canvas /assets /projects` 请求瀑布与 chunk、以及专门的加载动画/状态模块。
> 方法：① 本地 `curl` 静态抓取（HTML / `index.html` 响应头 / 入口 JS / CSS / 14 个 head 资源，以及关键动态 chunk 的 gzip 铜线体积）；② 桌面环境内置 Chromium 会话（viewport 1383×1251）现场访问并用 Performance / Resource Timing + DOM Mutation 观察器取证，登录态用本次调研专用测试账号（凭据仅用于本次会话，未写入本报告/仓库/日志）。所有数值为**单次现场采样**，随网络、CDN 缓存命中与浏览器缓存波动，仅作结构对照，不作基线。
> 关联文档：`docs/design/gen2/frontend-first-screen-loading-2026-12-17.md`（§9 higgsfield 采纳边界 / §9.7 落点）、`docs/design/gen2/higgsfield-loading-teardown-2026-12-17.md`、`docs/design/gen2/frontend-progressive-loading-and-prefetch-2026-12-17.md`、`AGENTS.md`（§1 硬边界、§7 前端纪律、§10 验证纪律）。

---

## 0. 结论摘要（TL;DR）

1. **站点形态**：Vite / Rolldown 构建的纯 SPA（无 SSR；HTML 壳 + `#root` + 动态 `import()`），与 higgsfield 的 SSR 路线不同，整体更接近新项目的客户端托管模型。
2. **首屏骨架是一条「五段式」门控链**：
   `#root:empty::before` 静态发丝信号 + `#boot-recovery`（「正在打开创作空间」）→ 全屏加载器「正在恢复工作区 / 同步账号、模型和项目数据」（等待 `/api/auth/session` + `applyUserSession`）→ 全屏加载器「正在准备创作环境 / 连接本地能力与模型配置」（等待已登录工作区壳 chunk 的 Suspense）→ 工作区壳（侧边栏 + 顶栏）渲染 → 右侧路由内容（路由 chunk 懒加载 + 页面级/分区级加载态，数据随后填充）。
3. **用户描述的「正在同步账号数据 / 正在加载工作区」在现场与源码里的准确文案不是这两句**：现场和全站 i18n bundle 中均未检索到这两句原文；实际对应的是 `account.ui.loader.label` =「正在恢复工作区」+ 副文案「同步账号、模型和项目数据」，以及 `shell.preparing` =「正在准备创作环境」+ 副文案「连接本地能力与模型配置」，路由级为「正在打开页面」。
4. **侧边栏不重载的原因**：侧边栏属于工作区布局组件（`user-layout` chunk 的 `Ls`）的一部分，位于 SPA 布局路由；路由切换只替换布局内的右侧 children（`.workspace-route-content`）。现场给 `<aside>` 打引用标记后连续切换 `/assets → /canvas → /assets → /projects`，`aside` 始终是同一个 DOM 节点（`isConnected === true` 且 `===` 原节点）。
5. **右侧工作区既是「懒加载 chunk」也是「数据层延后」**：每个路由域有独立 chunk（如 `assets-DBlup7P9.js` 53.9 KB 解码、`canvas-BJSXaa3u.js` 30.2 KB 解码、`projects-Dya3gbgO.js` 9.6 KB 解码 + 依赖 `drama-*.js`）；路由内容渲染后再由 TanStack Query 拉页面数据（`/api/assets`、`/api/canvas-projects`、`/api/projects`、`/api/dramas` 等，单次 0.4–1.9 s）。壳（侧边栏）不等页面数据；部分路由也不等路由 chunk 就保留旧页面（见 §3.2 差异）。
6. **加载动画模块是纯 CSS 动画，没有 Lottie / Canvas / JS 逐帧**：核心是一条 112×2 px 的 `.loading-signal` 扫光条（`i` 元素 `translate(-100% → 250%)`，1.5 s，`cubic-bezier(.35,.05,.65,.95)`，无限循环）。它用 `--loader-clock = performance.now()` 与 HTML 壳内联的 `--boot-signal-clock`（同一 `performance.now()` 时钟）**相位对齐**，React 接管时扫光原地继续，不重头开始。
7. **动画连续性的一套「会话窗口」机制**：`Rre()` 用 400 ms 阈值把连续挂载的 loader 归为同一会话（`--loader-elapsed = 现在 − 会话起点`）；入场动画延迟写成 `calc(40ms/120ms − elapsed)` 且 `both`，所以「正在恢复工作区」→「正在准备创作环境」换状态时 logo 与文案淡入不会重播。现场 DOM 实测 `--loader-elapsed` 从 `0ms` 连续走到 `494.8ms`、`--loader-clock` 从 `594.9ms` 走到 `1089.7ms`。
8. **状态机挂载层级**：全屏 loader `[data-full-screen-loader]`（fixed inset 0，`role="status"`）；路由级 loader `[data-workspace-route-loader]`（`position:absolute; inset:0`，**延迟 140 ms** 才 `is-visible`，只覆盖右侧内容区、不遮侧栏）；页面级/分区级加载态（`workspace-loading-state`、`正在恢复画布`、`正在读取作品`、`正在统计容量`、`历史待同步/已同步` 等）。
9. **超时 / 错误态完备**：静态壳 20 s 慢提示、离线提示、入口脚本 404/410 时抓当前 HTML 对比入口 `src` 并带 `?__chunk_recovery=<ts>` 自动重载一次；启动门失败显示「登录状态恢复失败 / 工作区初始化失败」+ 重试；React 错误边界显示「页面资源加载失败」+ 重试 / 重新加载页面；页面级「画布列表读取失败」+ 重试 + 「正在显示上次缓存的画布列表」。
10. **对新项目的核心取舍**：可借鉴的是**轻量机制类**——启动信号相位对齐 + 连续动画、延迟显示的局部路由 fallback、错误恢复链、分层文案与分区加载态、路由数据 30 s 复用与本地历史先渲染。**不可照搬**的是它的**首屏字节结构**——head 13 个 modulepreload JS 合计 578,087 B gzip / 1,830,695 B 解码（其中全语言 i18n 单 chunk 就占 61.4% 铜线 / 62.3% 解码），首页冷启动单次采样吃进 131 个去重 chunk、解码体量合计约 7.39 MB，还有 Cloudflare RUM beacon——这些与 `frontend-first-screen-loading-2026-12-17.md` §1 不变量 1/2/5 和 `AGENTS.md` §1.3「不做 RUM」、§7.7 i18n 按域按需直接冲突。

---

## 1. 静态入口与首屏骨架（HTML / 入口 JS / CSS）

### 1.1 `index.html` 响应与体量

`curl -H 'Accept-Encoding: gzip' https://yingce.tv/` 实测：

| 项 | 值 |
| --- | --- |
| 状态码 | 200 |
| 铜线（gzip） | 3,637 B |
| 解码 | 11,086 B（10,434 字符） |
| `Cache-Control` | `no-cache, must-revalidate` |
| `cf-cache-status` | `DYNAMIC` |
| `server` / `via` | `cloudflare` / `1.1 Caddy` |
| `Content-Encoding` | `gzip`；`Transfer-Encoding: chunked`，无 `Content-Length` |
| 其他 | `referrer-policy: no-referrer`、`last-modified: Sun, 06 Dec 2026 22:41:10 GMT`、`vary: Accept-Encoding`、`alt-svc: h3=":443"` |
| 构建特征 | Vite / Rolldown：`/assets/index-CqTAzvyg.js`（`type="module" crossorigin`）+ 13 条 `modulepreload` + 1 条 stylesheet；入口内含 `__vite__mapDeps` 依赖表 |

### 1.2 `index.html` 的三层「壳内逻辑」

| 层 | 内容 | 关键点 |
| --- | --- | --- |
| 内联 `<style>` | `@layer theme, base, components, utilities;`；`html/body` 白底（`html.dark` 为 `#0f0f11`）；`#boot-recovery` 恢复提示；`#root:empty::before` 启动信号（fixed 居中 112×2 px，扫光 `boot-signal-sweep 1500ms cubic-bezier(0.35,0.05,0.65,0.95) calc(-1*var(--boot-signal-clock,0ms)) infinite`，`prefers-reduced-motion` 降级 `boot-signal-breathe`） | 注释写明：启动信号是 FullScreenLoader `.loading-signal` 的**镜像**——同尺寸、同位置、同节奏、同一 `performance.now()` 时钟对齐相位，「React 接管时扫光原地继续」，改一处必须同时改 `globals.css` 的 `.loading-signal` |
| paint 前主题脚本 | 读 `localStorage["yingce:theme_store"]` 的 `state.theme === "dark"` → 切 `html.dark` 与 `colorScheme` | 首屏不闪白/不闪黑 |
| body 末尾内联启动脚本 | ① `--boot-signal-clock = performance.now()+"ms"`；② `updateMessage()`：离线→「网络连接中断，请检查连接。」/ 失败→「启动资源加载失败，请重试。」/ 慢→「加载较慢，仍在继续…」/ 默认「正在打开创作空间」；`retry.hidden = !offline && !failed`；③ `showFailure(status)`：`#root` 已有子节点则忽略；对 **404 / 410** 且 URL 无 `__chunk_recovery` 时，`fetch(location.href, {cache:'no-store', AbortSignal.timeout(5000)})` 取新 HTML，比对新入口 `<script type="module" src>`，**不同则 `location.replace(?__chunk_recovery=<Date.now()>)`**（只检查一次 `checkedVersion`）；④ `onScriptFailure` 捕获阶段 `error` 仅针对入口脚本，`HEAD` 探测（5 s 超时）确认状态码；⑤ 监听 `starai:startup-load-failure` 自定义事件；⑥ `setTimeout 20000` 置 `slow`；⑦ `MutationObserver(#root childList)` 一旦有子节点即清定时器/监听并 `notice.remove()`；⑧ `retry.onclick = reload()` | 纯原生 JS，不依赖入口 chunk；登录/离线/慢/脚本失败四类文案；**一次性**防循环重载 |

`<body>` 最小 DOM：

```html
<div id="root"></div>
<section id="boot-recovery" role="status" aria-live="polite">
  <p>正在打开创作空间</p>
  <button type="button" hidden>重新加载</button>
</section>
<script>/* 上述启动脚本 */</script>
```

### 1.3 head 资源清单与首屏 modulepreload 实测

13 个 JS（入口 + 12 条 modulepreload）+ 1 条 CSS；全部 `Cache-Control: public, max-age=31536000, immutable`，gzip，HTTP/2（实测 752 条资源 `nextHopProtocol = h2`）。铜线字节 = `curl -H 'Accept-Encoding: gzip'` 下载字节；解码 = 解压后文件字节：

| 资源 | 铜线 gzip (B) | 解码 (B) | 备注 |
| --- | ---: | ---: | --- |
| `index-CqTAzvyg.js`（入口） | 1,716 | 3,913 | 含 `__vite__mapDeps`；本身很小，但**静态 preload 闭包很大** |
| `rolldown-runtime-DAXXjFlN.js` | 705 | 1,269 | |
| `preload-helper-BKWx-Wb5.js` | 1,647 | 3,019 | |
| `vendor-react-Cfg7gLPS.js` | 161,049 | 519,119 | |
| `es-C8Bu8EOe.js` | 22,595 | 67,391 | |
| `i18n-BiV2MnXE.js` | **354,877** | **1,139,766** | **多语言全量单 chunk；占 modulepreload JS 铜线 61.4% / 解码 62.3%** |
| `workspace-routes-CcZyH_sL.js` | 936 | 1,580 | team scope 前缀 + `/workspace/*` 重写 |
| `user-scope-CQX1xqzc.js` | 959 | 1,851 | 账号作用域 / 切换中止 |
| `request--thlsDrG.js` | 19,290 | 50,846 | |
| `appearance-BWywwt9O.js` | 576 | 1,634 | |
| `canvas-theme-zdWrsM-C.js` | 1,023 | 3,020 | |
| `canvas-appearance-BqGLrdFj.js` | 2,319 | 6,040 | |
| `use-appearance-store-KJCHTd9U.js` | 10,395 | 31,247 | |
| `index-vwP0uNFC.css` | 2,826 | 6,465 | 仅外壳样式，路由/组件样式在动态 CSS |
| **JS 合计（13 条）** | **578,087** | **1,830,695** | 尚未含后续动态 chunk |

### 1.4 关键动态 chunk 实测体积（curl gzip 下载 + 解码核对）

| 动态 chunk | 铜线 gzip (B) | 解码 (B) | 说明 |
| --- | ---: | ---: | --- |
| `app-bootstrap-Do_jrnuz.js` | 339,396 | 1,054,113 | 应用壳/路由表/loader/初始化门/React Query/AntD 包装；**单文件 > 1 MB 解码** |
| `app-bootstrap-CkyGukdU.css` | 229,953 | 1,329,707 | 全局 + 组件 CSS 合集（含加载动画全部规则） |
| `vendor-antd~index~...-DCBdW44w.js` | 450,819 | 1,342,130 | 多路由共享 vendor-antd 大包 |
| `create-UP89QD6S.js` | 50,437 | 159,810 | 首页（创作） |
| `user-layout-vR10jaa-.js` | 30,512 | 97,084 | 工作区壳（侧边栏/顶栏/布局） |
| `assets-DBlup7P9.js` | 16,817 | 53,931 | `/assets` 路由入口 |
| `canvas-BJSXaa3u.js` | 10,375 | 30,210 | `/canvas` 路由入口 |
| `projects-Dya3gbgO.js` | 3,974 | 9,594 | `/projects` 路由入口 |
| `projects-uVv5cNQR.js` | 1,122 | 3,462 | `/projects` 依赖 |
| `drama-CW5RW9VQ.js` | 3,976 | 11,833 | `/projects` 依赖 |
| `welcome-application-DHJ0I6Be.js` | 16,084 | 45,666 | `/welcome` 独立应用 |
| `client-root-init-BxuK9ELR.js` | 1,560 | 2,969 | 后续懒加载的根初始化 |

仅从 Resource Timing `decodedBodySize` 抽样（未 curl 测铜线）的大件：`vendor-antd~application~user-layout...` 129,558 B、`vendor-icons~index...` 113,235 B、`chunk-BO2N2NFS` 299,529 B、`model-logo` 218,932 B、`canvas-cloud-agent-panel` 331,962 B、`user-layout` CSS 102,897 B、`drama` CSS 162,184 B。

> 现场首页冷启动单次采样：Chromium 默认 Resource Timing 缓冲 250 条**被打满**；去重后仍是 **131 个 JS/CSS chunk**，`decodedBodySize` 合计约 **7.39 MB**（其中包含首页依赖闭包里的 `canvas-cloud-agent-panel`、`model-logo`、markdown 链等）。由于缓冲上限，实际条目可能更多；该数值仅说明首屏字节结构「重」，不作预算基线。

---

## 2. 首屏时序与骨架（现场 Performance 取证）

> 时间均为页面内 `performance.now()`（相对文档导航起点，单位 ms），是**单次采样的现场值**；不同页面落点的绝对值受 TTFB 波动影响，看相对顺序与门控归属。

### 2.1 冷启动落点 `/`（已登录）

Navigation：`respStart 1273 → domInteractive 1306 → domContentLoaded 1334 → load 1334`；现场状态与 API 时间线（摘关键项）：

| t (ms) | 现场状态（DOM/文案） | 同时进行的请求 |
| --- | --- | --- |
| 1329 | `#boot-recovery`「正在打开创作空间」仍在（`#root` 空） | `/api/public/appearance` 开始（1329→1850，521 ms，2,454 B wire / 5,100 B dec）；`app-bootstrap.js` 1,054,113 dec + `app-bootstrap.css` 1,329,707 dec 等脚本执行 |
| 1578 | 全屏 loader `[data-full-screen-loader]`：「正在恢复工作区」/「同步账号、模型和项目数据」，`aria-label="正在恢复工作区，同步账号、模型和项目数据"` | `/api/auth/session` 开始（1581→1922，341 ms，1,059 B wire / 1,506 B dec） |
| 1857 | `document.title` 变「影策 · 体验站」 | appearance 已返回（1850），loader 品牌 mark 可解析 |
| 1938 | 全屏 loader 切为「正在准备创作环境」/「连接本地能力与模型配置」（DOM 中出现 `.full-screen-loader-mark` + `.loader-brand-glyph`） | `/api/model-catalog`（1931→2951，1,020 ms，10,665 B wire / 113,616 B dec）；`user-layout` 相关 CSS/JS |
| 2282 | 全屏 loader 消失；`aside.app-workspace-sidebar` 出现（10 个 `a[data-nav-id]`）；路由 loader `H:正在打开页面`（未显示态） | `create-UP89QD6S.js`、`chunk-BO2N2NFS`、`canvas-cloud-agent-panel` 等依赖已执行（2175–2203） |
| 2429 | 路由 loader 可见：`V:正在打开页面` | |
| 2664 | 路由 loader 消失（main 仍为空） | |
| 2787 | `<main>` 首次出现内容：使用**本地历史**渲染会话列表；状态 `历史待同步` | 页面数据扇出 13 个 `/api/*`（2254–2277 起，详见 §5.1）；`/api/creation-conversations` 2790→4538 |
| 2867 | 状态追加 `正在唤醒… 正在加载助手形象` | `/doll/mascot-idle.mp4`（374,660 B dec）稍后 4558 才加载 |
| 4556 | 状态变 `历史已同步` | `/api/creation-conversations` 4538 完成 |

### 2.2 冷启动落点 `/assets`（已登录账号直接整页打开）

Navigation：`respStart 367 → domInteractive 1004 → dcl 1048`。

| t (ms) | 现场状态 | 请求/事件 |
| --- | --- | --- |
| 1043 | `#boot-recovery`「正在打开创作空间」 | `/api/public/appearance` 1043→1467（424 ms） |
| 1395 | 全屏 loader「正在恢复工作区 / 同步账号、模型和项目数据」 | `/api/auth/session` 1399→1766（367 ms） |
| 1778 | 全屏 loader 切「正在准备创作环境 / 连接本地能力与模型配置」 | `/api/model-catalog` 1774→3820（2,046 ms，10,658 B wire / 113,616 B dec）；`assets-DBlup7P9.js` fetch 1797→1799，子 chunk fetch 1929–1989，script 执行 1995–2010 |
| 2247 | 全屏 loader 消失；侧边栏出现；`<main>` 立即显示「素材库 **0** 个素材 / 账号容量 **正在统计已用容量…** / 全部 **0**…」——**先渲染零值与统计中状态** | 页面数据请求 2164–2221 批量发出（banner/teams/announcements/asset-folders/assets…） |
| 2475 | 状态 `正在唤醒… 正在加载助手形象` | |
| 3858 | 容量文字更新为「3.3 GB / 20 GB 16.6%」（`/api/resources/storage-usage` 2170→3820） | |
| 3988 | 「素材库 **2063** 个素材」（`/api/assets?page=1&pageSize=40&status=active` 2219→3821，1,602 ms，4,853 B wire / 22,180 B dec） | 缩略图 `/api/resources/<hash>/file` 从 3879 起加载 |

### 2.3 冷启动落点 `/projects`（已登录账号整页 reload）

Navigation：`respStart 424 → domInteractive 449 → dcl/load 490`；**FCP 500 ms**（paint 条目 first-paint / first-contentful-paint 均 500）。

| t (ms) | 现场状态 | 请求/事件 |
| --- | --- | --- |
| 486 | `#boot-recovery`「正在打开创作空间」（t=516 状态） | `/api/public/appearance` 486→879（393 ms） |
| 709 | 全屏 loader「正在恢复工作区 / 同步账号、模型和项目数据」 | `/api/auth/session` 711→1062（351 ms） |
| 1073 | 全屏 loader「正在准备创作环境 / 连接本地能力与模型配置」 | `/api/model-catalog` 1069→1689（620 ms，10,666 B wire / 113,617 B dec） |
| 1465 | 全屏 loader 消失；侧边栏出现；title「短剧制作 - 影策 · 体验站」；`<main>` = 「正在读取作品」；status 仅剩「正在唤醒… 正在加载助手形象」 | 页面数据扇出 1435–1462 发出（banner / teams-credit / canvas-projects / wallet / storage-usage / announcements / dramas / features / agent-profile / team-invitations / plugins-status）——集中在 2708–2709 同时返回；`/api/dramas?page=1&pageSize=24` 1457→2709（1,252 ms，3,244 B wire / 15,937 B dec） |
| 2786 | `<main>` 内容出现「短剧 34 部 …」；2879 状态清空 | `/api/resources/access` 2854→3204（780 B wire / 1,148 B dec） |

### 2.4 首屏顺序与「谁阻塞了谁」

```text
HTML(#boot-recovery 静态壳, 0 依赖)                              ← 首帧即出现
  └─ 入口 + modulepreload 大件下载/求值
      ├─ /api/public/appearance（最早发出，并行；决定品牌 logo mark 何时出现）
      └─ app-bootstrap 动态 import → React 挂载 → Qre 启动门
            └─ 全屏 loader「正在恢复工作区 / 同步账号、模型和项目数据」
                  等待 /api/auth/session（341–480 ms）→ lazy applyUserSession（清查询缓存、恢复会话、置 hydrated）
            └─ 全屏 loader「正在准备创作环境 / 连接本地能力与模型配置」（仅已登录；用户壳 Suspense fallback）
                  等待 user-layout / 工作区壳 chunk → 侧边栏 + 顶栏出现
            └─ 布局内右侧路由内容
                  路由 chunk 懒加载（Suspense fallback = 140ms 后才显示的「正在打开页面」，或非 uniform 地保留旧页）
                  → 页面级 loading（正在恢复画布 / 正在读取作品 / 正在统计已用容量…）
                  → 页面数据 API 返回 → 内容填充
```

- **被接口阻塞的只有一处**：`/api/auth/session` 闸门（测到 351 ms / 367 ms / 341 ms，另一次首屏 480 ms）——全屏 loader「正在恢复工作区」完整覆盖这段时间，不渲染侧栏也不渲染页面。
- `/api/public/appearance` 与入口并行（486→879 / 1043→1467 / 1329→1850），**不阻塞**启动门；它只决定 loader 的品牌 mark 何时出现（`appearance.resolved`）。
- `/api/model-catalog` 是首屏最大 JSON（约 113.6 KB 解码，耗时 0.6–2.0 s），但**不阻塞壳**：壳在它还飞着时已挂载（home 2282 vs 2951；assets 2247 vs 3820；projects 1465 vs 1689 之后才返回）。
- 路由数据接口（`/api/assets`、`/api/dramas`、`/api/canvas-projects` 等）**只阻塞页面内容**，不阻塞侧边栏；首页还示范了「先用本地历史渲染，再用 `历史待同步 → 历史已同步` 标记同步态」。
- 现场有一次集中现象：6–13 个并行 XHR 几乎同一毫秒返回（如 home 的 2254–2277 起、2950–2951 结束；projects 的 1436–1462 起、2708–2709 结束）。这是单次采样观察（HTTP/2 h2 多路复用或服务端完成时序未知），不作机制结论。

---

## 3. 侧边栏常驻 + 右侧工作区延后加载

### 3.1 壳结构与「为何侧边栏不重载」

`user-layout` chunk 的布局组件（源码压缩名 `Ls`）渲染大致为：

```text
div.app-user-workspace
└─ div#root>.ant-app
   └─ div.app-workspace-shell
      └─ div.app-workspace-main-row
         ├─ aside.app-workspace-sidebar（品牌行 / 导航组 / 对话列表 / 账户区）
         └─ div.app-workspace-stage（header / 公告条 / 「当前位置」面包屑）
            └─ div.workspace-route-content（relative z-10 flex-1 overflow-hidden）
               └─ {children}  ← 路由出口，只换这里
```

- 路由出口的 children 由布局路由持有；切换页面时布局组件不卸载，因此 `<aside>`、`<header>` 与工作区壳状态保留。**现场验证**：给 `aside.app-workspace-sidebar` 打引用后连续 SPA 切换 `/assets → /canvas → /assets → /projects`，每次都满足 `asideSame === true` 且 `asideIsFirst === true`（同一 DOM 节点）。
- 侧边栏**出现时机**：在全屏 loader 消失的同时出现（home 2282、assets 2247、projects 1465）——即启动门 + 用户壳 chunk 就绪之后，而不是首帧就有。
- 侧边栏内容随登录态变化：游客态只有「创作 / 资产 / 自由画布 / 短剧制作 + 资源与工具（插件 / 创作历史 / 登录）」；登录后换成「个人空间切换 + 创作 / 资产 / 自由画布 / 公司与团队 / 短剧制作 / 电商 Agent + 资源与工具（图片生成 / 视频生成 / 技能 / 创作历史）+ 对话 / 画布列表」，属于同一布局组件按 store 数据重渲染（登录为 SPA 内状态切换，未整页刷新，见 §4.5）。

### 3.2 SPA 导航瀑布（右侧工作区）

**A. `/assets`（首次访问，从首页点击）**

- 点击后 **113 ms** 出现 `[data-workspace-route-loader]`（`H:` 未显示态），**251 ms** 变为 `V:` 可见态，`role=status` 文案「正在打开页面」；
- 点击后约 **3.75 s** `<main>` 首次出现「素材库 0 个素材…」（先零值/统计中），约 **5.86 s** 更新为「素材库 2063 个素材」；
- **再次访问 `/assets`**（30 s 内）：77 ms URL/页面路径切换，234 ms `<main>` 已是完整内容；Resource Timing 新增条目 **0**（React Query 内存缓存命中，无新请求）。这次首访的 chunk/接口明细因 Resource Timing 250 条上限丢失，用 §2.2 的 `/assets` 整页冷启动复测补齐。

**B. `/canvas`（从 `/assets` 点击）**

| 相对点击时间 | 事件 |
| ---: | --- |
| 25 ms | `location.pathname` 已是 `/canvas`，旧页面内容仍在（`<main>` 仍是素材库文案），未出现 `.workspace-route-loader` |
| 78→473 ms | 路由入口 `canvas-BJSXaa3u.js` fetch 完成（**10,675 B wire / 30,210 B dec**）；并行依赖 `projects-uVv5cNQR.js`（1,422/3,462）、`canvas-task-state`（1,294/2,203）、`project-asset-sync`（8,143/23,444，124→825）等 |
| 475→1344 ms | 二级依赖：`generation-task`（6,245/15,361）、`workflows`（1,175/1,262）、`audio-generation`（4,023/14,817）、`generation-task-materializer`（1,741/3,403）等 fetch 完成 |
| 1341–1344 ms | 上述脚本 execute |
| ~1.40 s | `<main>` 显示「自由画布 0 个 … **正在恢复画布 / 读取本地缓存与账号同步状态**」 |
| 1405→3265 ms | `/api/canvas-projects?page=1&pageSize=40&projectId=all&sort=updated`（1,860 ms，6,421 B wire / 22,159 B dec） |
| 1405→3266 ms | `/api/projects`（1,861 ms，22,865 B wire / 196,520 B dec） |
| 3416→4032 ms | `POST /api/resources/access`（3,296 B wire / 14,659 B dec） |
| ~3.39 s | `<main>` 更新为「自由画布 1531 个 …」；3405 ms 起大量缩略图 / 视频从对象存储加载 |

**C. `/projects`（从 `/assets` 点击）**

| 相对点击时间 | 事件 |
| ---: | --- |
| 138→451 ms | `projects-Dya3gbgO.js`（4,274 B wire / 9,594 B dec）、`projects-uVv5cNQR` 等 fetch |
| 183 ms / 311 ms | 路由 loader `H:正在打开页面` → `V:正在打开页面`（`role=status`） |
| 211–534→1312/1731 ms | `drama-format`、`drama-CW5RW9VQ`（4,276/11,833）、`drama-shared`（4,652/9,121）、`drama-D2WhdBmy.css`（**26,003 B wire / 162,184 B dec**）等依赖 fetch（最长到 1731 ms） |
| 185→1312 ms | `/api/features`（623 B wire / 597 B dec） |
| 1734–1738 ms | 脚本 execute + 路由 loader 消失；`<main>` =「正在读取作品」 |
| 1757→2168 ms | `/api/dramas?page=1&pageSize=24`（411 ms，3,244 B wire / 15,937 B dec） |
| 2215–2263 ms | `<main>` 内容出现「短剧 34 部 …」 |

**D. 其他路由观察（记差异，不推论）**

- `/tasks`：点击后没有观测到可见的路由 loader，约 1.2–1.7 s 内直接呈现「创作历史 30 个任务…」。
- `/ecommerce`：点击后 25 ms 内 URL 变为 `/ecommerce`，但 2.5 s 内 `.workspace-route-loader` 从未出现、旧页面文案一直可见；约 4 s 后新页面内容出现。**原因未定论**（可能该路由未套 `r7` 路由 fallback 包装，或该 chunk 首次拉取较慢）。
- 路由级 fallback 并非对所有路由一致：`/assets`、`/projects` 明确看到「正在打开页面」；`/canvas`、`/ecommerce` 未看到（旧页保留或内页自带的「正在恢复画布」承接）。

### 3.3 结论：chunk 懒加载 + 数据层延后是两段

- 路由 → chunk 映射（`app-bootstrap` 内 `uw` 表，按路径动态 `import()`）：`assets → assets-DBlup7P9.js`、`canvas → canvas-BJSXaa3u.js`、`projects → projects-Dya3gbgO.js` 等，每个入口带 `__vite__mapDeps` 依赖表（所以单路由会连拉 6–15 个依赖 chunk / CSS）。
- 路由 chunk 执行后才发数据请求：`/projects` 脚本 1734–1737 → `/api/dramas` 1757–2168；`/canvas` 脚本 1341–1344 → 页面「正在恢复画布」1403 → `/api/canvas-projects` 1405–3265。
- 数据层有内存缓存：React Query `QueryClient` 默认 `staleTime: 30000`、`retry: false`、`refetchOnWindowFocus: false`；30 s 内重访 `/assets` 0 请求、234 ms 直接出内容。
- Resource Timing 中同一 chunk 常同时出现 `fetch` 与 `script` 两条条目（Vite preload helper 先 fetch 预热、再插脚本执行；第二次命中内存缓存，不是重复下载）。

---

## 4. 加载动画 / 状态模块（重点）

### 4.1 四层加载 UI 与挂载位置

| 层 | 选择器 / 属性 | 定位与覆盖 | 何时出现 |
| --- | --- | --- | --- |
| L0 静态启动信号 | `#root:empty::before` + `#boot-recovery[role=status][aria-live=polite]` | fixed 居中 112×2 px 扫光条；文案 `fixed; top: calc(50% + 32px)`；`#root` 一有子节点 `#boot-recovery` 即被移除 | HTML 首帧 → React 挂载 |
| L1 全屏加载器 | `[data-full-screen-loader]` `.full-screen-loader[role=status][aria-live=polite]`，位于 `#root > .ant-app` 内 | `position: fixed; inset: 0; z-index: var(--loader-z); background: var(--workspace-page)`；grid 3 行 `1fr auto 1fr`（mark / signal / copy） | 启动门（恢复工作区）、已登录用户壳 Suspense（准备创作环境）、顶层路由 Suspense（打开创作空间/准备当前页面）；`/canvas/*` 顶层 Suspense 改用 `H5` 画布骨架占位 |
| L2 路由级加载器 | `[data-workspace-route-loader]` `section.workspace-route-loader`（`is-visible` 才淡入）；Suspense fallback `zre` | `position: absolute; inset: 0`，挂在右侧 `.workspace-route-content` 内容区内，**不遮侧栏**；`opacity: 0` → `is-visible` 才有 `opacity:1`，`transition: opacity var(--motion-instant) ease-out`；**挂载后 `setTimeout 140ms` 才显示** | 路由懒加载 chunk 未就绪时（`r7` 包装的 Suspense） |
| L3 页面级 / 分区级 | `workspace-loading-state` 组件（`aria-busy=true`、`aria-live=polite`、spinner + skeleton rows）；各域自己的 `Be/Te` 空态错误态；`agent-page-activity` 细条 | 位于 `<main>` 内容区内部；不遮侧栏 | 数据请求期间（「正在恢复画布」「正在读取作品」「正在统计已用容量…」「正在准备灵感大厅…」「正在读取积分…」等） |

### 4.2 DOM 结构（现场 outerHTML，节选）

**L1 全屏加载器 · 态 A（恢复工作区，品牌 mark 尚未解析）**：

```html
<div data-full-screen-loader="true" role="status" aria-live="polite"
     aria-label="正在恢复工作区，同步账号、模型和项目数据"
     class="full-screen-loader"
     style="--loader-clock: 594.9000000059605ms; --loader-elapsed: 0ms;">
  <span class="loading-signal" aria-hidden="true"><i></i></span>
  <div class="full-screen-loader-copy">
    <strong>正在恢复工作区</strong>
    <span>同步账号、模型和项目数据</span>
  </div>
</div>
```

**L1 全屏加载器 · 态 B（准备创作环境，appearance 已解析，出现品牌 mark）**：

```html
<div data-full-screen-loader="true" role="status" aria-live="polite"
     aria-label="正在准备创作环境，连接本地能力与模型配置"
     class="full-screen-loader"
     style="--loader-clock: 1089.7000000029802ms; --loader-elapsed: 494.79999999701977ms;">
  <span class="brand-logo-frame full-screen-loader-mark is-builtin" data-logo-frame-enabled="false"
        style="background: transparent; border-color: transparent; border-radius: 0px; box-shadow: none; color: inherit;">
    <span class="loader-brand-glyph" aria-hidden="true"></span>
  </span>
  <span class="loading-signal" aria-hidden="true"><i></i></span>
  <div class="full-screen-loader-copy">
    <strong>正在准备创作环境</strong>
    <span>连接本地能力与模型配置</span>
  </div>
</div>
```

- 源码：`_C`（FullScreenLoader）的 mark 是条件渲染：`appearance.resolved` 为真才渲染 `pC`（`brand-logo-frame full-screen-loader-mark`），未配置品牌 logo 时加 `is-builtin` 并以内联 `<span class="loader-brand-glyph">` 作为 fallback；`aria-label = t('account.ui.loader.aria', {label, detail})`（模板「{{label}}，{{detail}}」）。
- `loader-brand-glyph` 用 CSS `mask: url("/logo.svg") 50% center / contain no-repeat` + `background: currentColor`（SVG 只做遮罩，不是动画文件）。

**L2 路由级加载器（由压缩源码还原；现场已观测到其 `is-visible` 态与 `role=status` 文案「正在打开页面」）**：

```html
<section data-workspace-route-loader="true" class="workspace-route-loader is-visible"
         role="status" aria-live="polite" aria-label="正在打开页面">
  <div class="workspace-route-loader-content">
    <span class="workspace-route-loader-mark">
      <span class="brand-logo-frame workspace-route-loader-logo">
        <span class="loader-brand-glyph" aria-hidden="true"></span>
      </span>
    </span>
    <span class="loading-signal" aria-hidden="true"><i></i></span>
    <span>正在打开页面</span>
  </div>
</section>
```

### 4.3 文案与状态机（逐状态：文案 / 触发 / 来源 / 现场）

| 状态 | 主文案 | 副文案 / 细节 | 触发与等待对象（源码） | 现场观测 |
| --- | --- | --- | --- | --- |
| S0 静态壳 | 正在打开创作空间 | 离线/失败/慢时替换成「网络连接中断，请检查连接。」「启动资源加载失败，请重试。」「加载较慢，仍在继续…」 | `index.html` 内联脚本 + `#boot-recovery`；等待 `#root` 出现子节点 | 每次整页加载都出现（516 / 1060 / 1354 ms 附近），`#root` 挂载后移除 |
| S1 恢复工作区 | **正在恢复工作区**（`account.ui.loader.label`） | **同步账号、模型和项目数据**（`account.ui.loader.detail`）；aria 模板 `{{label}}，{{detail}}` | `Qre` 启动门：`!hydrated` 时返回 `<_C/>`。流程：`setHydrated(false)` → `QC.clear()`（React Query 清缓存）→ `/api/auth/session`（`nC`，5 s 内存缓存 + inflight 去重）→ lazy `applyUserSession` → 置 `hydrated`；埋点 `startup.auth_session_started / auth_session_ready / workspace_ready` | home 1578→1938、assets 1395→1778、projects 709→1073；**精确覆盖 `/api/auth/session`**（1581→1922 / 1399→1766 / 711→1062） |
| S2 准备创作环境 | **正在准备创作环境**（`shell.preparing`） | **连接本地能力与模型配置**（`shell.preparingDetail`） | `Vw`：`!!user` 时用 Suspense 包住已登录外壳，fallback `<_C label=shell.preparing detail=shell.preparingDetail>`，等待工作区壳 chunk（`user-layout` 等） | home 1938→2282、assets 1778→2247、projects 1073→1465；消失瞬间侧边栏出现 |
| S3 打开创作空间 | 正在打开创作空间 | 准备当前页面 | 顶层路由 Suspense（`i7` / `fle`），`/canvas/*` 改用 `H5` 画布骨架；游客打开 `/login` 时观察到 `status "正在打开创作空间，准备当前页面"`，随后跳回 `/` 弹登录框 | 游客 `/login` 转场观测到；`H5` 未现场截图 |
| S4 正在打开页面 | **正在打开页面**（`account.ui.loader.route`） | （无副文案） | 布局内路由 Suspense fallback `zre`；`140 ms` 后才挂 `is-visible`；覆盖右侧内容区 | `/assets` 首访 H 113 → V 251 ms；`/projects` H 183 → V 311 → 1755 ms 消失；`/canvas` 与 `/ecommerce` 未观测到 |
| S5 页面/分区状态 | 例：**正在恢复画布** / 副「读取本地缓存与账号同步状态」（canvas 域 `Be` 组件）；**正在读取作品**；**正在统计已用容量…**（`storage.counting`「正在统计容量」）；**正在准备灵感大厅…**（`hallLoading`）；**正在读取积分…**；**正在唤醒… 正在加载助手形象**；**历史待同步 / 历史已同步**（`historySync.pending/synced`） | — | 各域页面内组件 + React Query `isPending / isFetching / isPlaceholderData` 等 | assets：2247 零值→3858 容量→3988 素材；projects：1465「正在读取作品」→2786 列表；canvas：1403「正在恢复画布」→3386 列表；home：2787「历史待同步」→4556「历史已同步」 |
| S6 Agent 页面活动条 | `agent-page-activity`：`navigation`→「正在打开页面」/ `reading`→「正在读取页面」/ `control`→「正在处理页面」；`role=status` | 四边描边动效；running 时 420/900 ms 延迟逻辑 | `pageActivity` store（由 Agent/导航驱动） | 现场 status 中多次出现「正在打开页面」（与路由 loader 文案同源不同模块） |

> **文案核对结论**：用户口述的「正在同步账号数据」「正在加载工作区」**在本站 i18n bundle 与已抓取的 chunk 中均未检索到原句**；对应的真实文案是上表 S1（label「正在恢复工作区」/ detail「同步账号、模型和项目数据」）与 S2（label「正在准备创作环境」/ detail「连接本地能力与模型配置」）。「正在打开创作空间」只存在于 `index.html` 内联脚本与 `app-bootstrap` 里顶层 Suspense 的字面量中（i18n bundle 没有）。「正在恢复画布 / 读取本地缓存与账号同步状态」「正在打开页面」是页面/路由级独立文案。

### 4.4 动画实现（纯 CSS，无 Lottie / Canvas / JS 帧循环）

CSSOM 提取到的关键规则与关键帧：

| 规则 / 关键帧 | 内容（实测 CSSOM） |
| --- | --- |
| `.full-screen-loader` | `position: fixed; inset: 0; z-index: var(--loader-z); background: var(--workspace-page); display: grid; grid-template-rows: minmax(0,1fr) auto minmax(0,1fr); justify-items: center; overflow: hidden; padding-inline: var(--space-6)` |
| `.full-screen-loader-mark` | `width/height: 56px; border: 1px solid var(--border); border-radius: var(--r-2xl); background: var(--card); display: grid; place-items: center; animation: full-screen-loader-mark-enter .56s var(--motion-ease-out) calc(40ms - var(--loader-elapsed,0s)) both` |
| `.full-screen-loader-copy` | flex 列、强 `strong`（`--fs-body/500/20px`）+ `span`（`--fs-caption/18px`）；`animation: full-screen-loader-copy-enter .56s var(--motion-ease-out) calc(.12s - var(--loader-elapsed,0s)) both` |
| `.loading-signal` | `width:112px; height:2px; position:relative; overflow:hidden; background: color-mix(in srgb, var(--foreground) 10%, transparent)`；`.loading-signal i` = 40% 宽渐变条 `position:absolute; inset:0 auto 0 0; transform: translate(-100%); animation: loading-signal-sweep 1.5s cubic-bezier(.35,.05,.65,.95) calc(-1 * var(--loader-clock,0s)) infinite` |
| `.workspace-route-loader` | `position:absolute; inset:0; display:grid; place-items:center; min-height:100%; background: var(--workspace-page); opacity:0; transition: opacity var(--motion-instant) ease-out`；`.is-visible { opacity:1 }`；`.workspace-route-loader-content .loading-signal { width:64px }`；mark 36×36、logo glyph 16×16 |
| `@keyframes boot-signal-sweep` | `0% { background-position: -66.667% 0 } 100% { background-position: 166.667% 0 }`（`#root:empty::before`：112×2 px，fixed 居中，`animation: 1500ms cubic-bezier(.35,.05,.65,.95) calc(-1*var(--boot-signal-clock,0ms)) infinite`） |
| `@keyframes loading-signal-sweep` | `0% { transform: translate(-100%) } 100% { transform: translate(250%) }` |
| `@keyframes full-screen-loader-mark-enter` | `0% { opacity:0; transform: scale(.94) } 100% { opacity:1; transform:none }` |
| `@keyframes full-screen-loader-copy-enter` | `0% { opacity:0; transform: translateY(4px) } 100% { opacity:1; transform:none }` |
| 降级 | `@media (prefers-reduced-motion: reduce)`：boot 信号 → `boot-signal-breathe`（opacity .35↔1，ease-in-out）；loader → `full-screen-loader-fade` / `loading-signal-breathe`（`i` 停动画、`translate(75%)`） |
| 品牌皮肤覆写 | `:root[data-skin="longying-ink"]`：`.loading-signal i` 改「墨点晕开」`ink-loading-bloom 2.2s`（radial-gradient + scale(.18→1.5) + blur）；`:root[data-skin="yunhe-xianguan"]`：改两团云 + 日冠（`yx-cloud-left/right`、`yx-crown-glow`，`.loading-signal` 变 34px 无底） |

- **没有**Lottie / Canvas / requestAnimationFrame 逐帧；全部 CSS `transform / opacity / background-position` 合成层动画 + 一个 SVG `mask`。
- 尺寸体系：全屏 signal 112×2（与 HTML 壳 `#root:empty::before` 完全同尺寸同位置），路由级 signal 64×2；mark 56px / 路由 mark 36px。

### 4.5 时钟与复用机制（最值得借鉴的一处）

`app-bootstrap` 内 `Rre()`（loader 时钟 hook）与全局变量：

```js
// 压缩名还原（行为等价）
const SESSION_GAP_MS = 400;        // xC
let sessionStart = 0;              // SC
let lastUnmountAt = -Infinity;     // CC
let activeCount = 0;               // wC
function useLoaderClock() {
  const [style] = useState(() => {
    const now = performance.now();
    if (activeCount === 0 && now - lastUnmountAt > SESSION_GAP_MS) sessionStart = now;
    return { '--loader-clock': `${now}ms`, '--loader-elapsed': `${now - sessionStart}ms` };
  });
  useEffect(() => { activeCount += 1; return () => { activeCount -= 1; lastUnmountAt = performance.now(); }; }, []);
  return style;
}
```

- **相位延续**：`--loader-clock = performance.now()` 与 HTML 壳内联脚本写入的 `--boot-signal-clock = performance.now()` 使用同一时钟；两个 CSS 动画的负延迟都是 `-1 × clock`，因此同周期（1500 ms）同缓动，React 接管后扫光在同一相位，不重启。
- **跨状态不重播入场动画**：`--loader-elapsed` 是「距本会话起点的毫秒数」；`full-screen-loader-mark-enter` / `copy-enter` 的延迟写成 `calc(40ms − elapsed)` / `calc(0.12s − elapsed)` 且 `fill-mode: both`。当 loader 在 400 ms 窗口内从一个状态换到另一个状态（重新 mount 不同组件），`elapsed` 继续累加，入场动画已在过去完成 → 不重播，第一眼就是稳定态。
- **现场数据实证**：态 A `--loader-clock: 594.9ms; --loader-elapsed: 0ms` → 495 ms 后态 B `--loader-clock: 1089.7ms; --loader-elapsed: 494.8ms`（同一会话连续）。
- **登录后复用（实测）**：登录弹窗提交后在同一 SPA 文档内（注入的日志未中断、URL 未变、无整页刷新）：`t=34905ms` 出现「正在恢复工作区 / 同步账号、模型和项目数据」→ `t=34921ms`（16 ms 后）切「正在准备创作环境 / 连接本地能力与模型配置」→ `t=35358ms` loader 清空 → 侧栏导航由游客项切换为登录项，随后逐区状态（`历史待同步`、`正在读取积分…`、`正在准备灵感`…）。两次全屏状态落在 400 ms 会话窗口内 → 同一动画会话，入场动画不重播。
- **切页复用**：布局 `<aside>` 不卸载；每次路由 Suspense 挂 `zre` 路由 loader（独立组件，140 ms 延迟后才显示）；全屏 loader 由不同 Suspense fallback 挂载/卸载，靠 400 ms 会话窗口在快速切换时保持连续。

### 4.6 全局状态管理与超时 / 错误态

| 关注点 | 现场/源码事实 |
| --- | --- |
| 应用状态 | zustand 风格 store：`hydrated`、`user`、`runtimeLimits`、`features`（`welcomeEnabled` / `shortDramaEnabled` / `taskCenterEnabled` / `creditsEnabled` / `teamsEnabled` / `plugins…` 等）；外观 store：`appearance.resolved`、`appearance.logoConfigured`、`brandName` 等；`pageActivity` store（Agent 页面活动） |
| 会话恢复缓存 | `nC()` = `GET /auth/session`（`session: 'public'`），内存缓存 5 s（`expiresAt = now + 5e3`）+ inflight Promise 去重 + 代际计数 `oC`；登录/注册/重置密码成功后 `tC()` 使代际 +1 并清缓存与 inflight；若请求返回时代际已变则抛 `AbortError` |
| React Query | `new QueryClient({ defaultOptions: { queries: { staleTime: 30000, retry: false, refetchOnWindowFocus: false } } })`；每次启动门重跑先 `QC.clear()` |
| 账号作用域 | `user-scope` 模块：`localStorage['yingce:active-user-scope']`（默认 `guest`）、`version` 计数、`AbortController`；监听 `storage` / `focus` / `pageshow` 检测账号切换 → `abort()` 并递增 version；`getScope()` 在切换/恢复中且非 force 时抛 `AbortError('账号已切换，请等待当前账号恢复后重试')`；导出 `isBusy / runWithoutSwitchGuard / setActiveUser / getScope / isSwitching / key builder / assert / storage facade` |
| 启动门超时/错误 | 无显式超时；`AbortError` 忽略；失败时 `error = e instanceof ApiError ? e : 'workspace'`，渲染错误态：标题 `session` →「登录状态恢复失败」，否则「工作区初始化失败」；描述「工作区已暂停，请重试。」；按钮重试 → `retry 计数 +1`（重跑并中止旧 generation） |
| 错误边界 | `rw`（class ErrorBoundary）捕获 `ApiError`（其它错误 rethrow）→ `ew`：标题离线「网络连接中断」否则「页面资源加载失败」；描述：404/410 →「页面文件已找不到。可以重试，或保存手头的内容后重新加载页面。」；离线 →「连接恢复后，请重试。」；其余 → `error.message`；动作「重试」/（404/410 或不可重试时）「重新加载页面」 |
| 路由错误页 | `dle`：「页面运行异常」/「当前页面没有正常加载」+ 错误文案 + 「重新加载」/「返回主页」 |
| 页面级错误 | `qC`：`account.layout.state.errorTitle`「暂时无法加载」+「请检查网络连接后重试，当前内容不会被覆盖。」+「重新加载」；`canvas` 列表失败 `Te`：「画布列表读取失败」+ `error.message` /「请检查网络后重试。」+「重试」；当有旧缓存且刷新失败时底部 `role=status` 显示「正在显示上次缓存的画布列表」 |
| 静态壳超时 | 20 s 置 `slow` →「加载较慢，仍在继续…」；离线/在线事件驱动文案；入口脚本 error（capture）→ HEAD 探测；`starai:startup-load-failure` 自定义事件；`#boot-recovery button` 仅 offline/failed 时显示；失败后做一次性版本比对（见 §1.2）→ 入口 `src` 变了就带 `?__chunk_recovery=<ts>` `location.replace` 重载；已有 `__chunk_recovery` 参数时不再重试 |
| 启动诊断缓冲 | `mw(e)` 把诊断事件压入内存环形缓冲 `Cw`（上限 500 条）：字段 `id, timestamp, level, category, code, message, route, durationMs, httpStatus, requestId, traceId, taskId, projectId, canvasId, nodes_before, nodes_after, stack`；启动相关 code：`startup.auth_session_started`（「开始恢复认证会话」）、`startup.auth_session_ready`（「认证会话已恢复」/「匿名会话已确认」）、`startup.workspace_ready`（「登录工作区已解除启动阻塞」）、`startup.anonymous_ready`（「匿名页面已解除启动阻塞」）、`startup.auth_session_failed`、`startup.workspace_init_failed`；请求失败记 `category:'request'` + `HTTP_<status>`/`NETWORK_ERROR`；应用版本字段 `v1.9.2`。**未观察到这些诊断事件被外发上传**（属于本机诊断缓冲） |
| 第三方 RUM | Cloudflare Web Analytics：`https://static.cloudflareinsights.com/beacon.min.js/...`（入口解析后 ~419 ms 加载）+ `/cdn-cgi/rum?` 上报；另有 `/api/traffic/events`（站内埋点 POST） |

---

## 5. 数据与路由策略

### 5.1 账号数据 vs 工作区资源的分区

**模块层分工**：

- `user-scope`（入口 preload 的 1.8 KB 小模块）：维护「当前账号 / 团队作用域」与切换守卫（见 §4.6）；所有账号相关 localStorage key 经 `${key}:user:${scope}` 生成；账号切换时中止旧作用域请求。
- `workspace-routes`（1.6 KB）：解析 `/teams/<id>` 前缀（`teams` 路由外则 team id 为 `undefined`）；把 `/canvas-projects | creation-conversations | user-data | assets | asset-folders | resources | tasks` 前缀重写为 `/workspace/<原路径>`；白名单路径保持原样：`/teams | team-invitations | auth | site-traffic | diagnostics`，GET `/features | (public/)appearance | model-catalog | channels/system | announcements | settings/prompt-templates | plugins(/catalog|/status)? | workbench/tools`，POST `/model-catalog | models/<id>/quote`；团队不存在时报「此功能尚未在当前团队空间开放」。
- 两段式启动：`/api/public/appearance`（公开外观）与 `/api/auth/session`（会话）在启动门之前/之内；工作区数据在 `applyUserSession` 之后、壳挂载时并行扇出。

**冷启动首屏（/home）API 扇出（同一批 2254–2277 ms 起，多数 2950–2951 ms 同回）**：

| 分区 | 接口（实测路径） | 体量（wire / dec） | 何时起 |
| --- | --- | --- | --- |
| 公共 | `/api/public/appearance` | 2,454 / 5,100 | 1329（最早，与入口并行） |
| 会话 | `/api/auth/session` | 1,059 / 1,506（341 ms） | 1581（启动门内） |
| 模型 | `/api/model-catalog` | 10,665 / 113,616（1,020 ms） | 1931（启动门后立刻） |
| 账号/配额 | `/api/teams/credit-overview`、`/api/wallet?type=all&page=1&pageSize=1`、`/api/resources/storage-usage`、`/api/auth/profile/avatar/:id` | 1,191/4,409；731/898（2,280 ms）；427/166；15,768/15,468 | 2131–2258 |
| 工作区资源 | `/api/canvas-projects?page=1&pageSize=5&sort=updated`、`/api/creation-conversations?after=`、`/api/announcements`、`/api/banner-announcements`、`/api/team-invitations`、`/api/plugins/status`、`/api/agent/profile`、`/api/features`、`/api/traffic/events`、`/api/resources/access` | 2,057/5,034；4,252/10,221（1,748 ms）；1,222/1,540；727/592；331/31；2,261/32,082；421/194；623/597；343/43；780/1,148 | 2254–2881 |

- `/assets` 另加：`/api/ark-portraits`（500/370）、`/api/asset-folders`（588/629）、`/api/assets?page=1&pageSize=40&status=active`（4,853/22,180，1,602 ms），全部 2216–2221 起、3820–3821 回。
- `/canvas` 另加：`/api/canvas-projects?page=1&pageSize=40&projectId=all&sort=updated`（6,421/22,159，1,860 ms）、`/api/projects`（22,865/196,520，1,861 ms），均 1405→3265/3266。
- `/projects` 另加：`/api/features`（623/597）、`/api/dramas?page=1&pageSize=24`（3,244/15,937，411 ms，1457→2709）。
- **分区结论**：账号/配额/权限（session、credit、wallet、storage-usage、features、plugins/status、teams）与工作区资源（canvas-projects、assets、asset-folders、dramas、creation-conversations）是**不同接口、不同分区、不同触发时刻**；只有 session 在启动门内被阻塞等待，其余全部在壳/页面渲染阶段异步补齐。团队作用域经 URL 前缀 + `/workspace/*` 重写切换；账号切换由 `user-scope` 统一 abort。
- **首页扇出偏重**：一次冷启动仅首页就发 13+ 个 `/api/*`（含公告、插件状态、团队邀请、埋点等非首屏必需项），属于「反正都要用」的一次性预热风格，不区分优先级。

### 5.2 路由 chunk 拆分、预取与缓存头

- **路由拆分**：按域懒加载（`uw` 表）：`assets / canvas / projects / ...`，子功能（`projectCreate / projectDetail / skillWorkbench / eagleLibrary / imageWorkbench / videoWorkbench`）也预取；`lw(pathname)` 在会话恢复完成后按当前 URL 调用 `preload()` 预热当前路由 chunk —— 只预热当前路由，未见对其他路由的显式空闲预取。
- **没有 `rel=prefetch`**：`index.html` head 只有 modulepreload；首页渲染后其自身依赖闭包（131 个 chunk）在 1.1–1.3 s 内集中拉取，并非逐任务空闲队列。悬停预取未现场验证。
- **缓存头实测**：

| 对象 | `Cache-Control` | 其他 |
| --- | --- | --- |
| `index.html` | `no-cache, must-revalidate` | `cf-cache-status: DYNAMIC`，gzip，chunked |
| `/assets/*`（JS/CSS，hash 名） | `public, max-age=31536000, immutable` | 全部实测 chunk 一致；`Content-Encoding: gzip`；HTTP/2 h2 |
| `/logo.svg`（无 hash） | `max-age=14400, must-revalidate` | `image/svg+xml`，`cf-cache-status: REVALIDATED`，215 B |
| `/api/*`（session / features / model-catalog 抽样） | `no-cache, must-revalidate` | `cf-cache-status: DYNAMIC`、`server: cloudflare`、`application/json; charset=utf-8` |

- **首屏是否被接口阻塞**：是且仅有一处——`/api/auth/session`（启动门）。它前面 `appearance` 并行不阻塞；后面 `model-catalog` 与所有工作区接口都不阻塞壳，只阻塞页面内容。

---

## 6. 与 higgsfield 拆解的横向对照（简表）

| 维度 | higgsfield.ai（见 `higgsfield-loading-teardown-2026-12-17.md`） | yingce.tv（本文） |
| --- | --- | --- |
| 渲染模式 | TanStack Start SSR + 流式 Suspense（`ssr_waits` ~3.3 s 单次采样） | 纯 SPA（Vite/Rolldown），HTML 静态壳 → 客户端门控挂载 |
| 首屏字节策略 | 198 条 modulepreload（全量 low 优先级）+ 45 个外链 CSS（Tailwind 5.29 MB 解码） | 13 条 modulepreload（578 KB gzip / 1.83 MB 解码，其中 i18n 单 chunk 355 KB gzip）+ 动态 `app-bootstrap` 1.05 MB 解码 + `app-bootstrap.css` 1.33 MB 解码 |
| 路由 / 数据 | 单路由 JSON、inline 路由 manifest（322 KB） | 路由域 chunk 懒加载 + React Query 30 s 缓存；启动门只等 `auth/session`，页面数据异步 |
| 加载态 | SSR 流式 + 骨架 | 五段式状态机（静态信号 → 恢复工作区 → 准备创作环境 → 打开页面 → 页面/分区 loading），纯 CSS 动画 |
| 字体 | 自托管 woff2 + preload + unicode-range | 未见 webfont 请求（系统字体）；`/logo.svg` 做 CSS mask |
| 第三方 / 观测 | RUM/支付/客服等脚本批量接入 | Cloudflare Web Analytics beacon + `/cdn-cgi/rum` + 站内 `/api/traffic/events`；另有本机诊断环形缓冲（未外发） |
| 缓存 | hash 静态资源 immutable；HTML no-cache | 同向：HTML `no-cache, must-revalidate`；hash chunk `immutable` 1 年；API `no-cache` |

---

## 7. 与新项目首屏设计逐条对照

### 7.1 新项目基线（取自 `frontend-first-screen-loading-2026-12-17.md` §5 与 §9.7 核验记录）

| 指标 | 新项目现状 |
| --- | --- |
| 入口 chunk 静态闭包 | 约 4,816 B gzip（11,775 B raw），静态 imports 0、零 React、无 feature 实现（`bundle-guard` B1/B2/B3） |
| 启动门文案 chunk | 仅 `app` + 当前域（2 个），不全量 14 个域；全站 2165 keys × 2 locales 按域切分 |
| `/` 首屏 JS gzip | 181,383 B（app + creation 文案 + creation 域 chunk） |
| `/canvas/:id` 首屏 JS gzip | 291,840 B |
| CSS | 单一 `styles.css`，gzip 约 14.2 KB（不做路由级 CSS 拆分） |
| 首屏时序 | T0 壳（内联关键 CSS + 黑底发丝进度）→ T1 入口零 React，解析当前域 + 文案 + `import('@/app/mount')` → T3 `await` 文案与当前域 `preload` 后 `createRoot`，首帧即当前页真实内容（不先挂 Suspense fallback） |
| 首屏后 | first-screen 信号后挂 AgentPanelMount / AuthDialogHost；逐任务空闲预取队列（慢网 / saveData / 离线跳过）；悬停 / 聚焦预取；与路由懒加载共用同一 Promise 与组件实例 |
| 硬边界 | 不做 SSR / 预渲染正文 / E2E / RUM（`AGENTS.md` §1.3）；唯一稳定 HTML 壳（§4）；部署层只给能力清单（§7.6） |

### 7.2 对照表

| # | yingce 做法 | 现场证据（本文章节） | 新项目现状 / 约束 | 判定 | 依据 |
| --- | --- | --- | --- | --- | --- |
| 1 | head 13 条 modulepreload 把 React / 全语言 i18n / request / appearance 全塞进首屏静态闭包（578 KB gzip / 1.83 MB 解码） | §1.3、§1.4 | 入口 4.8 KB gzip、零静态 import、零 React；首屏仅当前域 chunk | **冲突 / 拒绝** | 首屏设计 §1 不变量 1/2、§5 预算；`AGENTS.md` §6 `bundle-guard` B3 |
| 2 | 多语言全量单 chunk `i18n-BiV2MnXE.js` 1.14 MB 解码（355 KB gzip，占 preload 61%） | §1.3 | 文案按域按需（`app` + 当前域 2 chunk），`i18n-drift` / `i18n:check` 守卫 | **冲突 / 拒绝** | 首屏设计 §1 不变量 2、§3.1；`AGENTS.md` §7.7 |
| 3 | 启动门只有 `/api/auth/session` 阻塞全屏 loader；appearance / model-catalog / 所有业务数据不阻塞壳 | §2.1–2.4、§5.1 | 当前匿名启动门无身份恢复（`RequireAuth` 直通槽位，§7 非目标：不做登录恢复期间预取）；门内只等文案 + 当前域 | **可借鉴（限定于未来身份恢复）** | 首屏设计 §7 已预留「接入身份恢复后，在恢复会话期间 `preloadFeatureModule(...)`」；引入时须保持匿名路径零 auth 阻塞 |
| 4 | 全屏 loader 三阶段文案（恢复工作区 → 准备创作环境 → 打开创作空间）+ 路由级「正在打开页面」+ 页面/分区 loading | §4.1–4.3 | 新项目不变量 3：路由加载与预取同一组件实例，首帧即页面内容、不闪 fallback | **部分借鉴 / 不照搬全屏等待路径** | 文案与职责分层可借鉴；把「全屏 loader 等待」放到匿名首屏主路径会与 §1 不变量 3 目标「更快看到当前页真实内容，不是空壳或 Suspense 占位」冲突 |
| 5 | 启动信号与 FullScreenLoader 同一 `performance.now()` 时钟相位对齐（`--boot-signal-clock` / `--loader-clock`），CSS-only + `prefers-reduced-motion` 降级 | §1.2、§4.4 | `index.html` 已有内联关键 CSS + 黑底发丝进度（§4）；未做相位参数与 loader 连续动画 | **可借鉴（高收益/低成本）** | 首屏设计 §4；`AGENTS.md` §7.6；不改预算、不加依赖 |
| 6 | 400 ms 会话窗口 + `--loader-elapsed` 延迟补偿，使跨 Suspense/状态切换的入场动画不重播 | §4.5 | 新项目路由预取同实例，正常路径无 fallback 闪烁；慢网/直接访问路由仍可能出现一次等待 | **可借鉴（低成本）** | 首屏设计 §1 不变量 3；纯 CSS 变量方案，不引入 JS 动画库 |
| 7 | 路由 loader 挂载后 140 ms 才 `is-visible`（避免快路由闪一下），`position:absolute; inset:0` 只覆盖内容区、不遮侧栏 | §3.1–3.2、§4.1 | 新项目目前无延迟显示 fallback 机制（预取同实例避免常见闪烁） | **可借鉴（低成本）** | 首屏设计 §1 不变量 3/7；可作慢网 fallback 细节 |
| 8 | 错误恢复链：20 s slow / 离线文案、入口脚本 404/410 版本比对一次性自动重载（`?__chunk_recovery=`）、启动门重试、React 错误边界「页面资源加载失败」+ 重试/重载、页面级「画布列表读取失败」+ 重试 +「正在显示上次缓存的画布列表」 | §1.2、§4.6 | 新项目已有「chunk 失败一次性恢复（sessionStorage 记名 + recovered=1 防循环）」+ 路由错误页（不变量 7/8） | **可借鉴（补充）** | 首屏设计 §1 不变量 7/8、§4；建议把「对比当前 HTML 入口 src 判断发版后陈旧 chunk」思路纳入一次性恢复；保留自己的 `sessionStorage` 防循环口径 |
| 9 | 首屏扇出 13+ 个 `/api/*`（含 announcements、plugins/status、team-invitations、traffic/events 等），且在壳渲染时一次性并发 | §2.1、§5.1 | 不变量 2「当前页只付当前页首屏成本」；服务端态归 TanStack Query、按域声明 | **不照搬 / 冲突** | 首屏设计 §1 不变量 2；`AGENTS.md` §7.4/§7.12；应按页面/域的用例声明加载，不复制其无差别扇出 |
| 10 | `/assets` 冷启动先画「素材库 0 个素材…正在统计已用容量…」（零值）约 1.7 s 后才换成 2063；无骨架占位文案 | §2.2 | 新项目要求「本地已存 vs 服务端已存」可区分、加载态清晰（§7.5）；首屏目标即真实内容 | **避免项（反例）** | 用显式 loading / skeleton 代替默认零值，避免空态闪烁 |
| 11 | Cloudflare Insights beacon（`static.cloudflareinsights.com/beacon.min.js`）+ `/cdn-cgi/rum` + `/api/traffic/events` | §4.6、§6 | `AGENTS.md` §1.3：不做 E2E / RUM；第三方脚本只走 `app/deferred-third-party-scripts.ts` 首屏后门控（§9.3） | **冲突 / 拒绝** | `AGENTS.md` §1.3、§7.5 依赖准入；首屏设计 §9.3 |
| 12 | 巨型共享 chunk：vendor-antd 1.34 MB 解码、app-bootstrap 1.05 MB 解码、app-bootstrap.css 1.33 MB 解码；路由级 CSS 拆分（`drama-D2WhdBmy.css` 162 KB 解码 / 26 KB gzip） | §1.4、§3.2 | 单一 `styles.css` ~14 KB gzip；非目标不做 CSS 拆分（§4、§7）；首屏预算 181/292 KB gzip | **不照搬 / 冲突** | 首屏设计 §4、§7 非目标；`AGENTS.md` §7.6 |
| 13 | 路由数据 30 s `staleTime` 内存缓存 + `retry:false` + `refetchOnWindowFocus:false`；重访 `/assets` 0 请求、234 ms 出内容 | §3.2–3.3 | 新项目服务端态归 TanStack Query（key 带 user scope，§7.5） | **可借鉴（与现状一致）** | `AGENTS.md` §7.5；注意 key 必须带 user scope、切换账号中止旧请求（yingce 由 `user-scope` 做） |
| 14 | 本地历史先渲染 + `历史待同步 → 历史已同步` 状态位；`/api/creation-conversations` 返回后切换 | §2.1 | 新项目 UI 必须区分「本地已存」与「服务端已存」（§7.5 状态节） | **可借鉴** | `AGENTS.md` §7.5（状态三分法）、§7.4 真源/投影；与本地草稿/服务端事实分离一致 |
| 15 | 纯 CSS 加载动画 + `:root[data-skin]` 皮肤覆写（墨晕/云冠）+ SVG mask 品牌 glyph | §4.4 | 深浅双主题只用 token + `dark:` 变体，不手写主题分支；动效统一 `motion` + CSS | **部分借鉴** | 皮肤覆写是 yingce 品牌 skin 体系专属，新项目不引入 skin 体系；只借「CSS-only + token + reduced-motion」原则 |
| 16 | 客户端启动诊断环形缓冲 `mw()`（`startup.*` 事件 + `durationMs`、`requestId`、`traceId`） | §4.6 | `AGENTS.md` §1.3 不做 RUM；§10 用 Performance/Network 手工取证 | **可作本地诊断，非首屏优化** | 不上报、不接第三方；可作为后续本地故障诊断参考，优先级低 |

---

## 8. 采用建议（按收益 / 成本排序）

> 仅给建议与落点，均未改代码；每条标注是否改动现有设计定稿 / 预算口径。

### 8.1 启动信号「相位对齐 + 连续动画」（高收益 / 低成本）

- **做什么**：把 `index.html` 内联壳发丝进度改为与新项目壳 loader 同一 `performance.now()` 时钟对齐（`--boot-signal-clock` → 挂载后 `--loader-clock`），两个 CSS 动画用同一时长、同一缓动、`animation-delay: calc(-1 * clock)`；loader 增加 `--loader-elapsed` 与 400 ms 会话窗口逻辑，让入场动画（mark / copy）延迟 `calc(40ms/120ms − elapsed)` + `fill-mode: both`，跨状态切换不重播。
- **为什么**：新项目首屏从「HTML 壳发丝进度」交接到「React 首帧内容」时，视觉连续性直接提升；纯 CSS，无 JS 逐帧、无 Lottie/Canvas；`prefers-reduced-motion` 已有降级先例可沿用（新项目 §4 已有壳进度）。
- **落点**：`web/index.html` 内联脚本/关键 CSS；`web/src/app/layout/` 下加载态组件（外壳层）；`web/src/styles.css` 的 `--bc-*` token。
- **改不改定稿/预算**：不改预算；可在首屏设计 §4 补一条「启动信号与壳 loader 时钟对齐」口径。
- **约束**：遵守 `AGENTS.md` §7.5/§7.6——不引入第三方动效库，不新增全局变量扩散；CSS 变量名与 README 注释一起写清「改一处必须同改」。

### 8.2 错误 / 恢复链补齐（高收益 / 低成本）

- **做什么**：① 在 `index.html` 现有一次性恢复脚本上补「入口脚本 404/410 时抓当前 HTML 比对入口 `src`，变则带时间戳重载一次」（用 sessionStorage 防循环，不照抄 URL 参数写法）；② 保留 20 s「加载较慢，仍在继续…」、离线/失败文案与重试按钮；③ 路由错误页与全局错误边界保留「重试 / 重新加载页面」，并将「页面资源加载失败（404/410：页面文件已找不到）」与「网络连接中断」区分文案。
- **为什么**：新项目已定稿不变量 7「失败可观测、不白屏」与一次性恢复，但发版后旧入口引用已删 chunk 的场景最容易白屏；yingce 的版本比对是低成本的补口。
- **落点**：`web/index.html` 内联恢复脚本；`web/src/app/` 错误边界 / 路由错误页。
- **改不改定稿/预算**：不改；与首屏设计 §1 不变量 7/8、§4 一致。

### 8.3 「延迟显示」的局部路由 fallback（中收益 / 低成本）

- **做什么**：保留新项目「预取与路由同实例、首帧即页面内容」为主路径；仅当某个路由在慢网/直接访问下确实挂起时，用 140 ms 延迟后才 `is-visible` 的**内容区** fallback（`position:absolute; inset:0`，不遮侧栏/顶栏），文案按层级分「正在打开页面」；避免快路由闪一下 fallback。
- **注意**：不要照搬 yingce 的全屏 loader 作为匿名首页启动主路径——那会把「等待壳」放在「当前页内容」之前，与新项目 §1 不变量 3 目标相反。
- **落点**：`web/src/app/routes/*-route.tsx` 的 Suspense fallback / 布局壳内容槽位；`web/src/styles.css` 小样式。
- **改不改定稿/预算**：不改；属不变量 3/7 的实现细节。

### 8.4 分层文案状态机（为未来身份恢复预留；中收益 / 低成本）

- **做什么**：把「正在恢复工作区 / 同步账号、模型和项目数据」→「正在准备创作环境 / 连接本地能力与模型配置」→「正在打开页面」的文案层级抽象成**状态声明**（label + detail + aria 模板），受 i18n key 管理；仅在接入 `identity` 恢复时启用启动门 fallback（当前 `RequireAuth` 直通槽位、不做登录恢复期间预取——首屏设计 §7 已列为后续扩展点）。
- **为什么**：等身份能力包接入后，恢复会话必然是一段异步等待；先有分层文案与门控结构，不用到时再拼；且不会改变当前匿名首屏预算与时序。
- **落点**：`web/src/app/messages/`（或 auth/account 域 messages 按域）；`web/src/app/auth-scene/` 与未来 `capabilities/identity` 适配器；启动门放在 `app/` 装配层（不放进 feature）。
- **改不改定稿/预算**：不改；如未来启用，需在首屏设计里补「身份恢复门」时序与预算评估。

### 8.5 页面/分区加载态与「不闪零值」（中收益 / 低成本）

- **做什么**：各域加载态统一为局部区域级（骨架 + 可读状态文案 + `aria-busy`/`aria-live`），数据未返回时**不渲染默认零值**（如 yingce `/assets` 的「0 个素材」闪 1.7 s 是反例）；失败时给「重试」与「正在显示上次缓存…」类提示；本地缓存/历史优先渲染时同时标记「待同步 / 已同步」，与 `AGENTS.md` §7.5「本地已存 vs 服务端已存」对齐。
- **落点**：各 feature 域内（`features/<域>/ui/` + `hooks/`）；不新建通用跨域组件、不引第二套规则（§7.12）。
- **改不改定稿/预算**：不改预算。

### 8.6 路由数据复用口径（低-中收益 / 低成本）

- **做什么**：TanStack Query `staleTime` 30 s 级别复用 + 重访零请求（yingce 实测 `/assets` 重访 234 ms、0 新请求）；查询 key 必须带 user scope，账号切换中止旧作用域请求（yingce `user-scope` 的 AbortController / 版本计数）——与新项目 `AGENTS.md` §7.5「key 带 user scope」一致。
- **改不改定稿/预算**：不改；属现有状态规范的落地参数。

### 8.7 客户端启动诊断缓冲（低收益 / 低优先级，本地诊断用）

- **做什么**：如需本地排障，可在 `app/` 装配层维护一个内存环形缓冲（上限约 500 条），记录 `startup.*` 事件与 `durationMs`、`requestId` 等；**不接 RUM、不外发、不新增第三方脚本**（`AGENTS.md` §1.3、§10）。
- **改不改定稿/预算**：不改；不改首屏。

---

## 9. 不建议照搬项与冲突原因

| 项 | 冲突 / 风险 | 依据 |
| --- | --- | --- |
| **head 13 条 modulepreload（React / 全语言 i18n / request / appearance 全进首屏）** | 与「入口轻壳」「当前页只付当前页首屏成本」直接冲突；578 KB gzip / 1.83 MB 解码静态闭包 vs 新项目 4.8 KB gzip | 首屏设计 §1 不变量 1/2、§5；`AGENTS.md` §6 `bundle-guard` |
| **全语言单 chunk i18n（1.14 MB 解码）** | 与文案按域按需、启动门仅 2 个文案 chunk、缺 key 显示 key 字符串的门禁体系冲突 | 首屏设计 §3.1；`AGENTS.md` §7.7 |
| **巨型 vendor / bootstrap / CSS chunk（vendor-antd 1.34 MB 解码、app-bootstrap 1.05 MB 解码、app-bootstrap.css 1.33 MB 解码）与路由 CSS 拆分（drama CSS 162 KB 解码）** | 新项目已定稿单一 `styles.css`（约 14 KB gzip）且不做 CSS 拆分；首屏预算 181/292 KB gzip | 首屏设计 §4、§7；`AGENTS.md` §7.6 |
| **首页冷启动 13+ 个 `/api/*` 无差别扇出（含公告/插件/团队邀请/埋点）** | 与「当前页只付当前页首屏成本」及按用例声明加载冲突；业务数据不应在首屏门里凑热闹 | 首屏设计 §1 不变量 2；`AGENTS.md` §7.4/§7.12 |
| **把全屏 loader 作为匿名首屏的主路径（先全屏等，再出壳，再出内容）** | 新项目目标明确是「更快看到当前页内容，不是空壳或 Suspense 占位」；`mountApp` 等当前域 preload 完才 `createRoot` → 首帧即内容。yingce 路径是「先全屏壳，再工作区壳，再右侧内容」，适合其带登录恢复的形态，不适合作为匿名首屏范式 | 首屏设计 §1 目标 & 不变量 3、§2 T3 |
| **Cloudflare Insight beacon / `/cdn-cgi/rum`** | 新项目硬边界「不做 E2E / RUM / SSR / 预渲染正文」；任何第三方脚本须走 `app/deferred-third-party-scripts.ts` 声明清单 + 首屏后门控（当前清单为空） | `AGENTS.md` §1.3、§7.5；首屏设计 §9.3 |
| **页面冷启动时先渲染默认零值再跳真实数量（`/assets` 0→2063）** | 空态闪烁、误导用户；与「本地已存 vs 服务端已存」可区分的要求不符，应使用显式 loading/skeleton | `AGENTS.md` §7.5；新项目首屏目标 |
| **路由级 loader 不是所有路由一致（`/canvas`、`/ecommerce` 未观测到）** | 其实现细节与路由包装不一致，是缺陷而非范式；我们应采用统一的路由 fallback 规则 | 本报告 §3.2 差异记录；首屏设计 §3.2 单一真源 |
| **`__chunk_recovery` URL 参数直接进地址栏** | 本身可工作，但会污染分享/埋点 URL；新项目已有 sessionStorage 一次性恢复口径，建议保留 sessionStorage 方案、只借其「比对 HTML 入口 src 判断发版」的思路 | 首屏设计 §4、不变量 7 |
| **皮肤体系（`:root[data-skin]` 覆写 loading-signal / SVG mask 品牌 glyph）** | 新项目是统一设计系统 + 深浅双主题（只 `:root` / `.dark` + token），不引入第二套皮肤机制 | `AGENTS.md` §7.5 双主题口径 |

---

## 10. 取证局限与未验证项（如实记录）

1. **单次采样**：所有时间/体积均为 2026-12-17 单次会话、单网络环境（内置 Chromium，`navigator.connection.effectiveType=4g`）实测；TTFB 在三次整页打开中从 367 ms 到 1,273 ms 波动；数值不作基线。
2. **Resource Timing 250 条上限**：首页冷启动单次采样刚好打满 Chromium 默认 250 条（去重 131 个 chunk，解码合计约 7.39 MB 只是下限）；`/assets` 首次点导航的明细随之丢失，已用 `/assets` 整页冷启动复测替代。`transferSize` 在多次页面里为 0（浏览器缓存命中或跨源透明），因此文中大件体积使用同日 `curl -H 'Accept-Encoding: gzip'` 实测铜线字节。
3. **未现场触发、只做源码/静态取证的项**：
   - 超时/错误/离线态 UI（启动门「登录状态恢复失败 / 工作区初始化失败」、错误边界「页面资源加载失败」、404/410 版本比对自动重载、20 s「加载较慢」、离线文案）——来自 `index.html` 与 `app-bootstrap` 压缩源码，**未人为断网/拦截 404 触发验证**；
   - 暗色主题与 `data-skin` 皮肤下的 loader——只从 CSSOM 提取规则，未切主题截图；
   - `/canvas/*` 专用 `H5` 骨架与「正在打开创作空间，准备当前页面」的完整 DOM——只在游客打开 `/login` 时观测到 `role=status` 文案，未抓 outerHTML；
   - 路由级 loader 的实时 outerHTML——由压缩源码还原（现场观测到其 `is-visible` 态、`role=status` 与文案「正在打开页面」，但未在显示窗口内抓 `outerHTML`）；
   - 悬停预取 / 后台空闲预取——未现场验证（仅看到 `lw(pathname)` 预加载当前路由 chunk）；
   - Service Worker / 离线缓存——未检查。
4. **未验证/未定论**：`/ecommerce` 切换时为何 2.5 s 内无路由 loader（可能未套 `r7` 包装或 chunk 拉取阶段差异）；多个并行 XHR 同一毫秒返回的机制（HTTP/2 还是服务端时序未知）。
5. **文案核对**：全站 i18n bundle（`i18n-BiV2MnXE.js`）与已抓取的动态 chunk 中**没有**「正在同步账号数据」「正在加载工作区」原文；对应真实文案见 §4.3。用户口述与实际站点文案的差异仅作记录，不改变结论。
6. **不越界**：未读后端源码/数据库；未做任何业务代码修改、未执行 git commit；凭据未写入报告/仓库/日志；未在报告中记录账号标识、空间名或私密 URL（S3 签名 URL 已省略）。

---

## 11. 证据来源清单

### 11.1 现场抓取对象（2026-12-17）

- 站点入口：`https://yingce.tv/`（整页打开，已登录 / 游客）
- 路由：`/assets`、`/projects`、`/canvas`、`/tasks`、`/ecommerce`、`/login`、`/teams`（SPA 内切换与整页打开）
- 静态资源：
  - `https://yingce.tv/assets/index-CqTAzvyg.js`、`index-vwP0uNFC.css`
  - `rolldown-runtime-DAXXjFlN.js`、`preload-helper-BKWx-Wb5.js`、`vendor-react-Cfg7gLPS.js`、`es-C8Bu8EOe.js`、`i18n-BiV2MnXE.js`、`workspace-routes-CcZyH_sL.js`、`user-scope-CQX1xqzc.js`、`request--thlsDrG.js`、`appearance-BWywwt9O.js`、`canvas-theme-zdWrsM-C.js`、`canvas-appearance-BqGLrdFj.js`、`use-appearance-store-KJCHTd9U.js`
  - `app-bootstrap-Do_jrnuz.js`、`app-bootstrap-CkyGukdU.css`、`client-root-init-BxuK9ELR.js`、`user-layout-vR10jaa-.js`、`user-layout-npmfCHa5.css`、`create-UP89QD6S.js`、`assets-DBlup7P9.js`、`canvas-BJSXaa3u.js`、`projects-Dya3gbgO.js`、`projects-uVv5cNQR.js`、`drama-CW5RW9VQ.js`、`drama-D2WhdBmy.css`、`welcome-application-DHJ0I6Be.js`、`vendor-antd~index~...-DCBdW44w.js`
  - `/logo.svg`
- 本地临时抓取目录（本轮静态证据，位于临时目录、非仓库）：`%TEMP%\yingce_probe\index.html`、`index.headers.txt`、`assets\`、`dyn\`、`dyn_dec\`；`logo.h.txt`
- 页面内观测：`performance.getEntriesByType('navigation' / 'resource' / 'paint')`、`MutationObserver` 文本/状态快照、`document.getAnimations()`、CSSOM 规则与 keyframes、`fetch` 响应头、`navigator.connection`

### 11.2 新项目对照文档

- `docs/design/gen2/frontend-first-screen-loading-2026-12-17.md`（§1 不变量、§2 T0–T4、§3 模块、§4 壳与静态资源、§5 预算、§7 非目标与扩展点、§9 采纳边界 / 核验记录）
- `docs/design/gen2/higgsfield-loading-teardown-2026-12-17.md`（§11–§13 对照与采用建议）
- `docs/design/gen2/frontend-progressive-loading-and-prefetch-2026-12-17.md`
- `AGENTS.md`（§1 硬边界、§2.1 判据总则、§6 守卫、§7.5/§7.6/§7.7/§7.12/§7.13 前端纪律、§10 验证纪律）