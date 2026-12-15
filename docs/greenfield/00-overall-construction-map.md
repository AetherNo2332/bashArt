# bashArt 绿地重写整体施工 Map（Greenfield Master Map）

> **性质**：主控架构裁定与全局分片施工总图。只定义新仓架构、模块归属、分片边界与验收门禁，**不包含代码施工本身**。  
> **新仓坐标**：`F:\bashart`（当前文档位于 `F:\bashart\docs\greenfield\`）。  
> **只读参考基线**：`D:/DevProjects/pr10-agent-sdk-v2`（`codex/agent-sdk-v2` HEAD `1b8377ae5` + 远端 `gen2` 定稿已归档于本地 [docs/design/gen2/](../design/gen2/domain-package-discipline-2026-12-14.md)）。**严禁修改该旧仓库。**

> **2026-12-15 前端标准改判已回退**：「移植优先」改判作废（存档：[04-frontend-port-first-amendment-2026-12-15.md](./04-frontend-port-first-amendment-2026-12-15.md)），前端施工标准恢复以 2026-12-14 版《全新项目前端施工单（greenfield）》为准（[frontend-greenfield-construction-standard-2026-12-14.md](../../.ref-snapshot/pr13-docs/docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md)，远端 `main` 同文）。本图关于后端的锁定裁决不变；前端恢复按“全新从零重写、legacy 只读侦察”口径执行。
> **2026-12-15 后端可移植包裁决（口径 B）**：`D:\DevProjects\pr10-agent-sdk-v2`（`codex/agent-sdk-v2` @ `1b8377ae5`）扫描的第一档——`agent/` TS Pi Worker、`eventbus`、小辅助域、部署脚本模板——允许**文件级字面移植**进新仓后按 Gen2 圣经套壳改造；第二档纯算法核直接搬入、边界按圣经重写；**第三档禁止清单不变**（四大泥球 + `bootstrap.Host`、退役域、旧画布），**前端行不在 B 内**（仍按 2026-12-14 版前端标准只读侦察 + 重写）。全文、校准与复核记录：[2026-12-15-legacy-portable-scan-pr10.md](../superpowers/plans/2026-12-15-legacy-portable-scan-pr10.md)。
> **2026-12-15 守卫分层已采纳（PR15 / AGENTS.md §2.1）**：`capability/*` 继续全部硬性约束（导出预算、`New(Deps)`、门面零兄弟 import、`api/deps.go` 端口仅组合根引用、禁裸事务令牌）。`modules/*` 是业务功能，只保留**纯性质**检查（ORM 不外泄、门面无状态、声明单一真源、IO 隔离、依赖方向、无 t.Skip）；能力包专属的数字预算/形状/端口/事务约束对 modules 降级或放行——G1 导出数与 G4 函数袋为 `arch: observe`，`api/` 可导出纯函数，`api/deps.go` 端口可由本域子包引用，子包门面可兄弟依赖，域内声明表/错误哨兵可放包级，经注入 Store 端口的 `Commit(ctx, tx)` 不算裸事务令牌。详见 `AGENTS.md` §2.1、`backend/ARCHITECTURE.md` §7 与 G1/G3/G4/G5 守卫。**该分层不影响 capability：W1–W3 仍按原严格预算**。
> **2026-12-15 数据库双目标硬要求（SQLite + PostgreSQL）**：SQLite 与 PostgreSQL 都是支持目标；**SQLite 只用于快速单测，不等于 PostgreSQL 可用**。凡涉及 SQL、store、迁移、事务、并发、锁、唯一约束、回滚的变更，必须在**真实 PostgreSQL 实例**上 live 验证（当前测试 VM `canvas-vm3` / PG17；`BASHART_TEST_PG_DSN` + `pg_live` 测试），并保留对应 SQLite 测试。PG live 最少要证明：`ApplyDialect(...,"postgres")` 连续两次幂等；真实表 round-trip；并发唯一/条件 UPDATE 竞争；事务失败回滚；`FOR UPDATE`/advisory lock 门控。**只过 SQLite 或方言 fake（pgFake/语句断言）不得宣称 PostgreSQL 兼容或任务完成。** 详见 `backend/ARCHITECTURE.md`「双数据库硬要求」与 `AGENTS.md` §10。
> **2026-12-15 命名约定**：`W0`–`W5` 只作为 `docs/superpowers/plans/**` 与过程报告里的施工批次索引，**不得写入 `backend/**` 的代码/测试文件名、测试函数名或 helper 等标识符**；代码文件按域+行为/不变量命名（例 `registration_wiring_test.go`、`billing_backfill_test.go`）。发现既有波次命名随批清理，详见 `backend/ARCHITECTURE.md`「命名约定」与 `AGENTS.md` §10。

---

## 一、已锁定的全局裁决（所有分片必须无条件遵守）

| 维度 | 裁定结论 | 来源 / 约束 |
| --- | --- | --- |
| **路线** | **Route A 彻底绿地重写**：从 Day 0 按域包/能力包纪律新建，绝不复制旧仓 `handler`/`service`/`repository`/`model` 四大泥球与 `bootstrap.Host`。 | 用户裁决 + PR12 `domain-package-discipline` |
| **建仓节奏** | 落盘 `F:\bashart`；后端优先打通 **Slice 1 + Slice 2（W1 闭环与 HTTP API 契约）**，随后同步起前端 `web/src/features/*`。 | 用户裁定 |
| **多实例基线** | Day 0 即按**多实例无状态后端**设计：上传配额预留、分片上传会话、自动退款退避、Skill 同步锁、Agent 审批账本等一律落 Redis/DB，禁止单机内存可变态。 | 用户裁定 |
| **计费口径** | ① 订单僵尸巡检告警 **`15m`** + 后台自动退款/管理核查门槛 **`40m`**（预留按任务类型分级扩展）；② `"income"` 流水筛选必须包含 `payment_topup` 与 `referral_commission`（连同既有 5 类）。 | 用户裁定（修正旧仓 `finance.go:97-98` & `refund.go`/`finance_billing_queries.go` 分裂） |
| **Agent 计费** | **按每步预算直接预留，彻底弃用 `cloud_agent_holding` 首步占位与置换机制**；每个模型步使用统一任务/订单状态机。 | 用户裁定 |
| **Canvas 2.0 & CreationRun** | Greenfield 直接用 **Canvas 2.0 + Agent SDK 2.0 + `modules/critique`** 取代 `CreationRun`（不建 `/api/creation-runs` 与 `/platform/v1`）；`canvas2/08` 采纳 D1（切模型保留/回退进后端写核）、D2（能力不可用 fail-closed `capability_unavailable`）、D3（持久化 `settings.sizeSource`）；`canvascommand` 作为 `agent` 操作面之上的命令组合层，其 `plan/execute/gate` 运行时状态归 **`agent` 侧**，域内仅留声明或空位。 | 用户裁决 + PR11/PR12 `canvas2/{01..09}` + §9.4 |
| **W1 渠道范围** | W1 仅实现 `logical_model + system_channel` 路由与调用；`/api/ai/custom` SSRF 中转与 `ModelProbe` 延后（且不纳入 `task`）。 | 用户裁决 + `creationplatform-decommission` §10 |
| **彻底淘汰清单** | `ecommerce*`、`shortplay`（全体退役，不留自由画布资产收录与角色音色样本，不进 `drama`）、`creationplatform`、`platform` 3 方法治理壳（拆归 `authz`/`audit`/`channeladmin` + 配置/调度）、`bootstrap.Host`、`internal/service` 别名层、`legacymigrate`、`MigrateLegacyStorage`、`previs/director`、`script/batch-table`、`materializer`/`mediaversions`、`canvas/agentadapter`。 | 用户裁定 + PR12 §3.7.3 / §9.2–9.3 |
| **不投入清单** | 不把 `/api/ai/custom`、`/api/ai/system/:channelId/*` 密钥托管代理、浏览器侧编辑器助手收敛进 `task`；当前不为 `task` 扩「多步工作流单」。 | `creationplatform-decommission` §10 |

---

## 二、目标仓库物理骨架与两级铁律（对齐 PR12 §2–§7）

### 2.1 五层顶层结构（零旧目录、零豁免 baseline）

```text
F:\bashart\
├── contracts\
│   ├── openapi\                         # 对外 HTTP 契约
│   └── agentprotocol\                   # JSON Schema（Go / TS Worker 唯一共享契约，CI 比对）
├── backend\
│   ├── go.mod                           # 独立 Go module（例 module bashart/backend）
│   ├── cmd\
│   │   ├── server\main.go               # 仅局部变量：读配置 → 建连接/基础设施 → 调 assembly → 挂路由 → 监听与排空（无 Host/App 容器）
│   │   └── export-agent-tool-schema\    # 离线导出 agent/harness/TOOL_SCHEMA.json（零 DB / 零 Host）
│   ├── migrations\                      # 仓库根唯一 SQL 迁移目录（按能力/域前缀编号，严禁跨域外键）
│   ├── foundation\                      # 纯类型 / 协议 / 无状态纯工具（零实现、零 DB/Redis、零业务 import）
│   ├── capability\                      # 能力包（泛化单次能力 + 自身计价/账本/配额/租约；不 import modules/）
│   ├── modules\                         # 业务域包（只保留领域语义 + 顺序/补偿编排；只消费 capability/*/api 与兄弟 */api）
│   ├── assembly\                        # 唯一"认识全世界"的组合根，按用例一文件，文件私有 deps struct
│   └── scripts\arch\                    # 零豁免机械守卫 + 自测套件（第一天全绿）
├── agent\                               # 独立 Node TS Pi Worker 进程（只认 contracts/agentprotocol）
├── web\src\
│   ├── app\                             # 路由、布局、providers
│   ├── features\<domain>\               # {ui, state, api, model} + index.ts（唯一公开入口）
│   └── shared\                          # 信封解包、通用 UI（零业务语义）
└── docs\
    └── greenfield\                      # 架构与分片施工规范
