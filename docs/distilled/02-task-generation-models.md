# 支柱 2 业务逻辑蒸馏：任务控制面、生成引擎与模型渠道

> **旧仓坐标基线**：`D:/DevProjects/pr10-agent-sdk-v2`（HEAD `1b8377ae5`，只读查证）。  
> **新仓落点**：`capability/{channeladmin,logicalmodel,protocol,provider,generation,task,taskadapters}` + `foundation/outbound` + `foundation/sseframe`（对应 Slice 2 Batch 2A / 2B）。

---

## 一、旧仓覆盖包参考

`task`（91 文件 / 12,429 LOC）、`taskadapters`（34 / 3,002 LOC）、`generation`（49 / 9,377 LOC）、`logicalmodel`（39 / 8,211 LOC）、`provider`（76 / 10,080 LOC）、`channeladmin`（40 / 6,178 LOC）、`protocol`（27 / 6,747 LOC）、`access`（9 / 1,020 LOC）、`outbound`（4 / 654 LOC）。

---

## 二、✅ 已验证的行为（默认沿用）

### 1. 边界条件
- **限流与请求体**：
  - `POST /api/tasks`（`handler/routes.go:26,29`）：`"tasks:"+user.ID` 按 `TaskCreatePerMinute`/min，请求体上限 `16MB`。
  - `POST /api/ai/models`（`handler/channel_models.go:31`）：硬编码 `30 req/min`。
  - （注：`/api/platform/v1/generations` 已随 `creationplatform` 退役；`/api/ai/custom` W1 暂缓且不入 `task`，其独立代理限额见旧仓 `handler/custom_proxy.go:20-176` 备查）。
- **在途与存储配额**（`task/creation.go:159-174`、`task/quota.go:17-59`、`storage_admission.go:46-76`）：
  - `ActiveTaskCountForUser` 计入 `status IN ('queued','running','submission_uncertain') AND operation NOT IN AgentInternalTaskOperations`；`admitQueue` 拒绝超限或携带内联 `data:image/`/`video/`/`audio/`。
  - 校验 `StructuredDataMB`、`AssetCount`、`CanvasCount`、`TaskCount`、`TaskDataGB`、`APICallLogCount`、`StoredFileGB`（`stored + pending >= limit`）及 UTC 日上传余量。
- **并发、租约与超时**：
  - Worker：本地信号量受 `ConcurrencyLimit` 限制，分布式槽 `"workers"` 租约 `1m`（`task/application/worker.go:13-44`）；领取租约 `45s`、每 `15s` 续约 `45s`；Sink 投递超时 `30s`（`worker_delivery.go:180`）。
  - 控制面租约默认 `2m`（`task/controlplane.go:101-104`）；Worker 签名授权 `CANVAS_TASK_WORKER_GRANT_TTL` 默认 `10m`；消费者 `TargetAuthorizer` 授权默认 `24h`；`TasksForControlOwner` 分页上限 `100`（默认 `50`），`TasksForControlOwnerIDs` 批上限 `500`。
  - 执行超时（`task/worker_policy.go:13-32`）：视频 `max(VideoTimeoutMinutes, 5m)`、`TaskTypeTimelineTranscription` `20m`、`TaskTypeTimelineRender` `60m`。
  - 轮询与重试：`polling.Run`（`generation/polling/poll.go:17-20`）默认间隔 `30s`、超时 `1h`、`MaxNotFoundMisses=3`、`MaxMalformedResponses=3`、`MaxDownloadTries=3`；非视频声明式 `2500ms` / `MaxNotFoundMisses=1`；分离轮询最老 `48h`（按排队长度 `15s..2m` 退避）；`NewAPIChannel2TaskSyncMaxAge = 5m`；`LateResultGrace = 2m` / `24` 次；幂等创建最多 `3` 次；媒体恢复 `[15s, 1m, 3m, 10m]`（最多 `4` 次、`20m` 窗口、`32` 条、URL `<= 16,384B`）；供应商取消核对最多 `41` 次；出站 HTTP 超时 `5m`、响应上限 `64MB`。
- **SSE 游标与重放**（`handler/routes.go:98-133,225-278`、`eventbus/frame/cursor.go:47-71`、`provider/text/replay.go:18-20,97`）：
  - `ReadMaxNumericCursor` 取 `?after=` 与 `Last-Event-ID` 较大值；`streamTaskTextEvents` 每 `750ms` 轮询、`15s` 心跳；单条 delta 上限 `64KB`，`LoadReplay` 上限 `1000` 条，成功保留 `24h`、失败/取消保留 `7d`；`relaySSE` 仅在 `\r`/`\n` 帧边界写 `15s` 心跳。
- **SSRF 防护**（`outbound/outbound.go:37-176,405-511`）：
  - `ValidateOutboundURL` 仅许 `http/https`、禁用户信息与 `localhost`/私网 IP（除非精确配置放行白名单），Dial 时二次解析 IP 防 DNS Rebinding；自定义中转 URL 额外封锁 CGNAT/保留网段且禁重定向。
- **模型规格与分组**（`generation/capability_*.go`、`access/modelaccess/groups_validation.go`）：
  - 图像分辨率与像素漂移容差 `<= 2.5%`；分组倍率 `(0, maxUserGroupRatioBPS]`、综合倍率 `[1, 1<<40]`；`"default"` 分组不可删除；`Revision` 发布不可变，旧任务锁定创建期 `RevisionID`。

