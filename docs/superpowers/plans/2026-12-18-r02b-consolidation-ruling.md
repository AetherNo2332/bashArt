# R02b · 分散逻辑与硬编码收口裁决（D1–D19）

日期：2026-12-18（Asia/Shanghai）。  
基线：`integration/s4-platform` `@ 28e0384d7399d1d1b2784d4146b3832687aecd06`（F1 集中评审与 E3 闭环已合入本地；PR #23 仍 DRAFT，未推送、未合 main）。  
状态：**已裁决（待按批次施工）**。本文件仅固化架构与收口裁决，不修改运行时代码；所有结论均依据 `AGENTS.md` §2/§2.1/§3/§4/§6 及 `28e0384` 代码现状。

---

## 1. 背景与核心原则

R02b（B01–B14）由多条线并行落地，功能闭环与 F1 评审已通过，但留下了若干**重复实现、跨端手工镜像与零散硬编码**，其中 4 处已出现可观测漂移（Go `CLOCK_SKEW_MS=0` 静默覆盖、TS `CLOCK_SKEW_MS` 双解析、TS 孤立代理项转义差异、TS `BridgeError`/`StoreError` 映射漂移）。

裁决遵循四条原则：

1. **按性质判，不按数字判**（`AGENTS.md §2.1`）：只消灭“第二份真源”和“第二份实现”，不为 3 行纯工具或单点运行时常量制造过度抽象。
2. **控制爆炸半径**：高漂移/小改动立刻收口（T0）；与“身份与审批边界”碰同一批文件的合并推进（T1）；大规模目录搬迁与跨端 codegen 单列后续批次并登记为债（T2），不阻塞当前线。
3. **不重复启动第二轮 F1，不从 PR 头重做 B01–B14**。
4. **跨端清单缺三件套必登记为债**：仓库当前尚未建立 `docs/design/gen2/declaration-ledger.md`，故先在本文件 §6 集中登记，待全局声明台账落位时迁入。

---

## 2. 关键边界裁决：D1 为何不抽到 `foundation/`

### 现状核对（`28e0384`）

- 全仓 `backend/` 中**只有 `assembly` 导入 `capability/agentgateway`**（`agentworker_wiring.go:13` 引根包，`agentworker_catalog.go:16` 与 `agentworker_tools.go:18-19` 引 `operations` / `operations/store`）。
- `cmd/server/main.go`（L157、L161）不直接导入 `agentgateway`，仅调用 `assembly.AgentWorkerWiringConfigFromEnv` 与 `assembly.AttachAgentWorker`。
- `agentgateway` 根包仅依赖 `capability/identity/api`；`operations` 仅依赖 `foundation/sqltext`、`foundation/tx`。
- Agent 独立进程只暴露 1 个私网 HTTP 监听端口（`agent/src/scheduler/server.ts`，默认 18081，仅回环/私网），含 1 条内部路由（`GET /internal/agent/approvals/{approvalId}`）与 12 个 `/agent/*` 转发操作；`agentgateway.AgentWorkerGateway` 是 Go 侧唯一出站调用者。

### 两层分界（核心结论）

1. **对内能力契约**（未来 `canvas`、`drama`、`shortplay` 等业务域从 Go 内部调用 Agent）：
   - 走 **`capability/agentgateway/api/`**（或各业务域自己的 `api/deps.go` 窄端口，由 `assembly/` 注入），与 `capability/task/api/`、`capability/billing/api/`、`capability/assets/api/` 同口径，**不进 `foundation/`**。
2. **内部线协议与令牌**（Go `agentgateway` ↔ Node 之间的 `X-Bashart-Agent-*` 头、HS256 `AgentDelegation`/`AgentApproval` 编解码、`VerifyPlatformAuth`、`WritePlatformError`）：
   - **留在 `backend/capability/agentgateway/`，不抽 `foundation/`**。
   - 理由：① 不存在循环依赖，`assembly` 本来就单向依赖 `agentgateway`；② 语义强绑定 Agent 边界（含 `run_id`、`operation_id`、`approval_id`、`definition_id`），且含 `net/http` 鉴权/错误写出，抽到 `foundation/` 会被切碎并向全仓暴露内部线协议；③ B13 刚因旧帧退役删除 `foundation/agentprotocol`，不应新建预留式 `foundation` 包；④ 等 D14 将 `assembly/agentworker_*` 剩余端点收进 `agentgateway` 后，线协议将彻底下沉为 `agentgateway` 私有 `internal/`。

```text
canvas / drama / shortplay ...
   │  能力契约：capability/agentgateway/api（或各自 api/deps.go，由 assembly 注入）
   ▼
capability/agentgateway   （Go 侧唯一懂 Go↔Node 线协议的包）
   │  内部线协议：X-Bashart-Agent-* / Delegation / Approval / HTTP
   ▼
Node agent 进程（私网 HTTP，agent/src/management/handler.ts）
```

