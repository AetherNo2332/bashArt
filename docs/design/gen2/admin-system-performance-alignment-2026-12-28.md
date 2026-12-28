# 系统性能页对齐与独立路由 · 侦察结论与分包施工安排（2026-12-28）

> **性质**：本文件是「系统性能」页对齐老仓 `http://127.0.0.1:3000/admin/settings/system-performance` 的**当前态单一真源**（路由裁决 / 对齐边界 / 缺口清单 / 子 agent 写域切分）。历史侦察快照见 `docs/build/recon/**`，既有裁定见 `docs/design/gen2/admin-rulings-2026-12-24.md` §2.6 A0/A9/A10 与 §7.1，状态指针见 `docs/design/gen2/Current.md`。
> **排除面（2026-12-27 总控指令 + 2026-12-28 用户重申）**：agent 整族不施工、不补、不派（顶层 `agent/`、`web/src/features/skills`、skills / agent-lessons、`backend/capability/agentgateway`、agentworker 等，见 `Current.md:83`）；当前 `SettingsCenter` 第 4 组把 `system-performance` 与 `agent` 并列挂在 `admin.group.skills` 下，迁出时**只动 `system-performance`，不动 `agent` 任何条目与文案**。

## 1. 路由裁决

**`/admin/system-performance` 是 admin 下的单独路由，不属于 `/admin/settings` 的设置子项。**

- 老仓虽然在 `router.tsx:318` 把页面注册为 `settings/system-performance`，但导航归「运营监控」而非「系统设置」（`web/src/pages/admin/components/admin-shell.tsx:76-86`，与运行总览 / 请求明细 / 登录日志 / 邮件记录同组）；URL 前缀是历史遗留。新仓按业务语义归位，不复刻老仓 URL 形态。
- 新仓导航分组是 `model/configs/groups.ts` 的固定字母表（A 用户/权限、B 渠道/模型、C 支付/额度、D 技能/扩展、F 系统设置、G 公告/资源/记忆、H 分析看板）。系统性能独立路由声明 `group: 'H'`（对应老仓「运营监控」语义），不改分组表、不新增 i18n 分组文案。
- 新仓 `web/src/app/router.tsx:126-134` 只有一条 `admin/*` 路由，`ADMIN_CONFIGS[].route`（`web/src/features/admin/model/configs/registry.ts`）是 admin 子路由与导航/搜索的唯一真源；新增 `/admin/system-performance` 无需改 `route-paths.ts` 或 react-router。
- 现状：`system-performance` 位于 `EMBEDDED_CONFIGS`（`registry.ts:1061-1070`，无 `route`），由 `SettingsCenter` 第 4 组挂载（`ui/settings/settings-center.tsx:44,88,117`）。改造为把它迁入 `ADMIN_CONFIGS` 并声明 `route: '/admin/system-performance'`，在 `ui/admin-shell.tsx` 按 kind 分发既有 `SystemPerformancePane`，从 `SettingId`/`SETTING_PANES`/`SETTINGS_GROUPS` 移除；`SystemPerformancePane` 本身只收 `{ports}`、自持 `useSystemPerformance`，无 SettingsCenter 上下文依赖，可直接复用。

## 2. 对齐边界（不推翻既有裁定）

「对齐老仓页面」= 对齐**可观察行为与语义归位**，不是全量复刻老仓字段与写操作。以下已裁定项维持，不得重开：

| 已裁定 | 口径 | 依据 |
| --- | --- | --- |
| A9 | 15s 自动刷新**不迁**（G37 禁轮询），保留手工「重新读取」 | `admin-rulings-2026-12-24.md:168`；`AGENTS.md` §6 |
| A10 | host / disk / loadAverage / 宿主内存 / pg 内部统计 / Redis `cacheGroups` / cache clear / hostname / pid **不做** | `admin-rulings-2026-12-24.md:169`；`capability/observability/api/contract.go:11-13` |
| A0 / R1 | `POST /admin/system-performance/cache/clear` **不迁**（本仓无可清理运行时缓存层，补端点属假动作） | `admin-rulings-2026-12-24.md:159`；`admin-settings-capability-policy-2026-12-23.md:320` |
| B7 | observability 严格只读：模块无写方法、HTTP 仅 GET、无 store / 缓存 / timer | `admin-rulings-2026-12-24.md:171` |

