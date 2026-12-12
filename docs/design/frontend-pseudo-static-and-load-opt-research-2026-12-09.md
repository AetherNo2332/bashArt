# 前端「伪静态 / 预渲染 / 静态化」加载优化专项调研（2026-12-09）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中的构建体积、模块数与耗时是当日实测快照，随依赖变化漂移，动工前需重测。
> 结论方向（部署层缓存/CDN 优先于伪静态）不受前端分层变化影响。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 调研对象：用户诉求「当前前端有没有做伪静态等优化的可能性，www.zzai.app/canvas 加载很快」。  
> 结论先行：**不要把“伪静态”当成首屏性能技术。** 对本项目这类登录后强交互工作台，真正可决策的是「部署层缓存/CDN/压缩 + history fallback」和「应用层资源失败恢复 + /welcome 去阻塞」。主工作台做预渲染/SSR/SEO 静态兜底是低 ROI 甚至负收益。

---

## 0. 证据口径与边界

| 类别 | 本次复核证据 | 说明 |
| --- | --- | --- |
| 本项目源码 | `web/index.html:1-75`、`web/vite.config.ts:47-88`、`web/src/router.tsx:125-324`、`web/src/lib/chunk-recovery.ts:1-43` 等 | 仅读取，未修改任何生产/测试代码。 |
| 本地构建 | 用仓库本地 `node_modules/vite/bin/vite.js` 试构建到 `/tmp/canvas-pseudo-static-check`，输出含 `vendor-react-BmrUusD9.js`、`canvas-previs-workbench-Ccod45xQ.js` 等内容 hash 文件名；构建成功、临时目录已删除 | 证明 `vite build` 产物已带内容 hash，可直接支持部署层长缓存。未写入仓库 `dist/`。 |
| zzai 线上 | `curl -sS -D - https://www.zzai.app/canvas`：HTTP 200、`Server: nginx`、`cache-control: no-cache`、`vary: Accept-Language`、`x-robots-tag: noindex, follow`、`cache-version: b688…`；原始 HTML 11,406 B，`<div id="root"></div>` 出现在偏移 10,779，前面无预渲染正文；7 个 `defer` JS + 2 个 CSS，均为 `/static/(js|css)/<name>.<hash>.<ext>` | 见 §2 完整取证。 |
| zzai 资源测量 | 三次 `/canvas` TTFB：0.263s / 0.254s / 0.293s；9 个首屏 JS/CSS 原始下载合计 10,379,120 B（JS 9,243,550 B，CSS 1,135,570 B）；带 `Accept-Encoding: br` 请求时样本未返回 `Content-Encoding`，静态资源 `cache-control: max-age=604800` | “快”不是因为正文预渲染，也不是因为首屏资源绝对体积小。 |
| 部署边界 | 仓库内 `nginx.conf` / Docker 配置不作为生产配置依据；实际入口可能是云 CDN/负载均衡或自管反代 | 本文只给**部署方配置建议**，不推断具体厂商与证书/TLS 细节，也不新增仓库内部署配置。 |

---

## 1. 概念辨析与逐条裁决

