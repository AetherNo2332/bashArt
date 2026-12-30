# channels-models lane · 施工报告（2026-12-19）

> 基线 `742cee216`，分支 `feat/admin-channels-models`。范围对齐侦察报告 `03-channels-models.md` P0 收敛。
>
> **2026-12-26 后置注记**：providercatalog 四端点 + 三步向导已落地并挂载 `channels-workspace`（`3453fc265` 等）；本文 2026-12-19 的「未接 / 缺失」为当时记录。

## 1. 状态与结论

**状态：完成（P0 收敛；第二轮写面前端闭环）。** 后端 channeladmin 后台渠道聚合读 / 健康汇总 / 启停 / 排序 / 上游 fetch-import 合同与装配就位；logicalmodel 后台模型投影读面合同就位。第二轮把上一轮就位的后端写面在 admin 前端真正闭环：`channeladmin` 能力包补齐启停、渠道/模型排序、上游拉取/导入、探测端口与分类错误；admin channels / models 页按既有 registry/adapter 机制接真实适配器，启停、排序上移/下移、上游拉取弹窗、导入弹窗均可用；探测因中立执行传输未接（D2 延续），后端 503 时前端如实呈现未接通，不造假成功。未做项（protocol 目录、P2 向导/模拟/报价）保持明确未接。

本轮提交（分支 `feat/admin-channels-models`）：
- `c3d0cb22d`：后端 toggle 渠道模型管理路由（含 surface/http 窄测）。
- `685f80b41`：channeladmin 能力包写轴端口 / 分类错误 / 窄测。
- `57efac0c8`：admin 渠道/模型写动作接线（含上游导入弹窗、i18n）。
- 报告本身随本轮最后一个 docs 提交落盘。

## 2. 改动文件清单

### 后端 `backend/capability/channeladmin`
- `api/contract.go`：新增 DTO `ChannelModelRow`、`RecentCallFailure`、`ChannelHealthSnapshot`、`UpstreamModelCandidate`、`ProbeResult`；`Directory` 扩展 `ChannelModelSnapshot`、`ChannelHealth`；`Admin` 扩展 `ToggleChannelModel`、`ReorderChannels`、`ReorderChannelModels`、`FetchUpstreamModels`、`ImportUpstreamModels`、`TestChannelModel`；`Store` 扩展对应持久化方法。
- `api/deps.go`：新增中性出站端口 `UpstreamFetcher`、`UpstreamProbe`（可为 nil，fail-closed）。
- `api/errors.go`：新增 `ErrOutboundUnavailable`。
- `module.go`：实现上述读/写/端口方法；排序 id 去重归一；审计动作 `channel_model.toggle`、`channel.reorder`、`channel_model.reorder`、`channel.upstream.fetch`、`channel.upstream.import`、`channel_model.probe`。
- `store/store.go`：跨渠道模型聚合查询、读时健康聚合（无轮询，G8 遵守）、模型启停、渠道/模型排序事务（id 集合不匹配即 `ErrConflict`，不做部分重排）。
- `store/store_sqlite_test.go`：新增 SQLite 实库测试 `TestStore_SnapshotHealthToggleAndReorder`。
- `surface/http/handler.go`：新增路由（见 §3）；`ErrOutboundUnavailable` → 503。
- `surface/http/handler_test.go`：补 fakeDirectory / fakeAdmin / actorCheckingAdmin 接口桩。
- `api/contracttest/contracttest.go`：Memory 双实现新 Store 方法。
- `facade.go`：别名导出新 DTO。

### 后端 `backend/capability/logicalmodel`
- `api/contract.go`：新增 `AdminModelView` 投影 DTO；`Directory` 扩展 `AdminModels`。
- `module.go`：`AdminModels` 把活跃模型投影为窄视图（不含归档行 / 原始 revision 载荷）。
- `surface/http/handler.go`：`GET /admin/logical-models`。
- `surface/http/handler_test.go`：补 `fakeDirectory.AdminModels` 桩。

### 后端 `backend/assembly`
- `workbench.go`：`outboundClient` 构造前移到 `channelModule` 之前；注入 `channelUpstreamFetch{client: outboundClient}`；`Probe` 端口留空（fail-closed，见债务 §6）。
- `workbench_adapters.go`：新增 `channelUpstreamFetch` 适配器与 `parseUpstreamModelCandidates`（兼容上游 `{"data":[...]}` / `{"models":[...]}` 两种清单形状；SSRF/超时/body 上限仍在 `foundation/outbound`）。

