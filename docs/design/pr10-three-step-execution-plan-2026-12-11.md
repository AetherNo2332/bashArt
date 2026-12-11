# PR #10 三步分片落地计划

状态：执行中。用户于 2026-12-11 明确指定三步顺序，并要求由唯一 OpenCode 主会话持续推进，禁止中途 `finish_run`。本文件是剩余工作的执行顺序；旧设计和台账保留历史证据，冲突处以用户最新裁决和本文件为准。

## 0. 执行坐标与已完成基点

- 集成树：`D:/DevProjects/bashArt/.waves/pr9-composition-guard`；分支 `codex/composition-guard-wiring`。
- 计划基点：`484570d11`。开工须核验当前 HEAD、工作区与活跃子代理；已有后续提交只核销，不能重做或重置到基点。
- 唯一主控：OpenCode `ses_da00af55bffeniV2t4mN4ovVi3`。旧 B3a/B4 主会话保持冻结；子代理使用 OpenCode 原生 subagent，禁止 Astra。
- Go 模块在仓库根 `backend/` 下，模块名 `yingce/backend`。
- 实测：bootstrap 169 个生产 Go 文件、32,126 物理行；Host 411 个显式 receiver 方法；51 个 step 生产文件；635 个测试文件，其中 601 个 legacy 测试文件；composition allowance 659 条。
- 已有里程碑：internal/app、handler service ratchet、service 对 app 引用均为 0；G5–G8 已生效；B2 首批 17 个候选文件已归位；control mutator 与 retirement/recovery sweeper 已合流，复用既有成果。
- 上述数字是本计划起点，不是固定完成配额。逐片重算；方法统计不含嵌入类型提升的方法。

配套逐文件清单位于 `docs/design/pr10-three-step/`：`production-inventory.csv`、`host-method-inventory.csv`、`test-inventory.csv`、`test-function-inventory.csv`、`snapshot.json`。初始文件已全部分配片号，2,355 个具名 Test 函数已逐一登记；子测试、benchmark、fuzz 与 test helper 由所属源文件一并迁移和补充追溯，不能因未单列而删掉。目标 owner 是施工候选，须在契约冻结前核对。混合文件按符号再细分；同一时间每个文件只能有一个写入者。新发现的文件、闭包和消费点必须补入，不得形成清单外遗留。

## 1. 三步顺序与连续执行规则

1. **第一步：生产职责归位、Agent/session/媒体/画布收口、独立领域装配，销毁 Host。** 对应用户第一处标注，包含原剩余工作 1–3。
2. **第二步：语义命名、文件合并与 B4 测试解耦。** 对应用户第二处标注，包含原剩余工作 4–5。
3. **第三步：集中行为验收、独立复审、版本与文档、本地交付。** 对应用户第三处标注，包含原剩余工作 6。

主控使用如下循环，不以单片报告代替整个任务完成：选择满足依赖的片 → 冻结契约与写集 → 派原生子代理 → 审查并合入 → 串行共享接线及基线收紧 → VM3 授权检查 → 更新清单/日志 → 自动启动下一片。每轮尽量同时派出所有满足零写集重叠的任务；并行上限由 VM3/上下文资源决定，不强行并行共享事务代码。

**禁止主控在任何中间片、步骤一/二退出或仍有验收缺口时调用 `finish_run`、完成整个 run、将总目标标为完成，或以“等继续”停止有条件可做的工作。** 子代理正常返回结果、平台必要的工具等待和上下文压缩不算整个任务完成；压缩前写断点，恢复后接续同一片。该限制针对施工代理的任务结束动作，不修改 bashArt 产品里的同名工具或其业务协议。

真正外部阻塞时，记录证据、需要的最小输入及受影响片号，先继续其他无依赖片；没有任何可推进项时如实报告阻塞，保持总体未完成，不忙等、不伪造成功。不得通过绕过权限或伪造身份保持运行。只有第三步全部退出条件满足后才允许最终结束；用户主动暂停/取消则立即服从。

## 2. 全程约束