```

> 注：基础设施连接构造（如 PostgreSQL/SQLite `*gorm.DB`、Redis 客户端、Gin Engine 构建、配置加载）放置在 `cmd\server\infra\`（只允许 `cmd\` 与 `assembly\` import，严禁成为业务代码可见的 `platform` 容器或 `Host`）。

### 2.2 能力包 & 业务域包的统一内部剖面（废除 `domain/application/adapters` 三层）

无论在 `capability\<包>\` 还是 `modules\<域>\`，内部结构**完全一致**：

```text
<pkg>\                                   # capability/<包> 或 modules/<域>
├── api\
│   ├── contract.go                      # 唯一导出接口 + 常量
│   ├── deps.go                          # 自己声明的窄端口（仅 assembly/ 允许引用，他域禁 import）
│   ├── dto.go                           # 值类型快照/事件 DTO（禁止 GORM tag、禁止 *gorm.DB/repository）
│   ├── errors.go                        # 分类化 sentinel error（调用方只用 errors.Is）
│   └── contracttest\                    # Run(t, New) 消费者侧契约测试（只依赖 api/ + 内存 fake Deps）
├── facade.go                            # S4：仅别名 / 聚合嵌入 / 常量 / 单行转发（AST 禁止分支与可变字段）
├── module.go                            # 唯一构造函数 New(deps api.Deps) (*Module, error)
├── <invariant_subpkg>\                  # 平铺在域根的不变量子包（名字 = 它守住的那条不变量）
│   ├── <sub>.go                         # 门面：New(Deps) + ≤3 导出方法，≤10 导出符号，≤1 interface，零兄弟 import
│   ├── <sub>_test.go                    # 只用 fake Deps，禁止 DB/HTTP/网络，禁止未登记 t.Skip
│   └── internal\                        # Go 编译器物理隔离的内脏：types.go / logic.go / logic_test.go(表驱动)
├── store\                               # 单独一层的持久适配（行级中性，唯一可开启 DB/Redis 事务的位置）
│   ├── store.go
│   └── internal\
└── surface\                             # 按消费者切分的适配面（不属于 adapters/ 大杂烩）
    ├── http\                            # HTTP handler 与响应投影组合（原 BFF 聚合放这里，不单建域包）
    └── agent\
        ├── tools\                       # 实现 foundation/toolapi.Provider
        └── command\                     # 旁路命令组件（如 canvascommand，暂只预留目录位）
