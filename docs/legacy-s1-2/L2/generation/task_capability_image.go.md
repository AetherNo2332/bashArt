# `task_capability_image.go`

> 域：generation · 角色：图片任务的能力准入（提示词/引用/尺寸/质量/数量）与解析回写 · 迁移判断：保留并重写 · 代码量：约 256 行（非空）

## 1. 角色（承担什么）

对一份图片任务输入做能力准入：参数袋/提示词/参考图/蒙版/size/quality/count 逐项校验，并把换算后的 size/参数写回输入 JSON；同时提供缺失像素预设、单档位、GPT-image-2 自定义尺寸等规则。

## 2. 业务逻辑（可验证的事实）

- ✅ `ValidateImageCapabilityWithPresets`：在基础校验后再验默认档位与默认比例的组合（`task_capability_image.go:12-36`）。
- ✅ `ValidateImageTask(profile, input)`：**profile==nil 时直接返回 nil**（`:46-50`，fail-open，PR13 要求改判）；参数化时先 `ResolveImageParameterValues`；提示词→引用→尺寸→质量→数量（`count > MaxOutputs` 拒，`:78-86`）。
- ✅ 提示词：`grok-imagine-image-quality` 完整提示词（system+prompt）UTF-8 字节 ≤8000（`:90-109`）。
- ✅ 引用：图片数 ≤ `MaxImages`；每张字节 ≤ `MaxImageBytes`（>0 时）；`Mask!=nil` 且 `!MaskSupported` 拒“不支持蒙版编辑”（`:111-136`）。
- ✅ 尺寸：`imageResolution` 显式值（非空/auto/any）必须在支持列表；按 `quality`（或独立分辨率）取 tier 把比例换算成预设像素，换算后仍走同一套校验；非 AllowCustom 且非空 size 不在 Values 且无法换算成比例→拒；GPT-image-2 自定义 size 走 `ValidateGPTImage2CustomSize`（`:138-186`）。
- ✅ 质量：显式 quality 必须在支持值；`ValidateImagePresetSelection(profile, tier, resolvedRatio or size or default)` 校验 `(tier, ratio)` 组合（`:188-212`）。
- ✅ `validateImageTaskWithResolvedSize`：参数化→`ApplyImageParameterValues` 并回写参数/旧字段→`ValidateImageTask`；非参数化→按 `ImageSizeResolutionAfterValidation` 决定先校验后换算还是先换算后校验；换算结果 `Size` 回写 `config.size`（`:214-259,405-431`）。
- ✅ `ValidateGPTImage2CustomSize`：`auto`/空通过；否则 `WxH` 正数、W/H 均为 **16 的倍数**、长边 ≤3840、长短边比 ≤3:1、总像素 `[655360, 8294400]`（`:433-489`）。
- ✅ `ImageSizePresetReadyError`：缺失预设时给“请为每个档位配置像素预设”的可操作报错（`:299-309`）。`ValidateImageSizePresetRequirement`：参数化线路若按像素出网且关分辨率，需唯一默认档/预设；每个声明比例必须有对应预设；每个分辨率档至少一个预设；否则拒绝（`:311-391`）。
- ✅ `ValidateImageCapabilityWithPresets`/`ValidateImagePresetSelection` 用 `QualityForImageValidation`：auto/any 回落默认档（`:261-271`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_capability.go:265-309`、`capability_normalize.go`、`channeladmin`/`providercatalog` 的 `ValidateImageSizePresetRequirement` 调用。
- 下游：`capability_image_*`、`capability_rules`、`capability_match`、`kernel`、`model`。
- 跨域边：图片任务预检（task/logicalmodel）→ generation 准入 → 归一输入；绿地 `capability/generation/submission` 纯校验 + `submission.Freeze`（冻结快照）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：完整图片准入维度（提示词字节、引用数/字节、蒙版、分辨率、预设换算后二次校验、质量组合、count、GPT-2 自定义像素边界）——这是必须保留的业务精度。
- 反例：`ValidateImageTask(nil)` 放行；`ApplyModelSpecificImageCapability` 是空实现（`:38-42`，历史占位），说明“按模型特例”的钩子已废弃但仍保留。
- 反例：`validateImageTaskWithResolvedSize` 通过修改 `input map` 与 `*Input` 双载体写回（`:227-235,405-430`），调用方容易漏同步；绿地用不可变请求 + 返回冻结快照。
- 反例：`ValidateImageTask` 与 `ValidateImageTaskWithResolvedSize` 两阶段校验，先后顺序依赖 `ImageSizeResolutionAfterValidation`，复杂度高；绿地统一“解析→校验→冻结”一步。
- 反例：`ImageSizePresetReadyError` 只查 missing，不检查“预设补齐是否改变用户选择”，已在 `validateImageTaskSize` 里靠 resolvedRatio 兜底。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（`ValidateImageRequest`/`Freeze`；解析后校验一次，产出不可变快照）+ `capability/generation/api`。`ValidateGPTImage2CustomSize` 等纯规则放 `submission/internal`。
- 保留：全部阈值（8000 字节、16 倍数、3840、3:1、655360–8294400、2.5% 漂移、count 上限等）。
- 改变：nil profile 拒绝；不再双载体修改；去掉空实现钩子；错误带 field/issue。
- 最小测试：nil profile 返回 `ErrCapabilityUnsupported`；grok prompt 8000/8001 字节；GPT2 尺寸 16 倍数/3:1/像素窗口；蒙版不支持拒；count 超上限拒；换算后的像素在错误档位被拒（迁移旧测 `task_capability_resolved_size_test.go`）。

## 6. 证据

- `backend/internal/generation/task_capability_image.go:12-136` — 入口、提示词、引用。
- `backend/internal/generation/task_capability_image.go:138-259` — 尺寸/质量/解析回写。
- `backend/internal/generation/task_capability_image.go:299-391` — 预设就绪与要求。
- `backend/internal/generation/task_capability_image.go:433-489` — GPT-image-2 自定义尺寸。
