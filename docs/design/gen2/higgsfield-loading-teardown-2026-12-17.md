# higgsfield.ai 线上加载手段拆解调研报告（2026-12-17）

> 本报告只做现场取证与对照分析，未修改任何业务代码，未执行 `git add` / `git commit`。
> 取证目标站点：`https://higgsfield.ai/`，并探测了公开可达的典型应用页 `/ai-video`、`/auth/sign-in` 及若干路由。

## 0. 调研头部

| 项 | 内容 |
| --- | --- |
| 调研日期 | 2026-12-17（Asia/Shanghai，UTC+8）；现场抓取时间戳见各条响应头 `Date` |
| 站点 URL | `https://higgsfield.ai/`；应用页 `https://higgsfield.ai/ai-video`；登录页 `https://higgsfield.ai/auth/sign-in` |
| 采集环境 | 本机 Windows 桌面（PowerShell 7.6.4），UA：`Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36` |
| 取证方式 | ① `curl.exe -D - --compressed` 抓 HTML 与静态资源响应头、大小；② `web_fetch` 读渲染后 DOM 文本做交叉验证；③ `general_search` 查公开技术栈资料（仅作佐证，结论以现场抓取为准） |
| 浏览器运行时取证 | **无法取证**。本环境 Computer Use / 内置浏览器工具仅 MainAgent 可用，SubAgent 无法启动浏览器会话，因此 Navigation Timing、Resource Timing 瀑布、LCP、首屏后 chunk 时序、悬停/空闲预取触发、Suspense fallback 实测均未采集（详见 §10）。站点静态层未被 403 / challenge 拦截（curl 返回 200）。 |
| 数字口径 | HTML / 资源大小：curl `--compressed` 后的解码字节；gzip 铜线大小除标注实测外，为本地 GzipStream 默认压缩级别估算（`gzip_wire~`），与真实铜线可能略有偏差。不引用未实测的 LCP / 首屏耗时。 |

### 0.1 现场可达性记录（路由探测）

| 路径 | 状态 | 说明 |
| --- | --- | --- |
| `/` | 200 OK | 首页，SSR 内容可见 |
| `/ai-video` | 200 OK | 公开应用页，SSR 内容可见（解码 512,198 B，可见文本 12,649 字符） |
| `/auth/sign-in` | 200 OK | Clerk 代理登录页（`/login` 307 → `/auth/sign-in`） |
| `/create` | 301 → `/ai-video` | `x-hf-worker: tanstack` |
| `/app` | 301 → `/apps` | 同上 |
| `/workspace`、`/dashboard` | 404 Not Found | 无该路由 |

---

## 1. 首屏 HTML 取证

**来源：curl（`https://higgsfield.ai/`）；DOM 文本交叉验证：web_fetch。**

### 1.1 响应头（原文摘录）

```text
HTTP/1.1 200 OK
Date: Thu, 17 Dec 2026 06:54:42 GMT
Content-Type: text/html; charset=utf-8
Transfer-Encoding: chunked
Server: cloudflare
CF-Ray: a6b404981b31ce38-SJC
CF-Cache-Status: HIT
Age: 642
Cache-Control: private, no-cache
x-edge-cache: stale
x-hf-worker: tanstack
x-clerk-auth-status: signed-out
x-clerk-auth-reason: session-token-and-uat-missing
Content-Encoding: gzip
alt-svc: h3=":443"; ma=86400
Strict-Transport-Security: max-age=31557600
Referrer-Policy: strict-origin-when-cross-origin
x-content-type-options: nosniff
x-frame-options: SAMEORIGIN
```

**server-timing 摘录（服务端各段耗时，ms）**：

```text
ssr_waits;dur=3289.0
home_v2_loader;dur=792.0
home_v2_ordered-shelves;dur=713.0
home_v2_agentic;dur=261.0
root_catalogs;dur=35.0
```

### 1.2 HTML 体量与压缩

| 指标 | 实测值 |
| --- | --- |
| gzip 铜线大小 | 144,192 B（curl 带 `Accept-Encoding: gzip`） |
| 解码后 HTML | 583,058 字符（约 583 KB） |
| 压缩方式 | `Content-Encoding: gzip`；未见 `br` 协商结果 |

### 1.3 框架 / 渲染模式标记

| 标记 | 命中次数 | 结论 |
| --- | --- | --- |
| `$_TSR` / `$R["tsr"]` / `$_TSR.router` / `streamEnded` / `tsr-stream-boundary` / `$RB` / `$RV` | 多处 | **TanStack Start（TanStack Router + Vite）SSR + 流式下发**；内联大路由 manifest 为 `$_TSR.router`（解码约 322,772 字符） |
| `window.__I18N_SSR__` | 1 | SSR 阶段注入的翻译文案（解码约 7,738 字符） |
| `__NEXT_DATA__` | 0 | 非 Next.js 数据岛 |
| `self.__next_f` / RSC flight payload | 0 | 无 React Server Components flight 流 |
| `__remixContext` | 0 | 非 Remix |
| `data-beasties-container` | 见于 `/ai-video` HTML | Angular 水合属性标记（该页同时存在，属混合/迁移痕迹，静态层无法判定归属） |

