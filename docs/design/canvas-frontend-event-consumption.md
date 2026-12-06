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

**观察时点限定（设计核对轮修订）**：
- 目标/权威推进取**各来源单调 max()**：新通知可比在途旧响应携带更新的权威值；旧响应到达**不得**把目标水位回退或据其误判落后方向（比较基准永远是"当前已知最新权威值"）。
- **epoch 不按字符串比较**：迟到的旧 epoch 通知不得覆盖已确认的新 epoch。epoch ≠ 当前已知权威 epoch 的通知只触发「需 reset 核对」标记，事实真相以事件响应的服务端裁决为准（客户端不自行解析/排序 epoch 身份）。
- **崩溃一致性次序不变式**：先持久化投影（store flush 落盘完成），**后**写确认水位。崩溃发生在两者之间 → 重载自旧水位重追+幂等重应用修复；合法方向恒为「旧水位+已装投影或补齐中」，**不存在「新水位搭旧投影」**的非法组合（该次序由确认推进条件 (b)→(c) 的先后强制）。

## 3. 消费管道

### 3.1 通知入口（去 actor 特判）

任何 `canvas_changed`（frontend/agent/program 任意面）一律=目标水位推进+追赶排程；来源不能成为是否同步的判据（合同 R10）。`invalidate` 与重连（welcome 后 invalidate）=一次保守核对（自确认水位追赶）。兼容窗口：旧导出面（`applyAgentCanvasChange`/`refreshCanvasAfterAgent`）保留至退场步，签名不变。

### 3.2 追赶循环（单飞）

自确认水位起：`after=0` 初始全量投影（不带 epoch）；`after>0` 必带确认 epoch（D1 §3.2 规则）。逐页：代次校验（§7）→ 按 `catchUpState` 分派——`contiguous` 逐事件应用（§4）；**确认水位按页推进**：单页满足「本页事件已应用+store 持久化完成」即推进确认至该页响应权威 eventSeq 并持久化（每页=服务端事务一致快照点，合法确认位点）；`nextCursor==null`=完成信号→再一次最终权威核对（零行≠完成，以权威 eventSeq 收口）；`epochMismatch/missingOrStale/resetRequired`→reset 路径（§6）。网络失败/中止=已持久确认位点保留，退出；由触发点（§8）或下次通知自该位点续追。

**有界推进保证（设计核对轮修订）**：单次运行页数上限 50=**有界工作片**而非完成条件——让位不丢进展：确认水位逐页持久化，下一次运行（含 >50 页历史、页中失败、页面重载后）自持久确认位点续起；`applyCanvasChangeSet` 幂等兜底重载/重复应用。禁止「仅末页推进+固定自旧确认水位重起」组合（>50 页历史将永久循环读前 50 页——已修订）。证据义务：>50 页续追、页中失败续位点、重载幂等重应用三类用例（§11 矩阵）。

## 4. 变更集应用纪律（R-D2-1）

- 纯函数 `applyCanvasChangeSet(project, changes)`：五类映射——`entities[]`（key=node:/connection: 前缀路由，delete=按 id 移除，否则 upsert；幂等）、`fields`（同名属性覆盖，delete=置空口径对齐前端 null 语义）、`nodeOrder/connectionOrder`（按序重排，未知 id 忽略并计数防御）、`recreatedEntities`（整体替换而非字段修补；不动 undo 栈，登记待复审）。应用后统一走既有 `normalizeCanvasProject` 管线，**不引入第二套规范化**。
- **只应用服务端合并后的权威 changes**；前端不做二次 diff/收缩/覆盖判断；值语义不明一律走服务端拒绝路径（409/reconcile），不私判（合同 §7-3）。不新建任何业务合并引擎；共存期单点合并只复用既有过渡库（§9 退役对象）。
- 本地未确认编辑与远端投影同点相遇：投影写**确认基线层**，本地 diff 留在 pending 层（三态不混同）；提交与否决由服务端 baseRevision/before 校验裁决。
- R7 登记（待复审判定）：原始 ChangeSet 直接 apply 属过渡口径，退出条件=「消费改为读门面整页投影核对、或水位核对发现投影漂移触发全量校验时收敛」。
- 验证义务：事件 `changes.entities[].value` 与既有全量 GET document 节点/连线 JSON 同构，由 D2 首用例断言；若发现内部标记字段泄漏→回报（当前裁决：公共面包不得出现内部字段；如需剥离属 D2 阻塞项上报，不擅自前端过滤掩盖）。

