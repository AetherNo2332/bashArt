# logs-feedback lane · 施工报告（2026-12-19）

> 基线：`742cee216`；分支：`feat/admin-logs-feedback`；worktree：`F:\Trae projects\bashArt-greenfield-wt-logs-feedback`。
> 侦察报告：`docs/build/recon/2026-12-19-admin-settings-gap/10-analytics-logs-feedback.md`。
> 范围裁决依据：报告 §6.1 优先级表。

## 1. 状态与一句话结论

**状态：完成（P0 范围内）。**

后端 `api_call_logs` 写链路已核实并补齐落库；channeladmin 调用日志管理读面（列表 / 详情 / 统计 / CSV 导出）已接通合同、store、HTTP 装配与 SQLite 实库测试；前端 admin logs 面板与详情抽屉已接真实能力包，未接轴保持空态、不造假。feedback 基础闭环、diagnostics、analytics 聚合看板、失败恢复链路按报告优先级后置，登记为遗留债务。

> **2026-12-22 补齐复核**：`DEBT-FILTER-01`、`DEBT-MEDIA-01` 已关闭；`DEBT-ANALYTICS-01` 已补日志维度聚合看板（任务 / 账本维度仍未建，保留未关闭）；详见 §10。

## 2. 范围裁决

| 项 | 报告优先级 | 本轮处理 |
| --- | --- | --- |
| channeladmin 日志管理读面（列表/筛选/详情）+ 执行链路落库确认 | P0 | **已做** |
| feedback 用户提交 / 我的收件箱 / 管理列表 / 答复 / 归档 / 附件 | P1 | 未做，保持 fallback 空态，登记债务 |
| diagnostics 诊断预览 / 导出 / 客户端事件采集 | P1 | 未做，登记债务 |
| analytics 聚合大看板（KPI / 趋势 / 模型·用户·失败 / CSV） | P2 | 未做，登记债务 |
| 失败任务恢复（查询上游 / URL 转存 / 媒体重排 / 批量） | P2 | 未做，依赖 task 执行域与 billing 规则，登记债务 |

## 3. 后端改动清单

### 3.1 写链路核实与补齐

- **核实结论**：基线仓内 `CallLogger.Log` 除 channeladmin 自身与测试外没有真实调用点；上游调用只出现在 assembly 四处执行路径（workbench create / poll、agent billing agent 适配器 / text 适配器）。写链路原先未落库。
- **补齐方式**：
  - 新增 `backend/assembly/calllog_recorder.go`：`recordCallLog` best-effort 同步记录 helper；logger/store 失败吞掉、不阻断执行；**不轮询、不起 goroutine、不重试**（遵守 G8）；entry 只携带元数据，请求/响应报文不入参，密钥与 URL query 由 channeladmin logger 脱敏。
  - 挂载点（共 6 处 `recordCallLog` 调用）：
    - `backend/assembly/workbench_worker.go:306`、`:317`、`:326`（create 路径）；
    - `backend/assembly/workbench_worker.go:678`（poll / `executePollAttempt` 路径）；
    - `backend/assembly/agent_billing.go:387`（agent 适配器）、`:427`（text 适配器）。
  - `executePollAttempt` 签名新增 channelID / userID / taskID 透传；`backend/assembly/workbench_worker_test.go` 四个直接调用点占位值同步（c1 / u1 / task-1）。

### 3.2 管理读面（合同 / store / HTTP / 装配）