> **唯一例外（重审触发条件）**：仅当未来出现第二个独立的 Go `capability/`、`modules/` 或独立 Go 服务/CLI（非 `assembly`）需要直接签发/校验 `agentworker/v1` 线协议时，再将纯值/纯函数子集提炼到 `foundation/agentworker`。

---

## 3. T0 · 立即收口（纯收口，不改协议语义与目录形态）

*原则：只删重复与修漂移，不新增 `foundation` 包，不改 `agentgateway` 目录形态。建议拆为 1 个 Go 提交 + 1 个 TS 提交，在 VM3（`192.168.90.200`）合批回归。*

| 编号 | 问题与现状位置 | 裁决 | 唯一真源（Owner） | 依据 / 验收点 |
|---|---|---|---|---|
| **D1** | Go 协议头、HS256 令牌、平台鉴权、错误写出在 `agentgateway/{config,tokens,ownercheck}.go` 与 `assembly/agentworker_contract.go:22-286` 写了双份 | 合并，删掉 `assembly` 副本 | `backend/capability/agentgateway/` | `assembly` 已单向 import `agentgateway`；后续改委托密钥只需改一处。 |
| **D2** | `backend/assembly/agentworker_tools.go:548` 用 `strings.Contains(err.Error(), "expired")` 判审批过期 | 改为 `errors.Is` | `agentgateway` 导出的哨兵错误（如 `ErrApprovalExpired`） | 符合 `AGENTS.md §4.1`，避免错误文案变动导致过期审批误判。 |
| **D3** | `CLOCK_SKEW_MS=0` 漂移：Go 在 `AttachAgentWorker` / `NewAgentWorkerPlatform` / `newAgentWorkerExecutionHandler` 用 `<= 0` 将 `0` 静默改写为 `5s`；TS 在 `management/config.ts:84-94`（严格 `/^\d+$/`）与 `store/store.ts:160-170`（`Number`+`Math.trunc`）双解析 | 统一解析与透传 | Go：`AgentWorkerWiringConfigFromEnv` 单点解析，下游不再用 `<= 0` 覆盖（区分未设置与显式 `0`）；TS：复用 `agent/src/auth/tokens.ts` 严格非负整数解析 | 消除 F1 §4 第 10 项漂移；`0` 与负值/小数行为一致。 |
| **D4** | `backend/assembly/agentworker_tools.go:118-125` 的 `agentWorkerOperationBindingDigest` 直接 `json.Marshal(struct)`；`agentworker_contract.go:354-355` 留有死代码 `var _ = sort.Strings` / `fmt.Sprintf` | 改为复用统一 `CanonicalJSON`；删死代码 | Go 唯一 `CanonicalJSON` 函数 | 与 `argsDigest` 同口径，防止后续含 map 字段再出现 F1 类 digest 漂移。 |
| **D5** | Node `canonicalJson` / `sha256Hex` / Go HTML 转义写了 3 份：`agent/src/agentcore/util.ts:23-44`、`agent/src/scheduler/tool-runtime.ts:91-118`、`agent/src/management/fingerprint.ts:31-55`（后者额外将孤立代理项 `0xd800..0xdfff` 转为 `\ufffd`） | 收口为 1 份（统一保留 `<>&\u2028\u2029` 与孤立代理项 `\ufffd` 处理） | `agent/src/auth/` 或 `agent/src/canonical-json.ts`（单一模块，三处复用） | 用 `contracts/agentworker/v1/cases.json` 共享向量统一锁死。 |
| **D6** | `agent/src/platform/client.ts:14-15,867-869` 重声明版本号与小写协议头字面量 | 复用 `auth/tokens.ts` 常量，删重复字面量 | `agent/src/auth/tokens.ts` | 消除 TS 内部第二份协议头。 |
| **D7** | Node 错误码映射重复且漂移：`management/errors.ts:44-79` 手写 `switch` 未复用 `store/errors.ts:99-101`；`agentcore/errors.ts:90-134` 与 `scheduler/runtime-bridge.ts:91-132` 重复 16 分支（前者缺 `clip()` 和 `retryAfterMs`）；`tool-runtime.ts:208-216` 把 `not_found`/`approval_*` 压成 `internal`、把 `conflict`/`idempotency_conflict` 误标为 `unavailable (retryable: true)` | 收口为单份映射 | `StoreError → PlatformCode` 归 `agent/src/store/errors.ts`；`BridgeError` 映射归 `agent/src/scheduler/runtime-bridge.ts`（保留 `clip()` 与 `retryAfterMs`） | 消除错误分类与重试语义漂移。 |
| **D8** | `isTerminalRunStatus` 已定义于 `agent/src/store/types.ts:12-15`，但仍在 `sse.ts`、`recovery.ts`、`platform/client.ts`、`cleanup.ts`、`leases.ts` 内联硬编码 | TS 逻辑处全部复用（SQL 字面量保持原样） | `agent/src/store/types.ts` | 零风险，消除状态机分叉。 |