- 不 push，不合 PR，不部署或改生产环境；本地提交已授权。最终交付是可审查的本地成品，推送另行获得用户授权。
- 不放宽 G1–G8/O3/untyped_protocol_map/media_boundary，不恢复已删除额度，不增加 stepXX 生产文件；600 行单文件硬限制已取消，不能重新引入。保留函数行数/复杂度及文件数/总行数棘轮。
- 不以改名、any、反射总线、万能 Options、成批捕获原 Host 的闭包、另一个中央 Service/Host 或搬到 internal 的同型单体冒充拆空。Repository/GORM 只在适配实现层；owner 领域端口维持类型和语义边界。
- 账号/owner/tenant、授权、CAS/revision、租约 fencing、事务 scoped repo、幂等、计费/退款、checkpoint、事件序号和 journal、迁移先后与 cleanup 语义保持。不得用默认放行消除循环依赖。
- SSH 前说明隔离验证目标与风险；所有检查在 `192.168.90.200` 下确认的 VM3 隔离工作树执行，先验证 guest 身份与路径，不把宿主机当 guest。不动生产 Compose、容器和数据。
- 第一步和第二步只跑 §7 快检；测试可迁移/补写并由 vet 编译，不执行业务测试，不将编译描述为行为通过。第三步才执行集中业务验收。
- 已有 9 个失败及 P2-B1-VERIFY 等必须逐项保留事实，第三步修复并验收；不得 skip/xfail/删断言或只登记为已知就放行。
- 共享文件仅主控修改：Host/prepare/step17_bootstrap、根 cmd/server 接线、架构契约及所有基线、VERSION/CHANGELOG/pending-test、共用 legacy fixture、go.mod/go.sum、验证调度器、施工文档。子代理只给精确接线 diff。若主控书面独占转授某个非共享文件，须先登记并确保无第二写入者。
- HUD 沟通仅使用真实身份；匿名错误保持不重试、不手写 calls。向主聊天输出回执，由 Codex读取真实 session；不另建协调主会话。

## 3. 第一步：职责归位与 Host 销毁

### S1 当前插入片：对齐远端 PR #10（2026-12-12 排程变更）

本节修订接下来的作业顺序，保留三步总目标。以本地 `b2e431274`、远端 PR head `8dd6e52a4`、共同祖先 `1b05ecacc` 做 `git merge-tree --write-tree --messages --name-only` 预演。两侧各有 224 / 41 个独有提交，18 个同改路径中 11 个需要 Git 人工裁决。PR 的 base 是 `codex/eventbus-layered-plan-pr8`（`75264f398`）；`origin/main` 是既有架构快检比较基准。远端新增内容按完整 PR head 盘点，包括经合并带入的提交。

| 顺序 | 主控执行内容 | 退出证据 |
| --- | --- | --- |
| R0 固定输入 | 记录实际本地、远端 PR head、PR base、公共祖先、在途 worktree 和写集；以当前施工 HEAD 创建隔离集成候选。在途 S1-12-h 可在原子树继续域内实现；与 Agent/canvas、Host 接线、架构守卫及基线交叉的提交排队。主树有新提交时列增量、重新预演。 | 双侧 SHA、写集、完整冲突表和当前 VM3 最近已验证 HEAD。此处的预演产物不是合流提交。 |
| R1 保留双方历史 | 推荐在隔离候选中一次合入完整远端 PR head，保留本地拆解历史与远端真实祖先关系。`cloud_agent_pi_turn.go`、`cloud_agent_preflight.go` 保持本地删除，把远端移除 `WriteHistory` 分派和 undo 结果别名的意图落实到现 owner；`step17_canvas_undo.go` 按远端删除。`cloud_agent_run_control.go` 保留本地 cancel/approval 等归位，仅删除 Agent 画布 undo。 | 三个 modify/delete、一个 run-control 内容冲突逐项关闭。追踪本地 `cloud_agent_pi_recovery.go` 中迁入的 history 调用、`runops/undo_operation_host.go`、Host 字段、工具注册、handler、OpenAPI 与测试；检查纯自动合并及新路径中有无悬空生产入口。 |
| R2 恢复可核验的守卫 | 主控串行裁决其余七个冲突：`AGENTS.md`、架构 README、CLI `main_test.go`、架构 `check_test.go`，以及 `baseline.json`、G5、composition 三份 JSON。保留远端跨版本 target 哨兵/拒绝扩额负例及本地受控 rename/move、函数限制与收紧记录；从合流源码逐条核对额度与消除原因。保留已取消的单文件 600 行硬限制这一裁决。 | 比对两侧额度和历史 moves，禁止取一侧整份覆盖、简单取较大值或重生已解额度。复核自动合并的 `check.go`。每个新增消费者都有契约来源。 |
| R3 验证并恢复排队片 | 复核 manifest 及 golden、可写字段、冲突策略、receipt ACK、水位、低频兜底与审计写入在同一候选上成立。对 18 个同改路径中的 7 个 Git 自动合并路径逐项审核，再检查跨路径迁移；在 VM3 对候选仅跑 §7。远端红 CI 按失败 job 记录原日志与根因，区分远端已有、本地已有、合流引入。 | 两端 commit 均为候选祖先，冲突已清，候选 clean、VM3 快检通过。主树前进则纳入增量并复核最终候选；集成后仅复用与实际 HEAD 匹配的证据。排队片换到新基点，先解 S1-13/J 项目 owner 初始化与 scoped writer，再推进 S1-15/16。 |

