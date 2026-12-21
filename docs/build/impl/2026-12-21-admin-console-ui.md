# 管理后台 UI 重写 · 分组侧栏 + 运行总览看板（2026-12-21）

> 用户直接指令：按提供的运营后台截图（ArrowFX legacy dark admin）重写管理员后台 UI。
> 只做视觉/结构重写；不复制老仓库代码，不接第二套 UI 库，不造假数据。

## 结果

- **外壳**：移除 PR #45 的半透明顶栏（`admin-top-bar.tsx` 删除），改为固定左侧分组导航 + 右侧可滚动主区。
  - 侧栏 64（`w-64`）宽，依次为品牌行 → 全局搜索（搜索结果直接可跳配置对象）→ 可折叠分组导航 → 底部账户入口（真实 `TopNavAccount variant="sidebar"`，显示头像 / 名称 / 邮箱）、更新日志（仍为诚实空说明）与返回工作台。
  - 分组顺序与文案调整：`运营监控 → 用户与反馈 → 支付与积分 → 模型与渠道 → 技能与扩展 → 电商配置 → 公告 / 资源 / 记忆 → 系统设置`；`login-logs`、`email-logs`、`system-performance` 收回运营监控组（与截图首组一致）。
  - `< lg`（1024px）时侧栏变为带遮罩的抽屉，由移动端顶条菜单按钮打开；路由切换/点击导航/关闭按钮收起；**无轮询、无新增全局事件监听**。
  - 每个导航项有 `lucide-react` 线性图标；图标映射表在 `ui/admin-nav-icons.ts`，未单列项回退分组图标。
- **运行总览**：`OverviewPane` 重写为看板布局，数据从**现有真实读轴**组合，不新增后端聚合合同：
  - 工具栏：7 / 30 / 60 天预设（真实 `from/to` 重读）、筛选（模型 / 用户 ID 精确筛选，应用后才请求）、当前日期区间、刷新、导出 CSV（导出按日趋势，客户端 Blob 下载）。
  - KPI 4×2：注册用户（`listUsers.total`）、请求总量 / 服务质量 / 平均响应耗时 / 失败请求（`getCallLogStats`）、渠道总数（`listChannels`，空目录 `null` 归一为 0 列表）、支付订单（`listPayments` 日期边界，`payment` 读轴使用 YYYY-MM-DD）、登录记录（`listLoginLogs` 范围总数）。
  - 趋势图：纯 SVG 自绘（不引图表库），按日调用 `getCallLogStats` 聚合；支持「用量（请求总量 + 成功请求）」「质量（成功率）」「耗时（平均响应秒）」三指标；无数据/不可用有明确空态；`role="img"` + `aria-label` + 图例。
  - 右栏：「需要关注」根据失败请求数、近 24h 有失败的渠道数、请求统计可用性给异常计数与三行状态；「快捷入口」直达请求明细 / 用户 / 渠道 / 支付充值。
  - 统计口径脚注写明：余额、任务队列、成本等未接入聚合不展示估算值。数据不可用时顶部给出诚实缺口 Notice，各项显示 `—`。
  - 总览配置移除过时的 `gap: B-06`（已由现有读轴组合出真实可用看板）；其它 B-05 / B-06 页面仍保留 gap 说明。
- **其它页面**：`PageFrame` 间距/标题字距与看板对齐；表格、表单、弹窗沿用既有 token 与组件，不做无关重构；浅色/深色均走语义 token。

## 文件

- 新增：`web/src/features/admin/model/overview.ts`（纯日期范围/日边界）、`hooks/use-overview-dashboard.ts`（真实读轴组合取数）、`ui/overview-trend-chart.tsx`（SVG 图）、`ui/admin-sidebar.tsx`、`ui/admin-nav-icons.ts`、`ui/panes/overview-pane.mount.test.tsx`
- 改写：`ui/admin-shell.tsx`、`ui/panes/overview-pane.tsx`、`ui/page-frame.tsx`
- 删除：`ui/admin-top-bar.tsx`
- 小改：`ui/admin-page.tsx` / `app/routes/admin-route.tsx` / `route-modules.ts`（去掉已无消费者的 `onNavigate`）、`app/layout/top-nav-account.tsx`（`sidebar` 形态）、`app/adapters/admin-capability-ports.ts`（空渠道目录 null → 空列表）、`model/configs/{groups,registry}.ts`（分组顺序与 3 项归属）、`model/configs/registry.test.ts`、`ui/admin-page.mount.test.tsx`、`messages/{zh-CN,en-US}.ts`、`src/i18n/generated/registry.ts`。

## 验证

- `bun run i18n:gen`（2950 keys × 2 locales）；`bun run i18n:check` 一致
- `bun run typecheck` 通过；`bun run guard` 通过（972 文件，仅存量 advisory）
- 窄测试：`src/features/admin` + `src/app/layout/top-nav.test.tsx` + `src/app/adapters/admin-capability-ports.test.ts` + `src/app/routes` → **206 pass / 0 fail**（22 文件）
- `bun run build` 通过；`bun run size` B1/B2/B3 通过
- 体积：JS+CSS gzip **757,052 B**（JS 650,958 / CSS 106,094；相对重写前 745,101 B 增加 11,951 B，主要落在 admin 路由 chunk 38,494 B）；字体 208 files / 10,680,504 B 不变
- 浏览器实测（http://localhost:5273/admin，demo 管理员）：1440×1000 深色、820×900 移动抽屉、浅色主题；临时插入本地 `api_call_logs` 实测 156 条数据后 KPI / 趋势三指标 / 7 天切换 / 关注面板均正常，验证后已删除全部临时行（剩余 0 条）。

## 仍缺（未造假）

原截图里的活跃用户（日/周/月）、用户总余额、范围消耗、生成任务、P95、当前排队、成本与利润、异常 Top 模型等指标没有现成聚合能力，本轮不建后端聚合合同、不以估算值填充；看板的真实口径已写入页面脚注与 `overview-pane` 的实现注释。