> **文档顺手修（已随本裁决同步落地）**：`docs/greenfield/04-r02b-agent-worker-process-migration.md:35` 将 `BASHART_AGENT_APPROVAL_KEY` 误列为 Node 必需环境变量；已核查 `agent/src/` 全部 TS 文件均未引用该变量（仅 Go 持有），予以移除。

---

## 4. T1 · 合并进“身份与审批边界”批

*原则：与委托密钥分离、审批签发前独立核对、撤销屏障改造碰的是同一批文件，同批顺手收口。*

| 编号 | 问题与现状位置 | 裁决 | 唯一真源（Owner） |
|---|---|---|---|
| **D9** | Go 4 处重复 `FenceClaimed + Epoch + Snapshot` 租约校验（`agentworker_execution_control.go:305-421`、`agentworker_execution_modelstep.go:301-334`、`agentworker_wiring.go:237-279`） | 抽为单个私有 helper，4 处复用 | `backend/assembly/agentworker_execution_control.go` |
| **D10** | Go 6 处 `principal.Status != "active"` + `TaskPrincipal` / `Authorize` 错误映射重复（`ownercheck.go`、`catalog`、`context`、`tools`、`execution`、`wiring`） | 抽为单个私有 helper；状态改用 `identityapi` 常量（若未导出则补导出） | `agentgateway` / `assembly` 内部复用 |
| **D11** | `agentgateway` 两处重复注入信任头（`gateway.go:316-325`、`approval.go:142-149`） | 抽 `applyTrustHeaders` 私有 helper | `backend/capability/agentgateway/gateway.go` |
| **D12** | Go 5 套 JSON 请求解码器行为不一致（`catalog` 超长 400、`execution` 超长 413、`wiring` 不查尾随 JSON、`ownercheck` 不查超长与尾随 token、`approval` 另有一套） | 统一为 1 套严格解码器（`MaxBytesReader` 超长返 413、禁尾随 token；`approval` 透传未知字段用显式开关） | `backend/capability/agentgateway/` |

---

## 5. T2 · 单列后续结构批（不阻塞当前合并）

| 编号 | 问题 | 裁决 | 触发条件 / 推进时机 |
|---|---|---|---|
| **D13** | 跨端清单（Go ↔ TS）：协议头、18/24 错误码、`drama_episode -> drama` scope 规则、`platform.agent@1` 默认定义、env 默认 TTL | 先在 §6 登记为债；单列 codegen 批补齐三件套（真源 `contracts/agentworker/v1/manifest.json` + 字节稳定生成命令 + 陈旧检查） | T0 已保证 Go/TS 各自内部只有 1 份；升级 v2 合同或新增第 3 个业务域 scope 时必须先落 codegen。 |
| **D14** | `assembly/agentworker_*.go` 承载了 9 个 HTTP 端点、递归 JSON Schema 校验器与完整工具幂等编排；`capability/agentgateway/` 缺少 `api/`、`facade.go`、`module.go`、`surface/http/`，`operations/operations.go` 根包直接嵌 SQL | 单列结构重构批：补齐 `capability/agentgateway/` 合规形态，将剩余 10 个平台端点收口进 `agentgateway`，线协议下沉为 `internal/`；为未来 `canvas`/`drama` 调用预留 `api/` | 涉及 ~2000+ 行搬迁，当前 `arch --quiet` 0 findings；不与 T0/安全改造混批；在首个业务域需要从 Go 内部调 Agent 前完成 `api/`。 |
| **D15** | Node 活跃路径（`scheduler`/`runtime-bridge`/`tool-runtime`/`snapshot`/`recovery`）仍依赖旧 `agentprotocol/v1`、`BridgeError`、`RunBridge`、`frames.ts` 及 `server.ts` 遗留 `runWorker`（对应 F1 §4 第 6 项） | 单列清理批，连同历史合同测试一并移除/替换 | 独立 PR/批次。 |
| **D16** | `assembly/agentworker_context.go:11-12` 直接 import `modules/critique/api` 与 `modules/drama/api` 做错误 `switch` | 改为由 Provider 返回 `foundation/turncontext` 中性错误分类 | 新增第 3 个接入上下文的业务域之前收口。 |

---

## 6. T2 债务登记（待迁入 `docs/design/gen2/declaration-ledger.md`）

