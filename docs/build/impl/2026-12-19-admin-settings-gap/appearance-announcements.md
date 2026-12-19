# appearance-announcements lane · 落地报告（2026-12-19）

> 基线：`742cee216`；分支：`feat/admin-appearance-announcements`；worktree：`F:\Trae projects\bashArt-greenfield-wt-appearance-announcements`。
> 范围对应侦察报告 `docs/build/recon/2026-12-19-admin-settings-gap/07-site-appearance-announcements.md` P1：站点外观整包 + 欢迎页开关（policysettings 承载）、系统公告 CRUD/分页/已读未读/已读标记、常驻横幅（banner）；灵感上新后置不做。

## 1. 状态与一句话结论

**部分完成（后端 P1 闭环；前端 admin 公告/横幅读 + 写编辑器闭环、外观表单读写闭环；欢迎页门禁公开读轴已接、路由落点切换后置；前台消费端、灵感上新按范围后置并明确标注）。**

后端按 gen2 范式落地 policysettings 外观/欢迎键目录与公开读轴、新建 `capability/announcements` 能力包（公告 + 已读 + 横幅，三表迁移、装配、HTTP 路由、身份/审计注入）；前端新建 `capabilities/announcements` 能力包适配器（读 + 写六轴），admin 注册表把外观表单接到 `site_appearance` 键并接通保存动作，公告/横幅列表、新建/编辑/关闭/删除经弹窗表单走真实适配器，成功后重读列表；欢迎页门禁经 policysettings 公开读轴读取（fail-closed）。未做项见 §7，均未留"按钮/路由存在但永远 fallback"的假接线。

## 2. 改动文件清单

### 2.1 后端 policysettings（扩展既有能力包，未新立 siteappearance 包）

| 文件 | 变更 |
| --- | --- |
| `backend/capability/policysettings/api/contract.go` | 新增键常量 `KeySiteAppearance = "site_appearance"`（json 整包）、`KeyWelcomeEnabled = "welcome.enabled"`（bool，缺行/畸形 fail-closed）；新增公开安全投影 DTO `PublicAppearance`（品牌标识、登录媒体引用、SEO、页尾、ICP；不含内部字段）。 |
| `backend/capability/policysettings/module.go` | 内置键目录登记两条新键；`validateAppearance` 形状校验（`DisallowUnknownFields`、文本长度上限 500）；新增 `PublicAppearance(ctx)`（缺行返回空外观、畸形 `ErrInvalidValue`）与 `WelcomeEnabled(ctx)`（缺行/畸形 fail-closed 返回 false，store 错误仍上抛）。 |
| `backend/capability/policysettings/surface/http/public.go` | 新建公开读轴 handler：`NewPublic(PublicDeps{Appearance, Welcome})`，挂 `/public/appearance`、`/public/welcome`。 |
| `backend/capability/policysettings/module_test.go` | 种子默认值计数同步（welcome.enabled 默认 false）。 |
| `backend/capability/policysettings/store/module_sqlite_test.go` | SQLite 实库种子计数与期望同步。 |

### 2.2 后端 announcements（新能力包）

```
backend/capability/announcements/
├── api/
│   ├── contract.go      # 词汇表（级别/公告状态/横幅类型/横幅状态）、DTO、四轴接口
│   ├── deps.go          # AnnouncementStore / BannerStore 端口；Deps{Announcements, Banners, Audit, Now, NewID}
│   └── errors.go        # ErrInvalidRequest / ErrNotFound / ErrStoreUnavailable
├── announcement/       # 不变量子包：发布/更新/关闭/分页/feed/已读标记规则（internal/rules.go）
│   ├── announcement.go
│   ├── internal/rules.go
│   └── announcement_test.go
├── banner/              # 不变量子包：类型/链接/标题分段/有效期窗口规则（internal/rules.go）
│   ├── banner.go
│   ├── internal/rules.go
│   └── banner_test.go
├── store/               # 三表 SQL 适配；SQLite 实库 round-trip 测试
│   ├── store.go
│   └── sqlite_test.go
├── surface/http/handler.go   # 用户轴 / 公开轴 / 管理轴 HTTP 面
├── module.go            # 能力根聚合（New(deps Deps) (*Module, error)）
└── facade.go             # 别名/常量/单行转发
```

