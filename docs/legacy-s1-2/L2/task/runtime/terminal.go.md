# `runtime/terminal.go`

> 域：task · 角色：任务终态协调器（失败/取消/成功/保存失败/计费矩阵） · 迁移判断：保留并重写 · 代码量：约 322 行

## 1. 角色（承担什么）

旧 `task/runtime` 的终态协调器：task 进入终态后的统一策略（准备失败、执行失败、并发取消、结果保存失败、成功），含计费退款/待核对裁定、产物登记、文本回放归并、日志、资源租约释放。旧注释称“任务执行本身仍由 Service 编排，终态必须一致、不能散落”。

## 2. 业务逻辑（可验证的事实）

- ✅ `MarkPreparationFailure(task,stage,err,billingUncertain,refundReason)`：记失败尝试日志；status=failed、stage、Error=userFacingMessage；诊断 `preparation_failed`，outcome=`not_submitted`（uncertain 时 `unknown`/retryClass `reconcile_submission`）；`markTerminalState`；billingUncertain→MarkBillingUncertain 否则 RefundBilling（reason）；返回 join(err, billingErr)（`runtime/terminal.go:105-128`）。
- ✅ `HandleExecutionFailure(task,err,providerSucceeded,channelSlotFailedBeforeRequest)`：ctx.Canceled 且 latest cancelled → 仅 handleAlreadyCancelled（不再退款）；ctx.Canceled 且未 cancelled → 写 cancelled/worker_context 诊断，channelSlot 前置失败→退款，否则 uncertain；普通失败：status=failed，`ensureFailedAttemptLogged`，outcome=TaskSubmissionOutcome（providerSucceeded→accepted；unknown 且 rejected(err)→rejected），retryClass unknown→reconcile_submission；写诊断；markTerminal；finalizeReplay；**providerSucceeded 或 (!channelSlotFailed && BillingFailureRequiresReview)→MarkBillingUncertain，否则 RefundBilling**；日志；返回原 err join billingErr（`:132-196`）。
- ✅ `HandleCancelledResult`：已取消但上游已返回结果→丢弃结果，finalizeReplay，`MarkBillingUncertain("上游已返回结果，但任务被取消")`（`:210-219`）。
- ✅ `HandleResultPersistenceFailure`：ErrTaskStateConflict 且 latest cancelled→HandleCancelledResult（handled=true）；否则 status=failed/stage“结果保存失败”，诊断 `result_persistence_failed` outcome accepted/retryClass recover_result，markTerminal，finalizeReplay，`MarkBillingUncertain("上游已成功但任务结果未保存…")`（`:223-249`）。
- ✅ `HandleSuccess/WithSettlement`：finalizeReplay(succeeded)；重读任务；无 MediaRecovery 时 `RegisterTaskOutputFromTask`（失败只记日志+completionErr，允许幂等补登记）；结算：video capability 且输出实现 `VideoProcessingSettlement`→视频处理按秒；audio capability 且 per_second 订单→`AudioOutputDurationMs`→`SettleBillingWithAudioDuration`（缺时长报错→uncertain）；否则 `SettleBilling`；settle 覆盖（已退款后交付）；结算失败→`MarkBillingUncertain("生成成功但积分结算失败…")`（`:259-327`）。
- ✅ `markTerminalState`：`UpdateTaskTerminalDiagnostic(task, completedAt)`（CAS 语义由 repo 给）；`updated=false`→`ErrTaskStateConflict`；若 repo 实现 `LeaseReleaser`→`ReleaseCloudAgentResourceLeases(userID,"task:"+id)`（`:329-345`）。
- ✅ `finalizeReplay` 失败仅记日志（`:347-351`）；`capabilityOf`/`rejected`/`logFailedAttempt`/`userFacingMessage` 通过构造注入（`:86-102`）。
- 计费矩阵（PR13 distilled/02:58 记录，需沿用）：准备失败未触达上游→退款，否则 uncertain；执行失败若 providerSucceeded 或 BillingFailureRequiresReview（524/超时/断连）→uncertain，否则退款；排队取消→立即退款，有 ProviderRequestID 走异步取消核对，无则 uncertain；结果保存失败→uncertain；结算失败→uncertain。

## 3. 连接（谁用它 / 它用什么）

上游：`application` 的 MarkPreparationFailure/HandleExecutionFailure/HandleCancelledResult/HandleResultPersistenceFailure/HandleSuccess(WithSettlement)/HandleAlreadyCancelled（`application/core_contracts.go:144-163`）；`worker_result.go`；下游：`TerminalRepository`（Task/UpdateTaskTerminalDiagnostic）、`BillingLifecycle`、`ReplayLifecycle`、`LifecycleLogger`、`OutputLifecycle`、可选 `AudioDurationBilling/BillingOrderReader/AudioDurationOutput/VideoProcessingSettlement/LeaseReleaser`。跨域边：task execution → billing、assets/输出登记、audit/日志、cloud agent 资源租约。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：终态矩阵集中、每类失败都有 outcome/retryClass 诊断、成功结算区分视频处理与按秒音频、音频缺时长→费用核对而不是按 0、结算/登记失败不回滚已成功任务（标 uncertain 或仅记日志）、`ErrTaskStateConflict` 识别并发取消——这些是旧仓最值得保留的业务精度。问题：322 行一个协调器有 5 个职责入口（失败/取消/成功/保存/准备）并混入日志、回放、产物登记；可选能力用类型断言探测（AudioDurationBilling/VideoProcessingSettlement/LeaseReleaser…）；`time.Now()` 直接取；依赖注入 9 个函数/接口；`handleAlreadyCancelled` 与已经取消的分支两条；`RegisterTaskOutputFromTask` 失败只警告但任务已 succeeded。绿地按“纯决策函数 + 条件写 + 端口”重构，账务不变量保持。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution`：把每个终态（prepared-fail / execution-fail / cancelled / result-persist-fail / succeeded）做成纯决策单元（输入状态、是否有 provider 接收、账单事实、错误分类 → 输出 target status、billing intent、diagnostic、是否重试），单测覆盖全部矩阵分支；IO 由 `api.Store.FinishTask`（epoch+lease 条件写）+ `billing` 端口 + assets/ResultSink 完成。新仓现为 `CompleteClaimed`（succeeded+结算）与 `FailClaimed`（failed/canceled，不结算，40m 自动退款扫描）；本矩阵的“退款 vs uncertain”需在 Slice 2 显式补齐，不能因为新仓简化而丢失（❓ 见 L1 开放问题）。

## 6. 证据

`backend/internal/task/runtime/terminal.go:105-128,132-196,210-249,259-327,329-351`；`PR13 docs/distilled/02-task-generation-models.md:54-59`；调用 `application/core_contracts.go:144-163`。
