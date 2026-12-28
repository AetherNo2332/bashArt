# 全新项目前端施工单（greenfield）

> **本文性质**：这是**全新项目**的前端施工单，描述"从零开始应该怎么做"。**不是在当前仓库上重构，不是迁移清单，不是对老项目的改造计划。**
>
> **必须明确的边界**：重新开发最多**侦察老项目的功能实现与错误实现方法**——即"哪些功能要做"和"哪些做法会出事"，作为需求与避坑素材。**老项目代码只读，不修改、不迁移、不兼容、不双写、不在其上做任何施工。** 本文出现的所有老项目路径与行号都是**侦察证据**，不是待办清单。
>
> **标记约定**：`【老项目·侦察】` = 从老项目提取的功能事实或错误做法（附路径行号，只读）；`【新项目·施工】` = 新项目从第一天就要做对的规则 / 目录 / 时序 / 检查；`【已裁决】` = 用户已拍板、按此执行，不再讨论（见 §9）；`【默认裁决】` = 已给出结论、按此执行，除非用户另行指示。
>
> **文档关系**：
> ① 后端目标态参考 `canvas2/` 与 `domain-package-discipline-2026-12-14.md`（bashart PR12 那一组，**只读参考其设计思想，不改其代码**）；
> ② 老项目架构现状见 `docs/design/architecture-current-state-2026-12-11.md`；
> ③ 加载/缓存的历史实测见 `frontend-*-2026-12-09.md` 系列（数字已过时，只取结论方向）；
> ④ 本文只管新项目前端；后端合同由新项目后端侧定义，前端只读引用。
>
> **关联施工说明**：canvas2 模块本地开发见 `canvas2/09-frontend-local-development.md`，同样遵循"新项目从零建、老项目只读侦察"。

---

## 0. 一句话

**新项目前端从第一天就要把「按能力切分的静态装配 + 单一协议面 + 稳定 HTML 壳 + 渐进加载」当作地基，不复制老项目「页面 / 组件 / store 里长出依赖并集」的形态。**

侦察老项目得到的公式（只用于避坑，不是要修的清单）：

```
一张能装下任何东西的表（页面目录 / 巨型组件 / 全局 store / 万能依赖清单）
  + 没有导出面与方向约束
  + 每次只加"一个很小的依赖、一个很方便的全局状态"
= 半年后首屏拉 6 种语言、几十个重型引擎、多套 UI 体系
```

**新项目的纪律**：给"加"装上阻力——让它在类型检查、构建体积或静态守卫里失败，而不是靠提醒。因为是从零建，这些约束一开始就是默认状态，不需要"整改期"。

---

## 1. 范围

### 1.1 做

| # | 范围 | 交付物 |
| --- | --- | --- |
| 1 | 启动壳与资源模型 | 唯一稳定 `index.html`；hash 产物；分级加载时序；失败恢复；部署层合同 |
| 2 | 技术栈单一化 | 每个能力一个选择；依赖准入四问与体积预算；建立新项目依赖台账 |
| 3 | i18n 从零建立 | 源语言单一、文案按模块共置、key 类型化、按语言/区域懒加载、CI 门禁 |
| 4 | 前端分层与守卫 | 依赖方向、features 边界、门面、从零建立的体积与方向基线 |
| 5 | canvas2 模块合同 | 三门面接入、Command 写形状、视觉边本地、提交走 task、订阅走 Changes |
| 6 | 分批施工与验收 | P0–P5，每批以类型检查 / 窄测试 / build / 守卫 / 体积对比收尾 |

### 1.2 不做（边界声明）

- **不对老项目做任何施工**：不重构、不迁移、不兼容、不双写、不删除老文件、不改老配置。老项目只作为功能清单与反面案例的只读素材。
- 不在老项目目录里新建"新项目代码"；新项目独立代码库 / 独立目录，写集与老项目完全隔离。
- 不做 SSR / SSG / 预渲染正文：工作台登录后强交互，预渲染只增加 hydration 风险（裁决依据见 `frontend-pseudo-static-and-load-opt-research-2026-12-09.md` §1、§4）。
- **不做 E2E / RUM**：项目尚未开发，没有真实页面与稳定路由可测；引入浏览器自动化只会制造假证据。加载时序用 Performance API / Network 手工取证，功能验收用窄测试与契约测试（见 §8、§9）。
- 不写兼容层：新项目没有存量，不设计旧字段 / 旧 API / 旧文案 key 的 shim。
- 不为"统一风格"引入与能力无关的依赖；不把文档站需求倒灌进 SPA 主壳。

### 1.3 与老项目 PR12 文档组的关系（只读参考）

| 老项目文档 | 新项目取用什么 | 不取用什么 |
| --- | --- | --- |
| `canvas2/01-module-map.md` | 字段级真源、边=投影、三门面、端口思想 | 具体 Go 包路径、`backend/internal/...` 的实现细节 |
| `canvas2/04-connection-projection.md` | 视觉边只在前端、不入库、导出不含 | 老项目 connection 包的历史格式与迁移分支 |
| `canvas2/05-facades-and-consumers.md` | `Command` 写形状、三个操作面同级、`ref1..N` 归一在画布、提交映射在生成侧 | Agent 暴露层的暂缓结论照搬（新项目按"形状先定、实现后接"接入） |
| `domain-package-discipline-2026-12-14.md` | "一张能装下任何依赖的表必然被填满"的纪律、门面/端口/装配分层 | 老项目 path 与行号、老目录名 |
| `architecture-current-state-*` / `frontend-*` 历史文档 | 功能清单、性能陷阱、错误形态 | 把它们当新项目的待办或基线 |

**一句话**：PR12 是**思想参考**，不是施工对象；新项目按自己的目录、合同与守卫从零建。

---

## 2. 【老项目·侦察】功能参考与错误做法避坑

> 本节所有证据**只读**，用于回答"哪些功能要有"和"哪些做法会出事"。第 3 列是新项目的做法，不是对老项目的修改动作。

### 2.1 技术栈：同一能力多个实现并存（错误做法）

| 能力 | 【老项目·侦察】证据 | 后果（避坑） | 【新项目·施工】 |
| --- | --- | --- | --- |
| UI 体系 | `web/package.json:23,56,75,84,87,91`：`antd@6` + `@ant-design/x` + `radix-ui` + `shadcn`（CLI 包进了 dependencies）+ `tailwindcss@4` + `tw-animate-css`；老项目实际引用规模：antd 374 文件、Radix 10 文件、`components/ui/*` 246 文件 | 一个按钮四种写法；主题覆盖散落成多处全局样式覆盖；新组件不知道继承哪套 | §3.2：从零只引入**一套**基础体系，另一族根本不装 |
| 富文本 / 代码编辑 | `web/package.json:43-54,24`：`@tiptap/*` 九件套 + `@uiw/react-codemirror` + `@codemirror/lang-json` | 两套编辑协议、两套快捷键与粘贴语义 | §3.2：按字段类型分派，富文本 = tiptap，代码/JSON = CodeMirror |
| 画布渲染 | `web/package.json:27,38-39,67,73-74,88-90`：`@excalidraw/excalidraw` + `pixi.js@6.5.10` + `pixi-live2d-display` + `three`/`@react-three/fiber`/`drei` + `leafer-ui` + `tldraw` | 多套渲染栈共存，任一进入首屏 modulepreload 都拖垮冷启动 | §3.2：通用画布内核不依赖引擎；引擎按场景懒加载独立 chunk |
| 媒体运行时 | `web/package.json:28-30,37`：`@ffmpeg/*` + `@mediapipe/tasks-vision` | WASM/模型按需加载边界不清，容易在画布入口被拉起 | §4.3：重型运行时一律交互触发 |
| 图标 | `web/package.json:22,36,69`：`@ant-design/icons` + `@lobehub/icons` + `lucide-react` | 同一语义三种图形语言 | §3.2：单一图标集（lucide） |
| 本地状态 | `web/src/stores/` 多 store + `localforage` + `idb`（`package.json:65,68`） | 缓存语义、scope 隔离与"本地已存 ≠ 服务端已存"靠约定维持 | §3.2：服务端态归 Query，UI 态归 Zustand，大对象归 localforage，三者不互换 |

### 2.2 资源：HTML 壳方向对了，加载时序仍是串行链

| 【老项目·侦察】证据 | 老项目事实 | 【新项目·施工】 |
| --- | --- | --- |
| `web/index.html:2-75` | 空壳 + 内联 critical CSS + `<div id="root">` + 单 `<script type="module">`，无预渲染正文 | §4.1：**新项目直接采用这个形态**并从前一天就冻结为唯一稳定入口 |
| `web/src/main.tsx:29-42` | `await i18nReady` 后才 import 应用 / welcome；welcome API 在 chunk 求值后才发出 | §4.3：字节下载与 API 提前，模块求值仍在 gate 后 |
| `web/src/routes/workspace-route-modules.ts:30-52,73-105` | 进工作区即 idle 预取 11 个侧栏页；深链 `/canvas/:id` 已单独 warm 本路由 | §4.3：当前路由优先，非当前路由延后或按画布态取消 |
| `web/src/lib/chunk-recovery.ts:5-7,19-43`（经 `frontend-pseudo-static-and-load-opt-research-2026-12-09.md` §3.2 复核） | 只监听 `vite:preloadError`，覆盖 JS chunk；CSS / `<link>` / `<img>` 未覆盖 | §4.4：新项目一开始就扩大捕获面，保留一次性守卫 |
| `web/vite.config.ts:47-88` | hash 产物、vendor 分组、`includeDependenciesRecursively:false` | §4.2：新项目默认采用该配置形态，不设递归合并 vendor group |
| `frontend-pseudo-static-*` §3.1 | 仓库内 `nginx.conf` / Docker 不作为生产依据；实际入口是 CDN/LB 或自管反代 | §4.5：只给部署层能力清单，不在新项目里假设具体厂商配置 |

### 2.3 i18n：按语言拆块方向对了，模型本身没收敛

