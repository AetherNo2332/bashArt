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

## 7. M1 主控集成增量（2026-12-17，HEAD 229e63c 为记录前）

### 集成状态

- 从 `033a2ac` 续合：S4 `2e6b4db` 至 `406076d`（run store、tasklease 授权门、workerhttp、StoreControl、Dispatcher、AttachAgent、scheduler）、A `eb2dbcd`/`dc3ff8a`/`d2c72d6`（终态投递 outbox、A04 assets 引用账本/删除封条）、P `d2c4dd1`/`615d57e`/`1b2b597`、C `13cda0f`/`8ed41df`/`f8887af`/`6b20b08`/`d08ba80`、D `ddcdaaa`/`0ed8bd4`/`c7e3b8f`/`36c0542` 等。集成支未推送、未合 main。
- `7aeee3a`/`986a05c`/`db2bf2b`/`fecc60e`：`BuildPlatform` 把 Project/Critique/Drama 挂上同一 HTTP mux 与同一 DB/身份/资产/计费策略图；A04 引用账本、TaskSinks（workbench/critique/drama 唤醒）、Critique/Drama 文本/任务结果适配、Drama 生成资源资产关联；S4 `AttachAgent` 装入 token 认证的 `/internal-agent/*`，`main` 保留 runtime 并启动 `RunDispatchLoop`。
- `7aeee3a` 时发现并修：`platformCritiqueSource` 把 `NextAssetVersion` 当前最大值误当 next+1 减一（`151fe0d`）；Task 文本协议原本只认媒体输出，worker 现把 text 存为 JSON envelope。
- `b938f1c`：Project `lockProject` 的 SQLite 分支在事务内却调用池化 `s.Project`，单连接 SQLite 死锁；改用同一 `txn` 的 `scanProjectRow`。PostgreSQL `TestPG_Live_ProjectStore` 在隔离 PG17 复测 PASS（`vm3-project-pg-live-after-lockfix.log`）。
- `6b1ec1e`：Drama `Packager` 由 `delivery.BuildArchive/ReadArchive` + assets 真实 ZIP 存取替换占位；`e16c8c3`：Drama `Renderer` 用显式 `BASHART_DRAMA_FFMPEG` 对多片段归一化/拼接、写回 assets 新版本，单片段复用原资产，缺 ffmpeg 明确 ErrUnavailable。`0a1cbdf`：`Platform` 构造 Critique 8 + Drama 4 个只读/受控工具的独立 provider 列表与冻结 catalog（`AgentToolProviders()` 方法/AgentContextProviders），但**尚未被 S4 runtime 消费**。
- 新增主控跨域测试：`TestPlatform_M1NonCanvasHTTPEntry`、`TestPlatform_CritiqueProductionFlow`（真实 text Task→Generation→worker→delivery→report，6 task/6 step/1 report）、`TestPlatform_ProjectAssetAndArchiveFlow`（link→asset ledger 阻断删除→unlink→archive→拒删）、`TestPlatform_DramaPackageRoundtripFlow`（真实 ZIP + 坏 ZIP fail closed）、`TestPlatform_DramaComposeRendererFlow`（ffmpeg 生成两段 H264→切条→ComposeEpisode→MP4 入库/钉版）。

### VM3 证据（独立 base `/home/kemove/bashart-master-vm3-20261217`，容器 `bashart-master-*`，日志回传 `.superpowers/sdd/master/`）

- `vm3-platform-providers-flows.log`：五个 `TestPlatform_*` 全 PASS（static test binary 在 `bashart-backend:6a19bbe` 的 ffmpeg 运行时，`BASHART_DRAMA_FFMPEG=/usr/bin/ffmpeg`）。此前 `vm3-critique-flow-6.log`、`vm3-drama-package-1.log`、`vm3-drama-render-2.log`、`vm3-project-flow-2.log` 保留修复过程与首次 PASS。
- `vm3-platform-attach-go4.log` / `vm3-server-workbench-render-boot.log`：`cmd/server` 真实 SQLite 启动（迁移→BuildPlatform→AttachAgent）与 `TestWorkbench_RealHTTP_SQLite_EndToEnd` PASS；`go build ./...` 本机通过。
- `vm3-platform-adapter-pg-live.log`：`TestPG_Live_PlatformAdapterQueries` 通过隔离 PostgreSQL 17 容器验证三条主控新增 SQL（任务 owner/business_ref、生成资产关联、renderer 资产关联）。`vm3-project-pg-live-after-lockfix.log`：Project PG live PASS。
- `vm3-arch-assembly-project.log`：`go run ./scripts/arch --scope assembly` 与 `--scope modules/project` 均 OK 0 findings（无 baseline/豁免）。日志不打印 DSN。

### 尚未达到 M1 / 未宣告

- S4 交接自述未完成：`agent/src/server.ts` + 真实 Pi runner，model-step/toolBatch/advance/events/terminal HTTP，route/T26 消费 provider catalog 与 context runner，T27 计费接线、管理面 HTTP/SSE、T30/T35/T36 均无真实用例/证据。主控 `Platform.AgentToolProviders()`/`AgentContextProviders()` 已构造但 S4 `AttachAgent` 未使用；这一项仍需补 runtime 接线。T37 集中 review 尚未开始（M1 未达标，禁止提前 review）。
- Drama 导入目前真实读取/校验 ZIP 并记录可解析的归档 manifest，但 D 的 ImportWork 没有内容投影端口，因此不会重建剧集/分镜内容；导出封面未实现（请求 `cover_bytes>0` 时 fail-closed）。多片段成片需要部署提供 ffmpeg（`BASHART_DRAMA_FFMPEG`）；单片段不依赖 ffmpeg。
- 主控未改 S4 独占的 `backend/assembly/agent*.go`；未改写其他线未提交工作；未触碰 Canvas/Astra/生产/远端。本批只调用窄测试，不宣称全量 CI 或验收通过。

## 8. v0.2 单主控 · R01/R02 与原生子代理（基线 5047f26）