## 5. 自身 ACK 与重试纪律（R-D2-2）

- 同键事实链：前端 journal `mutationId` → 服务端 `OperationID=req.MutationID`（写面已核实）→ HTTP 回执回显 → 事件 `operationId` → WS 通知 `operationId`。**browser 面写事件的 operationId 即本次 mutationId**，跨通道等值匹配成立。
- 匹配规则：追赶事件 `operationId ∈ 该画布 journal 在飞 mutationId 集合` → 判自身 ACK。匹配命中**仅触发该条目的回执侧收尾**；每条 journal 条目的完成=（事件 changes 已应用 或 回执路径投影已完成）且收尾完成；确认水位推进恒以「已应用+已持久」为唯一条件（与回执通道到达无关）。**前提不变式 I-5：不得因 ID 命中跳过尚未安装的变化。**
- **双通道顺序与失败模式（状态机化，设计核对轮新增）**：①回执先到→journal 成功收尾先行；随后事件命中 ACK→**不重复投影**（changes 已经回执路径安装；应用幂等为空操作），水位照安装事实推进；②事件先到→changes 照常应用安装（幂等），随后回执/ACK 命中→journal 收尾（服务端回执复核语义兜底：复核命中服务端已有回执时直接回放结果，不换键不改体）；③回执丢失→事件应用+经事件 ACK 路径收尾；恢复探测走既有回执复核（原 mutationId+原请求体，幂等键零改动）；④多批部分 ACK→按批 `sentMutationIds` 逐批匹配收尾，**单批 ACK 永不清除、跳过其他批次未安装的变化，永不整条清 journal**；收尾粒度=单条目/单批。
- 测试义务（真实消费链，§9 矩阵+§11）：事件先于回执、回执丢失、多批部分 ACK、双通道任意序注入同 operationId→恰一次收尾+水位一致。
- operationId 三形态（browser=mutationId / agent=op / program=`legacy:<rev>:<seq>`）**只做等值比较，绝不解析格式**。
- 多批提交（>500 op 分批、每批换 mutationId）：journal 条目增 `sentMutationIds?: string[]`（可选字段，序列化向后兼容；实现定稿于消费切片，备选=baseRevision 单调近似）。
- 重试不变式：结果未知→**原 mutationId+原请求体**重放或回执复核（不改 id）；仅显式 409（`canvas_field_conflict`）与分批推进允许换 id。

## 6. 状态机、不变式与 reset 路径（R-D2-2）

### 6.1 三个独立数据标志（主状态）与派生展示

`pendingLocal`（store≠确认基线，或 journal 有未发送批——既有 sameCanvasContent/diff 判定）、`inFlight`（journal 已持久+请求已发出，单飞键在飞）、`catchingUp`（目标水位>确认水位，或存在待处理的 reset 核对标记）。三者**不互斥、可同时为真**；展示态是派生投影（优先级：conflict > resetting > submitting > catching_up > pending_local > synced）。**UI 不得以单一展示枚举代替三类数据状态**（用户口径）：一切「已保存/已确认/同步中」展示以数据标志+确认水位推导（I-4）。

### 6.2 六态语义表（进入/退出/失败恢复/派生展示）

| 态 | 进入 | 退出 | 失败恢复 | 展示（派生） |
| --- | --- | --- | --- | --- |
| `synced` | 三标志全假且 store==基线 | 任何编辑→pending_local；任何通知/核对→catching_up | —（不变态） | done「已保存到云端」 |
| `pending_local` | pendingLocal=真 | 提交成功且标志落假→synced；远端事实覆盖同内容→synced | 拒绝→conflict；重放失败按既有自动重试阶梯 | pending「有修改等待保存」 |
| `submitting` | inFlight=真 | 回执/ACK 成功收尾且标志落假（可叠加 pending_local）；显式拒绝→conflict | 结果未知→保持+回执复核（原键原体，§5③） | saving「正在提交」 |
| `catching_up` | catchingUp=真 | 循环完成（nextCursor==null+最终核对通过）→synced/pending_local 叠加；遇 reset 三态→resetting | 网络失败/中止→保留已持久确认位点退出（§3.2），触发点重试 | 「正在同步云端更新」（文案占位待复审） |
| `resetting` | catchUpState∈{epochMismatch,missingOrStale,resetRequired} 或事件内嵌 reset | 重装五步完成（§6.4）→synced/pending_local 叠加 | 失败→既有 hydration/重试阶梯 | 「正在对齐云端画布」 |
| `conflict` | 后端明确拒绝且 reconcile 失败/缺基线/云端已删 | 用户动作（重开画布/重放成功）后按上表迁移 | 保留草稿+恢复副本出口（既有机制） | error + 恢复入口；前端不裁决内容 |

