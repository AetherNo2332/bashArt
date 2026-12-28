# eventbus 与业务实时订阅施工任务书（2026-12-28）

> **架构已裁决，本轮仅落文档，未施工。** 进度、阻塞与收口只看 [主台账](admin-handoff-2026-12-24.md) 的 `DEBT-EVENTBUS-01`。跨端声明与[前端五包任务书](frontend-five-contracts-plan-2026-12-28.md)协调，重叠写域串行。
>
> **首要阻塞**：Canvas 跨端水位契约已由独立窄测确认失败（§2.1），业务代码未修；问题归属画布订阅契约，与 eventbus 内部分发无关。修复并固化回归前不放行后续段。

## 1. 已定边界

目标是让订阅者在通知被合并、断流或漏收后仍能按权限追平权威状态。先稳 Canvas，再接 Task。

- `backend/capability/eventbus/` 只做后端轻量变化通知。业务方先鉴权，从已授权身份与资源归属确定 owner，按 **owner + stream/topic** 隔离发布和订阅，拒绝空范围及外部自报身份。每订阅者单槽合并、慢读不阻塞发布，取消即注销并关闭。唤醒只提示重读，不能计数、传命令或据此认定已交付。
- 各业务持有订阅权限、权威状态或日志、顺序、游标、重放和独立 SSE 出口。Go 端由 `backend/foundation/sseframe/` 编帧。普通配置等按需 HTTP 读取。Agent 保留独立 SSE，只读参照，遵守主台账 H-EXCL-10。
- 按[域包纪律 §6.3](domain-package-discipline-2026-12-14.md)修订旧口径。通用 `Sequence`、`Cursor`、持久化日志、通用前端订阅层及全站网关均退出本债务必做范围。不给前端生成总线类型。将来出现真实共性需求再裁决。

## 2. 派工依据

以下 `canvas/` 指 `backend/modules/canvas/`，`web/` 仍从仓库根计。下表为静态核对，§2.1 为独立跨端实测，二者分开表述。

| 位置 | 现状与风险 |
| --- | --- |
| `backend/capability/eventbus/api/contract.go:12–29`、`bus/bus.go:36–84` | 进程内 Topic + Payload，已有单槽和取消清理。只按 topic 匹配。 |
| `canvas/api/deps.go:112–123`、`backend/assembly/canvas.go:40,51–56,70,81,110` | 桥接以画布 ID 拼 topic，缺 owner。发布序列化整个 Change，接收只取信号。总线在 Canvas 装配内新建。 |
| `canvas/write/write.go:686`、`canvas/subscribe/subscribe.go:110–148` | 已提交后忽略发布错，追平后等唤醒。最后一次通知若丢失且连接未断，可能一直停在旧版本。 |
| `web/src/features/canvas/hooks/use-canvas-session.ts:19–48`、同域 `model/store-session.ts:106–135`、`model/install.ts:42–53` | 首次和手动重试均重置，快照与 head 并发，装快照仍留空游标。断流仅置错。 |
| `web/src/services/api/canvas.ts:245–247`、`canvas/api/contract.go:198–202`、`canvas/subscribe/subscribe.go:68–85` | 快照无游标，`cursor=null` 不传 after，服务端从订阅时 head 起读。若快照为 r、建流前提交 r+1，可能跳过该变更。并发 head 无法封闭窗口。 |
| `canvas/subscribe/subscribe.go:133–135`、`canvas/api/contract.go:301`、`canvas/surface/http/changes.go:66–73`、`web/src/services/api/canvas.ts:119` | 空 Ops 水位未赋 Surface，直接编码为 `surface:""`。前端允许省略或三个枚举值，空串校验失败。`model/install.ts:87–101` 检出跳号仍推进版本与游标。（§2.1 已实测） |
| `backend/assembly/workbench_adapters.go:334–340`、`backend/capability/task/surface/http/handler.go:77–103`、`agent/src/management/sse.ts:115` | Go Task 的 Wake 走 KV 唤醒 worker，用户与管理已有分立读面。提交唤醒和 Agent 运行流都不经此总线，不能当作任务状态推送。 |

