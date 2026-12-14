# Gen2 对绿地施工的影响与旧仓业务逻辑蒸馏方法论

> **核心原则（最高指导口径）**：**复用旧代码的业务逻辑，重写实现逻辑与结构。**  
> 本仓的 Route A 绿地重写，从来不是"凭空想象一套新业务"，而是把 `D:/DevProjects/pr10-agent-sdk-v2` 中已经过线上打磨的**计费精度、权限归属、配额门限、协议格式、状态机不变量与容错边界**精确蒸馏出来原样继承；与此同时，彻底废弃旧仓的 `Host` 依赖袋、`*repository.Repository` 跨域穿透、`internal/service` 别名层与单机进程内可变状态，按 Gen2 五层骨架与两级纪律重新实现。

---

## 一、如何正确解读 Gen2："否定旧结构，继承旧业务"

阅读 [docs/design/gen2/](../design/gen2/domain-package-discipline-2026-12-14.md) 原稿时，必须分清它否定的对象究竟是什么：

| 维度 | Gen2 彻底否决并重写的部分（实现逻辑） | 绿地必须继承与复现的部分（业务逻辑） |
| --- | --- | --- |
| **代码组织与依赖边** | `bootstrap.Host`、`internal/service` 别名、域根 `domain/application/adapters/utils`、`*repository.Repository` 当域间载体 | 五大核心域职责划分与各自持有的真实数据不变量 |
| **状态与并发承载** | 进程内 `sync.Mutex` 抢首管理员、内存 `ReservationState`/`capacity.cache`、`chunkUploadSessions` 内存 map、内存 `storageBreaker`、单机退避 map、`ApprovalLedger` 内存态 | 配额宽限期（7 天）、8MB 分片/90m TTL/32 会话、3 次/5m 熔断、指数退避公式、`RunLease`/`TaskGrant` 重放防线 |
| **领域行为与边界** | 已明确拍板退役域（`ecommerce*`、`shortplay`、`creationplatform` 壳）、已拍板缺陷（`FenceClaimed` 放行、`NoRoute` 放行、72B 漏校验、`"income"` 漏两类、`15m/40m` 分裂、`cloud_agent_holding` 占位） | 除已拍板变更外的所有旧仓规则：如 `TextTokens`、Seedance 视频公式、`moov` 解析、OIDC PKCE + 禁邮箱合并、先删物理再删 DB、`RouteAttempt` 防重派发、`TargetAuthorizer`/`ResultSink`、`Generation` 容差与轮询矩阵等 |

> [!IMPORTANT]
> 凡是 [domain-package-discipline-2026-12-14.md](../design/gen2/domain-package-discipline-2026-12-14.md) 或 [frontend-greenfield-construction-standard-2026-12-14.md](../design/gen2/frontend-greenfield-construction-standard-2026-12-14.md) 中出现"旧代码事实一律按旧被否决 / 与旧项目无关"，**一律仅指目录结构、依赖边、错误实现与旧基线债务**；在编写 `<sub>/internal/` 纯逻辑与契约校验前，仍必须回溯 `D:/DevProjects/pr10-agent-sdk-v2` 与 [docs/distilled/](../distilled/README.md) 核实业务规则，**严禁以"重写"为由简化或臆造业务边界**。

---

## 二、Gen2 设计定稿对 Slice 1–5 施工的具体影响

