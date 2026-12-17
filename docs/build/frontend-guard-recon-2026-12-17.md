# 前端架构守卫与全量 feature 只读侦察（2026-12-17）

> 定位：**只读侦察，不施工**。回答"现有守卫守住了 §7 / §7.12 的哪些性质、还缺哪些可机械判定的边界、存量违规/欠账落在哪、建议怎么补守卫与排修复"。
> 口径：本报告未修改 `web/scripts/guard.mjs`、任何测试、源码或既有文档，未执行任何 git 写操作；唯一新增文件即本报告。证据以当前磁盘代码为准，行号供追溯，符号名优先。
> 对照基线：`AGENTS.md` §7（前端纪律）、§7.12（前端域包与能力包同等解耦，2026-12-17 裁决）、`web/scripts/guard.mjs` 实际编号。

---

## 0. 一页结论

| # | 问 | 答 | 主要证据 |
| --- | --- | --- | --- |
| 1 | 现有守卫有没有硬数量闸门？ | **没有**。G1–G18 + declaration-mirror + no-hardcoded-type 全部按**性质/依赖方向**判；仅有 3 处 advisory 观测（多取数入口 ≥2、常量表 ≥3、文件 >400 行点名），都不失败。bundle-guard 同理，体积/模块数只报告。 | `web/scripts/guard.mjs`（`HOOK_SOURCE_MIN`、`TABLE_MIN`、`SIZE_REVIEW_LINES` 均走 `warnings`/报告）；`web/scripts/bundle-guard.mjs` |
| 2 | §7.12 两条跨域边（门面边 / 端口边）当前存量如何？ | **当前存量为零跨域 import**：12 个 feature 之间没有任何 `@/features/<other>` 或相对跨域引用；feature 也不 import `@/app`、`@/services/*`（仅 canvas `api/` 线合同适配例外）。但**守卫只拦深路径，不拦跨域门面值导入**，没有防线。 | 见 §4 逐域"跨域 import"列；`guard.mjs` G1 |
| 3 | §7.12 端口纪律现状？ | **未守**：8 个域端口声明整域 `available: boolean`；`DramaPorts` / `AdminPorts` / `AccountPorts` / `AgentTransport` / `SkillsPorts` 等是扁平多轴依赖袋；多个写操作端口返回 `Promise<boolean>` / `Promise<X \| null>`；导航/跨域动作混进 generation 端口；agent 端口落在 `api/ports.ts` 而非约定的 `model/ports.ts`。 | §4 各域 A/B/C/J 条；端口文件清单见 §3.2 |
| 4 | feature 内路由耦合现状？ | **5 处** feature 直接用 `react-router-dom` 或 `window.location`：admin 2、account 1、ecommerce 1、canvas 1。当前守卫名册（G4）不含路由库与 `window.location`，G16 只查 JSX 共现，hook/页面层漏网。 | §4 B1、A1、H4、E1；`guard.mjs` G4/G16 |
| 5 | 适配器落点现状？ | 基本合规：hooks/ui/model/messages 不 import `@/services/`；唯一导入 services 的是 `canvas/api/http-transport.ts`（既有 wire 适配落点，G16 注释约定允许）。但没有一条显式规则把"hooks/ui/model/messages 禁直连 services"写成守卫。 | §4 E4；`guard.mjs` G3/G16 |
| 6 | 写操作可分类结果现状？ | 未守。端口层含糊返回集中在 drama / creation / skills / tasks；hook 层进一步传播到 shortplay / workbench / ecommerce。合规样例已存在：`app/auth-scene/api/ports.ts` 用判别联合 `{ ok: true } \| { ok: false; failure }`；canvas `transport.apply` 返回分类化 `Receipt`。 | §4 各域"写返回"条；`web/src/app/auth-scene/api/ports.ts` |
| 7 | 最优先补的机械规则 | ① 跨域门面纯度；② feature 禁路由库/`window.location`；③ 端口类型纯洁（不引别域/services/后端类型）；④ 写操作禁 `Promise<boolean>`/`Promise<X\|null>`；⑤ 整域 `available` 布尔禁用；⑥ hooks/ui/model/messages 禁 import services。拆分依赖袋先 advisory 观测，不按接口数/方法数判红。 | §6 建议清单 G19–G27 |

---

## 1. 侦察范围、方法与口径

### 1.1 扫描面

- 守卫与脚本：`web/scripts/guard.mjs`、`guard.test.ts`、`gen-i18n.mjs`、`gen-i18n.test.ts`、`i18n-registry.test.ts`、`bundle-guard.mjs`、`bundle-guard.test.ts`、`design-tokens.mjs`、`design-tokens.test.ts`、`i18n-drift.mjs`；`web/package.json` 脚本链。
- 前端源码：`web/src/features/{account,admin,agent,assets,canvas,creation,drama,ecommerce,shortplay,skills,tasks,workbench}/**`（canvas 只看不改，用于了解现状）；`web/src/app/**`（含 `auth-scene/`、`routes/`、`layout/`、`providers/`）；`web/src/services/**`、`web/src/shared/**`、`web/src/lib/**`。
- 扫描手段：静态扫 import/export 规范、正则匹配路由库与 IO 符号、读端口文件签名、核对守卫规则编号与夹具组织。未运行 build/test/守卫（避免改动判定环境；存量问题以源码静态证据为准）。

### 1.2 判定口径

- **硬判**：规则失败即退出非零，CI 红。
- **advisory / 观测**：只出报告或 warning，不判红（对应 AGENTS.md §2.1：数字只作观测，结构问题按性质判）。
- **可机械判定**：静态扫 import、语法、类型签名即可区分；**需评审**：轴归属、语义纯不纯、失败语义是否分类化，规则只能给信号不能直接定案。

---

## 2. 现有守卫盘点

### 2.1 verify 脚本链（`web/package.json`）

| 脚本 | 命令 | 角色 |
| --- | --- | --- |
| `i18n:check` | `node scripts/gen-i18n.mjs --check` | 注册表生成漂移检查（按 feature 归因） |
| `typecheck` | `tsc --noEmit` | 类型检查 |
| `test` | `bun:test` | 窄测试 |
| `build` | `vite build` | 产物构建 |
| `guard` | `node scripts/guard.mjs` | 架构静态守卫（G1–G18 + 镜像/硬编码类型） |
| `size` | `node scripts/bundle-guard.mjs` | 产物归属与分组守卫 |
| `verify` | `i18n:check && typecheck && test && build && guard && size` | 收尾串联 |

