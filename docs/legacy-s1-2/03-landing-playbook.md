# 03 · 落地手册：把旧包业务逻辑送进绿地，而不是把旧实现搬进去

> 本手册回答“看完 L1/L2 之后怎么干”。**圣经 PR13 `docs/greenfield/` 的锁定裁决是唯一验收标准**；本手册只把“旧仓业务底账 → 绿地新包/守卫/测试”的工序固定下来。此轮不改代码。

## 0. 一句话落地公式

> **一个旧业务行为 = 一条可追溯的账目（证据坐标 + ✅/❓/🛠️ 判定）→ 一个绿地的所有权落点（api / 子包 internal / store / surface / module / 删除）→ 一条可失败的验证（守卫 + 单测/真库测试）→ 一条现状核对记录。**

没经过这四步的“我记得旧版有”，不能变成代码；经过之后写下来的规则，也不能在实现时被静默简化为“先凑通”。

## 1. 角色与输入

| 输入 | 用法 |
|---|---|
| 圣经：`pr13-docs/docs/README.md` + `docs/greenfield/*` + `docs/distilled/*` | 最高裁决；改判/退役项不恢复 |
| `README.md`、`00-scope-and-baseline.md` | 范围/基线；pr10 vs legacy-main 不混用 |
| `L1/*.md` | 域的业务不变量、流程、旧病、绿地落点；做缺口核对先读它 |
| `L2/<domain>/**` | 按旧文件查“这条规则从哪来、为什么、旧实现哪里错、该落哪” |
| `02-domain-connection-map.md` | 边怎么走、谁该拥有表/契约、哪些旧 import 不能出现在新图 |
| 绿地代码 `D:\DevProjects\bashArt-greenfield\backend` | 只读核对现状与写实现；**不是**旧业务事实来源 |
| 绿地图纸 `backend/ARCHITECTURE.md`、`docs/design/gen2/domain-package-discipline-2026-12-14.md` | 包形/守卫纪律（G1–G7、R1–R6、S1–S6） |

## 2. 六步工序（每个域都这样走）

### Step 1 — 建行为台账（不改代码）

从本域 L1 的“业务对象/不变量/流程”和 L2 的“业务逻辑”条目中抽出原子行为，建议写入未来施工分支的 `docs/...` 或 issue，不写回本只读底账也没问题。每行至少：

| 字段 | 例（示意，不是当前结论） |
|---|---|
| ID | `S2-LOGICAL-03`（域+序号，固定不复用） |
| 规则 | “发布产生不可变 Revision；旧任务锁定其 RevisionID；后续编辑/归档不影响旧任务” |
| 类别 | ✅ 沿用 / 🔁 结构重写 / 🛠️ 已改判 / ❓ 待确认 |
| 旧证据 | `backend/internal/logicalmodel/...go:12-34` / 圣经坐标 |
| 绿地落点 | `capability/logicalmodel` 的哪个子包/契约/表/端口 |
| 现状核对 | 绿地哪处实现/测试、等价 / 偏差 / 缺失 / 不该存在如旧规则 |
| 验证 | 要加的最小测试/守卫/真实库测试 |
| 状态 | 待核 / 工单已开 / 已实现 / 已验收（必须带验证命令与结果） |

**规则**：❓ 编码前必须回到快照源码或向用户确认；🛠️ 不得被“旧仓有”带回来；只有**源码 + （测试或圣经台账）**支持的事实才能列为 ✅。重复/冲突的条目合并时保留所有证据。

### Step 2 — 对现状只读核对

按域的先后顺序（见 §3）读绿地 `capability/<domain>/`、`modules/workbench/` 及装配；只列出**有证据的差异**：
- 旧有/圣经要求，但新仓未实现 → `缺失`；
- 新仓有，但语义不同/阈值不同/顺序不同 → `偏差`（写清两边的坐标与行为，不用“感觉不对”）；
- 新仓按圣经做了改判 → `按圣经正确改判`（不要当缺口）；
- 新仓有旧包本来没有的新能力 → 不在本台账；
- 无坐标/未验证的疑点 → 留 ❓，不列为缺口。

> 本轮只交拆解文档；核对后的差异若要做，另开施工单/PR，不污染圣经或本底账。

