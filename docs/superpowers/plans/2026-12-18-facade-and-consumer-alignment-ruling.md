# 能力包门面与消费端对齐裁决（Batch A2 + Batch B）

日期：2026-12-18（Asia/Shanghai）。  
基线：`integration/s4-platform` `@ 3adf2e7`（实际施工将在主控完成 Batch A `S1–S10` 后基于新 HEAD 顺延）。  
来源：只读侦察会话 `deepseek:session-7f8e84cd-b942-4f68-a69c-ed4ed7ea6a73` 对 `backend/` 全部 12 个能力包及 `assembly/`、`modules/`、`cmd/server/` 的门面与对齐审计。  
状态：**已裁决待下发（待 Batch A 完成后先派发 Batch A2，再分批推进 Batch B）。**

---

## 1. 总判读与原则

1. **跨包依赖方向基本干净**（`cmd/server` 不 import `capability`，能力包之间仅走 `api/` 边），但 **“`api/` 是唯一对外门面”在 7 个能力包（`assets`/`billing`/`generation`/`identity`/`policysettings`/`provider`/`task`）+ `agentgateway` 中尚未成立**：`*Module` 存在大量未进 `api/` 接口的公开方法，3 处签名泄漏非 `api/` 子包类型，`api/deps.go` 普遍偏宽。
2. **消费端存在运行期真 Bug 与第二套规则**：`assembly/` 与 `modules/` 中出现了 offload 后读本地盘必败、轮询条件互斥死分支、透传参数丢失、假配置读了不用、第二套 SKU/计价/token 估算、多套 admin/owner 鉴权口径。
3. **推进节奏**：先立 **Batch A2（C1–C5）** 集中消灭运行期真 Bug 与静默丢错；**Batch B（F1–F12）** 按包拆小批推进（每批 1–2 个能力包），不与安全批混改。

---

## 2. Batch A2 · 消费端运行期真 Bug（紧跟 Batch A 后优先施工）

*原则：只修“静态路径已证明会失败、死分支或静默丢配置/错误”的运行期 Bug，不顺手做大规模 `api/` 搬迁。*

| 编号 | 位置 | 问题 | 裁决 | 验收点 |
|---|---|---|---|---|
| **C1** | `assembly/platform_drama_renderer.go:126`、`platform_drama_delivery.go:75,148`、`platform_drama.go:299-305` | Drama 渲染/导出直接拿 `Resource.ObjectKey` + `Local.Read` 读本地盘，不看 `StorageLocation`；`assets` offload 切 `object_storage` 并删本地文件后必败；`platform_drama.go` 还把 `link` 错误静默吞成空 `AssetID` | **统一改走 `assets` 读取/对象存储抽象**（按 `StorageLocation` 或统一读取端口读取字节流），不再直拼本地盘路径；`platform_drama.go:299-305` 显式向上返回 `link` 错误 | 补 1 条测试：`StorageLocation=object_storage`（本地无文件）时 Drama 读取仍成功；`link` 失败不静默吞错 |
| **C2** | `assembly/workbench_worker.go:251,279,283,306` | 调 `generation.StartPolling(plan.Capability, plan.Capability == "video", ...)`，而 `generation/polling` 只在 `capability != "video" && declarative` 触发非视频 2.5s 分支（两条件互斥，永远走不到）；且固定等 `r.pollInterval` 不读 `state.Interval/NextPollAt`、错误全发 `Malformed: true` | **对齐轮询语义**：按 `generation/polling` 实际契约传入真实 `declarative` 标志并尊重 `state.Interval/NextPollAt`；区分可重试/终端错误而非一律 `Malformed: true` | 补 1 条非视频声明式轮询单测，证明 `2.5s` / `state.Interval` 分支可达 |
| **C3** | `assembly/workbench_worker.go:219-245` | 只从 `options` 映射 `ratio/generateAudio/watermark + Inputs`，丢弃 `Images/Videos/Audios/Extra/Output/ProviderOptions`，导致 `provider/audio`（`Extra["voice"]`/`Output.Format`）和 Gemini `image`（`len(r.Images)>0`）生产分支不可达 | **补全冻结请求到 `GenerationRequest` 的字段透传**（`Images/Videos/Audios/Extra/Output/ProviderOptions`） | 单测验证 `audio` 与 `image` 扩展参数能透传到 `provider` |
| **C4** | `assembly/workbench_worker.go:115-121`、`workbench.go:286-294`、`agentworker_execution_control.go:73-81`、`agent_billing.go:445`、`slice1.go:839-856` | `KeyTaskMaxConcurrency` 读了不用、`pollTimeout` 不用、`slots_free` 校验后不传 `ClaimScoped`、`Reasoning` 写入存储结果但 `agentworker_modelstep_types` 无字段静默丢失、`avatarStore.Load` 把所有本地 IO 错当 `ErrNotFound` | **明确接通或删掉死配置**：`KeyTaskMaxConcurrency`、`pollTimeout`、`slots_free` 真正接入并发/超时/Claim 上限或删掉假读取；`Reasoning` 明确是否透传到 `modelstep` DTO（不静默丢）；`avatarStore.Load` 区分 `os.ErrNotExist` 与真实 IO 错误 | 无“读了不用”的假配置；`avatarStore` 区分不存在与 IO 故障 |
| **C5** | `assembly/platform.go:231-240`、`platform_delivery.go:21-87`、`platform_drama.go:324-352`、`platform_drama_renderer.go:53-66` | `delivery` 注释声称注册 `agent` sink 但生产未 `Register("agent", ...)`；`platform_delivery` 的 workbench/critique/drama sink 吞掉 `ErrDenied`/`ErrInvalid` 等错误；`platform_drama` 与 `platform_drama_renderer` 重复两套靠进程内 `outputMu` 的“find-or-create 资产版本” | 补齐或明确删除 `agent` sink 注释与死分支；`platform_delivery` 错误不再无条件吞成 `nil`（与 `task/delivery` 语义对齐）；`platform_drama` 与 `renderer` 合并为单一资产版本登记 helper | 消除 `delivery` 静默吞错与双份 `find-or-create` |

