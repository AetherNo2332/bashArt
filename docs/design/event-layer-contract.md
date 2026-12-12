# 事件层契约（唯一真相）

> 日期：2026-12-11。状态：**生效**，作为事件同步/水位/游标的规范来源。
> 基线：分支 `codex/local-changes-bundle-pr9`，HEAD `8dd6e52a4` 之后（含本日 epoch 硬规则修复）。
> 纪律：本文只固化"已经写进代码或已裁决"的设定；未验证项一律进 §10，不以推测补白。
> 本文与既有文档冲突时，**主题范围内以本文为准**；各文档权威顺序见 §12。

## 0. 为什么需要本文

三套水位实现不是三套语义，而是**同三层水的三套词汇表**：

| 层（规范名） | 后端 `eventsync.Watermark` | 前端 S2 `Freshness` | canvas D2 |
| --- | --- | --- | --- |
| **权威 authoritative** | `HeadSeq` + `Revision`（2026-12-11 补齐，四要素可表达） | `authoritative`（2026-12-11 更名，原 `observed`） | 权威水位（四要素） |
| **目标 target** | 无独立字段（由域自持） | `target` | 目标水位 |
| **确认 confirmed** | `ClaimedSeq`（原 `ConfirmedSeq`，2026-12-11 更名；Head 恒 0，ReadAfter 回填请求 cursor，属"消费端自称位点"而非服务端 ack） | `confirmed` | 确认水位（四要素） |

词汇不统一会直接孵出第四套实现：S2 的 `observed` 与 canvas 的"权威"是同一层，但注释否认它是权威，下一位实现者就会再造一个"真正的权威"字段。因此本文第 2 节把名字钉死，并宣布废弃项。

## 1. 分层与依赖方向

| 层 | 位置 | 职责 | 禁止 |
| --- | --- | --- | --- |
| L0 契约 | `backend/internal/eventbus/contract`、`web/src/lib/event-bus/{contracts,scope,dedup}` | Scope/Envelope/Cursor 形状与编码 | 依赖任何业务包 |
| L1 扇出与传输 | `backend/internal/eventbus/{bus,transport}`、`web/src/services/event-bus/*` | 在线扇出、短窗回放、WS/SSE 帧与心跳 | 持久化、业务语义 |
| L2 读面对齐 | `backend/internal/eventsync`、`web/src/lib/event-sync` | head/gap/snapshot 与消费编排（分页循环、按页水位、applied/ignored/blocked 分类、锁内提交协议） | import repository、解析 payload |
| L3 域适配器 | 如 `backend/internal/canvas/eventsync_adapter.go` | 把域内既有事件链映射成 L2 契约 | 新建事件表、改动写核 |
| L4 域语义 | `commands/*`、`canvas-event-consumer.ts`、各域 reduce | 投影、草稿保护、ACK、冲突、两键配对存储与 CAS、基线链、reset 五步 | 进入 L0–L2 |

依赖只向下：L3 → L2 → L0，L4 → 任意下层。反向依赖一律视为缺陷。

## 2. 三层水位（规范名与不变式）

规范名与语义**不可换名**：

- **权威 authoritative**：服务端时点事实，客户端只读、不推进。canvas 域的四要素=`canvasId + documentEpoch + eventSeq + revision`。
- **目标 target**：客户端已知最新进度，取**各来源单调 max**；收到通知即推进；不持久化。
- **确认 confirmed**：已完整安装的投影进度，**仅当 apply + persist 成功后推进**，且四要素**原子整体推进**。

不变式：

1. 同 epoch 内 `confirmed ≤ target`，且 `target ≤ 最近一次权威`。
2. 通知回调内**零 await、零网络、零 store 写入**（只做 target max 推进与排程）。
3. epoch 只做等值归属，**不按字符串比较、不解析顺序**；迟到旧 epoch 不得覆盖已确认新 epoch，只置"需 reset 核对"标记。
4. 权威与目标推进都取 max：迟到的旧响应不得把 target 回退，比较基准恒为"当前已知最新权威"。

**废弃项（不得复活）**：把 S2 的 `observed` 当作独立第四层。`observed` 就是权威层的本地快照；已于 2026-12-11 更名为 `authoritative`（`Freshness.authoritative` / `getAuthoritative()`），字段语义不变。任何新增代码不得再引入 `observed` 这个名字。

