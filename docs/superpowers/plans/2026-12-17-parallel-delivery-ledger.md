# bashArt 并行施工 · 主控集成台账（2026-12-17）

唯一主控：`F:\bashart`（`integration/s4-platform`）。范围：公共 Task / G1–G7、Project、Critique、Drama、S4 Agent。仅本地提交与本地集成分支；**不推送、不合并 main、不部署、不操作生产、不碰 Canvas、不调 Astra**。仅主控写本台账、共享文档、`backend/migrations/ownership.txt` 及最终集成合并；各线只写自己 worktree。

## 1. 基线、分支与 worktree

| 线 | 角色 / dsh 会话 | worktree | 分支 | 起点 / 进度 |
| --- | --- | --- | --- | --- |
| 主控 | bashArt 主控（session-45f5b5e9…） | `F:/bashart` | `integration/s4-platform` | 本地集成基线；含本台账 |
| S4 | S4 Agent 与 Pi Worker（session-9c24067f…） | `F:/bashart-s4-agent` | `feat/s4-agent` | @ `c75f88f`（T05–T11、T09 `agent/tasklease`）；已合入集成基线 `403d18e` |
| A | Task 公共任务与 G1–G7（session-fb528d0c…） | `F:/bashart-task-control` | `feat/task-control-g1-g7` | @ `079add9`（G1–G3、G6/G7、在途查询）；已合入集成基线 `f6f8154`；G4/G5 创建入口进行中 |
| P | Project 项目与素材空间（session-1727ce68…） | `F:/bashart-project-core` | `feat/project-core` | @ `4a84c3a`（sync，代码=2f2c573）；已合入 `8920af5`，WriteGate v1 冻结 |
| C | Critique AI 图片批改（session-68dad911…） | `F:/bashart-critique-core` | `feat/critique-core` | @ `aa4ba2a`（取消语义/读权限对齐）；已合入 `3b7417a` |
| D | Drama 短剧制作（session-65c6c98b…） | `F:/bashart-drama-core` | `feat/drama-core` | @ `7bf3a53` 含 8f4ea29 + sync ea248ce，另有 G6 注释修复 WIP；待提交后并入（集成目前到 6288e45） |
| 参考 | — | `F:/bashart-s2b` | `feat/s2b@3e293e8` | 只读参考，不修改 |

- 共通基线来源：`main@a34a36d`；S2B 单提交 `3e293e8`；S4 原先在根目录实现 B1–B4 后停在 `8308872`，主控保护其提交并把根目录施工单 `docs/greenfield/05-slice4-agent-execution-plan.md` 保留为 untracked（不提交），另建独立 worktree 给 S4。
- 初始集成基线 `a91d8f2` = `feat/s4-agent@8308872` + 本地 merge `feat/s2b@3e293e8`，无冲突。
- 2026-12-17 主控将 A 的 G1–G3 与 S4 的 T22–T25/T05–T08 依次本地 `--no-ff` 合入 `integration/s4-platform`（A→`a11ff17`，S4→`bfa93d4`）。未改远端、未合 main。
- 接着合入 P→`8920af5`、C→`dc347ff`、D→`ac0b4bf`；在 `2699b08` 及本次归属提交中登记 agent 12 表、project 7 表、critique 4 表、drama 16 表到 `ownership.txt`。P/C/D 合入的是各线已提交检查点，不等于验收通过；其后续修复/证据由主控继续合入并在末尾更新。
- 增量合入：S4（T10/T11、T09 tasklease）→`403d18e`；A（G6/G7、占用查询）→`f6f8154`；C（取消语义/权限）→`3b7417a`。当前集成 HEAD `3b7417a`。未推远端、未合 main。
- Contract v2：所有线写 `F:/bashart/.superpowers/dashboard/<session-id>.json`（schema_version=2，session=文件名，仅写自己、不提交 Git）。主控看板 `session-45f5b5e9-455e-4ebe-b712-07018074d438.json`。

## 2. 写域（单写入者约定）