**结论**：站点为 **TanStack Start SSR（React 19，部署在单个 Cloudflare Worker）**，首屏文案与媒体在 SSR HTML 中已下发，并按 Suspense 边界流式补充；**不是 Next.js App Router / RSC**。该框架判断与 Higgsfield 自身公开仓库 README 一致（见 §11 参考链接）。

### 1.4 首屏实质 DOM

- 解码 HTML 去除脚本/样式/标签后，可见文本 **2,061 字符**；web_fetch 交叉确认导航、hero 文案（"Muse Video 2"、"RUN:TIME $200,000 Sakuga Winter sale"、"Seedance 2.5"、"Muse 2"、"Higgsfield Genjutsu"、"Trending" 等）与模型清单均在 HTML 内。
- `/ai-video` 可见文本 12,649 字符（"Free AI Video Generator"、"Create Your Video"、"MAGI-2 4s 16:9" 等），同为 SSR 直出。

### 1.5 `<head>` 资源顺序（按实测先后）

| 序 | 资源 / 标签 | 数量与属性 |
| --- | --- | --- |
| 1 | `<meta viewport>` | `width=device-width, initial-scale=1, maximum-scale=1, user-scalable=no, viewport-fit=cover` |
| 2 | `rel="preload" as="image"` | 7 个；其中第 1 个带 `fetchPriority="high"`，其余未标优先级；均带 `imageSrcSet`，走 `higgsfield.ai/cdn-cgi/image/...format=webp` |
| 3 | `rel="stylesheet"` | 45 个外链 CSS，`data-precedence="default"`；**head 内无内联关键 CSS（`<style>` 块 0 个）** |
| 4 | Clerk 浏览器 SDK | `src="https://higgsfield.ai/_clerk/npm/@clerk/clerk-js@6.46.3/dist/clerk.browser.js"`，`async`、`fetchPriority="high"`、`crossorigin="anonymous"`；含 publishable key 与代理 URL |
| 5 | `<meta name="hf-clerk-mode" content="proxy">` | — |
| 6 | `preconnect` / `dns-prefetch` | preconnect 5 个（securiti、higgsfield.ai、assets、fonts.googleapis、fonts.gstatic）；dns-prefetch 3 个（securiti、higgsfield.ai、assets） |
| 7 | `rel="preload" as="fetch"` | 2 个 l10n JSON：`l10n.higgsfield.ai/.../root.491bec49be.json`、`.../delta.e51d319e68.json`，`crossorigin="anonymous"`、`fetchPriority="high"` |
| 8 | `rel="preload" as="font" type="font/woff2"` | 2 个：Inter 全字重、Space Grotesk；另在 head 后部有 1 个 Orbitron 600 woff2 preload（详见 §4） |
| 9 | `title` / OG / Twitter / `theme-color` 等 meta | `theme-color="#030304"`；`color-scheme: dark` |
| 10 | `rel="modulepreload"` | 198 个 JS chunk，统一 `fetchPriority="low"` |
| 11 | manifest / icon / canonical / hreflang | `manifest.webmanifest`、`icon.png`、`canonical`、en/es/ja/ko/de/zh 语言 alternates |
| 12 | 内联脚本 | 主题运行时重注入、`__HF_BUILD__`、`__HF_I18N__` 资源表、`__HF_MEDIA__` 媒体清单、AbortSignal 等 polyfill shim、GTM `dataLayer` 占位、PostHog 观察器（`active:false`） |

**观察**：head 内未见到 paint 前主题防闪脚本独立于业务脚本；主题重注入内联脚本位于 head（先于 body 渲染执行）。静态 HTML 没有内联关键 CSS，首屏样式完全依赖外链 CSS 链。

---

## 2. 入口 chunk 划分与脚本属性

**来源：curl + HTML 正则解析。**

### 2.1 脚本标签与属性统计

| 项 | 实测 |
| --- | --- |
| `rel="modulepreload"` JS | 198 个 |
| body 内外部 `<script src>` | 1 个（自托管 entry：`6d2d1bcf-I1eVb4e3__yCbxdE.js`），`type="module"`、`async` |
| `rel="prefetch"` | 0 个 |
| `async` 出现次数 | 6 处；`defer` 出现 2 处 |
| 内联脚本总量 | 39 段，解码合计约 431,335 字符（含约 322 KB 路由 manifest、52.8 KB 运行时、22.7 KB 媒体清单等） |

### 2.2 抽样 chunk 体量（解码 / gzip 铜线估算）

| chunk（hash 后段） | 解码字节 | gzip_wire~ | 备注 |
| --- | --- | --- | --- |
| `I1eVb4e3__yCbxdE`（entry） | 1,564 | ~900 | 入口极小，与 modulepreload 第 1 条同源 |
| `ogOdE30g8Jc45kfx` | 1,757 | ~939 | 小 chunk |
| `aQBU_LCcgQDa4pXg` | 1,542 | ~864 | 小 chunk |
| `zsWCQ7VcQOcpqyP2` | 253,072 | ~82,497 | 中型 chunk |
| `P6oy0hKSAx_bRU6R` | 529,231 | ~164,573 | 大型 chunk |
| `deeMGWfEVbvoHEmh` | 1,243,122 | ~345,702 | 超大型 chunk |

