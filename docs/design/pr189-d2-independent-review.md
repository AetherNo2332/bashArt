# PR189 D0–D2 施工状态与 D2 独立复审

> 复审日期：2026-12-06。审查人：协调 Codex 主会话。
> **D2 结论：BLOCKED，P0=0，P1=7，P2=3。**
> 本文记录精确版本的历史复审结论。修复提交的存在不等于修复复核通过；后续复核另记版本、证据和裁定，不追溯改写本轮 findings。

## 1. 当前交付范围与入口

本次交付承接原仓库 PR189 的 D0–D2，在 bashArt 的 Draft PR #3 中审阅。用户已要求先创建 Draft，并将施工与复审文档纳入该 PR；该上传时点调整登记在[施工合同](pr189-implementation-contract.md) §11 R16。

| 阶段 | 当前状态 | 坐标与边界 |
| --- | --- | --- |
| D0：合同、术语与历史状态 | 历史独立复审 PASS | 收口提交 `17b8b7553defafb3b6909d3f5020f924326842f4`；保留原 Claude Code 复审署名与证据 |
| D1：公共事件读面 | 历史独立复审 PASS | 收口提交 `00bcbb6726dc2fdb37ff8bc36ee3f221f1c30d87`；本轮未重做 D1 审查 |
| D2：前端编辑与事件消费 | 整阶段独立复审 BLOCKED，实施方修复中 | 本轮审查版本为 `3135bf6929c39c71058db0b387a34611e09f1944` |
| D3–D5 | 暂停，未实施 | 不继续通用总线抽取、跨域传输迁移或性能阶段；等待后续指令 |
| PR 收尾 | Draft 已创建，最终验收未完成 | VERSION、CHANGELOG、最终精确版本 full 和 CI 结果仍须完成 |

设计与规划入口：

- [施工合同及裁决登记](pr189-implementation-contract.md)
- [D1 公共事件读面](canvas-command-events-public-read.md)
- [D2 前端消费与编辑保护](canvas-frontend-event-consumption.md)
- [PR189 性能侦察](canvas-perf-opportunities-recon.md)
- [通用事件总线提案](universal-event-bus-module-proposal.md)

PR185 的能力收拢方向继续约束本次施工：HTTP/WS 复用既有实现；水位、ACK、配对与草稿保护留在 canvas 域；应用装配和浏览器锁不归通用 eventbus。通用事件层后续只抽取实际链路中的传输能力，不新造第二真相源或发布路径。

## 2. 审查坐标与方法

| 项目 | 精确值 |
| --- | --- |
| 分支 | `codex/pr189-implementation-r4` |
| PR 目标 main 基线 | `6a19bbe6a31d24ab56f75b7bada559a4d99f4005` |
| 本轮 D2 审查 base | `00bcbb6726dc2fdb37ff8bc36ee3f221f1c30d87` |
| 本轮 D2 审查 head | `3135bf6929c39c71058db0b387a34611e09f1944` |
| 审查时状态 | HEAD 相符，工作树 clean |
| 独立复审负责人 | 协调 Codex；自 D2 起按合同 R14 接任 |

本轮读取精确提交源码、差异、合同、设计和隔离 VM 原始证据交叉核查。审查人未修改实施源码，未连接服务器，未在本机运行测试或构建，也未重复执行已有 VM 测试。

下文所有源码行号均对应 `3135bf69`，不是后续修复工作树的活动行号。P1 的触发过程属于源码可追溯的静态反例，未声称本审查人已在 VM 实跑；实施方须在修复批次补入对应场景。

本文为原始独立复审产物的仓库版，保留技术结论、反例和验收要求，移除本机绝对路径、机器连接信息及协作会话标识。原始日志留存在隔离测试与协调证据归档中，不向仓库提交日志、凭据或运行环境配置。

## 3. 已核实的运行证据

核验批次为 `d2-close-fix`。已核对 summary、版本记录、各命令退出码、A1–A4 原始日志、B 接线 JSON/TIMELINE，以及 install/typecheck/build 输出。

