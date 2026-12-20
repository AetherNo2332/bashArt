# public lane — admin settings wiring（设置真实读取消费 + 回显）

- 分支：`feat/admin-wire-public`
- 基线 commit：`439b85f17`
- 分支：`feat/admin-wire-public`；提交信息：`feat(policysettings): wire public appearance/features/welcome read axis and fail-closed consumption`（本报告随该提交一并入库；amend 后哈希以 `git log` 为准）
- 范围：P0 公开 appearance / features / welcome 真实读取消费 + 回显；欢迎门禁单一真源。
- 边界：不改主题体系/皮肤；不迁 Live2D/Avatar Bundle/素材槽；不做 drama/ecommerce/workbench/agent/skill/plugin 入口；不做 E2E；不新建重型 capability。

## 1. 状态

完成（P0 范围内）。公开 appearance / features / welcome 在 Web 有真实 adapter 与真实 UI 消费；fetch 失败 / 缺省 fail-closed，不显示假数据；欢迎门禁单一真源并实际决定欢迎页渲染；排除域开关未接。

## 2. 后端改动（`backend/capability/policysettings`）

### 2.1 欢迎门禁：消除 `welcome.enabled` 与 `feature_availability.welcomeEnabled` 双写漂移

**单一真源：`feature_availability.welcomeEnabled`。** 项目未上线、无存量数据，按 AGENTS §1 不写 legacy 兼容层，直接删除独立 `welcome.enabled` 键（不再双读、不再保留过渡期开关）。

- `api/contract.go`：删除常量 `KeyWelcomeEnabled = "welcome.enabled"`。
- `module.go`：
  - 内置键目录移除 `welcome.enabled` 条目；
  - `Module.WelcomeEnabled(ctx)` 改读 `FeatureAvailability().WelcomeEnabled`：缺行 / 畸形 fail-closed 返回 `false, nil`；store 错误仍上抛，不吞掉。
- 迁移兼容说明：仓内无 SQL 种子、无其它后端读者引用 `welcome.enabled`（已全仓 grep 确认）；老记录若存在于历史库，升级后该键不再被读取，欢迎态以 `feature_availability.welcomeEnabled` 为准。后台 features 表单本来就写 `feature_availability.welcomeEnabled`，回写路径不变。

### 2.2 公开面窄测（新增 `surface/http/public_test.go`）

- 缺行：`/public/appearance` 返回空外观 DTO（不伪造品牌）；`/public/welcome` fail-closed `welcome_enabled=false`。
- 配置行：外观字段（品牌名 / 登录标题 / 版权 / 购买链接 / 影片）按 snake_case wire 正确投影。
- 特性开关 `welcomeEnabled=true` 经 `feature_availability` 投影到 `/public/welcome`。
- 方法不允许（405 + `Allow: GET`）、未知路由 404。

### 2.3 测试夹具同步

- `module_test.go`：带 seed 默认值内置键 16 → 15；含 3 个 S2 自定义键 19 → 18；移除 `welcome.enabled` 夹具；新增 `TestWelcomeEnabled_ReadsFeatureAvailabilityAsSingleSource`（缺行 false / 畸形 false / true 投影 / 显式 false 关闭）。
- `store/module_sqlite_test.go`：seed 计数 16 → 15，移除 `welcome.enabled` 夹具。

## 3. 前端能力包（`web/src/capabilities/policysettings`）

### 3.1 contracts / ports / adapter

- `contracts.ts`：新增 DTO `PublicAppearance`（16 字段，camelCase）、`PublicFeatures`（15 开关）、`FeaturesProjection { configured, features }`。
- `ports.ts`：`PolicySettingsPublicPort` 增 `getPublicAppearance(signal?)`、`getFeatures(signal?)`；保留 `welcomeEnabled(signal?)`。
- `adapter.ts`：
  - `/public/appearance`：wire snake_case → camelCase；失败 / 503 / 非布尔字段 fail-closed 为安全空外观（空串 / false），不抛错、不伪造品牌；
  - `/features`：`configured` 与开关集合翻译；失败 / 缺行返回 `configured:false` + 全 false；非布尔一律按 false；
  - `welcomeEnabled` 维持失败 fail-closed false。
- `adapter.test.ts`：外观投影 / 空外观 fail-closed（抛错与 503）；features 投影 / 缺省非布尔 false / 失败全关闭；AbortSignal / credentials / baseUrl 拼接既有断言保留。

## 4. 前端装配与真实消费（`web/src/app`）

### 4.1 公开快照 provider（新增 `providers/public-settings-provider.tsx` + 窄测）