### 2. 数据含义
- **任务状态**：`queued | running | succeeded | failed | cancelled | submission_uncertain`（及不进 worker 领取的 `TaskStatusTextReplay`）。
- **控制面唯一幂等键 `task_idempotency`**：
  - `KeyHash = sha256(ownerKind\0ownerID\0consumer\0targetKind\0targetID\0subject\0clientID\0operationID)` + 请求 `Fingerprint`，同键异指纹拒收 `ErrTaskControlFingerprintMismatch`（`task/controlplane.go:465-486`）。
  - 输入解析 `task/idempotency.go`：优先级 `explicit -> clientOperationID -> metadata.clientOperationId`（上限 `160` runes）。
- **尝试与租约围栏**：
  - `RouteAttempt`（`logicalmodel/runtime_attempts.go:19-99`）：`RouteRun` 仅手动重试递增，租约恢复不递增；`DispatchState` (`not_sent -> submission_unknown -> accepted | rejected_no_job`) 防过期 worker 重复派发；`Attempts > 1 && ProviderRequestID == ""` 返回 `RouteDispatchUncertain`。
  - 控制面领取核对完整 `task_control_bindings` 存在性与过期时间。

### 3. 权限与归属
- **`TargetAuthorizer` & `ResultSink`**：均默认 fail-closed；`ResultSink.Deliver` 在写回前复验租约、信封、`TaskControlBinding` 与实存归属（`task/worker_delivery.go:100-189`）。
- **代理与日志脱敏**：`NormalizeOutboundHeaders` 剥离 `authorization`、`cookie`、`x-goog-api-key`、`x-canvas-*`、`x-forwarded-*` 等敏感头（上限 `32` 头 / `16KB`）；外发与 `api_call_logs` 严禁带入密钥/query token。

### 4. 定时任务与后台循环
- `workerRuntime`：`2s` ticker + `WakeChannel` 领取，执行期间每 `15s` 续约。
- `provider_cancellation`：`5s` ticker 核对已取消待上游确认任务（`1m` 租约，最多 `41` 次）。
- `ReplayService`：`1h` ticker 清理过期文本增量。

### 5. 失败处理
- **事务原子提交**：授权、限额、计费预留、`tasks`、`task_control_bindings`、`task_idempotency` 同一事务落库，失败全量回滚。
- **租约丢失**：续约失败触发 `leaseLost` 并优先于 `DeadlineExceeded` 退出。
- **断点恢复不重发**：`ProviderRequestID != ""` 时跳过创建直接进轮询；人工恢复占用 `10m` `manual-recovery:` 租约查询一次并可按管理员选择恢复结算。
- **计费终态裁定矩阵**：准备失败若未触达上游则退款，否则置 `uncertain`；执行失败若 `providerSucceeded` 或 `BillingFailureRequiresReview`（含 `524`/超时/断连等非终态错误）置 `uncertain`，否则退款；排队取消立即退款，有 `ProviderRequestID` 走异步取消核对，无则置 `uncertain`；**已退款任务的媒体恢复禁止自动二次扣费**，必须由管理员显式选 `charge` 或 `waive`（`media_recovery.go:438-469`）。
- **投递与日志失败不回滚终态**：`DeliverTerminal`、文本 delta 追加与结算后通知错误只记录日志或标 `BillingStatusUncertain`，不回滚已提交的任务终态。

---

## 三、❓ 待确认的假设
1. **遗留文本/代理路由存活量**：旧仓 `handler/security.go` 与 `provider/proxy.go` 另有硬编码代理白名单，后续若开放 `/api/ai/custom` 或迁移老通道数据时，需结合实际 `channel_models` 配置确认保留范围。
2. **魔法常量配置化粒度**：如 `2m` 控制租约、`45s/15s` worker 租约、`48h` 分离轮询、`750ms` SSE 轮询等在绿地落地后哪些需要进入 `policysettings` 动态配置。

---

## 四、🛠️ 明确改变与绿地重写结果（Slice 2 执行基线）

1. **彻底拆掉 `creationplatform` 并补齐 `TSK-01..05` / `GEN-01..03`**：
   - 废除 `PlatformSubmission` 双表双真相与 `CreationGeneration.SubmitResolved` 反向回调；统一由 `task` 提供 `SubmitForPrincipal`（**强制先 `TargetAuthorizer` 授权再解析路由/报价**）、`TypeForCapability`、统一 `Snapshot`（含账务与资源）、`QuoteTask`；
   - `generation` 落地参考角色感知 `DeriveVideoOperation`（严格区分 `first_frame`/`last_frame`/`reference`）、`ParseTaskReferences` 与 `ReferenceGroupKey`；未知模型/缺失 capability profile **严禁 fail-open 兜底**。
2. **硬修两处安全漏洞**：
   - `FenceClaimed` 校验失败必须释放租约并**直接中止返回错误**，彻底消灭 `fenced=false` 继续执行漏洞；
   - `ApplyRetryCap` 读不到记录、`MaxChargeSet == false` 或无有效账单时必须 **fail-closed**，彻底消灭 `return nil` 无限重试漏洞。
3. **废除遗留模式**：
   - 删除 `Legacy` 无绑定领取模式与 `provider/text/task.go` 硬编码回退链（统一走 `protocol.Registry` 单轴装配）；
   - 端口/adapter 统一传输形状但**严禁吞掉领域差异化失败语义**（Gen2 端口原则）；
   - W1 仅落 `logical_model + system_channel`，`/api/ai/custom` 与 `ModelProbe` 延后且不收敛进 `task`。