### 前端 `web/src/capabilities/channeladmin`（新增）
- `contracts.ts`：`AdminChannelDTO` / `AdminChannelModelDTO` / `AdminRecentFailureDTO` / `AdminChannelHealthDTO` / `UpstreamCandidateDTO` / `ProbeResultDTO`。
- `ports.ts`：`ChannelAdminPort`（读：listChannels / listChannelModels / listChannelHealth；写：toggleChannelModel / reorderChannels / reorderChannelModels / fetchUpstreamModels / importUpstreamModels / probeChannelModel）。
- `adapter.ts`：真实 HTTP 适配器，`credentials: 'include'`，信封由 `foundation/http` 解包；失败归一为分类化 `ChannelAdminError`（invalid/unauthenticated/forbidden/not_found/conflict/unavailable/network/aborted/unknown），按后端 code 与 HTTP status 映射，不返回含糊成功。
- `index.ts`：门面导出错误类型与 DTO。
- `adapter.test.ts`：窄测覆盖读轴、toggle/reorder/fetch/import/probe 端点与 body，以及 503→unavailable、409→conflict、网络失败→network 分类。

### 前端 `web/src/capabilities/logicalmodel`（新增）
- `contracts.ts`：`AdminModelDTO`；`ports.ts`：`LogicalModelAdminPort`（listModels）；`adapter.ts`、`index.ts`、`adapter.test.ts`。该后台模型投影读面合同就位，但本轮 admin models 列表改用 channeladmin 渠道模型快照以闭环启停/探测/排序；`GET /admin/logical-models` 前端暂未 surfaced（取舍见 §7）。

### 前端装配与 admin 域
- `web/src/app/adapters/channeladmin-runtime.ts`：装配层单例（runtime 在 lazy chunk 内动态加载）；原 `logicalmodel-runtime.ts` 已删除（不再被装配链引用）。
- `web/src/app/adapters/admin-capability-ports.ts`：`listChannels` ← channelAdmin，`listModels` ← channelAdmin 渠道模型快照；行映射 `channelToRow` / `channelModelToRow`，候选与探测结果 DTO 翻译；六个写端口实现，分类错误归一为 `AdminWriteResult`，探测未接通（unavailable）返回 null、其余失败保留原因。`createAdminCapabilityPorts` 签名为 `(policySettings, assetsAdmin, affiliate, channelAdmin, fallback)`。
- `web/src/app/adapters/adapters.test.ts`：补全 channelAdmin 桩的写方法与完整渠道模型 DTO，更新 `createAdminCapabilityPorts` 调用点。
- `web/src/app/routes/route-modules.ts`：AdminPage lazy 链加载 channeladmin runtime 并传入适配器。
- `web/src/features/admin/model/ports.ts`：域类型 `UpstreamCandidateRow` / `ProbeRow` 与写端口方法。
- `web/src/features/admin/model/types.ts`：行动作意图联合；`AdminConfig.rowActions`（与工具栏 `actions` 分开声明）。
- `web/src/features/admin/model/configs/registry.ts`：`channels` 行动作 = 上移/下移/拉取上游；`models` 行动作 = 启停/探测；工具栏新建/导出保持 disabled 占位。
- `web/src/features/admin/hooks/use-admin-action.ts`：行动作分发、上游导入对话框状态（候选勾选/提交态/错误）、写成功后 `onReload` 重读列表；失败按 reason 落 Notice，不造假成功。
- `web/src/features/admin/hooks/use-admin-data.ts`：`reloadKey` 触发写后重读。
- `web/src/features/admin/ui/upstream-import-dialog.tsx`：上游候选复选导入对话框（纯展示 + 回调）。
- `web/src/features/admin/ui/config-list.tsx`：工具栏动作与行动作分别接线；启停按钮按行状态切启用/禁用；导入弹窗渲染；Notice 附分类原因。
- `web/src/features/admin/ui/admin-shell.tsx`：reloadKey 状态并下传 `onReload`。
- `web/src/features/admin/api/unavailable-ports.ts`：写轴回退 `UNAVAILABLE_WRITE`，fetch/probe 回退 null。
- `web/src/i18n/generated/registry.ts`：`i18n:gen` 重生成；新增文案 key 走 messages 两 locale，无硬编码中文。

## 3. 新增 HTTP 端点

