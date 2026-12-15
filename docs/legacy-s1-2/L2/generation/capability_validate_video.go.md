# `capability_validate_video.go`

> 域：generation · 角色：视频能力配置的保存期校验 · 迁移判断：保留并重写 · 代码量：约 55 行（非空）

## 1. 角色（承担什么）

校验 `VideoCapabilityConfig`：引用/提示词限制、时长声明、默认比例/分辨率/操作必须在支持值内、FPS 处理配置。

## 2. 业务逻辑（可验证的事实）

- ✅ 引用限制：`PromptMaxChars ∈ [1,1000000]`；`MinImages/MaxImages/MaxVideos/MaxAudios ∈ [0,100]`；`MinImages ≤ MaxImages`；字节/时长上限均 ≥0（`capability_validate_video.go:20-36`）。
- ✅ 默认值：时长按 `ValidateVideoDuration`（range/enum，见 `capability_rules.go:81-106`）；未配置比例时 `DefaultRatio` 必须为空，有比例时默认必须属于支持值；分辨率同理；`Operations` 非空且 `DefaultOperation` 必须在操作列表（`:38-59`）。
- ✅ 委托 `ValidateVideoProcessingConfig(value.Processing)`：FPS 策略与源时长上限（`:17`）。
- ✅ 不校验 `References.MaxVideoDuration/MaxAudioDuration` 的上界（只要求 ≥0），也没有和 `Duration` 的交叉约束——由渠道自助配置。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_normalize.go:123`（视频归一）、`channeladmin` 保存能力、`providercatalog` 归一化。
- 下游：`capability_rules`（时长/处理配置）、`kernel`。
- 跨域边：`channeladmin` 保存视频能力 → 校验 → 落库；绿地归 `capability/generation/submission` 纯校验 + channeladmin 保存期调用。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“默认值必须属于支持值”“至少一个操作且有默认”——这两条是最小可用视频 profile 的底线。
- 反例：只做“默认值在列表内”，不校验 `Operations` 与 `References`（如 `image_to_video` 是否要求 MinImages≥1）的一致性，实际缺参考图要到运行时才拒；绿地可在 profile 校验里加操作/输入兼容检查，或明确交给执行期。
- 反例：全用 `kernel.BadAuthRequest` 文案，未带字段码；校验错误无法结构化展示到管理端表单。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（`ValidateVideoProfile`）+ `capability/channeladmin` 保存期使用。
- 保留：阈值、默认值归属、至少一个操作、时长/处理规则。
- 改变：错误带字段/规则；补操作-输入一致性（可选）；不依赖 `kernel`。
- 最小测试：空操作/默认不在操作拒；默认比例/分辨率不在列表拒；MinImages>MaxImages 拒；duration range 步长不整除拒；处理 FPS 非法拒。

## 6. 证据

- `backend/internal/generation/capability_validate_video.go:10-60` — 全部校验。
- 上游调用：`backend/internal/generation/capability_normalize.go:123`。
