# `references.go`

> 域：creationplatform · 角色：参考资源校验/物化/角色归一/任务输入投影/画布绑定角色回填（GEN-02 来源） · 迁移判断：收敛合并 · 代码量：约 271 行

## 1. 角色（承担什么）

旧壳里最长的一组“参考素材”规则：资源归属与就绪校验（`ReferenceService`）、把合同引用物化成任务输入分组（`MaterializeReferences`）、对已有任务输入做归属/类型复验并删除临时 URL（`HydrateTaskMediaReferences`）、角色归一（`NormalizeReferenceRole`）、把任务输入投影回引用（`ReferencesFromTaskInput`）、以及故事板绑定角色写回（`ApplyResolvedBindingRoles`/`ApplyStoryboardBindingMetadata`）。按 decommission §4/§7.3，约 130 行归 `generation`（GEN-02），约 120 行归 `canvas`（故事板绑定）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ErrReferenceNotFound`：参考资源不存在/不属调用者的归一错误（`:12-13`）；`ReferenceStore.ResourceForUser(userID, resourceID)` 必须按用户过滤（`:15-18`）。
- ✅ `LoadOwnedReadyResource(userID, resourceID, expectedKind)`（`:30-50`）：resourceID 去空白后为空 → `reference_unavailable`；查询未找到 → **`reference_unavailable`“参考素材不存在或不属于当前账号”**（不区分不存在/越权）；状态 `!= ready` → `reference_unavailable`；`expectedKind != ""` 且 `resource.Kind != expectedKind` → 同一个 `reference_unavailable`。→ 归属/就绪/类型都在此收口；错误不泄露“存在但不属于你”。
- ✅ `MaterializeReferences(userID, capability, references, input, metadata)`（`:52-97`）：
  - 每个引用先 `LoadOwnedReadyResource(userID, ref.ResourceID, ref.Kind)`；失败即返回（整个提交失败，不部分物化）。
  - 物化成 `media` map：`id`、`resourceId`、`type`、`mimeType`、`storageKey = "resource:"+id`、`bytes`、`width`、`height`、`durationMs`（`:61-71`）。
  - `ref.Role` 去空白非空时写入 `media["role"]`（**未归一化**，原样）；`role == "mask"` → 写入 `input["mask"]=media` 并 `continue`（不进 referenceImages，`:76-79`）。
  - 视频能力且 `metadata != nil`：`first_frame` → `metadata["videoStartFrameNodeId"] = resource.ID`；`last_frame` → `metadata["videoEndFrameNodeId"] = resource.ID`（`:80-86`）。**注意这里用资源 ID，而 `ApplyStoryboardBindingMetadata` 用节点 ID（见下）**。
  - 其余按 `ReferenceGroupKey(ref.Kind)` 追加到 `groups`；未知 kind → `invalid_request`“参考素材类型无效”；循环结束后 `input[key] = list`（按组覆盖写入，`:87-95`）。
  - 角色 `reference` 只落在 `media["role"]`，不影响分组；`role==""` 的图就是普通参考图。
- ✅ `HydrateTaskMediaReferences(userID, input)`（`:99-148`）：依次检查 `referenceImages/video/audio`（`[]any`）与 `mask`（按 image）；每项必须是 map，否则 `invalid_request`；`storageKey` 必须以 `resource:` 开头，否则 `invalid_request`“请先将参考素材保存到当前账号资源库”；资源必须存在且 `ready`；`expectedKind` 必须匹配槽位（如 referenceVideos 里的资源必须是 video）；**删除 `url`/`dataUrl`**（防止临时签名/内嵌媒体进库），并用库中的 `bytes`/`durationMs` 覆盖（`:129-147`）。
- ✅ `NormalizeReferenceRole(role)`（`:150-160`）：`first-frame`/`first_frame` → `first_frame`；`last-frame`/`last_frame` → `last_frame`；其余返回原值（trim 后）。未知角色保留（与绿地 `generation/reference` 一致）。
- ✅ `ReferenceResourceFromEntry(entry, kind)`（`:162-174`）：ID 取 `resourceId` → `id` → `TrimPrefix(storageKey,"resource:")` 第一个非空；Role 经 `NormalizeReferenceRole`。⚠️ `TrimPrefix` 对非 `resource:` 前缀是**原样返回**，若前两项为空、storageKey 是 URL 或其它字符串，也会被当作 `ResourceID`；`ReferencesFromTaskInput` 不保证输入已 hydrate。
- ✅ `ReferencesFromTaskInput(refs)`（`:176-204`）：按 `referenceImages/video/audio` 读取（兼容 `[]any` 与 `[]map[string]any`）；`mask`（map）追加为 `kind=image`，role 空则补 `mask`；不校验资源归属/就绪，不校验 kind 白名单（只按固定三组读）；不实现去重。
- ✅ `ApplyResolvedBindingRoles(refs, bindings)`（`:206-237`）：只处理带非空 `NodeID` 且归一后非空 role 的绑定，建立 `nodeID→role`；只遍历 `referenceImages/video/audio`（**不处理 mask**）；仅给 `role` 为空的条目按 `entry["id"]` 回填；已有 role 不覆盖。
- ✅ `ApplyStoryboardBindingMetadata(metadata, refs, bindings)`（`:239-250`）：`b.Role == "first-frame"` → `metadata["videoStartFrameNodeId"]=b.NodeID`；`b.Role == "last-frame"` → `metadata["videoEndFrameNodeId"]=b.NodeID`；然后 `ApplyResolvedBindingRoles`。
  - ⚠️ 三个不一致：① 这里比较的是**原始** `b.Role` 字符串（`first-frame`/`last-frame`），而 `NormalizeReferenceRole` 产出的是 `first_frame`/`last_frame`；若绑定已归一，metadata 不会写。② metadata 值是**节点 ID**，`MaterializeReferences` 写的是**资源 ID**，同名键两种语义。③ 不处理 `mask`。→ 绿地在 canvas 侧收敛为已归一角色 + 统一 ID 语义，或删除该回填（Canvas 2.0 用 outputs/引用显式结构）。
- 传输层做对的部分：对“参考资源永不信任客户端 URL/内嵌 data”，先归属/就绪复验，再删 `url`/`dataUrl`（`:100-148`）；错误对越权统一 `reference_unavailable`。

## 3. 连接（谁用它 / 它用什么）

- 上游（快照实测）：
  - `generation_runtime_rules.go:49`（`MaterializeReferences`）、`:150`（`HydrateTaskMediaReferences`）、`:163`（`LoadOwnedReadyResource`）；
  - `application.go:164-170`、`application_legacy_1.go:245`、`application_legacy_2.go:62,110,162,229,315`（CreationRun 提交链的 hydrate / 参考校验）；
  - `canvas/application/document_raw.go:31`（`cp.ApplyStoryboardBindingMetadata`）、`canvas/agentadapter/mediaflow/*` → 经 `canvasapp.ApplyStoryboardBindingMetadataRaw`（`canvas/application/document_raw.go:20-32`）；
  - `canvas/agentadapter/mediaflow/media_reference_rules.go:52` 用 `cp.ReferencesFromTaskInput`；`runops/video.go:51-61` 构造 `cp.ReferenceResource`。
- 下游：`generation/imageop` 无关；`references.go` import `canvas/contract`（`ReferenceBinding`）与 `model`（`Resource`）——**根包 CP 反向依赖 canvas 合同与 model**（`:8-9`、`:207,240`）。
- 跨域边：`creationplatform → canvas`（`contract.ReferenceBinding`）；`canvas → creationplatform`（绑定回填 + 引用解析）；`→ assets`（`model.Resource` 归属/就绪）。绿地：`generation/reference`（解析/归一/分组，纯规则）+ `task` intake/`generation/submission`（归属/就绪校验）+ `canvas`（故事板绑定）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：归属/就绪/类型校验 + 越权不区分 + 删除 `url`/`dataUrl`；`resource:` 稳定 ID 作为引用身份；mask 单槽；首尾帧角色语义；`first-frame`/`first_frame` 归一；引用角色由服务端绑定回填、已有角色不覆盖。
- 问题：文件横跨三域（generation 规则 + assets 校验 + canvas 绑定），还让 CP 根 import `canvas/contract` 与 `model`（正是“壳”膨胀的原因）；decommission 因此把它拆给 generation 与 canvas 两家。
- 问题：角色写法不一致（`first-frame` vs `first_frame`）和首尾帧 metadata 值语义不一致（NodeID vs ResourceID），是“同名不同义”的隐患，靠调用方位置区别。
- 问题：`ReferenceResourceFromEntry` 的 `TrimPrefix` 兜底允许任意 storageKey 变 ResourceID；`ReferencesFromTaskInput` 不做任何归属/kind 校验，却被 `runops`/`mediaflow` 直接用于操作推导。若后续把这些规则当提交校验用会 fail-open——绿地只把“解析”当纯投影，校验必须在提交口另做。

## 5. 绿地重写落点（What if rewriting）

- 落点（按圣经 `04-slice2-w1bc-spec.md §1.4` + decommission §3.2/§7.3）：
  - `capability/generation/reference`：`ParseTaskReferences`、`NormalizeReferenceRole`、`ReferenceGroupKey`（GEN-02/GEN-03，已落）；`ReferenceInput{Kind,Role,ID}` 取代 `ReferenceResource`。
  - 归属/就绪/`mask`/`storageKey` 校验：`task/intake` 或 `generation/submission` 的预检（与 `assets` 端口）；`MaterializeReferences` 的输入分组形状保留，但改为纯函数 + 校验端口。
  - 故事板绑定（`ApplyStoryboardBindingMetadata` / `ApplyResolvedBindingRoles`）：`canvas` 域；角色先归一、首尾帧 ID 语义统一；Canvas 2.0 的引用/输出结构（`outputs` 指针）可能使其直接退役（❓）。
- 保留：越权统一 `reference_unavailable`；URL/data 剥离；`resource:` 前缀约束；mask 特例；首尾帧角色→`image_to_video` 语义（GEN-01）。
- 改变：不再 import `canvas/contract`/`model`；资源校验经 `assets.api`/窄端口；解析与校验分离。
- 最小测试：非 owner/未就绪/类型不符统一 `ErrReferenceUnavailable`；hydrate 后 `url/dataUrl` 不存在、`bytes/durationMs` 来自库；`first-frame` 与 `first_frame` 等价；`mask` 不进 `referenceImages`；`ReferencesFromTaskInput` 对 mask/三组的投影与 GEN-02 一致。

## 6. 证据

- `backend/internal/creationplatform/references.go:12-50` — 端口与归属/就绪校验。
- `backend/internal/creationplatform/references.go:52-97` — 物化与角色/首尾帧/metadata。
- `backend/internal/creationplatform/references.go:99-148` — hydrate 与 URL 剥离。
- `backend/internal/creationplatform/references.go:150-204` — 角色归一、引用投影、mask。
- `backend/internal/creationplatform/references.go:206-250` — 故事板绑定角色/首尾帧 metadata。
- `backend/internal/creationplatform/references.go:8-9` — import `canvas/contract`、`model`（跨域反向依赖）。
- `backend/internal/canvas/application/document_raw.go:20-32` — 画布侧消费 `cp.ApplyStoryboardBindingMetadata`。
- 圣经：`PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §3.2 GEN-02、§4（引用/操作 336 行拆分）。