- 用户授权的 `F:\codex workspace\bashart-M1-remaining-20261217.md` v0.2 取代旧六会话调度。主控只在 F:\bashart 用 DSH 原生可写子代理：`go-agent-r03-05`（R03–05，写域 `backend/capability/agent/**`、`contracts/agentprotocol/**`、`backend/foundation/agentprotocol/**`、`backend/assembly/agent*.go`、`agent/harness/TOOL_SCHEMA.json`）与 `ts-pi-r06`（R06，写域 `agent/src/**`、`agent/test/**`，必要时 `agent/package.json` 脚本块）；真实 ID/写域已写入自身 Contract v2 看板。旧五个会话保持空闲。
- **R01 现场保护**：503 前未提交 `platform.go`、`platform_project.go` 的 +83/−1 先存 `.superpowers/sdd/master/r01-pre-503-uncommitted.patch`，再提交为 `80835f2`。对照 `4aa8943 a4d92af 7ae8df7 36c0542 c7e3b8f 5a53e7a`：`git cherry` 六条皆 `+`（尚未在同一集成历史），无冲突，`de1eb0f` 合并 feat/drama-core 带入；内容分别为 restart/in-flight 测试、reconcile 部分失败继续+stop 别名、按引用推导显式 operation、AspectRatio 不再当 resolution、越权导入测试、advance no-op 测试。`ff3a221` 只是已合内容的额外 merge commit，不重复摘取。最新迁移仍 `00044_assets.sql`，本轮无新迁移，ownership 未变。
- **R02 去跨表读取**：Task `Completion` 增加 `OwnerUserID`/`BusinessRef`，仅由 `completionOf(snapshot)` 从耐久快照重建，完成任务的调用方值被忽略；Critique/Drama 投递 sink 不再查 tasks 表。Assets 新增 `Module.AssetVersionByResource` / store 的 owner-scoped 版本查询（最早版本、跨 owner/缺失 ErrNotFound），Drama task output 与 renderer 链接改用该端口。Project `Occupancy.Check` 改由模块传入可信 `principal.UserID`，occupancy adapter 不再直接查 `project_projects.owner_user_id`。全部在 `438cb82`，测试补丁 `5047f26`。
- VM3 窄测（base `/home/kemove/bashart-master-vm3-20261217`，容器 `bashart-master-*`，日志 `.superpowers/sdd/master/`）：`vm3-r02-affected-tests.log` → assets/store、task/delivery、project/store、drama 全包 PASS；Project HTTP 初次仅因测试 fake 签名未改失败，修 `5047f26` 后 `vm3-r02-affected-tests-2.log` → project/surface/http 复测 PASS + 五个 TestPlatform_* PASS。`vm3-r02-pg-live.log` → 隔离 PG17 `TestPG_Live_PlatformAdapterQueries`（owner-scoped assets store 查询）与 `TestPG_Live_ProjectStore` PASS；临时 `bashart-master-pg3` 已删。本次只跑受影响窄测，未全量刷测，未宣告 M1。

## 9. v0.2 原生子代理首批交付与主控接续（R03–06 / R12 / R15）

- **TS R06**（真实子代理 `ts-pi-r06`，收取 `a8b7f24`）：`agent/src/server.ts` + worker `run.ts`/`pi-session.ts`/`pi-recovery.ts`/`bridge-model.ts`/`model-port.ts`；实现配置门、每 Run 隔离目录、每 Run 单次 `createAgentSession`、续租/取消/drain、有效分支/工具配对/注入标记恢复、缺 recovery 不猜 history、无工具端口/多模态/资产时显式失败。VM3 `vm3-ts-r06-build.log` 编译通过；初跑 `vm3-ts-r06-tests.log` 两例因测试 `BASHART_AGENT_POLL_MS=20` 小于新配置范围失败 → `ebe8240` 改 50；复跑 drain 续期例挂起是 `drainTimer.unref()` 让事件循环先结束时仍有待决工作 → `b00faa3` 移除 unref；最终 `vm3-ts-r06-tests-3.log` 9 个测试文件 57/57 PASS。未做真实模型计费/工具与真实跨进程，留 R07–R10。
- **Go R03–05**（真实子代理 `go-agent-r03-05`，收取 `fc1e6dc` + 主控修 `7f33102`）：新增 `snapshot/`（服务端定义、模型限制、工具/预算、有效 recovery），DefinitionResolver/ScopeGate/SendService、Dispatcher 三阶段恢复（已领取未建 Run → 原子写 run+初始快照；队列 CAS/pause-promote；queued Run 用 `agent.run:<runID>` 幂等找回/绑定控制 Task），Run↔Task 关联走既有 `agent_run_events(kind=control_task)`，Claim/Snapshot/Renew/Cancel/写口统一重新 fence；六个写帧路由经严格校验+认证+写闸，但业务能力未实现时统一返回 stop `internal`，未注册假成功。R05 已知未决：真实 model-step/tool/approval/compaction/events/terminal 业务、system prompt/skills 未下放、续聊因缺恢复 ledger 暂 ErrRecoveryUnavailable、静态默认定义/ScopeGate 静态类型。
- 主控 VM3 验证：`vm3-go-r03-05-tests-1.log` workerhttp 首跑失败为测试 helper 固定 `NewID="id"` 第二条消息主键重复 → `7f33102` 改顺序 ID；`vm3-go-r03-05-store-5.log` 全包 PASS；`vm3-go-r03-05-test4.log` snapshot/http/workerhttp/store 全包 + assembly 定向 PASS。store 首跑两例：`vm3-go-r03-05-tests-4.log` 一是第二次冲突测试快照不匹配（修测试用第二个合法 snapshot），二是已 claimed 未建 Run 的消息在暂停后无法通过 `UpdateQueue` 提升（真实语义缺口：UPDATE 只许 queued，已扩为 `queued|claimed` 并更新 dto 说明，`7f33102`）。`vm3-go-r03-05-race.log` workerhttp 与 store race PASS；`vm3-go-r03-05-pg-live-2.log` 隔离 PG17 三例 `TestPG_Live_AgentDispatchSnapshotAndControlTask` / `AgentCancelRunClosesClaimedMessage` / `AgentControlTaskConcurrentBindConverges` PASS（首跑 `pg-live.log` 仅因测试容器无 `--network host` 连接拒绝，未执行断言，修正后重跑）。本地 build/vet/arch local 仅作编译自查，VM3 证据为准。
- **主控 R12/R15 补缺**：`05cdc8f` 把真实 Drama import 改为读包校验后明确 `ErrUnavailable`（内容还原范围待裁定，禁止空工程成功）；`aded0c9` Project occupancy 区分 running Task（task）、queued Task（pending_dispatch）、Drama 绑定作品（related）真实来源，Canvas 及无 proof 保持 unknown 拒删。`vm3-r12-r15-occupancy-import.log` 六个 `TestPlatform_*` 全 PASS（含真实 queued task → `project.in_use` 且报 `pending_dispatch`、取消后回到 `occupancy_undecidable`；Drama 绑定 → related in_use；Drama export 仍成功、import fail-closed）。D09 工程重建仍待范围裁定。
- **下一批**：已复用 `go-agent-r03-05` 与 `ts-pi-r06` 两个子代理真实 ID 接续 Go R07–R11 / TS R07+R10（同写域，不新建重复写域），看板已更新；主控继续集成与 VM3 验证。M1/F1 仍未宣告。

## 10. v0.2 R07/R10 首批真实写口与对齐缺口（HEAD 4d4376b）

