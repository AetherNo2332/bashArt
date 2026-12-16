# S4 Agent SDK 2.0 施工台账（2026-12-17，lead/dsh）

基线：`main@a34a36d` → 隔离分支 `feat/s4-agent`（本地，不推送/不合入）。工作区原有未跟踪施工单 `docs/greenfield/05-slice4-agent-execution-plan.md` 保留原样。

| 批 | 任务 | 状态 | 改动 | 证据 | 阻塞与下一步 |
| --- | --- | --- | --- | --- | --- |
| B1 | T01 | 已验证（文档核对） | `docs/superpowers/plans/2026-12-17-s4-agent-baseline.md`；用临时索引复核 m6 工作区 16 文件 +570/-25，含 janitor 退避/停靠与 pause/claim 修复 | 只读核对：`git --git-dir=F:\DevProjects\bashArt\.git --work-tree=<old> ...`；无构建 | — |
| B1 | T02 | 已验证（合同冻结） | `docs/superpowers/plans/2026-12-17-s4-contract-freeze.md`：toolapi↔旧 SDK 类型映射、错误类别、A/B 对应表 | 复核 main 无 Task/Canvas；s2b 有 `api.ControlPlane` + 具体 Module `ClaimNext/...` 但无 api 级 renew/claim 端口；pr15 有未冻结 canvas `Read/Write/Subscribe` | 依赖 A/B 阻塞见文档 §4 |
| B1 | T03 | 已验证（Go+TS 共例） | `contracts/agentprotocol/{agentprotocol.schema.json,examples/cases.json}`；`backend/foundation/agentprotocol/protocol.go`（严格解码 + 错误分类）；`agent/src/protocol.ts`（TS 严格校验）；`agent/src/bridge.ts`（帧客户端） | 见 B1 测试记录 | — |
| B1 | T04 | 已实现（`go build`+`go vet` 通过；契约语义待 contracttest） | `backend/capability/agent/api/{contract,dto,deps,errors}.go`；`backend/modules/critique/api/{contract,errors}.go` | 见 B1 测试记录 | contracttest 归 T05 后补 |
| B1 | T13（前 2/3） | 已实现：Node22 TS 工程 + 锁文件 + bridge 帧客户端 + protocol 校验；worker 目录/编排未开始 | `agent/{package.json,package-lock.json,tsconfig.json,.gitignore}`、`agent/src/{protocol,frames,bridge}.ts`、`agent/test/{protocol,bridge}.test.ts` | typecheck PASS、protocol 4/4、bridge 6/6 | 下一步 T14/T15/T16–T21 |

## B1 测试记录

- 目录：`F:\bashart\backend`
  - 命令：`go test ./foundation/agentprotocol -run 'TestSharedCasesValidate|TestErrorTaxonomy|TestValidateRejectsMalformedBytes|TestValidateBounded' -count=1`
  - 结果：`ok bashart/backend/foundation/agentprotocol 0.881s`（共享正反例 39 条覆盖 claim/renew/cancel/snapshot/model-step/tool-batch/tool-advance/compaction/events/terminal/error 及 unknown_field、unsupported_version、missing_field、invalid_type、invalid_value、invalid_error_class）
  - 命令：`go build ./capability/agent/... ./modules/critique/... ./foundation/agentprotocol/...`、`go vet ./capability/agent/api ./modules/critique/api ./foundation/agentprotocol` → 通过
- 目录：`F:\bashart\agent`（Node v26.1.0，npm 11.13.0；`npm install --no-audit --no-fund` 成功，237 packages，锁文件已生成）
  - 命令：`npm run typecheck` → PASS
  - 命令：`npm run test:protocol` → 4 pass / 0 fail
  - 命令：`npm run test:bridge` → 6 pass / 0 fail（claim 严格帧+Bearer、十路由、401/403 stop、error 帧 retryable 分类、AbortSignal 中断、超时重试与 token 不泄漏、畸形 result 帧拒绝）
- 未执行：VM3 远端验证（本批只读+本地纯函数/单测，无服务/DB/共享资源；按施工单"只读核对、文档编辑无需启动服务"处理）；双库/PG live 未涉及（无 SQL 改动）。

## B1 阻塞（单列）

| 依赖 | 缺口 | 归属 | 影响的后续任务 | 退出条件 |
| --- | --- | --- | --- | --- |
| A / Task | main 无 `capability/task`；`feat/s2b@3e293e8` 未合入，且 `api.ControlPlane` 只有 Submit/Quote/Snapshot/TypeForCapability；`ClaimNext/FenceClaimed/MarkAccepted/CompleteClaimed/FailClaimed` 只在具体 `*task.Module`；`api.Store` 无 renew/heartbeat；无 api 级 worker 租约端口与按步取消/结算 | S2 Task 负责人 | T05–T12、T15 真租约集成、T27、T30、T35 | Task `api/` 暴露可注入的 Claim/Renew/Release/Fence + 按步计价结算接口并在 main 可用 |
| A / Billing | 每模型步 token 报价（agent↔billing 适配）未在施工中验证 | S4（T27）+ billing 适配 | T27 | 用现有 `Quoter.Quote` + `OrderManager.Reserve/Settle/Refund` 走通，再写持久 usage |
| B / Canvas | main 无 `modules/canvas`；`pr15-canvas-demo@186e139` 的 `api.Read/Write/Subscribe` 未入 main、未冻结，无授权/回执冻结 | S3 Canvas 负责人 | T31、T34、T36 业务路径 | Canvas api 冻结并可在 assembly 注入 |

不因 A/B 阻塞而造假：不写"生产占位"的 claim/lease 实现，不跳过硬门断言。

## 复用规则

同实现/依赖/环境/用例的既有结果直接引用本台账；修复只复跑受影响用例。集中审查最多一轮（T37），现在不做逐任务 review。

## B2（VM3 验证）：T14/T15 骨架 + Task 适配可行性

| 批 | 任务 | 状态 | 改动 | 证据 | 阻塞与下一步 |
| --- | --- | --- | --- | --- | --- |
| B2 | T14（部分） | 已实现并 VM3 验证 `worker/session.ts`、`worker/event-scheduler.ts`、`worker/config.ts`；`server.ts` 待 T21 串起 | 无配置不领取（readWorkerConfig→null）、配置不全显式报错且不泄漏 token；并发/预占/分组/drain；空队列按 retry_after_ms 或 wake 等待不忙轮询；领取失败归还预占 | VM3 node:22.19.0-alpine：typecheck + 5 个测试文件 25/25 PASS（见下） | `server.ts` 接入在 T16–T21 后；真实租约依赖 A |
| B2 | T15（骨架） | 已实现 `worker/lease.ts`（续租定时、AbortSignal、retryable/stop 分类、停止清理），用 fake bridge 单测；**真租约集成暂缓** | LeaseKeeper：到期 abort lease_lost、cancel_requested abort canceled、stop 清 timer、可重试失败 TTL 内退避重试 | VM3 node lease.test.ts 5/5 PASS | 生产续租需 Task api RenewClaimed（TASK-G2），A 未满足时不做生产接线 |
| B2 | T16–T21 | 待做 | 下一步：T16 会话恢复/历史/系统提示；T17 Pi 会话执行入口；T18 model-step 流适配；T20 compaction/checkpoint；T21 server 串起调度与 runner | — | T19 依赖 T11(A)；T15 真租约待 A |

### B2 · VM3 测试环境（隔离，可复用）

- 主机：`192.168.90.200`（`myserver`，user `kemove`）；只读探测确认无 bashart 工作树、默认 PATH 无 go/node；docker 可用。
- 隔离目录：`/home/kemove/s4-agent-vm3-20261217/{src,gocache,gomod,gopath,npm,go-dl}`；源码由 `git archive HEAD` 打包 `scp` 上传到 `src.tar.gz` 后解到 `src/`（不是 git 仓库，只用于测试）。
- Go 工具链：官方 `golang:1.25` 镜像 + 挂载 `/home/kemove/s4-agent-vm3-20261217/go-dl/go`（从 golang.google.cn 下载的 go1.26.0 linux-amd64 解包）到 `/usr/local/go`；`GOTOOLCHAIN=local`。直接 `golang:1.25` 走 GOTOOLCHAIN=auto 下载 go1.26 在本机网速下 15 分钟未完成（已 kill 该容器），故改用镜像下载 tarball。
- Node：`node:22.19.0-alpine` 独立容器，`/root/.npm` 用隔离缓存；首次 `npm ci` 成功（212 packages，19s），后续直接 build/test。
- 运行方式：`docker run --rm --name s4-agent-... -v <isodir>/src:/src -w /src/agent ... node:22.19.0-alpine sh -c "npm run typecheck && npm run build && node --test ..."`；Go：`docker run --rm ... -e GOTOOLCHAIN=local ... golang:1.25 sh -c "go version && go test ..."`。全部 `--rm` 独立命名容器，未动 VM3 上既有服务/容器/数据库。