| 项目 | 原始结果 | 证据边界 |
| --- | --- | --- |
| A1 | 88 pass / 0 fail，exit 0 | consumer 69、apply 12、events API 7 |
| A2 | 30 pass / 0 fail，exit 0 | convergence 16、recovery 14 |
| A3 | 67 pass / 0 fail，exit 0 | sync-progress 61、core-recheck 6 |
| A4 | 20 pass / 0 fail，exit 0 | agent-canvas-realtime、canvas-sync-rebase、canvas-persistence-loss |
| install / typecheck / build | 退出码均为 0 | 构建有既有分块大小和动态导入提示，没有构建失败 |
| B wiring | exit 0，13 pass / 0 fail / 0 blocked | 真实隔离后端、HTTP/WS/consumer；替换 storage、locks、session、journal、acceptProjection |

实际运行专项合计 **205 pass / 0 fail**。被测前端 HEAD 与审查版本一致；真实接线后端构建为 `f141a5d3`，D2 未修改后端生产代码。

`events.reconstruct_vs_get` 严格哈希包含 createdAt 且一致；notify_install、配对键和 reload 有对应通过输出。这些结果证明其实际调度范围内的行为，不能证明真实页面完整安装、等待锁期间的身份隔离或成功 bootstrap 全链。

“无 SKIP”仅表示已调度项目未跳过。页面安装两个测试文件未进入既有批次，详见 P2-D2-09。

## 4. P1-D2-01：锁与存储 scope 不一致，排队任务取消不完整

**位置：**`web/src/services/canvas-event-consumer.ts:591-594`，同文件 `325-326`、`535-547`、`575-581`、`912-937`。

`commit()` 捕获 scope 并请求对应锁，锁回调却经 `persistentKeyValue(scopeOf)` 再次读取当前活动 scope。等待锁期间的身份变化未在首次持久写之前被拦截。

触发反例：

1. A 账号首次恢复，expected 为 `{generation:0, identity:""}`，已计算出 A 的投影。
2. 提交等待 A 的锁；期间切换到 B 并 dispose 旧消费。
3. 锁获批后回调读取 B 的存储；B 的空检查点也满足该 expected。
4. 基线先写入 B，随后 `runSeam` 才发现旧代次。即使后续检查点写入被阻止，B 的磁盘已残留 A 内容，且写入未持 B 的锁。

零变化页没有 `runSeam`，不能依赖缝内守卫。load 中提升 previous 的路径也须审计同类异步边界。

另一个取消缺口位于 `689-695`：已排入 serialize 的 notify 任务执行前不检查原 context 是否 disposed，`708-712` 可为已注销任务重新创建上下文。

**修复与验收：**锁名和全部存储访问绑定同一捕获 scope；授锁及锁内异步读取后、任何首次写之前重验任务有效性。用真实 pairStore 和延迟授锁场景验证切账号、同 scope 退订和 dispose 后两套磁盘键、store、确认水位及 journal 零污染；另测真实保存 tail 排队后取消，不仅测 fetch 的 AbortSignal。

## 5. P1-D2-02：整个数组保护可能把远端新增反写为删除

**位置：**`web/src/pages/canvas/install-canvas-projection-event.ts:69-85`；`web/src/pages/canvas/use-canvas-project-lifecycle.ts:301-329`、`432-442`。

`choose()` 在 editor 与 previous 的整个字段不同时保留整个 editor 数组，同时 observed 改成完整远端 projection，没有区分本地修改 A 与远端新增 B。

反例：previous 为 `[A]`，debounce 窗口内用户只改 A，editor 为 `[A_local]`；远端新增 B 后 project 为 `[A,B]`。安装器保留 `[A_local]`，却将 observed 记为 `[A,B]`。真实页面 effect 随后回写缺少 B 的数组，保存层可能以含 B 的权威基线将其解释为本地删除。

