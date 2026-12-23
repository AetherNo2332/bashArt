# api 契约面按能力轴拆分 · 存量分流清单（2026-12-23）

> **定位**：OD-2026-12-23-09 的**第二阶段产物**。第一阶段已落地「轴归属的唯一登记处 = 文件头自描述」（`// axis: <轴ID> | root: <锚符号>`，见根 `AGENTS.md` §10.1 第四步）；本清单是该口径在 `api/` 契约面上的**存量分流取证**——按「两阶段」口径，`api/` 目录**只校验已有声明行**；**存量**缺声明冻结不报（清单 `backend/scripts/arch/api-axis-legacy.txt`，欠账由本清单承载），**新增 api 文件缺声明报 `G5-OBS-AXIS-API-UNDECLARED`**（只 observe 不判红）。
>
> **判定单位**：api 文件级（一个文件 = 一条轴）。判据是「这条规则 / 事实归哪个实体、哪种失败语义」（`AGENTS.md` §2.1「一条能力轴」行），**不是**类型数、struct 数、接口数、方法数。
>
> **已落地范式（判据基准）**：`capability/assets` / `capability/identity` / `capability/affiliate` 三个包的 `api/` 已按轴拆完并各文件头带 `// axis:` 行；`contract.go` 退化为纯 package doc + 索引；`deps.go`（纯端口面）与 `errors.go`（纯错误分类面）标 `// axis: none`，**不按轴拆**。
>
> **取证方法**：两轮。第一轮用 PowerShell 脚本（写在临时目录，未落仓库）按类型体块引用建无向图、union-find 求连通分量，得到混轴候选文件清单——**该数字只用于决定先读哪些文件，不作为结论**。第二轮**实读**每个候选文件（抽取「声明 + 前置文档注释首行」的紧凑语义视图逐文件读），并在有分歧处回读源码原文。**结论的唯一依据是第二轮实读**。
>
> **仓库只读**：本次取证未改任何仓库文件、未提交、未跑全量测试。

---

## 零、裁定（2026-12-23 用户拍板）：存量冻结 · 不硬拆 · 增量一轴一文件

本条口径是 OD-2026-12-23-09 裁定 3 / 4（api 纳入但两阶段、只 observe 不硬判）在本清单上的**落地结论**：

1. **存量冻结**：现有 `api/` 契约文件**保持原样、不硬拆**。理由：api 包是纯声明面，把 `contract.go` 拆成 5–10 个文件**不改包边界、import 面、可见性，对运行时零影响**，收益只是 review 体验的边际改善；而成本是 17 个域、~130–140 个新文件，且非纯搬迁——drama 限额表真源就是 `modules/drama/api/contract.go` 的 const 块（下游接 `web/src/features/drama/model/generated/drama-limits.json` 生成物 + 禁手写守卫，见 `declaration-ledger.md`）；provider 17 个类型由 `capability/provider/contract_mirror_test.go` 锁结构一致；canvas `Cursor` 类型在 `contract.go`、编解码在 `dto.go` 的跨文件耦合；`contracttest/` 引用面未核；基线构建未跑。
2. **增量守一轴一文件**：**新增**的 api 文件一律一轴一文件，并在文件头带 `// axis: <轴ID> | root: <锚符号>` 声明行（与根 `AGENTS.md` §10.1 第四步的两阶段口径衔接）。存量文件缺声明**不补、不判红**；**新增 api 文件缺声明进 observe**（`G5-OBS-AXIS-API-UNDECLARED`，存量冻结清单 `backend/scripts/arch/api-axis-legacy.txt`，只报不判红）。
3. **机会式偿还**：某域下次**真要动**某个存量 `contract.go` / `dto.go` 时**顺手**按本清单的轴边界拆，**不排期、不专门动**。
4. **本清单的读法**：下面 §一 ~ §四 的「建议拆成 / 置信度 / 易先拆的 5 个」是**存量取证记录 + 机会式偿还时的参考**，**不是待办 backlog、不是排期依据**；守卫不据此判红，也不据「欠账条数」考核。
5. **不随冻结的三类（与拆不拆文件无关，另立项）**：
   - **接口级混轴**：billing `OrderManager` / `Wallet` 挂兑换码方法、workbench `Service` 同时目录读 + 提交写、project `Service` 同时本域 CRUD 与资产关联——拆文件解决不了，属 API 形状问题。
   - **跨包等价契约**：`policysettings` 与 `storagequota` 两份容量策略契约（§2.1「第二份实现」判据），须先裁真源归属（§五 第 3 条仍未裁）。
   - **错放在端口面的业务 DTO**：`modules/drama/api/deps.go` 混入的业务轴 DTO（§二「两处 `deps.go` 溢出」）——那不是「混装」而是错放，会误读依赖方向，成本低、收益明确，可单独做。