## 3. Cursor 唯一编码

- 线上形态：`"<seq>"` 或 `"<seq>:<revision>"`；空串等价于起点 `0`。
- 非法输入**一律归一化为空串**，不抛错（传输输入不可信）。
- 比较：先 `seq` 后 `revision`；合并取 max；永不允许倒退。
- 前端对象 `{seq, revision?, eventId?}` 与线上映射：`seq↔seq`、`revision↔revision`、**`eventId` 不上线**（本地 tiebreaker，回传时丢弃）。
- `nextCursor` 是**不透明续传值**：不得解析其编码当水位，不得据其推断 epoch。唯一例外是 L3 适配器把它还原成 `ReadQuery.After`。
- 实现同源：`eventsync/cursor.go` 与 `web/src/lib/event-bus/cursor.ts` 的 normalize/compare/merge 语义逐条等价，任一侧改动需同步另一侧并补对照用例。

## 4. 追平与缺口（四态）

取值与判定顺序固定，不得新增第五态：

1. `epochMismatch`：世代入参非空且与权威不等值 → 不返回事件、不返回续传游标。
2. `missingOrStale`：cursor 落后可追溯下界（`cursor < earliestSeq-1`），或适配器显式判定缺口。
3. `contiguous`：以上皆否，且本页自 cursor 无缝延续。
4. `resetRequired`：**仅保留枚举位**，L2 不自行触发"变更过大"类 reset。

铁律：

- 缺口时**不得返回半页事件、不得返回 NextCursor**，只能给 reset 信号。
- 零事件**不等于**已追平：必须同时核对权威 head。
- 缺口判定基于**本次读取实际使用的 cursor**，不能用尚未提交的 confirmed。

## 5. 世代硬规则（2026-12-11 修复）

规则：`after > 0` 的续传**必须能确定当前世代**，来源为 `ReadQuery.Epoch` 或 `ScopeKey` 的 epoch 段；两者皆空即拒绝。

- 错误：`ErrCanvasEventEpochRequired` ↔ HTTP `canvas_events_epoch_required`。
- `after == 0` 的冷启动**不要求**世代。
- 缺陷历史：适配器曾在"两处 epoch 皆空"时整段跳过世代比对，等价于允许跨世代续传；公共读面 `validateCanvasEventQuery` 一直是硬拒绝。已修复，测试 `TestCanvasEventSyncResumeRequiresEpoch` 覆盖三态（拒绝 / ScopeKey 提供合法 / after=0 放行）。
- **已验证（2026-12-11，V-1 结案：安全）**：事件行查询不带 epoch 过滤，安全性由 DB 级单调序列保证——`CanvasCommandEvent` 主键 `(canvas_id, sequence)`（`model/models_canvas_commands.go:56-64`）、`CommandEvents` 谓词为 `owner_id + canvas_id + sequence > after` 且排序 `sequence ASC`（`repository/canvas_commands.go:128-132`）、`EventSeq` 换代只轮换 `Epoch` 字符串而不归零（`commands/document_commit.go:371-379`）；重复 sequence 会撞主键失败并整体回滚（fail-closed）。因此 `sequence > after` 只可能命中更晚的行，不会跨世代误读旧数据。
- 该硬规则真正防的是**反方向风险**：旧世代客户端若不 reset，会顺着递增序列读到**新世代**事件。即 epoch 门禁是**语义门**，不是数据门。
- 唯一会拿到跨世代行的入口是 `after=0` 全量投影（冷启动允许不带 epoch），属设计语义；每行自带 `Epoch` 标签可判别。
- 限制：索引实际命中需真实 PG `EXPLAIN`（未验证）；未来引入事件清理后 `missingOrStale` 才可能变为可达。

## 6. 确认四要素与取值规则