### B2 测试命令与结果（VM3）

- 目录 `/home/kemove/s4-agent-vm3-20261217/src/agent`（容器 `s4-agent-node4`）：
  - `npm run typecheck` → PASS
  - `npm run build && node --test --test-timeout=30000 dist/test/protocol.test.js dist/test/bridge.test.js dist/test/runtime-config.test.js dist/test/worker-session.test.js dist/test/lease.test.js`
  - 结果：tests 25 / pass 25 / fail 0 / cancelled 0 / skipped 0（duration 719ms）。覆盖：协议 4、bridge 6、runtime-config 4、worker-session 6、lease 5。
- 目录 `/home/kemove/s4-agent-vm3-20261217/src/backend`（容器 `s4-agent-go2`，`go version go1.26.0 linux/amd64`）：
  - `go test ./foundation/agentprotocol -run "TestSharedCasesValidate|TestErrorTaxonomy|TestValidateRejectsMalformedBytes|TestValidateBounded" -count=1 -v`
  - 结果：4/4 PASS，`ok bashart/backend/foundation/agentprotocol 0.012s`
- 修复记录（只复测受影响项）：TS 首轮 typecheck 因 FakeTimers.now 字段与方法冲突、deferred<void> 类型、Map gate 类型失败；第二轮 worker-session 两处断言（queued 计数应为 2/3、failed-claim 用例显式 pollIntervalMs=10）失败。修复后仅重跑 VM3 同一 TS 测试文件集 → 25/25 PASS；未重跑 Go（无 Go 改动）。首轮失败的具体原因均在测试代码，不在生产代码。
- 本地历史：B1 的 Go/TS 本地结果保留为本地证据（按纠正要求不补跑）；后续测试全走 VM3。

### B2 随之核对到的 Task 适配缺口（详见 `docs/superpowers/plans/2026-12-17-s4-task-adapter-feasibility.md`）

- `store.ClaimNext` SQL 未按 consumer/capability 过滤且 `assembly/workbench_worker.go:119` 也调用无范围 `ClaimNext` ⇒ **双向隔离**必须由 Task 所有者做，过滤须在 SQL `LIMIT 50` 之前，否则饥饿。
- 缺 `api` 级 fenced renew / owner 取消；Run 租约与模型步 Task 租约未区分；`FailClaimed` 的 40 分钟仅是 Billing 扫描资格非必退；`CompleteClaimed` = Settle 成功 → FinishTask，两者间中断须恢复幂等（不能重复 Settle）。
- A 未满足：只做契约/设计/测试骨架；T15 真租约与依赖 A 的生产接线暂缓。

## B3：T16–T18/T20 独立契约与测试骨架（T21 调用图，未启生产）

| 任务 | 状态 | 落点 | 证据 | 边界 |
| --- | --- | --- | --- | --- |
| T16 | 契约/测试骨架 | `agent/src/worker/history.ts`：`activeBranch`（leaf→parent 有效分支、null 空分支、未知回退最后 entry、环路停止）、`assertFrozenVersion`（`definition_mismatch` stop） | VM3 node:22.19.0-alpine：runner-contracts 7/7 PASS | 未落真实 Pi session 恢复/Pi entry 重建 |
| T17 | 契约骨架 | `agent/src/worker/runner-contract.ts`：`PiSessionExecutor`、`RunOutcome`；`RunnerBridge` 由 `AgentBridge` 结构性满足（类型断言） | 同上（typecheck + 类型断言） | 未写 `createAgentSession`/`session.prompt`/`runLease` |
| T18 | 契约/测试骨架 | `agent/src/worker/model-stream.ts`：`stepIdFor(runId,index)` 稳定 step id（`ms_`+sha256）、`TextDeltaAccumulator` 分片重组/尾差/重写 | 同上 | 未写 Pi stream adapter、未接 model-step 调用 |
| T20 | 契约骨架 | `runner-contract.ts` `CheckpointCandidate`；缺口登记 T20-G1（仅 summary，无 Pi entry checkpoint） | 设计文档 | 未写 compaction/checkpoint 执行 |
| T21 | 入口调用图（设计） | `docs/superpowers/plans/2026-12-17-s4-runner-contract.md` §1（server→config→bridge→runLeaseSessions→runLease→LeaseKeeper→snapshot→PiSessionExecutor→model-step/tool-batch/advance/compaction→terminal） | 只设计，不含生产 server 领取链路 | 待 T15 真租约 + T19 才接 |

- VM3 测试（只跑受影响的新用例，不重跑 B2）：容器 `s4-agent-node5`，`/home/kemove/s4-agent-vm3-20261217/src/agent`：`npm run typecheck && npm run build && node --test --test-timeout=30000 dist/test/runner-contracts.test.js` → 7/7 PASS（duration 103ms）。typecheck+build 覆盖新增文件全局编译。
- 缺口登记（详见 runner-contract.md §3）：T16-G1 snapshot.history 只 role/content，无 tool_call_id/tool_calls/name，无法无损配对 Pi 工具调用结果；T16-G2 无既有 Pi session entries/leafId；T17-G1 Pi scratch 目录；T18-G1 canonical→model-step 多模态缺失；T20-G1 checkpoint 仅 summary。
- 本地 HEAD：B3 commit（runner-contract.md + runner-contract.ts/history.ts/model-stream.ts + runner-contracts.test.ts）。

## B4：T03↔T05/T09 恢复契约（T16-G1/G2、T18-G1、T20-G1 设计落地）

- 文档：`docs/superpowers/plans/2026-12-17-s4-recovery-contract.md`。
- 单一恢复真源：`snapshot.recovery`（`agent-recovery/v1`）—— entries（id/parent_id/run_id/role/content）、leaf_id、injected_message_ids、confirmed_seq、checkpoint；`snapshot.history` 仅展示投影，不得用于恢复。新增版解码器可解码无 recovery 的老快照；但旧严格解码器不能读新增字段（unknown_field）→ 滚动升级须先升级解码器。纯新增不 bump，protocol 仍 `agentprotocol/v1`；`recovery.format` 独立命名空间。可执行 Run 缺 `recovery` 或 format 不受支持时必须停止，不得回退 `history`（列入后续接线验收）。
- 结构：assistant tool_calls（含 args、可选 receipt_id）、tool entries（tool_call_id/name/is_error/可选 receipt_id）配对；content[] 有序多模态 parts：text 或 asset{ref,version,kind,mime_type?,alt?}（Go 授权的不透明 asset 引用，Worker 只透传，无 URL/凭据）。
- 活动分支：leaf→parent 链，null 为空分支；未知 leaf/parent 缺失/成环 → `broken_link`；非活动脏分支可复用 call_id，只校验活动分支；assistant 重复 call_id / 重复 tool 结果 / 重复 entry id / 重复 injected id → `duplicate_id`；tool 结果无匹配 call → `tool_call_mismatch`。
- 检查点：`{id,summary,through_entry_id,confirmed_seq}`；through 不在活动分支或 checkpoint.confirmed_seq > recovery.confirmed_seq → `stale_checkpoint`（新 stop 错误码；不得静默忽略重放）。
- injected_message_ids：已注入消息 id（唯一、必须在活动分支有 message_id 的 user/injected entry）；恢复不重复追加真人消息。新 stop 错误码：`duplicate_id`、`broken_link`、`tool_call_mismatch`、`stale_checkpoint`（Go ClassOf / TS STOP / schema error enum 同步）。
- 共享样例 39 → 55 条（按 5b2a084→3fbfdc9 的 cases.name 差集：新增 16 条 = 3 正例（snapshot_recovery_valid、snapshot_recovery_empty_valid、error_stale_checkpoint_stop_valid）+ 13 反例；原 39 条全部保留）。
- VM3 证据（只跑受影响窄测）：容器 `s4-agent-go3`：`go test ./foundation/agentprotocol -count=1 -v` → 4/4 PASS（ok 0.022s，含 55 条共享样例）；容器 `s4-agent-node6` 首轮 TS 因 snapshot verifyKeys 漏 allowed `recovery` 失败 1/4（已定位）；修复后容器 `s4-agent-node7`：`npm run build && node --test dist/test/protocol.test.js` → 4/4 PASS（93ms）。修复只复测受影响 TS 协议文件；Go 未重跑。本地只做 go build / tsc --noEmit 编译检查。
- T17-G1 仅记录隔离目录生命周期（mkdtemp per run → finally 清理，不写入快照/不共享全局），未实现。未启真实执行、未改 S2B、未扩三域。

