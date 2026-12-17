# 前端 §7.12 解耦守卫落地与存量债务台账（2026-12-17）

> 定位：记录 AGENTS.md §7.12「前端域包与能力包同等解耦（2026-12-17 裁决）」的守卫落地口径、`ecommerce` / `drama` / `workbench` 三域收口结果，以及其余存量问题的带 ID 债务条目。
> 依据：只读侦察报告 `docs/build/frontend-guard-recon-2026-12-17.md`；守卫 `web/scripts/guard.mjs`（G19–G27）。

---

## 1. 守卫落地口径（G19–G27）

| 规则 | 性质 | 级别 | 判定边界 |
| --- | --- | --- | --- |
| G19 | 跨域门面纯度（§7.12 ①） | **硬判** | feature 生产文件值导入其它 feature 门面：`import type` 放行；值导入经对方 `index.ts` 再导出解析，只有落在对方 `model/` 的纯值/常量放行；落 `ui/hooks/api/messages`、解析不到、默认/命名空间导入即红；深路径仍归 G1 |
| G20 | 端口文件落点（§7.12 ②） | advisory | 端口声明出现在 `model/ports.ts` 之外（如 `api/ports.ts`）出观测；存量迁移后转硬 |
| G21 | 端口类型纯洁（§7.12 ②） | **硬判** | `features/*/model/ports.ts` 与 `api/ports.ts` 只允许本域相对 import（`./`、`../` 且不出域）；`@/` 别域/服务/第三方包即红 |
| G22a | 整域 `available` 布尔（§7.12 ②） | advisory | 端口接口顶层字段 `available: boolean` 出观测；按轴改造后转硬 |
| G22b | 跨轴动作词混入同接口（§7.12 ②） | advisory | 跨轴动作词方法（`open*`/`navigate*`/`handoff*`/`ensureEpisodeCanvas`/`useAsReference`/`makeVideo`/`download*`/`pickRefs*`）与其它非动作方法同接口时提示评审；不按端口/方法数量判 |
| G23 | feature 路由耦合（§7.12 ③） | advisory | feature 生产文件 import `react-router(-dom)` 或使用 `window.location/history`、`useNavigate/useLocation/useSearchParams/useParams`、`history.push/replace` 出清单；存量清零后转硬 |
| G24 | 写操作含糊返回（§7.12 ④） | advisory | 端口声明文件中写动词方法（按语义前缀，不硬编码业务名）返回 `Promise<boolean>` 或 `Promise<X | null>` 出清单；改判别联合后转硬 |
| G24b | 读操作 `Promise<X | null>` | advisory | 非写动词读方法 `T | null` 单独清单，用于评审区分“实体缺失”与“请求失败” |
| G25 | 适配器落点（§7.12 ⑤） | **硬判** | `hooks/ui/model/messages` 禁 `@/services/*`；`api/` 仅允许 `@/services/api/*` 线合同（既有 `canvas/api/http-transport.ts` 合规放行），其它 services 即红 |
| G26 | IO 名册补全 | advisory | clipboard、对象 URL、`document.createElement`、视口尺寸/dpr/getComputedStyle、MutationObserver、visibilityState 只观测，是否端口化待设计裁定 |
| G27 | 主题态直读 | advisory | `classList.contains('dark'|'light')` 等直读信号出观测，应经 `theme-provider` 订阅 |

- 所有新规则均只按性质 / 依赖方向 / 签名语义判，**无任何端口数、接口数、文件数、行数、方法数硬门**；数量与词表命中只进 advisory。
- 每条检查均有夹具：G19/G21/G25 走临时目录“写错即非零、改写合规即 0”；G20–G27 advisory 走“出现 → 清理后消失且始终退出 0”。见 `web/scripts/guard.test.ts` 与 `web/scripts/fixtures/violations/**`。

## 2. 三域 §7.12 收口结果（本轮完成）