- **TS R07/R10**（`ts-pi-r06` 续批，收取 `d6dffce`）：删除最小 `bridge-model.ts`，新增 `model.ts`（稳定 step、canonical content、重试/usage/tool_calls 映射）、`content.ts`、`events.ts`、`checkpoint.ts`；`pi-session` 接真实默认模型端口、事件 outbox、native compact/checkpoint 确认；`run.ts` terminal 同请求有界重试。VM3 `vm3-ts-r07-r10-tests.log`：11 个测试文件 **86/86** PASS（typecheck/build 先通过；旧 dist root-owned 清理后重建）。未改 backend/协议/lock。
- **Go R07/R10**（`go-agent-r03-05` 续批，收取 `4d4376b`）：新增 `assembly/agent_billing.go` 的 `NewAgentModelStepRunner`，`StoreControl.ModelStep` 经 Task `agent.model_step`/Billing 真实报价预留+标准结算，按 Run+step ID 幂等，上游凭据只在 Go；新增 `terminal`、`events`、`compaction` 写口与 `store/runtime.go`（`FinishRunTerminal`、`AppendWorkerEvents`、`SaveRunCheckpoint`）。`tool-batch`/`tool-advance` 仍 fail-closed。VM3 `vm3-go-r07-r10-tests-1.log`：capability/agent 全部测试包 + assembly 定向 PASS；`vm3-go-r07-r10-race.log` race PASS；`vm3-go-r07-r10-pg-live.log` PG17 `TestPG_Live_AgentTerminalEventsAndConfirmedCheckpoint` PASS。
- **主控 R12 文档**：`fb62201` 增 `2026-12-17-project-legacy-consumer-map.md`，静态核对旧六分镜/候选/导入 wrapper 与唯一潜在 web 调用文件（`project-agent-tools.ts` 无 importer），无新消费者证据前不恢复旧入口。R12 的长期 worker_wait 状态不影响。
- **已知未决/需对齐（原样保留，不宣告完成）**：R08 context runner/tool provider 目录接入与离线 schema 同源未做；R09 tool-batch/advance、approval/receipt、真实工具调用执行未做；R11 管理 HTTP/SSE/清理未做。Go R07 当前不解析 TS canonical content envelope、不允许 tool_calls、上游 text provider 不支持工具定义/调用；R10 Snapshot 仍只读初始 recovery，checkpoint `through_entry_id` 写 `index:N` 与 TS recovery 校验期望真实 entry id 冲突，`injected_message_ids` 未推进；FinishRunTerminal 未释放控制 Task lease；最大 token 物理约束/未知上游结果对账仍有缺口。TS 事件/terminal/checkpoint 通过的是 fake bridge 窄测，不是跨进程真链。
- 下一批已复用两个真实子代理 ID 继续 Go R08/R09/R11（额外允许最小 provider/text 工具支持）与 TS R09 tool port；主控等待完成事件后收取、编译、VM3 合批验证，T30/T35/T36/V1–V3 仍未宣告。

## 11. v0.2 R09 Go 与新增 R02a（Task 适配职责收回）

- **R02a 范围**（用户批准、`bashart-M1-remaining-20261217.md` 第4节末）：独立追踪，保留 R02 原验收。主控负责装配、共享文件、Gen2 裁定和集成；空闲真实子代理 `go-agent-r03-05` 已接受委托，独占 `backend/capability/task/**` 与 `backend/capability/taskadapters/**`：目标授权协调移入 `task/authorization`（Identity 继续授权/签发 Grant，业务域解析 owner/epoch，提交/取消同语义）；`SinkRouter` 与 `assembly.taskSinkTable` 收敛到既有 `task/delivery` 唯一路由，支持构造后注册可见、缺失/重复注册明确、正确分发、失败保留 pending 重试幂等且并发安全；主控随后同批改 Workbench/Platform/Agent 调用方和 `assembly/agent_task_creation_sqlite_test.go`（唯一写者主控），移除旧顶层 taskadapters/冗余路由，更新 Gen2 与目录说明，无兼容层、守卫豁免。看板已登记 R02a 与子代理写域。
- **R09 Go**（`go-agent-r03-05` 交付，提交 `8730ea4`）：`task/authorization` 尚未；新增 `workerhttp` ToolCall/ToolBatch/Advance Service 与 StoreControl 实现，`assembly/agent_tools.go` 按冻结 tool spec/version/owner/target/operation 分类、审批、intent 前写回执、稳定 operation key、provider 成功后回执、未知结果停派；ledger 无迁移、批次态在 run event log；provider/text 新增 `AgentAdapter` facet（canonical content + tool_calls + max_tokens），`agent_billing.go` 使用其做真实 model-step tool 调用。主控 VM3：`vm3-go-r09-tests-1.log` provider/text、capability/agent 大多 PASS，workerhttp 首次因 model-step fixture 快照缺 tool spec 失败 → `264f3fe` 仅改测试 fixture；`vm3-go-r09-workerhttp-2.log` workerhttp 复测 PASS；`vm3-go-r09-race.log` assembly tool 与 workerhttp race PASS；新增 `b029ba3` `TestPG_Live_AgentToolBatchState` 待 VM3 执行（上次 PG live 只在终端）。R09 TS tool port 子代理仍在运行。
- **仍未完成**：R08 context runner/AgentToolProviders 目录与离线 schema 同源未接；R11 管理面只有发消息/查 run/list runs/审批/取消最小 API，SSE、队列/撤销/编辑/暂停/提升、清理/停用账号未做；asset canonical parts 仍 fail-closed；审批 by_policy 暂按需审批、TTL 固定；工具未知结果无主动对账；checkpoint/recovery 对齐与 snapshot 注入标记/控制租约清理未解；T30/T35/T36/V1–V3 无完整证据，F1 未开始。

## 12. M1-next（d46e761）核对与 A–E 批（2026-12-17 15:31 +08:00 起）

- **实际基线**：`F:\bashart` `integration/s4-platform` HEAD `d46e761`，工作树仅保留未跟踪 `docs/greenfield/05-slice4-agent-execution-plan.md`（不提交、不覆盖）。核对新增提交：`22a7d10` R02a（`task/authorization`、`task/delivery` 唯一路由、移除 taskadapters，主控装配/共享调用与 Gen2 说明）；`c5d5223` R09 TS Pi tool port；`40ee1e8` R00 PR22 新守卫；`b75a1ad` R11 队列/SSE/删除清理；`21629b2` R10 初版接管/终端租约恢复；`d46e761` R08 真实目录导出。旧任务不重做；没有合 main/推送。
- **可复用 VM3 证据（只引用未重跑）**：`.superpowers/sdd/master/vm3-r00-arch-guard.log` / `vm3-r00-arch-scopes.log`（新守卫测试与 arch scope）、`vm3-r02a-task-packages-race.log`（task 包含 delivery race）、`vm3-r02a-assembly-tests.log`（Task/Workbench contract 与真实 HTTP）、`vm3-r02a-arch.log`（0 findings）；`vm3-ts-r09-tools-lifecycle.log` 80/80、`vm3-ts-r09-protocol-test.log` 4/4（`vm3-ts-r09-other-tests.log` 中另一次 protocol 单文件因容器未挂 `/contracts` 路径报 ENOENT，协议独立证据通过）；`vm3-r11-agent-http-store.sqlite.log`、`vm3-r11-agent-pg-live.log`（SSE 清理、工具批状态）；`vm3-r10-agent-race.log`（tasklease/snapshot/workerhttp/store 四包）。R08 `d46e761` 未见 master 独立原始日志，仅执行者报告；不重跑整理证据。
- **用户新授权与缺口**：以 `F:\codex workspace\bashart-M1-next-d46e761.md` 为准，下一里程碑是带审批工具调用中断后安全恢复；优先 R10 同 Run 接管、R09 副作用后回执恢复。单主控，原生 DSH 子代理分路径、只有主控操作 Git/本地提交。已并行派四个原生子代理：`a-r10-takeover`（A1/A2：同 Run 接管视图、终态认领释放重试、恢复边界/检查点/资产保真；写 workerhttp 除 service_tools.go、snapshot、store/runtime.go、tasklease）；`b-r08-context`（B：离线/运行时目录逐项一致、消费 AgentContextProviders、按账号授权裁剪/必需缺失停步；写 assembly agent.go/platform_agentsurface.go/agent_runtime.go/agent_context* 与 agentcontext）；`c-r09-receipt`（C：by_policy 明确裁定、业务成功后回执失败按稳定操作 ID 查回/未知停派、TTL/撤权/批准续跑/单次副作用；写 agent_tools.go、approval/receipt 端口、service_tools.go）；`d-r07-billing`（D：授权资产传递、预算不足零上游、断流/未知对账、结算后终态重试与一次扣费；写 agent_billing.go、provider/text、TS model/content）。E 暂待 C 明确回执状态后接。
- **看板**：本会话 JSON 已按 Contract v2 更新为 `d46e761` 基线、A–D 子代理真实 ID/写域、可复用 gates 与当前时间；未标 done/未合 main。下一步主控等待子代理结果，逐路径收取、本地提交、VM3 合批窄测（race/PG/SQLite/TS/arch），随后接 E 与 V1/V2 联合验证；F1 仅在 M1 硬门齐备后一次。

