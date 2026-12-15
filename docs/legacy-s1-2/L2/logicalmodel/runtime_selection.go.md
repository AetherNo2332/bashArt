# `runtime_selection.go`

> 域：logicalmodel · 角色：把选中线路写回任务执行参数（供应商字段剥离/权威值注入） · 迁移判断：保留并重写 · 代码量：约 73 行

## 1. 角色（承担什么）
把选路结果落到任务输入的 `config`：剥离客户端可能伪造的供应商/渠道字段，合并默认参数与逻辑参数，再以服务端记录为权威写入 `channelId/model/channelModelKey/interfaceType/providerModelKey/priceTierId`，图片模型还写 `imageParameters`。它决定“路由匹配用的参数”和“真正发给上游的参数”是同一组。

## 2. 业务逻辑（可验证的事实）
- ✅ 剥离名单（`runtime_selection.go:14-32`）：从 `input.config` 删除 `channelId/channelModelKey/priceTierId/providerModelKey/apiFormat/interfaceType/baseUrl/apiKey/secretKey/headers/model/capabilityConfig`，其余保留。
- ✅ 补默认（`:34-50`）：遍历 `routed.Defaults`，canonical 化后只保留 `IsProviderCapabilityOption` 的项；仅当 config 中**不存在 / nil / 空白**时写入（用 `providerConfigOptionValue` 转字符串）。
- ✅ 显式覆盖（`:52-68`）：`input.capabilityOptions` 中属于 provider 选项的值 canonical 化后**无条件覆盖** config（保证逻辑能力参数优先于空页面配置）。
- ✅ 权威注入（`:70-95`）：
  - `channelId = ChannelModel.ChannelID`；
  - `model = ChannelModel.ModelKey`，`channelModelKey = ChannelModel.ModelKey`；
  - `interfaceType = ChannelModel.Protocol`（**必须来自服务端记录**；注释解释：客户端不带/伪造 interfaceType 会让比例→像素换算静默跳过，OpenAI Images 会直接拒绝 `16:9`）；
  - `priceTierId` 仅当选到价格档；`providerModelKey` 优先 `PriceTier.ProviderModelKey`，其次 `ChannelModel.ProviderModelKey`，最后 `ModelKey`（`:84-94`）。
- ✅ 图片（`:96-112`）：若所选线路能力带 `ImageParameters`，把已归一的 `Intent.Options` 拷入 `config.imageParameters`；对 `size/quality/imageResolution/transparentBackground/count` 删除旧 config 值，并用 intent 中的值（若存在）覆盖。
- 输入 map 被原地修改并返回。该结果被写入 `task.InputJSON`（经 `protectTaskSecrets`），因此**供应商字段不可来自用户**是安全不变量。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_attempts.go:310,449`（切线/重试写回）、`runtime_billing_exports.go:111-125`（`ApplyRoutedProviderSelectionRaw`，任务准入消费）、`runtime_billing_orders.go` 用其产出的 config 生成账单/选择价格档。
- 下游：`generation.CanonicalModelOptionName/IsProviderCapabilityOption`、`kernel.FirstNonEmpty`、`RoutedModel`（`Intent/Defaults/ChannelModel/PriceTier/CapabilitySpec`）。
- 跨域边：生成提交时 `task`/`generation`/`provider` 读取的最终执行参数由此投影产生；绿地在 `routing` 输出 typed `ExecutionSelection`（含 channel/model/protocol/providerModelKey/priceTierId/options），由 `task` 冻结进快照，`provider` 只消费，不再二次读客户 config。

## 4. 反思（旧实现的反面教材或可复用内核）
- **必须保留的安全不变量**：客户端供应商字段一律剥离；`channelId/model/interfaceType/providerModelKey/priceTierId` 只能来自服务端记录；显式逻辑参数覆盖页面空配置；图片 `imageParameters` 与 intent 同源。
- 反面 1：用 map + 字符串黑名单做安全边界（`channelId`…），新增供应商字段若忘加就会泄漏到上游或被伪造；绿地应 typed `ExecutionSelection` + 白名单构造，不接受“客户端 config 传参”。
- 反面 2：原地改 `map[string]any` 且返回同一引用，调用方再 `json.Marshal`；难以追踪谁改了什么；绿地返回新快照。
- 反面 3：`interfaceType` 的权威规则仅靠注释与 `channelModelKey` 一起塞进 config，未与 provider 的协议字段收口；绿地应把协议作为独立字段。
- 反面 4：`providerModelKey` 的优先级（tier > channel model > model key）藏在函数里，绿地应成显式策略并测试；`priceTierId` 仅 channel 策略存在。
- 反面 5：`ApplyRoutedProviderSelectionRaw` 通过 raw JSON 暴露该逻辑，属于旧桥。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/routing/internal/selection.go`（纯函数，输入 `ResolvedRoute + Intent + requested options` → `ExecutionSelection`）；`api` 定义 typed `ExecutionSelection`；`task` 冻结它，`provider` 消费；不从 `map[string]any` 读供应商字段。
- 要保留的语义：剥离客户端供应商字段、默认值补空、capabilityOptions 覆盖、图片参数同步、providerModelKey 优先级、interfaceType 权威。
- 必须改变的做法：不做 map 黑名单；不原地修改；不在 raw export 暴露。
- 最小测试点：伪造 `apiKey/baseUrl/interfaceType` 被忽略；服务端 protocol 覆盖；默认值只补空；显式 capability option 覆盖；tier providerModelKey 优先；图片参数与 intent 一致。

## 6. 证据
- `backend/internal/logicalmodel/runtime_selection.go:12-32` — 剥离供应商字段。
- `backend/internal/logicalmodel/runtime_selection.go:34-68` — 默认值补空与显式覆盖。
- `backend/internal/logicalmodel/runtime_selection.go:70-95` — 权威字段与 providerModelKey。
- `backend/internal/logicalmodel/runtime_selection.go:96-112` — 图片参数同步。
- `backend/internal/logicalmodel/runtime_selection.go:76-82` — interfaceType 权威的注释理由。