| 域 | 端口结构 | 写结果 | 路由/耦合 | 缺省不可用实现 | 状态 |
| --- | --- | --- | --- | --- | --- |
| ecommerce | 7 轴独立端口：`EcommerceCatalogPort / AssetPort / GenerationPort / ProjectPort / QuotePort / DeliveryPort / NavigationPort`；`accountScope` 独立字段 | 写/动作统一 `EcommerceResult<T>`（`ok/value` 或 `failure.reason ∈ unavailable/validation/conflict/notFound/unknown`）；文案 `ecommerce.error.*` | 删除 `use-ecommerce-url-params.ts`；`EcommercePage` 接收 `initialUrlParams` / `initialSearch`，由 `app/routes/ecommerce-route.tsx` 经 `useLocation()` 传 `location.search` | 删除 feature 内 `api/` 与 unavailable 工厂；未注入轴=不可用，保留 disabled/缺口占位 | 完成，窄测 22 pass |
| drama | 9 轴独立端口（项目读/剧集读/设定读/收件箱读/队列读/模型目录/报价/项目命令/剧集命令）；制作台用页面 DI 形状 `DramaWorkspacePorts`（各轴独立可选，非能力轴） | 写操作判别联合（`CreateProjectResult/SaveDraftResult/DeleteProjectResult/RenameEpisodeResult/AddEpisodeResult/DeleteEpisodeResult`），reason 同上；文案 `drama.reason.*` | `handoffToCanvas` 移出端口，改 `DramaCanvasHandoff` 回调 prop `onHandoff`（缺失即 disabled）；`onNavigate` 仍由 app 注入 | 删除 `api/unavailable-ports.ts`；未注入轴=不可用 | 完成，窄测 31 pass |
| workbench | 7 轴独立端口：`WorkbenchCatalogPort / AssetsPort / GenerationPort / QuotePort / OutputPort / ReferencePort / NavigationPort`；`accountScope` 独立 | 判别联合 `WorkbenchActionOutcome / WorkbenchSubmitOutcome / WorkbenchReferenceOutcome`，reason 同上；文案 `workbench.error.*` | `useAsReference`/`downloadOutput`/`makeVideo` 已分别剥离到 reference/output/navigation 轴；feature 无路由/window 耦合 | 删除 `api/unavailable-ports.ts`；未注入轴=不可用 | 完成，窄测 24 pass |

**集成裁决**：
- 可用性以“轴端口是否注入（可选）→ 缺省即不可用”表达；feature 不再携带任何默认/不可用适配器实现，也不在 `app/` 造空实现对象（否则会把缺省轴误判为已接入）。真实适配器后续只落 `app/` 或 `services/`。
- 三域新文案 key（`ecommerce.error.*` / `drama.reason.*` / `workbench.error.*`）已由集成者运行 `bun run i18n:gen` 入注册表（1768 keys × 2 locales）。

## 3. 剩余存量违规 / 债务条目

> 级别均为**软门禁**（不阻塞当前 `guard.mjs`/`verify`；advisory 只进观测清单）；接线真实适配器前必须清零或逐项评审。
> 证据路径以本轮守卫快照为准；行号供追溯，符号名优先。

