# Antigravity 独立审查记录 · admin console UI / ascii login stage（2026-12-21）

- 审查对象：`preview/pr44-pr45` 工作树 `C:\Users\13537\.gemini\antigravity\worktrees\bashart\preview-4445`
- 范围：最近两个提交 `8db49b735`（auth-scene ascii.rest 登录侧栏轮换动画）+ `55257c1a8`（admin 后台 UI 重写）+ 当轮未提交工作树 `git diff HEAD`
- 维度：只看 A 硬编码 / 分散逻辑（第二份手写清单、复制单一真源）与 B 绕开门面（UI 直接端口/路由库/下载/主题 token 绕过既有门面与分层）
- 方式：Antigravity CLI `agy --mode plan --model gemini-4-hydrogen-high --effort high --print=... --dangerously-skip-permissions`，只读审查、不改文件
- 轮次：2（第一轮 FAIL → 修复 → 第二轮 PASS）

## 第一轮（FAIL）

1. **[MAJOR] `OverviewPane` 绕开 `useAdminConfigData`，`AdminConfig.port` 仍声明无人消费的 `getAnalyticsOverview`**
   - `overview` 配置声明 `port: 'getAnalyticsOverview'`，但 `AdminShell` 仍调用 `useAdminConfigData` 跑空端口；`OverviewPane` 改为经 `useOverviewDashboard` 直接调用六个端口，丢弃 `data.overview`。
   - 修法：去掉失真的 `port`/`gap` 声明与 `getAnalyticsOverview` / `AnalyticsOverview` / `AdminConfigData.overview` 死声明/字段；`useAdminConfigData` 对 `kind:'overview'` / 无端口配置不调用任何端口；总览取数由 `useOverviewDashboard` 专用复合 hook 负责（`AdminPorts` 端口边界内）。
2. **[MAJOR] `useAsciiStage` 硬编码复制 ascii.rest 各作品的 `cols`/`rows`，并用 `as unknown as` 抹掉 meta 类型**
   - 修法：从 `mod.meta.cols/rows` 派生，删除尺寸表与强转。
3. **[MAJOR] ASCII 舞台绕开 `styles.css` 唯一设计系统（硬编码字体栈 + `'white'` + `invert` 第二套反色）**
   - 修法：`getComputedStyle(canvas)` 实时读 `--font-mono-stack` 与 `--bc-fg`；删除 `FONT_STACK`、`'white'`、`invert dark:invert-0`；主题切换实时换墨色。
4. **[MINOR] 侧栏/顶条硬编码品牌名、首字母、外部路径与重复 `?? '/admin'`**
   - 修法：品牌名取 `t('app.brand.name')`（首字母派生）；`adminHomeRoute()` 单一回退；admin UI 不再出现 `/settings`、`/`，跨页回调由 app 注入（`onNavigate` / `onOpenWorkspace` / `onOpenSettings`）。
5. **[MINOR] `OverviewPane` 内联 CSV/`useDevice()` 下载编排、`as OverviewRangeDays`、`CONFIG_ICONS` 无同步校验**
   - 修法：CSV 文本/文件名纯函数进 `model/overview.ts`，下载与 Blob URL 生命周期进 `useOverviewDashboard`（`exportCsv`，经 `useDevice()`）；范围选择改为 `find` 不再强转；`CONFIG_ICONS` 导出并加 `admin-nav-icons.test.ts` 同步断言；overview 挂载测试验证导出文件名 / URL 释放。

第一轮完整输出保存在会话临时日志 `%TEMP%\agy-review-1.log`；最终 verdict：`VERDICT: FAIL`。

## 第二轮（PASS）

复审确认上述 5 项均已消除，未发现新的 BLOCKER / MAJOR / 需处理 MINOR：

- A 硬编码/分散逻辑：overview 配置与数据模型对齐（无 `getAnalyticsOverview` / `AnalyticsOverview` 残留）；`adminHomeRoute()` 单一回退；品牌名/首字母由 i18n 派生；`OVERVIEW_RANGE_DAYS` 单一来源；`CONFIG_ICONS` 有单测与 `ADMIN_CONFIGS` 对齐；ASCII 网格从 `mod.meta` 派生。
- B 绕开门面/分层：`useAdminConfigData` 对 `overview` 不调端口；CSV/文件名纯函数在 model、下载编排在 hook（经 `useDevice()`）；admin UI 不直接 import `react-router-dom`，跨页跳转由 app 注入；ASCII 字体/墨色来自 `styles.css` token。
- 复核命令：`i18n:check`、`typecheck`、`guard` 通过；列出的逐文件 `bun test` 通过（Bun 1.3.9 将多个 happy-dom 全局测试文件混跑会出现跨文件污染 18 fail——非本改动引入，分文件跑均绿）。

**最终结论：`VERDICT: PASS`**（完整输出保存在 `%TEMP%\agy-review-2.log`）。

## 通过后的交付动作

- 整改提交与本记录一并进入 `preview/pr44-pr45` 分支。
- 通过后 push 该分支并创建 draft PR（base `main`）；既有 PR #44 / #45 draft 保留不动。
