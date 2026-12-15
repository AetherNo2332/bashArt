# `transport/capability.go`

> 域：provider · 角色：图片/视频模型能力校验与参数补齐 · 迁移判断：收敛合并 · 代码量：约 97 行

## 1. 角色（承担什么）

`ConfigResolver` 上的两个验证器：`ValidateImageCapability`、`ValidateVideoCapability`。按“是否有系统渠道 `ChannelID`”分两条路径取能力 profile（配置内联 vs 从 `ChannelModelByKey` 读渠道模型），归一化后套用图片/视频参数并调 generation 的任务校验。属于“能力匹配/参数冻结”编排——按圣经应归 `capability/generation/submission`，旧仓放在 transport。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用（图片，无渠道）：`Ready()` 失败或 input nil → `ErrExecutionUnavailable`；fallback 取 `DefaultImageCapabilityConfig(InterfaceType, Model)`；profile 取 `input.Config.CapabilityConfig`，缺 Image 则用 `{Version:1, Image: fallback}`；`Normalize("image", InterfaceType, Model, profile, registry)` 成功后写入 `input.ImageCapability`，`ApplyImageParameterValues(&input.Config, ...)`，最后 `ValidateImageTask`（`capability.go:11-31`）。
- ✅ 沿用（图片，有渠道）：`Store.ChannelModelByKey(channelID, ChannelModelKey(config))` 失败 → “当前系统渠道模型未配置或已停用”；`s.normalized(item)` 失败 → “当前图片模型能力参数无效”；profile.Image 为空用 fallback；`Parameters == nil` 时 `FillMissingImageSizePresets`；再 `ImageSizePresetReadyError`（预设补不齐即报错）→ `ApplyImageParameterValues` → `ValidateImageTask`（`:32-56`）。
- ✅ 沿用（视频，无渠道）：profile 取配置内联；若缺 Video：**非 AgnesVideo 接口直接 `return nil` 跳过校验**，AgnesVideo 则用 `DefaultModelCapabilityConfigForModel` 作为默认；`Normalize("video", InterfaceType, Model, profile)` 失败/空 → “当前视频模型能力参数无效”；写入 `input.Config.CapabilityConfig` 与 `input.VideoCapability`；`ApplyAutoDLVideoScreenSpec` + `ApplyFixedVideoResolution` → `ValidateVideoTask`（`:58-80`）。
- 🛠️ 改判/退役：视频无渠道且无 Video profile 时对非 Agnes 接口 `return nil`（`capability.go:65-68`）是兜底放行；PR13 §1.4 明确“禁止 fail-open：未知模型/缺失 capability profile 必须显式报错 `ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`”，绿地必须改为显式错误。
- ✅ 沿用（视频，有渠道）：`ChannelModelByKey` 失败同上文案；`DecodeModelCapabilityConfig(item.CapabilityConfigJSON)` 失败或 Video 空 → “当前视频模型尚未配置能力参数”；`Normalize("video", string(item.Protocol), FirstNonEmpty(item.ProviderModelKey, item.ModelKey), profile)` 失败 → “当前视频模型能力参数无效”；写 `input.VideoCapability` 后同样 screenSpec/固定分辨率/`ValidateVideoTask`（`:81-96`）。
- ❓ 待确认：有渠道视频分支只写 `input.VideoCapability`，没有回写 `input.Config.CapabilityConfig`（无渠道分支写了）；后续是否会读 `Config.CapabilityConfig` 需核对。渠道模型错误文案混用中文自由字符串，调用方无法按错误类型区分“未配置/参数无效”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`CapabilityValidator.ValidateCapabilityAndAssets`（`generation_ports.go:44-53`）按 `input.Mode` 调用；`generation.CapabilityValidator` 端口由 transport 实现并注入 generation。
- 下游：`s.Store.ChannelModelByKey`（渠道模型读取）、`s.Normalize`（能力归一化）、`s.registry()`；generation 的 `DefaultImageCapabilityConfig`/`DefaultModelCapabilityConfigForModel`/`ApplyImageParameterValues`/`FillMissingImageSizePresets`/`ImageSizePresetReadyError`/`ApplyAutoDLVideoScreenSpec`/`ApplyFixedVideoResolution`/`ValidateImageTask`/`ValidateVideoTask`/`DecodeModelCapabilityConfig`/`ErrExecutionUnavailable`；`kernel.FirstNonEmpty`。
- 跨域边：`generation → transport`（能力校验端口实现）；绿地里能力匹配是 generation 自己的不变量，读渠道模型经 channeladmin api/端口，transport 不参与。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：能力校验（像素/分辨率/参数/预设完整性）是 `generation` 的核心业务，却实现在 `transport` 并反向实现 generation 端口，导致 transport 包同时依赖 `generation`、`kernel`、`model`（以及 Store/渠道模型），不再是“传输层”；这是旧仓“端口实现散落在 transport”的典型倒挂。
- 反例：存在一处分支 fail-open（`:66-68`），与圣经“缺失 capability 必须显式报错”直接冲突；此外两条路径行为不同（无渠道回写 `Config.CapabilityConfig`、有渠道不回写），容易埋不一致。
- 可复用内核：能力解析的**两条输入路径**（内联 profile vs 系统渠道模型 `ChannelModelByKey`）及“渠道模型未配置/停用 → 明确拒绝”、“渠道 profile 无效 → 拒”、“图片预设补不齐 → 拒”的失败闭环；`Default*Capability` 只在明确允许的场景兜底（图片无渠道、Agnes 视频）；参数补齐（`FillMissingImageSizePresets`→`ApplyImageParameterValues`→`Validate*Task`）的顺序与“先补后验”。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（能力匹配与冻结）：输入 profile/渠道模型由调用方（task/generation）从 `capability/channeladmin` 读得后传入，归一化与校验为纯逻辑；`capability/provider/<axis>` 只做协议规格翻译。transport 不实现 `CapabilityValidator`。
- 保留：两路径的解析顺序；`FillMissingImageSizePresets`/`ImageSizePresetReadyError`/`ApplyImageParameterValues`/`ApplyAutoDLVideoScreenSpec`/`ApplyFixedVideoResolution`/`Validate*Task` 的业务顺序；错误语义（未配置/停用/参数无效/预设未就绪）。
- 改变：删除 `:66-68` 的 fail-open，缺 profile 一律 `ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`；统一两路径都回写能力快照；错误用 `api/errors.go` 哨兵而非中文自由字符串；渠道模型读取走注入端口而非旧 Store。
- 最小测试点：无渠道/有渠道 × 图片/视频四象限；缺 profile 必须报错（含非 Agnes）；渠道停用/未配置拒绝；预设缺失报错；Agnes 默认 profile；非法参数被 `Validate*Task` 拒。

## 6. 证据

- `backend/internal/provider/transport/capability.go:11-31` — 图片无渠道路径。
- `backend/internal/provider/transport/capability.go:32-56` — 图片有渠道路径与预设检查。
- `backend/internal/provider/transport/capability.go:58-80` — 视频无渠道路径（含 fail-open 分支 `:65-68`）。
- `backend/internal/provider/transport/capability.go:81-96` — 视频有渠道路径。
- `backend/internal/provider/transport/generation_ports.go:40-58` — 端口实现调用点。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.4 — 禁止 fail-open、`ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`。