---

## 一、逐域清单

### capability/agentgateway

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（198 行） | ①线路常量轴：契约版本、6 个 header、`PlatformBasePath` / `OwnerCheckPath` ②委派凭证轴：`DelegationClaims`、`DelegationAudience` / `DelegationTokenType` / `DelegationScope`、`DefaultDelegationTTL` ③审批凭证轴：`ApprovalTarget` / `ApprovalClaims` / `ApprovalExpiry` / `ApprovalBinding`、审批受众与类型、`DefaultApprovalTTL` ④平台错误轴：`PlatformError` ⑤配置轴：`Config`、`DefaultClockSkew` | `wire.go`（①）；`delegation.go`（②）；`approval.go`（③）；`platformerror.go`（④）；`config.go`（⑤） | **中高** |

委派与审批是两条独立失败语义（受众不同、TTL 不同、过期判定不同，审批另有 `ErrApprovalExpired` 分类错误）。降一档是因为二者也可看作同一条「凭证轴」的两种载荷——但那样 `ApprovalExpiry` 的 `UnmarshalJSON`（Node 时间格式兼容）就会落在一条混两种时间语义的轴上。

### capability/announcements ★优先

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（187 行） | ①公告轴：`Announcement`、`AnnouncementFeedItem` / `AnnouncementFeed`、`AdminAnnouncementQuery` / `Page`、`Create` / `UpdateAnnouncementInput`、`AnnouncementAdmin` / `AnnouncementReader`、Level×4、Status×2 ②横幅轴：`BannerTitleRun`、`BannerAnnouncement`、`AdminBannerQuery` / `Page`、`Create` / `UpdateBannerInput`、`BannerAdmin` / `BannerReader`、Notice×4、Banner 状态×2 ③分页常量：`DefaultPageSize` / `MaxPageSize`（两轴共用） | `announcement.go`（①）；`banner.go`（②）；`pagination.go`（③） | **高** |

两条轴的失败语义、生命周期词表、CRUD 面、admin/reader 配对完全平行且互不引用；分页常量确被两边共用，故单列而非复制。**这是第一个「范式样板」候选**。

### capability/billing

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（804 行） | ①报价轴 ②订单状态机轴 ③钱包账本轴 ④兑换码轴 ⑤管理员读轴 ⑥佣金入账轴 ⑦充值入账轴 ⑧事故证据轴 ⑨运维阈值轴 | `quote.go` / `order.go` / `wallet.go` / `redeem.go` / `adminread.go` / `commission.go` / `topup.go` / `incident.go` / `thresholds.go` | **高** |

九条轴归属互斥、失败语义各异（报价错 / 状态机非法迁移 / 余额不足 / 码过期 / 佣金幂等 / 充值重复入账 / 事故证据 / 巡检时钟）。**额外发现（接口级混轴）**：`OrderManager` 把 `DisableRedeemBatch` / `DisableRedeemCode` 挂在订单状态机接口上，`Wallet` 把 `CreateRedeemBatch` 挂在钱包接口上——拆文件后仍需决定这两个方法归哪个接口。

### capability/channeladmin

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（519 行） | ①渠道目录轴 ②渠道模型轴 ③价格档位轴 ④调用日志轴 ⑤渠道健康轴 ⑥上游探测轴 ⑦导入导出轴 ⑧日志媒体轴 ⑨管理写轴 ⑩凭证读取轴 | `channel.go` / `channelmodel.go` / `pricetier.go` / `calllog.go` / `health.go` / `upstream.go` / `transfer.go` / `logmedia.go` / `admin.go` / `credentialreader.go`（`Store` / `Audit` 留 `deps.go`） | **高** |