### Step 3 — 归位，而不是移植

把行为放到正确所有权：
- 纯规则/公式 → `capability/<domain>/<sub>/internal`（不依赖 DB/HTTP；G5 内部包可测）；对外经 `<sub>` 门面（≤3 导出方法，G1）。
- 跨域读 → 对方 `api/`；依赖实现（store、外部客户端）由 `assembly` 注入窄端口（G3）；不要造 `Host`/全局注册表（G4）。
- IO/事务 → 本域 `store/`（可 `database/sql`）或经 `api`；`surface/http` 只做 HTTP 解码/鉴权投影/错误映射，放不进业务规则。
- 多实例状态 → DB 行/唯一索引/CAS 或 Redis 租约，不用进程内 map/mutex 当真相；**旧仓的 `sync.Mutex`/内存 reservation/内存 cache 要一律改成 DB/Redis**。
- 共享 DTO → 各自 `api` 的类型或 `foundation` 纯值；不再 `internal/model` 全员共享，不再 `internal/repository` 穿透。
- 退役壳（如 `creationplatform`、旧 `task/application` 的中介、`runtime_*_exports`/bridge 桥）→ 不建对应文件；其业务并入 §3 指定的域，不能“为了兼容再包一层”。

### Step 4 — 每个域的最小切片实现（施工时）

沿绿地架构：一域一个 `api` + 子包 + `store` + `surface/http`；跨域只经 `api`；`migration` 由域拥有（G6）。每刀必须：一个可独立验收的行为组、对应测试、无新 guard finding、相关 `contracttest` 与 `-race` 通过。横切/装配改动留给 `assembly`；禁止在业务域 import `assembly`/`cmd`。

### Step 5 — 验收（没跑不算通过）

- `pwsh -File .\scripts\arch\check.ps1`（G1–G7 + 自测 + G7 逐包 isolated build+race）通过，且无新增例外/baseline。
- `go test -count=1 -race ./...` 全量通过；只报告真实跑出的结果与时间/commit。
- 新增/修改的行为有正向 + 反向测试（尤其权限、失败放行、幂等冲突、不确定状态、并发）；涉及 store 的用真实 SQLite 迁移测试；涉及契约的跑 `api/contracttest`。
- 文档对账：每条行为台账的“现状核对/验证/状态”更新到能复查的坐标；“已实现”必须带测试/命令结果。

### Step 6 — 文档回写与防腐

- 本轮 L1/L2 是只读**旧仓底账**，不随后续代码演进悄悄改；若实现中新发现旧规则/冲突，新增“修订记录”或在后续施工文档记录（引用本底账坐标），别覆盖历史。
- 新仓内部实现细节不重复搬进本套 L2；如新增类/子包与落点不一致，先对照圣经并说明为什么换落点。
- 每次验收把“已继承 / 改判 / 暂缓 / 退役”四类留痕，对齐 PR13 `docs/greenfield/05` 的封板口径。

## 3. 建议施工顺序（按风险×依赖，而非按旧文件顺序）