- 确认值必须是**本页实际完整安装的最后一个事件行自身的四要素**，**不得取响应顶层水位**：顶层 eventSeq 是查询时点整画布值，部分页写顶层会永久跳过未安装区间。
- 唯"分页到达 `nextCursor==null` 且与权威核对一致"时才允许用顶层四要素收口。**完成页（无论有无事件）一律取页顶层四要素**；非完成页一律取本页最后已安装事件行四要素。守卫：页顶层 `headSeq` 必须 ≥ 本页末事件 seq 且 ≥ 当前已确认位点，否则退回末事件四要素——确认水位永不倒退。
- **零事件 + 权威超前是协议异常，必须可观测**：contiguous 且 `nextCursor==null` 的零事件页若 `headSeq > 已读位点`，引擎抛专用错误（不提交、不推进），不得只留 `caughtUp=false`；`headSeq < 已读位点`（陈旧页）静默不收口。
- 零事件页**不得**推进确认。
- **页边界即确认点**：一次 catch-up 的每一页读完都要提交该页，不得跨页合并成一次提交。证据：`web/test/canvas-event-consumer.test.ts:457-468`（两页 → 两次提交，水位分别 `seq 200` / `seq 1000`）。通用层的批窗口只能合并**同页内**事件。
- **全 ignored 批必须推进确认**：整批 `effect=ignored`（如全部指向已删除实体的顺序引用）仍要提交并以本批最后事件位点推进 confirmed；只有**空批**才跳过提交。否则同一批事件会被永久重读（stall）。
- **零事件完成页仍须提交一次**：分页已达 `nextCursor==null` 且与权威核对一致的零事件页，要用**该页顶层四要素**做一次幂等收口提交（水位不前进、不重复安装投影）。证据：`canvas-event-consumer.test.ts:495-530`——追平后重跑要 `generation+1` 重写检查点且投影缝不重跑。"零行"不等于"无事可做"。
- 因此逐页模式的提交规则是**每个页尾都提交**（有事件 / 全 ignored / 零事件完成页三类），批窗口只合并同页内事件。
- 一页只要存在"数据承载类未安装变更"（`ignored` 非空且属数据承载类），本页**不得**推进确认，按可观测失败处置；仅"指向已删除实体的顺序引用"可放行并计数。
- 检查点与确认基线**成对持久化**（两键、generation CAS、两代保留、锚点匹配、previous 提升、皆失配回退全量重追）；协议细节见 `canvas-frontend-event-consumption.md` §2 R1–R6，本文不复制。

## 7. 有界工作片

**勘误（2026-12-11 复核）**：本节原表把 `maxPages`（32）当成独立的"空转保护"参数，与代码现状不符——空转保护早已由**游标比较**独立实现（`compareCursor(next, after) <= 0` 即判定服务端位点不推进并保守退出），不需要也不能再引入第二个参数。

| 概念 | 实现 | 触发后果 |
| --- | --- | --- |
| 有界工作片 | `maxPages`（引擎缺省 32，canvas 侧 50） | 让位但不丢进展：逐页提交确认后退出，下次自持久位点续起 |
| 空转保护 | 游标比较：本页位点相对 `after` 未推进即退出 | 判定异常并中止本轮，不把半页当追平 |

禁止"仅末页推进确认 + 固定自旧确认水位重起"的组合：长历史会永久循环读同一段。因此**逐页提交是硬要求**（见 §6）。

## 8. 快照与 reset 通道

- `Snapshot.Payload` 对 L2 不透明，由域解释。
- canvas 适配器当前**明确不提供** snapshot（`ErrCanvasEventSnapshotUnsupported`），reset 仍走域内检查点/基线协议与权威 GET 引导读。
- 若未来由 L2 承担 reset：必须由域实现 `Snapshot` 并填充完整文档，**禁止**消费端"拿到 reset 信号后再发一次全量 GET 拼装"——那是第二套 reset 通道。
- 权威引导读（`bootstrapProject`）是最后兜底：缺省/返回 null/失败一律 fail-fast，不得以空壳投影冒充确认完成；常规增量必须保持 `bootstrapReads=0`。

## 9. 传输与续传

- WS/SSE 只做通道：帧格式、心跳、`Last-Event-ID`/`?after=` 由 L1 负责；断线续传=从 cursor 重新 `ReadAfter`，**不得依赖内存队列补发**。
- 游标优先级（header vs query）必须由各 transport 显式声明，不设全局默认。
- 单房间/单连接上限属传输策略，必须显式配置，不得以默认值静默丢弃订阅者。

## 10. 已知缺口与待验证项