## 13. 带审批工具调用中断恢复 · A–D 合批实现与 VM3 窄测（提交 98e928a / 195ff6e）

- **主控集成**：四个原生子代理 `a-r10-takeover` / `b-r08-context` / `c-r09-receipt` / `d-r07-billing` 的路径实现已收取为 `98e928a`（42 文件，+10694/−460）：A1/A2 同 Run 接管快照（冻结字段不变，按已确认 worker 事件、tool_batch 状态、回执与检查点重建有效分支/注入标记）、显式 199/200/201 续聊上限、损坏/越界检查点 fail-closed、文本+资产 part 保真、终态认领释放失败持久追踪/重试与取消/完成竞争；B 离线/运行时工具 provider 同源与 12 项逐项 parity、`AgentContextProviders` 接入唯一 runner、按快照可信 Turn 注入 system、required 缺失/超预算停步、账号/工作区隔离；C `approval.Policy` fail-closed 分类（`by_policy` 无规则→需显式审批，绝不自动放行）、审批绑定与执行前撤权/TTL 复核、稳定 opKey 回执 reconcile（Critique start/rereview 复用稳定 idempotency key，未知结果停派）、回执补写失败不落终态；D 授权资产传递（Assets Pin/Get/Resource/ResolveURL，owner 取可信 Task claim，chat-completion/openai-response/claude-api 图片映射）、预算不足零上游/零扣费、未知结果不重试并保证据、结算后 Task 写入失败重试一次扣费、TS wire→Pi usage 去重。主控另修 `surface/http/ops.go` SSE：内部 `control_task`/`tool_batch`/`checkpoint`/`control_lease_release` 事件不外发，terminal 立即 flush 并关闭流，避免 A 指出的终态后 release trace 外泄。
- **VM3 证据**（隔离 base `/home/kemove/bashart-master-vm3-20261217`，容器 `bashart-master-*`，日志 `.superpowers/sdd/master/`）：
  - TS：`vm3-next-ts-lifecycle.log` → typecheck/build + lifecycle 8 文件 **82/82 PASS**。
  - Go capability `-race`：`vm3-next-go-race.log` 首跑 approval/route/store/tasklease/agentcontext/provider/text/critique 全 PASS；3 处新测试失败 → 主控修复后 `vm3-next-go-race-2.log` snapshot/http/workerhttp 三包 **全 PASS**。失败原因：snapshot 负例未真正删除 Build 必然生成的 `recovery`（测试改为剥离字段）；SSE 断言把 `event: terminal` 自身当尾部事件（改断言，生产以 terminal flush 立即 return）；旧 workerhttp fixture 无 message id 且无已确认进度，接管 builder 将 message id 检查移到确需投影之后（有进度仍 fail-closed）。
  - assembly：`vm3-next-go-assembly.log` 的定向 `-race` 除 `TestAgentModelStepUnknownOutcomeAfterDispatchFailsClosed` 外全 PASS（测试 upstream 固定断连却期望下一不同 step 成功；改为本地 `served` atomic 首个断连、后续成功）；`vm3-next-go-assembly-2.log` 该例 `-race` 单跑 PASS + 整套 `TestAgent|TestPlatformAgent|TestCritiqueAgentProvider|TestInjectAgentContext|TestParsePinnedAssetVersion|TestPlatform_M1NonCanvasHTTPEntry|TestPlatform_CritiqueProductionFlow|TestPlatform_DramaPackageRoundtripFlow` **非 race PASS**（10.3s），导出 schema 测试 PASS；五个 arch 作用域 assembly/capability/agent/capability/agentcontext/capability/provider/modules/critique **0 findings**。
  - PG17：`vm3-next-go-pg-live.log` 跑 `capability/agent/store -run '^TestPG_Live_'` 18 例，16 PASS；2 例因新 PG 测试 raw SQL 仍用 `?` 占位符语法错（审批撤权 UPDATE、recovery terminal 计数）→ 改 `$1/$2` 后 `vm3-next-go-pg-live-2.log` 两例 **PASS**。未打印 DSN，临时 `bashart-master-pg7/pg8` 结束清理。
  - 修复提交 `195ff6e`（6 文件 +22/−4）已本地提交；本地 `go build ./...`、`go vet ./capability/agent/... ./assembly`、gofmt、diff check 通过；未推送、未合 main。
- **仍未达到 M1 / 需记录限制**：E（R11 停用阻断新派发、未结账恢复依据、退避/停靠/重启续扫、重复清理无丢账或双退）尚未实施；V1 真实 Go HTTP+Pi+审批+回执+结算+SSE、V2 双实例共享 PG/Redis 故障接管、V3 三域/回归/CI 仍未执行；F1 未开。已知实现边界：跨 step 复用同一 call_id 仍被 00037 UNIQUE(run_id,call_id) 拒绝（fail-closed，需新迁移才能放开）；`by_policy` 暂无生产策略实现（nil 策略→显式审批）；R08 每步装饰/省略记录是进程内有界 TTL，无新表；D 文本协议无上游 request ID/poll，未知结果只停派/失败保证据不自动对账；A 已确认 tool_call 但无持久 tool_batch 状态、intent 中途后继续模型步、checkpoint index 漂移等场景仍 fail-closed/记录为边界。

## 14. V1 · T30 真实 Go HTTP + Pi Worker 审批后安全续跑（提交 17958c3）