| 层 | 文件 | 变更 |
| --- | --- | --- |
| api 合同 | `backend/capability/channeladmin/api/contract.go` | `ApiCallLog` 增补 `Operation / ProviderRequestID / Method / EndpointPath`；新增 `CallLogFilter`、`CallLogStats`、`CallLogPage` DTO；新增读端口 `CallLogReader`（`CallLogs / CallLogByID / CallLogStats`）；`Store` 接口增补 `CallLogs / CallLogByID / CallLogStats` |
| store 实现 | `backend/capability/channeladmin/store/calllog_store.go`（新建） | 读轴 SQL：分页、状态/模型/关键词筛选、按 ID 读、聚合统计；`scan` / `escapeLike` / 分页归一；读方法收进独立新文件以降低与 channels-models lane 的集成冲突 |
| store 写轴 | `backend/capability/channeladmin/store/store.go` | `InsertCallLog` 列清单同步加法列 |
| module | `backend/capability/channeladmin/module.go` | 读轴方法落地；编译期接口断言 `api.CallLogReader` |
| HTTP 面 | `backend/capability/channeladmin/surface/http/calllogs.go`（新建） | `NewCallLogHandler`；错误 JSON 形状跟随现有 handler 约定；鉴权门禁复用现有 admin 闭包 |
| HTTP 测试 | `backend/capability/channeladmin/surface/http/calllogs_test.go`（新建） | 403 未授权、list、detail、missing、stats、CSV、非法时间 400 |
| SQLite 测试 | `backend/capability/channeladmin/store/store_sqlite_test.go` | 新增 `TestStore_CallLogReadAxis`：插入 3 条，校验分页 / 状态 / 模型 / 关键词筛选 / 详情 / 未找到 / 聚合统计 |
| contracttest fake | `backend/capability/channeladmin/api/contracttest/contracttest.go` | Memory fake 补读轴三方法 |
| 装配 | `backend/assembly/workbench.go:256`、`:280-281` | 构造 `NewCallLogHandler` 并挂载 `/admin/api-logs` 与 `/admin/api-logs/`（子路径 `:id` / `stats` / `export.csv` 由 handler 内部路由分发） |

### 3.3 HTTP 端点

- `GET /admin/api-logs` — 调用日志列表（筛选 + 分页）
- `GET /admin/api-logs/:id` — 日志详情
- `GET /admin/api-logs/stats` — 聚合统计（总数 / 成功 / 失败 / 平均时延）
- `GET /admin/api-logs/export.csv` — 按筛选导出 CSV

### 3.4 迁移与 ownership / DAG

- **迁移号段**：`backend/migrations/00062_channeladmin.sql`（新建，未与 `00063-00067` 冲突）。
  - 加法列（`TEXT NOT NULL DEFAULT ''`，存量行回填空串）：`operation`、`provider_request_id`、`method`、`endpoint_path`。
  - 索引：`idx_api_call_logs_status(status, created_at)`、`idx_api_call_logs_model(model, created_at)`。
- **ownership**：`backend/migrations/ownership.txt:54` 既有 `api_call_logs channeladmin`，归属不变，本轮未改。
- **DAG 白名单边**：未新增跨域门面边；读面与写轴均在 channeladmin 域内，`scripts/arch/dag.txt` 无需改动。

## 4. 前端改动清单

### 4.1 能力包 `web/src/capabilities/channeladmin/`（新建）

- `contracts.ts`：wire DTO（`CallLogRecord / CallLogPage / CallLogStats / CallLogQuery`）、错误分类 `CallLogErrorCode / CallLogError`。
- `ports.ts`：按能力轴的读端口接口 `CallLogAdminReadPort`。
- `adapter.ts`：真实 HTTP 适配器 `createChannelAdminAdapter`；错误分类对齐 payment/affiliate 既有模式（forbidden / not_found / route / method / invalid / unavailable / aborted / network / unknown）；`credentials: 'include'`；AbortSignal 透传；只拉元数据与脱敏摘要，不请求报文。
- `index.ts`：门面再导出窄类型与适配器工厂。

### 4.2 装配 / 端口 / 注册表

- `web/src/app/adapters/channeladmin-runtime.ts`（新建）：`appChannelAdminAdapter` 单例。
- `web/src/app/adapters/admin-capability-ports.ts`：`channelAdmin` 入参；映射 `listAnalyticsLogs / getCallLogDetail / getCallLogStats / exportCallLogsCsv`；`toCallLogQuery` 域筛选 ↔ 能力包查询；`callLogToRow` DTO ↔ `AdminRow` 投影。
- `web/src/app/routes/route-modules.ts`：Promise.all 加入 channeladmin runtime 并传入端口装配。
- `web/src/features/admin/model/ports.ts`：`AdminPorts` 新增三读方法 + CSV 导出方法。
- `web/src/features/admin/model/types.ts`：新增 `AnalyticsLogStats`。
- `web/src/features/admin/api/unavailable-ports.ts`：fallback 补齐同名方法（保持接口完整；真实适配器在链上覆盖）。
- `web/src/features/admin/model/configs/registry.ts`：logs 条目缺口由 `B-04` 改为 `capability`；列声明补 `channel`；端口名 `listAnalyticsLogs`。
- `web/src/features/admin/hooks/use-admin-data.ts`：`AdminConfigData` 补 `page` 字段，列表回填分页页码。
- `web/src/features/admin/index.ts`：导出 `AnalyticsLogStats`。