| 顺序 | 域 | 先保住的行为（建议，以各域 L1 的硬规则为准） | 明确不要建/不要迁 |
|---:|---|---|---|
| 0 | 全局 | 读圣经 + 本底账；冻结行为 ID；跑一次现有守卫/测试建立基线（只读） | 不再新造 `Host`、`service` 别名、全局 handler 单例；不再让 capability import modules |
| 1 | **task**（含 taskadapters 接口面） | `SubmitForPrincipal` 顺序：validatePrincipal→TargetAuthorizer→Preflight（generation/logicalmodel/billing）→ProtectTaskSecrets→单事务 Reserve+task+control binding+idempotency+Wake；`Snapshot`/`QuoteTask`/`TypeForCapability`；`ApplyRetryCap` fail-closed；`FenceClaimed` 失败必须释放租约并返回错误中止；worker 领取/续租/租约丢失优先退出；取消/重试/媒体恢复/文本 SSE 的不可变量；已退款媒体恢复禁止自动二次扣费 | 双表 `PlatformSubmission`；`Legacy` 无绑定领取；`CreationGeneration.SubmitResolved` 回调；把授权放到路由/报价之后；fail-open `return nil` |
| 2 | **billing 结算边界**（task 的调用方；Slice1 已封板，不在本轮拆解） | task 终态与 `BillingStatus`（reserved/running/settled/refunded/uncertain）严丝合缝；Token 按实际 usage 分档、`ChargeLimit`、差额退回；`providerSucceeded`/`BillingFailureRequiresReview` 的 uncertain vs refund 裁定；幂等入账/上限截断。**核对 L1/task、distilled 01/02，不要用旧“全部退/全部不退”简化** | 用新公式/新口径悄悄替代旧已验证公式；自动恢复二次扣费 |
| 3 | **logicalmodel / channeladmin** | 不可变 Revision；`RouteAttempt` 4 态/CAS 与防重派发；分组倍率/币种/综合倍率边界；目录价档与 `SelectorKey` 规范化、参考视频规则；凭据不回显/脱敏/审计；ChannelConcurrencyLimit 接管；system channel 范围 | `/api/ai/custom`、`ModelProbe` 在线测模（W1 锁定延后）；把 `modelaccess` 再建独立域；provider 协议实现塞进 channeladmin；目录反向 import 执行域内部 |
| 4 | **generation** | 能力规格校验与归一化、2.5% 容差；未知模型/缺失 profile fail-closed；GEN-01..03（first_frame/last_frame/reference 角色、ParseTaskReferences、ReferenceGroupKey）；冻结提交；polling 30s/1h、MaxNotFoundMisses=3、MaxMalformedResponses=3、MaxDownloadTries=3；非视频声明式 2500ms/MaxNotFoundMisses=1；ProviderRequestID 非空跳过创建直接轮询；终态/取消/进度/错误语义 | 旧 `task_capability.go` 的 fail-open 兜底；把首尾帧都当 reference；全局可变 registry；在轮询里偷偷重发创建；吞掉 provider 差异化错误 |
| 5 | **protocol / provider** | protocol：`Adapter` + facets + 显式/冻结 `Registry` + LegacyAliases + 声明式 manifest（按圣经/最终构建范围）；provider：text/image/video/audio 各轴、transport 中性 `Fetch` 端口、5m 超时/64MiB 响应上限/错误截断等脱敏限额、取消、每协议入参出参与错误分类；rules/proxy/SSRF/敏感 header/URL 规范化 | `provider/text/task.go` 旧硬编码回退链；provider import generation 内部（59 条旧耦合）；protocol 持凭据/DB/计费/租约；新包内直接 `net/http`（G5） |
| 6 | **modules/workbench** | 工具/预设目录与输入校验；批次 `batch_id 8..64 位 [A-Za-z0-9_-]`、`1<=count<=20`、`0<=index<count`；`(user_id,batch_id,batch_index)` 唯一，同批同序同请求重投回原任务、改请求冲突；提交走 `capability/task/api`；governance 只消费 audit/assets/policysettings 端口；视图投影不反向拉写 | 任何 `ecommerce`、`ecommerceProjectId`、`RequireOwnedEcommerceProject`、`BusinessRef{Application:"ecommerce"}`；自持 AdminGate/ResourceAccessIssuer/FeatureGate；workbench→creationplatform |
| 7 | **taskadapters** | 只留消费域与 task 之间的 `TargetAuthorizer`/`ResultSink` 适配；Default fail-closed；结果投递前复验租约、信封、`TaskControlBinding` 与实存归属；仅依赖 `api` | 自己立 `api` 或放业务规则；import `task/application`/`task/runtime`；ecommerce/shortplay 适配；把结果写回当成可信的（旧漏洞要复现检查） |
| 8 | **assembly / cmd/server / E2E** | `assembly/workbench.go` 一用例一文件窄注入；startup 执行 `migrations.Apply`；挂载 W1 HTTP 路由；worker/runtime 启动；全链路 HTTP 到 mock provider 的成功/失败/取消/恢复路径 | 复原 `bootstrap.Host` 或全局 container；绕过 api 直接互调；`creationplatform` 壳、`/platform/v1`、`/api/creation-runs` |
| — | **creationplatform** | **不建新包**。只把 L1/PR13 decommission 清单要求的业务拆归 task/generation/billing/workbench/消费方；逐文件按 L2 的去向做删除或迁移依据 | 把旧 `PlatformSubmission`/`CreationRun`/gateway/facts/store 原样重建；给旧壳做“兼容层” |