### 2.2 guard.mjs 检查清单（按实际编号）

| 编号 | 判定性质 | 硬判 / advisory | 覆盖内容 | 数量阈值 |
| --- | --- | --- | --- | --- |
| G1 | 依赖方向（门面边纯度，部分） | 硬判 | feature 内禁 `@/features/<x>/<sub>` 深层 import；`messages/` 生成注册表豁免 | 无 |
| G2 | 依赖方向 | 硬判 | feature 禁 import `@/app` | 无 |
| G3 | 子模块方向 | 硬判 | `model/` 不 import `services/ui/hooks/api/react`；`ui/` 不 import `services` | 无 |
| G4 | IO 能力名册 | 硬判 | features/** 内禁 `fetch` / `EventSource` / `localStorage` / `sessionStorage` / `localforage` / `crypto.randomUUID` / `indexedDB` | 无 |
| G5 | 运行时内核 | 硬判 | 禁模块级 `t()` / `translate()`（入口 gate 无法取消） | 无 |
| G6 | 文案真源 | 硬判 | feature / app 源码禁硬编码 CJK 字面量（messages、测试除外） | 无 |
| G7 | 门面形态 | 硬判 | `features/<x>/index.ts` 只许再导出，禁内联实现/业务逻辑 | 无 |
| G8 | 目录黑名单 | 硬判 | 域根禁 `domain/application/adapters/ports/shared/common/pkg/utils` | 无 |
| G9 | i18n 真源 | 硬判 | 调用的 key 必须在注册表；禁模板字符串 key | 无 |
| G10 | 依赖方向 | 硬判 | `services/shared/lib` 不得 import `features` | 无 |
| G11 | 双主题 token | 硬判 | light / dark 两套颜色 token 齐备，缺一边即红（`design-tokens.mjs`） | 无 |
| G12 | 色值字面量 | 硬判 | 禁 hex / rgb / rgba / hsl / hsla / oklch 等色值字面量（测试、palette 注册表除外） | 无 |
| G13 | 设计系统 | 硬判 | 禁 Tailwind 旁路色板族（red/blue/green…）与 `white`/`black` | 无 |
| G14 | 主题单一实现 | 硬判 | `bashcanvas:theme` / `data-theme` / `prefers-color-scheme` / `matchMedia` 只允许出现在 `app/providers/theme-provider.tsx` | 无 |
| G15 | token 声明 | 硬判 | `var(--bc-*)` / `var(--canvas-*)` 引用必须已在 `styles.css` 声明 | 无 |
| G15b | 运行时变量登记 | 硬判 | `var(--vp-*)` 与 `setProperty(--vp-*)` 必须在运行时变量登记表内 | 无 |
| G16 | 单一职责（§7.10） | 硬判 | 禁共现：JSX+IO / JSX+全局监听 / JSX+仓创建 / JSX+契约校验 / JSX+文案表；messages 只文案；hooks 不反向 ui；ui 不取 model 写函数；api 不夹带业务规则；页面装配不带校验/取数/深路径 | **advisory**：`hookSources ≥ 2`、`tableExports ≥ 3` 出 warning；文件 >400 行只进 top-10 报告 |
| G17 | canvas 内核 | 硬判 | 全域 rAF 必须走 `useFrameScheduler` 单点 | 无 |
| G18 | canvas 依赖方向 | 硬判 | `viewport-controller/` 不得 import `ui/`、`node/`、`canvas.ts` | 无 |
| declaration-mirror | 声明单一真源 | 硬判 | `field-declarations` 必须 import 生成物；禁 `path:` 字面量；禁 `nodePanel.field.*` 映射；禁按字段名分派 | 无 |
| no-hardcoded-type | 设计 token | 硬判 | 禁任意值字号/行高、内联 `fontSize`、Tailwind 默认字号/行高类 | 无 |

### 2.3 其他脚本守卫

| 脚本 | 判定 | 说明 |
| --- | --- | --- |
| `bundle-guard.mjs` B1 | 硬判 | 产物模块必须归属 `entry` / `routes` / `vendor` / `features` 之一 |
| B2 | 硬判 | 同名 chunk 不得跨分组重复 |
| B3 | 硬判 | 产物边不得 import 未记录的 source chunk |
| 模块数 / 来源分布 / 重复 chunk 名 | advisory | 只进报告，不判红 |
| `gen-i18n.mjs` | 硬判（`--check`） | 注册表 key 与 messages 源漂移；`i18n-drift.mjs` 按 feature 归因 |
| `design-tokens.mjs` | 硬判 | 见 G11/G15/G15b；测试用纯函数输入字符串断言 |

### 2.4 数量闸门现状核对（§7.12 ⑥）

- 现有硬判规则**没有一条**以端口数、接口数、文件数、行数、方法数作为准入条件。
- 现存数字用法均为 §2.1 合法口径：观测阈值（G16 多来源/常量表/400 行）、事实规模（产物模块分布）、显式举例。
- **建议**：新增检查继续保持这一口径；任何"超过 N 个端口接口/方法"的写法都应落 advisory，不进失败分支。

---

## 3. §7 / §7.12 对照：已守与未守

### 3.1 已守的性质

| §7 / §7.12 要求 | 现有守卫 | 现状备注 |
| --- | --- | --- |
| 深层路径禁止（G1） | G1 | 拦 `@/features/<x>/<sub>`；messages 生成注册表豁免 |
| 门面只再导出（§7.2 index.ts） | G7 | 门面文件禁内联实现/业务逻辑 |
| 子模块方向（ui→hooks→model→lib；api→services/model） | G3 | model 纯净、ui 不取 model 写函数；hooks 不反向 ui |
| IO 名册（§7.3 / §7.12 ⑤） | G4 | 名册覆盖网络/持久化/会话标识；**名册不全**（见 3.2） |
| 页面装配只做装配（§7.10） | G16 | 页面装配文件禁校验/取数/深路径；JSX 禁共现 IO/监听/仓/校验/文案表 |
| 声明单一真源 / 跨端清单（§2.1） | declaration-mirror | 字段表→生成物；禁第二份映射表 |
| token 双主题 / 无硬编码色值 / 主题单一实现（§7.5） | G11–G15b、G14 | 主题写死在 `theme-provider.tsx` |
| 底层不反向依赖 feature | G10 | services/shared/lib 不 import features（静态扫描干净） |
| feature 不进 app | G2 | 当前无 feature import `@/app` |
| i18n 运行时唯一内核 / 文案共置 | G5、G6、G9、gen-i18n | 模块级 `translate()` 禁；key 必须注册 |
| 产物归属 | B1–B3 | 工程化边界 |

### 3.2 未守 / 有缺口的性质

| 编号占位 | §7.12 要求 | 缺口描述 | 可否机械判定 |
| --- | --- | --- | --- |
| G19 | ① 跨域门面边纯度：只允许纯类型/纯常量/纯函数；禁内部子层与实现 | G1 只拦深路径；跨域 `@/features/<other>` 门面值导入（hook/store/page/api 实现经门面被引用）不拦。当前存量为零，但无防线 | 部分可：解析目标文件所在子层（hooks/ui/messages/api/store）即可机械判；"函数是否纯、是否夹带私有语义"需评审 |
| G20 | ② 端口声明位置：`model/ports.ts` | agent 端口落在 `api/ports.ts`；其余 11 域在 `model/ports.ts` | 可（路径白名单） |
| G21 | ② 端口类型纯洁：参数/返回只收本域自有类型，不引别域/后端能力包类型 | 无守卫；当前静态扫描 ports 文件均只相对 import 本域 `./types`，无外部 import，但无防线 | 可（ports.ts import 规范 + 外部类型引用扫描） |
| G22 | ② 端口按能力轴切分，不打包依赖袋；禁整域单 `available: boolean` | 8 个端口声明整域 `available`；多个扁平接口混多轴。轴归属拆分需评审；`available` 布尔本身可机械判 | `available` 可机械判；依赖袋只能出信号（方法词表跨轴），advisory |
| G23 | ③ feature 内禁路由耦合（`react-router-dom` / `window.location` / `history`） | 无守卫；G4 名册不含路由；G16 只查 JSX 共现，hook 层漏网。存量 5 处 | 可（import 规范 + `window.location`/`window.history`/`useNavigate`/`useLocation`/`useSearchParams` 符号扫描） |
| G24 | ④ 写操作返回可分类结果，禁 `Promise<boolean>` / `Promise<X\|null>` 含糊失败 | 无守卫；端口层与 hook 层均有存量。读操作 `null`（实体缺失）与写操作失败语义需区分 | 可（方法名动词 + 返回类型签名）；读操作 `null` 建议 advisory |
| G25 | ⑤ 适配器只落 `app/` 与 `services/`；feature 内禁直连实现 | G3/G16 部分覆盖（ui 不 import services、api 不夹带规则）；缺一条显式规则：hooks/ui/model/messages 禁 import `@/services/*`，feature/api 仅可导入 services 线合同 | 可（按子层 × import 前缀白名单） |
| G26 | ② 端口轴清单观测 | 无守卫；建议按端口接口列方法名/词表，跨轴词表（导航、下载、素材选择、报价、生成）出现在非同族端口 → advisory 评审 | 部分可（词表启发），不按方法数判红 |
| G27 | IO 名册补全 | G4 名册缺：`navigator.clipboard`、`URL.createObjectURL`/`revokeObjectURL`、`document.createElement`、`window.innerWidth`/`devicePixelRatio`/`getComputedStyle`、`MutationObserver`、`document.visibilityState`、`window.location.search`。设备 IO 与网络/持久化是否都走端口需先裁定 | 符号扫描可；归属级别（硬判/advisory）待裁定 |
| G14 补口 | 主题态单一归属 | G14 拦 `matchMedia`/`data-theme`/`prefers-color-scheme` 直读，但不拦 `MutationObserver` 观察 `.dark` class、`classList.contains('dark')` 读取主题态 | 部分可 |

### 3.3 端口文件落点现状（§7.12 ②）

| 域 | 端口文件 | 顶层 `available` | 端口组织形态 |
| --- | --- | --- | --- |
| account | `model/ports.ts` | 无 | 扁平单接口，9 轴混合 |
| admin | `model/ports.ts` | 无 | 扁平单接口，A–H 8 轴、30 方法 |
| agent | **`api/ports.ts`**（偏离约定） | 无（unavailable 实现内联 `available:false`，见 `api/unavailable-ports.ts:29`） | `AgentPorts` 含 `accountScope` + `transport`；`AgentTransport` 扁平 8 轴 |
| assets | `model/ports.ts` | 有（`:90`） | 轴分组 + 轴级空值 `ark`/`external`（`:98/:99`），模式不统一 |
| canvas | `model/ports.ts` | 无 | 轴分组：transport/clock/projection/files/viewportPreference |
| creation | `model/ports.ts` | 有（`:20`） | 扁平单接口，10 轴 |
| drama | `model/ports.ts` | 有（`:22`） | 扁平单接口，14 方法 |
| ecommerce | `model/ports.ts` | 有（`:81`） | 分组 catalog/assets/generation/quote；generation 内混导航/下载/跨域动作 |
| shortplay | `model/ports.ts` | 有（`:73`） | 分组 projects/assets/settings/vocab/canvas |
| skills | `model/ports.ts` | 有（`:22`） | 扁平单接口，11 轴 |
| tasks | `model/ports.ts` | 有（`:49`） | 分组 catalog/actions/sync/meta |
| workbench | `model/ports.ts` | 有（`:64`） | 分组 catalog/assets/generation/quote；generation 内混跨域动作 |
| auth-scene（装配层） | `app/auth-scene/api/ports.ts` | 无 | 判别联合结果，合规样例 |

---

## 4. 逐域违规 / 欠账清单

> 难度：低 = 局部机械改动；中 = 牵动端口签名与调用方；高 = 端口轴拆分 + 装配改造。
> "可机械判定"：是 = 静态扫即可定位；否/部分 = 需评审语义。
> 每条标注归属域；未列条目的域表示该项静态扫描干净。

### 4.1 account

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| AC-1 | 路由耦合：`useSearchParams` 读写 URL 查询参数 | `features/account/hooks/use-settings-section.ts:1`（import）、`:10`（`useSearchParams`）、`:15/:17`（`setSearchParams` 写回） | §7.12 ③ 路由耦合 | 低 | 是 |
| AC-2 | 依赖袋：单接口混 featureFlags / profile / preferences / modelDefaults / promptTemplates / agentMemory / feedbacks / referralOverview / referralRecords / exportDiagnostics 9 轴 | `features/account/model/ports.ts:22–46` | §7.12 ② 端口轴 | 中 | 部分（词表信号） |
| AC-3 | 写返回含糊：`exportDiagnostics` 返回 `Promise<{ bundleId } \| null>` | `features/account/model/ports.ts:42–45` | §7.12 ④ | 中 | 是 |
| AC-4 | 读操作 null 表缺失：`getProfile` / `getPreferences` / `getReferralOverview` 返回 `Promise<X \| null>` | `features/account/model/ports.ts:26,28,38` | 失败语义（建议 advisory，评审区分"实体缺失"与"失败"） | 中 | 是 |
| AC-5 | 设备 IO：`navigator.clipboard` 直调 | `features/account/hooks/use-copy-text.ts:14–16` | §7.12 ⑤ / G4 名册缺口 | 低 | 是（符号扫描）；是否端口化待裁定 |
| AC-6 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.2 admin

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| AD-1 | 路由耦合：`useLocation` 读 `location.pathname` | `features/admin/hooks/use-admin-route.ts:1`（import）、`:9–10`（`useLocation` / `location.pathname`） | §7.12 ③ | 低 | 是 |
| AD-2 | 路由耦合：`Link` 跳转他域路由 | `features/admin/ui/admin-shell.tsx:2`（import）、`:34–35`（`<Link to={config.route}>`） | §7.12 ③ | 低 | 是 |
| AD-3 | 依赖袋：单接口 30 方法跨 A–H 八轴（清单/详情/策略/积分/配置/电商/分析/诊断） | `features/admin/model/ports.ts:19–63` | §7.12 ② | 高 | 部分 |
| AD-4 | 读操作 null：`list*` 返 `Promise<AdminListPage<AdminRow> \| null>`；`get*` 返 `Promise<AdminRow \| null>` | `features/admin/model/ports.ts:21–25,28–29,32–34,35,38–43,46–49,52–53,56–58,61–62` | 失败语义（advisory） | 中 | 是 |
| AD-5 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.3 agent

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| AG-1 | 端口位置偏离：端口在 `api/ports.ts`，非约定 `model/ports.ts` | `features/agent/api/ports.ts`；`features/agent/model/` 下无 `ports.ts` | §7.12 ② 落点 | 低 | 是 |
| AG-2 | 依赖袋：`AgentTransport` 混会话快照 / 消息发送 / 事件订阅 / 审批裁决 / 模型目录 / 技能目录 / 历史会话 8 轴 | `features/agent/api/ports.ts:51–75` | §7.12 ② | 中 | 部分 |
| AG-3 | 媒体/设备 IO：`createObjectURL` / `document.createElement` / `revokeObjectURL` 直调下载文件 | `features/agent/hooks/use-debug-export.ts:16,17,21` | §7.12 ⑤ / G4 名册缺口 | 中 | 是；是否端口化待裁定 |
| AG-4 | 设备 IO：`navigator.clipboard` | `features/agent/hooks/use-copy-text.ts:21–22` | §7.12 ⑤ | 低 | 是 |
| AG-5 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.4 assets

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| AS-1 | 整域 `available` 布尔；与轴级空值模式并存不统一 | `features/assets/model/ports.ts:90`（`available: boolean`）；轴级空值 `ark: :98`、`external: :99` | §7.12 ② 可用性表达 | 低 | 是 |
| AS-2 | 端口轴划分：catalog / quota / ingest / access / deletion / probe / ark / external，分组较清晰，未见跨轴词表 | `features/assets/model/ports.ts:23–99` | 观测项 | — | — |
| AS-3 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.5 canvas（只看不改）

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| CA-1 | 路由耦合：性能探针直读 `window.location.search` | `features/canvas/hooks/use-perf-probe.ts:34`（注释 `:15` 提及 localStorage 已被 G4 禁止） | §7.12 ③ | 低 | 是 |
| CA-2 | 主题态直读：同 AG-5 | `features/canvas/hooks/use-theme-signature.ts:15,25` | G14 补口 | 低 | 部分 |
| CA-3 | 线适配器落点：`api/http-transport.ts` 导入 `@/services/api/canvas` 与 `@/services/api/http`（既有 wire 适配，G16 注释约定允许） | `features/canvas/api/http-transport.ts:11–12` | 合规样例，登记对照 | — | — |
| CA-4 | 端口形态：`CanvasSessionPorts` 轴分组清晰（transport / clock / projection / files / viewportPreference / accountScope）；`transport.apply` 返回分类化 `Receipt` | `features/canvas/model/ports.ts:61–69` | 合规样例 | — | — |
| CA-5 | 设备 IO：`navigator.clipboard` | `features/canvas/hooks/use-canvas-clipboard.ts:10` | G4 名册缺口 | 低 | 是 |
| CA-6 | 跨域 import：无 | — | — | — | — |

### 4.6 creation

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| CR-1 | 整域 `available` 布尔 | `features/creation/model/ports.ts:20` | §7.12 ② | 低 | 是 |
| CR-2 | 依赖袋：单接口混模板 / 模型 / 提交 / 历史 / 改名 / 删除 / 导出 / 报价 / 画布交接 / 欢迎门禁 10 轴 | `features/creation/model/ports.ts:18–51` | §7.12 ② | 中 | 部分 |
| CR-3 | 写返回含糊：`submitGeneration` 返 `Promise<{ taskId } \| null>`；`renameConversation` / `deleteConversation` 返 `Promise<boolean>`；`exportConversation` 返 `Promise<string \| null>`；`handoffToCanvas` 返 `Promise<CanvasHandoff \| null>`；`welcomeEnabled` 返 `Promise<boolean>` | `features/creation/model/ports.ts:29,35,38,41,47,50` | §7.12 ④ | 中 | 是 |
| CR-4 | 跨域交接动作混入本域端口：`handoffToCanvas` | `features/creation/model/ports.ts:47`；消费 `features/creation/ui/landing/agent-entry.tsx:5`（占位未接线） | §7.12 ② 跨域动作 | 中 | 部分 |
| CR-5 | hook 级传播：`submit` 返 `Promise<boolean>`；`exportEntry` 返 `Promise<string \| null>` | `features/creation/hooks/use-creation-session.ts:18,27`；`features/creation/hooks/use-history-drawer.ts:28,94` | §7.12 ④ | 中 | 是 |
| CR-6 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.7 drama

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| DR-1 | 整域 `available` 布尔 | `features/drama/model/ports.ts:22` | §7.12 ② | 低 | 是 |
| DR-2 | 扁平依赖袋：14 方法跨项目列表/详情、剧集、角色、收件箱、队列、模型目录、报价、写操作、画布交接 | `features/drama/model/ports.ts:20–68` | §7.12 ② | 高 | 部分 |
| DR-3 | 写返回含糊：`createProject` 返 `Promise<{ projectId } \| null>`；`saveDraft` / `deleteProject` / `renameEpisode` / `addEpisode` / `deleteEpisode` 返 `Promise<boolean>`；`handoffToCanvas` 返 `Promise<{ canvasId } \| null>` | `features/drama/model/ports.ts:49,52,55,58,61,64,67` | §7.12 ④ | 中 | 是 |
| DR-4 | 读操作 null：`getProject` 返 `Promise<DramaProject \| null>` | `features/drama/model/ports.ts:28` | 失败语义（advisory） | 中 | 是 |
| DR-5 | 跨域交接动作混入端口：`handoffToCanvas` | `features/drama/model/ports.ts:67` | §7.12 ② | 中 | 部分 |
| DR-6 | hook 级传播：`submit` 返 `Promise<{ projectId } \| null>`；`saveDraft` 返 `Promise<boolean>`；studio `handoffToCanvas` 返 `Promise<{ canvasId } \| null>` | `features/drama/hooks/use-drama-draft.ts:21,22,79,84`；`features/drama/hooks/use-drama-studio.ts:40` | §7.12 ④ | 中 | 是 |
| DR-7 | 装配层已注入导航回调：`onNavigate` 由 `app/routes/drama-route.tsx:13` 传入；端口内 `handoffToCanvas` 与该回调并存，需裁定归属 | `app/routes/drama-route.tsx:13`；`features/drama/model/ports.ts:67` | 架构待裁定 | 中 | 否 |
| DR-8 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.8 ecommerce

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| EC-1 | 整域 `available` 布尔 | `features/ecommerce/model/ports.ts:81` | §7.12 ② | 低 | 是 |
| EC-2 | generation 端口轴混合：提交 / 轮次 / 重试 / 取消 / 方向 / 项目 / 草稿 / 删除之外，混入跨域导航 `openVideoWorkbench` / `openAssetLibrary` 与媒体下载 `downloadZip` / `downloadLongImage` | `features/ecommerce/model/ports.ts:55–72`（导航 `:69,:71`；下载 `:66,:67`） | §7.12 ② 跨轴 + 跨域动作 | 中高 | 部分（词表信号） |
| EC-3 | 条件 Hook：`props.initialUrlParams ?? useEcommerceUrlParams()` —— Hook 在条件分支内调用，违反 React 规则 | `features/ecommerce/ui/ecommerce-page.tsx:41` | React Hook 规则 / §7.10 | 中 | 是（`?? use` / 条件表达式内 Hook 模式） |
| EC-4 | 路由耦合：直读 `window.location.search` | `features/ecommerce/hooks/use-ecommerce-url-params.ts:13`（纯解析在 `model/rules`，注释 `:7`） | §7.12 ③ | 低 | 是 |
| EC-5 | hook 级读返回：`load` 返 `Promise<EcommerceDraft \| null>` | `features/ecommerce/hooks/use-ecommerce-history.ts:13,46` | 失败语义（advisory） | 中 | 是 |
| EC-6 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.9 shortplay

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| SP-1 | 整域 `available` 布尔 | `features/shortplay/model/ports.ts:73` | §7.12 ② | 低 | 是 |
| SP-2 | 跨域交接动作：`ensureEpisodeCanvas`（转画布） | `features/shortplay/model/ports.ts:63–69` | §7.12 ② | 中 | 部分 |
| SP-3 | hook 级写返回：`save` 返 `Promise<boolean>`；`openEpisodeCanvas` 返 `Promise<string \| null>`；`submit` 返 `Promise<ShortplayProject \| null>` | `features/shortplay/hooks/use-shortplay-settings.ts:16,52`；`features/shortplay/hooks/use-shortplay-detail.ts:18`；`features/shortplay/hooks/use-shortplay-create.ts:43,87` | §7.12 ④ | 中 | 是 |
| SP-4 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.10 skills

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| SK-1 | 整域 `available` 布尔 | `features/skills/model/ports.ts:22` | §7.12 ② | 低 | 是 |
| SK-2 | 扁平依赖袋：技能目录 / 详情 / 安装 / 更新 / 收藏 / 加入 / 分类 / IDE 文件读写 / 插件目录 / 插件启停 / 插件设置 11 轴 | `features/skills/model/ports.ts:20–64` | §7.12 ② | 高 | 部分 |
| SK-3 | 写返回含糊：`installSkill` 返 `Promise<{ skillId } \| null>`；`updateSkill` / `toggleFavorite` / `toggleAdded` / `setPluginEnabled` / `savePluginSettings` 返 `Promise<boolean>`；`saveSkillFiles` 返 `Promise<{ revision, conflict } \| null>` | `features/skills/model/ports.ts:31–34,36–40,42,44,51–56,61,63` | §7.12 ④ | 中 | 是 |
| SK-4 | 读操作 null：`getSkillDetail` 返 `Promise<SkillItem \| null>` | `features/skills/model/ports.ts:29` | 失败语义（advisory） | 中 | 是 |
| SK-5 | hook 级传播：install / ide-session / plugin-center / editor-drawer 的 `submit` / `save` / `toggle` / `saveSettings` 返 `Promise<boolean>` | `features/skills/hooks/use-skill-install.ts:15,44`；`use-ide-session.ts:48,163`；`use-plugin-center.ts:20,24,69,100`；`use-skill-editor-drawer.ts:15,50` | §7.12 ④ | 中 | 是 |
| SK-6 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.11 tasks

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| TK-1 | 整域 `available` 布尔 | `features/tasks/model/ports.ts:49` | §7.12 ② | 低 | 是 |
| TK-2 | 写返回含糊（端口层）：`exportDiagnostics` 返 `Promise<{ bundleId } \| null>` | `features/tasks/model/ports.ts:32` | §7.12 ④ | 中 | 是 |
| TK-3 | hook 级写返回：`setMode` 返 `Promise<boolean>`；`cancel` 返 `Promise<boolean>`；`retry` / `recoverMedia` 返 `Promise<TaskItem \| null>`；`exportDiagnostics` 返 `Promise<string \| null>` | `features/tasks/hooks/use-task-sync.ts:9,45`；`features/tasks/hooks/use-task-actions.ts:8,9,10,12,27,44,62,96` | §7.12 ④ | 中 | 是 |
| TK-4 | 设备 IO：`navigator.clipboard` | `features/tasks/hooks/use-copy-text.ts:14–16` | G4 名册缺口 | 低 | 是 |
| TK-5 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.12 workbench

| ID | 问题 | 证据（文件:行号） | 性质 | 难度 | 可机械判定 |
| --- | --- | --- | --- | --- | --- |
| WB-1 | 整域 `available` 布尔 | `features/workbench/model/ports.ts:64` | §7.12 ② | 低 | 是 |
| WB-2 | generation 端口轴混合：跨域动作 `useAsReference`（选素材）、`makeVideo`（他域生成）与下载 `downloadOutput` 混入生成端口 | `features/workbench/model/ports.ts:52,53,54`；消费 `features/workbench/ui/workbench-page.tsx:71–83` | §7.12 ② 跨轴 + 跨域动作 | 中高 | 部分 |
| WB-3 | hook 级读返回：`useAsReference` 返 `Promise<WorkbenchSlotRef \| null>` | `features/workbench/hooks/use-workbench-batches.ts:22,76` | 失败语义（advisory） | 中 | 是 |
| WB-4 | 跨域 import / services 直连：无 | — | — | — | — |

### 4.13 app / auth-scene / 装配层

| ID | 问题 | 证据（文件:行号） | 性质 | 备注 |
| --- | --- | --- | --- | --- |
| AP-1 | 合规样例：端口结果用判别联合 `{ ok: true } \| { ok: false; failure }` | `app/auth-scene/api/ports.ts:24,31,40,47` | §7.12 ④ 参考实现 | 其他域改造可对齐此形状 |
| AP-2 | 路由与导航集中在装配层：`router.tsx`、`route-guards.tsx`、各 route 文件 `useNavigate`；`app-shell.tsx:2` 用 `NavLink` | `app/router.tsx`；`app/routes/route-guards.tsx`；`app/layout/app-shell.tsx:2`；`app/routes/drama-route.tsx:13` | 合规：导航归 app/ | feature 内不得反向复制 |
| AP-3 | 路由守卫空实现：`RequireAuth` / `RequireFeature` 当前直通，接线待办 | `app/routes/route-guards.tsx:10–22` | 未接线，非架构违规 | 待身份/策略包接入后填实 |
| AP-4 | 装配接线现状：除 canvas 经 `app/providers/canvas-session.tsx:35` 注入真实 transport 外，其余域页面缺省回退 `createUnavailable*Ports()`，真实适配器尚未落 app/services | 各 `features/<域>/api/unavailable-ports.ts`；`app/providers/canvas-session.tsx:35` | 现状观察 | 适配器落点纪律待接线时兑现 |

### 4.14 汇总：问题分布

| 类别 | 涉及域 | 机械可判 |
| --- | --- | --- |
| 整域 `available` 布尔 | assets, creation, drama, ecommerce, shortplay, skills, tasks, workbench（8） | 是 |
| 扁平依赖袋 | admin, account, agent, creation, drama, skills（6，高/中高） | 部分（词表信号，先 advisory） |
| 跨域动作混入生成端口 | creation, drama, ecommerce, shortplay, workbench（5） | 部分 |
| 写返回 `Promise<boolean>` / `Promise<X\|null>` | creation, drama, skills, tasks（端口层）；shortplay, workbench, ecommerce（hook 层传播） | 是 |
| 路由耦合 feature 内 | admin（2）、account、ecommerce、canvas（5 处） | 是 |
| 条件 Hook | ecommerce（1） | 是 |
| G4 名册外 IO | account, agent, tasks, canvas（clipboard）；agent（下载对象 URL）；canvas（像素/主题观测） | 是；级别待裁定 |
| 端口位置偏离 | agent | 是 |
| 跨域 import / services 直连 | 无存量 | — |

---

## 5. 守卫夹具 / 负例机制调研

### 5.1 现有测试组织

| 测试文件 | 被测对象 | 夹具方式 | 红→绿手法 |
| --- | --- | --- | --- |
| `web/scripts/guard.test.ts` | `guard.mjs` 全部 G 检查 | ① 共享违规树 `web/scripts/fixtures/violations/src/features/{alpha,beta}/**`，断言输出包含规则标签；② `mkdtempSync` 临时目录 + 单文件，先写违规断言红、再删违规断言绿；真实源码跑 `spawnSync` 必须 `status === 0` | 临时目录单文件改写；共享树按规则标签匹配 |
| `web/scripts/bundle-guard.test.ts` | `bundle-guard.mjs` | 内存构造 manifest / sidecar JSON 写临时目录，`--manifest` 指向 | 纯数据夹具，断言分组归属 |
| `web/scripts/gen-i18n.test.ts` | `gen-i18n.mjs` | 临时 root 含 messages 源，`--root` 指向；`--check` 漂移归因 | 临时目录 + `--root` |
| `web/scripts/design-tokens.test.ts` | `design-tokens.mjs` 纯函数 | 内联 CSS 字符串输入，断言 problems / 未声明变量 | 纯函数入参 |
| `web/scripts/i18n-registry.test.ts` | 注册表类型/对齐 | 真实生成产物 + 类型断言 | 生成链产物 |

### 5.2 共享违规树现状（`scripts/fixtures/violations/src/`）

- `alpha/`：`index.ts`（门面内联）、`model/bad.ts`（model 引 react/services）、`model/field-declarations.ts`（镜像）、`shared/placeholder.ts`（黑名单目录）、`ui/deep.ts`（深路径）、`ui/io.ts`（JSX+IO）、`ui/module-translate.ts`（模块级 translate）、`ui/palette.ts`（色值注册表例外）、`ui/theme-branch.ts`（主题分支）、`ui/token-typo.ts`（未声明 token）。
- `beta/`：`api/orchestration.ts`（api 业务规则）、`model/bad-field-dispatch.ts`（按字段名分派）、`ui/bad-field-labels.ts`（第二份文案表）、`ui/bad-hardcoded-type.tsx`（硬编码字号）、`ui/beta-page.tsx`（页面装配取数）、`ui/jsx-io.tsx`、`ui/jsx-listener.tsx`、`ui/jsx-messages.tsx`、`ui/jsx-schema.tsx`、`ui/jsx-store.tsx`、`ui/two-entries.tsx`（多主导出）、`ui/write-import.tsx`（ui 取 model 写函数）。

### 5.3 新检查夹具落点建议

1. **静态规则（G19–G25）**：复用 `guard.mjs --root <dir>` 与 `guard.test.ts` 两种夹具：
   - 跨域/路由/端口签名类：在共享违规树新增 `features/<fixture>/model/ports.ts`、`features/<fixture>/hooks/use-router.ts`、`features/<fixture>/ui/page.tsx` 等负例文件，断言输出带新规则编号；
   - 红→绿：临时目录单文件先写违规符号（如 `import { useOther } from '@/features/other'`），断言非零；改成类型/纯函数导入或删除后断言零。
2. **端口签名规则（G22/G24/G26）**：夹具用内联端口源码字符串走纯解析函数（仿 `design-tokens.test.ts`），断言命中动词 × 返回类型；真实源码跑出的存量清单先进 advisory，不进失败分支。
3. **fixture 纪律**：每个新检查至少一条"写错就红、删掉即绿"夹具；负例符号名不得复用生产域真实名；测试不读真实源码断言具体业务内容（真实源码只跑零违规基线）。

---

## 6. 建议新增 / 调整守卫检查清单

> 编号为占位（G19 起顺延）；级别按性质给"硬判"或"advisory"。所有规则禁止端口数/接口数/文件数/行数阈值。

### 6.1 建议硬判（机械边界清晰）

| 占位 | 规则 | 机械判定规则 | 反例 / 夹具 | 级别 | 备注 |
| --- | --- | --- | --- | --- | --- |
| G19 | 跨域门面纯度 | feature 内 `import ... from '@/features/<other>'`；解析被导入符号所在源文件：位于 `hooks/`、`ui/`、`messages/`、`api/` 实现文件、`store*.ts` → 红；位于 `model/` 的 type/const/function → 放行但留 advisory 评审 | 负例：`import { useOther } from '@/features/other'`；`import { OtherStore } from '@/features/other'` | 硬判（实现层引用）；纯函数跨域引用 advisory | 与 G1 互补：G1 拦深路径，G19 拦门面值逃逸 |
| G20 | 端口文件落点 | 端口声明文件必须在 `features/<x>/model/ports.ts`；`api/` 只放线合同与 unavailable 回退实现 | 负例：`features/agent/api/ports.ts` 声明 `XxxPorts` | 先 advisory 一轮（迁移期），归位后转硬判 | agent 需归位 |
| G21 | 端口类型纯洁 | `model/ports.ts`（及 api/ports）内 import 不得出现 `@/features/<other>`、`@/services/`、后端能力包路径；参数/返回值引用本域 `./types` | 负例：`import type { OtherDto } from '@/features/other'` | 硬判 | 当前存量为零，防线先行 |
| G23 | feature 禁路由耦合 | `features/**` 出现 `react-router-dom` import；符号 `window.location`、`window.history`、`useNavigate`、`useLocation`、`useSearchParams`、`history.push/replace` → 红；导航经 app/ 注入回调（`onNavigate` 等）或端口 | 负例：`import { useLocation } from 'react-router-dom'`；`window.location.search` | 硬判 | 存量 5 处先按 §7 排程修复，修复后转硬 |
| G24 | 写操作返回分类化 | 端口方法名命中写动词（submit/create/save/delete/update/rename/add/remove/toggle/install/set/retry/cancel/handoff/download/import…）且返回 `Promise<boolean>` 或 `Promise<X \| null>` → 红；应返回判别联合或分类错误类型 | 负例：`saveDraft(): Promise<boolean>`；`submit(): Promise<{ id } \| null>` | 硬判（写动词）；读操作 `null` advisory | 读/写动词表可配置，不按方法总数判 |
| G25 | 适配器落点 | `features/<x>/{hooks,ui,model,messages}/` 不得 import `@/services/*`；`features/<x>/api/` 仅可导入 `services/api` 线合同（http/wire schema），不得导入 `services/storage` 或其他实现 | 负例：`hooks/use-x.ts` 里 `import { http } from '@/services/api/http'` | 硬判 | 现仅 `canvas/api/http-transport.ts` 导入 services/api，符合例外 |
| G22a | 整域 `available` 布尔 | 端口接口顶层字段 `available: boolean` → 红；可用性按轴表达（轴级 `XxxPort \| null` 或端口内能力位） | 负例：`available: boolean` | 先 advisory 出存量，轴级端口改造完成后转硬判 | 8 个域存量 |

### 6.2 建议 advisory / 观测（不判红）

| 占位 | 规则 | 机械判定规则 | 级别 |
| --- | --- | --- | --- |
| G22b | 依赖袋轴清单 | 列出每个端口接口的方法名；跨轴词表（导航 `open*/navigate*/onNavigate`、下载 `download*`、素材选择 `pickRefs*/useAsReference`、报价 `quote*`、生成 `submit*/makeVideo*`）出现在非同族端口 → 评审提示 | advisory；不按接口数/方法数判 |
| G24b | 读操作 null | 读方法返回 `Promise<X \| null>` → 提示评审区分"实体缺失"与"失败" | advisory |
| G26 | IO 名册补全观测 | 纳入 `navigator.clipboard`、`URL.createObjectURL/revokeObjectURL`、`document.createElement`、`window.innerWidth/devicePixelRatio/getComputedStyle`、`MutationObserver`、`document.visibilityState`、`window.location`；先 advisory 出清单，设备 IO 是否端口化裁定后再定级 | advisory |
| G27 | 主题态直读观测 | `MutationObserver` 观察 documentElement class、`classList.contains('dark')` 读主题态 → 提示经 theme-provider 订阅 | advisory |
| G16 既有 | 文件规模 / 多来源 / 常量表 | 维持现状：只进 top-10 报告与 warning，不进失败分支 | advisory |

### 6.3 不建议做的检查

- 不设"每域端口接口数 ≤ N"、"每接口方法数 ≤ N"、"每文件行数闸门"类数量硬门（§2.1、§7.12 ⑥）。
- 不自动判定"函数是否纯"：跨域门面函数引用是否夹带私有语义，留评审。
- 不把读操作 `null` 一律判红：实体缺失是合法空值，失败语义才需要分类。

---

## 7. 存量处理建议与修复排程

### 7.1 处理原则

- **机械可判、改动局部**：先修，再把对应规则转硬判（路由耦合、条件 Hook、`available` 布尔、端口归位、适配器落点）。
- **需评审拆分**：依赖袋（admin / drama / skills 优先，account / agent / creation 次之）先登记债务条目，G22b advisory 出清单；拆分一批、转硬一批。
- **端口签名改造**：写返回改判别联合时，同批更新 hook 暴露形状、unavailable 回退实现与 mount/契约测试（测试是交付一部分）。
- **未接线域**：真实适配器尚未落 app/services，端口改造可先于接线；避免在 feature 内预制本地假成功链路。

### 7.2 建议排程

| 批次 | 内容 | 涉及域 / 文件 | 风险 |
| --- | --- | --- | --- |
| 批次 0：守卫先行 | 落地 G19/G21/G23/G25 硬判规则 + 夹具；G22a/G24/G26 先 advisory 跑存量清单；不改生产源码语义 | `guard.mjs`、`guard.test.ts`、fixtures | 低；纯静态规则，存量由 advisory 暴露 |
| 批次 1：低难度局部修复 | ① admin/account/ecommerce/canvas 路由耦合改为 app 注入回调或端口（G23 存量清零后转硬）；② ecommerce 条件 Hook 改无条件 Hook + 注入参数；③ agent 端口归位 `model/ports.ts`；④ 主题观测改 provider 订阅 | AD-1/2、AC-1、EC-4、CA-1、EC-3、AG-1、AG-5/CA-2 | 低–中；路由回调注入需 app/ 路由文件配合 |
| 批次 2：端口整形（按域） | 移除整域 `available`，改轴级可用性；拆分扁平依赖袋；跨域动作（导航/下载/素材选择/他域生成）从生成端口剥离到独立端口或回调；写返回改判别联合 | 优先 drama / admin / skills；其次 creation / account / agent / ecommerce / workbench / shortplay / tasks / assets | 中–高；牵动 hooks、ui、unavailable 实现与测试；逐域控制 blast radius（S6） |
| 批次 3：加固转硬 | advisory 存量清零后，G22a/G24/G26/G27 按裁定级别转硬；补全 IO 名册；复核 adapter 落点在真实接线时兑现 | 全部域 + app/services | 中；依赖批次 2 收尾 |

### 7.3 债务条目登记口径（待集成者编号）

建议对批次 2 未当场修复的依赖袋与含糊返回逐条登记：ID、证据路径:行号、根因（端口轴未拆 / 结果未分类）、归属域、影响路径、临时方案（unavailable 回退 + 缺口文案）、硬/软门禁、退出条件、负责人。硬门禁（幂等、权限、计费、数据完整性等）不适用本批；端口未分类属软门禁，接线前必须清零。

### 7.4 主要风险与注意事项

- **blast radius**：端口签名变更会拉动同域 hooks/ui/unavailable 实现；按域逐批改，避免跨域混批。
- **测试同步**：判别联合改造后，hook 测试与 fixture 的 `null`/`false` 断言需同批改写；不得用 skip 或放宽断言转绿。
- **导航归属**：feature 内不得自建 `useNavigate`/`window.location`；app 路由注入 `onNavigate` 回调先行，feature 只消费回调。
- **设备 IO 裁定**：clipboard、文件下载对象 URL、画布像素读取是否一律端口化，需集成者/设计先裁定；过度抽象会违反通用层准入判据。
- **canvas 例外**：`api/http-transport.ts` 导入 services/api 线合同是既有合规落点，G25 规则需保留该例外，不要一刀切禁止 feature/api 引 services/api。
- **不回写设计定稿**：本报告是侦察与排程输入；规则裁决与 §7.12 修订以 `docs/design/gen2/` 与 AGENTS.md 为准。

---

## 8. 未决事项（需集成者 / 设计裁定）

1. **设备 IO 端口化边界**：clipboard、下载 URL、`devicePixelRatio`/`getComputedStyle`、`visibilityState` 哪些走端口/回调，哪些属纯视图能力可留在 hook。
2. **跨域动作归属**：`openVideoWorkbench` / `openAssetLibrary` / `useAsReference` / `makeVideo` / `handoffToCanvas` 一类动作，是独立"导航/跨域引用"端口，还是 app 注入回调（如 `onNavigate`、`pickRefs`）——drama 现状两种并存（DR-7）。
3. **读操作 null 语义**：`Promise<X \| null>` 在"实体不存在"与"请求失败"之间是否需要区分类型；区分后读端口是否也改判别联合。
4. **agent 端口落点**：归位 `model/ports.ts` 还是修订 §7.12 允许 `api/ports.ts`（建议归位，与其余 11 域一致）。
5. **advisory 转硬判时点**：G22a（available）、G24（写返回）、G26（IO 名册）的转硬条件与批次归属。