| # | 被混称的概念 | 它实际做什么 | 对本项目裁决 | 关键理由与证据 | 归属层 |
| --- | --- | --- | --- | --- | --- |
| 1 | nginx `try_files` rewrite 到 `index.html`（URL 伪静态） | 深链请求统一回 SPA 入口，由浏览器 History API 还原路由 | **适用，但只是正确性配置，不是加载性能优化** | `createBrowserRouter`（`web/src/router.tsx:125`）与 `/canvas/:id`（`web/src/router.tsx:255-262`）依赖 history fallback；若线上深链刷新正常则已具备，若不正常是 404 修复而非性能项目 | 部署层 |
| 2 | 构建期预渲染 HTML（vite-ssg / react-snap / prerender-spa-plugin） | 构建时用无头浏览器/渲染器生成静态 HTML 字符串 | **主工作台不适用；`/welcome` 有条件适用；`/docs` 不需要** | canvas 强交互且受登录态与功能开关控制（`web/src/router.tsx:93-105,254-262`），预渲染骨架无法提供可用首屏；`/welcome` 是独立入口（`web/src/main.tsx:15-19`）且当前先等可用性 API（`web/src/welcome-application.tsx:8-14`）；`/docs` 已是独立 Next.js 站（`docs/package.json:7-10`） | 应用层/构建层，条件性 |
| 3 | SSR / 流式渲染 | 服务端执行 React 并输出/流式下发 HTML | **不适用** | 应用状态来自登录态、外观 API、localStorage 与客户端 store；SSR 会复制状态链路并引入节点/流式基础设施，换来的是登录后工作台几乎无 SEO/首屏正文收益（`web/src/services/appearance-bootstrap.ts:29-43`、`web/src/stores/use-appearance-store.ts:128-161`） | 架构层，不建议 |
| 4 | 静态资源 CDN + hash 文件名 + 强缓存 | 带 hash 的 JS/CSS 长期缓存，HTML 保持不缓存 | **适用，部署层高 ROI** | 本地构建已验证产物带 hash；zzai 静态资源 `max-age=604800`，HTML `no-cache`。本项目可将 `/assets/*` 设为 `public, max-age=31536000, immutable`，HTML `no-cache`（`web/vite.config.ts:47-88`） | 部署层，高优先级 |
| 5 | 服务端注入 meta/OG + SEO 静态兜底文档 | 按 host/路径输出静态 SEO 内容与社交预览，React mount 后隐藏 | **有条件适用：仅公开落地页/营销 host；主工作台不需要** | 本项目首屏 `title` 是「正在加载」、description 泛化（`web/index.html:6,10`），OG/品牌 meta 由客户端在外观解析后写入（`web/src/stores/use-appearance-store.ts:128-161`）；canvas 登录后无 SEO 价值。zzai `/canvas` 自身也是 `noindex,follow`，其静态兜底是给 gallery/api/news 等其他 host | 部署层/应用层，条件性 |

### 1.1 为什么主工作台不该做预渲染

- `/canvas`、`/canvas/:id` 都在 `RequireAuth` 下（`web/src/router.tsx:254-262`），内容强依赖用户项目数据、登录态、外观与功能开关（`web/src/router.tsx:93-105`）。
- 预渲染只能输出一个与用户无关的骨架；它既不能让画布可交互，也不能减少恢复登录态之后的数据请求。
- 预渲染 HTML 与 `createRoot`（`web/src/application.tsx` 末尾）还需 hydration 对齐，增加闪烁/错配风险；现有内联 critical CSS 已用黑底与发丝进度条消除空白闪屏（`web/index.html:11-69`）。
- `/docs` 已由 Next.js Fumadocs 独立承担（`docs/package.json:7-10`），不应把文档站需求倒灌进 SPA 主壳。

### 1.2 `/welcome` 的例外

`/welcome` 是公开入口但仍由 `getWelcomeAvailability()` 决定是否渲染（`web/src/welcome-application.tsx:8-14`）。它具备「静态首屏有价值」的条件：独立 CSS（`web/src/pages/welcome/index.tsx:13-15`）、首帧海报已带 `fetchPriority="high"`（`web/src/pages/welcome/index.tsx:146`）。因此：

- **值得做的不是给整个 SPA 上 SSG**，而是让首屏不等待可用性 API：先渲染静态 hero，API 结果回来后再决定保留或跳转。
- 若产品明确要求搜索收录/分享卡片，再做独立静态 `welcome.html` 或部署层 meta 注入；不要在主 `#root` 塞 SEO 文档。

---

## 2. zzai `/canvas` “快”的真实归因

### 2.1 它不是 SSR / SSG / 预渲染正文

