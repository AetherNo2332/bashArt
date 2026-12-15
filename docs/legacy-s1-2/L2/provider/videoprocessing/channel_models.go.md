# `videoprocessing/channel_models.go`

> 域：provider · 角色：渠道模型→协议适配器→processing 能力配置的查找适配器 · 迁移判断：收敛合并（归 channeladmin/protocol 只读查询） · 代码量：约 83 行

## 1. 角色（承担什么）

`ChannelModelLookup` 实现 `ModelLookup`：按 `(channelID, modelKey)` 读 `channel_models` 行 → 从 `protocol.Registry` 解析该行 `Protocol` 对应的适配器 → 由适配器 `Metadata().Kind.IsProcessing()` 判定是否是“视频处理类”模型 → 对 processing 模型再经 `logicalmodel` 的显式状态线（`StateChannelWire`）归一能力 JSON，取出 `VideoCapabilityConfig`。它存在的直接原因是：`ChannelModel.CapabilityConfigJSON` 是 `json:"-"`，必须绕经 logicalmodel 的 wire 才能看到持久化里的能力配置。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`ChannelModelStore{ChannelModelByKey(channelID, key string) (*model.ChannelModel, error)}`；`CapabilityNormalizer{NormalizedChannelModelCapabilityRaw(json.RawMessage) (json.RawMessage, error)}`；`ChannelModelLookupOptions{Store, Registry protocol.ProtocolRegistryPort, Normalizer func() CapabilityNormalizer}`；`NewChannelModelLookup(options)` 返回 `*ChannelModelLookup`（`channel_models.go:12-38`）。
- ✅ 沿用：`ProcessingModel(channelID, key)`（`:40-92`）：
  1. `h == nil` 或 `Store`/`Registry` 为 nil（含 typed nil，`isNil`）→ `ErrRuntimeUnavailable`；
  2. `Store.ChannelModelByKey` 出错 → `DeferModelLookupError(err)`（`errors.Is(err, errDeferredLookup)`；准入据此“不处理”，交回 channel admission）；`item == nil` → `ErrRuntimeUnavailable`；
  3. `registry := Registry.ProtocolRegistry()` 为 nil → `ErrRuntimeUnavailable`；`registry.Resolve(string(item.Protocol))` 未命中 → **返回空 `ProcessingModel{}, nil`**（未知协议视为非处理，不报错）；
  4. `metadata := adapter.Metadata()`；`selected = ProcessingModel{ProtocolID: string(item.Protocol), Name: metadata.Name, Processing: metadata.Kind.IsProcessing()}`；`!Processing` → 直接返回（不读能力配置）；
  5. processing 时构造包装结构 `{model.ChannelModel; runtimeState: logicalmodel.StateChannelWire{Record: *item, CapabilityJSON: item.CapabilityConfigJSON}}` 并 `json.Marshal`（`:64-72`；`CapabilityConfigJSON` 因 `json:"-"` 不会随内嵌结构输出，须经 `runtimeState`）；
  6. `Normalizer == nil`：**返回 `selected, ErrRuntimeUnavailable`**（保留已识别的 ProtocolID/Name/Processing，同时报不可用）；`normalizer := h.options.Normalizer()` 为 typed nil → 同样 `selected, ErrRuntimeUnavailable`（测试断言每构造不调用、每次 lookup 调 1 次，`step15_media_runtime_test.go:81-99`）；
  7. `normalizer.NormalizedChannelModelCapabilityRaw(raw)` 出错 → **返回 `selected, nil`**（保留识别结果；注释：配置无效/缺失仍视为已识别的 processing 模型，由准入报“尚未配置处理参数”）；`json.Unmarshal(normalized, &generation.ModelCapabilityConfig)` 出错 → 同样 `selected, nil`；
  8. 成功 → `selected.Video = config.Video`。
