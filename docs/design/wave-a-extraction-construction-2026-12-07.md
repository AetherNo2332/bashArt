# Wave A 施工文档：logicalmodel / transcode / billing 门面建包（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 状态：可执行施工文档（前置：Wave 0 完成基线对照）。
> 策略定位：**先抽包建包立门面**——本波完成域包/能力包创建、窄门面与类型化 DTO/Port 定义、`app` 侧对应文件收窄为薄门面或删除纯规则副本；全量消费者迁移、路由改接与行为端到端验收留待后续收口波次。
> 依据代码基线：`codex/pr3-takeover` @ `319d401dc`、`app_shrink_baseline.json`（624 文件，历史值；现为 target 0 / files []）。

## 0. Wave A 范围总览与文件纠偏

经逐文件检查 `codex/pr3-takeover` 源码，Wave A 拆分 **3 个互斥子波次（A1 / A2 / A3）**，共涉及 `internal/app` 中 **18 个文件**（排除两个名不副实或已归位的文件）：

| 子波次 | 目标包 | 独占 `app` 写域 | 明确排除的文件（及原因） |
| --- | --- | --- | --- |
| **A1** | `internal/logicalmodel`（新建顶层包） | `logical_model_billing.go` (44行)<br>`logical_model_quote.go` (277行)<br>`logical_model_source.go` (32行)<br>`logical_models.go` (827行)<br>`logical_models_catalog.go` (321行)<br>`logical_models_coverage.go` (200行) | 不碰 `model_capability*.go`（属 `generation`）；不碰 `channel_models*.go`（属 `channeladmin`） |
| **A2** | `internal/transcode`（新建顶层包） | `media_probe.go` (177行)<br>`media_dimension_repair.go` (152行)<br>`video_transcode.go` (351行) | **排除 `media_transport.go`**（其核心契约已在 `internal/generation`，剩余 `channelMediaTransport` 属设置/渠道读取）；<br>**排除 `video_processing.go`**（266行，属于处理类模型的任务输入重写与按秒计费规则，非 ffprobe/ffmpeg 媒体转码，留归 `generation`/`billing`）；<br>**排除 `video_token_billing.go` / `video_reference_billing.go`**（W10 已接入 `internal/billing`） |
| **A3** | `internal/billing`（扩展既有包，不新建顶层包） | `billing_auto_refund.go` (190行)<br>`billing_review.go` (48行)<br>`credit_cost.go` (82行)<br>`credit_policy.go` (169行)<br>`finance.go` (877行)<br>`finance_estimates.go` (148行) | **严禁碰 `consumption_report.go`**（实测为 `NotificationSettings` 邮件通知设置，依赖 `auth`/`emailtpl`，与计费无关）；<br>不碰 `payment*.go`（留 Wave C2 `internal/payment`）；不碰 `billing/video/*`（W10 已收口，只在根门面保持兼容） |

---

## 1. A1：`internal/logicalmodel` 施工设计

### 1.1 D/S/M 与落点判定
- **能力本质**：逻辑模型目录组装、可用数据源排序/映射、选项覆盖率校验、路由模拟与纯报价/价格档换算。
- **判据**：被 `handler`（公开目录与管理接口）、`task`/`creation`/`channeladmin` 多处消费（`D ≥ 2`），且核心规则为纯计算与无状态目录投影，仅存储读写依赖 `repository`；符合 **P1 基础功能模块包（`internal/logicalmodel`）**。
- **硬约束**：`internal/logicalmodel` **禁止 import `internal/app`、`internal/handler`、`internal/service`、`internal/repository`**（仓储访问通过包内窄 `Store` 接口注入）；与 `internal/generation` 之间只消费 `generation` 已导出规格，不产生循环依赖。

### 1.2 建议包结构
```text
backend/internal/logicalmodel/
├── doc.go          # 声明 Owner（逻辑模型目录/路由/报价纯规则）与 Non-goals（不碰 HTTP/事务计费扣款/直连 DB）
├── errors.go       # 类型化哨兵错误（如 ErrModelNotFound / ErrNoAvailableRoute / ErrInvalidQuoteInput）
├── types.go        # 从 logical_models.go 迁出：LogicalModelRequest, LogicalRouteRequest, PublicLogicalModel,
│                   # PublicLogicalModelPriceTier, AdminLogicalRoute, AdminLogicalModel, RouteSimulationCandidate,
│                   # RouteSimulationResult, LogicalModelQuote, ChannelModelQuoteRequest
├── source.go       # 从 logical_model_source.go 迁出：数据源规范化与优先级选择纯函数
├── coverage.go     # 从 logical_models_coverage.go 迁出：optionConstraintCovered（拆分分支降低复杂度）等纯校验
├── quote.go        # 从 logical_model_quote.go + logical_model_billing.go 迁出：渠道/参考视频/逻辑模型报价纯函数
├── catalog.go      # 从 logical_models_catalog.go 迁出：PublicLogicalModels 目录装配纯规则 + 窄 Store 端口
├── service.go      # AdminLogicalModels, SaveAdminLogicalModel, DeleteAdminLogicalModel, SimulateLogicalModelRoute
│                   # （注入 Store + Capability/Billing 窄回调 Port，拆小 logicalModelBundle）
└── logicalmodel_test.go  # 覆盖 source/coverage/quote/simulate 单测与 fail-closed 负例
```