---

## 3. Batch B · 能力包门面与消费端对齐（F1–F12，分包小批推进）

### 3.1 优先收口（消除门面绕过与第二套规则）

| 编号 | 范围 | 裁决 | 唯一真源（Owner） |
|---|---|---|---|
| **F1** | `capability/task` | 将生产使用的 10 个接口外方法（`InFlight`、`ClaimScoped`、`RenewClaimed`、`DeliverPending`、`FenceClaimed`、`MarkAccepted`、`CompleteClaimed`、`FailClaimed`、`FailClaimedWithEvidence`、`TaskFactForOrder`）按职责拆入 `task/api/` 窄接口，补齐执行面 `contracttest`；修复 `task/authorization` 忽略 `consumerKind`/`workbenchKind`/`capability` 参数；核对并对齐 `Lease.Epoch/ExpiresAt` 在 `execution.Apply` 中的校验；消除 `api/deps.go` 中未导出接口被导出 `Deps` 字段引用的问题，删掉对 `task/authorization`/`task/delivery` 子包的直接 import；`facade.go` 补全别名 | `capability/task/api/` |
| **F2** | `capability/policysettings` | 把 `SeedDefaults`、`Feature`、`List`、`Limit` 正式纳入 `policysettings/api/`（同步放开 `contracttest` 对 `Store` 只有 3 方法的硬锁）；`facade.go` 补齐缺失的 4 个键常量；`assembly/workbench_adapters.go:328-349` 删除自写 `json.Unmarshal` 改调 `api.Feature`；`slice1.go:785-812,893-923` 的域名白名单匹配与 `storageValue` 解码收进 `policysettings`；`policysettings/module.go` 统一走 `foundation/audit.Sink` 不再混用 `auditapi` | `capability/policysettings/api/` |
| **F3** | `capability/assets` + `assembly/platform_critique` | 把 `AcquireAssetReference`/`ReleaseAssetReference`/`AssetVersionByResource`/`RetryDeletions`/`DrainOffloads`/`BackfillProbe` 纳入 `assets/api/` 窄接口；`DecodeReadToken` 与 `OffloadLocal` 改用 `assets/api/` DTO（消除 `access.Descriptor`、`offload.Request/Result` 泄漏）；`assets/surface/http` 删掉本地 `Maintenance`/`ReadTokens` 接口改依 `assets/api`；`facade.go` 32 个常量收归 `api/contract.go`；**撤销 `assembly/platform.go:100-107` 为 Critique 单独开的 `assetsstore.S`**，全部走 `assets` 门面（含 owner 校验） | `capability/assets/api/` |
| **F4** | `capability/billing` + `assembly` 计价/用量 | 将 `RetryPaymentNotifications`、`Patrol`、`ScanRefunds`、`ApplyRefund`、`CloseExpiredOrders`、`ReferralCommission` 纳入 `billing/api/`，用 `api/` DTO 替换 `referral.*`/`order.ReviewStats`/`refund.*` 泄漏；`facade.go` 补全 DTO 别名；**将 `assembly/workbench_preflight.go`、`task_agent_preparer.go`、`agent_billing.go` 中的 SKU 选择、mode/倍率、token 估算规则回流到 `channeladmin.MatchPriceTier` + `billing` 计价/用量规范器**（消除 `text` vs `agent.model_step` 两套口径和硬编码 `"default"` 组）；`workbench_worker` 优先按 `Result.Usage` 结算 | `capability/billing/api/` + `capability/channeladmin/api/` |
| **F5** | `capability/provider` + `protocol` + `modules/drama` | `provider/api` 彻底改为 `protocol/api` 类型别名（前提是 S4 已修透传）；将 `Adapters`、`ExecuteProtocol` 及 `provider/text` 的 `AssetAgentAdapter` facet 收进 `provider/api/`（消除 `assembly` 直引 `provider/text`）；`modules/drama/jobs.go:112-158` 的 `operationFor` 改为直接调用 `generation` 导出的派生规则，消除双份 | `capability/protocol/api/`、`capability/provider/api/`、`capability/generation/api/` |
| **F6** | `capability/identity` + `assembly` 鉴权 | 修复 `identity/facade.go` import 兄弟子包的问题（常量归 `identity/api/`）；`identity/surface/http` 与 `assembly` 改从 `identity/api` 取 `SessionCookieName/Path` 不再直引 `identity/session`；`assembly/slice1.go` 的 `LogDelivery`/`PurgeLogs` 纳入 `identity` 门面/端口；**统一 `admin_auth.go` / `workbench_adapters.go` / `platform_project.go` / `platform_drama.go` / `platform_critique.go` 的 admin 与 owner 校验，全部收归 `identity.Authorize`**；把 `module.go` 1306 行中的用例编排下沉回对应子包 | `capability/identity/api/` |
| **F7** | `capability/agentgateway` | 按 `AGENTS.md §3/§4` 补齐 `api/`、`facade.go`、`module.go`、`surface/http/`；把 `assembly/agentworker_*` 剩余平台端点、schema 校验、审批门禁与 `/context/fetch` 收进 `agentgateway`；`operations` 改为内部子包/门面不再被 `assembly` 直引 `operations/store`（与 R02b D14 合流） | `capability/agentgateway/api/` |