### 2.1 独立跨端实测（已复现，未联调生产）

- **正常水位帧被前端拒绝**。真实 `subscribe.New` + HTTP handler + `httptest` 返回 200，原始 SSE 水位帧为 `{"cursor":"rev:8","revision":8,"final":true,"surface":"","ops":[]}`。把原始字节经 mock fetch 送入真实前端客户端，抛 `WireProtocolError`（Zod `surface invalid_value`），产出零帧，transport 映射为 `CanvasTransportError unknown`。
- **条件性对照（仅从帧中删去 `surface`，不是生产原帧）**：transport 补 `user`，真实 `installBatch` 将版本 7 推进到 8、游标置 `rev:8`、`gapDetected=false`，但文档引用与版本仍为 7；随后 revision 8 的真实删除被判 `stale-revision`，未删 `surface` 的对照组直接删除成功。
- **仍属静态推断（未运行复现）**：快照与 `/head` 并发、首订和手动重试 `cursor=null` 的遗漏窗口。
- **证据**：`backend/modules/canvas/subscribe/subscribe.go:133`、`backend/modules/canvas/api/contract.go:301`、`backend/modules/canvas/surface/http/changes.go:66`、`web/src/services/api/canvas.ts:119` 与 `:269`、`web/src/features/canvas/api/http-transport.ts:55`、`web/src/features/canvas/model/install.ts:72` 与 `:98`。
- **边界**：两个临时探针已清理，回归须在后续施工固化入仓；临时探针命令不得写成现有用例。未做浏览器或网络联调。

## 3. 先合同，再按写域派发

每段先由对应 owner 提交字段集、权限来源、失败分类与恢复规则，面控复核。**未定**的 wire、权限或数据模型变更先报总控裁决。批准后标「契约变更」，按单一声明 → 守卫 → 实现及全部调用方、测试同批更新。每文件同一时间一个 owner。执行顺序：3.1（首要阻塞）→ 3.2 → 3.3 → 3.4。

### 3.1 Canvas 跨端水位修复（首要阻塞）

- 先裁帧契约：水位帧的 wire 形状（省略 `surface`、独立帧类型，或显式标记区分）与 `surface` 的必填性；批准前不改公开字段。后端 owner 独占 `backend/modules/canvas/`（`subscribe/`、`api/`、`surface/http/`），前端 owner 独占 `web/src/features/canvas/`、`web/src/services/api/canvas.ts`。水位帧不得输出空串 `surface`，空 Ops 与变更帧必须有可区分的契约语义。
- 前端安装逻辑独立修复：水位只供核对，不得单凭空 Ops 推进已安装版本与续读点；同版本真实变更不得因水位越过被判 `stale-revision`。重复不重装，错序或跳号停在最后连续点补读。
- 按 §2.1 固化入仓回归：真实 Go handler 序列化 → 真实前端客户端解析与 `installBatch` 正例，加「只删 `surface`」对照负例；不得只测连接成功或只测映射函数。
- 退出条件：真实水位帧经前端客户端解析不报错；水位不越过未安装变更；随后同版本真实变更正常安装；窄测覆盖原始字节、对照帧、重复与乱序。

### 3.2 通知合同与真实桥接

