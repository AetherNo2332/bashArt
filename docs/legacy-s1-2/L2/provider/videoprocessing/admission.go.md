# `videoprocessing/admission.go`

> 域：provider · 角色：视频处理任务准入与输入改写（源视频/时长/分辨率/fps/码率/prompt） · 迁移判断：收敛合并（归 generation 提交前校验） · 代码量：约 194 行

## 1. 角色（承担什么）

视频处理类模型（画质增强、字幕擦除、插帧等）的**提交前准入**：当任务 `mode=="video"` 且 `config.channelId/model` 指向一个 `processing` 类协议适配器时，校验“恰好一个源视频、归属本人、已就绪、时长/分辨率合规”，归一 fps 与码率选项，改写 `config`/`metadata`/`capabilityOptions`/源视频事实，并用模型名（+画质）生成最终 prompt。它在 task 的 `prepareInput` 阶段被调用，发生在路由与计价之前，属于**生成提交用例**而非 provider 协议翻译。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`prepareVideoProcessingTask`（`admission.go:14-46`）：**先无条件删除** `metadata["videoProcessing"]`（客户端不能自带该标记）；`mode != "video"` 或 `config == nil` → 不处理（返回 nil）；`channelID`/`modelKey`（去 `models/` 前缀）任一为空 → 不处理；`s.models.ProcessingModel(channelID, modelKey)`：`errDeferredLookup` → 不处理（交 channel admission）；其他 error → 返回；`!selected.Processing` → 不处理；`selected.Video == nil || selected.Video.Processing == nil` → `BadAuthRequest("视频处理模型尚未配置处理参数，请联系管理员")`；随后 `processingSource` → `applyProcessingInput`。
- ✅ 沿用：`processingSource`（`:48-89`）源视频校验顺序：
  1. `referenceVideos` 必须恰好 1 条 → “视频处理需要且只能提交一个源视频”；
  2. `referenceImages` 非空 → 拒绝；`referenceAudios` 非空 → 拒绝；
  3. 源条目必须为 map；`storageKey` 必须 `resource:` 前缀 → “源视频需先保存到资源库后再处理”；
  4. `repo.ResourceForUser(userID, resourceID)` 失败或 nil → “源视频资源不存在或无权访问”（**归属校验**）；
  5. `resource.Status` 必须 `ready`；`MimeType` 非空时必须 `video/` 前缀；`DurationMs > 0` 否则 “无法读取源视频时长，请重新上传后再试”；
  6. 时长上限：`generation.VideoProcessingMaxSourceSeconds(processing)`（配置 ≤0 时默认 **180 秒**，`generation/capability_rules.go:108-114`）——`durationMs > maxSeconds*1000` → “源视频时长超过 %d 秒上限，请先截取片段后再处理”；
  7. 分辨率：`validateVideoProcessingSourceSize(width,height)`（`:144-153`）：宽或高 ≤0 → 放行（未知）；否则 `short=min, long=max`，要求 **short ∈ [360,1080] 且 long ≤1920**，否则 “源视频分辨率 %dx%d 不受支持：短边需在 360-1080、长边不超过 1920”。
- ✅ 沿用：`applyProcessingInput`（`:91-142`）：
  - `seconds = ceil(durationMs/1000)`（`(durationMs+999)/1000`，5001ms → 6 秒）；确保 `metadata` 存在；取 `metadata.providerOptions[protocolID]` 作为 options（缺失则空 map）；
  - `normalizeVideoProcessingOptions(processing, options)` → `band`；
  - **只保留本 provider 命名空间**：`metadata.providerOptions = {protocolID: options}`（其他插件字段全丢）；`metadata[MetadataKey]=true`（服务端重新打标，结算据此识别）；`metadata["videoEditOperation"] = profile.DefaultOperation`；
  - `config["videoSeconds"] = strconv.Itoa(seconds)`（**互斥语音/水印/尺寸**：删除 `config` 的 `size`、`videoGenerateAudio`、`videoWatermark`）；`config["fpsBand"] = band`；
  - 若 `capabilityOptions` 存在：同样删 `size/videoGenerateAudio/videoWatermark`，写 `videoSeconds=seconds`、`fpsBand=band`；
  - **用可信资源事实覆盖客户端声明**：`source["durationMs"]=resource.DurationMs`、`source["width"]/["height"]=resource.Width/Height`（测试里客户端谎报 1ms/1px 被覆盖为 5001ms/1920×1080，`runtime_test.go:77-79`）；
  - prompt = `selected.Name`（trim，空则 `"视频处理"`），若 `config["vquality"]` 非空则追加 `（<vquality>）`，如 “增强（1080p）”。