**观察**：entry 本身极薄，但 head 一次性 modulepreload 了 198 个 chunk（统一低优先级），抽样可见多个大型/超大型 chunk；静态 HTML 无法区分其中哪些是首屏必需、哪些是预取。聚合 JS 铜线体量显著高于新项目基线（对照见 §3）。

### 2.3 路由级分包

| 页面 | modulepreload JS | 外链 CSS |
| --- | --- | --- |
| `/` | 198 | 45 |
| `/ai-video` | 89 | 8 |

存在按路由/特性拆分的 chunk 与 CSS，但首页一次性挂载的分包数量与体量都偏大。

### 2.4 内联大清单（静态层可见）

| 内联脚本 | 解码规模 | 内容 |
| --- | --- | --- |
| `$_TSR.router` 路由 manifest | 约 322,772 字符 | 路由树、preloads 清单、SSR 状态 |
| 运行时内联 | 约 52,779 字符 | 框架/运行时引导 |
| `__HF_MEDIA__` 媒体清单 | 约 22,733 字符 | 媒体路径 → 缩放档位映射 |
| 主题重注入 | 约 4,371 字符 | 从存储恢复持久化运行时主题 |
| `__HF_I18N__` | 约 967 字符 | 各语言 JSON 资源地址表 |
| GTM `dataLayer` 占位 + 延迟加载器 | 约 4,772 字符 | 见 §7 |

---

## 3. 框架与渲染模式取证

**来源：curl + HTML 标记；公开资料佐证：§11。**

| 判据 | 现场证据 | 判定 |
| --- | --- | --- |
| 框架 | `x-hf-worker: tanstack`；`$_TSR.router`；资产路径 `/tanstack/assets/`；官方 README 写明 React 19 + TanStack Start | **TanStack Start（非 Next.js / 非 Vite 纯 SPA）** |
| 路由模式 | TanStack Router 代码路由；`__root__`、`/(public)/(explore)/(home)/` 等路由段出现在 i18n 路由表 | 代码式路由，非 Next.js 目录约定 |
| SSR / 预渲染 | SSR HTML 含实质 DOM 与 `__I18N_SSR__`；`server-timing: ssr_waits;dur=3289.0` | **服务端渲染 + 流式下发**，非纯 CSR 空壳 |
| RSC | 无 `self.__next_f`、无 flight payload 标记 | **未使用 RSC** |
| 流式 Suspense | `streamEnded`、`tsr-stream-boundary`、流块缓冲 `$RB/$RV`、流结束回调 `$_TSR.e()` | **存在流式 Suspense 边界** |
| 骨架 / fallback 形态 | 静态 HTML 未提取到独立骨架屏占位标记；首屏内容在 SSR DOM 内 | **fallback / 骨架实测：无法取证**（需浏览器运行时观察水合前后 DOM） |
| 客户端后插内容 | 静态层无法判定哪些节点由水合后插入；浏览器快照不可用 | **无法取证** |

---

## 4. 字体策略取证

**来源：curl 字体/JSON 响应头 + HTML preload + 外链 CSS 解析。**

### 4.1 字体文件与分发

| 字体 | 格式 | 实测大小 | 分发 | 缓存头 |
| --- | --- | --- | --- | --- |
| Inter（latin 100–900 全字重合并） | woff2 | 48,432 B | 自托管 `assets.higgsfield.ai/tanstack/fonts/inter/...` | `public, max-age=31536000, immutable` |
| Space Grotesk（latin 300–700 合并） | woff2 | 22,320 B | 自托管 `assets.higgsfield.ai/tanstack/fonts/space-grotesk/...` | `public, max-age=31536000, immutable` |
| Orbitron 600 | woff2 | 6,648 B | 自托管 `higgsfield.ai/home-v2/runtime/fonts/orbitron-600.woff2` | `public, max-age=0, must-revalidate`（非 immutable） |

### 4.2 字体加载与子集化

- **preload**：head 内 3 个 `as="font" type="font/woff2" crossorigin="anonymous"` preload（Inter、Space Grotesk、Orbitron）。
- **font-display**：外链 CSS `@font-face` 中可见 `font-display: swap`。
- **unicode-range 子集化**：CSS 内 `unicode-range` 出现 23 次；woff2 文件名带 `latin` 区段标记。
- **第三方字体连接**：保留 `preconnect` 到 `fonts.googleapis.com`、`fonts.gstatic.com`；静态 HTML 未直引 Google Fonts CSS。
- **size-adjust / fallback 度量**：静态 CSS 抽样未见 `size-adjust`；**无法取证**是否做了字体度量补偿。

### 4.3 CSS 内字体面观察

抽样框架 CSS（Tailwind v4.1.4，见 §8.1）含 41 个 `@font-face`、23 个 `.woff2` 引用；个别 legacy 面引用 `./fonts/...ttf` truetype 格式（静态层未进一步追其可达性）。

