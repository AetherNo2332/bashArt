# R02b — Agent Worker 独立进程迁移（已实施，PR #23 DRAFT）

日期：2026-12-17（Asia/Shanghai）。权威评审：`F:\codex workspace\bashart-R02b-agent-worker-review-20261217.md` v1.1；合同：`docs/superpowers/plans/2026-12-17-r02b-b02-worker-contract.md`（含实施补记）。本文取代 `02-slice4-agent-sdk-v2-alignment.md` / `03-slice4-boundary-decisions.md` 中“Go `capability/agent` 运行时 + `/internal-agent` 帧”的旧归属；未合 main，不宣称完整 S4 或生产 cutover。

## 1. 目标与最终归属

- **Node/TS Pi Worker 是唯一 Agent 写者**：`agent/src/scheduler/**` 调度、`agent/src/management/**` 私有管理 HTTP/SSE、`agent/src/agentcore/**` profile/快照/上下文/恢复、`agent/src/store/**` Agent 专属 12 表存储与迁移、`agent/src/platform/**` Go 平台 v1 客户端。Node 不访问平台表、不持渠道密钥/用户登录凭据。
- **Go 保留平台权力**：`cmd/server` 装配公共 `/agent/*` 网关（`capability/agentgateway`：登录/主体、委托 HMAC、批准凭证、owner check、SSE 转发/背压）、私有平台端口 `/internal/platform/agent/v1/*`（control submit/claim/renew/release/inflight、model-step、profile、tools/invoke、tools/result、context/fetch）以及 Task/Billing/Identity/LogicalModel/Assets/Provider/Critique/Drama 权威。Go 无 Agent 调度循环、无 Agent 存储写权、无 `/internal-agent/*` 路由。
- **数据隔离**：12 张 `agent_*` 表归 Node 独占库（SQLite 独立文件或 PG 独立 schema + 独立运行时/迁移角色）；Go 平台 DB 不再包含历史 `00034–00038_agent.sql` 的 `agent_*` 结构（2026-12-18 方案 A 已从当前树移除，旧可部署坐标 `9349844` 仍可从 Git 历史恢复）。Go 新平台操作账本 `agent_platform_operations` 归 Go（`00045_agentgateway.sql`）。
- **旧五辅助包**：`agentcontext` 的排序/预算/裁剪/去重已进 Node `agentcore`，Go 仅留中立 `foundation/turncontext` 读契约；`tools/toolbox`、`agentprofiles`、`agentmemory`、`agentreceipt` 无生产调用方，已移除（对应规则/持久化在 Node `agentcore`/`store.memories`/`store.receipts`）。旧 `foundation/agentprotocol` 帧校验删除，仅 B05 需要的错误码保留为 assembly 常量。
- **旧 `capability/agent`**：运行时/store/路由/快照/审批/tasklease 全部移除；2026-12-18 方案 A 进一步删除空壳 `doc.go` 与历史迁移 `00034–00038_agent.sql`（连同 ownership 12 行），当前树不再有 `backend/capability/agent/`，G6 守卫在无旧表清单下保持 0 findings。

## 2. 进程拓扑

```
客户端 / 业务调用方
   │  /agent/*、/internal/platform/agent/v1/*（公网只暴露 /agent/* 与 owner check）
   ▼
Go 实例（可横向多副本，共享 PG + Redis）
   │ 公共网关：身份/委托/批准凭证/SSE 流
   │ 私有平台端口：Task/Billing/model/tools/context
   ├──────────────► Node Worker 私有管理 listener（仅内网/回环）
   │                   │ 管理 API/SSE、调度器、Pi loop、AgentStore
   │                   ▼
   │                Agent 专属 SQLite 文件 / PG 独立 schema（12 表 + Node 迁移账本）
   │                   │
   │                   └──► Go /internal/platform/agent/v1/*（服务 token + 用户委托 + 控制租约三元组）
   ▼
PostgreSQL（平台权威） + Redis（共享 KV）+ 受控模型/Critique/Drama 业务域
```

## 3. 运行配置与切换