- ✅ 沿用：`normalizeVideoProcessingOptions`（`:155-191`）：
  - 默认 `band="le30"`；`FPSPolicy==keep_source`：删除 `options["fps"]`（**保持原帧率不上报 fps，按 ≤30fps 档预扣**，`band` 保持 le30）；`user_select`：`fps` 必须是整数（`fps == math.Trunc(fps)`）且在 `processing.FPSOptions` 内，否则 “请选择后台允许的输出帧率”；写入 `int(fps)`，`band = generation.VideoFPSBand(fps)`（≤30→`le30`，≤60→`le60`，否则 `le120`，`capability_rules.go:116-128`）；其他策略 → “视频处理帧率策略无效，请联系管理员”；
  - `bitrate_level`：存在且非空时小写，仅允许 `low`/`medium`/`high`，否则拒绝；否则删除；
  - `normalizeBitrate`（`:193-203`）：`bitrate` 必须是 **10–150000 的整数（kbps）**，否则 “精确码率需为 10-150000 之间的整数（kbps）”；空则删除；
  - **白名单**：仅保留 `fps`、`bitrate_level`、`bitrate`，其余所有 key（如 `untrusted`/未知字段）删除。
- ✅ 沿用：`validateVideoProcessingSourceSize` 的边界：宽/高 ≤0 时直接放行（不校验）；分辨率校验基于资源记录而非请求声明。
- ❓ 待确认：`prompt` 被替换为 `selected.Name`（模型名）+ 画质，**用户原 prompt 被丢弃**；若模型 `Name` 为空回落 “视频处理”。这是产品语义还是权宜？绿地需确认处理类任务没有自由 prompt。
- ❓ 待确认：准入发生在 `task/creation.go:118` 的 `prepareInput`，**早于** `prepareRoute` 与授权/计价（`creation.go:135`）；它按客户端给的 `channelId/model` 直接查 `channel_models` 与协议适配器，绿地 TSK-01 要求“授权先于路由/报价”，搬迁后必须保持这个顺序约束（否则可按模型名探测能力/错误差异）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`Service.PrepareRaw` → `prepareVideoProcessingTask`（`ports.go:114`）；`PrepareRaw` 由 `bootstrap/task_core.go:46-49` 装配为 `CreationEffects.PrepareVideo`，经 `task/application/creation_preflight.go:55-70` 在 `task/creation.go:118-125` 调用；`handled` 时用返回的 `Prompt` 覆盖 `input["prompt"]`。
- 下游：`ModelLookup.ProcessingModel`（`channel_models.go`）、`ResourceReader.ResourceForUser`（bootstrap 传 repo）、`generation`（`VideoProcessingConfig`/`VideoProcessingMaxSourceSeconds`/`VideoFPSBand`/`NumericScalar`/`ContainsInt`）、`model.Resource`/`ResourceStatusReady`、`kernel.BadAuthRequest`。
- 跨域边：`task(提交前) → provider/videoprocessing(准入) → {channeladmin 渠道模型, protocol 适配器元数据, assets 资源, generation 规则}`；绿地里这是 `generation` 提交校验 + `channeladmin`/`assets` 端口，不应由 provider 拥有。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（归属）：这是**任务准入 + 输入改写 + 预扣输入生成**，却放在 `provider/videoprocessing`；它 import `generation`/`kernel`/`model`，通过 `ModelLookup` 反查 `protocol`/`logicalmodel`，把“渠道模型选择—资源归属—计费档位—prompt 生成”串在一个 provider 用例里。
- 反例：在**路由/授权之前**按客户端 `channelId/model` 查渠道模型并可能抛出“模型未配置/资源不存在/时长超限”等错误，形成预授权探测面；绿地 TSK-01 要求 `TargetAuthorizer` 先于路由与报价，准入必须挪到授权之后、且用授权解析出的路由结果而非客户端声明。
- 反例：`applyProcessingInput` 直接把输入 map 当可变全局状态（改 `config`/`metadata`/`capabilityOptions`/`source`），依赖键名魔法字符串（`vquality`、`providerOptions`、`videoEditOperation`、`fpsBand`），且 prompt 由 `protocol.Metadata.Name` 决定——用户可读文案随协议插件名变化。
- 可复用内核（**必须保留的业务不变量**）：客户端 `videoProcessing` 标记先清、只由服务端按 processing 模型重打；恰好 1 个源视频、拒绝参考图/音频；源视频必须 `resource:`、归属 `userID`、`ready`、video MIME；时长 >0 且 ≤ `maxSourceSeconds`（默认 180s）；分辨率 short∈[360,1080]、long≤1920；`ceil(durationMs/1000)` 作为 `videoSeconds` 预扣；`fpsBand` 分档（keep_source 按 le30；user_select 必须整数且命中后台允许列表；≤30/≤60/≤120）；`bitrate` 10..150000 整数 kbps；`bitrate_level` ∈ {low,medium,high}；未知选项一律剔除；只保留本 provider 命名空间；processing 任务不允许客户端设置 size/音频/水印；可信资源覆盖客户端声明的 duration/width/height。