---

## 5. 图片 / 视频取证

**来源：curl + HTML 标签解析。**

### 5.1 图片（14 个 `<img>`）

| 类别 | 实测属性 |
| --- | --- |
| Hero 三张卡片图 | `loading="eager"`、`fetchPriority="high"`、`decoding="async"`；`srcSet` 64/160/384/512/640w；`src` 经 `higgsfield.ai/cdn-cgi/image/fit=scale-down,format=webp,quality=85/...` 由 CDN 转 WebP；`alt=""` |
| 装饰 / 品牌 logo | PNG/SVG，无 `loading` 属性（默认 eager）；其中 1 个小图标 `loading="lazy"`（28×18） |
| 模糊占位图 | 多张 `data:image/svg+xml` 内嵌 64×36 低清 WebP 模糊占位（高斯模糊滤镜） |
| 格式 | 链路指定 `format=webp`；**未见 AVIF 协商结果**（无法取证浏览器是否拿到 AVIF） |

**image preload**：head 内 7 个 `rel="preload" as="image"`，第 1 个 `fetchPriority="high"`，其余未标优先级；含 PNG/SVG/WebP 海报图。

### 5.2 视频（3 个 `<video>`）

| 属性 | 实测 |
| --- | --- |
| `preload` | **`preload="none"`**（3 个全部） |
| 静音 / 循环 / 内联 | `muted`、`loop`、`playsInline` |
| 源 | mp4 自 `static-public-media.higgsfield.ai/cards/...mp4` |
| `poster` | 静态层可见海报图引用（内联数据/占位图）；未在 `<video>` 标签内见到独立 `poster=` 属性 |
| `autoplay` | 标签内未见 `autoplay` |
| 挂载时机 | 静态 HTML 无法判定视频是否由 JS 延后挂载；**无法取证**运行时挂载点 |

> 备注：另在内联数据中见到 hero 横幅 mp4（`robot-city.mp4?v=1`）及 poster 字段，属 SSR 注入的素材元数据，是否在首屏自动播放无法取证。

---

## 6. 加载态与交互取证

**来源：curl + HTML 结构。浏览器运行时行为：无法取证。**

| 观察项 | 现场证据 / 局限 |
| --- | --- |
| 先出壳还是先填内容 | SSR HTML 已含首屏文案与媒体；静态层未观察到"纯骨架壳 → 再填内容"的两段式标记。水合前后 DOM 差异需浏览器快照，**无法取证** |
| 首屏关键文案是否在 HTML | **是**。导航、hero 标题/促销文案、模型名均在解码 HTML 内（web_fetch 交叉确认） |
| 首屏后再加载的全局 chunk | 静态 HTML 无法区分首屏前后；需 Resource Timing 按 first-screen 信号切分。**无法取证** |
| 首屏后全局组件（登录弹窗、Agent 面板等） | 静态层仅见 Clerk SDK 与延迟挂载观察器；具体挂载清单与时序**无法取证** |
| 懒加载 / 可见性触发 | 图片仅 1 张显式 `loading="lazy"`；视频 `preload="none"`；其余媒体是否按可见性调度**无法取证** |

---

## 7. 第三方脚本取证

**来源：curl HTML 内联脚本 + CSP 响应头。**

### 7.1 静态 HTML 中实际出现的外部脚本

| 脚本 | 加载方式 / 属性 | 门控 |
| --- | --- | --- |
| Clerk 浏览器 SDK `@clerk/clerk-js@6.46.3` | 外链 `async`、`fetchPriority="high"`、`crossorigin="anonymous"`，经 `higgsfield.ai/_clerk` 代理 | 未做延迟；页面登录/注册入口依赖它 |
| Google Tag Manager / gtag（GA ID `G-THH13P18SS`） | 内联仅建 `dataLayer` 占位；`window.__hfLoadGtag` 内**动态 `createElement('script')` 异步挂载** GTM | 受 `__session` cookie 解析与 consent 门控；`ga-disable-G-THH13P18SS` 命中则不挂载 |
| PostHog 观察器 | `data-hf-chunk-observer` 内联配置：`apiKey: phc_...`、`apiHost: https://e.higgsfield.ai`、`consentEnabled: true`、`analyticsCategory: 2`、**`active: false`** | consent 通过后才激活；默认不加载上报 |
| Securiti 同意管理 | HTML 内出现 2 处引用（preconnect + 脚本域）；静态层未见完整外链 src | 同意管理脚本，加载时机**无法取证** |

### 7.2 CSP 允许但静态 HTML 未见 src 的第三方

CSP `script-src` / `connect-src` / `frame-src` 另允许：Sentry、Grafana Faro、Datadome 反爬、Cloudflare Insights、Stripe、OpenAI 系列（api/bzrcdn/portal/watchwood）、Sanity/Contentful、Whop、Dyte 实时、LinkedIn 广告像素、firstpromoter 联盟、GrowthBook 特性开关、esm.sh/unpkg/jsdelivr 等。