| 编号 | 类型 | 内容 | 影响 |
| --- | --- | --- | --- |
| G-1 | 已修 | `eventsync.Watermark` 原无 `Revision` 字段 | 2026-12-11 补齐（适配器取 `Canvas.Revision`），四要素可表达 |
| G-2 | 已修 | S2 `Freshness` 原无 authoritative 字段（`observed` 承担但命名否认） | 2026-12-11 改名 `authoritative`；11 例测试 + typecheck 通过 |
| G-3 | 冲突 | `maxPages` 32（防空转）与 canvas 50（工作片）同名不同义 | 迁移时误配即丢进展 |
| G-4 | 缺口 | L1 后端 transport 生产零消费者，canvas 自建 `RealtimeHub` | 两套扇出并存 |
| G-5 | 词汇 | 施工单 §2.2 把 `HeadSeq` 注为 target | 与本文 §2 冲突，已修订 |
| G-6 | 已修 | `ReadAfter` 曾把 `ConfirmedSeq` 回填为请求 cursor | 2026-12-11 更名为 `ClaimedSeq`，注释明确"自称位点，非服务端 ack" |
| G-7 | 已修（W6.5） | 通用引擎把多页合并进批窗口后一次提交，页边界被抹平 | 新增 `commitPerPage`：逐页模式完全不进批窗口，页边界即确认点 |
| G-8 | 已修（W6.5） | `applied === 0` 直接返回、不提交 | 改为批非空即提交（含全 ignored），只有空批跳过 |
| G-9 | 已修（W6.5） | 定时器 flush 抛错形成 unhandled rejection | 新增 `onError` 与 `Freshness.lastError`；`start`/`resume` 路径仍把异常抛给调用方（自动触发方必须显式 catch） |
| G-10 | 已修（W6.6） | 完成页取末事件四要素，与 canvas 现状（取页顶层）不一致 | 完成页改取页顶层四要素，并加"顶层 seq/revision 不得低于末事件与已确认位点"的守卫 |
| G-12 | 已修（W7） | 引擎与域各自取同一把 Web Locks 会自锁死（不可重入） | 新增 `commitLocked` + `locks()` 端口：引擎持锁、域走无锁私有提交路径 |
| G-13 | 已修（W7） | 强制 `log.snapshot()`/`head()` 对 canvas 不可用（适配器不支持 snapshot；页响应已带权威水位） | 两者改可选 + `InitialState` 注入；无 snapshot 且无注入时抛配置错误，不造假基线 |
| G-14 | 已知（W7 遗留） | canvas 迁移后消费端净增约 168 行（删 226 / 增 382，含注释 98） | 新增为域适配器与证据注释；如需净减须另立工序把适配器下沉为独立模块 |
| G-11 | 已修（W6.6） | 零事件页权威超前时静默不提交 | 新增 `EventSyncPageInconsistentError`（不提交、不推进）；`headSeq < after` 的陈旧页仍静默不收口 |
| V-1 | 已验证安全 | 事件行查询不带 epoch 过滤，但主键 `(canvas_id, sequence)` + 换代不归零 ⇒ 只可能命中更晚的行 | 2026-12-11 结案；epoch 门禁防的是旧客户端读新世代事件；测试 `TestBaseline_RestoreVersionRotatesEpochKeepingEventSequenceMonotonic` 已通过 |
| V-2 | **已验证安全**（2026-12-11 结案） | 前端 `eventId` 不上线是否影响跨端去重 | 不影响。后端 HTTP DTO 结构上无 `eventId`（`events_public.go:65-82`）；前端 canvas 路径**从不使用** `eventId` 去重——引擎全文只在 `EventSyncBlockedError` 文案里读它（`factory.ts:31`），纯诊断；`DedupWindow` 的唯一宿主 `createEventBusClient` 在 `web/src` 内**零调用点**。跨端去重靠"已提交水位 `eventSeq`"：续传起点取持久检查点 `seq`（`canvas-event-consumer.ts:867`），服务端谓词 `sequence > after` 且 `ORDER BY sequence ASC`（`canvas_commands.go:128-132`）。`eventSeq` 在同一画布内由主键 `(canvas_id, sequence)` 保证唯一、换代不归零（`document_commit.go:372-437`），故"两个事件算出同一 `eventId`"不可能。**文档措辞更正**：§3/§10 原称 `eventId` 为"本地 tiebreaker"，实际既不比较也不使用，应称"诊断标签" |
| V-3 | **已验证安全**（2026-12-11 结案，带前瞻条件） | 事件表保留/清理窗口是否存在 | 当前**零清理**：`canvas_command_events` 无任何 DELETE 路径，删画布也不级联删事件（`repository_assets_canvases.go:203-262` 无该表引用），无定时清理循环（对照组：平台事件 7 天、邮件日志 90 天都有清理，canvas 事件没有）。故 `EarliestSeq` 恒等于首行 seq，`missingOrStale` 现状不可达。**安全性的前提是"只做前缀清理"**：前缀式清理（删最旧 N 行）时 `firstRowSeq > after+1` 仍成立，正确报 gap；但**按 `created_at` 做中段清理会漏报**——`PageHasGap` 只校验首行（`classify.go:26-31`），若 `after=4` 而存活行为 `5,7,8`（缺 6），`firstRowSeq=5` 不满足 `> after+1`，seq 6 被静默跳过。将来引入清理窗口前必须先升级 `PageHasGap`（增加行数/连续性校验） |
| V-4 | **已验证安全**（2026-12-11 结案） | `EventCursor.eventId` 在回传路径被丢弃后，重放是否仍幂等 | 幂等不依赖 `eventId`，由四重保证：①`applyCanvasChangeSet` 是纯函数、不改入参，upsert 按 id 整体替换、`delete` 对不存在 id 是幂等空操作且仍计已消费（`canvas-changes.ts:129-165`）；②`confirmed` 只经 `mergeCursorMax` 单调推进，`pump` 在 `compareCursor(next, after) <= 0` 时保守退出不二次应用（`factory.ts:495-500`）；③跨标签重复由锁内 CAS 拒绝（`canvas-event-consumer.ts:412-415`）；④`contentChanged` 由内容哈希比对，重放同内容不重跑安装缝（`adapter.ts:190`）。**两处非严格幂等（可观测性层面，不影响投影正确性）**：`ignoredOrderTotal` 是诊断累加器，真重复投递会重复计数；`onSelfAck` 是"每次提交恰一次"而非全局恰一次，重复投递会再触发，但落点 `scheduleRemoteUserDataSync()` 有 `syncPromise` 去重与 `syncTimer` 重置，实际合并 |