新仓 wire 真源为 `backend/capability/observability/api/contract.go` → `UPDATE_OBSERVABILITY_CONTRACTS=1` 生成 `web/src/capabilities/observability/generated/contracts.ts`，前端 `web/src/capabilities/observability/contracts.ts` 别名转发；**禁止按老仓 snake_case 复制字段名或建第二份清单**。

## 3. 侦察对照与缺口清单

### 3.1 老仓页面（只读参照 `F:\Trae projects\open-ai-canvas\`）

- 页面：`web/src/pages/admin/settings/system-performance-page.tsx`；API：`web/src/services/api/system-performance.ts`；后端：`backend/internal/handler/admin_system_performance.go`、`backend/internal/app/admin_system_performance.go`、`backend/internal/app/system_metrics_*.go`、`repository/system_performance.go`。
- 行为：状态徽章 healthy/degraded/快照过期 + 采集时间 + 进程 uptime；4 张核心 KPI（系统内存或进程堆 / 数据磁盘 / DB 连接 / Redis）；服务器与进程、进程内存、数据库、Redis、缓存维护分区；15s 自动刷新开关 + 手工刷新；确认弹窗 + 白名单清缓存写操作。
- 白名单 4 组强依赖老仓自研 `canvas:*` 键空间、`platform.Coordinator` 与 `BoundedReadCache`——新仓无该运行时层，故 A0/R1 裁定不迁。

### 3.2 新仓已覆盖（前后端已接通，仅路由/展示归位）

- 后端 `capability/observability`：`GET /admin/system/performance`（全量）与 `.../process`（进程子集），四轴 `ProcessRuntime`（uptime/go_version/os/arch/num_cpu/gomaxprocs/goroutines/heap_alloc_bytes/heap_sys_bytes/heap_objects/sys_bytes/gc_count/last_gc_at）、`BuildSummary`（version/revision/build_time/database_driver/subsystems）、`DatabaseStats`（connected/ping_latency_ms/池 8 计数）、`RedisStats`（configured/connected/version/uptime/memory/keys/clients/hit_rate/expired/evicted/pool）；nil 探针或上游失败返回 503 分类码，不返零值冒充健康。
- 装配：`assembly/observability.go` + `cmd/server/main.go:99-118,228-235`；`nginx.conf:39-40` 已含 `system` 白名单，独立路由**不新增后端端点、不改 nginx**。
- 前端：`features/admin/ui/system-performance-pane.tsx` + `hooks/use-system-performance.ts` + `model/axes/system-performance.ts` + `app/adapters/admin-capability-ports.ts:2472-2501`；全量 503 时回退 `/process` 进程子集并显式提示 wire code，不把失败渲染成零值；i18n `admin.systemPerformance.*` 与 `admin.config.system-performance.title/description` 已就绪（`generated/registry.ts:1243-1244,2520-2568`）。

### 3.3 前后端缺口（按「是否需裁决」分组）

