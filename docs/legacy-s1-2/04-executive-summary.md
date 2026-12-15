# 04 · 一页摘要：S1–S2 旧包业务底账与落地结论

> 只读旧仓 → 业务事实 → 绿地落点。完整证据在 L1/L2；本页供 5 分钟建立全局。最后更新：2026-12-15。

## 数字

- 范围：pr10 `codex/agent-sdk-v2@1b8377ae5` 的 10 个旧包/目录（含 `access/modelaccess`），**414 个非测试 Go 文件 / 58,815 非空行**。
- 交付：**9 篇 L1**（channeladmin、logicalmodel〔涵盖 modelaccess〕、protocol、provider、generation、task、taskadapters、workbench、creationplatform）+ **414 篇 L2**（一旧文件一篇，6 节：角色 / 业务逻辑 / 连接 / 反思 / 绿地重写落点 / 证据）+ 每域 `_inventory/<domain>-files.tsv` + 总连接图（02）+ 落地手册（03）。
- 另：channeladmin 附旧门面 `platform.ChannelConcurrencyLimit` 的专门 L2（不占 414 数）。
- 甲：所有 L2 存在、非空、6 节齐全，TSV 行集合与 `_inventory/source-files.tsv` 一致；校验脚本 `_inventory/verify-docs.ps1`。**本轮只写文档，未改任何源码、快照、圣经或绿仓代码。**

## 五个必须先记住的结论

1. **业务逻辑默认沿用，旧实现不沿用**（PR13 圣经）。L1/L2 每条的 ✅/🛠️/❓ 要按三分法读。旧包的根病是：`runtime_*` 桥层/导出、`Host` 与回调袋、跨域 repository/model 直穿、进程内锁/缓存当真相、同一规则多份实现、fail-open。绿地的答案是**把规则放回拥有的域，跨域只经 `api`，在 `<sub>/internal` 做纯规则，IO 经端口，多实例用 DB/Redis**（ARCHITECTURE G1–G7）。
2. **task 是核心，也是旧病最重的域**：pr10 的 `task` 同时有新的控制面（`controlplane.go`/`worker_delivery.go` 等）与旧 `application/` 双轨、canvasbinding 10 文件。91 个文件 ≠ 91 个业务。绿地只留：`SubmitForPrincipal`（**先授权 → 再路由/报价 → 脱敏 → 单事务 Reserve+task+binding+idempotency+Wake**）、Snapshot、QuoteTask、TypeForCapability；`FenceClaimed` 失败必须释放租约并中止；`ApplyRetryCap` 缺记录/无上限/无账单 fail-closed；已退款任务的媒体恢复禁自动二次扣费（见 [L1/task.md](./L1/task.md)）。
3. **channeladmin / logicalmodel 的“不变真相”**：Revision 发布后不可变、旧任务锁 RevisionID；渠道模型默认禁用+未定价；价格档 `(channel_model_id,selector_key)` 唯一；`SelectorKey` 规范化；分组倍率 `(0,maxBPS]`、综合倍率 `[1,1<<40]`、default 组不可删；`RouteAttempt` 是 `not_sent→submission_unknown→accepted|rejected_no_job`，`Attempts>1 && ProviderRequestID==""` 显式不确定、不得重发；`RouteRun` 只有用户重试才递增。凭据只进不出：展示从不回显，导出无 key；删除先清密文再软删。旧 `channeladmin` 有 17/40 个 `runtime_*`（≈41%）的桥层与 `platform.Host`/进程内失效——绿地直接删这些形状（见 [L1/channeladmin.md](./L1/channeladmin.md)、[L1/logicalmodel.md](./L1/logicalmodel.md)）。
4. **generation / protocol / provider 的分界**：`protocol` 是纯翻译契约（27 文件只 import 标准库是旧仓“恰好做对”的一处）；`provider` 负责出站适配与传输（四轴 text/image/video/audio + transport，经中性 Fetch，64MB/5m/64KB 等限额保留）；`generation` 负责能力规格、2.5% 匹配容差/缺 profile **fail-closed**、GEN-01..03 角色感知推导（首帧/尾帧/参考）、冻结提交、polling 状态机（30s/1h、NotFound/Malformed/Download 各 3 次等）与终态/取消。**旧 provider 反向 import generation 达 59 条、旧 text/task.go 有 Responses→Chat 硬编码回退链且仅 404/405/501 触发——绿地都废止**。`provider/videoprocessing` 的准入/结算、`protocol` 的支付/插件/结果投影等要拆回 generation/billing/assembly 或退役（见三篇 L1）。
5. **要拆掉的东西不能再造**：`creationplatform` 是旧系统的中央壳（41 文件；39 个 importer）：`PlatformSubmission` 双表双真相、`CreationGeneration.SubmitResolved` 反向回调、`/platform/v1`、`/api/creation-runs`、`CreationRun`、`cloud_agent_holding` 全是 🛠️。`ecommerce*`、`shortplay` 整体退役，不迁任何字段/门槛/适配器。`taskadapters` 只保留 TargetAuthorizer/ResultSink 适配器（不立 api、不带业务规则）；`modules/workbench` 是首个垂直域样板（批次规则、同批同序幂等、目录/视图；不自持 gate，只消费 audit/assets/policysettings 端口）（见 [L1/creationplatform.md](./L1/creationplatform.md)、[L1/taskadapters.md](./L1/taskadapters.md)、[L1/workbench.md](./L1/workbench.md)）。

## 旧代码最常出现的 8 种“反面教材”

