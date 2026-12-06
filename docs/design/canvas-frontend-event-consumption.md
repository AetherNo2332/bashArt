# canvas 前端事件消费与三态同步设计（PR189 D2）

> 日期：2026-12-06
> 状态：**D2 设计定稿，实现未开工，待独立复审**。本文固化 D2（前端编辑与事件消费）的水位模型、消费管道、三态状态机、退场路径与测试义务；实现随 D2 提交复审。
> 基线 commit：`00bcbb6726dc2fdb37ff8bc36ee3f221f1c30d87`（D1 闭合 head，分支 codex/pr189-implementation）。
> 来源：施工合同入库文档 §7/§8-D2、用户统一口径 R-D2-1..R-D2-4（协调轮 2026-12-06，登记于实施会话本地台账）、D1 公共读面设计文档 §4（契约预留）、前端现状侦察证据链（实施会话本地稿，不入库）。
> 纪律：D2 后端零改动（明确边界）；不新造业务真相源/通用业务合并引擎；不复活浏览器侧裁决；排除项沿用施工合同 §7 与入库文档 §5。

## 1. 范围与非目标

**范围**：画布内容同步从"通知特判+轮询全量 GET+三方 rebase"迁移为"D1 公共读面事件消费"——任意写入面通知驱动的目标水位推进、GET events 追赶遍历、变更集白名单应用、三层水位管理、三态编辑保护、代次隔离、内容/租约消费分离、旧三方合并链退场。

**非目标**：通用事件总线抽取（D3）、task/ecommerce 传输迁移（D4）、性能专项（D5）、presence/拖拽/心跳等临时状态（不入持久追赶序列）、公共 Agent SSE/Agent wake/Worker/drama/支付轮询等排除项（合同 §7）、后端任何文件（零改动边界）。

## 2. 三层水位模型（用户口径 R-D2-1）

| 层 | 定义 | 来源 | 推进条件 | 持久化 |
| --- | --- | --- | --- | --- |
| 权威水位 | 服务端时点事实四要素（canvasId/documentEpoch/revision/eventSeq） | 每次事件页响应顶层 | 只读，客户端不推进 | 不持久 |
| 目标水位 | 客户端最新进度提示 | 通知、事件响应、低频核对 | 收到即推进；同 epoch 内 eventSeq 单调；**epoch 变化→目标水位作废，强制走 reset 路径核对** | 内存即可 |
| 确认水位 | 已完整安装的投影进度 | 追赶循环完成点 | 三条件全满足：(a) 页事件按序应用至 `nextCursor==null`（零行≠完成，以权威 eventSeq 核对）；(b) store 投影与本地持久化完成；(c) 编辑面同步完成。任一失败不推进，下次自确认水位重追 | 新持久键（scope 化 localforage，`yingce:` 前缀纪律；键名实现定稿，待复审） |

不变式：确认 ≤ 目标 ≤ 权威（同 epoch）；确认水位四要素**原子整体推进**；通知回调内**零 await、零网络、零 store 写入**（只做目标水位 max 推进+排程）。

## 3. 消费管道

### 3.1 通知入口（去 actor 特判）

任何 `canvas_changed`（frontend/agent/program 任意面）一律=目标水位推进+追赶排程；来源不能成为是否同步的判据（合同 R10）。`invalidate` 与重连（welcome 后 invalidate）=一次保守核对（自确认水位追赶）。兼容窗口：旧导出面（`applyAgentCanvasChange`/`refreshCanvasAfterAgent`）保留至退场步，签名不变。

### 3.2 追赶循环（单飞）

自确认水位起：`after=0` 初始全量投影（不带 epoch）；`after>0` 必带确认 epoch（D1 §3.2 规则）。逐页：代次校验（§7）→ 按 `catchUpState` 分派——`contiguous` 逐事件应用（§4）并沿不透明 `nextCursor` 续页；`epochMismatch/missingOrStale/resetRequired`→reset 路径（§6）；`nextCursor==null` 才推进确认水位至响应顶层四要素。网络失败/中止=保留确认水位退出，由触发点（§8）重试。保护参数（首版，待复审）：单次追赶页数上限 50 页；通知合并批 ~40ms（对齐仓内既有单飞先例）；single-flight 防通知风暴放大。

## 4. 变更集应用纪律（R-D2-1）