| 施工阶段 | Gen2 核心规范来源 | 对施工方案的直接改变与硬约束 |
| --- | --- | --- |
| **Slice 1（已封板）** | `domain-package-discipline` R1–R6、S1–S6、§7.1 门面边/端口边分流 | 取消 `domain/application/adapters/` 三层，改为域根平铺不变量子包（`<sub>.go` 门面 + `<sub>/internal/` 编译器隔离）；`scripts/arch/` `G1–G7` Day 0 零豁免跑绿；将 `Host` 依赖袋替换为 `assembly/slice1.go` 用例窄注入。 |
| **Slice 2（Batch 2A/2B 在途）** | `creationplatform-decommission-decision` §3–§10、`domain-package-discipline` §6.1–§6.2（端口不吞失败语义） | 彻底放弃 `/platform/v1` 路由与兼容壳；`task` 直接补齐 `TSK-01..05`（`SubmitForPrincipal` **强制先授权后路由/报价**、`ApplyRetryCap` 缺记录 fail-closed）；`generation` 补齐 `GEN-01..03`；`protocol`/`provider` 适配层**统一传输形状但严禁吞掉领域差异化失败语义**；`modules/workbench` 成为零电商、不自持 gate 的首个业务域样板。 |
| **Slice 3（Canvas 2.0）** | `canvas2/01`–`09`、`domain-package-discipline` §8 & §9.4、[canvas-construction-plan-2026-12-14.md](../design/build/canvas-construction-plan-2026-12-14.md) | ① **三面同级**：`user`/`program`/`agent` 通过同一 `Write.Apply` 落同一条 `Command=op`，不再有文档级差分与 `planner`；② **结构字段随首批入统一声明表**：`x/y/width/height/locked/scopeId` 与内容/设定字段同表登记并显式声明 `Readers`/`Writers`（`agent` 默认不可改结构字段）；③ **字段级 LWW**：同一 `(nodeId, path)` 后到覆盖前到，`BaseVersion` 降为观测值、`revision_mismatch` 仅限 `creates`/`deletes` 等结构操作（保留删改、`scopeId` 移动、`outputs` 指针 CAS）；④ **授权与读边界**：未授权或已删读统一返回 `404` + 墓碑 `entity_deleted`，并守住 `06` 七条订阅不变量；⑤ **`08` 设定规则**：切模型保留/回退入后端写核，能力不可用 `fail-closed`（`capability_unavailable`），持久化 `settings.sizeSource`；⑥ **`canvascommand` 定位变化**：不作第二旁路；域内仅留声明形状，运行时退回 `agent` 侧；⑦ **守卫复核补正**：`module.go`/`surface/*` 允许 import 同域 `facade.go` 与 `api/deps`；`store/` 以方法集结构匹配 `Store` 端口，仅限制**跨域**引用 `api/deps.go`。 |
| **Slice 4（Agent SDK 2.0 & Drama）** | `agent-sdk-v2.md`、`agent-sdk-v2-interfaces.md`、`2026-12-14-agent-session-management.md`、`domain-package-discipline` §6.4 & §9.4 | ① **Go/TS 合同唯一源**：`contracts/agentprotocol/` + `cmd/export-agent-tool-schema` CI 制品锁死；② **管理与运行时隔离**：`Sessions`/`Messages`/`Runs` 独立接口，补齐 M5/M6 断链（全作用域绑定、`engine` 统一执行、DB 级 `ApprovalLedger` 与 `ReceiptJournal`、SSE `run_snapshot` 与终态关流）；③ **承接 `canvascommand`**：`plan/execute/gate` 运行时状态、审批闸门与断线恢复全归 `agent` 侧（仅产普通 `op` 调 `canvas`）；④ **废 `cloud_agent_holding`**：改用按 LLM 步预算直接预留的标准 `task`/`billing` 状态机；⑤ **`modules/drama`**：继承四并发池与单事务 `CommitJobTask` CAS，严禁混入 `shortplay` 资产收录或音色样本。 |
| **Slice 5（前端垂直化与外围域）** | `frontend-greenfield-construction-standard-2026-12-14.md`、`canvas2/09`、`domain-package-discipline` 门面准入三选一 | ① **前端单一技术栈**：Radix + shadcn 通吃工作台与管理后台（**零 AntD**），`lucide` 单一图标，Query + Zustand + localforage 职责锁定；② **i18n 无 reload 原地重渲染**：禁止模块顶层 `translate()` 固化；③ **拒绝机械度量规则**：不设 `<=600` 行硬截断或机械拆 hook，只按能力轴/门面端口分流；P0–P5 阶段**不做浏览器 E2E/RUM**；④ **外围包准入三选一**：`inspirations`/`poselibrary`/`timeline`/`ark`/`prompts` 逐个通过「>=2 真实消费者 / 固有单点不变量 / >=2 域同构协议」并核对数据所有权后才立包，杜绝"只增不删"。 |

---

## 三、如何蒸馏原有业务逻辑（五维蒸馏 + 三分法台账）

"蒸馏成功能文档"不是把旧代码逐行抄一遍（无损备份），也不是只记理想流程；旧系统的关键约定往往藏在**边界值、状态枚举、权限校对、后台循环与失败回退**里。每个分片开工前按以下四步执行：