| 编号 | 缺口 | 归属 | 状态 / 处置 |
| --- | --- | --- | --- |
| **F-ROUTE** | 系统性能从 `SettingsCenter` 迁出为 `/admin/system-performance` 独立路由；`group` 由 `F` 改为 `H`（分析看板，对应老仓「运营监控」） | 前端 `features/admin` | **可直接派工**（本轮用户已裁定） |
| **F-UI** | 独立页按老仓语义补齐展示结构：状态徽章 + 采集时刻 + 手工刷新 + 按四轴分区（进程 / 装配 / DB 池 / Redis）+ 503 局部不可用提示；不引入自动刷新、不清缓存、不造 A10 字段 | 前端 `features/admin` | **可直接派工**（复用 `SystemPerformancePane`） |
| **B-WIRE-1** | `BuildSummary.Subsystems` 契约已声明但 `assembly` 未注入、前端未消费 | 后端 `assembly` + 前端 | 需确认真源（装配已知启用子系统清单）后补，不伪造 |
| **B-WIRE-2** | `RedisPoolStats` 契约已声明但装配恒零（当时单连接 RESP 无池） | 后端 `assembly` + `capability/observability/api` | **已解决（2026-12-28）**：真源已存在（go-redis v9 客户端自带真实连接池，`8d610a40e`），已恢复 6 项 int64（`total_conns`/`idle_conns`/`pending_requests`/`hits`/`misses`/`timeouts`），装配经 `ObservabilityDeps.RedisPool` 注入（`ca721e903`/`9536093a5`/`e3f4150ac`）；`stale_conns`/`wait_count`/`unusable`/`wait_duration_ns` 无消费方不补 |
| **B-DECIDE-1** | `activeWorkerTasks`（老仓进程区显示「N 个 Worker 正在执行」），新仓无全局活跃任务读口 | 需新增跨 `capability/task` 只读端口 + assembly 注入 | **待用户裁决**（补则跨包扩端口，不补则维持现状） |
| **B-DECIDE-2** | `databaseBytes` / `schema{current,expected,ready}`（老仓数据库区展示库大小与迁移版本） | 扩 `DatabaseProbe` 或新增迁移只读端口 | **待用户裁决**（`migrations/migrations.go` 可提供期望/已应用版本） |
| **B-DECIDE-3** | Redis `mode`（装配已知 `cfg.Redis.Driver`）与 `latencyMs`（装配 Ping 计时） | `api/contract.go` + `snapshot/projection.go` + `assembly/observability.go` | **待用户裁决**（属 A10 未列项，改动会变更生成物 SHA 与陈旧注册） |
| **B-NO** | Redis `statusMessage`、宿主/磁盘/负载/宿主内存/pg 内部统计/缓存组/清缓存/15s 刷新 | — | **不补**（A9 / A10 / A0-R1；503 分类错误已表达不可用语义） |

## 4. 子 agent 施工安排（严格分包、写域互斥）

按「先前端独立路由闭环，再按裁决补后端字段」两阶段派工；**同一文件同一时间只有一个 owner**，各槽只按显式 pathspec 提交（`git commit --only -- <pathspec>`），不主动 push。

### 阶段一（无需新裁决，可直接派）

| 槽 | 写域（独占） | 施工内容 | 验收 |
| --- | --- | --- | --- |
| **S1 前端壳与注册表** | `web/src/features/admin/model/configs/registry.ts`、`registry.test.ts`、`ui/admin-shell.tsx`、`ui/settings/settings-center.tsx`、`hooks/use-admin-data.ts`（仅 `system-performance` 相关行） | `ADMIN_CONFIGS` 增 `{id:'system-performance', route:'/admin/system-performance', group:'H', kind:'system-performance'}`；`EMBEDDED_CONFIGS` 删该条；`admin-shell.tsx` 增按 kind 分发 `SystemPerformancePane`；`SettingsCenter` 删该 id 与挂载（`agent` 原样保留）；同步 `registry.test.ts` 数量/路由/旧路径断言；不改 `groups.ts`、不改 i18n | `bun run typecheck`、`bun test --isolate src/features/admin/model/configs/registry.test.ts`、`bun run guard` |
| **S2 前端展示面** | `web/src/features/admin/ui/system-performance-pane.tsx`、`hooks/use-system-performance.ts`（仅展示与状态提示） | 对齐老仓可观察布局与状态语义（状态徽章 / 采集时刻 / 四轴分区 / 503 局部提示），沿用现有 `admin.systemPerformance.*` i18n key；**不改** `model/axes/`、`app/adapters/`，不引入轮询、A10 字段与清缓存按钮 | `bun test --isolate src/features/admin`、`bun run guard`（G37 绿灯） |