（现状结构映射：acknowledged/verified+持久基线=基线层；pendingCanvasMutations journal=待提交层；syncPromise/单飞=在途层；sessionEpoch/scope=代次守卫——三态标志均由既有结构派生+显式水位字段，不新造平行真值。）

### 6.3 不变式（测试矩阵逐条钉住）

- **I-1** 远端投影安装（追赶施加/reset 重装）**不得静默丢弃** pending_local/submitting 内容：安装写确认基线层，本地 diff 与 journal 原样保留；reset 以草稿保护谓词（§6.5）判定保留路径。
- **I-2** 自身 ACK 只按 operationId 等值匹配；重试不换 mutationID（仅显式拒绝/分批推进例外）。
- **I-3** 在途期间远端交错更新→他人事件照常安装推进，**不触碰**在途 journal 的 mutationId/baseline；baseRevision 冲突交服务端 409 裁决（既有 canvas_concurrent_write/canvas_field_conflict 路径）。
- **I-4** 确认水位只增（同 epoch）；任何「已确认/已保存」展示以确认水位推进为前提。
- **I-5**（设计核对轮新增）ACK 命中仅触发回执侧收尾；changes 的安装与水位推进恒以「已应用+已持久」为准，与回执到达顺序无关（§5 顺序矩阵 ①-④）。

### 6.4 reset 路径（保留草稿重装）

触发=响应级或事件内嵌 reset DTO（`{canvasId,documentEpoch,revision,eventSeq,document}`，document 与既有全量 GET 一致）。步骤：①中止在途追赶（确认水位之前的页作废）；②reset document 过既有规范化管线为新确认基线；③草稿保护谓词为真（§6.5）时保留草稿——以新基线为 remote 走既有过渡单点合并落 store，journal 保留待重放由服务端终裁；否则直接安装；④确认水位切换为 reset DTO 四要素（遵守 §2 崩溃一致性次序：先落投影后写水位）；⑤进度文案迁移。明确不做：reset≠清空创作（合同 §6-13）；reset 期间在途 mutation 照常等回执，拒绝→reconcile 对新基线重放。**journal 恒为草稿源**（裁决 D2-9）。`entity_deleted` 404（R13）：走既有「云端画布已删除」口径，不清草稿、给恢复入口；**前端不得据此发明 403 分支**。

### 6.5 草稿保护谓词与 journal 未落盘窗口（设计核对轮新增）

「存在草稿」判定=**journal 有条目 ∨ store≠确认基线（含 debounce 窗口内尚未写 journal 的编辑，走既有 sameCanvasContent/diff 检测）∨ 在途请求存在**——三者取或，**不得仅以 journal 存在性代理**（编辑到 journal 落盘之间的窗口内 graded 编辑同样受 I-1 保护）。reset 与任何重装路径执行前求值本谓词；为真→§6.4③ 保留路径。崩溃一致性次序见 §2（先持久化投影、后写确认水位；重载恒自旧水位幂等重追）。

## 7. 代次隔离（R-D2-3）

既有五层守卫全部沿用不新造：sessionEpoch 捕获-比较-throw、账号 scope、订阅 scope 即关、AbortSignal 全程、响应 `canvasId+documentEpoch` 归属校验。**新增六条迟到结果失效审计点**（追赶循环内逐条实现+逐条单测）：①入口捕获 epoch+scope+canvasId 三元组；②每页应用前复查（不等→静默丢弃本页，零写回）；③确认水位写入前复查（防切号后写回新账号基线）；④journal 交互前复查；⑤store 落盘后、全局 progress 写入前复查；⑥切号/切画布 abort=循环退出而非 throw 泄漏。消费入口签名 `consumeCanvasEvents(canvasId, deps)`，deps 全注入（fetcher/now/scope/epochProvider/apply/persist/abortSignal）——迟到失效以「fetch 挂起→切 scope/reset→放行→断言零写回」单测（复用仓内既有 reset/scope 测试模式）。