## 11. 准入判据（防止第四套）

一个能力要进 L0–L2，必须满足其一，否则留在 L4：

1. **已 ≥2 个真实消费者需要**（不是"预计会有"）。
2. **是传输/回放的固有不变式**（如"缺口必须 reset"）。
3. **是跨域同构的执行协议**（锁、提交、重试、确认顺序）：即使当前只有 1 个消费者，也**不得**在域内复制一份——协议不一致比代码重复贵得多，且不会有人在复制时同步两边。

反向规则（2026-12-11 用户裁决）：消费端遇到通用层表达不了的需求时，**先判断"这是领域语义还是协议缺口"**。

| 类型 | 判据 | 归属 |
| --- | --- | --- |
| 领域语义 | 节点含义、草稿保护谓词、变更集内容、哪些字段算"数据承载" | 留 L4 |
| 协议缺口 | gap 判定、锁内提交与 CAS、部分应用不得确认、重试幂等 | **回流 L2**，扩展通用层 |

已登记的回流点（均由"消费端自造"改为"扩展通用层"；①–③ 为 2026-12-11 晚裁决，④–⑥ 为 W7 前置实测发现的缺口）：

1. **gap 判定** → `eventsync.PageHasGap`（工序 W3，替代 commands 与适配器各自内联）。
2. **提交协议** → `commit` 端口替代裸 `persist`：引擎负责"锁内 CAS + 两键原子写 + 失败不推进"。
3. **部分应用分类** → `reduce` 返回 `blocked / ignored`，引擎强制"存在 blocked 即不得确认"（D2-24 的通用化）。
4. **逐页提交** → 页边界即确认点，引擎在每个页尾提交该页，批窗口只合并同页内事件（G-7）。
5. **全 ignored 批推进确认** → `ignored` 是"可安全消费"，不是"无需确认"；只有空批才跳过提交（G-8）。
6. **失败可观测** → `blocked`/提交异常必须能从触发路径抛出；调度器路径不得静默、不得形成未处理拒绝（G-9）。
7. **SSE 续传游标来源** → `SSESubscribeRequest.cursorFrom`（工序 W8，已完成）：transport 原先只从帧 `id:` 推进游标，而权威游标在 JSON 载荷 `seq` 里，导致三个消费者各自重写 URL 与 header。游标来源是传输契约，不是域语义。落地形态：`cursorFrom?(message) => string | undefined`，返回 `undefined`/空串即不推进；另加 `advanceCursor` 保证数字游标只前进，迟到或重复的序号不得让重连重放已消费的帧。**一处已知报文变化（已裁决接受）**：`task-center` 原先主动剥离 `Last-Event-ID`，改由 transport 单点注入后该 header 会与 `?after=` 同时出现且同源同值；后端 `taskTextEventCursor` 对两者取较大值，故游标结果等价。若日后要恢复"只发 query"，必须在 transport 加载体选择开关——但那会让游标载体重新分叉，与单点化目标冲突，故不做。
8. **SSE 帧与游标合并** → `eventbus/frame`（工序 W9，已完成）：`CursorMergePolicy` 枚举注释早已写明"两个既有生产者互相矛盾"，但两个生产者都没用它；帧拼接与心跳字面量各手写三份。落地形态：`frame.ReadMaxNumericCursor` / `frame.ReadHeaderFirstNumericCursor` 成为 `?after=` 与 `Last-Event-ID` 的唯一读取点（策略显式、非法即 `ErrNumericCursorRequired`，不再有"静默变 0"的路径），`frame.WriteJSON` / `WriteJSONSequence` 成为 JSON 帧的唯一拼接口，`NumericCursor`（非正数省略 id 行）与 `SequenceCursor`（必写 id 行，wake 事件用）显式区分两种既有语义；`transport.ParseCursor` 改为委托，消除第三份读取实现。删除物：`taskTextEventCursor` 函数体、`firstAgentCursor` 整函数、`writeTaskTextSSE`、`writeAgentSSE`、`agentWakeSSE.write` 手写拼接与 `agentWakeSSE.flush`（deadline 统一归 `SSEWriter.withWriteDeadline`），净减 63 行。**刻意保留的语义**：`agent.go` 心跳失败仍不中断流（原 `_, _ =` 语义），未借重构收紧。

