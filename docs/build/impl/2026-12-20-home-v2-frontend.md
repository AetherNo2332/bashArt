# 2026-12-20 · V2 首页 / 公共顶栏 / 管理后台外壳前端收口

依据：`docs/design/gen2/home-v2-adjudication-2026-12-20.md`；基线 `main` `2300b0cec`。本轮只改前端与本轮依赖台账，不改 Go / 数据库 / Agent Worker / capability 合同。

## 交付内容

- **首页最近访问画布**：新增 `creation/hooks/use-recent-canvases.ts`、`creation/model/recent.ts`、`creation/ui/landing/recent-canvases.tsx`。只经 `CanvasLibraryPorts.read.list` 读取 `CanvasSummary`，复用画布 `filterAndSortCanvases` 按 `updatedAt` 降序取最多 `RECENT_CANVAS_LIMIT = 6` 项；桌面 `lg:grid-cols-3`（中屏 2 列）、手机单列，卡片预览 `aspect-video`，点击调用 app 注入的 `onOpenCanvas` 导航到 `/canvas/:id`，查看全部导航 `/canvas`。
  - 加载：6 张同尺寸骨架，`aria-busy`，`motion-reduce:animate-none` 降为静态灰阶；不写假标题 / 节点 / 时间。
  - 未接线：`最近画布暂不可用` 可理解空态；失败：可重试空态，保留 Hero；空列表：可理解空态与去画布工作台入口。
- **Hero**：继续使用 `CreationPorts`、`TextureCard`、`TextureButton`、`SpotlightSurface`、`motion` 与公共 tokens。模式与模型候选从 `CreationPorts.listModels` 读取（空候选不渲染控件）；移除未接通的附件 / 语音假按钮和 Agent 模式占位；移除首页常驻 `AgentEntry`；建议候选扩到 8 条、按日稳定轮换并增加换一批。
- **公共顶栏**：`TOP_NAV_GROUPS` 资源组补 `/plugins`，保留创作 / 工具 / 资源 / 历史四组；未恢复 shortplay，未增加容量 / 公告 / 帮助 / 反馈 / 签到假入口。
- **管理后台外壳**：`AdminShell` 移除固定左侧栏 / 侧栏导航，新增半透明 `AdminTopBar`（`bg-app/80` + `backdrop-blur-md`）：品牌、当前后台区域、全局搜索（注册表派生 + 可关闭结果面板）、业务分类下拉、更新日志入口（暂无 capability 时诚实空记录）、真实身份账户槽与返回工作台。
  - `AppShell` 在 `/admin` 路径不再叠加公共工作区顶栏；`AdminRoute` 注入 `TopNavAccount` 与 `onNavigate`。
  - 保留 `PageFrame`、路由 `RequireRole`、保存 / 危险确认 / 错误语义；`ConfigList`、`UsersPane`、`LogsPane`、`DetailDrawer`、`StorageResourcesPanel` 的数据行统一 `h-11`（44px）。
- **依赖清债（独立提交 `64b2fdce6`）**：见 `web/DEPENDENCIES.md` 的 2026-12-20 节；删除 `@fontsource-variable/inter` 与 5 个零生产引用的 shared/ui 原语，`legacy-visual.css` 归入 `@layer components`，更新 `web/size-baseline.json`。

## 主要文件

```text
web/src/features/creation/model/recent.ts
web/src/features/creation/model/recent.test.ts
web/src/features/creation/hooks/use-recent-canvases.ts
web/src/features/creation/ui/landing/recent-canvases.tsx
web/src/features/creation/ui/landing/recent-canvases.mount.test.tsx
web/src/features/creation/ui/landing/hero-composer.tsx
web/src/features/creation/ui/home-page.tsx
web/src/features/creation/hooks/use-composer.ts
web/src/features/creation/messages/{zh-CN,en-US}.ts
web/src/features/admin/ui/admin-shell.tsx
web/src/features/admin/ui/admin-top-bar.tsx
web/src/features/admin/ui/{admin-page.tsx,config-list.tsx,detail-drawer.tsx,panes/logs-pane.tsx,panes/users-pane.tsx,storage-resources-panel.tsx}
web/src/features/admin/messages/{zh-CN,en-US}.ts
web/src/app/layout/{app-shell.tsx,top-nav-groups.ts}
web/src/app/routes/{admin-route.tsx,creation-route.tsx,route-modules.ts}
web/src/app/messages/{zh-CN,en-US}.ts
web/src/styles.css, web/index.html, web/package.json, web/bun.lock
web/DEPENDENCIES.md, web/size-baseline.json
web/src/shared/ui/{legacy-visual.css 对应测试与 5 个删除组件}
```

## 验证记录

- `bun run i18n:check`：2675 keys × 2 locales，一致。
- `bun run typecheck`：通过。
- `bun run build`：通过（Vite 3870 modules 左右，2.10s）；`web/dist` 不提交。
- `bun run guard`：通过（918 文件）。
- `bun run size`：B1/B2/B3 全过。
- 最终 `web/size-baseline.json`：JS+CSS gzip `698,347 B`（JS `593,280` / CSS `105,067`），字体 208 files / `10,680,504 B`；相对清理批次 `+1,190 B` gzip。
- 新增 / 修改的窄测试（`bun test --isolate`）：creation、recent、catalog、admin、config-list、top-nav-groups 等定向通过（新增用例包括最近画布排序 / 上限 / 加载 / 未接线 / 失败重试 / 打开与查看全部、Hero 无假控件与 listModels 候选、顶栏入口、后台顶栏无侧栏、表格行高 44px）。
- `bun run test` 全量：**1155 pass / 13 fail / 1168 tests**。失败均为 main 基线已有的全量测试隔离 / DOM 环境类问题（干净 main 基线 `2300b0cec` 实测 1143 pass / 16 fail；本轮新增用例通过，未新增失败项）。分类：i18n 按需加载 1、ConfigList payments 3、StorageResourcesPanel 3、画布列表删除 1、文本节点编辑 1、WelcomePage 1、settings edit 1、TasksPage 1、DeferredThirdPartyScriptsHost 1。定向单文件可复现通过。

## 遗留 / 边界

- Hero 真实模型 / 附件 / 语音 / Agent 能力仍取决于 `CreationPorts` 对应 capability 接通；当前 production creation adapter 仍只接通 welcome，未接通的控件已不显示，不是隐藏真实能力。
- 更新日志尚无 capability / 数据合同，后台顶栏只呈现诚实空记录说明。
- 本轮未改 `/create` 会话页 `ThreadComposer` 的旧静态模式表；范围限定在首页 Hero。
- 全量 `bun run test` 的 13 项既有失败需单独批次处理（与本次改动无关；建议另开测试隔离修复）。