| 债务 ID | 缺口类型 | 缺失项（三件套） | 当前双端位置 | 退出条件 |
|---|---|---|---|---|
| **DEBT-R02B-01** | 跨端清单（D13） | 缺单源 manifest、codegen、陈旧检查（仅 `cases.json` 覆盖部分向量） | Go：`agentgateway`、`assembly/agentworker_{codes,catalog,tools}.go`；TS：`agent/src/auth/tokens.ts`、`protocol.ts`、`platform/client.ts`、`agentcore/profile.ts`、`management/config.ts` | 以 `contracts/agentworker/v1/` 生成 Go/TS 常量与错误码表并接入 CI 陈旧检查。 |
| **DEBT-R02B-02** | 能力包形态（D14） | `capability/agentgateway` 缺 `api/`/`facade.go`/`module.go`/`surface/http/`，`operations` 根包嵌 SQL | `backend/capability/agentgateway/**`、`backend/assembly/agentworker_*.go` | 完成 D14 重构且 `arch --quiet` 保持 0 findings。 |
| **DEBT-R02B-03** | 旧协议残留（D15） | Node 活跃路径仍复用 `agentprotocol/v1` / `BridgeError` / `frames.ts` | `agent/src/{server,bridge,frames,protocol}.ts`、`agent/src/worker/**` | 彻底移除旧 `/internal-agent` 协议模块与 `runWorker` 导出。 |

---

## 7. T3 · 明确维持现状 / 拒绝过度抽象

| 编号 | 项 | 裁决 | 原因 |
|---|---|---|---|
| **D17** | Node `isRecord`（7 份）、`clip`（3 份）、`readHeader`/`headerValue`（2 份）等 3 行纯工具 | 不单独建 `utils/` 包 | 遵循 `AGENTS.md §4` 禁 `shared/common/pkg/utils` 大杂烩；改到相关文件时顺手复用即可。 |
| **D18** | HTTP Transport 参数（`5s`/`30s`/`100`/`90s`/`32*1024`）、分页上限（`50`/`200`/`500`）、退避表（`[30s..300s]`）、默认静态 system prompt 与 `CONTEXT_TOKEN_BUDGET = 8192` | 维持现状 | 属于单点运行时默认配置，非第二份真源；仅在确需运维调参时再暴露为配置。 |
| **D19** | Node `store/*.ts` 中 4 处 `ctx.dialect === 'postgres' ? ' FOR UPDATE' : ''` | 维持现状（仅将 3 处默认 PG schema `'agent'` 顺手收口到 `store/core.ts` 单常量） | 单行 SQL 差异，不引入额外 QueryBuilder。 |

---

## 8. 执行顺序

1. **T0（D1–D8）**：1 个 Go 提交 + 1 个 TS 提交 → VM3 合批跑定向 + 全量 TS/Go + `cases.json` 向量 + V1/V2 回归 + `arch --quiet`。
2. **身份与审批边界 + T1（D9–D12）**：分离委托密钥签发/验证、Go 侧审批签发前独立核对、撤销屏障/角色隔离证明，顺手合入 D9–D12。
3. **T2（D13–D16）**：按触发条件另立批次推进，不与上述两批混改。

---

## 9　实施记录（2026-12-18，仅 T0 + 后续方案 A）

- **T0 Go `5adbb86`**（D1–D4）：`agentgateway` 唯一 Go 协议/令牌/鉴权/错误真源导出；`assembly/agentworker_contract.go` 仅留 canonical JSON/argsDigest；D2 sentinel `ErrApprovalExpired`；D3 零时钟偏差单点解析/透传；D4 canonical binding digest。VM3 `vm3-t0-go-tests-2.log` PASS、arch 0。
- **T0 TS `d7e16b0`**（D3/D5–D8）：单一 `canonical-json.ts`（HTML/行分隔符/控制字符/孤立代理项 + `sha256Hex`/`argsDigest`）；协议头常量复用；严格 `parseClockSkewMsEnv`；单一 `error-mapping.ts`（runtime-bridge 公开 owner/re-export，保留 clip/retryAfterMs）；`isTerminalRunStatus` 逻辑处复用。VM3 `vm3-t0-ts-targeted.log` 162/162、`vm3-t0-ts-all.log` 295/296 pass（1 skip）。
- **方案 A `0c75f4a`**：删除 `backend/capability/agent/doc.go`、`00034–00038_agent.sql`、ownership 12 行；移除依赖旧 Go 迁移文件的 legacy upgrade 用例；V1/V2 改断言旧表不存在；同步文档/README/drill note。VM3 `vm3-plana-ts-all.log` 294/295 pass（1 skip）、`vm3-plana-go-tests-2.log` PASS、arch 0、`vm3-plana-v1.log` 3.55s、`vm3-plana-v2.log` 16.83s。
- 本记录不改写 §4–§8 的裁决与债务归属；D9–D12/T1、D13–D16/T2、D17–D19/T3 仍未实施；详证与残余见交付台账 §24。