十轴各有独立实体与失败语义（渠道禁用 ≠ 模型停用 ≠ 档位不匹配 ≠ 日志分页 ≠ 健康降级 ≠ 上游拉取失败 ≠ 传输格式非法 ≠ 媒体读取失败）。

### capability/generation

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（129 行） | ①提交冻结轴 ②能力规格轴 ③轮询轴 ④profile 缓存轴 ⑤引擎门面轴 | `submission.go` / `capabilityspec.go` / `poll.go` / `profilecache.go` / `engine.go` | **中** |

四组 DTO 无交叉引用、失败语义清晰（规格不符 / 轮询超时 / 缓存未命中）。降到「中」是因为③④⑤规模都很小（各 1–2 个类型）。

### capability/logicalmodel

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（281 行） | ①模型目录轴 ②修订轴 ③路由轴 ④分发记录轴 ⑤用户组轴 ⑥默认模型轴 ⑦能力词汇轴 ⑧审计端口轴 | `model.go` / `revision.go` / `route.go` / `dispatch.go` / `group.go` / `default.go` / `capability.go`（`Audit` 留 `deps.go`） | **高** |

`DispatchState` 属④（路由尝试的分发日志）不属③（路由定义）。

### capability/mail ★优先

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（109 行） | ①投递轴 ②投递日志轴 ③传输配置轴 | `delivery.go` / `log.go` / `config.go` | **高** |

三组零交叉引用、失败语义完全不同（发不出 / 日志读不到 / 配置非法）。**纯搬迁，无行为变更。**

### capability/payment

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（381 行） | ①支付订单轴 ②商品轴 ③回调通知轴 ④对账轴 ⑤管理员读轴 ⑥管理员导出轴 ⑦管理员写轴 ⑧运维轴 ⑨佣金轴 ⑩存储授权轴 ⑪充值入账轴 | `order.go` / `product.go` / `notification.go` / `reconciliation.go` / `adminread.go` / `adminexport.go` / `adminwrite.go` / `maintenance.go` / `commission.go` / `storagegrant.go` / `topup.go` | **高** |
| `api/channel.go`（117 行） | ①渠道配置轴 ②支付设置轴 | 渠道配置部分与 `contract.go` 的 `AdminChannelRead` / `AdminChannelWrite` 合并进 `channel.go`；`PaymentSettings` / `PaymentSettingsWrite` 单独成 `paymentsettings.go` | **高** |

**拆分前须先合并一处割裂**：渠道配置轴的 DTO 已在 `api/channel.go`，而 `AdminChannelRead` / `AdminChannelWrite` 两个接口却留在 `contract.go`——同一条轴被劈成两半。

### capability/policysettings

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（364 行） | ①设置存取轴 ②键目录轴（22 个 `Key*` 常量） ③注册准入轴 ④LinuxDO 联登轴 ⑤平台存储配置轴 ⑥站点外观轴 ⑦存储配额策略轴 ⑧任务运行时轴 ⑨画布轴 ⑩通用开关轴 | `setting.go` / `keycatalog.go` / `registration.go` / `linuxdo.go` / `platformstorage.go` / `appearance.go` / `storagequotapolicy.go` / `taskpolicy.go` / `canvaspolicy.go` / `featureflags.go` | **中高** |

**两条红线**：

1. ⑦的 `StorageQuotaPolicy` / `QuotaPlanCapacity` / `QuotaUserOverride` 与 `capability/storagequota/api/contract.go` 的 `StorageQuotaPolicy` / `PlanCapacity` / `UserCapacityOverride` 是**两份等价契约**（`AGENTS.md` §2.1「第二份实现」判据命中）。这不是拆分能解决的，须先裁真源归属。**倾向**：容量策略真源在 `storagequota`，`policysettings` 只持键名与读取端口。
2. ⑩的四个键分属三个不同拥有方（billing / mail / workbench）。拆的时候**不要**顺手让 `policysettings` 变成这些轴的事实持有者——只搬键名常量，不搬语义。

### capability/protocol

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（251 行） | ①协议词汇轴 ②媒体引用轴 ③请求轴 ④结果轴 ⑤适配器注册轴 ⑥能力规格轴 ⑦Agent 文本轴 | `vocabulary.go` / `media.go` / `request.go` / `result.go` / `adapter.go` / `capabilityspec.go` / `agent.go` | **中高** |