- 这些脚本是否在首屏竞争加载、是否懒加载或仅在特定流程触发，**静态 HTML 无法确认，记为无法取证**。
- CSP 中 `script-src` 含 `'unsafe-eval' 'unsafe-inline'`；`worker-src blob: 'self'`。

### 7.3 首屏竞争判断

- 可确认：Clerk SDK 在首屏外链（高优先级、异步）；GTM 与 PostHog 默认延迟 / consent 门控，不在首帧同步阻塞。
- 不可确认：其余 RUM / 反爬 / 支付 / 实时类脚本的实际加载时机与首屏字节占比（需浏览器 Network 面板）。

---

## 8. 缓存与 CDN 取证

**来源：curl 响应头。**

### 8.1 HTML 缓存策略

| 头 | 实测 | 解读 |
| --- | --- | --- |
| `Cache-Control` | `private, no-cache` | HTML 不做长缓存，每次回源/边缘校验 |
| `CF-Cache-Status` | `HIT`；`Age: 642`；`x-edge-cache: stale` | Cloudflare 边缘有缓存副本，命中的是陈旧边缘副本 |
| `server-timing` | `ssr_waits;dur=3289.0`、`home_v2_loader;dur=792.0` 等 | 服务端渲染等待占比高（仅现场一次采样，非基线） |

### 8.2 静态资源缓存策略（JS / CSS / 字体）

| 资源 | 缓存头（原文摘录） | 文件名 / 版本 |
| --- | --- | --- |
| Entry JS `I1eVb4e3...js` | `Cache-Control: public, max-age=31536000, immutable`；`ETag: W/"bbbe..."`；`Access-Control-Allow-Origin: *`；`CF-Cache-Status: HIT` | hash 文件名 `6d2d1bcf-<hash>.js` |
| 框架 CSS `XUsi2qGf...css` | `Cache-Control: public, max-age=31536000, immutable`；`ETag`；`vary: accept-encoding` | hash 文件名 `6d2d1bcf-<hash>.css`；解码 **5,290,856 B**（Tailwind v4.1.4，47,542 条规则），本地 gzip 估算约 **596,108 B** |
| Inter woff2 | `public, max-age=31536000, immutable`；`Accept-Ranges: bytes` | 48,432 B |
| Space Grotesk woff2 | `public, max-age=31536000, immutable` | 22,320 B |
| Orbitron woff2 | `public, max-age=0, must-revalidate` | 6,648 B（未走 immutable） |
| l10n JSON（root / delta） | `public, max-age=31536000`（**无 immutable**）；`Vary: Origin`；ETag | root 解码 95,692 B；delta 解码 73,621 B |

### 8.3 CDN 厂商与连接

- `Server: cloudflare`；`CF-Ray` 边缘节点 SJC / LAX；`__cf_bm` Cookie；`alt-svc: h3=":443"; ma=86400`（HTTP/3 协商）。
- 静态资产域 `assets.higgsfield.ai`；媒体域 `static-public-media.higgsfield.ai` / `static.higgsfield.ai`；i18n 域 `l10n.higgsfield.ai`。
- 未见 `x-vercel-id`；非 Vercel 托管。

---

## 9. 路由级分割与预取取证

**来源：curl HTML；运行时预取行为：无法取证。**

| 观察项 | 现场证据 |
| --- | --- |
| 路由级 chunk 拆分 | 存在：首页 198 个 modulepreload、`/ai-video` 89 个；CSS 首页 45、`/ai-video` 8 |
| `rel="prefetch"` 链路 | **0 条**；预取信号全部走 `modulepreload` |
| 悬停预取 / 聚焦预取 | 静态 HTML 不可观测；**无法取证**是否在导航 hover/focus 时发起 chunk 预取 |
| 空闲预取 | 静态 HTML 不可观测；**无法取证**是否在浏览器空闲期逐个预热其他路由 |
| 预取与渲染是否同一组件实例 | 运行时语义；**无法取证** |
| 慢网 / 省流跳过 | 静态层未见 `connection.saveData` / `effectiveType` 判定；**无法取证** |

---

## 10. 无法取证项清单（如实记录）

以下各项在本次环境中**未取得现场证据**，报告中未给出对应数值或结论：

1. 浏览器 Navigation Timing：`domContentLoaded`、`load` 时刻；首屏 LCP / LCP 元素。
2. Resource Timing 瀑布：各 JS/CSS/字体/图片的 `startTime`、`duration`、传输大小、阻塞关系。
3. 首屏信号（first-screen）前后的 chunk 切分：哪些全局组件/脚本在首屏后挂载。
4. Suspense fallback / 骨架屏在水合前后的真实形态与闪烁情况。
5. 悬停 / 聚焦 / 空闲预取的触发时机、请求清单与复用缓存行为。
6. 第三方 RUM / 反爬 / 支付 / 实时 / 客服脚本（Sentry、Faro、Datadome、Stripe、Dyte、Intercom 等）的实际加载时机与首屏字节占比。
7. 浏览器实际协商到的图片格式（AVIF/WebP）与字体度量补偿（`size-adjust`）。
8. 媒体（hero 横幅 mp4）运行时是否自动播放、是否由 JS 延后挂载。

