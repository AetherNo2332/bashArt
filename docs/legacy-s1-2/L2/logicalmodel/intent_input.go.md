# `intent_input.go`

> 域：logicalmodel · 角色：任务输入 → Intent 推导与图片尺寸归一 · 迁移判断：保留并重写 · 代码量：约 125 行

## 1. 角色（承担什么）
把任务/画布的输入 JSON 归一成选路用的 `Intent`：从 `mode` 或任务类型推能力、数参考素材数量、抽取显式参数或 `config` 参数；合并默认值并把图片尺寸按能力合同归一（比例↔像素）。同时定义旧 `RoutedModel` 聚合。

## 2. 业务逻辑（可验证的事实）
- ✅ `IntentFromTaskInput(input, taskType, operation)`（`intent_input.go:11-29`）：
  - capability 优先取 `input["mode"]` 归一，否则由 `task.CapabilityFromTaskType(taskType)` 推导；
  - 参考素材计数：`referenceImages/referenceVideos/referenceAudios` 数组长度（仅当值是 `[]any`）；`mask` 存在且非 nil 记 1；
  - 参数来源二选一：`capabilityOptions` 存在则只用它（`applyExplicitIntentOptions`，返回 true），否则从 `config` 提取（`applyConfigIntentOptions`）；
  - 显式选项中 `quality`/`imageResolution` 为 `auto`/`any` 时**跳过**（不作为模型必须声明的枚举）；image 选项原样存，非 image 用 `NormalizeModelRequestOption` 归一；
  - config 模式：image 若 `config.imageParameters` 是 map 则整个采用并停止；否则跳过 `channelId/apiFormat/interfaceType/baseUrl/apiKey/secretKey/headers/model/capabilityConfig`，其余仅保留该 capability 的 canonical 选项且非 nil/非空（`intent_input.go:109-131`）。
- ✅ `ResolveIntent(spec, intent, defaults)`（`intent_input.go:31-34`）：默认值合并（默认在前、请求覆盖），然后 `NormalizeImageSizeIntent`。
- ✅ `NormalizeImageSizeIntent`（`intent_input.go:36-66`）：仅图片 + `spec.ImageSize != nil` + size 是非空字符串时；若合同有独立 `imageResolution` 选项，`auto/any` 视为未指定，未指定则不改；否则用 `quality` 作为 tier；用 `generation.NewCapabilityView(spec,nil).SizeOf(value, tier, spec.ImageSize.Parameter=="size")` 把比例/尺寸归一；归一结果为空或相同则不变，否则复制 options 并替换 size（不原地改调用方的 map）。
- ✅ `RoutedModel`（`intent_input.go:75-85`）：`LogicalModel`、`Revision`、`Route`、`ChannelModel`、`CapabilitySpec`、`PriceTier`、`Defaults`、`Intent` 的完整选路快照；`Intent` 是已归一的“公开生成意图”，与线路执行编码分离。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_attempts.go:223,430`（切线/重试意图）、`runtime_quote.go:42`（渠道模型报价）、`runtime_billing_orders.go:43,90,124`（下单价量/意图）、`runtime_selection.go:36,58`（provider 参数合并）。
- 下游：`generation`（归一化/SizeOf/选项常量）、`model`、**`internal/task`**（`task.CapabilityFromTaskType`，`intent_input.go:8,14`）。
- 跨域边：这是旧 `logicalmodel` import `task` 的两处之一（另一处 `runtime_billing_orders.go:12`），属于能力包反向依赖任务控制面；绿地应由调用方（`task` 提交预检）直接传 `capability/type`，取消反向 import。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：`capabilityOptions` 优先于 `config` 的取值规则、`auto/any` 跳过、禁用供应商字段白名单、图片尺寸按能力合同归一、`Intent` 与执行编码分离——都直接影响“界面选的和实际请求的一致”。
- 反面 1：`logicalmodel` → `task` 的反向依赖（为了一个 `CapabilityFromTaskType`）；绿地必须由调用方提供 capability，保持 `capability/logicalmodel` 不 import 业务域。
- 反面 2：从 `config` 抽取参数的排除名单是字符串魔法数组（`channelId`…`capabilityConfig`），漏一个供应商字段就可能被带到上游；绿地应在 `api` 定义白名单枚举/typed options 并在 surface 边界剥离。
- 反面 3：`applyConfigIntentOptions` 对 image 的 `config.imageParameters` 直接透传（不 canonical 化），与其它参数路径不一致。
- 反面 4：`RoutedModel` 同时被用作 state wire 的基础（`runtime_state_wire.go`），把“内部选路快照”变成跨进程 JSON 合同；绿地应是 api 的 typed `ResolvedRoute`。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/routing/internal/intent.go`（从请求生成/归一 Intent 的纯函数）；`api` 定义 `Intent`/`ResolvedRoute`；调用方 `task` 负责把任务输入映射成 `Intent`（或 `generation` 负责 capability 推导），不再让 logicalmodel import task。
- 要保留的语义：参考素材计数、`mask=1`、显式选项优先、auto/any 跳过、image 尺寸归一、默认值覆盖顺序、Intent 与执行参数分离。
- 必须改变的做法：去掉 task import 与 config 黑名单散落；`RoutedModel` 不作外部 JSON；图片参数路径统一 canonical。
- 最小测试点：mode 缺失时由任务类型推能力；explicit 存在时不读 config；auto/any 不出现在 options；image size 比例→像素；默认值覆盖。

## 6. 证据
- `backend/internal/logicalmodel/intent_input.go:11-29` — Intent 推导入口。
- `backend/internal/logicalmodel/intent_input.go:31-73` — 默认合并、图片尺寸归一。
- `backend/internal/logicalmodel/intent_input.go:87-131` — 显式/配置选项抽取与排除名单。
- `backend/internal/logicalmodel/intent_input.go:8,14` — 反向 import `internal/task`。
- `backend/internal/logicalmodel/runtime_billing_orders.go:12,43,90,124` — 另一处 task 依赖与调用点。