| 反例 | 旧例（见对应 L1 第 6 节） | 绿地写法 |
|---|---|---|
| 多套真相 / 双轨实现 | `task` 顶层控制面 + `application/`；`PlatformSubmission` + `task_idempotency`；两份 ExecutionTimeout/配额 | 唯一状态机、唯一幂等账本、一个 owning 包；旧层不迁 |
| 绕环 / 反向依赖 | task↔creationplatform、logicalmodel↔task、provider↔task；provider→generation 59 条 | 跨域只经 `api`；稳定依赖朝叶子；环=落点错 |
| 桥/导出层膨胀 | `channeladmin/runtime_*` 17 文件；`logicalmodel/runtime_exports*`；provider `text/*` 的重复发射面 | 不建 runtime/bridge；合并职责回 owning 域；只留契约 |
| 依赖袋 & 构造后注入 | `Host`、`SystemServiceDeps`/`CreationEffects` 27 个 callbacks；New 后写 deps | `api.Deps` 窄接口、assembly 构造时注入；G4 |
| fail-open / 吞错 | `FenceClaimed fenced=false` 继续执行；`ApplyRetryCap return nil`；缺 capability profile `return nil`；health/groups 读失败放行 | 缺上下文/上限/账单/未知模型 → 显式错；不确定态必须显式 |
| 进程内状态 / 并发假象 | `activeCancels` map、内存 reservation、`sync.Mutex` 首管理员、geminicache 锁不续期、staged image 本地路径 | DB 唯一约束/CAS/租约；Redis 协调；多实例测试 |
| 规则重复 / 字符串魔法 | 三份倍率、两套 2.5% 容差、keyhash 变体、`OutputMediaType` 子串判型、phase 中文白名单 | 一个纯函数/枚举来源；强制 typed capability；测试锁定 |
| 范围膨胀 | channeladmin 顺带 accounts/audit/health/ModelProbe；provider 做结算/审核/缓存管理 HTTP；workbench 持 gate | 不属本域的不迁；W1 未列的先延后（不静默建） |

## 现在还不能拍板的事（❓ 的一部分——编码前须问/核对）

这些散在各 L1 §8 与 L2 ❓；汇总只是提示，不是新裁决：

1. **幂等键作用域**：pr10 控制面是 8 段 `sha256(ownerKind\0ownerID\0consumer\0targetKind\0targetID\0subject\0clientID\0operationID)`，绿地 `task/intake` 当前只见 `Hash(userID,key)`；跨 consumer/target 复用 key 会互相回放吗？以哪套为准（PR13 spec §2.1 写 `task_idempotency` 的 key_hash，但未明说是否 8 段）→ 见 task L1 §8。
2. **2.5% 的定义**：旧 generation 是 `|W*h−H*w|*1000 > h*w*25`（宽高比叉积）和 3840/3:1/像素区间；PR13 只写 ≤2.5%；新仓是宽/高/面积三向相对差。以哪个数学定义为准 → generation L1 §8。
3. **终态矩阵是否被简化**：新仓 `FailClaimed` 注释“留给 40 分钟自动退款扫描”；旧 `TerminalCoordinator` 的“未触达→立即退 / 触达或不确定→uncertain / 保存失败→uncertain / providerSucceeded→uncertain / 结算失败→uncertain”是否必须由自动扫描等价覆盖？不得用“简化”抹掉 refund→uncertain 分界 → task L1 §8、对照 PR13 `docs/distilled/02-task-generation-models.md`。
4. **W1 范围**：`/api/ai/custom`、`ModelProbe` 已锁定延后；`gemini generate-content` 缓存、`videoprocessing`、bailian 22 个静态模型、图片参数/工作台等是否在 W1？旧代码有 ≠ W1 要做 → provider L1 §8、channeladmin L1 §8。
5. **旧业务缺口而非重写选择**：channeladmin 旧多处管理写无审计（圣经要求全审）→ 必须补；旧价档字段清单有 `cost_*` 而 PR13 spec 无 cost 列；`ReferenceVideoBilling` bool→string。是否收齐由绿地 spec 拍板 → channeladmin L1 §8。
6. **RouteAttempt / 定价归属**：旧 logicalmodel 里建单/改任务/读 api_call_logs 的 runtime 文件不该搬；PR13 说报价归 billing；旧还有“渠道价+分组倍率”双乘疑点、`RouteDispatchUncertain` 判定在 task 实际实现需统一纯函数 → logicalmodel L1 §8。
7. **workbench/canvas 回写**：project_views 是否归 workbench/资产；taskcenter 读模型放 task 还是独立 read model；ecommerce 分类与 seed 如何重定（不重建 ecommerce）→ workbench/taskadapters L1 §8。

## 怎么用（三步）

1. **5 分钟**：本页 + [02 域包连接总图](./02-domain-connection-map.md) + 你关心的那域 L1 §0（结论卡）。
2. **开始核对/施工前**：读该域 L1 §2（不变量）§6（病灶）§7（绿地落点）再读 [03 落地手册](./03-landing-playbook.md) 六步；把行为写成带证据坐标、`✅/🛠️/❓`、绿地落点、验证方法的台账。⚠ 其 §3 的施工顺序只是建议，先按圣经与当前施工单确认。
3. **查某条具体规则**：打开对应 L2（文件名=旧包内相对路径+.go.md）看“业务逻辑/反思/绿地重写落点/证据”，用证据坐标回只读快照复核。不要在没核坐标的情况下凭印象写代码。

> 记住三条硬规矩：**① 圣经（PR13 docs/greenfield）已改判/退役的不得恢复；② pr10 与 legacy-main 不可互证（它少 909 提交，没 channeladmin/logicalmodel/taskadapters）；③ 旧代码是行为底账，不是新架构蓝图。**