R0–R3 共用同一位 OpenCode 主控。子代理可并行审查“退役契约/新 owner 引用”“守卫规则/额度差异”“前后端同步契约”，共享接线和最终裁决由主控负责。按远端删除的功能，将原方法与对应测试映射为“远端契约删除 + 提交/替代覆盖”；仍保留的 mutation 审计、写入新鲜度及普通用户画布能力须各自有覆盖。S2 只重算受影响清单与命名映射，不回写初始快照。S3 在既有 full 中覆盖远端字段白名单、ACK 等值/重连/水位与 Agent undo 退役，记录真实 CI 失败项的本地验收结果。远端失败不计作豁免，快检通过也不关闭业务验收。当前交付的是排程修订；实际分支合流、push、PR 合并、部署状态须分别记录。

### 3.1 串行先决片与 Agent 核心

下表所有路径相对 `backend/`，新包优先扩展既有 owner，不机械为每片新建包。原文件可由多个片先后处理，但不得同时写。

| 片号 | 来源/消费点与工作 | 目标 owner 与交付 | 前置/写集约束 |
| --- | --- | --- | --- |
| S1-00 | 全量盘点 169 文件、411 方法、Host 字段/锁/懒初始化/工厂/闭包与外部消费者；核对已合流 retirement/control/sweep | 建字段与状态所有权表、消费者表、事务/codec/lease 契约及各片完成状态；每个遗留均有片号 | 主控串行；不重复已完成迁移；扫描记录原始路径/receiver/调用点 |
| S1-01 | cloud_agent_runtime/contract/event_payload 的 checkpoint decode/save、事件 journal、兼容投影；ControlMutator codec | 既有 agent/pi/context/runtime 的类型化 codec 与状态持久化能力，保留 legacy/control-only 区分；统一事件与投影真相 | S1-00；共享类型/事务契约先主控冻结；禁止将整个 cloudAgentRuntime 原样搬成新中央对象 |
| S1-02 | cloud_agent_pi_recovery 中 claim/renew/leased run/snapshot；worker recovery API 剩余方法 | agent/pi 及其持久化适配；身份、租约、scope、revision 和恢复接口接到真实消费者 | S1-01 可消费契约；不同于 sweep 已完成项，不能重复迁移 |
| S1-03 | cloud_agent_run_create、cloud_agent.go 创建/holding/admission；父 run supersede、重放、技能冻结 | runlife/pi 创建 owner，持久化与策略分离；删除原 Host 创建链 | S1-01/02；同文件与 S1-11 串行 |
| S1-04 | cloud_agent_pi_model_step、pi_arguments 的模型/工具准入和 compaction、cloud_agent_stream | pi/context/tool owner；模型提交、工具支持、上下文预算/裁剪与错误语义归位 | S1-01/02；pi_arguments 单一 writer，可按符号连续子片 |
| S1-05 | pi_tool_batch、pi_receipt_history 的 tool/control/operation/finish receipt 与历史回放 | pi/sessiontools 与消费侧 canvas adapter；执行、推进和持久化收据有唯一 owner | S1-01/02/04；与其他片争用 receipt_history 时串行；产品 finish_run 行为保持 |
| S1-06 | run_control 的 cancel/approval/interject/permission；Agent 画布 undo 按 R1 退役；recovery/runtime 的终态/cleanup/timeout | runlife + 对应 canvas/runops owner；保留 mutation 审计与写入新鲜度；幂等终止、cleanup、timeout journal | S1-01/02；涉及媒体部分待 S1-08，先划精确符号交界 |

