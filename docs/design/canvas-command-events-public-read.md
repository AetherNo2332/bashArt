# canvas 命令事件公共读面设计（PR189 D1）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中「app 转发（新文件）」的实现切片；`internal/app` 已删除，路由与读面在 `backend/internal/canvas/commands` + `handler`。
> 仍有效：`after/epoch/limit` 参数规则、四值 `catchUpState`、`nextCursor` 不透明口径（与契约 §3/§4 一致）。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 日期：2026-12-06
> 状态：**D1 设计定稿，待独立复审**。本文固化 D1 的端点合同、Envelope 完整字段表、追赶分类与鉴权/可见面裁决；实现与测试随 D1 提交复审。
> 基线 commit：`6a19bbe6a31d24ab56f75b7bada559a4d99f4005`（D0 已闭合：`429d781fa` → `17b8b7553`）。
> 来源：施工合同入库文档 `pr189-implementation-contract.md` §4（最小 Envelope 语义）、§6（读与恢复合同要点）、§11 裁决登记；只读侦察稿（本地证据链，不入库）；平台事件先例与仓内命名证据（本文引用处给 file:line）。
> 纪律：新裁决标明来源；不复用内部 Receipt 出域包；不建第二事件表、不加第二发布 route、不引入 schema 迁移。

## 1. 范围与非目标

**范围（D1，全部后端）**：canvas 命令事件的公共读面——权威水位、按需投影分页、追赶分类、reset 语义、鉴权与可见投影白名单；复用既有 `canvas_command_events` 记录。

**非目标（显式排除）**：
- 不引入事件清理/保留期/TTL（数据生命周期决策不夹带进读合同改造；当前零清理是事实状态而非合同承诺，见 §5 裁决 D1-4）。
- 不做前端消费改造（D2）、不抽通用 eventbus（D3）、不迁 task/ecommerce（D4）。
- 不预设 SSE；`Last-Event-ID` 约定如后续需要照 task 文本事件先例（`backend/internal/handler/routes.go:298-320`）。
- 不改 `ReadEvents` 现有内部语义（内部面保持，公共面新增，避免破坏既有测试与写核路径）。

## 2. 现状基线（侦察已核实，file:line 以基线树为准）

- `commands.Service.ReadEvents`（`backend/internal/canvas/commands/service.go:709-732`）：owner 取自 Principal、`canvas.read` 鉴权（:714-717）、`after/limit`（limit 1..1000，:710-712）、返回内部 `Receipt` 全集（含 `inverse/clientId/actorId/entityVersions/entityGenerations`，`commands/contracts.go:33-48`）；**无生产调用方**，无水位/分页元数据/追赶分类。
- 事件存储：`CanvasCommandEvent` 主键 `(canvas_id, sequence)`（`model/models_canvas_commands.go:56-64`）；`CanvasDocumentEpoch` 每画布单行（:5-12，含 `Epoch/EventSeq/Deleted`）；eventSeq 画布内恒增、epoch 轮换不归零（三个生产方一致：`commands/document_commit.go:369-378/429-430`、`repository/canvas_command_projection.go:45-55`、`commands/history.go:362`）。
- 发布链：post-commit notifier 单路径（`app/service.go:191-196`）；同画布同事务合并只留最高 revision（`repository/canvas_change_notifications.go:52-78`）；WS `canvas_changed` 已携带 epoch/seq/changes/operationId（`canvas/realtime.go:53-60/184-193`），Redis 失败仅告警（:245-247）。
- 公共 HTTP 面命令事件端点：**不存在**（全 handler 仅 admin 审计、agent 运行事件、task 文本 SSE 三个 `*events` 路由）。
- 最接近先例：`GET /platform/v1/events`——`after(string)+limit(1..200)`，响应 `{events,nextCursor,resyncRequired}`，7 天保留+`pruned_before` 水位+读前后双次水位检查（`app/creation_platform_events.go:15-65/105-123`、`repository/creation_platform_events.go:78-114`、`creationplatform/contract.go:280-304`、openapi `handler/openapi.yaml:3764-3785`）。
- 读门面+鉴权调用链样例：`GET /canvas-projects/:id/sync-status`（`handler/user_data.go:550-563` → service 别名 → `app/canvas_bridge.go:258-260` → `canvas/edit_leases.go:26-41` → repository）。

