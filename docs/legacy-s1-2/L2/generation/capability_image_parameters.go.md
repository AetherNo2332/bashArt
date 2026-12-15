# `capability_image_parameters.go`

> 域：generation · 角色：图片参数合同 ↔ 旧字段投影、公开参数表与约束表 · 迁移判断：保留并重写 · 代码量：约 204 行（非空）

## 1. 角色（承担什么）

把已解析的图片参数表投影回旧字段（`Size/Resolution/Quality/TransparentBackground/MaxOutputs`）、生成公开参数表（去 binding/encoding/models）、给出参数约束/默认值/类型转换，以及“单档位/活动预设”的取用规则。旧字段只是执行投影，不是第二可编辑源（`:1-16`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ProjectImageParameters`：先校验参数表；清空旧投影并设默认值；遍历启用的参数回填；`count` 的 `Max` 映射 `MaxOutputs`；无启用的 `size` 时 `Size.Parameter="none"`；有 size 时按当前取值/分辨率档过滤预设（`:17-41,44-73,88-105`）。
- ✅ `size` 编码：`encoding=="pixels"` 且值不含 `:` → `Parameter="size"`，否则 `aspect_ratio`；`AllowCustom = len(p.Values)==0`（`:56-60,75-86`）。
- ✅ `PublicImageParameters` 清空 `Binding/Models/Encoding`，供前台读取；`ImageParameterConstraints` 对启用参数生成 `OptionConstraint`：有 Values 时不带 min/max/step；空值 boolean→`[false,true]`、string→`["*"]`、无上下界的 number/integer→`["*"]`；`ImageParameterDefaults` 只取启用且有默认值并做 canonical；`ImageParameterValue` 在 string 类型下保持原值，否则按 boolean/number 解析文本（`:107-217`）。
- ✅ `SingleImageSizeTier`：停用分辨率时依次用 `Size.DefaultTier`、`imageResolution` 参数的默认值、`Size.Default` 对应 preset 的 tier、或**全部 preset 同一 tier** 才可推出；多档且无默认则 `ok=false`（不猜）；`ActiveImageSizePresets` 在参数化且停用分辨率时只保留该档（`:118-162`）。
- ❓ `PublicImageParameters` 直接修改传入切片元素的副本（值拷贝），但对 `Binding/Models` 字段是否被共享无影响；属于纯投影，安全。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_normalize.go`、`capability_image_config.go`、`capability_spec.go`（`ImageParameterConstraints`/`PublicImageParameters`）、`task_capability_image.go`（`SingleImageSizeTier` 间接）。
- 下游：`protocol.ImageParameter`、`kernel`。
- 跨域边：ability 参数 → 路由选项约束（logicalmodel）+ 公开参数表（channeladmin/前台）；绿地 `capability/generation/submission` 生成 `api.CapabilitySpec` 的 options，`channeladmin` 投影展示。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：单向投影与“旧字段不是第二真相”的约束写得很清楚，是绿地处理兼容投影的范本；`SingleImageSizeTier` 的“多档无默认不猜”正是 fail-closed 的好例子。
- 反例：一个文件同时做投影、公开脱敏、约束生成、默认值、类型转换、活动预设，职责过杂；绿地按“投影/公开视图/准入”拆纯函数。
- 反例：`ImageParameterConstraints` 对无界数值返回 `["*"]`，会绕过数值范围校验；这在旧路由里可能被利用，绿地应保留 min/max 或缺省即拒绝，而不是通配放行。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（参数投影/约束）+ `capability/generation/api`（public parameter 类型）。
- 保留：size 编码规则、单档位判定、预设过滤、约束/默认值投影。
- 改变：拆分职责；无界数值不通配放行；与 `ImageParameterAdmissionError` 统一错误；不依赖 `protocol` 的解析函数（定义作为输入）。
- 最小测试：多档无默认→`ok=false`；`PublicImageParameters` 不泄露 binding/encoding/models；size=aspect_ratio 时按 ratio 过滤预设；空值 boolean→`[false,true]`、string→`*`。

## 6. 证据

- `backend/internal/generation/capability_image_parameters.go:17-105` — 投影与预设过滤。
- `backend/internal/generation/capability_image_parameters.go:107-162` — 公开参数、单档/活动预设。
- `backend/internal/generation/capability_image_parameters.go:164-217` — 约束/默认值/类型转换。