远端修改另一个已有节点、新增连接或聊天条目存在同类风险。页面初始投影中的时间戳或运行态差异，也可能在没有用户编辑时把整个集合误判为 dirty。

**修复与验收：**保护实际未确认操作或字段，完整安装不相交的远端变化；业务冲突由服务端裁决，不另造前端业务合并引擎。挂载生产 lifecycle 和安装接线，验证本地改 A 与远端增改 B、连接、聊天条目交错，经历 React、真实 updateProject 及保存后两侧内容均保留。只测 helper 返回值不足以验收。

## 6. P1-D2-03：旧 previous 可覆盖等待期间的新编辑

**位置：**`web/src/services/canvas-event-consumer.ts:868-918`、`925-936`；`web/src/services/user-data-sync.ts:518-534`。

consumer 在应用、哈希及等待配对锁之前捕获 `live`，固定为 `projectionInput.previous`。验收缝又 await 一次哈希，之后用旧 previous 判断草稿、构造 storeProject，并按 id 替换当前 store。

共用 remote tail 不会阻止 UI updateProject。反例为 fetch 返回后卡住 Web Lock，用户重命名画布或继续编辑，再放行锁；旧快照构造的 storeProject 覆盖新编辑。即使 journal 已有条目，rebase 的 local 输入仍是旧 previous。旧 `refreshRemoteCanvas` 在 `user-data-sync.ts:602` 有对象未变检查，新接线没有等价保护。

**修复与验收：**安装时读取或核验新鲜本地状态，覆盖最后一个 await 至可见安装之间的窗口。无法安全安装时保草稿并重试，不推进该页完成确认。在锁授予前和缝内 hash await 两处屏障分别执行真实 updateProject，包含标题等页面安装器不代管的字段，核验 store、journal 和最终服务端内容。

## 7. P1-D2-04：首次引导可能跳过安装却完成确认

**位置：**`web/src/services/canvas-event-consumer.ts:819-835`、`908-939`；`web/test/canvas-event-consumer.test.ts:1555-1567`、`1584-1603`。

是否调用 acceptProjection 取决于 `events.length > 0` 且本页重放结果相对 base 发生内容变化。无有效配对时，权威引导 GET 可以已经是最终文档；重放同一事件为幂等，事件页也可能为空。这些路径跳过安装缝，却写入新基线和完成确认。

“重放基没有变化”不能证明编辑面和 acknowledgedProjects 已安装。现有 A′ 用例反而把零事件不执行缝、store 保持任意旧值断言为成功。

反例为仅有本地草稿 A、没有合法配对或内存锚；引导 GET 含远端 A、B。重放幂等或权威 seq=0 后，检查点哈希含 B，store、编辑面和内存权威基线却未通过缝安装；以后的零事件核对仍会跳过。

**修复与验收：**区分首次恢复与后续无变化核对。确认推进以权威基线和编辑面实际安装为前提，保草稿不能替代安装。验证完全无合法基线且存在独立草稿时，真实 GET 后走零事件、幂等事件及引导失败后重试三类路径，远端 B、本地草稿、权威基线、检查点与真实重载均一致。

## 8. P1-D2-05：降级镜像不参与下一工作片加载

**位置：**`web/src/services/canvas-event-consumer.ts:522-532`、`562-586`、`801-819`、`966`。

无锁或存储不可写时，commitMirror 保存会话进度；下一轮 load 始终读取磁盘旧配对或空配对，不读取 degradedMirrors，context.lastCommitted 也未作为起点。因此会话内确认只在单趟循环有效。

历史超过 50 页时，首趟让位后下一趟从旧位点重起，可永久重复前 50 页。默认 limit=200 时超过 10000 条可触发；测试显式 limit=2、120 条事件即可覆盖跨片条件。既有长历史证据仅覆盖持久锁路径。