## B5：T22 route catalog + 离线 TOOL_SCHEMA 导出（VM3 验证；G1 两条修复）

- 位置：worktree `F:\bashart-s4-agent`（分支 feat/s4-agent）；提交 `f200e09`（T22 tests+schema）→ `a6bbdd7`（G1 预算修复）。
- T22 落点：`backend/capability/agent/route/route.go`（`New(Deps{Providers})` 只读目录：拒绝 nil/typed-nil provider→ErrMissingExecutor；同名不同版本→ErrDuplicateName；同名同版本→ErrDuplicateVersion；保留域名 agent/system/internal→ErrReservedName；未知 approval 或 write+none→ErrInvalidSpec；名字格式/version/负 cost/非法 schema JSON→ErrInvalidSpec；Catalog 深拷贝按 name 排序；Lookup/Resolve 版本精确）；`route_test.go`；`backend/assembly/agent.go` `AgentToolProviders()` 显式注册点（目前空列表，T25/T26 填）；`backend/cmd/export-agent-tool-schema/main.go`（无 DB/无 env/无网络渲染确定性缩进 JSON + 末尾换行，`-out` 默认 `../agent/harness/TOOL_SCHEMA.json`）；`main_test.go` 字节级 stale 检查 + run 写字节断言；生成 `agent/harness/TOOL_SCHEMA.json`（0 tools，96 bytes）。
- G1 arch 首次（VM3 arch1）2 findings：`capability/agent/api` 78 symbols（>40）且 `capability/agent/route` 12 symbols / 4 methods（>10/3）。修复：① 把 DTO 值类型移到 `capability/agent/api/dto`（28 types），状态常量移到 `capability/agent/api/status`（16 consts），`capability/agent/api/contract.go` 保留 7 个门面/端口接口 + SessionRef/请求定义 + 5 个 Action 常量 + errors，Subscription 留在 api；② route 去掉 Invoke 方法（调用方 Resolve 后直接 provider.Invoke）、ErrInvalidPolicy 并回 ErrInvalidSpec、SchemaVersion 改为未导出的 schemaVersion。复跑 `go run ./scripts/arch --scope capability/agent` → **arch: OK (0 findings, no baseline, no exemptions)**。未改守卫阈值、未加豁免。
- VM3 测试（clean sync；容器 s4-agent-go4 / 之后 arch3 复跑）：`go test ./capability/agent/route ./cmd/export-agent-tool-schema -count=1 -v` → route 3 个测试函数（含 7 子用例）PASS，cmd 2 个测试 PASS（TestCommittedToolSchemaIsCurrent、TestRunWritesRenderedBytes）。修复后 arch3 同一容器再跑 `go run ./scripts/arch --scope capability/agent` + 两个测试包 → OK/ok。
- 重要 VM3 同步教训：之前用 tar 覆盖解包留下已删文件 `backend/capability/agent/api/dto.go`（旧归档遗留）→ arch 误读 79 symbols。已改为 root alpine 容器 `rm -rf /w/src && mkdir /w/src && tar -xzf ...` 干净解包（node_modules 是 root 拥有，需该方式）；本次 clean-sync 也删掉了 agent/node_modules → 下次 TS 测试需在容器里 npm ci（npm 缓存仍在）。
- 职责切换：自 2026-12-17 主控通知起 `backend/modules/critique/**` 归 C 线独占；本 worktree 未修改它（既有 T04 critique API 保留在分支/集成基线供 C 复用）。T33/T34 由 C；T32 只做注册/跨进程验收。

## B6：T23 skills/agentprofiles 版本校验、工具全名解析、授权上限与运行快照绑定

- 位置：`F:\bashart-s4-agent`（feat/s4-agent）；提交 `1de37eb`。仅新增 `backend/capability/agentprofiles/`（未碰 modules/critique）。
- 新增 `capability/agentprofiles/api/types.go`：`Skill{ID,Version,ContentHash,Tools(full names),Instructions}`、`Profile{ID,Version,SystemPrompt,ModelID,PermissionMode,AllowedTools,SkillIDs(MUST id@vN),MaxSteps,MaxCostMicrocredits,MaxOutputTokens}`、`Request{ProfileID,Version}`、`Snapshot{definition fields, Tools []toolapi.Spec, Skills[], CatalogHash, DefinitionHash}`（4 symbols，满足 api G1）。
- 新增 `capability/agentprofiles/profile/profile.go`（facade）：`Deps{Catalog []toolapi.Spec, Ceiling []string, Profiles, Skills}`、`New(Deps)`、`Resolve(Request)`、`Verify(Snapshot)`；错误 `ErrInvalid/ErrUnknownProfile/ErrUnregisteredTool/ErrOverCeiling/ErrDefinitionMismatch`。
  - New 校验：catalog 重名/无效；ceiling 必须在 catalog；skill id/version/content_hash；skill Tools 必须已注册且在 ceiling；profile id/version/model/permission_mode/limits；AllowedTools 已注册且在 ceiling；SkillIDs 仅精确 `id@vN`（不存在→ErrInvalid，重复→ErrInvalid）；skill 的 tool 必须在 profile AllowedTools（否则 ErrOverCeiling）；所有持有 slice 深拷贝，不改 caller 输入。
  - Resolve 仅按精确 `(ProfileID,Version)` 冻结；Tools 按 name 排序的深拷贝、Skills 按 SkillIDs 顺序；`CatalogHash=sha256(marshal(sorted tool specs))`、`DefinitionHash=sha256(marshal(snapshot with DefinitionHash blank))`。
  - Verify：重新 Resolve 同版本；版本缺失/内容变更/工具规范（含 version/schema）漂移/快照被篡改/自哈希不符 → ErrDefinitionMismatch（stop）；绝不回退到最新的 profile 或目录；不返回 `latest`。
- VM3（容器 s4-agent-go5，clean-sync 后）：`go test ./capability/agentprofiles/... -count=1 -v` → **PASS**（5 个顶级测试：Freeze/Verify、11 个子用例拒绝未注册/超 ceiling/unknown skill/duplicate/invalid limits、Drift 5 种、精确版本、防别名；ok 0.006s）；`go run ./scripts/arch --scope capability/agentprofiles` → **arch: OK（0 findings，无 baseline/豁免）**。
- 说明：skills 的版本/授权校验并入 `capability/agentprofiles`（`api.Skill` + profile 绑定）；未另建第二个 capability/skills 包，避免重复声明。T24/T25/T26 仍未做（分别待 agentcontext 契约/工具实现）。未启真实执行、未改 A/B。

## B7：T24 agentcontext 唯一 Provider runner（契约 + 纯规则测试；memory/store 部分待 A）

- 位置：`F:\bashart-s4-agent` feat/s4-agent；提交 `84a8cb5`。新增 `backend/capability/agentcontext/{api/contract.go,runner/runner.go,runner/runner_test.go}`。
- api：`Provider{Name(),Requirement(),Fetch(ctx,Turn)([]Fragment,error)}`；`Requirement{Required,Optional}`；`Turn{RunID,SessionID,OwnerUserID,Scope,Selections,StepIndex}`（注释明确 Selections 仅定位、不授予权限；Provider 必须用自己的可信端口按 scope 授权）；`Fragment{ID,Key,Provider,Title,Text,Tokens}`；`Omitted{Provider,Key,Reason}` + 三个 reason 常量；`Result{Fragments,Omitted,Limit,Used}`；`ProviderFailure{Provider,Index,Err}`（Unwrap/Is → ErrProviderFailed）；错误 `ErrInvalid/ErrRequiredMissing/ErrBudgetExceeded/ErrProviderFailed`。
- runner facade：`Deps{Providers []api.Provider, LimitTokens int, Seen []string}`（Seen = 恢复/预读已交付 key）、`New(Deps)`（limit>0、provider 非 nil 含 typed-nil、name 非空唯一、Requirement 合法、Seen 非空）、`Run(ctx,api.Turn)`（1 个方法）。行为：按声明顺序执行；必需 provider 出错/空输出/输出非法/超预算 → 返回零值 Result + `ProviderFailure`（不泄漏部分输出、后续 provider 不执行；errors.Is 可判 ErrRequiredMissing/ErrBudgetExceeded/内部 cause）；可选失败/超预算 → Omitted 并继续；去重 key=Key 缺省 ID（先到先得）；预算按 Tokens 累加；合并按接受顺序；`Seen` 命中 → Omitted duplicate（恢复不重复）。
- VM3（容器 s4-agent-go6，clean-sync）：`go test ./capability/agentcontext/... -count=1 -v` → PASS（6 顶级测试：有序+去重+合并、必需失败无部分输出+停止、required missing/budget 3 子用例、optional error/invalid、pre-Seen 去重、New 校验 7 子用例）；`go run ./scripts/arch --scope capability/agentcontext` → arch OK 0 findings（无豁免）。
- 未做：agentmemory 规则接 agent store（T05 阻塞于 A）；未注册真实业务 Provider（T25/T26 后续）；选择不授予权限目前是契约+注释，未有可执行 authorizer 集成。T24 记 in_progress（runner 部分完成）。