### 3.2 端口窄化、错误保真与僵尸清理

| 编号 | 范围 | 裁决 |
|---|---|---|
| **F8** | 宽 `Store` 端口拆分 | 按不变量轴拆分过宽 `api.Store`：`assets`（37 方法）、`logicalmodel`（26 方法）、`task`（19 方法）、`channeladmin`（18 方法）、`billing.Payments`（10 方法）、`identity` KV/Mail；同时消除 `audit.Journal` 与 `journal.Store` 重复声明。 |
| **F9** | 保留错误分类语义 | `assembly/workbench_adapters.go`、`workbench_preflight.go`、`platform_critique.go`、`platform_drama.go`、`task_agent_preparer.go` 不再把下游 `billing`/`logicalmodel`/`channeladmin`/`task` 错误一律压平为 `ErrInvalid` / `ErrBillingUnavailable`，保留原始哨兵以便 `errors.Is` 分类；`auditSink` 支持 `AppendTx` 与 `Reason/RequestID/TraceID`。 |
| **F10** | 僵尸 / 未实现接口清理 | 清理或补齐生产零调用接口：`generation` 未接线的 3 个缓存方法；`protocol` 4 个零实现接口（`AgentCapability`、`ResultAdapter`、`ResultCapability`、`MediaUploadAdapter`）及未用 `OptionCapability`/`BuildCancel`；`identity` `WorkerGrantManager`、`VerifyControlGrant`/`RevokeControlGrant`、`Register`/`PublicAuthUser`；`logicalmodel.Attempts`；`billing.Pay.CreateOrder`/`OrderManager.MarkUncertain`。按 `AGENTS.md §1` 未上线无存量，确认无需保留的直接删。 |
| **F11** | `modules/*` 服务接口对齐 | `critique` 与 `drama` 在 `api/` 补齐统一的 `Service` 接口，消除 HTTP / Agent / `assembly` 各写一套平行接口的问题；`workbench` 生产与 HTTP 改接既有的 `api.Service`；清理 `project.ReadProject`、`drama.TailFramePending` 等无用字段/方法。 |
| **F12** | 收紧 `assembly` 与边界收口 | `assembly/agentworker_execution*.go` 中重复的 `task` 租约校验收口（合并 R02b T1 D9）；明确登记 `workbench` batch 幂等账本与 `project.WriteLeaseTTL` 是否属于各自业务不变量；修复 `cmd/server/main.go` 关停未等 worker goroutine 及不可达随机 key fallback。 |

---

## 4. T3 · 明确维持现状（合法装配与边界）

以下经侦察确认**属合法职责**，不列入重构债：
1. `assembly/` 作为组合根构造各 `store` 并注入 `api.Deps`、持有具体 `*Module` 进行装配（但被消费的公开能力须有 `api/` 接口与契约测试）。
2. `auditSink.Record`、`taskBillingAdapter.Reserve`、`taskPrincipalFrom...` 等纯粹的跨包 DTO 翻译。
3. `modules/project` 的 `LinkAsset`（`Pin -> Acquire -> Insert`，失败 `Release` 回滚）与 `UnlinkAsset`（先写 `ReleaseRecord` 再确认）——属于标准的业务域顺序与补偿。
4. `cmd/server` 不直接 import `capability/`，保持现状。

---

## 5. 执行顺序

1. **Batch A**（进行中）：完成 `S1–S10` + 4 条纯性质守卫（`G6-sql-owner`、`G2-outbound`、`G2-redact`、`G8-error-hygiene`）。
2. **Batch A2**：提交本裁决文档并执行 **C1–C5**（优先消除 Drama offload 读本地盘必败、Worker 轮询死分支与参数丢失）。
3. **Batch B**：按 `F1(task) → F2(policysettings) → F3(assets) → F4(billing) → F5(provider/protocol) → F6(identity) → F7(agentgateway) → F8–F12` 分小批推进，并在最后合入 `G1-module-leak`、`G2-no-domain-in-cap`、`G9-store-clock` 三条纯性质守卫。
