# `media_operation.go`

> 域：generation · 角色：按素材种类选视频操作（角色不感知）+ 目录默认值回填 · 迁移判断：改判修订 · 代码量：约 127 行（非空）

## 1. 角色（承担什么）

两件与 Agent 运行时无关的规则：① `SelectVideoOperation` 按附着的参考素材种类（图/视频/音频数量）和模型声明的 `operations/defaultOperation` 选出唯一操作；② `MediaDefaults` 从模型目录默认值回填未填的 size/quality/duration/audio（`media_operation.go:1-5`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `SelectVideoOperation(operations, defaultOperation, images, videos, audios)` 候选顺序：有视频→`[reference_to_video]`；有图→`[reference_to_video, image_to_video]`；有音频→`[audio_to_video, reference_to_video]`；都无→`[text_to_video]`（`:20-32`）。
- ✅ 选择：`operations` 为空→取候选第一个（模型不限操作）；否则若 `defaultOperation` 同时属于候选与支持列表→用默认；否则按候选顺序取第一个被支持；都不支持→`""`（表示没有匹配的声明操作）（`:33-45`）。
- ✅ 这里的“有图优先 reference_to_video 再 image_to_video”**完全不看角色**；首帧/尾帧参考图会被当作普通参考图，与 CP `DeriveVideoOperation`（首尾帧→image_to_video）口径分叉——PR13 `creationplatform-decommission` §3.2 GEN-01 要求改判为 `ReferenceInput{Kind,Role,ID}` + `DeriveVideoOperation(refs, allowed) (string,error)`，`SelectVideoOperation` 仅保留为内部实现（`:20-45`）。
- ✅ `ApplyMediaCatalogDefaults`：只补空值：`Size` 空→`size`；`Quality` 空→ image 用 `quality`、video 用 `vquality`；仅 video 继续补 `DurationSeconds`（0 时按 `catalogSeconds` 解析）与 `VideoGenerateAudio`（bool 时）；非 video 提前返回（`:58-88`）。
- ✅ `catalogSeconds` 接受 int/int32/int64/整数值 float64/json.Number/数字字符串；非整数浮点或非法字符串→`BadAuthRequest("模型目录返回的默认视频时长无效")`（不静默回退）（`:104-133`）。
- ❓ `SelectVideoOperation` 在 `operations` 为空时返回 `candidates[0]`（包括 `reference_to_video`），等于“模型没声明就按参考推断”；绿地 `DeriveVideoOperation` 对“不允许/空 profile”要返回错误（greenfield `operation` 测试 `TestDeriveVideoOperation_DisallowedAndEmptyProfileFailClosed`）。
- ❓ `ApplyMediaCatalogDefaults` 对 `durationSeconds==0` 才补；显式 0 与未填不可区分（`MediaDefaults` 无指针）；绿地用可选类型/显式缺省。

## 3. 连接（谁用它 / 它用什么）

- 上游：`canvas/agentadapter/runops/video.go:44,64`、`canvas/agentadapter/mediaflow/media_support.go:209`、`canvas/agentadapter/mediaflow/media_defaults.go:62`、`workbench/tasks.go`（旧 CP 逻辑）、`bootstrap/legacy_cloud_agent_director_compat_test.go:45`。
- 下游：`kernel`、`encoding/json`、`strconv`。
- 跨域边：canvas 的视频操作推导与 workbench 的操作推导 → generation 旧函数；绿地统一为 `capability/generation/operation.DeriveVideoOperation`（GEN-01），canvas/workbench 经 `api` 调用，不再各写一份。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：候选优先级与“default 必须在候选内且在支持内”的逻辑；目录默认值“只补空、非法时长报错”。
- 反例：**角色盲操作推导**是三处分叉的根源（canvas runops、mediaflow、workbench、CP 各一份）；GEN-01 已锁定改判，绿地不得保留 `(images,videos,audios int)` 签名作为公开 API。
- 反例：`operations` 为空时静默返回候选第一个，是 fail-open；绿地空/未知 profile 必须报错。
- 反例：`ApplyMediaCatalogDefaults` 与 `capability_view.ApplyChannelCapabilityDefaults` 是两套默认值回填（目录默认 vs 管理员默认），字段名/类型规则不同，易重复/冲突。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/operation`（`DeriveVideoOperation` 角色感知 + 现有 `DeriveImageOperation`）；`capability/generation/submission`（目录默认值若保留）。
- 保留：候选优先级（已并入 GEN-01 规则）、default 优先、只补空、非法时长报错。
- 改变：签名改为 `DeriveVideoOperation([]ReferenceInput, allowed)`；首帧/尾帧→image_to_video、普通参考图/视频→reference_to_video、仅音频→audio_to_video、无参考→text_to_video、都不允许/空 profile→error；删三处调用方手写逻辑。
- 最小测试（greenfield 已具）：首帧+尾帧→image_to_video；首帧+普通图→reference_to_video；视频+音频→reference_to_video；仅音频→audio_to_video；空 profile 报错；不在 allowed 报错。

## 6. 证据

- `backend/internal/generation/media_operation.go:20-45` — 旧操作选择（角色盲）。
- `backend/internal/generation/media_operation.go:47-133` — 目录默认值。
- 调用点：`backend/internal/canvas/agentadapter/runops/video.go:44,64`、`backend/internal/canvas/agentadapter/mediaflow/media_support.go:209`。
- 圣经：PR13 `docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md` §3.2 GEN-01。