### Step 1：五维静态提取（只读查证 `D:/DevProjects/pr10-agent-sdk-v2`）
针对目标分片涉及的旧包，固定盘点五类事实并附 `file:line` 坐标：
1. **边界条件与纯公式**：体量上限、TTL、频控阈值、公式系数、舍入方向、容差百分比、枚举白名单。
2. **数据含义与状态机**：字段真实语义、状态合法迁移边、唯一索引键拼接规则、幂等指纹范围。
3. **权限与归属门禁**：Principal 角色与能力上限、Owner 校验顺序（例如是否必须"先授权再报价"）、脱敏规则、管理员专属路由。
4. **定时任务与后台循环**：巡检/清理周期、批大小、分布式锁或租约名称与 TTL、退避公式。
5. **失败处理与补偿边界**：物理删除失败顺序、超时后 `uncertain` vs `refund` 裁定矩阵、防二次扣费边界、幂等重放冲突错码。

### Step 2：严格三分法落账（严禁把猜测写成事实）
每条提炼结果必须落入且仅落入以下三栏之一（详见 [docs/distilled/](../distilled/README.md)）：
- **✅ 已验证的行为（默认沿用）**：源码/单测中有明确坐标与断言的规则；**重写时默认 100% 复现其行为与数值精度**。
- **❓ 待确认的假设（边界留白）**：旧代码自身冲突、原因不明、或依赖外部真实配置/数据的逻辑（如 `bind` 是否允许无密 OAuth 用户、老代理路由是否还用）；**编码前必须逐行核对旧仓或向用户求证，禁止静默脑补或 fail-open**。
- **🛠️ 明确要改变 / 退役 / 暂缓的行为**：分为三类——① **已锁定的结构重写**（清内存态、去 `Host`）；② **已拍板的规则修正/退役**（`15m/40m`、`income`、去 `shortplay`/`ecommerce`/`creationplatform`/`cloud_agent_holding`）；③ **当前 Slice 刻意延后的实现外壳**。

### Step 3：切面重构映射与实装核对账本（Slice 1 当前留痕）
把 `✅` 与 `🛠️` 映射进新仓 [00-overall-construction-map.md](00-overall-construction-map.md) 的两级结构（纯计算放 `<sub>/internal/`，有 IO 状态放 `Deps` 端口，多实例可变态落 Redis/DB），并在每个 Slice 封板时记录**已继承内核 vs 当批暂缓壳**，防止后续分片遗忘：

| Slice 1 能力包 | ✅ 已完成复现的旧仓业务内核 | 🛠️ 当前已暂缓的底层实现壳（待后续补齐/配置化） |
| --- | --- | --- |
| `capability/billing` | `big.Int` 微积分与倍率融合、Text `(runes+3)/4`、Seedance 公式+10%、订单五态矩阵与上限截断、`15m/40m` 门槛、`"income"` 7 类流水、`10m` 防重等 | `payment` 的 `yingce.payment/v1` 进程 RPC 插件（当前 `assembly/slice1.go` 注入 `noGateway{}`）与 `15s*20` 通知/关单调度循环需后续接入真实支付通道时激活 |
| `capability/assets` | `7*24h` 超容宽限、`8MB±64KB/90m/32` 分片会话、AES-256-GCM sealed URL、OSS 3 级回退、先删物理再删 DB + outbox 退避、纯 Go `moov`/`stsd` 解析、`NoRoute` 禁豁免 | `probe` 远程 `8MB` HTTP head 拉取与视频/缩略图外部转码驱动留接口壳；`localfs.FreeBytes` 暂用环境变量配额替代宿主机 `statfs`；部分后台回填由分布式租约协调器待接 |
| `capability/identity` | `72B` UTF-8 密码上限（含注册/重置补洞）、防枚举假 ticket、PKCE S256 + 禁按邮箱合并、首管理员前拒外链、改密清全部 Session、`PublicAuthUser` 真实 provider、RunLease/TaskGrant HMAC 轮换 | 实际邮件/SMS 第三方供应商通道适配器由 `assembly` 外部注入；`cmd/server` 注册进 W1 HTTP 总路由留在 Slice 2 Batch 2B |
| `migrations` | 全部 5 域独立表与无跨域外键约束已按 `G6` 落地 | `migrations/migrations.go` 的 PG `$1/$2/$3` 占位符适配与 `cmd/server` 启动期 `Apply` 接入已锁定在 **Slice 2 Batch 2B** 完成 |