- 原始 HTML 仅 11,406 B，`<div id="root"></div>` 位于偏移 10,779，之后直接 `</body></html>`；此前是 meta、主题脚本、统计脚本、内联 CSS 与资源重试脚本，**没有 canvas 正文**。
- 资源形态是 `/static/js/index.d0af1adc5d.js` 等 hash 文件与内联 `data-rsbuild-assets-retry` 脚本，指向 **rsbuild** 而非 Vite。
- `/canvas` 响应头含 `x-robots-tag: noindex, follow`，HTML 中 `name="robots" content="noindex,follow"`；本次 `/canvas` 未发现实际 `id="gallery-document"` / `id="api-site-document"` / `id="ai-radar-seo-fallback"` 节点，只发现对应隐藏 CSS 规则与按 host 读取 `meta[name="new-api-site"]` 的脚本。也就是说：SEO 静态兜底是其他公开站点的能力，**不是 canvas 快的证据**。

### 2.2 它真正做对的事

| 因素 | 本次证据 | 对“快”的可能贡献 |
| --- | --- | --- |
| HTML TTFB | 0.254–0.293s（境外节点直连样本） | 直接决定空白到开始下载资源的等待，贡献明确。 |
| 7 个 JS + 2 个 CSS 全部 `defer`/独立 hash chunk | `vendor-tanstack`、`vendor-ui-primitives`、`lib-react`、3 个数字 chunk、`index` | 并行下载、拆分 vendor，减少串行阻塞；但入口 JS 原始总量约 8.8 MiB，并非“极致小包”。 |
| 静态资源长缓存 | 9 个样本均 `cache-control: max-age=604800` | 复访收益大；首访收益来自 CDN/网络而非缓存本身。 |
| 资源失败换域重试 | 内联 `[@rsbuild/plugin-assets-retry]` 脚本，覆盖 `link/script/img`，最多 2 次、500ms 延迟（主 agent 侦察） | 弱网/单域抖动时降低白屏概率，属于稳定性而非加速。 |
| paint 前主题脚本 | 读 cookie `vite-ui-theme` 设置 dark/light class | 避免闪白，改善体感。 |
| host 分流 meta/SEO | `new-api-site=gallery|api|news` 判定 + 隐藏规则 | 对公开站点有效，对 `/canvas` 无加速作用。 |

### 2.3 不能从案例推导出的结论

- 未看到 CDN 厂商头（只有 `Server: nginx`），不能断言“上了某 CDN 所以快”；也不能据仓库内 `nginx.conf` 反推其部署。
- 首屏 9 个静态资源原始合计 **10.38 MB**，样本未返回 br/gzip 编码；所以“zzai 因体积极小而快”不成立。
- 本次没有 LCP/INP/FCP 的分位数据；“感觉快”可能只是 HTML 响应快 + 首屏背景/主题稳定，并不等于画布可交互快。

### 2.4 与本项目对照

| 项目 | zzai | 本项目状态 | 结论 |
| --- | --- | --- | --- |
| 空壳 SPA + 客户端渲染 | 是 | `web/index.html:72-73` 同样空壳 | 不是差距项；不要为“学 zzai”而预渲染。 |
| 路由/模块拆分 | rsbuild 多 vendor chunk | `web/src/router.tsx:125-324`、`web/src/routes/workspace-route-modules.ts:5-8,51`、`web/src/lib/preloadable-lazy.ts:9-30,33-49` | 已做且更细（路由级 preloadableLazy + idle 预取）。 |
| i18n 按语言 chunk | 未见证据 | `web/src/i18n/index.ts:17,42`、`web/src/main.tsx:11-13` | 本项目已做，不重复建议。 |
| canvas 弹窗懒加载 | 未见证据 | `web/src/pages/canvas/project.tsx:208,305,309` | 本项目已做，不重复建议。 |
| 主题不闪白 | cookie + paint 前脚本 | `web/index.html:2,11-69`，外观解析后再写 meta/favicon（`web/src/stores/use-appearance-store.ts:128-161`） | 已覆盖首屏；差异只在品牌中性策略。 |
| 静态资源失败重试 | 有，含换域能力 | 仅 `vite:preloadError` + 整页刷新（`web/src/lib/chunk-recovery.ts:5-7,19-43`） | **真实可补项**，见 §3.2。 |
| 静态资源长缓存 | `max-age=604800` | 产物已带 hash，缓存策略属部署层 | **部署层高 ROI**，见 §3.1。 |