| 所有者 | 写域 |
| --- | --- |
| A | `backend/capability/task/**`、`taskadapters/**`；G6/G7 必要且先报告的 `capability/billing/**`；`backend/assembly/**`（**除 `agent.go`**）、`backend/cmd/server/**`；迁移 `00020`（后续 `00040+` 先报主控） |
| P | `backend/modules/project/**`；迁移 `00021–00024`（最终 7 表：project_projects/folders/asset_links/events/write_claims/delete_claims/reference_releases） |
| C | `backend/modules/critique/**`（含 S4 已交的 `critique/api` 契约，现由 C 唯一写入）；迁移 `00025`（4 表：critique_rubrics/reports/review_jobs/review_steps） |
| D | `backend/modules/drama/**`；迁移 `00029–00033`（最终 16 表：drama_works/chapters/episodes/episode_chapters/characters/versions/paragraphs/shots/reference_bindings/cuts/confirmations/jobs/billing_items/cost_receipts/packages/export_artifacts） |
| S4 | `backend/capability/agent/**`、`agentcontext/**`、`agentprofiles/**`、`agentmemory/**`、`capability/tools/**`、`agent/**`、`contracts/agentprotocol/**`、`backend/foundation/agentprotocol/**`、`backend/cmd/export-agent-tool-schema/**`、`backend/assembly/agent.go`；迁移 `00034–00038`（`00039` 未用） |
| 主控 | 集成分支、共享 `docs/**`、`backend/migrations/ownership.txt`、最终合并/验收；不写业务实现 |

- 各线不写别人 worktree；所有测试（含纯单测）在 VM3 `192.168.90.200` 的独立目录/隔离 `--rm` 容器执行；各自先做 SSH 隔离/风险备案。SQL/事务/并发/回滚改动保留 SQLite + 真实 PostgreSQL `pg_live` 两套证据；全量交 CI。
- T32–T34 去重：T33/T34 的 Critique 报告/规则/工具归 C（仅非 Canvas 入口；Canvas 标注验收不纳入）；T32 的 Drama 只读 provider/工具归 D，S4 只做注册与跨进程验收；Canvas 路径均不纳入本批完成声明。
- 外部能力缺口：域内仅在 `api/deps.go` 声明窄端口；不伪造生产实现、不自建第二运行时/任务队列/计费链。

## 3. A · G1–G3 冻结交接（已合入）

- 最终导出：`api.ControlPlane.CancelTask(ctx, principal, taskID, reason) (Handle, error)`；`Module.ClaimScoped(ctx, consumerKind, capability, taskType, workerID, lease)`；`Module.RenewClaimed(ctx, lease, extend)`。原无 scope `ClaimNext` 删除，Workbench 入口已收窄。
- `api.Deps` 增必填 `CancelAuthorizer`，`taskadapters.TargetAuthorizer` 已实现；`assembly/workbench.go` 已注入。消费方装配 Agent/业务目标时需给同样能力并让 TargetResolver 认识该 target。
- Task 只按 `consumerKind`/可选 `capability`/`taskType` 精确过滤（SQL LIMIT 前），不分支业务名。Run 与模型步必须使用不同 scope（S4 接 lease 适配时决定名称）。
- G1 核心：scope 与可领取条件在 SQL LIMIT 前；G2 原子 fenced renew、旧 epoch/过期不能自救；G3 取消：排队/租约过期 → canceled；live lease → 写 cancel 事实，由续租返回 `CancelRequested`；已受理 provider → 只记 `ProviderCancelStatus=requested`，退款只由 Billing 唯一路径处理。
- 迁移 `backend/migrations/00020_task.sql`：给 tasks 增取消列，复用 `provider_cancel_status`；无新表。
- 证据（A 在 VM3 隔离目录 `/home/kemove/bashart-task-vm3-20261217`）：`logs/g1g3-task-all.log`（task/taskadapters race 全 ok）、`logs/g1g3-pg-live.log`（PG17 `TestPG_Live_TaskControl` PASS）、`logs/g1g3-pg-s2b.log`、`logs/g1g3-workbench-e2e.log`；arch `capability/task` 0 findings。证据复用，不重复跑。
- A 下一步：G4–G7 核对（Billing 断电窗口、TaskFactForOrder 缺 provider/持久化事实、usage→计价项）；A04 资产引用保护评估、A05 按 target 在途查询；不得停等 S4。

## 4. S4 · 已合入成果与当前任务

