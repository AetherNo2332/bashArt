# `operation.go`

> 域：creationplatform · 角色：任务类型 / 参考分组 / 操作名推导（GEN-01/02/03、TSK-03） · 迁移判断：收敛合并 · 代码量：约 90 行

## 1. 角色（承担什么）

旧壳里被最多外部消费方直接调用的“共享业务规则”：能力→任务类型（`TaskType`）、参考 kind→输入分组键（`ReferenceGroupKey`）、图片/视频操作名推导（`DeriveImageOperation`/`DeriveVideoOperation`/`DeriveOperation`）。它不持有状态，是 `canvas`/`workbench`/`shortplay`/`bootstrap` 共用的纯函数集，也是 GEN-01..03 的来源。

## 2. 业务逻辑（可验证的事实）

- ✅ `TaskType(capability)`：trim+lower 后须为四种能力之一，否则返回空串；结果为 `"canvas_" + capability`（`operation.go:9-16`）。即文本也是 `canvas_text`，不是 `text`。→ **TSK-03**：新仓 `capability/task` 的 `TypeForCapability` 成为唯一起源（`task/api/contract.go` `ControlPlane.TypeForCapability`）。
- ✅ `ReferenceGroupKey(kind)`：`image→referenceImages`、`video→referenceVideos`、`audio→referenceAudios`，其余返回 `""`（`:18-30`）。**只按 kind，不看 role**；mask 在 `references.go` 走单独 `mask` 槽，不经过此函数（`references.go:76-79`）。→ **GEN-03**：新仓 `generation/reference.ReferenceGroupKey(ReferenceInput)` 保持同一映射（`reference/internal/reference.go`）。
- ✅ `DeriveImageOperation(imageCount)` 直接委托 `generation/imageop.DeriveImageOperation`（`:32-35`），旧壳不自持实现；绿地的图片操作推导已在 `generation`。
- ✅ `DeriveVideoOperation(references)`（`:37-64`）：
  - 任一 `kind=video` → `reference_to_video`（立即返回）；
  - `kind=image` 且 `role` 去空白小写后 **不是** `first_frame`/`last_frame` → `reference_to_video`；
  - 仅首/尾帧图（可含音频）→ `image_to_video`；
  - 无图、仅有音频 → `audio_to_video`；
  - 都没有 → `text_to_video`。
  - 该函数**只返回字符串、不校验模型 allowed 列表**；`role` 未归一化（`first-frame` 会被当成普通 reference → `reference_to_video`），依赖调用前先 `NormalizeReferenceRole`。→ **GEN-01**：新仓 `generation/operation.DeriveVideoOperation(refs, allowed)` 保留上述角色语义，另加 `allowed` 白名单校验，不在白名单返回 `ErrOperationUnsupported`（`capability/generation/operation/internal/operation.go`）。
- ✅ `DeriveOperation(capability, explicit, references)`（`:66-90`）：显式 `operation` 非空时**原样优先**（不校验合法性）；否则 `text→"text"`、`image→按图片参考数推导`、`video→DeriveVideoOperation`、`audio→"text_to_audio"`、非法能力→`""`。注意显式 operation 绕过角色规则。
- ✅ 视频参考规则的唯一说明性注释：`image_to_video` 仅首尾帧，`reference_to_video` 为有参考视频或非首尾帧参考图（`:37-39`）；旧 `DeriveVideoOperation` 的调用点把结果写入 `input.metadata.videoEditOperation`（`generation_runtime_rules.go:52-57`）。
- ❓ 旧 `DeriveOperation` 不校验显式 operation；若前端传任意字符串会直接落任务。绿地的操作校验在 `generation` / `task` intake 侧收口（见 L1 §8）。

## 3. 连接（谁用它 / 它用什么）

- 上游（快照实测）：
  - `canvas/agentadapter/mediaflow/media_reference_rules.go:52`、`canvas/agentadapter/runops/video.go:61`、`cmd/server/bootstrap/cloud_agent_run_control.go:315` → `DeriveOperation`；
  - `workbench/tasks.go:220,236,240,244` → `ReferenceGroupKey`/`TaskType`/`DeriveVideoOperation`；
  - `shortplay/service_image.go:229,256` → `DeriveImageOperation`（shortplay 已退役，不迁）；
  - `handler/creation_platform.go` 不直接调，但 `/platform/v1` 提交经 `generation_runtime_rules.go:59` 用 `TaskType`、`:56` 用 `DeriveOperation`。
- 下游：仅 `generation/imageop`（`operation.go:6`）。
- 跨域边：`creationplatform → generation`（操作推导/图片操作），`canvas/workbench/drama → creationplatform`（共享规则）。拆壳后应变为 `canvas/workbench → generation/api` 与 `→ task/api`，不再经过 CP。

## 4. 反思（旧实现的反面教材或可复用内核）

- 旧壳是“共享纯规则寄存处”：本应属于 `generation`（操作/参考）与 `task`（类型命名）的规则因历史原因挂在将被删除的包里，任何消费方要 amend 只能引 CP（CPDT-01 双真相、CPDT-04 能力集合第二份）。拆除必须先补 `generation` 的签名再迁调用方，否则会出现 canvas/workbench/bootstrap 三份分叉。
- 可复用内核：角色语义（首/尾帧 vs 普通参考图）、优先级（video > 非帧图 > 帧 > 音频 > 无）、显式 operation 优先。
- 不可照抄：返回裸字符串无 allowed 校验；role 比较假设已归一化（`first_frame` vs `first-frame` 两种写法在 `references.go` 归一，但直接调用方可能不归一）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/operation`（`DeriveVideoOperation(refs, allowed)`，纯规则，无端口）；`capability/generation/reference`（`ReferenceGroupKey`/`NormalizeReferenceRole`/`ParseTaskReferences`）；`capability/task` 的 `TypeForCapability`（TSK-03）。
- 保留：上述推导顺序与角色判定；`TaskType` 命名 `canvas_<capability>`（TSK-03 唯一来源）。
- 改变：`DeriveVideoOperation` 增加 `allowed` 白名单与错误返回（GEN-01，圣经 `04-slice2-w1bc-spec.md §1.4`）；`role` 统一先 `NormalizeReferenceRole`；不再有 `DeriveOperation` 这种“显式值无校验直通”的入口。
- 最小测试：`first_frame+last_frame`（含 `first-frame` 写法）→ `image_to_video`；`reference` 图 → `reference_to_video`；video 参考 → `reference_to_video`；仅音频 → `audio_to_video`；空 → `text_to_video`；allowed 不含推导值 → 报错。

## 6. 证据

- `backend/internal/creationplatform/operation.go:9-30` — `TaskType` 与 `ReferenceGroupKey`。
- `backend/internal/creationplatform/operation.go:32-64` — 图片委托与视频角色推导。
- `backend/internal/creationplatform/operation.go:66-90` — `DeriveOperation` 优先级。
- `backend/internal/creationplatform/generation_runtime_rules.go:52-60` — 视频 `videoEditOperation` 写入与 `TaskType` 使用。
- `backend/internal/workbench/tasks.go:220-244`、`backend/internal/canvas/agentadapter/runops/video.go:51-61` — 外部消费点。
- 新仓对照：`capability/generation/operation/internal/operation.go`（allowed 校验）、`capability/generation/reference/internal/reference.go`（GEN-02/03）。
