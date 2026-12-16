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