### 2.3 迁移与 ownership

| 文件 | 内容 |
| --- | --- |
| `backend/migrations/00066_announcements.sql` | 表 `announcements`（公告）、`user_announcement_reads`（已读标记，主键 `announcement_id, user_id`）；状态/置顶/发布时间索引、用户索引。时间列 TEXT RFC3339Nano，布尔 INTEGER 0/1；无跨域外键。 |
| `backend/migrations/00067_announcements.sql` | 表 `banner_announcements`（横幅；`title_runs` JSON 数组文本列）；状态/排序/创建时间索引。 |
| `backend/migrations/ownership.txt` | 登记三表 owner=`announcements`：`announcements`、`user_announcement_reads`、`banner_announcements`。 |

### 2.4 后端装配

| 文件 | 变更 |
| --- | --- |
| `backend/assembly/announcements.go` | 新建：构造 store/module/handler，注入身份（actor）、审计、时钟、ID。 |
| `backend/assembly/slice1.go` | `Slice1` 结构体新增 `Announcements *announcements.Module`；挂载公告/横幅/公开策略路由；编译期接口断言齐备。 |

### 2.5 前端

**能力包 `web/src/capabilities/`**

| 文件 | 变更 |
| --- | --- |
| `announcements/contracts.ts` | wire DTO：公告/公告分页/横幅标题分段/横幅/横幅分页/查询参数/错误分类；公告/横幅写输入载荷。 |
| `announcements/ports.ts` | 管理面轴 `AnnouncementsAdminPort`：读两轴 + 写六轴（创建/更新/关闭公告；创建/更新/删除横幅）。 |
| `announcements/adapter.ts` | 真实 HTTP 适配器：GET 列表；POST/PATCH/POST 公告写；POST/PUT/DELETE 横幅写；错误分类翻译；`credentials: 'include'`；AbortSignal 透传。 |
| `announcements/adapter.test.ts` | 窄测：列表读取与 query 透传、公告写链路（POST/PATCH/close）、横幅写链路（POST/PUT/DELETE）、403 分类、AbortSignal 透传。 |
| `policysettings/ports.ts` | 新增公开读轴 `PolicySettingsPublicPort.welcomeEnabled`。 |
| `policysettings/adapter.ts` | `/public/welcome` 读取；缺行/不可用/网络错误 fail-closed 返回 false。 |
| `policysettings/adapter.test.ts` | 窄测：welcome_enabled true/false 解析、网络失败与 503 fail-closed。 |

**装配与 admin 域 `web/src/app`、`web/src/features/admin`**