- ✅ 沿用：编译期断言 `var _ ModelLookup = (*ChannelModelLookup)(nil)`（`:34`）。
- ❓ 待确认：`registry.Resolve` 未命中 → 返回空 `ProcessingModel{}`，调用方 `prepareVideoProcessingTask` 看到 `selected.Processing=false` 直接当普通任务处理（不报错）；若渠道模型 `Protocol` 配置错误/插件未装，视频处理任务会**静默降级为普通生成**（后续由 channel admission 接住还是报错，取决于别处）。绿地应明确“未注册协议不得放行为非处理”还是交路由失败。
- ❓ 待确认：`Normalizer` 归一失败/反序列化失败都只返回 `selected, nil`，不暴露“能力配置坏了”的错误类型，只靠准入的 `selected.Video == nil || Processing == nil` 文案兜底。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap/media_runtime.go:21-30` 构造 `NewChannelModelLookup(Store: repo, Registry: svc.PluginApplication, Normalizer: late func)`；`videoprocessing.New` 以 `Models` 注入；`Service.PrepareRaw → prepareVideoProcessingTask → s.models.ProcessingModel`（`admission.go:28`）。
- 下游：`model.ChannelModel`（持久化行，含 `Protocol`/`CapabilityConfigJSON`）、`protocol.ProtocolRegistryPort.ProtocolRegistry()` → `*protocol.Registry.Resolve` → `protocol.Adapter.Metadata()`（`Name`/`Kind`，`protocol/types.go:207-226`）、`logicalmodel.StateChannelWire`、`generation.ModelCapabilityConfig`；`logicalmodel` 的类型仅用于能力归一线的形状。
- 跨域边：`provider/videoprocessing → {channeladmin(channel_models store), protocol.Registry, logicalmodel(capability codec)}`；绿地里这种查询应是 `channeladmin/api`（或 generation 的渠道能力读取端口）对外提供的只读能力，而非 provider 自行拼装。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：一个“渠道模型查询”适配器要 import `logicalmodel` 的 `StateChannelWire`、手工包一层 `runtimeState` JSON 来绕开 `json:"-"`，说明**持久化记录形状与能力编解码的 owner 不清晰**：`ChannelModel` 由 channeladmin 拥有、能力归一 codec 在 logicalmodel、协议元数据在 protocol——旧 provider 在中间做胶水；绿地 `ChannelModel` 走 `channeladmin/api` 时不应把 `CapabilityConfigJSON` 这种持久化细节与 `StateChannelWire` 暴露给 provider。
- 反例：`Normalizer func() CapabilityNormalizer` 是**后置注入/late-bound**（构造时不调用，每次 lookup 调一次，可返回 nil），正是 G4 禁止的“后置注入 + 可空依赖”；它存在是因为装配顺序（`ModelRuntime` 在 `media` 之后赋值，`media_runtime.go:10-12` 注释自认）。绿地要在 `assembly` 构造顺序上先建被依赖方，或经 `api/deps.go` 注入只读值。
- 反例：三层“失败不报错”叠在一起：store 错→延后、Resolve 不中→空结果、归一/反序列化错→保留 selected 无 Video。每种“软失败”都依赖下游某个判断兜底，错误类型不可区分；`DeferModelLookupError` 的 `errors.Is` 约定还是跨包隐含契约。
- 可复用内核：**processing 的判定只来自协议适配器元数据**（`Metadata().Kind.IsProcessing()`，`protocol/types.go:207-226`），不靠模型名/字符串猜测；先判 processing 再读能力配置（非处理模型不碰能力 wire）；协议未注册时不报“处理模型”能力；typed nil 依赖 fail-closed；构造时不触发 late-bound 依赖（测试断言调用次数 0→1）；能力配置缺失/损坏仍保留“这是处理模型”的识别，让准入给出可操作错误。

## 5. 绿地重写落点（What if rewriting）

- 落点：**收敛合并**。渠道模型读取与能力归一归 `capability/channeladmin`（返回已归一、强类型的模型能力视图给 `generation` 提交校验），协议适配器元数据由 `protocol` 提供只读 `Registry`；`capability/provider`（含 videoprocessing）不保留这个 lookup，也不 import `logicalmodel`。若 `generation` 需要判断“是否处理类”，消费 `channeladmin/api` 返回的 `Processing bool` / `Kind` 字段即可。
- 保留语义：`(channelID, modelKey)` 精确查询；`Processing` 仅由适配器 `Kind` 决定；非 processing 不读能力配置；unknown protocol 不冒充 processing；store 找不到/不可用 fail-closed；能力配置缺失时保留“已识别为处理模型”并让准入报错；构造不调用 late-bound 依赖。
- 必须改变：删除 `StateChannelWire` 手工包装与 `logicalmodel` import（由 channeladmin 自己把 `CapabilityConfigJSON` 归一并投影）；删除 `Normalizer func()`，改为 `assembly` 注入的只读归一能力或由 channeladmin 预归一；明确 unknown protocol 的策略（建议显式“模型协议不可用”，不静默当普通任务）；错误要可分类。
- 最小测试点：依赖缺失/typed nil → 不可用；store 错 → 延后语义、store 空 → 不可用；Resolve 未命中不返回 processing；非 processing 不读能力；processing 且正常 → Video 已填充；归一失败/JSON 非法 → selected 保留且无 Video；Normalizer 构造不调用、lookup 调一次。

## 6. 证据

- `backend/internal/provider/videoprocessing/channel_models.go:12-38` — 三个端口/选项与构造。
- `backend/internal/provider/videoprocessing/channel_models.go:40-63` — store/registry 失败与 `Kind.IsProcessing()` 判定。
- `backend/internal/provider/videoprocessing/channel_models.go:64-92` — `StateChannelWire` 包装、归一失败语义、`selected.Video`。
- `backend/internal/protocol/types.go:217-226` — `ProviderKind`/`IsProcessing` 的唯一来源。
- `backend/cmd/server/bootstrap/media_runtime.go:10-33` — late-bound `Normalizer` 注入与装配顺序注释。
- `backend/cmd/server/bootstrap/step15_media_runtime_test.go:81-99` — 调用次数与 `ErrRuntimeUnavailable` 断言。
- `backend/internal/provider/videoprocessing/admission.go:28-40` — 调用方对返回值的消费。