### 4.3 面板与 i18n

- `web/src/features/admin/ui/panes/logs-pane.tsx`（重写）：统计卡（总数 / 成功 / 失败 / 平均时延）、导出 CSV 按钮、列表行点击打开 Radix 详情抽屉（时间 / 用户 / 渠道 / 模型 / 协议 / 操作 / 方法 / 路径 / 状态 / HTTP 状态 / 时延 / 任务 ID / 供应商请求 ID / 错误摘要）；详情与统计经 `AdminPorts` 按需拉取，未接渲染空态，不造假记录或假文件。
- i18n：`messages/zh-CN.ts` 与 `messages/en-US.ts` 镜像新增 key（`common.loading`、`action.exportLogsCsv`、`column.channel`、`logs.stat.*`、`logs.detail.*`、`logs.notice.*`）；`bun run i18n:gen` 后生成物 `src/i18n/generated/registry.ts`、`boot-messages.json` 随分支提交；无硬编码中文。

## 5. 待裁决点的保守选择与理由

1. **日志报文是否落库**：选保守方案——**不落库请求/响应报文**，仅持久化元数据与脱敏错误摘要；前端不接收、不展示报文。理由：报文可能携带密钥、Cookie 与个人数据，与既有 `calllog` 脱敏口径一致；旧仓"列表 Omit 报文、详情单读"的口径在新架构不沿用。
2. **读面落点**：收进 channeladmin（不另起 observability / analytics 包）；读方法与 HTTP handler 各自独立新文件，尽量隔离与 channels-models lane 的集成冲突。
3. **feedback 归属**：按报告 §4.1 预留 `capability/feedback`，但本轮不建；未在 admin/account 造半成品假接线。

## 6. 测试证据

### 6.1 后端（`<wt>\backend`）

- `go build ./...` — 退出码 0，无输出错误。
- `go test -count=1 ./assembly/... ./capability/channeladmin/...` — 全部 ok：
  - `assembly` 72.294s；`assembly/contracttest` 2.922s；
  - `capability/channeladmin` 4.015s；`calllog` 2.860s；`calllog/internal` 2.943s；`channels` 2.853s；`channels/internal` 4.033s；`pricingtier` 2.830s；`store` 5.943s；`surface/http` 2.925s。
- 竞态：`go test -race -count=1 ./capability/channeladmin/...` 全部 ok（channeladmin 6.238s、store 22.600s、surface/http 10.872s 等），无 race 报告。
- SQLite 实库测试：`TestStore_CallLogReadAxis`（`store/store_sqlite_test.go:154`）；既有 `TestStore_PlaceholderRebindAndCallLog` 等回归通过。
- HTTP 窄测：`TestCallLogRejectsUnauthorized`、`TestCallLogListDetailStatsCSV`、`TestCallLogRejectsMalformedTimeFilter`（`surface/http/calllogs_test.go`）。
- 架构守卫：`go run ./scripts/arch --quiet` → `arch: OK (0 findings, no baseline, no exemptions)`；其余 `arch: observe:` 条目为既有 advisory 观察项，非准入闸门。
- **PostgreSQL**：本机 `BASHART_TEST_PG_DSN` 未设置，**PG 实库未验证**；涉 SQL 变动以 SQLite 实库测试覆盖，PG 回归登记为遗留债务（见 §7.7）。`go vet -tags pg_live ./capability/channeladmin/...` 编译通过；`assembly` 既有 pg_live 测试 `pg_live_notify_retry_test.go` 存在一处与 `payment/api.Gateway` 接口对齐相关的编译缺口（`notifyGateway` 缺 `Query` 方法），经 `git diff 742cee216` 核对为基线即存在，非本轮引入，不在本 lane 范围内修复。

### 6.2 前端（`<wt>\web`）