**修复与验收：**同一有效会话、scope 和 canvas 中读取有效内存配对继续追赶；真实新 JS 上下文才丢失会话进度。无锁及写失败降级分别跨两片完成超过 50 页，记录真实 after 和让位点，核验配对磁盘两键零新增写。不得绕锁写盘或借用 LEGACY 键补救。

## 9. P1-D2-06：status 临时失败阻断低频内容恢复

**位置：**`web/src/services/canvas-event-authority-probe.ts:114-119`；`web/src/pages/canvas/use-canvas-project-lifecycle.ts:391-405`。

周期回调先 await pollStatus，成功后才 beginProbe。启动追平后的最后通知若遗漏，且 status 持续 5xx 或超时、events 仍可读，后续周期都跳过内容核对。启动的一次 probe 无法恢复启动后的遗漏更新。

**修复与验收：**保持 status 的错误、退避及权限/删除处置，使低频内容核对独立于其临时成功；保留 single-flight 和频控，不能每次失败无限触发内容请求。使用生产 probe 入口验证“启动已追平→最后写入零通知→status 持续 503/超时而 events 200→周期后发现并追平”，断言错误可观测、请求分桶正确，另验权限、删除及 stop 不复活。

## 10. P1-D2-07：常规 Agent 内容通知仍走第二条旧链

**位置：**

- `web/src/components/canvas/agent/canvas-agent-adapter.tsx:40-44`
- `web/src/services/agent-canvas-sync.ts:19-28`、`55-58`、`71-75`
- `web/src/services/user-data-sync.ts:468-469`、`558-593`
- D2 设计 `129-135`；施工合同 `157`、`283`

WS 不连接时，canvas_updated、generation_task_created 等普通 SSE 通知仍走 refreshCanvasAfterAgent，触发全量 GET/rebase；director_open、canvas_undone 还有在线特例。新 acceptProjection 对 dirty store 也继续调用旧 rebase。

整合包提出把退役延期，设计 §9 却仍把退役列为 D2 收口步骤。R15 暂停 D3–D5，没有豁免 D2 原有门禁。

**裁定与验收：**不能将全部残留重命名为权威恢复后关闭 BC4。必要登录/reconcile、显式 restore 和一次性迁移可逐项保留；普通 SSE 内容通知收敛到同一事件入口。草稿保护过渡 rebase 给出剩余职责、替代和退出条件的逐调用点表。真实 Agent adapter 在 WS 在线及断连条件下处理普通写通知，常规变化 fullGET=0 且收敛；恢复与迁移单列，不以清空所有函数定义为目的。

此项属于 D2 原合同收口，不要求开工 D3 或另建总线。

## 11. P2-D2-08：新路径未对齐既有文本正文恢复

**位置：**`web/src/services/user-data-sync.ts:371`、`514`、`573`；`web/src/services/canvas-event-consumer.ts:834`、`908`、`980`；`web/src/services/user-data-sync-media.ts:43-61`。

旧打开和刷新使用 restoreRemoteTextNodeContents，新 bootstrap、reset 和实体替换仅 normalize/reference。合法旧文档中 text/markdown 的 content 可能仍为资源 URL，需经 prompt 或资源恢复正文。新路径可能将已恢复正文重新安装为 URL，哈希口径也可能不同。

**修复与验收：**明确传输确认投影与编辑器正文的关系，复用既有能力；验证含 resource storageKey 和 URL content 的引导、reset、已有节点事件更新。若认为生产不可达，须给实际迁移或读面约束证据。

## 12. P2-D2-09：证据映射超过实际执行范围

原整合包将 BC2 写为函数级 4、hook 级 2；实际 hook 文件只有 1 个 test，其小 Harness 未挂生产 lifecycle，也没有 observed、updateProject 与检查点推进完整链。

实施方已明确确认：

- `web/test/canvas-projection-event-install.test.ts` 的 4 个测试未进入既有 VM 批次。
- `web/test/canvas-projection-event-hook.test.tsx` 的 1 个测试未进入既有 VM 批次。
- 两文件没有可回传的既有 batch、HEAD、退出码或运行日志；不能将测试文件存在记为运行通过。