## 5. 绿地重写落点（What if rewriting）

- 落点：**收敛合并**。纯规则（源视频约束、时长上限、分辨率区间、`seconds=ceil(ms/1000)`、fps 档位、bitrate 白名单）→ `capability/generation` 的提交前校验/规格归一子包（`internal/` 纯函数 + 表驱动测试）；编排（读渠道模型/协议元数据/资源）→ generation 提交用例，经 `channeladmin/api`、`protocol` 只读、`assets/api` 端口注入（G3）；`capability/provider` 不再拥有本文件，只暴露适配器 `Metadata.Kind` 等能力声明。
- 保留语义：上述全部校验顺序与数值边界；服务端重打标；`Handled/Prompt` 语义；`videoSeconds`/`fpsBand` 预扣口径；选项白名单与命名空间隔离；可信资源事实覆盖；prompt = 模型名 + 画质（先确认产品语义）。
- 必须改变：移到授权之后的提交前校验，不吃客户端未授权的 `channelId/model`；输入改写用强类型 DTO 而非 `map[string]any` 键魔法；错误用 generation 的 `api/errors` 哨兵；不 import `kernel`；`prompt` 来源改为 generation/渠道模型展示名（且确认用户 prompt 的归属）。
- 最小测试点：标记清除（mode 非 video 也清）；非 processing/无参数模型的行为；源视频 0/2 条拒绝、带图/音频拒绝、非 resource、越权、未 ready、非 video MIME、时长 0/超 180s/边界、分辨率边界（短边 359/360/1080/1081、长边 1920/1921、宽高未知）；`seconds` 向上取整；fps 策略三态与非法值；band 分档；bitrate 9/10/150000/150001/非整数；bitrate_level 枚举；未知选项剔除；providerOptions 只留本命名空间；size/audio/watermark 被删；可信事实覆盖。

## 6. 证据

- `backend/internal/provider/videoprocessing/admission.go:14-46` — 准入入口、标记清除、模型/适配器判定。
- `backend/internal/provider/videoprocessing/admission.go:48-89` — 源视频/时长/分辨率校验。
- `backend/internal/provider/videoprocessing/admission.go:91-142` — 输入改写与 prompt。
- `backend/internal/provider/videoprocessing/admission.go:144-203` — 分辨率区间、fps/码率归一与白名单。
- `backend/internal/generation/capability_rules.go:51-79,108-128` — `VideoProcessingConfig` 校验、180s 默认、`VideoFPSBand`。
- `backend/internal/provider/videoprocessing/runtime_test.go:54-88` — 可信资源/选项隔离断言。
- `backend/internal/task/creation.go:118-135`、`task/application/creation_preflight.go:55-70` — 调用位置（路由之前）。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §2.1` — TSK-01 授权先于路由报价。