## 8. 内容/租约分离与触发点（R8；R-D2-3）

**sync-status 消费保留清单**（降频不删机制）：`leases` 消费保留原路；`agentActive` 消费保留原路，其驱动的高频轮询**仅摘除内容刷新职责，状态轮询节奏默认维持现状**（connected 2s/非 connected 30s；status 端点轻量且零内容 GET）——状态提示时效性是产品展示资产，「统一 30s」作为备选连同影响分析（agent 活动徽标延迟 2s→30s）单列交复审，**不默认并入内容降频**（设计核对轮修订，§13 D2-10'）；租约 tick/renew/acquire **完全不动**；Agent SSE 合并器机制保留（refresh 出口收敛到统一消费入口）；presence 不动。验收=既有租约/并发行为回归测试保持绿（sync-status 轮询期间内容 GET 计数=0）；agentActive 提示延迟不因本默认变化（若复审判统一 30s，影响登记后另议）。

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

**降频计量方案（设计核对轮修订：公式化断言，不硬钉固定总数）**：adapter 按 URL+header 分桶计数，且**页请求（追赶循环分页）与核对探测请求（周期核对的 after=确认水位单页探测）按调用点/查询形态分桶**，不互相混计。断言以**固定操作序列+虚拟时间窗+上下界公式**表达：记录完整时序（t0 本地保存、t1..t5 各远端变化到达时刻、空闲窗 [T0,T1]，T1−T0=120s 首版）；窗内约束=①`fullGET=0`（硬门禁）；②`eventsGET ∈ [下界, 上界]`——下界=末次远端变化后至少 1 轮发现落后的核对+追赶运行，上界=Σ(各运行页数)+⌊窗长/核对周期⌋ 次核对探测（40ms 合并窗覆盖集中与分散两种到达模式，**不把分散到达硬钉为固定跑动次数**）；③`statusGET ≤ ⌈窗长/状态轮询周期⌉`；④`leasePOST=基线`；⑤新旧链同场景对照（旧链 fullGET≥N 实测登记，不拿旧侦察比例当实测）。**接线纪律：真实消费模块+真实调度入口（run-tests 同构）+真实 store/journal seams，mock 仅限外部边界（HTTP adapter/WS 帧/时钟）**。**证据范围三分**：虚拟时钟窗=调度与计数逻辑证据；真实后端定向场景（隔离 VM 实连组件/接线级）=D2 必做（D2-15'）；浏览器 UI=独立证据类（可行则验，不可行如实登记缺口与替代依据）。数字进阶段记录供 D5 对照；生产遥测本轮不引入。

**调度与构建纪律**：bun 测试唯一调度入口 `bun run test`（既有条目不得移除；专项直跑 `bun test test/<file>`）；提交前 build（含 tsc）+typecheck+改动文件 prettier；推送前 verify-before-push（affected/full 按既定口径）。浏览器 UI 验证边界：可用真实隔离后端时验证秒开追赶无白屏/同步徽标迁移/双浏览器互写/切账号隔离/断网恢复追平；不可验证时如实登记替代依据（harness 级等价证据+build+单测），不冒充实测。

## 12. 遗留项边界（用户口径原文登记）

publish-only 故障注入、hub 满队列 cancel/限流干扰、多实例/HA=最终批次**明确待验项**；普通 full 全绿**不自动覆盖**这些场景；登记待补验**≠用户已接受 limitation**；R-D2-4 定向证据必须 D2 内完成。恢复场景 A 仅为该故障模式的前端侧模拟，不等同端到端注入验证。

## 13. 裁决登记（D2 系列，来源逐条标注）