- 纯函数 `applyCanvasChangeSet(project, changes)`：五类映射——`entities[]`（key=node:/connection: 前缀路由，delete=按 id 移除，否则 upsert；幂等）、`fields`（同名属性覆盖，delete=置空口径对齐前端 null 语义）、`nodeOrder/connectionOrder`（按序重排，未知 id 忽略并计数防御）、`recreatedEntities`（整体替换而非字段修补；不动 undo 栈，登记待复审）。应用后统一走既有 `normalizeCanvasProject` 管线，**不引入第二套规范化**。
- **只应用服务端合并后的权威 changes**；前端不做二次 diff/收缩/覆盖判断；值语义不明一律走服务端拒绝路径（409/reconcile），不私判（合同 §7-3）。不新建任何业务合并引擎；共存期单点合并只复用既有过渡库（§9 退役对象）。
- 本地未确认编辑与远端投影同点相遇：投影写**确认基线层**，本地 diff 留在 pending 层（三态不混同）；提交与否决由服务端 baseRevision/before 校验裁决。
- R7 登记（待复审判定）：原始 ChangeSet 直接 apply 属过渡口径，退出条件=「消费改为读门面整页投影核对、或水位核对发现投影漂移触发全量校验时收敛」。
- 验证义务：事件 `changes.entities[].value` 与既有全量 GET document 节点/连线 JSON 同构，由 D2 首用例断言；若发现内部标记字段泄漏→回报（当前裁决：公共面包不得出现内部字段；如需剥离属 D2 阻塞项上报，不擅自前端过滤掩盖）。

## 5. 自身 ACK 与重试纪律（R-D2-2）

- 同键事实链：前端 journal `mutationId` → 服务端 `OperationID=req.MutationID`（写面已核实）→ HTTP 回执回显 → 事件 `operationId` → WS 通知 `operationId`。**browser 面写事件的 operationId 即本次 mutationId**，跨通道等值匹配成立。
- 匹配规则：追赶事件 `operationId ∈ 该画布 journal 在飞 mutationId 集合` → 判自身 ACK：journal 走既有成功收尾，**不重复投影计算**（回执路径为准，事件路径只推进水位）；双通道先后到达幂等去重（journal 删除幂等、水位单调）。
- operationId 三形态（browser=mutationId / agent=op / program=`legacy:<rev>:<seq>`）**只做等值比较，绝不解析格式**。
- 多批提交（>500 op 分批、每批换 mutationId）：journal 条目增 `sentMutationIds?: string[]`（可选字段，序列化向后兼容；实现定稿于消费切片，备选=baseRevision 单调近似）。
- 重试不变式：结果未知→**原 mutationId+原请求体**重放或回执复核（不改 id）；仅显式 409（`canvas_field_conflict`）与分批推进允许换 id。

## 6. reset 路径（保留草稿重装；R-D2-2）

触发=响应级或事件内嵌 reset DTO（`{canvasId,documentEpoch,revision,eventSeq,document}`，document 与既有全量 GET 一致）。步骤：①中止在途追赶（确认水位之前的页作废）；②reset document 过既有规范化管线为新确认基线；③有 journal/pending 时草稿保留——以新基线为 remote 走既有过渡单点合并落 store，journal 保留待重放由服务端终裁；无 journal 直接安装；④确认水位切换为 reset DTO 四要素；⑤进度文案迁移。明确不做：reset≠清空创作（合同 §6-13）；reset 期间在途 mutation 照常等回执，拒绝→reconcile 对新基线重放。**journal 恒为草稿源**（裁决 D2-9）。`entity_deleted` 404（R13）：走既有「云端画布已删除」口径，不清草稿、给恢复入口；**前端不得据此发明 403 分支**。

## 7. 代次隔离（R-D2-3）

既有五层守卫全部沿用不新造：sessionEpoch 捕获-比较-throw、账号 scope、订阅 scope 即关、AbortSignal 全程、响应 `canvasId+documentEpoch` 归属校验。**新增六条迟到结果失效审计点**（追赶循环内逐条实现+逐条单测）：①入口捕获 epoch+scope+canvasId 三元组；②每页应用前复查（不等→静默丢弃本页，零写回）；③确认水位写入前复查（防切号后写回新账号基线）；④journal 交互前复查；⑤store 落盘后、全局 progress 写入前复查；⑥切号/切画布 abort=循环退出而非 throw 泄漏。消费入口签名 `consumeCanvasEvents(canvasId, deps)`，deps 全注入（fetcher/now/scope/epochProvider/apply/persist/abortSignal）——迟到失效以「fetch 挂起→切 scope/reset→放行→断言零写回」单测（复用仓内既有 reset/scope 测试模式）。

## 8. 内容/租约分离与触发点（R8；R-D2-3）