### 3.2 session 与业务适配

| 片号 | 来源/工作 | 目标 owner 与交付 | 前置/可并行性 |
| --- | --- | --- | --- |
| S1-07 | step17_session_*、agent_message/operations/scheduler/memory/wake/worker/workspace/web_search、run_output/conversation | 既有 sessionconversation/sessioncontrol/sessionprincipal/sessionskill/sessionmemory/message 等；工厂与外部 API 窄端口；消除包裹 Host 的 adapter | S1-01契约；与S1-08/09非重叠文件可并行；step17_bootstrap 主控串行 |
| S1-08 | step17_media_*、retirement 后半媒体、recovery 中媒体批/写审批，worker_recovery 后半 canvas/media；generation settle | 通用 Agent 能力留 agent；媒体/画布编排归 canvas/agentadapter/mediaflow/runops；原子 dispatch attachment、checkpoint、batch cleanup 与媒体 runner 归唯一 owner | S1-01/05；混合文件按符号接力，不能和 S1-06 同写 recovery |
| S1-09 | step17_canvas_*、storyboard_*、write_approval、drama_read、business_read、scoped_images，以及 business.go 的具体业务读取/授权 | canvas/project/drama 消费侧 adapter；principal、画布文档/节点/模型/资源访问与工具投影类型化 | S1-00边界契约；与S1-07非交叉部分并行，严守 Agent O3 零业务域依赖 |
| S1-10 | business.go 中 registry/default skills/capabilities/prewarm/memory，prepare.go 中 budget/limits 与兼容投影 | agent 定义/能力目录、context/runtime + 各业务消费端；目录 fail-closed、冻结技能、统一投影；去掉Host回调 | S1-01/07/09；business.go 独占串行，prepare.go 主控 |
| S1-11 | cloud_agent.go/runtime/contract 中未归属残量及 root Agent执行/HTTP调用 | 以真实消费者逐个迁完，不留空壳、未调用owner或平行实现；逐符号清零 cloud_agent_* 残余业务 | S1-02..10；先迁生产调用，再删除旧入口和暂存 shim |

### 3.3 领域装配与进程状态

| 片号 | 来源/工作 | 交付 | 前置/并行 |
| --- | --- | --- | --- |
| S1-12 | task_*/generation_*/provider*/model_access/access*/text*/workflow/timeline/eagle 等运行时与 repo adapter | task/generation/provider 等实际 owner 持久化适配；composeTask/Generation 仅构造与注入；删除转发层和 giant Host getter | S1-00稳定契约；可与S1-13/14互斥文件并行；prepare与共享任务DTO主控 |
| S1-13 | project/drama/creation/canvas/appearance/media/playback 等非 Agent适配 | 归对应 owner；project task/drama/resource晚绑定由确切依赖与初始化图解决；同一repo/事务、同一实例，消除Host闭包 | S1-00；S1-08接口交集先冻结；不可盲目调序制造第二实例 |
| S1-14 | admin/channel/model/settings/identity/resource/storage/finance/payment/support/ecommerce/ark/library/plugin 等剩余文件 | 每个领域独立构造；审计/密钥/存储锁/worker状态归真实owner；领域间仅必要窄能力 | S1-00；按清单分互斥子片，不把几十个域再汇聚为新Service |
| S1-15 | host_0/1/adapter_0/1 + prepare/domain_bootstrap/foundation/entrypoints；cmd/server root消费点 | 进程lifecycle/worker start-drain-stop、dispatcher wake、media runner、storage pending bytes、character锁等逐状态迁移；领域构造按拓扑注入；HTTP/handler/system status直连窄端口 | 主控独占；随S1-02..14完成分批接线；结构体字段逐项删除 |
| S1-16 | 最后Host消费/别名/方法值/函数签名/测试fixture引用；删除type Host与NewHost | 删除中央聚合及所有同型替代；测试受影响时本步先改必要fixture/签名保证编译，详细分组迁移留第二步 | S1-01..15均落地；主控串行；无Host生产引用后再删类型 |