| 方法 | 路径 | 归属 |
| --- | --- | --- |
| GET | `/admin/channel-models/snapshot` | channeladmin Directory |
| GET | `/admin/channel-health` | channeladmin Directory |
| PUT | `/admin/channels/reorder` | channeladmin Admin |
| PUT | `/admin/channel-models/reorder` | channeladmin Admin |
| POST | `/admin/channels/{id}/upstream-fetch` | channeladmin Admin（经注入 Fetch） |
| POST | `/admin/channels/{id}/upstream-import` | channeladmin Admin |
| POST | `/admin/channel-models/{id}/probe` | channeladmin Admin（Probe 未接，503） |
| POST | `/admin/channel-models/{id}/toggle` | channeladmin Admin（body `{enabled}`） |
| GET | `/admin/logical-models` | logicalmodel Directory（前端未 surfaced） |

鉴权门禁跟随现有 admin 路由写法，未新增权限分支。

## 4. 迁移 / ownership / dag 白名单

- **迁移号段 00059–00061：本轮未使用。** 无新表：健康汇总读既有 `api_call_logs`，模型投影读既有 `logical_models`，渠道/模型排序更新既有 `sort_order`。未改 `migrations/ownership.txt`。
- 未新增同域门面边，未改 `scripts/arch/dag.txt`。

## 5. 测试证据（实际执行）

后端（`backend/`）：
- `go build ./capability/channeladmin/... ./capability/logicalmodel/... ./capability/protocol/...`：通过。
- `go build ./...`：通过。
- `go run ./scripts/arch --quiet`：`arch: OK (0 findings, no baseline, no exemptions)`（observe 行均为基线既有咨询触发，非 findings）。
- `go test -race -count=1 ./capability/channeladmin/... ./capability/logicalmodel/...`：全部 `ok`。
- `go test ./capability/protocol/... ./assembly/...`：全部 `ok`（assembly 59.084s，contracttest 2.167s）。
- SQLite 实库覆盖：`channeladmin/store` `TestStore_SnapshotHealthToggleAndReorder`（渠道/模型快照、24h/7d 健康计数、最近失败、启停、排序冲突与成功）。

前端（`web/`，第二轮复跑）：
- `bun run typecheck`：零错。
- `bun test --isolate src/capabilities/channeladmin src/capabilities/logicalmodel src/app/adapters`：**23 pass / 0 fail**（86 expect 调用；channeladmin 窄测覆盖读轴、六个写轴端点/body 与错误分类）。
- `bun run lint`（guard.mjs）：`[guard] 通过（834 文件）`（仅既有 advisory 观测，无新增红线）。
- `bun run i18n:gen` → `bun run i18n:check`：`注册表一致（2266 keys × 2 locales）`。
- `bun run build`：`✓ built in 2.76s`（`tsc --noEmit && vite build` 通过；`dist/` 未提交）。

## 6. 遗留债务与未做项

| # | 项 | 证据 / 根因 | 归属 | 影响 | 临时方案 | 退出条件 |
| --- | --- | --- | --- | --- | --- | --- |
| D1 | **PostgreSQL 实库未验证** | 本机 `BASHART_TEST_PG_DSN` 未设置；未伪造 PG 通过 | channeladmin / logicalmodel store | PG 方言路径（布尔、占位重绑、日期比较）仅 SQLite 实库覆盖 | 仅写 SQLite 实库测试，登记债务 | 有 PG DSN 后跑 `go test -tags pg_live ./capability/channeladmin/store/... ./capability/logicalmodel/store/...` 并补齐 PG 差异 |
| D2 | **上游 Probe 中立执行传输未接（延续）** | 探测需复用 provider/protocol 中立执行传输，跨能力装配映射未做；assembly 中 `UpstreamProbe` 仍为 nil，`Module.probe` 为 nil | channeladmin + assembly | `TestChannelModel` 返回 `ErrOutboundUnavailable`（503）；前端探测动作已接线，捕获 unavailable 后如实呈现「未接通」，不造假成功；非 503 失败保留后端 reason | 不造假探测回执 | 接通中立执行探测适配器，补探测窄测与前端成功/失败展示 |
| D3 | **写路径 UI 部分闭环，剩余动作未接** | 第二轮已接：模型启停、渠道/模型排序（上移/下移）、上游拉取、上游导入。未接：新建渠道/模型、导出、重复检测、批量启停、健康明细下钻、行选择机制；这些在 registry 保持 `disabled: true` 占位 | features/admin | 后台列表可完成启停/排序/导入；新建导出等仍不可在 UI 变更 | 后端方法可经 API 调用；前端动作不造假提交 | 随后续轮次补行选择 / 其余动作意图与写端口接线 |
| D4 | **protocol 目录读面未做** | 报告 4.4 / 6.1 将其列为 **P3**，不在本轮 P0 范围；未在前端接线 | protocol | 协议目录后台不可见 | 无 | 后续轮次评估 protocol 读面 + 前端接线 |
| D5 | **providercatalog 向导、模型模拟、报价（P2）保持未接** | 报告 6.1 P2；本轮未造向导 / 草稿 / 模拟链路 | providercatalog / admin | 对应能力轴沿用 fallback 空态 | 不在 registry 造假动作 | P2 轮次单独评估 |
| D6 | **上游清单能力推断未做** | 不同 vendor 清单字段不一致；前端候选列表沿用上游返回的 `capability`/`protocol`，缺失时导入要求二者非空，否则后端 400 | channeladmin adapter | 部分上游模型无法直接导入 | 导入弹窗后续补能力/协议选择 | 上游清单契约稳定后补字段映射 |