- Go 必需：`BASHART_AGENT_WORKER_URL`、`BASHART_AGENT_PLATFORM_TOKEN`、`BASHART_AGENT_DELEGATION_KEY`、`BASHART_AGENT_APPROVAL_KEY`；可选 TTL/时钟/限额变量见 `assembly.AgentWorkerWiringConfigFromEnv`。`cmd/server` 只装配 Node-worker 边界；已无 `BASHART_AGENT_RUNTIME_MODE`/legacy 分支。
- Node 必需：`BASHART_AGENT_PLATFORM_URL`、`BASHART_AGENT_PLATFORM_TOKEN`、`BASHART_AGENT_WORKER_ID`、Agent DB（`BASHART_AGENT_DB_URL`+`BASHART_AGENT_DB_SCHEMA` 或 `BASHART_AGENT_SQLITE_PATH`）、`BASHART_AGENT_DELEGATION_KEY`、`BASHART_AGENT_PRIVATE_HOST/PORT`、`BASHART_AGENT_WORK_ROOT`（`BASHART_AGENT_APPROVAL_KEY` 仅 Go 持有，Node 不需要）；完整变量见 `agent/src/scheduler/config.ts` 与 `agent/src/management/README.md`。
- SQLite 先执行 `node dist/src/store/cli.js up`（`BASHART_AGENT_MIGRATION_SQLITE_PATH`）；PG 先创建 `agent_*` 独立 schema 并由迁移角色执行 `BASHART_AGENT_MIGRATION_DB_URL=... BASHART_AGENT_MIGRATION_SCHEMA=... node dist/src/store/cli.js up`。运行时角色不得与迁移角色混用，日志不得出现 DSN/令牌/凭据。

## 4. 已交付批次与验证证据（PR #23 DRAFT）

| 批次 | 提交 | 证据 |
|---|---|---|
| B01/B02 映射与冻结合同 | `d8c0973` `124267c` `0dc239f` | 合同/映射文档；共享鉴权/令牌助手；`contracts/agentworker/v1/cases.json` |
| B03 Node 专属存储/迁移 | `51b7120` | SQLite 测试 39/39；VM3 PG17 `vm3-b03-store-pg-live.log` PASS |
| B04–B06 Go 网关/执行/工具与账本 | `ab6b281` `3b85dd9` | `vm3-b04-gateway-race-2.log`、`vm3-b04b06-go-race.log`、`vm3-b06-operations-pg-live.log`、arch 0 |
| B07/B08 Node 管理面/调度/Pi 桥接 | `35d0876` `d174db6` `31da316` | `vm3-b03b08-ts-all-2.log` 245/246 PASS（1 skip PG） |
| B09 AgentCore | `cd2b369` | `vm3-b09-agentcore-tests.log` 36/36 PASS |
| B10 Go/Node 接线、E3 in-flight、V1 | `882ac07` | `vm3-b09b10-ts-all.log` 281/282 PASS；`vm3-b10-v1-worker.log` V1 PASS 2.51s（Go 旧 Agent 表 0 行） |
| B11 S0–S4 迁移/回退演练 | `9349844` | `vm3-b11-drill-sqlite.log`、`vm3-b11-drill-pg.log` 均 `ok=true` |
| B12 V2 双实例/接管/断流/回执间隙/停用 | `be59973` + Round 2 | `vm3-b12-v2-ext.log` PASS 16.92s（含旧代次 guarded 写入 lease_lost/零行、E3 in-flight true→false、pending approval 时停用后批准 401 且工具零副作用）；`vm3-b13b-v2.log` PASS 15.15s；`vm3-b13b-v1.log` V1 2.51s |
| B13 退役旧 Go Agent 运行时/包/路由 | `be59973` | assembly 全测 21.2s PASS；race 子集 66.8s PASS；`arch: OK 0 findings`；`scripts/arch` PASS；离线 schema 12 工具字节一致；`vm3-b13b-go-tests.log` |
| B14 V3 三域/工作台/合同/离线 schema | 本批 | `vm3-b14-v3.log`、`vm3-b14-drama-compose.log`（真实 ffmpeg PASS 0.89s）、`vm3-b14-contract.log`（共享 cases PASS + 分区构建）；未执行 F1/CI |

V1 关键事实（新边界）：上游调用 2 次、余额差 39、审批 `approve` + 幂等重放、真实 Critique `cancel` 一次、两步各自唯一结算、Go/Node operation key 一致、事件 seq 1..7 且 terminal 最后、Node release succeeded、Go 旧 12 表全 0 行。

E3 真实清理闭环（F1 轮补充，`vm3-f1-e3-v1.log` 2.63s PASS）：V1 完成后以 `SubmitControlLease` 注入与 runID 绑定的在飞 `agent.run` probe Task → 公共 `DELETE /agent/sessions/{sid}` 仅软删保留（`e3SoftDeleteRetained=true`）→ 取消 probe Task → Node 维护 `cleaned=1`，session/messages/runs/events 全 0（`e3CleanupPurged=true`）。V2 另验真实 `/control/inflight` 线协议 true→false。