第一步并行波次：S1-00/01契约串行 → S1-02租约/事务先立 → S1-03/04/07及S1-12/13/14中独立写域并行 → S1-05/08/09依契约推进 → S1-06/10/11清残量 → S1-15/16最后销毁。这是依赖约束，不要求某个独立域等待全部Agent文件迁完。每个大文件允许按职责生成 `S1-xx-a/b` 子片；须记录符号白名单与唯一writer，不能静默缩小主片范围。

**第一步退出条件：** 169文件清单中所有业务实现/持久化适配均已归位或删死代码；剩余仅真实构造/注入/lifecycle；Host类型、显式/隐式消费、Host字段与捕获均归零；没有新中央聚合。internal/app等既有零指标保持。文件名合并可留第二步，但不能留下业务“以后再拆”。所有合流片快检通过；业务负例源码/待执行条目明确。未达此条件不能进入第二步冒充生产拆空完成。

## 4. 第二步：命名、合并与 B4 测试解耦

| 片号 | 交付 | 依赖与写集 |
| --- | --- | --- |
| S2-01 | 重新扫描存活 step 文件、符号、测试引用、composition ID；逐项确认纯重命名/归owner/删除，生成精确旧→新表 | 第一步完成；不沿用过期51文件映射复活已删除路径/额度；主控冻结映射 |
| S2-02 | 按职责合并装配文件、删除无语义包装；bootstrap ≤20生产文件/≤2,500物理行，step文件/符号归零 | 主控执行受控rename与G5证据；拆解期只减棘轮，不能靠把原逻辑搬到cmd/server根包逃统计 |
| S2-03 | Agent纯规则/状态机/协议/投影测试迁到agent owner，用最小内存端口stub；逐测试函数保留断言和负例 | test-inventory中Agent组；每个源文件唯一writer；共用fixture由主控拆分 |
| S2-04 | canvas/media/storyboard/project/drama的规则测试迁对应owner，事务/授权/回放覆盖保留 | test-inventory中canvas/content组；可与S2-03/05互斥源文件并行 |
| S2-05 | task/generation/provider/admin/其他领域测试归owner，消除bootstrap全量初始化依赖 | 清单其余非集成组；不能为清测试数量而删除行为断言 |
| S2-06 | bootstrap只留真实装配/跨模块事务/生命周期集成验收；测试函数映射完整、公共fixture解耦、affected映射随包归位 | 主控集成；原635文件逐一标 migrated/retained-integration/deleted-with-evidence，不能笼统“已迁” |
| S2-07 | 全量结构审计、守卫残余额度清除；终态G5锁≤20/2500；检查根cmd/server以及internal无换壳单体 | 主控+独立原生复审；非业务验证仍只§7快检 |

第二步退出条件：命名/文件体量达标；Host仍为零；无step流水号生产文件或标识符（产品文本/历史文档不机械删）；每个原测试函数有目标或有证据的重复删除，集成保留理由逐项明确；没有降低测试覆盖来减少数量；architecture全部通过，当前新测试仍标“编译，未执行”。

## 5. 第三步：集中验收、复审与本地交付

用户此次要求包含最终验收；因此第一/二步退出后按以下步骤运行集中行为验收，无需再次询问是否开始既定验证。真实付费provider调用、生产变更、push/merge不在授权内；默认使用仓库确定性smoke，不用测试替身替代跨进程链路。