**sync-status 消费保留清单**（降频不删机制）：`leases` 消费保留原路；`agentActive` 消费保留原路（其 2s 高频分支对**内容**轮询取消，状态轮询统一 30s，首版参数待复审）；租约 tick/renew/acquire **完全不动**；Agent SSE 合并器机制保留（refresh 出口收敛到统一消费入口）；presence 不动。验收=既有租约/并发行为回归测试保持绿（sync-status 轮询期间内容 GET 计数=0）。

**触发点五类与首版频控**（全部待复审，首版倾向=对齐现有节奏不新增负载）：初始订阅（打开画去皮基线后立即一次追赶，无确认记录=after=0）；WS 重连（一次保守核对）；前台/网络恢复（wake 从"可能全量刷新"改为"排程追赶核对"，每次 1 下）；通知到达（目标水位+排程，single-flight+40ms 级合并）；**低频权威水位核对（常设）**：前台 30s 周期 GET events（after=确认水位）核对权威 eventSeq/revision，落后→追赶，相等→零行完成（零行响应仍含权威水位）；后台暂停+恢复即核对。依据：合同 §6-6/§6-8（校验不可取消；最后一条丢失无跳号可依赖）、R6（真零周期本轮不做）。

## 9. 旧三方合并退场路径（合同 §7-4 门禁）

**退役对象**：`rebaseCanvasLocalEdits` 及其全部调用点、`refreshRemoteCanvas` 无条件全量 GET 路径、pending-skip 粗粒度逻辑、`unbasedProjects` 缺基线重建集（替代完整性以用例证明为前提：确认水位缺位=after=0 初始投影概念覆盖，须过交错矩阵 #5 与既有回归后退役步评审方可删除）。**保留对象**：本地 journal 跨标签页合并（canvas-storage-revision，另一机制）、文本三方合并库（引用面复核后定）、共存期 reset/reconcile 单点合并复用（退役时点同步裁决）、ETag/304 基建（登录基线/reconcile/reset/fallback 仍用；裁决 D2-3）。

**交错矩阵（退役前置门禁，15 例，真实消费链 harness：mock 时钟+mock WS+假服务端，不用桩替代消费逻辑）**：★#1 同节点竞争（草稿不丢+服务端裁决收口+分层不混同）★#2 字段级交错 ★#3 顺序交错 ★#4 删除交错（幂等不复活）★#5 reset 期间有 pending（草稿保留+水位切换+无「已保存」误报）★#6 在途时远端交错更新（journal 键基线不被触碰+他人事件照常）★#7 重试不换 mutationID（重放键恒等+回执复核）★#8 journal 重放与 ACK 匹配竞态（双通道先后一致+恰一次生效）★#9 追赶中切账号（旧代零写回）★#10 WS 断连退避中提交（解耦+重连补齐断连窗口）#11 通知突发合并乱序 #12 分页中途失败（确认水位不越界+完整重追）#13 多批 journal 早期批 ACK（sentMutationIds）#14 viewport-only 不入同步 #15 跨标签页双开回归。

**共存窗口退出条件**=15 例全绿+旧链调用点清零（grep 断言级）；窗口内旧链仅承接登录基线与 reset/reconcile 过渡单点合并。**五步落地顺序**：A 传输与纯函数（零行为切换）→ B 消费编排与三态（旧链原样保留）→ C 页面接线与降频（行为切换点）→ D 交错矩阵与定向证据全绿 → 退役提交（删旧链+导出面收缩+R7 过渡登记收口）。窗口进度进阶段记录，节点向协调者报备。

## 10. 文件切分与接口契约（实现子代理不重叠命名空间）

- **切片 A（传输与纯函数）**：新增 `web/src/services/api/canvas-events.ts`（getCanvasEventPage+DTO 类型严格镜像 D1 §3.3/3.4 json tag；http.get+既有超时惯例）与 `web/src/lib/canvas/canvas-changes.ts`（CanvasChangeSet 类型镜像+applyCanvasChangeSet 纯函数）；测试 `web/test/canvas-events-api.test.ts`、`web/test/canvas-changes-apply.test.ts`。A 不 import services/。
- **切片 B（消费编排，独占 `web/src/services/user-data-sync.ts` 编辑权）**：新增 `web/src/services/canvas-event-consumer.ts`（追赶循环/三层水位/确认水位持久键/三态迁移与不变式/ACK 匹配含 sentMutationIds/reset 处理/deps 注入）；user-data-sync 最小接线（消费循环挂既有串行独占队列，与保存同 tail；导出确认水位读写与 reset 协作点；sessionEpoch 访问方式=B 定稿：窄导出或闭包传入，文件独占消冲突）；**旧链保留不动**；测试 `web/test/canvas-event-consumer.test.ts`。
- **切片 C（接线与降频）**：`use-canvas-project-lifecycle.ts`（poll 回调内容分支摘除/降频、listen 去特判统一触发消费入口、触发点接线）、`canvas-sync-status.tsx`+i18n 目录（三态展示，ci 目录守卫同步）；依赖 B 冻结导出面；C 不改 services/ 与 stores/。
- **切片 D（测试）**：新增 `web/test/canvas-sync-convergence.test.ts`（15 例矩阵）与 `web/test/canvas-recovery-evidence.test.ts`（恢复定向证据+计量断言）；只新增测试文件+所需最小导出，不改生产文件。
- 不重叠不变式：A∩B=∅、B∩C=∅（经导出面耦合、接口冻结先行）、A/B/C∩D=∅（D 只读生产码）。目录归属按仓库 AGENTS §3；新 API 模块自动受 http-ownership 守卫（必须 http.*），无需豁免登记。