---

## 3. 可落地机会（按 ROI 排序）

> 分层标记：**【部署层】**=只给部署方建议，不改仓库配置；**【应用层】**=可在 web 代码实现，本次仅调研不施工。

| 排序 | 机会 | 层级 | 证据 | 预期收益 | 风险 / 止损 | 裁决 |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | hash 静态资源长缓存 + 压缩 + HTML `no-cache` | 【部署层】 | 本地构建产物带 hash；`web/vite.config.ts:47-88`；zzai 静态资源 `max-age=604800`、HTML `no-cache` | 高：复访近乎零静态请求；首访减少传输（br/gzip）。 | HTML 若被长缓存会导致入口陈旧；上线前验证 hash 变更与 `Vary: Accept-Encoding`。灰度按 `/assets/*` 路径单独放量。 | 立即建议部署方执行 |
| 2 | 资源失败恢复补齐 CSS / 静态资源 | 【应用层 + 部署层】 | `web/src/lib/chunk-recovery.ts:5-7` 只监听 `vite:preloadError`；`web/src/main.tsx:8` 安装；`web/src/pages/route-error.tsx:42` 仅手动刷新；zzai 内联脚本覆盖 `link/script/img` | 中高：发布后旧 HTML + 新 chunk 混存、单域抖动时避免白屏/样式丢失。 | 刷新循环；CSS 失败后整页重载可能放大流量。必须保留 query marker + `sessionStorage` 一次性守卫（`web/src/lib/chunk-recovery.ts:19-38`），每资源/每会话限一次；换域重试仅在部署方提供镜像域时启用。 | 有条件落地，先补监控 |
| 3 | `/welcome` 首屏去 API 阻塞 | 【应用层】 | `web/src/welcome-application.tsx:8-14` 在 render 前 `await getWelcomeAvailability()`；`web/src/pages/welcome/index.tsx:13-15,146` 已有独立 CSS 与高优先级海报 | 中：公开入口少一个 RTT 链路，LCP 文本/海报更早。 | 关闭 welcome 的实例会短暂展示 hero 后跳转；用轻量 fallback 文案与 `replace` 处理，并保留 API 失败兜底。 | 建议列入下一批 |
| 4 | 按实际 origin 增加 preconnect / dns-prefetch / priority hints | 【部署层 + 应用层】 | `web/index.html:3-9` 无 preconnect/dns-prefetch；API 外观来自运行时（`web/src/services/appearance-bootstrap.ts:29-43`）；welcome 海报已用 `fetchPriority="high"`（`web/src/pages/welcome/index.tsx:146`） | 中低：仅当静态资源/API 为跨域且握手占比高时有效。 | 硬编码错误 host 会浪费连接；不要在 `index.html` 写死未知 API 域名。由部署层针对已确认的 CDN 域注入，或用运行时配置条件注入。 | 有条件，先测量再上 |
| 5 | 服务端 meta/OG 注入（仅公开页） | 【部署层 + 应用层】 | `web/index.html:6,10` 首屏 meta 泛化；客户端在 `web/src/stores/use-appearance-store.ts:128-161` 更新 OG/title/canonical | 中（分享/SEO），低（加载速度）：爬虫与社交抓取不需要执行 JS。 | 品牌中性首屏约定（`web/index.html:7-9`）不能被静态品牌 meta 破坏；canvas 应像 zzai 一样 `noindex`。只对 `/welcome` 等公开路径启用。 | 条件性，不作为性能项目 |
| 6 | 响应头带构建版本 / cache-version | 【部署层】 | `web/vite.config.ts:8-11` 已有版本、commit、buildTime 定义；zzai 有 `cache-version` 头 | 低：提升排障与灰度回滚效率。 | 无架构风险；需与部署方约定来源。 | 可选运维项 |