| 【老项目·侦察】证据 | 老项目事实 | 【新项目·施工】 |
| --- | --- | --- |
| `web/src/i18n/resources.ts:9-21` | 6 语言各自动态 chunk，启动只加载当前语言——方向正确 | §5：进一步做到"当前语言 × 当前区域" |
| `web/src/i18n/index.ts:20-27` | `fallbackLng:false`；缺 key 直接显示 key 字符串；`initAsync:false` 保持 `t()` 同步 | §5：保留 false 与同步 `t()`，但把缺 key 拦截在构建期 CI |
| `web/src/i18n/index.ts:55-62` | `switchLocale()` 保存后整页 reload，理由是模块加载期 / 缓存文案会新旧混排 | §5 / §9-①（**已裁决**）：新项目从第一天禁止模块级 `translate()`，语言切换**无 reload**，文案渲染期求值、页面状态保留 |
| `web/src/i18n/areas.ts:1-27` | 区域目录 `canvasA/B/C` 无语义，TEST-ONLY 聚合禁止生产 import | §5：按业务域命名，生产按模块共置，测试聚合只作门禁 |
| `web/src/components/canvas/canvas-node-text-detection.ts:6-8`（经 `frontend-load-opt-remaining-2026-12-09.md` §2 复核） | 模块顶层 `translate()` 固化 key，是入口 gate 无法取消的根因 | §5：lint 门禁从第一行代码起就禁止该写法 |
| `web/src/i18n/locales.ts:14` | `DEFAULT_LOCALE="zh-CN"` 同时被当"默认语言"和"源语言" | §5：明确为**源语言常量**，不是运行时 fallback |

### 2.4 分层：方向守卫有用，但缺少 features 之间的边

| 【老项目·侦察】证据 | 老项目事实 | 【新项目·施工】 |
| --- | --- | --- |
| `web/scripts/architecture-guard.mjs:17-21` | 只守三条方向规则；存量冻结在 baseline，只降不升 | §6.3 / §6.7：新项目用门面边/端口边判定取代粗方向规则，阻力清单零豁免 |
| `web/src/lib/canvas/`（审计称 266 文件 / 34426 行，见 `frontend-capability-package-audit-2026-12-08.md` §0） | 是**业务域包**不是能力包，被误判成可抽公共能力 | §6：features 内部自持，不冒充 shared |
| 同文档 §3.1 | 后端已下发 `BudgetsView`，SDK 有 `AgentBudgets`，前端零处消费、5 处硬编码 `maxCredits/maxSteps` | §6.4：唯一读取口径 + 协议下发即事实源，新项目禁止另写一份常量 |
| `web/src/components/agent/agent-panel.tsx` + `services/agent/panel-config.ts` | 公共面板收口一套，画布/短剧/平台经适配器声明 | §6.5：新项目保留"一套完整 UI + 多适配器"的形态，不复制消息列表/输入器/历史/队列 |

---

## 3. 【新项目·施工】技术栈裁决

### 3.1 依赖准入四问（从第一天就生效）

| 问题 | 通过条件 |
| --- | --- |
| 谁消费？ | 真实复用且不携带任一 feature 的私有语义，或是全应用不可手写的基础设施（React / Router / Query / Zustand）；消费方个数是这条性质的可检查证据，不是门槛数字 |
| 为什么不能手写？ | 手写成本高且有正确性风险（日期、加密、编辑器内核、媒体解析） |
| 谁维护？ | 有明确上游与升级路径；CLI 不进 `dependencies` |
| 静态成本？ | 不进入首屏 modulepreload 图；体积增量写入基线并接受预算红线 |

**门禁**：入口 JS/CSS 传输字节与依赖数量写入基线，**只收紧不放宽**；新增依赖必须同批提交台账条目与体积对比，否则 CI 失败。新项目第一版基线就是"当前依赖清单 + 实测体积"，不是从老项目继承的豁免表。

### 3.2 UI 体系：Radix + shadcn（已裁决，含后台）

**【已裁决·2026-12-14】新项目全栈统一采用 Radix + shadcn（代码所有权路线）：工作台与高密度后台管理页面一律使用，不引入 Ant Design，也没有"后台切 AntD"的例外。** 后台的表格 / 表单由 TanStack Table + react-hook-form + zod 补齐（见组合方案），不因后台场景引入第二套体系。

| 维度 | Ant Design | Radix + shadcn | 新项目取舍理由 |
| --- | --- | --- | --- |
| 根本哲学 | 成品组件库：开箱即用，DOM/CSS 是上游黑盒 | 原语 + 源码复制：代码在自己仓库里，样式与结构可完全改 | 新项目要自有设计语言与长期低认知成本，代码所有权更重要 |
| 组件覆盖 | 60+ 成品组件，Table / Form / DatePicker / Upload / Descriptions 等企业场景最全 | ~76 个基础组件与原语；**没有企业级 Table / Form 引擎**，需配 TanStack Table + react-hook-form + zod | 工作台主体是画布 / Agent 面板 / 浮层；后台数据页同样用组合方案补齐，不因此引入 AntD |
| 定制与设计系统 | CSS-in-JS token 可配，但要改视觉需覆盖上游结构；全局 reset 易与主壳冲突 | CSS 变量 + Tailwind 原生，改 token 即改全局；无上游 DOM 约束 | 新项目设计系统从零建立，Tailwind 4 原生契合 |
| 无障碍 | 有内置支持 | Radix 原语自带 WAI-ARIA / 键盘导航 / 焦点管理，是业界最强一档（2026 行业对比共识） | 工作台键盘操作多，原语层可靠性优先 |
| 包体积 | 成品库体积较大（行业对比常见 100–180 KB 量级，实测因版本/用法差异大） | 零运行时、只打包实际用到的源码；Radix 单原语约 5–15 KB（行业口径） | 与 §4 渐进加载直接相关，首屏预算更可控 |
| 开发速度 | 后台页面最快，表单/表格几乎不用写 | 基础组件快，复杂数据页要自己组合 | 工作台与后台统一本组合；复杂数据页接受自己组合，换取体系单一 |
| 长期维护 | 升级由上游负责，但 breaking change 会穿透到你的样式覆盖 | 代码自己维护，无上游破坏性升级；代价是要自己管组件质量 | 用户偏好低耦合、单一事实源，后者更契合 |
| 生态现状（2026） | v6.x，稳定，企业生态成熟 | shadcn CLI v4.x + Radix 统一包，社区活跃，Tailwind 4 适配好 | 两者都成熟，不存在"押注未成熟技术"的问题；选型依据是代码所有权与体系单一 |

**组合方案（新项目默认，工作台与后台共用）**：

> **后台也用这一套**：高密度后台的 Table / Form / 筛选 / 日期选择由 `TanStack Table` + `react-hook-form` + `zod` + Radix 原语 + shadcn 组件承担；**不因后台场景引入 AntD 或第二套组件体系**。这是已裁决项（§9-②），无灰度、无并存期。

```text
交互原语与设计系统 : radix-ui + shadcn（源码进仓库，按 token 改造）
数据表格           : TanStack Table（含后台列表 / 批量操作）
表单与校验         : react-hook-form + zod（含后台审批 / 配置表单）
图标               : lucide-react（单一集）
样式               : Tailwind 4 + CSS 变量 token
不引入             : antd / @ant-design/x / @ant-design/icons / tw-animate-css
```

**明确禁止**（§9-② 已裁决）：不"先用 AntD 起量、以后慢慢换 shadcn"，不"shadcn 为主、后台偷偷引 AntD"，也不保留"后台优先就整体切 AntD"的开关。两套体系并存的代价（主题冲突、体积翻倍、组件选择困难）远大于一次选对。

### 3.3 其余能力裁决表

| 能力 | 【新项目·施工】选择 | 约束 |
| --- | --- | --- |
| 框架 / 语言 | React 19 + TypeScript strict + Vite | 测试目录纳入单独 tsconfig 检查，不留"测试不参与类型检查"的口子 |
| 路由 | React Router + 路由级懒加载 | 路由声明集中在 `app/router*`，页面不自建路由守卫 |
| 富文本 / 代码编辑 | tiptap / CodeMirror 按字段类型分派 | 同一场景不得同时出现两套编辑器状态 |
| 画布渲染内核 | React DOM + CSS/SVG 为默认 | 引擎（tldraw / excalidraw / leafer / pixi / three）只在有明确场景的 feature 内独立 chunk 懒加载，画布内核不 import 引擎具名类型 |
| 媒体运行时 | ffmpeg / mediapipe / live2d 按需加载 | 触发点必须是用户交互或可见性观察，禁止入口 `preload="auto"` |
| 服务端状态 | TanStack Query | key 带 user scope；页面不手写请求缓存 |
| UI 状态 | Zustand | 只存跨 feature UI 与当前 scope；服务端事实与大对象不进 store |
| 本地持久化 | `localforage` 存大对象/草稿，`localStorage` 存小配置 | 两类不互存同类数据；UI 区分"本地已存"与"服务端已存" |
| HTTP | 单一 `http` 门面，统一解包信封 | 页面不 `axios.create`、不访问 `.data.data`；取消语义保留；错误按机器可读 `reason` 分支 |
| 测试 | bun test + happy-dom，按 feature 共置 + 契约测试单独一层 | **不做 E2E**（项目尚未开发）；只写不变量 / 契约 / 关键路径三类 |
| 包名身份 | 与项目正式名一致 | 不继承老项目残留名 |

---

## 4. 【新项目·施工】静态 / 动态资源模式

> 直接回答两个问题：**"前端有没有可能不变的是 html？"——有，而且应当是唯一稳定的 HTML。** **"相关内容是不是可以首次渐进加载？"——是，按 §4.3 的 T0–T5 时序，禁止把非首屏能力塞进入口图。**

### 4.1 HTML：唯一稳定入口

| 属性 | 【新项目·施工】约定 | 依据 |
| --- | --- | --- |
| 文件 | 始终只有一个 `index.html`（公开落地页另行独立静态文件，不进主壳） | 老项目侦察 `web/index.html:72-73` 已验证该形态；`frontend-pseudo-static-*` §1 |
| 内容 | 只含：meta、paint 前主题脚本、critical CSS、`<div id="root">`、启动脚本 | 首屏黑底 + 发丝进度，避免白屏闪烁 |
| 不做什么 | 不预渲染正文、不 SSR、不在 `#root` 塞 SEO 兜底文档、不硬编码品牌 favicon / API host | 品牌由外观配置解析后写入；登录后工作台无 SEO 价值 |
| 缓存 | HTML `Cache-Control: no-cache`；hash 产物 `immutable` 长缓存 | `frontend-pseudo-static-*` §3.1 |
| 深链 | 部署层提供 history fallback（`try_files … /index.html` 或云 CDN/ALB 等价能力） | React Router 深链依赖它；是正确性配置，不算性能优化 |