⑦是否独立成轴取决于「Agent 工具化文本」算不算独立能力；倾向独立（失败语义「工具不可用」与普通生成结果不同）。

### capability/provider ⚠️ 需先决策

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（204 行） | ①协议词汇**镜像**（17 个类型，与 `protocol/api` 结构相同） ②上游传输执行轴（`FetchRequest` / `FetchResponse` / `ExecuteRequest` / `ExecuteResult` / `Executor`） | ①是 `protocol/api` 的**有意镜像**（G2 禁 capability api 互 import，由 `capability/provider/contract_mirror_test.go` 的 `TestProviderContractMirrorsProtocolAPI` 锁定 17 类型结构一致）——**不是混轴欠账**；②才是真正的独立轴，建议单独成 `executor.go` | ①**低** / ②**高** |

**唯一需要仓库级决策的条目**：provider 的契约面是**镜像**而非独立分解，是否跟随 protocol 拆成 7 个镜像文件，是仓库级结构决策，不该由域负责人单方定。**建议**：只把 `Fetch*` / `Execute*` / `Executor` 拆成 `executor.go`，镜像部分整体留在 `contract.go`——最小改动且不破坏镜像测试。

### capability/storagequota ★优先

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（254 行） | ①配额读模型轴 ②额度账本轴 ③容量策略轴 ④上传预约轴 ⑤管理概览轴 ⑥默认 / 上限常量轴 | `quota.go` / `grant.go` / `policy.go` / `reservation.go` / `adminoverview.go` / `limits.go` | **高** |

六轴边界干净：四个 interface 已天然按轴分组（`QuotaReader` / `GrantReader`+`GrantAdmin` / `PolicyAdmin` / `ReservationBooker`），三组 DTO 零交叉引用。③与 `policysettings` 的第二份实现问题同上。

### capability/task

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（487 行） | ①提交轴 ②准备与报价轴 ③任务快照读轴 ④列表读轴 ⑤工作执行轴 ⑥管理员读轴 ⑦重试授权轴 | `submission.go` / `prepare.go` / `snapshot.go` / `listing.go` / `execution.go` / `adminread.go` / `retry.go` | **高** |

`api/logs.go`（任务日志读轴）与 `api/providerquery.go`（provider 事实读轴）**已是按轴形态，无需拆**——全仓 api 目录里少见的正面样本。

### modules/canvas

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（278 行） | ①操作面词汇轴 ②字段写动作轴 ③门面轴（7 个对外门面） ④命令写入轴 ⑤视图装配轴 ⑥回执与变更安装轴 ⑦冲突轴 ⑧订阅与历史轴 | `surface.go` / `fieldop.go` / `facade.go` / `command.go` / `view.go` / `receipt.go` / `conflict.go` / `subscription.go` | **中高** |
| `api/dto.go`（177 行） | ①持久化记录轴 ②提交视图轴 ③任务结果投影轴 ④业务引用编解码轴 ⑤游标编解码轴 | `record.go` / `submissionview.go` / `taskresult.go` / `businessref.go` / `cursor.go` | **高** |

③的 7 个门面是 7 条不同能力轴，但都是**同一域的对外门面契约**——已落地范式（identity 的 `authenticator.go` / `targetauthorizer.go` 一接口一文件）倾向一接口一文件，但 canvas 的门面带 `Surface` / `FieldOp` 词汇，拆太细会让 `contract.go` 索引表过长。**建议域负责人二选一**：7 门面各一文件，或按「读面 / 写面 / 生命周期 / 订阅」4 组。**这是组织粒度偏好，非性质判定。**

⑤的 `Cursor` 类型本身在 `contract.go`，⑤只放编解码函数与错误，类型留在 ⑧。

### modules/drama（最重）

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（605 行） | ①工作模式与限额轴 ②作品轴 ③章节导入轴 ④分集编排轴 ⑤内容版本轴 ⑥角色轴 ⑦造型轴 ⑧剧本段轴 ⑨分镜轴 ⑩参考绑定轴 ⑪剪辑轴 ⑫人工确认轴 ⑬生产作业轴 ⑭计费回执轴 ⑮导入导出包轴 ⑯剧集上下文读轴 ⑰删除仲裁轴 ⑱主体轴 | `workmode.go` / `work.go` / `chapter.go` / `episode.go` / `version.go` / `character.go` / `styling.go` / `script.go` / `storyboard.go` / `reference.go` / `cut.go` / `confirmation.go` / `job.go` / `billing.go` / `package.go` / `episodecontext.go` / `resourcereferencecheck.go` / `caller.go` | **中高** |

