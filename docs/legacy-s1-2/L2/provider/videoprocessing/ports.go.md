# `videoprocessing/ports.go`

> 域：provider · 角色：视频处理服务的依赖端口、构造与原始输入入口（包根） · 迁移判断：明确退役（拆归 generation / billing） · 代码量：约 154 行

## 1. 角色（承担什么）

`videoprocessing` 的包根与端口定义：声明 `ModelLookup`/`ResourceReader`/`BillingPort`、`Dependencies`/`Service`/`PreparedInput` 等类型，提供 `New`（含 typed-nil 防呆）、`PrepareRaw`（读原始 JSON→准入改写→回写 JSON，供 task 创建前调用）、`NormalizeOptionsRaw` 与 `ValidateSourceSize`（导出给 bootstrap/测试）。包注释自称 “owns provider video transformation admission and duration facts”——准入**与计费事实**同时被放在 provider 包根。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：常量 `MetadataKey = "videoProcessing"`（任务输入里标记“视频处理任务”的字段名，准入与结算两处共用）；哨兵 `ErrRuntimeUnavailable`、内部 `errDeferredLookup`（`ports.go:16-19`）。
- ✅ 沿用：`deferredLookupError{cause}` 实现 `Error/Unwrap/Is(==errDeferredLookup)`；`DeferModelLookupError(err)` 把“渠道模型持久化查询失败”包成可被 `errors.Is(err, errDeferredLookup)` 识别的错误——准入据此**不在此处报错而是交回 channel admission 处理**；编码/host 失败仍按普通错误传播（`:21-34`；这层的“错误分类即控制流”是隐含契约）。
- ✅ 沿用：`ProcessingModel{ProtocolID, Name, Processing bool, Video *generation.VideoCapabilityConfig}`；`ModelLookup.ProcessingModel(channelID, key)`；`ResourceReader.ResourceForUser(userID, resourceID) (*model.Resource, error)`；`BillingPort{BillingOrder(orderID) (*model.BillingOrder, error); SettleBillingWithAudioDuration(orderID, providerRequestID string, ms int64) error}`（`:36-51`）。
- ✅ 沿用：`Dependencies{Models, Resources, Billing, Decrypt func(string) (string, error)}`；`New` 用 `isNil` 检查全部依赖（含 typed nil）任一缺失 → `ErrRuntimeUnavailable`；`Service` 私有字段持有依赖；`available()` 同样复核（`:52-63,71-90`）。
- ✅ 沿用：`isNil` 用 `reflect` 判断 Chan/Func/Interface/Map/Pointer/Slice 的 nil（`:77-87`）；`New` 的 fail-closed 与 `Service` 方法对 nil receiver 的处理由 `runtime_test.go:105-115` 断言。
- ✅ 沿用：`decodeRaw`（`:91-105`）：`json.Decoder.UseNumber()` 保留大整数精度（`9007199254740993` 不丢），并要求**单一 JSON 值**（尾随数据 → `"video processing input JSON has trailing data"`）；测试 `runtime_test.go:40-52`。
- ✅ 沿用：`PrepareRaw(userID, raw)`（`:106-127`）：不可用 → `ErrRuntimeUnavailable`；`decodeRaw` 到 `map[string]any`；调 `prepareVideoProcessingTask`；无论是否处理都把 map 重新 `json.Marshal` 返回；`PreparedInput{Input, Prompt, Handled}`，`Handled = admission != nil`。
- ✅ 沿用：`NormalizedOptions{Options json.RawMessage; FPSBand string}` 与 `NormalizeOptionsRaw(processing, raw)`（`:129-154`）：nil 配置报错；解码选项（UseNumber、拒绝尾随）；空 map 归一；调 `normalizeVideoProcessingOptions`；回写 JSON 与 fps 档位。`ValidateSourceSize(width,height)` 包装 `validateVideoProcessingSourceSize`（`:155-157`）。两者在当前代码中只被 bootstrap 测试/别名引用，属导出兼容面。
- ✅ 沿用：`stringValue` 把任意值 `fmt.Sprint` 后 trim，`"<nil>"` 视为空串（`:159-165`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/task_core.go:46-49` 把 `PrepareRaw` 包成 `CreationEffects.PrepareVideo`；`task/application/creation_preflight.go:55-70` 调它并在 `task/creation.go:118-125` 于 prepareInput 阶段调用；`bootstrap/media_runtime.go:21-33` 装配 `New(Models: ChannelModelLookup, Resources: repo, Billing: TaskBillingRuntime, Decrypt: DecryptTaskInputJSON)`；`bootstrap/task_terminal.go:35`、`task_media_runtime.go:87` 绑定 `SettleVideoProcessingBilling`。
- 下游：`generation`（`VideoCapabilityConfig`/`VideoProcessingConfig`、`NumericScalar`/`ContainsInt`/`VideoFPSBand` 等规则）、`model`（`Resource`/`BillingOrder`/`Task`）、`task`（仅 `settlement.go`）、`kernel`（仅 `admission.go` 的 `BadAuthRequest`）、标准库 `encoding/json`/`reflect`。端口实现：`ChannelModelLookup`（`channel_models.go`）、bootstrap 传入的 repo 与 billing runtime。
- 跨域边：`task(提交前) → provider/videoprocessing.PrepareRaw → {channeladmin/channel_models, assets/资源, generation 规则}`；`task(终态) → provider/videoprocessing.SettleVideoProcessingBilling → billing`。绿地里这条边不应以 provider 为 owner。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（归属）：`Service` 同时编排**任务提交准入**（读资源、验时长/分辨率、改输入、生成 prompt）与**计费结算**（读任务、找输出时长、按秒订单结算），横跨 task、generation、channeladmin、assets、billing 五个域却落在 `provider`；它 import `task` 与 `logicalmodel`（经 `channel_models.go`），是 `02-domain-connection-map` 里 `provider → task` 反向依赖的来源之一。
- 反例：`Dependencies` 是依赖袋（3 接口 + 1 `Decrypt func(string)(string,error)`），`Decrypt` 把“任务输入加密存储”的实现细节带进 provider；`BillingPort` 同时含查询与结算两个职责（且方法名 `SettleBillingWithAudioDuration` 是音频复用命名）；`Normalizer func() CapabilityNormalizer` 是后置注入（见 `channel_models.go`）；`isNil` 的 `reflect` 防 typed nil 说明依赖注入形状本身脆弱。
- 反例：`deferredLookupError` 用 `errors.Is` 把持久化查询错误当“延后处理”信号，语义隐晦；`PrepareRaw` 对“不处理”仍完整 decode+re-marshal 整个输入（保留精度但放大内存/延迟），且 `Handled=false` 与“处理出错”之间的区分依赖返回 error。
- 可复用内核：`PrepareRaw` 是**服务端权威改写**的入口（先删客户端 `videoProcessing` 标记，再按选中模型决定是否处理）；`UseNumber` 保大整数精度；拒绝尾随 JSON；typed-nil 依赖 fail-closed；`available()` 在每个方法复核；`PreparedInput` 明确把 `Prompt` 与 `Handled` 分开返回，让调用方决定后续。

## 5. 绿地重写落点（What if rewriting）

- 落点：**明确退役，按用例拆归**。`PrepareRaw` 的准入/输入归一归 `capability/generation` 的提交前校验（纯规则在 `generation/.../internal`，资源经 `assets/api`、渠道模型经 `channeladmin/api`、协议元数据经 `protocol` 只读）；结算归 `capability/billing`（按实测输出时长结算的用例），由 `task` 终态经窄端口调用（G3）；`capability/provider` 只保留协议适配器声明的 `Metadata.Kind.IsProcessing()` 等能力元数据。`service`/`Dependencies`/`Decrypt func`/`BillingPort` 均不迁入 provider。
- 保留语义：客户端 `videoProcessing` 标记不可信（先清）；只有服务端识别为 processing 模型才改写；`Handled` 与 `Prompt` 分离；JSON 大整数精度与单一值约束；依赖缺失 fail-closed；结算按实测输出时长而非输入预扣。
- 必须改变：端口定义在消费域 api（generation/billing），由 `assembly` 注入；不传 `Decrypt func`，任务输入的明文/加密边界由 task 拥有；删除 `reflect` 型 `isNil`；不用错误哨兵当控制流（返回显式 `ModelLookupDeferred` 状态或让 channel admission 自己查）。
- 最小测试点：无依赖/typed nil → 不可用；尾随 JSON 拒绝；大整数精度保留；未命中 processing 时 `Handled=false` 且输入原样；`NormalizeOptionsRaw` 归一结果与 `fpsBand`；结算端口由 billing 提供时的契约测试。

## 6. 证据

- `backend/internal/provider/videoprocessing/ports.go:1-34` — 包职责声明、常量、延迟查询错误类型。
- `backend/internal/provider/videoprocessing/ports.go:36-90` — 端口/依赖/服务/`New`/`isNil`/`available`。
- `backend/internal/provider/videoprocessing/ports.go:91-127` — `decodeRaw` 与 `PrepareRaw`。
- `backend/internal/provider/videoprocessing/ports.go:129-165` — `NormalizeOptionsRaw`、`ValidateSourceSize`、`stringValue`。
- `backend/internal/provider/videoprocessing/runtime_test.go:40-52,105-115` — 精度/标记/尾随 JSON、typed nil 断言。
- `backend/cmd/server/bootstrap/task_core.go:46-49`、`media_runtime.go:21-33`、`task_terminal.go:35` — 装配与调用点。
- `backend/internal/task/application/creation_preflight.go:55-70`、`task/creation.go:118-125` — 准入调用位置。