## 3. 端点合同

### 3.1 路由

`GET /canvas-projects/{id}/events`（路径命名跟随既有 `/canvas-projects/:id/*` 与 `/agent/runs/{id}/events` 先例；**必须写入 openapi.yaml**，schema 属性与 Go json tag 一致（`handler/openapi_contract_test.go:125-149` 守卫），**不进** `openapi-route-baseline.txt`）。

- 鉴权：复用 `commands` 域 `authorize(principal, canvas, "canvas.read")` 全链（`service.go:43-61`：Principal 非空+scope+事务内画布锁+用户 active）。画布不存在沿用既有 404/业务错误语义。
- 调用链：handler → `svc`（`Service = app.Service` 别名，不新增别名层文件亦可，按 `canvas_bridge.go` 模式在 app 增转发方法）→ `commands` 域公共读函数 → repository。handler 不 import gorm/domain 内部类型。

### 3.2 查询参数

| 参数 | 类型 | 规则 | 依据 |
| --- | --- | --- | --- |
| `after` | integer ≥0，默认 0 | = eventSeq 游标；0 表示自序列起点全量投影 | task/平台/agent 事件先例 `after` |
| `epoch` | string，可选 | 客户端**确认水位**的 documentEpoch。规则：`after>0` 时必须携带，缺失 → `invalid_argument`（reason=`canvas_events_epoch_required`）；携带但 ≠ 权威 epoch → `catchUpState=epochMismatch`（不续传）。`after=0` 且缺省 = 初始全量投影 | 合同 §4-4「不能跨 epoch 比较游标后续传」；mismatch 先例 `document_epoch_mismatch`（`service.go:491-493`） |
| `limit` | integer 1..200，默认 200 | 对齐平台先例上限（`creation_platform_events.go:16`）；`ReadEvents` 的 1..1000 是内部宽松校验，不构成公共承诺 | 先例对齐；越界 → `invalid_argument` |

### 3.3 响应（统一信封 `{code,data,msg,reason}` 内 `data`）

顶层字段（★=合同 §4 明文四要素/语义）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| ★`canvasId` | string | 路径画布 ID |
| ★`documentEpoch` | string | **权威** epoch（`CanvasDocumentEpoch.Epoch` 当前行） |
| ★`revision` | integer(int64) | 权威 revision（画布行当前值） |
| ★`eventSeq` | integer(int64) | 权威 seq 水位（`CanvasDocumentEpoch.EventSeq`；零行≠完成，客户端核对它） |
| `events` | array | 事件页（元素见 3.4），按 sequence 升序 |
| `nextCursor` | string \| null | 不透明续传游标（当前编码=十进制 seq 字符串；形态允许未来内嵌 epoch，客户端不得解析内容）；null=已到权威水位 |
| `catchUpState` | string enum | 见 3.5；每响应必含 |
| `reset` | 公共 reset DTO \| null（omitempty） | 仅 `epochMismatch/missingOrStale/resetRequired` 时必含：字段 `{canvasId, documentEpoch, revision, eventSeq, document}`；`document` 与既有 `GET /canvas-projects/:id` 返回的原始文档 JSON 一致（`canvas/user_data.go:234-240` → `CanvasDocumentJSON`，json.RawMessage）；内部 `Snapshot` 结构（含 entityVersions/entityGenerations/protocolVersion 等写面字段）不出域包（D1-6 修订） |

**权威投影 vs 权威快照边界**（裁决 D1-6，修订）：权威投影=本端点分页事件+权威水位（用于追赶）；权威快照=公共 reset DTO（用于 reset 与异常恢复的全量参照，`document` 与既有 `GET /canvas-projects/:id` 原始文档 JSON 一致；异常恢复保留草稿、不回滚已确认业务写入属 D2 前端语义，本端点只提供权威参照）。内部 `Snapshot` 结构（含写面 CAS 字段）只作域包内部载体，不直接序列化到公共面。

