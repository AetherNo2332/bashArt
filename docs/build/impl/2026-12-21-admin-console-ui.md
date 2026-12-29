# 管理后台 UI 重写 · 分组侧栏 + 运行总览看板（2026-12-21）

> 用户直接指令：按提供的运营后台截图（ArrowFX legacy dark admin）重写管理员后台 UI。
> 只做视觉/结构重写；不复制老仓库代码，不接第二套 UI 库，不造假数据。
> 后续用户指令：让 Antigravity（反重力）审查硬编码分散逻辑与绕开门面问题，通过后 push draft PR。审查与整改见文末与审查记录。

## 结果

- **外壳**：移除 PR #45 的半透明顶栏（`admin-top-bar.tsx` 删除），改为固定左侧分组导航 + 右侧可滚动主区。
  - 侧栏 64（`w-64`）宽，依次为品牌行（`t('app.brand.name')`，首字母由品牌名派生）→ 全局搜索（搜索结果直接可跳配置对象）→ 可折叠分组导航 → 底部账户入口（真实 `TopNavAccount variant="sidebar"`，显示头像 / 名称 / 邮箱）、更新日志（仍为诚实空说明）与返回工作台。
  - 分组顺序与文案：`运营监控 → 用户与反馈 → 支付与积分 → 模型与渠道 → 技能与扩展 → 电商配置 → 公告 / 资源 / 记忆 → 系统设置`；`login-logs`、`email-logs`、`system-performance` 收回运营监控组（与截图首组一致）。
  - `< lg`（1024px）时侧栏变为带遮罩的抽屉，由移动端顶条菜单按钮打开；路由切换/点击导航/关闭按钮收起；无轮询、无新增全局事件监听。
  - 每个导航项有 `lucide-react` 线性图标；`ui/admin-nav-icons.ts` 导出 `CONFIG_ICONS`，`admin-nav-icons.test.ts` 校验 `ADMIN_CONFIGS` 每项都有专属映射。
  - **导航门面**：`features/admin/ui/*` 不再 import `react-router-dom`；页面跳转全部经 app 注入的 `onNavigate`，返回工作台/打开设置用命名回调 `onOpenWorkspace` / `onOpenSettings`；品牌回首页统一走 `model/route.ts` 的 `adminHomeRoute()`。
- **运行总览**：`OverviewPane` 重写为看板布局，数据由 admin hooks 的 `useOverviewDashboard` 组合**现有真实读轴**，不新增后端聚合合同：
  - 工具栏：7 / 30 / 60 天预设（`OVERVIEW_RANGE_DAYS` 单一来源，真实 `from/to` 重读）、筛选（模型 / 用户 ID 精确筛选，应用后才请求）、当前日期区间、刷新、导出 CSV（CSV 文本/文件名纯函数在 `model/overview.ts`，下载与 Blob URL 生命周期在 `useOverviewDashboard` 经 `useDevice()` 完成）。
  - KPI 4×2：注册用户（`listUsers.total`）、请求总量 / 服务质量 / 平均响应耗时 / 失败请求（`getCallLogStats`）、渠道总数（`listChannels`，空目录 `null` 归一为 0 列表）、支付订单（`listPayments`，payment 读轴使用 YYYY-MM-DD 日期边界）、登录记录（`listLoginLogs` 范围总数）。
  - 趋势图：纯 SVG 自绘（不引图表库），按日调用 `getCallLogStats` 聚合；支持「用量（请求总量 + 成功请求）」「质量（成功率）」「耗时（平均响应秒）」三指标；无数据/不可用有明确空态；`role="img"` + `aria-label` + 图例。
  - 右栏：「需要关注」根据失败请求数、近 24h 有失败的渠道数、请求统计可用性给异常计数与三行状态；「快捷入口」从注册表按配置 id 派生标题、图标与路由，不硬编码路径。
  - 统计口径脚注写明：余额、任务队列、成本等未接入聚合不展示估算值。数据不可用时顶部给出诚实缺口 Notice，各项显示 `—`。
  - **端口声明对齐**：`overview` 配置不再声明失真的 `port: 'getAnalyticsOverview'` / `gap: B-06`；`AdminConfig.port` 对 `overview` 可省略（其余配置仍声明真实端口）；`getAnalyticsOverview`、`AnalyticsOverview`、`AdminConfigData.overview` 死声明/死字段一并移除；`useAdminConfigData` 对 `kind: 'overview'` 不调用任何端口（`data` 只服务声明单端口的配置页），总览取数统一由 `useOverviewDashboard` 负责。
- **ASCII 登录舞台（审查整改，随本分支一并提交）**：`useAsciiStage` 不再复制 ascii.rest 的网格尺寸，改为从各作品模块 `meta.cols/rows` 读取；移除 `as unknown as`；字体与墨色经 `getComputedStyle(canvas)` 实时读取 `--font-mono-stack` / `--bc-fg` 唯一 token，移除硬编码字体栈、`'white'` 与 `invert dark:invert-0`。
- **其它页面**：`PageFrame` 间距/标题字距与看板对齐；表格、表单、弹窗沿用既有 token 与组件，不做无关重构；浅色/深色均走语义 token。

