# `capability_view.go`

> 域：generation · 角色：能力规格/默认值/协议的只读查询视图 · 迁移判断：收敛合并 · 代码量：约 214 行（非空）

## 1. 角色（承担什么）

把能力规格（`CapabilitySpec`）、管理员默认值、协议（`CapabilityView.Protocol`）收敛成同一组只读语义查询：`Accepts/AcceptsWithOptions`、`Presets/RatioOf/SizeOf`、`SupportsOperation/SupportsInput`、`DefaultOptions`；并定义“仅填补客户端未表达参数”的 `ApplyChannelCapabilityDefaults`。目标是让比例/像素/auto/presets 判断不散落在路由、准入、报价、适配器（`:1-4`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造：`NewCapabilityView(spec, defaults, protocol)` 深拷贝 defaults（`maps.Clone`）；`FromModelConfig` 先投影 spec 再应用默认值（`capability_view.go:21-44`）。
- ✅ `AcceptsWithOptions`：先归一名字（canonical）；未请求值（`InactiveCapabilityOptionValue`）恒接受；图片 `size` 走显式预设匹配；图片参数化时用参数 `Accepts(ImageParameterValue)`；否则必须有已声明的 `Options[canonical]` 才匹配——**未声明即拒绝**（`:65-86`）。
- ✅ `DefaultOptions`：图片参数化时叠加 `ImageParameterDefaults` 与 `Defaults`（`:46-58`）。
- ✅ `Presets(tier)`：指定 tier（非空/auto/any）时优先该 tier，空则回退全部（`:88-110`）。
- ✅ `RatioOf(size, tier)`：`:` 直接约分；像素按预设显式查表；不做数值猜测（`:112-132`）。
- ✅ `SizeOf`：按 preset 查表；`wantPixels`（`Size.Parameter=="size"` 或 openai-image 的 aspect_ratio，或显式参数）返回像素，否则返回比例（`:134-162`）。
- ✅ `SupportsOperation`：operation 空或 spec.Operations 空→true；否则归一后必须在列表（`:164-171`）。`SupportsInput(kind,count)`：未声明该 kind 的约束时仅 count==0 通过；否则区间判定；count<0 拒绝（`:173-183`）。
- ✅ `ApplyChannelCapabilityDefaults`：仅当 key 不存在/nil/空串时补默认（写入字符串形式）；图片：参数化线路只补启用且有默认且属于目录的参数；非参数化补 size/imageResolution/quality/transparentBackground/count=1；视频补 videoSeconds（若启用了时长）/size/vquality/videoGenerateAudio/videoWatermark（`:185-229`）。
- ❓ `SupportsOperation` 在未声明 operations 时返回 true（fail-open）；绿地“未知模型/缺 profile 拒绝”应由 profile 层保证非空，此处对空 operations 需明确是“不限”还是“未配置”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`logicalmodel`（路由/报价能力匹配）、`task`（默认值回填）、`canvas` 合同（能力选项）、`drama` 图片模型、`channeladmin` 能力投影。
- 下游：`capability_spec`、`capability_match`、`ImageParameterDefaults`、`ImageParameterValue`、`model`。
- 跨域边：`logicalmodel/routing` 与 `task` 预检都应基于同一 view；绿地 `capability/generation/api` 提供 `CapabilitySpec`，`submission` 提供 `Accepts`/`SupportsInput` 纯函数，消费方不复制判断。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：只读查询语义 + “未声明选项即拒绝” + 显式预设不做数值猜测 + 默认值只填空；这些正是“能力匹配统一口径”的核心。
- 反例：**视图把默认值写入字符串**（`fmt.Sprint`），把强类型默认变成字符串，真假值/数值由下游再转；绿地保持类型。
- 反例：`SupportsOperation` 空操作放行、`SupportsInput` 缺约束仅允许 0——两者策略不一致（一个 fail-open、一个 fail-closed），消费方容易误读。
- 反例：视图与 `capability_match`/`capability_image_size` 三处都有“预设匹配/像素换算”，存在重复实现。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（`Accepts/SupportsInput/ResolveSize` 纯函数）+ `capability/generation/api`（`CapabilitySpec`）；`logicalmodel/routing` 直接调 `api` 或通过 `generation` 门面。
- 保留：显式预设、`SizeOf` 的像素/比例输出、未声明选项拒绝、默认值只填空。
- 改变：强类型默认值；统一空 operations 语义（建议缺 profile 拒绝，profile 明确 `unrestricted` 才放行）；合并重复匹配。
- 最小测试：`Accepts(auto)` 为真；未声明选项拒绝；`SizeOf("16:9","2k",true)` 返回像素；`SupportsInput` 未声明 kind 且 count>0 拒；默认值不覆盖显式空串以外的值。

## 6. 证据

- `backend/internal/generation/capability_view.go:15-86` — 构造与接受判定。
- `backend/internal/generation/capability_view.go:88-183` — 预设/比例/尺寸/操作/输入。
- `backend/internal/generation/capability_view.go:185-229` — 默认值回填。
- 相关测试：`backend/internal/generation/capability_view_test.go`。