- **入口**：`backend/assembly/platform_agent_v1_test.go`（`//go:build v1_live`，主控所有）+ `platform_integration_test.go` 保存 `AttachAgent` 返回的 `AgentRuntime`。`17958c3` 已本地提交；不改 E 的写域。
- **真实链路**：`newPlatformTestGraph` 建真实 SQLite/平台/AttachAgent → `httptest.NewServer(g.graph.Routes)` 提供真实 Go HTTP；`g.agent.RunDispatchLoop(ctx,20ms)` 派发；真实 Node 22 子进程 `agent/dist/src/server.js`（配置 ENDPOINT/TOKEN/WORKER_ID/POLL_MS=50）经真实 `/internal-agent/*` 领取。受控上游只固定 chat-completion 响应（首轮返回 `critique.review.cancel` tool_call，带 tool result 的下一轮返回最终文本）；首发送、session run 查询、审批 decide、run 状态与 SSE 全部走真实 HTTP，并实际校验等候审批期间 review 仍 pending、批准后真实 Critique 取消落库、唯一 succeeded 回执、批准绑定行、event seq 单调、SSE 在 terminal 关闭且不外泄内部事件。流程：首发（响应无 RunID）→ dispatcher 建 Run/queue/control Task → Worker claim → model-step 1 → `critique.review.cancel`（`by_policy` 缺规则→待批）→ HTTP 批准 + 同 key 重放 → tool-advance 单次副作用 + 回执 → model-step 2（带 tool_result）→ 两笔模型步各结算一次 → terminal/释放 trace → SSE 关闭。初始 `critique_review_jobs` 行为 pending 目标 fixture，无 Critique worker 运行；其余模型/渠道/价格/资产/审批/账本均为真实装配。
- **VM3 证据**：`vm3-v1-build.log`（隔离目录静态 `v1_live` binary 构建成功）；`vm3-agent-v1.log`（`docker run node:22.19.0-alpine`，容器内真实 worker 子进程）最终 **PASS（2.16s）**：`session=...29 run=...31 steps=[ms_dd7482bc... ms_0893564f...] approval=ap_4164... operation=op_3d5a85... controlTask=...32 modelTasks=[...34 ...40] modelTaskCount=2 upstreamCalls=2 balanceDelta=39 eventSeqs=[1..10] eventKinds=[control_task tool_call tool_batch status tool_batch tool_result status text_delta terminal control_lease_release]`。前两次失败分别为容器 `/bin` 错误挂载（未执行测试）与测试误把 `tasks.operation` 当 step id（改读冻结 `input_json.step_id`）；最终通过。E 尚未完成、V2/V3/F1 未做。

## 15. E · R11 清理与账号生命周期（提交 1a28cbf + 7abc017）

- **交付**（原生子代理 `e-r11-lifecycle`，收起并集成）：`store.New` 注入可信 `OwnerGate`，`SendFirst`（已提交幂等重放仍返回原回执）/续聊/promote/resume/Claim/CreateRun/StartRun/MarkRunRunning 与 Dispatcher 各 tick 阶段对停用 owner fail-closed/skip 不阻塞他人（重新激活后同一持久状态续派）；`RetryPendingControlLeaseReleases` 导出，`AgentRuntime.RunMaintenance` 先收敛 pending release 再 `CleanupDeletedSessions`，`RunDispatchLoop` 首次 tick 即扫、默认 30s，维护失败指数退避（30s→5m）不阻塞 dispatch，重启立即续扫。cleanup 改为 keyset 可重算扫描，保留 live run、非终态 receipt（含 provider_succeeded/result-persist-failed 的 intent）、未决 approval、未匹配 released control trace、Task `InFlightForRun` busy/查询错误；不读不删 Task/Billing 行、不新增退款写入；重复清理幂等且不重复计数。停用后所有 worker 写帧在 runner/finish 前拒绝（`CodeForbidden`），pending approval/receipt 证据保留。
- **VM3 证据**（隔离 base `/home/kemove/bashart-master-vm3-20261217`，容器 `bashart-master-*`，日志 `.superpowers/sdd/master/`）：`vm3-e-agent-race.log` → surface/http、surface/workerhttp 全 PASS；store 首跑 1 个新测试因断言把允许的暂停状态写成 `got.Paused` 错判（实现/行为正确），`7abc017` 改为 `!got.Paused`；`vm3-e-agent-store-race-2.log` store 全包 `-race` PASS（76s）。`vm3-e-assembly-race.log` → assembly 定向 `TestAgent|TestPlatformAgent|TestCritiqueAgentProvider|TestInjectAgentContext|TestParsePinnedAssetVersion|TestRunMaintenance|TestRunDispatchLoop|TestPlatform_M1NonCanvasHTTPEntry|TestPlatform_CritiqueProductionFlow|TestPlatform_DramaPackageRoundtripFlow` **`-race` PASS（171s）**；arch capability/agent、assembly 0 findings。`vm3-e-agent-pg-live.log` → 隔离 PG17 **`-race -tags pg_live` 19/19 PASS**（含新增 `TestPG_Live_AgentCleanupRetainsUnresolvedEvidenceAndScansPastIt`、并发/锁/清理）；临时 `bashart-master-pg9` 已删、日志无 DSN。`vm3-e-v1.log` → E 后重建 `v1_live` binary 复跑 V1 真实链 **PASS（2.17s）**，同一 evidence 仍为 upstreamCalls=2 / balanceDelta=39 / eventSeqs 1..10 / terminal 后 release trace 仅内部。
- **E 边界**：停用前已进入 in-flight 的单次 ToolAdvance 或已 accepted/claimed model-step 可能完成并带证据结算（新 send/claim/dispatch/worker frame 拒绝）；abandoned control release 8 次后保留 run/session 等人工收敛；`RunOccupancy` 真实 Task 适配器尚无专门 SQLite 集成用例（新增使用真实 graph 的 `agent_lifecycle_test` 覆盖停用发送/派发/激活，Task.InFlight 端口由 fake 单测覆盖，需在 F1/V3 中核对或补证）。E 未改 `cmd`/migrations/identity。

## 16. R02b 目标更正与只读迁移盘点（暂不实施）

- 用户 17:20 更正：**旧版 R02b（把五包搬进 Go `backend/capability/agent`）撤销，不执行**；真实目标是把 `backend/capability/agent` 职责迁入独立 `agent/` Worker 进程。按“方案待确认、暂不按猜测跨进程改代码”要求，本轮只做了只读盘点（未改任何旧 R02b 目录/代码、未建兼容壳）：`.superpowers/sdd/master/agent-process-migration-inventory.md`。
- 盘点要点：当前 Go 拥有 agent 的 12 张表/SQL store、会话/队列/Run/快照/事件/审批/回执/清理、定义解析、快照/接管恢复、worker HTTP 帧服务、管理 HTTP/SSE、model-step Task/Billing、工具/context 执行与授权；`agent/` 是 Node 22 TS Pi Worker，只通过 `/internal-agent/*` 与 Go 交互，无 DB/凭据。五包 `tools/toolbox`、`agentmemory/rule`、`agentprofiles/*`、`agentreceipt/projection` 当前无生产调用方，`agentcontext` 已接入 assembly/业务 context provider。候选方案（独立 Go agent daemon + 现有 Node Pi Worker、或现有 Node Worker 接管全部 TS 职责、或分阶段入口迁移）及用户需确认的 9 个决策点已列在盘点文件；确认前不推进 R02b 代码。V2/V3/F1 仍未完成。