### 3.1 部署方配置建议（不写入仓库）

```text
# 仅对带内容 hash 的产物路径（本项目构建已验证为 /assets/*）
Cache-Control: public, max-age=31536000, immutable
Vary: Accept-Encoding
Content-Encoding: br（或 gzip，按客户端协商）

# HTML 入口
Cache-Control: no-cache
Vary: Accept-Encoding[, Accept-Language 仅当服务端确实按语言注入内容时]

# SPA 深链
try_files $uri $uri/ /index.html;   # 或云 CDN/ALB 的等价 history fallback
```

- 不要对 `index.html` 设长缓存；hash 资源才能 `immutable`。
- 若部署方使用多静态域镜像，才启用应用层换域重试；否则保持现有整页恢复策略，仅扩展错误捕获面。
- 仓库内 `nginx.conf` / Docker 文件不作为生产依据，上述内容只作为部署方能力清单。

### 3.2 资源失败恢复的现状与扩展边界

`installChunkRecovery()` 在 `web/src/main.tsx:8` 调用，实现位于 `web/src/lib/chunk-recovery.ts`：

1. `web/src/lib/chunk-recovery.ts:5-7`：只监听 Vite 的 `vite:preloadError`。
2. `web/src/lib/chunk-recovery.ts:19-38`：首次失败时写 query marker `__chunk_recovery`，并用 `sessionStorage` 防循环，然后 `location.replace` 刷新入口。
3. `web/src/lib/chunk-recovery.ts:40-43`：第二次失败不再阻止默认行为，交给路由错误边界；`web/src/pages/route-error.tsx:42` 提供手动重试按钮。

**结论：JS chunk 恢复已覆盖，CSS/`<link>`/`<img>` 未覆盖；也没有 zzai 式换域重试。** 扩展时应在 `index.html` 头部尽早注册 capture 阶段 `error` 监听（必须早于 Vite 注入的 `<link rel=stylesheet>` / `<script type=module>` 被解析），复用现有 marker + sessionStorage 守卫；不要把它做成无限重试。

---

## 4. 明确不建议做的事

| 不建议项 | 为什么 | 何时重新评估 |
| --- | --- | --- |
| 给 SPA 主壳上 `vite-ssg` / `react-snap` / `prerender-spa-plugin` | canvas 登录后强交互、依赖用户态；预渲染正文不可用，只增加构建复杂度与 hydration 风险（`web/src/router.tsx:93-105,254-262`）。 | 出现明确公开且内容静态的入口，且 SEO/分享是硬指标。 |
| 把 SSR / 流式渲染引入 canvas 工作区 | 与客户端外观/登录态/localStorage 状态链重复，基础设施成本高，收益几乎只有“骨架更早”。 | 产品形态变成公开内容站或需要服务端个性化正文。 |
| 在 `#root` 内放 SEO 静态兜底文档再靠 React mount 隐藏 | 当前 `#root` 空壳 + 内联进度条已稳定（`web/index.html:26-69,72`）；塞文档会引入闪烁/选择器耦合，对登录后工作台无收益。 | 有独立公开 host 且需要无 JS 内容时，单独做静态页，不改主壳。 |
| 把 `try_files` rewrite 包装成“加载性能专项” | 它只解决深链 404，是 SPA 标配正确性配置；不减少任何字节或 RTT。 | 仅作为上线检查项验收。 |
| 照搬 zzai 的 rsbuild assets-retry 插件或硬编码备用域名 | 本项目是 Vite；无镜像域名证据时换域重试无效，且会引入循环刷新风险。 | 部署方明确提供同源镜像/CDN 域并给出失败率数据。 |
| 在 `index.html` 硬编码 API / CDN host 的 preconnect | API 基址与品牌外观运行时解析（`web/src/services/appearance-bootstrap.ts:29-43`），写死会连错域或浪费连接。 | 先用 RUM/Performance API 确认跨域握手占比与稳定域名。 |
| 重新打开 `includeDependenciesRecursively` 或合并 vendor group | 会把无关页面拖进入口 modulepreload 图，抵消既有拆分收益（`web/vite.config.ts:51-84`）。 | 有明确瀑布图证据证明合并收益大于副作用。 |
| 为 `/docs` 再做 SPA 预渲染 | 已是独立 Next.js/Fumadocs 站（`docs/package.json:7-10`）。 | 无。 |