### 3.4 events 元素（可见投影，白名单）

| 字段 | 类型 | 说明 | 依据 |
| --- | --- | --- | --- |
| `eventSeq` | integer | 单事件序号 | Receipt json tag 先例 |
| `documentEpoch` | string | 事件所属 epoch（历史页可含跨代标签；换代事件自带 `reset`） | 事件行 Epoch 字段 |
| `revision` | integer | 事件产生时画布 revision | Receipt json tag |
| `operationId` | string | 服务端幂等键；D2 跨通道 ACK 去重键（HTTP 回执与 WS `canvas_changed` 同键） | `realtime.go:189`、`operations_apply.go:96-130` 幂等先例 |
| `actorKind` | string，可空 | `"agent"`=Agent 写；空=浏览器/程序投影写。沿用既有二值语义，不暴露内部 actorId | `contracts.go:29-31/40`、WS actor 二值化 `realtime.go:176-179` |
| `changes` | ChangeSet object | 实际受影响范围（写核产出，服务端合并/衍生覆盖后；本端点不重新 diff/shrink/covers） | `contracts.go:176-182`；合同 §4-2 |
| `reset` | 公共 reset DTO \| null（omitempty） | 仅墓碑/换代等自带全量参照的事件携带；事件内嵌快照（含 legacy 投影路径内嵌的 clientId/actorId/entityVersions 等内部字段，`canvas_command_projection.go:158/160/171-173`）由服务端剥离后按 §3.3 口径投影，不透传内部字段 |
| `occurredAt` | string(date-time) | 事件行 `CreatedAt` 公共化 | 命名先例 `creationplatform/contract.go:287` |

**明确排除**（裁决 D1-7；合同 §4-6/§6-9）：`inverse`、`clientId`、`actorId`、`entityVersions`、`entityGenerations`、`expectedVersions`、`protocolVersion`。内部 `Receipt` 结构不出 `commands` 域包；公共 DTO 独立定义（json tag 与 openapi schema 一致）。该排除同样适用于事件行内嵌的快照与 legacy 载荷（legacy 投影会把内部字段写进 EventJSON）——服务端公共投影时一律剥离。

### 3.5 追赶分类 `catchUpState`（裁决 D1-5）

enum：`contiguous` | `epochMismatch` | `missingOrStale` | `resetRequired`

与合同 §6-4 五分类的映射（话术固定，勿合并语义）：

| 合同分类 | 响应表达 |
| --- | --- |
| 连续 | `catchUpState=contiguous`（本页自请求游标无缝延续） |
| 下一页 | `nextCursor` 非 null（与 contiguous 正交，可同现） |
| epoch 不匹配 | `catchUpState=epochMismatch`，`events=[]`，必含 `reset` |
| 记录缺失或超窗 | `catchUpState=missingOrStale`，`events=[]`，必含 `reset`（现状不可达，判定路径保留，见 §5） |
| 需快照重置 | `catchUpState=resetRequired`，必含 `reset`（D1 仅认知可判触发；「变更过大」阈值未量化、不实现不编造，枚举位保留） |

`contiguous` 时 `events` 为正常页（`after=0` 初始全量投影允许跨历史 epoch 页，逐事件 `documentEpoch` 为标签）。平台先例的布尔 `resyncRequired` **不采用**（信号唯一化为 `catchUpState`，避免双信号漂移；裁决 D1-8，待复审确认）。

## 4. 契约预留（D2 依赖，D1 只定字段不定状态机）

