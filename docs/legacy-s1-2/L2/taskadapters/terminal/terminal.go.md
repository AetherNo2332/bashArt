# `terminal/terminal.go`

> 域：taskadapters · 角色：task 终态协调器端口适配 + 失败尝试合成审计日志 · 迁移判断：收敛合并 · 代码量：约 123 行

## 1. 角色（承担什么）

两件事：① `lifecycle` 把 replay/media/log/register-output/settle-video 五个宿主能力适配成 task runtime 的五个生命周期端口；② `attemptLogger` 在任务失败且没有可见失败调用日志时，合成一条 `ApiCallLog` 记录（path/code 依错误类型推断），失败只记 log 不影响终态（`backend/internal/taskadapters/terminal/terminal.go:1-19`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewLifecycle`：`Replay/Media/Log/RegisterOutput/SettleVideo` 任一 nil→`taskapp.ErrUnavailable`（`:43-48`）。
- ✅ lifecycle 五方法：`FinalizeTaskTextReplay` 在 `Replay()==nil`→`ErrReplayUnavailable`，否则委托；`Log`/`RegisterTaskOutputFromTask`/`SettleVideoProcessingBilling` 直接转发；`AudioOutputDurationMs` 在 `Media()==nil`→`ErrMediaUnavailable`，否则 `Media().AudioOutputDurationMs(t)`（`:50-70`）。`Replay`/`Media` 是 resolver 函数（晚绑定）。
- ✅ `NewAttemptLogger`：`Store/LogAPICall/DecryptInput/Metadata/Capability/VisibleError` 任一 nil→`ErrUnavailable`（`:90-95`）。
- ✅ `attemptLogger.Log(t, cause)`：task ID 空或 cause nil→直接返回；`HasVisibleFailedAPICallLogForTask(t.ID)` 出错→只记 `log.Printf` 并返回；已可见→返回（幂等/不重复）（`:100-112`）。
- ✅ 组装 metadata：`generation.ExecutionMetadata{UserID, TaskID, TraceID, RequestID, BillingOrderID, Capability(t.Type), Operation, Model, ProviderRequestID}`；若 `DecryptInput` 成功，用解密后的 InputJSON 重新调 `Metadata`（解密失败静默用原 metadata）（`:113-118`）。
- ✅ 时间：`now=time.Now()`；`started = t.StartedAt`（非零）否则 `now`（`:119-123`）。
- ✅ 行分类规则：默认 `path="/task/provider-preflight"`、`code="request_not_sent"`、`status=0`；若 `errors.As(cause, &provider.HTTPError)`→`path="/task/provider-request"`、`code="provider_request_unlogged"`、`status=upstream.StatusCode`；否则若 `metadata.ProviderRequestID != ""`→`path="/task/provider-state"`、`code="provider_state_unlogged"`（`:124-130`）。
- ✅ 行字段：`Source="backend-task"`、`RequestKind="create"`、`Billable=false`、`APIFormat="internal"`、`Method="INTERNAL"`、`Status=failed`、`Error=kernel.TruncateRunes(VisibleError(cause), 2000)`、`DurationMs=now-started`、`StartedAt/CreatedAt=now`（`:131`）；写失败只 `log.Printf`（`:132-134`）。
- 🛠️ 终态处理不由该文件决定：`DeliverTerminal`/日志写入失败不回滚终态（PR13 `distilled/02` §二.5）；本 logger 的吞错符合该原则，但合成审计字段是策略不是纯适配。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_terminal.go:12` 装配 `NewLifecycle`/`NewAttemptLogger`；task runtime 的 terminal coordinator 调这些端口。
- 下游：`generation.ExecutionMetadata`、`provider.HTTPError`、`model.ApiCallLog/Task`、`taskapp.ReplayService/MediaRuntime`、`taskruntime` 五个端口、`kernel.TruncateRunes`。
- 跨域边：`task terminal → replay/media/generation/provider/api_call_logs`；`api_call_logs` 由该 logger 经回调写入（所有权在 audit/call log 侧）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：失败尝试日志幂等（已存在可见失败日志则不写）、任何日志/查库失败都不改变任务终态、Error 截断 2000 runes、`provider.HTTPError` 才记上游状态码、解密失败不阻断。
- 病灶：① 五个 func resolver（`Replay/Media` 晚绑定）与 6 字段选项袋违反窄端口/无后置注入纪律；② “失败尝试”语义被硬编码成 path/code 三种特例，散落在 adapter，且 `time.Now()` 不可注入——应作为 `task`/`api_call_logs` 的明确策略（或独立 audit 投影）拥有；③ 用 `log.Printf` 规避日志端口，测试不可断言；④ `internal` 伪 HTTP 日志（Method=INTERNAL）沿用 HTTP 日志表语义，字段含义含混；⑤ `VisibleError` 由外部 func 注入——可见错误文本策略在组合根。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/task` 的 terminal 子域直接用窄端口（ReplayFinalizer/AudioDuration/OutputRegistrar/VideoSettler）；失败尝试日志归 `capability/audit` 或 task 的 call-log 端口，由 assembly 注入，不再留在 `taskadapters`。
- 保留：可见失败日志去重、失败不改变终态、错误截断、上游状态码仅来自 `provider.HTTPError`。
- 改变：删除 resolver 函数、`log.Printf`、`time.Now()`；时钟/日志器经 Deps 注入；把 path/code/status 分类做成 task 侧显式策略或表驱动纯函数并单测；不再走 `taskadapters/terminal` 包。
- 最小测试：同 task 已有失败日志→不写；查询/写入失败→终态不变；默认/HTTPError/有 ProviderRequestID 三分支的 path+code+status；错误文本 2000 runes 截断；decrypt 失败仍写；回放缺失→ErrReplayUnavailable。

## 6. 证据

- `backend/internal/taskadapters/terminal/terminal.go:24-48,50-70` — lifecycle 选项与端口方法。
- `backend/internal/taskadapters/terminal/terminal.go:72-95` — attempt logger 端口。
- `backend/internal/taskadapters/terminal/terminal.go:100-135` — 合成日志逻辑与吞错。
- `backend/cmd/server/bootstrap/task_terminal.go:12` — 装配。