| 编号 | 裁决 | 来源 |
| --- | --- | --- |
| D2-1 | 三层水位模型（权威/目标/确认）与原子四要素推进；通知回调零副作用 | R-D2-1；合同 §4-8/§6-1 |
| D2-2 | 三个独立数据标志（pendingLocal/inFlight/catchingUp，不互斥可同真）+派生展示六态（synced/pending_local/submitting/catching_up/resetting/conflict，§6.1-6.2 全表）+不变式 I-1~I-5（§6.3；落 D1 附录待确认项 #7） | 合同 §7-1；R-D2-2；设计核对轮 m-a548b32ee9bf 第 1 点 |
| D2-3 | ETag/304 基建保留（登录/reconcile/reset/fallback），常规同步路径不再走 | 实施方裁决（现状核实仍被真实使用） |
| D2-4 | TanStack 库卡片失效=确认水位推进时**节流失效（≥5s 至多 1 次）或仅标 stale**，不逐事件失效 | 实施方裁决（防请求风暴） |
| D2-5 | 大会画布：按事件页批量安装（一页一次 setState）+既有 single-flight；节点级 store 拆分不做（登记 D5） | 实施方裁决（超 D2 范围） |
| D2-6 | 追赶=有界工作片：确认水位**按页推进**（本页应用+持久化完成即推进并持久化），单次运行页数上限 50=工作片而非完成条件；让位不丢进展，续跑恒自持久确认位点（杜绝 >50 页历史饥饿循环）；完成以 nextCursor==null+最终权威核对收口（零行≠完成）；幂等重应用兜底重载/重复 | 设计核对轮 m-a548b32ee9bf 第 3 点；实施方修订 |
| D2-7 | journal 条目增 `sentMutationIds?`（可选、序列化向后兼容）解多批 ACK 匹配；备选 baseRevision 近似 | 实施方裁决（多批边角） |
| D2-8 | operationId 仅等值匹配不解析；「消费端不解析格式」写入复审记录（后端描述为非阻塞预留） | R-D2-2；实施方裁决 |
| D2-9 | reset 草稿源=journal 恒为草稿源；无 journal 直接安装不动本地缓存副本 | 实施方裁决（合同 §6-13） |
| D2-10' | 频控拆分表述：**内容**低频核对=前台 30s/后台暂停恢复即核对（默认，对齐现有节奏）；**agentActive 状态轮询=默认维持现状节奏**（connected 2s/非 connected 30s，status 端点零内容 GET）——状态提示时效是产品展示资产，不默认并入内容降频；「统一 30s」备选连同影响分析（agent 徽标延迟）单列交复审（§8、§14-10） | 设计核对轮 m-a548b32ee9bf 附注；实施方修订（替代原 D2-10 的统一 30s 默认） |
| D2-11 | 五步落地顺序 A→B→C→D→退役；共存窗口退出=15 例全绿+调用点清零；窗口节点报备协调者 | 合同 §7-4；实施方裁决 |
| D2-12 | unbasedProjects 等旧链职责替代：以交错矩阵用例+既有回归证明后，退役步评审方可删除 | 实施方裁决（防误杀） |
| D2-13 | 值同构验证义务：事件 `changes.entities[].value` 与全量 GET document 节点/连线 JSON 同构=A/B 切片首用例断言；发现内部标记字段泄漏=阻塞上报（不以前端过滤掩盖） | D1 §4-6 卫生口径延伸 |
| D2-14 | D2 后端零改动边界：无新增端点/字段/行为；低频核对复用 events 端点不新增水位端点（D1 §4 末条既有裁决） | D1 设计文档；实施方复核 |
| D2-15' | 浏览器/UI 验证口径=「能验则验、不能验如实登记」，**不是预先豁免**：隔离后端在 D2 期间可用（VM 隔离实例常驻）→ **真实接线定向场景为 D2 必做证据**（真实后端+真实 WS/HTTP 的组件/接线级脚本，非纯 mock；脚本与原始输出归档）；浏览器级 UI 验证可行则验、不可行记录具体原因与替代证据缺口（§11 证据范围三分） | 设计核对轮 m-a548b32ee9bf 附注；实施方修订（替代原 D2-15 表述） |
| D2-16 | ACK 前提不变式 I-5+双通道顺序矩阵（回执先/事件先/回执丢失/多批部分 ACK）；收尾粒度=单条目/单批；禁止单 ACK 跳过未安装变化或整条清 journal；幂等键与原请求体零改动 | 设计核对轮第 2 点 |
| D2-17 | 确认水位按页推进+崩溃一致性次序不变式（先持久化投影后写水位；崩溃方向恒为旧水位+幂等重追，禁止新水位搭旧投影） | 设计核对轮第 3/4 点 |
| D2-18 | 草稿保护谓词=journal ∨（store≠基线，含 debounce 未落盘窗口）∨ 在途——不得仅以 journal 存在性代理 | 设计核对轮第 4 点 |
| D2-19 | 计量口径=时序记录+页/核对请求分桶+上下界公式断言（不硬钉固定总数）+真实调度接线（mock 仅外部边界）+证据范围三分 | 设计核对轮第 5 点 |
| D2-20 | 水位观察时点限定：目标/权威各来源单调 max()（旧响应不回退）；epoch 不按字符串比较（旧 epoch 迟到通知只触发 reset 核对标记） | 设计核对轮第 3 点 |