| 文件 | 变更 |
| --- | --- |
| `app/adapters/announcements-runtime.ts` | 装配层单例（baseUrl/fetch 由 runtime 注入）。 |
| `app/adapters/admin-capability-ports.ts` | 接入 announcements 读 + 写六轴；写结果分类翻译为 `AdminWriteResult`；`site_appearance` 键 camelCase↔snake_case 行映射；storage.system 既有映射保留。 |
| `app/adapters/creation-capability-ports.ts` | 新建：creation 端口组合，仅以 policysettings 公开读轴覆盖 `welcomeEnabled`，其余沿用未接回退。 |
| `app/adapters/adapters.test.ts` | 适配器单测补 announcements 桩（读 DTO + 写结果）。 |
| `app/routes/route-modules.ts` | AdminPage 装配 announcements runtime；CreationHomePage / CreationSessionPage 经 creation 端口组合注入 welcome 读轴。 |
| `features/admin/model/ports.ts` | 新增六个写端口（公告创建/更新/关闭；横幅创建/更新/删除），返回分类化 `AdminWriteResult`。 |
| `features/admin/model/types.ts` | 新增 `AnnouncementWriteInput` / `BannerTitleRunWrite` / `BannerWriteInput`；`ConfigRowAction` 行内动作声明。 |
| `features/admin/model/configs/registry.ts` | appearance 条目 `policyKey: 'site_appearance'`、gap `capability`、保存动作接通；announcements 条目接通新建/编辑/关闭行内动作；banner-announcements 接通新建/编辑/删除行内动作；外观字段组剔除皮肤主题选项（主题纪律）。 |
| `features/admin/api/unavailable-ports.ts` | 六个写端口回退 `UNAVAILABLE_WRITE`（分类 unavailable，不造假成功回执）。 |
| `features/admin/hooks/use-admin-action.ts` | 动作策略表扩展：公告/横幅编辑器弹窗态、行内确认态；提交写端口并按结果落 Notice；成功后触发列表重读；重复确认/卸载 abort 在途请求。 |
| `features/admin/hooks/use-admin-data.ts` | 数据 hook 暴露 `reload()` 重读列表（计数触发 effect）。 |
| `features/admin/ui/dialogs/announcement-dialog.tsx` | 新建：公告编辑器弹窗（标题/正文/素材标识/级别/置顶；本地必填校验；提交态）。 |
| `features/admin/ui/dialogs/banner-dialog.tsx` | 新建：横幅编辑器弹窗（标题/类型/链接/状态/排序/有效期窗口；单段标题提交；提交态）。 |
| `features/admin/ui/config-list.tsx` | 渲染行内动作列；挂载公告/横幅/确认弹窗；注入 reload。 |
| `features/admin/ui/admin-shell.tsx`、`panes/logs-pane.tsx` | 透传 reload 到列表视图。 |
| `features/admin/messages/zh-CN.ts`、`en-US.ts` | 补外观字段、公告/横幅弹窗字段与动作回执双语；移除废弃 `admin.field.seo` / `admin.field.skinTheme` 文案。 |
| `features/admin/index.ts` | 再导出写输入类型与行内动作类型。 |
| `i18n/generated/registry.ts` | i18n 生成物随 `i18n:gen` 重新生成。 |

## 3. 新增/扩展的能力、子包、端点、迁移与边

### 3.1 后端能力与子包

- 扩展 `capability/policysettings`：键目录新增 `site_appearance`（json）、`welcome.enabled`（bool）；公开读轴 handler。
- 新建 `capability/announcements`：不变量子包 `announcement/`、`banner/`；`store/`；`surface/http/`；根 `module.go` + `facade.go`。
- **dag.txt 门面边**：两个不变量子包之间无跨子包 internal/facade import（根 module 聚合，互不持有兄弟具名类型），无需登记同域门面边；`go run ./scripts/arch --quiet` 0 findings 佐证。

### 3.2 HTTP 端点

**公开（匿名放行）**
- `GET /public/appearance` → `PublicAppearance` 投影。
- `GET /public/welcome` → `{ welcome_enabled: boolean }`。
- `GET /banner-announcements` → 当前活动横幅（status=active 且时间落在有效期窗口内）。

**登录用户轴**
- `GET /announcements` → 公告 feed（条目 + 未读数）。
- `POST /announcements/read` → 标记已读（body 携带公告 ID 列表）。

**管理轴（admin 门禁；身份解析取自注入的 UserID/AdminActor，不信任请求字段）**
- `GET /admin/announcements`（分页/关键词/状态）；`POST /admin/announcements`；`PATCH /admin/announcements/{id}`；`POST /admin/announcements/{id}/close`。
- `GET /admin/banner-announcements`（分页/关键词/状态）；`POST /admin/banner-announcements`；`PUT /admin/banner-announcements/{id}`；`DELETE /admin/banner-announcements/{id}`。

### 3.3 迁移号段

- `00066_announcements.sql`（announcements + user_announcement_reads）
- `00067_announcements.sql`（banner_announcements）

