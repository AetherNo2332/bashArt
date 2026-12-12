# Wave 0 施工文档：止血、基线校准与专题剥离（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 状态：施工方案（面向 `AetherNo2332/bashArt#4` 分支 `codex/pr3-takeover` @ `319d401dc`）。
> 上游约束：`refactor-playbook`（P0–P7、守卫先行、红灯对照）与用户里程碑裁决：**第一波先推进 Wave A / B / C（先抽包建包立门面）；Wave D 与 Wave E 另立专题，不混入本轮施工写集。**

## 1. 目标与边界

Wave 0 **不新建业务域包、不迁消费者**，只做三件事，使 Wave A–C 有一个可复算、无误判红灯、无反向环的起跑线：

1. **已拆出域包（W1/W3/W8/W9/W10/W11 + I3）架构与依赖体检**：核实包内不存在 `app`/`handler`/`service` 反向 import，将“文档口径中的遗留隐式接线”固化为可执行清债/防线清单。
2. **CI 基线红灯对照归因**：对 Run `47767438885` 的 3 个失败 job（`Web checks`、`Backend tests (rest)`、`Backend checks`）在干净 `codex/pr3-takeover` worktree 中复测定位，形成“基线已有红灯对照表”，防止 Wave A–C 子 agent 把基线红灯误判为回归或通过改产品代码“撞绿”。
3. **Wave D / E 专题剥离与 `app` 守卫防回流检查**：冻结 `internal/app` 624 文件基线（2026-12-07 历史值；该目录已于 step 18 删除），明确 `app` 内既有文件在“先抽包立门面”期间**只准收窄、禁止新增业务实现**；把 `drama`、`shortplay`、`ecommerce`、`project`、`cloud_*`、`agent_*` 正式划出 Wave A–C 写域，另立专题。

---

## 2. 已拆出域包现状核实（2026-12-07 代码实测）

对 `codex/pr3-takeover` 当前 9 个已拆出包做直接 import 扫描，结果如下：

| 包 | 实测内部 `import` | 是否 import `app/handler/service` | 遗留问题 / 处置 |
| --- | --- | --- | --- |
| `internal/generation` | `generation/polling`, `kernel`, `model`, `outbound`, `platform`, `protocol`, `redact` | 否 | `W1-GEN-02` 实际在 `app/model_capability_screen_spec.go`（由 `app` 读官方插件后再调 `generation.NormalizeAutoDLVideoScreenSpec`）；`generation` 本身干净，需在 Wave B2/Wave 0 明确插件读取后续落点（`protocol`/`tools`），勿回环 |
| `internal/ark` | `assets`, `generation`, `kernel`, `model`, `outbound`, `platform`, `repository` | 否 | `W1-ARK-01`（独立 `outbound` 客户端，待 Wave C1 `provider` 立门面后收口）、`W1-ARK-WIRING-01`（`cmd/server` 仍经 `app` 惰性 `ark.New`） |
| `internal/appearance` | `kernel`, `model` | 否 | 纯 DTO/规则已干净；`W8-APPEARANCE-01`（存储读写由 `app` 注入）待 Wave B1 S4 资源门面立住后接入 |
| `internal/billing` | `billing/video`, `model` | 否 | 当前仅承载 video 子域（`W10-BILLING-01`），由 **Wave A3** 补齐 `billing`/`credit`/`finance` 门面 |
| `internal/billing/video` | `assets`, `kernel`, `model` | 否 | 经 `internal/billing` 单入口再导出，保持内部子域定位 |
| `internal/channeladmin` | `audit`, `correlation`, `generation`, `kernel`, `model`, `outbound`, `platform`, `protocol`, `redact`, `repository` | 否 | 通过 `channeladmin.Deps` 从 `app` 注入跨包回调，待下游包（`generation`/`logicalmodel`/`provider`）立稳后逐项换绑 |
| `internal/systeminfo` | `buildinfo`, `observability`, `repository` | 否 | 纯指标采集与快照已独立；`W9-SYSTEMINFO-01`（Linux/Darwin 非 Windows 交叉编译实跑）留平台验证 |
| `internal/timeline` | 无内部依赖 | 否 | 纯渲染计划计算，零外部耦合 |
| `internal/access/modelaccess` | `authz`, `identity`, `model` | 否 | 纯策略 DTO 与决策方法，已与存储隔离 |