- 会话无关匿名读轴；TanStack Query 单份缓存，外壳 / 登录面 / 页脚 / 导航共用同一份投影，不各自重复请求。
- `applyDocumentMeta`：`seoTitle || brandName` 写 `document.title`；`seoDescription` / `seoKeywords` 注入对应 meta；空字段不覆盖 HTML 默认值。
- 未挂 provider（独立挂载测试 / 预览）时 hooks 回退 fail-closed 空态，不抛错打断外壳。
- 挂载点：`app-providers.tsx`（`IdentitySessionProvider` 内、`CanvasSessionProvider` 外）。

### 4.2 外壳 / 导航

- `layout/app-shell.tsx`：
  - 品牌名取 `appearance.brandName`，空回退 i18n `app.brand.name`；
  - 导航门控映射（仅 HEAD 已存在的非排除域入口）：`/tasks` ← `taskCenterEnabled`；开关关闭时整项隐藏。
  - 排除域入口（短剧 `/projects`、电商 `/ecommerce`、图片 / 视频工作台 `/toolbox/*`）**未接开关**，维持现状。

### 4.3 登录面 / 品牌舞台

- `auth-scene/ui/brand-stage.tsx`：标题 / 描述 / 影片 / 海报取外观投影；空回退 i18n 默认文案；媒体保持视频 → 海报 → 纯色块三级回退。`AuthScene` / 登录弹窗 `BrandStage` 共用同一组件，无需逐处传参。

### 4.4 着陆页页脚

- `creation/ui/home-page.tsx`：接收 `appearance` 并透传。
- `creation/ui/landing/home-footer.tsx`：版权文案取 `footerCopyright`（空回退 tagline）；`purchaseLink` 存在时渲染外链（`rel="noopener noreferrer"`），否则占位按钮保持 disabled；文档 / 仓库 / 隐私占位不变。

### 4.5 欢迎页门禁

- `routes/creation-route.tsx`：`WelcomeRoute` 经 creation 端口读 `welcomeEnabled()`；`closed`（未接通 / 失败 / 缺行）重定向回 `/`；`loading` 渲染整屏 fallback；`catch` 同样落 closed。
- `creation/api/unavailable-ports.ts`：回退 `welcomeEnabled` 由 `Promise.resolve(true)` 改为 `Promise.resolve(false)`，不再掩盖未接通。
- `routes/route-modules.ts`：`HomePage` 透传 `appearance`；`SettingsPage` 注入 policy 适配器。

### 4.6 账户设置分组门控

- `account/model/types.ts`：`AccountFeatureFlags` 增 `creditsEnabled`、`frontendModelsEnabled`；回退 flags 全 false。
- `account/model/settings-sections.ts`：门控映射 `wallet ← creditsEnabled`、`models ← frontendModelsEnabled`、`channels ← customChannelsEnabled`（既有）；`runninghub` / `ark-assets` 保留既有门控。
- `account/api/unavailable.ts`：回退 flags 同步新字段。
- `app/adapters/account-capability-ports.ts`：`getFeatureFlags` 由 `/features` 投影；`runningHubEnabled` / `arkAssetsEnabled` 暂无对应后端开关，保持 false 隐藏。
- `app/adapters/adapters.test.ts`：夹具补 policy 投影（全关闭），断言回退 flags 不变。

### 4.7 admin 外观表单回显 / 保存形状

- `admin/model/configs/registry.ts`：`APPEARANCE_FIELDS` 补齐 `logoLight` / `logoDark` / `loginAutoplay` / `seoKeywords` / `icpEnabled` / `icpNumber`（对齐后端 `PublicAppearance` 全量字段）。
- `app/adapters/admin-capability-ports.ts`：`APPEARANCE_MAPPER` 改为字符串 / 布尔分轨的 16 字段翻译；避免旧 mapper 只回写 10 个字符串字段、保存时抹掉后端已存的 logo / 自动播放 / ICP / 关键词字段。
- features 表单为 PASSTHROUGH，camelCase 双向透传；单键保存已透传 `expectedRevision`（既有逻辑，核对无形状问题）。
- 中英文 messages 补字段标签 / 占位符；`i18n/generated/registry.ts` 重新生成。

## 5. 实测结果

### 前端（`web/`）

| 命令 | 结果 |
| --- | --- |
| `bun run typecheck` | ✓ 通过（0 错误） |
| `bun test --isolate`（全量） | ✓ 1082 pass / 0 fail，183 文件 |
| `bun run lint`（guard） | ✓ 通过（874 文件；告警均为既有 G 类历史标注，非本批新增） |
| `bun run i18n:gen` / `i18n:check` | ✓ 2511 keys × 2 locales，注册表一致 |
| `bun run build` | ✓ 构建成功，无 INEFFECTIVE_DYNAMIC_IMPORT 告警 |