- 去重键=`operationId`（原幂等键+原请求内容重试，不换 mutationID，合同 §4-3/§7-6）。
- 权威水位（本响应）与确认水位（客户端安装进度）分离；确认水位四要素=响应顶层 ★ 字段。
- `reset` 显式化：前端可区分「保留草稿回快照重装」与「丢弃本地」（禁止后者，合同 §6-13）。
- 代次钩子：每响应携带 `canvasId+documentEpoch`，前端写回前校验响应属于当前画布且 epoch 未换代。
- 响应必含权威水位满足「零行≠同步完成」（合同 §6-5）与「低频权威水位核对可复用本端点」（合同 §6-6，无需独立水位端点；不同步挂到 sync-status，遵守 R8 内容/租约分离）。

## 5. 裁决登记（D1 系列，来源逐条标注）

| 编号 | 裁决 | 来源 |
| --- | --- | --- |
| D1-1 | 单端点单响应合并「权威水位+事件页+分类+reset」；能力分别可测试以字段级断言满足 | 合同 §6-1；平台先例形态 |
| D1-2 | `limit` 上限 200、默认 200 | 平台先例 `creation_platform_events.go:16`、openapi:3774 |
| D1-3 | `epoch` 参数规则：`after>0` 必带、mismatch 即 `epochMismatch`+reset；`after=0` 缺省=初始全量投影 | 合同 §4-4；`document_epoch_mismatch` 先例 |
| D1-4 | D1 不引入清理/保留期；`missingOrStale` 仅保留判定路径（触发条件：游标越过可追溯下界，现状恒不可达）；保留期如后续需要，参照平台「保留期+`pruned_before` 水位」同构方案另行裁决 | SA-7 §2 零清理核实；合同 §8.3（生命周期决策须登记迁移/备份/回退风险，不夹带） |
| D1-5 | `catchUpState` 四值枚举与五分类映射（§3.5 表）；命名仓内无先例，为本设计裁决 | 合同 §6-4 话术固定 |
| D1-6（修订） | 权威快照以**公共 reset DTO**表达：`{canvasId, documentEpoch, revision, eventSeq, document}`，`document` 与既有 `GET /canvas-projects/:id` 的原始文档 JSON 一致（`canvas/user_data.go:234-240`）；内部 `Snapshot` 类型不直接序列化到公共面（含 entityVersions/entityGenerations/protocolVersion 等写面字段），仅作域包内部载体；事件内嵌 reset（含 legacy 快照）经服务端剥离后映射为公共 reset DTO | 修订原因：legacy 投影路径在事件/快照内嵌内部字段（`canvas_command_projection.go:158/160`），Snapshot 直出会违反合同 §4-6；原「复用 Snapshot 不新造类型」（SA-7 §3⑤；`contracts.go:15-27/47`）予以修订，待复审确认 |
| D1-7 | 可见面白名单=§3.4 字段；排除清单=合同 §4-6/§6-9 点名字段+内部写面 CAS 细节+`protocolVersion`；排除口径同样适用于事件行内嵌快照/legacy 载荷 | 合同 §4-6/§6-9；`contracts.go:33-48`；`canvas_command_projection.go:158/160` |
| D1-8 | 不采用 `resyncRequired` 布尔（信号唯一化） | 实施方裁决，待复审确认 |
| D1-9 | share/协作面**不开放**本事件读面（D1 仅 owner `canvas.read` 通道）；如需开放另行裁决（share 路由与 commands 鉴权是两套体系） | 现状核实（SA-7 §1.6）；待复审确认 |
| D1-10 | 本期零 schema 迁移；如真实恢复设计后续需要，另列迁移/备份/回退风险 | 合同 §9；SA-7 §3③ |
| D1-11 | 测试执行纪律：`go test`/`bun test` 一律在用户隔离测试 VM 执行；本地仅静态检查（gofmt/vet/build）不等于测试通过；证据原始输出归档阶段快照 | 合同 §3「能连上测试服务器就不在本地跑」；AGENTS §8 |
| D1-12 | `actorKind` 沿用二值语义（`"agent"`/空），不新造来源枚举——「来源不能成为是否同步判据」（R10）在投影合同层面已由 changes/水位表达 | 合同 §5 缺口 3、§11 R10 |
| D1-13（=施工合同入库文档 §11 R13） | **跨账号越权读语义（D1 审查 P0-1 裁决登记）**：第二用户/非 owner 读他人画布 = HTTP 404 + reason=`entity_deleted`（「画布不存在」），与真正不存在的画布不可区分 = 无侧信道；**不采用** 403 permission_denied（维持既有生产语义；变更将需前端同步适配）。不变式钉住：gate6 越权场景（单元级如实钉）+ batch-2 S6 运行时对照（双证一致）；若未来要改 403，属生产行为变更，须独立裁决并同步前端 | 来源：D1 独立复审 P0-1 建议（审查轮 m-8d4dc524e1ee）"建议维持 404，在合同 §11 登记为 D1 特例（R13）"，实施方采纳；登记 2026-12-06 |