## B8：T25 capability/tools platform toolbox（时间/搜索/文件/工作区/HTTP/记忆 get+put）

- 位置：`F:\bashart-s4-agent` feat/s4-agent；提交 `b222ed4` + 测试修正（去一条误写的 guard 断言）。新增 `backend/capability/tools/toolbox/toolbox.go` + `toolbox_test.go`。
- 结构：`Deps{Guard guardPort, Now func() time.Time, Search searchPort, Files filesPort, HTTP httpPort, HTTPHosts []string, Memory memoryPort}`；`New(Deps)`、`Tools() []toolapi.Spec`、`Invoke(ctx, toolapi.Call)`。7 个工具：`platform.time.now`、`platform.search.web`、`platform.file.read`、`platform.workspace.list`、`platform.http.get`、`platform.memory.get`、`platform.memory.put`（write，ApprovalAlways）。
- 规则：`Invoke` 先 `toolapi.ValidateCall`（必须有 Caller.UserID/RunID/LeaseID）→ `Guard.Authorize(ctx, call)`（主体/配额/作用域复核端口；guard 非 toolapi.Error 时统一 ErrDenied，不回显细节）→ 按 enabled 表分派；未注入口的工具不在 `Tools()` 披露，Invoke 返回与未知工具相同的 "tool unavailable"（ErrDenied）。参数严格 decode（DisallowUnknownFields + trailing 拒绝）。
  - search：query 1..500，limit 缺省 5、1..10。
  - file.read / workspace.list：路径必须相对，拒空、绝对、`\\`、`..` 逃逸；workspace 空 path 取 "."。
  - http.get：只 http/https、无 userinfo，host 必须在 HTTPHosts（精确或子域后缀）；allow list 为空则整个工具不披露；status>=400 → ErrUnavailable。
  - memory：key 1..200 无 NUL；scoped key = `owner:<UserID>\0scope:<Run.ScopeID>\0<key>` → 跨账号/跨 scope 隔离；value≤20000。put 为 write + ApprovalAlways。
  - 每个成功 Result 无 Cost 时由 toolbox 补 `CostRecord{Unit:"call",Amount:1,Ledger:"platform.tools"}`（归属包只报成本，billing 落账）。
- VM3（容器 s4-agent-go7 / 修复后 go8 仅复跑受影响 toolbox 包）：`go test ./capability/tools/... -count=1 -v`：首次 TestTimeToolAndStrictArguments 因测试里一条误写 `guard.denied["blocked"]` 断言失败 → 已删（只改测试）；修复后 `go test ./capability/tools/... -count=1` → ok 0.006s（6 个顶级测试：披露/禁用、time+严格参数、search 边界、路径逃逸、HTTP host allowlist、memory 隔离）；arch scope capability/tools → OK 0 findings（go7，生产码未变）。未重跑 arch（仅测试改动）。
- 未做：未注册进 assembly/route（T26 才装配真实 providers + guard 适配 + quota/作用域真实实现）；search/files/http/memory 端口均为待注入的窄接口，当前只有测试 fake；未宣称 T25 完全完成（toolbox 已实现，装配留给 T26）。

## B9：T24 agentmemory 纯规则（校验、owner+scope 存储键、TTL 可见性）

- 位置：`F:\bashart-s4-agent` feat/s4-agent；提交 `e489a86`。新增 `backend/capability/agentmemory/rule/rule.go` + `rule_test.go`。
- `rule.New(Deps{})`（纯规则无依赖）→ `T.Validate(Entry)`、`T.StorageKey(Entry)`、`T.Visible(Entry, owner, scope, now)`（3 方法/6 symbols，G1 0 finding）。
- Entry{Owning fields: ID,OwnerUserID,Scope{Type,ID},Namespace,Key,Content,Version,ExpiresAt}。Validate：owner/scope 必填且无 NUL；key 1..200；content ≤20000；namespace ≤64（空=default）；version≥0。StorageKey=`owner:<uid>\0scope:<type>/<id>\0ns:<ns>\0key:<key>`（owner/scope/namespace/key 任一变化都不同且确定）。Visible：仅同 owner + 完全相同的 scope type/id 且未过期（`ExpiresAt` 为 nil 或 After(now)；now==Expiry 视为不可见）。无 DB、无 store（持久化仍归 capability/agent/store，待 T05/A）。
- VM3（容器 s4-agent-go9，clean-sync）：`go test ./capability/agentmemory/... -count=1 -v` → PASS（3 顶级测试：validate 反例、storage key 隔离/确定性、owner/scope/TTL 可见性）；`go run ./scripts/arch --scope capability/agentmemory` → arch OK 0 findings（无豁免）。
- 说明：T24 仍 in_progress：agentcontext runner + agentmemory 纯规则已交付并验证；「规则接 agent store」需要 T05 存储（A 阻塞），未做。`capability/tools/toolbox` 的 memory 工具 scoped key 也按 owner/scope 隔离（B8）。

## B10：T16/T17 恢复账本 TS 投影（snapshot.recovery helper + tests）

- 位置：`F:\bashart-s4-agent` feat/s4-agent；提交 `bf698aa`。`agent/src/frames.ts` 增补 Recovery 类型（RecoveryContentPart/RecoveryToolCall/RecoveryEntry/RecoveryCheckpoint/Recovery）；`Snapshot.recovery?`。新增 `agent/src/worker/recovery.ts` + `agent/test/recovery-ledger.test.ts`。
- helper：`requireRecovery(snapshot)`（无 recovery→RecoveryError{code:"missing_recovery"}；格式不支持→unsupported_recovery_format；绝不回退 history）；`activeRecoveryBranch(recovery)`（leaf→parent→root 反序；null leaf=True 空分支；未知 leaf/缺 parent/环→broken_link）；`pendingToolCalls(recovery)`（活动分支上 assistant.tool_calls 中尚无匹配 tool result 的调用，按声明顺序；已完成的调用绝不返回 → 不重放已执行）；`checkpointUsable(recovery)`（checkpoint 存在、through entry 在活动分支、checkpoint.confirmed_seq ≤ recovery.confirmed_seq）；`injectedMessageIds(recovery)` Set（用于注入去重）。
- VM3（容器 s4-agent-node8，clean-sync 后首次 npm ci 212 packages）：`npm run typecheck && npm run build && node --test dist/test/recovery-ledger.test.js` → 6/6 PASS（活动分支忽略 sibling；null leaf/broken link/cycle；pending 调用不重放已完成；checkpoint off-branch/ahead/null；injected set；missing/unsupported recovery 停止而不回退 history）。
- 未做：真实 Pi session 重建/createAgentSession/session.prompt/runLease 仍未接（待设计/依赖）；全部 helper 只做纯投影。

## B11：合入集成基线 + T05–T08 store/migrations（SQLite + PG live 通过；ownership 待主控登记）