**判定口径**：以后有人说"做伪静态"，先分清是 URL 伪静态（部署层正确性）、预渲染正文（否决）、还是静态资源缓存（部署层高 ROI），不混成一件事。

### 4.2 静态资源分类

| 类别 | 是否稳定 | 缓存 / 交付 | 加载时机 | 失败恢复 |
| --- | --- | --- | --- | --- |
| `index.html` | **唯一稳定** | `no-cache`，支持 br/gzip | 每次导航 | 部署层保证；不重试 HTML |
| JS / CSS chunks | 文件名 hash，内容不可变 | `/assets/*` 长缓存 + `immutable`；`Vary: Accept-Encoding` | 按 §4.3 分级 | 一次性 reload 守卫；CSS 捕获后补 |
| 字体 | 子集 + `unicode-range` 分片 | 长缓存 | 首屏只加载命中子集 | 系统字体兜底，不阻塞文字渲染 |
| 图标 / 图形 | 优先内联 SVG 组件；位图走 hash | 长缓存 | 随使用它的组件 | 无图时保持文字标签 |
| 文案 chunk | 语言 × 区域 hash | 长缓存 | 启动只当前语言 + 当前区域；其余按需 | 缺 key 在 CI 暴露，不在运行时回退中文 |
| 用户媒体 / 模型 / WASM | 业务内容，非静态产物 | 签名 URL 或 blob cache | 交互 / 可见性触发 | 有限重试 + 明确错误态，不无限重载 |

### 4.3 首次渐进加载时序（核心）

```text
T0  HTML 到达     → critical CSS 立即可见（黑底 + 进度线），无白屏
T1  入口脚本求值   → 安装资源错误捕获；并行发起：locale chunk + 当前路由 chunk 的字节下载
                     （模块求值仍留在 i18nReady 之后，避免模块级 translate() 固化）
T2  i18nReady     → 当前语言 + 当前区域文案就绪；createRoot
T3  shell 渲染    → 身份 / 外观 / 用户数据不阻塞首帧；按 §4.3.1 分级取数
T4  路由可交互    → 当前路由数据到位；此时才允许交互触发重型引擎
T5  空闲 / 悬停   → 相邻路由按"当前路由偏好"预取；重型资源留到用户真正触发
```

**§4.3.1 动态数据四级**

| 级别 | 定义 | 加载时机 | 例子 |
| --- | --- | --- | --- |
| L0 shell 必需 | 决定能不能渲染壳 | T2 前，与 chunk 并行 | 当前语言、外观最小集 |
| L1 当前路由必需 | 决定页面能否可交互 | T3 后立刻，与路由 chunk 重叠 | 当前画布视图、项目元信息 |
| L2 交互触发 | 只有用户操作才需要 | 点击 / 悬停 / 可见性 | 模式弹窗、视频预览、ffmpeg、mediapipe |
| L3 空闲预取 | 提升下一步体感 | `requestIdleCallback` 串行，且**按当前路由筛选** | 侧栏相邻页、下一区域文案 |

**硬约束**：

1. L2 / L3 资源不得出现在入口 modulepreload 图；构建配置不设递归合并 vendor group（老项目侦察：`frontend-load-opt-*` §4）。
2. 当前路由优先于全局预取；画布深链场景，L3 侧栏页预取延后到画布主块之后或取消。
3. 预取失败吞掉即可，不缓存失败结果；真正打开页面时重新加载并走错误边界。
4. 每个 chunk 预取一次、幂等 promise，不用散落的模块级布尔。
5. **动态 import 与静态 import 不得同时指向同一模块**（老项目侦察：`frontend-canvas-load-perf-2026-12-09.md:42` 的 `INEFFECTIVE_DYNAMIC_IMPORT`）——同模块被静态依赖会污染入口图，导致"看似 lazy、体积不变"。
6. **lazy 组件必须 `state &&` gate 条件挂载，Suspense 只包局部**（同文档 `:240,313`）——无条件挂载会在首屏下载全量弹窗 chunk，Suspense 边界过宽会把整页吞进加载态。
7. **拆分以 build 后的原始 / gzip 字节对比验收，不用源码行数替代**；小于构建器 `minSize`（老项目 Rolldown 40KB，`canvas-project-lazy-split-plan-2026-12-09.md:34,37`）的组件不强求独立 chunk——避免"一 modal 一请求"的碎片化。

### 4.4 失败恢复

- 入口尽早（`<head>` 内、早于 `<link>` / `<script>`）注册 capture 阶段 `error` 监听，覆盖 `link` / `script` / `img`。
- 一次性守卫：query marker + `sessionStorage`，每资源 / 每会话限一次，超过阈值落到错误页；**不做无限重试、不做无证据的换域重试**。
- 发布期旧 HTML + 新 chunk 混存是主要故障源；恢复策略与发布原子性一起验收（HTML `no-cache` 是前提）。

### 4.5 部署层合同（只给能力清单）

```text
# hash 产物
/assets/*    Cache-Control: public, max-age=31536000, immutable
             Vary: Accept-Encoding
             Content-Encoding: br（或 gzip，按协商）

# 入口
/index.html  Cache-Control: no-cache
             Vary: Accept-Encoding

# 深链
try_files $uri $uri/ /index.html;   # 或云 CDN / SLB / ALB 等价能力
```

实际入口由部署方决定（云 CDN / 负载均衡或自管反代）；新项目不在仓库里假设具体厂商配置。

---

## 5. 【新项目·施工】i18n 从零建立

### 5.1 五条裁决

| # | 裁决 | 依据（老项目侦察） |
| --- | --- | --- |
| 1 | **源语言单一**：`zh-CN` 是源语言常量，其他语言是产物；**不是**运行时 fallback | `locales.ts:14` 的 `DEFAULT_LOCALE` 被同时当"默认语言"与"源语言"，新项目拆开这两个语义 |
| 2 | **文案按模块共置**：每个 feature 自带 `messages/<locale>.ts`，按 feature 懒加载；测试用全语言聚合模块禁止生产 import | `areas.ts:1-27` 的 TEST-ONLY 注释与无语义 `canvasA/B/C` 命名 |
| 3 | **key 类型化**：只允许 `t(KEYS.xxx)`，裸字符串 key 在 lint / 类型层失败 | 老项目缺 key 会显示 `canvasB.textDetection.unsupported` |
| 4 | **缺 key 构建期失败**：逐语言 key / placeholder 对齐进 CI；运行时 `fallbackLng:false` | `i18n/index.ts:20-27` 设了 false 但缺 key 直达用户；门禁前移才能彻底不 fallback |
| 5 | **模块顶层禁止 `translate()`**：所有翻译在渲染期或函数内求值 | `canvas-node-text-detection.ts:6-8` 固化 key；新项目从第一天禁掉，启动时序不再被它绑架 |

### 5.2 加载模型

```text
启动：当前语言 × (公共 + 当前区域)  → 一个 chunk，T2 前就绪
切页：目标区域文案                  → 与页面 chunk 并行预取
切换语言：无 reload（已裁决 §9-①）  → 目标语言 chunk 并行下载，就绪后原地重渲染
```

- `i18nReady` 在 `createRoot` 之前，但字节下载提前到 gate 之前。
- 数字 / 日期 / 排序走 `Intl` + `currentLocale()`，不在文案里写死格式。
- 浏览器语言 → 支持语言的映射按 primary tag，URL 覆盖优先级高于存储值。

**无 reload 切换的实现约束（已裁决 §9-①，从第一天生效）**：

| 约束 | 做法 |
| --- | --- |
| 文案不在模块加载期固化 | 禁止模块顶层 `translate()` / `t()`；所有文案在渲染期或事件函数内取值（§5.1 第 5 条） |
| 语言变化驱动重渲染 | 订阅 i18n 的 `languageChanged`（react-i18next 的 `useTranslation` 默认绑定该事件）；格式化函数从 `currentLocale()` 现取，不缓存 locale |
| 目标语言 chunk | 与切换动作并行下载；就绪前保持当前语言文案，不闪空、不回退另一语言（`fallbackLng:false`） |
| 页面状态保留 | 路由、表单草稿、画布未提交内容与语言层解耦；切换只重算文案，不重建组件树、不重置 store |
| 失败处理 | chunk 加载失败则维持原语言并提示，**不触发整页 reload** |
| 门禁 | i18n key guard 同时扫"裸字符串 key"与"模块级 `translate()`"（§6.7 阻力清单），违规 CI 失败 |

### 5.3 验收

| 检查 | 判据 |
| --- | --- |
| 首屏文案 chunk | 只请求当前语言的公共 + 当前区域；Network 中不出现其余语言 |
| key 对齐 | CI 中所有语言 key / placeholder 与源语言一致；故意删一个 key 门禁必须变红 |
| 无 key 泄漏 | 走查页面，界面不出现 `xxx.yyy.zzz` 形态字符串 |
| 模块级调用 | lint 扫全部源码，模块顶层无 `translate(...)` |
| 切换语言（§9-①） | 切换后**无整页 reload**、无新旧语言混排、页面状态（含画布 / 表单未提交内容）保留；chunk 加载失败维持原语言并提示 |

### 5.4 业务域包的 i18n：统一内核 + 分散文案

**回答"不同业务域包的 i18n 是否由统一模块整合管理"：是，但统一的是机制，不是文案内容。** 二者分层，避免"要么内核塞满业务文案、要么各域各自造实例"两种失败形态。