## 17. PR #23 DRAFT · R02b 正式实施启动：B01/B02 + B03–B06 并行

- 用户已批准 D1–D5（`F:\codex workspace\bashart-R02b-agent-worker-review-20261217.md` v1.1），新指令取代旧稿“等待确认/仅盘点”：**现有 Node/TS Pi Worker 接管 Agent 管理、编排与专属 12 表存储；Go 保留公共 `/agent/*` 网关、可信授权与平台能力；不建 Go daemon、不执行旧 Go 目录合并。** 按 B01→B02→并行 B03–06 实施至迁移/回退演练、V1/V2、退役与 V3；旧 Go 路径在 B11 迁移放行前保留单写，不双写。D09 未裁定部分单列；保护未跟踪 05 施工单；不推送/不合 main/不改 PR/不碰生产或 Canvas。
- **B01** `d8c0973`：`2026-12-17-r02b-b01-migration-map.md`（HEAD b76492c 差异、实际挂载路由与声明方法缺口、10 帧新归属、E 后 store 依赖/双库与 PG 测试映射）。已挂载 `/agent/*` 路由实际 13 个方法/路径；`Sessions.List/Get/History/Rename` 仅声明未挂载、不新增公网入口。
- **B02** `124267c` + 共享助手 `0dc239f`：`2026-12-17-r02b-b02-worker-contract.md` 冻结网关→Node 私有管理、Node→Go `/internal/platform/agent/v1/*`（owner/check、profile、control submit/claim/renew/release、model-step、tools/invoke、tools/result、context/fetch）、双向服务身份+用户委托、Go 批准凭证 HMAC、错误/超时/查回、Node 独占 12 表与 Go 平台操作记录、以及跨库租约接管条件（写权限上界=Task expires−skew、登记先于执行、旧写权未过期不登记新持有者、计划内先封旧写者再释放 Task、Go 每次外部调用实时 Fence、撤销屏障边界如实记录不冒充即时一致）。共享合同助手在 `backend/assembly/agentworker_contract.go`（unexported 供 assembly 内 B05/B06 使用；B04 独立包按同格式实现，主控后续核对统一）。
- **并行子代理**（均原生非 Astra、各自共享工作树、不碰 Git/VM3）：`b03-agent-store`（`agent/src/store/**`、`agent/migrations/**`、store 测试与 DB 依赖；Node 双库/迁移/租约/清理/导入基础）；`b04-go-gateway`（`backend/capability/agentgateway/**` 根：公共代理/SSE/委托/批准凭证/owner check）；`b05-go-execution`（`backend/assembly/agentworker_execution*.go`：控制租约 submit/claim/renew/release + model-step）；`b06-go-tools`（`backend/assembly/agentworker_catalog*.go`/`tools*.go`/`context*.go` + `backend/capability/agentgateway/operations/**` + 新迁移 `00045_agentgateway.sql`：profile/tools invoke+result/context/操作账本）。主控保留 `agentworker_contract.go`、装配接线、Node B07–B10、迁移/回退、V1/V2、退役与 V3。
- 当前看板已标记 PR #23 DRAFT；M1/V2/V3/F1 仍未达标，旧 Go 路径仍唯一写者。

## 18. B03–B10 落地与新边界 V1 真实通过（2026-12-17 晚）

- **B03** `51b7120`：Node 独占 Agent store/迁移（`agent/migrations/0001_baseline.ts`、`0002_control_lease_and_credentials.ts`、`agent/src/store/**`；独立 schema/角色/文件、SQLite+PG17；PG live 由 B03 测试创建 `agent_b03_*` schema）。本地 SQLite 测试 39/39；VM3 PG live `vm3-b03-store-pg-live.log` PASS；代码与后续 TS 合批全量 **281/282 PASS**（1 skip 为不带 DSN 的 PG 占位）。
- **B04–B06** `ab6b281` + 测试修正 `3b85dd9`：Go 新平台/网关 `backend/capability/agentgateway/**`（公共 `/agent/` 网关、SSE 流、owner check、委托 HMAC、批准凭证；独立 `operations` 账本与迁移 `00045_agentgateway.sql`）；`backend/assembly/agentworker_execution*.go`（control submit/claim/renew/release + model-step；Task/Billing/模型/资产权威）；`agentworker_catalog/tools/context*.go`（profile/tools.invoke/tools.result/context.fetch；12 工具目录基线）。VM3：`vm3-b04b06-go-race.log`（B05/B06、operations、migration、arch PASS，B04 首个测试因非规范 header map 失败）、`vm3-b04-gateway-race-2.log`（B04 全 PASS）、`vm3-b06-operations-pg-live.log`（PG17 账本 4/4 PASS）；`arch --quiet` 0 findings（移除 B05 导出后置 hook、导出命令改经 assembly）。
- **B07/B08** `35d0876`/`d174db6` + 修正 `31da316`：Node 私有管理面/SSE/审批读取与 15 个挂载路由；平台 v1 客户端；调度器/控制租约登记/续租/接管/维护；真实 Pi loop 运行桥接；`agent/src/server.ts` 新 runtime 选择。B07/B08 原测试见 `vm3-b03b08-ts-all-2.log`（246 tests: 245 pass / 1 skip），修复 B07 早期响应体 drain 与 DELETE 测试 Content-Length。已知边界：计划交接仅 expiry 接管（无 seal API），无 in-flight 端点时 cleanup 保守保留。
- **B09** `cd2b369`：`agent/src/agentcore/**`（静态 Node profile/Go profile 收窄、冻结 snapshot + `resolveSendDefaults`、context runner/enricher、同 run + continuation recovery），纯内存测试 36/36；`vm3-b09-agentcore-tests.log` PASS。已知边界：Snapshot 无 system_prompt 字段（B10 每步注入）、skills 默认空、工具 description 不进快照、context 去重缓存仅内存。
- **B10** `882ac07`：Go `AttachAgentWorker` 装配 `/agent/` 网关 + owner check + B05 五端口 + B06 四端口 + 新 E3 `POST /internal/platform/agent/v1/control/inflight`；`cmd/server` `BASHART_AGENT_RUNTIME_MODE=legacy|worker` 单写切换（默认 legacy 至退役批，worker 不启 Go Agent 调度/不写旧表）；Node `agent/src/server.ts` CLI 默认 wiring（platform/builder/recovery/context enricher、B07 接 platform 解析 send profile 默认值、B08 runtime bridge modelStep enricher hook、平台客户端 `taskInFlight`）。TS 全量 VM3 `vm3-b09b10-ts-all.log`：282 tests、281 pass、1 skip、0 fail。
- **R02b 新边界 V1** `vm3-b10-v1-worker.log`：真实 Go 网关/平台 HTTP + 独立 Node 管理/Agent SQLite 进程 + 真实 Pi 子进程 + 受控模型 + 真实 Critique；`TestAgentWorkerBoundaryApprovedToolContinuation` **PASS 2.51s**。证据：`session=7f1e356c…`、`run=run_a9f22b62…`、steps 2 个不同、approval `apr_6fe841…` 被批准并消费、Go/Node operation key 同为 `op_3932d398…`、controlTask + 2 modelTasks、upstreamCalls=2、balanceDelta=39、事件 seq 1..7 kinds `[tool_call tool_batch status tool_result status text_delta terminal]`、Node release=`succeeded/1`、**Go 12 张旧 Agent 表 0 行**。该 V1 证明 Node 实际持管理面/存储写权、Go 不调度且不写 Agent 表；旧 V1 证据仅作回归参照。
- **仍待**：B11 跨库 S0–S4 迁移/回退演练；B12 新边界 V2（两 Go+两 Node、PG/Redis、双副本接管/断流/回执间隙/撤权/停用交错）；B13 退役旧 Go Agent 实现与文档/守卫同步；B14 V3 与 M1 硬门/F1。D09 未裁定项仍单列。