- 合入：2026-12-17 在 F:\bashart-s4-agent（feat/s4-agent，工作区干净）执行 `git merge --no-ff integration/s4-platform`，无冲突，merge commit `0f2f1e7`（含 S2B Task/Workbench 与 T10 纯绑定规则 `6f3a15e`）。
- 迁移（owner=agent；未改 migrations/ownership.txt）：`00034_agent.sql`（agent_sessions、agent_session_queues、agent_messages、agent_send_requests）；`00035_agent.sql`（agent_runs、agent_run_snapshots、agent_run_events、agent_run_checkpoints）；`00036_agent.sql`（agent_approvals、agent_approval_decisions）；`00037_agent.sql`（agent_receipts）；`00038_agent.sql`（agent_memories）；00039 保留未用。已把 12 表/编号清单发主控登记 ownership.txt（集成基线暂未登记，arch G6 待同步后复跑）。
- store：`backend/capability/agent/store/{store,types,sessions,send,queue}.go` —— Deps{DB,Dialect,Now,NewID}、New、WrapSQL(tx.DB 适配)；Session CreateSession(原子 session+queue)/GetSession(owner 过滤)/ListSessions(scope 过滤+排除 deleted)/Rename/Archive/SoftDelete(重入)。SendFirst：单事务 幂等查询/重放、首发 session+queue+message+send_request 原子写（不创建 Run）、已有 session 追发 revision CAS、fingerprint 不一致 ErrIdempotencyReuse；并发同 key 冲突后回查已提交记录返回 replay。队列：GetQueue、UpdateQueue(pause/promote, expectedRevision CAS)、WithdrawMessage、EditQueuedMessage、ClaimQueuedMessage（暂停时普通 claim → ErrQueuePaused 且不改 revision；显式 promoted 放行）。
- VM3 SQLite：容器 s4-agent-go10（首轮 1 失败：deleted_at 写空串非 NULL 导致 Rename/List 过滤失败）→ 修 isoPtr 写 NULL、SendFirst 首次插入 NULL → go11 `go test ./capability/agent/store -count=1` 通过（4 测试：迁移两次幂等12表；SendFirst 原子/重放/owner 隔离/不建 Run；Session 生命周期；队列 CAS 全套）；外查并发回查修复后 go13 复跑仍 `ok 0.253s`。
- VM3 PG17 live：隔离容器 `s4-agent-pg-20261217`（postgres:17-alpine，独立网络 `s4-agent-net-20261217`，DSN 只通过环境变量注入，不打印），容器 s4-agent-go12 设 BASHART_TEST_PG_DSN → `go test -tags pg_live ./capability/agent/store -run '^TestPG_Live_' -count=1 -v` → 2/2 PASS（`TestPG_Live_AgentSendFirstAndQueueCAS`：迁移两次=schema_migrations 行数、12 张表、首次 Send/replay、真实事务回滚无半条、并发 UpdateQueue 同 revision 恰一方胜；`TestPG_Live_AgentSendFirstConcurrentDuplicateReturnsSameResult`：两并发同 key 都成功且返回同 session/message/revision，表计数 1/1）。PG 容器测试后已 rm。
- 状态：T05 架构/迁移+核心 store 已过双库（ownership 同步后才能过 arch G6）；T06 实现 session 生命周期（列表游标/定义解析/归档详情等仍可补）；T07 SendFirst 原子/幂等已验收；T08 队列编辑/撤回/暂停/提升/claim CAS 已验收（领取与 Run 绑定留 T09）。T10 只有 pure binding（`capability/agent/approval`，6f3a15e）DB ledger 未做；T11 ReceiptJournal 未做。

## B12：T10 ApprovalLedger DB 账本 + T11 ReceiptJournal（SQLite + PG17 live）

- 位置：`F:\bashart-s4-agent` feat/s4-agent；`backend/capability/agent/store/{approvals,receipts}.go` + `store_approval_receipt_sqlite_test.go` + `pg_live_agent_approval_receipt_test.go`。
- T10（store.Approval ledger）：`CreateApproval`（校验 owner/run/operation/target/definition+version/tool+version/call digest/binding digest/expires；`(run_id, operation_id)` unique）、`GetApproval`（owner 过滤）、`ListRunApprovals`、`DecideApproval(ctx,user,id,decision("approve"|"deny"),idempotencyKey)`（同决定重放幂等仅 1 条 decision；冲突决定后续 ErrConflict；已过期 pending→标记 expired 持久化后返回 ErrApprovalExpired；跨账号 ErrNotFound）、`CheckApproval(ctx,user,id,bindingDigest,now)`（只允许 owner approved 且未过期且 binding digest 精确匹配；pending→ErrApprovalPending、denied→ErrApprovalDenied、expired→ErrApprovalExpired、digest 变→ErrApprovalMismatch）。并发同决定通过事后回查已提交 decision 重放（防 race）。纯绑定规则仍在 approval 包（6f3a15e）。
- T11（store.ReceiptJournal）：`BeginReceipt`（intent 先写；同 operation_key+同 request digest → created=false 返回既有；diff digest / 同 run+call 异 key → ErrConflict）、`GetReceipt`、`CompleteReceipt`（intent→succeeded，保存 result_json；重复完成返回首个结果）、`FailReceipt`（succeeded 不可改；failed 不可 complete）、`ListPendingReceipts`（owner+run+intent）。并发 BeginReceipt 通过事后回查同 key 行返回 created=false。恢复语义：调用方拿到 created=false/status intent 必须先查业务操作结果，用稳定 operationKey 再 Complete；没有业务结果且无法去重时停止，不盲重派。
- VM3 SQLite：容器 s4-agent-go14（新测试首轮失败：过期标记在同一 Atomic 内 return error 被回滚 → 改为 expiredNow 标记、事务提交后再返回 ErrApprovalExpired；期间 gofmt 后 go16）→ `go test ./capability/agent/store -count=1` 全部 PASS（新增 TestApprovalLedger...、TestReceiptJournal...，ok 0.388s）。
- VM3 PG17 live：隔离容器 s4-agent-pg-20261217 + network s4-agent-net-20261217，go17 `go test -tags pg_live ./capability/agent/store -run '^TestPG_Live_' -count=1 -v` → 4/4 PASS（含 TestPG_Live_AgentApprovalLedger 并发同决定=1 条 decision/冲突决定恰一胜/错 digest/过期/跨账号；TestPG_Live_AgentReceiptConcurrentBeginAndComplete 并发 Begin 1 created/1 replay、pending→complete、跨账号拒绝；原 2 个 send/queue PG 用例仍 PASS）。测试后已 rm PG 容器。
- 待办：T11 的独立 `capability/agentreceipt` 投影包未建（当前 Receipt 类型在 store）；ownership.txt 仍未登记（主控未通知同步）；arch G6 仍 pending；T09 租约/A05 未做。

## B13：同步 ownership 注册与集成基线（含 A 的 G1–G3）→ arch G6 通过

