# R02b F1 · T37 唯一集中代码 review 交付记录

日期：2026-12-17（Asia/Shanghai）。结论：**F1 已完成（本地 DRAFT 交付，不代表完整 S4 已通过、未合 main、未推送、CI 未运行）**。本记录冻结基线、独立评审结论、主控逐项修复与验证、以及仍未验证/未裁定项。

## 1. 冻结基线与差异范围

- **基线**：`b76492c`（R02b 实施前基线）；**集中 review 快照**：`46f7b36`（HEAD 于 F1 评审开始前）；**F1 修复提交**：`d160dc1`。
- **评审差异**：`git diff b76492c..46f7b36` 共 234 files（+47,442/−29,513），另补 F1 修复 `d160dc1` 12 files（+103/−25）。主要目录：`backend/capability/agentgateway/**`、`backend/assembly/agentworker_*`、`agent/src/{store,migrations,auth,management,platform,scheduler,agentcore}/**`、`agent/scripts/**`、`contracts/agentworker/v1/**`、`docs/**`。
- 评审前快照 `46f7b36` 与修复后 `d160dc1` 均未改受保护未跟踪文件 `docs/greenfield/05-slice4-agent-execution-plan.md`；未推送、未合 main、未改远端 PR、未触生产/Canvas/Astra。

## 2. 评审方式与结论

- 独立只读原生 DSH 子代理 `f1-reviewer`（不写文件、不操作 Git/VM3）按 review v1.1 与 B02 合同审查 Go 网关/平台端口/Node 管理/调度/store/恢复/工具回执/迁移演练/证据声明。
- **初始 Verdict：ISSUES FOUND**（1 high、2 medium、2 low；无已发现的安全绕过或数据丢失型 blocker）；主控逐条核实后修复/收紧记录，残留事项列入 §4。

## 3. 原问题、处理与验证

| ID | 严重度 | 原问题 | 处理（仅原问题/受影响路径） | 验证 |
|---|---|---|---|---|
| F1 | **HIGH** | Node `canonicalJson`/`argsDigest` 用 JS `JSON.stringify`，Go `agentWorkerCanonicalJSON` 用 `json.Marshal` 默认 HTML 转义；含 `& < >`（及 U+2028/U+2029）的写工具审批在 `tools/invoke` 重新计算 args digest 不一致→403 `approval_invalid`，正常审批永久失败 | `agent/src/scheduler/tool-runtime.ts` 与 `agent/src/agentcore/util.ts` 对字符串/键镜像 Go 转义：`\u003c`、`\u003e`、`\u0026`、`\u2028`、`\u2029`；`contracts/agentworker/v1/cases.json` 新增 `args_digest_vectors`（含中文、HTML 字符、U+2028/29、嵌套数组与布尔/整数）；Go `TestAgentWorkerContractCasesFile` 与 Node `scheduler-tool-runtime.test.ts` 同读该向量断言 canonical + sha256 | `vm3-f1-go-fixes.log`（Go case + worker 测试 PASS）；`vm3-f1-ts-fixes.log` 66/66 PASS（含 shared vector）；`vm3-f1-v1.log` V1 2.52s PASS；`vm3-f1-v2.log` V2 16.93s PASS；`vm3-f1-ts-all.log` 283 tests/282 pass/1 skip |
| F2 | MEDIUM（声明） | 交付文档把 V2 扩展示例称为“撤权在途无副作用”，但实际仅验证到 pending approval 时停用 owner 后批准被 401 拒绝；未验证在途 model/tool 调用期间撤权、扣费后/终态前中断、释放前中断、通知丢失 | 收紧 `04-r02b...`、§22、06 等措辞：列出已验与**未验**；F1 记录 §4 列明未验故障点；不新增/不夸大为已验 | 文档核对（本记录 §4） |
| F3 | MEDIUM（声明） | `migration-drill.mjs` S4 的 `overwriteOldBackupRefused`/`preWriteRollbackAvailable` 是字面常量，未证明任何自动拒绝路径；旧备份覆盖只是流程约束 | 删除两个字面量字段；S4 仅报告 `oldBackupContainsNewWrite`、可表示表、反向 upsert hash 与 `procedureNote`；06/ledger 改为“流程约束、无自动拒绝覆盖守卫”；重跑 SQLite/PG drill | `vm3-b11-drill-sqlite-2.log`、`vm3-b11-drill-pg-2.log` 均 `ok=true`，S4 新输出无硬编码拒绝字段 |
| F4 | LOW | Node `server.ts main` 对完整旧式 `BASHART_AGENT_ENDPOINT/TOKEN/WORKER_ID` 仍运行旧 `/internal-agent` worker；Go 路由已退役，会静默轮询死端点 | `main` 对完整旧配置明确退出 2 并提示已退役（`runWorker` 仅供历史 bridge/worker 合同测试导出，不再被 main 选择）；`server.test.ts` 新增完整旧配置断言（退出 2、不泄 token） | `vm3-f1-ts-fixes.log` 66/66 PASS（含 server.test.ts） |
| F5 | LOW | Go `tools/invoke` 的 control 校验未检查 `cancel_requested`，与 model-step 不一致 | `agentworker_wiring.go` 的 `VerifyControl` 在 Task `FenceClaimed` 后新增 `lease.CancelRequested` → `lease_lost`；当前无公开 Go cancel 端点，未新增专门 live cancel 用例（记为残余测试缺口） | 编译/worker 测试通过；V1/V2 回归通过 |