十八轴的**归属**证据充分（各类型注释明确写明归属实体、失败语义互不重叠）。**真·判断分歧点**：⑥⑦⑨（角色 / 造型 / 分镜）三条都在版本载荷体系内，可能是同一条「内容版本轴」的三个并列载荷而非三条轴——需域负责人裁定：三载荷各一文件，还是并回 `version.go` 用三个载荷文件承载一条轴。

### modules/project

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（320 行） | ①项目头轴 ②文件夹轴 ③资产关联轴 ④历史事件轴 ⑤写入门轴 ⑥占用判定轴 ⑦管理摘要轴 ⑧主体轴 ⑨服务门面轴 | `project.go` / `folder.go` / `assetlink.go` / `history.go` / `writegate.go` / `occupancy.go` / `adminsummary.go` / `principal.go` / `service.go` | **高** |

`WriteGate` 与「项目头 CRUD」是两条轴（一个管本域写入、一个管跨域内容写入准入），失败语义不同（归档 vs 写忙 / 写过期）。

### modules/workbench

| api 文件 | 当前承载的轴 | 建议拆成 | 置信度 |
|---|---|---|---|
| `api/contract.go`（169 行） | ①工具目录轴 ②批量提交轴 ③任务视图轴 ④主体轴 | `catalog.go` / `submission.go` / `taskview.go` / `principal.go` | **中高** |

`Service` 接口同时暴露目录读与提交写，属**接口级混轴**；拆文件后建议拆成 `CatalogReader` 与 `SubmissionService` 两个接口。

---

## 二、各域「本来就单轴、不需要拆」的 api 文件

- **全部域通用**：所有 `api/errors.go`（纯错误分类面）与所有 `api/deps.go`（纯端口声明面）——已落地范式标 `// axis: none`，不按轴拆。`api/contracttest/` 不在判定范围。
- **单轴**（整个 `contract.go` 只有一条轴）：`capability/audit/api/contract.go`（append-only 审计账本）、`capability/eventbus/api/contract.go`（通用事件总线）。
- **已是按轴形态**（正面样本）：`capability/task/api/logs.go`、`capability/task/api/providerquery.go`、`capability/assets/api/*`、`capability/identity/api/*`、`capability/affiliate/api/*`。

### 两处 `deps.go` 溢出（顺带清理项）

- `modules/canvas/api/deps.go` — 4 个 `var` 错误分类（`ErrNotFound` / `ErrStaleRevision` / `ErrOpIDTaken` / `ErrCapabilityUnavailable`）定义在端口面里；按 `api/errors.go` 惯例应迁到 `errors.go`（该文件已存在）。
- `modules/drama/api/deps.go` — 端口面里混入大量**业务轴 DTO**：`TaskReference` / `TaskSubmission` / `TaskHandle` / `TaskResource` / `TaskView`（task 轴）、`BillingOrder`（billing 轴）、`AssetVersion`（asset 轴）、`RenderClip` / `RenderRequest` / `RenderResult`（渲染轴）、`ExportRequest` / `ExportResult` / `ImportRequest` / `ImportExecution`（导入导出轴）。按已落地范式（`assets/api/deps.go` 只有端口、DTO 在 `quota.go`），这些 DTO 应各自归到对应轴文件，`deps.go` 退回纯端口。

---

## 三、欠账规模汇总