### 1.3 门面与 `app` 收窄口径
- **门面纯洁度（P5）**：`logicalmodel` 的报价与目录接口**不接受 `taskID` / `canvasID`**，只接收模型规格、价格档与路由事实。
- **`app` 侧**：保留 `logical_models*.go` / `logical_model_*.go` 作为薄转发与类型别名（`type PublicLogicalModel = logicalmodel.PublicLogicalModel` 等），确保 `internal/service/aliases_types.go` 编译无感；**不在 `app` 新增任何 `.go` 文件**。
- **`architecture/baseline.json` 额度处理**：`logical_models.go` 有 1 条 `file_lines`（827）与 4 条函数复杂度/行数额度（含 `Service.logicalModelBundle:complexity max=67`, `lines max=179`），`logical_models_coverage.go` 有 1 条 `optionConstraintCovered:complexity max=24`。迁出实现后：
  - **推荐拆分函数降低复杂度**后再进 `logicalmodel`（不把 67 的高复杂度直接搬进新包）；
  - 若需平移 `optionConstraintCovered` 等存量函数，由调度方通过 `baseline-moves.json` 登记迁移，绝不放宽上限。

---

## 2. A2：`internal/transcode` 施工设计

### 2.1 D/S/M 与落点判定
- **能力本质**：本地/受控流媒体的容器探测（`ffprobe`）、浏览器兼容播放副本转码（`ffmpeg` H.264/AAC）、以及视频资源缺失宽高时的修复决策。
- **判据**：服务 `assets`/`resource`/`file endpoint`/`playback backfill` 多条链路（`D ≥ 2`），且是无业务语义的媒体工具能力（不记“谁在用、哪个画布/剧集在用”），应落 **`internal/transcode`** 独立基础能力包。
- **与 `assets` / `billing` 的边界**：`transcode` 不负责 OSS 上传下载策略、不负责资源数据库表事务、不负责计费。远端读取通过 `io.ReadSeekCloser` / 窄 `SourceOpener` 端口传入；资源宽高回填通过 `DimensionStore` 窄端口写入。

### 2.2 建议包结构
```text
backend/internal/transcode/
├── doc.go         # Owner：ffprobe 探测、ffmpeg 播放副本转码、尺寸探测；Non-goals：不碰 OSS 鉴权、HTTP Range 响应、DB 事务、计费
├── errors.go      # ErrPlaybackNotReady, ErrProbeUnavailable, ErrTranscodeFailed
├── types.go       # ProbeResult, Dimensions, CodecInfo, TranscodeRequest, PlaybackArtifact
├── probe.go       # 从 app/media_probe.go 迁出：ffprobe 执行、显示旋转宽高换算、超时与 maxDimension=16384 保护
├── transcode.go   # 从 app/video_transcode.go 迁出：编解码器识别、ffmpeg 参数构造、本地 playback 副本生成与路径规则
├── repair.go      # 从 app/media_dimension_repair.go 迁出：缺失尺寸扫描与基于 ProbeResult 的修复编排（经 Store Port）
└── transcode_test.go  # 覆盖 ffprobe JSON 解析、旋转宽高换算、codec 判定、ErrPlaybackNotReady 边界（不强依赖本机装有 ffmpeg）
```

### 2.3 门面与 `app` 收窄口径
- 暴露最小接口：`ProbeFile` / `ProbeStream`、`NeedsPlaybackTranscode`、`EnsurePlaybackCopy`、`RepairDimensions`。
- `app/video_transcode.go` 保留 `ErrPlaybackNotReady = transcode.ErrPlaybackNotReady`、HTTP 端点所需的 `OpenResourcePlaybackRange` 与 `BackfillPlaybackTranscodes` 薄委托；`app/media_probe.go` 与 `app/media_dimension_repair.go` 仅保留对 `transcode` 的包内转发。
- 本子波次**零新 `baseline.json` 债务**（`media_probe.go`、`media_dimension_repair.go`、`video_transcode.go` 当前均不在复杂度基线超限名单中）。

---

## 3. A3：`internal/billing` 门面扩展施工设计