**未能取证的原因**：本会话为 SubAgent，Computer Use / 内置浏览器工具在该环境仅 MainAgent 可调用，未启动浏览器会话；站点静态层未触发 403 / Cloudflare challenge（curl 200），故非站点拦截所致。后续如需补齐运行时证据，按 AGENTS.md §10 用浏览器 Performance / Network API 手工取证（不跑 E2E、不做 RUM 接入）。

---

## 11. 与新项目首屏设计逐条对照

### 11.1 新项目基线（取自 `frontend-first-screen-loading-2026-12-17.md` §5 与 `frontend-progressive-loading-and-prefetch-2026-12-17.md` §3）

| 指标 | 新项目现状 |
| --- | --- |
| 入口 chunk 静态闭包 | gzip 约 4.8 KB（4,795 B），零静态 import、零 React |
| 启动门文案 chunk | 仅 `app` + 当前域 2 个；不全量 14 个域 |
| `/` 首屏 JS | gzip 181,383 B（app + creation 文案 + creation 域 chunk） |
| `/canvas/:id` 首屏 JS | gzip 291,840 B |
| CSS | 单一 `styles.css`，gzip 约 14,176 B；`index.html` 内联关键 CSS + 黑底发丝进度 |
| 首屏后挂载 | agent 约 29.39 KB gzip、auth-scene 约 6.81 KB gzip，首屏信号后挂载；后台域逐个空闲预取；慢网 / saveData / 离线跳过 |

### 11.2 对照表

| # | higgsfield 做法 | 现场证据 | 新项目现状 | 判定 | 理由（引用条款 / 章节） |
| --- | --- | --- | --- | --- | --- |
| 1 | 极薄 entry（1.56 KB 解码，gzip ~900 B），运行时按需 | §2.2 entry chunk | 入口 4.8 KB gzip，零 React、零静态 feature 闭包 | **可借鉴（方向已一致）** | 首屏设计 §1 不变量 1「入口轻壳」；bundle-guard B3 守入口闭包。新项目已达标，维持即可 |
| 2 | head 一次性 modulepreload 198 个 JS（low 优先级），抽样含 529 KB / 1.24 MB 解码大型 chunk | §2.1、§2.2、§2.3 | 启动只拉当前域 chunk；后台队列逐任务空闲预取，慢网/saveData 跳过 | **不建议照搬 / 冲突** | 首屏设计 §1 不变量 2「当前页只付当前页首屏成本」；§5 预算（`/` 181 KB gzip）。全量低优 preload 仍占铜线与带宽，与新 T4 让路前台语义冲突 |
| 3 | SSR + 流式 Suspense 直出首屏文案与媒体 | §1.3、§3；`ssr_waits;dur=3289.0` | 唯一稳定 HTML 壳，客户端按需加载；不做 SSR / 预渲染正文 | **不适用 / 冲突** | AGENTS.md §1 硬边界第 3 条「不做 E2E / RUM / SSR / 预渲染正文」；首屏设计 §4「index.html 是唯一稳定 HTML」 |
| 4 | 45 个外链 CSS，框架 Tailwind CSS 5.29 MB 解码（gzip ~596 KB） | §2.3、§8.2 | 单一 `styles.css` 14 KB gzip，不做路由 CSS 拆分 | **不建议照搬 / 冲突** | 首屏设计 §4「CSS 保持单一 styles.css」；§7 非目标「不做 CSS 关键/非关键拆分与路由级样式预取」 |
| 5 | 字体自托管 woff2 + preload + unicode-range 子集化 + `display=swap` | §4.1–4.2 | 未单列字体策略；样式走 `--bc-*` / `--canvas-*` token | **可借鉴** | AGENTS.md §7.5 技术栈与 token 体系；字体子集化与自托管不携带业务私有语义，符合通用层准入（AGENTS.md §3.1 通用层准入判据） |
| 6 | Hero 图 `fetchPriority=high` + `srcSet` + `decoding=async`；视频 `preload=none` + `muted` + `playsInline` + `loop` | §5.1、§5.2 | 重型运行时/媒体由所属 feature 按可见性/交互触发；canvas 域媒体队列后续实现 | **可借鉴** | AGENTS.md §7.6「重型运行时交互或可见性触发，禁止入口 `preload=auto`」；§7.8 媒体分类型队列与离屏暂停。媒体属性规范可直接落到域内组件 |
| 7 | 第三方 SDK 延迟 / consent 门控：Clerk 外链 async high；GTM/PostHog 动态挂载、`active:false` | §7.1、§7.3 | 非首屏全局 chunk（agent / auth-scene）首屏信号后挂载；feature 不感知加载策略 | **可借鉴** | 首屏设计 §1 不变量 5「非首屏全局 chunk 延后」；AGENTS.md §7.12 端口注入、IO 不出域。第三方脚本同样应走装配层门控，不进壳层入口 |
| 8 | i18n 按路由 JSON 高优 preload（root 95.7 KB + delta 73.6 KB 解码） | §1.5、§8.2 | 文案按域按需，启动门 2 个 chunk；缺 key 显示 key 字符串 | **部分借鉴** | 首屏设计 §3.1 文案按域按需；渐进加载文档 §2.1。higgsfield 单路由 JSON 体量偏大，不宜照搬体量；「按域/按路由取文案、不全量」的思路一致 |
| 9 | 静态资源 hash 文件名 + immutable 1 年；HTML `private, no-cache` | §8.1、§8.2 | 构建产物走 hash；HTML 壳与静态缓存口径在守卫/配置中固化 | **可借鉴（固化口径）** | AGENTS.md §7.6 hash 产物与 vendor 分组；首屏设计 §5 验收口径。可把「HTML no-cache、静态 immutable」写进守卫/构建配置，不靠惯例 |
| 10 | 内联 322 KB 路由 manifest + 52.8 KB 运行时 + 22.7 KB 媒体清单 | §2.4 | 路由/域/文案声明由 `route-paths` / `route-loaders` / `route-modules` 单一真源派生，不内联大清单 | **不建议照搬 / 冲突** | AGENTS.md §2.1「声明单一真源」；首屏设计 §1 不变量 6；§3.2 路由声明唯一入口。内联大清单与轻壳、声明派生方向相反 |
| 11 | `server-timing` 暴露 SSR 各段耗时（含 `ssr_waits` 3.29 s） | §1.1、§8.1 | 不做 SSR；性能用 manifest 闭包估算 + 浏览器 Performance 手工取证 | **不适用** | AGENTS.md §1.3 不做 RUM；§10 验证纪律。该口径仅作后续观测参考，不引入服务端计时依赖 |
| 12 | 无 `rel=prefetch`；预取全部走 modulepreload | §9 | 显式空闲预取队列 + 导航悬停/聚焦预取，与路由懒加载共用同一 Promise 与已解析组件缓存 | **冲突 / 不适用** | 首屏设计 §3.3、§3.4；渐进加载文档 §2.2。新项目的预取-渲染同实例机制是已定稿不变量，不以 modulepreload 替代 |
| 13 | 保留 Google Fonts 第三方 preconnect | §1.5、§4.2 | 依赖准入四问；基础包自托管方向 | **待裁定 / 倾向不照搬** | AGENTS.md §7.5 依赖准入四问「谁消费、为何不能手写、谁维护、静态成本」；§7.13 基础包无业务语义。若字体自托管，preconnect 应随第三方 CSS 一并移除并说明理由 |