| 域 | 混轴候选文件 | 预计新增文件 | 备注 |
|---|---|---|---|
| capability/agentgateway | 1 | ~5 | |
| capability/announcements | 1 | ~3 | |
| capability/audit | 0 | 0 | 单轴 |
| capability/billing | 1 | ~9 | 最重的 capability |
| capability/channeladmin | 1 | ~10 | 轴数最多的 capability |
| capability/eventbus | 0 | 0 | 单轴 |
| capability/generation | 1 | ~5 | |
| capability/logicalmodel | 1 | ~8 | |
| capability/mail | 1 | ~3 | |
| capability/payment | 2 | ~12 | 需先合并 channel/contract 割裂 |
| capability/policysettings | 1 | ~10 | 含跨包重复待裁 |
| capability/protocol | 1 | ~7 | |
| capability/provider | 1 | ~1–7 | **需先定镜像口径** |
| capability/storagequota | 1 | ~6 | |
| capability/task | 1 | ~7 | |
| modules/canvas | 2 | ~13 | 含 7 门面的粒度抉择 |
| modules/drama | 1 | ~18 | 全仓最重 |
| modules/project | 1 | ~9 | |
| modules/workbench | 1 | ~4 | |
| **合计** | **17 个候选文件 / 17 个域** | **~130–140** | 另有 4 处 `deps.go` 溢出需顺带清理 |

---

## 四、最容易先拆的 5 个（给域负责人排期参考）

1. **`capability/announcements/api/contract.go`** —— 轴边界最清晰、改动面最小，两条轴的常量 / DTO / interface / admin-reader 配对完全平行且零交叉引用；拆完 `contract.go` 变成纯 doc + 索引，正好当第一个「范式样板」。
2. **`capability/mail/api/contract.go`** —— 三轴、109 行、零交叉引用，纯搬迁无行为变更。
3. **`capability/storagequota/api/contract.go`** —— 四组 interface 已天然按轴分组，边界不需要重新论证。
4. **`modules/canvas/api/dto.go`** —— 五组 DTO / 函数零交叉引用，纯形状搬迁，**不改任何接口签名**，是最安全的第一次练习。
5. **`capability/generation/api/contract.go`** —— 五轴、129 行，规模小、失败语义清楚。

**不建议先动的**：`modules/drama/api/contract.go`（18 轴、粒度有真分歧点）、`capability/policysettings/api/contract.go`（含跨包重复待裁）、`capability/provider/api/contract.go`（镜像口径待决）。

---

## 五、待裁口径（仓库级，域负责人单方不能定）

> 三条**仍待裁**（§零 的存量冻结裁定不代裁这三条；第 3 条即 §零 第 5 条的跨包等价契约）。

1. **文件命名口径**：仓库既有范式是**小写连写**（`resourcemanager.go` / `oauthstate.go` / `adminresources.go`），不是 kebab-case。本清单按既有范式给建议；若改用 kebab-case，已拆的 assets / identity / affiliate 三包（41 个文件）也要跟着改名，否则全仓两套命名并存。
2. **provider 镜像口径**：见上表 provider 条——建议只拆 `executor.go`，镜像部分整体留在 `contract.go`。
3. **容量策略真源归属**：`policysettings` 与 `storagequota` 的等价契约二选一——倾向真源在 `storagequota`。

---

## 六、本清单未覆盖的范围（如实登记）

- **接口级混轴**：billing `OrderManager` / `Wallet` 挂兑换码方法、workbench `Service` 同时管目录读与提交写、project `Service` 同时管本域 CRUD 与资产关联——这些**拆文件后仍然存在**，需要单独的接口重划任务。本清单只覆盖文件级。
- **`contracttest/` 的连带影响**：契约测试固定放 `api/contracttest/`，拆文件后契约测试的包引用与 `Run(t, New)` 导出面是否需同步调整，未验证。
- **基线构建未跑**：本次为只读取证，未运行全量构建验证当前树可编译。若域负责人排期拆分时改动跨文件符号引用（如 canvas `Cursor` 类型在 `contract.go`、编解码在 `dto.go` 这类跨文件耦合），需先跑一次基线构建。

---

## 七、关联

- **上游**：`docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-09（轴归属声明真源 —— 本清单是它的第二阶段产物）。
- **口径真源**：根 `AGENTS.md` §10.1 第四步（`// axis:` 声明行格式与两套判定单位）、§2.1 判据总则。
- **守卫侧**：后端 observe 通道对存量 api 文件只校验已有声明行、**存量缺声明不报**（冻结清单 `backend/scripts/arch/api-axis-legacy.txt`，欠账由本清单承载）；**新增 api 文件缺声明报 `G5-OBS-AXIS-API-UNDECLARED`**（只 observe 不判红）。实现见 `backend/scripts/arch/g5_axis_declaration.go`。