`web/scripts/pr189-d2-real-wiring.ts:646-647`、`682-690` 预置完整权威内存基线和 store，没有执行 bootstrapProject 的成功恢复；`957-984` 只测缺注入的 fail-fast。因此严格 reconstruct 哈希成立，但不能关闭 P1-RW1 的完全无基线、独立草稿、真实引导失败/重试、完整安装重载组合要求。

**补证要求：**修正数量并在修复批次实际运行两文件，回传精确版本、命令、退出码和原始日志；新增生产安装链场景，不能只补跑旧小 Harness。浏览器双标签 UI 未验，双实例假存储互斥证据不得冒充真实 Web Locks 或 UI 验收。

## 13. P2-D2-10：规范正文的存储键与状态冲突

在审查版本中，D2 设计 `21` 行仍使用 LEGACY 旧键作配对基线；`4` 行仍写实现未开工；`39` 行“任何部分无效”又与 `58-60` 行完整页可确认、恢复测试合法停 seq2 的口径冲突。

`1810de0a` 对 R5-A 和历史裁决覆盖标记的修正已认可。其余需统一当前规范，保留历史并明确被替代说明，区分完整已安装页和本页半成品。

**文档跟进：**实施方已在 `891f7b8c08592707598a0730dee1ce8899684eb1` 修改上述三处。本次文档入库已核对该提交仅改设计文档三行，分别修正实现状态、PAIRING 专有键和完整页/半成品措辞。该修订随 Draft 更新提交，不修改本文对 `3135bf69` 的历史审查结论，也不代表 D2 整阶段 PASS。

## 14. 已接受的方向与保留边界

1. BC3 分键所有权方向接受：LEGACY 保持 D1 数组语义；PAIRING 使用独立键、Web Locks/CAS。无 TTL 租约，不为未发布分支增加生产迁移层。具体安全性仍受 P1-D2-01/05 阻塞。
2. A′ 权威引导方向接受：createdAt 来自权威读并进入完整哈希；空壳不能确认完成。首次实际安装与成功恢复证据仍受 P1-D2-04/P2-D2-09 阻塞。
3. BC1 共用 tail 的串行缝主体及既有真实交错证据认可；取消后的排队任务生命周期仍须补齐。
4. BC2 的 source=event、非节点字段入口和 observed 记录已加入，实际编辑保护及页面安装尚未闭合。
5. BC5 生产与测试共用 probe 的方向认可。probeNow 返回当前一趟 promise，不包含收尾补跑；生产当前不依赖该返回值，可登记语义，无需另造调度。status 故障阻断必须修复。
6. 30 秒内容核对、既有 connected/agentActive 轮询节奏、租约独立 tick 与 presence 保留方向可接受，仍以修复后的实际计量为证。
7. 本轮可保留 recreatedEntities 不单独清 undo 栈的现有行为，不扩张产品语义。

## 15. 修复与最终验收清单

本轮 BLOCKED 允许解除评审只读冻结以修复 findings。实施由 OpenCode 及其受控子代理完成，协调 Codex 继续独立复核；不覆盖无关已过分片。

| 要求 | 完成标准 |
| --- | --- |
| 每项 finding | 对应修复提交、生产接线和定向用例；不能只写实施方自评 |
| 运行验证 | 在指定隔离 VM 执行；精确 HEAD、命令、退出码、原始日志和未覆盖项齐备 |
| 已有绿证据 | 按版本对照复用未受影响结果，不机械重复全量 |
| 修复复核 | 冻结新 base/head 和 diff，协调 Codex 明确 PASS/BLOCKED；新代码不沿用旧版本 PASS |
| 最终 full | D2 PASS 后，完成文档、VERSION、CHANGELOG，再对最终精确版本执行统一验证 full |
| D1 遗留补验 | 仅发布失败注入、hub 满队列取消/限流干扰、多实例/HA 逐项给归属和证据；普通 full 绿不能自动覆盖 |
| PR 状态 | 当前保持 Draft；CI 单独核对，不代替 VM 验证或独立复核 |
| 后续阶段 | D3–D5 保持暂停；本轮不合并、不部署、不操作生产 |