---

## 12. 采用建议（按收益 / 成本排序）

> 每条给出预期收益、实现成本、是否需要改设计定稿或预算口径、建议落点（仅路径建议，不改代码）。

### 12.1 媒体加载属性规范（高收益 / 低成本）

- **预期收益**：首屏图片解码与下载不阻塞主线程；非首屏视频不抢带宽；与新 §7.8 媒体队列、可见性触发直接对齐。
- **实现成本**：低。在图片/视频组件上统一 `decoding="async"`、`loading` 按首屏/非首屏区分；视频固定 `preload="none" muted playsInline loop`；hero 图按需 `fetchPriority="high"`。
- **是否改定稿/预算**：不改。属 AGENTS.md §7.6、§7.8 既有约束的落地细化。
- **建议落点**：`web/src/features/canvas/`、`web/src/features/creation/` 等域内媒体组件；公共图片原语如需跨域复用，按 §7.13 进 `web/src/foundation/` 并走注入。

### 12.2 字体自托管 + 子集化 + preload（中收益 / 低成本）

- **预期收益**：首屏文字 FOUT 可控，字体不依赖第三方 CDN；子集化避免全字重下载。
- **实现成本**：低-中。补齐字体文件自托管、`@font-face`（`display=swap`、`unicode-range`）、`index.html` 按需 preload；度量补偿（`size-adjust`）按需评估。
- **是否改定稿/预算**：不改首屏预算口径；可在首屏设计文档 §4 补一条字体策略说明。
- **建议落点**：`web/src/styles.css` token 与字体面；`web/index.html` 字体 preload；字体资源放置目录按 `web/src/foundation/` 或静态资产约定。

### 12.3 第三方 / 非首屏全局 chunk 装配层门控（中收益 / 中成本）

- **预期收益**：首帧字节不被登录 SDK、分析、客服等抢占；与新「首屏信号后挂载」语义一致。
- **实现成本**：中。所有第三方脚本/非首屏宿主在 `app/` 装配层按 first-screen 信号与 consent 状态挂载；feature 域内不直接 `createElement` 第三方脚本。
- **是否改定稿/预算**：不改不变量；首屏设计 §1 不变量 5、§3.3 已覆盖，落地对齐即可。
- **建议落点**：`web/src/app/first-screen.ts`、`web/src/app/mount.ts`、`web/src/app/layout/`；第三方适配器按 §7.12 落 `app/` 或 `web/src/capabilities/`。

### 12.4 静态资源缓存口径固化（低收益 / 低成本）