## 4. 待裁决点的保守选择与理由

1. **外观整包承载方式（报告 §4.1 方案 A/B）**：采用方案 A——复用 policysettings KV 承载外观整包，**未新立 `siteappearance` 能力包**。理由：外观字段是结构化策略配置，可直接复用既有 revision 乐观锁、CAS 同事务审计、快照与 seed 机制；未出现需要独立表/独立校验域/独立公开面的强论据。后续若外观字段膨胀到需要独立表与规则集，再按方案 B 拆包。
2. **主题纪律**：外观表单与横幅编辑器不暴露任何皮肤主题/皮肤色板选项；不新建主题 store、第二套 CSS 变量或 `data-theme` 机制。品牌外观只做品牌文案/引用/SEO 投影，主题态仍只归 `theme-provider.tsx`。
3. **素材存储**：公告/外观素材只存 assets 资源引用（`image_resource_id` 等），本域不另建上传存储与投递端点；素材选择/上传链路后置（见 §7）。
4. **欢迎页开关 fail-closed**：后端 `welcome.enabled` 缺行或畸形时公开读轴返回 false；前端适配器在网络失败 / 503 / 缺行时同样 fail-closed 返回 false，不默认放行；store 层错误仍上抛，不吞掉。
5. **公告 pending-review 二次核对机制**：旧仓 sessionStorage 真源机制本轮不照搬；是否需要幂等/核对流程待产品裁决（侦察报告附 §5）。

## 5. 测试证据

### 5.1 后端（在 `<wt>\backend`）

- 独立域构建：`go build ./capability/announcements/... ./capability/policysettings/...` → 退出码 0。
- 架构守卫：`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`（其余为 advisory 观测，非判红）。
- 窄测试（`-race -count=1`）：`go test -race -count=1 ./capability/announcements/... ./capability/policysettings/...` 全部 ok：
  - `announcements/announcement`、`announcements/banner`、`announcements/store`（SQLite 实库）；
  - `policysettings`、`policysettings/api`、`policysettings/snapshot`、`policysettings/snapshot/internal`、`policysettings/store`、`policysettings/surface/http`。
- 装配窄测：`go test -count=1 ./capability/announcements/... ./capability/policysettings/... ./assembly/...` → `assembly` ok、`assembly/contracttest` ok。
- SQLite 实库测试名：
  - `announcements/store/sqlite_test.go::TestSQLite_AnnouncementRoundTrip`（公告创建/读取/分页/已读/关闭 round-trip）
  - `announcements/store/sqlite_test.go::TestSQLite_BannerRoundTrip`（横幅创建/活动窗口查询/更新/分页/删除 round-trip）

### 5.2 前端（在 `<wt>\web`）

- `bun run i18n:gen` → 已生成 `registry.ts`（2295 keys × 2 locales）。
- `bun run typecheck` → 退出码 0（零错）。
- 窄测：`bun test --isolate src/capabilities/announcements src/capabilities/policysettings src/app/adapters src/features/admin` → **84 pass / 0 fail**（624 expect calls，11 files）。
- `bun run lint`（`node scripts/guard.mjs`）→ 通过（831 文件；仅有存量 advisory 观测，无判红）。
- `bun run i18n:check` → 注册表一致（2295 keys × 2 locales）。
- `bun run build` → ✓ built（1.70s）；产物 `web/dist/` 未提交（按简报要求排除）。

### 5.3 PG 实库状态（债务）

- 本机 `BASHART_TEST_PG_DSN` 未设置；**PostgreSQL 实库行为未验证**。本轮 SQL 变动已由 SQLite 实库 round-trip 测试覆盖；PG 方言语句（如有）未经实库跑通。详见 §7 债务 D1。

## 6. 共享文件改动清单与冲突风险