用户“先起一个 draft pr”“文档也落地 PR”允许本次草稿快照及文档提前上传，不取消上述验收门禁。后续顺序为：

1. 完成必要修复及隔离 VM 定向验证。
2. 冻结准确版本，独立复核明确 D2 PASS。
3. 保持 D3–D5 暂停，完成本 PR 文档、版本与 CHANGELOG。
4. 最终精确版本在隔离 VM 执行 full，必选项失败或缺失不得作为最终交付上传。
5. 推送最终修复版本，核对实际 CI，再判断是否转 Ready。

后续修复复核须另附逐项处置表及被测版本，不把本文的历史 findings 静默改为已关闭。

## 16. 接管口径（2026-12-06）

后续路线改为“app 拆空 + 模块门面化”并行推进，D2 不再作为所有细节必须逐项清零的独立瀑布阶段。判断标准调整为：

- 会直接造成跨 scope 写入、覆盖用户未确认编辑、首次恢复跳过安装、远端新增被本地数组遮蔽、普通 Agent 通知仍产生全量读的路径，保留过渡防线；
- 锁/存储生命周期、降级镜像、状态轮询容错、ACK/幂等/重试等机制归同步基础设施与 `task` 模块，不继续在 canvas 业务层深化；
- 文本正文恢复归资源/内容能力；测试证据规模按重构期专项验证收敛，不再以既有 205 项矩阵作为每次改动的前置门禁；
- `canvas/commands` 继续保持单一事务/CAS/回执状态机，不按命令族拆公共子包；只有出现消费者集合分离且依赖闭包实际变小的能力，才新增公共子包。

当前分支的过渡处置：

| Finding | 本分支处置 | 最终归属 |
| --- | --- | --- |
| P1-D2-01 | 锁内固定 scope、提交前会话守卫、排队任务 dispose 后不复活 | 通用同步运行时/锁与持久化基础设施 |
| P1-D2-02 | 实体数组按 id 保留本地 delta，并安装不相交远端变化 | canvas 投影适配层；业务冲突仍由服务端裁决 |
| P1-D2-03 | 验收缝与接线层安装前重读最新 store | canvas 适配器 + 通用同步运行时 |
| P1-D2-04 | 无有效配对的首次恢复即使零事件也强制安装一次 | canvas 恢复边界 |
| P1-D2-05 | 同一 JS 上下文读取会话降级镜像续追；跨片长历史证据延期 | 通用同步运行时 |
| P1-D2-06 | 暂不继续修；状态 API 容错随状态/租约能力收口 | platform/sync status |
| P1-D2-07 | 普通 Agent 内容通知改走事件追赶；显式 restore/undo 保留 | 事件传输层 + task 通知 |
| P2-D2-08 | 登记债务，不在本 PR 扩展文本恢复实现 | assets/内容能力 |
| P2-D2-09 | 不追旧证据矩阵，改跑受影响专项并在交付说明记录命令与输出 | 测试策略 |
| P2-D2-10 | 已完成 | — |

因此本文 §1 的 `BLOCKED` 仍是 `3135bf69` 的历史审查结论，不表示接管后的每个细节都继续作为合并门禁；D2 交付以数据安全不变量、受影响专项和相关构建为准，其余债务按下表随模块重构关闭。

本轮接管实际执行的定向验证：`bun test test/canvas-projection-event-install.test.ts test/canvas-projection-event-hook.test.tsx test/canvas-event-consumer.test.ts test/canvas-recovery-evidence.test.ts test/canvas-sync-convergence.test.ts` 为 106 pass / 0 fail；`bun run typecheck` 退出码 0。该结果只覆盖上述专项，不构成 D2 全量或隔离 VM PASS。
