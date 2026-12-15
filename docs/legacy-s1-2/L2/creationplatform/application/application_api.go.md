# `application/application_api.go`

> 域：creationplatform · 角色：CreationRun 的 11 个用例入口（HTTP 端口实现） · 迁移判断：明确退役 · 代码量：约 137 行

## 1. 角色（承担什么）

把 CreationRun 的 11 个动作暴露成 `Application` 的方法，供 `cmd/server/creation_http.go` 的 `CreationHTTPPort` 调用、经 `handler/creation.go` 的 `/api/creation-runs` 15 条路由到达前端。每个方法都是“`ready()` → 解码 `CreationRequest` → 转发内部用例 →（需要时）JSON 序列化”的薄壳。

## 2. 业务逻辑（可验证的事实）

- 11 个入口（`application_api.go:8-137`）：
  1. `CreateCreationRun(userID, req) (*CreationDetail, error)`（`:8-17`）→ `createCreationRun`
  2. `ChangeCreationRun(userID, id, action, req)`（`:19-32`）→ `changeCreationRun`，输出 JSON
  3. `PrepareCreationSubmission(userID, id, req)`（`:34-43`）→ `prepareCreationSubmission`
  4. `RefreshCreationSubmission(userID, id, req)`（`:45-54`）→ `refreshCreationSubmission`
  5. `ApproveCreationSubmissions(userID, id, req)`（`:56-69`）→ `approveCreationSubmissions`，输出 JSON
  6. `ExecuteCreationSubmission(userID, id, req)`（`:71-80`）→ `executeCreationSubmission`（返回 `*model.Task`，经 `taskOutput` 脱敏）
  7. `CreateRunCanvas(userID, id, req)`（`:82-95`）→ `createRunCanvas`
  8. `CommitCreationCanvas(userID, id, req)`（`:97-110`）→ `commitCreationCanvas`
  9. `GetCreationRun(userID, id)`（`:112-117`）→ `getCreationRun`
  10. `ListCreationRuns(userID)`（`:118-127`）→ `listCreationRuns`
  11. `CreationCanvasSnapshot(userID, id)`（`:128-137`）→ `creationCanvasSnapshot`
- 每个方法开头都 `if err := s.ready(); err != nil { return ..., err }`；`decodeCreationRequest` 失败原样返回（`:12-15` 等）。
- ✅ 入口与路由对应（`handler/creation.go:74-87`）：`GET/POST /api/creation-runs`、`GET/PATCH /api/creation-runs/:id`、`POST /:id/{claim,heartbeat,release,proposal-approve,proposal-invalidate}`（→ `ChangeCreationRun` 的 action）、`POST /:id/submissions/{prepare,approve,refresh}`、`POST /:id/execute`、`POST /:id/canvas`、`GET /:id/canvas-snapshot`、`POST /:id/canvas-commit`；请求体上限 2MB（`handler/creation.go:37`），全部 `currentUser` 会话鉴权。
- ✅ 返回类型混合：`ChangeCreationRun`/`ApproveCreationSubmissions`/`CreateRunCanvas`/`CommitCreationCanvas`/`ListCreationRuns`/`CreationCanvasSnapshot` 在应用层就 `json.Marshal` 成 `json.RawMessage`（`:31,68,94,109,126,136`）；`CreateCreationRun`/`Prepare/Refresh` 返回结构体、`Execute` 返回 `*model.Task`、`Get` 返回 `*CreationDetail`——同一层对外形状不统一，说明是“HTTP 端口直接寄生在应用层”。
- 注意：`ChangeCreationRun` 是 5 个动作（含 `claim/heartbeat/release/save/proposal-approve/proposal-invalidate`）的总入口；`save` 是 `PATCH /:id`，其余是 `POST /:id/<action>`。
- ❓ 无 authorization 校验：这些方法只接 `userID` 字符串，不校验 principal；归属由 store 的 `user` 过滤保证（`CreationRun(user,id)`）。但 `ready()` 之后没有角色/能力检查（如 `FeatureShortDrama` 之类），旧路由靠 `currentUser` + store owner 过滤。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/creation_http.go:9-...`（`contentHTTP.ListCreationRunsRaw/GetCreationRunRaw/...` 逐个调本文件）；`handler/creation.go:11-87` 经 `CreationHTTPPort` 调到 `contentHTTP`；`service/aliases_types.go:186-192` 的 7 个别名。
- 下游：`application.go`（`decodeCreationRequest`、`ready`）、`application_legacy_1..4.go`、`run_actions.go`、`application_legacy_3.go`（画布）、`validation_api.go`、`application_projection.go`。
- 跨域边：**读/写** `canvas`（`Get`→`Task`、`CreateRunCanvas`→`commands`、`CanvasSnapshot`）、`task`（`Execute`→`PrepareCreationTask`/`CommitCreationTask`、`TaskForUser`）、`assets`（`creationResultContains` 校验时需要 `ResourceForUser`/`AssetsForUserIDs`）、`logicalmodel`（经 Prepare/CreationPriceSignature）。绿地：`/api/creation-runs` 与 15 条子路由不建（`PR13 docs/README.md §三`）；对应产品面交 Canvas 2.0 + Agent SDK 2.0 + `modules/critique`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：应用层直接返回 `json.RawMessage`/`model.Task`，HTTP 形状泄漏到领域；`ready()` 重复 11 次；同一“ticket”既可能是结构体也可能是 JSON。
- 反例：11 个入口覆盖“会话、提案、报价、审批、执行、画布、列表”，把 4 个域的操作全放进一个 Application；这与 decommission §9 认为“CreationRun 是单消费者会话聚合”一致——最终新仓拍板整体退役。
- 可复用：`Create → Prepare quote → Approve → Execute` 的幂等与批准链、`claim/heartbeat/release` 的租约语义、以及“会话键 `ClientKey` 幂等创建”是产品流程精度的来源，可作 Agent SDK run/approval 的对照用例（不是绿地的实现清单）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不迁**（`/api/creation-runs` 退役）。语义去向：创建/列举/读取会话 → Agent SDK 2.0 的 session/run（`docs/greenfield/02`/`03`）；提案/审批 → Agent SDK 审批闸门（`ApprovalLedger`）；画布快照/提交 → Canvas 2.0 读面/`Write.Apply`；AI 评图 → `modules/critique`；任务与计价 → `task`/`generation`/`billing` 门面。
- 保留：客户端 `ClientKey` 幂等创建（同键同内容回放、异内容冲突）；执行 epoch/lease；`submissions` 一次 1..20 项、逐项执行；报价过期/批准后改价拒绝。这些是旧产品已验证的精度，需在新 Agent SDK/Canvas 流程里逐条对照（见 L1 §8）。
- 最小测试（如新流程实现）：同 `clientKey` 重放不新建；`PATCH` 状态机校验；未批准执行被拒；并发 claim 只有一个 epoch 生效（注意旧 `claim` 不查旧租约）。

## 6. 证据

- `backend/internal/creationplatform/application/application_api.go:8-137` — 11 个入口。
- `backend/internal/handler/creation.go:9-90` — `/api/creation-runs` 路由与 2MB 体限。
- `backend/cmd/server/creation_http.go:9-75` — HTTP 端口到 Application 的转发。
- `backend/internal/handler/creation_platform.go:17-155` — 对照：`/api/platform/v1` 的 10 条路由。
- 圣经：`PR13 docs/README.md §三`；`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §9（原落点，已改判）。