涉及路径窄测：`src/capabilities/policysettings`、`src/features/account`、`src/features/creation`、`src/app/adapters`、`src/app/providers` 全绿。

### 后端（`backend/`）

| 命令 | 结果 |
| --- | --- |
| `go test -race -count=1 ./capability/policysettings/...` | ✓ 全部 ok（含 api / policy / snapshot / store / surface/http） |
| `go test -race -count=1 ./assembly/...` | ✓ 全部 ok（assembly 396.5s，contracttest 1.1s） |
| `go build ./...` | ✓ 通过 |
| `go run ./scripts/arch --quiet` | ✓ `arch: OK (0 findings, no baseline, no exemptions)` |

### 未验证项

- **PG 端到端未验证**：未跑本地 Postgres 实例，公开读轴未对真实库 / 种子数据回归；以上为单测 + 构建 + 架构守卫口径。
- 未做浏览器 / 手工验收。

## 6. 未做 / disabled / 未接开关清单

### 6.1 排除域（不接、不新建页面）

`shortDramaEnabled`、`shortplayEnabled`、`imageWorkbenchEnabled`、`videoWorkbenchEnabled`、`ecommerceEnabled`、`ecommerceVideoEnabled`。

### 6.2 已接开关

| 开关 | 落点 |
| --- | --- |
| `welcomeEnabled` | `/welcome` 路由门禁（fail-closed 关闭重定向） |
| `taskCenterEnabled` | 外壳导航 `/tasks` 入口显隐 |
| `customChannelsEnabled` | 账户设置 channels 分组 |
| `creditsEnabled` | 账户设置 wallet（积分）分组 |
| `frontendModelsEnabled` | 账户设置 models 分组 |

### 6.3 未接（HEAD 无对应入口 / 归属其他 lane）

| 开关 | 原因 |
| --- | --- |
| `pluginCenterEnabled`、`systemPluginsVisibleToUsers` | HEAD 导航无独立插件中心入口（`/skills` 归 skills lane），未登记门控 |
| `inspirationSourcesVisible` | 模板画廊与灵感源在 HEAD 混合，无独立灵感源入口，未门控 |
| `timelineTranscriptionEnabled` | HEAD 时间轴无字幕 / 转录控制，未门控 |
| `runningHubEnabled`、`arkAssetsEnabled` | 无 `/features` 对应投影，账户侧保持隐藏 |

### 6.4 外观字段未落地（留待外观消费批次）

`logoLight` / `logoDark` 未在外壳渲染为 logo；`icpEnabled` / `icpNumber` 未在页脚渲染 ICP 备案号；`seoKeywords` 仅注入 meta keywords。后端 DTO 与 admin 回显已齐备。

## 7. 共享文件重叠与合并注意点

本 lane 触碰文件（与并行 lane 可能重叠的已标注）：

- `web/src/app/auth-scene/ui/brand-stage.tsx` — **与主工作区未提交 auth-scene 批次最可能冲突**。本批：组件 props 增 `title` / `description`，内部直读 `usePublicAppearance()`；未改 `AuthScene` / `auth-login-form` / 弹窗结构。合并时注意 BrandStage 签名与媒体分支不要互相覆盖；外观回退链（投影 → i18n → 三级媒体回退）为本批口径。
- `web/src/app/routes/route-modules.ts` — `HomePage` 透传 `appearance`；`SettingsPage` 注入 policy 适配器。
- `web/src/app/routes/creation-route.tsx` — 欢迎门禁 hook；`CreationHomeRoute` 透传外观。
- `web/src/app/providers/app-providers.tsx` — 挂载 `PublicSettingsProvider`。
- `web/src/app/layout/app-shell.tsx` — 品牌名 + 导航门控。
- `web/src/app/adapters/account-capability-ports.ts`、`admin-capability-ports.ts`、`adapters.test.ts`。
- `web/src/features/admin/model/configs/registry.ts`、admin messages（zh-CN / en-US）、creation messages。
- 后端 `module.go` / `contract.go` / `module_test.go` / `store/module_sqlite_test.go`。

历史 recon / impl 文档（`docs/build/recon/...`、`docs/build/impl/2026-12-19-admin-settings-gap/...`）中 `welcome.enabled` 字样为上一批记录，本批未回改历史文档。

## 8. 已知债务

- `/features` 投影的默认 `FeatureAvailability.WelcomeEnabled=true` 与 `/public/welcome` 缺行 fail-closed=false 存在口径差（投影报配置默认，门禁缺行关闭）；维持现状，未改 policy 默认值。
- 账户 `runningHub` / `ark-assets` 门控暂以 false 隐藏，待后端补对应投影后接通。
