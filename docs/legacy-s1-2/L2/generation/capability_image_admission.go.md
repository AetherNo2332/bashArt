# `capability_image_admission.go`

> 域：generation · 角色：图片参数袋的准入、默认值与规范化 · 迁移判断：保留并重写 · 代码量：约 147 行（非空）

## 1. 角色（承担什么）

声明式图片参数（`protocol.ImageParameter`）的运行时准入：按模型参数表校验 `imageParameters`/旧字段映射值、补默认值、拒绝未启用参数与越界值、回填声明的规范写法（如 `2k → 2K`），并把解析结果写回 `Config` 的旧字段与参数袋。

## 2. 业务逻辑（可验证的事实）

- ✅ `ResolveImageParameterValues`：只允许启用参数；未知参数报 `当前图片模型未启用参数：X`；先按类型转换（boolean/number）再 `p.Accepts`；不通过时文案带支持值（最多列 12 个）/范围/默认值；通过后 `CanonicalValue` 回填；`Required` 且结果为空报 `请填写图片参数：label`（`capability_image_admission.go:50-79`）。
- ✅ 默认值来自 `ImageParameterDefaults`（只含启用且有 `Default` 的参数），调用方传入值覆盖默认（`:50-57`）。
- ✅ `DeclaredImageParameterValues`：从旧字段 `size/imageResolution/quality/count/transparentBackground` 与 `imageParameters`（map 或 JSON 字符串）合并；JSON 解析失败时把原文写入 `invalidImageParameters`，后续会因“未启用参数”被拒（`:81-107`）。
- ✅ `ApplyImageParameterValues`：把 size 先按声明的编码做换算（像素或比例）再准入；解析后把 `size/imageResolution/quality/count/transparentBackground` 回写为文本，`ImageParameters` 存完整结果；若按像素出网但 size 仍含 `:` 报“缺少明确的像素尺寸映射”（`:109-154`）。
- ✅ `ImageParameterAdmissionError` 用 `kernel.NewModelError(ErrCodeModelCapabilityNotSupported)` + details `{field, issue, message}`（`:42-48`）；与 `CapabilityArgumentError` 是两套并列错误结构（应合并）。
- ❓ 值为空串时不进入 `result` 覆盖默认（`value != nil && value != ""`），所以显式清空 required 参数会回落默认值/触发 required 校验；编码前需确认“显式空值”的期望语义（`:69-71`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_capability_image.go:219-238`（`validateImageTaskWithResolvedSize`）、`capability_layout` 默认参数投影、`capability_view.DefaultOptions`。
- 下游：`protocol.ImageParameter`（`Accepts/CanonicalValue/ImageParameterDefaults`）、`kernel`、`capability_image_size.go`（预设换算）。
- 跨域边：图片参数合同由 `protocol` 声明 → generation 准入 → task 预检/执行；绿地由 `capability/generation/submission` 承接，参数定义作为值传入（不读注册表）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：参数袋准入的完整语义（枚举/范围/required/canonical/默认）、错误附带支持值，是前端可解释性的业务内核。
- 反例：`ImageParameterAdmissionError` 与 `CapabilityArgumentError` 双轨；`NewModelError` 依赖旧 kernel error code 体系，绿地统一为 `api` 错误。
- 反例：`Config.ImageParameters` 是 `map[string]any`，类型靠运行时转换；绿地用强类型/规范化 JSON 的冻结快照，避免 float/string 混用。
- 反例：`DeclaredImageParameterValues` 把非法 JSON 静默转成 `invalidImageParameters` 再被拒——错误归因绕一圈，不如在边界直接报 `invalid`.

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（纯参数准入）+ `capability/generation/api`（`CapabilityParameter`/`Option` 类型与错误）。
- 保留：未知参数/越界/required/canonical/默认合并；错误里支持值截断 12 个。
- 改变：统一错误类型；参数定义不依赖 `protocol` 包；`map[string]any` 改规范化值或显式类型。
- 最小测试：未知参数拒绝；`2k→2K` 规范化；required 缺失拒绝；非法 JSON 直接报参数无效；size 比例→像素换算后再准入。

## 6. 证据

- `backend/internal/generation/capability_image_admission.go:42-79` — 错误与准入循环。
- `backend/internal/generation/capability_image_admission.go:81-154` — 旧字段合并、回写与像素映射。
- 调用点：`backend/internal/generation/task_capability_image.go:217-238`。