## 6. 实现与文件切分（不重叠范围）

- **实现切片（SA-8）**：`commands` 域公共读函数+DTO（新文件）、repository 分页/水位查询（新文件）、app 转发（新文件）、handler 路由+请求解析（新文件+最小注册行）、openapi.yaml 增补、对应专项测试（新文件，避开 `*baseline*` 命名）。
- **特征测试切片（SA-9，并行）**：仅新增 `*baseline*_test.go`/`canvas_events_baseline_test.go` 命名的测试文件：通知合并语义、事件持久化/墓碑内嵌 reset、epoch 轮换与删建/恢复路径、eventSeq 跨代恒增、`ReadEvents` 现有边界（参数校验/鉴权/内部字段现状）——锁定改造前行为基线。
- 共享文件触碰仅限：handler 路由注册处（一行级）、openapi.yaml（新增 path 块）。两切片不得改生产代码同一行。
- 架构守卫：新代码按上限写（单文件 ≤600 行、函数 ≤120 行、圈复杂度 ≤20）；`baseline.json` 不新增；handler 不 import gorm；域包不 import app/service。

## 7. 测试归属（细化骨架见本地测试矩阵稿，VM 命令待环境协调后定）

- 单元/集成（Go）：分页边界（after/limit/默认）、epoch 参数三态（缺省/一致/不一致）、`catchUpState` 四值触发、DTO 序列化白名单（断言排除字段不出现——含 `inverse/clientId/actorId/entityVersions/entityGenerations/expectedVersions/protocolVersion`）、鉴权（无 scope/非 owner/画布不存在）、openapi 合同测试通过、既有测试不回归。
- 特征测试（SA-9，改造前后行为一致）：合并通知只留最高 revision、eventSeq 恒增、墓碑事件内嵌 reset、删画布事件行留存（零清理特征）。
- 隔离 VM 跨进程（D1 后批）：一致性/缺口/分页/epoch/事务合并/越权场景（合同 D1 门禁点名的六类），命令与证据归档待环境协调回复后定。
- 前端：D1 不改前端；`web` 侧无测试义务（build 不受影响）。

## 8. 待复审确认清单

1. `catchUpState` 命名与四值枚举（D1-5）；2. `epoch` 参数强制性规则（D1-3）；3. 弃用 `resyncRequired`（D1-8）；4. `protocolVersion` 排除口径（D1-7）；5. share 面不开放（D1-9）；6. `limit` 默认 200（D1-2）；7. `occurredAt` 纳入；8. `missingOrStale` 命名与保留判定路径（D1-4）；9. 权威水位不拆独立端点（§4 末条）；10. reset DTO 公共形态与 D1-6 修订（document 与既有全量 GET 原始文档 JSON 一致、事件内嵌快照剥离口径）。

## 9. 与历史文档关系

本文是 `pr189-implementation-contract.md` §4/§6 语义的字段级定稿（D1 设计产物，随 D1 提交独立复审）；侦察证据与七决策点推导过程存于实施会话本地证据链（不入库）。历史脉络：平台事件合同先例（`creation_platform_events.go`）为形态参照，非语义继承（其 7 天保留/`pruned_before` 不适用于 canvas，见 D1-4）。