9. **Agent 事件游标判定** → `lib/agent/agent-event-cursor`（工序 W11，已完成）：W8 只收走了游标**载体**，两个 Agent 客户端仍各持一份"哪一帧可以推进游标"的判定，且口径相反（`services/api/agent.ts` 白名单、`sdk/agent/client.ts` 黑名单）。今天等价，将来新增带 `seq` 的帧就会漂移。落地形态：`agentEventFrame` 纯函数返回 `{event, seq}` 供 `onMessage` 复用（避免二次解析），`agentEventCursor` 包一层文本解析供 `cursorFrom` 用；**采用白名单**，即只有 `agent_event` 能推进。删除物：两处 `cursorFrom` 的 `JSON.parse` + 三重校验、两处 `onMessage` 的同口径判定。**这是判据 3 的典型例子**——即使只有 2 个消费者，协议不一致的代价也高于重复本身，且复制时不会有人同步两边。

附加要求：新增能力必须同时给出"它将删除哪段既有实现"。只增不删的抽象一律拒绝。

### 11.1 明确不接入的能力（附理由，2026-12-11 核查）

以下设施"零生产消费者"是**已知且可接受**的状态，不得以"接线"为名强行接入：

| 设施 | 生产消费者 | 不接入的理由 |
| --- | --- | --- |
| `backend/internal/eventbus/bus`（MemoryBus / RedisFanout / ReplayWindow / DedupWindow） | **0**（全部调用点在 `*_test.go` 与 `facade.go` 薄转发） | `ReplayWindow` 是**进程内**内存态，多实例部署下接入反而产生错误的"我这里有历史"判断。要接必须先有"多实例 + 跨实例扇出"这个真实前提，当前是单进程 + canvas 自建 hub |
| `backend/internal/eventbus/transport`（`SSEHandler` / `ServeWS`） | **0** | 它的数据模型是"订阅 bus 并转发"，而现有 SSE 端点全部是"从 DB/service 拉增量"。整体替换等于重写数据源。**只换帧层（`frame`），不换 transport** |
| 前端 `createEventBusClient` / `createLocalBus` / `createEpochGuard` | **0** | 与 `createSSETransport` 不是同一层：后者是"一个连接"，前者是"多 scope 多类型订阅 + 去重 + 游标聚合"。现有 4 个消费者都是单 scope 单类型，接入只增加一层映射 |
| `web/src/lib/event-sync`（`createEventSync`） | **1**（canvas） | 按 §11 判据 3 这**是正常状态**，不是缺口。反向也不成立：不得为凑够 2 个消费者硬接。`sdk/agent/client.ts` 与 `services/api/agent.ts` 形状相近但属纯读流、无本地状态 CAS，进 L2 只能复用 cursor 与完成页判定，进不了 commit |
| `backend/internal/canvas/realtime.go`（`RealtimeHub`，334 行） | 自有 | 约六成是 presence 状态机（光标 / 拖拽 / agent presence），L1 只有 pub/sub + replay，没有 presence 语义。这是"presence 属领域、扇出属传输"的契约切分，属新工序，不是接线活 |