## 19. B11 S0–S4 迁移/回退演练（SQLite + PG17）

- 新增 `agent/scripts/migration-drill.mjs`（`npm run drill:migration -- --dialect sqlite|pg`）：S0 夹具覆盖历史会话、运行中 Run、终态待释放、待批、旧 approved 无凭证（不自动执行）、intent 回执/未知结果、软删会话保留证据、长期记忆；S1 排空后只读高水位/表 hash 不变；S2 备份→恢复→12 表 export/import/verify；S3 切换后只读校验零副作用 + 写入一个可表示的 memory 新记录；S4 演示旧备份无新记录，在新建恢复库上先恢复旧备份再增量 upsert 保留新记录（流程约束不覆盖新目标；**无自动拒绝覆盖守卫**）；不可表示控制态=停写/前向修复（边界写入脚本输出）。
- **VM3 SQLite** `vm3-b11-drill-sqlite.log`：`ok=true`，S0/S1/S2 hash `fcbfb945…` 全一致；S3 hash `bed6a2e8…`；S4 反向同步 hash 等于 S3、新 memory 保留。**VM3 PG17** `vm3-b11-drill-pg.log`（临时容器 55488 + 独立 `agent_drill_*` schema，trap 清理）：`ok=true`，hash `919d22b0…` → `8be93f3a…` 全一致。两者均只启动单写者，未与旧 Go 或 Node 调度器同时写；legacy 00034–00038 升级由 `store-migration.test.ts` 另行覆盖。

## 20. B12 新边界 V2 真实通过（两 Go + 两 Node）

- `backend/assembly/platform_agent_worker_v2_live_test.go`（`-tags v2_live`）：两套独立 `BuildPlatform`（独立 DB 连接池，共享真实 PG17 与真实 Redis KV RESP 适配器）；两 Node 子进程共享 Agent PG schema（独立 `agent_v2_*` schema，由 Node 迁移 CLI 创建）；受控模型 + 真实 Critique。
- VM3 `vm3-b13b-v2.log`（最终 B13 树上重跑，15.15s PASS；曾 `vm3-b12-v2-2.log` 首过）：holder `node-worker-a` 在 pending approval 时被 kill；survivor `node-worker-b` 在 Task 租约到期后 epoch 1→2 / fence 2→3 接管；保留 SSE 断流（首次仅读至 `tool_call` 后关闭）并 `Last-Event-ID: 2` 续读 ids `[3 4 5 6 7]`，strict > cursor 且 terminal 最后；survivor 的 `tools/invoke` 响应在 Go 提交后由故障代理丢弃（`faultInjected=true`），Node 经 `tools/result` 取回已成功结果并完成 receipt，不二次调用；上游调用 2 次、bad=0、`sawToolResult=true`；Critique cancel 一次；Go tasks control=1/model=2，两单 settled 且各 1 条 `order_settle`，balanceDelta=39；Go 平台操作账本 1 条 succeeded；Node run 终态 succeeded、release released/succeeded attempt≥1、epoch/fence 递增，approval/credential/consumed/receipt 各 1，事件 `[tool_call tool_batch status tool_result status text_delta terminal]` 唯一 terminal；owner 置 suspended 后新发送 4xx 且 Agent sessions/messages 行数不变、上游仍 2。初跑失败因测试冻结 Go 时钟使租约永不过期，已改为真实推进时钟；非测试代码缺陷。

## 21. B13 退役旧 Go Agent 实现与 B14 V3 证据

- **退役（提交 `be59973`）**：删除 `capability/agent`（仅留无代码 `capability/agent/doc.go` 作 G6 历史迁移 00034–00038 归属标记，`arch --quiet` 实测 0 findings）、`capability/agentcontext`、`capability/tools/toolbox`、`capability/agentmemory`、`capability/agentprofiles`、`capability/agentreceipt`、旧 assembly `agent_runtime/context/definitions/tools.go` 与全部旧 Agent 测试、`foundation/agentprotocol`（仅保留 assembly 11 个错误码常量）。中性契约迁至 `foundation/toolcatalog`、`foundation/turncontext`，critique/drama context provider 与 B06 改引新契约；B05 模型步类型收敛为 assembly 内 `agentWorkerModelStep*`；`cmd/server` 删除 legacy 模式/`BASHART_AGENT_WORKER_TOKEN` 旧鉴权/旧 dispatcher，只挂 `AttachAgentWorker`。旧 `/internal-agent/*` 与旧 `/agent/*` Go handler 均不再存在。B12 V2 测试与 B14 文档/合同 cases 同在 `be59973`。
- **关联修复**：`billing_refund_restore_test.go` 两个 Restore 测试补冻结 input/cached/cache-write 价格（R07 已有校验；不改 billing 逻辑），独立与全包重跑 PASS；`cmd/server` 启动测试注入强制 worker 配置后 PASS。
- **VM3 Go 证据**：`vm3-b13b-go-tests.log`：`foundation/toolcatalog`、critique/drama surface agent、`./assembly` 全测（21.2s）、`./cmd/server`、`./migrations`、`capability/agentgateway/...` 全 PASS；race 子集 `TestAgentWorker|TestNewAgentWorkerPlatform|TestRestore_` 66.8s PASS；`go run ./scripts/arch --quiet` **0 findings/no baseline/no exemptions**；`go test ./scripts/arch` PASS；`go run ./cmd/export-agent-tool-schema` 与 `agent/harness/TOOL_SCHEMA.json` `cmp` 字节一致（12 tools）。`vm3-b13b-v1.log` V1 2.51s PASS；`vm3-b13b-v2.log` V2 15.15s PASS。
- **V3 功能证据**：`vm3-b14-v3.log` 中 `TestPlatform_M1NonCanvasHTTPEntry`、`TestPlatform_CritiqueProductionFlow`、`TestPlatform_ProjectAssetAndArchiveFlow`、`TestPlatform_ProjectOccupancyReportsDramaRelated`、`TestPlatform_DramaPackageRoundtripFlow`、`TestPlatform_RegisterTaskSinkIsVisibleToTaskDelivery`、`TestTaskAndWorkbenchContractSuites`（task/workbench 合同套件）、`TestWorkbench_RealHTTP_SQLite_EndToEnd` 全 PASS；`TestPlatform_DramaComposeRendererFlow` 首跑因容器无 ffmpeg skip，随后在 `bashart-backend:6a19bbe` 以 `BASHART_DRAMA_FFMPEG=ffmpeg` 实跑 `vm3-b14-drama-compose.log` **PASS 0.89s**。`vm3-b14-contract.log` 共享 `cases.json` 测试 PASS + `go build ./capability/... ./modules/... ./foundation/... ./assembly ./cmd/...` 分区构建 PASS。
- **文档/合同**：新增 `docs/greenfield/04-r02b-agent-worker-process-migration.md`；02/03 alignment、Gen2 agent-sdk-v2/interfaces 顶部标注 R02b 归属变更；B02 合同追加 §8 实施补记；`contracts/agentworker/v1/cases.json` 固化共享正反例。`05-slice4-agent-execution-plan.md` 未跟踪施工单保持原样未写。
- **未执行/未宣称**：F1 集中 review 未跑（M1 其他硬门/D09 未裁定项仍单列）；CI 未触发（未推送）；Canvas/S5 UI/生产 cutover 不在范围；旧 00034–00038 历史迁移与旧数据/生产 DB 不删；旧平台测试仅重跑受影响包，历史 PG live 证据对未改动模块复用。