- `bun run i18n:gen` → `[i18n] 已生成 src\i18n\generated\registry.ts（2269 keys × 2 locales）`。
- `bun run typecheck` → 退出码 0，零错误。
- `bun test --isolate src/features/admin src/capabilities/channeladmin src/app/adapters` → **70 pass / 0 fail**，9 个文件，567 次 expect 调用。
- `bun run lint` → `[guard] 通过（827 文件）`；输出中 G24/G24b 等为既有 advisory 分类提示，跨各域端口普遍存在，非本轮新增阻断项。
- `bun run i18n:check` → `[i18n] 注册表一致（2269 keys × 2 locales）`。
- `bun run build` → `✓ built in 2.28s`；`web/dist/` 为产物，未提交。

## 7. 遗留债务与未做项

| ID | 证据 / 根因 | 归属 | 影响 | 临时方案 | 退出条件 |
| --- | --- | --- | --- | --- | --- |
| DEBT-FB-01 | feedback 域完全空白：无 `capability/feedback`、无迁移 / ownership；account `getFeedbacks`、admin `listFeedbacks` 保持 fallback 空态 | 后续 feedback lane（报告 §4.1 / P1） | 用户无法提交反馈，管理侧无反馈收件箱 | 前端保持空态外壳，不造假成功回执 | feedback 合同 → store → 迁移 → surface → 两端适配落地 |
| DEBT-DIAG-01 | diagnostics 预览 / 导出 / 客户端事件采集未建；account `exportDiagnostics` 回退 null | 后续 diagnostics lane（报告 §4.4 / P1） | 用户无法导出诊断包 | 诊断 pane 空态占位 | 诊断聚合只读投影 + 脱敏 zip + 前端采集链路落地 |
| DEBT-ANALYTICS-01（部分完成） | **2026-12-22**：日志维度聚合已落地（`GET /admin/api-logs/analytics` 的 KPI / P95 / 趋势 / 模型·用户·失败排行 + 前端运行总览真实看板 + CSV 导出）；**仍缺**任务 / 账本投影与活跃用户口径，退出条件未完全满足 | 后续 analytics lane（报告 §4.3 / P2） | 任务 / 财务 / 活跃用户维度运营总览仍不可用 | 运行总览已显示日志维度真实聚合与空态，不造假指标 | 基于日志 / 任务 / 账本投影的完整聚合合同与导出落地 |
| DEBT-RECOVERY-01 | **2026-12-22 复核仍开放**：失败任务恢复链路（查询上游 / URL 转存 / 媒体重排 / 批量）未做；强依赖 task 执行域与 billing 重试 / 退款规则，本轮未造恢复假入口 | task / billing 协作域（报告 §6.1 / P2） | 失败视频任务不可在管理侧恢复 | 前端无恢复动作入口 | task 上游查询、URL 转存、媒体重排计费与退款约束明确后开放 |
| ~~DEBT-MEDIA-01~~ **已关闭（2026-12-22）** | 2026-12-22 补齐：详情读时从 task 快照 + assets 推导媒体投影（`media_resource_id / media_kind / media_name`，不落库，owner 双校验），新增 `GET /admin/api-logs/{id}/media`（Range / `?download=1` / `private, no-store`），前端详情抽屉媒体预览与下载；证据见 §10 | channeladmin + assembly + admin 前端 | 已消除 | — | 已验证通过（见 §10） |
| ~~DEBT-FILTER-01~~ **已关闭（2026-12-22）** | 2026-12-22 补齐：状态 / 模型 / 用户 / 渠道 / 能力 / 关键词 / 时间范围筛选控件全部接入 `CallLogFilter`，adapter 映射 `channel_id` / `capability`；证据见 §10 | channeladmin 前端 | 已消除 | — | 已验证通过（见 §10） |
| DEBT-PG-01 | PG 实库 DSN 未设置，SQL 变动仅经 SQLite 实库测试验证 | 集成 / 环境 | PG 方言行为未回归 | 迁移为加法列 + 标准索引，SQL 用 `?` 占位并经 sqltext 处理 | 环境补齐 `BASHART_TEST_PG_DSN` 后跑 PG 实库回归 |
| DEBT-PG-02 | `assembly/pg_live_notify_retry_test.go` 在 pg_live tag 下编译缺口：`notifyGateway` 未实现 `payment/api.Gateway.Query`；基线 `742cee216` 即存在，与本 lane 改动无关 | payment / assembly 域 | pg_live 装配测试包不能整体编译（channeladmin 包不受影响） | 本 lane 未触碰该文件，未顺手修复 | 对应 payment/assembly lane 对齐 `Gateway` 接口后恢复 pg_live 编译 |

## 8. 共享文件改动清单与冲突风险