| 共享文件 | 本线改动 | 并发冲突风险与缓解 |
| --- | --- | --- |
| `backend/capability/policysettings/module.go` | 内置键目录、外观/欢迎读者、`validateAppearance`。 | **高**：policy-runtime / identity-access lane 可能并发扩同一键目录。集成者按键名合并；本线新增条目集中在目录表与文件尾部读者/校验器，冲突面可人工解。 |
| `backend/capability/policysettings/api/contract.go` | 两个键常量 + `PublicAppearance` DTO。 | 中：同文件并发追加常量/DTO，按符号合并。 |
| `backend/migrations/ownership.txt` | 追加三表 owner=announcements。 | 低：追加行，按表名合并。 |
| `backend/assembly/slice1.go` | `Announcements` 字段、公告/横幅/公开策略路由挂载、`wireAnnouncements` 调用。 | **高**：多 lane 都在 slice1 挂路由/装配；集成者需逐路由注册点合并，避免重复 `Handle` 覆盖。 |
| `backend/scripts/arch/dag.txt` | 未改（无跨子包门面边，见 §3.1）。 | — |
| `web/src/app/adapters/admin-capability-ports.ts` | 新增 announcements 读 + 写六轴注入与 `site_appearance` 行映射。 | 中：其他 lane 可能追加能力轴参数；按函数签名与映射块合并。 |
| `web/src/features/admin/api/unavailable-ports.ts` | 六个写端口回退 unavailable；读端口回退空页保留，被适配器层覆盖。 | 低。 |
| `web/src/features/admin/model/configs/registry.ts` | appearance 条目 policyKey/字段/动作；公告/横幅条目行内动作声明。 | 中：其他 lane 可能改同条目或追加条目；按 config id 合并。 |
| `web/src/features/admin/hooks/use-admin-action.ts` | 公告/横幅弹窗与确认态、写结果回执、reload 回调。 | 中：动作策略表为单文件；按 intent 分支合并。 |
| `web/src/app/routes/route-modules.ts` | AdminPage 注入 announcements runtime；creation 页面注入 welcome 读轴组合。 | 中：装配 Promise.all 与组合链可能被其他 lane 扩展；按构造顺序合并。 |
| i18n 生成物 `web/src/i18n/generated/registry.ts` | 随 gen 重生成。 | 低：集成阶段统一重生成覆盖。 |

## 7. 遗留债务与未做项

### D1 · PostgreSQL 实库未验证（债务）

- **ID**：appearance-announcements-pg-001。
- **证据/根因**：本机未设置 `BASHART_TEST_PG_DSN`；迁移 SQL 仅经 SQLite 实库 round-trip 验证。
- **归属**：本 lane 后端；集成者在具备 PG DSN 的环境补跑迁移与 store 测试。
- **影响**：PG 方言下的索引/唯一约束/时间列行为未经实库确认；SQL 已避免跨域外键与 SQLite-only 捷径。
- **临时方案**：以 SQLite 实库测试作为本轮证据；PG 标记未验证。
- **退出条件**：PG DSN 可用后跑通 `go test ./capability/announcements/store/... ./capability/policysettings/store/...`（PG 实库），本债务关闭。

### D2 · 公告/横幅写编辑器：主链路已闭环，素材选择器与分段样式后置（残余项）

- **已完成**：公告新建/编辑/关闭、横幅新建/编辑/删除经弹窗表单走真实写端口；成功后重读列表；分类结果（unavailable / invalid / forbidden / not_found / unavailable / 网络异常）落 Notice，不造假成功回执。
- **后置**：
  - 公告素材选择器/上传预览（当前为素材标识文本输入，复用 assets 链路未接）；
  - 横幅标题分段样式编辑（字号/字重/字族/颜色），当前按单段标题提交；
  - 公告/横幅的服务端草稿恢复与丢弃草稿图（旧仓 pending-review 机制未复刻，见 §4.5）。
- **归属**：后续前端切片；写链路合同以后端 `api/contract.go` 为准。

### D3 · 前台消费端未接（后置）