## 7. 待裁决点（保守选择与理由）

- **健康汇总实现位置**：未新建 `health/` 不变量子包，聚合读落在 module + store（避免为纯读聚合引入子包契约与 DAG 边）；健康数字一律读时计算，不引入后台定时轮询（G8）。
- **Fetch 适配边界**：vendor 清单解析放在 assembly 实现边，channeladmin 合同保持 vendor-agnostic；SSRF/超时/body 上限不重复实现，沿用 `foundation/outbound`。
- **Probe 留空而非接 provider**：本轮不临时拼跨能力探测链路；按 fail-closed 留空并登记 D2，避免半成品假接线。
- **logicalmodel 投影不改目录归属**：`AdminModels` 只读活跃模型，不暴露归档行与原始 revision 载荷，模型目录归属规则不动。
- **models 列表数据源取舍（第二轮）**：admin models 页本轮改用 channeladmin 渠道模型快照（`listChannelModels`）以闭环启停/探测/排序；logicalmodel 后台模型投影读面合同与 `GET /admin/logical-models` 就位，但前端未 surfaced。这是主动取舍，不是遗漏：逻辑模型投影（价格策略/计费模式/活跃 revision）属于另一条目录视图，待后续轮次单独接展示面。
- **探测失败口径**：后端 503（出站未接通）与其余失败在前端区分呈现——未接通落「未接通」提示，其余失败附后端 reason；不把异常吞成假成功快照。

## 8. 共享文件改动清单与冲突风险

| 共享文件 | 改动 | 冲突风险 |
| --- | --- | --- |
| `backend/assembly/workbench.go` | `outboundClient` 前移；`channelModule` 注入 Fetch | 中：其他 lane 若同改 provider/identity outbound 构造 hunk，可能在该段重叠；集成者按注入参数对齐即可 |
| `backend/assembly/workbench_adapters.go` | 新增 `channelUpstreamFetch` + 解析辅助函数 | 低：纯追加 |
| `web/src/app/adapters/admin-capability-ports.ts` | listChannels/listModels 映射到 channeladmin 快照；六个写端口实现；分类错误归一 | 中：签名为 `(policySettings, assetsAdmin, affiliate, channelAdmin, fallback)`；其他 lane 调用点需同步 |
| `web/src/app/adapters/adapters.test.ts` | 补全 channelAdmin 桩写方法与完整 DTO、更新调用点 | 低 |
| `web/src/app/routes/route-modules.ts` | AdminPage 链加载 channeladmin runtime；移除 logicalmodel runtime 引用 | 低：动态 import 局部改动 |
| `web/src/features/admin/model/configs/registry.ts` | channels/models 行动作接线；工具栏占位保持 disabled | 低：两条目局部改动 |
| `web/src/features/admin/hooks/use-admin-action.ts` | 行动作分发、导入弹窗、写后重读 | 低：admin 域内部 |
| `web/src/i18n/generated/registry.ts` | gen 重生成 | 低：集成阶段会再次重生成 |

未触碰主 worktree、其他 lane worktree；未 merge / push；未提交 `web/dist/`、`.codegraph/`、`node_modules/`。