### 8.1 后端共享文件（与 channels-models lane 潜在重叠）

| 文件 | 本轮改动 | 冲突风险 |
| --- | --- | --- |
| `capability/channeladmin/api/contract.go` | DTO 增补 + 读端口 + Store 接口扩展 | **中**：两 lane 同扩合同，集成时需合并 DTO 与接口方法 |
| `capability/channeladmin/module.go` | 读轴方法 + 接口断言 | 中：两 lane 同改 module 装配 |
| `capability/channeladmin/store/store.go` | `InsertCallLog` 列清单小改 | 低：仅写轴列清单 |
| `assembly/workbench.go` | 构造并挂载 call-log handler | 中：渠道聚合 / 健康 / 启停 / 排序 / fetch-import-test 可能同文件装配 |
| `assembly/workbench_worker.go` | 写链路 3 处挂载 + `executePollAttempt` 签名透传 | **中**：执行路径同文件，签名改动需集成核对 |
| `assembly/agent_billing.go` | 写链路 2 处挂载 | 低-中：适配器调用点旁挂记录 |
| `assembly/workbench_worker_test.go` | 签名同步 | 低：测试占位值 |

**本轮新增隔离文件（建议集成时优先保留为独立文件，避免把读面塞进既有 handler/store）**：
- `backend/assembly/calllog_recorder.go`
- `backend/capability/channeladmin/store/calllog_store.go`
- `backend/capability/channeladmin/surface/http/calllogs.go`
- `backend/capability/channeladmin/surface/http/calllogs_test.go`
- `backend/migrations/00062_channeladmin.sql`

### 8.2 前端共享文件

| 文件 | 本轮改动 | 冲突风险 |
| --- | --- | --- |
| `app/adapters/admin-capability-ports.ts` | channelAdmin 入参 + 四端口映射 + 投影函数 | 中：其他 lane 可能同扩适配器参数与映射 |
| `app/routes/route-modules.ts` | 接入 channeladmin runtime | 低：Promise.all 数组增补 |
| `features/admin/model/configs/registry.ts` | logs 条目 gap 与列声明 | 低：单条目改动 |
| `features/admin/api/unavailable-ports.ts` | fallback 三方法 | 低：回退补齐 |
| `features/admin/model/ports.ts` / `types.ts` | AdminPorts 新方法 / AnalyticsLogStats | 中：端口类型同扩 |
| `features/admin/hooks/use-admin-data.ts` | AdminConfigData.page | 低：数据形状补字段 |
| `features/admin/ui/panes/logs-pane.tsx` | 面板重写（统计卡 / 导出 / 列表 / 抽屉） | 中：面板行为变更，集成时核对既有 mount 断言 |
| `features/admin/messages/zh-CN.ts` / `en-US.ts` | 新增 i18n key 镜像 | 低：key 追加；集成阶段重新 gen |
| `src/i18n/generated/registry.ts` / `boot-messages.json` | i18n 生成物 | 低：集成时重新生成覆盖 |

### 8.3 集成注意

- 本 lane 与 channels-models lane 在 `capability/channeladmin` 域内各改各的：本 lane 负责调用日志读面与写链路，channels-models lane 负责渠道聚合 / 健康 / 启停 / 排序 / fetch-import-test；集成阶段解冲突时，读面 SQL 与 HTTP 路由应保留为独立子文件。
- 未合并主分支 `feat/canvas-greenfield-capability-wiring`；未 `git push`；未触碰主 worktree 或其他 lane worktree。

## 9. 提交哈希

- `1817158b8` — feat(backend): channeladmin 调用日志写链路落库接线（best-effort 同步记录，不轮询不阻断执行）
- `c9f0599cc` — feat(backend): channeladmin 调用日志管理读面（合同 / store / HTTP / 装配 / 00062 迁移）
- `145174687` — feat(front): admin 调用日志面板接线（能力包 / adapter / registry / 面板 / i18n）
- 本报告文件本身随分支提交（HEAD 为 docs 提交），不在上表自引用哈希。

## 10. 2026-12-22 请求明细补齐复核（债务勾销）

承接「请求明细补齐施工」指令，在管理后台请求明细与运行总览面补齐以下内容并实测（架构落点仍为 `capability/channeladmin`，未新建 observability/requestlog 能力包，未改 `api_call_logs` 表结构）。