## 14. 待复审确认清单

1. R7 退出条件登记文句（§4）是否满足合同过渡口径要求；2. 频控首版参数（§8，D2-10'）；3. 按页推进确认语义与 50 页工作片参数（D2-6/D2-17：每页=服务端事务一致快照点、完成以最终核对收口；证据=…>50 页续追/页中失败/重载幂等三类用例）；4. 确认水位持久键命名（§2）；5. catching_up/resetting 展示文案（§6.2 表占位）；6. recreatedEntities 处理不动 undo 栈（§4）；7. TanStack 节流失效参数（D2-4）；8. UI/浏览器验证细则（D2-15'：真实接线定向场景已列 D2 必做；浏览器级可行性与缺口登记口径，协调者/用户可否决）；9. 共存窗口节点报备节奏（D2-11）；10. agentActive 状态轮询节奏三案（维持现状默认/统一 30s/其他）+影响分析（D2-10'）；11. 计量上下界公式参数（窗长 120s、核对周期 30s、页数上限 50）（D2-19）；12. 三标志并存展示优先级（§6.1：conflict>resetting>submitting>catching_up>pending_local>synced）。

## 15. 用户口径映射（R-D2-1..4→本文落点，供审查逐条对照）

| 口径 | 本文落点 | 测试证据钩子 |
| --- | --- | --- |
| R-D2-1 三层水位/权威投影/不造真相源 | §2、§3、§4（应用纪律）、§13 D2-1/D2-14 | 消费者状态机测试（水位不越界/零行核对）；恢复场景 A 断言①③⑤；applyCanvasChangeSet 直测 |
| R-D2-2 三态/ACK/交错不覆盖编辑 | §5（ACK 前提 I-5+顺序矩阵）、§6.1-6.3（三数据标志/六态全表/I-1~I-5）、§6.4-6.5（reset+草稿保护谓词）、§9（15 例矩阵+退役门禁） | canvas-sync-convergence（真实消费链 harness；★类为退役前置）+双通道顺序四态用例 |
| R-D2-3 代次隔离/内容租约分离 | §7（六审计点+deps 钩子）、§8（保留清单+验收断言） | 迟到响应零写回单测；#9；「status 轮询零内容 GET」计数断言+租约回归 |
| R-D2-4 恢复定向证据+降频计量（D2 内完成） | §11（专节+harness+场景 A-D+公式化计量方案+证据范围三分）、§12（遗留边界原文） | canvas-recovery-evidence.test；真实接线定向场景（D2-15'）；门禁映射表两行直指 |

## 16. 与历史文档关系

本文承接 D1 `canvas-command-events-public-read.md` §4（契约预留：operationId 去重键/双水位区分/reset 保留草稿/代次钩子）并将其全部预留项落地为前端语义；施工依据=施工合同入库文档 §7/§8-D2 行；用户统一口径 R-D2-1..R-D2-4 与遗留项边界（协调轮 2026-12-06，登记于实施会话本地台账）；**D2 设计实读核对修订轮**（协调者 2026-12-06，消息 m-a548b32ee9bf：状态机表补全/ACK 前提/有界续追/草稿谓词与崩溃一致性/计量公式化/agentActive 单列/验证口径非豁免——逐点处置见 §13 D2-2'/6/10'/15' 与 D2-16..20）；前端现状证据与逐行锚点存于实施会话本地侦察稿（不入库）。本轮修订不替代独立复审。**用户裁决（2026-12-06，经协调消息 m-a44d85f1276c 转达，登记于施工合同入库文档 §11 R14）**：自 D2 起各阶段独立复审职责改为协调 Codex 主会话；D0/D1 历史轮的 Claude Code 复审证据与署名原样留存。