### 3.1 D/S/M 与落点判定
- **现状**：W10 已建立 `internal/billing` 作为**唯一计费对外入口**（见 `internal/billing/doc.go`），目前底下只有 `internal/billing/video` 一个子域；但钱包、兑换码、积分策略、自动退款配置、Token 估算、以及订单生命周期（`MarkRunning` / `Settle` / `Refund` / `MarkUncertain`）仍散落在 `app/finance*.go`、`credit_*.go`、`billing_*.go`。
- **判据**：`billing` 对外必须维持**单一门面**（P1/量化准则 §D：`billing` 一个模块一个公共门面，内部可拆 `credit`/`ledger` 私有子包，不让业务模块分别 import 子包）。
- **门面防泄露硬约束（P5）**：
  - `app/finance_estimates.go` 中出现 `BillingFailureRequiresReview` 与 `task` 相关性。按 `refactor-playbook` `03-facade-and-guard.md` 第 17 行范式：**`billing` 只提供订单级/失败事实级的纯判定（如 `ValidateOrderForRetry(FailureFacts)`）与账本状态机规则，绝对不把 `taskID` 或任务重试编排塞进 `billing` 门面签名！**

### 3.2 建议包结构（沿用 W10 单入口模式）
```text
backend/internal/billing/
├── doc.go          # 更新声明：涵盖 credit/wallet/order/video 全计费域（单入口门面，仍不直接 import handler/app/repository）
├── facade.go       # 统一再导出 video + credit + order 的公开 DTO、纯函数与门面方法
├── credit/         # 内部子包（仅由 internal/billing 导入）
│   ├── policy.go   # 从 app/credit_policy.go + credit_cost.go 迁出：CreditPolicy, PublicCreditPolicy, 签到积分与成本纯规则
│   └── wallet.go   # 从 app/finance.go 迁出：CreditScale, WalletSummary, RedeemBatch DTO 与积分换算纯算术
├── order/          # 内部子包（仅由 internal/billing 导入）
│   ├── estimates.go # 从 app/finance_estimates.go 迁出：estimateTaskTokens/estimateProxyTokens 等估算纯函数 + 订单状态转移纯校验
│   ├── refund.go   # 从 app/billing_auto_refund.go 迁出：BillingAutoRefundSetting 与自动退款资格纯规则
│   └── lifecycle.go # 从 app/finance.go 迁出：ResolveBillingRequest/Result 订单结算/退款/uncertain 域编排（经 LedgerStore Port）
└── billing_test.go # 计费精度、舍入、fail-closed 负例（重复退款/非法状态转移/负额）单测
```

> 注：`app/billing_review.go`（48 行）只是 `AuditBillingReview()` 定时巡检日志输出，可拆出 `StaleReviewSummary` 格式化纯函数入 `billing`，循环触发器 `startBillingReviewAudit` 暂留 `app` 等后续 `cmd/server` 收口。

### 3.3 `app` 收窄与 `baseline.json` 处理
- `app/credit_policy.go`、`credit_cost.go`、`billing_auto_refund.go`、`finance_estimates.go`、`finance.go` 的规则与类型全部迁入 `billing` 门面；`app` 内保留零逻辑别名与薄转发（`s.repo` 通过 `LedgerStore` 适配器注入 `billing`）。
- `app/finance.go` 当前有两条复杂度基线：`file_lines max=877` 与 `Service.newLogicalModelBillingOrder:complexity max=21`。迁出实现后：
  - `app/finance.go` 行数应大幅下降（可同步下调 `baseline.json`）；
  - `newLogicalModelBillingOrder` 拆小后移入 `billing/order`，尽量直接消除复杂度条目而不转移额度。
- **与 A1 的交界**：`newLogicalModelBillingOrder` 同时牵涉“逻辑模型报价（A1）”与“计费订单创建（A3）”。**切分硬边界**：A1 只出纯 `Quote` 结构；A3 只接收 `Quote` / `Amount` 建单；两者**绝不在对方写域里修改文件**。

---

## 4. Wave A 统一退出检查清单（DoD）

每个子波次（A1 / A2 / A3）合入前必须满足：

- [ ] 新建/扩展包均有 `doc.go`，明确 Owner 与 Non-goals；
- [ ] 新包 **0 import** `internal/app`、`internal/handler`、`internal/service`、`internal/repository`；
- [ ] 门面签名无消费者语义（不出现 `taskID` / `canvasID` / `dramaID` 等调用方概念）；
- [ ] `internal/app` **新增 0 个生产 `.go` 文件**，对应老文件只剩薄转发/别名；
- [ ] 新顶层包（`logicalmodel`、`transcode`）已在 `package_roles.go` 登记（由调度方合并时统一写）；
- [ ] `cd backend && go build -p 1 ./...`、`go vet ./internal/<pkg>...`、`go test -count=1 ./internal/<pkg>...`、`go test -count=1 ./internal/architecture` 全部通过；
- [ ] 增量红灯为 0（对照 Wave 0 基线红灯清单）；未迁移的调用点/测试缺口以固定债务 ID 登记入台账。