## 11. 测试义务与接口映射（用户口径 R-D2-4 为 D2 新增门禁）

**门禁映射**：常规小变化不逐次全量 GET→计量断言；草稿不丢→★#1/★#5+I-1；遗漏可恢复→恢复场景 A/B；ACK 去重→★#7/★#8；代次隔离→#9+审计点单测；内容/租约分离→计数断言+既有回归；交错用例→15 例逐条。

**客户端恢复行为验证（定向证据，D2 内完成，不延后）**：harness 全复用既有 seams（mock 时钟注入、WS 假冒类、adapter 假服务端维护假权威水位）。场景 A（最后一条通知遗漏）：权威水位前进+零通知→虚拟时钟推过核对周期→消费方 GET 发现落后→追赶至 nextCursor=null→断言 ①确认水位四要素==假权威值且持久（重载仍成立）②store 内容与假文档一致 ③**全量 GET 计数=0** ④events GET 计数==预期页数+核对次数 ⑤持久化先于水位推进（时间线断言）。场景 B（半途失败可续追）：确认水位停页边界+完整重追+零行以权威 eventSeq 核对结束。场景 C（换代漂移）：reset 重装+草稿保留+无「已保存」误报。场景 D（通知+核对双活）：single-flight 合并、计数仍守。**S4p 后端侧可用性证据不能替代本节客户端行为验证**（两者证据面互不替代）。

**降频计量方案**：adapter 按 URL+header 分桶计数（fullGET/condGET/eventsGET/statusGET/leasePOST/snapshotGET）；可比条件=固定操作序列（本地保存 1 次+远端小变化 5 次+空闲窗）+虚拟时间窗（T=120s）+同一 harness；**新旧链各跑一遍作对照基线**（不拿旧侦察比例当实测）。示例断言（首版，待复审）：「5 事件+120s 空闲窗：fullGET=0；eventsGET=5（追赶 1+核对 4）；statusGET≤4；leasePOST 与基线一致；旧链同场景 fullGET≥N（实测登记）」。数字进阶段记录供 D5 对照；生产遥测本轮不引入。

**调度与构建纪律**：bun 测试唯一调度入口 `bun run test`（既有条目不得移除；专项直跑 `bun test test/<file>`）；提交前 build（含 tsc）+typecheck+改动文件 prettier；推送前 verify-before-push（affected/full 按既定口径）。浏览器 UI 验证边界：可用真实隔离后端时验证秒开追赶无白屏/同步徽标迁移/双浏览器互写/切账号隔离/断网恢复追平；不可验证时如实登记替代依据（harness 级等价证据+build+单测），不冒充实测。

## 12. 遗留项边界（用户口径原文登记）

publish-only 故障注入、hub 满队列 cancel/限流干扰、多实例/HA=最终批次**明确待验项**；普通 full 全绿**不自动覆盖**这些场景；登记待补验**≠用户已接受 limitation**；R-D2-4 定向证据必须 D2 内完成。恢复场景 A 仅为该故障模式的前端侧模拟，不等同端到端注入验证。

## 13. 裁决登记（D2 系列，来源逐条标注）