## 4. 残余风险 / 未决项（必须随交付保留）

1. **V2 故障点覆盖边界**：已验=到期接管、旧代次 guarded append `lease_lost` 零行、SSE 断流 `Last-Event-ID` 续读、回执响应丢失经 `tools/result` 对账不重调、E3 in-flight true→false、停用后新发送拒绝、pending approval 时停用后批准被拒且工具零副作用/无二次模型步。**未验**=在途 model/tool 调用期间撤权交错、扣费后/终态前中断、释放前中断、Redis 通知丢失、真实旧进程被杀后仍尝试写（由 stale-guard probe 以旧 guard 直接对 Agent PG 验证）。
2. **V2 两 Go 实例**为同进程内两套独立 `Platform` 装配/连接池（共享真实 PG17 + Redis），两 Node 为真实独立子进程；不是两个独立 Go OS 进程。
3. **D4 独立核对边界**：B04 网关在用户 approve 时经 Node 内省读取绑定并签发批准凭证；Go `tools/invoke` 独立校验凭证签名/绑定、控制 lease/fence、owner 活跃、当前目标授权、工具 live 目录；但 Go 侧没有独立保存的 pending 审批/冻结快照用于签发前逐字段比对（绑定字段来源仍是 Node）。业务域最终授权、幂等与真实副作用在 Go；按 B02 冻结流程接受，记为残留边界。
4. **对称委托密钥**：`BASHART_AGENT_DELEGATION_KEY` 由 Go/Node 共享以验签入站委托；持有 Node 密钥/环境者可伪造任意用户的委托调用 Go 平台。批准凭证密钥仅 Go 持有，Node 不能签批准凭证；部署必须隔离密钥并限制 Node 主机访问。
5. **计划内交接/撤销屏障**：仅到期接管；无 Go seal/revoke-without-complete 端点；不声称两库瞬时一致撤销。
6. **Node 旧代码残留**：旧 `runWorker`/`AgentBridge`/`worker/**` 历史合同测试仍保留；`main` 已不选择旧回退；若要求彻底删除 Node 旧协议模块及测试，需另立批（当前 F1 仅按原问题修 main 入口）。
7. **E3 完整清理链已补证**：V2 验证真实 `/control/inflight` 线协议 true→false；V1 扩展（`vm3-f1-e3-v1.log`，2.63s）用真实 SQLite/Node/Go 链验证：注入在飞 `agent.run` control probe Task → 公共 DELETE session 后仅软删保留（`e3SoftDeleteRetained=true`）→ `Task.CancelTask` 取消 probe → Node 维护清理 `cleaned=1`，session/messages/runs/events 全 0（`e3CleanupPurged=true`）。该缺口已闭合（probe 直接 `SubmitControlLease` 构造，非调度器领取；调度路径由 V1/V2 正常 run 覆盖）。
8. **B11 S4**：旧备份不覆盖新数据是流程约束（无自动拒绝守卫）；S0 夹具在 Node schema 上构造；F1 当时旧 Go 00034–00038 真实数据迁入仅由 `store-migration.test.ts` 覆盖；**2026-12-18 方案 A 已删除旧迁移文件与该升级用例**（未上线无存量；Node 自身 0001/0002 迁移、ledger、幂等/guard 测试保留；旧可部署坐标 `9349844` 仍含旧迁移）。PG 运行时/迁移角色分离是运维流程，代码只校验同 URL/表前缀，不强制角色权限。
9. **AgentCore/上下文边界**：context 去重缓存仅进程内存；Snapshot 无 system prompt 字段（每步 enricher 注入）；skills 默认空白名单；工具 description 不进快照；同一未确认 stepId 的 context provider 内容变化会撞 `duplicate_step_mismatch` fail-closed；Live 多轮续聊（跨 Run prior history）未做端到端 live 用例。
10. **时钟/配置**：`CLOCK_SKEW_MS=0` 被强制回退到默认 5s（仅边界精度）；`cmd/server` 强制要求 4 个 Agent worker env，缺任一项启动失败；`V2` 双副本抢发时可能短暂出现一次 `snapshot build skipped ... recovery_inconsistent`（另一副本未建 Run 窗口，安全跳过、无双写，已观察记录）。
11. **F5 专门测试缺口**：`cancel_requested` 拒绝仅在 `VerifyControl` 新增检查，无公开 Go cancel API 供 live 单测；靠代码审查与编译/回归验证。
12. **F1 声明范围**：Canvas、S5 面板 UI、生产 cutover 不在 R02b/F1 范围；D09 工程重建范围未裁定单列；CI 未运行（未授权推送）；F1 当时旧历史迁移 00034–00038 未删除、旧数据/生产 DB 未操作；**2026-12-18 方案 A 已将旧 00034–00038 与空壳 `capability/agent/doc.go` 从当前树删除**（旧可部署 `9349844` 仍保留用于回退），生产数据删除仍未执行；F1 不等于完整 S4 验收。

