# `application/validation_api.go`

> 域：creationplatform · 角色：给画布域导出的校验包装（`ValidateSubmissionScope`/`ApprovalBaseline`/`ValidateCanvasDiff`/`ValidateResultMetadata`/`ValidateOperations`） · 迁移判断：明确退役 · 代码量：约 63 行

## 1. 角色（承担什么）

把 CP 内部的画布/会话校验函数以 `json.RawMessage`/`TaskRequest` 的 HTTP 友好签名导出，供 canvas 域或测试调用：`ValidateSubmissionScope`、`ApprovalBaseline`、`ValidateCanvasDiff`、`ValidateResultMetadata`、`ValidateOperations`。这些函数是 decommission 所说“CP 是 canvas 文档校验器”的导出面（CPF-02）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ValidateSubmissionScope(run, version, req TaskRequest)`（`:8-14`）：把 `req.Input` 解成 map → 调 `validateCreationSubmissionScope(run, version, taskIntent{TaskRequest:req, Input})`。`req.Input` 非法 JSON → 直接返回解析错误（非 409）。
- ✅ `decodeCanvasOperations(ops []CreationCanvasOp)`（`:15-23`）：把外部 `CreationCanvasOp` `json.Marshal→Unmarshal` 成内部 `creationCanvasOp`（`Position/Metadata/Patch` 从 `json.RawMessage` 变 map）。
- ✅ `ApprovalBaseline(raw json.RawMessage, ops []CreationCanvasOp)`（`:24-30`）：decode ops → `creationApprovalBaseline(string(raw), value)`。
- ✅ `ValidateCanvasDiff(repo RunTx, user string, run *model.CreationRun, before, after json.RawMessage, ops []CreationCanvasOp)`（`:31-45`）：解 before/after 成 map → decode ops → `validateCreationCanvasDiff(repo, user, run, old, next, value)`。
- ✅ `ValidateResultMetadata(repo, user, run, node, before, after)`（`:46-55`）：解 before/after 成 map → `validateCreationResultMetadata`。
- ✅ `ValidateOperations(ops []CreationCanvasOp)`（`:57-63`）：decode ops → `validateCreationOps`。
- 快照内非测试调用点：未发现（`application` 包外只有测试/legacy 适配引用；`canvas/application/document_raw.go` 只调 `DomainObjectsRaw/DocumentRaw/AddedNodeRaw` 与 `ApplyStoryboardBindingMetadata`，不调这 5 个）。→ **旧壳为了“给 canvas 用”而导出的 API，实际生产消费很少**（❓ 需以更全的检索确认；`grep` 未见）。

## 3. 连接（谁用它 / 它用什么）

- 上游：测试/旧画布适配（`cmd/server/bootstrap/legacy_*_test.go` 等）；`application_legacy_*` 内部函数。
- 下游：`application_legacy_2.go`（`validateCreationSubmissionScope`）、`application_legacy_3.go`（`creationApprovalBaseline`/`validateCreationCanvasDiff`/`validateCreationOps`/`creationDocument`）、`application_legacy_4.go`（`validateCreationResultMetadata`）、`application_contract.go`（`RunTx`）。
- 跨域边：`creationplatform → canvas`（文档/op 形状）、`→ task/assets`（经 `RunTx`）。绿地：导出面全部删除；canvas 的校验由 Canvas 2.0 自己的契约/写核提供，CP 不再被 canvas 调用。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：领域包对外导出 5 个“校验包装”，参数混用 `json.RawMessage`/`TaskRequest`/内部 `RunTx`；`RunTx` 是 `repository.Repository` 的包装，给 canvas 调用意味着 canvas 必须能拿到 CP 的 `RunTx`/`CreationRun`——**把 canvas 绑死在 CP 的会话模型上**，正是 CPF-02/CPF-03 的症结。
- 反例：`Validate*` 把“解析 JSON”与“业务校验”混在一个导出函数里；调用方难以只取纯规则。
- 可复用：无独立业务规则（只是包装）；其背后的纯规则已分别在 `submission_scope.go`/`canvas_diff.go`/`result_metadata.go`/`application_legacy_3.go` 的 L2 记录。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。Canvas 2.0 的文档/结构校验（`contract`/`Write.Apply`）由 canvas 自己拥有并导出给自身 surface/其他域；task 的意图校验在 `task/intake`；不再有 CP 的 `Validate*` 导出面。
- 保留：无。
- 最小测试：arch guard 禁止 `canvas → creationplatform`（包已不存在）；canvas 包内测试覆盖文档/字段校验；任务意图校验在 `task/intake` 测。

## 6. 证据

- `backend/internal/creationplatform/application/validation_api.go:8-63` — 5 个导出包装。
- `backend/internal/creationplatform/application/application_legacy_2.go:11-44` — `ValidateSubmissionScope` 指向的 `validateCreationSubmissionScope`。
- `backend/internal/creationplatform/application/application_legacy_3.go:90-129,256-284` — `ApprovalBaseline`/`ValidateCanvasDiff` 背后的规则。
- `backend/internal/creationplatform/application/application_legacy_4.go:10-44` — `ValidateResultMetadata` 背后规则。
- 检索：`grep` 快照非测试代码未见这些导出函数的调用点（仅 `cmd/server/bootstrap/legacy_*_test.go` 等测试引用）。