| 编号 | 裁决 | 来源 |
| --- | --- | --- |
| D2-1 | 三层水位模型（权威/目标/确认）与原子四要素推进；通知回调零副作用 | R-D2-1；合同 §4-8/§6-1 |
| D2-2 | 六态状态机（synced/pending_local/submitting/catching_up/resetting/conflict）+不变式 I-1~I-4（落 D1 附录待确认项 #7） | 合同 §7-1；R-D2-2 |
| D2-3 | ETag/304 基建保留（登录/reconcile/reset/fallback），常规同步路径不再走 | 实施方裁决（现状核实仍被真实使用） |
| D2-4 | TanStack 库卡片失效=确认水位推进时**节流失效（≥5s 至多 1 次）或仅标 stale**，不逐事件失效 | 实施方裁决（防请求风暴） |
| D2-5 | 大会画布：按事件页批量安装（一页一次 setState）+既有 single-flight；节点级 store 拆分不做（登记 D5） | 实施方裁决（超 D2 范围） |
| D2-6 | 追赶页数上限首版 50 页；超限让位下一触发点（参数待复审） | 实施方裁决（防极端序列） |
| D2-7 | journal 条目增 `sentMutationIds?`（可选、序列化向后兼容）解多批 ACK 匹配；备选 baseRevision 近似 | 实施方裁决（多批边角） |
| D2-8 | operationId 仅等值匹配不解析；「消费端不解析格式」写入复审记录（后端描述为非阻塞预留） | R-D2-2；实施方裁决 |
| D2-9 | reset 草稿源=journal 恒为草稿源；无 journal 直接安装不动本地缓存副本 | 实施方裁决（合同 §6-13） |
| D2-10 | 首版频控=§8 表列参数（前台核对 30s/后台暂停恢复即核对/agentActive 内容分支取消、状态轮询统一 30s）；对齐现有节奏不新增负载，可复审改 | 实施方裁决（用户口径「先降频」+R6 非零周期） |
| D2-11 | 五步落地顺序 A→B→C→D→退役；共存窗口退出=15 例全绿+调用点清零；窗口节点报备协调者 | 合同 §7-4；实施方裁决 |
| D2-12 | unbasedProjects 等旧链职责替代：以交错矩阵用例+既有回归证明后，退役步评审方可删除 | 实施方裁决（防误杀） |
| D2-13 | 值同构验证义务：事件 `changes.entities[].value` 与全量 GET document 节点/连线 JSON 同构=A/B 切片首用例断言；发现内部标记字段泄漏=阻塞上报（不以前端过滤掩盖） | D1 §4-6 卫生口径延伸 |
| D2-14 | D2 后端零改动边界：无新增端点/字段/行为；低频核对复用 events 端点不新增水位端点（D1 §4 末条既有裁决） | D1 设计文档；实施方复核 |
| D2-15 | UI 浏览器验证采用「能验则验+不能验如实登记替代依据」口径；D2 阶段证据主体=bun harness+计量+build/typecheck（VM 分工细则见阶段记录） | AGENTS §8；实施方裁决，协调者备查 |

## 14. 待复审确认清单

1. R7 退出条件登记文句（§4）是否满足合同过渡口径要求；2. 频控首版参数（§8，D2-10）；3. 追赶页数上限 50（D2-6）；4. 确认水位持久键命名（§2）；5. catching_up/resetting 展示文案（§6 状态机表占位）；6. recreatedEntities 处理不动 undo 栈（§4）；7. TanStack 节流失效参数（D2-4）；8. UI 验证边界与 VM 分工细则（D2-15，已按默认口径登记，协调者/用户可否决）；9. 共存窗口节点报备节奏（D2-11）。

## 15. 用户口径映射（R-D2-1..4→本文落点，供审查逐条对照）

| 口径 | 本文落点 | 测试证据钩子 |
| --- | --- | --- |
| R-D2-1 三层水位/权威投影/不造真相源 | §2、§3、§4（应用纪律）、§13 D2-1/D2-14 | 消费者状态机测试（水位不越界/零行核对）；恢复场景 A 断言①③⑤；applyCanvasChangeSet 直测 |
| R-D2-2 三态/ACK/交错不覆盖编辑 | §5、§6、§7 不变式 I-1~I-4、§9（15 例矩阵+退役门禁） | canvas-sync-convergence（真实消费链 harness；★类为退役前置） |
| R-D2-3 代次隔离/内容租约分离 | §7（六审计点+deps 钩子）、§8（保留清单+验收断言） | 迟到响应零写回单测；#9；「status 轮询零内容 GET」计数断言+租约回归 |
| R-D2-4 恢复定向证据+降频计量（D2 内完成） | §11（专节+harness+场景 A-D+计量方案+示例断言）、§12（遗留边界原文） | canvas-recovery-evidence.test；门禁映射表两行直指 |

## 16. 与历史文档关系

本文承接 D1 `canvas-command-events-public-read.md` §4（契约预留：operationId 去重键/双水位区分/reset 保留草稿/代次钩子）并将其全部预留项落地为前端语义；施工依据=施工合同入库文档 §7/§8-D2 行；前端现状证据与逐行锚点存于实施会话本地侦察稿（不入库）。