| 片号 | 操作与产出 | 退出条件 |
| --- | --- | --- |
| S3-01 | 固定候选HEAD和VM3身份/隔离目录；读取现行验证调度，生成full计划；汇总9个既有失败、P2-B1-VERIFY、兼容投影/AskUserForm/PlanUpdate/shortplay/late-binding等完整债务清单 | 每条待验有测试名/路径/命令、语义和预期结果；历史记录不当作当前通过 |
| S3-02 | VM3运行集中后端全量与计划选中Agent/Web/docs/支付/部署检查；先按计划复用唯一调度入口 | selected任务全部真实执行，无因依赖缺失skip；保留计划、命令、HEAD、UTC时间、exit及原始stdout/stderr |
| S3-03 | VM3隔离PostgreSQL/Redis/worker、确定性模型的真实跨进程smoke；执行§8验收矩阵与迁移回放/负例 | 9失败与所有本次债务修复并真实通过；不能用本地build或happy-path替代 |
| S3-04 | 独立原生审查子代理（不是作者自评）审依赖边界、状态owner、scope/CAS/lease、计费、测试映射和证据；主控修复 | 无未关闭的阻断问题；新增改动先定向验证，影响原full范围则补跑对应任务，最终证据覆盖最终HEAD |
| S3-05 | 主控更新总设计、代码地图/pending-test、VERSION与CHANGELOG；整理本地交付报告与逐条退出勾选 | 未执行/失败不能写通过；版本遵循现有脚本与规则；文档/版本更改后运行所需检查，补齐最终HEAD证据 |
| S3-06 | 全部退出条件交叉核对，交付本地提交坐标、变更/行为/回滚说明、原始日志与复审结论 | 全部满足后才可最终finish_run；无push，无merge，无部署；如需推送只在完成后单独请求授权 |

## 6. 单片执行与回执合同

每片建立记录：`片号/状态/当前base/子代理session/worktree/branch/独占文件与符号/只读依赖/接口消费点/预期实减/精确共享接线/完成commit/验证HEAD/日志/未完成项/下一片`。初始状态为todo；状态只在有证据时转为running→review→integrated→checked；第三步才允许behavior-accepted。合流后更新CSV状态和原→目标路径；不能仅更新聊天。

子代理先验证base与clean，在 `C:/Users/13537/.codex/worktrees/<slice>/bashArt` 隔离施工，只本地提交，不运行本地或VM3测试；返回精确diff、接口变化、语义风险、测试源码覆盖和待主控接线。主控审查合并并统一检查。共享合同改变须先告知所有活跃消费者再接力。

回执必须分别报告：Host显式方法、字段、捕获Host的函数字面量、捕获Host的方法值、bootstrap生产文件与行数、step文件/符号、composition各规则余额、测试迁移/保留数量。对每个指标同时给“本片delta/累计值/口径”，0就写0；原先把函数字面量与方法值混算的旧统计不作绝对基数，S1-00补一次统一口径。

每片失败时先修当前片或撤回自己这一片；不放宽基线继续堆片。回滚使用依赖逆序的本地revert，保留其他人的更改；涉及迁移只用隔离数据副本。不得reset/clean其他工作树，不删除未确认已合流的分支或目录。

## 7. 第一步/第二步 VM3 快检

先在VM3核对同步的是本地合流commit且无脏文件。复用同一最终HEAD已有有效日志，不重复跑。独立片组成一个可审查合流批次后统一执行，别让每个子代理重复跑全库vet/build。

在 `repo/backend`：

```sh
gofmt -l .
go test -p 4 -count=1 ./internal/architecture/... ./cmd/check-architecture-baseline/...
go run ./cmd/check-architecture-baseline --base origin/main
go vet -p 4 ./...
go build -p 4 ./...
```

`gofmt`输出须为空。`git diff --check`、源码/AST清点属于只读结构核对。除上述架构测试外，第一步/第二步不运行业务包或bootstrap测试。测试新增/迁移由vet编译，仅登记待第三步执行。原始日志必须记录真实exit，不用事后补写的PASS标记代替执行输出。

## 8. 第三步命令与行为验收矩阵

先在VM3隔离仓库根执行现行统一入口：