**`eventbus/frame` 的两处伪消费者**（2026-12-11 更正）：`handler/drama_routes.go:57` 与 `handler/ecommerce_skill_catalog_routes.go:37` 是 `Content-Type: application/zip` 下载路径，只借 `NewSSEWriter(...).Flush()` 当 flusher，与 SSE 无关。真正写 SSE 帧的 handler 只有 `relay_sse.go`。统计帧层消费者时不得把这两处计入。

**W9 之后 `frame` 的真实消费者**（2026-12-11 晚，净增后复核）：`relay_sse.go`（上游 SSE 转发）、`routes.go`（任务文本流）、`agent.go`（Agent 运行事件流）、`agent_wake_stream.go`（Worker 唤醒流），共 4 处，全部经 `WriteJSON`/`WriteJSONSequence`/`WriteHeartbeat`。这印证了 §11.1 的裁决方向是对的：**该接的是帧层，不是 transport 层**——`transport.SSEHandler` 至今仍是 0 消费者，且不该接。

**一处 W9 漏网（2026-12-11 晚用 AST 原型发现）**：`handler/ecommerce_agent_stream_routes.go:46,67` 仍手写 `"data: %s\n\n"`、私有心跳文案 `": preparing\n\n"` 与 `c.Writer.Flush()`，是第 5 个 SSE 生产者，W9 的"4 处"未覆盖它。同时 `handler/routes.go:235` 的开场提示帧 `": connected\n\n"` 也仍是手写——`frame` 目前只有固定文案的 `WriteHeartbeat`，缺通用注释帧入口。这两处应作为后续小工序收口（补 `frame.WriteComment` 后一并接入），不计入当前"4 处已接"的结论。经验与守卫可行性见 `capability-layering-and-wiring-lessons-2026-12-11.md` §8.2.1。

**一条反向教训（W9 实测）**：抽帧层时最容易顺手"统一"掉的是各端点的**写失败语义**——`writeTaskTextSSE` 静默丢弃、`writeAgentSSE` 返回 error、`agentWakeSSE.write` 写成功才推进游标，三者本来就不同。W9 的做法是把**字节布局**统一、把**失败语义**留在调用点（`agent.go` 心跳失败仍不中断流），而不是统一成一种。凡"统一"会改变控制流的地方，都不属于帧层职责。

## 12. 文档权威顺序

| 主题 | 权威文档 |
| --- | --- |
| 水位词汇、Cursor 编码、四态、世代规则、准入判据 | **本文** |
| canvas 消费编排细节（R1–R6 配对、三谓词、ACK 双通道） | `canvas-frontend-event-consumption.md` |
| 施工批次与写集 | `eventsync-unified-module-施工单-2026-12-11.md` |
| 总线边界与红线 | `universal-event-bus-module-proposal.md`、`topic-f-eventbus-construction-and-parallel-plan-2026-12-08.md` |
| 分层子包建设 | `eventbus-layered-subpackages-construction-plan-2026-12-08.md` |
| 公共读面 HTTP 契约 | `canvas-command-events-public-read.md` |
