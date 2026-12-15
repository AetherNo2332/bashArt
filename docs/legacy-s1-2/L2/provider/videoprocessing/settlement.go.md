# `videoprocessing/settlement.go`

> 域：provider · 角色：视频处理任务“按实测输出时长”结算（任务终态后调用） · 迁移判断：收敛合并（归 billing + task 终态） · 代码量：约 74 行

## 1. 角色（承担什么）

视频处理类任务（画质增强等）的**终态结算裁定**：先识别任务是否是视频处理任务，再按“输出资源实际时长 → 结果 `usage.outputDurationSeconds`”的顺序取实测输出时长，最后对 `Capability=="video" && BillingMode=="per_second"` 的订单调用计费端口按毫秒结算。它是计费/任务终态业务，却放在 `provider/videoprocessing`，并 import `task`（`taskmod`）、`model`、`generation`。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`taskIsVideoProcessing(task)`（`settlement.go:13-33`）：服务不可用 → false；`taskmod.CapabilityFromTaskType(task.Type) != "video"` 或 `InputJSON` 为空 → false；`s.decrypt(task.InputJSON)` 失败 → false；解析 `{metadata:{videoProcessing bool}}` 失败 → false；否则返回该 bool。**任何读取/解密/解析失败都静默返回 false**（即视为非处理任务）。
- ✅ 沿用：`VideoProcessingOutputDurationMs(task)`（`:35-56`）：不可用 → `(0,false,ErrRuntimeUnavailable)`；非视频处理任务 → `(0,false,nil)`（`handled=false`）；先取 `taskmod.OutputResource(task.ResultJSON, task.Type)` 的资源 ID（从结果 JSON 里找 `resourceId/storageKey/url/dataUrl/resultUrl/outputUrl` 中的 `resource:` 或资源文件 URL，`task/output_resource.go:33-72`），再用 `repo.ResourceForUser(task.UserID, resourceID)` 读取并仅当 `DurationMs > 0` 时返回 `(DurationMs, true, nil)`；否则回退解析 `ResultJSON.usage.outputDurationSeconds`，为数值且 >0 时返回 `int64(math.Ceil(seconds*1000))`（**向上取整到毫秒**）；两者都没有 → `(0, true, error("视频处理结果缺少有效输出时长"))`（**handled=true + error**）。
- ✅ 沿用：`SettleVideoProcessingBilling(task, providerRequestID)`（`:58-78`）：不可用 → `(false, ErrRuntimeUnavailable)`；`task.BillingOrderID == ""` → `(false,nil)`（不处理）；读取订单 `billing.BillingOrder(id)`；`err != nil` 或 `order == nil` 或 `order.Capability != "video"` 或 `order.BillingMode != "per_second"` → `(false, err)`（非视频/非按秒订单交回常规结算路径）；取实测时长：`!handled → (false,nil)`；`err != nil → (true, err)`（**不结算、上报错误**）；否则 `(true, billing.SettleBillingWithAudioDuration(task.BillingOrderID, providerRequestID, durationMs))`。
- ✅ 沿用（调用顺序）：`task/runtime/terminal.go:279-285` 在 `HandleSuccess` 的 `settleBilling` 中，若 outputs 实现 `VideoProcessingSettlement` 且任务 capability 为 `video`，先调 `SettleVideoProcessingBilling(*completedTask, "")`；返回 `handled || err != nil` 时用该结果替换常规结算（即处理类订单必须走实测时长结算，失败则错误上抛进入待核对）；`taskadapters/terminal/terminal.go:68` 暴露同名 host 方法，bootstrap `task_terminal.go:35`、`task_media_runtime.go:87` 绑定。
- ✅ 沿用（测试断言）：`runtime_test.go:90-103`：`ResultJSON.usage.outputDurationSeconds=1.0001` 且无输出资源 → 结算 **1001ms**；`ResultJSON="{}"` → `handled=true` 且 `err != nil`、**不调用结算**（`settled==0`）。
- ❓ 待确认（fail-open 风险）：`taskIsVideoProcessing` 的 4 条失败路径（解密失败、输入 JSON 坏、任务类型不含 video、字段缺失）全部返回 **false**，终态协调器随后会走常规结算路径。若一个本应“按实测输出时长按秒结算”的处理任务因输入解密/解析失败被误判为普通任务，可能按普通路径结算而绕过实测时长；绿地应把“识别失败”与“确非处理任务”区分开（识别失败→待核对/错误），不能静默降级。
- ❓ 待确认：该识别依赖**客户端输入 JSON 里 `metadata.videoProcessing` 标记**（由 `admission.go` 在服务端重打）；若存在不经 `PrepareVideoProcessing` 的创建/恢复路径（如平台提交、恢复任务），标记是否仍可信需核对。绿地把“处理类任务”做成任务持久化字段/类型，而非终态时重新解密输入再猜。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task/runtime/terminal.go:279-285`（`HandleSuccessWithSettlement` 的成功结算分支，`VideoProcessingSettlement` 端口）→ `outputs`（bootstrap 绑定 `videoprocessing.Service`）；`taskadapters/terminal/terminal.go:68` 的 host 适配。
- 下游：`task`（`CapabilityFromTaskType`、`OutputResource`）、`model.Task`/`model.Resource`/`model.BillingOrder`、`repo.ResourceForUser`（`Resources` 端口）、`billing.BillingOrder` 与 `SettleBillingWithAudioDuration`（`BillingPort`）、`generation.NumericScalar`、标准库 `encoding/json`/`math`。
- 跨域边：`task 终态 → provider/videoprocessing.SettleVideoProcessingBilling → billing(按实测毫秒结算)`；绿地里这条边应是 `task → billing/api`（按实测时长结算用例），或 billing 提供 `MeasuredDurationSettlement` 端口由 task 注入；provider 不应参与。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（归属）：结算策略（订单能力/计费模式判定、实测时长取值、调用 billing 结算）放在 `provider/videoprocessing`，并 import `task`——`02-domain-connection-map.md:34` 与 `_inventory/import-edges.tsv:81` 记录的 `provider → task` 反向依赖正来自本文件；同一包的 `admission.go` 又做提交准入，形成“provider 包同时拥有提交、结算、计费事实”的越界。
- 反例：终态时**重新解密并解析任务输入 JSON**来识别“是否处理任务”，慢且脆弱，且所有失败 fail-open 为“非处理任务”；依赖 `admission.go` 必须先行且标记必须写入成功，属于跨阶段隐含约定。
- 反例：`SettleBillingWithAudioDuration` 是音频按秒结算的命名，被复用来传视频毫秒；`BillingPort` 把“读订单”和“结算”混在一起，订单字段 `Capability`/`BillingMode` 作为字符串魔法值在 provider 里判定，billing 的所有权/规则被外部化。
- 可复用内核（**必须保留的财务不变量**）：只有 `video` 能力且 `per_second` 的订单才走实测输出时长结算；**先取输出资源实测 `DurationMs`，缺失才回退 `usage.outputDurationSeconds` 并向上取整到毫秒**；两者都缺失时 **handled=true + error，不静默按 0 或常规路径结算**（进入待核对）；无 `BillingOrderID` 不处理；非视频/非按秒订单交回常规结算；`providerRequestID` 传给结算便于对账/幂等。

## 5. 绿地重写落点（What if rewriting）

- 落点：**收敛合并**。按实测时长结算归 `capability/billing`（如 `settlement/measured` 用例，订单能力/模式判定在 billing 内），`capability/task` 终态通过 `billing/api` 窄端口调用（G3，不再 `outputs` 可选探测整个 `videoprocessing.Service`）；输出时长事实归 `capability/generation` 的结果模型（或 `assets/api` 资源时长）；`capability/provider` 不保留本文件，也不 import `task`/`model.BillingOrder`。
- 保留语义：仅 `video + per_second` 订单；时长来源优先级（输出资源 `DurationMs` > `usage.outputDurationSeconds` 向上取整毫秒）；无时长 → 显式错误、不结算；无订单号不处理；非目标订单交回常规结算；`providerRequestID` 透传；结算失败不回滚任务成功终态（`distilled/02:59`）。
- 必须改变：识别处理任务用持久化类型/字段（如任务 `Operation` 或 `WorkflowKind`），不重新解密输入；识别失败要 fail-closed 到待核对而非降级；订单规则归 billing；端口名以“实测时长/毫秒”表达，不复用音频命名；不在 provider 里 import `task`。
- 最小测试点：非 video 类型/非处理标记 → `handled=false` 且不结算；解密失败/JSON 坏 → 识别失败应进入待核对（绿地新语义，需与 task 终态联动）；输出资源有效 → 用资源 `DurationMs`；资源缺失 → usage 秒×1000 向上取整；均缺失 → `handled=true` + 错误且 billing 未调用；订单非 video/非按秒 → 不处理；订单读取失败 → 返回错误；`providerRequestID` 透传；结算端口错误向上传播。

## 6. 证据

- `backend/internal/provider/videoprocessing/settlement.go:13-33` — 处理任务识别（解密/解析失败返回 false）。
- `backend/internal/provider/videoprocessing/settlement.go:35-56` — 输出时长来源与“缺时长即错误”。
- `backend/internal/provider/videoprocessing/settlement.go:58-78` — 订单条件、handled 语义与结算调用。
- `backend/internal/task/runtime/terminal.go:57-60,279-285` — `VideoProcessingSettlement` 端口与成功结算中的调用顺序。
- `backend/internal/task/output_resource.go:10-72` — `CapabilityFromTaskType`/`OutputResource` 规则。
- `backend/internal/provider/videoprocessing/runtime_test.go:90-103` — 1001ms 与缺时长不结算断言。
- `backend/cmd/server/bootstrap/task_terminal.go:35`、`task_media_runtime.go:87` — 绑定位置。
- `backend/internal/provider/videoprocessing/admission.go:15-18,114-118` — 标记先清后由服务端写入的配对约定。
- `PR13 docs/distilled/02-task-generation-models.md:58-59` — 终态结算/uncertain 语义。