```

**域根黑名单**：严禁出现 `domain\`、`application\`、`adapters\`、`ports\`、`shared\`、`common\`、`pkg\`、`utils\`。

### 2.3 三条边与两级预算（静态守卫硬阻断）

1. **跨域三条边**：
   - **契约边**（`import ".../<target>/api"`）：唯一跨域合法依赖边，且严禁引用 `api/deps.go` 里的端口定义。
   - **注入边**（`assembly/` 内将 B 适配注入 A 的 `Deps`）：只在顶层 `assembly/` 或本包 `surface/`、`store/`。
   - **实现边**（直接用具体实现）：仅限 `assembly/`、`surface/`、`store/` 三个落点。
2. **域内子包分流（门面边 vs 端口边）**：
   - 判据：**"单测里我需要伪造它吗？"**
   - **端口边**：有 IO / 有状态 / 在 IO 能力名册内（`store`、`billing`、`assets`、`task`、`generation`、`audit`、`eventbus`）→ 在子包 `Deps` 声明 1–3 方法窄接口。
   - **门面边**：纯值 / 纯函数 / 确定性无状态兄弟门面（在 DAG 白名单内）→ 在 `<sub>/internal/` 函数内临时 import 兄弟门面 `<sub>.go`（**严禁在 `<sub>.go` 门面文件 import 兄弟、严禁把兄弟实例存入 `T` 的字段、严禁类型断言穿透**）。
3. **双级导出预算与厚薄边界**：
   - 包出口 `api/`：导出符号 **≤ 40**，其中 `interface` **≤ 12**。
   - 域内子包 `<sub>.go`：导出符号 **≤ 10**、导出方法 **≤ 3**、导出 `interface` **≤ 1**、仅 1 个 `New(Deps)`。
   - **域包薄、能力包厚**：业务域只做「`A → B → C` 顺序、前置条件、语义映射与补偿」，总价只能汇总 `a.Quote() + b.Quote()`，不得出现自算单价、自开账本、自判 owner、自拼签名 URL、自做幂等键或自推模型能力。
   - **2026-12-15 分层修订**：以上数字预算与 `New(Deps)`/门面零兄弟 import/事务令牌的硬阻断只对 `capability/*` 生效；`modules/*` 按 `AGENTS.md` §2.1 只保留纯性质检查，数字预算为 `arch: observe`（详见 `backend/ARCHITECTURE.md` §7）。
4. **PR12 补充准入与接线判据**：
   - **通用能力/门面准入三选一**：新增能力包、门面、导出 `interface` 或 DTO 必须命中「`>=2` 真实消费者 / 固有单点不变式 / `>=2` 域同构协议」之一，且必须回答"合并或删掉了哪一个旧抽象"，拒绝只增不删与预留式抽象。
   - **端口不吞失败语义**：adapter/端口只统一字节与传输形状，领域差异化失败语义必须留在调用点。

---

## 三、全仓库五分片施工路线图（DAG 与边界）

```mermaid
flowchart LR
  S1["Slice 1: Day 0 骨架+零豁免守卫<br/>foundation + audit + policysettings<br/>+ identity + assets + billing"] --> S2["Slice 2: W1-B & W1-C 端到端闭环<br/>logicalmodel + channeladmin + protocol/provider<br/>+ generation + task + workbench + HTTP 联调"]
  S2 --> S3["Slice 3: W2 项目与 Canvas 2.0<br/>eventbus + project<br/>+ canvas (8不变量子包 + 08规则)"]
  S2 --> S4["Slice 4: W3 Agent SDK 2.0 + Drama<br/>contracts/agentprotocol + agent + tools/skills<br/>+ critique + drama (无 shortplay)"]
  S3 --> S5["Slice 5: W4 前端垂直化与外围模块<br/>web/src/features/* + canvas-settings-defaults<br/>+ ark / prompts / siteops"]
  S4 --> S5
```

### 各分片职责与完成标准

| 分片 | 交付范围 | 关键里程碑与不变量 |
| --- | --- | --- |
| **Slice 1（本轮交付 `dsh`）** | Day 0 仓骨架 + `scripts/arch/` 零豁免守卫 + `foundation/` + `capability/{audit,policysettings,identity,assets,billing}` + `migrations/00001..00005` + `assembly/` 探针 | 全部守卫脚本自测全绿；5 个核心能力包各自独立 `go build && go test -race` 通过；多实例 Redis/DB 状态取代旧仓 5 处单机内存态；`"income"` 流水、`15m/40m`、72B 密码、`NoRoute` 只读守卫、物理先删后 DB 全部落测。 |
| **Slice 2** | `capability/{logicalmodel,channeladmin,protocol,provider,generation,task,taskadapters}` + `modules/workbench` + `assembly/{auth,assets,billing,workbench}.go` + `cmd/server` W1 HTTP 上线 | 按 PR12 `creationplatform` 拆除结论落地 **TSK-01..05**（`SubmitForPrincipal` 先授权后路由、`TypeForCapability`、统一 `Snapshot` 含账务、`QuoteTask`、`ApplyRetryCap` 缺记录 fail-closed）与 **GEN-01..03**（角色感知 `DeriveVideoOperation`、参考解析）；修 `FenceClaimed` 放行漏洞；打通 `workbench` 生图/生视频提交→结算/退款端到端闭环并与旧仓行为比对。 |
| **Slice 3** | `capability/eventbus` + `modules/project` + `modules/canvas` | 按 `docs/design/gen2/canvas2/01`–`08` 落实平铺 8+1 子包（`node/slot/refs/view/edge/submission/write/read` + `store`）、`user`/`program`/`agent` 三面同级共享 `Field` 声明表（含结构字段）、字段级 LWW + 结构/引用 CAS、编辑层/快照层/运行态三层分离、无边表纯派生 `edge` 投影、`08` 切模型保留/回退进写核 + `sizeSource` 持久化；`canvascommand` 运行时归 `agent` 侧，域内仅留声明或空位；按 `text → draw → video → audio → convert → submap → frame` 点亮节点类型。 |
| **Slice 4** | `foundation/toolapi` + `contracts/agentprotocol/` + `agent/` + `capability/{tools,skills,agentcontext,agentmemory,agentprofiles,agentreceipt}` + `modules/critique` + `modules/drama` | TS Pi Worker 与 Go `agent/` 共认 JSON Schema；按步预算直接预留（彻底无 `cloud_agent_holding`）；承接 `canvascommand` 的 plan/execute/gate 运行时状态与审批闸门；补全 M5/M6 缺口（DB 级 `ApprovalLedger` & `ReceiptJournal`、SSE 终态关闭、统一队列）；`cmd/export-agent-tool-schema` CI 制品锁死；`modules/drama` 消费 `task`/`billing`/`assets`/`canvas` `api/`，严禁混入 `shortplay` 逻辑。 |
| **Slice 5** | `web/src/features/*` + `canvas-settings-defaults.ts` + 外围包（`ark`, `prompts`, `inspirations`, `poselibrary`, `timeline`, `siteops`） | 先核对 `inspirations`/`poselibrary`/`timeline` 数据所有权再落 `capability` 或并包；前端严格按 `docs/design/gen2/frontend-greenfield-construction-standard-2026-12-14.md` 与 `canvas2/09` 落地（Radix + shadcn 通吃含后台、i18n 无 reload 原地重渲染、`@/features/<x>` 单入口 guard 与门面边/端口边分流，**不建 `shortplay` 与 `ecommerce` 域**），并清理 12 份散落比例表与 3+ 处 provider 分派分支。 |

---

## 四、跨分片交接与并行协作纪律

1. **严格只读参考**：`D:/DevProjects/pr10-agent-sdk-v2` 中的计算公式、加密/解密细节、协议 payload 转换（如 Seedance 公式、`moov` 解析、OIDC PKCE、支付进程 RPC ABI、各上游渠道适配器）可逐行查证复现其行为与精度，但**绝不引入旧目录结构和旧依赖边**。
2. **每包交付四件套**：源码（`api/` + `facade.go` + `module.go` + 扁平子包 + `store/` + `surface/`）+ `migrations/*.sql` + 子包纯内存表驱动单测 + `api/contracttest`（含正例与安全/幂等/并发负例）。
3. **无例外门禁**：每个分片合流前，必须逐包独立执行 `go build ./<root>/<pkg>/... && go test -race ./<root>/<pkg>/...` 并运行全量 `scripts/arch/` 守卫；任何 `baseline`、`skip` 或 `todo` 跳过门禁均判不合格。 **2026-12-15 起**：`capability/*` 按原硬约束；`modules/*` 的纯性质检查不过仍不合格，数字预算按 `AGENTS.md` §2.1 只记录（`arch: observe`）不作为阻断。