| ID | 归属域 | 类别 / 规则 | 证据（文件:行） | 根因 | 影响路径 | 临时方案 | 退出条件 | 负责人 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| FE712-01 | account | G23 路由耦合 | `web/src/features/account/hooks/use-settings-section.ts:1,10,15,17` | 设置分区直接用 `useSearchParams` 读写 query | 设置页分区切换依赖 URL 库，测试/复用需 mock 路由 | 保持现状，advisory 清单记录 | 改由 app 注入 `section` 初始值 + `onSelectSection` 回调；G23 中 account 断言转绿 | account 域 owner |
| FE712-02 | account | G22 依赖袋 + G24/G24b + G26 | `web/src/features/account/model/ports.ts:22–46`（`AccountPorts` 10 方法聚合、`exportDiagnostics:43` 返 `Promise<{bundleId}|null>`、`getProfile:27/getPreferences:29/getReferralOverview:39` 返 `T|null`）；`hooks/use-copy-text.ts:14` clipboard；`api/unavailable.ts:36` feature 内默认工厂 | 端口未按能力轴切分；写结果未分类；读 null 语义未区分；设备 IO 直连 | 页面缺省走 feature 内不可用工厂，接线时需整袋实现 | 保留现有 unavailable 占位与缺口文案 | 拆账号/偏好/模型默认/模板/记忆/反馈/推广/诊断各轴；写返回判别联合；读 null 评审；adapter 移 `app/` 或 `services/` | account 域 owner |
| FE712-03 | admin | G23 路由耦合 + G22 依赖袋 + G24b | `web/src/features/admin/hooks/use-admin-route.ts:1,9–10`、`ui/admin-shell.tsx:2,34–35`；`model/ports.ts:19–63`（`AdminPorts` 8 轴 30 方法；30 处 `T|null` 读返回）；`api/unavailable-ports.ts` 默认工厂 | 路由解析在 feature 内直读 `useLocation`/`Link`；后台配置对象端口扁平聚合 | 后台 41 配置对象共用单端口，页面在 feature 内感知 pathname | 保留现有路由/空状态；advisory 清单记录 | pathname 与导航由 app 路由注入；端口按配置域/能力轴拆；读结果区分缺失/失败/未接入；adapter 移 `app/` | admin 域 owner |
| FE712-04 | agent | G20 端口落点 + G22b 轴混合 + G22 依赖袋 + G26 | `web/src/features/agent/api/ports.ts:1,51–75`（端口在 `api/`、`AgentTransport` 8 轴、`openSession` 与其它方法同接口）；`hooks/use-debug-export.ts:16,17,21`、`hooks/use-copy-text.ts:21`、`hooks/use-agent-panel-layout.ts:53`（对象 URL/`document.createElement`/clipboard/视口）；`api/unavailable-ports.ts` | 端口位置偏离约定；transport 混多轴与会话动作；设备 IO 直连 hook | agent 面板多适配器接入会被单 transport 绑定 | 现有 unavailable 标记语义保持 | 端口归位 `model/ports.ts` 并按会话/消息/订阅/审批/目录拆轴；设备 IO 裁定后端口化或登记豁免；adapter 移 `app/` | agent 域 owner |
| FE712-05 | assets | G22a 整域 available | `web/src/features/assets/model/ports.ts:91`（`AssetsPorts.available`，`:98–99` 另用轴级 null 模式不统一）；`api/unavailable-ports.ts` | 可用性用整域布尔表达，轴级可用性模式混用 | 页面/上传 hook 以整域开关控制所有能力轴 | 保持现状占位 | 去掉整域 `available`，各轴独立可选端口；统一轴级可用性；adapter 移 `app/` | assets 域 owner |
| FE712-06 | creation | G22a + G22 依赖袋 + G24 + G22b + 缺省工厂在 feature | `web/src/features/creation/model/ports.ts:18–51`（10 轴聚合；`:20 available`；`:29/:35/:38/:41/:47/:50` 写操作返 boolean/null；`:47 handoffToCanvas` 混端口）；`hooks/use-creation-session.ts:18`、`hooks/use-history-drawer.ts:24,27,28,94` hook 层传播；`api/unavailable-ports.ts:34,36` | 端口未按轴拆；写返回含糊；跨域交接混入生成端口 | 创建会话/历史/欢迎页共享整袋端口 | 保留 unavailable 占位 | 拆目录/生成/会话/历史/欢迎门禁等轴；写返回判别联合；handoff 改 app 回调；adapter 移 `app/` | creation 域 owner |
| FE712-07 | skills | G22a + G22 依赖袋 + G24 + G24b + 缺省工厂在 feature | `web/src/features/skills/model/ports.ts:20–64`（11 轴聚合；`:23 available`；`:31–63` 多处写返回 boolean/null；`:30 getSkillDetail null`）；`hooks/use-skill-install.ts:15,44`、`hooks/use-skill-editor-drawer.ts:15,50`、`hooks/use-ide-session.ts:48,163`、`hooks/use-plugin-center.ts:20,24,69,100`；`api/unavailable.ts` | 端口未按轴拆；写返回含糊并传播到 hook | 技能/插件/IDE 共用整袋端口 | 保留 unavailable 占位 | 按技能目录/详情/安装/IDE/插件拆轴；写返回判别联合；adapter 移 `app/` | skills 域 owner |
| FE712-08 | tasks | G22a + G24 + hook 传播 + G26 | `web/src/features/tasks/model/ports.ts:49–50`（`TasksPorts.available`）；`:33 exportDiagnostics` 返 `Promise<{bundleId}|null>`；`hooks/use-task-actions.ts:8–12,27,44,62,96`、`hooks/use-task-sync.ts:9,45`；`hooks/use-copy-text.ts:14` clipboard、`hooks/use-visibility-refresh.ts:16` visibilityState；`api/unavailable-ports.ts` | 整域可用性布尔；写结果未分类；设备/可见性 IO 直连 | 任务列表动作与状态钩子耦合整域端口 | 保留 unavailable 占位 | 去整域 available，按目录/动作/同步/元信息拆轴；写返回判别联合；IO 处理按裁定；adapter 移 `app/` | tasks 域 owner |
| FE712-09 | shortplay | G22a + hook 写传播 + 跨域画布动作 | `web/src/features/shortplay/model/ports.ts:64,73–74`（`ensureEpisodeCanvas` 跨域交接、整域 `available`）；`hooks/use-shortplay-create.ts:43,87`、`hooks/use-shortplay-detail.ts:18`、`hooks/use-shortplay-settings.ts:16,52`；`api/unavailable-ports.ts` | 整域可用性布尔；hook 层写返回 boolean/null；画布创建动作混端口 | 详情/创建/设置共用整袋端口 | 保留 unavailable 占位 | 按项目/素材/设置/词汇/画布拆轴，跨域动作改 app 回调；hook 写结果分类化；adapter 移 `app/` | shortplay 域 owner |
| FE712-10 | drama | G24b 读 null（残项） | `web/src/features/drama/model/ports.ts:54` `getProject(): Promise<DramaProject | null>` | 读模型合同未落地，实体缺失与请求失败尚未区分 | 项目详情页用 `null` 表不可用/不存在 | 页面既有空态；待读模型合同对齐 | 合同定型后改分类读结果或明确 null 只表示“不存在” | drama 域 owner |
| FE712-11 | canvas（只读，不改） | G23 + G26 + G27 | `web/src/features/canvas/hooks/use-perf-probe.ts:34`；`hooks/use-theme-signature.ts:14,25`；`hooks/use-canvas-clipboard.ts:10`；`ui/canvas-mini-map.tsx:50,164` | canvas 并发会话既有实现早于 §7.12；本轮约束禁止触碰 `features/canvas/**` | 性能探针读 `window.location`；主题观测经 MutationObserver/class；设备 IO 名册外 | 保持现状，仅观测 | canvas owner 在自身批次按 §7.12 清理并评估 G23/G26/G27；不阻塞其它域 | canvas 并发改动 owner |

## 4. 说明

- 上述债务均为结构与契约类软门禁；不涉及安全边界、owner 归属、计费/退款、幂等、数据完整性等硬门禁。
- G23/G22a/G24/G26/G27 在对应存量清零或完成设计裁定（设备 IO 端口化边界、读 null 语义）后，可逐项由 advisory 升为硬判；升级时须同步本台账与 `guard.test.ts` 夹具。
- 三域重构后：ecommerce / workbench 无 advisory 命中；drama 仅剩 FE712-10 一条读 null 观测。