- 2026-12-17 `git merge --no-ff integration/s4-platform` 无冲突成功，merge commit `d92c8cb`（integration ac0b4bf：含主控 ownership.txt agent 12 表登记、A 的 G1–G3 冻结 API、Project/Critique/Drama 基线）。工作区此前临时 tar 已删；无未提交改动。
- VM3 容器 s4-agent-arch4：`go run ./scripts/arch --scope capability/agent` → **arch: OK (0 findings, no baseline, no exemptions)**；G6 migration-ownership 0（ownership.txt 已含 agent_sessions 等 12 行）。输出中 modules/* 的 observe 项是 advisory（非 finding），未改阈值/未加豁免。
- 本次只同步集成基线与 ownership，未改我们的生产代码 → 复用既有 VM3 测试证据，未重跑。先前 store SQLite/PG、agentcontext/agentprofiles/tools/agentmemory 证据仍有效。
- 注意到基线已含 A G1–G3：`api.ControlPlane.CancelTask`；`Module.ClaimScoped(consumerKind, capability, taskType, workerID, lease)`；`Module.RenewClaimed(ctx, lease, extend)`；Task 模板测试使用 consumerKind="agent"，capability="agent.run"/"agent.model_step"，taskType="agent_run"/"agent_model_step"。但 `ControlPlane` 没有 Agent 创建 Task 的入口、`TypeForCapability` 只认 text/image/video/audio；Run/模型步 Task 的生产创建路径需与 A/主控确认（T09/T27 前）。未改 A 任何文件。

## B14：同步 ea248ce + T09 真实 Task 租约适配（tasklease）

- 合入：`git merge --no-ff integration/s4-platform` → merge commit `60c8104`（integration ea248ce；含 A G1–G3 最终 API、ownership、P/C/D 检查点）。VM3 s4-agent-arch5：`go run ./scripts/arch --scope capability/agent` → OK 0 findings。
- 新增 `backend/capability/agent/tasklease/tasklease.go(+test)`；`api.LeaseGrant` 增 `WorkerID,UserID,CancelRequested,ProviderCancelStatus`；`backend/assembly/agent.go` 增编译期断言 `var _ tasklease.Tasks = (*task.Module)(nil)`（唯一让 Task 具体类型满足消费方窄端口的地方）。
- API：`ConsumerKind="agent"`；常量 `CapabilityRun="agent.run"`、`CapabilityModelStep="agent.model_step"`（taskType 确定性派生 `agent_run` / `agent_model_step`，未知 capability 在调用 Task 前 ErrInvalid）；`Tasks` 窄端口 = ClaimScoped/RenewClaimed/FenceClaimed（taskapi 类型）。
  - `Claim(ctx, capability, workerID, ttl)`：调 `ClaimScoped(...)`；`task.ErrNoTask` → (zero,false,nil)；映射 LeaseGrant{LeaseID=Lease.TaskID,Fence=Lease.Epoch,RunID=Claim.Task.BusinessRef,WorkerID,UserID,ExpiresAt,GrantExpiresAt,AuthorizedMicrocredits,CancelRequested,ProviderCancelStatus}；若端口返回的 consumerKind/capability/taskType 不符 → task.ErrLeaseInvalid（防跨 family 误执行）。
  - `Renew(ctx, grant, extend)`：只把 TaskID/WorkerID/Epoch 交给 `RenewClaimed`，保留 RunID，返回更新后的 LeaseGrant（含 CancelRequested/ProviderCancelStatus）；旧 epoch 的 ErrLeaseLost 原样上抛，不擅退/不重投。
  - `Fence(ctx, grant)`：调 `FenceClaimed(taskID,workerID)`，epoch 必须与 presented 一致，否则 task.ErrLeaseInvalid。
- VM3：go18 测试 PASS 但 arch G4 2 findings（包级可变 var RunScope/ModelStepScope 被禁）→ 改为 const CapabilityRun/CapabilityModelStep + taskTypeFor 纯函数派发；go19：`go test ./capability/agent/tasklease -count=1` → ok 0.005s；`go build ./assembly` OK；arch scope capability/agent → OK 0 findings（无豁免）。
- T09 仍 in_progress：租约/取消/fence 适配已实现+VM3 证据；scheduler、Run 创建、定义/工具目录/能力快照冻结、停用账户/授权撤销的即停检查、旧租约接管后推进拒绝的端到端集成仍待后续（本轮只交真实 Task lease port 适配）。

## B15：复工续做 — T06 游标/定义绑定 + T11 agentreceipt 投影（VM3 双库）

- 2026-12-17 用户解除停工后按 M1 文件续做；保留在途修改（store.go stamp、sessions.go chunk、send.go definition check、新 test、agentreceipt projection）并提交 `d8ac7c4`。
- store：stamp 改固定 9 位纳秒 UTC（字典序=时间序，供 keyset cursor/ORDER BY）；`ListSessionsPage(ctx,userID,scopeType,scopeID,cursor,limit) ([]Session,string,error)` 游标为 base64(`updated_at|id`) 不透明串，按 updated_at DESC,id DESC；坏游标 ErrInvalid；owner 隔离；旧 `ListSessions` 走第一页。`SendFirst` 续聊若显式给 DefinitionID/Version 与会话绑定不符 → ErrConflict（保留原绑定，测试确认消息未写入）。
- 新 `capability/agentreceipt/projection`：`New(Deps{})` + `Project(Receipt) (View,error)`：intent→pending / succeeded→applied+HasResult / failed→failed / 未知→unknown；缺 operationKey/callID/toolName → ErrInvalid；nil receiver ErrInvalid。
- VM3（go20，clean-sync）：`go test ./capability/agent/store ./capability/agentreceipt/... -count=1 -v` → store 8 tests PASS（新增 TestSessionListCursorPagesAreStableAndOpaque、TestContinuationKeepsDefinitionBinding），projection 2 tests PASS；arch scope capability/agent 与 capability/agentreceipt 均 OK 0 findings。因 stamp 改格式重跑 PG17 live：go21 → 4/4 PASS（approval/receipt/send+queue/concurrent duplicate）。PG 容器测试后已 rm。
- 再次 `git merge --no-ff integration/s4-platform` → `552e613`（integration 390c8f4；Task 的 settlement recovery pricing guards + occupancy read 等）。检查：A02-A05 的可信 Task 创建入口仍未在 Task api/Module 中出现（Module 仅新增 InFlight/FailClaimedWithEvidence；无 agent task creation）→ 仍等主控/A 转发签名，不造假 Task。assembly/agent.go 保持我们的 tasklease.Tasks 断言。

## B16：再次同步集成（A06 Task 创建入口到位）+ M1 复工状态

- `git merge --no-ff integration/s4-platform` → `db8b98c`（integration cef5342，含 Task `SubmitControlLease`、agent.model_step 文本计价 trusted preparer 路径、durable terminal-result outbox、assets ledger）。M1 主控唯一入口/主控 A06 适配只留主控写；S4 不改 A 文件。
- 确认 Task 现支持两条可信创建：`SubmitControlLease(ctx, principal, Submission{Target{Kind:"agent",ID:userID},ConsumerKind:"agent",Intent{Capability:"agent.run"}})` 为 unbilled Run 控制租约，`SubmitForPrincipal` + Intent{Capability:"agent.model_step", Model, Operation:"model_step", Options:{request,system/messages/max_output_tokens, step_index, run_id?}}` 走真实 text preflight 四档 token 价，ClaimScoped consumerKind=agent/capability=agent.model_step/taskType=agent_model_step。TypeForCapability 已映射 agent.run→agent_run、agent.model_step→agent_model_step。下一步：把 tasklease 适配器用于真实 run snapshot/internal-agent HTTP（T12）与 Pi runner/计费；Task 状态在本 worktree 已可见。
- 本轮未改生产代码（仅 merge + 台账/看板），未重跑既有 VM3 测试（证据 B15 仍有效）。看板 HEAD 更新为 db8b98c 后的 docs commit。

## B17：Run store 基础（T09/T12 支撑）— CRUD、会话历史列表、权威事件序号 CAS

- `backend/capability/agent/store/runs.go`（commit d547fc4）：Run DTO（含 latest_seq/event_count/confirmed_seq/cleanup_pending/error/start/complete）、`CreateRun`（必填 id/session/owner/scope/definition）、`GetRun`（owner 过滤）、`ListSessionRuns(ctx,userID,sessionID,limit)`（created_at DESC,id DESC）、`AppendRunEvent(ctx,userID,runID,kind,payloadJSON) (seq,error)`（单事务：载 run→seq=latest+1→插 agent_run_events→CAS UPDATE agent_runs latest_seq/event_count/updated_at WHERE latest_seq=旧值）。
- 单测 store_runs_sqlite_test.go + pg_live_agent_run_test.go：run roundtrip、跨 owner ErrNotFound、重复 ID 冲突、事件 seq 1,2 递增与计数、跨 owner append ErrNotFound、空 kind ErrInvalid。VM3 SQLite go22（`-run 'TestRunStore|TestSendFirst|TestApplyDialect'`）ok 0.330s；VM3 PG17 go23 `-tags pg_live ./capability/agent/store -run '^TestPG_Live_'` ok 3.286s（含新 run events，原有4用例仍过）；PG 容器已删。
- 注：仍叫 store 基础，不宣告 T09/T12 完成（internal-agent HTTP/调度/Run 创建与快照冻结未接）。

## B18：tasklease 主体/目标授权栅栏（Claim/Renew/Fence 每次复核）

- commit `fb10ad2`：`tasklease.Deps` 增 `Authorize func(ctx, userID, targetKind, targetID) error` 必填（nil → New ErrInvalid）；`Claim` 映射成功后、`Renew` 成功返回的 lease、`Fence` 成功返回的 lease 均调用该 gate，拒绝时返回 `taskapi.ErrDenied`（Claim 返回 found=false 不交租约）。gate 由 assembly 用 identity 公开契约实现（TaskPrincipal active + TargetAuthorizer.Authorize 绑可信 lease 的 UserID/TargetKind/TargetID，不用模型入参）；S4 不自造 identity 规则。
- 测试新增 TestAuthorizeGateCheckedOnClaimRenewAndFence：允许时 claim 调 gate 且参数为可信 `alice/node/node_7`；deny 后 Renew/Fence/Claim 均 ErrDenied 且 Claim found=false；缺 Authorize 构造 ErrInvalid。
- VM3 go24：`go test ./capability/agent/tasklease -count=1` → ok 0.007s；`go build ./assembly` OK；arch scope capability/agent → OK 0 findings。
- 仍未做：assembly 里用真实 identity TaskPrincipal/Authorize 的 gate 工厂接线、Run 创建/快照与 internal HTTP（等主控统一入口/适配）。不宣告 T09 完成。

## B19：同步集成 7aeee3a（A06 agent preparer + M1 统一 HTTP 入口）

- `git merge --no-ff integration/s4-platform` → `377663c`（integration 7aeee3a）。现可见 `backend/assembly/task_agent_preparer.go`（agent.run→unbilled control lease、agent.model_step→text 计价四档 token）+ `platform.go` 的 BuildPlatform/Platform 图（Project/Critique/Drama 已挂 `/api/...`，注释明确 Agent wiring 由 S4 的 assembly/agent*.go attach 同一 graph）。Platform 现有字段 Workbench(嵌入)/Project/Critique/Drama，路由通过 wb.Routes.Handle 注册；需由 S4 导出 Agent attach 入口并在 assembly/agent*.go 接线。
- 本轮未改生产代码；既有 VM3 证据复用（B18 go24 tasklease ok/arch OK、B17 双库 run-store、B15 等）。下一步：用 Platform 图接 Agent store/tasklease + internal-agent `/internal-agent/*` 与 worker 入口。

## B20：Run 快照存取与 confirmed_seq 单调确认（T12 支撑）

- `store/runs.go` 增 `SaveRunSnapshot(ctx,userID,runID,snapshotJSON)`（json 校验、owner GetRun 检查、ON CONFLICT upsert 双方言兼容）、`GetRunSnapshot`（snapshot JOIN runs owner 过滤）、`ConfirmRunSeq(ctx,userID,runID,seq)`（CASE WHEN 单调只升不降；负值 ErrInvalid；非 owner ErrNotFound）。测试补 SQLite TestRunSnapshotAndConfirmedSeqOwnerScoped + PG TestPG_Live_AgentRunSnapshotAndConfirm。
- VM3 go25 SQLite subset `TestRunStore|TestRunSnapshot` ok 0.227s；go26 PG17 live 全 `^TestPG_Live_` ok 3.879s；PG 容器已删。

## B21：assembly/agent.go 导出 identity-backed tasklease 工厂

- commit `bdaf2e0`：`AgentLeaseAuthorizer(subject *identity.Module)` 返回 tasklease.Authorize gate：`identity.TaskPrincipal(ctx,userID)` 取现行主体 → 校验 `principal.Status=="active"` → `identity.Authorize(ctx, principal, identityapi.AccessRequest{Kind:targetKind, Capability:"write", Owners:[]string{userID}})` fail-closed；Target kind/id 与 user 取自 Task lease 可信值，不用模型入参；缺 user 或 target 直接错误。
- `NewAgentTaskLeases(tasks *task.Module, subject *identity.Module) (*tasklease.T,error)`：供主控统一入口/适配调用；缺 identity → gate nil → tasklease.New ErrInvalid。暴露 Agent 专属装配入口，未改 A/主控文件。
- VM3：s4-agent-build27 `go build ./assembly` OK；`go vet ./capability/agent/tasklease` OK（未跑全测试，仅编译/vet 受影响入口）。

## B22：T12 `/internal-agent` HTTP 表面（claim/renew/snapshot/cancel）

- 新增 `backend/capability/agent/surface/workerhttp/handler.go(+test)`；提交 `3428c05`+`dde3e78`。表面提供 `New(Deps{Service Service, Authenticate func(ctx,token)(workerID,error)})`、`Register(mux)`、`ServeHTTP`。
- 行为：POST `/internal-agent/{claim|renew|snapshot|cancel}`；Bearer token 必须由 Authenticate 验成 workerID（缺失/无效→error{unauthenticated,stop}）；claim 帧的 worker_id 必须等于已认证 workerID，否则 error{forbidden,stop} 且不调 Service；用统一 agentprotocol.Validate 严格校验帧（unknown_field/unsupported_version 等→stop error frame）；路径与 frame type 不一致→invalid_frame；Service 返回 *FrameError 映射 code/class，未知错误→internal 且不回显细节；成功分别编码 claim.result/renew.result/snapshot.result/cancel.result 信封。
- 包改名：初版目录 `internalagent` 被 G5 视作 `/internal` 内部子包（测试 import net/http 触发禁止）→ git mv 为 `workerhttp`；重命名后测试/arch 通过。未改规则、无豁免。
- VM3 go28（初版 test PASS，arch G5 2 findings）→ rename 后 go29：`go test ./capability/agent/surface/workerhttp -count=1` ok 0.008s；`go run ./scripts/arch --scope capability/agent` → OK 0 findings（no baseline/exemptions）。
- 未做：背靠真 store/tasklease 的 `Service` 实现与 claim→Run/snapshot 的接线（本轮 handler 单测用 fake Service）；单独路径按四 op 尚未在 platform mux 注册（需 AttachAgent）。


## B23：T12 真 StoreControl（worker HTTP 表面背后的真实 Service）+ CancelRun 终态 CAS

- commit `ea9a8ec`：`backend/capability/agent/surface/workerhttp/service.go` 实现 `Service`：`NewStoreControl(StoreControlDeps{*store.S,*tasklease.T,LeaseTTL})`。
  - Claim → tasklease.Claim(CapabilityRun) → 无任务 Claim nil retry_after_ms=1000；有 → 检查 store.GetRun(user, runID) 存在 → claim.result 对象 {run_id, lease_id, fence, lease_expires_at}。
  - Renew → tasklease.Renew → 检查 run 存在 → {lease_expires_at, cancel_requested}（CancelRequested 透传 Task）。
  - Snapshot → 先 tasklease.Fence（同 worker/fence + 授权 gate）→ store.GetRunSnapshot(owner, run) → 返回 SnapshotResult；缺/非 json 对象 → internal。
  - Cancel → 先 Fence → store.CancelRun → canceled 映射 "canceled"，其它已终态映射 "terminal"。
  - 错误映射：taskapi.ErrLeaseLost/ErrLeaseInvalid→FrameError{lease_lost}；ErrDenied→forbidden；store.ErrNotFound→run_not_found；其余由 handler→internal。
- `store/runs.go` 增 `CancelRun(ctx,userID,runID,reason)`：Atomic 载 run；终态直接返回同状态（幂等）；非终端用 `UPDATE ... WHERE id=? AND user_id=? AND status=旧状态` 单条条件写转 canceled + completed_at/error_code，冲突 ErrConflict（唯一终态）。
- VM3 go30：`go test ./capability/agent/surface/workerhttp -run TestStoreControl -count=1 -v` → PASS；`go test ./capability/agent/store -run TestCancelRun -count=1` → ok 0.118s；arch scope capability/agent → OK 0 findings（no baseline/exemptions）。
- 备注：单测用 SQLite 真 store + fake Task port（tasklease 本身已另行验证）；run/snapshot 由 create-run 路径尚未实现；AttachAgent 尚未挂 platform mux。

## B24：AttachAgent 装配入口（S4 在 Platform 图上的真实接线）+ 同步 986a05c

- `git merge --no-ff integration/s4-platform` → `3b572bd`（integration 986a05c）。新 `backend/assembly/agent_runtime.go`（commit `52507a8`）：`AgentRuntime{Store *agentstore.S, Leases *tasklease.T, Handler *workerhttp.Handler}`；`AttachAgent(p *Platform, deps PlatformDeps, authenticate func(ctx,token)(workerID,error)) (*AgentRuntime,error)`：
  - 需 Platform DB/Task/Identity/Routes 与 Slice1 DB/Now/NewID；nil authenticate 拒绝（fail closed）。
  - 构建 agent store（WrapSQL + dialect/Now/NewID）→ `NewAgentTaskLeases(p.Workbench.Task, Slice1.Identity)`（identity active+Authorize gate）→ `workerhttp.NewStoreControl(..., LeaseTTL=2m)` → `workerhttp.New(Deps{Service,Authenticate})` → `handler.Register(p.Routes)`（`/internal-agent/` 前缀）。
- VM3 build31：`go build ./assembly` BUILD_ASSEMBLY_OK；`go vet ./assembly` VET_OK。未跑其他测试（仅装配入口新增，复用既有 go30 等）。
- 下一步：主控 BuildPlatform 调 AttachAgent 并提供 worker token 认证；create-run 路径；Pi Worker runner 与模型步 HTTP。

## B25：StartRunForMessage — 已 claim 队列消息 → Run 的原子绑定（Run 创建基础）

- `store/runs.go` 增 `StartRunForMessage(ctx,userID,sessionID,messageID,run Run) (Run,error)`（commit 31f3bcb）：单事务 `queueInTx`→ 无 active run（有→ErrConflict）→ `getMessageQuery` owner/session 校验、状态必须 claimed → `liveSessionTx` → 用 session 的 scope/definition 覆盖 run，message 补 model/skill/budget（若 seed 未给）→ 插 `agent_runs` → `UPDATE agent_session_queues SET active_run_id=?, updated_at=? WHERE session_id=? AND user_id=? AND revision=? AND COALESCE(active_run_id,'')=''`，n!=1→ErrConflict。run.ID 空则用 newID 生成；队列 revision 不改；未改 message 状态。
- 测试：SQLite `TestStartRunForMessageAtomicallyBindsClaimedMessage`（SendFirst→GetQueue→ClaimQueuedMessage→StartRun→GetRun/queue.active_run_id；重复绑定 ErrConflict；跨 owner ErrNotFound）；PG `TestPG_Live_AgentStartRunForMessage`。
- VM3 go32：`go test ./capability/agent/store -run TestStartRunForMessage -count=1 -v` → PASS ok 0.119s；go33：PG17 live 全部 `^TestPG_Live_` → ok 4.776s；PG 容器已删。
- 下一步：调度循环（claim→StartRunForMessage→发 run.request 给 worker→事件/完成），Message 状态推进与 run 状态机尚未接；AttachAgent 仅构建 store/leases/handler，不含 scheduler。

## B26：FinishRun 单终态迁移 + 释放队列 active_run_id

- `store/runs.go` 增 `FinishRun(ctx,userID,runID,status)`（commit 713bb06）：仅允许 succeeded|failed|canceled（否则 ErrInvalid）；Atomic 载 run；已终态且同 status → nil 幂等，不同终态 → ErrConflict；非终态一条条件 `UPDATE ... WHERE status=旧状态` 设 terminal+completed_at+updated_at；随后 `UPDATE agent_session_queues SET active_run_id='' WHERE session_id=? AND user_id=? AND active_run_id=?` 释放绑定（未绑定则 no-op）。
- 测试 SQLite `TestFinishRunTerminalOnceAndReleasesQueue`（StartRunForMessage→FinishRun→queue active_run_id 清空→重复同态幂等→不同终态冲突→非法 status→跨 owner）；PG `TestPG_Live_AgentFinishRunTerminalOnce`。
- VM3 go34：`go test ./capability/agent/store -run TestFinishRun -count=1` ok 0.126s；go35：PG17 live 全部 `^TestPG_Live_` ok 5.437s；PG 容器已删。未跑全量。

## B27：NextDispatchableMessages — 调度器就绪队列读取（跨 owner，带 CAS 版本）

- `store/runs.go` 增 `DispatchableMessage` 与 `NextDispatchableMessages(ctx,limit)`（commit 0822ffa，修 4664155）：JOIN messages/queues/sessions，条件 `m.status='queued' AND COALESCE(q.active_run_id,'')='' AND (q.paused=0 OR m.promoted=1) AND s.deleted_at IS NULL AND s.archived_at IS NULL`；按 promoted DESC, created_at, id 升序；返回 UserID/SessionID/MessageID/QueueRevision/MessageRevision/Promoted。调用方仍用 ClaimQueuedMessage/StartRunForMessage 的 CAS 重验。
- 首轮 PG live FAIL：`q.paused=FALSE` 在 PG integer 列报 operator does not exist integer = boolean；改为整数 `q.paused=0 OR m.promoted=1` 双库一致 → 复跑通过。SQLite 测试 `TestNextDispatchableMessagesSchedulerRead`（ready→paused 隐藏→resume→claim→StartRun 后为空）+ PG `TestPG_Live_AgentDispatchableMessages`。
- VM3 go36 SQLite `-run TestNextDispatchable` ok 0.123s；go37 PG 失败（诊断见上）；go39 PG17 live 全部 `^TestPG_Live_` ok 6.153s，RC=0；PG 容器已删。未跑全量。

## B28：Dispatcher.Tick — 就绪队列→Claim→StartRun→SubmitControlLease（Run 控制租约真实创建）

- 新 `backend/capability/agent/surface/workerhttp/dispatch.go(+test)`（commit cc62b71）：`DispatcherDeps{Store,* funcs TaskPrincipal/SubmitControlLease/Now/NewID}`，`NewDispatcher` 缺任一依赖错；`Tick(ctx,limit)`：
  - `NextDispatchableMessages(limit)`（limit≤100）→ 每条 `GetQueue`+`ClaimQueuedMessage(q.Revision)`（ErrConflict/ErrQueuePaused 跳过）→ `NewID` 生成 runID → `StartRunForMessage` → `TaskPrincipal(userID)` → identity→taskapi Principal 转换（Capabilities []Capability→[]string）→ `SubmitControlLease(principal, Submission{Target{Kind:"agent",ID:userID},ConsumerKind:"agent",BusinessRef:run.ID,IdempotencyKey:"agent.run:"+run.ID,Intent{Capability:"agent.run",Operation:"run"}})`；要求返回非空 TaskID。提交失败返回错误（run 已绑定，调用方可按同幂等键重试）。
  - 只做 dispatch tick；不消费 claim/steps、不负责 worker 通知，也未挂到 AttachAgent/RunLoop。
- 测试 `TestDispatcherTickBindsRunAndSubmitsControlLease`：SQLite 真 store（from newStoreControl helper）+ fake TaskPrincipal/SubmitControlLease：SendFirst→Tick→1、提交字段/Principal 校验、run 与 queue active_run_id 绑定→第二次 tick 0→FinishRun→tick 0；NewDispatcher 缺依赖错。
- VM3 go40：`go test ./capability/agent/surface/workerhttp -run TestDispatcherTick -count=1 -v` → PASS ok 0.132s；arch scope capability/agent → OK 0 findings no baseline/exemptions。未跑 PG（此 tick 仅复用既有 store 查询/事务路径，未新增 SQL）。

## B29：AttachAgent 构造 Dispatcher + RunDispatchLoop ticker

- `backend/assembly/agent_runtime.go`（commit 8733c0d）：`AgentRuntime` 增 `Dispatcher *workerhttp.Dispatcher`；`AttachAgent` 用真实 `Identity.TaskPrincipal` 方法值与 `Task.SubmitControlLease` 方法值构造 `workerhttp.NewDispatcher{Store,Now,NewID,...}`；`AgentRuntime.RunDispatchLoop(ctx, interval) error` 定时（默认 1s）`Dispatcher.Tick(ctx,20)` 直到 ctx 结束或 tick 错误返回。
- VM3 build41：`go build ./assembly` BUILD_ASSEMBLY_OK；`go vet ./assembly` VET_OK（仅编译/vet，测试复用 go40 dispatcher tick 与既有 VM3 证据）。
- 未做：无主控 BuildPlatform 调用 AttachAgent + 启 RunDispatchLoop（需主控在其写域接线）；Pi Worker runner/server (server.ts) 仍未实现；T30/T35 未跑。

## B30：Dispatcher principal 核验（active owner）

- `workerhttp/dispatch.go`（commit cf1098d）：Tick 取到 `TaskPrincipal(userID)` 后校验 `principal.UserID == item.UserID` 且 `principal.Status == "active"`，否则返回错误不再提交 control lease；防主体串号/停用主体仍派发。
- VM3 go42：`go test ./capability/agent/surface/workerhttp -run TestDispatcherTick -count=1` → ok 0.125s（原有测试 principal active/alice 仍通过）。未跑全量。

## B31：同步主控 db2bf2b「server attach token-authenticated agent runtime」

- `git merge --no-ff integration/s4-platform` → `591d2e2`（integration db2bf2b）。主控在 `backend/cmd/server/main.go:157` 调 `assembly.AttachAgent(graph, platformDeps, agentWorkerAuthenticator(os.Getenv))`，只接收 err、忽略返回的 *AgentRuntime → `/internal-agent` 已挂；但 **`RunDispatchLoop` 尚未启动**（返回值被丢弃），需主控保存 runtime 并启 loop（或后续在 BuildPlatform attach）；已在看板 phase 记录供主控读取。
- VM3 build43：`go build ./assembly ./cmd/server` → BUILD_OK（merge 后编译通过，无冲突）。未重跑旧测试。

## B32：M1 当前交接盘点（未完成，不宣告 M1/整批通过）

- 当前 HEAD（写本条前）：`8435551`，分支 feat/s4-agent，worktree F:\bashart-s4-agent；已 merge integration db2bf2b。主控 cmd/server 已调 AttachAgent 挂 `/internal-agent`，但丢弃 *AgentRuntime → `RunDispatchLoop` 未启动（待主控接线）。
- 已落并有 VM3 证据的关键件：store（session/queue/send/approval/receipt/run/snapshot/cancel/finish/dispatchable 查询，SQLite+PG live）、T10/T11 账本+agentreceipt 投影、tasklease（Claim/Renew/Fence + Authorize gate）、workerhttp（handler 严格帧/认证/伪造主体拒绝 + StoreControl 实 Service）、Dispatcher.Tick（queue→claim→StartRunForMessage→SubmitControlLease）+ AttachAgent/RunDispatchLoop 工厂；装配 make/build 与 arch 多数已过，详见 B12–B31。
- **尚未做/未接（如实）**：Pi Worker `agent/src/server.ts` 与真实 Pi runner（run.request/snapshot 消费、model-step HTTP、toolBatch/advance、events、terminal、compaction、审批回执、恢复重放）；T30/T35 真执行链无用例无证据；T26 受控工具装配未接（AgentToolProviders 仍空）；T27 计费接线未跑；管理面 HTTP/SSE 未做；主控需启动 Dispatcher loop 并提供 worker token auth（auth 已由其 main 传 attacher）。T08/T09 状态机完整项与 T13–T21 runner 编排多数仍为契约/骨架。未 review、未合 main、未推送。
- 复用证据索引：VM3 go24 tasklease gate PASS；go29 workerhttp handler+arch OK；go30 StoreControl PASS/store CancelRun ok/arch OK；build31 assembly OK；go32/33 StartRunForMessage 双库；go34/35 FinishRun 双库；go36/39 dispatchable SQLite+PG；go40 Dispatcher PASS+arch OK；build41 assembly OK；go42 dispatcher guard PASS；build43 cmd/server+assembly OK。所有容器为隔离 --rm 或测试后 rm；未打印 DSN。
