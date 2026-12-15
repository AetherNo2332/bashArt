# `runtime_availability.go`

> 域：logicalmodel · 角色：公开模型可用性统计（7 天趋势 / 24h 成功率） · 迁移判断：收敛合并 · 代码量：约 201 行

## 1. 角色（承担什么）
从 `api_call_logs` 聚合出每个“渠道 + 模型 key”的公开可用性指标：最近 10 次结果、24h 成功率、7 天（UTC 日）趋势；样本不足 10 时不给成功率；30 秒内存缓存。它是目录上的 additive 展示指标，**不参与路由选择**。

## 2. 业务逻辑（可验证的事实）
- ✅ 时间窗（`runtime_availability.go:9-37`）：`now` 为 UTC，缺失取当前；`dayStart` = 当日 UTC 00:00；`trendFrom = dayStart - 6 天`（共 7 天，含今天）；查询 `AvailabilityFilter{From: trendFrom, To: now, ChannelIDs: 已知渠道}`；无渠道/无模型 → 空结果。
- ✅ 缓存（`:54-66`）：`modelAvailabilityAt` 30 秒 TTL；命中时浅拷贝 map 返回；失效后重查。
- ✅ 统计（`:68-152`）：
  - 最近结果：**从日志倒序取每个 key 最多 10 条**，记录 `Status == succeeded`；展示时再反转为时间正序（最右最新）；`ApiCallLog.Status` 只有 succeeded 视为成功；
  - 24h：`!CreatedAt.Before(now-24h)` 的日志 → total/success/latest；成功率 = success/total；
  - 7 天：`segment = floor(CreatedAt.Sub(from) / 24h)`，仅 `0..6` 入桶；
  - `DataState`：0 样本 → `no_data`；`<10` → `insufficient`；否则 `ready`（`publicModelAvailabilityMinimumSamples=10`，`runtime.go:167`）；只有 `ready` 才设 `Rate24h`/日 `Rate`；
  - `SampleCount` 24h 总数；`DataThrough` 取最近日志时间（UTC），可由日桶最新时间补齐；`ComputedAt=now`。
- ✅ `availabilityQueryScope`（`:39-52`）：只统计当前渠道目录里真实出现的 `(channelID, modelKey)`；无 ID 渠道跳过。
- ✅ `attachPublicModelAvailability`（`:207-216`）：按 `(channelID, modelKey)` 贴到 `PublicChannelModel.Availability`。
- 失败语义：查询出错时由 `runtime_catalog.go:24-30` 只 `slog.Warn` 并继续返回目录（指标不可用不影响目录/路由）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_catalog.go:24-30`（`modelCatalog` 中调用并附加）。
- 下游：`StorePort.PublicModelAvailabilityLogs`（实现读 `api_call_logs`，`runtime_ports.go:30`）；`providercatalog.PublicModelAvailability*` 类型（`runtime.go:217-235`）；`model.ApiCallLog/ApiCallStatusSucceeded`。
- 跨域边：`api_call_logs` 由 `channeladmin/calllog` 拥有（PR13 §1.1 `CallLogger`）；绿地若保留可用性，应由 `channeladmin` 的 calllog 读模型/统计端口提供，`logicalmodel` 只消费；**W1 是否包含该指标 ❓**（PR13 §1.2 未列）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：7 天 UTC 日窗口、24h 成功率、最近 10 次时间正序、10 样本门槛、`no_data/insufficient/ready` 三态、失败是 additive 不阻塞目录。这些都是产品口径，应原样保留在归位后的读模型里。
- 反面 1：**数据所有权越界**：`logicalmodel` 直接查询 `api_call_logs`（`channeladmin` 的表），且全量扫描后进程内聚合；绿地违反 G6 表所有权与 G2 依赖方向。
- 反面 2：进程内 30 秒缓存 + 全量日志读取在多实例/高流量下重复扫表，且指标延迟不可控；绿地应放 channeladmin 的读模型（索引/预聚合），经 api 提供给 surface。
- 反面 3：时间桶按 `CreatedAt.Sub(from)/24h` 直接分段，若 `from` 非 UTC 零点或日志跨天边界会出现偏移；本实现以 UTC 零点为准，可保留但应测试 DST 无关性（UTC）。
- 反面 4：本指标曾随 `providercatalog` 提供；绿地 API 字段应与“模型是否可路由”明确区分，避免把 `insufficient` 当不可用。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不在 `capability/logicalmodel` 落库/查询**。若保留：`capability/channeladmin/calllog`（或读模型子包）提供 `Availability(ctx, channelModelKeys, now)`；`logicalmodel/surface/http` 只把返回的 `Availability` DTO 附到 `/api/models`；W1 若不做，则在文档中标记延后。
- 要保留的语义（若做）：UTC 7 天、24h、最近 10 次正序、10 样本门槛、三态、失败 additive。
- 必须改变的做法：不扫 `api_call_logs` 进 logicalmodel；内存缓存改为存储/缓存端口或至少可失效；指标 owner 归 channeladmin。
- 最小测试点：无样本/9 样本/10 样本三态；7 天边界；最近 10 条倒序；查询失败仍返回目录；`ComputedAt/DataThrough` UTC。

## 6. 证据
- `backend/internal/logicalmodel/runtime_availability.go:9-66` — 时间窗、查询范围、30s 缓存。
- `backend/internal/logicalmodel/runtime_availability.go:68-205` — 统计、7 天桶、状态与成功率。
- `backend/internal/logicalmodel/runtime.go:167` — `publicModelAvailabilityMinimumSamples = 10`。
- `backend/internal/logicalmodel/runtime_catalog.go:24-30` — additive 失败语义。
- `backend/internal/logicalmodel/runtime_ports.go:30` — `PublicModelAvailabilityLogs` 端口，实际读 `api_call_logs`。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.2 — W1 目录未列可用性统计（❓ 范围）。
