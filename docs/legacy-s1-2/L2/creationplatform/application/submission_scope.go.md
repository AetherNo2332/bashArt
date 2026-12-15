# `application/submission_scope.go`

> 域：creationplatform · 角色：已批准方案对提交意图的范围约束（prompt/model/规格/参考图） · 迁移判断：明确退役 · 代码量：约 75 行

## 1. 角色（承担什么）

校验“要执行的任务意图是否落在已批准方案（某个 `add_node`/`update_node` op）的范围内”：提示词、模型、尺寸/秒数/质量、参考图节点列表必须与批准时一致；本期不允许视频/音频参考。被 `validateCreationSubmissionScope`（`legacy_2.go:41`）调用，是 proposal→execution 一致性的核心规则。

## 2. 业务逻辑（可验证的事实）

- ✅ `validateApprovedCreationIntent(op, req)`（`:5-24`）：
  - `meta` 取 `op.Metadata`；若 `op.Patch["metadata"]` 是 map → `mergeCreationMaps(patchMeta, op.Metadata)`（patch 先、metadata 覆盖）（`:6-9`）；
  - `prompt` 取 `meta["prompt"]`，否则 `meta["text"]`；`strings.TrimSpace(req.Prompt) != strings.TrimSpace(prompt)` 或 prompt 为空 → 409 “任务提示词已超出获批方案”（`:10-16`）；
  - `meta["model"]` 必须非空且 `== req.Model`，否则 409 “模型与已批准方案不同”（`:17-19`）；
  - `validateApprovedCreationSpec(meta, req)`（`:25-42`）：对 `size, videoSeconds, vquality, quality`：metadata 键 `videoSeconds` 对应 `seconds`；`approved = meta[...]`、`candidate = config[key]`（**注意 candidate 来自已解析的 `req.Input["config"]`，不是请求原值**）；`approved != "" && approved != candidate` → 409 “生成规格与已批准方案不同”；
    - **图片质量等价**：`equivalentCreationImageQuality(approved,candidate)`：小写相等或二者都属于 `{auto, any, ""}`（`defaultCreationImageQuality`）→ 视为一致（`:43-56`）。即 `auto`/`any`/空 三种质量写法互等；
  - `validateApprovedCreationReferences(meta, req)`（`:57-74`）：
    - `meta["referenceNodeIds"]` 必须是 `[]any`；`req.Input["referenceImages"]` 必须是 `[]any`；**数量必须相等**，且逐项 `stringValue(ref) == stringValue(image["id"])`（顺序敏感），否则 409 “参考素材数量/与已批准方案不同”；
    - `req.Input["referenceVideos"]` 或 `referenceAudios` 非空 → 409 “本期方案尚未授权视频或音频参考输入”。
  - 注意：`referenceNodeIds` 只约束 `referenceImages`；`mask` 不在比较范围（而 `task_intent_validation.go:39-41` 已拒绝 mask）。
- ❓ `meta["model"]` 与 `req.Model` 直接字符串比较：若同一逻辑模型解析后 `req.Model` 与提案里记录的 `model` 表示不同（如提案记逻辑模型名、执行记渠道模型名），会误拒；旧流程里 `req.Model` 来自 `taskIntent` 的 `Model` 字段（请求/modelKey），需确认提案写入的是哪一层（`validateApprovedCreationIntent` 读 `meta["model"]`，而 `prepareCreationTask` 用 `resolved["model"]` 作为渠道模型；两个“model”未必同一字符串）。**编码前核对**。
- ❓ `prompt` 的等价只做 trim 比较（大小写/空白/换行敏感）；`text` 与 `prompt` 任一写入 meta 即可。

## 3. 连接（谁用它 / 它用什么）

- 上游：`legacy_2.go:11-44` `validateCreationSubmissionScope`（对 `add_node`/`update_node` op 调用 `validateApprovedCreationIntent`）；覆盖 prepare/refresh/approve/execute 四处。
- 下游：`mergeCreationMaps`、`stringValue`（`application.go:114-120`）；`creationConflict`；无 IO。
- 跨域边：`creationplatform → task`（交模型/规格/参考图本就是 task 意图字段）；`→ generation`（参考角色/能力）；`→ canvas`（nodeID 与批准 op 的元数据）。绿地：CreationRun 退役，本规则不再以 CP 形式存在；Agent SDK 审批应对“批准的意图范围”有等价约束（❓ 见 L1 §8）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用原则：执行时只能使用批准时的 prompt/model/规格/参考；质量 `auto/any/空` 等价；参考图必须与批准节点顺序/数量一致；未授权视频/音频参考不得出现（fail-closed 白名单）。这些是“批准了什么就只执行什么”的防篡改/防超scope 规则。
- 反例：`model` 字段语义不统一（请求模型名/解析渠道模型/逻辑模型）；`referenceNodeIds` 依赖 `[]any` 的形状断言；规则散落在 op.Metadata/Patch/Input config 三处；错误全是 409。
- 与 `task_intent_validation.go` 有重叠（prompt 与 Input.Prompt 一致、类型/模式一致、单产物），但两处分别校验；绿地应让“意图→任务”的校验只在 `task/intake` 一处做（`ValidateSubmission` + `Preflight`），审批范围交给 Agent 侧对 `Intent` 的哈希/白名单比较。

## 5. 绿地重写落点（What if rewriting）

- 落点：**退役**（CreationRun 的批准范围校验不迁）。若新流程需要“批准后执行”的一致性：Agent SDK 2.0 审批时冻结/摘要意图（`ApprovalLedger`），执行时比对摘要（`docs/greenfield/02`/`05`）；`task.SubmitForPrincipal` 只信已授权 intent；`generation` 负责参考角色/规格校验；`canvas` 负责节点/referenceNodeId 映射。
- 保留（对照用例）：质量 `auto|any|""` 等价；参考图数量/顺序/节点 ID 一致；未授权参考类型拒绝；prompt/model/规格一致。
- 最小测试（新流程类比）：审批后改 prompt/model/size 执行 → 拒；`auto` vs `any` → 等价通过；多/少一张参考图 → 拒；带视频参考 → 拒。

## 6. 证据

- `backend/internal/creationplatform/application/submission_scope.go:5-24` — 入口与 prompt/model 校验。
- `backend/internal/creationplatform/application/submission_scope.go:25-56` — 规格与图片质量等价。
- `backend/internal/creationplatform/application/submission_scope.go:57-74` — 参考图数量/节点/禁视频音频。
- `backend/internal/creationplatform/application/application_legacy_2.go:11-44` — 唯一调用上下文（提交项范围）。