| 层 | 位置 | 职责 | 禁止 |
| --- | --- | --- | --- |
| 运行时内核 | `src/i18n/` | 全应用**唯一** i18n 实例；单一 locale 状态；`changeLocale`；chunk 加载器；`Intl` 格式化；`t()` 唯一出口 | feature 自建第二个实例 / 自造 locale 状态 / 各自调 `changeLocale` / 在内核里写业务译文 |
| 单一注册表 | codegen 构建产物（源为各 feature 的 `messages/<locale>.ts`） | 汇总 key 联合类型、语言 × 区域 × 域的 chunk 清单、缺失 key 对齐校验 | 手写或手改生成物；feature 另立裸 key 常量表 |
| 业务域文案 | `features/<域>/messages/<locale>.ts` | 具体译文，随 feature 共置、按域懒加载 | 塞进 `src/i18n/`；跨 feature 互相 import 文案 |
| 门禁 | CI（i18n-key-guard） | 裸 key、模块级 `translate()`、语言包缺失 key、全语言聚合模块被生产 import 均失败 | 放行例外或"临时注释" |

**方向**：各域文案**向上注册**进唯一注册表，内核**向下分发**当前语言 × 当前区域 × 当前域的 chunk。注册发生在构建期（codegen），分发发生在运行时（内核）。

**删除判定口径**：删掉任一 feature 后，`src/i18n/` 内核应能直接构建与运行（注册表自动少一批 key）；若内核里残留该业务译文或硬编码分支，说明分层破了，必须把文案移回该 feature 的 `messages/`。

**与无 reload 裁决（§9-①）的衔接**：正因为只有一个内核持有 locale 状态、`changeLocale` 是唯一入口，`languageChanged` 才能在一次事件里通知全部域重渲染——这正是 §5.2 "原地重渲染、页面状态保留"能成立的前提；各域若各自持状态，切换必然退化成整页 reload。

**与 canvas2 模块（§7）的衔接**：`features/canvas/messages/<locale>.ts` 是 canvas2 文案的唯一落点，画布的节点类型名 / 冲突提示 / 写面错误文案都在此，不进 `src/i18n/`，也不在画布组件里内联中文。

---

## 6. 【新项目·施工】前端严格架构体系（迁移 PR12 后端设计思路）

> **裁决**：前端架构不是照搬后端 Go 代码，而是**迁移 bashart PR12 那组全新项目后端设计稿的"思路"**——把"给'加'装阻力、让它在构建期失败"的纪律、门面边/端口边判定、按不变量切模块、字段级真源、时态分离、决策台账，换成前端的目录 / 类型 / lint / 契约形式。i18n（§5.4）是这套思路在"文案"维度上的先例，本节推广到全部目录与 feature。
>
> **思路来源（【PR12·设计思想】只读迁移，不读后端实现代码）**：
> - `domain-package-discipline-2026-12-14.md` §0–§1（"一张能装下任何依赖的表必被填满"）、§4A.5 + §7.1（门面边 / 端口边、判定口诀）、§10（装配分层）、§0（时态标记）、§3.7.3（菜单式迁移禁令）
> - `canvas2/01-module-map.md` §1–§4（按不变量切模块、单向 DAG、端口只收自有类型、字段级真源）、`canvas2/05-facades-and-consumers.md` §1–§2（对外只经窄门面、消费方不穿层）
> - `canvas2/02/03/04/07/08`（单一真源、边=投影、引用归一、唯一读取口径）
> - `agent-sdk-v2.md` §2/§3.1/§4 + `agent-sdk-v2-interfaces.md`（能力/编排分离、多消费方接口隔离、合同冻结）、`Archive/creationplatform-decommission-decision-2026-12-12.md` §7/§8.7/§10（决策台账四栏）、`architecture-overview-facade-narrow-testing-roadmap.md` §0.3/§3（门面与窄测试的因果）、`resource-delivery-architecture.md` §3–§6（按需交付、真源/派生）。
>
> **边界**：以上全是**设计思想参考**，不是施工对象；不读、不搬后端 `.go` 实现，不继承老项目前端 baseline。

### 6.1 核心论证：给"加"装阻力（迁移 domain-package-discipline §0–§1）

PR12 域包纪律的论证链是本节的地基：**依赖膨胀不是"人不自律"，而是"旧结构允许"**。只要存在"能装下任何依赖的对象"，每次加一个字段/依赖都合理，半年后必然长成 god object——生成公式是「无边界依赖表 + 组合根逐字段手工填 + 每次只加一点且每次都合理 = 一张填满的表」。**纪律的唯一目标是给"加"装阻力，让它在构建期或静态检查里失败，而不是靠提醒。**

迁移到前端的对应物：

| PR12 后端病灶 | 前端对应病灶（禁止） | 装阻力的位置 |
| --- | --- | --- |
| 嵌入 58 个依赖 + 65 字段的 god struct | 一个塞满 service / store / props 的万能 `AppContext` 或巨型页面组件 | 类型层 + import 白名单 |
| 无边界依赖表逐字段手工填 | 一个共享 `services/` 聚合或 `lib/common` 什么都能放 | 目录黑名单 + 导出预算 |
| 每次加一个字段都合理 | 每次加一条跨域 import / 一个全局状态都"就这一次" | lint 零豁免（见 §6.7） |

**判定口径（原文照搬）**：一个约束"能不能被机器拦下"——能，写成守卫；不能，写成债务条目（ID / 证据 / 根因 / 退出条件），不写成"大家注意"。**菜单式迁移禁令**（§3.7.3）：不因旧项目里有某个写法就默认在新项目保留。

### 6.2 目录结构：按不变量切，不按技术层切（迁移 canvas2/01 §1）

PR12 canvas2 **按不变量切模块**（node / slot / view / refs / edge / submission / write / read / port，各守一条不变量），而不是按"controller/service/dao"技术层切。前端同理：`features/` 按业务不变量切域，域内再按不变量切子模块；`shared` 只放无业务语义的能力与 DTO。

```text
src/
├── app/                 # 装配层：唯一"认识全世界"的地方，按用例切文件（见 §6.5）
├── features/            # 按业务不变量切域；域内按不变量切子模块（见 §6.4）
│   ├── canvas/          # canvas2 模块唯一落点（见 §7）
│   │   ├── ui/  hooks/  model/  api/    # 子模块（见 §6.4）
│   │   ├── messages/<locale>.ts         # 该域文案唯一落点（见 §5.4）
│   │   └── index.ts                     # 该域唯一对外门面（见 §6.3）
│   └── creation/  assets/  tasks/  admin/ …   # 每个域同构
├── shared/              # 无业务语义的能力 / 端口 / 注册表 / DTO（见 §6.6）
├── services/
│   ├── api/             # wire 合同与 http 门面；不依赖 JSX / 路由 / UI 库
│   └── <副作用>/        # 媒体、同步、缓存、Agent 适配（IO 能力名册）
├── lib/                 # 纯函数、协议转换、设计 token；可独立测试
├── contracts/           # 【已删除·2026-12-23】原规划外单文件层；drama-limits.ts 已归位 drama 域并改读后端生成物（`6568f5444`），此行仅留痕
└── i18n/                # 唯一运行时内核 + codegen 注册表 + 门禁（见 §5.4）
```

**边界口径**：老项目的 `pages/**` / `components/**` / `lib/canvas/**` 只用来判断"哪些功能要做"，不作为新项目目录来源（【老项目·侦察】：`lib/canvas` 277 个 ts/tsx 是业务域包却冒称能力包——见 §2.4）。新目录从上表第一版就是最终形态。

**现状校正（2026-12-22 登记；2026-12-23 订正）**：本节目录表与仓库现状的偏差已由两处收敛为**一处待裁定（`stores/`）+ 一处已裁定（`contracts/`）**——

- **`stores/` 目录不存在**（规划存在，实现不存在）：各域真源实际落在各域 `model/store*.ts`。本表原先把 `stores/` 列为顶层目录，现改为记录真源归属现状；是否补建该目录属**待裁定**。
- **`contracts/` 目录已删除（2026-12-23，提交 `6568f5444`）**：该层归属**已裁定为「并入对应域」**（原候选口径 ①），并走**跨端声明三件套**：后端真源 `backend/modules/drama/api/contract.go` 里带 `Limits fixed by the Drama plan` 标记的 const 块 → 生成物 `web/src/features/drama/model/generated/drama-limits.json` → 前端只读适配器 `web/src/features/drama/model/limits.ts`。前端手抄件（`web/src/contracts/drama-limits.ts`）与 `web/src/capabilities/drama` 的再导出已删除。

剩余待裁定项（`stores/`）的候选口径见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 `OD-2026-12-23-04`；`contracts/` 已于 2026-12-23 裁定（口径 ①），裁决过程见同文件 `OD-2026-12-23-02`。本文 2026-12-22 批次的原候选口径与倾向理由见 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md` §6。

### 6.3 依赖边判定：门面边 vs 端口边（迁移 domain-package-discipline §4A.5 / §7.1）

PR12 把跨域依赖分两类，**判定口诀是"单测里要不要伪造它？"**——要 → 端口边（声明窄接口、由装配层注入）；不要 → 门面边（直接 import 兄弟门面，只在函数内临时用，只调少数方法）。三条红线：门面不 import 兄弟、字段/状态不持有兄弟实例、内部目录不外露。

| 边类型 | 前端形式 | 例子 | 判定 |
| --- | --- | --- | --- |
| 门面边 | 直接 import 兄弟 feature 的 `index.ts`，只用其导出的纯类型 / 纯函数 / 常量，只在函数体内用 | `features/canvas` 读 `features/assets/index.ts` 的类型与格式化函数 | 单测不用 mock → 直接 import |
| 端口边 | 在自己模块声明 interface / props，由 `app/` 装配层注入；碰 IO（fetch / 存储 / 路由 / 第三方 SDK）或需单测 mock 的一律端口边 | canvas 需要"资产解析器""变更订阅器"，声明接口由 app 注入实现 | 单测要 mock → 端口 + 注入 |
| 装配层 | `app/` 按用例切文件，私有 deps，唯一认识全世界；业务模块永不 import 装配层 | `app/providers/canvas-session.tsx` 把真实实现注入 canvas 端口 | — |

**跨域唯一通道**：feature 之间只允许门面边（经 `index.ts`）或端口边（经注入），禁止 `features/B/ui/xxx` 深层路径。这是"内部目录不外露"红线的落点。

**IO 能力名册**：把" fetch / localStorage / 路由跳转 / 媒体 SDK / 第三方 API"列成清单，出现在业务模块里即判端口边，需要从 `app/` 注入——把"记得要注入"变成 lint 拦下（迁移 PR12 "把零成本约束换成守卫"）。

### 6.4 真源 / 视图分离与子模块隔离（迁移 canvas2/01 §4、02 §1）

PR12 canvas2 的本质是：**真源最小化到不可再分的原子字段，消除"整份文档 + 差分 + 快照"的中心对象及其双真相；视图每次装配，需要性能时进缓存但不回写真源。** 前端对应：

| PR12 思路 | 前端落法 | 禁止 |
| --- | --- | --- |
| 字段级真源、节点=装配视图 | 真源 = 规范化 store 的最小原子（服务端实体、表单字段原子、`entity` 归一化切片）；视图 = selector / 派生 selector / 组件渲染结果 | 派生视图写回真源；存一份"整份表单快照 / 整份文档对象"造成双真相 |
| 边=投影不落库（`canvas2/04`） | 选中态、手工连线、临时高亮是本地投影；服务端事实（节点、字段、任务）才是真源 | 把投影态当服务端事实写回 / 入库 |
| 引用归一只有一个模块（`canvas2/07`） | 跨域引用经一个归一模块收敛成标准 ID / DTO，不在各组件重复解析 | 各 feature 各自解析同一引用 |
| 唯一读取口径（`canvas2/08`） | 配置默认值只经单一门面读取，按固定顺序合并 | 各处散落 `?? 'default'` 硬编码（老项目侦察 §2.4 的 `maxCredits/maxSteps` 病灶） |

**feature 内部六层**（按不变量切，非技术层切分）：

```text
ui/ ──────▶ hooks/ ──────▶ model/ ──────▶ lib 类型
 │             │
 └─────────────▶ api/ ───▶ services/api（wire 适配，端口边）
 │
 └─────────────▶ messages/（文案，纯数据，见 §5.4）