```sh
bun scripts/verify-before-push.mjs --base origin/main --mode full --plan-only
bun scripts/verify-before-push.mjs --base origin/main --mode full --jobs 4
```

`plan-only`仅是计划。执行前检查依赖服务/worker构建/浏览器环境；不加 `--only`、`--skip-e2e` 充当full。计划中的backend full及分片必须在实际owner布局下覆盖全部后端；审查调度器不能因internal/app已删而漏测新包。若现行full不含完整后端，在backend补 `go test -p 4 -count=1 ./...`；若已含则直接引用日志，不重复整套执行。脚本的仓库名含“before-push”不会授权push。

真实smoke入口为 `python scripts/verify-production-agent-smoke.py --output <隔离日志路径>`；先读当前脚本，核对它的Compose项目名、挂载、端口、数据库和清理范围只覆盖隔离资源。如果full已跑同一smoke，引用其产物而不重复；不能复用生产实例。浏览器/人工流程使用真实应用，缺少输入时明确登记，不能以仿制页面或截图替代。

| 验收面 | 最小操作/失败情景 | 必须成立 |
| --- | --- | --- |
| 控制写入与checkpoint | 当前/有效legacy/损坏legacy；过期revision；事务回调失败；用户/run不匹配 | 有效legacy升级、损坏走既有控制路径，CAS不丢失，错误与回滚一致，无跨账号写 |
| lease/recovery/watchdog | claim/renew、过期owner/epoch、protected wait、stalled/unclaimed cutoff、退役、cleanup重试 | fencing/limit/时间与错误语义一致，终态幂等，cleanup/NextRecoveryAt持久化正确 |
| media dispatch | 并发dispatch、CAS冲突、重放、attachment/checkpoint失败、migration gate先后 | 唯一事务owner，不能重复发任务/扣费或丢CallID；P2-B1-VERIFY关闭 |
| canvas/project/资源 | 错误owner/tenant、无principal、不同事务scope、节点与storageKey匹配、Agent undo 入口退役、mutation 审计、过期写入、字段白名单、ACK/重连与事件回放 | fail-closed，同一scoped repo与既有写出口，资源不会跨账号覆盖；退役契约、审计留痕和客户端同步分别验收 |
| model/tool/session | model step→tool batch→receipt、approval/interject、session消息/技能/事件；AskUserForm/PlanUpdate/shortplay旧失败 | 类型、数值精度、错误链和事件序号不退化，原9失败逐名真实复验 |
| 初始化/进程生命周期 | 构造时依赖未就绪→调用时就绪、typed nil、同一owner、start/drain/stop/restart、SSE重连 | 无早绑定空实例，无第二owner，worker/锁/goroutine按既有语义释放 |
| 跨进程 | 构建版本一致的backend/agent及确定性模型；PostgreSQL/Redis真实事件/回放/恢复链路 | 真实链路通过，依赖缺失不skip；静态检查与跨进程结果分开 |

## 9. 总完成清单（全部满足才允许结束）

- [ ] S1所有片checked，生产职责与状态owner清单无遗漏；无Host类型或换壳聚合、残留Host捕获与消费。
- [ ] S2所有片checked；bootstrap ≤20文件/≤2,500行，无step生产文件/符号；根cmd/server未接住外迁业务。
- [ ] 169原生产文件、411原Host方法、新发现消费点、635原测试文件及测试函数逐一可追溯；无清单外余项。
- [ ] G1–G8/O3/untyped_protocol_map/media_boundary通过，既有三个零指标保持；只收紧基线、无复活额度。
- [ ] S3 full与真实跨进程/负例矩阵通过；原9失败、P2-B1-VERIFY与本次全部债务有关闭证据；无以skip/登记代替通过。
- [ ] 独立复审问题全部闭环；最终HEAD证据完整，缺少环境或外部输入时总体仍未完成。
- [ ] 版本/CHANGELOG/设计/代码地图/pending-test与实际一致；报告包含提交、环境、命令、退出码、日志与回滚。
- [ ] 本地可审查成品完成，工作树clean；未push/merge/部署。最后输出总回执，然后才允许finish_run。
