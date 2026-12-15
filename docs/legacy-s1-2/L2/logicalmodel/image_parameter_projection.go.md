# `image_parameter_projection.go`

> 域：logicalmodel · 角色：图片参数跨线路合并投影 · 迁移判断：保留并重写 · 代码量：约 136 行

## 1. 角色（承担什么）
把多条线路各自声明的图片参数合同合并为前台模型可公开的“有效图片参数”合同：同名同类型参数合并取值/区间；类型冲突的参数被丢弃；未被产品能力选中的已知参数被禁用；清除供应商绑定/编码细节；重算 `Options` 与 `ImageSize`。是 `ProjectImageSpec` 的默认实现。

## 2. 业务逻辑（可验证的事实）
- ✅ 入口（`image_parameter_projection.go:9-65`）：仅 `spec.Capability=="image"`；若没有任何线路声明 `ImageParameters`（`hasContract=false`）则原样返回。收集各线路启用参数（`p.IsEnabled()`），按首次出现顺序输出。
- ✅ 合并（`image_parameter_projection.go:67-112`）：
  -同名首次出现为源；再次出现若 `Type` 不同 → 标记冲突并跳过该参数（仅 `log.Printf`，不报错）；
  - 同类型：`Pricing = 前值 && 后值`（所有线路都计税才计价）；两边都有 `Values` 时求并集（按 `ImageParameterValuesEqual` 去重）；否则若两边都有 Min/Max，则先扩大为 `[min, max]` 的并集，只有 `OptionConstraintCovered(candidate, name, routes)` 证明所有线路共同覆盖时才采用扩大后的区间（`image_parameter_projection.go:92-112`）；
  - 参数 `Default` 不在 `Accepts` 范围时清空，若有 `Values` 取第一个值；
  - **清空 `Binding/Models/Encoding`**（不泄漏供应商参数编码），这是对外投影的关键脱敏。
- ✅ 产品能力约束过滤（`image_parameter_projection.go:24-58,113-139`）：
  - 产品能力声明了该参数（`spec.Options[name]` 存在）时，用约束收窄：Values 非通配 → 与参数可接受值求交，交集为空则丢弃该参数；Min 取更大、Max 取更小、Step 取更大的兼容步长；收窄后 Min>Max 则丢弃；
  - 产品能力未声明但历史上 `spec.ImageParameters` 里“认识”该参数 → 保留为禁用参数（`Enabled=false`）；
  - 产品能力声明但线路没有 → 不加入（不可用）；
  - 最终 `result.Options = generation.ImageParameterConstraints(result.ImageParameters)`；`ImageSize = MergeCapabilityImageSize(routes)`，若合并后的 Options 无 `size` 则清空 `ImageSize`。
- ⚠️ 冲突处理是**静默丢弃**（只写日志），不是失败关闭；`result.ImageParameters` 可能缺少某线路支持的参数。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_bridge.go:67-69`（`runtimeCapabilities.ProjectImageSpec`）、`catalog.go:336-346`（`CapabilitySpecWithRoutePresets` 图片分支）、`service.go:369-388`（保存时图片对账）、`runtime_logical_catalog.go:101,128`。
- 下游：`generation`（`ImageParameterConstraints`、`ImageParameterValue`、`MatchOptionConstraint`）、`protocol.ImageParameter`（`IsEnabled/Accepts/CanonicalValue`）、`coverage.go`（`OptionConstraintCovered/MergeCapabilityImageSize`）。
- 跨域边：图片参数合同属 `logicalmodel` 的目录投影；绿地在 `catalog/internal` 保留纯合并规则，供应商 `Binding/Encoding` 永不出现在公开投影。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：同类型参数的并集/区间扩张需证明覆盖、Pricing 取与、Default 重选、清空 Binding/Models/Encoding、未知但历史参数保留为禁用。这些决定“多线路共用前台参数”是否一致且不泄露内部。
- 反面 1：**pure 包里 `log.Printf`**（`image_parameter_projection.go:4,26`），违反绿地 `internal/` 禁 `log.`；且冲突只记日志，管理员看不到。
- 反面 2：类型冲突直接丢弃参数会让某些线路能力无声消失；是产品语义还是妥协，需要 ❓ 确认（见 L1 §8）。绿地要么返回诊断列表，要么失败关闭。
- 反面 3：依赖 `OptionConstraintCovered` 这个外部规则来验证区间扩张，耦合 `coverage.go` 的浮点容差；规则正确但难以单测。
- 删掉本文件业务会消失：没有它，多线路图片模型的参数合同无法合并为统一前台视图。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/catalog/internal/imageparams.go`（纯函数，返回 `(spec, diagnostics)`）；`catalog/catalog.go` 调用；`api` 暴露合并后的 capability spec 与可选诊断；不导出旧 `EffectiveImageParameterSpec` 之外的内部函数。
- 要保留的语义：仅启用线路、类型冲突处理、Values 并集/区间覆盖证成、Pricing 与、Default 兜底、Binding/Encoding 清空、禁用参数保留、size 清理。
- 必须改变的做法：无 `log`；冲突产出诊断（surface 决定展示/告警），规则结果可测试；`CapabilitySpec` 合同归属唯一。
- 最小测试点：两线路同名同类型值并集；类型冲突丢弃且有诊断；Pricing 一真一假→假；区间扩张不连续→不收窄；产品约束交集为空→参数丢失；Binding 清空；Options 无 size→ImageSize 清空。

## 6. 证据
- `backend/internal/logicalmodel/image_parameter_projection.go:9-65` — 入口、冲突/禁用、默认值、脱敏、Options/ImageSize 重算。
- `backend/internal/logicalmodel/image_parameter_projection.go:67-112` — 参数收集/合并/区间覆盖证成。
- `backend/internal/logicalmodel/image_parameter_projection.go:113-139` — 产品能力约束收窄。
- `backend/internal/logicalmodel/image_parameter_projection.go:4,26` — 在纯包中使用 `log.Printf`。
- `backend/internal/logicalmodel/catalog.go:336-346` — 图片分支优先调用该投影。