1. 总线 owner 独占 `backend/capability/eventbus/`。定范围输入与取消、无效范围、发布失败语义。补 `api/contracttest/`，仅依赖公开 api，导出 `Run(t, New)`，消费测试以真实门面运行。覆盖同名流跨 owner、同 owner 不同流、多订阅者、慢读合并、取消与发布并发、关闭清理和错误分类。
2. 合同确定后，Canvas 后端 owner 独占 `backend/modules/canvas/`，让发布、订阅端口传递同一授权范围，去掉通知中的整份变更。提交成功后通知失败须可观测并触发恢复，不能改写回执、回滚或重复提交。订阅失败显式报错，源关闭结束流并释放资源。
3. 集成 owner 串行改 `backend/assembly/canvas.go` 和对应窄测。接真实总线、真实 Canvas 门面和 HTTP 出口，验证写入后经唤醒从日志读到变更、跨用户同 ID 不串流、取消后不再投递。只用假通知源不能验收桥接。

### 3.3 Canvas 首订与恢复（依赖 3.1、3.2 合同）

- 后端沿用上段 owner。前端 owner 独占 `web/src/features/canvas/`、`web/src/services/api/canvas.ts`。首订和手动重试必须使用**与所装快照同一版本的不透明游标**。建议快照携带游标、区分水位与变更帧形状，具体字段和编码待裁决。客户端不得解析或拼游标，不引入第二套 revision。
- 只连续安装权威变更，成功后推进续读点。水位只供核对，不能代替缺失操作。重复不重装，错序或跳号停在最后连续点补读。断线自动从该点恢复，游标无效则重取一致快照再订。越权即停，切换用户或画布须取消旧流并丢弃迟到帧。
- 退出须以公开订阅、HTTP 实帧与前端端口 fake 窄测贯通。覆盖快照至建流间写入、手动重试、空水位、超前水位、重复乱序、缺口、断线、无效游标、跨用户及末次唤醒丢失且再无写入。断言追平后内容和版本均与权威一致，不能只验连接成功。

### 3.4 Task 专用状态流（Canvas 验收后）

Task owner 独占 `backend/capability/task/`，从权威状态变化发通知，独立定义 SSE 订阅、续读和补读合同。用户按自身资源，管理按独立管理授权与目标范围校验，重连重新鉴权。路由、帧字段、顺序依据及保留策略待裁决。保留 worker 提交唤醒职责，generation 不另开重复流。

前端能力 owner 写 `web/src/capabilities/task/` 非生成文件。其门面确定后，按 `web/src/features/` 下 `tasks/`、`workbench/`、`admin/` 的任务视图分派，任务中心、图片和视频工作台、管理任务视图复用同一状态能力。退出须验证普通用户越权、管理越权、断线补读、重复通知、终态漏通知均有明确结果，所有授权视图最终与 Task 一致。

## 4. 集成与上线门禁

- **共享串行**。专项集成独占 `backend/assembly/`、`backend/cmd/`、`web/src/app/` 接线和生成链、守卫、生成物。业务 SSE DTO 由实际公开出口的 owner 在 `api/` 声明，字节稳定生成、陈旧检查、禁手写镜像同批交付，旧手写形状同批移除。
- **多实例上线前必过**。总线 owner 与业务 owner 分别负责跨实例扇出和权威补读，集成面验证异实例发布与订阅、背板断链、恢复及静默丢失最后一次唤醒。在无后续写入时也须在裁决的时限内追平。先定时限、触发机制和故障注入判据，技术方案未选。单靠 Redis Pub/Sub 或等待下一次变化不足，禁轮询。单进程通过不能放行多实例。
- **派工约束**。只读参照仅限 `open-ai-canvas`，不看 pr3，不复制、不迁移、不复刻老站，按本域不变量施工。freshcut 无兼容、兜底或双写。禁 E2E、RUM、SSR、正文预渲染。金额、微积分、数量、基点统一 `int64`，checked 算术溢出即失败。
- **验收回报**。仅跑单包、单文件或 `-run` 窄测，禁 `go test ./...`。涉及 SQL、store、迁移、事务、并发或回滚，保留 SQLite 并用真实 PostgreSQL（`BASHART_TEST_PG_DSN`、`pg_live`）验证，环境缺失明报阻塞。各 owner 回报路径、命令、真实结果与未过项，面控复核后只由台账 owner 更新状态。
