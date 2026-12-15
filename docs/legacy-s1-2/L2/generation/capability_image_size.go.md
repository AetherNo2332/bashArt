# `capability_image_size.go`

> 域：generation · 角色：图片尺寸档位/预设解析与 2.5% 像素漂移校验 · 迁移判断：保留并重写 · 代码量：约 221 行（非空）

## 1. 角色（承担什么）

图片尺寸语义的解析器：档位（1k/1.5k/2k/4k，且兼容 low/medium/high）归一、预设选择、比例→像素换算、像素出网判定、缺失预设补全（OpenAI 默认换算表），以及“当前分辨率不支持所选宽高比”的拒绝。

## 2. 业务逻辑（可验证的事实）

- ✅ 档位归一：`ImageResolutionTier`：`1k/low→1k`、`1.5k→1.5k`、`2k/medium→2k`、`4k/high→4k`；`DeclaredImageResolutionTier` 只认 `1k/1.5k/2k/4k`（`capability_image_size.go:23-45`）。
- ✅ `ImagePresetSelectionTier`：参数化线路用分辨率值或唯一档；非参数化线路先认声明档位；若 `Resolution.Supported` 或 `Quality.Supported && ResolutionUsesQuality`，把 quality 值（low/medium/high）映射为档；再兼容 quality 值里含档位词的情况（`:47-71`）。
- ✅ 像素出网 `ImageSizePixelOutbound`：参数化时看启用的 `size` 参数 `Encoding=="pixels"`；否则 `Size.Parameter=="size"`，或 `aspect_ratio` 且协议为 `openai-image`（`:101-117`）。
- ✅ `ResolveImageTaskSize`：size 为空/`auto` 原样；按预设（tier 匹配，无则默认档）命中后：像素出网→`preset.Size`、`aspect_ratio`→`preset.Ratio`、其他原样（`:80-99`）。
- ✅ `ImageSizePresetMissingExact`：像素出网 + 无 presets + 客户端会提交比例（parameter=aspect_ratio/AllowCustom/默认或值含 `:`）→ 缺失；参数化线路必算缺失，非参数化还需声明了 quality 档位（`:118-146`）。
- ✅ `FillMissingImageSizePresets`：按声明档位 × 声明比例用 `OpenAIImageDefaultPixelSize` 补全；`Parameter=="size"` 时把预设像素补进支持值（`:189-220`）。
- ✅ `ValidateImagePresetSelection`：仅当 `Parameter=="aspect_ratio"`、非 AllowCustom、有 presets、ratio≠auto 时检查 `(tier, ratio)` 是否在预设表中，否则报 `当前分辨率不支持所选图片宽高比`；tier 推不出时放行（`:222-236`）。
- ✅ 像素漂移 2.5% 的定义在 `capability_validate_image.go:155-162`（`|W*h − H*w| > h*w*2.5%` 即拒），与 PR13 的“分辨率与像素漂移容差 ≤2.5%”一致。
- ❓ `ImageSizeDeclaredTiers` 只看 Quality 档位（不看 Resolution.Values），这是给非参数化旧线路补预设用；参数化线路由 `SingleImageSizeTier` 另行处理，编码前核对两条路径。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_normalize.go:91,101`、`task_capability_image.go:164,196,241-257,273-297`、`capability_image_admission.go:120-123`、`capability_view.go:136-162`。
- 下游：`capability_match.DeclaredImageSizePreset`、`OpenAIImageDefaultPixelSize`、`kernel`、`model`。
- 跨域边：`channeladmin` 能力预设 → generation 尺寸解析 → `logicalmodel` 路由/报价 `size` 选项 → `provider` 请求的 `size/aspect_ratio`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：显式 `(tier, ratio) → (size, width, height)` 映射而非“按宽高比猜尺寸”；2.5% 漂移校验；缺失预设时“补不齐就拒绝”。这些是旧仓解决“档位虚标”的精度内核。
- 反例：档位语义同时从 Quality 与 Resolution 推断（`ResolutionUsesQuality`、quality 值里含 `1k` 等），多套历史兼容让判定难懂；绿地应在 profile 里只声明 `resolution` 或 `quality` 一个轴。
- 反例：`ValidateImagePresetSelection` 在 tier 推不出时放行，依赖前面 normalize 已拦住；单独调用会 fail-open，绿地纯函数须自包含。
- 反例：`FillMissingImageSizePresets` 在运行时补全（修改 profile 内存对象）；应为保存期一次性补全或直接拒绝缺表。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（尺寸/预设/容差纯函数；与 `submission.Freeze` 的 `ResolutionToleranceBPS=250` 对齐）。
- 保留：档位归一、预设显式匹配、像素出网、缺失拒绝、2.5% 容差。
- 改变：单一档位轴；参数化/旧字段统一成一份 profile；不在运行时改配置；tier 推不出时不确定即拒（或不触发该分支）。
- 最小测试：4:3→`1360x1024` 命中 2.5% 内；越界像素被拒；不同档位的像素不能借低档通过（已有旧测 `task_capability_resolved_size_test.go:59-135` 可迁移）；缺失预设拒绝。

## 6. 证据

- `backend/internal/generation/capability_image_size.go:23-117` — 档位、选择、像素出网。
- `backend/internal/generation/capability_image_size.go:118-236` — 缺失补全、预设选择。
- `backend/internal/generation/capability_validate_image.go:155-162` — 2.5% 漂移公式。
- 相关测试：`backend/internal/generation/task_capability_resolved_size_test.go:9-135`。