**结论**：9 个已拆包均未违反 `layerViolation`（0 个 import `app`/`handler`/`service`）。但 `channeladmin` 与 `ark` 仍直接持 `repository`，且 `app_shrink` 在 `189079114` 已改为仅拦“新增生产文件”，因此 Wave 0 需加一条评审硬约束：**Wave A–C 期间不得借“留门面”向 `app` 已有文件塞入新逻辑**。

---

## 3. 施工切片清单（Wave 0 串行执行）

| 切片 | 动作 | 产物 / 目标 | 退出条件 |
| --- | --- | --- | --- |
| **W0-1 基线红灯复核** | 在干净 worktree 检出 `codex/pr3-takeover`（`319d401dc`），分别跑 `backend:full`、`go test ./internal/architecture` 及 Web 失败用例 | 确认 `backend:full` 具体失败包/用例名，以及 `web:test` 3 fail / 1 error（含 `Agent panel...`、`canvas panel...`）是否为现存基线红灯 | 输出《基线红灯对照记录》，明确哪些红灯属既有基线、Wave A 不准新增 |
| **W0-2 守卫核对与基线清单对齐** | 运行 `go test -count=1 ./internal/architecture` 与 `go run ./cmd/check-architecture-baseline` | 检查 `app_shrink_baseline.json`（当时 624 条；现为 target 0 / files []）是否存在 `stale` 条目（例如 W1/W9 已删除文件是否仍残留）；确认 `package_roles.go` 与当前目录一致 | `architecture` 测试通过，如有 `stale` 告警只在调度方收口清理，不新增任何条目 |
| **W0-3 `W1-GEN-02` 插件读取口确认** | 核查 `app/model_capability_screen_spec.go` 的 `officialPluginPackageDir` / `inspectOfficialPluginPackage` 调用链，确定其归属 `internal/protocol`（或 `tools`）还是保留到 `protocol_plugins.go` 迁出波次 | 登记明确的归属坐标（不把 `protocol_plugins` 硬塞进 Wave A），确保 `internal/generation` 继续保持 0 `app` 依赖 | 边界记录入账，Wave A1（`logicalmodel`）可清晰消费 `generation` / `protocol` |
| **W0-4 Wave D / E 专题登记** | 冻结 Wave A–C 与 Wave D/E 的分界线 | 将 `drama_*`（30）、`shortplay_*`（14）、`ecommerce*`（52）、`project_*`（10）划入 **Wave D 专题**；将 `cloud_*`（261）、`agent_*`（剩余业务态文件）划入 **Wave E 专题** | 形成独立专题占位说明，Wave A–C 施工分支禁止触碰 D/E 文件 |

---

## 4. Wave D / E 专题边界（本轮不动，单独建档）

| 专题 | 覆盖 `app` 文件簇 | 数量 | 为什么不进第一波（ABC） | 专题启动前置条件 |
| --- | --- | ---: | --- | --- |
| **专题 D：重业务域归位** | `drama_*`(30)、`shortplay_*`(14)、`ecommerce*`(52)、`project_*`(10)、`creation_*`(10) | 116 | 强依赖 `task` 控制面提交/投递闭环，且高度依赖 Wave A（计费/模型目录）与 Wave B（S4 资源生命周期 + S6 Agent 运行时）门面 | Wave A–C 门面冻结 + `task` 控制面 T1b–T4 收口口径确认 |
| **专题 E：`cloud_agent` 解体** | `cloud_*`(261)、剩余 `agent_*`(约 20) | ~281 | 占 `app` 45%，混杂通用能力、私有状态机、转发薄壳与死代码；必须先做逐文件去向审计表再分 5 个子批拆 | Wave A–C 与专题 D 前置门面全部就绪；先产出逐文件四分类审计表 |

---

## 5. Wave 0 验证与退出门禁

Wave 0 由**调度方（主控）**在独立干净 worktree 串行完成，不派并行子 agent：

1. `cd backend && go build -p 1 ./...`（通过）
2. `cd backend && go test -count=1 ./internal/architecture`（通过，记录任何 `stale` 提示）
3. `cd backend && go test -count=1 ./internal/generation ./internal/ark ./internal/appearance ./internal/billing/... ./internal/channeladmin ./internal/systeminfo ./internal/timeline ./internal/access/modelaccess`（记录各包真实 pass/fail 现状，不强修未要求的新增单测）
4. 记录 `backend:full` 与 `web:test` 的基线红灯精确命令、失败包与用例名称，作为 Wave A 的红灯对照基准。