V2 关键事实：两个独立 Go Platform（共享真实 PG17 + Redis）、两个 Node 副本（共享 Agent PG schema）；holder `node-worker-a` 在审批前被 kill 后 `node-worker-b` 以 epoch/fence 递增接管；survivor 的 `tools/invoke` 响应被丢弃（Go 已执行并记账、Node 回执间隙），Node 经 `tools/result` 取回已成功结果并完成 receipt，上游仍仅 2 次、余额差 39、无二次调用/结算；SSE 断流后以 `Last-Event-ID` 续读严格 `seq > cursor` 且 terminal 收尾；停用所有者后新发送 4xx、Agent 行数不变、上游仍 2 次。

## 5. 明确边界 / 未决项

- 计划内交接首版只实现“等到期后接管”；无 Go `seal/revoke-without-complete` API。V2 已验：到期接管、旧代次 guarded append `lease_lost` 零行、SSE 断流续读、回执间隙经 `tools/result` 对账、E3 in-flight、停用后新发送拒绝、pending approval 时停用后批准被 401 拒绝且无工具/二次模型步；**未验**：在途 model/tool 调用期间撤权交错、扣费后/终态前或释放前中断、Redis 通知丢失、真实旧进程被杀后仍尝试写（旧代次写由独立 probe 模拟 guarded append 验证）。不声称两库瞬时原子撤销。
- D4 残留：Go 网关在 decide 时读取 Node 绑定并据此签发批准凭证，Go `tools/invoke` 独立校验凭证绑定、当前 owner/target 授权与工具 live 目录；但“Go 在签发前独立核对目标/内容对冻结快照”的独立待批记录未落 Go 侧（绑定源自 Node），业务域最终授权/幂等/事实仍在 Go，记为交付边界。
- Node 旧 `/internal-agent` worker/`bridge` 模块仍作为历史合同测试对象存在；`main` 已不再选择旧回退，完整旧式 env 会以配置错误退出 2。共享 `DELEGATION_KEY` 为对称密钥（Node 可验委托但不能签批准凭证）；启用旧/新配置时须按部署清单授权。
- F1 唯一集中 review 记录与残余清单见 [2026-12-17-r02b-f1-review-record.md](../superpowers/plans/2026-12-17-r02b-f1-review-record.md)：F1 修复 `d160dc1`（call_digest 跨语言 HTML/行分隔符转义、共享向量、旧配置退出 2、`cancel_requested` 校验、S4/V2 声明收紧）；本地 DRAFT，未合 main、未推送、CI 未运行，不宣称完整 S4。分散逻辑与硬编码收口裁决（D1–D19）及债务登记见 [2026-12-18-r02b-consolidation-ruling.md](../superpowers/plans/2026-12-18-r02b-consolidation-ruling.md)。
- `context` 去重缓存仅进程内；跨进程重启重新读取只读上下文；不持久化缓存。
- `Snapshot` 不含 system prompt 字段：Node 每步由 `createStepContextEnricher` 注入默认静态 prompt + 上下文块；skills 静态白名单默认空；工具 description 不进快照（仅展示缺失，不影响执行）。
- 双副本抢发瞬间另一副本可能看到“已 claim 未建 run”并触发 continuation `recovery_inconsistent` 后安全跳过/不写；单写仍由 store/lease 保证，已记边界。
- 2026-12-18 方案 A：当前树已删除旧 `00034–00038_agent.sql` 与空壳 `capability/agent/doc.go`；旧可部署版本 `9349844` 仍保留它们用于回退恢复（见 06 清单）。生产旧数据删除/生产 DB 操作未执行且需另行授权。D09 未裁定项仍单列；未推送到远端，PR #23 仍 DRAFT，CI 未因未授权推送而运行。
- S5 可部署旧版本（`9349844`，最后含 legacy 模式与旧 Go Agent 运行时）与回退/恢复清单见 [06-r02b-s5-recovery-checklist.md](06-r02b-s5-recovery-checklist.md)。

## 6. 后续目标态：loop 提供方边界（2026-12-24，Phase 0 见 PR #53）

本文记录的是已实施的 R02b 归属（Node/TS Pi Worker 独占调度/管理/12 表存储，Go 保留网关与平台 v1）。后续目标设计把其中的 **agent loop 本体** 显式收为 Node Worker 内可替换的 provider：Node 宿主保留租约、存储、平台调用、canonical 内容、step 幂等、事件确认、恢复与压缩确认、审批回执，loop provider 只做“模型→工具→模型”循环；Go 对 loop 实现零知情。当前 TS Pi SDK 是该边界的第一个 provider；Phase 1 默认 `pi-process` 经 stdio NDJSON 每 run 一子进程；换 loop（如 Rust `rpi-agent`）只换 provider，不改本文的平台契约/表/协议帧。见 `docs/design/gen2/agent-loop-provider-boundary-2026-12-24.md`（AL-01~05 已裁决，Phase 1 已落地）。