## 22. Round 2 补充：V2 旧代次零写入 / E3 实端 / 审批闸门撤权 / S5 恢复清单

- 新增 [stale-guard-probe.mjs](F:/bashart/agent/scripts/stale-guard-probe.mjs)：用旧 `workerId/fence/epoch` `LeaseGuard` 打开共享 Agent PG 并尝试 guarded append；V2 在 takeover 后实跑，返回 `lease_lost` 且 `agent_run_events` 旧探针 `event_id` 行数 **0**（`staleRows=0`）。
- V2 扩展（`vm3-b12-v2-ext.log`，16.92s PASS）：在首个 pending approval 阶段调用真实 Go `POST /internal/platform/agent/v1/control/inflight`（服务 token + contract）→ `true`；终态释放后轮询 → `false`，直接验证 E3 Task.InFlight 与 Node 的 `PlatformClient.taskInFlight` 线协议。另新增第二个真实 Run（新 session/新 review target），首步 model 调用后 pending approval；停用 owner 后新发送 4xx、Agent sessions/messages 不清增；尝试批准返回 `401`（审批闸门拒绝），随后 `review2=pending`、`goJournal2=0`、`nodeReceipts2=0`、上游仍 `3`（首 Run 2 + 第二 Run 首步 1），无工具副作用/二次模型步。**未验**：在途 model/tool 调用期间撤权交错、扣费后/终态前或释放前中断、丢通知。
- 仍保持的边界：V2 的两 Go 为同进程两套独立 Platform 装配（共享真实 PG/Redis），两 Node 为真实独立子进程；`F1` 与 `D09` 仍未执行/裁定。S5 清单 [06-r02b-s5-recovery-checklist.md](F:/bashart/docs/greenfield/06-r02b-s5-recovery-checklist.md) 冻结旧可部署坐标 `9349844`（已验证含 legacy 运行时；当前 HEAD 已移除），记录切换前备份恢复、已有新写入的禁止覆盖/前向修复边界与核验项；旧数据/生产操作未执行。

## 23. F1 唯一集中代码 review（已完成，本地 DRAFT）

- 冻结：基线 `b76492c`、评审快照 `46f7b36`；独立只读原生子代理 `f1-reviewer` 评审差异 234 files；结论 ISSUES FOUND（1 high / 2 medium / 2 low，无安全绕过/数据丢失 blocker）。修复提交 `d160dc1`（12 files +103/−25），完整记录 [2026-12-17-r02b-f1-review-record.md](F:/bashart/docs/superpowers/plans/2026-12-17-r02b-f1-review-record.md)。
- **F1 HIGH**：Node `canonicalJson`/`argsDigest` 与 Go `json.Marshal` 对 `< > &`/U+2028/29 转义不一致 → 含这些字符的正常写工具审批在 `tools/invoke` 403。修复：Node `tool-runtime.ts`/`agentcore/util.ts` 镜像 Go 的 `\u003c/\u003e/\u0026/\u2028/\u2029`；`contracts/agentworker/v1/cases.json` 增共享 `args_digest_vectors`（canonical+sha256），Go `TestAgentWorkerContractCasesFile` 与 Node `scheduler-tool-runtime.test.ts` 同读断言；`vm3-f1-go-fixes.log`/`vm3-f1-ts-fixes.log` PASS，V1 `vm3-f1-v1.log` 2.52s、V2 `vm3-f1-v2.log` 16.93s、全 TS `vm3-f1-ts-all.log` 282/283（1 skip）PASS。
- **F2/F3 声明收紧**：V2“撤权”仅到 pending approval 时停用后批准 401 + 零副作用，未验在途调用撤权/扣费后-释放前中断/丢通知，已写入已验/未验清单；S4 删除 `overwriteOldBackupRefused`/`preWriteRollbackAvailable` 字面量，改为流程约束+新建恢复库 upsert，重跑 `vm3-b11-drill-sqlite-2.log`/`vm3-b11-drill-pg-2.log` 均 ok=true（S4 无硬编码拒绝字段）。06 恢复清单同步改“无自动拒绝覆盖守卫”。
- **F4**：Node `main` 完整旧式 worker 配置改退出 2（`legacy /internal-agent worker configuration is retired`），不再静默轮询；`server.test.ts` 新增断言；`runWorker`/旧 bridge 模块仅留作历史合同测试对象（残余边界）。
- **F5**：Go `VerifyControl` 增 `lease.CancelRequested` → `lease_lost`（与 model-step 一致）；无公开 cancel 端点故无 live 专门用例，列为缺口。
- **F1 后守卫**：`vm3-f1-arch-schema.log` — `go build ./...`、`arch --quiet` 0 findings/no baseline/no exemptions、离线 12 工具 `cmp` 字节一致。V3 单次说明：`vm3-b14-v3.log` 首次含 contract 相对路径 FAIL + ffmpeg SKIP，分别由 `vm3-b14-contract.log`/`vm3-b14-drama-compose.log` 重跑 PASS，无一次全绿日志。
- **E3 硬门补证**：V1 扩展 `vm3-f1-e3-v1.log`（2.63s PASS）真实 SQLite/Node/Go 链：`SubmitControlLease` 注入在飞 `agent.run` probe Task → 公共 DELETE 会话仅软删保留（`e3SoftDeleteRetained=true`）→ `CancelTask` 取消 probe → Node 维护 `cleaned=1`、session/messages/runs/events 全 0（`e3CleanupPurged=true`）。此前 E3 端到端 live 缺口关闭；首次尝试用 `SubmitForPrincipal` 被设计拒绝（unbilled control lease 需 `SubmitControlLease`），改调用后通过。
- **残留清单见 F1 记录 §4**（V2 未验故障点、两 Go 同进程装配、D4 签发前独立比对、对称委托密钥、到期接管/撤销屏障、Node 旧 bridge 残留、E3 跨进程清理 live 缺口、S4 无自动拒绝守卫、AgentCore 缓存/技能/system prompt/多轮续聊 live、时钟/配置、F5 测试缺口、Canvas/CI/D09/生产未执行）；**不宣称完整 S4 已通过**。