---

## 5. 分批建议与验收

| 批次 | 动作 | 执行方 | 验收信号 |
| --- | --- | --- | --- |
| P0（无代码） | 校验深链 history fallback；对 `/assets/*` 开 `immutable` 长缓存与 br/gzip；HTML `no-cache`；可选版本响应头 | 部署方 | `curl -I` 看到 hash 资源长缓存、HTML `no-cache`；刷新 `/canvas/<id>` 返回 200 且 SPA 正常挂载。 |
| P1（小改动，需评审） | 扩展资源失败捕获到 CSS/script，保留一次性守卫；`/welcome` 去掉 render 前 API 阻塞 | 前端 | 注入失败资源后能恢复且不循环；welcome 首屏文本/海报不再等可用性 API；chunk error rate 与 reload rate 不升。 |
| P2（条件性） | 公开落地页服务端 meta/OG 或独立静态页；按实测添加 preconnect；有镜像域才做换域重试 | 产品 + 前端 + 部署方 | 分享预览有正确 OG；RUM 显示跨域握手为瓶颈；重试失败率下降而非刷新率上升。 |
| 持续 | 用 P75 LCP/INP、TTFB、入口 JS/CSS 传输字节、资源失败率做前后对比 | 全员 | 任何改动以分位数而非单次体感判定；无数据不扩大范围。 |

## 6. 风险与止损

1. **缓存误配**：一旦 HTML 被长缓存，用户会卡在旧入口。止损：只灰度 `/assets/*`，HTML 保持 `no-cache`，保留版本号响应头便于回滚。
2. **恢复循环**：资源失败后刷新若再次命中同一错误会无限重载。止损：query marker + `sessionStorage` 一次性守卫（`web/src/lib/chunk-recovery.ts:19-38`），每资源/每会话限一次，超过阈值落到现有 `RouteErrorPage`。
3. **SEO 与品牌中性冲突**：静态 meta 可能固化旧品牌，破坏 `web/index.html:7-9` 的中性首屏约定。止损：只对公开路径启用，且由外观配置生成，不写死品牌。
4. **/welcome 提前展示**：关闭 welcome 的实例可能短暂看到 hero。止损：先渲染轻量静态骨架，API 返回后 `replace('/')`；保留失败态。
5. **案例误读**：zzai 的快来自 TTFB、拆分、缓存与稳定性组合，不是预渲染；后续若再提“伪静态”，先对照 §1 裁决表定位到底是哪一层问题。

---

## 附：核心证据命令（可复核）

```bash
curl -sS -D - -o /dev/null https://www.zzai.app/canvas
curl -sS https://www.zzai.app/canvas | grep -o -E '<script[^>]*src="[^"]+"|rel="stylesheet"|id="root"|name="robots"[^>]*'
for u in /static/js/index.d0af1adc5d.js /static/css/index.b99159f6a3.css; do
  curl -sS -D - -o /dev/null -H 'Accept-Encoding: br' "https://www.zzai.app$u"
done
```

> 本文仅调研与决策建议；未修改生产代码、测试代码、其他 design 文档或部署配置。