## 5. F1 后验证汇总（VM3）

- `vm3-f1-ts-fixes.log`：TS typecheck/build + 受影响 6 个测试文件 66/66 PASS（含 shared args vector、server legacy rejection、agentcore/recovery/runtime bridge）。
- `vm3-f1-ts-all.log`：全量 `dist/test/*.test.js` 283 tests / **282 pass / 1 skip（PG 占位）/ 0 fail**。
- `vm3-f1-go-fixes.log`：`TestAgentWorkerContractCasesFile|TestAgentWorker|TestNewAgentWorkerPlatform` PASS；v1/v2 live 测试二进制重建成功。
- `vm3-f1-v1.log`：V1 新边界 2.52s PASS（2 upstream calls、balanceDelta 39、Go 旧 Agent 表 0 行）。
- `vm3-f1-e3-v1.log`：V1 + E3 闭环 2.63s PASS（`e3ProbeTask=00000000-…44`、`e3SoftDeleteRetained=true`、维护 `cleaned=1`、`e3CleanupPurged=true`，session/messages/runs/events 全 0）。
- `vm3-f1-v2.log`：V2 扩展 16.93s PASS（holder B→A 接管 epoch/fence 递增；`staleRows=0`、`faultInjected=true`、`inflightBefore=true→after=false`、`resumeIDs=[3 4 5 6 7]` terminal；`revokeApproveStatus=401`、`review2=pending`、`goJournal2=0`、`nodeReceipts2=0`、calls=3；第二次执行出现同一双副本抢发 `recovery_inconsistent` 安全跳过日志）。
- `vm3-b11-drill-sqlite-2.log`、`vm3-b11-drill-pg-2.log`：S0–S4 复跑均 `ok=true`，S4 仅流程约束/增量 upsert（无硬编码拒绝字段）。
- `vm3-f1-arch-schema.log`：`go build ./...`、`arch --quiet` **0 findings/no baseline/no exemptions**、离线 `TOOL_SCHEMA.json` 12 工具 `cmp` 字节一致。
- 历史可复用证据：`vm3-b03-store-pg-live.log`、`vm3-b06-operations-pg-live.log`、`vm3-b14-v3.log`、`vm3-b14-drama-compose.log`、`vm3-b14-contract.log`、`vm3-b13b-go-tests.log`（V3 三域/工作台/合同/race/arch；B13 后全测）。**V3 单独说明**：`vm3-b14-v3.log` 首次运行含 1 个 cases 相对路径 FAIL（contracts 未同步）与 1 个无 ffmpeg SKIP；随后 `vm3-b14-contract.log` 与 `vm3-b14-drama-compose.log` 分别单独重跑 PASS，无“一次全绿”日志，按实际列明。

## 6. 交付状态

- 本地提交：`d160dc1`（F1 修复）及此前 R02b 提交（`b741f79`/`be59973`/`9349844`/`b43ac86`/`882ac07`/`cd2b369`/`31da316`/`d174db6`/`35d0876`/`51b7120`/`ab6b281`/`3b85dd9`/`0dc239f`/`124267c`/`d8c0973`）。
- `git status` 仅剩受保护未跟踪 `docs/greenfield/05-slice4-agent-execution-plan.md`。**PR #23 仍 DRAFT、未推送、未合 main；CI 未运行；回滚/恢复方式见 `06-r02b-s5-recovery-checklist.md`。**