## 文件

- 新增：`web/src/features/admin/model/overview.ts`（日期范围/日边界/CSV 纯函数）、`hooks/use-overview-dashboard.ts`（真实读轴组合 + CSV 导出编排）、`ui/overview-trend-chart.tsx`（SVG 图）、`ui/admin-sidebar.tsx`、`ui/admin-nav-icons.ts`、`ui/admin-nav-icons.test.ts`、`ui/panes/overview-pane.mount.test.tsx`
- 改写：`ui/admin-shell.tsx`、`ui/panes/overview-pane.tsx`、`ui/page-frame.tsx`、`hooks/use-admin-data.ts`（移除 overview 死分支/字段）
- 删除：`ui/admin-top-bar.tsx`
- 小改：`ui/admin-page.tsx` / `app/routes/admin-route.tsx` / `route-modules.ts`（`onNavigate`、`onOpenWorkspace`、`onOpenSettings` 注入）、`app/layout/top-nav-account.tsx`（`sidebar` 形态）、`app/adapters/admin-capability-ports.ts`（空渠道目录 null → 空列表）、`model/configs/{groups,registry}.ts`（分组顺序/归属）、`model/{ports,route,types}.ts`（端口/首页路由/类型对齐）、`api/unavailable-ports.ts`、`features/admin/index.ts`、`model/configs/registry.test.ts`、`ui/admin-page.mount.test.tsx`、`ui/config-list.mount.test.tsx`、`ui/panes/users-pane.mount.test.tsx`、`messages/{zh-CN,en-US}.ts`、`src/i18n/generated/registry.ts`
- 同分支更早提交：`app/auth-scene/hooks/use-ascii-stage.ts`、`app/auth-scene/ui/ascii-brand-stage.tsx`、`app/auth-scene/ui/brand-stage.tsx`、`ui/brand-stage.test.tsx`、`ascii.rest` 依赖台账

## 验证

- `bun run i18n:gen`（2950 keys × 2 locales）；`bun run i18n:check` 一致
- `bun run typecheck` 通过；`bun run guard` 通过（973 文件，仅存量 advisory）
- admin / 顶栏 / 适配器 / 路由窄测试：**207 pass / 0 fail**（23 文件）；`src/app/auth-scene`：**49 pass / 0 fail**（9 文件）。两个套件需分开命令运行：Bun 1.3.9 在同一进程混跑多个 happy-dom 全局测试文件会互相污染（历史现象；分开跑均绿）。
- `bun run build` 通过；`bun run size` B1/B2/B3 通过
- 体积：JS+CSS gzip **757,324 B**（JS 651,250 / CSS 106,074；相对重写前 745,101 B 增加 12,223 B，主要落在 admin 路由 chunk 38,674 B）；字体 208 files / 10,680,504 B 不变
- 浏览器实测（http://localhost:5273/admin，demo 管理员）：1440×1000 深色、820×900 移动抽屉、浅色主题；临时插入本地 `api_call_logs` 实测 156 条数据后 KPI / 趋势三指标 / 7 天切换 / 关注面板均正常，验证后已删除全部临时行（剩余 0 条）。ASCII 登录舞台实测深色墨色 250 / 浅色 20，主题切换实时换色且动画继续。

## 反重力（Antigravity）审查

- 工具：Antigravity CLI `agy --mode plan --model gemini-4-hydrogen-high --effort high --print=...`，两轮独立审查两个提交 + 工作树 diff；未修改文件。
- 第一轮：**VERDICT: FAIL**，5 条：
  1. MAJOR：`OverviewPane` 绕开 `useAdminConfigData`，`AdminConfig.port` 仍声明无人消费的 `getAnalyticsOverview`；
  2. MAJOR：`useAsciiStage` 手写 ascii.rest 作品的 cols/rows 并用 `as unknown as` 抹掉 meta 类型；
  3. MAJOR：ASCII 舞台硬编码字体栈与 `'white'` + `invert`，绕开 `styles.css` token；
  4. MINOR：侧栏硬编码品牌名/首字母与外部路径、重复 `?? '/admin'` 回退；
  5. MINOR：`OverviewPane` 内联 CSV/`useDevice()` 下载编排、`as OverviewRangeDays`、`CONFIG_ICONS` 无对齐校验。
- 整改：见上文「运行总览 / 端口声明对齐 / 导航门面 / ASCII 登录舞台」及 `model/overview.ts`、`use-overview-dashboard.ts`、`admin-nav-icons.test.ts`、overview 导出测试。
- 第二轮：**VERDICT: PASS**（未发现 BLOCKER / MAJOR / 需处理 MINOR；对 A 两类维度逐项复核通过；复核 i18n/typecheck/guard 与逐文件测试均绿）。审查记录见 `2026-12-21-admin-console-ui-antigravity-review.md`。

## 仍缺（未造假）

原截图里的活跃用户（日/周/月）、用户总余额、范围消耗、生成任务、P95、当前排队、成本与利润、异常 Top 模型等指标没有现成聚合能力，本轮不建后端聚合合同、不以估算值填充；看板的真实口径已写入页面脚注与 `overview-pane` 的实现注释。