- **预期收益**：二次访问命中 immutable 缓存；HTML 始终回源校验，避免陈旧壳。
- **实现成本**：低。在构建/静态服务配置与守卫中固化：HTML `private, no-cache`；带 hash 的 JS/CSS/字体 `public, max-age=31536000, immutable`；带内容哈希的文案 JSON 同样长缓存。
- **是否改定稿/预算**：不改业务设计；可补进守卫清单（AGENTS.md §6 守卫表）。
- **建议落点**：`web/scripts/guard.mjs` 对应检查项；静态资源服务/构建配置。

### 12.5 维持当前页只付当前页成本，拒绝全量 modulepreload（防回潮）

- **预期收益**：守住 `/` 181 KB gzip、`/canvas/:id` 292 KB gzip 的首屏预算；避免壳层一次性挂载数百 chunk。
- **实现成本**：低。评审时以 manifest 闭包核对首屏 chunk 清单；后台预取仍走空闲队列 + 慢网/saveData 跳过。
- **是否改定稿/预算**：不改。对照 higgsfield 198 个 low preload 的反例。
- **建议落点**：`web/src/app/routes/route-prefetch-core.ts`、`route-loaders.ts`、`route-modules.ts`；bundle-guard 闭包检查。

---

## 13. 不建议照搬项与冲突原因

| 项 | 冲突 / 风险 | 依据 |
| --- | --- | --- |
| **SSR / 流式 SSR 预渲染正文** | 新项目硬边界明确不做 SSR、不预渲染正文；不引入服务端渲染等待链路（higgsfield 现场 `ssr_waits` 采样 3.29 s） | AGENTS.md §1 硬边界第 3 条；首屏设计 §4 |
| **198 个 modulepreload 全量预取 + 大型框架 CSS** | 与「当前页只付当前页首屏成本」和首屏预算直接冲突；低优 preload 仍占铜线与带宽，且大型 chunk 会拉长可交互时间 | 首屏设计 §1 不变量 2、§5 预算；AGENTS.md §7.6 |
| **45 个外链 CSS / 路由级 CSS 拆分** | 新项目已定稿单一 `styles.css`（14 KB gzip），CSS 拆分收益低、复杂度高，列入非目标 | 首屏设计 §4、§7 非目标；渐进加载文档 §4 |
| **内联大路由 manifest / 媒体清单** | 与入口轻壳、声明单一真源、声明派生方向相反；应回到 `route-*` 声明与 codegen | AGENTS.md §2.1；首屏设计 §1 不变量 6、§3.2 |
| **入口 `preload="auto"` 自动加载重型媒体** | 新项目禁止入口自动加载重型运行时/媒体；视频必须 `preload="none"`，交互或可见性触发 | AGENTS.md §7.6、§7.8；首屏设计 §4 |
| **按行业惯例批量接入 RUM / 反爬 / 客服脚本** | 新项目不做 RUM；任何新依赖须过准入四问，不按竞品清单批量引入；第三方 IO 走装配层端口注入 | AGENTS.md §1.3、§7.5 依赖准入四问、§7.12 |
| **Google Fonts CDN 直引 / 保留无用 preconnect** | 新项目倾向自托管与基础包收敛；第三方连接须能回答「谁消费、为何不能手写、维护方、静态成本」，否则移除 | AGENTS.md §7.5、§7.13 |
| **服务端 `server-timing` 耗时链路** | 新项目无 SSR；不引入服务端计时依赖作为首屏指标 | AGENTS.md §1.3、§10 |

---

## 14. 参考链接清单

### 14.1 现场抓取对象

- 首页：`https://higgsfield.ai/`
- 公开应用页：`https://higgsfield.ai/ai-video`
- 登录页：`https://higgsfield.ai/auth/sign-in`
- PWA 清单：`https://higgsfield.ai/manifest.webmanifest`
- 静态资产域：`https://assets.higgsfield.ai/tanstack/assets/`
- 媒体域：`https://static-public-media.higgsfield.ai/cards/`、`https://static.higgsfield.ai/`
- i18n 域：`https://l10n.higgsfield.ai/`

### 14.2 公开技术栈佐证（仅作旁证，结论以现场抓取为准）

- Higgsfield 自身站点构建技能 README（写明 React 19 + TanStack Start SSR，单 Cloudflare Worker）：`http://raw.githubusercontent.com/higgsfield-ai/skills/main/higgsfield-websites/SKILL.md`
- TanStack Start 与 Next.js 对比说明：`https://mohitgoyal.in/blog/nextjs-vs-tanstack-start`
- TanStack Start 采用与定位（Lovable/Railway/Inngest 迁移背景）：`https://salaheddine-elfatimi.com/blog/next-js-vs-tanstack-start`

### 14.3 新项目对照文档

- `docs/design/gen2/frontend-first-screen-loading-2026-12-17.md`
- `docs/design/gen2/frontend-progressive-loading-and-prefetch-2026-12-17.md`
- `AGENTS.md`（§1 硬边界、§2.1 判据总则、§3.1 通用层准入、§6 守卫、§7.5 技术栈与依赖准入、§7.6 资源加载、§7.8 画布媒体、§7.12/§7.13 域包与基础包、§10 验证纪律）