- **现状**：后端公开端点 `/public/appearance`、`/public/welcome`、`/banner-announcements`、`/announcements` 已就绪；前台公告中心、常驻通知条、品牌外观投影（登录页/导航 Logo、文档 title/meta、页尾版权、ICP 展示位）本轮未创建消费组件。
- **未做**：layout 级公告中心/通知条组件；品牌外观投影到页面元数据与导航；公告已读标记前台调用。
- **归属**：后续前端切片；消费端只走能力包公开合同与端口注入。

### D4 · 欢迎页门禁：公开读轴已接，路由落点切换后置（部分完成）

- **已完成**：`PolicySettingsPublicPort.welcomeEnabled` 经 `/public/welcome` 读取，fail-closed；creation 页面装配经 `createCreationCapabilityPorts` 注入该读轴，替换原恒 true 回退；补窄测覆盖 true/false/失败 fail-closed。
- **未做**：页面/路由侧尚未消费 `welcomeEnabled` 做可达性裁决（未启用时的前台路由落点与重定向）；`/welcome` 独立页自身未接门禁。
- **归属**：后续切片；不手改全局用户态（旧仓 `setFeatures` 手动同步病灶不复刻）。

### D5 · 外观素材字段与部分外观投影未暴露（后置）

- **现状**：后端 `PublicAppearance` 含 `logo_light` / `logo_dark` / `login_video` / `login_poster` / `login_autoplay` / `seo_keywords` / `icp_enabled` / `icp_number`；本轮前端表单仅暴露品牌名/slug、登录标题/描述、视频/海报引用、SEO 标题/描述、页脚版权、购买链接。素材选择/上传/预览链路未接（复用 assets，不另建存储）。
- **未做**：Logo/视频/海报素材槽位选择器与预览；自动播放开关；SEO 关键词；ICP 开关与编号表单。
- **归属**：后续切片；素材链路统一走 assets 能力包。

### D6 · 灵感上新（inspiration）整域后置，本轮不做

- **现状**：未建 inspiration 包/模块/表/端点；前端无 inspiration 端口与注册表条目。
- **约束**：周期同步机制受 G8 禁定时轮询约束，落地形态（assembly maintenance job / eventbus 调度 / 既有 roster）需架构裁决（侦察报告 §4.4、附 §3）。
- **归属**：后续独立 lane。

### D7 · 旧仓 Live2D / Avatar Bundle 素材路径未核实（侦察附 §2）

- 旧仓 `appearance_live2d.go` / `appearance_avatar_bundle.go` 的 app 层方法签名与资源表归属未逐一核实；本轮未复刻这些专属上传槽位，按素材统一走 assets 的方向处理。

## 8. 提交哈希

| # | 提交 | 说明 |
| --- | --- | --- |
| 1 | `135c190c0` | feat(policysettings): 外观整包与欢迎页开关 - 键目录校验器与公开读轴 |
| 2 | `3c1d9abfe` | feat(announcements): 系统公告与常驻横幅能力包 - 三表迁移装配与 HTTP 路由 |
| 3 | `d4ae79f4a` | feat(admin): announcements 能力包与外观表单接线 - 注册表端口与 i18n 补全 |
| 4 | `70b0c3d30` / `e2acb1a47` | docs(admin-settings-gap): appearance-announcements lane 落地报告（含哈希补登） |
| 5 | `ad970be72` | feat(admin): announcements 写端口与适配器 - 公告/横幅 CRUD 分类结果翻译 |
| 6 | `f025d852a` | feat(admin): 公告/横幅编辑器弹窗与列表刷新 - 注册表动作启用与 i18n 补全 |
| 7 | `3ca317a0a` | feat(creation): 欢迎页门禁接 policysettings 公开读轴 - fail-closed 口径 |
| 8 | `f4df29c80` | docs(admin-settings-gap): 回填公告/横幅写面闭环与欢迎读轴接线证据 |

> 未合并主分支 `feat/canvas-greenfield-capability-wiring`；未 push；未触碰主 worktree 或其他 lane。