### 10.1 补齐内容

- **筛选补齐（关闭 DEBT-FILTER-01）**：`AnalyticsLogQuery` 增加 `channel` / `capability`，`emptyLogQuery()`、`use-admin-data` 依赖与 `toCallLogFilters` 同步映射 `channel_id` / `capability`；`logs-pane` 新增渠道（选项来自 `ports.listChannels()`，失败 / 空仅留“全部渠道”）与能力（全部 + text/image/video/audio）筛选控件，进入列表 / 统计 / 导出 query，重置清空。
- **媒体投影与预览下载（关闭 DEBT-MEDIA-01）**：`ApiCallLog` 增加读时投影字段 `media_resource_id / media_kind / media_name`（不落库），详情读经注入端口 best-effort 从 task 快照 + assets 推导（`snapshot.UserID == log.UserID`、`resource.UserID == ref.UserID` 双校验，缺失 / 不匹配 404）；新增 `GET|HEAD /admin/api-logs/{id}/media`（`http.ServeContent` Range 206、`?download=1` 附件、`private, no-store`、安全文件名）；前端能力包增加 `logMedia`，admin 端口增加 `readCallLogMedia`，详情抽屉按 `mediaKind` 提供预览（`<img>` / `<video controls>` / `<audio controls>`）与下载，对象 URL 关闭 / 切换 / 卸载时回收，失败走 warning Notice。
- **日志维度运行总览（DEBT-ANALYTICS-01 部分完成）**：新增 `GET /admin/api-logs/analytics`（复用 `CallLogFilter`，缺省最近 30 天、跨度上限 366 天、非法窗口 400），只读聚合 `api_call_logs`：KPI（total / succeeded / failed / success_rate / avg / P95 / unique_users）、UTC 日趋势、模型·用户·失败排行（各按次数降序 LIMIT 50，空数组为 `[]`，分母 0 时 success_rate 为 `null`；P95 用 `ORDER BY latency_ms LIMIT 1 OFFSET (total-1)*95/100`）；`api.Store` 未改，经窄接口 `CallLogAnalyticsStore` 断言接入。前端 `overview-pane` 替换为真实看板（6 张 KPI、趋势条形列表、模型 / 用户 / 失败表、请求明细 CSV 导出），`getAnalyticsOverview` 接真实 `logAnalytics()`，`registry` 移除 overview 占位 `gap: B-06`。**未做**任务 / 账本投影与活跃用户口径，故该债务保留未关闭。
- **未做**：`DEBT-RECOVERY-01`（查询上游 / URL 转存 / 媒体重排 / 批量）仍依赖 task 执行域与 billing 规则，未造恢复入口。

### 10.2 实测证据（2026-12-22）

- 后端：`go test -count=1 ./capability/channeladmin/...` 全部 ok；`go test -count=1 ./assembly/ -run 'CallLog|Workbench|Admin'` ok（并行施工全量 `./assembly/` 亦 ok）；`go build ./...` exit 0；`go run ./scripts/arch` → `arch: OK (0 findings, no baseline, no exemptions)`。
- 前端：`bun run i18n:check` → `3077 keys × 2 locales` 一致；`bun run typecheck` 无错误；`bun test --isolate src/features/admin src/capabilities/channeladmin src/app/adapters` → 320 pass / 0 fail；`bun run test` → 1597 pass / 0 fail（234 文件）；`bun run guard` 通过（1006 文件）；`bun run build` ✓ built。
- 后端新增测试文件：`capability/channeladmin/store/calllog_analytics_sqlite_test.go`、`capability/channeladmin/module_media_analytics_test.go`、`capability/channeladmin/surface/http/calllogs_media_analytics_test.go`、`assembly/calllog_media_test.go`。
- 未提交（本轮改动留在工作区，未 `git add/commit`；工作区其它 storage quota / OSS WIP 原样保留）。

### 10.3 债务表变化

- 关闭：`DEBT-FILTER-01`、`DEBT-MEDIA-01`（证据见 §10.2）。
- 部分完成、仍开放：`DEBT-ANALYTICS-01`（日志维度已落地；任务 / 账本维度与活跃用户口径未做）。
- 仍开放：`DEBT-FB-01`、`DEBT-DIAG-01`、`DEBT-RECOVERY-01`、`DEBT-PG-01`、`DEBT-PG-02`。