> 顺序理由：资金/授权/状态机的错误不可事后靠 UI 修；task 是几乎所有域的消费者，先把控制面不变量钉住；生成/协议/渠道是它的上游规格；workbench 是最终消费者样板；taskadapters 与装配最后按真实消费接缝收口。各域可并行做“只读现状核对 + 工单拆分”，但**写代码的切片必须按依赖顺序合入**，且每次合入过 G1–G7。

## 4. 具体落地清单怎么从 L1 取

每个域的 L1 第 7 节已给出“保留/重写/丢弃 + 子包建议 + 验收点”。施工人按以下模板复制成工单：

```markdown
## 工单：<S2-DOMAIN-NN> <一句话结果>
- 旧事实（L1/L2 坐标）：...
- 圣经裁决（✅/🛠️/❓）：...
- 绿地落点（包/子包/端口/表）：...
- 验收（行为级）：...
- 反例（绝不能回退到）：...
- 检查命令：go test -count=1 -race ./...；pwsh -File .\scripts\arch\check.ps1；<领域定向测试>
- 不动的边界：...
```

**“落点”不是目录名小事**：G1 的导出面、G4 的 New 签名、G5 的 internal 禁 net/http/database/sql、G2 的跨域 api-only 都会让“先随便写个 service 再拆”的方案失败。写之前先确认落点能过守卫；若不能，先改设计/找主控，不要加豁免。

## 5. 红线（任何域都适用）

1. **不静默简化**：任何数值、枚举、失败语义被改，都要有圣经改判或用户确认；否则照旧业务精度保留（仅换实现承载体）。
2. **不拿旧结构当新蓝图**：`Host`、`*repository.Repository` 跨域穿透、`internal/service` 别名、`runtime_exports`/bridge 胶水、全局 registry/单例、进程内 map 当真相——不迁。拆包方向遵守 `02-domain-connection-map.md §3`。
3. **不留新环**：跨域只能 import 对方 `api`；`capability` 不 import `modules`；`foundation` 只 stdlib+foundation；`cmd` 只经 `assembly`。发现要反向依赖，就是落点错了，不是加例外。
4. **不双真相**：唯一幂等账本、单一状态机、单一表 ownership；`creationplatform` 的 `PlatformSubmission` 双表是反面教材。
5. **失败不降级为成功**：授权/上限/账单缺失/fence/未知模型/缺 profile → 显式错误（fail-closed）；不确定状态要显式 `submission_uncertain`/`RouteDispatchUncertain`/`BillingStatusUncertain`，而非静默重试/退款。
6. **不把临时延后当永久退役**：W1 延后的（如 `/api/ai/custom`、`ModelProbe` 在线测模等）在 L1 标清“延后/不做”；是否恢复由后续裁决，不在本轮悄悄重写。已明确退役的（ecommerce、shortplay、creationplatform 壳/路由、`cloud_agent_holding` 等）不得复活。
7. **先查档再写码**：❓ 未核对完的不得编码；本轮文档中的建议不自动等于新裁决。

## 6. 收尾检查表

- [ ] 本域 414 个里属于你的每个非测试 `.go` 有 L2，L1 有八节；`_inventory/<domain>-files.tsv` 行集合 = `source-files.tsv`。
- [ ] 至少 5 条带数值/枚举/状态机的行为引用圣经或旧源码；所有 ❓/🛠️ 有明确标注与理由。
- [ ] L1 的“连接”能解释 `02-domain-connection-map.md` 里本域的所有出边/入边；旧环被点名。
- [ ] L1 的“绿地落点”能对应 PR13 spec 与本轮 architecture（api/subpackage/store/surface）；不发明旧壳。
- [ ] 没有改只读仓库；没有动圣经、00/01/02/03 或别的域。
- [ ] 施工时另走施工分支/PR；每次验证结果可复现（命令、commit、时间），不把“文档写完”当“实现完成”。