> S1 与 S2 写域零交集，可并行；两者都避开 `web/scripts/guard.mjs` 等并发会话写域。
>
> **阶段一已落盘·已提交（`c74b11b8a`，2026-12-28）**：S1 把 `system-performance` 从 `EMBEDDED_CONFIGS` 迁入 `ADMIN_CONFIGS`（`group:'H'`、`route:'/admin/system-performance'`），`admin-shell.tsx` 按 `kind` 分发 `SystemPerformancePane`，`SettingsCenter` 移除该 id（`agent` 原样保留），`registry.test.ts` 同步数据事实断言（24 / 20 条）；S2 补 `healthy`/`degraded`/`stale`/`partial` 状态徽章、刷新中禁用态、刷新失败保留上次成功快照与 stale Notice（6 条 i18n key 经 `bun run i18n:gen` 同步）。集成验收 `bun run verify` 全绿（2411 pass / 0 fail，i18n 4690 keys × 2，guard 1299 文件，B1/B2/B3 通过）。

### 阶段二（待用户对 B-DECIDE-1/2/3 裁决后派）

| 槽 | 写域（独占） | 架构约束 |
| --- | --- | --- |
| **S3 后端能力包** | `backend/capability/observability/api/{contract.go,deps.go}`、`snapshot/**`、`surface/http/**`、`module_test.go`、`api/contracttest/**` | R1–R6 / S1–S6；新 IO 状态必须在 `api/deps.go` 声明窄端口，仅 `assembly/` 与 `module.go` 引用（G3）；能力包禁 import `database/sql`、禁 `init`、禁写方法、禁 ticker；int64 数值口径；`UPDATE_OBSERVABILITY_CONTRACTS=1` 重生成前端 contracts.ts 并更新生成物 SHA 陈旧断言 |
| **S4 装配与生成物** | `backend/assembly/observability.go`、`cmd/server/main.go`、生成物 `web/src/capabilities/observability/generated/contracts.ts` + `declaration_stale.go` 对应登记行 | 装配侧实现端口，不改业务能力包内部、不改 nginx（复用既有 `system` 白名单）；契约变更须先字段集合裁决再改实现 |
| **S5 前端适配器跟随** | `web/src/app/adapters/admin-capability-ports.ts`（`axisSystemPerformance` 与窄测） | 消费生成物，不手写镜像 DTO；保留 503 分类回执与 `/process` 回退语义 |

### 集成验收（每阶段收口由主 agent 跑）

- 后端：`go build ./...`、`go test ./capability/observability/... -count=1`、`go run ./scripts/arch --quiet`、`go run ./scripts/arch --decl`
- 前端：`bun run verify`（i18n:check → typecheck → test → build → guard → size）
- 提交：各槽 `--only` 精确提交，不混入并发会话的 `nginx.conf`、`web/scripts/guard.mjs`、`web/scripts/guard.test.ts` 等改动。

## 5. 侦察证据索引

- 老仓：`web/src/pages/admin/settings/system-performance-page.tsx`、`web/src/services/api/system-performance.ts`、`backend/internal/handler/admin_system_performance.go`、`backend/internal/app/admin_system_performance.go`、`backend/internal/app/system_metrics_*.go`、`web/src/router.tsx:318`、`web/src/pages/admin/components/admin-shell.tsx:84`、`web/test/system-performance-page.test.ts`、`docs/content/docs/admin-guide/operations.mdx:6-16`。
- 新仓：`backend/capability/observability/api/contract.go`、`api/deps.go`、`snapshot/{snapshot,projection}.go`、`surface/http/handler.go`、`assembly/observability.go`、`cmd/server/main.go:99-118,228-235`、`web/src/features/admin/ui/system-performance-pane.tsx`、`model/configs/registry.ts:1061-1070`、`ui/settings/settings-center.tsx:44,88,117`、`app/adapters/admin-capability-ports.ts:2472-2501`。
- 历史档案（只读、不改写）：`docs/build/recon/legacy-ui-inventory-and-greenfield-gap-2026-12-20.md:206`、`docs/build/recon/2026-12-16-page-recon/06-admin.md:18`、`docs/build/recon/2026-12-19-admin-settings-gap/08-policy-runtime-ops.md:64-69,155-156,201,297`、`docs/build/2026-12-23-admin-settings-handoff.md:118,210,229`。其中 `/admin/settings/system-performance` 均为老仓侦察快照或历史 GAPP 占位记录，不是新仓当前态。