- T22–T25 已落并有 VM3 证据；T01–T04/T13/T14/T15/T16–T18/T20 契约/骨架、B10 恢复投影、B11 存储均已合并进集成基线。旧 `feat/s4-agent` 分支已 `--no-ff` 合入 `a91d8f2`，未改历史/未推送。
- T05–T08 新增 `backend/capability/agent/store/**` 与迁移 `00034–00038`；12 张表已由主控登记进 `backend/migrations/ownership.txt`（owner=`agent`）：`agent_sessions`、`agent_session_queues`、`agent_messages`、`agent_send_requests`、`agent_runs`、`agent_run_snapshots`、`agent_run_events`、`agent_run_checkpoints`、`agent_approvals`、`agent_approval_decisions`、`agent_receipts`、`agent_memories`。
- S4 证据：VM3 `s4-agent-go11/go13`（SQLite store 通过）、独立 `postgres:17-alpine` + `bashart-task-*` 资源（PG live 2/2 通过，事务回滚、并发幂等/队列 CAS）。`00039` 保留未用。
- 主控新增 `ownership.txt` 的 agent 行后，S4 须同步 `integration/s4-platform` 最新形态再跑 arch G6 / 窄测并继续 T10 DB ApprovalLedger → T11 ReceiptJournal → T06 定义解析/游标等待；T09 真 Task 租约适配等本冻结后的接口（已具备），不得改 A Task 文件。

## 5. P/C/D 阶段裁定与待核项

- P P01：`CreateProjectShot/ReplaceProjectUnitShots/CreateShotRevision/DeleteProjectShot/LinkShotAsset/UnlinkShotAsset` 旧证据只到旧 service，页面/路由真实消费者仍待补；先标“待核、不实现”，不得作为永久退役结论。`CreateProjectAssetCandidates`、旧导入/候选暂不实现、不复活，禁止先照搬旧阈值。Project 不建 shot/unit/candidate 表；Drama 自有作品/分镜归 Drama，Project 仅项目头/素材目录/生命周期与写闸。
- P `WriteGate` 仅在并发与原子性证据通过后冻结：BeginWrite/CommitWrite/AbortWrite 与 Archive 的竞争不得留下归档后新增内容或半条写入；归档后只允许账务/历史收尾，不允许覆盖内容；不得演化成第二套通用事务/任务租约。P 的 `api/deps.go` 先声明窄端口；A04/A05 由 A 评估是否需扩公共能力，P 不直接改 `capability/**`。
- Project 旧服务有 7 个导出业务方法（6 个 shot 族 + 候选）；`ProjectLegacy` 无 Project 表/头/状态迁移证据，不按“六个接口”旧口径直接补 legacy 兼容层。
- C C01：保留 S4 `critique/api` 既有 `CanvasReviewSource/CritiqueStore/ReviewSnapshot/Stale` 等符号；新增 `asset` ScopeRef 来源由 assembly assets 适配器注入，域内不依赖 Canvas/assets 类型；`ReviewStore` 新端口仅由 C 合并扩展。迁移 `00025_critique.sql`（rubrics/reports/review_jobs/review_steps）。先做 C02 双库 store + C03 规则/输出校验，再 C04–C07。
- D D01：Works/Chapters/Episodes/Versions/Progress/Jobs/Packages 表归 `modules/drama`（owner `drama`）；迁移 `00029–00033`；作品可独立运行，显式绑定项目时只经 `api.ProjectWriteGate` 窄端口，不读 Project 行、不按同名 ID 猜关系；D 已提交 D01–D07/D10 部分（@ `2fc6c43`）及在途修改，待同步集成基线。
- 旧 `F:\\bashart-s2b` 与旧 `F:\\DevProjects`/参考快照只读；不复制旧结构/阈值当新合同。

## 6. 下一步检查点

1. A 向主控交 G4–G7 审计结论与 G1–G3 消费说明；主控转 P/C/D/S4；P/C/D/S4 各自在已提交状态下 `merge integration/s4-platform`（只 merge，不 rebase）拿 G1–G3 与 S4 存储基线。
2. P/C/D 先继续本域独立闭环；待 P Project 写闸契约就绪由主控通知 D 对接；C 读 A 的 Task 取消/模型步输入前先冻结 C 的 `ReviewStore`；D 不绕过 Task 自行计费/取消。
3. S4 同步集成基线后继续 T10/T11/T09；真实链 T26/T27/T28/T30/T35 等 A 侧能力就绪逐项接；所有 PG/SQL 新证据只记隔离库/命令/测试名/日志，不打印 DSN。
4. 每组改动一次定向 VM3 验证并复用证据；失败先诊断，同类三次停；最终由主控做一次集中审查、CI 全量分区/证据汇总；**未验证不标完成，不宣告整批验收通过**。