index.ts ── 门面：只再导出窄接口，本域唯一对外出口（见 §6.3）
```

| 子模块 | 不变量 | 可依赖 | 禁止 |
| --- | --- | --- | --- |
| `ui/` | 呈现与交互 | 本域 `hooks/model/api/messages`、`shared` | 跨域 `ui`、直接 `services/api` |
| `hooks/` | 交互编排 | 本域 `model/api`、`services` | 本域 `ui`（反向）、跨域 |
| `model/` | 领域规则 + 真源装配 | `lib`、`i18n` 类型 | `ui` / `hooks` / `api`（保持纯） |
| `api/` | wire 合同适配 + DTO 映射 | `services/api`、本域 `model` | 业务规则、第三方协议细节 |
| `messages/` | 译文 | 无 | 逻辑、跨域 import |
| `index.ts` | 门面 | 本域各层 | 内联实现、业务逻辑 |

**【老项目·侦察】失败形态**：`pages/workbench/image-workbench-page.tsx:21` → `pages/create/creation-generation-config`、`pages/admin/skills/skills-page.tsx:10` → `pages/skills/skill-editor-drawer`、`pages/ecommerce/skill-picker.tsx:6` → `pages/skills/skill-catalog`——老守卫只守三层方向（`architecture-guard.mjs:17-21`），不覆盖 page→page，跨域直连长期存在。新项目用 feature 门面 / 端口边从结构上堵住。

### 6.5 门面收口、合同冻结与窄测试（迁移 canvas2/05、agent-sdk-v2、roadmap）

PR12 的三个思路在这节合成一条：**对外只经窄门面、消费方不穿层**（canvas2/05）；**多消费方靠接口隔离、合同冻结**（agent-sdk-v2）；**门面收口与窄测试互为因果**——roadmap 指出"总是跑全量"不是测试框架笨，而是边界缺失的直接后果：模块没有 directory owner → 无法做 affected 映射 → 只能全量。

| 约束 | 新项目规则 | 思路来源 |
| --- | --- | --- |
| 门面只做再导出 | `index.ts` / `services/api` 只允许别名、字面量、单 return 透传；禁在门面里写业务逻辑 | canvas2/05 "facade.go 仅别名无逻辑" |
| 窄门面、不共享大 Service | 每个 feature 对外暴露最小接口集合（对应 Read / Write / Subscribe），消费方按最小接口取，不共享"大 Service" | canvas2/05 §1–§2 |
| 合同冻结 | 跨 feature 的 DTO / 事件合同带版本号 + Schema；fixture 与守卫同批交付；改合同显式标注"契约变更，消费方同步" | agent-sdk-v2-interfaces §3–§6 |
| 能力/编排分离 | `shared` 放无业务语义的端口 / 纯函数 / 注册表；`features` 做场景编排；禁止 shared 反向依赖 feature | agent-sdk-v2 §2/§3.1 |
| 一套 UI + 多适配器 | 公共面板（如 Agent 面板）只一套完整 UI，各域经适配器声明差异，不复制消息列表 / 输入器 / 历史 / 队列 | `agent-panel.tsx:55-56`、`panel-adapters.ts:73-99` |
| 窄测试可行 | 每个 feature 是独立 directory owner，config 做 directory→测试 group 映射；`affected` 模式窄跑，`full` 仍是发布门禁——**窄测试不是取消全量** | roadmap §3/§4 |

**判定口径**：门面文件里出现"第二份真相"（自拼 DTO、自写能力清单、复制一套聊天 UI）即违反，不设阈值。

### 6.6 时态分离与决策台账（迁移 domain-package-discipline §0、creationplatform 决策稿）

PR12 文档用两套标记维持"旧事实 ≠ 新目标"：**时态分离**（`【旧·病灶】`带证据只说明错在哪、`【新·目标】`写重写后的形态，同节内分栏不并列）；**决策台账四栏**（结论先行表带等级 ｜ 已定冻结 ｜ 不投入清单：不做什么+为什么+触发条件 ｜ 待裁定/评估记录：倾向否决、不得当裁决引用）。改判要写清新目标 + 理由 + 被放弃的目标 + 回到旧选项的条件。

本施工单沿用：

- **时态标记**（见本文头部约定）：`【老项目·侦察】` = 功能参考 / 错误做法避坑，附路径行号，只读；`【新项目·施工】` = 从第一天做对的形态；`【已裁决】` = 用户拍板；两者同节内用独立列或小标题分隔。
- **决策台账**（§9）：已裁决项冻结不再讨论；不做清单写明"不做 E2E / 不引 AntD / 不兼容老项目"及触发条件；评估记录标"倾向否决、不得当裁决引用"。
- **守卫与施工同批**：PR12 强调"把零成本约束换成事后重构的窗口要堵死"——每一批加能力时，对应守卫必须同批上线，不留"先写后补"。

### 6.7 阻力清单（守卫）与删域判定

把 §6.1–§6.6 的纪律落成"让加失败"的检查。新项目从零建，**方向 / 门面 / 真源类零豁免，不进 baseline**；只有"存量形状的计数"可进基线且只降不升（起点为空）。

| 检查 | 拦什么 | 载体 | 豁免 |
| --- | --- | --- | --- |
| 角色/边界 | 未登记目录；深层 import `features/B/internal/*` | 目录约定 + lint import 白名单 | 零 |
| 门面/端口 | 门面出现逻辑；IO 能力未走注入；内部目录外露 | 导出预算 + IO 能力名册 + lint | 零 |
| 真源/视图 | 派生视图写回真源；整份快照双真相；投影态入库 | 类型（只读）+ code review | 零 |
| 声明生成物 | 跨语言清单两边各写一份；生成物与真源不一致；前端出现 `path:` 字面量 | `go test ./node`（逐字节陈旧检查）+ `guard.mjs` 的 `declaration-mirror` | 零 |
| i18n key | 裸 key / 模块级 `translate()` / 缺 key / 聚合模块生产 import | §6.5 门面守卫 + CI | 零 |
| 合同冻结 | 跨 feature DTO / 事件未按版本 + Schema | fixture + 守卫，改合同显式双改 | 零 |
| 体积体检 | **只查结构不查体积数字**：B1 业务模块归属（每个 feature chunk 只含本 feature 内部模块，门面 `index.ts` 除外）、B2 vendor 纯净（`vendor-react` 不得混入 `src/` 业务模块）、B3 入口轻壳（入口 chunk + 静态 imports 递归闭包不得含 feature 实现模块） | `web/scripts/bundle-guard.mjs`（`bun run size`）；**数值只进报告不判红**（脚本自述见 `web/scripts/bundle-guard.mjs:3`、输出口径见 `:120`） | 零豁免（结构判据）；**无体积数字闸门** |
| 跨 feature 深引用 | 跨域依赖只经 `@/features/<x>` 门面出口；一个检测器覆盖三形态：静态别名深路径（由既有深导入检查报告，不重复报）、动态 `import()`、相对路径跨 feature 深路径 | `web/scripts/guard.mjs`（注册表指针见该文件 `:191`；实现 `:1144`） | 零 |
| `shared/` 端口轴 | `shared/**` 不得声明端口轴（端口形态 = interface 成员全是函数型成员，或全是同文件端口 interface 的引用；React Context 形态排除）；端口轴真源在 `foundation/<axis>/ports.ts` | `web/scripts/guard.mjs`（注册表指针 `:192`；实现 `:1167`、形态判定 `:596-690`） | 零 |
| 疑似端口轴（命名未按约定） | `shared/` 内形态是端口、但命名未按 `*Port(s)` / `ports.ts` 约定 | `web/scripts/guard.mjs`（advisory 注册表指针 `:208`） | 提示（不判红） |
| **规则清单元纪律** | **规则 id 清单不得手写**：守卫自测从守卫自身的注册表派生（`--list-rules` 输出 JSON）；新增硬判规则若缺夹具 → 元测试红；夹具报出的未登记规则 id → 同样红 | `web/scripts/guard.test.ts:27-34`（取注册表）、`:1296`（元测试） | 零 |
| 提示层 | 非阻断的能力门面事项 | report 模式（默认退出 0） | 提示 |

**CI**：新项目从零建同构命令，每批收尾跑类型检查 + 窄测试 + build + 全部守卫 + 体积对比（见 §8）；改 feature 时其余 feature 零命中（`git diff` 前缀映射），例外需显式标"契约变更"。

**删域判定（迁移"业务包可独立 build"）**：删掉任一 feature 后，其余 features、`app/`、`i18n/` 内核应能直接构建；若别处残留该域的文案 / 门面引用 / 类型 / DTO，说明隔离破了，守卫必须报错。

### 6.8 feature 域切分清单（功能覆盖对齐老项目）

> **切分口径**：老项目只作【老项目·侦察】的功能基准（下面每行带路径证据），新项目按 §6.2 的"业务不变量"重组，不复制老目录。目标是可验收的**功能覆盖对等**：老项目每一个用户可见功能，都能落到唯一一个域；域的边界由不变量决定，不是由页面数量决定。
>
> 侦察证据来自对 `web/src/router.tsx`、`web/src/pages/`、`web/src/services/`、`web/src/i18n/areas.ts` 的只读梳理；功能开关（`RequireFeature`）与 i18n 区域名是两条相互印证的边界线索（`router.tsx:150,158,166,177,200,234`；`i18n/areas.ts:16-27`）。

#### 6.8.1 三类域 + 一个装配层（共 13 域）

**A. 业务域（`domain`，6 个）——用户直接操作的垂直产品，各自拥有页面与写路径**

| 域 | 覆盖的老项目功能（【老项目·侦察】） | 切域不变量 | 对外门面暴露什么 |
| --- | --- | --- | --- |
| `canvas` | 画布列表/编辑器/共享、14 类节点、连线、槽位、预设、分镜、预演、批处理、图层、历史、性能、画布 Agent（`pages/canvas/` 58 文件、`components/canvas/` 212、`lib/canvas/`、`stores/canvas/`；`types/canvas.ts:28-42`） | 一张画布的「可见图 + 写集合」 | `Read.Canvas` / `Write.Apply` / `Subscribe.Changes`（见 §7.1） |
| `creation` | 创作首页、灵感流、Agent 创作入口、会话/历史、图文生成（`pages/create/` 24、`components/creation/`、`i18n/messages/areas/create/`） | 一次创作会话与灵感 | 新建会话、发起生成的命令 |
| `drama` | 短剧制作台：项目→剧集→分镜→选角→配音→成片（`pages/projects/` 33、`services/api/drama.ts`、`shortDramaEnabled` 开关 `router.tsx:197-228`） | 一部短剧的项目/剧集/分镜树 | 项目/剧集读模型、分镜投射给 canvas 的 DTO |
| `shortplay` | 短剧工作台：列表/新建/详情（`pages/shortplays/` 6、`shortplayEnabled` 开关 `router.tsx:230-253`） | 另一条产品线的作品生命周期 | 作品读模型 |
| `ecommerce` | 电商 Agent 创作流、营销素材、品类/知识库、导出（`pages/ecommerce/` 60、`RequireAuth` `router.tsx:145`、后台 `admin/ecommerce/*`） | 一个商品/营销活动的资产流 | 商品资产 DTO、导出命令 |
| `workbench` | 图片/视频工作台、批量、预设、场景库（`pages/workbench/` 12、`imageWorkbenchEnabled`/`videoWorkbenchEnabled` `router.tsx:147,155`） | 一次独立的工具型生成任务 | 工具任务读模型 |

**B. 横切能力域（`capability`，6 个）——一条规则、多域消费，多数不是独立页面域**

| 域 | 覆盖的老项目功能（【老项目·侦察】） | 为什么是横切而非页面域 |
| --- | --- | --- |
| `agent` | 公共 AI 面板 + canvas/drama/platform 三类适配器、会话、能力、模型选择、上下文预算、审批（`services/agent/configs/`、`components/agent/` 26、`panel-config.ts:7`） | 一套完整 UI + 多适配器，被 canvas/drama/creation/ecommerce 注入；禁止各域复制消息列表/输入器/历史/队列 |
| `assets` | 素材库、批量上传、ARK 认证、存储用量、外部源 Eagle（`pages/assets/` 10、`stores/use-asset-store.ts:83-84`、`services/file-storage.ts:32-181`） | 一份资源的唯一标识与引用归一，被所有生成/画布域消费 |
| `tasks` | 任务中心、详情、状态筛选、媒体同步（`pages/tasks/` 10、`taskCenterEnabled` `router.tsx:163`、`services/task-media-sync.ts:27-275`） | 一次异步任务的生命周期，各业务域都往里提交 |
| `skills` | 技能库/工作台、插件中心（`pages/skills/` 11、`pages/plugins/` 5、`pluginCenterEnabled` `router.tsx:174,182`） | 一个可复用能力单元的声明与执行；被 agent / canvas 引用 |
| `account` | 偏好、模型默认、渠道、ARK 资产、诊断、反馈、推广、钱包占位（`pages/settings/` 16、`pages/referral/`、`wallet` `router.tsx:190`、`use-user-store.ts:7-39`） | 用户配置与额度的**真源**（含功能开关），全局消费；§6.4"协议下发即事实源"的落点 |
| `admin` | 40+ 后台子页：用户/日志/支付/模型/渠道/技能/电商/设置（`pages/admin/` 122、`router.tsx:264-321`） | 平台管理配置；内部按配置对象再分组，不按页面切 |

**C. 基础内核（`foundation`，4 个）——无业务语义，不设页面**

| 内核 | 职责 | 依据 |
| --- | --- | --- |
| `i18n/` | 唯一运行时 + codegen 注册表 + 门禁（§5.4） | — |
| `services/` | wire 合同 `api/` + IO 能力名册（媒体、同步、缓存、生成、Agent 适配、诊断） | `services/` 约 70 个 api 模块、`services/api/` |
| `shared/` | 真实跨域复用的 UI 原语与端口/DTO 声明，不放业务规则、不携带任一域私有语义（"跨 ≥2 域"只是复用证据） | §6.2 |
| `lib/` | 纯函数、协议转换、设计 token，可独立测试 | §6.2 |

**D. 装配层 `app/`（根，唯一）**：router、providers、错误边界、布局、组合根，按用例切文件（§6.5）。认证三页（`/login`/`/register`/`/forgot-password`，`router.tsx:130-132`）与分享页（`router.tsx:135`）、认证回跳（`router.tsx:137`）归入 **`app/auth-scene/`**，不独立成域——它们是路由场景 + 表单，没有独立业务写路径与真源。

#### 6.8.2 覆盖对账（验收"功能差不多"）

| 老项目一级目录 / 路由 | 新项目落点 | 备注 |
| --- | --- | --- |
| `create` + `inspirations` + `welcome` | `creation` | 灵感与欢迎页并入创作域 |
| `canvas` + `/share/canvas` | `canvas`（分享为装配层公开路由 + canvas 只读门面） | 用户本地开发重点 |
| `projects` | `drama` | — |
| `shortplays` | `shortplay` | 与 drama 两条产品线，保持独立（见 §6.8.3） |
| `ecommerce` | `ecommerce` | — |
| `workbench` | `workbench` | 图片/视频同域，按工具类型切子模块 |
| `assets` + `plugins/eagle` | `assets` | Eagle 是外部素材源，归资源域 |
| `tasks` | `tasks` | — |
| `skills` + `plugins` | `skills` | 一个能力扩展域 |
| `settings` + `referral` + `wallet` | `account` | 钱包为占位，新项目不建空页面 |
| `admin` | `admin` | — |
| `auth` + 公开页 | `app/auth-scene/` | 装配层场景，非 feature |
| `dev/*` | 不建 | DEV 实验室是调试产物，不属于功能覆盖 |
| `/test-voice-recording` (`router.tsx:195`) | `account` 诊断 | 归诊断能力，不独立成域 |

#### 6.8.3 切分裁决（为什么这样切）

| 裁决 | 理由 |
| --- | --- |
| `drama` 与 `shortplay` **保持两个独立域** | 两个 feature 开关、两套路由、数据模型不同（`projects` 有 episode 层级、`shortplays` 没有），符合"按不变量切"；共性经 assets / agent 横切域复用，不共享对方实现 |
| `skills` 与 `plugins` **合为一个域** | 同一 `pluginCenterEnabled` 开关、同一"能力扩展"不变量；Eagle 是素材源归 `assets`，不进 skills |
| `agent` / `assets` / `tasks` / `account` 是**横切域而非页面域** | 一条规则多消费方；各自内部仍可有页面（如 `account/settings`），但页面是规则的视图，域的边界是规则本身 |
| `admin` 内部按**配置对象**分组，不按页面切 | 老项目 122 个 admin 文件、40+ 路由（`router.tsx:264-321`）是同一批配置对象的多张表单；按对象切子模块，避免按页面复制 |
| 不为 `/wallet` 建空域 | 老项目该路由 element 为 `null`（`router.tsx:189-192`），无功能可覆盖 |
| 不建 `dev/*`、不建空壳 | 调试实验与占位页不是用户功能 |

#### 6.8.4 域间依赖：门面边 vs 端口边（§6.3 的具体化）

```text
业务域 ──门面边（纯类型 / DTO，直接 import 兄弟 index.ts）──▶ 其他业务域
   │
   └──端口边（IO / 需 mock，接口声明在 shared，由 app/ 注入）──▶ capability 域 ──▶ services/（IO）
                                                                    │
                                                     foundation（lib / i18n / shared）
```

| 依赖 | 类型 | 判定理由（"单测要不要 mock 它"） |
| --- | --- | --- |
| `drama` → `canvas`（分镜投射） | 门面边 | 纯结构 DTO，不 mock |
| `canvas` → `assets`（资源引用归一） | 门面边 + 端口边 | ID/DTO 是门面；取 Blob 是 IO 端口 |
| 任一业务域 → `agent`（调 AI） | 端口边 | 需 mock 模型调用，由 `app/` 注入适配器 |
| 任一业务域 → `tasks`（提交任务） | 端口边 | 需 mock 提交 |
| 任一业务域 → `account`（额度/开关） | 门面边 | 服务端下发的真源，前端只读消费（§6.4） |
| `capability` 域之间 | **禁止直接 import** | 统一经 `shared` 端口 + `app/` 装配 |
| 业务域 → 业务域的 `ui/` / `hooks/` / `model/` 深层 | **禁止** | 只经对方 `index.ts`（§6.4） |

**功能覆盖自检**：删除任一域后，其余域 + `app/` + `i18n/` 应能构建；若别处残留该域的文案、门面引用、DTO 或硬编码常量，说明边界破了（§6.7 删域判定）。

### 6.9 从老项目重构判断中保留的长期规则（侦察补编）

> 本节把老项目历次前端重构里**经证实、且与技术栈无关**的判断补编进来，作为 §4 / §6 的裁决依据，不重复规则本身。**老项目一律只读侦察**（`docs/design/frontend-*` / `canvas-*` / `refactor-doctrine-2026-12-11.md` 等），不当作新项目的目录或代码来源。

#### 6.9.1 先纠偏：被废弃的判断不要编入

| 老项目曾有判断 | 最终裁决 | 证据 |
| --- | --- | --- |
| 单文件 ≤600 行、函数 ≤120 行、圈复杂度 ≤20，登记 >600 行文件建 `file_lines` 基线 | **已废弃**：取消物理行数上限与 `file_lines` 基线；文件按单一职责 / 不变量组织，不为行数拆文件或压缩排版；超限按"职责过载"处理，不按数字处理 | `canvas-frontend-optimization-plan-2026-12-08.md:98,172`（当时建议）→ `phase2-b1-b2-first-batch.md:19`、`pr9-step18-final-composition.md:63`、`architecture-current-state-2026-12-11.md:56`（最终裁决） |
| "继续抽 hook"解决上帝组件（老项目已有 40+ `use-canvas-*`） | **已废弃**：继续抽 hook 只是搬行数，不减少认知负担；改为页面只做编排、UI 子树按内聚度拆子面板、状态收敛进子面板或 session 对象 | `canvas-frontend-optimization-plan-2026-12-08.md:63,105,103-109` |

**含义**：新项目从第一天就不设行数门禁，也不把"抽 hook"当作默认拆解手段；判断一个文件/组件是否该拆，看的是**职责是否多份、import 图能否因此变小**，不是行数。

#### 6.9.2 保留的栈无关原则（已编入 §4 / §6，此处补证据）

| 原则（裁决已在正文） | 老项目踩坑证据 | 落点 |
| --- | --- | --- |
| 门面只做零逻辑 re-export，内部目录不外露；出现业务逻辑即违反 | 能力包抽取净 -482 行但导出面须全 MATCH；`lib/canvas` 266 文件碎片化、兼容 re-export 桩破坏调用方 | `frontend-capability-package-audit-2026-12-08.md:38,117,164` → §6.5 |
| "拆包不是搬家"：只挪文件不改 import 图 / bundle 的改动视为无效 | 按职责搬 hooks/dialogs 后 bundle 不变，反增写集冲突 | `canvas-project-lazy-split-plan-2026-12-09.md:258` → §4.3 |
| 拆分规模用影响面图估算，不用纯 grep | 纯 grep 低估影响面（97/237 符号） | `frontend-capability-package-audit-2026-12-08.md:216,219` → §8 |
| 组件只消费 presenter / resolver 结果，不在组件内按 status/stage 推导终态或拼资源 URL | 工作台假进度 4–99%、Agent 终态各写一套、资源两条展示路径 | `foundational-capability-construction/10-web-presentation.md:37-42,170-185`、`09-web-capability-scope.md:73-81` → §6.4 `ui/` |
| 真相在后端 ≠ 前端无状态：业务真相 / 交互态 / 未上传媒体三层分属，派生视图不回写真源 | undo/去重/viewport/draft 刻意不上传；判据"丢了它画布业务内容会不会变" | `canvas-unified-action-behavior-module-design-2026-12-09.md:191-201`、`frontend-write-aggregation-vs-truth-copy-2026-12-09.md:26-34` → §6.4 |
| 服务端事实归 Query、跨 feature UI 态归 Zustand、大对象归 localforage，三者不互换 | 多 store + 缓存语义靠约定；`use-canvas-store.ts` 815 行把 journal 混进 store | `foundational-capability-recon/05-frontend-platform.md:52-57`、`canvas-frontend-optimization-plan-2026-12-08.md:25` → §6.4 / 目录 `stores/` |
| 通用能力与场景编排分离：鉴权/任务/生成/事件/幂等/游标一律消费能力门面，feature 内不实现第二份 | CP 5184 行"带库+HTTP+编排"长成平台壳；consumer 从 binding 自拼 Principal / 复制 owner 语义 | `domain-package-discipline-2026-12-14.md:128-144`、`task-control-plane-construction.md:143,165-181` → §6.3 端口边 / §6.8.4 |
| 同一文件只能有一个 owner、写域互斥；重构触及的测试同批迁移、共享文件由集成者统一改并复跑守卫 | 同一文件多 owner 互相覆盖；纯 grep 与测试遗漏 | `refactor-doctrine-2026-12-11.md:127,151` → §8 批次纪律 |
| 每条"能力/编排分离"规则配一条让违规在 CI 变红的守卫；泛化须同时删旧实现，说不出删了哪段就拒绝 | 只加规则不删旧实现导致双份真相 | `capability-layering-and-wiring-lessons-2026-12-11.md:54-66,85-97,199` → §6.7 |

#### 6.9.3 新项目不必继承的历史包袱

`internal/app` 拆除产物、baseline 漂移修复、session-scope 历史消费者迁移、旧路径与 `yingce:` 键名、画布 D2 三层水位 / Web Locks / journal / rebase 等同步机制，都是老项目存量治理，**新项目从零建不引入**（证据：`refactor-doctrine-2026-12-11.md:39`、`frontend-scope-vs-backend-capabilities-2026-12-08.md:75-87`、`canvas-frontend-event-consumption.md:23-56`）。判断准则同 §1.2：只为"新项目从第一天该怎么做"落规则，不为老项目的过去写兼容或复刻其治理批次。

### 6.10 画布重交互的渲染与媒体纪律（功能参考）

> 补充（2026-12-14）：画布重交互场景的长期规则（功能参考），按 §4 资源时序、§5 i18n、§7 canvas2 合同落位；不改动 §9 已裁决项（无 reload、Radix + shadcn 通吃）。

**交互帧 / 提交帧分层**

| 项 | 规则 |
| --- | --- |
| 手势期 | 拖拽、缩放只跑交互帧，走帧预算调度；不在手势中逐帧提交 |
| 提交帧 | 同帧脏区提交，只在手势结束 / 批次收尾时落库 |
| 档位 | `auto` / `balanced` / `performance` 三档；切换必须带可见 `reason`，且允许用户手动回退 |
| 冷热分区 | cold 壳保留节点 `Handle` / hooks（装配结构不丢）；`pinned` 节点强制留在 hot 区，不随冷壳降级被逐出 |

**媒体分类型队列**

公共纪律（三类共用）：每槽位 30s 超时释放；`pointerdown` / `focus` 可抢占当前槽位。

| 类型 | 并发上限 | 类型专属规则 |
| --- | --- | --- |
| 图片 | 4 | — |
| 视频 | 1 | 离屏暂停下载与播放，但保留用户播放意图，回到视口后按意图恢复 |
| 音频 | 1 | — |

**i18n 源码级门禁（并入 §5.1 / §6.7）**

| 门禁 | 规则 |
| --- | --- |
| 已有 | 裸 key / 模块级 `translate()` 检查（§5.1、§6.7 零豁免） |
| 新增 | 源码硬编码中文基线门禁：新增中文字面量须登记基线，否则 CI 失败 |
| 新增 | pseudo-localize + `?i18nAudit=1` 可见 CJK 审计 |
| 跳过 | 审计跳过用户内容与 provider 返回内容 |

**变更事件与冲突**

| 项 | 规则 |
| --- | --- |
| 批次收尾 | 订阅的变更事件带 `final` 批次收尾标志，区分"连写中 / 已完成"；按批次收尾渲染，减少按单事件渲染与整份读回 |
| 读面过滤 | 支持 `types` / `query` / `node_ids` / `include_results` 过滤（**需与后端合同确认后启用**；未确认前不写死进前端类型） |
| 冲突 UI | `conflicts[]` 一律给三项明确动作：采用服务端版本 / 保留本地草稿重试 / 导出未保存草稿；三项都二次确认 + `flight ref` 防重复提交（呼应 `canvas2/09` 的 `conflicts[]` 契约）。注意语义：同字段并发是**服务端 LWW 覆盖**（写入不拒绝，`superseded` 只是事后通知），只有删除-编辑、`scopeId` 移动、运行态指针 CAS 这类结构冲突才阻断写入 |

### 6.11 视图层不得成为第二个模型层 + 标签轴唯一 owner（2026-12-22 裁决）

§6.4 的六层表规定 `ui/` 只做「呈现与交互」、`model/` 负责「领域规则 + 真源装配」。本轮把这条从**描述**收紧为**可判定口径**，并补齐 §7.10「一层一文件」在标签轴上的落点。

**规则一：`ui/` 不得成为第二个 `model/`**。

- **hook / 持久化 / 领域判定不得留在视图层**：视图层只做呈现与接线；取数走 `api/` 或注入端口；领域判定走 `model/`；文案走 `messages/`。
- **理由**：视图层一旦开始算领域结论，同一条结论就有第二个产地；面板、命令、守卫三处会各自漂移。
- **与 §7.10 的关系**：§7.10「一层一文件 + 禁共现」管的是**层归属**；本条管的是**层内职责**——`ui/` 文件里出现持久化或领域判定，即使仍在 `ui/` 层，也判「职能混用」。

**规则二：域内标签轴唯一 owner 在该域 `model/labels.ts`**。

- 域内自有枚举（任务状态、素材类型、短剧阶段等）的 key→文案映射**允许存在**，但**只能有一份**，位置在该域 `model/labels.ts`；不得在 `ui/` / `hooks/` / `api/` 各留一份。
- **当前落地形态**：三个域已统一为**该域 `model/labels.ts` 单一 owner**：`web/src/features/drama/model/labels.ts:1-20`（`errorKeys` / `stageKeys` 等分区映射）、`web/src/features/tasks/model/labels.ts`、`web/src/features/assets/model/labels.ts`（tasks / assets 两域由 `b920c73f2` 从 `ui/` 迁入，各带一份 `model/labels.test.ts`）；`ui/` 里的 key→文案表已清零。**新增枚举标签一律落该域 `model/labels.ts`**，不得再落 `ui/`。
- **与「跨端声明镜像」的区分**：判据是「**这份清单的另一个产地，是不是跨语言 / 跨包的同一份形状**」。是 → 跨端声明镜像，**禁止手写**，必须走生成链（唯一真源 → 字节稳定生成命令 → 陈旧检查 + 禁手写守卫）；否 → 域内自有枚举表，单一 owner 即可。完整口径见 `docs/design/gen2/declaration-ledger.md` §8.1。

**规则三：规则清单与规则 id 不许手写第二份**。

- 前端规则注册表是 `web/scripts/guard.mjs` 的 `HARD_RULES` / `ADVISORY_RULES`（**唯一真源**）；守卫自测从守卫自身的 `--list-rules` 输出派生规则清单（`web/scripts/guard.test.ts:27-34`）。
- **新增硬判规则若缺夹具 → 元测试红**（`web/scripts/guard.test.ts:1296`）；夹具报出的未登记规则 id 同样红。

**声明拆分与工作区组合（同一真源的两种收口）**

> 同一份声明允许按域拆成多文件；唯一 owner 仍是该域的声明文件；聚合文件只许 import + 数组展开，不得出现条目字面量。
>
> 工作区的视图集合、顺序与分节只在 `configs/workspaces.ts` 声明一次；`ui/**` 不得出现配置 id 字面量清单，也不得用 `if` / `switch` / `||` 链隐式枚举视图。

**本节不引入任何数字阈值**（§6.1 / 根 `AGENTS.md §2.1`）：以上三条全是性质判据。

---

## 7. 【新项目·施工】canvas2 模块合同

> 展开说明见 `canvas2/09-frontend-local-development.md`。本节只给总纲与边界。
>
> **再次明确**：这里说的是**新项目里的 canvas2 模块**，参考老项目 `canvas2/` 文档的设计思想；**不对老项目的 `backend/internal/canvas2/**` 或 canvas1 做任何修改**。

### 7.1 前端只认三个门面

| 门面 | 前端能做的事 | 禁止 |
| --- | --- | --- |
| `Read.Canvas` | 读节点视图（字段装配结果）、历史分页、派生 `edges[]` | 把 `edges[]` 当真源；回写派生字段 |
| `Write.Apply` | 发 `Command`：`OpID` / `BaseRevision` / `Creates` / `Deletes` / `FieldWrites` / `Slots`；消费 `Receipt` 的 `revision`、`changes[]`、`conflicts[]` | "整份保存"、文档差分、把冲突吞成默认值 |
| `Subscribe.Changes` | 按游标订阅变更，刷新视图 | 自建第二套前端事件总线；忽略游标语义 |

**关键形状**（思想参考，合同由新项目后端定义）：

- 字段是唯一真源，节点是装配视图；前端不持有"节点对象"作为独立写入口。
- 槽位统一：参考节点 / `@mention` / 资产绑定走同一个 slot；写面不接受 `edges`，出现即报错。
- 引用归一在画布语义内完成，只产出 `ref1..N`；提交走 `POST /tasks`，provider payload 由生成侧组装，前端不拼。
- 视觉边（手工连线）存 `localforage`、键为 **(账号 scope, canvasId) 复合键**；不入库、不进导出、换设备不保证还原。投影态（派生边 + 视觉边）随画布会话关闭清空、重载由字段重新解析，不跨画布残留（参考 `canvas2/04` §3、§5）。
- 不复制第二套 Agent 聊天 UI；agent 面按"形状先定、实现后接"接入：先冻结 `Surface=agent`（与 `user` / `program` 同级）与 op 形状、字段白名单，tool catalog 与批量命令编排按新项目自身节奏定。

### 7.2 写集边界

| 新项目可以写 | 明确不写 |
| --- | --- |
| 新项目的 `src/features/canvas/**` | 老项目任何文件（`backend/**`、`web/**`、老 `docs/**`） |
| 新项目的 canvas2 API 适配层 | 老项目的 canvas1 / canvas2 实现 |
| 开发期 fake Read / Write / Subscribe | 生产路径里的 fake / mock / 兼容分支 |
| 新项目的窄测试、契约测试、体积基线 | 其他并发 session 正在修改的文件（先确认工作区状态） |

### 7.3 本地开发顺序

1. 新项目前端脚手架先跑通 §4 的壳与加载时序；canvas2 模块在开发期用按 §7.1 形状写的 fake 驱动。
2. 新项目后端合同（字段路径 / 事件 envelope / 回执形状 / `reason` 枚举）冻结后，前端按合同一次接稳；未冻结字段不写进前端类型。
3. 第一刀只做 `text` 节点：**创建画布 → 创建 text 节点 → 写 `content` 字段 → 读视图 → 收到变更事件**；通过后按类型逐步放开。
4. 加载时序用 Network / Performance API 手工取证；功能用窄测试 + 契约测试验收；**不引入 E2E**（项目尚未开发）。

### 7.4 验收信号（第一刀）

- 一次写操作带 `OpID` 与 `BaseRevision`；重放不产生重复节点；`conflicts[]` 有明确 UI 行为。
- 读面返回的文档形状与冻结合同逐字段一致（对照合同，不对照老项目 golden）。
- 手工连线刷新后不出现服务端持久化期望；导出不含视觉边。
- 画布深链打开时，当前路由 chunk 早于侧栏页 chunk；首屏无 i18n key 字符串。
- 未修改老项目任何文件即可完成上述验收。

---

## 8. 分批施工与验收

| 批次 | 内容 | 收尾判据 |
| --- | --- | --- |
| **P0 地基冻结（无业务代码）** | 按 §9 已裁决项落地门禁；**写 §6.1 阻力清单与空 baseline、冻结目录/门面/端口边约定**；冻结 canvas2 合同形状；建立依赖台账、体积基线与 CI 门禁（含 i18n key 对齐） | 合同文档定稿；故意注入深层 import / 错误 key / 门面写逻辑 / 模块级 `translate()` 时门禁变红 |
| **P1 启动壳与资源** | 唯一 HTML 形态；错误捕获；当前路由优先预取；L0–L3 分级；入口 modulepreload 审计 | T0–T5 时序符合 §4.3；chunk 失败不循环；入口字节有实测前后对比 |
| **P2 i18n 从零落地** | 模块共置文案、key 类型化、按业务域命名、模块级 `translate()` 零出现、按区域懒加载 | §5.3 五条全绿；其余语言不出现在首屏 Network |
| **P3 能力边界与守卫** | features 按不变量切分 + 内部六层（§6.4）、门面边/端口边判定落地（§6.3）、shared 能力/编排分离、合同冻结 + 窄测试映射（§6.5）、阻力清单上线（§6.7） | 门面/端口/真源类零豁免检查通过；无跨 feature 深层 import；改一个 feature 其余零命中；新增依赖有台账 |
| **P4 canvas2 模块** | 按 §7 接三门面，先 `text` 节点，再按后端放开顺序推进 | §7.4 五条验收；未改老项目任何文件 |
| **P5 质量门禁固化** | 把前四批的守卫、体积基线、key 门禁纳入 CI；补齐窄测试与契约测试覆盖 | 全部门禁在 CI 生效；build 与窄测试通过；基线只收紧 |

**每批纪律**：类型检查 + 窄测试 + build + 守卫 + 体积对比；不跑全量；不把未验证项写成"已通过"；实现搬到哪里，覆盖它的测试就写到哪里。**不做 E2E**（见 §1.2）。

---

## 9. 已裁决项（2026-12-14 用户拍板）

> 本节是**裁决记录**，不是待办；两项均已拍板，**无待定项**。P0 不再有"裁定待定项"动作，直接按本节落地门禁。

| # | 问题 | 裁决 | 落地位置 |
| --- | --- | --- | --- |
| ① | 语言切换是否做无 reload？ | **做无 reload**：从第一天禁模块级 `translate()`；文案与格式化在渲染期求值，经 `languageChanged` 原地重渲染，页面状态保留；目标语言 chunk 失败维持原语言、不 reload | §2.3、§5.1 第 5 条、§5.2 实现约束、§5.3 |
| ② | 后台是否切 AntD？ | **不切**：Radix + shadcn 通吃工作台与高密度后台；后台 Table / Form 由 TanStack Table + react-hook-form + zod 补齐，不引入任何第二套体系 | §3.2（含组合方案与禁令） |

**两条裁决的共同依据**：新项目是从零建，能直接选"代码所有权 + 体系单一"和"第一天禁模块级 `translate()`"这两条从老项目看代价很高、从零看几乎零成本的路径。不需要灰度、兼容或并存期。

---

## 10. 侦察素材索引（老项目只读）

> 归档说明（2026-12-14）：下表"加载/缓存历史实测""前端能力包审计"两行所列的 `frontend-*`、`canvas-*` 侦察稿已在设计定稿后清理归档；其结论已分别沉淀进 §4、§5、§6.9 / §6.10 与新项目裁决，表中文件名仅作历史出处标记，不再是有效链接。正文各处 `文件:行号` 证据同理，仅供追溯，不必据以打开原稿。

| 主题 | 文件 |
| --- | --- |
| 后端设计思想参考 | `canvas2/README.md`、`01-module-map.md`、`04-connection-projection.md`、`05-facades-and-consumers.md`、`domain-package-discipline-2026-12-14.md` |
| 老项目架构现状 | `docs/design/architecture-current-state-2026-12-11.md`、`AGENTS.md` §3、§4、§6、§8 |
| 加载/缓存历史实测 | `docs/design/frontend-pseudo-static-and-load-opt-research-2026-12-09.md`、`frontend-load-opt-remaining-2026-12-09.md`、`frontend-canvas-load-perf-2026-12-09.md`、`i18n-on-demand-resources-plan-2026-12-09.md` |
| 前端能力包审计 | `docs/design/frontend-capability-package-audit-2026-12-08.md` |
| 具体代码证据 | `web/package.json`、`web/index.html`、`web/vite.config.ts`、`web/src/main.tsx`、`web/src/router.tsx`、`web/src/routes/workspace-route-modules.ts`、`web/src/i18n/{index,resources,areas,locales}.ts`、`web/src/lib/chunk-recovery.ts`、`web/scripts/architecture-guard.mjs` |
